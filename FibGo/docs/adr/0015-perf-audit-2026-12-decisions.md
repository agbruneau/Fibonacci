# ADR-0015: Audit de performance 2026-12 (`FibGo v5.1.0`) — décisions D1 à D8

- **Status**: Proposed
- **Date**: 2026-12-04
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: [`audit.md`](../../audit.md) (`ANOM-01` à `ANOM-14`, `REQ-PERF-01` à `REQ-PERF-12`) et son plan d'exécution [`plan.md`](../../plan.md) (`PERF-00` à `PERF-15`). Base : `main` à `42fbb06`.

## Context

L'audit de performance et de profilage du 2026-12-04 sur `FibGo` (`42fbb06`) a mis en évidence 14 anomalies mesurées (`ANOM-01` à `ANOM-14`) regroupées en 12 exigences d'optimisation (`REQ-PERF-01` à `REQ-PERF-12`) :

- **Friction mémoire et GC** : conflit entre `PreWarmPools`, `GOMEMLIMIT` ($3 \times \text{Sys}$) et `runtime.ReadMemStats` dans `internal/fibonacci/memory/gc_control.go:110-170` déclenchant jusqu'à 209 cycles GC d'urgence sous `--algo all`, plus un `runtime.GC()` synchrone qui vide les `sync.Pool` de `bigfft` en fin de calcul (`ANOM-01`) ; sous-estimation d'un facteur $> 2$ dans `EstimateBumpCapacity` (`internal/bigfft/bump.go:209-244`) et divergence `k=15` vs `k=16` (`ANOM-02`) ; 50 % de `CalculationArena` inutilisés dans `prepareStateForN` (`internal/fibonacci/fastdoubling.go:325-359`) provoquant le débordement systématique de `(*Poly).IntTo` à la dernière étape (`ANOM-03`) ; échappement tas de la fermeture `body` dans `executeReconstruction` (`internal/bigfft/fft_recursion.go:246-258`, 91,5 % à 98,6 % des objets alloués, `ANOM-04`) ; pré-chauffage mal ciblé dans `EstimateMemoryNeeds` et déclenché hors FFT (`ANOM-05`).
- **Surcoûts algorithmiques et bas niveau** : dernière itération non spécialisée dans la boucle de doublement (`REQ-PERF-01`), absence d'arbitrage empirique sur la récurrence de Takahashi à 2 carrés (`REQ-PERF-02`), échappements tas et contention dans `matrix_ops.go` / `TransformCache` (`ANOM-08`), omissions `//go:noescape`, passes redondantes dans `fermat.Shift` et `invTransform` séquentiel (`ANOM-09`, `ANOM-10`), absence de `cachedState` et de parallélisme dans `FFTBasedCalculator` (`ANOM-11`), ainsi que la limite $\Theta(n^{\log_2 3})$ à un seul niveau FFT (`REQ-PERF-09`).
- **Interface CLI, calibration et métrologie** : conversion décimale complète sous `-d` sans `-c`, double encodage sous `-d -o` (`ANOM-06`), heuristiques matérielles inversées (`internal/config/thresholds.go`, `ANOM-07`), biais statistiques de `--calibrate` (`ANOM-13`), pauses STW périodiques dans le TUI et allocations dans `metrics` / `calculateSmall` (`ANOM-12`), et profil PGO `cmd/fibcalc/default.pgo` périmé (`ANOM-14`).

Huit décisions préalables (`D1` à `D8`) encadrent l'exécution autonome de la campagne `PERF-00` à `PERF-15` tout en préservant strictement les invariants des ADR antérieurs. Cet ADR est créé en statut *Proposed* lors de `PERF-00` et passera en *Accepted* lors de `PERF-15`, complété des mesures `benchstat` ABBA effectives.

## Decision

| # | Sujet d'architecture | Décision | Tâches impactées |
|---|---|---|---|
| **D1** | Gouvernance des identifiants [`internal/audit_ids_test.go`](../../internal/audit_ids_test.go) | Ajouter les préfixes `PERF-` et `ANOM-` dans [`docs/audits/INDEX.md`](../audits/INDEX.md) dès `PERF-00`, avec renvoi vers [`audit.md`](../../audit.md), [`plan.md`](../../plan.md) et `ADR-0015`, afin que `TestAuditIdentifiersResolve` reste vert en permanence. | `PERF-00` |
| **D2** | Arbitrage empirique `REQ-PERF-02` (boucle 2 carrés Takahashi) vs `REQ-PERF-01` (boucle 3 produits à pas final spécialisé) | Comparaison `benchstat` ABBA (`-count=10`, $N \in \{10^5, 10^6, 10^7, 10^8\}$, `GOMAXPROCS=1` et `GOMAXPROCS` natif) avec sortie archivée dans `docs/audits/bench-takahashi-2026-12.txt`. **Règle de décision déterministe** : **(a)** adopter partout si le gain sur la branche FFT est $\ge 3\,\%$ ($p < 0{,}01$) sans régression $> 3\,\%$ sous le seuil FFT ; **(b)** adopter en mode hybride (basculer vers les 2 carrés uniquement lorsque l'étape courante dépasse `FFTThreshold`, ou sur 1 thread) si la parallélisation à 3 voies gagne sous-FFT ; **(c)** rejeter le code Takahashi et conserver `PERF-08` seul si le gain net est $< 3\,\%$ ou neutre/perdant dans les deux ordres. | `PERF-09` |
| **D3** | Préservation stricte des 47 arêtes d'[`internal/arch_test.go`](../../internal/arch_test.go) (`ADR-0014 D4`) | Aucune nouvelle dépendance entre paquets : **(1)** `GCController` (`internal/fibonacci/memory/gc_control.go`) appelle `EstimateMemoryUsage(gc.n)` en interne dans `memory` (`NewGCController` conserve `n uint64`) ; **(2)** `FormatDecimalFast` / `FormatScientific128` sont implémentés dans `internal/bigfft/decimal.go` et relayés par `internal/fibonacci/decimal.go` → `internal/orchestration/decimal.go` → `internal/cli/display.go`. | `PERF-01`, `PERF-04`, `PERF-12` |
| **D4** | Dimensionnement de `CalculationArena` (`ADR-0009 R4`) | Conserver intact le budget global `10 * wordsNeeded` (`ADR-0009 R4`) en attribuant exactement **`2 * wordsNeeded`** à chacun des 5 slots (`FK`, `FK1`, `T1`, `T2`, `T3`) dans `prepareStateForN`. | `PERF-07` |
| **D5** | Politique `runtime.GC()` dans `GCController.End()` (`ADR-0005`) | Conserver `gcGlobalMu` / `gcActiveDepth` et la restauration inconditionnelle de `GOGC` et `GOMEMLIMIT` (`WithGC`), mais ne plus déclencher `runtime.GC()` synchrone en fin de calcul sauf si `gc.mode == GCModeAggressive`, afin de ne pas vider les 33 `sync.Pool` de `bigfft`. | `PERF-01` |
| **D6** | Invalidation des profils de calibration biaisés | Incrémenter `CurrentProfileVersion` de `4` à `5` dans `internal/calibration/profile.go` pour ignorer sans erreur les anciens profils générés sans chauffe ou à `Confidence = 1.0` fictive. | `PERF-05`, `PERF-14` |
| **D7** | Protocole de baseline et régénération PGO (`Makefile:245-266`) | Faire évoluer la cible `make bench-baseline` vers `-benchtime=3x -count=8` (avec passe de chauffe préalable non enregistrée) et régénérer `cmd/fibcalc/default.pgo` uniquement en `PERF-15` sur l'arbre finalisé. | `PERF-15` |
| **D8** | Version cible et frontière mainteneur | La série livre **`v5.1.0`** sans rupture d'option CLI, de variable d'environnement ni de code de sortie POSIX. Bien que le plan générique (`plan.md` § 2) prévoie par défaut un arrêt local sur `perf/audit-2026-12` avant intégration, **le mainteneur (utilisateur) a explicitement autorisé pour cette exécution** la séquence de clôture complète en fin de `PERF-15` (après validation intégrale de tous les gates et revue critique du diff) : **`commit all`**, **fusion en avance rapide (`git merge --ff-only`) dans `main`**, et **`git push origin main`**. | `PERF-15` |

## Consequences

### Positive

- Les 8 arbitrages d'architecture et de gouvernance sont figés avant la première modification de code, évitant toute dérive entre vagues et préservant les 47 arêtes d'`internal/arch_test.go` ainsi que les ADR `0002`, `0005`, `0008`, `0009`, `0010`, `0013` et `0014`.
- Le duel empirique `D2` (`REQ-PERF-02`) empêche d'introduire une complexité algorithmique sans preuve statistique `benchstat` ABBA.
- Le relèvement de `CurrentProfileVersion` (`D6`) élimine silencieusement les profils de calibration antérieurs biaisés sans casser les utilisateurs existants.
- Les préfixes `PERF-` et `ANOM-` sont résolubles dès le premier commit via `docs/audits/INDEX.md` (`D1`).

### Negative / Trade-offs

- L'exposition du moteur décimal (`D3`) introduit deux petits fichiers relais (`internal/fibonacci/decimal.go` et `internal/orchestration/decimal.go`) pour respecter strictement le graphe de dépendances existant.
- En mode `auto`, ne plus forcer `runtime.GC()` en sortie de `GCController.End()` (`D5`) conserve temporairement les tampons dans les `sync.Pool` jusqu'au prochain cycle GC naturel du runtime ; ce compromis est voulu pour la réutilisation inter-calculs (TUI, calibration, benchmarks) tandis que `GCModeAggressive` conserve la purge immédiate.
- L'autorisation explicite de fusion et de `git push origin main` sous `D8` impose un passage sans compromis de l'ensemble des gates (`scripts/check.sh`, `-tags purego`, `-tags gmp`, cross-builds 32/64 bits, revue critique du diff) avant l'intégration finale.

### Risks and Mitigations

- **Divergence numérique ou d'arrondi** (`FormatScientific128` / `FormatDecimalFast`, récursion FFT `fermat.Mul`/`Sqr`) : garde analytique $\Delta < 2^{-100}$ avec repli exact, tests croisés contre `math/big` et fuzzing systématique.
- **Aliasing mémoire sur `CalculationArena` ou `invTransform` sur place** : deep-copy maintenue dans `ReleaseStateWithResult`, tests multi-appels consécutifs, `-race -shuffle=on`.
- **Régression 32 bits (`GOARCH=386`, `arm`) ou `-tags purego`** : réplication systématique `arith_decl.go` ↔ `arith_purego.go` (`ADR-0014 D2`) et validation multi-cibles à chaque barrière `GATE-VN`.
- **Bruit de mesure sur `D2` (`PERF-09`) ou `DefaultFFTThreshold` (`PERF-14`)** : mesures exclusivement en série au repos, tir de chauffe préalable, protocole `benchstat` ABBA double ordre (`ADR-0009 R4`).

## Alternatives Considered

- **D2, adopter Takahashi sans duel ABBA** — rejeté : sous le seuil FFT, le parallélisme à 3 voies peut surclasser la boucle à 2 carrés séquentiels ; seule une mesure ABBA décide entre adoption globale, hybride ou rejet.
- **D3, ajouter une 48e arête directe `cli → bigfft` ou `memory → bigfft`** — rejeté : violerait la liste blanche figée par `ADR-0014 D4` et le cloisonnement en couches du module.
- **D4, augmenter encore le budget global de `CalculationArena` au-delà de `10 * wordsNeeded`** — rejeté : 50 % du tampon existant était déjà alloué mais inexploité ; répartir `2 * wordsNeeded` sur chacun des 5 slots supprime le débordement sans augmenter l'empreinte mémoire.
- **D5, supprimer `GCController` entièrement** — rejeté : `GCController` reste utile pour éviter les cycles GC pendant les calculs longs une fois le plancher `GOMEMLIMIT` corrigé et `ReadMemStats` remplacé par `runtime/metrics`.

## References

- PRD d'audit : [`audit.md`](../../audit.md)
- Plan d'exécution : [`plan.md`](../../plan.md)
- Index des identifiants : [`docs/audits/INDEX.md`](../audits/INDEX.md)
- Implementation file(s) : `internal/fibonacci/memory/gc_control.go`, `internal/bigfft/`, `internal/fibonacci/`, `internal/metrics/indicators.go`, `internal/config/thresholds.go`, `internal/tui/commands.go`, `internal/calibration/`, `internal/orchestration/decimal.go`, `internal/cli/display.go`, `internal/app/calculate.go`, `Makefile`, `cmd/fibcalc/default.pgo`
- Test(s) : `internal/arch_test.go`, `internal/audit_ids_test.go`, suites `*_test.go` des paquets ci-dessus
- Related ADR(s) : [ADR-0002](0002-recover-strategy.md), [ADR-0005](0005-gc-control-concurrent.md), [ADR-0008](0008-audit-2026-06-rejected-candidates.md), [ADR-0009](0009-audit-2026-07-cleanup-and-rejected-fib05.md), [ADR-0010](0010-audit-2026-09-decisions.md), [ADR-0013](0013-evaluation-2026-09-decisions.md), [ADR-0014](0014-suivi-2026-10-decisions.md)
