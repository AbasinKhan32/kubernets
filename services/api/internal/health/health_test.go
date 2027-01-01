package health

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlerRequiresVerifiedClaims(t *testing.T) {
	handler := NewHandler(nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/clusters/test/health", nil)
	req.SetPathValue("id", "test")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
