# Plan d'Exécution Multi-Agents (Gemini Neo Extra High) — Optimisation FibCalc (`FibGo v5.1.0`)

**Version** : 1.0 · **Date** : 2026-12-04  
**PRD source** : [`audit.md`](audit.md) (`ANOM-01` à `ANOM-14`, `REQ-PERF-01` à `REQ-PERF-12`)  
**Révision de base** : `42fbb06` (`main`) · **Branche de travail** : `perf/audit-2026-12` · **Cible de livraison** : `v5.1.0`  
**Flotte d'agents requise** : **Gemini Neo**, niveau de raisonnement **Extra High (`thinking_level: xhigh` / `effort: xhigh`)**, fenêtre de contexte 1M tokens sur tous les rôles  
**Régime d'exécution** : Autonome de bout en bout (`PERF-00` à `PERF-15`), arbitrage empirique `benchstat` ABBA automatique, arrêt humain uniquement avant `git push`, fusion dans `main` et poussée du tag `v5.1.0`.

---

## Principes Non Négociables d'Exécution

1. **Un identifiant, une tâche, un commit atomique** : Chaque tâche `PERF-00` à `PERF-15` produit un commit *Conventional Commits* en anglais conformément à [`CONTRIBUTING.md`](CONTRIBUTING.md) § 4 (`ADR-0013 D2`), par exemple `perf(bigfft): eliminate closure escape in reconstructRange (PERF-02)`. Les identifiants `PERF-` et `ANOM-` sont enregistrés dès `PERF-00` dans [`docs/audits/INDEX.md`](docs/audits/INDEX.md) afin que `TestAuditIdentifiersResolve` ([`internal/audit_ids_test.go`](internal/audit_ids_test.go)) reste vert en permanence.
2. **Commentaires conformes à la doctrine du dépôt** : En Go, les commentaires expliquent *pourquoi* la règle ou l'invariant existe ; l'identifiant `(PERF-NN)` ou `(ANOM-NN)` n'est qu'un pointeur final et ne remplace jamais l'explication ([`CONTRIBUTING.md`](CONTRIBUTING.md) § 3).
3. **Intangibilité des gardes et des ADR** :
   - Ne jamais relâcher [`.golangci.yml`](.golangci.yml), ni masquer une alerte par un `//nolint` ou `#nosec` non approuvé.
   - Ne jamais ajouter d'arête ni modifier les **47 arêtes** d'`allowedImports` dans [`internal/arch_test.go`](internal/arch_test.go) (`ADR-0014 D4`).
   - Préserver strictement : les sentinelles `fermatPostConditionPanics` et wrappers `*Safe` (`ADR-0002`), le refcount process-wide panic-safe `WithGC` (`ADR-0005`), les seams d'oracles (`ADR-0008`, `ADR-0009 R3`, `ADR-0010 R2`), et le refus de tout gestionnaire dynamique de seuils dans la boucle de doublement (`ADR-0013 D1`).
   - Tout ajout ou modification de fonction `//go:linkname` dans [`arith_decl.go`](internal/bigfft/arith_decl.go) est répliqué à l'identique dans [`arith_purego.go`](internal/bigfft/arith_purego.go) (`ADR-0014 D2`).
4. **Isolation des sondes et artefacts jetables** : Tout fichier temporaire (`benchstat`, profils `pprof`, fichiers `-o` CLI de test, journaux d'essai) est créé exclusivement dans un répertoire isolé `TMP_DIR="$(mktemp -d)"` hors du dépôt et supprimé en fin de tâche.
5. **Métrologie séquentielle au repos** : Aucun worker d'implémentation ne conclut sur un benchmark pendant que des pairs compilent ou testent en parallèle. Toutes les mesures `benchstat` (protocole ABBA double ordre d'`ADR-0009 R4`), les relevés CLI (`-d`, `-o`, `-q`, `--log-level debug`) et la régénération PGO sont exécutés **en série, machine au repos**, par le rôle `neo-benchgate`.
6. **Vérification dure multi-cibles** : Aucune vague n'est validée sans exécution complète de [`scripts/check.sh`](scripts/check.sh) (qui inclut `-race -shuffle=on`, `-tags gmp` lorsque `libgmp` est installé, `golangci-lint` épinglé, couverture $\ge 90\,\%$ et `govulncheck`), complétée par `-tags purego` et les vérifications 32/64 bits (`GOARCH=386`, `arm`, `arm64`).

---

## 1. Topologie de l'Essaim Gemini Neo Extra High & Protocole Bi-Mode

### 1.1 Pourquoi `Gemini Neo Extra High (xhigh)` sur tous les rôles

Le noyau arithmétique de `FibGo` combine arithmétique modulaire dans $\mathbb{Z}/(2^{nW}+1)\mathbb{Z}$, pointeurs/tranches à alias contrôlé dans `CalculationArena` et `BumpAllocator`, primitives `//go:linkname`, concurrence atomique et bornes d'arrondi décimal en virgule flottante. Le profil **Gemini Neo (`thinking: xhigh`)** apporte simultanément :
- la fenêtre unifiée de 1M tokens permettant à chaque worker de charger en un seul contexte [`audit.md`](audit.md), ce plan, les ADR `0001`–`0015` et l'ensemble des fichiers du paquet dont il a la garde ;
- l'auto-vérification approfondie avant écriture des retenues sur 32 et 64 bits (`bits.UintSize`), des conditions de débordement d'`int` sous `GOARCH=386`/`arm`, et des risques d'interblocage sur `getSemaphore()` ou `gcGlobalMu`.

### 1.2 Catalogue des 6 rôles de l'essaim

| Rôle (`TypeName` / identifiant) | Modèle & Effort | Mission principale | Propriété exclusive des fichiers (hors tests transverses) |
|---|---|---|---|
| `neo-orchestrator` | Gemini Neo (`xhigh`) | Pilote l'ordre des vagues, tient la branche `perf/audit-2026-12`, fusionne les worktrees, applique `D1`–`D8`, met à jour § 7 et `ADR-0015` | `docs/adr/0015-*.md`, `docs/audits/{INDEX,HISTORY}.md`, `CHANGELOG.md`, `README.md`, `docs/**`, [`Makefile`](Makefile), `FibGo/plan.md` (§ 7 uniquement) |
| `neo-bigfft` | Gemini Neo (`xhigh`) | Optimisations du noyau FFT, anneau de Fermat, `BumpAllocator`, pools, cache `maphash`, formatage décimal bas niveau, récursion Schönhage–Strassen | `internal/bigfft/*.go` (`bump.go`, `fft_recursion.go`, `memory_est.go`, `pool_warming.go`, `arith_decl.go`, `arith_purego.go`, `fermat.go`, `fft_poly.go`, `fft_cache.go`, `decimal.go`) |
| `neo-fibonacci` | Gemini Neo (`xhigh`) | Arène 2× par slot, dernier pas `1M`/`2S`, préfixe `uint64`, duel Takahashi, matrices/Strassen sans échappement, modes `Mod` et `GMP`, pont décimal | `internal/fibonacci/*.go` (`fastdoubling.go`, `fft_based.go`, `doubling_framework.go`, `strategy.go`, `fft.go`, `matrix_framework.go`, `matrix_ops.go`, `matrix_types.go`, `calculator.go`, `modular.go`, `calculator_gmp.go`, `decimal.go`) |
| `neo-runtime` | Gemini Neo (`xhigh`) | `GCController` sans STW, métriques `O(len)` 0-alloc, seuils `config`, TUI sans STW, fiabilisation `--calibrate` et profil v5 | `internal/fibonacci/memory/*.go`, `internal/metrics/*.go`, `internal/config/*.go`, `internal/tui/commands.go`, `internal/calibration/*.go`, `internal/fibonacci/constants.go` (`PERF-14` uniquement) |
| `neo-appcli` | Gemini Neo (`xhigh`) | Câblage `orchestration` → `cli` → `app`, mode `--details` en $O(1)$ 128 bits, déduplication `-o`, `bufio` 256 Kio | `internal/orchestration/decimal.go`, `internal/cli/display*.go`, `internal/app/calculate*.go` |
| `neo-benchgate` | Gemini Neo (`xhigh`) | Vérificateur adversarial & métrologue exclusif en série au repos : `scripts/check.sh`, cross-builds, `-gcflags="-m"`, duels `benchstat` ABBA, PGO, revue diff finale | `docs/audits/bench-*.txt`, `docs/audits/mem-*.txt`, `cmd/fibcalc/default.pgo` (en `PERF-15`), rapports de revue uniquement |

### 1.3 Ordonnancement Bi-Mode (compatibilité Antigravity + `git worktree`)

Le graphe des paquets internes ([`internal/arch_test.go`](internal/arch_test.go)) impose la hiérarchie stricte :  
`cmd/fibcalc → internal/app → internal/orchestration → internal/fibonacci → internal/bigfft`, avec `internal/calibration` dépendant de `{bigfft, config, fibonacci}`, `internal/cli` dépendant de `{calibration, config, metrics, orchestration}`, `internal/tui` dépendant de `{config, metrics, orchestration}`, `internal/config` dépendant uniquement de `{apperrors, memory, ui}`, et `internal/metrics` feuille pure.

Ce graphe permet une exécution bi-mode sûre :

- **Mode A — Antigravity (`/swarm` avec `workspace: "inherit"`, ou `invoke_subagent` séquentiel/par cônes)** :
  Deux workers ne tournent en parallèle **que si leurs cônes d'imports sont incomparables** (aucun paquet actif n'importe directement ou transitivement un autre paquet en cours d'édition) :
  - `V0` (`PERF-00`) : séquentielle par `neo-orchestrator`.
  - `V1` (parallèle à 3) : `PERF-01` (`fibonacci/memory`) $\parallel$ `PERF-02` (`bigfft`) $\parallel$ `PERF-03` (`metrics`) — **aucun import mutuel**.
  - `GATE-V1` : séquentielle par `neo-benchgate`.
  - `V2` (en 2 sous-temps) : `V2a` en parallèle à 2 : `PERF-04` (`bigfft`) $\parallel$ `PERF-05` (`config`, qui n'importe ni `bigfft` ni `cli`) ; puis `V2b` : `PERF-06` (`tui/commands.go`).
  - `GATE-V2` : séquentielle par `neo-benchgate`.
  - `V3` (séquentielle dans `internal/fibonacci`) : `PERF-07` → `PERF-08` → `GATE-V3a` → `PERF-09` (duel ABBA `REQ-PERF-02`) → `PERF-10` → `PERF-11` → `GATE-V3b`.
  - `V4` (enchaînement propre en mode `inherit`) : `PERF-13` (`bigfft`) → `PERF-14` (`calibration` + `constants.go`) → `PERF-12` (`fibonacci/decimal.go` + `orchestration` + `cli` + `app`).
  - `GATE-V4` puis `V5` (`PERF-15`) : séquentielles.
  - *Limite `/swarm`* : au maximum 3 workers live par vague (bien en deçà du plafond de 10 workers). Chaque worker terminé est clôturé par `kill` avant la vague suivante si nécessaire.

- **Mode B — Harnais CLI local par `git worktree` (`isolation: worktree`, base = `HEAD` de `perf/audit-2026-12`)** :
  Chaque tâche possède un jeu de fichiers **100 % disjoint** dans son propre worktree, permettant d'accélérer encore l'exécution avant fusion séquentielle sur `perf/audit-2026-12` :
  - `V1` : `PERF-01` $\parallel$ `PERF-02` $\parallel$ `PERF-03` ;
  - `V2` : `PERF-04` $\parallel$ `PERF-05` $\parallel$ `PERF-06` simultanément ;
  - `V3` : `PERF-07` → `PERF-08` → `GATE-V3a` → `PERF-09`, puis en parallèle `PERF-10` (`matrix_*`) $\parallel$ `PERF-11` (`calculator.go`, `modular.go`, `calculator_gmp.go`) ;
  - `V4` : `PERF-12` $\parallel$ `PERF-13` $\parallel$ `PERF-14` simultanément ;
  - Chaque fusion de worktree est immédiatement suivie du gate `neo-benchgate` avant d'ouvrir la vague suivante.

### 1.4 Diagramme d'orchestration des vagues et des gates

```mermaid
flowchart TD
    V0["V0 Sequentielle (neo-orchestrator): PERF-00 Branche, ADR-0015 Proposed, INDEX.md"]
    V1A["PERF-01 (neo-runtime): GCController GOMEMLIMIT et runtime/metrics"]
    V1B["PERF-02 (neo-bigfft): BumpCapacity exact, reconstructRange 0-escape, PoolWarming"]
    V1C["PERF-03 (neo-runtime): metrics digitalRoot mod 9 et lastNDigits CRT 0-alloc"]
    G1["GATE-V1 (neo-benchgate): check.sh, gc_cycles=0 et -gcflags=-m"]

    V2A["PERF-04 (neo-bigfft): noescape, Shift/invTransform in-place, maphash, bigfft.FormatDecimal"]
    V2B["PERF-05 (neo-runtime): config/thresholds.go heuristiques CPU et Strassen"]
    V2C["PERF-06 (neo-runtime): tui/commands.go suppression ReadMemStats STW"]
    G2["GATE-V2 (neo-benchgate): check.sh, purego, 386/arm/arm64 et benchstat ABBA"]

    V3A["PERF-07 (neo-fibonacci): Arena slots 2x, FFTBased parite, Lazy PreWarm"]
    V3B["PERF-08 (neo-fibonacci): Dernier pas 1M/2S, prefixe uint64, extremites Matrix"]
    G3A["GATE-V3a (neo-benchgate): Baseline intermediaire post-REQ-PERF-01"]
    V3C["PERF-09 (neo-fibonacci + neo-benchgate): Duel ABBA Takahashi 2 carres (REQ-PERF-02)"]
    V3D["PERF-10 (neo-fibonacci): Matrix ParallelFFT, 0-escape, P1=0 et sym 3S"]
    V3E["PERF-11 (neo-fibonacci): calculateSmall uint64, FastDoublingMod et GMPCalculator"]
    G3B["GATE-V3b (neo-benchgate): check.sh, -tags gmp, fuzz et benchstat Jalon 2/3a"]

    V4A["PERF-13 (neo-bigfft): Recursion FFT negacyclique fermat.Mul/Sqr"]
    V4B["PERF-14 (neo-runtime): Calibration chauffe, mediane >=3 essais, sweep FFTThreshold"]
    V4C["PERF-12 (neo-appcli): CLI -d en O(1) 128-bit, dedup -o, FormatDecimalFast"]
    G4["GATE-V4 (neo-benchgate): check.sh, chrono CLI 10M/100M et benchstat Jalon 3b/4a"]

    V5["V5 Sequentielle (neo-benchgate + neo-orchestrator): PERF-15 PGO, baseline 3x, ADR-0015 Accepted, Revue Diff v5.1.0"]

    V0 --> V1A
    V0 --> V1B
    V0 --> V1C
    V1A --> G1
    V1B --> G1
    V1C --> G1
    G1 --> V2A
    G1 --> V2B
    G1 --> V2C
    V2A --> G2
    V2B --> G2
    V2C --> G2
    G2 --> V3A
    V3A --> V3B
    V3B --> G3A
    G3A --> V3C
    V3C --> V3D
    V3D --> V3E
    V3E --> G3B
    G3B --> V4A
    G3B --> V4B
    G3B --> V4C
    V4A --> G4
    V4B --> G4
    V4C --> G4
    G4 --> V5
```

---

## 2. Décisions Préalables Pré-Arbitrées (`ADR-0015`, `D1` à `D8`)

Les décisions ci-dessous sont tranchées d'avance afin de permettre une exécution 100 % autonome sans blocage ni question intermédiaire. `PERF-00` les recopie en statut *Proposed* dans `docs/adr/0015-perf-audit-2026-12-decisions.md`, puis `PERF-15` passe l'ADR en *Accepted* avec les mesures réelles obtenues.

| # | Sujet d'architecture | Arbitrage pré-validé pour exécution autonome | Tâches impactées |
|---|---|---|---|
| **D1** | Gouvernance des identifiants [`audit_ids_test.go`](internal/audit_ids_test.go) | Ajouter les préfixes `PERF-` et `ANOM-` dans [`docs/audits/INDEX.md`](docs/audits/INDEX.md) dès `PERF-00`, avec renvoi vers [`audit.md`](audit.md), [`plan.md`](plan.md) et `ADR-0015`. | `PERF-00` |
| **D2** | Arbitrage empirique `REQ-PERF-02` (boucle 2 carrés Takahashi) vs `REQ-PERF-01` (boucle 3 produits à pas final spécialisé) | Comparaison `benchstat` ABBA (`-count=10`, $N \in \{10^5, 10^6, 10^7, 10^8\}$, `GOMAXPROCS=1` et `GOMAXPROCS` natif) avec sortie archivée dans `docs/audits/bench-takahashi-2026-12.txt`. **Règle de décision déterministe** : **(a)** adopter partout si gain sur la branche FFT $\ge 3\,\%$ ($p < 0{,}01$) sans régression $> 3\,\%$ sous le seuil FFT ; **(b)** adopter en mode hybride (basculer vers les 2 carrés uniquement lorsque l'étape courante dépasse `FFTThreshold`, ou sur 1 thread) si la parallélisation à 3 voies gagne sous-FFT ; **(c)** rejeter le code Takahashi et conserver `PERF-08` seul si le gain net est $< 3\,\%$ ou neutre/perdant dans les deux ordres. | `PERF-09` |
| **D3** | Préservation stricte des 47 arêtes d'[`internal/arch_test.go`](internal/arch_test.go) | Aucune nouvelle dépendance entre paquets : **(1)** [`GCController`](internal/fibonacci/memory/gc_control.go) appelle `EstimateMemoryUsage(gc.n)` en interne dans `memory` (`NewGCController` conserve `n uint64`) ; **(2)** `FormatDecimalFast` / `FormatScientific128` sont implémentés dans `internal/bigfft/decimal.go` et relayés par `internal/fibonacci/decimal.go` → `internal/orchestration/decimal.go` → `internal/cli/display.go`. | `PERF-01`, `PERF-04`, `PERF-12` |
| **D4** | Dimensionnement de `CalculationArena` (`ADR-0009 R4`) | Conserver intact le budget global `10 * wordsNeeded` (`ADR-0009 R4`) en attribuant exactement **`2 * wordsNeeded`** à chacun des 5 slots (`FK`, `FK1`, `T1`, `T2`, `T3`) dans `prepareStateForN`. | `PERF-07` |
| **D5** | Politique `runtime.GC()` dans `GCController.End()` (`ADR-0005`) | Conserver `gcGlobalMu` / `gcActiveDepth` et la restauration inconditionnelle de `GOGC` et `GOMEMLIMIT` (`WithGC`), mais ne plus déclencher `runtime.GC()` synchrone en fin de calcul sauf si `gc.mode == GCModeAggressive`, afin de ne pas vider les 33 `sync.Pool` de `bigfft`. | `PERF-01` |
| **D6** | Invalidation des profils de calibration biaisés | Incrémenter `CurrentProfileVersion` de `4` à `5` dans `internal/calibration/profile.go` pour ignorer sans erreur les anciens profils générés sans chauffe ou à `Confidence = 1.0` fictive. | `PERF-05`, `PERF-14` |
| **D7** | Protocole de baseline et régénération PGO (`Makefile:245-266`) | Faire évoluer la cible `make bench-baseline` vers `-benchtime=3x -count=8` (avec passe de chauffe préalable non enregistrée) et régénérer [`cmd/fibcalc/default.pgo`](cmd/fibcalc/default.pgo) uniquement en `PERF-15` sur l'arbre finalisé. | `PERF-15` |
| **D8** | Version cible et frontière mainteneur | La série livre **`v5.1.0`** en local (aucune rupture d'option CLI, d'environnement ou de code de sortie POSIX). L'essaim s'arrête après le commit final et la revue critique du diff sur `perf/audit-2026-12` : **aucun `git push`, aucune fusion dans `main` et aucune poussée de tag** sans accord explicite humain. | `PERF-15` |

---

## 3. Matrice de Réconciliation (`ANOM-01..14` × `REQ-PERF-01..12` × `PERF-00..15`)

| Référence PRD ([`audit.md`](audit.md)) | Sévérité / Priorité | Tâche(s) d'exécution | Paquet(s) / Zone | Gate de validation |
|---|---|---|---|---|
| `ANOM-01` (conflit `GOMEMLIMIT` + course pré-chauffage + `ReadMemStats` STW) | Critique | `PERF-01`, `PERF-02`, `PERF-06` | `fibonacci/memory`, `bigfft`, `tui` | `GATE-V1`, `GATE-V2` |
| `ANOM-02` (`EstimateBumpCapacity` ×2 trop petit + plafond `k=15`/`k=16`) | Critique | `PERF-02` | `bigfft` | `GATE-V1` |
| `ANOM-03` (`CalculationArena` 50 % sous-utilisée + réalloc `(*Poly).IntTo`) | Critique | `PERF-07` | `fibonacci` | `GATE-V3a` |
| `ANOM-04` (échappement fermeture `body` dans `executeReconstruction`) | Critique | `PERF-02` | `bigfft` | `GATE-V1` |
| `ANOM-05` (`PreWarmPools` précoce + `EstimateMemoryNeeds` ×4 096) | Haute | `PERF-02`, `PERF-07` | `bigfft`, `fibonacci` | `GATE-V1`, `GATE-V3a` |
| `ANOM-06` (`-d` sans `-c`, double `String()` sous `-o`, `String()` séquentiel) | Haute | `PERF-04`, `PERF-12` | `bigfft`, `fibonacci`, `orchestration`, `cli`, `app` | `GATE-V2`, `GATE-V4` |
| `ANOM-07` (seuils heuristiques inverses parallélisme/Strassen + `DefaultFFTThreshold`) | Haute | `PERF-05`, `PERF-14` | `config`, `calibration`, `fibonacci` | `GATE-V2`, `GATE-V4` |
| `ANOM-08` (contention `MatrixExp`, 21 escapes, cache 0 % hit, FNV-1a octet/octet) | Haute | `PERF-04`, `PERF-10` | `bigfft`, `fibonacci` | `GATE-V2`, `GATE-V3b` |
| `ANOM-09` (surcoût `fermat.Shift`, `ShiftHalf(0)`, `invTransform` séquentiel, `copy`) | Moyenne | `PERF-04` | `bigfft` | `GATE-V2` |
| `ANOM-10` (`//go:noescape` absent dans `arith_decl.go`, `clear` + alloc `[]fermat`) | Moyenne | `PERF-02`, `PERF-04` | `bigfft` | `GATE-V1`, `GATE-V2` |
| `ANOM-11` (`FFTBasedCalculator` sans `cachedState` ni parallélisme multi-cœurs) | Moyenne | `PERF-07` | `fibonacci` | `GATE-V3a` |
| `ANOM-12` (`calculateSmall`, `NewProgressSubject`, `metrics`, TUI STW 500 ms) | Moyenne | `PERF-03`, `PERF-06`, `PERF-07`, `PERF-11` | `metrics`, `tui`, `fibonacci` | `GATE-V1`–`GATE-V3b` |
| `ANOM-13` (biais de `--calibrate` : 1 essai, 0 chauffe, grille Strassen obsolète) | Moyenne | `PERF-14` | `calibration` | `GATE-V4` |
| `ANOM-14` (PGO périmé + inefficacités `GMPCalculator` & `FastDoublingMod`) | Basse | `PERF-11`, `PERF-15` | `fibonacci`, `cmd/fibcalc`, `docs/audits` | `GATE-V3b`, `V5` |
| `REQ-PERF-01` (spécialisation dernier pas `1M`/`2S` + préfixe `uint64` + `Matrix`) | P0 — Critique | `PERF-08` | `fibonacci` | `GATE-V3a` |
| `REQ-PERF-02` (duel A/B récurrence Takahashi à 2 carrés par bit) | P0 — Haute | `PERF-09` | `fibonacci`, `docs/audits` | `GATE-V3b` |
| `REQ-PERF-03` (`GCController`, barrière `EnsurePoolsWarmed`, lectures sans STW) | P0 — Critique | `PERF-01`, `PERF-02`, `PERF-06` | `fibonacci/memory`, `bigfft`, `tui` | `GATE-V1`, `GATE-V2` |
| `REQ-PERF-04` (`BumpAllocator` exact, slots arène `2x`, `reconstructRange`, `AllocUnsafe`) | P0 — Critique | `PERF-02`, `PERF-07` | `bigfft`, `fibonacci` | `GATE-V1`, `GATE-V3a` |
| `REQ-PERF-05` (`//go:noescape`, `Shift`/`ShiftHalf`, `invTransform` parallèle sur place) | P1 — Haute | `PERF-04` | `bigfft` | `GATE-V2` |
| `REQ-PERF-06` (refonte `MatrixFramework`, `matrix_ops`, `P1=0`, sym `3S`, `maphash`) | P1 — Haute | `PERF-04`, `PERF-10` | `bigfft`, `fibonacci` | `GATE-V2`, `GATE-V3b` |
| `REQ-PERF-07` (parité `FFTBasedCalculator`, pré-chauffage paresseux, `EstimateMemoryNeeds`) | P1 — Moyenne | `PERF-02`, `PERF-07` | `bigfft`, `fibonacci` | `GATE-V1`, `GATE-V3a` |
| `REQ-PERF-08` (`--details` $O(1)$ 128-bit, dédup `-o`, `FormatDecimalFast`) | P1 — Haute | `PERF-04`, `PERF-12` | `bigfft`, `fibonacci`, `orchestration`, `cli`, `app` | `GATE-V2`, `GATE-V4` |
| `REQ-PERF-09` (récursion FFT Schönhage–Strassen dans `fermat.Mul`/`Sqr`) | P2 — Moyenne | `PERF-13` | `bigfft` | `GATE-V4` |
| `REQ-PERF-10` (recalibrage seuils défaut & fiabilisation statistique `--calibrate`) | P2 — Moyenne | `PERF-05`, `PERF-14` | `config`, `calibration`, `fibonacci` | `GATE-V2`, `GATE-V4` |
| `REQ-PERF-11` (`calculateSmall`, `FastDoublingMod`, `GMPCalculator`, `metrics`) | P2 — Basse/Moy | `PERF-03`, `PERF-07`, `PERF-11` | `metrics`, `fibonacci` | `GATE-V1`, `GATE-V3b` |
| `REQ-PERF-12` (régénération `default.pgo` & `bench-baseline` `-benchtime=3x -count=8`) | P3 — Finale | `PERF-15` | `cmd/fibcalc`, `Makefile`, `docs/**` | Gate final `V5` |

---

## 4. Spécification Opérationnelle des 16 Tâches et des 4 Gates

### Vague 0 — Cadrage (`PERF-00`, Séquentielle)

#### `PERF-00` — Branche dédiée, `ADR-0015` *Proposed*, `INDEX.md` et baseline initiale
- **Agent** : `neo-orchestrator` (`xhigh`) · **Fichiers exclusifs** : `docs/adr/0015-perf-audit-2026-12-decisions.md` `[NEW]`, [`docs/audits/INDEX.md`](docs/audits/INDEX.md) `[MODIFY]`.
- **Actions exactes** :
  1. Vérifier que le répertoire courant est `/home/antigravity/agbruneau/Fibonacci/FibGo`, puis créer la branche `perf/audit-2026-12` depuis `HEAD` (`42fbb06`).
  2. Copier [`docs/adr/0000-template.md`](docs/adr/0000-template.md) vers `docs/adr/0015-perf-audit-2026-12-decisions.md`, statut *Proposed*, contenant les 8 décisions pré-arbitrées `D1` à `D8` (§ 2).
  3. Ajouter dans le tableau « Où chaque famille est définie » de [`docs/audits/INDEX.md`](docs/audits/INDEX.md) la ligne enregistrant les préfixes `` `PERF-`, `ANOM-` `` renvoyant à [`audit.md`](audit.md), [`plan.md`](plan.md) et `ADR-0015`.
  4. Capturer une référence initiale brute dans un fichier hors dépôt (`BASE_DIR="$(mktemp -d)"` ; stocker `env` CPU, `go version`, `go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fibonacci/ > "$BASE_DIR/base-v0.txt"` et `git rev-parse HEAD`).
- **Critères d'acceptation (`AC`)** : `go test -v ./internal/` passe (y compris avec un commentaire d'essai temporaire citant `PERF-00` et `ANOM-01`, retiré ensuite).
- **Commit** : `chore(audit): scaffold perf branch, ADR-0015 and register PERF/ANOM index (PERF-00)`.

---

### Vague 1 — Assainissement Mémoire, GC, Échappements & Métriques (Parallèle en Mode A et Mode B)

> **Garantie sans conflit (Mode A `inherit`)** : `internal/fibonacci/memory`, `internal/bigfft` et `internal/metrics` n'ont aucune arête d'import mutuelle dans [`internal/arch_test.go`](internal/arch_test.go).

#### `PERF-01` — Assainissement de `GCController` sans STW (`REQ-PERF-03` / `ANOM-01`)
- **Agent** : `neo-runtime` (`xhigh`) · **Fichiers exclusifs** : [`internal/fibonacci/memory/gc_control.go`](internal/fibonacci/memory/gc_control.go), [`internal/fibonacci/memory/gc_control_test.go`](internal/fibonacci/memory/gc_control_test.go) `[MODIFY]`.
- **Actions exactes** :
  1. Conserver `n uint64` sur la struct `GCController` dans `NewGCController(mode string, n uint64, logger *slog.Logger)`.
  2. Dans `Begin()`, calculer le plancher mémoire via `est := EstimateMemoryUsage(gc.n)` (même paquet `memory` que [`budget.go`](internal/fibonacci/memory/budget.go), 0 import ajouté !) et calculer :
     - `estLimit := saturatingMul2(est.TotalBytes)` (sans débordement `int64`) ;
     - `sysLimit := int64(float64(sysBytes) * DefaultMemoryLimitMultiplier)` ;
     - `safeLimit := max(sysLimit, estLimit)`.
  3. Respecter la **règle de monotonie sur `gcSavedMemLimit`** :
     - Si `gcSavedMemLimit == math.MaxInt64` (aucune limite utilisateur configurée) : poser `debug.SetMemoryLimit(safeLimit)`.
     - Si `0 < gcSavedMemLimit < math.MaxInt64` (limite configurée par l'utilisateur/conteneur) : ne poser `safeLimit` que si `safeLimit > gcSavedMemLimit` est faux — c'est-à-dire **ne jamais relever une limite utilisateur stricte** (`safeLimit > gcSavedMemLimit` → garder `gcSavedMemLimit`), et ne jamais abaisser `gcSavedMemLimit` sous `safeLimit` non plus (si `gcSavedMemLimit > safeLimit` → garder `gcSavedMemLimit`, donc conserver intact le plafond utilisateur déjà suffisant ou contraignant !).
  4. Remplacer `runtime.ReadMemStats` par `runtime/metrics.Read` sans STW sur `/memory/classes/heap/objects:bytes`, `/memory/classes/total:bytes` et `/gc/cycles/total:gc-cycles`, **conditionné à** `gc.logger.Enabled(context.Background(), slog.LevelDebug)` (0 coût quand `--log-level=off`, tout en émettant `gc_cycles` exact dès que `--log-level=debug` ou en test unitaire).
  5. Dans `End()`, conserver la restauration refcountée `GOGC`/`GOMEMLIMIT` (`ADR-0005`), mais n'exécuter `runtime.GC()` que lorsque `gc.mode == GCModeAggressive` (`D5`).
- **Tests TDD / garde** : vérifier monotonie de `GOMEMLIMIT` (limite utilisateur `64 MiB` respectée, limite absente bornée par `2*EstimateMemoryUsage(10M)`), concurrence panic-safe sous `-race`, et zéro appel à `runtime.ReadMemStats`.
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/fibonacci/memory/`.
- **Commit** : `perf(memory): fix GOMEMLIMIT OOM floor, use non-STW metrics and avoid destructive GC purge (PERF-01)`.

#### `PERF-02` — Dimensionnement `BumpAllocator`, barrière `PreWarmPools` et 0-échappement FFT (`REQ-PERF-04`, `REQ-PERF-07` / `ANOM-01`, `02`, `04`, `05`, `10`)
- **Agent** : `neo-bigfft` (`xhigh`) · **Fichiers exclusifs** : [`internal/bigfft/pool_warming.go`](internal/bigfft/pool_warming.go), [`internal/bigfft/memory_est.go`](internal/bigfft/memory_est.go), [`internal/bigfft/bump.go`](internal/bigfft/bump.go), [`internal/bigfft/fft_recursion.go`](internal/bigfft/fft_recursion.go), [`internal/bigfft/fft_poly.go`](internal/bigfft/fft_poly.go) (appel `AllocUnsafe` dans `Transform` uniquement) + `*_test.go` associés `[MODIFY]`.
- **Actions exactes** :
  1. `pool_warming.go` : remplacer `poolsWarmed.CompareAndSwap` par un `sync.Mutex` + `warmedMaxN uint64` afin que les goroutines concurrentes attendent la fin du pré-chauffage avant de lire le tas et qu'un calcul ultérieur à `n > warmedMaxN` réchauffe les classes manquantes de façon monotone.
  2. `memory_est.go` : dans `EstimateMemoryNeeds`, utiliser `k, m := GetFFTParams(2*wordLen + 2)` et `nWords := valueSize(k, m, 2)` ; fixer `MaxFermatSize = nWords + 1`, `MaxNatSliceSize = 1 << k`, `MaxFermatSliceSize = 1 << k`, `MaxWordSliceSize = (nWords + 1) << k` (élimine la sur-allocation `fermatPools[7]` de 24–96 Mio).
  3. `bump.go` :
     - Dans `EstimateBumpCapacity(wordLen)`, utiliser `k, m := GetFFTParams(wordLen + 2)` (supporte `k = 16`, supprime la troncature à `15`) et `nWords := valueSize(k, m, 2)`, puis calculer en arithmétique sûre vis-à-vis des débordements 32 bits :
       `stepCap := 2 * ((1 << k) + 2) * (nWords + 1)` et `mulCap := (2*(1<<k) + 7)*(nWords + 1) + 8*nWords`, retourner `max(stepCap, mulCap) + 64`.
     - Ajouter `(ba *BumpAllocator) AllocUnsafe(n int) []big.Word` (sans `clear`, documentant que l'appelant doit remplir les indices `[0:written]` et appeler `clear(slice[written:])` sur la queue).
     - Pooliser les descripteurs `[]fermat` dans `allocFermatSlice` via un `sync.Pool` dédié (`fermatSlicePool`) ou en réutilisant le buffer sans allouer de nouvelle closure par appel.
  4. `fft_poly.go` : utiliser `ba.AllocUnsafe` pour les vecteurs de `Transform` où les `len(p.A)` premiers coefficients sont immédiatement copiés et seule la queue `[len(p.A):]` est mise à zéro.
  5. `fft_recursion.go` : extraire `func reconstructRange(dst1, dst2 []fermat, lo, hi, omega2shift int, tmp, tmp2 fermat)` au niveau paquet et l'appeler directement sans closure `body` sur le chemin séquentiel et depuis les goroutines workers.
- **Tests TDD / garde** : test explicite vérifiant **0 repli tas (`BumpAllocator`)** pour `fftmulTo` et `executeDoublingStepFFT` jusqu'à $N = 10^8$ et `bits > 600 << 20`, test vérifiant `k = 16`, test `go build -gcflags="-m" ./internal/bigfft/` sans échappement de `reconstructRange` ni closure dans `executeReconstruction`.
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/bigfft/` et `GOOS=linux GOARCH=386 go vet ./internal/bigfft/`.
- **Commit** : `perf(bigfft): fix bump/memory estimators, pool warmup barrier and reconstructRange closure escape (PERF-02)`.

#### `PERF-03` — Métriques `digitalRoot` mod 9 et `lastNDigits` CRT en 0 allocation (`REQ-PERF-11` / `ANOM-12`)
- **Agent** : `neo-runtime` (`xhigh`) · **Fichiers exclusifs** : [`internal/metrics/indicators.go`](internal/metrics/indicators.go), `internal/metrics/*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. `digitalRoot(x)` : calculer sans aucune copie ni division multi-mots en réduisant directement `x.Bits()` modulo 9 : comme $2^{64} \equiv 4 \pmod 9$ et $2^{32} \equiv 4 \pmod 9$ (donc `baseMod9 == 4` sur architectures 32 et 64 bits !), itérer du mot de poids fort au mot de poids faible par `acc = (acc*4 + uint64(w)%9) % 9` (avec accumulation en `uint64` avant modulo), puis retourner `0` si nul, `9` si divisible par `9`, sinon `acc`.
  2. `lastNDigits(x, digits)` : ajouter une voie rapide `O(len(x))` à **0 allocation** pour $1 \le \text{digits} \le 18$ ou `digits == 20` (ou jusqu'à $5^{27} < 2^{63}$) via la factorisation $10^d = 2^d \cdot 5^d$ et le théorème des restes chinois :
     - `r2 := uint64(x.Bits()[0]) & ((uint64(1) << d) - 1)` (attention si `bits.UintSize == 32` : combiner `Bits()[0]` et `Bits()[1]`) ;
     - `r5` par évaluation de Horner des mots `x.Bits()` modulo $5^d$ via `bits.Mul64` / `bits.Div64` ;
     - recombinaison CRT exacte `mod 2^d` et `mod 5^d` en `uint64` (avec repli sur le chemin `big.Int` pour `d > 19` si nécessaire, ou sur une paire `(uint64 hi, uint64 lo)` pour `d == 20` où $10^{20} \approx 2^{66{,}4}$ dépasse `uint64` — donc pour `digits == 20` combiner `x mod 5^20` (`< 2^47` !) et `x mod 2^20` avec multiplication sur 128 bits `(hi, lo)` et formatage direct en 20 chiffres sans aucune division multi-mots sur `x` !).
- **Tests TDD / garde** : test comparatif contre `new(big.Int).Mod(..., 10^20)` et ancienne formule sur $F(0), F(1), F(93), F(10^6), 10^{20}-1, 10^{20}, 10^{20}+1$ ; assertion `testing.AllocsPerRun == 0` sur `digitalRoot` et `lastNDigits`.
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/metrics/` et `GOOS=linux GOARCH=386 go test ./internal/metrics/`.
- **Commit** : `perf(metrics): compute digital root mod 9 and trailing 20 digits via CRT with zero allocations (PERF-03)`.

#### `GATE-V1` — Barrière de validation Vague 1 (Séquentielle au repos)
- **Agent** : `neo-benchgate` (`xhigh`)
- **Commandes** :
  1. Intégration séquentielle (en Mode B) des 3 commits `PERF-01`, `PERF-02`, `PERF-03` sur `perf/audit-2026-12`.
  2. `bash scripts/check.sh`
  3. `go test -tags purego -count=1 ./internal/bigfft/`
  4. `GOOS=linux GOARCH=386 go vet ./...`
  5. `go build -gcflags="-m" ./internal/bigfft/ 2>&1 | grep -E "reconstructRange|executeReconstruction"` (attendu : aucun échappement de fermeture dans `executeReconstruction`).
  6. Smoke CLI : `go build -o "$TMP_DIR/fibcalc" ./cmd/fibcalc && "$TMP_DIR/fibcalc" -n 10000000 -algo all -log-level debug` → vérifier `gc_cycles=0` pour les 3 calculateurs (et à `-n 50000000 -algo all -log-level debug` si le runner dispose de suffisamment de RAM).

---

### Vague 2 — Noyau Bas-Niveau `bigfft`, Seuils Statiques & TUI sans STW

> **Ordonnancement** : En Mode A (`inherit`), exécuter `PERF-04` (`bigfft`) $\parallel$ `PERF-05` (`config`, sans import vers `bigfft`), puis `PERF-06` (`tui/commands.go`). En Mode B (`worktree`), les trois tâches tournent en parallèle.

#### `PERF-04` — Primitives `//go:noescape`, `Shift`/`invTransform` sur place, `maphash`, et moteur décimal `bigfft` (`REQ-PERF-05`, `REQ-PERF-06` cache, `REQ-PERF-08` noyau)
- **Agent** : `neo-bigfft` (`xhigh`) · **Fichiers exclusifs** : [`internal/bigfft/arith_decl.go`](internal/bigfft/arith_decl.go), [`internal/bigfft/arith_purego.go`](internal/bigfft/arith_purego.go), [`internal/bigfft/fermat.go`](internal/bigfft/fermat.go), [`internal/bigfft/fft_recursion.go`](internal/bigfft/fft_recursion.go), [`internal/bigfft/fft_poly.go`](internal/bigfft/fft_poly.go), [`internal/bigfft/fft_cache.go`](internal/bigfft/fft_cache.go), `internal/bigfft/decimal.go` `[NEW]`, `internal/bigfft/decimal_test.go` `[NEW]` + `*_test.go` existants.
- **Actions exactes** :
  1. `arith_decl.go` & `arith_purego.go` : ajouter `//go:noescape` sur toutes les fonctions `//go:linkname` d'`arith_decl.go` ; exposer `shlVU` / `shrVU` (ou `lshVU`/`rshVU` selon les symboles effectifs de `math/big` en Go 1.26.1) et leur miroir pur Go dans `arith_purego.go` (`ADR-0014 D2`).
  2. `fermat.go` & `fft_recursion.go` :
     - Dans `reconstructRange`, court-circuiter `i == 0` : `copy(t1, dst2[0])` sans appel à `ShiftHalf`/`Shift`/`norm`.
     - Dans `fermat.Shift(x, k)`, court-circuiter `k == 0` (`copy(z, x); z.norm()`) et `kb == 0` (jamais d'appel `shlVU(z, z, 0)`). Remplacer les boucles manuelles `z[i] = 0` par `clear(...)`.
     - Dans `basicSqr`, accumuler les termes diagonaux $x_i^2$ par `bits.Add` en une seule passe avec retenue propagée au lieu de deux `addVW` par mot.
     - Dans `PolValues.mul` et `PolValues.sqr`, réduire directement dans le tampon de destination ou allouer `2n+2` de capacité dans le scratch pour supprimer les `copy(r.Values[i], z)` redondants.
  3. `fft_poly.go` (`(*PolValues).invTransform`) : remplacer l'allocation d'un tampon `u` et la boucle séquentielle `u.Shift(p[i], -int(k)); copy(p[i], u)` par une division **sur place** par $2^k$ ($k < 64$) sur chaque résidu `x = p[i]` : isoler `rem := x[0] & ((1<<k) - 1)`, décaler à droite de `k` bits en propageant `x[n]` dans `x[n-1]`, puis ajuster le poids fort grâce à $1 \equiv -2^{nW} \pmod{2^{nW}+1}$ via emprunt/retenue sur `x[n-1]` et `x.norm()`. Paralléliser sur `getSemaphore()` par tranches lorsque $K \cdot (n+1) \ge \text{reconstructionMinParallelWords}$.
  4. `fft_cache.go` : remplacer le hachage FNV-1a octet-par-octet (`writeUint64` à 4,69 s dans `default.pgo`) par `hash/maphash` (`maphash.MakeSeed()` global ou champ déterministe de cache pour préserver `TestComputeCacheKeyMatchesPolyKey`, opérant directement par tranches de mots 64 bits).
  5. `internal/bigfft/decimal.go` `[NEW]` :
     - `FormatDecimalFast(x *big.Int) string` : pour $x \le 10^{19}$ ou `len(x.Bits()) <= 50_000`, déléguer à `x.Text(10)` ; au-delà, précalculer les puissances $10^{19 \cdot 2^j}$ par `Sqr` (`bigfft.Mul`/`big.Int`), effectuer le découpage diviser-pour-régner parallèle via `getSemaphore()` (acquisition non bloquante !) et `QuoRem`, puis formater chaque feuille de base en parallèle sans sur-allouer les zéros de remplissage.
     - `FormatScientific128(x *big.Int) (numDigits int, sci string, ok bool)` : extraire les 128 bits de poids fort via `shift := x.BitLen() - 128`, calculer $\lfloor \log_{10}(x) \rfloor + 1$ et les 7 chiffres arrondis demi-pair en $O(1)$ (`< 5 µs`) tout en vérifiant analytiquement que l'intervalle d'erreur $\Delta < 2^{-100}$ ne contient aucune puissance de 10 ni aucun seuil d'ex-æquo `...5000...` ; retourner `ok = false` dans le cas douteux afin que l'appelant bascule sur `FormatDecimalFast`.
- **Tests TDD / garde** : `go test -tags purego ./internal/bigfft/`, `FuzzMul`, `FuzzSqr`, tests `FormatDecimalFast(x) == x.String()` sur cas limites + grand $F(10^7)$, tests `FormatScientific128` incluant frontières $10^k - 1$, $10^k$, et cas demi-pairs `9999995 * 10^k`.
- **Commit** : `perf(bigfft): add noescape directives, in-place invTransform, maphash cache and parallel decimal formatter (PERF-04)`.

#### `PERF-05` — Recalibrage des seuils heuristiques statiques (`REQ-PERF-10` / `ANOM-07`)
- **Agent** : `neo-runtime` (`xhigh`) · **Fichiers exclusifs** : [`internal/config/thresholds.go`](internal/config/thresholds.go), [`internal/config/thresholds_test.go`](internal/config/thresholds_test.go) `[MODIFY]`.
- **Actions exactes** :
  1. Aligner `parallelThresholdFromCPUCount` et `estimateParallelThresholdForHeuristic` sur les mesures de [`docs/CALIBRATION.md`](docs/CALIBRATION.md) : `numCPU <= 1 → 0`, `numCPU <= 16 → 16384`, `numCPU > 16 → 24576` (ou `32768`, cohérent avec `thresholds_test.go`).
  2. Aligner `estimateStrassenThresholdForHeuristic` sur le vrai point de croisement mesuré (~`1 024` bits) : `1024` bits dès `numCPU >= 4`, sinon `2048` bits (au lieu de `224`–`256` bits).
  3. Mettre à jour et renforcer les assertions dans `thresholds_test.go`.
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/config/`.
- **Commit** : `perf(config): align heuristic parallel and Strassen thresholds with calibration evidence (PERF-05)`.

#### `PERF-06` — Suppression des pauses STW périodiques dans le TUI (`REQ-PERF-03` / `ANOM-12`)
- **Agent** : `neo-runtime` (`xhigh`) · **Fichiers exclusifs** : [`internal/tui/commands.go`](internal/tui/commands.go), `internal/tui/commands_test.go` `[MODIFY]`.
- **Actions exactes** : remplacer l'appel à `runtime.ReadMemStats(&ms)` dans `sampleMemStatsCmd()` (toutes les 500 ms pendant un calcul) par `runtime/metrics.Read` (`/memory/classes/heap/objects:bytes` et/ou `/memory/classes/total:bytes`) sans pause *Stop-The-World*, tout en gardant intact le contrat des messages Bubble Tea consommés par la vue TUI.
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/tui/`.
- **Commit** : `perf(tui): sample heap metrics via non-STW runtime/metrics instead of ReadMemStats (PERF-06)`.

#### `GATE-V2` — Barrière de validation Vague 2 (Séquentielle au repos)
- **Agent** : `neo-benchgate` (`xhigh`)
- **Commandes** :
  1. `bash scripts/check.sh`
  2. `go test -tags purego -count=1 ./internal/bigfft/`
  3. `GOOS=linux GOARCH=386 go build ./... && GOOS=linux GOARCH=386 go vet ./... && GOOS=linux GOARCH=arm go build ./... && GOOS=linux GOARCH=arm64 go build ./...`
  4. Mesure ABBA `benchstat` intermédiaire contre `$BASE_DIR/base-v0.txt` (sur `FastDoubling|MatrixExp|FFTBased` à `100K`, `1M`, `10M`).

---

### Vague 3 — Noyau `internal/fibonacci`, Arène, Boucle de Doublement, Duel Takahashi, Matrice & Modes Spécialisés

> **Ordonnancement** : En Mode A (`inherit`), toute la Vague 3 tourne en série sur `internal/fibonacci` (`PERF-07 → PERF-08 → GATE-V3a → PERF-09 → PERF-10 → PERF-11 → GATE-V3b`). En Mode B (`worktree`), `PERF-10` (`matrix_*`) et `PERF-11` (`calculator.go`, `modular.go`, `calculator_gmp.go`) tournent en parallèle dès que `PERF-09` est clôturé.

#### `PERF-07` — Arène `2×` par slot, parité `FFTBasedCalculator`, pré-chauffage paresseux et nil-observer (`REQ-PERF-04`, `REQ-PERF-07`, `REQ-PERF-11` / `ANOM-03`, `05`, `11`, `12`)
- **Agent** : `neo-fibonacci` (`xhigh`) · **Fichiers exclusifs** : [`internal/fibonacci/fastdoubling.go`](internal/fibonacci/fastdoubling.go), [`internal/fibonacci/fft_based.go`](internal/fibonacci/fft_based.go), [`internal/fibonacci/fft.go`](internal/fibonacci/fft.go), [`internal/fibonacci/calculator.go`](internal/fibonacci/calculator.go) + `*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. `fastdoubling.go` (`prepareStateForN`) : répartir les `10 * wordsNeeded` mots de `CalculationArena` en **`2 * wordsNeeded` mots par slot** (`FK`, `FK1`, `T1`, `T2`, `T3` : $5 \times 2 = 10 \cdot \text{wordsNeeded}$ exactement, conforme `ADR-0009 R4`), éliminant les réallocations tas de `(*Poly).IntTo` à la dernière étape.
  2. `fft_based.go` : doter `FFTBasedCalculator` d'un slot `cachedState atomic.Pointer[CalculationState]` (partageant une aide commune `acquireStateForN` / `releaseStateWithResult` avec `FastDoublingCalculator` sans duplication) et activer `useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0`.
  3. `calculator.go` & `fft.go` : retirer `bigfft.EnsurePoolsWarmed(n)` de `FibCalculator.CalculateWithObservers` ; l'appeler paresseusement uniquement à l'entrée effective des chemins `bigfft` (`executeDoublingStepFFT` et `smartMultiply`/`smartSquare` quand le seuil FFT est franchi). Dans `Calculate(...)`, si `progressChan == nil`, appeler directement `CalculateWithObservers(ctx, nil, calcIndex, n, opts)` sans allouer `progress.NewProgressSubject()`.
- **Tests TDD / garde** : vérifier `FastDoubling/10M` < 300 allocs/op hors premier appel, `GMPCalculator/1M` < 300 Kio dès l'appel 1, `FastDoubling/100K` < 150 Kio dès l'appel 1, et 2 appels consécutifs sans aliasing d'arène (`TestStateBump_PinnedAcrossCachedCalls`).
- **Commit** : `perf(fibonacci): size arena slots evenly, parallelize FFTBased, lazy-warm FFT pools and skip unused progress subject (PERF-07)`.

#### `PERF-08` — Spécialisation du dernier bit (`1M` / `2S`), préfixe `uint64` et extrémités matricielles (`REQ-PERF-01`)
- **Agent** : `neo-fibonacci` (`xhigh`) · **Fichiers exclusifs** : [`internal/fibonacci/doubling_framework.go`](internal/fibonacci/doubling_framework.go), [`internal/fibonacci/strategy.go`](internal/fibonacci/strategy.go), [`internal/fibonacci/fft.go`](internal/fibonacci/fft.go), [`internal/fibonacci/matrix_framework.go`](internal/fibonacci/matrix_framework.go) + `*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. Préfixe `uint64` dans `DoublingFramework.ExecuteDoublingLoop` : tant que l'indice courant $k \le 92$ ($F(k+1) < 2^{64}$), consommer les bits de poids fort en registres `uint64` purs (`fk, fk1` sur pile, 0 allocation `big.Int`, 0 appel `BitLen()` ou `Strategy`), puis charger `s.FK`/`s.FK1` une fois avant la boucle `big.Int`.
  2. Court-circuit du dernier bit (`i == 0`) dans `ExecuteDoublingLoop` via `ExecuteFinalStep(ctx, s, nOdd, opts, shouldParallel)` sur `DoublingStrategy` :
     - Si `n&1 == 0` ($n = 2k$) : `T1 = 2*FK1 - FK` puis **1 seule multiplication** `FK = strategy.Multiply(s.T3, s.FK, s.T1, ...)` (`executeFinalDoublingEvenFFT` : 3 transformées + 1 produit point à point au lieu de 5 + 3).
     - Si `n&1 == 1` ($n = 2k+1$) : **2 carrés uniquement** `T1 = FK1^2`, `T2 = FK^2`, puis `FK = T1 + T2` (`executeFinalDoublingOddFFT` : 4 transformées + 2 carrés point à point, économisant `FK * FK1`).
  3. Extrémités de `MatrixFramework.ExecuteMatrixLoop` :
     - Au premier bit à `1` de `n - 1`, affecter `res = p` directement par copie/échange au lieu de multiplier par la matrice identité $I$ (économise 7 à 8 produits).
     - Au dernier bit (`i == numBits - 1`), ne calculer que l'élément retourné `res.a = res.a*p.a + res.b*p.c` via **2 multiplications** au lieu d'un produit matriciel 2×2 complet.
- **Tests TDD / garde** : couverture 100 % sur pairs/impairs jusqu'aux frontières $n = 0, 1, 2, 92, 93, 94, 10^6, 10^6+1, 1.5\cdot 10^6, 1.5\cdot 10^6+1$, `TestFibonacciGolden`, `TestCassinisIdentity_PropertyBased`, `FuzzFastDoublingConsistency`.
- **Commit** : `perf(fibonacci): add uint64 prefix, specialize final doubling step and optimize matrix loop endpoints (PERF-08)`.

#### `GATE-V3a` — Baseline intermédiaire post-`REQ-PERF-01` (Séquentielle au repos)
- **Agent** : `neo-benchgate` (`xhigh`)
- **Action** : Exécuter `go test -race -shuffle=on -count=1 ./internal/fibonacci/` et capturer l'état de référence pré-Takahashi `$TMP_DIR/after-perf08.txt` (`-count=10`, multi-cœurs et `GOMAXPROCS=1` à `100K`, `1M`, `10M`).

#### `PERF-09` — Duel A/B de la récurrence de Takahashi en 2 carrés (`REQ-PERF-02`, Règle `D2`)
- **Agents** : `neo-fibonacci` (`xhigh`, implémentation expérimentale propre) puis `neo-benchgate` (`xhigh`, arbitrage ABBA au repos) · **Fichiers exclusifs** : `internal/fibonacci/{doubling_framework.go,strategy.go,fft.go}`, `docs/audits/bench-takahashi-2026-12.txt` `[NEW]`.
- **Actions exactes** :
  1. Implémenter l'invariant $(a, c) = (F(k), F(k-1))$ depuis la sortie du préfixe `uint64` : pour chaque bit intérieur $i \ge 1$, **2 carrés uniquement** (`sa = a^2`, `sc = c^2`), $F(2k-1) = sa + sc$, $F(2k+1) = 4\,sa - sc + 2(-1)^k$, $F(2k) = F(2k+1) - F(2k-1)$ (signe connu en $O(1)$ via bit précédent), et au bit `i == 0` **1 seul produit** ($a(a+2c)$ si pair, $(2a-c)(2a+c)+2(-1)^k$ si impair).
  2. Vérifier tous les tests d'exactitude et de propriété.
  3. Confier à `neo-benchgate` le duel `benchstat` ABBA double ordre (`-count=10`, `GOMAXPROCS=1` et multi-cœurs, paliers `100K`, `1M`, `10M`, `100M`) contre `PERF-08` et archiver le rapport complet dans `docs/audits/bench-takahashi-2026-12.txt`.
  4. Appliquer strictement la décision pré-arbitrée **D2** : conserver partout (a), hybride au-dessus de `FFTThreshold` / 1-thread (b), ou reverter le prototype et documenter le rejet empirique (c).
- **Commit** : `perf(fibonacci): evaluate and <adopt|hybridize|document rejection of> Takahashi 2-squaring recurrence (PERF-09)`.

#### `PERF-10` — Refonte performance du chemin matriciel (`REQ-PERF-06` / `ANOM-08`)
- **Agent** : `neo-fibonacci` (`xhigh`) · **Fichiers exclusifs** : [`internal/fibonacci/matrix_ops.go`](internal/fibonacci/matrix_ops.go), [`internal/fibonacci/matrix_types.go`](internal/fibonacci/matrix_types.go), [`internal/fibonacci/matrix_framework.go`](internal/fibonacci/matrix_framework.go) + `*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. Introduire `shouldParallelizeMatrix(opts, maxBit)` appliquant la même garde `ParallelFFTThreshold` que `FastDoubling` (évite 4–7 FFT concurrentes entre `10M` et `50M`).
  2. Éliminer les 21 échappements tas dans `matrix_ops.go` en remplaçant les slices `[]multiplicationTask` / `[]squaringTask` allouées avec adresses locales par des tableaux fixes de taille bornée / champs pré-alloués sur `matrixState` tout en conservant strictement les signatures `executeTasks` et `executeMixedTasks` d'`ADR-0008 R2`.
  3. Exploiter les invariants algébriques sur matrices de Fibonacci :
     - Dans `multiplyMatrixStrassen`, sauter la tâche `P1` si `s2.Sign() == 0` (`p1.SetInt64(0)`, 7 → 6 produits).
     - Dans `squareSymmetricMatrix`, lorsque la matrice satisfait $a - d = b$ (vérifié en $O(1)$ ou via flag `isFibMatrix` sur l'accumulateur de puissance de $Q$), déduire $b(a+d) = a^2 - d^2$ directement depuis les carrés déjà calculés (4 → 3 produits), tout en gardant intact le chemin général à 4 produits pour toute matrice symétrique arbitraire.
  4. Au-dessus de `FFTThreshold`, transformer localement une seule fois les opérandes partagés (`m1.a`, `m1.d`, `m2.d`, etc.) à la manière d'`executeDoublingStepFFT` (21 → 11–13 transformées sans pression sur le cache global).
- **Tests TDD / garde** : tests de non-échappement (`go build -gcflags="-m" ./internal/fibonacci/`), tests d'invariance Strassen & symétrique générale vs Fibonacci, `matrix_framework_test.go`, `fibonacci_strassen_test.go`, `calculator_equivalence_test.go`.
- **Commit** : `perf(matrix): eliminate task escapes, guard ParallelFFTThreshold, skip zero P1 and share FFT transforms (PERF-10)`.

#### `PERF-11` — Optimisations `calculateSmall`, `FastDoublingMod` et `GMPCalculator` (`REQ-PERF-11` / `ANOM-12`, `14`)
- **Agent** : `neo-fibonacci` (`xhigh`) · **Fichiers exclusifs** : [`internal/fibonacci/calculator.go`](internal/fibonacci/calculator.go), [`internal/fibonacci/modular.go`](internal/fibonacci/modular.go), [`internal/fibonacci/calculator_gmp.go`](internal/fibonacci/calculator_gmp.go) + `*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. `calculateSmall(n)` (`n <= 93`) dans `calculator.go` : remplacer la boucle `*big.Int.Add` par `a, b := uint64(0), uint64(1)` et un unique `new(big.Int).SetUint64(b)` (en maintenant la cohérence avec `cmd/generate-golden`).
  2. `modular.go` (`FastDoublingMod`) :
     - Voie rapide pure `uint64` (0 allocation via `bits.Mul64` / `bits.Div64`) lorsque $K \le 18$ ($10^K < 2^{60}$) ;
     - Sur le chemin `big.Int` : supprimer les divisions euclidiennes `Mod(..., m)` sur `2*fk1 - fk` et `fk + fk1` au profit d'additions/soustractions conditionnelles en $O(\log m)$, et permuter les pointeurs (`fk, fk1, t1 = t1, t2, fk`) au lieu de `Set()` ;
     - Pour $K > 50\,000$ chiffres, implémenter une réduction de Barrett via `bigfft.MulTo` afin de passer de $O(K^2)$ à $O(M(K)\log n)$.
  3. `calculator_gmp.go` : permuter les pointeurs `*gmp.Int`, convertir le résultat final sans allocation de chaîne big-endian `g.Bytes()` en extrayant directement les limbs vers `big.Int.SetBits` (compatible 32/64 bits via `unsafe.Sizeof` / type check), et évaluer par `benchstat` le gain d'une voie directe `C.mpz_fib_ui` lorsque $n$ tient dans `C.ulong` (et `ctx` n'exige pas d'interruption par bit, ou comparer et documenter sous `-tags gmp`).
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/fibonacci/` et `go test -tags gmp -race -shuffle=on -count=1 ./internal/fibonacci/` + `FuzzFastDoublingMod`.
- **Commit** : `perf(fibonacci): zero-alloc small/modular paths and limb-direct GMP result conversion (PERF-11)`.

#### `GATE-V3b` — Barrière de validation Vague 3 (Séquentielle au repos)
- **Agent** : `neo-benchgate` (`xhigh`)
- **Commandes** :
  1. `bash scripts/check.sh`
  2. `go test -tags gmp -race -shuffle=on -count=1 ./internal/fibonacci/` (si `libgmp` présent — vérifié présent sur cet hôte)
  3. `GOOS=linux GOARCH=386 go test ./internal/fibonacci/ && GOOS=linux GOARCH=386 go vet ./...`
  4. `go test -run='^$' -fuzz='^Fuzz(FastDoublingConsistency|FastDoublingMod|FFTBasedConsistency)$' -fuzztime=15s ./internal/fibonacci/`
  5. Comparatif `benchstat` ABBA Jalon 2/3a contre `$BASE_DIR/base-v0.txt` (cibles visées : `FastDoubling` −25 % à −45 %, `MatrixExp` −35 % à −60 %, `< 300 allocs/op` sur `FastDoubling/10M`).

---

### Vague 4 — Rendu CLI en $O(1)$ / `FormatDecimalFast`, Récursion FFT Fermat & Calibration Statistique

> **Ordonnancement** : En Mode A (`inherit`), exécuter dans l'ordre `PERF-13` (`bigfft`) → `PERF-14` (`calibration` + `constants.go`) → `PERF-12` (`fibonacci/decimal.go` + `orchestration` + `cli` + `app`). En Mode B (`worktree`), les trois tâches s'exécutent en parallèle.

#### `PERF-12` — Mode `--details` en $O(1)$, déduplication `-o` et pont `FormatDecimalFast` (`REQ-PERF-08` / `ANOM-06`)
- **Agent** : `neo-appcli` (`xhigh`) · **Fichiers exclusifs** : `internal/fibonacci/decimal.go` `[NEW]`, `internal/orchestration/decimal.go` `[NEW]`, [`internal/cli/display.go`](internal/cli/display.go), [`internal/app/calculate.go`](internal/app/calculate.go) + `*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. Exposer un pont minimal `FormatDecimal(x *big.Int) string` et `DecimalMetadata(x *big.Int) (numDigits int, sci string, ok bool)` depuis `internal/fibonacci/decimal.go` → `internal/orchestration/decimal.go` vers `internal/cli`, **sans modifier `allowedImports`** dans [`internal/arch_test.go`](internal/arch_test.go) (`D3`).
  2. Dans `cli.DisplayResult` et `displayDetailedAnalysis` : si `showValue == false` (`-d` seul, sans `-c`, sans `-v` et sans `-o`), calculer `numDigits` et `scientificNotation` en $O(1)$ via `orchestration.DecimalMetadata(res.Result)` (`FormatScientific128` de `PERF-04`) **sans jamais appeler `res.Result.String()`** (bascule automatique sur `orchestration.FormatDecimal` uniquement si `ok == false`).
  3. Dans `scientificNotation`, supprimer les allocations de tranche en opérant sur un tableau fixe `[7]byte` sur pile.
  4. Dans [`analyzeResultsWithOutput`](internal/app/calculate.go) et `cli.DisplayResult` / [`writeResult`](internal/cli/display.go), lorsque `-c`/`-v`/`-q` génère déjà la chaîne décimale via `FormatDecimal`, **transmettre cette chaîne** à `WriteResultToFile` pour éliminer le second encodage sous `-d -o` / `-c -o`, et porter le tampon de `bufio.NewWriterSize` à `256 << 10` (256 Kio) dans `writeResult` et `writeLastDigits`.
- **Tests TDD / garde** : `TestScientificNotation_MatchesBigFloat`, tests de non-régression goldens CLI et test vérifiant que `-d` sans `-c` ne déclenche aucune conversion complète à $N = 10^6$ / $10^7$.
- **Commit** : `perf(cli): compute --details in O(1), wire FormatDecimalFast and deduplicate -o conversion (PERF-12)`.

#### `PERF-13` — Récursion FFT négacyclique dans `fermat.Mul` et `fermat.Sqr` (`REQ-PERF-09`)
- **Agent** : `neo-bigfft` (`xhigh`) · **Fichiers exclusifs** : [`internal/bigfft/fermat.go`](internal/bigfft/fermat.go), [`internal/bigfft/fft_poly.go`](internal/bigfft/fft_poly.go) + `*_test.go` `[MODIFY]`.
- **Actions exactes** :
  1. Dans `fermat.Mul` et `fermat.Sqr`, au-delà d'un seuil `getFermatRecursiveFFTThreshold()` (dérivé de `getFFTThreshold()`, ex. $n > 1\,800$ mots), remplacer `big.Int.Mul` + `reduce(n)` (actuellement $\Theta(n^{\log_2 3})$ lorsque $k$ sature à 16) par une multiplication négacyclique directe modulo $2^{nW}+1$ de complexité $O(n \log n \log \log n)$.
  2. Sélectionner dynamiquement les sous-paramètres $(k', m')$ compatibles avec la divisibilité des racines primitives modulo $2^{n' W}+1$ où $k'$ divise $nW$, réutiliser `NTransform` / `InvNTransform` avec un `BumpAllocator` / pool, et n'acquérir de goroutines de `getSemaphore()` que par `select` **non bloquant** (zéro deadlock entre niveaux récursifs).
  3. Préserver sans exception la politique de panique `fermatPostConditionPanics` (`ADR-0002`).
- **Tests TDD / garde** : test unitaire abaissant le seuil récursif pour forcer la couverture sur petites entrées, validation croisée contre `math/big`, `go test -tags purego ./internal/bigfft/`, `FuzzMul` et `FuzzSqr` sous `-fuzztime=15s`.
- **Commit** : `perf(bigfft): add recursive negacyclic FFT in fermat.Mul and fermat.Sqr for O(n log n log log n) scaling (PERF-13)`.

#### `PERF-14` — Fiabilisation statistique de `--calibrate`, `Profile v5` et balayage `DefaultFFTThreshold` (`REQ-PERF-10` / `ANOM-07`, `13`)
- **Agent** : `neo-runtime` (`xhigh`) · **Fichiers exclusifs** : [`internal/calibration/calibration.go`](internal/calibration/calibration.go), [`internal/calibration/adaptive.go`](internal/calibration/adaptive.go), [`internal/calibration/profile.go`](internal/calibration/profile.go), [`internal/fibonacci/constants.go`](internal/fibonacci/constants.go) + `*_test.go` `[MODIFY]`, `docs/audits/bench-fft-threshold-2026-12.txt` `[NEW]`.
- **Actions exactes** :
  1. `profile.go` : incrémenter `CurrentProfileVersion` de `4` à `5` (`D6`).
  2. `calibration.go` (`runPassSequence`) & `adaptive.go` : exécuter un tir de chauffe avant la mesure, puis au moins **3 essais entrelacés et médiane** par candidat avec `NullProgressReporter` pendant la fenêtre chronométrée (pas d'I/O terminal concurrente) ; étendre `parallelThresholdsFor` jusqu'à `65 536` bits et `GenerateQuickStrassenThresholds` à `{768, 1024, 1536, 2048, 3072, 4096}` ; ne jamais inscrire `Confidence = 1.0` sur `OptimalFFTThreshold` ou `OptimalStrassenThreshold` lorsqu'ils proviennent d'une heuristique non mesurée.
  3. Balayage `DefaultFFTThreshold` (`180K`, `220K`, `260K`, `500K` bits) effectué par `neo-benchgate` en série via `benchstat` ABBA sur `100K`, `1M`, `10M` (`docs/audits/bench-fft-threshold-2026-12.txt`) et mise à jour justifiée dans [`constants.go`](internal/fibonacci/constants.go) si le gain à `1M` est prouvé ($\ge 5\,\%$, $p < 0{,}01$) sans régression ailleurs.
- **Vérification** : `go test -race -shuffle=on -count=1 ./internal/calibration/ ./internal/config/ ./internal/fibonacci/`.
- **Commit** : `perf(calibration): add warmup and median trials, widen Strassen grid, bump profile v5 and tune DefaultFFTThreshold (PERF-14)`.

#### `GATE-V4` — Barrière de validation Vague 4 (Séquentielle au repos)
- **Agent** : `neo-benchgate` (`xhigh`)
- **Commandes & vérifications** :
  1. `bash scripts/check.sh`
  2. `go test -tags purego ./internal/bigfft/` et `GOOS=linux GOARCH=386 go vet ./...`
  3. Chronométrage mural CLI (`N = 10M` `-d` sans `-c`, `-d -o`, `-q`, et `N = 100M` `-q` vs nu) : vérifier `-d` sans `-c` $< 0{,}18\text{ s}$ à `10M` et équivalence exacte `sha256sum` des fichiers `-o` générés par `FormatDecimalFast` vs `big.Int.String()`.
  4. `benchstat` ABBA de l'ensemble de la branche contre `$BASE_DIR/base-v0.txt`.

---

### Vague 5 — Régénération PGO, Baselines & Clôture `v5.1.0` (`PERF-15`, Séquentielle)

#### `PERF-15` — PGO `default.pgo`, durcissement `Makefile`, `ADR-0015` *Accepted*, documentation et revue critique finale (`REQ-PERF-12` / `ANOM-14` PGO)
- **Agents** : `neo-benchgate` (`xhigh`, mesures et revue adversariale) puis `neo-orchestrator` (`xhigh`, clôture documentaire et commit)
- **Fichiers exclusifs** : [`cmd/fibcalc/default.pgo`](cmd/fibcalc/default.pgo), [`Makefile`](Makefile), `docs/audits/bench-baseline.txt`, `docs/audits/bench-scale-2026-12.txt`, `docs/audits/mem-baseline-2026-12.txt`, `docs/audits/bench-gmp-2026-12.txt` (si `libgmp` présent), `docs/adr/0015-perf-audit-2026-12-decisions.md`, [`docs/audits/INDEX.md`](docs/audits/INDEX.md), [`docs/audits/HISTORY.md`](docs/audits/HISTORY.md), [`CHANGELOG.md`](CHANGELOG.md), [`README.md`](README.md), [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md), [`docs/CALIBRATION.md`](docs/CALIBRATION.md), `docs/algorithms/*.md`, [`plan.md`](plan.md) (§ 7).
- **Actions exactes** :
  1. **Métrologie PGO (`neo-benchgate`, au repos)** :
     - Mettre à jour `bench-baseline` dans [`Makefile`](Makefile) (`-benchtime=3x -count=8` après tir de chauffe non capturé, `D7`).
     - Exécuter `make pgo-profile` pour régénérer [`cmd/fibcalc/default.pgo`](cmd/fibcalc/default.pgo) et vérifier par `benchstat` que le binaire PGO ne régresse pas vs `-pgo=off`.
     - Produire `docs/audits/bench-baseline.txt`, `docs/audits/bench-scale-2026-12.txt`, `docs/audits/mem-baseline-2026-12.txt` (comparaison CLI nu vs `-d` vs `-q` vs `-o` et `--algo all -log-level debug`) et, si `libgmp` est disponible, `docs/audits/bench-gmp-2026-12.txt`.
  2. **Clôture ADR & Documentation bilingue conforme à [`CONTRIBUTING.md`](CONTRIBUTING.md) § 4 (`ADR-0013 D2`)** :
     - **En français** : `docs/adr/0015-perf-audit-2026-12-decisions.md` (*Accepted* avec résultats ABBA chiffrés et arbitrage `D2` effectif), [`docs/audits/HISTORY.md`](docs/audits/HISTORY.md), [`docs/audits/INDEX.md`](docs/audits/INDEX.md) (nouveaux artefacts), [`CHANGELOG.md`](CHANGELOG.md) (section `[5.1.0]` avec *Added*, *Changed*, *Fixed*, *Performance* et sous-section *Vérification*), [`README.md`](README.md) (chiffres mis à jour et datés, sourcés exclusivement sur `docs/audits/*.txt`).
     - **En anglais uniquement** : [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md), [`docs/CALIBRATION.md`](docs/CALIBRATION.md), et `docs/algorithms/{FAST_DOUBLING,FFT,MATRIX,BIGFFT,GMP}.md` (pas de mélange linguistique au sein d'un document).
     - Compléter le tableau § 7 du présent [`plan.md`](plan.md) avec tous les commits, résultats et verdicts.
  3. **Gate final complet et revue adversariale** :
     - Rejouer `bash scripts/check.sh`, `go test -tags purego ./internal/bigfft/`, `GOOS=linux GOARCH=386 go vet ./...`, `GOOS=linux GOARCH=arm go build ./...`, `GOOS=linux GOARCH=arm64 go build ./...`, `go test -v ./internal/`.
     - Faire exécuter par `neo-benchgate` une revue critique indépendante sur `git diff main...perf/audit-2026-12` (vérification de zéro secret, zéro fichier temporaire, zéro dérive linguistique, zéro arête d'import non attendue, cohérence chiffres ↔ artefacts).
     - Créer l'étiquette locale `git tag v5.1.0` et **S'ARRÊTER** (ne pas faire `git push`, ne pas fusionner dans `main`, remettre le rapport final prêt pour relecture humaine).
- **Commit** : `chore(release): regenerate PGO, refresh benchmarks and publish v5.1.0 audit closure (PERF-15)`.

---

## 5. Prompts Opérationnels Prêts à Copier-Coller

### 5.1 Prompt Maître de Lancement — `neo-orchestrator` (Gemini Neo `thinking: xhigh`)

````markdown
Tu es `neo-orchestrator` (modèle Gemini Neo, effort/thinking = Extra High / xhigh) et tu pilotes l'exécution complète et autonome de `FibGo/plan.md` depuis `/home/antigravity/agbruneau/Fibonacci/FibGo`, en suivant strictement `FibGo/audit.md` et `FibGo/CONTRIBUTING.md`.

RÈGLES ABSOLUES :
1. Respecte tous les invariants d'architecture : 47 arêtes exactes dans `internal/arch_test.go`, `TestAuditIdentifiersResolve`, pas de modification de `.golangci.yml` sauf justification critique, pas de `//nolint` gratuit, et respect intégral des ADR 0002, 0005, 0008, 0009, 0010, 0013, 0014 et 0015 (pré-arbitrées D1–D8).
2. Exécute d'abord `PERF-00` seul pour créer la branche `perf/audit-2026-12`, `docs/adr/0015-perf-audit-2026-12-decisions.md` (*Proposed*), mettre à jour `docs/audits/INDEX.md` et capturer la baseline initiale dans `TMP_DIR="$(mktemp -d)"`.
3. Détecte ton environnement d'orchestration :
   - Si tu es dans Antigravity (`/swarm` avec `workspace: "inherit"` ou `invoke_subagent`), respecte le **Mode A** de `FibGo/plan.md` § 1.3 (vagues strictement incomparables dans le DAG d'imports ; au plus 10 workers actifs simultanément ; tue les workers terminés avant d'ouvrir la vague suivante).
   - Si tu orchestres un harnais CLI local avec `git worktree` isolés depuis `HEAD` de `perf/audit-2026-12`, applique le **Mode B** (parallélisme maximal sur fichiers disjoints, puis `git merge --ff-only` ou cherry-pick séquentiel sur `perf/audit-2026-12`).
4. Pour chaque tâche `PERF-01` à `PERF-14`, instancie le worker Gemini Neo Extra High désigné avec son gabarit de brief (§ 5.2) ; ne relâche jamais la propriété exclusive de fichiers entre agents d'une même vague.
5. À chaque barrière (`GATE-V1`, `GATE-V2`, `GATE-V3a`, `GATE-V3b`, `GATE-V4`) et pour `PERF-09` / `PERF-14` / `PERF-15`, fais exécuter `neo-benchgate` (§ 5.3) **seul et en série sur machine au repos** — aucun autre agent ne doit tourner pendant une mesure `benchstat` ou PGO.
6. Mets à jour le tableau § 7 de `FibGo/plan.md` après chaque tâche validée.
7. En `PERF-15`, clôture `v5.1.0` localement (PGO, baselines, `ADR-0015` *Accepted*, docs FR/EN, gate complet, revue critique du diff par `neo-benchgate`), puis **STOPPE SANS FAIRE DE `git push` NI FUSIONNER `main`**, et présente le bilan vérifié au mainteneur.
````

### 5.2 Gabarit de Brief Worker (`neo-bigfft` / `neo-fibonacci` / `neo-runtime` / `neo-appcli`)

````markdown
Tu es `<ROLE>` (modèle Gemini Neo, raisonnement Extra High / xhigh) assigné à la tâche `<PERF-NN>` de `FibGo/plan.md`.

Contexte à lire en premier :
- `FibGo/audit.md` (sections concernant `<ANOM-XX>` et `<REQ-PERF-YY>`)
- `FibGo/plan.md` (tâche `<PERF-NN>` et décisions D1–D8)
- `FibGo/CONTRIBUTING.md` (§ Comments et § Language) et les ADR cités par `<PERF-NN>`

Périmètre strict de tes écritures :
- Tu as le droit exclusif de modifier/créer UNIQUEMENT les fichiers suivants : `<LISTE_FICHIERS>`
- INTERDIT de modifier `internal/arch_test.go`, `.golangci.yml`, `scripts/check.sh`, ou tout fichier hors de ta liste. Si un besoin imprévu touche un autre fichier, ARRÊTE-TOI et rapporte-le à `neo-orchestrator`.
- Tout fichier temporaire (sonde, log, binaire de test) doit aller dans `TMP_DIR="$(mktemp -d)"` hors du dépôt.

Protocole d'exécution :
1. Travaille en cycle TDD strict : écris ou complète d'abord les tests de contrat / cas limites / garde `AllocsPerRun` qui échouent ou figent l'invariant, puis implémente l'optimisation.
2. Vérifie manuellement avant de lancer les tests : absence d'overflow 32 bits (`bits.UintSize`), retenues/emprunts Fermat exacts, aucun aliasing mémoire entre appels consécutifs, commentaires Go en anglais expliquant le *pourquoi* (pas seulement le code `PERF-NN`).
3. Exécute les vérifications de paquet exigées par `<PERF-NN>` (avec `-race -shuffle=on -count=1`, et selon le cas `-tags purego`, `-tags gmp`, `GOARCH=386 go vet`, `-gcflags="-m"`). Ne conclus pas de duel `benchstat` global en parallèle d'autres workers : cela revient à `neo-benchgate`.
4. Livre un commit propre (`perf(<scope>): <description anglaise> (<PERF-NN>)`) ou prépare la branche worktree propre, supprime `$TMP_DIR`, et rends ton rapport exact (fichiers modifiés, commandes exécutées et sorties littérales, tout écart ou risque détecté).
````

### 5.3 Gabarit de Brief Métrologue & Vérificateur Adversarial — `neo-benchgate`

````markdown
Tu es `neo-benchgate` (modèle Gemini Neo, raisonnement Extra High / xhigh), vérificateur adversarial et métrologue unique de `FibGo/plan.md` pour `<GATE-VN | PERF-09 | PERF-14 | PERF-15>`.

CONTRAINTE D'ISOLATION : Vérifie qu'aucun autre worker ni build lourd ne tourne sur l'hôte avant toute mesure de latence ou PGO. Place toutes les sorties brutes temporaires dans `TMP_DIR="$(mktemp -d)"`.

Batterie de vérification :
1. Gate standard : `bash scripts/check.sh`
2. Variantes multi-cibles :
   `go test -tags purego -count=1 ./internal/bigfft/`
   `GOOS=linux GOARCH=386 go build ./... && GOOS=linux GOARCH=386 go vet ./...`
   `GOOS=linux GOARCH=arm go build ./... && GOOS=linux GOARCH=arm64 go build ./...`
3. Si demandé par la barrière :
   - Échappements : `go build -gcflags="-m" ./internal/bigfft/ ./internal/fibonacci/ 2>&1 | grep -E "executeReconstruction|reconstructRange|ExecuteDoublingLoop|matrix_ops"`
   - `-tags gmp` : `go test -tags gmp -race -shuffle=on -count=1 ./internal/fibonacci/`
   - CLI `GCController` / décimal : chronométrage mural et contrôle `gc_cycles=0` via `-log-level debug`, plus contrôle `sha256sum` de sortie décimale `-o` contre oracle.
4. Protocole `benchstat` ABBA double ordre (`ADR-0009 R4`, outil épinglé dans `scripts/tools.env`) :
   - Pré-chauffer hors capture (`-benchtime=1x` 1 passe), puis alterner l'ordre A-B-B-A (`-count=8` ou `-count=10` pour `REQ-PERF-02`) sur `BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)`.
   - Evaluer avec `BENCHSTAT_PKG="$(awk -F= '/^BENCHSTAT=/ {print $2}' scripts/tools.env)" && go run "$BENCHSTAT_PKG" "$A" "$B"`.
   - Critère de rejet immédiat : toute régression > 5 % confirmée ($p < 0{,}01$) dans les deux ordres. Pour `PERF-09` (`REQ-PERF-02`), appliquer littéralement la règle **D2** de `ADR-0015`.
5. Pour la revue finale (`PERF-15`), inspecte l'intégralité de `git diff main...perf/audit-2026-12` à l'aveugle : traque tout bug de concurrence, fuite de pool, règle de langue enfreinte (`CONTRIBUTING.md` § 4), chiffre sans source `docs/audits/*.txt` ou fichier résiduel dans le dépôt.
````

---

## 6. Matrice des Risques & Déclencheurs d'Arrêt (`Stop / Re-plan`)

| Risque identifié | Sévérité | Parade intégrée au plan | Déclencheur d'arrêt / ré-arbitrage (`neo-orchestrator`) |
|---|---|---|---|
| Contradiction d'invariant ou nouvelle arête dans [`arch_test.go`](internal/arch_test.go) | Haute | Couloir décimal `bigfft` → `fibonacci` → `orchestration` → `cli` et `EstimateMemoryUsage` interne à `memory` (`D3`) | Si une exigence impose une 48e arête ou casse le graphe historique, stopper et réviser le contrat avant code. |
| Divergence numérique ou erreur d'arrondi décimal dans `FormatScientific128` / `FormatDecimalFast` | Critique | Borne mathématique explicite $\Delta < 2^{-100}$ avec repli automatique sur conversion exacte ; tests croisés vs `big.Int.String()` et `big.Float` | Toute différence d'un seul caractère contre `x.String()` ou `%.6e` bloque la vague jusqu'à correction. |
| Aliasing mémoire sur `CalculationArena` ou `invTransform` sur place | Critique | Deep-copy préservée dans `ReleaseStateWithResult` ; test `TestStateBump_PinnedAcrossCachedCalls` et suite `-race -shuffle=on` | Tout échec sous `-shuffle=on`, `-race` ou sur 2 appels consécutifs du même calculateur. |
| Régression `GOARCH=386` / `arm` ou `-tags purego` | Haute | Validation systématique 32 bits + `purego` à chaque `GATE-VN` ; symétrie obligatoire `arith_decl.go` ↔ `arith_purego.go` | Échec d'un symbole `//go:linkname` sous Go 1.26+, overflow d'`int` 32 bits ou désaccord `-tags purego`. |
| Contention ou interblocage en récursion FFT `fermat.Mul`/`Sqr` (`PERF-13`) | Haute | Acquisition exclusivement non bloquante sur `getSemaphore()` (`select { ... default: ... }`) | Timeout ou deadlock détecté sous `-race` ou en exécution concurrente `--algo all`. |
| Bruit thermique faussant `PERF-09` ou `PERF-14` | Moyenne | Exécution exclusive au repos par `neo-benchgate`, tir de chauffe, ordre ABBA `-count=10` | Si A/B et B/A s'inversent sur un même hôte, ne pas conclure au gain : archiver comme neutre et appliquer **D2** / statu quo. |

---

## 7. Tableau de Suivi d'Exécution (`PERF-00` à `PERF-15`)

Légende : `☐` à faire · `⟳` en cours · `☑` validée et commitée · `⊘` écartée sur preuve (`benchstat` ABBA).

| ID | Vague | Exigences / Anomalies | Agent (`Gemini Neo xhigh`) | Statut | Commit | Vérification rejouée & Verdict `benchstat` |
|---|---|---|---|---|---|---|
| `PERF-00` | V0 | Cadrage (`D1`–`D8`) | `benchgate` | `☑` | `3542bb7` | Branche `perf/audit-2026-12`, `ADR-0015` *Proposed*, `INDEX.md` (`PERF-`/`ANOM-`), `scripts/check.sh` PASS (`94,1 %`), `base-v0.txt` (`18,28 ms` / `1,373 Mio` / `1 505` allocs) |
| `PERF-01` | V1 | `REQ-PERF-03` (`ANOM-01`) | `runtime` | `☑` | `9a778c8` | `gc_control` sans STW (`runtime/metrics`), plancher `GOMEMLIMIT` sûr, `runtime.GC()` limité à `aggressive` ; `-race` 99,4 %, `386` vet, `golangci-lint` 0 ; `GATE-V1` `gc_cycles=0` |
| `PERF-02` | V1 | `REQ-PERF-04`, `07` (`ANOM-01`, `02`, `04`, `05`, `10`) | `bigfft` | `☑` | `0600db8` | `EstimateBumpCapacity` (`k=16`), `AllocUnsafe`, pool `*[]fermat` SA6002, `reconstructRange` 0 escape (`-gcflags="-m"`), barrière `EnsurePoolsWarmed` ; `-race` 95,7 %, `purego`, `386` ; `GATE-V1` `allocs/op` `−66,61 %` (`10M` `−95,60 %`) |
| `PERF-03` | V1 | `REQ-PERF-11` (`ANOM-12`) | `metrics` | `☑` | `b347e29` | `digitalRoot` mod 9 (`wordBaseMod9`: `4` en 32b / `7` en 64b, 0 alloc) + `lastNDigits(20)` CRT (`0` alloc `big.Int`) ; `-race` 96,6 %, `386` test, `golangci-lint` 0 ; `GATE-V1` `sec/op` `−4,15 %`, `B/op` `−30,52 %` |
| `PERF-04` | V2 | `REQ-PERF-05`, `06`, `08` (`ANOM-06`, `08`, `09`, `10`) | `bigfft` | `☑` | `15109f7` | `//go:noescape`, `fermat` (`basicSqr`, `reduceTo`, `divByPow2`), `normalizeInvTransform` parallèle, `maphash` (`0` alloc), `decimal.go` (`FormatScientific128` `6,2 µs` @ 10M, `FormatDecimalFast` `497 ms` vs `1360 ms`) ; `GATE-V2` `sec/op` `−6,99 %` vs `base-v0` |
| `PERF-05` | V2 | `REQ-PERF-10` (`ANOM-07`) | `runtime` | `☑` | `fd3537d` | `config/thresholds.go` : parallélisme `0`/`16384`/`32768`, Strassen `1024`/`2048` ; `-race` 94,7 %, `386` vet, `golangci-lint` 0 ; `GATE-V2` PASS (`94,0 %`) |
| `PERF-06` | V2 | `REQ-PERF-03` (`ANOM-12` TUI) | `runtime-2` | `☑` | `e7be913` | `tui/commands.go` via `runtime/metrics` (garde AST sans `ReadMemStats`) ; `-race` 98,5 %, `386` build/vet, `golangci-lint` 0 ; `GATE-V2` `B/op` `−35,55 %`, `allocs/op` `−67,64 %` vs `base-v0` |
| `PERF-07` | V3 | `REQ-PERF-04`, `07`, `11` (`ANOM-03`, `05`, `11`, `12`) | `fibonacci-2` | `☑` | `61c9b95` | Slots arène `2x` (`0 B` dans `IntTo`), `stateCache` + parallélisme `FFTBased`, pré-chauffage paresseux (`100K` froid `<150 Kio`, `GMP/1M` `<300 Kio`), `ProgressSubject` sauté si `nil` ; `-race`, `-tags gmp`, `golangci-lint` 0 |
| `PERF-08` | V3 | `REQ-PERF-01` | `fibonacci-2` | `☑` | `3efd53a` | `advanceUint64Prefix` (`<=92/93`), `ExecuteFinalStep` (`1M`/`2S`), extrémités `MatrixFramework` (swap $O(1)$ + `res.a` en 2 produits) ; `-race`, `-tags gmp`, `386` test, `golangci-lint` 0 |
| `PERF-09` | V3 | `REQ-PERF-02` (Arbitrage `D2`) | `fibonacci-2` + `benchgate-3` | `☑` | `d375ece` | **Verdict `D2 = (a)` adopté partout** ([`bench-takahashi-2026-12.txt`](docs/audits/bench-takahashi-2026-12.txt)) : `FFTBased/10M-2` `−24,03 %` ($p=0{,}000$), `FastDoubling/10M-2` `−15,93 %` ($p=0{,}002$), `100M-2` `−23,76 %`/`−21,06 %`, `1M-2` `−7,61 %`, 1c geomean `−21,23 %`, 0 régression |
| `PERF-10` | V3 | `REQ-PERF-06` (`ANOM-08`) | `fibonacci-2` | `☑` | `af5569d` | `matrix_ops` 0 escape (`-gcflags="-m"`), `ParallelFFTThreshold`, Strassen `P1=0` (6 produits), symétrique `a−d=b` (3 carrés), `localFFTCache` ; `MatrixExp/10M` `−41,21 %` sec / `−95,48 %` allocs |
| `PERF-11` | V3 | `REQ-PERF-11` (`ANOM-12`, `14`) | `fibonacci-2` | `☑` | `3ce2fd6` | `calculateSmall` `uint64` (`159,6 ns`), `FastDoublingMod` 3 paliers (`uint64`/linéaire/Barrett `bigfft`), `GMPCalculator` Takahashi (`3,730 ms` @ 1M / `53,43 ms` @ 10M) ; `GATE-V3b` PASS (`93,3 %`, 3×15 s fuzz, `sec/op` `−47,29 %`, `B/op` `−77,16 %`, `allocs/op` `−83,18 %`) |
| `PERF-12` | V4 | `REQ-PERF-08` (`ANOM-06`) | `appcli` | `☑` | `d861483` | Pont décimal sans nouvelle arête (`47` arêtes intactes), `--details` en $O(1)$ (`0,092 s` @ 10M, `0,943 s` @ 100M), `-o` dédupliqué (`bufio` 256 Kio, parité SHA-256) ; `GATE-V4` PASS (`93,3 %`, `gc_cycles=0`, `sec/op` `−46,30 %`) |
| `PERF-13` | V4 | `REQ-PERF-09` | `bigfft-2` | `☑` | `74fed14` | Récursion FFT négacyclique `fermat.Mul`/`Sqr` en $O(n \log n \log \log n)$ (`1,81×` @ `n=2048` à `5,80×`/`6,10×` @ `n=16384`) ; `-race` 94,4 %, `purego`, `386` test, 2×15 s `FuzzMul`/`FuzzSqr` PASS |
| `PERF-14` | V4 | `REQ-PERF-10` (`ANOM-07`, `13`) | `runtime-3` + `benchgate-3` | `☑` | `1fdf8b2` | `Profile v5` (`D6`), `--calibrate` chauffe + 3 essais entrelacés par médiane + `Confidence=0.33`, grilles élargies, **`DefaultFFTThreshold = 220_000`** ([`bench-fft-threshold-2026-12.txt`](docs/audits/bench-fft-threshold-2026-12.txt) : `FastDoubling/1M` `−40,81 %` MC / `−25,92 %` 1c, `MatrixExp/10M` `−18,42 %`) |
| `PERF-15` | V5 | `REQ-PERF-12` (`ANOM-14` PGO) + Clôture `v5.1.0` | `benchgate-3` + `docs` | `☑` | *(commit de clôture)* | `default.pgo` (`411,16 s` / CLI `−3,02 %`), `bench-baseline.txt` (**`−50,49 %`** geomean `sec/op`, `−71,80 %` `B/op`, `−77,38 %` `allocs/op`), `bench-scale/mem/gmp-2026-12.txt`, `ADR-0015` *Accepted* + docs FR/EN ; gate final PASS (`bash scripts/check.sh` : 22 paquets `-race`, `-tags gmp`, `golangci-lint` 0, couverture **93,3 %**, `govulncheck` 0 ; `-tags purego` PASS ; `386`/`arm`/`arm64` PASS ; `47` arêtes exactes) |
