import { useCallback, useEffect, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { LogViewer } from "../components/LogViewer";
import { StatusBadge } from "../components/StatusBadge";
import { TabList, type TabItem } from "../components/TabList";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useJobStream } from "../hooks/useJobStream";
import { useNavUi, type ConformanceTabId } from "../hooks/useNavUi";
import {
  TARGET_SHORT_LABELS,
  estimateFibonacciBitlen,
} from "../lib/academicExport";
import { toViewError, type ViewErrorState } from "../lib/errors";
import { formatDurationMs, formatUint64Grouped } from "../lib/format";
import { validateUint64 } from "../lib/validators";
import "../styles/academic.css";
import type {
  IdentitiesCheckResultPayload,
  IdentityResult,
  JobRecord,
  ParityResult,
  TargetExecutionResult,
  TargetID,
} from "../types/api";
import type { SuiteTestEventPayload } from "../types/sse";
import { FibcInspectorView } from "./FibcInspectorView";

const FIBGPU_IDENTITY_DEFAULT_CAP = 100_000_000n;
const FIBGPU_IDENTITY_OPTIN_CAP = 1_000_000_000n;
const EXACT_BIGINT_BITLEN_THRESHOLD = 65_536;
const MIN_DIVISIBILITY_MULTIPLIER = 2;
const MAX_DIVISIBILITY_MULTIPLIER = 100;

const SCI_LOCAL_TARGETS: readonly TargetID[] = [
  "fibcpu:fast",
  "poly:go",
  "poly:rust",
  "poly:ts",
  "poly:py",
  "fibgpu:cpu-flint",
  "fibgpu:cuda-ntt",
  "fibgpu:cuda-cufft",
  "fibcpugpu:cpu",
  "fibcpugpu:cuda",
];

const DEFAULT_SCI_TARGETS: readonly TargetID[] = [
  "fibcpu:fast",
  "poly:go",
  "poly:rust",
  "fibgpu:cpu-flint",
  "fibcpugpu:cpu",
];

type IdentityKind = "recurrence" | "cassini" | "doubling" | "divisibility";

const IDENTITY_OPTION_LABELS: Record<IdentityKind, string> = {
  recurrence: "Récurrence",
  cassini: "Cassini",
  doubling: "Doublement (2n & 2n+1)",
  divisibility: "Divisibilité F(n) ∣ F(m·n)",
};

const TERMINAL_STATES = new Set([
  "succeeded",
  "failed",
  "verify_failed",
  "timed_out",
  "canceled",
]);

const CONFORMANCE_TABS: readonly TabItem<ConformanceTabId>[] = [
  {
    id: "suites",
    label: "Suites tests/ (0 CU)",
    controlsId: "conformance-panel-suites",
  },
  {
    id: "identities",
    label: "Identités croisées",
    controlsId: "conformance-panel-identities",
  },
  {
    id: "sci",
    label: "Labo sci O(1)",
    controlsId: "conformance-panel-sci",
  },
  {
    id: "fibc",
    label: "Inspecteur .fibc/.fibc.zst",
    controlsId: "conformance-panel-fibc",
  },
];

const SCI_ROUNDING_PRESETS: Array<{
  label: string;
  n: string;
  precision: number;
  note: string;
}> = [
  {
    label: "Cas limite half-to-even (N=93, P=7)",
    n: "93",
    precision: 7,
    note: "Frontière 64 bits exacts + arrondi half-to-even",
  },
  {
    label: "Report 9.999… → 1.000… (N=1000, P=3)",
    n: "1000",
    precision: 3,
    note: "Vérifie le report de retenue sur l'exposant décimal",
  },
  {
    label: "Haute précision P=34 (N=1000000)",
    n: "1000000",
    precision: 34,
    note: "Parité 34 chiffres significatifs (IEEE 754 quad)",
  },
];

const SUITE_COLUMNS: readonly DataTableColumn<SuiteTestEventPayload>[] = [
  {
    key: "package",
    header: "Paquet",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (ev) => ev.package,
  },
  {
    key: "test",
    header: "Test",
    cellClassName: "mono-num",
    render: (ev) => ev.test,
  },
  {
    key: "status",
    header: "Statut",
    render: (ev) => (
      <StatusBadge
        variant={
          ev.action === "pass"
            ? "ready"
            : ev.action === "fail"
              ? "failed"
              : ev.action === "skip"
                ? "skipped"
                : "running"
        }
        label={ev.action}
      />
    ),
  },
  {
    key: "elapsed",
    header: "Durée",
    cellClassName: "mono-num",
    render: (ev) =>
      ev.elapsed_sec !== undefined ? `${ev.elapsed_sec.toFixed(2)} s` : "—",
  },
];

const IDENTITY_COLUMNS: readonly DataTableColumn<IdentityResult>[] = [
  {
    key: "identity",
    header: "Identité",
    isRowHeader: true,
    cellClassName: "mono-num font-semibold",
    render: (row) => row.identity,
  },
  {
    key: "n",
    header: "N",
    cellClassName: "mono-num",
    render: (row) => formatUint64Grouped(row.n),
  },
  {
    key: "mode",
    header: "Mode",
    cellClassName: "mono-num text-xs",
    render: (row) => row.mode,
  },
  {
    key: "ok",
    header: "Verdict",
    render: (row) => (
      <StatusBadge
        variant={row.ok ? "ready" : "verify_failed"}
        label={row.ok ? "OK" : "Échec"}
      />
    ),
  },
  {
    key: "detail",
    header: "Détail",
    cellClassName: "text-xs text-secondary",
    render: (row) => row.detail,
  },
  {
    key: "terms",
    header: "Termes",
    cellClassName: "mono-num text-xs",
    render: (row) =>
      row.terms.length > 0
        ? row.terms.map((t) => `${t.target_id} (F(${t.n}))`).join(", ")
        : "—",
  },
  {
    key: "wall",
    header: "Durée",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.wall_ms),
  },
];

const SCI_RESULT_COLUMNS: readonly DataTableColumn<TargetExecutionResult>[] = [
  {
    key: "target",
    header: "Cible",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (row) => row.target_id,
  },
  {
    key: "status",
    header: "Statut",
    render: (row) => <StatusBadge variant={row.status} />,
  },
  {
    key: "sci",
    header: "Notation sci",
    cellClassName: "mono-num font-semibold",
    render: (row) => row.sci ?? "—",
  },
  {
    key: "bitlen",
    header: "Bitlen",
    cellClassName: "mono-num",
    render: (row) => (row.bitlen ? formatUint64Grouped(row.bitlen) : "—"),
  },
  {
    key: "compute",
    header: "compute_ms",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.compute_ms),
  },
  {
    key: "wall",
    header: "wall_ms",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.wall_ms),
  },
];

export interface ConformanceViewProps {
  initialTab?: ConformanceTabId;
  initialSuiteJobId?: string | null;
  initialSuiteEvents?: SuiteTestEventPayload[];
  connectFn?: typeof connectSseStream;
}

export function ConformanceView({
  initialTab,
  initialSuiteJobId = null,
  initialSuiteEvents = [],
  connectFn,
}: ConformanceViewProps) {
  const {
    conformanceTab,
    setConformanceTab,
    announcePolite,
    announceAssertive,
  } = useNavUi();
  const { env } = useEnv();
  const { setActiveJobId } = useJobs();

  const [mountedTabs, setMountedTabs] = useState<ReadonlySet<ConformanceTabId>>(
    () => new Set([initialTab ?? conformanceTab]),
  );

  useEffect(() => {
    if (initialTab !== undefined) {
      setConformanceTab(initialTab);
    }
  }, [initialTab, setConformanceTab]);

  useEffect(() => {
    setMountedTabs((prev) => {
      if (prev.has(conformanceTab)) {
        return prev;
      }
      const next = new Set(prev);
      next.add(conformanceTab);
      return next;
    });
  }, [conformanceTab]);

  const activeTab = conformanceTab;

  // Onglet 1 : Suites tests/
  const [tier, setTier] = useState<"standard" | "high" | "extreme" | "ultra">(
    "standard",
  );
  const [shortMode, setShortMode] = useState(false);
  const [packages, setPackages] = useState<
    Array<"conformance" | "highvalue" | "fibc" | "runner">
  >(["conformance", "fibc", "runner"]);
  const [runFilter, setRunFilter] = useState("");
  const [suiteJobId, setSuiteJobId] = useState<string | null>(
    initialSuiteJobId,
  );
  const [cancelingSuite, setCancelingSuite] = useState(false);
  const suiteStream = useJobStream(suiteJobId, { connectFn });

  // Onglet 2 : Identités algébriques croisées
  const [idN, setIdN] = useState("10000000");
  const [idMultiplier, setIdMultiplier] = useState(2);
  const [idTargets, setIdTargets] = useState<TargetID[]>([
    "fibcpu:fast",
    "poly:rust",
    "fibgpu:cpu-flint",
    "fibcpugpu:cpu",
  ]);
  const [allowLargeTmpExport, setAllowLargeTmpExport] = useState(false);
  const [identities, setIdentities] = useState<IdentityKind[]>([
    "recurrence",
    "cassini",
    "doubling",
  ]);
  const [identitiesJobId, setIdentitiesJobId] = useState<string | null>(null);
  const [identityResults, setIdentityResults] = useState<IdentityResult[]>([]);

  // Onglet 3 : Labo sci O(1)
  const [sciN, setSciN] = useState("93");
  const [sciPrecision, setSciPrecision] = useState(7);
  const [sciTargets, setSciTargets] = useState<TargetID[]>([
    ...DEFAULT_SCI_TARGETS,
  ]);
  const [sciJobId, setSciJobId] = useState<string | null>(null);
  const [sciResults, setSciResults] = useState<TargetExecutionResult[]>([]);
  const [sciParity, setSciParity] = useState<ParityResult | null>(null);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ViewErrorState | null>(null);

  const noSuitePackagesSelected = packages.length === 0;

  const handleRunSuite = async (override?: {
    tier: "standard" | "high" | "extreme" | "ultra";
    short: boolean;
  }) => {
    if (!override && packages.length === 0) {
      setError({
        code: "ERR_USAGE",
        message: "Sélectionnez au moins un paquet tests/ à exécuter.",
      });
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.runSuite({
        tier: override?.tier ?? tier,
        short: override?.short ?? shortMode,
        packages: override ? undefined : packages,
        run_filter: override ? undefined : runFilter.trim() || undefined,
      });
      setSuiteJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Suite de conformité tests/ lancée (0 CU).");
    } catch (err) {
      const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur suite tests/");
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleCancelSuite = async () => {
    if (!suiteJobId) return;
    setCancelingSuite(true);
    try {
      await cockpitApi.cancelJob(suiteJobId);
      announcePolite("Annulation de la suite tests/ demandée.");
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Impossible d'annuler la suite",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setCancelingSuite(false);
    }
  };

  const hasTempExportTarget = idTargets.some(
    (t) => t.startsWith("fibgpu:") || t.startsWith("fibcpugpu:"),
  );
  const idNParsed = validateUint64(idN);
  const idEstimatedBitlen = idNParsed.ok
    ? estimateFibonacciBitlen(idN)
    : null;
  const idUsesModularProof =
    idEstimatedBitlen !== null &&
    idEstimatedBitlen > EXACT_BIGINT_BITLEN_THRESHOLD;
  const idMultiplierValid =
    Number.isInteger(idMultiplier) &&
    idMultiplier >= MIN_DIVISIBILITY_MULTIPLIER &&
    idMultiplier <= MAX_DIVISIBILITY_MULTIPLIER;
  const exceedsDefaultCap =
    idNParsed.ok && idNParsed.value > FIBGPU_IDENTITY_DEFAULT_CAP;
  const exceedsHardTempExportCap =
    hasTempExportTarget &&
    idNParsed.ok &&
    idNParsed.value > FIBGPU_IDENTITY_OPTIN_CAP;
  const identityBlocked =
    !idNParsed.ok ||
    !idMultiplierValid ||
    idTargets.length === 0 ||
    identities.length === 0 ||
    exceedsHardTempExportCap ||
    (exceedsDefaultCap && !allowLargeTmpExport);

  const handleRunIdentities = async (e: React.FormEvent) => {
    e.preventDefault();
    if (identityBlocked) return;
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.checkIdentities({
        n: idN.trim(),
        identities,
        targets: idTargets,
        allow_large_tmp_export: allowLargeTmpExport || undefined,
        multiplier: idMultiplier,
      });
      setIdentitiesJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Vérification d'identités croisées lancée.");
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Erreur vérification d'identités",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleIdentitiesCompleted = useCallback((completedJob: JobRecord) => {
    if (completedJob.extra_kind !== "identities" || !completedJob.extra_result) {
      return;
    }
    const payload = completedJob.extra_result as Partial<IdentitiesCheckResultPayload>;
    if (Array.isArray(payload.results)) {
      setIdentityResults(payload.results);
    }
  }, []);

  const sciNValidation = validateUint64(sciN);
  const hasEnvTargets = Boolean(env && env.targets.length > 0);
  const isSciTargetAvailable = (tid: TargetID): boolean => {
    if (!hasEnvTargets || !env) {
      return true;
    }
    const status = env.targets.find((t) => t.info.id === tid);
    return (
      status !== undefined &&
      status.info.available &&
      status.info.supports_sci &&
      status.state !== "unavailable" &&
      status.state !== "missing"
    );
  };
  const effectiveSciTargets = hasEnvTargets
    ? sciTargets.filter((tid) => isSciTargetAvailable(tid))
    : sciTargets;
  const noSciTargetsSelected = effectiveSciTargets.length === 0;

  const handleRunSciLab = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!sciNValidation.ok) {
      setError({ code: sciNValidation.code, message: sciNValidation.message });
      return;
    }
    if (!Number.isInteger(sciPrecision) || sciPrecision < 1 || sciPrecision > 34) {
      setError({
        code: "ERR_USAGE",
        message: "La précision P doit être comprise entre 1 et 34.",
      });
      return;
    }
    if (noSciTargetsSelected) {
      setError({
        code: "ERR_USAGE",
        message:
          "Sélectionnez au moins une cible locale disponible pour le laboratoire sci O(1).",
      });
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.createRun({
        mode: "single",
        n: sciN.trim(),
        targets: effectiveSciTargets,
        format: "sci",
        precision: sciPrecision,
      });
      setSciJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(`Labo sci lancé (N=${sciN}, P=${sciPrecision}).`);
    } catch (err) {
      const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur labo sci O(1)");
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  // Onglet sci : consomme strictement target.completed (job.results) + parity.evaluated (job.parity)
  const handleSciCompleted = useCallback((completedJob: JobRecord) => {
    setSciResults(completedJob.results);
    setSciParity(completedJob.parity ?? null);
  }, []);

  const displayedSuiteEvents =
    suiteStream.suiteTests.length > 0
      ? suiteStream.suiteTests
      : initialSuiteEvents;

  const suiteState = suiteStream.job?.state ?? "queued";
  const suiteIsTerminal = TERMINAL_STATES.has(suiteState);

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <span className="bp-section-tag">CONFORMITÉ &amp; PREUVES</span>
          <h1 className="view-title">
            Conformité, Identités, Labo sci &amp; Inspecteur .fibc
          </h1>
          <p className="view-subtitle">
            Suites transversales tests/ (0 CU), identités algébriques croisées et inspection streaming O(1) RAM
          </p>
        </div>
        <StatusBadge variant="0cu" />
      </div>

      <TabList
        idPrefix="conformance"
        ariaLabel="Onglets conformité"
        tabs={CONFORMANCE_TABS}
        activeId={activeTab}
        onChange={setConformanceTab}
      />

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
        />
      )}

      {/* Onglet 1 : Suites tests/ */}
      <div
        id="conformance-panel-suites"
        role="tabpanel"
        aria-labelledby="conformance-tab-suites"
        className="tabpanel"
        hidden={activeTab !== "suites"}
      >
        {activeTab === "suites" && (
          <section className="card" aria-label="Lanceur suites tests/">
            <div className="row justify-between">
              <h2 className="card-title">
                Lanceur de suites tests/ (go test -json · 0 CU)
              </h2>
              <button
                type="button"
                className="btn btn--primary btn--sm"
                disabled={submitting}
                onClick={() =>
                  void handleRunSuite({ tier: "standard", short: true })
                }
              >
                Smoke rapide
              </button>
            </div>

            <div className="row">
              <label className="row">
                <span>Palier :</span>
                <select
                  className="select"
                  value={tier}
                  onChange={(e) =>
                    setTier(
                      e.target.value as
                        | "standard"
                        | "high"
                        | "extreme"
                        | "ultra",
                    )
                  }
                >
                  <option value="standard">standard (&lt;= 10M)</option>
                  <option value="high">high (100M..1B)</option>
                  <option value="extreme">extreme (10B)</option>
                  <option value="ultra">ultra (50B..100B)</option>
                </select>
              </label>

              <label className="check-pill">
                <input
                  type="checkbox"
                  checked={shortMode}
                  onChange={(e) => setShortMode(e.target.checked)}
                />
                <span>-short</span>
              </label>

              <label className="row">
                <span>Filtre -run :</span>
                <input
                  type="text"
                  className="input mono-num"
                  autoCorrect="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder="ex. TestParity"
                  value={runFilter}
                  onChange={(e) => setRunFilter(e.target.value)}
                />
              </label>

              <button
                type="button"
                className="btn btn--sm"
                disabled={submitting || noSuitePackagesSelected}
                onClick={() => void handleRunSuite()}
              >
                Lancer la suite
              </button>
            </div>

            <div className="row">
              {(["conformance", "highvalue", "fibc", "runner"] as const).map(
                (pkg) => (
                  <label key={pkg} className="check-pill">
                    <input
                      type="checkbox"
                      checked={packages.includes(pkg)}
                      onChange={() =>
                        setPackages((prev) =>
                          prev.includes(pkg)
                            ? prev.filter((p) => p !== pkg)
                            : [...prev, pkg],
                        )
                      }
                    />
                    <span className="mono-num">tests/{pkg}</span>
                  </label>
                ),
              )}
            </div>

            {noSuitePackagesSelected && (
              <p className="form-error" role="status">
                Sélectionnez au moins un paquet tests/ à exécuter.
              </p>
            )}

            {suiteJobId && (
              <div className="stack gap-2">
                <div className="row justify-between">
                  <div className="row">
                    <StatusBadge variant={suiteState} />
                    <span className="mono-num text-xs text-secondary">
                      {suiteJobId.slice(0, 12)}
                    </span>
                    {suiteStream.queuePosition > 0 && (
                      <span className="mono-num text-xs text-muted">
                        File #{suiteStream.queuePosition}
                      </span>
                    )}
                    {suiteStream.locksHeld.length > 0 && (
                      <span className="mono-num text-xs text-cpu">
                        Verrous : {suiteStream.locksHeld.join(", ")}
                      </span>
                    )}
                  </div>

                  <div className="row">
                    {!suiteIsTerminal && (
                      <button
                        type="button"
                        className="btn btn--danger btn--sm"
                        disabled={cancelingSuite}
                        onClick={() => void handleCancelSuite()}
                      >
                        {cancelingSuite ? "Annulation..." : "Annuler"}
                      </button>
                    )}
                    <button
                      type="button"
                      className="btn btn--sm"
                      onClick={() =>
                        void cockpitApi.downloadJobReport(
                          suiteJobId,
                          "json",
                          `suite_${suiteJobId}.json`,
                        )
                      }
                    >
                      Télécharger rapport (.json)
                    </button>
                    <button
                      type="button"
                      className="btn btn--sm"
                      onClick={() =>
                        void cockpitApi.downloadJobReport(
                          suiteJobId,
                          "md",
                          `suite_${suiteJobId}.md`,
                        )
                      }
                    >
                      Télécharger rapport (.md)
                    </button>
                  </div>
                </div>

                <LogViewer
                  logs={suiteStream.logs}
                  paused={suiteStream.paused}
                  droppedCount={suiteStream.droppedLogCount}
                  isDegraded={suiteStream.isDegraded}
                  onTogglePause={() =>
                    suiteStream.setPaused(!suiteStream.paused)
                  }
                  onClear={suiteStream.clearLogs}
                  title={`Journaux suite — ${suiteJobId.slice(0, 12)}`}
                />
              </div>
            )}

            {displayedSuiteEvents.length > 0 && (
              <DataTable
                caption="Résultats temps réel des tests de conformité"
                columns={SUITE_COLUMNS}
                rows={displayedSuiteEvents}
                rowKey={(ev, idx) => `${ev.package}-${ev.test}-${idx}`}
              />
            )}
          </section>
        )}
      </div>

      {/* Onglet 2 : Identités algébriques croisées */}
      <div
        id="conformance-panel-identities"
        role="tabpanel"
        aria-labelledby="conformance-tab-identities"
        className="tabpanel"
        hidden={activeTab !== "identities"}
      >
        {activeTab === "identities" && (
          <div className="stack">
            <form
              className="card"
              onSubmit={(e) => void handleRunIdentities(e)}
              aria-label="Identités algébriques croisées"
            >
              <h2 className="card-title">
                Vérificateur d&apos;identités algébriques croisées
              </h2>

              <div
                className="identity-formula-grid"
                aria-label="Formules mathématiques vérifiées"
              >
                <div
                  className={`identity-formula-card${identities.includes("recurrence") ? " identity-formula-card--active" : ""}`}
                >
                  <span className="identity-formula-name">1. Récurrence</span>
                  <span className="identity-formula-math">
                    F(n) = F(n − 1) + F(n − 2)
                  </span>
                </div>
                <div
                  className={`identity-formula-card${identities.includes("cassini") ? " identity-formula-card--active" : ""}`}
                >
                  <span className="identity-formula-name">
                    2. Identité de Cassini
                  </span>
                  <span className="identity-formula-math">
                    F(n + 1)·F(n − 1) − F(n)<sup>2</sup> = (−1)<sup>n</sup>
                  </span>
                </div>
                <div
                  className={`identity-formula-card${identities.includes("doubling") ? " identity-formula-card--active" : ""}`}
                >
                  <span className="identity-formula-name">
                    3. Doublement pair
                  </span>
                  <span className="identity-formula-math">
                    F(2n) = F(n)·(2F(n + 1) − F(n))
                  </span>
                </div>
                <div
                  className={`identity-formula-card${identities.includes("doubling") ? " identity-formula-card--active" : ""}`}
                >
                  <span className="identity-formula-name">
                    4. Doublement impair
                  </span>
                  <span className="identity-formula-math">
                    F(2n + 1) = F(n + 1)<sup>2</sup> + F(n)<sup>2</sup>
                  </span>
                </div>
                <div
                  className={`identity-formula-card${identities.includes("divisibility") ? " identity-formula-card--active" : ""}`}
                >
                  <span className="identity-formula-name">
                    5. Divisibilité (m = {idMultiplierValid ? idMultiplier : "m"})
                  </span>
                  <span className="identity-formula-math">
                    F(n) ∣ F({idMultiplierValid ? `${idMultiplier}·n` : "m·n"})
                  </span>
                </div>
              </div>

              <div className="identity-threshold-callout" role="note">
                <span>
                  <strong>Seuil de bascule : 65 536 bits</strong> — Preuve
                  exacte <code>big.Int</code> (≤ 65 536 bits) → Preuve modulaire{" "}
                  <code>O(1)</code> sur 8 nombres premiers +{" "}
                  <code>Low64</code> (&gt; 65 536 bits).
                </span>
                {idEstimatedBitlen !== null && (
                  <StatusBadge
                    variant={idUsesModularProof ? "gpu" : "ready"}
                    label={
                      idUsesModularProof
                        ? `~${formatUint64Grouped(String(idEstimatedBitlen))} bits · Modulaire O(1)`
                        : `~${formatUint64Grouped(String(idEstimatedBitlen))} bits · Exact big.Int`
                    }
                  />
                )}
              </div>

              <div className="row">
                <label className="row">
                  <span>N :</span>
                  <input
                    type="text"
                    className="input mono-num"
                    aria-label="Indice N identités"
                    aria-invalid={!idNParsed.ok}
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    value={idN}
                    onChange={(e) => setIdN(e.target.value)}
                  />
                </label>

                <label className="row" htmlFor="identities-multiplier-input">
                  <span>Multiplicateur m (2..100) :</span>
                  <input
                    id="identities-multiplier-input"
                    type="number"
                    min={MIN_DIVISIBILITY_MULTIPLIER}
                    max={MAX_DIVISIBILITY_MULTIPLIER}
                    step={1}
                    className="input mono-num identity-multiplier-input"
                    aria-label="Multiplicateur m divisibilité"
                    aria-invalid={!idMultiplierValid}
                    value={idMultiplier}
                    onChange={(e) => setIdMultiplier(Number(e.target.value))}
                  />
                </label>
              </div>

              {!idMultiplierValid && (
                <p className="form-error" role="status">
                  Le multiplicateur m doit être un entier compris entre{" "}
                  {MIN_DIVISIBILITY_MULTIPLIER} et {MAX_DIVISIBILITY_MULTIPLIER}.
                </p>
              )}

              <fieldset className="form-fieldset">
                <legend className="form-legend">
                  Cibles locales (4 approches · 0 CU)
                </legend>
                <div className="row">
                  {(
                    [
                      "fibcpu:fast",
                      "poly:rust",
                      "fibgpu:cpu-flint",
                      "fibgpu:cuda-ntt",
                      "fibcpugpu:cpu",
                      "fibcpugpu:cuda",
                    ] as TargetID[]
                  ).map((tid) => (
                    <label key={`id-${tid}`} className="check-pill">
                      <input
                        type="checkbox"
                        checked={idTargets.includes(tid)}
                        onChange={() =>
                          setIdTargets((prev) =>
                            prev.includes(tid)
                              ? prev.filter((x) => x !== tid)
                              : [...prev, tid],
                          )
                        }
                      />
                      <span className="mono-num">{tid}</span>
                      {TARGET_SHORT_LABELS[tid] && (
                        <span className="target-sublabel">
                          {TARGET_SHORT_LABELS[tid]}
                        </span>
                      )}
                    </label>
                  ))}
                </div>
              </fieldset>

              <fieldset className="form-fieldset">
                <legend className="form-legend">Identités à vérifier</legend>
                <div className="row">
                  {(
                    [
                      "recurrence",
                      "cassini",
                      "doubling",
                      "divisibility",
                    ] as const
                  ).map((idType) => (
                    <label key={idType} className="check-pill">
                      <input
                        type="checkbox"
                        checked={identities.includes(idType)}
                        onChange={() =>
                          setIdentities((prev) =>
                            prev.includes(idType)
                              ? prev.filter((x) => x !== idType)
                              : [...prev, idType],
                          )
                        }
                      />
                      <span>{IDENTITY_OPTION_LABELS[idType]}</span>
                    </label>
                  ))}
                </div>
              </fieldset>

              {exceedsHardTempExportCap && (
                <div className="banner banner--error" role="alert">
                  Plafond absolu 1B dépassé pour les identités croisées avec
                  FibGPU ou FibCPUGPU.
                </div>
              )}

              {exceedsDefaultCap && !exceedsHardTempExportCap && (
                <div className="banner banner--warn" role="status">
                  <div className="stack">
                    <span>
                      Plafond par défaut 100M dépassé (opt-in requis pour N &gt;
                      100M ; export temporaire sur disque jusqu&apos;à 1B pour
                      FibGPU / FibCPUGPU).
                    </span>
                    <label className="check-pill">
                      <input
                        type="checkbox"
                        checked={allowLargeTmpExport}
                        onChange={(e) =>
                          setAllowLargeTmpExport(e.target.checked)
                        }
                      />
                      <span>
                        Autoriser l&apos;export temporaire FibGPU jusqu&apos;à
                        1B (et FibCPUGPU, N &gt; 100M)
                      </span>
                    </label>
                  </div>
                </div>
              )}

              <div>
                <button
                  type="submit"
                  className="btn btn--primary btn--sm"
                  disabled={submitting || identityBlocked}
                >
                  Vérifier les identités
                </button>
              </div>
            </form>

            {identitiesJobId && (
              <ActiveJobBar
                jobId={identitiesJobId}
                title="Suivi vérification identités"
                defaultLogsExpanded={true}
                onJobCompleted={handleIdentitiesCompleted}
                connectFn={connectFn}
              />
            )}

            {identityResults.length > 0 && (
              <section className="card" aria-label="Résultats identités croisées">
                <h3 className="card-title">Résultats structurés des identités</h3>
                <DataTable
                  caption="Vérification des identités algébriques croisées"
                  columns={IDENTITY_COLUMNS}
                  rows={identityResults}
                  rowKey={(row, idx) => `${row.identity}-${row.n}-${idx}`}
                />
              </section>
            )}
          </div>
        )}
      </div>

      {/* Onglet 3 : Labo sci O(1) */}
      <div
        id="conformance-panel-sci"
        role="tabpanel"
        aria-labelledby="conformance-tab-sci"
        className="tabpanel"
        hidden={activeTab !== "sci"}
      >
        {activeTab === "sci" && (
          <div className="stack">
            <form
              className="card"
              onSubmit={(e) => void handleRunSciLab(e)}
              aria-label="Laboratoire sci O(1)"
            >
              <h2 className="card-title">
                Laboratoire de notation scientifique O(1)
              </h2>
              <div className="row">
                {SCI_ROUNDING_PRESETS.map((preset) => (
                  <button
                    key={preset.label}
                    type="button"
                    className="btn btn--sm"
                    title={preset.note}
                    onClick={() => {
                      setSciN(preset.n);
                      setSciPrecision(preset.precision);
                    }}
                  >
                    {preset.label}
                  </button>
                ))}
              </div>

              <fieldset className="form-fieldset">
                <legend className="form-legend">
                  Cibles locales sci (4 approches · 0 CU)
                </legend>
                <div className="row">
                  {SCI_LOCAL_TARGETS.map((tid) => {
                    const available = isSciTargetAvailable(tid);
                    const skipReason = hasEnvTargets
                      ? env?.targets.find((t) => t.info.id === tid)?.skip_reason
                      : undefined;
                    return (
                      <label
                        key={`sci-${tid}`}
                        className={`check-pill${!available ? " text-muted" : ""}`}
                        title={
                          !available
                            ? (skipReason ?? "Cible locale indisponible")
                            : undefined
                        }
                      >
                        <input
                          type="checkbox"
                          disabled={!available}
                          checked={available && sciTargets.includes(tid)}
                          onChange={() =>
                            setSciTargets((prev) =>
                              prev.includes(tid)
                                ? prev.filter((x) => x !== tid)
                                : [...prev, tid],
                            )
                          }
                        />
                        <span className="mono-num">{tid}</span>
                        {TARGET_SHORT_LABELS[tid] && (
                          <span className="target-sublabel">
                            {TARGET_SHORT_LABELS[tid]}
                          </span>
                        )}
                      </label>
                    );
                  })}
                </div>
              </fieldset>

              {noSciTargetsSelected && (
                <p className="form-error" role="status">
                  Sélectionnez au moins une cible locale disponible pour le
                  laboratoire sci O(1).
                </p>
              )}

              <div className="row">
                <label className="row">
                  <span>N :</span>
                  <input
                    type="text"
                    className="input mono-num"
                    aria-label="Indice N labo sci"
                    aria-invalid={!sciNValidation.ok}
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    value={sciN}
                    onChange={(e) => setSciN(e.target.value)}
                  />
                </label>
                <label className="row">
                  <span>Précision P (1..34) :</span>
                  <input
                    type="number"
                    min={1}
                    max={34}
                    className="input mono-num"
                    aria-label="Précision P labo sci"
                    value={sciPrecision}
                    onChange={(e) => setSciPrecision(Number(e.target.value))}
                  />
                </label>
                <button
                  type="submit"
                  className="btn btn--primary btn--sm"
                  disabled={
                    submitting || !sciNValidation.ok || noSciTargetsSelected
                  }
                >
                  Comparer sci inter-modules
                </button>
              </div>
            </form>

            {sciJobId && (
              <ActiveJobBar
                jobId={sciJobId}
                title="Suivi laboratoire sci O(1)"
                defaultLogsExpanded={true}
                onJobCompleted={handleSciCompleted}
                connectFn={connectFn}
              />
            )}

            {(sciParity?.evaluated || sciResults.length > 0) && (
              <section
                className="card bp-frame"
                aria-label="Résultats parité sci O(1)"
              >
                {sciParity?.evaluated && (
                  <div
                    className={`banner ${sciParity.unanimous ? "banner--ok" : "banner--error"}`}
                    role={sciParity.unanimous ? "status" : "alert"}
                  >
                    <div className="row">
                      <StatusBadge
                        variant={
                          sciParity.unanimous ? "parity_ok" : "parity_fail"
                        }
                      />
                      {sciParity.value && (
                        <strong className="mono-num">{sciParity.value}</strong>
                      )}
                    </div>
                    {!sciParity.unanimous &&
                      sciParity.divergent_groups &&
                      sciParity.divergent_groups.length > 0 && (
                        <div className="stack gap-1 mono-num text-xs">
                          {sciParity.divergent_groups.map((grp, idx) => (
                            <div key={idx}>
                              [{grp.targets.join(", ")}] → {grp.value}
                            </div>
                          ))}
                        </div>
                      )}
                  </div>
                )}

                {sciResults.length > 0 && (
                  <DataTable
                    caption="Comparaison notation scientifique sci inter-modules"
                    columns={SCI_RESULT_COLUMNS}
                    rows={sciResults}
                    rowKey={(row) => row.target_id}
                  />
                )}
              </section>
            )}
          </div>
        )}
      </div>

      {/* Onglet 4 : Inspecteur .fibc/.fibc.zst */}
      <div
        id="conformance-panel-fibc"
        role="tabpanel"
        aria-labelledby="conformance-tab-fibc"
        className="tabpanel"
        hidden={activeTab !== "fibc"}
      >
        {(mountedTabs.has("fibc") || activeTab === "fibc") && (
          <FibcInspectorView connectFn={connectFn} />
        )}
      </div>
    </div>
  );
}
