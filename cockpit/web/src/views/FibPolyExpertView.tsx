import { useEffect, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatDurationMs } from "../lib/format";
import type { ErrorCode, GitRefEntry, TargetID } from "../types/api";

type PolyLang = "go" | "rust" | "ts" | "py";
type DiffDimension = "grammaire" | "valeurs" | "environnement" | "descripteurs";
type EchelleScale = "1M" | "10M" | "100M" | "1B" | "10B";

const ALL_LANGS: readonly PolyLang[] = ["go", "rust", "ts", "py"];
const ALL_SCALES: readonly EchelleScale[] = ["1M", "10M", "100M", "1B", "10B"];

export interface DifferentielGroupResult {
  signature: string;
  langs: PolyLang[];
}

export interface EchelleCellResult {
  lang: PolyLang;
  scale: EchelleScale;
  pass: boolean;
  calc_ms: number | null;
  wall_ms: number;
  certified_badges?: string[];
}

export interface FibPolyExpertViewProps {
  initialDiffGroups?: DifferentielGroupResult[];
  initialDiffExitCode?: number;
  initialEchelleCells?: EchelleCellResult[];
}

export function FibPolyExpertView({
  initialDiffGroups = [],
  initialDiffExitCode = 0,
  initialEchelleCells = [],
}: FibPolyExpertViewProps) {
  const { env, setActiveJobId, announcePolite } = useCockpitState();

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

  // 3. Echelle
  const [echelleLangs, setEchelleLangs] = useState<PolyLang[]>(["go", "rust"]);
  const [echelleScales, setEchelleScales] = useState<EchelleScale[]>([
    "1M",
    "10M",
    "100M",
  ]);

  // 4. Bench A/B & nettoyage
  const [gitRefs, setGitRefs] = useState<GitRefEntry[]>([]);
  const [benchContre, setBenchContre] = useState("");
  const [benchRuns, setBenchRuns] = useState(100);
  const [cleaning, setCleaning] = useState(false);
  const [cleanNotice, setCleanNotice] = useState<string | null>(null);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);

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

  const handleRunMatrix = async (e: React.FormEvent) => {
    e.preventDefault();
    if (matrixLangs.length === 0) return;
    setSubmitting(true);
    setError(null);
    try {
      const targets: TargetID[] = matrixLangs.map((l) => `poly:${l}` as TargetID);
      const accepted = await cockpitApi.createRun({
        mode: matrixMode,
        n: matrixMode === "single" ? matrixN.trim() : undefined,
        list_spec: matrixMode === "list" ? matrixN.trim() : undefined,
        targets,
        format: matrixFormat,
        fibpoly: matrixMode === "single" ? { algo: matrixAlgo } : undefined,
      });
      setActiveJobId(accepted.job_id);
      announcePolite("Exécution matrice FibPolyglotte lancée.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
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
      setActiveJobId(accepted.job_id);
      announcePolite("Console différentielle lancée.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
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
      setActiveJobId(accepted.job_id);
      announcePolite("Certification echelle.ts lancée.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunBench = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.startFibPolyBench({
        contre: benchContre.trim() || undefined,
        runs: benchRuns,
      });
      setActiveJobId(accepted.job_id);
      announcePolite("Banc FibPolyglotte lancé.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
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
        "Nettoyage effectué via node contracts/bench.ts --nettoyer (K10, jonction node_modules préservée).",
      );
      announcePolite("Nettoyage .build/revisions terminé.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setCleaning(false);
    }
  };

  const isOddAbRuns =
    benchContre.trim().length > 0 && benchRuns % 2 === 1;
  const roundedAbRuns = isOddAbRuns ? Math.max(2, benchRuns + 1) : benchRuns;

  const matrixNumeric = /^[0-9]+$/.test(matrixN.trim())
    ? BigInt(matrixN.trim())
    : 0n;
  const warnPySlow = matrixLangs.includes("py") && matrixNumeric > 10_000_000n;
  const warnQuadratic =
    matrixMode === "single" &&
    (matrixAlgo === "iterative" || matrixAlgo === "all") &&
    matrixNumeric > 200_000n;

  return (
    <div className="stack">
      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      {/* 1. Matrice 4 langages */}
      <form
        className="card card--poly"
        onSubmit={(e) => void handleRunMatrix(e)}
        aria-label="Matrice 4 langages FibPolyglotte"
      >
        <div className="row" style={{ justifyContent: "space-between" }}>
          <h2 className="card-title">Matrice 4 langages (post-ADR-0006 · 549 tests)</h2>
          <StatusBadge variant="poly" />
        </div>

        <div className="row">
          {ALL_LANGS.map((lang) => (
            <label key={lang} className="row" style={{ cursor: "pointer" }}>
              <input
                type="checkbox"
                checked={matrixLangs.includes(lang)}
                onChange={() =>
                  toggleInList(matrixLangs, lang, setMatrixLangs)
                }
              />
              <span className="mono-num">poly:{lang}</span>
            </label>
          ))}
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

          <select
            className="select"
            value={matrixFormat}
            onChange={(e) =>
              setMatrixFormat(e.target.value as "bin" | "sci" | "none")
            }
          >
            <option value="bin">bin</option>
            <option value="sci">exp / sci</option>
            <option value="none">none (calcul pur)</option>
          </select>

          <button
            type="submit"
            className="btn btn--primary btn--sm"
            disabled={submitting || matrixLangs.length === 0}
          >
            Exécuter matrice
          </button>
        </div>

        {matrixMode === "list" && matrixFormat !== "none" && (
          <StatusBadge variant="compute_ms_includes_io" />
        )}
        {warnPySlow && (
          <div className="banner banner--warn" role="status">
            K08 : poly:py (Karatsuba monothread) est lent au-delà de 10M.
          </div>
        )}
        {warnQuadratic && (
          <div className="banner banner--warn" role="status">
            K11 : {matrixAlgo} (O(n^2)) nécessite une confirmation au-delà de 200 000.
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
          <h2 className="card-title">Console différentielle (differentiel.ts)</h2>
          <div className="row">
            {ALL_LANGS.map((lang) => (
              <label key={`diff-${lang}`} className="row" style={{ cursor: "pointer" }}>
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
                  className="row"
                  title={
                    disabledOnWin
                      ? "Dimension descripteurs indisponible sous Windows (K09)"
                      : undefined
                  }
                  style={{
                    opacity: disabledOnWin ? 0.5 : 1,
                    cursor: disabledOnWin ? "not-allowed" : "pointer",
                  }}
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
                    {disabledOnWin ? " (indisponible Windows — K09)" : ""}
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
                style={{ width: "70px" }}
                value={tokensK}
                onChange={(e) => setTokensK(Number(e.target.value))}
              />
            </label>
            <label className="row">
              <span>--revision :</span>
              <input
                type="text"
                className="input mono-num"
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

          {initialDiffExitCode === 3 && (
            <ErrorActionBanner
              code="ERR_SUITE_FAILED"
              message="differentiel.ts a retourné exit 3 (witness rouge ou échec build/extraction)."
            />
          )}

          {initialDiffGroups.length > 0 && (
            <div className="stack" style={{ gap: "6px" }}>
              <strong style={{ fontSize: "0.82rem" }}>
                Groupes symétriques (sans arbitre) :
              </strong>
              {initialDiffGroups.map((grp, idx) => (
                <div key={idx} className="mono-num" style={{ fontSize: "0.8rem" }}>
                  Groupe {idx + 1} : [{grp.langs.join(", ")}] — {grp.signature}
                </div>
              ))}
            </div>
          )}
        </form>

        {/* 3. Certification & scaling (echelle.ts) */}
        <form
          className="card"
          onSubmit={(e) => void handleRunEchelle(e)}
          aria-label="Certification echelle.ts"
        >
          <h2 className="card-title">Certification &amp; scaling (echelle.ts)</h2>
          <div className="row">
            {ALL_LANGS.map((lang) => (
              <label key={`ech-${lang}`} className="row" style={{ cursor: "pointer" }}>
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
              <label key={sc} className="row" style={{ cursor: "pointer" }}>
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

          {initialEchelleCells.length > 0 && (
            <table className="data-table">
              <thead>
                <tr>
                  <th>Langage</th>
                  <th>Palier</th>
                  <th>Statut</th>
                  <th>calcMs</th>
                  <th>wallMs</th>
                </tr>
              </thead>
              <tbody>
                {initialEchelleCells.map((cell) => (
                  <tr key={`${cell.lang}-${cell.scale}`}>
                    <td className="mono-num">{cell.lang}</td>
                    <td className="mono-num">{cell.scale}</td>
                    <td>
                      <StatusBadge
                        variant={cell.pass ? "ready" : "failed"}
                        label={cell.pass ? "PASS" : "FAIL"}
                      />
                    </td>
                    <td className="mono-num">{formatDurationMs(cell.calc_ms)}</td>
                    <td className="mono-num">{formatDurationMs(cell.wall_ms)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </form>
      </div>

      {/* 4. Banc A/B apparié (bench.ts --contre REF) & Nettoyage sûr K10 */}
      <section className="card" aria-label="Banc A/B bench.ts et nettoyage">
        <div className="row" style={{ justifyContent: "space-between" }}>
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
              style={{ width: "80px" }}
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
              Mode A/B apparié : mesure uniquement le temps <strong>wall</strong> (jamais --time).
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
      </section>
    </div>
  );
}
