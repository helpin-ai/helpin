package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
)

const (
	supportChatHistoryLimit  = 6
	supportChatHistoryTokens = 2500
)

// Only a fresh runtime needs the preceding transcript. The current visitor
// input (or a child result) is always separate from the history budget.
type supportChatTurn struct {
	previous           []model.SupportMessage
	content            string
	attachments        supportChatAttachmentHints
	verifiedEmailCheck string
}

type supportChatAttachmentHints struct {
	HasAttachments bool `json:"has_attachments"`
	HasMedia       bool `json:"has_media,omitempty"`
	HasDocuments   bool `json:"has_documents,omitempty"`
}

type supportChatHistoryEntry struct {
	Sender         string `json:"sender"`
	Content        string `json:"content"`
	HasAttachments bool   `json:"has_attachments,omitempty"`
	HasMedia       bool   `json:"has_media,omitempty"`
	HasDocuments   bool   `json:"has_documents,omitempty"`
}

type supportChatContext struct {
	RecentMessages     []supportChatHistoryEntry  `json:"recent_messages"`
	HasOlderMessages   bool                       `json:"has_older_messages"`
	Current            supportChatAttachmentHints `json:"current"`
	PreviousRunStatus  string                     `json:"previous_run_status,omitempty"`
	VerifiedEmailCheck string                     `json:"verified_email_check,omitempty"`
}

func supportChatAttachments(message *model.SupportMessage) supportChatAttachmentHints {
	var hints supportChatAttachmentHints
	for _, attachment := range message.Attachments {
		if !model.SharedSupportAttachmentVisible(message, attachment) {
			continue
		}
		hints.HasAttachments = true
		if isSupportMedia(attachment) {
			hints.HasMedia = true
		} else if supportDocumentType(attachment.FileType) != "" {
			hints.HasDocuments = true
		}
	}
	return hints
}

func newSupportChatTurn(previous []model.SupportMessage, current ...model.SupportMessage) supportChatTurn {
	turn := supportChatTurn{previous: previous}
	parts := make([]string, 0, len(current))
	for i := range current {
		hints := supportChatAttachments(&current[i])
		turn.attachments.HasAttachments = turn.attachments.HasAttachments || hints.HasAttachments
		turn.attachments.HasMedia = turn.attachments.HasMedia || hints.HasMedia
		turn.attachments.HasDocuments = turn.attachments.HasDocuments || hints.HasDocuments
		text := strings.TrimSpace(current[i].Content)
		if text == "" && hints.HasAttachments {
			text = "[Attachment only]"
		}
		if text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 1 {
		turn.content = parts[0]
	} else if len(parts) > 1 {
		turn.content = "The visitor sent several messages:\n- " + strings.Join(parts, "\n- ")
	}
	return turn
}

func (turn supportChatTurn) resumeContent() string {
	if !turn.attachments.HasAttachments {
		return turn.content
	}
	return "<attachments>\n" + string(mustJSON(turn.attachments)) + "\n</attachments>\n\n" + turn.content
}

// previous is the chronological ListForSupportAI projection already used for
// admission. Never serialize the model itself, raw email, notes or file URLs.
func (s *SupportChatService) supportChatLaunchContent(ctx context.Context, turn supportChatTurn, previousRun *model.AgentRun) (string, error) {
	header := supportChatContext{
		RecentMessages:     make([]supportChatHistoryEntry, 0, supportChatHistoryLimit),
		Current:            turn.attachments,
		VerifiedEmailCheck: turn.verifiedEmailCheck,
	}
	if previousRun != nil {
		header.PreviousRunStatus = previousRun.Status
	}

	// Collect newest first. Empty replies might have attachments. One extra
	// nonempty reply lets us distinguish a full window from omitted history.
	candidates := make([]model.SupportMessage, 0, supportChatHistoryLimit+1)
	nonempty := 0
	for i := len(turn.previous) - 1; i >= 0; i-- {
		m := turn.previous[i]
		if m.StopsAutomation() || m.IsInternal || m.DeletedAt.Valid || m.MessageType != "reply" {
			continue
		}
		m.Content = strings.TrimSpace(m.Content)
		if m.Content != "" {
			nonempty++
			if nonempty > supportChatHistoryLimit {
				header.HasOlderMessages = true
				break
			}
		}
		candidates = append(candidates, m)
	}
	if err := s.supportAIService.hydrateSupportMessageAttachments(ctx, candidates); err != nil {
		return "", fmt.Errorf("load recent support attachment flags: %w", err)
	}

	// Approximate the native runtime's estimate of three serialized bytes per
	// token plus a message allowance. Stop on overflow to keep a contiguous
	// window, always retaining the most recent complete reply, however long.
	size := 2 // JSON array brackets
	for i := range candidates {
		m := &candidates[i]
		hints := supportChatAttachments(m)
		if m.Content == "" && !hints.HasAttachments {
			continue
		}
		entry := supportChatHistoryEntry{
			Sender: m.SenderType, Content: m.Content,
			HasAttachments: hints.HasAttachments, HasMedia: hints.HasMedia, HasDocuments: hints.HasDocuments,
		}
		size += len(mustJSON(entry))
		if len(header.RecentMessages) > 0 {
			size++ // comma
			if len(header.RecentMessages) == supportChatHistoryLimit || (size+2)/3+16 > supportChatHistoryTokens {
				header.HasOlderMessages = true
				break
			}
		}
		header.RecentMessages = append(header.RecentMessages, entry)
	}
	slices.Reverse(header.RecentMessages)
	return "<previous_conversation>\n" + string(mustJSON(header)) + "\n</previous_conversation>\n\n" + turn.content, nil
}
