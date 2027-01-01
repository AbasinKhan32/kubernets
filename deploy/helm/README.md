# Collector Helm chart

The chart installs the read-only collector. It is disabled by default; enable
it only after preparing an external Kubernetes Secret containing the
cluster-scoped KubeService credential. The chart never accepts a raw
credential value in Helm values or release history.

Example:

```bash
helm upgrade --install kubeservice-collector \
  deploy/helm/kubeservice-collector \
  --set collector.enabled=true \
  --set collector.apiURL=https://api.example.test \
  --set collector.credentialSecret.name=kubeservice-collector-token \
  --set collector.credentialSecret.key=credential
```

The Secret must exist in the release namespace before installation. Its
configured key is mounted read-only and exposed to the collector only as a
file path. Kubernetes API access uses the pod's projected service-account
token and trusted in-cluster CA. When the KubeService API uses a private
CA, set `collector.apiCASecret.name` and its `key` to reference a second
pre-created Secret; it is mounted read-only and never copied into chart
values.

The chart creates a dedicated ServiceAccount, ClusterRole, and
ClusterRoleBinding with only `get`/`list` on core `nodes`, `namespaces`,
`pods`, `events`, and `apps/deployments`. It grants no Secret, ConfigMap,
write, exec, logs, or wildcard access. Cluster-wide list access for namespaced
objects is necessary because the collector inventories all namespaces.
