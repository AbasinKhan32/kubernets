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

type DriftBaseline = {
  id: string;
  revision: number;
  created_at: string;
  deployments: {
    namespace: string;
    name: string;
    replicas: number;
    severity: string;
    containers?: { name: string; image: string; env_names?: string[] | null }[] | null;
    labels?: Record<string, string> | null;
  }[];
};

type UpgradeFinding =
  | string
  | { code?: string; severity?: string; title?: string; detail?: string };

type UpgradeAssessment = {
  id: string;
  current_version?: string;
  target_version?: string;
  status: string;
  findings?: UpgradeFinding[];
  blockers?: unknown;
  evidence?: {
    current_status?: string;
    target_status?: string;
    kubelet_minor_versions?: string[];
    unverified_prerequisites?: string[];
    limitations?: string[];
  };
  dataset_version?: string;
  evaluated_at: string;
  snapshot_collected_at?: string | null;
  stale?: boolean;
};

function upgradeFindingText(finding: UpgradeFinding): string {
  if (typeof finding === "string") return finding;
  const severity = finding.severity ? `${finding.severity} — ` : "";
  const title = finding.title || finding.code || "Finding";
  return `${severity}${title}${finding.detail ? `: ${finding.detail}` : ""}`;
}

function isSnapshotDeployment(
  value: unknown,
): value is { namespace: string; name: string; desired: number; containers?: unknown; labels?: unknown } {
  if (typeof value !== "object" || value === null) return false;
  const item = value as Record<string, unknown>;
  return typeof item.namespace === "string" &&
    typeof item.name === "string" &&
    typeof item.desired === "number" &&
    Number.isInteger(item.desired) &&
    item.desired >= 0;
}

// The snapshot carries only non-sensitive configuration metadata
// (container images, env var NAMES, labels). Malformed optional
// sections are left unmanaged (omitted) instead of failing the
// whole baseline seed; the API still validates strictly.
function snapshotContainers(value: unknown): { name: string; image: string; env_names?: string[] }[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const containers: { name: string; image: string; env_names?: string[] }[] = [];
  for (const entry of value) {
    if (typeof entry !== "object" || entry === null) return undefined;
    const container = entry as Record<string, unknown>;
    if (typeof container.name !== "string" || typeof container.image !== "string") return undefined;
    const envNames = Array.isArray(container.env_names)
      ? container.env_names.filter((item): item is string => typeof item === "string")
      : undefined;
    containers.push({
      name: container.name,
      image: container.image,
      ...(envNames ? { env_names: envNames } : {}),
    });
  }
  return containers;
}

function snapshotLabels(value: unknown): Record<string, string> | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return undefined;
  const labels: Record<string, string> = {};
  for (const [key, labelValue] of Object.entries(value)) {
    if (typeof labelValue !== "string") return undefined;
    labels[key] = labelValue;
  }
  return labels;
}

export default function ClusterHealthPage({ params }: { params: Promise<{ id: string }> }) {
  const [id, setId] = useState("");
  const [health, setHealth] = useState<Health | null>(null);
  const [error, setError] = useState("");
  const [moduleData, setModuleData] = useState<Record<string, ModuleItem[]>>({});
  const [baseline, setBaseline] = useState<DriftBaseline | null>(null);
  const [isProviderAdmin, setIsProviderAdmin] = useState(false);
  const [savingBaseline, setSavingBaseline] = useState(false);
  const [baselineError, setBaselineError] = useState("");
  const [upgradeAssessments, setUpgradeAssessments] = useState<UpgradeAssessment[]>([]);
  const [evaluatingUpgrade, setEvaluatingUpgrade] = useState(false);
  const [upgradeError, setUpgradeError] = useState("");

  useEffect(() => {
    void params.then((value) => setId(value.id));
  }, [params]);

  useEffect(() => {
    if (!id) return;
    void Promise.all([
      Promise.all(
        ["health", "drift", "upgrade", "security", "remediation"].map(async (module) => {
          const response = await fetch(`/api/backend/api/v1/clusters/${encodeURIComponent(id)}/${module}`, {
            cache: "no-store",
          });
          if (!response.ok) throw new Error(`${module} data is unavailable.`);
          return [module, await response.json()] as const;
        }),
      ),
      fetch(`/api/backend/api/v1/clusters/${encodeURIComponent(id)}/drift-baselines`, {
        cache: "no-store",
      }).then(async (response) => {
        if (!response.ok) throw new Error("Drift baseline data is unavailable.");
        return (await response.json()) as { baseline: DriftBaseline | null };
      }),
      fetch("/api/backend/api/v1/me", { cache: "no-store" }).then(async (response) => {
        if (!response.ok) return false;
        const identity = (await response.json()) as { role?: string };
        return identity.role === "provider_admin";
      }),
    ])
      .then(([results, baselineResponse, providerAdmin]) => {
        const nextModules: Record<string, ModuleItem[]> = {};
        for (const [module, payload] of results) {
          if (module === "health") {
            setHealth(payload as unknown as Health);
          } else {
            const key = module === "upgrade" ? "upgrade" : module;
            const value = (payload as Record<string, ModuleItem[]>)[key] || [];
            nextModules[module] = value;
            if (module === "upgrade") {
              setUpgradeAssessments(value as unknown as UpgradeAssessment[]);
            }
          }
        }
        setModuleData(nextModules);
        setBaseline(baselineResponse.baseline);
        setIsProviderAdmin(providerAdmin);
      })
      .catch((cause: unknown) => setError(cause instanceof Error ? cause.message : "Unable to load health."));
  }, [id]);

  async function saveBaselineFromSnapshot() {
    if (!health?.has_snapshot || !Array.isArray(health.summary.deployments)) {
      setBaselineError("A collector snapshot with Deployment inventory is required.");
      return;
    }
    const observed = health.summary.deployments;
    if (!observed.every(isSnapshotDeployment)) {
      setBaselineError("The collector snapshot contains invalid Deployment data.");
      return;
    }
    setSavingBaseline(true);
    setBaselineError("");
    try {
      const response = await fetch(`/api/backend/api/v1/clusters/${encodeURIComponent(id)}/drift-baselines`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          deployments: observed.map((deployment) => {
            const baselineDeployment: Record<string, unknown> = {
              namespace: deployment.namespace,
              name: deployment.name,
              replicas: deployment.desired,
            };
            const containers = snapshotContainers(deployment.containers);
            if (containers) baselineDeployment.containers = containers;
            const labels = snapshotLabels(deployment.labels);
            if (labels) baselineDeployment.labels = labels;
            return baselineDeployment;
          }),
        }),
      });
      const payload = (await response.json()) as { baseline?: DriftBaseline; error?: string };
      if (!response.ok || !payload.baseline) {
        throw new Error(payload.error || "Unable to save the configuration baseline.");
      }
      setBaseline(payload.baseline);
    } catch (cause: unknown) {
      setBaselineError(cause instanceof Error ? cause.message : "Unable to save the configuration baseline.");
    } finally {
      setSavingBaseline(false);
    }
  }

  async function evaluateUpgrade() {
    setEvaluatingUpgrade(true);
    setUpgradeError("");
    try {
      const response = await fetch(`/api/backend/api/v1/clusters/${encodeURIComponent(id)}/upgrade/evaluations`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({}),
      });
      const payload = (await response.json()) as { assessment?: UpgradeAssessment; error?: string };
      if (!response.ok || !payload.assessment) {
        throw new Error(
          payload.error === "server_version_unavailable"
            ? "The latest collector snapshot has no API server version; upgrade readiness cannot be assessed yet."
            : payload.error === "no_snapshot"
              ? "No collector snapshot has been received for this cluster yet."
              : "Unable to evaluate upgrade readiness.",
        );
      }
      const listResponse = await fetch(`/api/backend/api/v1/clusters/${encodeURIComponent(id)}/upgrade`, {
        cache: "no-store",
      });
      if (listResponse.ok) {
        const listPayload = (await listResponse.json()) as { upgrade?: UpgradeAssessment[] };
        setUpgradeAssessments(listPayload.upgrade || []);
      } else {
        setUpgradeAssessments((current) => [payload.assessment as UpgradeAssessment, ...current]);
      }
    } catch (cause: unknown) {
      setUpgradeError(cause instanceof Error ? cause.message : "Unable to evaluate upgrade readiness.");
    } finally {
      setEvaluatingUpgrade(false);
    }
  }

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
          {key === "drift" ? (
            <>
              {baseline ? (
                <>
                  <p className="muted">
                    Baseline revision {baseline.revision} · {baseline.deployments.length} Deployment targets
                  </p>
                  <ul>
                    {baseline.deployments.map((deployment) => (
                      <li key={`${deployment.namespace}/${deployment.name}`}>
                        {deployment.namespace}/{deployment.name}: {deployment.replicas} replicas
                        {deployment.containers?.length ? ` · ${deployment.containers.length} containers` : ""}
                        {deployment.labels ? ` · ${Object.keys(deployment.labels).length} labels` : ""}
                      </li>
                    ))}
                  </ul>
                </>
              ) : (
                <p className="muted">No configuration baseline is active for this cluster.</p>
              )}
              {isProviderAdmin ? (
                <>
                  <p className="muted">Saving a baseline appends a version; findings are recalculated on the next collector snapshot.</p>
                  <button className="button secondary" onClick={() => void saveBaselineFromSnapshot()} disabled={savingBaseline || !health?.has_snapshot}>
                    {savingBaseline ? "Saving baseline…" : "Set baseline from latest snapshot"}
                  </button>
                </>
              ) : null}
              {baselineError ? <p className="error">{baselineError}</p> : null}
            </>
          ) : null}
          {key === "upgrade" ? (
            <>
              {upgradeAssessments.length === 0 ? (
                <p className="muted">
                  No upgrade readiness assessment is recorded yet. Assessments are created from collector
                  snapshots that report the API server version.
                </p>
              ) : (
                <ul>
                  {upgradeAssessments.slice(0, 3).map((item) => {
                    const findings: UpgradeFinding[] = Array.isArray(item.findings)
                      ? item.findings
                      : Array.isArray(item.blockers)
                        ? (item.blockers as UpgradeFinding[])
                        : [];
                    return (
                      <li key={item.id}>
                        <div>
                          <strong>
                            {item.current_version || "unknown current"} → {item.target_version || "no candidate"}
                          </strong>{" "}
                          — {item.status}
                          {item.stale ? " — stale" : ""}
                        </div>
                        <div className="muted">
                          Evaluated {new Date(item.evaluated_at).toLocaleString()}
                          {item.snapshot_collected_at
                            ? ` · snapshot ${new Date(item.snapshot_collected_at).toLocaleString()}`
                            : ""}
                          {` · dataset ${item.dataset_version || "legacy"}`}
                          {item.evidence?.kubelet_minor_versions?.length
                            ? ` · kubelet minors ${item.evidence.kubelet_minor_versions.join(", ")}`
                            : ""}
                        </div>
                        {findings.length ? (
                          <ul>
                            {findings.map((finding, findingIndex) => (
                              <li key={findingIndex}>{upgradeFindingText(finding)}</li>
                            ))}
                          </ul>
                        ) : (
                          <div className="muted">No blocker or warning findings in the collected version evidence.</div>
                        )}
                        {item.evidence?.unverified_prerequisites?.length ? (
                          <div className="muted">
                            Not verified from collected evidence: {item.evidence.unverified_prerequisites.join(" ")}
                          </div>
                        ) : null}
                      </li>
                    );
                  })}
                </ul>
              )}
              {isProviderAdmin ? (
                <>
                  <p className="muted">Manual evaluation assesses the next minor against the latest snapshot.</p>
                  <button className="button secondary" onClick={() => void evaluateUpgrade()} disabled={evaluatingUpgrade || !health?.has_snapshot}>
                    {evaluatingUpgrade ? "Evaluating…" : "Evaluate next minor"}
                  </button>
                </>
              ) : null}
              {upgradeError ? <p className="error">{upgradeError}</p> : null}
            </>
          ) : null}
          {key !== "upgrade" ? (
            (moduleData[key] || []).length === 0 ? (
            <p className="muted">No {title.toLowerCase()} findings are currently recorded.</p>
          ) : (
            <ul>
              {(moduleData[key] || []).map((item, index) => (
                <li key={String(item.id || index)}>
                  {String(item.title || item.message || item.resource_name || item.target_version || "Finding")}
                  {item.status ? ` — ${String(item.status)}` : ""}
                  {item.severity ? ` — ${String(item.severity)}` : ""}
                  {item.expected && item.observed ? (
                    <pre>
                      Expected: {JSON.stringify(item.expected)}
                      {"\n"}Observed: {JSON.stringify(item.observed)}
                    </pre>
                  ) : null}
                </li>
              ))}
            </ul>
          )
          ) : null}
        </section>
      ))}
    </main>
  );
}
