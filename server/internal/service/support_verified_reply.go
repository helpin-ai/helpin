package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

// Email proof is a separate, narrow disclosure path. It never satisfies
// signedWidgetSession, grants tool access, or accepts a model-written reply.
var personalSubscriptionAnswers = map[string]string{
	"active":    "Your personal subscription is active.",
	"trialing":  "Your personal subscription is in its trial period.",
	"paused":    "Your personal subscription is paused.",
	"past_due":  "Your personal subscription has a payment past due.",
	"canceled":  "Your personal subscription has been canceled.",
	"cancelled": "Your personal subscription has been canceled.",
	"expired":   "Your personal subscription has expired.",
}

var personalPaymentAnswers = map[string]string{
	"expired_card":            "The payment failed because the card has expired.",
	"card_declined":           "Your card was declined.",
	"do_not_honor":            "Your card issuer declined the payment.",
	"authentication_required": "The payment needs authentication from your card issuer.",
	"processing_error":        "A processing error prevented the payment from going through.",
}

// Accept a single explicitly personal record, either directly or in the MCP
// result envelope. Never infer ownership from a query, log line or domain.
func personalAccountAnswer(raw json.RawMessage, email, purpose string) (string, KnowledgeSearchResult) {
	var empty KnowledgeSearchResult
	var envelope struct {
		Structured json.RawMessage `json:"structured_content"`
		Camel      json.RawMessage `json:"structuredContent"`
		Content    []struct{ Type, Text string }
		IsError    bool `json:"is_error"`
		Failed     bool `json:"isError"`
		Pending    bool `json:"approval_required"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.IsError || envelope.Failed || envelope.Pending {
		return "", empty
	}
	switch {
	case len(envelope.Structured) > 0 && len(envelope.Camel) > 0:
		return "", empty
	case len(envelope.Structured) > 0:
		raw = envelope.Structured
	case len(envelope.Camel) > 0:
		raw = envelope.Camel
	case len(envelope.Content) == 1 && envelope.Content[0].Type == "text":
		raw = json.RawMessage(envelope.Content[0].Text)
	case len(envelope.Content) > 0:
		return "", empty
	}
	var record map[string]any
	if json.Unmarshal(raw, &record) != nil {
		return "", empty
	}
	for name, value := range record {
		key := strings.ToLower(strings.ReplaceAll(name, "_", ""))
		if strings.HasSuffix(key, "email") {
			address, ok := value.(string)
			if !ok || normalizedWidgetEmail(&address) != email {
				return "", empty
			}
		}
		switch key {
		case "workspaceid", "organizationid", "orgid", "teamid", "companyid", "isteam", "isshared", "error", "iserror", "approvalrequired":
			if value != nil && value != false && value != "" {
				return "", empty
			}
		}
		switch value.(type) {
		case []any, map[string]any:
			return "", empty
		}
	}
	field := func(key string) string { v, _ := record[key].(string); return strings.ToLower(strings.TrimSpace(v)) }
	if field("account_type") != "personal" && field("account_type") != "individual" {
		return "", empty
	}
	if email == "" || (field("customer_email") == "" && field("email") == "") {
		return "", empty
	}
	facts := map[string]string{"email": email, "account_type": field("account_type")}
	var answer string
	switch purpose {
	case subscriptionStatus:
		facts["subscription_status"] = field("subscription_status")
		answer = personalSubscriptionAnswers[facts["subscription_status"]]
	case paymentFailure:
		if field("payment_status") != "failed" && field("payment_status") != "declined" {
			return "", empty
		}
		facts["payment_status"] = field("payment_status")
		facts["payment_failure_code"] = field("payment_failure_code")
		answer = personalPaymentAnswers[facts["payment_failure_code"]]
	}
	if answer == "" {
		return "", empty
	}
	return answer, KnowledgeSearchResult{SourceType: "external_mcp", IsInternal: true, Content: string(mustJSON(facts))}
}

func (s *InternalCommandService) verifiedWidgetAnswer(ctx context.Context, run *model.AgentRun, audit supportToolAudit, c *model.SupportConversation, source *model.SupportMessage, contract *AIResponseContract) (KnowledgeSearchResult, repository.SupportReplyCheck) {
	var empty KnowledgeSearchResult
	purpose := supportVerificationPurpose(source)
	aliases := supportMCPCitedTools(contract)
	if purpose == "" || len(aliases) != 1 || run == nil || !model.IsAgentRunActiveStatus(run.Status) ||
		runInputTriggerType(run) != supportChatTriggerType || !supportVerificationAudience(c, source) ||
		derefString(c.AIActiveRunID) != run.ID || !s.supportVerificationTool(ctx, run, aliases[0], nil) {
		return empty, nil
	}
	repo := s.supportAIService.conversationRepo
	v, err := repo.VerificationForConversation(ctx, c.WorkspaceID, c.ID, false)
	if err != nil || currentVerification(v, time.Now()) != verificationDone || v.Proof.VerifiedAt == nil || v.Proof.RequestID == "" || !supportVerificationAudience(&v.Conversation, source) || v.Conversation.AIControlVersion != c.AIControlVersion {
		return empty, nil
	}
	email := normalizedWidgetEmail(c.CustomerEmail)
	if email != normalizedWidgetEmail(v.Conversation.CustomerEmail) || derefString(c.AnonymousID) != v.Session.AnonymousID {
		return empty, nil
	}
	// A pre-verification investigation can inform the team only. Require a
	// new read after both this visitor question and the successful challenge.
	since := source.CreatedAt
	if since.Before(*v.Proof.VerifiedAt) {
		since = *v.Proof.VerifiedAt
	}
	result, err := supportMCPReadEvidence(audit.calls, audit.runtimeID, aliases[0], since)
	if err != nil {
		return empty, nil
	}
	answer, projected := personalAccountAnswer(json.RawMessage(result.Content), email, purpose)
	if answer == "" {
		return empty, nil
	}
	projected.ID, projected.ReferenceID = aliases[0], aliases[0]
	contract.Content = answer
	contract.SourceDocIDs = aliases
	contract.Claims = []AIResponseClaim{{Text: answer, EvidenceIDs: aliases}}
	check := func(tx *gorm.DB, current *model.SupportConversation, latest *model.SupportMessage) error {
		if !supportVerificationAudience(current, latest) || latest.ID != source.ID || latest.Content != source.Content ||
			derefString(current.AIActiveRunID) != run.ID || current.AIControlVersion != c.AIControlVersion ||
			supportVerificationPurpose(latest) != purpose || normalizedWidgetEmail(current.CustomerEmail) != email {
			return errSupportTeamOnly
		}
		now, err := repo.WithTx(tx).VerificationForConversation(ctx, c.WorkspaceID, c.ID, true)
		if err != nil || currentVerification(now, time.Now()) != verificationDone || now.Proof.RequestID != v.Proof.RequestID ||
			now.Proof.VerifiedAt == nil || !now.Proof.VerifiedAt.Equal(*v.Proof.VerifiedAt) || now.Session.ID != v.Session.ID ||
			!s.supportVerificationTool(ctx, run, aliases[0], tx) {
			return errSupportTeamOnly
		}
		inst, err := repository.NewSupportInboxInstallationRepository(tx).GetByWorkspace(ctx, c.WorkspaceID)
		if err != nil || inst == nil || !inst.Active {
			return errSupportTeamOnly
		}
		settings := effectiveSupportAISettings(parseSettings(inst.Settings), current)
		if !shouldCreatePublicSupportAIReply(settings) || derefString(settings.AIAgentID) != run.AgentID {
			return errSupportTeamOnly
		}
		return nil
	}
	return projected, check
}
