import { validateUint64 } from "./validators";
import type {
  IndicatorsO1,
  JobRecord,
  TargetExecutionResult,
  TargetID,
} from "../types/api";

// Constante Q64 alignée bit à bit sur cockpit/internal/adapters/fibcpu/indicators.go :
// log10TwoQ64 = floor(log10(2) * 2^64).
const LOG10_TWO_Q64 = 0x4d104d427de7fbccn;
const LOG2_PHI = Math.log2((1 + Math.sqrt(5)) / 2);
const HALF_LOG2_5 = 0.5 * Math.log2(5);

/**
 * Calcul O(1) de repli aligné sur la formule Go Q64 exacte
 * (`cockpit/internal/adapters/fibcpu/indicators.go`).
 * Utilisé uniquement lorsque `result.indicators_o1` est absent (runs historiques).
 */
export function computeIndicatorsO1Fallback(
  nStr: string,
  bitlenStr: string,
  computeMs: number | null,
): IndicatorsO1 | null {
  const nRes = validateUint64(nStr);
  const bitRes = validateUint64(bitlenStr);
  if (!nRes.ok || !bitRes.ok) {
    return null;
  }

  const nBig = nRes.value;
  const bitBig = bitRes.value;
  const doublingSteps = nBig > 0n ? nBig.toString(2).length : 0;

  let estimatedDigits: number;
  if (bitBig === 0n) {
    estimatedDigits = 1;
  } else {
    const exp10 = ((bitBig - 1n) * LOG10_TWO_Q64) >> 64n;
    estimatedDigits = Number(exp10 + 1n);
  }

  let goldenRatioDeviation = 0;
  if (nBig >= 3n && bitBig > 0n) {
    const bitNum = Number(bitBig);
    const expectedBitlen = Number(nBig) * LOG2_PHI - HALF_LOG2_5 + 1.0;
    const dev = Math.abs(bitNum - expectedBitlen) / bitNum;
    if (Number.isFinite(dev)) {
      goldenRatioDeviation = dev;
    }
  }

  let bitsPerSec = 0;
  let digitsPerSec = 0;
  let stepsPerSec = 0;
  if (computeMs !== null && Number.isFinite(computeMs) && computeMs > 0) {
    const sec = computeMs / 1000;
    bitsPerSec = Number(bitBig) / sec;
    digitsPerSec = estimatedDigits / sec;
    stepsPerSec = doublingSteps / sec;
  }

  return {
    estimated_digits: estimatedDigits,
    golden_ratio_deviation: goldenRatioDeviation,
    n_mod_3_even: nBig % 3n === 0n,
    doubling_steps: doublingSteps,
    bits_per_sec: bitsPerSec,
    digits_per_sec: digitsPerSec,
    steps_per_sec: stepsPerSec,
  };
}

/**
 * Résout les indicateurs O(1) en privilégiant la source de vérité Go
 * (`result.indicators_o1`) et en basculant vers le repli exact aligné si absent.
 */
export function resolveIndicatorsO1(
  result: TargetExecutionResult | null | undefined,
  fallbackN?: string | null,
): IndicatorsO1 | null {
  if (!result) {
    return null;
  }
  if (result.indicators_o1) {
    return result.indicators_o1;
  }
  if (!fallbackN || !result.bitlen) {
    return null;
  }
  return computeIndicatorsO1Fallback(fallbackN, result.bitlen, result.compute_ms);
}

export function extractJobSingleN(job: JobRecord): string | null {
  if (!job.request || typeof job.request !== "object") {
    return null;
  }
  const req = job.request as { mode?: unknown; n?: unknown };
  if (req.mode === "list") {
    return null;
  }
  if (typeof req.n === "string" && req.n.trim().length > 0) {
    return req.n.trim();
  }
  return null;
}

const TARGET_SUBLABELS: Readonly<Record<TargetID, string>> = {
  "fibcpu:fast": "Go Fast Doubling",
  "fibcpu:matrix": "Go Matrice 2×2",
  "fibcpu:fft": "Go Takahashi FFT",
  "fibcpu:all": "Go 3 algorithmes",
  "fibcpu:gmp": "Go + GMP (C)",
  "poly:go": "Go big.Int",
  "poly:rust": "Rust NTT",
  "poly:ts": "TypeScript BigInt",
  "poly:py": "Python Karatsuba",
  "fibgpu:cpu-flint": "C++/FLINT CPU",
  "fibgpu:cuda-ntt": "CUDA NTT",
  "fibgpu:cuda-cufft": "CUDA cuFFT FP64",
  "fibgpu:colab:cpu-flint": "Colab C++/FLINT",
  "fibgpu:colab:cuda-ntt": "Colab CUDA NTT",
  "fibgpu:colab:cuda-cufft": "Colab CUDA cuFFT",
  "fibcpugpu:cpu": "C++20 AVX2 + C5",
  "fibcpugpu:cuda": "CUDA 3×64b + DAG",
  "fibcpugpu:colab:cpu": "Colab C++20 CPU",
  "fibcpugpu:colab:cuda": "Colab CUDA 3×64b",
  "fibcpugpu:hybrid": "Hybride 4 piliers",
};

export function getTargetSublabel(id: TargetID): string {
  return TARGET_SUBLABELS[id] ?? id;
}
