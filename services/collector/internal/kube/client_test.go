package kube

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectUsesOnlyReadOnlyEndpoints(t *testing.T) {
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.Path == "/api/v1/nodes" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
			return
		}
		if r.URL.Path == "/api/v1/namespaces" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
				{"metadata": map[string]any{"name": "default"}},
			}})
			return
		}
		if r.URL.Path == "/api/v1/namespaces/default/pods" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
			return
		}
		if r.URL.Path == "/apis/apps/v1/namespaces/default/deployments" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
			return
		}
		if r.URL.Path == "/api/v1/namespaces/default/events" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	client, err := New(Config{APIURL: server.URL, BearerToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := client.Collect(context.Background(), "test-cluster")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ClusterName != "test-cluster" {
		t.Fatalf("cluster name = %q", snapshot.ClusterName)
	}
	for _, path := range requested {
		if path == "/api/v1/secrets" || len(path) >= 8 && path[len(path)-8:] == "/secrets" {
			t.Fatalf("forbidden Secret path requested: %s", path)
		}
	}
}

func TestSecretCollectionIsForbidden(t *testing.T) {
	client := &Client{apiURL: "http://example.invalid", token: "test"}
	if err := client.get(context.Background(), "/api/v1/namespaces/default/secrets", nil); err == nil {
		t.Fatal("secret collection unexpectedly allowed")
	}
}

func TestNewRejectsBearerTokenOverRemoteHTTP(t *testing.T) {
	if _, err := New(Config{APIURL: "http://cluster.example", BearerToken: "test-token"}); err == nil {
		t.Fatal("remote HTTP endpoint unexpectedly accepted")
	}
}

func TestTLSRequiresTrustedClusterCA(t *testing.T) {
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	untrusted, err := New(Config{APIURL: server.URL, BearerToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := untrusted.get(context.Background(), "/api/v1/nodes", &map[string]any{}); err == nil {
		t.Fatal("untrusted TLS certificate unexpectedly accepted")
	}

	caPath := filepath.Join(t.TempDir(), "cluster-ca.pem")
	pemCert := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: server.Certificate().Raw,
	})
	if err := os.WriteFile(caPath, pemCert, 0o600); err != nil {
		t.Fatal(err)
	}
	trusted, err := New(Config{APIURL: server.URL, BearerToken: "test-token", CAFile: caPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := trusted.get(context.Background(), "/api/v1/nodes", &map[string]any{}); err != nil {
		t.Fatalf("trusted test CA rejected: %v", err)
	}
	if requests != 1 {
		t.Fatalf("server received %d verified requests, want 1", requests)
	}
}
