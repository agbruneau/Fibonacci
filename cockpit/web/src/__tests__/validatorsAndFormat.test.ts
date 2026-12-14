import { describe, expect, it } from "vitest";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
  truncateDecimalPreview,
} from "../lib/format";
import {
  evaluateClientRunWarnings,
  isExportZstdAllowedForTargets,
  parseListSpecCount,
  validateFibCpuGpuRange,
  validateFibGpuD2,
  validateMemoryLimit,
  validateSessionName,
  validateStepToken,
  validateStrassenThreshold,
  validateUint64,
} from "../lib/validators";

describe("Task 14: BigInt IEC formatters & D2/K02-K11 validators", () => {
  it("format_iec_and_uint64_handle_bigint_beyond_max_safe_integer", () => {
    expect(formatBytesIEC("867802416")).toBe("827.6 Mio");
    expect(formatBytesIEC(512n)).toBe("512 o");
    expect(formatBytesIEC(5_368_709_120n)).toBe("5.0 Gio");

    expect(formatUint64Grouped("18446744073709551615")).toBe(
      "18 446 744 073 709 551 615",
    );
    expect(formatUint64Grouped("4611686018427387847")).toBe(
      "4 611 686 018 427 387 847",
    );

    const preview = truncateDecimalPreview("9".repeat(700), 500);
    expect(preview.preview).toHaveLength(500);
    expect(preview.truncated).toBe(true);
    expect(preview.totalDigits).toBe(700);

    const small = truncateDecimalPreview("12345", 500);
    expect(small.truncated).toBe(false);
    expect(small.preview).toBe("12345");

    expect(formatDurationMs(null)).toBe("—");
    expect(formatDurationMs(236.1)).toBe("236.1 ms");
    expect(formatDurationMs(1429.9)).toBe("1.43 s");
  });

  it("validators_enforce_k02_k05_k06_k08_k11_and_d2_rules", () => {
    // uint64 strict
    expect(validateUint64("18446744073709551615").ok).toBe(true);
    expect(validateUint64("18446744073709551616").ok).toBe(false);
    expect(validateUint64("-1").ok).toBe(false);

    // K05: StrassenThreshold rejette -1
    const strassenNeg = validateStrassenThreshold(-1);
    expect(strassenNeg.ok).toBe(false);
    if (!strassenNeg.ok) {
      expect(strassenNeg.code).toBe("ERR_CONFIG");
    }
    expect(validateStrassenThreshold(0).ok).toBe(true);
    expect(validateStrassenThreshold(256).ok).toBe(true);

    // K06: memory-limit rejette 4GB et 1.5G
    const memGB = validateMemoryLimit("4", "GB");
    expect(memGB.ok).toBe(false);
    if (!memGB.ok) expect(memGB.code).toBe("ERR_CONFIG");

    const memDec = validateMemoryLimit("1.5", "G");
    expect(memDec.ok).toBe(false);
    if (!memDec.ok) expect(memDec.code).toBe("ERR_CONFIG");

    const memOk = validateMemoryLimit("8", "G");
    expect(memOk.ok).toBe(true);
    if (memOk.ok) expect(memOk.value).toBe("8G");

    // Plafond list_spec <= 100 001 termes
    const listOk = parseListSpecCount("0..100000");
    expect(listOk.ok).toBe(true);
    if (listOk.ok) expect(listOk.value.count).toBe(100_001);

    const listTooBig = parseListSpecCount("0..100001");
    expect(listTooBig.ok).toBe(false);
    if (!listTooBig.ok) expect(listTooBig.code).toBe("ERR_USAGE");

    // K02: list + cuda-cufft bloqué
    const listCufft = validateFibGpuD2({
      subcmd: "list",
      target: "local",
      engine: "cuda-cufft",
    });
    expect(listCufft.ok).toBe(false);
    if (!listCufft.ok) expect(listCufft.code).toBe("ERR_USAGE");

    // D2: Colab L4 + cuda-cufft exige allow_slow_fp64 + warning high_mem
    const colabL4NoFlag = validateFibGpuD2({
      subcmd: "run",
      target: "colab",
      engine: "cuda-cufft",
      accelerator: "L4",
      high_mem: true,
    });
    expect(colabL4NoFlag.ok).toBe(false);
    if (!colabL4NoFlag.ok) expect(colabL4NoFlag.code).toBe("ERR_SLOW_FP64");

    const colabL4WithFlag = validateFibGpuD2({
      subcmd: "run",
      target: "colab",
      engine: "cuda-cufft",
      accelerator: "L4",
      allow_slow_fp64: true,
      high_mem: true,
    });
    expect(colabL4WithFlag.ok).toBe(true);
    if (colabL4WithFlag.ok) {
      expect(
        colabL4WithFlag.warnings.some((w) => w.code === "HIGH_MEM_IGNORED_L4"),
      ).toBe(true);
    }

    // D2: Colab cpu-flint + remote_build -> ERR_USAGE
    const colabRemoteFlint = validateFibGpuD2({
      subcmd: "run",
      target: "colab",
      engine: "cpu-flint",
      accelerator: "T4",
      remote_build: true,
    });
    expect(colabRemoteFlint.ok).toBe(false);
    if (!colabRemoteFlint.ok) expect(colabRemoteFlint.code).toBe("ERR_USAGE");

    // SEC-VAL-01: session name
    expect(validateSessionName("../bad").ok).toBe(false);
    expect(validateSessionName("demo-a100_1.0").ok).toBe(true);

    // T15: FibCPUGPU range, step token & zstd rules_d2 parity
    expect(validateStepToken("1K").ok).toBe(true);
    expect(validateStepToken("0K").ok).toBe(false);
    expect(validateStepToken("bad!").ok).toBe(false);
    expect(validateFibCpuGpuRange("0", "1000").ok).toBe(true);
    expect(validateFibCpuGpuRange("500", "100").ok).toBe(false);

    expect(
      isExportZstdAllowedForTargets("single", ["fibcpugpu:cuda"]),
    ).toBe(true);
    expect(
      isExportZstdAllowedForTargets("list", ["fibcpugpu:cpu"]),
    ).toBe(true);
    expect(
      isExportZstdAllowedForTargets("list", ["fibcpugpu:cpu", "fibgpu:cpu-flint"]),
    ).toBe(false);

    const cpuMaxWarn = evaluateClientRunWarnings({
      mode: "single",
      n: "50000000000",
      targets: ["fibcpugpu:cpu"],
      format: "bin",
    });
    expect(cpuMaxWarn.some((w) => w.code === "FIBCPUGPU_CPU_MAX_10B")).toBe(
      true,
    );
  });
});
