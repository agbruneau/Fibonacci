# Refonte Web Cockpit « Black Dark Blueprint » — Plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Livrer l'Approche A complète — design system Black Dark Blueprint (AA/AAA/1.4.11), primitives Modern Web Guidance hors ligne, refonte des 12 vues et 4 graphiques SVG, harmonisation du portail Atlas + 10 artefacts HTML + `presentation/styles.css`, et correctifs/contrats backend Go P0/P1.

**Architecture:** Exécution en **3 vagues parallèles sans collision de fichiers** (`/swarm`) sur la pile existante Go 1.26 CGO-free (`embed_ui`) + React 19 / Vite 6 + Atlas vanilla (`file://` et HTTP) + artefacts Archify 3.3.5. La Vague 1 lance en parallèle le backend Go (1A : Tasks 1→2→3), les pages Web sous-jacentes (1B : Tasks 4∥5) et la fondation frontend (1C : Tasks 6→7→8) ; la Vague 2 parallélise les 12 vues en 2 groupes disjoints (Tasks 9∥10) ; la Vague 3 scelle le build intégré, les suites E2E Playwright, les captures visuelles et la contre-vérification (Task 11).

**Tech Stack:** Go 1.26 (CGO-free, `os.Root`, `modernc.org/sqlite`, `net/http` ServeMux, SSE), TypeScript 5.8 (`ES2023`), React 19, Vite 6, CSS natif (`@layer`, `@container`, `<dialog>`, `color-scheme`), Vitest + Testing Library + jsdom 26, Playwright, PowerShell 5.1.

**Spec:** `docs/superpowers/specs/2026-12-11-cockpit-black-dark-blueprint-design.md`

---

## Global Constraints

- **0 CU strict (`SEC-CU-01`)** : `colab_enabled == false` par défaut ; double barrière (`colab_enabled && confirmed_cu_optin`) en pré-vol et exécution ; `POST /api/v1/colab/stop-all` toujours autorisé (`--yes`) ; 0 import `internal/colab` dans les paquets locaux (`TestZeroCULocalPaths`) ; 0 appel Colab durant toute la vérification.
- **Sécurité locale (`SEC-NET-01/02`, `SEC-EXEC-01`, `SEC-FS-01/02`, `SEC-LOG-01`, `P1`, `NFR-PORT-01`)** : `127.0.0.1` IPv4 loopback seul ; 0 `Access-Control-Allow-Origin` ; rejet `?token=` ; `X-Frame-Options: DENY` partout sauf `/architecture-docs/*` (`SAMEORIGIN`) ; `architecture/presentation.html` strictement hors `os.Root` ; 0 shell (`TestNoShellInjection`) ; 0 import voisin (`TestNoNeighborInternalImports`) ; `scripts/cockpit.ps1` ASCII 7-bit LF PS 5.1 ; `TestCockpitInvariants` (5/5) et `len(config.AllErrorCodes()) == 22` toujours verts.
- **CSP exacte** : SPA/API `default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'` + en-têtes compagnons (`Referrer-Policy: no-referrer`, `Permissions-Policy: camera=(), geolocation=(), microphone=()`, `Cross-Origin-Opener-Policy: same-origin`, `Cross-Origin-Resource-Policy: same-origin`, `Vary: Sec-Fetch-Dest, Sec-Fetch-Mode, Sec-Fetch-Site`). `/architecture-docs/*` conserve `docsCSPHeaderValue` exact (`connect-src 'none'`).
- **Politique MWG & Offline** : Baseline Widely Available sans fallback ; Newly/Limited uniquement avec `@supports` ou fallback JS maison ≤ 20 L ; **0 CDN / 0 requête externe / 0 nouvelle dépendance npm lourde** ; **0 édition du JS Archify 3.3.5** dans les 10 artefacts ; compatibilité `file://` intacte ; `tsconfig.json` en `ES2023`.
- **Tokens & CSS** : préserver les déclarations littérales vérifiées par `tokensAndConfig.test.ts` (`--bg-void: #05070B;`, `--accent-gpu: #A855F7;`, `--accent-rose: #F43F5E;`, `--accent-rose: #FB7185;`, `--topbar-h: 48px;`, etc.) ; texte AA ≥ `4.5:1` (`--accent-gpu-text: #C084FC`, `--accent-rose-text: #FB7185`, `--accent-colab: #2DD4BF`), non-texte 1.4.11 ≥ `3.0:1` (`--border-control: #64748B`), HC AAA ≥ `7.0:1` (`--accent-gpu-text: #E9D5FF`, `--accent-rose-text: #FDA4AF`, `--accent-colab: #5EEAD4`, badges HC `#000000`) ; grille blueprint désactivée en HC et `forced-colors` ; **0 prop JSX `style={{...}}`** dans `cockpit/web/src/` (exception CSSOM unique : `--lv-total-h` et `--lv-offset-y` dans `LogViewer.tsx` via `ref.current.style.setProperty`) ; **0 `@ts-ignore`/`eslint-disable`/`nolint`**.
- **Shell de vérification** : Windows PowerShell 5.1 — jamais `&&` ni `||` (enchaîner avec `; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }`).

## Review Focus

1. **Rollback concurrent `LockManager` sous 2e job local actif** — Un job local annulé pendant l'attente de `GPULocal`/`CPUSlots` ne doit décrémenter `buildReaders` qu'une seule fois afin qu'un `build` concurrent ne brise pas `buildMu`. *(Épinglé dans Task 1 : `TestLockManagerCancelRollbackNoDoubleBuildReaderDecrement`.)*
2. **Résultat partiel `differentiel.ts` exit 3 & routage `fibpoly_bench` vs `bench`** — Même sur `runErr != nil`, `expert.completed` et `JobRecord.extra_result` doivent livrer les groupes symétriques et `extra_kind: "fibpoly_bench"` doit distinguer `FibPolyExpertView` de `BenchmarksView`. *(Épinglé dans Task 3 : `TestExpertCompletedEmittedAndPersistedOnDifferentielExit3` et Task 10 : `fibpoly_expert_renders_partial_differentiel_groups_on_exit_3`.)*
3. **Origine hostile / `"null"` / `file://` sur `postMessage` & non-fuite de jeton SPA sur asset absent** — `fibonacci:theme-sync` provenant d'une autre origine ou `"null"` doit être ignoré silencieusement (et sans erreur sous `file://`), et `GET /assets/missing.js` ou `/favicon.ico` doit retourner `404` sans `index.html` ni `__COCKPIT_TOKEN__`. *(Épinglé dans Task 3 : `TestHandleSPAReturns404WithoutTokenLeakOnMissingAssets`, Task 4 : `atlas_rejects_cross_origin_and_null_theme_sync`, Task 5 : `artifacts_ignore_untrusted_origin_and_preserve_present_mode`.)*
4. **Faux flash `0.00 CU` / `Solde CU bas` avant premier `Usage` & rejet fail-fast benchmark Colab mixte (0 CU)** — `cu_balance: null` ne doit jamais déclencher l'alerte solde bas, et une campagne `cpu-flint` + `cuda-ntt` avec `remote_build: true` doit échouer en `422 ERR_USAGE` au pré-vol avec `0` invocation CLI Colab. *(Épinglé dans Task 1 : `TestPreflightBenchmarkRejectsMixedColabIncompatibleOptionsFailFast`, Task 3 : `TestColabStreamEmitsNullBalanceBeforeFirstUsage`, Task 8 : `colab_topbar_banner_shows_dash_not_low_balance_when_cu_balance_is_null`.)*
5. **Touche `Space` hors `LogViewer`, sélection texte débordante hors `<dialog>`, et rafale 10 000 lignes SSE** — `Space` ne doit pas bloquer le scroll hors `LogViewer` ; un `pointerdown` à l'intérieur d'un `<dialog>` suivi d'un `pointerup` sur le backdrop ne doit pas fermer la modale ; `LogViewer` à 10 000 lignes doit rester `< 80` nœuds DOM sans `Array.shift()` ni prop JSX `style={{`. *(Épinglé dans Task 6 : `ring_buffer_push_10000_is_o1_circular_without_shift`, Task 7 : `space_shortcut_only_prevents_default_when_log_viewer_active`, Task 8 : `modal_dialog_ignores_inside_drag_backdrop_up_and_log_viewer_caps_dom_nodes`.)*

---

## File Structure & Carte d'isolation des vagues

| Vague / Piste | Task | Fichiers possédés (exclusifs dans sa vague) | Dépend de |
| :--- | :---: | :--- | :---: |
| **1A — Go Core** | 1 | `cockpit/internal/config/{types.go,config_test.go}`, `cockpit/internal/proc/{redact.go,proc_test.go}`, `cockpit/internal/preflight/{preflight.go,rules_d2.go,estimator.go,preflight_test.go}`, `cockpit/internal/store/{store.go,jsonl.go,jsonl_test.go,sqlite.go,sqlite_test.go}`, `cockpit/internal/scheduler/{locks.go,job.go,scheduler.go,benchmark.go,scheduler_test.go,benchmark_test.go}` | — |
| **1A — Go Services** | 2 | `cockpit/internal/telemetry/{telemetry.go,telemetry_test.go}`, `cockpit/internal/colab/{session.go,adapter.go,adapter_test.go}`, `cockpit/internal/adapters/{exitnorm.go,exitnorm_test.go}`, `cockpit/internal/adapters/fibcpu/{adapter.go,calibration.go,adapter_test.go}`, `cockpit/internal/adapters/fibgpu/{adapter.go,verify.go,adapter_test.go}`, `cockpit/internal/adapters/fibpoly/{adapter.go,adapter_test.go}`, `cockpit/internal/fibcapi/{stream.go,stream_test.go}` | Task 1 |
| **1A — Go API/Main** | 3 | `cockpit/internal/api/{server.go,security.go,sse.go,colab_stream.go,handlers_runs.go,handlers_experts.go,handlers_fibc.go,handlers_colab.go,handlers_env.go,api_test.go,colab_api_test.go,docs_test.go,security_test.go,sse_test.go}`, `cockpit/cmd/cockpit/{main.go,main_test.go}` | Task 2 |
| **1B — Atlas Portal** | 4 | `architecture/atlas/{index.html,styles.css,app.js,README.md}`, `architecture/presentation/styles.css`, `architecture/scripts/verify-atlas-portal.mjs` (nouveau test Node) | — |
| **1B — 10 Artefacts** | 5 | `architecture/atlas/artifacts/*.html` (10 fichiers), `architecture/scripts/harmonize-atlas-artifacts.mjs` (nouveau script idempotent + mode `--check`) | — |
| **1C — Web Core** | 6 | `AGENTS.md` (nouveau), `cockpit/web/{index.html,tsconfig.json}`, `cockpit/web/src/main.tsx`, `cockpit/web/src/styles/{index.css,tokens.css,base.css,layout.css,components.css,views.css,utilities.css}`, `cockpit/web/src/types/{api.ts,sse.ts}`, `cockpit/web/src/api/{client.ts,sse.ts}`, `cockpit/web/src/lib/{ringBuffer.ts,errors.ts}`, `cockpit/web/src/__tests__/{tokensAndConfig.test.ts,apiAndSse.test.ts,ringBuffer.test.ts}` | — |
| **1C — Web State** | 7 | `cockpit/web/src/lib/hashRouter.ts`, `cockpit/web/src/hooks/{useCockpitState.tsx,useNavUi.tsx,useEnv.tsx,useJobs.tsx,useTelemetry.tsx,useTelemetryStream.ts,useJobStream.ts,useKeyboardShortcuts.ts}`, `cockpit/web/src/__tests__/{ringBufferAndShortcuts.test.tsx,stateAndRouting.test.tsx}` | Task 6 |
| **1C — Web UI Kit** | 8 | `cockpit/web/src/components/{AppShell.tsx,ColabTopbarBanner.tsx,ColabConfirmModal.tsx,ActiveJobBar.tsx,DataTable.tsx,ErrorActionBanner.tsx,ErrorBoundary.tsx,JobsDrawer.tsx,KeyboardHelpModal.tsx,LogViewer.tsx,ModalDialog.tsx,StatusBadge.tsx,TabList.tsx}`, `cockpit/web/src/components/charts/{BoxBarChart.tsx,GpuSparkline.tsx,LogLogChart.tsx,MaxRoeGauge.tsx}`, `cockpit/web/src/__tests__/{setup.ts,shellAndModal.test.tsx,chartsAndPrimitives.test.tsx}` | Task 7 |
| **2 — Vues Cœur** | 9 | `cockpit/web/src/App.tsx`, `cockpit/web/src/views/{DashboardView.tsx,StudioView.tsx,StudioConfigForm.tsx,StudioPreflightCard.tsx,StudioLiveExecution.tsx,StudioResultsPanel.tsx,BenchmarksView.tsx,HistoryView.tsx,ArchitectureView.tsx}`, `cockpit/web/src/__tests__/{dashboardAndStudio.test.tsx,historyView.test.tsx,architectureView.test.tsx,benchmarksLive.test.tsx}` | Task 8 |
| **2 — Vues Expertes** | 10 | `cockpit/web/src/views/{ExpertsView.tsx,FibCpuExpertView.tsx,FibPolyExpertView.tsx,FibGpuLocalView.tsx,FibGpuColabView.tsx,ConformanceView.tsx,FibcInspectorView.tsx}`, `cockpit/web/src/views/colab/{ColabGovernancePanel.tsx,ColabSessionsPanel.tsx,ColabRunBenchForm.tsx,ColabLiveMonitor.tsx}`, `cockpit/web/src/__tests__/{fibCpuExpert.test.tsx,fibPolyExpert.test.tsx,fibGpuLocal.test.tsx,colabView.test.tsx,fibcInspector.test.tsx,conformanceLive.test.tsx}` | Task 8 |
| **3 — Intégration E2E** | 11 | `cockpit/web/e2e/{smoke-mvp.spec.ts,v2-colab-mock.spec.ts,blueprint-refonte.spec.ts}`, `cockpit/web/dist/*`, `cockpit/build/cockpit.exe` | Tasks 3, 4, 5, 9, 10 |

---

## Vague 1A — Backend Go (`cockpit/internal/`, `cockpit/cmd/`)

### Task 1: Config, Proc Redaction, Preflight, Store & Scheduler

**Files:**
- Modify: `cockpit/internal/config/types.go`, `cockpit/internal/proc/redact.go`, `cockpit/internal/preflight/{preflight.go,rules_d2.go,estimator.go}`, `cockpit/internal/store/{store.go,jsonl.go,sqlite.go}`, `cockpit/internal/scheduler/{locks.go,job.go,scheduler.go,benchmark.go}`
- Test: `cockpit/internal/config/config_test.go`, `cockpit/internal/proc/proc_test.go`, `cockpit/internal/preflight/preflight_test.go`, `cockpit/internal/store/{jsonl_test.go,sqlite_test.go}`, `cockpit/internal/scheduler/{scheduler_test.go,benchmark_test.go}`

**Interfaces:**
- Consumes: paquets existants `config`, `proc`, `preflight`, `store`, `scheduler`.
- Produces:
  - `config.ErrorActionID` + 16 constantes (`ErrorActionApplyMaxSupportedN`, `ErrorActionSwitchCudaNTT`, `ErrorActionEnableAllowSlowFP64`, `ErrorActionBuildMissingTarget`, `ErrorActionEnableNoFibCPU`, `ErrorActionConfirmOverrideWarnings`, `ErrorActionOpenColabOptIn`, `ErrorActionOpenColabDoctor`, `ErrorActionColabStopAll`, `ErrorActionConfirmBudgetOverride`, `ErrorActionReduceN`, `ErrorActionIncreaseTimeout`, `ErrorActionAdjustThreads`, `ErrorActionAdjustMemoryLimit`, `ErrorActionUseColabGPU`, `ErrorActionUseLargerColabGPU`) ; `config.TargetExecutionResult.{SuggestedActions []ErrorActionID, StderrExcerpt string}` ; `config.JobRecord.{ExtraKind string, ExtraResult json.RawMessage}` ; `config.BenchmarkCampaignResult.CreatedAt string` ; `config.ExtraKindFibPolyBench` / `Differentiel` / `Echelle` / `Identities` / `FibcVerify`.
  - `scheduler.BenchmarkRequest.OverrideWarnings bool` ; `scheduler.JobHandle.SetExtraResult func(extraKind string, payload any)` ; `scheduler.LockManager.SetOnChange(fn func(LockSnapshot))` ; `scheduler.Scheduler.SetDefaultTimeoutProvider(fn func() int)`, `SetOnLockChange(fn func(LockSnapshot))`, `IsBenchmarkActive() bool`, `SubmitGenericJobWithOptions(rec, locks, opts GenericJobOptions, fn)` (`opts.TimeoutSec`, `opts.IsBenchmark`, `opts.IsColab`).
  - `preflight.BenchmarkPreflightInput{Targets []runner.TargetID, Scales []string, OverrideWarnings bool, FibGPU *config.FibGPUOptions, FibCPU *config.FibCPUOptions}` et `preflight.EvaluateBenchmark(in BenchmarkPreflightInput, env discovery.EnvSnapshot, cfg config.Config, cumulatedCU float64) preflight.PreflightResult` *(aucun import `internal/scheduler` → graphe acyclique préservé)*.

- [ ] **Step 1: Écrire les tests échouants (Task 1 + Review Focus #1 et #4)**
  - `config_test.go` : `TestErrorActionIDConstantsExact16` (vérifie 16 constantes uniques + `len(AllErrorCodes()) == 22`).
  - `proc_test.go` : `TestRedactSecretsMasksTicketAndRefreshToken` (`ticket=abc123_XYZ` et `1//0gREFRESH_TOKEN` masqués par `[REDACTED]`).
  - `preflight_test.go` :
    - `TestPreflightBenchmarkRejectsMixedColabIncompatibleOptionsFailFast` (**Review Focus #4** : `fibgpu:colab:cpu-flint` + `fibgpu:colab:cuda-ntt` avec `remote_build: true`, puis `threads: 4`, puis `allow_slow_fp64: true` → tous `422 ERR_USAGE`).
    - `TestPreflightLocalFlintWithColabStillEnforcesLocalRAMAndHeavyRAMLock`, `TestPreflightSlowFP64CheckedWhenVRAMFreeZero`, `TestEstimatorSaturatesLargeNWithoutUint64Overflow` (`N = 10^19`).
  - `jsonl_test.go` : `TestJSONLStoreReloadsRotatedBakArchivesBeforeActiveRuns` (reconstruit historique + `Records()` + `CumulatedCUDelta` après rotation + réouverture).
  - `sqlite_test.go` : `TestSQLiteStoreLogBudgetCacheAndExtraResultRoundTrip` (persiste `ExtraKind` + `ExtraResult` et respecte `MaxJobLogLinesPerTarget` via cache mémoire).
  - `scheduler_test.go` :
    - `TestLockManagerCancelRollbackNoDoubleBuildReaderDecrement` (**Review Focus #1** : job 1 local tient `CPUSlots`, job 2 acquiert `buildReaders` + `HeavyRAM` et s'annule sur `GPULocal`/`CPUSlots` → un `Build` concurrent reste bloqué tant que job 1 tourne).
    - `TestSchedulerAppliesDefaultTimeoutSecCustomAndFloorRules` (custom `1s` expire en `timed_out`, défaut `300` applique plancher `600s` sur `build`, cap `3600s`/`7200s`).
    - `TestSchedulerTracksIsBenchmarkActiveAndTrimsCompletedWhileLongJobActive` (`bench`/`fibpoly_bench`/`calibrate`/`echelle` activent `IsBenchmarkActive()`, `trimRecentLocked` évince les jobs terminés même si l'index 0 est actif).

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run (PowerShell 5.1) : `Push-Location cockpit; go test -race ./internal/config ./internal/proc ./internal/preflight ./internal/store ./internal/scheduler; Pop-Location`
  Expected: FAIL (symboles manquants / assertions en échec).

- [ ] **Step 3: Implémenter Config, Proc, Preflight, Store et Scheduler**
  - `config/types.go` : définir `ErrorActionID`, les 16 constantes, `SuggestedActions`/`StderrExcerpt`, `ExtraKind`/`ExtraResult` sur `JobRecord`, `CreatedAt` sur `BenchmarkCampaignResult` (préserver exactement les 22 `ErrorCode`).
  - `proc/redact.go` : ajouter regex `ticket=[A-Za-z0-9._-]+` et `1//[A-Za-z0-9._-]+`.
  - `preflight/{preflight.go,rules_d2.go,estimator.go}` : aligner toutes les actions émises sur `config.ErrorActionID` (dont `build_missing_target` et `use_colab_gpu`) ; ajouter `hasLocalFlint` séparé de `hasColab` ; sortir `FP64Ratio > 8` de `env.GPU.VRAMFreeMiB > 0` ; saturer les conversions `math.Ceil` à `math.MaxUint64` ; implémenter `EvaluateBenchmark` (`EvaluateDynamic` sur `max(scales)` + `override_warnings` + validation par cible Colab mixte fail-fast `422 ERR_USAGE`).
  - `store/{jsonl.go,sqlite.go}` : dans `jsonl.go:loadRunsLocked()`, trier et rejouer tous les `runs-*.jsonl.bak` (via `os.Root`) avant `runs.jsonl` ; dans `sqlite.go`, ajouter `logBudgets map[string]logBudget` en mémoire + sérialisation `ExtraKind`/`ExtraResult`.
  - `scheduler/{locks.go,job.go,scheduler.go,benchmark.go}` : dans `LockManager.Acquire`, remplacer `rollback()` + `releaseReaderOnErr()` par un unique `releaseLocked(held, heldBuildReader)` et déclencher `onChange(snap)` hors `m.mu` ; dans `Scheduler`, ajouter `defaultTimeoutFn`, `activeBench atomic.Int32` (`IsBenchmarkActive()`), `SetExtraResult` sur `JobHandle`, formule timeout bornée (§8.1 #3), `trimRecentLocked` parcourant la liste pour évincer les jobs terminaux même si `recentOrder[0]` est actif, et `OverrideWarnings` sur `BenchmarkRequest`.

- [ ] **Step 4: Exécuter les tests et vérifier PASS**
  Run: `Push-Location cockpit; go test -race -count=1 ./internal/config ./internal/proc ./internal/preflight ./internal/store ./internal/scheduler; Pop-Location`
  Expected: PASS (`5/5` paquets).

- [ ] **Step 5: Commit**
  Run: `git add cockpit/internal/config cockpit/internal/proc cockpit/internal/preflight cockpit/internal/store cockpit/internal/scheduler; git commit -m "fix(cockpit): harden locks, timeouts, preflight, redaction and store persistence"`

---

### Task 2: Telemetry, Colab Session/Export, Adapters & FIBC

**Files:**
- Modify: `cockpit/internal/telemetry/telemetry.go`, `cockpit/internal/colab/{session.go,adapter.go}`, `cockpit/internal/adapters/exitnorm.go`, `cockpit/internal/adapters/fibcpu/{adapter.go,calibration.go}`, `cockpit/internal/adapters/fibgpu/{adapter.go,verify.go}`, `cockpit/internal/adapters/fibpoly/adapter.go`, `cockpit/internal/fibcapi/stream.go`
- Test: `cockpit/internal/telemetry/telemetry_test.go`, `cockpit/internal/colab/adapter_test.go`, `cockpit/internal/adapters/exitnorm_test.go`, `cockpit/internal/adapters/fibcpu/adapter_test.go`, `cockpit/internal/adapters/fibgpu/adapter_test.go`, `cockpit/internal/adapters/fibpoly/adapter_test.go`, `cockpit/internal/fibcapi/stream_test.go`

**Interfaces:**
- Consumes: `config.ErrorActionID` (Task 1), `scheduler.Scheduler.IsBenchmarkActive()` & `LockSnapshot` (Task 1).
- Produces:
  - `telemetry.ActivityState` complété avec `IsBenchmarkActive() bool` ; `telemetry.Service.EmitLocks(snap any)` et diffusion du dernier snapshot `host`/`gpu`/`locks` au 2e+ abonné ; `telemetry.HostSample.WSLMemAvailBytes` sans `omitempty` (`"0"` par défaut).
  - `fibgpu.Adapter.VerifyFile(ctx context.Context, path string, parity, noFibCPU bool) (VerifyOutput, error)`.
  - `fibcpu.Adapter.Calibrate(ctx, jobID, opts CalibrateOptions, sink)` transmettant `--profile-max-age` si `ProfileMaxAge != ""`.
  - `colab.Service.Run` renseignant `res.ExportFileID` ; `colab.SessionTracker.SyncFromStatus` rétro-datant `firstSeen`.
  - `fibcapi.InspectStream` renseignant `LastFrame *FibcFrameDTO` réel en $O(1)$ sur tout le flux (même `> 200` trames).

- [ ] **Step 1: Écrire les tests échouants**
  - `telemetry_test.go` : renommer/migrer `TestTelemetryThrottlesDuringHeavyRamMu` → `TestTelemetryThrottlesDuringBenchmark` ; ajouter `TestTelemetryKeepsGPUActiveAtIdleIntervalDuringNonBenchmarkHeavyRAM` (`IsHeavyRAMHeld()==true && !IsBenchmarkActive()` → `telemetry.gpu` émis à `IdleInterval`), `TestTelemetryDeliversInitialSnapshotToSecondSubscriber` et `TestTelemetryEmitsLocksUpdatedEvent`.
  - `colab/adapter_test.go` : `TestSessionSyncBackdatesFirstSeenForPreexistingSessions` (`AgeSec: 3100` conservé lors du `CheckProxyWarnings()` suivant) et `TestColabRunSetsExportFileIDWhenExportBinEnabled`.
  - `adapters/exitnorm_test.go` : vérifier les 16 `config.ErrorActionID` canoniques (`build_missing_target`, plus d'ancien `build_target`/`build_fibcpu`).
  - `fibcpu/adapter_test.go`, `fibgpu/adapter_test.go`, `fibpoly/adapter_test.go` : vérifier `target.progress.bytes_streamed` en chaîne JSON décimale (pas nombre), `fibpoly.Adapter.Execute` émet `0` événement `target.completed` (laissé à `scheduler.SubmitRun`), `fibgpu.VerifyFile` passe `--no-fibcpu` quand `noFibCPU == true`, `Calibrate` passe `--profile-max-age`.
  - `fibcapi/stream_test.go` : `TestInspectStreamTracksTrueLastFrameBeyond200FramesAndComputesResiduesOnce` (flux synthétique 250 trames, `LastFrame.N` == trame #250).

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit; go test -race ./internal/telemetry ./internal/colab ./internal/adapters/... ./internal/fibcapi; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter Telemetry, Colab, Adapters et FIBC**
  - `telemetry/telemetry.go` : ajouter `IsBenchmarkActive() bool` à `ActivityState` ; suspendre `nvidia-smi`/WSL uniquement si `IsBenchmarkActive()` ; si `IsHeavyRAMHeld() && !IsBenchmarkActive()`, poller à `IdleInterval` ; mettre en cache les derniers `lastHost`, `lastGPU`, `lastLocks` et les livrer immédiatement dans `Subscribe()` à tout abonné ; ajouter `EmitLocks(snap any)` publiant `"locks.updated"` ; retirer `omitempty` sur `WSLMemAvailBytes` (`"0"` par défaut).
  - `colab/session.go` & `colab/adapter.go` : dans `SyncFromStatus`, poser `ts.firstSeen = now.Add(-time.Duration(s.AgeSec) * time.Second)` si nouvelle entrée ou `s.AgeSec > localAge` ; dans `Run`, peupler `res.ExportFileID = filepath.Base(exportPath)` quand le fichier existe ; aligner `SuggestedActions` sur `config.ErrorActionID` + peupler `StderrExcerpt` borné ≤ 1024 o redacté.
  - `adapters/exitnorm.go` & `fibcpu`/`fibgpu`/`fibpoly` : migrer `SuggestedActions` vers `[]config.ErrorActionID` et peupler `StderrExcerpt` ; sérialiser `bytes_streamed` via `config.FormatUint64Decimal(n)` ; retirer tous les `emitEvent(..., "target.completed", ...)` de `fibpoly/adapter.go` ; transmettre `--no-fibcpu` dans `fibgpu/verify.go:VerifyFile` et `--profile-max-age` dans `fibcpu/calibration.go`.
  - `fibcapi/stream.go` : conserver la dernière trame en $O(1)$ (`LastFrame`) pendant le streaming et supprimer le recalcul en double dans `VerifyResidues` (`L371-375`).

- [ ] **Step 4: Exécuter les tests et vérifier PASS**
  Run: `Push-Location cockpit; go test -race -count=1 ./internal/telemetry ./internal/colab ./internal/adapters/... ./internal/fibcapi; Pop-Location`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add cockpit/internal/telemetry cockpit/internal/colab cockpit/internal/adapters cockpit/internal/fibcapi; git commit -m "fix(cockpit): enrich telemetry locks, fix colab session age, align adapter SSE contracts"`

---

### Task 3: API, SSE, Security Headers, Shutdown & Main Wiring

**Files:**
- Modify: `cockpit/internal/api/{server.go,security.go,sse.go,colab_stream.go,handlers_runs.go,handlers_experts.go,handlers_fibc.go,handlers_colab.go,handlers_env.go}`, `cockpit/cmd/cockpit/main.go`
- Test: `cockpit/internal/api/{api_test.go,colab_api_test.go,docs_test.go,security_test.go,sse_test.go}`, `cockpit/cmd/cockpit/main_test.go`

**Interfaces:**
- Consumes: Task 1 (`EvaluateBenchmark`, `SetExtraResult`, `SetDefaultTimeoutProvider`, `SetOnLockChange`, `IsBenchmarkActive`, `ErrorActionID`), Task 2 (`telemetry.EmitLocks`, `VerifyFile(..., noFibCPU)`, `Calibrate` `ProfileMaxAge`).
- Produces (contrats HTTP/SSE consommés par Tasks 6–11) :
  - `GET /api/v1/benchmarks?limit=50` → `200 { campaigns: BenchmarkCampaignResult[], total: number }` ; `GET /api/v1/benchmarks/{jobId}` → `200 BenchmarkCampaignResult` / `404`.
  - SSE `/api/v1/telemetry/stream` : `telemetry.host`, `telemetry.gpu`, `locks.updated` (`LockSnapshot`), `colab.sessions` (`CUBalance *float64`, `null` avant 1er `Usage`).
  - SSE `/api/v1/jobs/{id}/events` : `expert.completed` (`{ job_id, kind: ExtraKind, status, payload }`), fermeture immédiate avec `job.completed` synthétique sur job terminal (y compris branche `evicted`).
  - `POST /api/v1/colab/stop-all` `409 Conflict` → `ErrorEnvelope` (`code: "ERR_LOCK_BUSY"`, `details: { stopped, remaining }`, `suggested_actions: ["colab_stop_all", "open_colab_doctor"]`).
  - `api.NewPersistingEventSink(hub *SSEHub, st store.Store) *PersistingEventSink` ; `api.SSEHub.Close()` ; `Server.HTTPServer(addr string, baseCtx context.Context) *http.Server`.

- [ ] **Step 1: Écrire les tests échouants (Task 3 + Review Focus #2, #3, #4)**
  - `sse_test.go` :
    - `TestSSEHubCloseUnblocksActiveStreamImmediately` (shutdown HTTP `< 500 ms` avec 2 flux SSE ouverts).
    - `TestStreamJobTerminalAndEvictedEmitCompletedAndClose` (pas de boucle infinie `: ping`).
    - `TestPersistingEventSinkWritesRedactedTargetLogsToStore` (`GET /api/v1/jobs/{id}` renvoie `logs` non vide).
  - `api_test.go` :
    - `TestGetBenchmarksAndByJobID` (`GET /api/v1/benchmarks` et `/api/v1/benchmarks/{jobId}` + `404`).
    - `TestExpertCompletedEmittedAndPersistedOnDifferentielExit3` (**Review Focus #2** : `differentiel` en erreur exit 3 émet `expert.completed` avec `kind: "differentiel"` et persiste `extra_kind`/`extra_result`, et `fibpoly/bench` pose `extra_kind: "fibpoly_bench"`).
    - `TestPostBenchmarksAppliesEvaluateBenchmarkPreflight` + `TestIdentitiesCheckRejectsColabTargetsBefore202` + `TestFibPolyEchelleValidatesBefore202` + `TestFibPolyDifferentielVerifiesGitCommit`.
  - `colab_api_test.go` :
    - `TestColabStreamEmitsNullBalanceBeforeFirstUsage` (**Review Focus #4** : `RecordStatus` avant `RecordUsage` émet `"cu_balance":null`, 0 flash `0.0`), `TestColabStreamPollsStatusAndUsageConcurrentlyAndMaintains60sCadence`, `TestStopAll409ReturnsCanonicalErrorEnvelope` (`ERR_LOCK_BUSY` + `details.{stopped,remaining}`).
  - `security_test.go` & `docs_test.go` :
    - `TestHandleSPAReturns404WithoutTokenLeakOnMissingAssets` (**Review Focus #3** : `GET /assets/missing.js` et `/favicon.ico` → `404` JSON, 0 `__COCKPIT_TOKEN__`, `GET /assets/<exist>` → `Cache-Control: private, max-age=31536000, immutable` + `ETag` + `304`, `/api/v1/*` → `Cache-Control: no-store`, `405` API → `ErrorEnvelope` JSON).
    - Mettre à jour `wantDefaultCSP` dans `docs_test.go:21` + vérifier les 5 en-têtes compagnons (`Referrer-Policy`, `Permissions-Policy`, `COOP`, `CORP`, `Vary`) et le rejet `Host: 127.0.0.1` sans port quand `boundPort != 80`.

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit; go test -race ./internal/api ./cmd/cockpit; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter API, SSE, Security et Main**
  - `api/sse.go` : ajouter `SSEHub.Close()`, sortie sur erreur écriture `: ping`, émission `job.completed` + fermeture sur `IsTerminalJobState` (initial + `evicted`), et `PersistingEventSink` redirigeant `target.log` (redacté via `proc.RedactSecrets`) vers `store.AppendJobLog`.
  - `api/colab_stream.go` : `CUBalance *float64`, `CURatePerHour *float64` ; paralléliser `Status` et `Usage` (2 goroutines, timeout `12s` chacun) ; poser `h.lastPoll = time.Now()` avant les appels CLI.
  - `api/handlers_colab.go` : encapsuler `409 Conflict` dans `ErrorEnvelope` (`code: config.ErrLockBusy`, `details: stopAllResp`, `suggested_actions: [colab_stop_all, open_colab_doctor]`).
  - `api/handlers_runs.go`, `handlers_experts.go`, `handlers_fibc.go`, `server.go` : enregistrer `GET /api/v1/benchmarks` et `GET /api/v1/benchmarks/{jobId}` ; appliquer `preflight.EvaluateBenchmark` dans `handlePostBenchmarks` ; émettre `expert.completed` + `h.SetExtraResult(extraKind, payload)` (y compris sur `runErr != nil` si `out != nil`, et envelopper `identities` dans `{ results }`) ; valider `differentiel` (`VerifyGitCommit`), `echelle` (`langs`/`scales`), `identities` (rejet cibles Colab/inconnues) avant `202` ; servir `exports`/`profiles` via `http.ServeContent` ; `handleSPA` `404` sur `/assets/*` ou extension absente + `ETag`/`304`/`Cache-Control` ; `boundPort` en `atomic.Int32`.
  - `api/security.go` : durcir `cspHeaderValue`, émettre les 5 en-têtes compagnons, `Cache-Control: no-store` dans `writeJSON`, exiger le port explicite dans `isAllowedHost` quand `boundPort != 80`, normaliser `405` API en `ErrorEnvelope` JSON.
  - `cmd/cockpit/main.go` : câbler `PersistingEventSink`, `sched.SetDefaultTimeoutProvider`, `sched.SetOnLockChange(tel.EmitLocks)`, transmettre `noFibCPU` dans `fibGPUVerifierBridge.VerifyFile` et `ProfileMaxAge` dans `Calibrate`, câbler `BaseContext` et l'ordre de shutdown (1. `cancelServerCtx`+`srv.Close`+`tel.Close`, 2. `httpSrv.Shutdown`, 3. `sched.Shutdown`, 4. `Close` stores).

- [ ] **Step 4: Exécuter toute la suite Go Backend (avec invariants)**
  Run: `Push-Location cockpit; go vet ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; go test -race -count=1 ./...; Pop-Location`
  Expected: PASS (`19/19` paquets, `TestCockpitInvariants` 5/5).

- [ ] **Step 5: Commit**
  Run: `git add cockpit/internal/api cockpit/cmd/cockpit; git commit -m "feat(cockpit-api): wire benchmarks API, persisting logs, graceful SSE shutdown and CSP hardening"`

---

## Vague 1B — Pages Web sous-jacentes (`architecture/atlas/`, `architecture/presentation/`)

### Task 4: Portail Atlas (`architecture/atlas/`) & `architecture/presentation/styles.css`

**Files:**
- Modify: `architecture/atlas/{index.html,styles.css,app.js,README.md}`, `architecture/presentation/styles.css`
- Create (Test): `architecture/scripts/verify-atlas-portal.mjs`

**Interfaces:**
- Consumes: protocole de synchronisation §7.2 (indépendant du backend, 100 % compatible `file://`).
- Produces:
  - Query params Atlas : `?embed=1&theme=dark|high-contrast`.
  - Protocole `postMessage` : `{ type: "fibonacci:theme-sync", version: 1, theme: "dark" | "high-contrast", contrast: "normal" | "high", present?: boolean }` validé par `isSameOrigin(event.origin)` (`Origin.from()` + fallback `new URL(...)`, rejetant `"null"` et `file:`).
  - Mode `[data-embed="true"]` : `.topbar` masquée, `.sidebar` repliée par défaut (zéro double chrome), relais `fibonacci:theme-sync` vers `#viewer-frame`.

- [ ] **Step 1: Écrire le script de test échouant (`architecture/scripts/verify-atlas-portal.mjs`)**
  - Assertions déterministes (Node natif, 0 dépendance externe) :
    - `atlas_has_zero_cdn_and_valid_mwg_markup` : 0 `https?://` en ressource chargée dans `atlas/{index.html,styles.css,app.js}` et `presentation/styles.css`, présence `<meta name="color-scheme" content="dark light">`, `<search>`, `<caption>`, `<progress`, `clip-path: inset(50%)`, `dvh`, `@media (forced-colors: active)`, absence du hack `0.01ms !important` et absence de `.appendChild(` en boucle après `.textContent = ""` (`replaceChildren` utilisé).
    - `atlas_high_contrast_tokens_complete_and_3d_claim_accurate` : `[data-theme="high-contrast"]` définit `--accent-*-soft`, `--hero-gradient: none`, `.viewer-loading` dans `atlas/styles.css` et `presentation/styles.css` ; `atlas/{index.html,app.js,README.md}` précisent que la 3D Three.js est propre à `analysis-root-ts.html` (4 Go = Atlas 2D).
    - `atlas_rejects_cross_origin_and_null_theme_sync` (**Review Focus #3** : évalue `isSameOrigin` extrait/exporté de `app.js` contre `"https://evil.example"`, `"null"`, `""`, `file://`, et même origine `http://127.0.0.1:8765`).

- [ ] **Step 2: Exécuter le test pour vérifier FAIL**
  Run: `node architecture/scripts/verify-atlas-portal.mjs`
  Expected: FAIL.

- [ ] **Step 3: Implémenter la refonte Black Dark Blueprint + MWG du Portail Atlas et `presentation/styles.css`**
  - `architecture/atlas/styles.css` : aligner sur Black Dark Blueprint (grille blueprint subtile sur `.overview-view`/`.hero-card` désactivée en HC/`forced-colors`, filets `--bp-hairline`, rayons `4/6/8px`, `--accent-gpu-text: #C084FC`, `--accent-rose-text: #FB7185`, `--accent-colab: #2DD4BF`), compléter `[data-theme="high-contrast"]` AAA (`#000000`, `--accent-*-soft`, `--hero-gradient: none`, `.viewer-loading`), ajouter `color-scheme`, `@media (forced-colors: active)`, moderniser `.sr-only` (`clip-path: inset(50%)`), remplacer `100vh`/`85vh` par `dvh`, remplacer `0.01ms !important` par `@media (prefers-reduced-motion: no-preference)`, et sous `[data-embed="true"]` masquer `.topbar` et replier `.sidebar` par défaut.
  - `architecture/atlas/index.html` & `README.md` : ajouter `<meta name="color-scheme" content="dark light">`, `<search>`, `<caption>`, `<progress aria-label="Chargement de l'artefact">` à la place du spinner `aria-live`, et corriger la mention 3D (`analysis-root-ts.html` seul a Three.js 3D ; 4 Go = Atlas 2D).
  - `architecture/atlas/app.js` : implémenter `isSameOrigin` (`Origin.from()` + fallback `new URL`) et listener `message` (`fibonacci:theme-sync` + relais `#viewer-frame`), synchroniser `<meta name="color-scheme">` et `window` `storage` dans `applyTheme`, supporter `high-contrast` dans `resolveInitialTheme`, passer `?theme=dark&contrast=<normal|high>` (+ `&present=1` pour diagrammes) à `#viewer-frame`, remplacer `.textContent = ""` + boucles `.appendChild` par `replaceChildren(...nodes)`, ajouter `event.isComposing`, debounce 250 ms `searchStatus`, `inert` sur `<main>` en tiroir mobile `<= 860px`, `<th scope="row">`, libellés fixes + `aria-pressed` et noms uniques sur les boutons d'action.
  - `architecture/presentation/styles.css` : ajouter les jetons Black Dark Blueprint (`--accent-gpu-text`, `--accent-rose-text`, `--accent-colab`, `--bp-hairline`, `color-scheme: dark`) et la variante `[data-theme="high-contrast"]` AAA (sans exposer `presentation.html` dans `os.Root`).

- [ ] **Step 4: Exécuter la vérification et confirmer PASS**
  Run: `node architecture/scripts/verify-atlas-portal.mjs`
  Expected: PASS (`0` erreur).

- [ ] **Step 5: Commit**
  Run: `git add architecture/atlas architecture/presentation/styles.css architecture/scripts/verify-atlas-portal.mjs; git commit -m "feat(atlas): align portal and presentation CSS on Black Dark Blueprint and MWG"`

---

### Task 5: Harmonisation déterministe des 10 artefacts HTML (`architecture/atlas/artifacts/`)

**Files:**
- Create: `architecture/scripts/harmonize-atlas-artifacts.mjs`
- Modify: `architecture/atlas/artifacts/{fibonacci-architecture,fibonacci-repo-tree,fibgpu-protocol-sequence,cockpit-job-lifecycle,fibc-parity-dataflow,analysis-root-ts,analysis-cockpit-go,analysis-fibcpu-go,analysis-fibgpu-go,analysis-tests-go}.html`

**Interfaces:**
- Consumes: protocole `fibonacci:theme-sync` (§7.2), vrais jetons Archify 3.3.5 (§7.3).
- Produces:
  - Les 6 artefacts Archify (5 diagrammes + `analysis-root-ts.html`) en `data-preset="blueprint"` + bloc `<style id="fibonacci-blueprint-tokens">` utilisant les 7 vrais traits Archify (`--frontend-stroke: #38BDF8`, `--backend-stroke: #10B981`, `--database-stroke: #F59E0B`, `--cloud-stroke: #2DD4BF`, `--security-stroke: #FB7185`, `--messagebus-stroke: #C084FC`, `--external-stroke: #94A3B8`) + `[data-theme="dark"][data-contrast="high"]` (exports raster PNG/Share Card/WebM en HC, exports SVG en Blueprint standard, **0 édition du JS Archify 3.3.5**).
  - Les 4 Go standalone + `.a3d` de `analysis-root-ts.html` surchargés dans `<style id="fibonacci-blueprint-tokens">` (`.a3d` ciblé directement pour `--a3d-bg`/`--a3d-panel`/`--a3d-warning`).
  - Micro-script autonome `<script id="fibonacci-blueprint-bridge">` (≤ 30 L) : lit `?contrast=high`, valide `fibonacci:theme-sync` via `isSameOrigin`, pose `data-contrast` et `data-present="true"` auto en iframe directe (`window.self !== window.top && !location.search.includes("embed=1")`), injecte `← Retour à l'Atlas` (`../index.html`) uniquement quand `window.self === window.top`.
  - 0 chemin local Windows `C:\Users\agbru\` / `c:\Github\Fibonacci\` dans `#bauify-analysis` ; `<title>` et `<h1>` de `analysis-root-ts.html` = `Diagnostic Code Analysis — TypeScript / Web Cockpit`.

- [ ] **Step 1: Écrire `architecture/scripts/harmonize-atlas-artifacts.mjs` avec mode `--check` (assertions échouantes avant transformation)**
  - Le mode `--check` vérifie sur les 10 fichiers : présence unique et idempotente de `<style id="fibonacci-blueprint-tokens">` et `<script id="fibonacci-blueprint-bridge">`, `data-preset="blueprint"` sur les 6 diagrammes/`root-ts`, présence des 7 vrais jetons Archify et sélecteur `.a3d`, absence totale de `C:\Users\agbru` et `c:\Github\Fibonacci`, titre exact de `analysis-root-ts.html`, 0 modification du JS Archify existant (hash SHA-256 des `<script>` vendored inchangé), et test unitaire `artifacts_ignore_untrusted_origin_and_preserve_present_mode` (**Review Focus #3**).

- [ ] **Step 2: Exécuter `--check` pour vérifier FAIL initial**
  Run: `node architecture/scripts/harmonize-atlas-artifacts.mjs --check`
  Expected: FAIL (artefacts non encore harmonisés).

- [ ] **Step 3: Exécuter la transformation idempotente sur les 10 artefacts**
  Run: `node architecture/scripts/harmonize-atlas-artifacts.mjs --apply`
  Expected: 10 fichiers transformés proprement (et 2e exécution `--apply` = 0 diff).

- [ ] **Step 4: Vérifier PASS + idempotence**
  Run: `node architecture/scripts/harmonize-atlas-artifacts.mjs --check; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; node architecture/scripts/harmonize-atlas-artifacts.mjs --apply; node architecture/scripts/harmonize-atlas-artifacts.mjs --check`
  Expected: PASS (`10/10` artefacts conformes).

- [ ] **Step 5: Commit**
  Run: `git add architecture/scripts/harmonize-atlas-artifacts.mjs architecture/atlas/artifacts; git commit -m "feat(atlas-artifacts): apply Black Dark Blueprint tokens, theme bridge and scrub local paths"`

---

## Vague 1C — Fondation Frontend (`cockpit/web/` hors vues)

### Task 6: Politique MWG, Design System CSS `@layer`, Types/API & `LogRingBuffer` $O(1)$

**Files:**
- Create: `AGENTS.md`, `cockpit/web/src/styles/{index.css,base.css,components.css,views.css,utilities.css}`, `cockpit/web/src/lib/errors.ts`, `cockpit/web/src/__tests__/ringBuffer.test.ts`
- Modify: `cockpit/web/{index.html,tsconfig.json}`, `cockpit/web/src/main.tsx`, `cockpit/web/src/styles/{tokens.css,layout.css}`, `cockpit/web/src/types/{api.ts,sse.ts}`, `cockpit/web/src/api/{client.ts,sse.ts}`, `cockpit/web/src/lib/ringBuffer.ts`
- Test: `cockpit/web/src/__tests__/{tokensAndConfig.test.ts,apiAndSse.test.ts,ringBuffer.test.ts}`

**Interfaces:**
- Consumes: contrats REST/SSE §8.2 (indépendant en compilation).
- Produces (consommé par Tasks 7–10) :
  - `cockpit/web/src/styles/index.css` (`@layer reset, tokens, base, layout, components, views, utilities;`).
  - `types/api.ts` : `ErrorActionId` (union exacte des 16 constantes Go), `JobLogEntry`, `ExpertJobKind = "fibpoly_bench" | "differentiel" | "echelle" | "identities" | "fibc_verify"`, `ExpertJobPayload` (union discriminée des 5 DTOs exacts §8.2 F), `JobRecord.{logs?, extra_kind?, extra_result?}`, `TargetExecutionResult.{suggested_actions?, stderr_excerpt?}`, `BenchmarkRequest.override_warnings?`, `BenchmarkCampaignResult.created_at?`, `BenchmarksListResponse`, `StorageSummary.{rotation_warning?, categories?}`.
  - `types/sse.ts` : `ColabSessionsEventPayload.cu_balance: number | null`, `LocksUpdatedEventPayload = LockSnapshot`, `ExpertCompletedEventPayload`, `ALL_SSE_EVENT_NAMES` incluant `"locks.updated"` et `"expert.completed"`.
  - `api/client.ts` : `ApiError` supportant `{ cause }`, options `{ signal?, timeoutMs? }` (`AbortSignal.timeout`/`any`), `cockpitApi.getBenchmarks(limit?)`, `cockpitApi.getBenchmark(jobId)`.
  - `lib/errors.ts` : `toViewError(err: unknown, fallbackCode?: ErrorCode): { code: ErrorCode; message: string; maxSupportedN?: string; suggestedActions?: ErrorActionId[] }`.
  - `lib/ringBuffer.ts` : `LogRingBuffer<T>` circulaire $O(1)$ (`capacity`, `size`, `droppedCount`, `version`, `push`, `pushMany`, `getAt(index)`, `getVisible`, `setPaused`, `clear`).

- [ ] **Step 1: Écrire les tests échouants (Task 6 + Review Focus #5)**
  - `tokensAndConfig.test.ts` : étendre 0 `https?://` à tous `src/styles/*.css` + `index.html` ; ajouter `dark_blueprint_palette_meets_wcag_aa_and_non_text_1411` (`#C084FC`, `#FB7185`, `#2DD4BF` sur `#111622` et `#171E2E` + badges alpha composités ≥ `4.5:1`, `#64748B` ≥ `3.0:1`, `#38BDF8` ≥ `3.0:1`) ; étendre `high_contrast_palette_meets_wcag_aaa_7_to_1` à `#141414`, badges `#000000`, `#E9D5FF`, `#FDA4AF`, `#5EEAD4` ; vérifier `<meta name="color-scheme" content="dark">`, `<meta name="theme-color" content="#05070B">` et absence de `0.01ms !important`.
  - `apiAndSse.test.ts` : tester `cockpitApi.getBenchmarks()`, `ApiError` avec `cause`, `AbortSignal.timeout`, et fermeture propre sur `job.snapshot` terminal dans `connectSseStream` (`api/sse.ts`).
  - `ringBuffer.test.ts` : `ring_buffer_push_10000_is_o1_circular_without_shift` (**Review Focus #5** : pousse `25_000` entrées dans un buffer de capacité `10_000`, vérifie ordre FIFO exact, `droppedCount === 15_000`, `getAt(0)`/`getAt(9999)` et absence de `shift` dans le source).

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit/web; npx.cmd vitest run src/__tests__/tokensAndConfig.test.ts src/__tests__/apiAndSse.test.ts src/__tests__/ringBuffer.test.ts; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter politique MWG, CSS Black Dark Blueprint, Types/API et `LogRingBuffer`**
  - Créer `AGENTS.md` (politique Browser Support MWG §4.1).
  - Mettre à jour `cockpit/web/index.html` (`<meta name="color-scheme" content="dark">`, `<meta name="theme-color" content="#05070B">`, favicon SVG inline `data:image/svg+xml`) et `cockpit/web/tsconfig.json` (`"target": "ES2023"`, `"lib": ["ES2023", "DOM", "DOM.Iterable"]`).
  - Découper les CSS en `@layer reset, tokens, base, layout, components, views, utilities;` (`index.css`, `tokens.css`, `base.css`, `layout.css`, `components.css`, `views.css`, `utilities.css`) avec tous les jetons vérifiés §5.2, grille blueprint désactivée en HC/`forced-colors`, `@container`, `scrollbar-color` + fallback `@supports not`, `.sr-only` `clip-path`, `dvh`, `dialog:modal`/`dialog::backdrop` `overscroll-behavior: contain`, `.table-wrap`, `.lv-spacer { height: var(--lv-total-h, 0px); }` / `.lv-window { transform: translateY(var(--lv-offset-y, 0px)); }` et importer `./styles/index.css` dans `main.tsx`.
  - Mettre à jour `types/api.ts`, `types/sse.ts`, `api/client.ts`, `api/sse.ts` (fermer sur `job.snapshot` terminal pour éviter la reconnexion infinie), créer `lib/errors.ts`, et réécrire `lib/ringBuffer.ts` en tableau circulaire fixe (`head`, `count`, `version`, 0 `Array.shift()`).

- [ ] **Step 4: Exécuter `tsc` et Vitest pour vérifier PASS**
  Run: `Push-Location cockpit/web; npx.cmd tsc --noEmit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npx.cmd vitest run src/__tests__/tokensAndConfig.test.ts src/__tests__/apiAndSse.test.ts src/__tests__/ringBuffer.test.ts; Pop-Location`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add AGENTS.md cockpit/web/index.html cockpit/web/tsconfig.json cockpit/web/src/main.tsx cockpit/web/src/styles cockpit/web/src/types cockpit/web/src/api cockpit/web/src/lib/ringBuffer.ts cockpit/web/src/lib/errors.ts cockpit/web/src/__tests__/tokensAndConfig.test.ts cockpit/web/src/__tests__/apiAndSse.test.ts cockpit/web/src/__tests__/ringBuffer.test.ts; git commit -m "feat(cockpit-web): add Black Dark Blueprint CSS layers, ES2023 types and O(1) ring buffer"`

---

### Task 7: State Split (4 Providers), Hash Router, `useJobStream` rAF & Keyboard Shortcuts

**Files:**
- Create: `cockpit/web/src/lib/hashRouter.ts`, `cockpit/web/src/hooks/{useNavUi.tsx,useEnv.tsx,useJobs.tsx,useTelemetry.tsx}`, `cockpit/web/src/__tests__/stateAndRouting.test.tsx`
- Modify: `cockpit/web/src/hooks/{useCockpitState.tsx,useTelemetryStream.ts,useJobStream.ts,useKeyboardShortcuts.ts}`
- Test: `cockpit/web/src/__tests__/{ringBufferAndShortcuts.test.tsx,stateAndRouting.test.tsx}`

**Interfaces:**
- Consumes: Task 6 (`types/api.ts`, `types/sse.ts`, `api/client.ts`, `api/sse.ts`, `lib/ringBuffer.ts`).
- Produces (consommé par Tasks 8–10) :
  - `lib/hashRouter.ts` : `parseCockpitHash(hash: string): ParsedRoute`, `formatCockpitHash(route: ParsedRoute): string`, `titleForRoute(route: ParsedRoute): string` (routes `#dashboard`, `#studio`, `#experts/<tab>`, `#benchmarks`, `#conformance/<tab>`, `#history`, `#architecture/<mode>[/<id>]`).
  - `useNavUi()` (`activeView`, `expertTab`, `conformanceTab`, `architectureRoute`, `theme`, `setTheme`, `toggleTheme`, `railCollapsed`, `mobileNavOpen`, `jobsDrawerOpen`, `helpModalOpen`, `hasActiveLogViewer`, `registerLogViewer`, `announcePolite`, `announceAssertive`), `useEnv()`, `useJobs()`, `useHostGpuTelemetry()`, `useLocksColabTelemetry()`.
  - `CockpitProvider` (facade rétrocompatible acceptant `hydrateConfig?: boolean` à `false` par défaut, `true` dans `App.tsx`, composant les 4 providers + `TelemetryProvider` isolé).
  - `useJobStream(jobId, opts)` : batching `requestAnimationFrame` sur `target.log`, expose `expertResult: ExpertCompletedEventPayload | null`, `targetProgress`, `locksHeld`, `queuePosition`, `benchIterations`, `0 eslint-disable`.

- [ ] **Step 1: Écrire les tests échouants (Task 7 + Review Focus #5)**
  - `stateAndRouting.test.tsx` :
    - `hydrates_theme_and_colab_enabled_from_get_config_when_hydrate_config_true` (F5 restaure `high-contrast` et `data-theme`, tandis que `hydrateConfig` omis fait `0` appel `GET /api/v1/config`).
    - `hash_router_syncs_url_hash_and_document_title_on_navigation_and_hashchange`.
    - `telemetry_host_ticks_do_not_rerender_nav_ui_consumers` (compteur de renders sur consommateur `useNavUi` reste à `1` après 5 ticks `telemetry.host`).
    - `use_job_stream_batches_logs_with_raf_and_captures_expert_completed`.
  - `ringBufferAndShortcuts.test.tsx` :
    - `space_shortcut_only_prevents_default_when_log_viewer_active` (**Review Focus #5** : `Space` hors `LogViewer` n'appelle PAS `preventDefault()` ; avec `hasActiveLogViewer: true`, appelle `onToggleLogPause`).
    - `keyboard_shortcuts_ignore_ime_is_composing_and_open_help_on_question_mark`.

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit/web; npx.cmd vitest run src/__tests__/ringBufferAndShortcuts.test.tsx src/__tests__/stateAndRouting.test.tsx; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter `hashRouter.ts`, les 4 providers, `useTelemetryStream`, `useJobStream` et `useKeyboardShortcuts`**
  - Implémenter `lib/hashRouter.ts` + sync `hashchange`, `document.title`, `startViewTransition` optionnel (gardé par `typeof document.startViewTransition === "function" && !reducedMotion`) + focus `<main id="main-content">` dans `.finished`.
  - Scinder `useCockpitState.tsx` en `useNavUi.tsx`, `useEnv.tsx`, `useJobs.tsx`, `useTelemetry.tsx` (avec 2 contextes internes `HostGpuTelemetryContext` et `LocksColabTelemetryContext` pour isoler les ticks 500 ms) et câbler `hydrateConfig` (`cockpitApi.getConfig()`).
  - Mettre à jour `useTelemetryStream.ts` pour consommer `locks.updated` et `colab.sessions` (`cu_balance: number | null`).
  - Mettre à jour `useJobStream.ts` : batching rAF sur `target.log`, gestion `expert.completed`, suppression du `eslint-disable` (`L311`).
  - Mettre à jour `useKeyboardShortcuts.ts` : garde `event.isComposing`, `Space` conditionné à `hasActiveLogViewer`, `Ctrl+Enter` `preventDefault()` uniquement si `onSubmitActiveForm` défini, touche `?` → `onOpenHelp`.

- [ ] **Step 4: Exécuter les tests pour vérifier PASS**
  Run: `Push-Location cockpit/web; npx.cmd tsc --noEmit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npx.cmd vitest run src/__tests__/ringBufferAndShortcuts.test.tsx src/__tests__/stateAndRouting.test.tsx; Pop-Location`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add cockpit/web/src/lib/hashRouter.ts cockpit/web/src/hooks cockpit/web/src/__tests__/ringBufferAndShortcuts.test.tsx cockpit/web/src/__tests__/stateAndRouting.test.tsx; git commit -m "feat(cockpit-web): split context providers, add hash routing, rAF log batching and scoped shortcuts"`

---

### Task 8: Primitives Natives (`<dialog>`, `<TabList>`, `<DataTable>`), Shell, `LogViewer` Virtualisé & 4 Graphiques SVG

**Files:**
- Create: `cockpit/web/src/components/{TabList.tsx,DataTable.tsx,ColabConfirmModal.tsx,ActiveJobBar.tsx,ErrorBoundary.tsx,KeyboardHelpModal.tsx}`, `cockpit/web/src/__tests__/chartsAndPrimitives.test.tsx`
- Modify: `cockpit/web/src/components/{ModalDialog.tsx,JobsDrawer.tsx,AppShell.tsx,ColabTopbarBanner.tsx,LogViewer.tsx,ErrorActionBanner.tsx,StatusBadge.tsx}`, `cockpit/web/src/components/charts/{LogLogChart.tsx,MaxRoeGauge.tsx,GpuSparkline.tsx,BoxBarChart.tsx}`, `cockpit/web/src/__tests__/{setup.ts,shellAndModal.test.tsx}`
- Test: `cockpit/web/src/__tests__/{shellAndModal.test.tsx,chartsAndPrimitives.test.tsx}`

**Interfaces:**
- Consumes: Task 6 (CSS `@layer`, `ErrorActionId`, types), Task 7 (`useNavUi`, `useEnv`, `useJobs`, `useLocksColabTelemetry`, `useJobStream`).
- Produces (consommé par Tasks 9–10) :
  - `ModalDialog` (`<dialog>` natif `showModal()`, `closedby="any"` + fallback `pointerdown`/`pointerup` ≤ 15 L, 0 `role="dialog"`/`aria-modal` redondants) & `JobsDrawer` (`<dialog id="jobs-drawer">`, routage `extra_kind` → `job.kind`).
  - `TabList<T extends string>({ ariaLabel, tabs, activeId, onChange })` (APG : roving `tabindex`, `ArrowLeft`/`ArrowRight`/`Home`/`End`, 1 ligne).
  - `DataTable` (`.table-wrap` focusable `role="region"`, `<caption>`, `<th scope="col|row">`, `@container`).
  - `ColabConfirmModal({ open, title, accelerator, estimateText, overBudget, budgetOverrideConfirmed, onToggleBudgetOverride, onConfirm, onClose })` (partagée entre `FibGpuColabView` et `BenchmarksView`).
  - `ActiveJobBar({ jobId, onJobCompleted? })` (état, `locksHeld`, `queuePosition`, `targetProgress`, `Annuler`, `LogViewer` dépliable).
  - `LogViewer` virtualisé (CSSOM `--lv-total-h`/`--lv-offset-y`, follow-tail, filtre cible/niveau, `<search>`, Copier, `"Pause logs"` + `aria-pressed`, enregistre `registerLogViewer`).
  - `ErrorActionBanner` (support des 16 `ErrorActionId` incluant `use_colab_gpu`, `build_missing_target`, `confirm_budget_override`, `open_colab_optin`).
  - `ErrorBoundary`, `KeyboardHelpModal`, `StatusBadge` (variante `"colab"` pointillée `#2DD4BF`).

- [ ] **Step 1: Écrire les tests échouants (Task 8 + Review Focus #4 et #5)**
  - `setup.ts` : ajouter le shim `HTMLDialogElement.prototype.showModal` / `.close` pour jsdom 26.
  - `shellAndModal.test.tsx` : adapter topbar `.cockpit-topbar`, `<nav aria-label="Principale">`, `<dialog>` natif (`getByRole("dialog")`, `dialog[open]`), bouton fixe `"Haut contraste"` + `aria-pressed` ; ajouter test rail replié (`aria-label` sur les 7 boutons + icônes SVG) et `JobsDrawer` routage `extra_kind === "fibpoly_bench"` → `experts/fibpoly`.
  - `chartsAndPrimitives.test.tsx` :
    - `colab_topbar_banner_shows_dash_not_low_balance_when_cu_balance_is_null` (**Review Focus #4** : `cu_balance: null` n'affiche ni `0.00 CU` ni `Solde CU bas (< 5 CU)` ; `data-testid="colab-topbar-banner"` englobe Ligne 1 + Ligne 2).
    - `modal_dialog_ignores_inside_drag_backdrop_up_and_log_viewer_caps_dom_nodes` (**Review Focus #5** : `pointerdown` dedans + `pointerup` dehors ne ferme pas le `<dialog>` ; `LogViewer` avec 10 000 lignes rend `< 80` `.log-line` et écrit `--lv-total-h` / `--lv-offset-y` via CSSOM).
    - `tablist_supports_apg_arrow_home_end_navigation`, `log_log_chart_applies_target_colors_to_legend_and_distinct_dashes`, `max_roe_gauge_aligns_ticks_at_0_375_75_100_percent`, `gpu_sparkline_renders_circle_for_single_sample`, `box_bar_chart_colors_by_family_and_wraps_table`, `error_action_banner_handles_all_16_action_ids`.

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit/web; npx.cmd vitest run src/__tests__/shellAndModal.test.tsx src/__tests__/chartsAndPrimitives.test.tsx; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter toutes les primitives, le Shell, `LogViewer` et les 4 graphiques SVG (0 prop JSX `style={{`)**
  - Migrer `ModalDialog.tsx` et `JobsDrawer.tsx` sur `<dialog>` natif + fallback `closedby` sur paire `pointerdown`/`pointerup` hors `getBoundingClientRect()`.
  - Créer `TabList.tsx`, `DataTable.tsx`, `ColabConfirmModal.tsx`, `ActiveJobBar.tsx`, `ErrorBoundary.tsx`, `KeyboardHelpModal.tsx`.
  - Refondre `AppShell.tsx` (skip link, `<main id="main-content" tabIndex={-1}>`, rail SVG + `aria-label` + tiroir mobile `<= 768px`, badges `GPU`/`RAM` branchés sur `useLocksColabTelemetry().locks`, bouton fixe `"Haut contraste"` + `aria-pressed`, bouton `?`) et `ColabTopbarBanner.tsx` (conteneur `data-testid="colab-topbar-banner"` 2 étages, `cu_balance: number | null`, lecture directe `err.details` sur `409`).
  - Refondre `LogViewer.tsx` (virtualisation `< 80` nœuds + CSSOM `--lv-total-h`/`--lv-offset-y`, follow-tail, filtre, `<search>`, Copier, `"Pause logs"` + `aria-pressed`) et `ErrorActionBanner.tsx` (16 `ErrorActionId`, `0` inline style).
  - Corriger `LogLogChart.tsx`, `MaxRoeGauge.tsx`, `GpuSparkline.tsx`, `BoxBarChart.tsx` (toutes coordonnées par attributs SVG, 0 `style={{`).

- [ ] **Step 4: Exécuter les tests pour vérifier PASS**
  Run: `Push-Location cockpit/web; npx.cmd tsc --noEmit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npx.cmd vitest run src/__tests__/shellAndModal.test.tsx src/__tests__/chartsAndPrimitives.test.tsx; Pop-Location`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add cockpit/web/src/components cockpit/web/src/__tests__/setup.ts cockpit/web/src/__tests__/shellAndModal.test.tsx cockpit/web/src/__tests__/chartsAndPrimitives.test.tsx; git commit -m "feat(cockpit-web): add native dialog/tablist/table primitives, virtualized LogViewer and chart fixes"`

---

## Vague 2 — Vues Frontend (2 tâches parallèles, fichiers 100 % disjoints)

### Task 9: `App.tsx` & Vues Cœur/Analytiques (`Dashboard`, `Studio`, `Benchmarks`, `History`, `Architecture`)

**Files:**
- Create: `cockpit/web/src/views/{StudioConfigForm.tsx,StudioPreflightCard.tsx,StudioLiveExecution.tsx}`, `cockpit/web/src/__tests__/benchmarksLive.test.tsx`
- Modify: `cockpit/web/src/App.tsx`, `cockpit/web/src/views/{DashboardView.tsx,StudioView.tsx,StudioResultsPanel.tsx,BenchmarksView.tsx,HistoryView.tsx,ArchitectureView.tsx}`
- Test: `cockpit/web/src/__tests__/{dashboardAndStudio.test.tsx,historyView.test.tsx,architectureView.test.tsx,benchmarksLive.test.tsx,benchmarksAndConformance.test.tsx}` *(lecture/exécution sans modifier `benchmarksAndConformance.test.tsx`)*

**Interfaces:**
- Consumes: Task 3 (API `/benchmarks`, `logs`, `locks.updated`), Task 4 & 5 (protocole `fibonacci:theme-sync` + `present`), Task 6–8 (`TabList`, `DataTable`, `ColabConfirmModal`, `ActiveJobBar`, `ErrorBoundary`, `KeyboardHelpModal`, `toViewError`, 4 providers).
- Produces:
  - `App.tsx` : `<CockpitProvider hydrateConfig>` + `TelemetryProvider` isolé + `ErrorBoundary` + `React.lazy()` par vue + `KeyboardHelpModal`.
  - `StudioView` découpée (`StudioConfigForm`, `StudioPreflightCard`, `StudioLiveExecution`, `StudioResultsPanel` avec `toSorted()` ES2023).
  - `BenchmarksView` chargée par `GET /api/v1/benchmarks` + `override_warnings` + `<ColabConfirmModal>` (si `colabEnabled` et cible Colab cochée) + `initialCampaigns` préservé pour rétrocompatibilité tests.
  - `ArchitectureView` sans double scroll (`100dvh`), `allowFullScreen` + `allow="fullscreen; clipboard-write"`, `postMessage` `fibonacci:theme-sync` (avec `present`), resync drilldown dans `onLoad`, bouton fixe `"Plein écran"` + `aria-pressed`.

- [ ] **Step 1: Écrire les tests échouants**
  - `dashboardAndStudio.test.tsx` : pas de flash squelette quand `env` déjà présent ; build Dashboard affiche `ActiveJobBar` + `refreshEnv()` ; `StudioResultsPanel` réinitialise `liveSci`/`decimalExpanded` sur changement de `job.id` ; pré-vol invalidé au changement de `N`/`targets` ; `build_missing_target` et `use_colab_gpu` (0 CU) câblés ; validation sur `blur`/`submit` sans `role="alert"` à chaque frappe.
  - `benchmarksLive.test.tsx` : charge `GET /api/v1/benchmarks` au montage, affiche `override_warnings`, n'affiche les cibles Colab que si `colabEnabled === true`, ouvre `<ColabConfirmModal>` sur cible Colab.
  - `historyView.test.tsx` : `<search>` ne déclenche pas de `fetch` à chaque caractère (uniquement submit/debounce 300 ms), `handleExport` transmet `from`/`to` via `cockpitApi.exportHistory`, colonne `created_at` affichée, `Détails & logs` rend les `job.logs` archivés + `downloadJobReport`, bouton état vide injecte `100M`.
  - `architectureView.test.tsx` : mettre à jour libellé fixe `"Plein écran"` + `aria-pressed="true"` (`L271`), vérifier `allowFullScreen` + `allow="fullscreen; clipboard-write"`, envoi `postMessage` `fibonacci:theme-sync` (avec `theme: "high-contrast", contrast: "high"` sans recharger l'iframe), et resync drilldown `onLoad` sur `contentWindow.location.pathname`.

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit/web; npx.cmd vitest run src/__tests__/dashboardAndStudio.test.tsx src/__tests__/benchmarksLive.test.tsx src/__tests__/historyView.test.tsx src/__tests__/architectureView.test.tsx; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter `App.tsx` et les 5 vues cœur/analytiques (0 prop JSX `style={{`, 0 `eslint-disable`)**
  - Refactoriser `App.tsx` (`React.lazy()`, `ErrorBoundary`, `hydrateConfig`, arbitrage `Escape` par pile d'overlays).
  - Mettre à jour `DashboardView.tsx`, découper `StudioView.tsx` (+ `StudioResultsPanel.tsx` avec `results.toSorted(...)`), câbler `BenchmarksView.tsx` (supprimer les 2 `eslint-disable`), moderniser `HistoryView.tsx`, et refondre `ArchitectureView.tsx` (iframe directe `?theme=dark&contrast=<normal|high>&present=1` sur diagrammes, `postMessage`, resync `onLoad`).

- [ ] **Step 4: Exécuter les tests pour vérifier PASS**
  Run: `Push-Location cockpit/web; npx.cmd tsc --noEmit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npx.cmd vitest run src/__tests__/dashboardAndStudio.test.tsx src/__tests__/benchmarksLive.test.tsx src/__tests__/historyView.test.tsx src/__tests__/architectureView.test.tsx src/__tests__/benchmarksAndConformance.test.tsx; Pop-Location`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add cockpit/web/src/App.tsx cockpit/web/src/views/DashboardView.tsx cockpit/web/src/views/Studio*.tsx cockpit/web/src/views/BenchmarksView.tsx cockpit/web/src/views/HistoryView.tsx cockpit/web/src/views/ArchitectureView.tsx cockpit/web/src/__tests__/dashboardAndStudio.test.tsx cockpit/web/src/__tests__/benchmarksLive.test.tsx cockpit/web/src/__tests__/historyView.test.tsx cockpit/web/src/__tests__/architectureView.test.tsx; git commit -m "feat(cockpit-web): refactor core views, Benchmarks live feed and ArchitectureView theme bridge"`

---

### Task 10: Vues Expertes & Conformité (`Experts`, `FibCPU`, `FibPoly`, `FibGpuLocal`, `FibGpuColab`, `Conformance`, `FibcInspector`)

**Files:**
- Create: `cockpit/web/src/views/colab/{ColabGovernancePanel.tsx,ColabSessionsPanel.tsx,ColabRunBenchForm.tsx,ColabLiveMonitor.tsx}`, `cockpit/web/src/__tests__/conformanceLive.test.tsx`
- Modify: `cockpit/web/src/views/{ExpertsView.tsx,FibCpuExpertView.tsx,FibPolyExpertView.tsx,FibGpuLocalView.tsx,FibGpuColabView.tsx,ConformanceView.tsx,FibcInspectorView.tsx}`
- Test: `cockpit/web/src/__tests__/{fibCpuExpert.test.tsx,fibPolyExpert.test.tsx,fibGpuLocal.test.tsx,colabView.test.tsx,fibcInspector.test.tsx,conformanceLive.test.tsx}`

**Interfaces:**
- Consumes: Task 3 (`expert.completed`, `extra_kind`/`extra_result`, `stop-all 409 ErrorEnvelope`), Task 6–8 (`TabList`, `DataTable`, `ColabConfirmModal`, `ActiveJobBar`, `ErrorActionBanner`, `toViewError`, 4 providers).
- Produces:
  - `FibGpuColabView` découpée en 4 sous-composants dans `views/colab/`, source de vérité unique (`useEnv` + `useLocksColabTelemetry`), suivi live visible après fermeture modale, auto-refresh `cumulated_cu` post-job Colab, ajout optimiste orphelin sur `409`.
  - Toutes les vues expertes et Conformité raccordées aux flux SSE réels (`target.completed` / `parity.evaluated` pour `FibCPU`, `FibGpuLocal`, `Conformance` onglet `sci` ; `expert.completed` pour `FibPoly`, `Conformance` onglet `identities`, `FibcInspector` `verify`).

- [ ] **Step 1: Écrire les tests échouants (Task 10 + Review Focus #2)**
  - `fibCpuExpert.test.tsx` : raccord `lastResult` via SSE (`ActiveJobBar`, téléchargement `pprof` via `downloadFibCpuProfile`, auto-refresh calibration après `calibrate`).
  - `fibGpuLocal.test.tsx` : raccord `max_roe` / `benchResult`, validation client `benchScales`, action `build_missing_target`.
  - `fibPolyExpert.test.tsx` : `fibpoly_expert_renders_partial_differentiel_groups_on_exit_3` (**Review Focus #2** : consomme `expert.completed` `differentiel` même sur `status: "failed"` + `exit_code: 3`), raccord `echelle`/`fibpoly_bench`, `override_warnings` sur `warnPySlow`/`warnQuadratic`, `<label>`/`aria-label` sur `<select>` format matrice.
  - `colabView.test.tsx` : adapter sélecteur modal (`getByRole("dialog")` / `dialog[open]` au lieu de `[role="dialog"]` `L125`), vérifier suivi live `ColabLiveMonitor` post-modale, désactivation contextuelle `--remote-build` (`cpu-flint`) / `--allow-slow-fp64` (hors `cuda-cufft`), recharge `cumulated_cu` en fin de job Colab, ajout optimiste orphelin inconnu sur `409`.
  - `fibcInspector.test.tsx` : `<h2>` unique (pas de `<h1>`), **sélecteur de trames par page** (navigation trames `0..199`), `.dropzone` activable au clic/clavier, suivi `verifyFibc` sur `expert.completed` (`fibc_verify`), boutons Copier SHA-256/limbs.
  - `conformanceLive.test.tsx` : `<TabList>` APG, onglet `suites` (`LogViewer` + blocage si 0 paquet), onglet `identities` consommant `expert.completed` (`{ results }`), onglet `sci` consommant `target.completed` + `parity.evaluated` (et non `expert.completed`).

- [ ] **Step 2: Exécuter les tests pour vérifier FAIL**
  Run: `Push-Location cockpit/web; npx.cmd vitest run src/__tests__/fibCpuExpert.test.tsx src/__tests__/fibGpuLocal.test.tsx src/__tests__/fibPolyExpert.test.tsx src/__tests__/colabView.test.tsx src/__tests__/fibcInspector.test.tsx src/__tests__/conformanceLive.test.tsx; Pop-Location`
  Expected: FAIL.

- [ ] **Step 3: Implémenter les vues expertes, le découpage `FibGpuColabView` et Conformité/FIBC (0 prop JSX `style={{`)**
  - Mettre à jour `ExpertsView.tsx` (`<TabList>` APG + préservation d'état local via `hidden` entre onglets).
  - Raccorder `FibCpuExpertView.tsx`, `FibGpuLocalView.tsx`, `FibPolyExpertView.tsx`, `ConformanceView.tsx` et `FibcInspectorView.tsx` sur `useJobStream`/`ActiveJobBar`, `DataTable`, `toViewError()`.
  - Découper `FibGpuColabView.tsx` en `colab/{ColabGovernancePanel,ColabSessionsPanel,ColabRunBenchForm,ColabLiveMonitor}.tsx` en réutilisant `<ColabConfirmModal>` (Task 8) et en supprimant les 4 `useEffect` de duplication.

- [ ] **Step 4: Exécuter les tests pour vérifier PASS**
  Run: `Push-Location cockpit/web; npx.cmd tsc --noEmit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npx.cmd vitest run src/__tests__/fibCpuExpert.test.tsx src/__tests__/fibGpuLocal.test.tsx src/__tests__/fibPolyExpert.test.tsx src/__tests__/colabView.test.tsx src/__tests__/fibcInspector.test.tsx src/__tests__/conformanceLive.test.tsx; Pop-Location`
  Expected: PASS.

- [ ] **Step 5: Commit**
  Run: `git add cockpit/web/src/views/ExpertsView.tsx cockpit/web/src/views/Fib*.tsx cockpit/web/src/views/colab cockpit/web/src/views/ConformanceView.tsx cockpit/web/src/__tests__/fib*.test.tsx cockpit/web/src/__tests__/colabView.test.tsx cockpit/web/src/__tests__/conformanceLive.test.tsx; git commit -m "feat(cockpit-web): wire expert and conformance views, split FibGpuColabView and add FIBC frame selector"`

---

## Vague 3 — Intégration, E2E, Captures visuelles & Contre-vérification

### Task 11: Build Intégré `-tags embed_ui`, Playwright E2E, Captures Visuelles, Re-scan MWG & Contrôle 0 CU

**Files:**
- Create: `cockpit/web/e2e/blueprint-refonte.spec.ts`
- Modify: `cockpit/web/e2e/{smoke-mvp.spec.ts,v2-colab-mock.spec.ts}`
- Rebuild (gitignored ou embarqué): `cockpit/web/dist/*`, `cockpit/build/cockpit.exe`

**Interfaces:**
- Consumes: tous les livrables des Tasks 1 à 10.
- Produces: binaire `cockpit/build/cockpit.exe` (`-tags embed_ui`) vérifié en conditions réelles + preuves automatisées et captures visuelles pleine fenêtre pour la timeline Swarm, à `0 CU` strict.

- [ ] **Step 1: Mettre à jour les E2E existants et écrire `cockpit/web/e2e/blueprint-refonte.spec.ts`**
  - `smoke-mvp.spec.ts` : adapter les assertions `aria-pressed` / libellé fixe `"Haut contraste"` (`L94`, `L137`, `L140`).
  - `v2-colab-mock.spec.ts` : adapter `dialog[open]` / `getByRole("dialog")` (`L180`, `L185`), vérifier `cu_balance: null` sans faux flash `Solde CU bas`, et `stop-all 409` en `ErrorEnvelope`.
  - `blueprint-refonte.spec.ts` :
    1. Persistance `high-contrast` après rechargement complet `F5` + navigation hash `#experts/fibgpu-colab` + Précédent/Suivant navigateur.
    2. Responsive `375×812` (tiroir mobile, `document.documentElement.scrollWidth <= 375`), `768×1024`, et topbar `1280×720` (`height === 48px`, 0 clipping).
    3. `LogViewer` avec 10 000 lignes SSE simulées (`< 80` `.log-line` DOM) + vérification que `Space` fait défiler Dashboard sans être intercepté.
    4. `ArchitectureView` : 0 double chrome en `?embed=1`, bascule `Haut contraste` sans rechargement d'iframe (`data-contrast="high"` via `postMessage`), drilldown resynchronisant la pilule active et préservant `data-present="true"`, exports réels SVG (Black Dark Blueprint) + PNG / Share Card / WebM (High Contrast), ouverture Atlas 3D `.a3d` `analysis-root-ts.html` sous CSP `connect-src 'none'`, ouverture autonome `file://` de `architecture/atlas/index.html` (`0 console.error`), et `GET /architecture-docs/../presentation.html` → `400`.
    5. Captures visuelles pleine fenêtre (sauvegardées dans `cockpit/web/test-results/blueprint-captures/`) : Dashboard, Studio, FibGPU Colab, Architecture (Portail + 1 diagramme Blueprint + 1 diagnostic) en **Black Dark Blueprint** (`1440×900` et `768×1024`) et **High Contrast AAA** (`1440×900`).

- [ ] **Step 2: Construire le frontend Vite et le binaire Go `-tags embed_ui`**
  Run (PowerShell 5.1) :
  ```powershell
  Push-Location cockpit/web; npx.cmd tsc --noEmit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npx.cmd vitest run; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; npm.cmd run build; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; Pop-Location
  $sha = (git rev-parse --short HEAD).Trim()
  Push-Location cockpit; go build -tags embed_ui -trimpath -ldflags="-s -w -X main.Version=$sha -X main.Commit=$sha" -o build/cockpit.exe ./cmd/cockpit; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; Pop-Location
  ```
  Expected: `exit 0`, chunks lazy présents dans `cockpit/web/dist/assets/`, binaire `cockpit/build/cockpit.exe` reconstruit.

- [ ] **Step 3: Exécuter toutes les portes automatisées (Go, Atlas, E2E, MWG, hygiène statique, 0 CU)**
  Run (PowerShell 5.1) :
  ```powershell
  Push-Location cockpit; go vet -tags embed_ui ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; go test -race -tags embed_ui -count=1 ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; Pop-Location
  node architecture/scripts/verify-atlas-portal.mjs; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  node architecture/scripts/harmonize-atlas-artifacts.mjs --check; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  Push-Location cockpit/web; npx.cmd playwright test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; Pop-Location
  npx.cmd -y modern-web-guidance@latest legacy-scan cockpit/web/src --json; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  npx.cmd -y modern-web-guidance@latest legacy-scan architecture/atlas/index.html architecture/atlas/styles.css architecture/atlas/app.js --json; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  ```
  Vérifications statiques obligatoires (`0` match attendu) :
  ```powershell
  Get-ChildItem -Path "cockpit/web/src" -Recurse -Include *.tsx | Select-String -Pattern "style=\{\{"
  Get-ChildItem -Path "cockpit/web/src","cockpit/internal","cockpit/cmd" -Recurse -Include *.ts,*.tsx,*.go | Select-String -Pattern "@ts-ignore|@ts-expect-error|eslint-disable|nolint|nosec"
  ```
  Contrôle final **0 CU strict** (si `FibGPU/build/fibgpu.exe` présent) :
  ```powershell
  FibGPU/build/fibgpu.exe colab status --json
  ```
  Expected: `19/19` paquets Go PASS (`TestCockpitInvariants` 5/5), `100 %` Vitest PASS, `100 %` Playwright PASS (`zero_external_network`, `0 console.error`), `0` constat `legacy-scan` dans `cockpit/web/src` et portail Atlas, `0` prop JSX `style={{`, `0` suppression de lint, `sessions: []` (`0` orphelin, `0 CU` consommé), captures visuelles inspectées.

- [ ] **Step 4: Commit final E2E**
  Run: `git add cockpit/web/e2e; git commit -m "test(cockpit-e2e): add Black Dark Blueprint, HC, Atlas postMessage and visual verification suite"`
