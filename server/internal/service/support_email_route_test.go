package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSupportEmailRoutePersistsForwardingVerificationState(t *testing.T) {
	routeType := reflect.TypeOf(model.SupportEmailRoute{})
	for _, fieldName := range []string{
		"ConfirmationReceivedAt",
		"VerificationSentAt",
		"ForwardingVerifiedAt",
		"ForwardingVerificationToken",
		"ForwardingLastError",
	} {
		if _, ok := routeType.FieldByName(fieldName); !ok {
			t.Errorf("SupportEmailRoute is missing %s", fieldName)
		}
	}
}

func TestSupportInboxServiceCreateEmailRouteUsesWorkspaceSlugNamespace(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	if err := db.Exec("CREATE UNIQUE INDEX route_address_unique_test ON support_email_routes(inbound_address)").Error; err != nil {
		t.Fatal(err)
	}

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	routeRepo := repository.NewSupportEmailRouteRepository(db)
	workspaceRepo := repository.NewWorkspaceRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailRouteRepository(routeRepo).
		SetWorkspaceRepo(workspaceRepo).
		SetRouteDomain("on.helpin.email")

	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "credit-card",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	route, err := svc.CreateEmailRoute(ctx, workspaceID, model.CreateSupportEmailRouteRequest{MailboxID: &mailbox.ID}, actorID)
	if err != nil {
		t.Fatalf("create email route: %v", err)
	}
	if route.InboundAddress != "billing@acme.on.helpin.email" {
		t.Fatalf("expected branded mailbox route, got %q", route.InboundAddress)
	}
	if !strings.HasPrefix(route.RouteKey, "route-") {
		t.Fatalf("expected internal route key to be preserved, got %q", route.RouteKey)
	}
	assertRouteCanBeReenabled(t, svc, route, actorID)

}

func TestSupportInboxServiceCreateEmailRouteUsesInboxForSharedRoute(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	if err := db.Exec("CREATE UNIQUE INDEX route_address_unique_test ON support_email_routes(inbound_address)").Error; err != nil {
		t.Fatal(err)
	}

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	routeRepo := repository.NewSupportEmailRouteRepository(db)
	workspaceRepo := repository.NewWorkspaceRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailRouteRepository(routeRepo).
		SetWorkspaceRepo(workspaceRepo).
		SetRouteDomain("on.helpin.email")

	route, err := svc.CreateEmailRoute(ctx, workspaceID, model.CreateSupportEmailRouteRequest{}, actorID)
	if err != nil {
		t.Fatalf("create shared email route: %v", err)
	}
	if route.InboundAddress != "inbox@acme.on.helpin.email" {
		t.Fatalf("expected shared branded route, got %q", route.InboundAddress)
	}
	assertRouteCanBeReenabled(t, svc, route, actorID)

}

func TestSupportInboxServiceSendEmailRouteTestStoresPendingTestAndSendsToSource(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	var captured capturedPostmarkRequest
	emailClient := email.NewClient("postmark-token", "noreply@example.com")
	emailClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if err := json.NewDecoder(req.Body).Decode(&captured); err != nil {
			t.Fatalf("decode Postmark request: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"MessageID":"pm-test-1"}`)),
		}, nil
	})})

	routeRepo := repository.NewSupportEmailRouteRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailRouteRepository(routeRepo).
		SetWorkspaceRepo(repository.NewWorkspaceRepository(db)).
		SetEmailFallbackService(&EmailFallbackService{emailClient: emailClient}).
		SetRouteDomain("on.helpin.email")

	route, err := svc.CreateEmailRoute(ctx, workspaceID, model.CreateSupportEmailRouteRequest{}, actorID)
	if err != nil {
		t.Fatalf("create shared route: %v", err)
	}
	if _, err := svc.SendEmailRouteTest(ctx, workspaceID, route.ID, "Help <support@example.com>"); err == nil || captured.To != "" {
		t.Fatal("sent a forwarding test to a sample address")
	}
	updated, err := svc.SendEmailRouteTest(ctx, workspaceID, route.ID, "Help <support@recipient.test>")
	if err != nil {
		t.Fatalf("send forwarding test: %v", err)
	}
	if captured.To != "support@recipient.test" {
		t.Fatalf("test recipient = %q, want support@recipient.test", captured.To)
	}
	if updated.SourceAddress == nil || *updated.SourceAddress != "support@recipient.test" {
		t.Fatalf("source address = %#v", updated.SourceAddress)
	}
	if updated.VerificationSentAt == nil || updated.ForwardingVerificationToken == "" {
		t.Fatalf("expected pending verification state, got %#v", updated)
	}
	if !strings.Contains(captured.Subject, updated.ForwardingVerificationToken) {
		t.Fatalf("subject %q does not contain route verification token", captured.Subject)
	}
}

func TestSupportInboxServiceUpdateMailboxUpdatesBrandedRouteAddress(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	routeRepo := repository.NewSupportEmailRouteRepository(db)
	workspaceRepo := repository.NewWorkspaceRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailRouteRepository(routeRepo).
		SetWorkspaceRepo(workspaceRepo).
		SetRouteDomain("on.helpin.email")

	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "credit-card",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	route, err := svc.CreateEmailRoute(ctx, workspaceID, model.CreateSupportEmailRouteRequest{MailboxID: &mailbox.ID}, actorID)
	if err != nil {
		t.Fatalf("create email route: %v", err)
	}
	if route.InboundAddress != "billing@acme.on.helpin.email" {
		t.Fatalf("expected initial branded mailbox route, got %q", route.InboundAddress)
	}

	nextHandle := "finance"
	updatedMailbox, err := svc.UpdateMailbox(ctx, workspaceID, mailbox.ID, model.UpdateSupportMailboxRequest{Handle: &nextHandle})
	if err != nil {
		t.Fatalf("update mailbox: %v", err)
	}
	if updatedMailbox.Handle != "finance" {
		t.Fatalf("expected normalized mailbox handle to persist, got %q", updatedMailbox.Handle)
	}

	storedRoute, err := routeRepo.GetByID(ctx, workspaceID, route.ID)
	if err != nil {
		t.Fatalf("reload route: %v", err)
	}
	if storedRoute == nil {
		t.Fatal("expected route to remain active")
	}
	if storedRoute.InboundAddress != "finance@acme.on.helpin.email" {
		t.Fatalf("expected route address to follow mailbox handle, got %q", storedRoute.InboundAddress)
	}
}

func TestSupportInboxServiceUpdateMailboxClearsLinkedTeamFromJSONNull(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	linkedTeamID := "33333333-3333-3333-3333-333333333333"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)
	mustExec(t, db, `INSERT INTO workspace_teams (id, workspace_id, name, handle, created_at, updated_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		linkedTeamID, workspaceID, "Marketing", "marketing")

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "inbox",
		TriageEligible: true,
		LinkedTeamID:   &linkedTeamID,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	var req model.UpdateSupportMailboxRequest
	if err := json.Unmarshal([]byte(`{"linked_team_id":null}`), &req); err != nil {
		t.Fatalf("decode update request: %v", err)
	}
	updated, err := svc.UpdateMailbox(ctx, workspaceID, mailbox.ID, req)
	if err != nil {
		t.Fatalf("update mailbox: %v", err)
	}
	if updated.LinkedTeamID != nil {
		t.Fatalf("linked_team_id = %q, want nil", *updated.LinkedTeamID)
	}
}

func TestSupportInboxServiceCreateMailboxRejectsReservedInboxHandle(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if _, err := svc.CreateMailbox(ctx, workspaceID, model.CreateSupportMailboxRequest{
		Name:           "Inbox",
		Handle:         "inbox",
		AssignmentMode: "manual",
	}, actorID); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("expected reserved handle error, got %v", err)
	}
}

func TestSupportInboxServiceBuildOutboundFromAddressPrefersVerifiedMailboxSender(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	senderRepo := repository.NewSupportEmailSenderRepository(db)
	workspaceRepo := repository.NewWorkspaceRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetWorkspaceRepo(workspaceRepo).
		SetRouteDomain("on.helpin.email")

	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "credit-card",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	if err := senderRepo.Create(ctx, verifiedSender(workspaceID, nil, "support@example.com", "workspace", actorID)); err != nil {
		t.Fatalf("create workspace sender: %v", err)
	}
	if err := senderRepo.Create(ctx, verifiedSender(workspaceID, &mailbox.ID, "billing@example.com", "mailbox", actorID)); err != nil {
		t.Fatalf("create mailbox sender: %v", err)
	}

	address, err := svc.BuildOutboundFromAddress(ctx, workspaceID, &mailbox.ID)
	if err != nil {
		t.Fatalf("build outbound address: %v", err)
	}
	if address != "billing@example.com" {
		t.Fatalf("expected mailbox sender, got %q", address)
	}
}

func TestSupportInboxServiceBuildOutboundFromAddressFallsBackToWorkspaceSenderThenRouteAddress(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	senderRepo := repository.NewSupportEmailSenderRepository(db)
	workspaceRepo := repository.NewWorkspaceRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetWorkspaceRepo(workspaceRepo).
		SetRouteDomain("on.helpin.email")

	unverified := verifiedSender(workspaceID, nil, "pending@example.com", "workspace", actorID)
	unverified.DKIMVerified = false
	unverified.VerificationStatus = supportEmailSenderStatusPendingDNS
	unverified.DomainStatus = supportEmailSenderStatusPendingDNS
	if err := senderRepo.Create(ctx, unverified); err != nil {
		t.Fatalf("create unverified sender: %v", err)
	}

	address, err := svc.BuildOutboundFromAddress(ctx, workspaceID, nil)
	if err != nil {
		t.Fatalf("build route fallback address: %v", err)
	}
	if address != "inbox@acme.on.helpin.email" {
		t.Fatalf("expected route fallback for unverified sender, got %q", address)
	}

	if err := senderRepo.Create(ctx, verifiedSender(workspaceID, nil, "support@example.com", "workspace", actorID)); err != nil {
		t.Fatalf("create workspace sender: %v", err)
	}
	address, err = svc.BuildOutboundFromAddress(ctx, workspaceID, nil)
	if err != nil {
		t.Fatalf("build workspace sender address: %v", err)
	}
	if address != "support@example.com" {
		t.Fatalf("expected workspace sender, got %q", address)
	}
}

func TestSupportEmailSenderRepositorySetDefaultScopes(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	senderRepo := repository.NewSupportEmailSenderRepository(db)
	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "credit-card",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	workspaceSender := verifiedSender(workspaceID, nil, "support@example.com", "none", actorID)
	mailboxSender := verifiedSender(workspaceID, nil, "billing@example.com", "none", actorID)
	if err := senderRepo.Create(ctx, workspaceSender); err != nil {
		t.Fatalf("create workspace sender: %v", err)
	}
	if err := senderRepo.Create(ctx, mailboxSender); err != nil {
		t.Fatalf("create mailbox sender: %v", err)
	}

	if err := senderRepo.SetDefault(ctx, workspaceID, workspaceSender.ID, "workspace", nil); err != nil {
		t.Fatalf("set workspace default: %v", err)
	}
	defaultWorkspaceSender, err := senderRepo.GetWorkspaceDefaultVerified(ctx, workspaceID)
	if err != nil {
		t.Fatalf("get workspace default: %v", err)
	}
	if defaultWorkspaceSender == nil || defaultWorkspaceSender.Email != "support@example.com" {
		t.Fatalf("expected workspace default sender, got %#v", defaultWorkspaceSender)
	}

	if err := senderRepo.SetDefault(ctx, workspaceID, mailboxSender.ID, "mailbox", []string{mailbox.ID}); err != nil {
		t.Fatalf("set mailbox default: %v", err)
	}
	defaultMailboxSender, err := senderRepo.GetMailboxDefaultVerified(ctx, workspaceID, &mailbox.ID)
	if err != nil {
		t.Fatalf("get mailbox default: %v", err)
	}
	if defaultMailboxSender == nil || defaultMailboxSender.Email != "billing@example.com" {
		t.Fatalf("expected mailbox default sender, got %#v", defaultMailboxSender)
	}
}

func TestNormalizeSupportSenderEmail(t *testing.T) {
	email, localPart, domain, err := normalizeSupportSenderEmail("Helpin Support <Support@Example.COM>")
	if err != nil {
		t.Fatalf("normalize sender email: %v", err)
	}
	if email != "support@example.com" || localPart != "support" || domain != "example.com" {
		t.Fatalf("unexpected normalized email=%q local=%q domain=%q", email, localPart, domain)
	}

	if _, _, _, err := normalizeSupportSenderEmail("not-an-email"); err == nil {
		t.Fatal("expected invalid sender email to fail")
	}
}

func TestSupportInboxServiceCompleteEmailSenderForwardingVerification(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	senderRepo := repository.NewSupportEmailSenderRepository(db)
	routeRepo := repository.NewSupportEmailRouteRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetEmailRouteRepository(routeRepo).
		SetRouteDomain("on.helpin.email")

	sender := verifiedSender(workspaceID, nil, "support@example.com", "none", actorID)
	sender.ForwardingVerificationToken = "abc123"
	sender.ForwardingAddress = "verify-abc123@on.helpin.email"
	sender.ForwardingStatus = supportEmailSenderForwardingPending
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}
	route := &model.SupportEmailRoute{
		ID:             "33333333-3333-3333-3333-333333333333",
		WorkspaceID:    workspaceID,
		RouteKey:       "route-shared123",
		InboundAddress: "inbox@acme.on.helpin.email",
		ProviderType:   "forwarding",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := routeRepo.Create(ctx, route); err != nil {
		t.Fatalf("create route: %v", err)
	}

	payload := model.PostmarkInboundPayload{
		MessageID:         "pm-verify-1",
		OriginalRecipient: sender.ForwardingAddress,
		To:                "Helpin Support <" + sender.Email + ">",
		FromFull:          model.PostmarkAddress{Email: "customer@example.com"},
		Headers: []model.PostmarkHeader{
			{Name: "To", Value: sender.Email},
		},
	}
	updated, verified, err := svc.CompleteEmailSenderForwardingVerification(ctx, "verify-abc123", payload)
	if err != nil {
		t.Fatalf("complete forwarding verification: %v", err)
	}
	if !verified {
		t.Fatal("expected forwarding verification to succeed")
	}
	if updated == nil || updated.ForwardingStatus != supportEmailSenderForwardingVerified || updated.ForwardingVerifiedAt == nil {
		t.Fatalf("unexpected updated sender: %#v", updated)
	}
	if updated.ForwardingLastError != nil {
		t.Fatalf("expected forwarding error to be cleared, got %q", *updated.ForwardingLastError)
	}
	if updated.EmailRouteID == nil || *updated.EmailRouteID != route.ID {
		t.Fatalf("expected active route to be attached, got %#v", updated.EmailRouteID)
	}
}

func TestSupportInboxServiceCompleteEmailSenderForwardingVerificationRejectsWrongAddress(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetRouteDomain("on.helpin.email")

	sender := verifiedSender(workspaceID, nil, "support@example.com", "none", actorID)
	sender.ForwardingVerificationToken = "abc123"
	sender.ForwardingAddress = "verify-abc123@on.helpin.email"
	sender.ForwardingStatus = supportEmailSenderForwardingPending
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}

	payload := model.PostmarkInboundPayload{
		MessageID:         "pm-verify-wrong",
		OriginalRecipient: sender.ForwardingAddress,
		To:                "not-support@example.com",
		Headers: []model.PostmarkHeader{
			{Name: "X-Forwarded-To", Value: "not-support@example.com"},
		},
	}
	updated, verified, err := svc.CompleteEmailSenderForwardingVerification(ctx, "abc123", payload)
	if err != nil {
		t.Fatalf("complete forwarding verification: %v", err)
	}
	if verified {
		t.Fatal("expected forwarding verification to fail for wrong sender address")
	}
	if updated == nil || updated.ForwardingStatus != supportEmailSenderForwardingFailed {
		t.Fatalf("expected failed sender state, got %#v", updated)
	}
	if updated.ForwardingVerifiedAt != nil {
		t.Fatalf("expected forwarding_verified_at to remain nil, got %v", updated.ForwardingVerifiedAt)
	}
	if updated.ForwardingLastCheckedAt == nil {
		t.Fatal("expected forwarding_last_checked_at to be set")
	}
	if updated.ForwardingLastError == nil || !strings.Contains(*updated.ForwardingLastError, "did not reference sender address") {
		t.Fatalf("expected useful forwarding error, got %#v", updated.ForwardingLastError)
	}
}

func TestSupportInboxServiceCompleteEmailSenderForwardingVerificationIgnoresMissingToken(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetRouteDomain("on.helpin.email")

	for _, token := range []string{"", "verify-", "verify-missing"} {
		sender, verified, err := svc.CompleteEmailSenderForwardingVerification(ctx, token, model.PostmarkInboundPayload{To: "support@example.com"})
		if err != nil {
			t.Fatalf("complete forwarding verification for token %q: %v", token, err)
		}
		if sender != nil || verified {
			t.Fatalf("expected no-op for token %q, got sender=%#v verified=%v", token, sender, verified)
		}
	}
}

func TestSupportInboxServiceListEmailSendersBackfillsForwardingVerification(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetRouteDomain("on.helpin.email")

	sender := verifiedSender(workspaceID, nil, "support@example.com", "none", actorID)
	sender.ForwardingVerificationToken = ""
	sender.ForwardingAddress = ""
	sender.ForwardingStatus = supportEmailSenderForwardingNotStarted
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}

	senders, err := svc.ListEmailSenders(ctx, workspaceID)
	if err != nil {
		t.Fatalf("list senders: %v", err)
	}
	if len(senders) != 1 {
		t.Fatalf("expected 1 sender, got %d", len(senders))
	}
	if senders[0].ForwardingVerificationToken == "" || senders[0].ForwardingAddress == "" {
		t.Fatalf("expected forwarding verification fields to be backfilled, got %#v", senders[0])
	}
	if senders[0].ForwardingStatus != supportEmailSenderForwardingPending {
		t.Fatalf("expected forwarding status pending, got %q", senders[0].ForwardingStatus)
	}

	reloaded, err := senderRepo.GetByID(ctx, workspaceID, sender.ID)
	if err != nil {
		t.Fatalf("reload sender: %v", err)
	}
	if reloaded == nil || reloaded.ForwardingVerificationToken != senders[0].ForwardingVerificationToken || reloaded.ForwardingAddress != senders[0].ForwardingAddress {
		t.Fatalf("expected backfill to persist, got %#v", reloaded)
	}
}

func TestSupportInboxServiceSetDefaultEmailSenderRequiresVerifiedDNSOnly(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetRouteDomain("on.helpin.email")

	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "credit-card",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	sender := verifiedSender(workspaceID, &mailbox.ID, "billing@example.com", "none", actorID)
	sender.ForwardingStatus = supportEmailSenderForwardingPending
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}

	if _, err := svc.SetDefaultEmailSender(ctx, workspaceID, sender.ID, model.SetSupportEmailSenderDefaultRequest{DefaultScope: supportEmailSenderDefaultScopeWorkspace}); err != nil {
		t.Fatalf("workspace default should only require verified DNS: %v", err)
	}
	if _, err := svc.SetDefaultEmailSender(ctx, workspaceID, sender.ID, model.SetSupportEmailSenderDefaultRequest{DefaultScope: supportEmailSenderDefaultScopeMailbox, MailboxID: &mailbox.ID}); err != nil {
		t.Fatalf("mailbox default should only require verified DNS: %v", err)
	}
}

func TestSupportInboxServiceUpdateEmailSenderUpdatesFromNameAndDefault(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetRouteDomain("on.helpin.email")

	mailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Billing",
		Handle:         "billing",
		Icon:           "credit-card",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, mailbox); err != nil {
		t.Fatalf("create mailbox: %v", err)
	}

	sender := verifiedSender(workspaceID, nil, "support@example.com", "none", actorID)
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}

	displayName := "Acme Support"
	defaultScope := supportEmailSenderDefaultScopeMailbox
	updated, err := svc.UpdateEmailSender(ctx, workspaceID, sender.ID, model.UpdateSupportEmailSenderRequest{
		DisplayName:  &displayName,
		DefaultScope: &defaultScope,
		MailboxID:    &mailbox.ID,
	})
	if err != nil {
		t.Fatalf("update sender: %v", err)
	}
	if updated.DisplayName != displayName {
		t.Fatalf("display name = %q, want %q", updated.DisplayName, displayName)
	}
	if updated.DefaultScope != supportEmailSenderDefaultScopeMailbox || updated.MailboxID == nil || *updated.MailboxID != mailbox.ID || !updated.Active {
		t.Fatalf("expected mailbox default sender, got scope=%q mailbox=%v active=%v", updated.DefaultScope, updated.MailboxID, updated.Active)
	}
}

func TestSupportInboxServiceUpdateEmailSenderSupportsMultipleInboxDefaults(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, mailboxRepo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetRouteDomain("on.helpin.email")

	supportMailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Support",
		Handle:         "support",
		Icon:           "headphones",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	successMailbox := &model.SupportMailbox{
		WorkspaceID:    workspaceID,
		Name:           "Success",
		Handle:         "success",
		Icon:           "sparkles",
		TriageEligible: true,
		VisibilityMode: "members_only",
		AssignmentMode: "manual",
		Active:         true,
		CreatedByID:    actorID,
	}
	if err := mailboxRepo.Create(ctx, supportMailbox); err != nil {
		t.Fatalf("create support mailbox: %v", err)
	}
	if err := mailboxRepo.Create(ctx, successMailbox); err != nil {
		t.Fatalf("create success mailbox: %v", err)
	}

	sender := verifiedSender(workspaceID, nil, "support@example.com", "none", actorID)
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}

	defaultScope := supportEmailSenderDefaultScopeMailbox
	updated, err := svc.UpdateEmailSender(ctx, workspaceID, sender.ID, model.UpdateSupportEmailSenderRequest{
		DefaultScope: &defaultScope,
		MailboxIDs:   []string{supportMailbox.ID, successMailbox.ID},
	})
	if err != nil {
		t.Fatalf("update sender: %v", err)
	}
	if updated.DefaultScope != supportEmailSenderDefaultScopeMailbox || !updated.Active {
		t.Fatalf("expected active inbox sender, got scope=%q active=%v", updated.DefaultScope, updated.Active)
	}
	if !sameStringSet(updated.MailboxIDs, []string{supportMailbox.ID, successMailbox.ID}) {
		t.Fatalf("mailbox_ids = %#v, want both selected inboxes", updated.MailboxIDs)
	}

	for _, mailboxID := range []string{supportMailbox.ID, successMailbox.ID} {
		result, err := svc.ResolveOutboundFromAddress(ctx, workspaceID, &mailboxID)
		if err != nil {
			t.Fatalf("resolve outbound sender for %s: %v", mailboxID, err)
		}
		if result.Email != "support@example.com" || result.Source != supportOutboundSenderSourceMailboxDefault {
			t.Fatalf("resolved sender for %s = %#v, want selected sender", mailboxID, result)
		}
	}
}

func TestSupportInboxServiceCreateEmailSenderReusesExistingPostmarkDomain(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	var postDomains, getDomains int
	postmarkClient := email.NewDomainClient("account-token")
	postmarkClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/domains":
			postDomains++
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"ErrorCode":300,"Message":"Domain already exists"}`)),
			}, nil
		case req.Method == http.MethodGet && req.URL.Path == "/domains":
			getDomains++
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{
					"TotalCount": 1,
					"Domains": [{
						"ID": 123,
						"Name": "example.com",
						"ReturnPathDomain": "pm-bounces.example.com",
						"ReturnPathDomainCNAMEValue": "pm.mtasv.net",
						"DKIMHost": "pm._domainkey.example.com",
						"DKIMPendingTextValue": "k=rsa; p=test"
					}]
				}`)),
			}, nil
		default:
			t.Fatalf("unexpected postmark request: %s %s", req.Method, req.URL.String())
			return nil, nil
		}
	})})

	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderRepository(senderRepo).
		SetPostmarkDomainClient(postmarkClient).
		SetRouteDomain("on.helpin.email")

	sender, err := svc.CreateEmailSender(ctx, workspaceID, model.CreateSupportEmailSenderRequest{
		Email:       "support@example.com",
		DisplayName: "Support",
	}, actorID)
	if err != nil {
		t.Fatalf("create sender should reuse existing postmark domain: %v", err)
	}
	if sender.PostmarkDomainID == nil || *sender.PostmarkDomainID != 123 {
		t.Fatalf("expected existing postmark domain id 123, got %#v", sender.PostmarkDomainID)
	}
	if postDomains != 1 || getDomains != 1 {
		t.Fatalf("expected one create attempt and one lookup, got post=%d get=%d", postDomains, getDomains)
	}
}

func TestSupportInboxServiceCreateEmailSenderDomainReusesExistingPostmarkDomain(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	var postDomains, getDomains int
	postmarkClient := email.NewDomainClient("account-token")
	postmarkClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/domains":
			postDomains++
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"ErrorCode":300,"Message":"Domain already exists"}`)),
			}, nil
		case req.Method == http.MethodGet && req.URL.Path == "/domains":
			getDomains++
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{
					"TotalCount": 1,
					"Domains": [{
						"ID": 123,
						"Name": "example.com",
						"ReturnPathDomain": "pm-bounces.example.com",
						"ReturnPathDomainCNAMEValue": "pm.mtasv.net",
						"DKIMHost": "pm._domainkey.example.com",
						"DKIMPendingTextValue": "k=rsa; p=test"
					}]
				}`)),
			}, nil
		default:
			t.Fatalf("unexpected postmark request: %s %s", req.Method, req.URL.String())
			return nil, nil
		}
	})})

	domainRepo := repository.NewSupportEmailSenderDomainRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderDomainRepository(domainRepo).
		SetPostmarkDomainClient(postmarkClient).
		SetRouteDomain("on.helpin.email")

	senderDomain, err := svc.CreateEmailSenderDomain(ctx, workspaceID, model.CreateSupportEmailSenderDomainRequest{
		Domain:        "example.com",
		FromLocalPart: "support",
	}, actorID)
	if err != nil {
		t.Fatalf("create sender domain should reuse existing postmark domain: %v", err)
	}
	if senderDomain.PostmarkDomainID == nil || *senderDomain.PostmarkDomainID != 123 {
		t.Fatalf("expected existing postmark domain id 123, got %#v", senderDomain.PostmarkDomainID)
	}
	if postDomains != 1 || getDomains != 1 {
		t.Fatalf("expected one create attempt and one lookup, got post=%d get=%d", postDomains, getDomains)
	}
}

func TestSupportInboxServiceVerifyEmailSenderDomainSyncsSenderAddresses(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)

	workspaceID := "11111111-1111-1111-1111-111111111111"
	actorID := "22222222-2222-2222-2222-222222222222"
	seedUser(t, db, actorID, "owner@example.com", "Owner", "hashed")
	seedWorkspace(t, db, workspaceID, "Acme", "acme", actorID)

	postmarkClient := email.NewDomainClient("account-token")
	postmarkClient.SetHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.Method == http.MethodPut && req.URL.Path == "/domains/123/verifyDkim":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{
					"ID": 123,
					"Name": "example.com",
					"ReturnPathDomain": "pm-bounces.example.com",
					"ReturnPathDomainCNAMEValue": "pm.mtasv.net",
					"ReturnPathDomainVerified": true,
					"DKIMHost": "pm._domainkey.example.com",
					"DKIMTextValue": "k=rsa; p=verified",
					"DKIMVerified": true
				}`)),
			}, nil
		case req.Method == http.MethodPut && req.URL.Path == "/domains/123/verifyReturnPath":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{
					"ID": 123,
					"Name": "example.com",
					"ReturnPathDomain": "pm-bounces.example.com",
					"ReturnPathDomainCNAMEValue": "pm.mtasv.net",
					"ReturnPathDomainVerified": true,
					"DKIMHost": "pm._domainkey.example.com",
					"DKIMTextValue": "k=rsa; p=verified",
					"DKIMVerified": true
				}`)),
			}, nil
		default:
			t.Fatalf("unexpected postmark request: %s %s", req.Method, req.URL.String())
			return nil, nil
		}
	})})

	postmarkDomainID := 123
	domainRepo := repository.NewSupportEmailSenderDomainRepository(db)
	senderRepo := repository.NewSupportEmailSenderRepository(db)
	svc := NewSupportInboxService(nil, repository.NewSupportMailboxRepository(db), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		SetEmailSenderDomainRepository(domainRepo).
		SetEmailSenderRepository(senderRepo).
		SetPostmarkDomainClient(postmarkClient).
		SetRouteDomain("on.helpin.email")

	senderDomain := &model.SupportEmailSenderDomain{
		WorkspaceID:      workspaceID,
		Domain:           "example.com",
		FromLocalPart:    "support",
		PostmarkDomainID: &postmarkDomainID,
		Status:           supportEmailSenderStatusPendingDNS,
		CreatedByID:      actorID,
	}
	if err := domainRepo.Create(ctx, senderDomain); err != nil {
		t.Fatalf("create sender domain: %v", err)
	}
	sender := &model.SupportEmailSender{
		WorkspaceID:        workspaceID,
		Email:              "support@example.com",
		LocalPart:          "support",
		Domain:             "example.com",
		DisplayName:        "Support",
		PostmarkDomainID:   &postmarkDomainID,
		DomainStatus:       supportEmailSenderStatusPendingDNS,
		ForwardingStatus:   supportEmailSenderForwardingNotStarted,
		VerificationStatus: supportEmailSenderStatusPendingDNS,
		DefaultScope:       supportEmailSenderDefaultScopeNone,
		CreatedByID:        actorID,
	}
	if err := senderRepo.Create(ctx, sender); err != nil {
		t.Fatalf("create sender: %v", err)
	}

	if _, err := svc.VerifyEmailSenderDomain(ctx, workspaceID, senderDomain.ID); err != nil {
		t.Fatalf("verify sender domain: %v", err)
	}
	updatedSender, err := senderRepo.GetByEmail(ctx, workspaceID, "support@example.com")
	if err != nil {
		t.Fatalf("get updated sender: %v", err)
	}
	if updatedSender == nil || !updatedSender.DKIMVerified || !updatedSender.ReturnPathDomainVerified || updatedSender.VerificationStatus != supportEmailSenderStatusVerified {
		t.Fatalf("expected sender verification to sync from domain, got %#v", updatedSender)
	}
	if _, err := svc.SetDefaultEmailSender(ctx, workspaceID, sender.ID, model.SetSupportEmailSenderDefaultRequest{DefaultScope: supportEmailSenderDefaultScopeWorkspace}); err != nil {
		t.Fatalf("expected synced sender to be usable as default: %v", err)
	}
}

func TestInboundPayloadMentionsAddressMatchesExactEmailTokens(t *testing.T) {
	payload := model.PostmarkInboundPayload{
		To:      "Helpin Support <support@example.com>",
		Subject: "Forward support@example.com",
		Headers: []model.PostmarkHeader{
			{Name: "X-Forwarded-To", Value: "Billing <billing@example.com>, support@example.com"},
		},
	}
	if !inboundPayloadMentionsAddress(payload, "support@example.com") {
		t.Fatal("expected exact sender address to match")
	}

	payload.To = "not-support@example.com"
	payload.Subject = "Forwarding not-support@example.com"
	payload.Headers = []model.PostmarkHeader{{Name: "X-Forwarded-To", Value: "not-support@example.com"}}
	if inboundPayloadMentionsAddress(payload, "support@example.com") {
		t.Fatal("expected substring-only sender address to be rejected")
	}
}

func verifiedSender(workspaceID string, mailboxID *string, emailAddress, defaultScope, actorID string) *model.SupportEmailSender {
	localPart, domain, _ := strings.Cut(emailAddress, "@")
	return &model.SupportEmailSender{
		ID:                          strings.NewReplacer("@", "-", ".", "-").Replace(emailAddress),
		WorkspaceID:                 workspaceID,
		MailboxID:                   mailboxID,
		Email:                       emailAddress,
		LocalPart:                   localPart,
		Domain:                      domain,
		DisplayName:                 "Support",
		ReturnPathDomain:            "pm-bounces." + domain,
		ReturnPathDomainCNAMEValue:  "pm.mtasv.net",
		ReturnPathDomainVerified:    true,
		DKIMHost:                    "pm._domainkey." + domain,
		DKIMTextValue:               "k=rsa; p=test",
		DKIMVerified:                true,
		DomainStatus:                supportEmailSenderStatusVerified,
		ForwardingStatus:            supportEmailSenderForwardingNotStarted,
		ForwardingVerificationToken: "verifytoken-" + strings.NewReplacer("@", "-", ".", "-").Replace(emailAddress),
		ForwardingAddress:           "verify-verifytoken-" + strings.NewReplacer("@", "-", ".", "-").Replace(emailAddress) + "@on.helpin.email",
		VerificationStatus:          supportEmailSenderStatusVerified,
		DefaultScope:                defaultScope,
		Active:                      defaultScope != "none",
		CreatedByID:                 actorID,
	}
}

func sameStringSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	counts := make(map[string]int, len(got))
	for _, value := range got {
		counts[value]++
	}
	for _, value := range want {
		if counts[value] == 0 {
			return false
		}
		counts[value]--
	}
	return true
}

func assertRouteCanBeReenabled(t *testing.T, svc *SupportInboxService, first *model.SupportEmailRoute, actorID string) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		now := time.Now().UTC()
		failure := "previous failure"
		first.ForwardingVerifiedAt = &now
		first.VerificationSentAt = &now
		first.ConfirmationReceivedAt = &now
		first.ForwardingVerificationToken = "old-token"
		first.ForwardingLastError = &failure
		if err := svc.emailRouteRepo.Update(ctx, first); err != nil {
			t.Fatal(err)
		}
		active, err := svc.CreateEmailRoute(ctx, first.WorkspaceID, model.CreateSupportEmailRouteRequest{MailboxID: first.MailboxID}, actorID)
		if err != nil || active.ID != first.ID || active.ForwardingVerifiedAt == nil {
			t.Fatal("active route must remain unchanged", err)
		}
		if err := svc.DisableEmailRoute(ctx, first.WorkspaceID, first.ID); err != nil {
			t.Fatal(err)
		}
		restored, err := svc.CreateEmailRoute(ctx, first.WorkspaceID, model.CreateSupportEmailRouteRequest{MailboxID: first.MailboxID}, actorID)
		if err != nil {
			t.Fatal(err)
		}
		if restored.ForwardingVerifiedAt != nil || restored.VerificationSentAt != nil || restored.ConfirmationReceivedAt != nil || restored.ForwardingVerificationToken != "" || restored.ForwardingLastError != nil {
			t.Fatal("stale verification state was retained")
		}
		if restored.ID != first.ID || restored.InboundAddress != first.InboundAddress || !restored.Active {
			t.Fatalf("expected existing route restored, got %+v", restored)
		}
	}
}
