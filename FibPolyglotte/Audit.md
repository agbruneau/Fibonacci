# Rapport d'audit exhaustif — `FibPolyglotte/`

Audit de bout en bout du module [`FibPolyglotte/`](README.md) (monorepo `agbruneau/Fibonacci`), conduit en **régime Production (`0 CU` strict)** selon [`AuditCriteria.md`](../AuditCriteria.md).

## 1. Provenance (`PROTO-06`)

| Champ | Valeur relevée |
|---|---|
| **Révision Git (SHA)** | `6d7b6433ff8ca4f14eb78e151b3bdf6f540657ae` (branche `swarm-audit-fibpoly-64824369`) · référentiel aligné sur `68a56d4` (`AuditCriteria.md` seul, `0` fichier modifié dans `FibPolyglotte/`) |
| **Date UTC** | `2026-12-17T11:28:01Z` (passe delta `68a56d4` : `2026-12-17T12:12Z`) |
| **Hôte Windows** | `Microsoft Windows NT 10.0.26320.0`, `Intel(R) Core(TM) Ultra 9 275HX` (24 threads), `63,4 Gio` RAM, `git core.autocrlf=true` |
| **Hôte WSL2** | `Linux AGBLAPTOP 6.18.58.1-microsoft-standard-WSL2` (`go1.22.2` apt `< 1.26`, `python3 3.12.3`, `node` Linux absent, `gitleaks`/`trufflehog` absents) |
| **Outils Windows** | `go1.27.5 windows/amd64` · `rustc 1.99.1 (58cf8f9c3 2026-10-13)` (`x86_64-pc-windows-gnu`) · `cargo 1.99.1` · `rustfmt 1.10.0` · `clippy 0.1.99` · `node v26.15.0` · `npm 12.0.1` · `python 3.14.11` · `git 2.56.1.windows.2` · `govulncheck v1.5.0` (DB `2026-12-16`) · `cargo-audit` / `gitleaks` / `trufflehog` **absents** |
| **Dossier de preuves hors dépôt** | `%TEMP%\audit-fibpoly\` (`g3-check.log`, `g3-contract.log`, `go-test-race.log`, `g4-differentiel.log`, `g4-echelle-*.log`, `proto07-*.log`, `proto04-mutations.log`, `audit-probes.log`, `go-fibc-probe.log`, `rs-fibc-probe.log`, `rs-fibc-oom.log`, `eng-all-05-bench.log`, `hyg12_scan.py`) |

---

## 2. Verdict GO / NO-GO (§ 11.1)

**Verdict : `NO-GO`**

Décompte des constats ouverts : **0 Critique · 2 Haute · 6 Moyenne · 8 Mineure** (16 constats au total).

Conditions du [§ 11.1 d'`AuditCriteria.md`](../AuditCriteria.md#111-conditions-go--no-go) applicables à `FibPolyglotte/` :

- [ ] **Tous les critères `P0` validés (ou `NON EXÉCUTÉ` avec prérequis) et `0` constat Critique ou Haute ouvert** — **ÉCHEC** : `2` constats **Haute** ouverts (`AUDIT-FIBPOLY-001` sur `ARC-03`, `AUDIT-FIBPOLY-002` sur `HYG-04`/`ENG-POLY-03`), `3` critères `P0` en `ÉCHEC` (`HYG-04`, `ARC-03`, `ENG-POLY-02`) et `1` critère `P0` en `NON EXÉCUTÉ — prérequis : cargo-audit` (`HYG-08`).
- [x] **Porte `G3` verte sur clone neuf (`PROTO-07`) et `-race` exécuté** — **VALIDÉ** sur clone neuf Windows (`core.autocrlf=true`, `0` CR, `0` BOM, `npm ci` + `npm run check` exit `0`) et `go -C FibPolyglotte/go test -race -shuffle=on -count=3 ./...` vert *(note : `check:go` n'active pas `-race` par défaut, voir `AUDIT-FIBPOLY-006`)*.
- [ ] **Porte `G4` (`differentiel` et `echelle`) verte** — **ÉCHEC partiel** : `differentiel` vert (`885` entrées, `0` écart) et `echelle` certifié `100 % PASS` par paliers explicites (`1M..10M` 4/4, `100M..1B` 3/3, `10B` 2/2 Go/Rust, `py 100M` en `27,38 s`) ; vérifié que `echelle.ts:374,389` sélectionne tous les langages disponibles jusqu'à `10B` et que `l. 438` saute `--exp` au-delà de `10M`, d'où un dépassement de délai **déduit** (non laissé expirer 30 min) pour `npm --prefix FibPolyglotte run echelle` sans argument (`AUDIT-FIBPOLY-004`).
- [ ] **Contrôles de sûreté et absence de vulnérabilité connue** — **Partiel (`HYG-08` `P0`)** : `0` vulnérabilité sur `govulncheck` et `npm audit`, `0` dépendance Go tierce, `0` dépendance runtime npm, `0` résidu base 10 actif ; mais audit Rust **`NON EXÉCUTÉ — prérequis : cargo-audit`** (`PROTO-02`).
- [x] **Gardes prouvés capables d'échouer (`PROTO-04`)** — `4/4` mutations négatives détectées en échec (`HAR-11`, `HAR-6`, `PERF-GO-11`, `PERF-PY-01`/`08`) puis annulées proprement.
- [x] **Tous les constats Moyenne et Mineure consignés avec plan d'encodage** — `6` Moyenne et `8` Mineure documentés au [§ 5](#5-constats-exhaustifs) avec niveau de pyramide `1..4`.

---

## 3. Portes et contrôles exécutés

| Porte / Contrôle | Commande exécutée | Statut | Résumé mesuré |
|---|---|---|---|
| **G3 (installation)** | `npm --prefix FibPolyglotte ci` | **PASS** (`0`) | `4` devDeps ajoutées, `0` vulnérabilité, `0` dépendance runtime |
| **G3 (`check`)** | `npm --prefix FibPolyglotte run check` | **PASS** (`0`) | `go vet`/`go test`, `cargo clippy --all-targets -- -D warnings`, `cargo test`, `tsc --noEmit`, `node --test "ts/**/*.test.ts"`, `unittest`, contrat 4×`153` (`151` pass, `2` skipped Win `CLI-V04`) en `50 s` |
| **Contrat complet** | `npm --prefix FibPolyglotte run contract` | **PASS** (`0`) | `549` tests (`544` pass, `0` fail, `5` skipped Win `CLI-V04`), `16,8 s` |
| **Formatage Rust** | `cargo fmt --manifest-path FibPolyglotte/rust/Cargo.toml --all -- --check` | **PASS** (`0`) | `0` écart de formatage |
| **Allocations Rust** | `cargo test --manifest-path FibPolyglotte/rust/Cargo.toml --test alloc -- --nocapture` | **PASS** (`0`) | `3/3` pass (`PERF-RS-9`, `PERF-RS-10`, `PERF-RS-21`) |
| **Stabilité Go (`TST-05`)** | `go -C FibPolyglotte/go test -race -shuffle=on -count=3 ./...` | **PASS** (`0`) | `ok fib 4.504s`, `ok fib/cmd/fib 5.640s`, `0` data race |
| **G4a (`differentiel`)** | `npm --prefix FibPolyglotte run differentiel` | **PASS** (`0`) | `témoin : passé`, `885` entrées (`651` grammaire, `170` valeurs, `64` env, `0` desc. Win), `0` écart (`1m39s`) |
| **G4b (`echelle` par paliers)** | `npm --prefix FibPolyglotte run echelle -- ...` | **PASS par paliers / NON EXÉCUTÉ sans argument (timeout déduit)** | **Vérifié** : `1M` & `10M` 4/4 (`465629b3b1ae`, `eecaad085086`), `100M` & `1B` 3/3 (`db66424f296e`, `c084099bdc04`), `10B` 2/2 Go/Rust (`725499faec5b`), `py 100M` `27,38 s` (`31,3×` vs `10M`) + `echelle.ts:374,389` lance tous les langages disponibles jusqu'à `10B` et `l. 438` saute `--exp > 10M` ; **déduit** (sans laisser expirer 30 min) : dépassement de `DEFAULT_STREAM_TIMEOUT` sur `py` à `10B` (`AUDIT-FIBPOLY-004`) |
| **Parité `--exp` haute échelle** | `fib --exp N` (Go & Rust, `N ∈ {100M, 1B, 10B}`) | **PASS** (`0`) | `4.737103e+20898763`, `7.952318e+208987639`, `1.413521e+2089876402` (identiques à `TARGETS[2..4].exp7`) |
| **Vulnérabilités Go/npm** | `govulncheck -C FibPolyglotte\go ./...` ; `npm --prefix FibPolyglotte audit --omit=dev` | **PASS** (`0`) | `No vulnerabilities found.` (Go) ; `found 0 vulnerabilities` (npm) |
| **Vulnérabilités Rust** | `cargo audit` | **NON EXÉCUTÉ** | Prérequis manquant : `cargo-audit` non installé |
| **Bench (`ENG-ALL-05`)** | `npm --prefix FibPolyglotte run bench -- --runs 5` | **PASS** (`0`) | `10` scénarios mesurés ; écarts `-25 %` à `-53 %` vs tableau `ADR-0005` du README (`AUDIT-FIBPOLY-009`) |
| **Oracle (`ENG-POLY-04`)** | `python FibPolyglotte/contracts/generer_oracle.py` + `git diff --exit-code` | **PASS** (`0`) | `229 464 o`, `2 001` trames, SHA-256 `5458D54C153B7C8A...655A` identique octet à octet |
| **Clone neuf (`PROTO-07`)** | `git clone` (`core.autocrlf=true`) + scan `HYG-01` + `npm ci` + `npm run check` | **PASS** (`0`) | `53` fichiers contrôlés (`0` BOM, `0` CR, `0` erreur UTF-8), `G3` vert, `0` fichier non ignoré dans `git status` |
| **Mutations (`PROTO-04`)** | `4` violations témoins (`oracle.ts`, `package.json`, `go/fib.go`, `python/fib.py`) | **PASS** (`4/4` détectées) | Échec immédiat (exit `1`) sur `HAR-11`, `HAR-6`, `PERF-GO-11`, `PERF-PY-01`/`08`, puis `git checkout --` propre |
| **G3 / `CLI-V04` sous WSL2** | Vérification environnement WSL2 | **NON EXÉCUTÉ** | Prérequis manquant : `node` Linux `>= 24.2` absent et `go` Linux `1.22.2 < 1.26` |
| **Dérive de base (`PROTO-08`)** | `git diff --stat 6d7b643 68a56d4` | **PASS** (`0`) | `AuditCriteria.md` seul modifié (`51+ / 8-`) ; `0` fichier code/doc modifié dans `FibPolyglotte/` |
| **Secrets & historique (`HYG-12`)** | `gitleaks` / `trufflehog` + balayage regex `FibPolyglotte/` & `git log -p -- FibPolyglotte/` | **NON EXÉCUTÉ — prérequis : `gitleaks`** | `gitleaks`/`trufflehog` absents (Win + WSL2) ; balayage regex compensatoire : `0` secret sur `53` fichiers suivis (hors `.fibc`), `0` sur `34` commits (`3 392 001 o`), `0` fichier `.env`/clé dans `--all`, `.env`/`.env.local` ignorés dans `.gitignore` racine l. 22–23 |

---

## 4. Matrice exhaustive des critères applicables

| ID | P | Statut | Preuve reproductible |
|---|---|---|---|
| **`PROTO-01`** | P0 | **VALIDÉ** | Toutes les vérifications s'appuient sur sorties de commandes, sondes compilées Go/Rust/Node et exécutions réelles consignées dans `%TEMP%\audit-fibpoly\`. |
| **`PROTO-02`** | P0 | **VALIDÉ** | Prérequis absents (`cargo-audit`, `gitleaks`, `node`/`go` WSL2) explicitement marqués `NON EXÉCUTÉ — prérequis : <outil>`, sans extrapolation statique. |
| **`PROTO-03`** | P0 | **VALIDÉ** | `16` constats consignés sans filtre (dont `8` mineurs) au gabarit exact du [§ 11.3](../AuditCriteria.md#113-gabarit-de-constat). |
| **`PROTO-04`** | P0 | **VALIDÉ** | `4` mutations négatives déclenchent exit `1` : retrait `Object.freeze` (`oracle.ts` → `HAR-11`), ajout `differentiel` dans `contract` (`package.json` → `HAR-6`), `matrix→fast` (`go/fib.go` → `PERF-GO-11`), `import decimal` (`python/fib.py` → `PERF-PY-01`/`08`) ; `git diff` vide après restauration. |
| **`PROTO-05`** | P0 | **VALIDÉ** | `0 CU` consommée ; aucun appel réseau ni commande Colab exécuté. |
| **`PROTO-06`** | P0 | **VALIDÉ** | En-tête de provenance complet au [§ 1](#1-provenance-proto-06) ; journaux bruts archivés hors dépôt dans `%TEMP%\audit-fibpoly\`. |
| **`PROTO-07`** | P0 | **VALIDÉ** | `git clone` local sous `core.autocrlf=true` dans `%TEMP%\audit-fibpoly\fresh-clone` : `HYG-01` `0` BOM / `0` CR / `oracle_match=True`, `npm ci` (`0`), `npm run check` (`0`), `git status --porcelain` propre. |
| **`PROTO-08`** | P0 | **VALIDÉ** | `git diff --stat 6d7b643 68a56d4` : seul `AuditCriteria.md` a changé (`1 file changed, 51 insertions(+), 8 deletions(-)`), `0` dérive dans `FibPolyglotte/`. |
| **`HYG-01`** | P0 | **VALIDÉ** | `git ls-files --eol FibPolyglotte/` : `52` fichiers texte en `i/lf w/lf attr/text=auto eol=lf`, `oracle.fibc` en `i/-text w/-text`. Scan binaire workspace et clone neuf : `0` BOM, `0` CR, `0` erreur UTF-8. *(Note mineure : `AUDIT-FIBPOLY-011`.)* |
| **`HYG-02`** | P0 | **SANS OBJET** | `0` script `.ps1` dans `FibPolyglotte/`. |
| **`HYG-03`** | P1 | **SANS OBJET** | `0` script `.sh` et `0` `Makefile` dans `FibPolyglotte/`. |
| **`HYG-04`** | P0 | **ÉCHEC** | `0` `//nolint`, `0` `#nosec`, `0` `@ts-ignore`/`@ts-expect-error`/`as any`, `0` `#[allow]`, `0` `# noqa`/`# type: ignore` ; `unsafe` confiné à `rust/tests/alloc.rs:22-36` avec `// SAFETY :` vérifiable ; `clippy -D warnings` et `tsc --noEmit` verts. **Mais** `rust/src/main.rs` supprime toutes les erreurs d'écriture/flush sur `stdout` (`let _ = ...`) sous un commentaire-alibi (`AUDIT-FIBPOLY-002`). Voir aussi `AUDIT-FIBPOLY-006`, `AUDIT-FIBPOLY-015`. |
| **`HYG-05`** | P1 | **VALIDÉ** | Scan sur les 4 langages : `0` résidu base 10 actif (`Decimal`, `set_int_max_str_digits`, `toString(10)` sur `F(n)`, `--export-dec`). Seules occurrences bénignes : `.Pos().String()` dans `go/fib_internal_test.go`, liste de jetons interdits dans `python/test_fib.py:645`, commentaire dans `ts/src/cli.ts:168`. |
| **`HYG-06`** | P1 | **VALIDÉ** | Après `G3`, `G4` et `bench`, `git status --porcelain FibPolyglotte/` est vide ; `--ignored` montre uniquement `.build/`, `node_modules/`, `python/__pycache__/`, `rust/target/`. *(Note : `PRE-09` concerne la racine hors `FibPolyglotte/`.)* |
| **`HYG-07`** | P2 | **SANS OBJET** | `0` dossier `.agents/` ni `SKILL.md` dans `FibPolyglotte/`. |
| **`HYG-08`** | P0 | **NON EXÉCUTÉ — prérequis : `cargo-audit`** | Vérifié pour Go (`go/go.mod` `0` dép. tierce, pas de `go.sum`, `govulncheck` `0` vuln.) et npm (`npm ci` `4` devDeps, `0` dép. runtime, `npm audit --omit=dev` et `npm audit` à `0` vuln.) ; `Cargo.toml` limité à `num-bigint = "0.5"` (`0.5.1` + `autocfg`, `num-integer`, `num-traits`). `cargo audit` absent de l'hôte (`PROTO-02`). |
| **`HYG-09`** | P1 | **VALIDÉ** | [`LICENSE`](../LICENSE) (Apache 2.0) et [`NOTICE`](../NOTICE) couvrent `FibPolyglotte/` et attestent que [`contracts/oracle.fibc`](contracts/oracle.fibc) est généré par la formule de Binet ([`contracts/generer_oracle.py`](contracts/generer_oracle.py)), non copié de l'OEIS. |
| **`HYG-10`** | P2 | **ÉCHEC** | `PRE-15` confirmé : `go 1.26` vs `1.26.0` (`cockpit`) / `1.26.1` (`FibCPU`), `typescript ^7.0.2` et `@types/node ^24.19.2` vs `^5.8.3` / `^22.14.0` (`cockpit/web`), et `npm install` dans `README.md:164` (`AUDIT-FIBPOLY-010`). `Cargo.lock` et `package-lock.json` bien suivis. |
| **`HYG-11`** | P1 | **NON EXÉCUTÉ — prérequis : `node` Linux `>= 24.2` et `go` Linux `>= 1.26` dans WSL2** | `PRE-06` confirmé : aucune CI distante (`AUDIT-FIBPOLY-007`) ; parité WSL2 non exécutable sur cet hôte (`node` absent et `go 1.22.2` dans WSL2). |
| **`HYG-12`** | P1 | **NON EXÉCUTÉ — prérequis : `gitleaks`** | `gitleaks` et `trufflehog` absents sous Windows et WSL2. Balayage regex compensatoire (`%TEMP%\audit-fibpoly\hyg12_scan.py`) sur les `53` fichiers suivis hors `.fibc` (`0` occurrence) et l'historique complet `git log -p -- FibPolyglotte/` (`34` commits, `3 392 001` octets, `0` clé privée, jeton GitHub/AWS/Google/Slack/JWT, assignation secrète ni `.dev-token`) ; `0` fichier `.env`/`.pem`/`.key` dans `git log --all -- FibPolyglotte/` ; `.env` et `.env.local` ignorés dans `.gitignore` racine l. 22–23. |
| **`HYG-13`** | P2 | **SANS OBJET** | `0` `Dockerfile` dans `FibPolyglotte/` (critère propre à `FibCPU/Dockerfile`). |
| **`ARC-01`** | P0 | **VALIDÉ** | `go -C FibPolyglotte/go list -f '{{.ImportPath}} -> {{.Imports}}' ./...` et scan des 4 langages : `0` import ou référence vers `FibCPU`, `FibGPU`, `FibCPUGPU`, `cockpit` ou `tests` ; aucune écriture hors `FibPolyglotte/`. |
| **`ARC-02`** | P0 | **VALIDÉ** | Graphe Go acyclique à `2` paquets : `fib/cmd/fib -> fib`, `fib` feuille pure stdlib. |
| **`ARC-03`** | P0 | **ÉCHEC** | Les 4 CLI produisent des trames `"FIBC"` v1 canoniques et identiques octet à octet (`549` tests contrat + `echelle`), **mais** les décodeurs [`go/fibc.go`](go/fibc.go) et [`rust/src/fibc.rs`](rust/src/fibc.rs) acceptent `(n=5, bitlen=0)` et `(n=0, bitlen=1)`, paniquent/avortent sur `bitlen = 2^61 + 1`, et `go/fibc.go` manque d'un lecteur streaming `O(1)` (`AUDIT-FIBPOLY-001`). En outre, `ts/src/fibc.ts` et `contracts/oracle.ts` convertissent `bitlen` en `Number` sans borne `2^61` (`AUDIT-FIBPOLY-003`). |
| **`ARC-04`** | P1 | **SANS OBJET** | Aucune implémentation `"FIBS"`, `"FIBM"` ni `zstd` dans `FibPolyglotte/`. |
| **`ARC-05`** | P0 | **VALIDÉ** | `0` `float64`/`f64`/`Math.log`/`float(` sur les 4 formateurs `--exp` ; parité 4/4 vérifiée sur `P ∈ {1, 7, 15, 34}` dont half-to-even (`F(10) -> 6e+01`) et report (`F(16) -> 1e+03`), plus parité Go = Rust à `100M`, `1B` et `10B`. |
| **`ARC-06`** | P1 | **SANS OBJET** | Aucun IPC JSONL worker natif dans `FibPolyglotte/`. |
| **`ARC-07`** | P1 | **VALIDÉ** | Codes `0`, `2` (usage) et `3` (discordance `--algo all`) alignés sur les 4 CLI et vérifiés par les tests de contrat et unitaires F3. *(Comportement I/O `stdout` Rust traité sous `HYG-04`/`ENG-POLY-03`.)* |
| **`ENG-ALL-01`** | P0 | **VALIDÉ** | Matrice de `28` entrées limites (`-1`, `-0`, `+5`, `007`, `0000`, espaces, `1e9`, `0x10`, `""`, `2^64-1`, `2^64`, `10^10+1`, `20..10`, doublons `5,5,5`, plages `100000`/`100001`, `--precision 00/007/34/35`) exécutée sur les 4 CLI : parité 4/4 des codes de sortie et empreintes `stdout`, messages d'erreur ASCII en code `2`, aucune panique. |
| **`ENG-ALL-02`** | P0 | **VALIDÉ** | `3` exécutions répétées par CLI et algorithme sur `10000` (`fast`/`matrix`/`iterative` → `d4f0fd993a07`), `2000000` (`fast`/`matrix` NTT Go/Rust → `8c9bc514ccc6`) et `8000000` (`fast` NTT TS → `13e6f60dd678`) : déterminisme `100 %`, complété par la parité SHA-256 `1M..10B` de `echelle.ts`. |
| **`ENG-ALL-03`** | P1 | **ÉCHEC** | Aucun garde pré-allocation RAM/disque ni option `--memory-limit` ni code `4` dans `FibPolyglotte/` (`AUDIT-FIBPOLY-008`). |
| **`ENG-ALL-04`** | P1 | **VALIDÉ** | Erreurs Go idiomatiques (`%w`), aucune panique atteignable par la CLI, `runtime.NumGoroutine()` mesuré à `1 -> 1` avant/après `fib.Fib(2_000_000, "fast")`. *(Note mineure : `AUDIT-FIBPOLY-013` sur `panic` de bibliothèque dans `go/exp.go`.)* |
| **`ENG-ALL-05`** | P1 | **ÉCHEC** | Re-mesure `npm run bench -- --runs 5` et `echelle` effectuée sur `Core Ultra 9 275HX` : le tableau `README.md:47-58` omet CPU et SHA et conserve des médianes décimales `ADR-0005` sans mention « historique » (écarts `-25 %` à `-53 %`) ; le tableau `ADR-0006` omet le SHA (`AUDIT-FIBPOLY-009`). |
| **`ENG-POLY-01`** | P1 | **VALIDÉ** | Zéro fichier partagé entre `go/`, `rust/`, `ts/`, `python/` ; analyse manuelle des arguments conforme `ADR-0001`/`0002` ; erreurs ASCII en code `2` vérifiées sur les 4 CLI. |
| **`ENG-POLY-02`** | P0 | **ÉCHEC** | Arithmétique NTT 2×64b Go/Rust (`P1*P2 ≈ 8,13e36 >> 4,95e27`, `4*P < 2^64`) jusqu'à `10B`, NTT 3×32b TS (`montMul` erreur `<= 2^-19 << 0,5`) jusqu'à `1B`, `rust/tests/alloc.rs` `3/3` PASS et Python `-I -S` sans base 10 vérifiés. **Mais** pool `worker_threads` TS incomplet avec risque d'interblocage `Atomics.wait` (`AUDIT-FIBPOLY-005`) et harnais `echelle.ts` non aligné sur les paliers post-`ADR-0006` avec `--exp` sauté au-delà de `10M` (`AUDIT-FIBPOLY-004`). *(Note mineure : `AUDIT-FIBPOLY-014`.)* |
| **`ENG-POLY-03`** | P1 | **ÉCHEC** | Parité `--list N`, `A..B`, `n1,n2,...` en `bin`/`exp`/`none` et `MAX_LIST = 100 000` validées (`--list 100000 --exp` : `1 546 885 o`, SHA-256 `5b373111a3f4` 4/4). **Mais** sur `stdout` fermé (`EPIPE`, `--list 50000`), Rust ignore l'erreur, calcule les 50 000 termes et sort en code `0` (`AUDIT-FIBPOLY-002`). *(Note mineure : `AUDIT-FIBPOLY-016`.)* |
| **`ENG-POLY-04`** | P1 | **VALIDÉ** | `python FibPolyglotte/contracts/generer_oracle.py` régénère `contracts/oracle.fibc` à l'identique (`229 464 o`, `2 001` trames, `git diff --exit-code` = `0`) ; `terms()` et `rawFrames()` gelés par `Object.freeze`, prouvé par mutation négative `HAR-11`. |
| **`TST-05`** | P1 | **VALIDÉ** | `go -C FibPolyglotte/go test -race -shuffle=on -count=3 ./...` vert (`3` passes mélangées, `0` instabilité). *(Absence de `-race -shuffle=on` dans `package.json:check:go` consignée en `AUDIT-FIBPOLY-006`.)* |
| **`DOC-04`** | P1 | **ÉCHEC** | Compteurs vérifiés exacts : `549` tests contrat (`132×4 + 6 + 15`), `6` ADR, `2 001` trames / `229 464 o` (`oracle.fibc`), `77` `PERF-*` uniques (`21/22/20/14`), LOC prod `3 181 / 3 455 / 2 973 / 671`. **Mais** décompte `BIB-*` inexact dans `README.md:90` (`AUDIT-FIBPOLY-012`) et tableau `bench` périmé (`AUDIT-FIBPOLY-009`). |
| **`DOC-05`** | P2 | **VALIDÉ** | Vérificateur de liens sur les `11` `.md` existants de `FibPolyglotte/` (`83` liens relatifs et ancres) : `0` lien ou ancre brisé ; `git grep -E 'PRD\.md\|PLAN\.md' -- FibPolyglotte/` confirme `0` lien brisé (`PRE-16` hors périmètre `FibPolyglotte/`, [`README.md`](README.md) l. 144 renvoie explicitement vers l'historique d'origine pour le PRD supprimé en `e504042`) ; rédaction en français canadien avec termes techniques en anglais. |

---

## 5. Constats exhaustifs

### Sévérité Haute

```text
ID          AUDIT-FIBPOLY-001
Sévérité    Haute
Critère     ARC-03
Lieu        FibPolyglotte/go/fibc.go:199-247,78,130 ; FibPolyglotte/rust/src/fibc.rs:160-207,129 ; FibPolyglotte/python/fib.py:177 ; FibPolyglotte/go/fib_test.go:483 ; FibPolyglotte/go/cmd/fib/main_test.go:176-184
Preuve      Sondes compilées contre DecodeFIBCStream (Go) et read_fibc_frame (Rust) sur trames forgées de 24-32 octets :
            - (n=5, bitlen=0) -> Go: ACCEPTED (frames=1, N=5, BitLen=0) ; Rust: ACCEPTED (n=5, bitlen=0)
            - (n=0, bitlen=1, limbs=[1]) -> Go: ACCEPTED (frames=1, N=0, BitLen=1) ; Rust: ACCEPTED (n=0, bitlen=1)
            - (n=1, bitlen=2^61+1 = 2305843009213693953, 24 o) -> Go: PANIC: runtime error: makeslice: len out of range ; Rust: memory allocation of 288230376151711752 bytes failed (abort, exit -1073740791)
            De plus, go/fib_test.go:483 (WriteFIBCBig(&buf, 1, 0)) et go/cmd/fib/main_test.go:176-184 émettent et valident des trames invalides (n > 0, bitlen == 0).
Cause       1) Ni les décodeurs Go/Rust ni les encodeurs Go/Rust/Python ne vérifient la bijection canonique (n == 0) == (bitlen == 0).
            2) go/fibc.go:224 teste limbCountU > uint64(math.MaxInt/8), code mort sur 64 bits (max limbCountU = 2^58 < 2^60 - 1), et rust/src/fibc.rs:186-191 alloue vec![0u8; byte_len] avant toute borne bitlen <= 2^61 ou lecture incrémentale.
            3) go/fibc.go n'expose que DecodeFIBCStream ([]FIBCFrame complet en mémoire) sans lecteur incrémental trame par trame O(1).
Remède      Niveau 2 (type/contrat API) + Niveau 3 (tests comportementaux) — Imposer bitlen <= 1<<61 (constante FIBCMaxBitLen) et (n == 0) == (bitlen == 0) dans chaque encodeur et décodeur Go/Rust/Python ; lire le payload par blocs bornés (ou io.LimitReader / Read::take) sans pré-allocation sur en-tête non fiable ; exposer ReadFIBCFrame(r io.Reader) en Go ; corriger go/fib_test.go:483 et main_test.go:176-184 et ajouter une matrice de vecteurs négatifs FIBC dans go/fib_test.go, rust/src/fibc.rs et un fuzzer Go FuzzDecodeFIBCStream.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-002
Sévérité    Haute
Critère     HYG-04, ENG-POLY-03
Lieu        FibPolyglotte/rust/src/main.rs:215-228,244-245,279-293,304-317
Preuve      Exécution réelle EPIPE sur --list 50000 (lecteur fermé après 64 Kio) :
            - Go : exit 1 en 34,8 ms (fib: erreur ecriture : "write /dev/stdout: The pipe is being closed.")
            - TS : exit 1 en 416 ms (Error: EPIPE: broken pipe, write)
            - Python : exit 120 en 83,4 ms (BrokenPipeError)
            - Rust : exit 0 en 95,7 ms, stderr vide (calcule les 50 000 termes jusqu'au bout)
            Revue de rust/src/main.rs:219-227,279-293,304-317 : tous les write_fibc / write_all / flush sont entourés de let _ = ... sous le commentaire ligne 215 « en ignorant les erreurs I/O (stdout fermé hors contrat) ».
Cause       Suppression indifférenciée de toute io::Error sur stdout via let _ = ... au lieu de propager les erreurs I/O (et d'arrêter la boucle sur BrokenPipe). Sur disque plein (ENOSPC) ou erreur EIO lors d'une redirection vers fichier, la CLI Rust produit silencieusement un fichier FIBC tronqué avec code de sortie 0.
Remède      Niveau 1 (architecture/contrôle de flux) + Niveau 3 (test comportemental) — Propager io::Result<()> dans write_single, stream_fib_range et execute ; interrompre immédiatement le streaming sur BrokenPipe et retourner un code non nul avec message ASCII sur stderr pour toute erreur d'écriture (ENOSPC, EIO, BrokenPipe) comme en Go ; ajouter un test unitaire avec un Write factice échouant (BrokenPipe et WriteZero/StorageFull) vérifiant l'arrêt immédiat et le code de sortie non nul.
Statut      Ouvert
```

### Sévérité Moyenne

```text
ID          AUDIT-FIBPOLY-003
Sévérité    Moyenne
Critère     ARC-03
Lieu        FibPolyglotte/ts/src/fibc.ts:399-406 ; FibPolyglotte/contracts/oracle.ts:91-96 ; FibPolyglotte/contracts/echelle.ts:156-162
Preuve      Sonde sur contracts/oracle.ts avec en-tête 24 o (n=1, bitlen=2^61+1 = 2305843009213693953) :
            REJECTED: payload FIBC tronqué pour n=1 (attendu 288230376151711740 o, disponible 0 o)
            (288230376151711740 != 288230376151711752 exact : perte de 12 octets par arrondi float64).
            Dans ts/src/fibc.ts:399-406, nBig et bitLenBig sont convertis par Number(...) avant calcul de limbs64 et (bitLen - 1) % 64, sans rejet explicite de bitlen > 2^61 ni lecteur multi-trames O(1).
            Dans contracts/echelle.ts:156-162 (StreamVerifier), les champs #n, #bitlen et #expectedLimbs conservent bien le type bigint (sans perte float64), mais aucun rejet explicite de bitlen > 2^61 (ARC-03) n'est appliqué à l'analyse d'en-tête.
Cause       Conversion directe bigint -> number (précision 53 bits) sans garde préalable bitlen <= (1n << 61n) ni vérification Number.isSafeInteger avant arithmétique sur tailles.
Remède      Niveau 2 (validation explicite) + Niveau 3 (tests unitaires) — Rejeter explicitement bitlen > (1n << 61n) (en bigint avant toute conversion Number) dans ts/src/fibc.ts, contracts/oracle.ts et StreamVerifier (contracts/echelle.ts), conserver les calculs de taille en bigint ou bornés à MAX_SAFE_INTEGER, et ajouter un lecteur streaming multi-trames O(1) (générateur sur flux) dans ts/src/fibc.ts avec cas de test bitlen = 2^61 + 1.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-004
Sévérité    Moyenne
Critère     ENG-POLY-02 (Porte G4)
Lieu        FibPolyglotte/contracts/echelle.ts:374,389,438 ; FibPolyglotte/contracts/lancement.ts:111
Preuve      Vérifié (mesures réelles + lecture du code) :
            - `npm --prefix FibPolyglotte run echelle -- py 100000000` -> `[  100000000] py   | calcul  27377.7 ms | total  27647.1 ms | PASS`, contre `874,8 ms` mesuré à `10M` (facteur `31,3×` par décade, cohérent avec Karatsuba `O(N^{1,585})`).
            - Sans argument, `parseArgs` (`echelle.ts:374`) sélectionne `targets: [...TARGETS]` (`1M..10B`) et `main` (`echelle.ts:389`) sélectionne `ids = parsed.ids.length ? parsed.ids : available` (via `present()`, soit `go, rust, ts, py` sur cet hôte), lançant `py` et `ts` jusqu'à `10B`.
            - `echelle.ts:438` (`if (verdict.ok && target.n <= 10_000_000)`) saute la vérification `--exp` sur `100M`, `1B` et `10B`, laissant les constantes `TARGETS[2..4].exp7` jamais vérifiées.
            Déduit (non laissé expirer 30 min en exécution directe) : l'extrapolation du facteur Karatsuba (`31,3×`/décade) projette `py` à ~14-18 min sur `1B` et > 8-11 h sur `10B`, dépassant `DEFAULT_STREAM_TIMEOUT = 1 800 000 ms` (`lancement.ts:111`) lors d'un appel `npm --prefix FibPolyglotte run echelle` sans argument.
Cause       echelle.ts n'a pas été adapté aux paliers certifiés par langage après le retrait de libmpdec en Python (ADR-0006, README.md:64-68), et le plafond 10_000_000 de la ligne 438 fige une ancienne limite pré-O(1).
Remède      Niveau 1 (architecture harnais) + Niveau 3 (test HAR-10) — Déclarer dans echelle.ts le palier certifié maximal par langage (go/rust: 10B, ts: 1B, py: 10M ou 100M) en mode par défaut (avec option --all pour forcer hors palier) afin que `npm run echelle` passe en temps borné, et activer la vérification `--exp` sur toutes les cibles (1M..10B) couvertes par TARGETS.exp7 (vérification déjà O(1) sur le résultat calculé).
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-005
Sévérité    Moyenne
Critère     ENG-POLY-02
Lieu        FibPolyglotte/ts/src/ntt.ts:960-966,995-1001,1069-1078,1171-1184
Preuve      Revue ligne à ligne de ts/src/ntt.ts :
            - Ligne 1176 : le fil principal bloque dans Atomics.wait(ctrl, 1, done) sans délai d'attente, figeant la boucle d'événements Node.js.
            - Lignes 1070-1075 : worker.on('error', ...) tente de remplir next.workerError et réveiller ctrl[1], mais ne peut jamais s'exécuter tant que le fil principal reste bloqué dans Atomics.wait (interblocage permanent sur crash natif/OOM/terminate() hors try/catch ligne 937, et perte de w.workerError sur exception JS capturée ligne 960).
            - Ligne 995 : releaseWorkers(w) est privée (non exportée), laissant workers et SharedArrayBuffer multi-Gio résidents en mémoire pour tout appelant bibliothèque jusqu'à la fin du processus (seul worker.unref() ligne 1077 permet la sortie CLI).
Cause       Mélange d'une barrière synchrone bloquante (Atomics.wait infini sur le fil principal) avec une détection de panne asynchrone sur boucle d'événements (worker.on('error')), et absence d'API publique de libération du pool.
Remède      Niveau 1 (architecture concurrence) + Niveau 3 (test comportemental) — Remplacer l'attente infinie par une boucle bornée ou une barrière supervisée par délai/watchdog (ou rendre le calcul NTT asynchrone côté bibliothèque) et détecter la disparition d'un worker (heartbeat ou timeout sur Atomics.wait + terminate() de tout le pool en cas d'échec) ; exporter une fonction `disposeNttPool()` (appelée aussi dans `finally` de `cli.ts` sur erreur/EPIPE) et ajouter un test simulant l'échec d'un worker.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-006
Sévérité    Moyenne
Critère     HYG-04, HYG-08, TST-05
Lieu        FibPolyglotte/package.json:6-9
Preuve      Lecture de FibPolyglotte/package.json:6-9 :
            - "check:go": "go -C go vet ./... && go -C go test ./... && node contracts/cli.test.ts go" (ni -race, ni -shuffle=on, ni govulncheck)
            - "check:rust": "cargo clippy ... && cargo test ... && node contracts/cli.test.ts rust" (ni cargo fmt --all -- --check, ni cargo audit)
            - "check:py": "python -m unittest discover -s python && node contracts/cli.test.ts py" (aucun analyseur statique ruff/mypy)
            (Tous les contrôles disponibles exécutés manuellement lors de l'audit sont verts : go test -race -shuffle=on -count=3, govulncheck, cargo fmt --check.)
Cause       Les scripts npm de porte locale n'intègrent pas l'ensemble des analyseurs requis par le régime Production (race detector, formatage Rust, vulnérabilités, lint Python).
Remède      Niveau 2 (lint/porte CI) — Ajouter `-race -shuffle=on` dans `check:go`, `cargo fmt --all -- --check` dans `check:rust`, et un script `audit:deps` exécutant `govulncheck`, `npm audit --omit=dev` et `cargo audit` (avec échec explicite si un outil manque en CI) ; évaluer l'ajout de `ruff check python/`.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-007
Sévérité    Moyenne
Critère     HYG-11 (PRE-06)
Lieu        FibPolyglotte/ (absence de workflow racine .github/workflows/)
Preuve      Aucun dossier .github/ à la racine du dépôt ni dans FibPolyglotte/ (seul FibCPU/.github/workflows/ci.yml existe, inactif dans ce monorepo). Sous Windows, `npm run contract` saute 5 tests `CLI-V04` (fd 2 fermé : `544 pass, 5 skipped`) ; sous WSL2 sur cet hôte, `node` Linux est absent et `go` vaut `1.22.2` (`< 1.26`), empêchant l'exécution de G3 et `CLI-V04` côté Linux.
Cause       Absence de pipeline CI distante multi-OS (Windows + Linux) exécutant G3 (dont `CLI-V04` actif sous Linux) sur chaque commit.
Remède      Niveau 2 (CI distante) — Ajouter un workflow GitHub Actions racine `.github/workflows/ci.yml` avec matrice `ubuntu-latest` + `windows-latest` exécutant `npm --prefix FibPolyglotte ci`, `npm --prefix FibPolyglotte run check` (avec `-race` et `cargo fmt --check`) et `npm --prefix FibPolyglotte run contract` (exécutant `CLI-V04` sur Ubuntu), et installer Node `>= 24.2` + Go `>= 1.26` dans WSL2 pour la parité locale.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-008
Sévérité    Moyenne
Critère     ENG-ALL-03
Lieu        FibPolyglotte/go/ntt.go ; FibPolyglotte/rust/src/ntt.rs ; FibPolyglotte/ts/src/ntt.ts ; FibPolyglotte/go/cmd/fib/main.go ; FibPolyglotte/rust/src/main.rs ; FibPolyglotte/ts/src/cli.ts
Preuve      Inspection des quatre CLI et moteurs NTT : aucune sonde de mémoire RAM disponible avant l'allocation des tampons NTT multi-Gio (~3-4 Gio en Go/Rust, > 6 Gio de SharedArrayBuffer en TS à 10B), aucune option `--memory-limit` et aucun code de sortie `4` (contrat limité à `0`/`2`/`3` selon ARC-07).
Cause       Le contrat initial `FibPolyglotte` (ADR-0001 à 0006) repose exclusivement sur le plafond statique `MAX_INDEX = 10_000_000_000` et n'inclut pas le garde RAM pré-allocation exigé par `ENG-ALL-03` sur l'ensemble des moteurs.
Remède      Niveau 1 (contrat/architecture) ou Niveau 4 (dérogation documentée) — Soit ajouter un garde pré-allocation RAM (et option `--memory-limit` + code `4`) sur les 4 moteurs au-delà du seuil NTT (`>= 100M`), soit documenter formellement dans `FibPolyglotte/docs/adr/` et `AuditCriteria.md` que `ENG-ALL-03` (code `4`) est hors périmètre du contrat minimaliste `FibPolyglotte`.
Statut      Ouvert
```

### Sévérité Mineure

```text
ID          AUDIT-FIBPOLY-009
Sévérité    Mineure
Critère     ENG-ALL-05, DOC-04
Lieu        FibPolyglotte/README.md:47-68
Preuve      Exécution `npm --prefix FibPolyglotte run bench -- --runs 5` sur `Core Ultra 9 275HX` (SHA `6d7b643`) :
            - `terme (1000000, fast)` TS : `48,8 ms` mesuré vs `65,4 ms` publié (-25,4 %)
            - `liste 10000 (bin)` : Rust `11,0 ms` vs `23,5 ms` (-53,2 %), Python `35,7 ms` vs `70,4 ms` (-49,3 %), TS `55,5 ms` vs `67,4 ms` (-17,7 %)
            De plus, le tableau lignes 47-58 omet le CPU et le SHA Git et ne porte pas la mention « historique » (contrairement aux lignes 70-78) ; le tableau ADR-0006 (lignes 60-68) omet le SHA Git.
Cause       Mise à jour partielle de `README.md` lors d'ADR-0006 : `bench.ts` a basculé en binaire avec 3 lignes de liste (`bin`/`exp`/`none`) sans rafraîchir ni étiqueter « historique » le premier tableau, et sans consigner le SHA Git de mesure.
Remède      Niveau 4 (documentation) + Niveau 2 (sortie bench) — Faire imprimer le SHA Git (`git rev-parse --short HEAD`) et le CPU dans l'en-tête de `contracts/bench.ts` et `contracts/echelle.ts`, marquer le tableau ADR-0005 comme « historique (décimal) » et ajouter les médianes `bench` ADR-0006 + SHA dans `README.md`.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-010
Sévérité    Mineure
Critère     HYG-10 (PRE-15)
Lieu        FibPolyglotte/go/go.mod:3 ; FibPolyglotte/package.json:16-19 ; FibPolyglotte/README.md:164
Preuve      Relevé des versions : `FibPolyglotte/go/go.mod` déclare `go 1.26` (vs `1.26.0` dans `cockpit/go.mod`, `1.26.1` dans `FibCPU/go.mod`) ; `FibPolyglotte/package.json` déclare `typescript: ^7.0.2` et `@types/node: ^24.19.2` (vs `^5.8.3` et `^22.14.0` dans `cockpit/web/package.json`) ; `FibPolyglotte/README.md:164` indique `npm install` au lieu de `npm ci`.
Cause       Absence de contrôle transverse d'alignement des directives de version dans le monorepo et commande `npm install` non actualisée en `npm ci` dans le guide de démarrage.
Remède      Niveau 2 (garde de cohérence) + Niveau 4 (documentation) — Remplacer `npm install` par `npm ci` dans `FibPolyglotte/README.md:164`, harmoniser la directive `go` (`1.26.1` ou `1.26` partout) et documenter ou aligner l'écart TypeScript 7 vs 5.8 entre `FibPolyglotte` et `cockpit/web`.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-011
Sévérité    Mineure
Critère     HYG-01
Lieu        FibPolyglotte/.gitattributes:1
Preuve      Contenu de FibPolyglotte/.gitattributes : unique ligne `* text=auto eol=lf` (aucune règle explicite `*.fibc binary`). `git ls-files --eol` classe aujourd'hui `oracle.fibc` en `i/-text w/-text` uniquement grâce à la détection d'octets NUL.
Cause       Confiance implicite dans l'heuristique binaire de Git (`text=auto`) pour les fichiers `.fibc`.
Remède      Niveau 2 (configuration Git) — Ajouter `*.fibc binary` dans `FibPolyglotte/.gitattributes` pour garantir un traitement binaire explicite indépendant du contenu des 8 000 premiers octets.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-012
Sévérité    Mineure
Critère     DOC-04
Lieu        FibPolyglotte/README.md:90
Preuve      README.md:90 affirme : « complétés par BIB-01 à BIB-14 sur chaque bibliothèque (BIB-14 sans objet en Rust) ».
            Relevé exact par regex sur les suites unitaires :
            - Go (`go/fib_test.go`) : `14` (`BIB-01..BIB-14`)
            - Rust (`rust/tests/bib.rs`) : `13` (`BIB-01..BIB-13`)
            - TypeScript (`ts/src/fib.test.ts`) : `15` (`BIB-00..BIB-14`)
            - Python (`python/test_fib.py`) : `18` (`BIB-01..BIB-18`)
Cause       Ajout ultérieur de `BIB-00` en TS et `BIB-15..BIB-18` en Python sans mise à jour du compteur dans `README.md`.
Remède      Niveau 4 (documentation) + Niveau 3 (test de cohérence) — Corriger la mention de `README.md:90` (`60` tests `BIB-*` : 14 Go, 13 Rust, 15 TS, 18 Python) et éventuellement vérifier le décompte par un test léger sur les métadonnées.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-013
Sévérité    Mineure
Critère     ENG-ALL-04
Lieu        FibPolyglotte/go/exp.go:874,912,918
Preuve      Inspection de go/exp.go : `AppendExpWords` (ligne 874) et `AppendExpBig` (lignes 912, 918) appellent `panic(...)` si `precision` est hors `1..34` ou si `x < 0` (inatteignable via la CLI `cmd/fib/main.go`, qui valide avant appel).
Cause       Choix d'une signature sans `error` privilégiant l'ergonomie d'empilement de tranche au détriment de la convention d'erreurs Go du reste du paquet (`Fib`, `FibPair`, `WriteFIBCBig`).
Remède      Niveau 2 (signature API) — Faire retourner `([]byte, error)` / `(string, error)` par `AppendExpWords`/`FormatExpWords`/`AppendExpBig`/`FormatExpBig`, ou documenter explicitement la précondition de panique dans le doc-commentaire et la couvrir par un test dédié.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-014
Sévérité    Mineure
Critère     ENG-POLY-02
Lieu        FibPolyglotte/ts/src/fib.ts:71-89
Preuve      Inspection de `fibPair(n)` dans ts/src/fib.ts:71-89 : boucle doublement rapide purement en `BigInt` sans aiguillage vers `computeDoublingPairBinary` quand `n >= NTT_FROM` (`8_000_000`), contrairement à `fast()`, `matrix()` et `streamFibRange()` (ligne 110 pour `computeDoublingBinary`, ligne 126 pour `computeDoublingPairBinary`). Un appel bibliothèque direct `fibPair(2_000_000_000)` dépasse la limite V8 `BigInt` (`2^30` bits).
Cause       `computeDoublingPairBinary` a été branché sur `streamFibRange` mais pas sur la fonction exportée `fibPair` (dont la signature rend `[bigint, bigint]`).
Remède      Niveau 2 (API bibliothèque) — Documenter la borne `BigInt` de `fibPair(n)` (ex. `n < 1_547_000_000`) et/ou exposer une surcharge binaire `fibPairBinary(n)` (ou basculer vers `computeDoublingPairBinary` + conversion pour `NTT_FROM <= n` sous le plafond `BigInt`), avec test unitaire dédié.
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-015
Sévérité    Mineure
Critère     HYG-04
Lieu        FibPolyglotte/rust/src/exp.rs:100
Preuve      Ligne 100 : `// SAFETY : tous les octets de digits[1..p] sont compris entre b'0' et b'9'.` immédiatement au-dessus de `out.push_str(std::str::from_utf8(&digits[1..p]).expect("chiffres ASCII"));` (aucun bloc `unsafe`).
Cause       Commentaire résiduel laissé après remplacement probable de `from_utf8_unchecked` par `from_utf8(...).expect(...)`.
Remède      Niveau 4 (hygiène commentaire) — Remplacer `// SAFETY :` par un commentaire d'invariant ordinaire (`// Invariant : ...`) afin de réserver `// SAFETY :` aux seuls blocs `unsafe` (et activer `clippy::undocumented_unsafe_blocks`).
Statut      Ouvert
```

```text
ID          AUDIT-FIBPOLY-016
Sévérité    Mineure
Critère     ENG-POLY-03
Lieu        FibPolyglotte/contracts/cli.test.ts
Preuve      Revue de `contracts/cli.test.ts` : `CLI-E15` teste `--format none` sur un terme unique (`10`), mais aucun cas contractuel ne teste `--list --format none` (ex. `--list 0..10 --format none` ou `--list 1,2,3 --format none`). Par ailleurs, le rejet de `MAX_LIST + 1` sur liste arbitraire `n1,n2,...` excède la limite de ligne de commande Windows (`CreateProcess`, `32 767` caractères) lorsqu'il est lancé en sous-processus (`code=null` sur les 4 CLI dans nos sondes).
Cause       Couverture partielle de la matrice `--list × --format` dans `cli.test.ts` et contrainte OS de longueur d'argument sur liste arbitraire longue.
Remède      Niveau 3 (tests contrat + unitaires) — Ajouter deux cas `CLI-E22`/`CLI-E23` dans `contracts/cli.test.ts` pour `--list 0..10 --format none` et `--list 1,5,10 --format none` (`0` octet sur `stdout`, code `0`, `--time` valide), et vérifier dans les tests unitaires in-process de chacun des 4 langages le rejet de `MAX_LIST + 1` éléments arbitraires.
Statut      Ouvert
```
