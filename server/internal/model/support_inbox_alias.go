package model

import "time"

// SupportReturnedEmail contains staff-only delivery details of a returned copy.
type SupportReturnedEmail struct {
	ReceivedAt time.Time       `json:"received_at"`
	From       string          `json:"from"`
	To         string          `json:"to"`
	CC         DocsStringArray `json:"cc,omitempty"`
	BCC        DocsStringArray `json:"bcc,omitempty"`
	Recipient  string          `json:"recipient,omitempty"`
	MessageID  string          `json:"message_id"`
	InReplyTo  string          `json:"in_reply_to,omitempty"`
}

// SupportInboxAlias identifies a workspace-owned recipient address for an inbox.
type SupportInboxAlias struct {
	ID          string  `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID string  `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:idx_support_inbox_alias_email"`
	MailboxID   *string `json:"mailbox_id" gorm:"type:uuid;index"`
	Email       string  `json:"email" gorm:"not null;uniqueIndex:idx_support_inbox_alias_email"`
}

func (SupportInboxAlias) TableName() string { return "support_inbox_aliases" }

// InboxAliasRequest adds an address to the shared or selected team inbox.
type InboxAliasRequest struct {
	MailboxID *string `json:"mailbox_id"`
	Email     string  `json:"email"`
}
