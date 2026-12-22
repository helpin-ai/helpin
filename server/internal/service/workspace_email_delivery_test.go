package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func deliverySettingsActor(t *testing.T, env *emailFallbackTestEnv, ws, role string, modules ...model.ModuleID) context.Context {
	t.Helper()
	authz := authorization.NewAuthzService(env.messageRepo.DB(), deliveryTestMember{role: role}, nil)
	authz.SetDeploymentModules(modules)
	env.service.supportInboxService.SetAuthzService(authz)
	a, err := authz.ResolveActor(context.Background(), ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	return authorization.WithActor(context.Background(), a)
}

func TestWorkspaceEmailDelivery(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ws, db, inbox := c.WorkspaceID, env.messageRepo.DB(), env.service.supportInboxService
	if err := db.AutoMigrate(&model.CRMEmailSuppression{}); err != nil {
		t.Fatal(err)
	}
	ctx := deliverySettingsActor(t, env, ws, model.RoleOwner, model.ModuleSupport, model.ModuleCRM)
	now := time.Now().UTC().Truncate(time.Second)
	addr := *c.CustomerEmail
	log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: addr,
		CCEmails:  model.DocsStringArray{"old@recipient.test", "temp@recipient.test", "sample@example.com", "hidden@recipient.test", "cleared@recipient.test"},
		BCCEmails: model.DocsStringArray{"Private@recipient.test", "hidden@recipient.test"}, CreatedAt: now, Status: "sent"}
	if err := env.emailLogRepo.Create(ctx, &log); err != nil {
		t.Fatal(err)
	}
	add := func(address, kind, reason string, hours int) string {
		t.Helper()
		e := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Address: address, Kind: kind, LogID: log.ID, Source: "postmark", Reason: reason, OccurredAt: now.Add(-time.Duration(hours) * time.Hour)}
		if kind == "inactive" {
			e.LogID = ""
		}
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	add(addr, "bounce", "hard_bounce", 40)
	winner := add(addr, "bounce", "hard_bounce", 2)
	add("old@recipient.test", "bounce", "hard_bounce", 210)
	add("temp@recipient.test", "bounce", "soft_bounce", 3)
	add("private@recipient.test", "bounce", "hard_bounce", 3)
	add("hidden@recipient.test", "spam_complaint", "complaint", 3)
	add("sample@example.com", "bounce", "hard_bounce", 1)
	add("nobody@recipient.test", "bounce", "hard_bounce", 1)
	add("cleared@recipient.test", "bounce", "hard_bounce", 6)
	add("cleared@recipient.test", "unblocked", "hard_bounce", 4)
	for _, opt := range []model.CRMEmailSuppression{
		{WorkspaceID: ws, Email: addr, CreatedAt: now.Add(-time.Hour)},
		{WorkspaceID: ws, Email: "sample@sub.example.net", CreatedAt: now},
		{WorkspaceID: uuid.NewString(), Email: "other@recipient.test", CreatedAt: now},
	} {
		if err := db.Create(&opt).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func(f EmailDeliveryFilter) *WorkspaceEmailDeliveryView {
		t.Helper()
		v, err := inbox.WorkspaceEmailDelivery(ctx, ws, f)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := read(EmailDeliveryFilter{Tab: "blocks"})
	if v.Active != 3 || v.Recent != 4 || len(v.Rows) != 3 || v.Rows[0].Source != "crm" || v.Rows[0].ConversationID != "" || v.Rows[1].Version != winner || v.Rows[1].Subject != c.Subject || v.Rows[2].Address != "old@recipient.test" {
		t.Fatalf("incorrect scope: %+v", v)
	}
	v = read(EmailDeliveryFilter{Source: "crm"})
	if v.Active != 1 || v.Rows[0].Source != "crm" || v.Recent != 4 {
		t.Fatalf("CRM filter should preserve visible Support history: %+v", v)
	}
	v = read(EmailDeliveryFilter{Tab: "recent", Period: "day", Search: "TEMPORARY"})
	if v.Recent != 3 || v.Total != 1 || v.Rows[0].Address != "temp@recipient.test" {
		t.Fatalf("day search: %+v", v)
	}
	v = read(EmailDeliveryFilter{Tab: "recent", Period: "week", Search: "hard bounce"})
	if v.Total != 3 || v.Rows[2].Address != addr {
		t.Fatalf("week: %+v", v)
	}
	add(addr, "unblocked", "hard_bounce", 1)
	v = read(EmailDeliveryFilter{Search: addr})
	if v.Total != 1 || v.Rows[0].Reason != "unsubscribed" || v.Recent != 4 {
		t.Fatalf("override affected CRM or history: %+v", v)
	}
	inactive := add(addr, "inactive", "inactive", 0)
	v = read(EmailDeliveryFilter{Source: "support"})
	if v.Active != 2 || v.Rows[0].Version != inactive {
		t.Fatalf("missing single-recipient rejection: %+v", v)
	}
	trackSampleConversation(t, db, ws, c.ID)
	if v := read(EmailDeliveryFilter{}); v.Active != 1 || v.Recent != 0 || v.Rows[0].Source != "crm" {
		t.Fatalf("sample conversation exposed: %+v", v)
	}
}

func TestWorkspaceEmailDeliveryWinningRestriction(t *testing.T) {
	env, c := deliveryModeFixture(t)
	ws, db, address := c.WorkspaceID, env.messageRepo.DB(), *c.CustomerEmail
	ctx := deliverySettingsActor(t, env, ws, model.RoleAdmin, model.ModuleSupport)
	now := time.Now().UTC().Truncate(time.Second)
	record := func(to string, bcc model.DocsStringArray, kind, reason string, at time.Time) {
		t.Helper()
		log := model.SupportEmailLog{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, Direction: "outbound", ToEmail: to, BCCEmails: bcc, CreatedAt: at, Status: "sent"}
		if err := env.emailLogRepo.Create(ctx, &log); err != nil {
			t.Fatal(err)
		}
		event := model.SupportDeliveryEvent{ID: uuid.NewString(), WorkspaceID: ws, ConversationID: c.ID, LogID: log.ID, Address: address, Kind: kind, Reason: reason, Source: "postmark", OccurredAt: at}
		if err := db.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func() *WorkspaceEmailDeliveryView {
		t.Helper()
		v, err := env.service.supportInboxService.WorkspaceEmailDelivery(ctx, ws, EmailDeliveryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	record(address, nil, "bounce", "hard_bounce", now.Add(-2*time.Hour))
	// A contact restriction takes precedence over a previously visible bounce.
	if err := db.Exec("INSERT INTO crm_contacts(id,workspace_id,first_name,display_id,email,email_status,email_status_reason,email_status_updated_at) VALUES(?,?,?,?,?,?,?,?)",
		uuid.NewString(), ws, "Legacy", "CON-17", address, "invalid", "spam complaint", now.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if v := read(); v.Active != 1 || v.Recent != 1 || v.Rows[0].Reason != "complaint" || v.Rows[0].ConversationID != c.ID {
		t.Fatalf("missed contact restriction: %+v", v)
	}
	// A complaint on a private copy must never be attributed to the old public event or contact.
	record("other@recipient.test", model.DocsStringArray{address}, "spam_complaint", "complaint", now)
	if v := read(); v.Active != 0 || v.Recent != 1 || len(v.Rows) != 0 {
		t.Fatalf("revealed private block: %+v", v)
	}
}

func TestWorkspaceEmailDeliveryAccess(t *testing.T) {
	env, c := deliveryModeFixture(t)
	db, ws := env.messageRepo.DB(), c.WorkspaceID
	inbox := env.service.supportInboxService
	if err := db.AutoMigrate(&model.CRMEmailSuppression{}); err != nil {
		t.Fatal(err)
	}
	for i := range 53 {
		if err := db.Create(&model.CRMEmailSuppression{WorkspaceID: ws, Email: fmt.Sprintf("lead%02d@recipient.test", i), CreatedAt: time.Unix(100, 0)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func(ctx context.Context, f EmailDeliveryFilter) *WorkspaceEmailDeliveryView {
		t.Helper()
		v, err := inbox.WorkspaceEmailDelivery(ctx, ws, f)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	denied := func(ctx context.Context, scope string, f EmailDeliveryFilter) {
		t.Helper()
		if _, err := inbox.WorkspaceEmailDelivery(ctx, scope, f); !errors.Is(err, ErrDeliveryUnavailable) {
			t.Fatalf("unexpected access: %v", err)
		}
	}
	ctx := deliverySettingsActor(t, env, ws, model.RoleAdmin, model.ModuleCRM)
	v := read(ctx, EmailDeliveryFilter{Offset: 50})
	if v.Support || !v.CRM || v.Health != nil || v.Recent != 0 || v.Total != 53 || len(v.Rows) != 3 || v.Rows[0].Address != "lead50@recipient.test" {
		t.Fatalf("CRM pagination: %+v", v)
	}
	denied(ctx, ws, EmailDeliveryFilter{Tab: "recent"})
	denied(ctx, ws, EmailDeliveryFilter{Source: "support"})
	denied(ctx, uuid.NewString(), EmailDeliveryFilter{})
	ctx = deliverySettingsActor(t, env, ws, model.RoleAdmin, model.ModuleSupport)
	v = read(ctx, EmailDeliveryFilter{})
	if v.CRM || v.Active != 0 || v.Health == nil || !v.Support {
		t.Fatalf("Support scope: %+v", v)
	}
	denied(ctx, ws, EmailDeliveryFilter{Source: "crm"})
	denied(deliverySettingsActor(t, env, ws, model.RoleMember, model.ModuleSupport, model.ModuleCRM), ws, EmailDeliveryFilter{})
	denied(deliverySettingsActor(t, env, ws, model.RoleAdmin, model.ModuleDocs), ws, EmailDeliveryFilter{})
}
