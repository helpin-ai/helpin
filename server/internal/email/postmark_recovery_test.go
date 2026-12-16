package email

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPostmarkCheckReplySuppression(t *testing.T) {
	const address = "acct+team@example.com"
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"clear", 200, `{"Suppressions":[]}`, nil},
		{"suppressed", 200, `{"Suppressions":[{"EmailAddress":"ACCT+team@example.com","SuppressionReason":"HardBounce"}]}`, ErrReplySuppressed},
		{"complaint", 200, `{"Suppressions":[{"EmailAddress":"acct+team@example.com","SuppressionReason":"SpamComplaint"}]}`, ErrReplySuppressed},
		{"wrong recipient", 200, `{"Suppressions":[{"EmailAddress":"other@example.com","SuppressionReason":"HardBounce"}]}`, errVerifyBounce},
		{"incomplete", 200, `{"Suppressions":[{"EmailAddress":"acct+team@example.com"}]}`, errVerifyBounce},
		{"null", 200, `{"Suppressions":null}`, errVerifyBounce},
		{"missing", 200, `{}`, errVerifyBounce},
		{"error", 200, `{"ErrorCode":501,"Suppressions":[]}`, errVerifyBounce},
		{"unavailable", 503, `{"Suppressions":[]}`, errVerifyBounce},
		{"invalid", 200, `{"Suppressions":[]}{`, errVerifyBounce},
		{"redirect", 302, `{"Suppressions":[]}`, errVerifyBounce},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient("reply-token", "support@example.com")
			c.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.Host != "api.postmarkapp.com" || r.URL.Path != "/message-streams/outbound/suppressions/dump" || r.URL.Query().Get("EmailAddress") != address || r.Header.Get("X-Postmark-Server-Token") != "reply-token" {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": []string{"https://example.com/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})})
			if err := c.VerifyReplyAddress(context.Background(), address); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}

func TestPostmarkOperatorRejectsUnverifiedBounce(t *testing.T) {
	const raw = `{"ID":91,"ServerID":42,"Email":"billing@example.com","MessageID":"original","MessageStream":"outbound","Type":"HardBounce","Inactive":true,"CanActivate":true}`
	for _, tc := range []struct{ name, reason, from, to string }{
		{"complaint", "SpamComplaint", "", ""},
		{"manual", "ManualSuppression", "", ""},
		{"other provider reason", "unknown", "", ""},
		{"wrong id", "HardBounce", "91", "92"},
		{"wrong server", "HardBounce", "42", "43"},
		{"wrong stream", "HardBounce", "outbound", "other"},
		{"wrong message", "HardBounce", "original", "different"},
		{"wrong recipient", "HardBounce", "billing", "other"},
		{"soft bounce", "HardBounce", "HardBounce", "SoftBounce"},
		{"active", "HardBounce", `"Inactive":true`, `"Inactive":false`},
		{"cannot activate", "HardBounce", `"CanActivate":true`, `"CanActivate":false`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient("reply-token", "support@example.com")
			c.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" {
					t.Fatalf("unexpected provider write: %s", r.Method)
				}
				body := `{"Suppressions":[{"EmailAddress":"billing@example.com","SuppressionReason":"` + tc.reason + `"}]}`
				if r.URL.Path == "/bounces/91" {
					if tc.reason != "HardBounce" {
						t.Fatal("queried bounce for a different restriction")
					}
					body = strings.Replace(raw, tc.from, tc.to, 1)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})})
			if err := c.ActivateOperatorBounce(context.Background(), "billing@example.com", "original", "outbound", 42, 91); err == nil {
				t.Fatal("accepted unverifiable bounce")
			}
		})
	}
}

func TestPostmarkOperatorRechecksAfterActivation(t *testing.T) {
	const raw = `{"ID":91,"ServerID":42,"Email":"billing@example.com","MessageID":"original","MessageStream":"outbound","Type":"HardBounce","Inactive":true,"CanActivate":true}`
	c := NewClient("reply-token", "support@example.com")
	puts, checks := 0, 0
	c.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.Method + " " + r.URL.Path {
		case "GET /message-streams/outbound/suppressions/dump":
			checks++
			reason := "HardBounce"
			if puts != 0 {
				reason = "SpamComplaint"
			}
			body = `{"Suppressions":[{"EmailAddress":"billing@example.com","SuppressionReason":"` + reason + `"}]}`
		case "GET /bounces/91":
			body = raw
		case "PUT /bounces/91/activate":
			puts++
			body = `{"Bounce":` + strings.Replace(raw, `"Inactive":true`, `"Inactive":false`, 1) + "}"
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	err := c.ActivateOperatorBounce(context.Background(), "billing@example.com", "original", "outbound", 42, 91)
	if !errors.Is(err, ErrReplySuppressed) || puts != 1 || checks != 2 {
		t.Fatalf("expected new suppression to win: err=%v checks=%d puts=%d", err, checks, puts)
	}
}
