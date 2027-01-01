BEGIN;

DROP FUNCTION IF EXISTS authenticate_collector_credential(uuid, bytea);
DROP POLICY IF EXISTS clusters_collector_auth_lookup ON clusters;
DROP TABLE IF EXISTS collector_credential_secrets;
DROP TABLE IF EXISTS collector_credentials;
ALTER TABLE cluster_health_snapshots
    DROP CONSTRAINT IF EXISTS cluster_health_snapshots_collection_unique,
    DROP COLUMN IF EXISTS collector_version,
    DROP COLUMN IF EXISTS schema_version,
    DROP COLUMN IF EXISTS collection_id;
ALTER TABLE clusters
    DROP CONSTRAINT IF EXISTS clusters_id_provider_customer_unique;
REVOKE ALL ON clusters FROM kubeservice_collector_auth;
REVOKE USAGE ON SCHEMA public FROM kubeservice_collector_auth;
-- PostgreSQL roles are cluster-wide; another database may still use this role.

COMMIT;
