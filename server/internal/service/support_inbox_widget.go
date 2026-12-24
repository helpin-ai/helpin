package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

const (
	widgetSessionTTL               = 7 * 24 * time.Hour
	widgetSessionActivityExtension = time.Hour
)

// CreateWidgetSession creates a new session for external widget chat.
// Always creates a new session — multiple concurrent sessions per visitor are allowed.
func (s *SupportInboxService) CreateWidgetSession(ctx context.Context, widgetKey string, anonymousID string, customerName, customerEmail *string, userAgent, pageURL, timezone, locale *string) (*model.SupportWidgetSession, error) {
	inst, err := s.installationRepo.GetByWidgetKey(ctx, widgetKey)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, fmt.Errorf("invalid widget key")
	}

	token, err := generateSecureToken(32)
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}

	isAnonymous := customerEmail == nil || *customerEmail == ""
	clientIP, geoLookup, geoErr := s.widgetSessionGeoContext(ctx)
	if geoErr != nil {
		slog.WarnContext(ctx, "widget session geoip lookup failed", "error", geoErr)
	}

	session := &model.SupportWidgetSession{
		WorkspaceID:   inst.WorkspaceID,
		SessionToken:  token,
		AnonymousID:   anonymousID,
		IsAnonymous:   isAnonymous,
		CustomerName:  customerName,
		CustomerEmail: customerEmail,
		UserAgent:     userAgent,
		LastPageURL:   pageURL,
		Timezone:      timezone,
		Locale:        locale,
		IPAddress:     clientIP,
		ExpiresAt:     time.Now().Add(widgetSessionTTL),
	}
	if geoLookup != nil {
		session.CountryCode = stringPtrOrNil(geoLookup.CountryCode)
		session.CountryName = stringPtrOrNil(geoLookup.CountryName)
		session.RegionName = stringPtrOrNil(geoLookup.RegionName)
		session.CityName = stringPtrOrNil(geoLookup.CityName)
	}

	if err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, err
	}

	return session, nil
}

// GetWidgetSession returns a valid session by token.
func (s *SupportInboxService) GetWidgetSession(ctx context.Context, token string) (*model.SupportWidgetSession, error) {
	session, err := s.sessionRepo.GetByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, fmt.Errorf("session not found")
	}
	if session.RevokedAt != nil {
		return nil, fmt.Errorf("session revoked")
	}
	now := time.Now().UTC()
	if now.After(session.ExpiresAt) {
		return nil, fmt.Errorf("session expired")
	}
	nextExpiry := now.Add(widgetSessionActivityExtension)
	if session.ExpiresAt.Before(nextExpiry) {
		if err := s.sessionRepo.ExtendExpiryByToken(ctx, session.SessionToken, nextExpiry); err != nil {
			return nil, err
		}
		session.ExpiresAt = nextExpiry
	}
	s.refreshWidgetSessionGeo(ctx, session)
	if err := s.sessionRepo.TouchActivityForSession(ctx, session.SessionToken, session.WorkspaceID, session.AnonymousID); err != nil {
		slog.WarnContext(ctx, "widget session activity touch failed", "error", err)
	}
	return session, nil
}

// TouchWidgetSessionActivity records a direct widget session activity signal.
func (s *SupportInboxService) TouchWidgetSessionActivity(ctx context.Context, sessionToken string) error {
	if s.sessionRepo == nil {
		return nil
	}
	return s.sessionRepo.TouchActivityByToken(ctx, sessionToken)
}

// GetVisitorConversations returns all conversations for a visitor by anonymous_id.
func (s *SupportInboxService) GetVisitorConversations(ctx context.Context, workspaceID, anonymousID string) ([]model.SupportConversation, error) {
	conversations, err := s.conversationRepo.ListByAnonymousID(ctx, workspaceID, anonymousID)
	if err != nil {
		return nil, err
	}
	for i := range conversations {
		c := &conversations[i]
		if c.MergedIntoID == nil {
			continue
		}
		root, err := s.mergeRepository().Root(ctx, workspaceID, c.ID)
		if err != nil {
			return nil, err
		}
		active, err := s.loadConversationUnscoped(ctx, workspaceID, root)
		if err != nil {
			return nil, err
		}
		if active == nil || active.AnonymizedAt != nil {
			continue
		}
		c.Status = active.Status
		c.FlowState = active.FlowState
		c.AIState = active.AIState
		c.HandoffState = active.HandoffState
		c.AIEscalatedAt = active.AIEscalatedAt
		c.AssignedUserID = active.AssignedUserID
		c.OpenedByUserID = active.OpenedByUserID
		c.OpenedByDisplayName = active.OpenedByDisplayName
		c.OpenedByAvatarURL = active.OpenedByAvatarURL
		c.OpenedByStatus = active.OpenedByStatus
		c.UpdatedAt = active.UpdatedAt
	}
	s.enrichWidgetConversationOwners(ctx, workspaceID, conversations)
	if err := s.hydrateConversationCSAT(ctx, workspaceID, conversations); err != nil {
		slog.ErrorContext(ctx, "hydrate widget conversation csat", "error", err, "workspace_id", workspaceID)
	}
	return conversations, nil
}

// UpgradeWidgetSession upgrades an anonymous session with email and name.
// It creates/promotes a CRM contact, backfills all conversations and sessions
// for the same anonymous_id, and broadcasts real-time updates.
// The source parameter controls lifecycle promotion: "identify" promotes lead→customer.
func (s *SupportInboxService) UpgradeWidgetSession(ctx context.Context, sessionToken string, identity model.WidgetIdentityPayload) error {
	session, err := s.GetWidgetSession(ctx, sessionToken)
	if err != nil {
		return err
	}
	inst := &model.SupportWidgetInstallation{IdentityVerificationMode: model.IdentityVerificationModeReportOnly}
	if s.installationRepo != nil {
		inst, err = s.installationRepo.GetByWorkspace(ctx, session.WorkspaceID)
		if err != nil {
			return err
		}
		if inst == nil {
			return fmt.Errorf("widget installation not found")
		}
	}
	provenance, err := verifyWidgetIdentity(inst, identity, time.Now().UTC())
	if err != nil {
		return err
	}

	resolved := resolveWidgetIdentityPayload(identity)
	if resolved.email != "" {
		address, err := mail.ParseAddress(resolved.email)
		if err != nil || address.Address != resolved.email {
			return fmt.Errorf("invalid email address")
		}
	}

	// Run all state changes in a single transaction
	var contactID *string
	var updatedConvIDs []string

	db := s.conversationRepo.DB()
	txErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if provenance.method == model.IdentityMethodSignedWidget {
			if err := s.installationRepo.LockCurrentIdentity(tx, inst); err != nil {
				return err
			}
		}
		convRepoTx := s.conversationRepo.WithTx(tx)
		sessionRepoTx := s.sessionRepo.WithTx(tx)
		contactRepoTx := s.contactRepo.WithTx(tx)
		companyRepoTx := repository.NewCRMCompanyRepository(tx)
		assocRepoTx := repository.NewCRMAssociationRepository(tx)

		// 1. Update current session
		session.CustomerEmail = &resolved.email
		if resolved.displayName != "" {
			session.CustomerName = &resolved.displayName
		}
		session.IsAnonymous = false
		// Evidence belongs to this identity payload. A previous signature
		// cannot verify a later unsigned claim (even in report-only mode).
		session.IdentityMethod = provenance.method
		session.IdentityTrust = provenance.trust
		session.IdentityVerifiedAt = provenance.verifiedAt
		session.IdentityVerifierVersion = provenance.verifierVersion
		if err := sessionRepoTx.Update(ctx, session); err != nil {
			return err
		}

		// 2. Create or match CRM contact — always as lead with source=live_chat
		contactID = s.matchOrCreateCRMContactIdentityTx(ctx, contactRepoTx, session.WorkspaceID, identity)
		companyID, companyMatchMethod, err := s.matchOrCreateCRMCompanyIdentityWithMethodTx(ctx, companyRepoTx, session.WorkspaceID, identity)
		if err != nil {
			return err
		}
		if contactID != nil && companyID != nil {
			if err := s.ensureContactCompanyMembershipTx(ctx, assocRepoTx, session.WorkspaceID, *contactID, *companyID); err != nil {
				return err
			}
		}
		if companyID != nil {
			if err := sessionRepoTx.UpdateCompanyByID(ctx, session.WorkspaceID, session.ID, companyID); err != nil {
				return err
			}
			session.CRMCompanyID = companyID
			if session.ConversationID != nil {
				if _, err := convRepoTx.SetCRMCompanyIfUnset(ctx, session.WorkspaceID, *session.ConversationID, *companyID); err != nil {
					return err
				}
			}
		}

		// 3. Backfill ALL conversations for this anonymous_id
		ids, err := convRepoTx.UpdateIdentityByAnonymousID(ctx, session.WorkspaceID, session.AnonymousID, resolved.email, resolved.displayName, contactID)
		if err != nil {
			return err
		}
		updatedConvIDs = ids

		// 4. Backfill ALL sessions for this anonymous_id (multi-tab)
		if err := sessionRepoTx.UpdateSessionsByAnonymousID(ctx, session.WorkspaceID, session.AnonymousID, resolved.email, resolved.displayName); err != nil {
			return err
		}
		if err := sessionRepoTx.UpgradeIdentityProvenanceByAnonymousID(
			ctx, session.WorkspaceID, session.AnonymousID, provenance.method, provenance.trust,
			provenance.verifiedAt, provenance.verifierVersion,
		); err != nil {
			return err
		}
		link := model.CRMIdentityLink{
			WorkspaceID:        session.WorkspaceID,
			AnonymousID:        session.AnonymousID,
			ExternalUserID:     optionalStringPtr(identity.ExternalUserID),
			ContactID:          contactID,
			CompanyID:          companyID,
			IdentityMethod:     provenance.method,
			IdentityTrust:      provenance.trust,
			CompanyMatchMethod: stringPtrOrNil(companyMatchMethod),
			VerifiedAt:         provenance.verifiedAt,
			VerifierVersion:    provenance.verifierVersion,
		}
		if err := tx.Create(&link).Error; err != nil {
			return fmt.Errorf("record CRM identity link: %w", err)
		}

		return nil
	})

	if txErr != nil {
		return txErr
	}

	// Broadcast WebSocket events AFTER commit for each affected conversation
	for _, convID := range updatedConvIDs {
		if resolved.source == "widget_prechat" && resolved.email != "" {
			publishEmailCollectionStatus(ctx, repository.NewSupportMessageRepository(db), s.wsPublisher, session.WorkspaceID, convID, model.SystemEventVisitorEmailProvided)
		}
		s.wsPublisher.Publish(websocket.Event{
			Action:      "updated",
			Entity:      "support_conversation",
			EntityID:    convID,
			WorkspaceID: session.WorkspaceID,
		})
	}

	slog.InfoContext(ctx, "widget session upgraded",
		"session_id", session.ID,
		"source", resolved.source,
		"identity_method", provenance.method,
		"conversations_backfilled", len(updatedConvIDs),
	)
	return nil
}

// IdentifyByAnonymousID is the HTTP-based identity path for headless SDK usage.
// It looks up sessions by anonymous_id + widget key, then performs the same
// CRM contact creation, lifecycle promotion, and conversation backfill as UpgradeWidgetSession.
func (s *SupportInboxService) IdentifyByAnonymousID(ctx context.Context, widgetKey, anonymousID string, identity model.WidgetIdentityPayload) error {
	inst, err := s.installationRepo.GetByWidgetKey(ctx, widgetKey)
	if err != nil {
		return err
	}
	if inst == nil {
		return fmt.Errorf("invalid widget key")
	}
	provenance, err := verifyWidgetIdentity(inst, identity, time.Now().UTC())
	if err != nil {
		return err
	}

	workspaceID := inst.WorkspaceID
	resolved := resolveWidgetIdentityPayload(identity)
	if resolved.email != "" {
		address, err := mail.ParseAddress(resolved.email)
		if err != nil || address.Address != resolved.email {
			return fmt.Errorf("invalid email address")
		}
	}

	var contactID *string
	var updatedConvIDs []string

	db := s.conversationRepo.DB()
	txErr := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if provenance.method == model.IdentityMethodSignedWidget {
			if err := s.installationRepo.LockCurrentIdentity(tx, inst); err != nil {
				return err
			}
		}
		convRepoTx := s.conversationRepo.WithTx(tx)
		sessionRepoTx := s.sessionRepo.WithTx(tx)
		contactRepoTx := s.contactRepo.WithTx(tx)
		companyRepoTx := repository.NewCRMCompanyRepository(tx)
		assocRepoTx := repository.NewCRMAssociationRepository(tx)

		// 1. Create or match CRM contact
		contactID = s.matchOrCreateCRMContactIdentityTx(ctx, contactRepoTx, workspaceID, identity)
		companyID, companyMatchMethod, err := s.matchOrCreateCRMCompanyIdentityWithMethodTx(ctx, companyRepoTx, workspaceID, identity)
		if err != nil {
			return err
		}
		if contactID != nil && companyID != nil {
			if err := s.ensureContactCompanyMembershipTx(ctx, assocRepoTx, workspaceID, *contactID, *companyID); err != nil {
				return err
			}
		}
		if companyID != nil {
			activeSessions, err := sessionRepoTx.UpdateActiveSessionsCompanyByAnonymousID(ctx, workspaceID, anonymousID, *companyID)
			if err != nil {
				return err
			}
			for _, activeSession := range activeSessions {
				if activeSession.ConversationID == nil {
					continue
				}
				if _, err := convRepoTx.SetCRMCompanyIfUnset(ctx, workspaceID, *activeSession.ConversationID, *companyID); err != nil {
					return err
				}
			}
		}

		// 2. Backfill ALL conversations for this anonymous_id
		ids, err := convRepoTx.UpdateIdentityByAnonymousID(ctx, workspaceID, anonymousID, resolved.email, resolved.displayName, contactID)
		if err != nil {
			return err
		}
		updatedConvIDs = ids

		// 3. Backfill ALL sessions for this anonymous_id
		if err := sessionRepoTx.UpdateSessionsByAnonymousID(ctx, workspaceID, anonymousID, resolved.email, resolved.displayName); err != nil {
			return err
		}
		if err := sessionRepoTx.UpgradeIdentityProvenanceByAnonymousID(
			ctx, workspaceID, anonymousID, provenance.method, provenance.trust,
			provenance.verifiedAt, provenance.verifierVersion,
		); err != nil {
			return err
		}
		link := model.CRMIdentityLink{
			WorkspaceID:        workspaceID,
			AnonymousID:        anonymousID,
			ExternalUserID:     optionalStringPtr(identity.ExternalUserID),
			ContactID:          contactID,
			CompanyID:          companyID,
			IdentityMethod:     provenance.method,
			IdentityTrust:      provenance.trust,
			CompanyMatchMethod: stringPtrOrNil(companyMatchMethod),
			VerifiedAt:         provenance.verifiedAt,
			VerifierVersion:    provenance.verifierVersion,
		}
		if err := tx.Create(&link).Error; err != nil {
			return fmt.Errorf("record CRM identity link: %w", err)
		}

		return nil
	})

	if txErr != nil {
		return txErr
	}

	// Broadcast after commit
	for _, convID := range updatedConvIDs {
		if resolved.source == "widget_prechat" && resolved.email != "" {
			publishEmailCollectionStatus(ctx, repository.NewSupportMessageRepository(db), s.wsPublisher, inst.WorkspaceID, convID, model.SystemEventVisitorEmailProvided)
		}
		s.wsPublisher.Publish(websocket.Event{
			Action:      "updated",
			Entity:      "support_conversation",
			EntityID:    convID,
			WorkspaceID: workspaceID,
		})
	}

	slog.InfoContext(ctx, "widget identify via HTTP",
		"anonymous_id", anonymousID,
		"source", resolved.source,
		"identity_method", provenance.method,
		"conversations_backfilled", len(updatedConvIDs),
	)
	return nil
}

// UpdateSessionPageURL updates the last_page_url on a session using a targeted query.
func (s *SupportInboxService) UpdateSessionPageURL(ctx context.Context, sessionToken, url string) error {
	return s.sessionRepo.UpdatePageURL(ctx, sessionToken, url)
}

// RevokeWidgetSession marks a session as revoked.
func (s *SupportInboxService) RevokeWidgetSession(ctx context.Context, sessionToken string) error {
	session, err := s.sessionRepo.GetByToken(ctx, sessionToken)
	if err != nil {
		return err
	}
	if session == nil {
		return fmt.Errorf("session not found")
	}

	now := time.Now()
	session.RevokedAt = &now
	return s.sessionRepo.Update(ctx, session)
}

// ClearSessionConversation clears the conversation_id on a session so the next message creates a new conversation.
func (s *SupportInboxService) ClearSessionConversation(ctx context.Context, sessionToken string) error {
	session, err := s.GetWidgetSession(ctx, sessionToken)
	if err != nil {
		return err
	}
	session.ConversationID = nil
	return s.sessionRepo.Update(ctx, session)
}

// SetSessionConversation updates the active conversation on a widget session.
func (s *SupportInboxService) SetSessionConversation(ctx context.Context, sessionToken, conversationID string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return fmt.Errorf("conversation_id is required")
	}

	session, err := s.GetWidgetSession(ctx, sessionToken)
	if err != nil {
		return err
	}

	conversation, err := s.conversationRepo.GetByID(ctx, session.WorkspaceID, conversationID, "", model.RoleOwner)
	if err != nil {
		return err
	}
	if conversation == nil || conversation.AnonymousID == nil || *conversation.AnonymousID != session.AnonymousID {
		return fmt.Errorf("conversation not found")
	}

	session.ConversationID = &conversationID
	return s.sessionRepo.Update(ctx, session)
}

// GetInstallationByWidgetKey returns an installation by widget key.
func (s *SupportInboxService) GetInstallationByWidgetKey(ctx context.Context, widgetKey string) (*model.SupportWidgetInstallation, error) {
	return s.installationRepo.GetByWidgetKey(ctx, widgetKey)
}

func (s *SupportInboxService) SendWidgetConversationTranscript(ctx context.Context, sessionToken, conversationID, email string) (*model.WidgetTranscriptResponse, error) {
	session, err := s.GetWidgetSession(ctx, sessionToken)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(conversationID) == "" {
		return nil, fmt.Errorf("conversation_id is required")
	}

	conversation, err := s.conversationRepo.GetByID(ctx, session.WorkspaceID, conversationID, "", model.RoleOwner)
	if err != nil {
		return nil, err
	}
	if conversation == nil {
		return nil, fmt.Errorf("conversation not found")
	}
	if conversation.AnonymousID == nil || strings.TrimSpace(*conversation.AnonymousID) == "" || strings.TrimSpace(*conversation.AnonymousID) != strings.TrimSpace(session.AnonymousID) {
		return nil, fmt.Errorf("conversation not found")
	}

	recipientEmail := strings.TrimSpace(email)
	if recipientEmail == "" {
		recipientEmail = strings.TrimSpace(derefString(session.CustomerEmail))
	}
	if recipientEmail == "" {
		recipientEmail = strings.TrimSpace(derefString(conversation.CustomerEmail))
	}
	if recipientEmail == "" {
		return nil, fmt.Errorf("email is required")
	}
	recipient, err := mail.ParseAddress(recipientEmail)
	if err != nil {
		return nil, fmt.Errorf("invalid email address")
	}
	recipientEmail = recipient.Address

	// Keep the widget's audience boundary, but retain durable progress metadata
	// so transcript filtering can exclude historical AI status acknowledgments.
	messages, err := s.listConversationMessagesWith(ctx, session.WorkspaceID, conversation.ID, false, false, true)
	if err != nil {
		return nil, err
	}
	if err := s.sendConversationTranscript(ctx, session.WorkspaceID, conversation, recipientEmail, "", widgetVisibleSupportMessages(messages)); err != nil {
		return nil, err
	}

	// A refused transcript must not identify a visitor or backfill the address.
	if session.IsAnonymous && strings.TrimSpace(email) != "" {
		name := strings.TrimSpace(derefString(session.CustomerName))
		if name == "" {
			name = strings.TrimSpace(derefString(conversation.CustomerName))
		}
		if err := s.UpgradeWidgetSession(ctx, sessionToken, model.WidgetIdentityPayload{
			Email:  recipientEmail,
			Name:   name,
			Source: "transcript_request",
		}); err != nil {
			slog.ErrorContext(ctx, "failed to upgrade widget session during transcript request", "error", err, "conversation_id", conversationID)
		}
	}

	slog.InfoContext(ctx, "widget transcript sent", "workspace_id", session.WorkspaceID, "conversation_id", conversationID)

	if strings.TrimSpace(derefString(conversation.CustomerEmail)) == "" && strings.TrimSpace(email) != "" {
		if err := s.conversationRepo.UpdateFields(ctx, conversation.WorkspaceID, conversationID, map[string]any{
			"customer_email": recipientEmail,
		}); err != nil {
			slog.WarnContext(ctx, "persist captured visitor email failed", "error", err, "conversation_id", conversationID)
		}
	}

	return &model.WidgetTranscriptResponse{
		Success: true,
		Message: fmt.Sprintf("Transcript sent to %s", recipientEmail),
	}, nil
}

// SendSupportConversationTranscript sends a transcript from the authenticated support inbox.
func (s *SupportInboxService) SendSupportConversationTranscript(ctx context.Context, workspaceID, conversationID, email, actorID string) (*model.SendSupportConversationTranscriptResponse, error) {
	if strings.TrimSpace(conversationID) == "" {
		return nil, fmt.Errorf("conversation_id is required")
	}
	conversation, err := s.loadConversationAccessible(ctx, workspaceID, conversationID)
	if err != nil {
		return nil, err
	}
	if conversation == nil {
		return nil, fmt.Errorf("conversation not found")
	}
	if conversation.MergeRevision > 0 {
		group, err := s.mergeRepository().Group(ctx, workspaceID, conversation.ID)
		if err != nil {
			return nil, err
		}
		if len(group) > 1 || conversation.MergedIntoID != nil {
			return nil, fmt.Errorf("open the customer's original conversation to send their transcript")
		}
	}
	recipientEmail := strings.TrimSpace(email)
	if recipientEmail == "" {
		recipientEmail = strings.TrimSpace(derefString(conversation.CustomerEmail))
	}
	if recipientEmail == "" {
		return nil, fmt.Errorf("email is required")
	}
	recipient, err := mail.ParseAddress(recipientEmail)
	if err != nil {
		return nil, fmt.Errorf("invalid email address")
	}
	recipientEmail = recipient.Address
	messages, err := s.ListConversationMessages(ctx, workspaceID, conversation.ID, false)
	if err != nil {
		return nil, err
	}
	if err := s.sendConversationTranscript(ctx, workspaceID, conversation, recipientEmail, s.lookupUserName(ctx, actorID), messages); err != nil {
		return nil, err
	}
	return &model.SendSupportConversationTranscriptResponse{Success: true, Email: recipientEmail, Message: fmt.Sprintf("Transcript sent to %s", recipientEmail)}, nil
}

func (s *SupportInboxService) sendConversationTranscript(ctx context.Context, workspaceID string, conversation *model.SupportConversation, recipientEmail, sentByName string, messages []model.SupportMessage) error {
	requestedAt := time.Now().UTC()
	if err := s.checkDirectSupportEmail(ctx, workspaceID, conversation.ID, recipientEmail, nil); err != nil {
		return err
	}
	workspaceName := "Support"
	if s.workspaceRepo != nil {
		if workspace, err := s.workspaceRepo.GetByID(ctx, workspaceID); err == nil && workspace != nil && strings.TrimSpace(workspace.Name) != "" {
			workspaceName = strings.TrimSpace(workspace.Name)
		}
	}
	if s.emailFallbackService == nil || s.emailFallbackService.emailClient == nil {
		return fmt.Errorf("email is not configured")
	}
	// Filter before downloading files as well as rendering their message bodies.
	publicMessages := make([]model.SupportMessage, 0, len(messages))
	for _, msg := range messages {
		if supportTranscriptIncludesMessage(msg) {
			msg.Attachments = s.prepareTranscriptDownloadLinks(ctx, msg.Attachments)
			publicMessages = append(publicMessages, msg)
		}
	}
	htmlBody, textBody := renderSupportTranscriptBodies(workspaceName, sentByName, conversation, publicMessages)
	attachmentBudget, err := supportTranscriptAttachmentBudget(htmlBody, textBody, publicMessages)
	if err != nil {
		return err
	}
	prepared, attachments := s.emailFallbackService.prepareEmailAttachmentsWithinLimit(ctx, publicMessages, attachmentBudget)
	if len(attachments) > 0 {
		htmlBody, textBody = renderSupportTranscriptBodies(workspaceName, sentByName, conversation, prepared)
	}
	subject := supportTranscriptSubject(workspaceName, conversation)
	client := s.emailFallbackService.emailClient
	if err := checkWidgetDisclosure(ctx, s.conversationRepo.DB(), conversation, publicMessages, []string{recipientEmail}); err != nil {
		return err
	}
	if err := s.checkDirectSupportEmail(ctx, workspaceID, conversation.ID, recipientEmail, &requestedAt); err != nil {
		return err
	}
	if len(attachments) == 0 {
		return client.SendEmail(recipientEmail, subject, htmlBody, textBody)
	}
	_, err = client.SendEmailWithHeadersAndAttachments(client.FromEmail(), recipientEmail, subject, htmlBody, textBody, "", nil, attachments)
	return err
}

// createWidgetConversation commits contact, conversation, session and first message
// together. Re-read the token after admission: a request may have loaded it before
// deletion revoked it. No identity writes or realtime events escape a rollback.
func (s *SupportInboxService) createWidgetConversation(ctx context.Context, session *model.SupportWidgetSession, subject, content string, quickOption *model.SupportWidgetQuickOption) (*model.SupportWidgetSession, *model.SupportMessage, error) {
	var optionMailboxID *string
	var optionTagIDs []string
	if quickOption != nil {
		optionMailboxID, optionTagIDs = quickOption.MailboxID, quickOption.TagIDs
	}
	// Routing may consult services on the base connection; prepare it before
	// opening admission so even a single-connection pool remains usable.
	mailboxID, mailbox, err := s.maybeApplyMailboxRoutingForChannel(ctx, session.WorkspaceID, optionMailboxID, true, "widget")
	if optionMailboxID != nil && errors.Is(err, errMailboxUnavailable) {
		// The option's inbox was archived after the widget cached its config.
		slog.WarnContext(ctx, "quick option inbox unavailable, using default routing", "workspace_id", session.WorkspaceID, "mailbox_id", *optionMailboxID, "error", err)
		mailboxID, mailbox, err = s.maybeApplyMailboxRoutingForChannel(ctx, session.WorkspaceID, nil, true, "widget")
	}
	if err != nil {
		return nil, nil, err
	}
	var ownerID *string
	flowState := model.SupportConversationFlowStateWaitingForHuman
	if mailbox != nil {
		ownerID, flowState, err = s.determineMailboxOwner(ctx, session.WorkspaceID, mailbox, nil)
		if err != nil {
			return nil, nil, err
		}
	}
	screening := s.screenWidget(ctx, session.WorkspaceID, session.ID, content)
	var createdTicket *model.SupportConversation
	var message *model.SupportMessage
	err = s.conversationRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := repository.LockContactAnonymization(tx, session.WorkspaceID); err != nil {
			return err
		}
		sessionRepo := s.sessionRepo.WithTx(tx)
		current, err := sessionRepo.GetByToken(ctx, session.SessionToken)
		if err != nil {
			return err
		}
		if current == nil || current.RevokedAt != nil || !time.Now().UTC().Before(current.ExpiresAt) {
			return fmt.Errorf("widget session is unavailable or expired")
		}
		session = current
		// Another first message may have attached this session while we waited.
		if session.ConversationID != nil {
			conv, err := s.conversationRepo.WithTx(tx).GetByID(ctx, session.WorkspaceID, *session.ConversationID, "", model.RoleOwner)
			if err != nil {
				return err
			}
			if conv != nil {
				return nil
			}
			session.ConversationID = nil
		}
		ticket := &model.SupportConversation{
			WorkspaceID:   session.WorkspaceID,
			Subject:       subject,
			Status:        "open",
			FlowState:     strPtr(model.SupportConversationFlowStateWaitingForHuman),
			Priority:      "medium",
			Channel:       "widget",
			CustomerName:  session.CustomerName,
			CustomerEmail: session.CustomerEmail,
			AnonymousID:   &session.AnonymousID,
			CRMCompanyID:  session.CRMCompanyID,
			Source:        "widget",
		}

		ticket.ID = uuid.NewString()
		session.ConversationID = &ticket.ID
		message = widgetCustomerMessage(session, content)
		if err := screenWidgetMessage(ctx, tx, message, screening); err != nil {
			return err
		}
		ticket.MailboxID = mailboxID
		ticket.AssignedUserID = ownerID
		ticket.FlowState = strPtr(flowState)

		if message.StopsAutomation() {
			ticket.CRMCompanyID = nil
			optionTagIDs = nil
			if ticket.AssignedUserID == nil {
				ticket.FlowState = strPtr(model.SupportConversationFlowStateWaitingForHuman)
			}
			ticket.Subject = "Widget conversation"
		} else if s.contactRepo != nil {
			if contactID := s.matchOrCreateCRMContactTx(ctx, s.contactRepo.WithTx(tx), session.WorkspaceID, session.CustomerEmail, session.CustomerName, "widget_prechat"); contactID != nil {
				ticket.CRMContactID = contactID
			}
		}
		if err := s.conversationRepo.WithTx(tx).Create(ctx, ticket); err != nil {
			return err
		}
		createdTicket = ticket
		if err := sessionRepo.Update(ctx, session); err != nil {
			return err
		}
		for _, tagID := range optionTagIDs {
			// Tags deleted after the widget cached its config are skipped.
			if err := repository.NewSupportTagRepository(tx).AddConversationTag(ctx, session.WorkspaceID, ticket.ID, tagID); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if err := s.messageRepo.WithTx(tx).Create(ctx, message); err != nil {
			return err
		}
		return s.createWidgetDecline(ctx, tx, message)
	})
	if err == nil && createdTicket != nil && !message.StopsAutomation() {
		s.notificationService.notifySupportAssignment(ctx, createdTicket, derefString(createdTicket.AssignedUserID), "")
	}
	return session, message, err
}

// widgetQuickOption finds a configured quick option. An unknown ID, such as
// one deleted after the widget cached its config, gets default routing.
func (s *SupportInboxService) widgetQuickOption(ctx context.Context, workspaceID, id string) (*model.SupportWidgetQuickOption, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("load widget quick options: %w", err)
	}
	if inst == nil {
		return nil, nil
	}
	var settings struct {
		QuickOptions []model.SupportWidgetQuickOption `json:"quick_options"`
	}
	if err := json.Unmarshal([]byte(inst.Settings), &settings); err != nil {
		return nil, fmt.Errorf("decode widget quick options: %w", err)
	}
	for _, option := range settings.QuickOptions {
		if option.ID == id {
			return &option, nil
		}
	}
	return nil, nil
}

func widgetCustomerMessage(session *model.SupportWidgetSession, content string) *model.SupportMessage {
	displayName := "Customer"
	if session.CustomerName != nil && *session.CustomerName != "" {
		displayName = *session.CustomerName
	}
	return &model.SupportMessage{
		WorkspaceID: session.WorkspaceID, ConversationID: *session.ConversationID,
		SenderType: "customer", SenderDisplayName: &displayName,
		Content: strings.TrimSpace(content), IsInternal: false,
		MessageType: "reply", ViaChannel: strPtr("widget"),
	}
}

// WidgetCreateMessage creates a message from an external widget user.
func (s *SupportInboxService) WidgetCreateMessage(ctx context.Context, sessionToken, content string, attachmentIDs []string, quickOptionID string) (*model.SupportMessage, error) {
	session, err := s.GetWidgetSession(ctx, sessionToken)
	if err != nil {
		return nil, err
	}
	if session.ConversationID != nil {
		if err := s.checkWidgetEmailRequirement(ctx, session.WorkspaceID, *session.ConversationID, derefString(session.CustomerEmail), false); err != nil {
			return nil, err
		}
	}
	initialConversationID := session.ConversationID
	if s.attachmentService != nil && len(attachmentIDs) > 0 {
		if err := s.attachmentService.ValidateWidgetAttachments(
			ctx, attachmentIDs, session.WorkspaceID, session.ID, initialConversationID,
		); err != nil {
			return nil, err
		}
	}
	conversationSubject := truncate(strings.TrimSpace(content), 100)
	if conversationSubject == "" && len(attachmentIDs) > 0 {
		conversationSubject = "Attachment"
	}

	// Set the placeholder subject only after a successful screening decision.
	updateSubject := false
	if session.ConversationID != nil {
		conv, err := s.conversationRepo.GetByID(ctx, session.WorkspaceID, *session.ConversationID, "", model.RoleOwner)
		if err != nil {
			return nil, err
		}
		if conv == nil {
			session.ConversationID = nil
		} else if conv.Subject == "New conversation" && conv.MergedIntoID == nil {
			updateSubject = true
		}
	}

	var msg *model.SupportMessage
	if session.ConversationID == nil {
		option, err := s.widgetQuickOption(ctx, session.WorkspaceID, quickOptionID)
		if err != nil {
			return nil, err
		}
		session, msg, err = s.createWidgetConversation(ctx, session, conversationSubject, content, option)
		if err != nil {
			return nil, err
		}
		if msg != nil {
			s.wsPublisher.Publish(websocket.Event{
				Action: "created", Entity: "support_conversation",
				EntityID: *session.ConversationID, WorkspaceID: session.WorkspaceID,
			})
		}
	}
	var reopened *model.SupportMessage
	if msg == nil {
		msg = widgetCustomerMessage(session, content)
		reopened, err = s.createWidgetReply(ctx, msg)
		if err != nil {
			return nil, err
		}
	}
	displayName := derefString(msg.SenderDisplayName)

	// Link pre-uploaded attachments to this message.
	if s.attachmentService != nil && len(attachmentIDs) > 0 {
		if err := s.attachmentService.LinkWidgetAttachments(
			ctx, attachmentIDs, session.WorkspaceID, session.ID, msg.ConversationID, msg.ID, initialConversationID,
		); err != nil {
			slog.ErrorContext(ctx, "link widget attachments to message", "error", err, "message_id", msg.ID)
		}
		msgs := []model.SupportMessage{*msg}
		if err := s.attachmentService.HydrateMessages(ctx, msgs); err == nil {
			msg.Attachments = msgs[0].Attachments
		}
	}

	s.wsPublisher.Publish(websocket.SupportMessageEvent(session.WorkspaceID, msg, "widget:"+session.ID))
	if reopened != nil {
		s.wsPublisher.Publish(websocket.SupportMessageEvent(session.WorkspaceID, reopened, "widget:"+session.ID))
	}
	if msg.StopsAutomation() {
		if reply := msg.ImmediateWidgetReply; reply != nil {
			s.wsPublisher.Publish(websocket.SupportMessageEvent(session.WorkspaceID, reply, "widget:"+session.ID))
		}
		response := *msg
		response.ConversationID = derefString(session.ConversationID)
		return &response, nil
	}
	if updateSubject && msg.ConversationID == derefString(session.ConversationID) {
		if err := s.conversationRepo.UpdateSubject(ctx, msg.ConversationID, conversationSubject); err != nil {
			slog.WarnContext(ctx, "update widget conversation subject", "error", err)
		}
	}
	s.enrichSupportMessageLinksAsync(msg, "widget:"+session.ID)
	s.recordSupportEvent(SupportEventInput{
		WorkspaceID: session.WorkspaceID, EventType: model.SupportEventCustomerMessageCreated,
		ConversationID: &msg.ConversationID, MessageID: &msg.ID,
		ActorType: model.SupportEventActorCustomer, Channel: "widget",
	})

	if conv, err := s.conversationRepo.GetByID(ctx, session.WorkspaceID, msg.ConversationID, "", model.RoleOwner); err == nil {
		ProcessSupportCustomerReplyNotification(ctx, s.notificationService, s.pushSenderService, conv, msg.Content, displayName, msg.ID)
	}

	go s.runWidgetPostMessageAutomation(context.WithoutCancel(ctx), session.WorkspaceID, msg.ConversationID, msg.ID, msg.Content)

	response := *msg
	if session.ConversationID != nil {
		response.ConversationID = *session.ConversationID
	}
	return &response, nil
}

func (s *SupportInboxService) runWidgetPostMessageAutomation(ctx context.Context, workspaceID, conversationID, messageID, content string) {
	if s == nil || s.installationRepo == nil {
		return
	}

	if s.messageRepo != nil && (s.triageService != nil || s.supportAIService != nil) {
		source, err := s.messageRepo.GetByID(ctx, messageID)
		if err != nil || source == nil || source.WorkspaceID != workspaceID || source.ConversationID != conversationID {
			return
		}
		if stopped, err := s.messageRepo.ScreeningInterrupted(ctx, source); err != nil || stopped {
			return
		}
		content = source.Content
	}
	if s.triageService != nil {
		if _, err := s.triageService.EvaluateAndRoute(ctx, workspaceID, conversationID, messageID); err != nil {
			slog.ErrorContext(ctx, "widget support triage failed", "workspace_id", workspaceID, "conversation_id", conversationID, "message_id", messageID, "error", err)
		}
	}

	inst, instErr := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	settings := model.DefaultSupportInboxSettings()
	if instErr == nil && inst != nil {
		settings = parseSettings(inst.Settings)
	}

	if !model.SupportAIChannelEnabled(settings, "chat") {
		conv, err := s.conversationRepo.GetByID(ctx, workspaceID, conversationID, "", model.RoleOwner)
		if err == nil && conv != nil && (conv.AssignedAgentID != nil || derefString(conv.AIState) == "pending") {
			flow := supportEmailReopenFlowState(conv)
			if err := s.conversationRepo.UpdateFields(ctx, workspaceID, conversationID, map[string]any{"assigned_agent_id": nil, "ai_state": "escalated", "human_takeover": true, "flow_state": flow}); err != nil {
				slog.ErrorContext(ctx, "release disabled chat AI ownership", "error", err)
			}
		}
		return
	}

	if shouldAutomaticallyProcessSupportAI(settings) && s.supportAIService != nil {
		conv, convErr := s.conversationRepo.GetByID(ctx, workspaceID, conversationID, "", model.RoleOwner)
		if convErr != nil || conv == nil || !model.SupportAIReplyAllowed(settings, conv, nil) || supportConversationHumanOwned(conv) || conv.CustomerRequestedHumanAt != nil || derefString(conv.AIState) == "escalated" || derefString(conv.FlowState) == model.SupportConversationFlowStateAssignedToHuman {
			return
		}

		if pubErr := s.supportAIService.PublishAIRequest(ctx, workspaceID, conversationID, messageID, content); pubErr != nil {
			slog.ErrorContext(ctx, "failed to publish AI request event",
				"workspace_id", workspaceID,
				"conversation_id", conversationID,
				"error", pubErr,
			)
			if shouldCreatePublicSupportAIReply(settings) {
				go s.maybeAutoRunConversationAgent(context.WithoutCancel(ctx), workspaceID, conversationID)
			}
			return
		}

		agentID := strings.TrimSpace(*settings.AIAgentID)
		pending := "pending"
		if err := s.conversationRepo.UpdateFields(ctx, workspaceID, conversationID, map[string]any{
			"ai_state":          &pending,
			"assigned_agent_id": &agentID,
			"flow_state":        model.SupportConversationFlowStateAIHandling,
		}); err != nil {
			slog.ErrorContext(ctx, "set AI handling state after widget triage", "workspace_id", workspaceID, "conversation_id", conversationID, "error", err)
		}
		return
	}
}

// PublishWidgetTypingIndicator publishes a widget visitor typing event using session context.
func (s *SupportInboxService) PublishWidgetTypingIndicator(ctx context.Context, sessionToken string, isTyping bool) error {
	session, err := s.GetWidgetSession(ctx, sessionToken)
	if err != nil {
		return err
	}
	if session.ConversationID == nil || *session.ConversationID == "" {
		return nil
	}

	root, err := s.mergeRepository().Root(ctx, session.WorkspaceID, *session.ConversationID)
	if err != nil {
		return err
	}
	s.PublishTypingIndicator(ctx, session.WorkspaceID, root, "widget:"+session.ID, isTyping, "")
	return nil
}

// GetWidgetConfig returns widget config by widget key (public).
func (s *SupportInboxService) GetWidgetConfig(ctx context.Context, widgetKey string) (*model.SupportWidgetInstallation, error) {
	return s.installationRepo.GetByWidgetKey(ctx, widgetKey)
}

// GetPublicWidgetConfig returns the public-facing widget config.
func (s *SupportInboxService) GetPublicWidgetConfig(ctx context.Context, widgetKey string) (*model.WidgetConfigResponse, error) {
	inst, err := s.installationRepo.GetByWidgetKey(ctx, widgetKey)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, fmt.Errorf("widget not found")
	}
	return s.buildWidgetConfigResponse(ctx, inst)
}

// GetPublicWidgetConfigByID returns the public-facing widget config by installation ID.
func (s *SupportInboxService) GetPublicWidgetConfigByID(ctx context.Context, id string) (*model.WidgetConfigResponse, error) {
	inst, err := s.installationRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, fmt.Errorf("widget not found")
	}
	return s.buildWidgetConfigResponse(ctx, inst)
}

func (s *SupportInboxService) maybeAutoRunConversationAgent(ctx context.Context, workspaceID, conversationID string) {
	if s == nil || s.conversationAgentRunner == nil || s.installationRepo == nil || s.agentRepo == nil {
		return
	}

	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil || inst == nil {
		if err != nil {
			slog.ErrorContext(ctx, "support widget auto-run: get installation failed", "workspace_id", workspaceID, "conversation_id", conversationID, "error", err)
		}
		return
	}

	settings := parseSettings(inst.Settings)
	if !shouldAutomaticallyProcessSupportAI(settings) || !model.SupportAIChannelEnabled(settings, "chat") {
		return
	}

	conversation, err := s.conversationRepo.GetByID(ctx, workspaceID, conversationID, "", model.RoleOwner)
	if err != nil || conversation == nil {
		if err != nil {
			slog.ErrorContext(ctx, "support widget auto-run: get conversation failed", "workspace_id", workspaceID, "conversation_id", conversationID, "error", err)
		}
		return
	}

	if !model.SupportAIReplyAllowed(settings, conversation, nil) {
		return
	}

	configuredAgentID := strings.TrimSpace(*settings.AIAgentID)
	if conversation.AssignedAgentID == nil || strings.TrimSpace(*conversation.AssignedAgentID) == "" {
		if err := s.assignConversationAgent(ctx, workspaceID, conversationID, configuredAgentID, nil); err != nil {
			slog.ErrorContext(ctx, "support widget auto-run: assign ai agent failed", "workspace_id", workspaceID, "conversation_id", conversationID, "agent_id", configuredAgentID, "error", err)
			return
		}
	} else if strings.TrimSpace(*conversation.AssignedAgentID) != configuredAgentID {
		assignedAgent, err := s.agentRepo.GetByID(ctx, workspaceID, strings.TrimSpace(*conversation.AssignedAgentID))
		if err != nil {
			slog.ErrorContext(ctx, "support widget auto-run: get assigned agent failed", "workspace_id", workspaceID, "conversation_id", conversationID, "agent_id", *conversation.AssignedAgentID, "error", err)
			return
		}
		if assignedAgent == nil {
			return
		}
		if err := validateAgentTarget(assignedAgent, "support_conversation"); err != nil {
			slog.InfoContext(ctx, "support widget auto-run skipped for non-support assignee", "workspace_id", workspaceID, "conversation_id", conversationID, "agent_id", assignedAgent.ID, "error", err)
			return
		}
	}

	if _, err := s.conversationAgentRunner(ctx, workspaceID, conversationID); err != nil {
		slog.ErrorContext(ctx, "support widget auto-run failed", "workspace_id", workspaceID, "conversation_id", conversationID, "error", err)
	}
}

func (s *SupportInboxService) enrichWidgetConversationOwners(ctx context.Context, workspaceID string, conversations []model.SupportConversation) {
	if len(conversations) == 0 {
		return
	}

	ownerIDs := make(map[string]struct{}, len(conversations))
	for _, conversation := range conversations {
		if conversation.OpenedByUserID == nil {
			continue
		}
		ownerID := strings.TrimSpace(*conversation.OpenedByUserID)
		if ownerID != "" {
			ownerIDs[ownerID] = struct{}{}
		}
	}
	if len(ownerIDs) == 0 {
		return
	}

	owners := make(map[string]model.WidgetActiveTeammate, len(ownerIDs))
	now := time.Now()
	settings, _, err := loadSupportAvailability(ctx, s.installationRepo, workspaceID, now)
	if err != nil {
		slog.WarnContext(ctx, "load support settings for widget conversation owners", "error", err, "workspace_id", workspaceID)
	}
	statusByUserID := s.customerTeammates(ctx, workspaceID, settings.BusinessHoursTimezone, now).statusByUserID()
	if s.workspaceRepo != nil {
		if members, err := s.workspaceRepo.ListMembers(ctx, workspaceID); err == nil {
			for _, member := range members {
				if member.UserID == "" || strings.TrimSpace(member.FullName) == "" {
					continue
				}
				owners[member.UserID] = model.WidgetActiveTeammate{
					UserID:    member.UserID,
					Name:      member.FullName,
					AvatarURL: member.AvatarURL,
					Status:    statusByUserID[member.UserID],
				}
			}
		}
	}

	if s.userRepo != nil {
		for ownerID := range ownerIDs {
			if _, ok := owners[ownerID]; ok {
				continue
			}
			user, err := s.userRepo.GetByID(ctx, ownerID)
			if err != nil || user == nil || strings.TrimSpace(user.FullName) == "" {
				continue
			}
			owners[ownerID] = model.WidgetActiveTeammate{
				UserID:    user.ID,
				Name:      user.FullName,
				AvatarURL: user.AvatarURL,
				Status:    statusByUserID[user.ID],
			}
		}
	}

	for i := range conversations {
		if conversations[i].OpenedByUserID == nil {
			continue
		}
		ownerID := strings.TrimSpace(*conversations[i].OpenedByUserID)
		if ownerID == "" {
			continue
		}
		owner, ok := owners[ownerID]
		if !ok {
			continue
		}
		conversations[i].OpenedByDisplayName = strPtr(owner.Name)
		conversations[i].OpenedByAvatarURL = owner.AvatarURL
		if strings.TrimSpace(owner.Status) != "" {
			conversations[i].OpenedByStatus = strPtr(owner.Status)
		}
	}
}

func supportTeammateStatusRank(status string) int {
	switch strings.TrimSpace(status) {
	case model.SupportTeammateStatusOnline:
		return 0
	case model.SupportTeammateStatusAway:
		return 1
	default:
		return 2
	}
}

// customerTeammates resolves what customers are told about support teammates.
// If that fails nobody is available, so customers are never promised a reply
// that may not come.
func (s *SupportInboxService) customerTeammates(ctx context.Context, workspaceID, timezone string, now time.Time) supportCustomerTeammates {
	teammates, err := resolveSupportCustomerTeammates(ctx, s.workspaceRepo, s.presence, s.statusOverrideRepo, s.responderDirectory, workspaceID, timezone, now)
	if err != nil {
		slog.WarnContext(ctx, "resolve teammates available to customers failed; treating as unavailable", "error", err, "workspace_id", workspaceID)
	}
	return teammates
}

// listWidgetTeammates returns the support team the widget shows customers:
// the teammates who answer customers, or everyone with support access while
// the workspace has no reply history yet.
func (s *SupportInboxService) listWidgetTeammates(ctx context.Context, workspaceID string, customerTeammates supportCustomerTeammates, limit int) []model.WidgetActiveTeammate {
	if s.workspaceRepo == nil {
		return []model.WidgetActiveTeammate{}
	}

	supportUserIDs, err := s.workspaceRepo.ListSupportAccessibleUserIDs(ctx, workspaceID)
	if err != nil || len(supportUserIDs) == 0 {
		return []model.WidgetActiveTeammate{}
	}
	responderIDs := customerTeammates.responderUserIDs()
	supportUserIDSet := make(map[string]struct{}, len(supportUserIDs))
	for _, userID := range supportUserIDs {
		if _, ok := responderIDs[userID]; responderIDs != nil && !ok {
			continue
		}
		supportUserIDSet[userID] = struct{}{}
	}

	statusByUserID := customerTeammates.statusByUserID()

	members, err := s.workspaceRepo.ListMembers(ctx, workspaceID)
	if err != nil {
		return []model.WidgetActiveTeammate{}
	}

	teammates := make([]model.WidgetActiveTeammate, 0, len(members))
	for _, member := range members {
		if strings.TrimSpace(member.UserID) == "" || strings.TrimSpace(member.FullName) == "" {
			continue
		}
		if _, ok := supportUserIDSet[member.UserID]; !ok {
			continue
		}
		status := statusByUserID[member.UserID]
		if status == "" {
			status = model.SupportTeammateStatusOffline
		}
		teammates = append(teammates, model.WidgetActiveTeammate{
			UserID:    member.UserID,
			Name:      member.FullName,
			AvatarURL: member.AvatarURL,
			Status:    status,
		})
	}

	sort.SliceStable(teammates, func(i, j int) bool {
		left := teammates[i]
		right := teammates[j]
		if supportTeammateStatusRank(left.Status) != supportTeammateStatusRank(right.Status) {
			return supportTeammateStatusRank(left.Status) < supportTeammateStatusRank(right.Status)
		}
		return strings.ToLower(left.Name) < strings.ToLower(right.Name)
	})

	if limit > 0 && len(teammates) > limit {
		return teammates[:limit]
	}
	return teammates
}

func widgetActiveTeammateFromConversation(conversation *model.SupportConversation) *model.WidgetActiveTeammate {
	if conversation == nil || conversation.OpenedByUserID == nil || conversation.OpenedByDisplayName == nil {
		return nil
	}
	userID := strings.TrimSpace(*conversation.OpenedByUserID)
	name := strings.TrimSpace(*conversation.OpenedByDisplayName)
	if userID == "" || name == "" {
		return nil
	}
	return &model.WidgetActiveTeammate{
		UserID:    userID,
		Name:      name,
		AvatarURL: conversation.OpenedByAvatarURL,
		Status: func() string {
			if conversation.OpenedByStatus == nil {
				return ""
			}
			return strings.TrimSpace(*conversation.OpenedByStatus)
		}(),
	}
}

// buildWidgetConfigResponse maps installation settings to the nested WidgetConfig
// shape expected by the widget-core TypeScript interface.
func (s *SupportInboxService) buildWidgetConfigResponse(ctx context.Context, inst *model.SupportWidgetInstallation) (*model.WidgetConfigResponse, error) {
	settings := parseSettings(inst.Settings)
	settings.AIEnabled = settings.AIEnabled && model.SupportAIChannelEnabled(settings, "chat")

	position := settings.LauncherPosition
	if position == "" || position == "bottom_right" {
		position = "bottom-right"
	} else if position == "bottom_left" {
		position = "bottom-left"
	}

	primaryColor := settings.BrandColor
	if primaryColor == "" {
		primaryColor = "#6366f1"
	}

	helpSpaces, err := s.resolveWidgetHelpSpaces(ctx, inst.WorkspaceID, settings.WidgetHelpSpaceIDs)
	if err != nil {
		return nil, err
	}

	s.applyHelpCenterWidgetBranding(ctx, inst.WorkspaceID, &settings)

	now := time.Now()
	customerTeammates := s.customerTeammates(ctx, inst.WorkspaceID, settings.BusinessHoursTimezone, now)
	quickOptions := make([]model.WidgetQuickOption, 0, len(settings.QuickOptions))
	for _, option := range settings.QuickOptions {
		quickOptions = append(quickOptions, model.WidgetQuickOption{ID: option.ID, Label: option.Label})
	}

	return &model.WidgetConfigResponse{
		AIDisplayName: settings.AIDisplayName,
		PrivacyNotice: model.WidgetConfigPrivacyNotice{Enabled: settings.PrivacyNoticeEnabled, PolicyURL: settings.PrivacyPolicyURL, Text: settings.PrivacyNoticeText},
		WorkspaceID:   inst.WorkspaceID,
		WorkspaceName: settings.WidgetName,
		Branding: model.WidgetConfigBranding{
			PrimaryColor:    primaryColor,
			LogoURL:         settings.LogoURL,
			AvatarURL:       settings.WidgetAvatarURL,
			WelcomeMessage:  settings.WelcomeMessage,
			WidgetPosition:  position,
			ShowBranding:    settings.ShowBranding,
			LauncherIcon:    settings.LauncherIcon,
			ColorScheme:     settings.ColorScheme,
			ButtonColor:     settings.ButtonColor,
			ButtonIconColor: settings.ButtonIconColor,
		},
		Features: model.WidgetConfigFeatures{
			AIEnabled:          settings.AIEnabled,
			AIFirst:            settings.AIEnabled && settings.AIResponseMode == "ai_first",
			ShowTalkToHuman:    settings.ShowTalkToHuman,
			EscalationMessage:  settings.EscalationMessage,
			FileUploads:        settings.FileUploadsEnabled,
			EmailCaptureTiming: settings.EmailCaptureTiming,
			PreChatForm:        settings.EmailCaptureTiming != "never",
			RequirePhone:       settings.RequirePhoneAfterEmail,
			CSATRating:         settings.CSATEnabled,
			ForceIdentify:      settings.ForceVisitorIdentity,
		},
		Availability:       buildWidgetAvailability(settings, now, customerTeammates.anyAvailable()),
		AvailableTeammates: s.listWidgetTeammates(ctx, inst.WorkspaceID, customerTeammates, 5),
		HelpSpaces:         helpSpaces,

		QuickOptions:               quickOptions,
		QuickOptionsShowWhenClosed: settings.QuickOptionsShowWhenClosed,
		QuickOptionsShowGreeting:   settings.QuickOptionsShowGreeting,
	}, nil
}

// applyHelpCenterWidgetBranding fills an unset widget name, logo, and avatar
// from the workspace's published help center, so a widget nobody has styled
// yet carries the brand instead of the generic "Support" label. Values an
// admin saved always win, and nothing is written back.
func (s *SupportInboxService) applyHelpCenterWidgetBranding(ctx context.Context, workspaceID string, settings *model.SupportInboxSettings) {
	if s.docsHelpcenterRepo == nil || settings == nil {
		return
	}
	if settings.WidgetName != "" && settings.LogoURL != "" && settings.WidgetAvatarURL != "" {
		return
	}
	cfg, err := s.docsHelpcenterRepo.GetConfig(ctx, workspaceID)
	if err != nil {
		slog.WarnContext(ctx, "read help center branding for widget", "error", err, "workspace_id", workspaceID)
		return
	}
	if cfg == nil || !cfg.IsPublished {
		return
	}
	if settings.WidgetName == "" {
		settings.WidgetName = strings.TrimSpace(cfg.BrandName)
	}
	// The favicon is the square mark; a wordmark logo is the fallback.
	mark := stringPtrTrimmed(cfg.FaviconURL)
	if mark == "" {
		mark = stringPtrTrimmed(cfg.BrandLogoURL)
	}
	if settings.LogoURL == "" {
		settings.LogoURL = mark
	}
	// The avatar is no longer set separately in Settings: it follows the logo.
	if settings.WidgetAvatarURL == "" {
		settings.WidgetAvatarURL = settings.LogoURL
	}
}

func (s *SupportInboxService) resolveWidgetHelpSpaces(ctx context.Context, workspaceID string, configuredIDs []string) ([]model.WidgetHelpSpace, error) {
	if len(configuredIDs) == 0 {
		return []model.WidgetHelpSpace{}, nil
	}
	if s.docsSpaceRepo == nil {
		return nil, fmt.Errorf("docs spaces repository not configured")
	}

	spaces, err := s.docsSpaceRepo.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]model.DocsSpace, len(spaces))
	for _, space := range spaces {
		// Spaces for signed-in portal customers never reach the widget.
		if space.Type == model.SpaceTypeExternalCapable && space.HelpcenterAudience == model.HelpcenterAudiencePublic {
			byID[space.ID] = space
		}
	}

	result := make([]model.WidgetHelpSpace, 0, len(configuredIDs))
	seen := make(map[string]struct{}, len(configuredIDs))
	for _, id := range configuredIDs {
		if _, alreadySeen := seen[id]; alreadySeen {
			continue
		}
		space, ok := byID[id]
		if !ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, model.WidgetHelpSpace{
			ID:   space.ID,
			Name: space.Name,
			Slug: space.Slug,
			Icon: space.Icon,
		})
	}

	return result, nil
}

func (s *SupportInboxService) getAllowedWidgetHelpSpaces(ctx context.Context, widgetKey string) (*model.SupportWidgetInstallation, []model.WidgetHelpSpace, error) {
	inst, err := s.installationRepo.GetByWidgetKey(ctx, widgetKey)
	if err != nil {
		return nil, nil, err
	}
	if inst == nil {
		return nil, nil, fmt.Errorf("widget not found")
	}

	settings := parseSettings(inst.Settings)
	spaces, err := s.resolveWidgetHelpSpaces(ctx, inst.WorkspaceID, settings.WidgetHelpSpaceIDs)
	if err != nil {
		return nil, nil, err
	}

	return inst, spaces, nil
}

func findWidgetHelpSpaceBySlug(spaces []model.WidgetHelpSpace, slug string) *model.WidgetHelpSpace {
	for i := range spaces {
		if spaces[i].Slug == slug {
			return &spaces[i]
		}
	}
	return nil
}

func widgetHelpSpaceIDs(spaces []model.WidgetHelpSpace) []string {
	ids := make([]string, 0, len(spaces))
	for _, space := range spaces {
		ids = append(ids, space.ID)
	}
	return ids
}

func (s *SupportInboxService) resolveWidgetHelpCollection(ctx context.Context, workspaceID, collectionKey string, allowedSpaces []model.WidgetHelpSpace) (*model.DocsCollection, error) {
	if s.docsCollectionRepo == nil {
		return nil, fmt.Errorf("docs collections repository not configured")
	}

	if _, publicID, ok := parseDocsHelpcenterCollectionKey(collectionKey); ok {
		return s.docsCollectionRepo.GetByPublicID(ctx, publicID)
	}

	allowedByID := make(map[string]struct{}, len(allowedSpaces))
	for _, space := range allowedSpaces {
		allowedByID[space.ID] = struct{}{}
	}

	collections, err := s.docsCollectionRepo.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	var match *model.DocsCollection
	trimmedKey := strings.TrimSpace(collectionKey)
	for i := range collections {
		collection := collections[i]
		if collection.Slug != trimmedKey {
			continue
		}
		if _, ok := allowedByID[collection.SpaceID]; !ok {
			continue
		}
		if match != nil {
			return nil, nil
		}
		candidate := collection
		match = &candidate
	}

	return match, nil
}

// ListWidgetHelpCollections returns widget-visible collections for a selected space.
func (s *SupportInboxService) ListWidgetHelpCollections(ctx context.Context, widgetKey, spaceSlug string) ([]model.WidgetHelpCollection, error) {
	_, allowedSpaces, err := s.getAllowedWidgetHelpSpaces(ctx, widgetKey)
	if err != nil {
		return nil, err
	}

	space := findWidgetHelpSpaceBySlug(allowedSpaces, spaceSlug)
	if space == nil {
		return nil, fmt.Errorf("space not found")
	}
	if s.docsHelpcenterRepo == nil {
		return nil, fmt.Errorf("docs helpcenter repository not configured")
	}

	return s.docsHelpcenterRepo.ListWidgetCollections(ctx, space.ID)
}

// ListWidgetHelpArticles returns widget-visible articles for a selected collection.
func (s *SupportInboxService) ListWidgetHelpArticles(ctx context.Context, widgetKey, collectionSlug string) ([]model.WidgetHelpArticleSummary, error) {
	inst, allowedSpaces, err := s.getAllowedWidgetHelpSpaces(ctx, widgetKey)
	if err != nil {
		return nil, err
	}
	if s.docsHelpcenterRepo == nil || s.docsCollectionRepo == nil {
		return nil, fmt.Errorf("docs repositories not configured")
	}

	if strings.HasPrefix(collectionSlug, "uncategorized:") {
		spaceID := strings.TrimPrefix(collectionSlug, "uncategorized:")
		for _, space := range allowedSpaces {
			if space.ID == spaceID {
				articles, err := s.docsHelpcenterRepo.ListWidgetArticlesBySpaceUncategorized(ctx, spaceID)
				if err != nil {
					return nil, err
				}
				return withWidgetArticleKeys(articles), nil
			}
		}
		return nil, fmt.Errorf("collection not found")
	}

	collection, err := s.resolveWidgetHelpCollection(ctx, inst.WorkspaceID, collectionSlug, allowedSpaces)
	if err != nil {
		return nil, err
	}
	if collection == nil || collection.WorkspaceID != inst.WorkspaceID {
		return nil, fmt.Errorf("collection not found")
	}

	allowedByID := make(map[string]struct{}, len(allowedSpaces))
	for _, space := range allowedSpaces {
		allowedByID[space.ID] = struct{}{}
	}
	if _, ok := allowedByID[collection.SpaceID]; !ok {
		return nil, fmt.Errorf("collection not found")
	}

	articles, err := s.docsHelpcenterRepo.ListWidgetArticlesByCollectionID(ctx, collection.ID)
	if err != nil {
		return nil, err
	}
	return withWidgetArticleKeys(articles), nil
}

// SearchWidgetHelpArticles searches published help-center articles in the docs spaces
// selected for the widget.
// SearchWidgetHelpArticles searches widget-visible help articles. anonymousID is
// the caller's durable browser identity when known; it is optional, and is
// recorded on the resulting support event so that self-service searches stay
// attributable to the visitor who made them.
func (s *SupportInboxService) SearchWidgetHelpArticles(ctx context.Context, widgetKey, query string, limit int, anonymousID string, coverageSignal bool) ([]model.WidgetHelpSearchResult, error) {
	inst, allowedSpaces, err := s.getAllowedWidgetHelpSpaces(ctx, widgetKey)
	if err != nil {
		return nil, err
	}
	if s.docsSearchRepo == nil || s.docsHelpcenterRepo == nil {
		return nil, fmt.Errorf("docs search repository not configured")
	}

	cfg, err := s.docsHelpcenterRepo.GetConfig(ctx, inst.WorkspaceID)
	if err != nil {
		return nil, err
	}
	locale := defaultHelpcenterLocale(cfg)
	if limit <= 0 || limit > 20 {
		limit = 8
	}

	found, err := s.searchWidgetHelp(ctx, "widget_help", inst.WorkspaceID, locale, query, allowedSpaces, limit)
	if err != nil {
		return nil, err
	}
	results := make([]model.WidgetHelpSearchResult, 0, limit)
	seen := make(map[string]struct{})
	for _, result := range found {
		if len(results) >= limit {
			break
		}
		articleKey := buildDocsHelpcenterArticleKey(result.Slug, result.PublicID)
		if articleKey == "" {
			articleKey = result.ID
		}
		if _, ok := seen[articleKey]; ok {
			continue
		}
		seen[articleKey] = struct{}{}
		results = append(results, model.WidgetHelpSearchResult{
			ID:             result.ID,
			Title:          result.Title,
			Slug:           result.Slug,
			PublicID:       result.PublicID,
			ArticleKey:     articleKey,
			Excerpt:        result.Excerpt,
			CollectionName: result.CollectionName,
			SpaceName:      result.SpaceName,
		})
	}

	searchSourceSignal := model.SupportCoverageSourceSelfService
	if coverageSignal && len(results) == 0 && IsEligibleCoverageWidgetSignal(query) {
		searchSourceSignal = "no_results"
	}
	s.recordSupportEvent(SupportEventInput{
		WorkspaceID:  inst.WorkspaceID,
		EventType:    model.SupportEventWidgetSearchPerformed,
		AnonymousID:  NormalizeVisitorAnonymousID(anonymousID),
		ActorType:    model.SupportEventActorCustomer,
		Channel:      "widget",
		SourceSignal: searchSourceSignal,
		IssueSummary: query,
		Metadata: map[string]any{
			"query":                    query,
			"result_count":             len(results),
			"surface":                  "widget_help",
			"coverage_signal_eligible": coverageSignal,
		},
	})

	return results, nil
}

// searchWidgetHelp searches the help spaces chosen for customers, which the
// Messenger help tab and portal suggestions share, with the shared knowledge
// search. Per-space full text remains the floor: it runs when the shared
// search is not connected or finds nothing in those spaces, so results never
// regress. surface names the caller for metering.
func (s *SupportInboxService) searchWidgetHelp(ctx context.Context, surface, workspaceID, locale, query string, spaces []model.WidgetHelpSpace, limit int) ([]model.PublicSearchResultResponse, error) {
	if s.knowledgeSearch != nil {
		allowed := make(map[string]bool, len(spaces))
		for _, space := range spaces {
			allowed[space.Slug] = true
		}
		// Ask for the most results, since some may be in spaces the widget hides.
		found, err := s.knowledgeSearch.Search(WithKnowledgeSurface(ctx, surface), workspaceID, locale, "", query, "", 20)
		if err != nil {
			return nil, err
		}
		results := make([]model.PublicSearchResultResponse, 0, len(found))
		for _, result := range found {
			if allowed[result.SpaceSlug] {
				results = append(results, result)
			}
		}
		if len(results) > 0 {
			return results, nil
		}
	}
	var results []model.PublicSearchResultResponse
	for _, space := range spaces {
		spaceResults, err := s.docsSearchRepo.PublicSearch(ctx, workspaceID, locale, query, space.Slug, limit)
		if err != nil {
			return nil, err
		}
		results = append(results, spaceResults...)
	}
	return results, nil
}

// publicKnowledgeSearch searches published help center articles; it is
// implemented by HelpcenterAISearchService.
type publicKnowledgeSearch interface {
	Search(ctx context.Context, workspaceID, locale, fallbackLocale, query, spaceSlug string, limit int) ([]model.PublicSearchResultResponse, error)
}

// SetKnowledgeSearch connects the shared public knowledge search used by the
// widget's help tab.
func (s *SupportInboxService) SetKnowledgeSearch(search *HelpcenterAISearchService) {
	if search != nil {
		s.knowledgeSearch = search
	}
}

// GetWidgetHelpArticle returns a widget-visible article with rendered HTML content.
func (s *SupportInboxService) GetWidgetHelpArticle(ctx context.Context, widgetKey, articleKey string) (*model.WidgetHelpArticle, error) {
	inst, allowedSpaces, err := s.getAllowedWidgetHelpSpaces(ctx, widgetKey)
	if err != nil {
		return nil, err
	}
	if s.docsHelpcenterRepo == nil {
		return nil, fmt.Errorf("docs helpcenter repository not configured")
	}

	spaceIDs := widgetHelpSpaceIDs(allowedSpaces)
	var (
		doc     *model.DocsDocument
		article *model.DocsHelpcenterArticle
		content *model.DocsContent
	)
	if _, publicID, ok := parseDocsHelpcenterArticleKey(articleKey); ok {
		doc, article, content, err = s.docsHelpcenterRepo.GetPublicArticleByPublicIDInSpaces(ctx, spaceIDs, publicID)
	} else {
		doc, article, content, err = s.docsHelpcenterRepo.GetPublicArticleByDocumentIDInSpaces(ctx, spaceIDs, articleKey)
	}
	if err != nil {
		return nil, err
	}
	if doc == nil || article == nil {
		return nil, fmt.Errorf("article not found")
	}

	var contentJSON json.RawMessage
	if content != nil {
		contentJSON = content.Content
	}

	publicPath, err := s.buildWidgetHelpArticlePublicPath(ctx, inst.WorkspaceID, article)
	if err != nil {
		return nil, err
	}

	slug := strings.TrimSpace(article.Slug)
	publicID := strings.TrimSpace(article.PublicID)

	return &model.WidgetHelpArticle{
		ID:          doc.ID,
		Title:       doc.Title,
		Slug:        slug,
		PublicID:    publicID,
		ArticleKey:  buildDocsHelpcenterArticleKey(slug, publicID),
		Excerpt:     doc.Excerpt,
		Icon:        doc.Icon,
		ContentHTML: renderWidgetArticleHTML(resolvePublicDocumentLinksForRender(ctx, s.docsHelpcenterRepo, inst.WorkspaceID, "", contentJSON)),
		PublicPath:  publicPath,
	}, nil
}

func withWidgetArticleKeys(articles []model.WidgetHelpArticleSummary) []model.WidgetHelpArticleSummary {
	for i := range articles {
		articles[i].ArticleKey = buildDocsHelpcenterArticleKey(articles[i].Slug, articles[i].PublicID)
	}
	return articles
}

func (s *SupportInboxService) buildWidgetHelpArticlePublicPath(ctx context.Context, workspaceID string, article *model.DocsHelpcenterArticle) (*string, error) {
	if article == nil || s.docsHelpcenterRepo == nil {
		return nil, nil
	}

	cfg, err := s.docsHelpcenterRepo.GetConfig(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("get help center config: %w", err)
	}
	if cfg == nil || strings.TrimSpace(cfg.Subdomain) == "" {
		return nil, nil
	}

	articleSlug := strings.TrimSpace(article.Slug)
	publicID := strings.TrimSpace(article.PublicID)
	if articleSlug == "" || publicID == "" {
		return nil, nil
	}

	articleKey := buildDocsHelpcenterArticleKey(articleSlug, publicID)

	// Only build a public URL when the workspace has a custom domain configured.
	// Without a custom domain the help center may not be publicly reachable,
	// so we return nil and the widget hides the external link.
	if cfg.CustomDomain == nil || strings.TrimSpace(*cfg.CustomDomain) == "" {
		return nil, nil
	}

	domain := strings.TrimSpace(*cfg.CustomDomain)
	if !strings.HasPrefix(domain, "http") {
		domain = "https://" + domain
	}
	baseURL := strings.TrimRight(domain, "/")

	path := fmt.Sprintf("%s/articles/%s", baseURL, articleKey)
	return &path, nil
}

// ListWidgetTokens returns all active widget installations formatted as tokens
// for the events-pipeline rust-capture service.
func (s *SupportInboxService) ListWidgetTokens(ctx context.Context) ([]model.WidgetToken, error) {
	installations, err := s.installationRepo.ListAllActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list widget tokens: %w", err)
	}

	tokens := make([]model.WidgetToken, 0, len(installations))
	for _, inst := range installations {
		workspaceID, err := uuid.Parse(strings.TrimSpace(inst.WorkspaceID))
		if err != nil {
			return nil, fmt.Errorf("widget installation %q has invalid workspace ID", inst.ID)
		}
		tokens = append(tokens, model.WidgetToken{
			ID:                       inst.ID,
			WorkspaceID:              strings.ToLower(workspaceID.String()),
			ClientSecret:             inst.WidgetKey,
			EventHashes:              widgetEventHashes(&inst, time.Now()),
			Origins:                  []string(inst.AllowedOrigins),
			IdentityVerificationMode: inst.IdentityVerificationMode,
		})
	}
	return tokens, nil
}
