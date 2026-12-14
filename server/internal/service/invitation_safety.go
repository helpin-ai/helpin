package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrInvalidPublicName = errors.New("use a name of up to 100 characters without links, control characters or payment solicitations")
	ErrInvitationLimit   = errors.New("invitation limit reached, try again later")
	suspiciousName       = regexp.MustCompile(`(?i)https?\s*:|www\.|\b(?:psee\.io|606\.su)\b|[\pL\d-]+\s*[.。]\s*[\pL]{2,}\s*[/?:#]|\b(?:click (?:this|here)|claim your|referral payment|official recipient|receive your payment)\b|[$💲]\s*\d{3,}`)
)

func validatePublicName(name string) error {
	if utf8.RuneCountInString(name) > 100 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ErrInvalidPublicName
	}
	normalized := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, norm.NFKC.String(name))
	normalized = strings.Join(strings.Fields(normalized), " ")
	if normalized == "" || suspiciousName.MatchString(normalized) {
		return ErrInvalidPublicName
	}
	return nil
}

// Share the same sender budget across workspaces, resends and API replicas.
func (s *InviteService) authorizeInvitation(ctx context.Context, userID, workspaceID, email string) (string, string, error) {
	if err := validateAccountEmail(email); err != nil {
		return "", "", err
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil || user == nil {
		return "", "", errors.New("could not verify sender")
	}
	if err := checkUserActive(user); err != nil {
		return "", "", err
	}
	if !s.allowUnverified && user.EmailVerifiedAt == nil {
		return "", "", ErrEmailVerificationPending
	}
	if err := validatePublicName(user.FullName); err != nil {
		return "", "", err
	}
	ws, err := s.workspaceRepo.GetByID(ctx, workspaceID)
	if err != nil || ws == nil {
		return "", "", errors.New("could not verify workspace")
	}
	if err := validatePublicName(ws.Name); err != nil {
		return "", "", err
	}
	var daily int64
	if time.Since(user.CreatedAt) < 7*24*time.Hour {
		daily = 25
	}
	ok, err := s.invitationRepo.ReserveAttempt(ctx, userID, 10, daily)
	if err != nil {
		s.logger.ErrorContext(ctx, "check invitation limits", "error", err)
		return "", "", errors.New("could not check invitation limits")
	}
	if !ok {
		return "", "", ErrInvitationLimit
	}
	return user.FullName, ws.Name, nil
}
