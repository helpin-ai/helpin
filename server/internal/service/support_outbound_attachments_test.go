package service

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSupportInboxServiceCreateConversationWithMessageClaimsDraftUploads(t *testing.T) {
	env, existing := deliveryModeFixture(t)
	db := env.messageRepo.DB()
	ctx := context.Background()
	actorID := "22222222-2222-2222-2222-222222222222"
	repo := repository.NewSupportAttachmentRepository(db)
	const pdf = "%PDF-1.7\nreceipt"
	store := newTestSupportObjectStore(t, map[string][]byte{"receipt": []byte(pdf)})
	files := NewSupportAttachmentService(repo, store.client)
	svc := env.service.supportInboxService.SetAttachmentService(files)
	upload := model.SupportAttachment{
		ID: "draft-pdf", WorkspaceID: existing.WorkspaceID, UploadedByType: "user", UploadedByID: &actorID,
		FileName: "receipt.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf)), StorageKey: "receipt",
	}
	if err := repo.Create(ctx, &upload); err != nil {
		t.Fatal(err)
	}
	req := model.CreateConversationWithMessageRequest{
		WorkspaceID: existing.WorkspaceID, Subject: "Receipt", Channels: []string{"chat"},
		AttachmentIDs: []string{upload.ID},
	}
	if _, err := svc.CreateConversationWithMessage(ctx, req, actorID); err == nil {
		t.Fatal("sent an unconfirmed file")
	}
	if err := files.ConfirmUpload(ctx, upload.ID, "user", &actorID, nil); err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct {
		name     string
		column   string
		value    any
		original any
	}{
		{"another uploader", "uploaded_by_id", "other-user", actorID},
		{"another workspace", "workspace_id", "other-workspace", existing.WorkspaceID},
		{"another conversation", "conversation_id", existing.ID, nil},
	} {
		t.Run(change.name, func(t *testing.T) {
			row := db.Model(&model.SupportAttachment{}).Where("id = ?", upload.ID)
			if err := row.Update(change.column, change.value).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := svc.CreateConversationWithMessage(ctx, req, actorID); err == nil {
				t.Fatal("sent an unavailable file")
			}
			if err := row.Update(change.column, change.original).Error; err != nil {
				t.Fatal(err)
			}
		})
	}
	req.AttachmentIDs = append(req.AttachmentIDs, "missing")
	if _, err := svc.CreateConversationWithMessage(ctx, req, actorID); err == nil {
		t.Fatal("expected the incomplete batch to roll back")
	}
	var count int64
	if err := db.Model(&model.SupportConversation{}).Where("subject = ?", req.Subject).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("failed sends left %d conversations: %v", count, err)
	}
	req.AttachmentIDs = req.AttachmentIDs[:1]
	result, err := svc.CreateConversationWithMessage(ctx, req, actorID)
	if err != nil {
		t.Fatal(err)
	}
	if err := files.DiscardDraft(ctx, existing.WorkspaceID, actorID, upload.ID); err != nil {
		t.Fatal(err)
	}
	saved, err := repo.GetByID(ctx, upload.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved == nil || derefString(saved.ConversationID) != result.Conversation.ID || derefString(saved.MessageID) != result.Message.ID {
		t.Fatalf("file was not assigned to the first message: %+v", saved)
	}
	if len(result.Message.Attachments) != 1 || result.Message.Attachments[0].FileName != "receipt.pdf" {
		t.Fatalf("unexpected first message attachments: %+v", result.Message.Attachments)
	}
	env.service.SetAttachmentService(files)
	_, emailFiles := env.service.prepareEmailAttachments(ctx, []model.SupportMessage{*result.Message})
	if len(emailFiles) != 1 || emailFiles[0].Name != upload.FileName || emailFiles[0].Content != base64.StdEncoding.EncodeToString([]byte(pdf)) {
		t.Fatal("the outbound email did not include the confirmed file")
	}
	if _, err := svc.CreateConversationWithMessage(ctx, req, actorID); err == nil {
		t.Fatal("consumed the same upload twice")
	}
}

func TestSupportAttachmentStageAndDiscardOutboundDraft(t *testing.T) {
	db := newTestDB(t)
	createSupportAttachmentTestTable(t, db)
	ctx := context.Background()
	actorID := "agent"
	repo := repository.NewSupportAttachmentRepository(db)
	store := newTestSupportObjectStore(t, map[string][]byte{})
	files := NewSupportAttachmentService(repo, store.client)
	upload, err := files.Create(ctx, model.CreateSupportAttachmentRequest{
		FileName: "receipt.pdf", ContentType: "application/pdf", FileSize: 64,
	}, "ws", "", "user", &actorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if upload.Attachment.ConversationID != nil || upload.UploadURL == "" {
		t.Fatal("expected a staged upload without a conversation")
	}

	for _, owner := range []struct{ workspace, user string }{{"elsewhere", actorID}, {"ws", "teammate"}} {
		if err := files.DiscardDraft(ctx, owner.workspace, owner.user, upload.Attachment.ID); err != nil {
			t.Fatal(err)
		}
	}
	if saved, err := repo.GetByID(ctx, upload.Attachment.ID); err != nil || saved == nil {
		t.Fatalf("another user or workspace discarded the file: %v", err)
	}
	if err := files.DiscardDraft(ctx, "ws", actorID, upload.Attachment.ID); err != nil {
		t.Fatal(err)
	}
	if saved, err := repo.GetByID(ctx, upload.Attachment.ID); err != nil || saved != nil {
		t.Fatalf("failed to discard draft attachment: %+v %v", saved, err)
	}
	if len(store.deleted) != 1 || store.deleted[0] != upload.Attachment.StorageKey {
		t.Fatal("draft storage was not deleted")
	}
}
