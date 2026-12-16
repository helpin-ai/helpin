package email

import (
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
)

// ReplyStream is the default selected by Support sends, which omit MessageStream.
// Never use a stream supplied by a workspace client.
const ReplyStream = "outbound"

var (
	ErrReplySuppressed = errors.New("reply address is suppressed")
	errVerifyBounce    = errors.New("could not verify delivery for this recipient")
)

// Recovery queries include addresses and a server credential. Reject redirects
// and unexpected responses, and never surface the request URL or raw payload.
func (c *Client) recoveryRequest(ctx context.Context, method, path string, target any) error {
	if c == nil || c.httpClient == nil || c.serverToken == "" {
		return errVerifyBounce
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.postmarkapp.com"+path, nil)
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
	if resp.StatusCode != http.StatusOK {
		return errVerifyBounce
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, target) != nil {
		return errVerifyBounce
	}
	return nil
}

// Suppression checks outlive individual bounce records. Only an explicit empty
// result proves delivery is currently allowed on the configured reply stream.
func (c *Client) replySuppression(ctx context.Context, address string) (string, error) {
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || address == "" {
		return "", errVerifyBounce
	}
	var response struct {
		Suppressions []struct{ EmailAddress, SuppressionReason string }
		ErrorCode    int
	}
	path := "/message-streams/" + ReplyStream + "/suppressions/dump?EmailAddress=" + url.QueryEscape(address)
	if err := c.recoveryRequest(ctx, http.MethodGet, path, &response); err != nil || response.ErrorCode != 0 || response.Suppressions == nil {
		return "", errVerifyBounce
	}
	if len(response.Suppressions) == 0 {
		return "", nil
	}
	if len(response.Suppressions) != 1 {
		return "", errVerifyBounce
	}
	match := response.Suppressions[0]
	if !strings.EqualFold(match.EmailAddress, address) || match.SuppressionReason == "" {
		return "", errVerifyBounce
	}
	return match.SuppressionReason, nil
}

// VerifyReplyAddress is the only provider operation used by workspace users.
// A shared stream's suppression must never be edited through a workspace action.
func (c *Client) VerifyReplyAddress(ctx context.Context, address string) error {
	reason, err := c.replySuppression(ctx, address)
	if err != nil {
		return err
	}
	if reason != "" {
		return ErrReplySuppressed
	}
	return nil
}

type postmarkBounce struct {
	ID, ServerID                          json.Number
	MessageID, Email, MessageStream, Type string
	Inactive                              *bool
	CanActivate                           bool
}

// ActivateOperatorBounce is reserved for the platform email operator route.
// Activate by exact bounce ID, never by deleting a suppression by address.
func (c *Client) ActivateOperatorBounce(ctx context.Context, address, providerID, stream string, server, id int64) error {
	if id <= 0 || server <= 0 || providerID == "" || stream != ReplyStream {
		return errVerifyBounce
	}
	reason, err := c.replySuppression(ctx, address)
	if err != nil {
		return err
	}
	if reason == "" {
		return nil
	}
	if reason != "HardBounce" {
		return ErrReplySuppressed
	}
	path := fmt.Sprintf("/bounces/%d", id)
	var b postmarkBounce
	if err = c.recoveryRequest(ctx, http.MethodGet, path, &b); err != nil {
		return err
	}
	if b.ID.String() != strconv.FormatInt(id, 10) || b.ServerID.String() != strconv.FormatInt(server, 10) ||
		b.MessageStream != stream || b.MessageID != providerID || !strings.EqualFold(b.Email, address) ||
		b.Type != "HardBounce" || b.Inactive == nil || !*b.Inactive || !b.CanActivate {
		return errVerifyBounce
	}
	var result struct {
		Bounce    postmarkBounce
		ErrorCode int
	}
	if err = c.recoveryRequest(ctx, http.MethodPut, path+"/activate", &result); err != nil {
		return err
	}
	if result.ErrorCode != 0 || result.Bounce.Inactive == nil || *result.Bounce.Inactive || result.Bounce.ID != b.ID || result.Bounce.ServerID != b.ServerID || result.Bounce.MessageID != providerID ||
		result.Bounce.MessageStream != stream || !strings.EqualFold(result.Bounce.Email, address) || result.Bounce.Type != "HardBounce" {
		return errVerifyBounce
	}
	return c.VerifyReplyAddress(ctx, address)
}
