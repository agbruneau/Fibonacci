# Cockpit Web Fibonacci — Plan d'implémentation

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Construire le **Cockpit Web Fibonacci** (`cockpit/`), un binaire Go `1.26+` autonome embarquant une interface React/TypeScript (*Black Dark*, `0 CDN`), permettant de piloter, diagnostiquer, comparer et vérifier localement (`0 CU` par défaut, Google Colab opt-in en Phase 3) les quatre modules intouchés `FibCPU/`, `FibPolyglotte/`, `FibGPU/` et `tests/`.

**Architecture:** `cockpit/` est ajouté à la racine comme 5e module Go autonome (sans `go.work`), important uniquement les paquets publics `tests/runner` et `tests/fibc` via `require` + `replace ../tests`, complétés par `github.com/klauspost/compress/zstd` (et `modernc.org/sqlite` en Phase 3, zéro CGO). Tous les modules existants sont pilotés exclusivement par sous-processus (`exec.CommandContext`, zéro shell, routage transparent Windows ↔ WSL2 pour `FibGPU`), orchestrés par 5 verrous canoniques et exposés sur `127.0.0.1:<port>` via REST JSON (`X-Cockpit-Token`, tickets téléchargement `30 s`, `uint64` en chaînes) et SSE (`fetch()` + `ReadableStream`, `Last-Event-ID`/`job.snapshot`).

**Tech Stack:** Go `1.26+` (`net/http`, `os.Root`, `//go:embed`), `github.com/klauspost/compress/zstd`, `modernc.org/sqlite` (Phase 3), React `19`, Vite, TypeScript strict (`tsc --noEmit`), SVG natif hors ligne (`0 CDN`), Vitest + Testing Library (`jsdom`), Playwright, PowerShell `5.1+` ASCII 7 bits (`scripts/cockpit.ps1`) et Bash (`scripts/cockpit.sh`).

**Spec:** [`DashboardPRD.md`](DashboardPRD.md) (`v1.0`, `2026-12-09`) — les exécuteurs lisent ce plan et `DashboardPRD.md` conjointement.

| Champ | Valeur |
|---|---|
| **Document** | `DashboardPlan.md` (racine du dépôt `Fibonacci`) |
| **Version** | `1.0` |
| **Date** | `2026-12-09` |
| **Régime** | **Production** — TDD strict, vérifications exécutables Win PS 5.1+ / Linux, commits incrémentaux |
| **Découpage** | `32` tâches continues : Phase 1 MVP Local (`Task 1..17`), Phase 2 V1 Expertise & Conformité (`Task 18..27`), Phase 3 V2 Colab Opt-in & Analytique (`Task 28..32`) |

---

## Table des matières

- [Global Constraints](#global-constraints)
- [Review Focus](#review-focus)
- [Contrats réutilisés de tests et écarts vérifiés](#contrats-réutilisés-de-tests-et-écarts-vérifiés)
- [Carte complète des fichiers](#carte-complète-des-fichiers)
- [Graphe de dépendances et parallélisme](#graphe-de-dépendances-et-parallélisme)
- [Phase 1 — MVP Local (0 CU)](#phase-1--mvp-local-0-cu)
- [Phase 2 — V1 Expertise locale, Benchmarks et Conformité (0 CU)](#phase-2--v1-expertise-locale-benchmarks-et-conformité-0-cu)
- [Phase 3 — V2 Google Colab Opt-in et Analytique](#phase-3--v2-google-colab-opt-in-et-analytique)
- [Matrice de traçabilité (100 % DashboardPRD.md vers Tâches)](#matrice-de-traçabilité-100--dashboardprdmd-vers-tâches)
- [Porte de non-régression du monorepo](#porte-de-non-régression-du-monorepo)

---

## Global Constraints

Toutes les tâches de ce plan héritent impérativement des contraintes suivantes, copiées avec leurs valeurs exactes depuis `DashboardPRD.md` `v1.0` :

1. **Isolation stricte du monorepo (`P1`, `AC-01`)** : zéro fichier modifié dans `FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `tests/` et `architecture/` ; aucun fichier `go.work` ; aucun import `internal/` des 4 modules voisins ; `cockpit/go.mod` utilise uniquement `require github.com/agbruneau/Fibonacci/tests v0.0.0` + `replace github.com/agbruneau/Fibonacci/tests => ../tests`.
2. **Garantie `0 CU` par défaut (`P2`, `SEC-CU-01`, `ADR-C04`, `AC-02`)** : `colab_enabled = false` par défaut ; zéro invocation `colab` au démarrage, sur refresh, dans les runs locaux, benchmarks locaux, suites `tests/` ou inspecteur `.fibc` ; `tests/runner` conserve intact `ErrColabForbidden` ; `POST /api/v1/runs` et `POST /api/v1/benchmarks` rejettent Colab (`403 ERR_COLAB_DISABLED`) sans `colab_enabled == true && confirmed_cu_optin == true` ; `GET /api/v1/colab/{doctor,status,usage}` exigent `colab_enabled == true` ; seul `POST /api/v1/colab/stop-all` reste toujours autorisé.
3. **Go pur sans CGO et packaging mono-binaire (`ADR-C01`, `Q19`)** : Go `1.26+`, zéro dépendance CGO (télémétrie native `telemetry_{windows,linux,darwin}.go`, `klauspost/compress/zstd`, `modernc.org/sqlite` en Phase 3) ; `//go:embed all:dist` vit exclusivement dans `cockpit/web/embed.go` (`//go:build embed_ui`) avec `cockpit/web/embed_stub.go` (`//go:build !embed_ui`) pour que `go -C cockpit test -race ./...` passe sans build Vite.
4. **Sécurité boucle locale et zéro shell (`P5`, `SEC-NET-01`, `SEC-NET-02`, `SEC-EXEC-01`, `SEC-FS-01`, `SEC-LOG-01`)** : bind IPv4 strict `127.0.0.1:<port>` (défaut `8765`, `--port 0` permis en tests, flags `--addr` et `--allow-remote` absents) ; `ReadHeaderTimeout: 10s`, `IdleTimeout: 60s`, `WriteTimeout: 0` ; validation `Host` ∈ `{127.0.0.1:<port>, localhost:<port>}`, `Origin` et `Sec-Fetch-Site` ; zéro `Access-Control-Allow-Origin` ; `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store` sur `GET /`, CSP `default-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:` ; jeton `256 bits` uniquement dans `<meta name="cockpit-token">` et `X-Cockpit-Token` (jamais en query string) ; SSE via `fetch()` + `ReadableStream` ; téléchargements streamés par ticket usage unique `30 s` (`POST /api/v1/downloads/ticket`) ; `--dev` / `--dev-origin` (défaut `http://127.0.0.1:5173`) opt-in écrivant `.cockpit-data/.dev-token` (`0600`) ; zéro `cmd /c`, `powershell -Command` ou `bash -lc` concaténant des entrées utilisateur ; confinement `os.Root` + rejet symlinks `Lstat` (seule exception lecture seule constante : `~/.fibcalc_calibration.json`) ; expurgation des secrets dans les logs/commandes.
5. **Streaming `O(1)` RAM, plafonds et précision `uint64` (`P3`, `NFR-MEM-01`, `NFR-MEM-02`, `Q08`, `Q15`, `Q24`)** : tampon fixe `64 Kio`, RSS OS backend `< 128 Mio` sur `F(10B)` (`827,6 Mio` `.fibc`/`.fibc.zst`) ; upload streamé `r.MultipartReader()` plafonné à `1 Gio` (`--max-upload-bytes`, `413 ERR_UPLOAD_TOO_LARGE`) ; anti-bombe `.zst` `2 Gio` / `60 s` / en-tête `24` octets ; multi-trames `<= 100 001` trames paginées `200`/page ; logs bornés `32 Kio` (`LimitedBuffer`), `4 096` lignes / `2 Mio` par cible (serveur) et `10 000` lignes (UI) ; décodage décimal borné à `bitlen <= 65 536`, mode `single` uniquement, jamais persisté dans `runs.jsonl`, tronqué à `500` chiffres en UI (`F(0) = "0"`) ; **100 % des `uint64` sérialisés en chaînes ASCII** (`low64`/`top_limbs` en hex `"0x..."`).
6. **Concurrence, annulation et résilience (`§4.6`, `§4.7`, `NFR-REL-01`, `Q06`, `Q09`, `Q10`, `Q25`)** : ordre canonique des 5 verrous `buildMu` (`TryLock` `409 ERR_LOCK_BUSY`) → `gpuColabMu` (découplé des verrous locaux) → `heavyRamMu` (`N >= 1B`, RAM `>= 2 Gio`, benchmark/calibration/suite `high`/`extreme`) → `gpuLocalMu` → `cpuPool` (défaut `2`, `1` si `N >= 100M`) ; grâce d'annulation `5 s` local / `30 s` Colab ; shutdown gracieux (`503`, budget `7 s` local / `35 s` Colab) ; réconciliation post-crash (`ERR_SERVER_RESTARTED`) et tolérance à la dernière ligne tronquée de `runs.jsonl` ; rotation/alerte `50 Mio` ou `25 000` entrées ; tampon SSE `4 096` événements pendant `10 min`, heartbeat `15 s`.
7. **Portabilité OS, `0 CDN` et conventions scripts (`NFR-PORT-01`, `NFR-OFF-01`, §6.1–6.3)** : support Windows 11 + WSL2, Linux natif et macOS ; zéro appel réseau externe hors Colab opt-in ; zéro CDN ; palette *Black Dark* de `architecture/presentation/styles.css` + `high-contrast` WCAG AAA (`>= 7:1`) ; aucun statut communiqué par la couleur seule ; `scripts/cockpit.ps1` en ASCII pur 7 bits + LF + sans BOM + sans `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8` ; `scripts/cockpit.sh` avec `ensure_go_toolchain >= 1.26` ; `cockpit/Makefile` avec `BUILD_FLAGS` (jamais `GOFLAGS`).
8. **Unités et langue** : unités binaires IEC (`Kio`, `Mio`, `Gio`, `Tio`, base `2^10`) ; interface et messages utilisateur en français canadien ; termes techniques, commandes, flags et identifiants en anglais.

---

## Review Focus

Ces **18 classes d'entrées et modes de défaillance implicites** (10 backend, 8 frontend) ne sont pas tous explicités comme cas de test dans le PRD mais casseraient l'expérience réelle en production. Chaque ligne est épinglée par au moins un test nommé dans sa tâche propriétaire :

| ID | Classe d'entrée / mode de défaillance implicite | Comportement attendu | Tâche et test(s) qui l'épinglent |
|---|---|---|---|
| **RF-BE-01** | **Deadlock pipe `stdout`/`stderr` et erreur précoce FIBC** : `stderr` remplit le tampon OS (`4–64 Kio`) ou le parseur `stdout` échoue avant EOF | Lecture concurrente dans 2 goroutines distinctes + drain `io.Copy(io.Discard, stdout)` avant `cmd.Wait()` | **Task 2** (`TestRunStreamedConcurrentPipesNoDeadlock`, `TestRunStreamedDrainsStdoutOnEarlyParseError`) |
| **RF-BE-02** | **Worker Linux orphelin sous `wsl -e` et `bigfft` non interruptible (`K04`, `Q06`)** | `setsid`/PGID côté WSL2 + `wsl -e kill -INT`/`-KILL -<pgid>` + Windows Job Object (`KILL_ON_JOB_CLOSE`) + grâce `5 s`/`30 s` → `0` PID résiduel `<= 6 s` local | **Task 2** (`TestCancelTerminatesProcessTreeWindowsAndPOSIX`, `TestCancelWSLSendsPGIDKillBeforeJobTerminate`), **Task 11** (`TestGracefulShutdownCancelsActiveJobs`) |
| **RF-BE-03** | **Course `buildMu` sous Windows (`ACCESS_DENIED`)** : compilation concurrente ou lancement pendant un build | `TryLock` renvoie `409 ERR_LOCK_BUSY` sur builds concurrents ; exclusion mutuelle stricte entre builds et runs | **Task 7** (`TestBuildMuTryLockReturnsConflict`, `TestBuildMuExcludesConcurrentRuns`), **Task 10** (`TestPostBuildsReturns409WhenLockBusy`) |
| **RF-BE-04** | **Bombe `.zst` (`> 2 Gio`), en-tête `24` o truqué et `> 100 001` trames** (`tests/fibc.ValidateStreamList` est non borné) | Rejet sans pic RAM (`< 128 Mio`) via `io.LimitReader(2 Gio)` + timeout `60 s` + cadrage manuel par trame + arrêt strict à la trame `100 002` | **Task 3** (`TestInspectStreamRejectsZstdBombOver2GiB`, `TestInspectStreamRejectsHeaderLengthMismatch`, `TestInspectStreamRejectsOver100001Frames`, `TestInspectStreamO1Memory`) |
| **RF-BE-05** | **Ligne `runs.jsonl` tronquée au crash et jobs figés `running`** | Démarrage tolère et ignore la dernière ligne tronquée (warning), purge `.cockpit-data/tmp/`, réconcilie tout job non terminal en `failed` (`ERR_SERVER_RESTARTED`) et n'écrit jamais `decimal_preview` | **Task 4** (`TestJSONLStoreToleratesTruncatedLastLine`, `TestJSONLStoreReconcileInterruptedJobs`, `TestJSONLStoreOmitsDecimalPreview`), **Task 11** (`TestStartupReconcilesCrashedJobsAndPurgesTmp`) |
| **RF-BE-06** | **Fuite `X-Cockpit-Token`/ADC/SSH dans les logs et contournement symlink `os.Root`** | Expurgation systématique avant SSE/stockage ; `fileId` strict `^[A-Za-z0-9._-]{1,128}$` + `os.Root` + rejet symlink `Lstat` ; tickets `30 s` usage unique sans jeton maître en URL | **Task 2** (`TestRedactSecretsMasksTokensAndKeys`), **Task 3** (`TestFileStoreRejectsSymlinkAndTraversal`), **Task 10** (`TestSecurityMiddlewareRejectsBadHostOriginAndMissingToken`, `TestDownloadTicketSingleUseAndExpiry`) |
| **RF-BE-07** | **Repli silencieux `runner.ParseTier`, asymétrie OOM `cuda-ntt`/`cuda-cufft` (`K15`) et `exit 3` `differentiel.ts`** | Tier inconnu → `422 ERR_USAGE` ; `cuda-ntt` extrait `max_supported_n=` tandis que `cuda-cufft` extrait `requested_bytes`/`free_bytes` ; `differentiel.ts` `exit 3` → `ERR_SUITE_FAILED` | **Task 6** (`TestValidateTierRejectsUnknownValue`), **Task 9** (`TestNormalizeExitCodesAllModulesAndOOMSplit`), **Task 20** (`TestDifferentielExit3MapsToSuiteFailed`) |
| **RF-BE-08** | **Destruction `FibPolyglotte/node_modules` via jonction Windows `.build/revisions` (`K10`, `SEC-FS-02`)** | Zéro `os.RemoveAll` sur `.build/revisions` ; appel exclusif à `node contracts/bench.ts --nettoyer` (seul) | **Task 11** (`TestCockpitInvariants/NoDirectRevisionsDelete`), **Task 20** (`TestCleanRevisionsInvokesBenchNettoyerOnly`) |
| **RF-BE-09** | **Contamination télémétrie en benchmark (`Q11`) et écrasement `~/.fibcalc_calibration.json` (`K07`)** | Zéro polling sans abonné SSE, ralentissement/suspension sous `heavyRamMu`, `WSL MemAvailable` max `5 s` ; `--auto-calibrate` passe `-n 0 -algo fast -q` + profil isolé `cal_<job_id>.json` | **Task 8** (`TestTelemetryZeroPollingWithoutSubscribers`, `TestTelemetryThrottlesDuringHeavyRamMu`), **Task 18** (`TestFibCPUAutoCalibrateIsolatedLeavesHomeProfileUntouched`) |
| **RF-BE-10** | **Piège Colab `EXT-02.4` (`exit 0` + erreur auth `stderr`), fuite `0 CU` et `stop-all` partiel (`exit 4`)** | Détection `No valid default credentials` sur `stderr` même à `exit 0` → `ERR_COLAB_AUTH` ; `403 ERR_COLAB_DISABLED` hors opt-in ; `stop-all` toujours permis et retourne `409 {stopped, remaining}` sur `exit 4` | **Task 10** (`TestColabRejected403WhenDisabled`), **Task 11** (`TestCockpitInvariants/ZeroCULocalPaths`), **Task 28** (`TestColabDetectsEXT024StderrOnExit0`, `TestColabStopAllReturns409WithRemainingOnExit4`, `TestColabBudgetSoftBlock30CUAndOverride`) |
| **RF-FE-01** | **Corruption `uint64 > 2^53 - 1`** (`N = 222790000000`, 8 premiers dans `[2^62, 2^63)`, `byte_count`, `peak_ram_bytes`) si parsé en `Number` JS | 100 % en `string` ASCII (ou `BigInt` pour formatage IEC/groupement), zéro `Number()`/`parseInt()` sur `uint64` | **Task 13** (`apiAndSse.test.ts::uint64_above_max_safe_integer_preserved_as_string`), **Task 14** (`validatorsAndFormat.test.ts::format_iec_and_uint64_handle_bigint_beyond_max_safe_integer`), **Task 16** (`fibcInspector.test.tsx`) |
| **RF-FE-02** | **Raccourcis clavier (`Space`, `g d..h`) capturés dans un contrôle interactif** (`<input>`, `<textarea>`, `<select>`, `<button>`, `[contenteditable]`) | Strictement ignorés quand le focus est dans un champ/bouton ; actifs uniquement hors saisie | **Task 14** (`ringBufferAndShortcuts.test.tsx::space_and_go_shortcuts_are_strictly_ignored_inside_form_controls`), **Task 17** (`smoke-mvp.spec.ts::studio_runs_local_1000_duel_with_sse_and_parity`) |
| **RF-FE-03** | **Fuite de connexions SSE** lors d'un changement de vue, de `jobId` ou d'un démontage pendant un backoff | `AbortController.abort()` + annulation immédiate des timers ; `0` requête `fetch` résiduelle | **Task 13** (`apiAndSse.test.ts::sse_close_aborts_fetch_and_stops_reconnect_timers`), **Task 15** (`shellAndModal.test.tsx::use_job_stream_closes_previous_sse_on_job_change_and_unmount`) |
| **RF-FE-04** | **Reconnexion SSE dégradée et rattrapage `job.snapshot`** (`Last-Event-ID` hors tampon `4 096` ou job terminal) | Bandeau ambre `reconnecting`/`degraded`, réinjection `Last-Event-ID`, remplacement atomique sur `job.snapshot` sans doublon, fermeture sur `job.completed` | **Task 13** (`apiAndSse.test.ts::sse_reconnects_with_last_event_id_and_handles_job_snapshot_without_duplication`), **Task 15** (`shellAndModal.test.tsx::use_job_stream_closes_previous_sse_on_job_change_and_unmount`) |
| **RF-FE-05** | **Accessibilité clavier et *focus trap* des modales critiques** (confirmation tarifaire Colab, override `30 CU`, purge disque) | `role="dialog"`, `aria-modal="true"`, cycle `Tab`/`Shift+Tab` piégé, `Esc` ferme et restaure le focus sur le déclencheur | **Task 15** (`shellAndModal.test.tsx::modal_dialog_enforces_keyboard_focus_trap_and_restores_focus`), **Task 31** (`colabView.test.tsx::colab_run_requires_focus_trapped_tariff_modal_setting_confirmed_cu_optin`), **Task 32** (`v2-colab-mock.spec.ts`) |
| **RF-FE-06** | **Statut porté uniquement par la couleur** (badges cibles, parité, `max_roe`, `high-contrast`) | Chaque état associe icône SVG inline (`aria-hidden="true"`) ET libellé textuel explicite ; `high-contrast` `>= 7:1` | **Task 12** (`tokensAndConfig.test.ts::high_contrast_palette_meets_wcag_aaa_7_to_1`), **Task 15** (`shellAndModal.test.tsx::status_badge_always_renders_icon_and_text_label`), **Task 24** (`fibGpuLocal.test.tsx::max_roe_gauge_renders_4_labeled_zones`) |
| **RF-FE-07** | **Zéro CDN, zéro jeton maître en URL et isolation `0 CU` au montage** | `0` requête hors `127.0.0.1`, `X-Cockpit-Token` en en-tête seul, téléchargements par ticket `30 s`, `0` appel `GET /api/v1/colab/*` quand `colab_enabled === false` | **Task 12** (`tokensAndConfig.test.ts::index_html_has_meta_cockpit_token_and_zero_cdn`), **Task 13** (`apiAndSse.test.ts::api_fetch_injects_meta_token_header_and_never_puts_token_in_url`), **Task 17** (`smoke-mvp.spec.ts::zero_external_network_and_no_token_in_url`), **Task 31** (`colabView.test.tsx::colab_optin_off_makes_zero_colab_get_calls_but_keeps_emergency_stop_all_accessible`) |
| **RF-FE-08** | **Pièges CLI absorbés côté UI (`K02`, `K05`, `K06`, `K09`, `K10`, `K15`) et plafonds UI (`10 000` logs / `500` chiffres)** | Rejet `-strassen-threshold=-1`, rejet `4GB`/`1.5G`, `cuda-cufft` interdit en `list`, `descripteurs` grisé sur Windows, `--nettoyer` exclusif, OOM `cuda-ntt` vs `cuda-cufft`, ring buffer `10 000`, `decimal_preview` tronqué `500` chiffres | **Task 14** (`validatorsAndFormat.test.ts`, `ringBufferAndShortcuts.test.tsx`), **Task 16** (`dashboardAndStudio.test.tsx`), **Task 23** (`fibCpuExpert.test.tsx`), **Task 24** (`fibGpuLocal.test.tsx`), **Task 25** (`fibPolyExpert.test.tsx`) |

---

## Contrats réutilisés de tests et écarts vérifiés

Les signatures suivantes ont été **vérifiées directement** dans `tests/runner/*.go` et `tests/fibc/*.go` :

- **`github.com/agbruneau/Fibonacci/tests/runner`** :
  - `type TargetID string` + 11 constantes (`FibCPUFast`, `FibCPUMatrix`, `FibCPUFFT`, `FibCPUAll`, `PolyGo`, `PolyRust`, `PolyTS`, `PolyPy`, `FibGPUFlint`, `FibGPUCudaNTT`, `FibGPUCudaCuFFT`) ; approches `ApproachFibCPU`, `ApproachFibPolyglotte`, `ApproachFibGPU`.
  - `type TargetInfo struct { ID TargetID; Approach string; Available bool; SkipReason string; MaxSingleN uint64; SupportsList, SupportsSci, SupportsRawFIBCStdout bool }`
  - `AllTargets() []TargetID`, `DefaultTargetInfo(id TargetID) (TargetInfo, bool)`, `ToWSLPath(winPath string) string`, `var ErrColabForbidden error`.
  - `type Environment struct { Root, FibCPUDir, FibPolyDir, FibGPUDir, FibCPUBin, PolyGoBin, PolyRustBin, PolyTSCli, PolyPyScript, NodeBin, PythonBin, FibGPUNativeBin, FibGPULocalBin string; UseWSLForFibGPU bool; Targets map[TargetID]TargetInfo }` + méthodes `Target(TargetID) (TargetInfo, bool)`, `AvailableTargets() []TargetInfo`, `TargetsForN(uint64) []TargetInfo`, `TargetsForList() []TargetInfo`, `CanVerifyWithFibGPU() bool`.
  - `type Tier string` (`TierStandard`, `TierHigh`, `TierExtreme`), `ParseTier(raw string) Tier`, `CurrentTier() Tier`, `TierAtLeast(min Tier) bool`.
  - `type ReportRow struct { Test, Target string; N, Bitlen uint64; SHA256Prefix, Sci string; DurationMS float64; Status string }` ; `NewReportRecorder() *ReportRecorder`, `(*ReportRecorder).Record(ReportRow)`, `Rows() []ReportRow`, `WriteJSON(io.Writer) error`, `WriteMarkdown(io.Writer) error`, `Flush() error`, `FlushTo(string) error`.
- **`github.com/agbruneau/Fibonacci/tests/fibc`** :
  - Constantes `Magic = "FIBC"`, `Version = uint32(1)`, `HeaderSize = 24` ; `var DefaultPrimes [8]uint64` (**tableau fixe `[8]uint64` — toujours passer `fibc.DefaultPrimes[:]`**).
  - `type FrameSummary struct { N, Bitlen, NumLimbs, Low64, TopLimb uint64; TopLimbs []uint64; SHA256 [32]byte; ByteCount uint64; Residues []uint64 }` ; `type StreamListSummary struct { Frames []FrameSummary; TotalBytes uint64; SHA256 [32]byte }`.
  - `ValidateFrame(r io.Reader, primes []uint64) (FrameSummary, error)`, `ValidateStreamList(r io.Reader, primes []uint64) (StreamListSummary, error)`, `ReadBigInt(r io.Reader) (uint64, *big.Int, FrameSummary, error)`, `EncodeFrame(w io.Writer, n uint64, val *big.Int) error`, `FastDoublingModPairUint64(n, mod uint64) (fn, fn1 uint64)`, `FastDoublingModUint64(n, mod uint64) uint64`, `VerifyResidues(n uint64, primes, residues []uint64) error`, `ExpectedBitlenBounds(n uint64) (minBits, maxBits uint64)`.

**Six écarts / pièges réels pris en compte dans ce plan** :
1. `fibc.ValidateStreamList` est **non borné** (ni plafond `100 001` trames, ni callback `250 ms`) → `cockpit/internal/fibcapi` cadre chaque trame par en-tête `24` o + `io.LimitReader(r, int64(byteCount))` + `fibc.ValidateFrame`, calcule le SHA-256 de flux via `io.TeeReader` et coupe strictement à la trame `100 002`.
2. `fibc.DefaultPrimes` est un tableau `[8]uint64`, pas un slice → convertir en `fibc.DefaultPrimes[:]`.
3. `runner.ParseTier` replie toute valeur inconnue sur `TierStandard` → `preflight.ValidateTier` valide explicitement `{"standard", "high", "extreme"}` avant appel (`422 ERR_USAGE`).
4. `isStaleAgainstSources`, `limitedBuffer`, `fibCPUAlgo`, `fibGPUEngine` sont non exportés dans `tests/runner` ; `fibcpu:gmp` et `fibgpu:colab:*` y sont absents ; `runner.Discover` ne distingue pas `ready`/`stale`/`missing`/`unavailable` et invoque `wsl -e bash -lc` → `cockpit/internal/{config,discovery,proc}` implémentent leurs propres types, sonde `0 CU`, contrôle mtime (étendu aux ELF `FibGPU`) et `LimitedBuffer`.
5. `runner.ReportRow` sérialise `N` et `Bitlen` en nombres JSON → réservé aux rapports `tests/` (`GET /api/v1/jobs/{id}/report` et export Markdown), jamais utilisé comme DTO REST cockpit (`uint64` en chaînes ASCII partout, `Q24`).
6. Les 39 lignes de `DashboardPRD.md` §7.1 correspondent à **41 couples méthode+route** `/api/v1/*` (39 REST + 2 SSE, en comptant séparément `GET`/`PUT` sur `/config` et `/colab/config`) plus `GET /` (SPA + injection `__COCKPIT_TOKEN__`).

---

## Carte complète des fichiers

### Backend (`cockpit/`) et lanceurs (`scripts/`)

| Chemin | Phase | Responsabilité unique |
|---|---|---|
| `cockpit/go.mod`, `cockpit/Makefile`, `cockpit/.gitignore` | P1 (P3 SQLite) | Module `github.com/agbruneau/Fibonacci/cockpit` (`go 1.26`, `replace ../tests`, `klauspost/compress`, puis `modernc.org/sqlite`), cibles `dev/build/test/test-win/check/clean` (`BUILD_FLAGS`, jamais `GOFLAGS`) |
| `cockpit/web/embed.go`, `cockpit/web/embed_stub.go` | P1 | `package web`, `var DistFS fs.FS` identique sous les deux tags (`//go:build embed_ui` utilise `//go:embed all:dist` + `fs.Sub(embeddedDist, "dist")` ; `!embed_ui` sert un `fstest.MapFS` à la racine contenant `"index.html"` avec `<meta name="cockpit-token" content="__COCKPIT_TOKEN__">` pour `go test -race ./...` sans Node) |
| `cockpit/internal/config/{config,types,config_test}.go` | P1 | `Config`, `ColabConfig`, `ServerOptions`, `TargetID` étendus (`fibcpu:gmp`, `fibgpu:colab:*`), 22 `ErrorCode` (§7.4), `ErrorEnvelope`, DTOs JSON `uint64`-chaînes, `Load`/`Save` atomique `.cockpit-data/config.json` |
| `cockpit/internal/proc/{proc,proc_windows,proc_unix,redact,proc_test}.go` | P1 | `LimitedBuffer` (`32 Kio`), `LineCapWriter` (`4 096` lignes / `2 Mio`), `RedactSecrets`, `RunStreamed` (2 goroutines + drain précoce), Windows Job Object + `CREATE_NEW_PROCESS_GROUP`/`CTRL_BREAK_EVENT`, WSL2 `setsid`/PGID (`wsl -e kill -INT/-KILL`), POSIX `Setpgid`, grâce `5 s`/`30 s` |
| `cockpit/internal/fibcapi/{sci,zstd,stream,files,*_test}.go` | P1 | `FormatSciFromWindow` (`P ∈ [1, 34]`, *half-to-even*, 0 `float64`), décompresseur `.fibc.zst` pur Go anti-bombe (`2 Gio`/`60 s`/en-tête `24` o), `InspectStream` (`64 Kio`, `<= 100 001` trames, pagination `200`, progress `250 ms`), `DecodeDecimalBounded` (`<= 65 536` bits), `FileStore` (`os.Root` + rejet symlinks `Lstat` + `tmp/`) |
| `cockpit/internal/store/{store,uuidv7,jsonl,jsonl_test}.go` | P1 | Interface `Store`, `NewUUIDv7`, `JSONLStore` (`runs.jsonl`, `campaigns.jsonl`, `logs/{job_id}.jsonl`), tolérance dernière ligne tronquée, exclusion `decimal_preview`, rotation `50 Mio`/`25 000`, réconciliation `ERR_SERVER_RESTARTED`, `Records` (`1M..10B`), `StorageUsage`/`Purge` |
| `cockpit/internal/discovery/{discovery,mtime,build,*_test}.go` | P1 | Sonde `0 CU` (`FIB_AUTO_BUILD=0`), 4 états (`ready`/`stale`/`missing`/`unavailable`), `mtime` sources + ELF `FibGPU`, sonde `fibcpu:gmp` (`--help` `stderr`), toolchains (dont `python` exact `K09`), builds SSE sous `buildMu` |
| `cockpit/internal/preflight/{grammar,rules_d2,estimator,preflight,preflight_test}.go` | P1 (P3 budget) | Validation statique (`422`/`403`) et pré-vol dynamique : grammaires `SEC-VAL-01`, règles `D2`, `K02`/`K05`/`K06`/`K08`/`K11`/`K13`/`K14`, double barrière `SEC-CU-01`, politique `TARGET_STALE` vs `missing`, estimations `.fibc`/RAM/VRAM |
| `cockpit/internal/scheduler/{locks,job,scheduler,scheduler_test}.go` | P1 | 5 verrous canoniques (`buildMu → gpuColabMu → heavyRamMu → gpuLocalMu → cpuPool`), `TryLock` `buildMu` (`409`), machine 11 états, priorité `canceled > verify_failed > timed_out > failed > succeeded`, parité (`sha256`/`sci`), shutdown gracieux (`503`, `7 s`/`35 s`) |
| `cockpit/internal/telemetry/{telemetry,telemetry_windows,telemetry_linux,telemetry_darwin,gpu,telemetry_test}.go` | P1 | Télémétrie sans CGO, `0` polling sans abonné, `2 s`/`500 ms`, `WSL MemAvailable` max `5 s` sur `cpu-flint`, `nvidia-smi` `500 ms` sur CUDA local, ralenti/suspendu sous `heavyRamMu` |
| `cockpit/internal/adapters/{exitnorm,exitnorm_test}.go` | P1 | Normalisation §3.5 + parseurs `stderr` (OOM `max_supported_n=` `cuda-ntt` vs `requested_bytes`/`free_bytes` `cuda-cufft` `K15`, `ERR_SLOW_FP64`, `EXT-02.4`, `exit 3` `differentiel.ts`) |
| `cockpit/internal/adapters/fibcpu/{adapter,indicators,adapter_test}.go` | P1 | Pilotage `fibcalc` (`-machine --log-level debug`, `duration_seconds * 1000` `slog`), indicateurs `O(1)` |
| `cockpit/internal/adapters/fibgpu/{adapter,verify,adapter_test}.go` | P1 | Routage OS Win↔WSL2 (`K01`/`Q05`), phases `stderr`, JSON v2 (`cu_delta == 0`), `max_roe`, `verify` `.zst` fallback `fibcapi` |
| `cockpit/internal/adapters/fibpoly/{adapter,adapter_test}.go` | P1 | `poly:{go,rust,ts,py}` (`cwd = FibPolyglotte`, `python -I -S`), `--time` (`compute_ms_includes_io`), streaming `O(1)` RAM |
| `cockpit/internal/api/{server,security,sse,tickets,handlers_env,handlers_runs,handlers_fibc,handlers_storage}.go` + `*_test.go` | P1 | `net/http` (`127.0.0.1:<port>`), middleware `SEC-NET-02`, injection `__COCKPIT_TOKEN__`, tickets `30 s`, SSE Hub (`4 096`/`10 min`, heartbeat `15 s`, `Last-Event-ID`/`job.snapshot`), 21 routes MVP + garde `403` Colab + `GET /` |
| `cockpit/internal/invariants_test.go` | P1 | Invariants statiques : zéro shell injection, PS 5.1 ASCII 7 bits, zéro appel `colab` hors `internal/colab`, zéro import `internal/` voisin, zéro suppression directe `.build/revisions` |
| `cockpit/cmd/cockpit/{main,main_test}.go`, `scripts/cockpit.{ps1,sh}` | P1 (P3 `--store`) | CLI (sans `--addr`/`--allow-remote`), réconciliation crash + purge `tmp/`, shutdown gracieux `SIGINT`/`SIGTERM`, lanceurs Win PS 5.1+ ASCII et Bash `ensure_go_toolchain >= 1.26` |
| `cockpit/internal/adapters/fibcpu/{calibration,calibration_test}.go`, `cockpit/internal/api/handlers_fibcpu{,_test}.go` | P2 | Lecture seule `~/.fibcalc_calibration.json`, `--calibrate`/`--auto-calibrate` sûr (`-n 0 -algo fast -q`, `--profile-max-age 1ns` ou profil isolé `cal_<job_id>.json`), `pprof` + 3 routes `/api/v1/fibcpu/*` |
| `cockpit/internal/adapters/fibgpu/{bench,bench_test}.go`, `cockpit/internal/scheduler/{benchmark,benchmark_test}.go`, `cockpit/internal/api/handlers_benchmarks{,_test}.go` | P2 | `fibgpu bench --target local`, campagnes multi-paliers (`warmup`, `runs`, `min`/`median`/`p95`/`max`, `bench.iteration`, `campaigns.jsonl`), routes `POST /api/v1/benchmarks` et `GET /api/v1/jobs/{id}/report` |
| `cockpit/internal/discovery/{git,git_test}.go`, `cockpit/internal/adapters/fibpoly/{parsers,bench,parsers_test}.go` + `testdata/*.txt`, `cockpit/internal/api/handlers_fibpoly{,_test}.go` | P2 | `ListGitRefs` / `VerifyGitCommit`, parseurs CLI + fixtures réelles (`differentiel`, `echelle`, `bench --contre`), nettoyage exclusif `bench.ts --nettoyer` (`K10`), 5 routes `git/refs` & `fibpoly/*` |
| `cockpit/internal/adapters/suites/{adapter,adapter_test}.go`, `cockpit/internal/adapters/identities/{adapter,adapter_test}.go`, `cockpit/internal/api/handlers_conformance{,_test}.go` | P2 | `go test -v -json -count=1` dans `tests/` (`0 CU`, `suite.test`), identités croisées (exact `<= 65 536` bits, modulaire au-delà, `FibGPU > 10M` via `tmp/`), labo `sci`, 2 routes `suites/run` & `identities/check` |
| `cockpit/internal/store/{export,export_test}.go`, `cockpit/internal/api/handlers_history{,_test}.go` | P2 | Exports historique JSON/CSV/Markdown (`runner.ReportRecorder`), 2 routes `GET /api/v1/history` & `GET /api/v1/history/export` |
| `cockpit/internal/colab/{adapter,budget,session,adapter_test}.go`, `cockpit/internal/api/handlers_colab{,_test}.go` | P3 | Adaptateur Colab isolé hors `tests/runner`, `doctor`/`status`/`usage`/`stop-all --yes`, `run`/`bench --target colab`, budget `25`/`30 CU` + `cu_balance < 5 CU`, alerte proxy `50 min`, polling `>= 60 s`, 6 routes `/api/v1/colab/*` |
| `cockpit/internal/store/{sqlite,migrate,sqlite_test}.go` | P3 | `SQLiteStore` (`modernc.org/sqlite`, zéro CGO) + migration idempotente depuis `runs.jsonl` (`--store jsonl\|sqlite`) |
| `cockpit/internal/adapters/fibpoly/{tsbridge,tsbridge_test}.go`, `cockpit/tools/fibpoly_bridge.ts` | P3 | Pont TypeScript lecture seule optionnel (Node `>= 24.2`) important les fonctions exportées de `bench.ts` et `echelle.ts` uniquement (`differentiel.ts` reste CLI, `Q03`) |

### Frontend (`cockpit/web/`)

| Chemin (`cockpit/web/...`) | Phase | Responsabilité unique |
|---|---|---|
| `package.json`, `tsconfig.json`, `vite.config.ts`, `index.html` | P1 | React `19`, Vite, TS strict, Vitest (`jsdom`), Playwright ; proxy `/api` lisant `../.cockpit-data/.dev-token` ; `<meta name="cockpit-token" content="__COCKPIT_TOKEN__">`, zéro CDN |
| `src/styles/{tokens,layout}.css` | P1 | Tokens exacts *Black Dark* de `architecture/presentation/styles.css` + `[data-theme="high-contrast"]` WCAG AAA (`>= 7:1`) + `prefers-reduced-motion` + `.mono-num` (`tabular-nums`) + shell 3 zones |
| `src/types/{api,sse}.ts` | P1 | Contrats TS 100 % alignés §7.1–7.4 (`TargetID`, 22 `ErrorCode`, 14 événements SSE, 100 % des `uint64` en `string` ASCII, `low64`/`top_limbs` hex `"0x..."`) |
| `src/api/{client,sse}.ts` | P1 | Lecture `<meta name="cockpit-token">`, `apiFetch<T>` (`X-Cockpit-Token`, jamais en URL), `downloadWithTicket()` (`30 s`), 39 routes REST + 2 flux SSE (41 couples méthode+route §7.1), client SSE `fetch()` + `ReadableStream` + `Last-Event-ID`/`job.snapshot` + `AbortController` |
| `src/lib/{format,validators,ringBuffer}.ts` | P1 | Formatage IEC `BigInt` (`o`/`Kio`/`Mio`/`Gio`/`Tio`), groupement `uint64`, troncature `500` chiffres ; validateurs synchrones `D2`/`K02`/`K05`/`K06`/`K08`/`K11`/`SEC-VAL-01` ; `LogRingBuffer(10_000)` avec pause |
| `src/hooks/{useKeyboardShortcuts,useCockpitState.tsx,useTelemetryStream,useJobStream}.ts` | P1 | Raccourcis (`Ctrl+Enter`, `Space` ignoré en saisie, `g d/s/e/b/i/h`, `g 1..6`, `Esc`), état global & thème, flux SSE télémétrie et job avec nettoyage anti-fuite |
| `src/components/{AppShell,StatusBadge,ErrorActionBanner,ModalDialog,JobsDrawer,LogViewer}.tsx`, `src/components/charts/GpuSparkline.tsx` | P1 | Layout 3 zones (`48px` / `220px`→`64px` / 60-40), badge icône+texte obligatoire, bannière d'erreurs actionnable, modale *focus trap*, tiroir jobs, vue logs bornée, sparkline GPU SVG |
| `src/views/{DashboardView,StudioView,StudioResultsPanel,FibcInspectorView}.tsx`, `src/{App,main}.tsx` | P1 | Vues MVP : Vue 1 Dashboard `0 CU`, Vue 2 Studio Duel & Parité, Vue 5-MVP Inspecteur `.fibc`/`.fibc.zst` & purge `exports/` |
| `playwright.config.ts`, `e2e/smoke-mvp.spec.ts` | P1 | Suite E2E smoke Playwright MVP (`0 CU` contre `cockpit --port 0 --no-open`) |
| `src/views/{ExpertsView,FibCpuExpertView,FibGpuLocalView,FibPolyExpertView}.tsx`, `src/components/charts/MaxRoeGauge.tsx` | P2 | Vues 3A (`FibCPU`), 3B-Local (`FibGPU` `0 CU` + jauge `max_roe` + OOM `K15`), 3C (`FibPolyglotte` matrice/`differentiel`/`echelle`/`bench --contre`/`--nettoyer`) |
| `src/components/charts/{LogLogChart,BoxBarChart}.tsx`, `src/views/{BenchmarksView,ConformanceView,HistoryView}.tsx`, `e2e/v1-workflows.spec.ts` | P2 | Vue 4 Benchmarks SVG hors ligne, Vue 5-Complète (`tests/` + identités + labo `sci`), Vue 6 Historique/Exports/Stockage + E2E Playwright V1 (`0 CU`) |
| `src/components/ColabTopbarBanner.tsx`, `src/views/FibGpuColabView.tsx`, `e2e/v2-colab-mock.spec.ts` | P3 | Vue 3B-Colab opt-in, bandeau persistant `stop-all`, comparaison Local vs Colab (Vue 4) + E2E Playwright V2 simulé |
| `src/__tests__/*.test.ts(x)` | P1–P3 | 10 suites Vitest atomiques couvrant chaque module et chaque item `RF-FE-01..08` |

---

## Graphe de dépendances et parallélisme

```mermaid
flowchart TD
    subgraph P1["Phase 1 - MVP Local (0 CU)"]
        T1["Task 1: Module cockpit, web.DistFS, config, DTOs"]
        T2["Task 2: internal/proc (pipes, Job Object, PGID)"]
        T3["Task 3: internal/fibcapi (zstd, sci, os.Root)"]
        T4["Task 4: internal/store (JSONL, UUIDv7, quotas)"]
        T5["Task 5: internal/discovery (0 CU, mtime, builds)"]
        T6["Task 6: internal/preflight (D2, grammaires, RAM/VRAM)"]
        T7["Task 7: internal/scheduler (5 verrous, 11 etats)"]
        T8["Task 8: internal/telemetry (hote sans CGO, GPU)"]
        T9["Task 9: internal/adapters (exitnorm, cpu/gpu/poly)"]
        T10["Task 10: internal/api (REST MVP, SEC-NET, SSE Hub)"]
        T11["Task 11: cmd/cockpit, scripts/cockpit, invariants"]
        T12["Task 12: Vite/React/TS, proxy, Black Dark tokens"]
        T13["Task 13: Types TS, client REST, SSE ReadableStream"]
        T14["Task 14: Validateurs D2, BigInt IEC, RingBuffer, raccourcis"]
        T15["Task 15: AppShell, hooks SSE, Modal focus trap, Drawer"]
        T16["Task 16: Vues MVP (Dashboard, Studio, FIBC Inspector)"]
        T17["Task 17: E2E Playwright MVP (0 CU)"]
    end

    subgraph P2["Phase 2 - V1 Expertise locale, Benchmarks et Conformite (0 CU)"]
        T18["Task 18: Backend FibCPU (calibration, pprof)"]
        T19["Task 19: Backend FibGPU local et Benchmarks"]
        T20["Task 20: Backend FibPolyglotte et git/refs"]
        T21["Task 21: Backend Suites tests/, Identites, Labo sci"]
        T22["Task 22: Backend Historique et Exports"]
        T23["Task 23: Vue 3A FibCPU + ExpertsView"]
        T24["Task 24: Vue 3B-Local FibGPU + MaxRoeGauge"]
        T25["Task 25: Vue 3C FibPolyglotte"]
        T26["Task 26: Vue 4 Benchmarks SVG et Vue 5 Complete"]
        T27["Task 27: Vue 6 Historique + E2E Playwright V1"]
    end

    subgraph P3["Phase 3 - V2 Google Colab Opt-in et Analytique"]
        T28["Task 28: Backend Colab isole, budget CU, stop-all"]
        T29["Task 29: Store SQLite pur Go (modernc.org/sqlite)"]
        T30["Task 30: Pont TS lecture seule bench/echelle"]
        T31["Task 31: Vue 3B-Colab et ColabTopbarBanner"]
        T32["Task 32: Analytique Local vs Colab + E2E V2"]
    end

    T1 --> T2
    T1 --> T3
    T1 --> T4
    T1 --> T12
    T2 --> T5
    T2 --> T8
    T5 --> T6
    T4 --> T7
    T6 --> T7
    T7 --> T8
    T2 --> T9
    T3 --> T9
    T5 --> T9
    T7 --> T10
    T8 --> T10
    T9 --> T10
    T10 --> T11

    T12 --> T13
    T13 --> T14
    T14 --> T15
    T15 --> T16
    T11 --> T17
    T16 --> T17

    T11 --> T18
    T11 --> T19
    T11 --> T20
    T11 --> T21
    T11 --> T22

    T16 --> T23
    T18 --> T23
    T19 --> T24
    T23 --> T24
    T20 --> T25
    T23 --> T25
    T19 --> T26
    T21 --> T26
    T16 --> T26
    T22 --> T27
    T26 --> T27
    T24 --> T27
    T25 --> T27

    T19 --> T28
    T22 --> T29
    T20 --> T30
    T28 --> T31
    T24 --> T31
    T31 --> T32
    T26 --> T32
```

**Pistes parallélisables recommandées** :
- **Phase 1** : dès `Task 1` mergée, lancer en parallèle **Piste A** (`Task 2 → 5 → 6`), **Piste B** (`Task 3`), **Piste C** (`Task 4`), et **Piste D Frontend** (`Task 12 → 13 → 14 → 15 → 16`). Convergence backend sur `Task 7 → 8/9 → 10 → 11`, puis convergence complète sur `Task 17`.
- **Phase 2** : dès `Task 11` mergée, `Task 18`, `Task 19`, `Task 20`, `Task 21` et `Task 22` sont parallélisables (chacune possède ses fichiers dédiés et n'ajoute qu'un appel d'enregistrement dans `api/server.go`). Côté frontend, `Task 23` puis en parallèle `Task 24`, `Task 25`, `Task 26`, convergence sur `Task 27`.
- **Phase 3** : `Task 28`, `Task 29` et `Task 30` sont totalement indépendantes ; `Task 31 → 32` enchaînent après `Task 28`.

---

## Phase 1 — MVP Local (0 CU)

> **Convention d'exécution Go (Win PS 5.1+ / Linux)** : utiliser `go -C cockpit test -race -shuffle=on -count=1 <pkgs>` sur Linux/WSL2 ou Windows avec CGO (`gcc`/`clang`). Sous Windows sans compilateur C, exécuter sans `-race` puis valider `-race` dans WSL2 (`wsl -e go -C <wsl_root>/cockpit test -race -shuffle=on -count=1 <pkgs>`). Toutes les commandes ci-dessous sont une par ligne (zéro `&&`/`||`).

### Task 1: Socle du module `cockpit/`, `web.DistFS`, configuration et DTOs JSON

**Files:**
- Create: `cockpit/go.mod`
- Create: `cockpit/Makefile`
- Create: `cockpit/.gitignore`
- Create: `cockpit/web/embed.go`
- Create: `cockpit/web/embed_stub.go`
- Create: `cockpit/internal/config/config.go`
- Create: `cockpit/internal/config/types.go`
- Test: `cockpit/internal/config/config_test.go`

**Interfaces:**
- Consumes: `tests/runner.TargetID` (via `require github.com/agbruneau/Fibonacci/tests v0.0.0` + `replace github.com/agbruneau/Fibonacci/tests => ../tests`)
- Produces:
  - `cockpit/web`: `var DistFS fs.FS` identique sous les deux tags (`//go:build embed_ui` : `//go:embed all:dist` sur `var embeddedDist embed.FS` non exporté + `fs.Sub(embeddedDist, "dist")` ; `//go:build !embed_ui` : `fstest.MapFS` servant `"index.html"` à la racine avec `<meta name="cockpit-token" content="__COCKPIT_TOKEN__">`)
  - `cockpit/internal/config`: `const TargetFibCPUGMP`, `TargetColabFlint`, `TargetColabCudaNTT`, `TargetColabCudaCuFFT` (`runner.TargetID`), `type ErrorCode string` (les 22 codes exacts §7.4), `type ErrorEnvelope struct`, `type Config struct`, `type ColabConfig struct`, `type ServerOptions struct`, `type RunRequest struct`, `type FibGPUOptions struct`, `type TargetExecutionResult struct`, `type ParityResult struct`, `type JobRecord struct`, `type FibcInspectResponse struct`, `type BenchmarkCampaignResult struct`, `func DefaultConfig() Config`, `func Load(path string) (Config, error)`, `func Save(path string, cfg Config) error`, `func Validate(cfg Config) error`, `func IsColabTarget(id runner.TargetID) bool`

**Couverture PRD:** `P1`, `P2`, `ADR-C01`, `Q02`, `Q19`, `Q24`, §4.1, §7.2, §7.4, `AC-01`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/config/config_test.go`**

```go
func TestDefaultConfigZeroCUAndQuotas(t *testing.T) {
    // Vérifie colab_enabled == false, warn_cu == 25, soft_block_cu == 30,
    // disk_quota_bytes == 5<<30, cpu_pool == 2, theme == "dark",
    // default port == 8765, max_upload_bytes == 1<<30.
}
func TestSaveAndLoadAtomicRoundTrip(t *testing.T) {
    // Save() écrit dans un fichier temporaire + os.Rename dans t.TempDir() ;
    // Load() restitue exactement la struct, et renvoie DefaultConfig() si absent.
}
func TestValidateConfigRejectsInvalidBounds(t *testing.T) {
    // Rejette theme != dark|high-contrast, cpu_pool < 1 ou > 16,
    // warn_cu < 0, soft_block_cu < warn_cu, disk_quota_bytes < 64<<20.
}
func TestDTOUint64SerializedAsStrings(t *testing.T) {
    // Sérialise JobRecord + FibcInspectResponse avec n="222790000000",
    // prime="4611686018427387847" (> 2^53-1), low64="0x1234", max_supported_n="55000000000"
    // et affirme que le JSON contient uniquement des chaînes (zéro nombre brut pour uint64).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/config
```
Expected: FAIL (`cockpit/go.mod` ou paquets absents).

- [ ] **Step 3: Implement module scaffold, `embed*.go`, `config.go` and `types.go`**

  - Créer `cockpit/go.mod` (`module github.com/agbruneau/Fibonacci/cockpit`, `go 1.26`, `require github.com/agbruneau/Fibonacci/tests v0.0.0`, `replace github.com/agbruneau/Fibonacci/tests => ../tests`, `require github.com/klauspost/compress v1.18.0`).
  - Créer `cockpit/Makefile` utilisant `BUILD_FLAGS` (jamais `GOFLAGS`) avec cibles `dev`, `build` (`-tags embed_ui -trimpath`), `test`, `test-win`, `check`, `clean` et auto-détection `-race` sous Windows.
  - Créer `cockpit/.gitignore` ignorant `.cockpit-data/`, `web/node_modules/`, `web/dist/`, `build/`.
  - Créer `cockpit/web/embed.go` (`fs.Sub(embeddedDist, "dist")`) et `cockpit/web/embed_stub.go` exposant le même `var DistFS fs.FS` servant `"index.html"` à la racine.
  - Implémenter `DefaultConfig`, `Load`, `Save` (écriture atomique via temp + `os.Rename`), `Validate`, `IsColabTarget`, les 22 constantes `ErrorCode` (§7.4) et les DTOs §7.2 (tous les champs `uint64` encodés en `string` décimal ASCII, `low64`/`top_limbs` en hex `"0x..."`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/config ./web/...
go -C cockpit build ./...
```
Expected: PASS (zéro dépendance à `web/dist` grâce à `embed_stub.go`).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/go.mod cockpit/go.sum cockpit/Makefile cockpit/.gitignore cockpit/web/embed.go cockpit/web/embed_stub.go cockpit/internal/config/
git commit -m "feat(cockpit): scaffold autonomous module, web.DistFS build tags, config and string-uint64 DTOs"
```

---

### Task 2: Sous-processus sûrs, tampons bornés, expurgation secrets et arrêt d'arbre (`internal/proc`)

**Files:**
- Create: `cockpit/internal/proc/proc.go`
- Create: `cockpit/internal/proc/proc_windows.go`
- Create: `cockpit/internal/proc/proc_unix.go`
- Create: `cockpit/internal/proc/redact.go`
- Test: `cockpit/internal/proc/proc_test.go`

**Interfaces:**
- Consumes: `context`, `io`, `os/exec`, `time` (stdlib)
- Produces:
  - `type LimitedBuffer struct` + `func NewLimitedBuffer(maxBytes int) *LimitedBuffer` (`32 Kio` par défaut)
  - `type LineCapWriter struct` + `func NewLineCapWriter(maxLines int, maxBytes int, onLine func(line string)) *LineCapWriter` (`4 096` lignes / `2 Mio`)
  - `func RedactSecrets(s string) string`
  - `type CommandSpec struct { Bin string; Args []string; Dir string; Env []string; IsWSL bool; GracePeriod time.Duration }`
  - `type ExecResult struct { ExitCode int; StderrTail string; Duration time.Duration; Canceled bool; TimedOut bool; TruncatedLines int }`
  - `func RunStreamed(ctx context.Context, spec CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (ExecResult, error)`

**Couverture PRD:** `NFR-MEM-02`, `NFR-REL-01`, `SEC-EXEC-01`, `SEC-LOG-01`, `K04`, `Q06`, `AC-06`, `AC-09`, `RF-BE-01`, `RF-BE-02`, `RF-BE-06`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/proc/proc_test.go`**

```go
func TestLimitedBufferCapsAt32KiB(t *testing.T) {
    // Écrit 64 Kio → len(Bytes()) == 32768 et Truncated() == true.
}
func TestLineCapWriterCapsAt4096LinesAnd2MiB(t *testing.T) {
    // Écrit 5 000 lignes (et un cas 3 Mio sur 100 lignes) → callback plafonné
    // à 4 096 lignes et <= 2<<20 octets, compteur dropped exact.
}
func TestRedactSecretsMasksTokensAndKeys(t *testing.T) {
    // Masque X-Cockpit-Token, Authorization: Bearer ..., jetons ya29.*,
    // et blocs -----BEGIN ... PRIVATE KEY----- en "[REDACTED]".
}
func TestRunStreamedConcurrentPipesNoDeadlock(t *testing.T) {
    // Sous-processus helper Go (TestHelperProcess) écrivant simultanément 256 Kio
    // sur stdout et 256 Kio sur stderr → termine < 2 s sans interblocage (RF-BE-01).
}
func TestRunStreamedDrainsStdoutOnEarlyParseError(t *testing.T) {
    // stdoutHandler retourne une erreur après 64 octets pendant que le helper écrit 256 Kio ;
    // RunStreamed draine io.Copy(io.Discard, stdout) avant cmd.Wait() (RF-BE-01).
}
func TestCancelTerminatesProcessTreeWindowsAndPOSIX(t *testing.T) {
    // Helper qui spawne un sous-enfant ignorant SIGINT ; cancel() tue tout l'arbre
    // sous <= 6 s (grâce courte de test 200 ms) et vérifie 0 PID enfant survivant (RF-BE-02).
}
func TestCancelWSLSendsPGIDKillBeforeJobTerminate(t *testing.T) {
    // Injecte un runner WSL simulé et vérifie l'encadrement setsid sans bash -lc,
    // puis la séquence exacte wsl -e kill -INT -<pgid> -> grâce -> wsl -e kill -KILL -<pgid> (RF-BE-02).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/proc
```
Expected: FAIL (paquet `internal/proc` inexistant).

- [ ] **Step 3: Implement `proc.go`, `proc_windows.go`, `proc_unix.go` and `redact.go`**

  - `RunStreamed` lit `stdout` et `stderr` dans deux goroutines distinctes (`sync.WaitGroup`), draine `io.Copy(io.Discard, stdout)` si `stdoutHandler` échoue avant EOF, puis appelle `cmd.Wait()`.
  - `proc_windows.go` : `CREATE_NEW_PROCESS_GROUP` + Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) via `syscall`/`golang.org/x/sys/windows` (ou syscalls `kernel32.dll` purs sans CGO) ; sur `Cancel`, `GenerateConsoleCtrlEvent(CTRL_BREAK_EVENT, pid)` puis `TerminateJobObject` après `GracePeriod` (`5 s` local / `30 s` Colab).
  - Mode `IsWSL: true` sous Windows : enveloppe la commande Linux dans un groupe `setsid` exposant son PGID avant le flux utile (sans `bash -lc` ni concaténation utilisateur), et envoie `wsl -e kill -INT -<pgid>` puis `wsl -e kill -KILL -<pgid>` avant fermeture du Job Object.
  - `proc_unix.go` : `SysProcAttr{Setpgid: true}` → `syscall.Kill(-pgid, syscall.SIGINT)` puis `SIGKILL` après `GracePeriod`.
  - `redact.go` : remplace par `[REDACTED]` les valeurs `X-Cockpit-Token`, `Bearer`, `ya29.` et blocs `PRIVATE KEY`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/proc
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/proc/
git commit -m "feat(cockpit): add safe streamed subprocess runner, bounded buffers, secret redaction, and JobObject/PGID kill"
```

---

### Task 3: Streaming `.fibc`/`.fibc.zst`, `sci` `O(1)` et confinement `os.Root` (`internal/fibcapi`)

**Files:**
- Create: `cockpit/internal/fibcapi/sci.go`
- Create: `cockpit/internal/fibcapi/zstd.go`
- Create: `cockpit/internal/fibcapi/stream.go`
- Create: `cockpit/internal/fibcapi/files.go`
- Test: `cockpit/internal/fibcapi/sci_test.go`
- Test: `cockpit/internal/fibcapi/stream_test.go`
- Test: `cockpit/internal/fibcapi/files_test.go`

**Interfaces:**
- Consumes: `tests/fibc.{HeaderSize,Magic,Version,DefaultPrimes,FrameSummary,ValidateFrame,ReadBigInt,EncodeFrame,FastDoublingModPairUint64,VerifyResidues,ExpectedBitlenBounds}`, `github.com/klauspost/compress/zstd`, `cockpit/internal/config.{ErrorCode,FibcInspectResponse}`
- Produces:
  - `func FormatSciFromWindow(bitlen uint64, topLimbs []uint64, precision int) (string, error)` (`precision ∈ [1, 34]`, zéro `float64`)
  - `type ProgressInfo struct { BytesStreamed uint64; FramesValidated int }`
  - `type InspectOptions struct { Precision int; Page int; PageSize int; FilterN string; MaxDecompressedBytes int64; MaxFrames int; Timeout time.Duration; OnProgress func(ProgressInfo) }`
  - `func InspectStream(ctx context.Context, r io.Reader, opts InspectOptions) (config.FibcInspectResponse, error)` (défauts : `2 Gio`, `100 001` trames, `60 s`, page `<= 200`, progress `250 ms`)
  - `func DecompressZstdToFile(ctx context.Context, src io.Reader, dstPath string, maxBytes int64) (written int64, err error)`
  - `func DecodeDecimalBounded(r io.Reader) (string, error)` (plafond strict `bitlen <= 65 536`, `F(0) = "0"`)
  - `type FileStore struct` + `func NewFileStore(dataDir, repoRoot string) (*FileStore, error)` avec `ListInspectable()`, `OpenExport(fileID)`, `OpenProfile(fileID)`, `OpenReport(fileID)`, `WriteReport(fileID string, data []byte) error`, `OpenInspectable(scope, fileID)`, `CreateTemp(ext)`, `PurgeTmp()`

**Couverture PRD:** `P3`, `FR-CONF-04`, `FR-PLAY-06`, `NFR-MEM-01`, `SEC-FS-01`, `Q08`, `Q13`, `Q14`, `Q15`, `AC-05`, `AC-10`, `RF-BE-04`, `RF-BE-06`.

- [ ] **Step 1: Write the failing tests in `sci_test.go`, `stream_test.go`, `files_test.go`**

```go
// sci_test.go
func TestFormatSciFromWindowParityAllPrecisions(t *testing.T) {
    // Teste P ∈ [1, 34] sur F(0)="0.000000e+0", F(1), F(94), F(1M)="1.953282e+208987",
    // F(10B) (fenêtre topLimbs 8 limbs -> "1.413521e+2089876402" pour P=7),
    // cas half-to-even (ex. mantisse .5 vers pair) et report 9.999... -> 1.000...e+(exp+1) ;
    // rejette P=0 et P=35.
}
// stream_test.go
func TestInspectStreamSingleAndMultiFrame(t *testing.T) {
    // Valide ../../../FibGPU/contracts/fib_94.fibc (n="94", bitlen="65", 8/8 résidus, Binet OK)
    // et ../../../FibPolyglotte/contracts/oracle.fibc (2 001 trames, page=1 page_size=200 -> 200 trames,
    // total_frames=2001, stream_sha256 exact, callback progress déclenché).
}
func TestInspectStreamRejectsZstdBombOver2GiB(t *testing.T) {
    // Compresse zstd un flux > maxDecompressedBytes (testé avec borne 1 Mio + assertion constante défaut 2<<30)
    // -> ErrUploadTooLarge sans pic RAM (RF-BE-04).
}
func TestInspectStreamRejectsHeaderLengthMismatch(t *testing.T) {
    // En-tête 24 o truqué annonçant bitlen incohérent avec la charge -> ERR_VERIFY_FAILED (RF-BE-04).
}
func TestInspectStreamRejectsOver100001Frames(t *testing.T) {
    // Flux synthétique de 100 002 trames F(0) (24 o chacune = 2,4 Mio) -> rejet strict à la trame 100 002 (RF-BE-04).
}
func TestInspectStreamO1Memory(t *testing.T) {
    // Flux streamé synthétique multi-mégaoctets : mesure runtime.MemStats HeapAlloc delta < 32 Mio
    // (garantissant RSS OS < 128 Mio sur F(10B) 827,6 Mio, tampon 64 Kio, RF-BE-04).
}
func TestDecodeDecimalBoundedCap65536(t *testing.T) {
    // F(0) -> "0" ; trame bitlen=65536 -> réussit ; trame bitlen=65537 -> erreur refus.
}
// files_test.go
func TestFileStoreRejectsSymlinkAndTraversal(t *testing.T) {
    // Rejette "../FibCPU/go.mod", "a/b.fibc", fileId > 128 cars, et symlink pointant hors exports/
    // détecté par Lstat + os.Root (RF-BE-06).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/fibcapi
```
Expected: FAIL (paquet `internal/fibcapi` inexistant).

- [ ] **Step 3: Implement `sci.go`, `zstd.go`, `stream.go` and `files.go`**

  - `sci.go` : calculer `exp10` et la mantisse sur `big.Int` en fenêtres `128`/`256`/`512` bits depuis `(bitlen, topLimbs)` avec arrondi exact *half-to-even* et report `10^P → 1.000…e+(exp10+1)` (zéro `float64`, zéro conversion base 10 complète).
  - `zstd.go` : détecter le magic RFC 8878 (`28 B5 2F FD`) par peek 4 octets ; décompresser via `klauspost/compress/zstd` (`WithDecoderLowmem(true)`) encadré par `io.LimitReader(dec, maxBytes+1)` (`2 Gio` défaut) et `context.WithTimeout(..., 60*time.Second)`.
  - `stream.go` : **ne pas** appeler `fibc.ValidateStreamList` (non borné) ; boucler sur les en-têtes `24` o via un lecteur tamponné `64 Kio` + `io.TeeReader` vers `sha256.New()`, calculer `byteCount = 24 + 8*numLimbs`, borner chaque trame par `io.LimitReader`, appeler `fibc.ValidateFrame(frameReader, fibc.DefaultPrimes[:])`, valider `ExpectedBitlenBounds` et `VerifyResidues`, arrêter strictement si `totalFrames > 100_001`, ne conserver en mémoire que la tranche paginée `[start, end)` (`page_size <= 200`), et notifier `OnProgress` toutes les `250 ms`.
  - `files.go` : ouvrir des `os.Root` distincts sur `.cockpit-data/{exports,profiles,reports,logs,tmp}` et (lecture seule) `FibGPU/contracts`, `FibPolyglotte/contracts` ; valider `fileId` sur `^[A-Za-z0-9._-]{1,128}$` et vérifier `Lstat` anti-symlink.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/fibcapi
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/fibcapi/
git commit -m "feat(cockpit): add O(1) FIBC/zstd streaming inspector, FormatSciFromWindow, and os.Root file confinement"
```

---

### Task 4: Persistance JSONL robuste, UUIDv7, records et quotas (`internal/store`)

**Files:**
- Create: `cockpit/internal/store/store.go`
- Create: `cockpit/internal/store/uuidv7.go`
- Create: `cockpit/internal/store/jsonl.go`
- Test: `cockpit/internal/store/jsonl_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/config.{JobRecord,BenchmarkCampaignResult}`, `tests/runner.{TargetID,ReportRow}`
- Produces:
  - `func NewUUIDv7() string` (RFC 9562 monotone)
  - `type LogEntry struct { TargetID runner.TargetID; Stream, Line, Level, Timestamp string }`
  - `type HistoryFilter struct { Kind, Target, Status, MinN, MaxN, From, To, Cursor string; ColabOnly bool; Limit int }`
  - `type HistoryPage struct { Items []config.JobRecord; Total int; NextCursor string }`
  - `type RecordEntry struct { Scale string; N string; BestTarget runner.TargetID; ComputeMS float64; WallMS float64; JobID string; RecordedAt string }`
  - `type StorageUsage struct { TotalBytes string; QuotaBytes string; RotationWarning bool; Categories map[string]string }`
  - `type PurgeRequest struct { Scope string; OlderThanDays int; FileIDs []string }`
  - `type Store interface { SaveJob(config.JobRecord) error; GetJob(id string) (config.JobRecord, bool, error); ListRecent(limit int) ([]config.JobRecord, error); QueryHistory(HistoryFilter) (HistoryPage, error); AppendJobLog(jobID string, entry LogEntry) error; ReadJobLogs(jobID string) ([]LogEntry, error); SaveCampaign(config.BenchmarkCampaignResult) error; ListCampaigns(limit int) ([]config.BenchmarkCampaignResult, error); Records() ([]RecordEntry, error); CumulatedCUDelta(since time.Time) (float64, error); ReconcileInterrupted() (reconciled int, hadColab bool, err error); StorageUsage(quotaBytes int64) (StorageUsage, error); Purge(PurgeRequest) (int, int64, error); Close() error }`
  - `func OpenJSONL(dataDir string) (*JSONLStore, error)`

**Couverture PRD:** §4.7, `FR-ENV-07`, `FR-HIST-01`, `FR-HIST-02`, `FR-HIST-04`, `ADR-C05`, `Q09`, `Q15`, `Q20`, `Q25`, `RF-BE-05`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/store/jsonl_test.go`**

```go
func TestUUIDv7MonotonicSorting(t *testing.T) {
    // Génère 1 000 UUIDv7 consécutifs -> ordre lexicographique strictement croissant.
}
func TestJSONLStoreToleratesTruncatedLastLine(t *testing.T) {
    // Écrit 2 JobRecord valides + 1 ligne JSON tronquée à la fin de runs.jsonl ->
    // OpenJSONL charge les 2 enregistrements valides et signale 1 warning sans échouer (RF-BE-05).
}
func TestJSONLStoreOmitsDecimalPreview(t *testing.T) {
    // SaveJob avec TargetExecutionResult.DecimalPreview non vide ->
    // le fichier runs.jsonl sur disque ne contient jamais "decimal_preview" (RF-BE-05, Q15).
}
func TestJSONLStoreReconcileInterruptedJobs(t *testing.T) {
    // Jobs restés en "queued"/"running" (dont 1 Colab) -> ReconcileInterrupted() les bascule
    // en state="failed" + error_code="ERR_SERVER_RESTARTED" et retourne hadColab=true (RF-BE-05, Q25).
}
func TestJSONLStoreRotationThreshold50MiBOr25000Entries(t *testing.T) {
    // Vérifie RotationWarning=true et rotation/archivage au-delà des seuils (testé avec seuil paramétré
    // + assertion des constantes par défaut 50<<20 et 25_000).
}
func TestJSONLStoreRecordsByScaleAndHistoryCursorPagination(t *testing.T) {
    // Enregistre des runs 1M..10B + logs/{job_id}.jsonl -> vérifie Records() (1M,10M,100M,1B,10B),
    // QueryHistory avec cursor UUIDv7 et limit borné à 200, lecture logs après réouverture,
    // StorageUsage et Purge("exports").
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/store
```
Expected: FAIL (paquet `internal/store` inexistant).

- [ ] **Step 3: Implement `store.go`, `uuidv7.go` and `jsonl.go`**

  - `JSONLStore` protège les écritures *append-only* sous `sync.RWMutex`, indexe `runs.jsonl` et `campaigns.jsonl` en mémoire au démarrage, efface `DecimalPreview` avant sérialisation, gère la rotation `runs-<timestamp>.jsonl.bak` si taille `> 50 Mio` ou `> 25 000` entrées, et conserve `logs/{job_id}.jsonl` borné (`<= 4 096` lignes / `2 Mio` par cible).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/store
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/store/
git commit -m "feat(cockpit): add robust append-only JSONL store, UUIDv7, crash reconciliation, and storage quotas"
```

---

### Task 5: Découverte `0 CU`, fraîcheur `mtime` et builds SSE (`internal/discovery`)

**Files:**
- Create: `cockpit/internal/discovery/discovery.go`
- Create: `cockpit/internal/discovery/mtime.go`
- Create: `cockpit/internal/discovery/build.go`
- Test: `cockpit/internal/discovery/discovery_test.go`
- Test: `cockpit/internal/discovery/mtime_test.go`

**Interfaces:**
- Consumes: `tests/runner.{AllTargets,DefaultTargetInfo,ToWSLPath,TargetID,TargetInfo,Environment}`, `cockpit/internal/config`, `cockpit/internal/proc`
- Produces:
  - `type TargetState string` (`ready`, `stale`, `missing`, `unavailable`)
  - `type TargetStatus struct { Info runner.TargetInfo; State TargetState; BinaryPath string; SkipReason string; BuiltAt *time.Time }`
  - `type ToolchainStatus struct { Name, Version, Path string; Available bool; Note string }`
  - `type GPUStaticInfo struct { Name string; Driver string; VRAMTotalMiB int; VRAMFreeMiB int; FP64Ratio int }`
  - `type EnvSnapshot struct { Probing bool; HostOS, HostArch string; WSLReady bool; WSLMemAvailBytes string; GPU *GPUStaticInfo; Toolchains []ToolchainStatus; Targets []TargetStatus; OracleFIBCOK bool; ZstdAvailable bool; FibCPUGMPAvailable bool; ColabEnabled bool; ProbedAt time.Time }`
  - `func IsStaleAgainstSources(binMtime time.Time, sourceDirs []string, match func(name string) bool) (bool, error)`
  - `type Service struct` + `func NewService(repoRoot string) *Service` avec `Snapshot() EnvSnapshot`, `Refresh(ctx context.Context) EnvSnapshot`, `BuildCommandSpec(target runner.TargetID) (proc.CommandSpec, error)`, `ResolveTargetBinary(id runner.TargetID) (string, bool)`

**Couverture PRD:** `FR-ENV-01`, `FR-ENV-02`, `FR-ENV-03`, `FR-ENV-04`, `FR-CPU-04`, `K01`, `K09`, `K14`, `Q02`, `Q21`, `AC-02`.

- [ ] **Step 1: Write the failing tests in `discovery_test.go` and `mtime_test.go`**

```go
func TestMtimeStaleDetectionGoRustTSAndFibGPUELF(t *testing.T) {
    // Crée un faux binaire + source .go / .rs / .ts / .c / .cu plus récente -> IsStaleAgainstSources == true ;
    // met à jour mtime du binaire -> false.
}
func TestDiscoveryZeroCUNeverInvokesColab(t *testing.T) {
    // Injecte un espion d'exécution ; Refresh(ctx) positionne FIB_AUTO_BUILD=0,
    // n'invoque jamais "colab", et classe les 11 cibles locales dans {ready, stale, missing, unavailable}.
}
func TestDiscoveryDetectsFibCPUGMPFromHelpStderr(t *testing.T) {
    // Simule stderr de `fibcalc --help` mentionnant `gmp` vs sans `gmp` ->
    // expose `fibcpu:gmp` uniquement quand présent (FR-CPU-04).
}
func TestDiscoveryPythonResolutionLinuxVsWindows(t *testing.T) {
    // Sous Linux, vérifie spécifiquement la résolution de `python` (>= 3.12) et non seulement `python3` (K09).
}
func TestBuildCommandSpecs(t *testing.T) {
    // Vérifie les commandes exactes sans shell : FibCPU (`-pgo=cmd/fibcalc/default.pgo`),
    // poly:go, poly:rust (`cargo build --release`), poly:ts (`tsc`), FibGPU (`build-flint-wsl.sh` / `build-cuda-wsl.sh`).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/discovery
```
Expected: FAIL (paquet `internal/discovery` inexistant).

- [ ] **Step 3: Implement `discovery.go`, `mtime.go` and `build.go`**

  - Sonde asynchrone non bloquante (`Probing: true` pendant le 1er probe) ; jamais de `bash -lc` utilisateur, jamais d'invocation `colab`, `FIB_AUTO_BUILD=0`.
  - Sous Windows : vérifie `wsl.exe` et les ELF `FibGPU/build/{fibgpu,fib_flint,fib_cuda}` + mtime des sources `.go`/`.c`/`.cu`/`.h` ; sous Linux : direct ; sous macOS : `fibgpu:*` en `unavailable`.
  - Sonde toolchains : `go`, `rustc`/`cargo`, `node` + `node_modules`, `python` (`>= 3.12`), `git`, `nvidia-smi` (modèle, VRAM, pilote, ratio FP64), `zstd`, `FibPolyglotte/contracts/oracle.fibc`, `fibcalc --help` (`stderr` pour `gmp`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/discovery
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/discovery/
git commit -m "feat(cockpit): add non-blocking 0-CU environment discovery, mtime staleness (incl. FibGPU ELF), and build specs"
```

---

### Task 6: Pré-vol, grammaires `SEC-VAL-01`, règles `D2` et estimateur RAM/VRAM (`internal/preflight`)

**Files:**
- Create: `cockpit/internal/preflight/grammar.go`
- Create: `cockpit/internal/preflight/rules_d2.go`
- Create: `cockpit/internal/preflight/estimator.go`
- Create: `cockpit/internal/preflight/preflight.go`
- Test: `cockpit/internal/preflight/preflight_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/config`, `cockpit/internal/discovery.EnvSnapshot`, `tests/runner.{DefaultTargetInfo,Tier,TierStandard,TierHigh,TierExtreme}`
- Produces:
  - `func ParseUint64Strict(raw string) (uint64, error)` (`^[0-9]+$`)
  - `func ValidateListSpec(spec string) (count int, maxN uint64, err error)` (`<= 100 001` termes)
  - `func ValidateMemoryLimit(raw string) (string, error)` (`^[0-9]+[KMGT]?$` insensible à la casse, rejette `4GB`/`1.5G`)
  - `func ValidateSessionName(raw string) error` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
  - `func ValidateRunFilter(expr string) error` (`len <= 128` + `regexp.Compile`)
  - `func ValidateGitRefSyntax(ref string) error` (`^[A-Za-z0-9._/@~^-]{1,128}$`, rejette `..`, `@{`, préfixe `/` ou `-`, suffixe `.lock`)
  - `func ValidateTier(raw string) (runner.Tier, error)` (strict `standard|high|extreme`, ne replie pas)
  - `type PreflightWarning struct { Code, Message string; BlockingWithoutOverride bool; TargetID runner.TargetID }`
  - `type PreflightResult struct { OK bool; HTTPStatus int; Error *config.ErrorEnvelope; Warnings []PreflightWarning; EstFIBCBytes string; EstMaxRAMBytes string; EstVRAMBytes string; RequiredLocks []string }`
  - `func EvaluateStatic(req config.RunRequest, cfg config.Config) PreflightResult`
  - `func EvaluateDynamic(req config.RunRequest, env discovery.EnvSnapshot, cfg config.Config, cumulatedCU float64) PreflightResult`

**Couverture PRD:** `FR-PLAY-01`, `FR-PLAY-03`, `FR-GPU-01`, `SEC-VAL-01`, `SEC-CU-01`, `K02`, `K05`, `K06`, `K08`, `K11`, `K13`, `K14`, `Q12`, `Q21`, `AC-02`, `AC-04`, `RF-BE-07`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/preflight/preflight_test.go`**

```go
func TestGrammarUint64AndListSpecCap100001(t *testing.T) {
    // Rejette "-1", "1e6", "" ; accepte "0..100000" (100001 termes) et rejette "0..100001" (422 ERR_USAGE).
}
func TestFibCPURulesK05K06(t *testing.T) {
    // StrassenThreshold=-1 -> 422 ERR_CONFIG (K05) ; memory_limit "4GB" ou "1.5G" -> 422 ERR_CONFIG (K06) ;
    // "8G" et "1024M" -> OK.
}
func TestFibGPURulesD2AndK02(t *testing.T) {
    // cuda-cufft en mode list -> bloqué (K02) ; --threads hors cpu-flint -> ERR_USAGE ;
    // --allow-slow-fp64 exigé statiquement sur Colab T4/L4/G4 avec cuda-cufft ;
    // --remote-build interdit avec cpu-flint ; --high-mem sur L4 émet warning (K13).
}
func TestWarningsK08K11K14AndStalePolicyQ21(t *testing.T) {
    // poly:py à N=1B -> 422 ERR_WARNING_CONFIRM_REQUIRED sans override_warnings (K08) ;
    // iterative/all à N=300000 -> 422 ERR_WARNING_CONFIRM_REQUIRED (K11) ;
    // cible stale -> OK + warning TARGET_STALE (Q21) ; cible missing -> ERR_BINARY_MISSING ;
    // FibGPU N<=10^8 sans FibCPU et sans no_fibcpu -> warning/erreur K14.
}
func TestColabDoubleBarrierAndBudget(t *testing.T) {
    // colab_enabled=false ou confirmed_cu_optin=false -> 403 ERR_COLAB_DISABLED (AC-02) ;
    // cumulatedCU=26 -> warning >= 25 CU ; cumulatedCU=30.5 sans budget_override_confirmed -> 422 ERR_COLAB_BUDGET.
}
func TestValidateTierRejectsUnknownValue(t *testing.T) {
    // ValidateTier("fast") -> ERR_USAGE (ne replie pas sur TierStandard, RF-BE-07).
}
func TestValidateGitRefAndRunFilterSecurity(t *testing.T) {
    // Rejette "-evil", "a..b", "HEAD@{0}", "foo.lock", regex invalide et len > 128.
}
func TestEstimatorRAMAndVRAMFormulas(t *testing.T) {
    // Vérifie 10B : FIBC ~827,6 Mio (0.0868*N), cpu-flint 10.5*S (et 9.1875*S à 7 threads),
    // cuda-cufft ~19,56 Gio > 15,78 Gio -> ERR_PREFLIGHT_VRAM.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/preflight
```
Expected: FAIL (paquet `internal/preflight` inexistant).

- [ ] **Step 3: Implement `grammar.go`, `rules_d2.go`, `estimator.go` and `preflight.go`**

  - Encapsuler toutes les règles `D2` (`FR-GPU-01`), `K02`/`K05`/`K06`/`K08`/`K11`/`K13`/`K14`, la double barrière `SEC-CU-01`, la politique `stale` (`Q21`), et les formules RAM/VRAM du §3.2 et §5.2 (`FR-PLAY-03`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/preflight
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/preflight/
git commit -m "feat(cockpit): implement preflight static/dynamic validation, D2 rules, SEC-VAL-01 grammars, and RAM/VRAM estimator"
```

---

### Task 7: Ordonnanceur, 5 verrous canoniques et machine à 11 états (`internal/scheduler`)

**Files:**
- Create: `cockpit/internal/scheduler/locks.go`
- Create: `cockpit/internal/scheduler/job.go`
- Create: `cockpit/internal/scheduler/scheduler.go`
- Test: `cockpit/internal/scheduler/scheduler_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/config`, `cockpit/internal/store.Store`, `cockpit/internal/preflight`
- Produces:
  - `type LockSet struct { Build, GPUColab, HeavyRAM, GPULocal, CPUSlots bool }`
  - `type LockSnapshot struct { BuildHeld, GPUColabHeld, HeavyRAMHeld, GPULocalHeld bool; CPUUsed, CPUCapacity int }`
  - `type EventSink interface { Publish(jobID, eventType string, payload any) }`
  - `type TargetExecutor func(ctx context.Context, jobID string, req config.RunRequest, target runner.TargetID, sink EventSink) config.TargetExecutionResult`
  - `type JobHandle struct { ID string; Sink EventSink; SetState func(state string) }`
  - `type Scheduler struct` + `func New(st store.Store, sink EventSink, cpuPool int) *Scheduler` avec `Submit(job config.JobRecord, locks LockSet, runFn func(context.Context, *JobHandle) error) (string, error)`, `SubmitBuild(job config.JobRecord, runFn func(context.Context, *JobHandle) error) (string, error)`, `Cancel(jobID string) error`, `ActiveJobs() []config.JobRecord`, `Locks() LockSnapshot`, `IsHeavyRAMHeld() bool`, `HasActiveCUDAJob() bool`, `HasActiveFlintJob() bool`, `HasActiveAnyJob() bool`, `Shutdown(ctx context.Context) error`
  - `func EvaluateParity(results []config.TargetExecutionResult, mode string) *config.ParityResult`

**Couverture PRD:** §4.6A, §4.6B, §4.6C, `Q10`, `Q25`, `AC-09`, `RF-BE-03`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/scheduler/scheduler_test.go`**

```go
func TestLockHierarchyNoDeadlockAndHeavyRamSerialization(t *testing.T) {
    // 2 jobs 1B simultanés -> sérialisés par heavyRamMu (jamais overlap) ;
    // 1 job gpuColabMu tourne en parallèle d'un job heavyRamMu local (découplé, Q10).
}
func TestBuildMuTryLockReturnsConflict(t *testing.T) {
    // SubmitBuild pendant un build actif renvoie ErrLockBusy (409 ERR_LOCK_BUSY, RF-BE-03).
}
func TestBuildMuExcludesConcurrentRuns(t *testing.T) {
    // Un job run attend la libération de buildMu avant de passer en running (RF-BE-03).
}
func TestIntraDuelSerialVsParallel(t *testing.T) {
    // Duel CPU N<=10M -> parallèle borné par cpuPool=2 ;
    // duel N>=100M ou incluant CUDA/benchmark -> exécution strictement sérielle.
}
func TestStateMachineTransitionsAndAggregationPriority(t *testing.T) {
    // Vérifie transitions queued->preflight->waiting_lock->running->verifying->succeeded,
    // annulation depuis queued/preflight/waiting_lock/running/verifying,
    // priorité canceled > verify_failed > timed_out > failed > succeeded,
    // et parité évaluée dès >= 2 cibles succeeded (mismatch -> verify_failed).
}
func TestGracefulShutdownRejectsNewJobsAndCancelsActive(t *testing.T) {
    // Shutdown() rejette Submit() (ErrShuttingDown -> 503), annule les jobs actifs,
    // écrit state="canceled" dans le store et rend la main dans le budget 7 s local / 35 s Colab.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/scheduler
```
Expected: FAIL (paquet `internal/scheduler` inexistant).

- [ ] **Step 3: Implement `locks.go`, `job.go` and `scheduler.go`**

  - Acquérir systématiquement les verrous dans l'ordre fixe `buildMu → gpuColabMu → heavyRamMu → gpuLocalMu → cpuPool` (`buildMu` en RW-exclusion : builds prennent verrou exclusif en `TryLock`, runs prennent verrou partagé).
  - Implémenter la machine à 11 états (`queued`, `preflight`, `waiting_lock`, `running`, `verifying`, `canceling`, `succeeded`, `failed`, `verify_failed`, `timed_out`, `canceled`) et la persistance dans `store.Store` à chaque état terminal.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/scheduler
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/scheduler/
git commit -m "feat(cockpit): implement 5-lock canonical scheduler, 11-state job machine, parity aggregation, and graceful shutdown"
```

---

### Task 8: Télémétrie hôte et GPU sans CGO (`internal/telemetry`)

**Files:**
- Create: `cockpit/internal/telemetry/telemetry.go`
- Create: `cockpit/internal/telemetry/telemetry_windows.go`
- Create: `cockpit/internal/telemetry/telemetry_linux.go`
- Create: `cockpit/internal/telemetry/telemetry_darwin.go`
- Create: `cockpit/internal/telemetry/gpu.go`
- Test: `cockpit/internal/telemetry/telemetry_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/proc`, `cockpit/internal/scheduler` (`IsHeavyRAMHeld`, état jobs CUDA/cpu-flint)
- Produces:
  - `type HostSample struct { CPUPct float64; RAMUsedBytes string; RAMTotalBytes string; WSLMemAvailBytes string }`
  - `type GPUSample struct { Name string; UtilPct float64; VRAMUsedMiB int; VRAMTotalMiB int; TempC int; PowerW float64 }`
  - `type ActivityState interface { IsHeavyRAMHeld() bool; HasActiveCUDAJob() bool; HasActiveFlintJob() bool; HasActiveAnyJob() bool }`
  - `type Event struct { Type string; Payload any }`
  - `type Service struct` + `func NewService(stateProvider ActivityState) *Service` avec `Subscribe() (<-chan Event, func())`
  - `func ParseNvidiaSMICSV(line string) (GPUSample, error)`

**Couverture PRD:** `FR-ENV-05`, `NFR-PORT-01`, `SEC-EXEC-01`, `Q11`, `RF-BE-09`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/telemetry/telemetry_test.go`**

```go
func TestTelemetryZeroPollingWithoutSubscribers(t *testing.T) {
    // Injecte un compteur de probes hôte/WSL/GPU ; 0 abonné pendant 300 ms -> 0 appel (RF-BE-09).
}
func TestTelemetryCadenceAndWSLThrottle(t *testing.T) {
    // Avec 1 abonné : cadence repos 2 s, job exploratoire 500 ms ;
    // WSL MemAvailable sondé au plus toutes les 5 s uniquement sur job cpu-flint ;
    // nvidia-smi sondé uniquement pendant un job CUDA local (Q11).
}
func TestTelemetryThrottlesDuringHeavyRamMu(t *testing.T) {
    // Quand IsHeavyRAMHeld() == true (benchmark/calibration), la cadence retombe à >= 2 s
    // et nvidia-smi est suspendu (RF-BE-09, P6).
}
func TestParseNvidiaSMICSV(t *testing.T) {
    // Parse "NVIDIA GeForce RTX 5080 Laptop GPU, 84, 5755, 16303, 62, 118.40" sans erreur.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/telemetry
```
Expected: FAIL (paquet `internal/telemetry` inexistant).

- [ ] **Step 3: Implement OS-native telemetry without CGO and `gpu.go`**

  - `telemetry_windows.go` : `GetSystemTimes` + `GlobalMemoryStatusEx` via `syscall.NewLazyDLL("kernel32.dll")`.
  - `telemetry_linux.go` : lecture `/proc/stat` et `/proc/meminfo`.
  - `telemetry_darwin.go` : `sysctl` / `vm_stat` via `exec.CommandContext` sans arguments utilisateur.
  - `gpu.go` : `nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/telemetry
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/telemetry/
git commit -m "feat(cockpit): add CGO-free host/WSL/GPU telemetry with zero-subscriber idle and benchmark throttling"
```

---

### Task 9: Normalisation des codes de sortie et adaptateurs locaux MVP (`fibcpu`, `fibgpu`, `fibpoly`)

**Files:**
- Create: `cockpit/internal/adapters/exitnorm.go`
- Create: `cockpit/internal/adapters/fibcpu/adapter.go`
- Create: `cockpit/internal/adapters/fibcpu/indicators.go`
- Create: `cockpit/internal/adapters/fibgpu/adapter.go`
- Create: `cockpit/internal/adapters/fibgpu/verify.go`
- Create: `cockpit/internal/adapters/fibpoly/adapter.go`
- Test: `cockpit/internal/adapters/exitnorm_test.go`
- Test: `cockpit/internal/adapters/fibcpu/adapter_test.go`
- Test: `cockpit/internal/adapters/fibgpu/adapter_test.go`
- Test: `cockpit/internal/adapters/fibpoly/adapter_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/{config,proc,fibcapi,discovery}`, `tests/runner.ToWSLPath`, `tests/fibc`
- Produces:
  - `adapters.NormalizedError struct { Code config.ErrorCode; Message string; MaxSupportedN string; SuggestedActions []string }` + `func NormalizeExit(module string, exitCode int, stderr string, subcmd string) NormalizedError`
  - `fibcpu.NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter` (`Execute(ctx, jobID, req, target, sink) config.TargetExecutionResult`), `fibcpu.ComputeIndicatorsO1(n, bitlen uint64, computeMS float64) IndicatorsO1`
  - `fibgpu.NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter` (`Execute(...)`, `VerifyFile(ctx, path string, parity bool) (VerifyOutput, error)`)
  - `fibpoly.NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter` (`Execute(...)`)

**Couverture PRD:** §3.5, §4.4, `K01..K08`, `K11`, `K12`, `K14`, `K15`, `ADR-C03`, `ADR-C06`, `Q04`, `Q05`, `AC-03`, `AC-05`, `RF-BE-07`.

- [ ] **Step 1: Write the failing tests in `exitnorm_test.go` and the 3 adapter `*_test.go`**

```go
// exitnorm_test.go
func TestNormalizeExitCodesAllModulesAndOOMSplit(t *testing.T) {
    // Vérifie toute la matrice §3.5 : FibCPU exit 2->ERR_TIMEOUT, 3->ERR_MISMATCH, 4->ERR_PREFLIGHT_RAM/ERR_CONFIG ;
    // FibPoly exit 2->ERR_USAGE, 3->ERR_MISMATCH (fib) vs ERR_SUITE_FAILED (differentiel) ;
    // FibGPU exit 3->ERR_VERIFY_FAILED, exit 4 cuda-ntt "max_supported_n=55000000000" -> ERR_PREFLIGHT_VRAM + MaxSupportedN="55000000000" + action "apply_max_supported_n" ;
    // FibGPU exit 4 cuda-cufft "VRAM pre-allocation guard exceeded (requested_bytes=...)" -> ERR_PREFLIGHT_VRAM + MaxSupportedN="" + action "switch_cuda_ntt" (K15, RF-BE-07).
}
// fibcpu/adapter_test.go
func TestFibCPUAdapterSlogComputeMSAndArgs(t *testing.T) {
    // Vérifie args explicites `-n`, `-algo`, `-format bin`, `-machine`, `--log-level debug`,
    // SANS `-d`/`-c` sur rawStdout ; extrait `compute_ms = duration_seconds * 1000` depuis slog JSON stderr ;
    // émet `progress_supported: false` ; calcule `ComputeIndicatorsO1` (GoldenRatioDeviation, DoublingSteps, Bits/s).
}
// fibgpu/adapter_test.go
func TestFibGPUAdapterOSRoutingAndZstdVerifyFallback(t *testing.T) {
    // Sous Windows : run/list local -> `wsl -e <posix>/FibGPU/build/fibgpu` (`ToWSLPath`),
    // verify `.fibc` -> `FibGPU\build\fibgpu.exe`, verify `.fibc.zst` sans `zstd.exe` ->
    // décompression `fibcapi.DecompressZstdToFile` dans `tmp/` puis `fibgpu.exe verify [--parity]` + cleanup `defer` (K01/Q05) ;
    // vérifie `cu_delta == 0` et automate de phases `[fibgpu] ...` sur stderr.
}
// fibpoly/adapter_test.go
func TestFibPolyAdapterStreamingAndTimeParsing(t *testing.T) {
    // Vérifie `cwd = FibPolyglotte`, `python -I -S python/fib.py`, parsing `--time` (1 ligne single,
    // 3 lignes `--algo all`, `compute_ms_includes_io = true` en `--list` bin/exp, false en `--format none`, K11),
    // validation FIBC streaming O(1) RAM via `fibcapi.InspectStream`.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/adapters/...
```
Expected: FAIL (paquets `internal/adapters/...` inexistants).

- [ ] **Step 3: Implement `exitnorm.go` and the 3 local adapters**

  - Respecter strictement `K01`–`K08`, `K11`, `K12`, `K14`, `K15` ; rediriger `command_preview` à travers `proc.RedactSecrets` ; calculer `DecimalPreview` en mode `single` uniquement si `bitlen <= 65 536` (`fibcapi.DecodeDecimalBounded`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/adapters/...
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/adapters/
git commit -m "feat(cockpit): implement exit-code normalization (K15) and local MVP adapters for FibCPU, FibGPU, and FibPolyglotte"
```

---

### Task 10: Serveur HTTP/REST MVP, sécurité locale, tickets `30 s` et SSE Hub (`internal/api`)

**Files:**
- Create: `cockpit/internal/api/server.go`
- Create: `cockpit/internal/api/security.go`
- Create: `cockpit/internal/api/sse.go`
- Create: `cockpit/internal/api/tickets.go`
- Create: `cockpit/internal/api/handlers_env.go`
- Create: `cockpit/internal/api/handlers_runs.go`
- Create: `cockpit/internal/api/handlers_fibc.go`
- Create: `cockpit/internal/api/handlers_storage.go`
- Test: `cockpit/internal/api/security_test.go`
- Test: `cockpit/internal/api/sse_test.go`
- Test: `cockpit/internal/api/api_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/{config,discovery,preflight,scheduler,telemetry,fibcapi,store}`, `cockpit/internal/adapters/{fibcpu,fibgpu,fibpoly}`, `cockpit/web.DistFS`
- Produces:
  - `type Dependencies struct { Config *config.Config; Store store.Store; Discovery *discovery.Service; Scheduler *scheduler.Scheduler; Telemetry *telemetry.Service; Files *fibcapi.FileStore; FibCPU *fibcpu.Adapter; FibGPU *fibgpu.Adapter; FibPoly *fibpoly.Adapter; Options config.ServerOptions }`
  - `type SSEHub struct` (`Publish(jobID, eventType string, payload any)`, `StreamJob(w, r, jobID, snapshotFn)`, `StreamTelemetry(w, r)`)
  - `type TicketStore struct` (`Issue(route string) (ticket string, expiresInSec int)`, `Consume(ticket, route string) bool`)
  - `type Server struct` + `func NewServer(deps Dependencies) (*Server, error)` (`Handler() http.Handler`, `Token() string`, `RegisterRoute(pattern string, h http.HandlerFunc)`, `Close() error`)
  - **21 couples méthode+route MVP** + `GET /` + garde `403 ERR_COLAB_DISABLED` sur `/api/v1/colab/{doctor,status,usage}` :
    `GET /api/v1/env`, `POST /api/v1/env/refresh`, `GET /api/v1/records`, `GET/PUT /api/v1/config`, `POST /api/v1/downloads/ticket`, `POST /api/v1/builds`, `POST /api/v1/preflight`, `POST /api/v1/runs`, `GET /api/v1/jobs`, `GET /api/v1/jobs/{id}`, `GET /api/v1/jobs/{id}/events`, `DELETE /api/v1/jobs/{id}`, `GET /api/v1/fibc/files`, `POST /api/v1/fibc/inspect`, `POST /api/v1/fibc/sci`, `POST /api/v1/fibc/verify`, `GET /api/v1/fibc/exports/{fileId}`, `GET /api/v1/storage`, `POST /api/v1/storage/purge`, `GET /api/v1/telemetry/stream`.

**Couverture PRD:** §7.1, §7.3, `SEC-NET-01`, `SEC-NET-02`, `SEC-CU-01`, `ADR-C02`, `Q07`, `Q20`, `AC-02`, `AC-08`, `AC-09`, `AC-10`, `RF-BE-03`, `RF-BE-06`, `RF-BE-10`.

- [ ] **Step 1: Write the failing tests in `security_test.go`, `sse_test.go`, `api_test.go`**

```go
// security_test.go
func TestSecurityMiddlewareRejectsBadHostOriginAndMissingToken(t *testing.T) {
    // Host: evil.local -> 403 ERR_FORBIDDEN ; Origin: http://evil.local -> 403 ;
    // Sec-Fetch-Site: cross-site -> 403 ; absence X-Cockpit-Token (REST + SSE) -> 403 ;
    // ?token=<master> refusé -> 403 ; GET / injecte <meta name="cockpit-token"> + Cache-Control: no-store + CSP ;
    // mode --dev écrit .cockpit-data/.dev-token (0600) et autorise --dev-origin (RF-BE-06, AC-08).
}
func TestDownloadTicketSingleUseAndExpiry(t *testing.T) {
    // Issue("/api/v1/fibc/exports/f1.fibc") -> 1re consommation 200, 2e consommation 403,
    // autre route 403, après TTL 30 s 403 (RF-BE-06, AC-08).
}
// sse_test.go
func TestSSEHubReplayLastEventIDAndJobSnapshot(t *testing.T) {
    // Tampon circulaire 4 096 événements (rétention 10 min) + heartbeat ": ping\n\n" (15 s) ;
    // reconnexion Last-Event-ID présent -> rejeu exact ; Last-Event-ID évincé ou job terminal ->
    // émission immédiate de `event: job.snapshot` (AC-09).
}
// api_test.go
func TestFibcInspectUploadLimit413AndMultipartStream(t *testing.T) {
    // Upload via r.MultipartReader() dépassant MaxUploadBytes -> 413 ERR_UPLOAD_TOO_LARGE ;
    // POST /api/v1/fibc/sci {bitlen:"65", top_limbs:["0x1", "0x..."], precision:15} -> 200 < 5 ms (AC-10).
}
func TestColabRejected403WhenDisabled(t *testing.T) {
    // POST /api/v1/runs avec fibgpu.colab et GET /api/v1/colab/status -> 403 ERR_COLAB_DISABLED (RF-BE-10, AC-02).
}
func TestPostBuildsReturns409WhenLockBusy(t *testing.T) {
    // Second POST /api/v1/builds concurrent -> 409 ERR_LOCK_BUSY (RF-BE-03, AC-09).
}
func TestEndToEndLocalDuel1000(t *testing.T) {
    // Test d'intégration adaptatif (t.Skip si < 2 binaires locaux compilés) :
    // POST /api/v1/runs N=1000 -> stream SSE -> job.completed + parity.unanimous == true (AC-03).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/api
```
Expected: FAIL (paquet `internal/api` inexistant).

- [ ] **Step 3: Implement `server.go`, `security.go`, `sse.go`, `tickets.go` and the 4 MVP handler files**

  - `http.Server` : `ReadHeaderTimeout: 10 * time.Second`, `IdleTimeout: 60 * time.Second`, `WriteTimeout: 0`.
  - Middleware `security.go` applique exactement `SEC-NET-02` ; `GET /` lit `index.html` depuis `web.DistFS`, remplace `__COCKPIT_TOKEN__` par le jeton `crypto/rand` `256 bits` hex et pose `Cache-Control: no-store`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy`.
  - `handlers_fibc.go` utilise `r.MultipartReader()` + `http.MaxBytesReader` (jamais `ParseMultipartForm`), valide la traversée via `FileStore` (`os.Root`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/api
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/api/
git commit -m "feat(cockpit): implement local-secure HTTP/REST MVP server, one-time download tickets, and SSE replay hub"
```

---

### Task 11: CLI `cmd/cockpit`, lanceurs `scripts/cockpit.{ps1,sh}` et invariants (`internal/invariants_test.go`)

**Files:**
- Create: `cockpit/cmd/cockpit/main.go`
- Create: `cockpit/internal/invariants_test.go`
- Create: `scripts/cockpit.ps1`
- Create: `scripts/cockpit.sh`
- Test: `cockpit/cmd/cockpit/main_test.go`

**Interfaces:**
- Consumes: tous les paquets Phase 1 (`config`, `proc`, `fibcapi`, `store`, `discovery`, `preflight`, `scheduler`, `telemetry`, `adapters/*`, `api`)
- Produces:
  - Binaire `cockpit(.exe)` acceptant exclusivement `--port` (défaut `8765`, `0` autorisé), `--open`/`--no-open`, `--data-dir`, `--root`, `--max-upload-bytes` (défaut `1 Gio`), `--dev`, `--dev-origin` (défaut `http://127.0.0.1:5173`) — **sans `--addr` ni `--allow-remote`** (`SEC-NET-01`)
  - `scripts/cockpit.ps1` (ASCII pur 7 bits, LF, sans BOM, PS `5.1+`, sans `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8`)
  - `scripts/cockpit.sh` (`ensure_go_toolchain >= 1.26` aligné sur `scripts/test-consolidated.sh`)

**Couverture PRD:** `NFR-PERF-01`, `NFR-PORT-01`, `NFR-OFF-01`, `NFR-REL-01`, `SEC-NET-01`, `SEC-EXEC-01`, `SEC-FS-02`, `Q19`, `Q22`, `Q25`, `AC-01`, `AC-06`, `RF-BE-02`, `RF-BE-05`, `RF-BE-08`, `RF-BE-10`.

- [ ] **Step 1: Write the failing tests in `main_test.go` and `invariants_test.go`**

```go
// main_test.go
func TestCLIFlagsRejectRemoteFlagsAndBindLoopbackOnly(t *testing.T) {
    // Rejette --addr et --allow-remote (exit != 0) ; démarre sur --port 0 --no-open en < 300 ms
    // et affirme écoute strictement sur 127.0.0.1:<port>.
}
func TestGracefulShutdownCancelsActiveJobs(t *testing.T) {
    // Démarre serveur + job long, envoie signal d'arrêt -> rejette nouveaux runs (503),
    // annule le job actif, écrit state="canceled" et termine < 7 s avec exit 0 (RF-BE-02, Q25).
}
func TestStartupReconcilesCrashedJobsAndPurgesTmp(t *testing.T) {
    // Place un job "running" dans runs.jsonl et un fichier dans tmp/ -> au démarrage,
    // tmp/ est vidé et le job passe en failed (ERR_SERVER_RESTARTED, RF-BE-05).
}
// invariants_test.go
func TestCockpitInvariants(t *testing.T) {
    // Sous-tests :
    // - NoShellInjection: scanne cockpit/internal/**/*.go, interdit "cmd", "/c", "powershell", "-Command", "bash", "-lc"
    // - PowerShell51ASCII: lit ../../scripts/cockpit.ps1, affirme 100 % octets < 0x80, pas de BOM, pas de CRLF, pas de && / || / $IsWindows / Set-Content -Encoding UTF8
    // - ZeroCULocalPaths: interdit tout import internal/colab et toute invocation/argument CLI Colab ("colab", "--target", "colab") dans discovery et adapters/{fibcpu,fibgpu,fibpoly,suites,identities}, sans interdire le champ booléen de statut EnvSnapshot.ColabEnabled (RF-BE-10)
    // - NoNeighborInternalImports: AST go/parser sur cockpit/**/*.go -> 0 import de FibCPU/internal, FibGPU/internal, FibPolyglotte/internal, tests/internal
    // - NoDirectRevisionsDelete: interdit os.Remove/RemoveAll ciblant ".build/revisions" dans cockpit/**/*.go (RF-BE-08)
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./cmd/cockpit ./internal
```
Expected: FAIL (`main.go` et scripts absents).

- [ ] **Step 3: Implement `main.go`, `scripts/cockpit.ps1` and `scripts/cockpit.sh`**

  - `main.go` : parse flags, purge `tmp/`, réconcilie les jobs interrompus (`store.ReconcileInterrupted`), démarre le probe `discovery` en goroutine non bloquante, bind `net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))`, affiche `http://127.0.0.1:<port>` sur `stdout`, ouvre le navigateur sauf `--no-open`, et gère `signal.NotifyContext(os.Interrupt, syscall.SIGTERM)`.
  - `scripts/cockpit.ps1` : compile `cockpit/web` (`npm run build`) si absent/obsolète (ou mode `-Dev`), compile `cockpit/build/cockpit.exe` avec `-tags embed_ui -trimpath`, puis lance le binaire.
  - `scripts/cockpit.sh` : vérifie Go `>= 1.26` (`ensure_go_toolchain`), compile UI + Go `-tags embed_ui -trimpath`, puis lance `cockpit/build/cockpit`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./...
```
Expected: PASS (tous les paquets backend Phase 1 + 5 invariants verts).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/cmd/cockpit/ cockpit/internal/invariants_test.go scripts/cockpit.ps1 scripts/cockpit.sh
git commit -m "feat(cockpit): add CLI entrypoint, PS5.1/Bash launchers, crash reconciliation, and static invariants"
```

---

### Task 12: Socle frontend Vite/React/TS, proxy dev `.dev-token` et Design System *Black Dark* / `high-contrast`

**Files:**
- Create: `cockpit/web/package.json`
- Create: `cockpit/web/tsconfig.json`
- Create: `cockpit/web/vite.config.ts`
- Create: `cockpit/web/index.html`
- Create: `cockpit/web/src/styles/tokens.css`
- Create: `cockpit/web/src/styles/layout.css`
- Test: `cockpit/web/src/__tests__/tokensAndConfig.test.ts`

**Interfaces:**
- Consumes: `cockpit/web/embed.go` et `embed_stub.go` (`Task 1`), contrat `.cockpit-data/.dev-token` (mode `--dev` PRD `SEC-NET-02`, testé par fichier temporaire et raccordé au serveur `Task 10`/`Task 11` dans `Task 17`), tokens vérifiés de `architecture/presentation/styles.css`
- Produces:
  - Scripts npm : `dev`, `build`, `typecheck` (`tsc --noEmit`), `test` (`vitest run`), `test:e2e` (`playwright test`)
  - Helper exporté `readDevToken(tokenPath: string): string` dans `vite.config.ts`
  - Variables CSS `:root` (*Black Dark*) + `[data-theme="high-contrast"]` (WCAG AAA `>= 7:1`) + `@media (prefers-reduced-motion: reduce)` + `.mono-num` (`tabular-nums`)

**Couverture PRD:** §6.1, `Q19`, `ADR-C01`, `NFR-OFF-01`, `NFR-PORT-01`, `SEC-NET-02`, `AC-01`, `AC-08`, `RF-FE-06`, `RF-FE-07`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/tokensAndConfig.test.ts`**

```ts
// 4 tests Vitest :
// - black_dark_tokens_match_presentation_css: vérifie les 16 valeurs hex/rgba exactes
//   (#05070B, #090C12, #111622, #171E2E, #F1F5F9, #A3B1C6, #7D8EA8, #38BDF8, #F59E0B,
//    #A855F7, #10B981, #F43F5E, #94A3B8, 48px) et overrides high-contrast
//   (#000000, #FFFFFF, #7DD3FC, #FCD34D, #D8B4FE, #34D399, #FB7185) + prefers-reduced-motion.
// - index_html_has_meta_cockpit_token_and_zero_cdn: vérifie <meta name="cockpit-token" content="__COCKPIT_TOKEN__">
//   et 0 occurrence de "http://" ou "https://" dans index.html et src/styles/*.css (RF-FE-07).
// - vite_dev_proxy_reads_dev_token_helper: importe readDevToken(path), vérifie trim et repli "".
// - high_contrast_palette_meets_wcag_aaa_7_to_1: calcule la luminance WCAG 2.1 des paires
//   texte/surface (#FFFFFF/#0A0A0A, #E2E8F0/#0A0A0A, #CBD5E1/#000000, accents/#0A0A0A) -> >= 7.0 (RF-FE-06).
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/tokensAndConfig.test.ts
```
Expected: FAIL (`package.json` ou fichiers de style absents).

- [ ] **Step 3: Implement `package.json`, `tsconfig.json`, `vite.config.ts`, `index.html`, `tokens.css` and `layout.css`**

  - `package.json` : React `19`, Vite, TypeScript strict (`noUncheckedIndexedAccess: true`), Vitest, `@testing-library/react`, `jsdom`, Playwright — **zéro bibliothèque graphique externe** (composants SVG natifs hors ligne).
  - `vite.config.ts` : proxy `/api` → `http://127.0.0.1:8765`, lit `../.cockpit-data/.dev-token` via `readDevToken` pour injecter `X-Cockpit-Token` et remplacer `__COCKPIT_TOKEN__` en mode dev.
  - `tokens.css` : reporter verbatim les tokens vérifiés de `architecture/presentation/styles.css` et les overrides `high-contrast` du §6.1.

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web install
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/tokensAndConfig.test.ts
```
Expected: PASS (`tsc --noEmit` à 0 erreur, 4/4 tests verts).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/package.json cockpit/web/package-lock.json cockpit/web/tsconfig.json cockpit/web/vite.config.ts cockpit/web/index.html cockpit/web/src/styles/ cockpit/web/src/__tests__/tokensAndConfig.test.ts
git commit -m "feat(cockpit-web): scaffold Vite/React/TS, dev token proxy, and Black Dark / high-contrast tokens"
```

---

### Task 13: Contrats TS (`uint64` chaînes), client REST (`X-Cockpit-Token` + tickets `30 s`) et client SSE `fetch()`+`ReadableStream`

**Files:**
- Create: `cockpit/web/src/types/api.ts`
- Create: `cockpit/web/src/types/sse.ts`
- Create: `cockpit/web/src/api/client.ts`
- Create: `cockpit/web/src/api/sse.ts`
- Test: `cockpit/web/src/__tests__/apiAndSse.test.ts`

**Interfaces:**
- Consumes: `<meta name="cockpit-token">` (`Task 12`), contrats REST §7.1–7.2, SSE §7.3 et 22 `ErrorCode` §7.4 (`DashboardPRD.md` + `Task 1`, testés par mocks `fetch`/`ReadableStream` et raccordés au serveur `Task 10`/`Task 11` dans `Task 17`)
- Produces:
  - Types TS alignés 100 % sur `config/types.go` (`TargetID`, 22 `ErrorCode`, `ErrorEnvelope`, `RunRequest`, `TargetExecutionResult`, `JobRecord`, `FibcInspectResponse`, `BenchmarkCampaignResult`, `EnvSnapshot`, `RecordsResponse`, `CockpitConfig`, `PreflightResult`, `CalibrationProfile`, `GitRefEntry`, `HistoryResponse`, `StorageSummary`, `Colab*`) et les 14 événements SSE discriminés (`src/types/sse.ts`)
  - `getCockpitToken(): string`, `apiFetch<T>(path: string, init?: RequestInit): Promise<T>`, `class ApiError extends Error`, `downloadWithTicket(routePath: string, filename?: string): Promise<void>`, fonctions typées couvrant toutes les routes §7.1
  - `connectSseStream(url: string, handlers: SseHandlers, opts?: SseOptions): { close(): void }`

**Couverture PRD:** §7.1–7.4, `Q07`, `Q20`, `Q24`, `ADR-C02`, `SEC-NET-02`, `AC-08`, `AC-09`, `RF-FE-01`, `RF-FE-03`, `RF-FE-04`, `RF-FE-07`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/apiAndSse.test.ts`**

```ts
// 6 tests Vitest :
// - api_fetch_injects_meta_token_header_and_never_puts_token_in_url: lit <meta name="cockpit-token">,
//   envoie X-Cockpit-Token en en-tête, vérifie 0 "?token=" en URL, throw ApiError typé sur 403 ErrorEnvelope (RF-FE-07).
// - uint64_above_max_safe_integer_preserved_as_string: décode n="222790000000" et
//   prime="4611686018427387847" (> 2^53-1) -> égalité chaîne caractère par caractère (RF-FE-01).
// - download_with_ticket_exchanges_one_time_ticket: POST /api/v1/downloads/ticket ->
//   URL finale "?ticket=tkt_1" sans jeton maître (RF-FE-07).
// - sse_uses_fetch_readable_stream_and_parses_chunked_frames: découpe un frame data: sur 2 chunks,
//   ignore ": ping", envoie X-Cockpit-Token, mémorise le dernier id.
// - sse_reconnects_with_last_event_id_and_handles_job_snapshot_without_duplication: coupure après id=42 ->
//   état "reconnecting", reprise avec Last-Event-ID: 42, réception event: job.snapshot -> onSnapshot(record),
//   fermeture propre sur event: job.completed (RF-FE-04).
// - sse_close_aborts_fetch_and_stops_reconnect_timers: close() durant un backoff -> avance timers ->
//   0 requête fetch supplémentaire (RF-FE-03).
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/apiAndSse.test.ts
```
Expected: FAIL (modules `src/api/*` absents).

- [ ] **Step 3: Implement `types/api.ts`, `types/sse.ts`, `api/client.ts` and `api/sse.ts`**

  - `api/sse.ts` : `fetch()` + `response.body.getReader()` + `TextDecoder({ stream: true })`, jamais `EventSource`, backoff `Math.min(500 * 2 ** attempt, 10_000)` annulable via `AbortController` + `clearTimeout`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/apiAndSse.test.ts
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/types/ cockpit/web/src/api/ cockpit/web/src/__tests__/apiAndSse.test.ts
git commit -m "feat(cockpit-web): add strict TS API/SSE contracts, token REST client, and ReadableStream SSE client"
```

---

### Task 14: Validateurs pré-vol (`D2`, `K02`/`K05`/`K06`/`K08`/`K11`), formatage IEC `BigInt`, ring buffer `10 000` lignes et raccourcis clavier

**Files:**
- Create: `cockpit/web/src/lib/format.ts`
- Create: `cockpit/web/src/lib/validators.ts`
- Create: `cockpit/web/src/lib/ringBuffer.ts`
- Create: `cockpit/web/src/hooks/useKeyboardShortcuts.ts`
- Test: `cockpit/web/src/__tests__/validatorsAndFormat.test.ts`
- Test: `cockpit/web/src/__tests__/ringBufferAndShortcuts.test.tsx`

**Interfaces:**
- Consumes: `RunRequest`, `TargetID`, `ErrorCode` (`Task 13`)
- Produces:
  - `formatBytesIEC(bytes: string | bigint): string`, `formatUint64Grouped(n: string): string`, `formatDurationMs(ms: number | null): string`, `truncateDecimalPreview(dec: string, limit?: number): { preview: string; truncated: boolean; totalDigits: number }`
  - `validateUint64(raw: string)`, `parseListSpecCount(spec: string)`, `validateStrassenThreshold(v: number)`, `validateMemoryLimit(value: string, unit: string)`, `validateSessionName(s: string)`, `validateFibGpuD2(opts: FibGpuD2Input)`
  - `class LogRingBuffer` (`capacity = 10_000`, `push`, `getVisible`, `setPaused`, `clear`, `droppedCount`)
  - `useKeyboardShortcuts(handlers: ShortcutHandlers): void`

**Couverture PRD:** `FR-PLAY-01`, `FR-PLAY-03`, `FR-PLAY-05`, `FR-GPU-01`, `NFR-MEM-02`, `SEC-VAL-01`, `K02`, `K05`, `K06`, `K08`, `K11`, §6.3, `Q15`, `Q24`, `AC-04`, `AC-09`, `RF-FE-01`, `RF-FE-02`, `RF-FE-08`.

- [ ] **Step 1: Write the failing tests in `validatorsAndFormat.test.ts` and `ringBufferAndShortcuts.test.tsx`**

```ts
// validatorsAndFormat.test.ts :
// - format_iec_and_uint64_handle_bigint_beyond_max_safe_integer: formatBytesIEC("867802416") -> "827.6 Mio",
//   formatUint64Grouped("18446744073709551615") -> "18 446 744 073 709 551 615" (RF-FE-01) ;
//   truncateDecimalPreview("9".repeat(700), 500) -> { preview length 500, truncated: true, totalDigits: 700 }.
// - validators_enforce_k02_k05_k06_k08_k11_and_d2_rules: validateStrassenThreshold(-1) -> ERR_CONFIG (K05) ;
//   validateMemoryLimit("4", "GB") et ("1.5", "G") -> ERR_CONFIG (K06) ; parseListSpecCount("0..100001") -> ERR_USAGE ;
//   validateFibGpuD2 list+cuda-cufft bloqué (K02), Colab L4+cuda-cufft exige allow_slow_fp64 + warning high-mem,
//   Colab cpu-flint+remote_build -> ERR_USAGE ; validateSessionName("../bad") invalide (RF-FE-08).
// ringBufferAndShortcuts.test.tsx :
// - ring_buffer_caps_at_10000_lines_and_freezes_view_when_paused: 12 500 pushes -> size=10 000, droppedCount=2 500 ;
//   en pause, getVisible() reste figé jusqu'à reprise (RF-FE-08).
// - space_and_go_shortcuts_are_strictly_ignored_inside_form_controls: <input>, <textarea>, <select>, <button>,
//   [contenteditable="true"] -> Space et "g"+"s" appelés 0 fois ; depuis document.body -> Space toggle,
//   "g"+"e" navigue vers "experts", Ctrl+Enter soumet, Esc ferme (RF-FE-02).
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/validatorsAndFormat.test.ts src/__tests__/ringBufferAndShortcuts.test.tsx
```
Expected: FAIL (fichiers `src/lib/*` et `useKeyboardShortcuts.ts` absents).

- [ ] **Step 3: Implement `format.ts`, `validators.ts`, `ringBuffer.ts` and `useKeyboardShortcuts.ts`**

  - `format.ts` utilise exclusivement `BigInt` pour tout calcul sur `uint64` (zéro `Number()`).
  - `useKeyboardShortcuts.ts` vérifie `target.closest("input, textarea, select, button, [contenteditable='true']")` avant d'intercepter `Space` ou les séquences `g <touche>` (`g d/s/e/b/i/h` et `g 1..6`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/validatorsAndFormat.test.ts src/__tests__/ringBufferAndShortcuts.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/lib/ cockpit/web/src/hooks/useKeyboardShortcuts.ts cockpit/web/src/__tests__/validatorsAndFormat.test.ts cockpit/web/src/__tests__/ringBufferAndShortcuts.test.tsx
git commit -m "feat(cockpit-web): add D2/K02-K11 validators, BigInt IEC formatters, 10k log ring buffer, and safe shortcuts"
```

---

### Task 15: Shell 3 zones, hooks SSE, tiroir jobs, modale *focus trap*, badges accessibles et bannière d'erreurs

**Files:**
- Create: `cockpit/web/src/hooks/useCockpitState.tsx`
- Create: `cockpit/web/src/hooks/useTelemetryStream.ts`
- Create: `cockpit/web/src/hooks/useJobStream.ts`
- Create: `cockpit/web/src/components/AppShell.tsx`
- Create: `cockpit/web/src/components/StatusBadge.tsx`
- Create: `cockpit/web/src/components/ErrorActionBanner.tsx`
- Create: `cockpit/web/src/components/ModalDialog.tsx`
- Create: `cockpit/web/src/components/JobsDrawer.tsx`
- Create: `cockpit/web/src/components/LogViewer.tsx`
- Create: `cockpit/web/src/components/charts/GpuSparkline.tsx`
- Create: `cockpit/web/src/App.tsx`
- Create: `cockpit/web/src/main.tsx`
- Test: `cockpit/web/src/__tests__/shellAndModal.test.tsx`

**Interfaces:**
- Consumes: `src/api/{client,sse}.ts` (`Task 13`), `src/lib/{format,ringBuffer}.ts` et `useKeyboardShortcuts` (`Task 14`)
- Produces: `CockpitProvider`, `useCockpitState()`, `useTelemetryStream()`, `useJobStream(jobId: string | null)`, `AppShell`, `StatusBadge`, `ErrorActionBanner`, `ModalDialog`, `JobsDrawer`, `LogViewer`, `GpuSparkline`

**Couverture PRD:** §6.2, §6.3, `FR-ENV-05`, `FR-ENV-06` (badge `0 CU — Mode local strict` MVP), `FR-PLAY-05`, `NFR-MEM-02`, `Q20`, `RF-FE-03`, `RF-FE-04`, `RF-FE-05`, `RF-FE-06`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/shellAndModal.test.tsx`**

```ts
// 5 tests Vitest + Testing Library :
// - status_badge_always_renders_icon_and_text_label: teste ready, stale, missing, unavailable,
//   verify_failed, 0 CU, binary_stale, compute_ms_includes_io -> <svg aria-hidden="true"> + texte non vide (RF-FE-06).
// - modal_dialog_enforces_keyboard_focus_trap_and_restores_focus: role="dialog" + aria-modal="true",
//   Tab/Shift+Tab cyclique piégé, Esc ferme et restaure document.activeElement sur le déclencheur (RF-FE-05).
// - use_job_stream_closes_previous_sse_on_job_change_and_unmount: jobId "j1" -> "j2" -> unmount ->
//   close() appelé exactement 1 fois par flux + bandeau ambre "Reconnexion SSE..." en état degraded (RF-FE-03, RF-FE-04).
// - app_shell_renders_3_zones_locks_0cu_and_theme_toggle: topbar 48px avec "0 CU — Mode local strict",
//   verrous, rail 6 vues repliable (aria-expanded), régions aria-live="polite" et "assertive",
//   bascule data-theme="high-contrast" appelant PUT /api/v1/config.
// - error_action_banner_maps_k14_k15_codes_to_contextual_buttons: ERR_PREFLIGHT_VRAM cuda-ntt
//   (max_supported_n) vs cuda-cufft (switch_cuda_ntt), ERR_SLOW_FP64, ERR_BINARY_MISSING.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/shellAndModal.test.tsx
```
Expected: FAIL (composants absents).

- [ ] **Step 3: Implement shared hooks, 3-zone shell, modal, drawer, log viewer and `App.tsx`/`main.tsx`**

  - `useJobStream` utilise `LogRingBuffer(10_000)` et remplace atomiquement le `JobRecord` sur `job.snapshot` sans dupliquer les résultats déjà reçus.
  - `AppShell` prévoit un slot `colabBanner?: ReactNode` pour brancher `ColabTopbarBanner` en Phase 3 (`Task 31`) sans casser le MVP.

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/shellAndModal.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/hooks/ cockpit/web/src/components/ cockpit/web/src/App.tsx cockpit/web/src/main.tsx cockpit/web/src/__tests__/shellAndModal.test.tsx
git commit -m "feat(cockpit-web): implement 3-zone shell, SSE hooks, jobs drawer, accessible badges, and focus-trapped modal"
```

---

### Task 16: Vues MVP — Vue 1 (Dashboard `0 CU`), Vue 2 (Studio Duel & Parité) et Vue 5-MVP (Inspecteur `.fibc`/`.fibc.zst` & purge `exports/`)

**Files:**
- Create: `cockpit/web/src/views/DashboardView.tsx`
- Create: `cockpit/web/src/views/StudioView.tsx`
- Create: `cockpit/web/src/views/StudioResultsPanel.tsx`
- Create: `cockpit/web/src/views/FibcInspectorView.tsx`
- Modify: `cockpit/web/src/App.tsx` (raccordement Vues 1, 2 et 5-MVP)
- Test: `cockpit/web/src/__tests__/dashboardAndStudio.test.tsx`
- Test: `cockpit/web/src/__tests__/fibcInspector.test.tsx`

**Interfaces:**
- Consumes: routes MVP de `src/api/client.ts` (`Task 13`), validateurs/formatteurs (`Task 14`), `AppShell`/`StatusBadge`/`ErrorActionBanner`/`ModalDialog`/`LogViewer`/`GpuSparkline` (`Task 15`)
- Produces: `DashboardView`, `StudioView`, `StudioResultsPanel`, `FibcInspectorView`

**Couverture PRD:** `FR-ENV-01..07` (local), `FR-PLAY-01..06`, `FR-CONF-04`, `FR-HIST-04` (`exports/` MVP), `K02`, `K03`, `K08`, `K11`, `K14`, `Q14`, `Q15`, `Q21`, `Q24`, `AC-02..05`, `AC-10`, `RF-FE-01`, `RF-FE-08`.

- [ ] **Step 1: Write the failing tests in `dashboardAndStudio.test.tsx` and `fibcInspector.test.tsx`**

```ts
// dashboardAndStudio.test.tsx :
// - dashboard_shows_probing_skeleton_then_11_targets_stale_rebuild_and_zero_colab: affiche squelettes
//   pendant GET /api/v1/env, puis 11 cibles locales + TARGET_STALE + bouton "Reconstruire les cibles périmées"
//   -> POST /api/v1/builds ; 0 appel /api/v1/colab/*.
// - studio_preflight_blocks_cufft_in_list_and_requires_override_for_poly_py_1b: mode list grise
//   fibgpu:cuda-cufft (K02) ; poly:py sur 1000000000 exige override_warnings (K08, RF-FE-08).
// - studio_results_renders_parity_badges_sci_slider_and_truncated_decimal_preview: bannière "PARITÉ UNANIME",
//   badges compute_ms_includes_io / compute_ms == null / binary_stale, slider sci P=7->20 appelle POST /api/v1/fibc/sci,
//   decimal_preview tronqué à 500 chiffres avec bouton "Déplier tout", téléchargement par downloadWithTicket.
// fibcInspector.test.tsx :
// - fibc_inspector_paginates_multiframe_preserves_uint64_primes_and_gates_parity: flux 2 001 trames
//   (page_size=200) -> "Page 1/11" + filtre N, intégrité chaîne des 8 résidus > 2^62 (RF-FE-01),
//   slider sci 1..34, bouton "verify --parity" désactivé pour N=10000000000 (> 10^8),
//   purge exports/ confirmée via ModalDialog.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/dashboardAndStudio.test.tsx src/__tests__/fibcInspector.test.tsx
```
Expected: FAIL (vues absentes).

- [ ] **Step 3: Implement `DashboardView.tsx`, `StudioView.tsx`, `StudioResultsPanel.tsx`, `FibcInspectorView.tsx` and wire `App.tsx`**

  - Inclure les états vides guidés (§6.3 : « Lancer un duel 100M », « Inspecter `oracle.fibc` ») et les scénarios rapides Vue 1 (`FR-ENV-07`).

- [ ] **Step 4: Run test to verify it passes and build single-binary `embed_ui`**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test
npm --prefix cockpit/web run build
go -C cockpit build -tags embed_ui -trimpath -o build/cockpit.exe ./cmd/cockpit
```
*(Sous Linux/WSL2 : remplacer `build/cockpit.exe` par `build/cockpit`.)*
Expected: PASS (0 erreur TS, tous tests Vitest verts, `dist/` généré hors ligne, binaire Go mono-fichier compilé).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/views/ cockpit/web/src/App.tsx cockpit/web/src/__tests__/dashboardAndStudio.test.tsx cockpit/web/src/__tests__/fibcInspector.test.tsx
git commit -m "feat(cockpit-web): implement MVP Dashboard, Studio duel/parity, and streaming FIBC inspector views"
```

---

### Task 17: Suite E2E Smoke Playwright MVP (`0 CU` contre `cockpit --port 0 --no-open`)

**Files:**
- Create: `cockpit/web/playwright.config.ts`
- Create: `cockpit/web/e2e/smoke-mvp.spec.ts`

**Interfaces:**
- Consumes: binaire `cockpit` compilé `-tags embed_ui` (`Task 11` + `Task 16`), vecteurs versionnés `FibGPU/contracts/fib_94.fibc` et `FibPolyglotte/contracts/oracle.fibc`
- Produces: porte E2E automatisée `0 CU` pour la sortie Phase 1

**Couverture PRD:** §8.3 (couche 4), `NFR-PERF-01`, `NFR-OFF-01`, `SEC-NET-02`, `AC-02`, `AC-05`, `AC-08`, `RF-FE-02`, `RF-FE-07`.

- [ ] **Step 1: Write the E2E suite in `cockpit/web/e2e/smoke-mvp.spec.ts`**

```ts
// Harnais démarre cockpit(.exe) --port 0 --no-open, lit l'URL 127.0.0.1:<port> sur stdout,
// arrête proprement par SIGINT en afterAll (0 processus résiduel). 4 tests :
// - zero_external_network_and_no_token_in_url: 100 % des requêtes sur 127.0.0.1,
//   0 appel /api/v1/colab/*, 0 query param token, rendu interactif < 1,5 s (RF-FE-07).
// - dashboard_loads_local_targets_0cu: badge "0 CU — Mode local strict", matrice 3 modules,
//   bascule data-theme="high-contrast".
// - studio_runs_local_1000_duel_with_sse_and_parity: lance N=1000 sur >= 2 cibles locales prêtes,
//   attend "PARITÉ UNANIME" via SSE, vérifie que Space dans le champ N ne met pas les logs en pause (RF-FE-02).
// - fibc_inspector_reads_fib_94_and_oracle_multiframe: inspecte fib_94.fibc (n=94, bitlen=65, 8/8 résidus verts,
//   slider sci 7->15), puis oracle.fibc (2 001 trames, Page 1/11).
```

- [ ] **Step 2: Run Playwright test to verify harness wiring**

```powershell
npm --prefix cockpit/web run test:e2e -- e2e/smoke-mvp.spec.ts
```
Expected: FAIL avant création de `playwright.config.ts`.

- [ ] **Step 3: Implement `cockpit/web/playwright.config.ts` and finalize server spawn/teardown**

  - Configurer `baseURL` dynamique depuis le port éphémère (`--port 0`), `trace: "retain-on-failure"`, arrêt garanti du binaire en `afterAll`.

- [ ] **Step 4: Run Playwright MVP suite to verify it passes**

```powershell
npm --prefix cockpit/web run test:e2e -- e2e/smoke-mvp.spec.ts
```
Expected: PASS (4/4 tests verts, `0 CU`).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/playwright.config.ts cockpit/web/e2e/smoke-mvp.spec.ts
git commit -m "test(cockpit-web): add Playwright 0-CU MVP smoke E2E suite against cockpit --port 0"
```

#### Jalon de sortie Phase 1 — MVP Local (`0 CU`)

Avant d'entamer la Phase 2, vérifier les critères `AC-01..AC-06` et `AC-08..AC-10` :
- `go -C cockpit test -race -shuffle=on -count=1 ./...` (incluant `invariants_test.go`) vert.
- `npm --prefix cockpit/web run typecheck`, `test`, `build` et `e2e/smoke-mvp.spec.ts` verts.
- Duel local `100M`/`1B` multi-modules (`AC-03`), annulation `10B` Win + WSL2 sans orphelin `<= 6 s` (`AC-06`), inspection `F(10B)` `< 128 Mio` RSS (`AC-05`), `0 CU` (`AC-02`), zéro modification dans `FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `tests/` (`AC-01`).

---

## Phase 2 — V1 Expertise locale, Benchmarks et Conformité (0 CU)

### Task 18: Backend expertise `FibCPU` (calibration `~/.fibcalc_calibration.json`, profil isolé et `pprof`)

**Files:**
- Create: `cockpit/internal/adapters/fibcpu/calibration.go`
- Create: `cockpit/internal/api/handlers_fibcpu.go`
- Modify: `cockpit/internal/adapters/fibcpu/adapter.go` (support complet options `FR-CPU-01`, `--cpuprofile`/`--memprofile`, `calibration_profile: "isolated"`)
- Modify: `cockpit/internal/api/server.go` (enregistrement des 3 routes `/api/v1/fibcpu/*`)
- Test: `cockpit/internal/adapters/fibcpu/calibration_test.go`
- Test: `cockpit/internal/api/handlers_fibcpu_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/{config,proc,fibcapi,scheduler,api}`, exception constante lecture seule `SEC-FS-01` (`filepath.Join(home, ".fibcalc_calibration.json")`)
- Produces:
  - `type CalibrationProfile struct { ProfileVersion int; CPUModel string; NumCPU int; CPUHeuristicKey string; Confidence float64; Fresh bool; AgeHours float64; Thresholds map[string]int }`
  - `fibcpu.ReadHomeCalibration(maxAge time.Duration) (CalibrationProfile, error)`
  - `fibcpu.RunCalibration(ctx context.Context, mode string, isolated bool, jobID string, sink scheduler.EventSink) (config.TargetExecutionResult, error)`
  - Routes : `GET /api/v1/fibcpu/calibration`, `POST /api/v1/fibcpu/calibrate`, `GET /api/v1/fibcpu/profiles/{fileId}` `[ticket]`

**Couverture PRD:** `FR-CPU-01`, `FR-CPU-02`, `FR-CPU-03`, `FR-CPU-04`, `K05`, `K06`, `K07`, `SEC-FS-01`, `Q18`, `AC-11`, `RF-BE-09`.

- [ ] **Step 1: Write the failing tests in `calibration_test.go` and `handlers_fibcpu_test.go`**

```go
func TestReadHomeCalibrationParsesConfidenceAndFreshness(t *testing.T) {
    // Parse un fichier JSON v5 (profile_version=5, confidence=0.72, timestamp âge vs 168h) ->
    // Fresh=true puis false au-delà de 168h ; absent -> 404 ERR_NOT_FOUND.
}
func TestFibCPUAutoCalibrateIsolatedLeavesHomeProfileUntouched(t *testing.T) {
    // Lance RunCalibration(mode="auto", isolated=true) : vérifie les arguments exacts
    // `-auto-calibrate -n 0 -algo fast -q -profile-max-age 1ns -calibration-profile .cockpit-data/profiles/cal_<job_id>.json`
    // et affirme mtime + SHA-256 de ~/.fibcalc_calibration.json strictement inchangés (K07, AC-11, RF-BE-09).
}
func TestFibCPUProfilingAndTicketDownload(t *testing.T) {
    // Vérifie écriture --cpuprofile / --memprofile confinée dans .cockpit-data/profiles/ via os.Root
    // et téléchargement via ticket usage unique 30 s sur GET /api/v1/fibcpu/profiles/{fileId}.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/adapters/fibcpu ./internal/api
```
Expected: FAIL (`ReadHomeCalibration` / `RunCalibration` non définis).

- [ ] **Step 3: Implement `calibration.go`, extend `adapter.go`, add `handlers_fibcpu.go` and register routes**

  - Injecter un hook de répertoire home pour les tests sans modifier le vrai dossier utilisateur ; toujours passer `-n 0 -algo fast -q` avec `--auto-calibrate` (`K07`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/adapters/fibcpu ./internal/api
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/adapters/fibcpu/ cockpit/internal/api/handlers_fibcpu.go cockpit/internal/api/handlers_fibcpu_test.go cockpit/internal/api/server.go
git commit -m "feat(cockpit): add FibCPU calibration manager, isolated auto-calibrate, and pprof ticket endpoints"
```

---

### Task 19: Backend expertise `FibGPU` local (`0 CU`) et campagnes Benchmarks multi-paliers

**Files:**
- Create: `cockpit/internal/adapters/fibgpu/bench.go`
- Create: `cockpit/internal/scheduler/benchmark.go`
- Create: `cockpit/internal/api/handlers_benchmarks.go`
- Modify: `cockpit/internal/api/server.go` (enregistrement `POST /api/v1/benchmarks` et `GET /api/v1/jobs/{id}/report`)
- Test: `cockpit/internal/adapters/fibgpu/bench_test.go`
- Test: `cockpit/internal/scheduler/benchmark_test.go`
- Test: `cockpit/internal/api/handlers_benchmarks_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/{config,preflight,scheduler,store,api}`, `cockpit/internal/adapters/{fibcpu,fibgpu,fibpoly}`, `tests/runner.ReportRecorder`
- Produces:
  - `fibgpu.RunLocalBench(ctx context.Context, jobID string, scales []string, warmup, runs int, opts config.FibGPUOptions, sink scheduler.EventSink) (config.BenchmarkCampaignResult, string, error)` (retourne aussi le rapport d'audit texte LF sauvegardé dans `.cockpit-data/reports/`)
  - `scheduler.RunBenchmarkCampaign(ctx context.Context, jobID string, req BenchmarkRequest, exec TargetExecutor, sink EventSink) (config.BenchmarkCampaignResult, error)`
  - Routes : `POST /api/v1/benchmarks` (garde `SEC-CU-01`), `GET /api/v1/jobs/{id}/report` `[ticket]` (`?format=json|md|txt`)

**Couverture PRD:** `FR-GPU-01` (local), `FR-GPU-04`, `FR-GPU-05` (`--target local`), `FR-BENCH-01`, `FR-BENCH-02`, `FR-BENCH-03`, `K15`, `SEC-CU-01`, `Q01`, `Q12`, `AC-02`.

- [ ] **Step 1: Write the failing tests in `bench_test.go`, `benchmark_test.go`, `handlers_benchmarks_test.go`**

```go
func TestBenchmarkCampaignSerialAcquiresHeavyRamAndGPUMu(t *testing.T) {
    // Vérifie acquisition heavyRamMu + gpuLocalMu, warmup >= 0, runs >= 1, calcul exact
    // min/median/p95/max (compute_ms et wall_ms), émission SSE `bench.iteration`, persistance git_commit/git_dirty/binary_stale.
}
func TestFibGPULocalBenchParsesJSONAndAuditReport(t *testing.T) {
    // Parse sortie JSON v2 `fibgpu bench --target local` + écriture .cockpit-data/reports/{job_id}.{json,txt} ;
    // vérifie cu_delta == 0 et téléchargement via ticket sur GET /api/v1/jobs/{id}/report?format=txt.
}
func TestPostBenchmarksBlocksColabWithoutOptIn(t *testing.T) {
    // POST /api/v1/benchmarks avec cible Colab alors que colab_enabled=false -> 403 ERR_COLAB_DISABLED (Q12, AC-02).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/adapters/fibgpu ./internal/scheduler ./internal/api
```
Expected: FAIL (`RunLocalBench` / `RunBenchmarkCampaign` absents).

- [ ] **Step 3: Implement `fibgpu/bench.go`, `scheduler/benchmark.go` and `api/handlers_benchmarks.go`**

  - Enregistrer la campagne dans `store.SaveCampaign` et générer les rapports `.json`/`.md`/`.txt` dans `.cockpit-data/reports/`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/adapters/fibgpu ./internal/scheduler ./internal/api
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/adapters/fibgpu/bench.go cockpit/internal/adapters/fibgpu/bench_test.go cockpit/internal/scheduler/benchmark.go cockpit/internal/scheduler/benchmark_test.go cockpit/internal/api/handlers_benchmarks.go cockpit/internal/api/handlers_benchmarks_test.go cockpit/internal/api/server.go
git commit -m "feat(cockpit): add local FibGPU bench, multi-scale benchmark campaigns, and report download endpoint"
```

---

### Task 20: Backend expertise `FibPolyglotte` (`differentiel`, `echelle`, `bench --contre`, `git/refs`, `--nettoyer`)

**Files:**
- Create: `cockpit/internal/discovery/git.go`
- Create: `cockpit/internal/adapters/fibpoly/parsers.go`
- Create: `cockpit/internal/adapters/fibpoly/bench.go`
- Create: `cockpit/internal/adapters/fibpoly/testdata/bench_ab.txt`
- Create: `cockpit/internal/adapters/fibpoly/testdata/differentiel_out.txt`
- Create: `cockpit/internal/adapters/fibpoly/testdata/echelle_out.txt`
- Create: `cockpit/internal/api/handlers_fibpoly.go`
- Modify: `cockpit/internal/api/server.go` (enregistrement des 5 routes `git/refs` + `fibpoly/*`)
- Test: `cockpit/internal/discovery/git_test.go`
- Test: `cockpit/internal/adapters/fibpoly/parsers_test.go`
- Test: `cockpit/internal/api/handlers_fibpoly_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/{config,proc,preflight,scheduler,api}`
- Produces:
  - `discovery.ListGitRefs(ctx context.Context, repoRoot string) ([]GitRefEntry, error)` (`git for-each-ref` + 20 derniers commits, zéro arg utilisateur)
  - `discovery.VerifyGitCommit(ctx context.Context, repoRoot, ref string) (string, error)` (`preflight.ValidateGitRefSyntax` + `git rev-parse --verify --end-of-options <ref>^{commit}`)
  - `fibpoly.{RunDifferentiel,RunEchelle,RunBench,CleanRevisions}`
  - Routes : `GET /api/v1/git/refs`, `POST /api/v1/fibpoly/bench`, `POST /api/v1/fibpoly/differentiel`, `POST /api/v1/fibpoly/echelle`, `POST /api/v1/fibpoly/revisions/clean`

**Couverture PRD:** `FR-POLY-01`, `FR-POLY-02`, `FR-POLY-03`, `FR-POLY-04`, `K08`, `K09`, `K10`, `K11`, `SEC-VAL-01`, `SEC-FS-02`, `Q03`, `Q18`, `AC-07`, `RF-BE-07`, `RF-BE-08`.

- [ ] **Step 1: Write the failing tests in `git_test.go`, `parsers_test.go`, `handlers_fibpoly_test.go`**

```go
func TestDifferentielExit3MapsToSuiteFailed(t *testing.T) {
    // exit 3 de differentiel.ts -> ERR_SUITE_FAILED (pas ERR_MISMATCH, RF-BE-07, Q18).
}
func TestParseDifferentielGroupsFromFixture(t *testing.T) {
    // Parse testdata/differentiel_out.txt en groupes symétriques sans arbitre ;
    // sous Windows, rejette dimension "descripteurs" avec 422 ERR_USAGE (K09).
}
func TestEchelleConvertsScaleLabelsToDecimalIntegers(t *testing.T) {
    // Convertit ["1M","10M","100M","1B","10B"] en ["1000000",...,"10000000000"] (FR-POLY-03)
    // et parse testdata/echelle_out.txt (statuts PASS/FAIL, calcMs, wallMs).
}
func TestBenchABPairedEvenRoundingAndWallOnly(t *testing.T) {
    // Parse testdata/bench_ab.txt ; vérifie validation REF via VerifyGitCommit,
    // signalement arrondi pair (>= 2) si runs impair, et compute_ms=null (mesure wall-only, Q18).
}
func TestCleanRevisionsInvokesBenchNettoyerOnly(t *testing.T) {
    // Vérifie que CleanRevisions exécute exclusivement `node contracts/bench.ts --nettoyer` (aucun autre flag,
    // zéro suppression directe de .build/revisions, K10, AC-07, RF-BE-08).
}
func TestGitRefsAndInvalidRefRejection(t *testing.T) {
    // GET /api/v1/git/refs retourne branches/tags/20 commits ; POST bench avec "--evil" ou "a..b" -> 422.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/discovery ./internal/adapters/fibpoly ./internal/api
```
Expected: FAIL (fonctions absentes).

- [ ] **Step 3: Implement `git.go`, `parsers.go`, `bench.go`, fixtures `testdata/*.txt` and `handlers_fibpoly.go`**

  - Enregistrer des extraits réels fidèles des formats de sortie de `FibPolyglotte/contracts/{bench,differentiel,echelle}.ts` dans `testdata/*.txt`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/discovery ./internal/adapters/fibpoly ./internal/api
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/discovery/git.go cockpit/internal/discovery/git_test.go cockpit/internal/adapters/fibpoly/ cockpit/internal/api/handlers_fibpoly.go cockpit/internal/api/handlers_fibpoly_test.go cockpit/internal/api/server.go
git commit -m "feat(cockpit): add FibPolyglotte expert runners, real CLI fixtures, git refs, and safe --nettoyer cleanup"
```

---

### Task 21: Backend suites `tests/` (`0 CU`), identités algébriques croisées et labo `sci`

**Files:**
- Create: `cockpit/internal/adapters/suites/adapter.go`
- Create: `cockpit/internal/adapters/identities/adapter.go`
- Create: `cockpit/internal/api/handlers_conformance.go`
- Modify: `cockpit/internal/api/server.go` (enregistrement `POST /api/v1/suites/run` et `POST /api/v1/identities/check`)
- Test: `cockpit/internal/adapters/suites/adapter_test.go`
- Test: `cockpit/internal/adapters/identities/adapter_test.go`
- Test: `cockpit/internal/api/handlers_conformance_test.go`

**Interfaces:**
- Consumes: `tests/runner.{Tier*,ReportRow,ReportRecorder}`, `tests/fibc.{ReadBigInt,ValidateFrame,DefaultPrimes}`, `cockpit/internal/{config,proc,preflight,scheduler,fibcapi,api}`, `cockpit/internal/adapters/{fibcpu,fibgpu,fibpoly}`
- Produces:
  - `suites.RunSuite(ctx context.Context, jobID string, req SuiteRequest, sink scheduler.EventSink) (config.JobRecord, error)`
  - `identities.Check(ctx context.Context, jobID string, req IdentityRequest, sink scheduler.EventSink) (IdentityResult, error)`
  - Routes : `POST /api/v1/suites/run`, `POST /api/v1/identities/check`

**Couverture PRD:** `FR-CONF-01`, `FR-CONF-02`, `FR-CONF-03`, `Q16`, `Q17`, `AC-11`.

- [ ] **Step 1: Write the failing tests in `suites/adapter_test.go`, `identities/adapter_test.go`, `handlers_conformance_test.go`**

```go
func TestSuitesAdapterDecodesGoTestJSONAndReports(t *testing.T) {
    // Vérifie commande `go test -v -json -count=1` dans tests/ avec FIB_TEST_TIER, -short optionnel,
    // -run=<expr> validé, FIB_AUTO_BUILD=0, FIB_REPORT_PATH=.cockpit-data/reports/<job_id>.json ;
    // streame `suite.test` (run/pass/fail/skip) et acquiert heavyRamMu+gpuLocalMu sur high/extreme (Q16, AC-11).
}
func TestIdentitiesExactBigIntAndModularO1(t *testing.T) {
    // Vérifie recurrence, cassini, doubling_even/odd, divisibility :
    // exact *big.Int (fibc.ReadBigInt) si bitlen <= 65 536 ; modulaire O(1) RAM (DefaultPrimes[:] + Low64) au-delà ;
    // FibGPU > 10M force --export-bin dans .cockpit-data/tmp/ supprimé en defer, plafonné à 100M par défaut (1B opt-in, Q17).
}
func TestSciLabParityModeSci(t *testing.T) {
    // RunRequest format="sci" sur >= 2 cibles -> parity.mode == "sci", évalue unanimité ou divergent_groups (FR-CONF-03).
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/adapters/suites ./internal/adapters/identities ./internal/api
```
Expected: FAIL (paquets `suites` et `identities` absents).

- [ ] **Step 3: Implement `suites/adapter.go`, `identities/adapter.go` and `handlers_conformance.go`**

  - Valider la liste blanche des paquets `{"conformance", "highvalue", "fibc", "runner"}` et la validation stricte du tier via `preflight.ValidateTier`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/adapters/suites ./internal/adapters/identities ./internal/api
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/adapters/suites/ cockpit/internal/adapters/identities/ cockpit/internal/api/handlers_conformance.go cockpit/internal/api/handlers_conformance_test.go cockpit/internal/api/server.go
git commit -m "feat(cockpit): add tests/ suite runner (0 CU), cross-module algebraic identity checker, and sci lab parity"
```

---

### Task 22: Backend historique paginé/filtré et exports JSON/CSV/Markdown

**Files:**
- Create: `cockpit/internal/store/export.go`
- Create: `cockpit/internal/api/handlers_history.go`
- Modify: `cockpit/internal/api/server.go` (enregistrement `GET /api/v1/history` et `GET /api/v1/history/export`)
- Test: `cockpit/internal/store/export_test.go`
- Test: `cockpit/internal/api/handlers_history_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/store`, `tests/runner.{ReportRow,ReportRecorder}`, `cockpit/internal/api.{TicketStore}`
- Produces:
  - `store.ExportHistory(w io.Writer, jobs []config.JobRecord, format string) error` (`json`, `csv`, `md` aligné sur `ReportRecorder` / `FormatAuditText`)
  - Routes : `GET /api/v1/history` (`?kind=&target=&status=&min_n=&max_n=&from=&to=&colab_only=&cursor=&limit=50`, max `200`), `GET /api/v1/history/export` `[ticket]`

**Couverture PRD:** `FR-HIST-01`, `FR-HIST-02`, `FR-HIST-03`, `Q20`.

- [ ] **Step 1: Write the failing tests in `export_test.go` and `handlers_history_test.go`**

```go
func TestHistoryEndpointFiltersAndCursorPagination(t *testing.T) {
    // Crée 75 jobs variés -> GET /api/v1/history?limit=50 retourne 50 items + next_cursor,
    // page 2 retourne 25 items sans doublon ; rejette limit > 200 (422) ; filtre par kind/target/status/min_n/max_n/colab_only.
}
func TestHistoryExportJSONCSVMarkdownAndTicket(t *testing.T) {
    // Exporte en json, csv et md via ticket usage unique 30 s ; vérifie colonnes compatibles ReportRecorder
    // et rejet 422 pour format inconnu.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/store ./internal/api
```
Expected: FAIL (`ExportHistory` et handlers history absents).

- [ ] **Step 3: Implement `store/export.go`, `api/handlers_history.go` and wire `api/server.go`**

  - Réutiliser `runner.NewReportRecorder().WriteMarkdown(w)` pour l'export Markdown tabulaire tout en conservant les `uint64` en chaînes dans l'export JSON.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/store ./internal/api
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/store/export.go cockpit/internal/store/export_test.go cockpit/internal/api/handlers_history.go cockpit/internal/api/handlers_history_test.go cockpit/internal/api/server.go
git commit -m "feat(cockpit): add paginated filtered history API and JSON/CSV/Markdown ticket exports"
```

---

### Task 23: Vue 3A — Panneau expert `FibCPU` (tuning, calibration, indicateurs `O(1)` et `pprof`) + `ExpertsView`

**Files:**
- Create: `cockpit/web/src/views/ExpertsView.tsx`
- Create: `cockpit/web/src/views/FibCpuExpertView.tsx`
- Modify: `cockpit/web/src/App.tsx` (raccordement Vue 3 Experts)
- Test: `cockpit/web/src/__tests__/fibCpuExpert.test.tsx`

**Interfaces:**
- Consumes: `GET /api/v1/fibcpu/calibration`, `POST /api/v1/fibcpu/calibrate`, `POST /api/v1/runs`, `downloadWithTicket("/api/v1/fibcpu/profiles/...")` (`Task 13`, `Task 18`), `validateStrassenThreshold`/`validateMemoryLimit` (`Task 14`)
- Produces: `ExpertsView`, `FibCpuExpertView`

**Couverture PRD:** `FR-CPU-01`, `FR-CPU-02`, `FR-CPU-03`, `FR-CPU-04`, `K03`, `K05`, `K06`, `K07`, `Q04`, `Q18`, `AC-04`, `AC-11`, `RF-FE-08`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/fibCpuExpert.test.tsx`**

```ts
// 3 tests Vitest :
// - tuning_form_prevents_strassen_minus_1_and_formats_memory_limit: StrassenThreshold offre uniquement Auto (0)
//   ou entier >= 1 (K05) ; --memory-limit assemble entier + K/M/G/T et rejette 1.5 (K06, RF-FE-08) ;
//   fibcpu:gmp affiché uniquement si env.targets le contient (FR-CPU-04).
// - calibration_card_displays_confidence_freshness_and_safe_auto_calibrate: affiche profile_version=5,
//   cpu_heuristic_key, âge vs 168h, jauge confidence [0.0, 1.0] ; clic "Auto-calibrer (profil isolé)"
//   envoie { mode: "auto", calibration_profile: "isolated" } (K07).
// - o1_indicators_and_pprof_download_via_ticket: affiche GoldenRatioDeviation, DoublingSteps, Bits/s,
//   commande `go tool pprof` copiable et télécharge cpuprofile/memprofile par ticket.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/fibCpuExpert.test.tsx
```
Expected: FAIL (vues absentes).

- [ ] **Step 3: Implement `ExpertsView.tsx`, `FibCpuExpertView.tsx` and wire `App.tsx`**

  - `ExpertsView` gère les onglets `FibCPU`, `FibGPU Local`, `FibPolyglotte` (et ouvrira `FibGPU Colab (Opt-in)` dans `Task 31`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/fibCpuExpert.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/views/ExpertsView.tsx cockpit/web/src/views/FibCpuExpertView.tsx cockpit/web/src/App.tsx cockpit/web/src/__tests__/fibCpuExpert.test.tsx
git commit -m "feat(cockpit-web): implement FibCPU expert view (tuning, calibration manager, O(1) indicators, pprof)"
```

---

### Task 24: Vue 3B-Local — Panneau expert `FibGPU` `0 CU` (règles `D2`, `MaxRoeGauge`, OOM `K15` et `bench --target local`)

**Files:**
- Create: `cockpit/web/src/components/charts/MaxRoeGauge.tsx`
- Create: `cockpit/web/src/views/FibGpuLocalView.tsx`
- Modify: `cockpit/web/src/views/ExpertsView.tsx` (onglet `FibGPU Local`)
- Test: `cockpit/web/src/__tests__/fibGpuLocal.test.tsx`

**Interfaces:**
- Consumes: `POST /api/v1/preflight`, `POST /api/v1/runs`, `POST /api/v1/benchmarks`, `downloadWithTicket("/api/v1/jobs/{id}/report")` (`Task 13`, `Task 19`), `validateFibGpuD2` (`Task 14`), `ErrorActionBanner` (`Task 15`)
- Produces: `MaxRoeGauge`, `FibGpuLocalView`

**Couverture PRD:** `FR-GPU-01` (local), `FR-GPU-04`, `FR-GPU-05` (`--target local`), `K02`, `K12`, `K14`, `K15`, `Q01`, `AC-02`, `RF-FE-06`, `RF-FE-08`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/fibGpuLocal.test.tsx`**

```ts
// 4 tests Vitest :
// - d2_local_controls_enable_threads_only_for_flint_and_forbid_cufft_in_list: --threads uniquement cpu-flint,
//   --allow-slow-fp64 uniquement cuda-cufft, cuda-cufft désactivé sur list (K02), 0 option Colab (0 CU).
// - max_roe_gauge_renders_4_labeled_zones: teste 0.0472 ("Sûr < 0.15"), 0.22 ("Modéré 0.15–0.30"),
//   0.35 ("Alerte >= 0.30") et 0.42 ("Échec >= 0.40") avec texte + aria-valuenow (RF-FE-06).
// - oom_assistance_distinguishes_cuda_ntt_from_cuda_cufft: cuda-ntt max_supported_n="55000000000" ->
//   bouton "Appliquer N = 55 000 000 000" ; cuda-cufft sans max_supported_n -> "Basculer vers cuda-ntt" (K15, RF-FE-08).
// - local_bench_table_shows_percentiles_and_downloads_report_by_ticket: tableau min/median/p95/max,
//   cu_delta === 0, téléchargement rapport par ticket.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/fibGpuLocal.test.tsx
```
Expected: FAIL (`MaxRoeGauge` / `FibGpuLocalView` absents).

- [ ] **Step 3: Implement `MaxRoeGauge.tsx`, `FibGpuLocalView.tsx` and wire `ExpertsView.tsx`**

  - N'exposer que les flags vérifiés de `internal/cli/parse.go` (jamais `--export-dec`, `K12`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/fibGpuLocal.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/components/charts/MaxRoeGauge.tsx cockpit/web/src/views/FibGpuLocalView.tsx cockpit/web/src/views/ExpertsView.tsx cockpit/web/src/__tests__/fibGpuLocal.test.tsx
git commit -m "feat(cockpit-web): implement FibGPU Local 0-CU expert view, MaxRoeGauge, and K15 OOM guidance"
```

---

### Task 25: Vue 3C — Panneau expert `FibPolyglotte` (matrice 4 langages, `differentiel`, `echelle`, A/B `bench --contre` et `--nettoyer`)

**Files:**
- Create: `cockpit/web/src/views/FibPolyExpertView.tsx`
- Modify: `cockpit/web/src/views/ExpertsView.tsx` (onglet `FibPolyglotte`)
- Test: `cockpit/web/src/__tests__/fibPolyExpert.test.tsx`

**Interfaces:**
- Consumes: `GET /api/v1/git/refs`, `POST /api/v1/fibpoly/{bench,differentiel,echelle,revisions/clean}`, `POST /api/v1/runs` (`Task 13`, `Task 20`)
- Produces: `FibPolyExpertView`

**Couverture PRD:** `FR-POLY-01`, `FR-POLY-02`, `FR-POLY-03`, `FR-POLY-04`, `K08`, `K09`, `K10`, `K11`, `SEC-FS-02`, `Q18`, `AC-07`, `RF-FE-08`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/fibPolyExpert.test.tsx`**

```ts
// 3 tests Vitest :
// - differentiel_disables_descripteurs_on_windows_and_renders_symmetric_groups: env.host.os === "windows" ->
//   case "descripteurs" disabled avec explication (K09, RF-FE-08) ; groupes symétriques sans arbitre ;
//   exit 3 affiché comme ERR_SUITE_FAILED.
// - echelle_converts_selected_scales_and_displays_certification_badges: payload [go, rust] x [1M, 10M, 100M],
//   badges PASS/FAIL + calcMs/wallMs.
// - bench_ab_autocompletes_git_refs_warns_odd_runs_and_cleans_via_dedicated_endpoint: charge /api/v1/git/refs,
//   avertit sur runs impair (99 -> 100) et mesure wall-only ; clic "Nettoyer .build/revisions" appelle
//   exclusivement POST /api/v1/fibpoly/revisions/clean (K10, AC-07).
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/fibPolyExpert.test.tsx
```
Expected: FAIL (`FibPolyExpertView` absent).

- [ ] **Step 3: Implement `FibPolyExpertView.tsx` and wire `ExpertsView.tsx`**

  - Afficher l'avertissement `iterative`/`all > 200k` (`K11`) et `poly:py > 10M` (`K08`) et le badge `compute_ms_includes_io` sur `--list`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/fibPolyExpert.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/views/FibPolyExpertView.tsx cockpit/web/src/views/ExpertsView.tsx cockpit/web/src/__tests__/fibPolyExpert.test.tsx
git commit -m "feat(cockpit-web): implement FibPolyglotte expert view (matrix, differentiel, echelle, A/B bench, safe clean)"
```

---

### Task 26: Vue 4 (Laboratoire Benchmarks SVG hors ligne) et Vue 5-Complète (suites `tests/`, identités croisées, labo `sci`)

**Files:**
- Create: `cockpit/web/src/components/charts/LogLogChart.tsx`
- Create: `cockpit/web/src/components/charts/BoxBarChart.tsx`
- Create: `cockpit/web/src/views/BenchmarksView.tsx`
- Create: `cockpit/web/src/views/ConformanceView.tsx`
- Modify: `cockpit/web/src/App.tsx` (raccordement Vue 4 et Vue 5 complète englobant `FibcInspectorView`)
- Test: `cockpit/web/src/__tests__/benchmarksAndConformance.test.tsx`

**Interfaces:**
- Consumes: `POST /api/v1/benchmarks`, `POST /api/v1/suites/run`, `POST /api/v1/identities/check`, `POST /api/v1/runs`, `downloadWithTicket("/api/v1/jobs/{id}/report")` (`Task 13`, `Task 19`, `Task 21`), `FibcInspectorView` (`Task 16`)
- Produces: `LogLogChart`, `BoxBarChart`, `BenchmarksView`, `ConformanceView`

**Couverture PRD:** `FR-BENCH-01`, `FR-BENCH-02`, `FR-BENCH-03`, `FR-CONF-01`, `FR-CONF-02`, `FR-CONF-03`, `FR-CONF-04`, `Q16`, `Q17`, `Q24`, `AC-11`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/benchmarksAndConformance.test.tsx`**

```ts
// 4 tests Vitest :
// - log_log_chart_toggles_compute_vs_wall_and_marks_io_or_null_points: série avec compute_ms_includes_io: true
//   et compute_ms: null -> repère 1B CPU<->GPU, marqueur visuel d'avertissement, bascule compute_ms <-> wall_ms.
// - box_bar_chart_computes_ab_delta_percentage_between_two_campaigns: min/median/p95/max, RAM/VRAM,
//   delta % et facteur d'accélération entre 2 campagnes sur 1B.
// - conformance_suites_smoke_preset_streams_suite_test_and_downloads_reports: clic "Smoke rapide" ->
//   POST /api/v1/suites/run { tier: "standard", short: true }, affiche suite.test (pass/fail/skip) et
//   télécharge .json/.md par ticket (AC-11).
// - identities_and_sci_lab_enforce_fibgpu_cap_and_rounding_presets: plafond par défaut 100M (1B opt-in)
//   si FibGPU est sélectionné dans identités (Q17) ; presets half-to-even et report 9.999... dans le labo sci.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/benchmarksAndConformance.test.tsx
```
Expected: FAIL (composants absents).

- [ ] **Step 3: Implement `LogLogChart.tsx`, `BoxBarChart.tsx`, `BenchmarksView.tsx`, `ConformanceView.tsx` and update `App.tsx`**

  - Graphiques 100 % SVG inline (`<title>`, attributs ARIA, zéro CDN) avec palette d'accents modulaires (`--accent-cpu/poly/gpu`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/benchmarksAndConformance.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/components/charts/LogLogChart.tsx cockpit/web/src/components/charts/BoxBarChart.tsx cockpit/web/src/views/BenchmarksView.tsx cockpit/web/src/views/ConformanceView.tsx cockpit/web/src/App.tsx cockpit/web/src/__tests__/benchmarksAndConformance.test.tsx
git commit -m "feat(cockpit-web): implement offline SVG Benchmarks view and complete Conformance suite/identities/sci views"
```

---

### Task 27: Vue 6 (Historique paginé/filtré, re-run, comparaison, exports et stockage) + E2E Playwright V1 (`0 CU`)

**Files:**
- Create: `cockpit/web/src/views/HistoryView.tsx`
- Create: `cockpit/web/e2e/v1-workflows.spec.ts`
- Modify: `cockpit/web/src/App.tsx` (raccordement Vue 6)
- Test: `cockpit/web/src/__tests__/historyView.test.tsx`
- Test: `cockpit/web/e2e/v1-workflows.spec.ts`

**Interfaces:**
- Consumes: `GET /api/v1/history`, `GET /api/v1/jobs/{id}`, `downloadWithTicket("/api/v1/history/export?...")`, `GET /api/v1/storage`, `POST /api/v1/storage/purge` (`Task 13`, `Task 22`), `useCockpitState().replayInStudio`, `ModalDialog` (`Task 15`)
- Produces: `HistoryView`, suite E2E V1 (`0 CU`)

**Couverture PRD:** `FR-HIST-01`, `FR-HIST-02`, `FR-HIST-03`, `FR-HIST-04`, `Q20`, `AC-07`, `AC-11`.

- [ ] **Step 1: Write the failing tests in `historyView.test.tsx` and `e2e/v1-workflows.spec.ts`**

```ts
// historyView.test.tsx :
// - history_paginates_by_cursor_and_applies_filters: filtres kind/target/status/min_n/max_n/limit=50,
//   clic "Page suivante" avec cursor=next_cursor.
// - replay_in_studio_prefills_exact_run_request_and_compare_shows_2_records: "Rejouer dans le Studio"
//   transfère job.request vers Vue 2 ; cocher 2 lignes ouvre la comparaison côte à côte + commande CLI copiable.
// - history_exports_via_ticket_and_purges_storage_via_focus_trapped_modal: export JSON/CSV/MD via
//   downloadWithTicket ; purge logs/reports/exports/profiles via ModalDialog -> POST /api/v1/storage/purge.
// e2e/v1-workflows.spec.ts (0 CU contre cockpit --port 0 --no-open) :
// - parcourt Vue 3A/3B-Local/3C (StrassenThreshold sans -1, descripteurs grisé sur Windows),
//   lance "Smoke rapide" (standard + short) en Vue 5, retrouve le job dans Vue 6, 0 requête Colab.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/historyView.test.tsx
```
Expected: FAIL (`HistoryView` absent).

- [ ] **Step 3: Implement `HistoryView.tsx`, wire `App.tsx` and finalize `e2e/v1-workflows.spec.ts`**

  - Afficher l'état vide guidé si `runs.jsonl` est vide, permettre la consultation des logs archivés après redémarrage serveur (`GET /api/v1/jobs/{id}`).

- [ ] **Step 4: Run tests, rebuild `embed_ui` and run E2E V1**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test
npm --prefix cockpit/web run build
go -C cockpit build -tags embed_ui -trimpath -o build/cockpit.exe ./cmd/cockpit
npm --prefix cockpit/web run test:e2e -- e2e/v1-workflows.spec.ts
```
*(Sous Linux/WSL2 : `build/cockpit`.)*
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/views/HistoryView.tsx cockpit/web/src/App.tsx cockpit/web/src/__tests__/historyView.test.tsx cockpit/web/e2e/v1-workflows.spec.ts
git commit -m "feat(cockpit-web): implement History/Storage view and V1 0-CU Playwright E2E workflows"
```

#### Jalon de sortie Phase 2 — V1 Expertise locale, Benchmarks et Conformité (`0 CU`)

Avant d'entamer la Phase 3, vérifier les critères `AC-07` et `AC-11` ainsi que toute la porte de non-régression du monorepo :
- Nettoyage `.build/revisions` via `POST /api/v1/fibpoly/revisions/clean` (`bench.ts --nettoyer` seul) laisse `FibPolyglotte/node_modules/` intact sous Windows (`AC-07`).
- `POST /api/v1/suites/run` (`standard` + `short`) streame `suite.test` + téléchargement `.json`/`.md`, et `--auto-calibrate` en profil `isolated` laisse `~/.fibcalc_calibration.json` intact (`AC-11`).
- `0 CU` vérifié sur toutes les suites Vitest, Go et Playwright V1.

---

## Phase 3 — V2 Google Colab Opt-in et Analytique

### Task 28: Adaptateur Google Colab isolé, gouvernance budget `25`/`30 CU`, minuterie proxy `50 min` et routes `/api/v1/colab/*`

**Files:**
- Create: `cockpit/internal/colab/adapter.go`
- Create: `cockpit/internal/colab/budget.go`
- Create: `cockpit/internal/colab/session.go`
- Create: `cockpit/internal/api/handlers_colab.go`
- Modify: `cockpit/internal/scheduler/scheduler.go` (branchement `gpuColabMu` + grâce `30 s` `SessionGuard.Close()`)
- Modify: `cockpit/internal/telemetry/telemetry.go` (émission `colab.sessions` désactivée hors opt-in, cadence `>= 60 s`)
- Modify: `cockpit/internal/api/server.go` (remplacement des stubs `403` par les 6 routes `/api/v1/colab/*`)
- Test: `cockpit/internal/colab/adapter_test.go`
- Test: `cockpit/internal/api/handlers_colab_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/{config,proc,preflight,scheduler,store,telemetry,api}` (**zéro** appel à `tests/runner.RunRaw` ; `ErrColabForbidden` intact)
- Produces:
  - `colab.Service` (`Doctor(ctx, checkMCP bool)`, `Status(ctx)`, `Usage(ctx)`, `StopAll(ctx)`, `Run(ctx, jobID, req, sink)`, `Bench(ctx, jobID, req, sink)`)
  - `colab.BudgetGuard` (`Check(cumulatedCU, cuBalance float64, cfg config.ColabConfig, override bool) BudgetDecision`)
  - `colab.SessionMonitor` (suivi âge `--keep`, alerte `>= 3000 s` = `50 min`, orphelins `[?]`)
  - Routes : `GET /api/v1/colab/config`, `PUT /api/v1/colab/config`, `GET /api/v1/colab/doctor`, `GET /api/v1/colab/status`, `GET /api/v1/colab/usage`, `POST /api/v1/colab/stop-all`

**Couverture PRD:** `FR-ENV-06` (V2), `FR-GPU-01` (Colab), `FR-GPU-02`, `FR-GPU-03`, `FR-GPU-05` (`--target colab`), `K13`, `SEC-CU-01`, `SEC-FS-01`, `ADR-C04`, `Q01`, `Q12`, `Q25`, `AC-02`, `AC-12`, `RF-BE-10`.

- [ ] **Step 1: Write the failing tests in `colab/adapter_test.go` and `api/handlers_colab_test.go`**

```go
func TestColabGatesOptInExceptStopAll(t *testing.T) {
    // colab_enabled=false : GET /colab/{doctor,status,usage}, POST /runs (Colab) et POST /benchmarks (Colab)
    // renvoient 403 ERR_COLAB_DISABLED ; POST /api/v1/colab/stop-all reste autorisé (AC-02, AC-12).
}
func TestColabStopAllReturns409WithRemainingOnExit4(t *testing.T) {
    // Faux binaire fibgpu sortant exit 0 avec remaining=[] -> HTTP 200 ;
    // sortant exit 4 avec {"stopped":["s1"],"remaining":["s2"]} -> HTTP 409 avec ce JSON exact (RF-BE-10, AC-12).
}
func TestColabBudgetSoftBlock30CUAndOverride(t *testing.T) {
    // Cumul cu_delta = 26 CU -> warning jaune ; 30.5 CU sans budget_override_confirmed -> 422 ERR_COLAB_BUDGET ;
    // avec budget_override_confirmed=true -> autorisé ; cu_balance < 5 CU -> alerte solde bas (RF-BE-10, Q12).
}
func TestColabDetectsEXT024StderrOnExit0(t *testing.T) {
    // Faux fibgpu sortant exit 0 avec "No valid default credentials found" sur stderr ->
    // converti en ERR_COLAB_AUTH (K13, RF-BE-10).
}
func TestColabSessionProxy50MinWarningAndGrace30s(t *testing.T) {
    // Session --keep age_sec=3000 -> warning proxy < 60 min ; annulation applique grâce 30 s ;
    // --colab-config jamais accepté depuis une requête HTTP (SEC-FS-01) ; polling >= 60 s.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/colab ./internal/api
```
Expected: FAIL (paquet `internal/colab` inexistant).

- [ ] **Step 3: Implement `colab/{adapter,budget,session}.go`, `handlers_colab.go`, and integrate with `scheduler`, `telemetry`, `api`**

  - Invoquer exclusivement le binaire natif `FibGPU/build/fibgpu(.exe)` avec `--target colab` ou `colab <doctor|status|usage|stop-all --yes> --json` (sous `gpuColabMu` pour runs/bench, sans `heavyRamMu` ni `gpuLocalMu`).

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/colab ./internal/scheduler ./internal/telemetry ./internal/api
go -C cockpit test -shuffle=on -count=1 ./internal -run TestCockpitInvariants
```
Expected: PASS (l'invariant `ZeroCULocalPaths` reste vert car tout Colab est confiné à `internal/colab`).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/internal/colab/ cockpit/internal/api/handlers_colab.go cockpit/internal/api/handlers_colab_test.go cockpit/internal/scheduler/scheduler.go cockpit/internal/telemetry/telemetry.go cockpit/internal/api/server.go
git commit -m "feat(cockpit): add isolated opt-in Google Colab adapter, CU budget guard, proxy monitor, and stop-all route"
```

---

### Task 29: Store SQLite pur Go (`modernc.org/sqlite`, zéro CGO) et migration idempotente depuis `runs.jsonl`

**Files:**
- Create: `cockpit/internal/store/sqlite.go`
- Create: `cockpit/internal/store/migrate.go`
- Modify: `cockpit/go.mod` (ajout `modernc.org/sqlite`, zéro CGO)
- Modify: `cockpit/cmd/cockpit/main.go` (flag `--store jsonl|sqlite`, défaut `jsonl`)
- Test: `cockpit/internal/store/sqlite_test.go`

**Interfaces:**
- Consumes: `cockpit/internal/store.Store`, `JSONLStore` (`Task 4`)
- Produces:
  - `store.OpenSQLite(dbPath string) (*SQLiteStore, error)` (implémente 100 % `store.Store`, mode WAL, zéro CGO)
  - `store.MigrateJSONLToSQLite(dataDir string, dst *SQLiteStore) (imported int, skippedTruncated int, err error)`

**Couverture PRD:** §4.7, §10.1 (Phase 3), `ADR-C05`, `Q09`.

- [ ] **Step 1: Write the failing tests in `cockpit/internal/store/sqlite_test.go`**

```go
func TestSQLiteStoreConformsToStoreContract(t *testing.T) {
    // Exécute toute la matrice SaveJob/GetJob/QueryHistory (cursor+filtres)/Logs/Campaigns/Records/
    // CumulatedCUDelta/ReconcileInterrupted/StorageUsage/Purge sur SQLiteStore et vérifie compilation CGO_ENABLED=0.
}
func TestMigrateJSONLToSQLiteIsIdempotent(t *testing.T) {
    // Prépare runs.jsonl (3 jobs + 1 dernière ligne tronquée) + campaigns.jsonl ->
    // 1re migration importe 3 jobs et signale skippedTruncated=1 ; 2e migration importe 0 doublon.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/store -run "TestSQLite|TestMigrate"
```
Expected: FAIL (`OpenSQLite` / `MigrateJSONLToSQLite` absents).

- [ ] **Step 3: Add `modernc.org/sqlite` and implement `sqlite.go`, `migrate.go` and `--store` flag**

  - `INSERT OR IGNORE` sur clé primaire UUIDv7 pour l'idempotence ; jamais persister `decimal_preview`.

- [ ] **Step 4: Run test to verify it passes (with `CGO_ENABLED=0` and `-race`)**

```powershell
$env:CGO_ENABLED = "0"
go -C cockpit test -shuffle=on -count=1 ./internal/store
Remove-Item Env:CGO_ENABLED
go -C cockpit test -race -shuffle=on -count=1 ./internal/store ./cmd/cockpit
```
*(Sous Linux/WSL2 : `CGO_ENABLED=0 go -C cockpit test -shuffle=on -count=1 ./internal/store` puis `go -C cockpit test -race -shuffle=on -count=1 ./internal/store ./cmd/cockpit`.)*
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/go.mod cockpit/go.sum cockpit/internal/store/sqlite.go cockpit/internal/store/migrate.go cockpit/internal/store/sqlite_test.go cockpit/cmd/cockpit/main.go
git commit -m "feat(cockpit): add CGO-free modernc.org/sqlite store and idempotent JSONL migration"
```

---

### Task 30: Pont TypeScript lecture seule optionnel pour `FibPolyglotte` (`bench.ts` et `echelle.ts` uniquement)

**Files:**
- Create: `cockpit/tools/fibpoly_bridge.ts`
- Create: `cockpit/internal/adapters/fibpoly/tsbridge.go`
- Modify: `cockpit/internal/adapters/fibpoly/bench.go` (utilisation optionnelle du pont JSON structuré avec repli automatique sur les parseurs CLI V1)
- Test: `cockpit/internal/adapters/fibpoly/tsbridge_test.go`

**Interfaces:**
- Consumes: fonctions exportées de `FibPolyglotte/contracts/bench.ts` et `FibPolyglotte/contracts/echelle.ts` en lecture seule (aucune modification dans `FibPolyglotte/` ; `differentiel.ts` n'exporte aucun symbole et reste 100 % CLI), `cockpit/internal/proc`
- Produces:
  - `cockpit/tools/fibpoly_bridge.ts` (exécuté par `node` `>= 24.2`, sort du JSON structuré incluant valeurs brutes `StreamVerifier`/`evaluateRun` pour `echelle` et statistiques `bench`)
  - `fibpoly.RunViaTSBridge(ctx context.Context, kind string, args []string) ([]byte, error)` (repli transparent vers les parseurs CLI `Task 20` si Node `< 24.2` ou bridge désactivé)

**Couverture PRD:** §4.4, §9.1, §10.1 (Phase 3), `FR-POLY-03`, `Q03`.

- [ ] **Step 1: Write the failing test in `cockpit/internal/adapters/fibpoly/tsbridge_test.go`**

```go
func TestTSBridgeReadOnlyBenchAndEchelleFallback(t *testing.T) {
    // Vérifie que RunViaTSBridge accepte uniquement kind ∈ {"bench","echelle"}, rejette "differentiel" (ERR_USAGE),
    // parse la sortie JSON structurée d'un faux node, et bascule proprement vers le parseur CLI V1 si indisponible.
}
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
go -C cockpit test -shuffle=on -count=1 ./internal/adapters/fibpoly -run TestTSBridge
```
Expected: FAIL (`RunViaTSBridge` absent).

- [ ] **Step 3: Implement `cockpit/tools/fibpoly_bridge.ts` and `tsbridge.go`**

  - N'importer que des symboles en lecture seule depuis `../../FibPolyglotte/contracts/{bench,echelle}.ts` ; vérifier `tsc --noEmit` ; zéro écriture dans `FibPolyglotte/`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
go -C cockpit test -race -shuffle=on -count=1 ./internal/adapters/fibpoly
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/tools/fibpoly_bridge.ts cockpit/internal/adapters/fibpoly/tsbridge.go cockpit/internal/adapters/fibpoly/tsbridge_test.go cockpit/internal/adapters/fibpoly/bench.go
git commit -m "feat(cockpit): add optional read-only TypeScript bridge for FibPolyglotte bench.ts and echelle.ts"
```

---

### Task 31: Vue 3B-Colab (opt-in gouverné, `colab doctor`, budget `25`/`30 CU`, alerte proxy `50 min`, bandeau persistant et `stop-all`)

**Files:**
- Create: `cockpit/web/src/components/ColabTopbarBanner.tsx`
- Create: `cockpit/web/src/views/FibGpuColabView.tsx`
- Modify: `cockpit/web/src/components/AppShell.tsx` (rendu `ColabTopbarBanner` dès `colab_enabled === true` + accès permanent urgence `stop-all`)
- Modify: `cockpit/web/src/views/ExpertsView.tsx` (ajout onglet `FibGPU Colab (Opt-in)`)
- Test: `cockpit/web/src/__tests__/colabView.test.tsx`

**Interfaces:**
- Consumes: `GET`/`PUT /api/v1/colab/config`, `GET /api/v1/colab/{doctor,status,usage}`, `POST /api/v1/colab/stop-all`, `POST /api/v1/runs`, `POST /api/v1/benchmarks`, flux `colab.sessions` (`Task 13`, `Task 28`), `validateFibGpuD2` (`Task 14`), `ModalDialog` (`Task 15`)
- Produces: `ColabTopbarBanner`, `FibGpuColabView`

**Couverture PRD:** `FR-ENV-06` (V2), `FR-GPU-01` (Colab), `FR-GPU-02`, `FR-GPU-03`, `FR-GPU-04` (OOM Colab), `FR-GPU-05` (`--target colab`), `K13`, `SEC-CU-01`, `SEC-FS-01`, `Q01`, `Q12`, `AC-02`, `AC-12`, `RF-FE-05`, `RF-FE-07`.

- [ ] **Step 1: Write the failing tests in `cockpit/web/src/__tests__/colabView.test.tsx`**

```ts
// 6 tests Vitest :
// - colab_optin_off_makes_zero_colab_get_calls_but_keeps_emergency_stop_all_accessible: colab_enabled=false ->
//   0 appel GET /api/v1/colab/* ; bouton d'urgence stop-all reste déclenchable (RF-FE-07, AC-02).
// - colab_d2_case_sensitive_accelerators_l4_warning_and_no_colab_config_input: 6 accélérateurs exacts
//   cpu|T4|L4|A100|G4|H100 + VRAM/tarif CU/h, exige --allow-slow-fp64 sur T4/L4/G4 + cuda-cufft,
//   warning --high-mem sur L4, interdit --remote-build sur cpu-flint, 0 champ --colab-config (K13, SEC-FS-01).
// - colab_run_requires_focus_trapped_tariff_modal_setting_confirmed_cu_optin: clic "Lancer sur Colab" ouvre
//   ModalDialog (focus trap + tarif CU/h) et n'envoie confirmed_cu_optin: true qu'après confirmation (RF-FE-05).
// - budget_thresholds_25_warn_30_soft_block_and_low_balance_alert: cumul 26 CU -> alerte jaune ;
//   30.5 CU -> bloqué sans budget_override_confirmed (gère 422 ERR_COLAB_BUDGET) ; cu_balance < 5 -> alerte solde bas.
// - keep_session_proxy_timer_raises_warning_at_50_minutes: colab.sessions age_sec=3000 + orphan:true ->
//   alerte proxy < 60 min (aria-live="assertive") + badge [?] dans ColabTopbarBanner (AC-12).
// - stop_all_handles_200_and_409_remaining_sessions: 200 -> "0 session restante" ;
//   409 { stopped:["s1"], remaining:["s2"] } -> affiche explicitement "s2" restante.
```

- [ ] **Step 2: Run test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/colabView.test.tsx
```
Expected: FAIL (`ColabTopbarBanner` / `FibGpuColabView` absents).

- [ ] **Step 3: Implement `ColabTopbarBanner.tsx`, `FibGpuColabView.tsx` and wire `AppShell.tsx` and `ExpertsView.tsx`**

  - Rendre les 6 ou 7 checks colorés (avec icône + texte) de `colab doctor [--check-mcp] --json` et inclure le bouton de réinitialisation du cumul `cu_delta`.

- [ ] **Step 4: Run test to verify it passes**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test -- src/__tests__/colabView.test.tsx
```
Expected: PASS.

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/components/ColabTopbarBanner.tsx cockpit/web/src/views/FibGpuColabView.tsx cockpit/web/src/components/AppShell.tsx cockpit/web/src/views/ExpertsView.tsx cockpit/web/src/__tests__/colabView.test.tsx
git commit -m "feat(cockpit-web): implement opt-in Google Colab governance view, budget/proxy guards, and persistent stop-all banner"
```

---

### Task 32: Analytique comparée Local vs Colab (Vue 4) et suite E2E Playwright V2 (Colab simulé)

**Files:**
- Modify: `cockpit/web/src/views/BenchmarksView.tsx` (comparaison graphique Local RTX 5080 vs Colab `T4`/`L4`/`A100`/`G4`/`H100` avec `cu_delta` et ratio coût/temps)
- Modify: `cockpit/web/src/__tests__/benchmarksAndConformance.test.tsx` (ajout test comparatif Local vs Colab)
- Create: `cockpit/web/e2e/v2-colab-mock.spec.ts`

**Interfaces:**
- Consumes: `BenchmarkCampaignResult` (`cu_delta`, `target_id`), `LogLogChart`, `BoxBarChart` (`Task 26`), `FibGpuColabView` et `ColabTopbarBanner` (`Task 31`)
- Produces: vue analytique multi-matériel Local vs Colab et porte E2E V2 (0 vrai CU consommé)

**Couverture PRD:** §10.1 (Phase 3), `FR-BENCH-03`, `FR-GPU-03`, `AC-02`, `AC-12`, `RF-FE-05`.

- [ ] **Step 1: Write the failing Vitest and Playwright V2 tests**

```ts
// benchmarksAndConformance.test.tsx :
// - benchmarks_compares_local_rtx_vs_colab_accelerators_with_cu_delta: rend séries locales (0 CU)
//   et Colab (A100/L4/T4, cu_delta > 0) sur LogLogChart et tableau coût/temps.
// e2e/v2-colab-mock.spec.ts (page.route sur **/api/v1/colab/** et **/api/v1/runs) :
// - opt-in OFF -> 0 appel Colab -> activation opt-in -> modale tarifaire focus-trapped (Tab/Shift+Tab) ->
//   blocage 422 ERR_COLAB_BUDGET -> override budget_override_confirmed -> alerte proxy 50 min ->
//   stop-all (409 remaining puis 200).
```

- [ ] **Step 2: Run Vitest test to verify it fails**

```powershell
npm --prefix cockpit/web run test -- src/__tests__/benchmarksAndConformance.test.tsx
```
Expected: FAIL (nouveau test Local vs Colab rouge).

- [ ] **Step 3: Extend `BenchmarksView.tsx` and finalize `e2e/v2-colab-mock.spec.ts`**

  - Ajouter le filtre matériel (Local vs Colab) et la colonne `CU consommés` (`0.00 CU` vs `cu_delta`).

- [ ] **Step 4: Run full frontend + backend build and E2E V2 suite**

```powershell
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test
npm --prefix cockpit/web run build
go -C cockpit build -tags embed_ui -trimpath -o build/cockpit.exe ./cmd/cockpit
npm --prefix cockpit/web run test:e2e
```
*(Sous Linux/WSL2 : `build/cockpit`.)*
Expected: PASS (toutes les suites Vitest et Playwright `smoke-mvp`, `v1-workflows`, `v2-colab-mock` vertes).

- [ ] **Step 5: Commit**

```powershell
git add cockpit/web/src/views/BenchmarksView.tsx cockpit/web/src/__tests__/benchmarksAndConformance.test.tsx cockpit/web/e2e/v2-colab-mock.spec.ts
git commit -m "feat(cockpit-web): add Local vs Colab benchmark analytics and mocked V2 Colab Playwright E2E suite"
```

#### Jalon de sortie Phase 3 — V2 Google Colab Opt-in et Analytique

Vérifier `AC-12` (tests simulés CI + validation manuelle opt-in sur `A100 10B`) :
- Mode par défaut toujours `0 CU` (`AC-02`).
- Blocage `422 ERR_COLAB_BUDGET` à `30 CU` sans `budget_override_confirmed`, alerte proxy à `50 min`, `POST /api/v1/colab/stop-all` accepté même opt-in OFF (`409 {stopped, remaining}` sur exit `4`, `200` si `remaining == []`) et `0` orphelin `[?]`.
- `--store sqlite` valide sous `CGO_ENABLED=0` et migration idempotente depuis `runs.jsonl`.

---

## Matrice de traçabilité (100 % DashboardPRD.md vers Tâches)

### Exigences fonctionnelles (`FR-*`)

| ID PRD | Description synthétique | Tâches propriétaires |
|---|---|---|
| `FR-ENV-01` | Découverte non bloquante `0 CU` (`FIB_AUTO_BUILD=0`) | `Task 5`, `Task 10`, `Task 16` |
| `FR-ENV-02` | Matrice 11+1 cibles (`ready`/`stale`/`missing`/`unavailable`, `TARGET_STALE`) | `Task 5`, `Task 6`, `Task 10`, `Task 16` |
| `FR-ENV-03` | Sonde détaillée prérequis (Go/Rust/Node/Py `K09`/WSL/GPU/`zstd`/`oracle.fibc`/`gmp`) | `Task 5`, `Task 16` |
| `FR-ENV-04` | Actions build streamées SSE sous `buildMu` | `Task 5`, `Task 7`, `Task 10`, `Task 16` |
| `FR-ENV-05` | Télémétrie hôte/WSL/GPU sans CGO et sans contamination benchmark | `Task 8`, `Task 10`, `Task 15`, `Task 16` |
| `FR-ENV-06` | Indicateur `0 CU` (MVP) puis bandeau Colab persistant + `stop-all` (V2) | `Task 15`, `Task 28`, `Task 31` |
| `FR-ENV-07` | Synthèse 5 derniers runs, records `1M..10B` et scénarios rapides | `Task 4`, `Task 10`, `Task 16` |
| `FR-PLAY-01` | Modes `single` (`uint64`) et `list` (`<= 100 001` termes) | `Task 6`, `Task 14`, `Task 16` |
| `FR-PLAY-02` | Mode simple ou duel multi-cibles unifié | `Task 7`, `Task 10`, `Task 16` |
| `FR-PLAY-03` | Pré-vol et calculateur prédictif RAM/VRAM/avertissements | `Task 6`, `Task 10`, `Task 14`, `Task 16` |
| `FR-PLAY-04` | Options communes (`bin`/`sci`/`none`, précision `1..34`, timeout, export, cross-check) | `Task 9`, `Task 10`, `Task 16` |
| `FR-PLAY-05` | Suivi temps réel SSE, pause `Space`, annulation, relance | `Task 7`, `Task 10`, `Task 14`, `Task 15`, `Task 16` |
| `FR-PLAY-06` | Résultats, parité SHA-256/`sci`, preuve, slider `sci`, décimal `<= 65 536` bits, ticket | `Task 3`, `Task 7`, `Task 9`, `Task 10`, `Task 13`, `Task 16` |
| `FR-CPU-01` | Tuning complet `FibCPU` (`K05`/`K06`, `profile_max_age`, `isolated`, `--version`) | `Task 6`, `Task 14`, `Task 18`, `Task 23` |
| `FR-CPU-02` | Gestionnaire `~/.fibcalc_calibration.json` + `--calibrate`/`--auto-calibrate` isolé | `Task 18`, `Task 23` |
| `FR-CPU-03` | Indicateurs `O(1)` calculés côté cockpit + captures `pprof` par ticket | `Task 9`, `Task 18`, `Task 23` |
| `FR-CPU-04` | Détection dynamique `fibcpu:gmp` via `stderr` de `fibcalc --help` | `Task 1`, `Task 5`, `Task 23` |
| `FR-GPU-01` | Formulaire dynamique fidèle aux règles `D2` (local V1 + Colab V2) | `Task 6`, `Task 14`, `Task 19`, `Task 24`, `Task 28`, `Task 31` |
| `FR-GPU-02` | Gouvernance Google Colab opt-in (`doctor`, 6 accélérateurs, `--session`/`--keep`/`--remote-build`) | `Task 28`, `Task 31` |
| `FR-GPU-03` | Budget cumulatif `25`/`30 CU` + `cu_balance < 5 CU`, alerte proxy `50 min`, polling `>= 60 s` | `Task 6`, `Task 28`, `Task 31`, `Task 32` |
| `FR-GPU-04` | Jauge `max_roe` `[0, 0.40]` + assistance OOM différenciée `K15` | `Task 9`, `Task 15`, `Task 24`, `Task 31` |
| `FR-GPU-05` | `fibgpu bench` intégré (`--target local` V1, `--target colab` V2) + rapport `[ticket]` | `Task 19`, `Task 24`, `Task 28`, `Task 31` |
| `FR-POLY-01` | Matrice 4 langages (`go`/`rust`/`ts`/`py`), `--algo`, `--list`, `--time` | `Task 9`, `Task 20`, `Task 25` |
| `FR-POLY-02` | Console différentielle `differentiel.ts` (groupes symétriques, `K09`, `exit 3`) | `Task 9`, `Task 20`, `Task 25` |
| `FR-POLY-03` | Certification `echelle.ts` (`1M..10B` → décimal, badges, pont TS V2) | `Task 20`, `Task 25`, `Task 30` |
| `FR-POLY-04` | Banc A/B `bench.ts --contre REF`, `git/refs`, arrondi pair `wall`-only, `--nettoyer` | `Task 20`, `Task 25`, `Task 30` |
| `FR-BENCH-01` | Campagnes multi-modules par paliers (`1M..10B`, `warmup`, `runs`) | `Task 19`, `Task 26` |
| `FR-BENCH-02` | Exécution sérielle isolée (`heavyRamMu`+`gpuLocalMu`, git SHA, `binary_stale`) | `Task 7`, `Task 19`, `Task 26` |
| `FR-BENCH-03` | Visualisations log-log, barres `min`/`median`/`p95`/`max`, RAM/VRAM, A/B et Local vs Colab | `Task 26`, `Task 32` |
| `FR-CONF-01` | Lanceur suites `tests/` `0 CU` (`standard`/`high`/`extreme` + `-short`, `suite.test`, rapport) | `Task 6`, `Task 21`, `Task 26` |
| `FR-CONF-02` | Vérificateur d'identités algébriques croisées (`<= 65 536` exact / modulaire / `FibGPU` `tmp/`) | `Task 21`, `Task 26` |
| `FR-CONF-03` | Laboratoire `sci` `O(1)` (`parity.mode = "sci"`, presets *half-to-even* / `9.999…`) | `Task 3`, `Task 7`, `Task 21`, `Task 26` |
| `FR-CONF-04` | Inspecteur `.fibc`/`.fibc.zst` streaming `O(1)` RAM (`1 Gio`/`2 Gio`/`100 001`/pagination `200`, `verify`) | `Task 3`, `Task 9`, `Task 10`, `Task 16`, `Task 26` |
| `FR-HIST-01` | Journal paginé (`cursor` UUIDv7, `limit <= 200`) et filtrable | `Task 4`, `Task 22`, `Task 27` |
| `FR-HIST-02` | Détails + logs persistés après redémarrage, « Rejouer dans le Studio », comparaison 2 entrées | `Task 4`, `Task 10`, `Task 15`, `Task 22`, `Task 27` |
| `FR-HIST-03` | Exports JSON/CSV/Markdown par ticket + copie commande CLI | `Task 22`, `Task 27` |
| `FR-HIST-04` | Occupation disque `.cockpit-data/` et purge contrôlée (`exports/` dès MVP) | `Task 4`, `Task 10`, `Task 16`, `Task 27` |

### Exigences non fonctionnelles (`NFR-*`) et Sécurité (`SEC-*`)

| ID PRD | Couverture principale | Tâches propriétaires |
|---|---|---|
| `NFR-PERF-01` | Serveur `< 300 ms`, UI `< 1,5 s`, sonde `< 5 s` non bloquante | `Task 5`, `Task 11`, `Task 17` |
| `NFR-MEM-01` | Streaming `64 Kio`, RSS `< 128 Mio` sur `F(10B)`, plafonds `1 Gio`/`2 Gio`/`100 001` | `Task 3`, `Task 10` |
| `NFR-MEM-02` | `LimitedBuffer` `32 Kio`, serveur `4 096` lignes/`2 Mio`, UI `10 000` lignes | `Task 2`, `Task 4`, `Task 14`, `Task 15` |
| `NFR-REL-01` | Job Object Win + PGID POSIX/WSL2, shutdown `7 s`/`35 s`, réconciliation post-crash | `Task 2`, `Task 4`, `Task 7`, `Task 11` |
| `NFR-PORT-01` | Win11+WSL2 / Linux / macOS, télémétrie sans CGO, `cockpit.ps1` PS 5.1 ASCII, `cockpit.sh` | `Task 5`, `Task 8`, `Task 9`, `Task 11`, `Task 12` |
| `NFR-OFF-01` | 100 % hors ligne hors Colab, zéro CDN | `Task 11`, `Task 12`, `Task 17` |
| `SEC-NET-01` | Bind exclusif `127.0.0.1:<port>`, sans `--addr`/`--allow-remote`, timeouts `net/http` | `Task 10`, `Task 11` |
| `SEC-NET-02` | `Host`/`Origin`/`Sec-Fetch-Site`, CSP, `<meta name="cockpit-token">`, SSE `fetch`, tickets `30 s`, `--dev` | `Task 10`, `Task 12`, `Task 13`, `Task 17` |
| `SEC-EXEC-01` | Zéro injection shell (`exec.CommandContext` partout, invariant statique) | `Task 2`, `Task 5`, `Task 8`, `Task 11` |
| `SEC-VAL-01` | Listes blanches et grammaires (`TargetID`, `uint64`, `list_spec`, `--session`, `-run`, `REF`) | `Task 6`, `Task 14`, `Task 20` |
| `SEC-FS-01` | Confinement `os.Root`, rejet symlinks `Lstat`, `MultipartReader`, exception constante `~/.fibcalc_calibration.json`, pas de `--colab-config` libre | `Task 3`, `Task 10`, `Task 18`, `Task 28`, `Task 31` |
| `SEC-FS-02` | Purge `.build/revisions` exclusivement par `bench.ts --nettoyer` | `Task 11`, `Task 20`, `Task 25` |
| `SEC-CU-01` | Double barrière `0 CU` (`runs`, `benchmarks`, `GET /colab/*`, `stop-all` toujours permis) | `Task 6`, `Task 10`, `Task 11`, `Task 19`, `Task 28`, `Task 31` |
| `SEC-LOG-01` | Expurgation secrets (`X-Cockpit-Token`, `Bearer`, ADC, clés SSH) | `Task 2`, `Task 9`, `Task 10` |

### Registre des contraintes (`K01..K15`), ADR (`ADR-C01..C06`), Critères d'acceptation (`AC-01..AC-12`) et Décisions (`Q01..Q25`)

| Groupe | Cartographie exhaustive ID → Tâche(s) |
|---|---|
| **`K01..K15`** | `K01` → `Task 5, 9` · `K02` → `Task 6, 14, 16, 24` · `K03` → `Task 9, 16, 23` · `K04` → `Task 2, 11` · `K05` → `Task 6, 14, 18, 23` · `K06` → `Task 6, 14, 18, 23` · `K07` → `Task 9, 18, 23` · `K08` → `Task 6, 14, 16, 20, 25` · `K09` → `Task 5, 20, 25` · `K10` → `Task 11, 20, 25` · `K11` → `Task 6, 9, 14, 16, 20, 25` · `K12` → `Task 9, 24` · `K13` → `Task 6, 28, 31` · `K14` → `Task 5, 6, 9, 15, 16, 24` · `K15` → `Task 9, 15, 19, 24` |
| **`ADR-C01..C06`** | `ADR-C01` → `Task 1, 3, 12` · `ADR-C02` → `Task 10, 13` · `ADR-C03` → `Task 9` · `ADR-C04` → `Task 11, 28` · `ADR-C05` → `Task 4, 29` · `ADR-C06` → `Task 9` |
| **`AC-01..AC-12`** | `AC-01` → `Task 1, 11, 12` · `AC-02` → `Task 5, 6, 10, 16, 17, 19, 24, 28, 31, 32` · `AC-03` → `Task 9, 10, 16` · `AC-04` → `Task 6, 14, 16, 23` · `AC-05` → `Task 3, 9, 16, 17` · `AC-06` → `Task 2, 11` · `AC-07` → `Task 20, 25, 27` · `AC-08` → `Task 10, 12, 13, 17` · `AC-09` → `Task 2, 7, 10, 13, 14` · `AC-10` → `Task 3, 10, 16` · `AC-11` → `Task 18, 21, 23, 26, 27` · `AC-12` → `Task 28, 31, 32` |
| **`Q01..Q25`** | `Q01` → `Task 19, 24, 28, 31` · `Q02` → `Task 1, 5` · `Q03` → `Task 20, 30` · `Q04` → `Task 9, 23` · `Q05` → `Task 9` · `Q06` → `Task 2` · `Q07` → `Task 10, 13` · `Q08` → `Task 3` · `Q09` → `Task 4, 29` · `Q10` → `Task 7` · `Q11` → `Task 8` · `Q12` → `Task 6, 19, 28, 31` · `Q13` → `Task 3` · `Q14` → `Task 3, 16` · `Q15` → `Task 3, 4, 14, 16` · `Q16` → `Task 21, 26` · `Q17` → `Task 21, 26` · `Q18` → `Task 18, 20, 23, 25` · `Q19` → `Task 1, 11, 12` · `Q20` → `Task 4, 10, 13, 15, 22, 27` · `Q21` → `Task 5, 6, 16` · `Q22` → `Task 11` · `Q23` → `Task 1..32` *(jalons Phases 1–3 et `AC-01..AC-12`)* · `Q24` → `Task 1, 13, 14, 16, 26` · `Q25` → `Task 4, 7, 11, 28` |

---

## Porte de non-régression du monorepo

Obligatoire à chaque jalon de phase et avant toute fusion sur `main` (`AC-01`, zéro fichier modifié dans `FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `tests/`).

### Windows (PowerShell `5.1+`, une commande par ligne)

```powershell
git status --short
.\FibCPU\scripts\check.ps1
npm --prefix FibPolyglotte run check
.\FibGPU\scripts\check.ps1
.\scripts\test-consolidated.ps1 -Tier standard
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test
npm --prefix cockpit/web run build
go -C cockpit test -shuffle=on -count=1 ./...
go -C cockpit build -tags embed_ui -trimpath -o build/cockpit.exe ./cmd/cockpit
npm --prefix cockpit/web run test:e2e
```

*(Pour valider `-race` sous Windows sans `gcc`/`clang`, compléter par `wsl -e go -C /mnt/c/Github/Fibonacci/cockpit test -race -shuffle=on -count=1 ./...`.)*

### Linux / WSL2 (Bash)

```bash
git status --short
bash FibCPU/scripts/check.sh
npm --prefix FibPolyglotte run check
bash FibGPU/scripts/check.sh
bash scripts/test-consolidated.sh --tier standard
npm --prefix cockpit/web run typecheck
npm --prefix cockpit/web run test
npm --prefix cockpit/web run build
go -C cockpit test -race -shuffle=on -count=1 ./...
go -C cockpit build -tags embed_ui -trimpath -o build/cockpit ./cmd/cockpit
npm --prefix cockpit/web run test:e2e
```
