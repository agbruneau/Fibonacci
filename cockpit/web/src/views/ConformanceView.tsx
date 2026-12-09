import { useState } from "react";
import { ApiError, cockpitApi, downloadWithTicket } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { useJobStream } from "../hooks/useJobStream";
import { validateUint64 } from "../lib/validators";
import type { ErrorCode, TargetID } from "../types/api";
import type { SuiteTestEventPayload } from "../types/sse";
import { FibcInspectorView } from "./FibcInspectorView";

type ConformanceTab = "suites" | "identities" | "sci" | "fibc";

const FIBGPU_IDENTITY_DEFAULT_CAP = 100_000_000n;
const FIBGPU_IDENTITY_OPTIN_CAP = 1_000_000_000n;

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

export interface ConformanceViewProps {
  initialTab?: ConformanceTab;
  initialSuiteJobId?: string | null;
  initialSuiteEvents?: SuiteTestEventPayload[];
}

export function ConformanceView({
  initialTab = "suites",
  initialSuiteJobId = null,
  initialSuiteEvents = [],
}: ConformanceViewProps) {
  const { setActiveJobId, announcePolite } = useCockpitState();

  const [activeTab, setActiveTab] = useState<ConformanceTab>(initialTab);

  // Onglet 1 : Suites tests/
  const [tier, setTier] = useState<"standard" | "high" | "extreme">("standard");
  const [shortMode, setShortMode] = useState(false);
  const [packages, setPackages] = useState<
    Array<"conformance" | "highvalue" | "fibc" | "runner">
  >(["conformance", "fibc", "runner"]);
  const [runFilter, setRunFilter] = useState("");
  const [suiteJobId, setSuiteJobId] = useState<string | null>(initialSuiteJobId);
  const suiteStream = useJobStream(suiteJobId);

  // Onglet 2 : Identités croisées (FR-CONF-02, Q17)
  const [idN, setIdN] = useState("10000000");
  const [idTargets, setIdTargets] = useState<TargetID[]>([
    "fibcpu:fast",
    "poly:rust",
    "fibgpu:cpu-flint",
  ]);
  const [allowLargeTmpExport, setAllowLargeTmpExport] = useState(false);
  const [identities, setIdentities] = useState<
    Array<"recurrence" | "cassini" | "doubling" | "divisibility">
  >(["recurrence", "cassini", "doubling"]);

  // Onglet 3 : Labo sci O(1)
  const [sciN, setSciN] = useState("93");
  const [sciPrecision, setSciPrecision] = useState(7);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);

  const handleRunSuite = async (override?: {
    tier: "standard" | "high" | "extreme";
    short: boolean;
  }) => {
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
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const hasFibGpuIdentityTarget = idTargets.some((t) =>
    t.startsWith("fibgpu:"),
  );
  const idNParsed = validateUint64(idN);
  const exceedsDefaultGpuCap =
    hasFibGpuIdentityTarget &&
    idNParsed.ok &&
    idNParsed.value > FIBGPU_IDENTITY_DEFAULT_CAP;
  const exceedsHardGpuCap =
    hasFibGpuIdentityTarget &&
    idNParsed.ok &&
    idNParsed.value > FIBGPU_IDENTITY_OPTIN_CAP;
  const identityBlocked =
    !idNParsed.ok ||
    idTargets.length === 0 ||
    exceedsHardGpuCap ||
    (exceedsDefaultGpuCap && !allowLargeTmpExport);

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
      });
      setActiveJobId(accepted.job_id);
      announcePolite("Vérification d'identités croisées lancée.");
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunSciLab = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.createRun({
        mode: "single",
        n: sciN.trim(),
        targets: ["fibcpu:fast", "poly:go", "poly:rust", "fibgpu:cpu-flint"],
        format: "sci",
        precision: sciPrecision,
      });
      setActiveJobId(accepted.job_id);
      announcePolite(`Labo sci lancé (N=${sciN}, P=${sciPrecision}).`);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const displayedSuiteEvents =
    suiteStream.suiteTests.length > 0
      ? suiteStream.suiteTests
      : initialSuiteEvents;

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h1 className="view-title">
            Conformité, Identités, Labo sci &amp; Inspecteur .fibc
          </h1>
          <p className="view-subtitle">
            Suites transversales tests/ (0 CU), identités algébriques croisées et inspection streaming O(1) RAM
          </p>
        </div>
        <StatusBadge variant="0cu" />
      </div>

      <div className="row" role="tablist" aria-label="Onglets conformité">
        {(
          [
            ["suites", "Suites tests/ (0 CU)"],
            ["identities", "Identités croisées"],
            ["sci", "Labo sci O(1)"],
            ["fibc", "Inspecteur .fibc/.fibc.zst"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            aria-selected={activeTab === id}
            className={`btn${activeTab === id ? " btn--primary" : ""}`}
            onClick={() => setActiveTab(id)}
          >
            {label}
          </button>
        ))}
      </div>

      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      {/* Onglet 1 : Suites tests/ */}
      {activeTab === "suites" && (
        <section className="card" aria-label="Lanceur suites tests/">
          <div className="row" style={{ justifyContent: "space-between" }}>
            <h2 className="card-title">Lanceur de suites tests/ (go test -json · 0 CU)</h2>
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
                  setTier(e.target.value as "standard" | "high" | "extreme")
                }
              >
                <option value="standard">standard (&lt;= 10M)</option>
                <option value="high">high (100M..1B)</option>
                <option value="extreme">extreme (10B)</option>
              </select>
            </label>

            <label className="row" style={{ cursor: "pointer" }}>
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
                placeholder="ex. TestParity"
                value={runFilter}
                onChange={(e) => setRunFilter(e.target.value)}
              />
            </label>

            <button
              type="button"
              className="btn btn--sm"
              disabled={submitting}
              onClick={() => void handleRunSuite()}
            >
              Lancer la suite
            </button>
          </div>

          <div className="row">
            {(["conformance", "highvalue", "fibc", "runner"] as const).map(
              (pkg) => (
                <label key={pkg} className="row" style={{ cursor: "pointer" }}>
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

          {suiteJobId && (
            <div className="row">
              <button
                type="button"
                className="btn btn--sm"
                onClick={() =>
                  void downloadWithTicket(
                    `/api/v1/jobs/${encodeURIComponent(suiteJobId)}/report?format=json`,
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
                  void downloadWithTicket(
                    `/api/v1/jobs/${encodeURIComponent(suiteJobId)}/report?format=md`,
                    `suite_${suiteJobId}.md`,
                  )
                }
              >
                Télécharger rapport (.md)
              </button>
            </div>
          )}

          {displayedSuiteEvents.length > 0 && (
            <table className="data-table">
              <thead>
                <tr>
                  <th>Paquet</th>
                  <th>Test</th>
                  <th>Statut</th>
                  <th>Durée</th>
                </tr>
              </thead>
              <tbody>
                {displayedSuiteEvents.map((ev, idx) => (
                  <tr key={`${ev.package}-${ev.test}-${idx}`}>
                    <td className="mono-num">{ev.package}</td>
                    <td className="mono-num">{ev.test}</td>
                    <td>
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
                    </td>
                    <td className="mono-num">
                      {ev.elapsed_sec !== undefined
                        ? `${ev.elapsed_sec.toFixed(2)} s`
                        : "—"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      )}

      {/* Onglet 2 : Identités algébriques croisées */}
      {activeTab === "identities" && (
        <form
          className="card"
          onSubmit={(e) => void handleRunIdentities(e)}
          aria-label="Identités algébriques croisées"
        >
          <h2 className="card-title">
            Vérificateur d&apos;identités algébriques croisées (FR-CONF-02)
          </h2>

          <div className="row">
            <label className="row">
              <span>N :</span>
              <input
                type="text"
                className="input mono-num"
                aria-label="Indice N identités"
                value={idN}
                onChange={(e) => setIdN(e.target.value)}
              />
            </label>
          </div>

          <div className="row">
            {(
              [
                "fibcpu:fast",
                "poly:rust",
                "fibgpu:cpu-flint",
                "fibgpu:cuda-ntt",
              ] as TargetID[]
            ).map((tid) => (
              <label key={`id-${tid}`} className="row" style={{ cursor: "pointer" }}>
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
              </label>
            ))}
          </div>

          <div className="row">
            {(
              ["recurrence", "cassini", "doubling", "divisibility"] as const
            ).map((idType) => (
              <label key={idType} className="row" style={{ cursor: "pointer" }}>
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
                <span>{idType}</span>
              </label>
            ))}
          </div>

          {exceedsHardGpuCap && (
            <div className="banner banner--error" role="alert">
              Plafond absolu 1B dépassé pour les identités croisées avec FibGPU (Q17).
            </div>
          )}

          {exceedsDefaultGpuCap && !exceedsHardGpuCap && (
            <div className="banner banner--warn" role="status">
              <div className="stack">
                <span>
                  Plafond par défaut 100M dépassé avec FibGPU (Q17 : export temporaire .cockpit-data/tmp/ jusqu&apos;à 1B).
                </span>
                <label className="row" style={{ cursor: "pointer" }}>
                  <input
                    type="checkbox"
                    checked={allowLargeTmpExport}
                    onChange={(e) => setAllowLargeTmpExport(e.target.checked)}
                  />
                  <span>
                    Autoriser l&apos;export temporaire FibGPU jusqu&apos;à 1B (opt-in)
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
      )}

      {/* Onglet 3 : Labo sci O(1) */}
      {activeTab === "sci" && (
        <form
          className="card"
          onSubmit={(e) => void handleRunSciLab(e)}
          aria-label="Laboratoire sci O(1)"
        >
          <h2 className="card-title">Laboratoire sci O(1) (FR-CONF-03)</h2>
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

          <div className="row">
            <label className="row">
              <span>N :</span>
              <input
                type="text"
                className="input mono-num"
                aria-label="Indice N labo sci"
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
                style={{ width: "74px" }}
                value={sciPrecision}
                onChange={(e) => setSciPrecision(Number(e.target.value))}
              />
            </label>
            <button
              type="submit"
              className="btn btn--primary btn--sm"
              disabled={submitting}
            >
              Comparer sci inter-modules
            </button>
          </div>
        </form>
      )}

      {/* Onglet 4 : Inspecteur .fibc/.fibc.zst */}
      {activeTab === "fibc" && <FibcInspectorView />}
    </div>
  );
}
