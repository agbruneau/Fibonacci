import { isColabOrHybridTarget } from "./academicExport";
import { isExportZstdAllowedForTargets } from "./validators";
import type { EnvSnapshot, RunRequest, TargetID } from "../types/api";

export type ScenarioCategory = "all" | "auto" | "preconfigured" | "conformance";

export interface GuidedScenario {
  id: string;
  title: string;
  meta: string;
  description: string;
  category: Exclude<ScenarioCategory, "all">;
  primary?: boolean;
  kind: "studio" | "oracle-fibc";
  autoSubmit?: boolean;
  preset?: Partial<RunRequest>;
}

const HIGH_SCALE_CANDIDATES: readonly TargetID[] = [
  "fibcpu:fast",
  "poly:rust",
  "fibgpu:cpu-flint",
  "fibgpu:cuda-ntt",
  "fibcpugpu:cpu",
  "fibcpugpu:cuda",
];

const POLY_ALL_CANDIDATES: readonly TargetID[] = [
  "poly:rust",
  "poly:go",
  "poly:ts",
  "poly:py",
];

const LIST_LOCAL_CANDIDATES: readonly TargetID[] = [
  "fibcpu:fast",
  "poly:rust",
  "fibgpu:cpu-flint",
  "fibcpugpu:cpu",
];

const FIBCPU_BASE_ALGO_CANDIDATES: readonly TargetID[] = [
  "fibcpu:fast",
  "fibcpu:matrix",
  "fibcpu:fft",
];

const FOUR_APPROACH_PREFERENCES: ReadonlyArray<readonly TargetID[]> = [
  ["fibcpu:fast"],
  ["poly:rust", "poly:go"],
  ["fibgpu:cuda-ntt", "fibgpu:cpu-flint"],
  ["fibcpugpu:cuda", "fibcpugpu:cpu"],
];

const ZSTD_APPROACH_PREFERENCES: ReadonlyArray<readonly TargetID[]> = [
  ["fibgpu:cuda-ntt", "fibgpu:cpu-flint"],
  ["fibcpugpu:cuda", "fibcpugpu:cpu"],
];

export function buildGuidedScenarios(env: EnvSnapshot | null): GuidedScenario[] {
  const targets = env?.targets ?? [];

  const readyLocalIds = targets
    .filter(
      (t) => t.state === "ready" && !isColabOrHybridTarget(t.info.id),
    )
    .map((t) => t.info.id);

  const isTargetRunnable = (id: TargetID): boolean => {
    if (env === null || targets.length === 0) {
      return true;
    }
    const status = targets.find((t) => t.info.id === id);
    return (
      status !== undefined &&
      status.info.available &&
      status.state !== "unavailable" &&
      status.state !== "missing"
    );
  };

  const pickPreferredPerGroup = (
    groups: ReadonlyArray<readonly TargetID[]>,
    fallback: TargetID[],
  ): TargetID[] => {
    const picked: TargetID[] = [];
    for (const group of groups) {
      const match = group.find(isTargetRunnable);
      if (match) {
        picked.push(match);
      }
    }
    return picked.length > 0 ? picked : fallback;
  };

  const filteredHighScale = HIGH_SCALE_CANDIDATES.filter(isTargetRunnable);
  const highScaleTargets: TargetID[] =
    filteredHighScale.length > 0
      ? filteredHighScale
      : ["fibcpu:fast", "poly:rust", "fibgpu:cpu-flint"];

  const expressFallback: TargetID[] = isTargetRunnable("fibcpugpu:cpu")
    ? ["fibcpu:fast", "poly:rust", "poly:go", "fibcpugpu:cpu"]
    : ["fibcpu:fast", "poly:rust", "poly:go"];
  const expressLocalTargets: TargetID[] =
    readyLocalIds.filter((id) => id !== "poly:py").length > 0
      ? readyLocalIds.filter((id) => id !== "poly:py")
      : expressFallback;

  const parityQuickTargets: TargetID[] = expressLocalTargets.slice(0, 4);

  const filteredPoly = POLY_ALL_CANDIDATES.filter(isTargetRunnable);
  const polyAllTargets: TargetID[] =
    filteredPoly.length > 0 ? filteredPoly : [...POLY_ALL_CANDIDATES];

  const filteredList = LIST_LOCAL_CANDIDATES.filter(isTargetRunnable);
  const listLocalTargets: TargetID[] =
    filteredList.length > 0 ? filteredList : ["fibcpu:fast", "poly:rust"];

  const filteredFibCpuAlgos =
    FIBCPU_BASE_ALGO_CANDIDATES.filter(isTargetRunnable);
  const gmpDiscovered = targets.some(
    (t) =>
      t.info.id === "fibcpu:gmp" &&
      t.info.available &&
      t.state !== "unavailable" &&
      t.state !== "missing",
  );
  const fibCpuAlgoTargets: TargetID[] =
    filteredFibCpuAlgos.length > 0
      ? gmpDiscovered
        ? [...filteredFibCpuAlgos, "fibcpu:gmp"]
        : filteredFibCpuAlgos
      : ["fibcpu:fast", "fibcpu:matrix", "fibcpu:fft"];

  const fourEngineTargets = pickPreferredPerGroup(FOUR_APPROACH_PREFERENCES, [
    "fibcpu:fast",
    "poly:rust",
  ]);

  const zstdTargets = pickPreferredPerGroup(ZSTD_APPROACH_PREFERENCES, [
    "fibcpu:fast",
    "poly:rust",
  ]);
  const zstdExportEnabled = isExportZstdAllowedForTargets(
    "single",
    zstdTargets,
  );

  return [
    {
      id: "parity-93",
      title: "Parité & arrondi sci O(1) (N = 93)",
      meta: "~0,1 s · 0 CU · Auto",
      description:
        "Vérifier la parité SHA-256 et l'arrondi exact à la frontière 64 bits.",
      category: "auto",
      primary: true,
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "93",
        targets: parityQuickTargets,
        format: "sci",
        precision: 7,
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "poly-4lang-1m",
      title: "4 langages FibPolyglotte (N = 1M)",
      meta: "~0,2–1 s · 0 CU · Auto",
      description:
        "Comparer Rust NTT, Go big.Int, TypeScript BigInt et Python Karatsuba sur 209k chiffres.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "1000000",
        targets: polyAllTargets,
        format: "bin",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "list-range-1000",
      title: "Plage multi-trames 0..1000 (mode liste)",
      meta: "~0,3–1 s · 0 CU · Auto",
      description:
        "Valider la parité unanime sur 1 001 trames FIBC consécutives en mode liste.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "list",
        list_spec: "0..1000",
        targets: listLocalTargets,
        format: "bin",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "fibcpu-algos-10m",
      title: "Algorithmes FibCPU (N = 10M)",
      meta: "~0,3–1 s · 0 CU · Auto",
      description:
        "Comparer Fast Doubling, Matrice 2×2 et Takahashi FFT (et GMP si compilé) sur 2,09M chiffres.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "10000000",
        targets: fibCpuAlgoTargets,
        format: "bin",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "four-engines-10m",
      title: "Duel des 4 moteurs (N = 10M)",
      meta: "~0,3–1 s · 0 CU · Auto",
      description:
        "Confronter un champion par moteur (FibCPU, FibPolyglotte, FibGPU, FibCPUGPU) sur 2,09M chiffres.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "10000000",
        targets: fourEngineTargets,
        format: "bin",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "sci-precision-15",
      title: "Arrondi sci haute précision P = 15 (N = 1M)",
      meta: "~0,2–0,8 s · 0 CU · Auto",
      description:
        "Tester l'arrondi pair exact à 15 chiffres significatifs extraits en O(1) sans sortie binaire.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "1000000",
        targets: fourEngineTargets,
        format: "sci",
        precision: 15,
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "poly-express-100m",
      title: "Polyglotte express (N = 100M)",
      meta: "~1–3 s · 0 CU · Auto",
      description:
        "Confronter les moteurs locaux multi-langages sur 20,9 millions de chiffres.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "100000000",
        targets: expressLocalTargets,
        format: "bin",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "pure-compute-100m",
      title: "Calcul pur sans I/O (N = 100M, format none)",
      meta: "~1–3 s · 0 CU · Auto",
      description:
        "Mesurer le compute_ms pur des 4 moteurs sans sérialisation binaire ni hachage SHA-256.",
      category: "auto",
      kind: "studio",
      autoSubmit: true,
      preset: {
        mode: "single",
        n: "100000000",
        targets: fourEngineTargets,
        format: "none",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "export-zstd-10m",
      title: "Export archive .fibc.zst (N = 10M)",
      meta: "~0,5–2 s · 0 CU · Pré-configuré",
      description: zstdExportEnabled
        ? "Produire une archive binaire FIBC compressée Zstandard prête à auditer dans l'inspecteur."
        : "Produire un artefact binaire .fibc prêt à auditer dans l'inspecteur (repli sans .zst).",
      category: "preconfigured",
      kind: "studio",
      autoSubmit: false,
      preset: {
        mode: "single",
        n: "10000000",
        targets: zstdTargets,
        format: "bin",
        export_bin: true,
        export_zstd: zstdExportEnabled,
      },
    },
    {
      id: "duel-1b-cpu-gpu",
      title: "Duel 1B CPU vs GPU (croisement)",
      meta: "~5–15 s · 0 CU · Pré-configuré",
      description:
        "Observer le point de croisement CUDA NTT vs CPU sur 209 millions de chiffres (repli CPU auto).",
      category: "preconfigured",
      kind: "studio",
      autoSubmit: false,
      preset: {
        mode: "single",
        n: "1000000000",
        targets: highScaleTargets,
        format: "bin",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "stress-10b-local",
      title: "Paliers extrêmes 10B (calcul pur)",
      meta: "~30–120 s · 0 CU · Pré-configuré",
      description:
        "Évaluer le pré-vol RAM/VRAM et pousser les moteurs natifs sur 2,09 milliards de chiffres sans I/O.",
      category: "preconfigured",
      kind: "studio",
      autoSubmit: false,
      preset: {
        mode: "single",
        n: "10000000000",
        targets: highScaleTargets,
        format: "none",
        export_bin: false,
        export_zstd: false,
      },
    },
    {
      id: "oracle-fibc",
      title: "Inspecter oracle.fibc (preuve < 2 Ko)",
      meta: "Instantané · 0 CU · Conformité",
      description:
        "Auditer l'en-tête binaire FIBC, les 8 résidus premiers et les bornes de Binet.",
      category: "conformance",
      kind: "oracle-fibc",
    },
  ];
}
