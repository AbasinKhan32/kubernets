package contract

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	SchemaVersion              = 1
	MaxSnapshotBytes           = 1 << 20
	MaxNodes                   = 500
	MaxPods                    = 4000
	MaxDeployments             = 2000
	MaxContainersPerDeployment = 128
	MaxEvents                  = 500
	MaxCollectorVersion        = 64
	MaxEventMessage            = 2048
	MaxImageReferenceLength    = 512
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var containerNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

type Snapshot struct {
	SchemaVersion    int          `json:"schema_version"`
	CollectionID     string       `json:"collection_id"`
	CollectedAt      time.Time    `json:"collected_at"`
	CollectorVersion string       `json:"collector_version"`
	Nodes            []Node       `json:"nodes"`
	Pods             []Pod        `json:"pods"`
	Deployments      []Deployment `json:"deployments"`
	Events           []Event      `json:"events"`
}

type Node struct {
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
}

type Pod struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Phase     string `json:"phase"`
	Ready     bool   `json:"ready"`
	Reason    string `json:"reason,omitempty"`
}

type Deployment struct {
	Namespace      string           `json:"namespace"`
	Name           string           `json:"name"`
	Desired        int32            `json:"desired"`
	Ready          int32            `json:"ready"`
	Available      int32            `json:"available"`
	Updated        int32            `json:"updated"`
	Containers     []ContainerImage `json:"containers,omitempty"`
	InitContainers []ContainerImage `json:"init_containers,omitempty"`
}

type ContainerImage struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

type Event struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	Type      string `json:"type"`
	Count     int32  `json:"count"`
	Message   string `json:"message"`
}

func (s Snapshot) Validate() error {
	if s.SchemaVersion != SchemaVersion {
		return errors.New("unsupported schema version")
	}
	if !uuidPattern.MatchString(s.CollectionID) {
		return errors.New("invalid collection id")
	}
	if s.CollectedAt.IsZero() {
		return errors.New("collection timestamp is required")
	}
	if !validText(s.CollectorVersion, MaxCollectorVersion) {
		return errors.New("invalid collector version")
	}
	if s.Nodes == nil || len(s.Nodes) > MaxNodes ||
		s.Pods == nil || len(s.Pods) > MaxPods ||
		s.Deployments == nil || len(s.Deployments) > MaxDeployments ||
		s.Events == nil || len(s.Events) > MaxEvents {
		return errors.New("snapshot resource limit exceeded")
	}
	for _, node := range s.Nodes {
		if !validText(node.Name, 253) {
			return errors.New("invalid node name")
		}
	}
	for _, pod := range s.Pods {
		if !validText(pod.Namespace, 253) || !validText(pod.Name, 253) ||
			!validOptionalText(pod.Phase, 32) || !validOptionalText(pod.Reason, 128) {
			return errors.New("invalid pod data")
		}
	}
	for _, deployment := range s.Deployments {
		if !validText(deployment.Namespace, 253) || !validText(deployment.Name, 253) ||
			deployment.Desired < 0 || deployment.Ready < 0 ||
			deployment.Available < 0 || deployment.Updated < 0 {
			return errors.New("invalid deployment data")
		}
		if len(deployment.Containers)+len(deployment.InitContainers) > MaxContainersPerDeployment ||
			ValidateContainerImages(deployment.Containers) != nil ||
			ValidateContainerImages(deployment.InitContainers) != nil {
			return errors.New("invalid deployment container images")
		}
	}
	for _, event := range s.Events {
		if !validText(event.Namespace, 253) || !validText(event.Name, 253) ||
			!validOptionalText(event.Reason, 128) || !validText(event.Type, 32) ||
			event.Count < 0 || len(event.Message) > MaxEventMessage {
			return errors.New("invalid event data")
		}
	}
	if rawSnapshotStringBytes(s) > MaxSnapshotBytes {
		return errors.New("snapshot size limit exceeded")
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return errors.New("invalid snapshot encoding")
	}
	if len(encoded) > MaxSnapshotBytes {
		return errors.New("snapshot size limit exceeded")
	}
	return nil
}

func rawSnapshotStringBytes(snapshot Snapshot) int {
	total := len(snapshot.CollectionID) + len(snapshot.CollectorVersion)
	for _, node := range snapshot.Nodes {
		total += len(node.Name)
	}
	for _, pod := range snapshot.Pods {
		total += len(pod.Namespace) + len(pod.Name) + len(pod.Phase) + len(pod.Reason)
	}
	for _, deployment := range snapshot.Deployments {
		total += len(deployment.Namespace) + len(deployment.Name)
		for _, container := range deployment.Containers {
			total += len(container.Name) + len(container.Image)
		}
		for _, container := range deployment.InitContainers {
			total += len(container.Name) + len(container.Image)
		}
	}
	for _, event := range snapshot.Events {
		total += len(event.Namespace) + len(event.Name) + len(event.Reason) +
			len(event.Type) + len(event.Message)
	}
	return total
}

func HealthStatus(s Snapshot) string {
	if len(s.Nodes) == 0 {
		return "unknown"
	}
	for _, node := range s.Nodes {
		if !node.Ready {
			return "degraded"
		}
	}
	for _, pod := range s.Pods {
		if pod.Phase == "Failed" || (pod.Phase != "Succeeded" && !pod.Ready) {
			return "degraded"
		}
	}
	for _, deployment := range s.Deployments {
		if deployment.Available < deployment.Desired {
			return "degraded"
		}
	}
	for _, event := range s.Events {
		if strings.EqualFold(event.Type, "Warning") {
			return "degraded"
		}
	}
	return "healthy"
}

func ValidateContainerImages(images []ContainerImage) error {
	if len(images) > MaxContainersPerDeployment {
		return errors.New("deployment container count exceeds limit")
	}
	seen := make(map[string]struct{}, len(images))
	for _, image := range images {
		if len(image.Name) > 63 || !containerNamePattern.MatchString(image.Name) ||
			!validImageReference(image.Image) {
			return errors.New("invalid deployment container image")
		}
		if _, exists := seen[image.Name]; exists {
			return errors.New("duplicate deployment container name")
		}
		seen[image.Name] = struct{}{}
	}
	return nil
}

func validImageReference(value string) bool {
	if !validText(value, MaxImageReferenceLength) {
		return false
	}
	for _, char := range value {
		if unicode.IsSpace(char) || unicode.IsControl(char) {
			return false
		}
	}
	return true
}

func validText(value string, maxLength int) bool {
	return value != "" && len(value) <= maxLength && strings.TrimSpace(value) == value
}

func validOptionalText(value string, maxLength int) bool {
	return value == "" || validText(value, maxLength)
}

func NewCollectionID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("generate collection id: %w", err)
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(id[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]), nil
}

func IsUUID(value string) bool { return uuidPattern.MatchString(value) }
