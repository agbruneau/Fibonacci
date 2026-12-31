---
name: verify-formal-concurrency
description: "Vérifie formellement par model checking TLA+ (TLC) la sûreté et la vivacité de GCController, CockpitScheduler et ProcessSupervision (Windows Nested Job Objects et wsl_supervisor.py)."
---

# verify-formal-concurrency

- **Propriété :** Les entrelacements concurrents de `GCController`, de `CockpitScheduler` (incluant `Shutdown()` ↔ `colabTouched`) et de `ProcessSupervision` (Windows Nested Job Objects, `wsl_supervisor.py` et grâce coopérative `--grace-seconds`) respectent leurs invariants d'exclusion mutuelle, de restauration `GOGC`/`GOMEMLIMIT`, de non-fuite de groupes de processus/sessions Colab et de vivacité sans interblocage.
- **Préjudice évité :** Fuite permanente `GOGC = -1` sur partage ou panique, interblocage AB-BA sur les sémaphores `heavyLocalSem`/`gpuLocalSem` de `CockpitScheduler`, omission silencieuse de `ColabStop(orphans)` lors d'un `Shutdown()` expirant avant `wg.Wait()`, ou groupe de processus orphelin dans WSL2/Windows après crash ou annulation.
- **Outil et version :** `TLA+` `TLC 1.8.0` sur OpenJDK 21 (`tla2tools.jar` épinglé avec SHA-256 dans `formal/tools.env` et installé hors dépôt via `formal/scripts/bootstrap.ps1` / `bootstrap.sh`).

## Périmètre et synchronisation

- **Fichiers et symboles couverts :**
  - `CPU/internal/fib/gc_control.go` :: `GCController`, `begin`, `end`, `WithGC`, `applyOrRaiseSafeLimitLocked`
  - `Cockpit/internal/scheduler/scheduler.go` :: `Scheduler`, `SubmitCompute`, `SubmitBuild`, `dispatchLoop`, `acquireTargetLocks`, `runSingleTarget`, `Shutdown`, `hasActiveColabTargetLocked`
  - `Cockpit/internal/adapters/proc.go` :: `RunProcess`, `BuildWSLSupervisedCommand`, `awaitProcessWithCancel`, `DefaultWSLGracePeriod`, `WSLSupervisorOuterMargin`
  - `Cockpit/internal/adapters/proc_windows.go` :: `InitProcessSupervision`, `newPreallocatedJobObject`, `(*localJob).attach`, `(*localJob).terminate`
  - `Cockpit/internal/adapters/proc_unix.go` :: `configureLocalProcess`, `configureColabProcess`, `(*localJob).terminate`, `signalColabBreak`
  - `Cockpit/internal/adapters/colab.go` :: `ColabGracePeriod`, `executeColab`, `ColabStop`
  - `Cockpit/internal/adapters/embedded/wsl_supervisor.py` :: `parse_args` (`--grace-seconds`), `watch_stdin`, `terminate_group`, `safe_cleanup`
  - `formal/tla/GCController.tla`, `formal/tla/GCController.cfg`, `formal/tla/GCController_SharedBug.cfg`, `formal/tla/CockpitScheduler.tla`, `formal/tla/CockpitScheduler.cfg`, `formal/tla/ProcessSupervision.tla`, `formal/tla/ProcessSupervision.cfg`
- **Commit de synchronisation (`sync_commit`) :** `f17fec444627a1ebeee547152cc8ef0e7582cac9`
- **Contrôle de dérive :**

```powershell
git diff f17fec444627a1ebeee547152cc8ef0e7582cac9..HEAD -- CPU/internal/fib/gc_control.go Cockpit/internal/scheduler/scheduler.go Cockpit/internal/adapters/proc.go Cockpit/internal/adapters/proc_windows.go Cockpit/internal/adapters/proc_unix.go Cockpit/internal/adapters/colab.go Cockpit/internal/adapters/embedded/wsl_supervisor.py
```

## Exécution

Installer l'outillage épinglé hors dépôt puis lancer `tlc2.TLC` (sans `-deadlock`, avec `-metadir` dans `%TEMP%`, `< 25 s` cumulés) sur les trois modèles principaux et vérifier le contre-exemple attendu sur `GCController_SharedBug.cfg` :

```powershell
powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1
$jar = Join-Path $env:LOCALAPPDATA 'fib-formal-tools\tla2tools.jar'
$meta = Join-Path ([System.IO.Path]::GetTempPath()) 'fib-tlc-states'
New-Item -ItemType Directory -Force -Path $meta | Out-Null
Push-Location formal\tla
try {
  foreach ($m in 'GCController','CockpitScheduler','ProcessSupervision') {
    java -XX:+UseParallelGC -cp $jar tlc2.TLC -workers auto -metadir $meta -config "$m.cfg" "$m.tla"
    if ($LASTEXITCODE -ne 0) { throw "TLC FAIL on $m" }
  }
  java -XX:+UseParallelGC -cp $jar tlc2.TLC -workers auto -metadir $meta -config GCController_SharedBug.cfg GCController.tla
  if ($LASTEXITCODE -eq 0) { throw 'GCController_SharedBug.cfg should have failed in ~4 steps' }
} finally {
  Pop-Location
  Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $meta
}
```

Retourne `0` en succès (3/3 modèles principaux PASS sans `-deadlock`, `GCController_SharedBug.cfg` FAIL) et `!= 0` en échec.

## Bornes et hypothèses

- **Vérifié sous :**
  - `formal/tla/GCController.tla` (`GCController.cfg`, `44 199` états) : `N = 3` contrôleurs distincts (`AllowShare = FALSE`), `Modes = {"auto", "aggressive"}`, `Sizes = {1, 2}`, `userLimit` dans `{TRUE, FALSE}`, étapes atomiques `BeginCAS`, `BeginCritical`, `PanicAndDeferEnd`, `EndCAS`, `EndCritical`, `RunDeferredGC`, `StutterWhenAllDone` ; sûreté (`TypeOK`, `DepthMatchesActive`, `GCDisabledWhileActive`, `RestoredWhenIdle`, `UserLimitPreserved`, `SafeLimitMonotonic`) et vivacité (`EventuallyRestored`, `AggressiveTriggersDeferredGC`). `GCController_SharedBug.cfg` (`AllowShare = TRUE`, 2 goroutines sur `"c1"`) est exécuté automatiquement en répertoire temporaire par `verify-formal.{ps1,sh}` et prouve la rupture historique en 4 étapes ; dans le code Go, `begin() bool` + `if gc.begin() { defer gc.end() }` élimine désormais la fuite par construction (`TestGCController_SharedInstanceConcurrentWithGC_NoLeak`).
  - `formal/tla/CockpitScheduler.tla` (`CockpitScheduler.cfg`, `35 364` états) : `MaxWorkers = 2`, `MaxQueued = 2`, 3 jobs hétérogènes (`j1` `gpu-cuda` lourd, `j2` multi-cible `gpu-cuda` lourd + `colab`, `j3` build `gpu`), 3 moteurs (`cpu`, `gpu`, `colab`), scénarios `normal`/`cancel_one`/`shutdown`, verrou `engineBuildMu` (`ctxRWMutex` writer-preference annulable par contexte), exclusion mutuelle réelle sur états actifs (`targetPC[t] = "running"` et `buildPC = "running"`), ordre `heavyLocalSem -> gpuLocalSem -> colabSem`, correctif `EX-B8.3` dans `ShutdownStart` et `ShutdownColabOrphanStop`, détection réelle d'interblocage via `StutterWhenAllDone` (sans `-deadlock`).
  - `formal/tla/ProcessSupervision.tla` (`ProcessSupervision.cfg`, `136` états) : plateformes `windows`/`posix`, modes `local`/`wsl`/`colab_coop`, jalons logiques `{0, 5, 8, 35, 38}` (`--grace-seconds` 5 s / 35 s et marge Go +3 s -> 8 s / 38 s), Windows Nested Job Objects (`InitRootSupervision`, `PreallocateAndStart`, `SpawnGrandchild`, `AttachJobObject`), watchdog `stdin` (`WSLReceiveEOFAndSIGTERM`), `WSLEscalateSIGKILL`/`WSLWrapperNormalExit` rendant `GoOuterTimeoutKill` atteignable en mode `wsl`, `safe_cleanup`, phase `fallback_stop` (`ColabFallbackStop`), `CockpitCrash`, 4 invariants et 2 propriétés de vivacité (`EventualExit`, `ColabSessionReleased`).
- **Hypothèses :** Chaque `*GCController` reste détenu par une seule goroutine (`gc_control.go` GoDoc) ; sous Windows 8+, les Nested Job Objects propagent `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` aux enfants et petits-enfants sans drapeau `BREAKAWAY`.
- **Hors portée :** Temps continu réel sous milliseconde, pannes réseau Colab au-delà de `teardownTimeout = 30s`, et propriétés arithmétiques/AST couvertes par `verify-formal-arith` et `verify-formal-states`.

## Interpréter un échec

1. Relever dans la sortie `TLC` l'état initial et chaque transition numérotée du contre-exemple jusqu'à l'invariant violé ou `Deadlock reached`.
2. Vérifier si la régression correspond à l'une des trois mutations de référence (`M-TLA-1..3`) ou aux deux contre-exemples normatifs ci-dessous :
   - `M-TLA-1` (`GCController.tla`) : retrait de la garde `IF gcActiveDepth = 0` avant sauvegarde de `gcSavedPercent` -> `BeginCritical` d'un 2e contrôleur capture `GOGC = -1`, brisant `RestoredWhenIdle` au retour à l'état inactif.
   - `M-TLA-2` (`CockpitScheduler.tla`) : inversion de l'ordre `heavyLocalSem -> gpuLocalSem` sur un seul des deux jobs `gpu-cuda` lourds -> cycle d'attente mutuelle détecté par `TLC` (`Deadlock reached`) sans violer `NoMutualExclusionViolation`.
   - `M-TLA-3` (`ProcessSupervision.tla`) : retrait de `WSLReceiveEOFAndSIGTERM` (watchdog `stdin` désactivé) -> `GoOuterTimeoutKill` après `CancelCtx` (ou `CockpitCrash` en mode WSL2) laisse `wslPgAlive = TRUE`, brisant `NoOrphanedProcessGroup` (dans `ProcessSupervision.tla`, `TLC` détecte déjà la suppression de `WSLReceiveEOFAndSIGTERM` par `Deadlock reached`, l'horloge logique ne pouvant plus avancer sans `wslTermSent`).

### Diagramme de référence : course `Shutdown()` ↔ `colabTouched` (constat historique corrigé par `EX-B8.3`)

```mermaid
stateDiagram-v2
    classDef violation fill:#7f1d1d,stroke:#ef4444,color:#ffffff

    state "SessionColabOrpheline (Invariant ShutdownColabSafetyNetComplete brisé)" as Orpheline

    [*] --> FileAttente : "SubmitCompute(colab)"
    FileAttente --> AttenteVerrous : "dispatchLoop() pop FIFO"
    AttenteVerrous --> ArretCaptureFalse : "Shutdown() lit hadColab=false [avant cancel]"
    ArretCaptureFalse --> ColabActif : "acquireTargetLocks() + colabTouched=true"
    ColabActif --> DelaiArretExpire : "Shutdown() ctx.Done() avant wg.Wait()"
    DelaiArretExpire --> Orpheline : "Shutdown() saute ColabStop(orphans) [hadColab=false]"

    class Orpheline violation
```

| Étape | Action dans le code (`HEAD = e4603dc`, avant `EX-B8.3`) | État après l'étape | Invariant |
| --- | --- | --- | --- |
| 1 | `scheduler.go` `SubmitCompute` + `dispatchLoop` | Job `Running`, goroutine bloquée dans `acquireTargetLocks` | OK |
| 2 | `scheduler.go:313` `Shutdown()` lit `hadColab := s.colabTouched` seul | `closed=true`, `hadColab=false`, `cancels` pas encore invoqués | OK |
| 3 | `scheduler.go:568` `runSingleTarget` pose `s.colabTouched = true` et lance `fibcolab` | Session Colab distante créée, `s.colabTouched=true` | OK |
| 4 | `scheduler.go:334` `ctx.Done()` expire avant `wg.Wait()` puis `:338` `if hadColab` faux | `ColabStop(orphans)` sauté pendant l'arrêt serveur | Brisé (`ShutdownColabSafetyNetComplete`) |

### Contre-exemple `GCController_SharedBug.cfg` (4 transitions, partage d'une instance unique)

```mermaid
stateDiagram-v2
    classDef violation fill:#7f1d1d,stroke:#ef4444,color:#ffffff

    state "FuiteGOGC (RestoredWhenIdle brisé, depth=1, gogc=-1)" as FuiteGOGC

    [*] --> Repos : "begun[c1]=FALSE, depth=0, gogc=100"
    Repos --> G1CasOk : "BeginCAS(g1) [begun[c1]=TRUE, g1=begin_crit]"
    G1CasOk --> G2EndCas : "EndCAS(g2) [begun[c1]=FALSE, g2=end_crit]"
    G2EndCas --> G2EndNoOp : "EndCritical(g2) [depth=0 no-op, g2=done]"
    G2EndNoOp --> FuiteGOGC : "BeginCritical(g1) [depth=1, gogc=-1, begun[c1]=FALSE]"

    class FuiteGOGC violation
```

| Étape | Action dans le code (`CPU/internal/fib/gc_control.go`) | État après l'étape | Invariant |
| --- | --- | --- | --- |
| 1 | `g1` appelle `BeginCAS` (`gc.begun.CompareAndSwap(false, true)`) | `begun[c1]=TRUE`, `pc[g1]="begin_crit"`, `depth=0` | OK |
| 2 | `g2` partageant `c1` appelle `EndCAS` (`gc.begun.CompareAndSwap(true, false)`) | `begun[c1]=FALSE`, `pc[g2]="end_crit"`, `depth=0` | OK |
| 3 | `g2` entre sous `gcGlobalMu` dans `EndCritical` (`gcActiveDepth == 0` no-op) | `pc[g2]="done"`, `begun[c1]=FALSE`, `depth=0` | OK |
| 4 | `g1` entre sous `gcGlobalMu` dans `BeginCritical` (`depth' = 1`, `gogc' = -1`) | `begun[c1]=FALSE`, `pc[g1]="active"`, `depth=1`, `gogc=-1` | Brisé (`RestoredWhenIdle`) |

3. Corriger la cause racine dans le code Go/Python (sans jamais ajouter `-deadlock` ni affaiblir un invariant TLA+).

## Mise à jour après changement voulu

1. Mettre à jour les modèles `formal/tla/*.tla` et configurations `.cfg` pour refléter le nouveau protocole concurrent.
2. Prouver la sensibilité en rejouant `M-TLA-1..3` sur copies temporaires dans `%TEMP%` et vérifier `GCController_SharedBug.cfg`.
3. Confirmer que les 3 modèles principaux passent `TLC` sans `-deadlock` en `< 25 s` cumulés, sans laisser de dossier `states/` dans le dépôt, puis avancer `sync_commit`.
