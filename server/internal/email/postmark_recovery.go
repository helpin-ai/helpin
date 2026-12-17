package email

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ReplyStream is the default selected by Support sends, which omit MessageStream.
// Never use a stream supplied by a workspace client.
const ReplyStream = "outbound"
const replySuppressions = "/message-streams/" + ReplyStream + "/suppressions"

var (
	ErrReplySuppressed = errors.New("reply address is suppressed")
	ErrReplyManual     = fmt.Errorf("%w: manual suppression", ErrReplySuppressed)
	ErrReplyComplaint  = fmt.Errorf("%w: spam complaint", ErrReplySuppressed)
	errBounceNotFound  = errors.New("bounce record unavailable")
	errVerifyBounce    = errors.New("could not verify delivery for this recipient")
)

// Recovery queries include addresses and a server credential. Reject redirects
// and unexpected responses, and never surface the request URL or raw payload.
func (c *Client) recoveryRequest(ctx context.Context, method, path string, body []byte, target any) error {
	if c == nil || c.httpClient == nil || c.serverToken == "" {
		return errVerifyBounce
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.postmarkapp.com"+path, bytes.NewReader(body))
	if err != nil {
		return errVerifyBounce
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Postmark-Server-Token", c.serverToken)
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errVerifyBounce
	}
	defer resp.Body.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return errVerifyBounce
	}
	if resp.StatusCode == http.StatusUnprocessableEntity && method == http.MethodGet && strings.HasPrefix(path, "/bounces/") {
		var failure struct{ ErrorCode int }
		if json.Unmarshal(data, &failure) == nil && failure.ErrorCode == 1001 {
			return errBounceNotFound
		}
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, target) != nil {
		return errVerifyBounce
	}
	return nil
}

type replySuppression struct {
	EmailAddress, SuppressionReason, Origin, CreatedAt string
}

// Only an explicit empty result proves that the configured stream is clear.
func (c *Client) replySuppression(ctx context.Context, address string) (*replySuppression, error) {
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || address == "" {
		return nil, errVerifyBounce
	}
	var response struct {
		Suppressions []replySuppression
		ErrorCode    int
	}
	path := replySuppressions + "/dump?EmailAddress=" + url.QueryEscape(address)
	if err := c.recoveryRequest(ctx, http.MethodGet, path, nil, &response); err != nil || response.ErrorCode != 0 || response.Suppressions == nil {
		return nil, errVerifyBounce
	}
	if len(response.Suppressions) == 0 {
		return nil, nil
	}
	if len(response.Suppressions) != 1 {
		return nil, errVerifyBounce
	}
	match := response.Suppressions[0]
	if !strings.EqualFold(match.EmailAddress, address) || match.SuppressionReason == "" {
		return nil, errVerifyBounce
	}
	return &match, nil
}

func (s *replySuppression) blockedError() error {
	switch s.SuppressionReason {
	case "SpamComplaint":
		return ErrReplyComplaint
	case "ManualSuppression":
		return ErrReplyManual
	default:
		return ErrReplySuppressed
	}
}

func (c *Client) VerifyReplyAddress(ctx context.Context, address string) error {
	suppression, err := c.replySuppression(ctx, address)
	if err != nil {
		return err
	}
	if suppression != nil {
		return suppression.blockedError()
	}
	return nil
}

// ReplyBounce identifies a hard bounce tied to an outbound envelope. ArchivedAt
// is set only for a retained receipt explicitly marked inactive and activatable.
type ReplyBounce struct {
	MessageID, Stream string
	ServerID, ID      int64
	ArchivedAt        time.Time
}

type postmarkBounce struct {
	ID, ServerID                                     json.Number
	MessageID, Email, MessageStream, Type, BouncedAt string
	Inactive                                         *bool
	CanActivate                                      bool
}

func (b postmarkBounce) matches(target ReplyBounce, address string) bool {
	return b.ID.String() == strconv.FormatInt(target.ID, 10) && b.ServerID.String() == strconv.FormatInt(target.ServerID, 10) &&
		b.MessageStream == target.Stream && b.MessageID == target.MessageID && strings.EqualFold(b.Email, address) &&
		b.Type == "HardBounce" && b.Inactive != nil
}

// RecoverInactiveReplyAddress handles a Postmark rejection without a linked
// webhook. An address alone never authorizes a write. Match the live bounce
// to the suppression and require the caller to verify its outbound log.
func (c *Client) RecoverInactiveReplyAddress(ctx context.Context, address string, beforeWrite func(ReplyBounce) error) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	suppression, err := c.replySuppression(ctx, address)
	if err != nil || suppression == nil {
		return err
	}
	created, err := time.Parse(time.RFC3339Nano, suppression.CreatedAt)
	if suppression.SuppressionReason != "HardBounce" || suppression.Origin != "Recipient" || beforeWrite == nil || err != nil {
		return suppression.blockedError()
	}
	var result struct {
		TotalCount, ErrorCode int
		Bounces               []postmarkBounce
	}
	path := "/bounces?type=HardBounce&inactive=true&count=2&offset=0&messagestream=" + ReplyStream + "&emailFilter=" + url.QueryEscape(address)
	if err := c.recoveryRequest(ctx, http.MethodGet, path, nil, &result); err != nil || result.ErrorCode != 0 || result.Bounces == nil {
		return errVerifyBounce
	}
	if result.TotalCount != 1 || len(result.Bounces) != 1 {
		return ErrReplySuppressed
	}
	b := result.Bounces[0]
	bounced, err := time.Parse(time.RFC3339Nano, b.BouncedAt)
	id, idErr := b.ID.Int64()
	server, serverErr := b.ServerID.Int64()
	target := ReplyBounce{ID: id, ServerID: server, MessageID: b.MessageID, Stream: ReplyStream}
	if err != nil || idErr != nil || serverErr != nil || created.Unix() != bounced.Unix() ||
		!b.matches(target, address) || !*b.Inactive || !b.CanActivate {
		return ErrReplySuppressed
	}
	// Recheck the suppression and the exact bounce by ID before activating.
	// No archived fallback without a retained, linked receipt.
	return c.recoverReplyAddress(ctx, address, &target, suppression, func() error { return beforeWrite(target) })
}

// RecoverReplyAddress reconciles an already-active recipient without a write.
// A provider change also requires a trusted receipt and a fresh local guard.
func (c *Client) RecoverReplyAddress(ctx context.Context, address string, target *ReplyBounce, beforeWrite func() error) error {
	return c.recoverReplyAddress(ctx, address, target, nil, beforeWrite)
}

func (c *Client) recoverReplyAddress(ctx context.Context, address string, target *ReplyBounce, expected *replySuppression, beforeWrite func() error) error {
	// Bound the entire provider sequence below the two-minute recovery claim.
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	suppression, err := c.replySuppression(ctx, address)
	if err != nil || suppression == nil {
		return err
	}
	if (expected != nil && *expected != *suppression) ||
		suppression.SuppressionReason != "HardBounce" || (suppression.Origin != "" && suppression.Origin != "Recipient") ||
		target == nil || beforeWrite == nil ||
		target.ID <= 0 || target.ServerID <= 0 || target.MessageID == "" || target.Stream != ReplyStream {
		return suppression.blockedError()
	}
	path := fmt.Sprintf("/bounces/%d", target.ID)
	var b postmarkBounce
	err = c.recoveryRequest(ctx, http.MethodGet, path, nil, &b)
	switch {
	case errors.Is(err, errBounceNotFound):
		if err = c.recoverArchivedBounce(ctx, address, *target, *suppression, beforeWrite); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if !b.matches(*target, address) || !*b.Inactive || !b.CanActivate {
			return ErrReplySuppressed
		}
		if err = beforeWrite(); err != nil {
			return err
		}
		var result struct {
			Bounce    postmarkBounce
			ErrorCode int
		}
		if err = c.recoveryRequest(ctx, http.MethodPut, path+"/activate", nil, &result); err != nil {
			return err
		}
		if result.ErrorCode != 0 || !result.Bounce.matches(*target, address) || *result.Bounce.Inactive {
			return errVerifyBounce
		}
	}
	return c.VerifyReplyAddress(ctx, address)
}

// Postmark's suppression endpoint only accepts an address. Restrict its use to
// a missing bounce record with a matching server, recipient, reason and
// timestamp. Suppression timestamps can have only whole-second precision.
// Re-read immediately before removal to catch replacements during verification.
func (c *Client) recoverArchivedBounce(ctx context.Context, address string, target ReplyBounce, original replySuppression, beforeWrite func() error) error {
	created, err := time.Parse(time.RFC3339Nano, original.CreatedAt)
	if err != nil || target.ArchivedAt.IsZero() || original.Origin != "Recipient" || original.SuppressionReason != "HardBounce" ||
		created.Unix() != target.ArchivedAt.Unix() {
		return ErrReplySuppressed
	}
	var server struct {
		ID        int64
		ErrorCode int
	}
	if err = c.recoveryRequest(ctx, http.MethodGet, "/server", nil, &server); err != nil {
		return err
	}
	if server.ErrorCode != 0 || server.ID != target.ServerID {
		return ErrReplySuppressed
	}
	if err = beforeWrite(); err != nil {
		return err
	}
	current, err := c.replySuppression(ctx, address)
	if err != nil || current == nil {
		return err
	}
	if *current != original {
		return ErrReplySuppressed
	}
	body, err := json.Marshal(map[string][]map[string]string{"Suppressions": {{"EmailAddress": address}}})
	if err != nil {
		return errVerifyBounce
	}
	var result struct {
		Suppressions []struct{ EmailAddress, Status string }
		ErrorCode    int
	}
	if err = c.recoveryRequest(ctx, http.MethodPost, replySuppressions+"/delete", body, &result); err != nil {
		return err
	}
	if result.ErrorCode != 0 || len(result.Suppressions) != 1 || !strings.EqualFold(result.Suppressions[0].EmailAddress, address) ||
		result.Suppressions[0].Status != "Deleted" {
		return errVerifyBounce
	}
	return nil
}
