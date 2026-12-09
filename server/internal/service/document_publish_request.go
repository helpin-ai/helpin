package service

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/agentcontract"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// Use the entity references attached to this human turn, rather than a stale
// page in a previous run. A document-targeted run already supplies its subject.
func (s *InternalCommandService) requestedPublishContext(ctx context.Context, run *model.AgentRun, saved model.AgentRunInputPayload, messages []model.AgentRunMessage, turn *model.AgentRunMessage) (string, error) {
	if run.DockChatID == nil {
		selected := ""
		if run.TargetType == "document" {
			selected = run.TargetID
		}
		var previous []model.AgentRunMessage
		for i := len(messages) - 1; i >= 0; i-- {
			m := messages[i]
			if m.SequenceNo >= turn.SequenceNo || m.DeliveryStatus == "failed" {
				continue
			}
			if m.Role == "user" {
				break
			}
			previous = append(previous, m)
			if m.Role == "assistant" && m.MessageType == "assistant_final" && slackDocURL.MatchString(m.Content) {
				return replyPublishDocumentID(m.Content, selected), nil
			}
		}
		return createdDocumentInTurn(previous, selected), nil
	}
	if turn.DockChatSequence == nil || *turn.DockChatSequence <= 0 {
		return "", nil
	}
	var selected string
	if !isSlackDockRun(run) {
		refs := saved.AttachedContexts
		if refs == nil && turn.MessageType == "prompt" && saved.Trigger != nil && len(saved.Trigger.Context) > 0 {
			var launch struct {
				AttachedContexts []model.AgentRunContextReference `json:"attached_contexts"`
			}
			if err := json.Unmarshal(saved.Trigger.Context, &launch); err != nil {
				return "", err
			}
			refs = launch.AttachedContexts
		}
		for _, ref := range refs {
			if ref.EntityType == "document" && ref.EntityID != "" {
				if selected != "" && selected != ref.EntityID {
					return "", nil
				}
				selected = ref.EntityID
			}
		}
	}
	history, _, err := s.agentService.runMessageRepo.ListChatHistory(ctx, run.WorkspaceID, *run.DockChatID, *turn.DockChatSequence, 1)
	if err != nil || len(history) == 0 || history[0].Role != "assistant" {
		return selected, err
	}
	reply := history[0]
	if slackDocURL.MatchString(reply.Content) {
		return replyPublishDocumentID(reply.Content, selected), nil
	}
	previous, err := s.agentService.runMessageRepo.ListDockChatTurnThroughMessage(ctx, run.WorkspaceID, *run.DockChatID, reply.ID)
	if err != nil {
		return "", err
	}
	return createdDocumentInTurn(previous, selected), nil
}

// A final answer can say "I created the draft" without repeating its link.
// Recover the creation receipt only inside that same conversation turn.
func createdDocumentInTurn(messages []model.AgentRunMessage, selected string) string {
	for _, message := range messages {
		if message.Role != "assistant" || len(message.ToolInvocations) == 0 {
			continue
		}
		var calls []model.ToolInvocation
		if err := json.Unmarshal(message.ToolInvocations, &calls); err != nil {
			return ""
		}
		for _, call := range calls {
			if agentcontract.CanonicalToolName(call.ToolName) != "create_document" {
				continue
			}
			id := publishDocumentReferenceID(firstRuntimeToolCallString(json.RawMessage(call.OutputSummary), "document_id", "id"))
			if id == "" || (selected != "" && selected != id) {
				return ""
			}
			selected = id
		}
	}
	return selected
}

// Only a direct request supplies the action. The prior final reply can supply
// the object, including when a follow-up starts a new run in the same chat.
var directDocumentPublishRequest = regexp.MustCompile(`(?i)^(?:(?:can|could|would) you\s+)?(?:please\s+)?(?:go ahead and\s+)?(?:re)?publish(?:\s+(.+?))?[.!?]*$`)
var contextualPublishTarget = regexp.MustCompile(`(?i)^(?:please|now|(?:it|this|that|` +
	`(?:(?:the|this|that) )?(?:doc(?:ument)?|draft|article)(?: you (?:just )?(?:created|drafted)(?: as a draft)?)?)` +
	`(?:,? (?:please|now))?)?$`)

func latestDocumentPublishRequest(messages []model.AgentRunMessage, actorID string) (*model.AgentRunMessage, string) {
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		if m.Role != "user" {
			continue
		}
		// A newer human turn supersedes any prior instruction to publish.
		if actorID != "" && m.ActorUserID != nil && *m.ActorUserID == actorID && m.DeliveryStatus != "failed" {
			if match := directDocumentPublishRequest.FindStringSubmatch(chatHistoryContent(*m)); match != nil {
				return m, strings.TrimSpace(match[1])
			}
		}
		break
	}
	return nil, ""
}

// Slack encodes a pasted URL as <url> or <url|label>.
func publishDocumentReferenceID(target string) string {
	if inner, ok := strings.CutPrefix(target, "<"); ok {
		inner, ok = strings.CutSuffix(inner, ">")
		if !ok || strings.ContainsAny(inner, "<>") {
			return ""
		}
		target, _, _ = strings.Cut(inner, "|")
	}
	id := target
	if strings.Contains(target, "/") {
		u, err := url.ParseRequestURI(target)
		if err != nil || u.Host == "" || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(target, " #\t\n") {
			return ""
		}
		switch {
		case u.Scheme == "helpin" && u.Host == "documents":
			id = strings.TrimPrefix(u.Path, "/")
		case u.Scheme == "https" || u.Scheme == "http":
			_, id, _ = strings.Cut(u.Path, "/docs/documents/")
		default:
			return ""
		}
	}
	if len(id) != 36 || uuid.Validate(id) != nil {
		return ""
	}
	return strings.ToLower(id)
}

// Accept the stable ID already held by a caller or the document's displayed link.
func normalizePublishDocumentRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if id := publishDocumentReferenceID(ref); id != "" {
		return id
	}
	return ref
}

func publishRequestTitle(target string) string {
	for _, prefix := range []string{"the document ", "document ", "the article ", "article ", "the draft ", "draft "} {
		if strings.HasPrefix(strings.ToLower(target), prefix) {
			target = strings.TrimSpace(target[len(prefix):])
			break
		}
	}
	return strings.Trim(target, "\"'`“”")
}

// Keep whole link destinations so a document path embedded in another URL
// (for example a redirect query) cannot select a document.
var publishReplyLink = regexp.MustCompile(`(?:https?://|helpin://)[^[:space:]<>|()\[\]"'\x60]+`)

func replyPublishDocumentID(reply, id string) string {
	for _, link := range publishReplyLink.FindAllString(reply, -1) {
		candidate := publishDocumentReferenceID(strings.TrimRight(link, ".,!?"))
		if candidate == "" {
			if slackDocURL.MatchString(link) {
				return "" // An unrecognized document link makes the selection uncertain.
			}
			continue
		}
		if id != "" && id != candidate {
			return ""
		}
		id = candidate
	}
	return id
}
