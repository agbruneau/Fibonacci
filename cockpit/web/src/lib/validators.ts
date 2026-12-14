import type { ColabAccelerator, ErrorCode, RunRequest } from "../types/api";

export const MAX_UINT64 = 18_446_744_073_709_551_615n;
export const MAX_LIST_TERMS = 100_001;
export const POLY_PY_WARN_THRESHOLD = 10_000_000n;
export const POLY_SLOW_ALGO_WARN_THRESHOLD = 200_000n;
export const FIBGPU_PARITY_MAX_N = 100_000_000n;
export const FIBCPUGPU_CPU_MAX_N = 10_000_000_000n;
export const FIBCPUGPU_CUDA_MAX_N = 100_000_000_000n;
export const FIBCPUGPU_STEP_RE = /^[0-9]+[KMBkmb]?$/;

export interface ValidationWarning {
  code: string;
  message: string;
  blockingWithoutOverride?: boolean;
}

export type ValidationResult<T = undefined> =
  | {
      ok: true;
      value: T;
      warnings: ValidationWarning[];
    }
  | {
      ok: false;
      code: ErrorCode;
      message: string;
      field?: string;
    };

export function validateUint64(raw: string): ValidationResult<bigint> {
  const trimmed = raw.trim();
  if (!/^[0-9]+$/.test(trimmed)) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "Entier non signé strict attendu (chiffres 0-9 uniquement).",
      field: "n",
    };
  }
  const value = BigInt(trimmed);
  if (value > MAX_UINT64) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "La valeur dépasse la borne maximale uint64 (2^64 - 1).",
      field: "n",
    };
  }
  return { ok: true, value, warnings: [] };
}

export interface ListSpecParsed {
  count: number;
  maxN: bigint;
}

export function parseListSpecCount(
  spec: string,
): ValidationResult<ListSpecParsed> {
  const trimmed = spec.trim();
  if (!trimmed) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "Spécification de liste vide.",
      field: "list_spec",
    };
  }

  // Plage "A..B"
  if (trimmed.includes("..")) {
    const parts = trimmed.split("..");
    if (parts.length !== 2) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "Syntaxe de plage invalide (format attendu : A..B).",
        field: "list_spec",
      };
    }
    const aRes = validateUint64(parts[0] ?? "");
    const bRes = validateUint64(parts[1] ?? "");
    if (!aRes.ok || !bRes.ok) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "Bornes de plage A..B invalides (uint64 requis).",
        field: "list_spec",
      };
    }
    if (bRes.value < aRes.value) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "La borne supérieure B doit être supérieure ou égale à A.",
        field: "list_spec",
      };
    }
    const countBig = bRes.value - aRes.value + 1n;
    if (countBig > BigInt(MAX_LIST_TERMS)) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: `La plage dépasse le plafond de ${MAX_LIST_TERMS} termes.`,
        field: "list_spec",
      };
    }
    return {
      ok: true,
      value: { count: Number(countBig), maxN: bRes.value },
      warnings: [],
    };
  }

  // Liste explicite "n1,n2,..."
  if (trimmed.includes(",")) {
    const tokens = trimmed.split(",").map((t) => t.trim());
    if (tokens.length > MAX_LIST_TERMS) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: `La liste dépasse le plafond de ${MAX_LIST_TERMS} termes.`,
        field: "list_spec",
      };
    }
    let maxN = 0n;
    for (const tok of tokens) {
      const parsed = validateUint64(tok);
      if (!parsed.ok) {
        return {
          ok: false,
          code: "ERR_USAGE",
          message: `Terme invalide dans la liste : "${tok}".`,
          field: "list_spec",
        };
      }
      if (parsed.value > maxN) {
        maxN = parsed.value;
      }
    }
    return {
      ok: true,
      value: { count: tokens.length, maxN },
      warnings: [],
    };
  }

  // Entier simple "N" représentant 0..N
  const single = validateUint64(trimmed);
  if (!single.ok) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "Spécification de liste invalide (N, A..B ou n1,n2,...).",
      field: "list_spec",
    };
  }
  const countBig = single.value + 1n;
  if (countBig > BigInt(MAX_LIST_TERMS)) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: `La plage 0..${single.value.toString()} dépasse le plafond de ${MAX_LIST_TERMS} termes.`,
      field: "list_spec",
    };
  }
  return {
    ok: true,
    value: { count: Number(countBig), maxN: single.value },
    warnings: [],
  };
}

export function validateStrassenThreshold(v: number): ValidationResult<number> {
  if (!Number.isInteger(v) || v < 0) {
    return {
      ok: false,
      code: "ERR_CONFIG",
      message:
        "StrassenThreshold rejette les valeurs négatives : utilisez 0 (Auto) ou un entier ≥ 1.",
      field: "fibcpu.strassen_threshold",
    };
  }
  return { ok: true, value: v, warnings: [] };
}

const VALID_MEMORY_UNITS = new Set(["", "K", "M", "G", "T"]);

export function validateMemoryLimit(
  value: string,
  unit: string,
): ValidationResult<string> {
  const cleanVal = value.trim();
  const cleanUnit = unit.trim().toUpperCase();

  if (!cleanVal && !cleanUnit) {
    return { ok: true, value: "", warnings: [] };
  }
  if (!/^[0-9]+$/.test(cleanVal)) {
    return {
      ok: false,
      code: "ERR_CONFIG",
      message:
        "memory-limit exige un entier non signé sans décimale ni unité collée.",
      field: "fibcpu.memory_limit",
    };
  }
  if (!VALID_MEMORY_UNITS.has(cleanUnit)) {
    return {
      ok: false,
      code: "ERR_CONFIG",
      message:
        'Suffixe de limite mémoire invalide : seuls "", "K", "M", "G" ou "T" sont acceptés (ex. "4G", pas "4GB").',
      field: "fibcpu.memory_limit",
    };
  }
  return { ok: true, value: `${cleanVal}${cleanUnit}`, warnings: [] };
}

const SESSION_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

export function validateSessionName(s: string): ValidationResult<string> {
  const trimmed = s.trim();
  if (!SESSION_NAME_RE.test(trimmed)) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message:
        "Nom de session invalide : doit correspondre à ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$.",
      field: "fibgpu.colab.session",
    };
  }
  return { ok: true, value: trimmed, warnings: [] };
}

export interface FibGpuD2Input {
  subcmd: "run" | "list" | "verify" | "bench";
  target: "local" | "colab";
  engine?: "auto" | "cpu-flint" | "cuda-ntt" | "cuda-cufft";
  accelerator?: ColabAccelerator;
  threads?: number;
  allow_slow_fp64?: boolean;
  high_mem?: boolean;
  session?: string;
  keep?: boolean;
  remote_build?: boolean;
  export_bin?: boolean;
  export_zstd?: boolean;
  format?: "bin" | "sci" | "none";
  sci?: boolean;
  json?: boolean;
  no_fibcpu?: boolean;
  fibcpu_bin?: string;
  parity?: boolean;
  n?: string;
}

const SLOW_FP64_COLAB_ACCELERATORS = new Set<ColabAccelerator>([
  "T4",
  "L4",
  "G4",
]);

export function validateFibGpuD2(
  opts: FibGpuD2Input,
): ValidationResult<{ effectiveEngine: "cpu-flint" | "cuda-ntt" | "cuda-cufft" }> {
  const warnings: ValidationWarning[] = [];

  const effectiveEngine: "cpu-flint" | "cuda-ntt" | "cuda-cufft" =
    opts.engine && opts.engine !== "auto"
      ? opts.engine
      : opts.target === "colab" && opts.accelerator && opts.accelerator !== "cpu"
        ? "cuda-ntt"
        : "cpu-flint";

  // Règles spécifiques au mode list
  if (opts.subcmd === "list") {
    if (opts.target === "colab") {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "fibgpu list est verrouillé en mode local uniquement.",
        field: "target",
      };
    }
    if (effectiveEngine === "cuda-cufft") {
      return {
        ok: false,
        code: "ERR_USAGE",
        message:
          "Le moteur cuda-cufft n'est pas pris en charge en mode liste : utilisez cuda-ntt ou cpu-flint.",
        field: "engine",
      };
    }
    if (opts.export_zstd) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "--zstd n'est pas disponible sur fibgpu list.",
        field: "export_zstd",
      };
    }
    if (opts.sci && (opts.format === "none" || opts.format === "bin" || opts.json)) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "--sci est incompatible avec --format none|bin et --json sur list.",
        field: "sci",
      };
    }
    if (opts.export_bin && opts.format && opts.format !== "bin") {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "--export-bin exige --format bin en mode list.",
        field: "export_bin",
      };
    }
  }

  // Règles spécifiques au mode verify
  if (opts.subcmd === "verify") {
    if (opts.parity && opts.no_fibcpu) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "--parity est incompatible avec --no-fibcpu.",
        field: "parity",
      };
    }
    if (opts.parity && opts.n !== undefined) {
      const parsed = validateUint64(opts.n);
      if (parsed.ok && parsed.value > FIBGPU_PARITY_MAX_N) {
        return {
          ok: false,
          code: "ERR_USAGE",
          message: "verify --parity est limité à N <= 10^8.",
          field: "parity",
        };
      }
    }
  }

  // Options Colab interdites en mode local
  if (opts.target === "local") {
    if (
      opts.accelerator !== undefined ||
      opts.high_mem ||
      opts.session ||
      opts.keep ||
      opts.remote_build
    ) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message:
          "Les options Colab (--accelerator, --high-mem, --session, --keep, --remote-build) sont interdites en mode local.",
        field: "fibgpu.colab",
      };
    }
  }

  // Règles --threads et --allow-slow-fp64
  if (opts.threads !== undefined && effectiveEngine !== "cpu-flint") {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "--threads n'est autorisé qu'avec le moteur cpu-flint.",
      field: "fibgpu.threads",
    };
  }

  if (opts.allow_slow_fp64 && effectiveEngine !== "cuda-cufft") {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "--allow-slow-fp64 n'est autorisé qu'avec le moteur cuda-cufft.",
      field: "fibgpu.allow_slow_fp64",
    };
  }

  // Règles export & fibcpu
  if (opts.export_zstd && !opts.export_bin) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "--zstd requiert --export-bin.",
      field: "export_zstd",
    };
  }
  if (opts.no_fibcpu && opts.fibcpu_bin) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "--no-fibcpu est mutuellement exclusif avec --fibcpu-bin.",
      field: "fibgpu.no_fibcpu",
    };
  }

  // Règles spécifiques Colab
  if (opts.target === "colab") {
    if (opts.session) {
      const sessRes = validateSessionName(opts.session);
      if (!sessRes.ok) {
        return sessRes;
      }
    }
    if (
      opts.accelerator === "cpu" &&
      (effectiveEngine === "cuda-ntt" || effectiveEngine === "cuda-cufft")
    ) {
      return {
        ok: false,
        code: "ERR_USAGE",
        message:
          "Les moteurs CUDA (cuda-ntt, cuda-cufft) sont interdits sur l'accélérateur Colab cpu.",
        field: "fibgpu.colab.accelerator",
      };
    }
    if (opts.remote_build && effectiveEngine === "cpu-flint") {
      return {
        ok: false,
        code: "ERR_USAGE",
        message: "--remote-build est interdit avec le moteur cpu-flint.",
        field: "fibgpu.colab.remote_build",
      };
    }
    if (
      effectiveEngine === "cuda-cufft" &&
      opts.accelerator &&
      SLOW_FP64_COLAB_ACCELERATORS.has(opts.accelerator) &&
      !opts.allow_slow_fp64
    ) {
      return {
        ok: false,
        code: "ERR_SLOW_FP64",
        message: `cuda-cufft sur Colab ${opts.accelerator} exige --allow-slow-fp64 (FP64 lent).`,
        field: "fibgpu.allow_slow_fp64",
      };
    }
    if (
      (opts.accelerator === "L4" ||
        opts.accelerator === "G4" ||
        opts.accelerator === "H100") &&
      opts.high_mem
    ) {
      warnings.push({
        code:
          opts.accelerator === "L4"
            ? "HIGH_MEM_IGNORED_L4"
            : "HIGH_MEM_IGNORED",
        message: `L'option --high-mem est désactivée/ignorée sur l'accélérateur Colab ${opts.accelerator}.`,
      });
    }
  }

  return { ok: true, value: { effectiveEngine }, warnings };
}

export function validateStepToken(raw: string): ValidationResult<string> {
  const trimmed = raw.trim();
  if (!FIBCPUGPU_STEP_RE.test(trimmed)) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message:
        'Pas invalide : utilisez un entier positif ou un suffixe K/M/B (ex. "100", "1K", "10M").',
      field: "step",
    };
  }
  if (/^0+[KMBkmb]?$/.test(trimmed)) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "Le pas de stride doit être strictement supérieur à zéro.",
      field: "step",
    };
  }
  return { ok: true, value: trimmed, warnings: [] };
}

export function validateFibCpuGpuRange(
  startRaw: string,
  endRaw: string,
): ValidationResult<{ start: bigint; end: bigint }> {
  const startRes = validateUint64(startRaw);
  if (!startRes.ok) {
    return { ...startRes, field: "start" };
  }
  const endRes = validateUint64(endRaw);
  if (!endRes.ok) {
    return { ...endRes, field: "end" };
  }
  if (endRes.value < startRes.value) {
    return {
      ok: false,
      code: "ERR_USAGE",
      message: "La borne end doit être supérieure ou égale à start.",
      field: "end",
    };
  }
  return {
    ok: true,
    value: { start: startRes.value, end: endRes.value },
    warnings: [],
  };
}

export function isExportZstdAllowedForTargets(
  mode: "single" | "list",
  targets: readonly string[],
): boolean {
  const hasAnyFibGPU = targets.some((t) => t.startsWith("fibgpu:"));
  const hasAnyFibCPUGPU = targets.some((t) => t.startsWith("fibcpugpu:"));
  if (mode === "single") {
    return hasAnyFibGPU || hasAnyFibCPUGPU;
  }
  if (mode === "list") {
    return hasAnyFibCPUGPU && !hasAnyFibGPU;
  }
  return false;
}

export function evaluateClientRunWarnings(
  req: RunRequest,
): ValidationWarning[] {
  const warnings: ValidationWarning[] = [];
  let maxN = 0n;

  if (req.mode === "single" && req.n) {
    const parsed = validateUint64(req.n);
    if (parsed.ok) {
      maxN = parsed.value;
    }
  } else if (req.mode === "list" && req.list_spec) {
    const parsed = parseListSpecCount(req.list_spec);
    if (parsed.ok) {
      maxN = parsed.value.maxN;
    }
  }

  if (req.targets.includes("poly:py") && maxN > POLY_PY_WARN_THRESHOLD) {
    warnings.push({
      code: "POLY_PY_SLOW_KARATSUBA",
      message:
        "poly:py (Karatsuba monothread) dépasse 10M : confirmation des paliers longs requise.",
      blockingWithoutOverride: true,
    });
  }

  const hasPolyTarget = req.targets.some((t) => t.startsWith("poly:"));
  const polyAlgo = req.fibpoly?.algo;
  if (
    hasPolyTarget &&
    (polyAlgo === "iterative" || polyAlgo === "all") &&
    maxN > POLY_SLOW_ALGO_WARN_THRESHOLD
  ) {
    warnings.push({
      code: "POLY_QUADRATIC_ALGO",
      message: `L'algorithme ${polyAlgo} (complexité O(n²)) dépasse 200 000 : confirmation des paliers longs requise.`,
      blockingWithoutOverride: true,
    });
  }

  if (req.mode === "list" && hasPolyTarget && req.format !== "none") {
    warnings.push({
      code: "POLY_LIST_TIME_INCLUDES_IO",
      message:
        "En mode liste bin/sci, le temps mesuré par FibPolyglotte inclut l'encodage et les entrées/sorties.",
    });
  }

  if (
    req.targets.includes("fibcpugpu:cpu") &&
    maxN > FIBCPUGPU_CPU_MAX_N
  ) {
    warnings.push({
      code: "FIBCPUGPU_CPU_MAX_10B",
      message:
        "fibcpugpu:cpu est borné à 10B : utilisez fibcpugpu:cuda pour dépasser 10B (jusqu'à 100B).",
      blockingWithoutOverride: false,
    });
  }

  if (
    req.export_zstd &&
    req.export_bin &&
    !isExportZstdAllowedForTargets(req.mode, req.targets)
  ) {
    warnings.push({
      code: "ZSTD_UNSUPPORTED_MODE",
      message:
        "La compression .zst n'est autorisée qu'en mode single (FibGPU/FibCPUGPU) ou en liste FibCPUGPU sans FibGPU.",
      blockingWithoutOverride: false,
    });
  }

  return warnings;
}
