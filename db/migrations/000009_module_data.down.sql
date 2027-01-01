BEGIN;

DROP TABLE IF EXISTS remediation_items CASCADE;
DROP TABLE IF EXISTS security_findings CASCADE;
DROP TABLE IF EXISTS upgrade_readiness CASCADE;
DROP TABLE IF EXISTS configuration_drift CASCADE;
DROP TABLE IF EXISTS cluster_health_snapshots CASCADE;

COMMIT;
