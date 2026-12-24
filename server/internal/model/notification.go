package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// JSONB is a flexible JSON column type for GORM.
type JSONB map[string]interface{}

func (j JSONB) Value() (driver.Value, error) {
	if j == nil {
		return "{}", nil
	}
	b, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (j *JSONB) Scan(value interface{}) error {
	if value == nil {
		*j = JSONB{}
		return nil
	}
	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return fmt.Errorf("failed to unmarshal JSONB value: %v", value)
	}
	return json.Unmarshal(bytes, j)
}

// Notification represents a single notification for a recipient about an entity.
// Entity-centric: one notification per (recipient, entity) pair, updated on new events.
type Notification struct {
	ID          string  `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	WorkspaceID string  `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:idx_notif_recipient_entity,priority:4"`
	RecipientID string  `json:"recipient_id" gorm:"type:uuid;not null;uniqueIndex:idx_notif_recipient_entity,priority:1"`
	ActorID     *string `json:"actor_id" gorm:"type:uuid"`

	EntityType string `json:"entity_type" gorm:"type:varchar(50);not null;uniqueIndex:idx_notif_recipient_entity,priority:2"`
	EntityID   string `json:"entity_id" gorm:"type:uuid;not null;uniqueIndex:idx_notif_recipient_entity,priority:3"`

	EventType           string  `json:"event_type" gorm:"type:varchar(100);not null"`
	Title               string  `json:"title" gorm:"not null"`
	Body                *string `json:"body"`
	Metadata            JSONB   `json:"metadata" gorm:"type:jsonb"`
	LatestEventCategory string  `json:"latest_event_category" gorm:"type:varchar(50);not null"`

	// Denormalized render snapshots for inbox rendering without joins.
	ActorSnapshot        JSONB `json:"actor_snapshot" gorm:"type:jsonb"`
	EntitySnapshot       JSONB `json:"entity_snapshot" gorm:"type:jsonb"`
	ParentEntitySnapshot JSONB `json:"parent_entity_snapshot,omitempty" gorm:"type:jsonb"`

	EventCount  int       `json:"event_count" gorm:"default:1"`
	LastEventAt time.Time `json:"last_event_at" gorm:"autoCreateTime"`

	Status       string     `json:"status" gorm:"type:varchar(20);default:'unread';index:idx_notifications_recipient_status"`
	SnoozedUntil *time.Time `json:"snoozed_until"`
	ReadAt       *time.Time `json:"read_at"`
	ArchivedAt   *time.Time `json:"archived_at"`

	Priority string `json:"priority" gorm:"type:varchar(10);default:'normal'"`

	Events []NotificationEvent `json:"events,omitempty" gorm:"foreignKey:NotificationID"`

	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (Notification) TableName() string { return "notifications" }

// NotificationEvent tracks individual events that contribute to a notification.
type NotificationEvent struct {
	ID             string  `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	NotificationID string  `json:"notification_id" gorm:"type:uuid;not null;index"`
	ActorID        *string `json:"actor_id" gorm:"type:uuid"`
	EventType      string  `json:"event_type" gorm:"type:varchar(100);not null"`
	Title          string  `json:"title" gorm:"not null"`
	Metadata       JSONB   `json:"metadata" gorm:"type:jsonb;default:'{}'"`
	Category       string  `json:"category" gorm:"type:varchar(50);not null"`
	ActorSnapshot  JSONB   `json:"actor_snapshot" gorm:"type:jsonb;default:'{}'"`
	Priority       string  `json:"priority" gorm:"type:varchar(10);default:'normal'"`

	Deliveries []NotificationDelivery `json:"deliveries,omitempty" gorm:"foreignKey:NotificationEventID"`
	CreatedAt  time.Time              `json:"created_at" gorm:"autoCreateTime"`
}

func (NotificationEvent) TableName() string { return "notification_events" }

// NotificationDelivery tracks per-event, per-channel delivery state.
type NotificationDelivery struct {
	ID                  string     `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	NotificationEventID string     `json:"notification_event_id" gorm:"type:uuid;not null;index"`
	Channel             string     `json:"channel" gorm:"type:varchar(30);not null"`
	Status              string     `json:"status" gorm:"type:varchar(20);default:'pending'"`
	DeliveredAt         *time.Time `json:"delivered_at"`
	Error               *string    `json:"error"`
	ExternalMessageID   *string    `json:"external_message_id" gorm:"type:varchar(255)"`
	CreatedAt           time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt           time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (NotificationDelivery) TableName() string { return "notification_deliveries" }

// UserNotificationSettings stores account-level notification delivery settings (one row per user).
type UserNotificationSettings struct {
	ID                   string     `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID               string     `json:"user_id" gorm:"type:uuid;not null;uniqueIndex"`
	EmailEnabled         bool       `json:"email_enabled" gorm:"default:true"`
	EmailDigestFrequency string     `json:"email_digest_frequency" gorm:"type:varchar(20);default:'daily'"`
	EmailDigestTime      string     `json:"email_digest_time" gorm:"type:varchar(10);default:'09:00'"`
	EmailDigestDay       int        `json:"email_digest_day" gorm:"default:1"`
	DoNotDisturb         bool       `json:"do_not_disturb" gorm:"default:false"`
	DNDUntil             *time.Time `json:"dnd_until"`
	BadgeMode            string     `json:"badge_mode" gorm:"type:varchar(20);default:'all'"`
	Timezone             string     `json:"timezone" gorm:"type:varchar(50);default:'UTC'"`
	CreatedAt            time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt            time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (UserNotificationSettings) TableName() string { return "user_notification_settings" }

// UpdateUserNotificationSettingsRequest is the payload for updating account-level settings.
type UpdateUserNotificationSettingsRequest struct {
	EmailEnabled         *bool      `json:"email_enabled"`
	EmailDigestFrequency *string    `json:"email_digest_frequency"`
	EmailDigestTime      *string    `json:"email_digest_time"`
	EmailDigestDay       *int       `json:"email_digest_day"`
	DoNotDisturb         *bool      `json:"do_not_disturb"`
	DNDUntil             *time.Time `json:"dnd_until"`
	BadgeMode            *string    `json:"badge_mode"`
	Timezone             *string    `json:"timezone"`
}

// NotificationPreference stores per-user, per-workspace notification settings.
// When TeamID is nil, this is the workspace-level default; when set, it's a team-level override.
type NotificationPreference struct {
	ID                   string     `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID               string     `json:"user_id" gorm:"type:uuid;not null;uniqueIndex:uq_notification_pref_user_workspace"`
	WorkspaceID          string     `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:uq_notification_pref_user_workspace"`
	TeamID               *string    `json:"team_id" gorm:"type:uuid;index"`
	MuteWorkspace        bool       `json:"mute_workspace" gorm:"default:false"`
	DoNotDisturb         bool       `json:"do_not_disturb" gorm:"default:false"`
	DNDUntil             *time.Time `json:"dnd_until"`
	EmailEnabled         bool       `json:"email_enabled" gorm:"default:true"`
	EmailDigestFrequency string     `json:"email_digest_frequency" gorm:"type:varchar(20);default:'daily'"`
	EmailDigestTime      string     `json:"email_digest_time" gorm:"type:varchar(10);default:'09:00'"`
	EmailDigestDay       int        `json:"email_digest_day" gorm:"default:1"`
	Timezone             string     `json:"timezone" gorm:"type:varchar(50);default:'UTC'"`
	ChannelPreferences   JSONB      `json:"channel_preferences" gorm:"type:jsonb;default:'{}'"`
	BadgeMode            string     `json:"badge_mode" gorm:"type:varchar(20);default:'all'"`
	CreatedAt            time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt            time.Time  `json:"updated_at" gorm:"autoUpdateTime"`

	ChannelDefaults map[string]NotificationChannels `json:"channel_defaults,omitempty" gorm:"-"`
}

func (NotificationPreference) TableName() string { return "notification_preferences" }

// Notification category constants for grouping event types.
const (
	NotifCategoryCRMSignals      = "crm_signals"
	NotifCategoryIntegrations    = "integrations"
	NotifCategoryAssignments     = "assignments"
	NotifCategoryStatusChanges   = "status_changes"
	NotifCategoryComments        = "comments"
	NotifCategoryMentions        = "mentions"
	NotifCategorySubscriptions   = "subscriptions"
	NotifCategorySprints         = "sprints"
	NotifCategoryAgentAttention  = "agent_attention"
	NotifCategorySupportReplies  = "support_replies"
	NotifCategorySupportMentions = "support_mentions"
)

// EventTypeToCategory maps individual event types to their notification category.
var EventTypeToCategory = map[string]string{
	"support.credential_changed":            NotifCategoryIntegrations,
	"crm.signal_ready":                      NotifCategoryCRMSignals,
	"external_mcp.reauthorization_required": NotifCategoryIntegrations,
	"task.created":                          NotifCategorySubscriptions,
	"task.assigned":                         NotifCategoryAssignments,
	"task.agent_attention_required":         NotifCategoryAgentAttention,
	"epic.assigned":                         NotifCategoryAssignments,
	"checklist.assigned":                    NotifCategoryAssignments,
	"objective.assigned":                    NotifCategoryAssignments,

	"task.status_changed": NotifCategoryStatusChanges,
	"task.blocked":        NotifCategoryStatusChanges,
	"task.updated":        NotifCategoryStatusChanges,

	"comment.created":              NotifCategoryComments,
	"task.comment":                 NotifCategoryComments,
	"task.comment_delivery_failed": NotifCategoryComments,
	"objective.comment":            NotifCategoryComments,
	"epic.comment":                 NotifCategoryComments,
	"sprint.comment":               NotifCategoryComments,

	"task.mention":      NotifCategoryMentions,
	"comment.mention":   NotifCategoryMentions,
	"checklist.mention": NotifCategoryMentions,
	"objective.mention": NotifCategoryMentions,
	"epic.mention":      NotifCategoryMentions,
	"sprint.mention":    NotifCategoryMentions,
	"doc.mention":       NotifCategoryMentions,
	"crm.mention":       NotifCategoryMentions,

	"support_conversation.customer_reply":        NotifCategorySupportReplies,
	"support_conversation.linked_task_completed": NotifCategorySupportReplies,
	"support_conversation.mentioned":             NotifCategorySupportMentions,

	"epic.created":      NotifCategorySubscriptions,
	"epic.updated":      NotifCategorySubscriptions,
	"epic.deleted":      NotifCategorySubscriptions,
	"objective.created": NotifCategorySubscriptions,
	"objective.updated": NotifCategorySubscriptions,
	"objective.deleted": NotifCategorySubscriptions,

	"sprint.created": NotifCategorySprints,
	"sprint.updated": NotifCategorySprints,
}

const WorkflowFailureEvent = "automation_rule.failed"
const WorkflowFailureCategory = "automation.failures"

// NotificationPreferenceCategory identifies the settings row, including events shared by modules.
func NotificationPreferenceCategory(eventType string, meta JSONB) string {
	rule, _ := meta["automation_rule_id"].(string)
	switch eventType {
	case "task.assigned":
		if meta["crm_follow_up"] == true {
			return "crm.assignments"
		}
	case "task.agent_attention_required":
		if rule != "" {
			return "automation.attention"
		}
	case "agent_run.started", "agent_run.finished":
		if rule != "" {
			return "automation.activity"
		}
		return "agents.activity"
	case WorkflowFailureEvent:
		return WorkflowFailureCategory
	case "automation_rule.activity":
		return "automation.activity"
	case "doc.updated":
		return "docs.updates"
	case "support_conversation.assigned":
		return "support.assignments"
	case "crm.assigned":
		return "crm.assignments"
	case "crm.mention":
		return "crm.mentions"
	case "crm.deal_updated":
		return "crm.updates"
	}
	return EventTypeToCategory[eventType]
}

type NotificationChannels struct {
	InApp   bool `json:"in_app"`
	Desktop bool `json:"desktop"`
	Email   bool `json:"email"`
}

// WorkspaceNotificationDefaults are inherited per switch and returned separately from saved choices.
var WorkspaceNotificationDefaults = map[string]NotificationChannels{
	NotifCategoryAssignments:     {InApp: true, Desktop: true, Email: true},
	NotifCategoryStatusChanges:   {InApp: true},
	NotifCategoryComments:        {InApp: true, Email: true},
	NotifCategoryMentions:        {InApp: true, Desktop: true, Email: true},
	NotifCategorySubscriptions:   {InApp: true},
	NotifCategorySprints:         {InApp: true},
	"docs.updates":               {InApp: true},
	"support.assignments":        {InApp: true, Desktop: true},
	NotifCategorySupportReplies:  {InApp: true, Desktop: true},
	NotifCategorySupportMentions: {InApp: true, Desktop: true, Email: true},
	"crm.assignments":            {InApp: true, Email: true},
	"crm.mentions":               {InApp: true, Desktop: true, Email: true},
	NotifCategoryCRMSignals:      {InApp: true, Email: true},
	"crm.updates":                {InApp: true},
	NotifCategoryAgentAttention:  {InApp: true, Desktop: true, Email: true},
	"agents.activity":            {},
	"automation.attention":       {InApp: true, Desktop: true, Email: true},
	WorkflowFailureCategory:      {InApp: true, Desktop: true, Email: true},
	"automation.activity":        {},
	NotifCategoryIntegrations:    {InApp: true, Email: true},
}

func NotificationChannelDefault(category, channel string) bool {
	row, known := WorkspaceNotificationDefaults[category]
	if !known {
		return channel != "desktop"
	}
	switch channel {
	case "in_app":
		return row.InApp
	case "desktop":
		return row.Desktop
	case "email":
		return row.Email
	default:
		// Personal Slack delivery checks its own installation and per-member preferences.
		return true
	}
}

// IsDNDActive returns true when a notification pause is currently active.
// A future DNDUntil takes precedence over the boolean flag so temporary DND
// windows stop automatically after they expire.
func IsDNDActive(doNotDisturb bool, until *time.Time, now time.Time) bool {
	if until != nil {
		return until.After(now)
	}
	return doNotDisturb
}

// EntityFollower tracks who follows which entity for notification purposes.
type EntityFollower struct {
	ID          string    `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID      string    `json:"user_id" gorm:"type:uuid;not null;uniqueIndex:uq_entity_follower"`
	EntityType  string    `json:"entity_type" gorm:"type:varchar(50);not null;uniqueIndex:uq_entity_follower"`
	EntityID    string    `json:"entity_id" gorm:"type:uuid;not null;uniqueIndex:uq_entity_follower"`
	WorkspaceID string    `json:"workspace_id" gorm:"type:uuid;not null;index"`
	Reason      string    `json:"reason" gorm:"type:varchar(30);default:'manual'"`
	CreatedAt   time.Time `json:"created_at" gorm:"autoCreateTime"`
}

func (EntityFollower) TableName() string { return "entity_followers" }

// NotificationEventInput is the input to NotificationService.Emit().
type NotificationEventInput struct {
	WorkspaceID            string
	ActorID                string
	EventType              string // e.g. "task.assigned"
	EntityType             string // e.g. "task"
	EntityID               string
	Title                  string
	Body                   string
	Category               string // e.g. "assignment", "comment", "status_change"
	Priority               string // "urgent", "high", "normal", "low"
	TeamID                 string // optional, set when entity belongs to a team
	Metadata               JSONB
	ActorSnapshot          JSONB
	EntitySnapshot         JSONB
	ParentEntitySnapshot   JSONB
	ExcludeFollowers       []string // Already received a direct alert for this change.
	ExplicitRecipients     []string // Additional recipients beyond followers
	CompleteTitle          bool     // Title is already a complete user-facing message.
	SlackMentionRecipients []string // When set, excludes recipients reached only through a team handle.
	SkipFollowers          bool     // When true, only ExplicitRecipients are considered
	SkipEmailDelivery      bool     // When true, only in-app notification delivery is planned
	DelayedEmailChannel    string   // When set, schedule delayed email delivery on this channel instead of immediate/digest email
}

// UpdateNotificationRequest is the payload for updating a notification.
type UpdateNotificationRequest struct {
	Status       *string    `json:"status"` // "read", "unread", "archived"
	SnoozedUntil *time.Time `json:"snoozed_until"`
}

// UpdateNotificationPreferenceRequest is the payload for updating workspace-level preferences.
type UpdateNotificationPreferenceRequest struct {
	TeamID             *string                    `json:"team_id"`
	MuteWorkspace      *bool                      `json:"mute_workspace"`
	ChannelPreferences map[string]interface{}     `json:"channel_preferences"`
	ChannelChanges     map[string]map[string]bool `json:"channel_changes"`
	// Backward compatibility: account-level fields forwarded to user_notification_settings
	DoNotDisturb         *bool      `json:"do_not_disturb"`
	DNDUntil             *time.Time `json:"dnd_until"`
	EmailEnabled         *bool      `json:"email_enabled"`
	EmailDigestFrequency *string    `json:"email_digest_frequency"`
	EmailDigestTime      *string    `json:"email_digest_time"`
	EmailDigestDay       *int       `json:"email_digest_day"`
	Timezone             *string    `json:"timezone"`
	BadgeMode            *string    `json:"badge_mode"`
}

// NotificationListResponse is the paginated response for listing notifications.
type NotificationListResponse struct {
	Data        []Notification `json:"data"`
	NextCursor  *string        `json:"next_cursor"`
	UnreadCount int            `json:"unread_count"`
}

// UnreadCountResponse is the response for getting unread count.
type UnreadCountResponse struct {
	Count int `json:"count"`
}

// FollowRequest is the payload for following an entity.
type FollowRequest struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
}
