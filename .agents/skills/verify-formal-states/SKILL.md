---
name: verify-formal-states
description: "Vérifie formellement par tests property-based à états (pgregory.net/rapid et testing.F) la pureté Merkle RFC 6962, le refcount GCController, la parité ASM NTT, la normalisation des codes de sortie et les verrous du CockpitScheduler."
---

# verify-formal-states

- **Propriété :** Les transitions séquentielles de `MerkleBuilder`, `GCController`, des noyaux NTT ASM vs Baseline, de `NormalizeExitCode` et de `Scheduler` préservent leurs invariants d'intégrité, d'isolation de processus et d'exclusion mutuelle sur toute séquence d'actions.
- **Préjudice évité :** Corruption silencieuse de la pile Merkle (`Sum()` impur), acceptation de preuves RFC 6962 tronquées, fuite permanente `GOGC = -1` ou écrasement d'un `GOMEMLIMIT` utilisateur, régression silencieuse d'un noyau assembleur NTT, faux code `OK` sur erreur ou concurrence non protégée sur le GPU CUDA local.
- **Outil et version :** `pgregory.net/rapid v1.3.0` (`CPU/`) + Go stdlib `testing.F` (`Cockpit/`, zéro dépendance tierce et zéro `Cockpit/go.sum`).

## Périmètre et synchronisation

- **Fichiers et symboles couverts :**
  - `CPU/internal/fibc/merkle.go::MerkleBuilder`, `Sum`, `verifyMerkleInclusionUnchecked`
  - `CPU/internal/fibonacci/memory/gc_control.go::GCController`, `Begin`, `End`, `WithGC`, `applyOrRaiseSafeLimitLocked`
  - `CPU/internal/fibonacci/fibonacci_property_test.go::TestCassinisIdentity_PropertyBased`, `TestRecurrenceRelation_PropertyBased`, `TestDoublingIdentity_PropertyBased`, `TestGCDIdentity_PropertyBased`
  - `CPU/internal/bigfft/ntt_kernels_asm_test.go` & `CPU/internal/bigfft/ntt_kernels_rapid_test.go::TestNTTKernelsASMVsBaselineRapid`
  - `Cockpit/internal/adapters/exitnorm.go::NormalizeExitCode`
  - `Cockpit/internal/scheduler/scheduler.go::Scheduler`, `acquireTargetLocks`, `Shutdown`, `SubmitCompute`, `SubmitBuild`
- **Commit de synchronisation (`sync_commit`) :** `f8d0f0ad6d82aec4b0b4f51e11376a363e164e24`
- **Contrôle de dérive :** `git diff f8d0f0ad6d82aec4b0b4f51e11376a363e164e24..HEAD -- CPU/internal/fibc/merkle.go CPU/internal/fibonacci/memory/gc_control.go CPU/internal/fibonacci/fibonacci_property_test.go CPU/internal/bigfft/ntt_kernels_asm_test.go Cockpit/internal/adapters/exitnorm.go Cockpit/internal/scheduler/scheduler.go`

## Exécution

Exécuter les suites `rapid` (`CPU/`) et `testing.F` (`Cockpit/`) avec le détecteur `-race` (et `$env:GOTOOLCHAIN = 'local'` sur Windows) :

```powershell
$env:GOTOOLCHAIN = 'local'
go test -C CPU -race -count=1 ./internal/fibc ./internal/fibonacci/memory ./internal/fibonacci ./internal/bigfft -run "Rapid|Property"
go test -C Cockpit -race -count=1 ./internal/adapters ./internal/scheduler -run "FuzzNormalizeExitCode|FuzzSchedulerStateMachine"
go test -C Cockpit -fuzz '^FuzzNormalizeExitCode$' -fuzztime 3s ./internal/adapters
go test -C Cockpit -fuzz '^FuzzSchedulerStateMachine$' -fuzztime 3s ./internal/scheduler
```

Retourne `0` en succès et `!= 0` en échec.

## Bornes et hypothèses

- **Vérifié sous :**
  - `TestMerkleBuilderRapid` (`CPU/internal/fibc/merkle_rapid_test.go`) : `chunkSize` dans `{1, 2, 4, 8, 16, 32, 64}` via `newTestMerkleBuilder` et `verifyMerkleInclusionUnchecked`, écritures aléatoires `[0, 3*chunkSize]`, `Sum()` intercalé, vérification et falsification de preuves, immunité CVE-2012-2459.
  - `TestGCControllerRapid` (`CPU/internal/fibonacci/memory/gc_control_rapid_test.go`) : machine à états séquentielle sur un pool `K` dans `[1, 6]` contrôleurs, modes `{auto, aggressive, disabled, invalid}`, `origLimit` dans `{MaxInt64, 64 MiB, 4 GiB}`.
  - `TestNTTKernelsASMVsBaselineRapid` (`CPU/internal/bigfft/ntt_kernels_rapid_test.go`) : comparaison différentielle `nttDispatchASM` vs `nttDispatchBaseline` sur `PointwiseMul`/`Sqr`, `SmallStages`, `Radix4`, `garnerStage1X2` et `garnerCarryPass1ChunkWithCarry` (incluant les retenues saturées).
  - `FuzzNormalizeExitCode` (`Cockpit/internal/adapters/exitnorm_fuzz_test.go`) : 13 codes moteurs canoniques, priorité à 5 paliers, absence de faux positifs (`"param"`, `"whitespace"`, `"[worker] phase="`).
  - `FuzzSchedulerStateMachine` (`Cockpit/internal/scheduler/scheduler_fuzz_test.go`) : décodeur d'opcodes générant des cibles `gpu-cuda` légères (`n <= R1AutoMaxIndex`) et lourdes (`n > R1AutoMaxIndex`), `fakeExecutor`/`fakeBuilder` à barrières déterministes.
- **Hypothèses :** Chaque instance `*GCController` appartient à une seule goroutine (contrat GoDoc de `gc_control.go`) ; `ntt_kernels_rapid_test.go` s'appuie sur `nttUseAMD64BMI2ADX()` sur hôte `amd64` compatible BMI2+ADX.
- **Hors portée :** Entrelacements multi-goroutines de `GCController` et pannes process OS/WSL (couverts par `TLA+` `TLC` via `verify-formal-concurrency`).

## Interpréter un échec

1. Relever l'action fautive dans la trace minimale rétrécie par `rapid` ou dans le fichier de corpus généré par `testing.F` sous `testdata/fuzz/`.
2. Traduire la trace en étapes du code réel et vérifier laquelle des mutations de référence (`M-PROP-1..6`) correspond au symptôme :
   - `M-PROP-1` (`merkle.go::Sum`) : `pushLeafInto(&b.stack, &b.count, ...)` au lieu de `&stackCopy` corrompt `b.stack`/`b.count` avant un `Write()` ultérieur.
   - `M-PROP-2` (`merkle.go::verifyMerkleInclusionUnchecked`) : omission du contrôle `ChunkIndex+1 < TotalChunks && ChunkLen != ChunkBytes` accepte un chunk non final tronqué.
   - `M-PROP-3` (`gc_control.go::Begin`) : retrait de `!gc.begun.CompareAndSwap(false, true)` gonfle `gcActiveDepth` sur double `Begin()`.
   - `M-PROP-4` (`gc_control.go::applyOrRaiseSafeLimitLocked`) : omission de `if gcSavedMemLimit != math.MaxInt64` écrase un `GOMEMLIMIT` utilisateur explicite.
   - `M-PROP-5` (`exitnorm.go::NormalizeExitCode`) : retour `ErrCodeOK` sur `exitCode == 1` viole l'invariant `exitCode != 0 ==> result != OK`.
   - `M-PROP-6` (`scheduler.go::acquireTargetLocks`) : omission de `s.gpuLocalSem` permet deux cibles `gpu-cuda` légères simultanées (`activeGPUCUDA > 1`).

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

1. Mettre à jour la machine à états `rapid` ou le harnais `testing.F` pour refléter le nouveau contrat.
2. Prouver la sensibilité du harnais en rejouant la ou les mutations `M-PROP-1..6` pertinentes sur copie temporaire (`-overlay`).
3. Confirmer le retour au vert complet (`-race` et `-fuzztime`), vérifier l'absence de `Cockpit/go.sum` et de `//nolint`, puis avancer `sync_commit`.
