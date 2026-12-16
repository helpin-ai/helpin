package model

import "time"

// SupportDeliveryEvent is the private, append-only recipient history. Never embed
// it in a message, a public transcript or a websocket payload.
type SupportDeliveryEvent struct {
	ID             string `gorm:"primaryKey"`
	WorkspaceID    string `gorm:"type:uuid;not null;index:idx_delivery_address,priority:1"`
	ConversationID string `gorm:"index"`
	LogID          string `gorm:"index"`
	Address        string `gorm:"not null;index:idx_delivery_address,priority:2"`
	Kind           string
	Reason         string
	ProviderID     string
	ServerID       int64
	BounceID       int64
	Stream         string
	ActorID        string
	ActorName      string
	Source         string
	OccurredAt     time.Time `gorm:"not null;index:idx_delivery_address,priority:3"`
	CreatedAt      time.Time `gorm:"not null;default:now();autoCreateTime"`
}

// SupportEmailOperation also serves as the durable claim. An uncertain provider
// result must be reconciled before another worker can deliver the same copy.
type SupportEmailOperation struct {
	ID             string `gorm:"primaryKey"`
	WorkspaceID    string `gorm:"type:uuid;not null;index"`
	ConversationID string `gorm:"index"`
	ActorID        string
	Address        string
	MessageID      string
	ParentID       string
	RequestID      string
	Kind           string
	State          string `gorm:"index"`
	ProviderID     string
	CreatedAt      time.Time `gorm:"not null;default:now();autoCreateTime"`
	UpdatedAt      time.Time `gorm:"not null;default:now();autoUpdateTime"`
}
