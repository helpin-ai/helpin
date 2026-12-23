package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type activityToolSummary struct {
	last, outcome string
	blocked       bool
	results       []model.AutomationWorkResult
}

// Only successful outputs from these product tools can identify work. Never use
// input arguments, URLs, agent-authored prose, or the run's completion status.
var activityActions = map[string]string{
	"create_document":                  "Created",
	"edit_document":                    "Updated",
	"write_document_content":           "Updated",
	"update_document_metadata":         "Updated",
	"update_document_block":            "Updated",
	"insert_document_block":            "Updated",
	"insert_document_artifact":         "Updated",
	"insert_document_image":            "Updated",
	"publish_document":                 "Published",
	"publish_requested_document":       "Published",
	"publish_document_change_proposal": "Proposed changes to",
	"create_task":                      "Created",
	"create_task_batch":                "Created",
	"update_task":                      "Updated",
	"update_task_state":                "Updated",
	"add_task_comment":                 "Commented on",
	"add_pm_comment":                   "Commented on",
	"send_support_reply":               "Replied in",
	"reply_to_support_conversation":    "Replied in",
	"add_support_conversation_note":    "Added a note to",
	"create_support_conversation":      "Created",
}

var activityOutcomeTools = append(slices.Sorted(maps.Keys(activityActions)), "escalate_to_human")

type activityToolOutput struct {
	ID             string
	Status         string
	DocumentID     string                `json:"document_id"`
	ContentID      string                `json:"content_id"`
	TaskID         string                `json:"task_id"`
	EntityType     string                `json:"entity_type"`
	EntityID       string                `json:"entity_id"`
	ConversationID string                `json:"conversation_id"`
	MessageID      string                `json:"message_id"`
	CommentID      string                `json:"comment_id"`
	BlockID        string                `json:"block_id"`
	BlockIDs       []string              `json:"block_ids"`
	ChangedBlocks  []struct{ ID string } `json:"changed_blocks"`
	ProposalID     string                `json:"proposal_id"`
	Tasks          []struct {
		TaskID string `json:"task_id"`
	} `json:"tasks"`
}

func summarizeActivityTools(raw json.RawMessage, summary activityToolSummary) activityToolSummary {
	var calls []runtimeToolInvocation
	if json.Unmarshal(raw, &calls) != nil {
		return summary
	}
	for _, call := range calls {
		if call.ToolName == "" {
			continue
		}
		summary.last = call.ToolName
		summary.blocked = false
		if call.ToolName == "finish_turn" {
			var work dockTurnWork
			work.record(call.ToolName, call.Status, call.Error != "", call.Input)
			summary.blocked = work.finish == "blocked"
			continue
		}
		switch call.Status {
		case "", "ok", "success", "succeeded", "completed":
		default:
			continue
		}
		if call.Error != "" {
			continue
		}
		action := activityActions[call.ToolName]
		if action == "" && call.ToolName != "escalate_to_human" {
			continue
		}
		var out activityToolOutput
		if json.Unmarshal([]byte(call.OutputSummary), &out) != nil {
			continue
		}
		if call.ToolName == "escalate_to_human" && out.Status == "escalated" {
			summary.outcome = "handed_off"
		}
		if call.ToolName == "send_support_reply" && out.Status == "sent" && out.MessageID != "" {
			summary.outcome = "reply_sent"
		}
		summary.results = append(summary.results, out.workResults(call.ToolName, action)...)
	}
	return summary
}

func (out activityToolOutput) workResults(tool, action string) []model.AutomationWorkResult {
	var results []model.AutomationWorkResult
	add := func(kind, id, detail, anchor string) {
		// The target-bound support tool historically returned only the sent message ID.
		if !(tool == "send_support_reply" && id == "") && uuid.Validate(id) != nil {
			return
		}
		if detail != "" && uuid.Validate(anchor) != nil {
			return
		}
		results = append(results, model.AutomationWorkResult{EntityType: kind, EntityID: id, Action: action, DetailType: detail, DetailID: anchor})
	}
	switch tool {
	case "send_support_reply", "reply_to_support_conversation":
		if out.Status == "sent" {
			add("support_conversation", out.ConversationID, "message", out.MessageID)
		}
	case "add_support_conversation_note", "create_support_conversation":
		if tool == "create_support_conversation" || out.Status == "created" {
			add("support_conversation", out.ConversationID, "message", out.MessageID)
		}
	case "add_task_comment", "add_pm_comment":
		if out.EntityType == "task" {
			add("task", out.EntityID, "comment", out.CommentID)
		}
	case "create_task", "update_task", "update_task_state":
		add("task", out.TaskID, "", "")
	case "create_task_batch":
		for _, task := range out.Tasks {
			add("task", task.TaskID, "", "")
		}
	case "create_document":
		add("document", out.ID, "", "")
	case "publish_document_change_proposal":
		if out.Status == "submitted" {
			add("document", out.DocumentID, "proposal", out.ProposalID)
		}
	case "edit_document", "update_document_block", "insert_document_block", "write_document_content", "insert_document_image", "insert_document_artifact":
		if out.ContentID == "" {
			break
		}
		block := out.BlockID
		if len(out.ChangedBlocks) > 0 {
			block = out.ChangedBlocks[0].ID
		}
		if len(out.BlockIDs) > 0 {
			block = out.BlockIDs[0]
		}
		if uuid.Validate(block) == nil {
			add("document", out.DocumentID, "block", block)
		} else {
			add("document", out.DocumentID, "", "")
		}
	case "publish_document", "publish_requested_document":
		if out.Status == model.DocStatusPublished {
			add("document", out.DocumentID, "", "")
		}
	case "update_document_metadata":
		add("document", out.DocumentID, "", "")
	}
	return results
}

func visibleActivityResults(results []model.AutomationWorkResult, targets map[string]automationActivityTargetInfo) []model.AutomationWorkResult {
	var visible []model.AutomationWorkResult
	seen := map[[4]string]bool{}
	// Newest confirmed destination first, with repeated writes to the same location collapsed.
	for i := len(results) - 1; i >= 0; i-- {
		result := results[i]
		key := [4]string{result.EntityType, result.EntityID, result.DetailType, result.DetailID}
		info, ok := targets[result.EntityType+":"+result.EntityID]
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		result.Title = info.title
		if info.key != "" {
			result.Title = strings.TrimSuffix(info.key+" · "+info.title, " · ")
		}
		visible = append(visible, result)
	}
	return visible
}

var activityTargetModules = map[string]struct {
	module model.ModuleID
	read   authorization.Permission
}{
	"document":             {model.ModuleDocs, authorization.PermDocsRead},
	"task":                 {model.ModulePM, authorization.PermPMRead},
	"epic":                 {model.ModulePM, authorization.PermPMRead},
	"support_conversation": {model.ModuleSupport, authorization.PermSupportRead},
	"crm_deal":             {model.ModuleCRM, authorization.PermCRMRead},
	"crm_contact":          {model.ModuleCRM, authorization.PermCRMRead},
	"crm_company":          {model.ModuleCRM, authorization.PermCRMRead},
}

func (s *AutomationInventoryService) filterActivityModules(ctx context.Context, workspaceID string, actor *authorization.Actor, ids map[string][]string) error {
	// Trusted internal callers can resolve original targets. HTTP requests carry the workspace actor.
	if actor == nil {
		return nil
	}
	var modules []model.ModuleID
	if s.activityAuthz != nil && actor.WorkspaceID == workspaceID {
		var err error
		modules, err = s.activityAuthz.AccessibleModules(ctx, actor)
		if err != nil {
			return err
		}
	}
	for kind, access := range activityTargetModules {
		if !slices.Contains(modules, access.module) || !s.activityAuthz.Can(actor, access.read) {
			delete(ids, kind)
		}
	}
	return nil
}

// Record full command receipts before the runtime truncates transcript tool summaries.
func (s *InternalCommandService) recordActivityWork(ctx context.Context, run *model.AgentRun, tool string, output json.RawMessage) {
	action := activityActions[tool]
	if action == "" {
		return
	}
	var out activityToolOutput
	if json.Unmarshal(output, &out) != nil {
		return
	}
	if tool == "send_support_reply" && out.ConversationID == "" && run.TargetType == "support_conversation" {
		out.ConversationID = run.TargetID
	}
	var results []model.AutomationWorkResult
	for _, result := range out.workResults(tool, action) {
		if result.EntityID != "" {
			results = append(results, result)
		}
	}
	if err := s.agentRunRepo.RecordWorkResults(ctx, run.ID, results); err != nil {
		// The domain write has already succeeded. Reporting it as a tool failure could repeat it.
		slog.ErrorContext(ctx, "could not record activity destinations", "run_id", run.ID, "tool", tool, "error", err)
	}
}
