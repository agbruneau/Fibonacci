# FibCalc — Calculateur Fibonacci haute performance

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · **`CPU/` (FibCalc, ici)** · [`GPU/` (FibTitan)](../GPU/README.md) · [`Colab/` (FibColab)](../Colab/README.md) · [`Cockpit/` (FibCockpit)](../Cockpit/README.md)

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
[![Release](https://img.shields.io/github/v/tag/agbruneau/Fibonacci?style=for-the-badge&label=Release&color=2ea44f)](CHANGELOG.md)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg?style=for-the-badge&logo=apache)](LICENSE)
![Status](https://img.shields.io/badge/Status-Prototype_acad%C3%A9mique-orange?style=for-the-badge)

Ce dépôt est un **laboratoire d'expérimentation algorithmique et d'ingénierie logicielle**
(*computational sandbox*) : un bac à sable où l'on pousse un problème volontairement simple — calculer F(n) — jusqu'à ses limites, pour y expérimenter des techniques réelles et **mesurer** ce qu'elles valent.
Le nombre de Fibonacci n'est pas la finalité; c'est le banc d'essai. Il a l'avantage d'avoir une réponse exactement vérifiable, de se calculer par plusieurs algorithmes comparables entre eux, et de devenir arbitrairement coûteux quand n grandit — tout écart de conception se voit donc au chronomètre et à la mémoire, sans place pour l'opinion.

Ce qu'on y expérimente : algorithmique (Fast Doubling de Takahashi à 2 carrés, exponentiation matricielle symétrique 3 produits / 2 carrés et Strassen-Winograd, multiplication hybride FFT récursive Schönhage-Strassen sur Fermat `<= 192M` mots + NTT 4-step 3×64 bits `5-smooth` `> 192M` mots), ingénierie de performance (pooling 64 bits `largeWordPools`, arène `~2,66×` + transfert zéro-copie, transition mémoire NTT + modes Direct / Compact, allocateur bump scopé, contrôle du GC monotone sans STW, parallélisme hybride P/E-cores, PGO, auto-calibration), et méthode logicielle (Clean Architecture, tests golden et property-based, ADR, gate de qualité local). Toute affirmation chiffrée doit venir d'un artefact de mesure du dépôt; ce qui n'a pas été réexécuté est signalé comme tel. **FibCalc**, le binaire qui en sort, calcule des nombres de Fibonacci arbitrairement grands à très haute vitesse. Écrit en Go pur (`0 unsafe`) ; le plus grand indice chronométré et certifié bit-à-bit (`SHA-256` `"FIBC"` v1 `64/64`) contre `FibCPUGPU` CUDA dans le dépôt est désormais **n = 100 000 000 000 (`100B`)** en **`1m 59,78 s`** wall WSL2 (`40,39 Gio` Direct) / **`2m 35,72 s`** Compact (`28,32 Gio <= 32 Gio`) et **`2m 13,40 s`** calc Windows natif (`40,41 Gio`), avec **`10B`** ramené à **`8,13 s`** Windows / **`8,78 s`** WSL2 (`gc=0` — [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)).

### Historique

Douze campagnes d'audit et de mise à l'échelle entre mai 2026 et décembre 2026 : le détail commit par
commit est dans [`CHANGELOG.md`](CHANGELOG.md), les décisions dans
[`docs/adr/`](docs/adr/) (`0001`–`0018`), et l'index des identifiants dans
[`docs/audits/INDEX.md`](docs/audits/INDEX.md).

**État vérifié (`2026-12-29`, monorepo `v2.1.0`, Phases 1–4 `T1`–`T15` : dé-sédimentation `DoublingStepExecutor` / `fibc/scientific_words.go`, calibration ABBA `v6`, migration `pgregory.net/rapid`, noyaux ASM NTT/Garner `amd64` BMI2/ADX & `arm64` [ADR-0018](docs/adr/0018-ntt-asm-amd64-arm64.md), suites Lucas `L(N)` / `LUCC` v1 / `TitanCert v1.2` et vérification formelle `Z3`/`TLA+`/`rapid`)** dans [`agbruneau/Fibonacci`](https://github.com/agbruneau/Fibonacci) *(module Go `github.com/agbruneau/Fib/CPU`)*
(Intel Core Ultra 9 275HX 24 threads, 63,38 Gio DDR5, Windows 11 natif `go1.27.5` + WSL2 `52G` RAM, `golangci-lint v2.15.0`, `govulncheck v1.7.0`, `0 CU`, `0` swap) :
`scripts/check.ps1` et `bash scripts/check.sh` verts sur les **24 paquets** (`22` de production, **50 arêtes d'import exactes** dans `internal/arch_test.go`, `155` fichiers `.go` prod / `35 729` LOC + `4` fichiers assembleur `.s` / `3 495` LOC [`arith_amd64.s`, `arith_arm64.s`, `ntt_kernels_amd64.s`, `ntt_kernels_arm64.s`], `166` fichiers `*_test.go` / `45 975` LOC, `1 041` `func Test*`, `61` `func Benchmark*`, `7` fuzzers dont `FuzzNTTMulSqr`, `4` fichiers / `10` `rapid.Check` `pgregory.net/rapid`, `18` ADR `0001`–`0018`, **`0` `//nolint` (prod + tests)** + `17` `#nosec` locaux justifiés [`16` prod + `1` test] vérifiés par `invariants_test.go` / [`../scripts/verify_invariants.go`](../scripts/verify_invariants.go), **`0` `unsafe` en production**, **`0` instruction AVX-512 `zmm`** sur `1 354` symboles module), `-tags gmp` (parité `fib`/`lucas`/`pair`), `-tags purego -race` et `GOARCH=386` (`24/24` paquets) verts, couverture **92,0 %** (`Gate 1` `2026-12-29` `0f03fba`, plancher 90 %, `internal/fibc` **96,5 %**, `internal/oracle` **95,7–95,8 %**, `internal/bigfft` **94,4–94,5 %**), et certification croisée cryptographique `TitanCert v1.1/v1.2` (`"FIBC"` v1, `"LUCC"` v1, `BoundarySHA256`, Merkle RFC 6962 `16 MiB`, Ed25519, `M1`/`M2`, Pell, `sci` `P=1/7/15/34`) contre `GPU/` (`fibtitan`).
Relevés antérieurs : 2026-12-23 (couv. 93,9 % Win / 93,8 % WSL2, `TitanCert v1.1` `10B` contre `fibtitan --engine cuda` RTX 5080), 2026-12-17 (couv. 92,4 % Win / 92,1 % WSL2), 2026-12-08 (`ADR-0016`, `5b93e9a`, couv. 93,1 % WSL2 / 93,3 % Win), 2026-12-04 (`v5.1.0`, Linux 2 vCPUs, couv. 93,3 %), 2026-11-07 (`642e7ae`, Windows 11, couv. 94,3 %) et 2026-10-11 (`0590ab8`, couv. 96,0 %). À la racine comme dans `CPU/`, les portes locales [`scripts/check.ps1`](../scripts/check.ps1) / [`scripts/check.sh`](../scripts/check.sh) et [`CPU/scripts/check.ps1`](scripts/check.ps1) / [`CPU/scripts/check.sh`](scripts/check.sh) orchestrent la validation complète (tests `-race`, couverture, cross-build 32 bits, `golangci-lint`, `govulncheck`, interop et invariants documentaires ; backend `gmp` vérifié sous Linux/WSL2).

⚠ **Limites déclarées.** Le backend `gmp` exige les en-têtes `libgmp-dev` (vérifié sous Linux/WSL2 avec `-tags gmp` ; sauté sous Windows natif sans MinGW/WSL2). `govulncheck v1.7.0` passe sous Windows natif (`check.ps1`) comme sous WSL2 (`check.sh`) avec `0` vulnérabilité atteignable. Les cibles 32 bits compilent depuis le 2026-09-07
et leur suite complète (`24/24` paquets) passe localement sous `GOARCH=386` (revérifié le 2026-12-28), mais elles ne sont pas distribuées en binaires précompilés ([`docs/PORTABILITY.md`](docs/PORTABILITY.md) §1).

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

Dépannage : [`docs/BUILD.md` § Troubleshooting](docs/BUILD.md#troubleshooting). Décisions
d'architecture : [`docs/adr/`](docs/adr/). Chemin complet d'un
calcul : [`docs/ARCH.md`](docs/ARCH.md).

---

## Démarrage rapide

Prérequis : **Go 1.26.1+** (`go.mod` déclare `go 1.26.1`, sans directive `toolchain`). Sous Windows natif,
`-o fibcalc` produit un fichier **sans extension** que le shell refuse d'exécuter : écrire
`go build -o fibcalc.exe ./cmd/fibcalc` puis `.\fibcalc.exe`.

Le projet vit dans le dossier `CPU/` du dépôt [**`agbruneau/Fibonacci`**](../README.md), aux côtés de
[FibTitan (`GPU/`)](../GPU/README.md), [FibColab (`Colab/`)](../Colab/README.md) et [FibCockpit (`Cockpit/`)](../Cockpit/README.md). Le chemin de module Go est
`github.com/agbruneau/Fib/CPU` (aligné sur `github.com/agbruneau/Fib/{GPU,Colab,Cockpit}`).

```bash
git clone https://github.com/agbruneau/Fibonacci.git
cd Fibonacci/CPU
go build -o fibcalc ./cmd/fibcalc
./fibcalc -n 1000000 -algo fast        # 694 241 bits (la durée dépend de l'hôte, cf. Performance)
./fibcalc -n 100 -c                    # → F(100) ≈ 3.542248e+20 (69 bits)
./fibcalc -tui -n 5000000 -algo all    # dashboard TUI interactif (terminal requis)
```

Depuis la convergence 100 % binaire `"FIBC"` v1, `-c` affiche la notation scientifique exacte $O(1)$ (`internal/fibc/scientific_words.go`, sans conversion base 10) ; utilisez `-format bin -q` pour émettre la trame binaire canonique `"FIBC"` v1. `-tui` exige un terminal interactif.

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
| `all` (défaut) — **Comparaison** | Exécute tous les algorithmes disponibles | Lance `fast`, `matrix` et `fft` (plus `gmp` sous `-tags gmp`) en parallèle et vérifie leur cohérence exacte (`DefaultAlgo = "all"` dans `internal/config/config.go`) |
| `fast` — **Fast Doubling** | Θ(M(n)) — O(log n) carrés | Récurrence de **Takahashi à 2 carrés** (`takahashiCombine` parallèle en 2 passes, `ADR-0017`), 1 seul produit au bit final, préfixe pur `uint64` ; `AdaptiveStrategy` bascule en FFT Fermat au-delà de **220 000 bits** puis en **NTT 3×64 bits `5-smooth`** au-delà de **`192M` mots** (`~F(18,56B)`, modes Direct / Compact) ; arène `~2,66×` + `detachedResult` zéro-copie + `largeWordPools` |
| `matrix` — **Exponentiation matricielle** | Θ(M(n)) — O(log n) produits matriciels | Produit symétrique Fibonacci **3 produits** (`isFibSymMatrix`), carré `Q^(2^i)` réduit à **2 carrés** (`knownFibDet`, `ADR-0016`), repli Strassen-Winograd (6–7 produits) pour matrices arbitraires, partage FFT local et réutilisation bump |
| `fft` — **FFT-Based Doubling** | Θ(M(n)), M **toujours** FFT | **Pas un troisième algorithme** : `FFTBasedCalculator.CalculateCore` relance la même boucle de Takahashi via `FFTOnlyStrategy` (sans test de seuil), avec son propre `stateCache` GC-immune et le parallélisme aligné sur `fast`. Banc d'essai du chemin FFT isolé (`10,85 s` à `F(10B)` en WSL2) |
| `gmp` (tag de build `gmp`) — **GMP** | Θ(M(n)), M de GMP | Même boucle de **Takahashi à 2 carrés** (carrés parallèles via `executeParallel2`) avec échanges de pointeurs sur les entiers `mpz` de GNU MP (`ncw/gmp`) ; annulation par bit et progression préservées ; vérifié par `scripts/check.sh` étape 3b quand `libgmp-dev` est présent (`check.ps1` n'a pas d'équivalent) |

M(n) est le coût d'**une** multiplication de deux nombres de n bits, pas celui de F(n) : `math/big`
(Karatsuba [[3]](docs/REFERENCES.md#ref-3), M(n) = Θ(n^1,585) [[13]](docs/REFERENCES.md#ref-13)) sous le seuil FFT, `internal/bigfft` au-dessus.
Depuis `v5.1.0` (`PERF-13`, recalibré en [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D3 puis en `2026-12-23`), `internal/bigfft` implémente une **FFT de Schönhage-Strassen récursive** [[1]](docs/REFERENCES.md#ref-1) :
au-delà de **`704` mots** de résidu Fermat, `fermat.Mul` et `fermat.Sqr` récursent directement par FFT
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
> Le balayage ABBA (`PERF-14`, `180K/220K/260K` contre l'ancien défaut `500K`) a fixé `DefaultFFTThreshold = 220_000` bits
> et aligné `estimateFFTThresholdForHeuristic` (`internal/config/thresholds.go`) à **`220 000` bits** en
> 64 bits (**`110 000` bits** en 32 bits), sans dépendance SIMD. Sur `-algo fast` (Takahashi), la bascule
> compare ce seuil à la taille de l'**opérande courant `FK` = F(k)** à chaque tour de boucle, jamais à `n`
> ni au résultat final : la bascule commence donc à **`n = 633 790`** (`F(1 000 000)` prend désormais
> **1 étape FFT** à `347 121` bits, contre 0 avec l'ancien défaut `500 000`, d'où `−40,81 %` sur
> `FastDoubling/1M`). Sur `matrix`, le même seuil déclenche la FFT dès **`n = 841 183`** ; `fft` ne lit
> aucun seuil. Pour mesurer un seuil propre à votre hôte, utilisez `-auto-calibrate` ou `-calibrate`
> (format de profil **v6**). Mécanisme complet :
> [`docs/algorithms/FFT.md` § FFT Routing](docs/algorithms/FFT.md#fft-routing).

### Ingénierie de performance

- **Moteur hybride Fermat + NTT 3×64 bits `5-smooth` (`50B`–`100B`, [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) & [ADR-0018](docs/adr/0018-ntt-asm-amd64-arm64.md))** : Fermat FFT en place conservé jusqu'à **`192M` mots** (`~F(18,56B)`) + `takahashiCombine` parallèle en 2 passes ; au-dessus (`> 192M` mots), **NTT 4-step *Strip-Mined L2-Fused* 3 premiers 64 bits** ($P_1 = 2^{64}-2^{32}+1$ Goldilocks, $P_2 = 2^{64}-2^{40}+1$ Solinas, $P_3 = 2^{64}-241\cdot 2^{32}+1$ Montgomery) `5-smooth` ($N = r_0 \cdot 2^k$, $r_0 \in \{1, 3, 5\}$) avec CRT Garner 192 bits parallèle en 2 passes en place (`0 unsafe`), accéléré par **`20` noyaux assembleur `amd64` BMI2/ADX** (`−56,75 %` isolé / `−29,73 %` NTT bout en bout, `0 zmm`, dispatch runtime `x/sys/cpu`) et parité **`arm64`** (`9` noyaux `arith_arm64.s` + `20` noyaux `ntt_kernels_arm64.s`, repli `-tags purego`). Transition mémoire propre (`DiscardBumpAllocator` + `PurgeLargeWordPools()` + `releaseArenaBeforeGiantFinal`) et deux modes finaux : **Direct** (défaut ou `--memory-limit >= 48G`, `~40,4 Gio` à `100B`) et **Compact** (Karatsuba 1 niveau demi-taille `N/2`, automatique si `0 < --memory-limit < 48 GiB`, `28,32 Gio` à `100B` sous `44G`).
- **Pooling 64 bits, arène `~2,66×` et transfert zéro-copie ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D1/D2)** : pools de pointeurs dans `bigfft` (0 boxing SA6002, étendus jusqu'à `k=18`), recycleur 64 bits `largeWordPools` (20 classes quart d'octave `20M..512M` mots, `New: nil`) + `ReserveLargeWordCap` ; `CalculationArena` réduite à `~2,66 * wordsNeeded` avec résultat final `i == 0` détaché sans copie (`detachedResult`), et `stateCache` GC-immune borné via `(*BumpAllocator).Cap()`.
- **Allocateur bump O(1) scopé** : 4 paliers (`4K/64K/1M/16M`), `ba.save/restore`, découpage 3 indices `[lo:hi:hi]`, `EstimateTransformBumpCapacity` et `PolyFromIntPooled`.
- **GC monotone sans pauses STW et budget par morceaux `10B..100B`** : `GCController` (`runtime/metrics`, hausse monotone `gcAppliedLimit`, idempotence `begun`) assure `gc_cycles = 0` sur `1M..10B` sans `GOMEMLIMIT` manuel. `EstimateMemoryUsage` en 2 régimes séquentiels à enveloppe monotone (genou `NTTBudgetKneeBytes = 1536 MiB` aligné sur `192M` mots / `~F(18,56B)`, pente asymptotique `4×` bornant le mode Compact, [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)) préserve `15,81 GiB` à `10B` et prévoit **`28,26 GiB`** à `50B` et **`37,51 GiB`** à `100B` (sous le Direct mesuré `40,39 GiB`).
- **Parallélisme hybride P/E-cores ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D3)** : `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads), work-stealing atomique lock-free `parallelSteal`, `prepareTransformInput`/`IntTo` parallèles, fenêtre outer-parallel `(1M, 4M]` bits, `//go:noescape`.
- **Cache LRU de transformées FFT ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D5)** : clé `hash/maphash` à séparation de domaine incluant `p.M` et les longueurs de tranches (`0 alloc/op`, `REV-14`), plafonné à `512 MiB` (`FFTCacheMaxBytesCap`), copie hors verrou et partage local `localFFTCache` sur `matrix`.
- **Formatage binaire `FIBC` v1 optimisé et notation scientifique $O(1)$ ([ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) D4 / [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D5)** : zéro conversion base 10 sur les résultats Fibonacci ; `-format bin` émet le format binaire canonique `FIBC` v1 (`internal/fibc`, tampons poolés `4 KiB` pour petits entiers et `256 KiB` pour grands flux, déroulés `4×` via `binary.LittleEndian.PutUint64`, `0 unsafe`), `-format sci` / `-d` calcule la notation scientifique exacte en $O(1)$ (`1..34` chiffres significatifs, arrondi half-to-even, zéro `float64`), et `-o` écrit atomiquement.
- **Auto-calibration** (`-calibrate` / `-auto-calibrate`) stabilisée par chauffe + médiane sur 3 essais entrelacés (contournant `TransformCache` via `bigfft.MulUncached` pour mesurer la FFT à froid), profil **v6** aligné `GOMAXPROCS(0)` ([`docs/CALIBRATION.md`](docs/CALIBRATION.md)).
- **PGO** : `make build-pgo` (profil `cmd/fibcalc/default.pgo` régénéré le `2026-12-23` pour `github.com/agbruneau/Fib/CPU`, `72 226` octets).
- **Mode listes et plages (`-list`, `-range`)** : calcul en streaming de `0..N`, `A..B` (1 seul Fast Doubling initial + additions binaires en place sur 2 tampons roulants, $O(B)$ RAM, 0 alloc/terme) ou d'indices arbitraires `n1,n2,...` en formats `none`, `bin` (`FIBC` v1) ou `sci`.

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
| `internal/bigfft` | Schönhage-Strassen sur anneaux de Fermat (`<= 192M` mots), NTT 3×64 bits `5-smooth` 4-step (`> 192M` mots), bump allocator, cache LRU |
| `internal/orchestration` | Exécution concurrente (`errgroup`), agrégation, sélection des calculateurs |
| `internal/calibration` | Calibration adaptative au matériel, micro-benchmarks, profils |
| `internal/cli` / `internal/tui` | Couches de présentation (`ProgressReporter` / `ResultPresenter` partagés) ; sous-package `cli/completion` (génération complétion shell) |
| `internal/config` | Parsing flags + variables d'environnement, estimation des seuils |
| `internal/fibc` | Codec binaire canonique `"FIBC"` v1 et `"LUCC"` v1 (trames Lucas et flux bi-trames `pair`), `BoundarySHA256` / `LucasBoundarySHA256`, arbre de Merkle RFC 6962 en streaming, `sci61`, notation scientifique $O(1)$ (`scientific_words.go`) et réduction Montgomery 64 bits (feuille pure, `0 unsafe`) |
| `internal/oracle` | Oracle cryptographique compatible `GPU/` : `ExactBitlen` / `ExactBitlenLucas` 128 bits, `IsPrime64` Sinclair-7, 42 `ForbiddenPrimes`, défis CSPRNG 63 bits, `FastDoublingModUint64` / `FastDoublingLucasModUint64`, identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$, Binet 832 bits, `TitanCert v1/v1.1/v1.2`, Ed25519 `FIBTITAN-SIG-V1`, `CompareCerts` v1.2 (feuille pure, `0` dep) |
| `internal/progress` | Pattern observer (chemin de production : `Freeze`) |
| `internal/{apperrors,clock,format,metrics,ui,testutil}` | Packages de support (feuilles) ; `clock` chronomètre calculs et calibration via `GetSystemTimePreciseAsFileTime` sous Windows (`100 ns`, `0 unsafe`) |
| `test/e2e` | Tests bout-en-bout du binaire CLI (hors `internal/`) |

## Performance

### Relevé `2026-12-15` (`f9316d9`) — Mise à l'échelle `100M..100B` hybride Fermat + NTT 3×64b ([ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md))

Mesuré séquentiellement sans contention sur le commit `f9316d9` (`0 CU`, `0` swap, Intel Core Ultra 9 275HX 24C/24T, 63,38 Gio DDR5, WSL2 `52G` RAM `go1.26.1` et Windows 11 natif `go1.27.5` post-`wsl --shutdown`), avec parité cryptographique `"FIBC"` v1 `SHA-256` **64/64 exacte** contre `FibCPUGPU` CUDA sur `1B`, `10B`, `50B` et `100B` :

| Jalon ($N$) | Mode | WSL2 `calc` / `wall` (`bin`) | WSL2 `VmHWM` | Win `calc` / `wall` | Win `PeakWS` | `SHA-256[:12]` (`"FIBC"` v1) |
|---:|---|---:|---:|---:|---:|---|
| `100M` | Fermat (`gc=0`) | `81 ms` / `0,11 s` | `0,11 Gio` | `69 ms` / `111 ms` | `0,14 Gio` | `db66424f296e` |
| `1B` | Fermat (`gc=0`) | `836 ms` / `0,89 s` (`bin 939 ms`) | `1,22 Gio` | `718 ms` / `771 ms` | `1,24 Gio` | `c084099bdc04` |
| `10B` | Fermat (`gc=0`) | **`8,781 s`** / `8,96 s` (`bin 9,97 s`) | `10,51 Gio` | **`8,130 s`** / `8,46 s` | `9,81 Gio` | `725499faec5b` |
| `50B` | NTT Direct | `59,572 s` / **`58,36 s`** | `23,27 Gio` | `1m 02,65 s` / `62,78 s` | `20,22 Gio` | `684aaf382834` |
| `50B` | NTT Compact (`36G`) | `1m 15,36 s` / `1m 13,65 s` | `15,77 Gio` | — | — | `684aaf382834` |
| **`100B`** | **NTT Direct** | `2m 00,55 s` / **`1m 59,78 s`** (`2129 %` CPU) | **`40,39 Gio`** | **`2m 13,40 s`** / `133,69 s` | **`40,41 Gio`** | **`a958718e6c54`** |
| **`100B`** | **NTT Compact (`44G`)** | `2m 40,42 s` / **`2m 35,72 s`** | **`28,32 Gio`** | — | — | **`a958718e6c54`** |
| `100B` | NTT Compact (`40G`) | `2m 38,65 s` / `2m 34,89 s` | `31,37 Gio` | — | — | `a958718e6c54` |

*(Avant [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) : `10B` prenait `13,56 s` en flux `"FIBC"` v1 et `10,66 s` calc WSL2 / `8,80 s` Win ; `50B` et `100B` étaient impossibles sur Fermat pur avec OOM > `128 Gio`.)*

### Relevé `2026-12-08` (`5b93e9a`, Intel Core Ultra 9 275HX 24 threads, `100K..10B`)

Baseline de non-régression rafraîchie [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt)
(`go1.27.4 linux/amd64`, `GOMAXPROCS=24`, commit `5b93e9a` + PGO régénéré, passe de chauffe `1x` + `-count=8 -benchtime=3x`) :
geomean **`1,829 ms`** (`−15,98 %` vs `a3e9b13`), **`369,4 allocs/op`** (`−43,40 %`) — `FastDoubling` `82,41 µs` (`100K`), `1,828 ms` (`1M`), `10,84 ms` (`10M`) ; `MatrixExp` `214,6 µs`, `3,155 ms`, `16,74 ms` (`−35,19 %`) ; `FFTBased` `497,6 µs`, `2,217 ms`, `11,23 ms`.

**CLI PGO `1M..10B` sans `GOMEMLIMIT` manuel et comparatif local `FibGPU` (`0 CU`, [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)) :**

| N | `win-fast -d` (Go) | `wsl-fast -d` (Go) | RSS max WSL2 (`gc`) | `wsl-gmp -d` (C) | `FibGPU cpu-flint` (`T=8`) | `FibGPU cuda-ntt` (RTX 5080) | Chiffres décimaux |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 000 000 | **2,60 ms** | 3,00 ms *(−7,2 %)* | 10,7 MiB (`0`) | 1,62 ms | 1,67 ms | 164,22 ms | 208 988 |
| 10 000 000 | **13,31 ms** | 14,74 ms *(−25,6 %)* | 28,3 MiB (`0`) | 18,08 ms | 6,64 ms | 161,34 ms | 2 089 877 |
| 100 000 000 | **72,39 ms** | 86,04 ms *(−32,4 %)* | 160,0 MiB (`0`) | 270,32 ms | 49,45 ms | 161,14 ms | 20 898 764 |
| 1 000 000 000 | **789,80 ms** | 885,88 ms *(−38,7 %)* | 1 544,4 MiB (`0`) | 3 147,92 ms | 500,50 ms | 234,35 ms | 208 987 640 |
| 10 000 000 000 | **8 795,32 ms** | 10 662,10 ms *(−27,1 %)* | **10 887,2 MiB** (`0`) | 36 803,11 ms | 6 572,83 ms | 1 045,08 ms | 2 089 876 403 |

À `10B`, `win-fast` (`8,80 s`, `10,90 GiB`, `gc=0`) tourne à **`1,34×`** de `cpu-flint (T=8)` et **`4,18×` plus vite** que `wsl-gmp` ; les 5 tailles `1M..10B` passent la certification croisée SHA-256 `"FIBC"` v1 avec `FibGPU`.

### Relevé historique `v5.1.0` (`2026-12-04`, linux/amd64, 2 vCPUs)

Baseline de non-régression historique (`ADR-0015 D7`, `go1.26.1 linux/amd64`, Intel Xeon 2,30 GHz, `GOMAXPROCS=2`, commit `d861483` + profil PGO
régénéré, passe de chauffe `1x` écartée puis `-count=8 -benchtime=3x`, `100M` : `-count=5 -benchtime=1x`).

Comparaison `benchstat` contre `base-v0.txt` (avant campagne `PERF-00`–`PERF-15`, mêmes hôte et protocole) :
geomean **`−50,49 %` en `sec/op`** (`18,28 ms → 9,051 ms`, 9/9 gains significatifs à $p \le 0{,}001$),
**`−71,80 %` en `B/op`** (`1,373 Mio → 396,4 Kio`) et **`−77,38 %` en `allocs/op`** (`1 505 → 340,4`).

| N | Fast Doubling (`bench-baseline.txt` / `scale`) | Matrix Exp. | FFT-Based | Chiffres décimaux |
|---|---|---|---|---|
| 100 000 | **493,8 µs** (−43,42 %) / 10,65 Kio *(scale : 373,7 µs)* | 1,052 ms (−30,89 %) / 72,99 Kio | 1,605 ms (−50,97 %) / 65,35 Kio | 20 899 |
| 1 000 000 | **5,885 ms** (−60,31 %) / 113,1 Kio *(scale : 6,236 ms)* | 21,57 ms (−54,13 %) / 1,821 Mio | 7,540 ms (−59,18 %) / 1,232 Mio | 208 988 |
| 10 000 000 | **58,99 ms** (−49,70 %) / 1 010,2 Kio, 510 allocs | 143,0 ms (−50,49 %) / 15,88 Mio | 60,57 ms (−49,62 %) / 1,065 Mio | 2 089 877 |
| 100 000 000 *(scale `n=5`)* | 881,2 ms / 425,2 Mio, 2 142 allocs | 2,905 s / 883,3 Mio | **825,7 ms** / 418,1 Mio, 3 232 allocs | 20 898 764 |

Pour rejouer `benchstat` sur la baseline active :
`go run golang.org/x/perf/cmd/benchstat@v0.0.0-20260825160852-19be9d8e6c70 docs/audits/bench-baseline.txt`.

**Positionnement GMP (`v5.1.0`).**
Sur le même hôte (`go1.26.1 linux/amd64`, 2 vCPUs, `libgmp 6.3.0`, 8 échantillons × `-benchtime=3x`),
`GMPCalculator` (boucle Takahashi sur `ncw/gmp`, `PERF-11`) atteint **`3,730 ms`** à F(1M) et **`53,43 ms`**
à F(10M) (`18 allocs/op` Go ; libgmp alloue ses membres hors tas Go). `FastDoubling` en Go pur
(`FFTThreshold=220_000`) mesure **`6,007 ms`** à F(1M) (`fast ÷ gmp = 1,61`, $p=0{,}000$) et **`60,30 ms`**
à F(10M), soit à **1,13×** de GMP C/assembleur (`+12,85 %`, $p=0{,}000$). Un prototype CGO direct
`C.mpz_fib_ui` a été mesuré à `3,272 ms` @ 1M / `47,749 ms` @ 10M mais écarté au profit de `ncw/gmp`
pour préserver l'annulation par bit, la progression et la compatibilité `golangci-lint --build-tags=gmp`
([`GMP.md` § Performance](docs/algorithms/GMP.md#performance)).

**CLI PGO et empreinte résidente (`v5.1.0`).**
Un processus neuf par ligne, binaire compilé avec `-pgo=auto` (`cmd/fibcalc/default.pgo`, vérification
ABBA `-pgo=off` vs `-pgo=auto` : **−3,02 %** geomean CLI, 0 régression), heuristiques par défaut
(`Parallelism=16384 bits, FFT=220000 bits`) :

| Commande (`fibcalc -n <N> ...`) | N = 10 000 000 | N = 100 000 000 | Notes vérifiées |
|---|---|---|---|
| `-algo fast` (nu) | **0,081 s** / 24,1 Mio RSS | **0,882 s** / 203,4 Mio RSS | Calcul + résumé binaire seul |
| `-algo fast -d` (sans `-c`) | **0,088 s** / 24,7 Mio RSS | **0,892 s** / 203,7 Mio RSS | Métadonnées en $O(1)$ (`FormatScientific128`, `+7–10 ms` vs nu) |
| `-algo fast -d -o out.txt` | **0,759 s** / 129,7 Mio RSS | **18,881 s** / 1 530,2 Mio RSS | Relevé historique `v5.1.0` (pré-convergence `"FIBC"` v1 ; ancien moteur décimal retiré depuis) |
| `-algo fast -q > q.txt` | **0,774 s** / 124,4 Mio RSS | **16,541 s** / 1 525,2 Mio RSS | Relevé historique `v5.1.0` (pré-convergence `"FIBC"` v1 ; `-format bin -q` émet aujourd'hui du `"FIBC"` v1) |
| `--algo all -log-level debug` | **0,321 s** / 91,0 Mio RSS | **4,811 s** / 883,1 Mio RSS | **`gc_cycles=0`** sur les 3 algorithmes (zéro GC d'urgence) |

### Relevés historiques (`v5.0.0`, 2026-09, autre hôte — Windows 11, 24 fils)

Conservés pour mémoire ; autre CPU (Intel Core Ultra 9 275HX, 24 fils), autre OS (Windows 11) et autre
version Go (`go1.27.0`), donc **non comparables directement** au relevé Linux 2 vCPUs ci-dessus.
Médianes de 10 échantillons (`-benchtime=1x`, EVAL-09) :

| N | Fast Doubling | Matrix Exp. | FFT-Based | Chiffres décimaux |
|---|---|---|---|---|
| 100 000 | **143,2 µs ± 46 %** / 54,12 Kio | 342,8 µs ± 24 % / 382,7 Kio | 876,7 µs ± 25 % / 523,7 Kio | 20 899 |
| 1 000 000 | **3,972 ms ± 27 %** / 1,270 Mio | 8,341 ms ± 8 % / 6,150 Mio | 5,853 ms ± 17 % / 5,157 Mio | 208 988 |
| 10 000 000 | **32,28 ms ± 13 %** / 16,63 Mio | 35,23 ms ± 5 % / 84,95 Mio | 36,53 ms ± 13 % / 29,52 Mio | 2 089 877 |
| 100 000 000 | **193,2 ms ± 11 %** / 561,5 Mio | 351,4 ms ± 19 % / 1,059 Gio | 272,0 ms ± 3 % / 347,1 Mio | 20 898 764 |

Sur ce même hôte 24 fils, la référence GMP historique
(WSL2, anciennes boucles à 3 produits, `n=5`) donnait `fast ÷ gmp` = 1,21 à F(1M) (non significatif, $p=0{,}151$)
et 0,77 à F(10M) (31,49 ms vs 41,06 ms, $p=0{,}008$), et le relevé mémoire historique
(delta `MemStats.Sys`, base de
l'estimateur `--memory-limit`, majorant d'au plus **2,47×**) mesurait :

| N | `-algo fast` | `-algo fft` | `-algo matrix` | `-algo all` (trois calculateurs de front) |
|---|---|---|---|---|
| 1 000 000 | 9 Mo | 18 Mo | 13 Mo | 23 Mo |
| 10 000 000 | 62 Mo | 67 Mo | 141 Mo | 101 Mo |
| 100 000 000 | 617 Mo | 460 Mo | — | — |

**Choix d'algorithme** : `fast` pour l'usage général (`100K..100B`, basculage hybride Fermat `<= 192M` mots → NTT 3×64 bits `> 192M` mots) ; `matrix`
pour la pédagogie et la validation croisée (`1M..1B`) ; `fft` — la même boucle Takahashi que `fast` avec FFT forcée
à chaque pas — pour isoler le moteur `bigfft` ; `gmp` (`-tags gmp`) pour disposer de la référence GNU MP.
Méthodologie, tuning et suivi de non-régression : [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md) ;
baseline du gate perf : [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt) (rafraîchie le `2026-12-23`, `go1.27.5` : geomean `1,825 ms`, `680,8 KiB`, `216,1 allocs/op`, soit **`−41,51 %` d'allocations** vs `5b93e9a`).

---

## Guide d'utilisation

```text
fibcalc [flags]
```

| Flag | Raccourci | Défaut | Description |
|---|---|---|---|
| `-n` | | 100 000 000 | Indice Fibonacci décimal strict (`0` ou `[1-9][0-9]*`, rejette `010`, `0x10`, `+5`, espaces, `1_000`, `1e9`). Un n dont l'estimation mémoire dépasse la RAM disponible de l'hôte (par défaut sans `-memory-limit`) ou le tas adressable par Go (`256 Tio` en 64 bits, soit n au-delà d'environ `1,08·10¹⁵` avec le budget par morceaux ADR-0017 ; `4 Gio` en 32 bits) est refusé avant allocation, code 4. Aucun argument positionnel : `fibcalc 100` est une erreur, code 4 |
| `-algo` | | `all` | `fast`, `matrix`, `fft` ou `all` (comparaison) ; `gmp` en plus sous `-tags gmp` |
| `-sequence` | | `fib` | Suite cible : `fib` ($F(N)$, défaut), `lucas` ($L(N)$, `LUCC` v1) ou `pair` ($F(N)$ et $L(N)$, flux bi-trames `FIBC` v1 + `LUCC` v1) sur les 4 moteurs (`fast`, `matrix`, `fft`, `gmp`) |
| `-format` | | `none` | Format de sortie : `none` (résumé standard), `bin` (flux binaire canonique `FIBC` v1 / `LUCC` v1) ou `sci` (notation scientifique $O(1)$) |
| `-precision` | | `7` | Nombre de chiffres significatifs en notation scientifique (`1..34`, arrondi half-to-even) |
| `-list` | | | Liste Fibonacci : `N` (`0..N`), `A..B` (plage contiguë) ou `n1,n2,...` (indices arbitraires) |
| `-range` | | | Plage Fibonacci contiguë inclusive `A..B` (mutuellement exclusif avec `-list`) |
| `-calculate` | `-c` | `false` | Affiche la valeur calculée en notation scientifique $O(1)$ (sans conversion base 10) |
| `-verbose` | `-v` | `false` | Affiche la sortie détaillée de la valeur calculée (notation scientifique $O(1)$) |
| `-details` | `-d` | `false` | Détails de performance et métadonnées en $O(1)$ jusqu'à `10B+` sans conversion décimale |
| `-output` | `-o` | | Écrit le résultat atomiquement dans un fichier (`FIBC` v1 sous `-format bin`, scientifique sinon) |
| `-quiet` | `-q` | `false` | Sortie minimale (scripts ; flux brut sous `-format bin` ou `-format sci`) |
| `-machine` | | `false` | Sortie machine (sans ANSI ni spinner) |
| `-progress-stderr` | | `false` | Progression machine-parseable `[worker]` sur `stderr` (`N >= 1M`, compatible `-machine`/`-q`) |
| `-tui` | | `false` | Dashboard TUI interactif (métriques mémoire non-STW via `runtime/metrics`) |
| `-tui-theme` | | `dark` | Palette TUI : `dark` ou `high-contrast` |
| `-memory-limit` | | | Budget mémoire (ex. `8G`, `36G`, `44G`, `1T`) ; estimation en 2 régimes alignée sur `1536 MiB` (`15,81 GiB` à `10B`, `28,26 GiB` à `50B`, `37,51 GiB` à `100B`) ; `0 < limite < 48 GiB` active automatiquement le mode NTT **Compact** (`[38G, 47G]` à `100B` → `<= 31,4 Gio`, [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)) |
| `-gc-control` | | `auto` | GC pendant le calcul : `auto` (sans `runtime.GC()` final), `aggressive` (purge finale), `disabled` |
| `-timeout` | | `5m` | Durée maximale du calcul |
| `-log-level` | | `off` | Diagnostics sur stderr : `off`, `error`, `warn`, `info`, `debug` |
| `-threshold` / `-fft-threshold` | | `0` (auto) | Seuils en bits (0 = heuristiques calibrées `16384/32768` et `220000` [64b] / `110000` [32b] ; `-1` = désactive) |
| `-strassen-threshold` | | `0` (auto) | Seuil en bits (0 = heuristique `1024` [≥4 CPU] / `2048` [<4 CPU] ; `-1` invalide, voir ci-dessous) |
| `-calibrate` / `-auto-calibrate` | | `false` | Calibration des seuils pour cet hôte (chauffe + médiane sur 3 essais entrelacés, profil v6) |
| `-calibration-profile` | | | Chemin du profil de calibration |
| `-profile-max-age` | | `168h` | Âge maximal d'un profil de calibration en cache avant recalibration |
| `-cpuprofile` / `-memprofile` | | | Profils pprof (CPU pendant le calcul, tas après) écrits dans le fichier donné |
| `-cert-out` | | | Écrit une attestation cryptographique `TitanCert v1.1` (`fib`) ou `TitanCert v1.2` (`lucas`/`pair`, séparation stricte des clés et identité de Pell) compatible `GPU/` (`fibtitan`) |
| `-merkle-chunk` | | `16M` (si `-cert-out`) | Taille de bloc Merkle RFC 6962 (`0` désactive ; puissance de 2 dans `1M..64M`) |
| `-challenge-primes` | | `16` | Nombre de nombres premiers de défi CSPRNG 63 bits (`16..32`) |
| `-sign-key` | | | Clé privée Ed25519 (permissions `0600` sous POSIX) pour signer `TitanCert v1.1/v1.2` (`FIBTITAN-SIG-V1`) |
| `-verify` | | | Vérifie un fichier `.fibc` / `.lucc` / bi-trames `pair` (`VERIFIED_END_TO_END`) ou `.cert.json` `v1/v1.1/v1.2` (`CERT_CONSISTENT_NOT_E2E_PROOF`) |
| `-merkle-root` / `-verify-pubkey` / `-require-ed25519` | | | Contrôles optionnels de racine Merkle RFC 6962 et de signature Ed25519 pour `-verify` / `-compare-cert` |
| `-compare-cert` | | | Compare le certificat généré ou vérifié contre un certificat externe (`GPU/` `fibtitan`), code de sortie `3` en cas de divergence |
| `-completion` | | | Script de complétion (`bash`, `zsh`, `fish`, `powershell`) |
| `-version` | `-V` | | Informations de version |

Exemples :

```bash
./fibcalc -n 10000000 -algo all -d                  # compare les trois algorithmes
./fibcalc -n 100 -algo fast -format bin -q > f100.fibc  # trame binaire FIBC v1
./fibcalc -n 93 -algo fast -sequence lucas -format bin -q > l93.lucc  # trame binaire LUCC v1
./fibcalc -n 1000 -algo all -sequence pair -cert-out p1000.cert.json  # attestation TitanCert v1.2 (F(N) + L(N))
./fibcalc -list 0..10000 -format sci -precision 7 -q    # liste en notation scientifique O(1)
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
> retenu que si `IsValid()` passe (version de profil **6**, nombre de CPU, `GOARCH`, taille de mot, clé
> heuristique SIMD) et si la config résultante valide encore. Sans profil valide,
> `ApplyAdaptiveThresholds` ne remplit que les seuils laissés à 0.
>
> Jusqu'à l'audit 2026-09, le profil écrasait les trois seuils sans condition : un `--fft-threshold`
> explicite était abandonné en silence sur toute machine ayant déjà exécuté `--calibrate`. Une passe
> fraîche de `--calibrate` / `--auto-calibrate` reste hors de cette règle : vous avez demandé une mesure,
> elle est affichée, et c'est elle qui est enregistrée et appliquée.

Liste complète : [`.env.example`](.env.example) (`27` variables `FIBCALC_*`). Principales : `FIBCALC_N`, `FIBCALC_ALGO`, `FIBCALC_SEQUENCE`, `FIBCALC_TIMEOUT`,
`FIBCALC_THRESHOLD`, `FIBCALC_FFT_THRESHOLD`, `FIBCALC_STRASSEN_THRESHOLD`, `FIBCALC_FORMAT`, `FIBCALC_PRECISION`, `FIBCALC_LIST`, `FIBCALC_RANGE`, `FIBCALC_PROGRESS_STDERR`, `FIBCALC_TUI`, `FIBCALC_TUI_THEME`,
`FIBCALC_CALIBRATION_PROFILE`, `FIBCALC_PROFILE_MAX_AGE` (168h), `FIBCALC_MEMORY_LIMIT`, `FIBCALC_GC_CONTROL` et
[`NO_COLOR`](https://no-color.org/).

---

## Développement et tests

- **Portes qualité locales déterministes** : la porte locale ([`scripts/check.ps1`](scripts/check.ps1) / [`scripts/check.sh`](scripts/check.sh), orchestrée à la racine par [`../scripts/check.ps1`](../scripts/check.ps1), [`../scripts/check.sh`](../scripts/check.sh) et [`../Makefile`](../Makefile)) exécute compilation, `go vet`, tests `-race -shuffle=on`, `-tags gmp` (si `gmp.h` présent), `golangci-lint`, plancher de couverture `>= 90 %`, `govulncheck` et contrôle croisé [`../scripts/test-interop.ps1`](../scripts/test-interop.ps1) / [`../scripts/test-interop.sh`](../scripts/test-interop.sh) *(les anciens workflows `.github/workflows/ci.yml` et `release.yml`, réintroduits le 2026-09-07 sous [ADR-0012](docs/adr/0012-audit-2026-09-livre-decisions.md) D1, ont été retirés dans `e4603dc`)*.
- **Outils épinglés** dans [`scripts/tools.env`](scripts/tools.env) et exécutés par
  `go run <pkg>@<version>` : rien à installer, et un binaire ne peut plus périmer en silence
  contre la chaîne Go (c'est ce qui avait cassé le lint, puis `govulncheck`, `gosec` et
  `staticcheck` d'un coup).
- **Suite de tests et fuzzing** : `166` fichiers `*_test.go` (`45 975` LOC), **`1 041` `func Test*`**, **`61` `func Benchmark*`**, **`7` cibles fuzz** (`FuzzMul`, `FuzzSqr`, `FuzzNTTMulSqr`, `FuzzFastDoublingConsistency`, `FuzzFFTBasedConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity`), `4` fichiers / `10` propriétés `rapid.Check` (`pgregory.net/rapid`) et `26` vecteurs golden (`N <= 200 000`).
- **Couverture** : plancher garanti **90 %** via `make coverage-check` et `check.sh`/`check.ps1` ;
  dernière mesure **92,0 %** des instructions (`Gate 1` `2026-12-29` `0f03fba`, `go1.27.5`, **24 paquets / 50 arêtes**, `internal/fibc` **96,5 %**, `internal/oracle` **95,7–95,8 %**, `internal/bigfft` **94,4–94,5 %**). Le chiffre est daté, pas figé ; le plancher,
  relevé de 80 à 90 % le 2026-09-23, reste strictement bloquant. Détail, commande de re-datation et
  angles morts : [`docs/TESTING.md` § Coverage](docs/TESTING.md#coverage).
- **Golden tests immuables** : `internal/fibonacci/testdata/fibonacci_golden.json` est l'oracle de
  non-régression (étendu à F(50k/100k/200k) sous ADR-0004 §B5) — aucune mise à jour sans ADR.
- **Race detector** : exige CGO et un compilateur C. `scripts/check.sh` et `scripts/check.ps1` activent
  `-race -shuffle=on -count=1` sur les **24 paquets** — verts sous Linux et Windows. Les scripts shell sont épinglés en LF (`.gitattributes`) pour rester exécutables côté WSL.
- **Lint bloquant** : depuis l'audit 2026-09 (GATE-01), `golangci-lint` **v2** (`v2.15.0`) fait échouer
  `check.sh`/`check.ps1`, y compris quand le binaire est absent.
- **Backend GMP sous gate** : depuis 2026-07, `scripts/check.sh` compile et teste `-tags gmp -race`
  (étape 3b, **dure** quand les headers libgmp sont présents, SKIP sinon) — vert le 2026-12-04 avec
  `libgmp 6.3.0`. Validation manuelle : `go test -tags gmp -race ./internal/fibonacci/`.
- **Image Docker multi-arch reproductible ([`Dockerfile`](Dockerfile))** : compilation croisée native `FROM --platform=$BUILDPLATFORM` (base `golang:1.26-bookworm` et runtime `distroless/base-debian12` épinglés par digest d'index OCI multi-arch), **zéro `apt-get`**, build statique déterministe (`CGO_ENABLED=0 -pgo=auto -trimpath -buildvcs=false`), embarquement de `LICENSE` et `NOTICE`, et parité des `3` symboles `-X` avec [`Makefile`](Makefile) verrouillée par `DockerfileMakefileLdflagsParity` (`STR-02` dans `internal/invariants_test.go`). Exemple de build reproductible dérivé de `SOURCE_DATE_EPOCH` :
  ```bash
  SOURCE_DATE_EPOCH="$(git log -1 --pretty=%ct)"
  BUILD_DATE="$(date -u -d "@${SOURCE_DATE_EPOCH}" +%Y-%m-%dT%H:%M:%SZ)"
  docker buildx build --platform linux/amd64,linux/arm64 \
    --build-arg VERSION="$(git describe --tags --always --dirty)" \
    --build-arg COMMIT="$(git rev-parse --short HEAD)" \
    --build-arg BUILD_DATE="${BUILD_DATE}" \
    -t fibcalc:local .
  ```
- **Note historique — Provenance SLSA v1 Build L2** : le workflow `.github/workflows/release.yml` ayant été retiré dans `e4603dc`, aucune publication d'attestation SLSA automatisée n'est active ; les éventuelles archives déjà publiées sur `agbruneau/Fibonacci` demeurent vérifiables par `gh attestation verify <archive> --repo agbruneau/Fibonacci`.
- Environnement de développement : [`.devcontainer/`](.devcontainer/devcontainer.json) (Go + CGO + libgmp +
  benchstat).
- Décisions architecturales : [`docs/adr/`](docs/adr/) (`0001`–`0018`, plus `0000-template.md`).
  **Dernière campagne : noyaux assembleur NTT 3×64 bits & Garner 192 bits `amd64` BMI2/ADX et parité `arm64` du 2026-12-28**
  ([ADR-0018](docs/adr/0018-ntt-asm-amd64-arm64.md)), après la mise à l'échelle `F(50B)`/`F(100B)` par moteur hybride Fermat + NTT 3×64 bits `5-smooth` du 2026-12-15
  ([ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)), l'audit `F(10B)` du 2026-12-08 (112 constats,
  [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)), l'audit de
  performance du 2026-12-04 (`v5.1.0`, [ADR-0015](docs/adr/0015-perf-audit-2026-12-decisions.md)),
  l'audit du 2026-11-07, le suivi d'évaluation du 2026-10-10 ([ADR-0014](docs/adr/0014-suivi-2026-10-decisions.md)),
  l'évaluation académique exécutée le 2026-09-23 ([ADR-0013](docs/adr/0013-evaluation-2026-09-decisions.md))
  et l'audit « livre » du 2026-09-07 ([ADR-0012](docs/adr/0012-audit-2026-09-livre-decisions.md)).
  Le détail chronologique figure dans [`CHANGELOG.md`](CHANGELOG.md) et l'index des identifiants dans [`docs/audits/INDEX.md`](docs/audits/INDEX.md).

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
make stats           # décompte canonique packages/LOC (24 paquets [22 prod], 155 fichiers .go / 35 729 LOC prod + 4 .s / 3 495 LOC, 166 fichiers / 45 975 LOC test)
```

Stratégie de test (table-driven, `t.Parallel()`, doubles de test, fuzzing, golden, property-based) :
[`docs/TESTING.md`](docs/TESTING.md). Portabilité (matrice OS/arch, fallbacks) :
[`docs/PORTABILITY.md`](docs/PORTABILITY.md). Build avancé (PGO, cross-compilation, Docker) :
[`docs/BUILD.md`](docs/BUILD.md).

---

## Contribution et licence

- Changements notables : [`CHANGELOG.md`](CHANGELOG.md) (format Keep-a-Changelog, SemVer — release monorepo courante : **`v2.1.0`** ; historique autonome `CPU/` jusqu'à `v5.1.0`).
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
`−50,49 %` geomean `sec/op`, `−77,38 %` `allocs/op`), audit de mise à l'échelle `F(10B)` 2026-12-08
(112 constats, `−15,98 %` geomean `sec/op`, `−43,40 %` `allocs/op`, `F(10B)` certifié `5/5` contre `FibGPU`),
et mise à l'échelle hybride Fermat + NTT 3×64 bits `5-smooth` du 2026-12-15 ([ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) :
`F(10B)` `8,13 s` Win / `8,78 s` WSL2, `F(50B)` `58,36 s` WSL2, `F(100B)` **`1m 59,78 s`** Direct `40,39 Gio` /
**`2m 35,72 s`** Compact `28,32 Gio`, parité SHA-256 `64/64` avec `FibCPUGPU` CUDA), suivie en `v2.0.0` (2026-12-28) par les noyaux ASM NTT/Garner `amd64`/`arm64` ([ADR-0018](docs/adr/0018-ntt-asm-amd64-arm64.md)) et le support Lucas `L(N)` / `LUCC` v1 / `TitanCert v1.2`, puis consolidée en `v2.1.0` (2026-12-29, Phases 1–4 `T1`–`T15` : dé-sédimentation `CPU/`, contrats `error_code`, invariants unifiés et vérification formelle `Z3`/`TLA+`/`rapid`).
