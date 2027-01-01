package upgrade

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/api/internal/auth"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/tenanttx"
	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

const (
	maxEvaluationBytes = 1 << 16
	// staleAfter mirrors the health handler freshness window: an
	// assessment whose snapshot is older than this is reported
	// stale (the calculation itself remains reproducible as of
	// the snapshot time).
	staleAfter = 15 * time.Minute
)

var (
	errClusterNotFound  = errors.New("cluster not found in tenant scope")
	errNoSnapshot       = errors.New("cluster has no collected snapshot")
	errNoServerVersion  = errors.New("latest snapshot has no API server version")
	errStoredSnapshot   = errors.New("stored snapshot cannot be decoded")
)

// EvaluateRequest is the optional manual-evaluation body. An
// empty target selects the next minor after the collected current
// version.
type EvaluateRequest struct {
	TargetVersion string `json:"target_version"`
}

// CreateEvaluationHandler assesses the cluster's latest collected
// snapshot for upgrade readiness and stores the result. It is
// mounted for provider administrators only (like drift baseline
// creation); automatic evaluation also happens for every ingested
// snapshot that reports a server version.
func CreateEvaluationHandler(db *sql.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.ClaimsFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if db == nil {
			writeError(w, http.StatusServiceUnavailable, "service_unavailable")
			return
		}
		clusterID := r.PathValue("id")
		if !contract.IsUUID(clusterID) {
			writeError(w, http.StatusBadRequest, "invalid_cluster_id")
			return
		}
		target, status, code := decodeEvaluateRequest(w, r)
		if code != "" {
			writeError(w, status, code)
			return
		}

		var created Record
		existed := false
		err := tenanttx.WithTx(r.Context(), db, claims, func(tx *sql.Tx) error {
			if err := LockCluster(r.Context(), tx, clusterID); err != nil {
				return err
			}
			var providerID, customerID string
			err := tx.QueryRowContext(r.Context(), `
				SELECT provider_id::text, customer_id::text
				  FROM clusters
				 WHERE id = $1
				 FOR UPDATE`, clusterID).Scan(&providerID, &customerID)
			if errors.Is(err, sql.ErrNoRows) {
				return errClusterNotFound
			}
			if err != nil {
				return err
			}
			var collectionID string
			var collectedAt time.Time
			var rawSummary []byte
			err = tx.QueryRowContext(r.Context(), `
				SELECT collection_id::text, collected_at, summary
				  FROM cluster_health_snapshots
				 WHERE cluster_id = $1
				 ORDER BY collected_at DESC, ingest_sequence DESC
				 LIMIT 1`, clusterID).Scan(&collectionID, &collectedAt, &rawSummary)
			if errors.Is(err, sql.ErrNoRows) {
				return errNoSnapshot
			}
			if err != nil {
				return err
			}
			var snapshot contract.Snapshot
			if err := json.Unmarshal(rawSummary, &snapshot); err != nil {
				return fmt.Errorf("%w: %v", errStoredSnapshot, err)
			}
			// The database row is authoritative for identity and
			// timing; the summary supplies the collected evidence.
			snapshot.CollectionID = collectionID
			snapshot.CollectedAt = collectedAt
			if snapshot.ServerVersion == "" {
				return errNoServerVersion
			}
			record, isCreated, assessed, err := EvaluateSnapshotTarget(
				r.Context(), tx, providerID, customerID, clusterID, snapshot, target)
			if err != nil {
				return err
			}
			if !assessed {
				return errNoServerVersion
			}
			record.Stale = time.Since(collectedAt) > staleAfter
			created = record
			existed = !isCreated
			return nil
		})
		if errors.Is(err, errClusterNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if errors.Is(err, errNoSnapshot) {
			writeError(w, http.StatusConflict, "no_snapshot")
			return
		}
		if errors.Is(err, errNoServerVersion) {
			writeError(w, http.StatusConflict, "server_version_unavailable")
			return
		}
		if err != nil {
			log.Printf("upgrade evaluation failed: %v", err)
			writeError(w, http.StatusServiceUnavailable, "service_unavailable")
			return
		}
		responseStatus := http.StatusCreated
		if existed {
			responseStatus = http.StatusOK
		}
		writeJSON(w, responseStatus, map[string]any{"assessment": created})
	})
}

func decodeEvaluateRequest(w http.ResponseWriter, r *http.Request) (string, int, string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxEvaluationBytes+1))
	if err != nil || len(body) > maxEvaluationBytes {
		return "", http.StatusRequestEntityTooLarge, "request_too_large"
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return "", 0, ""
	}
	if !isJSON(r.Header.Get("Content-Type")) {
		return "", http.StatusUnsupportedMediaType, "unsupported_media_type"
	}
	var request EvaluateRequest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		return "", http.StatusBadRequest, "invalid_request"
	}
	target := strings.TrimSpace(request.TargetVersion)
	if target != "" {
		if err := ValidateTargetRequest(target); err != nil {
			return "", http.StatusBadRequest, "invalid_target_version"
		}
	}
	return target, 0, ""
}

func isJSON(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "application/json"
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
