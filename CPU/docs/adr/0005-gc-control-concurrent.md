# ADR-0005: Contrôle GC concurrency-safe (refcount package-level)

- **Status**: Accepted *(affiné par [ADR-0015](0015-perf-audit-2026-12-decisions.md) D5, [ADR-0016](0016-audit-2026-12-08-scale-10b-decisions.md) D2 et porté en `v6.0.0` dans `internal/fib/gc_control.go` par [ADR-0019](0019-native-uint64-stateless-rewrite.md) D3)*
- **Date**: 2026-05-28
- **Context source**: audit mai 2026, constat `A2-01` (CRITIQUE), axe 2 Concurrence (rapport archivé en historique git).

> **Note `v6.0.0` (`2026-12-30`, [ADR-0019](0019-native-uint64-stateless-rewrite.md) D3)** : le mécanisme de refcount package-level reste en vigueur dans `internal/fib/gc_control.go` (`("internal/fib", "gcGlobalMu")` est l'un des 2 sites nominatifs autorisés par `internal/invariants_test.go`), avec lecture sans STW via `runtime/metrics` (`ADR-0015 D5`), limite monotone (`ADR-0016 D2`) et `runtime.GC()` synchrone limité au mode `GCModeAggressive`. Le corps historique ci-dessous est conservé intact.

> **État courant (annoté le 2026-09-04 ; le `Status` ci-dessus et le corps sont
> conservés tels qu'ils ont été écrits le 2026-05-28)** : la décision — refcount
> package-level — tient et est en place. Ce qui a changé, c'est la
> **vérification**. Le §Context et la mitigation des Risks affirment au présent
> que la confirmation dynamique sous `-race` reste à faire et que le détecteur
> est indisponible ici (`CGO_ENABLED=0`) : **les deux sont faux**. `go env
> CGO_ENABLED` retourne `1`, `gcc` (MinGW-w64) est sur le `PATH`,
> `scripts/check.ps1` sonde ces deux conditions pour activer `-race`, et la
> commande exacte de la mitigation a été rejouée sans course. Détail :
> annotations au point exact ci-dessous et *Status note (2026-09-04)*, en fin de
> document.

## Context

`GCController` (`internal/fibonacci/memory/gc_control.go`) désactive le GC pendant un calcul (`debug.SetGCPercent(-1)`) et installe un garde-fou OOM (`debug.SetMemoryLimit`), puis restaure à la fin. Ces deux réglages sont **globaux au processus**.

En mode comparaison (`--algo all`, `N >= GCAutoThreshold = 1_000_000`), l'orchestrateur lance **plusieurs calculateurs en parallèle** (`internal/orchestration/orchestrator.go:ExecuteCalculations`, `errgroup.Go`). Chaque calculateur crée son propre `GCController` (`calculator.go:FibCalculator.CalculateWithObservers`) et l'exécute via `WithGC`. La sauvegarde/restauration **par contrôleur** était alors incorrecte :

1. Le 1ᵉʳ `Begin` capture l'original (ex. 100) et pose `-1`.
2. Le 2ᵉ `Begin` capture **`-1`** comme « original ».
3. Selon l'entrelacement, le GC peut **rester désactivé** après la fin du calcul (fuite de réglage à l'échelle du processus — précisément la classe de bug que `WithGC` prétend éliminer).
4. Le 1ᵉʳ `End` exécute `SetMemoryLimit(MaxInt64)`, **retirant le filet OOM** alors qu'un calculateur frère calcule encore un très grand nombre.

Vérifié par lecture de code (orchestrateur + calculateur + `gc_control.go`). L'aspect *data race* dynamique reste `[à vérifier]` sous `-race` (indisponible localement : `CGO_ENABLED=0`).

> **Correctif (annoté le 2026-09-04, la phrase ci-dessus est conservée telle
> qu'elle a été écrite le 2026-05-28)** : la parenthèse est fausse sur cet hôte,
> et le `[à vérifier]` est **levé**. `go env CGO_ENABLED` retourne **`1`** et
> `gcc` (MinGW-w64) est sur le `PATH` : `-race` s'exécute ici, et
> `scripts/check.ps1` sonde précisément ces deux conditions pour l'activer
> ([ADR-0010 §D4](0010-audit-2026-09-decisions.md) — `go test -race` passe sur
> les 21 paquets). La commande de la mitigation a été rejouée le 2026-09-04,
> aucune course rapportée ; transcription dans la *Status note (2026-09-04)*, en
> fin de document.

## Decision

**Sérialiser le contrôle GC par un refcount package-level** dans `internal/fibonacci/memory` (option (a) de l'audit), plutôt que de remonter le contrôle au niveau orchestration (option (b), qui disperserait la logique et casserait le contrat `WithGC`).

- Ajout de `var (gcGlobalMu sync.Mutex; gcActiveDepth int; gcSavedPercent int)`.
- `Begin()` : sous `gcGlobalMu`, **seul le premier entrant actif** (`gcActiveDepth == 0`) appelle `debug.SetGCPercent(-1)` (et mémorise le **vrai** original dans `gcSavedPercent`) puis installe la limite mémoire ; les suivants ne font qu'incrémenter `gcActiveDepth`.
- `End()` : sous `gcGlobalMu`, décrémente ; **seul le dernier sortant** (`gcActiveDepth == 0`) restaure `gcSavedPercent`, remet `SetMemoryLimit(MaxInt64)` et déclenche `runtime.GC()`.
- `gc.startStats` / `gc.endStats` restent **par instance**. Le champ `originalGCPercent` par instance est **supprimé** (la source de vérité de restauration est désormais `gcSavedPercent`).

L'invariant `WithGC` panic-safe (`defer End()`) est **préservé** : un panic entre `Begin` et `End` décrémente correctement le refcount via le defer.

## Consequences

### Positive

- En mode comparaison, le GC reste désactivé tant qu'**au moins un** calculateur tourne, et n'est restauré qu'une fois **tous** terminés. Le filet OOM (`SetMemoryLimit`) reste en place pendant toute la fenêtre concurrente.
- Le vrai `GOGC` d'origine est restauré exactement une fois (plus de capture erronée de `-1`).
- Pas de changement de contrat public ni de signature ; `WithGC` reste le chemin recommandé.

### Negative / Trade-offs

- L'invariant de `gc_control.go` est **étendu** au cas concurrent (auparavant non couvert par `TestGCController_WithGC_*`).
- La limite mémoire installée est celle calculée par le **premier** entrant (sur son `runtime.MemStats.Sys`) ; acceptable (ordre de grandeur identique entre calculateurs frères).

### Risks and Mitigations

- *Décompte déséquilibré (`End` sans `Begin`)* : garde `if gcActiveDepth > 0` avant décrément — pas d'underflow.
- *Confirmation data race* : à rejouer sous `CGO_ENABLED=1 go test -race -run 'TestGCController|TestExecuteCalculations' ./internal/fibonacci/memory/ ./internal/orchestration/` (Linux/WSL).

> **Fait (annoté le 2026-09-04, la mitigation ci-dessus est conservée telle
> qu'elle a été écrite)** : rejouée telle quelle le 2026-09-04, **sur cet hôte
> Windows** et non sous Linux/WSL — les deux paquets passent, aucune course
> rapportée (sortie dans la *Status note (2026-09-04)*). La parenthèse
> « (Linux/WSL) » est donc caduque ; ce n'était pas une limite de plate-forme
> mais l'absence d'une chaîne C sur l'installation d'alors.

## Alternatives Considered

- **Option (b) — contrôle GC au niveau orchestration (une seule fois autour de toute la comparaison)** — rejetée : disperse la responsabilité hors de `memory`, casse le contrat `WithGC` par-calculateur documenté, et complique le chemin mono-calculateur.
- **`sync.Once`-like sans refcount** — rejetée : ne gère pas correctement la sortie (le dernier sortant doit restaurer, pas le premier).

## References

- Implementation : `internal/fibonacci/memory/gc_control.go` (`gcGlobalMu`/`gcActiveDepth`/`gcSavedPercent`, `Begin`/`End`).
- Test : `internal/fibonacci/memory/gc_control_test.go` (`TestGCController_ConcurrentBeginEnd_RestoresOriginal`).
- Related ADR(s) : ADR-0003 (atomics privés `bigfft`).
- Audit : axe 2 Concurrence, constat `A2-01` (rapport archivé en historique git).

## Status note (2026-06-10)

L'audit 2026-06 (commit `fa13bfd`) a introduit dans `internal/fibonacci` un
slot de cache state+arena « GC-immune »
(`FastDoublingCalculator.cachedState`, borné par `maxCachedArenaWords`). Sa
raison d'être est précisément l'interaction avec le présent ADR : le
`runtime.GC()` déclenché par le dernier `End()` vide les `sync.Pool`, si bien
que chaque appel répété re-allouait l'arena complète ; le slot, lui, survit à
ce GC forcé et conserve le state entre deux appels. Voir
`internal/fibonacci/fastdoubling.go` (commentaires
`cachedState`/`maxCachedArenaWords`) et
`internal/fibonacci/state_cache_test.go`.

## Status note (2026-08-07)

L'accesseur d'observabilité `GCController.Stats()` (et le type `GCStats`) a
été supprimé : sans appelant de production, c'était un stub mort. Les champs
`gc.startStats` / `gc.endStats` subsistent, désormais consommés uniquement par
les logs de `Begin()`/`End()`. La décision de sérialisation par refcount
ci-dessus est inchangée.

## Status note (2026-09-04) — la vérification `-race` différée est exécutée

Le Context (« l'aspect *data race* dynamique reste `[à vérifier]` sous `-race`
(indisponible localement : `CGO_ENABLED=0`) ») et la mitigation « *Confirmation
data race* » des Risks décrivaient une vérification jamais faite. Elle l'est.

La prémisse d'indisponibilité était fausse et non la plate-forme :
[ADR-0010 §D4](0010-audit-2026-09-decisions.md) a établi que `go test -race`
passe sur les **21 paquets** de cet hôte Windows (`CGO_ENABLED=1`, chaîne C
présente), et `scripts/check.ps1` sonde désormais les deux conditions pour
activer `-race`. La commande exacte que citait la mitigation a été rejouée le
2026-09-04 :

```
CGO_ENABLED=1 go test -race -count=1 \
  -run 'TestGCController|TestExecuteCalculations' \
  ./internal/fibonacci/memory/ ./internal/orchestration/
ok  github.com/agbruneau/FibGo/internal/fibonacci/memory   1.364s
ok  github.com/agbruneau/FibGo/internal/orchestration      1.398s
```

Aucune course rapportée. La décision reste inchangée ; seule la mention
« WSL/Linux requis » est caduque.
