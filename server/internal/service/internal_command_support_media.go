package service

import (
	"context"
	"errors"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func isSupportMedia(attachment model.SupportAttachmentPayload) bool {
	return !isDecorativeDockChatAsset(attachment.FileName, attachment.FileSize) &&
		(strings.HasPrefix(attachment.FileType, "image/") || strings.HasPrefix(attachment.FileType, "video/"))
}

type supportAnalysisNotice struct {
	AttachmentID string `json:"attachment_id"`
	Notice       string `json:"notice"`
}

type supportAnalysisBatch struct {
	files     []mediaAttachment
	notices   []supportAnalysisNotice
	documents int
	textBytes int
}

func (b *supportAnalysisBatch) notice(id, reason string) {
	b.notices = append(b.notices, supportAnalysisNotice{AttachmentID: id, Notice: reason})
}

func (s *InternalCommandService) analyzeSupportMessageMedia(ctx context.Context, meta model.InternalCommandContext, messages []model.SupportMessage, store *SupportAttachmentService, includeDocuments bool) (string, []supportAnalysisNotice, error) {
	// Ask already reads its attached conversation's media before launching a turn.
	if commandConversationTargetID(meta) == "" {
		return "", nil, nil
	}
	if s.attachmentMediaProvider == nil {
		if includeDocuments {
			return "", nil, errors.New("support attachment analysis is not configured")
		}
		return "", nil, nil
	}
	var batch supportAnalysisBatch
	var contextText strings.Builder
	for _, message := range messages {
		if !message.IsInternal {
			contextText.WriteString(message.SenderType + ": " + message.Content + "\n")
		}
	}
	// Give the current visitor's files priority over older documents on this page.
	for i := len(messages) - 1; i >= 0; i-- {
		message := &messages[i]
		if message.IsInternal {
			continue
		}
		for _, attachment := range message.Attachments {
			if !model.SharedSupportAttachmentVisible(message, attachment) {
				continue
			}
			file := mediaAttachment{ID: attachment.ID, FileName: attachment.FileName, FileType: attachment.FileType, FileSize: attachment.FileSize, URL: attachment.URL}
			switch {
			case isSupportMedia(attachment):
				if strings.TrimSpace(file.URL) == "" || attachment.ProcessingStatus != "" {
					batch.notice(file.ID, "Media unavailable. It was not analyzed.")
					continue
				}
				batch.files = append(batch.files, file)
			case includeDocuments && !strings.HasPrefix(file.FileType, "image/") && !strings.HasPrefix(file.FileType, "video/"):
				file.FileType = supportDocumentType(attachment.FileType)
				if file.FileType == "" {
					batch.notice(file.ID, "Unsupported file type. It was not analyzed.")
					continue
				}
				batch.addDocument(ctx, store, attachment, file)
			}
		}
	}
	analysis, err := analyzeAttachmentMedia(ctx, s.attachmentMediaProvider, meta.WorkspaceID, BillingFeatureSupportAIReply, aipolicy.ActionSupportMediaEnrichment, contextText.String(), batch.files)
	return analysis, batch.notices, err
}
