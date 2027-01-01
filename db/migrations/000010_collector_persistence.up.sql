BEGIN;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kubeservice_collector_auth') THEN
        CREATE ROLE kubeservice_collector_auth NOLOGIN NOBYPASSRLS;
    END IF;
END $$;

ALTER TABLE clusters
    ADD CONSTRAINT clusters_id_provider_customer_unique
    UNIQUE (id, provider_id, customer_id);

ALTER TABLE cluster_health_snapshots
    ADD COLUMN collection_id uuid NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN schema_version integer NOT NULL DEFAULT 1 CHECK (schema_version > 0),
    ADD COLUMN collector_version text NOT NULL DEFAULT 'legacy'
        CHECK (length(collector_version) BETWEEN 1 AND 64),
    ADD CONSTRAINT cluster_health_snapshots_collection_unique
        UNIQUE (cluster_id, collection_id);

CREATE TABLE collector_credentials (
    id uuid PRIMARY KEY,
    provider_id uuid NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    customer_id uuid NOT NULL,
    cluster_id uuid NOT NULL,
    created_by_user_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    FOREIGN KEY (customer_id, provider_id)
        REFERENCES customers(id, provider_id) ON DELETE RESTRICT,
    FOREIGN KEY (cluster_id, provider_id, customer_id)
        REFERENCES clusters(id, provider_id, customer_id) ON DELETE CASCADE,
    FOREIGN KEY (created_by_user_id, provider_id)
        REFERENCES users(id, provider_id) ON DELETE RESTRICT,
    CHECK (expires_at > created_at),
    CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

CREATE INDEX collector_credentials_cluster_idx
    ON collector_credentials (provider_id, customer_id, cluster_id, created_at DESC);
CREATE INDEX collector_credentials_expiry_idx
    ON collector_credentials (expires_at) WHERE revoked_at IS NULL;

CREATE TABLE collector_credential_secrets (
    credential_id uuid PRIMARY KEY
        REFERENCES collector_credentials(id) ON DELETE CASCADE,
    secret_hash bytea NOT NULL CHECK (octet_length(secret_hash) = 32)
);

ALTER TABLE collector_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE collector_credentials FORCE ROW LEVEL SECURITY;
CREATE POLICY collector_credentials_tenant ON collector_credentials
    USING (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()))
    WITH CHECK (provider_id = app_current_provider()
           AND (app_current_customer() IS NULL OR customer_id = app_current_customer()));
CREATE POLICY collector_credentials_auth_lookup ON collector_credentials
    TO kubeservice_collector_auth
    USING (true)
    WITH CHECK (true);

ALTER TABLE collector_credential_secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE collector_credential_secrets FORCE ROW LEVEL SECURITY;
CREATE POLICY collector_credential_secrets_insert ON collector_credential_secrets
    FOR INSERT TO kubeservice_app
    WITH CHECK (EXISTS (
        SELECT 1
        FROM collector_credentials c
        WHERE c.id = credential_id
    ));
CREATE POLICY collector_credential_secrets_auth_lookup ON collector_credential_secrets
    TO kubeservice_collector_auth
    USING (true)
    WITH CHECK (true);

CREATE POLICY clusters_collector_auth_lookup ON clusters
    FOR SELECT TO kubeservice_collector_auth
    USING (true);

GRANT USAGE ON SCHEMA public TO kubeservice_app, kubeservice_collector_auth;
GRANT SELECT, INSERT ON collector_credentials TO kubeservice_app;
GRANT UPDATE (revoked_at) ON collector_credentials TO kubeservice_app;
GRANT INSERT ON collector_credential_secrets TO kubeservice_app;
GRANT SELECT, UPDATE ON collector_credentials TO kubeservice_collector_auth;
GRANT SELECT ON collector_credential_secrets, clusters TO kubeservice_collector_auth;

CREATE FUNCTION authenticate_collector_credential(p_id uuid, p_secret_hash bytea)
RETURNS TABLE(provider_id uuid, customer_id uuid, cluster_id uuid)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, public
AS $$
BEGIN
    IF p_secret_hash IS NULL OR octet_length(p_secret_hash) <> 32 THEN
        RETURN;
    END IF;

    RETURN QUERY
    SELECT c.provider_id, c.customer_id, c.cluster_id
    FROM public.collector_credentials c
    JOIN public.collector_credential_secrets s ON s.credential_id = c.id
    JOIN public.clusters k
      ON k.id = c.cluster_id
     AND k.provider_id = c.provider_id
     AND k.customer_id = c.customer_id
    WHERE c.id = p_id
      AND s.secret_hash = p_secret_hash
      AND c.revoked_at IS NULL
      AND c.expires_at > clock_timestamp()
      AND k.status = 'active'
    FOR UPDATE OF c;
END;
$$;
ALTER FUNCTION authenticate_collector_credential(uuid, bytea)
    OWNER TO kubeservice_collector_auth;
REVOKE ALL ON FUNCTION authenticate_collector_credential(uuid, bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION authenticate_collector_credential(uuid, bytea) TO kubeservice_app;

COMMIT;
