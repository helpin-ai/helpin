package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	appcrypto "github.com/helpin-ai/helpin/server/internal/crypto"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/temporalapp"
	"go.temporal.io/sdk/activity"
)

// DocsImportActivities exposes durable docs-import operations to Temporal.
type DocsImportActivities struct {
	importService *DocsImportService
}

// NewDocsImportActivities creates the Temporal docs-import activity adapter.
func NewDocsImportActivities(importService *DocsImportService) *DocsImportActivities {
	if importService == nil {
		return nil
	}
	return &DocsImportActivities{importService: importService}
}

// ExecuteHelpScoutImportActivity resumes and executes a stored HelpScout import.
func (a *DocsImportActivities) ExecuteHelpScoutImportActivity(ctx context.Context, input temporalapp.DocsImportWorkflowInput) error {
	if a == nil || a.importService == nil {
		return fmt.Errorf("docs import activity service is not configured")
	}
	return a.importService.executeStoredHelpScoutImport(ctx, strings.TrimSpace(input.ImportID))
}

func (s *DocsImportService) executeStoredHelpScoutImport(ctx context.Context, importID string) error {
	if importID == "" {
		return fmt.Errorf("import_id is required")
	}
	job, err := s.importRepo.GetByID(ctx, importID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("docs import job not found")
	}
	if job.Status == model.DocsImportStatusDone || job.Status == model.DocsImportStatusFailed || job.Status == model.DocsImportStatusInterrupted {
		return nil
	}
	if len(s.encryptionKey) != 32 {
		s.failJob(ctx, job.ID, "Docs import encryption key is not configured")
		return nil
	}
	if job.PayloadEncrypted == nil || strings.TrimSpace(*job.PayloadEncrypted) == "" {
		s.failJob(ctx, job.ID, "Docs import payload is missing")
		return nil
	}
	raw, err := appcrypto.DecryptString(*job.PayloadEncrypted, s.encryptionKey)
	if err != nil {
		s.failJob(ctx, job.ID, "Docs import payload could not be decrypted")
		return nil
	}
	var req model.DocsImportStartRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		s.failJob(ctx, job.ID, "Docs import payload is invalid")
		return nil
	}
	if req.TargetSpaceID == nil || strings.TrimSpace(*req.TargetSpaceID) == "" {
		s.failJob(ctx, job.ID, "Docs import target space is missing")
		return nil
	}
	// Importers upsert redirect rows directly. Invalidate once at the end,
	// including partial imports and jobs that didn't publish an article.
	if s.helpcenterSvc != nil {
		defer s.helpcenterSvc.InvalidateHelpcenterCacheForWorkspace(context.WithoutCancel(ctx), job.WorkspaceID)
	}
	heartbeat := func(processed int) { activity.RecordHeartbeat(ctx, processed) }
	if isPublicImportSource(job.Source) {
		if err := s.runPublicImport(ctx, job, req, *req.TargetSpaceID, heartbeat); err != nil {
			return err
		}
		// An import without a token stores no secret, so its payload is kept
		// for retries.
		if req.APIKey != "" {
			s.clearFinishedPayload(ctx, job.ID)
		}
		return nil
	}
	if job.Source == docsImportSourceIntercom {
		if err := s.runIntercomImport(ctx, job.ID, req, *req.TargetSpaceID, job.WorkspaceID, job.StartedBy, heartbeat); err != nil {
			return err
		}
		s.clearFinishedPayload(ctx, job.ID)
		return nil
	}
	return s.runImport(ctx, job.ID, req.APIKey, req, *req.TargetSpaceID, job.WorkspaceID, job.StartedBy, heartbeat)
}

// clearFinishedPayload deletes the access token of an import that finished;
// a token that can read the whole help desk is kept only while it is needed.
func (s *DocsImportService) clearFinishedPayload(ctx context.Context, jobID string) {
	job, err := s.importRepo.GetByID(ctx, jobID)
	if err != nil || job == nil {
		return
	}
	if job.Status != model.DocsImportStatusDone && job.Status != model.DocsImportStatusFailed && job.Status != model.DocsImportStatusInterrupted {
		return
	}
	if err := s.importRepo.ClearPayload(context.WithoutCancel(ctx), jobID); err != nil {
		s.logger.Error("clear docs import payload", "job_id", jobID, "error", err)
	}
}
