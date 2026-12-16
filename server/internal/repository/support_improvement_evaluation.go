package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"gorm.io/gorm"
)

// The cache stores redacted structured assessments and token counters, never
// the request payload. A matching fingerprint must be recomputed from readable
// sources before any result is returned to the reviewer.
type ImprovementEvaluation struct {
	Fingerprint string
	Result      json.RawMessage
}

const evaluationTable = "support_improvement_evaluations"

func (r *SupportCoverageRepository) ReadEvaluations(ctx context.Context, a authorization.Actor, policy string, keys []string) ([]ImprovementEvaluation, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	var results []ImprovementEvaluation
	err := r.db.WithContext(ctx).Table(evaluationTable).Select("fingerprint,result").
		Where("workspace_id=? AND user_id=? AND policy_version=? AND fingerprint IN ? AND result IS NOT NULL AND expires_at>?", a.WorkspaceID, a.UserID, policy, keys, time.Now().UTC()).
		Order("fingerprint").Find(&results).Error
	return results, err
}

func (r *SupportCoverageRepository) ClaimEvaluation(ctx context.Context, a authorization.Actor, policy, key string) (string, error) {
	if a.UserID == "" || a.WorkspaceID == "" || policy == "" || len(key) != 64 {
		return "", errors.New("invalid evaluation identity")
	}
	now := time.Now().UTC()
	lease := uuid.NewString()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM support_improvement_evaluations WHERE workspace_id=? AND user_id=? AND expires_at<=?", a.WorkspaceID, a.UserID, now).Error; err != nil {
			return err
		}
		claim := tx.Exec(`INSERT INTO support_improvement_evaluations
            (workspace_id,user_id,policy_version,fingerprint,lease_id,lease_until,created_at,expires_at)
            VALUES (?,?,?,?,?,?,?,?)
            ON CONFLICT (workspace_id,user_id,policy_version,fingerprint) DO UPDATE SET
                lease_id=excluded.lease_id,lease_until=excluded.lease_until,expires_at=excluded.expires_at
            WHERE support_improvement_evaluations.result IS NULL AND support_improvement_evaluations.lease_until<=?`,
			a.WorkspaceID, a.UserID, policy, key, lease, now.Add(4*time.Minute), now, now.Add(48*time.Hour), now)
		if claim.RowsAffected == 0 {
			lease = ""
		}
		return claim.Error
	})
	return lease, err
}

func (r *SupportCoverageRepository) SaveEvaluation(ctx context.Context, a authorization.Actor, policy, key, lease string, result json.RawMessage, failure string) error {
	now := time.Now().UTC()
	change := map[string]any{"result": result, "lease_id": nil, "lease_until": nil}
	if failure == "budget" {
		// A reviewer can retry immediately with a larger ceiling. This check
		// made no decision, so it must not suppress the job on the next read.
		change["expires_at"] = now
	} else if failure != "" && failure != "schema" && failure != "input_limit" && failure != "missing_source" {
		// Keep deterministic contract failures visible for the snapshot's
		// full lifetime. Never let a held record become eligible mid-replay
		// solely because a short transport retry interval elapsed.
		change["expires_at"] = now.Add(15 * time.Minute)
	}
	saved := r.db.WithContext(ctx).Table(evaluationTable).
		Where("workspace_id=? AND user_id=? AND fingerprint=? AND policy_version=? AND lease_id=? AND lease_until>?", a.WorkspaceID, a.UserID, key, policy, lease, now).
		Updates(change)
	if saved.Error != nil {
		return saved.Error
	}
	if saved.RowsAffected != 1 {
		return errors.New("evaluation lease expired")
	}
	return nil
}
