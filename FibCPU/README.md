# FibCalc — Calculateur Fibonacci haute performance

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · **`FibCPU/` (FibCalc, ici)** · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · [`FibGPU/`](../FibGPU/README.md)

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
[![Release](https://img.shields.io/github/v/tag/agbruneau/FiboGo?style=for-the-badge&label=Release&color=2ea44f)](CHANGELOG.md)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg?style=for-the-badge&logo=apache)](LICENSE)
![Status](https://img.shields.io/badge/Status-Prototype_acad%C3%A9mique-orange?style=for-the-badge)

Ce dépôt est un **laboratoire d'expérimentation algorithmique et d'ingénierie logicielle**
(*computational sandbox*) : un bac à sable où l'on pousse un problème volontairement simple — calculer F(n) — jusqu'à ses limites, pour y expérimenter des techniques réelles et **mesurer** ce qu'elles valent.
Le nombre de Fibonacci n'est pas la finalité; c'est le banc d'essai. Il a l'avantage d'avoir une réponse exactement vérifiable, de se calculer par plusieurs algorithmes comparables entre eux, et de devenir arbitrairement coûteux quand n grandit — tout écart de conception se voit donc au chronomètre et à la mémoire, sans place pour l'opinion.

Ce qu'on y expérimente : algorithmique (Fast Doubling de Takahashi à 2 carrés, exponentiation matricielle symétrique 3 produits / 2 carrés et Strassen-Winograd, multiplication FFT récursive Schönhage-Strassen), ingénierie de performance (pooling 64 bits `largeWordPools`, arène `~2,66×` + transfert zéro-copie, allocateur bump scopé, contrôle du GC monotone sans STW, parallélisme hybride P/E-cores, PGO, auto-calibration), et méthode logicielle (Clean Architecture, tests golden et property-based, ADR, gate de qualité local). Toute affirmation chiffrée doit venir d'un artefact de mesure du dépôt; ce qui n'a pas été réexécuté est signalé comme tel. **FibCalc**, le binaire qui en sort, calcule des nombres de Fibonacci arbitrairement grands à très haute vitesse. Écrit en Go ; le plus grand indice chronométré et certifié contre `FibGPU` dans le dépôt est **n = 10 000 000 000** (`8,80 s` sous Windows natif / `10,66 s` sous WSL2 sur 24 threads, sans `GOMEMLIMIT` manuel — [`audit-et-bench-2026-12-08.md`](docs/audits/audit-et-bench-2026-12-08.md)).

### Historique

Onze campagnes d'audit entre mai 2026 et décembre 2026, avec pour chacune ce
qui a été mesuré, ce qui a été rejeté et pourquoi :
[`docs/audits/HISTORY.md`](docs/audits/HISTORY.md). Le détail commit par commit
est dans [`CHANGELOG.md`](CHANGELOG.md), les décisions dans
[`docs/adr/`](docs/adr/) (`0001`–`0016`).

**État vérifié le 2026-12-08 (`5b93e9a`, [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md))** dans [`agbruneau/Fibonacci`](https://github.com/agbruneau/Fibonacci)
(Intel Core Ultra 9 275HX 24 threads, `go1.27.4`, WSL2 Ubuntu 24.04 + Windows 11 natif, `golangci-lint v2.15.0`, `govulncheck v1.7.0`) :
`bash scripts/check.sh` vert de bout en bout **sans `PATH` manuel** (`go1.27.4` auto-détecté) — `go build`, `go vet`, `go test -race -shuffle=on -count=1`
sur les **22 paquets** (`make stats` : **24 804 LOC** de production, **38 682 LOC** de tests),
`-tags gmp` vert (4 calculateurs), `golangci-lint` à **0 finding** (défaut, `gmp` et `purego`), couverture **93,1 %** WSL2 / **93,3 %** Windows (plancher 90 %),
`govulncheck` sans vulnérabilité en WSL2 ; `-tags purego`, cross-compilations `386`/`arm`/`arm64` et `7/7` cibles fuzz (`> 12,5M` exécutions) verts ; **47 arêtes d'import exactes** (`internal/arch_test.go`) ; certification croisée directe `FibGPU` (`--target local`, `0 CU`) **`5/5` PASS sur `1M..10B`**.
Relevés antérieurs : 2026-12-04 (`v5.1.0`, Linux 2 vCPUs, couv. 93,3 %), 2026-11-07 (`642e7ae`, Windows 11, couv. 94,3 %) et 2026-10-11 (`0590ab8`, couv. 96,0 %). La même séquence tourne en CI sur Ubuntu et Windows à chaque poussée
vers FiboGo, avec en plus le backend `gmp`, un build 32 bits et l'image Docker. Dans
[`agbruneau/Fibonacci`](https://github.com/agbruneau/Fibonacci), où ce projet vit sous `FibCPU/`, ce workflow
ne s'exécute pas : GitHub ne lit que le `.github/` de la racine.

⚠ **Limites déclarées.** Le backend `gmp` exige les en-têtes `libgmp-dev` (vérifié sous Linux/WSL et par le
job CI `gmp` ; sauté sous Windows natif sans MinGW/WSL). Sous Windows natif, l'étape 6 (`govulncheck`) de
`scripts/check.ps1` rencontre sur cet hôte une erreur TLS CA environnementale (`x509: certificate signed by unknown authority`), compensée par `govulncheck v1.7.0` vert en WSL2 sur les mêmes `go.mod`/`go.sum`. Les cibles 32 bits compilent depuis le 2026-09-07
et leur suite de tests passe sous `GOARCH=386` depuis le 2026-11-07, mais elles ne sont ni testées en CI
ni distribuées en binaires précompilés ([`docs/PORTABILITY.md`](docs/PORTABILITY.md) §1).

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

Dépannage : [`docs/BUILD.md` § Troubleshooting](docs/BUILD.md#troubleshooting). Historique des
audits : [`docs/audits/HISTORY.md`](docs/audits/HISTORY.md). Chemin complet d'un
calcul : [`docs/ARCH.md`](docs/ARCH.md).

---

## Démarrage rapide

Prérequis : **Go 1.26.1+** (`go.mod` déclare `go 1.26.1`, sans directive `toolchain`). Sous Windows natif,
`-o fibcalc` produit un fichier **sans extension** que le shell refuse d'exécuter : écrire
`go build -o fibcalc.exe ./cmd/fibcalc` puis `.\fibcalc.exe`.

Le projet vit dans le dossier `FibCPU/` du dépôt [**`agbruneau/Fibonacci`**](../README.md), aux côtés de
[Fib (`FibPolyglotte/`)](../FibPolyglotte/README.md) et [FibGPU (`FibGPU/`)](../FibGPU/README.md). Son dépôt d'origine, avec l'historique des commits et les
étiquettes de version, est **`agbruneau/FiboGo`**. Le chemin de module est
`github.com/agbruneau/Fibonacci/FibCPU` (aligné sur celui de `FibGPU/`).

```bash
git clone https://github.com/agbruneau/Fibonacci.git
cd Fibonacci/FibCPU
go build -o fibcalc ./cmd/fibcalc
./fibcalc -n 1000000 -algo fast        # 694 241 bits (la durée dépend de l'hôte, cf. Performance)
./fibcalc -n 100 -c                    # → 354224848179261915075
./fibcalc -tui -n 5000000 -algo all    # dashboard TUI interactif (terminal requis)
```

Les deux premières lignes ont été réexécutées telles quelles le 2026-09-04 (Windows 11 natif,
`go1.27.0`) et rendent les sorties annotées ci-dessus. La troisième ne l'est pas : `-tui` exige un
terminal interactif.

Avec GNU make (Linux/macOS/WSL — absent par défaut sous Windows, voir les équivalents `go` plus bas) :

```bash
make build    # ./build/fibcalc (utilise le profil PGO s'il est présent)
make all      # clean + build + test
```

---

## Fonctionnalités

### Algorithmes

| `-algo` | Coût de F(n) | Notes |
|---|---|---|
| `fast` (défaut) — **Fast Doubling** | Θ(M(n)) — O(log n) carrés | Récurrence de **Takahashi à 2 carrés** fusionnée en 1 passe (`ADR-0015 D2`, `ADR-0016`), 1 seul produit au bit final, préfixe pur `uint64` ; `AdaptiveStrategy` bascule en FFT au-delà de **220 000 bits** ; arène `~2,66×` + `detachedResult` zéro-copie + `largeWordPools` |
| `matrix` — **Exponentiation matricielle** | Θ(M(n)) — O(log n) produits matriciels | Produit symétrique Fibonacci **3 produits** (`isFibSymMatrix`), carré `Q^(2^i)` réduit à **2 carrés** (`knownFibDet`, `ADR-0016`), repli Strassen-Winograd (6–7 produits) pour matrices arbitraires, partage FFT local et réutilisation bump |
| `fft` — **FFT-Based Doubling** | Θ(M(n)), M **toujours** FFT | **Pas un troisième algorithme** : `FFTBasedCalculator.CalculateCore` relance la même boucle de Takahashi via `FFTOnlyStrategy` (sans test de seuil), avec son propre `stateCache` GC-immune et le parallélisme aligné sur `fast`. Banc d'essai du chemin FFT isolé (`10,85 s` à `F(10B)` en WSL2) |
| `gmp` (tag de build `gmp`) — **GMP** | Θ(M(n)), M de GMP | Même boucle de **Takahashi à 2 carrés** (carrés parallèles via `executeParallel2`) avec échanges de pointeurs sur les entiers `mpz` de GNU MP (`ncw/gmp`) ; annulation par bit et progression préservées ; vérifié par `scripts/check.sh` étape 3b quand `libgmp-dev` est présent (`check.ps1` n'a pas d'équivalent) |

M(n) est le coût d'**une** multiplication de deux nombres de n bits, pas celui de F(n) : `math/big`
(Karatsuba [[3]](docs/REFERENCES.md#ref-3), M(n) = Θ(n^1,585) [[13]](docs/REFERENCES.md#ref-13)) sous le seuil FFT, `internal/bigfft` au-dessus.
Depuis `v5.1.0` (`PERF-13`, recalibré en [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D3), `internal/bigfft` implémente une **FFT de Schönhage-Strassen récursive** [[1]](docs/REFERENCES.md#ref-1) :
au-delà de **`1 152` mots** de résidu Fermat, `fermat.Mul` et `fermat.Sqr` récursent directement par FFT
négacyclique 100 % sur bump worker (`0 alloc/op`, `fourierSequential`) avec un exposant `k'` non plafonné à 16,
faisant passer la complexité asymptotique de $\Theta(n^{\log_2 3})$ à **$O(n \log n \log \log n)$** (O(n log n)
est le résultat de Harvey et van der Hoeven [[2]](docs/REFERENCES.md#ref-2), non implémenté). Les trois
calculateurs font O(log n) opérations sur des opérandes qui doublent à chaque étape, d'où un coût total
Θ(M(n)), et non O(log n) × M(n). `fast`, `fft` et `gmp` emploient tous la **formulation de Takahashi à deux carrés par bit** [[7]](docs/REFERENCES.md#ref-7)[[11]](docs/REFERENCES.md#ref-11)
et un seul produit au bit final ([`FAST_DOUBLING.md`](docs/algorithms/FAST_DOUBLING.md#against-the-two-squaring-formulations)).
Qui prend quel chemin, à quel moment et avec quel seuil :
[`docs/algorithms/FFT.md` § FFT Routing](docs/algorithms/FFT.md#fft-routing), description canonique
du routage. Bibliographie : [`docs/REFERENCES.md`](docs/REFERENCES.md).

> **Le seuil FFT par défaut est calibré à `220 000` bits (64 bits) depuis `v5.1.0`.**
> Le balayage ABBA [`docs/audits/bench-fft-threshold-2026-12.txt`](docs/audits/bench-fft-threshold-2026-12.txt)
> (`PERF-14`, `180K/220K/260K` contre l'ancien défaut `500K`) a fixé `DefaultFFTThreshold = 220_000` bits
> et aligné `estimateFFTThresholdForHeuristic` (`internal/config/thresholds.go`) à **`220 000` bits** en
> 64 bits (**`110 000` bits** en 32 bits), sans dépendance SIMD. Sur `-algo fast` (Takahashi), la bascule
> compare ce seuil à la taille de l'**opérande courant `FK` = F(k)** à chaque tour de boucle, jamais à `n`
> ni au résultat final : la bascule commence donc à **`n = 633 790`** (`F(1 000 000)` prend désormais
> **1 étape FFT** à `347 121` bits, contre 0 avec l'ancien défaut `500 000`, d'où `−40,81 %` sur
> `FastDoubling/1M`). Sur `matrix`, le même seuil déclenche la FFT dès **`n = 841 183`** ; `fft` ne lit
> aucun seuil. Pour mesurer un seuil propre à votre hôte, utilisez `-auto-calibrate` ou `-calibrate`
> (format de profil **v5** depuis `v5.1.0`). Mécanisme complet :
> [`docs/algorithms/FFT.md` § FFT Routing](docs/algorithms/FFT.md#fft-routing).

### Ingénierie de performance

- **Pooling 64 bits, arène `~2,66×` et transfert zéro-copie ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D1/D2)** : pools de pointeurs dans `bigfft` (0 boxing SA6002, étendus jusqu'à `k=18`), recycleur 64 bits `largeWordPools` (20 classes quart d'octave `20M..512M` mots, `New: nil`) + `ReserveLargeWordCap` ; `CalculationArena` réduite à `~2,66 * wordsNeeded` avec résultat final `i == 0` détaché sans copie (`detachedResult`), et `stateCache` GC-immune borné via `(*BumpAllocator).Cap()`.
- **Allocateur bump O(1) scopé** : 4 paliers (`4K/64K/1M/16M`), `ba.save/restore`, découpage 3 indices `[lo:hi:hi]`, `EstimateTransformBumpCapacity` et `PolyFromIntPooled`.
- **GC monotone sans pauses STW et budget `10B`** : `GCController` (`runtime/metrics`, hausse monotone `gcAppliedLimit`, idempotence `begun`) et `EstimateMemoryUsage` plafonné (`512 MiB` cache / `768 MiB` pre-warm → `15,8 GiB` à `10B`) assurent **`gc_cycles = 0`** sur `1M..10B` **sans `GOMEMLIMIT` manuel** ([`audit-et-bench-2026-12-08.md`](docs/audits/audit-et-bench-2026-12-08.md)).
- **Parallélisme hybride P/E-cores ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D3)** : `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads), work-stealing atomique lock-free `parallelSteal`, `prepareTransformInput`/`IntTo` parallèles, fenêtre outer-parallel `(1M, 4M]` bits, `//go:noescape`.
- **Cache LRU de transformées FFT ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D5)** : clé `hash/maphash` à séparation de domaine incluant `p.M` et les longueurs de tranches (`0 alloc/op`, `REV-14`), plafonné à `512 MiB` (`FFTCacheMaxBytesCap`), copie hors verrou et partage local `localFFTCache` sur `matrix`.
- **Formatage `--details` et `-c` en $O(1)$ jusqu'à `10B` ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D4)** : `sciFloat` à exposant `int64` (`FormatScientific128`, table 61 bits) élimine l'OOM de `F(10B) -d` ; `TruncatedDecimalPreview` sert `-c` tronqué en $O(1)$ (`9,75 s` à `10B`), `-c -v` diffuse via `WriteNumberString` + `bufio` 256 Kio, `-o` écrit atomiquement, et `internal/metrics` tuile L1 en parallèle (stdlib pure).
- **Auto-calibration** (`-calibrate` / `-auto-calibrate`) stabilisée par chauffe + médiane sur 3 essais entrelacés, profil **v5** aligné `GOMAXPROCS(0)` ([`docs/CALIBRATION.md`](docs/CALIBRATION.md)).
- **PGO** : `make build-pgo` (profil `cmd/fibcalc/default.pgo` régénéré le `2026-12-08`, `402 411` octets, `828,66 s` d'échantillons CPU).
- **Mode `-last-digits K`** : derniers K chiffres décimaux en mémoire O(K) en Takahashi à 3 paliers (`uint64` 0 alloc pour **$K \le 19$**, `big.Int`, Barrett FFT pour $K > 50\,000$).

### Interfaces

- **CLI moderne** : spinners, ETA, thèmes couleur, support `NO_COLOR`, sortie `-machine` pour scripts.
- **TUI interactif** (`-tui`) : dashboard type btop (Bubble Tea) — graphe de progression, sparklines, métriques
  mémoire ([`docs/TUI_GUIDE.md`](docs/TUI_GUIDE.md)).
- **Complétion shell** : bash, zsh, fish, PowerShell (`fibcalc -completion <shell>`), générateurs avec échappement
  systématique (vecteur d'injection fermé, audit F-014).

---

## Architecture

Clean Architecture — `cmd → app → orchestration → fibonacci → bigfft`, `internal/config` étant un *frère* de
`orchestration` et non une couche sous `fibonacci` (commentaire de paquet de `internal/arch_test.go`) ; `internal/bigfft` est le noyau
et n'importe aucun package interne. Étanchéité gardée par `internal/arch_test.go`
(liste blanche exhaustive : chaque paquet et chacune de ses importations internes permises, ADR-0014 D4).
Vue d'ensemble : [`docs/ARCH.md`](docs/ARCH.md) ; référence détaillée :
[`docs/architecture/`](docs/architecture/README.md) (diagrammes C4,
[graphe de dépendances](docs/architecture/dependency-graph.md)).

| Package | Responsabilité |
|---|---|
| `cmd/fibcalc` | Point d'entrée CLI |
| `cmd/generate-golden` | Générateur du golden (oracle indépendant : `math/big` itératif, zéro import interne — ne valide pas la lib par elle-même) |
| `internal/app` | Cycle de vie, dispatch, version |
| `internal/fibonacci` | Algorithmes, frameworks, stratégies ; `memory/` (arène, GC, budget), `fibmath/` (taille de F(n)) |
| `internal/bigfft` | Schönhage-Strassen sur anneaux de Fermat, bump allocator, cache LRU |
| `internal/orchestration` | Exécution concurrente (`errgroup`), agrégation, sélection des calculateurs |
| `internal/calibration` | Calibration adaptative au matériel, micro-benchmarks, profils |
| `internal/cli` / `internal/tui` | Couches de présentation (`ProgressReporter` / `ResultPresenter` partagés) ; sous-package `cli/completion` (génération complétion shell) |
| `internal/config` | Parsing flags + variables d'environnement, estimation des seuils |
| `internal/progress` | Pattern observer (chemin de production : `Freeze`) |
| `internal/{apperrors,clock,format,metrics,ui,testutil}` | Packages de support (feuilles) ; `clock` chronomètre calculs et calibration à la résolution de `QueryPerformanceCounter` sous Windows |
| `test/e2e` | Tests bout-en-bout du binaire CLI (hors `internal/`) |

## Performance

### Relevé `2026-12-08` (`5b93e9a`, Intel Core Ultra 9 275HX 24 threads, `100K..10B`)

Baseline de non-régression rafraîchie [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt)
(`go1.27.4 linux/amd64`, `GOMAXPROCS=24`, commit `5b93e9a` + PGO régénéré, passe de chauffe `1x` + `-count=8 -benchtime=3x`) :
geomean **`1,829 ms`** (`−15,98 %` vs `a3e9b13`), **`369,4 allocs/op`** (`−43,40 %`) — `FastDoubling` `82,41 µs` (`100K`), `1,828 ms` (`1M`), `10,84 ms` (`10M`) ; `MatrixExp` `214,6 µs`, `3,155 ms`, `16,74 ms` (`−35,19 %`) ; `FFTBased` `497,6 µs`, `2,217 ms`, `11,23 ms`.

**CLI PGO `1M..10B` sans `GOMEMLIMIT` manuel et comparatif local `FibGPU` (`0 CU`, [`audit-et-bench-2026-12-08.md`](docs/audits/audit-et-bench-2026-12-08.md)) :**

| N | `win-fast -d` (Go) | `wsl-fast -d` (Go) | RSS max WSL2 (`gc`) | `wsl-gmp -d` (C) | `FibGPU cpu-flint` (`T=8`) | `FibGPU cuda-ntt` (RTX 5080) | Chiffres décimaux |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 000 000 | **2,60 ms** | 3,00 ms *(−7,2 %)* | 10,7 MiB (`0`) | 1,62 ms | 1,67 ms | 164,22 ms | 208 988 |
| 10 000 000 | **13,31 ms** | 14,74 ms *(−25,6 %)* | 28,3 MiB (`0`) | 18,08 ms | 6,64 ms | 161,34 ms | 2 089 877 |
| 100 000 000 | **72,39 ms** | 86,04 ms *(−32,4 %)* | 160,0 MiB (`0`) | 270,32 ms | 49,45 ms | 161,14 ms | 20 898 764 |
| 1 000 000 000 | **789,80 ms** | 885,88 ms *(−38,7 %)* | 1 544,4 MiB (`0`) | 3 147,92 ms | 500,50 ms | 234,35 ms | 208 987 640 |
| 10 000 000 000 | **8 795,32 ms** | 10 662,10 ms *(−27,1 %)* | **10 887,2 MiB** (`0`) | 36 803,11 ms | 6 572,83 ms | 1 045,08 ms | 2 089 876 403 |

À `10B`, `win-fast` (`8,80 s`, `11,16 GiB`, `gc=0`) tourne à **`1,34×`** de `cpu-flint (T=8)` et **`4,18×` plus vite** que `wsl-gmp` ; les 5 tailles `1M..10B` passent la certification croisée SHA-256 `"FIBC"` v1 avec `FibGPU`.

### Relevé historique `v5.1.0` (`2026-12-04`, linux/amd64, 2 vCPUs)

Baseline de non-régression rafraîchie [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt)
(`ADR-0015 D7`, `go1.26.1 linux/amd64`, Intel Xeon 2,30 GHz, `GOMAXPROCS=2`, commit `d861483` + profil PGO
régénéré, passe de chauffe `1x` écartée puis `-count=8 -benchtime=3x`) et courbe d'échelle
[`docs/audits/bench-scale-2026-12.txt`](docs/audits/bench-scale-2026-12.txt) (`100M` : `-count=5 -benchtime=1x`).

Comparaison `benchstat` contre `base-v0.txt` (avant campagne `PERF-00`–`PERF-15`, mêmes hôte et protocole) :
geomean **`−50,49 %` en `sec/op`** (`18,28 ms → 9,051 ms`, 9/9 gains significatifs à $p \le 0{,}001$),
**`−71,80 %` en `B/op`** (`1,373 Mio → 396,4 Kio`) et **`−77,38 %` en `allocs/op`** (`1 505 → 340,4`).

| N | Fast Doubling (`bench-baseline.txt` / `scale`) | Matrix Exp. | FFT-Based | Chiffres décimaux |
|---|---|---|---|---|
| 100 000 | **493,8 µs** (−43,42 %) / 10,65 Kio *(scale : 373,7 µs)* | 1,052 ms (−30,89 %) / 72,99 Kio | 1,605 ms (−50,97 %) / 65,35 Kio | 20 899 |
| 1 000 000 | **5,885 ms** (−60,31 %) / 113,1 Kio *(scale : 6,236 ms)* | 21,57 ms (−54,13 %) / 1,821 Mio | 7,540 ms (−59,18 %) / 1,232 Mio | 208 988 |
| 10 000 000 | **58,99 ms** (−49,70 %) / 1 010,2 Kio, 510 allocs | 143,0 ms (−50,49 %) / 15,88 Mio | 60,57 ms (−49,62 %) / 1,065 Mio | 2 089 877 |
| 100 000 000 *(scale `n=5`)* | 881,2 ms / 425,2 Mio, 2 142 allocs | 2,905 s / 883,3 Mio | **825,7 ms** / 418,1 Mio, 3 232 allocs | 20 898 764 |

Pour rejouer `benchstat` sur la baseline ou la courbe d'échelle :
`go run golang.org/x/perf/cmd/benchstat@v0.0.0-20260825160852-19be9d8e6c70 docs/audits/bench-baseline.txt`
(et idem sur `docs/audits/bench-scale-2026-12.txt`).

**Positionnement GMP (`v5.1.0`, [`docs/audits/bench-gmp-2026-12.txt`](docs/audits/bench-gmp-2026-12.txt)).**
Sur le même hôte (`go1.26.1 linux/amd64`, 2 vCPUs, `libgmp 6.3.0`, 8 échantillons × `-benchtime=3x`),
`GMPCalculator` (boucle Takahashi sur `ncw/gmp`, `PERF-11`) atteint **`3,730 ms`** à F(1M) et **`53,43 ms`**
à F(10M) (`18 allocs/op` Go ; libgmp alloue ses membres hors tas Go). `FastDoubling` en Go pur
(`FFTThreshold=220_000`) mesure **`6,007 ms`** à F(1M) (`fast ÷ gmp = 1,61`, $p=0{,}000$) et **`60,30 ms`**
à F(10M), soit à **1,13×** de GMP C/assembleur (`+12,85 %`, $p=0{,}000$). Un prototype CGO direct
`C.mpz_fib_ui` a été mesuré à `3,272 ms` @ 1M / `47,749 ms` @ 10M mais écarté au profit de `ncw/gmp`
pour préserver l'annulation par bit, la progression et la compatibilité `golangci-lint --build-tags=gmp`
([`GMP.md` § Performance](docs/algorithms/GMP.md#performance)).

**CLI PGO et empreinte résidente ([`docs/audits/mem-baseline-2026-12.txt`](docs/audits/mem-baseline-2026-12.txt)).**
Un processus neuf par ligne, binaire compilé avec `-pgo=auto` (`cmd/fibcalc/default.pgo`, vérification
ABBA `-pgo=off` vs `-pgo=auto` : **−3,02 %** geomean CLI, 0 régression), heuristiques par défaut
(`Parallelism=16384 bits, FFT=220000 bits`) :

| Commande (`fibcalc -n <N> ...`) | N = 10 000 000 | N = 100 000 000 | Notes vérifiées |
|---|---|---|---|
| `-algo fast` (nu) | **0,081 s** / 24,1 Mio RSS | **0,882 s** / 203,4 Mio RSS | Calcul + résumé binaire seul |
| `-algo fast -d` (sans `-c`) | **0,088 s** / 24,7 Mio RSS | **0,892 s** / 203,7 Mio RSS | Métadonnées en $O(1)$ (`FormatScientific128`, `+7–10 ms` vs nu) |
| `-algo fast -d -o out.txt` | **0,759 s** / 129,7 Mio RSS | **18,881 s** / 1 530,2 Mio RSS | `FormatDecimalFast` unique + `bufio` 256 Kio, parité SHA-256 avec `-q` |
| `-algo fast -q > q.txt` | **0,774 s** / 124,4 Mio RSS | **16,541 s** / 1 525,2 Mio RSS | Écriture des 2,09 M / 20,90 M chiffres sur stdout |
| `--algo all -log-level debug` | **0,321 s** / 91,0 Mio RSS | **4,811 s** / 883,1 Mio RSS | **`gc_cycles=0`** sur les 3 algorithmes (zéro GC d'urgence) |

### Relevés historiques (`v5.0.0`, 2026-09, autre hôte — Windows 11, 24 fils)

Conservés pour mémoire ; autre CPU (Intel Core Ultra 9 275HX, 24 fils), autre OS (Windows 11) et autre
version Go (`go1.27.0`), donc **non comparables directement** au relevé Linux 2 vCPUs ci-dessus.
Médianes de 10 échantillons (`-benchtime=1x`) sur [`docs/audits/bench-scale-2026-09.txt`](docs/audits/bench-scale-2026-09.txt) (EVAL-09) :

| N | Fast Doubling | Matrix Exp. | FFT-Based | Chiffres décimaux |
|---|---|---|---|---|
| 100 000 | **143,2 µs ± 46 %** / 54,12 Kio | 342,8 µs ± 24 % / 382,7 Kio | 876,7 µs ± 25 % / 523,7 Kio | 20 899 |
| 1 000 000 | **3,972 ms ± 27 %** / 1,270 Mio | 8,341 ms ± 8 % / 6,150 Mio | 5,853 ms ± 17 % / 5,157 Mio | 208 988 |
| 10 000 000 | **32,28 ms ± 13 %** / 16,63 Mio | 35,23 ms ± 5 % / 84,95 Mio | 36,53 ms ± 13 % / 29,52 Mio | 2 089 877 |
| 100 000 000 | **193,2 ms ± 11 %** / 561,5 Mio | 351,4 ms ± 19 % / 1,059 Gio | 272,0 ms ± 3 % / 347,1 Mio | 20 898 764 |

Sur ce même hôte 24 fils, la référence GMP historique [`docs/audits/bench-gmp-2026-09.txt`](docs/audits/bench-gmp-2026-09.txt)
(WSL2, anciennes boucles à 3 produits, `n=5`) donnait `fast ÷ gmp` = 1,21 à F(1M) (non significatif, $p=0{,}151$)
et 0,77 à F(10M) (31,49 ms vs 41,06 ms, $p=0{,}008$), et le relevé mémoire historique
[`docs/audits/mem-baseline-2026-09.txt`](docs/audits/mem-baseline-2026-09.txt) (delta `MemStats.Sys`, base de
l'estimateur `--memory-limit`, majorant d'au plus **2,47×**) mesurait :

| N | `-algo fast` | `-algo fft` | `-algo matrix` | `-algo all` (trois calculateurs de front) |
|---|---|---|---|---|
| 1 000 000 | 9 Mo | 18 Mo | 13 Mo | 23 Mo |
| 10 000 000 | 62 Mo | 67 Mo | 141 Mo | 101 Mo |
| 100 000 000 | 617 Mo | 460 Mo | — | — |

**Choix d'algorithme** : `fast` pour l'usage général (le plus régulier sur `100K..10B`) ; `matrix`
pour la pédagogie et la validation croisée (`1M..1B`) ; `fft` — la même boucle Takahashi que `fast` avec FFT forcée
à chaque pas — pour isoler le moteur `bigfft` (`10,85 s` à `F(10B)` en WSL2) ; `gmp` (`-tags gmp`) pour disposer de la référence GNU MP.
Méthodologie, tuning et suivi de non-régression : [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md) ;
baseline du gate perf : `docs/audits/bench-baseline.txt` (rafraîchie le `2026-12-08`, `5b93e9a`).

---

## Guide d'utilisation

```text
fibcalc [flags]
```

| Flag | Raccourci | Défaut | Description |
|---|---|---|---|
| `-n` | | 100 000 000 | Indice Fibonacci. La commande nue (donc `-algo all`) prend 4,81 s et 883 Mio RSS sur l'hôte Linux 2 vCPUs ([`mem-baseline-2026-12.txt`](docs/audits/mem-baseline-2026-12.txt), `gc_cycles=0`) — ou 2,1 s et 675 Mo sur l'hôte Windows 24 fils ([`mem-baseline-2026-09.txt`](docs/audits/mem-baseline-2026-09.txt)) ; `-q` y ajoute l'écriture des 20,9 millions de chiffres. Un n dont l'estimation mémoire dépasse le tas adressable par Go (256 Tio en 64 bits, soit n au-delà d'environ 1,8·10¹³ ; 4 Gio en 32 bits) est refusé, code 4 ; `-last-digits` reste disponible. Aucun argument positionnel : `fibcalc 100` est une erreur, code 4 |
| `-algo` | | `all` | `fast`, `matrix`, `fft` ou `all` (comparaison) ; `gmp` en plus sous `-tags gmp` |
| `-calculate` | `-c` | `false` | Affiche la valeur calculée (aperçu tronqué `[:25]...[-25:]` en $O(1)$ sans `-v`, `FormatDecimalFast` sinon) |
| `-verbose` | `-v` | `false` | Affiche la valeur complète en streaming (`FormatDecimalFast` + `WriteNumberString` + `bufio` 256 Kio) |
| `-details` | `-d` | `false` | Détails de performance et métadonnées en $O(1)$ jusqu'à `10B+` sans conversion décimale (`sciFloat` + indicateurs parallèles tuilés L1) |
| `-output` | `-o` | | Écrit le résultat atomiquement dans un fichier (dédupliqué avec `-c`/`-v`/`-q`, `bufio` 256 Kio), y compris sous `-last-digits` |
| `-quiet` | `-q` | `false` | Sortie minimale (scripts) |
| `-machine` | | `false` | Sortie machine (sans ANSI ni spinner) |
| `-tui` | | `false` | Dashboard TUI interactif (métriques mémoire non-STW via `runtime/metrics`) |
| `-tui-theme` | | `dark` | Palette TUI : `dark` ou `high-contrast` |
| `-last-digits` | | `0` | Derniers K chiffres décimaux (mémoire O(K) ; `uint64` 0 alloc ≤ 19, Barrett FFT > 50 000) |
| `-memory-limit` | | | Budget mémoire (ex. `8G`, `32G`, `1T`) ; l'estimation préalable est une **borne haute** recalibrée (`~15,8 Go` à `10B`, [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)) |
| `-gc-control` | | `auto` | GC pendant le calcul : `auto` (sans `runtime.GC()` final), `aggressive` (purge finale), `disabled` |
| `-timeout` | | `5m` | Durée maximale du calcul |
| `-log-level` | | `off` | Diagnostics sur stderr : `off`, `error`, `warn`, `info`, `debug` |
| `-threshold` / `-fft-threshold` | | `0` (auto) | Seuils en bits (0 = heuristiques calibrées `16384/32768` et `220000` [64b] / `110000` [32b] ; `-1` = désactive) |
| `-strassen-threshold` | | `0` (auto) | Seuil en bits (0 = heuristique `1024` [≥4 CPU] / `2048` [<4 CPU] ; `-1` invalide, voir ci-dessous) |
| `-calibrate` / `-auto-calibrate` | | `false` | Calibration des seuils pour cet hôte (chauffe + médiane sur 3 essais entrelacés, profil v5) |
| `-calibration-profile` | | | Chemin du profil de calibration |
| `-profile-max-age` | | `168h` | Âge maximal d'un profil de calibration en cache avant recalibration |
| `-cpuprofile` / `-memprofile` | | | Profils pprof (CPU pendant le calcul, tas après) écrits dans le fichier donné |
| `-completion` | | | Script de complétion (`bash`, `zsh`, `fish`, `powershell`) |
| `-version` | `-V` | | Informations de version |

Exemples :

```bash
./fibcalc -n 10000000 -algo all -d                  # compare les trois algorithmes
./fibcalc -n 100000000 -last-digits 10 -q -machine  # → 7760546875
./fibcalc -n 1000000000 -memory-limit 8G            # validation mémoire préalable
./fibcalc -calibrate                                # calibre les seuils pour cet hôte
./fibcalc -n 10000000 -threshold -1                 # force le calcul séquentiel
./fibcalc -completion bash > fibcalc.bash           # complétion shell
```

> **`-1` désactive un seuil.** `-threshold -1` supprime toute parallélisation,
> `-fft-threshold -1` supprime le recours à la FFT. C'est la valeur que la
> calibration retient sur les hôtes où le séquentiel gagne, et elle est
> désormais acceptée telle quelle : jusqu'à l'audit 2026-09 elle était rejetée
> à la validation, si bien que le profil calibré était jeté en silence à chaque
> démarrage. `-strassen-threshold` n'admet pas `-1` : son consommateur compare
> `taille <= seuil`, donc une valeur négative forcerait Strassen en permanence
> au lieu de le désactiver.

---

## Configuration

Une variable `FIBCALC_*` n'est lue que si le flag correspondant est absent de la ligne de commande
(`internal/config/env.go:applyEnvOverrides`). Priorité générale :
**flags CLI > variables d'environnement > défauts statiques**.

> **Les trois seuils.** Un profil de calibration en cache **valide** ne remplit que les seuils que vous
> n'avez pas fixés : `--threshold`, `--fft-threshold`, `--strassen-threshold` et leurs variables
> d'environnement l'emportent sur le profil. `app.New` appelle `calibration.LoadCachedCalibration` *après*
> `ParseConfig` (`internal/app/app.go:New`), et celle-ci consulte les marqueurs posés par `ParseConfig`
> pour laisser intact ce qui a été fixé explicitement (`internal/config/thresholds.go`).
> Le profil est lu à `--calibration-profile`, ou à `~/.fibcalc_calibration.json` par défaut ; il n'est
> retenu que si `IsValid()` passe (version de profil **5**, nombre de CPU, `GOARCH`, taille de mot, clé
> heuristique SIMD) et si la config résultante valide encore. Sans profil valide,
> `ApplyAdaptiveThresholds` ne remplit que les seuils laissés à 0.
>
> Jusqu'à l'audit 2026-09, le profil écrasait les trois seuils sans condition : un `--fft-threshold`
> explicite était abandonné en silence sur toute machine ayant déjà exécuté `--calibrate`. Une passe
> fraîche de `--calibrate` / `--auto-calibrate` reste hors de cette règle : vous avez demandé une mesure,
> elle est affichée, et c'est elle qui est enregistrée et appliquée.

Liste complète : [`.env.example`](.env.example). Principales : `FIBCALC_N`, `FIBCALC_ALGO`, `FIBCALC_TIMEOUT`,
`FIBCALC_THRESHOLD`, `FIBCALC_FFT_THRESHOLD`, `FIBCALC_STRASSEN_THRESHOLD`, `FIBCALC_LAST_DIGITS`, `FIBCALC_TUI`, `FIBCALC_TUI_THEME`,
`FIBCALC_CALIBRATION_PROFILE`, `FIBCALC_PROFILE_MAX_AGE` (168h), `FIBCALC_MEMORY_LIMIT`, `FIBCALC_GC_CONTROL` et
[`NO_COLOR`](https://no-color.org/).

---

## Développement et tests

- **CI GitHub Actions** (`.github/workflows/ci.yml`, réintroduite le 2026-09-07,
  [ADR-0012](docs/adr/0012-audit-2026-09-livre-decisions.md) D1) : le gate tourne sur Ubuntu et
  Windows à chaque poussée, plus les vérifications que l'hôte de développement ne peut pas faire
  (`-tags gmp`, build 32 bits, image Docker) et un fuzzing hebdomadaire. Le gate local
  (`scripts/check.ps1` / `scripts/check.sh`) reste le chemin rapide.
- **Outils épinglés** dans [`scripts/tools.env`](scripts/tools.env) et exécutés par
  `go run <pkg>@<version>` : rien à installer, et un binaire ne peut plus périmer en silence
  contre la chaîne Go (c'est ce qui avait cassé le lint, puis `govulncheck`, `gosec` et
  `staticcheck` d'un coup).
- **Couverture** : plancher garanti **90 %** via `make coverage-check`, `check.sh`/`check.ps1` et la CI ;
  dernière mesure **93,1 %** des instructions en WSL2 et **93,3 %** sous Windows natif (2026-12-08, `go1.27.4`, 22 paquets ;
  93,3 % le 2026-12-04 sous `go1.26.1`). Le chiffre est daté, pas figé ; le plancher,
  relevé de 80 à 90 % le 2026-09-23, reste strictement bloquant. Détail, commande de re-datation et
  angles morts : [`docs/TESTING.md` § Coverage](docs/TESTING.md#coverage).
- **Golden tests immuables** : `internal/fibonacci/testdata/fibonacci_golden.json` est l'oracle de
  non-régression (étendu à F(50k/100k/200k) sous ADR-0004 §B5) — aucune mise à jour sans ADR.
- **Race detector** : exige CGO et un compilateur C. `scripts/check.sh` et `scripts/check.ps1` activent
  `-race -shuffle=on -count=1` sur les **22 paquets** — verts le 2026-12-04 (Linux) et le 2026-11-07
  (Windows). Les scripts shell sont épinglés en LF (`.gitattributes`) pour rester exécutables côté WSL.
- **Lint bloquant** : depuis l'audit 2026-09 (GATE-01), `golangci-lint` **v2** (`v2.15.0`) fait échouer
  `check.sh`/`check.ps1`, y compris quand le binaire est absent.
- **Backend GMP sous gate** : depuis 2026-07, `scripts/check.sh` compile et teste `-tags gmp -race`
  (étape 3b, **dure** quand les headers libgmp sont présents, SKIP sinon) — vert le 2026-12-04 avec
  `libgmp 6.3.0`. Validation manuelle : `go test -tags gmp -race ./internal/fibonacci/`.
- Environnement reproductible : [`.devcontainer/`](.devcontainer/devcontainer.json) (Go + CGO + libgmp +
  benchstat) ou [`Dockerfile`](Dockerfile) multi-étages.
- Décisions architecturales : [`docs/adr/`](docs/adr/) (`0001`–`0016`, plus `0000-template.md`).
  **Dernière campagne : l'audit et mise à l'échelle `F(10B)` du 2026-12-08** (112 constats,
  [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md),
  [`audit-et-bench-2026-12-08.md`](docs/audits/audit-et-bench-2026-12-08.md)), après l'audit de
  performance du 2026-12-04 (`v5.1.0`, [ADR-0015](docs/adr/0015-perf-audit-2026-12-decisions.md)),
  l'audit du 2026-11-07, le suivi d'évaluation du 2026-10-10 ([ADR-0014](docs/adr/0014-suivi-2026-10-decisions.md)),
  l'évaluation académique exécutée le 2026-09-23 ([ADR-0013](docs/adr/0013-evaluation-2026-09-decisions.md))
  et l'audit « livre » du 2026-09-07 ([ADR-0012](docs/adr/0012-audit-2026-09-livre-decisions.md)).
  Le tableau « Historique des audits et jalons » de
  [`docs/audits/HISTORY.md`](docs/audits/HISTORY.md) en porte le détail complet.

Commandes principales (équivalents `go` pour Windows sans GNU make) :

```bash
make all             # clean + build + test     (équiv. : go build ./... && go test ./...)
make test            # go test -v -race -cover ./...   (CGO + compilateur C requis)
make test-win        # go test -v -cover ./...         (Windows sans gcc, sans -race)
make lint            # golangci-lint run ./...  (v2 : 21 linters + formateur gofmt)
make coverage        # rapport HTML            (équiv. : go test ./... -coverprofile=coverage.out && go tool cover -html=coverage.out -o coverage.html)
make benchmark       # benchmarks fibonacci    (équiv. : go test -bench=. -benchmem ./internal/fibonacci/)
make bench-baseline  # rafraîchit docs/audits/bench-baseline.txt (chauffe 1x + -count=8 -benchtime=3x)
make build-pgo       # build avec PGO
make build-all       # cross-compilation linux/windows/darwin (amd64 + arm64)
make stats           # décompte canonique packages/LOC (22 paquets, 24 804 LOC prod, 38 682 LOC test)
```

Stratégie de test (table-driven, `t.Parallel()`, doubles de test, fuzzing, golden, property-based) :
[`docs/TESTING.md`](docs/TESTING.md). Portabilité (matrice OS/arch, fallbacks) :
[`docs/PORTABILITY.md`](docs/PORTABILITY.md). Build avancé (PGO, cross-compilation, Docker) :
[`docs/BUILD.md`](docs/BUILD.md).

---

## Contribution et licence

- Changements notables : [`CHANGELOG.md`](CHANGELOG.md) (format Keep-a-Changelog, SemVer — release courante : **`v5.1.0`**).
- Workflow de contribution : [`CONTRIBUTING.md`](CONTRIBUTING.md) — test rouge → fix → vert,
  validation locale complète avant chaque commit.
- Langue des documents : narratif (README, CHANGELOG, ADR, `docs/audits/`) en français, référence
  technique (`docs/*.md`, `docs/algorithms/`, `docs/architecture/`) et code en anglais —
  [`CONTRIBUTING.md`](CONTRIBUTING.md), point 4 (règle amendée le 2026-09-23, ADR-0013 D2).
- Licence : **Apache 2.0** — voir [`LICENSE`](LICENSE) ; le code dérivé de `bigfft` reste sous
  BSD-3-Clause, voir [`NOTICE`](NOTICE).

### Remerciements

Le cœur de multiplication FFT de `internal/bigfft` dérive de
[bigfft](https://github.com/remyoudompheng/bigfft) de Rémy Oudompheng (BSD-3-Clause, « Copyright (c)
2012 The Go Authors ») ; la notice amont est conservée dans `internal/bigfft/LICENSE` et
[`NOTICE`](NOTICE), l'image Docker l'embarque, et chaque fichier dérivé l'indique en en-tête.

Architecture et algorithmique inspirées de la littérature classique (Schönhage-Strassen, Strassen-Winograd,
Takahashi fast doubling) ; outillage : Go, Bubble Tea, benchstat, golangci-lint, gosec. Audits,
refactorisation et optimisation 2026 réalisés avec [Claude Fable 5](https://www.anthropic.com/news/claude-fable-5-mythos-5),
Claude Opus 4.8, Claude Opus 5 / 5.5 (Anthropic) et Gemini (Google DeepMind) : audit exhaustif 2026-07
(~40 findings, orchestration multi-agents), suivi 2026-07-07 (`v4.0.0`, gate GMP, balayage arène ×10),
audit qualité et documentation 2026-08-07 (lint et gosec à zéro), audit exhaustif 2026-09-03 (23 constats,
lint bloquant) et passe de sur-ingénierie, audit « livre » 2026-09-07 (CI, outils épinglés, `v4.1.0`),
évaluation académique 2026-09-15 / 2026-09-23 (`v5.0.0`), suivi 2026-10-10 (`internal/clock`), audit
du dépôt 2026-11-07, audit de performance et de profilage 2026-12-04 (`v5.1.0`, `PERF-00`–`PERF-15`,
`−50,49 %` geomean `sec/op`, `−77,38 %` `allocs/op`), et audit de mise à l'échelle `F(10B)` 2026-12-08
(112 constats, `−15,98 %` geomean `sec/op`, `−43,40 %` `allocs/op`, `F(10B)` certifié `5/5` contre `FibGPU`
en `8,80 s` Windows / `10,66 s` WSL2 à `gc_cycles = 0`).
