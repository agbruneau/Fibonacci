# Approche 2 — Fib (`FibPolyglotte/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · **Approche 2 — FibPolyglotte (ici)** · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)
>
> **Sources internes** · [Racine du monorepo](../README.md) · [`FibPolyglotte/README.md`](../FibPolyglotte/README.md) · [`contracts/README.md`](../FibPolyglotte/contracts/README.md) · [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md) · [`ADR-0006`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md)

## 1. Rôle et philosophie architecturale

[`FibPolyglotte/`](../FibPolyglotte/README.md) (projet **Fib**, issu de `agbruneau/FiboPolyGlotte@18877d5`, anciennement `agbruneau/Fib`) implémente une même CLI de calcul exact de la suite de Fibonacci **quatre fois** — en **Go**, **Rust**, **TypeScript** et **Python** — **sans aucun code partagé** : ni noyau FFI, ni WASM, ni cgo, ni génération de code ([ADR-0001](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)).

### Intention et trajectoire (6 ADR)

- **Terrain d'essai méthodologique** : Fib reprend un sous-ensemble fonctionnel de FibCalc (`FibCPU/`) afin d'éprouver, avec Claude Code, le flux des skills d'ingénierie de Matt Pocock (du PRD jusqu'à `/code-review`, documenté dans [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md)). Un noyau partagé réduirait trois langages à de simples adaptateurs et masquerait l'objet même de l'expérience.
- **Unification par contrat binaire et oracle uniquement** : les quatre implémentations ne se rejoignent que sur deux artefacts externes — un contrat CLI vérifié à l'octet près et un oracle binaire indépendant des algorithmes ([`contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc)).
- **Évolution en quatre paliers (`ADR-0003` → `ADR-0006`)** :
  1. Brièveté initiale (~200 lignes par langage, [ADR-0003](../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md), caduque).
  2. Priorité au temps de réponse sans dépendance native ([ADR-0004](../FibPolyglotte/docs/adr/0004-performance-du-calcul.md)).
  3. Passage à l'échelle **`10 000 000 000` (`10B`)** par moteurs NTT multi-cœurs en bibliothèque standard pure ([ADR-0005](../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)).
  4. **Élimination complète de la base 10 ([ADR-0006](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md))** : convergence 100 % binaire sur `"FIBC"` v1 (partagé avec `FibCPU`, `FibGPU` et `FibCPUGPU`), listes en streaming `O(N)` RAM jusqu'à **`MAX_LIST = 100 000`**, notation exponentielle `O(1)` (`--exp`, `--precision 1..34`, zéro `float64`) et mode `--format none`.
- **Architecture à deux *seams* (frontières)** :
  1. **Seam 1 (bibliothèque)** : expose les algorithmes de calcul binaire (`iterative`, `matrix`, `fast`) et les itérateurs/listes sans borne supérieure sur `n`.
  2. **Seam 2 (adaptateur CLI mince)** : porte la grammaire manuelle des arguments ([ADR-0002](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)), les bornes (`MAX_TERM = 10 000 000 000`, `MAX_LIST = 100 000`), la comparaison (`--algo all`), la mesure (`--time`) et le streaming `"FIBC"` v1 / `--exp` sur tampon 64 Kio.

---

## 2. Architecture du contrat et de la vérification

### 2.1 Contrat CLI binaire vérifié à l'octet près (post-`ADR-0006`)

```text
usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
```

- **Grammaire manuelle commune ([ADR-0002](../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md))** : chaque langage analyse `argv` à la main pour éliminer les divergences de `flag` (Go), `argparse` (Python), `parseArgs` (Node) et éviter `clap` (Rust).
- **Positionnels et listes** :
  - Terme unique : `0 <= N <= 10 000 000 000` (`^[0-9]+$`, zéros de tête permis même au-delà de 5 000 caractères).
  - `--list N` : plage `0..N` (`0 <= N <= 100 000`), algorithme `iterative` en streaming.
  - `--list A..B` : plage contiguë (`0 <= A <= B <= 10B`, `B - A <= 100 000`), amorce `fast doubling` pour `A > 0` puis additions binaires en place sur 2 tampons roulants, chronométré comme `iterative`.
  - `--list n1,n2,...` : indices arbitraires (`<= 100 001` termes, chacun `<= 10B`), calculés par `fast`, chronométré comme `fast`.
- **Formats et flags** :
  - `--format bin|exp|none` (défaut `bin` : trame(s) `"FIBC"` v1), `--exp` (alias de `--format exp`, dernier format gagne), `--precision P` (`1 <= P <= 34`, défaut `7`), `--algo iterative|matrix|fast|all` (défaut `fast`, mutuellement exclusif avec `--list`), `--time` (écrit `<algo> <ms.3f> ms\n` sur `stderr`), `--help` / `-h` (prime sur toute erreur, code `0`, `stderr` vide).
  - **Sortie `--exp` `O(1)`** : arithmétique entière pure (**zéro `float64`**, **zéro conversion base 10**), `0\n` pour `F(0)`, sinon `<d0>.<d1..d_{P-1}>e+<exp>\n` (`<d0>e+<exp>\n` si `P = 1`), exposant `>= 2` chiffres, arrondi IEEE *half-to-even* avec report `9.999... → 1.000...e+(e+1)`.
- **Codes de sortie** : `0` (succès), `2` (erreur d'usage, `stdout` vide, 1 seule ligne ASCII stricte `fib: ...\n` sur `stderr`), `3` (discordance `--algo all`, `stdout` vide, 1 ligne `fib: ...`). Seul `stderr` fermé (`2>&-`) est dans le contrat (`CLI-V04`).

### 2.2 Oracle binaire indépendant et faits mathématiques

- **Format `"FIBC"` v1** (identique à `FibCPU`, `FibGPU` et `FibCPUGPU`) : en-tête fixe 24 octets little-endian (`"FIBC"`, `version = 1` `u32`, `n` `u64`, `bitlen` `u64` avec `bitlen == 0` ssi `n == 0`), suivi de `L = 0` ou `floor((bitlen - 1)/64) + 1` limbes `u64` LE normalisés (limbe de tête non nul). En mode `--list`, les trames sont concaténées directement sans séparateur.
- **Oracle [`contracts/oracle.fibc`](../FibPolyglotte/contracts/oracle.fibc)** : **229 464 octets**, **2 001 trames `"FIBC"` v1** (`F(0)..F(2000)`, `F(2000)` = `1 388` bits / `22` limbes), remplaçant l'ancien `b000045.txt`. Généré en binaire pur par [`contracts/generer_oracle.py`](../FibPolyglotte/contracts/generer_oracle.py) via la formule de Binet en virgule fixe binaire (`math.isqrt`, zéro `decimal`).
- **Auto-vérification `ORA-01` à `ORA-06` ([`contracts/oracle.ts`](../FibPolyglotte/contracts/oracle.ts))** : contrôle l'existence, le cadrage `"FIBC"` v1, la continuité `0..2000`, `F(0) = 0`, `F(1) = 1`, la récurrence `F(n) = F(n-1) + F(n-2)` et les bits exacts de `F(2000)`.
- **Attendus non tautologiques au-delà de `2 000`** : `bitlen`, `low64`, divisibilité par `F(2000)` lu dans `oracle.fibc`, identité de Cassini (`BIB-09`), deux résidus premiers indépendants (`mod 1 000 000 007` et `mod 998 244 353`), notation `--exp` `O(1)` et parité `SHA-256` intégrale du flux `stdout` dans [`contracts/echelle.ts`](../FibPolyglotte/contracts/echelle.ts).

### 2.3 Harnais unifié, boucle différentielle, banc d'essai et certification

- **Point de lancement unique ([`contracts/lancement.ts`](../FibPolyglotte/contracts/lancement.ts))** : centralise `IDS`, `present`, `build`, `command`, `launch`, `launchStream` (flux continu asynchrone `spawn` sans limite `maxBuffer`, `O(1)` RAM), `closeStderr`, `resolve` et `extract` (extraction git depuis un sous-dossier du monorepo).
- **Suite de contrat ([`contracts/cli.test.ts`](../FibPolyglotte/contracts/cli.test.ts))** : exécute **549 tests au total** (`npm run contract`) : **6 `ORA-01..06`**, **15 tests de harnais** (`HAR-1` à `HAR-11` + sonde fd 2 `CLI-V04`), et **132 cas CLI par langage** (`T01..T15` jusqu'à `10M`, `I01..I19`, `A01..A20`, `L01..L24`, `E01..E21`, `D01..D12`, `H01..H11`, `U01..U06`, `V01..V04`). *(Note : [`docs/cas-de-test.md`](../FibPolyglotte/docs/cas-de-test.md) archive la spécification ADR-0005 complétée d'une annexe ADR-0006 ; `contracts/cli.test.ts` fait foi.)*
- **Boucle différentielle ([`contracts/differentiel.ts`](../FibPolyglotte/contracts/differentiel.ts))** : hors contrat (frontière gardée par `HAR-6`), compare `(code, stdout octet-à-octet, stderr normalisé)` sur 4 dimensions (`grammaire`, `valeurs` jusqu'à `1M` + `10B+1`, `environnement`, `descripteurs` POSIX).
- **Banc d'essai ([`contracts/bench.ts`](../FibPolyglotte/contracts/bench.ts))** : **10 scénarios** (`10`, `100k`, `1M`, `999999`, `matrix/iterative/all 100k`, `list 10000` en `bin`/`exp`/`none`) + mode A/B apparié alterné en nombre pair (`--contre REF`).
- **Certification à l'échelle ([`contracts/echelle.ts`](../FibPolyglotte/contracts/echelle.ts), `npm run echelle`)** : streaming `O(1)` RAM sur `1M`, `10M`, `100M`, `1B`, `10B` (`bitlen`, `low64`, `exp7`, `F(2000)`, `mod 10^9+7`, `mod 998244353`, SHA-256 `"FIBC"` v1 inter-langages).

```mermaid
flowchart TD
    subgraph Contracts ["Couche Contrat et Harnais (contracts/)"]
        GEN["generer_oracle.py (Binet binaire math.isqrt)"] --> ORAFILE["oracle.fibc (2 001 trames FIBC v1, 229 Ko)"]
        ORAFILE --> ORATS["oracle.ts (ORA-01 à ORA-06)"]
        ORATS --> CLITEST["cli.test.ts (549 tests : 6 ORA + 15 HAR + 4x132 CLI)"]
        ORATS --> ECHELLE["echelle.ts (streaming O(1), 1M..10B, SHA-256)"]
        LAUNCH["lancement.ts (build, launch, launchStream, resolve, extract)"] --> CLITEST
        LAUNCH --> BENCH["bench.ts (10 scénarios + A/B --contre REF)"]
        LAUNCH --> DIFF["differentiel.ts (4 dimensions, hors contrat)"]
        LAUNCH --> ECHELLE
        CLITEST -.->|"HAR-6 : isolation stricte"| DIFF
    end

    subgraph GoImpl ["Go (go/, module fib)"]
        GOCLI["cmd/fib/main.go (Seam 2 CLI FIBC/exp)"] --> GOLIB["fib.go + ntt.go (NTT binaire 2^32, 2 premiers 64b)"]
    end

    subgraph RustImpl ["Rust (rust/, crate fib)"]
        RSCLI["src/main.rs (Seam 2 CLI FIBC/exp)"] --> RSLIB["src/lib.rs + ntt.rs (NTT binaire 2^32, BinaryTerm)"]
    end

    subgraph TSImpl ["TypeScript (ts/)"]
        TSCLI["src/cli.ts (Seam 2 CLI FIBC/exp)"] --> TSLIB["src/fib.ts + ntt.ts (NTT binaire 2^26, worker_threads)"]
    end

    subgraph PyImpl ["Python (python/)"]
        PYCLI["fib.py CLI (Seam 2, python -I -S)"] --> PYLIB["fib.py bib (100 % int pur Karatsuba, zéro decimal)"]
    end

    LAUNCH --> GOCLI
    LAUNCH --> RSCLI
    LAUNCH --> TSCLI
    LAUNCH --> PYCLI
```

---

## 3. Conception comparée des 4 implémentations (post-`ADR-0006`)

Les quatre implémentations partagent la même forme structurelle (`parse`, `compute`, `run`/`main`, ordre `["fast", "iterative", "matrix"]`), aucune base 10 et un streaming `O(N)` RAM sur deux tampons roulants pour `--list` :

| Dimension | Go ([`go/fib.go`](../FibPolyglotte/go/fib.go)) | Rust ([`rust/src/lib.rs`](../FibPolyglotte/rust/src/lib.rs)) | TypeScript ([`ts/src/fib.ts`](../FibPolyglotte/ts/src/fib.ts)) | Python ([`python/fib.py`](../FibPolyglotte/python/fib.py)) |
|---|---|---|---|---|
| **Volume mesuré (LOC prod)** | `3 181` LOC (`5` `.go` prod, `29` tests Go) | `3 455` LOC (`src/*.rs` tests inclus, `38` `#[test]`) | `2 973` LOC (`56` tests unitaires TS) | `671` LOC (`35` `def test_`, 100 % `int` pur) |
| **Dépendances prod** | 0 (stdlib `go 1.26+`) | 1 directe (`num-bigint 0.5.1`) + 3 transitives | 0 runtime (`devDependencies`: `@types/node`, `typescript`) | 0 (stdlib pure, `decimal` / `libmpdec` supprimé) |
| **Grand entier & échelle `10B`** | `math/big` + **NTT binaire base `2^32`** (2 premiers 64b `P1`/`P2`, CRT 128b sans division, `sync.WaitGroup`, seuil `nttFrom = 1 500 000`) | `num-bigint` + `BinaryTerm(Vec<u64>)` + **NTT binaire base `2^32`** (2 premiers 64b, CRT 128b, `std::thread::scope`, seuil `BINARY_NTT_FROM = 500 000`) | `bigint` + **NTT binaire base `2^26`** (3 premiers 32b radix mixte `{1,3,9}·2^k`, `worker_threads` + `SharedArrayBuffer` paresseux, seuil `NTT_FROM = 8 000 000`) | **100 % `int` natif pur** (Karatsuba `O(N^{1,585})`, sans `decimal.Decimal` ni `gmpy2`, compromis explicite [`ADR-0006`](../FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md)) |
| **`fast` & `matrix`** | GMP 2 carrés/bit + 1 produit final ; `matrix` symétrique 3 coeffs ; NTT binaire au-delà du seuil | GMP non signé 2 carrés/bit sur place ; `matrix` `QPower { p, q, r }` ; NTT binaire au-delà du seuil | **Lucas** sous `8M` puis **GMP** 2 carrés/bit en NTT binaire base `2^26` (contourne plafond V8 `BigInt` `2^30` bits) | GMP 2 carrés/bit + 1 produit final ; `matrix` symétrique 3 coeffs, 100 % `int` |
| **Listes `--list` (`<= 100 000`)** | 2 tampons roulants `[]uint64` (`bits.Add64`), zéro alloc/terme, flux `"FIBC"` v1 ou `--exp` tampon 64 Kio | 2 tampons roulants `Vec<u64>` (`add_u64` / `_addcarry_u64`), `BufWriter` 64 Kio | 2 tampons roulants `Uint32Array` base `2^32`, tampon écriture 64 Kio | 2 `int` roulants + `int.to_bytes(L * 8, "little")` natif C sur `sys.stdout.buffer` |
| **Format `--exp` `O(1)`** | Entier pur (`uint128` `<= 128` bits puis `W` bits de tête + encadrement `5^k`), zéro `float64` | Entier pur depuis `BinaryTerm(Vec<u64>)` en `O(1)` sans `to_u32_digits()`, zéro `float64` | Entier pur `BigInt` depuis limbes `2^26` / `BigInt`, zéro `float64` | Entier pur par `bit_length()` + `x >> (b - W)`, zéro `float64` |

### Arbitrage spécifique à Python (`ADR-0006`)

L'élimination totale de `decimal.Decimal` (`libmpdec` NTT base `10^19`) au profit de 100 % `int` pur en CPython sans dépendance externe (`gmpy2` exclu par `ADR-0001`) supprime le coût d'import de `decimal` (~5 ms), accélère `--list 10000` d'un facteur `25,1×` en calcul pur (`--format none`) et unifie la base de code en binaire pur. **Compromis assumé** : CPython `int` utilise Karatsuba (`O(N^{1,585})`), ce qui reste rapide jusqu'à `10M` (`40,8 ms` à `1M`, `732,8 ms` à `10M` en suite consolidée), mais devient nettement plus lent à `100M`–`10B` que les moteurs NTT binaires Go/Rust/TS (`O(N log N)`). La suite consolidée `tests/` couvre donc `poly:py` sur `1M` et `10M` (`standard`) et l'exclut des paliers `high`/`extreme`.

---

## 4. Porte qualité, méthodologie et reproductibilité

### Commandes de [`FibPolyglotte/package.json`](../FibPolyglotte/package.json)

| Commande | Portée et étapes exactes |
|---|---|
| `npm run check:go` | `go -C go vet ./...` → `go -C go test ./...` → `node contracts/cli.test.ts go` |
| `npm run check:rust` | `cargo clippy --manifest-path rust/Cargo.toml --all-targets -- -D warnings` → `cargo test --manifest-path rust/Cargo.toml` → `node contracts/cli.test.ts rust` |
| `npm run check:ts` | `tsc --noEmit` → `node --test "ts/**/*.test.ts"` → `node contracts/cli.test.ts ts` |
| `npm run check:py` | `python -m unittest discover -s python` → `node contracts/cli.test.ts py` *(aucun analyseur statique configuré)* |
| `npm run check` | Enchaîne `check:go`, `check:rust`, `check:ts`, `check:py` |
| `npm run contract` | Compile Go/Rust/TS et joue les **549 tests** du contrat binaire sur les 4 implémentations |
| `npm run differentiel` | Recherche différentielle hors contrat (`--dimension`, `--jetons K`, `--revision REF`) |
| `npm run bench` | Banc **10 scénarios** (`--runs N`, `--contre REF` en A/B apparié, `--nettoyer`) |
| `npm run echelle` | Certification streaming `O(1)` (`1M` à `10B`) et parité SHA-256 `"FIBC"` v1 inter-langages |

### Prérequis, discipline et traçabilité

- **Chaînes d'outils vérifiées (Windows 11)** : `go1.27.4`, `rustc 1.99.1` (GNU), `node v26.14.0`, `Python 3.14.10`.
- **Traçabilité ADR** : **6 ADR** dans [`docs/adr/`](../FibPolyglotte/docs/adr/) (`0001` à `0006`), glossaire [`CONTEXT.md`](../FibPolyglotte/CONTEXT.md), journal [`docs/exploration.md`](../FibPolyglotte/docs/exploration.md) et **77 gardes `PERF-*` uniques** (`21` Go, `22` Rust, `20` TS, `14` Python ; les anciens `*/audit.md` ont été purgés en `e3d4869`).
- **Validation transversale (`tests/`) & pilotage Cockpit** : les 4 cibles `poly:{go,rust,ts,py}` sont validées en parité `"FIBC"` v1 et `--exp` `O(1)` contre `FibCPU`, `FibGPU` et `FibCPUGPU` par [`scripts/test-consolidated.ps1`](../scripts/test-consolidated.ps1) (`0 CU`), et pilotables via [Web Cockpit](../cockpit/README.md) (`FibPolyExpertView`, pont lecture seule `cockpit/tools/fibpoly_bridge.ts`).

---

## 5. Mesures vérifiées dans le dépôt

### 5.1 Gains des listes binaires en streaming (`ADR-0006`, Windows x64)

Médianes sur 5 exécutions après chauffe — avant (`--list 10000` décimal `10,46 Mo`) vs après `ADR-0006` (`bin` `"FIBC"` v1 `4,62 Mo`, `--exp` `144,7 Ko`, `--format none` `0 o`) :

| Langage | Avant `--list 10000` décimal (wall / calc) | Après `bin` (wall / calc) | Après `--exp` (wall / calc) | Après `--format none` (wall / calc) | Gain calcul pur (`none`) | `--list 50000 --format none` (wall / calc) |
|---|---|---|---|---|---|---|
| **Go** | `24,22 ms` / `4,25 ms` | `17,61 ms` / `7,72 ms` | `9,91 ms` / `3,66 ms` | `6,01 ms` / `0,504 ms` | **8,4×** | `16,43 ms` / `10,40 ms` |
| **Rust** | `25,34 ms` / `5,97 ms` | `10,44 ms` / `2,55 ms` | `7,21 ms` / `2,32 ms` | `4,37 ms` / `0,202 ms` | **29,6×** | `10,90 ms` / `6,22 ms` |
| **TypeScript** | `63,56 ms` / `9,01 ms` | `51,00 ms` / `11,29 ms` | `67,09 ms` / `29,16 ms` | `42,96 ms` / `6,687 ms` | **1,35×** | `181,56 ms` / `144,25 ms` |
| **Python** | `66,16 ms` / `26,61 ms` | `31,83 ms` / `8,07 ms` | `36,57 ms` / `15,59 ms` | `21,25 ms` / `1,062 ms` | **25,1×** | `36,70 ms` / `16,04 ms` |

### 5.2 Certification binaire `"FIBC"` v1 à l'échelle `1M..10B` (suite consolidée `tests/`, Windows 11)

Temps wall-to-wall mesurés en direct sur la même station (Core Ultra 9 275HX, `go1.27.4`, `rustc 1.99.1`, `node v26.14.0`, `Python 3.14.10`, `0 CU`) avec parité SHA-256 exacte contre `FibCPU`, `FibGPU` et `FibCPUGPU` :

| Indice `N` | `bitlen` | `poly:go` | `poly:rust` | `poly:ts` | `poly:py` | Empreinte `SHA-256[:12]` (`"FIBC"` v1) |
|---:|---:|---:|---:|---:|---:|---|
| `1 000 000` | `694 241` | **`10,5 ms`** | `11,0 ms` | `43,5 ms` | `40,8 ms` | `465629b3b1ae` |
| `10 000 000` | `6 942 418` | **`37,5 ms`** | `41,4 ms` | `610,4 ms` | `732,8 ms` | `eecaad085086` |
| `100 000 000` | `69 424 191` | **`266,6 ms`** | `293,0 ms` | `1 785,8 ms` | *(exclu `> 10M`)* | `db66424f296e` |
| `1 000 000 000` | `694 241 913` | `2 231,1 ms` | **`1 939,3 ms`** | *(cap runner `1B`)* | *(exclu)* | `c084099bdc04` |
| `10 000 000 000` | `6 942 419 136` | `21 934,2 ms` | **`19 229,1 ms`** | *(certifié `ADR-0005`)* | *(exclu)* | `725499faec5b` |

*(Repère historique pré-`ADR-0006` : la certification décimale `ADR-0005` du `2026-12-09` avait pris `25,27 s` Go / `23,88 s` Rust / `115,88 s` TS / `270,49 s` Py à `10B` sur 2,09 Go de chiffres ASCII ; le passage en `"FIBC"` v1 `ADR-0006` réduit le volume de `2,41×` et ramène Go/Rust à `19,2–21,9 s` en flux complet vérifié.)*

---

## 6. Forces, limites et compromis architecturaux

### Forces

- **Zéro défaut partagé et convergence binaire** : l'indépendance complète des quatre implémentations ([ADR-0001](../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) combinée au format `"FIBC"` v1 et à `--exp` `O(1)` rend la parité inter-langages et inter-approches jusqu'à `10B` authentiquement discriminante.
- **Vérification rigoureuse et non tautologique** : **549 tests** de contrat (`cli.test.ts`), oracle binaire `oracle.fibc` auto-vérifié (`ORA-01..06`), harnais auto-vérifié (`HAR-1..11`), boucle différentielle isolée (`HAR-6`) et certification streaming `O(1)` (`npm run echelle`).
- **Simplification majeure post-`ADR-0006`** : suppression de `go/decimal.go`, de `P3`, de `DecimalTerm`/`QUADS` et de toute la pile décimale, portant `MAX_LIST` de `10 000` à `100 000` en RAM `O(N)` (`29,6×` en Rust, `25,1×` en Python sur `--list 10000 --format none`).
- **Métrologie disciplinée** : banc 10 scénarios, A/B apparié en nombre pair (`--contre REF`) et **6 ADR** consignant autant les alternatives écartées que les choix retenus.

### Limites et compromis

- **Coût de duplication ×4** : toute évolution du contrat, d'une borne ou d'une option doit être répliquée et testée quatre fois.
- **Compromis Python `int` pur (`ADR-0006`)** : sans `decimal.Decimal` ni `gmpy2`, CPython reste en Karatsuba `O(N^{1,585})`, rapide jusqu'à `10M` mais impraticable en suite rapide à `100M`–`10B` (exclu des paliers `high`/`extreme` de `tests/`).
- **Coût de maintenance des gardes blanches (`77` `PERF-*`)** : couplage aux détails internes (AST `go/parser`, `Function.prototype.toString()`, allocateur global Rust).
- **Couverture Windows et outillage** : `CLI-V04` et la dimension `descripteurs` sont sautés sous Windows ; aucun analyseur statique (`ruff`/`mypy`) n'est configuré dans `check:py` ; aucune CI GitHub Actions active à la racine du monorepo.
