package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

const requestedPublishTool = "publish_requested_document"

// Slack retains its existing tool name. Both commands verify the current user request.
func (s *InternalCommandService) registerRequestedPublishCommands() {
	metadata := mustCommandToolMetadata("docs.publish_requested_document")
	s.register(InternalCommandDefinition{
		Name: metadata.CommandName, Module: "docs", Mutating: true,
		RequiredPermissionsAll: []authorization.Permission{authorization.PermDocsPublish},
		Tool:                   metadata, Execute: s.executeRequestedPublish,
	})
	legacy := *metadata
	legacy.CommandName, legacy.Alias = "docs.publish_document_from_slack", slackPublishDocumentTool
	s.register(InternalCommandDefinition{
		Name: legacy.CommandName, Module: "docs", Mutating: true,
		RequiredPermissionsAll: []authorization.Permission{authorization.PermDocsPublish},
		Tool:                   &legacy, Execute: func(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
			if memberDocsScopeFrom(ctx) == nil {
				return nil, fmt.Errorf("this publishing tool requires an authenticated Slack request")
			}
			return s.executeRequestedPublish(ctx, meta, input)
		},
	})
}

func (s *InternalCommandService) executeRequestedPublish(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	run, err := s.resolveCommandRun(ctx, meta)
	if err != nil {
		return nil, err
	}
	actor := authorization.GetActor(ctx)
	if actor == nil || actor.UserID != meta.ActorID || actor.WorkspaceID != run.WorkspaceID || run.AgentID != meta.AgentID || s.authz == nil || !s.authz.Can(actor, authorization.PermDocsPublish) {
		return nil, fmt.Errorf("document publishing requires an authorized workspace member")
	}
	if s.docsDocumentService == nil || s.agentService == nil || s.agentService.runMessageRepo == nil {
		return nil, fmt.Errorf("document publishing is unavailable")
	}
	var saved model.AgentRunInputPayload
	if err := json.Unmarshal(run.Input, &saved); err != nil {
		return nil, err
	}
	if err := s.checkRequestedPublishRun(ctx, run, saved.AllowedTools); err != nil {
		return nil, err
	}
	if run.DockChatID != nil {
		if s.dockChatRepo == nil {
			return nil, fmt.Errorf("chat is unavailable")
		}
		chat, err := s.dockChatRepo.GetByID(ctx, meta.WorkspaceID, *run.DockChatID)
		if err != nil {
			return nil, err
		}
		if chat == nil || chat.SlackThread != isSlackDockRun(run) || chat.ActiveRunID == nil || *chat.ActiveRunID != run.ID || (chat.SlackThread && chat.UserID != actor.UserID) {
			return nil, fmt.Errorf("this chat request is no longer active")
		}
	}
	if memberDocsScopeFrom(ctx) == nil {
		allowed, err := s.authz.CanAccessModule(ctx, actor, model.ModuleDocs)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, errCommandNotFound("Docs module")
		}
		ctx, err = s.withMemberDocsScope(ctx, actor)
		if err != nil {
			return nil, err
		}
	}
	scope := memberDocsScopeFrom(ctx)
	var req struct {
		DocumentID string `json:"document_id"`
	}
	if err := decodeStrictInternalCommandInput(input, &req); err != nil {
		return nil, err
	}
	messages, err := s.agentService.runMessageRepo.ListByRun(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return nil, err
	}
	turn, target := latestDocumentPublishRequest(messages, meta.ActorID)
	if turn == nil || (run.DockChatID == nil && turn.MessageType == "prompt" && (run.ParentRunID != nil || saved.Trigger == nil || saved.Trigger.Source != model.AgentRunTriggerSourceManual)) {
		return nil, errCommandInput("The latest message from the requester must ask to publish.")
	}

	documentID := publishDocumentReferenceID(target)
	if contextualPublishTarget.MatchString(target) {
		documentID, err = s.requestedPublishContext(ctx, run, saved, messages, turn)
	} else if documentID == "" {
		documentID, err = s.docsDocumentService.docRepo.UniqueAccessibleTitleID(ctx, meta.WorkspaceID, publishRequestTitle(target), scope.spaces, scope.draftViewer)
	}
	if err != nil {
		return nil, err
	}
	if documentID == "" {
		return nil, errCommandInput("The request does not select one document. Ask which document to publish.")
	}
	if req.DocumentID != "" && publishDocumentReferenceID(strings.TrimSpace(req.DocumentID)) != documentID {
		return nil, errCommandInput("The selected document differs from the request. Retry with {} to use the requester's document.")
	}
	return s.executePublishDocument(ctx, meta, mustJSON(map[string]string{"document_id": documentID}))
}

// A missing run-level tool list means the run inherits its agent's tools.
func (s *InternalCommandService) checkRequestedPublishRun(ctx context.Context, run *model.AgentRun, tools []string) error {
	if !model.IsAgentRunActiveStatus(run.Status) {
		return fmt.Errorf("this publishing request is no longer active")
	}
	if len(tools) == 0 && s.agentService.agentRepo != nil {
		agent, err := s.agentService.agentRepo.GetByID(ctx, run.WorkspaceID, run.AgentID)
		if err != nil {
			return err
		}
		if agent != nil {
			if !agent.IsSystem && run.AgentVersionID != nil {
				version, err := agentVersionRepoFromAgentRepo(s.agentService.agentRepo).GetByID(ctx, run.WorkspaceID, run.AgentID, *run.AgentVersionID)
				if err != nil {
					return err
				}
				if version == nil {
					return fmt.Errorf("publishing agent version is unavailable")
				}
				applyAgentVersionToAgent(agent, version)
			}
			tools = runtimeAgentFromHelpinAgent(agent, "").AllowedTools
		}
	}
	if slices.Contains(tools, requestedPublishTool) || slices.Contains(tools, "publish_document") ||
		(isSlackDockRun(run) && slices.Contains(tools, slackPublishDocumentTool)) {
		return nil
	}
	return fmt.Errorf("document publishing is unavailable in this run")
}
