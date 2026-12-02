//go:build ee

package service

import (
	"context"
	"log/slog"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
)

// Billing email sync outcomes for one Stripe customer.
const (
	BillingEmailSyncUpdated = "updated"
	BillingEmailSyncSkipped = "skipped"
	BillingEmailSyncFailed  = "failed"
)

// BillingEmailSyncResult reports what happened to one Stripe customer.
type BillingEmailSyncResult struct {
	CustomerID string `json:"customer_id"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
}

// SyncUserBillingEmail reconciles each currently owned customer from its unresolved
// sign-in addresses. A separately managed billing address is preserved.
func (s *BillingService) SyncUserBillingEmail(ctx context.Context, repo *eerepository.BillingRepository, userID, newEmail string, sources func(string) []string) ([]BillingEmailSyncResult, error) {
	customerIDs, err := repo.StripeCustomerIDsOwnedBy(ctx, userID)
	if err != nil {
		return nil, err
	}
	results := make([]BillingEmailSyncResult, 0, len(customerIDs))
	for _, customerID := range customerIDs {
		result := BillingEmailSyncResult{CustomerID: customerID}
		oldEmails := sources(customerID)
		switch {
		case len(oldEmails) == 0:
			result.Status, result.Detail = BillingEmailSyncSkipped, "already reconciled"
		case s.gateway == nil:
			result.Status, result.Detail = BillingEmailSyncFailed, "stripe is not configured"
		default:
			updated, err := s.gateway.SyncCustomerEmail(ctx, customerID, oldEmails, newEmail)
			switch {
			case err != nil:
				result.Status, result.Detail = BillingEmailSyncFailed, err.Error()
			case updated:
				result.Status = BillingEmailSyncUpdated
			default:
				result.Status, result.Detail = BillingEmailSyncSkipped, "customer email no longer matches the old address"
			}
		}
		if result.Status == BillingEmailSyncFailed {
			slog.ErrorContext(ctx, "stripe customer email sync failed", "user_id", userID, "customer_id", customerID, "error", result.Detail)
		}
		results = append(results, result)
	}
	return results, nil
}
