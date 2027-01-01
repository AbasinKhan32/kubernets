package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

func TestSubmitSendsAuthenticatedIdempotentSnapshot(t *testing.T) {
	snapshot := deliveryTestSnapshot(t)
	const token = "ksc_private-secret"
	var got contract.Snapshot
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != snapshotPath {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("authorization header was not set")
		}
		if r.Header.Get("Idempotency-Key") != snapshot.CollectionID {
			t.Errorf("idempotency key = %q", r.Header.Get("Idempotency-Key"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode snapshot: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := New(Config{APIURL: server.URL, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Submit(context.Background(), snapshot); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if got.CollectionID != snapshot.CollectionID || got.CollectorVersion != snapshot.CollectorVersion {
		t.Fatalf("submitted snapshot = %+v", got)
	}
}

func TestSubmitClassifiesHTTPFailuresWithoutLeakingCredential(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		retryable bool
	}{
		{name: "unauthorized", status: http.StatusUnauthorized},
		{name: "rate limited", status: http.StatusTooManyRequests, retryable: true},
		{name: "server error", status: http.StatusBadGateway, retryable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const token = "ksc_never-log-this"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, token, tt.status)
			}))
			defer server.Close()
			client, err := New(Config{APIURL: server.URL, Token: token})
			if err != nil {
				t.Fatal(err)
			}
			err = client.Submit(context.Background(), deliveryTestSnapshot(t))
			var deliveryErr *DeliveryError
			if !errors.As(err, &deliveryErr) || deliveryErr.Retryable != tt.retryable {
				t.Fatalf("Submit() error = %v, want retryable=%v", err, tt.retryable)
			}
			if strings.Contains(err.Error(), token) {
				t.Fatal("delivery error leaked the credential")
			}
		})
	}
}

func TestSubmitDoesNotFollowRedirects(t *testing.T) {
	redirectRequests := 0
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirectRequests++
	}))
	defer redirectTarget.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", redirectTarget.URL)
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	client, err := New(Config{APIURL: server.URL, Token: "test"})
	if err != nil {
		t.Fatal(err)
	}
	err = client.Submit(context.Background(), deliveryTestSnapshot(t))
	var deliveryErr *DeliveryError
	if !errors.As(err, &deliveryErr) || deliveryErr.Retryable {
		t.Fatalf("redirect error = %v, want permanent delivery failure", err)
	}
	if redirectRequests != 0 {
		t.Fatalf("redirect target received %d requests", redirectRequests)
	}
}

func TestSubmitRejectsOversizedSuccessfulResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBodySize+1)))
	}))
	defer server.Close()
	client, err := New(Config{APIURL: server.URL, Token: "test"})
	if err != nil {
		t.Fatal(err)
	}
	err = client.Submit(context.Background(), deliveryTestSnapshot(t))
	var deliveryErr *DeliveryError
	if !errors.As(err, &deliveryErr) || !deliveryErr.Retryable {
		t.Fatalf("oversized response error = %v, want retryable failure", err)
	}
}

func TestSubmitHonorsCallerTimeout(t *testing.T) {
	releaseHandler := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-releaseHandler
	}))
	defer func() {
		close(releaseHandler)
		server.Close()
	}()
	client, err := New(Config{APIURL: server.URL, Token: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err = client.Submit(ctx, deliveryTestSnapshot(t))
	var deliveryErr *DeliveryError
	if !errors.As(err, &deliveryErr) || !deliveryErr.Retryable {
		t.Fatalf("timed-out submit error = %v, want retryable transport error", err)
	}
}

func TestNewRequiresHTTPSExceptLoopbackDevelopment(t *testing.T) {
	if _, err := New(Config{APIURL: "http://api.example.test", Token: "test"}); err == nil {
		t.Fatal("non-local HTTP API URL accepted")
	}
	if _, err := New(Config{APIURL: "http://127.0.0.1:8080", Token: "test"}); err != nil {
		t.Fatalf("loopback development API URL rejected: %v", err)
	}
}

func deliveryTestSnapshot(t *testing.T) contract.Snapshot {
	t.Helper()
	id, err := contract.NewCollectionID()
	if err != nil {
		t.Fatal(err)
	}
	return contract.Snapshot{
		SchemaVersion:    contract.SchemaVersion,
		CollectionID:     id,
		CollectedAt:      time.Now().UTC(),
		CollectorVersion: "test",
		Nodes:            []contract.Node{},
		Pods:             []contract.Pod{},
		Deployments:      []contract.Deployment{},
		Events:           []contract.Event{},
	}
}
