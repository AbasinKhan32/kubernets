BEGIN;

-- Phase 6 (Module 3: upgrade readiness). The upgrade_readiness
-- table from 000009 gains the evaluated current version, the
-- full findings/evidence, and the snapshot + compatibility
-- dataset provenance of each assessment. Status gains 'warning'
-- alongside the existing ready/blocked/unknown. RLS enablement
-- and grants from 000009 already cover the new columns.

DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT conname
          FROM pg_constraint
         WHERE conrelid = 'upgrade_readiness'::regclass
           AND contype = 'c'
           AND pg_get_constraintdef(oid) LIKE '%status%'
    LOOP
        EXECUTE format('ALTER TABLE upgrade_readiness DROP CONSTRAINT %I', r.conname);
    END LOOP;
END $$;

ALTER TABLE upgrade_readiness
    ADD CONSTRAINT upgrade_readiness_status_check
        CHECK (status IN ('ready', 'warning', 'blocked', 'unknown')),
    ADD COLUMN current_version text NOT NULL DEFAULT '',
    ADD COLUMN dataset_version text NOT NULL DEFAULT '',
    ADD COLUMN snapshot_collection_id uuid,
    ADD COLUMN snapshot_collected_at timestamptz,
    ADD COLUMN findings jsonb NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(findings) = 'array'),
    ADD COLUMN evidence jsonb NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(evidence) = 'object');

-- One assessment per snapshot/candidate/dataset: re-evaluation
-- of the same collected snapshot is idempotent.
CREATE UNIQUE INDEX upgrade_readiness_snapshot_target_idx
    ON upgrade_readiness (cluster_id, snapshot_collection_id, target_version, dataset_version)
    WHERE snapshot_collection_id IS NOT NULL;

COMMIT;
