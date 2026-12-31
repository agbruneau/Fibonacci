---
name: verify-formal-states
description: "Vérifie formellement par tests property-based à états (pgregory.net/rapid et testing.F) la pureté Merkle RFC 6962, le refcount GCController, la parité ASM NTT/arithmétique, la normalisation des codes de sortie et les verrous du CockpitScheduler."
---

# verify-formal-states

- **Propriété :** Les transitions séquentielles et concurrentes de `MerkleBuilder`, `GCController`, les propriétés algébriques de `CPU/internal/fib`, la parité des noyaux ASM NTT/arithmétique vs PureGo, la normalisation `NormalizeExitCode` et les verrous de `Scheduler` préservent leurs invariants d'intégrité, d'isolation de processus et d'exclusion mutuelle sur toute séquence d'actions.
- **Préjudice évité :** Corruption silencieuse de la pile Merkle (`Sum()` impur), acceptation de preuves RFC 6962 tronquées, fuite permanente `GOGC = -1` ou écrasement d'un `GOMEMLIMIT` utilisateur, régression silencieuse d'un noyau assembleur NTT/arithmétique, faux code `OK` sur erreur ou concurrence non protégée sur le GPU CUDA local.
- **Outil et version :** `pgregory.net/rapid v1.3.0` (`CPU/`) + Go stdlib `testing.F` (`Cockpit/`, zéro dépendance tierce et zéro `Cockpit/go.sum`).

## Périmètre et synchronisation

- **Fichiers et symboles couverts :**
  - `CPU/internal/fibc/merkle.go::MerkleBuilder`, `Sum`, `verifyMerkleProofUnchecked` (`CPU/internal/fibc/merkle_rapid_test.go::TestMerkleBuilderRapid`)
  - `CPU/internal/fib/gc_control.go::GCController`, `begin`, `end`, `WithGC`, `applyOrRaiseSafeLimitLocked` (`CPU/internal/fib/arena_gc_test.go::TestGCController_WithGC_ModesAndRestoration`, `TestGCController_ConcurrentWithGC_PanicSafe`, `TestGCController_SharedInstanceConcurrentWithGC_NoLeak`)
  - `CPU/internal/fib/property_test.go::TestCassini_Rapid`, `TestDOcagne_Rapid`, `TestAddition_Rapid`, `TestPell_Rapid`, `TestFastMatrixParity_Rapid` (Tier 2 Fermat FFT exercé via `FFTThreshold = 2048`), `TestNTTParity_Rapid` (Tier 3 NTT + Garner vs Karatsuba via `NTTThresholdLimbs = 64`)
  - `CPU/internal/arith/ntt_kernels_test.go::TestNTTKernelsParity20` & `CPU/internal/arith/kernels_test.go::TestArithKernelsParity` (parité ASM vs PureGo sur les noyaux `ntt_amd64.s`/`ntt_arm64.s`/`arith_amd64.s`/`arith_arm64.s`)
  - `Cockpit/internal/adapters/exitnorm.go::NormalizeExitCode` (`Cockpit/internal/adapters/exitnorm_fuzz_test.go::FuzzNormalizeExitCode`)
  - `Cockpit/internal/scheduler/scheduler.go::Scheduler`, `acquireTargetLocks`, `Shutdown`, `SubmitCompute`, `SubmitBuild` (`Cockpit/internal/scheduler/scheduler_fuzz_test.go::FuzzSchedulerStateMachine`)
- **Commit de synchronisation (`sync_commit`) :** `f17fec444627a1ebeee547152cc8ef0e7582cac9`
- **Contrôle de dérive :** `git diff f17fec444627a1ebeee547152cc8ef0e7582cac9..HEAD -- CPU/internal/fibc/merkle.go CPU/internal/fib/gc_control.go CPU/internal/fib/property_test.go CPU/internal/fib/arena_gc_test.go CPU/internal/arith/ntt_kernels_test.go CPU/internal/arith/kernels_test.go Cockpit/internal/adapters/exitnorm.go Cockpit/internal/scheduler/scheduler.go`

## Exécution

Exécuter les suites `rapid`/parité (`CPU/`) et `testing.F` (`Cockpit/`) avec le détecteur `-race` (et `$env:GOTOOLCHAIN = 'local'` sur Windows) :

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race -count=1 ./internal/fibc ./internal/fib ./internal/arith -run 'Rapid|Property|TestGCController|TestNTTKernelsParity20|TestArithKernelsParity'
go test -C Cockpit -race -count=1 ./internal/adapters ./internal/scheduler -run 'FuzzNormalizeExitCode|FuzzSchedulerStateMachine'
go test -C Cockpit -run '^$' -fuzz '^FuzzNormalizeExitCode$' -fuzztime 3s ./internal/adapters
go test -C Cockpit -run '^$' -fuzz '^FuzzSchedulerStateMachine$' -fuzztime 3s ./internal/scheduler
```

Retourne `0` en succès et `!= 0` en échec.

## Bornes et hypothèses

- **Vérifié sous :**
  - `TestMerkleBuilderRapid` (`CPU/internal/fibc/merkle_rapid_test.go`) : `chunkSize` dans `{1, 2, 4, 8, 16, 32, 64}` via `newTestMerkleBuilder` et `verifyMerkleProofUnchecked`, écritures aléatoires `[0, 3*chunkSize]`, `Sum()` intercalé, vérification et falsification de preuves, immunité CVE-2012-2459.
  - `TestCassini_Rapid`, `TestDOcagne_Rapid`, `TestAddition_Rapid`, `TestPell_Rapid`, `TestFastMatrixParity_Rapid` (`CPU/internal/fib/property_test.go`) : identités algébriques de Cassini, d'Ocagne, addition, Pell (`L(n)^2 - 5*F(n)^2 == 4*(-1)^n`), récurrence et parité `fast` vs `matrix`.
  - `TestGCController_WithGC_ModesAndRestoration` & `TestGCController_ConcurrentWithGC_PanicSafe` (`CPU/internal/fib/arena_gc_test.go`) : modes `auto`/`aggressive`/`disabled`, préservation d'un `GOMEMLIMIT` utilisateur explicite, restauration `GOGC`/`GOMEMLIMIT` sous 8 workers concurrents avec paniques injectées, et bornes saturantes.
  - `TestNTTKernelsParity20` & `TestArithKernelsParity` (`CPU/internal/arith/`) : comparaison différentielle `ForcePureGo: false` (ASM natif BMI2+ADX/NEON) vs `ForcePureGo: true` sur tous les noyaux NTT (`pointwiseSqr`/`Mul`, `difSmall4`/`ditSmall4`, `difRadix4`/`ditRadix4`, `garnerStage1`, `garnerCarry1`) et arithmétiques (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `shrVU`, `addMulVVW`, `mulAddVWW`, `addSubVV`, `negVV`).
  - `FuzzNormalizeExitCode` (`Cockpit/internal/adapters/exitnorm_fuzz_test.go`) : codes moteurs canoniques, priorité à 5 paliers, absence de faux positifs (`"param"`, `"whitespace"`, `"[worker] phase="`).
  - `FuzzSchedulerStateMachine` (`Cockpit/internal/scheduler/scheduler_fuzz_test.go`) : décodeur d'opcodes générant des cibles `gpu-cuda` légères (`n <= R1AutoMaxIndex`) et lourdes (`n > R1AutoMaxIndex`), `fakeExecutor`/`fakeBuilder` à barrières déterministes.
- **Hypothèses :** Chaque instance `*GCController` appartient à une seule goroutine (`WithGC` possède `begin`/`end` en privé) ; les tests de parité ASM exercent la cible matérielle de l'hôte (`amd64` BMI2+ADX ou `arm64`).
- **Hors portée :** Entrelacements multi-goroutines exhaustifs de `GCController` et pannes process OS/WSL (couverts par `TLA+` `TLC` via `verify-formal-concurrency`).

## Interpréter un échec

1. Relever l'action fautive dans la trace minimale rétrécie par `rapid`, le cas de parité en échec ou le fichier de corpus généré par `testing.F` sous `testdata/fuzz/`.
2. Traduire la trace en étapes du code réel et vérifier laquelle des mutations de référence (`M-PROP-1..6`) correspond au symptôme :
   - `M-PROP-1` (`CPU/internal/fibc/merkle.go::Sum`) : `pushLeafInto(&b.stack, &b.count, ...)` au lieu de `&stackCopy` corrompt `b.stack`/`b.count` avant un `Write()` ultérieur.
   - `M-PROP-2` (`CPU/internal/fibc/merkle.go::verifyMerkleProofUnchecked`) : omission du contrôle `ChunkIndex+1 < TotalChunks && ChunkLen != ChunkBytes` accepte un chunk non final tronqué.
   - `M-PROP-3` (`CPU/internal/fib/gc_control.go::begin`) : remplacement de `if gcActiveDepth == 0` par `if true` écrase `gcSavedPercent` par `-1` lorsqu'un deuxième worker concurrent entre dans `WithGC`, brisant la restauration `GOGC` dans `TestGCController_ConcurrentWithGC_PanicSafe`.
   - `M-PROP-4` (`CPU/internal/fib/gc_control.go::applyOrRaiseSafeLimitLocked`) : omission de `if gcSavedMemLimit != math.MaxInt64` écrase un `GOMEMLIMIT` utilisateur explicite, détecté par `TestGCController_WithGC_ModesAndRestoration`.
   - `M-PROP-5` (`Cockpit/internal/adapters/exitnorm.go::NormalizeExitCode`) : retour `ErrCodeOK` sur `exitCode == 1` viole l'invariant `exitCode != 0 ==> result != OK`.
   - `M-PROP-6` (`Cockpit/internal/scheduler/scheduler.go::acquireTargetLocks`) : omission de `s.gpuLocalSem` permet deux cibles `gpu-cuda` légères simultanées (`activeGPUCUDA > 1`).

```mermaid
stateDiagram-v2
    classDef violation fill:#7f1d1d,stroke:#ef4444,color:#ffffff

    state "ViolationGPUCUDA (activeGPUCUDA > 1, M-PROP-6)" as ViolationGPUCUDA

    [*] --> FileAttente : "SubmitCompute(gpu-cuda, n=100) x2"
    FileAttente --> Cible1Verrou : "acquireTargetLocks() prend RLock + heavySkipped"
    Cible1Verrou --> Cible1Active : "Cible 1 entre dans ExecuteTarget [activeGPUCUDA=1]"
    Cible1Active --> Cible2SansSem : "Cible 2 saute s.gpuLocalSem (mutation M-PROP-6)"
    Cible2SansSem --> ViolationGPUCUDA : "Cible 2 entre dans ExecuteTarget [activeGPUCUDA=2]"
    class ViolationGPUCUDA violation
```

| Étape | Action dans le code | État après l'étape | Invariant |
| --- | --- | --- | --- |
| 1 | `FuzzSchedulerStateMachine` soumet deux jobs `gpu:cuda` légers (`n=100`) | Deux jobs en file FIFO (`MaxWorkers=3`) | OK |
| 2 | `acquireTargetLocks` sur la cible 1 acquiert `engineBuildMu.RLock` (`isHeavyLocal=false`) | Cible 1 bloquée dans `ExecuteTarget` (`activeGPUCUDA=1`) | OK |
| 3 | Sous `M-PROP-6` (`gpuLocalSem` absent), la cible 2 passe `acquireTargetLocks` sans attendre | Deux goroutines dans `ExecuteTarget` simultanément | OK |
| 4 | `h.activeGPUCUDA.Add(1)` atteint `2` | `activeGPUCUDA = 2 > 1` détecté immédiatement | Brisé (`activeGPUCUDA <= 1`) |

3. Corriger la cause racine dans le code Go (sans affaiblir l'invariant ni supprimer la propriété) et ne jamais laisser de corpus temporaire non voulu.

## Mise à jour après changement voulu

1. Mettre à jour la machine à états `rapid`, les tests de parité ou le harnais `testing.F` pour refléter le nouveau contrat.
2. Prouver la sensibilité du harnais en rejouant la ou les mutations `M-PROP-1..6` pertinentes sur copie temporaire (`-overlay`).
3. Confirmer le retour au vert complet (`-race` et `-fuzztime`), vérifier l'absence de `Cockpit/go.sum` et de `//nolint`, puis avancer `sync_commit`.
