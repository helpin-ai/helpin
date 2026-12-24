package service

import (
	"context"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func (s *SupportInboxService) screenWidget(ctx context.Context, workspace, source, body string) model.SupportScreeningDecision {
	d := s.screenInbound(ctx, supportSubmission{workspace: workspace, channel: model.SupportChannelWidget, body: body}, source)
	if d.Action == model.ScreeningAllow && d.Reason == "routine" {
		d.Verification = s.widgetVerificationHint(ctx, workspace, source, body)
	}
	return d
}
func screenWidgetMessage(ctx context.Context, tx *gorm.DB, msg *model.SupportMessage, d model.SupportScreeningDecision) error {
	if d.Reason == "restricted_request" {
		d.Bucket = submissionBucket(msg.WorkspaceID, "widget", msg.ConversationID)
	}
	return saveScreening(ctx, tx, msg, d)
}

func widgetDeclineText(input string) string {
	text := screeningText(input)
	switch {
	case screeningSpanish.MatchString(text):
		return "No puedo ayudar con esa solicitud. Si tienes alguna pregunta sobre cómo usar el producto, puedo ayudarte."
	case screeningFrench.MatchString(text):
		return "Je ne peux pas vous aider avec cette demande. Je peux répondre à vos questions sur l’utilisation du produit."
	default:
		return "I can’t help with that request. If you have a question about using the product, I can help."
	}
}

// Only a direct, restricted request in an AI-first widget can get this reply.
// It shares the intake transaction and never enters the agent, email or reminder pipeline.
func (s *SupportInboxService) createWidgetDecline(ctx context.Context, tx *gorm.DB, source *model.SupportMessage) error {
	if source.ScreeningDecision().Reason != "restricted_request" || (source.OriginConversationID != nil && *source.OriginConversationID != source.ConversationID) || s.installationRepo == nil {
		return nil
	}
	installation, err := repository.NewSupportInboxInstallationRepository(tx).GetByWorkspace(ctx, source.WorkspaceID)
	if err != nil {
		return err
	}
	if installation == nil || !installation.Active {
		return nil
	}
	settings := parseSettings(installation.Settings)
	if !shouldCreatePublicSupportAIReply(settings) || !model.SupportAIChannelEnabled(settings, "widget") {
		return nil
	}
	conv, err := repository.NewSupportMergeRepository(tx).LockConversation(ctx, source.WorkspaceID, source.ConversationID)
	if err != nil {
		return err
	}
	if conv == nil || conv.MergeRevision > 0 || conv.Channel != "widget" {
		return nil
	}
	if err := repository.LoadSupportMailboxAIPolicy(tx, conv); err != nil {
		return err
	}
	if model.SupportAIConversationBlocked(conv) || supportConversationHumanOwned(conv) {
		return nil
	}
	reply := &model.SupportMessage{WorkspaceID: source.WorkspaceID, ConversationID: source.ConversationID,
		SenderType: "ai", MessageType: "reply", ViaChannel: strPtr("widget"),
		Content:  widgetDeclineText(source.Content),
		Metadata: `{"delivery_mode":"chat_only","ai_reply_kind":"decline"}`}
	if err := reply.SetScreeningDecision(model.SupportScreeningDecision{
		Action: model.ScreeningSuppress, Reason: "widget_decline", Version: 1,
	}); err != nil {
		return err
	}
	if err := s.messageRepo.WithTx(tx).Create(ctx, reply); err != nil {
		return err
	}
	source.ImmediateWidgetReply = reply
	return nil
}
