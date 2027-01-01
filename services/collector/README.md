# services/collector/ — Go collector
Per-cluster READ-ONLY collector: least-privilege Kubernetes RBAC and no
Secret API paths. The collector reads nodes, namespaces, pods, deployments,
and events only.

Configure with:

- `KUBERNETES_API_URL`
- `KUBERNETES_BEARER_TOKEN`
- `KUBERNETES_CA_FILE` (optional)
- `COLLECTOR_CLUSTER_NAME` (optional display name)
