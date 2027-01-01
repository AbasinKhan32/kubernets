package kube

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
