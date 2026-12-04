//go:build ee

package service

import (
	"context"
	"time"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
)

// AdminDirectoryService serves the admin console's read-only organization,
// workspace and audit listings.
type AdminDirectoryService struct {
	repo *eerepository.AdminRepository
}

// NewAdminDirectoryService creates an AdminDirectoryService.
func NewAdminDirectoryService(repo *eerepository.AdminRepository) *AdminDirectoryService {
	return &AdminDirectoryService{repo: repo}
}

// ListOrganizations lists organizations newest first.
func (s *AdminDirectoryService) ListOrganizations(ctx context.Context, query, cursor string, limit int) (*AdminPage[eerepository.AdminOrganizationRow], error) {
	after, err := eerepository.DecodeAdminCursor(cursor)
	if err != nil {
		return nil, err
	}
	limit = adminPageLimit(limit)
	rows, err := s.repo.ListOrganizations(ctx, query, after, limit+1)
	if err != nil {
		return nil, err
	}
	return adminPage(rows, limit, func(r eerepository.AdminOrganizationRow) (time.Time, string) { return r.CreatedAt, r.ID }), nil
}

// GetOrganization returns one organization.
func (s *AdminDirectoryService) GetOrganization(ctx context.Context, orgID string) (*eerepository.AdminOrganizationDetail, error) {
	return s.repo.GetOrganizationDetail(ctx, orgID)
}

// ListWorkspaces lists workspaces newest first.
func (s *AdminDirectoryService) ListWorkspaces(ctx context.Context, query, cursor string, limit int) (*AdminPage[eerepository.AdminWorkspaceRow], error) {
	after, err := eerepository.DecodeAdminCursor(cursor)
	if err != nil {
		return nil, err
	}
	limit = adminPageLimit(limit)
	rows, err := s.repo.ListWorkspaces(ctx, query, after, limit+1)
	if err != nil {
		return nil, err
	}
	return adminPage(rows, limit, func(r eerepository.AdminWorkspaceRow) (time.Time, string) { return r.CreatedAt, r.ID }), nil
}

// GetWorkspace returns one workspace.
func (s *AdminDirectoryService) GetWorkspace(ctx context.Context, workspaceID string) (*eerepository.AdminWorkspaceDetail, error) {
	return s.repo.GetWorkspaceDetail(ctx, workspaceID)
}

// ListAuditEvents lists admin audit events newest first.
func (s *AdminDirectoryService) ListAuditEvents(ctx context.Context, filter eerepository.AdminAuditFilter, cursor string, limit int) (*AdminPage[eerepository.AdminAuditEvent], error) {
	after, err := eerepository.DecodeAdminCursor(cursor)
	if err != nil {
		return nil, err
	}
	limit = adminPageLimit(limit)
	rows, err := s.repo.ListAuditEvents(ctx, filter, after, limit+1)
	if err != nil {
		return nil, err
	}
	return adminPage(rows, limit, func(r eerepository.AdminAuditEvent) (time.Time, string) { return r.CreatedAt, r.ID }), nil
}

// RecordInboundRecovery audits an inbound email recovery before it runs, so
// every attempt is on record even if the recovery itself then fails.
func (s *AdminDirectoryService) RecordInboundRecovery(ctx context.Context, actor AdminActor, inboundID, conversationID, reason string) error {
	return s.RecordAction(ctx, actor, AdminActionInboundRecover, "inbound_email", inboundID, reason, map[string]any{"conversation_id": conversationID})
}

// RecordAction audits an admin write whose effect lives outside the admin
// tables. Callers record it before acting, so a failed write still leaves
// the attempt on record and an audit failure stops the write.
func (s *AdminDirectoryService) RecordAction(ctx context.Context, actor AdminActor, action, targetType, targetID, reason string, changes map[string]any) error {
	reason, err := adminReason(reason)
	if err != nil {
		return err
	}
	audit := actor.audit(action, targetType, targetID, reason)
	audit.Changes = changes
	return s.repo.RecordAudit(ctx, audit)
}
