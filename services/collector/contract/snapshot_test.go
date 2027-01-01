package contract

import (
	"strings"
	"testing"
	"time"
)

func TestSnapshotValidationAndServerHealthCalculation(t *testing.T) {
	snapshot := validSnapshot(t)
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	if got := HealthStatus(snapshot); got != "healthy" {
		t.Fatalf("health status = %q, want healthy", got)
	}

	snapshot.Nodes[0].Ready = false
	if got := HealthStatus(snapshot); got != "degraded" {
		t.Fatalf("health status = %q, want degraded", got)
	}
	snapshot.Nodes[0].Ready = true
	snapshot.Events = append(snapshot.Events, Event{Namespace: "default", Name: "warn", Type: "Warning"})
	if got := HealthStatus(snapshot); got != "degraded" {
		t.Fatalf("warning event health status = %q, want degraded", got)
	}
}

func TestEmptyNodeSnapshotIsUnknown(t *testing.T) {
	snapshot := validSnapshot(t)
	snapshot.Nodes = []Node{}
	if got := HealthStatus(snapshot); got != "unknown" {
		t.Fatalf("health status = %q, want unknown", got)
	}
}

func TestSnapshotRejectsUnsupportedSchemaAndOversizedFields(t *testing.T) {
	snapshot := validSnapshot(t)
	snapshot.SchemaVersion++
	if err := snapshot.Validate(); err == nil {
		t.Fatal("unsupported schema version accepted")
	}
	snapshot = validSnapshot(t)
	snapshot.Events = []Event{{
		Namespace: "default",
		Name:      "warning",
		Reason:    "Warning",
		Type:      "Warning",
		Message:   strings.Repeat("x", MaxEventMessage+1),
	}}
	if err := snapshot.Validate(); err == nil {
		t.Fatal("oversized event message accepted")
	}
}

func TestSnapshotValidatesDeploymentContainerImages(t *testing.T) {
	snapshot := validSnapshot(t)
	snapshot.Deployments = []Deployment{{
		Namespace: "default",
		Name:      "api",
		Containers: []ContainerImage{
			{Name: "api", Image: "example/api:v1"},
		},
	}}
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("valid deployment image rejected: %v", err)
	}

	tests := []struct {
		name   string
		images []ContainerImage
	}{
		{name: "invalid container name", images: []ContainerImage{{Name: "Bad_Name", Image: "example/api:v1"}}},
		{name: "empty image", images: []ContainerImage{{Name: "api", Image: " "}}},
		{name: "whitespace in image", images: []ContainerImage{{Name: "api", Image: "example/api:\u00a0v1"}}},
		{name: "oversized image", images: []ContainerImage{{Name: "api", Image: strings.Repeat("a", MaxImageReferenceLength+1)}}},
		{name: "duplicate container name", images: []ContainerImage{
			{Name: "api", Image: "example/api:v1"},
			{Name: "api", Image: "example/api:v2"},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			invalid := validSnapshot(t)
			invalid.Deployments = []Deployment{{Namespace: "default", Name: "api", Containers: test.images}}
			if err := invalid.Validate(); err == nil {
				t.Fatal("invalid container image list was accepted")
			}
		})
	}
}

func TestSnapshotRejectsEncodedPayloadOverSizeLimit(t *testing.T) {
	snapshot := validSnapshot(t)
	snapshot.Deployments = make([]Deployment, MaxDeployments)
	for i := range snapshot.Deployments {
		snapshot.Deployments[i] = Deployment{
			Namespace: "default",
			Name:      "api",
			Containers: []ContainerImage{{
				Name:  "api",
				Image: strings.Repeat("x", MaxImageReferenceLength),
			}},
		}
	}
	if err := snapshot.Validate(); err == nil {
		t.Fatal("snapshot larger than the ingestion size limit was accepted")
	}
}

func TestNewCollectionIDIsRFC4122ShapeAndUnique(t *testing.T) {
	first, err := NewCollectionID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewCollectionID()
	if err != nil {
		t.Fatal(err)
	}
	if !IsUUID(first) || first == second {
		t.Fatalf("generated IDs = %q, %q", first, second)
	}
}

func validSnapshot(t *testing.T) Snapshot {
	t.Helper()
	id, err := NewCollectionID()
	if err != nil {
		t.Fatal(err)
	}
	return Snapshot{
		SchemaVersion:    SchemaVersion,
		CollectionID:     id,
		CollectedAt:      time.Now().UTC(),
		CollectorVersion: "test",
		Nodes:            []Node{{Name: "node-1", Ready: true}},
		Pods:             []Pod{},
		Deployments:      []Deployment{},
		Events:           []Event{},
	}
}
