import Link from "next/link";

export default async function LoginPage({
  searchParams,
}: {
  searchParams: Promise<{ error?: string }>;
}) {
  const { error } = await searchParams;
  return (
    <main className="shell">
      <section className="topbar"><h1>KubeService Report</h1></section>
      <section className="panel">
        <h2>Sign in</h2>
        {error ? <p className="error">Sign-in could not be completed ({error}). Verify OIDC configuration and try again.</p> : null}
        <a className="button" href="/api/auth/login">Continue with OIDC</a>
        <p><Link href="/">Back</Link></p>
      </section>
    </main>
  );
}
