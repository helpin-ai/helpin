package service

// support.send_reply / support.escalate_to_human: the only ways a support
// chat run's output reaches the visitor. send_reply re-validates the agent's
// grounding server-side (claims vs the run's evidence snapshot, numeric
// checks and confidence threshold) and converts failures
// into the existing escalation machinery. MCP-backed replies also receive a
// semantic review of customer scope, grounding, and privacy.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const (
	supportReplyKindConversational = "conversational"

	supportReplyModelLabel = "agent-runtime"
)

// SetSupportReplyDependencies wires the collaborators used by the
// send_reply/escalate tools.
func (s *InternalCommandService) SetSupportReplyDependencies(supportAI *SupportAIService, processingRepo *repository.AIMessageProcessingRepository, meter *AIUsageMeter) {
	s.supportAIService = supportAI
	s.supportProcessingRepo = processingRepo
	s.supportUsageMeter = meter
}

// supportReplyGateInput feeds the pure server-side reply gate.
type supportReplyGateInput struct {
	Kind          string
	Contract      *AIResponseContract
	Evidence      []KnowledgeSearchResult
	Threshold     float64
	MCPAssessment *supportMCPReplyAssessment
}

// supportReplyGateResult is the gate's verdict.
type supportReplyGateResult struct {
	OK                bool
	Confidence        float64
	EscalationReason  string
	ValidationOutcome string
	ValidationReasons []string
	UnsupportedClaims []AIResponseClaim
}

// evaluateSupportReplyGate re-validates an agent-produced reply exactly the
// way the pipeline validated its own answers: evidence-grounded claims and
// numeric matching for answers, a weighted confidence score vs the workspace
// threshold. Scores from different turns are not customer satisfaction signals;
// conversation-level handoff decisions belong to the support lifecycle.
func evaluateSupportReplyGate(input supportReplyGateInput) supportReplyGateResult {
	kind := normalizeSupportReplyKind(input.Kind)
	result := supportReplyGateResult{ValidationOutcome: supportValidationPass}
	if supportReplyCitesWebResearch(input.Evidence, input.Contract) {
		result.ValidationOutcome = "unapproved_source"
		result.EscalationReason = "answer_validation_" + result.ValidationOutcome
		return result
	}

	if kind == supportReplyKindAnswer {
		validation := validateSupportAnswer(SupportQueryPlanContract{}, supportEvidenceCoverage{}, input.Evidence, input.Contract)
		result.ValidationOutcome = validation.Outcome
		result.ValidationReasons = validation.Reasons
		result.UnsupportedClaims = validation.UnsupportedClaims
		if validation.Outcome != supportValidationPass {
			result.EscalationReason = "answer_validation_" + validation.Outcome
			return result
		}
	}

	confidence := evaluateConfidence(input.Evidence, input.Contract, kind != supportReplyKindAnswer)
	for _, item := range input.Evidence {
		if item.SourceType != "external_mcp" {
			continue
		}
		var valid bool
		confidence, valid = supportMCPReplyConfidence(input.MCPAssessment, input.Contract.Confidence)
		if !valid {
			result.ValidationOutcome = supportValidationUngrounded
			result.EscalationReason = "mcp_reply_not_supported"
			return result
		}
		break
	}
	result.Confidence = confidence
	if (kind == supportReplyKindAnswer || input.MCPAssessment != nil) && confidence < input.Threshold {
		result.EscalationReason = "low_confidence"
		return result
	}

	result.OK = true
	return result
}

// supportReplyCitesWebResearch also rejects legacy evidence saved before the
// web fallback was removed. Relabeling a reply must not bypass the boundary.
func supportReplyCitesWebResearch(evidence []KnowledgeSearchResult, response *AIResponseContract) bool {
	if response == nil {
		return false
	}
	citations := make(map[string]bool)
	for _, id := range response.SourceDocIDs {
		citations[id] = true
	}
	for _, claim := range response.Claims {
		for _, id := range claim.EvidenceIDs {
			citations[id] = true
		}
	}
	for _, source := range evidence {
		if source.SourceType == supportChildSourceOfficialWeb && (citations[source.ID] || citations[source.ReferenceID]) {
			return true
		}
	}
	return false
}

func normalizeSupportReplyKind(kind string) string {
	switch strings.TrimSpace(strings.ToLower(kind)) {
	case supportReplyKindClarify:
		return supportReplyKindClarify
	case supportReplyKindConversational:
		return supportReplyKindConversational
	case supportReplyKindConfirm:
		return supportReplyKindConfirm
	default:
		return supportReplyKindAnswer
	}
}

func (s *InternalCommandService) registerSupportReplyCommands() {
	s.registerSupportSkipReplyCommand()
	s.registerSupportProgressCommand()
	s.registerSupportVerificationCommand()
	s.register(InternalCommandDefinition{
		Name:                 "support.send_reply",
		Module:               "support",
		Mutating:             true,
		SupportedTargetTypes: supportCommandTargetTypes,
		Tool: &commandtools.RuntimeToolMetadata{
			CommandName: "support.send_reply",
			Alias:       "send_support_reply",
			Category:    "Support",
			Description: "Send your reply to the visitor. For public product facts, first call search_knowledge. Cite knowledge evidence IDs or MCP tool names for each material claim. The server re-validates grounding and confidence. For customer-specific findings, cite the exact MCP tool name in evidence_ids and source_doc_ids. The server uses its latest read-only result this customer turn and checks customer scope, factual support, and privacy. If findings are team-only, put them in a private note or handoff and use escalate_to_human without customer_update. When child work is pending, a conversational acknowledgment keeps the customer turn open. Wait for the child result and then send the final answer. For a useful answer that also needs team action, use escalate_to_human with a grounded customer_update instead of sending first. Never claim or promise an action without a successful result. The entire message is checked, regardless of reply_kind. Otherwise this must be the final successful action of the turn. If the tool returns rewrite_required, rewrite once in customer-facing language and call it again.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"content":               map[string]any{"type": "string", "description": "The reply text shown to the visitor."},
					"reply_kind":            map[string]any{"type": "string", "enum": []string{"answer", "clarify", "conversational", "confirmation"}, "description": "answer = factual answer needing evidence; clarify = asking the visitor a question; conversational = greeting/small talk or a brief acknowledgment while child work is pending; confirmation = confirming the visitor's issue is resolved."},
					"confidence":            map[string]any{"type": "number", "description": "Your 0-1 confidence that the reply is correct and grounded."},
					"source_doc_ids":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Knowledge evidence_id values or exact MCP tool names backing the reply. MCP citations use the latest lookup this customer turn."},
					"claims":                supportClaimsSchema("Each material factual claim in the reply mapped to the evidence ids that support it. Required for reply_kind=answer."),
					"resolves_conversation": map[string]any{"type": "boolean", "description": "True only when the visitor confirmed their issue is resolved."},
				},
				"required":             []string{"content", "reply_kind", "confidence"},
				"additionalProperties": false,
			},
		},
		Execute: s.executeSupportSendReply,
	})

	s.register(InternalCommandDefinition{
		Name:                 "support.escalate_to_human",
		Module:               "support",
		Mutating:             true,
		SupportedTargetTypes: supportCommandTargetTypes,
		Tool: &commandtools.RuntimeToolMetadata{
			CommandName: "support.escalate_to_human",
			Alias:       "escalate_to_human",
			Category:    "Support",
			Description: "Hand the conversation to a human teammate. For a human request or refusal of AI or automated replies, immediately use reason=customer_requested_human and omit customer_update. Also use when the request is risky (billing disputes, account deletion, legal), or the permitted research fallback cannot produce a grounded answer. Use this for feature requests or feedback that need team action as well. For other handoffs, include a grounded customer_update when you can also provide a useful answer or workaround. The server saves the team brief and changes ownership together, then sends the checked update with the availability-aware handoff message. Do not announce a handoff yourself. After calling this, end your turn without sending another reply. The teammate fields become a card the support team reads first: keep each one short and plain, say each fact once, and leave a field out when you have nothing new for it.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"reason":                 map[string]any{"type": "string", "description": "Short machine reason, e.g. customer_requested, out_of_scope, risky_request, cannot_answer."},
					"overview":               commandtools.SupportNoteOverviewSchema(),
					"reason_note":            map[string]any{"type": "string", "description": "Optional plain sentence saying why a person is needed, when the reason code alone is vague, e.g. \"Refunds need a teammate's decision.\""},
					"issue_key":              map[string]any{"type": "string", "description": "Optional stable key for the visitor's issue."},
					"investigation_kind":     map[string]any{"type": "string", "enum": []string{"suspected_product_bug"}, "description": "Optional background repository investigation after handover, only for suspected product bugs supported by current evidence and workspace skills. Omit for billing, account and how-to requests."},
					"investigation_question": map[string]any{"type": "string", "maxLength": 700, "description": "Focused code question with observed behavior and repository hints from workspace skills. Requires investigation_kind and a stable issue_key. Technical detail and record IDs belong here, not in the teammate fields. Internal only; do not include credentials. Never wait for this investigation."},
					"investigation_focus":    map[string]any{"type": "string", "description": "With investigation_kind: what the code check will look at, in plain words the support team understands, e.g. \"How approving a post sets its publishing time\". No code, file names or IDs."},
					"issue_summary":          map[string]any{"type": "string", "description": "One short sentence adding the essential context behind the headline. Omit if the headline is sufficient. No record IDs, field names or raw values. The other fields must not repeat it."},
					"checked": map[string]any{"type": "array", "maxItems": 5, "description": "What you looked up and what it showed, one point per item, in plain words a support teammate understands. Keep names and dates; leave out record IDs, field names and raw values. Distinguish AI suggestions from customer-confirmed actions and never invent completed actions.", "items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"tool":    map[string]any{"type": "string", "description": "Exact name of the tool the finding came from, e.g. search_knowledge. The server shows that tool's source next to the finding and drops findings from tools you did not use."},
							"finding": map[string]any{"type": "string", "maxLength": 700, "description": "What it showed, e.g. \"Refund policy: full refund within 14 days of payment.\" or \"Nothing about exporting reports.\""},
						},
						"required":             []string{"finding"},
						"additionalProperties": false,
					}},
					"unresolved_questions": map[string]any{"type": "array", "maxItems": 5, "items": map[string]any{"type": "string", "maxLength": 700}, "description": "Only a specific question still open that the issue summary doesn't already say, e.g. \"Which workspace was the import in?\" Usually omit. Internal only; do not repeat sensitive credentials."},
					"unavailable_data":     map[string]any{"type": "array", "maxItems": 5, "items": map[string]any{"type": "string"}, "description": "Kinds of data you needed to answer but none of your tools can provide, e.g. \"Payment history\". Name the kind of data, not a product, unless a workspace skill names the product. Omit it when one of your tools covers that data, even if you did not use it."},
					"help_article_gap":     map[string]any{"type": "string", "description": "Only when search_knowledge found nothing that answers this: what the help articles are missing, e.g. \"How to export reports to CSV\"."},
					"customer_update":      map[string]any{"type": "string", "maxLength": 600, "description": "Optional concise answer, documented workaround, or verified account finding for the customer in their language. Cite each fact in claims using exact search_knowledge evidence IDs or read-only MCP tool names. Do not claim or promise a handoff, notification, account change, or future team work. The server validates the full update and includes it with the handoff message in the same operation; an unsafe update is omitted without delaying handoff."},
					"claims":               supportClaimsSchema("Each fact in customer_update mapped to exact knowledge evidence IDs or MCP tool names. Required with customer_update."),
				},
				"required":             []string{"reason", "overview"},
				"additionalProperties": false,
			},
		},
		Execute: s.executeSupportEscalate,
	})
}

func supportReplyRunMatches(run *model.AgentRun, meta model.InternalCommandContext, conv *model.SupportConversation) bool {
	return run != nil && run.WorkspaceID == conv.WorkspaceID && run.TargetType == "support_conversation" && run.TargetID == conv.ID &&
		(meta.AgentID == "" || meta.AgentID == run.AgentID) &&
		(run.ID == derefString(conv.AIActiveRunID) || (conv.AIControlVersion == 0 && derefString(conv.AIActiveRunID) == ""))
}

func (s *InternalCommandService) executeSupportSendReply(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	return s.executeSupportReply(ctx, meta, input, false)
}

// Use the same public projection that the answering agent received. Merged
// conversations can contain private text the current audience cannot see.
func (s *SupportAIService) supportReplySource(ctx context.Context, conv *model.SupportConversation, id string) (*model.SupportMessage, error) {
	if conv.MergeRevision == 0 {
		msg, err := s.messageRepo.GetByID(ctx, id)
		if err != nil || msg == nil {
			return nil, err
		}
		if msg.WorkspaceID != conv.WorkspaceID || msg.ConversationID != conv.ID || msg.IsInternal || msg.SenderType != "customer" {
			return nil, nil
		}
		if stopped, err := s.messageRepo.ScreeningInterrupted(ctx, msg); err != nil || stopped {
			return nil, err
		}
		return msg, nil
	}
	history, err := s.messageRepo.ListForSupportAI(ctx, conv.WorkspaceID, conv.ID, false)
	if err != nil {
		return nil, err
	}
	for i := range history {
		if history[i].ID == id && history[i].SenderType == "customer" {
			if stopped, err := s.messageRepo.ScreeningInterrupted(ctx, &history[i]); err != nil || stopped {
				return nil, err
			}
			return &history[i], nil
		}
	}
	return nil, nil
}

// progressOnly shares publication and ownership fences without settling the turn.
func (s *InternalCommandService) executeSupportReply(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage, progressOnly bool) (json.RawMessage, error) {
	supportAI := s.supportAIService
	if supportAI == nil {
		return nil, fmt.Errorf("support reply service is not configured")
	}
	conversationID := commandConversationTargetID(meta)
	if conversationID == "" && meta.TargetType != supportPreviewTarget {
		return nil, fmt.Errorf("send_reply requires a support conversation target")
	}
	var req struct {
		Content              string            `json:"content"`
		ReplyKind            string            `json:"reply_kind"`
		Confidence           float64           `json:"confidence"`
		SourceDocIDs         []string          `json:"source_doc_ids"`
		Claims               []AIResponseClaim `json:"claims"`
		ResolvesConversation bool              `json:"resolves_conversation"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse send reply input: %w", err)
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return nil, errCommandInput("content is required")
	}
	if supportReplyIsPlaceholder(content) {
		return mustJSON(map[string]any{
			"status":      "rewrite_required",
			"reason":      "placeholder_text",
			"next_action": "Nothing was sent: the content is placeholder text, not a message. Write the actual customer-facing message and retry the same tool, or use escalate_to_human or skip_support_reply if no reply should be sent.",
		}), nil
	}
	if disclosures := supportReplyInternalProcessDisclosures(content); len(disclosures) > 0 {
		return mustJSON(map[string]any{
			"status":      "rewrite_required",
			"reason":      "internal_process_disclosure",
			"violations":  disclosures,
			"next_action": "Rewrite once in customer-facing language without internal process details, then retry the same tool. A progress acknowledgment is not a final answer.",
		}), nil
	}

	if meta.TargetType == supportPreviewTarget {
		return s.captureSupportPreviewReply(ctx, meta, req.ReplyKind, &AIResponseContract{Content: content, CanAnswer: true, SourceDocIDs: req.SourceDocIDs, Confidence: req.Confidence, Claims: req.Claims})
	}

	conv, err := supportAI.conversationRepo.GetByID(ctx, meta.WorkspaceID, conversationID, "", model.RoleOwner)
	if err != nil {
		return nil, fmt.Errorf("get conversation: %w", err)
	}
	if conv == nil {
		return nil, errCommandNotFound("conversation")
	}
	if conv.AnonymizedAt != nil {
		return mustJSON(map[string]any{"status": "suppressed", "next_action": "This customer was deleted. The conversation is read-only. End your turn."}), nil
	}

	var replyRunID string
	var run *model.AgentRun
	if meta.RunID != "" {
		run, err = s.resolveCommandRun(ctx, meta)
		if err != nil {
			return nil, err
		}
		if !supportReplyRunMatches(run, meta, conv) {
			return mustJSON(map[string]any{"status": "suppressed", "next_action": "A newer run owns this conversation. End your turn."}), nil
		}
		replyRunID = run.ID
	} else if derefString(conv.AIActiveRunID) != "" {
		return nil, errCommandInput("reply requires this conversation's active run")
	}
	settings, err := supportAI.loadSettings(ctx, meta.WorkspaceID)
	if err != nil {
		return nil, err
	}
	*settings = effectiveSupportAISettings(*settings, conv)
	if !supportAIConversationSupported(conv) {
		s.closeEscalatedSupportCommandRun(ctx, meta)
		return mustJSON(map[string]any{"status": "suppressed", "next_action": "AI replies are not enabled for this message channel. End your turn."}), nil
	}
	// The kill-switch wins even mid-turn: a human took over while the agent
	// was thinking, so the reply is suppressed, not published.
	if model.SupportAIConversationBlocked(conv) {
		s.closeEscalatedSupportCommandRun(ctx, meta)
		return mustJSON(map[string]any{
			"status":      "suppressed",
			"next_action": "A human owns this conversation now. End your turn without sending anything.",
		}), nil
	}

	if s.supportProcessingRepo == nil {
		return nil, fmt.Errorf("support processing repository is not configured")
	}
	turn, err := s.supportProcessingRepo.LatestProcessingForConversation(ctx, meta.WorkspaceID, conversationID)
	if err != nil {
		return nil, fmt.Errorf("load support turn: %w", err)
	}
	if turn == nil {
		s.closeEscalatedSupportCommandRun(ctx, meta)
		return mustJSON(map[string]any{"status": "suppressed", "next_action": "This customer turn already has an outcome. Stop; wait for a new customer message."}), nil
	}

	if turn.ValidationRepairUsed {
		req.ReplyKind = supportReplyKindAnswer
	}
	source, err := supportAI.supportReplySource(ctx, conv, turn.SourceMessageID)
	if err != nil {
		return nil, fmt.Errorf("load support source message: %w", err)
	}
	if source == nil || !model.SupportAIReplyAllowed(*settings, conv, source) || !shouldAutomaticallyProcessSupportAI(*settings) {
		if err := s.supportProcessingRepo.MarkCompleted(ctx, turn.ID, nil, 0); err != nil {
			return nil, err
		}
		s.closeEscalatedSupportCommandRun(ctx, meta)
		return mustJSON(map[string]any{"status": "suppressed", "next_action": "AI replies are not enabled for this message channel. End your turn."}), nil
	}

	agentID := strings.TrimSpace(derefString(settings.AIAgentID))
	if agentID == "" {
		return nil, fmt.Errorf("no support AI agent is configured")
	}

	// Rebuild the evidence the agent actually saw this run.
	var evidence []KnowledgeSearchResult
	if run != nil && s.supportRunEvidenceRepo != nil {
		rows, listErr := s.supportRunEvidenceRepo.ListByRun(ctx, meta.WorkspaceID, run.ID)
		if listErr != nil {
			slog.WarnContext(ctx, "send_reply: load run evidence failed", "error", listErr, "run_id", run.ID)
		}
		evidence = supportEvidenceFromRows(rows)
	}

	contract := &AIResponseContract{
		Content:      content,
		CanAnswer:    true,
		SourceDocIDs: req.SourceDocIDs,
		Confidence:   req.Confidence,
		Claims:       req.Claims,
	}
	audit, err := s.agentService.supportToolAudit(ctx, run)
	if err != nil {
		return mustJSON(map[string]any{"status": "evidence_unavailable", "next_action": "Nothing was sent. The lookup history could not be verified. Hand off with escalate_to_human without customer_update."}), nil
	}
	mcpEvidence, customerEmail, mcpErr := s.supportMCPReplyEvidence(ctx, audit, conv, source, contract)
	var verifiedCheck repository.SupportReplyCheck
	if errors.Is(mcpErr, errSupportTeamOnly) {
		if progressOnly || req.ReplyKind != supportReplyKindAnswer || !shouldCreatePublicSupportAIReply(*settings) {
			return supportTeamOnlyResult(), nil
		}
		projected, check := s.verifiedWidgetAnswer(ctx, run, audit, conv, source, contract)
		if check == nil {
			return supportTeamOnlyResult(), nil
		}
		verifiedCheck = check
		content, req.SourceDocIDs, req.ResolvesConversation = contract.Content, contract.SourceDocIDs, false
		mcpEvidence, customerEmail, mcpErr = []KnowledgeSearchResult{projected}, normalizedWidgetEmail(conv.CustomerEmail), nil
		evidence = nil
	}
	if mcpErr != nil {
		reason := "Private evidence is unavailable."
		var inputErr *CommandError
		if errors.As(mcpErr, &inputErr) {
			reason = inputErr.Message
		} else {
			slog.WarnContext(ctx, "load MCP reply evidence", "conversation_id", conversationID, "error", mcpErr)
		}
		return mustJSON(map[string]any{"status": "evidence_unavailable", "reason": reason, "next_action": "Resolve the stated issue with one narrow lookup or focused clarification; hand off if it cannot be resolved. Do not repeat the same reply or relabel it conversational."}), nil
	}
	var mcpAssessment *supportMCPReplyAssessment
	if len(mcpEvidence) > 0 {
		evidence = append(evidence, mcpEvidence...)
		mcpAssessment, err = supportAI.reviewSupportMCPReply(ctx, meta.WorkspaceID, conversationID, customerEmail, source.Content, contract, evidence)
		if err != nil {
			slog.WarnContext(ctx, "MCP reply review unavailable", "workspace_id", meta.WorkspaceID, "conversation_id", conversationID, "error", err)
			return mustJSON(map[string]any{"status": "evidence_unavailable", "next_action": "The account finding could not be verified. Ask a focused clarification or hand off; do not send it as a conversational reply."}), nil
		}
	}
	supportAI.publishProgress(meta.WorkspaceID, conversationID, supportAIProgressFinalizing)
	gate := evaluateSupportReplyGate(supportReplyGateInput{
		Kind:          req.ReplyKind,
		Contract:      contract,
		Evidence:      evidence,
		Threshold:     settings.AIConfidenceThreshold,
		MCPAssessment: mcpAssessment,
	})
	if !gate.OK {
		repairDecision := "excluded_validation"
		var repairErr error
		if supportReplyCanRepairEvidence(gate) {
			if mcpAssessment != nil {
				repairDecision = "excluded_mcp_review"
			} else {
				var allowed bool
				allowed, repairErr = s.supportProcessingRepo.ClaimValidationRepair(ctx, meta.WorkspaceID, turn.ID)
				switch {
				case repairErr != nil:
					repairDecision = "reservation_error"
				case allowed:
					repairDecision = "offered"
				case turn.ValidationRepairUsed:
					repairDecision = "exhausted"
				default:
					repairDecision = "inactive_or_concurrent"
				}
			}
		}
		supportAI.recordSupportAIAnswerTrace(ctx, meta.WorkspaceID, conversationID, turn.SourceMessageID, turn.SourceMessageID, meta.AgentID,
			SupportQueryPlanContract{}, evidence, contract, supportEvidenceCoverage{},
			supportAnswerValidation{Outcome: gate.ValidationOutcome, Reasons: gate.ValidationReasons, UnsupportedClaims: gate.UnsupportedClaims, RepairDecision: repairDecision},
			gate.Confidence, req.ReplyKind, "validation_rejected", false, nil)
		slog.InfoContext(ctx, "support reply validation repair decision",
			"workspace_id", meta.WorkspaceID, "conversation_id", conversationID,
			"run_id", replyRunID, "source_message_id", turn.SourceMessageID,
			"validation_outcome", gate.ValidationOutcome, "repair_decision", repairDecision)
		if repairErr != nil {
			return nil, fmt.Errorf("claim validation repair: %w", repairErr)
		}
		if repairDecision == "offered" {
			evidenceIDs := make([]string, 0, len(evidence))
			for _, item := range evidence {
				evidenceIDs = append(evidenceIDs, item.ID)
			}
			return mustJSON(map[string]any{
				"status": "rewrite_required", "reason": gate.EscalationReason,
				"validation_reasons": gate.ValidationReasons, "unsupported_claims": gate.UnsupportedClaims,
				"available_evidence_ids": evidenceIDs,
				"next_action":            "Nothing was sent. You have one correction attempt: copy complete evidence_id values exactly into claims and source_doc_ids; never abbreviate them. Only cite passages that support the claim. Correct unsupported numeric claims using their cited evidence, or retrieve missing approved evidence, then call send_reply again as an answer. Do not bypass validation by relabeling the reply. If unsupported, hand off.",
			}), nil
		}
		slog.WarnContext(ctx, "send_reply: reply gate rejected runtime answer",
			"workspace_id", meta.WorkspaceID,
			"conversation_id", conversationID,
			"reason", gate.EscalationReason,
			"validation_outcome", gate.ValidationOutcome,
			"computed_confidence", gate.Confidence,
			"required_confidence", settings.AIConfidenceThreshold,
			"proposed_confidence", req.Confidence,
			"source_doc_ids", req.SourceDocIDs)
		sourceMessageID := source.ID
		// Keep the held answer so a teammate can check it and send it themselves,
		// unless the account review found it unsafe or about someone else.
		held := SupportHandoffBrief{ExpectedRunID: replyRunID}
		if mcpAssessment == nil || (mcpAssessment.CustomerScoped && mcpAssessment.Safe) {
			held.HeldReply = content
		}
		held.Checked, _, held.CheckedKnown = s.supportHandoffChecks(ctx, meta, nil)
		if escErr := supportAI.EscalateToHumanForMessageWithIssue(ctx, meta.WorkspaceID, conversationID, sourceMessageID, gate.EscalationReason, "", "", held); escErr != nil {
			return nil, fmt.Errorf("handoff after reply validation: %w", escErr)
		}
		if outcome, err := s.checkSupportHandoffCommitted(ctx, meta, conversationID); err != nil || outcome != nil {
			return outcome, err
		}
		s.settleSupportSource(ctx, meta.WorkspaceID, conversationID, sourceMessageID)
		supportAI.publishTypingIndicator(ctx, meta.WorkspaceID, conversationID, false)
		s.closeEscalatedSupportCommandRun(ctx, meta)
		return mustJSON(map[string]any{
			"status":      "escalated",
			"reason":      gate.EscalationReason,
			"next_action": "The reply did not pass server validation and the conversation was handed to a human. End your turn without sending anything else.",
		}), nil
	}

	reviewInput := newSupportReplyReview(source.Content, contract, evidence)
	reviewInput.AccountVerified = mcpAssessment != nil
	reviewInput.CompletedActions = supportActionReceipts(audit.calls, audit.runtimeID, conv.ID, source.CreatedAt)
	if outcome, err := s.checkSupportReplyActions(ctx, meta, conv, source, turn, reviewInput, replyRunID); err != nil || outcome != nil {
		return outcome, err
	}

	kind := normalizeSupportReplyKind(req.ReplyKind)
	progressState := ""
	progressStatus, progressNextAction := "awaiting_result", supportProgressNextAction
	if progressOnly {
		progressState = supportAIProgressChecking
		progressStatus, progressNextAction = "continuing", supportContinueNextAction
	}
	if !progressOnly && kind == supportReplyKindConversational && replyRunID != "" && s.commandBarService != nil && s.commandBarService.planRepo != nil {
		pending, pendingErr := s.commandBarService.planRepo.HasPendingSupportResult(ctx, meta.WorkspaceID, conversationID, replyRunID)
		if pendingErr != nil {
			return nil, fmt.Errorf("load pending support work: %w", pendingErr)
		}
		if pending {
			progressState = supportAIProgressChecking
		}
	}
	if progressState != "" && turn.Status == "waiting_for_result" {
		return mustJSON(map[string]any{"status": progressStatus, "next_action": progressNextAction}), nil
	}
	// An acknowledgment would arrive as its own email, so email customers get
	// only the finished answer. The turn stays open while child work runs.
	if progressState != "" && model.SupportAIReplyChannel(conv, source) == "email" {
		next := supportEmailProgressNextAction
		if !progressOnly {
			next = supportEmailAwaitingResultNextAction
		}
		return mustJSON(map[string]any{"status": progressStatus, "sent": false, "next_action": next}), nil
	}
	// Claims cite chunk ids; AISources are keyed by reference ids — translate.
	referenceByID := make(map[string]string, len(evidence))
	for _, item := range evidence {
		referenceByID[item.ID] = item.ReferenceID
	}
	sourceRefIDs := make([]string, 0, len(req.SourceDocIDs))
	for _, id := range req.SourceDocIDs {
		if ref, ok := referenceByID[id]; ok && ref != "" {
			sourceRefIDs = append(sourceRefIDs, ref)
		}
	}
	sources := buildAISources(sourceRefIDs, evidence)
	var message *model.SupportMessage
	publicAllowed := shouldCreatePublicSupportAIReply(*settings)
	if conv.Channel == "portal" {
		contacts, accessErr := repository.NewCustomerPortalRepository(supportAI.conversationRepo.DB()).ContactsForEmail(ctx, meta.WorkspaceID, derefString(conv.CustomerEmail))
		if accessErr != nil || !evaluatePortalEligibility(settings.EffectivePortalAccessMode(), contacts).Eligible {
			supportAI.stopPortalAITurn(ctx, meta.WorkspaceID, conversationID)
			return mustJSON(map[string]any{"status": "suppressed", "next_action": "Portal access changed. End your turn."}), nil
		}
		var dispatch struct{ ModeAtEnqueue string }
		if err := supportAI.conversationRepo.DB().WithContext(ctx).Table("support_portal_ai_dispatches").
			Select("mode_at_enqueue").Where("source_message_id = ? AND workspace_id = ?", source.ID, meta.WorkspaceID).
			Take(&dispatch).Error; err != nil {
			supportAI.stopPortalAITurn(ctx, meta.WorkspaceID, conversationID)
			return mustJSON(map[string]any{"status": "suppressed", "next_action": "Portal AI authorization changed. End your turn."}), nil
		}
		publicAllowed = publicAllowed && dispatch.ModeAtEnqueue == "ai_first"
	}
	if publicAllowed {
		if verifiedCheck == nil && len(mcpEvidence) > 0 && !supportAI.privateAudienceCurrent(ctx, conv, source, customerEmail) {
			return supportTeamOnlyResult(), nil
		}
		if conv.Channel == "portal" {
			ctx = context.WithValue(ctx, portalAIReplyChannelKey{}, true)
		}
		message, err = supportAI.publishAIReply(ctx, meta.WorkspaceID, conversationID, agentID, content, supportReplyModelLabel, 0, gate.Confidence, sources, kind, "", "", progressState, conv.CustomerEmail, conv.CustomerPhone, verifiedCheck, turn.ID, replyRunID)
	} else {
		message, err = supportAI.publishAIInternalNote(ctx, meta.WorkspaceID, conversationID, agentID, "Suggested reply:\n\n"+content, supportReplyModelLabel, 0, gate.Confidence, sources, kind, "", "", progressState, conv.CustomerEmail, conv.CustomerPhone, turn.ID, replyRunID)
	}
	if errors.Is(err, errSupportTeamOnly) {
		return supportTeamOnlyResult(), nil
	}
	if errors.Is(err, errSupportTurnSettled) {
		return mustJSON(map[string]any{"status": "suppressed", "next_action": "This customer turn already has an outcome. End your turn."}), nil
	}
	if err != nil {
		return nil, fmt.Errorf("publish reply: %w", err)
	}

	if req.ResolvesConversation && kind == supportReplyKindConfirm {
		if updateErr := resolveSupportAIConversation(ctx, supportAI.conversationRepo.DB(), conv, "confirmed", time.Now().UTC()); updateErr != nil {
			slog.WarnContext(ctx, "mark confirmed resolution failed", "error", updateErr, "conversation_id", conversationID)
		} else if conv.AnonymousID != nil && strings.TrimSpace(*conv.AnonymousID) != "" {
			// The visitor is usually still in the widget: show the new status
			// (and the satisfaction prompt) without a reconnect.
			supportAI.publishVisitorConversationsRefresh(ctx, meta.WorkspaceID, *conv.AnonymousID)
		}
	}

	if progressState != "" {
		supportAI.publishProgress(meta.WorkspaceID, conversationID, progressState)
		return mustJSON(map[string]any{"status": progressStatus, "message_id": message.ID, "next_action": progressNextAction}), nil
	}

	triggerMessageID := turn.SourceMessageID
	s.consumeSupportReplyBilling(ctx, meta.WorkspaceID, conversationID, message.ID)
	// Answer trace feeds coverage analytics (the retrieval trace was emitted
	// by search_knowledge; this one records the delivered outcome).
	supportAI.recordSupportAIAnswerTrace(ctx, meta.WorkspaceID, conversationID, message.ID,
		triggerMessageID, agentID, SupportQueryPlanContract{}, evidence, contract,
		supportEvidenceCoverage{}, supportAnswerValidation{Outcome: gate.ValidationOutcome, Reasons: gate.ValidationReasons, UnsupportedClaims: gate.UnsupportedClaims},
		gate.Confidence, kind, "runtime_tool", false, nil)
	supportAI.publishTypingIndicator(ctx, meta.WorkspaceID, conversationID, false)

	return mustJSON(map[string]any{
		"status":      "sent",
		"message_id":  message.ID,
		"confidence":  gate.Confidence,
		"next_action": "Reply delivered. End your turn now; do not call send_support_reply again until the visitor responds.",
	}), nil
}

const supportProgressNextAction = "Acknowledgment delivered; the customer is still waiting for an answer. End this runtime turn and wait for the child result. When it arrives, call send_support_reply with the final answer; do not wait for another visitor message or repeat the acknowledgment."

const (
	supportEmailProgressNextAction       = "Nothing was sent: email customers get only the finished answer, never a progress message. Continue the investigation now using your assigned tools, then send_support_reply or escalate_to_human. Do not call send_support_progress again. If you launch child research, end this runtime turn after the launch and resume when its result arrives."
	supportEmailAwaitingResultNextAction = "Nothing was sent: email customers get only the finished answer, never an acknowledgment. End this runtime turn without another reply and wait for the child result. When it arrives, call send_support_reply with the final answer or escalate_to_human."
)

func supportReplyInternalProcessDisclosures(content string) []string {
	lower := strings.ToLower(content)
	phrases := []string{
		"knowledge base",
		"search_knowledge",
		"search results",
		"i searched",
		"i'm searching",
		"i am searching",
		"let me search",
		"i'll search",
		"retrieval",
		"evidence id",
		"evidence_id",
		"source ranking",
		"child agent",
		"sub-agent",
		"sub agent",
		"agent run",
		"repository inspection",
		"confidence threshold",
		"confidence calculation",
		"internal tooling",
	}
	matches := make([]string, 0)
	for _, phrase := range phrases {
		if strings.Contains(lower, phrase) {
			matches = append(matches, phrase)
		}
	}
	return matches
}

func (s *InternalCommandService) executeSupportEscalate(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	supportAI := s.supportAIService
	if supportAI == nil {
		return nil, fmt.Errorf("support reply service is not configured")
	}
	conversationID := commandConversationTargetID(meta)
	if conversationID == "" {
		return nil, fmt.Errorf("escalate_to_human requires a support conversation target")
	}
	var req struct {
		Reason                string                  `json:"reason"`
		ReasonNote            string                  `json:"reason_note"`
		Overview              *supportNoteOverview    `json:"overview"`
		IssueKey              string                  `json:"issue_key"`
		IssueSummary          string                  `json:"issue_summary"`
		InvestigationKind     string                  `json:"investigation_kind"`
		InvestigationQuestion string                  `json:"investigation_question"`
		InvestigationFocus    string                  `json:"investigation_focus"`
		Checked               []supportHandoffFinding `json:"checked"`
		AttemptedSteps        []string                `json:"attempted_steps"`
		UnresolvedQuestions   []string                `json:"unresolved_questions"`
		UnavailableData       []string                `json:"unavailable_data"`
		HelpArticleGap        string                  `json:"help_article_gap"`
		CustomerUpdate        string                  `json:"customer_update"`
		Claims                []AIResponseClaim       `json:"claims"`
	}
	if err := json.Unmarshal(input, &req); err != nil {
		return nil, fmt.Errorf("parse escalate input: %w", err)
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "agent_requested"
	}
	sourceMessageID := s.supportTurnSourceMessageID(ctx, meta.WorkspaceID, conversationID)
	var escalationRunID, customerUpdate string
	brief := SupportHandoffBrief{InvestigationKind: req.InvestigationKind, InvestigationQuestion: req.InvestigationQuestion, InvestigationFocus: req.InvestigationFocus, Issue: req.IssueSummary, AttemptedSteps: req.AttemptedSteps, UnresolvedQuestions: req.UnresolvedQuestions, ReasonNote: req.ReasonNote, UnavailableData: req.UnavailableData}
	brief.Overview = req.Overview
	for _, item := range req.Checked {
		brief.Checked = append(brief.Checked, SupportHandoffCheck{Finding: item.Finding})
	}
	if meta.TargetType != supportPreviewTarget && meta.RunID != "" {
		conv, err := supportAI.conversationRepo.GetByID(ctx, meta.WorkspaceID, conversationID, "", model.RoleOwner)
		if err != nil {
			return nil, err
		}
		run, err := s.resolveCommandRun(ctx, meta)
		if err != nil {
			return nil, err
		}
		if run != nil {
			escalationRunID = run.ID
		}
		if conv == nil || model.SupportAIConversationBlocked(conv) || (conv.AIControlVersion > 0 && (run == nil || derefString(conv.AIActiveRunID) != run.ID)) {
			return mustJSON(map[string]any{"status": "suppressed", "next_action": "Ownership changed. End your turn."}), nil
		}
		brief.ExpectedControlVersion = &conv.AIControlVersion
		brief.ExpectedMessageID = derefString(conv.LastPublicMessageID)
		if systemEventForEscalationReason(reason) != model.SystemEventCustomerRequestedHuman {
			customerUpdate = s.checkedSupportHandoffUpdate(ctx, meta, conv, sourceMessageID, req.CustomerUpdate, req.Claims)
		}
		var used map[string]bool
		brief.Checked, used, brief.CheckedKnown = s.supportHandoffChecks(ctx, meta, req.Checked)
		// A docs gap is only credible after the help articles were searched.
		if used["search_knowledge"] {
			brief.HelpArticleGap = req.HelpArticleGap
		}
	}
	if meta.TargetType == supportPreviewTarget {
		brief.InvestigationKind = ""
		brief.InvestigationQuestion = ""
	}
	brief.ExpectedRunID, brief.CustomerUpdate = escalationRunID, customerUpdate
	if err := supportAI.EscalateToHumanForMessageWithIssue(ctx, meta.WorkspaceID, conversationID, sourceMessageID, reason, strings.TrimSpace(req.IssueKey), strings.TrimSpace(req.IssueSummary), brief); err != nil {
		return nil, fmt.Errorf("escalate: %w", err)
	}
	if outcome, err := s.checkSupportHandoffCommitted(ctx, meta, conversationID); err != nil || outcome != nil {
		return outcome, err
	}
	s.settleSupportSource(ctx, meta.WorkspaceID, conversationID, sourceMessageID)
	supportAI.publishTypingIndicator(ctx, meta.WorkspaceID, conversationID, false)
	s.closeEscalatedSupportCommandRun(ctx, meta)
	return mustJSON(map[string]any{
		"status":      "escalated",
		"next_action": "The conversation was handed to a human with an availability-aware message. End your turn without sending anything else.",
	}), nil
}

// closeEscalatedSupportCommandRun synchronously terminates the live runtime
// after ownership passes to a human. Waiting for the pause hook or 30-second
// sweep leaves a window in which the model can issue more searches/replies.
func (s *InternalCommandService) closeEscalatedSupportCommandRun(ctx context.Context, meta model.InternalCommandContext) {
	if s == nil || s.supportRunCloser == nil {
		return
	}
	run, err := s.resolveCommandRun(ctx, meta)
	if err != nil || run == nil {
		if err != nil {
			slog.WarnContext(ctx, "close escalated support run: resolve failed", "error", err, "run_id", meta.RunID)
		}
		return
	}
	if _, err := s.supportRunCloser.CancelRun(ctx, run.WorkspaceID, run.ID, ""); err != nil {
		slog.WarnContext(ctx, "close escalated support run failed", "error", err, "run_id", run.ID, "conversation_id", run.TargetID)
	}
}

// settleSupportSource only settles the source captured before handoff. A
// cancellation callback may race with return and a newer customer turn.
func (s *InternalCommandService) settleSupportSource(ctx context.Context, workspaceID, conversationID, sourceMessageID string) {
	if s.supportProcessingRepo == nil || sourceMessageID == "" {
		return
	}
	if err := s.supportProcessingRepo.CompleteSource(ctx, workspaceID, conversationID, sourceMessageID); err != nil {
		slog.WarnContext(ctx, "settle support source", "error", err, "conversation_id", conversationID)
	}
}

func (s *InternalCommandService) supportTurnSourceMessageID(ctx context.Context, workspaceID, conversationID string) string {
	if s.supportProcessingRepo != nil {
		if row, err := s.supportProcessingRepo.LatestProcessingForConversation(ctx, workspaceID, conversationID); err == nil && row != nil {
			return row.SourceMessageID
		}
	}
	if s.supportAIService == nil {
		return ""
	}
	history, err := s.supportAIService.messageRepo.ListForSupportAI(ctx, workspaceID, conversationID, false)
	if err != nil {
		slog.WarnContext(ctx, "load support turn history", "conversation_id", conversationID, "error", err)
		return ""
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].SenderType == "customer" {
			return history[i].ID
		}
	}
	return ""
}

// consumeSupportReplyBilling intentionally does not charge runtime-delivered
// replies because their model work is already covered by the agent-run usage.
func (s *InternalCommandService) consumeSupportReplyBilling(context.Context, string, string, string) {
}

func supportReplyCanRepairEvidence(gate supportReplyGateResult) bool {
	if (gate.ValidationOutcome != supportValidationNumeric && gate.ValidationOutcome != supportValidationUngrounded) || len(gate.ValidationReasons) == 0 {
		return false
	}
	for _, reason := range gate.ValidationReasons {
		// unsupported_claim means no cited ID resolved, not a semantic verdict.
		if reason != "unsupported_claim" && !strings.HasPrefix(reason, "unsupported_numeric:") {
			return false
		}
	}
	return true
}
