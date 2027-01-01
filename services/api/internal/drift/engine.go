package drift

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

const MaxBaselineDeployments = contract.MaxDeployments

var (
	kubernetesLabelPattern     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	kubernetesSubdomainPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	severities                 = map[string]bool{"info": true, "warning": true, "critical": true}
)

type Baseline struct {
	Deployments []DeploymentBaseline `json:"deployments"`
}

type DeploymentBaseline struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas"`
	Severity  string `json:"severity,omitempty"`
}

type Finding struct {
	Key              string          `json:"finding_key"`
	ResourceKind     string          `json:"resource_kind"`
	Namespace        string          `json:"resource_namespace"`
	Name             string          `json:"resource_name"`
	Severity         string          `json:"severity"`
	Message          string          `json:"message"`
	BaselineRevision int64           `json:"baseline_revision"`
	Expected         json.RawMessage `json:"expected"`
	Observed         json.RawMessage `json:"observed"`
}

func NormalizeBaseline(baseline Baseline) (Baseline, error) {
	if baseline.Deployments == nil || len(baseline.Deployments) > MaxBaselineDeployments {
		return Baseline{}, errors.New("invalid baseline deployment count")
	}
	normalized := Baseline{Deployments: append([]DeploymentBaseline(nil), baseline.Deployments...)}
	for i := range normalized.Deployments {
		item := &normalized.Deployments[i]
		if !validNamespace(item.Namespace) || !validDeploymentName(item.Name) ||
			item.Replicas < 0 || (item.Severity != "" && !severities[item.Severity]) {
			return Baseline{}, errors.New("invalid deployment baseline")
		}
		if item.Severity == "" {
			item.Severity = "warning"
		}
	}
	sort.Slice(normalized.Deployments, func(i, j int) bool {
		left, right := normalized.Deployments[i], normalized.Deployments[j]
		if left.Namespace != right.Namespace {
			return left.Namespace < right.Namespace
		}
		return left.Name < right.Name
	})
	for i := 1; i < len(normalized.Deployments); i++ {
		previous, current := normalized.Deployments[i-1], normalized.Deployments[i]
		if previous.Namespace == current.Namespace && previous.Name == current.Name {
			return Baseline{}, errors.New("duplicate deployment baseline")
		}
	}
	return normalized, nil
}

func Analyze(baseline Baseline, snapshot contract.Snapshot, revision int64) ([]Finding, error) {
	normalized, err := NormalizeBaseline(baseline)
	if err != nil {
		return nil, err
	}
	observed := make(map[string]contract.Deployment, len(snapshot.Deployments))
	for _, deployment := range snapshot.Deployments {
		if !validNamespace(deployment.Namespace) || !validDeploymentName(deployment.Name) {
			return nil, errors.New("snapshot contains invalid deployment identity")
		}
		key := resourceKey(deployment.Namespace, deployment.Name)
		if _, exists := observed[key]; exists {
			return nil, errors.New("snapshot contains duplicate deployment identity")
		}
		observed[key] = deployment
	}

	findings := make([]Finding, 0)
	expectedKeys := make(map[string]bool, len(normalized.Deployments))
	for _, expected := range normalized.Deployments {
		resource := resourceKey(expected.Namespace, expected.Name)
		expectedKeys[resource] = true
		actual, exists := observed[resource]
		if !exists {
			findings = append(findings, newFinding(
				resource+"/missing", expected, revision,
				fmt.Sprintf("Deployment %s/%s is missing; the baseline expects %d replicas.", expected.Namespace, expected.Name, expected.Replicas),
				map[string]int32{"replicas": expected.Replicas},
				map[string]bool{"exists": false},
			))
			continue
		}
		if actual.Desired != expected.Replicas {
			findings = append(findings, newFinding(
				resource+"/replicas", expected, revision,
				fmt.Sprintf("Deployment %s/%s requests %d replicas; the baseline expects %d.", expected.Namespace, expected.Name, actual.Desired, expected.Replicas),
				map[string]int32{"replicas": expected.Replicas},
				map[string]int32{"replicas": actual.Desired},
			))
		}
	}

	for _, actual := range snapshot.Deployments {
		resource := resourceKey(actual.Namespace, actual.Name)
		if expectedKeys[resource] {
			continue
		}
		expected := DeploymentBaseline{Namespace: actual.Namespace, Name: actual.Name, Severity: "warning"}
		findings = append(findings, newFinding(
			resource+"/unexpected", expected, revision,
			fmt.Sprintf("Deployment %s/%s is not present in the configuration baseline.", actual.Namespace, actual.Name),
			map[string]bool{"managed": true},
			map[string]int32{"replicas": actual.Desired},
		))
	}

	sort.Slice(findings, func(i, j int) bool { return findings[i].Key < findings[j].Key })
	return findings, nil
}

func newFinding(key string, baseline DeploymentBaseline, revision int64, message string, expected, observed any) Finding {
	expectedJSON, _ := json.Marshal(expected)
	observedJSON, _ := json.Marshal(observed)
	return Finding{
		Key:              "Deployment/" + key,
		ResourceKind:     "Deployment",
		Namespace:        baseline.Namespace,
		Name:             baseline.Name,
		Severity:         baseline.Severity,
		Message:          message,
		BaselineRevision: revision,
		Expected:         expectedJSON,
		Observed:         observedJSON,
	}
}

func resourceKey(namespace, name string) string {
	return namespace + "/" + name
}

func validNamespace(value string) bool {
	return len(value) > 0 && len(value) <= 63 && kubernetesLabelPattern.MatchString(value)
}

func validDeploymentName(value string) bool {
	if len(value) == 0 || len(value) > 253 || !kubernetesSubdomainPattern.MatchString(value) {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) > 63 {
			return false
		}
	}
	return true
}
