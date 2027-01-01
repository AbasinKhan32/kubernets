BEGIN;

CREATE TABLE configuration_baselines (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    desired jsonb NOT NULL CHECK (jsonb_typeof(desired) = 'object'),
    created_by_user_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cluster_id, revision),
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id, customer_id)
        REFERENCES clusters(id, provider_id, customer_id) ON DELETE CASCADE,
    FOREIGN KEY (created_by_user_id, provider_id)
        REFERENCES users(id, provider_id) ON DELETE RESTRICT
);

ALTER TABLE cluster_health_snapshots
    ADD COLUMN ingest_sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE;
CREATE INDEX cluster_health_snapshots_latest_idx
    ON cluster_health_snapshots (cluster_id, collected_at DESC, ingest_sequence DESC);

ALTER TABLE configuration_drift
    ADD COLUMN finding_key text,
    ADD COLUMN baseline_revision bigint NOT NULL DEFAULT 0 CHECK (baseline_revision >= 0),
    ADD COLUMN expected jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN observed jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN status text NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'resolved')),
    ADD COLUMN last_seen_at timestamptz;

UPDATE configuration_drift
   SET finding_key = 'legacy/' || id::text,
       status = CASE WHEN remediated_at IS NULL THEN 'open' ELSE 'resolved' END,
       last_seen_at = detected_at;

ALTER TABLE configuration_drift
    ALTER COLUMN finding_key SET NOT NULL,
    ALTER COLUMN finding_key SET DEFAULT ('legacy/' || gen_random_uuid()::text),
    ALTER COLUMN last_seen_at SET DEFAULT now(),
    ALTER COLUMN last_seen_at SET NOT NULL,
    ADD COLUMN reopen_count integer NOT NULL DEFAULT 0 CHECK (reopen_count >= 0);

CREATE UNIQUE INDEX configuration_drift_cluster_finding_key_idx
    ON configuration_drift (cluster_id, finding_key);

ALTER TABLE configuration_baselines ENABLE ROW LEVEL SECURITY;
ALTER TABLE configuration_baselines FORCE ROW LEVEL SECURITY;
CREATE POLICY configuration_baselines_tenant ON configuration_baselines
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));

GRANT SELECT, INSERT ON configuration_baselines TO kubeservice_app;
GRANT SELECT ON configuration_baselines TO kubeservice_viewer;

COMMIT;
