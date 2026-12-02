package service

import (
	"errors"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// ErrAccountSuspended blocks every sign-in, refresh and token for a suspended
// account.
var ErrAccountSuspended = errors.New("this account is suspended; contact support")

// issueUserSession mints an app token pair. Every sign-in path calls it, so a
// suspension can't be bypassed by choosing another way in.
func issueUserSession(jwt *auth.JWTManager, user *model.User, rememberMe, mfaSatisfied bool) (string, string, error) {
	if err := checkUserActive(user); err != nil {
		return "", "", err
	}
	return jwt.GenerateTokenPair(
		user.ID,
		user.Email,
		rememberMe,
		auth.WithMFASatisfied(mfaSatisfied),
		auth.WithSessionVersion(user.SessionVersion()),
		auth.WithPlatformAdmin(user.IsPlatformOperator()),
	)
}

// checkUserActive rejects a missing or suspended account.
func checkUserActive(user *model.User) error {
	if user == nil {
		return ErrInvalidCredentials
	}
	if user.SuspendedAt != nil {
		return ErrAccountSuspended
	}
	return nil
}
