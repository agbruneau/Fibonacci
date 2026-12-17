# Audit de production — `FibCPUGPU/`

## 1. Provenance et environnement (`PROTO-06`)

- **Dépôt / portée** : `FibCPUGPU/` (monorepo `agbruneau/Fibonacci`), régime Production, **`0 CU` strict** (`PROTO-05` : aucune exécution Colab, `G15`, `check-colab-*-smoke.sh`, `--target colab` ou `--target hybrid` réel).
- **Commit Git audité** : `6d7b6433ff8ca4f14eb78e151b3bdf6f540657ae` (`6d7b643 Purge PRD et Plan`), branche `swarm-audit-fibcpugpu-ffb3d2cd` ; référentiel [`AuditCriteria.md`](../AuditCriteria.md) aligné sur `68a56d4` (`PROTO-08` : `0` fichier modifié dans `FibCPUGPU/`).
- **Date d'exécution** : `2026-12-17` (`06:28`–`07:15` `UTC-05:00`).
- **Hôte Windows** : `Microsoft Windows NT 10.0.26320.0`, CPU `Intel(R) Core(TM) Ultra 9 275HX` (`24C/24T`), GPU `NVIDIA GeForce RTX 5080 Laptop GPU` (`16 303 MiB` VRAM, compute capability `12.0` / `sm_120`, pilote `595.79`).
- **Outils Windows** : `go1.27.5 windows/amd64`, MinGW `g++.exe 16.2.0` (WinLibs POSIX UCRT), `objdump.exe`, outils épinglés via `go run` dans [`scripts/tools.env`](scripts/tools.env) (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`), `wsl.exe` ; `clang++`, `nvcc` et `zstd` absents nativement sous Windows.
- **Hôte WSL2** : Ubuntu `24.04` (`Linux AGBLAPTOP 6.18.58.1-microsoft-standard-WSL2 x86_64`), Go résolu par `ensure_go_toolchain` : `go1.27.5 linux/amd64`, `g++ 13.3.0`, `nvcc 13.0.88` (`/usr/local/cuda-13.0/bin/nvcc`), `ptxas`, `compute-sanitizer` (CUDA 13.0), `zstd v1.5.6` (`~/.local/bin/zstd`), `libgmp-dev 2:6.3.0+dfsg-2ubuntu6.1`, `libzstd-dev 1.5.5+dfsg2-2ubuntu0.1`.
- **Clone neuf témoin (`PROTO-07`)** : créé hors arbre Git (`%TEMP%\audit-fibcpugpu\clone-20261217063025`, `core.autocrlf=true`).

## 2. Verdict GO / NO-GO (§ 11.1 d'[`AuditCriteria.md`](../AuditCriteria.md))

**Verdict : `NO-GO`** (`6` critères `P0` en échec : `PROTO-04`, `HYG-04`, `ARC-03`, `ENG-HYB-01`, `ENG-HYB-03`, `ENG-HYB-07` ; `2` constats `Haute` ouverts ; répartition totale `0` Critique / `2` Haute / `10` Moyenne / `7` Mineure).

- [ ] **Tous les critères `P0` validés (ou `NON EXÉCUTÉ` avec prérequis nommé) et zéro constat Critique ou Haute ouvert** — **`6` critères `P0` en `ÉCHEC`** (`PROTO-04`, `HYG-04`, `ARC-03`, `ENG-HYB-01`, `ENG-HYB-03`, `ENG-HYB-07`) et **`2` constats `Haute`** ouverts (`AUDIT-FIBCPUGPU-001`, `AUDIT-FIBCPUGPU-002`).
- [ ] **Portes applicables (`G7`, `G8`, `G14`) vertes sur clone neuf (`PROTO-07`), `-race` actif et planchers de couverture atteints (`>= 90 %`, `internal/fibc >= 95 %`)** — `G14` `PASS` (`56,71 M`), `G8` `--stream-cpu` `PASS`, `12/12` invariants `PASS` sur clone neuf Windows et WSL2, couvertures `91,1 %` / `96,9 %` (Win) et `90,7 %` / `95,4 %` (WSL2), MAIS `G7` échoue sous Windows sur `TestRange1BThroughputContractFM09` (`2825,0 t/s` en suite, `3220,8 t/s` isolé `< 3500 t/s`) et `G8` échoue en worktree Windows/WSL2 sur `NoNeighborInternalImports` (`exit 128`).
- [ ] **Suite consolidée `G13` (`13/13` cibles + `2` vérificateurs convergents)** — `NON EXÉCUTÉ — prérequis : hors périmètre de cet audit dédié à FibCPUGPU/`.
- [x] **Contrôles binaires et sûreté (`0 zmm`, `0` spill PTX sur `32/32` kernels, `0` bibliothèque dynamique interdite, `0` vulnérabilité atteignable, `0 CU`)** — `0 zmm` (Win + WSL2), `0` spill PTX sur `32/32` kernels (`sm_75..sm_120`), `ldd`/`objdump -p` propres (`0` `libcudart`/`libcufft`/`libgmp`/`libzstd` dyn.), `govulncheck@v1.7.0` `0` vulnérabilité (Win + WSL2), `golangci-lint@v2.15.0` `0` issue (Win + WSL2), TSan `PASS`, ASan/UBSan `5/5 PASS`, `compute-sanitizer --tool memcheck` `0` erreur, `0 CU` strict (`PROTO-05`).
- [ ] **Chaque garde AST ou script prouvé capable d'échouer (`PROTO-04`)** — `3/4` mutations détectées, mais **évasion prouvée** sur `engines/cpu/Makefile` pour `ZeroCULocalPaths`, `NoColabTPU` et `NoUnjustifiedNolint` (`AUDIT-FIBCPUGPU-002`).
- [x] **Tous les constats Moyenne (`10`) et Mineure (`7`) consignés avec cause racine et plan d'encodage pyramide `1..4`** — `19/19` constats consignés au gabarit exact du § 11.3 en § 5.

## 3. Portes exécutées

| Porte | Commande exécutée | Statut | Résumé mesuré |
|---|---|---|---|
| `G7` (build CPU Win) | `powershell.exe -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1 -Test` | `VALIDÉ` | `exit 0` (`58 s`), `0` instruction `zmm`, `objdump -p` uniquement `KERNEL32.dll` + UCRT (`0` GMP/Zstd), `test_common_arith` (`shani=true`), `test_l1tiled_range` (`3711,32 t/s`), `test_protocol_cpu` `PASS`. |
| `G7` (check Win) | `powershell.exe -NoProfile -File FibCPUGPU\scripts\check.ps1` | `ÉCHEC` | `exit 1` à l'étape 3 (`-race` actif) : `TestRange1BThroughputContractFM09` `2825,0 t/s < 3500 t/s` (`step_ms=1450,28`, isolé `3220,8 t/s`). Tous les `9` paquets `internal/...` `PASS` ; couverture totale `91,1 %`, `internal/fibc` `96,9 %` ; exécutés ensuite : `golangci-lint@v2.15.0` `0` issue, `govulncheck@v1.7.0` `0` vulnérabilité, `6/6` vecteurs dorés `verify --no-fibcpu` `PASS`. |
| `G8` (WSL2 principal) | `wsl -e bash scripts/check-wsl.sh` | `ÉCHEC` *(worktree Win)* / `VALIDÉ` *(clone neuf)* | Build CPU (`0 zmm`, `0` libgmp/libzstd dyn.) + `8` suites C++ + TSan (`halt_on_error=1`) `PASS` (`test_l1tiled_range` `4738,96 t/s`) ; `remote-build` (`exit 0`, **9 avertissements `nvcc warning #550-D`**, **`124`** sur l'ensemble de `G8`) + `build-cuda-wsl.sh` (`0` spill PTX sur `32/32` kernels `sm_75..sm_120`, `0` `libcudart`/`libcufft`/`libgmp`/`libzstd` dyn.) + `6/6` suites CUDA (`test-stream`, `test-ntt`, `test-pipeline-spill`, `test-dag`, `test-bailey`, `test-full-vram-c0`) `PASS` ; `contracts` avec `FIBCPUGPU_REQUIRE_CUDA=1` `PASS` (`427,82 s`) ; couverture `90,7 %`, `internal/fibc` `95,4 %`, lint `0` issue, `govulncheck` `0` vulnérabilité. Échec unique en worktree : `TestRepoInvariants/NoNeighborInternalImports` (`git status` `exit 128` sur `.git` worktree Windows), confirmé `12/12 PASS` sur le clone neuf WSL2. |
| `G8` (`--stream-cpu`) | `wsl -e bash scripts/check-wsl.sh --stream-cpu` | `VALIDÉ` | `exit 0` ; parité `0..100M` sur `1/4/12/24T` (`5e63c8710f048701` / `ac5626fcced45757` / `bcd2c465d15cc36b`), `test_sci_stream` (`0/21007` GMP, `205/205` `BF512`, `0/16040` Binet `1M..100B`), `FM-11/14/15` `PASS`. |
| `G14` (fuzz `fibc`) | `go -C FibCPUGPU test -run='^$' -fuzz=^<cible>$ -fuzztime=15s ./internal/fibc` (`4` cibles) | `VALIDÉ` | `4/4 PASS`, **`56 712 476`** exécutions (`FIBC`: `8 665 346`, `FIBS`: `16 365 873`, `FIBM`: `16 400 313`, `Sci`: `15 280 944`), `0` panic, `0` crasher. |
| `TST-05` (stabilité) | `go -C FibCPUGPU test -race -shuffle=on -count=3 ./internal/...` | `VALIDÉ` *(internal)* / `ÉCHEC` *(contracts Win FM-09)* | `9/9` paquets `internal/...` `PASS` × 3 avec `-race -shuffle=on` ; `contracts` échoue sur `FM-09` sous Windows (`AUDIT-FIBCPUGPU-003`). |
| Sanitizers natifs | ASan+UBSan (`5` suites CPU) + `compute-sanitizer --tool memcheck` (RTX 5080) | `VALIDÉ` | ASan+UBSan (`detect_leaks=1`) `5/5 PASS` (`test_common_arith`, `test_protocol_cpu`, `test_mul_sub_gmp`, `test_dag_ops`, `test_stride_cache`) ; `compute-sanitizer` `0 errors` sur `test_dag_ops_cuda` et `fibcpugpu-cuda stream 0..1M`. |
| `G15` (Colab opt-in) | Non lancée (`0 CU` strict) | `NON EXÉCUTÉ — prérequis : budget CU opt-in interdit par PROTO-05` | Hors périmètre `0 CU` ; revue statique complète de `internal/colab/`, `internal/cli/colab_exec.go` et `internal/cli/hybrid_exec.go`. |

## 4. Matrice des critères applicables

| ID | P | Statut | Preuve reproductible |
|---|---|---|---|
| `PROTO-01` | `P0` | `VALIDÉ` | Chaque verdict repose sur des artefacts exécutés (`build-cpu.ps1`, `check.ps1`, `check-wsl.sh`, fuzzers, ASan/UBSan, `compute-sanitizer`, binaires `fibcpugpu.exe`/`fibcpugpu`) et la revue directe des sources. |
| `PROTO-02` | `P0` | `VALIDÉ` | Distinction stricte appliquée entre résultats vérifiés, déduits et `NON EXÉCUTÉ — prérequis : ...` (`G13` hors périmètre, `G15` exclu par `PROTO-05`). |
| `PROTO-03` | `P0` | `VALIDÉ` | Les `19` constats (`0/2/10/7`), y compris les `7` mineurs, sont consignés au gabarit exact § 11.3 en § 5. |
| `PROTO-04` | `P0` | `ÉCHEC` | `TestInvariantCheckersRejectViolations` `PASS` ; `3/4` mutations témoins détectées (`internal/dag/doc.go` -> `TestArchitectureLayering` `exit 1` ; `internal/dag/liveness.go` -> `NoShellInjection` + `NoUnjustifiedNolint` `exit 1` ; `Makefile` -> `ZeroCULocalPaths` `exit 1`), mais **évasion prouvée** sur `engines/cpu/Makefile` (`# --a100 --target colab colab run` -> `exit 0`, voir `AUDIT-FIBCPUGPU-002`). Toutes les mutations annulées par `git checkout`. |
| `PROTO-05` | `P0` | `VALIDÉ` | Aucune invocation de `colab`, `check-colab-*-smoke.sh`, `--target colab` ou `--target hybrid` réel (`0 CU`). |
| `PROTO-06` | `P0` | `VALIDÉ` | Provenance complète en § 1 (SHA, date, hôtes Windows/WSL2, GPU/pilote, versions Go/GCC/MinGW/nvcc/zstd). |
| `PROTO-07` | `P0` | `VALIDÉ` | Clone neuf (`core.autocrlf=true`) : `0` BOM, `0` CR sur `184` fichiers suivis ; `go test ./internal` `PASS` sous Windows (`0,731 s`) et `12/12` sous WSL2 (`11,774 s`). |
| `PROTO-08` | `P0` | `VALIDÉ` | `git diff --stat 6d7b643 68a56d4` -> `AuditCriteria.md \| 59 +++---` (`1 file changed`), **`0` fichier modifié dans `FibCPUGPU/`** ; `PRE-16` (suppression `PRD.md`/`PLAN.md` dans `6d7b643`) revérifié exhaustivement (`AUDIT-FIBCPUGPU-012`). |
| `HYG-01` | `P0` | `VALIDÉ` | `git ls-files --eol FibCPUGPU/` : `184` fichiers, `0` `i/crlf`, `0` `w/crlf` ; scan binaire `0` BOM / `0` CR (worktree + clone neuf) ; [`.gitattributes`](.gitattributes) impose `* text=auto eol=lf`. |
| `HYG-02` | `P0` | `VALIDÉ` | [`scripts/build-cpu.ps1`](scripts/build-cpu.ps1) et [`scripts/check.ps1`](scripts/check.ps1) sont 100 % ASCII 7 bits, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `0` `&&`/`||`, `0` `-Encoding UTF8`, `0` `$IsWindows` (`TestRepoInvariants/PowerShell51Rules` `PASS`). Lacune du vérificateur consignée en `AUDIT-FIBCPUGPU-008`. |
| `HYG-03` | `P1` | `ÉCHEC` | `bash -n` `6/6 PASS` sur `scripts/*.sh` ; cependant `check.ps1` omet `race detector: SKIPPED` du résumé final (`PRE-13`), ni `check.ps1` ni `check.sh` ne vérifient `internal/fibc >= 95 %`, `build-cpu.ps1` saute `objdump` silencieusement si absent (`AUDIT-FIBCPUGPU-008`), et `check.sh` n'applique pas la borne `GOTOOLCHAIN` de `check.ps1` (`AUDIT-FIBCPUGPU-018`). |
| `HYG-04` | `P0` | `ÉCHEC` | `0` `//nolint`, `0` `#nosec`, `0` `#pragma ... diagnostic ignored` hors fixtures de test ; MAIS `nvcc` émet `124` avertissements `#550-D` non promus en erreur côté `cudafe++` (`AUDIT-FIBCPUGPU-014`), `NoUnjustifiedNolint` laisse passer `engines/*/Makefile` (`AUDIT-FIBCPUGPU-002`), `_ = os.Chmod(tmpPath, 0o600)` ignore son erreur et `.golangci.yml` exclut globalement `G115` (`AUDIT-FIBCPUGPU-015`). |
| `HYG-05` | `P1` | `VALIDÉ` | `0` résidu base 10 dans le code, les scripts et les Makefiles (`TestRepoInvariants/NoBase10Residuals` `PASS`). |
| `HYG-06` | `P1` | `VALIDÉ` | Après `G7`/`G8` et nettoyage des sorties ignorées (`build/`, `coverage.out`), `git status --porcelain --ignored FibCPUGPU` ne rapporte aucun binaire, objet, `.spill` ou profil résiduel non ignoré (seul `Audit.md` ajouté). |
| `HYG-07` | `P2` | `VALIDÉ` | [`.agents/skills/fibcpugpu-verify/SKILL.md`](.agents/skills/fibcpugpu-verify/SKILL.md) : frontmatter YAML à l'octet 0 (`---\n`, `name:`, `description:`), `SkillsHygiene` `PASS`. |
| `HYG-08` | `P0` | `VALIDÉ` | [`go.mod`](go.mod) contient uniquement `module` et `go 1.26` (`0` dépendance externe, pas de `go.sum`) ; outils épinglés dans [`scripts/tools.env`](scripts/tools.env) et lancés par `go run` ; `govulncheck@v1.7.0` `0` vulnérabilité sous Windows et WSL2. |
| `HYG-09` | `P1` | `VALIDÉ` | Couvert par [`../LICENSE`](../LICENSE) (Apache 2.0) et [`../NOTICE`](../NOTICE) à la racine ; absence d'un `LICENSE` dédié notée en mineur (`AUDIT-FIBCPUGPU-019`). |
| `HYG-10` | `P2` | `ÉCHEC` | Dérive mineure de directive `go` entre modules (`PRE-15` confirmé : `1.26` ici vs `1.26.0` dans [`../cockpit/go.mod`](../cockpit/go.mod) et `1.26.1` dans [`../FibCPU/go.mod`](../FibCPU/go.mod) -> `AUDIT-FIBCPUGPU-018`). |
| `HYG-11` | `P1` | `ÉCHEC` | Absence de CI distante racine `.github/` (`PRE-06` confirmé -> `AUDIT-FIBCPUGPU-010`) et divergence de verdict entre `G7` Windows (`ÉCHEC` sur `TestRange1BThroughputContractFM09` -> `AUDIT-FIBCPUGPU-003`) et `G8` WSL2 (`contracts` `PASS`, `12/12` invariants `PASS` sur clone neuf, `ÉCHEC` worktree Windows/WSL2 -> `AUDIT-FIBCPUGPU-009`). |
| `HYG-12` | `P1` | `NON EXÉCUTÉ — prérequis : gitleaks` | `gitleaks` et `trufflehog` absents sous Windows et WSL2. Contrôle regex complémentaire exécuté : `0` fichier `.env`/clé/jeton dans `git ls-files FibCPUGPU/`, `.env` et `.env.local` ignorés dans [`../.gitignore`](../.gitignore#L22-L23), balayage regex secrets (`PRIVATE KEY`, `AIza`, `ghp_`, `gho_`, `github_pat_`, `AKIA`, `xox*`, `sk-`, `ya29.`) sur l'arbre `FibCPUGPU/` et l'historique complet `git log -p -- FibCPUGPU/` (`40` commits) : `0` occurrence. |
| `ARC-01` | `P0` | `VALIDÉ` | `0` import interne inter-dépôts (`NoNeighborInternalImports` AST `PASS`) ; pilotage `FibCPU` exclusivement par exécutable boîte noire. Sensibilité de `checkMonorepoIsolation` aux worktrees WSL2 consignée en `AUDIT-FIBCPUGPU-009`. |
| `ARC-02` | `P0` | `VALIDÉ` | Bijection exacte `11` paquets / `12` arêtes / `5` feuilles pures (`colab`, `dag`, `fibc`, `oracle`, `sysinfo`) vérifiée par [`internal/arch_test.go`](internal/arch_test.go) + témoin `PROTO-04`. |
| `ARC-03` | `P0` | `ÉCHEC` | En-tête `24 o` LE, `bitlen==0 <=> n==0`, `6/6` vecteurs dorés `PASS`, `0` débordement (`ExpectedByteLen <= 24 + 2^61`), mais `ValidateHeader`/`EncodeHeader` ([`internal/fibc/fibc.go`](internal/fibc/fibc.go#L131-L163)) ne rejettent pas `bitlen > 2^61` en entrée (`AUDIT-FIBCPUGPU-004`). |
| `ARC-04` | `P1` | `VALIDÉ` | `FIBS v1` (`32 o` + blocs 64 + SHA-256), `FIBM v1` (`32 o` + bijection `modulus_id`/`word_bytes` + SHA-256), `zstd` sans shell (`os/exec` direct) vérifiés par tests unitaires, `FM-14` et fuzzers (`32,77 M` exécutions, `0` échec). |
| `ARC-05` | `P0` | `VALIDÉ` | Notation scientifique O(1) `half-to-even` (`P ∈ [1, 34]`, `0` `float64`) en Go ([`internal/fibc/sci.go`](internal/fibc/sci.go)) et C++ ([`engines/common/sci_stream.hpp`](engines/common/sci_stream.hpp)), tables 2048 bits prouvées (`TestPow10Tables2048BitExact`), `FuzzFormatScientificFromTopLimbs` `15,28 M` exécutions `PASS`. |
| `ARC-06` | `P1` | `VALIDÉ` | IPC JSONL `protocol_version=3`, JSON fermé `schema_version=1`, commit atomique post-`DONE` (`fsync` + `os.Rename` dans [`internal/protocol/atomic_commit.go`](internal/protocol/atomic_commit.go)). Risque de tuyau SSH distant `uploadRemoteBytes` consigné en `AUDIT-FIBCPUGPU-006`. |
| `ARC-07` | `P1` | `VALIDÉ` | Les `5` codes normatifs vérifiés sur `fibcpugpu.exe` : `0` (`calc 00010`), `2` (`calc -1`, `+5`, `10..5`), `3` (`verify` sur `fib_94.fibc` corrompu 1 bit), `4` (gardes RAM/VRAM/disque/FAT32), `5` (`--timeout 1ms`). |
| `ARC-08` | `P2` | `ÉCHEC` | Dérive d'invariants confirmée entre `FibCPUGPU`, `FibGPU` et `cockpit` (`PRE-07` -> `AUDIT-FIBCPUGPU-016`) + divergence interne `checkMonorepoIsolation` vs `check-wsl.sh` (`AUDIT-FIBCPUGPU-009`). |
| `ENG-ALL-01` | `P0` | `VALIDÉ` | Matrice `13/13` exécutée sur `fibcpugpu.exe` : `-1`/`+5`/`" 5 "`/`1e9`/`0x10`/`""`/`18446744073709551616`/`20000000000B`/`10..5` -> exit `2` ; `00010`/`10,10` -> exit `0` ; `MaxUint64` -> exit `4` (garde RAM) ; `--timeout 1ms` -> exit `5` ; `0` panic. |
| `ENG-ALL-02` | `P0` | `VALIDÉ` | `F(1M)` exécuté 3× sur CPU `1T`/`4T`/`24T` et CUDA (`12/12`) : SHA-256 identique `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`. |
| `ENG-ALL-03` | `P1` | `VALIDÉ` | `5/5` garde-fous vérifiés avec code `4` et métriques chiffrées : `range 0..1B --format bin` (`43,39 Po > 10 Go`), `--spill-dir G:\` (FAT32/G:), `FIBCPUGPU_MAX_RAM_MIB=1`, `FIBCPUGPU_MAX_VRAM_MIB=1`, `stream 0..6T --precision 7` (`> 5,26T`). |
| `ENG-ALL-04` | `P1` | `VALIDÉ` | Un seul import `unsafe` légitime ([`internal/sysinfo/probe_windows.go`](internal/sysinfo/probe_windows.go#L11), appels Win32 `kernel32.dll`), erreurs chaînées `%w`, et sonde `runtime.NumGoroutine` avec `-race` sur `cli.Run` (normal + annulation + timeout) : `before=2, after=2, delta=0`. |
| `ENG-ALL-05` | `P1` | `VALIDÉ` | `5` points ré-étalonnés sous WSL2 vs [`README.md`](README.md#L50-L74) (tous `< 20 %` d'écart) : `calc 100M CPU` `722,6 ms` wall (README `866,5 ms`, `-16,6 %`), `calc 1B CUDA` `65,51 ms / 391,4 ms` (`61,64 / 345,5 ms`, `+6,3 % / +13,3 %`), `calc 10B CUDA` `521,9 ms / 1080 ms` (`506,1 / 1092 ms`, `+3,1 % / -1,1 %`), `stream 0..100B mod` `407,1 ms` (`372,6 ms`, `+9,2 %`), `stream 0..100B sci P=7` `1509,3 ms` (`1442,8 ms`, `+4,6 %`). |
| `ENG-HYB-01` | `P0` | `ÉCHEC` | `0 zmm` (Win + WSL2), `0` lien dynamique GMP/Zstd, builds MinGW + GCC `PASS`, TSan `PASS`, ASan+UBSan `5/5 PASS`, mais **UAF pile sur exception** dans [`engines/common/parallel_steal.hpp`](engines/common/parallel_steal.hpp#L61-L118) (`AUDIT-FIBCPUGPU-001`) + coquille/code mort (`AUDIT-FIBCPUGPU-014`). |
| `ENG-HYB-02` | `P0` | `VALIDÉ` | Paliers mémoire CUDA `C(0-compact)`..`C(iii)` avec `VRAMTier::Ci` devant `VRAMTier::CiiB` ([`engines/cuda/src/ntt_3p64.cu`](engines/cuda/src/ntt_3p64.cu#L208-L215)), Bailey 4 étapes (`peak_delta=0,252 GiB <= 2,20 GiB`), `Pipeline3Stage`, `ODirectSpillFile` (`4 Kio`, `EINTR`, nettoyage `.spill` RAII/`atexit`/`SIGINT`/`SIGTERM`, `Delta Cached = 0,293 MiB <= 32 MiB`, rejet FAT32/`/mnt/g` + `disk_guard.go` code `4`), `6/6` suites CUDA `PASS`, `compute-sanitizer --tool memcheck` `0 errors` (`test_dag_ops_cuda` et `fibcpugpu-cuda stream`). |
| `ENG-HYB-03` | `P0` | `ÉCHEC` | `0` spill PTX sur les `32/32` kernels chauds (`sm_75..sm_120`), `0` lien dynamique `libcudart`/`libcufft`/`libgmp`/`libzstd` (`ldd` vérifié) ; MAIS `make -C engines/cuda remote-build` (`-arch=native`) émet **9 avertissements `nvcc warning #550-D`** (`4× carry_2pass.hpp:66`, `5× mul_sub.hpp:852` ; `124` au total dans `G8`, `AUDIT-FIBCPUGPU-014`), violant l'exigence « sans avertissement » (`PRE-14` aussi consigné en `AUDIT-FIBCPUGPU-017`). |
| `ENG-HYB-04` | `P0` | `VALIDÉ` | Parité `0..100M` sur `1/4/12/24T` et CUDA (`5e63c8710f048701`/`ac5626fcced45757`/`bcd2c465d15cc36b`), `0..1B` CPU == CUDA (`3842418d9a953901`), RSS O(1) confirmé (`6 220 -> 6 464 KiB` CPU ; `118 560 -> 118 372 KiB` CUDA), `205/205` `tiebreak_bf512` `PASS`. |
| `ENG-HYB-05` | `P1` | `VALIDÉ` | Ordonnancement Sethi-Ullman + simulation de vivacité sans fuite ([`internal/dag/liveness.go`](internal/dag/liveness.go)), exécuteur `dag_executor.hpp`, suites `test_dag_ops` (CPU + ASan) et `test_dag_ops_cuda` (`compute-sanitizer` `0` erreur) `PASS`. |
| `ENG-HYB-06` | `P0` | `VALIDÉ` | Couverture `-race` `internal/fibc` : `96,9 %` Win / `95,4 %` WSL2 (`>= 95 %`), `TestPow10Tables2048BitExact` `PASS`, `4/4` fuzzers `56,71 M` exécutions `0` échec, preuves en vol GPU `tail_zero`, `mersenne61`, `challenge8` et injection de faute `PASS`. |
| `ENG-HYB-07` | `P0` | `ÉCHEC` | `0 CU` respecté, `TestNoColabTPU` `PASS`, couverture globale `91,1 %` Win / `90,7 %` WSL2 (`>= 90 %`), `budget.go`/`guard.go` sains, MAIS évasion `ZeroCULocalPaths`/`NoColabTPU` sur `engines/*/Makefile` (`AUDIT-FIBCPUGPU-002`) et `4` défauts vérifiés par revue manuelle de `colab_exec.go` et `hybrid_exec.go` (`AUDIT-FIBCPUGPU-005`, `-006`, `-007`, `-011`). |
| `TST-05` | `P1` | `ÉCHEC` | `internal/...` `PASS` × 3 avec `-race -shuffle=on`, mais `TestRange1BThroughputContractFM09` est dépendant de la charge machine sous Windows (`AUDIT-FIBCPUGPU-003`) et `checkMonorepoIsolation` est sensible aux états voisins et aux worktrees WSL2 (`AUDIT-FIBCPUGPU-009`). |
| `DOC-04` | `P1` | `VALIDÉ` | Compteurs alignés dans [`README.md`](README.md), [`CONTEXT.md`](CONTEXT.md) et [`contracts/feature_map.md`](contracts/feature_map.md) : `1` ADR, `9` sous-commandes CLI, `11`/`12`/`5` paquets, `4` fuzzers, `32` kernels chauds, `12` invariants, `6` vecteurs dorés ; libellé `J0` obsolète dans `cmd_doctor.go` noté en `AUDIT-FIBCPUGPU-013`. |
| `DOC-05` | `P2` | `ÉCHEC` | `PRE-16` confirmé : `16` liens Markdown relatifs cassés dans `9` fichiers vers `PRD.md`/`PLAN.md` supprimés dans `6d7b643` (`0` ancre `#L...` hors bornes) + `84` lignes orphelines (`git grep` à `68a56d4` : `43` `.md`, `27` `.go` sur `15` fichiers, `14` C++/CUDA) -> `AUDIT-FIBCPUGPU-012`. |

### Vérification des constats pré-identifiés (§ 2 d'[`AuditCriteria.md`](../AuditCriteria.md))

- **`PRE-06` (`Confirmé`)** : aucun `.github/` à la racine du monorepo ; les portes `G7`/`G8`/`G14` sont strictement locales (`HYG-11`, `AUDIT-FIBCPUGPU-010`).
- **`PRE-07` (`Confirmé`)** : `FibCPUGPU/internal/invariants_test.go` (`12` sous-tests, `Set-StrictMode`, `*ast.BinaryExpr` + `"sh -c"`) diverge de [`../FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go) et [`../cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go) (`ARC-08`, `AUDIT-FIBCPUGPU-016`).
- **`PRE-14` (`Confirmé`)** : [`engines/cuda/Makefile`](engines/cuda/Makefile#L49) et [`scripts/build-cuda-wsl.sh`](scripts/build-cuda-wsl.sh#L21) imposent le lien statique (`0` `libcudart.so`/`libcufft.so`/`libgmp.so`/`libzstd.so`), contrairement à `FibGPU` (`ENG-HYB-03`, `AUDIT-FIBCPUGPU-017`).
- **`PRE-15` (`Confirmé`)** : directive `go 1.26` dans [`go.mod`](go.mod#L3) contre `1.26.0` (`cockpit`) et `1.26.1` (`FibCPU`) (`HYG-10`, `AUDIT-FIBCPUGPU-018`).
- **`PRE-16` (`Confirmé`)** : la purge de `PRD.md` et `PLAN.md` dans `6d7b643` laisse `16` liens Markdown cassés dans `9` fichiers et `84` lignes de renvois orphelins à `68a56d4` (`43` `.md`, `27` `.go` dans `15` fichiers, `14` C++/CUDA) (`DOC-05`, `PROTO-08`, `AUDIT-FIBCPUGPU-012`).

## 5. Constats exhaustifs (§ 11.3 d'[`AuditCriteria.md`](../AuditCriteria.md))

### `AUDIT-FIBCPUGPU-001` — Use-After-Free sur la pile en cas d'exception dans `StealPool::parallel_for_blocks`

- **ID** : `AUDIT-FIBCPUGPU-001`
- **Sévérité** : `Haute`
- **Critère** : `ENG-HYB-01`
- **Lieu** : [`engines/common/parallel_steal.hpp`](engines/common/parallel_steal.hpp#L61-L118), [`engines/common/parallel_steal.hpp`](engines/common/parallel_steal.hpp#L183-L189)
- **Preuve** : `next_block` (l. 61), `remaining_workers` (l. 62) et `state` (l. 89) sont alloués sur la pile de l'appelant et publiés dans `current_ctx_` / `remaining_ptr_` (l. 94-96). Le thread appelant exécute `run_worker_loop(0ULL)` (l. 102) sans `try`/`catch` ni garde RAII avant d'attendre `done_cv_` (l. 105-110). Si `fn` lève une exception (ex. `std::bad_alloc` dans `dag_executor.hpp`, `mul_sub.hpp` ou `pipeline_3stage.cu`), la pile se déroule pendant que les threads travailleurs exécutent encore `trampoline` (l. 76-87) et `rem->fetch_sub(1ULL)` (l. 185) ; dans `worker_main` (l. 184), une exception non capturée appelle `std::terminate`.
- **Cause** : Absence de barrière RAII exception-safe et de capture `std::exception_ptr` autour de variables locales partagées par pointeurs bruts entre le thread appelant et le pool persistant.
- **Remède** : Niveau `1` (architecture/RAII) + Niveau `3` (test C++ ASan/TSan) — Capturer la première `std::exception_ptr` dans `JobState`, garantir l'attente `remaining_workers == 0` et la remise à zéro de `current_fn_`/`current_ctx_`/`remaining_ptr_` dans une garde RAII avant de relancer l'exception, et ajouter un test unitaire injectant une exception dans le thread 0 et un travailleur.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-002` — Évasion des invariants `ZeroCULocalPaths`, `NoColabTPU` et `NoUnjustifiedNolint` sur `engines/*/Makefile`

- **ID** : `AUDIT-FIBCPUGPU-002`
- **Sévérité** : `Haute`
- **Critère** : `PROTO-04`, `ENG-HYB-07`, `HYG-04`
- **Lieu** : [`internal/invariants_test.go`](internal/invariants_test.go#L448-L457)
- **Preuve** : Mutation témoin exécutée (`PROTO-04`) : l'ajout de `# --a100 --target colab colab run` dans [`engines/cpu/Makefile`](engines/cpu/Makefile) a passé `go -C FibCPUGPU test -v -count=1 ./internal -run '^TestRepoInvariants/(ZeroCULocalPaths|NoColabTPU|NoUnjustifiedNolint)$'` avec `exit=0` (`PASS`), alors que la même mutation dans [`Makefile`](Makefile) échoue (`exit=1`, `ZeroCULocalPaths violation in Makefile`). Mutation annulée par `git checkout`.
- **Cause** : `findScriptAndConfigFiles` (l. 452) compare `rel == "Makefile"` par égalité exacte à la racine au lieu d'inclure les sous-Makefiles comme le fait `isBase10ScannedFile` (`strings.HasSuffix(rel, "Makefile")`, l. 1162).
- **Remède** : Niveau `2` (garde d'invariants) + Niveau `3` (test négatif) — Remplacer `rel == "Makefile"` par `filepath.Base(rel) == "Makefile"` à la l. 452 et ajouter un cas négatif `engines/cpu/Makefile` dans `TestInvariantCheckersRejectViolations`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-003` — Seuil de débit mur codé en dur dans `TestRange1BThroughputContractFM09` faisant échouer `G7` sous Windows

- **ID** : `AUDIT-FIBCPUGPU-003`
- **Sévérité** : `Moyenne`
- **Critère** : `TST-05`, `HYG-11`
- **Lieu** : [`contracts/cli_contract_test.go`](contracts/cli_contract_test.go#L588-L614)
- **Preuve** : Lors de `G7` (`scripts/check.ps1`), `TestRange1BThroughputContractFM09` échoue avec `FM-09 step throughput 2825.0 t/s < 3500 t/s minimum (step_ms=1450.28, seed_ms=12841.95)`, puis de nouveau en exécution isolée (`3220.8 t/s < 3500 t/s`, `step_ms=1272.03`), bloquant les étapes 4 à 7 de `check.ps1`. Sous WSL2 (`G8`), `contracts` passe (`427,82 s`) et `test_l1tiled_range` atteint `4738,96 t/s`.
- **Cause** : Couplage d'une borne de débit horloge murale absolue (`3500 t/s`, calibrée pour un CPU 24 cœurs à vide) dans un test de contrat fonctionnel exécuté par la porte de correction `check.ps1`.
- **Remède** : Niveau `1` (séparation correction vs performance) + Niveau `3` (contrat déterministe) — Conserver l'assertion d'exactitude (`count == 4097`, `last_bitlen == 694244757`) dans `check.ps1` et placer le seuil `>= 3500 t/s` derrière un benchmark ou une variable dédiée `FIBCPUGPU_PERF_GATE=1`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-004` — Absence de rejet explicite `bitlen > 2^61` en entrée dans `internal/fibc`

- **ID** : `AUDIT-FIBCPUGPU-004`
- **Sévérité** : `Moyenne`
- **Critère** : `ARC-03`
- **Lieu** : [`internal/fibc/fibc.go`](internal/fibc/fibc.go#L131-L163)
- **Preuve** : `ValidateHeader` (l. 131-150) et `EncodeHeader` (l. 153-163) ne posent aucune borne supérieure sur `bitlen` (`math.MaxUint64` est accepté à l'en-tête avec `Limbs = 2^58`, `ExpectedByteLen = 24 + 2^61`, sans débordement `uint64`/`int64` à la l. 376 et lecture streaming bornée à 256 Kio).
- **Cause** : Le codec s'appuie uniquement sur l'absence de débordement de `HeaderSize + 8*LimbsCount(bitlen)` (l. 124-127) au lieu d'appliquer explicitement la borne d'en-tête normative `bitlen <= 2^61` exigée par `ARC-03`.
- **Remède** : Niveau `1` (validation de contrat) + Niveau `3` (test + fuzzer) — Définir `const MaxBitlen uint64 = 1 << 61`, retourner `ErrInvalidFormat` dans `ValidateHeader`/`EncodeHeader` si `bitlen > MaxBitlen`, et l'asserter dans `fibc_test.go` et `FuzzValidateFIBCFrame`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-005` — Perte de `last_bitlen` et `last_sci` sur `stride --target hybrid` quand `(End - Start) % Step != 0`

- **ID** : `AUDIT-FIBCPUGPU-005`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`
- **Lieu** : [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go#L1281-L1284), [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go#L1347-L1352)
- **Preuve** : `buildHybridChunks` (l. 1282) fixe `end: start + (termOffset+sz-1)*step`. Pour `stride 0..10 --step 3`, le dernier terme est `9 < 10`, donc `cr.chunk.end == cfg.End` (l. 1347) est faux pour tous les tronçons et le résumé JSON émet `last_bitlen: 0` et `last_sci: ""`.
- **Cause** : L'agrégateur compare la fin effective du tronçon (`lastTerm`) à la borne brute `cfg.End` au lieu d'identifier le dernier tronçon planifié ou `lastTerm = cfg.Start + ((cfg.End-cfg.Start)/step)*step`.
- **Remède** : Niveau `1` (correctif logique) + Niveau `3` (test unitaire) — Identifier le dernier tronçon par `cr.chunk.index == len(chunks)-1` (ou `lastTerm`) et ajouter un test mocké sur `stride 0..10 --step 3 --target hybrid`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-006` — Risque d'interblocage de tuyau SSH dans `uploadRemoteBytes`

- **ID** : `AUDIT-FIBCPUGPU-006`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`, `ARC-06`
- **Lieu** : [`internal/cli/colab_exec.go`](internal/cli/colab_exec.go#L1179-L1193)
- **Preuve** : `uploadRemoteBytes` exécute `writeAllAndClose(stream.Stdin, data)` (l. 1183) avant de lire `stream.Stdout` (l. 1185) puis `stream.Stderr` (l. 1190), alors que `runRemoteWorkerIPC` draine `Stderr` dans une goroutine dédiée.
- **Cause** : Écriture et drainage séquentiels sur les trois descripteurs d'un sous-processus SSH, exposés à la saturation du tampon de tuyau OS (`stdout`/`stderr`) durant un transfert volumineux.
- **Remède** : Niveau `1` (drainage concurrent) + Niveau `3` (test de régression) — Lancer le drainage de `Stdout` et `Stderr` dans des goroutines avant `writeAllAndClose`, puis joindre avant `stream.Wait()`, avec test unitaire injectant `> 128 Kio` sur `stderr` avant lecture de `stdin`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-007` — Faux zéro silencieux sur les sessions fuitées dans `countLeakedSessions`

- **ID** : `AUDIT-FIBCPUGPU-007`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`
- **Lieu** : [`internal/cli/colab_exec.go`](internal/cli/colab_exec.go#L369-L376)
- **Preuve** : Si `client.Sessions(ctx)` renvoie une erreur après le démontage (l. 373-376), `countLeakedSessions` retourne `0`, conduisant au champ JSON `"sessions_leaked": 0` malgré un état non vérifié.
- **Cause** : Écrasement silencieux de l'erreur réseau/CLI de `client.Sessions` dans une fonction retournant uniquement un `int`.
- **Remède** : Niveau `1` (contrat d'erreur) + Niveau `3` (test unitaire) — Retourner `(int, error)` depuis `countLeakedSessions`, remonter l'erreur d'infrastructure (`ExitInfra`) et avertir explicitement sur `stderr` lorsque la vérification de fuite échoue.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-008` — Lacunes de garde dans `check.ps1`, `build-cpu.ps1`, `check.sh` et `checkPowerShell51`

- **ID** : `AUDIT-FIBCPUGPU-008`
- **Sévérité** : `Moyenne`
- **Critère** : `HYG-03`, `HYG-02`, `ENG-HYB-06`
- **Lieu** : [`scripts/check.ps1`](scripts/check.ps1#L115-L121), [`scripts/check.ps1`](scripts/check.ps1#L176-L199), [`scripts/check.ps1`](scripts/check.ps1#L229-L235), [`scripts/build-cpu.ps1`](scripts/build-cpu.ps1#L96-L103), [`scripts/build-cpu.ps1`](scripts/build-cpu.ps1#L107-L132), [`internal/invariants_test.go`](internal/invariants_test.go#L499-L527)
- **Preuve** : (1) `check.ps1:119-121,229-235` saute `-race` si `gcc`/`clang` manque sans reporter `race detector: SKIPPED` dans le bloc `summary` (`PRE-13`) ; (2) `check.ps1:176-199` et `check.sh` ne vérifient que le plancher global `>= 90,0 %`, pas `internal/fibc >= 95,0 %` ; (3) `build-cpu.ps1:96-103` saute le contrôle `objdump` `0 zmm` si `objdump.exe` est absent et `-Test` (l. 107-132) ne lance que `3` suites sur `9` ; (4) `checkPowerShell51` (l. 499-527) ne vérifie ni `$ErrorActionPreference = 'Stop'` ni `-coverprofile` sans `=`.
- **Cause** : Contrôles optionnels tolérés en mode dégradé silencieux et absence de vérification dédiée de la règle `internal/fibc >= 95 %` dans les scripts de porte.
- **Remède** : Niveau `2` (scripts de porte + `checkPowerShell51`) + Niveau `3` (cas négatifs dans `TestInvariantCheckersRejectViolations`) — Exiger `-race` ou l'afficher en `summary`, ajouter le plancher `internal/fibc >= 95 %` dans `check.ps1`/`check.sh`, échouer si `objdump.exe` manque dans `build-cpu.ps1`, et compléter `checkPowerShell51`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-009` — Échec de `checkMonorepoIsolation` en worktree Windows sous WSL2 et code mort J4+

- **ID** : `AUDIT-FIBCPUGPU-009`
- **Sévérité** : `Moyenne`
- **Critère** : `ARC-01`, `ARC-08`, `HYG-11`, `TST-05`
- **Lieu** : [`internal/invariants_test.go`](internal/invariants_test.go#L219-L221), [`internal/invariants_test.go`](internal/invariants_test.go#L1017-L1070), [`scripts/check-wsl.sh`](scripts/check-wsl.sh#L98-L111)
- **Preuve** : (1) Dans `G8` (`check-wsl.sh`), `TestRepoInvariants/NoNeighborInternalImports` échoue en worktree Git Windows lu depuis WSL2 : `git status check failed: exit status 128 (fatal: not a git repository: .../C:/Github/Fibonacci/.git/worktrees/...)` ; le même test passe `12/12` sur le clone neuf WSL2 (`11,774 s`). (2) `internal/colab` existant en permanence, le `return nil` de la l. 1038 rend mortes les lignes `1041-1070` (branche `docs/audits/j3-dag.md` et dérogation `../scripts/test-consolidated.{ps1,sh}`), en contradiction directe avec [`scripts/check-wsl.sh`](scripts/check-wsl.sh#L104-L111).
- **Cause** : Mélange d'un contrôle AST pur (`checkNeighborImports`) avec un contrôle d'arbre de travail `git status` dépendant du format de `.git` et du jalon historique `J0-J5`.
- **Remède** : Niveau `1` (séparation contrôle AST vs état Git) + Niveau `2` (alignement `invariants_test.go` / `check-wsl.sh`) — Sortir `git status` du test unitaire `NoNeighborInternalImports` (ou gérer les worktrees Windows sous WSL2) et supprimer le code mort l. 1041-1070.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-010` — Absence de CI automatisée racine (`.github/`) (`PRE-06` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-010`
- **Sévérité** : `Moyenne`
- **Critère** : `HYG-11`
- **Lieu** : racine du monorepo (`../`, aucun dossier `.github/`)
- **Preuve** : Aucun fichier `.github/workflows/*.yml` présent à la racine du dépôt ; l'exécution des portes `G7`, `G8` et `G14` repose exclusivement sur les lancements locaux manuels.
- **Cause** : Absence d'un pipeline CI minimal à la racine du monorepo pour exécuter automatiquement les portes `0 CU` à chaque changement.
- **Remède** : Niveau `2` (CI racine) — Ajouter un workflow GitHub Actions racine `0 CU` exécutant lint, `go test -race`, invariants, build CPU C++20 (`0 zmm`) et fuzzing borné sur push/PR.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-011` — Absence d'annulation croisée local/Colab dans `executeHybridCalcPair` et `runHybridListPair`

- **ID** : `AUDIT-FIBCPUGPU-011`
- **Sévérité** : `Moyenne`
- **Critère** : `ENG-HYB-07`
- **Lieu** : [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go#L378-L418), [`internal/cli/hybrid_exec.go`](internal/cli/hybrid_exec.go#L582-L628)
- **Preuve** : Les deux goroutines partagent `monCtx` sans `context.WithCancel` dérivé ; le parent attend `<-localCh` puis `<-colabCh` (l. 415-416 et l. 627) sans interrompre le pair distant si le pair local échoue rapidement (et réciproquement).
- **Cause** : Absence de contexte d'annulation dédié à la paire concurrente et d'un `select` déclenchant l'annulation au premier échec.
- **Remède** : Niveau `1` (contexte dérivé avec annulation croisée) + Niveau `3` (test unitaire) — Dériver `pairCtx, cancelPair := context.WithCancel(monCtx)` et appeler `cancelPair()` dès que l'un des deux pairs renvoie `code != ExitOK`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-012` — Références orphelines (`PRE-16`) : 16 liens Markdown cassés et 41 renvois code vers `PRD.md`/`PLAN.md` supprimés

- **ID** : `AUDIT-FIBCPUGPU-012`
- **Sévérité** : `Moyenne`
- **Critère** : `DOC-05`, `PROTO-08`
- **Lieu** : [`README.md`](README.md#L109), [`CONTEXT.md`](CONTEXT.md#L4), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md#L6), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md#L87), [`dossiers/03-listes-contigues-et-streaming.md`](dossiers/03-listes-contigues-et-streaming.md#L345), [`dossiers/04-poc-architecture-et-contrats.md`](dossiers/04-poc-architecture-et-contrats.md#L124), [`dossiers/05-poc-cuda-3p64-et-dag.md`](dossiers/05-poc-cuda-3p64-et-dag.md#L3), [`dossiers/07-poc-colab-cpu-et-coexecution.md`](dossiers/07-poc-colab-cpu-et-coexecution.md#L3), [`dossiers/08-audit-algorithmes-fibcpu.md`](dossiers/08-audit-algorithmes-fibcpu.md#L3), [`dossiers/09-colab-gpu-et-orchestration-4-piliers.md`](dossiers/09-colab-gpu-et-orchestration-4-piliers.md#L5), [`contracts/cli_contract_test.go`](contracts/cli_contract_test.go#L622), [`internal/arch_test.go`](internal/arch_test.go#L14), [`internal/cli/dispatch.go`](internal/cli/dispatch.go#L24), [`engines/cuda/tests/test_full_vram_c0.cu`](engines/cuda/tests/test_full_vram_c0.cu#L151)
- **Preuve** : (1) Le scan des `19` fichiers Markdown de `FibCPUGPU/` relève `16` liens relatifs cassés dans `9` fichiers vers `PRD.md` et `PLAN.md` (supprimés dans `6d7b643 Purge PRD et Plan`), et `0` ancre `#L...` hors bornes. (2) `git grep -n -E 'PRD\.md|PLAN\.md|PRD §|PRD [0-9]' 68a56d4 -- FibCPUGPU/` relève **`84` lignes** : `43` lignes dans `11` fichiers `.md`, **`27` lignes dans `15` fichiers `.go`** (`26` mentions `PRD` — `21` commentaires + `5` chaînes `t.Fatalf` — plus `1` commentaire `PLAN.md` dans `internal/arch_test.go:14`), et **`14` commentaires C++/CUDA** (`7` `.hpp`, `6` `.cpp`, `1` `.cu`).
- **Cause** : Purge des fichiers `PRD.md` et `PLAN.md` dans `6d7b643` sans nettoyage des liens Markdown ni des renvois dans le code, en l'absence d'un vérificateur de liens/références dans `TestRepoInvariants`.
- **Remède** : Niveau `2` (vérificateur de liens Markdown et références mortes dans `TestRepoInvariants`) + Niveau `4` (remplacement des renvois `PRD`/`PLAN` par [`CONTEXT.md`](CONTEXT.md), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) et [`contracts/feature_map.md`](contracts/feature_map.md)).
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-013` — `doctor` rapporte `OK: true` avec un libellé `J0` obsolète quand les workers natifs manquent

- **ID** : `AUDIT-FIBCPUGPU-013`
- **Sévérité** : `Mineure`
- **Critère** : `ENG-ALL-01`, `DOC-04`
- **Lieu** : [`internal/cli/cmd_doctor.go`](internal/cli/cmd_doctor.go#L86-L93), [`internal/cli/cmd_doctor.go`](internal/cli/cmd_doctor.go#L119-L127)
- **Preuve** : `buildDoctorReport` fixe `cpuDetail = "pending T04 native CPU build (not required in J0)"` (l. 86), `cudaDetail = "pending T07 CUDA build (not required in J0)"` (l. 90), force `OK: true` sur `worker_cpu` et `worker_cuda` (l. 120-121) et n'inclut pas `workers.CPUOK` dans `overallOK` (l. 127).
- **Cause** : Reliquat de l'étape initiale `J0` (avant implémentation des workers natifs) non mis à jour lors des jalons `J1`–`J5`.
- **Remède** : Niveau `1` (correctif dans `buildDoctorReport`) + Niveau `3` (test unitaire `cmd_doctor_test.go` avec `CPUOK=false`) — Refléter `OK: workers.CPUOK` (inclus dans `overallOK`) et `OK: workers.CUDAOK` avec des messages d'installation actuels.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-014` — Coquille `PRIMES[0].r1 = R1_P2` et `124` avertissements `nvcc warning #550-D` (dont `9` dans `remote-build`)

- **ID** : `AUDIT-FIBCPUGPU-014`
- **Sévérité** : `Mineure`
- **Critère** : `ENG-HYB-03`, `HYG-04`, `ENG-HYB-01`
- **Lieu** : [`engines/common/primes_3p64.hpp`](engines/common/primes_3p64.hpp#L213), [`engines/common/carry_2pass.hpp`](engines/common/carry_2pass.hpp#L62-L74), [`engines/common/mul_sub.hpp`](engines/common/mul_sub.hpp#L852), [`engines/cuda/Makefile`](engines/cuda/Makefile#L16-L19)
- **Preuve** : (1) `PRIMES[0]` (`P1` Goldilocks) initialise `.r1 = R1_P2` (inutilisé, incohérent avec `ninv = 0ULL` et `r2 = 0ULL`). (2) Dans `G8`, `make -C engines/cuda remote-build` émet **9 avertissements `nvcc warning #550-D`** (`4× carry_2pass.hpp(66): variable "s0_hi32" was set but never used`, `5× mul_sub.hpp(852): variable "prev_k" was set but never used`), et l'ensemble de `G8` totalise **124 avertissements `#550-D`**.
- **Cause** : Code mort résiduel dans deux en-têtes communs combiné à `NVCC_FLAGS` (l. 18) qui passe `-Werror` uniquement à l'hôte (`-Xcompiler -Wall,-Wextra,-Werror`) sans promouvoir les diagnostics `cudafe++` en erreurs (`-Werror all-warnings` / `--diag-error 550`).
- **Remède** : Niveau `2` (`--diag-error 550` ou `-Werror all-warnings` dans [`engines/cuda/Makefile`](engines/cuda/Makefile#L16-L19)) + Niveau `1` (nettoyage de `PRIMES[0].r1 = 0ULL`, suppression de `s01`/`s0_hi32` dans `carry_2pass.hpp` et `prev_k` dans `mul_sub.hpp`).
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-015` — Erreur `os.Chmod` ignorée, revue des exclusions `.golangci.yml` et absence de test `NumGoroutine` natif

- **ID** : `AUDIT-FIBCPUGPU-015`
- **Sévérité** : `Mineure`
- **Critère** : `HYG-04`, `ENG-ALL-04`
- **Lieu** : [`internal/bench/profile.go`](internal/bench/profile.go#L210), [`.golangci.yml`](.golangci.yml#L75-L84), [`.golangci.yml`](.golangci.yml#L101-L109)
- **Preuve** : (1) `SaveJSONAtomic` ignore l'erreur de `_ = os.Chmod(tmpPath, 0o600)` (l. 210 ; `os.CreateTemp` applique déjà `0600` sur POSIX). (2) Revue exhaustive de `.golangci.yml` : `gosec` exclut `G104` (doublon `errcheck`) et `G115` (exclusion globale des conversions entières non bornées, à resserrer) ; `gocritic` désactive `whyNoLint` (couvert par `nolintlint` + `NoUnjustifiedNolint`), `wrapperFunc` et `hugeParam` ; `_test.go` exclut `gocyclo`, `gocognit`, `funlen`, `gosec`, `unparam`, `noctx`. (3) `0` occurrence de `NumGoroutine` dans la suite de tests native (la sonde d'audit externe sous `-race` dans le clone temporaire mesure `before=2, after=2, delta=0`).
- **Cause** : Ignorance défensive d'erreur `os.Chmod` héritée de la portabilité Windows, exclusion `gosec` `G115` trop large au niveau global, et absence d'un test de non-fuite de goroutines dans `internal/cli/`.
- **Remède** : Niveau `2` (restreindre l'exclusion `G115` aux paquets numériques vérifiés ou traiter les conversions) + Niveau `3` (vérifier `os.Chmod` et ajouter `TestNoGoroutineLeak` dans `internal/cli/`).
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-016` — Dérive des invariants mécanisés inter-dépôts (`PRE-07` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-016`
- **Sévérité** : `Mineure`
- **Critère** : `ARC-08`
- **Lieu** : [`internal/invariants_test.go`](internal/invariants_test.go#L499-L527), [`../FibGPU/internal/invariants_test.go`](../FibGPU/internal/invariants_test.go), [`../cockpit/internal/invariants_test.go`](../cockpit/internal/invariants_test.go)
- **Preuve** : `FibCPUGPU` exécute `12` sous-tests incluant `Set-StrictMode` dans `checkPowerShell51` et `*ast.BinaryExpr` + `"sh -c"` dans `checkNoShellInjection`, alors que `FibGPU` ne contrôle ni `Set-StrictMode` ni `NoShellInjection`, et `cockpit` ne détecte ni `*ast.BinaryExpr` ni `"sh -c"`.
- **Cause** : Duplication indépendante des suites `invariants_test.go` imposée par l'isolation boîte noire entre sous-projets, sans synchronisation systématique lors des durcissements.
- **Remède** : Niveau `2` (alignement des vérificateurs `check*`) — Porter les règles les plus strictes (incluant les correctifs `AUDIT-FIBCPUGPU-002` et `-008`) sur tous les modules Go du monorepo.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-017` — Divergence de politique de lien CUDA statique vs dynamique (`PRE-14` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-017`
- **Sévérité** : `Mineure`
- **Critère** : `ENG-HYB-03`
- **Lieu** : [`engines/cuda/Makefile`](engines/cuda/Makefile#L49), [`scripts/build-cuda-wsl.sh`](scripts/build-cuda-wsl.sh#L21)
- **Preuve** : `FibCPUGPU` compile avec `--cudart static` et échoue si `ldd` détecte `libcudart.so|libcufft.so|libgmp.so|libzstd.so` (`ldd build/fibcpugpu-cuda` ne montre que `libstdc++`, `libm`, `libgcc_s`, `libc`), alors que `FibGPU` lie dynamiquement `-lcufft -lzstd`.
- **Cause** : Architecture distincte entre les deux moteurs (NTT 3×64b autonome sans cuFFT dans `FibCPUGPU` contre cuFFT dans `FibGPU`) non formalisée comme décision comparative explicite au niveau monorepo.
- **Remède** : Niveau `4` (ADR / documentation d'architecture globale) — Documenter la différence intentionnelle de politique de liaison entre `FibCPUGPU` et `FibGPU`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-018` — Dérive de version `go.mod` et absence de garde `GOTOOLCHAIN` dans `scripts/check.sh` (`PRE-15` confirmé)

- **ID** : `AUDIT-FIBCPUGPU-018`
- **Sévérité** : `Mineure`
- **Critère** : `HYG-10`, `HYG-03`
- **Lieu** : [`go.mod`](go.mod#L3), [`scripts/check.sh`](scripts/check.sh#L15-L54)
- **Preuve** : [`go.mod`](go.mod#L3) déclare `go 1.26` contre `go 1.26.0` dans [`../cockpit/go.mod`](../cockpit/go.mod) et `go 1.26.1` dans [`../FibCPU/go.mod`](../FibCPU/go.mod). De plus, `ensure_go_toolchain` dans [`scripts/check.sh`](scripts/check.sh#L15-L54) vérifie seulement `minor >= 26` sans l'étape `Step 0b` (`GOTOOLCHAIN=go1.27.5` / `GO-2026-7038`) appliquée dans [`scripts/check.ps1`](scripts/check.ps1).
- **Cause** : Mise à jour asynchrone des directives `go` entre modules et portage partiel du garde-fou `GOTOOLCHAIN` de Windows vers POSIX/WSL2.
- **Remède** : Niveau `2` (alignement `checkGoMod` + `scripts/check.sh`) — Uniformiser la directive `go` dans le monorepo et porter la borne minimale de toolchain de `check.ps1` dans `check.sh`.
- **Statut** : `Ouvert`

### `AUDIT-FIBCPUGPU-019` — Absence de fichier `LICENSE` propre à `FibCPUGPU/`

- **ID** : `AUDIT-FIBCPUGPU-019`
- **Sévérité** : `Mineure`
- **Critère** : `HYG-09`
- **Lieu** : `FibCPUGPU/` (couvert par [`../LICENSE`](../LICENSE) et [`../NOTICE`](../NOTICE))
- **Preuve** : Aucun fichier `FibCPUGPU/LICENSE` n'existe ; la licence Apache 2.0 est portée uniquement à la racine du monorepo.
- **Cause** : Convention monorepo centralisant la licence à la racine (contrairement à `FibCPU/LICENSE`, nécessité par son `Dockerfile` autonome).
- **Remède** : Niveau `4` (gouvernance dépôt) — Conserver la licence racine en monorepo ou ajouter un fichier `FibCPUGPU/LICENSE` si le module est extrait ou empaqueté séparément.
- **Statut** : `Ouvert`
