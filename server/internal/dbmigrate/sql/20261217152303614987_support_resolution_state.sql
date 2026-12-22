-- Keep each team's current queue and audit trail, including issues that an
-- earlier worker already reopened. A past article is still useful evidence.
INSERT INTO support_coverage_gap_articles (gap_id, document_id, workspace_id)
SELECT g.id, g.result_document_id, g.workspace_id
FROM support_coverage_gaps g
JOIN docs_documents d ON d.id = g.result_document_id AND d.workspace_id = g.workspace_id
WHERE g.status IN ('open', 'rejected') AND g.result_document_id IS NOT NULL
ON CONFLICT (gap_id, document_id) DO NOTHING;

-- Fill missing closure times only from a known decision time. The historical
-- evidence snapshot cannot be reconstructed from today's conversation count.
-- Leave untouched open rows NULL. Duplicate review distinguishes those
-- from a deliberate reopen (false).
UPDATE support_coverage_gaps
SET issue_resolved = (status = 'done'),
    closed_at = CASE WHEN status <> 'open' THEN COALESCE(closed_at, status_changed_at) END,
    closed_evidence_count = CASE WHEN status <> 'open' THEN closed_evidence_count END,
    rejection_reason = CASE WHEN status = 'rejected' THEN rejection_reason END,
    result_document_id = CASE WHEN status = 'done' THEN result_document_id END
WHERE status IN ('open', 'done', 'rejected')
  AND ((status <> 'open' AND issue_resolved IS DISTINCT FROM (status = 'done'))
    OR (status = 'open' AND (issue_resolved IS TRUE OR (issue_resolved IS NULL AND status_changed_by IS NOT NULL)))
    OR (status = 'open' AND (closed_at IS NOT NULL OR closed_evidence_count IS NOT NULL))
    OR (status <> 'open' AND closed_at IS NULL AND status_changed_at IS NOT NULL)
    OR (status <> 'rejected' AND rejection_reason IS NOT NULL)
    OR (status <> 'done' AND result_document_id IS NOT NULL));

-- Recurrence tracking belongs to the most recent resolution only.
UPDATE support_coverage_gaps
SET metadata = CASE WHEN status = 'done' THEN metadata - 'recurrence_reopened'
                    ELSE metadata - ARRAY['recurrence_reopened', 'recurrence_watch',
                                          'post_close_evidence_count', 'last_post_close_evidence_at'] END
WHERE jsonb_typeof(metadata) = 'object'
  AND ((status = 'done' AND metadata ? 'recurrence_reopened')
    OR (status IN ('open', 'rejected') AND metadata ?| ARRAY['recurrence_reopened', 'recurrence_watch',
                                                          'post_close_evidence_count', 'last_post_close_evidence_at']));
