# app/ — Next.js dashboard foundation

Current state: **OIDC PKCE and dashboard foundation**. Authorization Code +
PKCE runs through server route handlers. The ID token is used to validate the
OIDC nonce; only the JWT access token is stored in an HttpOnly, SameSite cookie
and proxied to the API.
Copy `app/.env.local.example` to `app/.env.local` to configure OIDC endpoints
and the matching callback URL. Configure `OIDC_ISSUER` and `OIDC_JWKS_URI` to
validate the ID token signature, issuer, audience, age, and nonce. The API's
`OIDC_ISSUER` must match the access token `iss`, and `OIDC_AUDIENCE` must be
present in its `aud`; the token must also carry the tenant/role claims mapped
to a provisioned API user. Provider-specific access-token audience and claim
issuance still require the pending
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
npm run test:auth  # production-mode OIDC route integration tests (includes build)
```

The server-side BFF uses `API_BASE_URL` (default `http://localhost:8080`).
OIDC values are server-only variables documented in `.env.local.example`;
never expose tokens or private configuration through `NEXT_PUBLIC_*`.
