# Audit de production — `FibCPU/` (`FibCalc`)

Audit exhaustif et passe de remédiation du module autonome `FibCPU/` (`github.com/agbruneau/Fibonacci/FibCPU`) en **régime Production (`0 CU` strict)** selon [`AuditCriteria.md`](../AuditCriteria.md) (aligné sur la révision `68a56d4` incluant `PROTO-08`, `HYG-12` et `HYG-13`).

## 1. Provenance et environnement (`PROTO-06`)

| Champ | Valeur relevée |
|---|---|
| **Révision Git auditée (passe initiale)** | `6d7b6433ff8ca4f14eb78e151b3bdf6f540657ae` / base `e38abf76d05df55638989cfc6b177d85b56f5dca` ; référentiel `AuditCriteria.md` aligné sur `68a56d4a896d87760f88642923c9c98475feaadc` (`PROTO-08`) |
| **Révision Git remédiée et vérifiée** | **`82521906f653217b58a7ded5bcbd95f06d07e06b`** (`8252190`, branche `swarm-fix-fibcpu-112aaea3`, `72` fichiers strictement dans `FibCPU/`) |
| **Date d'exécution** | `2026-12-17` (UTC) |
| **Hôte Windows** | `Microsoft Windows NT 10.0.26320.0`, PowerShell `5.1.26100.10270`, `git 2.56.1.windows.2` (`core.autocrlf=true`) |
| **Matériel** | `Intel(R) Core(TM) Ultra 9 275HX` (24 cœurs / 24 fils), `68 049 965 056` o RAM (~63,38 Gio), `NVIDIA GeForce RTX 5080 Laptop GPU` (pilote `32.0.15.9579`) + `Intel(R) Graphics` (`32.0.101.8826`) |
| **Chaîne Windows** | `go version go1.27.5 windows/amd64` (`CGO_ENABLED=1`), `gcc.exe (MinGW-W64 x86_64-ucrt-posix-seh, r3) 16.2.0` |
| **Hôte WSL2** | `Ubuntu 24.04.5 LTS`, noyau `6.18.58.1-microsoft-standard-WSL2 x86_64`, `go1.27.5 linux/amd64` (sélectionné par `scripts/check.sh --print-go` devant `/usr/bin/go` `1.22.2`), `gcc 13.3.0`, `/usr/include/x86_64-linux-gnu/gmp.h` (`libgmp-dev`) présent |
| **Outils épinglés (`scripts/tools.env`)** | `golangci-lint v2.15.0`, `govulncheck v1.7.0`, `benchstat` (`golang.org/x/perf`), `gosec v2.30.0` (exécutés via `go run`) |
| **Outils absents (`PROTO-02`)** | `docker`, `trivy`, `grype`, `gitleaks`, `trufflehog` absents (Windows et WSL2) — impact sur `HYG-12` (scan dédié) et `HYG-13` (build/run/scan [`Dockerfile`](Dockerfile)) |
| **Consommation Colab** | `0 CU` (`PROTO-05`, aucun code Colab dans `FibCPU/`, verrouillé par `TestRepoInvariants/ZeroCUAndNoColab`) |
| **Preuves archivées hors arbre** | `%TEMP%\fix-fibcpu-proofs\` (`g1-check-ps1.log`, `g2-check-sh.log`, `proto07-fresh-clone-g1.log`, `variants-and-cli.log`, `g14-tst05-proto04.log`) |

---

## 2. Verdict GO / NO-GO (§ 11.1)

**Verdict (passe de remédiation `8252190`) : `GO`** *(sur le périmètre mono-module `FibCPU/` ; passe initiale `6d7b643` : `NO-GO`)*.

Décompte des constats après remédiation (`8252190`) :
- **Corrigés : `15/17`** (`AUDIT-FIBCPU-001` à `007`, `009` à `013`, `015` à `017`) — **0 Critique · 0 Haute ouvert · 0 Moyenne interne ouvert · 0 Mineure interne ouvert**.
- **Hors périmètre `FibCPU/` : `2/17`** (`AUDIT-FIBCPU-008` : absence de `.github/workflows/ci.yml` à la racine du monorepo ; `AUDIT-FIBCPU-014` : directives `go` des autres modules du monorepo, l'écart `go 1.26.1` de `FibCPU/go.mod` étant justifié par `GO-2026-4602`).

Grille de clôture § 11.1 appliquée au périmètre `FibCPU/` sur `8252190` :

- [x] **Critères `P0` tous validés (ou `NON EXÉCUTÉ` avec prérequis nommé) et aucun constat Critique ou Haute ouvert** — **VALIDÉ** : les **5** critères `P0` précédemment en échec (`PROTO-04`, `HYG-04`, `ARC-03`, `ENG-ALL-01`, `ENG-CPU-01`) et les **2** constats **Haute** (`AUDIT-FIBCPU-001`, `AUDIT-FIBCPU-002`) sont tous corrigés et vérifiés dans `8252190`.
- [x] **Portes applicables (`G1`, `G2`) vertes sur clone neuf (`PROTO-07`), `-race` réellement actif et plancher `>= 90 %` atteint** — **VALIDÉ** : `G1` vert sur le workspace (`race detector: ENABLED`, couv. `92,4 %`) et sur clone neuf `8252190` (`core.autocrlf=true`, `361` fichiers, `0` CR, `0` BOM, `race detector: ENABLED`, couv. `92,3 %`), `G2` vert en WSL2 (`-race` actif, `-tags gmp` PASS, couv. `92,1 %`), `0` `coverage.out` laissé sur disque.
- [ ] **Suite consolidée `G13` (`13/13` cibles) et CI racine (`PRE-06`)** — hors périmètre direct de `FibCPU/` (couverts respectivement par `tests/` et le dépôt racine).
- [x] **Contrôles binaires applicables (`FibCPU/`)** — **VALIDÉ** : **`0` import `unsafe` en production**, `0` vulnérabilité atteignable (`govulncheck v1.7.0` Win + WSL2), `linux/386|arm|arm64`, `windows/386` (build + tests `fibc`/`bigfft`), `-tags purego -race ./...`, `-tags gmp -race`, `default.pgo` embarqué (`go version -m`), `benchstat` vs `5b93e9a` sous le seuil `5 %` (`geomean sec/op +3,90 %`, `B/op +2,68 %`, `allocs/op -1,85 %`). *(Contrôles `zmm`, `ptxas`, inline CSS, Atlas hors périmètre `FibCPU/`.)*
- [x] **Chaque garde AST ou script prouvé capable d'échouer (`PROTO-04`)** — **VALIDÉ** : [`TestAuditIdentifiersResolve`](internal/audit_ids_test.go) (migré sur `go/parser.ParseComments`) rejette les commentaires pleine ligne, inline et bloc (`TestAuditIdentifiersResolve_RejectsAllCommentForms` + mutation live `package fibc // ZZZZ-99` → `rc=1`) ; [`TestRepoInvariants`](internal/invariants_test.go) couvre 7 invariants (`EncodingAndLF`, `PowerShell51Rules`, `NoNeighborInternalImports`, `NoBase10Residuals`, `NoUnsafeImports`, `NoUnjustifiedNolint`, `ZeroCUAndNoColab`) prouvés par [`TestInvariantCheckersRejectViolations`](internal/invariants_test.go) et mutation live `import _ "unsafe"` → `rc=1` ; `scripts/check.ps1` sous `CGO_ENABLED=0` sans `-AllowNoRace` échoue (`rc=1`).
- [x] **Chaque constat Moyenne ou Mineure corrigé à la cause racine ou consigné avec son plan d'encodage** — **VALIDÉ** : `15/17` corrigés dans `8252190`, `2/17` (`008`, `014`) consignés explicitement « Hors périmètre `FibCPU/` ».

---

## 3. Portes et campagnes exécutées (post-remédiation `8252190`)

| Porte / Campagne | Hôte | Commande exécutée | Statut | Résumé mesuré (`8252190`) |
|---|---|---|---|---|
| **G1** | Win | `powershell.exe -NoProfile -File FibCPU\scripts\check.ps1` | **PASS** (`rc=0`, `148 s`) | `race detector: ENABLED (gcc.exe)`, `23/23` paquets verts, `golangci-lint v2.15.0` (`G115` actif, `SA1019`/`SA6002` retirés) : **`0 issues`**, couv. **`92,4 %`** (`>= 90 %`), `govulncheck v1.7.0` : `0` vuln., `0` `coverage.out` résiduel. |
| **G1 (clone neuf `PROTO-07`)** | Win | `git -c core.autocrlf=true clone --no-hardlinks . <tmp>` + `check.ps1` | **PASS** (`rc=0`, `159 s`) | `361` fichiers `FibCPU/`, **`0` CR, `0` BOM**, `race detector: ENABLED (gcc.exe)`, `23/23` paquets verts, couv. **`92,3 %`**, `0` issue lint, `0` vuln. |
| **G2** | WSL2 | `cd <wsl>/FibCPU && bash scripts/check.sh` | **PASS** (`rc=0`, `99 s`) | `race detector: ENABLED`, `23/23` paquets verts, **`gmp build tag: PASS`** (`2,729 s`), `golangci-lint v2.15.0` : **`0 issues`**, couv. **`92,1 %`**, `govulncheck v1.7.0` : `0` vuln., `0` `coverage.out` résiduel. |
| **G14 (7 fuzzers)** | Win | `go -C FibCPU test -run=^$ -fuzz=^<Cible>$ -fuzztime=15s <pkg>` (×7) | **PASS** (`rc=0`) | `7/7` cibles vertes, **`19 034 712`** exécutions totales (`FuzzMul` `1 765 922`, `FuzzSqr` `1 840 217`, `FuzzNTTMulSqr` `487`, `FuzzFastDoublingConsistency` `1 989 296`, `FuzzFFTBasedConsistency` `3 541 243`, `FuzzFibonacciIdentities` `4 711 533`, `FuzzProgressMonotonicity` `5 186 014`), `0` échec, arbre propre. |
| **`TST-05`** | Win | `go -C FibCPU test -race -shuffle=on -count=3 ./...` | **PASS** (`rc=0`) | **`23/23` paquets verts sur 3 passes mélangées avec `-race`** ; `0` dépendance à `git status` ou à un voisin. |
| **Variantes build & pools** | Win | `linux/386\|arm\|arm64`, `windows/386` (build + tests `fibc`/`bigfft`), `-tags purego -race ./...`, `pool_leak_test` (`!race`), `go mod tidy -diff`, `go mod verify`, `check.ps1` sous `CGO_ENABLED=0` | **PASS** (`rc=0` ; `check.ps1` no-race `rc=1`) | Toutes cross-compilations/tests verts ; `purego -race ./...` vert ; `pool_leak_test` `3/3` PASS ; `go mod tidy -diff` vide ; `all modules verified` ; `check.ps1` refuse de sauter `-race` sans `-AllowNoRace` (`rc=1`). |
| **`benchstat`** | WSL2 | Chauffe `1x` + `-count=8 -benchtime=3x` sur `100K/1M/10M` × 3 algos puis `benchstat docs/audits/bench-baseline.txt` | **PASS (`<= 5 %`)** | Contre `docs/audits/bench-baseline.txt` (`5b93e9a`, inchangée) : **`geomean sec/op +3,90 %`** (`1,829 ms → 1,901 ms`), **`geomean B/op +2,68 %`** (`727,5 KiB → 747,0 KiB`), **`geomean allocs/op −1,85 %`** (`369,4 → 362,6`) ; `FastDoubling/10M` `11,07 ms` (`~`, `p=0.878`), `FFTBased/10M` `11,20 ms` (`~`, `p=0.959`), `MatrixExp/10M` `17,45 ms` (`~`, `p=0.065`). |
| **Matrice CLI & déterminisme** | Win | Binaire PGO `fibcalc.exe` (`-pgo=auto`) : 12 cas invalides (`010`, `0x10`, `008`, `+5`, `-5`, `' 5 '`, `1_000`, `1e9`, `-list ' 5 , 6 '`, `-list 5,5,10`, `-list 010`, `-n 1e15`), `F(10)`, `F(1M)` SHA-256, profil forgé `confidence=-99.5` (`test/e2e`) | **PASS** (`rc=0`) | `12/12` entrées invalides rejetées avec **`rc=4`** (dont `n=1e15` avant allocation OOM) ; `F(10) = 5.500000e+01` ; `F(1M)` FIBC v1 SHA-256 exact `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` ; `default.pgo` confirmé (`go version -m`). |
| **`PROTO-04` mutations** | Win | Mutations live temporaires dans `internal/fibc/doc.go` (annulées) + tests négatifs unitaires (`invariants_test.go`, `audit_ids_test.go`, `arch_test.go`) | **PASS (100 % détectées)** | `package fibc // ZZZZ-99` → **`rc=1`** ; `import _ "unsafe"` → **`rc=1`** ; `TestInvariantCheckersRejectViolations` (7/7) et `TestAuditIdentifiersResolve_RejectsAllCommentForms` (3/3) verts. |
| **Liens Markdown (`DOC-05`)** | WSL2 | Vérificateur Python sur `FibCPU/**/*.md` (`51` fichiers) | **PASS** | `669/669` liens et ancres relatifs valides (**`0` brisé**). |

---

## 4. Constats pré-identifiés applicables (§ 2 d'`AuditCriteria.md`)

| ID | Applicabilité `FibCPU/` | Statut post-remédiation (`8252190`) | Renvoi |
|---|---|---|---|
| **`PRE-01`** | Partiel (hors `FibCPU/`) | **Validé dans `FibCPU/`** (`361` fichiers, `0` CR, `0` BOM sur clone neuf `core.autocrlf=true`, verrouillé par `.gitattributes` + `TestRepoInvariants/EncodingAndLF`). `LICENSE` racine hors périmètre `FibCPU/`. | `HYG-01` |
| **`PRE-06`** | Hors périmètre `FibCPU/` | **Hors périmètre `FibCPU/`** : la création de `.github/workflows/ci.yml` à la racine du monorepo relève du dépôt racine ; `FibCPU/.github/workflows/ci.yml` est tenu à jour (`FuzzNTTMulSqr` ajouté). | [`AUDIT-FIBCPU-008`](#audit-fibcpu-008) |
| **`PRE-07`** | Applicable | **Corrigé (`8252190`)** : [`internal/invariants_test.go`](internal/invariants_test.go) ajouté avec 7 invariants de dépôt + tests négatifs (`TestInvariantCheckersRejectViolations`), alignant `FibCPU/` sur `FibGPU/` et `FibCPUGPU/`. | [`AUDIT-FIBCPU-009`](#audit-fibcpu-009) |
| **`PRE-13`** | Applicable | **Corrigé (`8252190`)** : [`scripts/check.ps1`](scripts/check.ps1) échoue par défaut si `-race` est indisponible (opt-out explicite `-AllowNoRace`) et affiche `race detector:` dans `summary` ; [`scripts/check.sh`](scripts/check.sh) affiche `race detector:` et `gmp build tag:` dans `summary`. | [`AUDIT-FIBCPU-007`](#audit-fibcpu-007) |
| **`PRE-15`** | Partiel (hors `FibCPU/`) | **Justifié dans `FibCPU/` / alignement voisins hors périmètre `FibCPU/`** : [`go.mod`](go.mod) déclare `go 1.26.1` (`GO-2026-4602` via `gopsutil`, documenté dans [`docs/ARCH.md`](docs/ARCH.md) ligne 50). | [`AUDIT-FIBCPU-014`](#audit-fibcpu-014) |

---

## 5. Matrice exhaustive des critères applicables (`8252190`)

*(Critères `ARC-04` [FIBS/FIBM/zstd], `ARC-06` [IPC JSONL workers natifs] et `DOC-06` [accessibilité Atlas/présentation] : non applicables à `FibCPU/`. `HYG-07` : non applicable — `0` fichier `.agents/` ou `SKILL.md` dans `FibCPU/`. `PRE-16` : non applicable — `0` occurrence de `PRD.md`/`PLAN.md` dans `FibCPU/`.)*

| ID | P | Statut (`8252190`) | Preuve reproductible |
|---|---|---|---|
| **`PROTO-01`** | P0 | **VALIDÉ** | Toutes validations exécutées sur artefacts réels (`check.ps1`, `check.sh`, clone neuf `PROTO-07`, binaire PGO `fibcalc.exe`, 7 fuzzers G14, `TST-05`, `benchstat`, builds 386/arm/arm64/purego/gmp, mutations live `PROTO-04`). |
| **`PROTO-02`** | P0 | **VALIDÉ** | Tous prérequis Go/CGO/GMP présents ; seuls `HYG-12` (`gitleaks`/`trufflehog`) et `HYG-13` (`docker`, `trivy`/`grype`) sont marqués **`NON EXÉCUTÉ`** avec prérequis nommés. |
| **`PROTO-03`** | P0 | **VALIDÉ** | 17 constats tracés sans filtre (Critique à Mineure) en section 7 avec statut exact (`15` corrigés dans `8252190`, `2` hors périmètre `FibCPU/`). |
| **`PROTO-04`** | P0 | **VALIDÉ** | Évasion inline fermée (`AUDIT-FIBCPU-006`) et suite d'invariants ajoutée (`AUDIT-FIBCPU-009`) : mutations live `package fibc // ZZZZ-99` (`rc=1`) et `import _ "unsafe"` (`rc=1`), `TestAuditIdentifiersResolve_RejectsAllCommentForms`, `TestInvariantCheckersRejectViolations` (7/7), `arch_test.go` (2/2), et `check.ps1` `CGO_ENABLED=0` (`rc=1`). |
| **`PROTO-05`** | P0 | **VALIDÉ** | `0 CU` consommée ; invariant `TestRepoInvariants/ZeroCUAndNoColab` vert (`0` référence Colab / `--target hybrid` dans `FibCPU/`). |
| **`PROTO-06`** | P0 | **VALIDÉ** | En-tête section 1 (SHA `8252190`, matériel, OS, versions exactes) et preuves archivées hors arbre (`%TEMP%\fix-fibcpu-proofs\`). |
| **`PROTO-07`** | P0 | **VALIDÉ** | Clone neuf `git -c core.autocrlf=true clone` de `8252190` : `361` fichiers `FibCPU/`, `0` CR, `0` BOM, `G1` complet `PASS` (`rc=0`, `-race` actif, `92,3 %`). |
| **`PROTO-08`** | P0 | **VALIDÉ** | Aligné sur `AuditCriteria.md` (`68a56d4`), `0` référence `PRD.md`/`PLAN.md` dans `FibCPU/`. |
| **`HYG-01`** | P0 | **VALIDÉ** | `361` fichiers suivis dans `FibCPU/` : `0` CR, `0` BOM, `0` UTF-8 invalide (workspace + clone neuf), verrouillé par [`.gitattributes`](.gitattributes) et `TestRepoInvariants/EncodingAndLF`. |
| **`HYG-02`** | P0 | **VALIDÉ** | [`scripts/check.ps1`](scripts/check.ps1) ASCII 7 bits pur, LF seul, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `0` `&&`/`\|\|`/`$IsWindows`/`Set-Content -Encoding UTF8`, verrouillé par `TestRepoInvariants/PowerShell51Rules` et exécuté sous PS `5.1` (`rc=0`). |
| **`HYG-03`** | P1 | **VALIDÉ** | `check.ps1` échoue par défaut sans `-race` (`-AllowNoRace` explicite) et affiche `race detector:` dans `summary` ; `check.sh` affiche `race detector:` et `gmp build tag:` dans `summary` ; `Makefile` (`fuzz-smoke`) et `FibCPU/.github/workflows/ci.yml` couvrent les `7/7` fuzzers dont `FuzzNTTMulSqr` (`AUDIT-FIBCPU-007`). |
| **`HYG-04`** | P0 | **VALIDÉ** | [`.golangci.yml`](.golangci.yml) purgé (`G115` actif globalement — 28 sites corrigés à la cause racine avec `0` `#nosec` ajouté ; exclusions mortes `SA1019` et `SA6002` supprimées ; seules `G104` et 3 règles `gocyclo` ciblées conservées) ; paramètre mort `parallel` retiré de [`microbench.go`](internal/calibration/microbench.go) ; `DisplayResult` retiré de [`display.go`](internal/cli/display.go) au profit de `WriteDisplayResult` ; `golangci-lint` = `0 issues` ; `3` `//nolint` + `17` `#nosec` locaux justifiés et verrouillés par `TestRepoInvariants/NoUnjustifiedNolint` (`AUDIT-FIBCPU-011`). |
| **`HYG-05`** | P1 | **VALIDÉ** | `TestRepoInvariants/NoBase10Residuals` vert sur tout `FibCPU/` (`0` résidu base 10 en production). |
| **`HYG-06`** | P1 | **VALIDÉ** | `check.ps1` (`try/finally`) et `check.sh` (`mktemp` + `trap ... EXIT`) nettoient systématiquement le fichier de couverture temporaire : `git status --porcelain --ignored -- FibCPU` strictement vide après G1, G2, G14 et `TST-05` (`AUDIT-FIBCPU-017`). |
| **`HYG-07`** | P2 | **NON APPLICABLE** | Aucun `.agents/` ni `SKILL.md` dans `FibCPU/`. |
| **`HYG-08`** | P0 | **VALIDÉ** | `govulncheck v1.7.0` = `0` vulnérabilité atteignable (Win G1 + clone neuf + WSL2 G2) ; outils épinglés dans [`scripts/tools.env`](scripts/tools.env) ; `go mod tidy -diff` vide ; `go mod verify` OK. |
| **`HYG-09`** | P1 | **VALIDÉ** | [`LICENSE`](LICENSE) Apache 2.0, [`NOTICE`](NOTICE), [`internal/bigfft/LICENSE`](internal/bigfft/LICENSE) (BSD-3-Clause), en-têtes des fichiers dérivés de `bigfft` et `Dockerfile` ligne 115 cohérents. |
| **`HYG-10`** | P2 | **VALIDÉ** | `go 1.26.1` dans [`go.mod`](go.mod) justifié par `GO-2026-4602` ([`docs/ARCH.md`](docs/ARCH.md) ligne 50) ; harmonisation des voisins hors périmètre `FibCPU/` (`AUDIT-FIBCPU-014`). |
| **`HYG-11`** | P1 | **PARTIEL — Hors périmètre `FibCPU/` (CI racine)** | Parité locale vérifiée sur `8252190` : Win G1 (`PASS`, `92,4 %`, `-race`) ≡ WSL2 G2 (`PASS`, `92,1 %`, `-race` + `-tags gmp`). L'activation d'un workflow `.github/workflows/ci.yml` à la racine du monorepo est hors périmètre `FibCPU/` (`PRE-06`, `AUDIT-FIBCPU-008`). |
| **`HYG-12`** | P1 | **NON EXÉCUTÉ — prérequis : `gitleaks` / `trufflehog`** | Outils absents sous Windows et WSL2. Balayage regex compensatoire (arbre + historique `FibCPU/`) = `0` secret ; `.env` ignoré (`.gitignore`, `.dockerignore`) ; `FibCPU/.github/workflows/ci.yml` en `permissions: contents: read` sans secret. |
| **`HYG-13`** | P2 | **NON EXÉCUTÉ — prérequis : `docker`, `trivy` / `grype`** | Outils absents sous Windows et WSL2. Revue statique de [`Dockerfile`](Dockerfile) et [`.dockerignore`](.dockerignore) conforme (bases épinglées SHA-256, multi-étapes distroless, `USER nonroot:nonroot`, licences embarquées). |
| **`ARC-01`** | P0 | **VALIDÉ** | `TestRepoInvariants/NoNeighborInternalImports` vert (`0` import vers `FibGPU`, `FibCPUGPU`, `FibPolyglotte`, `cockpit`, `tests`) ; `0` écriture hors `FibCPU/`. |
| **`ARC-02`** | P0 | **VALIDÉ** | `23` paquets, `48` arêtes d'import internes exactes vérifiées par [`TestArchitectureLayering`](internal/arch_test.go) ; `internal/bigfft` et `internal/fibc` feuilles pures. |
| **`ARC-03`** | P0 | **VALIDÉ** | `const MaxBitlen uint64 = 1 << 61` introduit dans [`internal/fibc/format.go`](internal/fibc/format.go) ; `ExpectedByteLen`, `ValidateHeader` et `EncodeHeader` rejettent `bitlen > MaxBitlen` avec `ErrInvalidFormat` ; trames tronquées, version `0`, `n=0 & bitlen=1` et limbes dénormalisés testés dans [`internal/fibc/fibc_test.go`](internal/fibc/fibc_test.go) (couv. `95,2 %`) (`AUDIT-FIBCPU-003`). |
| **`ARC-05`** | P0 | **VALIDÉ** | `scientific.go` : `P ∈ [1, 34]`, défaut `7`, `"0"` pour `F(0)`, exposant `>= 2` chiffres, `0 float64`, half-to-even, report `9.99… → 1.00…e+(e+1)`, intervalles 384 bits extensibles ; tests `-race` verts. |
| **`ARC-07`** | P1 | **VALIDÉ** | Codes `0`, `1`, `2` (timeout), `3` (mismatch), `4` (config/RAM/disque), `130` (signal) vérifiés (`apperrors` `100,0 %`). |
| **`ARC-08`** | P2 | **VALIDÉ** | [`internal/invariants_test.go`](internal/invariants_test.go) aligné avec `FibGPU/` et `FibCPUGPU/` (7 sous-tests : `EncodingAndLF`, `PowerShell51Rules`, `NoNeighborInternalImports`, `NoBase10Residuals`, `NoUnsafeImports`, `NoUnjustifiedNolint`, `ZeroCUAndNoColab`) + tests négatifs (`AUDIT-FIBCPU-009`). |
| **`ENG-ALL-01`** | P0 | **VALIDÉ** | `parseStrictDecimalUint64` + `strictUint64Value` dans [`config.go`](internal/config/config.go), [`env.go`](internal/config/env.go) et [`list.go`](internal/config/list.go) ; saturation de `ListSpec.Count()` sur `0..MaxUint64` ; `12/12` entrées invalides (`-n 010`, `0x10`, `008`, `+5`, `-5`, `' 5 '`, `1_000`, `1e9`, `-list ' 5 , 6 '`, `-list 5,5,10`, `-list 010`, `FIBCALC_N=010|0x10|+5`) rejetées avec `rc=4` (`strict_n_test.go`, `list_test.go`, `test/e2e`, matrice CLI) (`AUDIT-FIBCPU-001`, `AUDIT-FIBCPU-016`). |
| **`ENG-ALL-02`** | P0 | **VALIDÉ** | Déterminisme SHA-256 confirmé : `F(1M)` = `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` (identique sur `6d7b643` et `8252190`). |
| **`ENG-ALL-03`** | P1 | **VALIDÉ** | Garde RAM hôte par défaut via `gopsutil/v4/mem.VirtualMemory()` dans [`validator.go`](internal/config/validator.go) (`fibcalc.exe -n 1000000000000000 -algo fast -q` → **`rc=4`** avant allocation, confirmé en e2e et CLI) + garde d'espace disque `ValidateOutputDiskSpace` (`gopsutil/v4/disk.Usage()`) câblé avant calcul dans [`calculate.go`](internal/app/calculate.go) (`AUDIT-FIBCPU-004`). |
| **`ENG-ALL-04`** | P1 | **VALIDÉ** | `defer wg.Wait()` ajouté dans `runCombineChunksParallel` ([`doubling_framework.go`](internal/fibonacci/doubling_framework.go)) ; tests versionnés de stabilité `runtime.NumGoroutine()` ajoutés dans [`internal/fibonacci/goroutine_leak_test.go`](internal/fibonacci/goroutine_leak_test.go) et [`internal/tui/goroutine_leak_test.go`](internal/tui/goroutine_leak_test.go), verts sous `-race` Win/WSL2 (`AUDIT-FIBCPU-015`). |
| **`ENG-ALL-05`** | P1 | **VALIDÉ** | `BenchmarkFibonacci` rendu déterministe (tranche ordonnée au lieu de `map`), squaring en place `SqrInPlace` ajouté, et `benchstat` WSL2 vs `docs/audits/bench-baseline.txt` (`5b93e9a`) dans le seuil `<= 5 %` (`+3,90 % sec/op`, `+2,68 % B/op`, `−1,85 % allocs/op`) ; SHA `f9316d9` ajouté au tableau `2026-12-15` de [`README.md`](README.md) (`AUDIT-FIBCPU-010`). |
| **`ENG-CPU-01`** | P0 | **VALIDÉ** | **`0` import `unsafe` en production** (`fft.go` → `bits.UintSize` ; `fft_cache.go` → tampon pile `256` o `binary.LittleEndian.PutUint64` ; `arith_decl.go` supprimé et remplacé par les noyaux baseline `arith_amd64.s` + `arith_purego.go` sans `unsafe` ni `go:linkname` ; `clock_windows.go` → `windows.GetSystemTimePreciseAsFileTime(&ft)` typé à `100 ns`), verrouillé par `TestRepoInvariants/NoUnsafeImports` ; `linux/386|arm|arm64`, `windows/386`, `-tags purego -race` et `-tags gmp -race` tous verts (`AUDIT-FIBCPU-002`). |
| **`ENG-CPU-02`** | P0 | **VALIDÉ** | `internal/bigfft` (`94,2 %` Win / `93,8 %` WSL2) et `internal/fibonacci` (`88,8 %`) verts sous `-race` et `386` ; `TestArithKernels_BigIntOracle` cross-valide les 6 noyaux `arith_amd64.s` et `arith_purego.go` contre `math/big` ; `FuzzMul`/`FuzzSqr`/`FuzzNTTMulSqr` verts (`0` échec). |
| **`ENG-CPU-03`** | P0 | **VALIDÉ** | Équivalence inter-algorithmes (`fast`, `matrix`, `fft`, `gmp`), golden (`26` vecteurs), `4` propriétés `gopter` et `3` fuzzers de cohérence/identités verts. |
| **`ENG-CPU-04`** | P1 | **VALIDÉ** | `pool_release_test.go`, `gc_control_test.go`, `arena_test.go` verts sous `-race` ; `fft_poly_pool_leak_test.go` (`!race`) `3/3` PASS (`0` fuite de pool). |
| **`ENG-CPU-05`** | P1 | **VALIDÉ** | Propagation de `context.Context` et jeton d'annulation atomique (`bindCancelToken` + `nttCanceled`) dans `fourierRecursiveUnifiedCancel`, `executeReconstructionCancel`, `TransformWithBumpContext`, `InvTransform*Context`, `SqrNTTToContext` et `MulNTTFinalToContext` (`Direct` et `Compact`), câblé dans `fft.go` et `matrix_ops.go` ; annulation en plein vol prouvée par [`internal/bigfft/cancel_test.go`](internal/bigfft/cancel_test.go) et [`internal/fibonacci/ntt_integration_test.go`](internal/fibonacci/ntt_integration_test.go) (`AUDIT-FIBCPU-005`). |
| **`ENG-CPU-06`** | P2 | **VALIDÉ** | Bornes `Confidence ∈ [0.0, 1.0]` (`!NaN`, `!Inf`) et plafonds de seuils contrôlés dans `profileThresholdsInRange`, appelés par `IsValid()` et `LoadCachedCalibration()` ([`profile_bounds_test.go`](internal/calibration/profile_bounds_test.go) + `test/e2e` profil forgé `confidence: -99.5` ignoré sans erreur) ; `TestTUINoGoroutineLeakOnQuit` vert ; `default.pgo` embarqué (`AUDIT-FIBCPU-012`). |
| **`ENG-CPU-07`** | P1 | **VALIDÉ** | Couverture **`92,4 %`** Win / **`92,3 %`** clone neuf / **`92,1 %`** WSL2 (`>= 90 %`) ; `TestAuditIdentifiersResolve` durci en AST `go/parser.ParseComments` (`AUDIT-FIBCPU-006`) ; `benchstat` vs `bench-baseline.txt` `<= 5 %` (`geomean sec/op +3,90 %`, `B/op +2,68 %`, `allocs/op −1,85 %`, `AUDIT-FIBCPU-010`). |
| **`TST-05`** | P1 | **VALIDÉ** | `go -C FibCPU test -race -shuffle=on -count=3 ./...` vert sur les **`23/23` paquets** ; `0` dépendance à `git status` ou à un module voisin. |
| **`DOC-04`** | P1 | **VALIDÉ** | Tous compteurs et affirmations de [`README.md`](README.md), [`ADR-0017`](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), [`ADR-0014`](docs/adr/0014-suivi-2026-10-decisions.md), `docs/{ARCH,BUILD,PORTABILITY,CALIBRATION}.md`, `docs/algorithms/BIGFFT.md`, `docs/architecture/flows/fft-pipeline.md`, `internal/bigfft/doc.go` et `scripts/check.{ps1,sh}` alignés sur `8252190` (tableau section 6 ; `AUDIT-FIBCPU-013`). |
| **`DOC-05`** | P2 | **VALIDÉ** | `51` fichiers `.md`, **`669/669` liens et ancres relatifs valides (`0` brisé)** après désactivation de l'ancre morte historique dans [`CHANGELOG.md`](CHANGELOG.md) ligne 1496 (`AUDIT-FIBCPU-013`) ; `0` référence `PRD.md`/`PLAN.md` ; langue conforme à `CONTRIBUTING.md`. |

---

## 6. Compteurs publiés vs mesurés à `8252190` (`DOC-04`)

| Métrique | Valeur publiée (`README.md` / `ADR-0017`) | Valeur mesurée à `8252190` | Statut |
|---|---:|---:|---|
| Paquets Go (`go list ./...`) | `23` (`21` prod) | `23` (`20 internal` + `2 cmd` + `1 test/e2e`) | Conforme |
| Arêtes d'import internes (`arch_test.go`) | `48` | `48` | Conforme |
| Fichiers `.go` prod / LOC prod (+ `.s`) | `139` / `27 730` (+ `1` `.s`) | `139` / `27 730` (+ `1` `arith_amd64.s`, `311` LOC) | Conforme |
| Fichiers `*_test.go` / LOC test | `149` / `39 542` | `149` / `39 542` | Conforme |
| Fonctions `Test*` | `971` | `971` | Conforme |
| Fonctions `Benchmark*` | `54` | `54` | Conforme |
| Cibles `Fuzz*` (code, `Makefile`, `ci.yml`) | `7` | `7` (`7/7` dans code, `Makefile` et `ci.yml`) | Conforme |
| Propriétés `gopter` | `4` | `4` | Conforme |
| Vecteurs golden (`fibonacci_golden.json`) | `26` | `26` | Conforme |
| ADR (`0001`–`0017`) | `17` | `17` | Conforme |
| Linters `.golangci.yml` + formateur | `21` + `gofmt` | `21` + `gofmt` (`G115` actif, `SA1019`/`SA6002` retirés) | Conforme |
| Taille `cmd/fibcalc/default.pgo` | `402 411` o | `402 411` o | Conforme |
| Directives `//nolint` / `#nosec` (prod) | `2` `//nolint` + `16` `#nosec` | `2` `//nolint` + `16` `#nosec` *(+ `1` `//nolint` et `1` `#nosec` en test)* | Conforme |
| Imports `unsafe` en production | `0` | **`0`** *(+ `2` tests d'arène)* | Conforme |
| Radices `5-smooth` (`ADR-0017`, `CHANGELOG`) | `{1, 3, 5}` | `{1, 3, 5}` (`ntt_primes.go:223`) | Conforme |
| Plafond `256 TiB` + garde RAM hôte (`README.md:296`) | `~1,08·10¹⁵` + RAM hôte par défaut | `~1,08·10¹⁵` + `mem.VirtualMemory()` (`1e15` → `rc=4`) | Conforme |
| Liens relatifs Markdown (`FibCPU/**/*.md`) | `100 %` valides | `669/669` valides (`0` brisé) | Conforme |

---

## 7. Constats exhaustifs (`AUDIT-FIBCPU-001` à `AUDIT-FIBCPU-017`)

### Constats Haute (2 — tous corrigés)

#### AUDIT-FIBCPU-001

```text
ID          AUDIT-FIBCPU-001
Sévérité    Haute
Critère     ENG-ALL-01
Lieu        FibCPU/internal/config/config.go; FibCPU/internal/config/env.go; FibCPU/internal/config/list.go
Preuve      (Constat initial 6d7b643) : -n 010 calculait F(8)=21 (rc=0) et -n 0x10 calculait F(16)=987 (rc=0) via flag.Uint64Var (strconv.ParseUint base 0), tandis que -list acceptait espaces et doublons.
Cause       flag.FlagSet.Uint64Var accepte base 0 (octal/hex/binaire/_) et divergeait de env.go/list.go.
Remède      Niveau 2 (Types / API) + Niveau 3 (Tests) — parseStrictDecimalUint64 + strictUint64Value (flag.Value) dans config.go, harmonisé dans env.go (FIBCALC_N) et list.go (rejet zéros de tête, préfixes 0x/0b/0o, signes, espaces, underscores, doublons). Verrouillé par internal/config/strict_n_test.go, list_test.go, test/e2e/cli_e2e_test.go et matrice CLI (12/12 entrées invalides -> rc=4).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-002

```text
ID          AUDIT-FIBCPU-002
Sévérité    Haute
Critère     ENG-CPU-01
Lieu        FibCPU/internal/bigfft/{fft.go,fft_cache.go,arith_amd64.go,arith_amd64.s,arith_purego.go}; FibCPU/internal/clock/clock_windows.go; FibCPU/internal/invariants_test.go
Preuve      (Constat initial 6d7b643) : 4 fichiers de production importaient "unsafe" (fft.go, fft_cache.go, arith_decl.go, clock_windows.go).
Cause       Absence de garde AST interdisant "unsafe" et maintien d'usages historiques (unsafe.Sizeof, unsafe.Slice, go:linkname, QPC Win32).
Remède      Niveau 1 (Architecture) + Niveau 2 (Garde AST) — fft.go -> bits.UintSize ; fft_cache.go -> encodage par lots 256 o sur pile via binary.LittleEndian.PutUint64 ; arith_decl.go supprimé et remplacé par noyaux baseline x86-64 arith_amd64.s (//go:build amd64 && !purego, 0 unsafe, 0 go:linkname) + arith_purego.go (//go:build !amd64 || purego), cross-validés par TestArithKernels_BigIntOracle ; clock_windows.go -> windows.GetSystemTimePreciseAsFileTime(&ft) typé (100 ns vérifié par TestResolution). Verrouillé par TestRepoInvariants/NoUnsafeImports (prouvé par mutation live rc=1).
Statut      Corrigé (8252190)
```

### Constats Moyenne (9 — 8 corrigés, 1 hors périmètre `FibCPU/`)

#### AUDIT-FIBCPU-003

```text
ID          AUDIT-FIBCPU-003
Sévérité    Moyenne
Critère     ARC-03
Lieu        FibCPU/internal/fibc/format.go; FibCPU/internal/fibc/fibc_test.go
Preuve      (Constat initial 6d7b643) : ExpectedByteLen(math.MaxUint64) et ValidateHeader(bitlen=math.MaxUint64) réussissaient sans rejeter bitlen > 2^61.
Cause       Garde inatteignable sur limbs au lieu de borner explicitement bitlen <= 2^61.
Remède      Niveau 2 (Validation contrat) + Niveau 3 (Tests) — const MaxBitlen uint64 = 1 << 61 rejeté dans ExpectedByteLen / ValidateHeader / EncodeHeader avec ErrInvalidFormat ; tests inversés et complétés (MaxBitlen, MaxBitlen+1, MaxUint64, version 0, n=0 & bitlen=1, limbe de tête dénormalisé) dans fibc_test.go (couv. 95,2 %).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-004

```text
ID          AUDIT-FIBCPU-004
Sévérité    Moyenne
Critère     ENG-ALL-03
Lieu        FibCPU/internal/config/{validator.go,validator_test.go}; FibCPU/internal/fibonacci/memory/budget.go; FibCPU/internal/app/calculate.go; FibCPU/test/e2e/cli_e2e_test.go
Preuve      (Constat initial 6d7b643) : fibcalc.exe -n 1000000000000000 -algo fast -q crashait en OOM Go (rc=2) et aucun garde d'espace disque n'existait avant -o.
Cause       ValidateMemoryBudget ne sondait pas la RAM hôte par défaut lorsque --memory-limit était absent ; aucune vérification disk.Usage avant -o.
Remède      Niveau 2 (Validation budget) + Niveau 3 (Tests) — Sonde RAM disponible (gopsutil/v4/mem.VirtualMemory) activée par défaut dans ValidateMemoryBudget + DiskSpaceError / EstimateOutputBytes / ValidateOutputDiskSpace (gopsutil/v4/disk.Usage) câblé dans app/calculate.go + EstimateFIBCBytes/EstimateFIBCRangeBytes dans memory/budget.go (arêtes arch_test.go inchangées). Vérifié : -n 1000000000000000 -> rc=4 (CLI + e2e).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-005

```text
ID          AUDIT-FIBCPU-005
Sévérité    Moyenne
Critère     ENG-CPU-05
Lieu        FibCPU/internal/bigfft/{fft_recursion.go,fft_core.go,fft_poly.go,ntt_4step.go,ntt_3p64.go,cancel_test.go}; FibCPU/internal/fibonacci/{fft.go,matrix_ops.go,ntt_integration_test.go}
Preuve      (Constat initial 6d7b643) : ni fourierRecursiveUnified ni SqrNTTTo/MulNTTFinalTo ne recevaient de contexte ou jeton d'annulation.
Cause       Absence de propagation d'annulation à l'intérieur des passes FFT récursives et NTT 3 premiers.
Remède      Niveau 1 (Architecture) + Niveau 3 (Tests) — bindCancelToken (context.AfterFunc -> *atomic.Bool) + vérification synchrone nttCanceled(ctx, cancel) aux frontières de phase et de work-stealing dans fourierRecursiveUnifiedCancel, executeReconstructionCancel, TransformWithBumpContext, InvTransform*Context, SqrNTTToContext et MulNTTFinalToContext (Direct et Compact), câblés dans fibonacci/{fft,matrix_ops}.go. Prouvé par TestNTTCancelMidFlight, TestFourierRecursionCancel et TestFastDoublingFullNTTCycle (annulation mid-flight).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-006

```text
ID          AUDIT-FIBCPU-006
Sévérité    Moyenne
Critère     ENG-CPU-07, PROTO-04
Lieu        FibCPU/internal/audit_ids_test.go
Preuve      (Constat initial 6d7b643) : package fibc // ZZZZ-99 passait TestAuditIdentifiersResolve avec rc=0.
Cause       Filtrage ligne par ligne par préfixe "//" au lieu de parser les commentaires AST.
Remède      Niveau 2 (Garde AST) + Niveau 3 (Test négatif) — Extraction des commentaires via go/parser.ParseFile(..., parser.ParseComments) ; TestAuditIdentifiersResolve_RejectsAllCommentForms prouve le rejet pleine ligne, inline et bloc /* ... */, confirmé par mutation live PROTO-04 (rc=1).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-007

```text
ID          AUDIT-FIBCPU-007
Sévérité    Moyenne
Critère     HYG-03, PRE-13
Lieu        FibCPU/scripts/check.ps1; FibCPU/scripts/check.sh; FibCPU/Makefile; FibCPU/.github/workflows/ci.yml
Preuve      (Constat initial 6d7b643) : check.ps1 renvoyait Overall: PASS (rc=0) sans -race ; statuts race/gmp absents du résumé ; FuzzNTTMulSqr omis de Makefile/ci.yml.
Cause       Étapes conditionnelles non tracées dans le résumé et liste fuzz statique incomplète.
Remède      Niveau 2 (Scripts / CI) — check.ps1 échoue par défaut sans -race (opt-out -AllowNoRace, vérifié rc=1 sous CGO_ENABLED=0) et affiche race detector: dans summary ; check.sh affiche race detector: et gmp build tag: dans summary ; FuzzNTTMulSqr ajouté à Makefile (fuzz-smoke) et FibCPU/.github/workflows/ci.yml (7/7 fuzzers).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-008

```text
ID          AUDIT-FIBCPU-008
Sévérité    Moyenne
Critère     HYG-11, PRE-06
Lieu        Racine du monorepo (.github/workflows/ci.yml absent) ; FibCPU/.github/workflows/ci.yml
Preuve      Absence de répertoire .github/ à la racine du dépôt ; GitHub Actions n'exécute que les workflows de la racine.
Cause       Intégration de FibCPU/ dans le monorepo sans workflow GitHub Actions racine.
Remède      Niveau 2 (CI racine) — Créer .github/workflows/ci.yml à la racine du monorepo (hors répertoire FibCPU/). Dans FibCPU/, la parité locale G1 Win ≡ G2 WSL2 est validée sur 8252190 et FibCPU/.github/workflows/ci.yml est à jour (7/7 fuzzers).
Statut      Hors périmètre FibCPU/ (workflow racine à créer au niveau monorepo)
```

#### AUDIT-FIBCPU-009

```text
ID          AUDIT-FIBCPU-009
Sévérité    Moyenne
Critère     HYG-02, ARC-08, PRE-07
Lieu        FibCPU/internal/invariants_test.go
Preuve      (Constat initial 6d7b643) : FibCPU/ ne possédait aucun garde automatisé pour check.ps1, LF/UTF-8, isolation voisins, base 10, unsafe, nolint ou 0 CU.
Cause       Suite d'invariants non alignée avec FibGPU/ et FibCPUGPU/.
Remède      Niveau 2 (Tests d'invariants) + Niveau 3 (Tests négatifs) — Ajout de FibCPU/internal/invariants_test.go (TestRepoInvariants : 7 sous-tests EncodingAndLF, PowerShell51Rules, NoNeighborInternalImports, NoBase10Residuals, NoUnsafeImports, NoUnjustifiedNolint, ZeroCUAndNoColab + TestInvariantCheckersRejectViolations prouvant chaque garde).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-010

```text
ID          AUDIT-FIBCPU-010
Sévérité    Moyenne
Critère     ENG-CPU-07, ENG-ALL-05
Lieu        FibCPU/internal/fibonacci/{fibonacci_test.go,fft.go}; FibCPU/internal/bigfft/{arith_amd64.s,fft_poly.go}; FibCPU/README.md:178-192
Preuve      (Constat initial 6d7b643) : benchstat WSL2 +7,07 % geomean sec/op et +44,18 % B/op sur FastDoubling/10M ; SHA absent du tableau 2026-12-15 de README.md.
Cause       BenchmarkFibonacci itérait une map[string]Calculator en ordre aléatoire (faisant payer le pré-chauffage preWarmPoolsDelta ~10 Mo au premier calculateur du palier 10M), et executeTwoFFTSquares allouait 2 PolValues hors place sur des transformées exclusives.
Remède      Niveau 1 (Performance) + Niveau 3 (Benchmark) + Niveau 4 (Prose) — Ordre déterministe dans BenchmarkFibonacci, PolValues.SqrInPlace + executeTwoFFTSquaresInPlace sur les transformées non cachées, noyaux natifs arith_amd64.s (0 unsafe), et ajout du SHA f9316d9 dans README.md. Re-mesure benchstat WSL2 contre docs/audits/bench-baseline.txt (5b93e9a inchangée) : geomean sec/op +3,90 % (<= 5 %), geomean B/op +2,68 %, geomean allocs/op -1,85 %.
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-011

```text
ID          AUDIT-FIBCPU-011
Sévérité    Moyenne
Critère     HYG-04
Lieu        FibCPU/.golangci.yml; FibCPU/internal/calibration/microbench.go; FibCPU/internal/cli/display.go (+ 28 sites G115 corrigés)
Preuve      (Constat initial 6d7b643) : G115 exclu globalement, SA1019 et SA6002 morts dans .golangci.yml, _ = parallel dans microbench.go, _ = WriteDisplayResult dans display.go.
Cause       Exclusions et contournements non purgés après refactors.
Remède      Niveau 2 (Lint .golangci.yml) + Niveau 1 (API) — Retrait de G115, SA1019 et SA6002 de .golangci.yml ; correction propre des 28 conversions G115 (0 #nosec ajouté, total réduit de 21 à 17) ; suppression du paramètre mort parallel dans microbench.go et de DisplayResult dans display.go (remplacé par WriteDisplayResult avec vérification d'erreur). golangci-lint v2.15.0 = 0 issues (Win + WSL2).
Statut      Corrigé (8252190)
```

### Constats Mineure (6 — 5 corrigés, 1 hors périmètre `FibCPU/`)

#### AUDIT-FIBCPU-012

```text
ID          AUDIT-FIBCPU-012
Sévérité    Mineure
Critère     ENG-CPU-06
Lieu        FibCPU/internal/calibration/{calibration.go,profile.go,profile_bounds_test.go}; FibCPU/test/e2e/cli_e2e_test.go
Preuve      (Constat initial 6d7b643) : profil JSON forgé avec "confidence": -99.5 accepté par IsValid() et LoadCachedCalibration().
Cause       profileThresholdsInRange ne vérifiait ni Confidence ([0, 1], !NaN, !Inf) ni la borne supérieure des seuils.
Remède      Niveau 2 (Validation) + Niveau 3 (Tests) — Validation stricte de Confidence (0.0 <= c <= 1.0, !IsNaN, !IsInf) et plafonds de seuils (maxCalibrationThresholdBits = 1 << 30) dans profileThresholdsInRange, appelés par IsValid() et LoadCachedCalibration(). Verrouillé par profile_bounds_test.go et test/e2e.
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-013

```text
ID          AUDIT-FIBCPU-013
Sévérité    Mineure
Critère     DOC-04, DOC-05
Lieu        FibCPU/README.md; FibCPU/CHANGELOG.md; FibCPU/docs/adr/{0014,0017}*.md; FibCPU/docs/{ARCH,BUILD,CALIBRATION,PORTABILITY}.md; FibCPU/docs/algorithms/BIGFFT.md; FibCPU/docs/architecture/flows/fft-pipeline.md; FibCPU/internal/bigfft/doc.go; FibCPU/scripts/check.{ps1,sh}
Preuve      (Constat initial 6d7b643) : compteurs/affirmations divergents (tests, benchmarks, nolint/nosec, unsafe, r_0, plafond 256 TiB, note TLS Windows erronée, check.{ps1,sh} obsolètes) et 1 ancre morte dans CHANGELOG.md:1496.
Cause       Documentation et liens non recoupés après ADR-0017.
Remède      Niveau 4 (Prose) + vérification automatisée des liens — Tous compteurs et références mis à jour à 8252190 (tableau section 6), r_0 corrigé en {1, 3, 5}, ancre morte CHANGELOG.md:1496 convertie en texte brut (669/669 liens et ancres valides, 0 brisé).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-014

```text
ID          AUDIT-FIBCPU-014
Sévérité    Mineure
Critère     HYG-10, PRE-15
Lieu        FibCPU/go.mod:3 (vs autres go.mod du monorepo)
Preuve      FibCPU/go.mod déclare go 1.26.1 (justifié par GO-2026-4602 via gopsutil, docs/ARCH.md:50) contre go 1.26 / 1.26.0 dans les autres modules du monorepo.
Cause       Montée ciblée sur FibCPU/ seul suite à govulncheck.
Remède      Niveau 4 (Alignement de version) — Conserver go 1.26.1 dans FibCPU/go.mod (requis contre GO-2026-4602) ; l'alignement éventuel des autres go.mod relève des modules voisins hors périmètre FibCPU/.
Statut      Hors périmètre FibCPU/ (FibCPU/go.mod 1.26.1 justifié par GO-2026-4602)
```

#### AUDIT-FIBCPU-015

```text
ID          AUDIT-FIBCPU-015
Sévérité    Mineure
Critère     ENG-ALL-04
Lieu        FibCPU/internal/fibonacci/{doubling_framework.go,goroutine_leak_test.go}; FibCPU/internal/tui/goroutine_leak_test.go
Preuve      (Constat initial 6d7b643) : aucun test versionné runtime.NumGoroutine() et absence de defer wg.Wait() dans runCombineChunksParallel.
Cause       Couverture de non-fuite appuyée uniquement sur -race sans test NumGoroutine versionné.
Remède      Niveau 1 (Concurrence) + Niveau 3 (Tests) — Ajout de defer wg.Wait() dans runCombineChunksParallel + tests versionnés TestNoGoroutineLeak_NormalParallelAndCanceled et TestTUINoGoroutineLeakOnQuit (verts sous -race Win et WSL2).
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-016

```text
ID          AUDIT-FIBCPU-016
Sévérité    Mineure
Critère     ENG-ALL-01
Lieu        FibCPU/internal/config/{list.go,list_test.go}
Preuve      (Constat initial 6d7b643) : ListSpec{IsRange: true, Start: 0, End: math.MaxUint64}.Count() débordait uint64 en 0.
Cause       Arithmétique s.End - s.Start + 1 non saturante.
Remède      Niveau 2 (API) + Niveau 3 (Test) — Saturation explicite à math.MaxUint64 lorsque Start == 0 && End == math.MaxUint64, couverte dans internal/config/list_test.go.
Statut      Corrigé (8252190)
```

#### AUDIT-FIBCPU-017

```text
ID          AUDIT-FIBCPU-017
Sévérité    Mineure
Critère     HYG-06
Lieu        FibCPU/scripts/check.ps1; FibCPU/scripts/check.sh
Preuve      (Constat initial 6d7b643) : FibCPU/coverage.out subsistait dans l'arbre après G1 et G2.
Cause       Écriture directe dans FibCPU/coverage.out sans nettoyage.
Remède      Niveau 2 (Scripts de porte) — Profil écrit dans un fichier temporaire unique supprimé systématiquement en sortie (try/finally dans check.ps1, mktemp + trap ... EXIT dans check.sh). Vérifié : 0 fichier coverage.out après G1 et G2 (succès comme échec).
Statut      Corrigé (8252190)
```
