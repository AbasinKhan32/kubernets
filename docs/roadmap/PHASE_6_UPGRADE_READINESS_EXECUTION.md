# Phase 6 — Module 3: Kubernetes upgrade readiness (execution specification)

Status: **COMPLETE AND MERGED** in PR #52. Merge commit:
`1addd21707fd7f35bdb4ca77f15ccd7a409c2b3f`. Final PR head:
`1da5bd16447a26223c2bd8b04677a47e3ba6780f`. PR CI run
`53179216804` and post-merge `main` CI run `53179427973` both passed
all nine jobs. Phase 4 live-cluster verification remains NOT VERIFIED
(separate blocker). No cluster of any kind (Minikube/Kind/VM/emulator) was
used: evidence comes from deterministic fixtures, fake Kubernetes API
servers, PostgreSQL 16 integration tests, and GitHub Actions.

## Objective

Assess a candidate Kubernetes upgrade for a cluster against
supported versions, deprecations, prerequisites, and provider
constraints — with explainable, evidence-backed `ready` /
`warning` / `blocked` results (plus `unknown` when the collected
snapshot carries no usable API server version).

## What already existed (audit before implementation)

- `upgrade_readiness` table (migration `000009`): tenant RLS,
  `target_version`, `status IN ('ready','blocked','unknown')`,
  `blockers` JSONB. No current version, findings, evidence,
  dataset provenance, or `warning` status.
- `GET /api/v1/clusters/{id}/upgrade` (`reports.read`): list-only
  read of that table.
- `clusters.kube_version`: a manually seeded, nullable text column
  with no writer in the collector pipeline — not evidence.
- Collector snapshots carried **no server version and no kubelet
  versions**, so readiness could not be assessed from collected
  evidence at all.

## Compatibility data (authoritative sources, dataset)

Embedded, versioned dataset `2026-12-31.1` in
`services/api/internal/upgrade/catalog.go`, retrieved 2026-12-31
from the official Kubernetes documentation:

| Source | URL |
|---|---|
| Kubernetes Releases | https://kubernetes.io/releases/ |
| Kubernetes Patch Releases | https://kubernetes.io/releases/patch-releases/ |
| Kubernetes Version Skew Policy | https://kubernetes.io/releases/version-skew-policy/ |
| Deprecated API Migration Guide | https://kubernetes.io/docs/reference/using-api/deprecation-guide/ |

Facts encoded (no invented rules):

- Actively supported minors at retrieval: **1.38** (latest patch
  1.38.0, EOL 2028-02-28), **1.37** (1.37.4, EOL 2027-10-28),
  **1.36** (1.36.8, EOL 2027-06-28). **1.35** (1.35.12) entered
  maintenance mode 2026-12-28, EOL 2027-02-28. Recent EOL minors
  1.34–1.30 are catalogued so "current version is end of life" is
  explainable.
- Support model: ~12 months standard support, then 2 months
  maintenance mode (critical fixes only), then end of life. Dates
  are inclusive of the EOL date.
- Skew policy: kube-apiserver must not skip minor versions;
  kubelet must not be newer than kube-apiserver and may be up to
  three minors older (two when the kubelet is older than 1.25);
  upstream recommends the latest patch of the current and target
  minors.
- Removed APIs by release (1.25–1.32 per the migration guide).

### Maintenance / refresh

The catalog is embedded in the API binary. To refresh: re-check
the four sources above, update latest patches, lifecycle dates
and removed APIs, bump the dataset version, and set a new
review-by date (current: 2027-03-31, ahead of the next minor
release). Assessments evaluated after the review-by date carry a
`compatibility_data_review_due` warning rather than silently
using stale data.

## Collected evidence (additive snapshot fields)

- `server_version`: kube-apiserver `gitVersion` from the
  read-only `/version` endpoint (best-effort; absent on older
  collectors). The Helm ClusterRole gains only
  `nonResourceURLs: ["/version"]` with `get` — no new resource
  permissions, and Secrets remain unreadable.
- `nodes[].kubelet_version`: `status.nodeInfo.kubeletVersion`
  from the nodes list the collector already reads.

Both fields are optional within snapshot schema version 1;
snapshots without them remain valid and simply produce no upgrade
assessment. Provider suffixes (`+k3s1`, `-eks-…`) are accepted and
compared numerically.

## Evaluation rules (deterministic, in order)

Status derivation: any blocker finding → `blocked`; else any
warning → `warning`; else `ready`. Missing/unparseable server
version → `unknown`.

1. Current-version lifecycle at the snapshot time: end-of-life
   (blocker), maintenance (warning), not catalogued / newer than
   the catalog (blocker), non-latest patch (warning).
2. Candidate selection: default is the next minor at its latest
   catalogued patch. An explicitly requested target must not skip
   a minor (blocker), go backwards (blocker), or be a
   not-newer patch (blocker); a non-latest or unknown target
   patch is a warning. End-of-life/maintenance targets are
   blocker/warning respectively. Already on the newest catalogued
   minor → warning (`already_latest_known_minor`).
3. Kubelet skew against the target: newer than the current API
   server (blocker), more than three minors behind the target
   (blocker; two for kubelet < 1.25), unparseable (blocker),
   missing (warning).
4. Removed APIs crossed between current and target: warning
   (`removed_api_compatibility_not_assessed`) — the collector
   does not inventory those objects, so this is never a silent
   pass.
5. Catalog review-by passed (warning).

Every assessment stores `findings` (code, severity, title,
detail, evidence), the legacy `blockers` subset, and structured
`evidence` (current/target status, kubelet minors, dataset
version/retrieval/review dates, sources), plus
`unverified_prerequisites` and `limitations` (below) on **every**
result, including `ready` ones.

## Explicit non-goals (not verified — never claimed)

The collector does not collect, and Phase 6 does not assess:
workload API usage (CRDs, HPAs, PDBs, FlowSchemas, …) against
removals; kube-proxy / kube-controller-manager / kube-scheduler /
cloud-controller-manager versions; admission webhook
compatibility; etcd version or deployment-tool upgrade ordering;
kubectl versions; node readiness as an upgrade gate; or
provider-specific version availability/add-on constraints. These
are published as unverified prerequisites/limitations in each
assessment and in the dashboard.

## Storage, API, lifecycle

- Migration `000012_upgrade_readiness`: adds `current_version`,
  `dataset_version`, `snapshot_collection_id`,
  `snapshot_collected_at`, `findings`, `evidence`; extends the
  status check with `warning`; unique index on
  (cluster, snapshot, target, dataset) makes re-evaluation of the
  same snapshot idempotent. RLS/grants from `000009` cover the new
  columns. Rollback downgrades `warning` rows to `blocked` to
  restore the `000009` constraint.
- Automatic: every ingested latest snapshot with a server version
  is assessed for the default next-minor candidate in the same
  transaction as snapshot persistence and drift evaluation.
- Manual: `POST /api/v1/clusters/{id}/upgrade/evaluations`
  (provider-admin only, like drift baseline creation) assesses
  the latest snapshot for an optional requested target;
  re-evaluation returns the existing row (200).
- Read: `GET /api/v1/clusters/{id}/upgrade` (`reports.read`)
  returns assessments with findings/evidence/dataset provenance
  and a computed `stale` flag (newer snapshot exists, or latest
  snapshot older than the 15-minute freshness window).
- Dashboard: current → candidate, status, stale badge, findings
  with evidence, unverified prerequisites, dataset version, and
  a provider-admin "Evaluate next minor" action (via the BFF
  proxy allowlist, extended only for this route).

## Acceptance criteria and evidence

- Ready/warning/blocked/unknown outcomes with explainable
  findings — Go engine unit tests over the full rule matrix.
- Supported, maintenance, end-of-life, future-than-catalog, and
  provider-suffix versions — unit tests against the embedded
  catalog as-of dates.
- Stale handling: catalog review-due warning (unit), stale flag
  on readback (integration), legacy snapshots without server
  version produce no assessment (collector integration keeps
  passing; ingestion of versioned snapshots stores an assessment
  in the same transaction).
- Tenant isolation/RBAC: PostgreSQL 16 integration tests —
  provider-admin-only manual evaluation, cross-provider 404,
  customer-viewer read confinement, idempotent re-evaluation,
  blocked stored assessment for minor-skipping targets.
- Migrations 000001–000012 apply, 000012 rollback/reapply, and
  tenant-isolation suite pass in CI; all nine CI jobs on the
  exact PR head.
- Frontend typecheck and production build pass; npm audit clean.

Phase 6 acceptance is **SATISFIED**: PR #52 is reviewed and merged,
all nine CI jobs passed on the exact final head (run `53179216804`), and
all nine post-merge `main` jobs passed (run `53179427973`). Phase 7 was
not started by this execution. Phase 4 live-cluster verification remains
NOT VERIFIED.
