# Fib

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · **`FibPolyglotte/` (Fib, ici)** · [`FibGPU/`](../FibGPU/README.md) · [`FibCPUGPU/`](../FibCPUGPU/README.md) · [`cockpit/` (Web Cockpit)](../cockpit/README.md) · [`tests/` (Suite consolidée)](../tests/README.md)

Une même CLI de calcul de la suite de Fibonacci, écrite quatre fois, en Go, Rust, TypeScript et Python, sous un contrat commun vérifié à l'octet près.

Fib est un terrain d'essai académique. Il sert à explorer, avec Claude Code, les [skills d'ingénierie de Matt Pocock](https://github.com/mattpocock/skills), du PRD jusqu'à la revue de code. Le calcul de Fibonacci n'est qu'un prétexte. Depuis l'[ADR-0004](docs/adr/0004-performance-du-calcul.md), le temps de réponse prime sur la brièveté du code, et chaque optimisation porte un commentaire d'une ligne qui dit pourquoi. Fib reprend un sous-ensemble de [FibCalc](../FibCPU/README.md).

Fib vit dans le dossier `FibPolyglotte/` du dépôt [`agbruneau/Fibonacci`](../README.md), aux côtés de [FibCalc (`FibCPU/`)](../FibCPU/README.md), [FibGPU (`FibGPU/`)](../FibGPU/README.md) et [FibCPUGPU (`FibCPUGPU/`)](../FibCPUGPU/README.md) : les commandes ci-dessous se lancent depuis ce dossier. Son dépôt d'origine, avec l'historique des commits et les issues citées plus bas, est [agbruneau/FiboPolyGlotte](https://github.com/agbruneau/FiboPolyGlotte), anciennement `agbruneau/Fib`, nom vers lequel pointent encore les liens.

## État

| Étape | Date | État |
|---|---|---|
| PRD, glossaire, décisions (ADR-0001 à 0003) | 2026-10-10 | fait |
| Spec ([agbruneau/Fib#1](https://github.com/agbruneau/Fib/issues/1)) et tickets | 2026-10-10 | fait |
| Catalogue de cas de test | 2026-10-10 | fait |
| Contrat commun et implémentation TypeScript ([agbruneau/Fib#2](https://github.com/agbruneau/Fib/issues/2)) | 2026-10-10 | fait |
| Go ([agbruneau/Fib#3](https://github.com/agbruneau/Fib/issues/3)), Rust ([agbruneau/Fib#4](https://github.com/agbruneau/Fib/issues/4)), Python ([agbruneau/Fib#5](https://github.com/agbruneau/Fib/issues/5)) | 2026-10-10 | fait |
| Audit en 8 dimensions, puis contrat durci | 2026-10-11 | fait |
| Refactorisation vers une forme commune aux quatre CLI, puis `/code-review` | 2026-10-11 | fait |
| Optimisation du temps de réponse ([ADR-0004](docs/adr/0004-performance-du-calcul.md)) et banc d'essai, puis `/code-review` | 2026-10-11 | fait |
| Borne d'un terme portée de 100 000 à 1 000 000, puis `/code-review` | 2026-10-11 | fait |
| Suites de l'épreuve des cas de test : huit cas CLI, gardes de performance, décisions de [agbruneau/Fib#11](https://github.com/agbruneau/Fib/issues/11) (tickets #6 à #10, #12 à #14), puis `/code-review` | 2026-10-12 | fait |
| Étape 9 du PRD § 9, `diagnosing-bugs` : écart du stderr fermé en Python ([agbruneau/Fib#16](https://github.com/agbruneau/Fib/issues/16)), puis `/code-review` | 2026-10-12 | fait |
| Étape 10 du PRD § 9, `/improve-codebase-architecture` et `codebase-design` : rapport, puis la CLI TypeScript appelable dans le processus ([agbruneau/Fib#20](https://github.com/agbruneau/Fib/issues/20)) et `/code-review` | 2026-10-13 | fait |
| Étape 11 du PRD § 9 : `/handoff`, document de reprise hors dépôt | 2026-10-13 | fait |
| Horloge `process.hrtime` en TypeScript ([agbruneau/Fib#21](https://github.com/agbruneau/Fib/issues/21)) et garde du préchargement de `decimal` en Python ([agbruneau/Fib#25](https://github.com/agbruneau/Fib/issues/25)), puis `/code-review` | 2026-10-13 | fait |
| Pistes A, C, D et E de l'étape 10 : conception en workflow, une série de questions, puis tickets #27 à #36 livrés en trois vagues (lancement commun et contrôles du harnais, A/B apparié, boucle différentielle, discordance et algorithme exécuté gardés dans les quatre langages, gardes Python), puis `/code-review` | 2026-10-13 | fait |
| Revue finale de cohérence en quatre angles, gardes d'identité de l'aiguillage ([agbruneau/Fib#39](https://github.com/agbruneau/Fib/issues/39) à [#42](https://github.com/agbruneau/Fib/issues/42)), PERF-TS-11 et HAR-7 ([#43](https://github.com/agbruneau/Fib/issues/43)), puis `/code-review` | 2026-10-13 | fait |
| Audits par langage (anciens `go/`, `rust/`, `ts/` et `python/audit.md`, purgés en `e3d4869`) : constats vérifiés en workflow, gardes ajoutées ou étendues dans les quatre langages, témoin Windows de PERF-PY-23 corrigé, puis `/code-review` | 2026-10-14 | fait |
| Intégration dans `agbruneau/Fibonacci` : l'extraction de révision (`bench --contre`, `differentiel --revision`) fonctionne depuis un sous-dossier du dépôt git, gardée par HAR-8 | 2026-11-07 | fait |
| Passage à l'échelle à `10 000 000 000` ([ADR-0005](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)) : moteurs NTT décimaux multi-cœurs (Go, Rust, TS), streaming `stdout` dans les quatre langages, `launchStream`, `CLI-T15`, `HAR-9` à `HAR-11` et certification streaming `npm run echelle` (`1M`–`10B`, parité SHA-256 4/4) | 2026-12-09 | fait |
| Élimination de la base 10 ([ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md)) : sortie binaire canonique `"FIBC"` v1 par défaut, listes en streaming `O(N)` RAM (`MAX_LIST = 100 000`, `N` / `A..B` / `n1,n2,...`), format exponentiel `O(1)` (`--exp`, `--precision P`), `--format none`, oracle binaire `contracts/oracle.fibc` | 2026-12-09 | fait |

Les quatre implémentations passent `npm run check` sous Windows 11, avec Go 1.27.4, Rust 1.99.1 (GNU), Node 26.14.0 et Python 3.14.10 (2026-12-09; précédemment vérifié le 2026-10-12 et le 2026-11-07 avec Go 1.26, Rust 1.98, Node 24.20 et Python 3.14), et sous Linux (2026-10-14), avec Go 1.26, Rust 1.97, Node 24.20 et Python 3.13. Sous Windows, `check:py` rougissait depuis #35 (2026-10-13) : un témoin de PERF-PY-23 attendait `\n` là où CPython écrit `\r\n`. Corrigé le 2026-10-14, ce point est revérifié au vert sous Windows 11. La suite Python et le contrat Python passent aussi sous Python 3.12 (3.12.3, Linux, 2026-10-13).

| Implémentation | Grand entier |
|---|---|
| TypeScript | `bigint` natif |
| Python | `int` natif |
| Rust | `num-bigint` 0.5 |
| Go | `math/big` |

## Résultats

Médianes sur 5 exécutions (`npm run bench -- --runs 5`, **total processus / calcul `--time`**, format binaire `"FIBC"` v1 + `--exp` `O(1)` post-[`ADR-0006`](docs/adr/0006-elimination-base-10-et-listes-binaires.md), Windows 11, `Intel(R) Core(TM) Ultra 9 275HX`, base `e38abf7`, `2026-12-17`) :

| Scénario | Go (total / calcul) | Rust (total / calcul) | TypeScript (total / calcul) | Python (total / calcul) |
|---|---:|---:|---:|---:|
| petit (`10`) | 7,3 / 0,0 ms | 6,0 / 0,0 ms | 41,2 / 0,1 ms | 24,8 / 0,0 ms |
| terme `100000` (`fast`) | 7,6 / 0,0 ms | 6,4 / 0,3 ms | 43,4 / 0,3 ms | 24,7 / 0,4 ms |
| terme `1000000` (`fast`) | 11,5 / 3,1 ms | 12,2 / 5,7 ms | 46,9 / 3,6 ms | 43,3 / 19,3 ms |
| terme `999999` (`fast`, impair) | 14,8 / 6,3 ms | 12,0 / 5,6 ms | 49,5 / 4,2 ms | 41,0 / 16,9 ms |
| `--algo matrix 100000` | 8,1 / 0,0 ms | 6,4 / 0,3 ms | 41,3 / 0,3 ms | 25,0 / 0,5 ms |
| `--algo iterative 100000` | 38,3 / 30,6 ms | 35,2 / 28,8 ms | 99,1 / 55,2 ms | 78,0 / 55,7 ms |
| `--algo all 100000` | 35,3 / 26,8 ms | 35,2 / 28,6 ms | 95,2 / 51,3 ms | 83,7 / 60,5 ms |
| `--list 10000` (`bin`) | 19,6 / 8,8 ms | 10,7 / 2,2 ms | 56,3 / 13,2 ms | 34,9 / 9,0 ms |
| `--list 10000 --exp` | 12,3 / 3,7 ms | 9,2 / 2,9 ms | 77,6 / 36,0 ms | 40,7 / 17,7 ms |
| `--list 10000 --format none` | 8,0 / 0,5 ms | 6,3 / 0,2 ms | 48,1 / 7,6 ms | 25,5 / 1,2 ms |

*Relevé historique décimal (`ADR-0004` → `ADR-0005`, pré-`ADR-0006`, 2026-12-09, Windows 11)* — conservé à titre d'archive avant la suppression de la base 10 (`npm run bench -- --runs 15`, temps total du processus en ms) :

| Scénario *(historique décimal)* | Go | Rust | TypeScript | Python |
|---|---|---|---|---|
| petit (`10`) | 6,1 → 7,2 → **7,7** | 5,8 → 5,5 → **6,1** | 63,8 → 38,1 → **39,7** | 29,3 → 18,7 → **22,1** |
| terme `100000` (`fast`) | 6,7 → 7,3 → **8,2** | 7,0 → 5,9 → **6,2** | 69,2 → 39,6 → **40,9** | 33,9 → 21,3 → **24,9** |
| terme `1000000` (`fast`) | refusé → 21,8 → **13,7** | refusé → 29,1 → **10,5** | refusé → 59,7 → **65,4** | refusé → 38,1 → **44,1** |
| terme `999999` (`fast`, impair) | — → — → **13,9** | — → — → **10,6** | — → — → **66,7** | — → — → **46,3** |
| `--algo matrix 100000` | 7,9 → 7,3 → **8,2** | 8,5 → 6,2 → **6,4** | 67,6 → 40,1 → **40,0** | 40,9 → 21,9 → **24,6** |
| `--algo iterative 100000` | 88,1 → 23,0 → **39,4** | 42,2 → 31,7 → **36,0** | 109,6 → 82,9 → **99,1** | 88,2 → 77,2 → **86,4** |
| `--algo all 100000` | 73,5 → 23,8 → **40,6** | 45,4 → 32,5 → **38,2** | 110,1 → 83,1 → **97,7** | 95,3 → 77,0 → **86,9** |
| `--list 10000` | 78,6 → 23,2 → **21,5** | 107,2 → 25,2 → **23,5** | 206,3 → 71,8 → **67,4** | 229,2 → 65,3 → **70,4** |

Parité binaire `"FIBC"` v1 + `--exp` `O(1)` (`P = 7`) mesurée par `npm run echelle` après [`ADR-0006`](docs/adr/0006-elimination-base-10-et-listes-binaires.md) (durée calcul `--time` / total processus, Windows 11, `Intel(R) Core(TM) Ultra 9 275HX` 24 threads, base `e38abf7`, `2026-12-17`, `0 CU`) :

| Échelle | Indice `N` | `bitlen` | `SHA-256[:12]` (`"FIBC"` v1) | `--exp` (`P = 7`) | Go (calc / total) | Rust (calc / total) | TypeScript (calc / total) | Python (`int` natif) |
|---|---:|---:|---|---|---:|---:|---:|---:|
| **`1M`** | `1 000 000` | `694 241` | `465629b3b1ae` | `1.953282e+208987` | 6,7 / 21,8 ms | 4,7 / 12,9 ms | 3,9 / 47,4 ms | 21,5 / 46,3 ms |
| **`10M`** | `10 000 000` | `6 942 418` | `eecaad085086` | `1.129834e+2089876` | 23,3 / 56,5 ms | 37,4 / 68,0 ms | 572,6 / 646,1 ms | 805,0 / 859,2 ms |
| **`100M`** | `100 000 000` | `69 424 191` | `db66424f296e` | `4.737103e+20898763` | 228,6 / 473,6 ms | 248,6 / 486,6 ms | 1,73 / 2,03 s | *(hors palier `<= 10M`)* |
| **`1B`** | `1 000 000 000` | `694 241 913` | `c084099bdc04` | `7.952318e+208987639` | 1,73 / 4,03 s | 1,57 / 3,84 s | 10,17 / 12,45 s | *(hors palier `<= 10M`)* |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `725499faec5b` | `1.413521e+2089876402` | 16,86 / 38,59 s | 15,03 / 36,05 s | *(hors palier `<= 1B`)* | *(hors palier `<= 10M`)* |

*Relevé historique décimal (`ADR-0005`, pré-`ADR-0006`, 2026-12-09)* — conservé à titre d'archive avant la suppression de la base 10 et de `libmpdec` en Python (`npm run echelle`, **20/20 PASS**, parité SHA-256 décimale **4/4**, durée `--time` / total processus) :

| Indice `N` | Chiffres *(historique décimal)* | Go | Rust | TypeScript | Python *(historique `libmpdec`)* | Empreinte SHA-256 *(flux décimal ADR-0005)* |
|---:|---:|---:|---:|---:|---:|---|
| `1 000 000` | `208 988` | 5,8 ms / 18,7 ms | 4,6 ms / 13,2 ms | 3,9 ms / 68,5 ms | 16,1 ms / 51,3 ms | `4910cacc5301426acb02007430c3fc38d210674f0bea972e8d354a831a4af73d` |
| `10 000 000` | `2 089 877` | 24,4 ms / 49,3 ms | 21,8 ms / 44,0 ms | 447,0 ms / 511,5 ms | 154,1 ms / 202,3 ms | `1937a6d705d3577845d2d62f033e3dd8bfb4b867b9d9bacb7920f9379ff5acc5` |
| `100 000 000` | `20 898 764` | 184,5 ms / 343,9 ms | 225,6 ms / 378,4 ms | 1,65 s / 1,88 s | 2,38 s / 2,61 s | `381853f94833a5c817f979773a15b12aaf059679a298d4ccc27c22c41bf8de48` |
| `1 000 000 000` | `208 987 640` | 1,37 s / 2,76 s | 1,16 s / 2,55 s | 9,84 s / 11,38 s | 21,83 s / 23,58 s | `74a700b28ad2db0bbdc5eb14aa53ec0313872d6d328e889b28561d718e35720a` |
| `10 000 000 000` | `2 089 876 403` | 12,40 s / 25,27 s | 10,49 s / 23,88 s | 101,09 s / 115,88 s | 253,32 s / 270,49 s | `ba8ed1b4dbeb6c6d77e50f73171336f97eb9cc2716d1efc3215c382956e9b957` |

- L'A/B apparié contre la base pré-ADR-0005 (`e3d4869`, 16 paires) confirme **−50,4 %** en Go (`29,0 → 13,3 ms`, `16/16`) et **−70,3 %** en Rust (`28,0 → 8,7 ms`, `16/16`) sur `1 000 000`, autant sur `999 999`, sans régression de démarrage (`petit (10)`). Les détails complets figurent dans l'[ADR-0005](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md).

- Go et Rust sont au plancher du démarrage, environ 5 à 7 ms, sur les scénarios petit, terme `100000` et `matrix` : les différences y sont du bruit. Le plancher est d'environ 36 ms pour Node et 15 ms pour Python.
- Le 2026-10-13, l'horloge `process.hrtime` ([agbruneau/Fib#21](https://github.com/agbruneau/Fib/issues/21)) a retiré de 1,8 à 2,6 ms au démarrage de TypeScript : le premier accès à `performance` chargeait jusqu'à 11 modules internes. C'est un A/B apparié sous Linux et Node 22.22, postérieur au tableau.
- La colonne « avant » de Rust lance déjà le binaire. L'ancienne commande, `cargo run`, ajoutait environ 50 ms par lancement.
- « Refusé » : l'ancienne borne d'un terme était 100 000. F(1 000 000) compte 208 988 chiffres; avec la seule borne relevée, Python mettait 288 ms.

**Qualité.**

- L'audit, en 8 dimensions (les quatre langages, contrat, cohérence, test différentiel, documentation), a rendu 233 constats, dont 36 réfutés par un vérificateur sceptique. Il n'a trouvé aucune erreur de calcul et un seul écart au contrat : Python laissait `PYTHONIOENCODING` changer l'encodage de sa sortie. L'écart est corrigé et gardé par PERF-PY-20 : CLI-V03 ne peut pas le voir, car `python -I` ignore la variable. Un test différentiel de 121 vecteurs hors catalogue n'a trouvé aucun écart entre les quatre implémentations. Le 2026-10-12, une boucle différentielle d'environ 170 000 entrées en a trouvé un : avec stderr fermé, Python sortait en code 1, stdout vide. Il est corrigé et gardé par CLI-V04 et PERF-PY-23. Elle a aussi relevé des comportements que le contrat ne tranchait pas, comme un stdout qui refuse l'écriture : ils sont désormais hors contrat (PRD § 4, [agbruneau/Fib#18](https://github.com/agbruneau/Fib/issues/18)).
- Chaque langage passe les **134 cas CLI** du contrat (`CLI-T15` à `10 000 000` inclus, `CLI-I12`/`I13` sur la borne `10 000 000 000`, `CLI-V04` sauté sous Windows, formats `"FIBC"` v1 / `--exp` / `--precision` / `--format none`, listes `N` / `A..B` / `n1,n2,...` jusqu'à `MAX_LIST = 100 000`, dont `CLI-E22`/`E23` sur `--list --format none`), **ORA-01 à ORA-06** sur `contracts/oracle.fibc` et les **15 tests** du groupe harnais (`HAR-1` à `HAR-11`, `HAR-7` en un test par commande de lancement, plus la sonde du fd 2 de `CLI-V04`) — soit **557 tests de contrat au total** (`134 × 4 + 6 + 15`), complétés par **60 tests `BIB-*`** (`14` en Go `BIB-01..14`, `13` en Rust `BIB-01..13`, `15` en TypeScript `BIB-00..14`, `18` en Python `BIB-01..18`) et **81 gardes `PERF-*` uniques** propres aux quatre implémentations (**21** en Go, **23** en Rust, **22** en TypeScript, **15** en Python, suite à l'élimination de la pile base 10 en [ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md) et au durcissement post-audit). Ces gardes verrouillent aussi les exigences que le contrat ne sait pas provoquer : la discordance (F3), l'algorithme réellement exécuté (F2, F6), l'aiguillage de chaque nom vers sa propre fonction, la fenêtre de mesure réelle de `--time`, les invariants `"FIBC"` v1 (`bitlen <= 2^61`, `(n==0)==(bitlen==0)`, anti-OOM), la propagation des erreurs I/O `stdout` en Rust et la résilience du pool `worker_threads` NTT en TypeScript.
- Une revue `/code-review` a suivi chaque chantier du tableau d'état depuis le 2026-10-11, sauf l'étape 11; les tickets #2 à #5 du 2026-10-10 ont été fermés sans elle. Ces revues ont trouvé, entre autres, une violation du PRD § 7 en Rust (lignes vides de l'oracle) et un `matrix` TypeScript qui refaisait l'ancien `fast`. Les constats sont corrigés.

**Coût.**

| Lignes de code (sources de production ; `src/*.rs` en Rust) | Go | Rust | TypeScript | Python |
|---|---|---|---|---|
| avant → ADR-0004 → ADR-0005 → **ADR-0006 (durci)** | 255 → 394 → 2 119 → **3 243** | 205 → 569 → 2 912 → **3 666** | 151 → 270 → 2 045 → **3 226** | 158 → 270 → 385 → **731** |

- En Rust, le total `src/*.rs` (`3 666` lignes) inclut les tests unitaires `#[cfg(test)]` intégrés dans les fichiers sources. Les moteurs NTT binaires multi-cœurs en Go (`2×64 bits`), Rust (`2×64 bits`) et TypeScript (`3×32 bits` base `2^26`), ainsi que l'encodage `"FIBC"` v1 et le formateur exponentiel `O(1)` (`--exp`) sans `float64`, sont écrits en bibliothèque standard pure ([ADR-0005](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md), [ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md)). Python fonctionne à **100 % sur `int` natif** (zéro `libmpdec` / `decimal`). La cible initiale d'environ 200 lignes (PRD, A3) a été remplacée par les ADR-0004 à ADR-0006.
- `iterative` reste en O(n²) opérations sur les mots : à 1 000 000, il prend environ 1,6 s en Go et 5 s en Python, ce que F8 accepte.

Le détail des décisions et des mesures est dans l'[ADR-0004](docs/adr/0004-performance-du-calcul.md), l'[ADR-0005](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md) et l'[ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md).

## Utilisation

```
usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
```

Par défaut (`--format bin`), `stdout` émet une ou plusieurs trames binaires canoniques `"FIBC"` v1 little-endian ([ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md)). L'option `--exp` (équivalente à `--format exp`, avec `--precision P` de `1` à `34`, défaut `7`) produit une sortie textuelle ASCII en notation scientifique `O(1)` arrondie half-to-even :

```console
$ fib --exp 10
5.500000e+01
$ fib --list --exp 5
0
1.000000e+00
1.000000e+00
2.000000e+00
3.000000e+00
5.000000e+00
$ fib --time --exp --algo all 50
1.258627e+10
fast 0.012 ms
iterative 0.004 ms
matrix 0.015 ms
```

Les durées affichées sont illustratives. Ici, `fib` désigne l'une des quatre commandes de la section suivante.

| Algorithme | Principe | Coût |
|---|---|---|
| `iterative` | la définition, indice par indice : deux termes consécutifs, additionnés sur place en binaire | O(n) additions de grands entiers |
| `matrix` | [[1,1],[1,0]]ⁿ par carrés successifs, du poids fort au poids faible de n, sur les trois coefficients d'une matrice symétrique; un bit à 1 multiplie par [[1,1],[1,0]] en additions | trois carrés par bit de n, soit O(log n) multiplications |
| `fast` (par défaut) | doublement rapide : de F(k) à F(2k), puis F(2k+1) si le bit vaut 1, par les formules de GMP (nombres de Lucas en TypeScript sous `NTT_FROM = 8 000 000`, puis GMP en NTT binaire base `2^26` au-delà) | deux carrés par bit (un produit et un carré en TypeScript sous `8M`, puis deux carrés en NTT binaire), soit O(log n) multiplications |

`--algo all` compare les trois algorithmes et vérifie qu'ils concordent. `--list` diffuse `0..N`, une plage `A..B` ou des indices `n1,n2,...` en streaming binaire `O(N)` RAM (`bin`, `exp` ou `none`), sans aucune conversion base 10. `--time` écrit la durée du calcul sur stderr.

- **Bornes** : N ≤ 10 000 000 000 pour un terme ([ADR-0005](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)), N ≤ 100 000 pour une liste ([ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md)).
- **Codes de sortie** : 0 succès, 2 erreur d'usage, 3 discordance entre algorithmes. Hors contrat (PRD § 4 : flux en échec d'écriture, limites de ressources), le code est libre.

Le contrat complet (grammaire, formats, erreurs) est vérifié par le harnais décrit dans [`contracts/README.md`](contracts/README.md) et le catalogue [`docs/cas-de-test.md`](docs/cas-de-test.md) (le PRD d'origine reste consultable dans l'historique d'[agbruneau/FiboPolyGlotte](https://github.com/agbruneau/FiboPolyGlotte)).

## Lancer une implémentation

Depuis le dossier `FibPolyglotte/` :

| Langage | Commande (affichage terminal lisible via `--exp`) |
|---|---|
| TypeScript | `npx tsc -p tsconfig.build.json`, puis `node .build/ts/cli.js --exp 10` |
| Go | `go -C go build -o ../.build/fib.exe ./cmd/fib`, puis `.build/fib.exe --exp 10` (sans `.exe` hors de Windows) |
| Rust | `cargo build -q --release --manifest-path rust/Cargo.toml`, puis `rust/target/release/fib.exe --exp 10` (sans `.exe` hors de Windows) |
| Python | `python -I -S python/fib.py --exp 10` |

*(Sans `--exp`, `stdout` émet une trame binaire canonique `"FIBC"` v1 — à rediriger vers un fichier ou un consommateur binaire plutôt que directement dans un terminal.)*

Go, Rust et TypeScript se lancent compilés : la compilation ne se paie qu'une fois, et `go run` remplace en plus le code de sortie du programme. Python prend `-I -S` pour sauter l'import de `site` et les variables `PYTHON*`.

## Vérifier

```bash
npm ci
```

```bash
npm run check:ts
```

```bash
npm run contract
```

```bash
npm run check
```

```bash
npm run audit:deps
npm run bench -- --runs 15
npm run bench -- py --contre main
npm run differentiel
npm run echelle
```

- `check:<id>` vérifie un langage (`go`, `rust`, `ts` ou `py`) : analyse statique (`go vet` + `-race -shuffle=on`, `cargo fmt --check` + `cargo clippy --all-targets -- -D warnings`, `tsc --noEmit`), tests du langage, puis contrat.
- `contract` compile Go, Rust et TypeScript, puis joue le contrat (**557 tests** : `134` cas CLI × 4 langages + `6` ORA + `15` HAR) sur les implémentations présentes.
- `check` vérifie les quatre langages.
- `audit:deps` exécute `govulncheck -C go ./...`, `npm audit --omit=dev` et `cargo audit --file rust/Cargo.lock` (échoue explicitement si `cargo-audit` manque sur l'hôte).
- `bench` compile, puis mesure le temps total et le temps de calcul de chaque langage sur dix scénarios (avec provenance CPU et SHA Git dans l'en-tête), dont un terme à 1 000 000, un terme impair (999 999, la branche impaire du dernier bit de `fast`) et `liste 10000` en `bin`, `exp` et `none`. Il prend aussi des identifiants de langage; sans `--runs`, il fait 11 exécutions.
- `differentiel` lance la boucle différentielle, un outil de recherche hors de `check` et de `contract` (ADR-0001) : elle joue les quatre CLI sur les mêmes entrées et rend les écarts, sans attendu ni référence, en code 1 s'il y en a.
- `echelle` lance la certification à l'échelle en flux continu binaire `"FIBC"` v1 à mémoire constante `O(1)` ([ADR-0005](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md) / [ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md)), séparée de `check`, de `contract` et de `differentiel` : par défaut elle certifie chaque langage jusqu'à son palier post-`ADR-0006` (`go`/`rust` jusqu'à `10B`, `ts` jusqu'à `1B`, `py` jusqu'à `10M` ; `--all` force hors palier) en vérifiant `X-1`, `X-3`, l'en-tête 24 o (`bitlen <= 2^61`), la normalisation du limbe de tête, `bitlen`, `low64`, la divisibilité par `F(2000)`, les résidus `mod 1 000 000 007` et `mod 998 244 353`, la parité SHA-256 bit-à-bit et la sortie `--exp` sur toutes les cibles (`1M..10B`). Accepte des filtres optionnels : `npm run echelle -- go rust 1000000 10000000`.
- `bench -- <id> --contre REF` mesure un travail de démarrage par un A/B apparié : la révision REF, extraite sous `.build/revisions/` (à vider par `npm run bench -- --nettoyer`, jamais par `Remove-Item -Recurse` : chaque révision porte un lien vers `node_modules`), contre l'arbre de travail, lancées en alternance, avec la médiane des différences par paire (ADR-0004). Sans `--runs`, l'A/B fait 100 paires ; un `--runs` impair est arrondi au pair supérieur, pour que chaque côté parte le premier aussi souvent.

## Prérequis

- Go 1.26 ou plus (directive `go 1.26` dans `go/go.mod`, alignée sur `FibGPU/`, `FibCPUGPU/` et `tests/`)
- Rust stable, édition 2024
- Node 24.2 ou plus, ou 22.18 et plus dans la ligne 22, avec npm (`npm ci` recommandé pour respecter `package-lock.json`) : la CLI TypeScript lance son point d'entrée par `import.meta.main` et les contrats utilisent `typescript ^7.0.2` / `@types/node ^24.19.2` pour l'exécution directe `.ts` sans bundler (écart assumé vis-à-vis de TypeScript `5.8` dans `cockpit/web`, qui dépend de Vite/React)
- Python 3.12 ou plus

Sous Windows, la toolchain Rust MSVC exige le composant C++ de Visual Studio Build Tools. Sans lui, utilisez la toolchain GNU pour ce dossier seulement, depuis le dossier `FibPolyglotte/` :

```bash
rustup override set stable-x86_64-pc-windows-gnu
```

rustup range cette override sous le chemin absolu du dossier : elle couvre ses sous-dossiers, donc les worktrees, mais se refait après un déplacement du dépôt ou dans un nouveau clone. L'ancienne apparaît alors en « not a directory » dans `rustup override list`, et `rustup override unset --nonexistent` la retire.

Le fichier `.gitattributes` force les fins de ligne LF pour le texte et déclare explicitement `*.fibc binary` pour les trames binaires.

## Organisation

```
FibPolyglotte/
├── README.md, CONTEXT.md
├── docs/
│   ├── adr/             décisions durables
│   ├── cas-de-test.md   catalogue des cas de test (TDD + annexe ADR-0006)
│   └── exploration.md   journal des skills utilisées
├── contracts/           oracle (`oracle.fibc`), lancement commun et streaming (`lancement.ts`), contrat (`cli.test.ts`), banc (`bench.ts`), boucle différentielle (`differentiel.ts`) et certification à l'échelle (`echelle.ts`)
├── go/  rust/  ts/  python/
├── .build/              Go et TypeScript compilés, et révisions extraites par `bench --contre` et `differentiel --revision` (ignoré par git)
├── package.json         point d'entrée des vérifications
├── tsconfig.json        typage de ts/ et contracts/
└── tsconfig.build.json  compile ts/src en JavaScript dans .build/ts
```

Les quatre implémentations ne partagent aucun code ([ADR-0001](docs/adr/0001-implementations-independantes.md)). Elles ne se rejoignent que par le contrat de la CLI et par l'oracle.

## Documentation

- [contracts/README.md](contracts/README.md) : contrat commun, oracle, harnais de tests, banc d'essai A/B, boucle différentielle et certification à l'échelle (`echelle.ts`).
- [CONTEXT.md](CONTEXT.md) : glossaire du domaine (indice, terme, liste, comparaison, discordance, écart, oracle…).
- [docs/cas-de-test.md](docs/cas-de-test.md) : les cas de test, leurs attendus, leurs sources et l'ordre des cycles TDD.
- [docs/adr/](docs/adr/) : [implémentations indépendantes](docs/adr/0001-implementations-independantes.md), [analyse manuelle des arguments](docs/adr/0002-analyse-manuelle-des-arguments.md), [taille de l'implémentation Go](docs/adr/0003-taille-de-l-implementation-go.md) (caduque depuis l'ADR-0004), [performance du calcul](docs/adr/0004-performance-du-calcul.md), [passage à l'échelle à 10 milliards et NTT décimale](docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md) et [élimination de la base 10, listes binaires et format exponentiel O(1)](docs/adr/0006-elimination-base-10-et-listes-binaires.md).
- [docs/exploration.md](docs/exploration.md) : ce que chaque skill a apporté et ce qu'elle a coûté.

## Démarche

Le travail suit le flux des skills de Matt Pocock :

`/setup-matt-pocock-skills` → `/grill-with-docs` → `/to-spec` → `/to-tickets` → `fib-dev` avec `tdd` (à la place de `/implement`) → `/code-review`

- **Orchestration** : une session Claude Code (Opus 5.5, en mode `ultracode`) découpe le travail, intègre et vérifie.
- **Implémentation** : chaque ticket part chez un sous-agent `fib-dev` (Sonnet 5.5), dans son propre worktree, test d'abord.

Le journal complet de la démarche est conservé dans [`docs/exploration.md`](docs/exploration.md).

## Licence et attributions

Fib est sous licence Apache 2.0, la licence globale du dépôt `agbruneau/Fibonacci` : voir [`LICENSE`](../LICENSE) et [`NOTICE`](../NOTICE) à la racine.

L'oracle des tests (`contracts/oracle.fibc`) est généré en binaire pur par `contracts/generer_oracle.py` (formule de Binet en virgule fixe binaire via `math.isqrt`) et vérifié par la définition de la suite. Il coïncide avec la suite [A000045 de l'OEIS](https://oeis.org/A000045), qui reste la référence publique.
