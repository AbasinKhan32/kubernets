package main

import (
	"strings"
	"testing"
	"time"
)

func TestRunnerConfigDefaultsAndRejectsInvalidBounds(t *testing.T) {
	for _, name := range []string{
		"COLLECTOR_INTERVAL", "COLLECTOR_TIMEOUT", "COLLECTOR_RETRY_ATTEMPTS",
		"COLLECTOR_RETRY_BASE_DELAY", "COLLECTOR_RETRY_MAX_DELAY", "COLLECTOR_VERSION",
	} {
		t.Setenv(name, "")
	}
	config, err := runnerConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if config.Interval != 5*time.Minute || config.MaxAttempts != 5 || config.Version != "dev" {
		t.Fatalf("default runner config = %+v", config)
	}

	t.Setenv("COLLECTOR_INTERVAL", "1s")
	if _, err := runnerConfigFromEnv(); err == nil {
		t.Fatal("collector accepted an interval below the minimum")
	}
	t.Setenv("COLLECTOR_INTERVAL", "5m")
	t.Setenv("COLLECTOR_RETRY_ATTEMPTS", "9")
	if _, err := runnerConfigFromEnv(); err == nil {
		t.Fatal("collector accepted more than eight delivery attempts")
	}
	t.Setenv("COLLECTOR_RETRY_ATTEMPTS", "")
	t.Setenv("COLLECTOR_VERSION", strings.Repeat("x", 65))
	if _, err := runnerConfigFromEnv(); err == nil {
		t.Fatal("collector accepted an oversized version string")
	}
}
