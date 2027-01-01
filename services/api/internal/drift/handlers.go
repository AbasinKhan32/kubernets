package drift

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/api/internal/auth"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/tenanttx"
	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

const maxBaselineBytes = contract.MaxSnapshotBytes

var errClusterNotFound = errors.New("cluster not found in tenant scope")

type BaselineResponse struct {
	ID          string               `json:"id"`
	Revision    int64                `json:"revision"`
	CreatedAt   time.Time            `json:"created_at"`
	Deployments []DeploymentBaseline `json:"deployments"`
}

func GetBaselineHandler(db *sql.DB) http.Handler {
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

		var baseline *BaselineResponse
		err := tenanttx.WithTxReadOnly(r.Context(), db, claims, func(tx *sql.Tx) error {
			var exists bool
			if err := tx.QueryRowContext(r.Context(),
				`SELECT EXISTS (SELECT 1 FROM clusters WHERE id = $1)`, clusterID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return errClusterNotFound
			}
			var result BaselineResponse
			var raw []byte
			err := tx.QueryRowContext(r.Context(), `
				SELECT id::text, revision, created_at, desired
				  FROM configuration_baselines
				 WHERE cluster_id = $1
				 ORDER BY revision DESC
				 LIMIT 1`, clusterID).Scan(&result.ID, &result.Revision, &result.CreatedAt, &raw)
			if errors.Is(err, sql.ErrNoRows) {
				baseline = nil
				return nil
			}
			if err != nil {
				return err
			}
			var desired Baseline
			if err := json.Unmarshal(raw, &desired); err != nil {
				return err
			}
			result.Deployments = desired.Deployments
			baseline = &result
			return nil
		})
		if errors.Is(err, errClusterNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if err != nil {
			log.Printf("drift baseline read failed: %v", err)
			writeError(w, http.StatusServiceUnavailable, "service_unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"baseline": baseline})
	})
}

func CreateBaselineHandler(db *sql.DB) http.Handler {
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
		if !isJSON(r.Header.Get("Content-Type")) {
			writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
			return
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, maxBaselineBytes+1))
		if err != nil || len(body) > maxBaselineBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large")
			return
		}
		var submitted Baseline
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&submitted); err != nil || decoder.Decode(new(any)) != io.EOF {
			writeError(w, http.StatusBadRequest, "invalid_baseline")
			return
		}
		normalized, err := NormalizeBaseline(submitted)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_baseline")
			return
		}
		desired, err := json.Marshal(normalized)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_baseline")
			return
		}

		var created BaselineResponse
		err = tenanttx.WithTx(r.Context(), db, claims, func(tx *sql.Tx) error {
			if err := LockCluster(r.Context(), tx, clusterID); err != nil {
				return err
			}
			var providerID, customerID, userID string
			err := tx.QueryRowContext(r.Context(), `
				SELECT c.provider_id::text, c.customer_id::text, u.id::text
				  FROM clusters c
				  JOIN users u ON u.provider_id = c.provider_id AND u.oidc_subject = $2
				 WHERE c.id = $1
				 FOR UPDATE OF c`,
				clusterID, claims.Subject).Scan(&providerID, &customerID, &userID)
			if errors.Is(err, sql.ErrNoRows) {
				return errClusterNotFound
			}
			if err != nil {
				return err
			}

			var revision int64
			if err := tx.QueryRowContext(r.Context(),
				`SELECT COALESCE(MAX(revision), 0) + 1 FROM configuration_baselines WHERE cluster_id = $1`,
				clusterID).Scan(&revision); err != nil {
				return err
			}
			return tx.QueryRowContext(r.Context(), `
				INSERT INTO configuration_baselines
					(provider_id, customer_id, cluster_id, revision, desired, created_by_user_id)
				VALUES ($1, $2, $3, $4, $5::jsonb, $6)
				RETURNING id::text, revision, created_at`,
				providerID, customerID, clusterID, revision, string(desired), userID,
			).Scan(&created.ID, &created.Revision, &created.CreatedAt)
		})
		if errors.Is(err, errClusterNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if err != nil {
			log.Printf("drift baseline create failed: %v", err)
			writeError(w, http.StatusServiceUnavailable, "service_unavailable")
			return
		}
		created.Deployments = normalized.Deployments
		writeJSON(w, http.StatusCreated, map[string]any{"baseline": created})
	})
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
