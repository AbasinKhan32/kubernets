package upgrade

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

// Record is one stored upgrade readiness assessment.
type Record struct {
	ID                   string          `json:"id"`
	ClusterID            string          `json:"cluster_id"`
	CurrentVersion       string          `json:"current_version"`
	TargetVersion        string          `json:"target_version"`
	Status               string          `json:"status"`
	Blockers             json.RawMessage `json:"blockers"`
	Findings             json.RawMessage `json:"findings"`
	Evidence             json.RawMessage `json:"evidence"`
	DatasetVersion       string          `json:"dataset_version"`
	EvaluatedAt          time.Time       `json:"evaluated_at"`
	SnapshotCollectionID *string         `json:"snapshot_collection_id"`
	SnapshotCollectedAt  *time.Time      `json:"snapshot_collected_at"`
	Stale                bool            `json:"stale"`
}

// EvaluateSnapshot assesses a collected snapshot for the default
// candidate target (the next minor) and stores the assessment in
// the caller's transaction. Snapshots without a server version
// (older collectors) are skipped: assessed is false and no row is
// written, leaving any earlier assessment untouched. Re-evaluating
// the same snapshot/target/dataset returns the existing row
// instead of duplicating it.
func EvaluateSnapshot(ctx context.Context, tx *sql.Tx, providerID, customerID, clusterID string, snapshot contract.Snapshot) (record Record, created bool, assessed bool, err error) {
	return evaluateSnapshot(ctx, tx, providerID, customerID, clusterID, snapshot, "")
}

// EvaluateSnapshotTarget is EvaluateSnapshot for an explicitly
// requested candidate target.
func EvaluateSnapshotTarget(ctx context.Context, tx *sql.Tx, providerID, customerID, clusterID string, snapshot contract.Snapshot, target string) (record Record, created bool, assessed bool, err error) {
	return evaluateSnapshot(ctx, tx, providerID, customerID, clusterID, snapshot, target)
}

func evaluateSnapshot(ctx context.Context, tx *sql.Tx, providerID, customerID, clusterID string, snapshot contract.Snapshot, target string) (Record, bool, bool, error) {
	if snapshot.ServerVersion == "" {
		return Record{}, false, false, nil
	}
	kubelets := make([]KubeletInput, 0, len(snapshot.Nodes))
	for _, node := range snapshot.Nodes {
		kubelets = append(kubelets, KubeletInput{Name: node.Name, Version: node.KubeletVersion})
	}
	assessment := Evaluate(DefaultCatalog(), Input{
		CurrentVersion:  snapshot.ServerVersion,
		Kubelets:        kubelets,
		RequestedTarget: target,
		EvaluatedAt:     snapshot.CollectedAt,
		CollectionID:    snapshot.CollectionID,
	})
	record, created, err := InsertAssessment(ctx, tx, providerID, customerID, clusterID,
		snapshot.CollectionID, snapshot.CollectedAt, assessment)
	if err != nil {
		return Record{}, false, true, err
	}
	return record, created, true, nil
}

// InsertAssessment stores one assessment. The legacy blockers
// column carries exactly the blocker-severity findings; the full
// findings and evidence are stored alongside for the dashboard
// and API.
func InsertAssessment(ctx context.Context, tx *sql.Tx, providerID, customerID, clusterID, collectionID string, collectedAt time.Time, assessment Assessment) (Record, bool, error) {
	findings := assessment.Findings
	if findings == nil {
		findings = []Finding{}
	}
	blockers := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		if finding.Severity == SeverityBlocker {
			blockers = append(blockers, finding)
		}
	}
	findingsJSON, err := json.Marshal(findings)
	if err != nil {
		return Record{}, false, fmt.Errorf("encode upgrade findings: %w", err)
	}
	blockersJSON, err := json.Marshal(blockers)
	if err != nil {
		return Record{}, false, fmt.Errorf("encode upgrade blockers: %w", err)
	}
	evidenceJSON, err := json.Marshal(assessment.Evidence)
	if err != nil {
		return Record{}, false, fmt.Errorf("encode upgrade evidence: %w", err)
	}

	record := Record{
		ClusterID:            clusterID,
		CurrentVersion:       assessment.CurrentVersion,
		TargetVersion:        assessment.TargetVersion,
		Status:               assessment.Status,
		Blockers:             blockersJSON,
		Findings:             findingsJSON,
		Evidence:             evidenceJSON,
		DatasetVersion:       assessment.DatasetVersion,
		EvaluatedAt:          collectedAt,
		SnapshotCollectionID: &collectionID,
		SnapshotCollectedAt:  &collectedAt,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO upgrade_readiness
			(provider_id, customer_id, cluster_id, evaluated_at, target_version,
			 status, blockers, current_version, dataset_version,
			 snapshot_collection_id, snapshot_collected_at, findings, evidence)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11, $12::jsonb, $13::jsonb)
		ON CONFLICT (cluster_id, snapshot_collection_id, target_version, dataset_version)
			WHERE snapshot_collection_id IS NOT NULL
		DO NOTHING
		RETURNING id::text, evaluated_at`, providerID, customerID, clusterID,
		collectedAt, assessment.TargetVersion, assessment.Status, string(blockersJSON),
		assessment.CurrentVersion, assessment.DatasetVersion, collectionID, collectedAt,
		string(findingsJSON), string(evidenceJSON)).Scan(&record.ID, &record.EvaluatedAt)
	if err == nil {
		return record, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Record{}, false, fmt.Errorf("insert upgrade assessment: %w", err)
	}

	// Identical snapshot/target/dataset was already assessed:
	// return the stored row so retries are idempotent.
	var existingBlockers, existingFindings, existingEvidence []byte
	var existingCollectionID sql.NullString
	var existingCollectedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, current_version, target_version, status, blockers,
		       findings, evidence, dataset_version, evaluated_at,
		       snapshot_collection_id::text, snapshot_collected_at
		  FROM upgrade_readiness
		 WHERE cluster_id = $1 AND snapshot_collection_id = $2
		   AND target_version = $3 AND dataset_version = $4`, clusterID,
		collectionID, assessment.TargetVersion, assessment.DatasetVersion).
		Scan(&record.ID, &record.CurrentVersion, &record.TargetVersion, &record.Status,
			&existingBlockers, &existingFindings, &existingEvidence, &record.DatasetVersion,
			&record.EvaluatedAt, &existingCollectionID, &existingCollectedAt)
	if err != nil {
		return Record{}, false, fmt.Errorf("load existing upgrade assessment: %w", err)
	}
	record.Blockers = existingBlockers
	record.Findings = existingFindings
	record.Evidence = existingEvidence
	if existingCollectionID.Valid {
		record.SnapshotCollectionID = &existingCollectionID.String
	}
	if existingCollectedAt.Valid {
		collected := existingCollectedAt.Time
		record.SnapshotCollectedAt = &collected
	}
	return record, false, nil
}

// LockCluster serializes upgrade evaluation with drift evaluation
// and baseline creation for one cluster, using the same advisory
// lock key as the drift evaluator.
func LockCluster(ctx context.Context, tx *sql.Tx, clusterID string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, clusterID); err != nil {
		return fmt.Errorf("lock cluster upgrade evaluation: %w", err)
	}
	return nil
}
