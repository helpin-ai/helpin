//go:build ee

package service

import "github.com/helpin-ai/helpin/server/internal/model"

// AdminPermission names one thing an operator may do in the admin console.
type AdminPermission string

// Admin permissions. Every admin route names the one it needs.
const (
	PermAdminPlayground         AdminPermission = "admin.playground.use"
	PermAdminUsersRead          AdminPermission = "admin.users.read"
	PermAdminUsersWrite         AdminPermission = "admin.users.write" // email, sessions, 2FA reset
	PermAdminUsersPasswordReset AdminPermission = "admin.users.password_reset"
	PermAdminUsersSuspend       AdminPermission = "admin.users.suspend"
	PermAdminImpersonate        AdminPermission = "admin.impersonate"
	PermAdminOrgsRead           AdminPermission = "admin.orgs.read" // organizations + workspaces
	PermAdminAuditRead          AdminPermission = "admin.audit.read"
	PermAdminEmailOpsRead       AdminPermission = "admin.email_ops.read"
	PermAdminEmailOpsWrite      AdminPermission = "admin.email_ops.write" // recover inbound email or reactivate a verified hard bounce
	PermAdminBillingRead        AdminPermission = "admin.billing.read"    // billing + AI usage
	PermAdminDemosRead          AdminPermission = "admin.demos.read"
	PermAdminDemosWrite         AdminPermission = "admin.demos.write"
)

// adminRolePermissions maps each platform role to its permissions. A role not
// listed here (including an empty one) gets none.
var adminRolePermissions = map[string][]AdminPermission{
	model.PlatformRoleOperator: {
		PermAdminPlayground, PermAdminUsersRead, PermAdminUsersWrite, PermAdminUsersPasswordReset, PermAdminUsersSuspend,
		PermAdminImpersonate, PermAdminOrgsRead, PermAdminAuditRead, PermAdminEmailOpsRead,
		PermAdminEmailOpsWrite, PermAdminBillingRead, PermAdminDemosRead, PermAdminDemosWrite,
	},
	model.PlatformRoleSupport: {
		PermAdminPlayground, PermAdminUsersRead, PermAdminUsersPasswordReset, PermAdminImpersonate, PermAdminOrgsRead,
		PermAdminAuditRead, PermAdminEmailOpsRead, PermAdminBillingRead, PermAdminDemosRead,
	},
}

// PlatformRole returns the user's console role, or "" when none is set.
func PlatformRole(user *model.User) string {
	if user == nil || user.PlatformRole == nil {
		return ""
	}
	return *user.PlatformRole
}

// RolePermissions returns a copy of the role's permissions.
func RolePermissions(role string) []AdminPermission {
	return append([]AdminPermission{}, adminRolePermissions[role]...)
}

// RoleHasPermission reports whether the role grants perm.
func RoleHasPermission(role string, perm AdminPermission) bool {
	for _, granted := range adminRolePermissions[role] {
		if granted == perm {
			return true
		}
	}
	return false
}
