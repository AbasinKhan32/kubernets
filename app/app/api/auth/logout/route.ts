import { cookies } from "next/headers";
import { NextResponse } from "next/server";

export async function POST(request: Request): Promise<NextResponse> {
  const appOrigin = new URL(process.env.APP_BASE_URL || "http://localhost:3000").origin;
  if (request.headers.get("origin") !== appOrigin) {
    return NextResponse.json({ error: "forbidden" }, { status: 403 });
  }

  const cookieStore = await cookies();
  cookieStore.delete("ksr_id_token");
  return NextResponse.json({ ok: true }, { headers: { "Cache-Control": "no-store" } });
}
