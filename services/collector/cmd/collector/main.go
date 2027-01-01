// Command collector is the KubeService Report per-cluster collector
// groundwork (KUB-7). It performs NO cluster access yet: the real
// read-only collector (least-privilege RBAC, no Secret contents)
// lands in the collector issue. This binary only proves the build
// and packaging path.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/hamadalikhan8770/kubernets/services/collector/internal/kube"
)

func main() {
	mode := os.Getenv("COLLECTOR_MODE")
	if mode == "" {
		mode = "groundwork"
	}
	cfg, err := kube.ConfigFromEnv()
	if err != nil {
		fmt.Printf("kubeservice-collector mode=%s (no cluster access configured; read-only by design)\n", mode)
		return
	}
	client, err := kube.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "collector configuration error: %v\n", err)
		os.Exit(1)
	}
	clusterName := os.Getenv("COLLECTOR_CLUSTER_NAME")
	if clusterName == "" {
		clusterName = "configured-cluster"
	}
	snapshot, err := client.Collect(context.Background(), clusterName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "collector collection failed: %v\n", err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(snapshot); err != nil {
		fmt.Fprintf(os.Stderr, "collector encode failed: %v\n", err)
		os.Exit(1)
	}
}
