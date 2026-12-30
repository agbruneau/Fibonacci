# Container Diagram — C4 Level 2

Logical containers matching the **7 production packages** and **7 internal import edges**.

```mermaid
C4Container
    title Container Diagram — FibCalc (C4 Level 2)

    Person(user, "User")

    Container_Boundary(fibcalc, "FibCalc Application (github.com/agbruneau/Fib/CPU)") {
        Container(main, "cmd/fibcalc", "Go CLI Entrypoint", "Injects Version/Commit/BuildDate and calls cli.Main")
        Container(golden, "cmd/generate-golden", "Golden Generator", "Standalone iterative math/big oracle (0 internal imports)")
        Container(cli, "internal/cli", "CLI & Orchestration", "37 flags, 21 FIBCALC_*, OS preflight, writeAtomicFile, Main/Run")
        Container(fib, "internal/fib", "Sequence Engine", "Runner, Takahashi fast, signedNat matrix, StreamRange/Indices, Arena, GCController")
        Container(cert, "internal/cert", "Cryptographic Oracle", "Witnesses, Binet 832b, TitanCert v1/v1.1/v1.2, Ed25519, Build/Verify/Compare")
        Container(arith, "internal/arith", "3-Tier Arithmetic Leaf", "Nat ([]uint64), Engine, 31 amd64 / 30 arm64 ASM + pure-Go, Karatsuba, Fermat FFT, 3-prime NTT")
        Container(fibc, "internal/fibc", "Binary & Sci Leaf", "FIBC/LUCC v1 codecs, Boundary, Merkle RFC 6962, ReduceModPrimes, O(1) sci")
    }

    Rel(user, main, "Invokes")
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
