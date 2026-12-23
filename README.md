# Fib

Monorepo réunissant deux moteurs complémentaires de calcul exact des nombres de Fibonacci $F(N)$ :

- **[`CPU/`](CPU/)** (**FibCalc** / `fibcalc`, module `github.com/agbruneau/Fib/CPU`) : calculateur CPU et laboratoire algorithmique multi-algorithmes en Go (Fast Doubling, exponentiation matricielle, FFT seule, `gmp` opt-in), avec calibration matérielle, profiling PGO, comparaison concurrente et tableau de bord TUI interactif.
- **[`GPU/`](GPU/)** (**FibTitan** / `fibtitan`, module `github.com/agbruneau/Fib/GPU`) : moteur autonome orienté très grande échelle jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`), orchestré en Go stdlib sans dépendance tierce avec workers natifs C++20 et CUDA C++20, exécution Out-of-Core (`io_uring` + `Toom-2..6`), empreinte disque résiduelle nulle par défaut (`0 CU` en local) et vérification cryptographique (`TitanCert`).

## Comparatif `CPU/` vs `GPU/`

| Dimension | `CPU/` — FibCalc (`fibcalc`) | `GPU/` — FibTitan (`fibtitan`) |
| --- | --- | --- |
| **Module Go & toolchain** | `github.com/agbruneau/Fib/CPU` · Go `>= 1.26.1` | `github.com/agbruneau/Fib/GPU` · Go `>= 1.26.1` |
| **Rôle** | Calculateur CPU haute performance, comparaison multi-algorithmes, calibration et TUI | Calcul exact à très grande échelle (in-process, natif CPU/CUDA et Out-of-Core) avec preuve cryptographique |
| **Échelle cible** | En mémoire vive (hybride Fermat FFT $\le 192\text{M}$ mots 64 bits / NTT 3 premiers $> 192\text{M}$ mots; mode Compact si `0 < -memory-limit < 48 GiB`) | $F(0)$ jusqu'à `2_500_000_000_000_000_000` ($2{,}5 \times 10^{18}$, `MaxBitlen = 2^61`) avec débordement NVMe Out-of-Core |
| **Langages et backends** | Go (`0` `unsafe` et `0` `//nolint` en production), 9 noyaux assembleur x86-64 ([`arith_amd64.s`](CPU/internal/bigfft/arith_amd64.s)) + repli Go pur (`-tags purego`), backend CGO `gmp` opt-in | Orchestrateur Go (`unsafe` confiné à `probe_windows.go`), worker CPU C++20 (`x86-64-v3`, `0` AVX-512 `zmm`), worker CUDA C++20 (`nvcc`, `--cudart static`, `sm_80..sm_120`, `0` spill PTX) |
| **Dépendances tierces** | `golang.org/x/sync`, `golang.org/x/sys`, Bubble Tea / Bubbles / Lipgloss, `gopsutil/v4`, `gopter` (tests), `ncw/gmp` (tag `gmp`) | **Zéro** dépendance tierce Go (`0` `go.sum`) et **zéro** bibliothèque C/C++ externe (`0` `libgmp`, `libzstd`, `liburing`, `libcufft`) |
| **Algorithmes et régimes** | `fast` (Takahashi adaptatif `math/big` $\to$ `bigfft`), `matrix` (symétrie + Strassen-Winograd), `fft` (`bigfft` forcé), `gmp`, listes/plages (`ComputeRange`, `ComputeIndices`) | `R0` (`0..93` `uint64`), `R1` (`94..50M` Go `math/big` Takahashi + Lucas + Milestone DAG), `R2` (feuille unique NTT `3×64` `15-smooth` CPU/CUDA), `R3` (Out-of-Core `Toom-2..6`, `SB2x2`/`SB3x3`, `io_uring`) |
| **Vérification et oracle** | Oracle indépendant [`generate-golden`](CPU/cmd/generate-golden/main.go) (26 vecteurs `0..200 000`), 6 empreintes canoniques `FIBC` v1 (`0..94`), attestation cryptographique `TitanCert v1/v1.1` (`16..32` premiers 63 bits, `ExactBitlen` 128 bits, Binet 832 bits, `M1`/`M2`, `BoundarySHA256`, Merkle RFC 6962, Ed25519 opt-in, `CompareCerts`), `-algo all`, 7 cibles `Fuzz*`, tests e2e | Protocole Commit-Then-Challenge (`16..32` premiers 63 bits CSPRNG), `ExactBitlen` 128 bits, Binet 832 bits, témoins `M1`/`M2`, `BoundarySHA256`, Merkle RFC 6962, `TitanCert` ($\le 4\text{ KiB}$, Ed25519 opt-in), 6 vecteurs dorés `.fibc`, 2 cibles `Fuzz*` |
| **Couverture & invariants** | `93,8 %` Win / `93,8 %` WSL2 (plancher `>= 90 %`; `internal/fibc` `95,6 %`, `internal/oracle` `95,6–95,7 %`; 24 paquets / 49 arêtes; `0` lien Markdown brisé) | Go `94,9 %` Win / `95,1 %` WSL2 (`> 90,0 %` global, `fibc` `95,5 %`, `oracle` `97,0–97,2 %`; 10 paquets / 11 arêtes / 4 feuilles; `0` lien Markdown brisé); C++20 `93,82 %` (`45` tests ASan/UBSan + TSan); CUDA host `91,48 %` (`compute-sanitizer` `0` erreur) |
| **Interface (UI / CLI)** | CLI complet à flags (incluant `-cert-out`, `-verify`, `-compare-cert`) + 25 variables `FIBCALC_*`, complétion (`bash`/`zsh`/`fish`/`powershell`), mode `-q`/`-machine`, TUI Bubble Tea (`-tui`) | CLI à 7 sous-commandes (`calc`, `list`, `verify`, `plan`, `doctor`, `version`, `help`), parseur manuel sans `flag`, suffixes `k`/`m`/`b`/`g`/`t`, `--json`, `-q` |
| **Plateformes** | Linux, Windows, macOS (`amd64`, `arm64`, cross-build `386`/`arm`/`purego`), Docker distroless | Orchestrateur Go Linux/WSL2 et Windows (`R0`/`R1`); workers natifs `fibtitan-cpu` et `fibtitan-cuda` sous Linux/WSL2 |
| **Licence** | Apache-2.0 ([`CPU/LICENSE`](CPU/LICENSE)) + attributions BSD-3-Clause ([`CPU/NOTICE`](CPU/NOTICE)) | Apache-2.0 ([`GPU/LICENSE`](GPU/LICENSE)) |

## Socle technique partagé

Les deux moteurs partagent un contrat numérique, binaire et architectural cohérent, validé de bout en bout par la suite d'interopérabilité croisée ([`scripts/test-interop.ps1`](scripts/test-interop.ps1) / [`scripts/test-interop.sh`](scripts/test-interop.sh)) :

- **Format binaire `FIBC` v1** ([`CPU/internal/fibc/format.go`](CPU/internal/fibc/format.go), [`GPU/internal/fibc/fibc.go`](GPU/internal/fibc/fibc.go)) : trame little-endian de `24 + 8*L` octets composée d'un en-tête de 24 octets (`magic = "FIBC"`, `u32 version = 1`, `u64 n`, `u64 bitlen`) suivi des `L` limbes `uint64` little-endian, avec borne `MaxBitlen = 2^61`, invariant `bitlen == 0 ⇔ n == 0`, écriture en streaming tamponné `O(1)` RAM dans les deux sous-projets, flux multi-trames (`fibcalc -list -format bin` $\leftrightarrow$ `fibtitan verify`) et parité binaire SHA-256 bit à bit entre `fibcalc` et `fibtitan`.
- **Zéro conversion en base 10 sur les résultats** : aucun chemin de calcul ne convertit $F(N)$ en chaîne décimale; la règle est verrouillée par les suites d'invariants des deux sous-projets.
- **Notation scientifique exacte en $O(1)$** ([`CPU/internal/bigfft/scientific.go`](CPU/internal/bigfft/scientific.go), [`GPU/internal/fibc/sci61.go`](GPU/internal/fibc/sci61.go), [`GPU/engines/common/sha256_sci61.hpp`](GPU/engines/common/sha256_sci61.hpp)) : précision configurable de `1` à `34` chiffres significatifs (défaut `7`), arrondi IEEE 754 *half-to-even* et zéro `float64` (arithmétique d'intervalles sur table précalculée $10^{-2^j}$ couvrant jusqu'à `bitlen <= 2^61`, avec rejet *fail-closed* en cas de chevauchement réel de point milieu sous limbes tronqués et résolution exacte du point milieu dans `sci61`).
- **Fast Doubling de Takahashi à 2 carrés + pas final à 1 produit** : chaque bit intérieur n'exécute que 2 carrés, et le dernier bit se réduit à un seul produit (`executeTakahashiFinalStep` dans `CPU/`, identité de Lucas $L(k) = 2F(k+1) - F(k)$ dans `GPU/`).
- **Triade NTT `3×64` bits et CRT Garner 192 bits** ([`CPU/internal/bigfft/ntt_primes.go`](CPU/internal/bigfft/ntt_primes.go), [`GPU/engines/common/primes_3p64.hpp`](GPU/engines/common/primes_3p64.hpp)) :
  - `P1 = 2^64 - 2^32 + 1` (`0xffffffff00000001`, Goldilocks),
  - `P2 = 2^64 - 2^40 + 1` (`0xffffff0000000001`),
  - `P3 = 2^64 - 241·2^32 + 1` (`0xffffff0f00000001`),
  - suivie d'une reconstruction CRT de Garner 192 bits en 2 passes parallèles (longueurs `5-smooth` dans `CPU/`, longueurs `15-smooth` jusqu'à $15 \cdot 2^{32}$ avec têtes Winograd-3/5 dans `GPU/`).
- **Attestation cryptographique unifiée (`TitanCert v1/v1.1`)** ([`CPU/internal/fibc/boundary.go`](CPU/internal/fibc/boundary.go), [`CPU/internal/fibc/merkle.go`](CPU/internal/fibc/merkle.go), [`CPU/internal/oracle/oracle.go`](CPU/internal/oracle/oracle.go), [`CPU/internal/oracle/ed25519.go`](CPU/internal/oracle/ed25519.go), [`CPU/internal/oracle/compare.go`](CPU/internal/oracle/compare.go), [`GPU/internal/fibc/merkle.go`](GPU/internal/fibc/merkle.go), [`GPU/internal/oracle/oracle.go`](GPU/internal/oracle/oracle.go), [`GPU/internal/oracle/ed25519.go`](GPU/internal/oracle/ed25519.go)) : protocole identique octet par octet entre `CPU/` et `GPU/` sans aucune dépendance tierce — `BoundarySHA256` (`FIBTITAN-BOUNDARY-V1`), arbre de Merkle RFC 6962 en streaming (`FIBTITAN-MERKLE-LEAF-V1` / `FIBTITAN-MERKLE-NODE-V1`, blocs puissance de 2 de `1 MiB` à `64 MiB`, défaut `16 MiB`), `ExactBitlen` 128 bits, Binet 832 bits, témoins `M1 = 2^63 - 25` / `M2 = 2^62 - 57` + identité de Cassini, `16..32` premiers de 63 bits CSPRNG, signature Ed25519 opt-in (`FIBTITAN-SIG-V1`), statuts honnêtes `VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF` et comparaison croisée de certificats (`CompareCerts` / `-compare-cert`).
- **Clean Architecture en DAG et invariants de dépôt** : graphe d'imports verrouillé par bijection exhaustive ([`CPU/internal/arch_test.go`](CPU/internal/arch_test.go) : 24 paquets Go / 49 arêtes; [`GPU/internal/arch_test.go`](GPU/internal/arch_test.go) : 10 paquets Go / 11 arêtes / 4 feuilles pures), isolation mutuelle `CPU` $\leftrightarrow$ `GPU`, zéro lien Markdown brisé (`MarkdownLinksValid`) et gardes d'hygiène automatisées ([`CPU/internal/invariants_test.go`](CPU/internal/invariants_test.go), [`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go)).

## Comparaison cryptographique vérifiée — `F(10 000 000 000)` (`10B`)

Validation croisée exécutée en conditions réelles sous WSL2 (Intel Core Ultra 9 275HX + NVIDIA RTX 5080) entre `CPU/fibcalc` (`-algo fast`, `-pgo=auto`) et `GPU/fibtitan` (`--engine cuda`) avec attestations `TitanCert v1.1` et racine Merkle RFC 6962 (`16 MiB`) :

| Champ vérifié | `CPU/` — `fibcalc` (`-algo fast`) | `GPU/` — `fibtitan` (`--engine cuda`, RTX 5080) | Parité |
| --- | --- | --- | --- |
| `n` | `10000000000` | `10000000000` | Exacte |
| `bitlen` / `limbs` | `6942419136` / `108475299` (`868 MiB`) | `6942419136` / `108475299` | Exacte |
| `M1` (`2^63 - 25`) | `6913710879381407361` (`step_mod_ok=true`, `parent_cassini_ok=true`) | `6913710879381407361` (`step_mod_ok=true`, `parent_cassini_ok=true`) | Exacte |
| `M2` (`2^62 - 57`) | `2906778216089848510` | `2906778216089848510` | Exacte |
| `fibc_sha256` | `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217` | `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217` | Exacte (`64/64`) |
| `boundary_sha256` | `2f7d7597eae91a99b3a04ca1ea6a7dce018025ff6a384722815acf818397ed9d` | `2f7d7597eae91a99b3a04ca1ea6a7dce018025ff6a384722815acf818397ed9d` | Exacte (`64/64`) |
| `merkle_chunk_bytes` | `16777216` (`16 MiB`) | `16777216` (`16 MiB`) | Exacte |
| `merkle_root_sha256` | `fa794b84144488d5fb07b5a3443aa8677c52f54eb70bc10ad5d8d61ef40dd52d` | `fa794b84144488d5fb07b5a3443aa8677c52f54eb70bc10ad5d8d61ef40dd52d` | Exacte (`64/64`) |
| `sci` (`P = 7`) | `1.413521e+2089876402` | `1.413521e+2089876402` | Exacte |
| `sci` (`P = 15`) | `1.41352122961470e+2089876402` | `1.41352122961470e+2089876402` | Exacte |
| `sci` (`P = 34`) | `1.413521229614702456409615186418409e+2089876402` | `1.413521229614702456409615186418409e+2089876402` | Exacte |
| **Temps mur (calcul + cert)** | **`9,019 s`** (`7,813 s` calcul) | **`2,045 s`** (`1,845 s` calcul+cert, **`4,41×`**) | — |

Vérifications croisées bidirectionnelles (toutes code de sortie `0`) :

- `fibtitan verify cpu_10b.fibc --merkle-chunk 16M --merkle-root fa794b84...dd52d -p 34 --json` → **`VERIFIED_END_TO_END`** (`4 742 ms`)
- `fibcalc -verify cpu_10b.fibc -merkle-chunk 16M -merkle-root fa794b84...dd52d -precision 34` → **`VERIFIED_END_TO_END`** (`5 452 ms`)
- `fibtitan verify cpu_10b.cert.json --json` → **`CERT_CONSISTENT_NOT_E2E_PROOF`** (`7 ms`)
- `fibcalc -verify gpu_10b.cert.json` → **`CERT_CONSISTENT_NOT_E2E_PROOF`** (`0 ms`)
- `fibcalc -verify cpu_10b.cert.json -compare-cert gpu_10b.cert.json` → **`CERT_COMPARE: MATCH`** (`0` écart)

## Structure du dépôt

```text
Fib/
├── .github/workflows/ci.yml          # CI GitHub Actions unifiée (8 jobs : CPU, GPU, interop)
├── .gitattributes                    # Normalisation LF et règles binaires monorepo
├── .gitignore                        # Exclusions monorepo (go.work, secrets, builds, coverage)
├── LICENSE                           # Licence Apache-2.0 (racine)
├── NOTICE                            # Attributions Apache-2.0 + BSD-3-Clause (CPU/internal/bigfft/)
├── Makefile                          # Orchestration POSIX/WSL (check, check-cpu, check-gpu, test-interop, build, clean)
├── README.md                         # Guide du monorepo
├── scripts/
│   ├── check.ps1                     # Porte qualité racine Windows (PS 5.1 / pwsh)
│   ├── check.sh                      # Porte qualité racine Linux / WSL / macOS
│   ├── test-interop.ps1              # Suite d'interopérabilité croisée FIBC v1 + sci (Windows)
│   └── test-interop.sh               # Suite d'interopérabilité croisée FIBC v1 + sci (POSIX/WSL)
├── CPU/                              # FibCalc (module github.com/agbruneau/Fib/CPU, go 1.26.1)
│   ├── cmd/
│   │   ├── fibcalc/                  # CLI/TUI principal + profil PGO default.pgo
│   │   └── generate-golden/          # Générateur d'oracle indépendant (math/big itératif)
│   ├── internal/
│   │   ├── app/                      # Cycle de vie, injection de version, exécution
│   │   ├── bigfft/                   # Hybride Fermat FFT + NTT 3×64, arith_amd64.s (9 noyaux), sci O(1)
│   │   ├── calibration/              # Calibration matérielle JSON v5
│   │   ├── cli/                      # Rendu CLI et complétions shell
│   │   ├── config/                   # Parsing CLI, FIBCALC_* et validation
│   │   ├── fibc/                     # Codec binaire FIBC v1, BoundarySHA256, Merkle RFC 6962, sci61
│   │   ├── fibonacci/                # fast, matrix, fft, gmp, list/range, fibmath, memory
│   │   ├── oracle/                   # ExactBitlen 128b, Binet 832b, TitanCert v1/v1.1, Ed25519, CompareCerts
│   │   ├── orchestration/            # Exécution concurrente et comparaison multi-algos
│   │   └── tui/                      # Tableau de bord interactif Bubble Tea
│   ├── scripts/                      # check.ps1, check.sh, tools.env
│   ├── test/e2e/                     # Tests end-to-end
│   ├── docs/                         # Architecture, algorithmes, ADR 0001–0017, audits
│   ├── Dockerfile                    # Image multi-étages distroless
│   └── Makefile                      # Cibles POSIX/WSL (build, PGO, tests, lint, bench)
└── GPU/                              # FibTitan (module github.com/agbruneau/Fib/GPU, go 1.26.1)
    ├── cmd/fibtitan/                 # Point d'entrée CLI Go (0 dépendance tierce)
    ├── internal/
    │   ├── cli/                      # Parseur manuel, 7 sous-commandes (run, verify, artifacts, checkpoint)
    │   ├── dag/                      # Planificateur Milestone DAG pour list
    │   ├── fastpath/                 # Régimes in-process R0 (uint64) et R1 (Takahashi+Lucas)
    │   ├── fibc/                     # Codec FIBC v1, sci61, arbre de Merkle RFC 6962
    │   ├── oracle/                   # ExactBitlen 128b, Binet 832b, TitanCert, Ed25519
    │   ├── protocol/                 # IPC JSONL v4 Commit-Then-Challenge (liste blanche SEC-EXEC-01)
    │   └── sysinfo/                  # Sonde paresseuse RAM/disque/GPU, planification & Toom
    ├── engines/
    │   ├── common/                   # 12 en-têtes C++20 (fast_mod63, dag_eval, jsonl_v4, NTT 15-smooth, Garner, Toom OOC, io_uring, sci61)
    │   ├── cpu/                      # Worker natif fibtitan-cpu (C++20 x86-64-v3) + 45 tests
    │   └── cuda/                     # Worker natif fibtitan-cuda (CUDA C++20, 12 kernels 0 spill)
    ├── contracts/                    # Tests de contrat E2E (M0–M2) + 6 vecteurs dorés .fibc
    ├── scripts/                      # check.ps1, check.sh, tools.env
    ├── docs/adr/                     # ADR-0001 architecture FibTitan
    └── Makefile                      # Orchestration build/test Go, CPU et CUDA
```

Accès rapide : [`.github/workflows/ci.yml`](.github/workflows/ci.yml) · [`Makefile`](Makefile) · [`scripts/`](scripts/) · [`CPU/`](CPU/) · [`GPU/`](GPU/).

## Orchestration racine et CI

### Portes qualité et interopérabilité à la racine

```bash
# Linux / WSL / macOS (depuis la racine Fib/)
make check                          # Porte complète : sync tools.env + liens Markdown + CPU/ + GPU/ + interop
make check-cpu                      # Porte CPU/ uniquement
make check-gpu                      # Porte GPU/ uniquement
make test-interop                   # Interopérabilité croisée FIBC v1, sci (P=1,7,15,34), TitanCert, Merkle RFC 6962 & CompareCerts
make build                          # Compile CPU/build/fibcalc et GPU/build/fibtitan
make clean                          # Purge les artefacts build/coverage à la racine, dans CPU/ et GPU/
bash scripts/check.sh --root-only   # Vérifie uniquement la sync tools.env et les liens Markdown racine
```

```powershell
# Windows PowerShell 5.1 / 7+ (depuis la racine Fib\)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1             # Porte complète (racine + CPU/ + GPU/ + interop)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1 -RootOnly   # Sync tools.env + liens Markdown racine uniquement
powershell -ExecutionPolicy Bypass -File scripts\test-interop.ps1      # Interopérabilité croisée FIBC v1, sci, TitanCert & Merkle (binaires temporaires nettoyés)
```

### CI GitHub Actions unifiée ([`.github/workflows/ci.yml`](.github/workflows/ci.yml))

Le workflow racine exécute 8 jobs sur `push` / `pull_request` vers `main` (plus `schedule` hebdomadaire et `workflow_dispatch`) :

| Job | Plateforme | Périmètre |
| --- | --- | --- |
| `cpu-gate` | `ubuntu-latest`, `windows-latest` | `gofmt`, `go mod tidy -diff`, `CPU/scripts/check.{sh,ps1}` (`-race`, lint, `>= 90 %`, `govulncheck`) |
| `cpu-gmp` | `ubuntu-latest` | `libgmp-dev`, `-tags gmp -race`, validation 4 algos `-algo all`, benchmark GMP |
| `cpu-cross-build` | `ubuntu-latest` | Cross-compile `386` (+ `vet` tests), `arm`, `arm64`, `windows`/`darwin`, `-tags purego -race` |
| `cpu-docker` | `ubuntu-latest` | Build multi-étages `./CPU/Dockerfile`, vérification des symboles de version et smoke test |
| `cpu-fuzz` | `ubuntu-latest` (hebdo / manuel) | Mutation fuzzing 120 s sur les 7 cibles `Fuzz*` de `CPU/` |
| `gpu-go-gate` | `ubuntu-latest`, `windows-latest` | `gofmt`, `0` dépendance / `0` `go.sum`, `vet` linux+windows, `-race`, invariants, 6 vecteurs `.fibc`, lint, couverture (`> 90 %` global, `>= 95 %` `fibc`/`oracle`), `govulncheck` |
| `gpu-native-gate` | `ubuntu-latest` | Compilation `fibtitan-cpu`, `GPU/scripts/check.sh` (Go + C++20 ASan/UBSan/TSan/gcov + CUDA host tests/gcov) |
| `interop-fibc` | `ubuntu-latest`, `windows-latest` | `scripts/check.sh --root-only` + `scripts/test-interop.{sh,ps1}` (`fibcalc` $\leftrightarrow$ `fibtitan`) |

## `CPU/` — FibCalc (`fibcalc`)

### Prérequis

- **Go `>= 1.26.1`** ([`CPU/go.mod`](CPU/go.mod)).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` (obligatoire par défaut dans [`CPU/scripts/check.ps1`](CPU/scripts/check.ps1) sauf `-AllowNoRace`, ainsi que dans [`CPU/scripts/check.sh`](CPU/scripts/check.sh)).
- **Optionnel** : `libgmp-dev` pour le build tag `-tags gmp`, GNU `make` sous Linux/WSL/macOS, Docker ([`CPU/Dockerfile`](CPU/Dockerfile)) ou Dev Container ([`CPU/.devcontainer/devcontainer.json`](CPU/.devcontainer/devcontainer.json)).
- Outils dev épinglés ([`CPU/scripts/tools.env`](CPU/scripts/tools.env)) : `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `gosec@v2.30.0`, `benchstat` (exécutés via `go run <pkg>@<version>`).

### Compilation et démarrage rapide

> **Défauts CLI importants** ([`CPU/internal/config/config.go`](CPU/internal/config/config.go)) : `-algo` vaut **`all`** par défaut (et non `fast`), `-n` vaut `100000000`, `-format` vaut `none`, `-precision` vaut `7` et `-timeout` vaut `5m`. Passez `-algo fast` pour n'exécuter que Fast Doubling.

**Linux / WSL :**

```bash
cd CPU
make build                                            # Compile build/fibcalc avec default.pgo si présent
./build/fibcalc -n 1000000 -algo fast -format sci     # Notation scientifique O(1)
./build/fibcalc -n 1000000 -algo all -d               # Comparaison concurrente fast/matrix/fft + détails
./build/fibcalc -n 1000000 -algo fast -format bin -o f1m.fibc
```

**Windows PowerShell :**

```powershell
cd CPU
go build -pgo=auto -o build\fibcalc.exe ./cmd/fibcalc
.\build\fibcalc.exe -n 1000000 -algo fast -format sci -precision 12
.\build\fibcalc.exe -n 1000000 -algo fast -tui
```

Options de compilation spécialisées : `go build -tags gmp -o build/fibcalc ./cmd/fibcalc` (backend GMP via CGO) et `go build -tags purego -o build/fibcalc ./cmd/fibcalc` (sans assembleur `amd64`).

### Essentiel CLI et environnement

- **Sélection et calcul** : `-n <uint>` (décimal strict, aucun argument positionnel), `-algo <all|fast|matrix|fft|gmp>`, `-list <N|A..B|n1,n2,...>`, `-range <A..B>`.
- **Sorties et interface** : `-format <none|bin|sci>`, `-precision <1..34>`, `-c`/`-calculate`, `-v`/`-verbose`, `-d`/`-details`, `-o`/`-output <path>`, `-q`/`-quiet`, `-machine`, `-tui`, `-tui-theme <dark|high-contrast>`, `-completion <bash|zsh|fish|powershell>`, `-version`/`-V`.
- **Attestation et vérification cryptographique (`TitanCert v1/v1.1`)** : `-cert-out <path>`, `-merkle-chunk <0|1M..64M>` (défaut `16M` avec `-cert-out`), `-challenge-primes <16..32>` (défaut `16`), `-sign-key <path>`, `-verify <path>` (`.fibc` ou `.cert.json`), `-merkle-root <64-hex>`, `-verify-pubkey <path>`, `-require-ed25519`, `-compare-cert <path>` (code de sortie `3` en cas de divergence; surcoût nul hors usage).
- **Mémoire, calibration et profilage** : `-memory-limit <N[K|M|G|T]>` (bascule automatiquement le NTT en mode Compact sous `48 GiB`), `-gc-control <auto|aggressive|disabled>`, `-timeout <dur>`, `-threshold`, `-fft-threshold`, `-strassen-threshold`, `-calibrate`, `-auto-calibrate`, `-calibration-profile`, `-profile-max-age` (`168h`), `-cpuprofile`, `-memprofile`, `-log-level`.
- **Configuration par environnement** : 25 variables `FIBCALC_*` documentées dans [`CPU/.env.example`](CPU/.env.example) (priorité : CLI > `FIBCALC_*` > profil calibré > heuristiques > défauts) et prise en charge de `NO_COLOR`.
- **Codes de sortie** : `0` succès, `1` erreur générique, `2` timeout, `3` divergence entre algorithmes, `4` erreur de configuration / budget mémoire / espace disque, `130` annulation (`SIGINT`/`SIGTERM`).

### Portes qualité et `Makefile` (`CPU/`)

```powershell
# Windows PowerShell (depuis CPU\)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1
```

```bash
# Linux / WSL / macOS (depuis CPU/)
bash scripts/check.sh                                 # build, vet, test -race -shuffle=on, -tags gmp si gmp.h, golangci-lint, couverture >= 90 %, govulncheck
make check                                            # Cible Makefile correspondante
make fuzz-smoke                                       # Fuzzing rapide sur les 7 cibles Fuzz*
make bench-versioned                                  # Benchmarks versionnés (comparaison via benchstat contre docs/audits/bench-baseline.txt)
```

Autres cibles clés de [`CPU/Makefile`](CPU/Makefile) : `build`, `build-pgo`, `build-all`, `build-pgo-all`, `pgo-profile`, `test`, `coverage-check`, `benchmark`, `bench-baseline`, `lint`, `security`, `vulncheck`.

## `GPU/` — FibTitan (`fibtitan`)

### Prérequis

- **Go `>= 1.26.1`** ([`GPU/go.mod`](GPU/go.mod), zéro dépendance tierce, aucun `go.sum`).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` dans les portes qualité (`FIBTITAN_ALLOW_NO_RACE=1` possible hors porte pour diagnostics).
- **Worker CPU natif (`fibtitan-cpu`, Linux/WSL2)** : `g++` C++20 (`-O3 -march=x86-64-v3`), `objdump`, `ldd`, `gcov` et `setarch` (pour `test-tsan`).
- **Worker GPU CUDA (`fibtitan-cuda`, Linux/WSL2)** : CUDA Toolkit (`nvcc`), `g++` C++20, GPU NVIDIA compatible `sm_80..sm_120`, `python3` (contrôle `check-ptxas-spill` à `0` spill registre) et `compute-sanitizer` pour la validation device.
- Outils Go épinglés dans [`GPU/scripts/tools.env`](GPU/scripts/tools.env) : `golangci-lint@v2.15.0` et `govulncheck@v1.7.0` (synchronisés avec `CPU/scripts/tools.env`).

### Compilation et démarrage rapide

**Linux / WSL2 :**

```bash
cd GPU
make build                                            # Orchestrateur Go -> build/fibtitan
make build-cpu                                        # Worker C++20 -> build/fibtitan-cpu
make build-cuda                                       # Worker CUDA C++20 -> build/fibtitan-cuda (si nvcc présent)

./build/fibtitan doctor                               # Diagnostic matériel, FS, profil disque A/B et GPU
./build/fibtitan plan 100B                            # Planification régime/Toom/disque sans calcul
./build/fibtitan calc 1M --json                       # Calcul exact (--engine auto, --format sci, -p 7)
./build/fibtitan calc 10000 -o f10k.fibc --cert-out f10k.cert.json
./build/fibtitan verify f10k.fibc                     # Retourne VERIFIED_END_TO_END
```

**Windows PowerShell (orchestrateur natif `R0`/`R1`) :**

```powershell
cd GPU
go build -trimpath -o build\fibtitan.exe ./cmd/fibtitan
.\build\fibtitan.exe doctor
.\build\fibtitan.exe calc 1M --engine inproc --json
.\build\fibtitan.exe list 10,93,94,1000
```

### Essentiel CLI et vérification

- **7 sous-commandes** ([`GPU/internal/cli/parse.go`](GPU/internal/cli/parse.go)) : `calc <N>`, `list <N1,N2,...>`, `verify <path>`, `plan <N>`, `doctor`, `version` (`-v`/`--version`), `help` (`-h`/`--help`).
- **Indices** : décimal strict avec séparateurs `_` optionnels et suffixes `k`/`K`, `m`/`M`, `b`/`B`/`g`/`G` ($10^9$), `t`/`T` ($10^{12}$), jusqu'à `2_500_000_000_000_000_000`.
- **Défauts et drapeaux clés** : `--engine <auto|inproc|cpu|cuda>` (défaut `auto`; `inproc` pour `R0`/`R1` jusqu'à `50M`), `--format <sci|bin|none>` (défaut `sci`), `-p`/`--precision <1..34>` (défaut `7`), `--challenge-primes <16..32>` (défaut `16`), `--timeout <dur>` (défaut `120m` sur `calc`/`list`), `-o`/`--output <path>`, `--cert-out <path>`, `--merkle-chunk <0|1M..64M>`, `--merkle-root <64-hex>`, `--verify-merkle-chunk <idx>`, `--sign-key`/`--verify-pubkey`/`--require-ed25519`, `--spill-dir`, `--compact <auto|off|sb2|sb3>`, `--punch-hole`/`--no-punch-hole`, `--checkpoint-dir`, `--checkpoint-policy <auto|half|quarter|all|off>`, `--keep-checkpoints`, `--resume`, `--worker-dir`, `-t`/`--threads`, `--json`, `-q`/`--quiet`.
- **Sémantique honnête de `verify`** ([`GPU/internal/cli/verify.go`](GPU/internal/cli/verify.go)) : distingue explicitement `VERIFIED_END_TO_END` (validation complète d'une trame `.fibc` ou d'un flux multi-trames) de `CERT_CONSISTENT_NOT_E2E_PROOF` (cohérence d'un certificat `.cert.json` seul).
- **Codes de sortie** : `0` succès, `2` erreur d'usage/arguments, `3` échec de vérification cryptographique/format/protocole, `4` erreur runtime/ressources/I/O, `5` timeout ou signal OS.

### Portes qualité et `Makefile` (`GPU/`)

```bash
# Linux / WSL2 (depuis GPU/)
bash scripts/check.sh                                 # Go (0 dép., vet linux+windows, -race, arch+invariants, 6 vecteurs, lint, >90 % global & >=95 % fibc/oracle) + C++ (45 tests ASan/TSan & >90 % gcov) + CUDA host/spill/device + govulncheck
make check                                            # Équivalent Makefile
make -C engines/cpu test-tsan                         # Validation TSan du worker CPU
make -C engines/cuda check-ptxas-spill test-host test-device test-sanitizer
```

```powershell
# Windows PowerShell 5.1 / 7+ (depuis GPU\)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1
```

Autres cibles : [`GPU/Makefile`](GPU/Makefile) (`build`, `build-go`, `build-win`, `build-cpu`, `build-cuda`, `test`, `lint`, `vulncheck`, `clean`), [`GPU/engines/cpu/Makefile`](GPU/engines/cpu/Makefile) et [`GPU/engines/cuda/Makefile`](GPU/engines/cuda/Makefile).

## Index de la documentation

### `CPU/` (FibCalc)

- **Guides généraux** : [`CPU/README.md`](CPU/README.md) · [`CPU/CONTRIBUTING.md`](CPU/CONTRIBUTING.md) · [`CPU/CHANGELOG.md`](CPU/CHANGELOG.md) · [`CPU/Audit.md`](CPU/Audit.md)
- **Référence technique** : [`ARCH.md`](CPU/docs/ARCH.md) · [`BUILD.md`](CPU/docs/BUILD.md) · [`CALIBRATION.md`](CPU/docs/CALIBRATION.md) · [`PERFORMANCE.md`](CPU/docs/PERFORMANCE.md) · [`PORTABILITY.md`](CPU/docs/PORTABILITY.md) · [`REFERENCES.md`](CPU/docs/REFERENCES.md) · [`TESTING.md`](CPU/docs/TESTING.md) · [`TUI_GUIDE.md`](CPU/docs/TUI_GUIDE.md)
- **Algorithmes et architecture** : [`COMPARISON.md`](CPU/docs/algorithms/COMPARISON.md) · [`FAST_DOUBLING.md`](CPU/docs/algorithms/FAST_DOUBLING.md) · [`BIGFFT.md`](CPU/docs/algorithms/BIGFFT.md) · [`architecture/README.md`](CPU/docs/architecture/README.md) · [`dependency-graph.md`](CPU/docs/architecture/dependency-graph.md)
- **Décisions et audits** : [`CPU/docs/adr/`](CPU/docs/adr/) (`0001`–`0017`) · [`CPU/docs/audits/INDEX.md`](CPU/docs/audits/INDEX.md)

### `GPU/` (FibTitan)

- **Guide principal et ADR** : [`GPU/README.md`](GPU/README.md) · [`0001-architecture-fibtitan.md`](GPU/docs/adr/0001-architecture-fibtitan.md)
- **Spécification et plan d'implémentation** : [`GPU/PRD.md`](GPU/PRD.md) · [`GPU/PLAN.md`](GPU/PLAN.md)

## État d'unification du monorepo

L'unification du monorepo `github.com/agbruneau/Fib` est complétée :

- **Modules Go unifiés et alignés** : `github.com/agbruneau/Fib/CPU` et `github.com/agbruneau/Fib/GPU` déclarent tous deux `go 1.26.1` avec isolation mutuelle vérifiée par AST (`NoNeighborInternalImports`) et outils épinglés synchronisés (`tools.env`).
- **CI et orchestration racine actives** : [`.github/workflows/ci.yml`](.github/workflows/ci.yml) consolide les 8 jobs CI (`CPU/`, `GPU/` et interopérabilité croisée), tandis que [`Makefile`](Makefile), [`scripts/check.ps1`](scripts/check.ps1) et [`scripts/check.sh`](scripts/check.sh) fournissent un point d'entrée local unique.
- **Documentation et liens vérifiés** : zéro lien Markdown relatif brisé à la racine (`scripts/check.{ps1,sh}`), dans `CPU/` et dans `GPU/` (`TestRepoInvariants/MarkdownLinksValid`).

## Licence et attributions tierces

- Le monorepo et ses deux sous-projets sont distribués sous licence **Apache 2.0** : [`LICENSE`](LICENSE), [`CPU/LICENSE`](CPU/LICENSE) et [`GPU/LICENSE`](GPU/LICENSE).
- **Attributions tierces** — consolidées dans [`NOTICE`](NOTICE) et détaillées dans [`CPU/NOTICE`](CPU/NOTICE) :
  - Code dérivé de `github.com/remyoudompheng/bigfft` (révision `24d4a6f8daec`, **BSD-3-Clause**, licence complète conservée dans [`CPU/internal/bigfft/LICENSE`](CPU/internal/bigfft/LICENSE)) dans `CPU/internal/bigfft/`.
  - [`CPU/internal/bigfft/arith_amd64.s`](CPU/internal/bigfft/arith_amd64.s) et [`CPU/internal/bigfft/arith_purego.go`](CPU/internal/bigfft/arith_purego.go) suivent la sémantique de `math/big` de la bibliothèque standard Go (**BSD-3-Clause**).
- **`GPU/`** n'inclut aucune dépendance tierce Go ni bibliothèque C/C++ externe.
