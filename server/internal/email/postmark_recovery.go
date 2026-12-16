package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// Postmark scopes suppressions to a server and stream, not a Helpin workspace.
// Only a deployment with a dedicated outbound stream may opt into activation.
func (c *Client) DedicatedRecovery(workspace string, server int64, stream string) bool {
	return c != nil && workspace != "" && server > 0 && stream == "outbound" &&
		os.Getenv("SUPPORT_POSTMARK_RECOVERY_WORKSPACE_ID") == workspace &&
		os.Getenv("SUPPORT_POSTMARK_RECOVERY_SERVER_ID") == strconv.FormatInt(server, 10)
}

type postmarkBounce struct {
	ID, ServerID                          json.Number
	MessageID, Email, MessageStream, Type string
	Inactive                              *bool
	CanActivate                           bool
}

var errVerifyBounce = errors.New("could not verify bounce for this recipient")

func (c *Client) RecoverHardBounce(ctx context.Context, ws, address, providerID, stream string, server, id int64) error {
	if !c.DedicatedRecovery(ws, server, stream) || id <= 0 || providerID == "" || address == "" {
		return errVerifyBounce
	}
	path := fmt.Sprintf("https://api.postmarkapp.com/bounces/%d", id)
	call := func(method, url string, target any) error {
		req, err := http.NewRequestWithContext(ctx, method, url, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Postmark-Server-Token", c.serverToken)
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return errVerifyBounce
		}
		return json.NewDecoder(resp.Body).Decode(target)
	}
	valid := func(b postmarkBounce) bool {
		return b.ID.String() == strconv.FormatInt(id, 10) && b.ServerID.String() == strconv.FormatInt(server, 10) &&
			b.MessageStream == stream && b.MessageID == providerID && strings.EqualFold(b.Email, address) && b.Type == "HardBounce" && b.Inactive != nil
	}
	var b postmarkBounce
	if err := call(http.MethodGet, path, &b); err != nil || !valid(b) {
		return errVerifyBounce
	}
	if !*b.Inactive {
		return nil
	}
	if !b.CanActivate {
		return errVerifyBounce
	}
	var result struct{ Bounce postmarkBounce }
	if err := call(http.MethodPut, path+"/activate", &result); err != nil || !valid(result.Bounce) || *result.Bounce.Inactive {
		return errVerifyBounce
	}
	return nil
}
