//go:build integration

package service

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type verificationGateSpy struct {
	signupGate
	calls atomic.Int32
}

func (g *verificationGateSpy) GrantEnvAdminOnVerification(_ context.Context, _ *model.User) {
	g.calls.Add(1)
}

// Exercise the account row lock on separate connections. SQLite ignores FOR UPDATE.
func TestVerificationConcurrentPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set AUTH_TEST_DATABASE_URL to a migrated disposable PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	users := repository.NewUserRepository(db)
	user, err := users.Create(t.Context(), uuid.NewString()+"@example.test", "unused", "Test")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Delete(user)
	defer db.Where("user_id = ?", user.ID).Delete(&model.EmailVerificationToken{})
	mail := &authSignupEmailSpy{}
	svc := NewAuthService(users, nil, nil, nil, repository.NewEmailVerificationTokenRepository(db), nil, nil, mail, "", nil)
	gate := &verificationGateSpy{}
	svc.signupGate = gate

	const clients = 8
	start := make(chan struct{})
	results := make(chan error, clients)
	for range clients {
		go func() {
			<-start
			results <- svc.ResendEmailVerification(t.Context(), user.ID)
		}()
	}
	close(start)
	sent := 0
	for range clients {
		if err := <-results; err == nil {
			sent++
		} else if !errors.Is(err, ErrVerificationCooldown) {
			t.Errorf("resend: %v", err)
		}
	}
	if sent != 1 {
		t.Fatalf("sent %d emails, want 1", sent)
	}
	token := extractResetToken(t, mail.verificationURL)
	verify := make(chan struct{})
	for range clients {
		go func() {
			<-verify
			_, err := svc.VerifyEmail(t.Context(), token)
			results <- err
		}()
	}
	close(verify)
	for range clients {
		if err := <-results; err != nil {
			t.Errorf("verification: %v", err)
		}
	}
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("verification side effects ran %d times, want 1", got)
	}
}
