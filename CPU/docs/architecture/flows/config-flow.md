# Configuration Resolution Flow

Precedence order of configuration sources, validation, adaptive threshold resolution, preflight checks, and wiring into `*arith.Engine` and `fib.Options`. Note that `-version` / `-V` / `--version` short-circuits in `cli.Run` before `ParseConfig` (`exit 0`), and `-h` / `--help` returns `flag.ErrHelp` (`exit 0`).

```mermaid
flowchart TD
    S1["1. CLI Flags (37 registered flags, strict base-10 -n)"] --> P1
    S2["2. Environment (21 FIBCALC_* vars; flags always win)"] --> P1
    S3["3. NO_COLOR env (read by palette.go)"] --> P1
    P1["cli.ParseConfig: fs.Parse (rejects removed flags & positional args; custom usage uses palette) -> applyEnvOverrides -> AppConfig.Validate (exit 4 on error)"] --> P2["cli.ApplyAdaptiveThresholds (by GOMAXPROCS): Threshold = 0 (<=1) / 16384 (2..16) / 32768 (>16); FFTThreshold = 220000 (all archs); StrassenThreshold = 1024 (>=4) / 2048 (<4)"]
    P2 --> PAL["cli.Run setup: newDiagnosticLogger + newPalette (disables ANSI if NO_COLOR, -q, or -machine) + startProfiling + signal.NotifyContext"]
    S3 --> PAL
    PAL --> P3{"-verify set?"}
    P3 -- "yes" --> V["runVerify -> cert.VerifyFile (+ optional LoadAndVerifyFile & CompareResult); bypasses preflight, Engine & Runner"]
    P3 -- "no" --> P4["validatePreflight: RAM (validateMemoryBudget via /proc/meminfo, sysctl hw.memsize, or Windows lazy CIM >= 4 GiB) & Disk (validateOutputDiskSpace; 0 gopsutil, 0 unsafe)"]
    P4 --> P5["arith.NewEngine(EngineConfig{}) (Workers = GOMAXPROCS, NTT >= 192 Mi limbs) + fib.NewRunner(eng) + buildFibOptions(cfg, logger)"]
    P5 --> P6["fib.Options: Compact NTT active iff 0 < MemoryLimitBytes < 48 GiB (from -memory-limit / FIBCALC_MEMORY_LIMIT); unset (0) uses Direct NTT"]
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §8](../../ARCH.md#8-configuration-and-environment).
