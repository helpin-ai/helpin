package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// ErrWidgetVerificationRequired stops a private delivery without affecting chat guidance.
var ErrWidgetVerificationRequired = errors.New("verify this visitor’s email before sharing private information")

// ErrWidgetPrivateAudience rejects an audience change or a request for account access.
var ErrWidgetPrivateAudience = errors.New("use the signed-in account to share these details with the authorized recipient")

var privateFilename = regexp.MustCompile(`\b(?:invoice|receipt|contacts?|customers?|export|statement|payroll|patient|confidential)(?:[0-9]+)?\b`)
var publicGuideName = regexp.MustCompile(`\b(?:invoice|receipt|export|contact list|customer data) (?:guide|instructions|tutorial|help article|documentation)\b`)

func widgetOriginConversation(c *model.SupportConversation) bool {
	return c != nil && (c.Channel == model.SupportChannelWidget || c.Source == model.SupportChannelWidget || c.MergeHasWidget)
}

// A how-to answer can mention any private resource. Require concrete evidence
// of disclosure in the outgoing message, or a file in a private delivery turn.
func sharesPrivateRecord(content string, files []model.SupportAttachmentPayload) bool {
	text := screeningText(content)
	// "Here is the invoice guide" is ordinary help. Ignore only the guide
	// phrase, so a separate disclosure or an attached invoice is still checked.
	if directShare.MatchString(publicGuideName.ReplaceAllString(text, "guide")) {
		return true
	}
	if len(files) == 0 {
		return false
	}
	if privateArtifact.MatchString(text) {
		return true
	}
	for _, f := range files {
		if privateFilename.MatchString(screeningText(f.FileName)) {
			return true
		}
	}
	return false
}

func checkWidgetReply(ctx context.Context, db *gorm.DB, c *model.SupportConversation, req model.CreateMessageRequest) error {
	if !widgetOriginConversation(c) || req.IsInternal || req.MessageType != "" && req.MessageType != "reply" {
		return nil
	}
	var files []model.SupportAttachmentPayload
	if len(req.AttachmentIDs) > 0 {
		var err error
		files, err = repository.VerificationAttachmentNames(ctx, db, c.WorkspaceID, c.ID, req.AttachmentIDs)
		if err != nil {
			return err
		}
	}
	if len(files) == 0 && !sharesPrivateRecord(req.Content, nil) {
		return nil
	}
	cc, bcc, err := replyEnvelope(c, req)
	if err != nil {
		return err
	}
	audience := append([]string{derefString(c.CustomerEmail)}, c.MergeEmailRecipients...)
	audience = append(append(audience, cc...), bcc...)
	return checkWidgetDisclosure(ctx, db, c, []model.SupportMessage{{Content: req.Content, Attachments: files}}, audience)
}

// Re-evaluate the exact primary and every copy on dispatch, even if an earlier
// send was queued while the original visitor had a valid proof.
func checkWidgetDisclosure(ctx context.Context, db *gorm.DB, c *model.SupportConversation, messages []model.SupportMessage, to []string) error {
	if !widgetOriginConversation(c) {
		return nil
	}
	sensitive, file := false, false
	for _, m := range messages {
		if m.IsInternal || m.MessageType == "system" {
			continue
		}
		file = file || len(m.Attachments) > 0
		if sharesPrivateRecord(m.Content, m.Attachments) {
			sensitive = true
			break
		}
	}
	if !sensitive && !file {
		return nil
	}
	last, err := repository.NewSupportMessageRepository(db).LatestVerificationTurn(ctx, c.WorkspaceID, c.ID)
	if err != nil {
		return err
	}
	hint := ""
	if last != nil {
		hint = last.ScreeningDecision().Verification
	}
	if !sensitive && hint == "" {
		return nil
	}
	if hint == requireSignIn || c.MergeHasWidget || len(c.MergeEmailRecipients) > 0 {
		return ErrWidgetPrivateAudience
	}
	address := normalizedWidgetEmail(c.CustomerEmail)
	for _, recipient := range to {
		if strings.ToLower(strings.TrimSpace(recipient)) != address {
			return ErrWidgetPrivateAudience
		}
	}
	v, err := repository.NewSupportConversationRepository(db).VerificationForConversation(ctx, c.WorkspaceID, c.ID, false)
	if err != nil || normalizedWidgetEmail(v.Conversation.CustomerEmail) != address {
		return ErrWidgetVerificationRequired
	}
	switch currentVerification(v, time.Now().UTC()) {
	case "signed", verificationDone:
		return nil
	default:
		return ErrWidgetVerificationRequired
	}
}
