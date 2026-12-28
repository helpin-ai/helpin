package model

import "time"

type DockChatVisibility string

const (
	DockChatVisibilityPrivate   DockChatVisibility = "private"
	DockChatVisibilityModule    DockChatVisibility = "module"
	DockChatVisibilityWorkspace DockChatVisibility = "workspace"
)

// DockChat is one dock conversation. The creator owns its settings and turns,
// while visibility controls which workspace teammates can read it.
// Each chat is backed by an
// agent-runtime chat-mode run; ActiveRunID points at the agent_runs row for
// the current backing run (nil until the first message, and updated when an
// idle-expired chat is continued through a successor run). All runs that ever
// backed the chat carry AgentRun.DockChatID, so the full history is a real FK
// chain rather than a heuristic match.
type DockChat struct {
	SlackThread           bool                `json:"slack_thread,omitempty" gorm:"->;not null;default:false"`
	SlackPermalink        string              `json:"slack_permalink,omitempty" gorm:"->;type:text"`
	SlackChannelLabel     string              `json:"slack_channel_label,omitempty" gorm:"->;type:text"`
	SlackParentExcerpt    string              `json:"slack_parent_excerpt,omitempty" gorm:"->;type:text"`
	SlackParentAuthor     string              `json:"slack_parent_author,omitempty" gorm:"->;type:text"`
	FlowBuilder           *FlowBuilderState   `json:"flow_builder,omitempty" gorm:"type:jsonb;serializer:json"`
	CoverageGapID         *string             `json:"coverage_gap_id,omitempty" gorm:"type:uuid;index"`
	InitialContext        *DockContextMessage `json:"initial_context,omitempty" gorm:"type:jsonb;serializer:json"`
	ExecutionEnabled      bool                `json:"execution_enabled" gorm:"not null;default:false"`
	ID                    string              `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	WorkspaceID           string              `json:"workspace_id" gorm:"type:uuid;not null;index:idx_dock_chats_ws_user,priority:1;uniqueIndex:idx_dock_chats_support_conversation,priority:1,where:archived_at IS NULL"`
	UserID                string              `json:"user_id" gorm:"type:uuid;not null;index:idx_dock_chats_ws_user,priority:2;uniqueIndex:idx_dock_chats_support_conversation,priority:2,where:archived_at IS NULL"`
	Title                 string              `json:"title"`
	Visibility            DockChatVisibility  `json:"visibility" gorm:"type:text;not null;default:'private';index"`
	ModuleID              *ModuleID           `json:"module_id,omitempty" gorm:"type:text;index"`
	SupportConversationID *string             `json:"support_conversation_id,omitempty" gorm:"type:uuid;index;uniqueIndex:idx_dock_chats_support_conversation,priority:3,where:archived_at IS NULL"`
	ActiveRunID           *string             `json:"active_run_id,omitempty" gorm:"type:uuid;index"`
	NextMessageSequence   int64               `json:"-" gorm:"->;not null;default:0"`
	// ActiveRunStatus is a read-only projection used by chat roster surfaces.
	// It is hydrated from ActiveRunID and is not stored on the chat row.
	ActiveRunStatus      string      `json:"active_run_status,omitempty" gorm:"-"`
	ActiveRunPauseReason string      `json:"active_run_pause_reason,omitempty" gorm:"-"`
	Result               *DockResult `json:"result,omitempty" gorm:"-"`
	LastMessageAt        *time.Time  `json:"last_message_at,omitempty"`
	ArchivedAt           *time.Time  `json:"archived_at,omitempty"`
	CreatedAt            time.Time   `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt            time.Time   `json:"updated_at" gorm:"autoUpdateTime"`
}

// TableName returns the dock chats table name.
func (DockChat) TableName() string { return "dock_chats" }

// CreateDockChatRequest is the payload for creating a dock chat.
type CreateDockChatRequest struct {
	FlowID                string              `json:"flow_id,omitempty"`
	FlowBuilder           bool                `json:"flow_builder,omitempty"`
	FlowTemplateKey       string              `json:"flow_template_key,omitempty"`
	CoverageGapID         *string             `json:"coverage_gap_id,omitempty"`
	Title                 string              `json:"title"`
	SupportConversationID *string             `json:"support_conversation_id,omitempty"`
	Visibility            *DockChatVisibility `json:"visibility,omitempty"`
	ModuleID              *ModuleID           `json:"module_id,omitempty"`
	ExecutionEnabled      bool                `json:"execution_enabled,omitempty"`
}

// DockContextMessage is a saved, source-grounded brief, not a generated run turn.
type DockContextMessage struct {
	Content       string                `json:"content"`
	CapturedAt    time.Time             `json:"captured_at"`
	References    []DockEntityReference `json:"references,omitempty"`
	Sources       []DockContextSource   `json:"sources,omitempty"`
	SourceSummary string                `json:"source_summary,omitempty"`
	Details       []DockContextDetail   `json:"details,omitempty"`
}

type DockContextSource struct {
	ID         string               `json:"id"`
	Label      string               `json:"label"`
	Content    string               `json:"content,omitempty"`
	CapturedAt *time.Time           `json:"captured_at,omitempty"`
	Reference  *DockEntityReference `json:"reference,omitempty"`
}

type DockContextDetail struct {
	Label   string `json:"label"`
	Content string `json:"content"`
}

// UpdateDockChatRequest is the payload for renaming or archiving a dock chat.
type UpdateDockChatRequest struct {
	ExecutionEnabled *bool               `json:"execution_enabled,omitempty"`
	Title            *string             `json:"title,omitempty"`
	Archived         *bool               `json:"archived,omitempty"`
	Visibility       *DockChatVisibility `json:"visibility,omitempty"`
}

// SendDockChatMessageRequest is the payload for a user chat turn.
type SendDockChatMessageRequest struct {
	AIProfileID       string                 `json:"ai_profile_id,omitempty"`
	ModelConnectionID string                 `json:"model_connection_id,omitempty"`
	ModelName         string                 `json:"model_name,omitempty"`
	ClientMessageID   string                 `json:"client_message_id"`
	RetryOfRunID      string                 `json:"retry_of_run_id,omitempty"`
	Content           string                 `json:"content"`
	PageContext       map[string]interface{} `json:"page_context,omitempty"`
	References        []DockEntityReference  `json:"references,omitempty"`
	AttachmentIDs     []string               `json:"attachment_ids,omitempty"`
	// AttachmentAnalysis is supplied only by trusted adapters after reading source files.
	AttachmentAnalysis string `json:"-"`
}

// DockEntityReference identifies supplemental workspace context attached to a dock turn.
type DockEntityReference struct {
	EntityType   string `json:"entity_type"`
	EntityID     string `json:"entity_id"`
	DisplayTitle string `json:"display_title"`
}

// GenerateDockChatTitleRequest is the first user turn used to name a chat.
type GenerateDockChatTitleRequest struct {
	Content     string                 `json:"content"`
	PageContext map[string]interface{} `json:"page_context,omitempty"`
}

// DockChatDetail is the read model returned for a single chat: the chat row
// plus a summary of its current backing run and the plans launched from it.
type DockChatDetail struct {
	SlackFailureReason string                  `json:"slack_failure_reason,omitempty"`
	WorkPlans          []CodingSessionRunPlan  `json:"work_plans,omitempty"`
	Chat               DockChat                `json:"chat"`
	Run                *AgentRun               `json:"run,omitempty"`
	AcceptedMessage    *AgentRunMessage        `json:"accepted_message,omitempty"`
	Artifacts          []AgentRunArtifact      `json:"artifacts,omitempty"`
	PlanIDs            []string                `json:"plan_ids"`
	Plans              []CommandBarPlanSummary `json:"plans,omitempty"`
}

// DockChatMessageListResponse is one stable cursor page of persisted messages
// spanning every agent run that has backed the chat.
type DockChatMessageListResponse struct {
	Messages   []AgentRunMessage `json:"messages"`
	NextBefore *int64            `json:"next_before,omitempty"`
}

// DockChatWorkDetailResponse contains the historical payload omitted from a
// compact completed turn until its disclosure is expanded.
type DockChatWorkDetailResponse struct {
	Messages []AgentRunMessage `json:"messages"`
}

// DockChatListResponse is one stable cursor page of the user's conversations.
type DockChatListResponse struct {
	Chats      []DockChat `json:"chats"`
	NextCursor *string    `json:"next_cursor,omitempty"`
}
