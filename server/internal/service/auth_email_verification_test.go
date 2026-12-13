package service

import (
	"errors"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"gorm.io/gorm"
)

func verificationFixture(t *testing.T) (*AuthService, *gorm.DB, *authSignupEmailSpy, *model.User) {
	t.Helper()
	svc, db, mail := newAuthSignupTestService(t)
	user, err := svc.userRepo.Create(t.Context(), "test@example.com", "unused", "Test")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResendEmailVerification(t.Context(), user.ID); err != nil {
		t.Fatal(err)
	}
	return svc, db, mail, user
}

func advanceVerificationCooldown(t *testing.T, db *gorm.DB, userID string) {
	t.Helper()
	if err := db.Model(&model.EmailVerificationToken{}).Where("user_id = ?", userID).
		Update("created_at", time.Now().UTC().Add(-2*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
}

func TestVerificationLinksWorkInEitherOrder(t *testing.T) {
	for _, first := range []string{"original", "replacement"} {
		t.Run(first, func(t *testing.T) {
			svc, db, mail, user := verificationFixture(t)
			ctx := t.Context()
			original := extractResetToken(t, mail.verificationURL)
			advanceVerificationCooldown(t, db, user.ID)
			if err := svc.RequestEmailVerification(ctx, " TEST@example.com ", ""); err != nil {
				t.Fatal(err)
			}
			replacement := extractResetToken(t, mail.verificationURL)
			if replacement == original {
				t.Fatal("resend did not issue another link")
			}
			if first == "replacement" {
				original, replacement = replacement, original
			}
			verified, err := svc.VerifyEmail(ctx, original)
			if err != nil {
				t.Fatal(err)
			}
			var active int64
			if err := db.Model(&model.EmailVerificationToken{}).Where("used_at IS NULL").Count(&active).Error; err != nil || active != 0 {
				t.Fatalf("remaining links = %d, err = %v", active, err)
			}
			other, err := svc.VerifyEmail(ctx, replacement)
			if err != nil || !verified.EmailVerifiedAt.Equal(*other.EmailVerifiedAt) {
				t.Fatalf("second link: %+v, %v", other, err)
			}
			mail.verificationURL = ""
			if err := svc.RequestEmailVerification(ctx, user.Email, ""); err != nil || mail.verificationURL != "" {
				t.Fatalf("public request for verified account: %v", err)
			}
		})
	}
}

func TestVerificationResendCooldown(t *testing.T) {
	svc, _, mail, user := verificationFixture(t)
	original := mail.verificationURL
	if err := svc.ResendEmailVerification(t.Context(), user.ID); !errors.Is(err, ErrVerificationCooldown) {
		t.Fatalf("resend: %v", err)
	}
	if err := svc.RequestEmailVerification(t.Context(), user.Email, ""); err != nil {
		t.Fatal(err)
	}
	if mail.verificationURL != original {
		t.Fatal("public request bypassed cooldown")
	}
	if _, err := svc.VerifyEmail(t.Context(), extractResetToken(t, original)); err != nil {
		t.Fatal(err)
	}
}

func TestVerificationFailedDeliveryPreservesOriginal(t *testing.T) {
	svc, db, mail, user := verificationFixture(t)
	first := extractResetToken(t, mail.verificationURL)
	advanceVerificationCooldown(t, db, user.ID)
	mail.err = errors.New("delivery failed")
	if err := svc.ResendEmailVerification(t.Context(), user.ID); !errors.Is(err, mail.err) {
		t.Fatalf("resend error: %v", err)
	}
	if _, err := svc.VerifyEmail(t.Context(), first); err != nil {
		t.Fatalf("original verification: %v", err)
	}
}

func TestVerificationExpiredOrSupersededLinkOnlyRequestsFreshMail(t *testing.T) {
	for _, field := range []string{"expires_at", "used_at"} {
		t.Run(field, func(t *testing.T) {
			svc, db, mail, user := verificationFixture(t)
			original := extractResetToken(t, mail.verificationURL)
			advanceVerificationCooldown(t, db, user.ID)
			if err := db.Model(&model.EmailVerificationToken{}).Where("user_id = ?", user.ID).Update(field, time.Now().UTC().Add(-time.Minute)).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := svc.VerifyEmail(t.Context(), original); !errors.Is(err, ErrExpiredVerificationLink) {
				t.Fatalf("verification: %v", err)
			}
			if err := svc.RequestEmailVerification(t.Context(), "", original); err != nil {
				t.Fatal(err)
			}
			next := extractResetToken(t, mail.verificationURL)
			if next == original || mail.verificationTo != user.Email {
				t.Fatal("replacement did not go to original mailbox")
			}
			if _, err := svc.VerifyEmail(t.Context(), next); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestVerificationRequestIgnoresUnknownSuspendedAndRevoked(t *testing.T) {
	svc, db, mail, user := verificationFixture(t)
	original := extractResetToken(t, mail.verificationURL)
	advanceVerificationCooldown(t, db, user.ID)
	mail.verificationURL = ""
	if err := svc.RequestEmailVerification(t.Context(), "nobody@example.com", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(user).Update("suspended_at", time.Now().UTC()).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RequestEmailVerification(t.Context(), user.Email, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyEmail(t.Context(), original); !errors.Is(err, ErrInvalidVerificationLink) {
		t.Fatalf("suspended account verified: %v", err)
	}
	if err := db.Model(user).Updates(map[string]any{"suspended_at": nil, "sessions_revoked_at": time.Now().UTC(), "email": "changed@example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RequestEmailVerification(t.Context(), "", original); err != nil {
		t.Fatal(err)
	}
	if mail.verificationURL != "" {
		t.Fatal("sent mail for unknown, suspended, or changed account")
	}
	if _, err := svc.VerifyEmail(t.Context(), original); !errors.Is(err, ErrInvalidVerificationLink) {
		t.Fatalf("revoked verification: %v", err)
	}
}
