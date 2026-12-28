package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// SupportMessageRepository handles DB operations for support messages.
type SupportMessageRepository struct {
	db *gorm.DB
}

// NewSupportMessageRepository creates a new SupportMessageRepository.
func NewSupportMessageRepository(db *gorm.DB) *SupportMessageRepository {
	return &SupportMessageRepository{db: db}
}

// ListByConversation returns messages for a conversation.
func (r *SupportMessageRepository) ListByConversation(ctx context.Context, workspaceID, conversationID string, includeInternal bool) ([]model.SupportMessage, error) {
	query := r.db.WithContext(ctx).Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID)
	if !includeInternal {
		query = query.Where("is_internal = false")
	}
	var messages []model.SupportMessage
	if err := query.Order("created_at ASC, id ASC").Find(&messages).Error; err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	return messages, nil
}

// ListConversationPageFromNewest returns a bounded page counted backward from
// the newest message, while preserving chronological order within the page.
func (r *SupportMessageRepository) ListConversationPageFromNewest(ctx context.Context, workspaceID, conversationID string, includeInternal bool, limit, offset int) ([]model.SupportMessage, int64, error) {
	query := r.db.WithContext(ctx).Model(&model.SupportMessage{}).
		Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID)
	if !includeInternal {
		query = query.Where("is_internal = false")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count messages: %w", err)
	}
	var messages []model.SupportMessage
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&messages).Error; err != nil {
		return nil, 0, fmt.Errorf("list newest messages: %w", err)
	}
	for left, right := 0, len(messages)-1; left < right; left, right = left+1, right-1 {
		messages[left], messages[right] = messages[right], messages[left]
	}
	return messages, total, nil
}

// ListConversationPageBefore returns one chronological page before a stable
// newest-first cursor. It fetches one extra row to determine whether older
// history remains without running a separate count query.
func (r *SupportMessageRepository) ListConversationPageBefore(
	ctx context.Context,
	workspaceID, conversationID string,
	includeInternal bool,
	limit int,
	beforeCreatedAt *time.Time,
	beforeID string,
) ([]model.SupportMessage, bool, error) {
	query := r.db.WithContext(ctx).
		Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID)
	if !includeInternal {
		query = query.Where("is_internal = false")
	}
	if beforeCreatedAt != nil {
		query = query.Where(
			"created_at < ? OR (created_at = ? AND id < ?)",
			*beforeCreatedAt,
			*beforeCreatedAt,
			beforeID,
		)
	}

	messages := make([]model.SupportMessage, 0, limit+1)
	if err := query.Order("created_at DESC, id DESC").Limit(limit + 1).Find(&messages).Error; err != nil {
		return nil, false, fmt.Errorf("list message page: %w", err)
	}
	hasMore := len(messages) > limit
	if hasMore {
		messages = messages[:limit]
	}
	for left, right := 0, len(messages)-1; left < right; left, right = left+1, right-1 {
		messages[left], messages[right] = messages[right], messages[left]
	}
	return messages, hasMore, nil
}

// Create creates a new message.
//
// Invariant: every row with MessageType == "system" MUST carry a recognized
// SystemEventType. Rendering logic on both the widget and admin surfaces
// dispatches on SystemEventType rather than keyword-matching the content, so
// a missing value would silently render via the legacy fallback path.
// Enforcing here means new emitters can't forget the event type.
func (r *SupportMessageRepository) Create(ctx context.Context, message *model.SupportMessage) error {
	if message != nil && message.TranslationID != "" {
		return r.createTranslatedMessage(ctx, message)
	}
	return r.create(ctx, message)
}

func (r *SupportMessageRepository) create(ctx context.Context, message *model.SupportMessage) error {
	if message == nil {
		return gorm.ErrInvalidData
	}
	if source := model.ActionSourceMetadata(ctx); source != nil && (message.MessageType == "system" || message.SenderType == "user") {
		metadata := map[string]any{}
		if message.Metadata != "" {
			if err := json.Unmarshal([]byte(message.Metadata), &metadata); err != nil {
				return err
			}
		}
		if metadata == nil {
			metadata = map[string]any{}
		}
		maps.Copy(metadata, source)
		data, err := json.Marshal(metadata)
		if err != nil {
			return err
		}
		message.Metadata = string(data)
	}
	if message.PendingGuard != nil {
		return r.createPendingMessage(ctx, message)
	}

	if message.MessageType == "system" {
		if message.SystemEventType == nil || !model.IsValidSupportSystemEventType(*message.SystemEventType) {
			return fmt.Errorf("create message: system message requires a valid system_event_type")
		}
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		grants, err := routeSupportMessage(ctx, tx, message)
		if err != nil {
			return err
		}
		if message.CreatedAt.IsZero() {
			message.CreatedAt = time.Now().UTC().Truncate(time.Microsecond)
		}
		if err := r.WithTx(tx).createTeammateJoined(ctx, message); err != nil {
			return err
		}
		if err := tx.Create(message).Error; err != nil {
			return fmt.Errorf("create message: %w", err)
		}
		if err := recordSupportMergeMessage(tx, grants); err != nil {
			return err
		}
		if message.SenderType == "customer" && message.ScreeningDecision().Action == model.ScreeningReview {
			if err := interruptScreenedTurn(tx, message); err != nil {
				return err
			}
		}
		if message.ConversationID != "" && !model.IsSupportEmailNotice(message) {
			return tx.Model(&model.SupportConversation{}).Where("id = ? AND workspace_id = ?", message.ConversationID, message.WorkspaceID).Update("updated_at", time.Now()).Error
		}
		return nil
	})
}

// GetByID returns a support message by ID.
func (r *SupportMessageRepository) GetByID(ctx context.Context, id string) (*model.SupportMessage, error) {
	var message model.SupportMessage
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&message).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get message: %w", err)
	}
	rows := []model.SupportMessage{message}
	if err := r.HydrateMergeMessageGrants(ctx, rows); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// GetByIDs returns support messages by ID ordered by created_at.
func (r *SupportMessageRepository) GetByIDs(ctx context.Context, ids []string) ([]model.SupportMessage, error) {
	if len(ids) == 0 {
		return []model.SupportMessage{}, nil
	}
	var messages []model.SupportMessage
	if err := r.db.WithContext(ctx).
		Where("id IN ?", ids).
		Order("created_at ASC, id ASC").
		Find(&messages).Error; err != nil {
		return nil, fmt.Errorf("get messages by ids: %w", err)
	}
	if err := r.HydrateMergeMessageGrants(ctx, messages); err != nil {
		return nil, err
	}
	return messages, nil
}

// FillNote replaces a note's content and metadata in place, for cards that
// are posted while work runs and filled when it finishes. It reports whether
// the note exists.
func (r *SupportMessageRepository) FillNote(ctx context.Context, workspaceID, conversationID, id, content, metadata string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.SupportMessage{}).
		Where("id = ? AND workspace_id = ? AND conversation_id = ? AND message_type = ? AND is_internal = ?", id, workspaceID, conversationID, "note", true).
		Updates(map[string]any{"content": content, "metadata": metadata, "updated_at": time.Now()})
	if result.Error != nil {
		return false, fmt.Errorf("fill note: %w", result.Error)
	}
	return result.RowsAffected > 0, nil
}

// UpdateMetadata updates only the persisted metadata for a support message.
// Link previews are enriched after message creation so a slow external page
// cannot delay the reply acknowledgement.
func (r *SupportMessageRepository) UpdateMetadata(ctx context.Context, id, metadata string) error {
	return r.updateEnrichedMetadata(ctx, id, metadata)
}

// ListEmailFallbackReconciliationCandidates returns recent outbound replies
// that still need offline email fallback processing. The service layer performs
// the final per-workspace delay, duplicate-log, and presence checks before
// sending.
func (r *SupportMessageRepository) ListEmailFallbackReconciliationCandidates(ctx context.Context, after, before time.Time, limit int) ([]model.SupportMessage, error) {
	if limit < 1 || limit > 1000 {
		limit = 25
	}
	explicitEmail := supportDeliveryModeSQL(r.db, "support_messages") + " IN ('email_only','chat_and_email')"
	var messages []model.SupportMessage
	if err := r.db.WithContext(ctx).
		Model(&model.SupportMessage{}).
		Joins("JOIN support_conversations sc ON sc.id = support_messages.conversation_id AND sc.workspace_id = support_messages.workspace_id").
		Where("support_messages.email_notified_at IS NULL").
		Where(supportDeliveryModeSQL(r.db, "support_messages")+" <> ?", model.SupportDeliveryChatOnly).
		Where(supportMetadataStringSQL(r.db, "support_messages", "email_delivery_status")+" <> ?", "blocked").
		Where("support_messages.is_internal = ?", false).
		Where("COALESCE(NULLIF(support_messages.message_type, ''), 'reply') = ?", "reply").
		Where("support_messages.sender_type <> ?", "customer").
		// Sample conversations use fictional customers; never email them.
		Where(NotSampleDataSQL("sc.id")).
		Where("support_messages.created_at <= ?", before).
		Where("(support_messages.created_at >= ? OR ("+explicitEmail+"))", after).
		Where("(support_messages.cancellable_until IS NULL OR support_messages.cancellable_until <= ?)", before).
		Where("((sc.customer_email IS NOT NULL AND TRIM(sc.customer_email) <> '') OR ("+explicitEmail+"))").
		Where("(sc.email_unsubscribed = ? OR ("+explicitEmail+"))", false).
		Where("(LOWER(sc.status) NOT IN ? OR ("+explicitEmail+"))", []string{"closed", "resolved", "spam"}).
		Where("(sc.contact_last_seen_at IS NULL OR support_messages.created_at > sc.contact_last_seen_at OR (" + explicitEmail + "))").
		Order("support_messages.created_at ASC").
		Limit(limit).
		Find(&messages).Error; err != nil {
		return nil, fmt.Errorf("list email fallback reconciliation candidates: %w", err)
	}
	return messages, nil
}

// UpdateEmailNotifiedAt stamps email_notified_at for the provided message IDs.
func (r *SupportMessageRepository) UpdateEmailNotifiedAt(ctx context.Context, ids []string, notifiedAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).
		Model(&model.SupportMessage{}).
		Where("id IN ?", ids).
		Update("email_notified_at", notifiedAt).Error; err != nil {
		return fmt.Errorf("update email_notified_at: %w", err)
	}
	return nil
}

// UpdateEmailReadAt stamps email_read_at for the provided message IDs.
func (r *SupportMessageRepository) UpdateEmailReadAt(ctx context.Context, ids []string, readAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).
		Model(&model.SupportMessage{}).
		Where("id IN ?", ids).
		Update("email_read_at", readAt).Error; err != nil {
		return fmt.Errorf("update email_read_at: %w", err)
	}
	return nil
}

// DB returns the underlying *gorm.DB for transaction support.
func (r *SupportMessageRepository) DB() *gorm.DB {
	return r.db
}

// WithTx returns a new SupportMessageRepository using the given transaction.
func (r *SupportMessageRepository) WithTx(tx *gorm.DB) *SupportMessageRepository {
	return &SupportMessageRepository{db: tx}
}

// ownedReplyClause matches outbound, non-internal, non-system messages
// authored by the given human user. It is the canonical eligibility
// predicate for the message-actions feature: only the original author can
// undo or remove their own reply, and only "real" replies (not csat
// surveys, not system events, not internal notes) are mutable.
const ownedReplyClause = `
	sender_type    = 'user'
AND sender_user_id = ?
AND message_type   = 'reply'
AND is_internal    = false`

// GetMessageForActor returns the message if it exists, is not soft-deleted,
// and was authored by the given user as an outbound reply (not internal,
// not a system event). Returns (nil, nil) when there is no match.
func (r *SupportMessageRepository) GetMessageForActor(ctx context.Context, id, userID string) (*model.SupportMessage, error) {
	var msg model.SupportMessage
	err := r.db.WithContext(ctx).
		Where("id = ? AND "+ownedReplyClause, id, userID).
		First(&msg).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get message for actor: %w", err)
	}
	return &msg, nil
}

// SoftDeleteMessage marks a message deleted iff the actor authored it.
// A no-op (no error) when nothing matches — the service layer is expected
// to call GetMessageForActor first if it needs to distinguish "not yours"
// from "already gone".
func (r *SupportMessageRepository) SoftDeleteMessage(ctx context.Context, id, userID string) error {
	res := r.db.WithContext(ctx).Model(&model.SupportMessage{}).
		Where("id = ? AND "+ownedReplyClause, id, userID).
		Update("deleted_at", time.Now())
	if res.Error != nil {
		return fmt.Errorf("soft delete message: %w", res.Error)
	}
	return nil
}

// SetCancellableUntil writes the email-fallback cancel-window expiry on a
// message. Called by EmailFallbackService.OnAgentReply right after the
// message is enqueued so the UI countdown matches the actual fire time.
func (r *SupportMessageRepository) SetCancellableUntil(ctx context.Context, id string, t time.Time) error {
	if err := r.db.WithContext(ctx).Model(&model.SupportMessage{}).
		Where("id = ?", id).
		Update("cancellable_until", t).Error; err != nil {
		return fmt.Errorf("set cancellable_until: %w", err)
	}
	return nil
}

// SupportInboxInstallationRepository handles widget installations.
type SupportInboxInstallationRepository struct {
	db *gorm.DB
}

// NewSupportInboxInstallationRepository creates a new SupportInboxInstallationRepository.
func NewSupportInboxInstallationRepository(db *gorm.DB) *SupportInboxInstallationRepository {
	return &SupportInboxInstallationRepository{db: db}
}

// GetByWorkspace returns the widget installation for a workspace.
func (r *SupportInboxInstallationRepository) GetByWorkspace(ctx context.Context, workspaceID string) (*model.SupportWidgetInstallation, error) {
	var inst model.SupportWidgetInstallation
	if err := r.db.WithContext(ctx).Where("workspace_id = ?", workspaceID).First(&inst).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get widget installation: %w", err)
	}
	return &inst, nil
}

// GetByWidgetKey returns the installation by public widget key.
func (r *SupportInboxInstallationRepository) GetByWidgetKey(ctx context.Context, widgetKey string) (*model.SupportWidgetInstallation, error) {
	var inst model.SupportWidgetInstallation
	if err := r.db.WithContext(ctx).Where("widget_key = ? AND active = true", widgetKey).First(&inst).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get widget by key: %w", err)
	}
	return &inst, nil
}

// GetByID returns the installation by its UUID.
func (r *SupportInboxInstallationRepository) GetByID(ctx context.Context, id string) (*model.SupportWidgetInstallation, error) {
	var inst model.SupportWidgetInstallation
	if err := r.db.WithContext(ctx).Where("id = ? AND active = true", id).First(&inst).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get widget by id: %w", err)
	}
	return &inst, nil
}

// Create creates a new installation.
func (r *SupportInboxInstallationRepository) Create(ctx context.Context, inst *model.SupportWidgetInstallation) error {
	if err := r.db.WithContext(ctx).Create(inst).Error; err != nil {
		return fmt.Errorf("create widget installation: %w", err)
	}
	return nil
}

// Update saves an installation.
func (r *SupportInboxInstallationRepository) Update(ctx context.Context, inst *model.SupportWidgetInstallation) error {
	if err := r.db.WithContext(ctx).Save(inst).Error; err != nil {
		return fmt.Errorf("update widget installation: %w", err)
	}
	return nil
}

var ErrInstallationSettingsChanged = errors.New("widget settings changed during save")

// UpdateSettings commits a patch only if it was merged with the current settings.
// Other installation fields, including widget credentials, have separate writers.
func (r *SupportInboxInstallationRepository) UpdateSettings(ctx context.Context, inst *model.SupportWidgetInstallation, previous model.SupportWidgetInstallation) error {
	columns := []string{"Settings", "UpdatedAt"}
	if !slices.Equal(inst.AllowedOrigins, previous.AllowedOrigins) {
		columns = append(columns, "AllowedOrigins")
	}
	if inst.IdentityVerificationMode != previous.IdentityVerificationMode {
		columns = append(columns, "IdentityVerificationMode")
	}
	result := r.db.WithContext(ctx).Where("settings = ?", previous.Settings).Select(columns).Updates(inst)
	if result.Error != nil {
		return fmt.Errorf("update widget settings: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrInstallationSettingsChanged
	}
	return nil
}

// SetAllowedOriginsIfEmpty saves origins only while the installation still has
// an empty allowlist, so it never replaces a policy saved concurrently. It
// reports whether the origins were saved.
func (r *SupportInboxInstallationRepository) SetAllowedOriginsIfEmpty(ctx context.Context, id string, origins []string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.SupportWidgetInstallation{}).
		Where("id = ? AND allowed_origins = '{}'", id).
		Updates(map[string]interface{}{
			"allowed_origins": model.DocsStringArray(origins),
			"updated_at":      time.Now(),
		})
	if result.Error != nil {
		return false, fmt.Errorf("set widget allowed origins: %w", result.Error)
	}
	return result.RowsAffected > 0, nil
}

// ListAllActive returns all active widget installations across all workspaces.
func (r *SupportInboxInstallationRepository) ListAllActive(ctx context.Context) ([]model.SupportWidgetInstallation, error) {
	var installations []model.SupportWidgetInstallation
	if err := r.db.WithContext(ctx).Where("active = true").Find(&installations).Error; err != nil {
		return nil, fmt.Errorf("list active installations: %w", err)
	}
	return installations, nil
}

// RegenerateKeys updates just the widget_key and secret_key columns.
func (r *SupportInboxInstallationRepository) RegenerateKeys(ctx context.Context, id, widgetKey, secretKey, actorUserID string) error {
	return r.rotateKeys(ctx, id, &widgetKey, secretKey, actorUserID)
}

// RotateSecret rotates only the server/signing secret and retains its read alias.
func (r *SupportInboxInstallationRepository) RotateSecret(ctx context.Context, id, secretKey, actorUserID string) error {
	return r.rotateKeys(ctx, id, nil, secretKey, actorUserID)
}

// RecordSecretReveal audits an administrator viewing the signing secret.
func (r *SupportInboxInstallationRepository) RecordSecretReveal(ctx context.Context, inst *model.SupportWidgetInstallation, actorUserID string) error {
	audit := model.SupportCredentialRotationAudit{
		WorkspaceID:    inst.WorkspaceID,
		InstallationID: inst.ID,
		ActorUserID:    actorUserID,
		RotationKind:   model.CredentialAuditSigningSecretRevealed,
	}
	if err := r.db.WithContext(ctx).Create(&audit).Error; err != nil {
		return fmt.Errorf("audit widget secret reveal: %w", err)
	}
	return nil
}

func (r *SupportInboxInstallationRepository) rotateKeys(
	ctx context.Context,
	id string,
	widgetKey *string,
	secretKey, actorUserID string,
) error {
	if err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var installation model.SupportWidgetInstallation
		if err := tx.Where("id = ?", id).First(&installation).Error; err != nil {
			return fmt.Errorf("get widget installation for rotation: %w", err)
		}

		now := time.Now().UTC()
		aliases := []model.WorkspaceEventProjectAlias{{
			WorkspaceID: installation.WorkspaceID,
			ProjectID:   installation.SecretKey,
			Source:      "retired_server_secret",
			ValidFrom:   &installation.CreatedAt,
			ValidTo:     &now,
		}}
		updates := map[string]interface{}{"secret_key": secretKey}
		if widgetKey != nil {
			aliases = append(aliases, model.WorkspaceEventProjectAlias{
				WorkspaceID: installation.WorkspaceID,
				ProjectID:   installation.WidgetKey,
				Source:      "retired_widget_key",
				ValidFrom:   &installation.CreatedAt,
				ValidTo:     &now,
			})
			updates["widget_key"] = *widgetKey
		}
		for i := range aliases {
			if err := tx.Where("project_id = ?", aliases[i].ProjectID).
				FirstOrCreate(&aliases[i]).Error; err != nil {
				return fmt.Errorf("retain event project alias: %w", err)
			}
		}
		if err := tx.Model(&model.SupportWidgetInstallation{}).
			Where("id = ?", id).Updates(updates).Error; err != nil {
			return fmt.Errorf("rotate widget credentials: %w", err)
		}
		if actorUserID != "" {
			audit := model.SupportCredentialRotationAudit{
				WorkspaceID:    installation.WorkspaceID,
				InstallationID: installation.ID,
				ActorUserID:    actorUserID,
				RotationKind:   model.CredentialAuditSigningSecretRotated,
			}
			if err := tx.Create(&audit).Error; err != nil {
				return fmt.Errorf("audit widget secret rotation: %w", err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return nil
}

// SupportInboxSessionRepository handles widget sessions.
type SupportInboxSessionRepository struct {
	db    *gorm.DB
	redis *redis.Client
}

// NewSupportInboxSessionRepository creates a new SupportInboxSessionRepository.
func NewSupportInboxSessionRepository(db *gorm.DB) *SupportInboxSessionRepository {
	return &SupportInboxSessionRepository{db: db}
}

// SetRedisClient attaches an optional Redis/DragonflyDB client for hot-path
// widget session activity tracking with write-behind throttling to PostgreSQL.
func (r *SupportInboxSessionRepository) SetRedisClient(client *redis.Client) {
	r.redis = client
}

// GetByToken returns a session by token.
func (r *SupportInboxSessionRepository) GetByToken(ctx context.Context, token string) (*model.SupportWidgetSession, error) {
	var session model.SupportWidgetSession
	if err := r.db.WithContext(ctx).Where("session_token = ?", token).First(&session).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get widget session: %w", err)
	}
	return &session, nil
}

// Create creates a new session.
func (r *SupportInboxSessionRepository) Create(ctx context.Context, session *model.SupportWidgetSession) error {
	if session.LastActiveAt == nil {
		now := time.Now().UTC()
		session.LastActiveAt = &now
	}
	values := map[string]interface{}{
		"workspace_id":    session.WorkspaceID,
		"conversation_id": session.ConversationID,
		"session_token":   session.SessionToken,
		"anonymous_id":    session.AnonymousID,
		"is_anonymous":    session.IsAnonymous,
		"customer_name":   session.CustomerName,
		"customer_email":  session.CustomerEmail,
		"customer_phone":  session.CustomerPhone,
		"user_agent":      session.UserAgent,
		"last_page_url":   session.LastPageURL,
		"timezone":        session.Timezone,
		"locale":          session.Locale,
		"ip_address":      session.IPAddress,
		"country_code":    session.CountryCode,
		"country_name":    session.CountryName,
		"region_name":     session.RegionName,
		"city_name":       session.CityName,
		"crm_company_id":  session.CRMCompanyID,
		"last_active_at":  session.LastActiveAt,
		"revoked_at":      session.RevokedAt,
		"expires_at":      session.ExpiresAt,
	}
	if session.ID != "" {
		values["id"] = session.ID
	}
	if !session.CreatedAt.IsZero() {
		values["created_at"] = session.CreatedAt
	}

	if err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.SupportWidgetSession{}).Create(values).Error; err != nil {
			return fmt.Errorf("create widget session: %w", err)
		}
		return projectWidgetSessionCountry(tx, session.WorkspaceID, session.ConversationID, session.AnonymousID)
	}); err != nil {
		return err
	}

	created, err := r.GetByToken(ctx, session.SessionToken)
	if err != nil {
		return err
	}
	if created == nil {
		return fmt.Errorf("create widget session: session not found after insert")
	}
	*session = *created
	return nil
}

// Update saves a session.
func (r *SupportInboxSessionRepository) Update(ctx context.Context, session *model.SupportWidgetSession) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(session).Error; err != nil {
			return fmt.Errorf("update widget session: %w", err)
		}
		return projectWidgetSessionCountry(tx, session.WorkspaceID, session.ConversationID, session.AnonymousID)
	})
}

func projectWidgetSessionCountry(tx *gorm.DB, workspaceID string, conversationID *string, anonymousID string) error {
	query := tx.Model(&model.SupportConversation{}).Where("workspace_id = ?", workspaceID)
	if conversationID != nil && strings.TrimSpace(*conversationID) != "" {
		query = query.Where("id = ?", strings.TrimSpace(*conversationID))
	} else if strings.TrimSpace(anonymousID) != "" {
		query = query.Where("anonymous_id = ?", strings.TrimSpace(anonymousID))
	} else {
		return nil
	}
	result := query.Updates(map[string]any{
		"visitor_country_code": gorm.Expr(`(
			SELECT country_code FROM support_widget_sessions
			WHERE workspace_id = ? AND (conversation_id = support_conversations.id OR anonymous_id = support_conversations.anonymous_id)
			ORDER BY created_at DESC LIMIT 1
		)`, workspaceID),
		"visitor_country_name": gorm.Expr(`(
			SELECT country_name FROM support_widget_sessions
			WHERE workspace_id = ? AND (conversation_id = support_conversations.id OR anonymous_id = support_conversations.anonymous_id)
			ORDER BY created_at DESC LIMIT 1
		)`, workspaceID),
	})
	if result.Error != nil {
		return fmt.Errorf("project widget session country: %w", result.Error)
	}
	return nil
}

// UpdatePageURL updates the page URL and marks visitor activity.
func (r *SupportInboxSessionRepository) UpdatePageURL(ctx context.Context, sessionToken, url string) error {
	result := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("session_token = ? AND revoked_at IS NULL", sessionToken).
		Updates(map[string]any{
			"last_page_url":  url,
			"last_active_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return fmt.Errorf("update session page url: %w", result.Error)
	}
	return nil
}

// widgetActivityTouchMinInterval throttles SQL heartbeat writes to support_widget_sessions.last_active_at
// when no Redis/DragonflyDB client is configured.
const (
	widgetActivityTouchMinInterval     = 60 * time.Second
	widgetActivityCacheTTL             = 24 * time.Hour
	widgetActivityRedisPGFlushInterval = 5 * time.Minute
)

func widgetSessionActiveKey(sessionToken string) string {
	return "helpin:widget:session_active:" + sessionToken
}

func widgetSessionPGFlushKey(sessionToken string) string {
	return "helpin:widget:session_pg_flush:" + sessionToken
}

func widgetAnonActiveKey(workspaceID, anonymousID string) string {
	return "helpin:widget:anon_active:" + workspaceID + ":" + anonymousID
}

func widgetAnonPGFlushKey(workspaceID, anonymousID string) string {
	return "helpin:widget:anon_pg_flush:" + workspaceID + ":" + anonymousID
}

// TouchActivityByToken records that a widget visitor was active.
func (r *SupportInboxSessionRepository) TouchActivityByToken(ctx context.Context, sessionToken string) error {
	return r.TouchActivityForSession(ctx, sessionToken, "", "")
}

// TouchActivityForSession records widget visitor activity in DragonflyDB/Redis
// (sub-millisecond hot path) and flushes last_active_at to PostgreSQL at most
// once per widgetActivityRedisPGFlushInterval per session.
func (r *SupportInboxSessionRepository) TouchActivityForSession(ctx context.Context, sessionToken, workspaceID, anonymousID string) error {
	now := time.Now().UTC()
	if r.redis != nil && sessionToken != "" {
		ts := strconv.FormatInt(now.UnixMilli(), 10)
		pipe := r.redis.Pipeline()
		pipe.Set(ctx, widgetSessionActiveKey(sessionToken), ts, widgetActivityCacheTTL)
		if workspaceID != "" && strings.TrimSpace(anonymousID) != "" {
			pipe.Set(ctx, widgetAnonActiveKey(workspaceID, anonymousID), ts, widgetActivityCacheTTL)
		}
		flushCmd := pipe.SetNX(ctx, widgetSessionPGFlushKey(sessionToken), "1", widgetActivityRedisPGFlushInterval)
		if _, err := pipe.Exec(ctx); err == nil {
			if flushed, fErr := flushCmd.Result(); fErr == nil && !flushed {
				return nil
			}
		}
	}
	cutoff := now.Add(-widgetActivityTouchMinInterval)
	result := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("session_token = ? AND revoked_at IS NULL AND (last_active_at IS NULL OR last_active_at < ?)", sessionToken, cutoff).
		Update("last_active_at", now)
	if result.Error != nil {
		return fmt.Errorf("touch session activity: %w", result.Error)
	}
	return nil
}

// ExtendExpiryByToken advances the expiry for an active, non-revoked widget session.
func (r *SupportInboxSessionRepository) ExtendExpiryByToken(ctx context.Context, sessionToken string, expiresAt time.Time) error {
	result := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("session_token = ? AND revoked_at IS NULL AND expires_at < ?", sessionToken, expiresAt).
		Update("expires_at", expiresAt)
	if result.Error != nil {
		return fmt.Errorf("extend session expiry: %w", result.Error)
	}
	return nil
}

// TouchActivityByAnonymousID records activity across the visitor's current anonymous sessions.
func (r *SupportInboxSessionRepository) TouchActivityByAnonymousID(ctx context.Context, workspaceID, anonymousID string) error {
	if strings.TrimSpace(anonymousID) == "" {
		return nil
	}
	now := time.Now().UTC()
	if r.redis != nil && workspaceID != "" {
		ts := strconv.FormatInt(now.UnixMilli(), 10)
		pipe := r.redis.Pipeline()
		pipe.Set(ctx, widgetAnonActiveKey(workspaceID, anonymousID), ts, widgetActivityCacheTTL)
		flushCmd := pipe.SetNX(ctx, widgetAnonPGFlushKey(workspaceID, anonymousID), "1", widgetActivityRedisPGFlushInterval)
		if _, err := pipe.Exec(ctx); err == nil {
			if flushed, fErr := flushCmd.Result(); fErr == nil && !flushed {
				return nil
			}
		}
	}
	cutoff := now.Add(-widgetActivityTouchMinInterval)
	result := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("workspace_id = ? AND anonymous_id = ? AND revoked_at IS NULL AND (last_active_at IS NULL OR last_active_at < ?)", workspaceID, anonymousID, cutoff).
		Update("last_active_at", now)
	if result.Error != nil {
		return fmt.Errorf("touch anonymous session activity: %w", result.Error)
	}
	return nil
}

func scanNullableTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return nil, nil
	}
	raw := strings.TrimSpace(value.String)
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05",
	}
	for _, format := range formats {
		if parsed, err := time.Parse(format, raw); err == nil {
			utc := parsed.UTC()
			return &utc, nil
		}
	}
	return nil, fmt.Errorf("parse timestamp %q", raw)
}

// GetLatestByConversation returns the most recent session for a conversation.
func (r *SupportInboxSessionRepository) GetLatestByConversation(ctx context.Context, workspaceID, conversationID string) (*model.SupportWidgetSession, error) {
	var session model.SupportWidgetSession
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID).
		Order("created_at DESC").
		First(&session).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get latest session by conversation: %w", err)
	}
	return &session, nil
}

// GetLatestByAnonymousID returns the most recent session for an anonymous visitor.
func (r *SupportInboxSessionRepository) GetLatestByAnonymousID(ctx context.Context, workspaceID, anonymousID string) (*model.SupportWidgetSession, error) {
	var session model.SupportWidgetSession
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND anonymous_id = ?", workspaceID, anonymousID).
		Order("created_at DESC").
		First(&session).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get latest session by anonymous_id: %w", err)
	}
	return &session, nil
}

// GetLatestActivityByAnonymousID returns the latest known visitor activity across all sessions for an anonymous_id.
func (r *SupportInboxSessionRepository) GetLatestActivityByAnonymousID(ctx context.Context, workspaceID, anonymousID string) (*time.Time, error) {
	if r.redis != nil && workspaceID != "" && strings.TrimSpace(anonymousID) != "" {
		if rawTS, err := r.redis.Get(ctx, widgetAnonActiveKey(workspaceID, anonymousID)).Result(); err == nil {
			if ms, parseErr := strconv.ParseInt(strings.TrimSpace(rawTS), 10, 64); parseErr == nil && ms > 0 {
				t := time.UnixMilli(ms).UTC()
				return &t, nil
			}
		}
	}
	var raw sql.NullString
	if err := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("workspace_id = ? AND anonymous_id = ? AND last_active_at IS NOT NULL", workspaceID, anonymousID).
		Select("MAX(last_active_at)").
		Scan(&raw).Error; err != nil {
		return nil, fmt.Errorf("get latest activity by anonymous_id: %w", err)
	}
	lastActiveAt, err := scanNullableTime(raw)
	if err != nil {
		return nil, fmt.Errorf("get latest activity by anonymous_id: %w", err)
	}
	return lastActiveAt, nil
}

// GetLatestActivityByContactID returns the latest known widget activity across sessions linked to a CRM contact.
func (r *SupportInboxSessionRepository) GetLatestActivityByContactID(ctx context.Context, workspaceID, contactID string) (*time.Time, error) {
	var raw sql.NullString
	if err := r.db.WithContext(ctx).Raw(`
		SELECT MAX(last_active_at)
		FROM (
			SELECT MAX(sws.last_active_at) AS last_active_at
			FROM support_conversations sc
			JOIN support_widget_sessions sws
			  ON sws.conversation_id = sc.id
			 AND sws.workspace_id = sc.workspace_id
			WHERE sc.workspace_id = ?
			  AND sc.crm_contact_id = ?
			  AND sws.last_active_at IS NOT NULL
			UNION ALL
			SELECT MAX(sws.last_active_at) AS last_active_at
			FROM support_conversations sc
			JOIN support_widget_sessions sws
			  ON sws.workspace_id = sc.workspace_id
			 AND sws.anonymous_id = sc.anonymous_id
			WHERE sc.workspace_id = ?
			  AND sc.crm_contact_id = ?
			  AND sc.anonymous_id IS NOT NULL
			  AND sc.anonymous_id <> ''
			  AND sws.last_active_at IS NOT NULL
		) contact_activity
	`, workspaceID, contactID, workspaceID, contactID).Scan(&raw).Error; err != nil {
		return nil, fmt.Errorf("get latest activity by contact_id: %w", err)
	}
	lastActiveAt, err := scanNullableTime(raw)
	if err != nil {
		return nil, fmt.Errorf("get latest activity by contact_id: %w", err)
	}
	return lastActiveAt, nil
}

// ListGeoBackfillCandidates returns recent sessions that have an IP address but no country metadata yet.
func (r *SupportInboxSessionRepository) ListGeoBackfillCandidates(ctx context.Context, limit int) ([]model.SupportWidgetSession, error) {
	if limit <= 0 {
		limit = 500
	}

	var sessions []model.SupportWidgetSession
	if err := r.db.WithContext(ctx).
		Where("COALESCE(LENGTH(TRIM(ip_address)), 0) > 0").
		Where("COALESCE(LENGTH(TRIM(country_code)), 0) = 0").
		Order("created_at DESC").
		Limit(limit).
		Find(&sessions).Error; err != nil {
		return nil, fmt.Errorf("list geo backfill sessions: %w", err)
	}
	return sessions, nil
}

// UpdateGeoLocation updates the session's stored GeoIP fields.
func (r *SupportInboxSessionRepository) UpdateGeoLocation(ctx context.Context, sessionID string, countryCode, countryName, regionName, cityName *string) error {
	updates := map[string]interface{}{
		"country_code": countryCode,
		"country_name": countryName,
		"region_name":  regionName,
		"city_name":    cityName,
	}
	if err := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("id = ?", sessionID).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("update session geo location: %w", err)
	}
	return nil
}

const inboxRolloutCacheTTL = 30 * time.Second

type inboxRolloutCacheEntry struct {
	v2        bool
	expiresAt time.Time
}

// SupportConversationRepository handles DB operations for support conversations.
type SupportConversationRepository struct {
	db           *gorm.DB
	rolloutMu    sync.RWMutex
	rolloutCache map[string]inboxRolloutCacheEntry
}

// NewSupportConversationRepository creates a new SupportConversationRepository.
func NewSupportConversationRepository(db *gorm.DB) *SupportConversationRepository {
	return &SupportConversationRepository{
		db:           db,
		rolloutCache: make(map[string]inboxRolloutCacheEntry),
	}
}

// isInboxRolloutV2 caches workspace support_inbox_state_rollouts mode in memory
// for 30s so list/count queries do not execute per-row EXISTS subqueries against
// support_inbox_state_rollouts millions of times.
func (r *SupportConversationRepository) isInboxRolloutV2(ctx context.Context, workspaceID string) (bool, error) {
	if r.db == nil || r.db.Dialector.Name() != "postgres" || strings.TrimSpace(workspaceID) == "" {
		return false, nil
	}
	now := time.Now()
	r.rolloutMu.RLock()
	if entry, ok := r.rolloutCache[workspaceID]; ok && now.Before(entry.expiresAt) {
		r.rolloutMu.RUnlock()
		return entry.v2, nil
	}
	r.rolloutMu.RUnlock()

	var mode string
	if err := r.db.WithContext(ctx).Table("support_inbox_state_rollouts").
		Select("mode").Where("workspace_id = ?", workspaceID).Scan(&mode).Error; err != nil {
		return false, fmt.Errorf("load support inbox rollout mode: %w", err)
	}
	v2 := mode == "v2"
	r.rolloutMu.Lock()
	if r.rolloutCache == nil {
		r.rolloutCache = make(map[string]inboxRolloutCacheEntry)
	}
	r.rolloutCache[workspaceID] = inboxRolloutCacheEntry{
		v2:        v2,
		expiresAt: now.Add(inboxRolloutCacheTTL),
	}
	r.rolloutMu.Unlock()
	return v2, nil
}

func isElevatedSupportRole(role string) bool {
	return role == model.RoleOwner || role == model.RoleAdmin
}

func (r *SupportConversationRepository) epochExpr() string {
	if r.db != nil && r.db.Dialector.Name() == "sqlite" {
		return "'1970-01-01 00:00:00'"
	}
	return "'1970-01-01'::timestamptz"
}

func (r *SupportConversationRepository) nowExpr() string {
	if r.db != nil && r.db.Dialector.Name() == "sqlite" {
		return "CURRENT_TIMESTAMP"
	}
	return "NOW()"
}

func (r *SupportConversationRepository) textPrefixExpr(column string, limit int) string {
	if r.db != nil && r.db.Dialector.Name() == "sqlite" {
		return fmt.Sprintf("substr(%s, 1, %d)", column, limit)
	}
	return fmt.Sprintf("LEFT(%s, %d)", column, limit)
}

var (
	mdAutolinkPattern       = regexp.MustCompile(`<((?:https?|mailto):[^>\s]+)>`)
	mdTableSepPattern       = regexp.MustCompile(`(?m)^\s*\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)+\|?\s*$`)
	spaceBeforePunctPattern = regexp.MustCompile(`\s+([,.;:!?\)])`)
)

// cleanMessageSnippet extracts readable text before applying the display limit.
// Cached previews can end halfway through HTML or a Markdown image/link.
func cleanMessageSnippet(raw string, limit int) string {
	const notePrefix = "Note: "
	hasNote := strings.HasPrefix(raw, notePrefix)
	if hasNote {
		raw = strings.TrimPrefix(raw, notePrefix)
	}

	cleaned := snippetPlainText(raw)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	cleaned = spaceBeforePunctPattern.ReplaceAllString(cleaned, "$1")
	cleaned = strings.TrimSpace(cleaned)

	if limit > 0 && len([]rune(cleaned)) > limit {
		runes := []rune(cleaned)
		cleaned = strings.TrimRight(string(runes[:limit]), " ") + "…"
	}
	if hasNote {
		cleaned = notePrefix + cleaned
	}
	return cleaned
}

func (r *SupportConversationRepository) latestSessionCountryExpr(column, alias string) string {
	return fmt.Sprintf(`COALESCE(
		(SELECT sws.%s
			FROM support_widget_sessions sws
			WHERE sws.workspace_id = %s.workspace_id
			  AND sws.conversation_id = %s.id
			  AND sws.%s IS NOT NULL
			  AND sws.%s <> ''
			ORDER BY sws.created_at DESC
			LIMIT 1),
		(SELECT sws.%s
			FROM support_widget_sessions sws
			WHERE sws.workspace_id = %s.workspace_id
			  AND %s.anonymous_id IS NOT NULL
			  AND sws.anonymous_id = %s.anonymous_id
			  AND sws.%s IS NOT NULL
			  AND sws.%s <> ''
			ORDER BY sws.created_at DESC
			LIMIT 1)
	)`, column, alias, alias, column, column, column, alias, alias, alias, column, column)
}

func (r *SupportConversationRepository) maybeAcquireWorkspaceDisplayIDLock(tx *gorm.DB, workspaceID string) {
	if tx == nil || tx.Dialector.Name() != "postgres" {
		return
	}
	tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", workspaceID)
}

func conversationAIActiveCondition(alias string) string {
	return fmt.Sprintf("(COALESCE(%s.human_takeover, false) = false AND (COALESCE(%s.flow_state, '') = '%s' OR (COALESCE(%s.flow_state, '') = '' AND COALESCE(%s.ai_state, '') = 'pending')))",
		alias,
		alias,
		model.SupportConversationFlowStateAIHandling,
		alias,
		alias,
	)
}

func conversationResolvedByAICondition(alias string) string {
	return fmt.Sprintf("(COALESCE(%s.human_takeover, false) = false AND (COALESCE(%s.flow_state, '') = '%s' OR (COALESCE(%s.flow_state, '') = '' AND COALESCE(%s.ai_state, '') = 'resolved')))",
		alias,
		alias,
		model.SupportConversationFlowStateResolvedByAI,
		alias,
		alias,
	)
}

func conversationAIHandoffCondition(alias string) string {
	return fmt.Sprintf(`(
		COALESCE(%s.ai_state, '') = 'escalated'
		OR %s.ai_escalated_at IS NOT NULL
		OR (%s.customer_requested_human_at IS NOT NULL AND (%s.ai_state IS NOT NULL OR COALESCE(%s.ai_turn_count, 0) > 0))
		OR (
			COALESCE(%s.flow_state, '') IN ('%s', '%s', '%s')
			AND (%s.ai_state IS NOT NULL OR COALESCE(%s.ai_turn_count, 0) > 0)
		)
	)`,
		alias,
		alias,
		alias, alias, alias,
		alias,
		model.SupportConversationFlowStateWaitingForHuman,
		model.SupportConversationFlowStateQueuedForHuman,
		model.SupportConversationFlowStateAfterHoursQueue,
		alias, alias,
	)
}

func compactStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func conversationHumanQueueCondition(alias string) string {
	return fmt.Sprintf("NOT (%s) AND NOT (%s)",
		conversationAIActiveCondition(alias),
		conversationResolvedByAICondition(alias),
	)
}

func conversationHumanInboxCondition(alias string) string {
	return fmt.Sprintf("(%[1]s.status = 'open' AND %[1]s.snoozed_until IS NULL AND (%[2]s OR %[1]s.ai_state = 'escalated' OR %[1]s.customer_requested_human_at IS NOT NULL))", alias, conversationHumanQueueCondition(alias))
}

// conversationSnoozedCondition matches conversations hidden from team queues
// until their snooze ends.
func conversationSnoozedCondition(alias string) string {
	return fmt.Sprintf("(%[1]s.snoozed_until IS NOT NULL AND %[1]s.status NOT IN ('%[2]s', '%[3]s'))",
		alias, model.SupportConversationStatusResolved, model.SupportConversationStatusSpam)
}

func applyConversationFlowState(query *gorm.DB, alias, flowState string) *gorm.DB {
	trimmed := strings.TrimSpace(flowState)
	if trimmed == "" {
		return query
	}
	switch trimmed {
	case model.SupportConversationFlowStateAIHandling:
		return query.Where(conversationAIActiveCondition(alias))
	case model.SupportConversationFlowStateResolvedByAI:
		return query.Where(conversationResolvedByAICondition(alias))
	case model.SupportConversationFlowStateWaitingForHuman:
		return query.Where(fmt.Sprintf("(%s.flow_state = ? OR %s.flow_state = ?)", alias, alias),
			model.SupportConversationFlowStateWaitingForHuman,
			model.SupportConversationFlowStateQueuedForHuman,
		)
	default:
		return query.Where(fmt.Sprintf("%s.flow_state = ?", alias), trimmed)
	}
}

// ConversationListParams contains user-facing list filters before mailbox access is resolved.
type ConversationListParams struct {
	// Screening narrows the regular inbox without bypassing team or mailbox permissions.
	Screening   string
	WorkspaceID string
	UserID      string
	Status      string
	Statuses    []string
	Priority    string
	Pagination  model.PMPagination
	MailboxID   *string
	MailboxIDs  []string
	FlowState   string
	Search      string
	Filter      string
	AssignedTo  string
	Sort        string
	AIState     []string
	TagIDs      []string
	SystemTags  []string
	AIFilters   []string
	// SLA narrows to conversations with an overdue target ("breached"), a
	// target due within model.SupportSLADueSoonWindow ("due_soon"), or any
	// running SLA target ("active").
	SLA string
	// RequestTypeIDs narrows to these request types; "none" matches
	// conversations without one.
	RequestTypeIDs []string
	// AssignedUserID filters by an active member in the conversation workspace.
	AssignedUserID string
	// NeedsHumanReply matches the stored reply flag when provided.
	NeedsHumanReply *bool
}

// ConversationRepositoryListParams adds resolved actor access data for repository queries.
type ConversationRepositoryListParams struct {
	ConversationListParams
	WorkspaceMemberID string
	Role              string
}

type ConversationRepositorySearchParams struct {
	model.SupportConversationSearchParams
	WorkspaceMemberID string
	Role              string
}

func (r *SupportConversationRepository) mentionExistsCondition(alias string, userID string) (string, []any) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "1 = 0", nil
	}
	if r.db.Dialector.Name() == "sqlite" {
		return fmt.Sprintf(`(EXISTS (
			SELECT 1 FROM support_conversation_user_states mention_state
			WHERE mention_state.conversation_id = %s.id
			  AND mention_state.workspace_id = %s.workspace_id
			  AND mention_state.user_id = ?
			  AND (mention_state.relevance_mask & %d) <> 0
		) OR (%s.support_state_version = 0 AND EXISTS (
			SELECT 1 FROM support_messages mention_message
			WHERE mention_message.conversation_id = %s.id
			  AND mention_message.workspace_id = %s.workspace_id
			  AND mention_message.deleted_at IS NULL
			  AND mention_message.metadata LIKE ?
			  AND mention_message.metadata LIKE ?
		)))`, alias, alias, model.SupportRelevanceMention, alias, alias, alias), []any{
				userID, "%mentioned_user_ids%", "%" + userID + "%",
			}
	}
	filterJSON, _ := json.Marshal(map[string][]string{"mentioned_user_ids": {userID}})
	return fmt.Sprintf(`(EXISTS (
		SELECT 1
		FROM support_conversation_user_states mention_state
		WHERE mention_state.conversation_id = %s.id
		  AND mention_state.workspace_id = %s.workspace_id
		  AND mention_state.user_id = ?
		  AND (mention_state.relevance_mask & %d) <> 0
	) OR (%s.support_state_version = 0 AND EXISTS (
		SELECT 1
		FROM support_messages mention_message
		WHERE mention_message.conversation_id = %s.id
		  AND mention_message.workspace_id = %s.workspace_id
		  AND mention_message.deleted_at IS NULL
		  AND mention_message.metadata::jsonb @> ?::jsonb
	)))`, alias, alias, model.SupportRelevanceMention, alias, alias, alias), []any{
			userID,
			string(filterJSON),
		}
}

func (r *SupportConversationRepository) conversationListProjectionSelect(useRolloutV2 bool) string {
	legacyUnreadCondition := "support_conversations.support_state_version = 0"
	if r.db.Dialector.Name() == "postgres" && !useRolloutV2 {
		legacyUnreadCondition = "TRUE"
	}
	projection := `support_conversations.*, list_activity.created_at AS list_last_activity_at,
		CASE WHEN support_conversations.support_state_version = 0 THEN (
			SELECT CASE WHEN fallback_message.is_internal
				THEN 'Note: ' || fallback_message.content ELSE fallback_message.content END
			FROM support_messages fallback_message
			WHERE fallback_message.conversation_id = support_conversations.id
			  AND fallback_message.deleted_at IS NULL
			  AND fallback_message.system_event_type IS NULL
			  AND fallback_message.message_type = 'reply'
			  AND (NOT fallback_message.is_internal OR TRIM(fallback_message.content) <> '')
			ORDER BY fallback_message.created_at DESC, fallback_message.id DESC LIMIT 1
		) ELSE CASE WHEN support_conversations.list_last_message_is_internal
			THEN 'Note: ' || COALESCE(support_conversations.list_last_message_preview, '')
			ELSE support_conversations.list_last_message_preview END END AS last_message,
		CASE WHEN support_conversations.support_state_version = 0 THEN (
			SELECT fallback_public.sender_type FROM support_messages fallback_public
			WHERE fallback_public.conversation_id = support_conversations.id
			  AND fallback_public.deleted_at IS NULL AND fallback_public.system_event_type IS NULL
			  AND fallback_public.message_type = 'reply' AND fallback_public.is_internal = false
			ORDER BY fallback_public.created_at DESC, fallback_public.id DESC LIMIT 1
		) ELSE support_conversations.last_public_sender_type END AS last_message_sender_type,
		CASE WHEN support_conversations.support_state_version = 0 THEN (
			SELECT fallback_public.sender_display_name FROM support_messages fallback_public
			WHERE fallback_public.conversation_id = support_conversations.id
			  AND fallback_public.deleted_at IS NULL AND fallback_public.system_event_type IS NULL
			  AND fallback_public.message_type = 'reply' AND fallback_public.is_internal = false
			ORDER BY fallback_public.created_at DESC, fallback_public.id DESC LIMIT 1
		) ELSE support_conversations.last_public_sender_display_name END AS last_message_sender_display_name,
		CASE
			WHEN __LEGACY_UNREAD_CONDITION__ THEN (
				SELECT COUNT(*) FROM support_messages fallback_unread
				WHERE fallback_unread.conversation_id = support_conversations.id
				  AND fallback_unread.deleted_at IS NULL AND fallback_unread.system_event_type IS NULL
				  AND fallback_unread.is_internal = false AND fallback_unread.sender_type = 'customer'
				  AND fallback_unread.message_type = 'reply'
				  AND fallback_unread.created_at > COALESCE(support_conversations.team_last_seen_at, '1970-01-01 00:00:00')
			)
			WHEN COALESCE(scus.unread_customer_message_count, 0) > 0 THEN scus.unread_customer_message_count
			WHEN COALESCE(scus.manually_unread, false) THEN 1
			ELSE 0
		END AS unread_count,
		CASE WHEN __LEGACY_UNREAD_CONDITION__ THEN 0 ELSE COALESCE(scus.version, 0) END AS personal_state_version,
		CASE WHEN support_conversations.support_state_version = 0 THEN COALESCE((
			SELECT fallback_public.sender_type = 'customer' FROM support_messages fallback_public
			WHERE fallback_public.conversation_id = support_conversations.id
			  AND fallback_public.deleted_at IS NULL AND fallback_public.system_event_type IS NULL
			  AND fallback_public.message_type = 'reply' AND fallback_public.is_internal = false
			ORDER BY fallback_public.created_at DESC, fallback_public.id DESC LIMIT 1
		), false) ELSE support_conversations.customer_awaiting_response END AS awaiting_reply,
		CASE WHEN support_conversations.support_state_version = 0 THEN (
			SELECT fallback_session.country_code FROM support_widget_sessions fallback_session
			WHERE fallback_session.workspace_id = support_conversations.workspace_id
			  AND (fallback_session.conversation_id = support_conversations.id
				OR fallback_session.anonymous_id = support_conversations.anonymous_id)
			ORDER BY fallback_session.created_at DESC LIMIT 1
		) ELSE support_conversations.visitor_country_code END AS country_code,
		CASE WHEN support_conversations.support_state_version = 0 THEN (
			SELECT fallback_session.country_name FROM support_widget_sessions fallback_session
			WHERE fallback_session.workspace_id = support_conversations.workspace_id
			  AND (fallback_session.conversation_id = support_conversations.id
				OR fallback_session.anonymous_id = support_conversations.anonymous_id)
			ORDER BY fallback_session.created_at DESC LIMIT 1
		) ELSE support_conversations.visitor_country_name END AS country_name,
		sm.name AS mailbox_name,
		sm.handle AS mailbox_handle,
		sm.icon AS mailbox_icon`
	return strings.ReplaceAll(projection, "__LEGACY_UNREAD_CONDITION__", legacyUnreadCondition)
}

func (r *SupportConversationRepository) applyMineFilter(query *gorm.DB, alias, userID string) *gorm.DB {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return query.Where("1 = 0")
	}
	mentionCondition, mentionArgs := r.mentionExistsCondition(alias, userID)
	args := append([]any{userID, userID}, mentionArgs...)
	return query.Where(fmt.Sprintf(`(%[1]s.assigned_user_id = ? OR %[1]s.opened_by_user_id = ? OR %[2]s)`, alias, mentionCondition), args...)
}

func conversationWaitingCondition(alias string) string {
	return fmt.Sprintf("(%[1]s.snoozed_until IS NULL AND %[1]s.status IN ('waiting_on_customer', 'waiting_on_team'))", alias)
}

func (r *SupportConversationRepository) applyConversationListFilter(query *gorm.DB, alias, filter, userID string) *gorm.DB {
	switch strings.TrimSpace(strings.ToLower(filter)) {
	case model.SupportConversationListFilterWaiting:
		return query.Where(conversationWaitingCondition(alias))
	case model.SupportConversationListFilterInbox:
		return query.Where(conversationHumanInboxCondition(alias))
	case model.SupportConversationListFilterMine, model.SupportConversationListFilterMentions:
		return r.applyMineFilter(query.Where(conversationHumanInboxCondition(alias)), alias, userID)
	case model.SupportConversationListFilterResolved:
		return query.Where(fmt.Sprintf("%s.status = ?", alias), model.SupportConversationStatusResolved)
	case model.SupportConversationListFilterSnoozed:
		return query.Where(conversationSnoozedCondition(alias))
	default:
		return query
	}
}

func applyConversationTagFilters(query *gorm.DB, alias string, tagIDs, systemTags []string) *gorm.DB {
	tagIDs = compactStrings(tagIDs)
	systemTags = compactStrings(systemTags)
	if len(tagIDs) == 0 && len(systemTags) == 0 {
		return query
	}
	conditions := make([]string, 0, 2+len(systemTags))
	args := make([]any, 0, len(tagIDs))
	if len(tagIDs) > 0 {
		conditions = append(conditions, fmt.Sprintf(`EXISTS (
			SELECT 1
			FROM support_conversation_tags sct
			WHERE sct.conversation_id = %s.id
			  AND sct.tag_id IN ?
		)`, alias))
		args = append(args, tagIDs)
	}
	for _, tag := range systemTags {
		switch tag {
		case model.SupportSystemTagAIHandoff:
			conditions = append(conditions, conversationAIHandoffCondition(alias))
		case model.SupportSystemTagAIResolved:
			conditions = append(conditions, conversationResolvedByAICondition(alias))
		}
	}
	if len(conditions) == 0 {
		return query.Where("1 = 0")
	}
	return query.Where("("+strings.Join(conditions, " OR ")+")", args...)
}

func applyConversationAIFilters(query *gorm.DB, alias string, aiFilters []string) *gorm.DB {
	aiFilters = compactStrings(aiFilters)
	if len(aiFilters) == 0 {
		return query
	}
	conditions := make([]string, 0, len(aiFilters))
	for _, filter := range aiFilters {
		switch strings.TrimSpace(strings.ToLower(filter)) {
		case model.SupportAIFilterHandling, "ai_handling", "ai-active", "ai_active":
			conditions = append(conditions, conversationAIActiveCondition(alias))
		case model.SupportAIFilterHandoff, model.SupportSystemTagAIHandoff, "needs_human":
			conditions = append(conditions, conversationAIHandoffCondition(alias))
		case model.SupportAIFilterResolved, model.SupportSystemTagAIResolved, "resolved_by_ai":
			conditions = append(conditions, conversationResolvedByAICondition(alias))
		case "none":
			conditions = append(conditions, fmt.Sprintf("NOT (%s) AND NOT (%s) AND NOT (%s)",
				conversationAIActiveCondition(alias),
				conversationAIHandoffCondition(alias),
				conversationResolvedByAICondition(alias),
			))
		}
	}
	if len(conditions) == 0 {
		return query.Where("1 = 0")
	}
	return query.Where("(" + strings.Join(conditions, " OR ") + ")")
}

func (r *SupportConversationRepository) applyConversationAssignmentFilter(query *gorm.DB, alias, assignedTo, userID string) *gorm.DB {
	filters := compactStrings(strings.Split(assignedTo, ","))
	if len(filters) == 0 {
		return query
	}
	conditions := make([]string, 0, len(filters))
	args := make([]any, 0, len(filters))
	seen := make(map[string]bool, len(filters))
	for _, filter := range filters {
		switch strings.TrimSpace(strings.ToLower(filter)) {
		case "me":
			if seen["me"] {
				continue
			}
			seen["me"] = true
			userID = strings.TrimSpace(userID)
			if userID == "" {
				conditions = append(conditions, "1 = 0")
				continue
			}
			conditions = append(conditions, fmt.Sprintf("%s.assigned_user_id = ?", alias))
			args = append(args, userID)
		case "mentioned_me":
			if seen["mentioned_me"] {
				continue
			}
			seen["mentioned_me"] = true
			userID = strings.TrimSpace(userID)
			mentionCondition, mentionArgs := r.mentionExistsCondition(alias, userID)
			conditions = append(conditions, mentionCondition)
			args = append(args, mentionArgs...)
		case "opened_by_me":
			if seen["opened_by_me"] {
				continue
			}
			seen["opened_by_me"] = true
			userID = strings.TrimSpace(userID)
			if userID == "" {
				conditions = append(conditions, "1 = 0")
				continue
			}
			conditions = append(conditions, fmt.Sprintf("%s.opened_by_user_id = ?", alias))
			args = append(args, userID)
		case "unassigned":
			if seen["unassigned"] {
				continue
			}
			seen["unassigned"] = true
			conditions = append(conditions, fmt.Sprintf("%s.assigned_user_id IS NULL AND %s.assigned_agent_id IS NULL", alias, alias))
		case "others":
			if seen["others"] {
				continue
			}
			seen["others"] = true
			userID = strings.TrimSpace(userID)
			if userID == "" {
				conditions = append(conditions, fmt.Sprintf("%s.assigned_user_id IS NOT NULL", alias))
				continue
			}
			conditions = append(conditions, fmt.Sprintf("%s.assigned_user_id IS NOT NULL AND %s.assigned_user_id <> ?", alias, alias))
			args = append(args, userID)
		case "none":
			conditions = append(conditions, "1 = 0")
		default:
			// A teammate's user ID filters to conversations assigned to them.
			teammateID := strings.TrimSpace(filter)
			if uuid.Validate(teammateID) != nil || seen[teammateID] {
				continue
			}
			seen[teammateID] = true
			conditions = append(conditions, fmt.Sprintf("%s.assigned_user_id = ?", alias))
			args = append(args, teammateID)
		}
	}
	if len(conditions) == 0 {
		return query.Where("1 = 0")
	}
	return query.Where("("+strings.Join(conditions, " OR ")+")", args...)
}

func (r *SupportConversationRepository) applyMailboxScopes(query *gorm.DB, alias string, mailboxID *string, mailboxIDs []string) *gorm.DB {
	mailboxIDs = compactStrings(mailboxIDs)
	if len(mailboxIDs) == 0 {
		return r.applyMailboxScope(query, alias, mailboxID)
	}
	ids := make([]string, 0, len(mailboxIDs))
	includeShared := false
	seen := make(map[string]bool, len(mailboxIDs))
	for _, mailboxID := range mailboxIDs {
		trimmed := strings.TrimSpace(mailboxID)
		if trimmed == "" || trimmed == "shared" {
			includeShared = true
			continue
		}
		if seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		ids = append(ids, trimmed)
	}
	switch {
	case includeShared && len(ids) > 0:
		return query.Where(fmt.Sprintf("(%s.mailbox_id IS NULL OR %s.mailbox_id IN ?)", alias, alias), ids)
	case includeShared:
		return query.Where(fmt.Sprintf("%s.mailbox_id IS NULL", alias))
	case len(ids) > 0:
		return query.Where(fmt.Sprintf("%s.mailbox_id IN ?", alias), ids)
	default:
		return query
	}
}

func (r *SupportConversationRepository) applyConversationListParams(query *gorm.DB, alias string, params ConversationRepositoryListParams) *gorm.DB {
	query = query.Where(alias + ".merged_into_id IS NULL")
	query = r.applyMailboxAccess(query, alias, params.WorkspaceMemberID, params.Role)
	query = r.applyMailboxScopes(query, alias, params.MailboxID, params.MailboxIDs)
	if params.Screening != "" {
		query = applyScreeningFilter(query, alias, params.Screening)
	}
	query = applyConversationFlowState(query, alias, params.FlowState)
	query = r.applyConversationSearch(query, strings.TrimSpace(params.Search))
	if params.Filter == model.SupportConversationListFilterInbox && len(params.Statuses) > 0 {
		// Explicit states extend Inbox without pulling AI-managed open threads into it.
		query = query.Where("(" + alias + ".status <> 'open' OR " + conversationHumanInboxCondition(alias) + ")")
	} else if params.Filter == model.SupportConversationListFilterMine && (len(params.Statuses) > 0 || params.Status != "") {
		// Explicit states change queue membership, never the personal scope.
		query = r.applyMineFilter(query, alias, params.UserID)
	} else {
		query = r.applyConversationListFilter(query, alias, params.Filter, params.UserID)
	}
	if params.AssignedUserID != "" {
		activeMember := r.db.Table("workspace_members").Select("user_id").
			Where("workspace_id = ? AND user_id = ? AND status = ?", params.WorkspaceID, params.AssignedUserID, model.WorkspaceMemberStatusActive)
		query = query.Where(alias+".assigned_user_id IN (?)", activeMember)
	}
	if params.NeedsHumanReply != nil {
		query = query.Where(alias+".needs_human_reply = ?", *params.NeedsHumanReply)
	}
	if !strings.EqualFold(strings.TrimSpace(params.Filter), model.SupportConversationListFilterSnoozed) {
		// Snoozed conversations appear only in the Snoozed view until they wake.
		query = query.Where("NOT " + conversationSnoozedCondition(alias))
	}
	query = r.applyConversationAssignmentFilter(query, alias, params.AssignedTo, params.UserID)
	query = applyConversationTagFilters(query, alias, params.TagIDs, params.SystemTags)
	query = applyConversationAIFilters(query, alias, params.AIFilters)
	if len(params.Statuses) > 0 {
		query = query.Where(fmt.Sprintf("%s.status IN ?", alias), params.Statuses)
	} else if params.Status != "" {
		query = query.Where(fmt.Sprintf("%s.status = ?", alias), params.Status)
	}
	if params.Priority != "" {
		query = query.Where(fmt.Sprintf("%s.priority IN ?", alias), compactStrings(strings.Split(params.Priority, ",")))
	}
	switch strings.ToLower(strings.TrimSpace(params.SLA)) {
	case "breached":
		query = query.Where(fmt.Sprintf("EXISTS (SELECT 1 FROM support_conversation_slas sla WHERE sla.conversation_id = %s.id AND sla.breached)", alias))
	case "due_soon":
		query = query.Where(fmt.Sprintf("EXISTS (SELECT 1 FROM support_conversation_slas sla WHERE sla.conversation_id = %s.id AND NOT sla.breached AND sla.next_due_at < ?)", alias),
			time.Now().UTC().Add(model.SupportSLADueSoonWindow))
	case "active":
		query = query.Where(fmt.Sprintf("EXISTS (SELECT 1 FROM support_conversation_slas sla WHERE sla.conversation_id = %s.id AND sla.next_due_at IS NOT NULL)", alias))
	}
	query = applyConversationRequestTypeFilter(query, alias, params.RequestTypeIDs)
	if len(params.AIState) > 0 && params.AIState[0] != "" {
		if params.AIState[0] == "any" {
			query = query.Where(fmt.Sprintf("%s.ai_state IS NOT NULL", alias))
		} else {
			query = query.Where(fmt.Sprintf("%s.ai_state = ?", alias), params.AIState[0])
		}
	}
	return query
}

// Reuse the indexed timeline rather than treating unrelated record updates as activity.
// This read-only projection includes internal notes and system events and does not
// modify message timestamps, unread state, or response tracking.
const conversationActivityJoin = `LEFT JOIN support_messages list_activity ON list_activity.id = (
    SELECT activity.id FROM support_messages activity
    WHERE activity.conversation_id = support_conversations.id
      AND activity.workspace_id = support_conversations.workspace_id
      AND activity.deleted_at IS NULL
      AND COALESCE(activity.system_event_type, '') NOT IN ('waiting_marked', 'waiting_stopped')
    ORDER BY activity.created_at DESC, activity.id DESC LIMIT 1
)`

// SupportConversationSortSLA orders conversations by their next SLA due
// time, overdue first; conversations without SLA targets come last.
const SupportConversationSortSLA = "sla"

func conversationListOrder(sortOrder string) string {
	switch strings.ToLower(strings.TrimSpace(sortOrder)) {
	case "oldest":
		return "COALESCE(list_activity.created_at, support_conversations.created_at) ASC"
	case SupportConversationSortSLA:
		return `(SELECT sla.next_due_at FROM support_conversation_slas sla
			WHERE sla.conversation_id = support_conversations.id) ASC NULLS LAST,
			COALESCE(list_activity.created_at, support_conversations.created_at) DESC`
	}
	return "COALESCE(list_activity.created_at, support_conversations.created_at) DESC"
}

const supportConversationSearchTotalCap = 1000

var uuidLikePattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func normalizeSupportSearchQuery(query string) string {
	return strings.TrimSpace(query)
}

func supportSearchLikePattern(query string) string {
	return "%" + escapeLike(strings.ToLower(query)) + "%"
}

func supportSearchDisplayID(query string) (int, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(query), "#")
	if trimmed == "" {
		return 0, false
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, false
	}
	return value, true
}

func (r *SupportConversationRepository) supportSearchUsesFTS() bool {
	return r.db != nil && r.db.Dialector != nil && r.db.Dialector.Name() == "postgres"
}

func supportSearchTerms(query string) []string {
	query = strings.Trim(strings.TrimSpace(query), `"`)
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '@' || r == '.' || r == '_' || r == '-')
	})
	terms := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		terms = append(terms, field)
	}
	return terms
}

func supportSearchHighlight(field, text, query string) *model.SupportSearchHighlight {
	if strings.TrimSpace(text) == "" || strings.TrimSpace(query) == "" {
		return nil
	}
	lowerText := strings.ToLower(text)
	ranges := []model.SupportSearchHighlightRange{}
	for _, term := range supportSearchTerms(query) {
		start := strings.Index(lowerText, term)
		if start < 0 {
			continue
		}
		ranges = append(ranges, model.SupportSearchHighlightRange{Start: start, End: start + len(term)})
	}
	if len(ranges) == 0 {
		return nil
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].Start < ranges[j].Start })
	return &model.SupportSearchHighlight{Field: field, Text: text, Ranges: ranges}
}

func addMatchedField(fields []string, field string) []string {
	for _, existing := range fields {
		if existing == field {
			return fields
		}
	}
	return append(fields, field)
}

func (r *SupportConversationRepository) applySupportSearchFilters(query *gorm.DB, alias string, params ConversationRepositorySearchParams) *gorm.DB {
	query = r.applyMailboxAccess(query, alias, params.WorkspaceMemberID, params.Role)
	query = r.applyMailboxScopes(query, alias, nil, params.MailboxIDs)
	query = r.applyConversationAssignmentFilter(query, alias, strings.Join(params.AssignedTo, ","), params.UserID)
	query = applyConversationTagFilters(query, alias, params.TagIDs, nil)
	query = applyConversationAIFilters(query, alias, params.AI)
	if len(params.Statuses) > 0 {
		query = query.Where(fmt.Sprintf("%s.status IN ?", alias), params.Statuses)
	}
	if len(params.Priorities) > 0 {
		query = query.Where(fmt.Sprintf("%s.priority IN ?", alias), params.Priorities)
	}
	if params.CreatedFrom != nil {
		query = query.Where(fmt.Sprintf("%s.created_at >= ?", alias), *params.CreatedFrom)
	}
	if params.CreatedTo != nil {
		query = query.Where(fmt.Sprintf("%s.created_at <= ?", alias), *params.CreatedTo)
	}
	if strings.TrimSpace(params.CustomerEmail) != "" {
		pattern := supportSearchLikePattern(params.CustomerEmail)
		query = query.Where(fmt.Sprintf("LOWER(COALESCE(%s.customer_email, '')) LIKE ? ESCAPE '\\'", alias), pattern)
	}
	if strings.TrimSpace(params.Title) != "" {
		pattern := supportSearchLikePattern(params.Title)
		query = query.Where(fmt.Sprintf("LOWER(%s.subject) LIKE ? ESCAPE '\\'", alias), pattern)
	}
	search := normalizeSupportSearchQuery(params.Query)
	if search == "" {
		return query
	}
	pattern := supportSearchLikePattern(search)
	conditions := []string{}
	args := []any{}
	if r.supportSearchUsesFTS() {
		conditions = append(conditions,
			fmt.Sprintf("%s.search_vector @@ websearch_to_tsquery('simple', ?)", alias),
			fmt.Sprintf("%s.subject ILIKE ? ESCAPE '\\'", alias),
			fmt.Sprintf("COALESCE(%s.customer_name, '') ILIKE ? ESCAPE '\\'", alias),
			fmt.Sprintf("COALESCE(%s.customer_email, '') ILIKE ? ESCAPE '\\'", alias),
			fmt.Sprintf(`EXISTS (
			SELECT 1
			FROM support_messages sm_search
			WHERE sm_search.workspace_id = %s.workspace_id
			  AND sm_search.conversation_id = %s.id
			  AND sm_search.deleted_at IS NULL
			  AND sm_search.message_type IN ('reply', 'email_notice')
			  AND sm_search.system_event_type IS NULL
			  AND sm_search.search_vector @@ websearch_to_tsquery('simple', ?)
		)`, alias, alias),
		)
		args = append(args, search, pattern, pattern, pattern, search)
	} else {
		conditions = append(conditions,
			fmt.Sprintf("LOWER(%s.subject) LIKE ? ESCAPE '\\'", alias),
			fmt.Sprintf("LOWER(COALESCE(%s.customer_name, '')) LIKE ? ESCAPE '\\'", alias),
			fmt.Sprintf("LOWER(COALESCE(%s.customer_email, '')) LIKE ? ESCAPE '\\'", alias),
			fmt.Sprintf(`EXISTS (
			SELECT 1
			FROM support_messages sm_search
			WHERE sm_search.workspace_id = %s.workspace_id
			  AND sm_search.conversation_id = %s.id
			  AND sm_search.deleted_at IS NULL
			  AND sm_search.message_type IN ('reply', 'email_notice')
			  AND sm_search.system_event_type IS NULL
			  AND LOWER(COALESCE(sm_search.content, '')) LIKE ? ESCAPE '\'
		)`, alias, alias),
		)
		args = append(args, pattern, pattern, pattern, pattern)
	}
	if displayID, ok := supportSearchDisplayID(search); ok {
		conditions = append(conditions, fmt.Sprintf("%s.display_id = ?", alias))
		args = append(args, displayID)
	}
	if uuidLikePattern.MatchString(search) {
		conditions = append(conditions, fmt.Sprintf("%s.id = ?", alias))
		args = append(args, search)
	}
	return query.Where("("+strings.Join(conditions, " OR ")+")", args...)
}

func supportSearchOrder(sortOrder, query string) string {
	order := conversationListOrder(sortOrder)
	switch strings.ToLower(strings.TrimSpace(sortOrder)) {
	case "oldest", "newest":
		return order
	default:
		if strings.TrimSpace(query) == "" {
			return order
		}
		return "support_search_score DESC, " + order
	}
}

func supportSearchScoreSQL(query string) (string, []any) {
	query = normalizeSupportSearchQuery(query)
	if query == "" {
		return "0", nil
	}
	pattern := supportSearchLikePattern(query)
	score := []string{
		"CASE WHEN LOWER(COALESCE(support_conversations.customer_email, '')) = LOWER(?) THEN 100 ELSE 0 END",
		"CASE WHEN LOWER(support_conversations.subject) LIKE ? ESCAPE '\\' THEN 20 ELSE 0 END",
		"CASE WHEN LOWER(COALESCE(support_conversations.customer_email, '')) LIKE ? ESCAPE '\\' THEN 18 ELSE 0 END",
		"CASE WHEN LOWER(COALESCE(support_conversations.customer_name, '')) LIKE ? ESCAPE '\\' THEN 10 ELSE 0 END",
	}
	args := []any{query, pattern, pattern, pattern}
	if displayID, ok := supportSearchDisplayID(query); ok {
		score = append(score, "CASE WHEN support_conversations.display_id = ? THEN 120 ELSE 0 END")
		args = append(args, displayID)
	}
	if uuidLikePattern.MatchString(query) {
		score = append(score, "CASE WHEN support_conversations.id = ? THEN 120 ELSE 0 END")
		args = append(args, query)
	}
	score = append(score, `CASE WHEN EXISTS (
		SELECT 1
		FROM support_messages sm_score
		WHERE sm_score.workspace_id = support_conversations.workspace_id
		  AND sm_score.conversation_id = support_conversations.id
		  AND sm_score.deleted_at IS NULL
		  AND sm_score.message_type IN ('reply', 'email_notice')
		  AND sm_score.system_event_type IS NULL
		  AND LOWER(COALESCE(sm_score.content, '')) LIKE ? ESCAPE '\'
	) THEN 5 ELSE 0 END`)
	args = append(args, pattern)
	return strings.Join(score, " + "), args
}

func supportSearchPostgresScoreSQL(query string) (string, []any) {
	query = normalizeSupportSearchQuery(query)
	if query == "" {
		return "0", nil
	}
	pattern := supportSearchLikePattern(query)
	score := []string{
		"CASE WHEN LOWER(COALESCE(support_conversations.customer_email, '')) = LOWER(?) THEN 100 ELSE 0 END",
		"CASE WHEN support_conversations.search_vector @@ websearch_to_tsquery('simple', ?) THEN ts_rank_cd(support_conversations.search_vector, websearch_to_tsquery('simple', ?)) * 40 ELSE 0 END",
		"CASE WHEN support_conversations.subject ILIKE ? ESCAPE '\\' THEN 20 ELSE 0 END",
		"CASE WHEN COALESCE(support_conversations.customer_email, '') ILIKE ? ESCAPE '\\' THEN 18 ELSE 0 END",
		"CASE WHEN COALESCE(support_conversations.customer_name, '') ILIKE ? ESCAPE '\\' THEN 10 ELSE 0 END",
	}
	args := []any{query, query, query, pattern, pattern, pattern}
	if displayID, ok := supportSearchDisplayID(query); ok {
		score = append(score, "CASE WHEN support_conversations.display_id = ? THEN 120 ELSE 0 END")
		args = append(args, displayID)
	}
	if uuidLikePattern.MatchString(query) {
		score = append(score, "CASE WHEN support_conversations.id = ? THEN 120 ELSE 0 END")
		args = append(args, query)
	}
	score = append(score, `CASE WHEN EXISTS (
		SELECT 1
		FROM support_messages sm_score
		WHERE sm_score.workspace_id = support_conversations.workspace_id
		  AND sm_score.conversation_id = support_conversations.id
		  AND sm_score.deleted_at IS NULL
		  AND sm_score.message_type IN ('reply', 'email_notice')
		  AND sm_score.system_event_type IS NULL
		  AND sm_score.search_vector @@ websearch_to_tsquery('simple', ?)
	) THEN 5 ELSE 0 END`)
	args = append(args, query)
	return strings.Join(score, " + "), args
}

func (r *SupportConversationRepository) searchSnippet(ctx context.Context, workspaceID, conversationID, query string, conversation model.SupportConversation) (string, []string, []model.SupportSearchHighlight) {
	matchedFields := []string{}
	highlights := []model.SupportSearchHighlight{}
	query = normalizeSupportSearchQuery(query)
	if query == "" {
		if conversation.Subject != "" {
			return conversation.Subject, matchedFields, highlights
		}
		return "", matchedFields, highlights
	}
	pattern := supportSearchLikePattern(query)
	if highlight := supportSearchHighlight("title", conversation.Subject, query); highlight != nil {
		matchedFields = addMatchedField(matchedFields, "title")
		highlights = append(highlights, *highlight)
		return conversation.Subject, matchedFields, highlights
	}
	if conversation.CustomerEmail != nil {
		if highlight := supportSearchHighlight("customer_email", *conversation.CustomerEmail, query); highlight != nil {
			matchedFields = addMatchedField(matchedFields, "customer_email")
			highlights = append(highlights, *highlight)
			return *conversation.CustomerEmail, matchedFields, highlights
		}
	}
	if conversation.CustomerName != nil {
		if highlight := supportSearchHighlight("customer_name", *conversation.CustomerName, query); highlight != nil {
			matchedFields = addMatchedField(matchedFields, "customer_name")
			highlights = append(highlights, *highlight)
			return *conversation.CustomerName, matchedFields, highlights
		}
	}
	if displayID, ok := supportSearchDisplayID(query); ok && displayID == conversation.DisplayID {
		return fmt.Sprintf("#%d", conversation.DisplayID), []string{"display_id"}, highlights
	}

	var message model.SupportMessage
	err := r.db.WithContext(ctx).
		Where(`workspace_id = ? AND conversation_id = ? AND deleted_at IS NULL AND message_type IN ('reply', 'email_notice') AND system_event_type IS NULL AND LOWER(COALESCE(content, '')) LIKE ? ESCAPE '\'`,
			workspaceID, conversationID, pattern).
		Order("created_at DESC").
		First(&message).Error
	if err == nil {
		snippet := cleanMessageSnippet(message.Content, 180)
		matchedFields = addMatchedField(matchedFields, "message")
		if highlight := supportSearchHighlight("message", snippet, query); highlight != nil {
			highlights = append(highlights, *highlight)
		}
		return snippet, matchedFields, highlights
	}
	return conversation.Subject, matchedFields, highlights
}

func (r *SupportConversationRepository) Search(ctx context.Context, params ConversationRepositorySearchParams) (*model.SupportConversationSearchResponse, error) {
	page := params.Pagination.Page
	if page <= 0 {
		page = 1
	}
	perPage := params.Pagination.PerPage
	if perPage <= 0 || perPage > 50 {
		perPage = 50
	}
	sortOrder := strings.ToLower(strings.TrimSpace(params.Sort))
	if sortOrder == "" {
		if strings.TrimSpace(params.Query) == "" {
			sortOrder = "newest"
		} else {
			sortOrder = "relevance"
		}
	}

	base := r.db.WithContext(ctx).
		Table("support_conversations").
		Where("support_conversations.workspace_id = ?", params.WorkspaceID)
	base = r.applySupportSearchFilters(base, "support_conversations", params)

	var cappedIDs []string
	if err := base.Session(&gorm.Session{}).
		Select("support_conversations.id").
		Limit(supportConversationSearchTotalCap+1).
		Pluck("support_conversations.id", &cappedIDs).Error; err != nil {
		return nil, fmt.Errorf("count search conversations: %w", err)
	}
	totalCapped := len(cappedIDs) > supportConversationSearchTotalCap
	total := len(cappedIDs)
	if totalCapped {
		total = supportConversationSearchTotalCap
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + perPage - 1) / perPage
	}

	scoreSQL, scoreArgs := supportSearchScoreSQL(params.Query)
	if r.supportSearchUsesFTS() {
		scoreSQL, scoreArgs = supportSearchPostgresScoreSQL(params.Query)
	}
	fetch := r.db.WithContext(ctx).
		Table("support_conversations").
		Where("support_conversations.workspace_id = ?", params.WorkspaceID)
	fetch = r.applySupportSearchFilters(fetch, "support_conversations", params)

	var rows []struct {
		model.SupportConversation
		SupportSearchScore float64 `gorm:"column:support_search_score"`
	}
	selectSQL := fmt.Sprintf(`support_conversations.*, list_activity.created_at AS list_last_activity_at, sm.name AS mailbox_name, sm.handle AS mailbox_handle, sm.icon AS mailbox_icon, (%s) AS support_search_score`, scoreSQL)
	offset := (page - 1) * perPage
	if params.Pagination.Offset != nil {
		offset = *params.Pagination.Offset
	}
	if err := fetch.
		Joins("LEFT JOIN support_mailboxes sm ON sm.id = support_conversations.mailbox_id").
		Joins(conversationActivityJoin).
		Select(selectSQL, scoreArgs...).
		Order(supportSearchOrder(sortOrder, params.Query)).
		Offset(offset).
		Limit(perPage).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("search conversations: %w", err)
	}

	results := make([]model.SupportConversationSearchResult, 0, len(rows))
	for _, row := range rows {
		conversation := row.SupportConversation
		snippet, matchedFields, highlights := r.searchSnippet(ctx, params.WorkspaceID, conversation.ID, params.Query, conversation)
		results = append(results, model.SupportConversationSearchResult{
			Conversation:  conversation,
			DisplayID:     conversation.DisplayID,
			MatchedFields: matchedFields,
			Snippet:       snippet,
			Highlights:    highlights,
			Score:         row.SupportSearchScore,
		})
	}

	return &model.SupportConversationSearchResponse{
		Data:       results,
		Total:      total,
		Page:       page,
		PerPage:    perPage,
		TotalPages: totalPages,
		Meta: model.SupportConversationSearchMeta{
			Sort:        sortOrder,
			Query:       strings.TrimSpace(params.Query),
			TotalCapped: totalCapped,
			TotalCap:    supportConversationSearchTotalCap,
		},
	}, nil
}

// List returns conversations with optional filters and pagination.
func (r *SupportConversationRepository) List(ctx context.Context, params ConversationRepositoryListParams) ([]model.SupportConversation, int64, error) {
	base := r.db.WithContext(ctx).Model(&model.SupportConversation{}).Where("support_conversations.workspace_id = ?", params.WorkspaceID)
	base = r.applyConversationListParams(base, "support_conversations", params)

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count conversations: %w", err)
	}

	page := params.Pagination.Page
	perPage := params.Pagination.PerPage
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 50
	}
	offset := (page - 1) * perPage
	if params.Pagination.Offset != nil {
		offset = *params.Pagination.Offset
	}

	// Fresh query for fetch — Count() taints the SELECT clause
	fetch := r.db.WithContext(ctx).Table("support_conversations").Where("support_conversations.workspace_id = ?", params.WorkspaceID)
	fetch = r.applyConversationListParams(fetch, "support_conversations", params)

	useRolloutV2, err := r.isInboxRolloutV2(ctx, params.WorkspaceID)
	if err != nil {
		return nil, 0, err
	}

	order := conversationListOrder(params.Sort)
	if params.Filter == model.SupportConversationListFilterWaiting {
		if params.Sort != SupportConversationSortSLA {
			order = "support_conversations.waiting_since ASC"
			if params.Sort == "oldest" {
				order = "support_conversations.waiting_since DESC"
			}
		}
		order = "support_conversations.status ASC, " + order
	}
	var conversations []model.SupportConversation
	if err := fetch.
		Joins("LEFT JOIN support_mailboxes sm ON sm.id = support_conversations.mailbox_id").
		Joins(conversationActivityJoin).
		Joins("LEFT JOIN support_conversation_user_states scus ON scus.conversation_id = support_conversations.id AND scus.user_id = ?", nullableSupportUserID(params.UserID)).
		Select(r.conversationListProjectionSelect(useRolloutV2)).
		Order(order).Order("support_conversations.id ASC").Offset(offset).Limit(perPage).Find(&conversations).Error; err != nil {
		return nil, 0, fmt.Errorf("list conversations: %w", err)
	}
	for i := range conversations {
		if strings.TrimSpace(params.UserID) == "" {
			conversations[i].UnreadCount = 0
			conversations[i].PersonalStateVersion = 0
		}
		if conversations[i].LastMessage == nil {
			continue
		}
		cleaned := cleanMessageSnippet(*conversations[i].LastMessage, 100)
		conversations[i].LastMessage = &cleaned
	}
	return conversations, total, nil
}

// CountByParams returns total and unread counts for the same filter set used by List.
func (r *SupportConversationRepository) CountByParams(ctx context.Context, params ConversationRepositoryListParams) (int, int, error) {
	total, unread, _, err := r.CountByParamsWithAttention(ctx, params)
	return total, unread, err
}

// CountByParamsWithAttention evaluates one saved-view predicate once and
// derives all count domains from that same result set.
func (r *SupportConversationRepository) CountByParamsWithAttention(ctx context.Context, params ConversationRepositoryListParams) (int, int, int, error) {
	buildQuery := func() *gorm.DB {
		query := r.db.WithContext(ctx).
			Table("support_conversations AS sc").
			Where("sc.workspace_id = ?", params.WorkspaceID)
		return r.applyConversationListParams(query, "sc", params)
	}

	unreadCondition := `EXISTS (
		SELECT 1
		FROM support_conversation_user_states personal_state
		WHERE personal_state.conversation_id = sc.id
		  AND personal_state.workspace_id = sc.workspace_id
		  AND personal_state.user_id = ?
		  AND (personal_state.unread_customer_message_count > 0 OR personal_state.manually_unread)
	)`
	var selectArgs []any
	if r.db.Dialector.Name() == "postgres" {
		useRolloutV2, err := r.isInboxRolloutV2(ctx, params.WorkspaceID)
		if err != nil {
			return 0, 0, 0, err
		}
		if useRolloutV2 {
			selectArgs = append(selectArgs, nullableSupportUserID(params.UserID))
		} else {
			unreadCondition = `EXISTS (
				SELECT 1 FROM support_messages legacy_message
				WHERE legacy_message.conversation_id = sc.id
				  AND legacy_message.deleted_at IS NULL
				  AND legacy_message.system_event_type IS NULL
				  AND legacy_message.is_internal = FALSE
				  AND legacy_message.sender_type = 'customer'
				  AND legacy_message.message_type = 'reply'
				  AND legacy_message.created_at > COALESCE(sc.team_last_seen_at, '1970-01-01 00:00:00')
			)`
		}
	} else {
		selectArgs = append(selectArgs, nullableSupportUserID(params.UserID))
	}

	type aggregate struct {
		TotalCount           int `gorm:"column:total_count"`
		UnreadCount          int `gorm:"column:unread_count"`
		NeedsHumanReplyCount int `gorm:"column:needs_human_reply_count"`
	}
	var counts aggregate
	if err := buildQuery().Select(fmt.Sprintf(`
		COUNT(*) AS total_count,
		COALESCE(SUM(CASE WHEN %s THEN 1 ELSE 0 END), 0) AS unread_count,
		COALESCE(SUM(CASE WHEN sc.needs_human_reply THEN 1 ELSE 0 END), 0) AS needs_human_reply_count
	`, unreadCondition), selectArgs...).Scan(&counts).Error; err != nil {
		return 0, 0, 0, fmt.Errorf("count conversations: %w", err)
	}

	return counts.TotalCount, counts.UnreadCount, counts.NeedsHumanReplyCount, nil
}

const CoverageAnalysisCandidatePageMax = 200

type CoverageAnalysisCandidateCursor struct {
	UpdatedAt time.Time `json:"updated_at"`
	ID        string    `json:"id"`
}

func (r *SupportConversationRepository) ListCoverageAnalysisCandidates(ctx context.Context, workspaceID string, windowStart, windowEnd time.Time, openQuietPeriod time.Duration, limit int) ([]model.SupportConversation, error) {
	conversations, _, err := r.ListCoverageAnalysisCandidatesPage(ctx, workspaceID, windowStart, windowEnd, openQuietPeriod, nil, limit)
	return conversations, err
}

// ListCoverageAnalysisCandidatesPage lists conversations that settled inside
// the window. A resolved conversation qualifies when it changed or was
// resolved in the window. Any other conversation qualifies when its last
// change falls in the window shifted back by openQuietPeriod, so one still in
// progress is read only after it has been quiet that long, and consecutive
// windows still cover every moment.
func (r *SupportConversationRepository) ListCoverageAnalysisCandidatesPage(ctx context.Context, workspaceID string, windowStart, windowEnd time.Time, openQuietPeriod time.Duration, cursor *CoverageAnalysisCandidateCursor, limit int) ([]model.SupportConversation, *CoverageAnalysisCandidateCursor, error) {
	return r.listCoverageAnalysisCandidatesPage(ctx, workspaceID, windowStart, windowEnd, openQuietPeriod, cursor, limit, false)
}

// ListCoverageReanalysisCandidatesPage includes the entire current failure
// backlog in addition to the normal window. Dead-lettered/configuration-paused
// work otherwise cannot recover once its conversation ages out of that window.
func (r *SupportConversationRepository) ListCoverageReanalysisCandidatesPage(ctx context.Context, workspaceID string, windowStart, windowEnd time.Time, openQuietPeriod time.Duration, cursor *CoverageAnalysisCandidateCursor, limit int) ([]model.SupportConversation, *CoverageAnalysisCandidateCursor, error) {
	return r.listCoverageAnalysisCandidatesPage(ctx, workspaceID, windowStart, windowEnd, openQuietPeriod, cursor, limit, true)
}

func (r *SupportConversationRepository) listCoverageAnalysisCandidatesPage(ctx context.Context, workspaceID string, windowStart, windowEnd time.Time, openQuietPeriod time.Duration, cursor *CoverageAnalysisCandidateCursor, limit int, includeFailures bool) ([]model.SupportConversation, *CoverageAnalysisCandidateCursor, error) {
	if workspaceID == "" {
		return nil, nil, fmt.Errorf("workspace_id is required")
	}
	if limit <= 0 {
		limit = CoverageAnalysisCandidatePageMax
	}
	if limit > CoverageAnalysisCandidatePageMax {
		return nil, nil, fmt.Errorf("coverage candidate page limit %d exceeds maximum %d", limit, CoverageAnalysisCandidatePageMax)
	}

	var conversations []model.SupportConversation
	query := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Where("status <> ?", model.SupportConversationStatusSpam).
		// Sample conversations are not real customer demand; keep them out of
		// AI coverage analysis.
		Where(NotSampleDataSQL("support_conversations.id"))
	windowQuery := r.db.Where(`(
			(status = ? AND (
				(updated_at >= ? AND updated_at < ?)
				OR (resolved_at IS NOT NULL AND resolved_at >= ? AND resolved_at < ?)
			))
			OR (status <> ? AND updated_at >= ? AND updated_at < ?)
		)`,
		model.SupportConversationStatusResolved, windowStart, windowEnd, windowStart, windowEnd,
		model.SupportConversationStatusResolved, windowStart.Add(-openQuietPeriod), windowEnd.Add(-openQuietPeriod))
	if includeFailures {
		failures := r.db.Model(&model.CoverageAnalysisAttempt{}).Select("1").
			Where("workspace_id = support_conversations.workspace_id AND source_kind = ? AND source_id = CAST(support_conversations.id AS TEXT)", "conversation").
			Where("status IN ?", []string{model.CoverageAttemptRetryable, model.CoverageAttemptDeadLetter, model.CoverageAttemptPausedConfiguration}).
			Where(currentCoverageAttemptSQL(r.db))
		windowQuery = windowQuery.Or("EXISTS (?)", failures)
	}
	query = query.Where(windowQuery)
	if cursor != nil {
		query = query.Where("(updated_at > ?) OR (updated_at = ? AND id > ?)", cursor.UpdatedAt, cursor.UpdatedAt, cursor.ID)
	}
	err := query.
		Order("updated_at ASC, id ASC").
		Limit(limit).
		Find(&conversations).Error
	if err != nil {
		return nil, nil, fmt.Errorf("list coverage analysis candidates: %w", err)
	}
	if len(conversations) == 0 || len(conversations) < limit {
		return conversations, nil, nil
	}
	last := conversations[len(conversations)-1]
	return conversations, &CoverageAnalysisCandidateCursor{UpdatedAt: last.UpdatedAt, ID: last.ID}, nil
}

// ListWorkspacesForCoverageAnalysisCandidates scans recent workspaces in ID order.
func (r *SupportConversationRepository) ListWorkspacesForCoverageAnalysisCandidates(ctx context.Context, windowStart, windowEnd time.Time, after string, limit int) ([]string, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	var workspaceIDs []string
	query := r.db.WithContext(ctx).
		Model(&model.SupportConversation{}).
		Distinct("workspace_id").
		Where("status <> ?", model.SupportConversationStatusSpam).
		Where(NotSampleDataSQL("support_conversations.id")).
		Where(`(
			(updated_at >= ? AND updated_at < ?)
			OR (resolved_at IS NOT NULL AND resolved_at >= ? AND resolved_at < ?)
		)`, windowStart, windowEnd, windowStart, windowEnd)
	if after != "" {
		query = query.Where("workspace_id > ?", after)
	}
	err := query.
		Order("workspace_id ASC").
		Limit(limit).
		Pluck("workspace_id", &workspaceIDs).Error
	if err != nil {
		return nil, fmt.Errorf("list coverage analysis workspaces: %w", err)
	}
	return workspaceIDs, nil
}

// ListActiveByCustomerEmail returns active conversations for a customer email
// within a workspace and optional mailbox, most-recently-updated first.
func (r *SupportConversationRepository) ListActiveByCustomerEmail(ctx context.Context, workspaceID, customerEmail string, mailboxID *string, since time.Time, limit int) ([]model.SupportConversation, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	customerEmail = strings.TrimSpace(customerEmail)
	if workspaceID == "" || customerEmail == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 2
	}

	query := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Where("LOWER(customer_email) = LOWER(?)", customerEmail).
		Where("status IN ?", []string{
			model.SupportConversationStatusOpen,
			model.SupportConversationStatusWaitingOnCustomer, model.SupportConversationStatusWaitingOnTeam,
		}).
		Where("updated_at >= ?", since).
		Order("updated_at DESC").
		Limit(limit)
	if mailboxID != nil && strings.TrimSpace(*mailboxID) != "" {
		query = query.Where("mailbox_id = ?", strings.TrimSpace(*mailboxID))
	}

	var conversations []model.SupportConversation
	if err := query.Find(&conversations).Error; err != nil {
		return nil, fmt.Errorf("list active conversations by customer email: %w", err)
	}
	return conversations, nil
}

func (r *SupportConversationRepository) applyConversationSearch(query *gorm.DB, search string) *gorm.DB {
	if search == "" {
		return query
	}
	escaped := escapeLike(search)
	pattern := "%" + escaped + "%"
	if r.db.Dialector.Name() == "sqlite" {
		lowerPattern := strings.ToLower(pattern)
		return query.Where(`(
			LOWER(support_conversations.subject) LIKE ? ESCAPE '\'
			OR LOWER(COALESCE(support_conversations.customer_name, '')) LIKE ? ESCAPE '\'
			OR LOWER(COALESCE(support_conversations.customer_email, '')) LIKE ? ESCAPE '\'
			OR CAST(support_conversations.display_id AS TEXT) LIKE ? ESCAPE '\'
		)`, lowerPattern, lowerPattern, lowerPattern, pattern)
	}
	return query.Where(`(
		support_conversations.subject ILIKE ? ESCAPE '\'
		OR COALESCE(support_conversations.customer_name, '') ILIKE ? ESCAPE '\'
		OR COALESCE(support_conversations.customer_email, '') ILIKE ? ESCAPE '\'
		OR CAST(support_conversations.display_id AS TEXT) LIKE ? ESCAPE '\'
	)`, pattern, pattern, pattern, pattern)
}

// GetByID returns a single conversation.
func (r *SupportConversationRepository) GetByID(ctx context.Context, workspaceID, id, workspaceMemberID, role string) (*model.SupportConversation, error) {
	var conversation model.SupportConversation
	query := r.db.WithContext(ctx).
		Table("support_conversations").
		Joins("LEFT JOIN support_mailboxes sm ON sm.id = support_conversations.mailbox_id").
		Joins(conversationActivityJoin).
		Where("support_conversations.workspace_id = ? AND support_conversations.id = ?", workspaceID, id)
	query = r.applyMailboxAccess(query, "support_conversations", workspaceMemberID, role)
	if err := query.Select(fmt.Sprintf(`support_conversations.*, list_activity.created_at AS list_last_activity_at,
		(SELECT COUNT(*)
		 FROM support_messages unread_messages
		 WHERE unread_messages.conversation_id = support_conversations.id
		   AND unread_messages.deleted_at IS NULL
		   AND unread_messages.is_internal = false
		   AND unread_messages.sender_type = 'customer'
		   AND unread_messages.message_type = 'reply'
		   AND unread_messages.system_event_type IS NULL
		   AND unread_messages.created_at > COALESCE(support_conversations.team_last_seen_at, %s)
		) AS unread_count,
		%s AS country_code, %s AS country_name,
		sm.name AS mailbox_name, sm.handle AS mailbox_handle, sm.icon AS mailbox_icon`,
		r.epochExpr(),
		r.latestSessionCountryExpr("country_code", "support_conversations"),
		r.latestSessionCountryExpr("country_name", "support_conversations"),
	)).First(&conversation).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get conversation: %w", err)
	}
	if err := LoadSupportMailboxAIPolicy(r.db.WithContext(ctx), &conversation); err != nil {
		return nil, err
	}
	return &conversation, nil
}

// GetByIDForUser returns the same authorized detail with the requesting
// agent's personal read state and materialized conversation projections.
func (r *SupportConversationRepository) GetByIDForUser(ctx context.Context, workspaceID, id, userID, workspaceMemberID, role string) (*model.SupportConversation, error) {
	var conversation model.SupportConversation
	query := r.db.WithContext(ctx).
		Table("support_conversations").
		Joins("LEFT JOIN support_mailboxes sm ON sm.id = support_conversations.mailbox_id").
		Joins(conversationActivityJoin).
		Joins("LEFT JOIN support_conversation_user_states scus ON scus.conversation_id = support_conversations.id AND scus.user_id = ?", nullableSupportUserID(userID)).
		Where("support_conversations.workspace_id = ? AND support_conversations.id = ?", workspaceID, id)
	useRolloutV2, err := r.isInboxRolloutV2(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	query = r.applyMailboxAccess(query, "support_conversations", workspaceMemberID, role)
	if err := query.Select(r.conversationListProjectionSelect(useRolloutV2)).First(&conversation).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get conversation for user: %w", err)
	}
	if strings.TrimSpace(userID) == "" {
		conversation.UnreadCount = 0
		conversation.PersonalStateVersion = 0
	}
	return &conversation, nil
}

// Create creates a new conversation with auto-allocated display_id.
func (r *SupportConversationRepository) Create(ctx context.Context, conversation *model.SupportConversation) error {
	return r.CreateWithOpeningNote(ctx, conversation, nil)
}

// CreateWithOpeningNote commits a staff-created ticket and its source note together.
func (r *SupportConversationRepository) CreateWithOpeningNote(ctx context.Context, conversation *model.SupportConversation, note *model.SupportMessage) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Advisory lock on workspace to prevent duplicate display_id under concurrency.
		r.maybeAcquireWorkspaceDisplayIDLock(tx, conversation.WorkspaceID)

		var maxDisplayID int
		tx.Model(&model.SupportConversation{}).Where("workspace_id = ?", conversation.WorkspaceID).
			Select("COALESCE(MAX(display_id), 0)").Scan(&maxDisplayID)
		conversation.DisplayID = maxDisplayID + 1

		if err := tx.Create(conversation).Error; err != nil {
			return fmt.Errorf("create conversation: %w", err)
		}
		if note != nil {
			note.WorkspaceID, note.ConversationID = conversation.WorkspaceID, conversation.ID
			return NewSupportMessageRepository(tx).Create(ctx, note)
		}
		return nil
	})
}

// Update saves a conversation.
func (r *SupportConversationRepository) Update(ctx context.Context, conversation *model.SupportConversation) error {
	if conversation.Status == "resolved" || conversation.Status == "closed" || conversation.Status == "spam" {
		conversation.DelayedTeamReplySentFor = conversation.AIEscalatedAt
	}
	// A pre-takeover snapshot must never restore old ownership/control fields.
	result := r.db.WithContext(ctx).Model(conversation).Where("workspace_id = ? AND ai_control_version = ? AND merged_into_id IS NULL", conversation.WorkspaceID, conversation.AIControlVersion).Select("*").Updates(conversation)
	if result.Error != nil {
		return fmt.Errorf("update conversation: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrSupportAIControlConflict
	}
	return nil
}

// ClearLinkedTask clears the conversation's main task when it is taskID, and
// reports whether it did.
func (r *SupportConversationRepository) ClearLinkedTask(ctx context.Context, workspaceID, conversationID, taskID string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("id = ? AND workspace_id = ? AND linked_task_id = ?", conversationID, workspaceID, taskID).
		Update("linked_task_id", nil)
	if result.Error != nil {
		return false, fmt.Errorf("clear linked task: %w", result.Error)
	}
	return result.RowsAffected > 0, nil
}

// UpdateFields updates specific fields on a conversation by ID and workspace.
func (r *SupportConversationRepository) UpdateFields(ctx context.Context, workspaceID, conversationID string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	// Legacy channel-policy and email takeover paths also revoke prior runs.
	if _, changesOwnership := fields["human_takeover"]; changesOwnership {
		fields = maps.Clone(fields)
		fields["ai_control_version"] = gorm.Expr("ai_control_version + 1")
		fields["ai_active_run_id"] = nil
	}

	if status, ok := fields["status"].(string); ok && !model.IsSupportWaitingStatus(status) {
		fields = maps.Clone(fields)
		fields["waiting_since"] = nil
	}
	if status, ok := fields["status"].(string); ok && (status == "resolved" || status == "closed" || status == "spam") {
		fields = maps.Clone(fields)
		fields["delayed_team_reply_sent_for"] = gorm.Expr("ai_escalated_at")
	}

	result := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("id = ? AND workspace_id = ? AND merged_into_id IS NULL", conversationID, workspaceID).Updates(fields)
	if result.Error != nil {
		return fmt.Errorf("update conversation fields: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		// A caller may add an optimistic AI-control predicate. A stale snapshot
		// remains an intentional no-op; only an actual source is read-only.
		var count int64
		if err := r.db.Session(&gorm.Session{NewDB: true}).WithContext(ctx).Model(&model.SupportConversation{}).Where("id = ? AND workspace_id = ? AND merged_into_id IS NOT NULL", conversationID, workspaceID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrSupportMerged
		}
	}
	return nil
}

// UpdateSubject updates only the subject of a conversation.
func (r *SupportConversationRepository) UpdateSubject(ctx context.Context, id, subject string) error {
	result := r.db.WithContext(ctx).Model(&model.SupportConversation{}).Where("id = ? AND merged_into_id IS NULL", id).Update("subject", subject)
	if err := result.Error; err != nil {
		return fmt.Errorf("update conversation subject: %w", err)
	}
	if result.RowsAffected == 0 {
		return ErrSupportMerged
	}
	return nil
}

// ListConversationIDsWithMentions returns conversation IDs where the given user was mentioned in internal notes.
func (r *SupportConversationRepository) ListConversationIDsWithMentions(ctx context.Context, workspaceID, userID string) ([]string, error) {
	filterJSON, _ := json.Marshal(map[string][]string{"mentioned_user_ids": {userID}})
	var ids []string
	if err := r.db.WithContext(ctx).
		Table("support_messages").
		Where("workspace_id = ? AND deleted_at IS NULL AND is_internal = true AND metadata::jsonb @> ?::jsonb", workspaceID, string(filterJSON)).
		Distinct().
		Pluck("conversation_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list conversations with mentions: %w", err)
	}
	return ids, nil
}

// ListByIDs returns conversations by ID for a workspace.
func (r *SupportConversationRepository) ListByIDs(ctx context.Context, workspaceID string, ids []string, workspaceMemberID, role string) ([]model.SupportConversation, error) {
	if len(ids) == 0 {
		return []model.SupportConversation{}, nil
	}

	var conversations []model.SupportConversation
	query := r.db.WithContext(ctx).
		Table("support_conversations").
		Joins("LEFT JOIN support_mailboxes sm ON sm.id = support_conversations.mailbox_id").
		Joins(conversationActivityJoin).
		Where("support_conversations.workspace_id = ? AND support_conversations.id IN ?", workspaceID, ids)
	query = r.applyMailboxAccess(query, "support_conversations", workspaceMemberID, role)
	if err := query.
		Select(fmt.Sprintf("support_conversations.*, list_activity.created_at AS list_last_activity_at, %s AS country_code, %s AS country_name, sm.name AS mailbox_name, sm.handle AS mailbox_handle, sm.icon AS mailbox_icon",
			r.latestSessionCountryExpr("country_code", "support_conversations"),
			r.latestSessionCountryExpr("country_name", "support_conversations"),
		)).
		Order("support_conversations.updated_at DESC").
		Find(&conversations).Error; err != nil {
		return nil, fmt.Errorf("list conversations by ids: %w", err)
	}
	return conversations, nil
}

func (r *SupportConversationRepository) ListTitlesByIDs(ctx context.Context, workspaceID string, ids []string) ([]model.SupportConversation, error) {
	if len(ids) == 0 {
		return []model.SupportConversation{}, nil
	}
	var conversations []model.SupportConversation
	query := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Select("id", "subject").
		Where("workspace_id = ? AND id IN ?", workspaceID, ids)
	if actor := authorization.GetActor(ctx); actor != nil {
		query = r.applyMailboxAccess(query, "support_conversations", actor.WorkspaceMemberID, actor.Role)
	}
	if err := query.Find(&conversations).Error; err != nil {
		return nil, fmt.Errorf("list support conversation titles by ids: %w", err)
	}
	return conversations, nil
}

// ListByLinkedTaskIDs returns conversations linked to any of the provided tasks.
func (r *SupportConversationRepository) ListByLinkedTaskIDs(ctx context.Context, workspaceID string, taskIDs []string) ([]model.SupportConversation, error) {
	if len(taskIDs) == 0 {
		return []model.SupportConversation{}, nil
	}

	var conversations []model.SupportConversation
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND linked_task_id IN ?", workspaceID, taskIDs).
		Order("updated_at DESC").
		Find(&conversations).Error; err != nil {
		return nil, fmt.Errorf("list conversations by linked tasks: %w", err)
	}
	return conversations, nil
}

// ListByContact returns conversations linked to a CRM contact.
func (r *SupportConversationRepository) ListByContact(ctx context.Context, workspaceID, contactID, status, search string, pagination model.PMPagination) ([]model.SupportConversation, int64, error) {
	query := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("workspace_id = ? AND crm_contact_id = ?", workspaceID, contactID)
	if trimmed := strings.TrimSpace(status); trimmed != "" && trimmed != "all" {
		query = query.Where("status = ?", trimmed)
	}
	if trimmed := strings.TrimSpace(search); trimmed != "" {
		query = query.Where("LOWER(subject) LIKE ?", "%"+strings.ToLower(trimmed)+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count contact conversations: %w", err)
	}

	page := pagination.Page
	perPage := pagination.PerPage
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 50
	}
	offset := (page - 1) * perPage

	var conversations []model.SupportConversation
	if err := query.Order("created_at DESC").Offset(offset).Limit(perPage).Find(&conversations).Error; err != nil {
		return nil, 0, fmt.Errorf("list contact conversations: %w", err)
	}
	return conversations, total, nil
}

// ListByCompany returns conversations linked directly to a company or to one of its contacts.
func (r *SupportConversationRepository) ListByCompany(ctx context.Context, workspaceID, companyID, status, search string, pagination model.PMPagination) ([]model.SupportConversation, int64, error) {
	query := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("support_conversations.workspace_id = ?", workspaceID).
		Where(`(
			support_conversations.crm_company_id = ?
			OR support_conversations.crm_contact_id IN (
				SELECT CASE WHEN ca.from_object_type = 'contact' THEN ca.from_object_id ELSE ca.to_object_id END
				FROM crm_associations ca WHERE ca.workspace_id = support_conversations.workspace_id
				  AND ((ca.from_object_type = 'contact' AND ca.to_object_type = 'company' AND ca.to_object_id = ?)
				    OR (ca.to_object_type = 'contact' AND ca.from_object_type = 'company' AND ca.from_object_id = ?))
			)
			OR EXISTS (
				SELECT 1 FROM crm_associations sa WHERE sa.workspace_id = support_conversations.workspace_id
				  AND ((sa.from_object_type = 'support_conversation' AND sa.from_object_id = support_conversations.id AND sa.to_object_type = 'company' AND sa.to_object_id = ?)
				    OR (sa.to_object_type = 'support_conversation' AND sa.to_object_id = support_conversations.id AND sa.from_object_type = 'company' AND sa.from_object_id = ?))
			)
		)`, companyID, companyID, companyID, companyID, companyID)
	if trimmed := strings.TrimSpace(status); trimmed != "" && trimmed != "all" {
		query = query.Where("support_conversations.status = ?", trimmed)
	}
	if trimmed := strings.TrimSpace(search); trimmed != "" {
		query = query.Where("LOWER(support_conversations.subject) LIKE ?", "%"+strings.ToLower(trimmed)+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count company conversations: %w", err)
	}
	page, perPage := pagination.Page, pagination.PerPage
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 50
	}
	if perPage > 100 {
		perPage = 100
	}
	var conversations []model.SupportConversation
	if err := query.Order("support_conversations.updated_at DESC").Offset((page - 1) * perPage).Limit(perPage).Find(&conversations).Error; err != nil {
		return nil, 0, fmt.Errorf("list company conversations: %w", err)
	}
	return conversations, total, nil
}

// ListByAnonymousID returns conversations for a visitor by anonymous_id.
func (r *SupportConversationRepository) ListByAnonymousID(ctx context.Context, workspaceID, anonymousID string) ([]model.SupportConversation, error) {
	var conversations []model.SupportConversation
	visibleSM := supportChatDeliveryVisibleSQL(r.db, "sm")
	mergePublicTextSM := supportMetadataValueSQL(r.db, "sm", "merge_public_text")
	epochExpr := r.epochExpr()
	// Split direct conversation messages and merge-shared messages into separate
	// index-friendly lookups instead of `conversation_id = sc.id OR EXISTS (...)`,
	// which prevents PostgreSQL from using idx_support_messages_conversation_created_id
	// and forces repeated ~30k-row scans + LLVM JIT per widget load.
	unreadCountExpr := fmt.Sprintf(`(
		(SELECT COUNT(*)
			FROM support_messages sm
			WHERE sm.conversation_id = support_conversations.id
			  AND sm.deleted_at IS NULL
			  AND sm.is_internal = false AND %s
			  AND sm.sender_type IN ('user', 'agent', 'ai')
			  AND sm.message_type = 'reply'
			  AND sm.system_event_type IS NULL
			  AND sm.created_at > COALESCE(support_conversations.contact_last_seen_at, %s)
		) +
		(SELECT COUNT(DISTINCT sm.id)
			FROM support_merge_messages g
			JOIN support_messages sm
			  ON sm.id = g.message_id AND sm.workspace_id = g.workspace_id
			WHERE g.workspace_id = support_conversations.workspace_id
			  AND g.conversation_id = support_conversations.id
			  AND sm.conversation_id <> support_conversations.id
			  AND sm.deleted_at IS NULL
			  AND sm.is_internal = false AND %s
			  AND sm.sender_type IN ('user', 'agent', 'ai')
			  AND sm.message_type = 'reply'
			  AND sm.system_event_type IS NULL
			  AND sm.created_at > COALESCE(support_conversations.contact_last_seen_at, %s)
		)
	) AS unread_count`, visibleSM, epochExpr, visibleSM, epochExpr)

	q := r.db.WithContext(ctx).
		Where("support_conversations.workspace_id = ? AND support_conversations.anonymous_id = ?", workspaceID, anonymousID).
		Order("support_conversations.updated_at DESC")
	if r.db.Dialector.Name() == "postgres" {
		q = q.Joins(fmt.Sprintf(`LEFT JOIN LATERAL (
			(SELECT COALESCE(%s, sm.content) AS body, sm.created_at
				FROM support_messages sm
				WHERE sm.conversation_id = support_conversations.id
				  AND sm.deleted_at IS NULL
				  AND sm.is_internal = false
				  AND sm.message_type = 'reply'
				  AND sm.system_event_type IS NULL
				  AND %s
				ORDER BY sm.created_at DESC LIMIT 1)
			UNION ALL
			(SELECT COALESCE(%s, sm.content) AS body, sm.created_at
				FROM support_merge_messages g
				JOIN support_messages sm
				  ON sm.id = g.message_id AND sm.workspace_id = g.workspace_id
				WHERE g.workspace_id = support_conversations.workspace_id
				  AND g.conversation_id = support_conversations.id
				  AND sm.deleted_at IS NULL
				  AND sm.is_internal = false
				  AND sm.message_type = 'reply'
				  AND sm.system_event_type IS NULL
				  AND %s
				ORDER BY sm.created_at DESC LIMIT 1)
			ORDER BY created_at DESC LIMIT 1
		) AS last_visible_msg ON TRUE`, mergePublicTextSM, visibleSM, mergePublicTextSM, visibleSM)).
			Select(`support_conversations.*, last_visible_msg.body AS last_message, ` + unreadCountExpr)
	} else {
		q = q.Select(`support_conversations.*,
		(SELECT COALESCE(` + supportMetadataValueSQL(r.db, "support_messages", "merge_public_text") + `, content) FROM support_messages WHERE (support_messages.conversation_id = support_conversations.id OR EXISTS (SELECT 1 FROM support_merge_messages g WHERE g.workspace_id = support_messages.workspace_id AND g.conversation_id = support_conversations.id AND g.message_id = support_messages.id)) AND support_messages.deleted_at IS NULL AND support_messages.is_internal = false AND support_messages.message_type = 'reply' AND support_messages.system_event_type IS NULL AND ` + supportChatDeliveryVisibleSQL(r.db, "support_messages") + ` ORDER BY created_at DESC LIMIT 1) AS last_message,
		` + unreadCountExpr)
	}
	if err := q.Find(&conversations).Error; err != nil {
		return nil, fmt.Errorf("list conversations by anonymous_id: %w", err)
	}
	for i := range conversations {
		// Staff list projections may include email-only replies or internal notes.
		// The widget's safe public preview is computed independently above.
		conversations[i].ListLastMessagePreview = conversations[i].LastMessage
		conversations[i].ListLastMessageID = nil
		conversations[i].ListLastMessageAt = nil
		conversations[i].ListLastMessageIsInternal = false
		conversations[i].LastPublicMessageID = nil
		conversations[i].LastPublicMessageAt = nil
		conversations[i].LastPublicSenderType = nil
		conversations[i].LastPublicSenderDisplayName = nil
		if conversations[i].LastMessage == nil {
			continue
		}
		cleaned := cleanMessageSnippet(*conversations[i].LastMessage, 100)
		conversations[i].LastMessage = &cleaned
	}
	return conversations, nil
}

// MarkInternalRead advances team_last_seen_at to the latest readable customer message.
// Uses raw SQL to avoid GORM's autoUpdateTime touching updated_at (which would re-sort the conversation).
func (r *SupportConversationRepository) MarkInternalRead(ctx context.Context, conversationID string) error {
	result := r.db.WithContext(ctx).Exec(fmt.Sprintf(`
		UPDATE support_conversations
		SET team_last_seen_at = (
			SELECT MAX(read_messages.created_at)
			FROM support_messages read_messages
			WHERE read_messages.conversation_id = support_conversations.id
			  AND read_messages.deleted_at IS NULL
			  AND read_messages.is_internal = false
			  AND read_messages.sender_type = 'customer'
			  AND read_messages.message_type = 'reply'
			  AND read_messages.system_event_type IS NULL
		)
		WHERE id = ?
		  AND EXISTS (
			SELECT 1 FROM support_messages sm
			WHERE sm.conversation_id = support_conversations.id
			  AND sm.deleted_at IS NULL
			  AND sm.is_internal = false
			  AND sm.sender_type = 'customer'
			  AND sm.message_type = 'reply'
			  AND sm.system_event_type IS NULL
			  AND sm.created_at > COALESCE(support_conversations.team_last_seen_at, %s)
		  )
	`, r.epochExpr()), conversationID)
	if result.Error != nil {
		return fmt.Errorf("mark internal read: %w", result.Error)
	}
	return nil
}

// MarkUnread resets team_last_seen_at to epoch so the conversation appears unread again.
// Uses raw SQL to avoid GORM's autoUpdateTime touching updated_at.
func (r *SupportConversationRepository) MarkUnread(ctx context.Context, conversationID string) error {
	result := r.db.WithContext(ctx).Exec(fmt.Sprintf(`
		UPDATE support_conversations
		SET team_last_seen_at = %s
		WHERE id = ?
	`, r.epochExpr()), conversationID)
	if result.Error != nil {
		return fmt.Errorf("mark unread: %w", result.Error)
	}
	return nil
}

// Delete permanently removes a conversation and its messages.
func (r *SupportConversationRepository) Delete(ctx context.Context, workspaceID, conversationID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockSupportRouting(tx, workspaceID); err != nil {
			return err
		}
		var active int64
		if err := tx.Model(&model.SupportConversationMerge{}).Where("workspace_id = ? AND (source_id = ? OR target_id = ?) AND ended_at IS NULL", workspaceID, conversationID, conversationID).Count(&active).Error; err != nil {
			return err
		}
		if active > 0 {
			return fmt.Errorf("unmerge this conversation before deleting it")
		}
		if err := tx.Where("workspace_id = ? AND (conversation_id = ? OR message_id IN (SELECT id FROM support_messages WHERE workspace_id = ? AND conversation_id = ?))", workspaceID, conversationID, workspaceID, conversationID).Delete(&model.SupportMergeMessage{}).Error; err != nil {
			return err
		}

		// Explicit conversation deletion remains available after anonymization.
		// Remove the parent first so message cleanup cannot resurrect projections
		// on a read-only conversation. Everything still commits atomically.
		var conversation model.SupportConversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id = ? AND id = ?", workspaceID, conversationID).Find(&conversation).Error; err != nil {
			return err
		}
		// A provider customer known only from this conversation is forgotten
		// with it; one linked to a contact or with other conversations stays.
		var identityIDs []string
		if conversation.ChannelIdentityID != nil {
			if err := tx.Model(&model.SupportChannelIdentity{}).
				Where("workspace_id = ? AND id = ? AND crm_contact_id IS NULL", workspaceID, *conversation.ChannelIdentityID).
				Where("NOT EXISTS (SELECT 1 FROM support_conversations c WHERE c.channel_identity_id = support_channel_identities.id AND c.id <> ?)", conversationID).
				Pluck("id", &identityIDs).Error; err != nil {
				return err
			}
		}
		if conversation.ChannelAccountID != nil {
			if err := eraseChannelPersonTx(tx, workspaceID, []string{conversationID}, identityIDs); err != nil {
				return err
			}
		}
		if conversation.AnonymizedAt != nil {
			if err := tx.Where("workspace_id = ? AND id = ?", workspaceID, conversationID).Delete(&model.SupportConversation{}).Error; err != nil {
				return fmt.Errorf("delete anonymized conversation: %w", err)
			}
		}

		if err := tx.Where("workspace_id = ? AND conversation_id = ?", workspaceID, conversationID).Delete(&model.SupportMessage{}).Error; err != nil {
			return fmt.Errorf("delete conversation messages: %w", err)
		}
		if err := tx.Where("workspace_id = ? AND id = ?", workspaceID, conversationID).Delete(&model.SupportConversation{}).Error; err != nil {
			return fmt.Errorf("delete conversation: %w", err)
		}
		return nil
	})
}

// MarkContactRead sets contact_last_seen_at = NOW() if unread messages exist beyond the current cursor.
// Uses raw SQL to avoid GORM's autoUpdateTime touching updated_at (which would re-sort the conversation).
func (r *SupportConversationRepository) MarkContactRead(ctx context.Context, conversationID string) error {
	visibleSM := supportChatDeliveryVisibleSQL(r.db, "sm")
	epochExpr := r.epochExpr()
	result := r.db.WithContext(ctx).Exec(fmt.Sprintf(`
		UPDATE support_conversations
		SET contact_last_seen_at = %s
		WHERE id = ?
		  AND (
			EXISTS (
				SELECT 1 FROM support_messages sm
				WHERE sm.conversation_id = support_conversations.id
				  AND sm.deleted_at IS NULL
				  AND sm.is_internal = false AND %s
				  AND sm.sender_type IN ('user', 'agent', 'ai')
				  AND sm.message_type = 'reply'
				  AND sm.created_at > COALESCE(support_conversations.contact_last_seen_at, %s)
			)
			OR EXISTS (
				SELECT 1 FROM support_merge_messages g
				JOIN support_messages sm
				  ON sm.id = g.message_id AND sm.workspace_id = g.workspace_id
				WHERE g.workspace_id = support_conversations.workspace_id
				  AND g.conversation_id = support_conversations.id
				  AND sm.deleted_at IS NULL
				  AND sm.is_internal = false AND %s
				  AND sm.sender_type IN ('user', 'agent', 'ai')
				  AND sm.message_type = 'reply'
				  AND sm.created_at > COALESCE(support_conversations.contact_last_seen_at, %s)
			)
		  )
	`, r.nowExpr(), visibleSM, epochExpr, visibleSM, epochExpr), conversationID)
	if result.Error != nil {
		return fmt.Errorf("mark contact read: %w", result.Error)
	}
	return nil
}

// GetUnreadStats returns aggregate unread conversation counts for an accessible inbox scope.
func (r *SupportConversationRepository) GetUnreadStats(ctx context.Context, workspaceID, userID, workspaceMemberID, role string, mailboxID *string) (model.UnreadStats, error) {
	if stats, enabled, err := r.getUnreadStatsFromCoreBuckets(ctx, workspaceID, userID, workspaceMemberID, role, mailboxID); err != nil {
		return model.UnreadStats{}, err
	} else if enabled {
		return stats, nil
	}
	if r.db.Dialector.Name() == "postgres" {
		return r.getLegacyUnreadStats(ctx, workspaceID, userID, workspaceMemberID, role, mailboxID)
	}

	var stats model.UnreadStats
	humanInboxCondition := conversationHumanInboxCondition("sc")
	aiActiveCondition := "sc.snoozed_until IS NULL AND " + conversationAIActiveCondition("sc")
	supportUnreadScopeCondition := `NOT (` + conversationResolvedByAICondition("sc") + `)`
	mineCondition := humanInboxCondition + `
		AND COALESCE(personal_state.relevance_mask, 0) <> 0`
	unreadCondition := `sc.snoozed_until IS NULL AND (COALESCE(personal_state.unread_customer_message_count, 0) > 0 OR COALESCE(personal_state.manually_unread, false))`
	baseQuery := fmt.Sprintf(`
		SELECT
			COUNT(*) FILTER (
				WHERE %s
				  AND %s
			) AS inbox,
			COUNT(*) FILTER (
				WHERE %s
				  AND %s
			) AS mine,
			COUNT(*) FILTER (
				WHERE %s
				  AND `+conversationWaitingCondition("sc")+`
			) AS waiting,
			COUNT(*) FILTER (
				WHERE %s
				  AND %s
			) AS ai_active,
			COUNT(*) FILTER (
				WHERE %s
				  AND %s
			) AS total,
			COUNT(*) FILTER (
				WHERE %s
				  AND %s
			) AS my_inbox,
			COUNT(*) FILTER (
				WHERE %s
				  AND %s
				  AND sc.assigned_agent_id IS NULL
				  AND sc.assigned_user_id IS NULL
			) AS unassigned,
			COUNT(*) FILTER (
				WHERE %s
			) AS inbox_total,
			COUNT(*) FILTER (
				WHERE %s
			) AS mine_total,
			COUNT(*) FILTER (
				WHERE `+conversationWaitingCondition("sc")+`
			) AS waiting_total,
			COUNT(sc.snoozed_until) AS snoozed_total,
			COUNT(*) FILTER (
				WHERE %s
			) AS ai_active_total,
			COUNT(*) FILTER (
				WHERE sc.needs_human_reply AND %s
			) AS inbox_needs_human_reply,
			COUNT(*) FILTER (
				WHERE sc.needs_human_reply AND %s
			) AS mine_needs_human_reply,
			COUNT(*) FILTER (
				WHERE sc.needs_human_reply AND `+conversationWaitingCondition("sc")+`
			) AS waiting_needs_human_reply,
			COUNT(*) FILTER (
				WHERE sc.needs_human_reply AND %s
			) AS ai_active_needs_human_reply
		FROM support_conversations sc
		LEFT JOIN support_conversation_user_states personal_state
		  ON personal_state.conversation_id = sc.id
		 AND personal_state.workspace_id = sc.workspace_id
		 AND personal_state.user_id = ?
		WHERE sc.workspace_id = ?
		  AND sc.merged_into_id IS NULL
		  AND sc.status NOT IN ('resolved', 'spam')
	`, unreadCondition, humanInboxCondition, unreadCondition, mineCondition, unreadCondition, unreadCondition, aiActiveCondition, unreadCondition, supportUnreadScopeCondition, unreadCondition, mineCondition, unreadCondition, humanInboxCondition, humanInboxCondition, mineCondition, aiActiveCondition, humanInboxCondition, mineCondition, aiActiveCondition)

	args := []any{userID, workspaceID}
	if mailboxID != nil {
		if *mailboxID == "" {
			baseQuery += " AND sc.mailbox_id IS NULL"
		} else {
			baseQuery += " AND sc.mailbox_id = ?"
			args = append(args, *mailboxID)
		}
	}
	if !isElevatedSupportRole(role) {
		baseQuery += ` AND (
			sc.mailbox_id IS NULL
			OR sc.mailbox_id IN (
				SELECT sm.id
				FROM support_mailboxes sm
				WHERE sm.active = true
				  AND ` + supportMailboxAccessCondition("sm") + `
			)
		)`
		args = append(args, workspaceMemberID, workspaceMemberID)
	}

	err := r.db.WithContext(ctx).Raw(baseQuery, args...).Scan(&stats).Error
	if err != nil {
		return stats, fmt.Errorf("get unread stats: %w", err)
	}
	return stats, nil
}

func (r *SupportConversationRepository) getLegacyUnreadStats(ctx context.Context, workspaceID, userID, workspaceMemberID, role string, mailboxID *string) (model.UnreadStats, error) {
	var stats model.UnreadStats
	humanInboxCondition := conversationHumanInboxCondition("sc")
	aiActiveCondition := "sc.snoozed_until IS NULL AND " + conversationAIActiveCondition("sc")
	waitingCondition := conversationWaitingCondition("sc")
	supportUnreadScopeCondition := `NOT (` + conversationResolvedByAICondition("sc") + `)`
	mentionCondition, mentionArgs := r.mentionExistsCondition("sc", userID)
	mineCondition := humanInboxCondition + ` AND (
		sc.assigned_user_id = ? OR sc.opened_by_user_id = ? OR ` + mentionCondition + `)`
	unreadCondition := fmt.Sprintf(`sc.snoozed_until IS NULL AND EXISTS (
		SELECT 1 FROM support_messages unread_message
		WHERE unread_message.conversation_id = sc.id
		  AND unread_message.deleted_at IS NULL
		  AND unread_message.system_event_type IS NULL
		  AND unread_message.is_internal = FALSE
		  AND unread_message.sender_type = 'customer'
		  AND unread_message.message_type = 'reply'
		  AND unread_message.created_at > COALESCE(sc.team_last_seen_at, %s)
	)`, r.epochExpr())

	whereClauses := `sc.workspace_id = ? AND sc.merged_into_id IS NULL
		  AND sc.status NOT IN ('resolved', 'spam')`
	args := make([]any, 0, 10)
	args = append(args, userID, userID)
	args = append(args, mentionArgs...)
	args = append(args, workspaceID)
	if mailboxID != nil {
		if strings.TrimSpace(*mailboxID) == "" {
			whereClauses += " AND sc.mailbox_id IS NULL"
		} else {
			whereClauses += " AND sc.mailbox_id = ?"
			args = append(args, strings.TrimSpace(*mailboxID))
		}
	}
	if !isElevatedSupportRole(role) {
		whereClauses += ` AND (sc.mailbox_id IS NULL OR sc.mailbox_id IN (
			SELECT mailbox.id FROM support_mailboxes mailbox
			WHERE mailbox.active = TRUE AND ` + supportMailboxAccessCondition("mailbox") + `))`
		args = append(args, workspaceMemberID, workspaceMemberID)
	}

	// Evaluate has_unread and is_mine once per conversation in a CTE instead of
	// repeating the correlated EXISTS subqueries 7x / 4x in the outer SELECT list.
	query := fmt.Sprintf(`
		WITH scoped AS (
			SELECT
				sc.assigned_agent_id,
				sc.assigned_user_id,
				sc.needs_human_reply,
				sc.snoozed_until,
				(%s) AS is_human_inbox,
				(%s) AS is_ai_active,
				(%s) AS is_waiting,
				(%s) AS is_support_scope,
				(%s) AS is_mine,
				(%s) AS has_unread
			FROM support_conversations sc
			WHERE %s
		)
		SELECT
			COUNT(*) FILTER (WHERE has_unread AND is_human_inbox) AS inbox,
			COUNT(*) FILTER (WHERE has_unread AND is_mine) AS mine,
			COUNT(*) FILTER (WHERE has_unread AND is_waiting) AS waiting,
			COUNT(*) FILTER (WHERE has_unread AND is_ai_active) AS ai_active,
			COUNT(*) FILTER (WHERE has_unread AND is_support_scope) AS total,
			COUNT(*) FILTER (WHERE has_unread AND is_mine) AS my_inbox,
			COUNT(*) FILTER (WHERE has_unread AND is_human_inbox AND assigned_agent_id IS NULL AND assigned_user_id IS NULL) AS unassigned,
			COUNT(*) FILTER (WHERE is_human_inbox) AS inbox_total,
			COUNT(*) FILTER (WHERE is_mine) AS mine_total,
			COUNT(*) FILTER (WHERE is_waiting) AS waiting_total,
			COUNT(snoozed_until) AS snoozed_total,
			COUNT(*) FILTER (WHERE is_ai_active) AS ai_active_total,
			COUNT(*) FILTER (WHERE needs_human_reply AND is_human_inbox) AS inbox_needs_human_reply,
			COUNT(*) FILTER (WHERE needs_human_reply AND is_mine) AS mine_needs_human_reply,
			COUNT(*) FILTER (WHERE needs_human_reply AND is_waiting) AS waiting_needs_human_reply,
			COUNT(*) FILTER (WHERE needs_human_reply AND is_ai_active) AS ai_active_needs_human_reply
		FROM scoped
	`, humanInboxCondition, aiActiveCondition, waitingCondition, supportUnreadScopeCondition, mineCondition, unreadCondition, whereClauses)

	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&stats).Error; err != nil {
		return stats, fmt.Errorf("get legacy unread stats: %w", err)
	}
	return stats, nil
}

// getUnreadStatsFromCoreBuckets is the constant-work V2 counter read. The
// workspace rollout row is the cutover boundary: legacy and shadow modes keep
// returning the exact legacy aggregate while operators reconcile projections.
func (r *SupportConversationRepository) getUnreadStatsFromCoreBuckets(
	ctx context.Context,
	workspaceID, userID, workspaceMemberID, role string,
	mailboxID *string,
) (model.UnreadStats, bool, error) {
	var stats model.UnreadStats
	if r.db.Dialector.Name() != "postgres" {
		return stats, false, nil
	}
	useRolloutV2, err := r.isInboxRolloutV2(ctx, workspaceID)
	if err != nil {
		return stats, false, err
	}
	if !useRolloutV2 {
		return stats, false, nil
	}

	query := `
		SELECT
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'inbox'), 0) AS inbox,
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'mine'), 0) AS mine,
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'waiting'), 0) AS waiting,
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'ai_active'), 0) AS ai_active,
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'support'), 0) AS total,
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'mine'), 0) AS my_inbox,
			COALESCE(SUM(unread_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'unassigned'), 0) AS unassigned,
			COALESCE(SUM(total_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'inbox'), 0) AS inbox_total,
			COALESCE(SUM(total_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'mine'), 0) AS mine_total,
			COALESCE(SUM(total_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'waiting'), 0) AS waiting_total,
			COALESCE(SUM(total_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'snoozed'), 0) AS snoozed_total,
			COALESCE(SUM(total_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'ai_active'), 0) AS ai_active_total,
			COALESCE(SUM(needs_human_reply_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'inbox'), 0) AS inbox_needs_human_reply,
			COALESCE(SUM(needs_human_reply_count) FILTER (WHERE audience_type = 'user' AND bucket_id = 'mine'), 0) AS mine_needs_human_reply,
			COALESCE(SUM(needs_human_reply_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'waiting'), 0) AS waiting_needs_human_reply,
			COALESCE(SUM(needs_human_reply_count) FILTER (WHERE audience_type = 'shared' AND bucket_id = 'ai_active'), 0) AS ai_active_needs_human_reply
		FROM support_inbox_counter_buckets bucket
		WHERE bucket.workspace_id = ?
		  AND bucket.bucket_type = 'core'
		  AND ((bucket.audience_type = 'shared' AND bucket.audience_id = 'shared')
		       OR (bucket.audience_type = 'user' AND bucket.audience_id = ?))`
	args := []any{workspaceID, userID}
	if mailboxID != nil {
		scope := strings.TrimSpace(*mailboxID)
		if scope == "" {
			scope = "shared"
		}
		query += " AND bucket.mailbox_scope_id = ?"
		args = append(args, scope)
	} else if !isElevatedSupportRole(role) {
		query += ` AND (
			bucket.mailbox_scope_id = 'shared'
			OR bucket.mailbox_scope_id IN (
				SELECT mailbox.id::TEXT
				FROM support_mailboxes mailbox
				WHERE mailbox.workspace_id = ?
				  AND mailbox.active = TRUE
				  AND ` + supportMailboxAccessCondition("mailbox") + `
			)
		)`
		args = append(args, workspaceID, workspaceMemberID, workspaceMemberID)
	}
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&stats).Error; err != nil {
		return stats, true, fmt.Errorf("get materialized unread stats: %w", err)
	}
	return stats, true, nil
}

// UsesV2SupportInboxState reports whether personal unread and materialized
// counters are authoritative for this workspace. Non-Postgres test stores run
// the V2 behavior directly because rollout tables are PostgreSQL-only.
func (r *SupportConversationRepository) UsesV2SupportInboxState(ctx context.Context, workspaceID string) (bool, error) {
	if r.db.Dialector.Name() != "postgres" {
		return true, nil
	}
	var enabled bool
	if err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM support_inbox_state_rollouts
		WHERE workspace_id = ? AND mode = 'v2'
	)`, workspaceID).Scan(&enabled).Error; err != nil {
		return false, fmt.Errorf("load support inbox state mode: %w", err)
	}
	return enabled, nil
}

func (r *SupportConversationRepository) applyMailboxScope(query *gorm.DB, alias string, mailboxID *string) *gorm.DB {
	if mailboxID == nil {
		return query
	}
	if strings.TrimSpace(*mailboxID) == "" {
		return query.Where(fmt.Sprintf("%s.mailbox_id IS NULL", alias))
	}
	return query.Where(fmt.Sprintf("%s.mailbox_id = ?", alias), strings.TrimSpace(*mailboxID))
}

func (r *SupportConversationRepository) applyMailboxAccess(query *gorm.DB, alias, workspaceMemberID, role string) *gorm.DB {
	if scope := authorization.GetSupportAgentScope(query.Statement.Context); scope != nil {
		return applySupportAgentConversationAccess(query, alias, scope)
	}
	if isElevatedSupportRole(role) {
		return query
	}
	if strings.TrimSpace(workspaceMemberID) == "" {
		return query.Where("1 = 0")
	}
	return query.Where(fmt.Sprintf(`
		(
			%s.mailbox_id IS NULL
			OR %s.mailbox_id IN (
				SELECT sm.id
				FROM support_mailboxes sm
				WHERE sm.active = true
				  AND `+supportMailboxAccessCondition("sm")+`
			)
		)
	`, alias, alias), workspaceMemberID, workspaceMemberID)
}

// UpdateIdentityByAnonymousID batch-updates all anonymous conversations for a visitor
// with the provided email, name, and CRM contact ID. Returns the IDs of updated conversations.
func (r *SupportConversationRepository) UpdateIdentityByAnonymousID(ctx context.Context, workspaceID, anonymousID, email, name string, crmContactID *string) ([]string, error) {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" {
		return nil, nil
	}

	updates := map[string]interface{}{
		"customer_email": email,
	}
	if strings.TrimSpace(name) != "" {
		updates["customer_name"] = name
	}
	if crmContactID != nil {
		updates["crm_contact_id"] = gorm.Expr("COALESCE(crm_contact_id, ?)", *crmContactID)
	}

	query := r.db.WithContext(ctx).
		Model(&model.SupportConversation{}).
		Where(
			"workspace_id = ? AND anonymous_id = ? AND (customer_email IS NULL OR customer_email = '' OR LOWER(customer_email) = ?)",
			workspaceID, anonymousID, normalizedEmail,
		)

	// First, get the IDs of conversations that will be updated
	var ids []string
	if err := r.db.WithContext(ctx).
		Model(&model.SupportConversation{}).
		Where(
			"workspace_id = ? AND anonymous_id = ? AND (customer_email IS NULL OR customer_email = '' OR LOWER(customer_email) = ?)",
			workspaceID, anonymousID, normalizedEmail,
		).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("find anonymous conversations: %w", err)
	}

	if len(ids) == 0 {
		return nil, nil
	}

	if err := query.UpdateColumns(updates).Error; err != nil {
		return nil, fmt.Errorf("backfill conversation identity: %w", err)
	}

	return ids, nil
}

// UpdateSessionsByAnonymousID batch-updates all anonymous sessions for a visitor
// with the provided email and name.
func (r *SupportInboxSessionRepository) UpdateSessionsByAnonymousID(ctx context.Context, workspaceID, anonymousID, email, name string) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" {
		return nil
	}

	updates := map[string]interface{}{
		"customer_email": email,
		"is_anonymous":   false,
	}
	if strings.TrimSpace(name) != "" {
		updates["customer_name"] = name
	}

	if err := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where(
			"workspace_id = ? AND anonymous_id = ? AND (is_anonymous = ? OR customer_email IS NULL OR customer_email = '' OR LOWER(customer_email) = ?)",
			workspaceID, anonymousID, true, normalizedEmail,
		).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("backfill session identity: %w", err)
	}
	return nil
}

// UpgradeIdentityProvenanceByAnonymousID records evidence for the identity just
// applied to these sessions. Replacing identity also replaces its verification.
func (r *SupportInboxSessionRepository) UpgradeIdentityProvenanceByAnonymousID(
	ctx context.Context,
	workspaceID, anonymousID, method, trust string,
	verifiedAt *time.Time,
	verifierVersion *string,
) error {
	updates := map[string]interface{}{
		"identity_method": method,
		"identity_trust":  trust,
	}
	updates["identity_verified_at"] = verifiedAt
	updates["identity_verifier_version"] = verifierVersion

	query := r.db.WithContext(ctx).Model(&model.SupportWidgetSession{}).
		Where("workspace_id = ? AND anonymous_id = ?", workspaceID, anonymousID)
	if err := query.Updates(updates).Error; err != nil {
		return fmt.Errorf("upgrade session identity provenance: %w", err)
	}
	return nil
}

// UpdateCompanyByID changes company context for one exact widget session.
func (r *SupportInboxSessionRepository) UpdateCompanyByID(ctx context.Context, workspaceID, sessionID string, companyID *string) error {
	result := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("workspace_id = ? AND id = ?", workspaceID, sessionID).
		UpdateColumn("crm_company_id", companyID)
	if result.Error != nil {
		return fmt.Errorf("update session company: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("update session company: session not found")
	}
	return nil
}

// UpdateActiveSessionsCompanyByAnonymousID updates mutable company context only
// on non-revoked, unexpired sessions and returns the sessions in that scope.
func (r *SupportInboxSessionRepository) UpdateActiveSessionsCompanyByAnonymousID(ctx context.Context, workspaceID, anonymousID, companyID string) ([]model.SupportWidgetSession, error) {
	now := time.Now()
	scope := r.db.WithContext(ctx).
		Model(&model.SupportWidgetSession{}).
		Where("workspace_id = ? AND anonymous_id = ? AND revoked_at IS NULL AND expires_at > ?", workspaceID, anonymousID, now)
	if err := scope.UpdateColumn("crm_company_id", companyID).Error; err != nil {
		return nil, fmt.Errorf("update active session company: %w", err)
	}
	var sessions []model.SupportWidgetSession
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND anonymous_id = ? AND revoked_at IS NULL AND expires_at > ?", workspaceID, anonymousID, now).
		Find(&sessions).Error; err != nil {
		return nil, fmt.Errorf("list active sessions after company update: %w", err)
	}
	return sessions, nil
}

// SetCRMCompanyIfUnset captures stable company identity without overwriting a
// conversation that already has explicit context.
func (r *SupportConversationRepository) SetCRMCompanyIfUnset(ctx context.Context, workspaceID, conversationID, companyID string) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&model.SupportConversation{}).
		Where("workspace_id = ? AND id = ? AND crm_company_id IS NULL", workspaceID, conversationID).
		UpdateColumn("crm_company_id", companyID)
	if result.Error != nil {
		return false, fmt.Errorf("set conversation company if unset: %w", result.Error)
	}
	return result.RowsAffected > 0, nil
}

// DB returns the underlying *gorm.DB for transaction support.
func (r *SupportConversationRepository) DB() *gorm.DB {
	return r.db
}

// WithTx returns a new SupportConversationRepository using the given transaction.
func (r *SupportConversationRepository) WithTx(tx *gorm.DB) *SupportConversationRepository {
	return &SupportConversationRepository{db: tx}
}

// WithTx returns a new SupportInboxSessionRepository using the given transaction.
func (r *SupportInboxSessionRepository) WithTx(tx *gorm.DB) *SupportInboxSessionRepository {
	return &SupportInboxSessionRepository{db: tx}
}

// WithTx returns a new CRMContactRepository using the given transaction.
func (r *CRMContactRepository) WithTx(tx *gorm.DB) *CRMContactRepository {
	return &CRMContactRepository{db: tx}
}

// SupportCannedResponseRepository handles canned responses.
type SupportCannedResponseRepository struct {
	db *gorm.DB
}

// NewSupportCannedResponseRepository creates a new SupportCannedResponseRepository.
func NewSupportCannedResponseRepository(db *gorm.DB) *SupportCannedResponseRepository {
	return &SupportCannedResponseRepository{db: db}
}

// List returns canned responses for a workspace.
func (r *SupportCannedResponseRepository) List(ctx context.Context, workspaceID string) ([]model.SupportCannedResponse, error) {
	var responses []model.SupportCannedResponse
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Order("tag ASC, short_code ASC").
		Find(&responses).Error; err != nil {
		return nil, fmt.Errorf("list canned responses: %w", err)
	}
	return responses, nil
}

// Search returns canned responses matching a query.
func (r *SupportCannedResponseRepository) Search(ctx context.Context, workspaceID, query string) ([]model.SupportCannedResponse, error) {
	// Escape LIKE wildcards in the user-provided search term.
	escaped := escapeLike(query)
	pattern := "%" + escaped + "%"

	var responses []model.SupportCannedResponse
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Where("short_code LIKE ? OR content LIKE ? OR tag LIKE ?", pattern, pattern, pattern).
		Order("tag ASC, short_code ASC").
		Limit(10).
		Find(&responses).Error; err != nil {
		return nil, fmt.Errorf("search canned responses: %w", err)
	}
	return responses, nil
}

// escapeLike escapes LIKE pattern special characters (%, _, \).
func escapeLike(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s)
}

// GetByID returns a single canned response.
func (r *SupportCannedResponseRepository) GetByID(ctx context.Context, workspaceID, id string) (*model.SupportCannedResponse, error) {
	var response model.SupportCannedResponse
	if err := r.db.WithContext(ctx).Where("workspace_id = ? AND id = ?", workspaceID, id).First(&response).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get canned response: %w", err)
	}
	return &response, nil
}

// GetByShortCode returns a canned response by workspace-scoped shortcut.
func (r *SupportCannedResponseRepository) GetByShortCode(ctx context.Context, workspaceID, shortCode string) (*model.SupportCannedResponse, error) {
	var response model.SupportCannedResponse
	if err := r.db.WithContext(ctx).Where("workspace_id = ? AND short_code = ?", workspaceID, shortCode).First(&response).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get canned response by short code: %w", err)
	}
	return &response, nil
}

// Create creates a new canned response.
func (r *SupportCannedResponseRepository) Create(ctx context.Context, response *model.SupportCannedResponse) error {
	if err := r.db.WithContext(ctx).Create(response).Error; err != nil {
		return fmt.Errorf("create canned response: %w", err)
	}
	return nil
}

// Update saves a canned response.
func (r *SupportCannedResponseRepository) Update(ctx context.Context, response *model.SupportCannedResponse) error {
	if err := r.db.WithContext(ctx).Save(response).Error; err != nil {
		return fmt.Errorf("update canned response: %w", err)
	}
	return nil
}

// Delete removes a canned response.
func (r *SupportCannedResponseRepository) Delete(ctx context.Context, workspaceID, id string) error {
	if err := r.db.WithContext(ctx).Where("workspace_id = ? AND id = ?", workspaceID, id).Delete(&model.SupportCannedResponse{}).Error; err != nil {
		return fmt.Errorf("delete canned response: %w", err)
	}
	return nil
}

// ListDueSnoozes returns conversations whose snooze ended at or before now.
func (r *SupportConversationRepository) ListDueSnoozes(ctx context.Context, now time.Time, limit int) ([]model.SupportConversation, error) {
	if limit <= 0 {
		limit = 200
	}
	var conversations []model.SupportConversation
	err := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("snoozed_until IS NOT NULL AND snoozed_until <= ?", now).
		Order("snoozed_until").Limit(limit).Find(&conversations).Error
	if err != nil {
		return nil, fmt.Errorf("list due support snoozes: %w", err)
	}
	return conversations, nil
}

// ClearSnooze wakes a conversation if it is still snoozed until the given
// time, so concurrent wakers clear it once.
func (r *SupportConversationRepository) ClearSnooze(ctx context.Context, workspaceID, conversationID string, snoozedUntil time.Time) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.SupportConversation{}).
		Where("id = ? AND workspace_id = ? AND snoozed_until = ?", conversationID, workspaceID, snoozedUntil).
		Updates(map[string]any{"snoozed_until": nil, "snoozed_by_user_id": nil})
	if result.Error != nil {
		return false, fmt.Errorf("clear support snooze: %w", result.Error)
	}
	return result.RowsAffected > 0, nil
}

// applyConversationRequestTypeFilter keeps conversations of the given request
// types; "none" keeps those without one. Values that are not ids are ignored.
func applyConversationRequestTypeFilter(query *gorm.DB, alias string, requestTypeIDs []string) *gorm.DB {
	var ids []string
	none := false
	for _, value := range requestTypeIDs {
		if value == "none" {
			none = true
		} else if _, err := uuid.Parse(value); err == nil {
			ids = append(ids, value)
		}
	}
	switch {
	case len(ids) > 0 && none:
		return query.Where(fmt.Sprintf("(%s.request_type_id IN ? OR %s.request_type_id IS NULL)", alias, alias), ids)
	case len(ids) > 0:
		return query.Where(fmt.Sprintf("%s.request_type_id IN ?", alias), ids)
	case none:
		return query.Where(fmt.Sprintf("%s.request_type_id IS NULL", alias))
	}
	return query
}

// SetRequestType sets or clears a conversation's request type. Merged
// sources are read-only.
func (r *SupportConversationRepository) SetRequestType(ctx context.Context, workspaceID, conversationID string, requestTypeID *string) error {
	result := r.db.WithContext(ctx).Table("support_conversations").
		Where("id = ? AND workspace_id = ? AND merged_into_id IS NULL", conversationID, workspaceID).
		Updates(map[string]any{"request_type_id": requestTypeID, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return fmt.Errorf("set conversation request type: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrSupportMerged
	}
	return nil
}
