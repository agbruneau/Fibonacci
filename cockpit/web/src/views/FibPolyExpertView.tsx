import { useCallback, useEffect, useMemo, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useEnv } from "../hooks/useEnv";
import { useJobs } from "../hooks/useJobs";
import { useNavUi } from "../hooks/useNavUi";
import { toViewError, type ViewErrorState } from "../lib/errors";
import { formatDurationMs } from "../lib/format";
import { getTargetSublabel } from "../lib/indicatorsO1";
import { parseListSpecCount, validateUint64 } from "../lib/validators";
import type {
  DifferentielResult,
  EchelleResult,
  FibPolyBenchABRow,
  FibPolyBenchResult,
  GitRefEntry,
  JobRecord,
  ParityResult,
  TargetExecutionResult,
  TargetID,
} from "../types/api";

type PolyLang = "go" | "rust" | "ts" | "py";
type DiffDimension = "grammaire" | "valeurs" | "environnement" | "descripteurs";
type EchelleScale = "1M" | "10M" | "100M" | "1B" | "10B";

const ALL_LANGS: readonly PolyLang[] = ["go", "rust", "ts", "py"];
const ALL_SCALES: readonly EchelleScale[] = ["1M", "10M", "100M", "1B", "10B"];

export interface DifferentielGroupResult {
  signature: string;
  langs: string[];
  dimension?: string;
  entry?: string;
}

export interface EchelleCellResult {
  lang: string;
  scale: string;
  pass: boolean;
  calc_ms: number | null;
  wall_ms: number | null;
  certified_badges?: string[];
}

interface PolyAbDisplayRow {
  target: string;
  row: FibPolyBenchABRow;
}

interface PolyStdDisplayRow {
  scenario: string;
  target: string;
  wall_ms: number;
  compute_ms: number | null;
}

function mapDifferentielToGroups(
  result: DifferentielResult,
): DifferentielGroupResult[] {
  const gaps = result.report?.gaps ?? [];
  const out: DifferentielGroupResult[] = [];
  for (const gap of gaps) {
    for (const grp of gap.groups ?? []) {
      const preview =
        grp.stdout_head || grp.stderr_head || grp.raw_preview || "—";
      const sig = `exit=${grp.exit_code ?? "null"} · ${grp.stdout_kind} (${grp.stdout_bytes} o) · ${preview}`;
      out.push({
        langs: grp.targets,
        signature: sig,
        dimension: gap.dimension,
        entry: gap.entry,
      });
    }
  }
  return out;
}

function mapEchelleToCells(result: EchelleResult): EchelleCellResult[] {
  const cells = result.report?.cells ?? [];
  return cells.map((cell) => {
    const badges: string[] = [];
    if (cell.badges?.f2000_ok) badges.push("F(2000)");
    if (cell.badges?.mod_1e9p7_ok) badges.push("mod 10^9+7");
    if (cell.badges?.mod_998244353_ok) badges.push("mod 998244353");
    if (cell.badges?.low64_ok) badges.push("low64");
    if (cell.badges?.bitlen_ok) badges.push("bitlen");
    if (cell.badges?.exp_ok) badges.push("exp");
    return {
      lang: cell.target.replace(/^poly:/, ""),
      scale: cell.scale_label || cell.n,
      pass: cell.ok,
      calc_ms: cell.calc_ms,
      wall_ms: cell.wall_ms,
      certified_badges: badges,
    };
  });
}

const MATRIX_RESULT_COLUMNS: readonly DataTableColumn<TargetExecutionResult>[] = [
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
  {
    key: "hash",
    header: "SHA-256 / sci",
    cellClassName: "mono-num text-xs",
    render: (row) => row.sci ?? (row.sha256 ? row.sha256.slice(0, 16) : "—"),
  },
];

const DIFF_GROUP_COLUMNS: readonly DataTableColumn<DifferentielGroupResult>[] = [
  {
    key: "group",
    header: "Groupe",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (_row, idx) => `Groupe ${idx + 1}`,
  },
  {
    key: "scope",
    header: "Dimension / Entrée",
    cellClassName: "mono-num text-xs",
    render: (row) =>
      row.dimension || row.entry
        ? `${row.dimension ?? "—"} · ${row.entry ?? "—"}`
        : "—",
  },
  {
    key: "langs",
    header: "Cibles",
    cellClassName: "mono-num font-semibold",
    render: (row) => `[${row.langs.join(", ")}]`,
  },
  {
    key: "signature",
    header: "Signature observée",
    cellClassName: "mono-num text-xs",
    render: (row) => row.signature,
  },
];

const ECHELLE_COLUMNS: readonly DataTableColumn<EchelleCellResult>[] = [
  {
    key: "lang",
    header: "Langage",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (cell) => cell.lang,
  },
  {
    key: "scale",
    header: "Palier",
    cellClassName: "mono-num",
    render: (cell) => cell.scale,
  },
  {
    key: "status",
    header: "Statut",
    render: (cell) => (
      <StatusBadge
        variant={cell.pass ? "ready" : "failed"}
        label={cell.pass ? "PASS" : "FAIL"}
      />
    ),
  },
  {
    key: "calc",
    header: "calcMs",
    cellClassName: "mono-num",
    render: (cell) => formatDurationMs(cell.calc_ms),
  },
  {
    key: "wall",
    header: "wallMs",
    cellClassName: "mono-num",
    render: (cell) => formatDurationMs(cell.wall_ms),
  },
];

const POLY_BENCH_STD_COLUMNS: readonly DataTableColumn<PolyStdDisplayRow>[] = [
  {
    key: "scenario",
    header: "Scénario",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (row) => row.scenario,
  },
  {
    key: "target",
    header: "Cible",
    cellClassName: "mono-num",
    render: (row) => row.target,
  },
  {
    key: "wall",
    header: "wall_ms",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.wall_ms),
  },
  {
    key: "compute",
    header: "compute_ms",
    cellClassName: "mono-num",
    render: (row) => formatDurationMs(row.compute_ms),
  },
];

const POLY_BENCH_AB_COLUMNS: readonly DataTableColumn<PolyAbDisplayRow>[] = [
  {
    key: "target",
    header: "Cible",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (item) => item.target,
  },
  {
    key: "scenario",
    header: "Scénario",
    cellClassName: "mono-num",
    render: (item) => item.row.scenario,
  },
  {
    key: "medA",
    header: "Médiane A",
    cellClassName: "mono-num",
    render: (item) => formatDurationMs(item.row.median_a_ms),
  },
  {
    key: "medB",
    header: "Médiane B",
    cellClassName: "mono-num",
    render: (item) => formatDurationMs(item.row.median_b_ms),
  },
  {
    key: "delta",
    header: "Écart %",
    cellClassName: "mono-num",
    render: (item) => {
      const pct = item.row.percent_diff;
      const isGain = pct < 0;
      return (
        <span
          className={isGain ? "chart-delta--gain" : "chart-delta--regression"}
        >
          {isGain ? "▼ " : "▲ "}
          {pct > 0 ? `+${pct.toFixed(1)}` : pct.toFixed(1)} %
        </span>
      );
    },
  },
  {
    key: "pairs",
    header: "Paires gagnées",
    cellClassName: "mono-num",
    render: (item) => `${item.row.faster_count}/${item.row.total_pairs}`,
  },
];

export interface FibPolyExpertViewProps {
  initialDiffGroups?: DifferentielGroupResult[];
  initialDiffExitCode?: number;
  initialEchelleCells?: EchelleCellResult[];
  initialBenchResult?: FibPolyBenchResult | null;
  connectFn?: typeof connectSseStream;
}

export function FibPolyExpertView({
  initialDiffGroups = [],
  initialDiffExitCode = 0,
  initialEchelleCells = [],
  initialBenchResult = null,
  connectFn,
}: FibPolyExpertViewProps) {
  const { env } = useEnv();
  const { setActiveJobId } = useJobs();
  const { announcePolite, announceAssertive } = useNavUi();

  const isWindows = (env?.host_os ?? "").toLowerCase() === "windows";

  // 1. Matrice 4 langages
  const [matrixLangs, setMatrixLangs] = useState<PolyLang[]>(["go", "rust"]);
  const [matrixMode, setMatrixMode] = useState<"single" | "list">("single");
  const [matrixN, setMatrixN] = useState("1000000");
  const [matrixAlgo, setMatrixAlgo] = useState<
    "fast" | "matrix" | "iterative" | "all"
  >("fast");
  const [matrixFormat, setMatrixFormat] = useState<"bin" | "sci" | "none">(
    "bin",
  );
  const [overrideWarnings, setOverrideWarnings] = useState(false);
  const [matrixResults, setMatrixResults] = useState<TargetExecutionResult[]>(
    [],
  );
  const [matrixParity, setMatrixParity] = useState<ParityResult | null>(null);

  // 2. Console différentielle
  const [diffLangs, setDiffLangs] = useState<PolyLang[]>([
    "go",
    "rust",
    "ts",
    "py",
  ]);
  const [diffDimensions, setDiffDimensions] = useState<DiffDimension[]>([
    "grammaire",
    "valeurs",
    "environnement",
  ]);
  const [tokensK, setTokensK] = useState(2);
  const [diffRevision, setDiffRevision] = useState("");
  const [diffGroups, setDiffGroups] =
    useState<DifferentielGroupResult[]>(initialDiffGroups);
  const [diffExitCode, setDiffExitCode] = useState<number>(initialDiffExitCode);

  // 3. Echelle
  const [echelleLangs, setEchelleLangs] = useState<PolyLang[]>(["go", "rust"]);
  const [echelleScales, setEchelleScales] = useState<EchelleScale[]>([
    "1M",
    "10M",
    "100M",
  ]);
  const [echelleCells, setEchelleCells] =
    useState<EchelleCellResult[]>(initialEchelleCells);

  // 4. Bench A/B & nettoyage
  const [gitRefs, setGitRefs] = useState<GitRefEntry[]>([]);
  const [benchContre, setBenchContre] = useState("");
  const [benchRuns, setBenchRuns] = useState(100);
  const [benchResult, setBenchResult] = useState<FibPolyBenchResult | null>(
    initialBenchResult,
  );
  const [cleaning, setCleaning] = useState(false);
  const [cleanNotice, setCleanNotice] = useState<string | null>(null);

  const [localJobId, setLocalJobId] = useState<string | null>(null);
  const [localJobLabel, setLocalJobLabel] = useState("Suivi FibPolyglotte");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ViewErrorState | null>(null);

  useEffect(() => {
    void cockpitApi
      .getGitRefs()
      .then((res) => setGitRefs(res.refs ?? []))
      .catch(() => undefined);
  }, []);

  const toggleInList = <T,>(
    current: T[],
    item: T,
    setter: (next: T[]) => void,
  ) => {
    setter(
      current.includes(item)
        ? current.filter((x) => x !== item)
        : [...current, item],
    );
  };

  const matrixInputValidation = useMemo(() => {
    if (matrixMode === "single") {
      return validateUint64(matrixN);
    }
    return parseListSpecCount(matrixN);
  }, [matrixMode, matrixN]);

  const matrixNumeric = useMemo(() => {
    if (!matrixInputValidation.ok) return 0n;
    if (matrixMode === "single") {
      return matrixInputValidation.value as bigint;
    }
    return (matrixInputValidation.value as { count: number; maxN: bigint })
      .maxN;
  }, [matrixInputValidation, matrixMode]);

  const warnPySlow = matrixLangs.includes("py") && matrixNumeric > 10_000_000n;
  const warnQuadratic =
    matrixMode === "single" &&
    (matrixAlgo === "iterative" || matrixAlgo === "all") &&
    matrixNumeric > 200_000n;
  const hasBlockingWarning = warnPySlow || warnQuadratic;

  const handleRunMatrix = async (e: React.FormEvent) => {
    e.preventDefault();
    if (matrixLangs.length === 0) return;
    if (!matrixInputValidation.ok) {
      announceAssertive(matrixInputValidation.message);
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const targets: TargetID[] = matrixLangs.map(
        (l) => `poly:${l}` as TargetID,
      );
      const accepted = await cockpitApi.createRun({
        mode: matrixMode,
        n: matrixMode === "single" ? matrixN.trim() : undefined,
        list_spec: matrixMode === "list" ? matrixN.trim() : undefined,
        targets,
        format: matrixFormat,
        override_warnings:
          hasBlockingWarning && overrideWarnings ? true : undefined,
        fibpoly: matrixMode === "single" ? { algo: matrixAlgo } : undefined,
      });
      setLocalJobLabel("Suivi matrice FibPolyglotte");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Exécution matrice FibPolyglotte lancée.");
    } catch (err) {
      const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur matrice FibPolyglotte");
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunDifferentiel = async (e: React.FormEvent) => {
    e.preventDefault();
    if (diffLangs.length < 2) return;
    setSubmitting(true);
    setError(null);
    try {
      const dims = isWindows
        ? diffDimensions.filter((d) => d !== "descripteurs")
        : diffDimensions;
      const accepted = await cockpitApi.startFibPolyDifferentiel({
        langs: diffLangs,
        dimensions: dims,
        tokens_k: tokensK,
        revision: diffRevision.trim() || undefined,
      });
      setLocalJobLabel("Suivi console différentielle (differentiel.ts)");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Console différentielle lancée.");
    } catch (err) {
      const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur differentiel.ts");
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunEchelle = async (e: React.FormEvent) => {
    e.preventDefault();
    if (echelleLangs.length === 0 || echelleScales.length === 0) return;
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startFibPolyEchelle({
        langs: echelleLangs,
        scales: echelleScales,
      });
      setLocalJobLabel("Suivi certification echelle.ts");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Certification echelle.ts lancée.");
    } catch (err) {
      const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur echelle.ts");
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunBench = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!Number.isInteger(benchRuns) || benchRuns < 1) {
      setError({
        code: "ERR_USAGE",
        message: "--runs doit être un entier >= 1.",
      });
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startFibPolyBench({
        contre: benchContre.trim() || undefined,
        runs: benchRuns,
      });
      setLocalJobLabel("Suivi banc bench.ts");
      setLocalJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite("Banc FibPolyglotte lancé.");
    } catch (err) {
      const mapped = toViewError(err, "ERR_RUNTIME_IO", "Erreur bench.ts");
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleCleanRevisions = async () => {
    setCleaning(true);
    setError(null);
    setCleanNotice(null);
    try {
      await cockpitApi.cleanFibPolyRevisions();
      setCleanNotice(
        "Nettoyage effectué via node contracts/bench.ts --nettoyer (jonction node_modules préservée).",
      );
      announcePolite("Nettoyage .build/revisions terminé.");
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Erreur nettoyage .build/revisions",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setCleaning(false);
    }
  };

  const handleJobCompleted = useCallback((completedJob: JobRecord) => {
    if (
      completedJob.extra_kind === "differentiel" &&
      completedJob.extra_result
    ) {
      const diffPayload = completedJob.extra_result as DifferentielResult;
      setDiffExitCode(diffPayload.exit_code);
      setDiffGroups(mapDifferentielToGroups(diffPayload));
      return;
    }
    if (completedJob.extra_kind === "echelle" && completedJob.extra_result) {
      const echPayload = completedJob.extra_result as EchelleResult;
      setEchelleCells(mapEchelleToCells(echPayload));
      return;
    }
    if (
      completedJob.extra_kind === "fibpoly_bench" &&
      completedJob.extra_result
    ) {
      const benchPayload = completedJob.extra_result as FibPolyBenchResult;
      setBenchResult(benchPayload);
      return;
    }
    if (completedJob.results.length > 0) {
      setMatrixResults(completedJob.results);
      setMatrixParity(completedJob.parity ?? null);
    }
  }, []);

  const handleErrorAction = (action: ErrorActionId) => {
    if (action === "confirm_override_warnings") {
      setOverrideWarnings(true);
      setError(null);
    }
  };

  const isOddAbRuns =
    benchContre.trim().length > 0 && benchRuns % 2 === 1;
  const roundedAbRuns = isOddAbRuns ? Math.max(2, benchRuns + 1) : benchRuns;

  const polyBenchStdRows = useMemo<PolyStdDisplayRow[]>(() => {
    if (!benchResult?.report?.standard_rows) return [];
    return benchResult.report.standard_rows.flatMap((row) =>
      row.entries.map((entry) => ({
        scenario: row.scenario,
        target: entry.target,
        wall_ms: entry.wall_ms,
        compute_ms: entry.compute_ms,
      })),
    );
  }, [benchResult]);

  const polyBenchAbRows = useMemo<PolyAbDisplayRow[]>(() => {
    if (!benchResult?.report?.ab_targets) return [];
    return benchResult.report.ab_targets.flatMap((t) =>
      t.rows.map((row) => ({ target: t.target, row })),
    );
  }, [benchResult]);

  return (
    <div className="stack">
      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
          onAction={handleErrorAction}
        />
      )}

      {localJobId && (
        <ActiveJobBar
          jobId={localJobId}
          title={localJobLabel}
          onJobCompleted={handleJobCompleted}
          connectFn={connectFn}
        />
      )}

      {/* 1. Matrice 4 langages */}
      <form
        className="card card--poly"
        data-primary-form=""
        onSubmit={(e) => void handleRunMatrix(e)}
        aria-label="Matrice 4 langages FibPolyglotte"
      >
        <div className="row justify-between">
          <h2 className="card-title">
            Matrice 4 langages (contrat unifié · 549 tests)
          </h2>
          <StatusBadge variant="poly" />
        </div>

        <div className="row">
          {ALL_LANGS.map((lang) => {
            const targetId = `poly:${lang}` as TargetID;
            return (
              <label key={lang} className="check-pill check-pill--target">
                <input
                  type="checkbox"
                  checked={matrixLangs.includes(lang)}
                  onChange={() =>
                    toggleInList(matrixLangs, lang, setMatrixLangs)
                  }
                />
                <span className="target-pill-text">
                  <span className="mono-num">{targetId}</span>
                  <span className="target-sublabel">
                    {getTargetSublabel(targetId)}
                  </span>
                </span>
              </label>
            );
          })}
        </div>

        <div className="row">
          <select
            className="select"
            aria-label="Mode matrice FibPolyglotte"
            value={matrixMode}
            onChange={(e) =>
              setMatrixMode(e.target.value as "single" | "list")
            }
          >
            <option value="single">Terme unique</option>
            <option value="list">--list</option>
          </select>

          <input
            type="text"
            className="input mono-num"
            aria-label="Valeur N matrice FibPolyglotte"
            aria-invalid={!matrixInputValidation.ok}
            autoCorrect="off"
            autoCapitalize="none"
            spellCheck={false}
            value={matrixN}
            onChange={(e) => setMatrixN(e.target.value)}
          />

          <select
            className="select"
            aria-label="Algorithme FibPolyglotte"
            disabled={matrixMode === "list"}
            value={matrixAlgo}
            onChange={(e) =>
              setMatrixAlgo(
                e.target.value as "fast" | "matrix" | "iterative" | "all",
              )
            }
          >
            <option value="fast">fast</option>
            <option value="matrix">matrix</option>
            <option value="iterative">iterative (O(n^2))</option>
            <option value="all">all (inclut iterative)</option>
          </select>

          <label className="row">
            <span className="form-label">Format :</span>
            <select
              className="select"
              aria-label="Format sortie matrice FibPolyglotte"
              value={matrixFormat}
              onChange={(e) =>
                setMatrixFormat(e.target.value as "bin" | "sci" | "none")
              }
            >
              <option value="bin">bin</option>
              <option value="sci">exp / sci</option>
              <option value="none">none (calcul pur)</option>
            </select>
          </label>

          <button
            type="submit"
            className="btn btn--primary btn--sm"
            disabled={submitting || matrixLangs.length === 0}
          >
            Exécuter matrice
          </button>
        </div>

        {!matrixInputValidation.ok && (
          <p className="form-error" role="status">
            {matrixInputValidation.message}
          </p>
        )}

        {matrixMode === "list" && matrixFormat !== "none" && (
          <StatusBadge variant="compute_ms_includes_io" />
        )}
        {warnPySlow && (
          <div className="banner banner--warn" role="status">
            Avertissement : poly:py (Karatsuba monothread) est lent au-delà de
            10M.
          </div>
        )}
        {warnQuadratic && (
          <div className="banner banner--warn" role="status">
            Avertissement : l&apos;algorithme {matrixAlgo} en O(n²) nécessite
            une confirmation au-delà de 200 000.
          </div>
        )}
        {hasBlockingWarning && (
          <label className="check-pill">
            <input
              type="checkbox"
              checked={overrideWarnings}
              onChange={(e) => setOverrideWarnings(e.target.checked)}
            />
            <span>
              Confirmer l&apos;exécution malgré l&apos;avertissement de durée
            </span>
          </label>
        )}

        {matrixResults.length > 0 && (
          <div className="stack gap-2">
            {matrixParity?.evaluated && (
              <div className="row">
                <StatusBadge
                  variant={matrixParity.unanimous ? "parity_ok" : "parity_fail"}
                />
                {matrixParity.value && (
                  <code className="mono-num text-xs">{matrixParity.value}</code>
                )}
              </div>
            )}
            <DataTable
              caption="Résultats matrice 4 langages FibPolyglotte"
              columns={MATRIX_RESULT_COLUMNS}
              rows={matrixResults}
              rowKey={(r) => r.target_id}
            />
          </div>
        )}
      </form>

      <div className="grid-2">
        {/* 2. Console différentielle (differentiel.ts) */}
        <form
          className="card"
          onSubmit={(e) => void handleRunDifferentiel(e)}
          aria-label="Console différentielle FibPolyglotte"
        >
          <h2 className="card-title">
            Console différentielle (differentiel.ts)
          </h2>
          <div className="row">
            {ALL_LANGS.map((lang) => (
              <label key={`diff-${lang}`} className="check-pill">
                <input
                  type="checkbox"
                  checked={diffLangs.includes(lang)}
                  onChange={() => toggleInList(diffLangs, lang, setDiffLangs)}
                />
                <span className="mono-num">{lang}</span>
              </label>
            ))}
          </div>

          <div className="row">
            {(
              ["grammaire", "valeurs", "environnement", "descripteurs"] as const
            ).map((dim) => {
              const disabledOnWin = dim === "descripteurs" && isWindows;
              return (
                <label
                  key={dim}
                  className={`check-pill${disabledOnWin ? " text-muted" : ""}`}
                  title={
                    disabledOnWin
                      ? "Dimension descripteurs réservée à POSIX (indisponible sous Windows)"
                      : undefined
                  }
                >
                  <input
                    type="checkbox"
                    aria-label={dim}
                    disabled={disabledOnWin}
                    checked={!disabledOnWin && diffDimensions.includes(dim)}
                    onChange={() =>
                      toggleInList(diffDimensions, dim, setDiffDimensions)
                    }
                  />
                  <span>
                    {dim}
                    {disabledOnWin ? " (indisponible sous Windows)" : ""}
                  </span>
                </label>
              );
            })}
          </div>

          <div className="row">
            <label className="row">
              <span>--jetons :</span>
              <input
                type="number"
                min={0}
                className="input mono-num"
                value={tokensK}
                onChange={(e) => setTokensK(Number(e.target.value))}
              />
            </label>
            <label className="row">
              <span>--revision :</span>
              <input
                type="text"
                className="input mono-num"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                placeholder="optionnel"
                value={diffRevision}
                onChange={(e) => setDiffRevision(e.target.value)}
              />
            </label>
            <button
              type="submit"
              className="btn btn--primary btn--sm"
              disabled={submitting || diffLangs.length < 2}
            >
              Lancer différentiel
            </button>
          </div>

          {diffExitCode === 3 && (
            <ErrorActionBanner
              code="ERR_SUITE_FAILED"
              message="differentiel.ts a retourné exit 3 (witness rouge ou échec build/extraction)."
            />
          )}

          {diffGroups.length > 0 && (
            <DataTable
              caption="Groupes symétriques (sans arbitre) — differentiel.ts"
              columns={DIFF_GROUP_COLUMNS}
              rows={diffGroups}
              rowKey={(grp, idx) => `${grp.langs.join("-")}-${idx}`}
            />
          )}
        </form>

        {/* 3. Certification & scaling (echelle.ts) */}
        <form
          className="card"
          onSubmit={(e) => void handleRunEchelle(e)}
          aria-label="Certification echelle.ts"
        >
          <h2 className="card-title">
            Certification &amp; scaling (echelle.ts)
          </h2>
          <div className="row">
            {ALL_LANGS.map((lang) => (
              <label key={`ech-${lang}`} className="check-pill">
                <input
                  type="checkbox"
                  aria-label={`echelle-${lang}`}
                  checked={echelleLangs.includes(lang)}
                  onChange={() =>
                    toggleInList(echelleLangs, lang, setEchelleLangs)
                  }
                />
                <span className="mono-num">{lang}</span>
              </label>
            ))}
          </div>
          <div className="row">
            {ALL_SCALES.map((sc) => (
              <label key={sc} className="check-pill">
                <input
                  type="checkbox"
                  aria-label={`scale-${sc}`}
                  checked={echelleScales.includes(sc)}
                  onChange={() =>
                    toggleInList(echelleScales, sc, setEchelleScales)
                  }
                />
                <span className="mono-num">{sc}</span>
              </label>
            ))}
          </div>
          <div>
            <button
              type="submit"
              className="btn btn--primary btn--sm"
              disabled={
                submitting ||
                echelleLangs.length === 0 ||
                echelleScales.length === 0
              }
            >
              Lancer echelle.ts
            </button>
          </div>

          {echelleCells.length > 0 && (
            <DataTable
              caption="Matrice de certification echelle.ts"
              columns={ECHELLE_COLUMNS}
              rows={echelleCells}
              rowKey={(cell, idx) => `${cell.lang}-${cell.scale}-${idx}`}
            />
          )}
        </form>
      </div>

      {/* 4. Banc A/B apparié (bench.ts --contre REF) & Nettoyage sûr K10 */}
      <section className="card" aria-label="Banc A/B bench.ts et nettoyage">
        <div className="row justify-between">
          <h2 className="card-title">
            Banc A/B apparié (bench.ts --contre REF) &amp; Nettoyage sûr
          </h2>
          <button
            type="button"
            className="btn btn--danger btn--sm"
            disabled={cleaning}
            onClick={() => void handleCleanRevisions()}
          >
            {cleaning ? "Nettoyage..." : "Nettoyer .build/revisions"}
          </button>
        </div>

        <form className="row" onSubmit={(e) => void handleRunBench(e)}>
          <label className="row">
            <span>--contre REF :</span>
            <input
              type="text"
              list="poly-git-refs"
              className="input mono-num"
              aria-label="Référence git --contre"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              placeholder="ex. HEAD~1"
              value={benchContre}
              onChange={(e) => setBenchContre(e.target.value)}
            />
            <datalist id="poly-git-refs">
              {gitRefs.map((ref) => (
                <option key={`${ref.kind}-${ref.name}`} value={ref.name}>
                  {ref.sha.slice(0, 8)} {ref.subject ?? ""}
                </option>
              ))}
            </datalist>
          </label>

          <label className="row">
            <span>--runs :</span>
            <input
              type="number"
              min={1}
              className="input mono-num"
              aria-label="Nombre de runs bench A/B"
              value={benchRuns}
              onChange={(e) => setBenchRuns(Number(e.target.value))}
            />
          </label>

          <button
            type="submit"
            className="btn btn--primary btn--sm"
            disabled={submitting}
          >
            Lancer bench.ts
          </button>
        </form>

        {benchContre.trim().length > 0 && (
          <div className="banner banner--warn" role="status">
            <span>
              Mode A/B apparié : mesure uniquement le temps{" "}
              <strong>wall</strong> (jamais --time).
              {isOddAbRuns
                ? ` Attention : --runs impair (${benchRuns}) sera arrondi automatiquement à ${roundedAbRuns}.`
                : ""}
            </span>
          </div>
        )}

        {cleanNotice && (
          <div className="banner banner--ok" role="status">
            <span>{cleanNotice}</span>
          </div>
        )}

        {benchResult && (
          <div className="stack gap-2">
            <div className="row text-xs mono-num text-secondary">
              <span>Mode : {benchResult.report.mode}</span>
              <span>Runs effectifs : {benchResult.report.effective_runs}</span>
              {benchResult.report.ref && (
                <span>Référence : {benchResult.report.ref}</span>
              )}
            </div>

            {polyBenchAbRows.length > 0 && (
              <DataTable
                caption="Résultats comparatifs A/B (bench.ts)"
                columns={POLY_BENCH_AB_COLUMNS}
                rows={polyBenchAbRows}
                rowKey={(item, idx) =>
                  `${item.target}-${item.row.scenario}-${idx}`
                }
              />
            )}

            {polyBenchStdRows.length > 0 && (
              <DataTable
                caption="Résultats standard (bench.ts)"
                columns={POLY_BENCH_STD_COLUMNS}
                rows={polyBenchStdRows}
                rowKey={(row, idx) => `${row.scenario}-${row.target}-${idx}`}
              />
            )}
          </div>
        )}
      </section>
    </div>
  );
}
