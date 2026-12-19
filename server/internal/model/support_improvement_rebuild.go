package model

import "time"

const (
	RebuildQueued      = "queued"
	RebuildAnalyzing   = "analyzing"
	RebuildReconciling = "reconciling"
	RebuildFailed      = "failed"
	RebuildReady       = "ready"
	RebuildApplied     = "applied"
	RebuildUndone      = "undone"
	RebuildDiscarded   = "discarded"
)

type ImprovementRebuild struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"-"`
	RequestedBy string    `json:"-"`
	Status      string    `json:"status"`
	Generation  int       `json:"generation"`
	Total       int       `json:"total"`
	Processed   int       `json:"processed"`
	Excluded    int       `json:"excluded"`
	Groups      int       `json:"groups"`
	Compared    int       `json:"compared"`
	Added       int       `json:"added"`
	Retired     int       `json:"retired"`
	Preserved   int       `json:"preserved"`
	Failure     string    `json:"failure,omitempty"`
	Snapshot    string    `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (ImprovementRebuild) TableName() string { return "support_improvement_rebuilds" }

type ImprovementRebuildEntry struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Action        string `json:"action"`
	Reason        string `json:"reason"`
	Conversations int    `json:"conversations"`
	HumanAfterAI  int    `json:"human_after_ai,omitempty"`
	MatchedID     string `json:"matched_id,omitempty"`
	MatchedTitle  string `json:"matched_title,omitempty"`
}

type ImprovementRebuildPreview struct {
	Outdated bool                      `json:"outdated"`
	Run      *ImprovementRebuild       `json:"run"`
	Items    []ImprovementRebuildEntry `json:"items"`
	Total    int                       `json:"total"`
}

// ImprovementRebuildSource is a link to a readable conversation, without transcript data.
type ImprovementRebuildSource struct {
	ID      string `json:"id"`
	Number  int    `json:"number"`
	Subject string `json:"subject"`
}
