package email

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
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

func TestPostmarkRecoveryRejectsUnverifiedBounce(t *testing.T) {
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
			if err := c.RecoverReplyAddress(context.Background(), "billing@example.com", &ReplyBounce{MessageID: "original", Stream: "outbound", ServerID: 42, ID: 91}, func() error { return nil }); err == nil {
				t.Fatal("accepted unverifiable bounce")
			}
		})
	}
}

func TestPostmarkRecoveryRechecksAfterActivation(t *testing.T) {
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
	err := c.RecoverReplyAddress(context.Background(), "billing@example.com", &ReplyBounce{MessageID: "original", Stream: "outbound", ServerID: 42, ID: 91}, func() error { return nil })
	if !errors.Is(err, ErrReplySuppressed) || puts != 1 || checks != 2 {
		t.Fatalf("expected new suppression to win: err=%v checks=%d puts=%d", err, checks, puts)
	}
}

func TestPostmarkRecoveryArchivedBounceRequiresExactEvidence(t *testing.T) {
	const suppression = `{"Suppressions":[{"EmailAddress":"acct@example.com","SuppressionReason":"HardBounce","Origin":"Recipient","CreatedAt":"2026-03-01T10:00:00Z"}]}`
	at := time.Date(2026, time.March, 1, 10, 0, 0, 0, time.UTC)
	for _, tc := range []string{"legacy flag only", "incomplete receipt", "different suppression date", "administrative origin", "wrong server", "provider outage", "not activatable", "manual replacement", "newer hard bounce", "lost access", "failure result", "complaint after removal"} {
		t.Run(tc, func(t *testing.T) {
			c := NewClient("reply-token", "support@example.com")
			target := &ReplyBounce{MessageID: "original", Stream: "outbound", ServerID: 42, ID: 91, ArchivedAt: at}
			switch tc {
			case "legacy flag only":
				target = nil
			case "incomplete receipt":
				target.ArchivedAt = time.Time{}
			case "different suppression date":
				target.ArchivedAt = at.Add(time.Second)
			}
			checks, writes := 0, 0
			c.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				status, body := 200, ""
				switch r.Method + " " + r.URL.Path {
				case "GET /message-streams/outbound/suppressions/dump":
					checks++
					body = suppression
					if tc == "administrative origin" {
						body = strings.Replace(body, "Recipient", "Admin", 1)
					}
					if tc == "manual replacement" && checks == 2 {
						body = strings.Replace(body, "HardBounce", "ManualSuppression", 1)
					}
					if tc == "newer hard bounce" && checks == 2 {
						body = strings.Replace(body, "10:00:00", "10:01:00", 1)
					}
					if tc == "complaint after removal" && writes == 1 {
						body = strings.Replace(body, "HardBounce", "SpamComplaint", 1)
					}
				case "GET /bounces/91":
					status, body = 422, `{"ErrorCode":1001}`
					if tc == "provider outage" {
						status = 503
					}
					if tc == "not activatable" {
						body = `{"ErrorCode":1003}`
					}
				case "GET /server":
					body = `{"ID":42}`
					if tc == "wrong server" {
						body = `{"ID":12}`
					}
				case "POST /message-streams/outbound/suppressions/delete":
					writes++
					if tc != "failure result" && tc != "complaint after removal" {
						t.Fatalf("removed unverified suppression")
					}
					body = `{"Suppressions":[{"EmailAddress":"acct@example.com","Status":"Deleted"}]}`
					if tc == "failure result" {
						body = strings.Replace(body, "Deleted", "Failed", 1)
					}
				default:
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})})
			err := c.RecoverReplyAddress(context.Background(), "acct@example.com", target, func() error {
				if tc == "lost access" {
					return errors.New("access revoked")
				}
				return nil
			})
			if err == nil {
				t.Fatal("expected to remain blocked")
			}
			if (tc == "failure result" || tc == "complaint after removal") && writes != 1 {
				t.Fatal("did not check provider result")
			}
		})
	}
}
