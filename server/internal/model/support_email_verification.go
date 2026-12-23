package model

import "time"

// SupportEmailVerification holds only the current challenge for a widget conversation.
// Proof never changes the recipient, account identity or authorization of a session.
type SupportEmailVerification struct {
	ConversationID string     `gorm:"type:uuid;primaryKey" json:"-"`
	WorkspaceID    string     `gorm:"type:uuid;not null" json:"-"`
	SessionID      string     `gorm:"type:uuid;not null" json:"-"`
	RequestID      string     `gorm:"type:uuid;not null" json:"-"`
	RecipientKey   string     `gorm:"not null" json:"-"`
	State          string     `gorm:"not null" json:"-"`
	CodeMAC        string     `gorm:"not null" json:"-"`
	Attempts       int32      `gorm:"not null" json:"-"`
	Sends          int32      `gorm:"not null" json:"-"`
	RequestedAt    time.Time  `gorm:"not null" json:"-"`
	ExpiresAt      time.Time  `gorm:"not null" json:"-"`
	LastSentAt     *time.Time `json:"-"`
	VerifiedAt     *time.Time `json:"-"`
	// Only a live Echo invitation can resume a question. Teammate requests
	// leave these unset. Replacing a challenge also replaces its continuation.
	AISourceMessageID *string `gorm:"type:uuid" json:"-"`
	AIRunID           *string `gorm:"type:uuid" json:"-"`
	AIControlVersion  int64   `gorm:"not null;default:0" json:"-"`
}

// SupportVerificationSend is a short-lived budget reservation, including failed sends.
type SupportVerificationSend struct {
	ID           string    `gorm:"type:uuid;primaryKey"`
	WorkspaceID  string    `gorm:"type:uuid;not null;index:idx_verification_budget,priority:1"`
	RecipientKey string    `gorm:"not null"`
	CreatedAt    time.Time `gorm:"not null;index:idx_verification_budget,priority:2"`
}
