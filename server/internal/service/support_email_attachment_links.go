package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
)

const (
	supportEmailLinkLifetime = 30 * 24 * time.Hour
	supportEmailStorageTTL   = 15 * time.Minute
)

// ErrSupportEmailLinkExpired identifies an authentic link past its deadline.
var ErrSupportEmailLinkExpired = errors.New("support email attachment link expired")

type supportEmailAttachmentLinks struct {
	key     []byte
	baseURL string
	now     func() time.Time
}

// Each encrypted token grants access to exactly one attachment. The storage
// key itself is always looked up again, never accepted from the request.
type supportEmailAttachmentGrant struct {
	WorkspaceID    string `json:"w"`
	ConversationID string `json:"c"`
	MessageID      string `json:"m"`
	AttachmentID   string `json:"a"`
	KeyHash        []byte `json:"k"`
	ExpiresAt      int64  `json:"exp"`
}

// ConfigureEmailLinks derives a purpose-specific key shared by API replicas.
// The base URL must come from deployment configuration, never the request Host.
func (s *SupportAttachmentService) ConfigureEmailLinks(secret, baseURL string) {
	s.emailLinks = nil
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	u, err := url.Parse(baseURL)
	if strings.TrimSpace(secret) == "" || err != nil || u.Hostname() == "" ||
		(u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("helpin:support-email-attachment:v1"))
	s.emailLinks = &supportEmailAttachmentLinks{key: mac.Sum(nil), baseURL: baseURL, now: time.Now}
}

// ResolveEmailDownload verifies the reusable email link before accessing the
// database. Each click gets a short-lived URL for the original object only.
func (s *SupportAttachmentService) ResolveEmailDownload(ctx context.Context, token string) (string, error) {
	if s == nil || s.emailLinks == nil || len(token) == 0 || len(token) > 1024 {
		return "", ErrSupportAttachmentNotFound
	}
	grant, err := s.emailLinks.open(token)
	if err != nil {
		return "", err
	}
	if s.attachmentRepo == nil || s.s3Client == nil {
		return "", errors.New("attachment storage unavailable")
	}
	file, err := s.attachmentRepo.GetForEmailDownload(ctx, grant.WorkspaceID, grant.ConversationID,
		grant.MessageID, grant.AttachmentID)
	if err != nil {
		return "", err
	}
	if file == nil {
		return "", ErrSupportAttachmentNotFound
	}
	hash := sha256.Sum256([]byte(file.StorageKey))
	if !bytes.Equal(hash[:], grant.KeyHash) {
		return "", ErrSupportAttachmentNotFound
	}
	ttl := time.Unix(grant.ExpiresAt, 0).Sub(s.emailLinks.now())
	if ttl > supportEmailStorageTTL {
		ttl = supportEmailStorageTTL
	}
	if ttl < time.Second {
		return "", ErrSupportEmailLinkExpired
	}
	switch file.ContentType {
	case "video/mp4", "video/webm", "video/quicktime":
		return s.s3Client.GeneratePresignedInlineGetURLWithExpiry(file.StorageKey, ttl)
	default:
		return s.s3Client.GeneratePresignedGetURLWithExpiry(file.StorageKey, file.FileName, ttl)
	}
}

// Set links only on the email copy, after real attachments have had their URLs
// removed. Never send a short-lived preview URL if the link cannot be issued.
func (s *SupportAttachmentService) setEmailDownloadLinks(messages []model.SupportMessage) error {
	for _, msg := range messages {
		for i := range msg.Attachments {
			file := &msg.Attachments[i]
			if file.URL == "" || file.FileKey == "" {
				continue
			}
			if s == nil || s.emailLinks == nil || s.s3Client == nil {
				return errors.New("support email download links are not configured")
			}
			if err := s.emailLinks.issue(msg, file); err != nil {
				return fmt.Errorf("create support email download link: %w", err)
			}
		}
	}
	return nil
}

func (l *supportEmailAttachmentLinks) issue(msg model.SupportMessage, file *model.SupportAttachmentPayload) error {
	if msg.WorkspaceID == "" || msg.ConversationID == "" || msg.ID == "" || file.ID == "" ||
		msg.IsInternal || msg.DeletedAt.Valid || msg.MessageType != "reply" || msg.SystemEventType != nil ||
		(msg.SenderType != "user" && msg.SenderType != "agent" && msg.SenderType != "ai") {
		return ErrSupportAttachmentNotFound
	}
	expiry := l.now().UTC().Add(supportEmailLinkLifetime).Truncate(time.Second)
	hash := sha256.Sum256([]byte(file.FileKey))
	payload, err := json.Marshal(supportEmailAttachmentGrant{
		WorkspaceID: msg.WorkspaceID, ConversationID: msg.ConversationID, MessageID: msg.ID,
		AttachmentID: file.ID, KeyHash: hash[:], ExpiresAt: expiry.Unix(),
	})
	if err != nil {
		return err
	}
	sealed, err := crypto.Encrypt(payload, l.key)
	if err != nil {
		return err
	}
	// The request logger records paths. Keep the bearer token out of the path.
	file.URL = l.baseURL + "/api/support/email-attachments/download?token=" + base64.RawURLEncoding.EncodeToString(sealed)
	file.EmailDownloadExpiresAt = expiry
	return nil
}

func (l *supportEmailAttachmentLinks) open(token string) (*supportEmailAttachmentGrant, error) {
	sealed, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return nil, ErrSupportAttachmentNotFound
	}
	payload, err := crypto.Decrypt(sealed, l.key)
	if err != nil {
		return nil, ErrSupportAttachmentNotFound
	}
	var grant supportEmailAttachmentGrant
	if err := json.Unmarshal(payload, &grant); err != nil {
		return nil, ErrSupportAttachmentNotFound
	}
	if l.now().Unix() >= grant.ExpiresAt {
		return nil, ErrSupportEmailLinkExpired
	}
	return &grant, nil
}

func supportEmailDownloadNotice(file model.SupportAttachmentPayload) string {
	if file.EmailDownloadExpiresAt.IsZero() {
		return ""
	}
	return "Download available until " + formatSupportTranscriptTimestamp(file.EmailDownloadExpiresAt) + "."
}
