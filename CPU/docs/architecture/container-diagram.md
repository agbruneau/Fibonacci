# Container Diagram — C4 Level 2

Logical containers matching the **`7` production packages** and **`7` direct internal imports** enforced by [`internal/arch_test.go`](../../internal/arch_test.go).

```mermaid
C4Container
    title Container Diagram — FibCalc (C4 Level 2)

    Person(user, "User / Orchestrator CLI")

    Container_Boundary(fibcalc, "FibCalc Application (github.com/agbruneau/Fib/CPU)") {
        Container(main, "cmd/fibcalc", "Go CLI Entrypoint", "Injects Version/Commit/BuildDate via -ldflags and calls cli.Main")
        Container(golden, "cmd/generate-golden", "Golden Generator", "Standalone iterative math/big oracle generating 26 binary FIBC vectors (0 internal imports)")
        Container(cli, "internal/cli", "CLI & Orchestration", "37 registered flags, 21 FIBCALC_* + NO_COLOR, OS preflight, writeAtomicFile, Main/Run")
        Container(fib, "internal/fib", "Sequence Engine", "Runner, Takahashi fast, signedNat matrix, StreamRange/StreamIndices, Arena, GCController")
        Container(cert, "internal/cert", "Cryptographic Oracle", "Witnesses M1/M2/Cassini/Pell, Binet 832b, TitanCert v1/v1.1/v1.2, Ed25519, Build/Verify/Compare")
        Container(arith, "internal/arith", "3-Tier Arithmetic Leaf", "Nat ([]uint64), Engine, 31 amd64 / 30 arm64 ASM + pure-Go, Karatsuba, Fermat FFT, 3-prime 5-smooth NTT")
        Container(fibc, "internal/fibc", "Binary & Sci Leaf", "FIBC/LUCC v1 codecs, BoundarySHA256, Merkle RFC 6962, ReduceModPrimes, O(1) sci61")
    }

    Rel(user, main, "Invokes CLI")
    Rel(user, golden, "Refreshes golden vectors")
    Rel(main, cli, "Imports")
    Rel(cli, arith, "Imports")
    Rel(cli, fib, "Imports")
    Rel(cli, cert, "Imports")
    Rel(cli, fibc, "Imports")
    Rel(fib, arith, "Imports")
    Rel(cert, fibc, "Imports")
```

---
[← Back to the architecture hub](./README.md) · Narrative legend: [`ARCH.md` §2](../ARCH.md#2-high-level-architecture-clean-architecture).
