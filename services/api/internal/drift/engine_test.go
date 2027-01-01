package drift

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

func TestAnalyzeFindsMissingReplicaMismatchAndUnexpectedDeploymentsDeterministically(t *testing.T) {
	baseline := Baseline{Deployments: []DeploymentBaseline{
		{Namespace: "prod", Name: "api", Replicas: 3, Severity: "critical"},
		{Namespace: "prod", Name: "worker", Replicas: 2},
		{Namespace: "prod", Name: "gone", Replicas: 1},
	}}
	snapshot := testSnapshot(
		contract.Deployment{Namespace: "prod", Name: "api", Desired: 2},
		contract.Deployment{Namespace: "prod", Name: "extra", Desired: 4},
	)

	first, err := Analyze(baseline, snapshot, 7)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Analyze(baseline, snapshot, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("analysis changed between identical inputs: %#v != %#v", first, second)
	}
	if len(first) != 4 {
		t.Fatalf("got %d findings, want two missing, one replica mismatch, and one unexpected", len(first))
	}
	wantKeys := []string{
		"Deployment/prod/api/replicas",
		"Deployment/prod/extra/unexpected",
		"Deployment/prod/gone/missing",
		"Deployment/prod/worker/missing",
	}
	for i, finding := range first {
		if finding.Key != wantKeys[i] || finding.BaselineRevision != 7 {
			t.Errorf("finding %d = %+v, want key %q and revision 7", i, finding, wantKeys[i])
		}
		if !json.Valid(finding.Expected) || !json.Valid(finding.Observed) {
			t.Errorf("finding %q has invalid evidence", finding.Key)
		}
	}
	if first[0].Severity != "critical" || first[1].Severity != "warning" {
		t.Fatalf("severity rules not applied: %+v", first)
	}
	normalized, err := NormalizeBaseline(Baseline{Deployments: []DeploymentBaseline{
		{Namespace: "prod", Name: "worker"},
		{Namespace: "prod", Name: "api"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Deployments[0].Name != "api" || normalized.Deployments[0].Severity != "warning" {
		t.Fatalf("baseline normalization = %+v, want sorted entries with default severity", normalized)
	}
}

func TestAnalyzeProducesNoFindingsForMatchingBaseline(t *testing.T) {
	findings, err := Analyze(
		Baseline{Deployments: []DeploymentBaseline{{Namespace: "prod", Name: "api", Replicas: 2}}},
		testSnapshot(contract.Deployment{Namespace: "prod", Name: "api", Desired: 2}),
		1,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("got findings for a matching baseline: %+v", findings)
	}
}

func TestNormalizeBaselineRejectsInvalidOrDuplicateResources(t *testing.T) {
	tests := []struct {
		name     string
		baseline Baseline
	}{
		{name: "negative replicas", baseline: Baseline{Deployments: []DeploymentBaseline{{Namespace: "prod", Name: "api", Replicas: -1}}}},
		{name: "invalid severity", baseline: Baseline{Deployments: []DeploymentBaseline{{Namespace: "prod", Name: "api", Severity: "fatal"}}}},
		{name: "invalid resource name", baseline: Baseline{Deployments: []DeploymentBaseline{{Namespace: "prod", Name: "API"}}}},
		{name: "duplicate resource", baseline: Baseline{Deployments: []DeploymentBaseline{
			{Namespace: "prod", Name: "api"},
			{Namespace: "prod", Name: "api"},
		}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NormalizeBaseline(test.baseline); err == nil {
				t.Fatal("invalid baseline was accepted")
			}
		})
	}
}

func testSnapshot(deployments ...contract.Deployment) contract.Snapshot {
	return contract.Snapshot{Deployments: deployments}
}
