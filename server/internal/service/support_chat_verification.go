package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

// The visitor should not have to wait for an agent launch to finish entering
// a code. The committed processing row also survives API restarts.
func (s *SupportChatService) wakeVerifiedQuestion(parent context.Context, workspace, conversation, source string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
		defer cancel()
		if err := s.resumeVerifiedQuestion(ctx, workspace, conversation, source); err != nil {
			slog.WarnContext(ctx, "support verification continuation pending", "conversation_id", conversation)
		}
	}()
}

func (s *SupportChatService) sweepVerifiedQuestions(ctx context.Context, staleAfter time.Duration, limit int) error {
	rows, err := s.processingRepo.ReadyVerifications(ctx, time.Now().Add(-staleAfter), limit)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := s.resumeVerifiedQuestion(ctx, row.WorkspaceID, row.ConversationID, row.SourceMessageID); err != nil {
			slog.WarnContext(ctx, "retry support verification continuation", "conversation_id", row.ConversationID)
		}
	}
	return nil
}

func (s *SupportChatService) resumeVerifiedQuestion(ctx context.Context, workspace, conversation, sourceID string) error {
	// Resolve ownership before claiming. A very fast visitor can finish the
	// form before the previous runtime turn has gone idle.
	v, err := s.conversationRepo.VerificationForConversation(ctx, workspace, conversation, false)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if v == nil || derefString(v.Proof.AISourceMessageID) != sourceID || derefString(v.Proof.AIRunID) == "" ||
		derefString(v.Conversation.AIActiveRunID) != derefString(v.Proof.AIRunID) || v.Conversation.AIControlVersion != v.Proof.AIControlVersion ||
		derefString(v.Conversation.LastPublicMessageID) != sourceID || model.SupportAIConversationBlocked(&v.Conversation) {
		return s.processingRepo.RetireVerifiedQuestion(ctx, workspace, conversation, sourceID)
	}
	run, err := s.runRepo.GetByID(ctx, workspace, *v.Proof.AIRunID)
	if err != nil {
		return err
	}
	if run == nil || run.Status == model.AgentRunStatusCancelled || run.TargetID != conversation || run.TargetType != "support_conversation" || runInputTriggerType(run) != supportChatTriggerType {
		return s.processingRepo.RetireVerifiedQuestion(ctx, workspace, conversation, sourceID)
	}
	if model.IsAgentRunActiveStatus(run.Status) && (!model.IsAgentRunPausedStatus(run.Status) || run.PauseReason != model.AgentRunPauseReasonUserMessage) {
		return nil
	}
	c, err := s.conversationRepo.GetByID(ctx, workspace, conversation, "", model.RoleOwner)
	if err != nil {
		return err
	}
	source, err := s.supportAIService.supportReplySource(ctx, &v.Conversation, sourceID)
	if err != nil {
		return err
	}
	installation, err := s.supportAIService.installationRepo.GetByWorkspace(ctx, workspace)
	if err != nil {
		return err
	}
	purpose := supportVerificationPurpose(source)
	if installation == nil || !installation.Active || !supportVerificationAudience(c, source) ||
		derefString(c.AIActiveRunID) != run.ID || c.AIControlVersion != v.Proof.AIControlVersion || purpose == "" {
		return s.processingRepo.RetireVerifiedQuestion(ctx, workspace, conversation, sourceID)
	}
	effective := effectiveSupportAISettings(parseSettings(installation.Settings), c)
	if !shouldCreatePublicSupportAIReply(effective) || !model.SupportAIReplyAllowed(effective, c, source) || derefString(effective.AIAgentID) != run.AgentID {
		return s.processingRepo.RetireVerifiedQuestion(ctx, workspace, conversation, sourceID)
	}
	state := currentVerification(v, time.Now())
	if state != verificationDone && state != verificationSkipped && state != verificationLocked && state != "signed" {
		return s.processingRepo.RetireVerifiedQuestion(ctx, workspace, conversation, sourceID)
	}
	var agent *model.Agent
	if state == verificationDone && v.Proof.VerifiedAt != nil || state == "signed" {
		agent, err = s.agentService.GetAgent(ctx, workspace, run.AgentID)
		if err != nil {
			return err
		}
	}
	row, err := s.processingRepo.ClaimVerifiedQuestion(ctx, workspace, conversation, sourceID)
	if err != nil || row == nil {
		return err
	}
	// Start a fresh run from the original public question. Neither private
	// investigations nor a claimed verification in chat become evidence.
	if agent != nil && s.supportAIService.checkTokenBudget(agent) {
		turn, eligible, turnErr := s.deferredChatTurn(ctx, []model.AIMessageProcessing{*row})
		if turnErr == nil && len(eligible) == 0 {
			return nil
		}
		if turnErr == nil {
			// Keep the server's verification result separate from visitor text.
			turn.verifiedEmailCheck = purpose
			s.supportAIService.publishTypingIndicator(ctx, workspace, conversation, true)
			if err := s.startSupportChatRun(ctx, c, agent, turn, run, nil); err == nil {
				return nil
			}
			s.supportAIService.publishTypingIndicator(ctx, workspace, conversation, false)
		}
	}
	// Skipping or exhausting a code never restarts the invitation loop.
	brief := SupportHandoffBrief{
		ExpectedRunID: run.ID, ExpectedMessageID: sourceID, ExpectedControlVersion: &c.AIControlVersion,
		ChatOnly: true, Issue: "The visitor needs help with a personal billing question. Check their access before sharing account details.",
	}
	if err := s.supportAIService.EscalateToHumanForMessageWithIssue(ctx, workspace, conversation, sourceID, "cannot_answer", "", "", brief); err != nil {
		return err
	}
	return s.processingRepo.MarkCompleted(ctx, row.ID, nil, 0)
}
