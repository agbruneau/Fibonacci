# Configuration Resolution Flow

Precedence order of configuration sources and resolution into `fib.Options` and `arith.EngineConfig`.

```mermaid
flowchart LR
    S1["1. CLI Flags (37 flags, strict -n decimal)"] --> P1["cli.ParseConfig"]
    S2["2. Environment Variables (21 FIBCALC_* vars)"] --> P1
    P1 --> P2["ApplyAdaptiveThresholds<br/>Workers -> 0 / 16384 / 32768<br/>FFT -> 220000 (64b) / 110000 (32b)<br/>Strassen -> 1024 / 2048"]
    P2 --> P3["AppConfig.Validate<br/>(rejects removed flags & -algo fft with exit 4)"]
    P3 --> P4["validatePreflight (RAM & Disk, 0 gopsutil, 0 unsafe)"]
    P4 --> P5["arith.NewEngine + fib.NewRunner<br/>fib.Options (MemoryLimitBytes -> Compact NTT if < 48 GiB)"]
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §8](../../ARCH.md#8-configuration-and-environment).
