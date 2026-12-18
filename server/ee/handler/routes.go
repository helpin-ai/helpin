//go:build ee

package handler

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	eeservice "github.com/helpin-ai/helpin/server/ee/service"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/router"
)

type Routes struct {
	billing *BillingHandler
	pricing *AIUsageHandler
	authz   *authorization.AuthzService
	admin   *AdminRoutes
}

// AdminRoutes bundles the admin console's gate and handlers.
type AdminRoutes struct {
	Gate             *AdminGate
	Sessions         *AdminSessionHandler
	Console          *AdminConsoleHandler
	Ops              *AdminOpsHandler
	ImpersonationApp *ImpersonationAppHandler
}

func NewRoutes(billing *BillingHandler, pricing *AIUsageHandler, authz *authorization.AuthzService) *Routes {
	return &Routes{billing: billing, pricing: pricing, authz: authz}
}

// SetAdmin enables the admin console. Without it /api/admin keeps the legacy
// platform-admin gate.
func (h *Routes) SetAdmin(admin *AdminRoutes) { h.admin = admin }

// RegisterAdmin mounts the admin console API under /api/admin: sign-in on the
// admin host, then everything else behind the admin session. Every route
// names the permission it needs; risky writes also need a fresh TOTP code.
func (h *Routes) RegisterAdmin(r chi.Router, shared router.AdminSharedRoutes) bool {
	if h.admin == nil {
		return false
	}
	gate, sessions, console, ops := h.admin.Gate, h.admin.Sessions, h.admin.Console, h.admin.Ops
	perm := RequireAdminPerm
	r.Group(func(r chi.Router) {
		r.Use(gate.RequireAdminHost)
		r.Post("/auth/signin", sessions.SignIn)
		r.Post("/auth/refresh", sessions.Refresh)
		r.Post("/auth/signout", sessions.SignOut)
		r.Group(func(r chi.Router) {
			r.Use(gate.RequireAdminSession)
			r.Get("/me", sessions.Me)
			r.With(perm(PermAdminPlayground)).Route("/playground", shared.Playground)
			r.Post("/auth/step-up", sessions.StepUp)

			r.With(perm(PermAdminUsersRead)).Get("/users", console.ListUsers)
			r.With(perm(PermAdminUsersRead)).Get("/users/{id}", console.GetUser)
			r.With(perm(PermAdminUsersWrite), RequireRecentAuth).Patch("/users/{id}/email", console.ChangeEmail)
			r.With(perm(PermAdminUsersWrite)).Post("/users/{id}/billing-email-sync", console.RetryBillingEmailSync)
			r.With(perm(PermAdminUsersWrite), RequireRecentAuth).Post("/users/{id}/sessions/revoke", console.RevokeSessions)
			r.With(perm(PermAdminUsersPasswordReset)).Post("/users/{id}/password-reset", console.SendPasswordReset)
			r.With(perm(PermAdminUsersWrite), RequireRecentAuth).Post("/users/{id}/2fa/reset", console.ResetTwoFactor)
			r.With(perm(PermAdminUsersWrite), RequireRecentAuth).Post("/users/{id}/passkeys/remove", console.RemovePasskeys)
			r.With(perm(PermAdminUsersSuspend), RequireRecentAuth).Post("/users/{id}/suspend", console.Suspend)
			r.With(perm(PermAdminUsersSuspend), RequireRecentAuth).Post("/users/{id}/unsuspend", console.Unsuspend)
			r.With(perm(PermAdminImpersonate), RequireRecentAuth).Post("/users/{id}/impersonation", ops.StartImpersonation)

			r.With(perm(PermAdminAuditRead)).Get("/impersonations", ops.ListImpersonations)
			r.With(perm(PermAdminImpersonate)).Post("/impersonations/{id}/end", ops.EndImpersonation)

			r.With(perm(PermAdminOrgsRead)).Get("/organizations", console.ListOrganizations)
			r.With(perm(PermAdminOrgsRead)).Get("/organizations/{id}", console.GetOrganization)
			r.With(perm(PermAdminBillingRead)).Get("/organizations/{id}/billing", ops.OrganizationBilling)
			r.With(perm(PermAdminOrgsRead)).Get("/workspaces", console.ListWorkspaces)
			r.With(perm(PermAdminOrgsRead)).Get("/workspaces/{id}", console.GetWorkspace)
			r.With(perm(PermAdminBillingRead)).Get("/workspaces/{id}/billing", ops.WorkspaceBilling)
			r.With(perm(PermAdminBillingRead)).Get("/workspaces/{id}/usage", ops.WorkspaceUsage)
			r.With(perm(PermAdminAuditRead)).Get("/audit-events", console.ListAuditEvents)

			r.With(perm(PermAdminDemosRead)).Get("/demos", ops.ListDemos)
			r.With(perm(PermAdminDemosRead)).Get("/demos/{id}", ops.GetDemo)
			r.With(perm(PermAdminDemosWrite)).Post("/demos/{id}/refresh", ops.RefreshDemo)

			r.Group(func(r chi.Router) {
				r.Use(perm(PermAdminEmailOpsRead))
				shared.EmailOpsRead(r)
			})
			r.With(perm(PermAdminEmailOpsWrite)).Post("/inbound-emails/{id}/recover", ops.RecoverInbound(shared.RecoverInbound))
			r.With(perm(PermAdminEmailOpsWrite), RequireRecentAuth).Post("/webhook-events/{id}/reactivate", ops.ReactivateBounce(shared.ReactivateBounce))
			r.With(perm(PermAdminEmailOpsWrite), RequireRecentAuth).Post("/email-pauses/{id}/restore", ops.auditedEmailAction(shared.RestoreEmailSending, eeservice.AdminActionEmailRestore))
		})
	})
	return true
}

func (h *Routes) RequireActiveWorkspace(next http.Handler) http.Handler {
	return h.billing.RequireUnlockedWorkspace(next)
}
func (h *Routes) RegisterPublic(r chi.Router) {
	r.Get("/ai-pricing", h.pricing.Pricing)
	r.Post("/webhooks/stripe", h.billing.StripeWebhook)
	// The main app's "view as user" tab. These check impersonation tokens
	// themselves; the normal auth middleware only lets such tokens read.
	if h.admin != nil && h.admin.ImpersonationApp != nil {
		app := h.admin.ImpersonationApp
		r.Post("/auth/impersonation/exchange", app.Exchange)
		r.Post("/auth/impersonation/refresh", app.Refresh)
		r.Post("/auth/impersonation/end", app.End)
	}
}

func (h *Routes) RegisterAuthenticated(r chi.Router) {

	r.With(h.billing.RequireOrgBillingOwner).Get("/organizations/{id}/billing", h.billing.GetOrganizationBilling)
	r.With(h.billing.RequireOrgBillingOwner).Get("/organizations/{id}/billing/cards", h.billing.ListCards)
	r.With(h.billing.RequireOrgBillingOwner).Put("/organizations/{id}/billing/cards/{cardId}", h.billing.UpdateCard)
	r.With(h.billing.RequireOrgBillingOwner).Delete("/organizations/{id}/billing/cards/{cardId}", h.billing.DeleteCard)
	r.With(h.billing.RequireOrgBillingOwner).Get("/organizations/{id}/billing/invoices", h.billing.ListInvoices)

}
func (h *Routes) RegisterWorkspace(r chi.Router) {

	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsRead)).Get("/billing", h.billing.Get)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/checkout", h.billing.Checkout)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/confirm-checkout", h.billing.ConfirmCheckout)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/preview-plan-change", h.billing.PreviewPlanChange)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/change-plan", h.billing.ChangePlan)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/resume-subscription", h.billing.ResumeSubscription)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/portal", h.billing.Portal)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Put("/billing/extra-usage", h.billing.SetOnDemand)
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsManage), h.billing.RequireWorkspaceBillingOwner).Post("/billing/test-scenario", h.billing.ApplyTestScenario)
	// Usage is read-only and visible to any settings reader (matches the
	// billing summary). Payment-method changes remain billing-owner-only.
	r.With(authorization.RequirePermission(h.authz, authorization.PermSettingsRead)).Get("/billing/usage", h.billing.GetUsage)
	r.With(h.billing.RequireWorkspaceBillingOwner).Put("/billing/payment-method", h.billing.LinkPaymentMethod)

}
