BEGIN;

DROP INDEX upgrade_readiness_snapshot_target_idx;

ALTER TABLE upgrade_readiness
    DROP COLUMN evidence,
    DROP COLUMN findings,
    DROP COLUMN snapshot_collected_at,
    DROP COLUMN snapshot_collection_id,
    DROP COLUMN dataset_version,
    DROP COLUMN current_version;

-- 'warning' rows (which the 000009 schema cannot represent) are
-- downgraded to 'blocked' so the original constraint can be
-- restored without losing the rows.
UPDATE upgrade_readiness SET status = 'blocked' WHERE status = 'warning';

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
        CHECK (status IN ('ready', 'blocked', 'unknown'));

COMMIT;
