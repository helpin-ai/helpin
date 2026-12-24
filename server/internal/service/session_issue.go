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
func issueUserSession(jwt *auth.JWTManager, user *model.User, rememberMe, mfaSatisfied bool, extra ...auth.TokenPairOption) (string, string, error) {
	if err := checkUserActive(user); err != nil {
		return "", "", err
	}
	opts := []auth.TokenPairOption{
		auth.WithMFASatisfied(mfaSatisfied),
		auth.WithSessionVersion(user.SessionVersion()),
		auth.WithPlatformAdmin(user.IsPlatformOperator()),
	}
	return jwt.GenerateTokenPair(user.ID, user.Email, rememberMe, append(opts, extra...)...)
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
