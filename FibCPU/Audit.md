# Audit de production — `FibCPU/` (`FibCalc`)

Audit exhaustif du module autonome `FibCPU/` (`github.com/agbruneau/Fibonacci/FibCPU`) en **régime Production (`0 CU` strict)** selon [`AuditCriteria.md`](../AuditCriteria.md) (aligné sur la révision `68a56d4` incluant `PROTO-08`, `HYG-12` et `HYG-13`).

## 1. Provenance et environnement (`PROTO-06`)

| Champ | Valeur relevée |
|---|---|
| **Révision Git auditée** | `6d7b6433ff8ca4f14eb78e151b3bdf6f540657ae` (branche `swarm-audit-fibcpu-f58a6c57`) ; référentiel `AuditCriteria.md` aligné sur `68a56d4a896d87760f88642923c9c98475feaadc` (`0` fichier modifié dans `FibCPU/`, cf. `PROTO-08`) |
| **Date d'exécution** | `2026-12-17` (UTC) |
| **Hôte Windows** | `Microsoft Windows NT 10.0.26320.0`, PowerShell `5.1.26100.10270`, `git 2.56.1.windows.2` (`core.autocrlf=true`) |
| **Matériel** | `Intel(R) Core(TM) Ultra 9 275HX` (24 cœurs / 24 fils), `68 049 965 056` o RAM (~63,38 Gio), `NVIDIA GeForce RTX 5080 Laptop GPU` (pilote `32.0.15.9579`) + `Intel(R) Graphics` (`32.0.101.8826`) |
| **Chaîne Windows** | `go version go1.27.5 windows/amd64` (`CGO_ENABLED=1`), `gcc.exe (MinGW-W64 x86_64-ucrt-posix-seh, r3) 16.2.0` |
| **Hôte WSL2** | `Ubuntu 24.04.5 LTS`, noyau `6.18.58.1-microsoft-standard-WSL2 x86_64`, `go1.27.5 linux/amd64` (sélectionné par `scripts/check.sh --print-go` devant `/usr/bin/go` `1.22.2`), `gcc 13.3.0`, `/usr/include/x86_64-linux-gnu/gmp.h` (`libgmp-dev`) présent |
| **Outils épinglés (`scripts/tools.env`)** | `golangci-lint v2.15.0`, `govulncheck v1.7.0`, `benchstat v0.0.0-20260825160852-19be9d8e6c70`, `gosec v2.30.0` (exécutés via `go run`) |
| **Outils absents (`PROTO-02`)** | `docker`, `trivy`, `grype`, `gitleaks`, `trufflehog` absents (Windows et WSL2) — impact sur `HYG-12` (scan dédié) et `HYG-13` (build/run/scan [`Dockerfile`](Dockerfile)) |
| **Consommation Colab** | `0 CU` (`PROTO-05`, aucun code Colab dans `FibCPU/`) |
| **Preuves archivées hors arbre** | `%TEMP%\audit-fibcpu\` (`g1-check-ps1.log`, `g2-check-sh.log`, `proto07-fresh-clone-g1.log`, `build-variants.log`, `bench-wsl.log`, `benchstat.txt`, `cli-matrix2.log`, `g14-fuzz.log`, `proto04-mutations.log`, `tst05-win-shuffle3.log`, `tst05-race-22pkgs.log`) |

---

## 2. Verdict GO / NO-GO (§ 11.1)

**Verdict : `NO-GO`**

Décompte des constats ouverts : **0 Critique · 2 Haute · 9 Moyenne · 6 Mineure** (17 constats au total).

Grille de clôture § 11.1 appliquée au périmètre `FibCPU/` :

- [ ] **Critères `P0` tous validés et aucun constat Critique ou Haute ouvert** — **ÉCHEC** : **5** critères `P0` échouent (`PROTO-04`, `HYG-04`, `ARC-03`, `ENG-ALL-01`, `ENG-CPU-01`) et 2 constats de sévérité **Haute** sont ouverts ([`AUDIT-FIBCPU-001`](#audit-fibcpu-001) : `-n 010` interprété en octal → `F(8)=21` et `-n 0x10` → `F(16)=987` avec `rc=0` ; [`AUDIT-FIBCPU-002`](#audit-fibcpu-002) : 4 imports `unsafe` en production).
- [x] **Portes applicables (`G1`, `G2`) vertes sur clone neuf (`PROTO-07`), `-race` réellement actif et plancher `>= 90 %` atteint** — **VALIDÉ** : `G1` vert sur l'arbre et sur clone neuf (`core.autocrlf=true`, `race detector: ENABLED`, couv. `93,4 %`), `G2` vert en WSL2 (`-race` actif, `-tags gmp` exécuté et vert, couv. `93,3 %`).
- [ ] **Suite consolidée `G13` (`13/13` cibles)** — hors périmètre direct de cet audit mono-module (couvert par l'auditeur `tests/`).
- [x] **Contrôles binaires applicables (`FibCPU/`)** — **VALIDÉ** : `0` vulnérabilité atteignable (`govulncheck v1.7.0` Windows et WSL2), `GOARCH=386`/`arm`/`arm64`/`-tags purego`/`-tags gmp` verts, `default.pgo` embarqué (`go version -m`). *(Contrôles `zmm`, `ptxas`, inline CSS, Atlas hors périmètre `FibCPU/`.)*
- [ ] **Chaque garde AST ou script prouvé capable d'échouer (`PROTO-04`)** — **ÉCHEC** : [`TestAuditIdentifiersResolve`](internal/audit_ids_test.go) reste vert (`rc=0`) sur un identifiant inconnu placé en commentaire de fin de ligne (`AUDIT-FIBCPU-006`), et aucun garde automatisé ne couvre [`scripts/check.ps1`](scripts/check.ps1) ni les autres invariants de dépôt (`AUDIT-FIBCPU-009`).
- [x] **Chaque constat Moyenne ou Mineure consigné avec son plan d'encodage pyramide `1..4`** — **VALIDÉ** : les 17 constats figurent en [section 7](#7-constats-exhaustifs-audit-fibcpu-001-à-audit-fibcpu-017) avec cause racine et niveau de remède.

---

## 3. Portes et campagnes exécutées

| Porte / Campagne | Hôte | Commande exécutée | Statut | Résumé mesuré |
|---|---|---|---|---|
| **G1** | Win | `powershell.exe -NoProfile -File FibCPU\scripts\check.ps1` | **PASS** (`rc=0`, `154,3 s`) | `race detector: ENABLED` (`gcc.exe`), `23/23` paquets verts, `golangci-lint v2.15.0`: `0 issues`, couv. **`93,4 %`** (`>= 90 %`), `govulncheck v1.7.0`: `0` vuln. |
| **G1 (clone neuf `PROTO-07`)** | Win | `git clone . %TEMP%\audit-fibcpu\fresh-clone` + `check.ps1` (`core.autocrlf=true`) | **PASS** (`rc=0`, `191,1 s`) | `353` fichiers `FibCPU/`, `0` CR, `0` BOM, `race detector: ENABLED`, `23/23` paquets verts, couv. **`93,4 %`**, `0` issue lint, `0` vuln. |
| **G2** | WSL2 | `cd <wsl>/FibCPU && bash scripts/check.sh` | **PASS** (`rc=0`, `126,7 s`) | `-race -shuffle=on`: `23/23` verts, **`-tags gmp` exécuté et PASS** (`2,606 s`), `golangci-lint v2.15.0`: `0 issues`, couv. **`93,3 %`**, `govulncheck v1.7.0`: `0` vuln. |
| **G14 (7 fuzzers)** | Win | `go -C FibCPU test -run=^$ -fuzz=^<Cible>$ -fuzztime=15s <pkg>` (×7) | **PASS** (`rc=0`, `128 s`) | `7/7` cibles vertes, `19 893 902` exécutions totales (`FuzzMul` `621 832`, `FuzzSqr` `2 240 537`, `FuzzNTTMulSqr` `303`, `FuzzFastDoublingConsistency` `2 439 330`, `FuzzFFTBasedConsistency` `3 733 159`, `FuzzFibonacciIdentities` `4 755 846`, `FuzzProgressMonotonicity` `6 102 895`), `0` échec, arbre propre. |
| **Variantes build & pools** | Win + WSL2 | `GOOS=linux GOARCH=386\|arm\|arm64`, `windows/386` tests, `-tags purego` build/vet/test `-race`, `pool_leak_test` (sans `-race`), `go mod tidy -diff`, `go mod verify`, WSL `-tags gmp -algo all` | **PASS** (`rc=0`) | Toutes compilations/vets/tests verts ; `pool_leak_test` `3/3` PASS ; `go mod tidy -diff` vide ; `all modules verified` ; `-tags gmp -algo all` à `n=100 000` : `4/4` calculateurs convergents (`69 424` bits). |
| **`benchstat`** | WSL2 | Chauffe `1x` + `-count=8 -benchtime=3x` sur `100K/1M/10M` × 3 algos puis `benchstat docs/audits/bench-baseline.txt` | **DÉRIVE** (`> 5 %`) | `geomean sec/op`: **`+7,07 %`** (`1,829 ms → 1,959 ms`) ; `FastDoubling/10M-24` : **`+12,07 % sec/op`**, **`+44,18 % B/op`** (`6,180 MiB → 8,911 MiB`, `p=0.000`), **`+4,41 % allocs/op`** (`1 633 → 1 705`, `p=0.000`). *(Voir note de charge concurrente en `AUDIT-FIBCPU-010`.)* |
| **`TST-05`** | Win | `go -C FibCPU test -shuffle=on -count=3 ./...` + `-race -shuffle=on -count=3` (22 paquets rapides) | **PASS** (`rc=0`) | `23/23` paquets verts en `30,0 s` (sans `-race`) ; `22/22` paquets rapides verts en `35,2 s` avec `-race` ; `internal/bigfft` validé `-race -shuffle=on` sur 3 passes distinctes (G1, G2, clone neuf). |
| **Matrice CLI & déterminisme** | Win | Binaire PGO `fibcalc.exe` : 25 cas limites `ENG-ALL-01`, 27 exécutions déterminisme `ENG-ALL-02`, gardes `ENG-ALL-03`, 3 jalons `ENG-ALL-05`, complétions & profil forgé `ENG-CPU-06` | **MIXTE** | Déterminisme `27/27` (`1` SHA-256 unique) et PGO confirmés ; **échecs** sur `-n 010`/`0x10`/`008` (`AUDIT-FIBCPU-001`), OOM `n=1e15` (`AUDIT-FIBCPU-004`) et `confidence=-99.5` accepté (`AUDIT-FIBCPU-012`). |
| **`PROTO-04` mutations** | Win | 4 mutations témoins temporaires (`arch_test.go` ×2, `audit_ids_test.go` ×2), annulées par `git checkout --` | **3/4 DÉTECTÉES · 1 ÉVASION** | `arch_test.go` rejette import interdit (`rc=1`) et arête morte (`rc=1`) ; `audit_ids_test.go` rejette `// ZZZZ-99` pleine ligne (`rc=1`) mais **laisse passer** `package fibc // ZZZZ-99` (`rc=0`, `AUDIT-FIBCPU-006`). |
| **Sondes hors arbre (`ENG-ALL-04`, `HYG-04`)** | Win | Sonde `runtime.NumGoroutine` (`-race`, `N=1M all` + annulation `N=50M` 15 ms) et `golangci-lint` sans exclusion `SA1019` dans le clone temporaire (`%TEMP%\audit-fibcpu\fresh-clone\FibCPU`) | **PASS** (`rc=0`) | `NumGoroutine` : `baseline=2`, après `N=1M all` : `2` (`delta=0`), après annulation `N=50M` : `2` (`delta=0`) ; `golangci-lint` sans `SA1019` : `0 issues` (`rc=0`). |
| **Passe delta `68a56d4` (`PROTO-08`, `HYG-12`, `HYG-13`)** | Win + WSL2 | `git diff --stat 6d7b643 68a56d4`, balayage regex secrets sur `350` fichiers suivis + `git log -p 68a56d4 -- FibCPU/` (`27` commits), revue `ci.yml`/`Dockerfile`/`.dockerignore`, `git grep -E 'PRD\.md\|PLAN\.md' -- FibCPU/` | **PASS / PARTIEL** | `0` fichier `FibCPU/` modifié entre `6d7b643` et `68a56d4` ; `0` secret détecté (arbre + historique), `.env` ignoré, `0` `PRD.md`/`PLAN.md` ; `gitleaks`/`trufflehog`/`docker`/`trivy`/`grype` absents Win/WSL2. |

---

## 4. Constats pré-identifiés applicables (§ 2 d'`AuditCriteria.md`)

| ID | Applicabilité `FibCPU/` | Verdict vérifié sur `6d7b643` | Renvoi |
|---|---|---|---|
| **`PRE-01`** | Partiel (hors `FibCPU/`) | **Infirmé dans `FibCPU/`, confirmé à la racine** : `FibCPU/.gitattributes` épingle `* text=auto eol=lf`, donc les `353` fichiers de `FibCPU/` sortent en `0` CR / `0` BOM sur clone neuf sous `core.autocrlf=true`. En revanche, le `LICENSE` racine (hors `FibCPU/`) compte `201` octets CR. | `HYG-01` |
| **`PRE-06`** | Applicable | **Confirmé** : aucun `.github/` à la racine du monorepo ; [`FibCPU/.github/workflows/ci.yml`](.github/workflows/ci.yml) n'est jamais exécuté par GitHub Actions. | [`AUDIT-FIBCPU-008`](#audit-fibcpu-008) |
| **`PRE-07`** | Applicable | **Confirmé et étendu** : `FibCPU/` ne possède que `arch_test.go` et `audit_ids_test.go`, sans aucun des invariants d'hygiène (`PowerShell51Rules`, `EncodingAndLF`, `NoNeighborInternalImports`, `NoBase10Residuals`, `NoUnsafe`) présents dans `FibGPU/` et `FibCPUGPU/`. | [`AUDIT-FIBCPU-009`](#audit-fibcpu-009) |
| **`PRE-13`** | Applicable | **Confirmé** : [`scripts/check.ps1`](scripts/check.ps1) (lignes 241–293) imprime `race detector: SKIPPED` puis sort `0` avec `Overall: PASS` si CGO/`gcc` manque, sans afficher l'état de `-race` dans le résumé final. Même omission pour `gmp` dans [`scripts/check.sh`](scripts/check.sh) (lignes 190–197, 231–240). | [`AUDIT-FIBCPU-007`](#audit-fibcpu-007) |
| **`PRE-15`** | Applicable | **Confirmé (justifié pour `FibCPU/`)** : [`go.mod`](go.mod) déclare `go 1.26.1` contre `1.26` (`FibGPU`, `FibCPUGPU`, `tests`, `FibPolyglotte/go`) et `1.26.0` (`cockpit`). Écart motivé dans [`docs/ARCH.md`](docs/ARCH.md) ligne 50 (`GO-2026-4602` atteignable via `gopsutil`, corrigé en `1.26.1`). | [`AUDIT-FIBCPU-014`](#audit-fibcpu-014) |

---

## 5. Matrice exhaustive des critères applicables

*(Critères `ARC-04` [FIBS/FIBM/zstd], `ARC-06` [IPC JSONL workers natifs] et `DOC-06` [accessibilité Atlas/présentation] : non applicables à `FibCPU/`, qui n'émet ni ne consomme FIBS/FIBM/zstd, aucun sous-processus worker natif ni page web. `HYG-07` : non applicable — `0` fichier `.agents/` ou `SKILL.md` dans `FibCPU/`. `PRE-16` : non applicable — `git grep -E 'PRD\.md\|PLAN\.md' -- FibCPU/` = `0` occurrence.)*

| ID | P | Statut | Preuve reproductible |
|---|---|---|---|
| **`PROTO-01`** | P0 | **VALIDÉ** | Toutes validations exécutées sur artefacts réels (`check.ps1`, `check.sh`, binaire PGO `fibcalc.exe`, 7 fuzzers, `benchstat`, builds 386/purego/gmp, mutations `PROTO-04`). |
| **`PROTO-02`** | P0 | **VALIDÉ** | Aucun prérequis manquant pour les portes Go/CGO/GMP de `FibCPU/` (`gcc` Win/WSL2, `go1.27.5`, `libgmp-dev` présents). Sont marqués **`NON EXÉCUTÉ`** avec prérequis nommés : `HYG-12` (`gitleaks`/`trufflehog`) et `HYG-13` (`docker`, `trivy`/`grype`). |
| **`PROTO-03`** | P0 | **VALIDÉ** | 17 constats consignés sans filtre (Critique à Mineure) au gabarit § 11.3 en section 7. |
| **`PROTO-04`** | P0 | **ÉCHEC** | `arch_test.go` échoue sur 2/2 mutations (`rc=1`) ; `audit_ids_test.go` échoue sur commentaire pleine ligne (`rc=1`) mais **reste vert (`rc=0`)** sur commentaire de fin de ligne (`AUDIT-FIBCPU-006`) ; aucun garde ne couvre `scripts/check.ps1` (`AUDIT-FIBCPU-009`). |
| **`PROTO-05`** | P0 | **VALIDÉ** | `0 CU` consommée ; scan `colab\|--target\s+hybrid` sur les 139 fichiers `.go` de production = `0` occurrence. |
| **`PROTO-06`** | P0 | **VALIDÉ** | En-tête section 1 (SHA `6d7b643`, matériel, OS, versions exactes) et journaux archivés hors arbre (`%TEMP%\audit-fibcpu\`). |
| **`PROTO-07`** | P0 | **VALIDÉ** | Clone neuf `git clone` (`core.autocrlf=true`) : `353` fichiers `FibCPU/`, `0` CR, `0` BOM, `G1` complet `PASS` (`rc=0`, `-race` actif, `93,4 %`). |
| **`PROTO-08`** | P0 | **VALIDÉ** | `git diff --stat 6d7b643 68a56d4` (`68a56d4a896d87760f88642923c9c98475feaadc`) : seul `AuditCriteria.md` modifié (`+51/-8`), `0` fichier modifié ou supprimé dans `FibCPU/` ; `git grep -E 'PRD\.md\|PLAN\.md' -- FibCPU/` = `0` occurrence (`rc=1`). |
| **`HYG-01`** | P0 | **VALIDÉ** | `git ls-files --eol -- FibCPU` (`353` fichiers) : `0` `i/crlf`, `0` `i/mixed`, `0` `w/crlf`, `0` BOM, `0` CR, `0` UTF-8 invalide (workspace + clone neuf), protégé par [`.gitattributes`](.gitattributes). |
| **`HYG-02`** | P0 | **VALIDÉ** | Scan d'octets et AST PowerShell 5.1 sur [`scripts/check.ps1`](scripts/check.ps1) : `0` octet non-ASCII, `0` CR, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `0` `&&`/`\|\|`/`$IsWindows`/`Set-Content -Encoding UTF8`, `-coverprofile coverage.out`, `InvariantCulture`, `0` erreur AST, exécuté sous PS `5.1` (`rc=0`). *(Absence de garde automatisé consignée en `AUDIT-FIBCPU-009`.)* |
| **`HYG-03`** | P1 | **ÉCHEC** | `bash -n scripts/check.sh` OK, `set -euo pipefail`, `ensure_go_toolchain` (`>= 1.26`), `Makefile` utilise `BUILD_FLAGS` (pas `GOFLAGS`) et `trap ... EXIT` sur `mktemp`. **Échecs** : étapes sautées (`-race` dans `check.ps1`, `gmp` dans `check.sh`) absentes du résumé final (`PRE-13`), et `FuzzNTTMulSqr` omis de `Makefile` (`fuzz-smoke`) et `ci.yml` (`AUDIT-FIBCPU-007`). |
| **`HYG-04`** | P0 | **ÉCHEC** | `golangci-lint` (`nolintlint`) = `0 issues` ; `3` `//nolint` et `21` `#nosec` ciblés et motivés ; fermetures temporaires `profile.go`/`display.go` sur chemins d'erreur uniquement. Revue des 5 exclusions [`.golangci.yml`](.golangci.yml) : `G104` (doublon `errcheck`) et les `3` exceptions `gocyclo` (`fourierRecursiveUnified` 17, `Model.Update` 16, `AppConfig.Validate` 16) justifiées ; **échecs** : `G115` exclu globalement, `SA1019` exclu globalement (`0 issues` même sans l'exclusion), règle morte `SA6002`, `_ = parallel // silence unparam` dans [`microbench.go`](internal/calibration/microbench.go) ligne 248, et erreur ignorée `_ = WriteDisplayResult(...)` dans [`display.go`](internal/cli/display.go) ligne 142 (`AUDIT-FIBCPU-011`). |
| **`HYG-05`** | P1 | **VALIDÉ** | Scan des 282 fichiers `.go` pour les motifs base 10 (`mpz_get_str`, `--export-dec`, `mod10e18`, `top18_digits`, etc.) = `0` occurrence ; scan `.Text(10)`/`.String()` sur résultats `big.Int` en production = `0` occurrence (`cmd/generate-golden` émet uniquement FIBC v1 SHA-256 + hex LE). |
| **`HYG-06`** | P1 | **VALIDÉ** | `git status --short -- FibCPU` propre après G1, G2, G14 et `TST-05`. Seul `FibCPU/coverage.out` (ignoré par `/coverage.*` dans [`.gitignore`](.gitignore)) subsiste après `check.ps1`/`check.sh` (`AUDIT-FIBCPU-017`). |
| **`HYG-07`** | P2 | **NON APPLICABLE** | Aucun `.agents/` ni `SKILL.md` dans `FibCPU/`. |
| **`HYG-08`** | P0 | **VALIDÉ** | `govulncheck v1.7.0` = `0` vulnérabilité atteignable (Win G1 + WSL2 G2) ; outils épinglés dans [`scripts/tools.env`](scripts/tools.env) via `go run` ; `go mod tidy -diff` vide ; `go mod verify` OK. |
| **`HYG-09`** | P1 | **VALIDÉ** | [`LICENSE`](LICENSE) Apache 2.0 identique au `LICENSE` racine (après normalisation LF) ; [`NOTICE`](NOTICE), [`../NOTICE`](../NOTICE) et [`internal/bigfft/LICENSE`](internal/bigfft/LICENSE) (BSD-3-Clause) cohérents ; les 6 fichiers dérivés de `bigfft` + `arith_purego.go` portent leurs en-têtes ; [`Dockerfile`](Dockerfile) ligne 115 embarque `LICENSE` et `NOTICE` ; liaison `libgmp` via `ncw/gmp` dynamique par défaut (attention LGPL-3.0 si liaison statique redistribuée). |
| **`HYG-10`** | P2 | **VALIDÉ** | `go 1.26.1` dans [`go.mod`](go.mod) justifié par `GO-2026-4602` ([`docs/ARCH.md`](docs/ARCH.md) ligne 50) ; écart inter-modules consigné en `AUDIT-FIBCPU-014` (`PRE-15`). |
| **`HYG-11`** | P1 | **ÉCHEC** | Parité locale Win G1 (`PASS`, `93,4 %`, `-race`) ≡ WSL2 G2 (`PASS`, `93,3 %`, `-race` + `-tags gmp`) vérifiée sur `6d7b643`, mais aucune CI distante n'est active (`PRE-06`, `AUDIT-FIBCPU-008`). |
| **`HYG-12`** | P1 | **NON EXÉCUTÉ — prérequis : `gitleaks` / `trufflehog`** | `gitleaks` et `trufflehog` absents sous Windows et WSL2. Balayage regex compensatoire exécuté sur `350` fichiers texte suivis de `FibCPU/` et sur l'historique complet `git log -p 68a56d4 -- FibCPU/` (`27` commits, archivé dans `%TEMP%\audit-fibcpu\hyg12-gitlog.txt`) : **`0` occurrence** de clé privée, jeton ou mot de passe ; `.env` absent de l'index et ignoré dans [`.gitignore`](.gitignore) (l. 47) et [`.dockerignore`](.dockerignore) (l. 37) (seul [`.env.example`](.env.example) est suivi) ; [`FibCPU/.github/workflows/ci.yml`](.github/workflows/ci.yml) restreint `permissions: contents: read` (l. 42-43) sans aucun `secrets.*` ni jeton codé en dur. |
| **`HYG-13`** | P2 | **NON EXÉCUTÉ — prérequis : `docker`, `trivy` / `grype`** | `docker`, `trivy` et `grype` absents sous Windows et WSL2 (`docker build`, `docker run --rm <image> --help` et scan d'image non exécutables). Revue statique de [`Dockerfile`](Dockerfile) et [`.dockerignore`](.dockerignore) conforme : bases épinglées par condensé SHA-256 (`golang:1.26-bookworm@sha256:9fdc884aacc3bec89b20ffc69f4bb369c78210e3e4f600387b5128b12c199f81` l. 59 et `gcr.io/distroless/base-debian12@sha256:fabbf1c0c357a3d42550111351daed089b20a2c954df13ee2fcff60602515e84` l. 110), multi-étapes sans outils de compilation dans l'image finale `distroless`, `USER nonroot:nonroot` (l. 117), licences `LICENSE`/`NOTICE` embarquées sous `/usr/share/doc/fibcalc/` (l. 115), `.git`/`.env`/`docs/` exclus par `.dockerignore`. |
| **`ARC-01`** | P0 | **VALIDÉ** | `go -C FibCPU list -deps ./...` (`421` dépendances) : `0` import vers `FibGPU`, `FibCPUGPU`, `FibPolyglotte`, `cockpit` ou `tests` ; aucune écriture hors `FibCPU/`. |
| **`ARC-02`** | P0 | **VALIDÉ** | `go -C FibCPU list ./...` = `23` paquets, `48` arêtes d'import internes exactes ; [`TestArchitectureLayering`](internal/arch_test.go) bijectif vert et prouvé par mutations 1A/1B ; `internal/bigfft` et `internal/fibc` feuilles pures. |
| **`ARC-03`** | P0 | **ÉCHEC** | En-tête 24 o LE, `n==0 ⇔ bitlen==0 ⇔ L==0`, limbe de tête non nul, bits excédentaires rejetés, streaming `O(1)` (`maxPreallocLimbs = 65 536`) conformes et couverts par `fibc_test.go` (`94,4 %`). **Échec** : [`internal/fibc/format.go`](internal/fibc/format.go) accepte `bitlen = math.MaxUint64` sans rejeter `bitlen > 2^61`, et la garde `limbs > (math.MaxUint64-HeaderSize)/8` est inatteignable (`AUDIT-FIBCPU-003`). |
| **`ARC-05`** | P0 | **VALIDÉ** | Revue de [`internal/bigfft/scientific.go`](internal/bigfft/scientific.go) et [`internal/fibonacci/scientific.go`](internal/fibonacci/scientific.go) + exécution `scientific_test.go` sous `-race` : `P ∈ [1, 34]`, défaut `7`, `"0"` pour `F(0)`, exposant `>= 2` chiffres, `0 float64`, half-to-even, report `9.99… → 1.00…e+(e+1)`, intervalles 384 bits extensibles + tie-break binaire exact. |
| **`ARC-07`** | P1 | **VALIDÉ** | [`internal/apperrors/errors.go`](internal/apperrors/errors.go) et [`handler.go`](internal/apperrors/handler.go) + vérifications CLI réelles : `0` succès, `1` générique, `2` timeout (`-timeout 1ns` → `rc=2`), `3` mismatch, `4` config/RAM (`-memory-limit 1M` → `rc=4`), `130` annulation/SIGINT ; `apperrors` couvert à `100,0 %`. |
| **`ARC-08`** | P2 | **ÉCHEC** | Dérive confirmée : `FibCPU/` ne possède aucun des gardes d'hygiène présents dans `FibGPU/` et `FibCPUGPU/` (`AUDIT-FIBCPU-009`). |
| **`ENG-ALL-01`** | P0 | **ÉCHEC** | Matrice CLI exécutée sur `fibcalc.exe` : `-n -5`, `+5`, `' 5 '`, `1e9`, `""`, `2^64`, `2^64-1`, `2e15`, positionnel `100`, `-list 10..5`, `-range 10..5`, `-list 0x10`, `-list -5`, `-list +5`, `1,,2`, `-list`+`-range` rejetés (`rc=4`). **Échec** : `-n 010` calcule `F(8)=21` (`rc=0`), `-n 0x10` calcule `F(16)=987` (`rc=0`), `-n 008` erreur octale (`rc=4`), divergence avec `FIBCALC_N=010` (`F(10)=55`) et `-list 010` (`0..10`) ; `-list ' 5 , 6 '` et `5,5,10` acceptés (`AUDIT-FIBCPU-001`, `AUDIT-FIBCPU-016`). |
| **`ENG-ALL-02`** | P0 | **VALIDÉ** | `27/27` exécutions (`fast`/`matrix`/`fft` × `GOMAXPROCS ∈ {1, 4, 24}` × 3 passes à `n = 1 000 000`, `-format bin`) → 1 seul SHA-256 : `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` ; `n = 100M` → `db66424f296e` (identique au `README.md`). |
| **`ENG-ALL-03`** | P1 | **ÉCHEC** | Avec `-memory-limit 1M` (`n=10M`), rejet propre avant allocation (`rc=4`, message chiffré `Total: 159.0 MB exceeds limit 1M`). **Échec sans `--memory-limit`** : `fibcalc -n 1000000000000000 -algo fast -q` (`236,8 TiB < 256 TiB`) échappe à `IsAddressable` et crashe le runtime Go en OOM (`rc=2`, `cannot allocate 230510013972480-byte block`) ; aucun garde d'espace disque avant `-o` (`AUDIT-FIBCPU-004`). |
| **`ENG-ALL-04`** | P1 | **VALIDÉ** | Revue des erreurs (`%w`, `errors.Is`/`errors.As`, `0` panic utilisateur) et des 17 `go` de production (tous rejoints par `wg.Wait`/`errgroup.Wait`, contexte TUI annulé sur sortie) **+ sonde exécutée sous `-race`** dans le clone temporaire (`TestAuditGoroutineLeakProbe`) : `runtime.NumGoroutine()` `baseline=2` → `2` après `N=1M all` (`delta=0`) → `2` après annulation `N=50M` (`timeout 15 ms`, `delta=0`), `rc=0`. *(Absence de test `NumGoroutine` versionné dans la suite et absence de `defer wg.Wait()` dans `runParallelChunks` consignées en `AUDIT-FIBCPU-015`.)* |
| **`ENG-ALL-05`** | P1 | **ÉCHEC** | Re-mesure CLI PGO Windows `1M`/`10M`/`100M` (`3 ms`/`20 ms`/`114 ms` calc vs `2,60 ms`/`13,31 ms`/`69 ms` publiés) et 9 points `benchstat` WSL2 (`+7,07 %` geomean `sec/op`, **`+44,18 % B/op`** sur `FastDoubling/10M`, `p=0.000`). Par ailleurs le tableau `2026-12-15` de [`README.md`](README.md) (lignes 178–192) omet le SHA Git. *(Temps mur influencés par la charge concurrente de l'hôte ; jalons `1B..100B` non réexécutés pour préserver la mémoire hôte — voir `AUDIT-FIBCPU-010`.)* |
| **`ENG-CPU-01`** | P0 | **ÉCHEC** | Variantes `GOOS=linux GOARCH=386\|arm\|arm64`, `windows/386` (build + tests `fibc`/`bigfft`), `-tags purego` (build/vet/test `-race`) et `-tags gmp` (WSL2 G2 + `-algo all`) toutes vertes. **Échec `0 unsafe`** : 4 fichiers prod (`fft_cache.go`, `fft.go`, `arith_decl.go`, `clock_windows.go`) et 2 tests importent `unsafe` (`AUDIT-FIBCPU-002`). |
| **`ENG-CPU-02`** | P0 | **VALIDÉ** | `internal/bigfft` (`95,2 %`) et `internal/fibonacci` (`89,4 %`) verts sous `-race` (Win + WSL2) et `386` ; `TestSqrAndMulNTTParityAllRadices`, `TestNTTEdgeCasesAndSaturatedCarries`, `TestNTTThresholdRouting`, `TestFastDoublingFullNTTCycle` (Direct ≡ Compact, frontière abaissée à `2 048` mots), `FuzzMul`/`FuzzSqr`/`FuzzNTTMulSqr` verts (`0` échec). |
| **`ENG-CPU-03`** | P0 | **VALIDÉ** | `TestCalculateSmall_OracleEquivalence` (`0..93`), `TestBoundaryEvenOddIndices_AllCalculators` (`0,1,2,93,94,95,…`), `TestCalculatorsAgainstGoldenFile` (`26` vecteurs), `TestFFTThresholdVariations`, `fibonacci_property_test.go` (`4` propriétés `gopter`), 3 fuzzers de cohérence/identités et `-tags gmp -algo all` (`4/4` convergents) verts. |
| **`ENG-CPU-04`** | P1 | **VALIDÉ** | `pool.go` efface systématiquement (`clear(s)`) les tranches `[]nat`/`[]fermat` sur pleine capacité avant remise en pool ; `pool_release_test.go`, `gc_control_test.go` (`97,8 %`), `arena_test.go` verts sous `-race` ; `fft_poly_pool_leak_test.go` (`//go:build !race`) exécuté explicitement sans `-race` (`3/3` PASS). |
| **`ENG-CPU-05`** | P1 | **ÉCHEC** | Politique `recover` conforme à `ADR-0002` (`fft_recover_policy_test.go`, `fermat_panic_test.go`, `recursion_concurrency_test.go` verts ; post-conditions `Mul`/`Sqr` re-propagées ; aucun résultat partiel valide renvoyé). **Échec annulation** : ni `fourierRecursiveUnified` (`ADR-0006`) ni `SqrNTTTo`/`MulNTTFinalTo` n'acceptent de contexte/jeton d'annulation, et `ntt_integration_test.go:86-91` n'entre pas dans la passe NTT (`AUDIT-FIBCPU-005`). |
| **`ENG-CPU-06`** | P2 | **ÉCHEC** | `TestFlagRegistryInSyncWithConfig`, `escape_test.go`, `internal/cli` (`76,8 %`), `internal/tui` (`97,5 %`, annulation de génération vérifiée), `internal/calibration` (`93,8 %`), `test/e2e` verts ; `default.pgo` (`402 411` o) embarqué (`go version -m`). **Échec mineur** : un profil JSON forgé à `confidence: -99.5` passe `IsValid()` et `profileThresholdsInRange()` (`AUDIT-FIBCPU-012`). |
| **`ENG-CPU-07`** | P1 | **ÉCHEC** | Couverture `93,4 %` Win / `93,3 %` WSL2 (`>= 90 %`) et `TestAuditIdentifiersResolve` vert. **Échecs** : dérive `benchstat` contre `bench-baseline.txt` (`+44,18 % B/op` sur `FastDoubling/10M`, `+7,07 %` geomean `sec/op`, `AUDIT-FIBCPU-010`) et évasion par commentaire inline dans `TestAuditIdentifiersResolve` (`AUDIT-FIBCPU-006`). |
| **`TST-05`** | P1 | **VALIDÉ** | `go -C FibCPU test -shuffle=on -count=3 ./...` vert (`23/23` paquets, `30,0 s`), `-race -shuffle=on -count=3` vert sur `22/22` paquets rapides (`35,2 s`), `internal/bigfft` vert sur 3 passes `-race -shuffle=on` (G1, G2, clone neuf) ; `0` dépendance à `git status` ou à un module voisin. |
| **`DOC-04`** | P1 | **ÉCHEC** | Plusieurs compteurs et affirmations publiés dans `README.md`, `ADR-0017` et `scripts/check.{ps1,sh}` divergent de `HEAD` (tableau section 6 ; `AUDIT-FIBCPU-013`). |
| **`DOC-05`** | P2 | **ÉCHEC** | `50` fichiers `.md`, `626` liens relatifs contrôlés : `0` fichier manquant, `625/626` liens/ancres valides, `1` ancre morte historique dans [`CHANGELOG.md`](CHANGELOG.md) ligne 1496 (`docs/BUILD.md#dashboard-statique-github-pages`, annotée morte dans le texte ; `AUDIT-FIBCPU-013`) ; `0` référence `PRD.md`/`PLAN.md` dans `FibCPU/` (`PRE-16` non applicable). Langue conforme à `CONTRIBUTING.md`. |

---

## 6. Compteurs publiés vs mesurés à `HEAD` (`DOC-04`)

| Métrique | Valeur publiée (`README.md` / `ADR-0017`) | Valeur mesurée à `6d7b643` | Écart |
|---|---:|---:|---|
| Paquets Go (`go list ./...`) | `23` (`21` prod) | `23` (`20 internal` + `2 cmd` + `1 test/e2e`) | Conforme |
| Arêtes d'import internes (`arch_test.go`) | `48` | `48` | Conforme |
| Fichiers `.go` prod / LOC prod | `139` / `27 127` | `139` / `27 127` | Conforme |
| Fichiers `*_test.go` / LOC test | `143` / `38 176` | `143` / `38 176` | Conforme |
| Fonctions `Test*` | `960` | **`959`** | **−1** |
| Fonctions `Benchmark*` | `54` | **`55`** | **+1** |
| Cibles `Fuzz*` | `7` | `7` *(mais 6 dans `Makefile`/`ci.yml`)* | Conforme code / **−1** scripts |
| Propriétés `gopter` | `4` | `4` | Conforme |
| Vecteurs golden (`fibonacci_golden.json`) | `26` | `26` | Conforme |
| ADR (`0001`–`0017`) | `17` | `17` | Conforme |
| Linters `.golangci.yml` + formateur | `21` + `gofmt` | `21` + `gofmt` | Conforme |
| Taille `cmd/fibcalc/default.pgo` | `402 411` o | `402 411` o | Conforme |
| Directives `//nolint` / `#nosec` | `0` (`README.md:25`, `ADR-0017:25,48`) | **`3` `//nolint` + `21` `#nosec`** | **Divergent** |
| Imports `unsafe` | `0` (`README.md:14,25`, `ADR-0017:48,56`) | **`4` fichiers prod + `2` tests** | **Divergent** |
| Radices `5-smooth` (`ADR-0017:21`) | `{1, 3, 5, 15}` | **`{1, 3, 5}`** (`ntt_primes.go:223`) | **`15` absent** |
| Plafond `256 TiB` (`README.md:296`) | `~1,8·10¹³` | **`~1,08·10¹⁵`** (`1e15` passe et OOM) | **~60× obsolète** |

---

## 7. Constats exhaustifs (`AUDIT-FIBCPU-001` à `AUDIT-FIBCPU-017`)

### Constats Haute (2)

#### AUDIT-FIBCPU-001

```text
ID          AUDIT-FIBCPU-001
Sévérité    Haute
Critère     ENG-ALL-01
Lieu        FibCPU/internal/config/config.go:359 (et FibCPU/internal/config/list.go:77,91,95,109)
Preuve      Exécution sur fibcalc.exe compilé :
            - fibcalc.exe -n 010 -algo fast -format sci -q -> rc=0, stdout='2.100000e+01' (F(8) au lieu de F(10)=55 ou rejet)
            - fibcalc.exe -n 0x10 -algo fast -format sci -q -> rc=0, stdout='9.870000e+02' (F(16))
            - fibcalc.exe -n 008 -algo fast -q -> rc=4, 'invalid value "008" for flag -n: parse error'
            - FIBCALC_N=010 fibcalc.exe -algo fast -format sci -q -> rc=0, stdout='5.500000e+01' (F(10))
            - fibcalc.exe -list ' 5 , 6 ' -format sci -q -> rc=0 ('5.000000e+00; 8.000000e+00')
            - fibcalc.exe -list 5,5,10 -format sci -q -> rc=0 (doublons acceptés)
Cause       flag.FlagSet.Uint64Var appelle strconv.ParseUint(s, 0, 64) en base auto-détectée (0 = octal, 0x = hex, 0b = binaire, _ autorisé), alors que env.go:61 et list.go utilisent base 10. Un indice décimal préfixé de zéro (010) est silencieusement calculé comme F(8) avec code 0.
Remède      Niveau 2 (Types / API) + Niveau 3 (Tests) — Remplacer fs.Uint64Var par un flag.Value strict n'acceptant que des chiffres décimaux [0-9]+ sans zéro de tête (sauf "0"), harmoniser ParseListSpec/FIBCALC_N (espaces, zéros de tête, politique de doublons) et verrouiller la matrice ENG-ALL-01 dans config_test.go et test/e2e.
Statut      Ouvert
```

#### AUDIT-FIBCPU-002

```text
ID          AUDIT-FIBCPU-002
Sévérité    Haute
Critère     ENG-CPU-01
Lieu        FibCPU/internal/bigfft/fft_cache.go:15,254-255; FibCPU/internal/bigfft/fft.go:29,32; FibCPU/internal/bigfft/arith_decl.go:45; FibCPU/internal/clock/clock_windows.go:6,19,26 (tests: internal/fibonacci/memory/arena_test.go:8; internal/fibonacci/state_pool_arena_test.go:10)
Preuve      Select-String -Pattern '\bunsafe\b' sur FibCPU/**/*.go :
            - fft.go:32 : const _W = int(unsafe.Sizeof(big.Word(0)) * 8)
            - fft_cache.go:255 : raw := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(data))), len(data)*wordBytes)
            - arith_decl.go:45 : _ "unsafe" // Required for go:linkname
            - clock_windows.go:19,26 : uintptr(unsafe.Pointer(&f)) / uintptr(unsafe.Pointer(&t))
Cause       Absence de garde AST interdisant l'import "unsafe" ; l'invariant 0 unsafe n'a été maintenu que sur les nouveaux fichiers NTT (ntt_*.go) et fibc/, laissant subsister 4 usages historiques en production (dont 2 évitables sans surcoût : bits.UintSize dans fft.go et tampon pile + binary.LittleEndian dans fft_cache.go).
Remède      Niveau 1 (Architecture) + Niveau 2 (Garde AST) — Supprimer unsafe dans fft.go (bits.UintSize) et fft_cache.go (encodage tamponné sur pile 0 alloc) ; décider par ADR du sort de arith_decl.go (go:linkname vs purego) et clock_windows.go (QPC Win32 vs time.Now) ; ajouter un test AST TestNoUnsafeImports dans internal/invariants_test.go.
Statut      Ouvert
```

### Constats Moyenne (9)

#### AUDIT-FIBCPU-003

```text
ID          AUDIT-FIBCPU-003
Sévérité    Moyenne
Critère     ARC-03
Lieu        FibCPU/internal/fibc/format.go:52-58,62-86 (et FibCPU/internal/fibc/fibc_test.go:108-110,152-156)
Preuve      Lecture et exécution de fibc_test.go:108,153 : ExpectedByteLen(math.MaxUint64) et ValidateHeader(bitlen=math.MaxUint64) réussissent sans erreur. La garde `if limbs > (math.MaxUint64-HeaderSize)/8` (2^61 - 4) est inatteignable car LimbsCount(bitlen) <= 2^58 pour tout uint64.
Cause       Confusion entre la borne de débordement sur `limbs` (2^61 - 4) et la borne contractuelle `bitlen <= 2^61` exigée par ARC-03. (Pas d'OOM à la lecture grâce à maxPreallocLimbs=65536, ni de débordement uint64, mais non-conformité au contrat de rejet `bitlen > 2^61`.)
Remède      Niveau 2 (Validation contrat) + Niveau 3 (Test + fuzz) — Définir `const MaxBitlen uint64 = 1 << 61`, rejeter `bitlen > MaxBitlen` dans ExpectedByteLen/ValidateHeader/EncodeHeader, et inverser les assertions de fibc_test.go:108,153 pour exiger ErrInvalidFormat.
Statut      Ouvert
```

#### AUDIT-FIBCPU-004

```text
ID          AUDIT-FIBCPU-004
Sévérité    Moyenne
Critère     ENG-ALL-03
Lieu        FibCPU/internal/config/validator.go:70-85; FibCPU/internal/fibonacci/memory/budget.go:26,133-166; FibCPU/README.md:296
Preuve      fibcalc.exe -n 1000000000000000 -algo fast -q -> rc=2, stderr='runtime: out of memory: cannot allocate 230510013972480-byte block (3997696 in use)' (crash fatal Go au lieu de code 4 avant allocation).
            fibcalc.exe -n 2000000000000000 -algo fast -q -> rc=4 (rejeté à 473.6 TB > 256.0 TB).
Cause       Sans --memory-limit, ValidateMemoryBudget ne vérifie que le plafond d'adressage virtuel (256 TiB), jamais la RAM disponible de l'hôte (alors que gopsutil/v4/mem est déjà importé). La pente marginale abaissée à 3x par ADR-0017 ramène EstimateMemoryUsage(1e15) à 236,8 TiB (< 256 TiB), ouvrant une zone de crash OOM entre ~1,8e11 (RAM hôte) et ~1,08e15. Aucun contrôle d'espace disque n'existe avant -o.
Remède      Niveau 2 (Validation budget) + Niveau 3 (Test) — Sonder la RAM disponible (mem.VirtualMemory) par défaut dans ValidateMemoryBudget lorsqu'aucun --memory-limit n'est fourni, ajouter un garde d'espace disque avant écriture -o pour les trames FIBC volumineuses, et corriger README.md:296.
Statut      Ouvert
```

#### AUDIT-FIBCPU-005

```text
ID          AUDIT-FIBCPU-005
Sévérité    Moyenne
Critère     ENG-CPU-05
Lieu        FibCPU/internal/bigfft/fft_recursion.go:382; FibCPU/internal/bigfft/ntt_3p64.go:136,193; FibCPU/internal/fibonacci/fft.go:455,525; FibCPU/internal/fibonacci/ntt_integration_test.go:86-91
Preuve      Scan `"context"` dans FibCPU/internal/bigfft/*.go : seul fft_cache.go importe context (logs). Ni fourierRecursiveUnified, ni SqrNTTTo, ni MulNTTFinalTo ne reçoivent de context.Context ni de jeton d'annulation ; executeTakahashiFinalStepNTT (fft.go:525) n'accepte même pas ctx. ntt_integration_test.go:86-91 passe un ctx déjà annulé avant CalculateCore, qui sort dès le premier test de boucle sans jamais atteindre NTT.
Cause       ADR-0006 avait classé le jeton d'annulation par appel (FFTContext) en WONT-FIX pour Fermat ; le moteur NTT ajouté par ADR-0017 a repris ce modèle sans propagation de contexte sur des produits pouvant dépasser 40–60 s à F(100B).
Remède      Niveau 1 (Architecture) + Niveau 3 (Test comportemental) — Passer un jeton `*atomic.Bool` (ou `ctx` consulté aux frontières entre P1/P2/P3 et entre blocs `nttParallelRun`, coût nul sur les papillons) dans SqrNTTTo/MulNTTFinalTo et fourierRecursiveUnified, et tester une annulation déclenchée pendant la passe NTT.
Statut      Ouvert
```

#### AUDIT-FIBCPU-006

```text
ID          AUDIT-FIBCPU-006
Sévérité    Moyenne
Critère     ENG-CPU-07, PROTO-04
Lieu        FibCPU/internal/audit_ids_test.go:88-92
Preuve      Mutation témoin PROTO-04 dans internal/fibc/doc.go :
            - Pleine ligne `// ZZZZ-99 witness mutation` -> `go -C FibCPU test -count=1 ./internal -run ^TestAuditIdentifiersResolve$` : FAIL (`rc=1`, `ZZZZ-`).
            - Fin de ligne `package fibc // ZZZZ-99 trailing witness` -> même commande : PASS (`rc=0`, évasion confirmée).
Cause       Le test filtre ligne par ligne avec `if !strings.HasPrefix(trimmed, "//") { continue }` au lieu d'extraire les commentaires via `go/parser.ParseFile(..., parser.ParseComments)`, ignorant les commentaires de fin de ligne et les blocs `/* ... */`.
Remède      Niveau 2 (Garde AST) + Niveau 3 (Test négatif) — Remplacer le scan textuel par `go/parser.ParseComments` sur `f.Comments`, et ajouter un test unitaire négatif prouvant le rejet d'un identifiant inconnu en commentaire inline et bloc.
Statut      Ouvert
```

#### AUDIT-FIBCPU-007

```text
ID          AUDIT-FIBCPU-007
Sévérité    Moyenne
Critère     HYG-03, PRE-13
Lieu        FibCPU/scripts/check.ps1:241-293; FibCPU/scripts/check.sh:190-197,231-240; FibCPU/Makefile:231-240; FibCPU/.github/workflows/ci.yml:275-288
Preuve      Inspection et exécution de G1/G2 :
            - check.ps1 n'affiche pas `race detector: ENABLED/SKIPPED` dans le bloc `summary` (lignes 286-290) et renvoie `Overall: PASS` (`exit 0`) si `-race` est sauté (PRE-13).
            - check.sh n'affiche pas le statut `gmp: PASS/SKIP` dans le bloc `summary` (lignes 232-236).
            - Makefile (lignes 233-240) et ci.yml (lignes 277-288) n'exécutent que 6 cibles fuzz et omettent `FuzzNTTMulSqr` ajouté par ADR-0017.
Cause       Ajout de la 7e cible fuzz sans liste partagée (ou découverte dynamique `go test -list=^Fuzz`), et résumés de porte codés en dur sans statut des étapes conditionnelles.
Remède      Niveau 2 (Scripts de porte / CI) — Afficher explicitement `race:` et `gmp:` dans le bloc `summary`, rendre l'absence de `-race` bloquante par défaut dans `check.ps1` (opt-out explicite `-AllowNoRace`), et ajouter `FuzzNTTMulSqr` (ou découverte dynamique) à `Makefile` et `ci.yml`.
Statut      Ouvert
```

#### AUDIT-FIBCPU-008

```text
ID          AUDIT-FIBCPU-008
Sévérité    Moyenne
Critère     HYG-11, PRE-06
Lieu        FibCPU/.github/workflows/ci.yml:1-305 (racine du monorepo sans .github/)
Preuve      Absence de répertoire `.github/` à la racine du dépôt ; confirmé également par FibCPU/README.md:27-29 (« ce workflow ne s'exécute pas : GitHub ne lit que le .github/ de la racine »).
Cause       Intégration du dépôt d'origine `agbruneau/FiboGo` dans `FibCPU/` sans création d'un workflow GitHub Actions racine.
Remède      Niveau 2 (CI racine) — Ajouter un workflow `.github/workflows/ci.yml` à la racine du monorepo exécutant au minimum G1/G2 (`working-directory: FibCPU`), `-tags gmp`, `GOARCH=386`, `-tags purego` et les autres portes locales.
Statut      Ouvert
```

#### AUDIT-FIBCPU-009

```text
ID          AUDIT-FIBCPU-009
Sévérité    Moyenne
Critère     HYG-02, ARC-08, PRE-07
Lieu        FibCPU/internal/ (absence de invariants_test.go couvrant scripts/check.ps1 et les règles transverses)
Preuve      Inventaire de FibCPU/internal/*_test.go : seuls `arch_test.go` et `audit_ids_test.go` existent, contrairement à `FibGPU/internal/invariants_test.go` (10 sous-tests) et `FibCPUGPU/internal/invariants_test.go` (12 sous-tests). `FibCPU/scripts/check.ps1` n'est couvert par aucun test automatisé.
Cause       Historique autonome de `FibCPU/` (antérieur aux modules `FibGPU/` et `FibCPUGPU/`) jamais harmonisé avec la suite d'invariants de dépôt.
Remède      Niveau 2 (Tests d'invariants) — Ajouter `FibCPU/internal/invariants_test.go` vérifiant `EncodingAndLF`, `PowerShell51Rules` (sur `scripts/check.ps1`), `NoNeighborInternalImports`, `NoBase10Residuals`, `NoUnsafeImports` et `NoUnjustifiedNolint`, avec tests négatifs de rejet (`PROTO-04`).
Statut      Ouvert
```

#### AUDIT-FIBCPU-010

```text
ID          AUDIT-FIBCPU-010
Sévérité    Moyenne
Critère     ENG-CPU-07, ENG-ALL-05
Lieu        FibCPU/docs/audits/bench-baseline.txt (commit 5b93e9a, 2026-12-08, go1.27.4)
Preuve      benchstat WSL2 sur même CPU (Intel Core Ultra 9 275HX, -24, chauffe 1x + -count=8 -benchtime=3x) :
            - FastDoubling/10M-24 : B/op 6.180Mi -> 8.911Mi (+44.18%, p=0.000), allocs/op 1.633k -> 1.705k (+4.41%, p=0.000), sec/op 10.84m -> 12.15m (+12.07%, p=0.000)
            - geomean (9 benchmarks) : sec/op +7.07% (> 5%), B/op +12.70%, allocs/op +0.31%.
            - CLI PGO Windows : 1M=3ms (vs 2,60ms), 10M=20ms (vs 13,31ms), 100M=114ms (vs 69ms).
            - Note d'incertitude : les écarts `sec/op` peuvent être amplifiés par la charge concurrente de l'hôte durant l'audit, mais `+44,18 % B/op` et `+4,41 % allocs/op` sur `FastDoubling/10M` sont déterministes. En outre, le tableau 2026-12-15 de README.md:178-192 ne cite pas de SHA Git.
Cause       `bench-baseline.txt` n'a pas été réévaluée après les changements ADR-0017 (parallélisation `takahashiCombine`, montée de `go1.27.4` à `go1.27.5`), et la régression d'allocations sur `FastDoubling/10M` est passée inaperçue en l'absence de gate `benchstat` exécuté.
Remède      Niveau 3 (Benchmark / profiling) — Profiler `BenchmarkFibonacci/FastDoubling/10M` (`-memprofile`) pour expliquer et corriger le `+2,73 MiB/op`, puis re-mesurer sur hôte au repos et rafraîchir `docs/audits/bench-baseline.txt` + ajouter le SHA dans `README.md`.
Statut      Ouvert
```

#### AUDIT-FIBCPU-011

```text
ID          AUDIT-FIBCPU-011
Sévérité    Moyenne
Critère     HYG-04
Lieu        FibCPU/.golangci.yml:116-122,164-186,199-211; FibCPU/internal/calibration/microbench.go:248; FibCPU/internal/cli/display.go:142
Preuve      Revue complète des exclusions `.golangci.yml` :
            - `G104` (l. 117) : doublon d'`errcheck`, justifié.
            - `3` exceptions `gocyclo` (l. 168-186) : ciblées par fichier/symbole et justifiées (`fourierRecursiveUnified` 17, `Model.Update` 16, `AppConfig.Validate` 16).
            - `G115` (l. 118-122) : exclu globalement pour tout le module alors que 18 lignes portent déjà des `#nosec G115` individuels (masque tout nouveau cast non vérifié).
            - `SA1019` (l. 164-166) : exclusion globale sans périmètre ciblé ; désactivée en sonde dans le clone temporaire -> `golangci-lint run ./...` renvoie `0 issues` (`rc=0`, exclusion inutile).
            - `SA6002` (l. 199-211) : exclue sur `pool.go`/`pool_warming.go`, mais les 14 appels `.Put(...)` passent tous des pointeurs (exclusion morte).
            - `microbench.go:248` : `_ = parallel // documented above; silence unparam without dropping the knob` (suppression manuelle de `unparam` sur paramètre mort).
            - `display.go:142` : `DisplayResult` exécute `_ = WriteDisplayResult(...)` en ignorant l'erreur d'écriture (seul `presenter.go` utilise `WriteDisplayResult`).
Cause       Accumulation de contournements et d'exclusions de lint non nettoyés après les refactors (pointeurs `sync.Pool` d'ADR-0016, retrait des API dépréciées et migration vers `WriteDisplayResult`).
Remède      Niveau 2 (Lint `.golangci.yml`) + Niveau 1 (API) — Retirer `G115` de `gosec.excludes` (garder uniquement les `#nosec G115` locaux justifiés), supprimer les règles mortes `SA1019` et `SA6002`, supprimer le paramètre mort `parallel` (ou l'utiliser), et retirer/déprécier `DisplayResult` au profit de `WriteDisplayResult`.
Statut      Ouvert
```

### Constats Mineure (6)

#### AUDIT-FIBCPU-012

```text
ID          AUDIT-FIBCPU-012
Sévérité    Mineure
Critère     ENG-CPU-06
Lieu        FibCPU/internal/calibration/profile.go:260-289; FibCPU/internal/calibration/calibration.go:177-181,576-583; FibCPU/internal/cli/completion/bash.go:80-87
Preuve      Profil JSON forgé portant `"confidence": -99.5` avec seuils positifs soumis à `fibcalc.exe -n 100 -algo fast -calibration-profile <forged> -format sci -q` -> `rc=0`, profil accepté par `IsValid()` et `profileThresholdsInRange()`. `LoadCachedCalibration` délègue la validation des seuils à l'appelant `app.New` (`Validate`) sans contrôler `Confidence` ni borne supérieure. (Limitation connue `compgen -W` documentée dans `bash.go:80-87`.)
Cause       `profileThresholdsInRange` ne borne que le minimum des trois seuils (`>= -1` / `>= 0`) et omet le champ `Confidence` (`[0.0, 1.0]`).
Remède      Niveau 2 (Validation) + Niveau 3 (Test) — Valider `0.0 <= p.Confidence && p.Confidence <= 1.0 && !math.IsNaN(p.Confidence)` et un plafond raisonnable sur les seuils directement dans `profileThresholdsInRange`, appelé aussi par `LoadCachedCalibration`.
Statut      Ouvert
```

#### AUDIT-FIBCPU-013

```text
ID          AUDIT-FIBCPU-013
Sévérité    Mineure
Critère     DOC-04, DOC-05
Lieu        FibCPU/README.md:14,25,31-33,296,385; FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md:21,25,48,56; FibCPU/scripts/check.ps1:52-54; FibCPU/scripts/check.sh:52-54; FibCPU/CHANGELOG.md:1496
Preuve      Écarts relevés à HEAD (voir tableau section 6) :
            - `README.md:25,385` : `960` tests / `54` benchmarks (mesuré : `959` / `55`).
            - `README.md:25` et `ADR-0017:25,48` : `0 //nolint / //nosec` (mesuré : `3` `//nolint`, `21` `#nosec`).
            - `README.md:14,25` et `ADR-0017:48,56` : `0 unsafe` (mesuré : `4` prod + `2` tests).
            - `ADR-0017:21` : `r_0 ∈ {1, 3, 5, 15}` (code `ntt_primes.go:223` : `{1, 3, 5}` seulement).
            - `README.md:296` : plafond `256 TiB` annoncé à `~1,8·10¹³` (réel : `~1,08·10¹⁵`).
            - `README.md:31-33` : affirme que `govulncheck` échoue en TLS sous Windows natif sur cet hôte (exécuté vert `rc=0` lors de G1).
            - `check.ps1:52-54` et `check.sh:52-54` : citent 2 `//nolint` supprimés (`bigfft/fft_recursion.go`, `fibonacci/common.go`).
            - `CHANGELOG.md:1496` : 1 ancre morte `docs/BUILD.md#dashboard-statique-github-pages` (annotée morte dans l'entrée historique ; `625/626` autres liens résolvent).
Cause       Compteurs et affirmations maintenus manuellement dans la prose sans vérification automatisée contre `go list`, AST et liens Markdown.
Remède      Niveau 2 (Garde de compteurs/liens dans le gate) + Niveau 4 (Prose) — Mettre à jour `README.md`, `ADR-0017` et les en-têtes de `check.{ps1,sh}`, et convertir l'ancre historique morte de `CHANGELOG.md:1496` en texte brut (sans lien Markdown brisé).
Statut      Ouvert
```

#### AUDIT-FIBCPU-014

```text
ID          AUDIT-FIBCPU-014
Sévérité    Mineure
Critère     HYG-10, PRE-15
Lieu        FibCPU/go.mod:3
Preuve      Directives `go` du monorepo : `FibCPU/go.mod` = `go 1.26.1`, `cockpit/go.mod` = `go 1.26.0`, `FibGPU`/`FibCPUGPU`/`tests`/`FibPolyglotte/go` = `go 1.26`. Écart documenté et justifié côté `FibCPU` par `docs/ARCH.md:50` (`GO-2026-4602` via `gopsutil`, corrigé en `1.26.1`).
Cause       Montée ciblée sur `FibCPU` seul suite à `govulncheck` sans alignement des modules sans dépendance tierce.
Remède      Niveau 4 (Alignement de version) — Aligner les autres `go.mod` sur `go 1.26.1` (ou conserver l'écart documenté tel quel).
Statut      Ouvert
```

#### AUDIT-FIBCPU-015

```text
ID          AUDIT-FIBCPU-015
Sévérité    Mineure
Critère     ENG-ALL-04
Lieu        FibCPU/internal/fibonacci/doubling_framework.go:385-412 (et suite *_test.go)
Preuve      Scan `NumGoroutine` sur tous les `*_test.go` de `FibCPU/` : aucune assertion `runtime.NumGoroutine()` avant/après calcul ou annulation. De plus, `runParallelChunks` (`doubling_framework.go:403-411`) appelle `wg.Wait()` sans `defer` après `fn(0)` (si `fn` paniquait, les workers ne seraient pas joints avant déroulage).
Cause       Couverture de concurrence appuyée sur `-race` et `wg.Wait()`, sans test dédié de non-fuite de goroutines.
Remède      Niveau 3 (Tests comportementaux) — Ajouter `defer wg.Wait()` dans `runParallelChunks` et un test vérifiant la stabilité de `runtime.NumGoroutine()` après calculs normaux, parallèles et annulés (CLI + TUI).
Statut      Ouvert
```

#### AUDIT-FIBCPU-016

```text
ID          AUDIT-FIBCPU-016
Sévérité    Mineure
Critère     ENG-ALL-01
Lieu        FibCPU/internal/config/list.go:20-28
Preuve      Lecture de `ListSpec.Count()` ligne 25 : `return s.End - s.Start + 1`. Pour `Start = 0, End = math.MaxUint64`, la soustraction + 1 déborde `uint64` et renvoie `0`. (Non atteignable en CLI car `ValidateMemoryBudget` rejette `MaxN = 2^64-1` avec `rc=4`, mais latent pour un appelant direct.)
Cause       Arithmétique non saturante sur `uint64` lors du calcul de cardinalité d'une plage inclusive.
Remède      Niveau 2 (Validation / API) + Niveau 3 (Test) — Saturer à `math.MaxUint64` (ou retourner `(uint64, bool)`) lorsque `s.Start == 0 && s.End == math.MaxUint64` et couvrir ce cas dans `list_test.go`.
Statut      Ouvert
```

#### AUDIT-FIBCPU-017

```text
ID          AUDIT-FIBCPU-017
Sévérité    Mineure
Critère     HYG-06
Lieu        FibCPU/scripts/check.ps1:252,272; FibCPU/scripts/check.sh:182,218
Preuve      `git status --porcelain --ignored -- FibCPU` après G1 et G2 retourne `!! FibCPU/coverage.out` (fichier ignoré par `.gitignore` mais laissé sur disque dans l'arbre).
Cause       Les scripts de porte écrivent `coverage.out` à la racine de `FibCPU/` sans `trap`/`finally` de nettoyage ni écriture dans un répertoire temporaire.
Remède      Niveau 2 (Scripts de porte) — Écrire le profil dans un fichier temporaire supprimé en sortie (`trap ... EXIT` dans `check.sh`, `try/finally` dans `check.ps1`).
Statut      Ouvert
```
