import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { resolveRouteForJob } from "../components/JobsDrawer";
import { StatusBadge } from "../components/StatusBadge";
import { GpuSparkline } from "../components/charts/GpuSparkline";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useNavUi } from "../hooks/useNavUi";
import { useHostGpuTelemetry } from "../hooks/useTelemetry";
import type { TelemetryStreamState } from "../hooks/useTelemetryStream";
import { isColabOrHybridTarget } from "../lib/academicExport";
import { toViewError, type ViewErrorState } from "../lib/errors";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
} from "../lib/format";
import { getTargetSublabel } from "../lib/indicatorsO1";
import type {
  EnvSnapshot,
  JobRecord,
  RecordEntry,
  TargetID,
  TargetStatus,
} from "../types/api";

export interface DashboardViewProps {
  enableTelemetry?: boolean;
  telemetry?: TelemetryStreamState;
  buildConnectFn?: typeof connectSseStream;
}

const HIGH_SCALE_CANDIDATES: readonly TargetID[] = [
  "fibcpu:fast",
  "poly:rust",
  "fibgpu:cpu-flint",
  "fibgpu:cuda-ntt",
  "fibcpugpu:cpu",
  "fibcpugpu:cuda",
];

const MODULE_GROUPS: ReadonlyArray<{
  key: string;
  title: string;
  cardClass: string;
  prefix: string;
}> = [
  { key: "fibcpu", title: "FibCPU", cardClass: "card--cpu", prefix: "fibcpu:" },
  {
    key: "fibpoly",
    title: "FibPolyglotte",
    cardClass: "card--poly",
    prefix: "poly:",
  },
  { key: "fibgpu", title: "FibGPU", cardClass: "card--gpu", prefix: "fibgpu:" },
  {
    key: "fibcpugpu",
    title: "FibCPUGPU",
    cardClass: "card--emerald",
    prefix: "fibcpugpu:",
  },
];

export function DashboardView({
  telemetry: externalTelemetry,
  buildConnectFn,
}: DashboardViewProps) {
  const {
    setActiveView,
    setExpertTab,
    setConformanceTab,
    setRequestedFibcFile,
    setStudioAutoSubmitPending,
    announcePolite,
    announceAssertive,
  } = useNavUi();
  const { env, setEnv, refreshEnv, launchStudioPreset } = useEnv();
  const { jobs, setJobs, refreshJobs, setActiveJobId } = useJobs();
  const providerTelemetry = useHostGpuTelemetry();

  const openOracleFibc = useCallback(() => {
    setRequestedFibcFile("oracle.fibc");
    setConformanceTab("fibc");
    setActiveView("conformance");
  }, [setActiveView, setConformanceTab, setRequestedFibcFile]);

  const openJobFromDashboard = useCallback(
    (job: JobRecord) => {
      setActiveJobId(job.id);
      const route = resolveRouteForJob(job);
      if (route.expertTab) {
        setExpertTab(route.expertTab);
      }
      if (route.conformanceTab) {
        setConformanceTab(route.conformanceTab);
      }
      setActiveView(route.view);
    },
    [setActiveJobId, setActiveView, setConformanceTab, setExpertTab],
  );

  const telemetry = externalTelemetry ?? providerTelemetry;

  const [loading, setLoading] = useState(env === null);
  const [refreshing, setRefreshing] = useState(false);
  const [building, setBuilding] = useState(false);
  const [buildJobId, setBuildJobId] = useState<string | null>(null);
  const [records, setRecords] = useState<RecordEntry[]>([]);
  const [error, setError] = useState<ViewErrorState | null>(null);

  const hasEnvRef = useRef(env !== null);
  hasEnvRef.current = env !== null;

  const loadInitial = useCallback(async () => {
    // Pas de flash squelette si l'environnement est déjà présent en contexte
    if (!hasEnvRef.current) {
      setLoading(true);
    }
    setError(null);
    try {
      const [envRes, recRes, jobsRes] = await Promise.all([
        cockpitApi.getEnv(),
        cockpitApi.getRecords().catch(() => ({ records: [] })),
        cockpitApi.listJobs().catch(() => ({ jobs: [] })),
      ]);
      setEnv(envRes);
      setRecords(recRes.records ?? []);
      setJobs(jobsRes.jobs ?? []);
    } catch (err) {
      const viewErr = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Erreur de sonde environnement",
      );
      setError(viewErr);
      announceAssertive(viewErr.message);
    } finally {
      setLoading(false);
    }
  }, [announceAssertive, setEnv, setJobs]);

  useEffect(() => {
    void loadInitial();
  }, [loadInitial]);

  // Si la sonde asynchrone initiale est encore en cours, repoller jusqu'à réception des cibles
  useEffect(() => {
    if (!env || (!env.probing && env.targets.length > 0)) {
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      void cockpitApi
        .getEnv()
        .then((next) => {
          if (!cancelled) {
            setEnv(next);
          }
        })
        .catch(() => undefined);
    }, 350);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [env, setEnv]);

  const handleRefresh = async () => {
    setRefreshing(true);
    setError(null);
    try {
      const updated: EnvSnapshot = await cockpitApi.refreshEnv();
      setEnv(updated);
      announcePolite("Sonde environnement 0 CU actualisée.");
    } catch (err) {
      setError(toViewError(err, "ERR_RUNTIME_IO", "Échec du rafraîchissement"));
    } finally {
      setRefreshing(false);
    }
  };

  const handleBuildTargets = async (targetIds: TargetID[]) => {
    if (targetIds.length === 0) return;
    setBuilding(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startBuilds({ targets: targetIds });
      setBuildJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      void refreshJobs().catch(() => undefined);
      announcePolite(`Compilation lancée (${targetIds.length} cible(s)).`);
    } catch (err) {
      const viewErr = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Échec de lancement du build",
      );
      setError(viewErr);
      announceAssertive(viewErr.message);
    } finally {
      setBuilding(false);
    }
  };

  const handleBuildCompleted = useCallback(
    (completedJob: JobRecord) => {
      void refreshEnv().catch(() => undefined);
      void refreshJobs().catch(() => undefined);
      announcePolite(
        `Compilation ${completedJob.id.slice(0, 10)} terminée (${completedJob.state}) — sonde environnement actualisée.`,
      );
    },
    [announcePolite, refreshEnv, refreshJobs],
  );

  const isProbing = (loading && env === null) || env === null || env.probing;
  const targets: TargetStatus[] = env?.targets ?? [];
  const staleTargets = targets.filter((t) => t.state === "stale");
  const missingTargets = targets.filter((t) => t.state === "missing");
  const rebuildableIds = [...staleTargets, ...missingTargets].map(
    (t) => t.info.id,
  );
  const readyLocalIds = targets
    .filter(
      (t) => t.state === "ready" && !isColabOrHybridTarget(t.info.id),
    )
    .map((t) => t.info.id);

  const isTargetRunnable = (id: TargetID): boolean => {
    if (env === null || targets.length === 0) {
      return true;
    }
    const status = targets.find((t) => t.info.id === id);
    return (
      status !== undefined &&
      status.info.available &&
      status.state !== "unavailable" &&
      status.state !== "missing"
    );
  };

  const cudaNttAvailable = isTargetRunnable("fibgpu:cuda-ntt");

  const filteredHighScale = HIGH_SCALE_CANDIDATES.filter(isTargetRunnable);
  const highScaleTargets: TargetID[] =
    filteredHighScale.length > 0
      ? filteredHighScale
      : ["fibcpu:fast", "poly:rust", "fibgpu:cpu-flint"];

  const expressFallback: TargetID[] = isTargetRunnable("fibcpugpu:cpu")
    ? ["fibcpu:fast", "poly:rust", "poly:go", "fibcpugpu:cpu"]
    : ["fibcpu:fast", "poly:rust", "poly:go"];
  const expressLocalTargets: TargetID[] =
    readyLocalIds.filter((id) => id !== "poly:py").length > 0
      ? readyLocalIds.filter((id) => id !== "poly:py")
      : expressFallback;

  const parityQuickTargets: TargetID[] = expressLocalTargets.slice(0, 4);

  const recentRuns: JobRecord[] = jobs.slice(0, 5);

  const recordColumns = useMemo<readonly DataTableColumn<RecordEntry>[]>(
    () => [
      {
        key: "scale",
        header: "Palier",
        isRowHeader: true,
        cellClassName: "mono-num font-semibold",
        render: (rec) => rec.scale,
      },
      {
        key: "target",
        header: "Cible gagnante",
        cellClassName: "mono-num",
        render: (rec) => rec.target_id,
      },
      {
        key: "compute",
        header: "compute_ms",
        cellClassName: "mono-num",
        render: (rec) => formatDurationMs(rec.compute_ms),
      },
      {
        key: "wall",
        header: "wall_ms",
        cellClassName: "mono-num",
        render: (rec) => formatDurationMs(rec.wall_ms),
      },
    ],
    [],
  );

  const recentColumns = useMemo<readonly DataTableColumn<JobRecord>[]>(
    () => [
      {
        key: "job",
        header: "Job",
        isRowHeader: true,
        cellClassName: "mono-num",
        render: (job) => job.id.slice(0, 10),
      },
      {
        key: "state",
        header: "Statut",
        render: (job) => <StatusBadge variant={job.state} />,
      },
      {
        key: "parity",
        header: "Parité",
        render: (job) =>
          job.parity?.evaluated ? (
            <StatusBadge
              variant={job.parity.unanimous ? "parity_ok" : "parity_fail"}
            />
          ) : (
            "—"
          ),
      },
      {
        key: "action",
        header: "Action",
        render: (job) => (
          <button
            type="button"
            className="btn btn--sm"
            aria-label={`Ouvrir le job ${job.id.slice(0, 10)}`}
            onClick={() => openJobFromDashboard(job)}
          >
            Ouvrir
          </button>
        ),
      },
    ],
    [openJobFromDashboard],
  );

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <span className="bp-section-tag">TABLEAU DE BORD · SYSTÈME LOCAL</span>
          <h1 className="view-title">
            Tableau de bord &amp; Santé de l&apos;environnement
          </h1>
          <p className="view-subtitle">
            Sonde locale asynchrone 0 CU (compilation manuelle) · Aucun appel
            Google Colab au démarrage
          </p>
        </div>

        <div className="row">
          <button
            type="button"
            className="btn"
            disabled={refreshing}
            onClick={() => {
              void handleRefresh();
            }}
          >
            {refreshing ? "Sonde en cours..." : "Rafraîchir"}
          </button>

          {rebuildableIds.length > 0 && (
            <button
              type="button"
              className="btn btn--primary"
              disabled={building}
              onClick={() => {
                void handleBuildTargets(
                  staleTargets.length > 0
                    ? staleTargets.map((t) => t.info.id)
                    : rebuildableIds,
                );
              }}
            >
              {staleTargets.length > 0
                ? `Reconstruire les cibles périmées (${staleTargets.length})`
                : `Compiler les cibles manquantes (${missingTargets.length})`}
            </button>
          )}
        </div>
      </div>

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
        />
      )}

      {buildJobId && (
        <ActiveJobBar
          jobId={buildJobId}
          title="Compilation des cibles"
          connectFn={buildConnectFn}
          onJobCompleted={handleBuildCompleted}
        />
      )}

      {staleTargets.length > 0 && (
        <div className="banner banner--warn" role="status">
          <div className="row justify-between">
            <div className="row">
              <StatusBadge variant="stale" label="Binaire périmé" />
              <span>
                {staleTargets.length} cible(s) ont des sources plus récentes que
                leur binaire.
              </span>
            </div>
            <button
              type="button"
              className="btn btn--sm btn--primary"
              disabled={building}
              onClick={() => {
                void handleBuildTargets(staleTargets.map((t) => t.info.id));
              }}
            >
              Reconstruire avant de lancer
            </button>
          </div>
        </div>
      )}

      {/* Prérequis / Toolchains */}
      <section className="card" aria-label="Prérequis et chaînes d'outils">
        <h2 className="card-title">
          <span>Chaînes d&apos;outils &amp; prérequis</span>
          {env && (
            <span className="mono-num text-xs text-secondary">
              {env.host_os}/{env.host_arch} · WSL2 :{" "}
              {env.wsl_ready ? "OK" : "Absent"} · zstd :{" "}
              {env.zstd_available ? "OK" : "Fallback Go"} · oracle.fibc :{" "}
              {env.oracle_fibc_ok ? "OK" : "Absent"}
            </span>
          )}
        </h2>

        {isProbing ? (
          <div className="grid-3" data-testid="probing-skeleton">
            <div className="skeleton" aria-label="probing..." />
            <div className="skeleton" aria-label="probing..." />
            <div className="skeleton" aria-label="probing..." />
          </div>
        ) : (
          <div className="row">
            {env.toolchains.map((tc) => (
              <StatusBadge
                key={tc.name}
                variant={tc.available ? "ready" : "unavailable"}
                label={`${tc.name}${tc.version ? ` ${tc.version}` : ""}`}
                title={tc.note || tc.path}
              />
            ))}
            {env.gpu && (
              <StatusBadge
                variant="gpu"
                label={`${env.gpu.name} (${env.gpu.vram_free_mib}/${env.gpu.vram_total_mib} Mio)`}
              />
            )}
          </div>
        )}
      </section>

      {/* Matrice des 4 modules */}
      <section className="grid-2" aria-label="Matrice des cibles locales">
        {MODULE_GROUPS.map((group) => {
          const groupTargets = targets.filter(
            (t) =>
              t.info.id.startsWith(group.prefix) &&
              !isColabOrHybridTarget(t.info.id),
          );
          return (
            <article key={group.key} className={`card ${group.cardClass}`}>
              <h2 className="card-title">
                <span>{group.title}</span>
                <span className="mono-num text-xs text-muted">
                  {groupTargets.filter((t) => t.state === "ready").length}/
                  {groupTargets.length} prêtes
                </span>
              </h2>

              {isProbing ? (
                <div className="stack" data-testid={`skeleton-${group.key}`}>
                  <div className="skeleton" />
                  <div className="skeleton" />
                  <div className="skeleton" />
                </div>
              ) : (
                <div className="stack gap-2">
                  {groupTargets.map((item) => (
                    <div key={item.info.id} className="kpi-tile">
                      <div className="row justify-between">
                        <div className="stack gap-1 min-w-0">
                          <span className="mono-num font-semibold">
                            {item.info.id}
                          </span>
                          <span className="target-sublabel">
                            {getTargetSublabel(item.info.id)}
                          </span>
                          <span className="text-xs text-muted">
                            Max N : {formatUint64Grouped(item.info.max_single_n)}
                            {item.skip_reason ? ` · ${item.skip_reason}` : ""}
                          </span>
                        </div>
                        <div className="row">
                          <StatusBadge variant={item.state} />
                          {(item.state === "stale" ||
                            item.state === "missing") && (
                            <button
                              type="button"
                              className="btn btn--sm"
                              aria-label={`Compiler ${item.info.id}`}
                              disabled={building}
                              onClick={() => {
                                void handleBuildTargets([item.info.id]);
                              }}
                            >
                              Compiler
                            </button>
                          )}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </article>
          );
        })}
      </section>

      {/* Télémétrie Live + Scénarios rapides */}
      <div className="grid-60-40">
        <section className="card" aria-label="Télémétrie hôte temps réel">
          <h2 className="card-title">
            <span>Télémétrie hôte (Live)</span>
            <StatusBadge
              variant={telemetry.connectionState === "open" ? "ready" : "queued"}
              label={
                telemetry.connectionState === "open"
                  ? "SSE connecté"
                  : "En attente"
              }
            />
          </h2>

          <div className="grid-2">
            <div className="stack gap-2">
              <div className="mono-num">
                CPU :{" "}
                <strong>
                  {telemetry.host
                    ? `${telemetry.host.cpu_pct.toFixed(1)} %`
                    : "—"}
                </strong>
              </div>
              <div className="mono-num">
                RAM hôte :{" "}
                <strong>
                  {telemetry.host
                    ? `${formatBytesIEC(telemetry.host.ram_used_bytes)} / ${formatBytesIEC(telemetry.host.ram_total_bytes)}`
                    : "—"}
                </strong>
              </div>
              <div className="mono-num">
                WSL MemAvailable :{" "}
                <strong>
                  {telemetry.host?.wsl_mem_avail_bytes &&
                  telemetry.host.wsl_mem_avail_bytes !== "0"
                    ? formatBytesIEC(telemetry.host.wsl_mem_avail_bytes)
                    : env?.wsl_mem_avail_bytes
                      ? formatBytesIEC(env.wsl_mem_avail_bytes)
                      : "—"}
                </strong>
              </div>
            </div>

            <GpuSparkline samples={telemetry.gpuHistory} />
          </div>
        </section>

        <section className="card" aria-label="Scénarios pédagogiques guidés">
          <h2 className="card-title">
            <span>Scénarios pédagogiques guidés (0 CU)</span>
            {!cudaNttAvailable && (
              <StatusBadge
                variant="unavailable"
                label="fibgpu:cuda-ntt indisponible (repli CPU)"
              />
            )}
          </h2>
          <div className="stack gap-2">
            <button
              type="button"
              className="scenario-btn scenario-btn--primary"
              onClick={() => {
                setStudioAutoSubmitPending(true);
                launchStudioPreset({
                  mode: "single",
                  n: "93",
                  targets: parityQuickTargets,
                  format: "sci",
                  precision: 7,
                });
              }}
            >
              <span className="scenario-btn-head">
                <strong className="scenario-btn-title">
                  Parité &amp; arrondi sci O(1) (N = 93)
                </strong>
                <span className="scenario-btn-meta mono-num">
                  ~0,1 s · 0 CU · Auto
                </span>
              </span>
              <span className="scenario-btn-desc">
                Vérifier la parité SHA-256 et l&apos;arrondi exact à la frontière
                64 bits.
              </span>
            </button>

            <button
              type="button"
              className="scenario-btn"
              onClick={() => {
                setStudioAutoSubmitPending(true);
                launchStudioPreset({
                  mode: "single",
                  n: "100000000",
                  targets: expressLocalTargets,
                  format: "bin",
                });
              }}
            >
              <span className="scenario-btn-head">
                <strong className="scenario-btn-title">
                  Polyglotte express (N = 100M)
                </strong>
                <span className="scenario-btn-meta mono-num">
                  ~1–3 s · 0 CU · Auto
                </span>
              </span>
              <span className="scenario-btn-desc">
                Confronter les moteurs locaux multi-langages sur 20,9 millions de
                chiffres.
              </span>
            </button>

            <button
              type="button"
              className="scenario-btn"
              onClick={() => {
                setStudioAutoSubmitPending(false);
                launchStudioPreset({
                  mode: "single",
                  n: "1000000000",
                  targets: highScaleTargets,
                  format: "bin",
                });
              }}
            >
              <span className="scenario-btn-head">
                <strong className="scenario-btn-title">
                  Duel 1B CPU vs GPU (croisement)
                </strong>
                <span className="scenario-btn-meta mono-num">
                  ~5–15 s · 0 CU · Pré-configuré
                </span>
              </span>
              <span className="scenario-btn-desc">
                Observer le point de croisement CUDA NTT vs CPU sur 209 millions
                de chiffres (repli CPU auto).
              </span>
            </button>

            <button
              type="button"
              className="scenario-btn"
              onClick={openOracleFibc}
            >
              <span className="scenario-btn-head">
                <strong className="scenario-btn-title">
                  Inspecter oracle.fibc (preuve &lt; 2 Ko)
                </strong>
                <span className="scenario-btn-meta mono-num">
                  Instantané · 0 CU · Conformité
                </span>
              </span>
              <span className="scenario-btn-desc">
                Auditer l&apos;en-tête binaire FIBC, les 8 résidus premiers et les
                bornes de Binet.
              </span>
            </button>
          </div>
        </section>
      </div>

      {/* Records locaux & Derniers runs */}
      <div className="grid-2">
        <section className="card" aria-label="Records locaux par palier">
          <h2 className="card-title">Records locaux par palier</h2>
          {records.length === 0 ? (
            <p className="text-secondary m-0">
              Aucun record enregistré pour le moment. Lancez un duel 100M pour
              initialiser vos repères.
            </p>
          ) : (
            <DataTable
              caption="Meilleurs temps locaux par palier Fibonacci"
              columns={recordColumns}
              rows={records}
              rowKey={(rec) => `${rec.scale}-${rec.target_id}`}
              responsiveStack
            />
          )}
        </section>

        <section className="card" aria-label="Derniers runs">
          <h2 className="card-title">5 derniers runs</h2>
          {recentRuns.length === 0 ? (
            <div className="stack">
              <p className="text-secondary m-0">
                Aucun run dans l&apos;historique local.
              </p>
              <div className="row">
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  onClick={() =>
                    launchStudioPreset({
                      mode: "single",
                      n: "100000000",
                      targets: ["fibcpu:fast", "poly:rust"],
                      format: "bin",
                    })
                  }
                >
                  Lancer un duel 100M
                </button>
                <button
                  type="button"
                  className="btn btn--sm"
                  onClick={openOracleFibc}
                >
                  Inspecter oracle.fibc
                </button>
              </div>
            </div>
          ) : (
            <DataTable
              caption="Cinq dernières exécutions enregistrées"
              columns={recentColumns}
              rows={recentRuns}
              rowKey={(job) => job.id}
              responsiveStack
            />
          )}
        </section>
      </div>
    </div>
  );
}
