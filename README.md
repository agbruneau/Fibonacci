# Fib

Monorepo réunissant deux moteurs complémentaires de calcul exact des nombres de Fibonacci $F(N)$ :

- **[`CPU/`](CPU/)** (**FibCalc** / `fibcalc`) : calculateur CPU et laboratoire algorithmique multi-algorithmes en Go (Fast Doubling, exponentiation matricielle, FFT seule, `gmp` opt-in), avec calibration matérielle, profiling PGO, comparaison concurrente et tableau de bord TUI interactif.
- **[`GPU/`](GPU/)** (**FibTitan** / `fibtitan`) : moteur autonome orienté très grande échelle jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`), orchestré en Go stdlib sans dépendance tierce avec workers natifs C++20 et CUDA C++20, exécution Out-of-Core (`io_uring` + `Toom-2..6`), empreinte disque résiduelle nulle par défaut (`0 CU` en local) et vérification cryptographique (`TitanCert`).

## Comparatif `CPU/` vs `GPU/`

| Dimension | `CPU/` — FibCalc (`fibcalc`) | `GPU/` — FibTitan (`fibtitan`) |
| --- | --- | --- |
| **Rôle** | Calculateur CPU haute performance, comparaison multi-algorithmes, calibration et TUI | Calcul exact à très grande échelle (in-process, natif CPU/CUDA et Out-of-Core) avec preuve cryptographique |
| **Échelle cible** | En mémoire vive (hybride Fermat FFT $\le 192\text{M}$ mots 64 bits / NTT 3 premiers $> 192\text{M}$ mots; mode Compact si `0 < -memory-limit < 48 GiB`) | $F(0)$ jusqu'à `2_500_000_000_000_000_000` ($2{,}5 \times 10^{18}$, `MaxBitlen = 2^61`) avec débordement NVMe Out-of-Core |
| **Langages et backends** | Go `>= 1.26.1` (`0` `unsafe` en production), 6 noyaux assembleur x86-64 ([`arith_amd64.s`](CPU/internal/bigfft/arith_amd64.s)) + repli Go pur (`-tags purego`), backend CGO `gmp` opt-in | Orchestrateur Go `>= 1.26` (`unsafe` limité à `probe_windows.go`), worker CPU C++20 (`x86-64-v3`, `0` AVX-512 `zmm`), worker CUDA C++20 (`nvcc`, `--cudart static`, `sm_80..sm_120`) |
| **Dépendances tierces** | `golang.org/x/sync`, `golang.org/x/sys`, Bubble Tea / Bubbles / Lipgloss, `gopsutil/v4`, `gopter` (tests), `ncw/gmp` (tag `gmp`) | **Zéro** dépendance tierce Go (`0` `go.sum`) et **zéro** bibliothèque C/C++ externe (`0` `libgmp`, `libzstd`, `liburing`, `libcufft`) |
| **Algorithmes et régimes** | `fast` (Takahashi adaptatif `math/big` $\to$ `bigfft`), `matrix` (symétrie + Strassen-Winograd), `fft` (`bigfft` forcé), `gmp`, listes/plages (`ComputeRange`, `ComputeIndices`) | `R0` (`0..93` `uint64`), `R1` (`94..50M` Go `math/big` Takahashi + Lucas + Milestone DAG), `R2` (feuille unique NTT `3×64` `15-smooth` CPU/CUDA), `R3` (Out-of-Core `Toom-2..6`, `SB2x2`/`SB3x3`, `io_uring`) |
| **Vérification et oracle** | Oracle indépendant [`generate-golden`](CPU/cmd/generate-golden/main.go) (26 vecteurs `0..200 000`), validation croisée `-algo all`, 7 cibles `Fuzz*`, tests e2e | Protocole Commit-Then-Challenge (`16..32` premiers 63 bits CSPRNG), `ExactBitlen` 128 bits, Binet 832 bits, témoins `M1`/`M2`, Merkle RFC 6962, `TitanCert` ($\le 4\text{ KiB}$, Ed25519 opt-in), 6 vecteurs dorés `.fibc` |
| **Interface (UI / CLI)** | CLI complet à flags + 25 variables `FIBCALC_*`, complétion (`bash`/`zsh`/`fish`/`powershell`), mode `-q`/`-machine`, TUI Bubble Tea (`-tui`) | CLI à 7 sous-commandes (`calc`, `list`, `verify`, `plan`, `doctor`, `version`, `help`), parseur manuel sans `flag`, suffixes `k`/`m`/`b`/`g`/`t`, `--json`, `-q` |
| **Plateformes** | Linux, Windows, macOS (`amd64`, `arm64`, cross-build `386`/`arm`/`purego`), Docker distroless | Orchestrateur Go Linux/WSL2 et Windows (`R0`/`R1`); workers natifs `fibtitan-cpu` et `fibtitan-cuda` sous Linux/WSL2 |
| **Licence** | Apache-2.0 ([`CPU/LICENSE`](CPU/LICENSE)) + attributions BSD-3-Clause ([`CPU/NOTICE`](CPU/NOTICE)) | Apache-2.0 ([`GPU/LICENSE`](GPU/LICENSE)) |

## Socle technique partagé

Les deux moteurs partagent un contrat numérique, binaire et architectural cohérent :

- **Format binaire `FIBC` v1** ([`CPU/internal/fibc/format.go`](CPU/internal/fibc/format.go), [`GPU/internal/fibc/fibc.go`](GPU/internal/fibc/fibc.go)) : trame little-endian de `24 + 8*L` octets composée d'un en-tête de 24 octets (`magic = "FIBC"`, `u32 version = 1`, `u64 n`, `u64 bitlen`) suivi des `L` limbes `uint64` little-endian, avec borne `MaxBitlen = 2^61`, invariant `bitlen == 0 ⇔ n == 0`, écriture en streaming tamponné `O(1)` RAM dans les deux sous-projets et inspection/validation en streaming `O(1)` RAM dans `GPU/`.
- **Zéro conversion en base 10 sur les résultats** : aucun chemin de calcul ne convertit $F(N)$ en chaîne décimale; la règle est verrouillée par les suites d'invariants des deux sous-projets.
- **Notation scientifique exacte en $O(1)$** ([`CPU/internal/bigfft/scientific.go`](CPU/internal/bigfft/scientific.go), [`GPU/internal/fibc/sci61.go`](GPU/internal/fibc/sci61.go), [`GPU/engines/common/sha256_sci61.hpp`](GPU/engines/common/sha256_sci61.hpp)) : précision configurable de `1` à `34` chiffres significatifs (défaut `7`), arrondi IEEE 754 *half-to-even* et zéro `float64` (arithmétique d'intervalles / virgule fixe binaire sur table précalculée $10^{-2^j}$ couvrant jusqu'à `bitlen <= 2^61`).
- **Fast Doubling de Takahashi à 2 carrés + pas final à 1 produit** : chaque bit intérieur n'exécute que 2 carrés, et le dernier bit se réduit à un seul produit (`executeTakahashiFinalStep` dans `CPU/`, identité de Lucas $L(k) = 2F(k+1) - F(k)$ dans `GPU/`).
- **Triade NTT `3×64` bits et CRT Garner 192 bits** ([`CPU/internal/bigfft/ntt_primes.go`](CPU/internal/bigfft/ntt_primes.go), [`GPU/engines/common/primes_3p64.hpp`](GPU/engines/common/primes_3p64.hpp)) :
  - `P1 = 2^64 - 2^32 + 1` (`0xffffffff00000001`, Goldilocks),
  - `P2 = 2^64 - 2^40 + 1` (`0xffffff0000000001`),
  - `P3 = 2^64 - 241·2^32 + 1` (`0xffffff0f00000001`),
  - suivie d'une reconstruction CRT de Garner 192 bits en 2 passes parallèles (longueurs `5-smooth` dans `CPU/`, longueurs `15-smooth` jusqu'à $15 \cdot 2^{32}$ avec têtes Winograd-3/5 dans `GPU/`).
- **Clean Architecture en DAG et invariants de dépôt** : graphe d'imports verrouillé par bijection/liste blanche exhaustive ([`CPU/internal/arch_test.go`](CPU/internal/arch_test.go) : 23 paquets Go / 48 arêtes; [`GPU/internal/arch_test.go`](GPU/internal/arch_test.go) : 10 paquets Go / 11 arêtes / 4 feuilles pures) et gardes d'hygiène automatisées ([`CPU/internal/invariants_test.go`](CPU/internal/invariants_test.go), [`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go)).

## Structure du dépôt

```text
Fib/
├── README.md
├── CPU/                              # FibCalc (module github.com/agbruneau/Fibonacci/FibCPU)
│   ├── cmd/
│   │   ├── fibcalc/                  # CLI/TUI principal + profil PGO default.pgo
│   │   └── generate-golden/          # Générateur d'oracle indépendant (math/big itératif)
│   ├── internal/
│   │   ├── app/                      # Cycle de vie, injection de version, exécution
│   │   ├── bigfft/                   # Hybride Fermat FFT + NTT 3×64, arith_amd64.s, sci O(1)
│   │   ├── calibration/              # Calibration matérielle JSON v5
│   │   ├── cli/                      # Rendu CLI et complétions shell
│   │   ├── config/                   # Parsing CLI, FIBCALC_* et validation
│   │   ├── fibc/                     # Codec binaire FIBC v1
│   │   ├── fibonacci/                # fast, matrix, fft, gmp, list/range, fibmath, memory
│   │   ├── orchestration/            # Exécution concurrente et comparaison multi-algos
│   │   └── tui/                      # Tableau de bord interactif Bubble Tea
│   ├── scripts/                      # check.ps1, check.sh, tools.env
│   ├── test/e2e/                     # Tests end-to-end
│   ├── docs/                         # Architecture, algorithmes, ADR 0001–0017, audits
│   ├── Dockerfile                    # Image multi-étages distroless
│   └── Makefile                      # Cibles POSIX/WSL (build, PGO, tests, lint, bench)
└── GPU/                              # FibTitan (module github.com/agbruneau/Fibonacci/FibTitan)
    ├── cmd/fibtitan/                 # Point d'entrée CLI Go (0 dépendance tierce)
    ├── internal/
    │   ├── cli/                      # Parseur manuel, 7 sous-commandes, checkpointing
    │   ├── dag/                      # Planificateur Milestone DAG pour list
    │   ├── fastpath/                 # Régimes in-process R0 (uint64) et R1 (Takahashi+Lucas)
    │   ├── fibc/                     # Codec FIBC v1, sci61, arbre de Merkle RFC 6962
    │   ├── oracle/                   # ExactBitlen 128b, Binet 832b, TitanCert, Ed25519
    │   ├── protocol/                 # IPC JSONL v4 Commit-Then-Challenge (liste blanche SEC-EXEC-01)
    │   └── sysinfo/                  # Sonde paresseuse RAM/disque/GPU (Linux/WSL2 & Windows)
    ├── engines/
    │   ├── common/                   # Noyau C++20 header-only (NTT 15-smooth, Garner, Toom OOC, io_uring)
    │   ├── cpu/                      # Worker natif fibtitan-cpu (C++20 x86-64-v3) + 44 tests
    │   └── cuda/                     # Worker natif fibtitan-cuda (CUDA C++20, 12 kernels 0 spill)
    ├── contracts/                    # Tests de contrat E2E (M0–M2) + 6 vecteurs dorés .fibc
    ├── scripts/                      # check.ps1, check.sh, tools.env
    ├── docs/adr/                     # ADR-0001 architecture FibTitan
    └── Makefile                      # Orchestration build/test Go, CPU et CUDA
```

Accès rapide : [`CPU/`](CPU/) · [`CPU/cmd/fibcalc/`](CPU/cmd/fibcalc/) · [`CPU/internal/`](CPU/internal/) · [`CPU/scripts/`](CPU/scripts/) · [`GPU/`](GPU/) · [`GPU/cmd/fibtitan/`](GPU/cmd/fibtitan/) · [`GPU/engines/`](GPU/engines/) · [`GPU/contracts/`](GPU/contracts/) · [`GPU/scripts/`](GPU/scripts/).

## `CPU/` — FibCalc (`fibcalc`)

### Prérequis

- **Go `>= 1.26.1`** ([`CPU/go.mod`](CPU/go.mod)).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` (obligatoire par défaut dans [`CPU/scripts/check.ps1`](CPU/scripts/check.ps1) sauf `-AllowNoRace`, ainsi que dans [`CPU/scripts/check.sh`](CPU/scripts/check.sh)).
- **Optionnel** : `libgmp-dev` pour le build tag `-tags gmp`, GNU `make` sous Linux/WSL/macOS, Docker ([`CPU/Dockerfile`](CPU/Dockerfile)) ou Dev Container ([`CPU/.devcontainer/devcontainer.json`](CPU/.devcontainer/devcontainer.json)).
- Les outils dev épinglés ([`CPU/scripts/tools.env`](CPU/scripts/tools.env)) — `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `gosec@v2.30.0`, `benchstat` — s'exécutent via `go run <pkg>@<version>` sans installation globale.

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
go build -pgo=auto -o fibcalc.exe ./cmd/fibcalc
.\fibcalc.exe -n 1000000 -algo fast -format sci -precision 12
.\fibcalc.exe -n 1000000 -algo fast -tui
```

Options de compilation spécialisées : `go build -tags gmp -o fibcalc ./cmd/fibcalc` (backend GMP via CGO) et `go build -tags purego -o fibcalc ./cmd/fibcalc` (sans assembleur `amd64`).

### Essentiel CLI et environnement

- **Sélection et calcul** : `-n <uint>` (décimal strict, aucun argument positionnel), `-algo <all|fast|matrix|fft|gmp>`, `-list <N|A..B|n1,n2,...>`, `-range <A..B>`.
- **Sorties et interface** : `-format <none|bin|sci>`, `-precision <1..34>`, `-c`/`-calculate`, `-v`/`-verbose`, `-d`/`-details`, `-o`/`-output <path>`, `-q`/`-quiet`, `-machine`, `-tui`, `-tui-theme <dark|high-contrast>`, `-completion <bash|zsh|fish|powershell>`, `-version`/`-V`.
- **Mémoire, calibration et profilage** : `-memory-limit <N[K|M|G|T]>` (bascule automatiquement le NTT en mode Compact sous `48 GiB`), `-gc-control <auto|aggressive|disabled>`, `-timeout <dur>`, `-threshold`, `-fft-threshold`, `-strassen-threshold`, `-calibrate`, `-auto-calibrate`, `-calibration-profile`, `-profile-max-age` (`168h`), `-cpuprofile`, `-memprofile`, `-log-level`.
- **Configuration par environnement** : 25 variables `FIBCALC_*` documentées dans [`CPU/.env.example`](CPU/.env.example) (priorité : CLI > `FIBCALC_*` > profil calibré > heuristiques > défauts) et prise en charge de `NO_COLOR`.
- **Codes de sortie** : `0` succès, `1` erreur générique, `2` timeout, `3` divergence entre algorithmes, `4` erreur de configuration / budget mémoire / espace disque, `130` annulation (`SIGINT`/`SIGTERM`).

### Portes qualité et `Makefile`

```powershell
# Windows PowerShell (depuis CPU/)
powershell -File scripts/check.ps1                    # Porte qualité complète (-race requis; -AllowNoRace ou -CoverageOnly disponibles)
```

```bash
# Linux / WSL / macOS (depuis CPU/)
bash scripts/check.sh                                 # build, vet, test -race -shuffle=on, -tags gmp si gmp.h, golangci-lint, couverture >= 90 %, govulncheck
make check                                            # Cible Makefile correspondante
make fuzz-smoke                                       # Fuzzing rapide sur les 7 cibles Fuzz*
make bench-versioned                                  # Benchmarks versionnés (comparaison séparée via benchstat contre docs/audits/bench-baseline.txt)
```

Autres cibles clés de [`CPU/Makefile`](CPU/Makefile) : `build`, `build-pgo`, `build-all`, `build-pgo-all`, `pgo-profile`, `test`, `coverage-check`, `benchmark`, `bench-baseline`, `lint`, `security`, `vulncheck`.

## `GPU/` — FibTitan (`fibtitan`)

### Prérequis

- **Go `>= 1.26`** ([`GPU/go.mod`](GPU/go.mod), zéro dépendance tierce, aucun `go.sum`).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` dans les portes qualité (`FIBTITAN_ALLOW_NO_RACE=1` possible hors porte pour diagnostics).
- **Worker CPU natif (`fibtitan-cpu`, Linux/WSL2)** : `g++` C++20 (`-O3 -march=x86-64-v3`), `objdump`, `ldd`, `gcov` (et `setarch` pour `test-tsan`).
- **Worker GPU CUDA (`fibtitan-cuda`, Linux/WSL2)** : CUDA Toolkit (`nvcc`), `g++` C++20, GPU NVIDIA compatible `sm_80..sm_120`, `python3` (contrôle `check-ptxas-spill` à `0` spill registre) et `compute-sanitizer` pour la validation device.
- Outils Go épinglés dans [`GPU/scripts/tools.env`](GPU/scripts/tools.env) : `golangci-lint@v2.15.0` et `govulncheck@v1.7.0`.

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
- **Sémantique honnête de `verify`** ([`GPU/internal/cli/run.go`](GPU/internal/cli/run.go)) : distingue explicitement `VERIFIED_END_TO_END` (validation complète d'une trame `.fibc`) de `CERT_CONSISTENT_NOT_E2E_PROOF` (cohérence d'un certificat `.cert.json` seul).
- **Codes de sortie** : `0` succès, `2` erreur d'usage/arguments, `3` échec de vérification cryptographique/format/protocole, `4` erreur runtime/ressources/I/O, `5` timeout ou signal OS.

### Portes qualité et `Makefile`

```bash
# Linux / WSL2 (depuis GPU/)
bash scripts/check.sh                                 # Go (0 dép., vet linux+windows, -race, arch+invariants, 6 vecteurs, lint, >90 % global & >=95 % fibc/oracle) + C++ (44 tests & >90 % gcov) + govulncheck
make check                                            # Équivalent Makefile
make -C engines/cpu test-tsan                         # Validation TSan du worker CPU
make -C engines/cuda check-ptxas-spill test-host test-device  # Zéro spill PTX + tests hôte/device CUDA
```

```powershell
# Windows PowerShell 5.1 / 7+ (depuis GPU/)
powershell -File scripts/check.ps1                    # Mêmes contrôles Go, invariants, 6 vecteurs dorés, lint, couverture et govulncheck (sans workers Linux)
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

### Note sur le contexte de migration monorepo

Ce dépôt rassemble `CPU/` et `GPU/` issus d'un ancien monorepo multi-projets sans modifier leur code interne :

- **Chemins de modules Go** : conservés tels quels pour l'instant (`github.com/agbruneau/Fibonacci/FibCPU` dans [`CPU/go.mod`](CPU/go.mod) et `github.com/agbruneau/Fibonacci/FibTitan` dans [`GPU/go.mod`](GPU/go.mod)).
- **CI GitHub Actions** : [`CPU/.github/workflows/ci.yml`](CPU/.github/workflows/ci.yml) réside encore sous `CPU/`; GitHub Actions ne le déclenche pas automatiquement tant qu'il n'est pas référencé ou déplacé sous `.github/workflows/` à la racine.
- **Liens relatifs hérités dans les sous-projets** : certains documents internes de `CPU/` et `GPU/` mentionnent encore les anciens noms de dossiers (`FibCPU/`, `FibTitan/`) ou des répertoires voisins absents de ce dépôt. En particulier, `TestRepoInvariants/MarkdownLinksValid` ([`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go)) échouera sur les liens relatifs externes encore présents dans les `.md` de `GPU/` tant que ceux-ci ne seront pas actualisés. De même, le tableau des algorithmes de [`CPU/README.md`](CPU/README.md) indique `fast (défaut)`, alors que le code ([`CPU/internal/config/config.go`](CPU/internal/config/config.go)) applique bien `all` par défaut.

## Licence et attributions tierces

- Les deux sous-projets sont distribués sous licence **Apache 2.0** : [`CPU/LICENSE`](CPU/LICENSE) et [`GPU/LICENSE`](GPU/LICENSE).
- **Attributions tierces (`CPU/`)** — détaillées dans [`CPU/NOTICE`](CPU/NOTICE) :
  - Code dérivé de `github.com/remyoudompheng/bigfft` (révision `24d4a6f8daec`, **BSD-3-Clause**, licence complète conservée dans [`CPU/internal/bigfft/LICENSE`](CPU/internal/bigfft/LICENSE)) dans `CPU/internal/bigfft/`.
  - [`CPU/internal/bigfft/arith_purego.go`](CPU/internal/bigfft/arith_purego.go) suit les implémentations génériques de `math/big` de la bibliothèque standard Go (**BSD-3-Clause**).
- **`GPU/`** n'inclut aucune dépendance tierce Go ni bibliothèque C/C++ externe.
