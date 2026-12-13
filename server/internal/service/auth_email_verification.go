package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

var (
	ErrInvalidVerificationLink = errors.New("verification link is invalid")
	ErrExpiredVerificationLink = errors.New("verification link is no longer valid")
	ErrVerificationCooldown    = errors.New("please wait a minute before requesting another verification email")
	ErrAlreadyVerified         = errors.New("email already verified")
)

// VerifyEmail changes the account once. A second visit within the link lifetime
// can confirm that result, but cannot create a session or repeat signup effects.
func (s *AuthService) VerifyEmail(ctx context.Context, rawToken string) (*model.EmailVerificationResult, error) {
	if rawToken == "" {
		return nil, ErrInvalidVerificationLink
	}
	if s.emailVerificationRepo == nil {
		return nil, fmt.Errorf("email verification is not configured")
	}
	var user *model.User
	var changed bool
	err := s.emailVerificationRepo.WithTx(ctx, func(tokens *repository.EmailVerificationTokenRepository, tx *gorm.DB) error {
		link, err := tokens.GetByTokenHash(ctx, hashEmailVerificationToken(rawToken))
		if err != nil {
			return err
		}
		if link == nil {
			return ErrInvalidVerificationLink
		}
		users := repository.NewUserRepository(tx)
		account, err := users.GetByIDForUpdate(ctx, link.UserID)
		if err != nil {
			return err
		}
		if checkUserActive(account) != nil || account.SessionVersion() != link.AccountVersion {
			return ErrInvalidVerificationLink
		}

		now := time.Now().UTC()
		if account.EmailVerifiedAt != nil {
			if !link.ExpiresAt.After(now) {
				return ErrInvalidVerificationLink
			}
			user = account
			return nil
		}
		// Old installations also marked earlier links used on every resend.
		// Never reactivate those links. They may only request mail to the same address.
		if link.UsedAt != nil || !link.ExpiresAt.After(now) {
			return ErrExpiredVerificationLink
		}
		user, err = users.MarkEmailVerified(ctx, account.ID, now)
		if err != nil {
			return err
		}
		changed = true
		return tokens.InvalidateAllForUser(ctx, account.ID, link.AccountVersion, now)
	})
	if err != nil {
		return nil, err
	}
	if changed && s.signupGate != nil {
		s.signupGate.GrantEnvAdminOnVerification(ctx, user)
	}
	return &model.EmailVerificationResult{
		ID: user.ID, EmailVerified: true, EmailVerifiedAt: user.EmailVerifiedAt,
	}, nil
}

// ResendEmailVerification reports failures only to the authenticated owner.
func (s *AuthService) ResendEmailVerification(ctx context.Context, userID string) error {
	if !s.requireEmailVerification {
		return fmt.Errorf("email verification is disabled for this installation")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}
	if err := checkUserActive(user); err != nil {
		return err
	}
	return s.sendEmailVerification(ctx, user)
}

// RequestEmailVerification is the signed-out recovery path. An old link can
// address mail only to its original account version, never a caller-supplied recipient.
func (s *AuthService) RequestEmailVerification(ctx context.Context, email, token string) error {
	if s.emailVerificationRepo == nil {
		return fmt.Errorf("email verification is not configured")
	}
	var user *model.User
	var err error
	if token != "" {
		link, lookupErr := s.emailVerificationRepo.GetByTokenHash(ctx, hashEmailVerificationToken(token))
		if lookupErr != nil || link == nil {
			return lookupErr
		}
		user, err = s.userRepo.GetByID(ctx, link.UserID)
		if err == nil && (user == nil || link.AccountVersion != user.SessionVersion()) {
			return nil
		}
	} else {
		user, err = s.userRepo.GetByEmail(ctx, normalizeAuthEmail(email))
	}
	if err != nil {
		return err
	}
	if checkUserActive(user) != nil || user.EmailVerifiedAt != nil {
		return nil
	}
	err = s.sendEmailVerification(ctx, user)
	if errors.Is(err, ErrVerificationCooldown) || errors.Is(err, ErrAlreadyVerified) {
		return nil
	}
	return err
}

func (s *AuthService) sendEmailVerification(ctx context.Context, user *model.User) error {
	if user == nil || (!s.requireEmailVerification && !user.SignupVerificationPending) {
		return nil
	}
	if user.EmailVerifiedAt != nil {
		return ErrAlreadyVerified
	}
	if s.emailVerificationRepo == nil || !appEmailReady(s.emailClient) {
		return fmt.Errorf("verification email is not configured")
	}
	rawToken, tokenHash, err := generateEmailVerificationToken()
	if err != nil {
		return err
	}

	// Serialize issuance with verification and account edits. Keep earlier links
	// usable even when the new message is delayed or fails to send.
	err = s.emailVerificationRepo.WithTx(ctx, func(tokens *repository.EmailVerificationTokenRepository, tx *gorm.DB) error {
		current, err := repository.NewUserRepository(tx).GetByIDForUpdate(ctx, user.ID)
		if err != nil {
			return err
		}
		if checkUserActive(current) != nil || current.SessionVersion() != user.SessionVersion() || current.Email != user.Email {
			return ErrInvalidVerificationLink
		}
		if current.EmailVerifiedAt != nil {
			return ErrAlreadyVerified
		}
		now := time.Now().UTC()
		recent, err := tokens.IssuedSince(ctx, current.ID, current.SessionVersion(), now.Add(-time.Minute))
		if err != nil {
			return err
		}
		if recent {
			return ErrVerificationCooldown
		}
		return tokens.Create(ctx, &model.EmailVerificationToken{
			AccountVersion: current.SessionVersion(), UserID: current.ID, TokenHash: tokenHash,
			CreatedAt: now, ExpiresAt: now.Add(emailVerificationTTL),
		})
	})
	if err != nil {
		return err
	}
	return s.emailClient.SendVerificationEmail(user.Email, user.FullName, buildEmailVerificationURL(s.appBaseURL, rawToken))
}
