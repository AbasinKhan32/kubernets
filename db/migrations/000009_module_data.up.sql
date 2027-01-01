-- Module 1-5 telemetry tables.
BEGIN;

CREATE TABLE cluster_health_snapshots (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    collected_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL DEFAULT 'unknown'
           CHECK (status IN ('healthy','degraded','unreachable','unknown')),
    summary jsonb NOT NULL DEFAULT '{}'::jsonb,
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id)
        REFERENCES clusters(id, provider_id) ON DELETE CASCADE
);

CREATE TABLE configuration_drift (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    detected_at timestamptz NOT NULL DEFAULT now(),
    resource_kind text NOT NULL,
    resource_namespace text,
    resource_name text NOT NULL,
    severity text NOT NULL CHECK (severity IN ('info','warning','critical')),
    message text NOT NULL,
    remediated_at timestamptz,
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id)
        REFERENCES clusters(id, provider_id) ON DELETE CASCADE
);

CREATE TABLE upgrade_readiness (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    evaluated_at timestamptz NOT NULL DEFAULT now(),
    target_version text NOT NULL,
    status text NOT NULL CHECK (status IN ('ready','blocked','unknown')),
    blockers jsonb NOT NULL DEFAULT '[]'::jsonb,
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id)
        REFERENCES clusters(id, provider_id) ON DELETE CASCADE
);

CREATE TABLE security_findings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    detected_at timestamptz NOT NULL DEFAULT now(),
    category text NOT NULL,
    severity text NOT NULL CHECK (severity IN ('info','low','medium','high','critical')),
    title text NOT NULL,
    details jsonb NOT NULL DEFAULT '{}'::jsonb,
    resolved_at timestamptz,
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id)
        REFERENCES clusters(id, provider_id) ON DELETE CASCADE
);

CREATE TABLE remediation_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    title text NOT NULL,
    description text NOT NULL,
    priority text NOT NULL CHECK (priority IN ('low','medium','high','critical')),
    status text NOT NULL DEFAULT 'open'
           CHECK (status IN ('open','in_progress','resolved','dismissed')),
    source_type text,
    source_id uuid,
    resolved_at timestamptz,
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id)
        REFERENCES clusters(id, provider_id) ON DELETE CASCADE
);

CREATE INDEX cluster_health_snapshots_tenant_idx
    ON cluster_health_snapshots (provider_id, customer_id, cluster_id, collected_at DESC);
CREATE INDEX configuration_drift_tenant_idx
    ON configuration_drift (provider_id, customer_id, cluster_id, detected_at DESC);
CREATE INDEX upgrade_readiness_tenant_idx
    ON upgrade_readiness (provider_id, customer_id, cluster_id, evaluated_at DESC);
CREATE INDEX security_findings_tenant_idx
    ON security_findings (provider_id, customer_id, cluster_id, detected_at DESC);
CREATE INDEX remediation_items_tenant_idx
    ON remediation_items (provider_id, customer_id, cluster_id, status, created_at DESC);

ALTER TABLE cluster_health_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE cluster_health_snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY cluster_health_snapshots_tenant ON cluster_health_snapshots
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));

ALTER TABLE configuration_drift ENABLE ROW LEVEL SECURITY;
ALTER TABLE configuration_drift FORCE ROW LEVEL SECURITY;
CREATE POLICY configuration_drift_tenant ON configuration_drift
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));

ALTER TABLE upgrade_readiness ENABLE ROW LEVEL SECURITY;
ALTER TABLE upgrade_readiness FORCE ROW LEVEL SECURITY;
CREATE POLICY upgrade_readiness_tenant ON upgrade_readiness
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));

ALTER TABLE security_findings ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_findings FORCE ROW LEVEL SECURITY;
CREATE POLICY security_findings_tenant ON security_findings
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));

ALTER TABLE remediation_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE remediation_items FORCE ROW LEVEL SECURITY;
CREATE POLICY remediation_items_tenant ON remediation_items
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));

GRANT SELECT, INSERT, UPDATE, DELETE ON
    cluster_health_snapshots, configuration_drift, upgrade_readiness,
    security_findings, remediation_items TO kubeservice_app;
GRANT SELECT ON
    cluster_health_snapshots, configuration_drift, upgrade_readiness,
    security_findings, remediation_items TO kubeservice_viewer;

COMMIT;
