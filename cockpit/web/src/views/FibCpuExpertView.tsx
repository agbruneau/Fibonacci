import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, cockpitApi, downloadWithTicket } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatDurationMs, formatUint64Grouped } from "../lib/format";
import {
  validateMemoryLimit,
  validateStrassenThreshold,
  validateUint64,
} from "../lib/validators";
import type {
  CalibrationProfile,
  ErrorCode,
  TargetExecutionResult,
  TargetID,
} from "../types/api";

const LOG2_10 = Math.log2(10);
const LOG2_PHI = Math.log2((1 + Math.sqrt(5)) / 2);

export interface FibCpuO1Indicators {
  goldenRatioDeviation: number;
  doublingSteps: number;
  bitsPerSec: number;
  digitsPerSec: number;
  stepsPerSec: number;
  evenThird: boolean;
}

export function computeFibCpuIndicatorsO1(
  nStr: string,
  bitlenStr: string,
  computeMs: number | null,
): FibCpuO1Indicators | null {
  const nRes = validateUint64(nStr);
  const bitRes = validateUint64(bitlenStr);
  if (!nRes.ok || !bitRes.ok || computeMs === null || computeMs <= 0) {
    return null;
  }
  const nNum = Number(nRes.value);
  const bitsNum = Number(bitRes.value);
  const seconds = computeMs / 1000;
  const expectedBits = nNum > 0 ? nNum * LOG2_PHI - 0.5 * Math.log2(5) : 0;
  const deviation =
    expectedBits > 0 ? Math.abs(bitsNum - expectedBits) / expectedBits : 0;
  const doublingSteps = nRes.value > 0n ? nRes.value.toString(2).length : 0;
  const digits = bitsNum / LOG2_10;

  return {
    goldenRatioDeviation: deviation,
    doublingSteps,
    bitsPerSec: bitsNum / seconds,
    digitsPerSec: digits / seconds,
    stepsPerSec: doublingSteps / seconds,
    evenThird: nRes.value % 3n === 0n,
  };
}

export interface FibCpuExpertViewProps {
  initialResult?: TargetExecutionResult | null;
  initialN?: string;
}

export function FibCpuExpertView({
  initialResult = null,
  initialN = "10000000",
}: FibCpuExpertViewProps) {
  const { env, setActiveJobId, announcePolite } = useCockpitState();

  const hasGmp = useMemo(() => {
    if (env?.fibcpu_gmp_available) return true;
    return Boolean(env?.targets.some((t) => t.info.id === "fibcpu:gmp"));
  }, [env]);

  const [target, setTarget] = useState<TargetID>("fibcpu:fast");
  const [nValue, setNValue] = useState(initialN);
  const [parallelThreshold, setParallelThreshold] = useState("0");
  const [fftThreshold, setFftThreshold] = useState("0");
  const [strassenMode, setStrassenMode] = useState<"auto" | "custom">("auto");
  const [strassenCustom, setStrassenCustom] = useState("256");
  const [gcControl, setGcControl] = useState<"auto" | "aggressive" | "disabled">(
    "auto",
  );
  const [gomaxprocs, setGomaxprocs] = useState("");
  const [memValue, setMemValue] = useState("");
  const [memUnit, setMemUnit] = useState<"" | "K" | "M" | "G" | "T">("G");
  const [profileMaxAge, setProfileMaxAge] = useState("168h");
  const [calibrationProfile, setCalibrationProfile] = useState<
    "default" | "isolated"
  >("default");
  const [logLevel, setLogLevel] = useState<
    "off" | "error" | "warn" | "warning" | "info" | "debug"
  >("debug");
  const [cpuProfile, setCpuProfile] = useState(false);
  const [memProfile, setMemProfile] = useState(false);

  const [calibration, setCalibration] = useState<CalibrationProfile | null>(
    null,
  );
  const [calLoading, setCalLoading] = useState(true);
  const [calMissing, setCalMissing] = useState(false);
  const [calRunning, setCalRunning] = useState(false);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);
  const [lastResult] = useState<TargetExecutionResult | null>(initialResult);
  const [copiedCmd, setCopiedCmd] = useState(false);

  const loadCalibration = useCallback(async () => {
    setCalLoading(true);
    setCalMissing(false);
    try {
      const profile = await cockpitApi.getFibCpuCalibration();
      setCalibration(profile);
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) {
        setCalMissing(true);
        setCalibration(null);
      }
    } finally {
      setCalLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadCalibration();
  }, [loadCalibration]);

  const strassenNumber =
    strassenMode === "auto" ? 0 : Number(strassenCustom.trim());
  const strassenValidation = validateStrassenThreshold(strassenNumber);
  const memoryValidation = memValue.trim()
    ? validateMemoryLimit(memValue, memUnit)
    : { ok: true as const, value: "", warnings: [] };
  const nValidation = validateUint64(nValue);

  const handleRunFibCpu = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nValidation.ok) {
      setError({ code: nValidation.code, message: nValidation.message });
      return;
    }
    if (!strassenValidation.ok) {
      setError({
        code: strassenValidation.code,
        message: strassenValidation.message,
      });
      return;
    }
    if (!memoryValidation.ok) {
      setError({
        code: memoryValidation.code,
        message: memoryValidation.message,
      });
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const accepted = await cockpitApi.createRun({
        mode: "single",
        n: nValue.trim(),
        targets: [target],
        format: "bin",
        fibcpu: {
          threshold: Number(parallelThreshold),
          fft_threshold: Number(fftThreshold),
          strassen_threshold: strassenValidation.value,
          gc_control: gcControl,
          gomaxprocs: gomaxprocs.trim() ? Number(gomaxprocs) : undefined,
          memory_limit: memoryValidation.value || undefined,
          profile_max_age: profileMaxAge.trim() || undefined,
          calibration_profile: calibrationProfile,
          cpuprofile: cpuProfile || undefined,
          memprofile: memProfile || undefined,
          log_level: logLevel,
        },
      });
      setActiveJobId(accepted.job_id);
      announcePolite(`Run FibCPU (${target}) lancé.`);
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      } else {
        setError({
          code: "ERR_RUNTIME_IO",
          message: err instanceof Error ? err.message : "Erreur FibCPU",
        });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleCalibrate = async (mode: "calibrate" | "auto") => {
    setCalRunning(true);
    setError(null);
    try {
      const payload =
        mode === "auto"
          ? {
              mode: "auto" as const,
              calibration_profile: "isolated" as const,
            }
          : { mode: "calibrate" as const };
      const accepted = await cockpitApi.startFibCpuCalibrate(payload);
      setActiveJobId(accepted.job_id);
      announcePolite(
        mode === "auto"
          ? "Auto-calibration lancée en profil isolé (K07)."
          : "Calibration FibCPU lancée.",
      );
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setCalRunning(false);
    }
  };

  const indicators = useMemo(() => {
    if (!lastResult?.bitlen) return null;
    return computeFibCpuIndicatorsO1(
      nValue,
      lastResult.bitlen,
      lastResult.compute_ms,
    );
  }, [lastResult, nValue]);

  const pprofFile =
    lastResult?.profile_files?.cpu ?? lastResult?.profile_files?.mem ?? null;
  const pprofCmd = pprofFile
    ? `go tool pprof -http=:0 .cockpit-data/profiles/${pprofFile}`
    : null;

  const handleCopyPprof = async () => {
    if (!pprofCmd) return;
    try {
      await navigator.clipboard?.writeText(pprofCmd);
      setCopiedCmd(true);
    } catch {
      setCopiedCmd(true);
    }
  };

  const ageHours = calibration ? (calibration.age_sec / 3600).toFixed(1) : null;

  return (
    <div className="stack">
      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      <div className="grid-60-40">
        {/* Formulaire Tuning FibCPU */}
        <form
          className="card card--cpu"
          onSubmit={(e) => void handleRunFibCpu(e)}
          aria-label="Tuning FibCPU"
        >
          <h2 className="card-title">
            <span>Tuning des seuils &amp; profilage FibCPU</span>
            <StatusBadge variant="cpu" />
          </h2>

          <div className="row">
            <label className="row">
              <span>Algorithme :</span>
              <select
                className="select mono-num"
                aria-label="Algorithme FibCPU"
                value={target}
                onChange={(e) => setTarget(e.target.value as TargetID)}
              >
                <option value="fibcpu:fast">fibcpu:fast</option>
                <option value="fibcpu:matrix">fibcpu:matrix</option>
                <option value="fibcpu:fft">fibcpu:fft</option>
                <option value="fibcpu:all">fibcpu:all</option>
                {hasGmp && <option value="fibcpu:gmp">fibcpu:gmp</option>}
              </select>
            </label>

            <label className="row">
              <span>N :</span>
              <input
                type="text"
                className="input mono-num"
                aria-label="Indice N FibCPU"
                value={nValue}
                onChange={(e) => setNValue(e.target.value)}
              />
            </label>
          </div>

          <div className="grid-2">
            <label className="stack" style={{ gap: "4px" }}>
              <span>ParallelThreshold (0=Auto, -1=Off, &gt;0 bits)</span>
              <input
                type="number"
                className="input mono-num"
                value={parallelThreshold}
                onChange={(e) => setParallelThreshold(e.target.value)}
              />
            </label>

            <label className="stack" style={{ gap: "4px" }}>
              <span>FFTThreshold (0=Auto, -1=Off, &gt;0 bits)</span>
              <input
                type="number"
                className="input mono-num"
                value={fftThreshold}
                onChange={(e) => setFftThreshold(e.target.value)}
              />
            </label>
          </div>

          {/* K05: StrassenThreshold offre uniquement Auto (0) ou entier >= 1 (jamais -1) */}
          <div className="row">
            <label className="row">
              <span>StrassenThreshold (K05) :</span>
              <select
                className="select"
                aria-label="Mode StrassenThreshold"
                value={strassenMode}
                onChange={(e) =>
                  setStrassenMode(e.target.value as "auto" | "custom")
                }
              >
                <option value="auto">Auto (0)</option>
                <option value="custom">Personnalisé (&gt;= 1 bits)</option>
              </select>
            </label>

            {strassenMode === "custom" && (
              <input
                type="number"
                min={1}
                step={1}
                className="input mono-num"
                aria-label="Valeur StrassenThreshold"
                value={strassenCustom}
                onChange={(e) => setStrassenCustom(e.target.value)}
                style={{ width: "120px" }}
              />
            )}
          </div>
          {!strassenValidation.ok && (
            <span role="alert" style={{ color: "var(--accent-rose)", fontSize: "0.8rem" }}>
              {strassenValidation.message}
            </span>
          )}

          {/* K06: --memory-limit entier non signé + K/M/G/T */}
          <div className="row">
            <label className="row">
              <span>--memory-limit (K06) :</span>
              <input
                type="text"
                className="input mono-num"
                aria-label="Valeur memory-limit"
                placeholder="ex. 8"
                value={memValue}
                onChange={(e) => setMemValue(e.target.value)}
                style={{ width: "110px" }}
              />
            </label>
            <select
              className="select mono-num"
              aria-label="Unité memory-limit"
              value={memUnit}
              onChange={(e) =>
                setMemUnit(e.target.value as "" | "K" | "M" | "G" | "T")
              }
            >
              <option value="">octets</option>
              <option value="K">K</option>
              <option value="M">M</option>
              <option value="G">G</option>
              <option value="T">T</option>
            </select>
            {memoryValidation.ok && memoryValidation.value && (
              <span className="mono-num" style={{ fontSize: "0.8rem", color: "var(--text-secondary)" }}>
                Normalisé : {memoryValidation.value}
              </span>
            )}
          </div>
          {!memoryValidation.ok && (
            <span role="alert" style={{ color: "var(--accent-rose)", fontSize: "0.8rem" }}>
              {memoryValidation.message}
            </span>
          )}

          <div className="grid-3">
            <label className="stack" style={{ gap: "4px" }}>
              <span>GCControl</span>
              <select
                className="select"
                value={gcControl}
                onChange={(e) =>
                  setGcControl(
                    e.target.value as "auto" | "aggressive" | "disabled",
                  )
                }
              >
                <option value="auto">auto</option>
                <option value="aggressive">aggressive</option>
                <option value="disabled">disabled</option>
              </select>
            </label>

            <label className="stack" style={{ gap: "4px" }}>
              <span>GOMAXPROCS</span>
              <input
                type="number"
                min={1}
                className="input mono-num"
                placeholder="Auto"
                value={gomaxprocs}
                onChange={(e) => setGomaxprocs(e.target.value)}
              />
            </label>

            <label className="stack" style={{ gap: "4px" }}>
              <span>--log-level</span>
              <select
                className="select"
                value={logLevel}
                onChange={(e) =>
                  setLogLevel(
                    e.target.value as
                      | "off"
                      | "error"
                      | "warn"
                      | "warning"
                      | "info"
                      | "debug",
                  )
                }
              >
                <option value="debug">debug</option>
                <option value="info">info</option>
                <option value="warn">warn</option>
                <option value="warning">warning</option>
                <option value="error">error</option>
                <option value="off">off</option>
              </select>
            </label>
          </div>

          <div className="row">
            <label className="row">
              <span>--profile-max-age :</span>
              <input
                type="text"
                className="input mono-num"
                style={{ width: "90px" }}
                value={profileMaxAge}
                onChange={(e) => setProfileMaxAge(e.target.value)}
              />
            </label>

            <label className="row">
              <span>Profil calibration :</span>
              <select
                className="select"
                value={calibrationProfile}
                onChange={(e) =>
                  setCalibrationProfile(
                    e.target.value as "default" | "isolated",
                  )
                }
              >
                <option value="default">default (~/.fibcalc_calibration.json)</option>
                <option value="isolated">isolated (.cockpit-data/profiles/)</option>
              </select>
            </label>
          </div>

          <div className="row">
            <label className="row" style={{ cursor: "pointer" }}>
              <input
                type="checkbox"
                checked={cpuProfile}
                onChange={(e) => setCpuProfile(e.target.checked)}
              />
              <span>--cpuprofile</span>
            </label>
            <label className="row" style={{ cursor: "pointer" }}>
              <input
                type="checkbox"
                checked={memProfile}
                onChange={(e) => setMemProfile(e.target.checked)}
              />
              <span>--memprofile</span>
            </label>
          </div>

          <div className="row">
            <button
              type="submit"
              className="btn btn--primary"
              disabled={
                submitting ||
                !nValidation.ok ||
                !strassenValidation.ok ||
                !memoryValidation.ok
              }
            >
              {submitting ? "Exécution..." : "Lancer FibCPU"}
            </button>
          </div>
        </form>

        {/* Gestionnaire visuel de calibration */}
        <section
          className="card"
          aria-label="Gestionnaire de calibration FibCPU"
        >
          <div className="row" style={{ justifyContent: "space-between" }}>
            <h2 className="card-title">Calibration (~/.fibcalc_calibration.json)</h2>
            <button
              type="button"
              className="btn btn--sm btn--ghost"
              onClick={() => void loadCalibration()}
            >
              Actualiser
            </button>
          </div>

          {calLoading ? (
            <div className="skeleton" />
          ) : calMissing || !calibration ? (
            <p style={{ color: "var(--text-secondary)", margin: 0 }}>
              Aucun profil <code>~/.fibcalc_calibration.json</code> détecté.
            </p>
          ) : (
            <div className="stack mono-num" style={{ gap: "6px", fontSize: "0.82rem" }}>
              <div className="row">
                <StatusBadge
                  variant={calibration.valid && calibration.fresh ? "ready" : "stale"}
                  label={
                    calibration.fresh
                      ? `Frais (${ageHours}h / 168h)`
                      : `Expiré (${ageHours}h / 168h)`
                  }
                />
                <span>v{calibration.profile_version}</span>
              </div>
              <div>
                CPU : <strong>{calibration.cpu_model}</strong> ({calibration.num_cpu} threads)
              </div>
              <div>
                Clé heuristique : <code>{calibration.cpu_heuristic_key}</code>
              </div>
              <div>
                Confiance :{" "}
                <strong>{(calibration.confidence * 100).toFixed(0)} %</strong> (
                {calibration.confidence.toFixed(2)})
                <div
                  role="progressbar"
                  aria-label="Score de confiance calibration"
                  aria-valuemin={0}
                  aria-valuemax={1}
                  aria-valuenow={calibration.confidence}
                  style={{
                    height: "8px",
                    borderRadius: "4px",
                    background: "var(--bg-canvas)",
                    border: "1px solid var(--border-subtle)",
                    marginTop: "4px",
                    overflow: "hidden",
                  }}
                >
                  <div
                    style={{
                      width: `${Math.min(100, Math.max(0, calibration.confidence * 100))}%`,
                      height: "100%",
                      background: "var(--accent-cpu)",
                    }}
                  />
                </div>
              </div>
              <div>
                Seuils : Parallel={calibration.parallel_threshold} · FFT=
                {calibration.fft_threshold} · Strassen=
                {calibration.strassen_threshold}
              </div>
            </div>
          )}

          <div className="row" style={{ marginTop: "auto" }}>
            <button
              type="button"
              className="btn btn--sm"
              disabled={calRunning}
              onClick={() => void handleCalibrate("calibrate")}
            >
              Lancer --calibrate
            </button>
            <button
              type="button"
              className="btn btn--sm btn--primary"
              disabled={calRunning}
              onClick={() => void handleCalibrate("auto")}
            >
              Auto-calibrer (profil isolé)
            </button>
          </div>
        </section>
      </div>

      {/* Indicateurs O(1) et téléchargement pprof */}
      {(indicators || lastResult?.profile_files) && (
        <section className="card" aria-label="Indicateurs O(1) et profils pprof">
          <h2 className="card-title">Indicateurs O(1) &amp; Profils pprof</h2>
          {indicators && (
            <div className="grid-3 mono-num" style={{ fontSize: "0.82rem" }}>
              <div>
                GoldenRatioDeviation :{" "}
                <strong>{indicators.goldenRatioDeviation.toExponential(3)}</strong>
              </div>
              <div>
                DoublingSteps : <strong>{indicators.doublingSteps}</strong>
              </div>
              <div>
                Bits/s :{" "}
                <strong>
                  {formatUint64Grouped(String(Math.round(indicators.bitsPerSec)))}
                </strong>
              </div>
              <div>
                Digits/s :{" "}
                <strong>
                  {formatUint64Grouped(String(Math.round(indicators.digitsPerSec)))}
                </strong>
              </div>
              <div>
                Steps/s : <strong>{indicators.stepsPerSec.toFixed(1)}</strong>
              </div>
              <div>
                compute_ms :{" "}
                <strong>{formatDurationMs(lastResult?.compute_ms)}</strong>
              </div>
            </div>
          )}

          {lastResult?.profile_files && (
            <div className="stack" style={{ gap: "8px" }}>
              <div className="row">
                {lastResult.profile_files.cpu && (
                  <button
                    type="button"
                    className="btn btn--sm btn--primary"
                    onClick={() =>
                      void downloadWithTicket(
                        `/api/v1/fibcpu/profiles/${encodeURIComponent(lastResult.profile_files!.cpu!)}`,
                        lastResult.profile_files!.cpu!,
                      )
                    }
                  >
                    Télécharger cpuprofile
                  </button>
                )}
                {lastResult.profile_files.mem && (
                  <button
                    type="button"
                    className="btn btn--sm"
                    onClick={() =>
                      void downloadWithTicket(
                        `/api/v1/fibcpu/profiles/${encodeURIComponent(lastResult.profile_files!.mem!)}`,
                        lastResult.profile_files!.mem!,
                      )
                    }
                  >
                    Télécharger memprofile
                  </button>
                )}
              </div>

              {pprofCmd && (
                <div className="row mono-num" style={{ fontSize: "0.8rem" }}>
                  <code>{pprofCmd}</code>
                  <button
                    type="button"
                    className="btn btn--sm btn--ghost"
                    onClick={() => void handleCopyPprof()}
                  >
                    {copiedCmd ? "Copié" : "Copier commande pprof"}
                  </button>
                </div>
              )}
            </div>
          )}
        </section>
      )}
    </div>
  );
}
