# KubeService Report — Master Implementation Plan

Audit snapshot: 2027-01-01. Remote baseline: `main` at `f9fcc6e`
(PR #41). The current workspace has additional unmerged changes on
`feature/oidc-modules-audit`; these are explicitly identified below and are
not counted as delivered to GitHub or production.

## Status summary

The public repository contains completed engineering, database, token
verification, authorization, tenant transaction, CI, and local-development
foundations. It does **not** contain a production user login, a functioning
collector-to-database pipeline, or complete product modules. The current
workspace adds early API/UI/schema/collector surfaces, but those do not meet
module acceptance criteria yet. Production readiness is **BLOCKED** by the
unselected identity-provider decision, absent real Kubernetes test cluster,
unfinished module behavior, and unconfigured production infrastructure.

Evidence checked: latest `origin/main`, PRs #1–#41 (all merged), no open PRs
or issues returned by `gh`, available remote branches, latest Actions runs
(latest main run 53128136132 succeeded), repository documentation and current
source/tests. GitHub's dedicated branch-protection endpoints returned 404 in
this audit; prior `docs/PROJECT_STATE.md` records eight required checks and
branch protection. No branch protection was changed.

## Phase inventory

### Phase 0 — Product validation and scope

- **Status:** COMPLETE (decision), customer validation remains incomplete.
- **Objective:** validate target provider segment and authorize development.
- **Completed evidence:** KUB-2 records desk research and user approval to
  start; interviews were explicitly waived, not completed.
- **Source:** `docs/market-validation-kub-2.md`, `docs/PROJECT_STATE.md`,
  PR history through #41.
- **Missing:** customer interviews and final pricing validation.
- **Required tests:** evidence/documentation review.
- **Dependencies:** none.
- **Acceptance:** distinguish desk research from user interviews and preserve
  provisional pricing; satisfied for the recorded start decision only.

### Phase 1 — Repository, CI, Docker/Helm, and local development

- **Status:** COMPLETE for foundation; local startup works with environmental
  caveats.
- **Objective:** create repeatable code, build, and local-development
  foundations.
- **Completed evidence:** KUB-5–7, PRs #1–3; local setup PRs #40–41; latest
  Actions run for main succeeded. Windows local stack was started during this
  session; API health returned `ok`, frontend returned HTTP 200, PostgreSQL
  reported healthy. AWS CLI was absent, so emulator Cognito seeding did not
  run.
- **Files:** `.github/workflows/ci.yml`, Dockerfiles, Helm chart,
  `scripts/dev.ps1`, `scripts/dev.sh`, Compose files and local-development
  docs.
- **Current workspace delta:** host PostgreSQL mapping is configurable via
  `POSTGRES_HOST_PORT` (default 55000) to avoid the observed 5432 conflict.
- **Missing:** live kind installation, robust verification on other Windows
  configurations, and AWS-emulator Cognito seeding on this machine.
- **Required tests:** structure, both Compose configs, shell/PowerShell tests,
  Docker builds, Helm lint/template, local startup/stop.
- **Dependencies:** none.
- **Acceptance:** startup and health checks pass on a supported local machine;
  broader Windows/cluster validation remains NEEDS VERIFICATION.

### Phase 2 — Backend, PostgreSQL tenant schema, authentication foundations

- **Status:** PARTIALLY COMPLETE.
- **Objective:** provide verified identities, authorization, tenant-scoped
  database access, and a first read API.
- **Completed evidence:** KUB-8 and follow-ups KUB-37–39; KUB-40–47; KUB-49
  (PR #31). Existing Go and PostgreSQL integration tests exercise JWT
  verification, RBAC, tenant scoping, role boundaries, and clusters listing.
- **Files:** `services/api/internal/{auth,authz,tenanttx,clusters}`,
  `db/migrations/000001`–`000008`, existing PostgreSQL integration suites.
- **Current workspace delta:** migration `000009` adds RLS-protected module
  storage; module API routes and PKCE/BFF UI scaffolding are in PR #42. The
  BFF verifies the ID-token signature, issuer, client audience, age, and nonce
  using the configured issuer JWKS, and sends only the JWT access token to the
  API, whose configured issuer/audience and DB claim mapping remain the
  authority. Route-level tests cover invalid signatures/claims, state/nonce
  failures, token type confusion, PKCE verifier exchange, logout cookie scope,
  HTTPS-only production endpoints, and allowlisted proxy behavior.
  Real-PostgreSQL integration tests exercise health/module routes through
  JWT/RBAC and tenant RLS.
- **Missing:** owner selection/configuration of the IdP, account and role
  provisioning, an end-to-end login against the selected provider, audit
  event wiring (KUB-10), production session/revocation policy, and real
  provider verification.
- **Required tests:** Go unit/integration, PostgreSQL migrations/isolation,
  PKCE/state/nonce callback tests, expired/invalid token cases and session
  handling tests.
- **Dependencies:** owner approval of ADR-0001 identity-provider choice and
  claim issuance/provisioning design.
- **Acceptance:** real test user signs in; signed claims match provisioned DB
  identity; every API enforces auth, role, and tenant boundaries; logout and
  expiration behavior are documented and tested. Not yet met.

### Phase 3 — Frontend foundation and cluster overview

- **Status:** PARTIALLY COMPLETE in current unmerged workspace.
- **Objective:** provide the first real user journey for login and
  tenant-scoped cluster viewing.
- **Completed evidence:** dashboard scaffold existed on main; PR #42 builds a
  cluster list/detail UI and server-side PKCE callback/proxy routes with an
  access-token-only backend session and an automated local-provider route
  integration test.
- **Files:** `app/app/page.tsx`, `app/app/login/`, `app/app/clusters/`,
  `app/app/api/`, `app/lib/oidc-server.ts`.
- **Missing:** selected IdP config, usable provisioned test account, browser
  end-to-end test, robust session refresh/revocation, responsive/accessibility
  review, and full loading/error/empty-state validation.
- **Required tests:** typecheck, production build, frontend unit/e2e tests,
  real-provider sign-in when approved.
- **Dependencies:** Phase 2 acceptance and IdP decision.
- **Acceptance:** user can sign in and only see authorized tenant clusters;
  unauthenticated/expired sessions fail closed. Not yet met.

### Phase 4 — Read-only collector and Module 1: cluster health

- **Status:** PARTIALLY COMPLETE in current unmerged workspace.
- **Objective:** collect operational health safely and render current,
  tenant-scoped cluster health.
- **Completed evidence:** current branch has a Kubernetes HTTP client limited
  to nodes, namespaces, pods, deployments, and events, requires TLS except
  localhost tests, rejects Secret paths, and has tests for untrusted and
  explicitly trusted test CAs. The API health endpoint returns the latest
  snapshot status/time with an explicit no-snapshot fallback, and its route
  and tenant boundaries have PostgreSQL integration coverage.
- **Files:** `services/collector/internal/kube/`, collector command,
  `cluster_health_snapshots`, `services/api/internal/health/`.
- **Missing:** collector scheduling/registration, safe credential delivery,
  retries/backoff and idempotence, API/database persistence, cluster health
  aggregation, RBAC manifests/Helm permissions, version/connection handling,
  and real disposable-cluster tests. Collector currently prints a snapshot;
  it does not persist or transmit it.
- **Required tests:** collector fixture tests, timeout/permission/TLS tests,
  RBAC permission tests, Kubernetes integration test, tenant-scoped API tests.
- **Dependencies:** secure cluster onboarding/credential design.
- **Acceptance:** repeatable read-only collection reaches storage and health
  status is derived from fresh data; no Secret endpoints or writes. Not met.

### Phase 5 — Module 2: configuration drift

- **Status:** NOT STARTED (schema and read endpoint only in current branch).
- **Objective:** compare a defined desired baseline to live supported
  resources and track actionable drift.
- **Files:** `configuration_drift` migration table and `drift` list endpoint
  in current branch.
- **Missing:** baseline ownership/versioning, normalized resource
  representation, comparison algorithm, severity rules, detection lifecycle,
  resolution/reopen behavior, collection pipeline and remediation linkage.
- **Required tests:** deterministic fixtures, drift lifecycle, tenant isolation,
  supported-kind and sensitive-field exclusions.
- **Dependencies:** collector persistence and Module 1 resource inventory.
- **Acceptance:** reproducible drift findings with evidence and tenant-safe
  lifecycle. Not met.

### Phase 6 — Module 3: upgrade readiness

- **Status:** NOT STARTED (schema and read endpoint only in current branch).
- **Objective:** assess candidate Kubernetes upgrades against supported
  versions, deprecations, prerequisites, and provider constraints.
- **Files:** `upgrade_readiness` table and `upgrade` list endpoint in current
  branch.
- **Missing:** supported-version source, compatibility rules, target selection,
  blocker analysis, freshness, scheduled evaluation and report display.
- **Required tests:** version matrix, blocker/ready cases, stale data and
  tenant isolation.
- **Dependencies:** cluster/version collection and maintained compatibility
  source.
- **Acceptance:** explainable readiness result backed by current evidence.
  Not met.

### Phase 7 — Module 4: security and reliability checks

- **Status:** NOT STARTED (schema and read endpoint only in current branch).
- **Objective:** evaluate approved Kubernetes security/reliability controls
  without reading Secret contents.
- **Files:** `security_findings` table and `security` list endpoint in current
  branch.
- **Missing:** reviewed check catalogue, concrete checks, severity/rationale,
  false-positive handling, safe configuration extraction and lifecycle.
- **Required tests:** positive/negative rule fixtures, Secret exclusion,
  tenant isolation, supported Kubernetes versions.
- **Dependencies:** collector data contract and reviewed check catalogue.
- **Acceptance:** findings are explainable, reproducible, read-only and
  tenant-scoped. Not met.

### Phase 8 — Module 5: reports and remediation

- **Status:** NOT STARTED (remediation schema/list endpoint only in current
  branch).
- **Objective:** produce customer health reports and manage remediation work.
- **Files:** `remediation_items` table and `remediation` list endpoint in
  current branch.
- **Missing:** report generation/export/scheduling, create/update workflow,
  status/audit transitions, ownership/assignment, notifications, customer
  access model and cross-module aggregation.
- **Required tests:** lifecycle, authorization, audit, exports and tenant
  boundaries.
- **Dependencies:** stable Modules 1–4 results and audit wiring.
- **Acceptance:** authorized provider/customer can view reports and track
  remediation transitions with an auditable history. Not met.

### Phase 9 — Cross-module security hardening and production delivery

- **Status:** BLOCKED / NOT STARTED.
- **Objective:** production-ready identity, hardened infrastructure,
  observability, backup/recovery, deployment and operational runbooks.
- **Completed evidence:** existing tenant hardening, forced RLS, non-privileged
  DB role, gitleaks, govulncheck and branch-protection history.
- **Missing:** production IdP choice, production MFA setup, deployment target,
  production secrets management, telemetry/alerting, backup/restore drills,
  complete feature acceptance, external security review and production
  approval.
- **Required tests:** all unit/integration/security/build checks, deployment
  dry-run, restore and operational checks.
- **Dependencies:** all preceding phases and explicit production approval.
- **Acceptance:** verified release candidate, every required check green,
  operational recovery evidence, and owner-approved deployment. Not met.

## Current workspace validation record

The current branch (not yet pushed at the time of this audit) passed:

- `bash ./scripts/check-structure.sh`
- `bash ./scripts/tests/test-cognito-parsing.sh` (13 passed)
- `go test ./...` using the Go 1.26 container
- `npm run typecheck` and `npm run build`
- `npm audit --audit-level=high` (0 vulnerabilities)
- `npm run test:auth` (production-mode route integration: signed ID-token
  verification, PKCE/state/nonce, BFF bearer forwarding, HTTPS guards, logout)
- Local PostgreSQL 16 `db/tests/tenant_isolation.sql` including new module
  record scoping/viewer permission assertions (`tenant_isolation: PASS`)
- PostgreSQL 16 apply/rollback/re-apply of migrations 000001–000009, followed
  by tenant isolation and race-enabled Go tenanttx/clusters integration tests
  (including health/module route authorization and RLS).
- Compose config resolution, API/frontend live health checks, and Docker API
  image build.

Not verified in this environment: `govulncheck`, Helm, live Kubernetes
collection, browser sign-in with a real IdP, end-to-end frontend tests,
production deployment, or current GitHub branch-protection API state.

## Execution order and work not to skip

Complete and publish a phase only after its acceptance tests pass. Do not mark
the current database/API/UI/collector stubs as complete modules. First close
the current identity/provider and storage/API test gaps; then implement and
validate collector persistence and Module 1; proceed through Modules 2–5 in
order; finish deployment/operations only after product behavior and explicit
approval. Keep `main` protected and use independent PRs where a phase is
independently verifiable.
