package upgrade

import (
	"time"
)

// Release is one upstream Kubernetes minor release series: the
// latest patch known to the catalog and its lifecycle dates.
type Release struct {
	Minor             string `json:"minor"`
	LatestPatch       string `json:"latest_patch"`
	MaintenanceBegins string `json:"maintenance_begins,omitempty"`
	EndOfLife         string `json:"end_of_life"`
}

// StatusAt classifies a release series on a given date using the
// upstream support model: standard support, then a two-month
// maintenance mode (critical fixes only), then end of life. Dates
// are inclusive: a series is supported through its end-of-life
// date and enters maintenance on its maintenance start date.
func (r Release) StatusAt(at time.Time) string {
	day := dateOnly(at)
	endOfLife, err := parseDate(r.EndOfLife)
	if err != nil || day.After(endOfLife) {
		return "end-of-life"
	}
	if r.MaintenanceBegins != "" {
		if begins, err := parseDate(r.MaintenanceBegins); err == nil && !day.Before(begins) {
			return "maintenance"
		}
	}
	return "supported"
}

// RemovedAPI records one deprecated API version that stopped
// being served in a given Kubernetes release, from the official
// Deprecated API Migration Guide.
type RemovedAPI struct {
	RemovedInMinor string   `json:"removed_in_minor"`
	APIVersion     string   `json:"api_version"`
	Kinds          []string `json:"kinds"`
}

// Source is an authoritative upstream reference the catalog was
// derived from, with the date it was retrieved.
type Source struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	RetrievedAt string `json:"retrieved_at"`
}

// Catalog is the versioned compatibility dataset used by the
// evaluator. It is embedded in the binary and replaced by reviewed
// updates; every stored assessment records the catalog version it
// was evaluated against.
type Catalog struct {
	Version     string       `json:"version"`
	RetrievedAt time.Time    `json:"retrieved_at"`
	ReviewBy    time.Time    `json:"review_by"`
	Releases    []Release    `json:"releases"`
	RemovedAPIs []RemovedAPI `json:"removed_apis"`
	Sources     []Source     `json:"sources"`
}

// DefaultCatalog returns the embedded dataset retrieved from the
// official Kubernetes sources on 2026-12-31. Refresh procedure:
// re-check the sources below, update releases/patches/dates and
// removed APIs, bump Version, and set a new ReviewBy date no later
// than the next expected minor release. Assessments evaluated
// after ReviewBy carry a compatibility_data_review_due warning
// until the dataset is refreshed.
func DefaultCatalog() Catalog {
	return Catalog{
		Version:     "2026-12-31.1",
		RetrievedAt: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		ReviewBy:    time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC),
		Releases: []Release{
			{Minor: "1.38", LatestPatch: "1.38.0", MaintenanceBegins: "2027-12-28", EndOfLife: "2028-02-28"},
			{Minor: "1.37", LatestPatch: "1.37.4", MaintenanceBegins: "2027-08-28", EndOfLife: "2027-10-28"},
			{Minor: "1.36", LatestPatch: "1.36.8", MaintenanceBegins: "2027-04-28", EndOfLife: "2027-06-28"},
			{Minor: "1.35", LatestPatch: "1.35.12", MaintenanceBegins: "2026-12-28", EndOfLife: "2027-02-28"},
			{Minor: "1.34", LatestPatch: "1.34.13", EndOfLife: "2026-10-27"},
			{Minor: "1.33", LatestPatch: "1.33.13", EndOfLife: "2026-06-28"},
			{Minor: "1.32", LatestPatch: "1.32.13", EndOfLife: "2026-02-28"},
			{Minor: "1.31", LatestPatch: "1.31.14", EndOfLife: "2025-11-11"},
			{Minor: "1.30", LatestPatch: "1.30.14", EndOfLife: "2025-07-15"},
		},
		RemovedAPIs: []RemovedAPI{
			{RemovedInMinor: "1.32", APIVersion: "flowcontrol.apiserver.k8s.io/v1beta3", Kinds: []string{"FlowSchema", "PriorityLevelConfiguration"}},
			{RemovedInMinor: "1.29", APIVersion: "flowcontrol.apiserver.k8s.io/v1beta2", Kinds: []string{"FlowSchema", "PriorityLevelConfiguration"}},
			{RemovedInMinor: "1.27", APIVersion: "storage.k8s.io/v1beta1", Kinds: []string{"CSIStorageCapacity"}},
			{RemovedInMinor: "1.26", APIVersion: "flowcontrol.apiserver.k8s.io/v1beta1", Kinds: []string{"FlowSchema", "PriorityLevelConfiguration"}},
			{RemovedInMinor: "1.26", APIVersion: "autoscaling/v2beta2", Kinds: []string{"HorizontalPodAutoscaler"}},
			{RemovedInMinor: "1.25", APIVersion: "batch/v1beta1", Kinds: []string{"CronJob"}},
			{RemovedInMinor: "1.25", APIVersion: "discovery.k8s.io/v1beta1", Kinds: []string{"EndpointSlice"}},
			{RemovedInMinor: "1.25", APIVersion: "events.k8s.io/v1beta1", Kinds: []string{"Event"}},
			{RemovedInMinor: "1.25", APIVersion: "autoscaling/v2beta1", Kinds: []string{"HorizontalPodAutoscaler"}},
			{RemovedInMinor: "1.25", APIVersion: "policy/v1beta1", Kinds: []string{"PodDisruptionBudget"}},
			{RemovedInMinor: "1.25", APIVersion: "policy/v1beta1", Kinds: []string{"PodSecurityPolicy"}},
			{RemovedInMinor: "1.25", APIVersion: "node.k8s.io/v1beta1", Kinds: []string{"RuntimeClass"}},
		},
		Sources: []Source{
			{Title: "Kubernetes Releases", URL: "https://kubernetes.io/releases/", RetrievedAt: "2026-12-31"},
			{Title: "Kubernetes Patch Releases", URL: "https://kubernetes.io/releases/patch-releases/", RetrievedAt: "2026-12-31"},
			{Title: "Kubernetes Version Skew Policy", URL: "https://kubernetes.io/releases/version-skew-policy/", RetrievedAt: "2026-12-31"},
			{Title: "Kubernetes Deprecated API Migration Guide", URL: "https://kubernetes.io/docs/reference/using-api/deprecation-guide/", RetrievedAt: "2026-12-31"},
		},
	}
}

// ReleaseForMinor returns the catalog entry for a "major.minor"
// version such as "1.38".
func (c Catalog) ReleaseForMinor(minor string) (Release, bool) {
	for _, release := range c.Releases {
		if release.Minor == minor {
			return release, true
		}
	}
	return Release{}, false
}

// LatestMinorKey returns the ordering key of the newest minor in
// the catalog.
func (c Catalog) LatestMinorKey() (int, bool) {
	latest := 0
	found := false
	for _, release := range c.Releases {
		key, err := parseMinorKey(release.Minor)
		if err != nil {
			continue
		}
		if !found || key > latest {
			latest = key
			found = true
		}
	}
	return latest, found
}

func parseDate(value string) (time.Time, error) {
	return time.Parse("2006-01-02", value)
}

func dateOnly(at time.Time) time.Time {
	utc := at.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}
