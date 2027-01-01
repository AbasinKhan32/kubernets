import { createRemoteJWKSet, customFetch } from "jose";

export type OidcSettings = {
  authorizationEndpoint: URL;
  tokenEndpoint: URL;
  issuer: string;
  jwksUri: URL;
  clientId: string;
  redirectUri: string;
  appOrigin: string;
};

const remoteKeySets = new Map<string, ReturnType<typeof createRemoteJWKSet>>();

function isAllowedEndpoint(url: URL): boolean {
  if (url.protocol === "https:") return true;
  return process.env.NODE_ENV !== "production" &&
    url.protocol === "http:" &&
    ["localhost", "127.0.0.1"].includes(url.hostname);
}

export function getOidcSettings(): OidcSettings | null {
  const authorizationEndpoint = process.env.OIDC_AUTHORIZATION_ENDPOINT?.trim();
  const tokenEndpoint = process.env.OIDC_TOKEN_ENDPOINT?.trim();
  const issuer = process.env.OIDC_ISSUER?.trim();
  const jwksUri = process.env.OIDC_JWKS_URI?.trim();
  const clientId = process.env.OIDC_CLIENT_ID?.trim();
  const appBaseUrl = process.env.APP_BASE_URL?.trim() || "http://localhost:3000";
  if (!authorizationEndpoint || !tokenEndpoint || !issuer || !jwksUri || !clientId) return null;

  try {
    const authorizationUrl = new URL(authorizationEndpoint);
    const tokenUrl = new URL(tokenEndpoint);
    const issuerUrl = new URL(issuer);
    const jwksUrl = new URL(jwksUri);
    const appUrl = new URL(appBaseUrl);
    if (!isAllowedEndpoint(authorizationUrl) || !isAllowedEndpoint(tokenUrl)) return null;
    if (!isAllowedEndpoint(issuerUrl) || !isAllowedEndpoint(jwksUrl)) return null;
    if (authorizationUrl.username || authorizationUrl.password || authorizationUrl.hash ||
        tokenUrl.username || tokenUrl.password || tokenUrl.hash ||
        issuerUrl.username || issuerUrl.password || issuerUrl.search || issuerUrl.hash ||
        jwksUrl.username || jwksUrl.password || jwksUrl.search || jwksUrl.hash) return null;
    if (!isAllowedEndpoint(appUrl) || appUrl.pathname !== "/" || appUrl.search || appUrl.hash) return null;
    if (appUrl.username || appUrl.password) return null;

    return {
      authorizationEndpoint: authorizationUrl,
      tokenEndpoint: tokenUrl,
      issuer,
      jwksUri: jwksUrl,
      clientId,
      redirectUri: new URL("/api/auth/callback", appUrl).toString(),
      appOrigin: appUrl.origin,
    };
  } catch {
    return null;
  }
}

export function getOidcJwks(settings: OidcSettings): ReturnType<typeof createRemoteJWKSet> {
  const uri = settings.jwksUri.toString();
  let remoteKeys = remoteKeySets.get(uri);
  if (!remoteKeys) {
    remoteKeys = createRemoteJWKSet(settings.jwksUri, { [customFetch]: fetch });
    remoteKeySets.set(uri, remoteKeys);
  }
  return remoteKeys;
}
