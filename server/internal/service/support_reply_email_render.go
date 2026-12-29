package service

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// replyEmailDraft is one rendered reply email, before any recipients are added.
type replyEmailDraft struct {
	From          string
	FromAddress   string
	FromName      string
	Subject       string
	HTML          string
	Text          string
	FromSource    string
	WorkspaceName string
	FollowUpID    string
}

// composeReplyEmail renders the same prepared messages for preview, test and
// delivery. Only the delivery path assigns recipients and threading headers.
func (s *EmailFallbackService) composeReplyEmail(ctx context.Context, conv *model.SupportConversation, settings model.SupportInboxSettings, pending []model.SupportMessage, aiOnly bool) (*replyEmailDraft, error) {
	workspace, err := s.workspaceRepo.GetByID(ctx, conv.WorkspaceID)
	if err != nil {
		return nil, err
	}
	workspaceName := replyEmailWorkspaceName(settings, workspace)

	agentName := "Support"
	if lastName := strings.TrimSpace(derefString(pending[len(pending)-1].SenderDisplayName)); lastName != "" {
		agentName = lastName
	}
	fromDisplayName := fmt.Sprintf("%s - %s", agentName, workspaceName)
	var replyMetadata struct {
		Kind       string `json:"ai_reply_kind"`
		FollowUpID string `json:"support_follow_up_id"`
	}
	var handoffName string
	if json.Unmarshal([]byte(pending[len(pending)-1].Metadata), &replyMetadata) == nil {
		switch replyMetadata.Kind {
		case "inactivity_follow_up":
			if workspace != nil && strings.TrimSpace(workspace.Name) != "" {
				fromDisplayName = strings.TrimSpace(workspace.Name) + " Support"
			}
		case supportReplyKindHandoff:
			// A batch containing a teammate's message is not an automated receipt.
			if len(pending) == 1 && pending[0].SenderType == "ai" && pending[0].MessageType == "reply" {
				if workspace != nil && strings.TrimSpace(workspace.Name) != "" {
					workspaceName = strings.TrimSpace(workspace.Name)
				}
				handoffName = supportHandoffTeamName(workspaceName)
				fromDisplayName = handoffName
			}
		}
	}

	subject, err := s.buildSubject(ctx, conv, pending)
	if err != nil {
		return nil, err
	}
	var outbound SupportOutboundFromAddressResult
	if s.emailClient != nil {
		outbound = s.resolveOutboundFromAddress(ctx, conv)
	}
	chatLink := ""
	if pending[len(pending)-1].CustomerChatVisible() {
		if chatLink, err = s.buildChatLink(ctx, conv); err != nil {
			s.logger.WarnContext(ctx, "reply email chat link unavailable",
				"error", err, "workspace_id", conv.WorkspaceID, "conversation_id", conv.ID)
		}
	}
	teamReplyURL := ""
	if handoffName == "" && s.teamReplyLinks != nil && aiOnly && settings.ShowTalkToHuman && !model.SupportAIConversationBlocked(conv) {
		teamReplyURL = s.teamReplyLinks.TeamReplyURL(conv.WorkspaceID, conv.ID)
	}
	htmlBody, textBody := s.renderBodiesWithTeamReply(pending, agentName, workspaceName, chatLink, handoffName, teamReplyURL)
	// The portal link is advisory: signing in claims eligible email conversations
	// (see CustomerPortalRepository.AssociateVerifiedEmail), so sending never
	// changes visibility or creates identities for an unverified address.
	portalEmailEligible := conv.Channel == "email" && conv.Source == "email" &&
		conv.Status != model.SupportConversationStatusSpam &&
		strings.TrimSpace(conv.PrimaryRecipientState) != model.SupportPrimaryRecipientStateUnconfirmed &&
		strings.TrimSpace(derefString(conv.CustomerEmail)) != ""
	if settings.PortalEnabled && workspace != nil && strings.TrimSpace(s.appBaseURL) != "" && (conv.PortalVisible || portalEmailEligible && conv.PortalVisibilityChangedAt == nil) {
		portalURL := strings.TrimRight(s.appBaseURL, "/") + "/portal/" + url.PathEscape(workspace.Slug)
		portalRepo := repository.NewCustomerPortalRepository(s.convRepo.DB())
		// Only customers who may sign in get the link; others would hit a dead end.
		contacts, err := portalRepo.ContactsForEmail(ctx, conv.WorkspaceID, derefString(conv.CustomerEmail))
		portalEligible := err == nil && evaluatePortalEligibility(settings.EffectivePortalAccessMode(), contacts).Eligible
		if err != nil {
			s.logger.WarnContext(ctx, "portal email eligibility lookup failed", "workspace_id", conv.WorkspaceID, "conversation_id", conv.ID, "error", err)
		}
		reference, err := portalRepo.ReferenceForCustomer(ctx, conv.WorkspaceID, conv.ID, derefString(conv.CustomerEmail))
		if err != nil {
			s.logger.WarnContext(ctx, "portal email link lookup failed", "workspace_id", conv.WorkspaceID, "conversation_id", conv.ID, "error", err)
			reference = ""
		}
		if s.portalLinks != nil {
			portalURL = s.portalLinks.PortalRequestURL(ctx, conv.WorkspaceID, workspace.Slug, reference)
		} else if reference != "" {
			portalURL += "/requests/" + url.PathEscape(reference)
		}
		if portalEligible {
			htmlBody += `<p><a href="` + html.EscapeString(portalURL) + `">View your request in the support portal</a> (sign-in required)</p>`
			textBody += "\n\nView your request in the support portal (sign-in required):\n" + portalURL
		}
	}

	return &replyEmailDraft{
		From:        fmt.Sprintf("%s <%s>", fromDisplayName, outbound.Email),
		FromAddress: outbound.Email, FromName: fromDisplayName, FromSource: outbound.Source,
		Subject: subject, HTML: htmlBody, Text: textBody,
		WorkspaceName: workspaceName, FollowUpID: replyMetadata.FollowUpID,
	}, nil
}

func replyEmailWorkspaceName(settings model.SupportInboxSettings, workspace *model.Workspace) string {
	name := strings.TrimSpace(settings.EmailFallbackFromName)
	if name == "" && workspace != nil {
		name = strings.TrimSpace(workspace.Name)
	}
	if name == "" {
		name = "Helpin Support"
	}
	return name
}
