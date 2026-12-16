package service

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSupportDeliveryRecipientIsolationAndRecoveryHistory(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := context.Background()
	db := env.messageRepo.DB()
	cc := "billing@example.com"
	to := *c.CustomerEmail
	now := time.Now().UTC().Truncate(time.Second)
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID, Direction: "outbound", ToEmail: to, CCEmails: model.DocsStringArray{cc}, BCCEmails: model.DocsStringArray{"private@example.com"}, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("provider"), CreatedAt: now.Add(-time.Hour), Status: "sent"}
	if err := env.emailLogRepo.Create(ctx, &log); err != nil {
		t.Fatal(err)
	}
	if err := env.service.ProcessOpenEvent(ctx, model.PostmarkOpenPayload{MessageID: "provider", Recipient: to}, ""); err != nil {
		t.Fatal(err)
	}
	raw := `{"ID":98765,"MessageID":"provider","ServerID":42,"MessageStream":"outbound","Email":"Billing@example.com","Type":"HardBounce","Inactive":true,"CanActivate":true}`
	var payload model.PostmarkBouncePayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	payload.BouncedAt = now.Format(time.RFC3339)
	for i := 0; i < 2; i++ {
		if err := env.service.ProcessBounceEvent(ctx, payload, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, addr := range []string{"", "unknown@example.com", to} {
		bad := payload
		bad.Email = addr
		if addr == to {
			bad.Recipient = cc
		}
		if err := env.service.ProcessBounceEvent(ctx, bad, ""); err != nil {
			t.Fatal(err)
		}
	}
	policy := func() map[string]*EmailEligibility {
		states, err := deliveryPolicy(db, c.WorkspaceID, []string{to, cc})
		if err != nil {
			t.Fatal(err)
		}
		return states
	}
	states := policy()
	if states[to].Blocked || !states[cc].Blocked || states[cc].BounceCount != 1 || states[cc].block.BounceID != 98765 || states[cc].AdminOnly {
		t.Fatalf("states=%+v %+v", states[to], states[cc])
	}
	if err := checkDeliveryAddresses(db, uuid.NewString(), []string{cc}); err != nil {
		t.Fatal(err)
	}
	var events []model.SupportDeliveryEvent
	if err := db.Find(&events).Error; err != nil || len(events) != 2 {
		t.Fatalf("events=%v err=%v", events, err)
	}
	view := projectDelivery([]model.SupportEmailLog{log}, events, states, map[string]string{log.MessageIDs[0]: "author"}, "viewer", true, nil)[log.MessageIDs[0]]
	if len(view.Recipients) != 2 || view.Recipients[0].Status != "opened" || view.Recipients[1].Status != "bounced" || view.Recipients[1].CanResend {
		t.Fatalf("view=%+v", view)
	}
	unblock := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID, LogID: log.ID, Address: cc, Kind: "unblocked", Reason: "hard_bounce", ActorName: "Teammate", OccurredAt: now.Add(time.Minute)}
	if err := db.Create(&unblock).Error; err != nil {
		t.Fatal(err)
	}
	states = policy()
	if states[cc].Blocked || states[cc].BounceCount != 1 || len(states[cc].History) != 2 {
		t.Fatalf("after unblock=%+v", states[cc])
	}
	resend := log
	resend.ID = uuid.NewString()
	resend.ToEmail = cc
	resend.CCEmails = nil
	resend.BCCEmails = nil
	resend.CreatedAt = now.Add(2 * time.Minute)
	resend.PostmarkMessageID = strPtr("resend")
	if err := env.emailLogRepo.Create(ctx, &resend); err != nil {
		t.Fatal(err)
	}
	view = projectDelivery([]model.SupportEmailLog{log, resend}, events, states, map[string]string{log.MessageIDs[0]: "author"}, "viewer", true, nil)[log.MessageIDs[0]]
	if len(view.Recipients) != 2 || view.Recipients[0].Status != "opened" || view.Recipients[1].Status != "sent" || view.Recipients[1].Role != "Cc" {
		t.Fatalf("resend=%+v", view)
	}
	payload.MessageID = "resend"
	payload.ID = "98766"
	payload.BouncedAt = now.Add(3 * time.Minute).Format(time.RFC3339)
	if err := env.service.ProcessBounceEvent(ctx, payload, ""); err != nil {
		t.Fatal(err)
	}
	if st := policy()[cc]; !st.Blocked || !st.AdminOnly || st.BounceCount != 2 || len(st.History) != 3 {
		t.Fatalf("repeat=%+v", st)
	}
}

func TestSupportDeliveryLastOptionalRecipientAndChat(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := context.Background()
	cc := "billing@example.com"
	c.EmailCC = model.DocsStringArray{cc}
	if err := env.convRepo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	db := env.messageRepo.DB()
	if err := db.Create(&model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, Address: cc, Kind: "bounce", Reason: "hard_bounce", OccurredAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	req := explicitDeliveryRequest(t, "chat_and_email")
	if err := checkReplyPolicy(ctx, db, c, req); !errors.Is(err, ErrEmailRecipientBlocked) {
		t.Fatalf("mixed=%v", err)
	}
	if err := checkReplyPolicy(ctx, db, c, explicitDeliveryRequest(t, "chat_only")); err != nil {
		t.Fatal(err)
	}
	req.ExcludedEmails = []string{*c.CustomerEmail}
	if err := checkReplyPolicy(ctx, db, c, req); !errors.Is(err, ErrEmailAudienceChanged) {
		t.Fatalf("excluded primary=%v", err)
	}
	req.ExcludedEmails = []string{cc}
	sent := captureExplicitDeliveryEmails(t, env)
	msg, err := env.service.supportInboxService.CreateConversationMessage(ctx, c.WorkspaceID, c.ID, req, "user", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	env.service.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if err = env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0].To != *c.CustomerEmail || (*sent)[0].CC != "" {
		t.Fatalf("sent=%+v", *sent)
	}
	stored, err := env.convRepo.GetByID(ctx, c.WorkspaceID, c.ID, "", "owner")
	if err != nil || len(stored.EmailCC) != 1 {
		t.Fatalf("changed defaults: %+v %v", stored, err)
	}
}

func TestSupportDeliveryReceiptBeforeLog(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := context.Background()
	p := model.PostmarkBouncePayload{MessageID: "early", Type: "HardBounce", Email: *c.CustomerEmail}
	if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	l := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID, Direction: "outbound", ToEmail: p.Email, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: &p.MessageID, Status: "sent"}
	if err := env.emailLogRepo.Create(ctx, &l); err != nil {
		t.Fatal(err)
	}
	env.service.reconcileDeliveryReceipts(ctx)
	env.service.reconcileDeliveryReceipts(ctx)
	states, err := deliveryPolicy(env.messageRepo.DB(), c.WorkspaceID, []string{p.Email})
	if err != nil || !states[p.Email].Blocked || states[p.Email].BounceCount != 1 {
		t.Fatalf("states=%v err=%v", states, err)
	}
}

type deliveryTestMember struct{}

func (deliveryTestMember) GetMembership(context.Context, string, string) (*authorization.MemberInfo, error) {
	return &authorization.MemberInfo{ID: "owner-member", Role: model.RoleOwner, Status: "active"}, nil
}
func (deliveryTestMember) GetTeamMemberships(context.Context, string) ([]authorization.TeamRole, error) {
	return nil, nil
}

func TestSupportDeliveryRecoveryTargetAndCRM(t *testing.T) {
	env, c := deliveryModeFixture(t)
	t.Setenv("SUPPORT_EMAIL_RECOVERY_SENDS", "on")
	t.Setenv("CRM_SUPPORT_EMAILS", "on")
	ctx := context.Background()
	db := env.messageRepo.DB()
	ws := c.WorkspaceID
	owner := "22222222-2222-2222-2222-222222222222"
	inbox := env.service.supportInboxService
	authz := authorization.NewAuthzService(db, deliveryTestMember{}, nil)
	inbox.SetAuthzService(authz)
	actor, err := authz.ResolveActor(ctx, ws, owner)
	if err != nil {
		t.Fatal(err)
	}
	ctx = authorization.WithActor(ctx, actor)
	cc := "billing@example.com"
	contact := uuid.NewString()
	if err := db.Exec("INSERT INTO crm_contacts(id,workspace_id,first_name,display_id,email) VALUES(?,?,?,?,?)", contact, ws, "Billing", "CON-10", cc).Error; err != nil {
		t.Fatal(err)
	}
	env.service.contactRepo = repository.NewCRMContactRepository(db)
	c.EmailCC = model.DocsStringArray{cc}
	if err = env.convRepo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	sent := captureExplicitDeliveryEmails(t, env)
	req := explicitDeliveryRequest(t, "chat_and_email")
	msg, err := inbox.CreateConversationMessage(ctx, ws, c.ID, req, "user", &owner, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	env.service.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if err = env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0].CC != cc {
		t.Fatalf("expected one initial email with Cc, got %v", *sent)
	}
	payload := model.PostmarkBouncePayload{MessageID: "explicit-1", MessageStream: "outbound", ServerID: "42", ID: "91", Type: "HardBounce", Email: cc, BouncedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err = env.service.ProcessBounceEvent(ctx, payload, ""); err != nil {
		t.Fatal(err)
	}
	snapshot := func() *EmailDeliveryView {
		view, e := inbox.DeliveryHistory(ctx, ws, c.ID, false)
		if e != nil {
			t.Fatal(e)
		}
		return view
	}
	view := snapshot()
	blocked := view.Addresses[cc]
	if blocked == nil || !blocked.Blocked || blocked.CanUnblock {
		t.Fatalf("shared stream: %+v", blocked)
	}
	t.Setenv("SUPPORT_POSTMARK_RECOVERY_WORKSPACE_ID", ws)
	t.Setenv("SUPPORT_POSTMARK_RECOVERY_SERVER_ID", "42")
	if !snapshot().Addresses[cc].CanUnblock {
		t.Fatal("verified stream binding unavailable")
	}
	attempt := view.Messages[msg.ID].Recipients[1].Attempt
	action := EmailAttemptRequest{Address: cc, Attempt: attempt, Key: uuid.NewString()}
	if inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, action) == nil {
		t.Fatal("allowed blocked resend")
	}
	calls := 0
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		response := `{"ID":91,"ServerID":42,"Email":"billing@example.com","MessageID":"explicit-1","MessageStream":"outbound","Type":"HardBounce","Inactive":true,"CanActivate":true}`
		if r.Method == "PUT" && r.URL.Path == "/bounces/91/activate" {
			response = `{"Bounce":` + strings.Replace(response, `"Inactive":true`, `"Inactive":false`, 1) + "}"
		} else if r.Method != "GET" || r.URL.Path != "/bounces/91" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})})
	u := UnblockEmailRequest{Key: uuid.NewString(), Address: cc, Verified: true}
	if inbox.UnblockDelivery(ctx, ws, contact, "stale", true, u) == nil {
		t.Fatal("accepted stale block")
	}
	for i := 0; i < 2; i++ {
		if err = inbox.UnblockDelivery(ctx, ws, contact, blocked.Version, true, u); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("expected one activation, calls=%d", calls)
	}
	view = snapshot()
	if st := view.Addresses[cc]; st.Blocked || len(st.History) != 2 || st.History[1].Actor != "Owner" || !view.Messages[msg.ID].Recipients[1].CanResend {
		t.Fatalf("after recovery: %+v %+v", st, view.Messages[msg.ID])
	}
	var crm model.CRMContact
	if err = db.First(&crm, "id=?", contact).Error; err != nil || crm.EmailStatus != model.CRMContactEmailStatusInvalid {
		t.Fatalf("outreach status changed: %v %v", crm.EmailStatus, err)
	}
	invalid := action
	invalid.Address = *c.CustomerEmail
	if inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, invalid) == nil {
		t.Fatal("allowed duplicate to successful To")
	}
	for i := 0; i < 2; i++ {
		if err = inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, action); err != nil {
			t.Fatal(err)
		}
	}
	again := captureExplicitDeliveryEmails(t, env)
	*again = append(*again, (*sent)[0]) // mock provider assigns monotonically increasing IDs
	env.service.processRecoveryQueue(ctx)
	env.service.processRecoveryQueue(ctx)
	if len(*again) != 2 || (*again)[1].To != cc || (*again)[1].CC != "" || (*again)[1].BCC != "" || (*again)[1].TextBody != (*sent)[0].TextBody {
		t.Fatalf("expected only one copy sent to Cc, got %+v", *again)
	}
	view = snapshot()
	if r := view.Messages[msg.ID].Recipients[1]; r.Status != "sent" || r.CanResend || r.Attempt == attempt {
		t.Fatalf("result: %+v", r)
	}
	mail := &CRMEmailService{support: inbox}
	detail, err := mail.GetThreadDetail(ctx, ws, "support:"+contact+":"+c.ID, owner)
	if err != nil || len(detail.Messages) != 2 || detail.Messages[0].SupportStatus != "bounced" || detail.Messages[1].SupportStatus != "sent" || detail.Thread.CanReply || detail.Messages[1].SupportMessageID != msg.ID {
		t.Fatalf("contact thread: %+v %v", detail, err)
	}
	authz.SetDeploymentModules([]model.ModuleID{model.ModuleCRM})
	if _, err = mail.GetThreadDetail(ctx, ws, "support:"+contact+":"+c.ID, owner); err == nil {
		t.Fatal("lost access but could still read thread")
	}
}

func TestSupportDeliveryUnknownAcceptanceNeverReplays(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		failLog        bool
	}{
		{"malformed", `{"ErrorCode":`, false},
		{"no receipt", `{"ErrorCode":0}`, false},
		{"rollback", `{"ErrorCode":0,"MessageID":"accepted"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, c := deliveryModeFixture(t)
			ctx := context.Background()
			db := env.messageRepo.DB()
			msg, err := env.service.supportInboxService.CreateConversationMessage(ctx, c.WorkspaceID, c.ID, explicitDeliveryRequest(t, "email_only"), "user", nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.failLog {
				if err = db.Exec("CREATE TRIGGER reject_receipt BEFORE INSERT ON support_email_logs BEGIN SELECT RAISE(FAIL,'simulate failure after send'); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			env.service.now = func() time.Time { return time.Now().Add(time.Minute) }
			env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})})
			for i := 0; i < 2; i++ {
				if err = env.service.fireEmail(ctx, c.ID, []string{msg.ID}); err != nil {
					t.Fatal(err)
				}
			}
			row, err := env.messageRepo.GetByID(ctx, msg.ID)
			if err != nil || calls != 1 || explicitDeliveryMetadata(*row).Status != "checking" {
				t.Fatalf("calls=%d result=%+v err=%v", calls, row, err)
			}
			var op model.SupportEmailOperation
			if e := db.Where("message_id=?", msg.ID).First(&op).Error; e != nil || op.State != "uncertain" {
				t.Fatalf("missing claim %+v %v", op, e)
			}
		})
	}
}

func TestSupportDeliveryComplaintSurvivesLaterBounce(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := context.Background()
	address := *c.CustomerEmail
	l := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID, Direction: "outbound", ToEmail: address, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("complaint"), Status: "sent"}
	if err := env.emailLogRepo.Create(ctx, &l); err != nil {
		t.Fatal(err)
	}
	p := model.PostmarkBouncePayload{MessageID: "complaint", Type: "SoftBounce", Email: address}
	if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	db := env.messageRepo.DB()
	if err := checkDeliveryAddresses(db, c.WorkspaceID, []string{address}); err != nil {
		t.Fatal(err)
	}
	if err := env.service.ProcessSpamComplaintEvent(ctx, model.PostmarkSpamComplaintPayload{MessageID: "complaint", Email: address}, ""); err != nil {
		t.Fatal(err)
	}
	p.Type = "HardBounce"
	if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	states, err := deliveryPolicy(db, c.WorkspaceID, []string{address})
	if err != nil || states[address].Reason != "complaint" || !states[address].Blocked {
		t.Fatalf("complaint lost: %+v %v", states[address], err)
	}
}
