package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

// PortalMessage is a customer-safe conversation message.
type PortalMessage struct {
	ID           string  `json:"id"`
	Content      string  `json:"content"`
	SenderType   string  `json:"sender_type"`
	SenderName   *string `json:"sender_name,omitempty"`
	SenderAvatar *string `json:"sender_avatar,omitempty"`
	// SenderAvatarStyle lets the portal draw a teammate's generated avatar.
	SenderAvatarStyle *model.PortalSenderAvatar `json:"sender_avatar_style,omitempty"`
	ViaChannel        string                    `json:"via_channel,omitempty"`
	Attachments       []model.WidgetAttachment  `json:"attachments,omitempty"`
	CreatedAt         time.Time                 `json:"created_at"`
	// FromYou marks the signed-in customer's own messages; other customer
	// messages are from colleagues at the same company.
	FromYou bool `json:"from_you"`
}

// PortalRequestDetail is a customer-safe request with its public messages.
type PortalRequestDetail struct {
	Reference      string    `json:"reference"`
	Number         int       `json:"number"`
	Subject        string    `json:"subject"`
	Status         string    `json:"status"`
	LastActivityAt time.Time `json:"last_activity_at"`
	CanReply       bool      `json:"can_reply"`
	// CanRate is true when the customer may rate the resolved request.
	CanRate  bool                      `json:"can_rate"`
	CSAT     *model.SupportCSATSummary `json:"csat,omitempty"`
	Messages []PortalMessage           `json:"messages"`
	// Own is false for a colleague's request opened through company
	// visibility; RequesterName then says who asked.
	Own           bool    `json:"own"`
	RequesterName *string `json:"requester_name,omitempty"`
	// ReplyExpectedBy is when the team's next reply is due; see
	// portalReplyExpectedBy.
	ReplyExpectedBy *time.Time `json:"reply_expected_by,omitempty"`
	// RequestType and Fields are the request's type and the values of its
	// customer-visible fields; internal fields never reach the portal.
	RequestType *string            `json:"request_type,omitempty"`
	Fields      []PortalFieldValue `json:"fields"`
	// CC is who the request copies; CanEditCC is true for the requester
	// when the workspace lets requesters copy people. Copied is true when
	// the viewer sees the request because it copies them.
	CC        []string `json:"cc"`
	CanEditCC bool     `json:"can_edit_cc"`
	Copied    bool     `json:"copied,omitempty"`
}

type portalReplySourceKey struct{}
type portalReplyAuditKey struct{}
type portalReplyAudit struct{ IdentityID, SessionID string }
type portalReplyAIKey struct{}

// portalAIQueueAllowed reports whether a new portal message gets a private
// AI suggestion: drafts are on and nobody owns the request yet.
func portalAIQueueAllowed(settings model.SupportInboxSettings, ownerID *string) bool {
	if !settings.PortalAIDraftsEnabled() {
		return false
	}
	return ownerID == nil || strings.TrimSpace(*ownerID) == ""
}

// StartAnonymousIntake issues a one-use intake token for an unverified address.
func (s *CustomerPortalService) StartAnonymousIntake(ctx context.Context, ws *PortalWorkspace, address string) (string, error) {
	if !s.anonymousIntakeEnabled(ws) {
		return "", ErrPortalAnonymousIntakeDisabled
	}
	address, ok := normalizePortalEmail(address)
	if !ok {
		return "", ErrPortalAuthInvalid
	}
	secret, err := portalSecret()
	if err != nil {
		return "", err
	}
	if err := s.repo.CreateIntakeSession(ctx, &model.PortalIntakeSession{
		ID: uuid.NewString(), WorkspaceID: ws.ID, Email: address,
		TokenHash: portalHash(secret), ExpiresAt: time.Now().Add(portalIntakeTTL),
	}); err != nil {
		return "", err
	}
	return secret, nil
}

// UploadAnonymousAttachment starts an upload scoped to an intake token.
func (s *CustomerPortalService) UploadAnonymousAttachment(ctx context.Context, ws *PortalWorkspace, secret string, req model.CreateSupportAttachmentRequest) (*model.SupportAttachmentResponse, error) {
	session, err := s.anonymousIntakeSession(ctx, ws, secret)
	if err != nil {
		return nil, err
	}
	if !s.uploadsEnabled(ws) {
		return nil, ErrPortalAttachmentsUnavailable
	}
	return s.inbox.attachmentService.Create(ctx, req, ws.ID, "", "customer", nil, &session.ID)
}

// ConfirmAnonymousAttachment confirms an upload made with the same intake token.
func (s *CustomerPortalService) ConfirmAnonymousAttachment(ctx context.Context, ws *PortalWorkspace, secret, attachmentID string) error {
	session, err := s.anonymousIntakeSession(ctx, ws, secret)
	if err != nil {
		return err
	}
	if !s.uploadsEnabled(ws) {
		return ErrPortalAttachmentsUnavailable
	}
	if !s.inbox.attachmentService.PortalAttachmentOwned(ctx, attachmentID, ws.ID, session.ID, "") {
		return ErrPortalAttachmentsInvalid
	}
	return s.inbox.attachmentService.ConfirmUpload(ctx, attachmentID, "customer", nil, &session.ID)
}

// CreateAnonymousRequest creates a support conversation from an intake token.
// The address is unverified, so the request stays out of every portal until
// the address owner exchanges the confirmation link sent here. An address
// that may not use the portal gets a receipt without a link instead, and
// agents reply by email. Submitting never grants portal access.
func (s *CustomerPortalService) CreateAnonymousRequest(ctx context.Context, ws *PortalWorkspace, secret, subject, description string, attachmentIDs []string, intake *model.PortalIntake, typed PortalRequestFields) error {
	session, err := s.anonymousIntakeSession(ctx, ws, secret)
	if err != nil {
		return err
	}
	subject, description, err = validPortalRequest(subject, description)
	if err != nil {
		return err
	}
	if err := s.validateAttachments(ctx, ws, attachmentIDs, session.ID, ""); err != nil {
		return err
	}
	if intake, err = normalizePortalIntake(intake); err != nil {
		return err
	}
	if len(typed.CCEmails) > 0 {
		return invalidPortalCC("sign in to copy people on a request")
	}
	requestType, fields, err := s.inbox.requestTypes.ValidateSubmission(ctx, ws.ID, typed.RequestTypeID, typed.Fields)
	if err != nil {
		return err
	}
	draft, err := s.routeNewRequest(ctx, ws.ID, session.Email, nil, requestType)
	if err != nil {
		return err
	}
	draft.Subject, draft.Description, draft.AttachmentIDs, draft.Intake = subject, description, attachmentIDs, intake
	applyPortalRequestType(&draft, requestType, fields)
	draft.Screening = s.inbox.screenInbound(ctx, supportSubmission{workspace: ws.ID, channel: "portal", subject: subject, body: description, formTarget: session.Email}, session.ID)
	var conversation *model.SupportConversation
	err = s.repo.ConsumeIntakeSession(ctx, ws.ID, portalHash(secret), time.Now(), func(tx *gorm.DB, current *model.PortalIntakeSession) error {
		draft.UploadSessionID = current.ID
		if err := repository.CheckSubmissionBurst(ctx, tx, ws.ID, &draft.Screening, portalLinksPerAddressPerHour); err != nil {
			return err
		}
		if draft.Screening.Action != model.ScreeningAllow {
			draft.OwnerID = nil
			draft.FlowState = strPtr(model.SupportConversationFlowStateWaitingForHuman)
		} else if s.inbox.contactRepo != nil {
			draft.CRMContactID = s.inbox.matchOrCreateCRMContactTx(ctx, s.inbox.contactRepo.WithTx(tx), ws.ID, &current.Email, nil, "widget_prechat")
		}
		created, _, createErr := s.repo.WithTx(tx).CreateRequest(ctx, draft)
		conversation = created
		return createErr
	})
	if err != nil {
		return err
	}
	s.publishNewRequest(ctx, conversation)
	if draft.Screening.Action != model.ScreeningAllow {
		return nil
	}
	s.recordIntakeCoverageSignal(ws, conversation, intake)
	result, err := s.eligibility(ctx, s.repo, ws, session.Email)
	if err != nil {
		slog.ErrorContext(ctx, "portal eligibility lookup failed", "workspace_id", ws.ID, "conversation_id", conversation.ID, "error", err)
		return nil
	}
	if result.Eligible {
		s.sendLink(ctx, ws, session.Email, &conversation.ID)
	} else {
		s.sendIntakeReceipt(ctx, ws, conversation.ID, session.Email)
	}
	return nil
}

// sendIntakeReceipt tells an address without portal access that its request
// arrived. Portal intake requests are the durable throttle record, so the
// same hourly caps as sign-in links apply without a link row.
func (s *CustomerPortalService) sendIntakeReceipt(ctx context.Context, ws *PortalWorkspace, conversationID, address string) {
	if s.sender == nil {
		return
	}
	now := time.Now().UTC()
	forEmail, forWorkspace, err := s.repo.IntakeRequestCountsSince(ctx, ws.ID, address, now.Add(-time.Hour))
	if err != nil {
		slog.ErrorContext(ctx, "portal intake receipt throttle lookup failed", "workspace_id", ws.ID, "error", err)
		return
	}
	if forEmail > portalLinksPerAddressPerHour || forWorkspace > portalLinksPerWorkspaceHour {
		slog.InfoContext(ctx, "portal intake receipt throttled", "workspace_id", ws.ID)
		return
	}
	if !s.allowRequestEmail(ctx, ws.ID, conversationID, address, &now) {
		return
	}
	if err := s.sender.SendEmail(address, "We received your support request",
		"<p>We received your support request. Our team will reply to this email address.</p>",
		"We received your support request. Our team will reply to this email address."); err != nil {
		slog.ErrorContext(ctx, "portal intake receipt delivery failed", "workspace_id", ws.ID, "error", err)
	}
}

// CreateRequest creates a request owned by the signed-in identity.
func (s *CustomerPortalService) CreateRequest(ctx context.Context, access *PortalAccess, subject, description string, attachmentIDs []string, intake *model.PortalIntake, typed PortalRequestFields) (*model.SupportPortalRequest, error) {
	if !access.Workspace.Settings.PortalIntakeEnabled {
		return nil, ErrPortalIntakeDisabled
	}
	subject, description, err := validPortalRequest(subject, description)
	if err != nil {
		return nil, err
	}
	if err := s.validateAttachments(ctx, &access.Workspace, attachmentIDs, access.Session.ID, ""); err != nil {
		return nil, err
	}
	if intake, err = normalizePortalIntake(intake); err != nil {
		return nil, err
	}
	requestType, fields, err := s.inbox.requestTypes.ValidateSubmission(ctx, access.Workspace.ID, typed.RequestTypeID, typed.Fields)
	if err != nil {
		return nil, err
	}
	cc, err := s.normalizeCC(ctx, access, access.Identity.Email, typed.CCEmails, nil)
	if err != nil {
		return nil, err
	}
	identity := access.Identity
	draft, err := s.routeNewRequest(ctx, access.Workspace.ID, identity.Email, identity.DisplayName, requestType)
	if err != nil {
		return nil, err
	}
	draft.Identity = &identity
	draft.Subject, draft.Description, draft.AttachmentIDs, draft.UploadSessionID, draft.Intake = subject, description, attachmentIDs, access.Session.ID, intake
	applyPortalRequestType(&draft, requestType, fields)
	draft.Screening = s.inbox.screenInbound(ctx, supportSubmission{workspace: access.Workspace.ID, channel: "portal", subject: subject, body: description}, access.Session.ID)
	if draft.Screening.Action != model.ScreeningAllow {
		draft.OwnerID = nil
		draft.FlowState = strPtr(model.SupportConversationFlowStateWaitingForHuman)
	} else {
		draft.EmailCC = cc
		if s.inbox.contactRepo != nil {
			draft.CRMContactID = s.inbox.matchOrCreateCRMContact(ctx, access.Workspace.ID, &identity.Email, identity.DisplayName)
		}
	}
	if draft.Screening.Action == model.ScreeningAllow && portalAIQueueAllowed(access.Workspace.Settings, draft.OwnerID) {
		draft.DispatchAIMode = access.Workspace.Settings.PortalAIMode
	}
	conversation, request, err := s.repo.CreateRequest(ctx, draft)
	if err != nil {
		return nil, err
	}
	s.publishNewRequest(ctx, conversation)
	if draft.Screening.Action != model.ScreeningAllow {
		return request, nil
	}
	s.recordIntakeCoverageSignal(&access.Workspace, conversation, intake)
	if len(cc) > 0 {
		s.recordPortalCCChange(ctx, access, conversation, cc, nil)
		for _, address := range cc {
			s.sendCopyNotice(ctx, access, conversation, request.Reference, address)
		}
	}
	return request, nil
}

// Requests lists the identity's requests. Continuity with new email and
// verified widget conversations is re-evaluated at most once per session
// interval rather than on every read.
func (s *CustomerPortalService) Requests(ctx context.Context, access *PortalAccess, status string) ([]model.SupportPortalRequest, error) {
	due, err := s.repo.MarkSessionReconciled(ctx, access.Session.ID, time.Now(), portalReconcileInterval)
	if err != nil {
		slog.ErrorContext(ctx, "portal reconcile claim failed", "workspace_id", access.Workspace.ID, "portal_identity_id", access.Identity.ID, "error", err)
	} else if due {
		if err := s.repo.ReconcileRequests(ctx, access.Workspace.ID, access.Identity.ID); err != nil {
			slog.ErrorContext(ctx, "portal request reconcile failed", "workspace_id", access.Workspace.ID, "portal_identity_id", access.Identity.ID, "error", err)
		}
	}
	requests, err := s.repo.ListRequests(ctx, access.Workspace.ID, access.Identity.ID, status)
	if err != nil {
		return nil, err
	}
	s.attachReplyExpectedBy(ctx, &access.Workspace, requests)
	return requests, nil
}

// RequestDetail returns a request the session may read: its own, or a
// colleague's through company visibility.
func (s *CustomerPortalService) RequestDetail(ctx context.Context, access *PortalAccess, reference string) (*PortalRequestDetail, error) {
	request, err := s.findRequest(ctx, access, reference)
	if err != nil {
		return nil, err
	}
	if request == nil {
		return nil, ErrPortalRequestNotFound
	}
	conv := request.Conversation
	// Merged requests also show replies shared into them, as the chat widget does.
	messages, err := s.inbox.ListPortalConversationMessages(ctx, access.Workspace.ID, conv.ID)
	if err != nil {
		return nil, err
	}
	assistant := s.assistantName(ctx, &access.Workspace)
	status := model.PortalRequestStatus(conv.Status)
	detail := &PortalRequestDetail{ReplyExpectedBy: s.replyExpectedBy(ctx, &access.Workspace, conv.ID, status), Reference: reference, Number: conv.DisplayID, Subject: conv.Subject, Status: status, LastActivityAt: conv.CreatedAt, CanReply: conv.AnonymizedAt == nil, Messages: []PortalMessage{}, Own: request.Own}
	if !request.Own {
		detail.RequesterName = s.portalRequesterName(ctx, conv)
		s.auditCompanyView(ctx, access, conv, request.Copied)
	}
	// Teammates and inbound email also add people; only the requester sees
	// the list.
	detail.CC = []string{}
	if request.Own {
		detail.CC = append(detail.CC, conv.EmailCC...)
	}
	detail.CanEditCC = request.Own && access.Workspace.Settings.PortalCCMode != "" && conv.AnonymizedAt == nil
	detail.Copied = request.Copied
	if detail.RequestType, detail.Fields, err = s.inbox.requestTypes.CustomerView(ctx, access.Workspace.ID, conv); err != nil {
		return nil, err
	}
	// Only the requester rates their request.
	if request.Own && access.Workspace.Settings.CSATEnabled && conv.AnonymizedAt == nil {
		canRate, err := s.inbox.conversationAcceptsCSAT(ctx, access.Workspace.ID, conv)
		if err != nil {
			return nil, err
		}
		if canRate {
			detail.CanRate = true
			rated := []model.SupportConversation{*conv}
			if err := s.inbox.hydrateConversationCSAT(ctx, access.Workspace.ID, rated); err != nil {
				return nil, err
			}
			detail.CSAT = rated[0].CSAT
		}
	}
	avatars := s.portalSenderAvatars(ctx, access.Workspace.ID, messages)
	authors := s.portalCustomerAuthors(ctx, access.Workspace.ID, messages)
	// Only colleagues' unnamed messages need the requester's name.
	requesterName := sync.OnceValue(func() *string {
		if detail.RequesterName != nil {
			return detail.RequesterName
		}
		return s.portalRequesterName(ctx, conv)
	})
	for i := range messages {
		msg := &messages[i]
		if !portalMessageVisible(msg) {
			continue
		}
		public := projectPortalMessage(msg, assistant)
		public.FromYou = portalMessageFromViewer(msg, &access.Identity, request.Own)
		if msg.SenderType == "customer" && !public.FromYou && strings.TrimSpace(derefString(public.SenderName)) == "" {
			public.SenderName = portalCustomerAuthorName(msg, authors, requesterName)
		}
		if public.SenderType == "user" && msg.SenderUserID != nil {
			if avatar, ok := avatars[*msg.SenderUserID]; ok {
				applyPortalSenderAvatar(&public, avatar)
			}
		}
		detail.Messages = append(detail.Messages, public)
		if msg.CreatedAt.After(detail.LastActivityAt) {
			detail.LastActivityAt = msg.CreatedAt
		}
	}
	if request.Own {
		if err := s.repo.MarkRequestRead(ctx, access.Workspace.ID, access.Identity.ID, reference, time.Now().UTC()); err != nil {
			slog.WarnContext(ctx, "portal request read state update failed", "workspace_id", access.Workspace.ID, "error", err)
		}
	}
	return detail, nil
}

// portalRequesterName is how a colleague's request names who asked: the
// requester's contact name, as in the company request list, else the
// conversation's customer name or email.
func (s *CustomerPortalService) portalRequesterName(ctx context.Context, conv *model.SupportConversation) *string {
	if conv.CRMContactID != nil {
		name, err := s.repo.ContactDisplayName(ctx, conv.WorkspaceID, *conv.CRMContactID)
		if err != nil {
			slog.WarnContext(ctx, "portal requester lookup failed", "workspace_id", conv.WorkspaceID, "error", err)
		} else if name != "" {
			return &name
		}
	}
	for _, value := range []*string{conv.CustomerName, conv.CustomerEmail} {
		if name := strings.TrimSpace(derefString(value)); name != "" {
			return &name
		}
	}
	return nil
}

// portalCustomerAuthors names the portal identities that wrote customer
// messages. A failed lookup leaves colleagues' messages unnamed.
func (s *CustomerPortalService) portalCustomerAuthors(ctx context.Context, workspaceID string, messages []model.SupportMessage) map[string]string {
	seen := map[string]bool{}
	var ids []string
	for i := range messages {
		if id := portalMessageAuthor(&messages[i]).PortalIdentityID; id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	names, err := s.repo.PortalIdentityNames(ctx, workspaceID, ids)
	if err != nil {
		slog.WarnContext(ctx, "portal author lookup failed", "workspace_id", workspaceID, "error", err)
		return nil
	}
	return names
}

// portalCustomerAuthorName names a customer message that carries no sender
// name: its portal author, its email sender, or else the requester.
func portalCustomerAuthorName(msg *model.SupportMessage, authors map[string]string, requesterName func() *string) *string {
	author := portalMessageAuthor(msg)
	switch {
	case author.PortalIdentityID != "":
		if name := authors[author.PortalIdentityID]; name != "" {
			return &name
		}
		return nil
	case strings.TrimSpace(author.EmailSender) != "":
		email := strings.TrimSpace(author.EmailSender)
		return &email
	default:
		return requesterName()
	}
}

// portalMessageAuthorship is who wrote a customer message, as recorded in its
// metadata: portal replies record their identity, inbound email its sender.
type portalMessageAuthorship struct {
	PortalIdentityID string `json:"portal_identity_id"`
	EmailSender      string `json:"email_sender"`
	Unreadable       bool   `json:"-"`
}

func portalMessageAuthor(msg *model.SupportMessage) portalMessageAuthorship {
	var author portalMessageAuthorship
	if msg.SenderType != "customer" || strings.TrimSpace(msg.Metadata) == "" {
		return author
	}
	if err := json.Unmarshal([]byte(msg.Metadata), &author); err != nil {
		return portalMessageAuthorship{Unreadable: true}
	}
	return author
}

// portalMessageFromViewer reports whether a customer message was written by
// the signed-in customer. Portal replies record their identity and inbound
// email records its sender; other customer messages belong to the requester.
func portalMessageFromViewer(msg *model.SupportMessage, viewer *model.SupportPortalIdentity, own bool) bool {
	if msg.SenderType != "customer" {
		return false
	}
	author := portalMessageAuthor(msg)
	switch {
	case author.Unreadable:
		return own
	case author.PortalIdentityID != "":
		return author.PortalIdentityID == viewer.ID
	case strings.TrimSpace(author.EmailSender) != "":
		return strings.EqualFold(strings.TrimSpace(author.EmailSender), strings.TrimSpace(viewer.Email))
	default:
		return own
	}
}

// projectPortalMessage returns the customer-safe message. Every automated
// reply carries the one assistant name; people keep their name and avatar.
func projectPortalMessage(msg *model.SupportMessage, assistant string) PortalMessage {
	public := PortalMessage{ID: msg.ID, Content: model.CustomerChatContent(msg.SenderType, msg.Content), SenderType: msg.SenderType, SenderName: msg.SenderDisplayName, SenderAvatar: msg.SenderAvatarURL, CreatedAt: msg.CreatedAt}
	// A merged inbound email shows only its customer-safe text, never the
	// quoted history another participant's email carried.
	var mergeProjection struct {
		Text *string `json:"merge_public_text"`
	}
	if json.Unmarshal([]byte(msg.Metadata), &mergeProjection) == nil && mergeProjection.Text != nil {
		public.Content = *mergeProjection.Text
	}
	if portalMessageFromAssistant(msg) {
		public.SenderType = "ai"
		public.SenderName = &assistant
		public.SenderAvatar = nil
	}
	if msg.ViaChannel != nil {
		public.ViaChannel = *msg.ViaChannel
	}
	for _, attachment := range msg.Attachments {
		if attachment.URL == "" || attachment.ProcessingStatus != "" || !model.SharedSupportAttachmentVisible(msg, attachment) {
			continue
		}
		public.Attachments = append(public.Attachments, model.WidgetAttachment{ID: attachment.ID, FileName: attachment.FileName, FileType: attachment.FileType, FileSize: attachment.FileSize, URL: attachment.URL})
	}
	return public
}

// portalSenderAvatars loads the current avatars of the teammates in a thread.
// A failed lookup leaves the stored avatar URLs and initials in place.
func (s *CustomerPortalService) portalSenderAvatars(ctx context.Context, workspaceID string, messages []model.SupportMessage) map[string]model.PortalSenderAvatar {
	seen := map[string]bool{}
	var ids []string
	for i := range messages {
		if id := messages[i].SenderUserID; id != nil && messages[i].SenderType == "user" && !seen[*id] {
			seen[*id] = true
			ids = append(ids, *id)
		}
	}
	avatars, err := s.repo.PortalSenderAvatars(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "portal sender avatar lookup failed", "workspace_id", workspaceID, "error", err)
		return nil
	}
	return avatars
}

// applyPortalSenderAvatar shows the teammate's current avatar: their uploaded
// image, else the generated avatar the app draws for them.
func applyPortalSenderAvatar(public *PortalMessage, avatar model.PortalSenderAvatar) {
	if url := strings.TrimSpace(derefString(avatar.URL)); url != "" {
		public.SenderAvatar = &url
		return
	}
	// A removed upload must not linger from the stored message.
	public.SenderAvatar = nil
	if strings.TrimSpace(derefString(avatar.Style)) != "" && strings.TrimSpace(derefString(avatar.Seed)) != "" {
		public.SenderAvatarStyle = &model.PortalSenderAvatar{Style: avatar.Style, Seed: avatar.Seed, BackgroundMode: avatar.BackgroundMode, BackgroundColor: avatar.BackgroundColor}
	}
}

// portalMessageFromAssistant reports automated replies: AI messages, agent
// automation, and older AI senders stored as agent with an ai_agent_id.
func portalMessageFromAssistant(msg *model.SupportMessage) bool {
	if msg.SenderType == "ai" || msg.SenderType == "agent" {
		return true
	}
	if msg.SenderType == "customer" || msg.Metadata == "" {
		return false
	}
	var role struct {
		AIAgentID string `json:"ai_agent_id"`
	}
	return json.Unmarshal([]byte(msg.Metadata), &role) == nil && role.AIAgentID != ""
}

func portalMessageVisible(msg *model.SupportMessage) bool {
	return msg.CustomerChatVisible() && msg.MessageType == "reply" &&
		(msg.SenderType == "customer" || msg.SenderType == "user" || msg.SenderType == "agent" || msg.SenderType == "ai")
}

// portalReplySenderName names a portal reply's author. The requester keeps
// their identity name; a colleague's reply always carries a name, so agents
// never mistake it for the requester's.
func (s *CustomerPortalService) portalReplySenderName(ctx context.Context, access *PortalAccess, own bool) *string {
	if own || strings.TrimSpace(derefString(access.Identity.DisplayName)) != "" {
		return access.Identity.DisplayName
	}
	if access.Session.CRMContactID != nil {
		name, err := s.repo.ContactDisplayName(ctx, access.Workspace.ID, *access.Session.CRMContactID)
		if err != nil {
			slog.WarnContext(ctx, "portal reply sender lookup failed", "workspace_id", access.Workspace.ID, "error", err)
		} else if name != "" {
			return &name
		}
	}
	email := access.Identity.Email
	return &email
}

// Reply appends a customer reply (text, files, or both), reopening a
// resolved request, and returns the refreshed request.
func (s *CustomerPortalService) Reply(ctx context.Context, access *PortalAccess, reference, content string, attachmentIDs []string) (*PortalRequestDetail, error) {
	// As in chat, a reply may be text, files, or both.
	if strings.TrimSpace(content) == "" && len(attachmentIDs) == 0 {
		return nil, ErrPortalReplyInvalid
	}
	request, err := s.findRequest(ctx, access, reference)
	if err != nil {
		return nil, err
	}
	if request == nil {
		return nil, ErrPortalRequestNotFound
	}
	conv := request.Conversation
	if conv.AnonymizedAt != nil {
		return nil, ErrPortalReplyUnavailable
	}
	if err := s.validateAttachments(ctx, &access.Workspace, attachmentIDs, access.Session.ID, conv.ID); err != nil {
		return nil, err
	}
	replyCtx := context.WithValue(ctx, portalReplySourceKey{}, true)
	replyCtx = context.WithValue(replyCtx, portalReplyAuditKey{}, portalReplyAudit{IdentityID: access.Identity.ID, SessionID: access.Session.ID})
	if portalAIQueueAllowed(access.Workspace.Settings, conv.AssignedUserID) && !supportConversationHumanOwned(conv) && conv.CustomerRequestedHumanAt == nil {
		replyCtx = context.WithValue(replyCtx, portalReplyAIKey{}, access.Workspace.Settings.PortalAIMode)
	}
	if _, err := s.inbox.CreateConversationMessage(replyCtx, access.Workspace.ID, conv.ID, model.CreateMessageRequest{
		Content: content, MessageType: "reply", AttachmentIDs: attachmentIDs,
	}, "customer", nil, nil, s.portalReplySenderName(ctx, access, request.Own)); err != nil {
		return nil, err
	}
	return s.RequestDetail(ctx, access, reference)
}

// RateRequest records the customer's rating of a resolved request and
// returns the refreshed request.
func (s *CustomerPortalService) RateRequest(ctx context.Context, access *PortalAccess, reference string, rating int, comment string) (*PortalRequestDetail, error) {
	request, err := s.findRequest(ctx, access, reference)
	if err != nil {
		return nil, err
	}
	if request == nil {
		return nil, ErrPortalRequestNotFound
	}
	// Colleagues may follow and reply, but the rating is the requester's.
	if !request.Own {
		return nil, ErrSupportCSATUnavailable
	}
	conv := request.Conversation
	if _, err := s.inbox.SubmitConversationCSAT(ctx, model.SupportCSATSubmission{
		WorkspaceID: access.Workspace.ID, ConversationID: conv.ID,
		Channel: model.SupportCSATChannelPortal, Rating: rating, Comment: comment,
	}, access.Workspace.Settings); err != nil {
		return nil, err
	}
	return s.RequestDetail(ctx, access, reference)
}

// UploadAttachment starts an upload for a new request (empty reference) or
// for a reply on one of the identity's requests.
func (s *CustomerPortalService) UploadAttachment(ctx context.Context, access *PortalAccess, reference string, req model.CreateSupportAttachmentRequest) (*model.SupportAttachmentResponse, error) {
	conversationID, err := s.attachmentTarget(ctx, access, reference)
	if err != nil {
		return nil, err
	}
	return s.inbox.attachmentService.Create(ctx, req, access.Workspace.ID, conversationID, "customer", nil, &access.Session.ID)
}

// ConfirmAttachment confirms an upload made by the same session and target.
func (s *CustomerPortalService) ConfirmAttachment(ctx context.Context, access *PortalAccess, reference, attachmentID string) error {
	conversationID, err := s.attachmentTarget(ctx, access, reference)
	if err != nil {
		return err
	}
	if !s.inbox.attachmentService.PortalAttachmentOwned(ctx, attachmentID, access.Workspace.ID, access.Session.ID, conversationID) {
		return ErrPortalAttachmentsInvalid
	}
	return s.inbox.attachmentService.ConfirmUpload(ctx, attachmentID, "customer", nil, &access.Session.ID)
}

// attachmentTarget checks upload availability and returns the target
// conversation, or "" for a new request, which requires portal intake.
func (s *CustomerPortalService) attachmentTarget(ctx context.Context, access *PortalAccess, reference string) (string, error) {
	if !s.uploadsEnabled(&access.Workspace) {
		return "", ErrPortalAttachmentsUnavailable
	}
	if reference == "" {
		if !access.Workspace.Settings.PortalIntakeEnabled {
			return "", ErrPortalIntakeDisabled
		}
		return "", nil
	}
	request, err := s.findRequest(ctx, access, reference)
	if err != nil {
		return "", err
	}
	if request == nil || request.Conversation.AnonymizedAt != nil {
		return "", ErrPortalRequestNotFound
	}
	return request.Conversation.ID, nil
}

func (s *CustomerPortalService) anonymousIntakeSession(ctx context.Context, ws *PortalWorkspace, secret string) (*model.PortalIntakeSession, error) {
	if !s.anonymousIntakeEnabled(ws) {
		return nil, ErrPortalAnonymousIntakeDisabled
	}
	if !validPortalSecret(secret) {
		return nil, ErrPortalAuthInvalid
	}
	session, err := s.repo.FindIntakeSession(ctx, ws.ID, portalHash(secret), time.Now())
	if err != nil {
		return nil, ErrPortalAuthInvalid
	}
	return session, nil
}

// anonymousIntakeEnabled requires the settings and working email: an
// unverified submitter hears back only by email, through a confirmation or
// receipt and then agent replies.
func (s *CustomerPortalService) anonymousIntakeEnabled(ws *PortalWorkspace) bool {
	return ws.Settings.PortalIntakeEnabled && ws.Settings.PortalAnonymousIntakeEnabled && s.inbox.PortalIntakeEmailAvailable()
}

func (s *CustomerPortalService) uploadsEnabled(ws *PortalWorkspace) bool {
	return ws.Settings.FileUploadsEnabled && s.inbox.attachmentService != nil
}

func (s *CustomerPortalService) validateAttachments(ctx context.Context, ws *PortalWorkspace, ids []string, sessionID, conversationID string) error {
	if len(ids) == 0 {
		return nil
	}
	if !s.uploadsEnabled(ws) {
		return ErrPortalAttachmentsUnavailable
	}
	if len(ids) > PortalMaxAttachmentsPerMessage {
		return ErrPortalTooManyAttachments
	}
	if err := s.inbox.attachmentService.ValidatePortalAttachments(ctx, ids, ws.ID, sessionID, conversationID); err != nil {
		return ErrPortalAttachmentsInvalid
	}
	return nil
}

func validPortalRequest(subject, description string) (string, string, error) {
	subject, description = strings.TrimSpace(subject), strings.TrimSpace(description)
	if subject == "" || description == "" || len([]rune(subject)) > 200 {
		return "", "", ErrPortalRequestInvalid
	}
	return subject, description, nil
}

// routeNewRequest applies portal mailbox routing, ownership, and CRM matching.
func (s *CustomerPortalService) routeNewRequest(ctx context.Context, workspaceID, email string, name *string, requestType *model.SupportRequestType) (repository.PortalRequestDraft, error) {
	draft := repository.PortalRequestDraft{WorkspaceID: workspaceID, Email: email, DisplayName: name}
	// A request type's inbox takes the request there, before the default.
	// An inbox turned off since falls back to usual routing.
	var explicitMailboxID *string
	if requestType != nil && requestType.MailboxID != nil && s.inbox.mailboxRepo != nil {
		mailbox, err := s.inbox.mailboxRepo.GetByID(ctx, workspaceID, *requestType.MailboxID)
		if err != nil {
			return draft, err
		}
		if mailbox != nil && mailbox.Active {
			explicitMailboxID = requestType.MailboxID
		}
	}
	mailboxID, mailbox, err := s.inbox.maybeApplyMailboxRoutingForChannel(ctx, workspaceID, explicitMailboxID, true, "portal")
	if err != nil {
		return draft, err
	}
	ownerID, flowState, err := s.inbox.determineMailboxOwner(ctx, workspaceID, mailbox, nil)
	if err != nil {
		return draft, err
	}
	draft.MailboxID, draft.OwnerID, draft.FlowState = mailboxID, ownerID, &flowState
	return draft, nil
}

// applyPortalRequestType records the request type, its default priority and
// the submitted field values on a new request.
func applyPortalRequestType(draft *repository.PortalRequestDraft, requestType *model.SupportRequestType, fields map[string]any) {
	if requestType == nil {
		return
	}
	draft.RequestTypeID, draft.CustomFields = &requestType.ID, fields
	if requestType.DefaultPriority != nil {
		draft.Priority = *requestType.DefaultPriority
	}
}

func (s *CustomerPortalService) publishNewRequest(ctx context.Context, conversation *model.SupportConversation) {
	if s.inbox.wsPublisher != nil {
		s.inbox.wsPublisher.Publish(websocket.Event{Action: "created", Entity: "support_conversation", EntityID: conversation.ID, WorkspaceID: conversation.WorkspaceID})
	}
	if s.inbox.triageService != nil {
		if err := s.inbox.triageService.HydrateConversation(ctx, conversation); err != nil {
			slog.ErrorContext(ctx, "hydrate portal conversation triage", "error", err, "workspace_id", conversation.WorkspaceID, "conversation_id", conversation.ID)
		}
	}
}
