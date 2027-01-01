package upgrade

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Finding severities. Status derivation: any blocker => blocked,
// else any warning => warning, else ready. A missing or
// unparseable current version yields status "unknown" instead.
const (
	SeverityBlocker = "blocker"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Finding is one explainable rule outcome.
type Finding struct {
	Code     string         `json:"code"`
	Severity string         `json:"severity"`
	Title    string         `json:"title"`
	Detail   string         `json:"detail"`
	Evidence map[string]any `json:"evidence"`
}

// KubeletInput is one node's kubelet version evidence.
type KubeletInput struct {
	Name    string
	Version string
}

// Input is the deterministic evaluation input: the collected API
// server version, per-node kubelet versions, an optional requested
// candidate target ("1.38" or "1.38.0"; empty selects the next
// minor), and the snapshot collection time used as the evaluation
// instant so results are reproducible for a given snapshot.
type Input struct {
	CurrentVersion  string
	Kubelets        []KubeletInput
	RequestedTarget string
	EvaluatedAt     time.Time
	CollectionID    string
}

// Evidence is the structured, stored explanation behind an
// assessment. Limitations and unverified prerequisites are part of
// the evidence on every assessment: the collector does not gather
// the data needed to verify them, so they are never silently
// assumed to pass.
type Evidence struct {
	EvaluatedAt             time.Time `json:"evaluated_at"`
	SnapshotCollectedAt     time.Time `json:"snapshot_collected_at"`
	CollectionID            string    `json:"collection_id,omitempty"`
	CurrentMinor            string    `json:"current_minor,omitempty"`
	CurrentStatus           string    `json:"current_status,omitempty"`
	TargetMinor             string    `json:"target_minor,omitempty"`
	TargetStatus            string    `json:"target_status,omitempty"`
	KubeletNodeCount        int       `json:"kubelet_node_count"`
	KubeletVersionsKnown    int       `json:"kubelet_versions_known"`
	KubeletMinorVersions    []string  `json:"kubelet_minor_versions"`
	DatasetVersion          string    `json:"dataset_version"`
	DatasetRetrievedAt      time.Time `json:"dataset_retrieved_at"`
	DatasetReviewBy         time.Time `json:"dataset_review_by"`
	UnverifiedPrerequisites []string  `json:"unverified_prerequisites"`
	Limitations             []string  `json:"limitations"`
	Sources                 []Source  `json:"sources"`
}

// Assessment is the deterministic result for one snapshot and
// candidate target.
type Assessment struct {
	Status         string    `json:"status"`
	CurrentVersion string    `json:"current_version"`
	TargetVersion  string    `json:"target_version"`
	Findings       []Finding `json:"findings"`
	Evidence       Evidence  `json:"evidence"`
	DatasetVersion string    `json:"dataset_version"`
}

var unverifiedPrerequisites = []string{
	"kube-proxy, kube-controller-manager, kube-scheduler and cloud-controller-manager versions are not collected; verify them against the version skew policy before upgrading.",
	"Admission webhook (ValidatingWebhookConfiguration/MutatingWebhookConfiguration) compatibility with the target API server is not collected; verify webhook handlers accept new resource versions and fields.",
	"Provider-specific version availability, add-on compatibility and maintenance constraints are not collected; confirm the target version is offered for this cluster.",
	"etcd version and upgrade ordering for the deployment tool in use are not collected.",
	"kubectl versions used by operators are not collected; kubectl must stay within one minor version of the API server.",
}

var assessmentLimitations = []string{
	"This assessment uses only the API server version and per-node kubelet versions from the collected snapshot.",
	"Workload API usage is not inventoried by the collector, so compatibility with APIs removed in the target release cannot be verified from collected evidence.",
}

// Evaluate assesses one snapshot against the catalog. The same
// input always produces the same assessment: findings are emitted
// in a fixed rule order and all collections are sorted.
func Evaluate(catalog Catalog, input Input) Assessment {
	evaluatedAt := input.EvaluatedAt
	if evaluatedAt.IsZero() {
		evaluatedAt = catalog.RetrievedAt
	}
	evidence := Evidence{
		EvaluatedAt:             evaluatedAt,
		SnapshotCollectedAt:     evaluatedAt,
		CollectionID:            input.CollectionID,
		KubeletMinorVersions:    []string{},
		DatasetVersion:          catalog.Version,
		DatasetRetrievedAt:      catalog.RetrievedAt,
		DatasetReviewBy:         catalog.ReviewBy,
		UnverifiedPrerequisites: append([]string{}, unverifiedPrerequisites...),
		Limitations:             append([]string{}, assessmentLimitations...),
		Sources:                 append([]Source{}, catalog.Sources...),
	}
	assessment := Assessment{
		CurrentVersion: strings.TrimSpace(input.CurrentVersion),
		Findings:       []Finding{},
		Evidence:       evidence,
		DatasetVersion: catalog.Version,
	}
	add := func(code, severity, title, detail string, findingEvidence map[string]any) {
		if findingEvidence == nil {
			findingEvidence = map[string]any{}
		}
		assessment.Findings = append(assessment.Findings, Finding{
			Code: code, Severity: severity, Title: title, Detail: detail, Evidence: findingEvidence,
		})
	}

	// Kubelet evidence summary (counts and known minors) is
	// computed up front so it is present on every outcome.
	kubelets := append([]KubeletInput{}, input.Kubelets...)
	sort.Slice(kubelets, func(i, j int) bool { return kubelets[i].Name < kubelets[j].Name })
	assessment.Evidence.KubeletNodeCount = len(kubelets)

	current, err := ParseVersion(input.CurrentVersion)
	if err != nil {
		code := "server_version_missing"
		title := "API server version missing"
		detail := "The collected snapshot has no API server version, so upgrade readiness cannot be assessed. Re-collect with a collector that reports the /version gitVersion."
		if strings.TrimSpace(input.CurrentVersion) != "" {
			code = "server_version_unparseable"
			title = "API server version unparseable"
			detail = "The collected API server version is not a recognisable x.y.z Kubernetes version, so upgrade readiness cannot be assessed."
		}
		add(code, SeverityBlocker, title, detail, map[string]any{
			"server_version": strings.TrimSpace(input.CurrentVersion),
		})
		unknownKubeletEvidence(&assessment, kubelets)
		assessment.Status = "unknown"
		return assessment
	}
	assessment.CurrentVersion = current.Normalized()
	assessment.Evidence.CurrentMinor = current.MinorString()
	currentKey := current.MinorKey()
	latestKey, catalogHasLatest := catalog.LatestMinorKey()

	currentRelease, currentKnown := catalog.ReleaseForMinor(current.MinorString())
	if current.Major != 1 {
		add("unsupported_major_version", SeverityBlocker, "Unsupported Kubernetes major version",
			"Only Kubernetes major version 1 is assessed; version lifecycle and skew rules for this major version are not in the catalog.",
			map[string]any{"current_minor": current.MinorString()})
	} else if !currentKnown {
		if catalogHasLatest && currentKey > latestKey {
			add("current_version_newer_than_catalog", SeverityBlocker, "Current version is newer than the compatibility catalog",
				"The collected API server minor is newer than every release in the embedded catalog. Refresh the catalog before relying on this assessment.",
				map[string]any{"current_minor": current.MinorString(), "catalog_version": catalog.Version})
		} else {
			add("current_version_unsupported", SeverityBlocker, "Current version is not in the supported catalog",
				"The collected API server minor is not a supported or catalogued Kubernetes release, so it cannot be treated as a supported starting point.",
				map[string]any{"current_minor": current.MinorString()})
		}
	} else {
		status := currentRelease.StatusAt(evaluatedAt)
		assessment.Evidence.CurrentStatus = status
		switch status {
		case "end-of-life":
			add("current_version_end_of_life", SeverityBlocker, "Current version is end of life",
				"The collected API server minor reached its upstream end-of-life date and no longer receives security or bug fixes. Upgrade before planning further dependent work.",
				map[string]any{"current_minor": current.MinorString(), "end_of_life": currentRelease.EndOfLife})
		case "maintenance":
			add("current_version_in_maintenance", SeverityWarning, "Current version is in maintenance mode",
				"The collected API server minor is in upstream maintenance mode: only critical security fixes are accepted. Plan an upgrade to a fully supported minor.",
				map[string]any{"current_minor": current.MinorString(), "maintenance_begins": currentRelease.MaintenanceBegins, "end_of_life": currentRelease.EndOfLife})
		}
		if status != "end-of-life" {
			if latestPatch, patchErr := patchNumber(currentRelease.LatestPatch); patchErr == nil {
				if current.Patch < latestPatch {
					add("current_patch_not_latest", SeverityWarning, "Current patch is not the latest for its minor",
						"Upstream recommends running the most recent patch of the current minor before upgrading, to benefit from regression and bug fixes.",
						map[string]any{"current_version": current.Normalized(), "latest_patch": currentRelease.LatestPatch})
				} else if current.Patch > latestPatch {
					add("current_patch_newer_than_catalog", SeverityWarning, "Current patch is newer than the catalog knows",
						"The collected patch version is newer than the latest patch recorded in the embedded catalog; the catalog may need refreshing.",
						map[string]any{"current_version": current.Normalized(), "catalog_latest_patch": currentRelease.LatestPatch})
				}
			}
		}
	}

	// Candidate target selection. Default: the next minor.
	// Requested: the named minor/patch, subject to the upstream
	// rule that kube-apiserver must not skip minor versions.
	var requested *TargetRequest
	if strings.TrimSpace(input.RequestedTarget) != "" {
		parsed, parseErr := ParseTargetRequest(input.RequestedTarget)
		if parseErr != nil {
			add("invalid_target_version", SeverityBlocker, "Requested target version is invalid",
				"The requested candidate target is not a recognisable Kubernetes minor or full version.",
				map[string]any{"requested_target": strings.TrimSpace(input.RequestedTarget)})
		} else {
			requested = &parsed
		}
	}
	targetMajor, targetMinor, targetPatch := current.Major, 0, 0
	hasTarget := false
	targetPatchSpecified := false
	if requested != nil {
		switch {
		case requested.Major != 1 || requested.Major != current.Major:
			add("unsupported_target_major", SeverityBlocker, "Requested target major version is unsupported",
				"Only Kubernetes major version 1 targets are assessed.",
				map[string]any{"requested_target": strings.TrimSpace(input.RequestedTarget)})
		case minorKey(requested.Major, requested.Minor) == currentKey:
			hasTarget = true
			targetMinor = requested.Minor
			if requested.HasPatch {
				targetPatch = requested.Patch
				targetPatchSpecified = true
				if requested.Patch <= current.Patch {
					add("target_not_newer", SeverityBlocker, "Requested target is not newer than the current version",
						"A patch target within the current minor must be a newer patch than the collected API server version.",
						map[string]any{"current_version": current.Normalized(), "requested_target": strings.TrimSpace(input.RequestedTarget)})
				}
			}
		case minorKey(requested.Major, requested.Minor) < currentKey:
			add("target_older_than_current", SeverityBlocker, "Requested target is older than the current version",
				"Downgrade targets are not an assessed upgrade path.",
				map[string]any{"current_minor": current.MinorString(), "requested_target": strings.TrimSpace(input.RequestedTarget)})
		case minorKey(requested.Major, requested.Minor) > currentKey+1:
			add("target_skips_minor_version", SeverityBlocker, "Requested target skips a minor version",
				"kube-apiserver must not skip minor versions when upgrading, even in single-instance clusters. Upgrade one minor at a time.",
				map[string]any{"current_minor": current.MinorString(), "requested_target": strings.TrimSpace(input.RequestedTarget)})
		default:
			hasTarget = true
			targetMinor = requested.Minor
			if requested.HasPatch {
				targetPatch = requested.Patch
				targetPatchSpecified = true
			}
		}
	} else if strings.TrimSpace(input.RequestedTarget) == "" && current.Major == 1 {
		if catalogHasLatest && currentKey == latestKey {
			hasTarget = true
			targetMinor = current.Minor
			if currentKnown {
				if latestPatch, patchErr := patchNumber(currentRelease.LatestPatch); patchErr == nil {
					targetPatch = latestPatch
				}
			}
			add("already_latest_known_minor", SeverityWarning, "Already on the latest known minor version",
				"The collected API server is already on the newest minor in the compatibility catalog; the candidate is the latest patch of the current minor and no minor upgrade is available to assess.",
				map[string]any{"current_minor": current.MinorString(), "catalog_version": catalog.Version})
		} else if !catalogHasLatest || currentKey < latestKey {
			hasTarget = true
			targetMinor = current.Minor + 1
		}
	}

	targetKnown := false
	var targetRelease Release
	if hasTarget {
		targetMinorString := fmt.Sprintf("%d.%d", targetMajor, targetMinor)
		assessment.Evidence.TargetMinor = targetMinorString
		targetRelease, targetKnown = catalog.ReleaseForMinor(targetMinorString)
		if !targetKnown {
			if catalogHasLatest && minorKey(targetMajor, targetMinor) > latestKey {
				add("target_newer_than_catalog", SeverityBlocker, "Target version is newer than the compatibility catalog",
					"The candidate target minor is newer than every release in the embedded catalog. Refresh the catalog before relying on this assessment.",
					map[string]any{"target_minor": targetMinorString, "catalog_version": catalog.Version})
			} else {
				add("target_unsupported", SeverityBlocker, "Target version is not in the supported catalog",
					"The candidate target minor is not a supported or catalogued Kubernetes release.",
					map[string]any{"target_minor": targetMinorString})
			}
		} else {
			status := targetRelease.StatusAt(evaluatedAt)
			assessment.Evidence.TargetStatus = status
			latestPatch, patchErr := patchNumber(targetRelease.LatestPatch)
			if patchErr == nil {
				if !targetPatchSpecified {
					targetPatch = latestPatch
				} else if targetPatch < latestPatch {
					add("target_patch_not_latest", SeverityWarning, "Target patch is not the latest for its minor",
						"Upstream recommends upgrading components to the most recent patch version of the target minor.",
						map[string]any{"target_minor": targetMinorString, "requested_patch": targetPatch, "latest_patch": targetRelease.LatestPatch})
				} else if targetPatch > latestPatch {
					add("target_patch_newer_than_catalog", SeverityWarning, "Target patch is newer than the catalog knows",
						"The requested patch is newer than the latest patch recorded in the embedded catalog; verify it exists and refresh the catalog.",
						map[string]any{"target_minor": targetMinorString, "requested_patch": targetPatch, "catalog_latest_patch": targetRelease.LatestPatch})
				}
				if requested != nil && !targetPatchSpecified && minorKey(targetMajor, targetMinor) == currentKey && targetPatch <= current.Patch {
					add("target_not_newer", SeverityBlocker, "Candidate target is not newer than the current version",
						"The candidate resolves to the current minor at a patch that is not newer than the collected API server version, so there is no upgrade to assess.",
						map[string]any{"current_version": current.Normalized(), "target_minor": targetMinorString})
				}
			}
			switch status {
			case "end-of-life":
				add("target_version_end_of_life", SeverityBlocker, "Target version is end of life",
					"The candidate target minor reached its upstream end-of-life date and no longer receives security or bug fixes. Choose a supported target.",
					map[string]any{"target_minor": targetMinorString, "end_of_life": targetRelease.EndOfLife})
			case "maintenance":
				add("target_in_maintenance", SeverityWarning, "Target version is in maintenance mode",
					"The candidate target minor is in upstream maintenance mode and will reach end of life on the recorded date. Prefer a fully supported target when the upgrade path allows it.",
					map[string]any{"target_minor": targetMinorString, "maintenance_begins": targetRelease.MaintenanceBegins, "end_of_life": targetRelease.EndOfLife})
			}
			assessment.TargetVersion = fmt.Sprintf("%d.%d.%d", targetMajor, targetMinor, targetPatch)
		}
	}

	// Kubelet version skew, from the official version skew
	// policy: a kubelet must never be newer than the API server
	// and may be up to three minor versions older than the
	// target API server (two when the kubelet itself is older
	// than 1.25).
	if hasTarget && targetKnown {
		applyKubeletRules(&assessment, add, kubelets, current, minorKey(targetMajor, targetMinor))
	}

	// APIs removed between the current and target minors cannot
	// be assessed from collected evidence (the collector does
	// not inventory those objects), so crossing a removal
	// release is a warning to inventory workloads first — never
	// a silent pass.
	if hasTarget && targetKnown {
		var crossed []string
		for _, removed := range catalog.RemovedAPIs {
			removedKey, err := parseMinorKey(removed.RemovedInMinor)
			if err != nil {
				continue
			}
			if removedKey > currentKey && removedKey <= minorKey(targetMajor, targetMinor) {
				crossed = append(crossed, fmt.Sprintf("%s (%s) removed in %s", removed.APIVersion, strings.Join(removed.Kinds, ", "), removed.RemovedInMinor))
			}
		}
		if len(crossed) > 0 {
			sort.Strings(crossed)
			add("removed_api_compatibility_not_assessed", SeverityWarning, "Removed APIs in the upgrade path cannot be assessed from collected evidence",
				"The upgrade path crosses a Kubernetes release that stopped serving deprecated API versions. The collector does not inventory those objects, so workload API compatibility must be verified separately before upgrading.",
				map[string]any{"removed_apis": crossed})
		}
	}

	if evaluatedAt.After(catalog.ReviewBy) {
		add("compatibility_data_review_due", SeverityWarning, "Compatibility data is due for review",
			"The embedded compatibility catalog has passed its review-by date. Supported-version and patch data may be stale; refresh the catalog before relying on this assessment.",
			map[string]any{"catalog_version": catalog.Version, "review_by": catalog.ReviewBy.Format(time.RFC3339)})
	}

	assessment.Status = "ready"
	for _, finding := range assessment.Findings {
		if finding.Severity == SeverityBlocker {
			assessment.Status = "blocked"
			break
		}
		if finding.Severity == SeverityWarning {
			assessment.Status = "warning"
		}
	}
	return assessment
}

func unknownKubeletEvidence(assessment *Assessment, kubelets []KubeletInput) {
	known := 0
	minorSet := map[int]string{}
	for _, kubelet := range kubelets {
		if parsed, err := ParseVersion(kubelet.Version); err == nil {
			known++
			minorSet[parsed.MinorKey()] = parsed.MinorString()
		}
	}
	assessment.Evidence.KubeletVersionsKnown = known
	assessment.Evidence.KubeletMinorVersions = sortedMinorStrings(minorSet)
}

func applyKubeletRules(assessment *Assessment, add func(string, string, string, string, map[string]any), kubelets []KubeletInput, current Version, targetKey int) {
	var newerThanCurrent, tooOld, unknownNames, invalidNames []string
	minorSet := map[int]string{}
	known := 0
	for _, kubelet := range kubelets {
		name := kubelet.Name
		if strings.TrimSpace(kubelet.Version) == "" {
			unknownNames = append(unknownNames, name)
			continue
		}
		parsed, err := ParseVersion(kubelet.Version)
		if err != nil {
			invalidNames = append(invalidNames, name)
			continue
		}
		known++
		minorSet[parsed.MinorKey()] = parsed.MinorString()
		if parsed.MinorKey() > current.MinorKey() {
			newerThanCurrent = append(newerThanCurrent, name)
		}
		allowedLag := 3
		if parsed.Major == 1 && parsed.Minor < 25 {
			allowedLag = 2
		}
		if parsed.MinorKey() < targetKey-allowedLag {
			tooOld = append(tooOld, name)
		}
	}
	assessment.Evidence.KubeletVersionsKnown = known
	assessment.Evidence.KubeletMinorVersions = sortedMinorStrings(minorSet)

	if len(newerThanCurrent) > 0 {
		sort.Strings(newerThanCurrent)
		add("kubelet_newer_than_apiserver", SeverityBlocker, "A kubelet is newer than the API server",
			"Version skew policy: kubelet must not be newer than kube-apiserver. Upgrade the API server before those node kubelets, or downgrade the kubelets through the supported path.",
			map[string]any{"nodes": sampleNames(newerThanCurrent), "node_count": len(newerThanCurrent), "current_minor": current.MinorString()})
	}
	if len(tooOld) > 0 {
		sort.Strings(tooOld)
		add("kubelet_too_old_for_target", SeverityBlocker, "A kubelet is too old for the target API server",
			"Version skew policy: kubelet may be at most three minor versions older than kube-apiserver (two for kubelet older than 1.25). Upgrade those node kubelets before upgrading the control plane.",
			map[string]any{"nodes": sampleNames(tooOld), "node_count": len(tooOld), "target_minor": assessment.Evidence.TargetMinor})
	}
	if len(invalidNames) > 0 {
		sort.Strings(invalidNames)
		add("kubelet_version_unparseable", SeverityBlocker, "A node kubelet version is unparseable",
			"The collected kubelet version is not a recognisable x.y.z Kubernetes version, so version skew cannot be verified for that node.",
			map[string]any{"nodes": sampleNames(invalidNames), "node_count": len(invalidNames)})
	}
	if len(unknownNames) > 0 {
		sort.Strings(unknownNames)
		add("kubelet_version_missing", SeverityWarning, "Kubelet version missing for some nodes",
			"The collector snapshot does not report a kubelet version for every node, so kubelet version skew cannot be fully verified. Re-collect with a collector that reports node kubelet versions.",
			map[string]any{"nodes": sampleNames(unknownNames), "node_count": len(unknownNames)})
	}
}

func sampleNames(names []string) []string {
	if len(names) <= 10 {
		return append([]string{}, names...)
	}
	return append([]string{}, names[:10]...)
}

func sortedMinorStrings(minorSet map[int]string) []string {
	keys := make([]int, 0, len(minorSet))
	for key := range minorSet {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, minorSet[key])
	}
	return values
}
