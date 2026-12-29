# Plan d'implémentation — Consolidation chirurgicale et vérification formelle du monorepo Fib

> **Pour les travailleurs agentiques :** SOUS-SKILL REQUIS : utiliser `superpowers:subagent-driven-development` (recommandé) ou `superpowers:executing-plans` pour exécuter ce plan tâche par tâche. Les étapes utilisent des cases à cocher (`- [ ]`) pour le suivi.

**Goal:** Exécuter en 15 tâches atomiques (`T1`..`T15`) les 4 phases de consolidation chirurgicale et de vérification formelle du monorepo `Fib` (réparation `HEAD`, durcissement `Cockpit`, coude mémoire NTT, contrats `error_code` et parité AST/SHA, dé-sédimentation `CPU/`, preuves SMT `Z3`, *property-based* `rapid`/`testing.F`, model checking `TLA+` `TLC` et 14/14 mutations) en couvrant 100 % des 76 exigences `EX-*` de `PRD.md`.

**Architecture:** Quatre modules Go 1.26.1 isolés en boîte noire (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) sans 5e module partagé ni `go.work`, gouvernés par des portes locales déterministes (`scripts/check.{ps1,sh}`, `scripts/verify_docs.go`, `scripts/verify_invariants.go`) et complétés par un dossier racine `formal/` (`Z3`, `TLA+`, harnais de mutations hors-working-tree) et 3 skills locaux `.agents/skills/verify-formal-*/SKILL.md`. Chaque frontière inter-modules repose sur un contrat structuré rétrocompatible (`error_code` JSON/`stderr`) vérifié mécaniquement par AST, tandis que `Cockpit/` conserve zéro dépendance tierce via `testing.F`.

**Tech Stack:** Go `1.26.1` (`GOTOOLCHAIN=local`, WinLibs MinGW64 `gcc` pour `-race`), Python `3.8–3.14` (`wsl_supervisor.py`), TypeScript (`Cockpit/web`), PowerShell 5.1 (ASCII 7-bit + LF), Bash (`Makefile`), `pgregory.net/rapid` (`CPU/` seul), `testing.F` (stdlib dans `Cockpit/`), `Z3` (`QF_BV` + `QF_FPBV`), `TLA+` `TLC` sur OpenJDK 21 (`tla2tools.jar`).

**Spec:** [PRD.md](PRD.md) `v1.2.0` (source de vérité une fois ses 33 décisions `Q-*` ratifiées, cf. PRD §6.3 ; code de référence `e4603dc`, identique à celui de `e232f6c`/`df946cc` ; 76 exigences `EX-*`, 14 mutations).

---

## Global Constraints

Toute tâche (`T1`..`T15`) hérite implicitement des contraintes non négociables suivantes (valeurs exactes de [PRD.md](PRD.md#2-contraintes-globales-global-constraints)) :

- **Toolchain Go :** `go 1.26.1` dans [CPU/go.mod](CPU/go.mod), [GPU/go.mod](GPU/go.mod), [Colab/go.mod](Colab/go.mod), [Cockpit/go.mod](Cockpit/go.mod) ; sur Windows natif (`go1.27.5`), imposer `$env:GOTOOLCHAIN = 'local'` (`GOTOOLCHAIN=local`).
- **Zéro dépendance tierce & `0` `go.sum` :** `GPU/`, `Colab/` et `Cockpit/` conservent strictement `0` dépendance tierce (`go list -m all` = 1 module), `0` directive `require`/`replace`/`tool` et `0` fichier `go.sum` dans toutes les phases (y compris `T6`, `T7`, `T13`). `CPU/` conserve un bilan net de `0` dépendance ajoutée en `T13` (`gopter` remplacé par `pgregory.net/rapid`).
- **Zéro CU / Zéro USD :** aucun script, test unitaire, fuzz ou vérifieur formel automatisé ne passe `--yes-spend-cu` ni `--yes-spend-usd` et n'émet d'appel facturable Colab/SSH.
- **Confinement `unsafe` :** `0` import `unsafe` en production dans `CPU/` et `Colab/` ; dans `GPU/`, confiné à [GPU/internal/sysinfo/probe_windows.go](GPU/internal/sysinfo/probe_windows.go) (3 procs Win32) ; dans `Cockpit/`, confiné à [Cockpit/internal/adapters/proc_windows.go](Cockpit/internal/adapters/proc_windows.go) (`procSetInformationJobObject` uniquement — `T3` utilise `syscall.GetExitCodeProcess` sans élargir l'allowlist).
- **Hygiène des commentaires & lint :** `0` `//nolint`/`#nosec` dans `GPU/`, `Colab/`, `Cockpit/` (`+ 0` `TODO`/`FIXME` dans `Colab`/`Cockpit`, `0` `#pragma` suppressif C++ dans `GPU/`) ; suppression en `T13` de l'unique `//nolint:gocritic` de [CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) (`:242`).
- **Encodage & PowerShell 5.1 :** tout fichier texte/Markdown/Go/Python/TLA+/SMT est en **UTF-8 sans BOM** avec fins de ligne **LF (`\n`) strictes** (`0` octet `0x0D`) ; tout script `.ps1` est en **7-bit ASCII pur**, avec `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, parsing numérique `InvariantCulture`, interdiction de `&&`, `||`, `$IsWindows`, `Set-Content -Encoding UTF8` et `-coverprofile=` (toujours `-coverprofile coverage.out` séparé par espace).
- **Planchers de couverture :** `CPU >= 90,0 %` ; `GPU > 90,0 %` strict (`internal/fibc >= 95,0 %`, `internal/oracle >= 95,0 %`) ; `Colab > 90,0 %` strict (`internal/budget >= 95,0 %`, `internal/remoteprobe >= 95,0 %`) ; `Cockpit > 90,0 %` strict (`internal/domain >= 95,0 %`, `internal/artifacts >= 95,0 %`, `internal/scheduler >= 95,0 %`).
- **DAG exacts (`arch_test.go`) :** baseline `CPU 24/49`, `GPU 11/13/4`, `Colab 9/10/5`, `Cockpit 10/22/2`. Seule transition autorisée : en **`T9` (Phase 3b)**, `CPU` passe à **`24/50`** (`+1` arête `internal/tui -> internal/fibc`), synchronisée dans le même commit dans [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md) et [CPU/docs/architecture/dependency-graph.md](CPU/docs/architecture/dependency-graph.md), ainsi que dans tout document vivant qui cite ce compteur (`CPU/README.md`, `CPU/docs/**` hors `adr/`, cf. `T9`).
- **Compatibilité plateformes & tags :** maintien intégral de `GOARCH=386` (`CPU/`), `-tags purego`, `-tags gmp`, Windows 11 natif (`-race` via WinLibs MinGW64 `gcc`, PowerShell 5.1, OpenJDK 21) et parité WSL2/Linux (`sh`).

---

## Review Focus

Les 5 classes d'entrées et modes de panne les plus susceptibles de mordre en exécution (chacune explicitement épinglée par au moins un test nommé dans sa tâche propriétaire) :

1. **Collision d'arrondi de décade dans `CPU/internal/fibc/scientific_words.go`** — `99_999_999` à `P = 7` doit produire `sci = "1.000000e+08"` avec `numDigits = 8` (calculé sur `exp10` *avant* retenue d'arrondi, pas `9`), et tout cas `formatDecadeStraddle` avec `!exactIn` doit basculer vers l'étage 2 binaire exact plutôt que de renvoyer un compte de chiffres tronqué. *(Épinglé dans `T9` : `TestFormatScientific_DecadeCarryAndExactMidpointFallback`.)*
2. **Course `Shutdown()` <-> `colabTouched` et troncature de grâce WSL (`35s` -> `5s`) sur `--provider ssh`** — si `Shutdown()` capture `hadColab = false` avant qu'une cible Colab en attente de verrou ne pose `s.colabTouched = true`, ou si `wsl_supervisor.py` conserve `GRACE_SECONDS = 5.0` sans marge Go `+3s`, une session Colab/SSH reste orpheline avant fin de `teardownTimeout = 30s`. *(Épinglé dans `T3` : `TestShutdownColabTouchedRaceInvokesOrphanStop` et `TestWSLSupervisorGraceSecondsAndOuterMargin`.)*
3. **Régression `TestCompactModeReachableAt100B` et sous-estimation `[10,49B ; 18,56B[` sous le coude mémoire NTT** — relever naïvement `nttBudgetKneeBytes` à `1536 MiB` en formule additive pousse `F(100B)` à `48,01 GiB > 48 GiB` et brise Compact ; laisser `868 MiB` sous-estime `F(18,55B)` (`18,49 < 19,48 GiB`). *(Épinglé dans `T4` : `TestEstimateMemoryUsage_NTTSegmentsAndMonotonicity`, `TestCompactModeReachableAt100B` et `TestNTTBudgetKneeAlignedWithBigfft`.)*
4. **Échappement hors `os.Root` (`CalibrationProfile`/`LeaseFile`), symlink intermédiaire WSL et fuite `FIBCALC_*`** — un chemin relatif/absolu (`../x`, `/tmp/leases.json`), un lien symbolique sur un composant parent de `/var/tmp/fibcockpit/<id>` ou une variable `FIBCALC_SEQUENCE=lucas` héritée de l'hôte peuvent écrire hors `dataDir` ou altérer silencieusement `fibcalc`. *(Épinglé dans `T2` : `TestValidateStateFileIDAndConfinedPaths`, `TestRunProcessSanitizesEnv` ; et dans `T3` : `TestWSLSupervisorRejectsIntermediateSymlinkAndReportsCleanupError`.)*
5. **Faux vert de mutation Phase 4, salissure du working tree ou violation silencieuse de `0` `go.sum` dans `Cockpit/` et parité AST `CPU`<->`GPU`** — une mutation tolérée à tort, une copie non nettoyée après échec, un `require` involontaire dans `Cockpit/go.mod` ou une dérive silencieuse sur `oracle`/`fibc` invalident la preuve. *(Épinglé dans `T7` : `verify_docs.go --self-test` Règle 7 ; `T13` : `ZeroThirdPartyDeps` sur `Cockpit/` ; `T15` : `formal/scripts/test-mutations.ps1` `14/14` + `git status --porcelain` vide.)*

---

## Carte des fichiers et ordre d'exécution

### Carte de propriété des fichiers par phase

| Zone / Phase | Tâches | Fichiers créés | Fichiers modifiés (principaux) | Fichiers supprimés |
| --- | --- | --- | --- | --- |
| **Phase 1a** — Liens & gouvernance | `T1` | — | [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), 6 `.md` `CPU/`, [GPU/README.md](GPU/README.md), [CPU/.golangci.yml](CPU/.golangci.yml), [CPU/scripts/tools.env](CPU/scripts/tools.env), [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) | — |
| **Phase 1b** — Durcissement `Cockpit` | `T2`, `T3` | — | `Cockpit/internal/{domain/validate,artifacts/artifacts,adapters/{exitnorm,verify,gpu,cpu,colab,proc,proc_windows,proc_unix,runner},discovery/discovery,scheduler/scheduler}.go`, [Cockpit/cmd/cockpit/main.go](Cockpit/cmd/cockpit/main.go), [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) | — |
| **Phase 1c** — Coude mémoire NTT | `T4` | — | [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go), [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go), [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go), [Colab/internal/remoteprobe/probe.go](Colab/internal/remoteprobe/probe.go), [Cockpit/internal/domain/index.go](Cockpit/internal/domain/index.go), [ADR-0017](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), prose active (`CPU/README.md`, `CPU/docs/{ARCH,PERFORMANCE}.md`, `SAD.md`) | — |
| **Phase 2a** — Contrat `error_code` | `T5` | — | [CPU/internal/apperrors/errors.go](CPU/internal/apperrors/errors.go), `CPU/internal/config/{validator,config}.go`, `CPU/internal/app/{app,calculate,crypto}.go`, [CPU/cmd/fibcalc/main.go](CPU/cmd/fibcalc/main.go), `GPU/internal/cli/{run,campaign}.go`, [GPU/internal/sysinfo/plan.go](GPU/internal/sysinfo/plan.go), [Colab/internal/orchestrator/exitnorm.go](Colab/internal/orchestrator/exitnorm.go), [Colab/internal/report/report.go](Colab/internal/report/report.go), [Colab/internal/cli/run.go](Colab/internal/cli/run.go), `Cockpit/internal/adapters/{exitnorm,cpu,gpu,colab,verify}.go` | — |
| **Phase 2b** — Invariants unifiés | `T6` | `scripts/verify_invariants.go` | `{CPU,GPU,Colab,Cockpit}/internal/invariants_test.go`, [scripts/check.ps1](scripts/check.ps1), [scripts/check.sh](scripts/check.sh), [.gitattributes](.gitattributes) | — |
| **Phase 2c** — Parité `CPU`<->`GPU` + Règle 7 | `T7` | — | [GPU/internal/oracle/ed25519.go](GPU/internal/oracle/ed25519.go), `{CPU,GPU}/internal/oracle/{compare,oracle,lucas}.go`, `{CPU,GPU}/internal/fibc/{merkle,sci61}.go`, [scripts/verify_docs.go](scripts/verify_docs.go), `scripts/check.{ps1,sh}`, mentions « 6/6 » de `README.md`/`SAD.md` | — |
| **Phase 3a** — Purge 3-produits | `T8` | — | `CPU/internal/fibonacci/{strategy,fft,doubling_framework,lucas,fft_test,fft_race_test}.go`, 6 fichiers commentaires, [ADR-0015](CPU/docs/adr/0015-perf-audit-2026-12-decisions.md) | — |
| **Phase 3b** — Notation scientifique `fibc` | `T9` | `CPU/internal/fibc/scientific_words.go`, `CPU/internal/fibc/scientific_words_test.go` | [CPU/internal/arch_test.go](CPU/internal/arch_test.go), `CPU/internal/{cli/{display,list,cert},tui/logs}.go`, [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md), [dependency-graph.md](CPU/docs/architecture/dependency-graph.md), autres documents vivants citant `24/49` (cf. `T9`) | `CPU/internal/bigfft/scientific{,_test}.go`, `CPU/internal/fibonacci/scientific.go`, `CPU/internal/orchestration/scientific.go` |
| **Phase 3c** — Calibration, `FFTThreshold`, `ctx`/NTT | `T10`, `T11` | — | `CPU/internal/calibration/{calibration,runner,strategy_complete,strategy_fast,profile,microbench}.go`, `CPU/internal/bigfft/{fft,fft_core,fft_cache}.go`, `CPU/internal/fibonacci/{strategy,fft,lucas,matrix_ops,matrix_framework,common}.go` | — |
| **Phase 4** — Formel, PBT & Skills | `T12`..`T15` | `formal/tools.env`, `formal/scripts/{bootstrap,verify-formal}.{ps1,sh}`, `formal/scripts/test-mutations.ps1`, `formal/smt/{gen_smt.go,ast_lock.json,*.smt2}`, `formal/tla/*.{tla,cfg}`, `CPU/internal/{fibc/merkle,fibonacci/memory/gc_control,bigfft/ntt_kernels}_rapid_test.go`, `Cockpit/internal/{adapters/exitnorm,scheduler/scheduler}_fuzz_test.go`, `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md` | [CPU/go.mod](CPU/go.mod), [CPU/go.sum](CPU/go.sum), [CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go), [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go), [Makefile](Makefile) | — |

### Ordre d'exécution et parallélisme autorisé

```mermaid
flowchart LR
    T1["T1 (1a)\nLiens HEAD"]
    T2["T2 (1b.1)\nCockpit err/root/env"]
    T3["T3 (1b.2)\nWSL/Job/Shutdown"]
    T4["T4 (1c)\nCoude NTT 1536 MiB"]

    T5["T5 (2a)\nerror_code 3 moteurs"]
    T6["T6 (2b)\nverify_invariants.go"]
    T7["T7 (2c)\nParite + Regle 7"]

    T8["T8 (3a)\nPurge 3-produits"]
    T9["T9 (3b)\nfibc/scientific_words\n(CPU 24/50)"]
    T10["T10 (3c.1)\nCalibration ABBA v6"]
    T11["T11 (3c.2)\nFFTThreshold + ctx/NTT"]

    T12["T12 (4.0+4.1)\nBootstrap + Z3 SMT"]
    T13["T13 (4.2)\nrapid CPU + fuzz Cockpit"]
    T14["T14 (4.3)\nTLA+ TLC"]
    T15["T15 (4.4)\nverify-formal + 14/14"]

    T1 --> T6
    T1 --> T7
    T2 --> T3
    T2 --> T5
    T3 --> T13
    T3 --> T14
    T4 --> T7
    T4 --> T11
    T4 --> T12
    T5 --> T7
    T5 --> T13
    T7 --> T9
    T8 --> T11
    T8 --> T13
    T10 --> T11
    T11 --> T12
    T12 --> T14
    T13 --> T14
    T12 --> T15
    T13 --> T15
    T14 --> T15
    T6 --> T15
```

- **Vagues parallélisables :** `{T1, T2, T4, T8, T10}` touchent des fichiers disjoints ; après `T1` et `T2`, `{T3, T5, T6}` sont parallélisables ; en Phase 4, `T12` et `T13` sont indépendants.
- **Séquencements stricts obligatoires :** `T1 -> T6/T7`, `T2 -> T3 -> T14`, `T2 + T4 -> T5 -> T7 -> T9`, `T4 + T8 + T10 -> T11 -> T12 -> T14 -> T15`, `T13 -> T14` (contrat GoDoc `GCController` consommé par `GCController.tla`).

---

## Tâches d'implémentation

### Task 1 (`T1`, Phase 1a) : Réparation `HEAD` (`e4603dc`) — 48 liens morts CI/Release et `errors.Join` dans `CPU`

**Exigences couvertes :** `EX-B1.1`, `EX-B1.2`, `EX-B1.3`
**Dépendances :** aucune (débloque `scripts/check.ps1 -RootOnly`, `T6`, `T7`).

**Files:**
- Modify: [README.md](README.md) (`:89-91`, `:182`, `:211-249`, `:489`)
- Modify: [Architecture/Solution Architecture Document - SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md) (47 lignes mentionnant `ci.yml`/`release.yml`)
- Modify: [CPU/CONTRIBUTING.md](CPU/CONTRIBUTING.md) (`:176`), [CPU/README.md](CPU/README.md) (`:381`), [CPU/docs/BUILD.md](CPU/docs/BUILD.md) (`:355`), [CPU/docs/PORTABILITY.md](CPU/docs/PORTABILITY.md) (`:22`), [CPU/docs/TESTING.md](CPU/docs/TESTING.md) (`:148`, `:504`, `:525`), [CPU/docs/algorithms/GMP.md](CPU/docs/algorithms/GMP.md) (`:190`)
- Modify: [GPU/README.md](GPU/README.md) (`:248`), [CPU/.golangci.yml](CPU/.golangci.yml) (`:70`), [CPU/scripts/tools.env](CPU/scripts/tools.env) (`:6`)
- Test/Modify: [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) (`:665` `checkMarkdownLinks` + `TestInvariantCheckersRejectViolations`)

**Interfaces:**
- Consumes: [scripts/verify_docs.go](scripts/verify_docs.go) Règle 5 ; `TestRepoInvariants/MarkdownLinksValid` (`CPU`/`Colab`/`Cockpit`) et `TestMarkdownLinksValid` (`GPU`).
- Produces: état racine `0` lien Markdown brisé (`verify_docs` 6/6 PASS) et agrégation complète `errors.Join` dans `checkMarkdownLinks` (consommée par `T6` et `T7`).

- [ ] **Étape 1 : Écrire le test en échec d'agrégation multi-liens dans `CPU/internal/invariants_test.go`**

Dans `TestInvariantCheckersRejectViolations` de [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go), ajouter un cas négatif synthétique contenant **2 liens brisés dans le même fichier** (`broken1.md` et `broken2.md`) et affirmer que `err.Error()` mentionne les deux cibles.

- [ ] **Étape 2 : Exécuter la baseline pour confirmer les échecs attendus**

```powershell
$env:GOTOOLCHAIN = 'local'
go run scripts/verify_docs.go
go test -C CPU ./internal -run "TestRepoInvariants/MarkdownLinksValid|TestInvariantCheckersRejectViolations"
go test -C GPU ./internal -run TestMarkdownLinksValid
```

Expected: FAIL — `verify_docs.go` Règle 5 signale 38 liens brisés (`README.md` + `SAD.md`), `CPU` signale le cas multi-liens et les liens `CPU/`, `GPU` signale 2 liens dans `GPU/README.md:248`.

- [ ] **Étape 3 : Corriger `checkMarkdownLinks` et purger/requalifier les 48 liens CI/Release**

1. Dans [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) (`:665`), accumuler toutes les erreurs par fichier dans un slice `errs` et retourner `errors.Join(errs...)` au lieu du `return` au premier lien brisé (`EX-B1.3`).
2. Retirer tous les liens Markdown relatifs vers `.github/workflows/{ci,release}.yml` dans les 9 fichiers Markdown (`README.md`, `SAD.md`, 6 `.md` de `CPU/`, `GPU/README.md`), requalifier la prose active vers les portes locales ([scripts/check.ps1](scripts/check.ps1), [scripts/check.sh](scripts/check.sh), [Makefile](Makefile), [scripts/test-interop.ps1](scripts/test-interop.ps1), [scripts/test-wasm-verifier.ps1](scripts/test-wasm-verifier.ps1)), et conserver les traces historiques (`SAD.md` §0.2/§8.2, `CPU/CHANGELOG.md`, `.gitignore`) en texte brut rétrospectif *(retiré dans `e4603dc`)* sans lien hypertexte (`EX-B1.1`, `EX-B1.2`).
3. Nettoyer les 2 commentaires hors Markdown : [CPU/.golangci.yml](CPU/.golangci.yml) (`:70`) et [CPU/scripts/tools.env](CPU/scripts/tools.env) (`:6`).

- [ ] **Étape 4 : Vérifier le retour au vert complet**

```powershell
$env:GOTOOLCHAIN = 'local'
git grep -E '\]\([^)]*\.github/workflows' -- '*.md'
if ($LASTEXITCODE -eq 0) { throw 'Lien mort .github/workflows restant' }
go run scripts/verify_docs.go; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts/verify_docs.go --self-test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU ./internal -run "TestRepoInvariants/MarkdownLinksValid|TestInvariantCheckersRejectViolations"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C GPU ./internal -run TestMarkdownLinksValid; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\check.ps1 -RootOnly; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: `git grep` vide (exit `1`), `verify_docs: PASS` (6/6), `self-test (6/6 negative cases): PASS`, tests `CPU`/`GPU` PASS, `scripts\check.ps1 -RootOnly` PASS.

- [ ] **Étape 5 : Commit**

```powershell
git add README.md "Architecture/Solution Architecture Document - SAD.md" CPU/CONTRIBUTING.md CPU/README.md CPU/docs/BUILD.md CPU/docs/PORTABILITY.md CPU/docs/TESTING.md CPU/docs/algorithms/GMP.md CPU/.golangci.yml CPU/scripts/tools.env CPU/internal/invariants_test.go GPU/README.md
git commit -m "docs: repair 48 broken workflow links after e4603dc and aggregate CPU link errors"
```

---

### Task 2 (`T2`, Phase 1b.1) : Durcissement `Cockpit` — codes d'erreur non-`OK`, signaux POSIX, confinement `os.Root` et sanitization `cmd.Env`

**Exigences couvertes :** `EX-B2.1`, `EX-B2.2`, `EX-B2.3`, `EX-B3.1`, `EX-B3.2`, `EX-B3.3`, `EX-B6.1`, `EX-B6.2`, `EX-B7.1`, `EX-B7.2`
**Dépendances :** aucune (parallélisable avec `T1`, `T4`, `T8`, `T10`).

**Files:**
- Modify: [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go), [Cockpit/internal/adapters/verify.go](Cockpit/internal/adapters/verify.go), [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go), [Cockpit/internal/adapters/gpu.go](Cockpit/internal/adapters/gpu.go), [Cockpit/internal/adapters/cpu.go](Cockpit/internal/adapters/cpu.go), [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go)
- Modify: [Cockpit/internal/domain/validate.go](Cockpit/internal/domain/validate.go), [Cockpit/internal/artifacts/artifacts.go](Cockpit/internal/artifacts/artifacts.go), [Cockpit/internal/discovery/discovery.go](Cockpit/internal/discovery/discovery.go) (`:447`, `:457`)
- Test: [Cockpit/internal/adapters/adapters_test.go](Cockpit/internal/adapters/adapters_test.go) (ajuster la fixture `ExecuteTarget` `:786` vers `"leases.json"`, en conservant `BuildFibCalcArgs`/`BuildFibColabArgs` purs), [Cockpit/internal/domain/domain_test.go](Cockpit/internal/domain/domain_test.go), [Cockpit/internal/artifacts/artifacts_test.go](Cockpit/internal/artifacts/artifacts_test.go), [Cockpit/internal/discovery/discovery_test.go](Cockpit/internal/discovery/discovery_test.go)

**Interfaces:**
- Consumes: `domain.ErrCode*`, `domain.ValidateArtifactID`, `domain.ProofVerifiedEndToEnd`, `domain.ProofCertConsistent` ([Cockpit/internal/domain/errors.go](Cockpit/internal/domain/errors.go), [validate.go](Cockpit/internal/domain/validate.go)).
- Produces:
  - `Cockpit/internal/adapters/exitnorm.go`: `NormalizeExitCode(engine string, exitCode int, ctxErr error, stderrText, jsonReason string) string`, `NormalizeFailureCode(engine string, exitCode int, ctxErr error, structuredCode, stderrText, jsonReason, fallbackCode string) string`, `stripWorkerProgressLines(stderr string) string`
  - `Cockpit/internal/domain/validate.go`: `ValidateStateFileID(field, id string) error`
  - `Cockpit/internal/artifacts/artifacts.go`: `(m *Manager) ProfilePath(id string) (string, error)`, `(m *Manager) LeasePath(id string) (string, error)`, `(m *Manager) ListLeasePaths() ([]string, error)`
  - `Cockpit/internal/adapters/proc.go`: `ProcessSpec.ExtraEnv []string`, `BuildSanitizedEnv(baseEnv, extraEnv []string) []string`

- [ ] **Étape 1 : Écrire les tests en échec couvrant les 4 familles de durcissement et le Review Focus #4**

1. Dans [Cockpit/internal/adapters/adapters_test.go](Cockpit/internal/adapters/adapters_test.go) :
   - `TestNormalizeExitCode_CtxPriorityAndSignals` : affirmer l'ordre à 5 paliers d'`EX-B2.1` : `exitCode=0` + `context.Canceled` -> `ERR_CANCELED`, `exitCode=0` + `context.DeadlineExceeded` -> `ERR_TIMEOUT`, `exitCode=3` + `context.Canceled` -> `ERR_VERIFY_FAILED`, `exitCode=2` (`gpu`/`colab`) + `context.DeadlineExceeded` -> `ERR_USAGE`, `137` + `out of memory` (avec ou sans `ctxErr`) -> `ERR_PREFLIGHT_RAM`, `130`/`143`/`137` (sans OOM) + `context.DeadlineExceeded` -> `ERR_TIMEOUT`, `130`/`143` sans `ctxErr` -> `ERR_CANCELED` sur `cpu`/`gpu`/`colab`, `137` nu sans `ctxErr` -> `ERR_RUNTIME_IO`, `exitCode=1` + `context.Canceled` -> `ERR_CANCELED` (code `1` d'un `Process.Kill` sous Windows).
   - `TestNormalizeExitCode_NoFalsePositives` : affirmer que `"[worker] phase=compute\nprotocol: native worker error"` ne renvoie PAS `ERR_BINARY_MISSING`, `"invalid parameter frame in program"` ne renvoie PAS `ERR_PREFLIGHT_RAM`, `"whitespace in /tmp/fibcolab-123"` ne renvoie PAS `ERR_PREFLIGHT_DISK`, `"author metadata"` ne renvoie PAS `ERR_AUTH_COLAB`.
   - `TestNormalizeExitCode_RealEngineSentinels` : table des messages réels des moteurs (liste d'`EX-B3.3`) -> code attendu, dont `"memory error: requested 1 bytes, available 0 bytes (limit: 0)"` (`cpu`, exit `4`) -> `ERR_PREFLIGHT_RAM` et `"colabcli: authentication or scopes invalid"` (`colab`, exit `4`) -> `ERR_AUTH_COLAB`.
   - `TestNormalizeFailureCode_NeverOK` : affirmer que `!raw.Verified` (`verifyWithFibTitan`), stdout vide (`verifyWithFibCalc`), `!raw.OK` (`colab`), JSON invalide (`planGPU`) retournent toujours `ErrorCode != domain.ErrCodeOK`.
   - `TestRunProcessSanitizesEnv` *(Review Focus #4)* : poser `t.Setenv("FIBCALC_SEQUENCE", "lucas")`, `t.Setenv("FIBTITAN_FOO", "1")`, `t.Setenv("FIBCOLAB_BAR", "1")`, `t.Setenv("UNRELATED_SECRET", "x")` ; affirmer que `BuildSanitizedEnv` purge les 4, injecte `GOTOOLCHAIN=local`, préserve `PATH`, `spec.ExtraEnv`, `FIBCOLAB_COLAB_BIN` et `FIBCOLAB_SSH_BIN`, et écarte les clés Windows commençant par `=`.
2. Dans [Cockpit/internal/domain/domain_test.go](Cockpit/internal/domain/domain_test.go) et [Cockpit/internal/artifacts/artifacts_test.go](Cockpit/internal/artifacts/artifacts_test.go) :
   - `TestValidateStateFileIDAndConfinedPaths` *(Review Focus #4)* : rejeter `../evil`, `/tmp/leases.json`, `C:\a\b`, `-flag` sur `CalibrationProfile` et `LeaseFile` ; accepter `ryzen9` et `leases.json` et prouver la résolution confinée dans `<dataDir>/profiles/ryzen9` et `<dataDir>/leases/leases.json` via `os.Root`.
   - `TestColabStopCoversEveryLeaseStore` (dans [adapters_test.go](Cockpit/internal/adapters/adapters_test.go)) : avec deux fichiers valides (`leases.json`, `team.json`) et un fichier temporaire `.leases-123.tmp` sous `<dataDir>/leases/`, `ColabStop(orphans)` ignore `.leases-123.tmp` et invoque `fibcolab stop --orphans` trois fois (magasin par défaut, puis `--lease-file` pour chacun des deux fichiers valides).
3. Dans [Cockpit/internal/discovery/discovery_test.go](Cockpit/internal/discovery/discovery_test.go) :
   - `TestDiscoverySanitizesEngineEnv` : vérifier que `discovery.go` retire `FIBCALC_*`/`FIBTITAN_*`/`FIBCOLAB_*` des probes et des builds sans appliquer l'allowlist (un `GOFLAGS` ou `CC` posé par `t.Setenv` reste transmis au build).

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C Cockpit -race ./internal/adapters ./internal/domain ./internal/artifacts ./internal/discovery -run "TestNormalizeExitCode_|TestNormalizeFailureCode_|TestRunProcessSanitizesEnv|TestValidateStateFileIDAndConfinedPaths|TestDiscoverySanitizesEngineEnv|TestColabStopCoversEveryLeaseStore"
```

Expected: FAIL (symboles manquants `NormalizeFailureCode`, `ValidateStateFileID`, `ProfilePath`, `LeasePath`, `BuildSanitizedEnv`, et échecs sur `ctxErr` / faux positifs).

- [ ] **Étape 3 : Implémenter les 4 durcissements selon les signatures de `PRD.md` §5.1**

1. [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) : appliquer l'ordre de priorité à 5 paliers d'`EX-B2.1` (`OK` -> verdicts déterministes `exit 3`, `exit 2` `gpu`/`colab`, `137` OOM -> `ctxErr` -> signaux sans `ctxErr` -> table du moteur), ajouter `NormalizeFailureCode` (`EX-B2.2`), `stripWorkerProgressLines` (`^\[worker\]\s+phase=`, `EX-B3.1`), branche unifiée `130`/`137`/`143` sur `cpu`/`gpu`/`colab` (`EX-B3.2`), et regex précompilées à frontières de mots pour `ERR_BINARY_MISSING`, `ERR_PREFLIGHT_DISK`, `ERR_PREFLIGHT_RAM`, `ERR_AUTH_COLAB` (`EX-B3.3`).
2. [Cockpit/internal/adapters/verify.go](Cockpit/internal/adapters/verify.go), [cpu.go](Cockpit/internal/adapters/cpu.go), [colab.go](Cockpit/internal/adapters/colab.go), [gpu.go](Cockpit/internal/adapters/gpu.go) : router tout échec (`verifyWithFibTitan` sur `!raw.Verified` avec `fallbackCode = domain.ErrCodeVerifyFailed`, `finalizeCPUResult`, `finalizeColabProbeResult`/`finalizeColabRunResult`/`ColabSessionUp`/`ColabStop` sur `!raw.OK` et `planGPU`/`executeGPU` avec `fallbackCode = domain.ErrCodeRuntimeIO`) par `NormalizeFailureCode` ; dans `verifyWithFibCalc` (`:285-293`), exiger `resp.Status == domain.ProofVerifiedEndToEnd || resp.Status == domain.ProofCertConsistent`, sinon `OK = false` et `ErrorCode = domain.ErrCodeVerifyFailed` (`EX-B2.2`, `EX-B2.3`).
3. [Cockpit/internal/domain/validate.go](Cockpit/internal/domain/validate.go) : implémenter `ValidateStateFileID(field, id string) error` sur `ValidateArtifactID` et l'appeler dans `validateCPUTargetSpec`, `validateCommonRemoteTargetOptions` et `ValidateColabSessionUpRequest` (`EX-B6.1`).
4. [Cockpit/internal/artifacts/artifacts.go](Cockpit/internal/artifacts/artifacts.go) : ouvrir `profilesRoot` (`<dataDir>/profiles`) et `leasesRoot` (`<dataDir>/leases`) via `os.Root`, les fermer dans `Close()`, exposer `(m *Manager) ProfilePath(id)`, `(m *Manager) LeasePath(id)` et `(m *Manager) ListLeasePaths()` (filtrant par `domain.ValidateArtifactID(name) == nil` pour exclure `.leases-*.tmp`) ; les résoudre dans `Runner` ([cpu.go](Cockpit/internal/adapters/cpu.go) `executeCPU` et [colab.go](Cockpit/internal/adapters/colab.go) `executeColab`/`ColabSessionUp`, sur une copie de `spec`/`req` + `toLinuxPathIfWindows` si `useWSL`, en laissant `BuildFibCalcArgs` et `BuildFibColabArgs` purs), mettre à jour la fixture `ExecuteTarget` de [adapters_test.go](Cockpit/internal/adapters/adapters_test.go) (`:786` -> `"leases.json"`, `EX-B6.2`), et faire invoquer `fibcolab stop --orphans` par `ColabStop` une fois pour le magasin par défaut puis une fois par chemin de `ListLeasePaths()` (`--lease-file`).
5. [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go) et [Cockpit/internal/discovery/discovery.go](Cockpit/internal/discovery/discovery.go) (`:447`, `:457`) : ajouter `ExtraEnv []string` et `BuildSanitizedEnv(baseEnv, extraEnv []string) []string` (allowlist explicite de `PRD.md` `EX-B7.1` pour `RunProcess`, exclusion insensible à la casse de `FIBCALC_*`/`FIBTITAN_*`/`FIBCOLAB_*`/`NO_COLOR`/`CLICOLOR_FORCE` sauf `FIBCOLAB_COLAB_BIN`/`FIBCOLAB_SSH_BIN`, injection `GOTOOLCHAIN=local` ; denylist seule dans `discovery.go`, `EX-B7.1`, `EX-B7.2`).

- [ ] **Étape 4 : Exécuter les tests et vérifier le DAG et la couverture `Cockpit/`**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C Cockpit -race ./internal/...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — tous les tests `Cockpit` verts, DAG `10/22/2` inchangé, `0` dépendance ajoutée.

- [ ] **Étape 5 : Commit**

```powershell
git add Cockpit/internal/adapters/exitnorm.go Cockpit/internal/adapters/verify.go Cockpit/internal/adapters/colab.go Cockpit/internal/adapters/gpu.go Cockpit/internal/adapters/cpu.go Cockpit/internal/adapters/proc.go Cockpit/internal/adapters/adapters_test.go Cockpit/internal/domain/validate.go Cockpit/internal/domain/domain_test.go Cockpit/internal/artifacts/artifacts.go Cockpit/internal/artifacts/artifacts_test.go Cockpit/internal/discovery/discovery.go Cockpit/internal/discovery/discovery_test.go
git commit -m "fix(cockpit): harden exit normalization, os.Root state files, and process env sanitization"
```

---

### Task 3 (`T3`, Phase 1b.2) : Supervision de processus (`wsl_supervisor.py`, Nested Job Objects Windows) et course `Shutdown()` <-> `colabTouched`

**Exigences couvertes :** `EX-B4.1`, `EX-B4.2`, `EX-B5.1`, `EX-B5.2`, `EX-B8.1`, `EX-B8.2`, `EX-B8.3`
**Dépendances :** `T2` (partage `proc.go`, `colab.go`).

**Files:**
- Create: `Cockpit/internal/adapters/proc_windows_test.go` (`//go:build windows`)
- Modify: [Cockpit/internal/adapters/embedded/wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py)
- Modify: [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go), [Cockpit/internal/adapters/proc_windows.go](Cockpit/internal/adapters/proc_windows.go), [Cockpit/internal/adapters/proc_unix.go](Cockpit/internal/adapters/proc_unix.go), [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go), [Cockpit/internal/adapters/runner.go](Cockpit/internal/adapters/runner.go) (`:490-511`)
- Modify: [Cockpit/cmd/cockpit/main.go](Cockpit/cmd/cockpit/main.go), [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`:313`, `:338`, `:568`)
- Test: [Cockpit/internal/adapters/adapters_test.go](Cockpit/internal/adapters/adapters_test.go), `Cockpit/internal/adapters/proc_windows_test.go`, [Cockpit/internal/scheduler/scheduler_test.go](Cockpit/internal/scheduler/scheduler_test.go)

**Interfaces:**
- Consumes: `BuildSanitizedEnv`, `NormalizeFailureCode` (`T2`), `domain.IsColabTarget` ([Cockpit/internal/domain/errors.go](Cockpit/internal/domain/errors.go)).
- Produces:
  - `wsl_supervisor.py` : `--grace-seconds <float>` (`[1.0, 120.0]`, défaut `5.0`, exit `2` hors bornes/NaN/Inf), `is_allowed_cleanup_path(path)` (`realpath` + `commonpath`), `safe_cleanup(dirs) -> (deleted, errors)` (JSON `{"deleted": bool, "errors": [str]}`, exit `1` si erreur).
  - `Cockpit/internal/adapters/proc.go` : `const DefaultWSLGracePeriod = 5 * time.Second`, `const WSLSupervisorOuterMargin = 3 * time.Second`, `BuildWSLSupervisedCommand(wslBin, targetBin string, targetArgs, cleanupDirs []string, gracePeriod time.Duration) (bin string, args []string)`.
  - `Cockpit/internal/adapters/proc_windows.go` & `proc_unix.go` : `InitProcessSupervision() error` (idempotent via `sync.Once`, sans fermeture du handle racine `KILL_ON_JOB_CLOSE`), `newPreallocatedJobObject() (*localJob, error)`, `(j *localJob) attach(pid int) error`.
  - `Cockpit/internal/adapters/runner.go` : `deleteWSLCheckpoint(ctx context.Context, id string) (deleted bool, err error)`.
  - `Cockpit/internal/scheduler/scheduler.go` : `(s *Scheduler) hasActiveColabTargetLocked() bool`, `Shutdown(ctx context.Context) error` sans perte de `ColabStop(orphans)`.

- [ ] **Étape 1 : Écrire les tests en échec (Review Focus #2 et #4 + Nested Job Object)**

1. Dans [Cockpit/internal/adapters/adapters_test.go](Cockpit/internal/adapters/adapters_test.go) :
   - `TestWSLSupervisorGraceSecondsAndOuterMargin` *(Review Focus #2)* : affirmer que `BuildWSLSupervisedCommand(..., 35*time.Second)` émet `"--grace-seconds", "35.0"` avant `--` (`"5.0"` si `<= 0`, `"1.0"` pour `500*time.Millisecond`, `"120.0"` pour `200*time.Second`), et vérifier par exécution réelle du script (`wsl.exe -e /usr/bin/python3 -I` sous Windows, `python3` sous Linux ; `t.Skip` motivé si aucun lanceur n'est disponible) sur [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) le rejet exit `2` pour `--grace-seconds 0.5`, `121`, `nan`, `inf`.
   - `TestWSLSupervisorRejectsIntermediateSymlinkAndReportsCleanupError` *(Review Focus #4)* : via le même lanceur Python, tester `is_allowed_cleanup_path` sur un chemin à symlink intermédiaire (`False`), `safe_cleanup` sur un chemin déjà absent (`deleted == False`, `errors == []`, exit `0` -> `deleteWSLCheckpoint` retourne `(false, nil)` préservant `ErrNotFound`), et `safe_cleanup` sur une erreur `OSError` simulée (`deleted == False`, `errors` non vide, exit `1` -> `deleteWSLCheckpoint` propage l'erreur).
2. Créer `Cockpit/internal/adapters/proc_windows_test.go` (`//go:build windows`) :
   - `TestWindowsNestedJobObjectKillsGrandchild` : appeler `InitProcessSupervision()` (sans jamais fermer le handle du Job Object racine, ce qui tuerait `go test` lui-même), créer `newPreallocatedJobObject()`, lancer un enfant qui, après `attach`, crée un petit-enfant dormant (fenêtre résiduelle d'`EX-B8.2`), tuer/fermer le Job Object enfant et vérifier que le petit-enfant termine dans les 2 s (`0` nouveau `unsafe` — vérifier `NoUnsafeImports`).
3. Dans [Cockpit/internal/scheduler/scheduler_test.go](Cockpit/internal/scheduler/scheduler_test.go) :
   - `TestShutdownColabTouchedRaceInvokesOrphanStop` *(Review Focus #2)* : bloquer une cible Colab juste avant `colabTouched = true` (barrière dans `fakeExecutor`/lock), déclencher `Shutdown(shortCtx)` qui expire avant `wg.Wait()`, libérer la cible pour poser `colabTouched = true`, et affirmer que `ColabStop(orphans)` est **obligatoirement** invoqué.

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C Cockpit -race ./internal/adapters ./internal/scheduler -run "TestWSLSupervisor|TestWindowsNestedJobObject|TestShutdownColabTouchedRace"
```

Expected: FAIL (signatures absentes, `Shutdown` saute `ColabStop`).

- [ ] **Étape 3 : Implémenter la supervision WSL, Windows Nested Job Objects et le correctif `Shutdown()`**

1. [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) : ajouter `--grace-seconds` borné `[1.0, 120.0]` (`math.isfinite`, `EX-B4.1`) ; durcir `is_allowed_cleanup_path` et `list_wsl_checkpoints` (rejet `..`, vérification `not os.path.islink` sur `/var/tmp/fibcockpit` et chaque composant intermédiaire, `os.path.realpath` + `os.path.commonpath`, `EX-B5.1`) ; retirer `ignore_errors=True` de `safe_cleanup`, capturer `OSError`, ne poser `deleted = True` que si `norm` existait avant `rmtree` et n'existe plus après, retourner `(deleted, errors)`, émettre JSON `{"deleted": deleted, "errors": errors}` et exit `1` sur erreur (`0` sinon, `EX-B5.2`).
2. [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go), [colab.go](Cockpit/internal/adapters/colab.go), [runner.go](Cockpit/internal/adapters/runner.go) : ajouter `DefaultWSLGracePeriod = 5 * time.Second`, `WSLSupervisorOuterMargin = 3 * time.Second`, `gracePeriod` (borné à `[1s, 120s]`) à `BuildWSLSupervisedCommand`, `outerGrace = innerGrace + WSLSupervisorOuterMargin` dans `awaitProcessWithCancel` (`38s` pour `ColabGracePeriod = 35s`, `EX-B4.2`), et dans `deleteWSLCheckpoint` retourner `(false, nil)` sur `{"deleted": false, "errors": []}` et propager une erreur sur `exit != 0` ou `len(res.Errors) > 0` (`EX-B5.2`).
3. [Cockpit/internal/adapters/proc_windows.go](Cockpit/internal/adapters/proc_windows.go), [proc_unix.go](Cockpit/internal/adapters/proc_unix.go), [Cockpit/cmd/cockpit/main.go](Cockpit/cmd/cockpit/main.go) : implémenter `InitProcessSupervision() error` idempotent (`sync.Once`, Job Object racine `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` attaché à `syscall.GetCurrentProcess()` sans jamais fermer ce handle du vivant du processus ; appelé au démarrage dans `main.go`, échec journalisé et non fatal, `EX-B8.1`), pré-allouer `newPreallocatedJobObject()` avant `cmd.Start()`, attacher immédiatement après `cmd.Start()` en ouvrant le handle avec `PROCESS_SET_QUOTA | PROCESS_TERMINATE | PROCESS_QUERY_LIMITED_INFORMATION` (`0x1101`) et contrôle `syscall.GetExitCodeProcess == STILL_ACTIVE` (**0 nouveau `unsafe`**), journaliser tout échec, et couvrir `ProcessModeWSLSupervised` et `ProcessModeColabCooperative` sans `TerminateJobObject` prématuré (`EX-B8.2`).
4. [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`:313`, `:338`, `:568`) : sous `s.mu` dans `Shutdown()`, calculer `hadColab := s.colabTouched || s.hasActiveColabTargetLocked()` avant `cancels`, puis relire `hadColab = hadColab || s.colabTouched` sous `s.mu` après le `select` (`<-done` / `<-ctx.Done()`) juste avant `ColabStop(orphans)` (`EX-B8.3`).

- [ ] **Étape 4 : Vérifier les tests, `NoUnsafeImports` et la porte `Cockpit/`**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C Cockpit -race ./internal/... ./cmd/...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit ./internal -count=1 -run TestRepoInvariants/NoUnsafeImports; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — y compris `TestWindowsNestedJobObjectKillsGrandchild`, `TestShutdownColabTouchedRaceInvokesOrphanStop` et `NoUnsafeImports` (toujours `procSetInformationJobObject` uniquement).

- [ ] **Étape 5 : Commit**

```powershell
git add Cockpit/internal/adapters/embedded/wsl_supervisor.py Cockpit/internal/adapters/proc.go Cockpit/internal/adapters/proc_windows.go Cockpit/internal/adapters/proc_unix.go Cockpit/internal/adapters/proc_windows_test.go Cockpit/internal/adapters/colab.go Cockpit/internal/adapters/runner.go Cockpit/internal/adapters/adapters_test.go Cockpit/cmd/cockpit/main.go Cockpit/internal/scheduler/scheduler.go Cockpit/internal/scheduler/scheduler_test.go
git commit -m "fix(cockpit): harden WSL supervisor grace/cleanup, Windows nested job objects, and Shutdown colab race"
```

---

### Task 4 (`T4`, Phase 1c) : Alignement du coude mémoire NTT (`1536 MiB` sur `CPU`, `Colab`, `Cockpit` <-> `ntt_3p64.go`)

**Exigences couvertes :** `EX-C1.1`, `EX-C1.2`, `EX-C1.3`
**Dépendances :** aucune (parallélisable avec `T1`, `T2`, `T8`, `T10`).

**Files:**
- Modify: [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go) (`:79`, `:143-163`), [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go) (`:19-20`)
- Modify: [Colab/internal/remoteprobe/probe.go](Colab/internal/remoteprobe/probe.go) (`:63`, `:321-336` `EstimateCPUMemoryBytes`), [Cockpit/internal/domain/index.go](Cockpit/internal/domain/index.go) (`:203` `EstimateCPURAMBytes`)
- Modify: [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) (`D4`), [CPU/README.md](CPU/README.md) (`:125`), [CPU/docs/ARCH.md](CPU/docs/ARCH.md) (`:410`), [CPU/docs/PERFORMANCE.md](CPU/docs/PERFORMANCE.md) (`:404-406`), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md) (`:961`, `:1862`)
- Test: [CPU/internal/fibonacci/memory/budget_test.go](CPU/internal/fibonacci/memory/budget_test.go), [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go), [Colab/internal/remoteprobe/probe_test.go](Colab/internal/remoteprobe/probe_test.go), [Cockpit/internal/domain/domain_test.go](Cockpit/internal/domain/domain_test.go)

**Interfaces:**
- Consumes: `defaultNTTThresholdWords = 192 << 20` ([CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go)).
- Produces:
  - `CPU/internal/fibonacci/memory/budget.go`: `const NTTBudgetKneeBytes uint64 = 1536 << 20`
  - `CPU/internal/bigfft/ntt_3p64.go`: `func DefaultNTTThresholdWords() int`
  - `Colab/internal/remoteprobe/probe.go` (`EstimateCPUMemoryBytes`) & `Cockpit/internal/domain/index.go` (`EstimateCPURAMBytes`) alignés sur `1536 << 20` (verrouillés en `T7` Règle 7).

- [ ] **Étape 1 : Écrire les tests en échec (Review Focus #3)**

1. Dans [CPU/internal/fibonacci/memory/budget_test.go](CPU/internal/fibonacci/memory/budget_test.go), ajouter `TestEstimateMemoryUsage_NTTSegmentsAndMonotonicity` vérifiant :
   - `F(10B)` bit-identique à `ADR-0017 D4` (`15,807 GiB`),
   - `F(18_550_000_000)` >= `28 GiB` (`~28,246 GiB`, ferme la sous-estimation Fermat `19,48 GiB`),
   - `F(18_560_000_000)` >= `F(18_550_000_000)` (monotonie stricte par composante et en total sur `15B`, `18_550_000_000`, `18_560_000_000`, `20B`, `50B`, `100B`, `200B`),
   - `F(50B) ∈ [20 GiB, 32 GiB]`, `F(100B) ∈ [36 GiB, 40 GiB]` (`<= 40 GiB` pour `TestCompactModeReachableAt100B`), `F(200B)` autour de `68,91 GiB` (`4,26x`).
2. Dans [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go), ajouter `TestNTTBudgetKneeAlignedWithBigfft` affirmant `memory.NTTBudgetKneeBytes == uint64(bigfft.DefaultNTTThresholdWords())*8`.
3. Dans [Colab/internal/remoteprobe/probe_test.go](Colab/internal/remoteprobe/probe_test.go) et [Cockpit/internal/domain/domain_test.go](Cockpit/internal/domain/domain_test.go), vérifier que `EstimateCPUMemoryBytes` (`Colab`) et `EstimateCPURAMBytes` (`Cockpit`) reproduisent les mêmes paliers (`F(10B) ~15,81 GiB`, `F(18,55B) >= 28 GiB`, `F(100B) ~37,51 GiB <= 40 GiB`).

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU ./internal/fibonacci/memory ./internal/fibonacci -run "TestEstimateMemoryUsage|TestCompactModeReachableAt100B|TestNTTBudgetKneeAlignedWithBigfft"
go test -C Colab ./internal/remoteprobe -run TestEstimateCPUMemoryBytes
go test -C Cockpit ./internal/domain -run TestEstimateCPURAMBytes
```

Expected: FAIL (`NTTBudgetKneeBytes` et `DefaultNTTThresholdWords` non exportés, `F(18,55B)` sous-estimé à `18,49 GiB`).

- [ ] **Étape 3 : Implémenter le modèle séquentiel 2-régimes et l'accesseur `DefaultNTTThresholdWords`**

1. Dans [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go) : exposer `func DefaultNTTThresholdWords() int { return defaultNTTThresholdWords }` et corriger le commentaire `:19` (`~F(17.7B)` -> `~F(18.56B)`, `EX-C1.2`).
2. Dans [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go) : exporter `const NTTBudgetKneeBytes uint64 = 1536 << 20`, définir `nttStateMultiplier = 1`, `nttFFTMultiplier = 3`, et appliquer le modèle physique séquentiel en 2 régimes à enveloppe monotone (`EX-C1.1`) :

```go
if bytesPerFib < NTTBudgetKneeBytes {
	stateBytes = satMul(bytesPerFib, stateMultiplier)
	fftBytes = satMul(bytesPerFib, fftBufferMultiplier)
	overheadLin = satMul(bytesPerFib, overheadLinearMultiplier)
} else {
	stateBytes = max(satMul(NTTBudgetKneeBytes, stateMultiplier), satMul(bytesPerFib, nttStateMultiplier))
	fftBytes = max(satMul(NTTBudgetKneeBytes, fftBufferMultiplier), satMul(bytesPerFib, nttFFTMultiplier))
	overheadLin = satMul(NTTBudgetKneeBytes, overheadLinearMultiplier)
}
```

3. Répercuter exactement le même modèle 2-régimes (`1536 << 20`, `nttStateMultiplier = 1`, `nttFFTMultiplier = 3`) dans `EstimateCPUMemoryBytes` de [Colab/internal/remoteprobe/probe.go](Colab/internal/remoteprobe/probe.go) (`:63`, `:321-336`) et dans `EstimateCPURAMBytes` de [Cockpit/internal/domain/index.go](Cockpit/internal/domain/index.go) (`:203`).
4. Mettre à jour les valeurs actives dans `CPU/README.md:125`, `CPU/docs/ARCH.md:410`, `CPU/docs/PERFORMANCE.md:404-406`, `SAD.md:961,1862`, et ajouter un addendum court à [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) (`D4`) documentant l'alignement `1536 MiB` et la limite assumée à ratifier (estimation `37,51 GiB` sous le Direct mesuré `40,39 GiB` à `F(100B)`, `EX-C1.1`) (`EX-C1.3`).

- [ ] **Étape 4 : Vérifier les tests, les DAGs et `GOARCH=386`**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/fibonacci/memory ./internal/fibonacci ./internal/bigfft ./internal/config; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Colab -race ./internal/remoteprobe; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit -race ./internal/domain ./internal/adapters; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU ./internal -run TestArchitectureLayering; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — `TestCompactModeReachableAt100B`, `TestNTTBudgetKneeAlignedWithBigfft` et miroirs `Colab`/`Cockpit` verts, DAG `24/49` inchangé.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/internal/fibonacci/memory/budget.go CPU/internal/fibonacci/memory/budget_test.go CPU/internal/bigfft/ntt_3p64.go CPU/internal/fibonacci/ntt_integration_test.go Colab/internal/remoteprobe/probe.go Colab/internal/remoteprobe/probe_test.go Cockpit/internal/domain/index.go Cockpit/internal/domain/domain_test.go CPU/README.md CPU/docs/ARCH.md CPU/docs/PERFORMANCE.md CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md "Architecture/Solution Architecture Document - SAD.md"
git commit -m "fix(budget): align NTT memory budget knee on 1536 MiB two-regime envelope across CPU, Colab, and Cockpit"
```

---

### Task 5 (`T5`, Phase 2a) : Contrat canonique `error_code` rétrocompatible sur `CPU`, `GPU`, `Colab` et niveau 1 `Cockpit`

**Exigences couvertes :** `EX-B9.1`, `EX-B9.2`, `EX-B9.3`, `EX-B9.4`, `EX-B10.1`
**Dépendances :** `T2` (`NormalizeFailureCode` dans `Cockpit/internal/adapters/exitnorm.go`).

**Files:**
- Modify: [CPU/internal/apperrors/errors.go](CPU/internal/apperrors/errors.go), [CPU/internal/apperrors/handler.go](CPU/internal/apperrors/handler.go), [CPU/internal/config/validator.go](CPU/internal/config/validator.go), [CPU/internal/config/config.go](CPU/internal/config/config.go), [CPU/internal/app/app.go](CPU/internal/app/app.go), [CPU/internal/app/calculate.go](CPU/internal/app/calculate.go), [CPU/internal/app/crypto.go](CPU/internal/app/crypto.go), [CPU/cmd/fibcalc/main.go](CPU/cmd/fibcalc/main.go)
- Modify: [GPU/internal/cli/run.go](GPU/internal/cli/run.go), [GPU/internal/cli/campaign.go](GPU/internal/cli/campaign.go) (`CampaignReport`), [GPU/internal/sysinfo/plan.go](GPU/internal/sysinfo/plan.go)
- Modify: [Colab/internal/orchestrator/exitnorm.go](Colab/internal/orchestrator/exitnorm.go), [Colab/internal/report/report.go](Colab/internal/report/report.go), [Colab/internal/cli/run.go](Colab/internal/cli/run.go)
- Modify: [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go), [Cockpit/internal/adapters/verify.go](Cockpit/internal/adapters/verify.go), [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go), [Cockpit/internal/adapters/gpu.go](Cockpit/internal/adapters/gpu.go), [Cockpit/internal/adapters/cpu.go](Cockpit/internal/adapters/cpu.go)
- Test: [CPU/internal/apperrors/errors_test.go](CPU/internal/apperrors/errors_test.go), [CPU/internal/config/validator_test.go](CPU/internal/config/validator_test.go), [CPU/internal/app/app_test.go](CPU/internal/app/app_test.go), [CPU/cmd/fibcalc/main_test.go](CPU/cmd/fibcalc/main_test.go), [GPU/internal/cli/cli_test.go](GPU/internal/cli/cli_test.go), [Colab/internal/orchestrator/orchestrator_test.go](Colab/internal/orchestrator/orchestrator_test.go), [Colab/internal/cli/cli_test.go](Colab/internal/cli/cli_test.go), [Cockpit/internal/adapters/adapters_test.go](Cockpit/internal/adapters/adapters_test.go)

**Interfaces:**
- Consumes: `NormalizeFailureCode` (`T2`), taxonomie canonique des 13 codes moteurs de [PRD.md](PRD.md#52-phase-2--contrats-structurés-unification-des-invariants-et-parité-protocolaire) (`OK`, `ERR_USAGE`, `ERR_VERIFY_FAILED`, `ERR_BINARY_MISSING`, `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_DISK`, `ERR_AUTH_COLAB`, `ERR_QUOTA_COLAB`, `ERR_UNMEASURED_RANGE`, `ERR_TOOLCHAIN_MISSING`, `ERR_RUNTIME_IO`, `ERR_TIMEOUT`, `ERR_CANCELED`).
- Produces:
  - `CPU/internal/apperrors/errors.go`: 13 constantes canoniques `ErrCode*`, `type ErrorCoder interface { ErrorCode() string }` (préserve la feuille DAG `"internal/apperrors": nil`), `func ErrorCodeFor(err error) string` ; implémentation de `ErrorCoder` dans `CPU/internal/config/validator.go` (`DiskSpaceError`, `MemoryLimitParseError`, `IndexTooLargeError`) et `config.HasMachineOutput(args []string) bool` (`-machine`/`--machine` avant `--` ou `FIBCALC_MACHINE_OUTPUT`) ; stderr `-machine` `[error] code=<CODE> exit=<N> msg=<single-line>` émis depuis `CPU/internal/app/{app,calculate,crypto}.go` et `CPU/cmd/fibcalc/main.go`
  - `GPU/internal/cli/run.go` & `campaign.go`: 13 constantes canoniques `ErrCode*`, `func ClassifyErrorCode(err error) string`, `type ErrorJSONReport struct`, `ErrorCode string` (`json:"error_code,omitempty"`) sur 6 rapports JSON + stderr `[error] code=<CODE> exit=<N>`
  - `Colab/internal/orchestrator/exitnorm.go` & `Colab/internal/report/report.go`: 13 constantes canoniques `ErrCode*`, `func ClassifyErrorCode(err error) string`, `report.ErrorReport`, `ErrorCode string` (`json:"error_code,omitempty"`) sur 6 `report.*Report` + stderr `[error] code=<CODE> exit=<N>`
  - `Cockpit/internal/adapters/exitnorm.go`: `func ExtractStructuredErrorCode(stdout []byte, stderr string) string`

- [ ] **Étape 1 : Écrire les tests en échec sur les 4 modules**

1. `CPU` ([errors_test.go](CPU/internal/apperrors/errors_test.go), [validator_test.go](CPU/internal/config/validator_test.go), [app_test.go](CPU/internal/app/app_test.go), [main_test.go](CPU/cmd/fibcalc/main_test.go)) : `TestErrorCodeForAllTypedErrors` (`MemoryError` -> `ERR_PREFLIGHT_RAM`, `context.Canceled` -> `ERR_CANCELED`, `context.DeadlineExceeded` -> `ERR_TIMEOUT`, ainsi que `ErrorCoder` sur `config.DiskSpaceError` -> `ERR_PREFLIGHT_DISK`, `config.MemoryLimitParseError` -> `ERR_PREFLIGHT_RAM`, `config.IndexTooLargeError` -> `ERR_USAGE`) et `TestFibCalcMachineStderrErrorLine` (vérifie `[error] code=... exit=... msg=...` sur `stderr` depuis `app` et `main` sans altérer `stdout`).
2. `GPU` ([cli_test.go](GPU/internal/cli/cli_test.go)) : `TestGPUClassifyErrorCodeAndJSONErrorReport` (vérifie `ClassifyErrorCode(context.Canceled) == "ERR_CANCELED"` et `DeadlineExceeded == "ERR_TIMEOUT"` tout en gardant `ExitTimeout == 5`, `plan --json` émet `ExecutionPlan` avec `ok:false, error_code`, et échec précoce `--json` émet `ErrorJSONReport` + ligne `stderr`).
3. `Colab` ([orchestrator_test.go](Colab/internal/orchestrator/orchestrator_test.go), [cli_test.go](Colab/internal/cli/cli_test.go)) : `TestColabClassifyErrorCodeAndJSONErrorReport` (mêmes invariants `ExitTimeout == 5` + `ERR_CANCELED`/`ERR_TIMEOUT`, `report.ErrorReport` sur erreur `ParseArgs` avec `--json` / `newOrchFn` / `rep == nil`, et peuplement `rep.ErrorCode` sur les 6 `report.*Report` lorsque `rep != nil && err != nil`).
4. `Cockpit` ([adapters_test.go](Cockpit/internal/adapters/adapters_test.go)) : `TestExtractStructuredErrorCodePriority` (JSON `error_code` prime sur `[error] code=...`, qui prime sur fallback `stderr` ; rejet silencieux d'un code hors allowlist).

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU ./internal/apperrors ./internal/config ./internal/app ./cmd/fibcalc -run "TestErrorCodeFor|TestFibCalcMachineStderr"
go test -C GPU ./internal/cli -run TestGPUClassifyErrorCode
go test -C Colab ./internal/orchestrator ./internal/cli -run TestColabClassifyErrorCode
go test -C Cockpit ./internal/adapters -run TestExtractStructuredErrorCode
```

Expected: FAIL (symboles `ErrorCoder`, `ErrorCodeFor`, `ClassifyErrorCode`, `ErrorJSONReport`, `report.ErrorReport`, `ExtractStructuredErrorCode` non définis).

- [ ] **Étape 3 : Implémenter le double canal rétrocompatible dans les 4 modules**

1. `CPU` (`EX-B9.1`, `EX-B10.1`) : ajouter les 13 constantes `ErrCode*`, l'interface `type ErrorCoder interface { ErrorCode() string }` et `ErrorCodeFor(err)` dans [CPU/internal/apperrors/errors.go](CPU/internal/apperrors/errors.go) (interrogeant `errors.As(err, &coder)` pour conserver `"internal/apperrors": nil` sans importer `config`) ; implémenter `ErrorCode() string` sur `DiskSpaceError`, `MemoryLimitParseError` et `IndexTooLargeError` dans [CPU/internal/config/validator.go](CPU/internal/config/validator.go) et `HasMachineOutput(args []string) bool` dans [CPU/internal/config/config.go](CPU/internal/config/config.go) (détectant `-machine`/`--machine` avant `--` ou `FIBCALC_MACHINE_OUTPUT`) ; émettre `[error] code=<CODE> exit=<N> msg=<single-line>` sur `ErrWriter` en mode `-machine` depuis [CPU/internal/app/app.go](CPU/internal/app/app.go), [calculate.go](CPU/internal/app/calculate.go), [crypto.go](CPU/internal/app/crypto.go) et les échecs précoces de [CPU/cmd/fibcalc/main.go](CPU/cmd/fibcalc/main.go) (où `application == nil`, via `config.HasMachineOutput(args)` et `apperrors.ErrorCodeFor(err)`), sans jamais toucher `stdout`.
2. `GPU` (`EX-B9.2`, `EX-B10.1`) : ajouter les 13 constantes canoniques `ErrCode*`, `ClassifyErrorCode(err)` et `ErrorJSONReport` dans [GPU/internal/cli/run.go](GPU/internal/cli/run.go), ajouter `ErrorCode string` (tag `` `json:"error_code,omitempty"` ``) aux 6 structs JSON (`DoctorJSONReport`, `sysinfo.ExecutionPlan`, `CalcJSONReport`, `ListJSONReport`, `VerifyJSONReport`, et `CampaignReport` dans [GPU/internal/cli/campaign.go](GPU/internal/cli/campaign.go)), émettre le rapport d'erreur JSON sur `stdout` en `--json` (y compris sur erreur `ParseArgs` en scannant `--json` dans `args`, et en préservant `plan` non-nil sur erreur) et `[error] code=<CODE> exit=<N>` sur `stderr`, tout en conservant `ExitTimeout = 5`.
3. `Colab` (`EX-B9.3`, `EX-B10.1`) : ajouter les 13 constantes canoniques `ErrCode*` et `ClassifyErrorCode(err)` dans [Colab/internal/orchestrator/exitnorm.go](Colab/internal/orchestrator/exitnorm.go), ajouter `ErrorCode string` (`json:"error_code,omitempty"`) aux 6 `report.*Report` et `ErrorReport` dans [Colab/internal/report/report.go](Colab/internal/report/report.go), peupler `rep.ErrorCode = orchestrator.ClassifyErrorCode(err)` avant `emit*` dès que `rep != nil && err != nil`, émettre `ErrorReport` en `--json` si aucun rapport n'a été émis (`ParseArgs`, `newOrchFn`, `rep == nil`) + ligne `stderr`, en conservant `ExitTimeout = 5`.
4. `Cockpit` (`EX-B9.4`) : implémenter `ExtractStructuredErrorCode(stdout []byte, stderr string) string` dans [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) et le passer comme argument `structuredCode` à `NormalizeFailureCode` dans `cpu.go`, `gpu.go`, `colab.go`, `verify.go`.

- [ ] **Étape 4 : Vérifier les tests, les 4 DAGs et l'interopérabilité**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/apperrors ./internal/config ./internal/app ./cmd/fibcalc ./internal; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C GPU -race ./internal/cli ./internal/sysinfo ./internal; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Colab -race ./internal/orchestrator ./internal/report ./internal/cli ./internal; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit -race ./internal/adapters ./internal; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-interop.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — `0` nouvelle arête DAG dans les 4 modules (feuille `CPU/internal/apperrors` intacte), `0` `go.sum` dans `GPU`/`Colab`/`Cockpit`, `test-interop.ps1` vert.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/internal/apperrors CPU/internal/config/validator.go CPU/internal/config/validator_test.go CPU/internal/config/config.go CPU/internal/app CPU/cmd/fibcalc GPU/internal/cli GPU/internal/sysinfo/plan.go Colab/internal/orchestrator Colab/internal/report Colab/internal/cli Cockpit/internal/adapters
git commit -m "feat(contracts): expose canonical structured error_code across CPU, GPU, Colab, and Cockpit"
```

---

### Task 6 (`T6`, Phase 2b) : Unification des 4 `invariants_test.go` dans `scripts/verify_invariants.go`

**Exigences couvertes :** `EX-B11.1`, `EX-B11.2`, `EX-B11.3`
**Dépendances :** `T1` (`errors.Join` + liens propres).

**Files:**
- Create: `scripts/verify_invariants.go` (Go stdlib uniquement, 0 `go.mod` racine)
- Modify: [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go), [GPU/internal/invariants_test.go](GPU/internal/invariants_test.go), [Colab/internal/invariants_test.go](Colab/internal/invariants_test.go), [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go)
- Modify: [scripts/check.ps1](scripts/check.ps1), [scripts/check.sh](scripts/check.sh), [.gitattributes](.gitattributes)

**Interfaces:**
- Consumes: tous les invariants existants des 4 `*/internal/invariants_test.go` (4 558 LOC) et `PowerShell51Rules` de [scripts/verify_docs.go](scripts/verify_docs.go).
- Produces: CLI `go run scripts/verify_invariants.go --module <cpu|gpu|colab|cockpit|all> [--check <subtest>] [--self-test]` et 4 wrappers minces (~50–80 L) préservant 100 % des noms `TestRepoInvariants/<Subtest>`, `TestInvariantCheckersRejectViolations`, `TestZeroCULocalPaths` (`GPU`) et `TestMarkdownLinksValid` (`GPU`).

- [ ] **Étape 1 : Capturer la liste de référence des subtests `-run` existants avant refactoring**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU ./internal -list "TestRepoInvariants|TestInvariantCheckers"
go test -C GPU ./internal -list "TestRepoInvariants|TestInvariantCheckers|TestZeroCULocalPaths|TestMarkdownLinksValid"
go test -C Colab ./internal -list "TestRepoInvariants|TestInvariantCheckers"
go test -C Cockpit ./internal -list "TestRepoInvariants|TestInvariantCheckers"
```

Expected: inventaire exact de tous les noms de tests exposés (aucun ne doit disparaître après unification).

- [ ] **Étape 2 : Implémenter `scripts/verify_invariants.go` et vérifier `--self-test` sur tous les profils**

Créer `scripts/verify_invariants.go` (Go stdlib pur, `0` écriture disque en `--self-test`, profils déclaratifs `moduleProfile` pour `cpu`, `gpu`, `colab`, `cockpit`) regroupant :
- **Communs (4 modules)** : `EncodingAndLF`, `PowerShell51Rules` (exigeant `InvariantCulture` sur les 4 modules ; `CPU/scripts/check.ps1` est déjà conforme), `NoNeighborInternalImports` (`CPU`/`GPU`) / `NoNeighborModuleImports` (`Colab`/`Cockpit`), `MarkdownLinksValid` (`errors.Join` + ancres `#L`). En mode `--module all`, scanner aussi `formal/**` (`EncodingAndLF` + `PowerShell51Rules` sur `formal/scripts/*.ps1`) et `<repoRoot>/.agents/skills` (`SkillsHygiene` + `MarkdownLinksValid`) dès que ces dossiers existent.
- **Paramétrés** : `ZeroThirdPartyDeps` (`GPU`/`Colab`/`Cockpit`), `NoUnsafeImports` (`CPU`/`Colab` 0 ; `GPU` `probe_windows.go` 3 procs ; `Cockpit` `proc_windows.go` `procSetInformationJobObject`), `NoUnjustifiedNolint` (`CPU`/`GPU`) / `NoNolintOrTodoComments` (`Colab`/`Cockpit`), `NoShellInjection`, `CoverageGateAndHygieneRules`.
- **Spécifiques** : `CPU` (`NoBase10Residuals`, `ZeroCUAndNoColab`, `DockerfileMakefileLdflagsParity`) ; `GPU` (`NoGoRunInContracts`, `ZeroCULocalPaths`, `GoldenVectorsAligned` 12 vecteurs, `NoBase10Residuals`, `SkillsHygiene`) ; `Colab` (`ZeroCUAutomatedGates` + opt-in smokes) ; `Cockpit` (`NoInlineStyleJSX`, `ZeroCUAutomatedGates`).
- **Témoins négatifs `--self-test`** : porter 100 % des cas négatifs en mémoire des 4 fichiers historiques (`EX-B11.1`).

Ajouter `*.smt2 text eol=lf`, `*.tla text eol=lf` et `*.cfg text eol=lf` dans [.gitattributes](.gitattributes) (`EX-F1.2`).

```powershell
$env:GOTOOLCHAIN = 'local'
go run scripts/verify_invariants.go --module all --self-test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts/verify_invariants.go --module all; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — `all` et `--self-test` verts sur les 4 profils.

- [ ] **Étape 3 : Réduire les 4 `*/internal/invariants_test.go` en wrappers minces et brancher `scripts/check.{ps1,sh}`**

1. Remplacer les 4 fichiers `*/internal/invariants_test.go` par des wrappers de ~50–80 L invoquant `go run ../../scripts/verify_invariants.go --module <mod> --check <subtest>` (depuis le `cwd = <mod>/internal` des tests Go) dans chaque `t.Run(...)` de `TestRepoInvariants`, `--self-test --module <mod>` dans `TestInvariantCheckersRejectViolations`, et préservant `TestZeroCULocalPaths` + `TestMarkdownLinksValid` dans `GPU` (`EX-B11.2`). Vérifier que la réduction nette est `>= 2 500` LOC. Chaque wrapper documente deux conséquences : les tests de module dépendent désormais de la racine du monorepo (`../../scripts`), et le cache de `go test` ne voit pas les fichiers lus par le sous-processus (les portes passent déjà `-count=1`, à reproduire en local).
2. Ajouter l'invocation de `go run scripts/verify_invariants.go --module all` et `--self-test` à l'étape 3 (`-RootOnly` / `--root-only`) de [scripts/check.ps1](scripts/check.ps1) (ASCII 7-bit + LF) et [scripts/check.sh](scripts/check.sh) (`EX-B11.3`). Conserver [scripts/verify_docs.go](scripts/verify_docs.go) à son chemin exact.

- [ ] **Étape 4 : Vérifier les 4 modules, `-RootOnly` et la réduction de LOC**

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -File scripts\check.ps1 -RootOnly; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU ./internal -count=1 -run "TestRepoInvariants|TestInvariantCheckers"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C GPU ./internal -count=1 -run "TestRepoInvariants|TestInvariantCheckers|TestZeroCULocalPaths|TestMarkdownLinksValid"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Colab ./internal -count=1 -run "TestRepoInvariants|TestInvariantCheckers"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit ./internal -count=1 -run "TestRepoInvariants|TestInvariantCheckers"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
git diff --shortstat -- "*/internal/invariants_test.go"
```

Expected: PASS sur les 4 modules + `-RootOnly`, `0` `go.sum` ajouté, réduction nette `>= 2 500` LOC sur `*/internal/invariants_test.go`.

- [ ] **Étape 5 : Commit**

```powershell
git add .gitattributes scripts/verify_invariants.go scripts/check.ps1 scripts/check.sh CPU/internal/invariants_test.go GPU/internal/invariants_test.go Colab/internal/invariants_test.go Cockpit/internal/invariants_test.go
git commit -m "refactor(invariants): unify 4 module invariant suites into root scripts/verify_invariants.go"
```

---

### Task 7 (`T7`, Phase 2c) : Réconciliation `CPU`<->`GPU` (`oracle`/`fibc`) et Règle 7 AST/SHA dans `scripts/verify_docs.go`

**Exigences couvertes :** `EX-B12.1`, `EX-B12.2`
**Dépendances :** `T1` (`verify_docs.go` vert), `T4` (coude `1536 << 20` 3 voies), `T5` (taxonomie `error_code` 5 voies).

**Files:**
- Modify: [GPU/internal/oracle/ed25519.go](GPU/internal/oracle/ed25519.go) (`:227`), [CPU/internal/oracle/compare.go](CPU/internal/oracle/compare.go), [GPU/internal/oracle/compare.go](GPU/internal/oracle/compare.go), [CPU/internal/oracle/oracle.go](CPU/internal/oracle/oracle.go), [GPU/internal/oracle/oracle.go](GPU/internal/oracle/oracle.go), [GPU/internal/oracle/lucas.go](GPU/internal/oracle/lucas.go), [CPU/internal/fibc/merkle.go](CPU/internal/fibc/merkle.go), [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go), [GPU/internal/fibc/sci61.go](GPU/internal/fibc/sci61.go)
- Modify: [scripts/verify_docs.go](scripts/verify_docs.go), libellés « 6/6 » de [scripts/check.ps1](scripts/check.ps1) et [scripts/check.sh](scripts/check.sh), mentions « 6/6 » de [README.md](README.md) et [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md) (33 occurrences au total)
- Test: [GPU/internal/oracle/ed25519_test.go](GPU/internal/oracle/ed25519_test.go), [GPU/internal/oracle/compare_test.go](GPU/internal/oracle/compare_test.go), [CPU/internal/oracle/compare_test.go](CPU/internal/oracle/compare_test.go)

**Interfaces:**
- Consumes: taxonomie `error_code` (`T5`), structs `TitanCertificate`/`NativeTitanCertificate` (`CPU`, `GPU`, `Colab`, `Cockpit`), `sci61.go` `bf768`.
- Produces: Règle 7 `checkRule7ProtocolParity(snap *repoSnapshot) (string, error)` dans [scripts/verify_docs.go](scripts/verify_docs.go) avec 4 sous-vérifications mécaniques et `--self-test` étendu (7/7 cas, le cas 7 regroupant 4 sous-témoins en mémoire).

- [ ] **Étape 1 : Écrire les tests en échec pour les 2 micro-dérives `oracle`**

1. Dans [GPU/internal/oracle/ed25519_test.go](GPU/internal/oracle/ed25519_test.go), ajouter `TestLoadPrivateKey_64ByteHexSeedWithoutNewline` passant une graine hex de 64 octets sans `\n` et affirmant l'acceptation identique à `CPU`.
2. Dans [GPU/internal/oracle/compare_test.go](GPU/internal/oracle/compare_test.go) et [CPU/internal/oracle/compare_test.go](CPU/internal/oracle/compare_test.go), ajouter `TestCompareCerts_CanonicalDiffNamesAndSharedPrimes` vérifiant les noms `DIFF` unifiés (`m1_m2_step_mod_ok`, `challenge_residues_len`) et le comptage `SharedChallengePrimes` identique entre `CPU` et `GPU`.

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C GPU ./internal/oracle -run "TestLoadPrivateKey_64ByteHexSeedWithoutNewline|TestCompareCerts_CanonicalDiffNamesAndSharedPrimes"
```

Expected: FAIL (`GPU/internal/oracle/ed25519.go:227` rejette la graine hex 64 o ; `compare.go` diverge).

- [ ] **Étape 3 : Réconcilier `CPU`<->`GPU` et ajouter la Règle 7 `checkRule7ProtocolParity` dans `scripts/verify_docs.go`**

1. Réconciliation code (`EX-B12.1`) :
   - Aligner [GPU/internal/oracle/ed25519.go](GPU/internal/oracle/ed25519.go) (`:227`) sur le fallback hex 64 octets sans `\n` de [CPU/internal/oracle/ed25519.go](CPU/internal/oracle/ed25519.go) (`:211-219`).
   - Aligner les noms `DIFF` et le calcul `SharedChallengePrimes` dans `{CPU,GPU}/internal/oracle/compare.go`.
   - Unifier l'ordre des champs `TitanCertificate` dans `{CPU,GPU}/internal/oracle/oracle.go`, aligner `IsPrime64` (`d := (n - 1) >> (uint(s) & 0x3f)`) et `ComputeCertSHA256` (+ helper `writeV12CertTranscript` et garde `c.ProtocolVersion < 0`) entre `{CPU,GPU}/internal/oracle`, factoriser `verifyMerkleInclusionUnchecked` dans [CPU/internal/fibc/merkle.go](CPU/internal/fibc/merkle.go) à l'identique de [GPU/internal/fibc/merkle.go](GPU/internal/fibc/merkle.go) (`:268-275`, requis aussi par `T13`/`M-PROP-2`), et unifier les masques `386`-safe (`& 0x3f`, `& 0x7f`, `boundedBitlenInt64`) du cœur `bf768` dans `{CPU,GPU}/internal/fibc/sci61.go`.
2. Règle 7 dans [scripts/verify_docs.go](scripts/verify_docs.go) (`EX-B12.2`, *Review Focus #5*) :
   - (a) Bijection AST de toutes les constantes protocolaires `fibc` et `oracle` + tableaux exacts `ForbiddenPrimes[42]` et `sinclair7Bases[7]` énumérés dans [PRD.md](PRD.md#52-phase-2--contrats-structurés-unification-des-invariants-et-parité-protocolaire) (`EX-B12.2`).
   - (b) Bijection AST des tags JSON `TitanCertificate` sur **4 voies** (`CPU/internal/oracle`, `GPU/internal/oracle`, `Colab/internal/report.NativeTitanCertificate`, `Cockpit/internal/domain.NativeTitanCertificate`).
   - (c) Bijection AST de la taxonomie canonique `error_code` sur **5 voies** (`CPU/internal/apperrors/errors.go`, `GPU/internal/cli/run.go`, `Colab/internal/orchestrator/exitnorm.go`, `Cockpit/internal/domain/errors.go`, [Cockpit/web/src/types/api.ts](Cockpit/web/src/types/api.ts)) + parité du coude mémoire CPU `1536 << 20` sur **3 voies** (`CPU`, `Colab`, `Cockpit`).
   - (d) Parité SHA-256 AST normalisé (`go/printer` sans commentaires) sur `ExactBitlen`, `ExactBitlenLucas`, `IsPrime64`, `ComputeCertSHA256`, `writeV12CertTranscript`, `VerifyMerkleInclusion`, `verifyMerkleInclusionUnchecked`, `buildEd25519SigningMessage` et les 26 fonctions communes du cœur `bf768` de `sci61.go` (excluant `FormatScientificFromLimbs`, propre à `GPU`).
   - Étendre `runSelfTest()` avec les 4 témoins négatifs en mémoire : (a) altération de `ForbiddenPrimes`, (b) divergence d'un tag JSON `TitanCertificate`, (c) divergence d'une constante `ERR_*`, (d) modification d'une ligne de `ComputeCertSHA256` côté `GPU` seul, regroupés dans un cas unique `[self-test 7/7]`.
3. Mettre à jour les 33 mentions « 6/6 » (`git grep -n "6/6" -- README.md "Architecture/*.md" scripts/check.ps1 scripts/check.sh`) en « 7/7 », hors entrées historiques du journal de `SAD.md`.

- [ ] **Étape 4 : Vérifier Règle 7, `--self-test`, interop et WASM**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/oracle ./internal/fibc; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C GPU -race ./internal/oracle ./internal/fibc; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts/verify_docs.go; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts/verify_docs.go --self-test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-interop.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-wasm-verifier.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — `verify_docs: PASS` (7/7), `--self-test` (7/7) PASS, `0` `go.sum` dans `GPU`/`Colab`/`Cockpit`, interop & WASM verts.

- [ ] **Étape 5 : Commit**

```powershell
git add GPU/internal/oracle CPU/internal/oracle GPU/internal/fibc/sci61.go CPU/internal/fibc/sci61.go CPU/internal/fibc/merkle.go scripts/verify_docs.go scripts/check.ps1 scripts/check.sh README.md "Architecture/Solution Architecture Document - SAD.md"
git commit -m "feat(governance): reconcile CPU/GPU oracle parity and enforce Rule 7 AST/SHA gate"
```

---

### Task 8 (`T8`, Phase 3a) : Purge de la boucle Fast Doubling legacy à 3 produits dans `CPU/`

**Exigences couvertes :** `EX-C2.1`, `EX-C2.2`, `EX-C2.3`
**Dépendances :** aucune (parallélisable avec Phases 1–2).

**Files:**
- Modify: [CPU/internal/fibonacci/strategy.go](CPU/internal/fibonacci/strategy.go), [CPU/internal/fibonacci/fft.go](CPU/internal/fibonacci/fft.go), [CPU/internal/fibonacci/doubling_framework.go](CPU/internal/fibonacci/doubling_framework.go), [CPU/internal/fibonacci/lucas.go](CPU/internal/fibonacci/lucas.go)
- Modify (commentaires + ADR) : [CPU/internal/bigfft/bump_test.go](CPU/internal/bigfft/bump_test.go), [CPU/internal/bigfft/fft_core.go](CPU/internal/bigfft/fft_core.go), [CPU/internal/fibonacci/fastdoubling.go](CPU/internal/fibonacci/fastdoubling.go), [CPU/internal/fibonacci/options.go](CPU/internal/fibonacci/options.go), [CPU/internal/fibonacci/fft_crossval_test.go](CPU/internal/fibonacci/fft_crossval_test.go), [CPU/internal/fibonacci/state_cache_test.go](CPU/internal/fibonacci/state_cache_test.go), [CPU/docs/adr/0015-perf-audit-2026-12-decisions.md](CPU/docs/adr/0015-perf-audit-2026-12-decisions.md)
- Test: [CPU/internal/fibonacci/fft_test.go](CPU/internal/fibonacci/fft_test.go) (`:185-218`), [CPU/internal/fibonacci/fft_race_test.go](CPU/internal/fibonacci/fft_race_test.go) (`:17-41`, `:45-73`, `:133-185`), [CPU/internal/fibonacci/strategy_test.go](CPU/internal/fibonacci/strategy_test.go)

**Interfaces:**
- Consumes: noyau Takahashi (`executeTakahashiStepFFT`, `executeTakahashiFinalStepFFT`, `executeTakahashiSequenceFinalStepFFT`).
- Produces: interface unique `DoublingStepExecutor` dans [CPU/internal/fibonacci/strategy.go](CPU/internal/fibonacci/strategy.go) :
  ```go
  type DoublingStepExecutor interface {
      Multiplier
      ExecuteStep(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error
      ExecuteFinalStep(ctx context.Context, s *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool) error
      ExecuteSequenceFinalStep(ctx context.Context, s *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool, seq string) (SequenceResult, error)
  }
  ```

- [ ] **Étape 1 : Migrer d'abord les 4 tests de sûreté critiques vers `executeTakahashiStepFFT`**

Avant toute suppression de code, migrer (ne jamais supprimer) vers `executeTakahashiStepFFT` (`EX-C2.3`) :
1. `TestExecuteDoublingStepFFT_ZeroProductRetainsArena` (`ANOM-03`/`PERF-07`, [fft_test.go](CPU/internal/fibonacci/fft_test.go) `:185-218`),
2. `TestExecuteDoublingStepFFT_NoDataRace` ([fft_race_test.go](CPU/internal/fibonacci/fft_race_test.go) `:17-41`),
3. `TestExecuteDoublingStepFFT_ConcurrentCalls` ([fft_race_test.go](CPU/internal/fibonacci/fft_race_test.go) `:45-73`),
4. `TestFFTRaceArenaAliasing_ParallelStep` (`A-17`, [fft_race_test.go](CPU/internal/fibonacci/fft_race_test.go) `:133-185`).

- [ ] **Étape 2 : Exécuter les 4 tests migrés sous `-race` pour confirmer leur validité sur Takahashi**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/fibonacci -run "ZeroProductRetainsArena|NoDataRace|ConcurrentCalls|ArenaAliasing_ParallelStep"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS sous `-race`.

- [ ] **Étape 3 : Promouvoir `DoublingStepExecutor` et purger les ~470 LOC legacy 3-produits**

1. Promouvoir les 3 méthodes Takahashi dans `DoublingStepExecutor` (`EX-C2.1`) ; supprimer `takahashiStepExecutor`, `takahashiSequenceExecutor` et les type-assertions dynamiques.
2. Supprimer exclusivement les symboles legacy listés dans `EX-C2.2` : `executeDoublingStepFFT`, `executeFinalDoublingStepFFT`, `executeFinalDoublingEvenFFT`, `executeFinalDoublingOddFFT`, `executeFFTTransforms`, `executeDoublingStepMultiplications`, `executeFinalDoublingStepMultiplications`, `executeDoublingLoopGenericSequence`, les 4 anciennes méthodes 3-produits d'`AdaptiveStrategy`/`FFTOnlyStrategy`, et les tests purement legacy (`legacyOnlyStrategy`, `stubNonTakahashiStrategy`, `TestExecuteDoublingStepFFT`, `TestExecuteFinalStep_EvenAndOdd`).
3. **Conserver impérativement** : `transformPairWithBump`, `executeFFTProductInto`, `executeTwoFFTSquaresInPlace`, `executeTwoFFTSquares`, `executeSingleFFTSquare`, `fftInvTransformPolValues`, `fftInvTransformPolValuesPtr`, `executeParallel3`, `Multiplier`, `stubCoreOnlyCalc`, `stubCalcOnly`.
4. Mettre à jour les 6 commentaires référençant 3 produits et ajouter un addendum à [ADR-0015](CPU/docs/adr/0015-perf-audit-2026-12-decisions.md) (`D2`, `EX-C2.3`).

- [ ] **Étape 4 : Vérifier absence totale des 7 symboles legacy, couverture `>= 90 %`, `-tags purego` et `GOARCH=386`**

```powershell
$env:GOTOOLCHAIN = 'local'
git grep -E "executeDoublingStepFFT|executeFinalDoublingStepFFT|executeFinalDoublingEvenFFT|executeFinalDoublingOddFFT|executeFFTTransforms|executeDoublingStepMultiplications|executeDoublingLoopGenericSequence" -- CPU/
if ($LASTEXITCODE -eq 0) { throw 'Symbole legacy 3-produits encore present' }
go test -C CPU -race ./internal/fibonacci/...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU -tags purego ./internal/fibonacci/...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$env:GOARCH = '386'; go build -C CPU ./...; $rc = $LASTEXITCODE; Remove-Item Env:GOARCH; if ($rc -ne 0) { exit $rc }
```

Expected: `git grep` vide (exit `1`), tous les tests `-race` et `-tags purego` PASS, build `386` PASS, DAG `24/49` inchangé.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/internal/fibonacci CPU/internal/bigfft/bump_test.go CPU/internal/bigfft/fft_core.go CPU/docs/adr/0015-perf-audit-2026-12-decisions.md
git commit -m "refactor(cpu): promote Takahashi in DoublingStepExecutor and remove legacy 3-product path"
```

---

### Task 9 (`T9`, Phase 3b) : Unification de la notation scientifique dans `CPU/internal/fibc/scientific_words.go` (`CPU` DAG `24/49 -> 24/50`)

**Exigences couvertes :** `EX-C3.1`, `EX-C3.2`, `EX-C4.1`, `EX-C4.2`
**Dépendances :** `T7` (la Règle 7 de [scripts/verify_docs.go](scripts/verify_docs.go) prouve immédiatement que `sci61.go` reste AST-identique à `GPU`).

**Files:**
- Create: `CPU/internal/fibc/scientific_words.go`, `CPU/internal/fibc/scientific_words_test.go`
- Delete: `CPU/internal/bigfft/scientific.go`, `CPU/internal/bigfft/scientific_test.go`, `CPU/internal/fibonacci/scientific.go`, `CPU/internal/orchestration/scientific.go`
- Modify: [CPU/internal/cli/display.go](CPU/internal/cli/display.go), [CPU/internal/cli/list.go](CPU/internal/cli/list.go), [CPU/internal/cli/cert.go](CPU/internal/cli/cert.go) (`:147-156`), [CPU/internal/tui/logs.go](CPU/internal/tui/logs.go) (`:207`), [CPU/internal/fibonacci/list_test.go](CPU/internal/fibonacci/list_test.go), [CPU/internal/orchestration/list_test.go](CPU/internal/orchestration/list_test.go)
- Modify (transition DAG `24/50` synchronisée) : [CPU/internal/arch_test.go](CPU/internal/arch_test.go) (`:81-84`), [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md), [CPU/docs/architecture/dependency-graph.md](CPU/docs/architecture/dependency-graph.md), [ADR-0017](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), [CPU/README.md](CPU/README.md), [CPU/docs/BUILD.md](CPU/docs/BUILD.md), [CPU/docs/TESTING.md](CPU/docs/TESTING.md), [CPU/docs/architecture/README.md](CPU/docs/architecture/README.md), [validation-report.md](CPU/docs/architecture/validation/validation-report.md)

**Interfaces:**
- Consumes: cœur `bf768` interne de [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) (lecture seule — zéro modification AST des fonctions verrouillées par Règle 7).
- Produces (`CPU/internal/fibc/scientific_words.go`):
  ```go
  func FormatScientific(x *big.Int, precision int) (numDigits int64, sci string)
  func FormatScientificWords(words []big.Word, precision int) (numDigits int64, sci string)
  func AppendScientificWords(dst []byte, words []big.Word, precision int) (out []byte, numDigits int64)
  ```
  DAG `CPU` : `24` paquets / `50` arêtes (`+1` arête `internal/tui -> internal/fibc`).

- [ ] **Étape 1 : Écrire `CPU/internal/fibc/scientific_words_test.go` (Review Focus #1 + 0 allocs + parité `FormatScientific61`)**

Migrer les tests exacts de `CPU/internal/bigfft/scientific_test.go` dans `CPU/internal/fibc/scientific_words_test.go` et ajouter :
1. `TestFormatScientific_DecadeCarryAndExactMidpointFallback` *(Review Focus #1)* : affirmer `FormatScientific(big.NewInt(99_999_999), 7)` retourne `numDigits = 8` et `sci = "1.000000e+08"` (PAS `9`), tester points milieux exacts `10^k * (2m+1)/2` et straddle avec `!exactIn` basculant vers l'étage 2, clamping `precision < 1 -> 7`, `> 34 -> 34`, `nil`/négatif -> `(0, "")`, `0` -> `(1, "0")`.
2. `TestAppendScientificWords_ZeroAllocs` : `testing.AllocsPerRun(100, ...)` == `0` sur voie rapide `O(1)`.
3. `TestFormatScientificWords_ParityWithFormatScientific61` : égalité bit-à-bit de la chaîne scientifique sur `F(100)`, `F(10_000)`, `F(1_000_000)` et cas limites `<= 8` limbes.

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU ./internal/fibc -run "TestFormatScientific|TestAppendScientificWords"
```

Expected: FAIL (symboles `FormatScientific`, `FormatScientificWords`, `AppendScientificWords` non définis).

- [ ] **Étape 3 : Implémenter `CPU/internal/fibc/scientific_words.go`, supprimer 813 LOC et synchroniser le DAG `24/50`**

1. Créer `CPU/internal/fibc/scientific_words.go` en 2 étages (`EX-C4.1`, `EX-C4.2`) sans toucher les fonctions `bf768` verrouillées de [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) :
   - **Étage 1 (`O(1)`, `0 allocs/op`)** : extraction des 8 limbes supérieurs dans `[BoundaryLimbWindow]uint64` sur pile, appel d'un helper interne réutilisant `bf768` qui calcule `numDigits = exp10_avant_retenue + 1` (et renvoie une erreur de bascule vers l'étage 2 si `formatDecadeStraddle` a `!exactIn`), formatage dans `[40]byte` sur pile.
   - **Étage 2 (~60 LOC, zéro `big.Float`)** : comparaison entière exacte `5^s << s` + `QuoRem` lorsque l'étage 1 retourne `ErrInvalidTopLimbs` ou `bitlen > MaxBitlen`.
2. Supprimer `CPU/internal/bigfft/scientific.go`, `CPU/internal/bigfft/scientific_test.go`, `CPU/internal/fibonacci/scientific.go` et `CPU/internal/orchestration/scientific.go` (`EX-C3.2`).
3. Rebrancher `cli/display.go`, `cli/list.go`, `cli/cert.go`, `tui/logs.go`, `fibonacci/list_test.go` et `orchestration/list_test.go` sur `fibc.FormatScientific` / `fibc.FormatScientificWords` / `fibc.AppendScientificWords`.
4. Mettre à jour [CPU/internal/arch_test.go](CPU/internal/arch_test.go) (`internal/tui` ajoute `internal/fibc`, total `24/50`) et synchroniser dans le même commit `24/50` dans [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md), [CPU/docs/architecture/dependency-graph.md](CPU/docs/architecture/dependency-graph.md) et [ADR-0017](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) (`EX-C3.1`), puis étendre la mise à jour à chaque document vivant qui cite encore `49` (`CPU/README.md`, `CPU/docs/BUILD.md`, `CPU/docs/TESTING.md`, `CPU/docs/architecture/README.md`, `validation-report.md`) et corriger « `internal/fibc` importé seulement par `internal/cli` » (`CPU/docs/ARCH.md:1114`, `validation-report.md:57`). Dans `SAD.md`, mettre à jour les sections vivantes et laisser intactes les entrées historiques du journal.

- [ ] **Étape 4 : Vérifier tests, 0 allocs, `GOARCH=386`, `verify_docs.go` (Règles 3 & 7) et interop**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/fibc ./internal/cli ./internal/tui ./internal/bigfft ./internal/fibonacci ./internal/orchestration ./internal; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$env:GOARCH = '386'; go build -C CPU ./...; $rc = $LASTEXITCODE; Remove-Item Env:GOARCH; if ($rc -ne 0) { exit $rc }
go run scripts/verify_docs.go; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-interop.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
git grep -nE '49 (edges|arêtes|direct internal imports|exact edges)|24/49' -- README.md CPU/README.md 'CPU/docs/*.md' ':!CPU/docs/adr'
if ($LASTEXITCODE -eq 0) { throw 'Compteur DAG CPU 24/49 encore cite dans un document vivant' }
```

Expected: PASS — `0 allocs/op`, `verify_docs.go` Règle 3 (`CPU 24/50`) et Règle 7 (`sci61.go` intacte) PASS, `test-interop.ps1` PASS.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/internal/fibc CPU/internal/bigfft CPU/internal/fibonacci CPU/internal/orchestration CPU/internal/cli CPU/internal/tui CPU/internal/arch_test.go README.md "Architecture/Solution Architecture Document - SAD.md" CPU/docs/ARCH.md CPU/README.md CPU/docs
git commit -m "refactor(cpu): unify scientific notation in fibc/scientific_words.go (CPU DAG 24/50)"
```

---

### Task 10 (`T10`, Phase 3c.1) : Calibration ABBA (`CurrentProfileVersion = 6`), `Confidence` honnête et `defaultStrassenThresholdBits`

**Exigences couvertes :** `EX-C5.1`, `EX-C6.1`, `EX-C6.2`, `EX-C6.3`, `EX-C7.1`, `EX-C7.2`
**Dépendances :** aucune (parallélisable avec `T1`, `T2`, `T4`, `T9`).

**Files:**
- Modify: [CPU/internal/calibration/calibration.go](CPU/internal/calibration/calibration.go) (`:505-517`, `:572-583`, `:640-652`), [CPU/internal/calibration/runner.go](CPU/internal/calibration/runner.go) (`:62-72`), [CPU/internal/calibration/strategy_complete.go](CPU/internal/calibration/strategy_complete.go) (`:81-114`), [CPU/internal/calibration/strategy_fast.go](CPU/internal/calibration/strategy_fast.go) (`:53-59`), [CPU/internal/calibration/profile.go](CPU/internal/calibration/profile.go) (`:66`)
- Modify: [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:28`)
- Modify (prose active `v5 -> v6`) : [CPU/README.md](CPU/README.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md), [CPU/docs/CALIBRATION.md](CPU/docs/CALIBRATION.md), [CPU/docs/PERFORMANCE.md](CPU/docs/PERFORMANCE.md), [CPU/docs/algorithms/FFT.md](CPU/docs/algorithms/FFT.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md)
- Test: [CPU/internal/calibration/calibration_test.go](CPU/internal/calibration/calibration_test.go), [CPU/internal/calibration/strategy_test.go](CPU/internal/calibration/strategy_test.go), [CPU/internal/calibration/profile_test.go](CPU/internal/calibration/profile_test.go), [CPU/internal/fibonacci/fibonacci_strassen_test.go](CPU/internal/fibonacci/fibonacci_strassen_test.go)

**Interfaces:**
- Consumes: `config.EstimateOptimalStrassenThreshold()`, `applyProfileThresholds`, `medianDuration`, `DefaultStrassenThreshold = 1024` ([CPU/internal/fibonacci/constants.go](CPU/internal/fibonacci/constants.go) `:101`).
- Produces:
  - `CPU/internal/calibration/profile.go`: `const CurrentProfileVersion = 6`
  - `CPU/internal/calibration/runner.go`: `(r *calibrationRunner) findBest(...) (best int, bestDur time.Duration, roundsCompleted int)`
  - `CPU/internal/fibonacci/matrix_ops.go`: `defaultStrassenThresholdBits` initialisé à `DefaultStrassenThreshold` (`1024`).

- [ ] **Étape 1 : Écrire les tests en échec sur `calibration` et `matrix_ops`**

1. Dans [CPU/internal/calibration/calibration_test.go](CPU/internal/calibration/calibration_test.go) : `TestFinalizeStrategyResult_PreservesExplicitFlagsWithoutPollutingProfile` (affirme que `cfg.ThresholdExplicit = true` conserve le seuil CLI au Run 1 **et** que le profil JSON sauvegardé sur disque contient le seuil mesuré brut).
2. Dans [CPU/internal/calibration/strategy_test.go](CPU/internal/calibration/strategy_test.go) :
   - `TestCompleteStrategy_ABBA3RoundsAndHonestConfidence` (vérifie 3 rondes avant/arrière par médiane, arrêt propre sur deadline avec `>= 1` ronde, et `Confidence == 1.0` pour `3/3`×3 rondes, `0.67` pour `2/3`, `0.33` pour `1/3`).
   - `TestFastStrategy_NonZeroStrassenAndCappedConfidence` (vérifie `OptimalStrassenThreshold == config.EstimateOptimalStrassenThreshold() > 0` lorsque `BaseConfig.StrassenThreshold <= 0`, `profile.Confidence <= 0.33` persistée, et retour d'escalade `0.5` préservé).
3. Dans [CPU/internal/calibration/profile_test.go](CPU/internal/calibration/profile_test.go) : `TestProfileVersion6InvalidatesV5` (vérifie `CurrentProfileVersion == 6` et rejet d'un profil `version: 5`).
4. Dans [CPU/internal/fibonacci/fibonacci_strassen_test.go](CPU/internal/fibonacci/fibonacci_strassen_test.go) : `TestDefaultStrassenThresholdBitsMatchesConstant` (`defaultStrassenThresholdBits.Load() == DefaultStrassenThreshold == 1024`).

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU ./internal/calibration ./internal/fibonacci -run "TestFinalizeStrategyResult_Preserves|TestCompleteStrategy_ABBA|TestFastStrategy_NonZeroStrassen|TestProfileVersion6|TestDefaultStrassenThresholdBits"
```

Expected: FAIL sur les 5 assertions.

- [ ] **Étape 3 : Implémenter les correctifs de calibration et `defaultStrassenThresholdBits`**

1. [CPU/internal/calibration/calibration.go](CPU/internal/calibration/calibration.go) : dans `finalizeStrategyResult`, appeler `profile.SaveProfile(profilePath)` avant `updated := applyProfileThresholds(cfg, profile)` (`EX-C5.1`).
2. [CPU/internal/calibration/runner.go](CPU/internal/calibration/runner.go) : dans `findBest`, exécuter jusqu'à `r.trials` (défaut `calibrationPassTrials = 3`) rondes entrelacées avant/arrière évaluées par `medianDuration`, s'arrêter proprement à l'approche de `r.ctx.Deadline()` après `>= 1` ronde, et retourner `(best, bestDur, roundsCompleted)` (`EX-C6.1`).
3. [CPU/internal/calibration/strategy_complete.go](CPU/internal/calibration/strategy_complete.go) : calculer `conf = math.Round(((float64(measuredDims)/3.0)*(float64(minRounds)/float64(trials)))*100) / 100` (`EX-C6.2`).
4. [CPU/internal/calibration/profile.go](CPU/internal/calibration/profile.go) (`:66`) : incrémenter `CurrentProfileVersion` de `5` à `6` (`EX-C6.3`), ajuster les fixtures `profile_test.go` qui encodent en dur `5` comme version courante, et mettre à jour les références actives au format de profil (`v5` -> `v6`, hors ADR historiques et `CHANGELOG.md`) dans `CPU/README.md`, `CPU/docs/{ARCH,CALIBRATION,PERFORMANCE}.md`, `CPU/docs/algorithms/FFT.md` et `SAD.md`.
5. [CPU/internal/calibration/strategy_fast.go](CPU/internal/calibration/strategy_fast.go) : utiliser `config.EstimateOptimalStrassenThreshold()` si `BaseConfig.StrassenThreshold <= 0`, plafonner `profile.Confidence` persistée à `partialCalibrationConfidence` (`0.33`) et retourner `Confidence(results.Confidence)` pour l'escalade (`EX-C7.1`).
6. [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:28`) : initialiser `defaultStrassenThresholdBits.Store(DefaultStrassenThreshold)` (`1024`, `EX-C7.2`).

- [ ] **Étape 4 : Vérifier les tests sous `-race`**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/calibration/... ./internal/fibonacci -run "TestFinalizeStrategyResult|TestCompleteStrategy|TestFastStrategy|TestProfile|TestDefaultStrassenThreshold|TestStrassen"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS sous `-race`.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/internal/calibration CPU/internal/fibonacci/matrix_ops.go CPU/internal/fibonacci/fibonacci_strassen_test.go CPU/README.md CPU/docs/ARCH.md CPU/docs/CALIBRATION.md CPU/docs/PERFORMANCE.md CPU/docs/algorithms/FFT.md "Architecture/Solution Architecture Document - SAD.md"
git commit -m "fix(cpu): use 3-round ABBA calibration, honest confidence, profile v6, and 1024-bit Strassen default"
```

---

### Task 11 (`T11`, Phase 3c.2) : Source unique `Options.FFTThreshold` et propagation `ctx` / NTT `Compact` dans `bigfft`, `fibonacci` et `matrix_ops.go`

**Exigences couvertes :** `EX-C8.1`, `EX-C8.2`, `EX-C9.1`, `EX-C9.2`
**Dépendances :** `T4` (`DefaultNTTThresholdWords`), `T8` (purge 3-produits), `T10` (`matrix_ops.go`).

**Files:**
- Modify: [CPU/internal/bigfft/fft.go](CPU/internal/bigfft/fft.go), [CPU/internal/bigfft/fft_core.go](CPU/internal/bigfft/fft_core.go), [CPU/internal/bigfft/fft_cache.go](CPU/internal/bigfft/fft_cache.go)
- Modify: [CPU/internal/fibonacci/strategy.go](CPU/internal/fibonacci/strategy.go), [CPU/internal/fibonacci/fft.go](CPU/internal/fibonacci/fft.go), [CPU/internal/fibonacci/lucas.go](CPU/internal/fibonacci/lucas.go), [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go), [CPU/internal/fibonacci/matrix_framework.go](CPU/internal/fibonacci/matrix_framework.go), [CPU/internal/fibonacci/common.go](CPU/internal/fibonacci/common.go)
- Modify: [CPU/internal/calibration/microbench.go](CPU/internal/calibration/microbench.go)
- Test: [CPU/internal/bigfft/ntt_3p64_test.go](CPU/internal/bigfft/ntt_3p64_test.go), [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go), [CPU/internal/fibonacci/matrix_fft_path_test.go](CPU/internal/fibonacci/matrix_fft_path_test.go), [CPU/internal/calibration/microbench_test.go](CPU/internal/calibration/microbench_test.go)

**Interfaces:**
- Consumes: `bigfft.NTTThresholdWords()`, `bigfft.MulNTTFinalToContext`, `bigfft.SqrNTTToContext`, `DoublingStepExecutor` (`T8`).
- Produces:
  - `CPU/internal/bigfft` :
    ```go
    func MulToContext(ctx context.Context, z, x, y *big.Int, compact bool) (*big.Int, error)
    func MulFFTToContext(ctx context.Context, z, x, y *big.Int, compact bool) (*big.Int, error)
    func MulUncachedContext(ctx context.Context, x, y *big.Int) (*big.Int, error)
    func SqrToContext(ctx context.Context, z, x *big.Int) (*big.Int, error)
    func SqrFFTToContext(ctx context.Context, z, x *big.Int) (*big.Int, error)
    func (p *Poly) TransformCachedWithBumpContext(ctx context.Context, n int, ba *BumpAllocator) (PolValues, error)
    func (p *Poly) MulCachedWithBumpContext(ctx context.Context, q *Poly, ba *BumpAllocator) (Poly, error)
    func (p *Poly) SqrCachedWithBumpContext(ctx context.Context, ba *BumpAllocator) (Poly, error)
    ```
  - `CPU/internal/fibonacci` : `func shouldUseCompactNTT(memLimitBytes uint64) bool`

- [ ] **Étape 1 : Écrire les tests en échec couvrant `FFTThreshold`, `ctx` et NTT `Compact` dans `matrix_ops.go`**

1. Dans [CPU/internal/bigfft/ntt_3p64_test.go](CPU/internal/bigfft/ntt_3p64_test.go) : `TestBigfftMulSqrToContext_CancelAndCompact` (`SetNTTThresholdWords(256)` : annulation pré-vol et en vol retourne `context.Canceled` sur les 5 fonctions `*Context` en Fermat ET NTT ; parité `compact=true` vs `compact=false` ; et vérifier que `bigfft.Mul`/`Sqr` conservent le plancher `defaultFFTThresholdWords = 1800`).
2. Dans [CPU/internal/fibonacci/matrix_fft_path_test.go](CPU/internal/fibonacci/matrix_fft_path_test.go) : `TestFFTThresholdParityBetweenFastAndMatrix` (un `opts.FFTThreshold` abaissé sous `1800` mots active réellement le chemin FFT dans `FastDoubling`, `FFTOnlyStrategy` ET `MatrixExp`).
3. Dans [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go) : `TestMatrixExpNTT_CompactAndCancel` (`SetNTTThresholdWords(2048)` : prouve l'entrée effective de `MatrixExponentiationCalculator` en NTT avec `MemoryLimitBytes: 32<<30` Compact et `64<<30` Direct, exactitude vs `FastDoubling`, et retour `context.Canceled` sur annulation ; vérifier aussi `TestValidateMemoryBudget_NoLimit` intact).
4. Dans [CPU/internal/calibration/microbench_test.go](CPU/internal/calibration/microbench_test.go) : `TestMultiplyTestHonorsContext` (annulation propagée dans `microbench.go`).

- [ ] **Étape 2 : Exécuter les tests pour vérifier qu'ils échouent**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU ./internal/bigfft ./internal/fibonacci ./internal/calibration -run "TestBigfftMulSqrToContext|TestFFTThresholdParityBetweenFastAndMatrix|TestMatrixExpNTT_CompactAndCancel|TestMultiplyTestHonorsContext"
```

Expected: FAIL (signatures `*Context` absentes, `matrix_ops.go` n'appelle pas NTT et ignore `ctx`).

- [ ] **Étape 3 : Implémenter les variantes `*Context`, la source unique `FFTThreshold` et NTT dans `matrix_ops.go`**

1. `CPU/internal/bigfft/{fft,fft_core,fft_cache}.go` : implémenter `MulToContext`, `MulFFTToContext` (sans garde `1800` mots), `MulUncachedContext` (enchaînant `TransformWithBumpContext` + `PolValues.MulWithBump` + `InvTransformWithBumpContext` au lieu de `xp.MulWithBump`, afin d'honorer `ctx` en régime Fermat), `SqrToContext`, `SqrFFTToContext` (sans garde `1800` mots), et les méthodes `(p *Poly) TransformCachedWithBumpContext`, `(p *Poly) MulCachedWithBumpContext` et `(p *Poly) SqrCachedWithBumpContext` ; faire déléguer `Mul`, `MulTo`, `Sqr`, `SqrTo`, `MulUncached` vers `*Context(context.Background(), ..., false)` en préservant leur garde `defaultFFTThresholdWords = 1800` (`EX-C8.2`, `EX-C9.1`).
2. `CPU/internal/fibonacci/` :
   - Factoriser `func shouldUseCompactNTT(memLimitBytes uint64) bool { return memLimitBytes > 0 && memLimitBytes < compactNTTMemoryThreshold }`.
   - Faire décider `smartMultiplyContext`, `smartSquareContext`, `FFTOnlyStrategy.Multiply`/`Square` et `matrix_ops.go` uniquement sur `opts.FFTThreshold` en appelant `bigfft.MulFFTToContext`/`SqrFFTToContext` (`EX-C8.1`).
   - Propager `ctx` et `compact` dans `fftmulTo`/`fftsqrTo` (`fft.go`), `lucas.go`, `matrix_ops.go`, `matrix_framework.go`, `common.go` et `calibration/microbench.go` ; activer le basculage NTT (`MulNTTFinalToContext`/`SqrNTTToContext`) dans `executeMatrixFFTProducts`, `squareTwoMatrixElementsFFT` et `squareThreeMatrixElementsFFT` dès que `targetWords >= bigfft.NTTThresholdWords()` (`EX-C9.2`). Préserver `ValidateMemoryBudget` no-limit (`LimitBytes == 0`) et documenter en commentaire que `--memory-limit 40G` active Compact sur un hôte à `38–41 GiB`.

- [ ] **Étape 4 : Vérifier la porte complète `CPU/`, `-tags purego` et `GOARCH=386`**

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -File CPU\scripts\check.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU -tags purego ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$env:GOARCH = '386'; go build -C CPU ./...; $rc = $LASTEXITCODE; Remove-Item Env:GOARCH; if ($rc -ne 0) { exit $rc }
```

Expected: PASS — `CPU/scripts/check.ps1` vert, couverture `CPU >= 90,0 %`, DAG `24/50` inchangé.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/internal/bigfft CPU/internal/fibonacci CPU/internal/calibration/microbench.go CPU/internal/calibration/microbench_test.go
git commit -m "feat(cpu): unify FFTThreshold authority and propagate ctx and compact NTT into matrix_ops"
```

---

### Task 12 (`T12`, Phases 4.0 + 4.1) : Socle outillage épinglé (`Z3`, `tla2tools.jar`) et Preuve SMT `Z3` (`QF_BV` + `QF_FPBV`) + skill `verify-formal-arith`

**Exigences couvertes :** `EX-F1.1` (socle + `smt/`), `EX-F1.2` (socle + `.ps1`), `EX-F2.1`, `EX-F4.1`, `EX-F4.2`, `EX-F4.3`, `EX-F4.4`, `EX-F5.1`, `EX-F6.1`, `EX-F6.2`, `EX-F12.1` (`verify-formal-arith`)
**Dépendances :** `T4` (`budget.go` final), `T11` (`ntt_*` final).

**Files:**
- Create: `formal/tools.env`, `formal/scripts/bootstrap.ps1`, `formal/scripts/bootstrap.sh`
- Create: `formal/smt/gen_smt.go`, `formal/smt/ast_lock.json`, `formal/smt/ntt_arith.smt2`, `formal/smt/garner_192.smt2`, `formal/smt/oracle_bitlen.smt2`, `formal/smt/memory_sat.smt2`
- Create: `.agents/skills/verify-formal-arith/SKILL.md`

**Interfaces:**
- Consumes: [CPU/internal/bigfft/ntt_primes.go](CPU/internal/bigfft/ntt_primes.go), [CPU/internal/bigfft/ntt_kernels_ref.go](CPU/internal/bigfft/ntt_kernels_ref.go), [CPU/internal/bigfft/ntt_words_64.go](CPU/internal/bigfft/ntt_words_64.go), [CPU/internal/oracle/oracle.go](CPU/internal/oracle/oracle.go), [CPU/internal/oracle/lucas.go](CPU/internal/oracle/lucas.go), [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go), [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go).
- Produces:
  - `formal/tools.env` : versions + URLs + SHA-256 épinglés de `Z3` (`z3.exe`/`z3`) et `tla2tools.jar` (consommé par `T14` et `T15`).
  - `formal/scripts/bootstrap.{ps1,sh}` : téléchargement + vérification SHA-256 vers `%LOCALAPPDATA%\fib-formal-tools\z3\bin\z3.exe` et `%LOCALAPPDATA%\fib-formal-tools\tla2tools.jar` (Windows) ou `~/.cache/fib-formal-tools/{z3/bin/z3,tla2tools.jar}` (Linux/WSL), 0 écriture dans le dépôt.
  - `formal/smt/gen_smt.go` : CLI `--generate` (injecte constantes AST + met à jour `ast_lock.json`) et `--check` (échoue si `ast_lock.json` ou les `.smt2` dérivent du code Go).

- [ ] **Étape 1 : Créer `formal/tools.env` et `formal/scripts/bootstrap.{ps1,sh}` puis vérifier l'installation à froid**

1. Rédiger `formal/tools.env` (UTF-8 LF) épinglant une version exacte (jamais une plage `+`) et les condensats SHA-256 correspondants de `Z3` (plancher `4.13.4`, Windows `x64` + Linux `x64`) et `tla2tools.jar` (plancher `1.8.0`, `EX-F2.1`).
2. Rédiger `formal/scripts/bootstrap.ps1` (ASCII 7-bit pur, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `InvariantCulture`, zéro `&&`/`||`/`$IsWindows`, `EX-F1.2`) et `formal/scripts/bootstrap.sh` vérifiant `java -version` (OpenJDK 21), téléchargeant `z3` et `tla2tools.jar` dans le cache hors-git et validant chaque SHA-256.

```powershell
powershell -File formal\scripts\bootstrap.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — `z3.exe --version` et `java -cp <cache>\tla2tools.jar tlc2.TLC -h` répondent, `git status --porcelain` ne contient aucun binaire téléchargé.

- [ ] **Étape 2 : Écrire `formal/smt/gen_smt.go` + les 4 specs `.smt2` avec preuves guidées par témoins**

1. `formal/smt/gen_smt.go` (Go stdlib pur `go/parser` + `go/ast`, `EX-F5.1`) : extrait les constantes exactes des 7 fichiers Go, calcule le condensat SHA-256 AST canonique (hors commentaires/espaces) des fonctions prouvées vers `formal/smt/ast_lock.json`, génère/valide les 4 `.smt2`.
2. `formal/smt/ntt_arith.smt2` (`QF_BV`, `EX-F4.1`) : prouve toutes les constantes modulaires (`p2*nttP2NInv ≡ -1`, `p3*nttP3NInv ≡ -1 (mod 2^64)`, `r1Pi`, `r2Pi`, `p1InvP2`, `p1ModP3`, `p12InvP3`, `p12Hi:Lo`, `p1ModP3Mont`, `p12InvP3Mont`) et les 9 fonctions modulaires (`nttAddMod`..`fromMontP3`) par identités linéaires guidées par témoins (sans `bvurem` bivarié).
3. `formal/smt/garner_192.smt2` (`QF_BV`, `EX-F4.2`) : prouve CRT sur `garnerStage1X2Ref`, absence d'overflow 192 bits + égalité `BV256` d'un pas de `garnerCarryPass1ChunkWithCarryRef` sur tous `(r1, r2, r3, cLo, cHi)`, et exactitude `BV192` de `propagateCarryRange`.
4. `formal/smt/oracle_bitlen.smt2` (`QF_BV`, `EX-F4.3`) : prouve absence d'overflow/underflow, égalité `BV192`, bornes `[1, 2^61]` et monotonie `0 <= f(n+1)-f(n) <= 1` pour `ExactBitlen` (`n ∈ [4, MaxSupportedIndex]`) et `ExactBitlenLucas` (`n ∈ [1, MaxSupportedIndex]`), plus `ExactBitlen(n) <= ExactBitlenLucas(n) <= ExactBitlen(n) + 2`.
5. `formal/smt/memory_sat.smt2` (`QF_BV` + `QF_FPBV`, `EX-F4.4`) : prouve `saturatingDouble`, `satAdd`, `satMul` en `QF_BV` et `saturatingScaleSysBytes` en IEEE-754 `(_ FloatingPoint 11 53)` `RNE` (`0 <= res <= math.MaxInt64`, zéro `NaN`/`Inf`/wrap négatif, monotonie, exactitude `3*x` pour `x < 2^51`, saturation `> ceil(2^63/3)+2^10`).

- [ ] **Étape 3 : Exécuter `gen_smt.go`, `z3` (`< 10 s`) et prouver les 5 mutations `M-SMT-1..5`**

```powershell
$env:GOTOOLCHAIN = 'local'
go run formal/smt/gen_smt.go --generate; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run formal/smt/gen_smt.go --check; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$z3 = Join-Path $env:LOCALAPPDATA 'fib-formal-tools\z3\bin\z3.exe'
foreach ($f in 'ntt_arith.smt2','garner_192.smt2','oracle_bitlen.smt2','memory_sat.smt2') {
  $out = @(& $z3 (Join-Path 'formal\smt' $f))
  $nonEmpty = @($out | ForEach-Object { "$_".Trim() } | Where-Object { $_ -ne '' })
  if ($LASTEXITCODE -ne 0 -or $nonEmpty.Count -eq 0 -or @($nonEmpty | Where-Object { $_ -ne 'unsat' }).Count -gt 0) {
    throw "SMT FAIL on $f : $($nonEmpty -join ', ')"
  }
}
```

Appliquer chaque cassure à l'encodage SMT de la fonction, dans une copie temporaire du `.smt2` (`[System.IO.Path]::GetTempPath()`, cf. note du PRD §5.4.5), et vérifier que `M-SMT-1` (`bw &^ c -> bw`), `M-SMT-2` (omission réduction finale `mulModP1Goldilocks`), `M-SMT-3` (omission `s2 += c` dans Garner), `M-SMT-4` (`w2 - b1 -> w2` dans `ExactBitlen`) et `M-SMT-5` (`>= -> >` dans `saturatingScaleSysBytes`) produisent chacune `sat` avec contre-exemple (`EX-F6.2`). La même cassure appliquée à une copie du fichier Go doit faire échouer `gen_smt.go --check`.

Expected: 4/4 `.smt2` retournent `unsat` exclusivement en `< 10 s` cumulés, `5/5` mutations détectées (`sat`).

- [ ] **Étape 4 : Rédiger `.agents/skills/verify-formal-arith/SKILL.md` sans placeholder**

Respecter le gabarit exact de [PRD.md](PRD.md#546-gabarit-normatif-des-3-skills-locaux-et-diagramme-statediagram-v2-de-référence-ex-f121), consigner explicitement l'exclusion des noyaux `.s` (chaîne composée `Z3 *_ref.go` + `rapid` ASM vs Baseline) et les 2 hypothèses hors-SMT `(H1)` écart diophantien `log2PhiHi:Lo` et `(H2)` borne convolution Pass 2 `ntt_3p64.go:138` (`EX-F6.1`, `EX-F12.1`).

- [ ] **Étape 5 : Commit**

```powershell
git add formal/tools.env formal/scripts/bootstrap.ps1 formal/scripts/bootstrap.sh formal/smt .agents/skills/verify-formal-arith/SKILL.md
git commit -m "feat(formal): add pinned bootstrap, Z3 QF_BV/QF_FPBV proofs, AST lock, and verify-formal-arith skill"
```

---

### Task 13 (`T13`, Phase 4.2) : Machines à états *property-based* (`pgregory.net/rapid` dans `CPU/`, `testing.F` 0-dep dans `Cockpit/`) + skill `verify-formal-states`

**Exigences couvertes :** `EX-F7.1`, `EX-F7.2`, `EX-F8.1`, `EX-F8.2`, `EX-F8.3`, `EX-F8.4`, `EX-F9.1`, `EX-F9.2`, `EX-F9.3`, `EX-F12.1` (`verify-formal-states`)
**Dépendances :** `T2`, `T3`, `T5` (`exitnorm.go` & `scheduler.go` durcis), `T8` (noyau `CPU/` propre). Parallélisable avec `T12`.

**Files:**
- Modify: [CPU/go.mod](CPU/go.mod), [CPU/go.sum](CPU/go.sum), [CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) (`:8-10`, `:242`), [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go) (GoDoc contrat mono-goroutine)
- Create: `CPU/internal/fibc/merkle_rapid_test.go`, `CPU/internal/fibonacci/memory/gc_control_rapid_test.go`, `CPU/internal/bigfft/ntt_kernels_rapid_test.go`
- Create: `Cockpit/internal/adapters/exitnorm_fuzz_test.go`, `Cockpit/internal/scheduler/scheduler_fuzz_test.go`
- Create: `.agents/skills/verify-formal-states/SKILL.md`

**Interfaces:**
- Consumes: `MerkleBuilder` ([CPU/internal/fibc/merkle.go](CPU/internal/fibc/merkle.go)), `GCController` ([gc_control.go](CPU/internal/fibonacci/memory/gc_control.go)), `nttDispatchASM`/`nttDispatchBaseline` ([ntt_kernels_asm_test.go](CPU/internal/bigfft/ntt_kernels_asm_test.go)), `NormalizeExitCode` (`T2`/`T5`), `Scheduler` (`T3`).
- Produces:
  - `CPU/`: `TestMerkleBuilderRapid`, `TestGCControllerRapid`, `TestNTTKernelsASMVsBaselineRapid`, 4 propriétés migrées (`Cassini`, `Recurrence`, `Doubling`, `GCD`), `0` `//nolint` dans `CPU/`, `0` dépendance nette ajoutée.
  - `Cockpit/`: `FuzzNormalizeExitCode`, `FuzzSchedulerStateMachine` (`0` dépendance tierce, `0` `go.sum`, DAG `10/22/2` intact).

- [ ] **Étape 1 : Migrer `gopter` -> `pgregory.net/rapid` dans `CPU/` et documenter `GCController`**

1. Dans `CPU/`, remplacer `github.com/leanovate/gopter` par `pgregory.net/rapid` (`go get pgregory.net/rapid; go mod tidy`), réécrire [CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) sur `rapid.Check` (`Cassini`, `Recurrence`, `Doubling`, `GCD`) et supprimer la directive `//nolint:gocritic` de la ligne `242` (`EX-F7.1`, `EX-F8.3`).
2. Ajouter dans [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go) la GoDoc normative précisant le contrat mono-goroutine par instance `*GCController` (plusieurs instances distinctes sûres en parallèle via `gcGlobalMu`, `EX-F8.2`).

- [ ] **Étape 2 : Écrire les 3 suites `rapid` dans `CPU/` et les 2 cibles `testing.F` zéro-dépendance dans `Cockpit/`**

1. `CPU/internal/fibc/merkle_rapid_test.go` (`EX-F8.1`) : machine à états `rapid.Repeat` sur `MerkleBuilder` avec `chunkSize ∈ {1, 2, 4, 8, 16, 32, 64}` via constructeur interne test-only et vérification par `verifyMerkleInclusionUnchecked` (`Write(0..3*chunkSize)`, `Sum()` intercalé, `VerifyProof`, `VerifyTamperedProof`) vérifiant oracle récursif RFC 6962, pureté stricte de `Sum()`, rejet fail-closed des preuves tronquées/falsifiées et immunité CVE-2012-2459.
2. `CPU/internal/fibonacci/memory/gc_control_rapid_test.go` (`EX-F8.2`) : machine à états `rapid.Repeat` sur pool `K ∈ [1, 6]` contrôleurs (`mode ∈ {auto, aggressive, disabled, invalid}`, `origLimit ∈ {MaxInt64, 64 MiB, 4 GiB}` ; actions `Begin`/`End`/double/`WithGCSuccess`/`WithGCPanic`) vérifiant `gcActiveDepth`, `GOGC == -1`, restauration à `depth == 0`, préservation `origLimit`, monotonie `GOMEMLIMIT`, `runtime.GC()` ssi `aggressive`.
3. `CPU/internal/bigfft/ntt_kernels_rapid_test.go` (`EX-F8.3`) : propriété différentielle `nttDispatchASM` vs `nttDispatchBaseline` sur `garnerStage1X2`, `garnerCarryPass1ChunkWithCarry` (carries saturés inclus), `nttPointwiseMul`/`Sqr`, `Radix4` et `SmallStages`.
4. `Cockpit/internal/adapters/exitnorm_fuzz_test.go` (`EX-F7.2`, `EX-F9.1`) : `FuzzNormalizeExitCode` (stdlib `testing.F` uniquement) vérifiant image fermée dans les 13 `ErrCode*` moteurs, zéro panic, `exitCode != 0 ==> != OK`, `ctxErr != nil ==> != OK`, déterminisme, invariance casse ASCII, priorités `exit=3`, `exit=2` (`gpu`/`colab`), `exit=137` + OOM, `ctxErr != nil`, `130`/`143` sans `ctxErr`, et absence de faux positifs `"param"`/`"whitespace"`/`"[worker] phase="`.
5. `Cockpit/internal/scheduler/scheduler_fuzz_test.go` (`EX-F7.2`, `EX-F9.2`) : `FuzzSchedulerStateMachine` avec décodeur d'opcodes (`SubmitCompute`, `SubmitBuild`, `Cancel`, `AdvanceTarget`, `List/Get`, `Shutdown`) générant des cibles `gpu-cuda` légères (`n <= domain.R1AutoMaxIndex`) et lourdes, et `fakeExecutor`/`fakeBuilder` à barrières déterministes vérifiant exclusion mutuelle temps réel (`activeGPUCUDA <= 1`, `activeHeavyLocal <= 1`, `activeColab <= 1`, `activeBuild[e] == 0 || activeCompute[e] == 0`), transitions monotones, persistance `Store` (`0` build, `<= 1` compute terminal), rejet `ErrShuttingDown` et zéro fuite de goroutines.

- [ ] **Étape 3 : Exécuter les suites, vérifier `0` `go.sum` dans `Cockpit/`, `0` `//nolint` dans `CPU/` et prouver `M-PROP-1..6`**

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race ./internal/fibc ./internal/fibonacci/memory ./internal/fibonacci ./internal/bigfft -run "Rapid|Property"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU ./internal -count=1 -run "TestRepoInvariants/NoUnjustifiedNolint|TestArchitectureLayering"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit -race ./internal/adapters ./internal/scheduler -run "FuzzNormalizeExitCode|FuzzSchedulerStateMachine"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit -fuzz '^FuzzNormalizeExitCode$' -fuzztime 3s ./internal/adapters; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit -fuzz '^FuzzSchedulerStateMachine$' -fuzztime 3s ./internal/scheduler; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit ./internal -count=1 -run "TestRepoInvariants/ZeroThirdPartyDeps|TestArchitectureLayering"; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
if (Test-Path Cockpit/go.sum) { throw 'Cockpit/go.sum interdit' }
```

Valider sur copies temporaires que chacune des 6 mutations échoue avec trace minimale (`EX-F8.4`, `EX-F9.3`) :
- `M-PROP-1` (`fibc/merkle.go::Sum` : appeler `pushLeafInto(&b.stack, &b.count, ...)` au lieu de `&stackCopy`),
- `M-PROP-2` (`fibc/merkle.go::verifyMerkleInclusionUnchecked` : supprimer `proof.ChunkIndex+1 < proof.TotalChunks && proof.ChunkLen != proof.ChunkBytes`),
- `M-PROP-3` (`memory/gc_control.go::Begin` : supprimer `!gc.begun.CompareAndSwap(false, true)`),
- `M-PROP-4` (`memory/gc_control.go::applyOrRaiseSafeLimitLocked` : supprimer `if gcSavedMemLimit != math.MaxInt64`),
- `M-PROP-5` (`adapters/exitnorm.go::NormalizeExitCode` : retourner `domain.ErrCodeOK` quand `exitCode == 1`),
- `M-PROP-6` (`scheduler/scheduler.go::acquireTargetLocks` : retirer l'acquisition de `s.gpuLocalSem` ; détectée via deux cibles `gpu-cuda` légères concurrentes, que `heavyLocalSem` ne sérialise pas).
*(Review Focus #5 : `ZeroThirdPartyDeps` et absence de `Cockpit/go.sum` vérifiés.)*

Expected: PASS — toutes suites vertes, `0` `//nolint` dans `CPU/`, `0` `go.sum` dans `Cockpit/`, `6/6` mutations détectées.

- [ ] **Étape 4 : Rédiger `.agents/skills/verify-formal-states/SKILL.md` sans placeholder**

Respecter le gabarit exact de `EX-F12.1` en couvrant les 6 fichiers sources et `M-PROP-1..6`.

- [ ] **Étape 5 : Commit**

```powershell
git add CPU/go.mod CPU/go.sum CPU/internal/fibonacci/fibonacci_property_test.go CPU/internal/fibonacci/memory/gc_control.go CPU/internal/fibonacci/memory/gc_control_rapid_test.go CPU/internal/fibc/merkle_rapid_test.go CPU/internal/bigfft/ntt_kernels_rapid_test.go Cockpit/internal/adapters/exitnorm_fuzz_test.go Cockpit/internal/scheduler/scheduler_fuzz_test.go .agents/skills/verify-formal-states/SKILL.md
git commit -m "test(formal): migrate CPU to rapid, add 0-dep Cockpit fuzz state machines, and verify-formal-states skill"
```

---

### Task 14 (`T14`, Phase 4.3) : Model checking `TLA+` (`TLC`) + diagrammes `stateDiagram-v2` + skill `verify-formal-concurrency`

**Exigences couvertes :** `EX-F10.1`, `EX-F10.2`, `EX-F10.3`, `EX-F11.1`, `EX-F12.1` (`verify-formal-concurrency`)
**Dépendances :** `T3` (`scheduler.go`, `wsl_supervisor.py`, `proc_windows.go` durcis), `T12` (`tla2tools.jar` épinglé dans `formal/tools.env` + `bootstrap`), `T13` (contrat GoDoc `GCController`).

**Files:**
- Create: `formal/tla/GCController.tla`, `formal/tla/GCController.cfg`, `formal/tla/GCController_SharedBug.cfg`
- Create: `formal/tla/CockpitScheduler.tla`, `formal/tla/CockpitScheduler.cfg`
- Create: `formal/tla/ProcessSupervision.tla`, `formal/tla/ProcessSupervision.cfg`
- Create: `.agents/skills/verify-formal-concurrency/SKILL.md`

**Interfaces:**
- Consumes: `tla2tools.jar` (OpenJDK 21, `T12`), contrat mono-goroutine `gc_control.go` (`T13`), `scheduler.go` + `wsl_supervisor.py` + `proc_windows.go` (`T3`).
- Produces: 3 spécifications `TLA+` vérifiées par `TLC` en `< 25 s` cumulés (sans `-deadlock` via `StutterWhenAllDone`), configuration diagnostique `GCController_SharedBug.cfg` (reproduction 4 étapes) et skill `.agents/skills/verify-formal-concurrency/SKILL.md` avec diagrammes `stateDiagram-v2` normatifs (`<= 20` transitions, classe `violation`).

- [ ] **Étape 1 : Écrire les 3 spécifications `TLA+` et leurs fichiers `.cfg`**

1. `formal/tla/GCController.tla` + `.cfg` + `GCController_SharedBug.cfg` (`EX-F10.1`) : pas atomiques `BeginCAS`, `BeginCritical`, `EndCAS`, `EndCritical`, `RunDeferredGC`, `PanicAndDeferEnd`, `StutterWhenAllDone` (`N = 3` contrôleurs distincts, `Modes = {"auto", "aggressive"}`, `Sizes = {1, 2}`, `UserLimit ∈ {TRUE, FALSE}`). Invariants `Safety` (`TypeOK`, `DepthMatchesActive`, `GCDisabledWhileActive`, `RestoredWhenIdle`, `UserLimitPreserved`, `SafeLimitMonotonic`) et `Liveness` (`EventuallyRestored`, `AggressiveTriggersDeferredGC` sous `WF_vars(Next)`). `GCController_SharedBug.cfg` autorise le partage d'une même instance par 2 goroutines et doit échouer en 4 étapes (`RestoredWhenIdle` brisé).
2. `formal/tla/CockpitScheduler.tla` + `.cfg` (`EX-F10.2`) : pas atomiques fidèles à [scheduler.go](Cockpit/internal/scheduler/scheduler.go) intégrant le correctif `EX-B8.3` (`MaxWorkers = 2`, `MaxQueued = 2`, 3 jobs hétérogènes dont 2 `gpu-cuda` lourds, 3 moteurs, `StutterWhenAllDone`). `Safety` (`NoMutualExclusionViolation`, `ValidStatusTransitions`, `NoBuildPersisted`, `AtMostOnceComputePersist`, `ShutdownColabSafetyNetComplete`) et `Liveness` (`AllJobsEventuallyTerminate`, `AllLocksEventuallyFree`, `ShutdownEventuallyCompletes`).
3. `formal/tla/ProcessSupervision.tla` + `.cfg` (`EX-F10.3`) : pas atomiques fidèles à `proc.go`/`proc_windows.go`/`proc_unix.go`/`colab.go`/`wsl_supervisor.py` intégrant `--grace-seconds` (`EX-B4.1`/`EX-B4.2`) et Nested Job Object (`EX-B8.1`/`EX-B8.2`) sur horloge logique 4 jalons (`t0`, `t5s`, `t8s`, `t35s`/`t38s`). `Safety`/`Liveness` (`NoOrphanedProcessGroup`, `SpillDirCleanedOnNormalOrCancelExit`, `ColabSessionBoundedLeakFree`).

- [ ] **Étape 2 : Exécuter `TLC` sur les 3 modèles, la config diagnostique et les 3 mutations `M-TLA-1..3`**

```powershell
$jar = Join-Path $env:LOCALAPPDATA 'fib-formal-tools\tla2tools.jar'
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) 'fib-tlc-states'
foreach ($m in 'GCController','CockpitScheduler','ProcessSupervision') {
  java -XX:+UseParallelGC -cp $jar tlc2.TLC -workers auto -metadir $tmp -config "formal/tla/$m.cfg" "formal/tla/$m.tla"
  if ($LASTEXITCODE -ne 0) { throw "TLC FAIL on $m" }
}
java -XX:+UseParallelGC -cp $jar tlc2.TLC -workers auto -metadir $tmp -config formal/tla/GCController_SharedBug.cfg formal/tla/GCController.tla
if ($LASTEXITCODE -eq 0) { throw 'GCController_SharedBug.cfg aurait du produire un contre-exemple' }
```

Valider sur copies temporaires que `M-TLA-1` (suppression garde `IF gcActiveDepth = 0`), `M-TLA-2` (inversion `heavyLocalSem` -> `gpuLocalSem` pour un seul des deux jobs `gpu-cuda` lourds, détectée par `Deadlock reached`) et `M-TLA-3` (suppression `WSLReceiveEOFAndSIGTERM`) échouent chacune avec contre-exemple TLC (`EX-F11.1`).

Expected: 3/3 modèles principaux PASS en `< 25 s` cumulés, `GCController_SharedBug.cfg` reproduit la fuite en 4 étapes, `3/3` mutations détectées.

- [ ] **Étape 3 : Rédiger `.agents/skills/verify-formal-concurrency/SKILL.md` avec diagrammes `stateDiagram-v2`**

Inclure toutes les sections obligatoires de `EX-F12.1`, les 7 fichiers couverts, `M-TLA-1..3`, et les diagrammes Mermaid `stateDiagram-v2` normatifs (`<= 20` transitions, guillemets autour de parenthèses/crochets, classe `violation` rouge et tableau étape -> action code -> état -> invariant, dont le constat historique `Shutdown()` <-> `colabTouched` corrigé en `T3` et le contre-exemple 4 étapes `GCController_SharedBug.cfg`).

- [ ] **Étape 4 : Vérifier encodage UTF-8 sans BOM et LF strict sur `formal/tla/` et le skill**

```powershell
$files = Get-ChildItem formal/tla/*, .agents/skills/verify-formal-concurrency/SKILL.md
foreach ($f in $files) {
  $b = [System.IO.File]::ReadAllBytes($f.FullName)
  if ($b.Length -ge 3 -and $b[0] -eq 0xEF -and $b[1] -eq 0xBB -and $b[2] -eq 0xBF) { throw "BOM in $($f.FullName)" }
  if ($b -contains 0x0D) { throw "CRLF in $($f.FullName)" }
}
```

Expected: PASS (`0` BOM, `0` CRLF).

- [ ] **Étape 5 : Commit**

```powershell
git add formal/tla .agents/skills/verify-formal-concurrency/SKILL.md
git commit -m "feat(formal): add TLA+ TLC concurrency models, SharedBug witness, and verify-formal-concurrency skill"
```

---

### Task 15 (`T15`, Phase 4.4) : Intégration `verify-formal`, harnais `14/14` mutations, `Makefile`, `sync_commit` et porte monorepo complète

**Exigences couvertes :** `EX-F1.1` (clôture), `EX-F1.2` (clôture), `EX-F2.2`, `EX-F3.1`, `EX-F12.1` (`sync_commit` final)
**Dépendances :** `T6`, `T7`, `T12`, `T13`, `T14`.

**Files:**
- Create: `formal/scripts/verify-formal.ps1`, `formal/scripts/verify-formal.sh`, `formal/scripts/test-mutations.ps1`
- Modify: [Makefile](Makefile) (ajout cible `verify-formal`)
- Modify: `.agents/skills/verify-formal-arith/SKILL.md`, `.agents/skills/verify-formal-states/SKILL.md`, `.agents/skills/verify-formal-concurrency/SKILL.md` (épinglage `sync_commit` final)

**Interfaces:**
- Consumes: `formal/scripts/bootstrap.{ps1,sh}`, `formal/smt/gen_smt.go`, 4 `.smt2` (`T12`), suites `rapid`/`testing.F` (`T13`), 3 `.tla`/`.cfg` (`T14`), `scripts/check.ps1` (`T6`).
- Produces: porte formelle unique `powershell -File formal\scripts\verify-formal.ps1` / `make verify-formal` (`< 60 s`, `0 CU / 0 USD`) et harnais `powershell -File formal\scripts\test-mutations.ps1` exigeant `14/14` mutations détectées sur copies temporaires.

- [ ] **Étape 1 : Écrire `formal/scripts/verify-formal.{ps1,sh}` et ajouter la cible `verify-formal` dans `Makefile`**

1. `formal/scripts/verify-formal.ps1` (ASCII 7-bit pur, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `InvariantCulture`, LF strict) et `formal/scripts/verify-formal.sh` enchaînent : (a) `go run formal/smt/gen_smt.go --check`, (b) `z3` sur les 4 `.smt2` en exigeant `>= 1` ligne `'unsat'` et `0` autre sortie (`< 10 s`), (c) `go test -C CPU -race` sur les suites `rapid` + `go test -C Cockpit -race` sur les corpus seeds puis deux invocations séparées `-fuzz '^FuzzNormalizeExitCode$' -fuzztime 2s` et `-fuzz '^FuzzSchedulerStateMachine$' -fuzztime 2s` (`< 20 s` ; Go refuse `-fuzz` si le motif matche plus d'une cible), (d) `TLC` sur les 3 `.tla`/`.cfg` (`< 25 s`), (e) zéro écriture dans `CPU/`/`GPU/`/`Colab/`/`Cockpit/`, zéro appel facturable (`0 CU / 0 USD`, budget total `< 60 s`, `EX-F2.2`).
2. Ajouter la cible `.PHONY: ... verify-formal` et `## verify-formal:` appelant `bash formal/scripts/verify-formal.sh` dans [Makefile](Makefile).

- [ ] **Étape 2 : Écrire `formal/scripts/test-mutations.ps1` couvrant les 14 mutations normatives**

Implémenter `formal/scripts/test-mutations.ps1` (ASCII 7-bit pur, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, parsing `InvariantCulture`, LF strict, `EX-F3.1`, *Review Focus #5*) qui exécute dans un répertoire isolé sous `[System.IO.Path]::GetTempPath()` (avec `try { ... } finally { Remove-Item ... }` garantissant le nettoyage même sur erreur, et `0` modification du working tree) les **14 mutations exactes** du catalogue [PRD.md §5.4.5](PRD.md#545-catalogue-normatif-des-14-mutations-obligatoires) :
- `M-SMT-1..5` (cassure appliquée à l'encodage SMT de la fonction dans une copie du `.smt2` : `sat` attendu ; la même cassure sur le fichier Go doit faire échouer `gen_smt.go --check`),
- `M-PROP-1..4` (chaque fichier Go muté est écrit dans `%TEMP%` et injecté via `go test -C CPU -overlay <temp_overlay.json>` : doit faire échouer `TestMerkleBuilderRapid` ou `TestGCControllerRapid`),
- `M-PROP-5..6` (chaque fichier Go muté est écrit dans `%TEMP%` et injecté via `go test -C Cockpit -overlay <temp_overlay.json>`, évitant toute copie récursive de `Cockpit/web/node_modules` : doit faire échouer `FuzzNormalizeExitCode` ou `FuzzSchedulerStateMachine`),
- `M-TLA-1..3` (chaque mutation `.tla` doit faire échouer `TLC` avec contre-exemple).
Le script sort avec code `0` **uniquement** si `14/14` mutations échouent comme attendu et si `git status --porcelain` est inchangé.

- [ ] **Étape 3 : Exécuter `verify-formal.ps1`, `test-mutations.ps1` (`14/14`), l'audit PowerShell 5.1 sur `formal/scripts/*.ps1` et `scripts/check.ps1` complet**

```powershell
$env:GOTOOLCHAIN = 'local'
foreach ($f in Get-ChildItem formal/scripts/*.ps1) {
  $b = [System.IO.File]::ReadAllBytes($f.FullName)
  $t = [System.Text.Encoding]::ASCII.GetString($b)
  if (($b | Where-Object { $_ -ge 0x80 -or $_ -eq 0x0D }).Count -gt 0) { throw "Non-ASCII/CRLF in $($f.Name)" }
  if ($t -notmatch 'Set-StrictMode\s+-Version\s+Latest' -or $t -notmatch 'InvariantCulture') { throw "PS5.1 rule violation in $($f.Name)" }
}
powershell -File formal\scripts\verify-formal.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File formal\scripts\test-mutations.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
if (git status --porcelain -- CPU GPU Colab Cockpit) { throw 'Working tree sali apres test-mutations.ps1' }
powershell -File scripts\check.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

Expected: PASS — `formal/scripts/*.ps1` conformes PS 5.1 ASCII/LF, `verify-formal.ps1` `< 60 s`, `test-mutations.ps1` `14/14` mutations détectées avec working tree propre, `scripts\check.ps1` complet (racine + `CPU` + `GPU` + `Colab` 0 CU + `Cockpit` 0 CU + `interop`) vert.

- [ ] **Étape 4 : Commit d'intégration puis épinglage `sync_commit` dans les 3 skills locaux**

```powershell
git add formal/scripts/verify-formal.ps1 formal/scripts/verify-formal.sh formal/scripts/test-mutations.ps1 Makefile
git commit -m "feat(formal): add verify-formal gate, 14/14 mutation harness, and Makefile target"
```

Récupérer `$sha = (git rev-parse HEAD).Trim()`, inscrire ce SHA complet dans le champ `sync_commit` (et la commande `git diff <sync_commit>..HEAD -- <fichiers>`) des 3 skills `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md` (`EX-F3.1`, `EX-F12.1`), vérifier que `git diff` sur les fichiers couverts est vide, puis commiter l'épinglage :

```powershell
git add .agents/skills/verify-formal-arith/SKILL.md .agents/skills/verify-formal-states/SKILL.md .agents/skills/verify-formal-concurrency/SKILL.md
git commit -m "docs(formal): pin verified sync_commit in all three verify-formal skills"
```

---

## Matrice de traçabilité complète (`76/76` `EX-*`)

| Exigence | Phase | Tâche | Preuve / test principal |
| --- | --- | --- | --- |
| `EX-B1.1` | 1a | `T1` | `git grep` `.github/workflows` vide + `verify_docs.go` Règle 5 |
| `EX-B1.2` | 1a | `T1` | Revue prose locale (`README.md`, `SAD.md`, 6 `.md` `CPU/`, `GPU/README.md`, `.golangci.yml`, `tools.env`) |
| `EX-B1.3` | 1a | `T1` | `CPU/internal/invariants_test.go` `TestInvariantCheckersRejectViolations` (2 liens brisés) |
| `EX-B2.1` | 1b | `T2` | `TestNormalizeExitCode_CtxPriorityAndSignals` |
| `EX-B2.2` | 1b | `T2` | `TestNormalizeFailureCode_NeverOK` (`verify`, `colab`, `gpu`) |
| `EX-B2.3` | 1b | `T2` | `TestNormalizeFailureCode_NeverOK` (`verifyWithFibCalc` stdout vide) |
| `EX-B3.1` | 1b | `T2` | `TestNormalizeExitCode_NoFalsePositives` (`[worker] phase=...`) |
| `EX-B3.2` | 1b | `T2` | `TestNormalizeExitCode_CtxPriorityAndSignals` (`130`/`137`/`143` sur 3 moteurs) |
| `EX-B3.3` | 1b | `T2` | `TestNormalizeExitCode_NoFalsePositives` (`ram`/`space`/`/tmp`/`auth`) |
| `EX-B4.1` | 1b | `T3` | `TestWSLSupervisorGraceSecondsAndOuterMargin` (Python `--grace-seconds`) |
| `EX-B4.2` | 1b | `T3` | `TestWSLSupervisorGraceSecondsAndOuterMargin` (`outerGrace = innerGrace + 3s`) |
| `EX-B5.1` | 1b | `T3` | `TestWSLSupervisorRejectsIntermediateSymlinkAndReportsCleanupError` (`realpath`) |
| `EX-B5.2` | 1b | `T3` | `TestWSLSupervisorRejectsIntermediateSymlinkAndReportsCleanupError` (`safe_cleanup` + `deleteWSLCheckpoint`) |
| `EX-B6.1` | 1b | `T2` | `TestValidateStateFileIDAndConfinedPaths` (`ValidateStateFileID`) |
| `EX-B6.2` | 1b | `T2` | `TestValidateStateFileIDAndConfinedPaths` (`os.Root` `profiles/` & `leases/`) |
| `EX-B7.1` | 1b | `T2` | `TestRunProcessSanitizesEnv` (`BuildSanitizedEnv`) |
| `EX-B7.2` | 1b | `T2` | `TestDiscoverySanitizesEngineEnv` (`discovery.go`) |
| `EX-B8.1` | 1b | `T3` | `TestWindowsNestedJobObjectKillsGrandchild` (`InitProcessSupervision`) |
| `EX-B8.2` | 1b | `T3` | `TestWindowsNestedJobObjectKillsGrandchild` + `NoUnsafeImports` |
| `EX-B8.3` | 1b | `T3` | `TestShutdownColabTouchedRaceInvokesOrphanStop` |
| `EX-B9.1` | 2a | `T5` | `TestErrorCodeForAllTypedErrors` + `TestFibCalcMachineStderrErrorLine` |
| `EX-B9.2` | 2a | `T5` | `TestGPUClassifyErrorCodeAndJSONErrorReport` |
| `EX-B9.3` | 2a | `T5` | `TestColabClassifyErrorCodeAndJSONErrorReport` |
| `EX-B9.4` | 2a | `T5` | `TestExtractStructuredErrorCodePriority` |
| `EX-B10.1` | 2a | `T5` | `TestGPUClassifyErrorCodeAndJSONErrorReport` + `TestColabClassifyErrorCodeAndJSONErrorReport` (`ExitTimeout == 5`) |
| `EX-B11.1` | 2b | `T6` | `go run scripts/verify_invariants.go --module all --self-test` |
| `EX-B11.2` | 2b | `T6` | 4 suites `*/internal/invariants_test.go` + `git diff --shortstat` (`>= 2 500` LOC réduites) |
| `EX-B11.3` | 2b | `T6` | `powershell -File scripts\check.ps1 -RootOnly` |
| `EX-B12.1` | 2c | `T7` | `TestLoadPrivateKey_64ByteHexSeedWithoutNewline` + `TestCompareCerts_CanonicalDiffNamesAndSharedPrimes` |
| `EX-B12.2` | 2c | `T7` | `go run scripts/verify_docs.go` (Règle 7) + `--self-test` (4 témoins négatifs) |
| `EX-C1.1` | 1c | `T4` | `TestEstimateMemoryUsage_NTTSegmentsAndMonotonicity` + `TestCompactModeReachableAt100B` |
| `EX-C1.2` | 1c | `T4` | `TestNTTBudgetKneeAlignedWithBigfft` (`DefaultNTTThresholdWords()`) |
| `EX-C1.3` | 1c | `T4` | `TestNTTBudgetKneeAlignedWithBigfft` + miroirs `Colab`/`Cockpit` + docs + addendum `ADR-0017 D4` |
| `EX-C2.1` | 3a | `T8` | Compilation `DoublingStepExecutor` unifié + `go test -C CPU -race ./internal/fibonacci/...` |
| `EX-C2.2` | 3a | `T8` | `git grep` 0 symbole legacy + conservation symboles partagés + `-tags purego` |
| `EX-C2.3` | 3a | `T8` | 4 tests migrés (`ANOM-03`, `A-17`, `-race`) sur `executeTakahashiStepFFT` + addendum `ADR-0015` |
| `EX-C3.1` | 3b | `T9` | `CPU/internal/arch_test.go` (`24/50`) + `go run scripts/verify_docs.go` Règle 3 |
| `EX-C3.2` | 3b | `T9` | Suppression 4 fichiers scientifiques + `go test -C CPU ./internal/{cli,tui,fibonacci,orchestration}` |
| `EX-C4.1` | 3b | `T9` | `TestFormatScientific_DecadeCarryAndExactMidpointFallback` + `TestAppendScientificWords_ZeroAllocs` |
| `EX-C4.2` | 3b | `T9` | `TestFormatScientificWords_ParityWithFormatScientific61` + `verify_docs.go` Règle 7 `sci61.go` |
| `EX-C5.1` | 3c | `T10` | `TestFinalizeStrategyResult_PreservesExplicitFlagsWithoutPollutingProfile` |
| `EX-C6.1` | 3c | `T10` | `TestCompleteStrategy_ABBA3RoundsAndHonestConfidence` |
| `EX-C6.2` | 3c | `T10` | `TestCompleteStrategy_ABBA3RoundsAndHonestConfidence` (`1.0`/`0.67`/`0.33`) |
| `EX-C6.3` | 3c | `T10` | `TestProfileVersion6InvalidatesV5` (`CurrentProfileVersion == 6`) |
| `EX-C7.1` | 3c | `T10` | `TestFastStrategy_NonZeroStrassenAndCappedConfidence` |
| `EX-C7.2` | 3c | `T10` | `TestDefaultStrassenThresholdBitsMatchesConstant` (`1024`) |
| `EX-C8.1` | 3c | `T11` | `TestFFTThresholdParityBetweenFastAndMatrix` |
| `EX-C8.2` | 3c | `T11` | `TestBigfftMulSqrToContext_CancelAndCompact` (plancher `1800` préservé sur `bigfft.Mul`/`Sqr`) |
| `EX-C9.1` | 3c | `T11` | `TestBigfftMulSqrToContext_CancelAndCompact` (5 fonctions `*Context` + `*CachedWithBumpContext`) |
| `EX-C9.2` | 3c | `T11` | `TestMatrixExpNTT_CompactAndCancel` + `TestMultiplyTestHonorsContext` |
| `EX-F1.1` | 4.0 | `T12` (`T13`–`T15`) | Présence complète de `formal/` et `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md` |
| `EX-F1.2` | 4.0 | `T12` (`T15`) | `scripts/check.ps1` (DAGs, `0` `go.sum`, `PowerShell51Rules`, UTF-8 LF) |
| `EX-F2.1` | 4.0 | `T12` | `powershell -File formal\scripts\bootstrap.ps1` (SHA-256 `Z3` + `tla2tools.jar` hors-git) |
| `EX-F2.2` | 4.4 | `T15` | `powershell -File formal\scripts\verify-formal.ps1` (`< 60 s`, `0 CU / 0 USD`) + `Makefile` |
| `EX-F3.1` | 4.4 | `T15` | `powershell -File formal\scripts\test-mutations.ps1` (`14/14`) + `sync_commit` + `ast_lock.json` |
| `EX-F4.1` | 4.1 | `T12` | `z3 formal/smt/ntt_arith.smt2` (`unsat`) |
| `EX-F4.2` | 4.1 | `T12` | `z3 formal/smt/garner_192.smt2` (`unsat`) |
| `EX-F4.3` | 4.1 | `T12` | `z3 formal/smt/oracle_bitlen.smt2` (`unsat`) |
| `EX-F4.4` | 4.1 | `T12` | `z3 formal/smt/memory_sat.smt2` (`unsat`) |
| `EX-F5.1` | 4.1 | `T12` | `go run formal/smt/gen_smt.go --check` (0 dérive vs `formal/smt/ast_lock.json`) |
| `EX-F6.1` | 4.1 | `T12` | Documentation chaîne `.s` + hypothèses `(H1)`/`(H2)` dans `verify-formal-arith/SKILL.md` |
| `EX-F6.2` | 4.1 | `T12` (`T15`) | Mutations `M-SMT-1..5` (`sat`) |
| `EX-F7.1` | 4.2 | `T13` | `CPU/go.mod` (`rapid` remplace `gopter`), `0` `//nolint` (`TestRepoInvariants/NoUnjustifiedNolint`) |
| `EX-F7.2` | 4.2 | `T13` | `ZeroThirdPartyDeps` sur `Cockpit/` + absence de `Cockpit/go.sum` |
| `EX-F8.1` | 4.2 | `T13` | `TestMerkleBuilderRapid` (`CPU/internal/fibc/merkle_rapid_test.go`) |
| `EX-F8.2` | 4.2 | `T13` | `TestGCControllerRapid` + GoDoc mono-goroutine (`gc_control.go`) |
| `EX-F8.3` | 4.2 | `T13` | `fibonacci_property_test.go` (`rapid.Check`) + `TestNTTKernelsASMVsBaselineRapid` |
| `EX-F8.4` | 4.2 | `T13` (`T15`) | Mutations `M-PROP-1..4` |
| `EX-F9.1` | 4.2 | `T13` | `FuzzNormalizeExitCode` (`Cockpit/internal/adapters/exitnorm_fuzz_test.go`) |
| `EX-F9.2` | 4.2 | `T13` | `FuzzSchedulerStateMachine` (`Cockpit/internal/scheduler/scheduler_fuzz_test.go`) |
| `EX-F9.3` | 4.2 | `T13` (`T15`) | Mutations `M-PROP-5..6` |
| `EX-F10.1` | 4.3 | `T14` | `TLC` `GCController.tla/.cfg` PASS + `GCController_SharedBug.cfg` FAIL (4 étapes) |
| `EX-F10.2` | 4.3 | `T14` | `TLC` `CockpitScheduler.tla/.cfg` PASS (sans `-deadlock`) |
| `EX-F10.3` | 4.3 | `T14` | `TLC` `ProcessSupervision.tla/.cfg` PASS |
| `EX-F11.1` | 4.3 | `T14` (`T15`) | Mutations `M-TLA-1..3` |
| `EX-F12.1` | 4.1–4.4 | `T12`–`T15` | 3 skills `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md` complets + `stateDiagram-v2` |

---

## Portes de sortie par phase

Toutes les commandes ci-dessous sont compatibles Windows PowerShell 5.1 (sans `&&` ni `||`, avec `$env:GOTOOLCHAIN = 'local'`).

### Porte Phase 1 (après `T1`..`T4`)

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -File scripts\check.ps1 -RootOnly; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Cockpit -race ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU -race ./internal/fibonacci/... ./internal/bigfft ./internal/config; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C Colab -race ./internal/remoteprobe; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
foreach ($m in 'CPU','GPU','Colab','Cockpit') {
  go test -C $m ./internal -count=1 -run TestRepoInvariants/MarkdownLinksValid; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}
```

### Porte Phase 2 (après `T5`..`T7`)

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -File scripts\check.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-interop.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-wasm-verifier.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts/verify_docs.go --self-test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts/verify_invariants.go --module all --self-test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

### Porte Phase 3 (après `T8`..`T11`)

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -File CPU\scripts\check.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -C CPU -tags purego ./...; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$env:GOARCH = '386'; go build -C CPU ./...; $rc = $LASTEXITCODE; Remove-Item Env:GOARCH; if ($rc -ne 0) { exit $rc }
go run scripts/verify_docs.go; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\test-interop.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

### Porte Phase 4 (après `T12`..`T15`)

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -File formal\scripts\bootstrap.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File formal\scripts\verify-formal.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File formal\scripts\test-mutations.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
powershell -File scripts\check.ps1; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```
