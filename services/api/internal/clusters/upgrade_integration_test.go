//go:build integration

package clusters_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/api/internal/auth"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/authz"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/modules"
	"github.com/hamadalikhan8770/kubernets/services/api/internal/upgrade"
	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

type upgradeWireFinding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
}

type upgradeWireAssessment struct {
	ID              string               `json:"id"`
	CurrentVersion  string               `json:"current_version"`
	TargetVersion   string               `json:"target_version"`
	Status          string               `json:"status"`
	Findings        []upgradeWireFinding `json:"findings"`
	DatasetVersion  string               `json:"dataset_version"`
	SnapshotCollect string               `json:"snapshot_collection_id"`
}

func (a upgradeWireAssessment) hasCode(code string) bool {
	for _, finding := range a.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func upgradeSnapshotFixture(t *testing.T, serverVersion string, nodes []contract.Node) contract.Snapshot {
	t.Helper()
	collectionID, err := contract.NewCollectionID()
	if err != nil {
		t.Fatal(err)
	}
	return contract.Snapshot{
		SchemaVersion:    contract.SchemaVersion,
		CollectionID:     collectionID,
		CollectedAt:      time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC),
		CollectorVersion: "upgrade-integration-test",
		ServerVersion:    serverVersion,
		Nodes:            nodes,
		Pods:             []contract.Pod{},
		Deployments:      []contract.Deployment{},
		Events:           []contract.Event{},
	}
}

func TestIntegrationUpgradeEvaluationLifecycleAndTenantScope(t *testing.T) {
	db := clSetup(t)
	super := clOpen(t, os.Getenv("TENANTTX_TEST_DATABASE_URL"))

	insertSnapshot := func(clusterID, providerID, customerID string, snapshot contract.Snapshot) {
		t.Helper()
		summary, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		clExec(t, super, `
			INSERT INTO cluster_health_snapshots
				(provider_id, customer_id, cluster_id, collection_id, collected_at,
				 status, summary, schema_version, collector_version)
			VALUES ($1, $2, $3, $4, $5, 'healthy', $6::jsonb, $7, $8)`,
			providerID, customerID, clusterID, snapshot.CollectionID, snapshot.CollectedAt,
			string(summary), snapshot.SchemaVersion, snapshot.CollectorVersion)
	}
	insertSnapshot(clClusterAlpha, clProvider1, clCustomer1a, upgradeSnapshotFixture(t, "v1.37.4", []contract.Node{
		{Name: "node-1", Ready: true, KubeletVersion: "v1.37.4"},
		{Name: "node-2", Ready: true, KubeletVersion: "v1.36.8"},
	}))
	insertSnapshot(clClusterBeta, clProvider1, clCustomer1b, upgradeSnapshotFixture(t, "v1.34.13", []contract.Node{
		{Name: "node-1", Ready: true, KubeletVersion: "v1.34.13"},
	}))
	insertSnapshot(clClusterGamma, clProvider2, clCustomer2, upgradeSnapshotFixture(t, "v1.36.8", []contract.Node{
		{Name: "node-1", Ready: true, KubeletVersion: "v1.32.0"},
	}))

	fixture := newClFixture(t)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/clusters/{id}/upgrade",
		auth.Middleware(fixture.verifier)(authz.Require(authz.PermissionReportsRead)(modules.UpgradeHandler(db))))
	mux.Handle("POST /api/v1/clusters/{id}/upgrade/evaluations",
		auth.Middleware(fixture.verifier)(authz.Require(authz.PermissionProviderAdminister)(upgrade.CreateEvaluationHandler(db))))

	admin := fixture.token(t, "cl-admin-p1", clProvider1, "", "provider_admin")
	operator := fixture.token(t, "cl-operator-p1", clProvider1, "", "provider_operator")
	viewer := fixture.token(t, "cl-viewer-c1a", clProvider1, clCustomer1a, "customer_viewer")
	alphaPath := "/api/v1/clusters/" + clClusterAlpha + "/upgrade/evaluations"
	betaPath := "/api/v1/clusters/" + clClusterBeta + "/upgrade/evaluations"
	gammaPath := "/api/v1/clusters/" + clClusterGamma + "/upgrade/evaluations"

	post := func(path, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	decodeAssessment := func(rec *httptest.ResponseRecorder) upgradeWireAssessment {
		t.Helper()
		var payload struct {
			Assessment upgradeWireAssessment `json:"assessment"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode assessment: %v (body %s)", err, rec.Body.String())
		}
		return payload.Assessment
	}

	t.Run("manual evaluation is provider-admin only", func(t *testing.T) {
		if got := post(alphaPath, operator, `{}`).Code; got != http.StatusForbidden {
			t.Fatalf("operator evaluation status = %d, want 403", got)
		}
		if got := post(alphaPath, viewer, `{}`).Code; got != http.StatusForbidden {
			t.Fatalf("viewer evaluation status = %d, want 403", got)
		}
		if got := post(alphaPath, "", `{}`).Code; got != http.StatusUnauthorized {
			t.Fatalf("unauthenticated evaluation status = %d, want 401", got)
		}
	})

	t.Run("invalid target requests fail closed", func(t *testing.T) {
		if got := post(alphaPath, admin, `{"target_version":"banana"}`).Code; got != http.StatusBadRequest {
			t.Fatalf("invalid target status = %d, want 400", got)
		}
		if got := post(alphaPath, admin, `{"target":"1.38"}`).Code; got != http.StatusBadRequest {
			t.Fatalf("unknown field status = %d, want 400", got)
		}
	})

	var alphaID string
	t.Run("default candidate is the next minor and re-evaluation is idempotent", func(t *testing.T) {
		rec := post(alphaPath, admin, `{}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("evaluation status = %d, want 201: %s", rec.Code, rec.Body.String())
		}
		got := decodeAssessment(rec)
		alphaID = got.ID
		if got.Status != "ready" || got.CurrentVersion != "1.37.4" || got.TargetVersion != "1.38.0" ||
			got.DatasetVersion != "2026-12-31.1" {
			t.Fatalf("assessment = %+v, want ready 1.37.4 -> 1.38.0 on the embedded dataset", got)
		}
		repeat := post(alphaPath, admin, `{}`)
		if repeat.Code != http.StatusOK {
			t.Fatalf("repeat evaluation status = %d, want 200: %s", repeat.Code, repeat.Body.String())
		}
		if again := decodeAssessment(repeat); again.ID != alphaID {
			t.Fatalf("repeat evaluation created a new row: %q != %q", again.ID, alphaID)
		}
	})

	t.Run("end-of-life current version is blocked with evidence", func(t *testing.T) {
		rec := post(betaPath, admin, `{}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("beta evaluation status = %d, want 201: %s", rec.Code, rec.Body.String())
		}
		got := decodeAssessment(rec)
		if got.Status != "blocked" || !got.hasCode("current_version_end_of_life") {
			t.Fatalf("beta assessment = %+v, want blocked current_version_end_of_life", got)
		}
	})

	t.Run("cross-provider evaluation is indistinguishable from missing", func(t *testing.T) {
		if got := post(gammaPath, admin, `{}`).Code; got != http.StatusNotFound {
			t.Fatalf("cross-provider evaluation status = %d, want 404", got)
		}
	})

	t.Run("readback obeys tenant scope", func(t *testing.T) {
		assertModuleCount(t, mux, admin, "/api/v1/clusters/"+clClusterAlpha+"/upgrade", "upgrade", 1)
		assertModuleCount(t, mux, viewer, "/api/v1/clusters/"+clClusterAlpha+"/upgrade", "upgrade", 1)
		assertModuleCount(t, mux, viewer, "/api/v1/clusters/"+clClusterBeta+"/upgrade", "upgrade", 0)
		assertModuleCount(t, mux, admin, "/api/v1/clusters/"+clClusterGamma+"/upgrade", "upgrade", 0)
	})

	t.Run("skipping a minor is a stored blocked assessment", func(t *testing.T) {
		rec := post(alphaPath, admin, `{"target_version":"1.39"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("skip evaluation status = %d, want 201: %s", rec.Code, rec.Body.String())
		}
		got := decodeAssessment(rec)
		if got.Status != "blocked" || !got.hasCode("target_skips_minor_version") {
			t.Fatalf("skip assessment = %+v, want blocked target_skips_minor_version", got)
		}
		var alphaCount int
		if err := super.QueryRow(`SELECT count(*) FROM upgrade_readiness WHERE cluster_id = $1`, clClusterAlpha).Scan(&alphaCount); err != nil {
			t.Fatal(err)
		}
		if alphaCount != 2 {
			t.Fatalf("alpha assessments = %d, want default + skip target", alphaCount)
		}
	})
}
