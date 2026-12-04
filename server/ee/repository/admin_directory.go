//go:build ee

package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// AdminRepository serves the admin console: read-only listings across every
// tenant, user account changes and the audit trail.
type AdminRepository struct {
	db *gorm.DB
}

// NewAdminRepository creates an AdminRepository.
func NewAdminRepository(db *gorm.DB) *AdminRepository {
	return &AdminRepository{db: db}
}

// AdminUserRow is one user in the admin user list.
type AdminUserRow struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	FullName        string     `json:"full_name"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	IsPlatformAdmin bool       `json:"is_platform_admin"`
	TOTPVerified    bool       `json:"two_factor_enabled" gorm:"column:totp_verified"`
	GoogleLinked    bool       `json:"google_linked"`
	SuspendedAt     *time.Time `json:"suspended_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

// AdminUserMembership is an organization or workspace a user belongs to.
type AdminUserMembership struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Slug           string  `json:"slug"`
	WorkspaceKey   string  `json:"workspace_key,omitempty"`
	OrganizationID *string `json:"organization_id,omitempty"`
	Role           string  `json:"role"`
	Status         string  `json:"status,omitempty"`
}

// AdminUserDetail is one user with their sign-in methods and memberships.
type AdminUserDetail struct {
	AdminUserRow
	PasskeyCount      int64                 `json:"passkey_count"`
	SessionsRevokedAt *time.Time            `json:"sessions_revoked_at"`
	Organizations     []AdminUserMembership `json:"organizations"`
	Workspaces        []AdminUserMembership `json:"workspaces"`
}

// AdminOrganizationRow is one organization in the admin list.
type AdminOrganizationRow struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Slug           string    `json:"slug"`
	OwnerID        string    `json:"owner_id"`
	OwnerEmail     string    `json:"owner_email"`
	MemberCount    int64     `json:"member_count"`
	WorkspaceCount int64     `json:"workspace_count"`
	CreatedAt      time.Time `json:"created_at"`
}

// AdminMember is a person in an organization or workspace.
type AdminMember struct {
	UserID   *string `json:"user_id"`
	Email    string  `json:"email"`
	FullName string  `json:"full_name"`
	Role     string  `json:"role"`
	Status   string  `json:"status,omitempty"`
}

// AdminOrganizationDetail adds members, workspaces and the Stripe customer.
type AdminOrganizationDetail struct {
	AdminOrganizationRow
	StripeCustomerID   *string               `json:"stripe_customer_id"`
	FounderPlanEnabled bool                  `json:"founder_plan_enabled"`
	Members            []AdminMember         `json:"members"`
	Workspaces         []AdminUserMembership `json:"workspaces"`
}

// AdminWorkspaceRow is one workspace in the admin list.
type AdminWorkspaceRow struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug"`
	WorkspaceKey     string    `json:"workspace_key"`
	OrganizationID   *string   `json:"organization_id"`
	OrganizationName *string   `json:"organization_name"`
	OwnerID          string    `json:"owner_id"`
	OwnerEmail       string    `json:"owner_email"`
	MemberCount      int64     `json:"member_count"`
	Plan             *string   `json:"plan"`
	BillingStatus    *string   `json:"billing_status"`
	CreatedAt        time.Time `json:"created_at"`
}

// AdminWorkspaceDetail adds members and Stripe references.
type AdminWorkspaceDetail struct {
	AdminWorkspaceRow
	StripeCustomerID     *string       `json:"stripe_customer_id"`
	StripeSubscriptionID *string       `json:"stripe_subscription_id"`
	TrialEndsAt          *time.Time    `json:"trial_ends_at"`
	CurrentPeriodEnd     *time.Time    `json:"current_period_end"`
	Members              []AdminMember `json:"members"`
}

// ErrAdminNotFound reports a missing user, organization or workspace.
var ErrAdminNotFound = errors.New("not found")

// likePattern builds a case-insensitive contains pattern with wildcards in
// the query escaped.
func likePattern(query string) string {
	escaper := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + escaper.Replace(strings.ToLower(strings.TrimSpace(query))) + "%"
}

const adminUserColumns = `users.id, users.email, users.full_name, users.email_verified_at,
	users.is_platform_admin, users.totp_verified,
	(users.google_subject IS NOT NULL AND users.google_subject <> '') AS google_linked,
	users.suspended_at, users.created_at`

// SearchUsers lists users newest first, filtered by email, name or exact id,
// and to suspended accounts when suspendedOnly is set.
func (r *AdminRepository) SearchUsers(ctx context.Context, query string, suspendedOnly bool, cursor *AdminCursor, limit int) ([]AdminUserRow, error) {
	q := r.db.WithContext(ctx).Table("users").Select(adminUserColumns)
	if suspendedOnly {
		q = q.Where("users.suspended_at IS NOT NULL")
	}
	if strings.TrimSpace(query) != "" {
		pattern := likePattern(query)
		q = q.Where(`(lower(users.email) LIKE ? ESCAPE '\' OR lower(users.full_name) LIKE ? ESCAPE '\' OR CAST(users.id AS TEXT) = ?)`,
			pattern, pattern, strings.TrimSpace(query))
	}
	var rows []AdminUserRow
	if err := afterCursor(q, "users", cursor).Order("users.created_at DESC, users.id DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	return rows, nil
}

// GetUserDetail returns one user with memberships, or ErrAdminNotFound.
func (r *AdminRepository) GetUserDetail(ctx context.Context, userID string) (*AdminUserDetail, error) {
	db := r.db.WithContext(ctx)
	var rows []AdminUserRow
	if err := db.Table("users").Select(adminUserColumns).Where("users.id = ?", userID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrAdminNotFound
	}
	detail := &AdminUserDetail{AdminUserRow: rows[0], Organizations: []AdminUserMembership{}, Workspaces: []AdminUserMembership{}}
	var sessions []struct{ SessionsRevokedAt *time.Time }
	if err := db.Table("users").Select("sessions_revoked_at").Where("id = ?", userID).Limit(1).Scan(&sessions).Error; err != nil {
		return nil, fmt.Errorf("get user sessions: %w", err)
	}
	if len(sessions) > 0 {
		detail.SessionsRevokedAt = sessions[0].SessionsRevokedAt
	}
	if err := db.Table("user_passkeys").Where("user_id = ?", userID).Count(&detail.PasskeyCount).Error; err != nil {
		return nil, fmt.Errorf("count passkeys: %w", err)
	}
	if err := db.Table("organization_members AS om").
		Select("o.id, o.name, o.slug, om.role").
		Joins("JOIN organizations o ON o.id = om.organization_id").
		Where("om.user_id = ?", userID).
		Order("o.name ASC").
		Scan(&detail.Organizations).Error; err != nil {
		return nil, fmt.Errorf("list user organizations: %w", err)
	}
	if err := db.Table("workspace_members AS wm").
		Select("w.id, w.name, w.slug, w.workspace_key, w.organization_id, wm.role, wm.status").
		Joins("JOIN workspaces w ON w.id = wm.workspace_id").
		Where("wm.user_id = ?", userID).
		Order("w.name ASC").
		Scan(&detail.Workspaces).Error; err != nil {
		return nil, fmt.Errorf("list user workspaces: %w", err)
	}
	return detail, nil
}

const adminOrganizationColumns = `organizations.id, organizations.name, organizations.slug, organizations.owner_id,
	COALESCE(owner.email, '') AS owner_email,
	(SELECT COUNT(*) FROM organization_members om WHERE om.organization_id = organizations.id) AS member_count,
	(SELECT COUNT(*) FROM workspaces w WHERE w.organization_id = organizations.id) AS workspace_count,
	organizations.created_at`

// ListOrganizations lists organizations newest first, filtered by name, slug,
// owner email or exact id.
func (r *AdminRepository) ListOrganizations(ctx context.Context, query string, cursor *AdminCursor, limit int) ([]AdminOrganizationRow, error) {
	q := r.db.WithContext(ctx).Table("organizations").
		Select(adminOrganizationColumns).
		Joins("LEFT JOIN users owner ON owner.id = organizations.owner_id")
	if strings.TrimSpace(query) != "" {
		pattern := likePattern(query)
		q = q.Where(`(lower(organizations.name) LIKE ? ESCAPE '\' OR lower(organizations.slug) LIKE ? ESCAPE '\' OR lower(owner.email) LIKE ? ESCAPE '\' OR CAST(organizations.id AS TEXT) = ?)`,
			pattern, pattern, pattern, strings.TrimSpace(query))
	}
	var rows []AdminOrganizationRow
	if err := afterCursor(q, "organizations", cursor).Order("organizations.created_at DESC, organizations.id DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list organizations: %w", err)
	}
	return rows, nil
}

// GetOrganizationDetail returns one organization, or ErrAdminNotFound.
func (r *AdminRepository) GetOrganizationDetail(ctx context.Context, orgID string) (*AdminOrganizationDetail, error) {
	db := r.db.WithContext(ctx)
	var rows []AdminOrganizationRow
	if err := db.Table("organizations").Select(adminOrganizationColumns).
		Joins("LEFT JOIN users owner ON owner.id = organizations.owner_id").
		Where("organizations.id = ?", orgID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("get organization: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrAdminNotFound
	}
	detail := &AdminOrganizationDetail{AdminOrganizationRow: rows[0], Members: []AdminMember{}, Workspaces: []AdminUserMembership{}}
	var billing []struct {
		StripeCustomerID   *string
		FounderPlanEnabled bool
	}
	if err := db.Table("organization_billing").Select("stripe_customer_id, founder_plan_enabled").
		Where("organization_id = ?", orgID).Limit(1).Scan(&billing).Error; err != nil {
		return nil, fmt.Errorf("get organization billing: %w", err)
	}
	if len(billing) > 0 {
		detail.StripeCustomerID, detail.FounderPlanEnabled = billing[0].StripeCustomerID, billing[0].FounderPlanEnabled
	}
	if err := db.Table("organization_members AS om").
		Select("om.user_id, u.email, u.full_name, om.role").
		Joins("JOIN users u ON u.id = om.user_id").
		Where("om.organization_id = ?", orgID).
		Order("u.email ASC").
		Scan(&detail.Members).Error; err != nil {
		return nil, fmt.Errorf("list organization members: %w", err)
	}
	if err := db.Table("workspaces AS w").
		Select("w.id, w.name, w.slug, w.workspace_key, w.organization_id").
		Where("w.organization_id = ?", orgID).
		Order("w.name ASC").
		Scan(&detail.Workspaces).Error; err != nil {
		return nil, fmt.Errorf("list organization workspaces: %w", err)
	}
	return detail, nil
}

const adminWorkspaceColumns = `workspaces.id, workspaces.name, workspaces.slug, workspaces.workspace_key,
	workspaces.organization_id, org.name AS organization_name, workspaces.owner_id,
	COALESCE(owner.email, '') AS owner_email,
	(SELECT COUNT(*) FROM workspace_members wm WHERE wm.workspace_id = workspaces.id AND wm.status = 'active') AS member_count,
	wb.plan, wb.status AS billing_status, workspaces.created_at`

func (r *AdminRepository) workspaceQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("workspaces").
		Select(adminWorkspaceColumns).
		Joins("LEFT JOIN organizations org ON org.id = workspaces.organization_id").
		Joins("LEFT JOIN users owner ON owner.id = workspaces.owner_id").
		Joins("LEFT JOIN workspace_billing wb ON wb.workspace_id = workspaces.id")
}

// ListWorkspaces lists workspaces newest first, filtered by name, slug, key,
// owner email, organization name, or exact workspace or organization id.
func (r *AdminRepository) ListWorkspaces(ctx context.Context, query string, cursor *AdminCursor, limit int) ([]AdminWorkspaceRow, error) {
	q := r.workspaceQuery(ctx)
	if strings.TrimSpace(query) != "" {
		pattern := likePattern(query)
		q = q.Where(`(lower(workspaces.name) LIKE ? ESCAPE '\' OR lower(workspaces.slug) LIKE ? ESCAPE '\' OR lower(workspaces.workspace_key) = ? OR lower(owner.email) LIKE ? ESCAPE '\' OR lower(org.name) LIKE ? ESCAPE '\' OR CAST(workspaces.id AS TEXT) = ? OR CAST(workspaces.organization_id AS TEXT) = ?)`,
			pattern, pattern, strings.ToLower(strings.TrimSpace(query)), pattern, pattern, strings.TrimSpace(query), strings.TrimSpace(query))
	}
	var rows []AdminWorkspaceRow
	if err := afterCursor(q, "workspaces", cursor).Order("workspaces.created_at DESC, workspaces.id DESC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	return rows, nil
}

// GetWorkspaceDetail returns one workspace, or ErrAdminNotFound.
func (r *AdminRepository) GetWorkspaceDetail(ctx context.Context, workspaceID string) (*AdminWorkspaceDetail, error) {
	db := r.db.WithContext(ctx)
	var rows []AdminWorkspaceRow
	if err := r.workspaceQuery(ctx).Where("workspaces.id = ?", workspaceID).Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("get workspace: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrAdminNotFound
	}
	detail := &AdminWorkspaceDetail{AdminWorkspaceRow: rows[0], Members: []AdminMember{}}
	var billing []struct {
		StripeCustomerID     *string
		StripeSubscriptionID *string
		TrialEndsAt          *time.Time
		CurrentPeriodEnd     *time.Time
	}
	if err := db.Table("workspace_billing").
		Select("stripe_customer_id, stripe_subscription_id, trial_ends_at, current_period_end").
		Where("workspace_id = ?", workspaceID).Limit(1).Scan(&billing).Error; err != nil {
		return nil, fmt.Errorf("get workspace billing: %w", err)
	}
	if len(billing) > 0 {
		detail.StripeCustomerID = billing[0].StripeCustomerID
		detail.StripeSubscriptionID = billing[0].StripeSubscriptionID
		detail.TrialEndsAt = billing[0].TrialEndsAt
		detail.CurrentPeriodEnd = billing[0].CurrentPeriodEnd
	}
	if err := db.Table("workspace_members AS wm").
		Select("wm.user_id, wm.email, wm.display_name AS full_name, wm.role, wm.status").
		Where("wm.workspace_id = ?", workspaceID).
		Order("wm.email ASC").
		Scan(&detail.Members).Error; err != nil {
		return nil, fmt.Errorf("list workspace members: %w", err)
	}
	return detail, nil
}
