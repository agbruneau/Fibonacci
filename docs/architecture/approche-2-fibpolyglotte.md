# Approche 2 — Fib (`FibPolyglotte/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · **Approche 2 — FibPolyglotte (ici)** · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)
>
> **Sources internes** · [Racine du monorepo](../../README.md) · [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md) · [`contracts/README.md`](../../FibPolyglotte/contracts/README.md) · [`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md)

## 1. Rôle et philosophie architecturale

[`FibPolyglotte/`](../../FibPolyglotte/README.md) (projet **Fib**, issu de `agbruneau/FiboPolyGlotte@18877d5`, anciennement `agbruneau/Fib`) implémente une même CLI de calcul exact de la suite de Fibonacci **quatre fois** — en **Go**, **Rust**, **TypeScript** et **Python** — **sans aucun code partagé** : ni noyau FFI, ni WASM, ni cgo, ni génération de code ([ADR-0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)).

### Intention et trajectoire

- **Terrain d'essai méthodologique** : Fib reprend un sous-ensemble fonctionnel de FibCalc (`FibCPU/`) afin d'éprouver, avec Claude Code, le flux des skills d'ingénierie de Matt Pocock (du PRD jusqu'à `/code-review`, documenté dans [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md)). Un noyau partagé réduirait trois langages à de simples adaptateurs et masquerait l'objet même de l'expérience.
- **Unification par contrat et oracle uniquement** : les quatre implémentations ne se rejoignent que sur deux artefacts externes — un contrat CLI vérifié à l'octet près et une table oracle indépendante des algorithmes ([`contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt)).
- **Bascule vers le temps de réponse puis l'échelle 10 milliards** : la cible initiale de brièveté (~200 lignes par langage, [ADR-0003](../../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md)) a été remplacée par l'[ADR-0004](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md), puis étendue par l'[ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md). Le temps de réponse total prime, sans aucune dépendance externe (GMP, `gmpy2`, `rug` et `rayon` restent exclus), avec parallélisme multi-cœurs en bibliothèque standard pure autorisé pour les NTT aux grands indices et un commentaire d'une ligne justifiant chaque optimisation.
- **Architecture à deux *seams* (frontières)** :
  1. **Seam 1 (bibliothèque)** : expose `fib(n, algo)` et `fibList(n)` (noms idiomatiques par langage), sans borne supérieure sur `n`.
  2. **Seam 2 (adaptateur CLI mince)** : porte la grammaire manuelle des arguments ([ADR-0002](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)), les bornes (`N ≤ 10 000 000 000` pour un terme, `N ≤ 10 000` pour une liste), la comparaison (`--algo all`), la mesure (`--time`) et le formatage ASCII/LF en flux continu aux grands indices.

---

## 2. Architecture du contrat et de la vérification

### 2.1 Contrat CLI vérifié à l'octet près

```text
usage: fib [--algo iterative|matrix|fast|all] [--time] N
       fib --list [--time] N
       fib --help
```

- **Grammaire manuelle commune ([ADR-0002](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md))** : chaque langage analyse `argv` à la main en une vingtaine de lignes. Les analyseurs standards divergent sur le contrat (`flag` de Go s'arrête au premier positionnel et écrit l'usage sur `stderr`, `argparse` de Python accepte `-1` et peut colorer ou écrire `\r\n`, `parseArgs` de Node traite `--` comme fin des options, et `clap` ajouterait une dépendance en Rust).
- **Règles clés** : `--help` / `-h` l'emporte partout (même en valeur de `--algo`); `--algo` valide chaque occurrence (la dernière gagne) et s'exclut avec `--list`; l'indice `N` n'admet que des chiffres ASCII (`^[0-9]+$`, zéros de tête permis, y compris 5 000 zéros en `CLI-T14`).
- **Codes de sortie** : `0` (succès), `2` (erreur d'usage), `3` (discordance entre algorithmes sous `--algo all`). Les cas hors contrat (flux `stdout` fermé ou ouvert en échec d'écriture, arguments non-Unicode, limites de ressources, flux fusionnés `2>&1`) laissent le code libre ([`docs/cas-de-test.md`](../../FibPolyglotte/docs/cas-de-test.md) § 6); seul `stderr` fermé au lancement (`2>&-`) est dans le contrat (`CLI-V04`).
- **Assertions transversales `X-1` à `X-4`** ([`contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts)) :
  - `X-1` : code de sortie exact (`0` ou `2`).
  - `X-2` : `stdout` identique à l'attendu octet pour octet (vide en erreur).
  - `X-3` : `stderr` vide sans `--time`, ou lignes exactes `^(fast|iterative|matrix) [0-9]+\.[0-9]{3} ms$`, ou une unique ligne `fib: …\n` en erreur.
  - `X-4` : `stdout` et `stderr` strictement en ASCII imprimable (`0x20`–`0x7E`) et `\n` (aucun `\r`, aucune séquence ESC ni caractère de contrôle).

### 2.2 Oracle indépendant et faits mathématiques

- **Oracle [`contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt)** : 2 001 lignes (`F(0)` à `F(2000)`), 429 382 octets, ASCII LF, format b-file OEIS A000045. Le téléchargement direct ayant été bloqué, il est généré par [`contracts/generer_oracle.py`](../../FibPolyglotte/contracts/generer_oracle.py) via la formule de Binet (`round(φⁿ / √5)`) à 600 chiffres décimaux — méthode indépendante des trois algorithmes testés.
- **Auto-vérification `ORA-01` à `ORA-06` ([`contracts/oracle.ts`](../../FibPolyglotte/contracts/oracle.ts))** : contrôle l'existence, le format `n F(n)`, la continuité `0..2000`, `F(0)=0`, `F(1)=1`, la récurrence `F(n) = F(n-1) + F(n-2)` et les 418 chiffres de `F(2000)`. Toute table passant `ORA-04`/`ORA-05` est mathématiquement la suite de Fibonacci.
- **Attendus non tautologiques au-delà de 2 000** : interdiction de recalculer un attendu avec l'algorithme testé. `CLI-T12` (`100000`), `CLI-T13` (`1000000`) et `CLI-T15` (`10000000`) vérifient le nombre exact de chiffres (`20 899`, `208 988`, `2 089 877`), `top20`/`last20` (pour `T15`), les congruences issues des périodes de Pisano (`mod 2048` et `mod 1000`, lues en `O(1)` grâce à `2¹¹ | 10¹¹` et `10³ | 10³`) et la divisibilité par `F(2000)` lu dans l'oracle (qui détecte toute altération d'un bloc de moins de 416 chiffres); `BIB-09` vérifie l'identité de Cassini `F(n-1)·F(n+1) - F(n)² = (-1)ⁿ`. Pour `1M` à `10B`, [`contracts/echelle.ts`](../../FibPolyglotte/contracts/echelle.ts) y ajoute deux résidus premiers indépendants (`mod 1 000 000 007` et `mod 998 244 353`, calculés par exponentiation matricielle modulaire `O(log n)` en `BigInt`) et la parité `SHA-256` bit-à-bit.

### 2.3 Harnais unifié, boucle différentielle, banc d'essai et certification à l'échelle

- **Point de lancement unique ([`contracts/lancement.ts`](../../FibPolyglotte/contracts/lancement.ts))** : centralise `IDS`, `present`, `build`, `command`, `launch` (`maxBuffer` porté à `512 Mio`), `launchStream` (flux continu asynchrone `spawn` sans limite `maxBuffer` ni chaîne V8 globale, délai par défaut 30 min, `ADR-0005`), `closeStderr`, `resolve` et `extract`. Go, Rust (`--release`) et TypeScript (`tsc -p tsconfig.build.json`) sont compilés une fois; Python tourne avec `python -I -S`. `resolve` et `extract` extraient une révision git sous `.build/revisions/<sha>` via un index provisoire (`GIT_INDEX_FILE`), y compris lorsque le projet vit dans un sous-dossier du dépôt git (`FibPolyglotte/` dans `agbruneau/Fibonacci`), sans copier `CLAUDE.md` ni `.claude/` et sans altérer les worktrees.
- **Suite de contrat ([`contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts))** : exécute **6 vérifications `ORA`**, **15 tests de harnais** (`14` contrôles `HAR-1` à `HAR-11` dont `HAR-7` en 4 tests — un par commande de lancement — plus la sonde du fd 2 de `CLI-V04`), et **100 cas CLI** (`T01`–`T15`, `I01`–`I17` avec `I12`/`I13` à `10 000 000 001`, `A01`–`A20`, `L01`–`L16`, `D01`–`D11`, `H01`–`H11`, `U01`–`U06`, `V01`–`V04`), soit **121 tests par langage** et **421 tests au total** (`npm run contract`). Les contrôles `HAR-1` à `HAR-11` vérifient le harnais lui-même (absence d'enveloppeur shell, héritage/retrait d'`env`, commandes distinctes et exactes, validation de `--runs`, logique A/B, étanchéité vis-à-vis de `differentiel.ts`, extraction git en sous-dossier, diffusion `launchStream`, vérificateur streaming `echelle.ts` et garde-fous de `lancement`/`oracle`/`bench`).
- **Boucle différentielle ([`contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts))** : outil de recherche **hors contrat** (amendement [ADR-0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md), frontière gardée statiquement par `HAR-6`). Sans oracle ni vote majoritaire, elle projette `(code, stdout, stderr normalisé)` sur **4 dimensions** (575 entrées par défaut sous POSIX : `grammaire` 421, `valeurs` 91 incluant `10 000 000 001` hors-borne sans lancer `F(10B)`, `environnement` 56, `descripteurs` 7) et regroupe les sorties identiques. Un témoin interne s'exécute avant chaque recherche. Codes : `0` sans écart, `1` écart (seul verdict), `2` erreur d'usage, `3` témoin rouge ou erreur technique.
- **Banc d'essai ([`contracts/bench.ts`](../../FibPolyglotte/contracts/bench.ts))** : mesure **8 scénarios fixes** (`10`, `100000`, `1000000`, impair `999999`, `matrix 100000`, `iterative 100000`, `all 100000`, `--list 10000`), tour 0 écarté, médianes sur 11 exécutions par défaut. Le mode A/B apparié (`--contre REF`) alterne A et B sur **100 paires par défaut** (nombre pair obligatoire pour annuler l'effet d'ordre) et calcule la médiane des différences `B - A`. `--nettoyer` détache les jonctions `node_modules` avant de supprimer `.build/revisions/`.
- **Certification à l'échelle ([`contracts/echelle.ts`](../../FibPolyglotte/contracts/echelle.ts), `npm run echelle`)** : outil dédié **hors contrat** et isolé de `differentiel.ts` (`HAR-6`). Il exécute les implémentations en série via `launchStream` sur `1M`, `10M`, `100M`, `1B` et `10B`, et valide en mémoire constante `O(1)` (`X-1`, `X-3`, `X-4`, nombre de chiffres jusqu'à `2 089 876 403`, `top20`, `last20`, divisibilité par `F(2000)`, résidus `mod 1 000 000 007` et `mod 998 244 353`, parité `SHA-256` bit-à-bit).

```mermaid
flowchart TD
    subgraph Contracts ["Couche Contrat et Harnais (contracts/)"]
        GEN["generer_oracle.py (Binet, 600 chiffres)"] --> ORAFILE["b000045.txt (2 001 termes, ASCII LF)"]
        ORAFILE --> ORATS["oracle.ts (ORA-01 à ORA-06)"]
        ORATS --> CLITEST["cli.test.ts (6 ORA + 15 harnais + 100 CLI)"]
        ORATS --> ECHELLE["echelle.ts (streaming O(1), 1M..10B, SHA-256)"]
        LAUNCH["lancement.ts (build, launch, launchStream, resolve, extract)"] --> CLITEST
        LAUNCH --> BENCH["bench.ts (8 scénarios + A/B --contre REF)"]
        LAUNCH --> DIFF["differentiel.ts (575 entrées, 4 dimensions)"]
        LAUNCH --> ECHELLE
        CLITEST -.->|"HAR-6 : isolation stricte"| DIFF
    end

    subgraph GoImpl ["Go (go/, module fib)"]
        GOCLI["cmd/fib/main.go (Seam 2 CLI + streaming)"] --> GOLIB["fib.go + NTT 64b base 10^18 / 2^32"]
        GOTEST["Tests BIB-01..14 + PERF-GO"] --> GOLIB
        GOTEST --> GOCLI
    end

    subgraph RustImpl ["Rust (rust/, crate fib)"]
        RSCLI["src/main.rs (Seam 2 CLI + streaming)"] --> RSLIB["src/lib.rs + NTT 64b base 10^18 / 2^32"]
        RSTEST["Tests BIB-01..13 + PERF-RS"] --> RSLIB
        RSTEST --> RSCLI
    end

    subgraph TSImpl ["TypeScript (ts/)"]
        TSCLI["src/cli.ts (Seam 2 CLI, streaming >64 Mio)"] --> TSLIB["src/fib.ts + src/ntt.ts (NTT 32b base 10^8)"]
        TSTEST["Tests BIB-01..14 + PERF-TS"] --> TSLIB
        TSTEST --> TSCLI
    end

    subgraph PyImpl ["Python (python/)"]
        PYCLI["fib.py CLI (Seam 2, python -I -S, tranches 1 Mio)"] --> PYLIB["fib.py bib (int + Decimal libmpdec NTT)"]
        PYTEST["test_fib.py (BIB-01..14 + PERF-PY)"] --> PYLIB
        PYTEST --> PYCLI
    end

    LAUNCH --> GOCLI
    LAUNCH --> RSCLI
    LAUNCH --> TSCLI
    LAUNCH --> PYCLI
```

---

## 3. Conception comparée des 4 implémentations

Les quatre implémentations partagent la même forme structurelle (`parse`, `compute`, `run`/`main`, constante de comparaison `["fast", "iterative", "matrix"]`) et préservent l'identité distincte des trois algorithmes (`iterative`, `matrix`, `fast`) — vérifiée par des gardes d'aiguillage dans chaque langage.

| Dimension | Go ([`go/fib.go`](../../FibPolyglotte/go/fib.go)) | Rust ([`rust/src/lib.rs`](../../FibPolyglotte/rust/src/lib.rs)) | TypeScript ([`ts/src/fib.ts`](../../FibPolyglotte/ts/src/fib.ts)) | Python ([`python/fib.py`](../../FibPolyglotte/python/fib.py)) |
|---|---|---|---|---|
| **Fichiers prod (`wc -l`)** | `2 119` (`fib.go` 305, `ntt.go` 1 359, `decimal.go` 134, `main.go` 321) | `2 325` prod (`2 912` avec `#[cfg(test)]` : `lib.rs` 454, `ntt.rs` 1 634, `main.rs` 237) | `2 045` (`fib.ts` 154, `ntt.ts` 1 611, `cli.ts` 280) | `385` (`fib.py`) |
| **Lignes de tests (`wc -l`)** | `1 712` (`fib_test.go` 419, `fib_internal_test.go` 769, `main_test.go` 524) | `883` (`tests/` 296 + `#[cfg(test)]` 587) | `908` (`fib.test.ts` 417, `cli.test.ts` 491) | `1 142` (`test_fib.py`) |
| **Dépendances prod** | 0 (stdlib `go 1.26+`) | 1 directe (`num-bigint 0.5.1`) + 3 transitives (`num-integer`, `num-traits`, `autocfg`) | 0 runtime (`devDependencies`: `@types/node ^24.19.2`, `typescript ^7.0.2`) | 0 (stdlib `sys`, `time`; `decimal` et `os` paresseux) |
| **Grand entier & échelle `10B`** | `*big.Int` + NTT Montgomery 64b (3 premiers, CRT 192b, base `10¹⁸` / `2³²`) | `BigUint` + NTT Montgomery 64b (3 premiers base `10¹⁸` / 2 premiers base `2³²`, CRT 192b) | `bigint` + NTT Montgomery 32b mixte `{1,3,9}·2ᵏ` (3 premiers, base `10⁸`, `worker_threads` paresseux) | `int` + `decimal.Decimal` (`libmpdec`, NTT native base `10¹⁹`) |
| **`iterative`** | Sur place pré-alloué (`big.Word`) | `Vec<u64>` pré-alloués (`_addcarry_u64` / `carrying_add`) + `BigUint::new` | Tuple `[a, b] = [b, a + b]` (optimisé par JIT V8) | `a, b = b, a + b` sur `int` |
| **`matrix`** | Symétrique 3 coeffs, tampons pile, dernier bit impair par Cassini; NTT décimale aux grands `n` | Symétrique `QPower { p, q, r }`, tampons réutilisés, dernier bit impair par Cassini; NTT décimale aux grands `n` | Symétrique 3 coeffs, dernier bit impair par Cassini; NTT décimale dès `8M` | Symétrique 3 coeffs polymorphe (`int`/`Decimal`), dernier bit impair par Cassini |
| **`fast`** | GMP 2 carrés/bit, tampons pile; dernier bit pair et impair en 1 produit; NTT décimale dès `150K` | GMP non signé 2 carrés/bit, sur place; dernier bit pair et impair en 1 produit; NTT décimale dès `50K` | **Lucas** (`F(2k)=F(k)L(k)`, 1 produit impair) sous `8M`, puis **GMP** (2 carrés/bit) en NTT décimale dès `8M` | GMP polymorphe (`int`/`Decimal`) 2 carrés/bit; dernier bit pair et impair en 1 produit |
| **`fibList` (base 10)** | Limbes `uint64` base `10^18`, table `quads` paresseuse (`sync.Once`), `strings.Builder` unique | Limbes `u64` base `10^18`, `static QUADS` en `.rodata`, `Vec<String>` pré-alloué + `mem::forget` en CLI | Limbes `Int32Array` base `10^4` sans branche (`u >> 31`), `asciiTable()` mis en cache | `decimal.Decimal` exact dans un `localcontext(MAX_PREC, MAX_EMAX)`, liste pré-allouée |
| **Sortie & tamponnage** | Tampon unique 64 Kio `DecimalTerm.WriteTo` sur `stdout` (`bufio` 64 Kio pour `--list`) | `BufWriter` 64 Kio (`STDOUT_BUFFER`) + streaming direct `DecimalTerm` (0 alloc tas) | 1 seul `stdout.write(..., 'latin1')` ≤ 64 Mio (`PERF-TS-6`), tranches `16 Mio` `latin1` au-delà | Lots de 50 lignes (`--list`) + tranches `1 Mio` (`WRITE_CHUNK`) pour grand terme |
| **Échappement ASCII (F10)** | `%+q` (`fmt.Errorf`) | `escape_default()` | `replace(/[^\x20-\x7e]/gu, '?')` | `ascii(...)` + `reconfigure(encoding="ascii", newline="\n")` |
| **Cas `BIB` & gardes `PERF`** | `BIB-01..14` + `PERF-GO-1..20` (`20` gardes, `28` `Test*`) | `BIB-01..13` + `PERF-RS-1..22` (`22` gardes, `35` tests) | `BIB-01..14` + `PERF-TS-1..19` (`19` gardes, `6 112` tests) | `BIB-01..14` + `PERF-PY-1..36` (`36` gardes, `50` tests) |

### Points spécifiques relevés dans le code et les ADR

- **Go ([`go/fib.go`](../../FibPolyglotte/go/fib.go), [`go/cmd/fib/main.go`](../../FibPolyglotte/go/cmd/fib/main.go))** :
  - Zéro coût d'`init()` au démarrage : la table `quads [10_000]uint32` s'initialise par `sync.Once` au premier `FibList` ou `DecimalTerm` (`decimal.go`), et `run`/`runWith` (`computeBig`/`computeDecimal`) reçoivent `termFunc`/`decimalFunc` en paramètre plutôt qu'une `map` globale (`PERF-GO-7` vérifie via `GODEBUG=inittrace=1`, `PERF-GO-8` interdit `regexp`).
  - L'allocation unique du tampon `strings.Builder` (~10,5 Mo réservés à `n = 10 000`) découpé en sous-chaînes sans copie limite `FibList(5000)` à 6 allocations (`PERF-GO-4`).
  - Le dernier bit impair de `fast` est factorisé en un seul produit (`(2F(k) - F(k-1))(2F(k) + F(k-1)) + 2(-1)^k`, gardé par `PERF-GO-13`), et `PERF-GO-11` combine empreinte d'allocations à `n = 1023` et analyse AST (`go/parser`) pour interdire toute délégation croisée.
  - Sous l'[ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md), un moteur NTT Montgomery 64 bits à 3 premiers exacts (parallélisé par `sync.WaitGroup`, CRT incrémental 192 bits) calcule en base `10¹⁸` avec streaming direct `WriteTo` en CLI et en base `2³²` (`SetBits`) côté bibliothèque.
  - Compilé en binaire (`.build/fib[.exe]`) car `go run` écrase les codes de sortie non nuls en `1` et ajoute `exit status N` sur `stderr`.

- **Rust ([`rust/src/lib.rs`](../../FibPolyglotte/rust/src/lib.rs), [`rust/src/main.rs`](../../FibPolyglotte/rust/src/main.rs))** :
  - Le système de types élimine deux familles d'erreurs dans la bibliothèque : `n: u64` rend `BIB-14` sans objet, et `enum Algo` (avec `FromStr`) rend `fib` et `fib_list` infaillibles.
  - Le profil `release` active `lto = true` et `codegen-units = 1` dans [`rust/Cargo.toml`](../../FibPolyglotte/rust/Cargo.toml) (mesuré ~15 % plus rapide au démarrage et sur `matrix`).
  - `algorithm(algo) -> fn(u64) -> BigUint` isole l'aiguillage pour le contrôler par `std::ptr::fn_addr_eq` (`PERF-RS-13`); un crate de test dédié [`rust/tests/alloc.rs`](../../FibPolyglotte/rust/tests/alloc.rs) installe un `#[global_allocator]` compteur (`PERF-RS-9`, `PERF-RS-10` et `PERF-RS-21`, qui garde le zéro allocation tas de `DecimalTerm::write_to` et les plafonds `fast`/`matrix`).
  - Sous l'[ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md), un moteur NTT Montgomery 64 bits à 3 premiers exacts (parallélisé par `std::thread::scope`, CRT incrémental 192 bits, sans `rayon`) calcule en base `10¹⁸` avec écriture streaming directe via `QUADS` dans `BufWriter<StdoutLock>` (0 allocation tas) et en base `2³²` (2 premiers, `BigUint::new`) côté bibliothèque.
  - `main` lit `env::args_os()` (évite la panique sur arguments non UTF-8), ignore les erreurs d'écriture via `let _ =` et libère ~2 ms sur `--list 10000` ainsi que la libération des ~886 Mio de limbes `DecimalTerm` à `F(10^10)` en évitant de désallouer `output` avant sortie (`std::mem::forget(output)`).

- **TypeScript ([`ts/src/fib.ts`](../../FibPolyglotte/ts/src/fib.ts), [`ts/src/cli.ts`](../../FibPolyglotte/ts/src/cli.ts))** :
  - Emploie les identités de **Lucas** pour `fast` sous le seuil NTT, adaptées aux `BigInt` immuables de V8 (divisions exactes par décalage `>> 1n`, court-circuit du carré au dernier bit pair).
  - Sous l'[ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md), un moteur NTT Montgomery 32 bits mixte `{1, 3, 9} · 2ᵏ` en base `10⁸` (`Uint32Array`) contourne les limites V8 (`BigInt` 2³⁰ bits, `String` 536 870 888 caractères) et le piège bitwise 32 bits sur `n > 2³¹ − 1`, avec pool `worker_threads` + `SharedArrayBuffer` chargé paresseusement (coût 0 au démarrage) et streaming `stdout` au-delà de 64 Mio.
  - `Object.hasOwn(algos, algo)` protège contre les clés héritées du prototype (`toString`, `BIB-13`); `algos` est exporté en `Readonly<Record<...>>` (sans `Object.freeze` à l'exécution) pour `PERF-TS-10` et `PERF-TS-12`, qui vérifient aussi `toString()` des corps de fonctions contre toute délégation.
  - `run(args, io = processIo)` rend la CLI testable dans le processus avec horloge et flux injectables (`PERF-TS-7`, `PERF-TS-8`). `processIo` utilise `process.hrtime.bigint()` (évitant le chargement paresseux par `performance` de jusqu'à 11 modules internes, gardé par `PERF-TS-9`) et des accesseurs paresseux `get stdout()`/`get stderr()` (gardé par `PERF-TS-11`).
  - `tsconfig.json` impose `strict: true`, `erasableSyntaxOnly: true` et `verbatimModuleSyntax: true`; `tsconfig.build.json` émet dans `.build/ts/` pour supprimer le coût de dépouillement de types au lancement.

- **Python ([`python/fib.py`](../../FibPolyglotte/python/fib.py))** :
  - Architecture à **double seuil** pour contourner les goulots CPython (après `sys.set_int_max_str_digits(0)`) :
    1. Dès `DECIMAL_FROM = 170 000`, `compute` précharge `decimal` hors chronomètre (`PERF-PY-25`) et exécute `_fast`/`_matrix` en `Decimal` exact (`libmpdec`, base `10¹⁹`, NTT native jusqu'à `10B`, `str()` linéaire), sauf si `"iterative"` est présent.
    2. En deçà de `STR_FROM_BITS = 200 000` bits (soit jusqu'à `F(288 085)` inclus), `_text(x)` utilise un chemin court `str()` sous `SMALL_BITS = 3 322` bits puis découpe un `int` en arbre binaire par `divmod` via des puissances `5^k << k` (`CHUNK_DIGITS = 3 200`, feuilles `LEAF_DIGITS = 100`, gardé par `PERF-PY-36`) pour éviter l'import de `_pylong` (`re` + `decimal`, ~10 ms); au-delà (`iterative`/`all` dès `F(288 086)`), il bascule sur `str(x)` sous-quadratique (`PERF-PY-19`).
  - Sous l'[ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md), l'écriture d'un grand terme unique (`> 1 Mio`) passe par tranches `WRITE_CHUNK = 1 048 576` pour éliminer la copie `line + "\n"` de `2,09 Go` (ramenant la pointe E/S de `4,2 Go` à `2,09 Go`). Le parallélisme via `concurrent.interpreters` a été écarté après mesure empirique (`3,095 s` vs `3,083 s` séquentiel sur `_decimal`).
  - `_check_index` impose `type(n) is not int` pour rejeter `bool` (sous-classe d'`int`) et `float` (`BIB-14`).
  - Le bloc `__main__` remplace un `stdout`/`stderr` à `None` (fd fermé, `CLI-V04`) par `os.devnull` avec `import os` paresseux (`PERF-PY-23`, `PERF-PY-24`) et applique `reconfigure(encoding="ascii", newline="\n")` (`PERF-PY-20`, `PERF-PY-29`).

---

## 4. Porte qualité, méthodologie et reproductibilité

### Commandes de [`FibPolyglotte/package.json`](../../FibPolyglotte/package.json)

| Commande | Portée et étapes exactes |
|---|---|
| `npm run check:go` | `go -C go vet ./...` → `go -C go test ./...` → `node contracts/cli.test.ts go` |
| `npm run check:rust` | `cargo clippy --manifest-path rust/Cargo.toml --all-targets -- -D warnings` → `cargo test --manifest-path rust/Cargo.toml` → `node contracts/cli.test.ts rust` |
| `npm run check:ts` | `tsc --noEmit` → `node --test "ts/**/*.test.ts"` → `node contracts/cli.test.ts ts` |
| `npm run check:py` | `python -m unittest discover -s python` → `node contracts/cli.test.ts py` *(aucun analyseur statique configuré)* |
| `npm run check` | Enchaîne `check:go`, `check:rust`, `check:ts`, `check:py` |
| `npm run contract` | Compile Go/Rust/TS et joue les 421 tests du contrat sur les implémentations présentes |
| `npm run differentiel` | Recherche différentielle hors contrat (`--dimension`, `--jetons K`, `--revision REF`) |
| `npm run bench` | Banc 8 scénarios (`--runs N`, `--contre REF` en A/B apparié, `--nettoyer`) |
| `npm run echelle` | Certification streaming `O(1)` (`1M` à `10B`) et parité SHA-256 inter-langages ([ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)) |

### Prérequis et reproductibilité

- **Chaînes d'outils** : Go `1.26+`, Rust stable édition `2024` (sous Windows sans MSVC : `rustup override set stable-x86_64-pc-windows-gnu`, liée au chemin absolu du dossier), Node `^22.18` ou `>=24.2` (pour `import.meta.main`), Python `3.12+`. `.gitattributes` force LF sur le dépôt.
- **Vérifications consignées** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md)) : `npm run check` vert sous **Windows 11** (2026-12-09 : Go 1.27.4, Rust 1.99.1 GNU, Node 26.14.0, Python 3.14.10; 2026-11-07 : Go 1.26, Rust 1.98, Node 24.20, Python 3.14) et sous **Linux** (2026-10-14 : Go 1.26, Rust 1.97, Node 24.20, Python 3.13; suite Python également vérifiée sous Python 3.12.3).
- **Discipline d'ingénierie** :
  - **Traçabilité ADR** : 5 ADR dans [`docs/adr/`](../../FibPolyglotte/docs/adr/) ([0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md), [0002](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md), [0003](../../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md) caduque, [0004](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md), [0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)) avec amendements datés; glossaire normatif ([`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md)); catalogue TDD traçable par exigence ([`docs/cas-de-test.md`](../../FibPolyglotte/docs/cas-de-test.md) § 7).
  - **Boucle agentique documentée ([`CLAUDE.md`](../../FibPolyglotte/CLAUDE.md), [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md))** : orchestration séparée de l'implémentation (`fib-dev` ou workers en worktrees isolés), tests de mutation et vérificateurs adverses par exécution, revues systématiques et journalisation des décisions dans les ADR (les anciens rapports `*/audit.md` du 2026-10-14 ont été purgés en `e3d4869` au profit des gardes vivantes et de l'ADR-0005).

---

## 5. Mesures vérifiées dans le dépôt

### 5.1 Temps de réponse total sous Windows 11 (`npm run bench -- --runs 15`)

Source : [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md) § Résultats et [ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md) (médianes de 15 exécutions, temps total du processus en millisecondes, **avant optimisation → ADR-0004 → ADR-0005**, mesuré le 2026-12-09 sous Go 1.27.4, Rust 1.99.1 GNU, Node 26.14.0, Python 3.14.10 ; la colonne « avant » de Rust lance déjà le binaire compilé, sans les ~50 ms de `cargo run`).

| Scénario | Go (ms) | Rust (ms) | TypeScript (ms) | Python (ms) |
|---|---:|---:|---:|---:|
| petit (`10`) | 6,1 → 7,2 → **7,7** | 5,8 → 5,5 → **6,1** | 63,8 → 38,1 → **39,7** | 29,3 → 18,7 → **22,1** |
| terme `100000` (`fast`) | 6,7 → 7,3 → **8,2** | 7,0 → 5,9 → **6,2** | 69,2 → 39,6 → **40,9** | 33,9 → 21,3 → **24,9** |
| terme `1000000` (`fast`) | refusé → 21,8 → **13,7** | refusé → 29,1 → **10,5** | refusé → 59,7 → **65,4** | refusé → 38,1 → **44,1** |
| terme `999999` (`fast`, impair) | — → — → **13,9** | — → — → **10,6** | — → — → **66,7** | — → — → **46,3** |
| `--algo matrix 100000` | 7,9 → 7,3 → **8,2** | 8,5 → 6,2 → **6,4** | 67,6 → 40,1 → **40,0** | 40,9 → 21,9 → **24,6** |
| `--algo iterative 100000` | 88,1 → 23,0 → **39,4** | 42,2 → 31,7 → **36,0** | 109,6 → 82,9 → **99,1** | 88,2 → 77,2 → **86,4** |
| `--algo all 100000` | 73,5 → 23,8 → **40,6** | 45,4 → 32,5 → **38,2** | 110,1 → 83,1 → **97,7** | 95,3 → 77,0 → **86,9** |
| `--list 10000` | 78,6 → 23,2 → **21,5** | 107,2 → 25,2 → **23,5** | 206,3 → 71,8 → **67,4** | 229,2 → 65,3 → **70,4** |

- **Planchers de démarrage** : ~5 à 7 ms pour Go et Rust, ~15 à 22 ms pour Python (`-I -S`), ~36 à 40 ms pour Node (`.build/ts/cli.js`). L'A/B apparié contre `e3d4869` (16 paires) montre **−50,4 %** en Go (`16/16`) et **−70,3 %** en Rust (`16/16`) à `1 000 000` (et autant à `999 999`), sans régression au démarrage.
- **Avant seuils Python à `1 000 000`** : avec la seule borne relevée (208 988 chiffres), Python mettait **288 ms** (ramené à **38–44 ms** par le chemin `Decimal`).

### 5.2 Certification à l'échelle `1M`–`10B` (`npm run echelle`, 2026-12-09)

Exécution complète en série sur machine au repos (`8 min 03 s`, **20/20 PASS**, parité SHA-256 **4/4** à chaque échelle, divisibilité exacte par `F(2000)` et résidus `mod 1 000 000 007` / `mod 998 244 353` conformes; voir [ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)) — durée `--time` / total processus :

| Indice `N` | Chiffres | Go | Rust | TypeScript | Python | Empreinte SHA-256 certifiée (parité 4/4) |
|---:|---:|---:|---:|---:|---:|---|
| `1 000 000` | `208 988` | 5,8 ms / 18,7 ms | 4,6 ms / 13,2 ms | 3,9 ms / 68,5 ms | 16,1 ms / 51,3 ms | `4910cacc5301426acb02007430c3fc38d210674f0bea972e8d354a831a4af73d` |
| `10 000 000` | `2 089 877` | 24,4 ms / 49,3 ms | 21,8 ms / 44,0 ms | 447,0 ms / 511,5 ms | 154,1 ms / 202,3 ms | `1937a6d705d3577845d2d62f033e3dd8bfb4b867b9d9bacb7920f9379ff5acc5` |
| `100 000 000` | `20 898 764` | 184,5 ms / 343,9 ms | 225,6 ms / 378,4 ms | 1,65 s / 1,88 s | 2,38 s / 2,61 s | `381853f94833a5c817f979773a15b12aaf059679a298d4ccc27c22c41bf8de48` |
| `1 000 000 000` | `208 987 640` | 1,37 s / 2,76 s | 1,16 s / 2,55 s | 9,84 s / 11,38 s | 21,83 s / 23,58 s | `74a700b28ad2db0bbdc5eb14aa53ec0313872d6d328e889b28561d718e35720a` |
| `10 000 000 000` | `2 089 876 403` | 12,40 s / 25,27 s | 10,49 s / 23,88 s | 101,09 s / 115,88 s | 253,32 s / 270,49 s | `ba8ed1b4dbeb6c6d77e50f73171336f97eb9cc2716d1efc3215c382956e9b957` |

### 5.3 Mesures historiques complémentaires sous Linux

- **Horloge `process.hrtime` en TypeScript** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [ADR-0004](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md), Linux / Node 22.22, A/B apparié de 6 tours × 201 lancements) : gain de **−1,8 à −2,6 ms** (−4,0 % à −5,7 %) au démarrage.
- **Durée de calcul `--time 1000000` (historique 2026-10-14, Linux, médianes sur 7 lancements)** : **Go 5,7 ms**, **Rust 8,1 ms**, **TypeScript 8,6 ms**, **Python 31,6 ms**.
- **Dernier bit impair de `fast` en Go à `999999` (historique 2026-10-14, Linux / Go 1.26.0, A/B apparié hors banc sur `--time`)** : **−1,10 ms (−15,6 %)** en passant de deux carrés à un produit.

### 5.4 Comptages de vérification et d'audit

- **Suite de contrat** : **421 tests** au total (`6` ORA + `15` harnais dont `14` `HAR-1` à `HAR-11` et `1` sonde fd 2 `CLI-V04` + `4 × 100` CLI incluant `CLI-T15` à `10 000 000`; sous Windows, `CLI-V04` et sa sonde fd 2 sont sautés).
- **Tests de garde `PERF` et lignes de code (`wc -l`)** : **97 gardes `PERF`** (**20** Go `PERF-GO-1..20`, **22** Rust `PERF-RS-1..22`, **19** TypeScript `PERF-TS-1..19`, **36** Python `PERF-PY-1..36`), **4 645 lignes de tests** (`1 712` Go, `883` Rust incluant `587` `#[cfg(test)]`, `908` TS, `1 142` Python; plus `1 297` lignes dans `contracts/cli.test.ts`) et **6 874 lignes de production** cumulées sur les quatre langages (`2 119` Go, `2 325` Rust hors `#[cfg(test)]`, `2 045` TS, `385` Python; plus `1 292` lignes TS dans `contracts/`).
- **Audits et mutations** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md)) : l'audit en 8 dimensions (2026-10-11) a produit **233 constats** (dont 36 réfutés), **0 erreur de calcul** et 1 seul écart au contrat (`PYTHONIOENCODING`, corrigé); l'épreuve de mutation (2026-10-11) a tué **57 mutants sur 64**; la recherche différentielle (~170 000 entrées, 2026-10-12) a révélé l'écart `stderr` fermé de Python (`CLI-V04`); l'audit multi-langages ADR-0005 (2026-12-09) a ajouté 27 nouvelles gardes `PERF`, `HAR-9..11` et certifié `1M`–`10B` à 100 %.

---

## 6. Forces, limites et compromis architecturaux

### Forces

- **Zéro défaut partagé** : l'indépendance complète des quatre implémentations ([ADR-0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) rend les comparaisons différentielles et la parité SHA-256 à 10 milliards authentiquement discriminantes.
- **Vérification rigoureuse et non tautologique** : contrat vérifié à l'octet, oracle contrôlé par la définition mathématique, propriétés indépendantes (Pisano en `O(1)`, divisibilité par `F(2000)`, Cassini, résidus `mod 1 000 000 007` et `mod 998 244 353`), harnais auto-vérifié (`HAR-1` à `HAR-11`) et certification streaming `O(1)` jusqu'à `10B`.
- **Métrologie disciplinée** : séparation nette entre banc ordinaire, A/B apparié alterné en nombre pair pour trancher les gains de démarrage, isolation stricte de la boucle différentielle (`HAR-6`) et certification d'échelle en série (`npm run echelle`).
- **Documentation vérifiée par l'exécution** : les décisions et alternatives réfutées (dont `concurrent.interpreters` en Python dans l'[ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md)) ainsi que le journal [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md) documentent autant les échecs que les succès.

### Limites et compromis

- **Coût de duplication ×4** : toute évolution du contrat, d'une borne ou d'une option doit être répliquée et testée quatre fois, ce qui rend le modèle adapté à une petite surface fonctionnelle mais coûteux à étendre.
- **Compromis de l'échelle `10B` en stdlib pure ([ADR-0005](../../FibPolyglotte/docs/adr/0005-echelle-10-milliards-et-ntt-decimal.md))** : atteindre `N ≤ 10 000 000 000` (2,09 milliards de chiffres) sans dépendance native (ni GMP ni `rayon`) exige des moteurs NTT décimaux multi-cœurs écrits à la main en Go, Rust et TypeScript (et le streaming `stdout` dans les quatre langages), augmentant sensiblement le volume de code; côté Python, `libmpdec` reste monothread (`concurrent.interpreters` s'est révélé sans gain mesuré). `iterative` reste en `O(n²)` par contrat (F2).
- **Coût de maintenance des gardes blanches (`PERF-*`)** : les gardes restent souvent couplées aux détails internes (inspection AST `go/parser`, `Function.prototype.toString()`, `co_names`, `process.moduleLoadList`, allocateur global Rust).
- **Couverture Windows partielle** : `CLI-V04` et la dimension `descripteurs` de `differentiel.ts` sont sautés sous Windows (absence de fermeture native du fd 2 dans `spawnSync`), compensés uniquement par `PERF-PY-23`; l'override `rustup` GNU dépend du chemin absolu du dossier.
- **Lacunes d'outillage et d'intégration monorepo** : pas d'analyseur statique configuré dans `check:py`; aucune CI GitHub Actions active à la racine du monorepo; l'A/B du banc (`--contre REF`) n'apparie que le temps total et non encore la durée `--time`; le `PRD.md` et l'historique d'issues (`agbruneau/Fib#…`) ne vivent plus localement mais dans le dépôt d'origine `agbruneau/FiboPolyGlotte`.
