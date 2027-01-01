# KubeService Report

Production-oriented, multi-tenant Kubernetes operations & reliability SaaS for
managed Kubernetes providers: one tenant-safe place to see the health,
configuration integrity, upgrade readiness, security posture and remediation
status of every customer cluster — with read-only, least-privilege collection
and no collection of Secret contents by default.

> Status: **in development; no product module is complete**. The repo has
> identity-verification foundations, OIDC PKCE/server-session scaffolding,
> tenant-scoped module API/schema surfaces, and an in-progress secure
> collector-to-PostgreSQL health pipeline on the Phase 4 branch. A production
> IdP remains unselected, and drift/upgrade/security analysis and
> reporting/remediation workflows are not implemented. See
> `docs/roadmap/MASTER_IMPLEMENTATION_PLAN.md`.

## Modules (all mandatory)
1. Multi-cluster health dashboard
2. Configuration drift detection
3. Kubernetes upgrade readiness checks
4. Security and reliability checks
5. Customer health reports and remediation tracking

## Repository layout
| Path | Purpose |
|---|---|
| `app/` | Next.js + TypeScript dashboard (frontend foundation issue) |
| `services/api/` | Go REST API (backend foundation issue) |
| `services/collector/` | Go per-cluster read-only collector |
| `deploy/helm/`, `deploy/docker/` | Helm chart / Docker groundwork (KUB-7) |
| `.github/workflows/` | CI workflows (KUB-6) |
| `docs/` | Project state, research mirrors, dev docs |
| `scripts/` | Developer utilities, e.g. structure check |

## Development
Run the local foundations at zero cost (Windows 11 + Docker Desktop):

```powershell
.\scripts\dev.ps1    # PostgreSQL + Go API + AWS Emulator + Next.js :3000
.\scripts\stop.ps1   # stop everything (add -Volumes to wipe local DB data)
```

The collector is intentionally opt-in: start it with
`docker compose --profile collector up -d --build collector` only after
creating the external Kubernetes token/CA and KubeService credential files
documented in `services/collector/README.md`.

Full guide — prerequisites, health checks, emulator limitations (Cognito
V2_0 custom claims are dropped by the emulator; auth is tested with signed
test fixtures instead) and troubleshooting: `docs/local-development.md`.
Linux/macOS: `./scripts/dev.sh` / `./scripts/stop.sh`.

```bash
cp .env.example .env   # local only; never commit .env
./scripts/check-structure.sh   # scaffold/structure test (KUB-5)
```
Frontend, backend, database (PostgreSQL), Docker Compose and CI land in their
own small Linear issues (KUB-6 onward); commands are documented in
`docs/PROJECT_STATE.md` as each lands. Free/open-source tools only.

## Documentation & rules
`AGENTS.md` (agent rules) · `MASTER_AGENT_PROMPT.md` (master prompt) ·
`SECURITY.md` (security policy) · `docs/PROJECT_STATE.md` (session recovery).
Product/architecture source of truth: Notion workspace "KubeService Report".
Tracker: Linear project "KubeService Report" (KUB-*).
