"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

type Health = {
  cluster_id: string;
  name: string;
  status: string;
  updated_at: string;
  collected_at: string | null;
  has_snapshot: boolean;
  stale: boolean;
  schema_version: number | null;
  collector_version: string | null;
  summary: Record<string, unknown>;
};

type ModuleItem = Record<string, unknown>;

export default function ClusterHealthPage({ params }: { params: Promise<{ id: string }> }) {
  const [id, setId] = useState("");
  const [health, setHealth] = useState<Health | null>(null);
  const [error, setError] = useState("");
  const [moduleData, setModuleData] = useState<Record<string, ModuleItem[]>>({});

  useEffect(() => {
    void params.then((value) => setId(value.id));
  }, [params]);

  useEffect(() => {
    if (!id) return;
    void Promise.all(
      ["health", "drift", "upgrade", "security", "remediation"].map(async (module) => {
        const response = await fetch(`/api/backend/api/v1/clusters/${encodeURIComponent(id)}/${module}`, {
          cache: "no-store",
        });
        if (!response.ok) throw new Error(`${module} data is unavailable.`);
        return [module, await response.json()] as const;
      }),
    )
      .then((results) => {
        const nextModules: Record<string, ModuleItem[]> = {};
        for (const [module, payload] of results) {
          if (module === "health") {
            setHealth(payload as unknown as Health);
          } else {
            const key = module === "upgrade" ? "upgrade" : module;
            const value = (payload as Record<string, ModuleItem[]>)[key] || [];
            nextModules[module] = value;
          }
        }
        setModuleData(nextModules);
      })
      .catch((cause: unknown) => setError(cause instanceof Error ? cause.message : "Unable to load health."));
  }, [id]);

  return (
    <main className="shell">
      <section className="topbar">
        <h1>Cluster health</h1>
        <Link className="button secondary" href="/">Dashboard</Link>
      </section>
      <section className="panel">
        {error ? <p className="error">{error}</p> : null}
        {!health && !error ? <p>Loading…</p> : null}
        {health ? (
          <>
            <h2>{health.name}</h2>
            <p>Status: <strong>{health.status}</strong></p>
            {health.has_snapshot ? (
              <>
                <p className="muted">
                  Collected {new Date(health.collected_at || health.updated_at).toLocaleString()}
                  {health.stale ? " — data is stale" : ""}
                </p>
                <p className="muted">
                  Snapshot schema {health.schema_version ?? "unknown"} · collector {health.collector_version ?? "unknown"}
                </p>
              </>
            ) : (
              <p className="muted">No health snapshot has been received yet; status is unknown.</p>
            )}
            {health.has_snapshot ? (
              <pre>{JSON.stringify(health.summary, null, 2)}</pre>
            ) : null}
          </>
        ) : null}
      </section>
      {[
        ["drift", "Configuration drift"],
        ["upgrade", "Upgrade readiness"],
        ["security", "Security findings"],
        ["remediation", "Remediation tracking"],
      ].map(([key, title]) => (
        <section className="panel" key={key}>
          <h2>{title}</h2>
          {(moduleData[key] || []).length === 0 ? (
            <p className="muted">No {title.toLowerCase()} records have been collected yet.</p>
          ) : (
            <ul>
              {(moduleData[key] || []).map((item, index) => (
                <li key={String(item.id || index)}>
                  {String(item.title || item.resource_name || item.target_version || "Finding")}
                  {item.status ? ` — ${String(item.status)}` : ""}
                  {item.severity ? ` — ${String(item.severity)}` : ""}
                </li>
              ))}
            </ul>
          )}
        </section>
      ))}
    </main>
  );
}
