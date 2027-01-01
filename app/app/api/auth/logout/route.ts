import { NextResponse } from "next/server";

export async function POST(request: Request): Promise<NextResponse> {
  const appOrigin = new URL(process.env.APP_BASE_URL || "http://localhost:3000").origin;
  if (request.headers.get("origin") !== appOrigin) {
    return NextResponse.json({ error: "forbidden" }, { status: 403 });
  }

  const response = NextResponse.json({ ok: true }, { headers: { "Cache-Control": "no-store" } });
  for (const name of ["ksr_access_token", "ksr_id_token"]) {
    response.cookies.set(name, "", {
      httpOnly: true,
      sameSite: "lax",
      secure: process.env.NODE_ENV === "production",
      path: "/",
      maxAge: 0,
    });
  }
  return response;
}
