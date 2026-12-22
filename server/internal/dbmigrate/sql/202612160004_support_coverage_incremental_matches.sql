-- Completed rows are the comparison baseline for the next scheduled pass.
-- Store digests only. Empty keys come from a worker predating this index
-- and are never trusted to skip a comparison.
ALTER TABLE support_coverage_rebuild_items
    ADD COLUMN IF NOT EXISTS baseline boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS input_hash text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS need_hash text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS scope_hash text NOT NULL DEFAULT '';

-- New observations may arrive while another worker is comparing a page.
ALTER TABLE support_coverage_rebuild_jobs
    ADD COLUMN IF NOT EXISTS refresh_requested boolean NOT NULL DEFAULT false;
