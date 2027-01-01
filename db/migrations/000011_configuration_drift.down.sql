BEGIN;

DROP TABLE configuration_baselines;
DROP INDEX configuration_drift_cluster_finding_key_idx;
DROP INDEX cluster_health_snapshots_latest_idx;
ALTER TABLE cluster_health_snapshots DROP COLUMN ingest_sequence;
ALTER TABLE configuration_drift
    DROP COLUMN reopen_count,
    DROP COLUMN last_seen_at,
    DROP COLUMN status,
    DROP COLUMN observed,
    DROP COLUMN expected,
    DROP COLUMN baseline_revision,
    DROP COLUMN finding_key;

COMMIT;
