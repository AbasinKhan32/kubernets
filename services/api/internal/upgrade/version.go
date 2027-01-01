package upgrade

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version is a parsed Kubernetes x.y.z version. Provider suffixes
// (for example +k3s1 or -eks-...) are accepted when parsing but
// are not part of the normalized form: lifecycle and skew rules
// compare only the numeric components.
type Version struct {
	Major int
	Minor int
	Patch int
	Raw   string
}

var (
	versionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)([-+][0-9A-Za-z][0-9A-Za-z._+-]*)?$`)
	targetPattern  = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:\.(0|[1-9][0-9]*))?([-+][0-9A-Za-z][0-9A-Za-z._+-]*)?$`)
)

// ParseVersion parses a full x.y.z Kubernetes version string.
func ParseVersion(value string) (Version, error) {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) > 64 {
		return Version{}, errors.New("version exceeds maximum length")
	}
	match := versionPattern.FindStringSubmatch(trimmed)
	if match == nil {
		return Version{}, fmt.Errorf("invalid Kubernetes version %q", value)
	}
	major, err := strconv.Atoi(match[1])
	if err != nil {
		return Version{}, err
	}
	minor, err := strconv.Atoi(match[2])
	if err != nil {
		return Version{}, err
	}
	patch, err := strconv.Atoi(match[3])
	if err != nil {
		return Version{}, err
	}
	return Version{Major: major, Minor: minor, Patch: patch, Raw: trimmed}, nil
}

// MinorString returns the "major.minor" form, for example "1.38".
func (v Version) MinorString() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// Normalized returns the "major.minor.patch" form without any
// provider suffix, for example "1.38.0".
func (v Version) Normalized() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// MinorKey orders versions by (major, minor); patch and suffixes
// do not participate in lifecycle or skew comparisons.
func (v Version) MinorKey() int {
	return minorKey(v.Major, v.Minor)
}

func minorKey(major, minor int) int {
	return major*1000 + minor
}

func parseMinorKey(minor string) (int, error) {
	target, err := ParseTargetRequest(minor)
	if err != nil {
		return 0, err
	}
	return minorKey(target.Major, target.Minor), nil
}

// TargetRequest is a parsed candidate target: a minor version
// ("1.38") or a full version ("1.38.0").
type TargetRequest struct {
	Major    int
	Minor    int
	Patch    int
	HasPatch bool
}

// ParseTargetRequest parses a candidate target version. A trailing
// provider suffix is tolerated and ignored for comparison.
func ParseTargetRequest(value string) (TargetRequest, error) {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) > 64 {
		return TargetRequest{}, errors.New("target version exceeds maximum length")
	}
	match := targetPattern.FindStringSubmatch(trimmed)
	if match == nil {
		return TargetRequest{}, fmt.Errorf("invalid target version %q", value)
	}
	major, err := strconv.Atoi(match[1])
	if err != nil {
		return TargetRequest{}, err
	}
	minor, err := strconv.Atoi(match[2])
	if err != nil {
		return TargetRequest{}, err
	}
	request := TargetRequest{Major: major, Minor: minor}
	if match[3] != "" {
		patch, err := strconv.Atoi(match[3])
		if err != nil {
			return TargetRequest{}, err
		}
		request.Patch = patch
		request.HasPatch = true
	}
	return request, nil
}

// ValidateTargetRequest reports whether value is a syntactically
// valid candidate target version.
func ValidateTargetRequest(value string) error {
	_, err := ParseTargetRequest(value)
	return err
}

func patchNumber(version string) (int, error) {
	parsed, err := ParseVersion(version)
	if err != nil {
		return 0, err
	}
	return parsed.Patch, nil
}
