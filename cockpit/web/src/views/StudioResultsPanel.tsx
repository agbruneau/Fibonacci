import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { cockpitApi, downloadWithTicket } from "../api/client";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { StudioSpeedupChart } from "../components/StudioSpeedupChart";
import {
  formatDurationMs,
  formatUint64Grouped,
  truncateDecimalPreview,
} from "../lib/format";
import {
  extractJobSingleN,
  getTargetSublabel,
  resolveIndicatorsO1,
} from "../lib/indicatorsO1";
import type {
  FibcSciRequest,
  FibcSciResponse,
  JobRecord,
  TargetExecutionResult,
} from "../types/api";

export interface StudioResultsPanelProps {
  job: JobRecord;
  onComputeSci?: (req: FibcSciRequest) => Promise<FibcSciResponse>;
  onDownloadExport?: (fileId: string) => Promise<void>;
  onErrorAction?: (
    action: ErrorActionId,
    payload?: { maxSupportedN?: string },
  ) => void;
}

function sortResultsByComputeMs(
  results: readonly TargetExecutionResult[],
): TargetExecutionResult[] {
  return results.toSorted((a, b) => {
    const aMs = a.compute_ms ?? Number.POSITIVE_INFINITY;
    const bMs = b.compute_ms ?? Number.POSITIVE_INFINITY;
    return aMs - bMs;
  });
}

function formatProofBadges(res: TargetExecutionResult): string {
  if (!res.proof) return "—";
  const parts: string[] = [];
  if (res.proof.challenge_primes_count > 0) {
    parts.push(`${res.proof.challenge_primes_count}p`);
  }
  if (res.proof.binet_ok) parts.push("Binet");
  if (res.proof.cassini_ok) parts.push("Cassini");
  if (res.proof.doubling_ok) parts.push("Doubling");
  if (res.proof.fibcpu_cross_check) parts.push("FibCPU");
  if (res.max_roe !== undefined && res.max_roe !== null) {
    parts.push(`roe=${res.max_roe.toFixed(4)}`);
  }
  return parts.length > 0 ? parts.join(" · ") : "Vérifié";
}

export function StudioResultsPanel({
  job,
  onComputeSci,
  onDownloadExport,
  onErrorAction,
}: StudioResultsPanelProps) {
  const sortedResults = useMemo(
    () => sortResultsByComputeMs(job.results),
    [job.results],
  );

  const leaderResult = useMemo(() => {
    for (const r of sortedResults) {
      if (
        r.status === "succeeded" &&
        r.compute_ms !== null &&
        r.compute_ms > 0
      ) {
        return r;
      }
    }
    return sortedResults.find((r) => r.status === "succeeded") ?? null;
  }, [sortedResults]);

  const leaderMs =
    leaderResult?.compute_ms !== undefined &&
    leaderResult?.compute_ms !== null &&
    leaderResult.compute_ms > 0
      ? leaderResult.compute_ms
      : null;

  const maxSpeedup = useMemo(() => {
    if (leaderMs === null) return null;
    const validCompute = sortedResults
      .filter(
        (r) =>
          r.status === "succeeded" &&
          r.compute_ms !== null &&
          r.compute_ms > 0,
      )
      .map((r) => r.compute_ms as number);
    if (validCompute.length < 2) return null;
    const slowest = Math.max(...validCompute);
    return slowest / leaderMs;
  }, [leaderMs, sortedResults]);

  const jobN = useMemo(() => extractJobSingleN(job), [job]);

  const unifiedIndicators = useMemo(
    () => resolveIndicatorsO1(leaderResult, jobN),
    [leaderResult, jobN],
  );

  const sciSource = useMemo(
    () =>
      sortedResults.find(
        (r) =>
          r.status === "succeeded" &&
          (r.sci || (r.bitlen && r.top_limbs && r.top_limbs.length > 0)),
      ) ?? null,
    [sortedResults],
  );

  const decimalSource = useMemo(
    () =>
      sortedResults.find((r) => typeof r.decimal_preview === "string") ?? null,
    [sortedResults],
  );

  const [sciPrecision, setSciPrecision] = useState(7);
  const [liveSci, setLiveSci] = useState<string | null>(null);
  const [sciLoading, setSciLoading] = useState(false);
  const [decimalExpanded, setDecimalExpanded] = useState(false);

  const sciReqSeqRef = useRef(0);

  // Réinitialisation complète de l'état local sur changement de job.id
  useEffect(() => {
    sciReqSeqRef.current += 1;
    setLiveSci(null);
    setDecimalExpanded(false);
    setSciPrecision(7);
    setSciLoading(false);
  }, [job.id]);

  const handlePrecisionChange = async (nextPrecision: number) => {
    setSciPrecision(nextPrecision);
    if (!sciSource?.bitlen) {
      return;
    }
    const seq = ++sciReqSeqRef.current;
    const computeFn = onComputeSci ?? cockpitApi.computeFibcSci;
    setSciLoading(true);
    try {
      const resp = await computeFn({
        bitlen: sciSource.bitlen,
        top_limbs: sciSource.top_limbs ?? [],
        precision: nextPrecision,
      });
      if (seq === sciReqSeqRef.current) {
        setLiveSci(resp.sci);
      }
    } catch {
      // keep previous sci
    } finally {
      if (seq === sciReqSeqRef.current) {
        setSciLoading(false);
      }
    }
  };

  const handleDownload = useCallback(
    async (fileId: string) => {
      if (onDownloadExport) {
        await onDownloadExport(fileId);
        return;
      }
      await downloadWithTicket(
        `/api/v1/fibc/exports/${encodeURIComponent(fileId)}`,
        fileId,
      );
    },
    [onDownloadExport],
  );

  const failedResults = sortedResults.filter(
    (r) =>
      r.status === "failed" ||
      r.status === "verify_failed" ||
      r.status === "timed_out",
  );

  const decimalInfo = decimalSource?.decimal_preview
    ? truncateDecimalPreview(decimalSource.decimal_preview, 500)
    : null;

  const resultColumns = useMemo<
    readonly DataTableColumn<TargetExecutionResult>[]
  >(
    () => [
      {
        key: "target",
        header: "Cible",
        isRowHeader: true,
        cellClassName: "mono-num",
        render: (res) => (
          <div className="row">
            <span className="target-pill-text">
              <strong>{res.target_id}</strong>
              <span className="target-sublabel">
                {getTargetSublabel(res.target_id)}
              </span>
            </span>
            {res.binary_stale && <StatusBadge variant="binary_stale" />}
          </div>
        ),
      },
      {
        key: "status",
        header: "Statut",
        render: (res) => <StatusBadge variant={res.status} />,
      },
      {
        key: "compute",
        header: "compute_ms",
        cellClassName: "mono-num",
        render: (res) => (
          <div className="row">
            <span>{formatDurationMs(res.compute_ms)}</span>
            {res.compute_ms === null && (
              <StatusBadge variant="compute_ms_null" />
            )}
            {res.compute_ms_includes_io && (
              <StatusBadge variant="compute_ms_includes_io" />
            )}
          </div>
        ),
      },
      {
        key: "delta",
        header: "Delta",
        cellClassName: "mono-num",
        render: (res) =>
          leaderMs !== null && res.compute_ms !== null && res.compute_ms > 0
            ? `${(res.compute_ms / leaderMs).toFixed(2)}x`
            : "—",
      },
      {
        key: "verify",
        header: "verify_ms",
        cellClassName: "mono-num",
        render: (res) => formatDurationMs(res.verify_ms),
      },
      {
        key: "wall",
        header: "wall_ms",
        cellClassName: "mono-num",
        render: (res) => formatDurationMs(res.wall_ms),
      },
      {
        key: "digest",
        header: "bitlen / SHA-256",
        cellClassName: "mono-num text-xs",
        render: (res) => (
          <>
            {res.bitlen ? `${formatUint64Grouped(res.bitlen)} bits` : "—"}
            {res.sha256 ? ` · ${res.sha256.slice(0, 16)}` : ""}
          </>
        ),
      },
      {
        key: "proof",
        header: "Preuves",
        cellClassName: "mono-num text-xs",
        render: (res) => formatProofBadges(res),
      },
      {
        key: "actions",
        header: "Actions",
        render: (res) =>
          res.export_file_id ? (
            <button
              type="button"
              className="btn btn--sm"
              onClick={() => {
                void handleDownload(res.export_file_id!);
              }}
            >
              Télécharger .fibc
            </button>
          ) : (
            "—"
          ),
      },
    ],
    [handleDownload, leaderMs],
  );

  const verdictSciText = liveSci ?? sciSource?.sci ?? null;

  return (
    <section className="stack" aria-label="Résultats et preuve de parité">
      {/* Bandeau Verdict compact (gagnant/speedup, parité, sci O(1) et indicateurs O(1)) */}
      {leaderResult && (
        <div
          className="card bp-frame verdict-banner"
          data-testid="studio-verdict-banner"
          aria-label="Verdict synthétique de l'exécution"
        >
          <div className="kpi-grid">
            <div className="kpi-tile">
              <span className="kpi-label">Gagnant &amp; accélération</span>
              <span className="kpi-value">{leaderResult.target_id}</span>
              <span className="text-xs text-secondary">
                {getTargetSublabel(leaderResult.target_id)} ·{" "}
                <span className="mono-num">
                  {formatDurationMs(
                    leaderResult.compute_ms ?? leaderResult.wall_ms,
                  )}
                </span>
                {maxSpeedup !== null && maxSpeedup > 1.005
                  ? ` · ×${maxSpeedup.toFixed(2)} max`
                  : ""}
              </span>
            </div>

            <div className="kpi-tile">
              <span className="kpi-label">Parité SHA-256</span>
              <span className="kpi-value">
                {job.parity?.evaluated
                  ? job.parity.unanimous
                    ? "Unanime"
                    : "Discordance"
                  : "Cible unique"}
              </span>
              <span className="mono-num text-xs text-secondary">
                {job.parity?.value
                  ? job.parity.value.slice(0, 16)
                  : leaderResult.sha256
                    ? leaderResult.sha256.slice(0, 16)
                    : "—"}
              </span>
            </div>

            <div className="kpi-tile">
              <span className="kpi-label">F(N) en sci O(1)</span>
              <span className="kpi-value">{verdictSciText ?? "—"}</span>
              <span className="mono-num text-xs text-secondary">
                {unifiedIndicators
                  ? `~${formatUint64Grouped(String(unifiedIndicators.estimated_digits))} chiffres`
                  : leaderResult.bitlen
                    ? `${formatUint64Grouped(leaderResult.bitlen)} bits`
                    : "—"}
              </span>
            </div>

            {unifiedIndicators && (
              <div className="kpi-tile">
                <span className="kpi-label">Indicateurs O(1) unifiés</span>
                <span className="kpi-value">
                  {unifiedIndicators.bits_per_sec > 0
                    ? `${formatUint64Grouped(String(Math.round(unifiedIndicators.bits_per_sec)))} bits/s`
                    : `${unifiedIndicators.doubling_steps} étapes`}
                </span>
                <span className="mono-num text-xs text-secondary">
                  {unifiedIndicators.doubling_steps} étapes ·{" "}
                  {unifiedIndicators.n_mod_3_even ? "F(N) pair" : "F(N) impair"}{" "}
                  · écart φ {unifiedIndicators.golden_ratio_deviation.toExponential(2)}
                </span>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Bannière de parité inter-cibles */}
      {job.parity?.evaluated && (
        <div
          className={`banner bp-frame ${job.parity.unanimous ? "banner--ok" : "banner--error"}`}
          role={job.parity.unanimous ? "status" : "alert"}
        >
          <div className="row justify-between">
            <div className="row">
              <StatusBadge
                variant={job.parity.unanimous ? "parity_ok" : "parity_fail"}
                label={
                  job.parity.unanimous
                    ? "PARITÉ UNANIME"
                    : "DISCORDANCE — ERR_MISMATCH"
                }
              />
              <span className="mono-num text-xs">
                Mode : {job.parity.mode}
                {job.parity.value ? ` · ${job.parity.value.slice(0, 24)}` : ""}
              </span>
            </div>
          </div>

          {!job.parity.unanimous &&
            job.parity.divergent_groups &&
            job.parity.divergent_groups.length > 0 && (
              <div className="stack gap-1">
                {job.parity.divergent_groups.map((grp, idx) => (
                  <div key={idx} className="mono-num text-xs">
                    Groupe {idx + 1} ({grp.targets.join(", ")}) : {grp.value}
                  </div>
                ))}
              </div>
            )}
        </div>
      )}

      {/* Erreurs actionnables */}
      {failedResults.map((res) => (
        <ErrorActionBanner
          key={`err-${res.target_id}`}
          code={res.error_code ?? "ERR_RUNTIME_IO"}
          message={
            res.error_message ||
            `Échec sur ${res.target_id} (exit ${res.exit_code})`
          }
          commandPreview={res.command_preview}
          stderrExcerpt={res.stderr_excerpt}
          maxSupportedN={res.max_supported_n}
          suggestedActions={res.suggested_actions}
          onAction={onErrorAction}
        />
      ))}

      {/* Graphique comparatif horizontal compute_ms vs wall_ms */}
      <StudioSpeedupChart results={sortedResults} />

      {/* Tableau comparatif scrollable trié par compute_ms */}
      <div className="card">
        <h3 className="card-title">
          <span>Comparatif par cible (trié par compute_ms)</span>
          <StatusBadge variant={job.state} />
        </h3>

        {sortedResults.length === 0 ? (
          <p className="text-secondary m-0">En attente de résultats...</p>
        ) : (
          <DataTable
            caption="Comparatif d'exécution par cible trié par compute_ms"
            columns={resultColumns}
            rows={sortedResults}
            rowKey={(res) => res.target_id}
          />
        )}
      </div>

      {/* Notation scientifique O(1) interactive P=1..34 */}
      {sciSource && (
        <div className="card">
          <div className="row justify-between">
            <h3 className="card-title">Notation scientifique O(1)</h3>
            <label className="row mono-num text-xs">
              <span>Précision sci (P = {sciPrecision})</span>
              <input
                type="range"
                min={1}
                max={34}
                value={sciPrecision}
                aria-label="Précision sci"
                onChange={(e) => {
                  void handlePrecisionChange(Number(e.target.value));
                }}
              />
            </label>
          </div>
          <div className="mono-num text-md font-semibold">
            {sciLoading ? "Recalcul O(1)..." : (liveSci ?? sciSource.sci ?? "—")}
          </div>
        </div>
      )}

      {/* Aperçu décimal borné (<= 65 536 bits, tronqué à 500 chiffres) */}
      {decimalInfo && decimalSource?.decimal_preview && (
        <div className="card">
          <div className="row justify-between">
            <h3 className="card-title">
              Aperçu décimal ({decimalInfo.totalDigits} chiffres · non persisté)
            </h3>
            {decimalInfo.truncated && (
              <button
                type="button"
                className="btn btn--sm"
                onClick={() => setDecimalExpanded((prev) => !prev)}
              >
                {decimalExpanded ? "Replier" : "Déplier tout"}
              </button>
            )}
          </div>
          <div
            className="decimal-preview-box"
            data-testid="decimal-preview-text"
          >
            {decimalExpanded
              ? decimalSource.decimal_preview
              : decimalInfo.preview}
            {decimalInfo.truncated && !decimalExpanded ? "…" : ""}
          </div>
        </div>
      )}
    </section>
  );
}
