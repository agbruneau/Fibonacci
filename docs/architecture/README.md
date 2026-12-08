# Architecture globale — Monorepo `agbruneau/Fibonacci`

> **Dossier d'architecture globale** · **Vue d'ensemble (ici)** · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)

---

## 1. Le monorepo comme laboratoire à trois approches

[`agbruneau/Fibonacci`](../../README.md) réunit trois laboratoires d'ingénierie logicielle autour d'un même problème canonique : **calculer exactement $F(n)$**, le $n$-ième terme de la suite de Fibonacci. Ce problème est volontairement choisi comme banc d'essai parce qu'il cumule quatre propriétés rares :

1. **Exactitude vérifiable sans ambiguïté** : chaque bit de $F(n)$ est déterminé, vérifiable par oracle indépendant ou par identités algébriques (récurrence, doublement, Cassini, périodes de Pisano, divisibilité).
2. **Pluralité algorithmique mesurable** : une même spécification met en concurrence des algorithmes en $O(n)$, en $O(\log n)$ opérations sur grands entiers (Fast Doubling, exponentiation matricielle, Lucas) et des multiplications asymptotiques (Karatsuba, FFT Schönhage-Strassen, `cuFFT` FP64, NTT modulaire 64 bits).
3. **Croissance rapide de la charge** : la taille binaire de $F(n)$ croît linéairement ($B \approx 0{,}69424 \cdot n$ bits), exposant tour à tour le temps de démarrage CLI, les allocations, le garbage collector, la bande passante mémoire, la conversion base 2 → base 10 et la capacité VRAM.
4. **Visibilité immédiate des choix d'architecture** : sur un problème aussi simple, tout surcoût de structure, de sérialisation ou de dépendance devient mesurable.

Plutôt que de fusionner les trois sous-projets en une base de code unique, le monorepo les maintient **volontairement séparés** :

- **`FibCPU/` (FibCalc)** explore la **performance CPU en Go pur** et la Clean Architecture durcie mécaniquement (issu de `agbruneau/FiboGo@6b51364`, évolué jusqu'à `v5.1.0`).
- **`FibPolyglotte/` (Fib)** explore le **développement polyglotte guidé par contrat** sur quatre implémentations sans aucun code partagé (issu de `agbruneau/FiboPolyGlotte@18877d5`).
- **`FibGPU/`** explore l'**accélération matérielle hybride CPU AVX2 + GPU CUDA** et la vérification cryptographique/mathématique à faible bande passante pour $F(n)$ massif (natif au dépôt).

---

## 2. Carte d'architecture globale

Le diagramme ci-dessous résume l'organisation du monorepo, les couches structurantes de chaque sous-projet et l'unique couplage inter-projets existant : le **pont oracle en lecture seule `FibGPU` → `FibCPU`**.

```mermaid
flowchart LR
    subgraph Root["Monorepo agbruneau/Fibonacci"]
        direction TB
        DOC["docs/architecture/ (synthèse et comparaison)"]

        subgraph A1["Approche 1 : FibCPU/ (FibCalc, v5.1.0)"]
            direction TB
            C1["cmd/fibcalc -> internal/app -> internal/orchestration"]
            C2["internal/cli + internal/tui (Bubble Tea, runtime/metrics)"]
            C3["internal/fibonacci (Takahashi, Matrix, FFT, GMP, modulaire)"]
            C4["internal/bigfft (Schönhage-Strassen récursif) + memory/"]
            C5["Oracle : 26 goldens (N <= 200 000) + gopter + 7 fuzzers"]
            C1 --> C2
            C1 --> C3
            C3 --> C4
            C3 -. "vérifié par" .-> C5
        end

        subgraph A2["Approche 2 : FibPolyglotte/ (Fib)"]
            direction TB
            P1["contracts/ (cli.test.ts 414 tests, bench.ts, differentiel.ts)"]
            P2["Oracle : b000045.txt (2 001 termes Binet, ORA-01..06)"]
            P3["4 implémentations isolées (Seam 1 bib + Seam 2 CLI) : Go, Rust, TS, Python"]
            P2 --> P1
            P1 --> P3
        end

        subgraph A3["Approche 3 : FibGPU/"]
            direction TB
            G1["Orchestrateur Go (0 dep tierce, 9 paquets / 9 arêtes)"]
            G2["internal/protocol (JSONL < 2 Ko : COMMIT -> CHALLENGE -> PROOF)"]
            G3["Feuilles pures : internal/fibc (FIBC v1) · oracle · colab (WSL)"]
            G4["Workers natifs : cpu-flint (FLINT 3.6.0 AVX2) · cuda-cufft · cuda-ntt"]
            G1 --> G2
            G1 --> G3
            G2 -. "JSONL local ou SSH Colab" .-> G4
        end
    end

    G3 -. "lecture seule : -last-digits 18, verify --parity (N <= 10^8)" .-> C1
    G3 -. "lecture seule : fibonacci_golden.json" .-> C5
```

**Invariant d'isolation du monorepo** : `FibCPU/` et `FibPolyglotte/` n'ont aucune dépendance l'un envers l'autre ni envers `FibGPU/`. `FibGPU/` consomme `../FibCPU/fibcalc` et `../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json` strictement en lecture seule — règle vérifiée mécaniquement par `MonorepoIsolation` dans [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go).

---

## 3. Tableau synoptique des trois approches

| Critère | Approche 1 — `FibCPU/` (FibCalc) | Approche 2 — `FibPolyglotte/` (Fib) | Approche 3 — `FibGPU/` |
|---|---|---|---|
| **Origine et licence** | `agbruneau/FiboGo@6b51364` + évolutions (`v5.1.0`) · Apache 2.0 (`bigfft` BSD-3-Clause) | `agbruneau/FiboPolyGlotte@18877d5` · Apache 2.0 | Natif au monorepo · Apache 2.0 |
| **Langages & dépendances** | Go `1.26.1+` (TUI Bubble Tea, `gopsutil`, `gopter`, `gmp` optionnel) | Go `1.26+`, Rust éd. `2024` (`num-bigint 0.5.1`), TypeScript `7.0.2` / Node, Python `3.12+` | Go `1.26` (**0 dép. tierce**) + C17 (FLINT `3.6.0` / GMP `6.3.0` / MPFR `4.2.2` statiques) + C++20/CUDA `13.0` |
| **Style architectural** | Clean Architecture : **22 paquets**, **47 arêtes** verrouillées (`arch_test.go`) | **4 bases de code isolées** à 2 *seams* (bib + CLI manuelle), unifiées par contrat externe | Orchestrateur Go (**9 paquets**, **9 arêtes**, 3 feuilles pures) + workers natifs via JSONL |
| **Algorithmes clés** | Takahashi 2 carrés (`fast`), Matrix Strassen-Winograd (`matrix`), `fft`, `gmp`, modulaire `-last-digits K`, `bigfft` récursif | `iterative`, `matrix` (3 carrés), `fast` (GMP en Go/Rust/Py ; **Lucas** en TS), `fibList` base `10^18`/`10^4`/`Decimal` | Takahashi 2 carrés sur `cpu-flint` (`flint_mpn_sqr`), `cuda-cufft` (FP64 R2C) et `cuda-ntt` (2×64 bits + radix-3 + CRT + CUB) |
| **Plage d'indices** | Mesuré jusqu'à **$N = 10^8$** (estimation RAM `~14,6 Go` à $10^9$) | Bornée par contrat : **$N \le 10^6$** (terme), **$N \le 10^4$** (`--list`) | Ciblée : **$10^8 \le n \le 2{,}227 \times 10^{11}$** (`cuda-ntt` mixte $3 \cdot 2^{30}$ sur GPU 96 Go) |
| **Sortie nominale** | Résumé binaire / métadonnées $O(1)$ (`-d`), décimal sur demande (`-c`/`-q`/`-o`), TUI | Décimal ASCII/LF exact sur `stdout`, `--time` sur `stderr` | Binaire canonique `"FIBC"` v1 (+ `--zstd`), preuve JSONL `< 2 Ko` ; `--export-dec` réservé à `cpu-flint` |
| **Vérification principale** | 140 `*_test.go`, 26 goldens (`N ≤ 200 000`), 4 propriétés `gopter`, 7 fuzzers | 414 tests contrat (`4 × 99` CLI + 6 ORA + 12 HAR), 70 gardes `PERF`, boucle différentielle (575 entrées) | *Commit-then-challenge* (8 premiers aléatoires, `Cassini`/`doubling`), Binet intervalles, 6 vecteurs `.fibc`, pont `FibCPU`, 9 invariants |
| **État vérifié dans le dépôt** | Porte `check.sh`/`check.ps1` verte, couverture **93,3 %** (`2026-12-04`), mesures ABBA `v5.1.0` complètes | `npm run check` vert Windows 11 (`2026-11-07`) et Linux (`2026-10-14`), benchmarks Windows/Linux consignés | Porte Go `0 CU` verte (**90,2 %** Windows / **91,4 %** WSL) ; moteurs natifs prêts en code, audits `J0`–`J3` non encore exécutés |
| **Gouvernance ADR** | 15 ADR (`0001`–`0015`) | 4 ADR (`0001`–`0004`, `0003` remplacée) | 1 ADR (`0001-architecture.md`, `D1`–`D13`, statut *Proposed*) |

---

## 4. Index du dossier d'architecture globale

| Document | Rôle et contenu |
|---|---|
| **[Vue d'ensemble](README.md)** *(ce fichier)* | Présentation du laboratoire, carte globale du monorepo, tableau synoptique, conventions et index des sources. |
| **[Approche 1 — FibCalc (`FibCPU/`)](approche-1-fibcpu.md)** | Clean Architecture 22 paquets / 47 arêtes, algorithmes (`fast`, `matrix`, `fft`, `gmp`, modulaire), `bigfft` Schönhage-Strassen, arène mémoire / `GCController` / calibration / PGO, mesures `v5.1.0` et limites. |
| **[Approche 2 — Fib (`FibPolyglotte/`)](approche-2-fibpolyglotte.md)** | Contrat CLI à l'octet près, oracle Binet (`b000045.txt`), harnais `contracts/` (414 tests, différentiel, banc A/B), conception comparée Go / Rust / TypeScript / Python, 70 gardes `PERF`, mesures et limites. |
| **[Approche 3 — FibGPU (`FibGPU/`)](approche-3-fibgpu.md)** | Orchestrateur Go zéro dépendance (9 paquets / 9 arêtes, 9 invariants), moteurs natifs (`cpu-flint`, `cuda-cufft`, `cuda-ntt`), format `"FIBC"` v1, protocole *commit-then-challenge* `< 2 Ko`, topologie locale (`0 CU`) / Colab opt-in et limites. |
| **[Analyse comparative et guide de décision](analyse-comparative-et-decision.md)** | Comparaison transversale sur 6 axes, convergences et divergences, synergies existantes et potentielles, matrice et arbre de décision. |
| **[Présentation interactive (HTML)](presentation.html)** | Deck autonome en 12 diapositives (thème Black Dark, diagrammes SVG, notes d'orateur et sélecteur de décision), ouvrable localement sans dépendance externe. |

---

## 5. Conventions de lecture

- **Langue** : le dossier est rédigé en français canadien ; les termes techniques établis, commandes, drapeaux et identifiants de code restent en anglais.
- **Discipline factuelle** : chaque mesure citée précise explicitement son environnement, sa version et son fichier source dans le dépôt. Les capacités théoriques ou plafonds de conception (en particulier pour les moteurs natifs `FibGPU` non encore mesurés sur cible) sont toujours distingués des benchmarks mesurés ; deux mesures issues d'hôtes différents ne sont jamais comparées comme équivalentes.
- **Portée des dossiers `docs/architecture/`** : ce dossier racine (`docs/architecture/`) couvre l'ensemble du monorepo `agbruneau/Fibonacci`. Le sous-projet `FibCPU/` conserve son propre dossier détaillé interne sous [`FibCPU/docs/architecture/README.md`](../../FibCPU/docs/architecture/README.md).

---

## 6. Sources internes de référence

### Racine du monorepo
- [`README.md`](../../README.md) — vue d'ensemble, commandes de démarrage et limites d'intégration du monorepo.
- [`LICENSE`](../../LICENSE) et [`NOTICE`](../../NOTICE) — licence Apache 2.0 globale et attributions tierces (`bigfft` BSD-3-Clause, oracle `b000045.txt`).

### `FibCPU/` (FibCalc)
- [`FibCPU/README.md`](../../FibCPU/README.md), [`FibCPU/docs/ARCH.md`](../../FibCPU/docs/ARCH.md), [`FibCPU/docs/architecture/README.md`](../../FibCPU/docs/architecture/README.md)
- [`FibCPU/docs/architecture/system-context.md`](../../FibCPU/docs/architecture/system-context.md) et [`FibCPU/docs/architecture/dependency-graph.md`](../../FibCPU/docs/architecture/dependency-graph.md)
- [`FibCPU/docs/PERFORMANCE.md`](../../FibCPU/docs/PERFORMANCE.md), [`FibCPU/docs/TESTING.md`](../../FibCPU/docs/TESTING.md), [`FibCPU/docs/CALIBRATION.md`](../../FibCPU/docs/CALIBRATION.md), [`FibCPU/docs/PORTABILITY.md`](../../FibCPU/docs/PORTABILITY.md)
- [`FibCPU/docs/audits/HISTORY.md`](../../FibCPU/docs/audits/HISTORY.md), [`FibCPU/docs/adr/`](../../FibCPU/docs/adr/), [`FibCPU/internal/arch_test.go`](../../FibCPU/internal/arch_test.go)

### `FibPolyglotte/` (Fib)
- [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [`FibPolyglotte/CONTEXT.md`](../../FibPolyglotte/CONTEXT.md), [`FibPolyglotte/package.json`](../../FibPolyglotte/package.json)
- [`FibPolyglotte/contracts/README.md`](../../FibPolyglotte/contracts/README.md), [`FibPolyglotte/contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts), [`FibPolyglotte/contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts), [`FibPolyglotte/contracts/bench.ts`](../../FibPolyglotte/contracts/bench.ts)
- [`FibPolyglotte/docs/cas-de-test.md`](../../FibPolyglotte/docs/cas-de-test.md), [`FibPolyglotte/docs/exploration.md`](../../FibPolyglotte/docs/exploration.md), [`FibPolyglotte/docs/adr/`](../../FibPolyglotte/docs/adr/)

### `FibGPU/`
- [`FibGPU/README.md`](../../FibGPU/README.md), [`FibGPU/CONTEXT.md`](../../FibGPU/CONTEXT.md), [`FibGPU/go.mod`](../../FibGPU/go.mod), [`FibGPU/Makefile`](../../FibGPU/Makefile)
- [`FibGPU/docs/adr/0001-architecture.md`](../../FibGPU/docs/adr/0001-architecture.md) et [`FibGPU/docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md)
- [`FibGPU/contracts/feature_map.md`](../../FibGPU/contracts/feature_map.md), [`FibGPU/contracts/vectors.json`](../../FibGPU/contracts/vectors.json), [`FibGPU/internal/arch_test.go`](../../FibGPU/internal/arch_test.go), [`FibGPU/internal/invariants_test.go`](../../FibGPU/internal/invariants_test.go)
