package upgrade

import (
	"testing"
	"time"
)

func testDate(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 12, 0, 0, 0, time.UTC)
}

func hasCode(assessment Assessment, code string) bool {
	for _, finding := range assessment.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestEvaluateReadyForSupportedNextMinor(t *testing.T) {
	assessment := Evaluate(DefaultCatalog(), Input{
		CurrentVersion: "v1.37.4",
		Kubelets:       []KubeletInput{{Name: "node-1", Version: "v1.37.4"}, {Name: "node-2", Version: "v1.36.8"}},
		EvaluatedAt:    testDate(2026, 12, 31),
	})
	if assessment.Status != "ready" {
		t.Fatalf("status = %q, want ready (findings %+v)", assessment.Status, assessment.Findings)
	}
	if assessment.CurrentVersion != "1.37.4" || assessment.TargetVersion != "1.38.0" {
		t.Fatalf("versions = %q -> %q, want 1.37.4 -> 1.38.0", assessment.CurrentVersion, assessment.TargetVersion)
	}
	if len(assessment.Findings) != 0 {
		t.Fatalf("ready assessment has findings: %+v", assessment.Findings)
	}
	if assessment.Evidence.CurrentStatus != "supported" || assessment.Evidence.TargetStatus != "supported" {
		t.Fatalf("evidence statuses = %q/%q, want supported/supported", assessment.Evidence.CurrentStatus, assessment.Evidence.TargetStatus)
	}
	if len(assessment.Evidence.KubeletMinorVersions) != 2 {
		t.Fatalf("kubelet minors = %v, want [1.36 1.37]", assessment.Evidence.KubeletMinorVersions)
	}
	if len(assessment.Evidence.UnverifiedPrerequisites) == 0 || len(assessment.Evidence.Limitations) == 0 {
		t.Fatal("ready assessment must still publish unverified prerequisites and limitations")
	}
}

func TestEvaluateAcceptsProviderVersionSuffixes(t *testing.T) {
	assessment := Evaluate(DefaultCatalog(), Input{
		CurrentVersion: "v1.37.4+k3s1",
		Kubelets:       []KubeletInput{{Name: "node-1", Version: "v1.36.8-eks-1234567"}},
		EvaluatedAt:    testDate(2026, 12, 31),
	})
	if assessment.Status != "ready" || assessment.CurrentVersion != "1.37.4" {
		t.Fatalf("status/current = %q/%q, want ready/1.37.4 (%+v)", assessment.Status, assessment.CurrentVersion, assessment.Findings)
	}
}

func TestEvaluateWarnings(t *testing.T) {
	tests := []struct {
		name     string
		input    Input
		wantCode string
	}{
		{name: "current patch not latest", input: Input{CurrentVersion: "1.37.3", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.37.3"}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "current_patch_not_latest"},
		{name: "current in maintenance", input: Input{CurrentVersion: "1.35.12", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.35.12"}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "current_version_in_maintenance"},
		{name: "target patch not latest", input: Input{CurrentVersion: "1.36.8", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.36.8"}}, RequestedTarget: "1.37.2", EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "target_patch_not_latest"},
		{name: "kubelet version missing", input: Input{CurrentVersion: "1.37.4", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.37.4"}, {Name: "node-2", Version: ""}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "kubelet_version_missing"},
		{name: "removed APIs crossed", input: Input{CurrentVersion: "1.31.14", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.31.14"}}, EvaluatedAt: testDate(2025, 10, 1)}, wantCode: "removed_api_compatibility_not_assessed"},
		{name: "dataset review due", input: Input{CurrentVersion: "1.38.0", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.38.0"}}, EvaluatedAt: testDate(2027, 5, 1)}, wantCode: "compatibility_data_review_due"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assessment := Evaluate(DefaultCatalog(), test.input)
			if assessment.Status != "warning" {
				t.Fatalf("status = %q, want warning (findings %+v)", assessment.Status, assessment.Findings)
			}
			if !hasCode(assessment, test.wantCode) {
				t.Fatalf("findings %+v missing code %q", assessment.Findings, test.wantCode)
			}
		})
	}
}

func TestEvaluateBlocked(t *testing.T) {
	tests := []struct {
		name     string
		input    Input
		wantCode string
	}{
		{name: "current end of life", input: Input{CurrentVersion: "1.34.13", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.34.13"}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "current_version_end_of_life"},
		{name: "target skips a minor", input: Input{CurrentVersion: "1.37.4", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.37.4"}}, RequestedTarget: "1.39", EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "target_skips_minor_version"},
		{name: "kubelet too old for target", input: Input{CurrentVersion: "1.37.4", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.34.0"}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "kubelet_too_old_for_target"},
		{name: "kubelet newer than apiserver", input: Input{CurrentVersion: "1.37.4", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.38.0"}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "kubelet_newer_than_apiserver"},
		{name: "target not newer", input: Input{CurrentVersion: "1.37.4", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.37.4"}}, RequestedTarget: "1.37.4", EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "target_not_newer"},
		{name: "target older than current", input: Input{CurrentVersion: "1.37.4", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.37.4"}}, RequestedTarget: "1.36", EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "target_older_than_current"},
		{name: "current newer than catalog", input: Input{CurrentVersion: "1.39.0", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.39.0"}}, EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "current_version_newer_than_catalog"},
		{name: "target end of life", input: Input{CurrentVersion: "1.33.13", Kubelets: []KubeletInput{{Name: "node-1", Version: "1.33.13"}}, RequestedTarget: "1.34", EvaluatedAt: testDate(2026, 12, 31)}, wantCode: "target_version_end_of_life"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assessment := Evaluate(DefaultCatalog(), test.input)
			if assessment.Status != "blocked" {
				t.Fatalf("status = %q, want blocked (findings %+v)", assessment.Status, assessment.Findings)
			}
			if !hasCode(assessment, test.wantCode) {
				t.Fatalf("findings %+v missing code %q", assessment.Findings, test.wantCode)
			}
		})
	}
}

func TestEvaluateUnknownWithoutServerVersion(t *testing.T) {
	assessment := Evaluate(DefaultCatalog(), Input{
		Kubelets:    []KubeletInput{{Name: "node-1", Version: "1.37.4"}},
		EvaluatedAt: testDate(2026, 12, 31),
	})
	if assessment.Status != "unknown" {
		t.Fatalf("status = %q, want unknown", assessment.Status)
	}
	if !hasCode(assessment, "server_version_missing") {
		t.Fatalf("findings %+v missing server_version_missing", assessment.Findings)
	}
	if assessment.TargetVersion != "" {
		t.Fatalf("target = %q, want empty", assessment.TargetVersion)
	}
	if assessment.Evidence.KubeletVersionsKnown != 1 {
		t.Fatalf("known kubelets = %d, want 1", assessment.Evidence.KubeletVersionsKnown)
	}
}

func TestParseVersionForms(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{raw: "v1.37.4", want: "1.37.4"},
		{raw: "1.38.0", want: "1.38.0"},
		{raw: "v1.30.0+k3s1", want: "1.30.0"},
		{raw: "v1.31.2-eks-abcdef", want: "1.31.2"},
	}
	for _, test := range valid {
		parsed, err := ParseVersion(test.raw)
		if err != nil {
			t.Errorf("ParseVersion(%q): %v", test.raw, err)
			continue
		}
		if parsed.Normalized() != test.want {
			t.Errorf("ParseVersion(%q).Normalized() = %q, want %q", test.raw, parsed.Normalized(), test.want)
		}
	}
	for _, raw := range []string{"", "1.37", "v1", "latest", "1.37.x", "v1.37.4/beta"} {
		if _, err := ParseVersion(raw); err == nil {
			t.Errorf("ParseVersion(%q) unexpectedly succeeded", raw)
		}
	}
	if err := ValidateTargetRequest("1.38"); err != nil {
		t.Errorf("ValidateTargetRequest(1.38): %v", err)
	}
	if err := ValidateTargetRequest("v1.38.1"); err != nil {
		t.Errorf("ValidateTargetRequest(v1.38.1): %v", err)
	}
	if err := ValidateTargetRequest("banana"); err == nil {
		t.Error("ValidateTargetRequest(banana) unexpectedly succeeded")
	}
}

func TestCatalogStatusTransitions(t *testing.T) {
	catalog := DefaultCatalog()
	release, ok := catalog.ReleaseForMinor("1.35")
	if !ok {
		t.Fatal("catalog missing 1.35")
	}
	if got := release.StatusAt(testDate(2026, 12, 27)); got != "supported" {
		t.Errorf("1.35 on 2026-12-27 = %q, want supported", got)
	}
	if got := release.StatusAt(testDate(2026, 12, 28)); got != "maintenance" {
		t.Errorf("1.35 on 2026-12-28 = %q, want maintenance", got)
	}
	if got := release.StatusAt(testDate(2027, 2, 28)); got != "maintenance" {
		t.Errorf("1.35 on its EOL date = %q, want maintenance (inclusive)", got)
	}
	if got := release.StatusAt(testDate(2027, 3, 1)); got != "end-of-life" {
		t.Errorf("1.35 after EOL = %q, want end-of-life", got)
	}
	latest, found := catalog.LatestMinorKey()
	if !found || latest != minorKey(1, 38) {
		t.Errorf("latest minor key = %d/%v, want 1.38", latest, found)
	}
}
