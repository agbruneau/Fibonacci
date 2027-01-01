# FibCalc — Calculateur Fibonacci & Lucas haute performance

[![Go Version](https://img.shields.io/badge/Go-1.26.1+-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
[![Release](https://img.shields.io/badge/Release-v6.0.0-2ea44f?style=for-the-badge)](CHANGELOG.md)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg?style=for-the-badge&logo=apache)](LICENSE)

**FibCalc** (`github.com/agbruneau/Fib/CPU`) est un calculateur haute performance pour les suites de Fibonacci $F(N)$ et de Lucas $L(N)$, réécrit intégralement en Go natif autour d'une représentation unifiée **`[]uint64`** (`limbBits = 64`) et d'une architecture acyclique à **7 packages de production** et **0 état global métier** ([ADR-0019](docs/adr/0019-native-uint64-stateless-rewrite.md)).

Toute affirmation chiffrée ci-dessous provient d'artefacts exécutés lors de la qualification J7 (`2026-12-30`, Intel Core Ultra 9 275HX 24 threads, 63,38 Gio DDR5, Windows 11 `go1.27.5` + WSL2 Linux). Le plus grand indice certifié bit-à-bit (`SHA-256` `"FIBC"` v1 `64/64`) contre `FibTitan` CUDA est **$n = 100\,000\,000\,000$ (`100B`)** en **`104,38 s`** (`40,511 GiB` Direct) et **`130,52 s`** (`28,335 GiB <= 32 GiB` en mode Compact `-memory-limit 44G`), avec **`10B`** exécuté en **`7,37 s`** (`gc = 0`) et **`1B`** en **`0,695 s`** (`gc = 0`).

### État vérifié (`2026-12-30`, ADR-0019)

- **Topologie bijective (`internal/arch_test.go`)** : **9 packages** (`7` de production : `cmd/fibcalc`, `cmd/generate-golden`, `internal/arith`, `internal/fibc`, `internal/cert`, `internal/fib`, `internal/cli` ; `2` de test : `internal`, `test/e2e`), **7 arêtes d'import internes exactes**.
- **Invariants vérifiés (`internal/invariants_test.go`)** : `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec` (production + tests), `0 runtime.ReadMemStats` (`runtime/metrics` exclusivement), `0 func init()` métier, `0` état global mutable/concurrent hors allowlist à 2 sites (`gcGlobalMu` dans `internal/fib`, `getBinetConstants` dans `internal/cert`), `0` instruction AVX-512 `zmm` sur les symboles module (`>= 20` symboles requis, double témoin négatif), et dépendance limitée à `golang.org/x/sync`, `golang.org/x/sys` et `pgregory.net/rapid` (test uniquement).
- **Portes qualité & couverture** : `scripts/check.ps1` (Windows `-race`) et `scripts/check.sh` (WSL/Linux `-race`) verts ; couverture globale **`91,1 %`** (`>= 90,0 %`), `golangci-lint v2.15.0` `0` constat, `gosec -tags purego ./...` `0` constat, `govulncheck v1.7.0` `0` vulnérabilité, `10` fuzzers `make fuzz-smoke` verts, et 6 cibles de compilation (`windows/amd64`, `-tags purego -race`, `linux/386`, `linux/arm64`, `windows/arm64`, `darwin/arm64`) vertes.

---

## Table des matières

1. [Démarrage rapide](#démarrage-rapide)
2. [Fonctionnalités](#fonctionnalités)
3. [Architecture](#architecture)
4. [Performance](#performance)
5. [Guide d'utilisation](#guide-dutilisation)
6. [Configuration](#configuration)
7. [Développement et tests](#développement-et-tests)
8. [Contribution et licence](#contribution-et-licence)

Références détaillées : [`docs/ARCH.md`](docs/ARCH.md), [`docs/BUILD.md`](docs/BUILD.md), [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md), [`docs/PORTABILITY.md`](docs/PORTABILITY.md), [`docs/TESTING.md`](docs/TESTING.md), [`docs/adr/`](docs/adr/).

---

## Démarrage rapide

Prérequis : **Go 1.26.1+** (`go.mod` déclare `go 1.26.1`, sans directive `toolchain`).

```bash
go build -pgo=auto -trimpath -o fibcalc ./cmd/fibcalc
./fibcalc -n 1000000 -algo fast
./fibcalc -n 100 -c
./fibcalc -n 100 -algo fast -format bin -q > f100.fibc
```

Sous Windows natif, utiliser `-o fibcalc.exe` puis `.\fibcalc.exe`. Avec GNU `make` sous Linux/macOS/WSL :

```bash
make build    # ./build/fibcalc (-pgo=auto -trimpath)
make test     # go test -v -race -shuffle=on -count=1 -cover ./...
```

---

## Fonctionnalités

### Algorithmes

| `-algo` | Coût de $F(n)$ | Notes |
|---|---|---|
| `all` (défaut) | Exécute `fast` et `matrix` | Lance les deux moteurs sur un `*arith.Engine` partagé et vérifie l'égalité exacte de $F(n)$ et $L(n)$ |
| `fast` | $\Theta(M(n))$ — $O(\log n)$ carrés | Récurrence de **Takahashi à 2 carrés** (`takahashiCombine` parallèle en 2 passes), 1 produit au bit final, préfixe pur `uint64` (`<= 93` fib / `<= 92` lucas/pair) ; bascule Karatsuba (`<= 220k` bits) → Fermat FFT (`< 192 Mi` limbs) → NTT 3×64 bits `5-smooth` (`>= 192 Mi` limbs, Direct ou Compact) |
| `matrix` | $\Theta(M(n))$ — $O(\log n)$ produits matriciels | Exponentiation de $Q^{n-1}$ avec `signedNat`, produit symétrique `FibSym` (3 produits), carré `Q^(2^i)` à 2 carrés, repli Strassen-Winograd (`> 1024` bits) et partage `LocalFFTCache` |

$M(n)$ désigne le coût d'une multiplication de $n$ bits : Palier 1 `arith` (Schoolbook + `basicSqr` + Karatsuba symétrique, `11` noyaux `amd64` dont `addMulVVWBMI2` et `10` noyaux `arm64`) sous `220 000` bits, Palier 2 Fermat FFT récursive (`internal/arith/fermat.go`, récursion négacyclique $O(n \log n \log \log n)$ au-delà de `704` limbs) sous `192 Mi` limbs (`192 << 20`), et Palier 3 NTT 4-step à 3 premiers 64 bits `5-smooth` + Garner 192 bits (`20` noyaux `amd64` BMI2/ADX et `20` noyaux `arm64`) à partir de `192 Mi` limbs. Détails du routage : [`docs/algorithms/FFT.md`](docs/algorithms/FFT.md#fft-routing).

### Ingénierie et formats

- **Instance-scoped sans état global** : `*arith.Engine` possède `workersInUse` (`atomic.Int64` lock-free), `scratchPools` (recherche binaire `int`), le cache LRU de plans NTT (`64 MiB` / `18` entrées) et les tables de noyaux pré-résolues ; `*fib.Runner` possède l'arène `~2,66×` et les pools d'état.
- **Format binaire canonique et notation scientifique $O(1)$ (`internal/fibc`)** : `"FIBC"` v1 ($F(N)$) et `"LUCC"` v1 ($L(N)$) directement sur `[]uint64`, streaming `256 KiB` à écriture atomique (`writeAtomicFile`), arbre de Merkle RFC 6962 en une passe, réduction Montgomery 64 bits (`ReduceModPrimes`), et notation scientifique exacte `1..34` chiffres sans conversion base 10.
- **Attestation cryptographique (`internal/cert`)** : `TitanCert v1/v1.1/v1.2`, témoins `M1 = 2^63-25`, `M2 = 2^62-57`, Cassini, Pell, `16..32` défis premiers CSPRNG, encadrement Binet 832 bits, signature/vérification Ed25519 (`FIBTITAN-SIG-V1`), et comparaison croisée (`-compare-cert`).
- **Listes et plages en streaming (`-list`, `-range`)** : `0..N`, `A..B` ou indices arbitraires en mémoire bornée sur tampons roulants (`0` allocation par terme dans `StreamRange`).
- **GC monotone et budget mémoire** : `GCController` (`runtime/metrics`, `0` `ReadMemStats`), `EstimateMemory` en 2 régimes (`15,81 GiB` à `10B`, `28,26 GiB` à `50B`, `37,51 GiB` à `100B`), mode Compact NTT automatique sous `0 < -memory-limit < 48 GiB`.

---

## Architecture

Graphe acyclique bijectif à **7 packages de production** et **7 arêtes d'import internes exactes** vérifié par [`internal/arch_test.go`](internal/arch_test.go) (`2` packages de test autonomes : `internal` et `test/e2e`) :

| Package | Rôle | Dépendances internes |
|---|---|---|
| `cmd/fibcalc` | Point d'entrée CLI (`Version`, `Commit`, `BuildDate`) | `internal/cli` |
| `cmd/generate-golden` | Oracle itératif indépendant `math/big` | `—` |
| `internal/arith` | `Nat` (`[]uint64`), noyaux ASM/PureGo, Palier 1 Karatsuba, Palier 2 Fermat FFT, Palier 3 NTT 3×64b | `—` |
| `internal/fibc` | Codecs `"FIBC"` v1 / `"LUCC"` v1, Boundary, Merkle RFC 6962, `ReduceModPrimes`, `sci` $O(1)$ | `—` |
| `internal/cert` | Oracle modulaire, Binet 832b, `TitanCert v1/v1.1/v1.2`, Ed25519, `Build`/`Verify`/`Compare` | `internal/fibc` |
| `internal/fib` | `*Runner`, Takahashi `fast`, `matrix`, `StreamRange`/`StreamIndices`, arène, budget, `GCController` | `internal/arith` |
| `internal/cli` | 37 flags, 21 `FIBCALC_*`, preflight OS (`0 unsafe`), `writeAtomicFile`, affichage, orchestration `Main`/`Run` | `arith`, `cert`, `fib`, `fibc` |

Vue détaillée : [`docs/ARCH.md`](docs/ARCH.md) et [`docs/architecture/README.md`](docs/architecture/README.md).

---

## Performance

### Oracles ADR-0017 grande échelle (`1B..100B`, qualification J7 `2026-12-30`)

Station Intel Core Ultra 9 275HX (24 threads, 63,38 Gio DDR5, Windows 11 `go1.27.5`), parité SHA-256 `"FIBC"` v1 **64/64 exacte** :

| Jalon ($N$) | Mode | Durée (`v6.0.0`) | `PeakWorkingSet64` | `gc_cycles` | `SHA-256[:12]` (`"FIBC"` v1) |
|---:|---|---:|---:|---:|---|
| `1B` | Fermat | `0,695 s` *(pré-PGO)* | `1,651 GiB` | `0` | `c084099bdc04` |
| `10B` | Fermat | `7,374 s` *(pré-PGO)* | `9,977 GiB` | `0` | `725499faec5b` |
| `50B` | NTT Direct | `50,710 s` | `20,229 GiB` (`<= 41 GiB`) | `—` | `684aaf382834` |
| **`100B`** | **NTT Direct** | `104,375 s` | **`40,511 GiB`** (`<= 41 GiB`) | `—` | **`a958718e6c54`** |
| **`100B`** | **NTT Compact (`-memory-limit 44G`)** | `130,519 s` | **`28,335 GiB`** (`<= 32 GiB`) | `—` | **`a958718e6c54`** |

### Comparaison ABBA froid-vs-froid (`v5` vs `v6.0.0`, `n = 8`, `benchstat -ignore pkg`)

- **`BenchmarkFibonacci` (`FastDoubling`/`MatrixExp` × `100K..100M`)** : geomean `sec/op` **`−6,37 %`** (`5,823 ms → 5,452 ms`), `allocs/op` **`−12,92 %`**, `0` régression significative (`> +2 %`, `p < 0,05`) ; `FastDoubling/1M` `−35,54 %`, `FastDoubling/100M` `−11,16 %`.
- **`BenchmarkNTT` (`4K`/`32K`/`128K` mots)** : geomean `sec/op` **`−22,97 %`** (`3,708 ms → 2,856 ms`), `allocs/op` **`−94,57 %`** (`78,00 / 32,00 / 40,50 < 100` sur `32K_words`).
- **PGO (`cmd/fibcalc/default.pgo`)** : profil frais (`253 372` octets) validé ABBA (**`−2,59 %`** geomean vs `-pgo=off`, `0` régression `> +2 %`).

Baseline active du dépôt : [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt) ; détail complet : [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md).

---

## Guide d'utilisation

```text
fibcalc [flags]
```

| Flag | Raccourci | Défaut | Description |
|---|---|---|---|
| `-n` | | `100000000` | Indice décimal strict (`0` ou `[1-9][0-9]*`). Pas d'argument positionnel (`exit 4`) |
| `-algo` | | `all` | `fast`, `matrix` ou `all` (`-algo fft` rejeté, `exit 4`) |
| `-sequence` | | `fib` | `fib` ($F(N)$), `lucas` ($L(N)$, `"LUCC"` v1) ou `pair` ($F(N)$ et $L(N)$) |
| `-format` | | `none` | `none` (résumé), `bin` (`"FIBC"`/`"LUCC"` v1) ou `sci` (notation scientifique $O(1)$) |
| `-precision` | | `7` | Chiffres significatifs en notation scientifique (`1..34`) |
| `-list` / `-range` | | | Streaming `0..N`, `A..B` ou `n1,n2,...` (mutuellement exclusifs) |
| `-calculate` | `-c` | `false` | Affiche la valeur calculée en notation scientifique $O(1)$ |
| `-verbose` | `-v` | `false` | Sortie détaillée avec valeur scientifique $O(1)$ |
| `-details` | `-d` | `false` | Métadonnées et détails de performance en $O(1)$ |
| `-output` | `-o` | | Écriture atomique vers un fichier (`0o600` après `Sync` + `Rename`) |
| `-quiet` | `-q` | `false` | Mode script minimal (`stdout` vide si `-q -format none` explicite) |
| `-machine` | | `false` | Sortie machine sans ANSI ni `[error] code=... exit=... msg=...` sur `stderr` |
| `-progress-stderr` | | `false` | Lignes `[worker]` sur `stderr` pour `N >= 1_000_000` |
| `-memory-limit` | | | Plafond mémoire (`K`/`M`/`G`/`T` ou octets) ; `< 48G` active NTT Compact |
| `-gc-control` | | `auto` | `auto`, `aggressive` ou `disabled` |
| `-timeout` | | `5m` | Délai maximal d'exécution |
| `-log-level` | | `off` | `off`, `error`, `warn`, `info`, `debug` sur `stderr` |
| `-threshold` / `-fft-threshold` | | `0` (auto) | Seuils en bits (`0` = adaptatif, `-1` = désactivé) |
| `-strassen-threshold` | | `0` (auto) | Seuil en bits (`0` = adaptatif `1024`/`2048` ; `< 0` rejeté, `exit 4`) |
| `-cpuprofile` / `-memprofile` | | | Profils `pprof` CPU et tas |
| `-cert-out` / `-merkle-chunk` / `-challenge-primes` | | `16M` / `16` | Attestation `TitanCert v1.1`/`v1.2` (`0` écriture disque si témoin échoue) |
| `-sign-key` | | | Clé privée Ed25519 (`0600` POSIX) pour signature `FIBTITAN-SIG-V1` |
| `-verify` / `-merkle-root` / `-verify-pubkey` / `-require-ed25519` | | | Vérification d'un `.fibc`, `.lucc`, `.pair` ou `.cert.json` (`VERIFIED_END_TO_END` / `CERT_CONSISTENT_NOT_E2E_PROOF`) |
| `-compare-cert` | | | Comparaison croisée `TitanCert` (`CERT_COMPARE: MATCH` / `MISMATCH`, `exit 3`) |
| `-version` / `-h` | `-V` / `--help` | | Version (5 lignes) et aide |

---

## Configuration

Priorité : **drapeaux CLI > variables `FIBCALC_*` > estimation matérielle adaptative**. Liste complète dans [`.env.example`](.env.example) (`21` variables `FIBCALC_*` + `NO_COLOR`).

---

## Développement et tests

- **Portes locales** : [`scripts/check.ps1`](scripts/check.ps1) (Windows) et [`scripts/check.sh`](scripts/check.sh) (Linux/macOS/WSL) avec outils épinglés dans [`scripts/tools.env`](scripts/tools.env) (`golangci-lint v2.15.0`, `govulncheck v1.7.0`, `gosec v2.30.0`, `benchstat`).
- **Tests & fuzzing** : `go test -race -shuffle=on -count=1 ./...`, `make fuzz-smoke` (`10` fuzzers × 30s), suite E2E et harnais différentiel [`test/e2e/`](test/e2e/).
- **Image Docker reproductible** : [`Dockerfile`](Dockerfile) multi-arch (`CGO_ENABLED=0`, `-pgo=auto -trimpath -buildvcs=false`, `nonroot:nonroot`, embarque [`LICENSE`](LICENSE) et [`NOTICE`](NOTICE)).

---

## Contribution et licence

- Historique : [`CHANGELOG.md`](CHANGELOG.md)
- Guide contributeur : [`CONTRIBUTING.md`](CONTRIBUTING.md)
- Licence : **Apache 2.0** ([`LICENSE`](LICENSE)) ; portions `internal/arith/` dérivées de `remyoudompheng/bigfft` sous **BSD-3-Clause** ([`NOTICE`](NOTICE) et [`internal/arith/LICENSE`](internal/arith/LICENSE)).

> **DAS 2027 (référence monorepo)** : voir `Docs/das/13-moteurs-calcul-fibonacci.md` pour la synthèse comparée et la vulgarisation `CPU/` vs `GPU/`.
