# Audit de production — `FibCPUGPU/`

## 1. Provenance et environnement (`PROTO-06`)

- **Dépôt / portée** : `FibCPUGPU/` (monorepo `agbruneau/Fibonacci`), régime Production, **`0 CU` strict** (`PROTO-05` : aucune exécution Colab, `G15`, `check-colab-*-smoke.sh`, `--target colab` ou `--target hybrid` réel ; tous les chemins Colab/hybrid vérifiés localement par tests unitaires et mocks Go `-race` à `0 CU`).
- **Audit initial** : commit `6d7b6433ff8ca4f14eb78e151b3bdf6f540657ae` (référentiel [`AuditCriteria.md`](../AuditCriteria.md) aligné sur `68a56d4`, `2026-12-17 06:28–07:15 UTC-05:00`) — verdict initial `NO-GO` (`6` critères `P0` en `ÉCHEC`, `0/2/10/7` constats).
- **Remédiation et ré-audit final** :
  - **Base** : `e38abf76d05df55638989cfc6b177d85b56f5dca`
  - **Commit des correctifs** : `30198ce16267e835212d4ce586b25a41adaa6c49` (`30198ce`, `70` fichiers modifiés/ajoutés strictement dans `FibCPUGPU/`, `0` fichier touché hors `FibCPUGPU/`)
  - **Date d'exécution** : `2026-12-17` (`07:20`–`08:43` `UTC-05:00`)
- **Hôte Windows** : `Microsoft Windows NT 10.0.26320.0`, CPU `Intel(R) Core(TM) Ultra 9 275HX` (`24C/24T`), GPU `NVIDIA GeForce RTX 5080 Laptop GPU` (`16 303 MiB` VRAM, compute capability `12.0` / `sm_120`, pilote `595.79`).
- **Outils Windows** : `go1.27.5 windows/amd64`, MinGW `g++.exe 16.2.0` (WinLibs POSIX UCRT), `objdump.exe`, outils épinglés via `go run` dans [`scripts/tools.env`](scripts/tools.env) (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`), `wsl.exe` ; `clang++`, `nvcc` et `zstd` absents nativement sous Windows.
- **Hôte WSL2** : Ubuntu `24.04` (`Linux AGBLAPTOP 6.18.58.1-microsoft-standard-WSL2 x86_64`), Go résolu par `ensure_go_toolchain` + garde `GOTOOLCHAIN=go1.27.5` (`go1.27.5 linux/amd64`), `g++ 13.3.0`, `nvcc 13.0.88` (`/usr/local/cuda-13.0/bin/nvcc`), `ptxas`, `compute-sanitizer` (CUDA 13.0), `zstd v1.5.6`, `libgmp-dev 2:6.3.0+dfsg-2ubuntu6.1`, `libzstd-dev 1.5.5+dfsg2-2ubuntu0.1`.
- **Clone neuf témoin (`PROTO-07`)** : cloné hors arbre Git (`core.autocrlf=true`) depuis `30198ce` — `187` fichiers suivis dans `FibCPUGPU/`, `0` BOM, `0` CR, `13/13` invariants `PASS` sous Windows (`0,694 s`) et sous WSL2 (`11,060 s`).

## 2. Verdict GO / NO-GO (§ 11.1 d'[`AuditCriteria.md`](../AuditCriteria.md))

**Verdict : `GO` (périmètre `FibCPUGPU/`)** — tous les critères `P0` applicables sont **`VALIDÉ`** (`6/6` `P0` initialement en `ÉCHEC` corrigés : `PROTO-04`, `HYG-04`, `ARC-03`, `ENG-HYB-01`, `ENG-HYB-03`, `ENG-HYB-07`), **`0` constat Critique ou Haute ouvert**, `16/19` constats entièrement corrigés dans `FibCPUGPU/` (`30198ce`), `1/19` partiellement corrigé (`AUDIT-FIBCPUGPU-018` : garde `GOTOOLCHAIN` corrigée dans `check.sh`/`check-wsl.sh`, harmonisation `go.mod` des dépôts voisins hors périmètre) et `2/19` consignés hors périmètre `FibCPUGPU/` (`AUDIT-FIBCPUGPU-010` CI racine `.github/`, `AUDIT-FIBCPUGPU-016` invariants `FibGPU`/`cockpit`).

- [x] **Tous les critères `P0` validés (ou `NON EXÉCUTÉ` avec prérequis nommé) et zéro constat Critique ou Haute ouvert** — `20/20` critères `P0` applicables à `FibCPUGPU/` sont `VALIDÉ` (`0` Critique, `0` Haute ouverts ; `AUDIT-FIBCPUGPU-001` et `-002` corrigés dans `30198ce`).
- [x] **Portes applicables (`G7`, `G8`, `G8 --stream-cpu`, `G14`) vertes avec `-race` actif (`race detector: ENABLED`), planchers de couverture atteints (`>= 90 %` global, `internal/fibc >= 95 %`) et clone neuf `PROTO-07` validé** — `G7` Win `PASS` (`91,1 %` / `internal/fibc` `96,9 %`, `0` issue lint, `0` vuln, `CGO_ENABLED=0` rejeté `rc=1`) ; `G8` WSL2/CUDA `PASS` (`90,6 %` / `internal/fibc` `95,5 %`, `0` issue lint, `0` vuln, `monorepo isolation: PASS` en worktree Windows/WSL2) ; `G8 --stream-cpu` `PASS` ; `G14` `4/4` fuzzers `PASS` (`58,52 M` exécutions, `0` panic) ; clone neuf `PROTO-07` (`core.autocrlf=true`) `187` fichiers `0` BOM / `0` CR, `13/13` invariants `PASS` Win et WSL2.
- [ ] **Suite consolidée `G13` (`13/13` cibles + `2` vérificateurs convergents)** — `NON EXÉCUTÉ — prérequis : hors périmètre de ce dépôt dédié à FibCPUGPU/`.
- [x] **Contrôles binaires et sûreté (`0 zmm`, `0` spill PTX sur `32/32` kernels, `0` avertissement `nvcc`, `0` bibliothèque dynamique interdite, `0` vulnérabilité atteignable, `0 CU`)** — `0 zmm` (Win + WSL2, `objdump` obligatoire), `0` spill PTX sur `32/32` kernels (`sm_75..sm_120`), **`0` avertissement `nvcc`** avec `-Werror all-warnings` (`remote-build` + `build-cuda-wsl.sh` + `6/6` suites CUDA), `ldd`/`objdump -p` propres (`0` `libcudart`/`libcufft`/`libgmp`/`libzstd` dyn.), `golangci-lint@v2.15.0` `0` issue (`gosec G115` réactivé hors `fibc|oracle`), `govulncheck@v1.7.0` `0` vulnérabilité (Win + WSL2), TSan `2/2 PASS` (`test_common_arith_tsan` + `test_stride_cache_tsan`), ASan+UBSan `5/5 PASS` (incluant tests d'exceptions `StealPool`), `compute-sanitizer --tool memcheck` `2/2` `0 errors`, `TestNoGoroutineLeak` `PASS`, `0 CU` strict (`PROTO-05`).
- [x] **Chaque garde AST ou script prouvé capable d'échouer (`PROTO-04`)** — `TestInvariantCheckersRejectViolations` `PASS` + `5/5` mutations témoins détectées (`rc=1`) et annulées (`engines/cpu/Makefile` `ZeroCULocalPaths` & `NoUnjustifiedNolint`, `engines/cuda/Makefile` `NoColabTPU`, `README.md` `MarkdownLinksValid`, `scripts/check.ps1` `PowerShell51Rules`).
- [x] **Tous les constats Moyenne (`10`) et Mineure (`7`) corrigés à la cause racine ou consignés avec plan d'encodage pyramide `1..4`** — `19/19` constats tracés en § 5 (`16` corrigés, `1` partiellement corrigé, `2` hors périmètre `FibCPUGPU/`).

## 3. Portes exécutées (post-remédiation `30198ce`)

| Porte | Commande exécutée | Statut | Résumé mesuré |
|---|---|---|---|
| `G7` (build CPU Win) | `powershell.exe -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1 -Test` | `VALIDÉ` | `exit 0`, `0` instruction `zmm` (`objdump.exe` obligatoire, échec si absent), `3/3` suites C++ Windows non-GMP vertes (`test_common_arith` `shani=true` + exceptions `StealPool` + `kFibcMaxBitlen`, `test_l1tiled_range` `3995,57 t/s`, `test_protocol_cpu`). |
| `G7` (check Win) | `powershell.exe -NoProfile -File FibCPUGPU\scripts\check.ps1` | `VALIDÉ` | `exit 0` (`Overall: PASS`, `race detector: ENABLED`), `contracts` + `9/9` paquets `internal/...` `PASS` (`-race -shuffle=on`), `13/13` invariants `PASS`, `6/6` vecteurs dorés `verify --no-fibcpu` `PASS`, `golangci-lint@v2.15.0` `0` issue, couverture globale `91,1 % >= 90 %`, `internal/fibc` `96,9 % >= 95 %`, `govulncheck@v1.7.0` `0` vulnérabilité. Rejet `CGO_ENABLED=0` prouvé (`rc=1`). `FM-09` isolé sous `FIBCPUGPU_PERF_GATE=1` : `3651,4 t/s >= 3500 t/s` (`PASS`). |
| `G8` (WSL2 + CUDA) | `wsl -e bash scripts/check-wsl.sh` | `VALIDÉ` | `exit 0` (`scripts/check.sh: PASS`, `monorepo isolation: PASS` dans le worktree Windows/WSL2 via `run_git()`), build CPU (`0 zmm`, `0` GMP/zstd dyn.) + toutes les suites C++ + TSan `2/2` (`test_stride_cache_tsan`, `test_common_arith_tsan`, `halt_on_error=1`) `PASS` (`test_l1tiled_range` `4493,48 t/s`, `test_ntt_cpu_c2` `+29,42 %`) ; `remote-build` (`-arch=native`) + `build-cuda-wsl.sh` avec **`-Werror all-warnings`** : **`0` avertissement `nvcc`**, `0` spill PTX sur `32/32` kernels (`sm_75..sm_120`), `0` `libcudart`/`libcufft`/`libgmp`/`libzstd` dyn. ; `6/6` suites CUDA `PASS` ; `contracts` avec `FIBCPUGPU_REQUIRE_CUDA=1` `PASS` ; `13/13` invariants `PASS` ; couverture `90,6 % >= 90 %`, `internal/fibc` `95,5 % >= 95 %` ; `golangci-lint` `0` issue ; `govulncheck` `0` vulnérabilité. Portes perf isolées `FIBCPUGPU_PERF_GATE=1` à vide : `test_l1tiled_range` `4494,63 t/s`, `test_ntt_cpu_c2` `+26,72 %`, `FM-13` `412,2 / 1585,6 / 2868,9 ms` (`PASS`). |
| `G8` (`--stream-cpu`) | `wsl -e bash scripts/check-wsl.sh --stream-cpu` | `VALIDÉ` | `exit 0` (`OK: --stream-cpu gate PASS`) ; parité `0..100M` sur `1/4/12/24T` (`5e63c8710f048701` / `ac5626fcced45757` / `bcd2c465d15cc36b`), `test_sci_stream` (`0/21007` GMP, `205/205` `BF512`, `0/16040` Binet `1M..100B`), `FM-11/14/15` `PASS`. |
| `G14` (fuzz `fibc`) | `go -C FibCPUGPU test -run='^$' -fuzz=^<cible>$ -fuzztime=15s ./internal/fibc` (`4` cibles) | `VALIDÉ` | `4/4 PASS`, **`58 524 580`** exécutions (`FIBC`: `11 712 365`, `FIBS`: `16 447 818`, `FIBM`: `15 533 568`, `Sci`: `14 830 829`), `0` panic, `0` crasher, rejet `bitlen > 2^61` inclus. |
| `TST-05` (stabilité) | `go -C FibCPUGPU test -race -shuffle=on -count=3 ./internal/...` | `VALIDÉ` | `9/9` paquets `internal/...` `PASS` × 3 avec `-race -shuffle=on` (inclut `TestNoGoroutineLeak`, `13/13` invariants, tests Colab/hybrid `0 CU`). |
| Sanitizers natifs | ASan+UBSan (`5` suites CPU, `detect_leaks=1`) + `compute-sanitizer --tool memcheck` (RTX 5080) | `VALIDÉ` | ASan+UBSan `5/5 PASS` (`test_common_arith` avec exceptions `StealPool` multi-threads + `kFibcMaxBitlen`, `test_protocol_cpu`, `test_mul_sub_gmp`, `test_dag_ops`, `test_stride_cache`) ; `compute-sanitizer` `2/2` `0 errors` (`test_dag_ops_cuda` et `fibcpugpu-cuda stream 0..1M`). |
| `PROTO-07` (clone neuf) | Clone `core.autocrlf=true` de `30198ce` + scan binaire + `go test -count=1 ./internal` (Win + WSL2) | `VALIDÉ` | `187` fichiers suivis dans `FibCPUGPU/`, `0` BOM, `0` CR, `13/13` invariants + DAG `PASS` sous Windows (`0,694 s`) et WSL2 (`11,060 s`). |
| `G15` (Colab opt-in) | Non lancée (`0 CU` strict) | `NON EXÉCUTÉ — prérequis : budget CU opt-in interdit par PROTO-05` | Hors périmètre `0 CU` ; chemins Colab/hybrid vérifiés par revue statique + tests unitaires mockés `-race` (`0 CU`). |

## 4. Matrice des critères applicables

| ID | P | Statut | Preuve reproductible |
|---|---|---|---|
| `PROTO-01` | `P0` | `VALIDÉ` | Chaque verdict repose sur des artefacts exécutés (`build-cpu.ps1`, `check.ps1`, `check-wsl.sh`, `--stream-cpu`, fuzzers `G14`, ASan/UBSan, TSan, `compute-sanitizer`, mutations `PROTO-04`, clone neuf `PROTO-07`). |
| `PROTO-02` | `P0` | `VALIDÉ` | Distinction stricte appliquée entre résultats vérifiés, déduits et `NON EXÉCUTÉ — prérequis : ...` (`G13`, `G15`, `HYG-12` `gitleaks`). |
| `PROTO-03` | `P0` | `VALIDÉ` | Les `19` constats (`0/2/10/7`), y compris les `7` mineurs, sont consignés au gabarit exact § 11.3 en § 5 avec statut post-correctif. |
| `PROTO-04` | `P0` | `VALIDÉ` | `TestInvariantCheckersRejectViolations` `PASS` (inclut `engines/cpu/Makefile`, `MarkdownLinksValid`, `PowerShell51Rules`) + `5/5` mutations réelles sur `30198ce` détectées (`rc=1`) et annulées (`git checkout --`) : `engines/cpu/Makefile` (`ZeroCULocalPaths` & `NoUnjustifiedNolint`), `engines/cuda/Makefile` (`NoColabTPU`), `README.md` (`MarkdownLinksValid`), `scripts/check.ps1` (`PowerShell51Rules`). |
| `PROTO-05` | `P0` | `VALIDÉ` | Aucune invocation réelle de `colab`, `check-colab-*-smoke.sh`, `--target colab` ou `--target hybrid` (`0 CU`). |
| `PROTO-06` | `P0` | `VALIDÉ` | Provenance complète en § 1 (SHA base `e38abf7`, SHA correctifs `30198ce`, date, hôtes Windows/WSL2, GPU/pilote, versions Go/GCC/MinGW/nvcc/zstd). |
| `PROTO-07` | `P0` | `VALIDÉ` | Clone neuf (`core.autocrlf=true`) de `30198ce` : `0` BOM, `0` CR sur `187` fichiers suivis ; `go test -count=1 ./internal` (`13/13` invariants) `PASS` sous Windows (`0,694 s`) et WSL2 (`11,060 s`). |
| `PROTO-08` | `P0` | `VALIDÉ` | `PRE-16` résolu (`AUDIT-FIBCPUGPU-012`) : `16/16` liens Markdown réparés, renvois `PRD.md`/`PLAN.md` purgés du code et des docs, et garde `TestRepoInvariants/MarkdownLinksValid` actif. |
| `HYG-01` | `P0` | `VALIDÉ` | `187` fichiers suivis dans `FibCPUGPU/`, `0` BOM / `0` CR vérifiés sur worktree et clone neuf (`core.autocrlf=true`) ; `TestRepoInvariants/EncodingAndLF` `PASS` ; [`.gitattributes`](.gitattributes) impose `* text=auto eol=lf`. |
| `HYG-02` | `P0` | `VALIDÉ` | [`scripts/build-cpu.ps1`](scripts/build-cpu.ps1) et [`scripts/check.ps1`](scripts/check.ps1) sont 100 % ASCII 7 bits, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `0` `&&`/`||`, `0` `-Encoding UTF8`, `0` `$IsWindows`, `0` `-coverprofile=` ; `checkPowerShell51` durci et prouvé (`PROTO-04`). |
| `HYG-03` | `P1` | `VALIDÉ` | `bash -n` `PASS` sur `scripts/*.sh` ; `check.ps1` exige `-race` (rejet `CGO_ENABLED=0` `rc=1`) et affiche `race detector: ENABLED|SKIPPED` ; `check.ps1` et `check.sh` vérifient `>= 90 %` global ET `internal/fibc >= 95 %` ; `build-cpu.ps1` exige `objdump.exe` ; `check.sh` et `check-wsl.sh` appliquent la garde `GOTOOLCHAIN=go1.27.5` (`AUDIT-FIBCPUGPU-008`, `-018`). |
| `HYG-04` | `P0` | `VALIDÉ` | `0` `//nolint`, `0` `#nosec`, `0` `#pragma ... diagnostic ignored` hors fixtures ; `NoUnjustifiedNolint` couvre `engines/*/Makefile` (`AUDIT-FIBCPUGPU-002`) ; **`0` avertissement `nvcc`** avec `-Werror all-warnings` (`AUDIT-FIBCPUGPU-014`) ; `os.Chmod` vérifié et `gosec G115` réactivé hors `^internal/(fibc\|oracle)/` (`AUDIT-FIBCPUGPU-015`). |
| `HYG-05` | `P1` | `VALIDÉ` | `0` résidu base 10 dans le code, les scripts et les Makefiles (`TestRepoInvariants/NoBase10Residuals` `PASS`). |
| `HYG-06` | `P1` | `VALIDÉ` | Arbre propre après `G7`/`G8` (`coverage.out` supprimé, `build/` ignoré par [`.gitignore`](.gitignore), aucun binaire/objet/`.spill` suivi). |
| `HYG-07` | `P2` | `VALIDÉ` | [`.agents/skills/fibcpugpu-verify/SKILL.md`](.agents/skills/fibcpugpu-verify/SKILL.md) : frontmatter YAML à l'octet 0 (`---\n`, `name:`, `description:`), `SkillsHygiene` `PASS`. |
| `HYG-08` | `P0` | `VALIDÉ` | [`go.mod`](go.mod) contient uniquement `module` et `go 1.26` (`0` dépendance tierce, pas de `go.sum`) ; outils épinglés dans [`scripts/tools.env`](scripts/tools.env) ; `govulncheck@v1.7.0` `0` vulnérabilité (Win + WSL2). |
| `HYG-09` | `P1` | `VALIDÉ` | Couvert par [`../LICENSE`](../LICENSE), [`../NOTICE`](../NOTICE) et le nouveau [`LICENSE`](LICENSE) dédié (Apache 2.0, LF/UTF-8 sans BOM, `AUDIT-FIBCPUGPU-019`). |
| `HYG-10` | `P2` | `VALIDÉ` *(part `FibCPUGPU/`)* | Garde `GOTOOLCHAIN=go1.27.5` alignée dans [`scripts/check.ps1`](scripts/check.ps1), [`scripts/check.sh`](scripts/check.sh) et [`scripts/check-wsl.sh`](scripts/check-wsl.sh) ; dérive mineure `go 1.26` vs `cockpit`/`FibCPU` consignée hors périmètre (`AUDIT-FIBCPUGPU-018`). |
| `HYG-11` | `P1` | `VALIDÉ` *(local)* / `ÉCHEC` *(CI racine hors périmètre)* | `G7` Windows et `G8` WSL2/CUDA convergent `PASS` (worktree + clone neuf) ; l'absence de `.github/` à la racine relève du monorepo hors `FibCPUGPU/` (`AUDIT-FIBCPUGPU-010`). |
| `HYG-12` | `P1` | `NON EXÉCUTÉ — prérequis : gitleaks` | `gitleaks` et `trufflehog` absents sous Windows et WSL2. Contrôle regex antérieur sur l'arbre et l'historique : `0` occurrence ; aucun secret ajouté dans `30198ce`. |
| `ARC-01` | `P0` | `VALIDÉ` | `0` import interne inter-dépôts (`NoNeighborInternalImports` AST `PASS`) ; pilotage `FibCPU` boîte noire ; `check-wsl.sh` étape 2 valide l'isolation en worktree Windows/WSL2 via `run_git()` (`AUDIT-FIBCPUGPU-009`). |
| `ARC-02` | `P0` | `VALIDÉ` | Bijection exacte `11` paquets / `12` arêtes / `5` feuilles pures (`colab`, `dag`, `fibc`, `oracle`, `sysinfo`) vérifiée par [`internal/arch_test.go`](internal/arch_test.go). |
| `ARC-03` | `P0` | `VALIDÉ` | En-tête `24 o` LE, `bitlen==0 <=> n==0`, `6/6` vecteurs dorés `PASS`, rejet explicite `bitlen > 2^61` (`MaxBitlen` / `kFibcMaxBitlen`) dans [`internal/fibc/fibc.go`](internal/fibc/fibc.go) et [`engines/common/fibc_io.hpp`](engines/common/fibc_io.hpp), prouvé par tests Go/C++ et `FuzzValidateFIBCFrame` (`11,71 M`, `AUDIT-FIBCPUGPU-004`). |
| `ARC-04` | `P1` | `VALIDÉ` | `FIBS v1` (`32 o` + blocs 64 + SHA-256), `FIBM v1` (`32 o` + bijection `modulus_id`/`word_bytes` + SHA-256), `zstd` sans shell (`os/exec` direct) vérifiés par tests unitaires, `FM-14` et fuzzers (`31,98 M` exécutions, `0` échec). |
| `ARC-05` | `P0` | `VALIDÉ` | Notation scientifique O(1) `half-to-even` (`P ∈ [1, 34]`, `0` `float64`) en Go ([`internal/fibc/sci.go`](internal/fibc/sci.go)) et C++ ([`engines/common/sci_stream.hpp`](engines/common/sci_stream.hpp)), tables 2048 bits prouvées (`TestPow10Tables2048BitExact`), `FuzzFormatScientificFromTopLimbs` `14,83 M` exécutions `PASS`. |
| `ARC-06` | `P1` | `VALIDÉ` | IPC JSONL `protocol_version=3`, JSON fermé `schema_version=1`, commit atomique post-`DONE` ([`internal/protocol/atomic_commit.go`](internal/protocol/atomic_commit.go)), drainage SSH concurrent `uploadRemoteBytes` vérifié par `TestUploadRemoteBytesConcurrentPipeDrain` (`AUDIT-FIBCPUGPU-006`). |
| `ARC-07` | `P1` | `VALIDÉ` | `5` codes normatifs (`0`, `2`, `3`, `4`, `5`) vérifiés par `contracts` (`G7`/`G8`) et tests unitaires (`cmd_doctor`, `colab_exec`, `hybrid_exec`). |
| `ARC-08` | `P2` | `VALIDÉ` *(interne)* / `Hors périmètre` *(voisins)* | Cohérence interne `invariants_test.go` (`13/13`) / `check-wsl.sh` rétablie (`AUDIT-FIBCPUGPU-009`) ; portage vers `FibGPU`/`cockpit` consigné hors périmètre (`AUDIT-FIBCPUGPU-016`). |
| `ENG-ALL-01` | `P0` | `VALIDÉ` | Validation stricte d'entrée et codes de sortie vérifiés (`contracts` `G7`/`G8`), `doctor` rapporte désormais `OK: false` et `exit 4` si le worker CPU manque (`AUDIT-FIBCPUGPU-013`). |
| `ENG-ALL-02` | `P0` | `VALIDÉ` | Déterminisme multi-threads `1T`/`4T`/`12T`/`24T` et parité CPU/CUDA vérifiés dans `G7`/`G8`/`--stream-cpu`. |
| `ENG-ALL-03` | `P1` | `VALIDÉ` | Gardes pré-vol RAM, VRAM, disque $\Theta(N^2)$, FAT32 (`G:`/`/mnt/g`) et borne `stream > 5,26T` vérifiés en `G7`/`G8` (`exit 4`, `0` fichier créé). |
| `ENG-ALL-04` | `P1` | `VALIDÉ` | Unique import `unsafe` légitime ([`internal/sysinfo/probe_windows.go`](internal/sysinfo/probe_windows.go)), erreurs chaînées `%w`, test natif `TestNoGoroutineLeak` ([`internal/cli/goroutine_leak_test.go`](internal/cli/goroutine_leak_test.go)) `PASS` sous `-race` (`delta == 0`, `AUDIT-FIBCPUGPU-015`). |
| `ENG-ALL-05` | `P1` | `VALIDÉ` | Points ré-étalonnés conformes (`< 20 %` vs [`README.md`](README.md)), `FM-09` isolé `3651,4 t/s` (Win), `test_l1tiled_range` `4494,63 t/s` (WSL2), `FM-13` `412,2 / 1585,6 / 2868,9 ms`. |
| `ENG-HYB-01` | `P0` | `VALIDÉ` | `0 zmm` (Win + WSL2), `0` lien dynamique GMP/zstd, builds MinGW + GCC `PASS`, `StealPool::parallel_for_blocks` désormais exception-safe via `DispatchGuard` RAII + `std::exception_ptr` (`AUDIT-FIBCPUGPU-001`), `PRIMES[0].r1 = 0ULL` + `static_assert` (`AUDIT-FIBCPUGPU-014`), TSan `2/2 PASS` (`test_common_arith_tsan` + `test_stride_cache_tsan`), ASan+UBSan `5/5 PASS`. |
| `ENG-HYB-02` | `P0` | `VALIDÉ` | Paliers CUDA `C(0-compact)`..`C(iii)` (`C(i)` devant `C(ii-b)`), Bailey 4 étapes (`peak_delta=0,252 GiB <= 2,20 GiB`), `Pipeline3Stage`, `ODirectSpillFile` (`Delta Cached = 1,38 MiB <= 32 MiB`, rejet FAT32 `/mnt/g`), `6/6` suites CUDA `PASS`, `compute-sanitizer --tool memcheck` `2/2` `0 errors`. |
| `ENG-HYB-03` | `P0` | `VALIDÉ` | `0` spill PTX sur `32/32` kernels chauds (`sm_75..sm_120`), `0` lien dynamique `libcudart`/`libcufft`/`libgmp`/`libzstd`, **`0` avertissement `nvcc`** avec `-Werror all-warnings` sur `remote-build` (`-arch=native`) et `build-cuda-wsl.sh` (`AUDIT-FIBCPUGPU-014`) ; politique statique documentée en [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) § 6 (`AUDIT-FIBCPUGPU-017`). |
| `ENG-HYB-04` | `P0` | `VALIDÉ` | Parité `0..100M` `1/4/12/24T` et CUDA (`5e63c8710f048701`/`ac5626fcced45757`/`bcd2c465d15cc36b`), `0..1B` CPU == CUDA, `205/205` `tiebreak_bf512` `PASS`, `--stream-cpu` `PASS`. |
| `ENG-HYB-05` | `P1` | `VALIDÉ` | Sethi-Ullman + `liveness.go` (`-race` `PASS`), `test_dag_ops` (CPU + ASan) et `test_dag_ops_cuda` (`compute-sanitizer` `0` erreur) `PASS`. |
| `ENG-HYB-06` | `P0` | `VALIDÉ` | Couverture `-race` `internal/fibc` `96,9 %` Win / `95,5 %` WSL2 (`>= 95 %`, désormais imposée par `check.ps1` et `check.sh`), `TestPow10Tables2048BitExact` `PASS`, `4/4` fuzzers `58,52 M` `PASS`, preuves GPU `tail_zero`/`mersenne61`/`challenge8` + injection de faute `PASS`. |
| `ENG-HYB-07` | `P0` | `VALIDÉ` | `0 CU` strict, `13/13` invariants (couvrant `engines/*/Makefile`, `AUDIT-FIBCPUGPU-002`), couverture globale `91,1 %` Win / `90,6 %` WSL2 (`>= 90 %`), et les `4` défauts Colab/hybrid (`AUDIT-FIBCPUGPU-005`, `-006`, `-007`, `-011`) corrigés et prouvés par tests unitaires `-race` à `0 CU`. |
| `TST-05` | `P1` | `VALIDÉ` | `9/9` paquets `internal/...` `PASS` × 3 avec `-race -shuffle=on` ; tous les seuils muraux sensibles à la charge (`FM-09`, `FM-13`, `test_l1tiled_range`, `test_ntt_3p64`, `test_ntt_cpu_c2`, `test_stride_cache`) séparés derrière `FIBCPUGPU_PERF_GATE=1` (`AUDIT-FIBCPUGPU-003`) ; `checkMonorepoIsolation` retiré du test unitaire (`AUDIT-FIBCPUGPU-009`). |
| `DOC-04` | `P1` | `VALIDÉ` | Compteurs alignés dans [`README.md`](README.md), [`CONTEXT.md`](CONTEXT.md), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md), [`contracts/feature_map.md`](contracts/feature_map.md) et [`.agents/skills/fibcpugpu-verify/SKILL.md`](.agents/skills/fibcpugpu-verify/SKILL.md) : `1` ADR, `9` sous-commandes CLI, `11`/`12`/`5` paquets, `4` fuzzers, `32` kernels chauds, **`13` invariants**, `6` vecteurs dorés ; libellés `J0` corrigés dans `cmd_doctor.go` (`AUDIT-FIBCPUGPU-013`). |
| `DOC-05` | `P2` | `VALIDÉ` | `0` lien Markdown cassé dans tout `FibCPUGPU/` (vérifié mécaniquement par `TestRepoInvariants/MarkdownLinksValid`), `0` référence orpheline vers `PRD.md`/`PLAN.md` supprimés dans la doc et les sources (`AUDIT-FIBCPUGPU-012`). |

### Suivi des constats pré-identifiés (§ 2 d'[`AuditCriteria.md`](../AuditCriteria.md))

- **`PRE-06` (`Hors périmètre FibCPUGPU/`)** : `.github/` relève de la racine du monorepo (`AUDIT-FIBCPUGPU-010`).
- **`PRE-07` (`Hors périmètre FibCPUGPU/` pour voisins)** : `FibCPUGPU/internal/invariants_test.go` est porté à `13/13` gardes durcis ; l'alignement de `FibGPU` et `cockpit` relève de leurs dépôts (`AUDIT-FIBCPUGPU-016`).
- **`PRE-14` (`Documenté dans FibCPUGPU/`)** : politique statique CUDA (`--cudart static`, `0` cuFFT/GMP/zstd) vs `FibGPU` formalisée dans [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) § 6 (`AUDIT-FIBCPUGPU-017`).
- **`PRE-15` (`Partiellement corrigé`)** : garde `GOTOOLCHAIN=go1.27.5` portée dans `scripts/check.sh` et `scripts/check-wsl.sh` ; harmonisation des `go.mod` voisins hors périmètre (`AUDIT-FIBCPUGPU-018`).
- **`PRE-16` (`Corrigé`)** : `16/16` liens réparés, renvois `PRD`/`PLAN` purgés, `TestRepoInvariants/MarkdownLinksValid` ajouté (`AUDIT-FIBCPUGPU-012`).

## 5. Constats exhaustifs (§ 11.3 d'[`AuditCriteria.md`](../AuditCriteria.md))

### `AUDIT-FIBCPUGPU-001` — Use-After-Free sur la pile en cas d'exception dans `StealPool::parallel_for_blocks`

- **ID** : `AUDIT-FIBCPUGPU-001`
- **Sévérité** : `Haute`
- **Critère** : `ENG-HYB-01`
- **Lieu** : [`engines/common/parallel_steal.hpp`](engines/common/parallel_steal.hpp), [`engines/cpu/tests/test_common_arith.cpp`](engines/cpu/tests/test_common_arith.cpp), [`engines/cpu/Makefile`](engines/cpu/Makefile)
- **Preuve** : Avant correctif, `next_block`, `remaining_workers` et `state` étaient alloués sur la pile et publiés sans garde RAII ni capture d'exception, provoquant un UAF pile ou `std::terminate` si `fn` lançait une exception. Après `30198ce` : `DispatchGuard` RAII attend `remaining_workers == 0` et réinitialise les pointeurs partagés avant déroulement de pile, la première `std::exception_ptr` est capturée sous `exc_mtx` dans un trampoline `noexcept`, et `test_steal_pool_exception_safety` (exception worker 0, travailleur d'arrière-plan, multi-threads simultané et réutilisation saine) passe sous MinGW Windows, GCC WSL2, `test_common_arith_tsan` (`TSAN_OPTIONS="halt_on_error=1"`) et ASan+UBSan (`detect_leaks=1`).
- **Cause** : Absence de barrière RAII exception-safe et de capture `std::exception_ptr` autour de variables locales partagées par pointeurs bruts entre le thread appelant et le pool persistant.
- **Remède** : Niveau `1` (architecture/RAII `DispatchGuard` + `std::exception_ptr`) + Niveau `3` (`test_steal_pool_exception_safety` sous TSan et ASan/UBSan).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-002` — Évasion des invariants `ZeroCULocalPaths`, `NoColabTPU` et `NoUnjustifiedNolint` sur `engines/*/Makefile`

- **ID** : `AUDIT-FIBCPUGPU-002`
- **Sévérité** : `Haute`
- **Critère** : `PROTO-04`, `ENG-HYB-07`, `HYG-04`
- **Lieu** : [`internal/invariants_test.go`](internal/invariants_test.go)
- **Preuve** : Avant correctif, `findScriptAndConfigFiles` comparait `rel == "Makefile"` par égalité racine, laissant passer une mutation `# --a100 --target colab colab run` dans [`engines/cpu/Makefile`](engines/cpu/Makefile). Après `30198ce` : `isScriptOrConfigFile` filtre `filepath.Base(rel) == "Makefile"`, `TestInvariantCheckersRejectViolations` couvre `engines/cpu/Makefile`, et les `3` mutations réelles `PROTO-04` (`engines/cpu/Makefile` `ZeroCULocalPaths` & `NoUnjustifiedNolint`, `engines/cuda/Makefile` `NoColabTPU`) échouent toutes avec `rc=1`.
- **Cause** : Comparaison exacte `rel == "Makefile"` au lieu de `filepath.Base(rel) == "Makefile"`.
- **Remède** : Niveau `2` (`isScriptOrConfigFile` dans `internal/invariants_test.go`) + Niveau `3` (tests négatifs + `PROTO-04`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-003` — Seuils de débit/latence muraux codés en dur faisant échouer `G7`/`G8` sous charge hôte

- **ID** : `AUDIT-FIBCPUGPU-003`
- **Sévérité** : `Moyenne`
- **Critère** : `TST-05`, `HYG-11`
- **Lieu** : [`contracts/cli_contract_test.go`](contracts/cli_contract_test.go), [`contracts/feature_map.md`](contracts/feature_map.md), [`engines/cpu/tests/test_l1tiled_range.cpp`](engines/cpu/tests/test_l1tiled_range.cpp), [`engines/cpu/tests/test_ntt_cpu_c2.cpp`](engines/cpu/tests/test_ntt_cpu_c2.cpp), [`engines/cpu/tests/test_stride_cache.cpp`](engines/cpu/tests/test_stride_cache.cpp), [`engines/cuda/tests/test_ntt_3p64.cu`](engines/cuda/tests/test_ntt_3p64.cu)
- **Preuve** : Avant correctif, `TestRange1BThroughputContractFM09` échouait sous Windows (`2825,0 t/s < 3500 t/s` sous charge alors que le noyau génère un déroulage optimal `adc` 8× et atteint `3651,4–3790,9 t/s` à vide) ; les mêmes couplages muraux existaient dans `test_l1tiled_range`, `test_ntt_3p64` (bridage laptop `SwPowerCap` `0x4` à `160 W`), `FM-13`, `test_ntt_cpu_c2` et `test_stride_cache`. Après `30198ce` : les assertions d'exactitude (compteurs, digests, parité GMP, planchers anti-régression catastrophique) restent inconditionnelles, les seuils crêtes muraux sont activés par `FIBCPUGPU_PERF_GATE=1` (avec médiane ABBA pour `test_stride_cache`). Vérifié : `G7` Win `PASS`, `G8` WSL2 `PASS`, et sous `FIBCPUGPU_PERF_GATE=1` à vide `FM-09` `3651,4 t/s`, `test_l1tiled_range` `4494,63 t/s`, `test_ntt_cpu_c2` `+26,72 %`, `FM-13` `412,2 / 1585,6 / 2868,9 ms` tous `PASS`.
- **Cause** : Couplage de seuils muraux crêtes calibrés à vide dans des suites fonctionnelles sensibles à la charge hôte et au Dynamic Boost GPU.
- **Remède** : Niveau `1` (séparation exactitude vs `FIBCPUGPU_PERF_GATE=1`) + Niveau `3` (contrats déterministes et médiane ABBA).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-004` — Absence de rejet explicite `bitlen > 2^61` en entrée dans `internal/fibc` et `fibc_io.hpp`

- **ID** : `AUDIT-FIBCPUGPU-004`
- **Sévérité** : `Moyenne`
- **Critère** : `ARC-03`
- **Lieu** : [`internal/fibc/fibc.go`](internal/fibc/fibc.go), [`internal/fibc/fibc_test.go`](internal/fibc/fibc_test.go), [`internal/fibc/fuzz_test.go`](internal/fibc/fuzz_test.go), [`engines/common/fibc_io.hpp`](engines/common/fibc_io.hpp), [`engines/cpu/tests/test_common_arith.cpp`](engines/cpu/tests/test_common_arith.cpp)
- **Preuve** : Avant correctif, `ValidateHeader` et `EncodeHeader` acceptaient `bitlen = math.MaxUint64` sans borne supérieure explicite. Après `30198ce` : `MaxBitlen uint64 = 1 << 61` (Go) et `kFibcMaxBitlen = 1ULL << 61U` (C++) rejettent `bitlen > 2^61` avec `ErrInvalidFormat` / `std::invalid_argument` / `false`, prouvés par tests unitaires Go (`fibc_test.go`), C++ (`test_fibc_header_max_bitlen` sous ASan/TSan) et `FuzzValidateFIBCFrame` (`11,71 M` exécutions, `0` panic).
- **Cause** : Contrôle limité à l'absence de débordement arithmétique au lieu de la borne normative `bitlen <= 2^61` (`ARC-03`).
- **Remède** : Niveau `1` (`MaxBitlen` / `kFibcMaxBitlen`) + Niveau `3` (tests unitaires Go/C++ + fuzzer).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-005` — Perte de `last_bitlen` et `last_sci` sur `stride --target hybrid` quand `(End - Start) % Step != 0`

- **ID** : `AUDIT-FIBCPUGPU-005`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`
- **Lieu** : [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go), [`internal/cli/hybrid_exec_test.go`](internal/cli/hybrid_exec_test.go)
- **Preuve** : Avant correctif, `assembleHybridRangeJSON` comparait `cr.chunk.end == cfg.End`, laissant `last_bitlen=0` et `last_sci=""` sur `stride 0..10 --step 3`. Après `30198ce` : comparaison sur `lastTerm = cfg.Start + ((cfg.End-cfg.Start)/effStep)*effStep`, prouvée par `TestHybridStrideNonDivisibleLastBitlenAndSci` (`-race`, `0 CU`).
- **Cause** : Comparaison à la borne brute `cfg.End` au lieu du dernier indice effectivement émis `lastTerm`.
- **Remède** : Niveau `1` (calcul exact de `lastTerm`) + Niveau `3` (test unitaire mocké `-race` `0 CU`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-006` — Risque d'interblocage de tuyau SSH dans `uploadRemoteBytes`

- **ID** : `AUDIT-FIBCPUGPU-006`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`, `ARC-06`
- **Lieu** : [`internal/cli/colab_exec.go`](internal/cli/colab_exec.go), [`internal/cli/colab_exec_test.go`](internal/cli/colab_exec_test.go)
- **Preuve** : Avant correctif, `uploadRemoteBytes` écrivait `Stdin` avant de lire `Stdout` et `Stderr`. Après `30198ce` : deux goroutines drainent `Stdout` et `Stderr` concurremment pendant `writeAllAndClose(stream.Stdin, data)` avant jointure et `stream.Wait()`, prouvé par `TestUploadRemoteBytesConcurrentPipeDrain` (saturation `io.Pipe` `> 128 Kio` sur `stderr` avant lecture de `stdin`, `-race`, `0 CU`).
- **Cause** : Écriture et drainage séquentiels sur les trois descripteurs SSH.
- **Remède** : Niveau `1` (drainage concurrent borné) + Niveau `3` (test de saturation `io.Pipe` `-race`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-007` — Faux zéro silencieux sur les sessions fuitées dans `countLeakedSessions`

- **ID** : `AUDIT-FIBCPUGPU-007`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`
- **Lieu** : [`internal/cli/colab_exec.go`](internal/cli/colab_exec.go), [`internal/cli/colab_exec_test.go`](internal/cli/colab_exec_test.go), [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go)
- **Preuve** : Avant correctif, `countLeakedSessions` retournait `0` en cas d'échec `client.Sessions(ctx)`. Après `30198ce` : `countLeakedSessions` retourne `(int, error)` (`-1, err` sur échec), `finalizeColabEnv` (rendue idempotente) et `finalizeHybridCluster` propagent `leakErr` avec avertissement explicite sur `stderr` et code de sortie `ExitInfra`, prouvé par `TestCountLeakedSessionsPropagatesError` (`-race`, `0 CU`).
- **Cause** : Écrasement silencieux de l'erreur RPC dans une signature retournant `int`.
- **Remède** : Niveau `1` (contrat d'erreur `(int, error)` + propagation `ExitInfra`) + Niveau `3` (test unitaire mocké `-race`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-008` — Lacunes de garde dans `check.ps1`, `build-cpu.ps1`, `check.sh` et `checkPowerShell51`

- **ID** : `AUDIT-FIBCPUGPU-008`
- **Sévérité** : `Moyenne`
- **Critère** : `HYG-03`, `HYG-02`, `ENG-HYB-06`
- **Lieu** : [`scripts/check.ps1`](scripts/check.ps1), [`scripts/build-cpu.ps1`](scripts/build-cpu.ps1), [`scripts/check.sh`](scripts/check.sh), [`internal/invariants_test.go`](internal/invariants_test.go)
- **Preuve** : Après `30198ce` : (1) `check.ps1` échoue si `-race` est indisponible (rejet `CGO_ENABLED=0` vérifié `rc=1`, dérogation `FIBCPUGPU_ALLOW_NO_RACE=1` explicite) et affiche `race detector: ENABLED|SKIPPED` dans `summary` (`PRE-13`) ; (2) `check.ps1` et `check.sh` vérifient tous deux `>= 90,0 %` global ET `internal/fibc >= 95,0 %` (`96,9 %` Win, `95,5 %` WSL2) ; (3) `build-cpu.ps1` résout `objdump.exe` dans `PATH`/MinGW et échoue s'il manque ; (4) `checkPowerShell51` impose `$ErrorActionPreference = 'Stop'` et interdit `-coverprofile=`, prouvé par `TestInvariantCheckersRejectViolations` et mutation `PROTO-04` (`rc=1`).
- **Cause** : Contrôles optionnels en dégradation silencieuse et absence de plancher `internal/fibc >= 95 %` dans les scripts de porte.
- **Remède** : Niveau `2` (durcissement des scripts et de `checkPowerShell51`) + Niveau `3` (tests négatifs + preuve `CGO_ENABLED=0`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-009` — Échec de `checkMonorepoIsolation` en worktree Windows sous WSL2 et code mort J4+

- **ID** : `AUDIT-FIBCPUGPU-009`
- **Sévérité** : `Moyenne`
- **Critère** : `ARC-01`, `ARC-08`, `HYG-11`, `TST-05`
- **Lieu** : [`internal/invariants_test.go`](internal/invariants_test.go), [`scripts/check.sh`](scripts/check.sh), [`scripts/check-wsl.sh`](scripts/check-wsl.sh)
- **Preuve** : Après `30198ce` : `NoNeighborInternalImports` est redevenu un contrôle AST pur (suppression de `checkMonorepoIsolation` et du code mort `J4+`) et `scripts/check.sh` + `scripts/check-wsl.sh` utilisent un assistant `run_git()` à repli `git.exe` (suppression de `\r`) compatible avec les worktrees Windows lus depuis WSL2. Vérifié : `13/13` invariants `PASS` et `monorepo isolation: PASS` dans le worktree Windows/WSL2 ET sur clone neuf `PROTO-07`.
- **Cause** : Mélange d'un test unitaire AST pur avec une interrogation `git status` fragile face aux chemins worktree Windows sous WSL2.
- **Remède** : Niveau `1` (séparation AST vs état Git) + Niveau `2` (`run_git()` worktree-safe dans `check.sh`/`check-wsl.sh`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-010` — Absence de CI automatisée racine (`.github/`) (`PRE-06` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-010`
- **Sévérité** : `Moyenne`
- **Critère** : `HYG-11`
- **Lieu** : racine du monorepo (`../`, aucun dossier `.github/`)
- **Preuve** : Aucun fichier `.github/workflows/*.yml` n'existe à la racine du dépôt ; la création de workflows à la racine est hors du périmètre strict `FibCPUGPU/`. Côté `FibCPUGPU/`, les portes locales `G7`, `G8` et `G14` sont désormais 100 % vertes et prêtes à être branchées en CI racine.
- **Cause** : Absence d'un pipeline CI minimal à la racine du monorepo pour exécuter automatiquement les portes `0 CU` à chaque changement.
- **Remède** : Niveau `2` (CI racine hors `FibCPUGPU/`) — Ajouter un workflow GitHub Actions racine `0 CU` exécutant `G7`/`G8` CPU/lint/invariants/fuzzing sur push/PR.
- **Statut** : `Accepté / Hors périmètre FibCPUGPU/`

### `AUDIT-FIBCPUGPU-011` — Absence d'annulation croisée local/Colab dans `executeHybridCalcPair` et `runHybridListPair`

- **ID** : `AUDIT-FIBCPUGPU-011`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`
- **Lieu** : [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go), [`internal/cli/hybrid_exec_test.go`](internal/cli/hybrid_exec_test.go)
- **Preuve** : Après `30198ce` : `executeHybridCalcPair` et `runHybridListPair` dérivent `pairCtx, cancelPair := context.WithCancel(monCtx)`, utilisent `waitHybridPair` pour annuler immédiatement le pair survivant dès la première erreur non-nulle, et `selectPrimaryHybridPairFailure` préserve le code de sortie racine du pair défaillant. Prouvé par `TestHybridPairCrossCancellation` (échec local annulant Colab et échec Colab annulant local sur `calc` et `list`, `-race`, `0 CU`).
- **Cause** : Partage direct de `monCtx` sans contexte d'annulation dédié à la paire concurrente.
- **Remède** : Niveau `1` (`pairCtx` + `waitHybridPair` + `selectPrimaryHybridPairFailure`) + Niveau `3` (tests d'annulation croisée `-race` `0 CU`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-012` — Références orphelines (`PRE-16`) : 16 liens Markdown cassés et renvois code vers `PRD.md`/`PLAN.md` supprimés

- **ID** : `AUDIT-FIBCPUGPU-012`
- **Sévérité** : `Moyenne`
- **Critère** : `DOC-05`, `PROTO-08`
- **Lieu** : [`README.md`](README.md), [`CONTEXT.md`](CONTEXT.md), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md), [`docs/audits/j3-dag.md`](docs/audits/j3-dag.md), [`dossiers/03-listes-contigues-et-streaming.md`](dossiers/03-listes-contigues-et-streaming.md), [`dossiers/04-poc-architecture-et-contrats.md`](dossiers/04-poc-architecture-et-contrats.md), [`dossiers/05-poc-cuda-3p64-et-dag.md`](dossiers/05-poc-cuda-3p64-et-dag.md), [`dossiers/06-poc-streaming-sci-et-formats.md`](dossiers/06-poc-streaming-sci-et-formats.md), [`dossiers/07-poc-colab-cpu-et-coexecution.md`](dossiers/07-poc-colab-cpu-et-coexecution.md), [`dossiers/08-audit-algorithmes-fibcpu.md`](dossiers/08-audit-algorithmes-fibcpu.md), [`dossiers/09-colab-gpu-et-orchestration-4-piliers.md`](dossiers/09-colab-gpu-et-orchestration-4-piliers.md), [`internal/invariants_test.go`](internal/invariants_test.go) et sources Go/C++/CUDA
- **Preuve** : Après `30198ce` : `16/16` liens Markdown cassés réparés, renvois orphelins `PRD`/`PLAN` purgés dans toute la documentation et les sources Go/C++/CUDA (seule demeure la citation d'objet Git historique `a85b4cb~1:FibGPU/PRD.md` dans `dossiers/09`), et ajout du 13e invariant déterministe `TestRepoInvariants/MarkdownLinksValid` (vérifiant cibles relatives et ancres `#L...`), prouvé par `TestInvariantCheckersRejectViolations` et mutation `PROTO-04` (`README.md`, `rc=1`).
- **Cause** : Purge des fichiers `PRD.md`/`PLAN.md` sans vérificateur automatisé de liens Markdown dans `TestRepoInvariants`.
- **Remède** : Niveau `2` (`TestRepoInvariants/MarkdownLinksValid`) + Niveau `4` (remplacement par `CONTEXT.md`, `ADR-0001`, `contracts/feature_map.md` et identifiants normatifs).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-013` — `doctor` rapporte `OK: true` avec un libellé `J0` obsolète quand les workers natifs manquent

- **ID** : `AUDIT-FIBCPUGPU-013`
- **Sévérité** : `Mineure`
- **Critère** : `ENG-ALL-01`, `DOC-04`
- **Lieu** : [`internal/cli/cmd_doctor.go`](internal/cli/cmd_doctor.go), [`internal/cli/cmd_doctor_test.go`](internal/cli/cmd_doctor_test.go), [`internal/cli/cli_test.go`](internal/cli/cli_test.go), [`internal/sysinfo/workers.go`](internal/sysinfo/workers.go)
- **Preuve** : Après `30198ce` : `buildDoctorReport` rapporte `OK: workers.CPUOK` (inclus dans `overallOK = workers.CPUOK && ramOK && spillOK`) et `OK: workers.CUDAOK` avec des instructions de build à jour (`scripts/build-cpu.ps1` / `scripts/build-cpu-wsl.sh` / `scripts/build-cuda-wsl.sh`), `sysinfo.findWorkerBinary` aligne ses chemins `../build` et `../../build` sur `exec_worker.go`, et `cmd_doctor_test.go` vérifie `OK=false` / `exit 4` lorsque le worker CPU manque.
- **Cause** : Reliquat de l'étape initiale `J0` non mis à jour après implémentation des workers natifs.
- **Remède** : Niveau `1` (`buildDoctorReport` + `workers.go`) + Niveau `3` (tests unitaires `cmd_doctor_test.go`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-014` — Coquille `PRIMES[0].r1 = R1_P2` et `124` avertissements `nvcc warning #550-D` (dont `9` dans `remote-build`)

- **ID** : `AUDIT-FIBCPUGPU-014`
- **Sévérité** : `Mineure`
- **Critère** : `ENG-HYB-03`, `HYG-04`, `ENG-HYB-01`
- **Lieu** : [`engines/common/primes_3p64.hpp`](engines/common/primes_3p64.hpp), [`engines/common/carry_2pass.hpp`](engines/common/carry_2pass.hpp), [`engines/common/mul_sub.hpp`](engines/common/mul_sub.hpp), [`engines/cuda/Makefile`](engines/cuda/Makefile)
- **Preuve** : Après `30198ce` : `PRIMES[0].r1 = 0ULL` (cohérent avec `ninv=0, r2=0` pour Goldilocks `P1`, accompagné de `static_assert` prouvant `PRIMES[0]`, `compute_r1<P1>() == EPS1` et `PRIMES[1..2].r1`), suppression des variables mortes `s01`/`s0_hi32` (`carry_2pass.hpp`) et `prev_k`/`last_max_len` (`mul_sub.hpp`) sans aucun pragma d'alibi, et ajout de `-Werror all-warnings` à `NVCC_FLAGS` dans `engines/cuda/Makefile`. Vérifié dans `G8` : **`0` avertissement `nvcc`** sur `remote-build`, `build-cuda-wsl.sh` et `6/6` suites CUDA, tout en préservant **`0` spill PTX sur `32/32` kernels** (`sm_75..sm_120`).
- **Cause** : Variables mortes résiduelles dans les en-têtes communs et absence de `-Werror all-warnings` côté `cudafe++`.
- **Remède** : Niveau `1` (suppression cause racine + `static_assert`) + Niveau `2` (`-Werror all-warnings` dans `engines/cuda/Makefile`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-015` — Erreur `os.Chmod` ignorée, exclusions `.golangci.yml` et absence de test `NumGoroutine` natif

- **ID** : `AUDIT-FIBCPUGPU-015`
- **Sévérité** : `Mineure`
- **Critère** : `HYG-04`, `ENG-ALL-04`
- **Lieu** : [`internal/bench/profile.go`](internal/bench/profile.go), [`.golangci.yml`](.golangci.yml), [`internal/cli/goroutine_leak_test.go`](internal/cli/goroutine_leak_test.go), [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go), [`internal/cli/output.go`](internal/cli/output.go), [`internal/dag/offsets.go`](internal/dag/offsets.go), [`internal/sysinfo/disk_guard.go`](internal/sysinfo/disk_guard.go)
- **Preuve** : Après `30198ce` : (1) `SaveJSONAtomic` vérifie et remonte l'erreur de `os.Chmod(tmpPath, 0o600)` ; (2) `gosec G115` est réactivé globalement et limité par règle documentée à `^internal/(fibc|oracle)/` — son activation a permis de corriger un vrai risque de débordement `int(total)` dans `hybrid_exec.go` et `6` autres conversions entières (résultat `golangci-lint@v2.15.0`: `0` issue sur Win et WSL2) ; (3) ajout de `TestNoGoroutineLeak` natif dans `internal/cli/goroutine_leak_test.go` (`runtime.NumGoroutine()` sur parcours normal, annulé, timeout et hybride mocké, `PASS` sous `-race`).
- **Cause** : Ignorance défensive d'erreur `os.Chmod`, exclusion globale `G115` trop large et absence de test de non-fuite natif.
- **Remède** : Niveau `2` (resserrement `.golangci.yml`) + Niveau `1` (gestion `os.Chmod` + correction `G115`) + Niveau `3` (`TestNoGoroutineLeak`).
- **Statut** : `Corrigé (30198ce)`

### `AUDIT-FIBCPUGPU-016` — Dérive des invariants mécanisés inter-dépôts (`PRE-07` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-016`
- **Sévérité** : `Mineure`
- **Critère** : `ARC-08`
- **Lieu** : [`internal/invariants_test.go`](internal/invariants_test.go), [`../FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), [`../cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go)
- **Preuve** : `FibCPUGPU/internal/invariants_test.go` exécute désormais `13/13` gardes durcis (`Set-StrictMode`, `$ErrorActionPreference`, pas de `-coverprofile=`, sous-Makefiles, `*ast.BinaryExpr` + `"sh -c"`, `MarkdownLinksValid`). L'alignement de `FibGPU` et `cockpit` relève de leurs dépôts respectifs (hors périmètre strict `FibCPUGPU/`).
- **Cause** : Duplication indépendante des suites `invariants_test.go` imposée par l'isolation boîte noire entre sous-projets.
- **Remède** : Niveau `2` (alignement des vérificateurs `check*` dans les dépôts voisins hors `FibCPUGPU/`).
- **Statut** : `Accepté / Hors périmètre FibCPUGPU/`

### `AUDIT-FIBCPUGPU-017` — Divergence de politique de lien CUDA statique vs dynamique (`PRE-14` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-017`
- **Sévérité** : `Mineure`
- **Critère** : `ENG-HYB-03`
- **Lieu** : [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md), [`engines/cuda/Makefile`](engines/cuda/Makefile), [`scripts/build-cuda-wsl.sh`](scripts/build-cuda-wsl.sh)
- **Preuve** : `FibCPUGPU` impose `--cudart static` et `0` `libcudart.so|libcufft.so|libgmp.so|libzstd.so` (`ldd` vérifié dans `G8`). Après `30198ce` : la section `§ 6. Politique de liaison CUDA statique (PRE-14)` de [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) documente explicitement cette différence intentionnelle vis-à-vis de `FibGPU` (`-lcufft -lzstd`). L'alignement documentaire côté `FibGPU/` est hors périmètre `FibCPUGPU/`.
- **Cause** : Architecture distincte (NTT 3×64b autonome sans cuFFT dans `FibCPUGPU` contre cuFFT dans `FibGPU`) jusque-là non formalisée dans l'ADR.
- **Remède** : Niveau `4` (`ADR-0001` § 6 dans `FibCPUGPU/` ; mention miroir dans `FibGPU/` hors périmètre).
- **Statut** : `Corrigé (30198ce)` *(part `FibCPUGPU/` ; miroir `FibGPU/` hors périmètre)*

### `AUDIT-FIBCPUGPU-018` — Dérive de version `go.mod` et garde `GOTOOLCHAIN` dans `scripts/check.sh` (`PRE-15` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-018`
- **Sévérité** : `Mineure`
- **Critère** : `HYG-10`, `HYG-03`
- **Lieu** : [`go.mod`](go.mod), [`scripts/check.sh`](scripts/check.sh), [`scripts/check-wsl.sh`](scripts/check-wsl.sh)
- **Preuve** : Après `30198ce` : la garde `GOTOOLCHAIN=go1.27.5` (résolution `GO-2026-7038`) est portée dans [`scripts/check.sh`](scripts/check.sh) et [`scripts/check-wsl.sh`](scripts/check-wsl.sh) à parité avec [`scripts/check.ps1`](scripts/check.ps1) (`G8` `PASS` avec `govulncheck` `0` vulnérabilité). L'harmonisation de la directive `go 1.26` avec les dépôts voisins ([`../cockpit/go.mod`](../cockpit/go.mod) `1.26.0`, [`../FibCPU/go.mod`](../FibCPU/go.mod) `1.26.1`) relève du monorepo hors `FibCPUGPU/`.
- **Cause** : Portage partiel de la garde `GOTOOLCHAIN` de Windows vers POSIX/WSL2 et dérive mineure de version `go` entre modules.
- **Remède** : Niveau `2` (`GOTOOLCHAIN` dans `check.sh`/`check-wsl.sh` corrigé ; uniformisation `go.mod` inter-dépôts hors périmètre).
- **Statut** : `Partiellement corrigé (30198ce) / Part voisins hors périmètre FibCPUGPU/`

### `AUDIT-FIBCPUGPU-019` — Absence de fichier `LICENSE` propre à `FibCPUGPU/`

- **ID** : `AUDIT-FIBCPUGPU-019`
- **Sévérité** : `Mineure`
- **Critère** : `HYG-09`
- **Lieu** : [`LICENSE`](LICENSE) (copie exacte Apache 2.0 de [`../LICENSE`](../LICENSE))
- **Preuve** : Après `30198ce` : [`LICENSE`](LICENSE) (Apache 2.0, UTF-8 sans BOM, LF) ajouté dans `FibCPUGPU/` et validé par `TestRepoInvariants/EncodingAndLF` et `PROTO-07`.
- **Cause** : Licence historiquement présente uniquement à la racine du monorepo.
- **Remède** : Niveau `4` (ajout de `FibCPUGPU/LICENSE` pour autonomie du sous-dépôt).
- **Statut** : `Corrigé (30198ce)`
