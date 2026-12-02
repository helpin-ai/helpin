//go:build ee

package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// Impersonation limits.
const (
	ImpersonationMaxDuration = 30 * time.Minute
	impersonationCodeTTL     = 60 * time.Second

	AdminActionImpersonationStart = "user.impersonation.start"
	AdminActionImpersonationEnd   = "user.impersonation.end"
)

var (
	// ErrImpersonationInvalid covers an unknown, used or expired code and an
	// ended or expired session.
	ErrImpersonationInvalid = errors.New("this view-as-user session is no longer valid")
	// ErrAdminUserSuspended blocks viewing as a suspended user.
	ErrAdminUserSuspended = errors.New("this user is suspended; unsuspend them before viewing as them")
)

// ImpersonationStart is what the admin console needs to open the app tab.
type ImpersonationStart struct {
	SessionID string    `json:"session_id"`
	ExpiresAt time.Time `json:"expires_at"`
	// AppURL opens the app as the user. The one-time code sits in the URL
	// fragment, so it never reaches a server log or a Referer header.
	AppURL string `json:"app_url"`
}

// ImpersonationPerson is a user shown in the impersonation banner.
type ImpersonationPerson struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"full_name"`
}

// ImpersonationToken is a read-only app token for the session.
type ImpersonationToken struct {
	AccessToken      string              `json:"access_token"`
	ExpiresAt        time.Time           `json:"expires_at"`
	SessionID        string              `json:"session_id"`
	SessionExpiresAt time.Time           `json:"session_expires_at"`
	User             ImpersonationPerson `json:"user"`
	OperatorEmail    string              `json:"operator_email"`
}

// AdminImpersonationService runs read-only "view as user" sessions.
type AdminImpersonationService struct {
	repo       *eerepository.AdminRepository
	users      adminUserStore
	jwt        *auth.JWTManager
	appBaseURL string
	now        func() time.Time
}

// NewAdminImpersonationService creates an AdminImpersonationService. appBaseURL
// is the main app's origin.
func NewAdminImpersonationService(repo *eerepository.AdminRepository, users adminUserStore, jwt *auth.JWTManager, appBaseURL string, now func() time.Time) *AdminImpersonationService {
	if now == nil {
		now = time.Now
	}
	return &AdminImpersonationService{repo: repo, users: users, jwt: jwt, appBaseURL: strings.TrimRight(appBaseURL, "/"), now: now}
}

// Start opens a session for actor to view the app as target, for at most
// ImpersonationMaxDuration.
func (s *AdminImpersonationService) Start(ctx context.Context, actor AdminActor, targetID, reason string, minutes int) (*ImpersonationStart, error) {
	reason, err := adminReason(reason)
	if err != nil {
		return nil, err
	}
	target, err := s.users.GetByID(ctx, targetID)
	if err != nil {
		return nil, err
	}
	if target != nil && strings.EqualFold(target.ID, actor.UserID) {
		return nil, ErrAdminSelfAction
	}
	if err := checkImpersonationTarget(target); err != nil {
		return nil, err
	}
	duration := ImpersonationMaxDuration
	if minutes > 0 && time.Duration(minutes)*time.Minute < duration {
		duration = time.Duration(minutes) * time.Minute
	}
	code, codeHash, err := newImpersonationCode()
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	session := &eerepository.ImpersonationSession{
		ID: uuid.NewString(), ActorUserID: actor.UserID, TargetUserID: target.ID, Reason: reason,
		CodeHash: codeHash, CodeExpiresAt: now.Add(impersonationCodeTTL), ExpiresAt: now.Add(duration),
	}
	audit := actor.audit(AdminActionImpersonationStart, adminTargetUser, target.ID, reason)
	audit.Changes = map[string]any{"session_id": session.ID, "expires_at": session.ExpiresAt, "duration_minutes": int(duration.Minutes())}
	if err := s.repo.CreateImpersonation(ctx, session, audit); err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "impersonation started", "session_id", session.ID, "actor_user_id", actor.UserID, "target_user_id", target.ID)
	return &ImpersonationStart{SessionID: session.ID, ExpiresAt: session.ExpiresAt, AppURL: s.appBaseURL + "/impersonate#code=" + code}, nil
}

// Exchange turns a one-time code into the session's first read-only token.
func (s *AdminImpersonationService) Exchange(ctx context.Context, code string) (*ImpersonationToken, error) {
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 128 {
		return nil, ErrImpersonationInvalid
	}
	session, err := s.repo.ClaimImpersonationCode(ctx, hashImpersonationCode(code), s.now().UTC())
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrImpersonationInvalid
	}
	return s.issue(ctx, session)
}

// Refresh issues a new token while the session behind claims is still
// active and both people still qualify.
func (s *AdminImpersonationService) Refresh(ctx context.Context, claims *auth.Claims) (*ImpersonationToken, error) {
	session, err := s.sessionFor(ctx, claims)
	if err != nil {
		return nil, err
	}
	return s.issue(ctx, session)
}

// End ends the session behind claims, from the banner in the app tab.
func (s *AdminImpersonationService) End(ctx context.Context, claims *auth.Claims) error {
	session, err := s.matchingSession(ctx, claims)
	if err != nil {
		return err
	}
	if !session.Active(s.now()) {
		return nil
	}
	operator, err := s.users.GetByID(ctx, session.ActorUserID)
	if err != nil {
		return err
	}
	actor := AdminActor{UserID: session.ActorUserID}
	if operator != nil {
		actor.Email = operator.Email
	}
	return s.end(ctx, session, "operator", actor, "Ended from the app")
}

// EndByAdmin ends a session from the admin console.
func (s *AdminImpersonationService) EndByAdmin(ctx context.Context, actor AdminActor, sessionID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		reason = "Ended from the admin console"
	}
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	session, err := s.repo.GetImpersonation(ctx, sessionID)
	if err != nil {
		return err
	}
	if session == nil {
		return eerepository.ErrAdminNotFound
	}
	return s.end(ctx, session, "admin", actor, reason)
}

// List returns sessions newest first. activeOnly keeps sessions still running.
func (s *AdminImpersonationService) List(ctx context.Context, actorID, targetID string, activeOnly bool, cursor string, limit int) (*AdminPage[eerepository.ImpersonationSession], error) {
	after, err := eerepository.DecodeAdminCursor(cursor)
	if err != nil {
		return nil, err
	}
	filter := eerepository.ImpersonationFilter{ActorUserID: actorID, TargetUserID: targetID}
	if activeOnly {
		now := s.now().UTC()
		filter.ActiveAt = &now
	}
	limit = adminPageLimit(limit)
	rows, err := s.repo.ListImpersonations(ctx, filter, after, limit+1)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, 2*len(rows))
	for _, row := range rows {
		ids = append(ids, row.ActorUserID, row.TargetUserID)
	}
	emails, err := s.repo.UserEmails(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].ActorEmail, rows[i].TargetEmail = emails[rows[i].ActorUserID], emails[rows[i].TargetUserID]
	}
	return adminPage(rows, limit, func(r eerepository.ImpersonationSession) (time.Time, string) { return r.CreatedAt, r.ID }), nil
}

func (s *AdminImpersonationService) end(ctx context.Context, session *eerepository.ImpersonationSession, endedBy string, actor AdminActor, reason string) error {
	audit := actor.audit(AdminActionImpersonationEnd, adminTargetUser, session.TargetUserID, reason)
	audit.Changes = map[string]any{"session_id": session.ID, "ended_by": endedBy}
	ended, err := s.repo.EndImpersonation(ctx, session.ID, endedBy, s.now().UTC(), audit)
	if err != nil {
		return err
	}
	if ended {
		slog.InfoContext(ctx, "impersonation ended", "session_id", session.ID, "ended_by", endedBy)
	}
	return nil
}

// sessionFor loads the active session a token belongs to and checks the token
// matches it.
func (s *AdminImpersonationService) sessionFor(ctx context.Context, claims *auth.Claims) (*eerepository.ImpersonationSession, error) {
	session, err := s.matchingSession(ctx, claims)
	if err != nil {
		return nil, err
	}
	if !session.Active(s.now()) {
		return nil, ErrImpersonationInvalid
	}
	return session, nil
}

func (s *AdminImpersonationService) matchingSession(ctx context.Context, claims *auth.Claims) (*eerepository.ImpersonationSession, error) {
	if claims == nil || !claims.IsImpersonation() || claims.ImpersonationID == "" {
		return nil, ErrImpersonationInvalid
	}
	session, err := s.repo.GetImpersonation(ctx, claims.ImpersonationID)
	if err != nil {
		return nil, err
	}
	if session == nil || session.TargetUserID != claims.UserID || session.ActorUserID != claims.ImpersonatorID {
		return nil, ErrImpersonationInvalid
	}
	return session, nil
}

// Active reports whether a view-as token may still be used: its session is
// running and both people still qualify. RequireAuth calls it on every
// view-as request, so ending a session stops its tokens at once.
func (s *AdminImpersonationService) Active(ctx context.Context, claims *auth.Claims) (bool, error) {
	session, err := s.sessionFor(ctx, claims)
	if err == nil {
		_, _, err = s.parties(ctx, session)
	}
	if errors.Is(err, ErrImpersonationInvalid) {
		return false, nil
	}
	return err == nil, err
}

// issue re-checks the operator and the user, then mints a token.
func (s *AdminImpersonationService) issue(ctx context.Context, session *eerepository.ImpersonationSession) (*ImpersonationToken, error) {
	operator, target, err := s.parties(ctx, session)
	if err != nil {
		return nil, err
	}
	token, expiresAt, err := s.jwt.GenerateImpersonationToken(target.ID, target.Email, session.ID, operator.ID, session.ExpiresAt)
	if err != nil {
		return nil, ErrImpersonationInvalid
	}
	return &ImpersonationToken{
		AccessToken: token, ExpiresAt: expiresAt, SessionID: session.ID, SessionExpiresAt: session.ExpiresAt,
		User:          ImpersonationPerson{ID: target.ID, Email: target.Email, FullName: target.FullName},
		OperatorEmail: operator.Email,
	}, nil
}

// parties loads the operator and the user of a session. An operator who lost
// the permission or signed out, or a user who became suspended or a platform
// admin, ends the session.
func (s *AdminImpersonationService) parties(ctx context.Context, session *eerepository.ImpersonationSession) (operator, target *model.User, err error) {
	operator, err = s.users.GetByID(ctx, session.ActorUserID)
	if err != nil {
		return nil, nil, err
	}
	if operator == nil || !operator.IsPlatformAdmin || operator.SuspendedAt != nil || operator.EmailVerifiedAt == nil ||
		!operator.TOTPVerified || !RoleHasPermission(PlatformRole(operator), PermAdminImpersonate) ||
		revokedAfter(operator.SessionsRevokedAt, session.CreatedAt) || revokedAfter(operator.AdminSessionsRevokedAt, session.CreatedAt) {
		return nil, nil, ErrImpersonationInvalid
	}
	target, err = s.users.GetByID(ctx, session.TargetUserID)
	if err != nil {
		return nil, nil, err
	}
	if checkImpersonationTarget(target) != nil || revokedAfter(target.SessionsRevokedAt, session.CreatedAt) {
		return nil, nil, ErrImpersonationInvalid
	}
	return operator, target, nil
}

// revokedAfter reports whether the operator's sessions were revoked after the
// view-as session started; signing out ends it too.
func revokedAfter(revokedAt *time.Time, started time.Time) bool {
	return revokedAt != nil && !revokedAt.Before(started)
}

func checkImpersonationTarget(target *model.User) error {
	switch {
	case target == nil:
		return eerepository.ErrAdminNotFound
	case target.IsPlatformAdmin:
		return ErrAdminProtectedUser
	case target.SuspendedAt != nil:
		return ErrAdminUserSuspended
	}
	return nil
}

func newImpersonationCode() (code, codeHash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generate impersonation code: %w", err)
	}
	code = base64.RawURLEncoding.EncodeToString(raw)
	return code, hashImpersonationCode(code), nil
}

func hashImpersonationCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}
