package service

import (
	"context"
	"encoding/json"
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

func TestSupportDeliveryRecipientIsolationAndRecoveryHistory(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ctx := context.Background()
	db := env.messageRepo.DB()
	cc := "billing@recipient.test"
	to := *c.CustomerEmail
	now := time.Now().UTC().Truncate(time.Second)
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, ConversationID: c.ID, Direction: "outbound", ToEmail: to, CCEmails: model.DocsStringArray{cc}, BCCEmails: model.DocsStringArray{"private@recipient.test"}, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("provider"), CreatedAt: now.Add(-time.Hour), Status: "sent"}
	if err := env.emailLogRepo.Create(ctx, &log); err != nil {
		t.Fatal(err)
	}
	if err := env.service.ProcessOpenEvent(ctx, model.PostmarkOpenPayload{MessageID: "provider", Recipient: to}, ""); err != nil {
		t.Fatal(err)
	}
	raw := `{"ID":98765,"MessageID":"provider","ServerID":42,"MessageStream":"outbound","Email":"Billing@recipient.test","Type":"HardBounce","Inactive":true,"CanActivate":true}`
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
	for _, addr := range []string{"", "unknown@recipient.test", to} {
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
	otherWS := uuid.NewString()
	seedWorkspace(t, db, otherWS, "Other", "other", uuid.NewString())
	if err := checkDeliveryAddresses(db, otherWS, []string{cc}); err != nil {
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
	cc := "billing@recipient.test"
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

type deliveryTestMember struct{ role string }

func (m deliveryTestMember) GetMembership(context.Context, string, string) (*authorization.MemberInfo, error) {
	role := m.role
	if role == "" {
		role = model.RoleOwner
	}
	return &authorization.MemberInfo{ID: "owner-member", Role: role, Status: "active"}, nil
}
func (deliveryTestMember) GetTeamMemberships(context.Context, string) ([]authorization.TeamRole, error) {
	return nil, nil
}

func TestSupportDeliveryRecoveryTargetAndCRM(t *testing.T) {
	for _, scenario := range []string{"workspace unblock", "retry expired claim", "inactive after bounce", "operator fallback", "source opted out while checking", "complaint during activation", "unlinked receipt"} {
		t.Run(scenario, func(t *testing.T) { testSupportDeliveryRecovery(t, scenario) })
	}
}

func testSupportDeliveryRecovery(t *testing.T, scenario string) {
	operator := scenario == "operator fallback"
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
	cc := "billing@recipient.test"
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
	if blocked == nil || !blocked.Blocked || !blocked.CanUnblock {
		t.Fatalf("cannot check current suppression: %+v", blocked)
	}
	attempt := view.Messages[msg.ID].Recipients[1].Attempt
	action := EmailAttemptRequest{Address: cc, Attempt: attempt, Key: uuid.NewString()}
	if inbox.QueueEmailAttempt(ctx, ws, c.ID, msg.ID, action) == nil {
		t.Fatal("allowed blocked resend")
	}
	others := map[string]string{uuid.NewString(): "hard_bounce", uuid.NewString(): "manual", uuid.NewString(): "complaint"}
	for otherID, reason := range others {
		kind := "bounce"
		if reason == "complaint" {
			kind = "spam_complaint"
		}
		if err := db.Create(&model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: otherID, Address: cc, Kind: kind, Reason: reason, OccurredAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	puts, checks := 0, 0
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		response := `{"ID":91,"ServerID":42,"Email":"billing@recipient.test","MessageID":"explicit-1","MessageStream":"outbound","Type":"HardBounce","Inactive":true,"CanActivate":true}`
		if r.Method == "GET" && r.URL.Path == "/message-streams/outbound/suppressions/dump" {
			checks++
			if r.URL.Query().Get("EmailAddress") != cc {
				t.Fatalf("wrong address: %s", r.URL)
			}
			response = `{"Suppressions":[]}`
			if puts == 0 {
				response = `{"Suppressions":[{"EmailAddress":"billing@recipient.test","SuppressionReason":"HardBounce"}]}`
			}
		} else if r.Method == "PUT" && r.URL.Path == "/bounces/91/activate" {
			puts++
			if scenario == "complaint during activation" {
				if err := db.Create(&model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, Address: cc, Kind: "spam_complaint", Reason: "complaint", OccurredAt: time.Now().UTC()}).Error; err != nil {
					t.Fatal(err)
				}
			}
			response = `{"Bounce":` + strings.Replace(response, `"Inactive":true`, `"Inactive":false`, 1) + "}"
		} else if r.Method != "GET" || r.URL.Path != "/bounces/91" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		} else if scenario == "source opted out while checking" {
			if err := env.convRepo.UpdateFields(ctx, ws, c.ID, map[string]any{"email_unsubscribed": true}); err != nil {
				t.Fatal(err)
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})})
	u := UnblockEmailRequest{Key: uuid.NewString(), Address: cc, Verified: true}
	if inbox.UnblockDelivery(ctx, ws, contact, "stale", true, u) == nil {
		t.Fatal("accepted stale block")
	}
	if checks != 0 || puts != 0 {
		t.Fatal("provider contacted for stale version")
	}
	rows, err := env.service.webhookRepo.ListByConversation(ctx, ws, c.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("webhooks: %+v %v", rows, err)
	}
	if got := env.service.AdminBounceAddress(ctx, &rows[0]); got != cc {
		t.Fatalf("missing operator action: %q", got)
	}
	if env.service.ReactivateAdminBounce(ctx, rows[0].ID, owner, *c.CustomerEmail) == nil || checks != 0 {
		t.Fatal("accepted mismatched operator confirmation")
	}
	historySize := 2
	if scenario == "inactive after bounce" {
		// A later 406 has no Postmark message ID of its own. It should retain
		// the verified bounce but invalidate an old confirmation.
		inactive := model.SupportDeliveryEvent{
			ID: uuid.NewString(), WorkspaceID: ws, Address: cc, ConversationID: c.ID,
			Kind: "inactive", Reason: "inactive", Source: "postmark", OccurredAt: time.Now().UTC(),
		}
		if err := db.Create(&inactive).Error; err != nil {
			t.Fatal(err)
		}
		if err := inbox.UnblockDelivery(ctx, ws, contact, blocked.Version, true, u); !errors.Is(err, ErrDeliveryUnavailable) || checks != 0 {
			t.Fatalf("accepted stale confirmation %v", err)
		}
		blocked = snapshot().Addresses[cc]
		if !blocked.CanUnblock || blocked.Version != inactive.ID {
			t.Fatalf("inactive address missing recovery %+v", blocked)
		}
		historySize++
	}
	if scenario == "retry expired claim" {
		prior := model.SupportEmailOperation{
			ID: deliveryID("unblock", ws, blocked.Version), WorkspaceID: ws, Address: cc, ParentID: blocked.Version,
			Kind: "unblock", State: "checking", RequestID: uuid.NewString(), UpdatedAt: time.Now().UTC().Add(-time.Hour),
		}
		if err := db.Create(&prior).Error; err != nil {
			t.Fatal(err)
		}
	}
	if scenario == "unlinked receipt" {
		if err := db.Model(&rows[0]).Update("email_log_id", nil).Error; err != nil {
			t.Fatal(err)
		}
		if err := inbox.UnblockDelivery(ctx, ws, contact, blocked.Version, true, u); !errors.Is(err, ErrProviderSuppression) || puts != 0 || !snapshot().Addresses[cc].Blocked {
			t.Fatalf("unlinked recovery: %v writes=%d", err, puts)
		}
		return
	}
	if scenario == "source opted out while checking" || scenario == "complaint during activation" {
		wantWrites := 0
		if scenario == "complaint during activation" {
			wantWrites = 1
		}
		err := inbox.UnblockDelivery(ctx, ws, contact, blocked.Version, true, u)
		if !errors.Is(err, ErrDeliveryUnavailable) || puts != wantWrites || !snapshot().Addresses[cc].Blocked {
			t.Fatalf("stale recovery: %v writes=%d", err, puts)
		}
		return
	}
	if operator {
		if err = env.service.ReactivateAdminBounce(ctx, rows[0].ID, owner, cc); err != nil || !snapshot().Addresses[cc].Blocked {
			t.Fatalf("operator activation changed workspace or failed: %v checks=%d, event=%+v", err, checks, rows[0])
		}
		if got := env.service.AdminBounceAddress(ctx, &rows[0]); got != "" {
			t.Fatalf("still showing operator action: %q", got)
		}
		if env.service.ReactivateAdminBounce(ctx, rows[0].ID, owner, cc) == nil || puts != 1 {
			t.Fatal("accepted duplicate provider activation")
		}
	}
	for i := 0; i < 2; i++ {
		if err = inbox.UnblockDelivery(ctx, ws, contact, blocked.Version, true, u); err != nil {
			t.Fatal(err)
		}
	}
	wantChecks := 2
	if operator {
		wantChecks++
	}
	if puts != 1 || checks != wantChecks || len(*sent) != 1 {
		t.Fatalf("expected one activation, puts=%d checks=%d", puts, checks)
	}
	view = snapshot()
	if st := view.Addresses[cc]; st.Blocked || len(st.History) != historySize || st.History[historySize-1].Actor != "Owner" || !view.Messages[msg.ID].Recipients[1].CanResend {
		t.Fatalf("after recovery: %+v %+v", st, view.Messages[msg.ID])
	}
	if got := env.service.AdminBounceAddress(ctx, &rows[0]); got != "" {
		t.Fatal("unblocked address still offers shared action")
	}
	for otherID, reason := range others {
		st, e := deliveryPolicy(db, otherID, []string{cc})
		if e != nil || st[cc] == nil || !st[cc].Blocked || st[cc].Reason != reason || len(st[cc].History) != 1 {
			t.Fatalf("other workspace lost %s block: %#v %v", reason, st, e)
		}
		if e = checkDeliveryAddresses(db, otherID, []string{cc}); !errors.Is(e, ErrEmailRecipientBlocked) {
			t.Fatalf("allowed send despite %s block: %v", reason, e)
		}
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

func TestSupportDeliveryUnblockDisabledReasons(t *testing.T) {
	env, c := deliveryModeFixture(t)
	db, inbox := env.messageRepo.DB(), env.service.supportInboxService
	ctx := context.Background()
	addr := *c.CustomerEmail
	c.EmailCC = model.DocsStringArray{"clear@recipient.test"}
	recipients := []struct{ address, kind, reason, stream, want string }{
		{addr, "bounce", "hard_bounce", "outbound", ""},
		{"manual@recipient.test", "bounce", "manual", "", "manual"},
		{"complaint@recipient.test", "spam_complaint", "complaint", "", "complaint"},
		{"inactive@recipient.test", "bounce", "inactive", "", ""},
		{"other@recipient.test", "bounce", "hard_bounce", "other", "unverified"},
	}
	for _, r := range recipients {
		if r.address != addr {
			c.EmailCC = append(c.EmailCC, r.address)
		}
		event := model.SupportDeliveryEvent{
			ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, Address: r.address,
			Kind: r.kind, Reason: r.reason, Stream: r.stream, Source: "postmark", OccurredAt: time.Now().UTC(),
		}
		if err := db.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := env.convRepo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	read := func(role string) map[string]*EmailEligibility {
		t.Helper()
		authz := authorization.NewAuthzService(db, deliveryTestMember{role: role}, nil)
		inbox.SetAuthzService(authz)
		actor, err := authz.ResolveActor(ctx, c.WorkspaceID, "22222222-2222-2222-2222-222222222222")
		if err != nil {
			t.Fatal(err)
		}
		view, err := inbox.DeliveryHistory(authorization.WithActor(ctx, actor), c.WorkspaceID, c.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		return view.Addresses
	}
	states := read(model.RoleMember)
	for _, r := range recipients {
		st := states[r.address]
		if st == nil || !st.Blocked || st.CanUnblock != (r.want == "") || st.UnblockDisabledReason != r.want {
			t.Errorf("%s: want disabled reason %q, got %+v", r.address, r.want, st)
		}
	}
	if st := states["clear@recipient.test"]; st == nil || st.Blocked || st.CanUnblock || st.UnblockDisabledReason != "" {
		t.Fatalf("unblocked address: %+v", st)
	}
	if st := read(model.RoleViewer)[addr]; st.CanUnblock || st.UnblockDisabledReason != "edit_required" {
		t.Fatalf("read-only view: %+v", st)
	}
	client := env.service.emailClient
	env.service.emailClient = nil
	if st := read(model.RoleOwner)[addr]; st.CanUnblock || st.UnblockDisabledReason != "not_configured" {
		t.Fatalf("missing reply client: %+v", st)
	}
	env.service.emailClient = client
	for _, tc := range []struct {
		status, primary string
		optedOut        bool
		want            string
	}{
		{"open", "confirmed", true, "unsubscribed"},
		{"spam", "confirmed", false, "spam"},
		{"open", model.SupportPrimaryRecipientStateUnconfirmed, false, "unconfirmed_recipient"},
	} {
		c.Status, c.PrimaryRecipientState, c.EmailUnsubscribed = tc.status, tc.primary, tc.optedOut
		if err := env.convRepo.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
		if st := read(model.RoleOwner)[addr]; st.CanUnblock || st.UnblockDisabledReason != tc.want {
			t.Errorf("want %s, got %+v", tc.want, st)
		}
	}
}

func TestSupportDeliveryLegacyHardBounce(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ws, addr := c.WorkspaceID, *c.CustomerEmail
	db := env.messageRepo.DB()
	owner := "22222222-2222-2222-2222-222222222222"
	inbox := env.service.supportInboxService
	authz := authorization.NewAuthzService(db, deliveryTestMember{}, nil)
	inbox.SetAuthzService(authz)
	actor, err := authz.ResolveActor(context.Background(), ws, owner)
	if err != nil {
		t.Fatal(err)
	}
	ctx := authorization.WithActor(context.Background(), actor)
	contact := uuid.NewString()
	old := time.Now().UTC().AddDate(0, -6, 0)
	if err = db.Exec("INSERT INTO crm_contacts(id,workspace_id,first_name,display_id,email,email_status,email_status_reason,email_status_updated_at) VALUES(?,?,?,?,?,?,?,?)", contact, ws, "Legacy", "CON-17", addr, "invalid", "hard bounce: HardBounce", old).Error; err != nil {
		t.Fatal(err)
	}
	state := func() *EmailEligibility {
		view, err := inbox.DeliveryHistory(ctx, ws, contact, true)
		if err != nil {
			t.Fatal(err)
		}
		return view.Addresses[addr]
	}
	calls, status := 0, 503
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/message-streams/outbound/suppressions/dump" || r.URL.Query().Get("EmailAddress") != addr {
			t.Fatalf("unexpected provider request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"Suppressions":[]}`))}, nil
	})})
	before := state()
	if !before.Blocked || !before.CanUnblock || before.BounceCount != 0 || len(before.History) != 0 || calls != 0 {
		t.Fatalf("unexpected legacy state: %+v", before)
	}
	u := UnblockEmailRequest{Key: uuid.NewString(), Address: addr, Verified: true}
	if err = inbox.UnblockDelivery(ctx, ws, contact, before.Version, true, u); !errors.Is(err, ErrProviderCheck) || !state().Blocked {
		t.Fatalf("provider unavailable: %v", err)
	}
	status = 200
	if err = inbox.UnblockDelivery(ctx, ws, contact, before.Version, true, u); err != nil {
		t.Fatal(err)
	}
	if st := state(); st.Blocked || len(st.History) != 1 || st.History[0].Actor != "Owner" || calls != 2 {
		t.Fatalf("legacy reconciliation: %+v calls=%d", st, calls)
	}
	later := time.Now().UTC().Add(time.Minute)
	if err = db.Exec("UPDATE crm_contacts SET email_status_updated_at=? WHERE id=?", later, contact).Error; err != nil {
		t.Fatal(err)
	}
	if st := state(); !st.Blocked || !st.AdminOnly || st.Version == before.Version {
		t.Fatalf("repeat legacy block: %+v", st)
	}
	for _, reason := range []string{"hard bounce: ManuallyDeactivated", "hard bounce: BadEmailAddress", "spam complaint", "unknown"} {
		if err = db.Exec("UPDATE crm_contacts SET email_status_reason=? WHERE id=?", reason, contact).Error; err != nil {
			t.Fatal(err)
		}
		want := "unverified"
		if reason == "spam complaint" {
			want = "complaint"
		}
		if st := state(); !st.Blocked || st.CanUnblock || st.UnblockDisabledReason != want {
			t.Fatalf("unexpected recovery for %s: %+v", reason, st)
		}
	}
}

func TestSupportDeliveryArchivedBounceAndRepeatPermissions(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ws, addr := c.WorkspaceID, *c.CustomerEmail
	db := env.messageRepo.DB()
	inbox := env.service.supportInboxService
	as := func(role string) context.Context {
		authz := authorization.NewAuthzService(db, deliveryTestMember{role: role}, nil)
		inbox.SetAuthzService(authz)
		a, err := authz.ResolveActor(context.Background(), ws, "22222222-2222-2222-2222-222222222222")
		if err != nil {
			t.Fatal(err)
		}
		return authorization.WithActor(context.Background(), a)
	}
	ctx := as(model.RoleMember)
	state := func() *EmailEligibility {
		view, err := inbox.DeliveryHistory(ctx, ws, c.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		return view.Addresses[addr]
	}
	old := time.Now().UTC().AddDate(0, -6, 0).Truncate(time.Second)
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: addr, MessageIDs: model.DocsStringArray{uuid.NewString()}, PostmarkMessageID: strPtr("old-message"), Status: "sent", CreatedAt: old}
	if err := env.emailLogRepo.Create(ctx, &log); err != nil {
		t.Fatal(err)
	}
	p := model.PostmarkBouncePayload{MessageID: "old-message", MessageStream: "outbound", ServerID: "42", ID: "91", Type: "HardBounce", Email: addr, Inactive: true, CanActivate: true, BouncedAt: old.Format(time.RFC3339)}
	if err := env.service.ProcessBounceEvent(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	checks, writes := 0, 0
	env.service.emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status, body := 200, ""
		switch r.Method + " " + r.URL.Path {
		case "GET /message-streams/outbound/suppressions/dump":
			checks++
			if r.URL.Query().Get("EmailAddress") != addr {
				t.Fatal("wrong recipient")
			}
			body = `{"Suppressions":[]}`
			if writes == 0 {
				body = `{"Suppressions":[{"EmailAddress":"` + addr + `","SuppressionReason":"HardBounce","Origin":"Recipient","CreatedAt":"` + p.BouncedAt + `"}]}`
			}
		case "GET /bounces/91":
			status, body = 422, `{"ErrorCode":1001}`
		case "GET /server":
			body = `{"ID":42}`
		case "POST /message-streams/outbound/suppressions/delete":
			raw, err := io.ReadAll(r.Body)
			if err != nil || string(raw) != `{"Suppressions":[{"EmailAddress":"`+addr+`"}]}` {
				t.Fatalf("unexpected payload: %s %v", raw, err)
			}
			writes++
			body = `{"Suppressions":[{"EmailAddress":"` + addr + `","Status":"Deleted"}]}`
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	u := UnblockEmailRequest{Key: uuid.NewString(), Address: addr, Verified: true}
	first := state()
	if !first.CanUnblock || first.AdminOnly {
		t.Fatalf("member blocked for first bounce: %+v", first)
	}
	if err := inbox.UnblockDelivery(ctx, ws, c.ID, first.Version, false, u); err != nil {
		t.Fatal(err)
	}
	if st := state(); st.Blocked || checks != 3 || writes != 1 || len(st.History) != 2 || st.History[1].Source != "support" {
		t.Fatalf("unexpected recovery: %+v checks=%d writes=%d", st, checks, writes)
	}
	if err := db.Create(&model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, Address: addr, Kind: "bounce", Reason: "hard_bounce", OccurredAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	again := state()
	if !again.AdminOnly || again.CanUnblock || again.UnblockDisabledReason != "admin_required" || again.BounceCount != 2 {
		t.Fatalf("missing repeat guard: %+v", again)
	}
	u.Key = uuid.NewString()
	if err := inbox.UnblockDelivery(ctx, ws, c.ID, again.Version, false, u); !errors.Is(err, ErrDeliveryUnavailable) || checks != 3 {
		t.Fatalf("member got past repeat guard: %v", err)
	}
	ctx = as(model.RoleAdmin)
	if st := state(); !st.CanUnblock || st.UnblockDisabledReason != "" {
		t.Fatal("admin cannot unblock repeat")
	}
	if err := inbox.UnblockDelivery(ctx, ws, c.ID, again.Version, false, u); err != nil || state().Blocked || writes != 1 || checks != 4 {
		t.Fatalf("admin failed already-clear repeat: %v", err)
	}
}
