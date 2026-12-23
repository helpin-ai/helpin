package model

import "time"

// DockSessionRead is personal. A workspace's initial "inbox" cursor leaves pre-existing
// history caught up. Subsequent cursors refer to a backing run, never an entire chat.
type DockSessionRead struct {
	WorkspaceID string    `gorm:"type:uuid;primaryKey"`
	UserID      string    `gorm:"type:uuid;primaryKey"`
	Scope       string    `gorm:"type:text;primaryKey"`
	Through     time.Time `gorm:"not null"`
	Sequence    int64     `gorm:"not null;default:0"`
}

// DockResult identifies an actual delivered answer or standalone completion.
// No transcript, tool input or error detail is included in roster responses.
type DockResult struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Unseen   bool      `json:"unseen,omitempty"`
	Blocked  bool      `json:"blocked,omitempty"`
	Sequence int64     `json:"-"`
}
