"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

type Identity = {
  subject: string;
  provider_id: string;
  customer_id: string;
  role: string;
};

type Cluster = {
  id: string;
  name: string;
  kube_version: string | null;
  region: string | null;
  status: string;
  customer_id: string | null;
  updated_at: string;
};

export default function Home() {
  const [identity, setIdentity] = useState<Identity | null>(null);
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    void Promise.all([
      fetch("/api/backend/api/v1/me", { cache: "no-store" }),
      fetch("/api/backend/api/v1/clusters", { cache: "no-store" }),
    ])
      .then(async ([meResponse, clustersResponse]) => {
        if (!meResponse.ok || !clustersResponse.ok) {
          throw new Error("The API rejected this session.");
        }
        setIdentity((await meResponse.json()) as Identity);
        const clusterPayload = (await clustersResponse.json()) as { clusters: Cluster[] };
        setClusters(clusterPayload.clusters);
      })
      .catch((cause: unknown) => {
        setError(cause instanceof Error ? cause.message : "Unable to load the dashboard.");
      })
      .finally(() => setLoading(false));
  }, []);

  const logout = () => {
    void fetch("/api/auth/logout", { method: "POST" }).then(() => window.location.assign("/"));
  };

  if (loading) {
    return <main className="shell"><section className="panel">Loading…</section></main>;
  }

  if (!identity) {
    return (
      <main className="shell">
        <section className="topbar">
          <h1>KubeService Report</h1>
        </section>
        <section className="panel">
          <h2>Sign in</h2>
          <p>Authenticate with the configured OIDC provider to view tenant-scoped clusters.</p>
          {error ? <p className="error">{error} If your session expired, sign in again.</p> : null}
          <Link className="button" href="/login">Continue to sign in</Link>
        </section>
      </main>
    );
  }

  return (
    <main className="shell">
      <section className="topbar">
        <h1>KubeService Report</h1>
        <button className="button secondary" type="button" onClick={logout}>Sign out</button>
      </section>

      <section className="panel">
        <p className="muted">Signed in as <strong>{identity.subject}</strong> · {identity.role}</p>
        {error ? <p className="error">{error}</p> : null}
      </section>

      <section className="panel">
        <h2>Clusters</h2>
        {clusters.length === 0 ? (
          <p className="muted">No clusters are visible for this tenant.</p>
        ) : (
          <table className="cluster-table">
            <thead>
              <tr><th>Name</th><th>Status</th><th>Region</th><th>Kubernetes</th></tr>
            </thead>
            <tbody>
              {clusters.map((cluster) => (
                <tr key={cluster.id}>
                  <td><Link href={`/clusters/${cluster.id}`}>{cluster.name}</Link></td>
                  <td>{cluster.status}</td>
                  <td>{cluster.region || "—"}</td>
                  <td>{cluster.kube_version || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </main>
  );
}
