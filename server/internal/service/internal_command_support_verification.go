package service

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/commandtools"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

const (
	subscriptionStatus = "subscription_status"
	paymentFailure     = "payment_failure"
)

// Echo proposes a purpose. Match the visitor's message independently. No
// model-produced classification, tool description or verification hint can
// authorize a different disclosure.
const (
	questionPrefix = `^(?:(?:hi|hello|hey)(?: there)? )?(?:please )?(?:(?:can|could|would) you (?:please )?)?`
	questionSuffix = `(?: please)?(?: thanks| thank you)?$`
	ownPlan        = `my (?:personal )?(?:subscription|plan|membership)`
	planState      = `(?:still )?(?:active|current|cancelled|canceled|paused|expired|valid|on trial)`
	ownPayment     = `my (?:last |latest |recent )?(?:payment|card|charge|transaction|renewal)`
)

var (
	subscriptionQuestion = regexp.MustCompile(questionPrefix +
		`(?:is ` + ownPlan + ` ` + planState +
		`|(?:check|confirm|tell me) (?:if|whether) ` + ownPlan + ` is ` + planState +
		`|(?:(?:what is|what s|check|confirm|tell me)(?: the)? )?(?:(?:status|state) of ` + ownPlan + `|` + ownPlan + ` status)` +
		`|do i (?:still )?have an active subscription)` + questionSuffix)
	paymentQuestion = regexp.MustCompile(questionPrefix +
		`(?:(?:tell me |check |explain )?why (?:did |was |is |has |does )?` + ownPayment +
		` (?:get |been |getting |being |keep )?(?:fail|failed|failing|declined|rejected|unsuccessful|not go through)` +
		`|` + ownPayment + ` (?:has |was |is |keeps |got )?(?:failed|failing|declined|rejected|unsuccessful|didn t go through)(?: why| can you tell me why| why is that)?)` + questionSuffix)
)

func supportVerificationPurpose(source *model.SupportMessage) string {
	if source == nil || !supportAIMessageEligible(source) || source.MessageType != "reply" || source.ScreeningDecision().Verification != "" || len(source.Content) > 512 || strings.Contains(source.Content, "@") {
		return ""
	}
	text := screeningText(source.Content)
	switch {
	case subscriptionQuestion.MatchString(text):
		return subscriptionStatus
	case paymentQuestion.MatchString(text):
		return paymentFailure
	}
	return ""
}

func supportVerificationAudience(c *model.SupportConversation, source *model.SupportMessage) bool {
	return c != nil && source != nil && c.Channel == "widget" && model.SupportAIReplyChannel(c, source) == "chat" &&
		source.WorkspaceID == c.WorkspaceID && source.ConversationID == c.ID && source.ID == derefString(c.LastPublicMessageID) &&
		c.MergeRevision == 0 && c.MergedIntoID == nil && len(c.EmailCC) == 0 && len(c.MergeEmailRecipients) == 0 &&
		c.PrimaryRecipientState != model.SupportPrimaryRecipientStateUnconfirmed && !model.SupportAIConversationBlocked(c) && !supportConversationHumanOwned(c)
}

func (s *InternalCommandService) registerSupportVerificationCommand() {
	s.register(InternalCommandDefinition{
		Name: "support.request_email_verification", Module: "support", Mutating: true, SupportedTargetTypes: []string{"support_conversation"},
		Tool: &commandtools.RuntimeToolMetadata{
			CommandName: "support.request_email_verification", Alias: "request_support_email_verification", Category: "Support",
			Description: "Offer optional in-widget email verification only for a visitor asking about their own subscription status or failed payment. Supply the assigned read-only MCP tool that covers the question. No address, code or message text. No email is sent until the visitor chooses. On verification_offered stop immediately. On email_verified use a fresh lookup and send_support_reply. Otherwise follow next_action.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{
				"purpose":     map[string]any{"type": "string", "enum": []string{subscriptionStatus, paymentFailure}},
				"lookup_tool": map[string]any{"type": "string", "description": "Exact assigned MCP tool alias for the question."},
			}, "required": []string{"purpose", "lookup_tool"}, "additionalProperties": false},
		}, Execute: s.executeSupportRequestVerification,
	})
}

// Match both the immutable run assignment and current workspace permission.
func (s *InternalCommandService) supportVerificationTool(ctx context.Context, run *model.AgentRun, alias string, tx *gorm.DB) bool {
	if !isExternalMCPAlias(alias) || s.agentService == nil || s.agentService.externalMCPService == nil || s.agentService.externalMCPService.repo == nil {
		return false
	}
	runtimeID, ok := agentRuntimeRunID(run)
	if !ok {
		return false
	}
	repo := s.agentService.externalMCPService.repo
	if tx != nil {
		repo = repository.NewExternalMCPRepository(tx)
	}
	bindings, err := repo.ListRunBindings(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return false
	}
	for _, binding := range bindings {
		var aliases []string
		if binding.RuntimeRunID != runtimeID || json.Unmarshal(binding.ToolAliases, &aliases) != nil || !slices.Contains(aliases, alias) {
			continue
		}
		tools, err := repo.ListEnabledToolsByAliases(ctx, run.WorkspaceID, []string{alias})
		return err == nil && len(tools) == 1 && tools[0].ServerID == binding.ServerID && tools[0].Access == model.ExternalMCPToolAccessRead
	}
	return false
}

func (s *InternalCommandService) executeSupportRequestVerification(ctx context.Context, meta model.InternalCommandContext, input json.RawMessage) (json.RawMessage, error) {
	var req struct {
		Purpose string `json:"purpose"`
		Tool    string `json:"lookup_tool"`
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(input, &req) != nil || json.Unmarshal(input, &keys) != nil || len(keys) != 2 || (req.Purpose != subscriptionStatus && req.Purpose != paymentFailure) || req.Tool == "" {
		return nil, errCommandInput("provide only purpose and lookup_tool")
	}
	unavailable := mustJSON(map[string]any{"status": "unavailable", "next_action": "Do not request a code. Give public self-service guidance if it resolves the question. For private findings use a team note and escalate_to_human without customer_update."})
	inbox := s.supportInboxService
	if inbox == nil || s.supportAIService == nil || meta.Subtask || meta.ActorID != "" || meta.AgentID == "" || meta.RunID == "" || meta.TargetType != "support_conversation" {
		return unavailable, nil
	}
	run, err := s.resolveCommandRun(ctx, meta)
	if err != nil || run == nil || run.TargetID != meta.TargetID || run.AgentID != meta.AgentID || runInputTriggerType(run) != supportChatTriggerType || !model.IsAgentRunActiveStatus(run.Status) {
		return unavailable, nil
	}
	var event *model.SupportMessage
	var outcome string
	err = inbox.conversationRepo.ChangeVerification(ctx, meta.WorkspaceID, meta.TargetID, func(tx *gorm.DB, v *repository.VerificationContext) error {
		c := &v.Conversation
		if err := repository.LoadSupportMailboxAIPolicy(tx, c); err != nil {
			return err
		}
		if derefString(c.AIActiveRunID) != run.ID || !supportReplyRunMatches(run, meta, c) || !s.supportVerificationTool(ctx, run, req.Tool, tx) {
			return ErrVerificationUnavailable
		}
		processing := repository.NewAIMessageProcessingRepository(tx)
		turn, err := processing.LatestProcessingForConversation(ctx, c.WorkspaceID, c.ID)
		if err != nil || turn == nil || turn.Status != "processing" {
			return ErrVerificationUnavailable
		}
		messages := repository.NewSupportMessageRepository(tx)
		source, err := messages.GetByID(ctx, turn.SourceMessageID)
		if err != nil || !supportVerificationAudience(c, source) || supportVerificationPurpose(source) != req.Purpose {
			return ErrVerificationUnavailable
		}
		if stopped, err := messages.ScreeningInterrupted(ctx, source); err != nil || stopped {
			return ErrVerificationUnavailable
		}
		installs := repository.NewSupportInboxInstallationRepository(tx)
		inst, err := installs.GetByWorkspace(ctx, c.WorkspaceID)
		if err != nil || inst == nil || !inst.Active || installs.OTPKey() == "" {
			return ErrVerificationUnavailable
		}
		settings := effectiveSupportAISettings(parseSettings(inst.Settings), c)
		if !shouldCreatePublicSupportAIReply(settings) || derefString(settings.AIAgentID) != run.AgentID || !model.SupportAIReplyAllowed(settings, c, source) {
			return ErrVerificationUnavailable
		}
		now := time.Now().UTC()
		view, err := inbox.verificationStatus(ctx, tx, v, now)
		if err != nil || view.blocked {
			return ErrVerificationUnavailable
		}
		if view.State == "signed" || view.State == verificationDone && v.Proof.VerifiedAt != nil {
			outcome = view.State
			// A signed session may have no proof row. Leave the database alone.
			return errAlreadyVerified
		}
		if !view.CanRequest || view.State == verificationSkipped {
			return ErrVerificationUnavailable
		}
		if err := offerWidgetVerification(ctx, tx, v, now); err != nil {
			return err
		}
		v.Proof.AISourceMessageID = &source.ID
		v.Proof.AIRunID = &run.ID
		v.Proof.AIControlVersion = c.AIControlVersion
		finished, err := processing.FinishVerificationOffer(ctx, turn)
		if err != nil || !finished {
			return ErrVerificationUnavailable
		}
		event = verificationActivity(c, model.SystemEventVerificationRequested, "Echo requested email verification.")
		event.SenderAgentID = &run.AgentID
		event.SenderDisplayName = strPtr(helpinAIDisplayName)
		return messages.Create(ctx, event)
	})
	if err == errAlreadyVerified {
		return mustJSON(map[string]any{"status": "email_verified", "identity": outcome, "next_action": "Use a fresh, narrow read of the visitor's own record. Cite it in send_support_reply. Mailbox verification permits only personal subscription status or a failed payment explanation."}), nil
	}
	if err != nil {
		return unavailable, nil
	}
	inbox.publishVerificationChange(meta.WorkspaceID, meta.TargetID, event)
	s.supportAIService.publishTypingIndicator(ctx, meta.WorkspaceID, meta.TargetID, false)
	return mustJSON(map[string]any{"status": "verification_offered", "next_action": "End this turn now. The visitor can choose whether to request a code. Helpin will resume the question automatically."}), nil
}

var errAlreadyVerified = errors.New("already verified")
