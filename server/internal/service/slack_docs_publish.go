package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// The ordinary publish tool remains sensitive. This bounded variant is usable
// only in a persisted Slack run and verifies the latest authenticated human
// turn before reaching the same publisher and permission checks.
func (s *InternalCommandService) registerSlackPublishDocumentCommand() {
	metadata := *mustCommandToolMetadata("docs.publish_document")
	metadata.CommandName = "docs.publish_document_from_slack"
	metadata.Alias = slackPublishDocumentTool
	metadata.RiskLevel = commandtools.RiskLevelRoutine
	metadata.Description = "Publish a selected document explicitly requested by the linked Slack member. The server verifies the latest human message names this document. If confirmation is needed, show the returned publish command and document link, then wait for a Slack reply. Never retry with the ordinary publish tool."
	s.register(InternalCommandDefinition{
		Name: metadata.CommandName, Module: "docs", Mutating: true,
		RequiredPermissionsAll: []authorization.Permission{authorization.PermDocsPublish},
		Tool:                   &metadata,
		Execute: func(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
			run, err := s.resolveDockChatRun(ctx, meta)
			if err != nil {
				return nil, err
			}
			if !isSlackDockRun(run) || slackDocsScopeFrom(ctx) == nil {
				return nil, fmt.Errorf("this publishing tool requires an authenticated Slack request")
			}
			if s.dockChatRepo == nil {
				return nil, fmt.Errorf("Slack chat is unavailable")
			}
			chat, err := s.dockChatRepo.GetByID(ctx, meta.WorkspaceID, *run.DockChatID)
			if err != nil {
				return nil, err
			}
			if chat == nil || !chat.SlackThread || chat.UserID != meta.ActorID || chat.ActiveRunID == nil || *chat.ActiveRunID != run.ID {
				return nil, fmt.Errorf("this Slack request is no longer active")
			}
			var req struct {
				DocumentID string `json:"document_id"`
			}
			if err := decodeStrictInternalCommandInput(input, &req); err != nil {
				return nil, err
			}
			if s.docsDocumentService == nil || s.agentService == nil || s.agentService.runMessageRepo == nil {
				return nil, fmt.Errorf("Slack publishing is unavailable")
			}
			doc, err := s.docsDocumentService.Get(ctx, strings.TrimSpace(req.DocumentID))
			if err != nil {
				return nil, err
			}
			if doc == nil || doc.WorkspaceID != meta.WorkspaceID || !slackDocsScopeFrom(ctx).canRead(doc) {
				return nil, errCommandNotFound("document")
			}
			messages, err := s.agentService.runMessageRepo.ListByRun(ctx, run.WorkspaceID, run.ID)
			if err != nil {
				return nil, err
			}
			authorized := slackLatestPublishRequest(messages, meta.ActorID, doc)
			if authorized && !slackLatestPublishRequest(messages, meta.ActorID, &model.DocsDocument{ID: doc.ID}) {
				scope := slackDocsScopeFrom(ctx)
				count, err := s.docsDocumentService.docRepo.CountAccessibleTitle(ctx, meta.WorkspaceID, doc.Title, scope.spaces, scope.draftViewer)
				if err != nil {
					return nil, err
				}
				authorized = count == 1
			}
			if !authorized {
				return nil, errCommandInput("Publishing needs a direct request for this document. Show its link and ask the requester to reply in Slack: Publish helpin://documents/%s . Keep the document unpublished and wait for that reply.", doc.ID)
			}
			return s.executePublishDocument(ctx, meta, input)
		},
	})
}

// Deliberately accept only a direct, single-document instruction. Compound,
// conditional and ambiguous requests get a concrete clarification in Slack.
// This parser is a bounded authorization check, not an intent classifier.
var slackDirectPublishRequest = regexp.MustCompile(`(?i)^(?:please\s+|can you\s+|could you\s+)?(?:publish|republish)\s+(.+)$`)

func slackLatestPublishRequest(messages []model.AgentRunMessage, actorID string, doc *model.DocsDocument) bool {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != "user" {
			continue
		}
		// Never fall back to an older authorization after a new human restriction.
		if actorID == "" || m.ActorUserID == nil || *m.ActorUserID != actorID || m.DeliveryStatus == "failed" {
			return false
		}
		text := m.Content
		for _, pattern := range dockChatUntrustedContextPatterns {
			text = pattern.ReplaceAllString(text, "")
		}
		return slackPublishRequestMatches(strings.TrimSpace(text), doc)
	}
	return false
}

func slackPublishRequestMatches(text string, doc *model.DocsDocument) bool {
	if doc == nil {
		return false
	}
	match := slackDirectPublishRequest.FindStringSubmatch(text)
	if len(match) != 2 {
		return false
	}
	target := strings.TrimSpace(strings.TrimRight(match[1], ".!?"))
	// Slack encodes a pasted URL as <url|label> or <url>.
	if strings.HasPrefix(target, "<") && strings.HasSuffix(target, ">") {
		target, _, _ = strings.Cut(strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">"), "|")
	}
	if target == "helpin://documents/"+doc.ID || target == doc.ID {
		return true
	}
	if u, err := url.Parse(target); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.RawQuery == "" && u.Fragment == "" && strings.HasSuffix(u.Path, "/docs/documents/"+doc.ID) {
		return true
	}
	for _, prefix := range []string{"the document ", "document ", "the article ", "article "} {
		if strings.HasPrefix(strings.ToLower(target), prefix) {
			target = strings.TrimSpace(target[len(prefix):])
			break
		}
	}
	return strings.TrimSpace(doc.Title) != "" && strings.EqualFold(strings.Trim(target, "\"'`“”"), strings.TrimSpace(doc.Title))
}
