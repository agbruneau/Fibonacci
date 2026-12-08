# Approche 2 — Fib (`FibPolyglotte/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · **Approche 2 — FibPolyglotte (ici)** · [Approche 3 — FibGPU](approche-3-fibgpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)
>
> **Sources internes** · [Racine du monorepo](../../README.md) · [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md) · [`contracts/README.md`](../../FibPolyglotte/contracts/README.md) · [`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md)

## 1. Rôle et philosophie architecturale

[`FibPolyglotte/`](../../FibPolyglotte/README.md) (projet **Fib**, issu de `agbruneau/FiboPolyGlotte@18877d5`, anciennement `agbruneau/Fib`) implémente une même CLI de calcul exact de la suite de Fibonacci **quatre fois** — en **Go**, **Rust**, **TypeScript** et **Python** — **sans aucun code partagé** : ni noyau FFI, ni WASM, ni cgo, ni génération de code ([ADR-0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)).

### Intention et trajectoire

- **Terrain d'essai méthodologique** : Fib reprend un sous-ensemble fonctionnel de FibCalc (`FibCPU/`) afin d'éprouver, avec Claude Code, le flux des skills d'ingénierie de Matt Pocock (du PRD jusqu'à `/code-review`, documenté dans [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md)). Un noyau partagé réduirait trois langages à de simples adaptateurs et masquerait l'objet même de l'expérience.
- **Unification par contrat et oracle uniquement** : les quatre implémentations ne se rejoignent que sur deux artefacts externes — un contrat CLI vérifié à l'octet près et une table oracle indépendante des algorithmes ([`contracts/b000045.txt`](../../FibPolyglotte/contracts/b000045.txt)).
- **Bascule vers le temps de réponse** : la cible initiale de brièveté (~200 lignes par langage, [ADR-0003](../../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md)) a été remplacée par l'[ADR-0004](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md). Désormais, le temps de réponse total (démarrage du processus + calcul + conversion décimale) prime, sans dépendance native externe (GMP reste exclu) et sans parallélisme, avec un commentaire d'une ligne justifiant chaque optimisation.
- **Architecture à deux *seams* (frontières)** :
  1. **Seam 1 (bibliothèque)** : expose `fib(n, algo)` et `fibList(n)` (noms idiomatiques par langage), sans borne supérieure sur `n`.
  2. **Seam 2 (adaptateur CLI mince)** : porte la grammaire manuelle des arguments ([ADR-0002](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md)), les bornes (`N ≤ 1 000 000` pour un terme, `N ≤ 10 000` pour une liste), la comparaison (`--algo all`), la mesure (`--time`) et le formatage ASCII/LF.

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
- **Attendus non tautologiques au-delà de 2 000** : interdiction de recalculer un attendu avec l'algorithme testé. `CLI-T12` (`100000`) et `CLI-T13` (`1000000`) vérifient le nombre exact de chiffres (`20 899` et `208 988`), les congruences issues des périodes de Pisano (`mod 2048` et `mod 1000`) et la divisibilité par `F(2000)` lu dans l'oracle (qui détecte toute altération d'un bloc de moins de 416 chiffres); `BIB-09` vérifie l'identité de Cassini `F(n-1)·F(n+1) - F(n)² = (-1)ⁿ`.

### 2.3 Harnais unifié, boucle différentielle et banc d'essai

- **Point de lancement unique ([`contracts/lancement.ts`](../../FibPolyglotte/contracts/lancement.ts), 162 lignes)** : centralise `IDS`, `present`, `build`, `command`, `launch`, `closeStderr`, `resolve` et `extract`. Go, Rust (`--release`) et TypeScript (`tsc -p tsconfig.build.json`) sont compilés une fois; Python tourne avec `python -I -S`. `resolve` et `extract` extraient une révision git sous `.build/revisions/<sha>` via un index provisoire (`GIT_INDEX_FILE`), y compris lorsque le projet vit dans un sous-dossier du dépôt git (`FibPolyglotte/` dans `agbruneau/Fibonacci`), sans copier `CLAUDE.md` ni `.claude/` et sans altérer les worktrees.
- **Suite de contrat ([`contracts/cli.test.ts`](../../FibPolyglotte/contracts/cli.test.ts), 906 lignes)** : exécute **6 vérifications `ORA`**, **12 contrôles du harnais** (`HAR-1` à `HAR-8`, dont `HAR-7` en 4 tests — un par commande de lancement — et la sonde du fd 2 de `CLI-V04`), et **99 cas CLI** (`T01`–`T14`, `I01`–`I17`, `A01`–`A20`, `L01`–`L16`, `D01`–`D11`, `H01`–`H11`, `U01`–`U06`, `V01`–`V04`), soit **117 tests par langage** et **414 tests au total** (`npm run contract`). Les contrôles `HAR-1` à `HAR-8` vérifient le harnais lui-même (absence d'enveloppeur shell, héritage/retrait d'`env`, commandes distinctes et exactes, validation de `--runs`, logique A/B, étanchéité vis-à-vis de `differentiel.ts`, extraction git en sous-dossier).
- **Boucle différentielle ([`contracts/differentiel.ts`](../../FibPolyglotte/contracts/differentiel.ts), 322 lignes)** : outil de recherche **hors contrat** (amendement [ADR-0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md), frontière gardée statiquement par `HAR-6`). Sans oracle ni vote majoritaire, elle projette `(code, stdout, stderr normalisé)` sur **4 dimensions** (575 entrées par défaut sous POSIX : `grammaire` 421, `valeurs` 91, `environnement` 56, `descripteurs` 7) et regroupe les sorties identiques. Un témoin interne (éprouvé par 53 mutants) s'exécute avant chaque recherche. Codes : `0` sans écart, `1` écart (seul verdict), `2` erreur d'usage, `3` témoin rouge ou erreur technique.
- **Banc d'essai ([`contracts/bench.ts`](../../FibPolyglotte/contracts/bench.ts), 241 lignes)** : mesure **8 scénarios fixes** (`10`, `100000`, `1000000`, impair `999999`, `matrix 100000`, `iterative 100000`, `all 100000`, `--list 10000`), tour 0 écarté, médianes sur 11 exécutions par défaut. Le mode A/B apparié (`--contre REF`) alterne A et B sur **100 paires par défaut** (nombre pair obligatoire pour annuler l'effet d'ordre) et calcule la médiane des différences `B - A`. `--nettoyer` détache les jonctions `node_modules` avant de supprimer `.build/revisions/`.

```mermaid
flowchart TD
    subgraph Contracts ["Couche Contrat et Harnais (contracts/)"]
        GEN["generer_oracle.py (Binet, 600 chiffres)"] --> ORAFILE["b000045.txt (2 001 termes, ASCII LF)"]
        ORAFILE --> ORATS["oracle.ts (ORA-01 à ORA-06)"]
        ORATS --> CLITEST["cli.test.ts (99 cas CLI + 12 HAR)"]
        LAUNCH["lancement.ts (build, launch, resolve, extract)"] --> CLITEST
        LAUNCH --> BENCH["bench.ts (8 scénarios + A/B --contre REF)"]
        LAUNCH --> DIFF["differentiel.ts (575 entrées, 4 dimensions)"]
        CLITEST -.->|"HAR-6 : isolation stricte"| DIFF
    end

    subgraph GoImpl ["Go (go/, module fib)"]
        GOCLI["cmd/fib/main.go (Seam 2 CLI)"] --> GOLIB["fib.go (Seam 1 : math/big + base 10^18)"]
        GOTEST["Tests BIB-01..14 + PERF-GO-1..13"] --> GOLIB
        GOTEST --> GOCLI
    end

    subgraph RustImpl ["Rust (rust/, crate fib)"]
        RSCLI["src/main.rs (Seam 2 CLI)"] --> RSLIB["src/lib.rs (Seam 1 : num-bigint + base 10^18)"]
        RSTEST["Tests BIB-01..13 + PERF-RS-1..14"] --> RSLIB
        RSTEST --> RSCLI
    end

    subgraph TSImpl ["TypeScript (ts/)"]
        TSCLI["src/cli.ts (Seam 2 CLI, run injectable)"] --> TSLIB["src/fib.ts (Seam 1 : bigint Lucas + base 10^4)"]
        TSTEST["Tests BIB-01..14 + PERF-TS-1..12"] --> TSLIB
        TSTEST --> TSCLI
    end

    subgraph PyImpl ["Python (python/)"]
        PYCLI["fib.py CLI (Seam 2, python -I -S)"] --> PYLIB["fib.py bib (Seam 1 : int + Decimal >= 170 000)"]
        PYTEST["test_fib.py (BIB-01..14 + PERF-PY-1..31)"] --> PYLIB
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

| Dimension | Go ([`go/`](../../FibPolyglotte/go/audit.md)) | Rust ([`rust/`](../../FibPolyglotte/rust/audit.md)) | TypeScript ([`ts/`](../../FibPolyglotte/ts/audit.md)) | Python ([`python/`](../../FibPolyglotte/python/audit.md)) |
|---|---|---|---|---|
| **Fichiers prod (`wc -l`)** | `fib.go` (208) + `cmd/fib/main.go` (186) = **394** | `src/lib.rs` (191 prod / 251 total) + `src/main.rs` (149 prod / 318 total) = **340 prod** (569 `src/`) | `src/fib.ts` (129) + `src/cli.ts` (141) = **270** | `fib.py` (unique) = **270** |
| **Lignes de tests (`wc -l`)** | **982** (3 fichiers) | **464** (229 unitaires dans `src/` + 235 dans `tests/`) | **569** (2 fichiers) | **977** (`test_fib.py`) |
| **Dépendances prod** | 0 (stdlib `go 1.26`) | 1 directe (`num-bigint 0.5.1`) + 3 transitives (`num-integer`, `num-traits`, `autocfg`) | 0 runtime (`devDependencies`: `@types/node ^24.19.2`, `typescript ^7.0.2`) | 0 (stdlib `sys`, `time`; `decimal` et `os` paresseux) |
| **Grand entier** | `*big.Int` (`math/big`) | `BigUint` (`num-bigint` 0.5.1) | `bigint` natif (V8) | `int` natif + `decimal.Decimal` (`libmpdec`) |
| **`iterative`** | Sur place pré-alloué (`big.Word`, 4 allocs à `n=20 000`) | Sur place (`a += &b` + `swap`, 16 allocs à `n=20 000`) | Tuple `[a, b] = [b, a + b]` (optimisé par JIT V8) | `a, b = b, a + b` sur `int` |
| **`matrix`** | Symétrique 3 coeffs, 3 carrés/bit, dernier bit seul | Symétrique `QPower { p, q, r }`, 3 carrés/bit, dernier bit seul | Symétrique 3 coeffs, 3 carrés/bit, dernier bit seul | Symétrique 3 coeffs polymorphe (`int` ou `Decimal`), dernier bit seul |
| **`fast`** | GMP 2 carrés/bit; dernier bit pair et impair en 1 produit | GMP non signé 2 carrés/bit; dernier bit pair et impair en 1 produit | **Lucas** (`F(2k)=F(k)L(k)`, 1 produit + 1 carré/bit); dernier bit pair en 1 produit | GMP polymorphe (`int`/`Decimal`) 2 carrés/bit; dernier bit pair et impair en 1 produit |
| **`fibList` (base 10)** | Limbes `uint64` base `10^18`, table `quads` paresseuse (`sync.Once`), `strings.Builder` unique (6 allocs) | Limbes `u64` base `10^18`, `static QUADS` en `.rodata`, `Vec<String>` + `mem::forget` en CLI | Limbes `Int32Array` base `10^4` sans branche (`u >> 31`), encodage ASCII `Uint32Array`/`Buffer` fusionné | `decimal.Decimal` exact dans un `localcontext(MAX_PREC, MAX_EMAX)` |
| **Sortie & tamponnage** | `bufio.Writer` 64 Kio (160 appels `Write` pour `--list 10000`) | `BufWriter` 64 Kio (`STDOUT_BUFFER`) + `std::mem::forget(lines)` | 1 seul `stdout.write(..., 'latin1')` + getters paresseux | Lots de 50 lignes (`LINES_PER_WRITE`) + `stdout.flush()` |
| **Échappement ASCII (F10)** | `%+q` (`fmt.Errorf`) | `escape_default()` | `replace(/[^\x20-\x7e]/gu, '?')` | `ascii(...)` + `reconfigure(encoding="ascii", newline="\n")` |
| **Cas `BIB` & gardes `PERF`** | `BIB-01..14` + **13** `PERF-GO` | `BIB-01..13` (`BIB-14` exclu par `u64`) + **14** `PERF-RS` | `BIB-01..14` (`toString` inclus) + **12** `PERF-TS` | `BIB-01..14` (`0.0`, `True` inclus) + **31** `PERF-PY` |

### Points spécifiques relevés dans le code, les ADR et les audits

- **Go ([`go/fib.go`](../../FibPolyglotte/go/fib.go), [`go/cmd/fib/main.go`](../../FibPolyglotte/go/cmd/fib/main.go), [`go/audit.md`](../../FibPolyglotte/go/audit.md))** :
  - Zéro coût d'`init()` au démarrage : la table `quads [10_000]uint32` s'initialise par `sync.Once` au premier `FibList`, et `run`/`compute` reçoivent `termFunc` en paramètre plutôt qu'une `map` globale (`PERF-GO-7` vérifie via `GODEBUG=inittrace=1`, `PERF-GO-8` interdit `regexp`).
  - L'allocation unique du tampon `strings.Builder` (~10,5 Mo réservés à `n = 10 000`) découpé en sous-chaînes sans copie limite `FibList(5000)` à 6 allocations (`PERF-GO-4`).
  - Depuis le suivi d'audit du 2026-10-14, le dernier bit impair de `fast` a été factorisé en un seul produit (`(2F(k) - F(k-1))(2F(k) + F(k-1)) + 2(-1)^k`, gardé par `PERF-GO-13`), et `PERF-GO-11` combine empreinte d'allocations à `n = 1023` et analyse AST (`go/parser`) pour interdire toute délégation croisée.
  - Compilé en binaire (`.build/fib[.exe]`) car `go run` écrase les codes de sortie non nuls en `1` et ajoute `exit status N` sur `stderr`.

- **Rust ([`rust/src/lib.rs`](../../FibPolyglotte/rust/src/lib.rs), [`rust/src/main.rs`](../../FibPolyglotte/rust/src/main.rs), [`rust/audit.md`](../../FibPolyglotte/rust/audit.md))** :
  - Le système de types élimine deux familles d'erreurs dans la bibliothèque : `n: u64` rend `BIB-14` sans objet, et `enum Algo` (avec `FromStr`) rend `fib` et `fib_list` infaillibles.
  - Le profil `release` active `lto = true` et `codegen-units = 1` dans [`rust/Cargo.toml`](../../FibPolyglotte/rust/Cargo.toml) (commenté comme mesuré ~15 % plus rapide au démarrage et sur `matrix`).
  - `algorithm(algo) -> fn(u64) -> BigUint` isole l'aiguillage pour le contrôler par `std::ptr::fn_addr_eq` (`PERF-RS-13`); un crate de test dédié [`rust/tests/alloc.rs`](../../FibPolyglotte/rust/tests/alloc.rs) installe un `#[global_allocator]` compteur (`PERF-RS-9`, `PERF-RS-10`).
  - `main` lit `env::args_os()` (évite la panique sur arguments non UTF-8), ignore les erreurs d'écriture via `let _ =` et libère ~2 ms sur `--list 10000` en évitant de désallouer les 10 001 `String` avant sortie (`std::mem::forget(lines)`).

- **TypeScript ([`ts/src/fib.ts`](../../FibPolyglotte/ts/src/fib.ts), [`ts/src/cli.ts`](../../FibPolyglotte/ts/src/cli.ts), [`ts/audit.md`](../../FibPolyglotte/ts/audit.md))** :
  - Seule implémentation à employer les identités de **Lucas** pour `fast`, adaptées aux `BigInt` immuables de V8 (divisions exactes par décalage `>> 1n`, court-circuit du carré au dernier bit pair).
  - `Object.hasOwn(algos, algo)` protège contre les clés héritées du prototype (`toString`, `BIB-13`); `algos` est exporté en `Readonly<Record<...>>` (sans `Object.freeze` à l'exécution) pour `PERF-TS-10` et `PERF-TS-12`, qui vérifient aussi `toString()` des corps de fonctions contre toute délégation.
  - `run(args, io = processIo)` rend la CLI testable dans le processus avec horloge et flux injectables (`PERF-TS-7`, `PERF-TS-8`). `processIo` utilise `process.hrtime.bigint()` (évitant le chargement paresseux par `performance` de jusqu'à 11 modules internes, gardé par `PERF-TS-9`) et des accesseurs paresseux `get stdout()`/`get stderr()` (gardé par `PERF-TS-11`).
  - `tsconfig.json` impose `strict: true`, `erasableSyntaxOnly: true` et `verbatimModuleSyntax: true`; `tsconfig.build.json` émet dans `.build/ts/` pour supprimer le coût de dépouillement de types au lancement.

- **Python ([`python/fib.py`](../../FibPolyglotte/python/fib.py), [`python/audit.md`](../../FibPolyglotte/python/audit.md))** :
  - Architecture à **double seuil** pour contourner les goulots CPython (après `sys.set_int_max_str_digits(0)`) :
    1. Dès `DECIMAL_FROM = 170_000`, `compute` précharge `decimal` hors chronomètre (`PERF-PY-25`) et exécute `_fast`/`_matrix` en `Decimal` exact (`libmpdec`, base `10^19`, NTT, `str()` en ~0,5 ms contre ~54 ms pour `int` à `1 000 000`, `PERF-PY-28`), sauf si `"iterative"` est présent.
    2. En deçà de `STR_FROM_BITS = 200_000` bits (soit jusqu'à `F(288 085)` inclus), `_text(x)` découpe un `int` par tranches de `1000` chiffres via `divmod` pour éviter l'import de `_pylong` (`re` + `decimal`, ~10 ms); au-delà (`iterative`/`all` dès `F(288 086)`), il bascule sur `str(x)` sous-quadratique (`PERF-PY-19`).
  - `_check_index` impose `type(n) is not int` pour rejeter `bool` (sous-classe d'`int`) et `float` (`BIB-14`).
  - Le bloc `__main__` remplace un `stdout`/`stderr` à `None` (fd fermé, `CLI-V04`) par `os.devnull` avec `import os` paresseux (`PERF-PY-23`, `PERF-PY-24`) et applique `reconfigure(encoding="ascii", newline="\n")` (`PERF-PY-20`, `PERF-PY-29`). Un défaut Windows du témoin `PERF-PY-23` (qui attendait `\n` au lieu de `os.linesep` sur les flux bruts CPython) a été corrigé le 2026-10-14 et revérifié vert sous Windows 11 le 2026-11-07.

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
| `npm run contract` | Compile Go/Rust/TS et joue les 414 tests du contrat sur les implémentations présentes |
| `npm run differentiel` | Recherche différentielle hors contrat (`--dimension`, `--jetons K`, `--revision REF`) |
| `npm run bench` | Banc 8 scénarios (`--runs N`, `--contre REF` en A/B apparié, `--nettoyer`) |

### Prérequis et reproductibilité

- **Chaînes d'outils** : Go `1.26+`, Rust stable édition `2024` (sous Windows sans MSVC : `rustup override set stable-x86_64-pc-windows-gnu`, liée au chemin absolu du dossier), Node `^22.18` ou `>=24.2` (pour `import.meta.main`), Python `3.12+`. `.gitattributes` force LF sur le dépôt.
- **Vérifications consignées** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md)) : `npm run check` vert sous **Windows 11** (2026-11-07 : Go 1.26, Rust 1.98, Node 24.20, Python 3.14) et sous **Linux** (2026-10-14 : Go 1.26, Rust 1.97, Node 24.20, Python 3.13; suite Python également vérifiée sous Python 3.12.3).
- **Discipline d'ingénierie** :
  - **Traçabilité ADR** : 4 ADR dans [`docs/adr/`](../../FibPolyglotte/docs/adr/) ([0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md), [0002](../../FibPolyglotte/docs/adr/0002-analyse-manuelle-des-arguments.md), [0003](../../FibPolyglotte/docs/adr/0003-taille-de-l-implementation-go.md) caduque, [0004](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md)) avec amendements datés; glossaire normatif ([`CONTEXT.md`](../../FibPolyglotte/CONTEXT.md)); catalogue TDD traçable par exigence ([`docs/cas-de-test.md`](../../FibPolyglotte/docs/cas-de-test.md) § 7).
  - **Boucle agentique documentée ([`CLAUDE.md`](../../FibPolyglotte/CLAUDE.md), [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md))** : orchestration séparée de l'implémentation (`fib-dev` en worktree isolé), tests de mutation et vérificateurs adverses par exécution, revues `/code-review` systématiques, et section § 7 d'errata vérifiés ajoutée à chacun des quatre `audit.md`.

---

## 5. Mesures vérifiées dans le dépôt

### 5.1 Temps de réponse total sous Windows 11 (`npm run bench -- --runs 15`)

Source : [`FibPolyglotte/README.md`](../../FibPolyglotte/README.md) § Résultats (médianes de 15 exécutions, temps total du processus en millisecondes, **avant optimisation → final** ; la colonne « avant » de Rust lance déjà le binaire compilé, sans les ~50 ms de `cargo run`).

| Scénario | Go (ms) | Rust (ms) | TypeScript (ms) | Python (ms) |
|---|---:|---:|---:|---:|
| petit (`10`) | 6,1 → 7,2 | 5,8 → 5,5 | 63,8 → 38,1 | 29,3 → 18,7 |
| terme `100000` (`fast`) | 6,7 → 7,3 | 7,0 → 5,9 | 69,2 → 39,6 | 33,9 → 21,3 |
| terme `1000000` (`fast`) | refusé → 21,8 | refusé → 29,1 | refusé → 59,7 | refusé → 38,1 |
| `--algo matrix 100000` | 7,9 → 7,3 | 8,5 → 6,2 | 67,6 → 40,1 | 40,9 → 21,9 |
| `--algo iterative 100000` | 88,1 → 23,0 | 42,2 → 31,7 | 109,6 → 82,9 | 88,2 → 77,2 |
| `--algo all 100000` | 73,5 → 23,8 | 45,4 → 32,5 | 110,1 → 83,1 | 95,3 → 77,0 |
| `--list 10000` | 78,6 → 23,2 | 107,2 → 25,2 | 206,3 → 71,8 | 229,2 → 65,3 |

- **Planchers de démarrage** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md)) : ~5 à 7 ms pour Go et Rust, ~15 ms pour Python (`-I -S`), ~36 ms pour Node (`.build/ts/cli.js`). Le 8ᵉ scénario (`999999`, ajouté le 2026-10-14) n'a pas encore de mesure Windows consignée.
- **Avant seuils Python à `1 000 000`** : avec la seule borne relevée (208 988 chiffres), Python mettait **288 ms** (ramené à **38,1 ms** par le chemin `Decimal`).

### 5.2 Mesures complémentaires sous Linux

- **Horloge `process.hrtime` en TypeScript** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [ADR-0004](../../FibPolyglotte/docs/adr/0004-performance-du-calcul.md), Linux / Node 22.22, A/B apparié de 6 tours × 201 lancements) : gain de **−1,8 à −2,6 ms** (−4,0 % à −5,7 %) au démarrage.
- **Durée de calcul `--time 1000000`** ([`ts/audit.md`](../../FibPolyglotte/ts/audit.md) § 7.2, Linux, médianes sur 7 lancements) : **Go 5,7 ms**, **Rust 8,1 ms**, **TypeScript 8,6 ms**, **Python 31,6 ms**.
- **Dernier bit impair de `fast` en Go à `999999`** ([`go/audit.md`](../../FibPolyglotte/go/audit.md) § 7.1, Linux / Go 1.26.0, A/B apparié hors banc sur `--time`) : **−1,10 ms (−15,6 %)** en passant de deux carrés à un produit.

### 5.3 Comptages de vérification et d'audit

- **Suite de contrat** : **414 tests** au total (`6` ORA + `12` harnais + `4 × 99` CLI; sous Windows, `CLI-V04` et sa sonde fd 2 sont sautés).
- **Tests de garde `PERF`** : **70 gardes** au total (`13` Go, `14` Rust, `12` TypeScript, `31` Python), pour **2 992 lignes** de tests par langage et **1 700 lignes** de contrat/harnais contre **1 274 lignes** de code de production cumulé (394 Go + 340 Rust + 270 TS + 270 Python).
- **Audits et mutations** ([`FibPolyglotte/README.md`](../../FibPolyglotte/README.md), [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md)) : l'audit en 8 dimensions (2026-10-11) a produit **233 constats** (dont 36 réfutés), **0 erreur de calcul** et 1 seul écart au contrat (`PYTHONIOENCODING`, corrigé); l'épreuve de mutation (2026-10-11) a tué **57 mutants sur 64**; la recherche différentielle (~170 000 entrées, 2026-10-12) a révélé l'écart `stderr` fermé de Python (`CLI-V04`).

---

## 6. Forces, limites et compromis architecturaux

### Forces

- **Zéro défaut partagé** : l'indépendance complète des quatre implémentations ([ADR-0001](../../FibPolyglotte/docs/adr/0001-implementations-independantes.md)) rend les comparaisons différentielles authentiquement discriminantes.
- **Vérification rigoureuse et non tautologique** : contrat vérifié à l'octet, oracle contrôlé par la définition mathématique, propriétés indépendantes (Pisano, divisibilité par `F(2000)`, Cassini) et harnais auto-vérifié (`HAR-1` à `HAR-8`).
- **Métrologie disciplinée** : séparation nette entre banc ordinaire et A/B apparié alterné en nombre pair pour trancher les gains de démarrage de quelques millisecondes; isolation stricte de la boucle différentielle (`HAR-6`).
- **Documentation vérifiée par l'exécution** : les errata explicites (§ 7 des `audit.md`) et le journal [`docs/exploration.md`](../../FibPolyglotte/docs/exploration.md) documentent autant les échecs et réfutations que les succès.

### Limites et compromis

- **Coût de duplication ×4** : toute évolution du contrat, d'une borne ou d'une option doit être répliquée et testée quatre fois, ce qui rend le modèle adapté à une petite surface fonctionnelle mais coûteux à étendre.
- **Plafond de calcul volontaire** : borné à `N ≤ 1 000 000` (et `10 000` pour `--list`), sans parallélisme ni bibliothèque native (GMP) : l'objectif est le temps de réponse d'une CLI légère, pas le calcul massif de centaines de millions d'indices.
- **Coût de maintenance des gardes blanches (`PERF-*`)** : pour verrouiller 1 274 lignes de production, le dépôt entretient 70 gardes souvent couplées aux détails internes (inspection AST `go/parser`, `Function.prototype.toString()`, `co_names`, `process.moduleLoadList`, allocateur global Rust).
- **Couverture Windows partielle** : `CLI-V04` et la dimension `descripteurs` de `differentiel.ts` sont sautés sous Windows (absence de fermeture native du fd 2 dans `spawnSync`), compensés uniquement par `PERF-PY-23`; l'override `rustup` GNU dépend du chemin absolu du dossier.
- **Lacunes d'outillage et d'intégration monorepo** : pas d'analyseur statique configuré dans `check:py`; aucune CI GitHub Actions active à la racine du monorepo; l'A/B du banc (`--contre REF`) n'apparie que le temps total et non encore la durée `--time`; le `PRD.md` et l'historique d'issues (`agbruneau/Fib#…`) ne vivent plus localement mais dans le dépôt d'origine `agbruneau/FiboPolyGlotte`.
