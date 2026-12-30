package model

// SupportReplyEmailPreviewRequest describes a draft reply to render as email.
// Nothing is saved; the fields mirror CreateMessageRequest.
type SupportReplyEmailPreviewRequest struct {
	Content        string   `json:"content"`
	ReplyTransport string   `json:"reply_transport,omitempty"`
	DeliveryMode   string   `json:"delivery_mode,omitempty"`
	EmailSubject   *string  `json:"email_subject,omitempty"`
	AttachmentIDs  []string `json:"attachment_ids,omitempty"`
}

// SupportReplyEmailPreview is the email a draft reply would produce. The reply
// composer already holds the recipient lists, so they are not repeated here.
type SupportReplyEmailPreview struct {
	Subject     string   `json:"subject"`
	From        string   `json:"from"`
	HTML        string   `json:"html"`
	Text        string   `json:"text"`
	Attachments []string `json:"attachments"`
}

// SupportReplyTestEmailResult reports where a test email went.
type SupportReplyTestEmailResult struct {
	SentTo         string `json:"sent_to"`
	RemainingToday int    `json:"remaining_today"`
}
