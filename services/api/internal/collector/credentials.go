package collector

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/api/internal/auth"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/tenanttx"
	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

const (
	defaultCredentialTTL = 90 * 24 * time.Hour
	maximumCredentialTTL = 365 * 24 * time.Hour
)

var errClusterUnavailable = errors.New("cluster is unavailable")

type createCredentialRequest struct {
	ExpiresAt *time.Time `json:"expires_at"`
}

func (h *Handler) CreateCredential(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	clusterID := strings.ToLower(r.PathValue("clusterID"))
	if !contract.IsUUID(clusterID) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if h.db == nil {
		writeError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	if !isJSON(r.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		writeError(w, http.StatusRequestEntityTooLarge, "request_too_large")
		return
	}
	var input createCredentialRequest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	now := time.Now().UTC()
	expiresAt := now.Add(defaultCredentialTTL)
	if input.ExpiresAt != nil {
		expiresAt = input.ExpiresAt.UTC()
	}
	if !expiresAt.After(now) || expiresAt.After(now.Add(maximumCredentialTTL)) {
		writeError(w, http.StatusBadRequest, "invalid_expiry")
		return
	}

	credentialID, err := contract.NewCollectionID()
	if err != nil {
		log.Printf("collector credential id generation failed")
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	secret := make([]byte, sha256.Size)
	if _, err := rand.Read(secret); err != nil {
		log.Printf("collector credential secret generation failed")
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	secretText := rawURLBase64.EncodeToString(secret)
	secretHash := sha256.Sum256(secret)

	err = tenanttx.WithTx(r.Context(), h.db, claims, func(tx *sql.Tx) error {
		var providerID, customerID string
		err := tx.QueryRowContext(r.Context(),
			`SELECT provider_id::text, customer_id::text
			 FROM clusters
			 WHERE id = $1 AND status = 'active'`,
			clusterID,
		).Scan(&providerID, &customerID)
		if errors.Is(err, sql.ErrNoRows) {
			return errClusterUnavailable
		}
		if err != nil {
			return err
		}

		var actorID string
		if err := tx.QueryRowContext(r.Context(),
			`SELECT id::text FROM users WHERE provider_id = $1 AND oidc_subject = $2`,
			providerID, claims.Subject,
		).Scan(&actorID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(r.Context(), `
			INSERT INTO collector_credentials
				(id, provider_id, customer_id, cluster_id, created_by_user_id, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			credentialID, providerID, customerID, clusterID, actorID, expiresAt,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(r.Context(),
			`INSERT INTO collector_credential_secrets (credential_id, secret_hash) VALUES ($1, $2)`,
			credentialID, secretHash[:],
		); err != nil {
			return err
		}
		return writeAuditEvent(r.Context(), tx, actorID, providerID, customerID,
			"collector_credential.created", credentialID, clusterID)
	})
	if err != nil {
		if errors.Is(err, errClusterUnavailable) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		log.Printf("collector credential creation failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":         credentialID,
		"cluster_id": clusterID,
		"expires_at": expiresAt,
		"credential": "ksc_" + credentialID + "." + secretText,
	})
}

func (h *Handler) RevokeCredential(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	clusterID := strings.ToLower(r.PathValue("clusterID"))
	credentialID := strings.ToLower(r.PathValue("credentialID"))
	if !contract.IsUUID(clusterID) || !contract.IsUUID(credentialID) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if h.db == nil {
		writeError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}

	found := false
	err := tenanttx.WithTx(r.Context(), h.db, claims, func(tx *sql.Tx) error {
		var providerID, customerID string
		var changed bool
		err := tx.QueryRowContext(r.Context(), `
			UPDATE collector_credentials
			SET revoked_at = clock_timestamp()
			WHERE id = $1 AND cluster_id = $2 AND revoked_at IS NULL
			RETURNING provider_id::text, customer_id::text, true`,
			credentialID, clusterID,
		).Scan(&providerID, &customerID, &changed)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(r.Context(), `
				SELECT EXISTS (
					SELECT 1 FROM collector_credentials
					WHERE id = $1 AND cluster_id = $2
				)`, credentialID, clusterID).Scan(&found)
			return err
		}
		if err != nil {
			return err
		}
		found = true
		if !changed {
			return nil
		}
		var actorID string
		if err := tx.QueryRowContext(r.Context(),
			`SELECT id::text FROM users WHERE provider_id = $1 AND oidc_subject = $2`,
			providerID, claims.Subject,
		).Scan(&actorID); err != nil {
			return err
		}
		return writeAuditEvent(r.Context(), tx, actorID, providerID, customerID,
			"collector_credential.revoked", credentialID, clusterID)
	})
	if err != nil {
		log.Printf("collector credential revocation failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func writeAuditEvent(ctx context.Context, tx *sql.Tx, actorID, providerID, customerID, action, credentialID, clusterID string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO audit_log
			(provider_id, customer_id, actor_user_id, action, target_type, target_id, metadata)
		VALUES ($1, $2, $3, $4, 'collector_credential', $5,
			jsonb_build_object('cluster_id', $6::text))`,
		providerID, customerID, actorID, action, credentialID, clusterID)
	return err
}

var rawURLBase64 = base64.RawURLEncoding
