package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type postmarkTestModules struct{}

func (postmarkTestModules) ListAccessibleModules(context.Context, string, string, []string) ([]model.ModuleID, error) {
	return []model.ModuleID{model.ModuleSupport, model.ModuleCRM}, nil
}

func postmarkRecoveryActor(t *testing.T, env *emailFallbackTestEnv, ws, role string) context.Context {
	t.Helper()
	authz := authorization.NewAuthzService(env.messageRepo.DB(), deliveryTestMember{role: role}, postmarkTestModules{})
	env.service.supportInboxService.SetAuthzService(authz)
	ctx := context.Background()
	actor, err := authz.ResolveActor(ctx, ws, "22222222-2222-2222-2222-222222222222")
	if err != nil {
		t.Fatal(err)
	}
	return authorization.WithActor(ctx, actor)
}

func TestSupportDeliveryPostmarkRejectedSubmission(t *testing.T) {
	for _, multi := range []bool{false, true} {
		t.Run(map[bool]string{false: "single", true: "multiple"}[multi], func(t *testing.T) {
			t.Setenv("SUPPORT_EMAIL_RECOVERY_SENDS", "on")
			env, c := deliveryModeFixture(t)
			ws, addr, inbox := c.WorkspaceID, *c.CustomerEmail, env.service.supportInboxService
			ctx := postmarkRecoveryActor(t, env, ws, model.RoleMember)
			if multi {
				c.EmailCC = model.DocsStringArray{"other@recipient.test"}
				if err := env.convRepo.Update(ctx, c); err != nil {
					t.Fatal(err)
				}
			}
			user := "22222222-2222-2222-2222-222222222222"
			msg, err := inbox.CreateConversationMessage(ctx, ws, c.ID, explicitDeliveryRequest(t, "email_only"), "user", &user, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			env.service.now = func() time.Time { return time.Now().UTC().Add(2 * time.Minute) }
			sends, checks := 0, 0
			env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.Method + " " + r.URL.Path {
				case "POST /email":
					sends++
					return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"ErrorCode":406,"Message":"Inactive recipient"}`))}, nil
				case "GET /message-streams/outbound/suppressions/dump":
					checks++
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Suppressions":[]}`))}, nil
				default:
					t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
					return nil, nil
				}
			})})
			if err := env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
				t.Fatal(err)
			}
			read := func() *EmailDeliveryView {
				v, err := inbox.DeliveryHistory(ctx, ws, c.ID, false)
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			v := read()
			st := v.Addresses[addr]
			send := EmailAttemptRequest{Attempt: msg.ID, Key: uuid.NewString()}
			if sends != 1 || checks != 0 || inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, send) == nil {
				t.Fatal("unconfirmed send or provider check")
			}
			if multi {
				if len(v.Unsent) > 0 || st.Blocked || v.Addresses["other@recipient.test"].Blocked {
					t.Fatalf("ambiguous rejection attributed: %+v", v)
				}
				return
			}
			if !st.CanUnblock || st.Reason != "inactive" || len(v.Unsent[msg.ID].Blocked) != 1 {
				t.Fatalf("missing unblock for 406: %+v %+v", st, v.Unsent)
			}
			req := UnblockEmailRequest{Key: uuid.NewString(), Address: addr, Verified: true}
			for i := 0; i < 2; i++ {
				if err := inbox.UnblockDelivery(ctx, ws, c.ID, st.Version, false, req); err != nil {
					t.Fatal(err)
				}
			}
			v = read()
			st = v.Addresses[addr]
			if sends != 1 || checks != 1 || st.Blocked || !v.Unsent[msg.ID].CanSend || len(st.History) != 2 || st.History[1].Actor == "" {
				t.Fatalf("unexpected reconciliation checks=%d sends=%d state=%+v unsent=%+v", checks, sends, st, v.Unsent)
			}
			if err := inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, send); err != nil {
				t.Fatal(err)
			}
			sent := captureExplicitDeliveryEmails(t, env)
			env.service.processRecoveryQueue(ctx)
			if len(*sent) != 1 || (*sent)[0].To != addr {
				t.Fatalf("explicit send failed: %+v", *sent)
			}
		})
	}
}

func TestSupportDeliveryPostmarkInactiveCRM(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ws, addr, inbox := c.WorkspaceID, *c.CustomerEmail, env.service.supportInboxService
	ctx := postmarkRecoveryActor(t, env, ws, model.RoleMember)
	db := env.messageRepo.DB()
	contact := uuid.NewString()
	if err := db.Exec("INSERT INTO crm_contacts(id,workspace_id,first_name,display_id,email) VALUES(?,?,?,?,?)", contact, ws, "Customer", "CON-10", addr).Error; err != nil {
		t.Fatal(err)
	}
	env.service.contactRepo = repository.NewCRMContactRepository(db)
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: addr, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("old"), Status: "sent", CreatedAt: time.Now().UTC().Add(-time.Hour)}
	if err := env.emailLogRepo.Create(ctx, &log); err != nil {
		t.Fatal(err)
	}
	if err := env.service.ProcessBounceEvent(ctx, model.PostmarkBouncePayload{MessageID: "old", MessageStream: "outbound", Type: "Blocked", Email: addr, Inactive: true, BouncedAt: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)}, ""); err != nil {
		t.Fatal(err)
	}
	read := func() *EmailEligibility {
		v, err := inbox.DeliveryHistory(ctx, ws, contact, true)
		if err != nil {
			t.Fatal(err)
		}
		return v.Addresses[addr]
	}
	calls := 0
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Query().Get("EmailAddress") != addr {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Suppressions":[]}`))}, nil
	})})
	st := read()
	if !st.CanUnblock || st.AdminOnly || calls != 0 {
		t.Fatalf("unexpected initial state %+v", st)
	}
	req := UnblockEmailRequest{Key: uuid.NewString(), Address: addr, Verified: true}
	if err := inbox.UnblockDelivery(ctx, ws, contact, st.Version, true, req); err != nil {
		t.Fatal(err)
	}
	if st := read(); st.Blocked || len(st.History) != 2 || st.History[1].Source != "crm" || calls != 1 {
		t.Fatalf("CRM override did not stick: %+v", st)
	}
	var crm model.CRMContact
	if err := db.First(&crm, "id=?", contact).Error; err != nil || crm.EmailStatus != model.CRMContactEmailStatusInvalid {
		t.Fatalf("CRM outreach changed: %v", err)
	}
	again := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, Address: addr, Kind: "inactive", Reason: "inactive", Source: "postmark", OccurredAt: time.Now().UTC().Add(time.Millisecond)}
	if err := db.Create(&again).Error; err != nil {
		t.Fatal(err)
	}
	if st := read(); !st.Blocked || st.CanUnblock || !st.AdminOnly || st.UnblockDisabledReason != "admin_required" {
		t.Fatalf("repeat guard lost %+v", st)
	}
	req.Key = uuid.NewString()
	if err := inbox.UnblockDelivery(ctx, ws, contact, again.ID, true, req); !errors.Is(err, ErrDeliveryUnavailable) || calls != 1 {
		t.Fatalf("member bypassed repeat guard %v", err)
	}
	ctx = postmarkRecoveryActor(t, env, ws, model.RoleAdmin)
	if !read().CanUnblock {
		t.Fatal("repeat admin cannot recheck")
	}
	if err := db.Exec("UPDATE crm_contacts SET email_status_reason='spam complaint' WHERE id=?", contact).Error; err != nil {
		t.Fatal(err)
	}
	if st := read(); st.CanUnblock || st.Reason != "complaint" {
		t.Fatalf("lost CRM complaint: %+v", st)
	}
}

// A live bounce can replace a missing webhook, but only when the exact
// Postmark message is also a local Support email to this recipient.
func TestSupportDeliveryPostmarkLiveBounce(t *testing.T) {
	const addr = "customer@recipient.test"
	const suppression = `{"Suppressions":[{"EmailAddress":"customer@recipient.test","SuppressionReason":"HardBounce","Origin":"Recipient","CreatedAt":"2026-03-20T10:00:00Z"}]}`
	const bounce = `{"ID":91,"ServerID":42,"Email":"customer@recipient.test","MessageID":"original","MessageStream":"outbound","Type":"HardBounce","Inactive":true,"CanActivate":true,"BouncedAt":"2026-03-20T10:00:00.002Z"}`
	for _, tc := range []struct {
		name string
		want error
	}{
		{"verified", nil}, {"manual", ErrPostmarkManual}, {"complaint", ErrPostmarkComplaint}, {"outage", ErrProviderCheck},
		{"different workspace", ErrProviderSuppression}, {"wrong address", ErrProviderSuppression}, {"unrelated bounce", ErrProviderSuppression},
		{"changed suppression", ErrProviderSuppression}, {"new complaint", ErrDeliveryUnavailable}, {"new block", ErrDeliveryUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, c := deliveryModeFixture(t)
			ws, inbox := c.WorkspaceID, env.service.supportInboxService
			ctx := postmarkRecoveryActor(t, env, ws, model.RoleMember)
			db := env.messageRepo.DB()
			block := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Address: addr, Kind: "inactive", Reason: "inactive", Source: "postmark", OccurredAt: time.Now().UTC().Add(-time.Minute)}
			if err := db.Create(&block).Error; err != nil {
				t.Fatal(err)
			}
			log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: addr, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("original"), Status: "sent", CreatedAt: time.Now().UTC().Add(-time.Hour)}
			if tc.name == "different workspace" {
				log.WorkspaceID = uuid.NewString()
			}
			if tc.name == "wrong address" {
				log.ToEmail = "other@recipient.test"
			}
			if err := env.emailLogRepo.Create(ctx, &log); err != nil {
				t.Fatal(err)
			}
			writes, checks := 0, 0
			env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				code, body := 200, ""
				switch r.Method + " " + r.URL.Path {
				case "GET /message-streams/outbound/suppressions/dump":
					checks++
					body = suppression
					if r.URL.Query().Get("EmailAddress") != addr {
						t.Fatal("wrong recipient")
					}
					if writes != 0 {
						body = `{"Suppressions":[]}`
					}
					switch tc.name {
					case "manual":
						body = strings.Replace(body, "HardBounce", "ManualSuppression", 1)
					case "complaint":
						body = strings.Replace(body, "HardBounce", "SpamComplaint", 1)
					case "outage":
						code = 503
					case "changed suppression":
						if checks > 1 {
							body = strings.Replace(body, "10:00:00", "10:05:00", 1)
						}
					}
				case "GET /bounces":
					q := r.URL.Query()
					if q.Get("emailFilter") != addr || q.Get("messagestream") != "outbound" || q.Get("type") != "HardBounce" || q.Get("inactive") != "true" {
						t.Fatal("unscoped query")
					}
					body = `{"TotalCount":1,"Bounces":[` + bounce + `]}`
					if tc.name == "unrelated bounce" {
						body = strings.Replace(body, "10:00:00", "11:00:00", 1)
					}
				case "GET /bounces/91":
					body = bounce
					if tc.name == "new complaint" || tc.name == "new block" {
						latest := block
						latest.ID = uuid.NewString()
						latest.OccurredAt = time.Now().UTC()
						if tc.name == "new complaint" {
							latest.Kind, latest.Reason = "spam_complaint", "complaint"
						}
						if err := db.Create(&latest).Error; err != nil {
							t.Fatal(err)
						}
					}
				case "PUT /bounces/91/activate":
					writes++
					body = `{"Bounce":` + strings.Replace(bounce, `"Inactive":true`, `"Inactive":false`, 1) + `}`
				default:
					t.Fatalf("unexpected Postmark request %s %s", r.Method, r.URL.Path)
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
			})})
			req := UnblockEmailRequest{Key: uuid.NewString(), Address: addr, Verified: true}
			err := inbox.UnblockDelivery(ctx, ws, c.ID, block.ID, false, req)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			view, err := inbox.DeliveryHistory(ctx, ws, c.ID, false)
			if err != nil {
				t.Fatal(err)
			}
			st := view.Addresses[addr]
			if tc.want != nil {
				if !st.Blocked || writes != 0 {
					t.Fatalf("invalid activation writes=%d state=%+v", writes, st)
				}
			} else if st.Blocked || writes != 1 || checks != 3 || len(st.History) != 2 || st.History[1].Actor == "" {
				t.Fatalf("unverified result writes=%d checks=%d state=%+v", writes, checks, st)
			}
		})
	}
}
