# Web Cockpit (`cockpit/`)

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · [`FibGPU/`](../FibGPU/README.md) · [`FibCPUGPU/`](../FibCPUGPU/README.md) · **`cockpit/` (ici)** · [`tests/` (Suite consolidée)](../tests/README.md)

Interface Web locale (`github.com/agbruneau/Fibonacci/cockpit`) qui pilote en boîte noire les quatre laboratoires du monorepo (`FibCPU/` certifié `100B` selon ADR-0017, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/` jusqu'à `100B` en mode `ram`/`spill-odirect`), la suite consolidée `tests/` et le portail [Atlas interactif](../architecture/atlas/index.html) (**11 artefacts** : `5` diagrammes Archify + `6` diagnostics Code Analysis dont `analysis-fibcpugpu-go.html`) depuis un binaire Go `1.26+` autonome embarquant une SPA React `19` (`-tags embed_ui`).

> **Garantie stricte `0 CU` par défaut :** le serveur écoute exclusivement sur la boucle locale IPv4 `127.0.0.1` et n'invoque jamais Google Colab au démarrage ni sur les cibles locales. Toute exécution Colab est opt-in explicite avec double barrière (`colab_enabled && confirmed_cu_optin`), garde budgétaire (`warn_cu = 25`, `soft_block_cu = 30`) et arrêt d'urgence `stop-all`.

## Architecture

- **Backend Go (`1.26+`, CGO-free)** : **21 paquets Go** (`20` paquets avec tests unitaires/d'intégration, incluant `internal/adapters/fibcpugpu`, plus `web/` pour l'embarquement `embed_ui`), **52 routes HTTP** au total :
  - **`47` routes REST `/api/v1/*`** (dont les `5` routes `/api/v1/fibcpugpu/{doctor,range,stride,stream,calibrate}`, les builds multi-étapes sans shell `FibCPUGPU` et `POST /api/v1/fibc/verify` avec sélecteur de vérificateur CLI `fibgpu` ou `fibcpugpu`) + **`2` flux SSE `/api/v1/*`** (`GET /api/v1/jobs/{id}/events`, `GET /api/v1/telemetry/stream`) = **`49` endpoints `/api/v1/*`** ;
  - **`2` routes statiques confinées** (`GET /architecture-docs`, `GET /architecture-docs/{path...}`) servant `architecture/atlas/` en lecture seule (`11` artefacts : `5` diagrammes Archify + `6` diagnostics Code Analysis dont `fibcpugpu-go`) ;
  - **`1` route SPA** (`GET /`) injectant le jeton dans `index.html` (et renvoyant `404` JSON sur tout asset absent sans jamais fuiter `__COCKPIT_TOKEN__`).
- **Temps réel & contrats** : **16 événements SSE** (`job.snapshot`, `job.state`, `target.started`, `target.phase`, `target.progress`, `target.log`, `suite.test`, `bench.iteration`, `telemetry.host`, `telemetry.gpu`, `locks.updated`, `target.completed`, `expert.completed`, `parity.evaluated`, `job.completed`, `colab.sessions`), **`22` codes `ErrorCode`**, **`16` actions `ErrorActionID`**, estimation RAM pré-vol alignée sur `FibCPU` ADR-0017 (`100B`, ~39,7 Gio Direct RAM), journalisation persistante (`PersistingEventSink`) et réconciliation post-crash (`ERR_SERVER_RESTARTED`).
- **Persistance (`jsonl` par défaut ou `sqlite`)** : stockage local dans `.cockpit-data/` (`JSONLStore` avec rotation `.bak` ou `SQLiteStore` pure Go WAL `modernc.org/sqlite` avec migration idempotente depuis JSONL), records locaux suivis de **`1M` à `100B`** (incluant **`50B`** et **`100B`**), détection Colab couvrant `FibGPU` et `FibCPUGPU` (`colab`/`hybrid`) et quota disque par défaut `5 Gio` (`config.json`).
- **Frontend SPA (`cockpit/web/`)** : React `19`, Vite `6`, TypeScript `5.8` (`"target": "ES2023"`), **0 dépendance UI/CSS externe**, **hors ligne strict** :
  - **7 vues principales** (`g d` / `1` `Tableau de bord`, `g s` / `2` `Studio`, `g e` / `3` `Experts`, `g b` / `4` `Benchmarks`, `g i` / `5` `Conformité & .fibc`, `g h` / `6` `Historique`, `g a` / `7` `Architecture`) ;
  - **13 vues fonctionnelles** réparties sur **21 fichiers `views/`** couvrant intégralement les 4 approches :
    - `DashboardView` (scénarios guidés 4 approches à 0 CU et records `1M..100B`) et `StudioView` (sélection rapide `Sélectionner 4 approches`, 5 fichiers modulaires) ;
    - `ExpertsView` regroupant **`5` onglets** (`FibCPU`, `FibGPU Local (0 CU)`, `FibGPU Colab (Opt-in)` `+ 4` sous-panneaux `views/colab/`, `FibCPUGPU (C2-C5 · 0 CU)` avec pré-remplissage Colab/Hybride à 0 CU sans auto-soumission, `FibPolyglotte`) ;
    - `BenchmarksView` couvrant les paliers `standard`, `high`, `extreme` et `ultra` (`50B`/`100B`), les options locales `FibCPUGPU` (`threads`, `spill`) et les cibles Colab opt-in `fibgpu:colab:*` et `fibcpugpu:colab:{cpu,cuda}` ;
    - `ConformanceView` regroupant `4` onglets : `Suites tests/ (0 CU)`, `Identités croisées` (4 approches par défaut et opt-in `allow_large_tmp_export` dès `N > 100M` jusqu'à `1B`), `Labo sci O(1)` (sélecteur de cibles locales sur les 4 approches) et `Inspecteur .fibc/.fibc.zst` multi-trames (`fibcapi` expose en lecture seule `exports/`, `FibGPU/contracts`, `FibPolyglotte/contracts` et `FibCPUGPU/contracts` (`fibcpugpu-contracts`), avec sélecteur CLI `fibgpu verify --json` ou `fibcpugpu verify --json` prenant aussi en charge les formats `.fibs` (`"FIBS"` v1) et `.fibm` (`"FIBM"` v1)) ;
    - `HistoryView` (filtre complet incluant `fibcpugpu:colab:{cpu,cuda}` et `fibcpugpu:hybrid`, relecture dédiée vers `FibGPU Colab` ou `FibCPUGPU` à 0 CU, duel d'état vide 100M incluant `fibcpugpu:cpu`) ;
  - **18 composants `.tsx`** (`14` dans `components/` : `ActiveJobBar`, `AppShell`, `ColabConfirmModal`, `ColabTopbarBanner`, `DataTable`, `ErrorActionBanner`, `ErrorBoundary`, `JobsDrawer`, `KeyboardHelpModal`, `<LogViewer>` virtualisé sur `LogRingBuffer` `O(1)`, `<ModalDialog>` sur `<dialog>` natif, `StatusBadge`, `StudioSpeedupChart`, `<TabList>` APG ; plus `4` graphiques SVG dans `components/charts/` : `BoxBarChart`, `GpuSparkline`, `LogLogChart`, `MaxRoeGauge`) et **8 hooks** (`4` providers dans `CockpitProvider` : `Env`, `Jobs`, `NavUi`, `Telemetry`).

## Design system « Black Dark Blueprint » & Modern Web Guidance

Les règles frontend et le support navigateur sont verrouillés dans [`AGENTS.md`](../AGENTS.md) :

- **7 feuilles CSS structurées en 7 `@layer`** (`reset, tokens, base, layout, components, views, utilities`), `@container`, `color-scheme`, `dvh`/`dvw`, `<dialog>`, `<search>`, `:user-invalid`, `:has()`, `AbortSignal.timeout`/`any`, `event.isComposing`, `toSorted()` et dégradations gracieuses `@supports` (`closedby`, `scrollbar-color`, `content-visibility`, `startViewTransition`).
- **Accessibilité WCAG** : contraste texte AA `>= 4.5:1` (`--accent-gpu-text`, `--accent-rose-text`, `--accent-colab`), non-texte WCAG 1.4.11 `>= 3.0:1` (`--border-control`, `--focus-ring`), thème haut contraste `[data-theme="high-contrast"]` WCAG AAA `>= 7.0:1` synchronisé en temps réel avec l'iframe Atlas (`postMessage` même origine), et support `@media (forced-colors: active)` + `prefers-reduced-motion` (grille blueprint désactivée en HC et `forced-colors`).
- **Discipline stricte** : **`0` prop JSX `style={{...}}`** dans `cockpit/web/src/` (seule exception CSSOM : `--lv-total-h` et `--lv-offset-y` dans `LogViewer.tsx` via `style.setProperty`, compatible CSP `style-src 'self'`), **`0` suppression de lint** (`@ts-ignore`, `@ts-expect-error`, `eslint-disable`, `nolint`, `nosec`).

## Sécurité et invariants mécanisés

Six invariants AST/portabilité sont verrouillés dans [`internal/invariants_test.go`](internal/invariants_test.go) (`TestCockpitInvariants`, `6/6`) :

| Domaine | Contrôles appliqués |
|---|---|
| **`SEC-NET` (Réseau & HTTP)** | Écoute IPv4 `127.0.0.1` uniquement (`--addr` et `--allow-remote` rejetés en code `2`), validation `Host`/`Origin`/`Sec-Fetch-Site`, zéro `Access-Control-Allow-Origin`, jeton 256 bits `X-Cockpit-Token` (jamais en paramètre d'URL `?token=`), tickets de téléchargement opaques à usage unique (`30 s`), CSP stricte (`style-src 'self'`, `frame-ancestors 'none'` sur `/` ; `connect-src 'none'` et `X-Frame-Options: SAMEORIGIN` restreints à `/architecture-docs/*`). |
| **`SEC-EXEC` (Exécution)** | Zéro invocation shell dynamique (`cmd /c`, `powershell -Command`, `bash -lc`, `sh -c` hors wrapper PGID constant audité), vérifié par `TestNoShellInjection`. |
| **`SEC-FS` (Système de fichiers)** | Confinement `os.Root` + rejet des liens symboliques (`Lstat` / `os.SameFile`) sur `architecture/atlas/` et les exports/uploads ; `architecture/presentation.html` strictement hors `os.Root` ; interdiction de supprimer directement `FibPolyglotte/.build/revisions` (`TestNoDirectRevisionsDeletion`). |
| **`SEC-CU` (Isolation 0 CU)** | Isolation AST des paquets locaux (`TestZeroCULocalPaths` : zéro import `internal/colab` ni `--target colab|hybrid`), bannissement strict de `--target hybrid` hors `internal/colab/` (`TestNoHybridFlagOutsideColab`), `colab_enabled = false` par défaut, double barrière opt-in et `POST /api/v1/colab/stop-all` toujours disponible. |
| **`P1` & `NFR-PORT-01`** | Zéro import vers `FibCPU`/`FibGPU`/`FibCPUGPU`/`FibPolyglotte`/`tests/internal` (`TestNoNeighborInternalImports`) ; [`scripts/cockpit.ps1`](../scripts/cockpit.ps1) vérifié pur ASCII 7 bits LF sans BOM compatible Windows PowerShell 5.1 (`TestCockpitPS1IsPS51ASCII`). |

## Démarrage et options des lanceurs

Prérequis : **Go 1.26+** et **Node.js / npm** (compilation automatique de `cockpit/web/`).

### Windows (PowerShell 5.1 ou PowerShell 7+)

```powershell
# Compiler (si absent ou périmé) et lancer sur http://127.0.0.1:8765 (0 CU)
.\scripts\cockpit.ps1

# Compiler l'UI et le binaire Go (-tags embed_ui) sans démarrer le serveur
.\scripts\cockpit.ps1 -Build

# Recompilation complète forcée, port personnalisé, backend SQLite, sans ouvrir le navigateur
.\scripts\cockpit.ps1 -Rebuild -Port 8780 -Store sqlite -NoOpen
```

### Linux / WSL2 / macOS (Bash)

```bash
# Compiler (si absent ou périmé) et lancer sur http://127.0.0.1:8765 (0 CU)
bash scripts/cockpit.sh

# Compiler sans démarrer
bash scripts/cockpit.sh --build

# Recompilation forcée, port personnalisé, backend SQLite, sans ouvrir le navigateur
bash scripts/cockpit.sh --rebuild --port 8780 --store sqlite --no-open
```

### Options complètes (`scripts/cockpit.ps1` / `scripts/cockpit.sh`)

| PowerShell (`cockpit.ps1`) | Bash (`cockpit.sh`) | Défaut | Effet |
|---|---|---|---|
| `-Port <N>` | `--port <N>` | `8765` | Port TCP local sur `127.0.0.1` (`0` = port éphémère). |
| `-NoOpen` | `--no-open` | *(désactivé)* | N'ouvre pas automatiquement le navigateur au démarrage. |
| `-Dev` | `--dev` | *(désactivé)* | Mode développement opt-in Vite (`--dev` + `.dev-token` + `--dev-origin`). |
| `-DevOrigin <url>` | `--dev-origin <url>` | `http://127.0.0.1:5173` | Origine Vite autorisée lorsque `-Dev` / `--dev` est actif. |
| `-Store <jsonl\|sqlite>` | `--store <jsonl\|sqlite>` | `jsonl` | Backend de persistance (`jsonl` ou `sqlite` pure Go avec migration idempotente). |
| `-DataDir <path>` | `--data-dir <path>` | `cockpit/.cockpit-data` | Répertoire persistant des runs, journaux, exports et `config.json`. |
| `-Build` | `--build` | *(désactivé)* | Compile l'UI (si absente/périmée) et le binaire Go (`-tags embed_ui`), puis quitte. |
| `-Rebuild` | `--rebuild` | *(désactivé)* | Force une recompilation complète de l'UI et du binaire Go. |

Le binaire `cockpit/build/cockpit(.exe)` accepte en plus `--root <path>`, `--max-upload-bytes <N>` (défaut `1 Gio`), `--open` et `--version`.

## Build et vérifications (`0 CU`)

Depuis `cockpit/` (compiler d'abord l'UI `web/dist/` avant d'exécuter `go test -tags embed_ui` si absente) :

```bash
# Build complet (UI Vite + binaire Go -tags embed_ui avec Version/Commit)
make build

# Porte complète Go + TypeScript + Vitest (0 CU)
make check

# Suites E2E Playwright (4 specs, 11 tests, 0 CU)
make test-e2e
```

Équivalents directs (Windows PowerShell 5.1 / Linux / WSL2) :

```powershell
# Frontend : build, typage strict ES2023, suites Vitest et 4 specs E2E Playwright (0 CU)
npm --prefix web run build
npm --prefix web run typecheck
npm --prefix web run test
npm --prefix web run test:e2e

# Backend Go : vet et 20 paquets testés + web/ (incluant TestCockpitInvariants 6/6) avec -race -tags embed_ui
go vet -tags embed_ui ./...
go test -race -tags embed_ui -shuffle=on -count=1 ./...
```

## Organisation du dossier

```text
cockpit/
├── README.md           ce guide
├── Makefile            cibles dev, build, build-ui, build-go, test, test-win, test-e2e, check, clean
├── go.mod, go.sum      module github.com/agbruneau/Fibonacci/cockpit (Go 1.26+)
├── cmd/cockpit/        point d'entrée serveur loopback 127.0.0.1 et arrêt gracieux
├── internal/
│   ├── api/            47 REST + 2 SSE + /architecture-docs*, sécurité CSP/Host/Origin/Token/Tickets
│   ├── adapters/       adaptateurs FibCPU (100B ADR-0017), FibPolyglotte, FibGPU local, FibCPUGPU (incl. fibcpugpu verify), identités croisées et suites tests/
│   ├── colab/          orchestration Colab opt-in isolée (décodage dual FibGPU v2 / FibCPUGPU v1), budget CU et stop-all
│   ├── config/         configuration persistée, 22 ErrorCode, 16 ErrorActionID
│   ├── discovery/      découverte locale 0 CU des chaînes d'outils, builds multi-étapes sans shell (FibCPUGPU), binaires et refs Git
│   ├── docsapi/        accès os.Root lecture seule à architecture/atlas/ (11 artefacts : 5 diagrammes + 6 diagnostics dont fibcpugpu-go, SEC-FS-01)
│   ├── fibcapi/        inspection streaming O(1) RAM .fibc/.fibc.zst, confinement exports/ et contrats (FibGPU, FibPolyglotte, FibCPUGPU `fibcpugpu-contracts`), sci O(1)
│   ├── preflight/      estimateur RAM/VRAM (FibCPU ADR-0017 100B) et règles statiques D2 pré-vol
│   ├── proc/           exécution sans shell (SEC-EXEC-01), PGID WSL, rédaction de secrets
│   ├── scheduler/      file d'exécution, verrous CPU/GPU/Colab/Build, campagnes benchmarks 4 approches (incl. options FibCPUGPU)
│   ├── store/          persistance JSONL (.bak) et SQLite WAL pure Go, records 1M..100B (dont 50B/100B), détection Colab 4 approches + export
│   ├── telemetry/      télémétrie hôte/GPU temps réel et diffusion locks.updated
│   └── invariants_test.go  6 invariants statiques AST & portabilité (TestCockpitInvariants)
├── tools/              pont TypeScript FibPolyglotte (fibpoly_bridge.ts)
└── web/                SPA React 19 / Vite 6 (src/, e2e/, embed.go `-tags embed_ui`)
```

## Licence

`cockpit/` est distribué sous [licence Apache 2.0](../LICENSE), la licence globale du dépôt `agbruneau/Fibonacci`. Voir [`LICENSE`](../LICENSE) et [`NOTICE`](../NOTICE) à la racine.
