package service

// SupportChatService runs a support conversation as a long-lived agent-runtime
// chat-mode run (Echo). It replaces the in-app LLM pipeline: deterministic
// pre-gates stay here (state machine, idempotency, locks, hard-phrase
// escalation, caps, budget), the reasoning happens in the runtime, and
// support.send_reply / escalate_to_human are the only output paths.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// supportChatMaxAITurns is an absolute per-conversation ceiling on AI
// turns, in addition to the configured answer-turn limit.
const supportChatMaxAITurns = 30

// SupportChatService owns the conversation↔chat-run lifecycle.
type SupportChatService struct {
	investigationRepo *repository.SupportInvestigationRepository
	conversationRepo  *repository.SupportConversationRepository
	messageRepo       *repository.SupportMessageRepository
	processingRepo    *repository.AIMessageProcessingRepository
	runRepo           *repository.AgentRunRepository
	planRepo          *repository.CommandBarPlanRepository
	agentService      *AgentService
	runCloser         supportChatRunCloser
	supportAIService  *SupportAIService
	evidenceRepo      *repository.SupportRunEvidenceRepository
	followUpService   *SupportFollowUpService
	jev               *SupportJevService
}

// SetResearchEvidenceDependencies wires the store used to turn completed
// read-only child research into server-validatable support evidence.
func (s *SupportChatService) SetResearchEvidenceDependencies(evidenceRepo *repository.SupportRunEvidenceRepository) {
	if s == nil {
		return
	}
	s.evidenceRepo = evidenceRepo
}

type supportChatRunCloser interface {
	CancelRun(ctx context.Context, workspaceID, runID, actorID string) (*model.AgentRun, error)
}

// NewSupportChatService creates a SupportChatService.
func NewSupportChatService(
	conversationRepo *repository.SupportConversationRepository,
	messageRepo *repository.SupportMessageRepository,
	processingRepo *repository.AIMessageProcessingRepository,
	runRepo *repository.AgentRunRepository,
	planRepo *repository.CommandBarPlanRepository,
	agentService *AgentService,
	supportAIService *SupportAIService,
) *SupportChatService {
	if supportAIService != nil {
		supportAIService.runCloser = agentService
	}
	svc := &SupportChatService{
		conversationRepo: conversationRepo,
		messageRepo:      messageRepo,
		processingRepo:   processingRepo,
		runRepo:          runRepo,
		planRepo:         planRepo,
		agentService:     agentService,
		runCloser:        agentService,
		supportAIService: supportAIService,
	}
	if supportAIService != nil {
		supportAIService.verificationReady = svc.wakeVerifiedQuestion
	}
	if supportAIService != nil && supportAIService.db != nil {
		svc.investigationRepo = repository.NewSupportInvestigationRepository(supportAIService.db)
	}
	return svc
}

// HandleVisitorMessage is the consumer entry point for one visitor message:
// deterministic pre-gates, then start / resume / defer the conversation's
// chat run. Errors bubble to the NATS consumer for retry; exhausted retries
// escalate to a human (the caller's responsibility).
func (s *SupportChatService) HandleVisitorMessage(ctx context.Context, workspaceID, conversationID string, msg *model.SupportMessage) (retErr error) {
	if !supportAIMessageEligible(msg) {
		return nil
	}
	supportAI := s.supportAIService
	settings, err := supportAI.loadSettings(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("load support settings: %w", err)
	}
	portalMessage := msg.ViaChannel != nil && strings.EqualFold(*msg.ViaChannel, "portal")
	if !portalMessage && !shouldAutomaticallyProcessSupportAI(*settings) {
		return nil
	}

	conv, err := s.conversationRepo.GetByID(ctx, workspaceID, conversationID, "", model.RoleOwner)
	if err != nil {
		return fmt.Errorf("get conversation: %w", err)
	}
	*settings = effectiveSupportAISettings(*settings, conv)
	if !shouldAutomaticallyProcessSupportAI(*settings) {
		if conv != nil && conv.Channel == "portal" {
			supportAI.stopPortalAITurn(ctx, workspaceID, conversationID)
		}
		return nil
	}
	if conv != nil && conv.Channel == "portal" {
		var dispatch struct{ ModeAtEnqueue string }
		if err := s.conversationRepo.DB().WithContext(ctx).Table("support_portal_ai_dispatches").
			Select("mode_at_enqueue").Where("workspace_id = ? AND conversation_id = ? AND source_message_id = ?", workspaceID, conversationID, msg.ID).
			Take(&dispatch).Error; err != nil {
			return nil
		}
		contacts, err := repository.NewCustomerPortalRepository(s.conversationRepo.DB()).ContactsForEmail(ctx, workspaceID, derefString(conv.CustomerEmail))
		if err != nil {
			return fmt.Errorf("check portal AI customer access: %w", err)
		}
		if !evaluatePortalEligibility(settings.EffectivePortalAccessMode(), contacts).Eligible {
			supportAI.stopPortalAITurn(ctx, workspaceID, conversationID)
			return nil
		}
	}
	agentID := strings.TrimSpace(derefString(settings.AIAgentID))
	if agentID == "" {
		return nil
	}
	if !supportAIConversationSupported(conv) || !model.SupportAIReplyAllowed(*settings, conv, msg) {
		return nil
	}

	// State machine gates (straight port of the pipeline's checks).
	if model.SupportAIConversationBlocked(conv) || !model.SupportAIReplyAllowed(*settings, conv, msg) {
		return nil
	}
	switch derefString(conv.AIState) {
	case "escalated":
		return nil
	case "resolved":
		// Visitor came back after resolution: reopen for AI handling.
		pending := "pending"
		if err := s.conversationRepo.UpdateFields(ctx, workspaceID, conversationID, map[string]any{
			"status":      model.SupportConversationStatusOpen,
			"resolved_at": nil, "ai_resolved_at": nil, "ai_resolution_type": nil,
			"ai_state":   &pending,
			"flow_state": model.SupportConversationFlowStateAIHandling,
		}); err != nil {
			return fmt.Errorf("reopen resolved conversation: %w", err)
		}
		conv.Status = model.SupportConversationStatusOpen
		conv.AIState = &pending
	}

	// Idempotency: one turn per source message, ever.
	processing, ok, err := s.processingRepo.BeginAttempt(ctx, workspaceID, msg.ID, conversationID)
	if err != nil {
		return fmt.Errorf("claim support message: %w", err)
	}
	if !ok {
		return nil
	}

	defer func() {
		if retErr == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.processingRepo.FailAttempt(cleanupCtx, processing); err != nil {
			slog.ErrorContext(cleanupCtx, "support chat: release failed attempt", "workspace_id", workspaceID, "conversation_id", conversationID, "message_id", msg.ID, "error", err)
		}
	}()

	// Per-conversation serialization.
	lockKey := "support:ai:lock:" + conversationID
	if !supportAI.acquireLock(ctx, lockKey) {
		// Another turn is being set up right now — park this message; the
		// pause hook drains it.
		_ = s.processingRepo.MarkDeferred(ctx, processing.ID)
		return nil
	}
	defer supportAI.releaseLock(ctx, lockKey)

	// Turn caps.
	history, err := s.messageRepo.ListForSupportAI(ctx, workspaceID, conversationID, false)
	if err != nil {
		return err
	}
	// Use the same audience and quote-safe projection for both parts of the
	// turn. Later arrivals are handled by their own delivery, never as history.
	sourceIndex := -1
	for i := range history {
		if history[i].ID == msg.ID {
			sourceIndex = i
			visible := history[i]
			visible.Attachments = msg.Attachments
			msg = &visible
			break
		}
	}
	if sourceIndex < 0 {
		// A deleted or no-longer-shared message must not fall back to the event body.
		return s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
	}
	turn := newSupportChatTurn(history[:sourceIndex], *msg)
	if turn.content == "" {
		return s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
	}
	sanitized := sanitizeConversationHistory(history, msg.ID)
	if countAgentAITurns(sanitized, agentID) >= supportChatMaxAITurns ||
		countMaxFollowupAITurns(sanitized, agentID) >= settings.AIMaxFollowups {
		if err := supportAI.EscalateToHumanForMessage(ctx, workspaceID, conversationID, msg.ID, "max_followups_reached"); err != nil {
			return fmt.Errorf("turn cap escalation: %w", err)
		}
		_ = s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
		return nil
	}

	commonRoute := ""
	if err == nil && conv.Channel != "portal" {
		commonRoute = classifySupportCommonMessage(conv, msg, history)
	}
	if commonRoute == "" && s.jev != nil && err == nil {
		handled, assessErr := s.assessJevHandoff(ctx, conv, msg, history)
		if assessErr != nil {
			return assessErr
		}
		if handled {
			return s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
		}
	}

	// Budget gates.
	agent, err := s.agentService.GetAgent(ctx, workspaceID, agentID)
	if err != nil || agent == nil {
		if escErr := supportAI.EscalateToHumanForMessage(ctx, workspaceID, conversationID, msg.ID, "llm_provider_unavailable"); escErr != nil {
			return fmt.Errorf("agent unavailable escalation: %w", escErr)
		}
		_ = s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
		return nil
	}
	if !supportAI.checkTokenBudget(agent) {
		if err := supportAI.EscalateToHumanForMessage(ctx, workspaceID, conversationID, msg.ID, "token_budget_exhausted"); err != nil {
			return fmt.Errorf("budget escalation: %w", err)
		}
		_ = s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
		return nil
	}
	if !supportAI.consumeDailyReplyBudget(ctx, workspaceID) {
		if err := supportAI.EscalateToHumanForMessage(ctx, workspaceID, conversationID, msg.ID, "token_budget_exhausted"); err != nil {
			return fmt.Errorf("daily budget escalation: %w", err)
		}
		_ = s.processingRepo.MarkCompleted(ctx, processing.ID, nil, 0)
		return nil
	}

	supportAI.publishTypingIndicator(ctx, workspaceID, conversationID, true)
	if commonRoute == supportGreetingOperation {
		handled, err := s.replyToInitialGreeting(ctx, conv, msg, agent, processing, *settings)
		if err != nil || handled {
			supportAI.publishTypingIndicator(ctx, workspaceID, conversationID, false)
			return err
		}
	}

	if feedback := supportVisitorFeedbackContext(history, *msg); feedback != "" {
		turn.content = feedback + "\n\n" + turn.content
	}
	return s.startOrResumeChatRun(ctx, conv, agent, processing, turn)
}

// startOrResumeChatRun delivers one composed turn into the conversation's
// chat run, creating or succeeding it as needed. Mirrors the dock lifecycle
// with one difference: a message arriving mid-turn is deferred, not rejected.
func (s *SupportChatService) startOrResumeChatRun(ctx context.Context, conv *model.SupportConversation, agent *model.Agent, processing *model.AIMessageProcessing, turn supportChatTurn) error {
	workspaceID := conv.WorkspaceID
	var currentRun *model.AgentRun
	if conv.AIActiveRunID != nil && strings.TrimSpace(*conv.AIActiveRunID) != "" {
		run, err := s.runRepo.GetByID(ctx, workspaceID, *conv.AIActiveRunID)
		if err != nil {
			return fmt.Errorf("get chat run: %w", err)
		}
		currentRun = run
	}

	switch {
	case currentRun == nil || !model.IsAgentRunActiveStatus(currentRun.Status):
		return s.startSupportChatRun(ctx, conv, agent, turn, currentRun, nil)
	case model.IsAgentRunPausedStatus(currentRun.Status):
		if currentRun.PauseReason != model.AgentRunPauseReasonUserMessage {
			// Paused on an interaction (approval etc.) — park the message;
			// the pause hook or sweep delivers it when the turn settles.
			return s.processingRepo.MarkDeferred(ctx, processing.ID)
		}
		if s.privateSupportContext(ctx, currentRun) {
			return s.startSupportChatRun(ctx, conv, agent, turn, currentRun, nil)
		}
		if _, err := s.agentService.SendRunMessage(ctx, workspaceID, currentRun.ID, "", model.SendAgentRunMessageRequest{Content: turn.resumeContent()}); err != nil {
			if isChatRunExpiredError(err) {
				return s.startSupportChatRun(ctx, conv, agent, turn, currentRun, nil)
			}
			return fmt.Errorf("resume chat run: %w", err)
		}
		return nil
	default:
		// Mid-turn: queue-and-coalesce.
		return s.processingRepo.MarkDeferred(ctx, processing.ID)
	}
}

// New visitor turns after a private investigation start with public history
// only. Avoid loading the runtime transcript on ordinary unconnected chats.
func (s *SupportChatService) privateSupportContext(ctx context.Context, run *model.AgentRun) bool {
	if s.agentService == nil || s.agentService.externalMCPService == nil || s.agentService.externalMCPService.repo == nil {
		return false
	}
	bindings, err := s.agentService.externalMCPService.repo.ListRunBindings(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return true
	}
	if len(bindings) == 0 {
		return false
	}
	audit, err := s.agentService.supportToolAudit(ctx, run)
	return err != nil || audit.hasPrivateLookup()
}

// startSupportChatRun creates a (possibly successor) chat run for the
// conversation with transcript carry-forward and repoints ai_active_run_id.
func (s *SupportChatService) startSupportChatRun(ctx context.Context, conv *model.SupportConversation, agent *model.Agent, turn supportChatTurn, previousRun *model.AgentRun, pendingEvidence []model.SupportRunEvidence) error {
	if !supportAIConversationSupported(conv) {
		return nil
	}
	settings, err := s.supportAIService.loadSettings(ctx, conv.WorkspaceID)
	if err != nil {
		return err
	}
	allowed, err := s.channelAllowsPendingTurn(ctx, *settings, conv)
	if err != nil {
		return err
	}
	if !allowed {
		return nil
	}
	workspaceID := conv.WorkspaceID
	additional, err := s.supportChatLaunchContent(ctx, turn, previousRun)
	if err != nil {
		return err
	}
	var parentRunID *string
	if previousRun != nil {
		parentRunID = &previousRun.ID
	}

	now := time.Now().UTC()
	trigger := &model.AgentRunTriggerContext{
		Source:      model.AgentRunTriggerSourceSystem,
		TriggerType: supportChatTriggerType,
		FiredAt:     &now,
	}
	input, err := buildAgentRunInputPayload("support_conversation", conv.ID, trigger, nil, nil, &additional, nil)
	if err != nil {
		return fmt.Errorf("build support chat input: %w", err)
	}

	run, err := s.agentService.createRun(ctx, createRunParams{
		workspaceID:          workspaceID,
		agent:                agent,
		targetType:           "support_conversation",
		targetID:             conv.ID,
		conversationID:       &conv.ID,
		parentRunID:          parentRunID,
		allowActiveParentRun: parentRunID != nil,
		input:                input,
		trigger:              trigger,
		invocationMode:       model.InvocationModeInteractive,
	})
	if err != nil {
		return fmt.Errorf("start support chat run: %w", err)
	}
	if len(pendingEvidence) > 0 && !s.persistSupportChildEvidence(ctx, run.ID, pendingEvidence) {
		slog.WarnContext(ctx, "support chat: child evidence persistence failed before successor launch",
			"workspace_id", workspaceID, "run_id", run.ID)
	}
	bound, bindErr := s.conversationRepo.BindAIRun(ctx, conv, run.ID, agent.ID)
	if bindErr != nil || !bound {
		s.supportAIService.cancelControlledRun(ctx, workspaceID, conv.ID, run.ID)
		if bindErr != nil {
			return fmt.Errorf("bind support run: %w", bindErr)
		}
		return nil
	}
	conv.AIActiveRunID = &run.ID
	if conv.Channel == "portal" {
		conv.AssignedAgentID = &agent.ID
	}
	s.agentService.publishRunEvent(run, "")
	// Retire a replaced session only after its successor owns the conversation.
	if previousRun != nil && previousRun.ID != run.ID && model.IsAgentRunPausedStatus(previousRun.Status) && s.runCloser != nil {
		if _, err := s.runCloser.CancelRun(ctx, workspaceID, previousRun.ID, ""); err != nil {
			slog.WarnContext(ctx, "support chat: failed to close replaced run", "run_id", previousRun.ID)
		}
	}
	return nil
}

// Email delivery of a widget reply does not authorize AI to answer inbound email.
func supportAIMessageEligible(message *model.SupportMessage) bool {
	if message == nil || message.StopsAutomation() || message.SenderType != "customer" || message.IsInternal || model.IsSupportEmailNotice(message) {
		return false
	}
	channel := strings.ToLower(strings.TrimSpace(derefString(message.ViaChannel)))
	return model.SupportAIChannelSupported(channel) && (channel != "email" || !model.SupportEmailSuppressesAI(message))
}

func supportAIConversationSupported(conversation *model.SupportConversation) bool {
	if conversation == nil {
		return false
	}
	return model.SupportAIChannelSupported(strings.ToLower(strings.TrimSpace(conversation.Channel)))
}

// Recheck the saved choice when queued or child work is resumed. The pending
// source preserves email continuations of widget conversations.
func (s *SupportChatService) channelAllowsPendingTurn(ctx context.Context, settings model.SupportInboxSettings, conv *model.SupportConversation) (bool, error) {
	settings = effectiveSupportAISettings(settings, conv)
	if !shouldAutomaticallyProcessSupportAI(settings) || model.SupportAIConversationBlocked(conv) {
		return false, nil
	}
	var source *model.SupportMessage
	if s.processingRepo != nil {
		row, err := s.processingRepo.LatestProcessingForConversation(ctx, conv.WorkspaceID, conv.ID)
		if err != nil {
			return false, err
		}
		if row != nil {
			source, err = s.supportAIService.supportReplySource(ctx, conv, row.SourceMessageID)
			if source == nil {
				return false, err
			}
			if err != nil {
				return false, err
			}
		}
	}
	return model.SupportAIReplyAllowed(settings, conv, source), nil
}
