package service

import (
	"crypto/sha256"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/improvement"
)

// A proposed split belongs to exactly one existing item. Its virtual ID is
// used solely for the private report, never for a write to shared records.
// Reordering the model's issues cannot relabel them or their citations.
func improvementParts(parent ImprovementPreviewItem) []ImprovementPreviewItem {
	if parent.Parts < 2 || parent.Parts != len(parent.Issues) {
		return nil
	}
	out := make([]ImprovementPreviewItem, 0, parent.Parts)
	for _, issue := range parent.Issues {
		ids := slices.Sorted(slices.Values(issue.MessageIDs))
		key := improvement.Fingerprint([]any{parent.Scope.Workspace, parent.ID, ids, coverageNormalizeEmbeddingText(issue.Request), coverageNormalizeEmbeddingText(issue.Change)})
		ref := uuid.NewHash(sha256.New(), uuid.NameSpaceOID, []byte("improvement-part:"+key), 8)
		item := ImprovementPreviewItem{
			Title: issue.Request, Published: parent.Published, Following: parent.Following, Suggestions: parent.Suggestions,
			Item: improvement.Item{
				ID: ref.String(), Origin: parent.ID, Version: improvement.Fingerprint([]any{parent.Version, key, issue}),
				Scope: parent.Scope, Follows: parent.Follows, Decisions: parent.Decisions, Drafts: parent.Drafts,
				Documents: parent.Documents, Vector: parent.Vector, VectorSpace: parent.VectorSpace,
				Facts: improvement.Facts{Source: parent.Facts.Source},
			},
		}
		for _, source := range parent.Sources {
			cited, ok := citedExchange(parent.messages, source, ids)
			if !ok {
				continue
			}
			item.Sources = append(item.Sources, cited)
			item.Conversations = append(item.Conversations, cited.ConversationID)
			item.Evidence = append(item.Evidence, parent.threadEvidence[cited.ConversationID]...)
			if len(item.Sources) == 1 {
				item.Facts.Question = cited.Question
				item.Facts.Reply = cited.Answer
				item.Facts.AIAnswer = cited.AIAnswer
			} else {
				item.Facts.Contrary = append(item.Facts.Contrary, cited.Question)
			}
		}
		for _, m := range parent.messages {
			if m.Role == "customer" && slices.Contains(ids, m.MessageID) {
				item.messages = append(item.messages, m)
			}
		}
		applyImprovementExtraction(&item, ImprovementExtraction{Status: "issues", Issues: []ImprovementIssue{issue}})
		if len(item.Sources) == 0 || len(item.Evidence) == 0 || len(item.messages) != len(ids) {
			item.Hold = "Check the original customer messages for this change"
		} else if len(item.Sources) > 4 {
			item.Hold = "Review all differing requests"
		}
		if item.Hold == "" {
			item.ProposalVersion = proposalKey(item)
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b ImprovementPreviewItem) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Return the actual customer turn behind a proposed correction. When it
// differs from the original focus, do not borrow replies from that focus.
func citedExchange(messages []improvementMessage, source ImprovementSource, ids []string) (ImprovementSource, bool) {
	if slices.Contains(ids, source.MessageID) {
		return source, true
	}
	for i, m := range messages {
		if m.thread != source.ConversationID || m.Role != "customer" || !slices.Contains(ids, m.MessageID) {
			continue
		}
		source.MessageID, source.CustomerAt, source.Question = m.MessageID, &m.at, m.Text
		source.AIAnswer, source.Answer = "", ""
		for _, other := range messages[i+1:] {
			if other.thread != m.thread || other.Role == "customer" {
				break
			}
			switch other.Role {
			case "ai":
				source.AIAnswer = other.Text
			case "teammate":
				source.Answer = other.Text
			}
		}
		return source, true
	}
	return ImprovementSource{}, false
}
