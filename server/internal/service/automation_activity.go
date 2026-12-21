package service

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func (s *AutomationInventoryService) SetActivitySources(messages *repository.AgentRunMessageRepository, chats *DockChatService, spaces *DocsSpaceService, authz *authorization.AuthzService) {
	s.activityMessages = messages
	s.activityChats = chats
	s.activitySpaces = spaces
	s.activityAuthz = authz
}

func (chats *DockChatService) visibleActivityChats(ctx context.Context, workspaceID string, ids []string) (map[string]repository.ActivityChatTitle, error) {
	result := make(map[string]repository.ActivityChatTitle)
	actor := authorization.GetActor(ctx)
	if len(ids) == 0 || chats == nil || chats.authz == nil || actor == nil || actor.WorkspaceID != workspaceID ||
		!chats.authz.CanAny(actor, authorization.PermPMRead, authorization.PermDocsRead, authorization.PermCRMRead) {
		return result, nil
	}
	modules, err := chats.authz.AccessibleModules(ctx, actor)
	if err != nil {
		return nil, err
	}
	visible, err := chats.chatRepo.ActivityChatTitles(ctx, workspaceID, actor.UserID, modules, ids)
	if err != nil {
		return nil, err
	}
	for _, chat := range visible {
		result[chat.ID] = chat
	}
	return result, nil
}

func (s *AutomationInventoryService) enrichActivityRuns(ctx context.Context, workspaceID string, items []model.AutomationTriggerExecutionListItem, agentNames, actorNames map[string]string) error {
	if s.runRepo == nil {
		return nil
	}
	var ids []string
	for _, item := range items {
		if item.RunID != nil {
			ids = append(ids, *item.RunID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	runs, err := s.runRepo.ListByIDs(ctx, workspaceID, ids)
	if err != nil {
		return err
	}
	byID := make(map[string]*model.AgentRun, len(runs))
	var chatIDs []string
	for i := range runs {
		run := &runs[i]
		byID[run.ID] = run
		if run.DockChatID != nil {
			chatIDs = append(chatIDs, *run.DockChatID)
		}
	}
	chats, err := s.activityChats.visibleActivityChats(ctx, workspaceID, chatIDs)
	if err != nil {
		return err
	}
	var visibleIDs, requestIDs []string
	for _, run := range runs {
		if run.DockChatID != nil {
			chat, visible := chats[*run.DockChatID]
			if !visible {
				continue
			}
			if !chat.FlowBuilder {
				requestIDs = append(requestIDs, run.ID)
			}
		}
		visibleIDs = append(visibleIDs, run.ID)
	}
	requests := map[string]string{}
	if s.activityMessages != nil && len(requestIDs) > 0 {
		messages, err := s.activityMessages.FirstActivityRequests(ctx, workspaceID, requestIDs)
		if err != nil {
			return err
		}
		for _, message := range messages {
			requests[message.RunID] = activityRequestTitle(message)
		}
	}
	tools := make(map[string]activityToolSummary)
	if s.activityMessages != nil && len(visibleIDs) > 0 {
		messages, err := s.activityMessages.ActivityTools(ctx, workspaceID, visibleIDs, activityOutcomeTools)
		if err != nil {
			return err
		}
		for _, message := range messages {
			tools[message.RunID] = summarizeActivityTools(message.ToolInvocations, tools[message.RunID])
		}
	}
	if actor := authorization.GetActor(ctx); actor != nil && actor.WorkspaceID == workspaceID && len(visibleIDs) > 0 {
		receipts, err := s.runRepo.WorkResults(ctx, workspaceID, visibleIDs)
		if err != nil {
			return err
		}
		for _, receipt := range receipts {
			summary := tools[receipt.RunID]
			summary.results = append(summary.results, receipt.AutomationWorkResult)
			tools[receipt.RunID] = summary
		}
	}
	for i := range items {
		item := &items[i]
		run := byID[derefString(item.RunID)]
		if run == nil {
			continue
		}
		if strings.HasPrefix(item.ExecutionID, "run:") {
			*item = automationActivityItemForRun(*run, agentNames)
		}
		describeActivityRun(item, run, chats, requests[run.ID], tools[run.ID], actorNames)
	}
	return nil
}

func describeActivityRun(item *model.AutomationTriggerExecutionListItem, run *model.AgentRun, chats map[string]repository.ActivityChatTitle, request string, summary activityToolSummary, actorNames map[string]string) {
	item.RunStatus, item.PauseReason = model.NormalizeAgentRunStatus(run.Status, run.PauseReason, run.ApprovalState, run.ExecutionStage)
	item.RunCreatedAt = &run.CreatedAt
	item.LocalExecution = model.IsLocalAgentRun(run)
	if item.StartedAt == nil {
		item.StartedAt = run.StartedAt
	}
	if item.CompletedAt == nil {
		item.CompletedAt = run.CompletedAt
	}
	if item.ActorID == nil {
		item.ActorID = run.TriggeredByUserID
	}
	if name := actorNames[derefString(item.ActorID)]; name != "" {
		item.ActorName = strPtr(name)
	}
	item.LastStep = summary.last
	// Older support replies only carried the message ID. The run target identifies its conversation.
	for _, result := range summary.results {
		if result.EntityID == "" && result.EntityType == "support_conversation" && run.TargetType == "support_conversation" {
			result.EntityID = run.TargetID
		}
		if result.EntityID != "" {
			item.Results = append(item.Results, result)
		}
	}
	if run.DockChatID != nil {
		if chat, ok := chats[*run.DockChatID]; ok {
			item.ChatID, item.ChatTitle = chat.ID, strings.TrimSpace(chat.Title)
			title := strings.TrimSpace(chat.Title)
			if request != "" {
				title = request
			}
			if title != "" {
				switch {
				case chat.SourceRuleID != "":
					title = "Edit flow · " + title
				case chat.TemplateKey != "":
					title = "Set up flow · " + title
				}
			}
			item.ActivityTitle = activityShortTitle(title)
		}
		return
	}
	if item.ErrorMessage == nil {
		item.ErrorMessage = run.ErrorMessage
	}
	var input model.AgentRunInputPayload
	_ = json.Unmarshal(run.Input, &input)
	if input.Event != nil && input.Event.GitHub != nil && input.Event.GitHub.PullRequest != nil {
		item.PullRequestNumber = input.Event.GitHub.PullRequest.Number
		if item.TargetTitle == nil {
			item.TargetTitle = nilIfEmpty(input.Event.GitHub.RepoFullName)
		}
	}
	switch run.TargetType {
	case "support_conversation":
		item.ActivityTitle = summary.outcome
	case model.HelpAssistantTurnTarget:
		// Earlier runs recorded the question at the end of the generated prompt.
		const marker = "\nNew question:\n"
		if i := strings.LastIndex(input.AdditionalContext, marker); i >= 0 {
			item.ActivityTitle = activityShortTitle(input.AdditionalContext[i+len(marker):])
		}
	}
}

func activityRequestTitle(message model.AgentRunMessage) string {
	request := chatHistoryContent(message)
	// Older rows may end partway through a context block. Fall back to the
	// chat title if there is no authored text before it.
	for _, tag := range []string{"<previous_conversation>", dockChatPageContextOpenTag, "<flow_builder_instructions>"} {
		request, _, _ = strings.Cut(request, tag)
	}
	return activityShortTitle(request)
}

func activityShortTitle(title string) string {
	return truncateRunes(strings.Join(strings.Fields(title), " "), 160)
}
