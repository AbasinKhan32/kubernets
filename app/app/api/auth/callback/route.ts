import { timingSafeEqual } from "node:crypto";
import { cookies } from "next/headers";
import { NextResponse } from "next/server";
import { getOidcSettings } from "@/lib/oidc-server";

type TokenResponse = {
  id_token?: string;
  expires_in?: number;
};

const clearCookie = {
  httpOnly: true,
  sameSite: "lax" as const,
  secure: process.env.NODE_ENV === "production",
  path: "/api/auth/callback",
  maxAge: 0,
};

function redirectToError(settings: ReturnType<typeof getOidcSettings>, reason: string): NextResponse {
  const base = settings?.appOrigin || process.env.APP_BASE_URL || "http://localhost:3000";
  const response = NextResponse.redirect(new URL(`/login?error=${reason}`, base));
  response.cookies.set("ksr_oidc_state", "", clearCookie);
  response.cookies.set("ksr_oidc_verifier", "", clearCookie);
  response.cookies.set("ksr_oidc_nonce", "", clearCookie);
  return response;
}

export async function GET(request: Request): Promise<NextResponse> {
  const settings = getOidcSettings();
  if (!settings) return redirectToError(settings, "not-configured");

  const callbackUrl = new URL(request.url);
  const code = callbackUrl.searchParams.get("code") || "";
  const state = callbackUrl.searchParams.get("state") || "";
  if (callbackUrl.searchParams.has("error") || !code || !state || code.length > 4096 || state.length > 256) {
    return redirectToError(settings, "callback");
  }

  const cookieStore = await cookies();
  const savedState = cookieStore.get("ksr_oidc_state")?.value || "";
  const savedNonce = cookieStore.get("ksr_oidc_nonce")?.value || "";
  const verifier = cookieStore.get("ksr_oidc_verifier")?.value || "";
  const expected = Buffer.from(savedState);
  const received = Buffer.from(state);
  if (!savedState || expected.length !== received.length || !timingSafeEqual(expected, received) ||
      !savedNonce || !verifier) {
    return redirectToError(settings, "callback");
  }

  const tokenBody = new URLSearchParams({
    grant_type: "authorization_code",
    client_id: settings.clientId,
    code,
    redirect_uri: settings.redirectUri,
    code_verifier: verifier,
  });

  let tokenResponse: Response;
  try {
    tokenResponse = await fetch(settings.tokenEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: tokenBody,
      cache: "no-store",
      signal: AbortSignal.timeout(10000),
    });
  } catch {
    return redirectToError(settings, "exchange");
  }
  if (!tokenResponse.ok) return redirectToError(settings, "exchange");

  let tokens: TokenResponse;
  try {
    tokens = (await tokenResponse.json()) as TokenResponse;
  } catch {
    return redirectToError(settings, "exchange");
  }
  if (!tokens.id_token || tokens.id_token.length > 16384 ||
      !/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(tokens.id_token)) {
    return redirectToError(settings, "exchange");
  }
  try {
    const payload = JSON.parse(Buffer.from(tokens.id_token.split(".")[1], "base64url").toString("utf8")) as {
      nonce?: string;
    };
    const actualNonce = Buffer.from(payload.nonce || "");
    const expectedNonce = Buffer.from(savedNonce);
    if (actualNonce.length !== expectedNonce.length || !timingSafeEqual(actualNonce, expectedNonce)) {
      return redirectToError(settings, "callback");
    }
  } catch {
    return redirectToError(settings, "callback");
  }

  const maxAge = Number.isFinite(tokens.expires_in)
    ? Math.max(1, Math.min(3600, Math.trunc(tokens.expires_in || 300)))
    : 300;
  const response = NextResponse.redirect(new URL("/", settings.appOrigin));
  response.cookies.set("ksr_id_token", tokens.id_token, {
    httpOnly: true,
    sameSite: "lax",
    secure: process.env.NODE_ENV === "production",
    path: "/",
    maxAge,
  });
  response.cookies.set("ksr_oidc_state", "", clearCookie);
  response.cookies.set("ksr_oidc_verifier", "", clearCookie);
  response.cookies.set("ksr_oidc_nonce", "", clearCookie);
  return response;
}
