package model

import "time"

// SupportEmailHealthChange records one change in the organization's sending
// policy. No addresses, message bodies or other customer content are stored.
type SupportEmailHealthChange struct {
	ID          string     `gorm:"type:uuid;primaryKey" json:"id"`
	Scope       string     `gorm:"not null;index:idx_support_health_scope,priority:1" json:"-"`
	WorkspaceID string     `gorm:"type:uuid;not null" json:"workspace_id"`
	Status      string     `gorm:"not null" json:"status"`
	Reason      string     `json:"reason"`
	Sent        int64      `json:"sent"`
	Bounced     int64      `json:"bounced"`
	Burst       int64      `json:"burst"`
	ActorID     string     `json:"-"`
	Review      string     `json:"-"`
	ResetAt     *time.Time `json:"-"`
	CreatedAt   time.Time  `gorm:"not null;index:idx_support_health_scope,priority:2,sort:desc" json:"created_at"`
	ClaimUntil  *time.Time `json:"-"`
	NotifiedAt  *time.Time `json:"-"`
}
