package collector

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseCredentialUsesLookupIDAndSecretDigest(t *testing.T) {
	const id = "10000000-0000-4000-8000-000000000001"
	secret := make([]byte, sha256.Size)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	raw := "ksc_" + id + "." + rawURLBase64.EncodeToString(secret)
	proof, ok := parseCredential(raw)
	want := sha256.Sum256(secret)
	if !ok || proof.id != id || subtle.ConstantTimeCompare(proof.secretHash[:], want[:]) != 1 {
		t.Fatal("valid credential was not parsed into the expected ID and digest")
	}
}

func TestParseCredentialRejectsMalformedFormats(t *testing.T) {
	secret := base64.RawURLEncoding.EncodeToString(make([]byte, sha256.Size))
	valid := "ksc_10000000-0000-4000-8000-000000000001." + secret
	for _, invalid := range []string{
		"",
		"10000000-0000-4000-8000-000000000001." + secret,
		"ksc_not-a-uuid." + secret,
		valid + "=",
		valid + ".suffix",
		"ksc_10000000-0000-4000-8000-000000000001." + base64.RawURLEncoding.EncodeToString([]byte("short")),
		strings.Repeat("x", 129),
	} {
		if _, ok := parseCredential(invalid); ok {
			t.Errorf("malformed credential accepted: %q", invalid)
		}
	}
}

func TestMachineAuthRejectsMethodQueryAndMalformedCredential(t *testing.T) {
	called := false
	handler := MachineAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name   string
		method string
		target string
		token  string
		want   int
	}{
		{name: "wrong method", method: http.MethodGet, target: "/api/v1/collector/snapshots", token: "malformed", want: http.StatusMethodNotAllowed},
		{name: "scope query", method: http.MethodPost, target: "/api/v1/collector/snapshots?customer_id=untrusted", token: "malformed", want: http.StatusBadRequest},
		{name: "malformed token", method: http.MethodPost, target: "/api/v1/collector/snapshots", token: "malformed", want: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called = false
			req := httptest.NewRequest(tt.method, tt.target, nil)
			req.Header.Set("Authorization", "Bearer "+tt.token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.want || called {
				t.Fatalf("status/called = %d/%v, want %d/false", rec.Code, called, tt.want)
			}
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/collector/snapshots", nil)
	req.Header.Add("Authorization", "Bearer valid-looking-token")
	req.Header.Add("Authorization", "Bearer another-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || called {
		t.Fatalf("duplicate Authorization headers returned status/called %d/%v, want 401/false", rec.Code, called)
	}
}
