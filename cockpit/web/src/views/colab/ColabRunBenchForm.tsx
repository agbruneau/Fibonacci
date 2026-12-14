import type { ValidationResult } from "../../lib/validators";
import type { ColabAccelerator } from "../../types/api";

export interface AcceleratorMeta {
  id: ColabAccelerator;
  vramLabel: string;
  cuRatePerHour: number;
  highMemCuRatePerHour?: number;
  slowFp64: boolean;
}

export const COLAB_ACCELERATORS: readonly AcceleratorMeta[] = [
  { id: "cpu", vramLabel: "CPU (0 Gio VRAM)", cuRatePerHour: 0.08, highMemCuRatePerHour: 0.26, slowFp64: false },
  { id: "T4", vramLabel: "16 Gio VRAM", cuRatePerHour: 1.07, slowFp64: true },
  { id: "L4", vramLabel: "24 Gio VRAM", cuRatePerHour: 3.09, slowFp64: true },
  { id: "A100", vramLabel: "80 Gio VRAM", cuRatePerHour: 13.1, slowFp64: false },
  { id: "G4", vramLabel: "96 Gio VRAM", cuRatePerHour: 8.9, slowFp64: true },
  { id: "H100", vramLabel: "80 Gio VRAM", cuRatePerHour: 18.05, slowFp64: false },
];

export type ColabEngine = "cpu-flint" | "cuda-ntt" | "cuda-cufft";

export interface ColabRunBenchFormProps {
  accelerator: ColabAccelerator;
  engine: ColabEngine;
  nValue: string;
  benchMode: boolean;
  benchScales: string;
  benchWarmup: number;
  benchRuns: number;
  sessionName: string;
  keepSession: boolean;
  highMem: boolean;
  remoteBuild: boolean;
  allowSlowFp64: boolean;
  d2Validation: ValidationResult<{ effectiveEngine: ColabEngine }>;
  submitting: boolean;
  onAcceleratorChange: (next: ColabAccelerator) => void;
  onEngineChange: (next: ColabEngine) => void;
  onNValueChange: (next: string) => void;
  onBenchModeChange: (next: boolean) => void;
  onBenchScalesChange: (next: string) => void;
  onBenchWarmupChange: (next: number) => void;
  onBenchRunsChange: (next: number) => void;
  onSessionNameChange: (next: string) => void;
  onKeepSessionChange: (next: boolean) => void;
  onHighMemChange: (next: boolean) => void;
  onRemoteBuildChange: (next: boolean) => void;
  onAllowSlowFp64Change: (next: boolean) => void;
  onSubmit: (e: React.FormEvent) => void;
}

export function ColabRunBenchForm({
  accelerator,
  engine,
  nValue,
  benchMode,
  benchScales,
  benchWarmup,
  benchRuns,
  sessionName,
  keepSession,
  highMem,
  remoteBuild,
  allowSlowFp64,
  d2Validation,
  submitting,
  onAcceleratorChange,
  onEngineChange,
  onNValueChange,
  onBenchModeChange,
  onBenchScalesChange,
  onBenchWarmupChange,
  onBenchRunsChange,
  onSessionNameChange,
  onKeepSessionChange,
  onHighMemChange,
  onRemoteBuildChange,
  onAllowSlowFp64Change,
  onSubmit,
}: ColabRunBenchFormProps) {
  const highMemDisabled =
    accelerator === "L4" || accelerator === "G4" || accelerator === "H100";
  const remoteBuildDisabled = engine === "cpu-flint";
  const allowSlowFp64Disabled = engine !== "cuda-cufft";

  return (
    <form
      className="card card--colab"
      onSubmit={onSubmit}
      aria-label="Configuration run Colab"
    >
      <h2 className="card-title">Lancement FibGPU Colab (D2)</h2>

      <div className="row">
        <label className="row">
          <span>Accélérateur :</span>
          <select
            className="select mono-num"
            aria-label="Accélérateur Colab"
            value={accelerator}
            onChange={(e) =>
              onAcceleratorChange(e.target.value as ColabAccelerator)
            }
          >
            {COLAB_ACCELERATORS.map((acc) => (
              <option key={acc.id} value={acc.id}>
                {acc.id} — {acc.vramLabel} (~{acc.cuRatePerHour.toFixed(2)}
                {acc.highMemCuRatePerHour !== undefined
                  ? `/${acc.highMemCuRatePerHour.toFixed(2)} high-mem`
                  : ""}{" "}
                CU/h)
              </option>
            ))}
          </select>
        </label>

        <label className="row">
          <span>Moteur :</span>
          <select
            className="select mono-num"
            aria-label="Moteur Colab"
            value={engine}
            onChange={(e) => onEngineChange(e.target.value as ColabEngine)}
          >
            <option value="cpu-flint">cpu-flint</option>
            <option value="cuda-ntt">cuda-ntt</option>
            <option value="cuda-cufft">cuda-cufft</option>
          </select>
        </label>
      </div>

      <div className="row">
        <label className="check-pill">
          <input
            type="checkbox"
            checked={benchMode}
            onChange={(e) => onBenchModeChange(e.target.checked)}
          />
          <span>Mode fibgpu bench --target colab</span>
        </label>
      </div>

      {benchMode ? (
        <div className="row">
          <label className="row">
            <span>Échelles :</span>
            <input
              type="text"
              className="input mono-num"
              aria-label="Échelles benchmark Colab"
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              value={benchScales}
              onChange={(e) => onBenchScalesChange(e.target.value)}
            />
          </label>
          <label className="row">
            <span>warmup :</span>
            <input
              type="number"
              min={0}
              className="input mono-num"
              value={benchWarmup}
              onChange={(e) => onBenchWarmupChange(Number(e.target.value))}
            />
          </label>
          <label className="row">
            <span>runs :</span>
            <input
              type="number"
              min={1}
              className="input mono-num"
              value={benchRuns}
              onChange={(e) => onBenchRunsChange(Number(e.target.value))}
            />
          </label>
        </div>
      ) : (
        <label className="row">
          <span>N :</span>
          <input
            type="text"
            className="input mono-num"
            aria-label="Indice N Colab"
            autoCorrect="off"
            autoCapitalize="none"
            spellCheck={false}
            value={nValue}
            onChange={(e) => onNValueChange(e.target.value)}
          />
        </label>
      )}

      <div className="row">
        <label className="row">
          <span>--session :</span>
          <input
            type="text"
            className="input mono-num"
            aria-label="Nom de session Colab"
            autoCorrect="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder="demo-a100"
            value={sessionName}
            onChange={(e) => onSessionNameChange(e.target.value)}
          />
        </label>

        <label className="check-pill">
          <input
            type="checkbox"
            checked={keepSession}
            onChange={(e) => onKeepSessionChange(e.target.checked)}
          />
          <span>--keep</span>
        </label>

        <label
          className={`check-pill${highMemDisabled ? " text-muted" : ""}`}
          title={
            highMemDisabled
              ? `--high-mem est désactivé/ignoré sur l'accélérateur Colab ${accelerator}`
              : undefined
          }
        >
          <input
            type="checkbox"
            disabled={highMemDisabled}
            checked={!highMemDisabled && highMem}
            onChange={(e) => onHighMemChange(e.target.checked)}
          />
          <span>--high-mem</span>
        </label>

        <label
          className={`check-pill${remoteBuildDisabled ? " text-muted" : ""}`}
          title={
            remoteBuildDisabled
              ? "--remote-build est interdit avec le moteur cpu-flint"
              : undefined
          }
        >
          <input
            type="checkbox"
            disabled={remoteBuildDisabled}
            checked={!remoteBuildDisabled && remoteBuild}
            onChange={(e) => onRemoteBuildChange(e.target.checked)}
          />
          <span>--remote-build</span>
        </label>

        <label
          className={`check-pill${allowSlowFp64Disabled ? " text-muted" : ""}`}
          title={
            allowSlowFp64Disabled
              ? "--allow-slow-fp64 n'est autorisé qu'avec cuda-cufft"
              : undefined
          }
        >
          <input
            type="checkbox"
            disabled={allowSlowFp64Disabled}
            checked={!allowSlowFp64Disabled && allowSlowFp64}
            onChange={(e) => onAllowSlowFp64Change(e.target.checked)}
          />
          <span>--allow-slow-fp64</span>
        </label>
      </div>

      {!d2Validation.ok && (
        <div className="banner banner--error" role="alert">
          <span>{d2Validation.message}</span>
        </div>
      )}

      {d2Validation.ok && d2Validation.warnings.length > 0 && (
        <div className="banner banner--warn" role="status">
          {d2Validation.warnings.map((w) => (
            <div key={w.code}>{w.message}</div>
          ))}
        </div>
      )}

      <div className="row">
        <button
          type="submit"
          className="btn btn--colab"
          disabled={!d2Validation.ok || submitting}
        >
          Lancer sur Colab
        </button>
      </div>
    </form>
  );
}
