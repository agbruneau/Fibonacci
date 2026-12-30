# System Context — C4 Level 1

FibCalc seen from the outside: the user, the operating system, and the local filesystem.

```mermaid
C4Context
    title System Context Diagram — FibCalc (C4 Level 1)

    Person(user, "User", "Developer or researcher computing Fibonacci/Lucas numbers and verifying TitanCert attestations")

    System(fibcalc, "FibCalc", "Stateless pure-Go/ASM []uint64 Fibonacci & Lucas calculator (CLI -format none|bin|sci, -list/-range, -verify)")

    System_Ext(os, "Operating System", "CPU topology, memory/disk preflight, runtime/metrics, QPC clock, SIGINT/SIGTERM")
    System_Ext(fs, "File System", "Atomic FIBC/LUCC v1 streams (-o), TitanCert JSON (-cert-out), Ed25519 keys (-sign-key/-verify-pubkey), pprof profiles")

    Rel(user, fibcalc, "Invokes CLI flags / scripts")
    Rel(fibcalc, os, "Reads CPU/memory metrics and handles OS signals")
    Rel(fibcalc, fs, "Reads keys/frames/certs and writes atomic outputs")
```

---
[← Back to the architecture hub](./README.md) · Narrative legend: [`ARCH.md` §1](../ARCH.md#1-project-overview).
