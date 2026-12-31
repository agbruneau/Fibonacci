# System Context — C4 Level 1

FibCalc seen from the outside: the interactive user, optional black-box CLI orchestrators from the monorepo (`Cockpit/`, `Colab/`), the operating system and CPU hardware, and the local filesystem.

```mermaid
C4Context
    title System Context Diagram — FibCalc (C4 Level 1)

    Person(user, "User / Researcher", "Developer or researcher computing F(N)/L(N) via CLI and verifying TitanCert attestations")
    System_Ext(orch, "Black-Box CLI Orchestrators (Optional)", "FibCockpit (Cockpit/) and FibColab (Colab/) invoking fibcalc strictly via CLI (-machine, -progress-stderr; 0 Go imports)")

    System(fibcalc, "FibCalc (CPU/)", "Stateless pure-Go/ASM []uint64 Fibonacci & Lucas calculator (-sequence fib|lucas|pair, -format none|bin|sci, -list/-range, -verify, -cert-out)")

    System_Ext(os, "Operating System & Hardware", "CPU topology (GOMAXPROCS, BMI2/ADX), RAM/disk preflight, runtime/metrics, GetSystemTimePreciseAsFileTime / time.Now, SIGINT/SIGTERM")
    System_Ext(fs, "Local File System", "Scoped reads (os.OpenRoot) & atomic 0600 writes (writeAtomicFile): FIBC/LUCC v1 streams (-o), TitanCert JSON (-cert-out/-compare-cert), Ed25519 keys, pprof profiles")

    Rel(user, fibcalc, "Invokes CLI flags / scripts")
    Rel(orch, fibcalc, "Invokes black-box CLI (-machine, -progress-stderr)")
    Rel(fibcalc, os, "Probes CPU/RAM/disk, reads runtime/metrics, handles OS signals")
    Rel(fibcalc, fs, "Reads keys/frames/certs and writes atomic outputs")
```

---
[← Back to the architecture hub](./README.md) · Narrative legend: [`ARCH.md` §1](../ARCH.md#1-project-overview).
