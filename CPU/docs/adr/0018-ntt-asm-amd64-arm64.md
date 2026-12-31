# ADR-0018: Noyaux assembleur NTT 3×64 bits & Garner 192 bits (`amd64` BMI2/ADX et `arm64`)

- **Status**: Accepted *(porté et étendu en `v6.0.0` dans `internal/arith/` par [ADR-0019](0019-native-uint64-stateless-rewrite.md) D2/D3/D5)*
- **Date**: 2026-12-28
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: Jalon `J2` (`P4` · `v1.2.0`) — campagne `benchstat` ABBA (`-count=8`, `p < 0,01`, `0 CU`, Intel Core Ultra 9 275HX 24C/24T, `windows/amd64` + `linux/amd64` WSL2, cross-compilation `arm64` / `386` + CI native `ubuntu-24.04-arm`).

> **Addendum `v6.0.0` (`2026-12-30`, [ADR-0019](0019-native-uint64-stateless-rewrite.md) D1/D2/D3/D5)** : les `20` noyaux NTT/Garner `amd64` BMI2/ADX et `arm64` sont conservés dans `internal/arith/{kernels_amd64.go,ntt_amd64.s,kernels_arm64.go,ntt_arm64.s}` (et les noyaux `arith` étendus à `11` sur `amd64` dont `addMulVVWBMI2` + `mulAddVWW`, et `10` sur `arm64`). Le crochet global `nttDispatchOverride` (`atomic.Int32`) est remplacé par `EngineConfig.ForcePureGo` (zéro global), la garde `0 zmm` (`D3`) est portée sur `go tool objdump -gnu` + double témoin négatif (`PROTO-04` + stdlib) dans `scripts/check.sh`, `scripts/check.ps1` et `internal/invariants_test.go`, et le graphe passe à `9` packages / `7` arêtes. Le corps historique ci-dessous est conservé intact.

## Context

L'adoption du moteur hybride Fermat + NTT 3 premiers 64 bits `5-smooth` ([ADR-0017](0017-hybrid-fermat-ntt-scale-100b.md)) a porté `FibCPU` jusqu'à `F(100B)` en Go pur (`math/bits`), tout en laissant deux écarts architecturaux identifiés dans le programme `v1.2.0` (`P4`) :

1. **Débit ALU des noyaux NTT et Garner sur `amd64`** : les papillons Radix-4 (`P1`, `P2`, `P3` Montgomery), les petits étages fusionnés L1 (`DIFSmallStages`/`DITSmallStages`), les produits point à point et la reconstruction CRT Garner `192` bits reposaient exclusivement sur les noyaux portables `ntt_*Ref` (`math/bits`), sans exploiter les instructions BMI2/ADX (`MULXQ`, `ADCXQ`, `ADOXQ`) disponibles sur tous les processeurs `x86-64-v3+`.
2. **Parité `arm64`** : `internal/bigfft` disposait de `9` noyaux arithmétiques multi-mots en assembleur sur `amd64` (`arith_amd64.s`), mais `arm64` retombait entièrement sur `arith_purego.go` et `ntt_kernels_generic.go`, sans validation CI native ARM64.

Les contraintes dures du dépôt imposent en outre : **zéro modification de `CPU/go.mod` / `CPU/go.sum`** (`golang.org/x/sys v0.47.0` déjà présent), **zéro `unsafe`**, **zéro `go:linkname`**, **zéro `//nolint`**, **zéro instruction AVX-512 `zmm`** dans les symboles du module, préservation stricte du DAG **`24` paquets / `49` arêtes** (`internal/arch_test.go`), maintien de `-tags purego` et `GOARCH=386`, et sélection stricte par discipline **`benchstat` ABBA (« mesurer ou retirer »)**.

## Decision

| # | Domaine | Décision | Remplace / précise |
|---|---|---|---|
| **D1** | **Dispatch runtime `amd64` (`x/sys/cpu`) et `20` noyaux BMI2/ADX** | Introduire `internal/bigfft/ntt_dispatch_amd64.go` (`//go:build amd64 && !purego`) et `internal/bigfft/ntt_kernels_amd64.s` (`//go:noescape`, `0 unsafe`, `0 go:linkname`, **`0` instruction `zmm`**). Détection runtime via `golang.org/x/sys/cpu` (`cpu.X86.HasBMI2 && cpu.X86.HasADX`, sans toucher `CPU/go.mod`) : niveau 2 (BMI2+ADX) → `20` noyaux assembleur (`MULXQ`, chaînes de retenues doubles `ADCXQ`/`ADOXQ` dans Garner `192` bits, additions/soustractions modulaires sans branche `LEAQ`+`CMOV`, produits point à point déroulés `2×`) ; niveau 1 (sans BMI2/ADX) → repli automatique vers `ntt_*Ref`. Un crochet atomique `nttDispatchOverride` (`atomic.Int32`) dans `ntt_kernels_ref.go` autorise le forçage `baseline` vs `ASM` sous `-race` dans les tests et benchmarks. | Complète `ADR-0017 D1/D2` |
| **D2** | **Parité `arm64` (`9` noyaux `arith` + `20` noyaux NTT/Garner)** | Introduire `internal/bigfft/arith_arm64.go` + `arith_arm64.s` (parité exacte des `9` noyaux de `arith_amd64.s` : `addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `addSubVV` déroulé `4×` sûr en recouvrement, `negVV`) ainsi que `ntt_dispatch_arm64.go` + `ntt_kernels_arm64.s` (`20` noyaux NTT & Garner `192` bits en ARMv8 de base `MUL`/`UMULH`/`ADDS`/`ADCS`/`SUBS`/`SBCS`/`CSEL`, zéro débordement de pile, registres `R18`/`R28` préservés). Mettre à jour les tags de `arith_purego.go` et `ntt_kernels_generic.go` vers `//go:build (!amd64 && !arm64) \|\| purego` afin de préserver `-tags purego` et `GOARCH=386`. | Étend `ADR-0014 D2`, `ADR-0017 D2` |
| **D3** | **Garde mécanique `0 zmm` + témoin négatif `PROTO-04` (`CPU/scripts/check.sh`)** | Ajouter l'étape `1b` dans `CPU/scripts/check.sh` : sur hôte `x86_64`, compiler `fibcalc`, désassembler via `objdump -d`, isoler exclusivement les symboles du module `<github.com/agbruneau/Fib/CPU/` (excluant les routines AVX-512 de la stdlib/runtime Go), vérifier `>= 20` symboles module extraits et **`0` occurrence `zmm[0-9]+`**, précédé d'un témoin négatif `PROTO-04` injectant `vaddpd %zmm1,%zmm0,%zmm0` dans le même filtre. | Renforce `INV-04` |
| **D4** | **Arbitrage `benchstat` ABBA (« mesurer ou retirer »)** | Appliquer le seuil de rétention (`>= 10 %` en micro-benchmark isolé ou `>= 5 %` sur grandes NTT, `p < 0,01`, `-count=8` en double ordre ABBA, et régression `<= 2 %` sur `100K`/`1M`/`10M`). **Verdict : `20/20` noyaux `amd64` BMI2/ADX conservés, `0` retiré** (`-35,09 %` à `-68,74 %` isolés, geomean `-56,75 %`, `p = 0,000` sur les `20` noyaux ; `-29,73 %` geomean sur `BenchmarkNTT`). Les têtes/queues Radix-3 et Radix-5 (`nttRadix3*Ref`, `nttRadix5*Ref`) restent volontairement en Go portable `math/bits`. | Applique `D-PGM-06` |

## Vérifications mesurées (`[MESURÉ]`, `2026-12-28`)

Station de mesure : Intel Core Ultra 9 275HX (24C/24T), 63,38 Gio DDR5, `windows/amd64` + `linux/amd64` (WSL2), `0 CU`.

### 1. Micro-benchmarks isolés `BenchmarkNTTKernel` (ABBA `baseline` vs `BMI2/ADX`, `-count=8`, `n=8`)

| Noyau (`4096` éléments L1D / `m=512` Radix-4) | `baseline` (méd.) | `BMI2/ADX` (méd.) | Delta (`benchstat`) | `p` (`n=8`) | Décision |
|---|---:|---:|---:|---:|---|
| `DIFRadix4/P1` | `1418,5 ns` | `589,6 ns` | **`-58,43 %`** | `0,000` | **Conservé** |
| `DITRadix4/P1` | `1453,0 ns` | `634,8 ns` | **`-56,31 %`** | `0,000` | **Conservé** |
| `DIFSmallStages/P1` | `6,123 µs` | `1,914 µs` | **`-68,74 %`** | `0,000` | **Conservé** |
| `DITSmallStages/P1` | `5,934 µs` | `1,919 µs` | **`-67,65 %`** | `0,000` | **Conservé** |
| `PointwiseSqr/P1` | `5,940 µs` | `2,649 µs` | **`-55,40 %`** | `0,000` | **Conservé** |
| `PointwiseMul/P1` | `6,129 µs` | `2,824 µs` | **`-53,92 %`** | `0,000` | **Conservé** |
| `DIFRadix4/P2` | `1904,5 ns` | `879,9 ns` | **`-53,80 %`** | `0,000` | **Conservé** |
| `DITRadix4/P2` | `2020,0 ns` | `923,9 ns` | **`-54,26 %`** | `0,000` | **Conservé** |
| `DIFSmallStages/P2` | `7,289 µs` | `2,355 µs` | **`-67,69 %`** | `0,000` | **Conservé** |
| `DITSmallStages/P2` | `7,156 µs` | `2,371 µs` | **`-66,86 %`** | `0,000` | **Conservé** |
| `PointwiseSqr/P2` | `9,133 µs` | `4,443 µs` | **`-51,36 %`** | `0,000` | **Conservé** |
| `PointwiseMul/P2` | `9,686 µs` | `4,850 µs` | **`-49,93 %`** | `0,000` | **Conservé** |
| `DIFRadix4/P3` (Montgomery) | `1172,0 ns` | `614,2 ns` | **`-47,59 %`** | `0,000` | **Conservé** |
| `DITRadix4/P3` (Montgomery) | `1184,5 ns` | `659,6 ns` | **`-44,32 %`** | `0,000` | **Conservé** |
| `DIFSmallStages/P3` | `5,555 µs` | `1,966 µs` | **`-64,62 %`** | `0,000` | **Conservé** |
| `DITSmallStages/P3` | `5,092 µs` | `1,978 µs` | **`-61,16 %`** | `0,000` | **Conservé** |
| `PointwiseSqr/P3` | `4,725 µs` | `3,067 µs` | **`-35,09 %`** | `0,000` | **Conservé** |
| `PointwiseMul/P3` | `4,903 µs` | `3,138 µs` | **`-35,99 %`** | `0,000` | **Conservé** |
| `GarnerStage1X2` | `14,559 µs` | `6,092 µs` | **`-58,16 %`** | `0,000` | **Conservé** |
| `GarnerCarryPass1Chunk` | `45,97 µs` | `16,66 µs` | **`-63,76 %`** | `0,000` | **Conservé** |
| **Geomean (`20/20` noyaux)** | **`4,715 µs`** | **`2,039 µs`** | **`-56,75 %` (`2,31×`)** | **`20/20 < 0,001`** | **`20/20` conservés** |

### 2. NTT bout en bout (`BenchmarkNTT`) et non-régression `100K`/`1M`/`10M` (`-count=8`, `n=8`)

- **`BenchmarkNTT` (`SqrNTTTo`, `MulNTTFinalTo_Direct`, `MulNTTFinalTo_Compact`, `4K`/`32K`/`128K` mots)** :
  - `4K_words` : Sqr **`-40,44 %`**, Direct **`-39,73 %`**, Compact **`-34,52 %`** (`p = 0,000`)
  - `32K_words` : Sqr **`-26,27 %`**, Direct **`-27,03 %`**, Compact **`-25,27 %`** (`p = 0,000`)
  - `128K_words` : Sqr **`-22,36 %`**, Direct **`-23,65 %`**, Compact **`-25,41 %`** (`p = 0,000`)
  - **Geomean `BenchmarkNTT` (`9/9`)** : `5,947 ms → 4,179 ms` (**`-29,73 %`**, `B/op` `-0,00 %`, `allocs/op` `+0,01 %`).
- **Non-régression `BenchmarkFibonacci` (`FastDoubling`/`MatrixExp`/`FFTBased` × `100K`/`1M`/`10M`, `n=8`)** :
  - Geomean `sec/op` : `1,777 ms → 1,749 ms` (**`-1,58 %`**), **`0/9` régression** (`~` sur les `9/9` sous-benchmarks, tous `p > 0,05`).

### 3. Parité, fuzzing, portabilité et invariants

- **Parité noyau par noyau et bout en bout** : `TestNTTKernelParityBaselineVsASM` (`ntt_kernels_asm_test.go`) valide les `20` noyaux contre `ntt_*Ref` et `math/big` (résidus limites `0`, `p-1`, `2^32`, `2^40`, `2^63`, retenues saturées Garner `192` bits, `SqrNTTTo` et `MulNTTFinalTo` Direct/Compact sur les radices `{1, 3, 5}`) sous `-race` en modes `baseline` et `ASM`.
- **Fuzzing** : `go test -run='^$' -fuzz='^FuzzNTTMulSqr$' -fuzztime=120s ./internal/bigfft/` — **`51 297` exécutions, `0` échec**.
- **Pure Go & cross-compilations** : `-tags purego -race ./internal/bigfft/ ./internal/fibonacci/` PASS ; `go build` + `go vet` PASS pour `linux/arm64` (plus `go test -c ./internal/bigfft` et audit `go tool objdump`), `windows/arm64`, `darwin/arm64`, `linux/386`. L'exécution native `-race` ARM64 est portée par le job CI `#11 cpu-arm64` (`ubuntu-24.04-arm`, `0 CU`). La campagne CLI locale opt-in `16/16` SHA-256 (`F(1B)`/`F(10B)`/`F(50B)`/`F(100B)` × `-tags purego`, `baseline`, `BMI2/ADX`, `fibtitan-cuda`, `0 CU`) demeure hors CI.
- **Invariants & portes qualité** : `0` modification de `CPU/go.mod` et `CPU/go.sum`, DAG **`24` paquets / `49` arêtes** inchangé (`internal/arch_test.go`), `0 unsafe`, `0 go:linkname`, `0 //nolint`, `0 zmm` sur les symboles module (`CPU/scripts/check.sh` étape `1b` + témoin `PROTO-04`), `golangci-lint` `0` constat, `govulncheck` `0` CVE, couverture module **`>= 90,0 %`** (`internal/bigfft` `94,3 %`), `CPU/scripts/check.ps1` et `CPU/scripts/check.sh` verts.

## Consequences

### Positive

- Accélération mesurée de **`2,31×`** (`-56,75 %` geomean) sur les `20` noyaux NTT/Garner isolés et **`-29,73 %`** geomean sur les multiplications/carrés NTT complets (`4K..128K` mots) sur tout hôte `amd64` BMI2+ADX, sans régression sur `100K..10M`.
- Parité assembleur complète sur `arm64` (`9` noyaux `arith_arm64.s` + `20` noyaux `ntt_kernels_arm64.s`) en ARMv8 standard sans extension optionnelle requise.
- Zéro nouvelle dépendance, zéro dérive de DAG (`24/49`), zéro `unsafe` et garde `0 zmm` automatisée dans la porte locale.

### Negative / Trade-offs

- **Surface assembleur Plan 9 étendue** : ajout de `3` fichiers `.s` (`ntt_kernels_amd64.s`, `arith_arm64.s`, `ntt_kernels_arm64.s`) à maintenir en parité stricte avec `ntt_kernels_ref.go` et `arith_purego.go`.
- **Validation exécution `arm64`** : la station Windows/WSL2 `x86_64` valide la compilation, `go vet`, `go test -c` et le désassemblage `objdump` `arm64` ; l'exécution dynamique `-race` repose sur le runner natif CI `#11 cpu-arm64` (`ubuntu-24.04-arm`).

### Risks and Mitigations

- **Divergence silencieuse ASM ↔ référence Go** : mitigée par `TestNTTKernelParityBaselineVsASM` (exécuté à chaque `check.sh`/`check.ps1` dans les deux modes `baseline` et `ASM`), `FuzzNTTMulSqr` (`120 s`), `-tags purego -race` et la CI native `cpu-arm64`.
- **Dégradation sur CPU `amd64` sans BMI2/ADX** : le dispatch `cpu.X86.HasBMI2 && cpu.X86.HasADX` bascule proprement vers `ntt_*Ref` sans `SIGILL`.
- **Baisse de fréquence AVX-512 (`zmm`)** : interdite par l'étape `1b` de `CPU/scripts/check.sh` (validée par témoin négatif `PROTO-04`).

## Alternatives Considered

- **Vectorisation AVX-512 (`VPMADD52LUQ`/`zmm`)** — rejeté (`INV-04`, `D-PGM-06`) : provoque du throttling thermique sur stations mobiles/hybrides (`Intel Core Ultra 9 275HX` sans AVX-512) et brise la portabilité `x86-64-v3`.
- **Noyaux ASM Radix-3 et Radix-5** — écarté (`D-PGM-06`) : les étapes Radix-3/5 ne s'exécutent qu'une seule fois en tête/queue des lignes `5-smooth` tandis que les étages Radix-4, `SmallStages`, `Pointwise` et Garner concentrent la quasi-totalité du temps ALU.
- **Liaison `//go:linkname` vers `math/big` sur `arm64`** — rejeté (`INV-05`) : interdit par les invariants de sûreté et cassant entre versions Go ; `arith_arm64.s` autonome est auto-contenu et testable sous `-tags purego`.

## References

- Guide de performance : [`docs/PERFORMANCE.md`](../PERFORMANCE.md)
- Architecture détaillée : [`docs/ARCH.md`](../ARCH.md) et [`docs/architecture/README.md`](../architecture/README.md)
- Implémentation `amd64` : `internal/bigfft/ntt_dispatch_amd64.go`, `internal/bigfft/ntt_kernels_amd64.s`
- Implémentation `arm64` : `internal/bigfft/arith_arm64.go`, `internal/bigfft/arith_arm64.s`, `internal/bigfft/ntt_dispatch_arm64.go`, `internal/bigfft/ntt_kernels_arm64.s`
- Tests & benchmarks : `internal/bigfft/ntt_kernels_asm_test.go`, `scripts/check.sh` (étape `1b`)
- Related ADR(s) : [ADR-0014](0014-suivi-2026-10-decisions.md), [ADR-0016](0016-audit-2026-12-08-scale-10b-decisions.md), [ADR-0017](0017-hybrid-fermat-ntt-scale-100b.md)
