# Fibonacci

> **Monorepo `agbruneau/Fibonacci` (ici)** · [Architecture globale](architecture/README.md) · [Atlas interactif (`architecture/atlas/`)](architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](FibCPU/README.md) · [`FibPolyglotte/` (Fib)](FibPolyglotte/README.md) · [`FibGPU/`](FibGPU/README.md) · [`FibCPUGPU/`](FibCPUGPU/README.md) · [`cockpit/` (Web Cockpit)](cockpit/README.md) · [`tests/` (Suite consolidée)](tests/README.md)

Quatre laboratoires d'expérimentation qui prennent un problème volontairement simple, calculer F(n), comme banc d'essai : la réponse est exactement vérifiable, plusieurs algorithmes se comparent entre eux, et le coût grandit avec n, si bien que tout écart de conception se mesure.

| Projet | Dossier | Dépôt d'origine | En bref |
|---|---|---|---|
| [**FibCalc**](FibCPU/README.md) | [`FibCPU/`](FibCPU/) | [agbruneau/FiboGo](https://github.com/agbruneau/FiboGo) | Calculateur haute performance en Go pur (`0 unsafe`) jusqu'à `100B` : Fast Doubling de Takahashi, matrices Strassen-Winograd, moteur hybride FFT Fermat (`<= 192M` mots) + NTT 3×64 bits `5-smooth` (`> 192M` mots, modes Direct/Compact), PGO, interface TUI. |
| [**Fib**](FibPolyglotte/README.md) | [`FibPolyglotte/`](FibPolyglotte/) | [agbruneau/FiboPolyGlotte](https://github.com/agbruneau/FiboPolyGlotte) | Une même CLI écrite quatre fois (Go, Rust, TypeScript, Python) sous un contrat commun vérifié à l'octet près. |
| [**FibGPU**](FibGPU/README.md) | [`FibGPU/`](FibGPU/) | *(natif au dépôt)* | Calculateur exact accéléré sur CPU AVX2 (FLINT 3.6.0) et GPU CUDA (`cuFFT` FP64, NTT 2×64 bits + CRT + CUB), orchestré en Go en local (`0 CU`) ou sur Google Colab (opt-in). |
| [**FibCPUGPU**](FibCPUGPU/README.md) | [`FibCPUGPU/`](FibCPUGPU/) | *(natif au dépôt)* | Calculateur exact `1B` à `100B` (`0 CU` local) en C++20 AVX2 + CUDA 13.0 NTT 3×64 bits, `Milestone DAG`, streaming `0..100B`, codecs canoniques `"FIBC"`/`"FIBS"`/`"FIBM"` v1 (`internal/fibc`) et orchestration Colab 4 piliers (`J5`, opt-in). |

FibCalc et Fib ont été intégrés ici en totalité depuis leur dépôt d'origine (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), où demeure leur historique de commits antérieur ; les évolutions ultérieures (dont FibCalc `v5.1.0`, `ADR-0016` et `ADR-0017` jusqu'à `100B`, Fib `ADR-0005`/`0006`, FibGPU, FibCPUGPU Piste 2 `100B` en `18,55 s`, la convergence 100 % binaire `"FIBC"` v1 + notation scientifique `O(1)` et la suite consolidée `tests/`) sont développées directement dans ce dépôt. Les guides [`FibCPU/README.md`](FibCPU/README.md), [`FibPolyglotte/README.md`](FibPolyglotte/README.md), [`FibGPU/README.md`](FibGPU/README.md), [`FibCPUGPU/README.md`](FibCPUGPU/README.md) et [`tests/README.md`](tests/README.md) détaillent l'installation, l'utilisation, les mesures et l'état vérifié de chaque composant.

## Cloner

```bash
git clone https://github.com/agbruneau/Fibonacci.git
```

## FibCalc (`FibCPU/`)

Calcul de nombres de Fibonacci arbitrairement grands en Go pur (`0 unsafe`) en 100 % binaire (`"FIBC"` v1 `256 KiB` déroulé `4×`) et notation scientifique `O(1)` (`-format none|bin|sci`, `-list`, `-range`), chronométré et certifié en parité `SHA-256` `64/64` contre `FibCPUGPU` CUDA jusqu'à **`n = 100 000 000 000` (`100B`)** grâce au moteur hybride Fermat (`<= 192M` mots) + NTT 3×64 bits `5-smooth` (`> 192M` mots) : **`10B`** en `8,13 s` Win / `8,78 s` WSL2 (`gc=0`), **`50B`** en `58,36 s` WSL2 / `62,78 s` Win, et **`100B`** en **`1m 59,78 s`** Direct (`40,39 Gio`) / **`2m 35,72 s`** Compact `-memory-limit 44G` (`28,32 Gio <= 32 Gio`) WSL2 et **`2m 13,40 s`** Win (`40,41 Gio`) — [`ADR-0017`](FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md). Le projet sert aussi de terrain pour la méthode logicielle : Clean Architecture (**23 paquets, 48 arêtes**), tests golden, property-based et **7 fuzzers** (dont `FuzzNTTMulSqr`), **17 ADR** et porte qualité locale.

- **Prérequis** : Go 1.26.1 ou plus (CGO + `libgmp-dev` optionnels pour `-tags gmp`).
- **Démarrage** :

  ```bash
  cd FibCPU
  go build -o fibcalc ./cmd/fibcalc
  ./fibcalc -n 100 -format sci -q
  ```

  Sous Windows : `go build -o fibcalc.exe ./cmd/fibcalc`, puis `.\fibcalc.exe -n 100 -format sci -q`.
- **Porte qualité** : `.\scripts\check.ps1` sous Windows, ou `bash scripts/check.sh` sous Linux/WSL (plancher de couverture 90 %, dernière mesure 93,4 % Windows / 93,3 % WSL2).
- **Licence** : Apache 2.0 ; le code dérivé de `bigfft` reste sous BSD-3-Clause ([`FibCPU/NOTICE`](FibCPU/NOTICE)).
- **Documentation** : [`FibCPU/README.md`](FibCPU/README.md), [`FibCPU/docs/ARCH.md`](FibCPU/docs/ARCH.md), [`FibCPU/docs/architecture/README.md`](FibCPU/docs/architecture/README.md), [`FibCPU/CHANGELOG.md`](FibCPU/CHANGELOG.md) et [`FibCPU/docs/adr/`](FibCPU/docs/adr/).

## Fib (`FibPolyglotte/`)

Terrain d'essai académique pour explorer, avec Claude Code, les [skills d'ingénierie de Matt Pocock](https://github.com/mattpocock/skills), du PRD à la revue de code. Les quatre implémentations ne partagent aucun code ; elles ne se rejoignent que par le contrat de la CLI et un oracle de test.

- **Prérequis** : Go 1.26+, Rust stable (édition 2024), Node 24.2+ (ou 22.18+) avec npm, Python 3.12+.
- **Démarrage** :

  ```bash
  cd FibPolyglotte
  npm install
  npm run contract
  ```
- **Porte qualité** : `npm run check` (analyse statique, tests unitaires et **549 tests de contrat** — 132 cas CLI × 4 langages + 6 `ORA` + 15 `HAR` — format `"FIBC"` v1 + `--exp` `O(1)` jusqu'à `10B`, **6 ADR**), `npm run bench`, `npm run differentiel` et `npm run echelle`.
- **Licence** : Apache 2.0 ([`LICENSE`](LICENSE)).
- **Documentation** : [`FibPolyglotte/README.md`](FibPolyglotte/README.md), [`FibPolyglotte/contracts/README.md`](FibPolyglotte/contracts/README.md), [`FibPolyglotte/CONTEXT.md`](FibPolyglotte/CONTEXT.md), [`FibPolyglotte/docs/cas-de-test.md`](FibPolyglotte/docs/cas-de-test.md) et [`FibPolyglotte/docs/adr/`](FibPolyglotte/docs/adr/).

## FibGPU (`FibGPU/`)

Accélération matérielle du calcul exact de F(n) massif combinant un moteur CPU AVX2 multithreadé (`cpu-flint` sur FLINT 3.6.0 / `flint_mpn_*`) et deux moteurs GPU CUDA (`cuda-cufft` FP64 R2C, puis `cuda-ntt` déterministe à 2 premiers 64 bits + CRT + CUB), pilotés par la CLI Go autonome `fibgpu` (5 sous-commandes incluant `list`, `protocol_version = 2`, JSON `schema_version = 2`) avec format canonique `"FIBC"` v1, notation scientifique `O(1)`, vérification *commit-then-challenge* (`< 2 Ko`) et intégration Google Colab opt-in via WSL (`0 CU` par défaut).

- **Prérequis** : Go 1.26+ (zéro dépendance Go tierce) ; WSL Ubuntu 24.04 avec GCC, FLINT 3.6.0 et CUDA 13.0 selon les moteurs natifs compilés.
- **Démarrage** :

  ```bash
  cd FibGPU
  go build -trimpath -o build/fibgpu ./cmd/fibgpu
  ./build/fibgpu --version
  ./build/fibgpu verify --no-fibcpu contracts/fib_94.fibc
  ```

  Sous Windows : `go build -trimpath -o build\fibgpu.exe ./cmd/fibgpu`, puis `.\build\fibgpu.exe --version` et `.\build\fibgpu.exe verify --no-fibcpu contracts\fib_94.fibc`.
- **Porte qualité** : `.\scripts\check.ps1` sous Windows (`0 CU`, couverture 90,4 %), ou `make check` / `bash scripts/check.sh` et `make check-wsl` sous Linux/WSL (`0 CU`, couverture 90,9 %, moteurs `cpu-flint` / `cuda-ntt` / `cuda-cufft` vérifiés jusqu'à `10B` sur RTX 5080 : `1,43 s` wall en `cuda-ntt` ; `make check-colab-smoke` opt-in).
- **Licence** : Apache 2.0 ([`LICENSE`](LICENSE)).
- **Documentation** : [`FibGPU/README.md`](FibGPU/README.md), [`FibGPU/CONTEXT.md`](FibGPU/CONTEXT.md), [`FibGPU/contracts/feature_map.md`](FibGPU/contracts/feature_map.md), [`FibGPU/docs/colab-antigravity-setup.md`](FibGPU/docs/colab-antigravity-setup.md) et [`FibGPU/docs/adr/0001-architecture.md`](FibGPU/docs/adr/0001-architecture.md).

## FibCPUGPU (`FibCPUGPU/`)

Calculateur haute performance dédié à `F(1B)`–`F(100B)` (`13,9716 Go` exacts) et au streaming `0..100B` en mémoire `O(1)` entièrement en local (`0 CU` par défaut). Un orchestrateur Go `1.26+` zéro dépendance tierce (**11 paquets, 12 arêtes, 5 feuilles pures** incluant `internal/fibc`, `12/12` `TestRepoInvariants`, **9 sous-commandes CLI** : `calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`, IPC JSONL `protocol_version = 3`, JSON `schema_version = 1`) pilote un socle natif C++20 AVX2 (`C2` Montgomery `0 DIVQ` / `C5`), CUDA `13.0` NTT 3×64 bits (`C3`, préfixe **`C(0-compact)` 100 % VRAM `0 → 25B`**, paliers VRAM `C(0)`–`C(iii)` avec `C(i)` prioritaire devant `C(ii-b)`, `Pipeline3Stage` `cap_words = 2*L+8` + `MADV_HUGEPAGE`, `0` spill PTX sur `sm_75..sm_120`, politique RAM `"ram"`/`"spill-odirect"` — **`10B` en `1,092 s` WSL2 (`4,76×`), `50B` en `8,243 s` (`2,99×`), `100B` en `18,78 s` WSL2 / `18,55 s` Windows (`3,56×`/`3,41×`, `38,28 s` en `--spill on`) à `0 CU`**), `Milestone DAG` (`C4`, **`19,89 s`** Windows sur `{1B,10B,50B,100B}`, **`3,17×` plus rapide**) et orchestration Google Colab 4 piliers (`J5`, opt-in `--target colab|hybrid`, `0,19 CU <= 0,33 CU`).

- **Feuille pure `FibCPUGPU/internal/fibc`** (`doc.go`, `fibc.go`, `fibs.go`, `fibm.go`, `sci.go`, `zstd.go`) :
  - Codecs binaires canoniques en streaming `O(1)` RAM : `"FIBC"` v1 (en-tête 24 o LE mono/multi-trames + réducteur modulaire 64 bits Möller-Granlund avec réutilisation d'état de flux), `"FIBS"` v1 (`sci-bin`, en-tête 32 o LE + blocs 64 termes à `delta_exp10_mask` + pied SHA-256), `"FIBM"` v1 (`mod`, en-tête 32 o LE + bijection stricte `word_bytes ↔ (modulus_id, modulus_value)` + `crt2x32` + pied SHA-256) ;
  - Formateur scientifique `O(1)` IEEE *half-to-even* (`P ∈ [1, 34]`, `0` `float64`, intervalles 128/256/512 bits + tables `pow10Table2J`/`invPow10Table2J` vérifiées sur 2048 bits) ;
  - Streaming `zstd` RFC 8878 par sous-processus direct sans shell (repli Windows → WSL2 mis en cache, `0` `libzstd`) ;
  - Couverture `-race` vérifiée à **`96,9 %`** Windows / **`95,4 %`** WSL2, **`10,7 M`** d'exécutions fuzz (`0` échec), **`0`** alerte `golangci-lint`/`govulncheck`.
- **Prérequis** : Go 1.26+ (zéro dépendance Go tierce) ; GCC/MinGW-w64 C++20 sous Windows ou WSL2 Ubuntu 24.04 avec GCC et CUDA 13.0 (`sm_75..sm_120`) selon les moteurs natifs compilés ; `zstd` (natif ou WSL2) pour `.fibc.zst`.
- **Démarrage** :

  ```bash
  cd FibCPUGPU
  go build -trimpath -o build/fibcpugpu ./cmd/fibcpugpu
  ./build/fibcpugpu --version
  ./build/fibcpugpu verify --no-fibcpu contracts/fib_94.fibc
  ```

  Sous Windows : `.\scripts\build-cpu.ps1` (moteur CPU C++20 statique), `go build -trimpath -o build\fibcpugpu.exe ./cmd/fibcpugpu`, puis `.\build\fibcpugpu.exe verify --no-fibcpu contracts\fib_94.fibc`.
- **Porte qualité** : `.\scripts\check.ps1` sous Windows (`0 CU`, couverture globale `91,1 %`, `internal/fibc` `96,9 %`, `12/12` invariants), ou `make check && ./scripts/check-wsl.sh` sous Linux/WSL2 (`0 CU`, couverture globale `90,7 %`, `internal/fibc` `95,4 %`, `C2`/`C3`/`C4`/`C5`/`C(0-compact)`–`C(iii)` vérifiés jusqu'à `100B` avec `0` spill PTX ; smokes Colab opt-in `scripts/check-colab-{cpu,gpu}-smoke.sh`).
- **Licence** : Apache 2.0 ([`LICENSE`](LICENSE)).
- **Documentation** : [`FibCPUGPU/README.md`](FibCPUGPU/README.md), [`FibCPUGPU/CONTEXT.md`](FibCPUGPU/CONTEXT.md), [`FibCPUGPU/contracts/feature_map.md`](FibCPUGPU/contracts/feature_map.md), [`FibCPUGPU/docs/audits/j5-colab-4pillars.md`](FibCPUGPU/docs/audits/j5-colab-4pillars.md) et [`FibCPUGPU/docs/adr/0001-architecture.md`](FibCPUGPU/docs/adr/0001-architecture.md).

## Suite de tests consolidée (`tests/`)

Module Go autonome (`github.com/agbruneau/Fibonacci/tests`, zéro dépendance externe) qui valide la parité binaire FIBC v1, la notation scientifique `O(1)`, les listes en streaming, les identités algébriques et les hautes valeurs (`1M` à `100B`) sur **13 cibles** (+ `fibgpu verify` et `fibcpugpu verify`) couvrant les quatre approches (`FibCPU`, `FibPolyglotte`, `FibGPU` et `FibCPUGPU`), en exécution 100 % locale (`0 CU` strict, aucun appel Google Colab).

- **Démarrage (palier `standard`, `< 30 s`, `0 CU`)** :
  - Windows : `.\scripts\test-consolidated.ps1`
  - Linux / WSL2 : `bash scripts/test-consolidated.sh`
- **Paliers** : `standard` (`1M`, `10M`, défaut), `high` (`+ 100M`, `1B`), `extreme` (`+ 10B` en streaming `O(1)` RAM) et **`ultra`** (`+ 50B`, `100B` en preuve `< 2 Ko` + `stream 0..1B` `CPU == CUDA`).
- **Documentation** : [`tests/README.md`](tests/README.md) (cibles, variables `FIB_TEST_TIER` / `FIB_AUTO_BUILD` / `FIB_REPORT_PATH`, prérequis WSL2/CUDA).

## Web Cockpit (`cockpit/`)

Interface Web locale (`github.com/agbruneau/Fibonacci/cockpit`, **21 paquets Go**, **47 routes REST + 2 SSE** = **52 routes HTTP** avec `/architecture-docs/*` et SPA) pilotant les quatre laboratoires (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/`), la suite consolidée et la documentation d'architecture depuis un binaire Go `1.26+` embarquant une SPA React `19` (`-tags embed_ui`), servie exclusivement sur la boucle locale `127.0.0.1:8765` en **`0 CU` local par défaut** (Google Colab opt-in).

- **Design system « Black Dark Blueprint » & Modern Web Guidance** : **7 feuilles CSS en 7 `@layer`**, accessibilité **WCAG AA** (`>= 4.5:1`), **WCAG 1.4.11** (`>= 3.0:1`) et thème haut contraste **WCAG AAA** (`>= 7.0:1`, `high-contrast` synchronisé avec l'Atlas), hors ligne strict, **`0` style inline JSX** (`style={{...}}`) et **`0` suppression de lint** — politique complète dans [`AGENTS.md`](AGENTS.md).
- **7 vues intégrées (`13` vues fonctionnelles, `21` fichiers `views/`, `18` composants `.tsx`)** : `1 Tableau de bord` (`g d`), `2 Studio` (`g s`), `3 Experts` (`g e` : **5 onglets** `FibCPU`, `FibGPU Local`, `FibGPU Colab`, `FibPolyglotte`, `FibCPUGPU`), `4 Benchmarks` (`g b`), `5 Conformité & .fibc` (`g i` : `Suites tests/`, `Identités`, `Labo sci`, `Inspecteur .fibc` multi-trames), `6 Historique` (`g h`) et **`7 Architecture`** (`g a`, exposant l'[Atlas interactif](architecture/atlas/index.html) sur `/architecture-docs/index.html` et le manifeste via `GET /api/v1/docs/architecture`).
- **Prérequis** : Go 1.26+ et Node.js / npm (compilation automatique de `cockpit/web/`).
- **Démarrage (`127.0.0.1:8765`, `0 CU`, persistance `jsonl` `.bak` par défaut ou `sqlite` WAL)** :
  - Windows : `.\scripts\cockpit.ps1` (`-Build`, `-Rebuild`, `-NoOpen`, `-Port <N>`, `-Store jsonl|sqlite`, `-DataDir <path>`, `-Dev`, `-DevOrigin <url>`)
  - Linux / WSL2 / macOS : `bash scripts/cockpit.sh` (`--build`, `--rebuild`, `--no-open`, `--port <N>`, `--store jsonl|sqlite`, `--data-dir <path>`, `--dev`, `--dev-origin <url>`)
- **Sécurité (`SEC-NET` / `SEC-EXEC` / `SEC-FS` / `SEC-CU`, 6 invariants AST)** :
  - `SEC-NET` : écoute IPv4 strictement sur `127.0.0.1` (`--addr` / `--allow-remote` refusés), validation `Host`/`Origin`/`Sec-Fetch-Site`, jeton 256 bits `X-Cockpit-Token` + tickets de téléchargement à usage unique (30 s), CSP stricte (`style-src 'self'` sur `/`, `connect-src 'none'` sur `/architecture-docs/*`).
  - `SEC-EXEC` : zéro invocation shell dynamique (`cmd /c`, `powershell -Command`, `bash -lc`, `sh -c`), vérifié par AST ([`cockpit/internal/invariants_test.go`](cockpit/internal/invariants_test.go)).
  - `SEC-FS` : confinement par `os.Root` + rejet des liens symboliques (`Lstat` / `os.SameFile`) sur `architecture/atlas/` et les exports (`architecture/presentation.html` strictement hors `os.Root`), interdiction de suppression directe de `.build/revisions`.
  - `SEC-CU` : isolation AST garantissant `0 CU` sur les paquets locaux (`TestZeroCULocalPaths`, `TestNoHybridFlagOutsideColab` bannissant `--target hybrid` hors `internal/colab`), Google Colab strictement opt-in avec double barrière, garde budgétaire et `stop-all`.
- **Vérification locale (`0 CU`)** : `make check` dans [`cockpit/`](cockpit/) (`go vet -tags embed_ui`, `go test -race -tags embed_ui ./...` sur 20 paquets de tests + `web/`, `6/6` invariants AST, `tsc --noEmit`, **22 suites / 125 tests Vitest**) et `make test-e2e` (**4 specs / 11 tests Playwright E2E**).
- **Documentation** : [`cockpit/README.md`](cockpit/README.md) et [`AGENTS.md`](AGENTS.md).

## Organisation

```text
Fibonacci/
├── README.md           vue d'ensemble et navigation du monorepo
├── AGENTS.md           politique Browser Support, Black Dark Blueprint & garde-fous frontend
├── LICENSE             Apache 2.0, pour tout le dépôt
├── NOTICE              droits d'auteur et code tiers
├── .gitignore          règles d'exclusion locales (`.archify/`, artefacts temporaires, tests)
├── architecture/       document d'architecture de solution (SAD condensé, SAD exhaustif MD & PDF 8 SVG, fiches, 25 ADR recensés et présentation HTML 15 diapositives)
│   └── atlas/          portail Web interactif hors ligne (11 artefacts : 5 diagrammes Archify + 6 diagnostics Code Analysis dont `analysis-fibcpugpu-go.html`)
├── cockpit/            Web Cockpit local (README.md, 21 paquets Go, 47 routes REST + 2 SSE = 52 HTTP, SPA React 19 18 composants `.tsx` Black Dark Blueprint `-tags embed_ui`)
├── FibCPU/             FibCalc (README.md, docs/architecture/README.md) — issu de agbruneau/FiboGo
├── FibPolyglotte/      Fib (README.md, contracts/README.md) — issu de agbruneau/FiboPolyGlotte
├── FibGPU/             FibGPU (README.md) — accélération CPU AVX2 (FLINT 3.6.0) et GPU CUDA
├── FibCPUGPU/          FibCPUGPU (README.md, internal/fibc) — 1B..100B local 0 CU, C++20 AVX2 + CUDA 13.0 NTT 3×64b, Milestone DAG, streaming 0..100B, J5 Colab
├── scripts/            lanceurs multiplateformes (`cockpit.ps1`, `cockpit.sh`, `test-consolidated.ps1`, `test-consolidated.sh`)
└── tests/              suite de tests consolidée multi-approches (README.md, 13 cibles, palier ultra, 0 CU)
```

Le [document d'architecture de solution (SAD)](architecture/README.md) — structuré selon le chapitre 17 du *Solutions Architect's Handbook* (4e éd.) — présente l'architecture globale du monorepo, chacune des quatre approches (**25 ADR** au total : 17 `FibCPU`, 6 `FibPolyglotte`, 1 `FibGPU`, 1 `FibCPUGPU`), la [suite de tests consolidée](tests/README.md) et leur [analyse comparative](architecture/analyse-comparative-et-decision.md). Il est complété par une [version détaillée exhaustive en Markdown](architecture/SAD-architecture-detaillee.md), sa [version PDF imprimable](architecture/SAD-architecture-detaillee.pdf) (**8 SVG** vectoriels), une [présentation HTML interactive](architecture/presentation.html) autonome hors ligne (**15 diapositives**) et le [portail Web interactif Atlas (`architecture/atlas/`)](architecture/atlas/index.html) (**11 artefacts hors ligne** : **5 diagrammes Archify** — `213` citations vérifiées — + **6 diagnostics Code Analysis** — `382` fichiers analysés, `73` modules, `170` arêtes, `243` constats, `0` erreur, `0` cycle runtime, révision `f9316d91` du `2026-12-15`, incluant `analysis-fibcpugpu-go.html`, guide dans [`architecture/atlas/README.md`](architecture/atlas/README.md), également consultable dans la vue **Architecture** du Web Cockpit). Chaque projet garde ses propres fichiers de configuration (`.gitignore`, `.gitattributes`, `go.mod`, `package.json`…) dans son dossier ; les commandes se lancent depuis ce dossier.

## Limites de l'intégration

- **Historique.** Les commits et étiquettes d'origine (FibCalc `v3.0.0` à `v5.0.0`, intégration de `FiboGo@6b51364` et `FiboPolyGlotte@18877d5`) restent dans `agbruneau/FiboGo` et `agbruneau/FiboPolyGlotte` ; les hashes antérieurs cités dans leurs documents (comme `0590ab8`) ne se résolvent que là. Les évolutions ultérieures (dont FibCalc `v5.1.0`), FibGPU et FibCPUGPU vivent directement dans l'historique de `agbruneau/Fibonacci`.
- **Issues.** Les issues citées par Fib (`agbruneau/Fib#…`) sont celles de `agbruneau/FiboPolyGlotte` ; l'ancien nom redirige.
- **CI.** Le workflow `FibCPU/.github/workflows/ci.yml` ne s'exécute pas ici : GitHub ne lit que le `.github/` de la racine. Il tourne dans `agbruneau/FiboGo`.
- **Chemins de module Go.** `FibCPU/` (`github.com/agbruneau/Fibonacci/FibCPU`), `FibGPU/` (`github.com/agbruneau/Fibonacci/FibGPU`), `FibCPUGPU/` (`github.com/agbruneau/Fibonacci/FibCPUGPU`), `cockpit/` (`github.com/agbruneau/Fibonacci/cockpit`) et `tests/` (`github.com/agbruneau/Fibonacci/tests`) utilisent tous un chemin de module du monorepo sous `github.com/agbruneau/Fibonacci/`.

## Licence

Tout le dépôt est sous [licence Apache 2.0](LICENSE), © 2026 André-Guy Bruneau. Le code tiers et ses licences sont recensés dans [`NOTICE`](NOTICE). `FibCPU/` garde sa propre copie de `LICENSE` et `NOTICE`, que son image Docker embarque.
