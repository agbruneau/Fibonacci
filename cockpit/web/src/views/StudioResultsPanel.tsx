import { useMemo, useState } from "react";
import { cockpitApi, downloadWithTicket } from "../api/client";
import {
  ErrorActionBanner,
  type ErrorActionId,
} from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import {
  formatDurationMs,
  formatUint64Grouped,
  truncateDecimalPreview,
} from "../lib/format";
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
  onErrorAction?: (action: ErrorActionId, payload?: { maxSupportedN?: string }) => void;
}

function sortResultsByComputeMs(
  results: readonly TargetExecutionResult[],
): TargetExecutionResult[] {
  return [...results].sort((a, b) => {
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

  const leaderMs = useMemo(() => {
    for (const r of sortedResults) {
      if (r.status === "succeeded" && r.compute_ms !== null && r.compute_ms > 0) {
        return r.compute_ms;
      }
    }
    return null;
  }, [sortedResults]);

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
    () => sortedResults.find((r) => typeof r.decimal_preview === "string") ?? null,
    [sortedResults],
  );

  const [sciPrecision, setSciPrecision] = useState(7);
  const [liveSci, setLiveSci] = useState<string | null>(null);
  const [sciLoading, setSciLoading] = useState(false);
  const [decimalExpanded, setDecimalExpanded] = useState(false);

  const handlePrecisionChange = async (nextPrecision: number) => {
    setSciPrecision(nextPrecision);
    if (!sciSource?.bitlen) {
      return;
    }
    const computeFn = onComputeSci ?? cockpitApi.computeFibcSci;
    setSciLoading(true);
    try {
      const resp = await computeFn({
        bitlen: sciSource.bitlen,
        top_limbs: sciSource.top_limbs ?? [],
        precision: nextPrecision,
      });
      setLiveSci(resp.sci);
    } catch {
      // keep previous sci
    } finally {
      setSciLoading(false);
    }
  };

  const handleDownload = async (fileId: string) => {
    if (onDownloadExport) {
      await onDownloadExport(fileId);
      return;
    }
    await downloadWithTicket(
      `/api/v1/fibc/exports/${encodeURIComponent(fileId)}`,
      fileId,
    );
  };

  const failedResults = sortedResults.filter(
    (r) =>
      r.status === "failed" ||
      r.status === "verify_failed" ||
      r.status === "timed_out",
  );

  const decimalInfo = decimalSource?.decimal_preview
    ? truncateDecimalPreview(decimalSource.decimal_preview, 500)
    : null;

  return (
    <section className="stack" aria-label="Résultats et preuve de parité">
      {/* Bannière de parité inter-cibles */}
      {job.parity?.evaluated && (
        <div
          className={`banner ${job.parity.unanimous ? "banner--ok" : "banner--error"}`}
          role={job.parity.unanimous ? "status" : "alert"}
        >
          <div className="row" style={{ justifyContent: "space-between" }}>
            <div className="row">
              <StatusBadge
                variant={job.parity.unanimous ? "parity_ok" : "parity_fail"}
                label={
                  job.parity.unanimous
                    ? "PARITÉ UNANIME"
                    : "DISCORDANCE — ERR_MISMATCH"
                }
              />
              <span className="mono-num" style={{ fontSize: "0.82rem" }}>
                Mode : {job.parity.mode}
                {job.parity.value ? ` · ${job.parity.value.slice(0, 24)}` : ""}
              </span>
            </div>
          </div>

          {!job.parity.unanimous &&
            job.parity.divergent_groups &&
            job.parity.divergent_groups.length > 0 && (
              <div className="stack" style={{ gap: "4px" }}>
                {job.parity.divergent_groups.map((grp, idx) => (
                  <div key={idx} className="mono-num" style={{ fontSize: "0.78rem" }}>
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
          maxSupportedN={res.max_supported_n}
          onAction={onErrorAction}
        />
      ))}

      {/* Tableau comparatif trié par compute_ms */}
      <div className="card">
        <h3 className="card-title">
          <span>Comparatif par cible (trié par compute_ms)</span>
          <StatusBadge variant={job.state} />
        </h3>

        {sortedResults.length === 0 ? (
          <p style={{ color: "var(--text-secondary)", margin: 0 }}>
            En attente de résultats...
          </p>
        ) : (
          <table className="data-table">
            <thead>
              <tr>
                <th>Cible</th>
                <th>Statut</th>
                <th>compute_ms</th>
                <th>Delta</th>
                <th>verify_ms</th>
                <th>wall_ms</th>
                <th>bitlen / SHA-256</th>
                <th>Preuves</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {sortedResults.map((res) => {
                const ratio =
                  leaderMs !== null &&
                  res.compute_ms !== null &&
                  res.compute_ms > 0
                    ? `${(res.compute_ms / leaderMs).toFixed(2)}x`
                    : "—";
                return (
                  <tr key={res.target_id}>
                    <td className="mono-num">
                      <div className="row">
                        <strong>{res.target_id}</strong>
                        {res.binary_stale && (
                          <StatusBadge variant="binary_stale" />
                        )}
                      </div>
                    </td>
                    <td>
                      <StatusBadge variant={res.status} />
                    </td>
                    <td className="mono-num">
                      <div className="row">
                        <span>{formatDurationMs(res.compute_ms)}</span>
                        {res.compute_ms === null && (
                          <StatusBadge variant="compute_ms_null" />
                        )}
                        {res.compute_ms_includes_io && (
                          <StatusBadge variant="compute_ms_includes_io" />
                        )}
                      </div>
                    </td>
                    <td className="mono-num">{ratio}</td>
                    <td className="mono-num">{formatDurationMs(res.verify_ms)}</td>
                    <td className="mono-num">{formatDurationMs(res.wall_ms)}</td>
                    <td className="mono-num" style={{ fontSize: "0.78rem" }}>
                      {res.bitlen ? `${formatUint64Grouped(res.bitlen)} bits` : "—"}
                      {res.sha256 ? ` · ${res.sha256.slice(0, 16)}` : ""}
                    </td>
                    <td className="mono-num" style={{ fontSize: "0.76rem" }}>
                      {formatProofBadges(res)}
                    </td>
                    <td>
                      {res.export_file_id ? (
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
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>

      {/* Notation scientifique O(1) interactive P=1..34 */}
      {sciSource && (
        <div className="card">
          <div className="row" style={{ justifyContent: "space-between" }}>
            <h3 className="card-title">Notation scientifique O(1)</h3>
            <label className="row mono-num" style={{ fontSize: "0.8rem" }}>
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
          <div className="mono-num" style={{ fontSize: "1rem", fontWeight: 600 }}>
            {sciLoading ? "Recalcul O(1)..." : (liveSci ?? sciSource.sci ?? "—")}
          </div>
        </div>
      )}

      {/* Aperçu décimal borné (<= 65 536 bits, tronqué à 500 chiffres) */}
      {decimalInfo && decimalSource?.decimal_preview && (
        <div className="card">
          <div className="row" style={{ justifyContent: "space-between" }}>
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
            className="mono-num"
            data-testid="decimal-preview-text"
            style={{ wordBreak: "break-all", fontSize: "0.8rem" }}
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
