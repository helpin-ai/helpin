package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestPublicNameAndDomainChecks(t *testing.T) {
	for _, name := range []string{"LiveKit", "iBOX.Tools", "Marie-Claire", "李明", "فاطمة", "Payments Team"} {
		if err := validatePublicName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"🔔💲18300💲YOUR", "Click this link", "x.example/path", "htt\u200bps://example.org", "Ｒｅｆｅｒｒａｌ payment", "line\nbreak", strings.Repeat("x", 101)} {
		if validatePublicName(name) == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, email := range []string{"test@Sub.QRYPTY.COM.", "test@mailinator。com", "test@duhastmail.com"} {
		if !isDisposableEmailDomain(email) {
			t.Errorf("accepted %q", email)
		}
	}
	if isDisposableEmailDomain("test@notmailinator.com") {
		t.Fatal("blocked unrelated domain")
	}
}

func TestInvitationSafety(t *testing.T) {
	db, workspaces := newWorkspaceTestHarness(t)
	ctx := context.Background()
	const owner = "owner-1"
	mustExec(t, db, "UPDATE users SET email_verified_at=NULL")
	if _, err := workspaces.Create(ctx, model.CreateWorkspaceRequest{Name: "Team", Slug: "team"}, owner); !errors.Is(err, ErrEmailVerificationPending) {
		t.Fatal(err)
	}
	seedWorkspace(t, db, "ws", "LiveKit", "livekit", owner)
	seedWorkspaceMember(t, db, "member", "ws", owner, "owner@test.com", "Test Owner", "owner")
	invites := NewInviteService(repository.NewInvitationRepository(db), workspaces.workspaceRepo, nil, repository.NewUserRepository(db), nil, stubInviteEmailSender{}, "http://localhost", nil)
	req := model.CreateInvitationRequest{WorkspaceID: "ws", Email: "recipient@example.com", Role: "member"}
	if _, err := invites.CreateInvitation(ctx, req, owner); !errors.Is(err, ErrEmailVerificationPending) {
		t.Fatal(err)
	}
	mustExec(t, db, "UPDATE users SET email_verified_at=CURRENT_TIMESTAMP")
	res, err := invites.CreateInvitation(ctx, req, owner)
	if err != nil {
		t.Fatal(err)
	}
	resend := func() error { return invites.ResendInvitation(ctx, res.ID, owner) }
	mustExec(t, db, "UPDATE users SET email_verified_at=NULL")
	if err := resend(); !errors.Is(err, ErrEmailVerificationPending) {
		t.Fatal(err)
	}
	mustExec(t, db, "UPDATE users SET email_verified_at=CURRENT_TIMESTAMP")
	mustExec(t, db, "UPDATE workspaces SET name='click here'")
	if resend() == nil {
		t.Fatal("resent unsafe existing name")
	}
	mustExec(t, db, "UPDATE workspaces SET name='Team'")
	for i := 1; i < 10; i++ {
		if err := resend(); err != nil {
			t.Fatalf("resend %d: %v", i, err)
		}
	}
	before, err := invites.invitationRepo.GetByID(ctx, res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := resend(); !errors.Is(err, ErrInvitationLimit) {
		t.Fatal(err)
	}
	after, err := invites.invitationRepo.GetByID(ctx, res.ID)
	if err != nil || before.Token != after.Token {
		t.Fatal("blocked resend rotated token")
	}
	seedWorkspace(t, db, "other", "Other", "other", owner)
	req.WorkspaceID = "other"
	if _, err := invites.CreateInvitation(ctx, req, owner); !errors.Is(err, ErrInvitationLimit) {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.WorkspaceMember{}).Where("workspace_id=?", "other").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("blocked invite created member")
	}
	for i := 10; i < 25; i++ {
		if i%10 == 0 {
			mustExec(t, db, "UPDATE invitation_attempts SET created_at=?", time.Now().UTC().Add(-2*time.Minute))
		}
		if err := resend(); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	if err := resend(); !errors.Is(err, ErrInvitationLimit) {
		t.Fatal(err)
	}
	mustExec(t, db, "UPDATE users SET created_at=?", time.Now().Add(-8*24*time.Hour))
	if err := resend(); err != nil {
		t.Fatal(err)
	}
}

func TestUnsafePublicNameWrites(t *testing.T) {
	ctx := context.Background()
	auth, _ := newAuthService(t)
	name := "Click here for a referral payment"
	if _, err := auth.Signup(ctx, model.SignupRequest{Email: "user@example.com", FullName: name, Password: "password123"}); !errors.Is(err, ErrInvalidPublicName) {
		t.Fatal(err)
	}
	if _, err := auth.UpdateProfile(ctx, "user", model.UpdateProfileRequest{FullName: &name}); !errors.Is(err, ErrInvalidPublicName) {
		t.Fatal(err)
	}
	_, ws := newWorkspaceTestHarness(t)
	if _, err := ws.Create(ctx, model.CreateWorkspaceRequest{Name: name, Slug: "team"}, "owner-1"); !errors.Is(err, ErrInvalidPublicName) {
		t.Fatal(err)
	}
	if _, err := ws.Update(ctx, "ws", model.UpdateWorkspaceRequest{Name: &name}, "owner-1"); !errors.Is(err, ErrInvalidPublicName) {
		t.Fatal(err)
	}
}
