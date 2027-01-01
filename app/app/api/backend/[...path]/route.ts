import { cookies } from "next/headers";
import { NextResponse } from "next/server";

const clusterIDPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const moduleNames = new Set(["health", "drift", "upgrade", "security", "remediation"]);

function allowedApiPath(parts: string[]): string | null {
  if (parts.length === 3 && parts[0] === "api" && parts[1] === "v1" && parts[2] === "me") {
    return "/api/v1/me";
  }
  if (parts.length === 3 && parts[0] === "api" && parts[1] === "v1" && parts[2] === "clusters") {
    return "/api/v1/clusters";
  }
  if (parts.length === 5 && parts[0] === "api" && parts[1] === "v1" &&
      parts[2] === "clusters" && clusterIDPattern.test(parts[3]) && moduleNames.has(parts[4])) {
    return `/api/v1/clusters/${parts[3]}/${parts[4]}`;
  }
  return null;
}

export async function GET(
  _request: Request,
  context: { params: Promise<{ path: string[] }> },
): Promise<Response> {
  const { path } = await context.params;
  const apiPath = allowedApiPath(path);
  if (!apiPath) return NextResponse.json({ error: "not_found" }, { status: 404 });

  const token = (await cookies()).get("ksr_access_token")?.value;
  if (!token) return NextResponse.json({ error: "unauthorized" }, { status: 401 });

  const apiBase = process.env.API_BASE_URL || "http://localhost:8080";
  let apiUrl: URL;
  try {
    const apiBaseUrl = new URL(apiBase);
    if (!["http:", "https:"].includes(apiBaseUrl.protocol)) throw new Error("invalid protocol");
    if (process.env.NODE_ENV === "production" && apiBaseUrl.protocol !== "https:") {
      throw new Error("production API_BASE_URL must use HTTPS");
    }
    if (apiBaseUrl.username || apiBaseUrl.password || apiBaseUrl.search || apiBaseUrl.hash) {
      throw new Error("API_BASE_URL must not contain credentials or query components");
    }
    apiUrl = new URL(apiPath, apiBaseUrl);
  } catch {
    return NextResponse.json({ error: "service_unavailable" }, { status: 503 });
  }

  let upstream: Response;
  try {
    upstream = await fetch(apiUrl, {
      headers: { Authorization: `Bearer ${token}`, Accept: "application/json" },
      cache: "no-store",
      signal: AbortSignal.timeout(10000),
    });
  } catch {
    return NextResponse.json({ error: "service_unavailable" }, { status: 503 });
  }

  return new Response(upstream.body, {
    status: upstream.status,
    headers: {
      "Content-Type": upstream.headers.get("Content-Type") || "application/json",
      "Cache-Control": "no-store",
    },
  });
}
