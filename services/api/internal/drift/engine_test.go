package drift

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

func TestAnalyzeFindsMissingReplicaMismatchAndUnexpectedDeploymentsDeterministically(t *testing.T) {
	baseline := Baseline{Deployments: []DeploymentBaseline{
		{Namespace: "prod", Name: "api", Replicas: 3, Severity: "critical",
			Containers: []contract.ContainerImage{{Name: "api", Image: "example/api:v1"}}},
		{Namespace: "prod", Name: "worker", Replicas: 2},
		{Namespace: "prod", Name: "gone", Replicas: 1},
	}}
	snapshot := testSnapshot(
		contract.Deployment{Namespace: "prod", Name: "api", Desired: 2,
			Containers: []contract.ContainerImage{{Name: "api", Image: "example/api:v2"}}},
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
	if len(first) != 5 {
		t.Fatalf("got %d findings, want two missing, one replica mismatch, one image mismatch, and one unexpected", len(first))
	}
	wantKeys := []string{
		"Deployment/prod/api/container/api/image",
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
	if first[0].Severity != "critical" || first[2].Severity != "warning" {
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

func TestAnalyzeFindsContainerImageChangesDeterministically(t *testing.T) {
	baseline := Baseline{Deployments: []DeploymentBaseline{{
		Namespace: "prod",
		Name:      "api",
		Replicas:  2,
		Containers: []contract.ContainerImage{
			{Name: "api", Image: "example/api:v1"},
			{Name: "sidecar", Image: "example/sidecar:v1"},
		},
		InitContainers: []contract.ContainerImage{{Name: "setup", Image: "example/setup:v1"}},
	}}}
	snapshot := testSnapshot(contract.Deployment{
		Namespace: "prod",
		Name:      "api",
		Desired:   2,
		Containers: []contract.ContainerImage{
			{Name: "api", Image: "example/api:v2"},
			{Name: "debug", Image: "example/debug:v1"},
		},
		InitContainers: []contract.ContainerImage{
			{Name: "extra", Image: "example/extra:v1"},
			{Name: "setup", Image: "example/setup:v2"},
		},
	})

	first, err := Analyze(baseline, snapshot, 4)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Analyze(baseline, snapshot, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("image analysis changed between identical inputs: %#v != %#v", first, second)
	}
	wantKeys := []string{
		"Deployment/prod/api/container/api/image",
		"Deployment/prod/api/container/debug/image",
		"Deployment/prod/api/container/sidecar/image",
		"Deployment/prod/api/init-container/extra/image",
		"Deployment/prod/api/init-container/setup/image",
	}
	if len(first) != len(wantKeys) {
		t.Fatalf("got %d image findings, want %d: %+v", len(first), len(wantKeys), first)
	}
	for i, finding := range first {
		if finding.Key != wantKeys[i] || finding.BaselineRevision != 4 ||
			!json.Valid(finding.Expected) || !json.Valid(finding.Observed) {
			t.Errorf("image finding %d = %+v, want key %q with revision and evidence", i, finding, wantKeys[i])
		}
	}
	var expected, observed struct {
		Exists bool   `json:"exists"`
		Image  string `json:"image"`
	}
	if err := json.Unmarshal(first[0].Expected, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(first[0].Observed, &observed); err != nil {
		t.Fatal(err)
	}
	if !expected.Exists || expected.Image != "example/api:v1" ||
		!observed.Exists || observed.Image != "example/api:v2" {
		t.Fatalf("modified image evidence expected=%+v observed=%+v", expected, observed)
	}
	if err := json.Unmarshal(first[1].Expected, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(first[1].Observed, &observed); err != nil {
		t.Fatal(err)
	}
	if expected.Exists || !observed.Exists || observed.Image != "example/debug:v1" {
		t.Fatalf("unexpected container evidence expected=%+v observed=%+v", expected, observed)
	}
	if err := json.Unmarshal(first[2].Expected, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(first[2].Observed, &observed); err != nil {
		t.Fatal(err)
	}
	if !expected.Exists || expected.Image != "example/sidecar:v1" || observed.Exists {
		t.Fatalf("missing container evidence expected=%+v observed=%+v", expected, observed)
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

func TestAnalyzeSkipsImageComparisonForLegacyBaselines(t *testing.T) {
	findings, err := Analyze(
		Baseline{Deployments: []DeploymentBaseline{{Namespace: "prod", Name: "api", Replicas: 2}}},
		testSnapshot(contract.Deployment{
			Namespace: "prod", Name: "api", Desired: 2,
			Containers: []contract.ContainerImage{{Name: "api", Image: "example/api:v1"}},
		}),
		1,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("legacy baseline unexpectedly compared images: %+v", findings)
	}
}

func TestNormalizeBaselineSortsImageListsWithoutMutatingInput(t *testing.T) {
	baseline := Baseline{Deployments: []DeploymentBaseline{{
		Namespace: "prod",
		Name:      "api",
		Containers: []contract.ContainerImage{
			{Name: "z-sidecar", Image: "example/sidecar:v1"},
			{Name: "api", Image: "example/api:v1"},
		},
	}}}

	normalized, err := NormalizeBaseline(baseline)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Deployments[0].Containers[0].Name != "z-sidecar" {
		t.Fatal("baseline normalization mutated the caller's container order")
	}
	if normalized.Deployments[0].Containers[0].Name != "api" {
		t.Fatalf("normalized images are not sorted: %+v", normalized.Deployments[0].Containers)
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
		{name: "duplicate container", baseline: Baseline{Deployments: []DeploymentBaseline{{
			Namespace: "prod", Name: "api", Containers: []contract.ContainerImage{
				{Name: "api", Image: "example/api:v1"},
				{Name: "api", Image: "example/api:v2"},
			},
		}}}},
		{name: "invalid image reference", baseline: Baseline{Deployments: []DeploymentBaseline{{
			Namespace: "prod", Name: "api", Containers: []contract.ContainerImage{
				{Name: "api", Image: "example/api:v1\nAuthorization: secret"},
			},
		}}}},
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
