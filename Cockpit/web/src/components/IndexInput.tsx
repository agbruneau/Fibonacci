import type { ReactElement } from 'react';
import {
  INDEX_PRESETS,
  estimateFibonacciMetrics,
  formatBigIntGrouped,
  formatBytes,
  parseIndexBigInt,
} from '../lib/bigint';

export interface IndexInputProps {
  id: string;
  label?: string;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  showPresets?: boolean;
  showTelemetry?: boolean;
}

export function IndexInput({
  id,
  label = 'Indice Fibonacci N (BigInt strict 0..2,5e18)',
  value,
  onChange,
  disabled = false,
  showPresets = true,
  showTelemetry = true,
}: IndexInputProps): ReactElement {
  const parsed = parseIndexBigInt(value);
  const metrics = parsed.ok ? estimateFibonacciMetrics(parsed.value) : null;
  const errorId = `${id}-error`;

  return (
    <div className="index-input-box">
      <div className="field">
        <label className="field-label" htmlFor={id}>
          <span>{label}</span>
          {parsed.ok && (
            <span className="mono tabular-nums text-accent">
              N = {formatBigIntGrouped(parsed.value)}
            </span>
          )}
        </label>
        <input
          id={id}
          type="text"
          inputMode="text"
          autoComplete="off"
          spellCheck={false}
          className={`input mono tabular-nums${parsed.ok ? '' : ' input-invalid'}`}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          aria-invalid={!parsed.ok}
          aria-describedby={parsed.ok ? undefined : errorId}
          placeholder="Ex. 1000000, 1B, 500B, 1T"
        />
        {!parsed.ok && (
          <span id={errorId} className="field-error" role="status">
            {parsed.error}
          </span>
        )}
      </div>

      {showPresets && (
        <div className="preset-bar" role="group" aria-label="Présets d'indice N">
          {INDEX_PRESETS.map((preset) => {
            const isActive = parsed.ok && parsed.value === preset.value;
            return (
              <button
                key={preset.label}
                type="button"
                className={`preset-chip${isActive ? ' preset-chip-active' : ''}`}
                onClick={() => onChange(preset.raw)}
                disabled={disabled}
                aria-pressed={isActive}
              >
                {preset.label}
              </button>
            );
          })}
        </div>
      )}

      {showTelemetry && metrics && (
        <div className="index-telemetry" aria-label="Estimation O(1) de F(N)">
          <div className="telemetry-cell">
            <span className="telemetry-label">Longueur binaire (bitlen)</span>
            <span className="telemetry-value">{formatBigIntGrouped(metrics.bitlen)} bits</span>
          </div>
          <div className="telemetry-cell">
            <span className="telemetry-label">Mots 64 bits (limbs)</span>
            <span className="telemetry-value">{formatBigIntGrouped(metrics.limbs)}</span>
          </div>
          <div className="telemetry-cell">
            <span className="telemetry-label">Taille trame FIBC</span>
            <span className="telemetry-value">{formatBytes(metrics.fibcBytes)}</span>
          </div>
          <div className="telemetry-cell">
            <span className="telemetry-label">Chiffres décimaux (≈)</span>
            <span className="telemetry-value">{formatBigIntGrouped(metrics.decimalDigitsApprox)}</span>
          </div>
        </div>
      )}
    </div>
  );
}
