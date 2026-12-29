# PRD — Consolidation chirurgicale et vérification formelle du monorepo Fib

- **Version** : `v1.2.0` (2e révision d'audit du 2026-12-29 ; corrections et points à ratifier en §6.3)
- **Commit de référence du code** : `e4603dc516c08b274bf1b411e2a90d0b92f74ce8` (`e4603dc`). Les commits suivants (`e232f6c`, `df946cc`) ne touchent que `PRD.md` et `PLAN.md` : le code audité est identique, et toute mention « `HEAD = e4603dc` » désigne cet état du code.
- **Mode d'élaboration** : passe `/grill-me` 100 % autonome (33/33 décisions auto-tranchées sur l'option `(Recommandé)` sans intervention humaine, ancrées dans l'audit lecture seule du code réel)
- **Statut** : proposé. Les 33 décisions du §4 ont été tranchées automatiquement, sans arbitrage humain ; le document devient normatif (source de vérité pour `PLAN.md` et l'implémentation en 4 phases) une fois ces décisions ratifiées par le mainteneur (§6.3).
- **Documents de référence existants** : [README.md](README.md), [Solution Architecture Document - SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [scripts/verify_docs.go](scripts/verify_docs.go), [Makefile](Makefile)
- **Références externes non versionnées** : `#5`, `#6` et `#7` désignent des passes d'audit antérieures absentes du dépôt ; seuls les numéros de ligne cités ici, revérifiés sur `e4603dc`, font foi. Le gabarit `verification-formelle.md` (`Q-F12`) vient du skill `verif-projet` de l'environnement de rédaction ; il est repris intégralement en §5.4.6.

## Table des matières

1. [En-tête et contexte](#1-en-tête-et-contexte)
2. [Contraintes globales (Global Constraints)](#2-contraintes-globales-global-constraints)
3. [Intégration inter-phases et cohérence globale](#3-intégration-inter-phases-et-cohérence-globale)
4. [Journal autonome /grill-me (33 décisions)](#4-journal-autonome-grill-me-33-décisions)
5. [Spécification normative détaillée par phase](#5-spécification-normative-détaillée-par-phase)
6. [Vérifié vs à valider à l'exécution et critères d'acceptation](#6-vérifié-vs-à-valider-à-lexécution-et-critères-dacceptation)

---

## 1. En-tête et contexte

### 1.1 Décision fondatrice

Le dépôt `Fib` repose sur 4 modules Go 1.26.1 isolés en boîte noire (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`), pilotés par des portes locales déterministes ([scripts/check.ps1](scripts/check.ps1), [scripts/check.sh](scripts/check.sh), [scripts/verify_docs.go](scripts/verify_docs.go), [Makefile](Makefile)). L'audit de `HEAD = e4603dc` confirme qu'aucune refonte *big-bang* n'est justifiée : l'architecture modulaire, la séparation de responsabilités et les invariants cryptographiques sont sains, mais présentent des failles ciblées aux frontières inter-modules, des sédimentations internes dans `CPU/` et une absence de preuves formelles automatisées sur l'arithmétique 64/128/192 bits et la concurrence.

La stratégie retenue est une **consolidation chirurgicale en 4 phases incrémentales** :

1. **Phase 1 — Réparation `HEAD`, durcissement frontières `Cockpit` et alignement coude mémoire NTT (`1a`, `1b`, `1c`)** : remettre au vert la porte documentaire cassée par le retrait CI `e4603dc`, corriger 9 défauts confirmés dans `Cockpit/` et `wsl_supervisor.py` (incluant la course `Shutdown()` ↔ `colabTouched`), et aligner le modèle mémoire `budget.go` (ainsi que ses miroirs `Colab` et `Cockpit`) sur `defaultNTTThresholdWords`.
2. **Phase 2 — Contrats inter-modules et gouvernance mécanique (`2a`, `2b`, `2c`)** : exposer un `error_code` structuré rétrocompatible dans les 3 moteurs, unifier les 4 `invariants_test.go` dans un outil racine sans dépendance (`scripts/verify_invariants.go`), réconcilier les dérives `CPU`↔`GPU` (`ed25519.go`, `compare.go`, `TitanCertificate`, `IsPrime64`, `ComputeCertSHA256`, `VerifyMerkleInclusion`) et activer la Règle 7 AST/SHA dans [scripts/verify_docs.go](scripts/verify_docs.go).
3. **Phase 3 — Dé-sédimentation et cohérence du noyau `CPU/` (`3a`, `3b`, `3c`)** : retirer la boucle Fast Doubling legacy à 3 produits (~470 LOC), unifier la notation scientifique dans `CPU/internal/fibc/scientific_words.go` (−813 LOC brutes, parité AST `sci61.go` intacte), et assainir la calibration, le plancher `FFTThreshold` et la propagation `ctx`/`compact` jusqu'à `matrix_ops.go`.
4. **Phase 4 — Vérification formelle et *property-based* (`4.0`..`4.4`)** : doter le dépôt de preuves SMT (`Z3` `QF_BV`/`QF_FPBV`), de machines à états *property-based* (`pgregory.net/rapid` dans `CPU/`, `testing.F` natif 0-dep dans `Cockpit/`), de model checking `TLA+` (`TLC` sur OpenJDK 21), d'un harnais de 14 mutations obligatoires et de 3 skills locaux `.agents/skills/verify-formal-*/SKILL.md`.

### 1.2 Objectifs mesurables

| Indicateur | État vérifié à `HEAD = e4603dc` | Cible normative après Phase 4 |
| --- | --- | --- |
| Liens Markdown brisés vers `.github/workflows/` | **48 liens brisés** (9 fichiers : 38 `verify_docs`, 8 `CPU`, 2 `GPU`) | **0 lien brisé** (`verify_docs` + 4/4 `MarkdownLinksValid` PASS) |
| Failles frontières `Cockpit` (`exitnorm`, `wsl_supervisor.py`, `validate.go`, `proc`, `scheduler`) | **9 failles confirmées** (erreurs `OK`, faux positifs `[worker]`/`ram`/`/tmp`, grâce 5 s vs 35 s, `ignore_errors`, symlink, chemins `CalibrationProfile`/`LeaseFile` non confinés, fuite `FIBCALC_*`, race Job Object, course `Shutdown`↔`colabTouched`) | **0 faille ouverte**, couverture complète par tests unitaires, `testing.F` et `TLC` |
| Duplication `invariants_test.go` (4 modules) | **4 558 LOC** dupliquées et divergentes | **réduction nette >= 2 500 LOC** via `scripts/verify_invariants.go` + 4 wrappers (~60 L) |
| Parité protocolaire `CPU`↔`GPU` (`fibc`/`oracle`) | **5 dérives silencieuses** (`ed25519.go` hex 64 o, `compare.go` noms `DIFF`/`SharedChallengePrimes`, `IsPrime64`, `ComputeCertSHA256`, `VerifyMerkleInclusion`) | **0 dérive**, verrouillée mécaniquement par `verify_docs.go` Règle 7 (`--self-test` 7/7) |
| Estimation mémoire `CPU` (`CPU`, `Colab`, `Cockpit`) | Coude `868 MiB` dans `CPU` & `Colab` (sous-estime `F(18,55B)` : `18,49 < 19,48 GiB`), linéaire `16×` dans `Cockpit` (`166,4 GiB` @ `100B`) | Coude exact `1536 MiB = 192<<20 * 8` sur les 3 modules (`F(18,55B) = 28,25 GiB`, `F(100B) = 37,51 GiB <= 40 GiB` ; reste sous le Direct mesuré `40,39 GiB`, limite à ratifier, cf. `EX-C1.1`) |
| Sédimentation noyau `CPU/` | ~470 LOC 3-produits legacy + 813 LOC notation scientifique dupliquée + `//nolint:gocritic` (`gopter`) | **−~1 280 LOC brutes**, +~250 LOC nettes, **0 `//nolint`** dans `CPU/`, `CurrentProfileVersion = 6` |
| Vérification formelle et mutations | 0 spec SMT/TLA+, 0 skill `.agents/skills/verify-formal-*` | 4 specs SMT (`unsat` `< 10 s`), 5 suites `rapid`/`testing.F`, 3 specs TLA+ (`< 25 s`), **14/14 mutations** détectées, 3 skills `SKILL.md` |

### 1.3 Non-objectifs explicites

- **Aucune restauration CI distante** : `.github/workflows/ci.yml` et `.github/workflows/release.yml` (retirés dans `e4603dc`) ne sont pas restaurés ; la gouvernance repose sur les portes locales déterministes.
- **Aucun 5e module Go partagé ni `go.work`** : aucune création de module `protocol/` ou `invariants/` importé par les 4 `go.mod` (préserve `ZeroThirdPartyDeps`, `0` `go.sum` et `ADR-002`).
- **Aucune dépense cloud** : `0 CU / 0 USD` dans tous les scripts, tests et vérifications formelles automatisés.
- **Aucune refonte algorithmique** : les algorithmes Fast Doubling Takahashi, Fermat FFT, 3-prime 64-bit NTT, Garner CRT, RFC 6962 Merkle et Ed25519 restent fonctionnellement identiques.
- **Aucun assistant Lean 4 ni lifting SMT de l'assembleur `.s`** : `ntt_kernels_amd64.s` (1 156 LOC) et `ntt_kernels_arm64.s` (895 LOC) sont hors portée Z3 et couverts par la chaîne composée (preuve Z3 exhaustive sur `*_ref.go` + test différentiel `rapid` ASM vs Baseline).

---

## 2. Contraintes globales (Global Constraints)

Toute modification apportée aux 4 phases doit respecter l'ensemble des invariants globaux suivants :

| Contrainte | Exigence normative | Mécanisme de vérification |
| --- | --- | --- |
| **Toolchain Go** | `go 1.26.1` dans [CPU/go.mod](CPU/go.mod), [GPU/go.mod](GPU/go.mod), [Colab/go.mod](Colab/go.mod), [Cockpit/go.mod](Cockpit/go.mod). Sur Windows natif (`go1.27.5`), imposer `GOTOOLCHAIN=local`. *(WSL Ubuntu dispose de `go1.22.2 < 1.26.1` : mettre à niveau si exécuté sous Linux.)* | `go list -m`, `scripts/check.{ps1,sh}` |
| **Zéro dépendance tierce & `0` `go.sum`** | `GPU/`, `Colab/` et `Cockpit/` conservent strictement **0 dépendance tierce** (`go list -m all` = 1 module), **0 directive `require`/`replace`/`tool`** et **0 fichier `go.sum`** à travers toutes les phases (y compris Phases 2b, 2c, 4.2). `CPU/` conserve un bilan net de `0` dépendance ajoutée en Phase 4.2 (`gopter` remplacé par `pgregory.net/rapid`). | `ZeroThirdPartyDeps`, `scripts/check.{ps1,sh}`, `scripts/verify_invariants.go` |
| **Zéro CU / Zéro USD** | Aucun script, test unitaire, fuzz ou vérifieur formel automatisé ne passe `--yes-spend-cu` ni `--yes-spend-usd` et n'émet d'appel facturable Colab/SSH. | `ZeroCUAutomatedGates`, `ZeroCULocalPaths` |
| **Confinement `unsafe`** | **0 import `unsafe`** en production dans `CPU/` et `Colab/`. Dans `GPU/`, confiné à [GPU/internal/sysinfo/probe_windows.go](GPU/internal/sysinfo/probe_windows.go) (3 procs Win32 autorisées). Dans `Cockpit/`, confiné à [Cockpit/internal/adapters/proc_windows.go](Cockpit/internal/adapters/proc_windows.go) (`procSetInformationJobObject` uniquement — `Q-B8` utilise `syscall.GetExitCodeProcess` sans élargir l'allowlist). | `NoUnsafeImports` (AST) |
| **Hygiène des commentaires & lint** | **0 `//nolint` / `#nosec` injustifié** : strict `0` dans `GPU/`, `Colab/` et `Cockpit/` (plus `0` `TODO`/`FIXME` dans `Colab`/`Cockpit` et `0` `#pragma` suppressif C++ dans `GPU/`). Dans `CPU/`, suppression en Phase 4.2 de l'unique `//nolint:gocritic` ([CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) ligne 242). | `CommentHygiene`, `golangci-lint` |
| **Encodage & PowerShell 5.1** | Tout fichier texte/Markdown/Go/Python/TLA+/SMT : **UTF-8 sans BOM**, fins de ligne **LF (`\n`) strictes** (`0` octet `0x0D`). Tout script `.ps1` (racine, modules, `formal/scripts/`) : **7-bit ASCII pur**, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, parsing numérique `InvariantCulture`, interdiction de `&&`, `||`, `$IsWindows`, `Set-Content -Encoding UTF8`, `-coverprofile=`. | `EncodingAndLF`, `PowerShell51Rules`, [scripts/verify_docs.go](scripts/verify_docs.go) Règle 6 |
| **Planchers de couverture** | `CPU` : `>= 90,0 %` global. `GPU` : `> 90,0 %` strict global, `internal/fibc >= 95,0 %`, `internal/oracle >= 95,0 %`. `Colab` : `> 90,0 %` strict global, `internal/budget >= 95,0 %`, `internal/remoteprobe >= 95,0 %`. `Cockpit` : `> 90,0 %` strict global, `internal/domain >= 95,0 %`, `internal/artifacts >= 95,0 %`, `internal/scheduler >= 95,0 %`. | `*/scripts/check.{ps1,sh}` |
| **DAG exacts (`arch_test.go`)** | Baseline `HEAD = e4603dc` : `CPU 24/49`, `GPU 11/13/4`, `Colab 9/10/5`, `Cockpit 10/22/2`. **Seule transition autorisée** : en **Phase 3b**, `CPU` passe de `24/49` à **`24/50`** (`+1` arête propre `internal/tui → internal/fibc`), synchronisée dans le même commit dans [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md) et [CPU/docs/architecture/dependency-graph.md](CPU/docs/architecture/dependency-graph.md), ainsi que dans tout document vivant qui cite ce compteur (la Règle 3 scanne tout `CPU/docs/**` hors `adr/`, dont `CPU/docs/architecture/README.md` et `CPU/docs/architecture/validation/validation-report.md` ; s'y ajoutent `CPU/README.md`, `CPU/docs/BUILD.md` et `CPU/docs/TESTING.md`), pour satisfaire [scripts/verify_docs.go](scripts/verify_docs.go) Règle 3. `GPU`, `Colab` et `Cockpit` restent figés à `11/13/4`, `9/10/5` et `10/22/2`. | `*/internal/arch_test.go`, [scripts/verify_docs.go](scripts/verify_docs.go) Règle 3 |
| **Compatibilité plateformes & tags** | Maintien intégral de `GOARCH=386` (sur `CPU/`), `-tags purego`, `-tags gmp`, Windows 11 natif (`go test -race` avec WinLibs MinGW64 `gcc`, PowerShell 5.1, OpenJDK 21) et parité WSL2/Linux (`sh`). | `CPU/scripts/check.{ps1,sh}`, `scripts/test-interop.{ps1,sh}`, `scripts/test-wasm-verifier.{ps1,sh}` |

---

## 3. Intégration inter-phases et cohérence globale

### 3.1 Cartographie des dépendances entre phases

```mermaid
flowchart LR
    P1A["Phase 1a (Q-B1)\nReparation HEAD 48 liens"]
    P1B["Phase 1b (Q-B2..Q-B8 + EX-B8.3)\nDurcissement Cockpit & wsl_supervisor"]
    P1C["Phase 1c (Q-C1)\nCoude memoire NTT 1536 MiB"]

    P2A["Phase 2a (Q-B9..Q-B10)\nContrat error_code 3 moteurs"]
    P2B["Phase 2b (Q-B11)\nscripts/verify_invariants.go"]
    P2C["Phase 2c (Q-B12)\nParite CPU-GPU + Regle 7 AST/SHA"]

    P3A["Phase 3a (Q-C2)\nPurge 3-produits Takahashi"]
    P3B["Phase 3b (Q-C3..Q-C4)\nfibc/scientific_words.go (CPU 24/50)"]
    P3C["Phase 3c (Q-C5..Q-C9)\nCalibration, FFTThreshold, ctx/compact"]

    P40["Phase 4.0 (Q-F1..Q-F2)\nformal/tools.env + bootstrap"]
    P41["Phase 4.1 (Q-F4..Q-F6)\nSMT Z3 QF_BV/QF_FPBV"]
    P42["Phase 4.2 (Q-F7..Q-F9)\nrapid (CPU) + testing.F (Cockpit)"]
    P43["Phase 4.3 (Q-F10..Q-F12)\nTLA+ TLC + stateDiagram-v2"]
    P44["Phase 4.4 (Q-F3)\nverify-formal + 14/14 mutations"]

    P1A --> P2B
    P1A --> P2C
    P1C --> P2C
    P1B --> P2A
    P2A --> P2C
    P1C --> P3C
    P2C --> P3B
    P3A --> P3C
    P1C --> P41
    P3C --> P41
    P2A --> P42
    P3A --> P42
    P1B --> P43
    P42 --> P43
    P40 --> P41
    P40 --> P43
    P41 --> P44
    P42 --> P44
    P43 --> P44
```

**Parallélisme autorisé** :
- `1a`, `1b` et `1c` touchent des zones disjointes et peuvent progresser en parallèle (`1a` débloque immédiatement `scripts/check.ps1 -RootOnly`).
- `2b` (`scripts/verify_invariants.go`) ne dépend que de `1a` (et de l'unification `errors.Join` dans [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go)) ; `2c` dépend de `1a`, `1c` et `2a` pour verrouiller la bijection 5-voies de `error_code` et le coude `NTTBudgetKneeBytes` 3-voies dans la Règle 7 de [scripts/verify_docs.go](scripts/verify_docs.go).
- `3a` (purge 3-produits) est indépendant de `2b`/`2c`, tandis que `3b` s'exécute **après** `2c` afin que la Règle 7 de [scripts/verify_docs.go](scripts/verify_docs.go) prouve immédiatement l'absence de régression sur le cœur `bf768` de `sci61.go`.
- `4.0` peut démarrer à tout moment ; `4.1` s'appuie sur l'état final de `budget.go` (`1c`) et `ntt_*` (`3c`) pour figer `ast_lock.json` ; `4.2` s'exécute après `1b`/`2a`/`3a`, et `4.3` après `1b`, `4.0` et `4.2` (contrat GoDoc `GCController` d'`EX-F8.2`), afin de vérifier le contrat durci (`exitnorm.go`, `scheduler.go`, `wsl_supervisor.py`).

### 3.2 Points de jonction critiques résolus entre audits (`#5`, `#6`, `#7`)

1. **Résolution en Phase 1b de la course `Shutdown()` ↔ `colabTouched` et clarification du contrat `GCController`** *(constats réels `#6`)* :
   - **Course `Shutdown()` ↔ `colabTouched`** : dans [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go), `Shutdown()` lit `hadColab := s.colabTouched` à la **ligne `313`** *(rapportée `:311` dans `#6`)* avant d'appeler `cancels` (`:317`) et `s.wg.Wait()` (`:328`), puis teste `if hadColab && s.cfg.Executor != nil` à la **ligne `338`** *(rapportée `:336`)* ; or `runSingleTarget` pose `s.colabTouched = true` à la **ligne `568`** *(rapportée `:499`)* seulement *après* `acquireTargetLocks`. Une cible Colab qui obtient son verrou pendant cette fenêtre peut lancer `fibcolab` alors que `Shutdown` a capturé `hadColab == false` et saute `ColabStop(orphans)` si `ctx.Done()` expire avant `wg.Wait()`. **Décision d'intégration** : corriger cette course dès la **Phase 1b** (`EX-B8.3`) en (a) calculant `hadColab` sous `s.mu` comme `s.colabTouched || s.hasActiveColabTargetLocked()` avant `cancels` ET (b) relisant `hadColab = hadColab || s.colabTouched` sous `s.mu` après le `select` (`<-done` / `<-ctx.Done()`) juste avant d'invoquer `ColabStop(orphans)`. En **Phase 4.3**, `CockpitScheduler.tla` vérifie `ShutdownColabSafetyNetComplete` sur le code corrigé (et le constat pré-correctif reste documenté comme diagramme `stateDiagram-v2` de référence).
   - **Contrat d'instance unique `GCController`** : dans [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go), `gc.begun.CompareAndSwap` s'exécute hors de `gcGlobalMu` dans `Begin()` (ligne `143`) et `End()` (déclaré ligne `188`, `CompareAndSwap` ligne `190`). Un partage concurrent d'une **même** instance `*GCController` entre 2 goroutines permet l'entrelacement `G1:BeginCAS → G2:EndCAS → G2:EndLock(depth==0 no-op) → G1:BeginLock(depth=1)` laissant `gcActiveDepth == 1` et `GOGC = -1` de façon permanente. **Décision d'intégration** : le contrat normatif est que **chaque appelant détient sa propre instance `*GCController` (mono-goroutine par instance ; plusieurs instances distinctes sont sûres en parallèle via `gcGlobalMu`)**. Ce contrat est documenté explicitement en GoDoc (`EX-F8.2`) et prouvé en Phase 4.3 par `GCController.tla` (sûr sous non-partage d'instance) accompagné de la configuration diagnostique `GCController_SharedBug.cfg` qui reproduit en 4 étapes la fuite en cas de violation de l'hypothèse.
2. **Préservation de la parité AST `CPU`↔`GPU` sur `sci61.go` via `CPU/internal/fibc/scientific_words.go`** *(`#5 Q-B12` ↔ `#7 Q-C3`/`Q-C4`)* :
   - La Phase 2c (`EX-B12.2`) active dans [scripts/verify_docs.go](scripts/verify_docs.go) la Règle 7 qui impose une empreinte SHA-256 AST normalisée identique sur le cœur `bf768` de [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) et [GPU/internal/fibc/sci61.go](GPU/internal/fibc/sci61.go) (après unification des masques `386`-safe).
   - La Phase 3b (`EX-C3.1`..`EX-C4.2`) garde [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) strictement fail-closed et wire-identical à `GPU`, et isole dans un fichier compagnon **`CPU/internal/fibc/scientific_words.go`** l'API `*big.Int`/`[]big.Word` 0-alloc + repli binaire exact + calcul de `numDigits` avant retenue d'arrondi. Aucune fonction `bf768` verrouillée par la Règle 7 n'est brisée.
3. **Maintien de `0` `go.sum` dans `Cockpit/` en Phase 4.2** *(`#6 Q-F7` ↔ `#5 Q-B11`)* :
   - Les paquets métier de `Cockpit/` résident tous sous `Cockpit/internal/`, ce qui interdit techniquement un module externe `formal/cockpit-rapid` avec `replace`, tandis que `ZeroThirdPartyDeps` interdit tout `require`/`go.sum` dans [Cockpit/go.mod](Cockpit/go.mod).
   - **Stratégie duale** : `CPU/` remplace `github.com/leanovate/gopter v0.2.11` par `pgregory.net/rapid` (bilan net `0` dépendance ajoutée + suppression de l'unique `//nolint:gocritic`), tandis que `Cockpit/` emploie exclusivement **`testing.F` (Go stdlib)** avec décodeur d'opcodes déterministe pur stdlib (`0` dépendance tierce, `0` `go.sum`, DAG `10/22/2` intact).
4. **Alignement `exitnorm.go` et `wsl_supervisor.py` entre Phase 1b/2a et Phase 4** *(`#5 Q-B2..Q-B4, Q-B9` ↔ `#6 constats #2 et #4`)* :
   - Les constats #2 (troncature `GRACE_SECONDS = 5.0` vs `ColabGracePeriod = 35s`) et #4 (`exitCode == 0 && ctxErr != nil` + collisions `containsAny` `"ram"`/`"space"`/`"oom"`/`"auth"`) découverts indépendamment par `#6` sont corrigés en amont en Phase 1b (`EX-B2.1`..`EX-B4.2`) et Phase 2a (`EX-B9.1`..`EX-B10.1`). Les vérifications formelles de Phase 4 (`FuzzNormalizeExitCode`, `ProcessSupervision.tla`) valident donc le comportement durci, avec mutations reproduisant les défauts originaux.

---

## 4. Journal autonome `/grill-me` (33 décisions)

Toutes les décisions ci-dessous ont été tranchées de manière autonome en retenant systématiquement l'Option 1 `(Recommandé)` après inspection directe du code à `HEAD = e4603dc`.

### 4.1 Frontières, Contrats et Gouvernance (`Q-B1`..`Q-B12`)

#### `Q-B1` — Traitement des 48 liens morts vers `.github/workflows/{ci,release}.yml` et de la prose CI active
- **Question** : Après `e4603dc` (suppression de `.github/workflows/ci.yml` [769 L] et `.github/workflows/release.yml` [611 L]), faut-il purger/recontextualiser les liens et la prose CI active ou restaurer les workflows ?
- **Options** :
  1. **(Recommandé)** Assumer le retrait volontaire `e4603dc` : supprimer les 48 liens relatifs morts, requalifier la prose active vers la porte locale déterministe ([scripts/check.ps1](scripts/check.ps1), [scripts/check.sh](scripts/check.sh), [Makefile](Makefile), [scripts/test-interop.ps1](scripts/test-interop.ps1), [scripts/test-wasm-verifier.ps1](scripts/test-wasm-verifier.ps1)), conserver les traces historiques (`SAD.md` §0.2/§8.2, `CPU/CHANGELOG.md`, notes `.gitignore`) en texte brut rétrospectif *(retiré dans `e4603dc`)* sans lien hypertexte, nettoyer les commentaires de config, et corriger le `return` anticipé de [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go).
  2. Restaurer `.github/workflows/{ci,release}.yml` depuis `f514f56` (contredit `e4603dc`).
  3. Retirer uniquement les liens `[...](...)` en laissant la prose affirmant « 13 jobs CI actifs » (laisse une inexactitude factuelle).
- **Preuve vérifiée dans le code** : `go run scripts/verify_docs.go` → EXIT 1, Règle 5 FAIL (**38 liens brisés** : [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md) 32 liens sur 47 lignes mentionnant `ci.yml`/`release.yml`, [README.md](README.md) 6 liens lignes `182`×2, `211`, `231`, `489`×2 + arborescence `89-91` et `211-249`) ; `CPU` `MarkdownLinksValid` FAIL (**8 liens brisés** dans 6 fichiers : `CPU/CONTRIBUTING.md:176`, `CPU/README.md:381`, `CPU/docs/BUILD.md:355`, `CPU/docs/PORTABILITY.md:22`, `CPU/docs/TESTING.md:148,504,525`, `CPU/docs/algorithms/GMP.md:190`, avec `return` anticipé à `CPU/internal/invariants_test.go:665` dans `checkMarkdownLinks` `:641` masquant `TESTING.md:504,525`) ; `GPU` `TestMarkdownLinksValid` FAIL (**2 liens brisés** dans `GPU/README.md:248`) ; `Colab/` et `Cockpit/` PASS ; hors Markdown : `CPU/.golangci.yml:70`, `CPU/scripts/tools.env:6`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B1.1`, `EX-B1.2`, `EX-B1.3`.

#### `Q-B2` — Invariant strict `ErrorCode != "OK"` sur tout chemin d'échec ou d'annulation
- **Question** : Comment garantir qu'aucun échec (`!raw.OK`, `!raw.Verified`, JSON invalide, `ctxErr != nil`) ne puisse jamais produire `ErrorCode == "OK"` ?
- **Options** :
  1. **(Recommandé)** Corriger `NormalizeExitCode` (ordre de priorité déterministe à 5 paliers d'`EX-B2.1`), introduire `NormalizeFailureCode(...)` garantissant par construction un code non-`OK`, et durcir `verifyWithFibCalc` pour exiger un statut de preuve positif explicite.
  2. Patcher uniquement les 3 appelants (`verify.go`, `colab.go`) sans toucher [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) (laisse `exitCode == 0 && ctxErr != nil` et `planGPU`).
- **Preuve vérifiée dans le code** : [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) (`:13-15,:38,:67,:100` : `exitCode == 0 && ctxErr != nil` retourne `domain.ErrCodeOK` pour les 3 moteurs connus) ; [Cockpit/internal/adapters/verify.go](Cockpit/internal/adapters/verify.go) (`:141-158` `verifyWithFibTitan` sur `!raw.Verified` et `:285-293` `verifyWithFibCalc` sur stdout vide) ; [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go) (`:524-538` `finalizeColabProbeResult`, `:552-566` `finalizeColabRunResult` sur `!raw.OK`) ; [Cockpit/internal/adapters/gpu.go](Cockpit/internal/adapters/gpu.go) (`:215-225` `planGPU` sur stdout malformé).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B2.1`, `EX-B2.2`, `EX-B2.3`.

#### `Q-B3` — Suppression des faux positifs `strings.Contains` et normalisation POSIX `128+sig`
- **Question** : Comment corriger la classification heuristique de [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) sans casser la rétrocompatibilité avec les anciens binaires ?
- **Options** :
  1. **(Recommandé)** Stratégie à 2 niveaux : (1) consommer en priorité le champ structuré `error_code` (Phase 2a), (2) durcir le fallback `stderr` (filtrer les lignes `[worker] phase=...`, remplacer les sous-chaînes ambiguës par des expressions régulières bornées/composites, et unifier `130`/`137`/`143` sur les 3 moteurs).
  2. Supprimer totalement le fallback `stderr` (fragile si binaire non recompilé ou erreur OS/WSL avant démarrage).
- **Preuve vérifiée dans le code** : [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) (`:86` `"worker"` transforme toute erreur GPU contenant `[worker] phase=...` ou `"protocol: native worker error"` en `ERR_BINARY_MISSING` ; `:59,:92,:132` `"ram"` matche `"parameter"`/`"frame"`/`"program"`, `:56,:89,:130` `"space"` matche `"whitespace"`, `"inproc"` (`:92`) et `"/tmp"` (`:130`) génèrent des faux positifs sur `/tmp/fibcolab-<id>`, `"oom"`/`"auth"` sans frontières de mots) ; [Cockpit/internal/adapters/embedded/wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`:195-197`) émet `128 + (-rc)` (`130`, `137`, `143`), non gérés dans `normalizeGPUExit`/`normalizeColabExit` et partiellement absents de `normalizeCPUExit`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B3.1`, `EX-B3.2`, `EX-B3.3`.

#### `Q-B4` — Propagation de `--grace-seconds` dans `wsl_supervisor.py` et marge Go > Python
- **Question** : Comment préserver le délai de grâce coopératif `ColabGracePeriod = 35s` (y compris pour `--provider ssh`) lorsque `fibcolab` s'exécute via [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) ?
- **Options** :
  1. **(Recommandé)** Ajouter `--grace-seconds <float>` dans [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) (défaut `5.0`, borné `[1.0, 120.0]`), le propager depuis `spec.GracePeriod` via `BuildWSLSupervisedCommand`, et appliquer en Go une marge `outerGrace = innerGrace + 3s` afin que Python achève `SIGKILL` + `safe_cleanup()` avant `cmd.Process.Kill()`.
  2. Fixer `GRACE_SECONDS = 35.0` en dur pour tous les moteurs (dégrade de 5 s à 35 s l'annulation des workers GPU/CPU).
- **Preuve vérifiée dans le code** : [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`:26` `GRACE_SECONDS = 5.0` figé, `:29-52` `parse_args`, `:133-147` `terminate_group` / `:138`) ; [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go) (`:64-78` `BuildWSLSupervisedCommand`, `:86` appel dans `RunProcess`) ; [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go) (`:449-465` et `:661-668` `ColabSessionUp` passent `ColabGracePeriod = 35s`, et `:461` `if !isSSH` n'a aucun filet `ColabStop` pour SSH) ; [Colab/internal/orchestrator/lease.go](Colab/internal/orchestrator/lease.go) (`:19` `teardownTimeout = 30s`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B4.1`, `EX-B4.2`.

#### `Q-B5` — Confinement `os.path.realpath` et suppression d'`ignore_errors=True` dans `wsl_supervisor.py`
- **Question** : Comment fermer l'échappement par lien symbolique intermédiaire et les échecs silencieux de `safe_cleanup` ?
- **Options** :
  1. **(Recommandé)** Vérifier les liens symboliques sur toute la chaîne de composants + `os.path.realpath` + `os.path.commonpath`, retirer `ignore_errors=True` dans `safe_cleanup` (collecter chaque `OSError` sur `stderr` et dans le JSON `--cleanup-only`, ne poser `deleted = True` que si le répertoire n'existe plus), et propager l'erreur dans `runner.go:deleteWSLCheckpoint`.
  2. Garder `ignore_errors=True` avec simple re-vérification `os.path.exists` (masque `EACCES`/`EBUSY`).
- **Preuve vérifiée dans le code** : [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`:54-62` `is_allowed_cleanup_path` teste `os.path.islink(norm)` sur la feuille seule ; `:65-74` `shutil.rmtree(norm, ignore_errors=True)` + `deleted = True` inconditionnel ; `:77-129` `list_wsl_checkpoints`) ; [Cockpit/internal/adapters/runner.go](Cockpit/internal/adapters/runner.go) (`:490-511` `deleteWSLCheckpoint`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B5.1`, `EX-B5.2`.

#### `Q-B6` — Validation et confinement stricts de `CalibrationProfile` et `LeaseFile`
- **Question** : Comment sécuriser `TargetSpecDTO.CalibrationProfile`, `TargetSpecDTO.LeaseFile` et `ColabSessionUpRequestDTO.LeaseFile` transmis aujourd'hui bruts aux moteurs ?
- **Options** :
  1. **(Recommandé)** Aligner sur le modèle `os.Root` (`SEC-P2-01`) : valider les deux champs avec `ValidateArtifactID` (`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`, zéro `/`/`\`, zéro `..`, zéro `-` initial), et les résoudre en fichiers confinés sous `<dataDir>/profiles/<id>` et `<dataDir>/leases/<id>` via [Cockpit/internal/artifacts/artifacts.go](Cockpit/internal/artifacts/artifacts.go) (+ traduction WSL si `useWSL`).
  2. Accepter des chemins absolus arbitraires en bloquant seulement `..` et `-` initial (laisse une écriture arbitraire sur le système de fichiers hôte).
- **Preuve vérifiée dans le code** : [Cockpit/internal/domain/validate.go](Cockpit/internal/domain/validate.go) (`:333` `validateCPUTargetSpec`, `:537-551` `validateCommonRemoteTargetOptions`, `:647-677` `ValidateColabSessionUpRequest` : aucune validation) ; [Cockpit/internal/adapters/cpu.go](Cockpit/internal/adapters/cpu.go) (`:91-93`) et [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go) (`:317-318,:349-350,:653-654`) passent les valeurs brutes à `SaveProfile` ([CPU/internal/calibration/profile.go](CPU/internal/calibration/profile.go) `:154-199`) et `LeaseStore.saveUnlocked` (`Colab/internal/colabcli/leases.go:180-218`) qui créent les dossiers sans `os.Root`. Compatibilité UI vérifiée : `Cockpit/web/src/views/views.test.tsx:243,422` envoient déjà `'ryzen9'` et `'leases.json'` (seule la fixture `ExecuteTarget` de `adapters_test.go:786` est à ajuster vers `"leases.json"`, `BuildFibCalcArgs`/`BuildFibColabArgs` restant des builders purs).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B6.1`, `EX-B6.2`.

#### `Q-B7` — Isolation de l'environnement dans `RunProcess` (fuite `FIBCALC_*`)
- **Question** : Comment empêcher l'héritage `os.Environ()` dans `RunProcess` de contaminer `fibcalc` (28 variables `FIBCALC_*`), `fibtitan` ou `fibcolab` ?
- **Options** :
  1. **(Recommandé)** Construire explicitement `cmd.Env = BuildSanitizedEnv(os.Environ(), spec.ExtraEnv)` dans `RunProcess` avec (a) purge inconditionnelle insensible à la casse de `FIBCALC_*`, `FIBTITAN_*`, `FIBCOLAB_*`, `NO_COLOR`, `CLICOLOR_FORCE`, (b) liste blanche OS/toolchain/CUDA/gcloud/SSH/proxy, et (c) injection `GOTOOLCHAIN=local`. Appliquer le même filtrage dans [Cockpit/internal/discovery/discovery.go](Cockpit/internal/discovery/discovery.go) (`:447,:457`).
  2. Denylist minimale retirant uniquement `FIBCALC_*` (laisse passer `FIBTITAN_*`/`FIBCOLAB_*` ou secrets tiers).
- **Preuve vérifiée dans le code** : [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go) (`:93` `exec.CommandContext` avec `cmd.Env == nil`) ; [CPU/internal/config/env.go](CPU/internal/config/env.go) (`:63-98` 28 variables `FIBCALC_*` appliquées dès qu'un flag CLI est omis) ; [Cockpit/internal/adapters/cpu.go](Cockpit/internal/adapters/cpu.go) (`:16-92` omet `-sequence` pour `"fib"`, `-details`, `-tui`, `-list`, `-range`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B7.1`, `EX-B7.2`.

#### `Q-B8` — Fermeture de la fenêtre de race `attachLocalJobObject` sous Windows (et course `Shutdown()` ↔ `colabTouched`)
- **Question** : Comment fermer la fenêtre de race entre `cmd.Start()` et `AssignProcessToJobObject` sous Windows sans violer `SEC-EXEC-01` ni étendre `unsafe`, tout en sécurisant l'arrêt `Shutdown()` ?
- **Options** :
  1. **(Recommandé)** **Double défense Windows 8+ Nested Job Objects** : (a) attacher `cockpit.exe` au démarrage à un Job Object racine `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` (zéro fenêtre de race sur crash Cockpit par héritage noyau `CreateProcess`), (b) pré-créer le Job Object enfant avant `cmd.Start()`, attacher immédiatement après `cmd.Start()` (handle ouvert avec `PROCESS_QUERY_LIMITED_INFORMATION` `0x1000` en sus de `0x0101`), vérifier `syscall.GetExitCodeProcess == STILL_ACTIVE` (0 nouveau `unsafe`), journaliser tout échec d'attachement, et couvrir aussi `ProcessModeWSLSupervised` et `ProcessModeColabCooperative` ; (c) fermer la course `Shutdown()` ↔ `colabTouched` dans [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`:313,:338,:568`).
  2. Réécrire `CreateProcessW` avec `CREATE_SUSPENDED` + `AssignProcessToJobObject` + `ResumeThread` (élargit massivement `unsafe`, viole `NoUnsafeImports`).
  3. Statu quo (race non bornée, erreur avalée, aucune protection crash pour WSL/Colab).
- **Preuve vérifiée dans le code** : [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go) (`:122-135` `cmd.Start()` + `attachLocalJobObject`), [Cockpit/internal/adapters/proc_windows.go](Cockpit/internal/adapters/proc_windows.go) (`:73` `attachLocalJobObject`), `go doc syscall.SysProcAttr` (`go1.27.5 windows/amd64` sans `PROC_THREAD_ATTRIBUTE_JOB_LIST`), [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) (`:541-595`, `:574` `allowedProcs = ["procSetInformationJobObject"]`), et [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`:313,:338,:568`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B8.1`, `EX-B8.2`, `EX-B8.3`.

#### `Q-B9` — Format canonique `error_code` rétrocompatible sur `CPU/`, `GPU/`, `Colab/`
- **Question** : Comment exposer un code d'erreur structuré commun aux 3 moteurs sans casser les sorties existantes (`-format bin`, `-format sci`, `-verify -machine`, `--json`, `test-interop`) ni l'isolation boîte noire ?
- **Options** :
  1. **(Recommandé)** Double canal rétrocompatible partageant la taxonomie canonique de **13 codes moteurs** (synchronisée par [scripts/verify_docs.go](scripts/verify_docs.go)) : (a) `GPU/` et `Colab/` ajoutent `error_code,omitempty` aux 6 rapports JSON + émettent un `ErrorJSONReport`/`report.ErrorReport` sur `stdout` lors des échecs précoces avec `--json` (incluant `fibtitan plan --json`) + ligne `stderr` `[error] code=<CODE> exit=<N>` ; (b) `CPU/` laisse `stdout` intact et émet en mode `-machine` sur `stderr` `[error] code=<CODE> exit=<N> msg=<single-line>` ; (c) `Cockpit` parse en niveau 1 via `ExtractStructuredErrorCode` puis retombe sur `exitnorm.go` durci.
  2. Convertir `fibcalc -machine` `stdout` en JSON (casse `test-interop`, `-format bin`/`sci`, `-verify`).
  3. Couvrir uniquement `GPU/` et `Colab/` sans `CPU/` (laisse `CPU` exit 4 sur heuristiques `stderr`).
- **Preuve vérifiée dans le code** : [CPU/internal/apperrors/errors.go](CPU/internal/apperrors/errors.go) (`:11-18`), [GPU/internal/cli/run.go](GPU/internal/cli/run.go) (`:188-211,:276-296` jette `plan` non-nil sur erreur et laisse `stdout` vide), [Colab/internal/cli/run.go](Colab/internal/cli/run.go) (`:68-98`), [Colab/internal/report/report.go](Colab/internal/report/report.go). Impact DAG : **0 nouvelle arête, 0 nouveau paquet** dans les 4 modules.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B9.1`, `EX-B9.2`, `EX-B9.3`, `EX-B9.4`.

#### `Q-B10` — Distinction `ERR_TIMEOUT` vs `ERR_CANCELED` sous le code ARC-07 `5`
- **Question** : `GPU/` et `Colab/` mappent `context.DeadlineExceeded` et `context.Canceled` vers le même code OS `5` (`ExitTimeout`). Faut-il créer un nouveau code OS ou distinguer via `error_code` ?
- **Options** :
  1. **(Recommandé)** Préserver strictement le code de sortie OS `5` (`ARC-07` 100 % rétrocompatible) et distinguer précisément dans `error_code` : `context.Canceled` → `"ERR_CANCELED"`, `context.DeadlineExceeded` → `"ERR_TIMEOUT"`.
  2. Ajouter un code de sortie OS `6` ou `130` dans `GPU/` et `Colab/` (casse la spec `ARC-07` `0/2/3/4/5`).
- **Preuve vérifiée dans le code** : [GPU/internal/cli/run.go](GPU/internal/cli/run.go) (`:784-785`), [Colab/internal/orchestrator/exitnorm.go](Colab/internal/orchestrator/exitnorm.go) (`:124-126`), [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) (`:75-79,:108-112`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B10.1`.

#### `Q-B11` — Unification des 4 `invariants_test.go` (4 558 L) sans briser `0` `go.sum` ni les `check.{sh,ps1}`
- **Question** : Comment éliminer la duplication entre les 4 `*/internal/invariants_test.go` tout en gardant `0` `go.sum` dans `GPU`/`Colab`/`Cockpit`, 0 arête DAG ajoutée et l'exécution autonome par module ?
- **Options** :
  1. **(Recommandé)** Centraliser le moteur d'invariants et les 4 profils déclaratifs dans un outil racine Go stdlib 0-dep / 0 root `go.mod` (`scripts/verify_invariants.go`), conserver [scripts/verify_docs.go](scripts/verify_docs.go) à son chemin exact, et réduire les 4 `*/internal/invariants_test.go` à des wrappers minces (~50–80 L) préservant les noms de tests attendus par les filtres `-run` des `check.{sh,ps1}`.
  2. Créer un 5e module Go partagé `Invariants/` importé par les 4 `go.mod` (viole `ZeroThirdPartyDeps`, `0` `go.sum`, `NoNeighborModuleImports`, `ADR-002`).
  3. Maintenir les 4 copies indépendantes (4 558 L déjà divergentes).
- **Preuve vérifiée dans le code** : [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) (714 L, 9 subtests), [GPU/internal/invariants_test.go](GPU/internal/invariants_test.go) (1 718 L, 14 subtests + `TestZeroCULocalPaths` + `TestMarkdownLinksValid`), [Colab/internal/invariants_test.go](Colab/internal/invariants_test.go) (998 L, 10 subtests), [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) (1 128 L, 11 subtests) ; `arch_test.go` ignore `_test.go` et `NoShellInjection` ignore `*_test.go`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B11.1`, `EX-B11.2`, `EX-B11.3`.

#### `Q-B12` — Parité protocolaire `CPU/internal/{fibc,oracle}` ↔ `GPU/internal/{fibc,oracle}` : Garde AST/SHA vs micro-module `protocol/`
- **Question** : Faut-il extraire un micro-module `protocol/` partagé ou verrouiller la parité `CPU`↔`GPU` par garde AST + SHA dans [scripts/verify_docs.go](scripts/verify_docs.go) tout en corrigeant les micro-dérives existantes ?
- **Options** :
  1. **(Recommandé)** Garde de parité AST + empreinte SHA-256 normalisée dans [scripts/verify_docs.go](scripts/verify_docs.go) (nouvelle **Règle 7** `checkRule7ProtocolParity` + témoins négatifs `--self-test`), préservant `0` `go.sum` et `ADR-002`, précédée de la réconciliation des dérives confirmées (`ed25519.go`, `compare.go`/`TitanCertificate`, `IsPrime64`, `ComputeCertSHA256`, `VerifyMerkleInclusion`/`verifyMerkleInclusionUnchecked`, masques `386`-safe de `sci61.go`).
  2. Extraire un 5e module `protocol/` + `go.work` (casse `ZeroThirdPartyDeps`/`0` `go.sum` dans `GPU`, complexifie `Dockerfile` et `titancert-wasm`, ne supprime pas la séparation légitime `[]big.Word` vs `[]uint64`).
  3. Se reposer uniquement sur `scripts/test-interop.{sh,ps1}` (a déjà laissé passer 2 dérives réelles).
- **Preuve vérifiée dans le code** : `git diff --no-index` entre `CPU/internal/{fibc,oracle}` et `GPU/internal/{fibc,oracle}` : **Dérive #1** [CPU/internal/oracle/ed25519.go](CPU/internal/oracle/ed25519.go) (`:211-219` accepte graine hex 64 o sans `\n`) vs [GPU/internal/oracle/ed25519.go](GPU/internal/oracle/ed25519.go) (`:227` rejette) ; **Dérive #2** [CPU/internal/oracle/compare.go](CPU/internal/oracle/compare.go) (`m1_m2_step_mod_ok`, `challenge_residues_len`) vs [GPU/internal/oracle/compare.go](GPU/internal/oracle/compare.go) (`challenge_prime_len`, `countShared := EffectiveSequence(a) == SequenceLucas`), et ordre des champs `TitanCertificate` différent entre [CPU/internal/oracle/oracle.go](CPU/internal/oracle/oracle.go) (`:135-173`) et [GPU/internal/oracle/oracle.go](GPU/internal/oracle/oracle.go) (`:145-183`) ; **Dérives AST #3–#5** : `IsPrime64` (`>> (uint(s) & 0x3f)` vs `>> uint(s)`), `ComputeCertSHA256` (`ProtocolVersion < 0`, `writeV12CertTranscript` vs inline, `h.Sum(sum[:0])` vs `h.Sum(nil)`) et `VerifyMerkleInclusion` (inline dans `CPU` vs délégation à `verifyMerkleInclusionUnchecked` dans `GPU`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-B12.1`, `EX-B12.2`.

---

### 4.2 Noyau CPU, Seuils et Dé-sédimentation (`Q-C1`..`Q-C9`)

#### `Q-C1` — Alignement de `nttBudgetKneeBytes` (`budget.go`) et `defaultNTTThresholdWords` (`ntt_3p64.go`)
- **Question** : Comment aligner `nttBudgetKneeBytes = 868 << 20` (`~F(10,49B)`) et `defaultNTTThresholdWords = 192 << 20` mots (`1536 MiB`, `~F(18,56B)`) sans briser `ADR-0017` ni `TestCompactModeReachableAt100B` ?
- **Options** :
  1. **(Recommandé)** Conserver `defaultNTTThresholdWords = 192 << 20` (`1536 MiB`), corriger le commentaire erroné de [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go) (`~F(17.7B)` → `~F(18.56B)`), remplacer la somme additive de [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go) et de son miroir [Colab/internal/remoteprobe/probe.go](Colab/internal/remoteprobe/probe.go) (ainsi que le modèle linéaire `16×` de [Cockpit/internal/domain/index.go](Cockpit/internal/domain/index.go)) par le **modèle physique séquentiel en 2 régimes à enveloppe monotone** ancré sur `NTTBudgetKneeBytes = 1536 << 20` (pente asymptotique `4×`), mettre à jour la prose active (`CPU/README.md`, `CPU/docs/{ARCH,PERFORMANCE}.md`, `SAD.md`), et verrouiller l'égalité dans [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go) (`0` nouvelle arête DAG).
  2. Abaisser `defaultNTTThresholdWords` à `112 << 20` mots (`896 MiB`) (enfreint `ADR-0009 R4`/`ADR-0017 D1` sans duel ABBA et laisse l'asymptote à `3×` sous-estimant Compact au-delà de `300B`).
  3. Relever naïvement `nttBudgetKneeBytes` à `1536 MiB` dans la formule additive `base*18 + excess*3` (prouvé cassé : `F(50B) = 35,88 GiB > 32 GiB`, `F(100B) = 48,01 GiB > 48 GiB`, rendant le mode Compact inatteignable à `100B`).
- **Preuve vérifiée dans le code** : [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go) (`:79,:143-163`), [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go) (`:19-20`), [CPU/internal/fibonacci/fft.go](CPU/internal/fibonacci/fft.go) (`:517-524,:599-605`), faille sur `F(18,55B)` (working set Fermat `19,48 GiB` vs estimation actuelle `18,49 GiB`), et validation arithmétique exacte (`F(10B) = 15,807 GiB` bit-identique, `F(18,55B) = 28,246 GiB`, `F(50B) = 28,260 GiB ∈ [20, 32] GiB`, `F(100B) = 37,510 GiB ∈ [36, 48] GiB` et `<= 40 GiB`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C1.1`, `EX-C1.2`, `EX-C1.3`.

#### `Q-C2` — Contrat `DoublingStepExecutor` et périmètre exact de purge de la boucle legacy 3-produits
- **Question** : Faut-il promouvoir Takahashi directement dans `DoublingStepExecutor` et supprimer tout le chemin legacy à 3 produits (~470 LOC), ou conserver un repli basé sur `Multiplier` ?
- **Options** :
  1. **(Recommandé)** Promouvoir le contrat Takahashi unique directement dans `DoublingStepExecutor`, supprimer les interfaces redondantes (`takahashiStepExecutor`, `takahashiSequenceExecutor`), les type-assertions dynamiques, les 5 helpers FFT legacy, les 2 helpers `math/big` legacy et `executeDoublingLoopGenericSequence`, tout en migrant les 4 tests de sûreté (`ANOM-03`, `A-17`, `-race`) vers `executeTakahashiStepFFT`.
  2. Conserver un repli générique 2-carrés sur `Multiplier` (indirection morte sans implémenteur externe).
  3. Statu quo (~470 LOC mortes couvertes uniquement par `legacyOnlyStrategy`/`stubNonTakahashiStrategy`).
- **Preuve vérifiée dans le code** : `Select-String` sur tout `CPU/` prouve `0` appelant externe hors `CPU/internal/fibonacci/` ; recensement exact dans [CPU/internal/fibonacci/fft.go](CPU/internal/fibonacci/fft.go), [CPU/internal/fibonacci/doubling_framework.go](CPU/internal/fibonacci/doubling_framework.go), [CPU/internal/fibonacci/strategy.go](CPU/internal/fibonacci/strategy.go), [CPU/internal/fibonacci/lucas.go](CPU/internal/fibonacci/lucas.go), et des 4 tests critiques dans `fft_test.go:185-218` et `fft_race_test.go:17-41,45-73,133-185`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C2.1`, `EX-C2.2`, `EX-C2.3`.

#### `Q-C3` — Propriétaire unique de la notation scientifique et impact DAG `CPU/internal/arch_test.go`
- **Question** : `internal/bigfft` (`nil`) et `internal/fibc` (`nil`) étant deux feuilles mutuellement isolées, où héberger le moteur scientifique unique ?
- **Options** :
  1. **(Recommandé)** Faire d'`internal/fibc` le propriétaire unique ; supprimer `CPU/internal/bigfft/scientific.go` (753 LOC), `CPU/internal/fibonacci/scientific.go` (30 LOC) et `CPU/internal/orchestration/scientific.go` (30 LOC) — soit **813 LOC supprimées** ; brancher `internal/cli` sur `internal/fibc` (arête existante) et ajouter **1 seule arête propre `internal/tui → internal/fibc`** dans [CPU/internal/arch_test.go](CPU/internal/arch_test.go) (**24 paquets / 50 arêtes**).
  2. Garder le relais `orchestration/scientific.go` et ajouter `internal/orchestration → internal/fibc` (même coût `24/50` mais couple `orchestration` au format binaire).
  3. Déplacer dans `internal/format` (brise la propriété feuille `nil` de `fibc` et la parité `CPU`↔`GPU`).
- **Preuve vérifiée dans le code** : [CPU/internal/arch_test.go](CPU/internal/arch_test.go) (`:44` `bigfft`, `:52-56` `cli`, `:62` `fibc`, `:74-77` `orchestration`, `:81-84` `tui`) ; `0` appelant réel dans `bigfft`/`fibonacci`/`orchestration` hors relais ; tous les appelants réels sont dans `cli/display.go` (9), `cli/list.go` (3), `cli/cert.go:152` (1) et `tui/logs.go:207` (1).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C3.1`, `EX-C3.2`.

#### `Q-C4` — Conciliation sémantique `sci61.go` (fail-closed, parité AST `GPU`) vs `*big.Int` total (`numDigits`, 0-alloc)
- **Question** : Comment concilier `FormatScientific61` (fail-closed `<= 8` limbes, `<= 2^61`, sans `numDigits`, parité AST `Q-B12`) avec `FormatScientific`/`AppendScientificWords` (`*big.Int` total, `numDigits` exact avant retenue, 0 alloc/op) ?
- **Options** :
  1. **(Recommandé)** Garder [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) 100 % fail-closed et AST-identique à [GPU/internal/fibc/sci61.go](GPU/internal/fibc/sci61.go), et créer un fichier compagnon **`CPU/internal/fibc/scientific_words.go`** en 2 étages : (1) voie rapide `O(1)` 0-alloc sur pile (`[BoundaryLimbWindow]uint64` + `[40]byte`) calculant `numDigits = exp10_avant_retenue + 1` (et échouant vers l'étage 2 en `formatDecadeStraddle` si `!exactIn`), (2) repli binaire exact (~60 LOC, zéro `big.Float`, `5^s << s` + `QuoRem`) pour les points milieux / décades tronqués et `bitlen > 2^61`.
  2. Supprimer le repli exact (casse les tests de points milieux exacts et `cli/cert.go:147-156`).
  3. Rendre `FormatScientific61` tolérant (casse `TitanCert` fail-closed et la parité `GPU`).
- **Preuve vérifiée dans le code** : `CPU/internal/bigfft/scientific.go:404-410` (`99_999_999` à `P=7` → `1.000000e+08`, `numDigits = 8`, pas `9`), [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) (`:70-112` `bf768` déjà sur pile, `:130-139` `formatDecadeStraddle` ambigu sur `numDigits` quand `!exactIn`), `CPU/internal/cli/cert.go:147-156`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C4.1`, `EX-C4.2`.

#### `Q-C5` — Respect de `cfg.*Explicit` dans `finalizeStrategyResult` sans polluer le profil persisté
- **Question** : Comment résoudre la divergence Run 1 vs Run 2 où `finalizeStrategyResult` écrase `cfg.Threshold`/`FFTThreshold`/`StrassenThreshold` même lorsque le drapeau CLI explicite est posé ?
- **Options** :
  1. **(Recommandé)** Dissocier persistance et application runtime dans `finalizeStrategyResult` : sauvegarder le `*CalibrationProfile` mesuré brut sur disque (`profile.SaveProfile(profilePath)`), puis appliquer `updated := applyProfileThresholds(cfg, profile)` afin que les flags/env explicites gagnent toujours sans corrompre le profil JSON.
  2. Laisser `finalizeStrategyResult` écraser `cfg.*Explicit` au Run 1 (viole [CPU/internal/config/thresholds.go](CPU/internal/config/thresholds.go) `:5-11`).
  3. Persister `updated` sur disque (pollue le profil global avec un pin CLI ponctuel).
- **Preuve vérifiée dans le code** : [CPU/internal/calibration/calibration.go](CPU/internal/calibration/calibration.go) (`:505-517` `applyProfileThresholds`, `:572-583` `finalizeStrategyResult`, `:640-652` `saveCalibrationProfile`) et [CPU/internal/config/thresholds.go](CPU/internal/config/thresholds.go) (`:5-11`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C5.1`.

#### `Q-C6` — Protocole statistique ABBA, `Confidence` honnête dans `CompleteStrategy` et `CurrentProfileVersion = 6`
- **Question** : Faut-il aligner `CompleteStrategy` (aujourd'hui 1 essai linéaire et `Confidence = 1.0` codé en dur) sur le protocole 3 rondes ABBA par médiane de `RunCalibration` et incrémenter `CurrentProfileVersion` ?
- **Options** :
  1. **(Recommandé)** Unifier `calibrationRunner.findBest` sur jusqu'à `calibrationPassTrials = 3` rondes entrelacées avant/arrière par médiane (`medianDuration`), calculer `Confidence` honnêtement selon `(measuredDims / 3.0) * (minRounds / trials)` (`3/3` sur 3 rondes = `1.0`, `2/3` sans `matrix` = `0.67`, `1/3` = `0.33`), et incrémenter `CurrentProfileVersion` de `5` à `6` pour invalider les profils v5 biaisés.
  2. Garder 1 seul essai dans `CompleteStrategy` et corriger uniquement `Confidence` (laisse `--auto-calibrate` exposé à la dérive thermique et aux pics d'ordonnancement).
- **Preuve vérifiée dans le code** : [CPU/internal/calibration/calibration.go](CPU/internal/calibration/calibration.go) (`:34,:42,:276-346`), [CPU/internal/calibration/runner.go](CPU/internal/calibration/runner.go) (`:62-72`), [CPU/internal/calibration/strategy_complete.go](CPU/internal/calibration/strategy_complete.go) (`:81-114`), [CPU/internal/calibration/profile.go](CPU/internal/calibration/profile.go) (`:66`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C6.1`, `EX-C6.2`, `EX-C6.3`.

#### `Q-C7` — Correction de `FastStrategy` (`OptimalStrassenThreshold = 0`), confiance persistée et `defaultStrassenThresholdBits`
- **Question** : Comment corriger la persistance de `OptimalStrassenThreshold = 0` et `Confidence = 1.0` dans `FastStrategy`, ainsi que le décalage `defaultStrassenThresholdBits = 256` vs `DefaultStrassenThreshold = 1024` ?
- **Options** :
  1. **(Recommandé)** Dans [CPU/internal/calibration/strategy_fast.go](CPU/internal/calibration/strategy_fast.go), substituer `config.EstimateOptimalStrassenThreshold()` quand `BaseConfig.StrassenThreshold <= 0`, plafonner `profile.Confidence` persistée à `partialCalibrationConfidence` (`0.33`) tout en retournant `Confidence(results.Confidence)` pour l'escalade (`0.5`), et initialiser `defaultStrassenThresholdBits.Store(DefaultStrassenThreshold)` (`1024`) dans [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:28`).
  2. Corriger seulement `OptimalStrassenThreshold = 0` (laisse un micro-benchmark 1-dimension revendiquer `Confidence = 1.0`).
- **Preuve vérifiée dans le code** : [CPU/internal/calibration/strategy_fast.go](CPU/internal/calibration/strategy_fast.go) (`:53-59`), [CPU/internal/calibration/microbench.go](CPU/internal/calibration/microbench.go) (`:336-354`), [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:28` vs `constants.go:101`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C7.1`, `EX-C7.2`.

#### `Q-C8` — Suppression du double plancher `FFTThreshold` (`1800` mots) côté `internal/fibonacci`
- **Question** : Comment supprimer la barrière silencieuse `defaultFFTThresholdWords = 1800` mots dans `MatrixExp`, `smartMultiply`/`smartSquare` et `FFTOnlyStrategy.Multiply`/`Square` sans casser les tests rapides ?
- **Options** :
  1. **(Recommandé)** Faire d'`Options.FFTThreshold` (en bits) la source de vérité unique dans `internal/fibonacci` via des entrées explicites `bigfft.MulFFTToContext`/`SqrFFTToContext` sans double garde `1800` mots, tout en préservant `defaultFFTThresholdWords = 1800` sur les API génériques `bigfft.Mul`/`MulTo`/`Sqr`/`SqrTo`/`MulUncached` (consommées par `microbench.go` et les tests `bigfft`).
  2. Imposer le plancher dur `1800` mots aussi dans `AdaptiveStrategy`/`FFTOnlyStrategy` (casse `TestFastDoublingFullNTTCycle`, `TestTakahashiSteps_EvenOddAndSign`, `TestLucasAndPairParityAllNativeEngines`).
  3. Rejeter `--fft-threshold < 115200` dans `config.Validate` (casse les tests/benchmarks forcés et varie en 32/64 bits).
- **Preuve vérifiée dans le code** : [CPU/internal/bigfft/fft.go](CPU/internal/bigfft/fft.go) (`:50,:148,:199`), [CPU/internal/fibonacci/strategy.go](CPU/internal/fibonacci/strategy.go) (`:142-147` vs `:187,:207`), [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:185,:257-266,:711-715,:761-765`), [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go) (`:34-66`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C8.1`, `EX-C8.2`.

#### `Q-C9` — Propagation de `ctx` et du mode NTT `Compact` (`< 48 GiB`) dans `fftmulTo`/`fftsqrTo` et `matrix_ops.go`
- **Question** : Comment propager l'annulation `ctx` et le mode `compact` dans `bigfft`, `fibonacci` et `matrix_ops.go` (qui contourne aujourd'hui entièrement `NTTThresholdWords()`, `compact` et `ctx`) ?
- **Options** :
  1. **(Recommandé)** Introduire les variantes contextuelles dans `internal/bigfft` (`MulToContext`, `MulFFTToContext`, `MulUncachedContext`, `SqrToContext`, `SqrFFTToContext`, `TransformCachedWithBumpContext`, `MulCachedWithBumpContext`, `SqrCachedWithBumpContext`) avec wrappers rétrocompatibles, factoriser `shouldUseCompactNTT(memLimitBytes)` dans `internal/fibonacci`, propager `ctx` + `compact` partout, et activer le basculage NTT dans `executeMatrixFFTProducts`/`squareTwoMatrixElementsFFT`/`squareThreeMatrixElementsFFT` (tout en préservant `ValidateMemoryBudget` no-limit).
  2. Ne propager que dans `fftmulTo`/`fftsqrTo` sans toucher `matrix_ops.go` (laisse `MatrixExp` bloqué en Fermat sur `50B`/`100B` et sourd à `ctx`).
- **Preuve vérifiée dans le code** : [CPU/internal/bigfft/fft_core.go](CPU/internal/bigfft/fft_core.go) (`:78-84,:106-111,:140-145`), [CPU/internal/fibonacci/fft.go](CPU/internal/fibonacci/fft.go) (`:551,:566`), [CPU/internal/fibonacci/lucas.go](CPU/internal/fibonacci/lucas.go) (`:354`), [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:105,:146-152,:240,:600,:649` : 0 appel à `NTTThresholdWords()`). Impact DAG : **0 changement**.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-C9.1`, `EX-C9.2`.

---

### 4.3 Vérification formelle et *property-based* (`Q-F1`..`Q-F12`)

#### `Q-F1` — Emplacement des artefacts formels et découpage des 3 skills locaux `.agents/skills/`
- **Question** : Où placer les specs SMT-LIB2, les specs TLA+, les tests property-based et combien de skills locaux `.agents/skills/verify-formal-<zone>/SKILL.md` créer ?
- **Options** :
  1. **(Recommandé)** 3 skills locaux ciblés par promesse (`.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md`) + un répertoire racine dédié `formal/` (`formal/tools.env`, `formal/smt/`, `formal/tla/`, `formal/scripts/`), tandis que les tests Go vivent dans leurs paquets natifs (`CPU/internal/.../*_rapid_test.go`, `Cockpit/internal/.../*_fuzz_test.go`).
  2. Un seul méga-skill englobant Z3 + rapid + fuzz + TLC.
  3. Placer `.smt2` et `.tla` à l'intérieur de `CPU/` et `Cockpit/` (collision avec les scanners d'invariants de modules).
- **Preuve vérifiée dans le code** : [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) (`:35-177`), [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) (`:38-118,:362-391`), [CPU/internal/arch_test.go](CPU/internal/arch_test.go) (`:25-83`), [Cockpit/internal/arch_test.go](Cockpit/internal/arch_test.go) (`:18-65`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F1.1`, `EX-F1.2`.

#### `Q-F2` — Épinglage des outils (`Z3`, `tla2tools.jar`), exécution Windows vs WSL et branchement gates
- **Question** : Comment installer/épingler `Z3` et `TLC` sur ce poste (Windows 11 + `go1.27.5` + OpenJDK 21 ; WSL2 `go1.22.2`) et les brancher sans bloquer `scripts/check.ps1` ?
- **Options** :
  1. **(Recommandé)** Exécution **native Windows** (avec parité `sh` Linux/WSL) : `tla2tools.jar` via OpenJDK 21 déjà installé et binaire CLI `z3.exe`/`z3` téléchargé dans un cache hors-git (`%LOCALAPPDATA%\fib-formal-tools\` / `~/.cache/fib-formal-tools/`) vérifié par SHA-256 depuis `formal/tools.env` via `formal/scripts/bootstrap.{ps1,sh}`. Les tests `rapid` (`CPU`) et corpus seeds `testing.F` (`Cockpit`) tournent toujours dans `scripts/check.{ps1,sh}` (`go test -race ./...`) ; Z3 + TLC + fuzzing profond tournent via `formal/scripts/verify-formal.{ps1,sh}` et cible `Makefile` `verify-formal` (`< 60 s`, 0 CU/USD).
  2. Rendre `z3` et `tla2tools.jar` obligatoires dans `scripts/check.ps1` (bloque sans pré-téléchargement).
  3. Utiliser `z3-solver` Python global et Go sous WSL (bloqué par `go1.22.2 < 1.26.1` sous WSL).
- **Preuve vérifiée dans le code & sonde** : sonde poste (`go1.27.5`, `gcc`, `OpenJDK 21.0.13.1`, `Python 3.14.11` sous Windows ; `go1.22.2` sous WSL ; `z3` et `tla2tools.jar` absents) ; [scripts/check.ps1](scripts/check.ps1) (`:49-79`) ; [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) (`:164-174` `ZeroCUAutomatedGates`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F2.1`, `EX-F2.2`.

#### `Q-F3` — Discipline `sync_commit`, verrou AST et harnais automatisé de preuve par mutation
- **Question** : Comment garantir dans le temps que modèles et propriétés ne dérivent pas du code et restent « capables d'échouer » ?
- **Options** :
  1. **(Recommandé)** Triple verrouillage : (a) `sync_commit` + `git diff <sync_commit>..HEAD -- <fichiers>` dans les 3 `SKILL.md` ; (b) `formal/smt/ast_lock.json` (condensat SHA-256 canonique de l'AST des fonctions Go couvertes) ; (c) script `formal/scripts/test-mutations.ps1` exécutant les **14 mutations obligatoires** sur des copies temporaires (`[System.IO.Path]::GetTempPath()`, zéro modification du working tree) et exigeant `14/14` échecs avec contre-exemple.
  2. Mutations manuelles ponctuelles à la livraison uniquement.
- **Preuve vérifiée dans le code** : précédent mécanique `scripts/verify_docs.go --self-test` et `TestInvariantCheckersRejectViolations` ([CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) `:180`, [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) `:205`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F3.1`.

#### `Q-F4` — Théories SMT (`QF_BV` + `QF_FPBV`) et catalogue des propriétés sans borne sur 64/128/192 bits
- **Question** : Quelles théories SMT-LIB2 et quelles obligations mathématiques prouver sur `ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_words_64.go`, `oracle.go`, `lucas.go`, `gc_control.go` et `budget.go` ?
- **Options** :
  1. **(Recommandé)** Combiner **`QF_BV`** (arithmétique entière/modulaire/Garner/bitlen) et **`QF_FPBV`** (`(_ FloatingPoint 11 53)` `RNE` pour `saturatingScaleSysBytes` qui passe par `float64`) avec des preuves algébriques guidées par témoins (*witness-guided linear identities*, sans `bvurem` sur produits bivariés) sur 4 modules : `ntt_arith.smt2`, `garner_192.smt2`, `oracle_bitlen.smt2`, `memory_sat.smt2` (`< 2 s` par fichier, `< 10 s` total).
  2. `QF_BV` uniquement en approximant `float64` par des entiers.
  3. Encodage naïf `(bvurem (bvmul a b) P)` partout (risque d'explosion SAT).
- **Preuve vérifiée dans le code** : [CPU/internal/bigfft/ntt_primes.go](CPU/internal/bigfft/ntt_primes.go) (`:16-51,:65-81,:85-158`), [CPU/internal/bigfft/ntt_kernels_ref.go](CPU/internal/bigfft/ntt_kernels_ref.go) (`:893-906,:911-953`), [CPU/internal/bigfft/ntt_words_64.go](CPU/internal/bigfft/ntt_words_64.go) (`:96-103`), [CPU/internal/oracle/oracle.go](CPU/internal/oracle/oracle.go) (`:42-44,:62-65,:177-193`), [CPU/internal/oracle/lucas.go](CPU/internal/oracle/lucas.go) (`:46-54`), [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go) (`:39,:258-280`), [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go) (`:268-285`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F4.1`, `EX-F4.2`, `EX-F4.3`, `EX-F4.4`.

#### `Q-F5` — Correspondance fidèle code Go ↔ SMT-LIB2 (`go/ast` extracteur + verrou AST)
- **Question** : Comment garantir la fidélité continue entre le code Go réel et les fichiers `.smt2` sans écrire un compilateur Go→SMT fragile ?
- **Options** :
  1. **(Recommandé)** Outil Go stdlib `formal/smt/gen_smt.go` (`go/parser` + `go/ast`) injectant directement les constantes numériques depuis le code Go dans les `.smt2` et vérifiant l'empreinte SHA-256 AST canonique (hors commentaires/espaces) de chaque fonction prouvée contre `formal/smt/ast_lock.json`.
  2. Écrire les `.smt2` à la main et se reposer sur `git diff` seul.
  3. Traducteur AST Go → SMT-LIB2 générique.
- **Preuve vérifiée dans le code** : modèle établi par [scripts/verify_docs.go](scripts/verify_docs.go) (`go/parser` + `go/ast`, 0 dépendance tierce).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F5.1`.

#### `Q-F6` — Bornes, exclusions des noyaux `.s`, hypothèses hors-SMT et 5 mutations SMT
- **Question** : Comment couvrir les noyaux assembleur `.s`, déclarer les hypothèses hors-SMT et prouver la sensibilité des specs Z3 ?
- **Options** :
  1. **(Recommandé)** Déclarer `ntt_kernels_amd64.s` et `ntt_kernels_arm64.s` **hors portée Z3** et fonder leur assurance sur la chaîne composée **(Preuve Z3 exhaustive sur `*_ref.go` + `ntt_primes.go`) + (Différentiel `rapid` ASM vs Baseline étendant `TestNTTKernelParityBaselineVsASM`)** ; déclarer explicitement les hypothèses hors-SMT `(H1)` écart diophantien `log2PhiHi:Lo` vs $\log_2(\phi) \in \mathbb{R}$ sur `n <= 2,5e18` et `(H2)` borne de convolution Pass 2 `ntt_3p64.go:138` ; imposer 5 mutations obligatoires (`M-SMT-1..5`).
  2. Tenter de lifter l'assembleur Plan 9 Go en SMT-LIB2.
- **Preuve vérifiée dans le code** : [CPU/internal/bigfft/ntt_kernels_asm_test.go](CPU/internal/bigfft/ntt_kernels_asm_test.go) (`:36-187`), [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go) (`:132-141`), `CPU/internal/oracle/lucas_test.go:130-165`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F6.1`, `EX-F6.2`.

#### `Q-F7` — Résolution `pgregory.net/rapid` vs `Cockpit/` `ZeroThirdPartyDeps` et migration de `gopter`
- **Question** : Comment outiller le *property-based testing* dans `CPU/` (qui utilise `gopter`) et dans `Cockpit/` (qui impose `0` dépendance tierce et `0` `go.sum`) ?
- **Options** :
  1. **(Recommandé)** Stratégie duale : dans `CPU/`, remplacer `github.com/leanovate/gopter v0.2.11` par `pgregory.net/rapid` (`0` dépendance nette ajoutée, suppression du `//nolint:gocritic` de [fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) `:242`) ; dans `Cockpit/`, utiliser **`testing.F` (Go stdlib)** + harnais machine à états déterministe (~80 LOC) (`0` dépendance tierce, `0` `go.sum`, DAG `10/22/2` intact).
  2. Sous-module externe `formal/cockpit-rapid/go.mod` avec `replace` (techniquement impossible : Go interdit d'importer `Cockpit/internal/*` hors du module `Cockpit`).
  3. Relâcher `ZeroThirdPartyDeps` dans `Cockpit/` (viole un invariant fondateur).
- **Preuve vérifiée dans le code** : [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) (`:71-82,:470-500`), [Cockpit/internal/arch_test.go](Cockpit/internal/arch_test.go) (`:18-65`), [CPU/go.mod](CPU/go.mod) (`:11`), [CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) (`:8-10,:242`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F7.1`, `EX-F7.2`.

#### `Q-F8` — Machines à états `pgregory.net/rapid` dans `CPU/` et 4 mutations CPU
- **Question** : Quelles machines à états, propriétés algébriques/différentielles et mutations implémenter avec `pgregory.net/rapid` dans `CPU/` ?
- **Options** :
  1. **(Recommandé)** 2 machines à états `rapid.Repeat` (`CPU/internal/fibc/merkle_rapid_test.go` avec `chunkSize ∈ {1,2,4,8,16,32,64}` + `CPU/internal/fibonacci/memory/gc_control_rapid_test.go` sur pool `K ∈ [1, 6]` contrôleurs), migration des 4 propriétés de [fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) (`Cassini`, `Recurrence`, `Doubling`, `GCD`), propriété différentielle `CPU/internal/bigfft/ntt_kernels_rapid_test.go` (ASM vs Baseline), et 4 mutations obligatoires (`M-PROP-1..4`).
  2. Tester `MerkleBuilder` uniquement avec `chunkBytes >= 1 MiB` (trop lent, ne couvre que 1–3 chunks).
- **Preuve vérifiée dans le code** : [CPU/internal/fibc/merkle.go](CPU/internal/fibc/merkle.go) (`:39-150,:155-225,:275-330`), [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go) (`:57-237`), [CPU/internal/bigfft/ntt_kernels_asm_test.go](CPU/internal/bigfft/ntt_kernels_asm_test.go) (`:36-187`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F8.1`, `EX-F8.2`, `EX-F8.3`, `EX-F8.4`.

#### `Q-F9` — Fuzzing et machines à états zéro-dépendance (`testing.F`) dans `Cockpit/` et 2 mutations
- **Question** : Quels générateurs et invariants zéro-dépendance écrire sur `exitnorm.go` et `scheduler.go` dans `Cockpit/` ?
- **Options** :
  1. **(Recommandé)** Deux cibles `testing.F` (corpus seeds exécutés à chaque `go test -race ./...` + campagne `-fuzztime` dans `verify-formal`) : `Cockpit/internal/adapters/exitnorm_fuzz_test.go` (`FuzzNormalizeExitCode`) et `Cockpit/internal/scheduler/scheduler_fuzz_test.go` (`FuzzSchedulerStateMachine` avec décodeur d'opcodes + `fakeExecutor`/`fakeBuilder` à barrières déterministes), plus 2 mutations obligatoires (`M-PROP-5..6`).
  2. Conserver uniquement les tables statiques existantes.
- **Preuve vérifiée dans le code** : [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) (`:13-155`), [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`:100-578`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F9.1`, `EX-F9.2`, `EX-F9.3`.

#### `Q-F10` — Architecture des 3 spécifications TLA+ (`TLC`), invariants `Safety`/`Liveness` et bornes
- **Question** : Faut-il un modèle TLA+ monolithique ou 3 modèles modulaires alignés sur les pas atomiques du code Go/Python ?
- **Options** :
  1. **(Recommandé)** 3 spécifications TLA+ indépendantes sous `formal/tla/` (`< 25 s` cumulés sur OpenJDK 21 `-workers auto -XX:+UseParallelGC`) : `GCController.tla/.cfg` (+ `GCController_SharedBug.cfg`), `CockpitScheduler.tla/.cfg`, `ProcessSupervision.tla/.cfg`, chacune avec `StutterWhenAllDone` pour vérifier l'absence de vrai interblocage sans `-deadlock` sur les modèles concurrents.
  2. Un seul modèle monolithique (explosion combinatoire inutile entre `CPU/` et `Cockpit/`).
- **Preuve vérifiée dans le code** : [CPU/internal/fibonacci/memory/gc_control.go](CPU/internal/fibonacci/memory/gc_control.go) (`:142-237`), [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`:100-578`), [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go) (`:13-198`), [Cockpit/internal/adapters/proc_windows.go](Cockpit/internal/adapters/proc_windows.go) (`:64-131`), [Cockpit/internal/adapters/proc_unix.go](Cockpit/internal/adapters/proc_unix.go) (`:23-43`), [Cockpit/internal/adapters/colab.go](Cockpit/internal/adapters/colab.go) (`:449-465,:661-668`), [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`:26,:133-197`).
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F10.1`, `EX-F10.2`, `EX-F10.3`.

#### `Q-F11` — Preuve par mutation TLC (3 mutations minimales obligatoires)
- **Question** : Quelles cassures volontaires introduire dans les 3 modèles TLA+ pour prouver la sensibilité de TLC ?
- **Options** :
  1. **(Recommandé)** 3 mutations obligatoires intégrées à `formal/scripts/test-mutations.ps1` : `M-TLA-1` (`GCController.tla`, suppression garde `gcActiveDepth = 0`), `M-TLA-2` (`CockpitScheduler.tla`, inversion `gpuLocalSem` ↔ `heavyLocalSem` pour un seul de deux jobs `gpu-cuda` lourds), `M-TLA-3` (`ProcessSupervision.tla`, suppression `WSLReceiveEOFAndSIGTERM`).
  2. Ne muter qu'un seul des 3 modèles.
- **Preuve vérifiée dans le code** : correspondance directe aux mécanismes de protection `gc_control.go:148`, `scheduler.go:546-576`, `wsl_supervisor.py:157-187`.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F11.1`.

#### `Q-F12` — Gabarit normatif `stateDiagram-v2` et 3 skills locaux `.agents/skills/verify-formal-*/SKILL.md`
- **Question** : Quel format normatif imposer pour le rendu Mermaid `stateDiagram-v2` et les 3 skills locaux ?
- **Options** :
  1. **(Recommandé)** Imposer le gabarit exact de `verification-formelle.md` §4 et §6 (référence du skill `verif-projet`, hors dépôt, reprise intégralement en §5.4.6 ; `<= 20` transitions, libellés métier/code, guillemets autour de parenthèses/crochets, classe `violation` rouge sur contre-exemples, tableau étape → action code → état → invariant) et livrer 3 `SKILL.md` complets sans aucun placeholder.
  2. Laisser des sorties brutes Z3/TLC sans traduction française ni diagramme.
- **Preuve vérifiée dans le code** : `.agents/` est absent à `HEAD = e4603dc` ; les 3 zones (`arith`, `states`, `concurrency`) couvrent 100 % des cibles Phase 4.
- **Décision auto-retenue** : **Option 1 `(Recommandé)`**.
- **Exigences découlantes** : `EX-F12.1`.

---

## 5. Spécification normative détaillée par phase

### 5.1 Phase 1 — Réparation `HEAD`, Durcissement `Cockpit` et Alignement mémoire NTT

#### Phase 1a — Réparation `HEAD` (`e4603dc`) et gouvernance documentaire

- **`EX-B1.1` (Zéro lien mort CI)** : aucune occurrence de lien Markdown relatif vers `.github/workflows/` dans tout le dépôt (`git grep -E '\]\([^)]*\.github/workflows' -- '*.md'` vide).
- **`EX-B1.2` (Requalification prose active et historique)** : mettre à jour [README.md](README.md) (`89-91`, `182`, `211-249`, `489`), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md) (47 lignes), les 6 `.md` de `CPU/` (`CONTRIBUTING.md:176`, `README.md:381`, `docs/BUILD.md:355`, `docs/PORTABILITY.md:22`, `docs/TESTING.md:148,504,525`, `docs/algorithms/GMP.md:190`), `GPU/README.md:248`, `CPU/.golangci.yml:70` et `CPU/scripts/tools.env:6` pour refléter la gouvernance par portes locales (`scripts/check.{ps1,sh}`, `Makefile`, `scripts/test-interop.{ps1,sh}`, `scripts/test-wasm-verifier.{ps1,sh}`). Conserver les traces historiques (`SAD.md` §0.2/§8.2, `CPU/CHANGELOG.md`, notes `.gitignore`) en texte brut rétrospectif *(retiré dans `e4603dc`)* sans lien hypertexte.
- **`EX-B1.3` (Agrégation complète des liens dans `CPU`)** : dans [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go) (`:665`, `checkMarkdownLinks`), remplacer le `return` anticipé par une agrégation complète via `errors.Join` (aligné sur `GPU`, `Colab` et `Cockpit`).

#### Phase 1b — Durcissement `Cockpit/internal/{domain,artifacts,adapters,discovery,scheduler}` et `wsl_supervisor.py`

- **`EX-B2.1` (`NormalizeExitCode` à 5 paliers déterministes)** : dans [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go), appliquer cet ordre, identique pour `cpu`, `gpu`, `colab` et un moteur inconnu :
  1. `exitCode == 0 && ctxErr == nil` → `OK` (seul chemin vers `OK`).
  2. Verdicts moteurs non ambigus qui priment sur une course d'expiration de contexte en fin de processus : `exitCode == 3` → `ERR_VERIFY_FAILED` (cohérent avec `EX-F9.1`) ; `exitCode == 2` sur `gpu` ou `colab` → `ERR_USAGE` (`ARC-07`) ; `exitCode == 137` avec indice OOM explicite (`\boom\b|out of memory|oom-killer|cannot allocate memory`) → `ERR_PREFLIGHT_RAM`.
  3. `ctxErr != nil` → `ERR_CANCELED` (`context.Canceled`), `ERR_TIMEOUT` (`context.DeadlineExceeded`), sinon `ERR_RUNTIME_IO`. Couvre `exitCode == 0` annulé (bogue actuel : `case 0` renvoie `OK`), le code `1` que Windows attribue à un processus tué par `Process.Kill` (`TerminateProcess(h, 1)`), `130`/`143`/`137` (sans OOM) sous `ctxErr`, et `exitCode == 5` (`ARC-07`).
  4. `130`/`137`/`143` sans `ctxErr` → `EX-B3.2`.
  5. Table du moteur (`cpu` : `1`, `2`, `4` ; `gpu`/`colab` : `4`, `5`), puis repli `ERR_RUNTIME_IO`.
- **`EX-B2.2` (`NormalizeFailureCode` non-`OK` par construction)** : exposer dans [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) :
  ```go
  func NormalizeFailureCode(engine string, exitCode int, ctxErr error, structuredCode, stderrText, jsonReason, fallbackCode string) string
  ```
  Invariants : (a) si `structuredCode` appartient à l'allowlist canonique et `!= domain.ErrCodeOK`, le retourner ; (b) sinon déléguer à la classification ; (c) si le résultat est `""` ou `domain.ErrCodeOK`, retourner `fallbackCode` (`ERR_VERIFY_FAILED` pour `verifyWithFibTitan` sur `!raw.Verified`, sinon `ERR_RUNTIME_IO`). Appliquer dans [verify.go](Cockpit/internal/adapters/verify.go), [cpu.go](Cockpit/internal/adapters/cpu.go) (`finalizeCPUResult`), [colab.go](Cockpit/internal/adapters/colab.go) (`finalizeColabProbeResult`, `finalizeColabRunResult`, `ColabSessionUp`, `ColabStop`) et [gpu.go](Cockpit/internal/adapters/gpu.go) (`planGPU` et `executeGPU`).
- **`EX-B2.3` (`verifyWithFibCalc` positif explicite)** : dans [Cockpit/internal/adapters/verify.go](Cockpit/internal/adapters/verify.go) (`:285-293`), exiger `resp.Status == domain.ProofVerifiedEndToEnd || resp.Status == domain.ProofCertConsistent` quand `exitCode == 0 && proc.Err == nil`, sinon `resp.OK = false` et `resp.ErrorCode = domain.ErrCodeVerifyFailed`.
- **`EX-B3.1` (Filtrage `[worker] phase=...`)** : ajouter `stripWorkerProgressLines(stderr string) string` retirant toute ligne matchant `^\[worker\]\s+phase=` avant analyse heuristique.
- **`EX-B3.2` (Signaux POSIX `128+sig` unifiés sur les 3 moteurs)** : étape 4 d'`EX-B2.1`, traitée avant la table du moteur pour `cpu`, `gpu` et `colab` (`137` avec OOM étant déjà résolu à l'étape 2 et `ctxErr != nil` à l'étape 3) :
  - `130` (`SIGINT`) et `143` (`SIGTERM`) → `ERR_CANCELED`.
  - `137` (`SIGKILL` sans OOM ni `ctxErr`) → `ERR_RUNTIME_IO`.
- **`EX-B3.3` (Motifs heuristiques bornés)** : remplacer les `strings.Contains` ambigus par des expressions régulières précompilées à frontières de mots :
  - `ERR_BINARY_MISSING` : retirer `"worker"` nu ; matcher `worker binary (not found|disallowed)|executable file not found|binary not found|no such file or directory.*(fibcalc|fibtitan|fibcolab|colab)` (plus `exec.ErrNotFound`/`os.ErrNotExist`).
  - `ERR_PREFLIGHT_DISK` : retirer `"/tmp"` et `"space"` nu ; matcher `\benospc\b|no space left|disk space|disk budget|spill filesystem|spill fs|fat32|\b9p\b|drvfs|punch_hole|/tmp.*(full|no space|disk)`.
  - `ERR_PREFLIGHT_RAM` : retirer `"ram"` nu et `"inproc"` nu ; matcher `\bram\b|\bvram\b|\boom\b|out of memory|memory error|memory[- ]limit|inproc ram|insufficient.*memory` (`memory error` couvre `apperrors.MemoryError` de `CPU`, dont le message est `"memory error: requested ..."`).
  - `ERR_AUTH_COLAB` : remplacer la sous-chaîne `"auth"` par `\bauth(entication|enticate|orization|orize)?\b` (rejette `"author"`, garde `colabcli.ErrAuthRequired` = `"authentication or scopes invalid"`) et borner les autres mots-clés existants (`\bscopes?\b`, `\badc\b`, `\btoken\b`, `\blogin\b`, `\bcredentials?\b`, `\bgcloud\b`).
  - Les motifs s'appliquent au texte passé en minuscules (`strings.ToLower`, comme aujourd'hui) ou portent `(?i)`. Un test de table confronte chaque sentinelle réelle des moteurs au code attendu : `MemoryError`, `MemoryLimitParseError`, `DiskSpaceError` (`CPU`) ; `ErrInsufficientRAMBudget`, `ErrInprocRAMExceeded`, `ErrInsufficientDiskBudget`, `ErrSpillFilesystemRejected`, `ErrWorkerBinaryMissing`, `ErrWorkerBinaryDisallowed` (`GPU`) ; `ErrColabNotFound`, `ErrAuthRequired`, `ErrQuotaUnavailable`, `ErrInsufficientDisk`, `ErrInsufficientRAM`, `ErrUnmeasuredRange` (`Colab`).
- **`EX-B4.1` (`--grace-seconds` dans `wsl_supervisor.py`)** : ajouter le drapeau CLI `--grace-seconds <float>` (défaut `5.0`, borné `[1.0, 120.0]`, rejet NaN/Inf/hors-bornes sur `stderr` avec exit `2`) et le passer à `terminate_group(pgid, proc, grace_seconds)`.
- **`EX-B4.2` (Propagation `GracePeriod` et marge externe Go)** : dans [Cockpit/internal/adapters/proc.go](Cockpit/internal/adapters/proc.go) :
  ```go
  const DefaultWSLGracePeriod = 5 * time.Second
  const WSLSupervisorOuterMargin = 3 * time.Second
  func BuildWSLSupervisedCommand(wslBin, targetBin string, targetArgs, cleanupDirs []string, gracePeriod time.Duration) (bin string, args []string)
  ```
  Si `gracePeriod <= 0`, utiliser `DefaultWSLGracePeriod` (`5s`) ; sinon borner à `[1s, 120s]`, faute de quoi `wsl_supervisor.py` sort en exit `2` sans lancer la cible ; émettre `"--grace-seconds", strconv.FormatFloat(grace.Seconds(), 'f', 1, 64)` avant `--`. Dans `awaitProcessWithCancel`, appliquer `outerGrace = innerGrace + WSLSupervisorOuterMargin` (`8s` par défaut au lieu des `6s` codés en dur aujourd'hui dans `awaitProcessWithCancel`, `38s` pour Colab/SSH `ColabGracePeriod = 35s`).
- **`EX-B5.1` (Confinement `realpath` dans `wsl_supervisor.py`)** : dans `is_allowed_cleanup_path(path)` et `list_wsl_checkpoints()`, rejeter `..`, vérifier `not os.path.islink` sur `/var/tmp/fibcockpit` et chaque composant intermédiaire jusqu'à `norm`, résoudre `base_real = os.path.realpath(ALLOWED_CLEANUP_PREFIX)` et `target_real = os.path.realpath(norm)`, et exiger `os.path.commonpath([base_real, target_real]) == base_real and target_real != base_real`. Les tests de comportement Python (symlink intermédiaire, `safe_cleanup`) lancent le script comme en production, via `wsl.exe -e /usr/bin/python3 -I` sous Windows ou `python3` sous Linux : `/var/tmp` et `os.symlink` n'ont pas de sémantique fiable sous Python Windows natif. Si aucun lanceur n'est disponible, le test appelle `t.Skip` avec la raison.
- **`EX-B5.2` (Suppression `ignore_errors=True` et propagation erreur)** : `safe_cleanup(dirs) -> (deleted: bool, errors: list[str])` sans `ignore_errors=True`, capturant `OSError` autour de `shutil.rmtree(norm)` (compatible Python 3.8–3.14+), écrivant chaque erreur sur `sys.stderr`, et ne posant `deleted = True` que lorsqu'un chemin existant avant `shutil.rmtree(norm)` n'existe plus après (un chemin déjà absent avant l'appel laisse `deleted = False` sans erreur). En mode `--cleanup-only`, émettre `{"deleted": deleted, "errors": errors}` et sortir avec exit `1` si `errors` non vide (`0` sinon). Propager l'erreur dans [Cockpit/internal/adapters/runner.go](Cockpit/internal/adapters/runner.go) (`deleteWSLCheckpoint(ctx, id) (deleted bool, err error)` retourne `(false, nil)` sur `{"deleted": false, "errors": []}` afin de préserver `artifacts.ErrNotFound` / HTTP 404 sur un identifiant inexistant, et `(false, err)` sur `exit != 0` ou `errors` non vide — pas de HTTP 204 ni de faux 404 en cas d'échec).
- **`EX-B6.1` (Validation `CalibrationProfile` & `LeaseFile`)** : dans [Cockpit/internal/domain/validate.go](Cockpit/internal/domain/validate.go), ajouter `ValidateStateFileID(field, id string) error` reposant sur `ValidateArtifactID` (`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`) et l'invoquer si non vide dans `validateCPUTargetSpec` (`CalibrationProfile`), `validateCommonRemoteTargetOptions` (`LeaseFile`) et `ValidateColabSessionUpRequest` (`LeaseFile`).
- **`EX-B6.2` (Confinement `os.Root` `profiles/` & `leases/`)** : dans [Cockpit/internal/artifacts/artifacts.go](Cockpit/internal/artifacts/artifacts.go), ouvrir `profilesRoot` (`<dataDir>/profiles`) et `leasesRoot` (`<dataDir>/leases`) en `os.Root` (fermés dans `Close()`), exposer `ProfilePath(id string) (string, error)`, `LeasePath(id string) (string, error)` et `ListLeasePaths() ([]string, error)` (filtrant les entrées de `<dataDir>/leases/` par `domain.ValidateArtifactID(name) == nil` afin d'ignorer les fichiers temporaires atomiques `.leases-*.tmp` créés par `LeaseStore.saveUnlocked` dans `Colab/internal/colabcli/leases.go:189`), et les résoudre dans `Runner` ([cpu.go](Cockpit/internal/adapters/cpu.go) `executeCPU` et [colab.go](Cockpit/internal/adapters/colab.go) `executeColab`/`ColabSessionUp`, sur une copie de `spec`/`req` + `toLinuxPathIfWindows` si `useWSL`, en conservant `BuildFibCalcArgs` et `BuildFibColabArgs` purs).
  - **Portée réelle** : `os.Root` valide la résolution au moment du contrôle (aucun lien symbolique ni `..` ne sort du dossier), mais le moteur rouvre lui-même le chemin transmis. La garantie effective repose donc sur `ValidateStateFileID` et la racine fixe ; un lien symbolique posé après le contrôle (TOCTOU) reste hors portée.
  - **Cohérence du filet `ColabStop`** : `LeaseStore.FindOrphans` (`Colab/internal/colabcli/leases.go:144`) ne voit que le magasin de baux qu'on lui passe, et `ColabStop` ([colab.go](Cockpit/internal/adapters/colab.go) `:728`) n'envoie aujourd'hui aucun `--lease-file`. `ColabStop(orphans)`, donc le filet de `Shutdown` (`EX-B8.3`), invoque `fibcolab stop --orphans` une fois pour le magasin par défaut puis une fois par chemin retourné par `ListLeasePaths()` (vérifié dans `Colab/internal/cli/parse.go:634`, `run.go:45,121` et `orchestrator/session.go:150-200` : `fibcolab stop --orphans --lease-file <path>` est déjà honoré).
- **`EX-B7.1` (Sanitization `cmd.Env` dans `RunProcess`)** : ajouter `ExtraEnv []string` à `ProcessSpec` ([proc.go](Cockpit/internal/adapters/proc.go) `:39`) et :
  ```go
  func BuildSanitizedEnv(baseEnv, extraEnv []string) []string
  ```
  Filtrage insensible à la casse sur allowlist explicite (`PATH`, `SYSTEMROOT`, `WINDIR`, `COMSPEC`, `PATHEXT`, `TEMP`, `TMP`, `TMPDIR`, `USERPROFILE`, `HOMEDRIVE`, `HOMEPATH`, `APPDATA`, `LOCALAPPDATA`, `HOME`, `USER`, `LOGNAME`, `XDG_*`, `LANG`, `LC_ALL`, `TZ`, `NUMBER_OF_PROCESSORS`, `PROCESSOR_ARCHITECTURE`, `CUDA_VISIBLE_DEVICES`, `LD_LIBRARY_PATH`, `GOOGLE_APPLICATION_CREDENTIALS`, `CLOUDSDK_*`, `GCLOUD_*`, `SSH_AUTH_SOCK`, `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`, `WSLENV`), exclusion de `FIBCALC_*`, `FIBTITAN_*`, `FIBCOLAB_*`, `NO_COLOR`, `CLICOLOR_FORCE`, **sauf** les deux surcharges d'emplacement de binaire que lit `Colab/internal/colabcli` et qui doivent être conservées (`FIBCOLAB_COLAB_BIN`, `wsl_client.go:88` ; `FIBCOLAB_SSH_BIN`, `ssh_client.go:305`), et injection systématique de `GOTOOLCHAIN=local`. Les entrées Windows dont le nom commence par `=` (répertoire courant par lecteur) sont écartées. Ajouts recommandés à l'allowlist, dont la nécessité n'est pas vérifiée : `SYSTEMDRIVE`, `PROGRAMDATA`, `PROGRAMFILES`, `PROGRAMFILES(X86)`, `CUDA_PATH` ; un `doctor` par moteur sous environnement assaini tranche.
- **`EX-B7.2` (Filtrage `discovery.go`)** : appliquer le même filtrage `FIBCALC_*`/`FIBTITAN_*`/`FIBCOLAB_*` (mêmes exceptions) dans [Cockpit/internal/discovery/discovery.go](Cockpit/internal/discovery/discovery.go) (`:447,:457`), en **denylist seule**, sans l'allowlist d'`EX-B7.1` : `defaultCommandRunner` (`:455-457`) lance les builds `go build` Windows et WSL, qui ont besoin de l'environnement de toolchain complet (`GOPATH`, `GOCACHE`, `GOFLAGS`, `CC`, `CGO_*`, `CUDA_PATH`, `INCLUDE`/`LIB` MSVC).
- **`EX-B8.1` (Nested Job Object racine Windows)** : exposer une fonction idempotente (`sync.Once`) `InitProcessSupervision() error` dans [proc_windows.go](Cockpit/internal/adapters/proc_windows.go) (no-op dans [proc_unix.go](Cockpit/internal/adapters/proc_unix.go)), appelée une fois au démarrage de [Cockpit/cmd/cockpit/main.go](Cockpit/cmd/cockpit/main.go), attachant le processus courant (`syscall.GetCurrentProcess()`) à un Job Object `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`. **Invariant critique** : ne jamais exposer ni appeler `CloseHandle` sur ce Job Object racine tant que le processus hôte (`cockpit.exe` ou `go test`) est vivant — sous Win32, fermer le dernier handle d'un job `KILL_ON_JOB_CLOSE` tue immédiatement le processus appelant lui-même ; c'est le noyau Windows qui ferme le handle à la terminaison du processus. Un échec d'attachement initial (p. ex. environnement refusant l'imbrication) est journalisé et non fatal : Cockpit démarre sans filet racine.
- **`EX-B8.2` (Job Object pré-alloué et couverture WSL/Colab)** : pré-créer `newPreallocatedJobObject() (*localJob, error)` **avant** `cmd.Start()`, appeler `job.attach(pid int) error` immédiatement après `cmd.Start()` en ouvrant le processus avec `PROCESS_SET_QUOTA | PROCESS_TERMINATE | PROCESS_QUERY_LIMITED_INFORMATION` (`0x1101`, requis car `0x0101` seul fait échouer `GetExitCodeProcess` avec `ERROR_ACCESS_DENIED`), vérifier `syscall.GetExitCodeProcess` (`== STILL_ACTIVE`, **0 nouveau `unsafe`**), journaliser tout échec d'attachement sur le canal interne sans le taire, et étendre l'attachement aux modes `ProcessModeWSLSupervised` et `ProcessModeColabCooperative` (sans `TerminateJobObject` avant expiration de `GracePeriod`). **Portée** : le job racine ferme la fenêtre de race pour le cas *crash Cockpit*, car tout descendant hérite du job racine. Pour l'annulation d'un job, un petit-enfant créé entre `cmd.Start()` et `attach` reste hors du job enfant et ne meurt qu'à la fermeture de Cockpit ; cette fenêtre résiduelle est documentée, et le test Windows crée le petit-enfant après `attach` pour rester déterministe.
- **`EX-B8.3` (Résolution course `Shutdown()` ↔ `colabTouched`)** : dans [Cockpit/internal/scheduler/scheduler.go](Cockpit/internal/scheduler/scheduler.go), (a) sous `s.mu` lors de `Shutdown()` (`:313`), calculer `hadColab := s.colabTouched || s.hasActiveColabTargetLocked()` (vrai si un job `Running` possède au moins une cible `domain.IsColabTarget`) ; (b) après le `select` (`<-done` / `<-ctx.Done()`), relire sous `s.mu` `hadColab = hadColab || s.colabTouched` avant de décider d'invoquer `ColabStop(orphans)` (`:338`). Test de régression déterministe obligatoire couvrant l'entrelacement `acquireTargetLocks` → `Shutdown` → `colabTouched = true` → `ctx.Done()`.

#### Phase 1c — Alignement du coude mémoire NTT (`budget.go` ↔ `ntt_3p64.go`)

- **`EX-C1.1` (Modèle séquentiel 2-régimes dans `budget.go`)** : dans [CPU/internal/fibonacci/memory/budget.go](CPU/internal/fibonacci/memory/budget.go), remplacer `nttBudgetKneeBytes = 868 << 20` par `const NTTBudgetKneeBytes uint64 = 1536 << 20` (`= 192 << 20 * 8` octets, `~F(18,56B)`), `nttStateMultiplier = 1`, `nttFFTMultiplier = 3` :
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
  Valeurs exactes exigées : `F(1B) = 2,715 GiB`, `F(10B) = 15,807 GiB` (bit-identique `ADR-0017 D4`), `F(15B) = 23,081 GiB`, `F(18,55B) = 28,246 GiB` (couvre Fermat `~19,5 GiB`), `F(18,56B) = 28,260 GiB` (continu et monotone), `F(50B) = 28,260 GiB` (`∈ [20, 32] GiB`), `F(100B) = 37,510 GiB` (`∈ [36, 48] GiB` et `<= 40 GiB`), `F(200B) = 68,91 GiB` (`4,26×`).
  **Limite assumée, à ratifier** : au-delà du coude, l'estimation borne le mode Compact (`28,32–31,37 GiB` mesurés à `F(100B)`, ADR-0017) mais reste sous le Direct mesuré (`40,39 GiB` VmHWM) ; elle baisse même à `100B` (`38,22 → 37,51 GiB`). C'est contraire à la doctrine de `EstimateMemoryUsage` (« borne de sûreté, jamais sous-estimée », GoDoc de `budget.go`). Il faut soit ratifier explicitement ce choix (GoDoc + addendum ADR), soit corriger le modèle. Pour trancher : décider si l'estimateur borne Compact ou Direct, sachant que la fenêtre `[39G, 47G]` de `TestCompactModeReachableAt100B` dépend de ce choix.
- **`EX-C1.2` (Accesseur & doc `ntt_3p64.go`)** : dans [CPU/internal/bigfft/ntt_3p64.go](CPU/internal/bigfft/ntt_3p64.go), exposer `func DefaultNTTThresholdWords() int { return defaultNTTThresholdWords }` et corriger le commentaire ligne `19` (`~F(17.7B)` → `~F(18.56B)`).
- **`EX-C1.3` (Garde inter-paquets, miroirs `Colab`/`Cockpit` & docs vivantes)** : ajouter `TestNTTBudgetKneeAlignedWithBigfft` dans [CPU/internal/fibonacci/ntt_integration_test.go](CPU/internal/fibonacci/ntt_integration_test.go) vérifiant `memory.NTTBudgetKneeBytes == uint64(bigfft.DefaultNTTThresholdWords())*8` (`0` nouvelle arête DAG) ; répercuter exactement la même formule 2-régimes (`1536 << 20`) dans le miroir `EstimateCPUMemoryBytes` de [Colab/internal/remoteprobe/probe.go](Colab/internal/remoteprobe/probe.go) (`:63,:321-336`) et dans `EstimateCPURAMBytes` de [Cockpit/internal/domain/index.go](Cockpit/internal/domain/index.go) (`:203`) ; étendre `budget_test.go`, `probe_test.go` et `domain_test.go` sur `15B`, `18_550_000_000`, `18_560_000_000`, `20B`, `100B`, `200B` ; mettre à jour la prose active (`CPU/README.md:125`, `CPU/docs/ARCH.md:410`, `CPU/docs/PERFORMANCE.md:404-406`, `SAD.md:961,1862`) ainsi qu'une note courte dans [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) (`D4`).

---

### 5.2 Phase 2 — Contrats structurés, Unification des invariants et Parité protocolaire

#### Taxonomie canonique `error_code` (16 codes Cockpit dont 13 codes moteurs partagés sur 5 voies)

| Code canonique | Portée | `CPU` (`fibcalc`) | `GPU` (`fibtitan`, ARC-07) | `Colab` (`fibcolab`, ARC-07) | `Cockpit` API / POSIX |
| --- | --- | --- | --- | --- | --- |
| `OK` | Moteurs + Cockpit | `0` | `0` | `0` | `0` (et `ctxErr == nil`) |
| `ERR_USAGE` | Moteurs + Cockpit | `4` (usage/config) | `2` (`ErrUsage`) | `2` (`ParseArgs`) | HTTP 400 / exit `2` (`gpu`/`colab`) |
| `ERR_VERIFY_FAILED` | Moteurs + Cockpit | `3` | `3` (`errVerifyIntegrity`, `fibc`/`oracle`) | `3` | exit `3` / `!raw.Verified` / preuve absente |
| `ERR_BINARY_MISSING` | Moteurs + Cockpit | `1` / exec absent | `4` (`ErrWorkerBinaryMissing/Disallowed`) | `4` (`ErrColabNotFound`) | `exec.ErrNotFound` |
| `ERR_PREFLIGHT_RAM` | Moteurs + Cockpit | `4` (`MemoryError`, `MemoryLimitParseError`) | `4` (`ErrInsufficientRAMBudget`, `ErrInprocRAMExceeded`) | `4` | `137` + indice OOM (prioritaire sur `ctxErr`) |
| `ERR_PREFLIGHT_DISK` | Moteurs + Cockpit | `4` (`DiskSpaceError`) | `4` (`ErrSpillFilesystemRejected`, `ErrInsufficientDiskBudget`) | `4` | Repli regex disque |
| `ERR_AUTH_COLAB` | Moteurs + Cockpit | — | — | `4` (`ErrAuthRequired`) | Repli regex auth |
| `ERR_QUOTA_COLAB` | Moteurs + Cockpit | — | — | `4` (`ErrQuotaUnavailable`, `ErrRateLimited`) | Repli regex quota |
| `ERR_UNMEASURED_RANGE` | Moteurs + Cockpit | — | — | `4` (`ErrUnmeasuredBurnRate`) | Repli regex unmeasured |
| `ERR_TOOLCHAIN_MISSING` | Moteurs + Cockpit | — | `4` (toolchain CUDA/g++) | `4` (toolchain distante) | Repli regex toolchain |
| `ERR_RUNTIME_IO` | Moteurs + Cockpit | `1` | `4` (défaut runtime) | `4` (défaut runtime) | `137` sans OOM/ctx, fallback |
| `ERR_TIMEOUT` | Moteurs + Cockpit | `2` | `5` (`DeadlineExceeded`) | `5` (`DeadlineExceeded`) | `ctxErr = DeadlineExceeded` (hors exit `3`, exit `2` `gpu`/`colab`, `137` OOM) ou `cpu` exit `2` / `gpu`,`colab` exit `5` |
| `ERR_CANCELED` | Moteurs + Cockpit | `130` | `5` (`Canceled`) | `5` (`Canceled`) | `ctxErr = Canceled` (hors exit `3`, exit `2` `gpu`/`colab`, `137` OOM) ou `130`/`143` sans `ctxErr` |
| `ERR_FORBIDDEN` | Cockpit seul | — | — | — | HTTP 403 |
| `ERR_NOT_FOUND` | Cockpit seul | — | — | — | HTTP 404 |
| `ERR_QUEUE_FULL` | Cockpit seul | — | — | — | HTTP 429 / file pleine |

#### Phase 2a — Contrat d'erreur structuré inter-modules (`CPU`, `GPU`, `Colab`, `Cockpit`)

- **`EX-B9.1` (`CPU/` `-machine` stderr structuré, 13 constantes `ErrCode*` & interface `ErrorCoder` zéro-arête)** : déclarer dans [CPU/internal/apperrors/errors.go](CPU/internal/apperrors/errors.go) les **13 constantes canoniques moteurs** (`ErrCodeOK`, `ErrCodeUsage`, `ErrCodeVerifyFailed`, `ErrCodeBinaryMissing`, `ErrCodePreflightRAM`, `ErrCodePreflightDisk`, `ErrCodeAuthColab`, `ErrCodeQuotaColab`, `ErrCodeUnmeasuredRange`, `ErrCodeToolchainMissing`, `ErrCodeRuntimeIO`, `ErrCodeTimeout`, `ErrCodeCanceled`), l'interface zéro-arête `type ErrorCoder interface { ErrorCode() string }` (car `"internal/apperrors": nil` dans [CPU/internal/arch_test.go](CPU/internal/arch_test.go) `:42` ne peut pas importer `internal/config`), et `func ErrorCodeFor(err error) string` (qui interroge `errors.As(err, &coder)` avant les sentinelles `apperrors`/`context`). Implémenter `ErrorCode() string` dans `CPU/internal/config/validator.go` (`:57` `MemoryLimitParseError` → `ErrCodePreflightRAM`, `:76` `IndexTooLargeError` → `ErrCodeUsage`, `:91` `DiskSpaceError` → `ErrCodePreflightDisk`). Ne jamais modifier `stdout` (`-format bin`, `-format sci`, `-verify`). Lorsque `-machine` est actif, émettre dans `CPU/internal/app` (`app.go`/`calculate.go`/`crypto.go`) et sur échec précoce dans `CPU/cmd/fibcalc/main.go` (où `application == nil` : détecter `-machine`/`--machine` avant `--` ou `FIBCALC_MACHINE_OUTPUT` via un helper `config.HasMachineOutput(args)` et classifier via `apperrors.ErrorCodeFor(err)`) la ligne sur `ErrWriter` :
  ```text
  [error] code=<CODE> exit=<N> msg=<single-line>
  ```
- **`EX-B9.2` (`GPU/` 13 constantes `ErrCode*`, JSON + stderr)** : déclarer les **13 constantes canoniques moteurs `ErrCode*`** et `ClassifyErrorCode(err error) string` dans [GPU/internal/cli/run.go](GPU/internal/cli/run.go), ajouter le champ `ErrorCode string` (tag `` `json:"error_code,omitempty"` ``) aux 6 rapports JSON (`DoctorJSONReport`, `sysinfo.ExecutionPlan`, `CalcJSONReport`, `ListJSONReport`, `VerifyJSONReport`, et `CampaignReport` dans `GPU/internal/cli/campaign.go:80`), et émettre un `ErrorJSONReport` sur `stdout` en mode `--json` sur tout échec précoce (y compris `plan --json` qui émet le `ExecutionPlan` avec `ok: false, error_code: ...`) + ligne `stderr` `[error] code=<CODE> exit=<N>`.
  ```go
  type ErrorJSONReport struct {
      OK        bool   `json:"ok"`
      ErrorCode string `json:"error_code"`
      ExitCode  int    `json:"exit_code"`
      Error     string `json:"error"`
  }
  ```
- **`EX-B9.3` (`Colab/` 13 constantes `ErrCode*`, JSON + stderr)** : déclarer les **13 constantes canoniques moteurs `ErrCode*`** et `ClassifyErrorCode(err error) string` dans [Colab/internal/orchestrator/exitnorm.go](Colab/internal/orchestrator/exitnorm.go), ajouter le champ `ErrorCode string` (tag `` `json:"error_code,omitempty"` ``) aux 6 structs `report.*Report` ([Colab/internal/report/report.go](Colab/internal/report/report.go)) en peuplant `rep.ErrorCode = orchestrator.ClassifyErrorCode(err)` avant chaque `emit*` dès que `err != nil` (car les `dispatch*` retournent `rep != nil` même sur erreur), plus `report.ErrorReport` émis sur `stdout` en mode `--json` sur tout échec sans rapport (`ParseArgs` en scannant `--json` dans `args`, `newOrchFn`, ou `rep == nil`), + ligne `stderr` `[error] code=<CODE> exit=<N>`.
- **`EX-B9.4` (Consommation niveau 1 dans `Cockpit`)** : ajouter dans [Cockpit/internal/adapters/exitnorm.go](Cockpit/internal/adapters/exitnorm.go) :
  ```go
  func ExtractStructuredErrorCode(stdout []byte, stderr string) string
  ```
  Priorité : (1) `error_code` du JSON `stdout` si dans l'allowlist canonique, (2) dernière ligne `[error] code=<CODE>` sur `stderr` si dans l'allowlist, (3) repli vers `NormalizeExitCode` durci (`EX-B3.1`..`EX-B3.3`). **0 nouvelle arête DAG** dans les 4 modules.
- **`EX-B10.1` (Distinction `ERR_CANCELED` vs `ERR_TIMEOUT` sous `ExitTimeout = 5`)** : préserver `ExitTimeout = 5` dans `GPU/` et `Colab/` (`130`/`2` dans `CPU/`) ; `ClassifyErrorCode(context.Canceled) == "ERR_CANCELED"` et `ClassifyErrorCode(context.DeadlineExceeded) == "ERR_TIMEOUT"` dans les 3 moteurs.

#### Phase 2b — Unification des 4 `invariants_test.go`

- **`EX-B11.1` (Outil racine `scripts/verify_invariants.go`)** : créer `scripts/verify_invariants.go` (Go stdlib uniquement, 0 `go.mod` racine, 0 écriture disque en `--self-test`), supportant :
  ```text
  go run scripts/verify_invariants.go --module <cpu|gpu|colab|cockpit|all>
  go run scripts/verify_invariants.go --self-test [--module <cpu|gpu|colab|cockpit|all>]
  ```
  Profils déclaratifs (`moduleProfile`) couvrant :
  - **Communs (4 modules)** : `EncodingAndLF`, `PowerShell51Rules` (exigeant `InvariantCulture` sur les 4 modules, y compris le vérifieur `CPU` ; `CPU/scripts/check.ps1` l'utilise déjà), `NoNeighborInternalImports` (`CPU`/`GPU`) / `NoNeighborModuleImports` (`Colab`/`Cockpit`), `MarkdownLinksValid` (`errors.Join` + ancres `#L`). En mode `--module all`, scanner également `formal/**` (`EncodingAndLF` + `PowerShell51Rules` sur `formal/scripts/*.ps1`) et `<repoRoot>/.agents/skills` (`SkillsHygiene` + `MarkdownLinksValid`) dès que ces répertoires existent.
  - **Paramétrés** : `ZeroThirdPartyDeps` (`GPU`, `Colab`, `Cockpit`), `NoUnsafeImports` (`CPU`/`Colab` strict 0 ; `GPU` allowlist `probe_windows.go` + 3 Win32 procs ; `Cockpit` allowlist `proc_windows.go` + `procSetInformationJobObject`), `NoUnjustifiedNolint` (`CPU` justified-only ; `GPU` strict 0 nolint/nosec + C++ `#pragma`) / `NoNolintOrTodoComments` (`Colab`/`Cockpit` strict 0 nolint/nosec/TODO/FIXME), `NoShellInjection` (`GPU` allowlist 3 binaires ; `Colab`/`Cockpit` strict), `CoverageGateAndHygieneRules`.
  - **Spécifiques** : `CPU` (`NoBase10Residuals`, `ZeroCUAndNoColab`, `DockerfileMakefileLdflagsParity`) ; `GPU` (`NoGoRunInContracts`, `ZeroCULocalPaths`, `GoldenVectorsAligned` 12 vecteurs, `NoBase10Residuals`, `SkillsHygiene`) ; `Colab` (`ZeroCUAutomatedGates` + opt-in smokes CU/SSH) ; `Cockpit` (`NoInlineStyleJSX`, `ZeroCUAutomatedGates`).
- **`EX-B11.2` (4 wrappers minces & préservation `-run`)** : réduire [CPU/internal/invariants_test.go](CPU/internal/invariants_test.go), [GPU/internal/invariants_test.go](GPU/internal/invariants_test.go), [Colab/internal/invariants_test.go](Colab/internal/invariants_test.go) et [Cockpit/internal/invariants_test.go](Cockpit/internal/invariants_test.go) à ~50–80 L chacun (réduction nette `>= 2 500` LOC), invoquant `go run ../../scripts/verify_invariants.go --module <mod>` (depuis `cwd = <mod>/internal`) dans `TestRepoInvariants` et `--self-test --module <mod>` dans `TestInvariantCheckersRejectViolations`, tout en préservant `TestZeroCULocalPaths` et `TestMarkdownLinksValid` dans `GPU` ainsi que 100 % des filtres `-run` existants et 100 % des témoins négatifs historiques.
- **`EX-B11.3` (Intégration porte racine)** : exécuter `verify_invariants.go --module all` et `--self-test` à l'étape 3 (`-RootOnly`/`--root-only`) de [scripts/check.ps1](scripts/check.ps1) et [scripts/check.sh](scripts/check.sh). Conserver [scripts/verify_docs.go](scripts/verify_docs.go) à son chemin exact.

#### Phase 2c — Réconciliation `CPU`↔`GPU` et Règle 7 AST/SHA dans `scripts/verify_docs.go`

- **`EX-B12.1` (Réconciliation des 5 dérives `oracle`/`fibc`)** :
  1. Aligner [GPU/internal/oracle/ed25519.go](GPU/internal/oracle/ed25519.go) (`:227`) sur le fallback graine hex 64 octets sans `\n` de [CPU/internal/oracle/ed25519.go](CPU/internal/oracle/ed25519.go) (`:211-219`).
  2. Aligner les noms de champs `DIFF` et le comptage `SharedChallengePrimes` entre [CPU/internal/oracle/compare.go](CPU/internal/oracle/compare.go) et [GPU/internal/oracle/compare.go](GPU/internal/oracle/compare.go).
  3. Unifier l'ordre des champs de la struct `TitanCertificate` entre [CPU/internal/oracle/oracle.go](CPU/internal/oracle/oracle.go) (`:135-173`) et [GPU/internal/oracle/oracle.go](GPU/internal/oracle/oracle.go) (`:145-183`), unifier `IsPrime64` (`d := (n - 1) >> (uint(s) & 0x3f)`) et `ComputeCertSHA256` (+ helper `writeV12CertTranscript` et garde `ProtocolVersion < 0`) entre `{CPU,GPU}/internal/oracle`, factoriser `verifyMerkleInclusionUnchecked` dans [CPU/internal/fibc/merkle.go](CPU/internal/fibc/merkle.go) à l'identique de [GPU/internal/fibc/merkle.go](GPU/internal/fibc/merkle.go) (`:268-275`, débloquant aussi `EX-F8.1`/`M-PROP-2` sur `chunkSize < 1 MiB`), et unifier les masques `386`-safe (`& 0x3f`, `& 0x7f`, `boundedBitlenInt64`) du cœur `bf768` entre [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) et [GPU/internal/fibc/sci61.go](GPU/internal/fibc/sci61.go).
- **`EX-B12.2` (Règle 7 `checkRule7ProtocolParity` dans `scripts/verify_docs.go`)** : ajouter la 7e règle dans [scripts/verify_docs.go](scripts/verify_docs.go) (portant `verify_docs` et `--self-test` de `6/6` à `7/7`, le cas 7 regroupant les 4 sous-témoins ci-dessous, comme les cas existants regroupent plusieurs témoins ; mettre à jour dans le même commit les 33 mentions « 6/6 » de `README.md`, `SAD.md` et des libellés de `scripts/check.{ps1,sh}`) avec 4 sous-vérifications mécaniques :
  1. **Bijection AST des constantes protocolaires `CPU` ↔ `GPU`** :
     - `fibc` : `Magic`, `Version`, `HeaderSize`, `MaxBitlen`, `BoundaryLimbWindow`, `BoundaryDomain`, `StreamChunkLimbs`, `LucasMagic`, `LucasVersion`, `LucasBoundaryDomain`, `Min/Default/MaxMerkleChunkBytes`, `MerkleLeafDomain`, `MerkleNodeDomain`, `Min/Max/DefaultSciPrecision`, `maxExactMidpointShift10`.
     - `oracle` : `CertVersionV1/V11/V12`, `CertDomainV1/V11/V12`, `SigDomainV1`, `MaxCertJSONBytes`, `MaxCertPairJSONBytes`, `ProtocolVersion`, `MaxSupportedIndex`, `MaxBitlen`, `Min/Max/DefaultChallengePrimes`, `MinChallengePrime`, `MaxChallengePrimeExclusive`, `StepWitnessPrimeM1/M2`, `log2PhiHi/Lo`, `fracHalfLog2FiveHi/Lo`, `ln2Hex`, `log2PhiHex`, `halfLog2FiveHex`, tableaux exacts `ForbiddenPrimes[42]` et `sinclair7Bases[7]`.
  2. **Bijection AST des tags JSON `TitanCertificate` sur 4 voies** : `CPU/internal/oracle`, `GPU/internal/oracle`, `Colab/internal/report.NativeTitanCertificate`, `Cockpit/internal/domain.NativeTitanCertificate`.
  3. **Bijection AST de la taxonomie canonique `error_code` sur 5 voies** : [CPU/internal/apperrors/errors.go](CPU/internal/apperrors/errors.go), [GPU/internal/cli/run.go](GPU/internal/cli/run.go), [Colab/internal/orchestrator/exitnorm.go](Colab/internal/orchestrator/exitnorm.go), [Cockpit/internal/domain/errors.go](Cockpit/internal/domain/errors.go), [Cockpit/web/src/types/api.ts](Cockpit/web/src/types/api.ts), ainsi que parité de la constante de coude mémoire CPU `1536 << 20` sur 3 voies (`CPU/internal/fibonacci/memory/budget.go`, `Colab/internal/remoteprobe/probe.go`, `Cockpit/internal/domain/index.go`).
  4. **Parité SHA-256 AST normalisé (`go/printer` sans commentaires)** sur les fonctions cryptographiques/arithmétiques pures identiques : `ExactBitlen`, `ExactBitlenLucas`, `IsPrime64`, `ComputeCertSHA256`, `writeV12CertTranscript`, `VerifyMerkleInclusion`, `verifyMerkleInclusionUnchecked`, `buildEd25519SigningMessage` et les 26 fonctions communes du cœur `bf768` de `sci61.go` (toutes les fonctions de `sci61.go` à l'exclusion de `FormatScientificFromLimbs`, propre à `GPU`, et des fonctions de `scientific_words.go`, propres à `CPU`).
  - **Témoins négatifs `--self-test` en mémoire** : prouver le rejet de (a) altération d'un élément de `ForbiddenPrimes`, (b) divergence d'un tag JSON `TitanCertificate`, (c) divergence d'une constante `ERR_*`, (d) modification d'une ligne de `ComputeCertSHA256` côté `GPU` seul.

---

### 5.3 Phase 3 — Dé-sédimentation et cohérence du noyau `CPU/`

#### Phase 3a — Retrait de la boucle Fast Doubling legacy à 3 produits

- **`EX-C2.1` (Interface `DoublingStepExecutor` unifiée sur Takahashi)** : dans [CPU/internal/fibonacci/strategy.go](CPU/internal/fibonacci/strategy.go) :
  ```go
  type DoublingStepExecutor interface {
      Multiplier
      ExecuteStep(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error
      ExecuteFinalStep(ctx context.Context, s *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool) error
      ExecuteSequenceFinalStep(ctx context.Context, s *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool, seq string) (SequenceResult, error)
  }
  ```
- **`EX-C2.2` (Purge ciblée ~470 LOC & préservation stricte des symboles partagés)** :
  - **Supprimer** : `executeDoublingStepFFT`, `executeFinalDoublingStepFFT`, `executeFinalDoublingEvenFFT`, `executeFinalDoublingOddFFT`, `executeFFTTransforms` ([fft.go](CPU/internal/fibonacci/fft.go)) ; `executeDoublingStepMultiplications`, `executeFinalDoublingStepMultiplications`, bloc repli 3-produits ([doubling_framework.go](CPU/internal/fibonacci/doubling_framework.go)) ; `takahashiStepExecutor` et les 4 anciennes méthodes 3-produits d'`AdaptiveStrategy`/`FFTOnlyStrategy` ([strategy.go](CPU/internal/fibonacci/strategy.go)) ; `takahashiSequenceExecutor`, `executeDoublingLoopGenericSequence` et branchement dynamique ([lucas.go](CPU/internal/fibonacci/lucas.go)) ; tests purement legacy (`legacyOnlyStrategy`, `stubNonTakahashiStrategy`, `TestExecuteDoublingStepFFT`, `TestExecuteFinalStep_EvenAndOdd`).
  - **Conserver impérativement** : `transformPairWithBump`, `executeFFTProductInto`, `executeTwoFFTSquaresInPlace`, `executeTwoFFTSquares`, `executeSingleFFTSquare`, `fftInvTransformPolValues`, `fftInvTransformPolValuesPtr`, `executeParallel3`, `Multiplier`, `stubCoreOnlyCalc`, `stubCalcOnly`.
- **`EX-C2.3` (Migration des 4 tests de sûreté & rafraîchissement doc)** : migrer (ne jamais supprimer) vers `executeTakahashiStepFFT` : (1) `TestExecuteDoublingStepFFT_ZeroProductRetainsArena` (`ANOM-03`/`PERF-07`), (2) `TestExecuteDoublingStepFFT_NoDataRace`, (3) `TestExecuteDoublingStepFFT_ConcurrentCalls`, (4) `TestFFTRaceArenaAliasing_ParallelStep` (`A-17`). Mettre à jour les 6 commentaires référençant 3 produits (`bigfft/bump_test.go`, `bigfft/fft_core.go`, `fibonacci/{fastdoubling,options,fft_crossval_test,state_cache_test}.go`) et ajouter un addendum à [CPU/docs/adr/0015-perf-audit-2026-12-decisions.md](CPU/docs/adr/0015-perf-audit-2026-12-decisions.md) (`D2`).

#### Phase 3b — Unification de la notation scientifique dans `CPU/internal/fibc/scientific_words.go`

- **`EX-C3.1` (Transition DAG `CPU` `24/49` → `24/50`)** : ajouter l'unique arête `internal/tui → internal/fibc` dans [CPU/internal/arch_test.go](CPU/internal/arch_test.go) (`:81-84`) et synchroniser dans le même commit les compteurs `24/50` dans [README.md](README.md), [SAD.md](Architecture/Solution%20Architecture%20Document%20-%20SAD.md), [CPU/docs/ARCH.md](CPU/docs/ARCH.md), [CPU/docs/architecture/dependency-graph.md](CPU/docs/architecture/dependency-graph.md) et note `ADR-0017`, ainsi que dans `CPU/README.md`, `CPU/docs/BUILD.md`, `CPU/docs/TESTING.md`, `CPU/docs/architecture/README.md` et `CPU/docs/architecture/validation/validation-report.md` (balayage `git grep -nE '49 (edges|arêtes|direct internal imports|exact edges)|24/49'`, hors ADR, `CPU/CHANGELOG.md` et entrées historiques de `SAD.md`). Corriger aussi les affirmations « `internal/fibc` importé seulement par `internal/cli` » (`CPU/docs/ARCH.md:1114`, `validation-report.md:57`).
- **`EX-C3.2` (Suppression 813 LOC & rebranchement appelants)** : supprimer `CPU/internal/bigfft/scientific.go`, `CPU/internal/bigfft/scientific_test.go` (migré), `CPU/internal/fibonacci/scientific.go` et `CPU/internal/orchestration/scientific.go` ; rebrancher `cli/display.go`, `cli/list.go`, `cli/cert.go`, `tui/logs.go`, `fibonacci/list_test.go` et `orchestration/list_test.go` sur `internal/fibc`.
- **`EX-C4.1` (API `CPU/internal/fibc/scientific_words.go` en 2 étages)** :
  ```go
  func FormatScientific(x *big.Int, precision int) (numDigits int64, sci string)
  func FormatScientificWords(words []big.Word, precision int) (numDigits int64, sci string)
  func AppendScientificWords(dst []byte, words []big.Word, precision int) (out []byte, numDigits int64)
  ```
  - **Étage 1 (voie rapide `O(1)`, `0 allocs/op`)** : extraction sur pile `[BoundaryLimbWindow]uint64`, appel du cœur `bf768` retournant `(mant u128, sciExp, numDigits uint64, err error)` où `numDigits = exp10_avant_retenue + 1` (ex. `99_999_999` à `P=7` → `numDigits = 8`, `"1.000000e+08"` ; si `formatDecadeStraddle` avec `!exactIn`, échouer vers l'étage 2), formatage dans tampon pile `[40]byte` sans `sync.Pool`.
  - **Étage 2 (repli binaire exact ~60 LOC, zéro `big.Float`)** : comparaison entière `5^s << s` + `QuoRem` lorsque l'étage 1 retourne `ErrInvalidTopLimbs` ou `bitlen > MaxBitlen`. Clamping `precision < 1 → 7`, `> 34 → 34`, `nil`/négatif → `(0, "")`, `0` → `(1, "0")`.
- **`EX-C4.2` (Invariance AST de `sci61.go`)** : ne modifier aucune fonction `bf768` de [CPU/internal/fibc/sci61.go](CPU/internal/fibc/sci61.go) couverte par la Règle 7 de [scripts/verify_docs.go](scripts/verify_docs.go) ; `FormatScientific61` reste strictement fail-closed et wire-identical à [GPU/internal/fibc/sci61.go](GPU/internal/fibc/sci61.go).

#### Phase 3c — Calibration, seuils `FFTThreshold` et propagation `ctx` / NTT `Compact`

- **`EX-C5.1` (`finalizeStrategyResult`)** : dans [CPU/internal/calibration/calibration.go](CPU/internal/calibration/calibration.go), sauvegarder `profile.SaveProfile(profilePath)` (mesuré brut), puis appliquer `updated := applyProfileThresholds(cfg, profile)` afin que `ThresholdExplicit`/`FFTThresholdExplicit`/`StrassenThresholdExplicit` priment toujours au Run 1 comme au Run 2.
- **`EX-C6.1` (3 rondes ABBA médiane dans `calibrationRunner`)** : dans [CPU/internal/calibration/runner.go](CPU/internal/calibration/runner.go), `findBest` exécute jusqu'à `r.trials` (défaut `calibrationPassTrials = 3`) rondes entrelacées avant/arrière avec `medianDuration`, s'arrête proprement si `r.ctx` approche de sa deadline (`>= 1` ronde requise), et retourne `(best int, bestDur time.Duration, roundsCompleted int)`.
- **`EX-C6.2` (`Confidence` honnête dans `CompleteStrategy`)** : dans [CPU/internal/calibration/strategy_complete.go](CPU/internal/calibration/strategy_complete.go), calculer `conf = (measuredDims / 3.0) * (minRounds / trials)` arrondi au centième (`3/3` sur 3 rondes = `1.0`, `2/3` = `0.67`, `1/3` = `0.33`).
- **`EX-C6.3` (`CurrentProfileVersion = 6`)** : incrémenter `CurrentProfileVersion` de `5` à `6` dans [CPU/internal/calibration/profile.go](CPU/internal/calibration/profile.go) (`:66`) pour invalider les profils v5 biaisés, et synchroniser les références actives au format de profil (`v5` → `v6`, hors ADR historiques et `CHANGELOG.md`) dans `CPU/README.md`, `CPU/docs/{ARCH,CALIBRATION,PERFORMANCE}.md`, `CPU/docs/algorithms/FFT.md` et `SAD.md`.
- **`EX-C7.1` (`FastStrategy` Strassen & confiance persistée)** : dans [CPU/internal/calibration/strategy_fast.go](CPU/internal/calibration/strategy_fast.go), utiliser `config.EstimateOptimalStrassenThreshold()` si `BaseConfig.StrassenThreshold <= 0`, plafonner `profile.Confidence` à `partialCalibrationConfidence` (`0.33`) tout en retournant `Confidence(results.Confidence)` pour l'escalade (`EscalationConfidenceThreshold = 0.5`).
- **`EX-C7.2` (`defaultStrassenThresholdBits = 1024`)** : initialiser `defaultStrassenThresholdBits.Store(DefaultStrassenThreshold)` (`1024`) dans [CPU/internal/fibonacci/matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) (`:28`).
- **`EX-C8.1` (`Options.FFTThreshold` source unique dans `fibonacci`)** : `smartMultiplyContext`/`smartSquareContext`, `FFTOnlyStrategy.Multiply`/`Square` et [matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go) décident uniquement sur `opts.FFTThreshold` (en bits) et appellent `bigfft.MulFFTToContext`/`SqrFFTToContext`.
- **`EX-C8.2` (Préservation plancher `1800` mots des API génériques `bigfft`)** : `bigfft.Mul`, `MulTo`, `Sqr`, `SqrTo` et `MulUncached` conservent intacte leur garde `defaultFFTThresholdWords = 1800`.
- **`EX-C9.1` (Signatures contextuelles `internal/bigfft`)** : exposer dans [fft.go](CPU/internal/bigfft/fft.go), [fft_core.go](CPU/internal/bigfft/fft_core.go) et [fft_cache.go](CPU/internal/bigfft/fft_cache.go) (`:684,:741`) :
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
  *(Les fonctions historiques délèguent vers `*Context(context.Background(), ..., false)`. Dans `fft_core.go`, `fftmulUncachedContext` ne doit pas appeler `xp.MulWithBump(&yp, ba)` — qui ignore `ctx` — mais enchaîner `TransformWithBumpContext` + `PolValues.MulWithBump` + `InvTransformWithBumpContext` afin d'honorer l'annulation en régime Fermat comme en NTT.)*
- **`EX-C9.2` (Propagation `ctx` + `shouldUseCompactNTT` + NTT dans `matrix_ops.go`)** : factoriser `func shouldUseCompactNTT(memLimitBytes uint64) bool { return memLimitBytes > 0 && memLimitBytes < compactNTTMemoryThreshold }` dans `internal/fibonacci` ; propager `ctx` et `compact` dans [fft.go](CPU/internal/fibonacci/fft.go), [lucas.go](CPU/internal/fibonacci/lucas.go), [matrix_ops.go](CPU/internal/fibonacci/matrix_ops.go), `matrix_framework.go`, `common.go` et [microbench.go](CPU/internal/calibration/microbench.go) ; activer le basculage NTT (`MulNTTFinalToContext`/`SqrNTTToContext`) dans `executeMatrixFFTProducts`, `squareTwoMatrixElementsFFT` et `squareThreeMatrixElementsFFT` lorsque `targetWords >= bigfft.NTTThresholdWords()`. Préserver `ValidateMemoryBudget` no-limit (`LimitBytes == 0`) en documentant qu'un hôte à `38–41 GiB` libres sans `--memory-limit` exécute Direct (`~40,4 GiB`) et requiert `--memory-limit 40G` pour activer Compact (`<= 31,4 GiB`).

---

### 5.4 Phase 4 — Vérification formelle, *property-based* et skills locaux

#### Phase 4.0 — Socle et outillage épinglé

- **`EX-F1.1` (Arborescence formelle)** : créer `formal/tools.env`, `formal/smt/` (`gen_smt.go`, `ast_lock.json`, `ntt_arith.smt2`, `garner_192.smt2`, `oracle_bitlen.smt2`, `memory_sat.smt2`), `formal/tla/` (`GCController.tla/.cfg`, `GCController_SharedBug.cfg`, `CockpitScheduler.tla/.cfg`, `ProcessSupervision.tla/.cfg`), `formal/scripts/` (`bootstrap.{ps1,sh}`, `verify-formal.{ps1,sh}`, `test-mutations.ps1`), et les 3 skills `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md`.
- **`EX-F1.2` (Zéro régression gouvernance)** : `formal/` et `.agents/skills/` n'ajoutent aucune arête DAG ni aucune dépendance tierce dans `GPU`/`Colab`/`Cockpit`, tous les scripts `.ps1` respectent PowerShell 5.1 ASCII strict + UTF-8 LF, et [.gitattributes](.gitattributes) déclare explicitement `*.smt2 text eol=lf`, `*.tla text eol=lf` et `*.cfg text eol=lf` (couverts par `scripts/verify_invariants.go --module all`).
- **`EX-F2.1` (Épinglage SHA-256 & bootstrap hors-git)** : `formal/tools.env` épingle les versions exactes et condensats SHA-256 de `Z3` (`z3.exe` Windows / `z3` Linux) et `tla2tools.jar` (exécuté par OpenJDK 21 déjà installé) ; `formal/scripts/bootstrap.{ps1,sh}` télécharge et vérifie les empreintes dans le cache hors-git (`%LOCALAPPDATA%\fib-formal-tools\` / `~/.cache/fib-formal-tools/`).
- **`EX-F2.2` (Gate `verify-formal` & budget temps)** : `formal/scripts/verify-formal.{ps1,sh}` et la cible `Makefile` `verify-formal` exécutent SMT (`< 10 s`) + `rapid`/`testing.F` (`< 20 s`) + TLC (`< 25 s`) en `< 60 s` total, `0 CU / 0 USD`, `0` écriture dans `CPU/`/`GPU/`/`Colab/`/`Cockpit/`, `0` appel réseau une fois le cache peuplé.
- **`EX-F3.1` (Triple verrouillage anti-dérive & 14/14 mutations)** : chaque `SKILL.md` épingle `sync_commit` + commande `git diff <sync_commit>..HEAD -- <fichiers>` ; `formal/smt/ast_lock.json` verrouille le corps AST des fonctions Go prouvées ; `formal/scripts/test-mutations.ps1` exécute les 14 mutations obligatoires hors-working-tree (`[System.IO.Path]::GetTempPath()`, via copies temporaires pour `.smt2`/`.tla` et `go test -overlay <temp_overlay.json>` pour les mutations Go afin d'éviter toute copie récursive de `Cockpit/web/node_modules`, `git status --porcelain` propre) et exige `14/14` échecs détectés avec contre-exemple.

#### Phase 4.1 — Preuve SMT (`Z3` `QF_BV` + `QF_FPBV`)

- **`EX-F4.1` (`formal/smt/ntt_arith.smt2`, `QF_BV`)** : preuve exhaustive sans borne sur `uint64` des constantes (`p2*nttP2NInv ≡ -1`, `p3*nttP3NInv ≡ -1 (mod 2^64)`, `r1Pi`, `r2Pi`, `p1InvP2`, `p1ModP3`, `p12InvP3`, `p12Hi:Lo`, `p1ModP3Mont`, `p12InvP3Mont`) et des fonctions `nttAddMod`, `nttSubMod`, `nttReduceWord`, `mulModP1Goldilocks`, `mulModP2Solinas`, `mulMontP2`, `mulMontP3`, `toMontP3`, `fromMontP3` (via témoins linéaires sans `bvurem` bivarié).
- **`EX-F4.2` (`formal/smt/garner_192.smt2`, `QF_BV`)** : preuve CRT exacte sur `garnerStage1X2Ref`, absence totale d'overflow 192 bits et exactitude `BV256` sur un pas de `garnerCarryPass1ChunkWithCarryRef` pour tous les résidus `(r1 < P1, r2 < P2, r3 < P3)` et tous les `2^128` carries `(cLo, cHi)`, inductivité de `(s1, s2)` et exactitude `BV192` de `propagateCarryRange` ([ntt_words_64.go](CPU/internal/bigfft/ntt_words_64.go) `:96-103`).
- **`EX-F4.3` (`formal/smt/oracle_bitlen.smt2`, `QF_BV`)** : absence d'overflow/underflow, égalité bit-à-bit `BV192`, encadrement `[1, 2^61]` et monotonie `0 <= f(n+1) - f(n) <= 1` pour `ExactBitlen(n)` (`n ∈ [4, MaxSupportedIndex]`) et `ExactBitlenLucas(n)` (`n ∈ [1, MaxSupportedIndex]`), plus encadrement `ExactBitlen(n) <= ExactBitlenLucas(n) <= ExactBitlen(n) + 2`.
- **`EX-F4.4` (`formal/smt/memory_sat.smt2`, `QF_BV` + `QF_FPBV`)** : exactitude saturante de `saturatingDouble`, `satAdd`, `satMul` en `QF_BV` ; preuve IEEE-754 `(_ FloatingPoint 11 53)` `RNE` sur `saturatingScaleSysBytes` (`0 <= res <= math.MaxInt64`, jamais `NaN`/`Inf` ni wrap négatif, monotonie, exactitude `3*x` pour `x < 2^51`, saturation au-dessus de `ceil(2^63/3) + 2^10`, bande ±1 ULP documentée).
- **`EX-F5.1` (`formal/smt/gen_smt.go` & `ast_lock.json`)** : outil Go stdlib parsant les 7 fichiers Go sources via `go/parser`+`go/ast`, injectant les constantes dans les `.smt2` générés et échouant dès qu'une fonction prouvée diverge de son empreinte SHA-256 AST dans `ast_lock.json`.
- **`EX-F6.1` (Chaîne de confiance `.s` & hypothèses H1/H2)** : documenter explicitement que `ntt_kernels_{amd64,arm64}.s` sont hors portée Z3 et couverts par `(Z3 sur *_ref.go) + (rapid différentiel ASM vs Baseline)`, ainsi que les 2 hypothèses hors-SMT `(H1)` écart diophantien `log2PhiHi:Lo` et `(H2)` borne de convolution Pass 2 (`ntt_3p64.go:138`).
- **`EX-F6.2` (5 mutations SMT)** : `M-SMT-1`..`M-SMT-5` (cf. tableau §5.4.5).

#### Phase 4.2 — Machines à états *property-based* (`rapid` dans `CPU/`, `testing.F` dans `Cockpit/`)

- **`EX-F7.1` (Migration `gopter` → `pgregory.net/rapid` dans `CPU/`)** : remplacer `github.com/leanovate/gopter v0.2.11` par `pgregory.net/rapid` dans [CPU/go.mod](CPU/go.mod) (`0` dépendance nette ajoutée), supprimer l'unique `//nolint:gocritic` de [CPU/internal/fibonacci/fibonacci_property_test.go](CPU/internal/fibonacci/fibonacci_property_test.go) (`:242`).
- **`EX-F7.2` (Zéro dépendance `Cockpit/`)** : implémenter les propriétés de `Cockpit/` exclusivement en `testing.F` Go stdlib (`0` dépendance tierce, `0` `go.sum`, DAG `10/22/2` intact).
- **`EX-F8.1` (`CPU/internal/fibc/merkle_rapid_test.go`)** : machine à états `rapid.Repeat` sur `MerkleBuilder` avec `chunkSize ∈ {1, 2, 4, 8, 16, 32, 64}` via constructeur interne test-only et vérification par `verifyMerkleInclusionUnchecked` (car `VerifyMerkleInclusion` impose `ChunkBytes >= 1 MiB`) : actions `Write(0..3*chunkSize)`, `Sum()` intercalé, `VerifyProof`, `VerifyTamperedProof` ; invariants : égalité à l'oracle récursif RFC 6962 et au `Write` one-shot, pureté stricte de `Sum()`, validité de toutes les preuves, rejet fail-closed des falsifications et immunité CVE-2012-2459.
- **`EX-F8.2` (`CPU/internal/fibonacci/memory/gc_control_rapid_test.go` & contrat mono-goroutine)** : machine à états `rapid.Repeat` séquentielle sur pool de `K ∈ [1, 6]` contrôleurs (`mode ∈ {auto, aggressive, disabled, invalid}`, `origLimit ∈ {MaxInt64, 64 MiB, 4 GiB}`), actions `Begin(i)` (y compris double), `End(i)` (y compris sans `Begin`/double), `WithGCSuccess(i)`, `WithGCPanic(i)` ; invariants : `gcActiveDepth`, `GOGC == -1`, restauration exacte à `depth == 0`, préservation `origLimit`, monotonie de `GOMEMLIMIT`, `runtime.GC()` ssi `aggressive` dans la fenêtre. Documenter en GoDoc le contrat d'instance mono-goroutine (`gc_control.go`).
- **`EX-F8.3` (Migration `fibonacci_property_test.go` & pont ASM `ntt_kernels_rapid_test.go`)** : migrer `Cassini`, `Recurrence`, `Doubling`, `GCD` vers `rapid.Check`, et ajouter `CPU/internal/bigfft/ntt_kernels_rapid_test.go` comparant `nttDispatchASM` vs `nttDispatchBaseline` sur `garnerStage1X2`, `garnerCarryPass1ChunkWithCarry` (carries saturés inclus), `nttPointwiseMul`/`Sqr`, `Radix4` et `SmallStages`.
- **`EX-F8.4` (4 mutations CPU)** : `M-PROP-1`..`M-PROP-4` (cf. tableau §5.4.5).
- **`EX-F9.1` (`Cockpit/internal/adapters/exitnorm_fuzz_test.go`)** : `FuzzNormalizeExitCode` vérifiant image fermée dans les 13 `ErrCode*` moteurs, zéro panic, `exitCode != 0 ==> result != OK`, `ctxErr != nil ==> result != OK`, déterminisme, invariance à la casse ASCII, priorité inconditionnelle (`exit=3 → ERR_VERIFY_FAILED`, `exit=2` sur `gpu`/`colab` `→ ERR_USAGE`, `exit=137` + OOM `→ ERR_PREFLIGHT_RAM`, puis `ctxErr != nil → ERR_CANCELED`/`ERR_TIMEOUT`, puis `exit=130/143` sans `ctxErr → ERR_CANCELED`), et absence de faux positifs `"param"`/`"whitespace"`/`"[worker] phase="` sur le contrat durci Phase 1b.
- **`EX-F9.2` (`Cockpit/internal/scheduler/scheduler_fuzz_test.go`)** : `FuzzSchedulerStateMachine` avec décodeur d'opcodes (`SubmitCompute`, `SubmitBuild`, `Cancel`, `AdvanceTarget`, `List/Get`, `Shutdown`) et `fakeExecutor`/`fakeBuilder` à barrières déterministes ; invariants : exclusion mutuelle temps réel (`activeGPUCUDA <= 1`, `activeHeavyLocal <= 1`, `activeColab <= 1`, `activeBuild[e] == 0 || activeCompute[e] == 0`), transitions monotones, persistance `Store` (`0` build, `<= 1` compute terminal), rejet `ErrShuttingDown` et zéro fuite de goroutines.
- **`EX-F9.3` (2 mutations Cockpit)** : `M-PROP-5`..`M-PROP-6` (cf. tableau §5.4.5).

#### Phase 4.3 — Model checking `TLA+` (`TLC`)

- **`EX-F10.1` (`formal/tla/GCController.tla/.cfg` + `GCController_SharedBug.cfg`)** : pas atomiques `BeginCAS`, `BeginCritical`, `EndCAS`, `EndCritical`, `RunDeferredGC`, `PanicAndDeferEnd` (`N = 3` contrôleurs distincts, `Modes = {"auto", "aggressive"}`, `Sizes = {1, 2}`, `UserLimit ∈ {TRUE, FALSE}`). `Safety` : `TypeOK`, `DepthMatchesActive`, `GCDisabledWhileActive`, `RestoredWhenIdle`, `UserLimitPreserved`, `SafeLimitMonotonic`. `Liveness` (`WF_vars(Next)`) : `EventuallyRestored`, `AggressiveTriggersDeferredGC`. Configuration diagnostique `GCController_SharedBug.cfg` reproduisant en 4 étapes la fuite `GOGC = -1` en cas de partage concurrent d'une même instance.
- **`EX-F10.2` (`formal/tla/CockpitScheduler.tla/.cfg`)** : pas atomiques fidèles à [scheduler.go](Cockpit/internal/scheduler/scheduler.go) (`SubmitCompute`, `SubmitBuild`, `WorkerPop`, `BuildAcquireWLock` writer-preference, `TargetAcquireRLock` non annulable, sémaphores annulables, `TargetSetColabTouched`, `TargetRunAndFinish`, `CancelJob`, `Shutdown*`, `ShutdownColabOrphanStop` intégrant le correctif `EX-B8.3`). Bornes : `MaxWorkers = 2`, `MaxQueued = 2`, 3 jobs hétérogènes dont 2 jobs `gpu-cuda` lourds (requis par `M-TLA-2`), 3 moteurs. `Safety` : `NoMutualExclusionViolation`, `ValidStatusTransitions`, `NoBuildPersisted`, `AtMostOnceComputePersist`, `NoDeadlock` (via `StutterWhenAllDone` sans `-deadlock`), `ShutdownColabSafetyNetComplete`. `Liveness` : `AllJobsEventuallyTerminate`, `AllLocksEventuallyFree`, `ShutdownEventuallyCompletes`.
- **`EX-F10.3` (`formal/tla/ProcessSupervision.tla/.cfg`)** : pas atomiques fidèles à [proc.go](Cockpit/internal/adapters/proc.go), [proc_windows.go](Cockpit/internal/adapters/proc_windows.go), [proc_unix.go](Cockpit/internal/adapters/proc_unix.go), [colab.go](Cockpit/internal/adapters/colab.go) et [wsl_supervisor.py](Cockpit/internal/adapters/embedded/wsl_supervisor.py) (intégrant `--grace-seconds` `EX-B4.1`/`EX-B4.2` et Nested Job Object `EX-B8.1`/`EX-B8.2`, horloge logique 4 jalons `t0`, `t5s`, `t8s`, `t35s`/`t38s`). `Safety`/`Liveness` : `NoOrphanedProcessGroup`, `SpillDirCleanedOnNormalOrCancelExit`, `ColabSessionBoundedLeakFree`.
- **`EX-F11.1` (3 mutations TLC)** : `M-TLA-1`..`M-TLA-3` (cf. tableau §5.4.5).

#### 5.4.5 Catalogue normatif des 14 mutations obligatoires

**Point d'application des mutations.** `gen_smt.go` injecte les constantes et verrouille l'empreinte AST, mais ne traduit pas les corps de fonctions (`Q-F5`). Une cassure `M-SMT-*` s'applique donc à l'encodage SMT de la fonction ciblée (sa `define-fun` dans une copie temporaire du `.smt2`) et doit produire `sat`. Appliquée au fichier Go, la même cassure doit faire échouer `gen_smt.go --check` (dérive d'`ast_lock.json`), sans effet sur Z3. Les `M-PROP-*` s'appliquent au code Go copié, les `M-TLA-*` au modèle `.tla` copié.

| ID | Outil | Fichier / symbole ciblé | Cassure volontaire (sur copie temporaire uniquement) | Détection attendue (échec obligatoire) |
| --- | --- | --- | --- | --- |
| `M-SMT-1` | Z3 `QF_BV` | `ntt_primes.go::nttAddMod` | Remplacer `bw &^ c` par `bw` | `sat` : contre-exemple `a + b >= 2^64` |
| `M-SMT-2` | Z3 `QF_BV` | `ntt_primes.go::mulModP1Goldilocks` | Omettre la réduction finale `diff + ((0 - bw2) & nttP1)` | `sat` : contre-exemple `res >= P1` |
| `M-SMT-3` | Z3 `QF_BV` | `ntt_kernels_ref.go::garnerCarryPass1ChunkWithCarryRef` | Supprimer `s2 += c` après `bits.Mul64(x3, p12Lo)` | `sat` : `(r1, r2, r3, cLo, cHi)` cassant l'égalité `BV256` |
| `M-SMT-4` | Z3 `QF_BV` | `oracle.go::ExactBitlen` | Remplacer `w2 - b1` par `w2` | `sat` : `n ∈ [4, MaxSupportedIndex]` avec erreur `-1` bit |
| `M-SMT-5` | Z3 `QF_FPBV` | `gc_control.go::saturatingScaleSysBytes` | Remplacer `>=` par `>` dans `if scaled >= float64(math.MaxInt64)` | `sat` : `sysBytes` → `scaled == 2^63` → wrap négatif `-2^63` |
| `M-PROP-1` | `rapid` | `fibc/merkle.go::Sum` | Appeler `pushLeafInto(&b.stack, &b.count, ...)` au lieu de `&stackCopy` | Échec `TestMerkleBuilderRapid` sur `Sum()` suivi de `Write()` |
| `M-PROP-2` | `rapid` | `fibc/merkle.go::verifyMerkleInclusionUnchecked` | Supprimer `proof.ChunkIndex+1 < proof.TotalChunks && proof.ChunkLen != proof.ChunkBytes` | Échec `TestMerkleBuilderRapid` sur preuve non-finale tronquée (`chunkSize <= 64`) |
| `M-PROP-3` | `rapid` | `memory/gc_control.go::Begin` | Supprimer `!gc.begun.CompareAndSwap(false, true)` | Échec `TestGCControllerRapid` sur double `Begin` puis `End` (`GOGC = -1`) |
| `M-PROP-4` | `rapid` | `memory/gc_control.go::applyOrRaiseSafeLimitLocked` | Supprimer `if gcSavedMemLimit != math.MaxInt64` | Échec `TestGCControllerRapid` sur mutation de `userLimit` |
| `M-PROP-5` | `testing.F` | `adapters/exitnorm.go::NormalizeExitCode` | Retourner `domain.ErrCodeOK` quand `exitCode == 1` | Échec `FuzzNormalizeExitCode` (invariant `exitCode != 0 ==> result != OK`) |
| `M-PROP-6` | `testing.F` | `scheduler/scheduler.go::acquireTargetLocks` | Retirer l'acquisition de `s.gpuLocalSem` | Échec `FuzzSchedulerStateMachine` (`activeGPUCUDA > 1`) ; le décodeur doit générer des cibles `gpu-cuda` légères (`n <= domain.R1AutoMaxIndex`), sinon `heavyLocalSem` sérialise déjà les cibles et masque la mutation |
| `M-TLA-1` | `TLC` | `formal/tla/GCController.tla` | Supprimer la garde `IF gcActiveDepth = 0` avant sauvegarde `gcSavedPercent` | Violation `RestoredWhenIdle` en 4 étapes (`GOGC` reste `-1`) |
| `M-TLA-2` | `TLC` | `formal/tla/CockpitScheduler.tla` | Inverser l'ordre `heavyLocalSem` → `gpuLocalSem` pour un seul des deux jobs `gpu-cuda` lourds du modèle (une inversion appliquée à tous les jobs garde un ordre global cohérent et ne casse rien) | `Deadlock reached` (l'exclusion mutuelle reste respectée) |
| `M-TLA-3` | `TLC` | `formal/tla/ProcessSupervision.tla` | Supprimer `WSLReceiveEOFAndSIGTERM` (watchdog `stdin` désactivé) | Violation `NoOrphanedProcessGroup` sur `CockpitCrash`/`CancelCtx` |

#### 5.4.6 Gabarit normatif des 3 skills locaux et diagramme `stateDiagram-v2` de référence (`EX-F12.1`)

- **`EX-F12.1` (Gabarit des 3 skills locaux & diagrammes `stateDiagram-v2`)** : livrer les 3 skills `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md` sans aucun placeholder, avec frontmatter YAML valide, toutes les sections exigées (`Propriété`, `Préjudice évité`, `Outil et version`, `Périmètre et synchronisation` avec `sync_commit` et `git diff`, `Exécution`, `Bornes et hypothèses`, `Interpréter un échec`, `Mise à jour après changement voulu`), et un diagramme Mermaid `stateDiagram-v2` (`<= 20` transitions, libellés métier/code, classe `violation` rouge et tableau étape → action code → état → invariant pour tout contre-exemple) conforme au gabarit ci-dessous :

| Skill local | `name` YAML | Outil & version | Fichiers couverts | Mutations liées |
| --- | --- | --- | --- | --- |
| `.agents/skills/verify-formal-arith/SKILL.md` | `verify-formal-arith` | `Z3` (`QF_BV` + `QF_FPBV`, épinglé `formal/tools.env`) | `ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_words_64.go`, `oracle.go`, `lucas.go`, `gc_control.go`, `budget.go` | `M-SMT-1..5` |
| `.agents/skills/verify-formal-states/SKILL.md` | `verify-formal-states` | `pgregory.net/rapid` (`CPU`) + `testing.F` (`Cockpit`) | `merkle.go`, `gc_control.go`, `fibonacci_property_test.go`, `ntt_kernels_asm_test.go`, `exitnorm.go`, `scheduler.go` | `M-PROP-1..6` |
| `.agents/skills/verify-formal-concurrency/SKILL.md` | `verify-formal-concurrency` | `TLA+` `TLC` (OpenJDK 21, `tla2tools.jar` épinglé `formal/tools.env`) | `gc_control.go`, `scheduler.go`, `proc.go`, `proc_windows.go`, `proc_unix.go`, `colab.go`, `wsl_supervisor.py` | `M-TLA-1..3` |

Structure YAML/Markdown obligatoire de chaque `SKILL.md` :

````markdown
---
name: verify-formal-<zone>
description: "Vérifie formellement <promesse en une phrase> dans <zone/module>. Utiliser avant ou après toute modification de <fichiers couverts>."
---

# verify-formal-<zone>

- **Propriété :** <invariant en une phrase métier>.
- **Préjudice évité :** <impact concret en cas de rupture>.
- **Outil et version :** <outil + version exacte épinglée> — <justification>.

## Périmètre et synchronisation
- **Fichiers et symboles couverts :** `<chemin::Symbole>`, ...
- **Commit de synchronisation (`sync_commit`) :** `<sha-complet>`
- **Contrôle de dérive :** `git diff <sync_commit>..HEAD -- <fichiers>`

## Exécution
- Commande unique reproductible retournant `0` en succès et `!= 0` en échec.

## Bornes et hypothèses
- **Vérifié sous :** ... / **Hypothèses :** ... / **Hors portée :** ...

## Interpréter un échec
1. Traduire la trace en étapes du code (fonctions, états, verrous) et diagramme `stateDiagram-v2` (<= 20 transitions).
2. Rejouer sur le code réel ; ne jamais affaiblir l'invariant pour obtenir du vert.

## Mise à jour après changement voulu
1. Mettre à jour modèle/propriété. 2. Prouver par mutation. 3. Confirmer le retour au vert et avancer `sync_commit`.
````

**Diagramme Mermaid `stateDiagram-v2` normatif de référence** *(illustration du constat #1 `Shutdown()` ↔ `colabTouched` à `HEAD = e4603dc`, corrigé en Phase 1b par `EX-B8.3` et vérifié en Phase 4.3 par `CockpitScheduler.tla`)* :

```mermaid
stateDiagram-v2
    classDef violation fill:#7f1d1d,stroke:#ef4444,color:#ffffff

    state "SessionColabOrpheline (Invariant ShutdownColabSafetyNetComplete brisé)" as Orpheline

    [*] --> FileAttente : SubmitCompute(colab)
    FileAttente --> AttenteVerrous : dispatchLoop() pop FIFO
    AttenteVerrous --> ArretCaptureFalse : "Shutdown() lit hadColab=false [avant cancel]"
    ArretCaptureFalse --> ColabActif : "acquireTargetLocks() + colabTouched=true"
    ColabActif --> DelaiArretExpire : "Shutdown() ctx.Done() avant wg.Wait()"
    DelaiArretExpire --> Orpheline : "Shutdown() saute ColabStop(orphans) [hadColab=false]"

    class Orpheline violation
```

| Étape | Action dans le code (`HEAD = e4603dc`) | État après l'étape | Invariant |
| --- | --- | --- | --- |
| 1 | [scheduler.go](Cockpit/internal/scheduler/scheduler.go) `SubmitCompute` + `dispatchLoop` | Job `Running`, goroutine bloquée dans `acquireTargetLocks` | OK |
| 2 | [scheduler.go](Cockpit/internal/scheduler/scheduler.go) `:313` *(rapporté `:311` dans `#6`)* `Shutdown()` lit `hadColab := s.colabTouched` | `closed=true`, `hadColab=false`, `cancels` pas encore invoqués | OK |
| 3 | [scheduler.go](Cockpit/internal/scheduler/scheduler.go) `:568` *(rapporté `:499` dans `#6`)* `runSingleTarget` pose `s.colabTouched = true` et lance `fibcolab` | Session Colab distante créée, `s.colabTouched=true` | OK |
| 4 | [scheduler.go](Cockpit/internal/scheduler/scheduler.go) `:334` `ctx.Done()` expire avant `wg.Wait()` puis `:338` `if hadColab` faux | `ColabStop(orphans)` sauté pendant l'arrêt serveur | Brisé (`ShutdownColabSafetyNetComplete`) |

---

## 6. Vérifié vs à valider à l'exécution et critères d'acceptation

### 6.1 Distinction Vérifié vs À valider à l'exécution

| Catégorie | Faits directement vérifiés à `HEAD = e4603dc` | Éléments à valider lors de l'exécution des phases |
| --- | --- | --- |
| **Gouvernance & liens** | Exécution réelle de `go run scripts/verify_docs.go` (38 liens brisés), `MarkdownLinksValid` 4 modules (`CPU` 8, `GPU` 2, `Colab` 0, `Cockpit` 0), tailles des 4 `invariants_test.go` (4 558 LOC), `git diff --no-index` `CPU`↔`GPU` (`ed25519.go`, `compare.go`, `TitanCertificate`, `IsPrime64`, `ComputeCertSHA256`, `VerifyMerkleInclusion`), présence déjà conforme d'`InvariantCulture` dans `CPU/scripts/check.ps1`. | Temps d'exécution de `scripts/verify_invariants.go --module all --self-test`. |
| **Frontières `Cockpit` & Windows** | Lecture complète de `exitnorm.go`, `proc*.go`, `verify.go`, `colab.go`, `gpu.go`, `cpu.go`, `runner.go`, `validate.go`, `scheduler.go` (`:313,:338,:568`), `wsl_supervisor.py` ; `go doc syscall.SysProcAttr` (`go1.27.5`). | Comportement runtime réel des Nested Job Objects sous Windows 11 avec terminaison d'un petit-enfant via test `//go:build windows` (`Q-B8`), et test Python `--grace-seconds` + `safe_cleanup` sans `ignore_errors=True`. |
| **Noyau `CPU/`** | Lecture complète des fichiers `bigfft`, `fibc`, `fibonacci`, `memory`, `calibration`, `arch_test.go`, `ADR-0015`, `ADR-0017` ; calculs arithmétiques exacts des bornes `budget.go` (`F(1B)..F(200B)`) et recensement `Select-String` (`0` appelant externe 3-produits). | Couverture réelle `go test -cover` après purge 3-produits et unification scientifique (`>= 90,0 %`), mesure `0 allocs/op` de `fibc.AppendScientificWords` (`testing.AllocsPerRun`), et durée des tests `CompleteStrategy` à 3 rondes ABBA sous `-race`. |
| **Outillage Phase 4** | Sonde poste : Windows possède `go1.27.5`, WinLibs MinGW64 `gcc`, `OpenJDK 21.0.13.1 LTS`, `Python 3.14.11` ; WSL2 Ubuntu possède `go1.22.2` (`< 1.26.1`), `OpenJDK 21`, `Python 3.12.3` ; `z3`, `tla2tools.jar`, `lean` et `.agents/` sont absents. | Versions exactes téléchargées et condensats SHA-256 à inscrire dans `formal/tools.env` et `CPU/go.mod` (versions plancher : `z3` 4.13.4, `tla2tools.jar` 1.8.0, `pgregory.net/rapid` 1.2.0 ; les fichiers épinglent une version exacte, jamais une plage), temps réel Z3 (`< 10 s`) et TLC (`< 25 s`), exécution à froid `14/14` mutations. |

### 6.2 Critères d'acceptation de sortie par phase

| Phase | Porte de sortie obligatoire | Critères de succès vérifiables |
| --- | --- | --- |
| **Phase 1 (`1a`, `1b`, `1c`)** | `powershell -File scripts\check.ps1 -RootOnly` ; `go test -C Cockpit -race ./...` ; `go test -C CPU -race ./internal/fibonacci/... ./internal/bigfft ./internal/config` ; `go test -C Colab -race ./internal/remoteprobe` ; `foreach ($m in 'CPU','GPU','Colab','Cockpit') { go test -C $m ./internal -count=1 -run TestRepoInvariants/MarkdownLinksValid }` | `0` lien Markdown brisé (`verify_docs` 6/6 + `--self-test` 6/6) ; `ErrorCode != "OK"` prouvé sur tous les chemins d'échec ; faux positifs `[worker]`/`ram`/`/tmp` éliminés + signaux `130`/`137`/`143` couverts ; `--grace-seconds` + `realpath` + `safe_cleanup` testés ; `CalibrationProfile`/`LeaseFile` confinés `os.Root` ; `TestRunProcessSanitizesEnv` PASS ; test Windows Nested Job Object + test course `Shutdown`↔`colabTouched` PASS ; `TestNTTBudgetKneeAlignedWithBigfft` + `TestCompactModeReachableAt100B` + miroirs `Colab`/`Cockpit` PASS ; DAGs inchangés (`24/49`, `11/13/4`, `9/10/5`, `10/22/2`). |
| **Phase 2 (`2a`, `2b`, `2c`)** | `powershell -File scripts\check.ps1` (complet 4 modules) ; `scripts\test-interop.ps1` ; `scripts\test-wasm-verifier.ps1` ; `go run scripts/verify_docs.go --self-test` ; `go run scripts/verify_invariants.go --module all --self-test` | `error_code` émis et testé 1:1 dans `CPU`/`GPU`/`Colab` et consommé en niveau 1 dans `Cockpit` ; réduction nette `>= 2 500` LOC sur `invariants_test.go` avec `100 %` des témoins négatifs préservés ; `ed25519.go`/`compare.go`/`TitanCertificate` réconciliés ; Règle 7 `verify_docs.go` PASS + `--self-test` étendu PASS ; `0` `go.sum` dans `GPU`/`Colab`/`Cockpit` ; DAGs inchangés ; tous les planchers de couverture (`>= 90 %` / `> 90 %` / `>= 95 %`) respectés. |
| **Phase 3 (`3a`, `3b`, `3c`)** | `powershell -File CPU\scripts\check.ps1` ; `go test -C CPU -tags purego ./...` ; `GOARCH=386 go build -C CPU ./...` ; `go run scripts/verify_docs.go` ; `scripts\test-interop.ps1` | `0` occurrence des 7 symboles 3-produits legacy ; 4 tests de sûreté (`ANOM-03`, `A-17`, `-race`) migrés et verts ; `bigfft/scientific.go`, `fibonacci/scientific.go`, `orchestration/scientific.go` supprimés ; `fibc.AppendScientificWords` vérifié `0 allocs/op` + parité `FormatScientific61` + Règle 7 `sci61.go` intacte ; DAG `CPU` = **`24/50`** synchronisé avec `verify_docs.go` Règle 3 ; `CurrentProfileVersion = 6`, `CompleteStrategy` 3 rondes ABBA + `Confidence` honnête, `FastStrategy` `Strassen > 0`, `TestFFTThresholdParityBetweenFastAndMatrix`, `TestBigfftMulSqrToContext_CancelAndCompact` et `TestMatrixExpNTT_CompactAndCancel` PASS ; couverture `CPU >= 90,0 %`. |
| **Phase 4 (`4.0`..`4.4`)** | `powershell -File formal\scripts\bootstrap.ps1` ; `powershell -File formal\scripts\verify-formal.ps1` ; `powershell -File formal\scripts\test-mutations.ps1` ; `powershell -File scripts\check.ps1` | `verify-formal.ps1` PASS en `< 60 s` (4/4 `.smt2` `unsat` `< 10 s`, `gen_smt.go --check` 0 dérive AST, `rapid` `CPU` + `testing.F` `Cockpit` PASS, 3/3 modèles TLA+ `TLC` PASS `< 25 s`) ; `test-mutations.ps1` **`14/14` mutations détectées** avec `git status --porcelain` propre ; `0` `//nolint` dans `CPU/` et `0` `go.sum` dans `Cockpit/` ; 3 skills `.agents/skills/verify-formal-{arith,states,concurrency}/SKILL.md` livrés avec `sync_commit` valide, diagrammes `stateDiagram-v2` conformes et zéro placeholder ; `0 CU / 0 USD`. |

### 6.3 Révisions d'audit (`v1.1.0` & `v1.2.0`, 2026-12-29) et points à ratifier

Corrections intégrées lors des deux passes d'audit, toutes revérifiées contre le code de `e4603dc` :

| Passe | Zone | Correction | Preuve dans le code |
| --- | --- | --- | --- |
| `v1.1` + `v1.2` | Priorité `NormalizeExitCode` (`EX-B2.1`, `EX-B3.2`, `EX-F9.1`, §5.2) | Ordre unifié à 5 paliers : `OK` → verdicts déterministes (`exit 3`, `exit 2` `gpu`/`colab`, `137` OOM) → `ctxErr` (couvrant `exit 0` annulé et `exit 1` `Process.Kill` Windows) → signaux sans `ctxErr` → table moteur. Suppression des formulations contradictoires résiduelles. | `Cockpit/internal/adapters/exitnorm.go:13-155` |
| `v1.1` | Motifs heuristiques (`EX-B3.3`) | Ajout de `memory error` et de `\bauth(entication…)?\b`, plus un test de table sur les sentinelles réelles. | `CPU/internal/apperrors/errors.go:167`, `Colab/internal/colabcli/client.go:20` |
| `v1.1` + `v1.2` | Grâce & nettoyage WSL (`EX-B4.2`, `EX-B5.2`) | Bornage Go à `[1s, 120s]` ; `deleted = True` posé uniquement si `norm` existait avant `rmtree` et a disparu, préservant HTTP 404 (`ErrNotFound`) sur `DeleteCheckpoint("missing_id")`. | `wsl_supervisor.py:26-74`, `runner.go:430-511`, `adapters_test.go:900` |
| `v1.1` + `v1.2` | Baux Colab & builders (`EX-B6.2`) | `fibcolab stop --lease-file` vérifié dans `Colab/` ; `ListLeasePaths()` filtre `.leases-*.tmp` (`ValidateArtifactID`) ; `BuildFibCalcArgs`/`BuildFibColabArgs` restent purs. | `Colab/internal/cli/run.go:45,121`, `leases.go:144,189`, `colab.go:728` |
| `v1.1` | Environnement (`EX-B7.1`, `EX-B7.2`) | `FIBCOLAB_COLAB_BIN` et `FIBCOLAB_SSH_BIN` préservées ; denylist seule pour les builds de `discovery.go`. | `wsl_client.go:88`, `ssh_client.go:305`, `discovery.go:455-457` |
| `v1.1` + `v1.2` | Job Objects Windows (`EX-B8.1`, `EX-B8.2`) | `InitProcessSupervision() error` idempotent ne ferme jamais le handle du job racine `KILL_ON_JOB_CLOSE` du vivant du processus (évite l'auto-terminaison de `cockpit.exe` / `go test`) ; ajout de `PROCESS_QUERY_LIMITED_INFORMATION` (`0x1000` → `0x1101`) requis par `GetExitCodeProcess`. | `Cockpit/internal/adapters/proc_windows.go:19,73-118` |
| `v1.2` | Miroirs mémoire NTT (`EX-C1.3`, `EX-B12.2`) | Synchronisation du modèle 2-régimes `1536 MiB` dans `Colab/internal/remoteprobe/probe.go` (`868 MiB`) et `Cockpit/internal/domain/index.go` (`16×`), mise à jour de la prose active, et verrouillage 3-voies en Règle 7. | `Colab/internal/remoteprobe/probe.go:63,321`, `Cockpit/internal/domain/index.go:203` |
| `v1.2` | Contrat `error_code` (`EX-B2.2`, `EX-B9.1`, `EX-B9.3`) | `config.HasMachineOutput(args)` (`FIBCALC_MACHINE_OUTPUT`) quand `app.New` échoue dans `CPU/cmd/fibcalc/main.go` ; peuplement `rep.ErrorCode` quand `rep != nil && err != nil` + détection `--json` sur erreur `ParseArgs` dans `Colab` ; branchement de `cpu.go`, `ColabSessionUp` et `ColabStop`. | `CPU/cmd/fibcalc/main.go:25`, `CPU/internal/config/env.go:95`, `Colab/internal/cli/run.go:68-135`, `Cockpit/internal/adapters/cpu.go:196` |
| `v1.1` + `v1.2` | Règle 7 & parité AST (`EX-B12.1`, `EX-B12.2`, `EX-F8.1`) | Réconciliation des 3 divergences AST réelles `IsPrime64`, `ComputeCertSHA256` (+ `writeV12CertTranscript`) et `VerifyMerkleInclusion` (factorisation `verifyMerkleInclusionUnchecked` dans `CPU`, débloquant aussi `TestMerkleBuilderRapid` / `M-PROP-2` sous `1 MiB`), liste fermée des 26 fonctions communes `sci61.go`, `--self-test` 7/7 + 33 mentions « 6/6 ». | `CPU/internal/oracle/oracle.go`, `GPU/internal/oracle/oracle.go`, `CPU/internal/fibc/merkle.go:206`, `GPU/internal/fibc/merkle.go:268` |
| `v1.2` | Couverture, Fermat `ctx` & docs v6 (`§2`, `EX-C6.3`, `EX-C9.1`) | Plancher `GPU` corrigé à `> 90,0 %` strict ; `fftmulUncachedContext` via `TransformWithBumpContext` + `InvTransformWithBumpContext` ; synchronisation des docs vivantes `profil v5 → v6`. | `GPU/scripts/check.ps1:255`, `CPU/internal/bigfft/fft_core.go:121`, `CPU/docs/CALIBRATION.md` |
| `v1.1` + `v1.2` | Gouvernance formelle & harnais (`EX-B11.1`, `EX-F1.2`, `EX-F3.1`, §6.2) | Préservation des noms exacts de sous-tests (`NoUnjustifiedNolint`, `NoNeighborInternalImports`), garde permanente sur `formal/**`, `.agents/skills/**` et `.gitattributes`, `go test -overlay` pour `M-PROP-1..6` (évite la copie de `Cockpit/web/node_modules`), validation stricte `unsat` Z3, `-fuzz` par cible unique, et correction du faux vert `-run TestRepoInvariants/MarkdownLinksValid`. | `GPU/internal/invariants_test.go:269`, `CPU/internal/invariants_test.go:119`, `.gitattributes` |

Points à ratifier par le mainteneur avant de déclarer le document normatif :

1. Les 33 décisions auto-tranchées du §4.
2. `EX-C1.1` : l'estimateur borne-t-il le mode Compact ou le mode Direct à `F(100B)` (`37,51 GiB` estimés contre `40,39 GiB` mesurés en Direct) ?
3. `EX-B7.1` : ajouts Windows à l'allowlist (`SYSTEMDRIVE`, `PROGRAMDATA`, `PROGRAMFILES*`, `CUDA_PATH`), à confirmer par un `doctor` par moteur sous environnement assaini.
