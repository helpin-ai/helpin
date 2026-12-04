//go:build ee

package service

import (
	"context"
	"log/slog"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// AdminBillingService gives the admin console a read-only view of billing,
// using the same billing code the customer's own pages use.
type AdminBillingService struct {
	billing *BillingService
	repo    *eerepository.BillingRepository
}

// NewAdminBillingService creates an AdminBillingService.
func NewAdminBillingService(billing *BillingService, repo *eerepository.BillingRepository) *AdminBillingService {
	return &AdminBillingService{billing: billing, repo: repo}
}

// AdminWorkspaceBilling is a workspace's billing record; Billing is nil when
// the workspace has none.
type AdminWorkspaceBilling struct {
	WorkspaceID string                  `json:"workspace_id"`
	Billing     *model.WorkspaceBilling `json:"billing"`
}

// AdminOrgWorkspacePlan is one workspace's plan inside an organization.
type AdminOrgWorkspacePlan struct {
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
	WorkspaceSlug string `json:"workspace_slug"`
	Plan          string `json:"plan"`
	Status        string `json:"status"`
}

// AdminOrganizationBilling is an organization's billing as operators see it.
// Cards and invoices come from Stripe; StripeError says when Stripe failed.
type AdminOrganizationBilling struct {
	OrganizationID string                       `json:"organization_id"`
	Billing        *model.OrganizationBilling   `json:"billing"`
	PaymentMethods []model.PaymentMethodSummary `json:"payment_methods"`
	Invoices       []StripeInvoice              `json:"invoices"`
	StripeError    string                       `json:"stripe_error,omitempty"`
	Workspaces     []AdminOrgWorkspacePlan      `json:"workspaces"`
}

// WorkspaceBilling returns a workspace's billing record.
func (s *AdminBillingService) WorkspaceBilling(ctx context.Context, workspaceID string) (*AdminWorkspaceBilling, error) {
	billing, err := s.repo.GetByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return &AdminWorkspaceBilling{WorkspaceID: workspaceID, Billing: billing}, nil
}

// WorkspaceUsage returns AI usage exactly as the customer's usage page does.
func (s *AdminBillingService) WorkspaceUsage(ctx context.Context, workspaceID, period, mode, start, end string) (*WorkspaceUsage, error) {
	return s.billing.GetWorkspaceUsage(ctx, workspaceID, period, mode, start, end)
}

// OrganizationBilling returns an organization's billing, saved cards,
// invoices and each workspace's plan. A Stripe failure still returns the
// database facts.
func (s *AdminBillingService) OrganizationBilling(ctx context.Context, orgID string) (*AdminOrganizationBilling, error) {
	billing, err := s.repo.GetOrganizationBilling(ctx, orgID)
	if err != nil {
		return nil, err
	}
	methods, err := s.billing.ListPaymentMethods(ctx, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListWorkspaceBillingsForOrg(ctx, orgID)
	if err != nil {
		return nil, err
	}
	result := &AdminOrganizationBilling{
		OrganizationID: orgID, Billing: billing, PaymentMethods: methods,
		Invoices: []StripeInvoice{}, Workspaces: make([]AdminOrgWorkspacePlan, 0, len(rows)),
	}
	if result.PaymentMethods == nil {
		result.PaymentMethods = []model.PaymentMethodSummary{}
	}
	for _, row := range rows {
		result.Workspaces = append(result.Workspaces, AdminOrgWorkspacePlan{
			WorkspaceID: row.WorkspaceID, WorkspaceName: row.WorkspaceName, WorkspaceSlug: row.WorkspaceSlug,
			Plan: row.Billing.Plan, Status: row.Billing.Status,
		})
	}
	invoices, err := s.billing.ListInvoices(ctx, orgID)
	if err != nil {
		slog.ErrorContext(ctx, "admin billing: list invoices failed", "organization_id", orgID, "error", err)
		result.StripeError = "Stripe didn't answer; invoices are unavailable right now."
	} else if invoices != nil {
		result.Invoices = invoices
	}
	return result, nil
}
