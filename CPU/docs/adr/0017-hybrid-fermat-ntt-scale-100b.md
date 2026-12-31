# ADR-0017: Moteur hybride Fermat + NTT 3×64 bits `5-smooth` — mise à l'échelle `F(50B)` et `F(100B)`

- **Status**: Accepted *(porté en `v6.0.0` dans `internal/{arith,fib,fibc}` par [ADR-0019](0019-native-uint64-stateless-rewrite.md) D1/D2 ; adaptateurs `big.Word` et topologie `D5` remplacés)*
- **Date**: 2026-12-15
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: Campagne Piste C (`FibCPU`) et campagne de vérification séquentielle croisée `FibCPU` ≡ `FibCPUGPU` (`0 CU`, `0` swap, Intel Core Ultra 9 275HX 24 threads, 63,38 Gio DDR5, WSL2 `52G` RAM + Windows 11 natif).

> **Note de mise à jour (`2026-12-28`, jalon `J1` / `ISS-05b`, mise à jour Phase 3b)** : cet ADR conserve intact l'enregistrement du `2026-12-15` (`23` paquets / `48` arêtes en `D5`). Depuis l'unification `TitanCert v1.1` (ajout de `internal/oracle` importé par `internal/cli`, `24/49`), puis l'unification de la notation scientifique dans `internal/fibc/scientific_words.go` (Phase 3b, ajout de `internal/tui -> internal/fibc`), le graphe du module est à **`24` paquets / `50` arêtes** dans `internal/arch_test.go`, et `defaultFermatRecursiveFFTThreshold` / `defaultFermatRecursiveFFTSqrThreshold` valent **`704` mots** dans `internal/bigfft/fermat.go`.

> **Addendum `D4` (`2026-12-29`, alignement coude mémoire NTT `1536 MiB`)** : le genou budgétaire de `internal/fibonacci/memory/budget.go` est aligné avec `bigfft.DefaultNTTThresholdWords() * 8` via `const NTTBudgetKneeBytes uint64 = 1536 << 20` (`~F(18,56B)`, également reflété dans `Colab/internal/remoteprobe` et `Cockpit/internal/domain`) avec un modèle séquentiel en 2 régimes à enveloppe monotone (`nttStateMultiplier = 1`, `nttFFTMultiplier = 3`, pente asymptotique `4×`), donnant `15,81 GiB` à `10B`, `28,25 GiB` à `18,55B`, `28,26 GiB` à `50B`, `37,51 GiB` à `100B` et `68,91 GiB` à `200B`. **Portée ratifiée (`PRD` §6.3 point 2)** : au-dessus du coude, l'estimateur borne le mode **Compact** (`<= 40 GiB` à `F(100B)`, préservant `TestCompactModeReachableAt100B`) et se situe volontairement sous le pic mesuré du mode **Direct** (`40,39 GiB` VmHWM à `F(100B)`).
>
> **Addendum `v6.0.0` (`2026-12-30`, [ADR-0019](0019-native-uint64-stateless-rewrite.md) D1/D2)** : `D1`–`D4` et le streaming `256 KiB` déroulé `4×` (`0 unsafe`) de `D5` sont intégralement conservés dans `internal/arith/ntt_*.go`, `internal/fib/budget.go` (`NTTBudgetKneeBytes = 1536 << 20`, seuil `DefaultNTTThresholdLimbs = 192 << 20`) et `internal/fibc/format.go`. La représentation native `[]uint64` élimine les adaptateurs `ntt_words_{64,32}.go` et `limbs_{64,32}.go`, et le graphe du module passe à **`9` packages / `7` arêtes** dans `internal/arch_test.go`. Le corps historique ci-dessous est conservé intact.

## Context

L'audit précédent ([ADR-0016](0016-audit-2026-12-08-scale-10b-decisions.md)) avait porté `FibCPU` à **`F(10B)`** sans `GOMEMLIMIT` manuel ni cycle GC (`8,80 s` Windows natif / `10,66 s` WSL2, `~10,9 Gio` RSS). En revanche, franchir **`F(50B)`** (`34 712 095 681` bits, `~4,04 Gio` résultat) et **`F(100B)`** (`69 424 191 362` bits, `~8,08 Gio` résultat) exposait quatre verrous structurels du moteur Fermat pur :

1. **Explosion mémoire de la FFT de Fermat au-delà de `10B`** : les longueurs en puissances de 2 et le zéro-padding sur anneaux de Fermat $\mathbb{Z}/(2^k+1)$ projetaient `F(50B)` et `F(100B)` au-delà de `128 Gio` de mémoire (OOM garanti sur station `64 Gio` / WSL2 `52 Gio`).
2. **Coût de recombinaison et de sérialisation `"FIBC"` v1 à grande taille** : la recombinaison séquentielle `takahashiCombine` pesait à `10B` (`10,66 s` WSL2 / `8,80 s` Win), et le tampon `64 Kio` de `internal/fibc` bridait l'écriture des trames binaires géantes (`~868 Mio` à `10B`, `~8,08 Gio` à `100B`).
3. **Transition mémoire Fermat → géant** : les tampons Fermat retenus dans `CalculationArena`, `BumpAllocator` et `largeWordPools` cohabitaient avec les allocations géantes des derniers pas de doublement, gonflant le pic `VmHWM`/`PeakWorkingSet`.
4. **Estimateur linéaire `EstimateMemoryUsage` au-dessus de `10B`** : le modèle `18×` (`state 6× + fft 10× + overhead 2×`) au-delà des plafonds de cache (`512 MiB`) et de pré-chauffage (`768 MiB`) surestimait massivement `50B`/`100B` et rendait un mode compact sous `--memory-limit` inatteignable.

## Decision

| # | Domaine | Décision | Remplace / précise |
|---|---|---|---|
| **D1** | **Basculage hybride Fermat / NTT 3×64 bits `5-smooth` (`> 192M` mots)** | Conserver intact le moteur FFT de Fermat en place jusqu'à **`192M` mots** (`defaultNTTThresholdWords = 192 << 20`, `~1,50 GiB`, `~F(17,7B)`), préservant `100 %` des gains `100K..10B` et bénéficiant de la parallélisation en 2 passes de `takahashiCombine`. Au-delà (`> 192M` mots : `50B` et `100B`), basculer vers une **NTT 4-step *Strip-Mined L2-Fused* 3 premiers 64 bits `5-smooth`** ($N = r_0 \cdot 2^k$, $r_0 \in \{1, 3, 5\}$) dans `internal/bigfft` (`ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_kernels_generic.go`, `ntt_4step.go`, `ntt_words_64.go`, `ntt_words_32.go`, `ntt_3p64.go`). | Étend `ADR-0015 D2`, `ADR-0016 D1/D3` |
| **D2** | **Trois premiers 64 bits et CRT Garner 192 bits parallèle en place** | Employer $P_1 = 2^{64} - 2^{32} + 1$ (Goldilocks, $g_1 = 7$), $P_2 = 2^{64} - 2^{40} + 1$ (Solinas, $g_2 = 19$) et $P_3 = 2^{64} - 241 \cdot 2^{32} + 1$ (Montgomery, $g_3 = 7$), reconstruits en place par **Garner 192 bits parallèle en 2 passes** (`nttGarnerCarryInPlace`, blocs `65 536` mots) avec contrôle strict de débordement de retenue. Portabilité `32`/`64` bits assurée par `ntt_words_64.go` / `ntt_words_32.go` avec **`0` `unsafe`**. | Complète `ADR-0014 D2`, `ADR-0016` |
| **D3** | **Transition mémoire propre et deux modes finaux (`Direct` vs `Compact`)** | À l'entrée du régime NTT et avant le produit final géant (`releaseArenaBeforeGiantFinal`), purger `BumpAllocator` (`DiscardBumpAllocator`), vider `largeWordPools` (`PurgeLargeWordPools()`) et déclencher `runtime.GC(); debug.FreeOSMemory()`. Dans le noyau NTT, libérer précocement les opérandes `x`/`y` au Premier 3 et appeler `debug.FreeOSMemory()` au-delà de `64M` mots (`nttOSFreeThresholdWords = 64 << 20`). Offrir le mode **Direct** par défaut (ou `--memory-limit >= 48G`) et activer automatiquement le mode **Compact** (Karatsuba 1 niveau demi-taille `N/2`) dès que `0 < --memory-limit < 48 GiB` (`compactNTTMemoryThreshold = 48 << 30`). | Étend `ADR-0016 D1/D2` |
| **D4** | **Budget mémoire par morceaux (`EstimateMemoryUsage`)** | Introduire un genou `nttBudgetKneeBytes = 868 MiB` (`~F(10,5B)`) dans `internal/fibonacci/memory/budget.go` : `0..10B` demeure strictement identique au bit près (`15,81 GiB` à `10B`) ; au-dessus, la pente marginale est `3×` (`state 1× + fft 2× + overhead 0×`), donnant **`26,10 GiB` à `50B`** et **`38,22 GiB` à `100B`**. Garantit une fenêtre cohérente `[39G, 47G]` → mode Compact (`<= 31,4 Gio` mesurés) et `>= 48G` ou défaut → mode Direct (`~40,4 Gio` mesurés), verrouillée par `TestCompactModeReachableAt100B`. | Étend `ADR-0016 D2` |
| **D5** | **I/O `"FIBC"` v1 optimisé (`0 unsafe`) et préservation des invariants** | Porter le tampon de flux `internal/fibc` à **`256 KiB`** avec écriture par lots `4 096` mots (`32 KiB`) déroulée **`4×`** via `binary.LittleEndian.PutUint64` (`0` `unsafe`). Préserver strictement les **23 paquets / 48 arêtes exactes** (`internal/arch_test.go`), `0` `//nolint`/`#nosec` ajoutés dans le périmètre ADR-0017, `-tags purego`, `GOARCH=386` et `-tags gmp`. | Maintient `ADR-0014 D4`, `ADR-0016 D6` |

## Vérifications mesurées (`2026-12-15`)

Station de référence : Intel Core Ultra 9 275HX (24C/24T), 63,38 Gio DDR5, WSL2 `52G` RAM / `16G` swap (`0` swap consommé sur tous les runs), `0 CU`.

- **Parité cryptographique `"FIBC"` v1 `SHA-256` (`FibCPU` ≡ `FibCPUGPU`, 64/64 exacte)** :
  - `1B` (`694 241 913` bits) : `c084099bdc04b4394a368707c8cc549d5a891822891b00066ecd3a0be9290092`
  - `10B` (`6 942 419 136` bits) : `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217`
  - `50B` (`34 712 095 681` bits) : `684aaf382834a8290e0cc0ced5f13830e0d2fee9043d357d6f32c45d930e0f15`
  - `100B` (`69 424 191 362` bits) : `a958718e6c54be3e160dd7deefd93bbda9337995213bda187f0e7400ff3f0f05`
- **WSL2 (`./fibcalc`, Go 1.26.1, `0` swap)** :
  - `100M` : `81 ms` calc (`0,11 s` wall, `0,11 Gio` VmHWM, `gc=0`)
  - `1B` : `836 ms` calc (`0,89 s` wall, `bin 939 ms`, `1,22 Gio` VmHWM, `gc=0`)
  - `10B` : **`8,781 s`** calc (`8,96 s` wall, `bin 9,97 s` vs `13,56 s` avant, `10,51 Gio` VmHWM, `gc=0`)
  - `50B` Direct : **`59,572 s`** calc (`58,36 s` wall, `23,27 Gio` VmHWM) | Compact `-memory-limit 36G` : `1m 15,36 s` calc (`1m 13,65 s` wall, `15,77 Gio` VmHWM)
  - `100B` Direct : **`1m 59,78 s`** wall (`2m 00,55 s` calc, **`40,39 Gio`** VmHWM, `2129 %` CPU) | Compact `-memory-limit 44G` : **`2m 35,72 s`** wall (`2m 40,42 s` calc, **`28,32 Gio`** VmHWM `<= 32 Gio`) | Compact `-memory-limit 40G` : `2m 34,89 s` wall (`31,37 Gio` VmHWM)
- **Windows natif (`fibcalc.exe`, Go 1.27.5, post-`wsl --shutdown`)** :
  - `100M` : `69 ms` calc (`111 ms` wall, `0,14 Gio` PeakWS, `gc=0`)
  - `1B` : `718 ms` calc (`771 ms` wall, `1,24 Gio` PeakWS, `gc=0`)
  - `10B` : **`8,130 s`** calc (`8,46 s` wall, `9,81 Gio` PeakWS, `gc=0`)
  - `50B` : `1m 02,65 s` calc (`62,78 s` wall, `20,22 Gio` PeakWS)
  - `100B` Direct : **`2m 13,40 s`** calc (`133,69 s` wall, **`40,41 Gio`** PeakWS)
- **Portes qualité et invariants** : `23` paquets / `48` arêtes (`internal/arch_test.go`), `0` `//nolint`/`#nosec` ajoutés dans les fichiers NTT/FIBC (total module au 2026-12-17 : `2` `//nolint` + `16` `#nosec` justifiés, `0` `unsafe` en production), couverture **`93,4 %`** Windows / **`93,3 %`** WSL2 à l'adoption (`f9316d9`), `-tags purego`, `GOARCH=386` et `-tags gmp` verts.

## Consequences

### Positive

- `FibCPU` devient un binaire Go pur autonome capable de certifier **`F(50B)`** et **`F(100B)`** sans GPU, sous `2 minutes` en WSL2 (`40,39 Gio` en Direct) et sous **`32 Gio` RAM** (`28,32 Gio`) grâce au mode Compact automatique (`-memory-limit 44G`).
- Aucune régression sur `100K..10B` : `10B` gagne encore grâce à `takahashiCombine` parallèle en 2 passes (`8,78 s` WSL2 / `8,13 s` Win) et au flux `"FIBC"` v1 `256 KiB` déroulé `4×` (`bin 9,97 s` vs `13,56 s`).
- Aucune nouvelle dépendance tierce, aucune arête d'import ajoutée (`23` paquets / `48` arêtes intactes) et `0` `unsafe`.

### Negative / Trade-offs

- **Surface de code supplémentaire dans `internal/bigfft`** : `9` fichiers ajoutés (`ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_kernels_generic.go`, `ntt_4step.go`, `ntt_words_64.go`, `ntt_words_32.go`, `ntt_3p64.go` + 2 fichiers de tests) et `internal/fibonacci/ntt_integration_test.go`, nécessitant la maintenance conjointe des chemins Fermat (`<= 192M` mots) et NTT (`> 192M` mots).
- **Cycles GC explicites en régime NTT géant (`50B`/`100B`)** : contrairement à `100M..10B` (`gc=0`), le régime NTT géant invoque volontairement `runtime.GC()` / `debug.FreeOSMemory()` aux frontières de phase (`9` cycles à `50B`, `11` en Direct / `18` en Compact à `100B`) afin de restituer les spans multi-Gio à l'OS et contenir `VmHWM` sous `41 Gio` (Direct) ou `32 Gio` (Compact).
- **Surcoût temps du mode Compact** : le découpage Karatsuba demi-taille `N/2` économise `~12 Gio` à `100B` (`40,39 → 28,32 Gio`) au prix de `~+30 %` de durée mur (`1m 59,78 s → 2m 35,72 s`).

### Risks and Mitigations

- **Divergence entre moteurs Fermat et NTT** : vérifiée par `ntt_primes_test.go`, `ntt_3p64_test.go`, `ntt_integration_test.go` (seuil abaissé à `2 048` mots via `SetNTTThresholdWords` couvrant Direct et Compact sur tous les calculateurs) et parité SHA-256 64/64 exacte contre `FibCPUGPU` CUDA sur `1B`, `10B`, `50B` et `100B`.
- **Inaccessibilité silencieuse du mode Compact sous `--memory-limit`** : verrouillée mécaniquement par `TestCompactModeReachableAt100B` (`EstimateMemoryUsage(100B) = 38,22 GiB < 48 GiB = compactNTTMemoryThreshold`).
- **Portabilité 32 bits et `-tags purego`** : conversion dédiée `ntt_words_32.go` / `ntt_words_64.go` sans `unsafe`, validée sous `GOARCH=386` et `-tags purego`.

## Alternatives Considered

- **Étendre la FFT de Fermat au-delà de `10B` (puissances de 2 supérieures)** — rejeté : l'empreinte mémoire dépasse `128 Gio` à `100B` (OOM sur station `64 Gio` / WSL2 `52 Gio`).
- **Remplacer Fermat par la NTT 3×64 bits sur toute la plage `100K..100B`** — rejeté : sur `100K..10B`, la FFT de Fermat sur anneaux $\mathbb{Z}/(2^k+1)$ avec `largeWordPools` et `gc=0` reste plus rapide et évite la reconstruction CRT 3 premiers ; le basculage hybride à `192M` mots combine le meilleur des deux régimes.
- **Utiliser `unsafe.Slice` pour accélérer la sérialisation `"FIBC"` v1** — rejeté : briserait l'invariant `0 unsafe` de `internal/fibc` et la portabilité big/little-endian ; le lot `256 KiB` déroulé `4×` sur `binary.LittleEndian.PutUint64` atteint le débit cible sans `unsafe`.

## References

- Guide de performance : [`docs/PERFORMANCE.md`](../PERFORMANCE.md)
- Architecture détaillée : [`docs/ARCH.md`](../ARCH.md) et [`docs/architecture/README.md`](../architecture/README.md)
- Implémentation NTT : `internal/bigfft/ntt_primes.go`, `internal/bigfft/ntt_4step.go`, `internal/bigfft/ntt_3p64.go`, `internal/fibonacci/ntt_integration_test.go`
- Budget mémoire : `internal/fibonacci/memory/budget.go`
- Related ADR(s) : [ADR-0014](0014-suivi-2026-10-decisions.md), [ADR-0015](0015-perf-audit-2026-12-decisions.md), [ADR-0016](0016-audit-2026-12-08-scale-10b-decisions.md)
