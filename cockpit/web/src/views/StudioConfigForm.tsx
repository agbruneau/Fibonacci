import { useId } from "react";
import { formatUint64Grouped } from "../lib/format";
import { getTargetSublabel } from "../lib/indicatorsO1";
import {
  isExportZstdAllowedForTargets,
  type ValidationResult,
} from "../lib/validators";
import type { EnvSnapshot, TargetID } from "../types/api";

const PRESETS: ReadonlyArray<{ label: string; value: string }> = [
  { label: "93", value: "93" },
  { label: "1000", value: "1000" },
  { label: "1M", value: "1000000" },
  { label: "10M", value: "10000000" },
  { label: "100M", value: "100000000" },
  { label: "1B", value: "1000000000" },
  { label: "10B", value: "10000000000" },
  { label: "50B", value: "50000000000" },
  { label: "100B", value: "100000000000" },
];

const LOCAL_TARGET_GROUPS: ReadonlyArray<{
  title: string;
  targets: readonly TargetID[];
}> = [
  {
    title: "FibCPU",
    targets: ["fibcpu:fast", "fibcpu:matrix", "fibcpu:fft", "fibcpu:all"],
  },
  {
    title: "FibPolyglotte",
    targets: ["poly:go", "poly:rust", "poly:ts", "poly:py"],
  },
  {
    title: "FibGPU (WSL2 / Linux)",
    targets: ["fibgpu:cpu-flint", "fibgpu:cuda-ntt", "fibgpu:cuda-cufft"],
  },
  {
    title: "FibCPUGPU (C2–C5 Local)",
    targets: ["fibcpugpu:cpu", "fibcpugpu:cuda"],
  },
];

const FOUR_APPROACH_PREFERENCES: ReadonlyArray<readonly TargetID[]> = [
  ["fibcpu:fast"],
  ["poly:rust", "poly:go"],
  ["fibgpu:cuda-ntt", "fibgpu:cpu-flint"],
  ["fibcpugpu:cuda", "fibcpugpu:cpu"],
];

export interface StudioConfigFormProps {
  env: EnvSnapshot | null;
  mode: "single" | "list";
  onModeChange: (next: "single" | "list") => void;
  nValue: string;
  onNChange: (next: string) => void;
  listSpec: string;
  onListSpecChange: (next: string) => void;
  inputValidation: ValidationResult<unknown>;
  showInputError: boolean;
  onInputBlur: () => void;
  estFibcLocal: string | null;
  selectedTargets: readonly TargetID[];
  onToggleTarget: (id: TargetID) => void;
  onSelectTargets: (next: TargetID[]) => void;
  format: "bin" | "sci" | "none";
  onFormatChange: (next: "bin" | "sci" | "none") => void;
  precision: number;
  onPrecisionChange: (next: number) => void;
  timeoutSec: number;
  onTimeoutChange: (next: number) => void;
  exportBin: boolean;
  onExportBinChange: (next: boolean) => void;
  exportZstd: boolean;
  onExportZstdChange: (next: boolean) => void;
  allowSlowFp64: boolean;
  onAllowSlowFp64Change: (next: boolean) => void;
  noFibCpu: boolean;
  onNoFibCpuChange: (next: boolean) => void;
  hasFibGpuTarget: boolean;
  hasFibCpuGpuTarget: boolean;
  fibcpugpuThreads: string;
  onFibcpugpuThreadsChange: (next: string) => void;
  fibcpugpuSpill: "auto" | "off" | "on";
  onFibcpugpuSpillChange: (next: "auto" | "off" | "on") => void;
}

export function StudioConfigForm({
  env,
  mode,
  onModeChange,
  nValue,
  onNChange,
  listSpec,
  onListSpecChange,
  inputValidation,
  showInputError,
  onInputBlur,
  estFibcLocal,
  selectedTargets,
  onToggleTarget,
  onSelectTargets,
  format,
  onFormatChange,
  precision,
  onPrecisionChange,
  timeoutSec,
  onTimeoutChange,
  exportBin,
  onExportBinChange,
  exportZstd,
  onExportZstdChange,
  allowSlowFp64,
  onAllowSlowFp64Change,
  noFibCpu,
  onNoFibCpuChange,
  hasFibGpuTarget,
  hasFibCpuGpuTarget,
  fibcpugpuThreads,
  onFibcpugpuThreadsChange,
  fibcpugpuSpill,
  onFibcpugpuSpillChange,
}: StudioConfigFormProps) {
  const inputErrorId = useId();
  const inputHintId = useId();
  const listCount =
    mode === "list" &&
    inputValidation.ok &&
    inputValidation.value !== null &&
    typeof inputValidation.value === "object" &&
    "count" in inputValidation.value
      ? (inputValidation.value as { count: number }).count
      : null;

  const zstdAllowed = isExportZstdAllowedForTargets(mode, selectedTargets);
  const isTargetSelectable = (targetId: TargetID): boolean => {
    if (mode === "list" && targetId === "fibgpu:cuda-cufft") {
      return false;
    }
    const statusItem = env?.targets.find((t) => t.info.id === targetId);
    if (!statusItem) {
      return true;
    }
    return (
      statusItem.info.available &&
      statusItem.state !== "unavailable" &&
      statusItem.state !== "missing"
    );
  };
  const fourApproachTargets: TargetID[] = [];
  for (const candidates of FOUR_APPROACH_PREFERENCES) {
    const match = candidates.find((id) => isTargetSelectable(id));
    if (match) {
      fourApproachTargets.push(match);
    }
  }
  const advancedActiveCount =
    (timeoutSec !== 300 ? 1 : 0) +
    (exportZstd && zstdAllowed ? 1 : 0) +
    (allowSlowFp64 ? 1 : 0) +
    (noFibCpu ? 1 : 0) +
    (fibcpugpuThreads.trim() !== "" ? 1 : 0) +
    (fibcpugpuSpill !== "auto" ? 1 : 0);

  return (
    <div className="stack">
      {/* Mode + Entrée N / Liste */}
      <section className="card" aria-label="Paramètres d'entrée">
        <div className="row justify-between">
          <fieldset className="form-fieldset">
            <legend className="form-legend">Mode d&apos;entrée</legend>
            <div className="row">
              <label className="check-pill">
                <input
                  type="radio"
                  name="studio-mode"
                  checked={mode === "single"}
                  onChange={() => onModeChange("single")}
                />
                <span>Terme unique (N)</span>
              </label>
              <label className="check-pill">
                <input
                  type="radio"
                  name="studio-mode"
                  checked={mode === "list"}
                  onChange={() => onModeChange("list")}
                />
                <span>Liste / Plage</span>
              </label>
            </div>
          </fieldset>

          {mode === "single" && (
            <div className="row" aria-label="Préréglages N">
              {PRESETS.map((p) => (
                <button
                  key={p.label}
                  type="button"
                  className={`btn btn--sm mono-num${nValue === p.value ? " btn--primary" : ""}`}
                  onClick={() => onNChange(p.value)}
                >
                  {p.label}
                </button>
              ))}
            </div>
          )}
        </div>

        {mode === "single" ? (
          <div className="form-field">
            <label htmlFor="studio-n-input" className="form-label">
              Indice N (uint64)
            </label>
            <div className="row">
              <input
                id="studio-n-input"
                type="text"
                inputMode="numeric"
                size={28}
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                className="input mono-num"
                value={nValue}
                aria-invalid={showInputError ? "true" : undefined}
                aria-describedby={showInputError ? inputErrorId : inputHintId}
                onChange={(e) => onNChange(e.target.value)}
                onBlur={onInputBlur}
              />
              {inputValidation.ok && (
                <span
                  id={inputHintId}
                  className="mono-num text-xs text-secondary"
                >
                  F({formatUint64Grouped(nValue)}) · .fibc estimé :{" "}
                  {estFibcLocal}
                </span>
              )}
            </div>
            {showInputError && !inputValidation.ok && (
              <p id={inputErrorId} className="form-error">
                {inputValidation.message}
              </p>
            )}
          </div>
        ) : (
          <div className="form-field">
            <label htmlFor="studio-list-input" className="form-label">
              Spécification (N, A..B ou n1,n2,...)
            </label>
            <div className="row">
              <input
                id="studio-list-input"
                type="text"
                size={32}
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                className="input mono-num"
                value={listSpec}
                aria-invalid={showInputError ? "true" : undefined}
                aria-describedby={showInputError ? inputErrorId : inputHintId}
                onChange={(e) => onListSpecChange(e.target.value)}
                onBlur={onInputBlur}
              />
              {listCount !== null && (
                <span
                  id={inputHintId}
                  className="mono-num text-xs text-secondary"
                >
                  {listCount} terme(s) (plafond 100 001)
                </span>
              )}
            </div>
            {showInputError && !inputValidation.ok && (
              <p id={inputErrorId} className="form-error">
                {inputValidation.message}
              </p>
            )}
          </div>
        )}
      </section>

      {/* Sélection des cibles + options d'exécution */}
      <section className="card" aria-label="Sélection des cibles">
        <div className="row justify-between">
          <h2 className="card-title">
            Sélection des cibles ({selectedTargets.length})
          </h2>
          <button
            type="button"
            className="btn btn--sm"
            disabled={fourApproachTargets.length === 0}
            onClick={() => onSelectTargets(fourApproachTargets)}
          >
            Sélectionner 4 approches
          </button>
        </div>

        <div className="stack gap-2">
          {LOCAL_TARGET_GROUPS.map((grp) => (
            <fieldset key={grp.title} className="form-fieldset">
              <legend className="form-legend">{grp.title}</legend>
              <div className="row">
                {grp.targets.map((targetId) => {
                  const isCufftListBlocked =
                    mode === "list" && targetId === "fibgpu:cuda-cufft";
                  const statusItem = env?.targets.find(
                    (t) => t.info.id === targetId,
                  );
                  const isUnavailable =
                    statusItem?.state === "unavailable" ||
                    statusItem?.state === "missing";
                  const disabled = isCufftListBlocked || isUnavailable;
                  const checked = selectedTargets.includes(targetId);

                  return (
                    <label
                      key={targetId}
                      className="check-pill check-pill--target"
                      title={
                        isCufftListBlocked
                          ? "Mode terme unique uniquement (utilisez cuda-ntt ou cpu-flint pour une liste)"
                          : statusItem?.skip_reason || getTargetSublabel(targetId)
                      }
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={disabled}
                        aria-label={targetId}
                        onChange={() => onToggleTarget(targetId)}
                      />
                      <span className="target-pill-text">
                        <span className="mono-num">{targetId}</span>
                        <span className="target-sublabel">
                          {getTargetSublabel(targetId)}
                        </span>
                      </span>
                      {isCufftListBlocked && (
                        <span className="text-xs text-poly">
                          (terme unique)
                        </span>
                      )}
                    </label>
                  );
                })}
              </div>
            </fieldset>
          ))}
        </div>

        <div className="row mt-2">
          <div className="form-field">
            <label htmlFor="studio-format-select" className="form-label">
              Format
            </label>
            <select
              id="studio-format-select"
              className="select"
              value={format}
              onChange={(e) =>
                onFormatChange(e.target.value as "bin" | "sci" | "none")
              }
            >
              <option value="bin">FIBC vérifié (bin)</option>
              <option value="sci">Scientifique O(1) (sci)</option>
              <option value="none">Aucun (none)</option>
            </select>
          </div>

          <div className="form-field">
            <label htmlFor="studio-precision-input" className="form-label">
              Précision
            </label>
            <input
              id="studio-precision-input"
              type="number"
              min={1}
              max={34}
              size={6}
              className="input mono-num"
              value={precision}
              onChange={(e) => onPrecisionChange(Number(e.target.value))}
            />
          </div>

          <label className="check-pill">
            <input
              type="checkbox"
              checked={exportBin}
              onChange={(e) => onExportBinChange(e.target.checked)}
            />
            <span>Exporter .fibc</span>
          </label>
        </div>

        <details
          className="studio-advanced-details"
          data-testid="studio-advanced-options"
        >
          <summary className="studio-advanced-summary">
            Options avancées CLI
            {advancedActiveCount > 0
              ? ` (${advancedActiveCount} active${advancedActiveCount > 1 ? "s" : ""})`
              : ""}
          </summary>
          <div className="studio-advanced-body stack gap-2">
            <div className="row">
              <div className="form-field">
                <label htmlFor="studio-timeout-input" className="form-label">
                  Timeout (s)
                </label>
                <input
                  id="studio-timeout-input"
                  type="number"
                  min={5}
                  max={3600}
                  size={8}
                  className="input mono-num"
                  value={timeoutSec}
                  onChange={(e) => onTimeoutChange(Number(e.target.value))}
                />
              </div>

              <label
                className="check-pill"
                title={
                  zstdAllowed
                    ? "Compresser l'export FIBC avec Zstandard"
                    : "Disponible en mode single (FibGPU/FibCPUGPU) ou liste FibCPUGPU sans FibGPU"
                }
              >
                <input
                  type="checkbox"
                  checked={exportZstd && zstdAllowed}
                  disabled={!exportBin || !zstdAllowed}
                  onChange={(e) => onExportZstdChange(e.target.checked)}
                />
                <span>Compresser .zst (FibGPU / FibCPUGPU)</span>
              </label>

              <div className="form-field">
                <label
                  htmlFor="studio-fibcpugpu-threads"
                  className="form-label"
                >
                  FibCPUGPU threads
                </label>
                <input
                  id="studio-fibcpugpu-threads"
                  type="number"
                  min={1}
                  size={6}
                  placeholder="Auto"
                  disabled={!hasFibCpuGpuTarget}
                  className="input mono-num"
                  value={fibcpugpuThreads}
                  onChange={(e) => onFibcpugpuThreadsChange(e.target.value)}
                />
              </div>

              <div className="form-field">
                <label
                  htmlFor="studio-fibcpugpu-spill"
                  className="form-label"
                >
                  FibCPUGPU spill
                </label>
                <select
                  id="studio-fibcpugpu-spill"
                  className="select"
                  disabled={!hasFibCpuGpuTarget}
                  value={fibcpugpuSpill}
                  onChange={(e) =>
                    onFibcpugpuSpillChange(
                      e.target.value as "auto" | "off" | "on",
                    )
                  }
                >
                  <option value="auto">auto</option>
                  <option value="off">off</option>
                  <option value="on">on (O_DIRECT)</option>
                </select>
              </div>

              <label
                className="check-pill"
                title={
                  hasFibGpuTarget
                    ? "Autoriser le calcul FP64 lent sur cuda-cufft"
                    : "Sélectionnez une cible fibgpu:* pour activer cette option"
                }
              >
                <input
                  type="checkbox"
                  checked={allowSlowFp64}
                  disabled={!hasFibGpuTarget}
                  onChange={(e) => onAllowSlowFp64Change(e.target.checked)}
                />
                <span>Autoriser FP64 lent (--allow-slow-fp64)</span>
              </label>

              <label
                className="check-pill"
                title={
                  hasFibGpuTarget
                    ? "Désactiver la contre-vérification FibCPU sur FibGPU"
                    : "Sélectionnez une cible fibgpu:* pour activer cette option"
                }
              >
                <input
                  type="checkbox"
                  checked={noFibCpu}
                  disabled={!hasFibGpuTarget}
                  onChange={(e) => onNoFibCpuChange(e.target.checked)}
                />
                <span>Sans contre-vérification FibCPU (--no-fibcpu)</span>
              </label>
            </div>
          </div>
        </details>
      </section>
    </div>
  );
}
