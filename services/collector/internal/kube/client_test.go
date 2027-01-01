package kube

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

func TestCollectUsesOnlyReadOnlyEndpoints(t *testing.T) {
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("Kubernetes bearer token missing")
		}
		if r.URL.Path == "/api/v1/nodes" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{
				map[string]any{"metadata": map[string]any{"name": "node-1"},
					"status": map[string]any{"conditions": []any{
						map[string]any{"type": "Ready", "status": "True"},
					}}},
			}})
			return
		}
		if r.URL.Path == "/api/v1/namespaces" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
				{"metadata": map[string]any{"name": "default"}},
			}})
			return
		}
		if r.URL.Path == "/api/v1/namespaces/default/pods" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{
				map[string]any{"metadata": map[string]any{"name": "pod-1"},
					"status": map[string]any{"phase": "Running", "conditions": []any{
						map[string]any{"type": "Ready", "status": "True"},
					}}},
			}})
			return
		}
		if r.URL.Path == "/apis/apps/v1/namespaces/default/deployments" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{
				map[string]any{"metadata": map[string]any{"name": "deployment-1"},
					"spec": map[string]any{
						"replicas": 2,
						"template": map[string]any{"spec": map[string]any{
							"containers":     []any{map[string]any{"name": "api", "image": "example/api:v1"}},
							"initContainers": []any{map[string]any{"name": "migrate", "image": "example/migrate:v1"}},
						}},
					},
					"status": map[string]any{"readyReplicas": 1, "availableReplicas": 1, "updatedReplicas": 2}},
			}})
			return
		}
		if r.URL.Path == "/api/v1/namespaces/default/events" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{
				map[string]any{"metadata": map[string]any{"name": "event-1"},
					"reason": "FailedScheduling", "type": "Warning", "count": 1,
					"message": "insufficient resources"},
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	client, err := New(Config{APIURL: server.URL, BearerToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := client.Collect(context.Background(), "test-version")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CollectorVersion != "test-version" || !contract.IsUUID(snapshot.CollectionID) {
		t.Fatalf("snapshot metadata = version %q, collection id %q", snapshot.CollectorVersion, snapshot.CollectionID)
	}
	if len(snapshot.Nodes) != 1 || !snapshot.Nodes[0].Ready ||
		len(snapshot.Pods) != 1 || !snapshot.Pods[0].Ready ||
		len(snapshot.Deployments) != 1 || snapshot.Deployments[0].Desired != 2 ||
		len(snapshot.Deployments[0].Containers) != 1 ||
		snapshot.Deployments[0].Containers[0] != (contract.ContainerImage{Name: "api", Image: "example/api:v1"}) ||
		len(snapshot.Deployments[0].InitContainers) != 1 ||
		snapshot.Deployments[0].InitContainers[0] != (contract.ContainerImage{Name: "migrate", Image: "example/migrate:v1"}) ||
		len(snapshot.Events) != 1 || contract.HealthStatus(snapshot) != "degraded" {
		t.Fatalf("collected health evidence = %+v", snapshot)
	}
	for _, path := range requested {
		if path == "/api/v1/secrets" || len(path) >= 8 && path[len(path)-8:] == "/secrets" {
			t.Fatalf("forbidden Secret path requested: %s", path)
		}
	}
}

func TestKubernetesTokenFileReloadedForEveryRequest(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenPath, []byte("token-a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var receivedTokens []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedTokens = append(receivedTokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	client, err := New(Config{APIURL: server.URL, TokenFile: tokenPath})
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := client.get(context.Background(), "/api/v1/nodes", &response); err != nil {
		t.Fatal(err)
	}

	replacement := filepath.Join(filepath.Dir(tokenPath), "token-replacement")
	if err := os.WriteFile(replacement, []byte(" token-b \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, tokenPath); err != nil {
		t.Fatalf("atomically replace token file: %v", err)
	}

	if err := client.get(context.Background(), "/api/v1/nodes", &response); err != nil {
		t.Fatal(err)
	}
	if len(receivedTokens) != 2 {
		t.Fatalf("received %d Kubernetes requests, want 2", len(receivedTokens))
	}
	if receivedTokens[0] != "token-a" || receivedTokens[1] != "token-b" {
		t.Fatal("Kubernetes requests did not use the initial and rotated tokens in order")
	}
}

func TestKubernetesRequestRejectsInvalidTokenFiles(t *testing.T) {
	tempDir := t.TempDir()
	missingPath := filepath.Join(tempDir, "missing-token")
	directoryPath := filepath.Join(tempDir, "token-directory")
	if err := os.Mkdir(directoryPath, 0o700); err != nil {
		t.Fatal(err)
	}
	emptyPath := filepath.Join(tempDir, "empty-token")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request reached Kubernetes without a usable token")
	}))
	defer server.Close()

	for _, test := range []struct {
		name string
		path string
	}{
		{name: "missing", path: missingPath},
		{name: "unreadable", path: directoryPath},
		{name: "empty", path: emptyPath},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, err := New(Config{APIURL: server.URL, TokenFile: test.path})
			if err != nil {
				t.Fatal(err)
			}
			if err := client.get(context.Background(), "/api/v1/nodes", &map[string]any{}); err == nil {
				t.Fatal("request accepted an invalid token file")
			} else if strings.Contains(err.Error(), test.path) {
				t.Fatal("token-file path leaked in error")
			}
		})
	}
}

func TestConfigFromEnvPreservesBearerTokenFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-env-token" {
			t.Error("authorization header did not use the configured environment token")
		}
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	t.Setenv("KUBERNETES_API_URL", server.URL)
	t.Setenv("KUBERNETES_BEARER_TOKEN", " local-env-token ")
	t.Setenv("KUBERNETES_TOKEN_FILE", filepath.Join(t.TempDir(), "unused-token"))
	t.Setenv("KUBERNETES_CA_FILE", "")

	config, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if config.BearerToken != "local-env-token" || config.TokenFile != "" {
		t.Fatal("environment bearer-token fallback was not selected")
	}
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.get(context.Background(), "/api/v1/nodes", &map[string]any{}); err != nil {
		t.Fatal(err)
	}
}

func TestSecretCollectionIsForbidden(t *testing.T) {
	client := &Client{apiURL: "http://example.invalid", token: "test"}
	if err := client.get(context.Background(), "/api/v1/namespaces/default/secrets", nil); err == nil {
		t.Fatal("secret collection unexpectedly allowed")
	}
}

func TestKubernetesResponseSizeIsBounded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxKubernetesResponseBytes+1)))
	}))
	defer server.Close()
	client, err := New(Config{APIURL: server.URL, BearerToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := client.get(context.Background(), "/api/v1/nodes", &response); err == nil {
		t.Fatal("oversized Kubernetes response accepted")
	}
}

func TestKubernetesRequestHonorsCallerTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := New(Config{APIURL: server.URL, BearerToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var response map[string]any
	if err := client.get(ctx, "/api/v1/nodes", &response); err == nil {
		t.Fatal("Kubernetes request ignored caller timeout")
	}
}

func TestCollectorReadPathAllowlistRejectsUnexpectedResources(t *testing.T) {
	for _, path := range []string{
		"/api/v1/secrets",
		"/api/v1/namespaces/default/secrets",
		"/api/v1/namespaces/default/pods/log",
		"/apis/apps/v1/namespaces/default/deployments/scale",
		"/api/v1/namespaces/default%2fother/events",
	} {
		if allowedReadPath(path) {
			t.Errorf("unexpected Kubernetes path allowed: %s", path)
		}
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
