# Rapport d'audit exhaustif — `FibPolyglotte/`

Audit de bout en bout et remédiation du module [`FibPolyglotte/`](README.md) (monorepo `agbruneau/Fibonacci`), conduits en **régime Production (`0 CU` strict)** selon [`AuditCriteria.md`](../AuditCriteria.md).

## 1. Provenance (`PROTO-06`)

| Champ | Valeur relevée |
|---|---|
| **Révision Git (SHA) — audit initial** | `6d7b6433ff8ca4f14eb78e151b3bdf6f540657ae` (base remédiation : `e38abf76d05df55638989cfc6b177d85b56f5dca`) |
| **Révision Git (SHA) — correctifs code/tests/docs** | `4ecc812637ba332d381c7fabf557765d36122206` (`4ecc812`, branche `swarm-fix-fibpoly-7ce4fb64`, `31` fichiers modifiés dans `FibPolyglotte/` uniquement) |
| **Date UTC** | Audit initial : `2026-12-17T11:28:01Z` · Remédiation & re-vérification : `2026-12-17T12:45:46Z` |
| **Hôte Windows** | `Microsoft Windows NT 10.0.26320.0`, `Intel(R) Core(TM) Ultra 9 275HX` (24 threads), `63,4 Gio` RAM, `git core.autocrlf=true` |
| **Hôte WSL2** | `Linux AGBLAPTOP 6.18.58.1-microsoft-standard-WSL2` (`go1.22.2` apt `< 1.26`, `python3 3.12.3`, `node` Linux absent, `gitleaks`/`trufflehog` absents) |
| **Outils Windows** | `go1.27.5 windows/amd64` · `rustc 1.99.1 (58cf8f9c3 2026-10-13)` (`x86_64-pc-windows-gnu`) · `cargo 1.99.1` · `rustfmt 1.10.0` · `clippy 0.1.99` · `node v26.15.0` · `npm 12.0.1` · `python 3.14.11` · `git 2.56.1.windows.2` · `govulncheck v1.5.0` (DB `2026-12-16`) · `cargo-audit` / `gitleaks` / `trufflehog` / `ruff` **absents** |

---

## 2. Verdict GO / NO-GO (§ 11.1)

**Verdict : `GO`** *(passage de `NO-GO` à `GO` après remédiation `4ecc812`)*

Décompte des constats : **14/16 corrigés (`4ecc812`) · 0 Critique ouvert · 0 Haute ouvert · 2 Moyenne acceptés / hors périmètre `FibPolyglotte/` (`AUDIT-FIBPOLY-007`, `AUDIT-FIBPOLY-008`) · 0 Mineure ouvert**.

Conditions du [§ 11.1 d'`AuditCriteria.md`](../AuditCriteria.md#111-conditions-go--no-go) applicables à `FibPolyglotte/` :

- [x] **Tous les critères `P0` validés (ou `NON EXÉCUTÉ` avec prérequis) et `0` constat Critique ou Haute ouvert** — **VALIDÉ** : `0` P0 en échec (`HYG-04`, `ARC-03`, `ENG-POLY-02` passent `ÉCHEC → VALIDÉ`), `0` Critique/Haute ouvert (`AUDIT-FIBPOLY-001` et `AUDIT-FIBPOLY-002` corrigés en `4ecc812`), seul `HYG-08` reste **`NON EXÉCUTÉ — prérequis : cargo-audit`** pour le volet Rust (`govulncheck` et `npm audit` à `0` vulnérabilité), ce qu'autorise explicitement le § 11.1.
- [x] **Porte `G3` verte avec `-race` réellement actif** — **VALIDÉ** : `npm --prefix FibPolyglotte ci` puis `npm --prefix FibPolyglotte run check` exit `0` en `52 s` (`check:go` active désormais `-race -shuffle=on` et `check:rust` active `cargo fmt --all -- --check` + `clippy --all-targets -- -D warnings` avec `undocumented_unsafe_blocks = "deny"`), `go -C FibPolyglotte/go test -race -shuffle=on -count=3 ./...` vert, `557` tests de contrat verts (`552` pass, `0` fail, `5` skipped Win `CLI-V04`), `53/53` fichiers texte en `i/lf w/lf` (`0` BOM, `0` CR) et `oracle.fibc` explicitement `binary` (`attr/-text`). *(Note `PROTO-07` : clone neuf exécuté sur `6d7b643` lors de l'audit initial ; sur `4ecc812`, `git ls-files --eol` et `git check-attr` confirment l'absence de CR/BOM et le marquage binaire explicite de `.fibc`.)*
- [x] **Porte `G4` (`differentiel` et `echelle`) verte** — **VALIDÉ** : `npm --prefix FibPolyglotte run differentiel` vert (`885` entrées, `0` écart) et `npm --prefix FibPolyglotte run echelle` **sans argument** vert (`Verdict global : PASS (100 % certifié)` : `1M`/`10M` 4/4, `100M`/`1B` 3/3, `10B` 2/2, avec vérification `--exp` active sur toutes les cibles `1M..10B`).
- [x] **Contrôles de sûreté et absence de vulnérabilité connue** — **VALIDÉ (sous prérequis `cargo-audit` nommé)** : `0` vulnérabilité sur `govulncheck` et `npm audit` (complet et `--omit=dev`), `0` dépendance Go tierce (pas de `go.sum`), `0` dépendance runtime npm, Rust limité à `num-bigint = "0.5"`, `0` résidu base 10 actif, `0` suppression de lint ni commentaire-alibi ; volet Rust marqué **`NON EXÉCUTÉ — prérequis : cargo-audit`** (`PROTO-02`).
- [x] **Gardes prouvés capables d'échouer (`PROTO-04`)** — **VALIDÉ** : `5/5` nouvelles mutations négatives sur `4ecc812` (`ARC-03` Go bijection, `ENG-POLY-03` Rust `EPIPE`, `ARC-03` TS `oracle.ts` `bitlen > 2^61`, `ARC-03` TS `fibc.ts` `bitlen > 2^61`, `HYG-04` Rust `undocumented_unsafe_blocks`) + `4/4` initiales (`HAR-11`, `HAR-6`, `PERF-GO-11`, `PERF-PY-01`/`08`) détectées en échec puis restaurées octet pour octet.
- [x] **Tous les constats Moyenne et Mineure corrigés ou consignés avec plan/dérogation** — **VALIDÉ** : `14/16` corrigés en `4ecc812`, `2/16` Moyenne documentés (`AUDIT-FIBPOLY-007` hors périmètre `FibPolyglotte/` ; `AUDIT-FIBPOLY-008` dérogation formalisée dans l'amendement [`ADR-0006`](docs/adr/0006-elimination-base-10-et-listes-binaires.md)).

---

## 3. Portes et contrôles exécutés (post-correctifs `4ecc812`)

| Porte / Contrôle | Commande exécutée | Statut | Résumé mesuré |
|---|---|---|---|
| **G3 (installation)** | `npm --prefix FibPolyglotte ci` | **PASS** (`0`) | `4` devDeps ajoutées, `0` vulnérabilité, `0` dépendance runtime |
| **G3 (`check`)** | `npm --prefix FibPolyglotte run check` | **PASS** (`0`) | `go vet` + `go test -race -shuffle=on`, `cargo fmt --check` + `cargo clippy --all-targets -- -D warnings` + `cargo test`, `tsc --noEmit` + `6 124` tests TS, `36` tests Python, contrat 4×`155` (`153` pass, `2` skipped Win `CLI-V04`) en `52 s` |
| **Contrat complet** | `npm --prefix FibPolyglotte run contract` | **PASS** (`0`) | **`557` tests** (`552` pass, `0` fail, `5` skipped Win `CLI-V04`), `15,96 s` |
| **Formatage & lints Rust** | `cargo fmt --all -- --check` ; `cargo clippy --all-targets -- -D warnings` | **PASS** (`0`) | `0` écart de formatage, `0` avertissement avec `undocumented_unsafe_blocks = "deny"` |
| **Allocations Rust** | `cargo test --manifest-path FibPolyglotte/rust/Cargo.toml --test alloc` | **PASS** (`0`) | `3/3` pass (`PERF-RS-9`, `PERF-RS-10`, `PERF-RS-21`) |
| **Stabilité Go (`TST-05`)** | `go -C FibPolyglotte/go test -race -shuffle=on -count=3 ./...` | **PASS** (`0`) | `ok fib 4.766s`, `ok fib/cmd/fib 6.159s`, `0` data race |
| **Fuzzing FIBC Go (`ARC-03`)** | `go -C FibPolyglotte/go test -run=^$ -fuzz=^FuzzDecodeFIBCStream$ -fuzztime=3s .` | **PASS** (`0`) | `2 834 788` exécutions (`944 700/s`), `77` entrées corpus, `0` crash / panique / divergence |
| **Sonde `EPIPE` Rust réelle** | `FibPolyglotte/rust/target/release/fib.exe --list 50000` (lecteur fermé à 64 Kio) | **PASS** (`1` attendu) | Interruption immédiate en `11 ms`, code de sortie `1`, `stderr` strict ASCII (`fib: erreur ecriture : "..."`) |
| **G4a (`differentiel`)** | `npm --prefix FibPolyglotte run differentiel` | **PASS** (`0`) | `témoin : passé`, `885` entrées (`651` grammaire, `170` valeurs, `64` env, `0` desc. Win), `0` écart |
| **G4b (`echelle` par défaut)** | `npm --prefix FibPolyglotte run echelle` (sans argument) | **PASS** (`0`) | **`PASS (100 % certifié)`** : `1M` 4/4 (`465629b3b1ae`), `10M` 4/4 (`eecaad085086`), `100M` 3/3 (`db66424f296e`), `1B` 3/3 (`c084099bdc04`), `10B` 2/2 (`725499faec5b`), **`--exp` vérifié sur `1M..10B`**, provenance CPU/SHA affichée |
| **Vulnérabilités Go/npm** | `govulncheck -C FibPolyglotte/go ./...` ; `npm --prefix FibPolyglotte audit` (`--omit=dev` et complet) | **PASS** (`0`) | `No vulnerabilities found.` (Go) ; `found 0 vulnerabilities` (npm) |
| **Vulnérabilités Rust** | `cargo audit` (via `npm run audit:deps`) | **NON EXÉCUTÉ** | Prérequis manquant : `cargo-audit` non installé sur l'hôte |
| **Bench (`ENG-ALL-05`)** | `npm --prefix FibPolyglotte run bench -- --runs 5` | **PASS** (`0`) | `10` scénarios mesurés, en-tête provenance `[Intel(R) Core(TM) Ultra 9 275HX · SHA ...]` ; `README.md` actualisé |
| **Oracle (`ENG-POLY-04`)** | `python FibPolyglotte/contracts/generer_oracle.py` + `git diff --exit-code` | **PASS** (`0`) | `229 464 o`, `2 001` trames, identique octet à octet (`rc = 0`) |
| **Encodage & attributs (`HYG-01`)** | `git ls-files --eol FibPolyglotte/` + `git check-attr -a` + scan binaire Python | **PASS** (`0`) | `54` fichiers suivis : `53` texte en `i/lf w/lf` (`0` BOM, `0` CR, `0` erreur UTF-8), `oracle.fibc` en `i/-text w/-text attr/-text` (`binary: set`) |
| **Mutations (`PROTO-04`)** | `5` violations témoins post-correctifs (`go/fibc.go`, `rust/src/main.rs`, `contracts/oracle.ts`, `ts/src/fibc.ts`, `rust/tests/alloc.rs`) | **PASS** (`5/5` détectées) | Échec immédiat (`rc = 1` ou `101`) sur chaque violation, puis restauration octet à octet vérifiée *(dont renforcement `writer.calls <= 3` dans `perf_rs_23` découvert par mutation)* |
| **G3 / `CLI-V04` sous WSL2** | Vérification environnement WSL2 | **NON EXÉCUTÉ** | Prérequis manquant : `node` Linux `>= 24.2` absent et `go` Linux `1.22.2 < 1.26` |
| **Secrets & historique (`HYG-12`)** | `gitleaks` / `trufflehog` (balayage regex compensatoire sur base initiale) | **NON EXÉCUTÉ — prérequis : `gitleaks`** | `gitleaks`/`trufflehog` absents (Win + WSL2) ; `0` secret dans l'arbre ni dans le diff `4ecc812` |

---

## 4. Matrice exhaustive des critères applicables

| ID | P | Statut | Preuve reproductible |
|---|---|---|---|
| **`PROTO-01`** | P0 | **VALIDÉ** | Toutes les remédiations validées par exécutions réelles (`G3`, `G4`, `FuzzDecodeFIBCStream`, sonde `EPIPE` Rust, `bench`, `govulncheck`, `npm audit`, `PROTO-04`). |
| **`PROTO-02`** | P0 | **VALIDÉ** | Prérequis absents (`cargo-audit`, `gitleaks`, `ruff`, `node`/`go` WSL2) explicitement marqués `NON EXÉCUTÉ — prérequis : <outil>`. |
| **`PROTO-03`** | P0 | **VALIDÉ** | `16` constats tracés sans filtre (dont `8` mineurs) au gabarit du [§ 11.3](../AuditCriteria.md#113-gabarit-de-constat). |
| **`PROTO-04`** | P0 | **VALIDÉ** | `5/5` mutations post-correctifs déclenchent l'échec (`go/fibc.go`, `rust/src/main.rs`, `contracts/oracle.ts`, `ts/src/fibc.ts`, `rust/tests/alloc.rs`) en plus des `4/4` initiales (`HAR-11`, `HAR-6`, `PERF-GO-11`, `PERF-PY-01`/`08`). |
| **`PROTO-05`** | P0 | **VALIDÉ** | `0 CU` consommée ; aucun appel réseau ni commande Colab exécuté. |
| **`PROTO-06`** | P0 | **VALIDÉ** | En-tête de provenance complet au [§ 1](#1-provenance-proto-06) citant le SHA exact `4ecc812637ba332d381c7fabf557765d36122206`. |
| **`PROTO-07`** | P0 | **VALIDÉ** | Clone neuf Windows validé sous `core.autocrlf=true` lors de l'audit initial (`6d7b643`) ; sur `4ecc812`, `git ls-files --eol` confirme `53/53` texte en `i/lf w/lf` et `oracle.fibc` en `attr/-text` (`*.fibc binary`), `G3` vert et `git status --porcelain` propre. |
| **`PROTO-08`** | P0 | **VALIDÉ** | Diff `e38abf7..4ecc812` strictement confiné à `31` fichiers sous `FibPolyglotte/` (`0` fichier modifié à la racine ni dans un module voisin). |
| **`HYG-01`** | P0 | **VALIDÉ** | `FibPolyglotte/.gitattributes` épingle `* text=auto eol=lf` et `*.fibc binary` (`AUDIT-FIBPOLY-011` corrigé) ; scan binaire des `54` fichiers suivis : `0` BOM, `0` CR, `0` erreur UTF-8. |
| **`HYG-02`** | P0 | **SANS OBJET** | `0` script `.ps1` dans `FibPolyglotte/`. |
| **`HYG-03`** | P1 | **SANS OBJET** | `0` script `.sh` et `0` `Makefile` dans `FibPolyglotte/`. |
| **`HYG-04`** | P0 | **VALIDÉ** | `0` `//nolint`, `0` `#nosec`, `0` `@ts-ignore`/`@ts-expect-error`/`@ts-nocheck`/`as any`, `0` `#[allow]`, `0` `# noqa`/`# type: ignore`/`except: pass` ; `rust/src/main.rs` ne supprime plus aucune erreur `stdout` (`AUDIT-FIBPOLY-002` corrigé) ; `undocumented_unsafe_blocks = "deny"` activé dans `rust/Cargo.toml` et `// SAFETY:` réservé aux seuls blocs `unsafe` (`AUDIT-FIBPOLY-015` corrigé) ; `clippy --all-targets -- -D warnings`, `cargo fmt --check`, `go vet`, `tsc --noEmit` verts. |
| **`HYG-05`** | P1 | **VALIDÉ** | `0` résidu base 10 actif sur les 4 langages (`PERF-PY-01` AST + revue). |
| **`HYG-06`** | P1 | **VALIDÉ** | Après `G3`, `G4` et `bench`, `git status --porcelain` propre (`0` fichier non suivi). |
| **`HYG-07`** | P2 | **SANS OBJET** | `0` dossier `.agents/` ni `SKILL.md` dans `FibPolyglotte/`. |
| **`HYG-08`** | P0 | **NON EXÉCUTÉ — prérequis : `cargo-audit`** | Go (`go/go.mod` `0` dép. tierce, pas de `go.sum`, `govulncheck` `0` vuln.) et npm (`npm ci` `4` devDeps, `0` dép. runtime, `npm audit` `0` vuln.) validés ; script `npm run audit:deps` ajouté (`AUDIT-FIBPOLY-006`). `Cargo.toml` limité à `num-bigint = "0.5"`. `cargo-audit` absent de l'hôte (`PROTO-02`). |
| **`HYG-09`** | P1 | **VALIDÉ** | [`LICENSE`](../LICENSE) (Apache 2.0) et [`NOTICE`](../NOTICE) couvrent `FibPolyglotte/` et attestent que [`contracts/oracle.fibc`](contracts/oracle.fibc) est généré par Binet ([`contracts/generer_oracle.py`](contracts/generer_oracle.py)). |
| **`HYG-10`** | P2 | **VALIDÉ (périmètre `FibPolyglotte/`)** | `README.md` utilise désormais `npm ci`, documente `go 1.26` (aligné sur `FibGPU`/`FibCPUGPU`/`tests`) et justifie l'écart `typescript ^7.0.2` / `@types/node ^24.19.2` vs `cockpit/web` (`AUDIT-FIBPOLY-010`). `Cargo.lock` et `package-lock.json` suivis. *(Harmonisation `FibCPU/go.mod` et `cockpit/go.mod` hors périmètre `FibPolyglotte/`.)* |
| **`HYG-11`** | P1 | **NON EXÉCUTÉ — prérequis : `node` Linux `>= 24.2` et `go` Linux `>= 1.26` dans WSL2** | CI racine `.github/workflows/` hors périmètre `FibPolyglotte/` (`AUDIT-FIBPOLY-007`) ; parité WSL2 non exécutable sur cet hôte. Portes locales durcies (`-race -shuffle=on`, `cargo fmt --check`) en `4ecc812`. |
| **`HYG-12`** | P1 | **NON EXÉCUTÉ — prérequis : `gitleaks`** | `gitleaks`/`trufflehog` absents (Win + WSL2) ; balayage regex compensatoire sur l'historique complet et le diff `4ecc812` : `0` secret ni `.env`. |
| **`HYG-13`** | P2 | **SANS OBJET** | `0` `Dockerfile` dans `FibPolyglotte/`. |
| **`ARC-01`** | P0 | **VALIDÉ** | `0` import ou référence interne vers `FibCPU`, `FibGPU`, `FibCPUGPU`, `cockpit` ou `tests` ; aucune modification hors `FibPolyglotte/`. |
| **`ARC-02`** | P0 | **VALIDÉ** | Graphe Go acyclique à `2` paquets : `fib/cmd/fib -> fib`, `fib` feuille pure stdlib. |
| **`ARC-03`** | P0 | **VALIDÉ** | Bijection `(n == 0) == (bitlen == 0)`, borne `bitlen <= 2^61` (vérifiée en `bigint` côté TS avant toute conversion `Number`), normalisation stricte (limbe haut non nul, aucun bit excédentaire) et lecture incrémentale bornée par blocs de 64 Kio anti-OOM appliquées sur les 4 encodeurs/décodeurs (`go/fibc.go`, `rust/src/fibc.rs`, `ts/src/fibc.ts`, `python/fib.py`) et le harnais (`contracts/oracle.ts`, `contracts/echelle.ts`) ; lecteurs streaming `O(1)` (`ReadFIBCFrame`, `read_fibc_frame`, `iterFibcFrames`/`iterFibcChunks`, `iter_fibc_frames`) ; `FuzzDecodeFIBCStream` (`2,83M` execs, `0` échec) et matrices négatives dans les 4 langages (`AUDIT-FIBPOLY-001` et `003` corrigés). |
| **`ARC-04`** | P1 | **SANS OBJET** | Aucune implémentation `"FIBS"`, `"FIBM"` ni `zstd` dans `FibPolyglotte/`. |
| **`ARC-05`** | P0 | **VALIDÉ** | `0` `float64`/`f64`/`Math.log`/`float(` sur les 4 formateurs `--exp` ; parité 4/4 vérifiée sur `P ∈ {1, 7, 15, 34}` et parité `--exp` vérifiée par `npm run echelle` sur `1M..10B`. |
| **`ARC-06`** | P1 | **SANS OBJET** | Aucun IPC JSONL worker natif dans `FibPolyglotte/`. |
| **`ARC-07`** | P1 | **VALIDÉ** | Codes `0`, `1` (erreur I/O `stdout`, désormais aligné aussi en Rust), `2` (usage) et `3` (discordance `--algo all`) alignés sur les 4 CLI et sur `cockpit/internal/adapters/exitnorm.go`. |
| **`ENG-ALL-01`** | P0 | **VALIDÉ** | Parité 4/4 sur entrées limites, bornes `MAX_TERM`/`MAX_LIST`, plages et listes arbitraires (`557` tests contrat + `885` entrées `differentiel`, `0` écart). |
| **`ENG-ALL-02`** | P0 | **VALIDÉ** | Déterminisme 100 % et parité SHA-256 unanime sur `1M` (4/4), `10M` (4/4), `100M` (3/3), `1B` (3/3), `10B` (2/2) dans `echelle`. |
| **`ENG-ALL-03`** | P1 | **ACCEPTÉ (dérogation `ADR-0006`)** | Dérogation formelle documentée dans l'amendement [`docs/adr/0006-elimination-base-10-et-listes-binaires.md`](docs/adr/0006-elimination-base-10-et-listes-binaires.md) (`AUDIT-FIBPOLY-008`) : contrat minimaliste `0`/`1`/`2`/`3` sans `--memory-limit` ni code `4`, borné par `MAX_TERM`/`MAX_LIST`/`FIBC_MAX_BITLEN`/`CERTIFIED_MAX_N`/lecture 64 Kio/`disposeNttPool()`. *(Alignement miroir dans `AuditCriteria.md` racine hors périmètre `FibPolyglotte/`.)* |
| **`ENG-ALL-04`** | P1 | **VALIDÉ** | Erreurs Go idiomatiques partout, y compris dans `go/exp.go` (`AppendExp*`/`FormatExp*` ne paniquent plus, `AUDIT-FIBPOLY-013` corrigé), `0` panique atteignable, `0` fuite de goroutine. |
| **`ENG-ALL-05`** | P1 | **VALIDÉ** | `contracts/bench.ts` et `contracts/echelle.ts` affichent CPU et SHA Git (`hostProvenance()`), et `README.md` publie les médianes `ADR-0006` mesurées sur `Core Ultra 9 275HX` en marquant le tableau `ADR-0005` comme « historique (décimal) » (`AUDIT-FIBPOLY-009` corrigé). |
| **`ENG-POLY-01`** | P1 | **VALIDÉ** | Indépendance stricte des 4 implémentations (`ADR-0001`/`0002`), erreurs ASCII en code `2`. |
| **`ENG-POLY-02`** | P0 | **VALIDÉ** | NTT 2×64b Go/Rust (`10B`), NTT 3×32b TS (`1B`), `rust/tests/alloc.rs` `3/3`, Python `-I -S` 100 % `int` ; pool `worker_threads` TS durci (canal d'erreur SAB, watchdog anti-interblocage, `disposeNttPool()` dans `finally` de `cli.ts`, `PERF-TS-22` — `AUDIT-FIBPOLY-005` corrigé) ; `fibPairBinary(n)` + aiguillage NTT `fibPair(n)` (`AUDIT-FIBPOLY-014` corrigé) ; `echelle.ts` aligné sur les paliers certifiés `CERTIFIED_MAX_N` avec `--exp` actif jusqu'à `10B` (`AUDIT-FIBPOLY-004` corrigé). |
| **`ENG-POLY-03`** | P1 | **VALIDÉ** | Parité `--list N`, `A..B`, `n1,n2,...` en `bin`/`exp`/`none` (dont `CLI-E22`/`CLI-E23` dans `cli.test.ts`), borne `MAX_LIST = 100 000` testée in-process dans les 4 langages (`AUDIT-FIBPOLY-016` corrigé), et interruption immédiate en code `1` sur `EPIPE`/`ENOSPC` en Rust (`AUDIT-FIBPOLY-002` corrigé). |
| **`ENG-POLY-04`** | P1 | **VALIDÉ** | `python FibPolyglotte/contracts/generer_oracle.py` reproduit `contracts/oracle.fibc` à l'octet (`git diff --exit-code` = `0`) ; `terms()` et `rawFrames()` gelés (`HAR-11`). |
| **`TST-05`** | P1 | **VALIDÉ** | `go -C FibPolyglotte/go test -race -shuffle=on -count=3 ./...` vert et `-race -shuffle=on` désormais intégré à `package.json:check:go` (`AUDIT-FIBPOLY-006` corrigé). |
| **`DOC-04`** | P1 | **VALIDÉ (périmètre `FibPolyglotte/`)** | Compteurs vérifiés exacts dans `README.md` et `contracts/README.md` : `557` tests contrat (`134×4 + 6 + 15`), `6` ADR, `2 001` trames / `229 464 o`, `60` tests `BIB-*` (`14/13/15/18`), `81` `PERF-*` uniques (`21/23/22/15`), LOC prod `3 243 / 3 666 / 3 226 / 731` (`AUDIT-FIBPOLY-012` et `009` corrigés). *(Note : `architecture/` hors périmètre cite encore l'ancien compte `549` tests contrat.)* |
| **`DOC-05`** | P2 | **VALIDÉ** | Vérificateur de liens sur tous les `.md` de `FibPolyglotte/` : `0` lien relatif brisé ; français canadien avec termes techniques en anglais. |

---

## 5. Constats exhaustifs et état de remédiation

### Sévérité Haute

```text
ID          AUDIT-FIBPOLY-001
Sévérité    Haute
Critère     ARC-03
Lieu        FibPolyglotte/go/fibc.go ; FibPolyglotte/rust/src/fibc.rs ; FibPolyglotte/python/fib.py ; FibPolyglotte/ts/src/fibc.ts ; FibPolyglotte/go/fib_test.go ; FibPolyglotte/go/cmd/fib/main_test.go
Preuve      Audit initial (6d7b643) : (n=5, bitlen=0) et (n=0, bitlen=1) acceptés en Go/Rust ; bitlen=2^61+1 provoquait panic (Go) / abort OOM (Rust) ; go/fib_test.go:483 et main_test.go:176 émettaient (n>0, bitlen=0).
            Vérification post-correctif (4ecc812) : go test -race -shuffle=on ./... PASS, FuzzDecodeFIBCStream (2 834 788 execs, 0 échec), cargo test (fibc::tests::fibc_rejette_trames_invalides_sans_allocation_demesuree PASS), node --test ts/src/fib.test.ts (PERF-TS-21 PASS), python -m unittest (PERF-PY-36 PASS), et mutation négative PROTO-04 Go bijection (rc=1).
Cause       Absence de garde (n == 0) == (bitlen == 0), absence de plafond bitlen <= 2^61 avant allocation et absence de lecteur streaming O(1) par blocs bornés.
Remède      Niveau 2 (contrat API) + Niveau 3 (tests + fuzzer) — Ajout de FIBCMaxBitLen/FIBC_MAX_BITLEN = 2^61, validation stricte (n==0)==(bitlen==0) et normalisation dans tous les encodeurs/décodeurs Go/Rust/TS/Python, lecture incrémentale par blocs 64 Kio anti-OOM, exposition de ReadFIBCFrame (Go) / iterFibcFrames & iterFibcChunks (TS) / read_fibc_frame & iter_fibc_frames (Python), correction de go/fib_test.go et main_test.go, ajout des matrices négatives et de FuzzDecodeFIBCStream.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-002
Sévérité    Haute
Critère     HYG-04, ENG-POLY-03
Lieu        FibPolyglotte/rust/src/main.rs
Preuve      Audit initial (6d7b643) : sur EPIPE (--list 50000), Rust avalait toutes les io::Error via let _ = ..., calculait les 50 000 termes et sortait en code 0.
            Vérification post-correctif (4ecc812) : sonde réelle EPIPE sur rust/target/release/fib.exe --list 50000 -> exit 1 en 11 ms avec stderr ASCII strict (`fib: erreur ecriture : "..."`) ; test unitaire perf_rs_23 PASS (BrokenPipe, WriteZero, StorageFull, <= 3 appels write sur --list 50000) ; mutation négative PROTO-04 (remise de let _ = sur write_fibc_limbs) échoue en rc=101.
Cause       Suppression indifférenciée de toute io::Error sur stdout via let _ = ... au lieu de propager io::Result<()> et d'interrompre le streaming.
Remède      Niveau 1 (contrôle de flux) + Niveau 3 (test comportemental) — Propagation de io::Result<()> dans write_single, --help, Target::Range et Target::Arbitrary, arrêt immédiat sur erreur d'écriture avec code 1 et message ASCII strict (escape_default), helper write_stderr_best_effort documenté CLI-V04 (0 let _ = sur stdout), et test perf_rs_23.
Statut      Corrigé (4ecc812)
```

### Sévérité Moyenne

```text
ID          AUDIT-FIBPOLY-003
Sévérité    Moyenne
Critère     ARC-03
Lieu        FibPolyglotte/ts/src/fibc.ts ; FibPolyglotte/contracts/oracle.ts ; FibPolyglotte/contracts/echelle.ts
Preuve      Audit initial (6d7b643) : perte de précision float64 (288230376151711740 != 288230376151711752) dans oracle.ts et conversion Number() prématurée dans fibc.ts sans rejet de bitlen > 2^61 ni lecteur O(1).
            Vérification post-correctif (4ecc812) : PERF-TS-21, HAR-10 et HAR-11 PASS (rejet explicite bitlen > 2^61 en bigint, taille exacte `288230376151711744 o` sans arrondi float64, streaming O(1) iterFibcFrames/iterFibcChunks sur oracle.fibc), confirmés par 2 mutations négatives PROTO-04 (rc=1).
Cause       Conversion directe bigint -> number avant validation bitlen <= 1n << 61n et arithmétique sur tailles.
Remède      Niveau 2 (validation bigint) + Niveau 3 (tests) — Constante FIBC_MAX_BITLEN = 1n << 61n vérifiée en bigint dans ts/src/fibc.ts, contracts/oracle.ts et StreamVerifier (contracts/echelle.ts), calculs de taille en bigint, et ajout des générateurs streaming O(1) iterFibcFrames / iterFibcChunks.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-004
Sévérité    Moyenne
Critère     ENG-POLY-02 (Porte G4)
Lieu        FibPolyglotte/contracts/echelle.ts ; FibPolyglotte/contracts/cli.test.ts
Preuve      Audit initial (6d7b643) : `npm run echelle` sans argument lançait Python Karatsuba jusqu'à 10B (timeout déduit) et sautait `--exp` au-delà de 10M.
            Vérification post-correctif (4ecc812) : `npm --prefix FibPolyglotte run echelle` sans argument sort en code 0 (`Verdict global : PASS (100 % certifié)` : 1M 4/4, 10M 4/4, 100M 3/3, 1B 3/3, 10B 2/2, avec `--exp` vérifié sur toutes les cibles 1M..10B) ; HAR-10 vérifie CERTIFIED_MAX_N, selectIdsForTarget et `--all`.
Cause       Absence de paliers certifiés par langage post-ADR-0006 dans echelle.ts et plafond obsolète `target.n <= 10_000_000` sur `--exp`.
Remède      Niveau 1 (architecture harnais) + Niveau 3 (HAR-10) — Déclaration de CERTIFIED_MAX_N (go/rust: 10B, ts: 1B, py: 10M) avec option `--all` pour forcer hors palier, et activation de la vérification `--exp` sur 1M..10B.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-005
Sévérité    Moyenne
Critère     ENG-POLY-02
Lieu        FibPolyglotte/ts/src/ntt.ts ; FibPolyglotte/ts/src/cli.ts ; FibPolyglotte/ts/src/fib.test.ts
Preuve      Audit initial (6d7b643) : Atomics.wait sans timeout sur le thread principal bloquait définitivement sur crash worker hors try/catch, perdait le diagnostic workerError, et releaseWorkers() n'était pas exportée.
            Vérification post-correctif (4ecc812) : PERF-TS-22 PASS (remontée synchrone du message d'erreur worker via SAB, sortie rapide du watchdog sur blocage silencieux en ~120 ms sans deadlock, récupération du pool sur appel suivant, disposeNttPool() idempotent) ; PERF-TS-17 PASS (worker_threads jamais chargé sur petits n).
Cause       Barrière synchrone bloquante sans délai ni canal d'erreur SAB, combinée à une détection asynchrone sur boucle d'événements figée et sans API de libération publique.
Remède      Niveau 1 (concurrence) + Niveau 3 (PERF-TS-22) — Canal d'erreur dans ctrlSab (1024 o), boucle Atomics.wait bornée par watchdog (60 s par étage, tranches 50 ms), terminate() de tous les workers sur échec/libération, export de disposeNttPool() appelé dans finally de cli.ts, et test comportemental de panne worker.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-006
Sévérité    Moyenne
Critère     HYG-04, HYG-08, TST-05
Lieu        FibPolyglotte/package.json
Preuve      Audit initial (6d7b643) : `check:go` omettait `-race -shuffle=on`, `check:rust` omettait `cargo fmt --check`, et aucun script `audit:deps` n'existait.
            Vérification post-correctif (4ecc812) : `npm --prefix FibPolyglotte run check` exécute `-race -shuffle=on` (Go) et `cargo fmt --all -- --check` (Rust) et sort en code 0 en 52 s ; script `audit:deps` ajouté (`govulncheck`, `npm audit --omit=dev`, `cargo audit`).
Cause       Scripts de porte locale incomplets par rapport aux exigences du régime Production.
Remède      Niveau 2 (portes npm) — Intégration de `-race -shuffle=on` dans `check:go`, `cargo fmt --all -- --check` dans `check:rust`, et ajout du script `audit:deps`. *(Note : `cargo-audit` et `ruff` restent des prérequis hôte absents ; `audit:deps` échoue explicitement si `cargo-audit` manque.)*
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-007
Sévérité    Moyenne
Critère     HYG-11 (PRE-06)
Lieu        Racine du monorepo `.github/workflows/` et environnement WSL2 (hors répertoire `FibPolyglotte/`)
Preuve      Aucun dossier `.github/` à la racine du dépôt ; sous WSL2, `node` Linux est absent et `go` vaut `1.22.2` (< 1.26).
Cause       Absence de pipeline CI distante multi-OS à la racine du monorepo et outils Linux WSL2 non installés sur l'hôte.
Remède      Niveau 2 (CI distante hors `FibPolyglotte/`) — Ajouter `.github/workflows/ci.yml` à la racine du monorepo (`ubuntu-latest` + `windows-latest`, exécutant `npm --prefix FibPolyglotte ci`, `check` et `contract` dont `CLI-V04` sous Linux) et installer Node >= 24.2 + Go >= 1.26 dans WSL2. Les portes locales dans `FibPolyglotte/package.json` ont déjà été durcies en `4ecc812`.
Statut      Accepté / Hors périmètre FibPolyglotte/ (frontière stricte de remédiation ; à traiter au niveau racine/hôte)
```

```text
ID          AUDIT-FIBPOLY-008
Sévérité    Moyenne
Critère     ENG-ALL-03
Lieu        FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md ; AuditCriteria.md (racine)
Preuve      Les 4 CLI `FibPolyglotte` respectent un contrat minimaliste (`0`/`1`/`2`/`3`, aligné sur `ARC-07` et `cockpit/internal/adapters/exitnorm.go`) sans dépendance système OS (`winapi`/`libc`/`psutil`), donc sans `--memory-limit` ni code `4`.
Cause       Divergence entre le critère transversal `ENG-ALL-03` (conçu pour les moteurs natifs `FibCPU`/`FibGPU`/`FibCPUGPU`) et le contrat minimaliste zéro-dépendance de `FibPolyglotte` (`ADR-0001`/`0002`).
Remède      Niveau 4 (dérogation documentée) + Niveau 1 (gardes statiques/anti-OOM) — Amendement ajouté dans `FibPolyglotte/docs/adr/0006-elimination-base-10-et-listes-binaires.md` (`4ecc812`) formalisant la dérogation `ENG-ALL-03` et les 4 gardes mémoire déterministes (`MAX_TERM`/`MAX_LIST`/`MAX_BIGINT_INDEX`, `FIBC_MAX_BITLEN = 2^61` + lecture bornée 64 Kio, `CERTIFIED_MAX_N`, `disposeNttPool()`). *(La mise à jour miroir dans `AuditCriteria.md` racine est hors périmètre `FibPolyglotte/`.)*
Statut      Accepté (dérogation documentée ADR-0006 en 4ecc812 ; alignement AuditCriteria.md hors périmètre FibPolyglotte/)
```

### Sévérité Mineure

```text
ID          AUDIT-FIBPOLY-009
Sévérité    Mineure
Critère     ENG-ALL-05, DOC-04
Lieu        FibPolyglotte/contracts/lancement.ts ; FibPolyglotte/contracts/bench.ts ; FibPolyglotte/contracts/echelle.ts ; FibPolyglotte/README.md
Preuve      Audit initial (6d7b643) : tableau ADR-0005 non marqué « historique », médianes ADR-0006 absentes, CPU et SHA absents de `bench.ts`/`echelle.ts`.
            Vérification post-correctif (4ecc812) : `bench --runs 5` et `echelle` impriment `[Intel(R) Core(TM) Ultra 9 275HX · SHA ...]` (sans lancer `git`, HAR-5 vert) et `README.md` publie les médianes `bench` et `echelle` ADR-0006 avec CPU/SHA tout en marquant ADR-0005 comme historique.
Cause       Mise à jour partielle de `README.md` lors d'ADR-0006 et absence de métadonnées de provenance dans les outils de mesure.
Remède      Niveau 2 (provenance outillée) + Niveau 4 (documentation) — Ajout de `hostProvenance()` dans `lancement.ts`, affichage dans `bench.ts` et `echelle.ts`, et rafraîchissement complet de `README.md`.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-010
Sévérité    Mineure
Critère     HYG-10 (PRE-15)
Lieu        FibPolyglotte/README.md ; FibPolyglotte/go/go.mod ; FibPolyglotte/package.json
Preuve      Audit initial (6d7b643) : `README.md:164` recommandait `npm install` au lieu de `npm ci` et ne documentait pas l'écart TypeScript 7 vs 5.8 ni la directive `go 1.26`.
            Vérification post-correctif (4ecc812) : `README.md` recommande `npm ci`, confirme `go 1.26` (aligné sur `FibGPU`/`FibCPUGPU`/`tests`) et justifie l'usage de TypeScript `^7.0.2` / `@types/node ^24.19.2` pour l'exécution directe Node sans bundler.
Cause       Guide de démarrage non aligné sur `npm ci` et écart d'outillage TS non documenté.
Remède      Niveau 4 (documentation) — Remplacement de `npm install` par `npm ci` et documentation de l'alignement versions dans `FibPolyglotte/README.md`. *(Harmonisation des autres `go.mod` du monorepo hors périmètre `FibPolyglotte/`.)*
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-011
Sévérité    Mineure
Critère     HYG-01
Lieu        FibPolyglotte/.gitattributes
Preuve      Audit initial (6d7b643) : absence de règle explicite `*.fibc binary`.
            Vérification post-correctif (4ecc812) : `git check-attr -a FibPolyglotte/contracts/oracle.fibc` retourne `binary: set`, `text: unset`, et `git ls-files --eol` confirme `i/-text w/-text attr/-text`.
Cause       Confiance implicite dans l'heuristique binaire de Git (`text=auto`).
Remède      Niveau 2 (configuration Git) — Ajout de `*.fibc binary` dans `FibPolyglotte/.gitattributes`.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-012
Sévérité    Mineure
Critère     DOC-04
Lieu        FibPolyglotte/README.md ; FibPolyglotte/contracts/README.md
Preuve      Audit initial (6d7b643) : `README.md:90` citait un décompte `BIB-*` inexact (omission de `BIB-00` TS et `BIB-15..18` Python).
            Vérification post-correctif (4ecc812) : comptage automatisé exact reflété dans `README.md` et `contracts/README.md` (`557` tests contrat = `134×4 + 6 + 15`, `60` tests `BIB-*` = `14/13/15/18`, `81` `PERF-*` uniques = `21/23/22/15`, LOC prod `3 243 / 3 666 / 3 226 / 731`). *(Note : `architecture/` hors périmètre cite encore `549`.)*
Cause       Ajouts de tests unitaires et contractuels sans mise à jour des compteurs publiés.
Remède      Niveau 4 (documentation vérifiée par script) — Mise à jour exacte des compteurs dans `README.md` et `contracts/README.md`.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-013
Sévérité    Mineure
Critère     ENG-ALL-04
Lieu        FibPolyglotte/go/exp.go ; FibPolyglotte/go/cmd/fib/main.go ; FibPolyglotte/go/fib_test.go
Preuve      Audit initial (6d7b643) : `AppendExpWords` et `AppendExpBig` appelaient `panic(...)` sur précision hors borne ou entier négatif.
            Vérification post-correctif (4ecc812) : `AppendExpWords`/`FormatExpWords`/`AppendExpBig`/`FormatExpBig` retournent des erreurs Go idiomatiques (`0` panic, `0` init `PERF-GO-7`, `0` allocation sur le chemin rapide `PERF-GO-21`), validé par `go test -race -shuffle=on ./...`.
Cause       Signature sans `error` dérogeant à la convention d'erreurs du reste du paquet `fib`.
Remède      Niveau 2 (signature API) + Niveau 3 (test unitaire) — Retour `([]byte, error)` / `(string, error)` dans `go/exp.go`, vérification dans `go/cmd/fib/main.go` et tests dédiés dans `go/fib_test.go`.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-014
Sévérité    Mineure
Critère     ENG-POLY-02
Lieu        FibPolyglotte/ts/src/fib.ts ; FibPolyglotte/ts/src/fib.test.ts
Preuve      Audit initial (6d7b643) : `fibPair(n)` restait en `BigInt` pur sans aiguillage NTT et plantait au-delà de la limite V8 `BigInt` (`2^30` bits).
            Vérification post-correctif (4ecc812) : `fibPairBinary(n)` exportée, `fibPair(n)` bascule vers `computeDoublingPairBinary` dès `NTT_FROM` et lève `RangeError` explicite au-delà de `MAX_BIGINT_INDEX = 1_546_000_000`, vérifié par `PERF-TS-22`.
Cause       `computeDoublingPairBinary` non raccordée à l'API publique `fibPair`.
Remède      Niveau 2 (API bibliothèque) + Niveau 3 (PERF-TS-22) — Export de `fibPairBinary(n)` et `MAX_BIGINT_INDEX`, bascule NTT dans `fibPair(n)` et garde explicite `RangeError`.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-015
Sévérité    Mineure
Critère     HYG-04
Lieu        FibPolyglotte/rust/src/exp.rs ; FibPolyglotte/rust/Cargo.toml ; FibPolyglotte/rust/tests/alloc.rs ; FibPolyglotte/rust/src/ntt.rs
Preuve      Audit initial (6d7b643) : commentaire `// SAFETY :` sur code sûr dans `rust/src/exp.rs:100`.
            Vérification post-correctif (4ecc812) : remplacé par `// Invariant :`, `[lints.clippy] undocumented_unsafe_blocks = "deny"` activé dans `Cargo.toml` (prouvé par mutation négative `PROTO-04` -> exit `101`), `// SAFETY:` normalisés sur les blocs `unsafe` de `alloc.rs`, et `.unwrap()` supprimé dans `ntt.rs:817`.
Cause       Commentaire résiduel après retrait d'un bloc `unsafe` et absence de garde clippy sur les blocs `unsafe`.
Remède      Niveau 2 (lint clippy) + Niveau 4 (hygiène commentaire) — Activation de `undocumented_unsafe_blocks = "deny"` et nettoyage des commentaires et `.unwrap()`.
Statut      Corrigé (4ecc812)
```

```text
ID          AUDIT-FIBPOLY-016
Sévérité    Mineure
Critère     ENG-POLY-03
Lieu        FibPolyglotte/contracts/cli.test.ts ; FibPolyglotte/go/cmd/fib/main_test.go ; FibPolyglotte/rust/src/main.rs ; FibPolyglotte/ts/src/cli.test.ts ; FibPolyglotte/python/test_fib.py
Preuve      Audit initial (6d7b643) : absence de cas contractuel `--list --format none` et couverture in-process incomplète sur le rejet de `MAX_LIST + 1` éléments arbitraires.
            Vérification post-correctif (4ecc812) : `CLI-E22` (`--list 0..10 --format none --time`) et `CLI-E23` (`--list 1,5,10 --format none --time`) passent sur les 4 CLI (`557` tests contrat) ; acceptation de `MAX_LIST + 1` (`100 001`) et rejet en code `2` de `MAX_LIST + 2` (`100 002`) éléments arbitraires vérifiés in-process dans les 4 langages.
Cause       Couverture partielle de la matrice `--list × --format` et limite OS Windows de longueur de ligne de commande pour les sous-processus.
Remède      Niveau 3 (tests contrat + unitaires) — Ajout de `CLI-E22`/`CLI-E23` dans `contracts/cli.test.ts` et des tests in-process de la borne de liste arbitraire dans Go, Rust, TypeScript et Python.
Statut      Corrigé (4ecc812)
```
