package health

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/api/internal/auth"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/tenanttx"
)

type Response struct {
	ClusterID   string          `json:"cluster_id"`
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	UpdatedAt   time.Time       `json:"updated_at"`
	HasSnapshot bool            `json:"has_snapshot"`
	Summary     json.RawMessage `json:"summary"`
}

func NewHandler(db *sql.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := auth.ClaimsFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized)
			return
		}
		if db == nil {
			writeError(w, http.StatusServiceUnavailable)
			return
		}
		clusterID := r.PathValue("id")
		if clusterID == "" {
			writeError(w, http.StatusBadRequest)
			return
		}

		var response Response
		err := tenanttx.WithTxReadOnly(r.Context(), db, claims, func(tx *sql.Tx) error {
			row := tx.QueryRowContext(r.Context(), `
				SELECT c.id::text, c.name,
				       COALESCE(h.status, c.status),
				       COALESCE(h.collected_at, c.updated_at),
				       h.id IS NOT NULL,
				       COALESCE(h.summary, '{}'::jsonb)
				FROM clusters c
				LEFT JOIN LATERAL (
					SELECT id, status, collected_at, summary
					FROM cluster_health_snapshots
					WHERE cluster_id = c.id
					ORDER BY collected_at DESC, id DESC
					LIMIT 1
				) h ON true
				WHERE c.id = $1
				LIMIT 1`, clusterID)
			var raw []byte
			if err := row.Scan(&response.ClusterID, &response.Name, &response.Status,
				&response.UpdatedAt, &response.HasSnapshot, &raw); err != nil {
				if err == sql.ErrNoRows {
					return sql.ErrNoRows
				}
				return err
			}
			response.Summary = raw
			return nil
		})
		if err == sql.ErrNoRows {
			writeError(w, http.StatusNotFound)
			return
		}
		if err != nil {
			writeError(w, http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
}

func writeError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": http.StatusText(status)})
}
