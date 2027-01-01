export type OidcSettings = {
  authorizationEndpoint: URL;
  tokenEndpoint: URL;
  clientId: string;
  redirectUri: string;
  appOrigin: string;
};

function isAllowedEndpoint(url: URL): boolean {
  return url.protocol === "https:" ||
    (url.protocol === "http:" && ["localhost", "127.0.0.1"].includes(url.hostname));
}

export function getOidcSettings(): OidcSettings | null {
  const authorizationEndpoint = process.env.OIDC_AUTHORIZATION_ENDPOINT?.trim();
  const tokenEndpoint = process.env.OIDC_TOKEN_ENDPOINT?.trim();
  const clientId = process.env.OIDC_CLIENT_ID?.trim();
  const appBaseUrl = process.env.APP_BASE_URL?.trim() || "http://localhost:3000";
  if (!authorizationEndpoint || !tokenEndpoint || !clientId) return null;

  try {
    const authorizationUrl = new URL(authorizationEndpoint);
    const tokenUrl = new URL(tokenEndpoint);
    const appUrl = new URL(appBaseUrl);
    if (!isAllowedEndpoint(authorizationUrl) || !isAllowedEndpoint(tokenUrl)) return null;
    if (!isAllowedEndpoint(appUrl) || appUrl.pathname !== "/" || appUrl.search || appUrl.hash) return null;

    return {
      authorizationEndpoint: authorizationUrl,
      tokenEndpoint: tokenUrl,
      clientId,
      redirectUri: new URL("/api/auth/callback", appUrl).toString(),
      appOrigin: appUrl.origin,
    };
  } catch {
    return null;
  }
}
