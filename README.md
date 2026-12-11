# Fibonacci

> **Monorepo `agbruneau/Fibonacci` (ici)** · [Architecture globale](architecture/README.md) · [Atlas interactif (`architecture/atlas/`)](architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](FibCPU/README.md) · [`FibPolyglotte/` (Fib)](FibPolyglotte/README.md) · [`FibGPU/`](FibGPU/README.md) · [`cockpit/` (Web Cockpit)](cockpit/README.md) · [`tests/` (Suite consolidée)](tests/README.md)

Trois laboratoires d'expérimentation qui prennent un problème volontairement simple, calculer F(n), comme banc d'essai : la réponse est exactement vérifiable, plusieurs algorithmes se comparent entre eux, et le coût grandit avec n, si bien que tout écart de conception se mesure.

| Projet | Dossier | Dépôt d'origine | En bref |
|---|---|---|---|
| [**FibCalc**](FibCPU/README.md) | [`FibCPU/`](FibCPU/) | [agbruneau/FiboGo](https://github.com/agbruneau/FiboGo) | Calculateur haute performance en Go : Fast Doubling de Takahashi, matrices Strassen-Winograd, FFT Schönhage-Strassen récursive, parallélisme adaptatif, PGO, interface TUI. |
| [**Fib**](FibPolyglotte/README.md) | [`FibPolyglotte/`](FibPolyglotte/) | [agbruneau/FiboPolyGlotte](https://github.com/agbruneau/FiboPolyGlotte) | Une même CLI écrite quatre fois (Go, Rust, TypeScript, Python) sous un contrat commun vérifié à l'octet près. |
| [**FibGPU**](FibGPU/README.md) | [`FibGPU/`](FibGPU/) | *(natif au dépôt)* | Calculateur exact accéléré sur CPU AVX2 (FLINT 3.6.0) et GPU CUDA (`cuFFT` FP64, NTT 2×64 bits + CRT + CUB), orchestré en Go en local (`0 CU`) ou sur Google Colab (opt-in). |

FibCalc et Fib ont été intégrés ici en totalité depuis leur dépôt d'origine (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), où demeure leur historique de commits antérieur ; les évolutions ultérieures (dont FibCalc `v5.1.0` et `ADR-0016`, Fib `ADR-0005`/`0006`, FibGPU, la convergence 100 % binaire `"FIBC"` v1 + notation scientifique `O(1)` et la suite consolidée `tests/`) sont développées directement dans ce dépôt. Les guides [`FibCPU/README.md`](FibCPU/README.md), [`FibPolyglotte/README.md`](FibPolyglotte/README.md), [`FibGPU/README.md`](FibGPU/README.md) et [`tests/README.md`](tests/README.md) détaillent l'installation, l'utilisation, les mesures et l'état vérifié de chaque composant.

## Cloner

```bash
git clone https://github.com/agbruneau/Fibonacci.git
```

## FibCalc (`FibCPU/`)

Calcul de nombres de Fibonacci arbitrairement grands en 100 % binaire (`"FIBC"` v1) et notation scientifique `O(1)` (`-format none|bin|sci`, `-list`, `-range`), chronométré et certifié jusqu'à `n = 10 000 000 000` (`8,80 s` Windows natif / `10,66 s` WSL2 sur 24 threads, `gc=0` — [`ADR-0016`](FibCPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)). Le projet sert aussi de terrain pour la méthode logicielle : Clean Architecture (**23 paquets, 48 arêtes**), tests golden et property-based, **16 ADR** et porte qualité locale.

- **Prérequis** : Go 1.26.1 ou plus (CGO + `libgmp-dev` optionnels pour `-tags gmp`).
- **Démarrage** :

  ```bash
  cd FibCPU
  go build -o fibcalc ./cmd/fibcalc
  ./fibcalc -n 100 -format sci -q
  ```

  Sous Windows : `go build -o fibcalc.exe ./cmd/fibcalc`, puis `.\fibcalc.exe -n 100 -format sci -q`.
- **Porte qualité** : `.\scripts\check.ps1` sous Windows, ou `bash scripts/check.sh` sous Linux/WSL (plancher de couverture 90 %, dernière mesure 93,1 % WSL2 / 93,3 % Windows).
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

## Suite de tests consolidée (`tests/`)

Module Go autonome (`github.com/agbruneau/Fibonacci/tests`, zéro dépendance externe) qui valide la parité binaire FIBC v1, la notation scientifique `O(1)`, les listes en streaming, les identités algébriques et les hautes valeurs (`1M` à `10B`) entre `FibCPU`, `FibPolyglotte` et `FibGPU`, en exécution 100 % locale (`0 CU` strict, aucun appel Google Colab).

- **Démarrage (palier `standard`, `< 30 s`, `0 CU`)** :
  - Windows : `.\scripts\test-consolidated.ps1`
  - Linux / WSL2 : `bash scripts/test-consolidated.sh`
- **Paliers** : `standard` (`1M`, `10M`, défaut), `high` (`+ 100M`, `1B`) et `extreme` (`+ 10B` en streaming `O(1)` RAM).
- **Documentation** : [`tests/README.md`](tests/README.md) (cibles, variables `FIB_TEST_TIER` / `FIB_AUTO_BUILD` / `FIB_REPORT_PATH`, prérequis WSL2/CUDA).

## Web Cockpit (`cockpit/`)

Interface Web locale (`github.com/agbruneau/Fibonacci/cockpit`, **20 paquets Go**, **42 routes REST + 2 SSE** + `/architecture-docs/*` + SPA) pilotant les trois laboratoires, la suite consolidée et la documentation d'architecture depuis un binaire Go `1.26+` embarquant une SPA React `19` (`-tags embed_ui`), servie exclusivement sur la boucle locale `127.0.0.1:8765` en **`0 CU` local par défaut** (Google Colab opt-in).

- **Design system « Black Dark Blueprint » & Modern Web Guidance** : **7 feuilles CSS en 7 `@layer`**, accessibilité **WCAG AA** (`>= 4.5:1`), **WCAG 1.4.11** (`>= 3.0:1`) et thème haut contraste **WCAG AAA** (`>= 7.0:1`, `high-contrast` synchronisé avec l'Atlas), hors ligne strict, **`0` style inline JSX** (`style={{...}}`) et **`0` suppression de lint** — politique complète dans [`AGENTS.md`](AGENTS.md).
- **7 vues intégrées (`12` vues fonctionnelles)** : `1 Tableau de bord` (`g d`), `2 Studio` (`g s`), `3 Experts` (`g e` : onglets `FibCPU`, `FibGPU Local`, `FibGPU Colab`, `FibPolyglotte`), `4 Benchmarks` (`g b`), `5 Conformité & .fibc` (`g i` : `Suites tests/`, `Identités`, `Labo sci`, `Inspecteur .fibc` multi-trames), `6 Historique` (`g h`) et **`7 Architecture`** (`g a`, exposant l'[Atlas interactif](architecture/atlas/index.html) sur `/architecture-docs/index.html` et le manifeste via `GET /api/v1/docs/architecture`).
- **Prérequis** : Go 1.26+ et Node.js / npm (compilation automatique de `cockpit/web/`).
- **Démarrage (`127.0.0.1:8765`, `0 CU`, persistance `jsonl` `.bak` par défaut ou `sqlite` WAL)** :
  - Windows : `.\scripts\cockpit.ps1` (`-Build`, `-Rebuild`, `-NoOpen`, `-Port <N>`, `-Store jsonl|sqlite`, `-DataDir <path>`, `-Dev`, `-DevOrigin <url>`)
  - Linux / WSL2 / macOS : `bash scripts/cockpit.sh` (`--build`, `--rebuild`, `--no-open`, `--port <N>`, `--store jsonl|sqlite`, `--data-dir <path>`, `--dev`, `--dev-origin <url>`)
- **Sécurité (`SEC-NET` / `SEC-EXEC` / `SEC-FS` / `SEC-CU`)** :
  - `SEC-NET` : écoute IPv4 strictement sur `127.0.0.1` (`--addr` / `--allow-remote` refusés), validation `Host`/`Origin`/`Sec-Fetch-Site`, jeton 256 bits `X-Cockpit-Token` + tickets de téléchargement à usage unique (30 s), CSP stricte (`style-src 'self'` sur `/`, `connect-src 'none'` sur `/architecture-docs/*`).
  - `SEC-EXEC` : zéro invocation shell dynamique (`cmd /c`, `powershell -Command`, `bash -lc`, `sh -c`), vérifié par AST ([`cockpit/internal/invariants_test.go`](cockpit/internal/invariants_test.go)).
  - `SEC-FS` : confinement par `os.Root` + rejet des liens symboliques (`Lstat` / `os.SameFile`) sur `architecture/atlas/` et les exports (`architecture/presentation.html` strictement hors `os.Root`), interdiction de suppression directe de `.build/revisions`.
  - `SEC-CU` : isolation AST garantissant `0 CU` sur les paquets locaux (`TestZeroCULocalPaths`), Google Colab strictement opt-in avec double barrière, garde budgétaire et `stop-all`.
- **Vérification locale (`0 CU`)** : `make check` dans [`cockpit/`](cockpit/) (`go vet -tags embed_ui`, `go test -race -tags embed_ui ./...` sur 19 paquets de tests, `tsc --noEmit`, **19 suites / 102 tests Vitest**) et `make test-e2e` (**4 specs / 11 tests Playwright E2E**).
- **Documentation** : [`cockpit/README.md`](cockpit/README.md) et [`AGENTS.md`](AGENTS.md).

## Organisation

```text
Fibonacci/
├── README.md           vue d'ensemble et navigation du monorepo
├── AGENTS.md           politique Browser Support, Black Dark Blueprint & garde-fous frontend
├── LICENSE             Apache 2.0, pour tout le dépôt
├── NOTICE              droits d'auteur et code tiers
├── .gitignore          règles d'exclusion locales (`.archify/`, artefacts temporaires, tests)
├── architecture/       document d'architecture de solution (SAD condensé, SAD exhaustif MD & PDF, fiches et présentation HTML)
│   └── atlas/          portail Web interactif hors ligne (5 diagrammes Archify + 5 diagnostics Code Analysis)
├── cockpit/            Web Cockpit local (README.md, 20 paquets Go, 42 routes REST + 2 SSE, SPA React 19 Black Dark Blueprint `-tags embed_ui`)
├── FibCPU/             FibCalc (README.md, docs/architecture/README.md) — issu de agbruneau/FiboGo
├── FibPolyglotte/      Fib (README.md, contracts/README.md) — issu de agbruneau/FiboPolyGlotte
├── FibGPU/             FibGPU (README.md) — accélération CPU AVX2 (FLINT 3.6.0) et GPU CUDA
├── scripts/            lanceurs multiplateformes (`cockpit.ps1`, `cockpit.sh`, `test-consolidated.ps1`, `test-consolidated.sh`)
└── tests/              suite de tests consolidée multi-approches (README.md, 0 CU)
```

Le [document d'architecture de solution (SAD)](architecture/README.md) — structuré selon le chapitre 17 du *Solutions Architect's Handbook* (4e éd.) — présente l'architecture globale du monorepo, chacune des trois approches, la [suite de tests consolidée](tests/README.md) et leur [analyse comparative](architecture/analyse-comparative-et-decision.md). Il est complété par une [version détaillée exhaustive en Markdown](architecture/SAD-architecture-detaillee.md), sa [version PDF imprimable](architecture/SAD-architecture-detaillee.pdf), une [présentation HTML interactive](architecture/presentation.html) autonome hors ligne et le [portail Web interactif Atlas (`architecture/atlas/`)](architecture/atlas/index.html) (**5 diagrammes Archify** + **5 diagnostics Code Analysis**, guide dans [`architecture/atlas/README.md`](architecture/atlas/README.md), également consultable dans la vue **Architecture** du Web Cockpit). Chaque projet garde ses propres fichiers de configuration (`.gitignore`, `.gitattributes`, `go.mod`, `package.json`…) dans son dossier ; les commandes se lancent depuis ce dossier.

## Limites de l'intégration

- **Historique.** Les commits et étiquettes d'origine (FibCalc `v3.0.0` à `v5.0.0`, intégration de `FiboGo@6b51364` et `FiboPolyGlotte@18877d5`) restent dans `agbruneau/FiboGo` et `agbruneau/FiboPolyGlotte` ; les hashes antérieurs cités dans leurs documents (comme `0590ab8`) ne se résolvent que là. Les évolutions ultérieures (dont FibCalc `v5.1.0`) et FibGPU vivent directement dans l'historique de `agbruneau/Fibonacci`.
- **Issues.** Les issues citées par Fib (`agbruneau/Fib#…`) sont celles de `agbruneau/FiboPolyGlotte` ; l'ancien nom redirige.
- **CI.** Le workflow `FibCPU/.github/workflows/ci.yml` ne s'exécute pas ici : GitHub ne lit que le `.github/` de la racine. Il tourne dans `agbruneau/FiboGo`.
- **Chemins de module Go.** `FibCPU/` (`github.com/agbruneau/Fibonacci/FibCPU`), `FibGPU/` (`github.com/agbruneau/Fibonacci/FibGPU`), `cockpit/` (`github.com/agbruneau/Fibonacci/cockpit`) et `tests/` (`github.com/agbruneau/Fibonacci/tests`) utilisent tous un chemin de module du monorepo sous `github.com/agbruneau/Fibonacci/`.

## Licence

Tout le dépôt est sous [licence Apache 2.0](LICENSE), © 2026 André-Guy Bruneau. Le code tiers et ses licences sont recensés dans [`NOTICE`](NOTICE). `FibCPU/` garde sa propre copie de `LICENSE` et `NOTICE`, que son image Docker embarque.
