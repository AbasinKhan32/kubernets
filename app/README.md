# app/ — Next.js dashboard foundation

Current state: **OIDC PKCE and dashboard foundation**. Authorization Code +
PKCE runs through server route handlers; the ID token is held in an HttpOnly,
SameSite cookie and the server proxies an explicit allowlist of API reads.
Copy `app/.env.local.example` to `app/.env.local` to configure OIDC endpoints
and the matching callback URL. A production IdP/claims setup still requires the pending
ADR-0001 owner decision and external configuration.

## Run locally

One-command (from the repo root, Windows): `.\scripts\dev.ps1` starts this
dev server at http://localhost:3000 together with PostgreSQL, the Go API and
the AWS Emulator. See `docs/local-development.md`.

Manually:

```bash
cd app
npm install
npm run dev        # http://localhost:3000
npm run build      # production build check
npm run typecheck  # tsc --noEmit
```

The server-side BFF uses `API_BASE_URL` (default `http://localhost:8080`).
OIDC values are server-only variables documented in `.env.local.example`;
never expose tokens or private configuration through `NEXT_PUBLIC_*`.
