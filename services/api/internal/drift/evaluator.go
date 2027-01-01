package drift

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

func EvaluateSnapshot(ctx context.Context, tx *sql.Tx, providerID, customerID, clusterID string, snapshot contract.Snapshot) error {
	var revision int64
	var rawBaseline []byte
	err := tx.QueryRowContext(ctx, `
		SELECT revision, desired
		  FROM configuration_baselines
		 WHERE cluster_id = $1 AND created_at <= $2
		 ORDER BY revision DESC
		 LIMIT 1`,
		clusterID, snapshot.CollectedAt).Scan(&revision, &rawBaseline)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load configuration baseline: %w", err)
	}

	var baseline Baseline
	if err := json.Unmarshal(rawBaseline, &baseline); err != nil {
		return fmt.Errorf("decode stored configuration baseline: %w", err)
	}
	findings, err := Analyze(baseline, snapshot, revision)
	if err != nil {
		return fmt.Errorf("analyze collector snapshot: %w", err)
	}
	activeKeys := make([]string, 0, len(findings))
	for _, finding := range findings {
		activeKeys = append(activeKeys, finding.Key)
	}
	activeJSON, err := json.Marshal(activeKeys)
	if err != nil {
		return fmt.Errorf("encode active drift findings: %w", err)
	}

	for _, finding := range findings {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO configuration_drift
				(provider_id, customer_id, cluster_id, detected_at, resource_kind,
				 resource_namespace, resource_name, severity, message, finding_key,
				 baseline_revision, expected, observed, status, last_seen_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb,
			        $13::jsonb, 'open', $4)
			ON CONFLICT (cluster_id, finding_key) DO UPDATE
			   SET severity = EXCLUDED.severity,
			       message = EXCLUDED.message,
			       baseline_revision = EXCLUDED.baseline_revision,
			       expected = EXCLUDED.expected,
			       observed = EXCLUDED.observed,
			       status = 'open',
			       remediated_at = NULL,
			       reopen_count = configuration_drift.reopen_count
			           + CASE WHEN configuration_drift.status = 'resolved' THEN 1 ELSE 0 END,
			       last_seen_at = EXCLUDED.last_seen_at`,
			providerID, customerID, clusterID, snapshot.CollectedAt,
			finding.ResourceKind, finding.Namespace, finding.Name, finding.Severity,
			finding.Message, finding.Key, finding.BaselineRevision,
			string(finding.Expected), string(finding.Observed))
		if err != nil {
			return fmt.Errorf("upsert drift finding: %w", err)
		}
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE configuration_drift
		   SET status = 'resolved', remediated_at = $4
		 WHERE provider_id = $1 AND customer_id = $2 AND cluster_id = $3
		   AND resource_kind = 'Deployment' AND finding_key LIKE 'Deployment/%'
		   AND status = 'open'
		   AND NOT EXISTS (
		       SELECT 1
		         FROM jsonb_array_elements_text($5::jsonb) AS active(key)
		        WHERE active.key = configuration_drift.finding_key
		   )`,
		providerID, customerID, clusterID, snapshot.CollectedAt, string(activeJSON))
	if err != nil {
		return fmt.Errorf("resolve cleared drift findings: %w", err)
	}
	return nil
}

func LockCluster(ctx context.Context, tx *sql.Tx, clusterID string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, clusterID); err != nil {
		return fmt.Errorf("lock cluster drift evaluation: %w", err)
	}
	return nil
}
