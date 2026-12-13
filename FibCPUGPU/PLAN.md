# PLAN — `FibCPUGPU` : plan d'implémentation opérationnel (`J0`–`J5`, `T01`–`T19`, `0 CU` local par défaut)

Version `1.1` · 2026-12-13 · Régime **Production** · Source normative : [`PRD.md`](PRD.md) **v1.3** et dossiers [`01`](dossiers/01-infrastructure-et-baselines.md)–[`09`](dossiers/09-colab-gpu-et-orchestration-4-piliers.md) · [`AGENTS.md`](../AGENTS.md) · [`analyse-comparative-et-decision.md`](../architecture/analyse-comparative-et-decision.md).

---

## 1. En-tête normatif, *Definition of Done* et prérequis d'environnement

Ce plan traduit l'intégralité de [`PRD.md`](PRD.md) **v1.3** (`52` décisions `/grill-me` closes, `32` parcours `FM-01`–`FM-32`, `19` tickets atomiques `T01`–`T19`, `6` jalons `J0`–`J5`) en séquence exécutable TDD sans option ouverte.

1. **Exécution TDD stricte tâche par tâche (`writing-plans`)** : chaque ticket suit la boucle *Rouge → Vert → Refactor* sur des tests nommés et des assertions épinglées. Aucun ticket n'est clos sans commande exécutée, code retour observé et preuve archivée (**`IA-R1`**).
2. **Exercice du binaire compilé réel (`IA-R2`)** : les parcours `FM-01`–`FM-32` (`contracts/feature_map.md`) et le skill persistant `.agents/skills/fibcpugpu-verify/SKILL.md` s'exécutent exclusivement sur `build/fibcpugpu(.exe)` compilé — zéro `go run` dans `contracts/` (`NoGoRunInContracts`).
3. **Séparation *Builder ≠ Grader* (`IA-R3`)** : chaque jalon (`J0`–`J5`), chaque moteur natif et chaque dossier `docs/audits/` reçoit une revue indépendante en contexte vierge sur oracles déterministes externes (`FibCPU`, `FibGPU`, `GMP mpn_sqr`, Binet 120–250 déc., `FastDoublingModPairUint64`).
4. **Discipline *Correction → Check* (`IA-R5`)** : toute erreur capturée devient un test unitaire ou un invariant mécanisé (`internal/invariants_test.go`) prouvé rouge → vert. **Zéro** `//nolint`, `@ts-ignore`, `@ts-expect-error`, `eslint-disable`, `nosec` ni commentaire-alibi. `CONTEXT.md` reste borné à un index minimal par jalon (`<= 120` lignes).
5. **Hygiène Git & *Conventional Commits*** : **`1` ticket = `1` commit atomique** au format `<type>(<scope>): <desc> (TNN)` (messages de commit, code et diagnostics CLI en anglais ; prose des documents en français canadien concis, UTF-8 sans BOM, LF strict `CR = 0`, unités IEC `Kio`/`Mio`/`Gio`/`Kibits` et SI `Ko`/`Mo`/`Go`). Interdiction absolue de `--no-verify`, `force push`, `reset --hard` ou création de `../.agents/skills.json`.
6. **Garantie `0 CU` par défaut (`SEC-CU-01`) et verrouillage des *One-Way Doors* (`IA-R4`)** :
   - **Phasage obligatoire** : **`J0`–`J4` (`T01`–`T15`) s'exécutent intégralement à `0 CU` local** sans aucun code Colab dans `FibCPUGPU/` (`ZeroColabAndZeroCU`). L'entrée en **`J5` (`T16`–`T19`, 4 piliers `--target colab|hybrid`) exige un feu vert humain explicite post-`GATE-J4`** ; les smoke gates live `T19` (`<= 0,01 CU` CPU, `<= 0,15 CU` GPU `t4`/`l4` ou `<= 0,75 CU` opt-in `--a100`) exigent un second feu vert avant tout appel réseau.
   - **Isolation monorepo (`MonorepoIsolation`)** : sur `J0`–`J3`, zéro écriture hors `FibCPUGPU/`. Sur `J4`, seules les extensions chirurgicales `tests/` (`T14`) et `cockpit/` (`T15`) listées en § 3 sont autorisées. Sur `J5`, `tests/` demeure strictement intact (`ErrColabForbidden` permanent).
   - **Contrats gelés dès `J0`/`J1`** : `"FIBC"`/`"FIBS"`/`"FIBM"` v1, IPC JSONL `protocol_version = 3` (`<= 2 048 o`/ligne + canal interne `--ipc-out`), CLI `{0, 2, 3, 4, 5}`, JSON `schema_version = 1`, `39` `FORBIDDEN_PRIMES`, digest 3-hash.

### 1.1 *Definition of Done* transversale par ticket (`T01`–`T19`)

Un ticket `TNN` n'est réputé **terminé** que si les 7 conditions suivantes sont toutes vérifiées sur l'artefact réel :

1. **Boucle TDD rouge → vert** : chaque nouveau comportement ou correctif dispose d'un test nommé ayant échoué avant implémentation puis réussi après (`IA-R1`, `IA-R5`).
2. **Portes qualité Windows + WSL2 vertes** : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` et `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check'` (`+ ./scripts/check-wsl.sh` dès `T04`) passent avec `0` erreur de compilation, `0` alerte `golangci-lint`, `0` CVE `govulncheck`, `-race -shuffle=on -count=1` et couverture Go **`>= 90,0 %`**.
3. **Invariants & DAG intacts** : `TestArchitectureLayering` (bijection exacte croissante `T01 → T13` `10/11` → `T16` `11/12`) et `TestRepoInvariants` (`11/11` sur `J0`–`J4`, `12/12` sur `J5`) sont verts sans `t.Skip`.
4. **Hygiène binaire natif (dès `T04`/`T07`)** : `-Wall -Wextra -Werror`, `0` registre `zmm` (`objdump`), `0` spill PTX (`check-ptxas-spill`), `0` dépendance dynamique `libcudart.so`/`libcufft.so`/`libgmp.so`/`libzstd.so` (`ldd`).
5. **Parcours `FM-*` sur binaire compilé (`IA-R2`)** : tous les `FM-*` rattachés au ticket passent sur `build/fibcpugpu(.exe)` (`0` `go run`).
6. **Isolation `git status` & fins de lignes LF** : seuls les fichiers listés en *Create*/*Modify* du ticket sont touchés (`git status --short`), encodage UTF-8 sans BOM et LF strict (`git ls-files --eol` → `i/lf w/lf`).
7. **Budget `0 CU` & commit atomique** : `0 CU` consommé sur `T01`–`T18` (et `T19` hors smoke gates opt-in approuvés `IA-R4`), livré en `1` commit `<type>(<scope>): <desc> (TNN)`.

### 1.2 Prérequis d'environnement, toolchain vérifiée et pré-vol (lecture seule)

Inventaire réel vérifié sur l'hôte de développement (`0 CU`) et prérequis d'exécution avant d'engager `J0`/`J1`/`J4`/`J5` :

| Environnement | Outils requis & versions vérifiées sur cet hôte | Notes d'environnement & installation |
|---|---|---|
| **Windows 11 (`x86_64`)** | `go 1.27.4` (`>= 1.26`), WinLibs MinGW-w64 **`g++ 16.2.0`** + `gcc` + `mingw32-make` (pas de `make.exe`), `node`/`npm` + Playwright (`T15`/`T19`), `git` (`core.autocrlf=true` système), `powershell 5.1`. | `g++ 16.2.0` applique `-Werror` plus strictement que `13.3.0` ; `zstd.exe` absent du `PATH` (installer via `winget install facebook.zstd` ou utiliser le repli `wsl.exe -e` § 4.1 contrat 6) ; `libgmp` absent sous MinGW (`-lgmp` exécuté en WSL seul) ; `.gitattributes` créé en premier en `T01` neutralise `core.autocrlf=true`. |
| **WSL2 `Ubuntu 24.04.5`** | `/usr/bin/go 1.22.2` système (insuffisant pour `go 1.26` → résolu vers `go 1.27.4` via `ensure_go_toolchain`), `g++ 13.3.0`, `libgmp-dev 2:6.3.0` (tests de parité seuls), **`nvcc 13.0.88`** sous `/usr/local/cuda-13.0/bin` (hors `PATH` non-login), pilote `595.79` (`RTX 5080 Laptop 16 303 Mio`), `python3`, `zstd v1.5.6` et `colab` CLI (`J5`) sous `~/.local/bin/` (hors `PATH` non-login). | Préfixer `PATH="/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:${PATH}"` dans `build-cuda-wsl.sh` et `check-wsl.sh` ; installer `sudo apt install zstd` (recommandé) ou résoudre `HOME` via `wsl.exe -e printenv HOME` (§ 4.1 contrats 6 et 11) ; `golangci-lint@v2.15.0` et `govulncheck@v1.7.0` toujours lancés via `go run` depuis `scripts/tools.env` (jamais `$GOPATH/bin`, qui contient des versions obsolètes `v2.13.2`/`v1.64.8`/`v1.5.0`) ; `govulncheck` requiert un accès HTTPS vers `https://vuln.go.dev` ; `benchstat` (`golang.org/x/perf/cmd/benchstat`, optionnel `T13`). |

**Commande de pré-vol (lecture seule, `0 CU`)** à exécuter avant `T01` puis avant `T04`/`T07`/`T15` :
- Windows (PS 5.1) : `go version; g++ --version | Select-Object -First 1; node --version; npm --version; git config --show-origin core.autocrlf`
- WSL2 : `wsl -e bash -lc 'g++ --version | head -n 1; dpkg -s libgmp-dev | grep Version; PATH="/usr/local/cuda-13.0/bin:$PATH" nvcc --version | tail -n 1; nvidia-smi --query-gpu=name,driver_version,memory.total --format=csv,noheader; ls -1 ~/.local/bin/zstd ~/.local/bin/colab 2>/dev/null || true'`

---

## 2. Contraintes globales et 5 *Review Focus* prioritaires

### 2.1 Constantes d'ingénierie et garde-fous non négociables (`PRD.md` v1.3)

| Domaine | Contrainte normative épinglée | Vérification mécanique |
|---|---|---|
| **DAG Go `0-dep`** | `go 1.26`, `0 require`, `0 go.sum`. Bijection inverse exacte croissante (`T01` → `T13` **`10` paquets / `11` arêtes / `4` feuilles pures** → `T16` **`11` / `12` / `5`** via l'unique feuille `internal/colab`, arête `internal/cli → internal/colab`), sans `doc.go` vides ni blank imports. | `TestArchitectureLayering` (`internal/arch_test.go` via `go list -f`), `ZeroThirdPartyDeps` |
| **Compilation C++20 CPU** | WSL2 (`g++ 13.3.0`) & Windows MinGW-w64 (`g++ 16.2.0` via `scripts/build-cpu.ps1`, liaison statique `-static -static-libgcc -static-libstdc++ -Wl,-Bstatic -lpthread`, gardes `#ifdef _WIN32` réservant le spill `O_DIRECT` à Linux/WSL) : `-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread -Wall -Wextra -Werror`. **Zéro `-msha`**, **zéro `-mavx512*`** ; `SHA-NI` sous garde CPUID `__builtin_cpu_supports("sha")` ; **`0` `libgmp.so`/`libzstd.so`** sur les binaires de production (`-lgmp` strictement réservé aux tests WSL). | `scripts/check-wsl.sh`, `scripts/build-cpu.ps1`, `objdump` (`0` `zmm`), `ldd` |
| **Compilation CUDA `13.0`** | `nvcc 13.0.88 -std=c++20 -O3 --cudart static` (`sm_75;80;89;90;120 + compute_90`, `PATH` préfixé `/usr/local/cuda-13.0/bin`), **`0` spill PTX** (`--ptxas-options=-v`), zéro `libcudart.so` / `libcufft.so` / `libgmp.so` / `libzstd.so`. Cible `remote-build` (`-arch=native`, portable `CUDA 12.x/13.x`) en `T17`. | `make -C engines/cuda check-ptxas-spill`, `ldd` |
| **PowerShell 5.1** | `FibCPUGPU/scripts/{check.ps1,build-cpu.ps1}` et `scripts/test-consolidated.ps1` : **ASCII 7 bits pur, LF strict**, `Set-StrictMode -Version Latest`, zéro `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8`. | `PowerShell51Rules` (`internal/invariants_test.go`) |
| **Frontend `AGENTS.md`** | Black Dark Blueprint (`@layer reset, tokens, base, layout, components, views, utilities`), WCAG AA `>= 4.5:1` / 1.4.11 `>= 3.0:1` / AAA `high-contrast`, **`0` prop `style={{...}}`**, hors ligne strict, `target: ES2023`, `0` `@ts-ignore`/`eslint-disable`. | Vitest, Playwright, contrôle statique `cockpit/` |
| **Sécurité & `0 CU`** | `NoShellInjection` (`SEC-EXEC-01` : zéro `bash -lc`/`sh -c`/`cmd /c`/`powershell -Command`, invocation directe `wsl.exe -e`), **`11` invariants (`J0`–`J4`, `ZeroColabAndZeroCU`) → `12` invariants (`J5`, `TestZeroCULocalPaths` top-level + `NoColabTPU` dans `TestRepoInvariants`)**, `ErrColabForbidden` (`tests/`), `SkillsHygiene` (absence `../.agents/skills.json`), `NoNeighborInternalImports`, `NoBase10Residuals`. | `TestRepoInvariants` (`11 → 12` invariants), `cockpit/internal/invariants_test.go` |
| **Math & mémoire** | Triplet $p_1 = 2^{64}-2^{32}+1$ (Goldilocks), $p_2 = 2^{64}-2^{40}+1$ (`P2_NINV = 0xfffffeffffffffff`), $p_3 = 2^{64}-241\cdot 2^{32}+1$ (`P3_NINV = 0xffffff0effffffff`) ; Garner 192b (`33,68` b @ `5·2^28`, **`32,42` b** @ `3·2^30` `250B`, **`31,42` b** @ `3·2^31` `500B`, `28,09` b @ `15·2^32`) ; `39` `FORBIDDEN_PRIMES` ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`, $\le 1{,}60 \times 10^{-72}$ jusqu'à `10B`) ; $a^2 \parallel c^2$ borné à `[512, 8 192)` limbes sur `> 16` cœurs et désactivé sinon `[PROJETÉ]` ; `MemAvailable >= 33 Gio → "ram"` (`28,80 Gio`), `[23, 33) → "spill-odirect"` (`20,72 Gio`, plafond `<= 21,0 Gio`, `Δ Cached <= 32 Mio`, `posix_fallocate`), `< 23 → exit 4` ; `V_budget = min(0,92·free, free - 1 Gio)` (6 sous-paliers sous overhead CUDA uniforme `0,60 Gio` : `C(ii-b) = 12,62 Gio` `>= 13,0`, `C(i) = 10,60 Gio` `[11,0, 13,0)`, `C(iii)` si `V_budget < required_in_vram(N)`). | `test_common_arith`, `test_ntt_3p64`, `sysinfo_test.go`, `oracle_test.go` |
| **Qualité Go** | Couverture Go **`>= 90,0 %`**, `-race -shuffle=on -count=1`, invocation obligatoire `go run $(GOLANGCI_LINT)` (`v2.15.0`, `0` alerte) et `go run $(GOVULNCHECK)` (`v1.7.0`, `0` CVE) depuis `scripts/tools.env` (jamais le `PATH`), `ensure_go_toolchain` (`1.26+` en WSL2), tolérance `2>&-` et `EPIPE → exit 4`. | `scripts/check.ps1`, `scripts/check.sh` |

### 2.2 Les 5 *Review Focus* prioritaires (modes de défaillance implicites)

Chaque revue *Builder ≠ Grader* (`IA-R3`) cible explicitement ces cinq classes de défauts silencieux :

1. **Arithmétique `p2`/`p3 > 2^63` (`c_128` Montgomery), CRT 192b (`250B`/`500B`) et piège `F(94)` / offsets Binet `pwrite`** (`T04`, `T08`, `T11`, `T17`) : `T + m·p_j` franchit $2^{128}$ d'un bit (`c_128 ∈ {0, 1}`) sur limbes saturés ; $2L(125\text{B}) = 2\,711\,882\,476 > 5\cdot 2^{29}$ impose $3\cdot 2^{30}$ (`250B`) et $3\cdot 2^{31}$ (`500B`) ; `F(94)` déborde `uint64` ; un décalage de `±1` bit sur Binet décale tous les offsets `pwrite`. *Épinglé par* : `test_common_arith`, `test_ntt_3p64` (motif saturé `0xffffffffffffffff × L` vs `GMP mpn_sqr`), `TestDAGPlanner5SuitesAndBigInt` (`L(93)` en 2 limbes, validation `COMMIT_ITEM.bitlen` avant `pwrite`), `TestFullVramC0And250B500B`.
2. **Pipeline 3 étages / `O_DIRECT` + `posix_fallocate` + `ftruncate` + `SHA-256` pré-padding & `EPIPE`/`2>&-`/`exit 5`** (`T01`, `T03`, `T06`, `T09`, `T12`) : écrasement de slot pinné `256 Mio` sans `cudaEventSynchronize`, omission de `posix_fallocate` (chute `5,24 → 3,39 Go/s`), inclusion du bourrage `4 Kio` dans le `SHA-256` ou oubli de `ftruncate`, fuite `.tmp`/`.spill` sur `SIGINT`/`--timeout`/`EPIPE`. *Épinglé par* : `TestClosedStderrAndEPIPE`, `TestTimeoutAndSIGINTCleanupExit5` (`T03`/`T09`), `test_pipeline_spill` (`Δ Cached <= 32 Mio`), `TestFIBSAndFIBMRoundTripCorruptionAndGuards`.
3. **`"FIBS"` v1 `delta_exp10` post-arrondi (`n = 86 974 243 384`), `__noinline__ tiebreak_bf512` (`0` spill PTX) et aliasing `TransformCache REV-14` / `BumpArena`** (`T04`–`T07`) : un rollover d'arrondi (`9.999999758...e+18176541886 → 1.000000e+18176541887`) désynchronise `delta_exp10_mask` s'il est dérivé de `cur_e10` au lieu de `e_out` ; l'inlining de `BF<8>` détruit le débit CUDA de `3×–5×` ; `BumpArena < 32n + 4096` déborde en Toom-3 multi-niveaux ; une clé cache sans `(domain_tag, prime_id, delta_or_node_id, ntt_len)` corrompt silencieusement `stride`/DAG. *Épinglé par* : `TestCudaPtxasZeroSpill`, `TestSciStreamBinet100BAndForcedBF512`, `TestFIBSAndFIBMRoundTripCorruptionAndGuards` (bloc enjambant `86 974 243 384` à `P=7`), `test_stride_cache` (`-fsanitize=thread`, `std::span<const uint64_t>`), `test_mul_sub_gmp`.
4. **Sérialisation VRAM `FibCPUGPUCUDA` et verrous `TierUltra` dans `tests/` & `cockpit/`** (`T14`, `T15`) : omettre `runner.FibCPUGPUCUDA` dans `isCUDATarget` (`cudaMu`) ou `ShouldRunTargetsSerially`/`hasCUDA` lance `fibgpu:cuda-*` et `fibcpugpu:cuda` en parallèle sur `15,92 Gio` → OOM aléatoire ; omettre `TierUltra` dans `preflight/grammar.go:ValidateTier` ou `adapters/suites/adapter.go:RequiresHeavyLocks` casse le verrouillage ; ajouter un `ErrorCode`/`ErrorActionID` brise l'invariant `22`/`16` de `cockpit/internal/config/config_test.go`. *Épinglé par* : `TestTargetRegistryInvariants`, `TestSchedulerSerializesFibCPUGPUCUDA`, `TestPreflightTierUltraAndFibCPUGPU`, `cockpit/internal/config/config_test.go`.
5. **Orphelins Colab `[?]`, `SIGILL` Xeon, fallback silencieux `A100`, RAM `T4` `12 Gio`, coupe-circuit mur `--max-cu`, `SEC-EXEC-01`/`EXT-02.4` et `HTTP 503` mixte** (`T16`–`T19`) : `stop --all` seul ignore `[?]` ; `colab new --gpu` non normalisé en majuscules bascule silencieusement sur `A100` (`13,10 CU/h`) ; `T4` standard (`12 Gio`) OOM dès `N > 10B` ; le grand livre `colab usage` consolide avec retard ; `colab sessions` sans ADC retourne `exit 0` (`EXT-02.4`) ; la concurrence mixte `1 GPU + K CPU` peut déclencher `HTTP 503`. *Épinglé par* : `TestBuildColabArgsAndNoShellRunner`, `TestSessionAndClusterGuardWithoutCancel`, `TestStopAllOrphansAndEnsureBinaryDeployed`, `TestBudgetPreflightAndWallClockBreaker`, `TestColabStaticRejectionsExit2`, `objdump` (`0` `zmm`), `FM-27`–`FM-32`.

---

## 3. Arborescence canonique unifiée (`File Map`) et graphe de dépendances (`J0`–`J5`)

### 3.1 Carte canonique des fichiers (`FibCPUGPU/`, `tests/`, `cockpit/`)

Toute divergence de nommage est résolue ci-dessous de façon unique et définitive :

- **Racine `FibCPUGPU/`, documentation et contrats** :
  - `FibCPUGPU/{go.mod,Makefile,.golangci.yml,.gitignore,.gitattributes,CONTEXT.md}` (`T01`)
  - `FibCPUGPU/{PRD.md,PLAN.md,README.md,ANALYSE_SOLUTIONS_CANDIDATES.md,dossiers/01..09}` *(existant ; `README.md` mis à jour en chiffres 100 % mesurés en `T15`)*
  - `FibCPUGPU/docs/adr/0001-architecture.md` (*Proposed* `T01` → *Accepted* `T15`)
  - `FibCPUGPU/docs/audits/{j1-stream.md,j2-cuda-100b.md,j3-dag.md,j5-colab-4pillars.md}` (`T07`, `T10`, `T13`, `T19`)
  - `FibCPUGPU/.agents/skills/fibcpugpu-verify/SKILL.md` (`T01`, étendu `T19`)
  - `FibCPUGPU/contracts/{feature_map.md,cli_contract_test.go,fib_0.fibc,fib_1.fibc,fib_2.fibc,fib_10.fibc,fib_93.fibc,fib_94.fibc}` (`T01` — les `6` vecteurs dorés copiés dès `T01` pour activer `11/11` invariants sans skip)
- **Orchestrateur Go `0-dep` (`10/11` atteint en `T13` → `11/12` en `T16`, zéro `doc.go` vide artificiel)** :
  - `FibCPUGPU/cmd/fibcpugpu/main.go` (`T01`)
  - `FibCPUGPU/internal/{arch_test.go,invariants_test.go}` (`T01`, `allowedImports` étendu par ticket `T02`→`T03`→`T11`→`T13`→`T16` ; `invariants_test.go` `11 → 12` en `T16`)
  - `FibCPUGPU/internal/dag/{doc.go,planner.go,liveness.go,plan_wire.go,offsets.go,dag_test.go}` (`T11`)
  - `FibCPUGPU/internal/fibc/{doc.go,fibc.go,fibs.go,fibm.go,sci.go,zstd.go,fibc_test.go}` (`T02`)
  - `FibCPUGPU/internal/oracle/{doc.go,primes.go,modfib.go,binet.go,digest.go,oracle_test.go}` (`T02` — **`digest.go` vit ici**, zéro `internal/fibc/digest.go`)
  - `FibCPUGPU/internal/sysinfo/{doc.go,probe.go,probe_windows.go,probe_unix.go,disk_guard.go,workers.go,sysinfo_test.go}` (`T03`)
  - `FibCPUGPU/internal/protocol/{doc.go,messages.go,session.go,atomic_commit.go,protocol_test.go}` (`T03`, champs `omitempty` `T04`–`T06`)
  - `FibCPUGPU/internal/bench/{doc.go,runner.go,stats.go,calibrate.go,profile.go,bench_test.go}` (`T13`)
  - `FibCPUGPU/internal/cli/{parse.go,args.go,dispatch.go,output.go,signals.go,exec_worker.go,cmd_calc.go,cmd_list.go,cmd_range.go,cmd_stride.go,cmd_stream.go,cmd_verify.go,cmd_bench.go,cmd_doctor.go,cli_test.go,cmd_stream_test.go}` (`T01`–`T13`) + `J5` : `FibCPUGPU/internal/cli/{cmd_colab.go,colab_exec.go,hybrid_exec.go,cmd_colab_test.go,colab_exec_test.go,hybrid_exec_test.go}` (`T18`)
  - `FibCPUGPU/internal/colab/{doc.go,errors.go,parse.go,runner.go,guard.go,budget.go,deploy.go,export.go,doctor.go,colab_test.go,guard_test.go,deploy_test.go,export_test.go,doctor_test.go,budget_test.go}` *(créé uniquement en `J5` `T16`)*
- **Socle natif C++20 partagé (`18` en-têtes `FibCPUGPU/engines/common/*.hpp`)** :
  - `T04` (`10`) : `primes_3p64.hpp`, `garner_192.hpp`, `carry_2pass.hpp`, `mul_sub.hpp`, `parallel_steal.hpp`, `bump_arena.hpp`, `l1_tiled.hpp`, `fibc_io.hpp`, `protocol_jsonl.hpp`, `sha256_cpuid.hpp`
  - `T05` (`2`) : `transform_cache.hpp`, `ntt_cpu_3p64.hpp` *(créé dès `T05` pour éliminer tout contournement avant `T09`)*
  - `T06` (`4`) : `pow10_inv_tbl.hpp`, `sci_stream.hpp`, `digest_3hash.hpp`, `stream_formats.hpp`
  - `T09` (`1`) : `odirect_spill.hpp`
  - `T11` (`1`) : `dag_executor.hpp`
- **Moteur CPU C++20 (`FibCPUGPU/engines/cpu/`)** :
  - `Makefile` (`T04`), `src/{main.cpp,takahashi_cpu.cpp,range_l1tiled.cpp}` (`T04`), `src/stride_qdelta.cpp` (`T05`), `src/stream_cpu.cpp` (`T06`), `src/calc_c2_ntt.cpp` (`T09`)
  - `tests/{test_common_arith.cpp,test_mul_sub_gmp.cpp,test_l1tiled_range.cpp,test_protocol_cpu.cpp}` (`T04`), `tests/test_stride_cache.cpp` (`T05`), `tests/{test_sci_stream.cpp,test_stream_formats.cpp}` (`T06`), `tests/test_ntt_cpu_c2.cpp` (`T09`), `tests/test_dag_ops.cpp` (`T11`)
- **Moteur GPU CUDA `13.0` (`FibCPUGPU/engines/cuda/`)** :
  - `Makefile` *(créé dès `T07`, cible `remote-build` ajoutée en `T17`)*
  - `include/{primes_device.cuh,ntt_3p64.cuh}` (`T08`), `include/bailey_4step.cuh` (`T12`), `include/full_vram_c0.cuh` (`T17`)
  - `src/{main.cu,stream_mod.cu,stream_sci.cu,stream_cuda_driver.cu}` (`T07`), `src/ntt_3p64.cu` (`T08`), `src/{pipeline_3stage.cu,takahashi_cuda.cu}` (`T09`), `src/bailey_4step.cu` (`T12`), `src/{full_vram_c0.cu,range_hbm.cu}` (`T17`)
  - `tests/test_stream_cuda.cu` (`T07`), `tests/test_ntt_3p64.cu` (`T08`), `tests/test_pipeline_spill.cu` (`T09`), `tests/test_dag_ops.cu` (`T11`), `tests/test_bailey_4step.cu` (`T12`), `tests/test_full_vram_c0.cu` (`T17`)
- **Scripts (`9` fichiers `FibCPUGPU/scripts/`)** :
  - `tools.env`, `check.ps1`, `check.sh`, `check-wsl.sh` (`T01`) ; `build-cpu-wsl.sh`, `build-cpu.ps1` *(ASCII 7 bits LF PS 5.1, MinGW-w64 liaison statique)* (`T04`) ; `build-cuda-wsl.sh` *(créé dès `T07`)* ; `check-colab-cpu-smoke.sh`, `check-colab-gpu-smoke.sh` (`T19`)
- **Extensions `J4` monorepo — `tests/` (`11` fichiers + `2` scripts, `T14`, `0 CU` permanent)** :
  - `tests/runner/{targets.go,tier.go,discover.go,exec.go,runner_test.go}`
  - `tests/conformance/{helpers_test.go,oracle_parity_test.go,identities_errors_test.go}`
  - `tests/highvalue/{helpers_test.go,highvalue_test.go}`
  - `tests/README.md` (documentation de la 4e approche et du palier `ultra`)
  - `scripts/{test-consolidated.ps1,test-consolidated.sh}`
- **Extensions `J4` (+ `T19` `J5`) monorepo — `cockpit/` (`11` paquets Go `J4` + plomberie `J5` `T19` = `12` au total ; `17` fichiers prod React/TS + `4` suites Vitest + `1` E2E en `T15`, `+ ColabConfirmModal.tsx`, `ColabRunBenchForm.tsx` et `v2-colab-mock.spec.ts` en `T19`)** :
  - Go (`T15`, `0 CU`) : `cockpit/internal/invariants_test.go`, `cockpit/internal/config/types.go`, `cockpit/internal/adapters/{exitnorm.go,exitnorm_test.go}`, `cockpit/internal/adapters/fibcpugpu/{adapter.go,expert.go,adapter_test.go}` *(Create)*, `cockpit/internal/adapters/suites/adapter.go`, `cockpit/internal/adapters/identities/adapter.go`, `cockpit/internal/discovery/{discovery.go,build.go,discovery_test.go}`, `cockpit/internal/preflight/{grammar.go,estimator.go,rules_d2.go,preflight.go,preflight_test.go}`, `cockpit/internal/scheduler/{scheduler.go,job.go,benchmark.go}`, `cockpit/internal/api/{server.go,handlers_experts.go,handlers_runs.go,api_test.go}`, `cockpit/cmd/cockpit/main.go` ; et en `T19` (`J5`) : `cockpit/internal/colab/{adapter.go,adapter_test.go}`, `cockpit/internal/config/types.go`, `cockpit/internal/adapters/exitnorm.go`, `cockpit/internal/preflight/{preflight.go,rules_d2.go}`, `cockpit/internal/api/{server.go,handlers_colab.go,handlers_runs.go,colab_api_test.go}`, `cockpit/cmd/cockpit/main.go`, `cockpit/internal/invariants_test.go`
  - Web React/TS (`T15`, `AGENTS.md`) : `cockpit/web/src/types/api.ts`, `cockpit/web/src/api/client.ts`, `cockpit/web/src/hooks/useEnv.tsx`, `cockpit/web/src/lib/{hashRouter.ts,indicatorsO1.ts,academicExport.ts,validators.ts}`, `cockpit/web/src/components/{JobsDrawer.tsx,charts/LogLogChart.tsx}`, `cockpit/web/src/views/{FibCpuGpuExpertView.tsx,ExpertsView.tsx,DashboardView.tsx,StudioView.tsx,StudioConfigForm.tsx,BenchmarksView.tsx,ConformanceView.tsx,HistoryView.tsx}`, `cockpit/web/src/__tests__/fibCpuGpuExpert.test.tsx` *(Create)* + màj `src/__tests__/{stateAndRouting.test.tsx,dashboardAndStudio.test.tsx,validatorsAndFormat.test.ts}` ; et en `T19` (`J5`) : `cockpit/web/src/{types/api.ts,api/client.ts,hooks/useEnv.tsx}`, `cockpit/web/src/views/{FibCpuGpuExpertView.tsx,colab/ColabRunBenchForm.tsx}` + `cockpit/web/src/components/ColabConfirmModal.tsx`
  - E2E Playwright : `cockpit/web/e2e/blueprint-refonte.spec.ts` (`T15`) et `cockpit/web/e2e/v2-colab-mock.spec.ts` (`T19`)

### 3.2 Graphe de dépendances Mermaid (`J0`–`J5` / `T01`–`T19`) et parallélisation

```mermaid
flowchart TD
    subgraph J0["J0 - Socle Go 0-dep et contrats (0 CU)"]
        T01["T01: Socle Go progressif, CLI, portes qualite"]
        T02["T02: Formats FIBC/FIBS/FIBM, 39 premiers, verify"]
        T03["T03: sysinfo, garde Theta(N^2), IPC v3, doctor"]
        GJ0["GATE-J0 (FM-01..06)"]
        T01 --> T02 --> T03 --> GJ0
    end

    subgraph J1["J1 - Socle C++20 et moteur C5 (0 CU)"]
        T04["T04: engines/common (10 hpp), SB-KA-T3, L1-Tiled"]
        T05["T05: stride 4 regimes, REV-14, ntt_cpu_3p64, FM-09"]
        T06["T06: sci-stream P=1..34, 3-hash, FIBS/FIBM, stream CPU"]
        T07["T07: stream CUDA BlockAdd/Leapfrog Q^32 + audit j1"]
        GJ1["GATE-J1 (FM-01..15)"]
        T04 --> T05
        T04 --> T06 --> T07
        T05 --> GJ1
        T07 --> GJ1
    end

    subgraph J2["J2 - Moteur exact C3 100B local (0 CU)"]
        T08["T08: CUDA NTT 3x64b Winograd-5, sentinelle, C(ii-b)/C(i)"]
        T09["T09: Pipeline 3 etages, O_DIRECT spill, C2 CPU, auto=100M"]
        T10["T10: Audit certifie 1B..100B local (j2-cuda-100b.md)"]
        GJ2["GATE-J2 (FM-01..20)"]
        T08 --> T09 --> T10 --> GJ2
    end

    subgraph J3["J3 - Milestone DAG C4, Bailey C(iii) et bench (0 CU)"]
        T11["T11: Milestone DAG, Triple/Quintuple, fibcpugpu list"]
        T12["T12: Repli hors-VRAM C(iii) Bailey <= 2,2 Gio"]
        T13["T13: fibcpugpu bench ABBA/--calibrate + audit j3"]
        GJ3["GATE-J3 (FM-01..24)"]
        T11 --> T13
        T12 --> T13
        T13 --> GJ3
    end

    subgraph J4["J4 - Integration monorepo tests/ et cockpit/ (0 CU)"]
        T14["T14: tests/ fibcpugpu:cpu+cuda et TierUltra"]
        T15["T15: cockpit/ adaptateur, Experts tab, README mesure"]
        GJ4["GATE-J4 + Feu vert humain IA-R4"]
        T14 --> T15 --> GJ4
    end

    subgraph J5["J5 - Opt-in 4 piliers Colab CPU+GPU"]
        T16["T16: Feuille pure internal/colab CPU+GPU, guards (0 CU)"]
        T17["T17: CUDA C(0) Full-VRAM, range_hbm, remote-build (0 CU)"]
        T18["T18: CLI --target colab/hybrid 4 piliers, exit 2 (0 CU)"]
        T19["T19: Smoke CPU+GPU, audit j5, cockpit SEC-CU-01"]
        GJ5["GATE-J5 (FM-01..32)"]
        T16 --> T18
        T17 --> T18
        T18 --> T19 --> GJ5
    end

    GJ0 --> T04
    GJ1 --> T08
    GJ2 --> T11
    GJ2 --> T12
    GJ3 --> T14
    GJ4 --> T16
    GJ4 --> T17
```

**Règles de parallélisation sans conflit de fichiers** :
- **Vague `T05` ‖ `T06`** : leurs fichiers créés sont strictement disjoints (`transform_cache.hpp`/`ntt_cpu_3p64.hpp`/`stride_qdelta.cpp` vs `pow10_inv_tbl.hpp`/`sci_stream.hpp`/`digest_3hash.hpp`/`stream_formats.hpp`/`stream_cpu.cpp`/`cmd_stream.go`) ; sérialiser uniquement le câblage final dans `engines/cpu/{Makefile,src/main.cpp}` et `contracts/cli_contract_test.go`.
- **Vague `T11` ‖ `T12`** : fichiers créés strictement disjoints (`internal/dag/*`, `cmd_list.go`, `dag_executor.hpp` vs `bailey_4step.{cuh,cu}`) ; sérialiser uniquement les 2 lignes de dispatch dans `engines/cuda/src/{main.cu,pipeline_3stage.cu}` et `Makefile`.
- **Vague `T16` ‖ `T17` (post-`GATE-J4` si `J5` approuvé)** : `internal/colab/*` (`T16`) et `engines/cuda/*` (`T17`) sont 100 % disjoints (`T18` consomme les deux ; en exécution séquentielle stricte conforme à `PRD.md` § 9.2, exécuter `T16` puis `T17`).

---

## 4. Contrats de jonction inter-tickets harmonisés et synthèse des `52` décisions `GM-*`

### 4.1 Les 15 contrats de jonction harmonisés (verrouillés entre tickets)

| # | Contrat de jonction | Producteur → Consommateur | Spécification normative figée |
|---:|---|---|---|
| `1` | **Plan DAG `--plan <tmp.json>` & `INIT` `plan_sha256`** | `T03`/`T11` → `T04`/`T09`/`T11` | Fichier temporaire JSON `0600 O_EXCL` (`schema_version = 1`, nœuds `{id, n, op, parent, delta, is_target, out_offsets[]}`), supprimé en `defer`/signal, chemin converti par `ToWSLPath` sous WSL2. `INIT` porte `"plan_sha256":"<64 hex>"` et omet `"targets"` dès `--plan` ou `item_count > 16` (respect garanti `<= 2 048 o`/ligne même sur `> 150` cibles `--stdin`). |
| `2` | **`ntt_cpu_3p64.hpp` créé dès `T05`** | `T05` → `T05`/`T09`/`T11` | En-tête C++20 4-step 3×64b créé dès `T05` (`J1`) pour `stride` `Δ >= 93` + `TransformCache REV-14` (`27/30` hits, `>= +15 %`) et amorçage CLI `FM-09` (`range 1000000000..1000004096`), puis réutilisé sans réécriture en `T09` (`C2`) et `T11` (`DAG`). |
| `3` | **`bench.HostSignature` injectée par `internal/cli`** | `T13` ↔ `T01`/`T03` | `internal/bench` déclare la structure valeur `HostSignature` sans importer `internal/sysinfo` ; `internal/cli` injecte la signature sondée (`arch_test.go` **`10/11`** intact). Profil par défaut : `~/.fibcpugpu_calibration.json` (surcharge `--profile PATH`, TTL `7` j). |
| `4` | **`FIBCPUGPU_MAX_VRAM_MIB` interne** | `T12` (worker CUDA seul) | Variable d'environnement interne au worker CUDA (`FIBCPUGPU_MAX_VRAM_MIB=2560`) pour exercer `C(iii)` Bailey (`FM-23`) sur la RTX 5080 `16 Gio` — **jamais** de drapeau CLI public (préserve `GM-SYS-04`). |
| `5` | **Build natif `Makefile`, `build-cpu.ps1` & `build-{cpu,cuda}-wsl.sh`** | `T01`, `T04`, `T07` → `T08`–`T19` | `Makefile` direct (`BUILD_FLAGS := -ldflags="-s -w -X ..."`, jamais `GOFLAGS`, `ensure_go_toolchain` `1.26+` en WSL2), `engines/cpu/Makefile`, `engines/cuda/Makefile` (`T07`), `scripts/build-cpu.ps1` (MinGW-w64 liaison statique + gardes `#ifdef _WIN32` réservant le spill `O_DIRECT` à Linux/WSL ; périmètre Windows natif sans spill soumis à confirmation utilisateur), `scripts/build-cpu-wsl.sh` (`T04`) et `scripts/build-cuda-wsl.sh` (`T07`, `PATH` préfixé `/usr/local/cuda-13.0/bin`) ; **zéro dépendance `cmake`**. |
| `6` | **Compression `zstd` en subprocess Go direct** | `T02` (`internal/fibc/zstd.go`) → `T04`/`T06`/`T11` | Exécution directe `zstd -1 -T0` / `zstd -dc`, zéro shell, zéro dépendance Go tierce et **zéro dépendance `libzstd` C++**. Si absent du `PATH` Windows : sondage `HOME` WSL via `wsl.exe -e printenv HOME` puis `wsl.exe -e /usr/bin/env PATH=<home>/.local/bin:/usr/local/bin:/usr/bin:/bin zstd ...` (`SEC-EXEC-01`). |
| `7` | **Séparation canal données / `--ipc-out` & `DONE` unique IPC v3** | `T03` → `T04`–`T09`/`T11` | Toujours **`5` types IPC v3** (`INIT`, `COMMIT_ITEM`, `CHALLENGE_ITEM`, `PROOF_ITEM`, `DONE`, `<= 2 048 o`/ligne) ; `range`/`stride`/`stream` utilisent le flux unidirectionnel `INIT → DONE` (`DoneMsg` porte en `omitempty` `count`, `seed_ms`, `step_ms`, `last_bitlen`, `last_sci`, `total_bits`, `digest`, `fallback_bf512_count`, `sha256_file`, `total_compute_ms = seed_ms + step_ms`). **Option interne worker** (`--ipc-out <tmp_0600>`, jamais CLI publique, `ToWSLPath`, purgé en `defer`/signal) : **Mode A** (`calc`/`list`, ou `range`/`stride`/`stream` en `none|digest`, ou `-o` sans `--zstd`) : IPC JSONL sur `stdout`, fichier `.tmp` écrit `O_DIRECT`+`ftruncate`+`fsync` puis `os.Rename`+`fsync(dir)` post-`DONE` ; **Mode B** (`range`/`stride`/`stream` sans `-o` **ou** avec `--zstd`) : flux brut sur `stdout` (relayé nativement par `wsl.exe -e` vers `os.Stdout` ou `NewZstdWriter` → `.tmp` → `os.Rename` en $O(1)$ disque, `0` `.tmp` non compressé, compatible `D_req / 2,0`) et `INIT`/`DONE` dans `--ipc-out` ; **`calc`/`list --format bin`** (`stdout` ou `--zstd`) : Mode A vers `<tmp_raw>` puis streaming/zstd post-`DONE` avant suppression `<tmp_raw>` ; `SIGPIPE` ignoré et `EPIPE → exit 4` (`SIGINT`/`--timeout → exit 5`). |
| `8` | **`isMonorepoRoot` sur `3` modules + découverte optionnelle** | `T14` (`tests/`), `T15` (`cockpit/`) | Conserve la détection racine sur `{FibCPU, FibPolyglotte, FibGPU}` (non-régression des tests temporaires synthétiques existants) et sonde `FibCPUGPU/` optionnellement (`StateMissing`/`unavailable` s'il est absent). |
| `9` | **`TestTimeoutAndSIGINTCleanupExit5` local** | `T03`, `T09` | Test explicite du code **`exit 5`** hors Colab : `--timeout` ou `SIGINT` annule le worker local, nettoie `.tmp`, `<tmp_ipc>` et `.spill` et retourne `exit 5`. |
| `10` | **Aiguillage VRAM unifié `6` sous-paliers (`0,60 Gio` overhead) + `250B`/`500B`** | `T08`/`T09`/`T12` → `T17` | Sur `V_budget = min(0,92·free, free - 1 Gio)` à `100B` (surcoût CUDA uniforme **`0,60 Gio`**) : `>= 40,0 Gio` → **`C(0-direct)`** (`38,89 Gio`, `>= 20,5` à `50B` `19,74 Gio`) ; `[35,0, 40,0)` → **`C(0-kara)`** (`33,89 Gio`, `[18,0, 20,5)` à `50B` `17,24 Gio`) ; `[15,5, 35,0)` → **`C(i)+`** (`14,64 Gio`) ; **`[13,0, 15,5)` → `C(ii-b)` (`12,62 Gio` `[VÉRIFIÉ]`, `< 13,51 Gio` RTX 5080)** ; **`[11,0, 13,0)` → `C(i)` (`10,60 Gio` `[VÉRIFIÉ]`)** ; **`V_budget < required_in_vram(N)`** (`< 11,0 Gio` à `100B`) → **`C(iii)` Bailey** (`<= 2,20 Gio`). Twiddles `d_tw_m` alloué dynamiquement (`65 536 o` jusqu'à `5·2^28`, `131 072 o` à `3·2^30`, `262 144 o` à `3·2^31`), noyau `k_row_radix3_head` + `c_r3` (`16 o`), et `c_1 <= 256` ou `32×32×32` pour `k1 = 15`. Extension `250B` `N = 3·2^30` (`24,00 Gio`, CRT `32,42` b, `C(i)-2buf` `58,70 Gio` in-VRAM `A100/H100 80G`) et `500B` `N = 3·2^31` (`48,00 Gio`, CRT `31,42` b, `C(i)` `48,60 Gio` VRAM + `142 < 167 Gio` RAM `A100/H100 80G`). |
| `11` | **Déploiement CUDA Colab 2 niveaux & exécution sans shell** | `T16`, `T17` → `T18`, `T19` | Niveau 1 par défaut : fatbinary précompilé local `build/fibcpugpu-cuda` (`--cudart static`, `sm_75;80;89;90;120 + compute_90`) déployé si sonde `glibc >= 2.39 && driver >= 580` (`~400 Ko`, cache SHA-256, économise `~50,2 s` / `~0,18 CU` sur `A100`). Niveau 2 opt-in `--remote-build` **et** repli auto : archive `tar` `os.OpenRoot` (`engines/common` + `engines/cuda`), cache `/tmp/fibcpugpu/.build-<sha16>`, `nvcc -arch=native` (`CUDA 12.x/13.x`). Zéro shell (`NoShellInjection`) : sous Windows, résolution `wsl.exe -e printenv HOME` puis `wsl.exe -e /usr/bin/env PATH=<home>/.local/bin:/usr/local/bin:/usr/bin:/bin ...` ; côté SSH, commandes unitaires à chemins validés `^[A-Za-z0-9._/-]+$` (`mkdir -p`, `dd`/`tee`, `chmod +x`, `mv -f`, `tar -xf -`, `env PATH=... make -C <dir> remote-build`). |
| `12` | **Normalisation `lower → UPPER` anti-fallback `A100`** | `T16` → `T18` | Liste blanche fermée `t4→T4`, `l4→L4`, `a100→A100`, `h100→H100`, `g4→G4` avant `colab new --gpu` (interdit tout fallback silencieux vers `A100` à `13,10 CU/h`) ; `auto` conservateur (`cpu` `< 100M` sur `calc`/`list`, `< 10M` sur `stream` ou `--engine cpu` ; `l4` `100M..100B` / `stream >= 10M` ; `a100` `> 100B` ; jamais `g4`/`h100`) ; rejet `exit 2` de tout TPU (`NoColabTPU`). |
| `13` | **Politique `--high-mem` par accélérateur & commande** | `T16` → `T18` | Activé automatiquement sur `a100` côté `runner.go` (`80 Gio` VRAM / `167 Gio` RAM) ; **obligatoire si `N > 10B` sur `cpu` et `t4` uniquement pour `calc`/`list`/`range`/`stride`** (jamais sur `stream` qui est $O(1)$ RAM `< 64 Mio` ; `T4` std `12 Gio < 20,72 Gio` → sinon `exit 4`) ; **jamais passé** à `colab new --gpu L4|G4|H100` (en `hybrid`, appliqué aux workers CPU Colab et omis avec warning `stderr` sur `L4`/`G4`/`H100`). |
| `14` | **Table `--max-cu`, formule `est_cu`, coupe-circuit mur & `HTTP 503`** | `T16` → `T18`, `T19` | Défauts `[plafonds durs]` : `cpu K=1` `0,05 [0,50]`, `cpu K=2..3` `0,15 [0,50]`, `t4` `0,25 [1,00]`, `l4` `0,30 [1,50]`, `a100`/`g4` `0,75 [2,50]`, `h100` `1,50 [4,00]`, `hybrid` `def_gpu + def_cpu(K) [min(5,00, hard_gpu + hard_cpu)]`. Résolution `auto` préalable avant lookup `budget.go` ; **`est_cu = (60 s + T_compute_est) × profile_rate / 3600`** (`cu_balance >= max_cu && est_cu <= max_cu → sinon exit 4`) **+** chronomètre mur interne `elapsed × max(cu_rate, profile_rate) / 3600 >= max_cu → ClusterGuard.Close() + exit 5`. Politique **`HTTP 503`** : en `hybrid` avec `colab_gpu != none`, `503` sur un worker CPU additionnel replie gracieusement sur `k_ok` workers actifs (warning `stderr`, `0` orphelin, `exit 0`) ; `503` sur la VM GPU ou le 1er worker libère tout (`ClusterGuard.Close()`) et retourne **`exit 4`**. |
| `15` | **Routes `cockpit/`, décodage dual `FibGPU`/`FibCPUGPU` & `SEC-CU-01`** | `T15`, `T19` | `5` routes REST dédiées (`GET /api/v1/fibcpugpu/doctor`, `POST /api/v1/fibcpugpu/{range,stride,stream,calibrate}`, tandis que `calc`/`list`/`bench` réutilisent `/api/v1/runs` et `/api/v1/benchmarks`) ; en `T19`, ajout de `FibCPUGPUBin` dans `ServiceOptions` (`cockpit/internal/colab/adapter.go`), décodage dual `FibGPU` v2 (`doubling_ok`, `cu_delta` racine) vs `FibCPUGPU` v1 (`step_check_ok`/`tail_zero_ok`, `colab.{cu_delta,sessions_leaked}` imbriqué), conversion `UPPER → lower` pour `fibcpugpu`, tarifs mesurés (`0,08/0,26`, `~3,09`, `13,10 CU/h`), `--high-mem` désactivé sur `L4|G4|H100`, extension `EXT-02.4` (`exitnorm.go`) et props `ColabConfirmModal` (`target`, `colabGpu`, `colabCpuWorkers`, `maxCu`, `hardMaxCu`). |

### 4.2 Synthèse normative des `52` décisions `/grill-me` (`GM-*` → tickets porteurs)

Chaque décision de [`PRD.md`](PRD.md) § 2.2 est verrouillée dans `docs/adr/0001-architecture.md` (`T01` → *Accepted* `T15`) et reliée à ses tickets :

| Famille (`52`) | Décisions individuelles closes | Tickets porteurs |
|---|---|---|
| **Système & contrats (`12`)** | `GM-SYS-01` (C++20 unifié), `GM-SYS-02` (RAM `33`/`23 Gio` `O_DIRECT`), `GM-SYS-03` (WSL2/`auto=100M`/`0 CU`), `GM-SYS-04` (CLI manuelle), `GM-SYS-05` (JSON v1), `GM-SYS-06` (codes `{0,2,3,4,5}`), `GM-SYS-07` (`2>&-`/`EPIPE`), `GM-SYS-08` (`SEC-*`), `GM-SYS-09` (DAG Go `10/11 → 11/12`), `GM-SYS-10` (portes qualité), `GM-SYS-11` (`tests/` `J4`), `GM-SYS-12` (`cockpit/` `J4`). | `T01`–`T04`, `T09`, `T14`, `T15` |
| **Moteur exact & DAG (`12`)** | `GM-EXACT-01` (`p1` Goldilocks / `p2`,`p3` Mont `c_128`-safe), `GM-EXACT-02` (Winograd-5 / `1024`, `k_row_radix3_head`, `c_1 <= 256` / `32×32×32`), `GM-EXACT-03` (twiddles dynamiques `d_tw_m` + `c_r3`), `GM-EXACT-04` (`k_check_tail_zero`), `GM-EXACT-05` (VRAM `0,60 Gio` overhead `C(ii-b)`/`C(i)`/`C(iii)` paramétrique), `GM-EXACT-06` (`spill-odirect` `<= 21,0 Gio`, `Δ Cached <= 32 Mio`, `posix_fallocate`), `GM-EXACT-07` (`Milestone DAG` `MaxSmallN=93`), `GM-EXACT-08` (ordre `--preserve-order=false`/doublons/`pwrite`/pipe `256 Mio`), `GM-EXACT-09` (IPC v3 `< 2 Ko` + `plan_sha256`), `GM-EXACT-10` (`39` `FORBIDDEN_PRIMES`), `GM-EXACT-11` (`top_limb`/rename post-`DONE`), `GM-EXACT-12` (`13,9716 Go`, $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ @ `100B`). | `T02`, `T03`, `T08`–`T12` |
| **Streaming & formats (`10`)** | `GM-STREAM-01` (ASCII `sci` half-to-even), `GM-STREAM-02` (`Q64.64`/`Q116.76`+`BF256`+`BF512`, `N <= 5,26T`), `GM-STREAM-03` (`stride` 4 régimes `M1,M2,M3`), `GM-STREAM-04` (`"FIBC"` v1), `GM-STREAM-05` (`"FIBS"` v1 `e_out` post-arrondi + `SHA-256`), `GM-STREAM-06` (`"FIBM"` v1 bijection `word_bytes` + `SHA-256`), `GM-STREAM-07` (digest 3-hash `stream` + projection `val_k` `range`/`stride`), `GM-STREAM-08` (garde $\Theta(N^2)$/disque/`FAT32`), `GM-STREAM-09` (`O_DIRECT`+`ftruncate` + `--ipc-out`), `GM-STREAM-10` (`zstd` `exit 2` sur `none`/`digest`/`sci-bin`/`mod`). | `T02`–`T07` |
| **Audit `FibCPU` (`6`)** | `GM-FIBCPU-01` (`advanceUint64Prefix` `<= 92/93`, `takahashiCombine`, rejet `1-mul`), `GM-FIBCPU-02` (`isFibSymMatrix` réf. `FibCPU` + `TransformCache REV-14` + `localFFTCache`), `GM-FIBCPU-03` (`SB→KA→Toom-3→NTT`, `auto=100M`), `GM-FIBCPU-04` (`parallelSteal` `8P+16E`, `a² ‖ c²` `[512, 8 192)` sur `> 16` cœurs `[PROJETÉ]`), `GM-FIBCPU-05` (`BumpAllocator`, `FormatScientific`, `delta=64`), `GM-FIBCPU-06` (`bench --calibrate` ABBA 3 tours, bornes dures, TTL `7` j). | `T02`, `T04`, `T05`, `T09`, `T11`, `T13` |
| **Colab 4 piliers `J5` (`12`)** | `GM-COLAB-01` (`local` défaut + `TestZeroCULocalPaths`), `GM-COLAB-02` (portabilité CPU `haswell` + GPU `glibc 2.39 / CUDA 13.0`), `GM-COLAB-03` (`P1` CPU+GPU `< 2 Ko`), `GM-COLAB-04` (lots `M >= 6` / double certif), `GM-COLAB-05` (`P2a` `range 100B` HBM + rejet `bin`), `GM-COLAB-06` (`P2b` `digest` seul + rejet fichiers `stream`), `GM-COLAB-07` (CLI `local\|colab\|hybrid` + `ClusterGuard` + `SEC-EXEC-01`), `GM-COLAB-08` (`T16`–`T19` dans `11/12`), `GM-COLAB-09` (aiguillage 6 sous-paliers `C(0)` + `lower→UPPER` + `--high-mem`), `GM-COLAB-10` (fatbinary défaut + `--remote-build` repli), `GM-COLAB-11` (`<= 1` GPU + `0..3` CPU + *pull-queue* + WAN `> 256 Mio`), `GM-COLAB-12` (budgets `--max-cu` + coupe-circuit mur + `NoColabTPU`). | `T16`–`T19` |

---

## 5. Portes de jalons (`GATE-J0` à `GATE-J5`)

Aucun jalon suivant ne démarre tant que la porte courante n'est pas intégralement verte :

| Porte | Tickets | Critères mécaniques durs (`IA-R1`–`IA-R5`) | Audit & approbations |
|---|---|---|---|
| **`GATE-J0`** | `T01`–`T03` | `scripts/check.ps1` (Win PS 5.1) + `scripts/check.sh` (WSL2 `-race`, couv. `>= 90,0 %`, `0` lint/CVE via `go run`) ; `arch_test.go` bijection inverse exacte (`cmd/fibcpugpu`, `cli`, `fibc`, `oracle`, `sysinfo`, `protocol`) ; `11/11` invariants actifs sans skip ; `6` vecteurs dorés alignés `FibGPU`/`FibCPU` ; `FM-01`–`FM-06` `PASS` sur binaire compilé (`0` `go run`) ; `git status` isolé à `FibCPUGPU/` ; `0 CU`. | Revue indépendante *Builder ≠ Grader* (`IA-R3`) à `0` défaut ; `CONTEXT.md` `J0→J1`. |
| **`GATE-J1`** | `T04`–`T07` | `check.ps1` + `check.sh` + `scripts/check-wsl.sh` (`-Werror`, `0` spill `ptxas`, `0` `zmm` `objdump`, `0` `libcudart.so`/`libcufft.so`/`libgmp.so`/`libzstd.so`) ; `0` écart `GMP` (`SB/KA/T3` + `stride` 4 régimes dont `Δ=2000`/`20000`) ; `L1-Tiled >= 3 500 t/s` (`step_ms` `FM-09` littéral `1000000000..1000004096`) ; `TransformCache REV-14 >= +15 %` ; `0/200 004` + `0/14 240` écarts `sci-stream` ; 3-hash 7-voies identique (`test_stream_cuda.cu`) ; `0..100B` GPU `< 50 ms` (`mod 2^64` brut), `< 450 ms` (`mod` 3-hash), `< 2,0 s` (`sci P=7`), `< 3,5 s` (`P=34`, `BF512_hits=0`), saturation GDDR7 `>= 750 Go/s` (cible `> 800 Go/s`, `Leapfrog Q^32` & `smem 32×33`) ; `FM-01`–`FM-15` `PASS` ; `0 CU`. | `docs/audits/j1-stream.md` + revue `IA-R3` à `0` défaut ; `CONTEXT.md` `J1→J2`. |
| **`GATE-J2`** | `T08`–`T10` | `0` spill `ptxas`, `0` écart `GMP mpn_sqr` sur `0xffffffffffffffff`, `>= 150 G-papillons/s` à `10,00 Gio` ; sentinelle 1-bit + fautes IPC → `exit 3` (`0` `.fibc` créé) ; `exit 5` (`--timeout`/`SIGINT`) nettoie `.tmp`/`<tmp_ipc>`/`.spill` ; **`F(50B)` et `F(100B)` certifiés `< 2 Ko` en local** (`VRAM < 13,51 Gio`, `"spill-odirect"` **`<= 21,0 Gio`** RAM / `Δ Cached <= 32 Mio` / `0` `.spill` résiduel, et `"ram"` si `>= 33 Gio`) ; `C2` `10B` SHA-256 `725499faec5b` ; `FM-01`–`FM-20` `PASS` ; `0 CU`. | `docs/audits/j2-cuda-100b.md` + revue `IA-R3` à `0` défaut ; `CONTEXT.md` `J2→J3`. |
| **`GATE-J3`** | `T11`–`T13` | `fibcpugpu list 1B,10B,50B,100B` = exact **`13 971 618 624 o`**, `dag_nodes = 29`, `MaxLiveNodes = 2`, `4/4` preuves `PASS`, `fibcpugpu verify` `exit 0`, gain mur **`>= 25 %`** vs 4 `calc` ; `C(iii)` Bailey validé `50B`/`100B` `<= 2,20 Gio` VRAM (SHA-256 ≡ `C(ii-b)`) ; `bench` + `--calibrate` ABBA 3 tours + profil 7j verts ; `arch_test` **`10/11`** exact atteint ; `FM-01`–`FM-24` `PASS` ; `0 CU`. | `docs/audits/j3-dag.md` + revue `IA-R3` à `0` défaut ; `CONTEXT.md` `J3→J4`. |
| **`GATE-J4`** | `T14`–`T15` | Portes `FibCPUGPU/` (`check.{ps1,sh}`, `check-wsl.sh`) + `scripts/test-consolidated.{ps1,sh}` (`standard`, `high`, `extreme`, `ultra`, `13/13` cibles, `0` régression sur les `11` existantes, `ErrColabForbidden`) + `cockpit/` (commandes Windows explicites `go test -C cockpit -race -tags embed_ui ./...`, `npm --prefix cockpit/web run typecheck|test|build|test:e2e`, `0` `style={{...}}`, `TestCockpitInvariants`) ; `FM-01`–`FM-26` `PASS` ; `0 CU`. | `FibCPUGPU/README.md` 100 % mesuré, `ADR-0001` *Accepted*, revue `IA-R3`, **approbation humaine *One-Way Door* `IA-R4`** (clôture noyau `0 CU` + feu vert requis avant `J5`). |
| **`GATE-J5`** *(opt-in)* | `T16`–`T19` | Portes `0 CU` : `check.{ps1,sh}` (`>= 90,0 %`), `arch_test` `11/12`, `12/12` invariants (`TestZeroCULocalPaths` + `NoColabTPU`), `NoShellInjection`, `check-wsl.sh` (`C(0)` `0` spill, cible `remote-build`), `FM-27`/`FM-28`, `tests/` `0 CU` (`ErrColabForbidden`), `cockpit/` Go + Vitest + `v2-colab-mock.spec.ts`. Preuve live opt-in (feu vert `IA-R4`) : `FM-29` (`<= 0,01 CU`), `FM-30` (`F(100B)` `< 2 Ko` ≡ local `J2`, `--max-cu 0.10`), `FM-31` (`<= 0,15 CU` `t4`/`l4`, `<= 0,75 CU` si opt-in `--a100`, fatbinary + `--remote-build`), `FM-32` (hybride 4 piliers 3-hash + double certif), **`sessions_leaked == 0`**, `fibcpugpu colab status → []`. | `docs/audits/j5-colab-4pillars.md`, revue `IA-R3`, **approbation humaine `IA-R4`**. |

---

## 6. Fiches exécutables détaillées des `19` tickets (`T01`–`T19`)

### Jalon `J0` — Socle Go `0-dep`, formats binaires, oracle et gardes pré-vol (`0 CU`)

#### `T01` — Socle `FibCPUGPU/`, portes qualité, DAG Go progressif et contrat CLI noyau
- **Prérequis** : aucun (`PRD.md` v1.3 et `PLAN.md` v1.1 approuvés ; pré-vol § 1.2 exécuté).
- **Files** :
  - *Create* : `FibCPUGPU/.gitattributes` *(créé en premier pour neutraliser `core.autocrlf=true`)*, `FibCPUGPU/go.mod` (`module github.com/agbruneau/Fibonacci/FibCPUGPU`, `go 1.26`, `0 require`, `0 go.sum`), `FibCPUGPU/Makefile`, `FibCPUGPU/.golangci.yml`, `FibCPUGPU/.gitignore`, `FibCPUGPU/CONTEXT.md`, `FibCPUGPU/docs/adr/0001-architecture.md` (*Proposed*), `FibCPUGPU/scripts/{tools.env,check.ps1,check.sh,check-wsl.sh}`, `FibCPUGPU/contracts/{feature_map.md,cli_contract_test.go,fib_0.fibc,fib_1.fibc,fib_2.fibc,fib_10.fibc,fib_93.fibc,fib_94.fibc}` *(les `6` vecteurs dorés copiés bit-à-bit depuis `FibGPU/contracts/fib_*.fibc` dès `T01`)*, `FibCPUGPU/.agents/skills/fibcpugpu-verify/SKILL.md`, `FibCPUGPU/cmd/fibcpugpu/main.go`, `FibCPUGPU/internal/{arch_test.go,invariants_test.go}`, `FibCPUGPU/internal/cli/{parse.go,args.go,output.go,dispatch.go,signals.go,cli_test.go}` *(aucun `doc.go` vide artificiel ni blank import)*.
  - *Modify* : aucun (isolation monorepo absolue).
  - *Test* : `FibCPUGPU/internal/{arch_test.go,invariants_test.go}`, `FibCPUGPU/internal/cli/cli_test.go`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Contenu minimal vérifiable des artefacts de cadrage (`T01`)** :
  - **`.gitattributes`** (modèle `FibGPU/.gitattributes`) : `* text=auto eol=lf`, règles explicites `*.{go,c,cu,h,hpp,cuh,cpp,sh,ps1,md,json,yml,env}` + `Makefile` en `text eol=lf`, et `*.{fibc,fibs,fibm,zst}` en `binary`.
  - **`Makefile`** (modèle `FibGPU/Makefile`) : `BUILD_FLAGS := -ldflags="-s -w -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Version=$(VERSION) -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Commit=$(COMMIT)"` (jamais `GOFLAGS`), résolution `ensure_go_toolchain` (`1.26+` en WSL2), cibles déclarées `build`, `build-win`, `test`, `lint`, `vuln`, `check` (complétées par `build-cpu` `T04`, `build-cuda` `T07`).
  - **`scripts/tools.env`** (modèle `FibGPU/scripts/tools.env`, zéro GMP/MPFR/FLINT/M4) : épinglage unique `GOLANGCI_LINT=github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0` et `GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.7.0`, invoqués **obligatoirement** via `go run $(GOLANGCI_LINT)` et `go run $(GOVULNCHECK)` dans `Makefile`/`check.ps1`/`check.sh` (jamais le `PATH`).
  - **`scripts/check.ps1`** (ASCII 7 bits LF PS 5.1) : détection auto `CGO_ENABLED=1` + `gcc` pour `-race`, passage `BUILD_FLAGS` (`-ldflags -X`), invocation `go run` depuis `tools.env` ; **`scripts/check.sh` / `check-wsl.sh`** : `ensure_go_toolchain` scannant `/usr/local/go`, `~/sdk/go1.*` et `$GOPATH/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go`.
  - **`.golangci.yml`** (gabarit `FibGPU/.golangci.yml`, `v2`, ~`129` l., `21` linters, zéro `//nolint` injustifié) ; **`CONTEXT.md`** (gabarit `FibGPU/CONTEXT.md`, plafond `<= 120` l., zéro prose de règle `IA-R5`) ; **`docs/adr/0001-architecture.md`** (gabarit `FibGPU/docs/adr/0001-architecture.md`, `52` décisions `GM-*`) ; **`contracts/feature_map.md`** (table `FM-01`–`FM-32` commande/sortie/preuve) ; **`.agents/skills/fibcpugpu-verify/SKILL.md`** (frontmatter YAML + rejeu `build/fibcpugpu(.exe)` par jalon).
- **Interfaces** :
  - *Consumes* : Go `1.26+` stdlib seule (`0` dépendance tierce).
  - *Produces* : `build/fibcpugpu(.exe)` ; variables `cli.Version = "dev"` / `cli.Commit = "unknown"` injectées via `-ldflags -X` ; `cli.Run(ctx, args, stdin, stdout, stderr) int` ; `cli.ParseUint64Suffix(raw) (uint64, error)` (`^[0-9]+([KMB])?$`, `bits.Mul64` sans débordement) ; `cli.WriteJSON(w, v) error` (`SetEscapeHTML(false)`, `schema_version = 1`, `EPIPE → exit 4`) ; constantes `ExitOK=0, ExitUsage=2, ExitVerify=3, ExitInfra=4, ExitCanceled=5` ; bijection `arch_test.go` progressive (`go list -f`) et `11/11` invariants actifs sans skip (`invariants_test.go`).
- **Étapes TDD atomiques** :
  - [ ] `TestArchitectureLayering` (`internal/arch_test.go`) : utilise `go list -f` (robuste aux build tags, modèle `FibGPU/internal/arch_test.go`), vérifie la bijection inverse exacte de `T01` (`cmd/fibcpugpu → internal/cli`, `0` cycle), étendue à chaque ticket (`T02`→`T03`→`T11`→`T13` **`10/11`** → `T16` **`11/12`**).
  - [ ] `TestRepoInvariants` (`internal/invariants_test.go`) : **`11/11` sous-tests actifs dès `T01` sans `t.Skip`** (`EncodingAndLF`, `PowerShell51Rules`, `ZeroThirdPartyDeps`, `NoGoRunInContracts`, `NoUnjustifiedNolint`, `NoShellInjection`, `ZeroColabAndZeroCU`, `SkillsHygiene` vérifiant l'absence de `../.agents/skills.json`, `NoNeighborInternalImports`, `GoldenVectorsAligned`, `NoBase10Residuals`).
  - [ ] `TestParseUint64SuffixAndGrammar` (`internal/cli/cli_test.go`) : accepte `0`, `93`, `1K`, `10M`, `100B`, `--flag=val`, `--output`/`-o`, `--threads`, `-q`, `-h`, `-V`, `--tile-s` (`[64, 65536]` multiple de `64`), `--tile-k` (`[2, 4096]` pair), `--fibcpu-bin`, `--preserve-order=false` (seule forme négative de `--preserve-order` sur `list`), `--format <none|bin|sci|digest>` sur `range`/`stride`, `--precision` avec `--format none --json` ; rejette en `exit 2` avec préfixe `stderr` **`fibcpugpu: invalid`** : `1b`, `+5`, `1M+2000`, `-1`, `1_000`, `1e9`, `""`, `18446744073709551616`, `20000000000B`, `--tile-s 32|100|131072`, `--tile-k 1|3|8192`, `--no-fibcpu` hors `verify`, `--engine cuda` sur `range`/`stride` (en `J1`–`J4`), `--precision` + `--modulus` simultanés sur `stream --format digest`, `--zstd` sur `--format none|digest`, `unknown --help`, `--version extra`, `--target colab|hybrid` (en `J0`–`J4`).
  - [ ] `TestClosedStderrAndEPIPE` (`contracts/cli_contract_test.go`, `FM-01`–`FM-03`) : exécute `build/fibcpugpu(.exe)` (`0` `go run`) sur `--help`/`-h`, `calc --help`, `--version`/`-V` (`fibcpugpu <version> (<commit>)`, LF sans CR), `--version 2>&-` (`exit 0`) et pipe `stdout` fermé prématurément (`EPIPE → exit 4`, `0` `.tmp`).
  - [ ] Validation : `git ls-files --eol` (`i/lf w/lf` sur tous les fichiers texte de `FibCPUGPU/`), `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` et `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check'` → **PASS** (`0` lint/CVE via `go run`, `-race -shuffle=on`, couv. `>= 90,0 %`, `11/11` invariants, `FM-01`–`FM-03`).
- **Commit cible** : `feat(fibcpugpu): initialize Go 0-dep scaffold, progressive arch DAG, quality gates and core CLI (T01)`
- **Review Focus** : `.gitattributes` créé en premier et `git ls-files --eol` propre ; `check.ps1` ASCII 7 bits LF pur ; `go run` depuis `tools.env` ; `2>&-` non fatal ; `EPIPE → exit 4` ; `0` `go run` dans `contracts/`.

#### `T02` — Formats `"FIBC"`/`"FIBS"`/`"FIBM"` v1, oracle `39` premiers et `fibcpugpu verify`
- **Prérequis** : `T01`.
- **Files** :
  - *Create* : `FibCPUGPU/internal/fibc/{doc.go,fibc.go,fibs.go,fibm.go,sci.go,zstd.go,fibc_test.go}`, `FibCPUGPU/internal/oracle/{doc.go,primes.go,modfib.go,binet.go,digest.go,oracle_test.go}`, `FibCPUGPU/internal/cli/cmd_verify.go`.
  - *Modify* : `FibCPUGPU/internal/arch_test.go` (`+fibc, +oracle`, bijection inverse exacte), `FibCPUGPU/internal/cli/dispatch.go`, `FibCPUGPU/contracts/cli_contract_test.go` (`FM-05`).
  - *Test* : `FibCPUGPU/internal/fibc/fibc_test.go`, `FibCPUGPU/internal/oracle/oracle_test.go`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : Go stdlib uniquement (`internal/fibc` et `internal/oracle` sont feuilles pures ; `internal/cli` les compose).
  - *Produces* :
    - `fibc` : `ValidateFIBCFrame`, `ValidateFIBCStream`, `WriteFIBCFrame`, `ValidateFIBS` (`32 o` LE, `start_exp10` et `delta_exp10_mask` sur exposant **post-arrondi `e_out`**, plage canonique `q_k == 0 ⇔ k == 0` et `10^(P-1) <= q_k <= 10^P - 1`, garde wraparound `start == 0 && end == math.MaxUint64 → exit 3`, `SHA-256` `32 o`), `ValidateFIBM` (`32 o` LE, bijection stricte `word_bytes ↔ (modulus_id, modulus_value)` : `id=1 w=8`, `id=2 w=4`, `id=3 w=8`, `id=4 w=8 crt2x32=0x3b9aca073b800001`, `id=0 custom val>=2 w=4 ⇔ val<=4294967296`, normalisation CLI `1000000007 → id=2` / `2305843009213693951 → id=3`, canonicité résidus `r < M` et 2 moitiés `crt2x32`, garde wraparound `exit 3`, `SHA-256` `32 o`), `FormatScientificFromTopLimbs` (encadrement `128/384b`, zéro `float64`), `OpenZstdReader` / `NewZstdWriter` (subprocess direct `zstd -dc` / `zstd -1 -T0`, zéro shell ; si absent du `PATH` Windows : `wsl.exe -e printenv HOME` puis `wsl.exe -e /usr/bin/env PATH=<home>/.local/bin:/usr/local/bin:/usr/bin:/bin zstd ...`).
    - `oracle` : `ForbiddenPrimes [39]uint64` (`[0]=p1`..`[35]` FLINT, `[36]=p2`, `[37]=p3`, `[38]=10^9+7`), `SampleChallengePrimes(8)` (`crypto/rand`, `[2^62, 2^63)`, `ProbablyPrime(0)` ; $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`, $\le 1{,}60 \times 10^{-72}$ jusqu'à `10B`), `FastDoublingModPairUint64(n, mod)` (`0` alloc/op), `PredictedBitlenBinet(n)` (120 déc. `math/big.Float`), `ExpectedFIBCSize(n)`, `SplitMix64` (Steele–Lea–Flood), `StreamDigest{Xor64, Sum64, IndexedMixXor64}`, `MergeDigest3Hash(shards []StreamDigest) StreamDigest`.
    - `cli` : `cmd_verify.go` avec variantes JSON `schema_version = 1` pour `"FIBC-v1"`, `"FIBS-v1"` (`start`, `end`, `count`, `precision`, `mantissa_bytes`, `sha256_footer_ok`, `verified`, `verify_ms`) et `"FIBM-v1"` (`start`, `end`, `count`, `modulus_id`, `modulus_value`, `word_bytes`, `sha256_footer_ok`, `verified`, `verify_ms`), rejet `--precision` explicite sur `.fibs`/`.fibm` (`exit 2`), `errors.Is(err, os.ErrNotExist) → exit 2` vs autre erreur I/O/permission `→ exit 4`.
- **Étapes TDD atomiques** :
  - [ ] `TestForbiddenPrimes39DistinctAndPrime` (`oracle_test.go`) : `len == 39`, `0` doublon, `ProbablyPrime(0) == true` pour tous, indices exacts `[0, 2, 36, 37, 38]`.
  - [ ] `TestFastDoublingModPairZeroAlloc` (`oracle_test.go`) : parité `math/big` (`0..500, 1000, 1M`), Cassini mod `p` (`1B..100B`), `testing.AllocsPerRun == 0` ; `TestDigest3HashMergeAndPermutation` (commutativité/associativité N-voies et bascule de bits sur permutation).
  - [ ] `TestFIBCFIBSFIBMValidationAndCorruption` (`fibc_test.go`) : aller-retour `"FIBC"` (`n ∈ {0, 1, 93, 94}`), `"FIBS"` (`P=7` u64, `P=34` u128, bloc partiel `t < 64`, vecteur rollover vérifié `n = 86 974 243 384` `P=7` : `[86974243383..86974243385]` → `start_exp10 = 18176541886, delta_exp10_mask = 0x2` ; `[86974243384..86974243385]` → `start_exp10 = 18176541887, delta_exp10_mask = 0x0`, violation plage `q_k` et wraparound `start=0, end=MaxUint64 → exit 3`), `"FIBM"` (`id ∈ {0..4}`, `word_bytes` incohérent et résidu `r >= M → exit 3`) ; corruption 1-bit sur magic/version/flags/top_limb/padding/SHA-256/troncature/octets traînants → erreur de vérification (`exit 3`) ; assertion `FormatScientificFromTopLimbs` (parité `FibCPU` + `F(93)/F(94)/1M`, zéro `float64`).
  - [ ] `TestGoldenVectorsAndVerifyCLI` (`cli_contract_test.go`, `FM-05`) : `fibcpugpu verify` sur les `6` vecteurs dorés + `.fibc.zst` + `.fibs` + `.fibm` (`exit 0`, JSON par format), corruption 1-bit (`exit 3` + préfixe `stderr` **`fibcpugpu: verification failed:`**), fichier absent (`exit 2`), répertoire/permission I/O (`exit 4`), `--precision` sur `.fibs`/`.fibm` (`exit 2`), `--parity` + `--fibcpu-bin` sur `fib_94.fibc` vs `../FibCPU/fibcalc.exe` (Windows) ou repli isolé `go build -C ../FibCPU -o "${TMP_DIR}/fibcalc" ./cmd/fibcalc` (WSL, `0` écriture dans `../FibCPU/`), `--parity --no-fibcpu → exit 2`, `--parity` sur `.fibs`/`.fibm` → `exit 2`.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check'` → **PASS** (`arch_test` progressif, `11/11` invariants, couv. `>= 90,0 %`).
- **Commit cible** : `feat(fibcpugpu): add FIBC/FIBS/FIBM v1 codecs, 39-prime oracle, 3-hash digest and verify CLI (T02)`
- **Review Focus** : zéro `__attribute__((packed))` ni `encoding/binary` non-LE ; `bitlen == 0 ⇔ n == 0` ; `e_out` post-arrondi `"FIBS"` ; `digest.go` dans `internal/oracle` et `zstd.go` résolvant `HOME` WSL sans shell.

#### `T03` — Sondes `sysinfo`, gardes $\Theta(N^2)$/`FAT32`, IPC JSONL v3 (`--ipc-out`) et `fibcpugpu doctor`
- **Prérequis** : `T02`.
- **Files** :
  - *Create* : `FibCPUGPU/internal/sysinfo/{doc.go,probe.go,probe_windows.go,probe_unix.go,disk_guard.go,workers.go,sysinfo_test.go}`, `FibCPUGPU/internal/protocol/{doc.go,messages.go,session.go,atomic_commit.go,protocol_test.go}`, `FibCPUGPU/internal/cli/cmd_doctor.go`.
  - *Modify* : `FibCPUGPU/internal/arch_test.go` (`+sysinfo, +protocol->oracle`, bijection inverse exacte), `FibCPUGPU/internal/cli/dispatch.go`, `FibCPUGPU/contracts/cli_contract_test.go` (`FM-04`, `FM-06`).
  - *Test* : `FibCPUGPU/internal/sysinfo/sysinfo_test.go`, `FibCPUGPU/internal/protocol/protocol_test.go`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/sysinfo` feuille pure ; `internal/protocol` importe uniquement `internal/oracle` (puis `internal/dag` dès `T11`, `GM-SYS-09`).
  - *Produces* :
    - `sysinfo` : `Probe(ctx) HostInfo`, `SelectRAMPolicy(memAvail, spillFlag, peakNeeded)` (`>= 33 Gio → "ram"`, `[23, 33) → "spill-odirect"`, `< 23 → exit 4` avec `mem_available_bytes=`/`required_bytes=`/`max_supported_n=`), `SelectVRAMTier(vramFree, maxN)` (expose dès `T03` les **`6` enums** `C(0-direct)`..`C(iii)` sous overhead `0,60 Gio`, `V_budget = min(0,92·free, free - 1 Gio)`, bornés aux `3` paliers locaux en `J0`–`J4` : `>= 13,0 → C(ii-b)`, `[11,0, 13,0) → C(i)`, `< required_in_vram(N) → C(iii)` ; `C(0)`/`C(i)+` déverrouillés en `T17`), `CheckDiskBudget(path, reqBytes, isRangeOrStride, forceLarge)` (`D_req` sans overflow `u64`, cap `10 Go` sans `--force-large`, `R_safe = max(10 %·F_free, 4 Gio)`, rejet dur `FAT32`/`G:`/`/mnt/g` → `exit 4` avec `disk_required_bytes=`/`disk_free_bytes=`/`requested_bytes=`/`free_bytes=`), `ResolveWorkers` + `ToWSLPath` (`wsl.exe -e` direct, zéro shell).
    - `protocol` : `ProtocolVersion = 3`, `MaxLineBytes = 2048`, `InitMsg` (porte `"plan_sha256":"<64 hex>"`, omet `"targets"` dès `--plan` / `item_count > 16`), `CommitItemMsg`, `ChallengeItemMsg`, `ProofItemMsg`, `DoneMsg` (avec champs `omitempty` pour `range`/`stride`/`stream` : `count`, `seed_ms`, `step_ms`, `last_bitlen`, `last_sci`, `total_bits`, `digest`, `fallback_bf512_count`, `sha256_file`), `RunSession` (Mode A `stdout` JSONL ; Mode B `stdout` flux brut + `--ipc-out <tmp_0600>` purgé en `defer`/signal ; `WAIT_INIT → (COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM)* → DONE` pour `calc`/`list` et `WAIT_INIT → DONE` pour `range`/`stride`/`stream` avec re-vérification Go `DoneMsg.last_bitlen == oracle.PredictedBitlenBinet(B')` avant `os.Rename`, `8` défis `oracle.SampleChallengePrimes`, `16` résidus `FastDoublingModPairUint64`, `cassini_ok && step_check_ok && tail_zero_ok`), `AtomicFileCommit` (`os.Rename` + `fsync(parent_dir)` uniquement post-`DONE`), écriture sécurisée `--plan <tmp.json>` (`0600 O_EXCL`).
- **Étapes TDD atomiques** :
  - [ ] `TestRAMPolicyAndDiskGuard` & `TestCheckDiskBudgetStreamAndZstd` (`sysinfo_test.go`) : seuils `33`/`23 Gio`, `--spill off` sous `29,4 Gio → exit 4` (`mem_available_bytes=`, `required_bytes=`, `max_supported_n=`), `SelectVRAMTier` (`13,0`/`11,0 Gio`, bornage local `J0`–`J4`), rejet `FAT32`/`G:`/`/mnt/g` sur `-o` (`> 4 Gio`) et tout `--spill-dir`, `D_req` `range 0..1B` sans overflow `u64` rejeté `< 50 ms`, `D_req` `stream` (`mod`, `sci-bin`, `sci` avec/sans `--zstd ÷ 2,0`, absence de `÷ 2,0` sur `--format bin --zstd`, `requested_bytes=`/`free_bytes=`), `--force-large` ne contourne jamais `R_safe` ni `FAT32`.
  - [ ] `TestProtocolV3StateMachineAndFaultInjection` (`protocol_test.go`) : session nominale `4` jalons (`<= 2 048 o`/ligne, `INIT` avec `plan_sha256` sans `"targets"`), flux unidirectionnel `INIT → DONE` (`range`/`stride`/`stream`) en Mode A et Mode B (`--ipc-out <tmp_0600>`, purge garantie) + rename atomique post-`DONE` ; injections de fautes rouge → vert (ligne `2 049 o`, `top_limb` erroné, résidu `PROOF` altéré 1 bit, `cassini_ok=false`, `step_check_ok=false`, `tail_zero_ok=false`, `DoneMsg.last_bitlen` faux, `DONE` prématuré, `item_index` hors ordre) → `ExitVerify (3)` avec préfixe `stderr` **`fibcpugpu: verification failed:`** et `0` fichier final + `.tmp`/`<tmp_ipc>` purgé.
  - [ ] `TestTimeoutAndSIGINTCleanupExit5` (`protocol_test.go` + `cli_contract_test.go`) : annulation `ctx` (`--timeout`) et `SIGINT` en cours de session → arrêt worker, suppression `.tmp` et `<tmp_ipc>`, retour **`exit 5`**.
  - [ ] `TestDoctorAndThetaN2GuardsCLI` (`cli_contract_test.go`, `FM-04`, `FM-06`) : `fibcpugpu doctor --json` (`schema_version=1`, `memory_mode_100b`, `zero_cu`, `ok:true → exit 0` et cas dégradé **`ok:false → exit 4`** avec JSON valide sur `stdout`) ; `fibcpugpu range 0..1B --format bin -o tmp.fibc` → `exit 4` (`< 50 ms`, `0` fichier) ; cible `G:\x.fibc` → `exit 4`.
  - [ ] Validation `GATE-J0` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check'` + rejeu `fibcpugpu-verify` (`FM-01`–`FM-06`) + revue `IA-R3` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add sysinfo probes, Theta(N^2)/FAT32 guards, IPC v3 and doctor (T03)`
- **Review Focus** : borne stricte `<= 2 048 o`/ligne (`INIT` `plan_sha256`), Mode B `--ipc-out`, `doctor ok:false → exit 4`, `exit 5` local nettoyant `.tmp`/`<tmp_ipc>`, rejet `FAT32`/`G:` non contournable.

---

### Jalon `J1` — Socle C++20 unifié et moteur `C5` complet (`range`, `stride`, `stream 0..100B`, `0 CU`)

#### `T04` — Socle C++20 `engines/common/*.hpp` (`SB→KA→T3`, `parallelSteal`), `build-cpu.ps1` et moteur `range` (`L1-Tiled`)
- **Prérequis** : `T03` (`GATE-J0` vert).
- **Files** :
  - *Create* : `FibCPUGPU/engines/common/{primes_3p64.hpp,garner_192.hpp,carry_2pass.hpp,mul_sub.hpp,parallel_steal.hpp,bump_arena.hpp,l1_tiled.hpp,fibc_io.hpp,protocol_jsonl.hpp,sha256_cpuid.hpp}`, `FibCPUGPU/engines/cpu/{Makefile,src/main.cpp,src/takahashi_cpu.cpp,src/range_l1tiled.cpp}`, `FibCPUGPU/scripts/{build-cpu-wsl.sh,build-cpu.ps1}` *(PS 5.1 ASCII 7 bits LF, MinGW-w64 liaison statique)*, `FibCPUGPU/internal/cli/{exec_worker.go,cmd_calc.go,cmd_range.go}`.
  - *Modify* : `FibCPUGPU/Makefile` (cible `build-cpu`), `FibCPUGPU/scripts/check-wsl.sh` (pré-contrôle `gmp.h`, contrôle `ldd` `0` `libgmp.so`/`libzstd.so`, repli `FibCPU` ELF temporaire), `FibCPUGPU/internal/cli/dispatch.go`, `FibCPUGPU/contracts/cli_contract_test.go` (`FM-07`, `FM-08` ; `FM-09` CLI déplacé en `T05`).
  - *Test* : `FibCPUGPU/engines/cpu/tests/{test_common_arith.cpp,test_mul_sub_gmp.cpp,test_l1tiled_range.cpp,test_protocol_cpu.cpp}`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : IPC JSONL v3 (`T03`, Mode A et Mode B `--ipc-out`), `"FIBC"` v1 (`T02`), gardes pré-vol `sysinfo` (`T03`).
  - *Produces* : `build/fibcpugpu-cpu` (WSL2 `g++ 13.3.0`) et `build/fibcpugpu-cpu.exe` (Windows MinGW-w64 `g++ 16.2.0` via `scripts/build-cpu.ps1`, `-static -static-libgcc -static-libstdc++ -Wl,-Bstatic -lpthread` + gardes `#ifdef _WIN32` dans `fibc_io.hpp`/`protocol_jsonl.hpp` réservant les API POSIX `O_DIRECT`/`posix_fallocate`/`ftruncate`/`pread`/`pwrite`/`fsync` à Linux/WSL ; périmètre Windows natif sans spill soumis à confirmation utilisateur), flags communs `-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread -Wall -Wextra -Werror` (zéro `-msha`/`-mavx512*`) ; cibles `engines/cpu/Makefile` (`all`, `test`) ; API `fib::parallel_steal`, `fib::BumpArena` (`save`/`restore`, capacité `>= 32n + 4096`, assertion dure `remaining() >= need`), `fib::mul_adaptive` / `sqr_adaptive` (`SB → KA 32/48 → Toom-3 384/512`, `a² ‖ c²` borné à **`[512, 8 192)` limbes sur `> 16` cœurs et désactivé sinon `[PROJETÉ]`**, zéro raccourci `1-mul`), `fib::garner_192_inplace`, `fib::carry_2pass_parallel`, `fib::AlignedDirectWriter` (`Ordered Ring Buffer` `2P` slots `4 Mio` alignés `4 Kio`, `O_DIRECT` + `ftruncate` + repli `EINVAL` sous Linux/WSL), `fib::sha256_dispatch` (`__builtin_cpu_supports("sha")`), `fib::l1_tiled_range` (`S=1024, K=256`, `uint8_t carries[256]`, `seed_ms` + `step_ms`, `range --format <none|bin|sci|digest>` avec projection canonique $\text{val}_k = \text{splitmix64}(\text{bitlen}) \oplus \bigoplus_{i=0}^{L-1} \text{splitmix64}(i \oplus \text{splitmix64}(\text{limbs}[i]))$, `val_0 = 0`, accumulateur `uint64_t acc[K]` `2 Kio` en L1d, validation `top_limb` et `last_bitlen == PredictedBitlenBinet(B')`).
- **Étapes TDD atomiques** :
  - [ ] `test_common_arith` (`-lgmp`, tests WSL seuls) : `p1/p2/p3` mulmod (`100k` paires limites), `garner_192` + `carry_2pass` sur `4 096` vecteurs dont saturés `0xffffffffffffffff`, `sha256_cpuid` (SHA-NI == scalaire forcé vs NIST), Miller–Rabin 7 bases (Sinclair 2011), `advanceUint64Prefix` (`<= 92` intérieur / `<= 93` final, `0` calcul `F(94)` `u64`), `BumpArena` (`save`/`restore`, assertion dure `remaining() >= need`, `0` réallocation sur Toom-3 imbriqué).
  - [ ] `test_mul_sub_gmp` : parité `0` écart vs `GMP mpn_mul_n`/`mpn_sqr`/`mpz_fib2_ui` (`SB`, `KA`, `Toom-3` multi-niveaux sur `0xffffffffffffffff`), `takahashiCombine` 1-passe + `±2` $O(1)$ (`2-sqr` + Cassini), non-régression `a² ‖ c²` (`F(100K) < 0,20 ms`).
  - [ ] `test_l1tiled_range` : (1) `L1-Tiled` 24T parité octet par octet `1000000..1002000` contre `FibCPU` (`FM-08`) et `--tile-s`/`--tile-k` ; (2) projection exacte `val_k` (`range --format digest`) vérifiée sur vecteurs épinglés (`F(200) → 0xb48a27683ce87c81`, flip bit 64 → `0x8ab435a353a8733e` `35/64` b ; `range 0..100` → `333619808cff5251 / b7eb922561bfad01 / 08f1cd11d953930b`, `swap(93,94)` `27/64` b ; `range 90..100` → `576867a322b1835b / 337126e3bf1a3165 / 6bcbbcd75da41d10`) ; (3) `AlignedDirectWriter` (`O_DIRECT` + `ftruncate` exact) ; (4) banc C++ `L1-Tiled` 24T sur **paire synthétique pré-amorcée de `10 847 530` limbes (`1B`)** → débit `>= 3 500 t/s` sur `step_ms` (l'exécution CLI `FM-09` passe en `T05` une fois `ntt_cpu_3p64.hpp` créé).
  - [ ] `test_protocol_cpu` + `FM-07`, `FM-08` : `build/fibcpugpu calc {0,1,2,93,94,1000,1M} --engine cpu --format bin --json` et `build/fibcpugpu range 1000000..1002000 --format bin|digest --json` (indices littéraux sans `+`, Mode A et Mode B `--ipc-out`) → parité SHA-256 `FibCPU` (Windows `../FibCPU/fibcalc.exe`, WSL ELF temporaire), `verified=true`, `cassini_ok=true`, `objdump` `0` `zmm`, `ldd` `0` `libgmp.so`/`libzstd.so`.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1` + `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cpu check && make -C engines/cpu test && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add C++20 common headers, build-cpu.ps1, SB-KA-Toom3, parallelSteal and L1-Tiled range (T04)`
- **Review Focus** : capacité `BumpArena >= 32n + 4096` sur Toom-3 imbriqué ; zéro `-msha` statique ; `0` `libgmp.so`/`libzstd.so` sur `build/fibcpugpu-cpu` ; `a² ‖ c²` limité à `[512, 8 192)` sur `> 16` cœurs ; `val_k` arrêté strictement à `i < L_k`.

#### `T05` — Mode `stride` (`A..B --step Δ`, 4 régimes $Q^\Delta$), `TransformCache REV-14`, `ntt_cpu_3p64.hpp` et `FM-09`
- **Prérequis** : `T04` *(parallélisable avec `T06` hors intégration finale `main.cpp`/`Makefile`)*.
- **Files** :
  - *Create* : `FibCPUGPU/engines/common/{transform_cache.hpp,ntt_cpu_3p64.hpp}`, `FibCPUGPU/engines/cpu/src/stride_qdelta.cpp`, `FibCPUGPU/internal/cli/cmd_stride.go`.
  - *Modify* : `FibCPUGPU/engines/cpu/{Makefile,src/main.cpp,src/takahashi_cpu.cpp}` (déclaration cible `test-stride`, câblage `ntt_cpu_3p64.hpp` pour l'amorçage `F(1B)`), `FibCPUGPU/internal/cli/dispatch.go`, `FibCPUGPU/contracts/cli_contract_test.go` (`FM-09`, `FM-10`).
  - *Test* : `FibCPUGPU/engines/cpu/tests/test_stride_cache.cpp`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `mul_sub.hpp`, `l1_tiled.hpp`, `parallel_steal.hpp`, `bump_arena.hpp`, `fibc_io.hpp`, `primes_3p64.hpp`, `garner_192.hpp`, `carry_2pass.hpp` (`T04`).
  - *Produces* : `fib::NttCpu4Step` (`ntt_cpu_3p64.hpp`, NTT 4-step 3×64b radix-4 Goldilocks/Montgomery sans `%`, seuil `8 192` limbes 24T / `32 768` 1T) ; `fib::TransformCache` (`REV-14`, LRU thread-safe, clé 64b `splitmix64(domain_tag, prime_id, delta_or_node_id, ntt_len)`, `0` alloc clé, lecture seule `std::span<const uint64_t>`, cap `<= 512 Mio`) ; **récurrence vectorielle asymétrique à 3 produits** (`M1 = F(Δ)·(a + b)`, `M2 = F(Δ - 2)·a`, `M3 = F(Δ - 1)·b`, `a' = M1 - M2`, `b' = M1 + M3`, distincte de la référence `FibCPU` `isFibSymMatrix` `p1,p2,p3` conservée dans `GM-FIBCPU-02`) ; aiguillage 4 régimes (`GM-STREAM-03`) : `Δ=0 → exit 2`, `Δ>B-A → {F(A)}`, `[1,12] → L1-Tiled`, `[13,92] → M1,M2,M3` scalaire 1-limbe fusionné 1-passe (`F(92) < 2^63`, `0` alloc), `>=93` & $L_\Delta < 0{,}5 L_B^{0{,}8}$ ($M \ge 4P$) → `M1,M2,M3` sur `NttCpu4Step` avec `TransformCache REV-14` sur `{F_hat(Δ-2), F_hat(Δ-1), F_hat(Δ)}` (`2` NTT avant + `3` NTT inverses = `5` NTT/saut), sinon Fast Doubling // ; `stride --format <none|bin|sci|digest>` (`seed_ms` + `step_ms`, Mode A / Mode B `--ipc-out`).
- **Étapes TDD atomiques** :
  - [ ] `test_stride_cache` (rouge → vert) : éviction LRU sous cap réduit (`4 Mio`) puis `512 Mio`, séparation de domaine `(domain_tag, prime_id, id, ntt_len)`, concurrence 24T sous `-fsanitize=thread` (zéro race), banc caché exact (`base = 2M`, `Δ = 100K`, `10` sauts, `N = 40 960 >= 8 192`, appel direct noyau `Q^Δ` NTT ou `P = 1`) vérifiant `hits=27, misses=3` et gain mesuré `>= +15 %`.
  - [ ] Parité `100 %` bit-à-bit vs `GMP mpz_fib_ui` sur `0..100K` pour `Δ ∈ {1, 2, 12, 13, 47, 92, 93, 94, 250, 1000, 2000, 20000}` (exerçant les 4 régimes y compris Régime 3 multi-points `Δ = 20 000` `L_Δ = 217 >= 134,06` et `Δ = 2 000` `M = 51 < 96`) + cas limites (`A=B=0`, `Δ>B-A`, `A=90..100, Δ=13`), parité `ntt_cpu_3p64` vs `GMP mpn_sqr` sur motif saturé `0xffffffffffffffff`, et vecteur `stride 0..100 --step 7 --format digest` (`1f4fd5945b70f992 / a8c6583a35e87936 / faebb807e0da4a4c`).
  - [ ] Contrats CLI **`FM-09`** & **`FM-10`** (`cli_contract_test.go`) : `build/fibcpugpu range 1000000000..1000004096 --format none --json` (amorcé par `ntt_cpu_3p64.hpp`, `last_bitlen = 694244757`, débit `>= 3 500 t/s` mesuré sur `step_ms`, `compute_ms = seed_ms + step_ms`) ; `build/fibcpugpu stride 0..100K --step Δ` (`Δ ∈ {1, 12, 13, 92, 93, 1000, 2000, 20000}`, `exit 0`), `Δ=0 → exit 2`, garde $\Theta(N^2)$ `exit 4` sur `stride --format bin`.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1` + `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cpu && make -C engines/cpu test-stride && make check && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): implement 4-regime stride Q^Delta, TransformCache REV-14, CPU 3x64b NTT and FM-09 (T05)`
- **Review Focus** : `Δ = 1` reste en Régime 1 (`F(Δ-2)` jamais évalué) ; à `Δ = 93`, `M1,M2,M3` n'emploie que `{F(91), F(92), F(93)}` (jamais `F(94)` — seul `advanceUint64Prefix` évite `F(94)` `u64`) ; immutabilité des spectres cachés (`std::span<const uint64_t>`).

#### `T06` — Moteur `sci-stream` `P=1..34` (`Q64.64`/`Q116.76` + `BF512`), digest 3-hash et `"FIBS"`/`"FIBM"` v1
- **Prérequis** : `T02`, `T03`, `T04` *(parallélisable avec `T05`)*.
- **Files** :
  - *Create* : `FibCPUGPU/engines/common/{pow10_inv_tbl.hpp,sci_stream.hpp,digest_3hash.hpp,stream_formats.hpp}`, `FibCPUGPU/engines/cpu/src/stream_cpu.cpp`, `FibCPUGPU/internal/cli/{cmd_stream.go,cmd_stream_test.go}`.
  - *Modify* : `FibCPUGPU/engines/cpu/{Makefile,src/main.cpp}`, `FibCPUGPU/internal/protocol/{messages.go,session.go}` (finalisation champs `omitempty` `stream` + Mode B `--ipc-out`), `FibCPUGPU/internal/cli/dispatch.go`, `FibCPUGPU/Makefile`, `FibCPUGPU/scripts/check-wsl.sh` (déclaration explicite de l'option `--stream-cpu`), `FibCPUGPU/contracts/cli_contract_test.go` (`FM-11`, `FM-14`, `FM-15`).
  - *Test* : `FibCPUGPU/engines/cpu/tests/{test_sci_stream.cpp,test_stream_formats.cpp}`, `FibCPUGPU/internal/cli/cmd_stream_test.go`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/fibc` (`ValidateFIBS`/`FIBM`, `NewZstdWriter`), `internal/oracle` (`SplitMix64`, `StreamDigest`, `MergeDigest3Hash`), `internal/sysinfo` (`CheckDiskBudget`), `engines/common/{parallel_steal,sha256_cpuid,fibc_io,protocol_jsonl}.hpp`.
  - *Produces* : `__host__ __device__` `BF<4>` 256b + `__noinline__ tiebreak_bf512` (`BF<8>` 512b), table `INV_POW10_2J` (`40 × 512` bits, pré-vol explicite **`N <= 5,26T`** en `sci-stream` → `exit 2` ou `exit 4` au-delà), `Q64.64` (`u128`, `P <= 18`, `E_BOUND = 2^22`), `Q116.76` (`u192`, `19 <= P <= 34`, `E_BOUND = 2^24`), `L_anchor = 65 536`, division magique `0xcccccccccccccccdULL`, projections 3-hash canoniques (`GM-STREAM-07`, constante `0x9e3779b97f4a7c15ULL`, `q_hi = q_k >> 64`, `q_lo = uint64(q_k)`, `crt2x32 = (r1 << 32) | r2`, addition modulaire `carry-safe` `u128`/`_addcarry_u64` si `M > 2^63`), sérialiseurs LE explicites `"FIBS"`/`"FIBM"` v1 (`e_out` post-arrondi, `word_bytes` strict, `SHA-256` pré-padding + `O_DIRECT`/`ftruncate`), `fibcpugpu stream A..B` (Mode A `-o` sans `--zstd` ; Mode B `stdout` + `--ipc-out` quand `-o` absent ou `--zstd` actif sur `--format sci` → `0` `.tmp` non compressé ; rejet `exit 2` sur `--zstd` avec `digest|sci-bin|mod`, `--modulus 0|1`, `--precision` + `--modulus` simultanés sous `digest`).
- **Étapes TDD atomiques** :
  - [ ] `TestSciStreamPrefixAndFormat` (C++) : `n=0 → "0"`, `F(10)=55 → "6e+01"` (`P=1`), exposant `>= 2` chiffres, exact `0..250` pour `P ∈ {1, 7, 15, 34}`, borne pré-vol `N <= 5,26T`.
  - [ ] `TestSciStreamParityFibCPU` (`FM-11`) : `fibcpugpu stream 0..50000 --engine cpu --format sci --precision P` (Mode B `stdout` + `--ipc-out`) vs `FibCPU` (Windows `../FibCPU/fibcalc.exe`, WSL ELF temporaire `go build -C ../FibCPU -o "${TMP_DIR}/fibcalc"`) (`P ∈ {1, 7, 15, 34}`) → **`0/200 004` divergences**.
  - [ ] `TestSciStreamBinet100BAndForcedBF512` (C++) : **`0/14 240` divergences** vs oracle Binet 250 déc. (`1M..100B`, rollovers `n=86 974 243 384`, `100 000 119 047`, quasi-demi-points `100 000 012 426`, `87 082 381 724`, `86 529 681 780`) + `205/205` déclenchements forcés `tiebreak_bf512`.
  - [ ] `TestDigest3HashCPUInvarianceAndPermutation` : `CPU 1T == 4T == 12T == 24T` sur `0..10^8` `mod 2^64` (`5e63c8710f048701 / ac5626fcced45757 / bcd2c465d15cc36b`) + modules personnalisés `P` (`P = 1000000007`, `P = 65537 <= 2^32`, `P = 2^64-59 > 2^63` carry-safe, `P ∈ {0, 1} → exit 2`) ; `swap(F(1000), F(1001))` bascule `37/64` bits de `indexed_mix_xor64` ; `stream --format digest` seul (`mod 2^64`, `precision: null`) vs `--format digest --precision 7` (`sci`, `modulus: null`).
  - [ ] `TestFIBSAndFIBMRoundTripCorruptionAndGuards` (`FM-14`, `FM-15`) : aller-retour `C++ O_DIRECT+ftruncate → Go verify` pour `"FIBS"` (`P=7` `1 000` termes + `P=34` `16 o` + bloc enjambant `n=86 974 243 384` `P=7` + bloc démarrant à `86 974 243 384` + bloc partiel `count % 64 != 0` + segment `start > 0`) et `"FIBM"` (`2^64`, `10^9+7` `w=4`, `2^61-1`, `crt2x32`, custom `P <= 2^32` `w=4` et `P = 2^64-59` `w=8`), aller-retour `stream 0..50000 --format sci --zstd -o out.sci.zst` + `zstd -dc` (`0` `.tmp` non compressé), corruption 1-bit → `exit 3`, `--zstd` sur `digest|sci-bin|mod` → `exit 2`, `stream 0..100B --format sci-bin -o big.fibs` → `exit 4` (`disk_required_bytes=`, `0` fichier).
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1` + `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cpu check && ./scripts/check-wsl.sh --stream-cpu'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add sci-stream Q64.64/Q116.76+BF512, 3-hash digest, FIBS/FIBM v1 and CPU stream (T06)`
- **Review Focus** : `delta_exp10_mask` et `start_exp10` sur `e_out` post-arrondi ; Mode B `--ipc-out` `0` `.tmp` non compressé sous `--zstd` ; `SHA-256` pré-padding `4 Kio` ; addition modulaire `carry-safe` pour `P > 2^63` ; zéro `STREAM_DONE` hors `DONE`.

#### `T07` — Moteur `stream` GPU CUDA (`BlockAdd`, `Leapfrog Q^32`, `smem 32×33`, `0..100B`) et audit `J1`
- **Prérequis** : `T06` (et `T05` avant clôture `GATE-J1`).
- **Files** :
  - *Create* : `FibCPUGPU/engines/cuda/Makefile` *(créé dès `T07` ; cibles `all`, `check-ptxas-spill`, `test-stream`)*, `FibCPUGPU/scripts/build-cuda-wsl.sh` *(créé dès `T07` ; préfixe `PATH="/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:${PATH}"`)*, `FibCPUGPU/engines/cuda/src/{main.cu,stream_mod.cu,stream_sci.cu,stream_cuda_driver.cu}`, `FibCPUGPU/engines/cuda/tests/test_stream_cuda.cu`, `FibCPUGPU/docs/audits/j1-stream.md`.
  - *Modify* : `FibCPUGPU/internal/cli/cmd_stream.go` (bascule `--engine auto` : `count >= 10^7` + GPU présent → `cuda-stream`), `FibCPUGPU/Makefile` (cible `build-cuda`), `FibCPUGPU/scripts/check-wsl.sh` (`PATH` CUDA + `ldd`), `FibCPUGPU/contracts/cli_contract_test.go` (`FM-12`, `FM-13`), `FibCPUGPU/CONTEXT.md` (`J1→J2`).
  - *Test* : `FibCPUGPU/engines/cuda/tests/test_stream_cuda.cu`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `engines/common/{pow10_inv_tbl,sci_stream,digest_3hash,stream_formats,fibc_io,protocol_jsonl}.hpp` (`T06`, zéro duplication mathématique).
  - *Produces* : `build/fibcpugpu-cuda` (`--cudart static`, `sm_75;80;89;90;120 + compute_90`, `0` `libcudart.so` / `libcufft.so` / `libgmp.so` / `libzstd.so`) avec `kernel_mod_blockadd_digest`, `kernel_mod_leapfrog32_vram` (`0 o` smem), `kernel_mod_leapfrog32_digest`, `kernel_sci_dec_u128`, `kernel_sci_dec_u192` (`__noinline__ tiebreak_bf512`), `kernel_sci_blockadd_smem_transpose` (`32×33`, `33,8 Kio` smem), émettant `INIT → DONE` (`protocol_version = 3`, Mode A / Mode B `--ipc-out`).
- **Étapes TDD atomiques** :
  - [ ] `TestCudaPtxasZeroSpill` : `nvcc -std=c++20 -O3 --cudart static --ptxas-options=-v` → `0 bytes stack frame, 0 bytes spill stores, 0 bytes spill loads` sur tous les noyaux chauds `kernel_mod_*` et `kernel_sci_*`, et `ldd` sans `libcudart.so`/`libcufft.so`/`libgmp.so`/`libzstd.so`.
  - [ ] `TestCudaStream7WayParity` (`FM-12`) : sur `0..10^8` (`2^64`, `10^9+7`, `2^61-1`, `crt2x32` + modules personnalisés `P <= 2^32` et `P = 2^64-59`), identité bit-à-bit `{xor64, sum64, indexed_mix_xor64}` ; la CLI `FM-12` compare `CPU 1T` (`--threads 1`) vs `CPU 24T` (`--threads 24`) vs `CUDA`, tandis que `test_stream_cuda.cu` prouve la parité 7-voies complète (`CPU 1T/4T/12T/24T`, `GPU BlockAdd 256×128`, `1024×256`, `GPU Leapfrog Q^32 1024×256` : `5e63c8710f048701 / ac5626fcced45757 / bcd2c465d15cc36b`).
  - [ ] `TestCudaSciStreamParityAndForcedBF512` : `10^8` termes à `1B` (`P=7` et `P=34`) `CPU 24T == GPU-128 == GPU-256` (`mix = 50190513c57b2f3f` / `6cafd36409d07196`, `fallback_bf512_count == 0`) + parité GPU `tiebreak_bf512` forcé sur `n=86 974 243 384`.
  - [ ] `TestCudaVramCoalescingAndFileParity` (`test_stream_cuda.cu`) : `mod 2^64` brut `0..100B < 50 ms` ; saturation GDDR7 **`>= 750 Go/s` (cible `> 800 Go/s`)** sur `Leapfrog Q^32` (`1B × u64 = 8,00 Go`, `0 o` smem) **et** sur `kernel_sci_blockadd_smem_transpose` (`smem 32×33`) ; `stream 0..10K --engine cuda --format sci-bin|mod` SHA-256 fichier identique à `--engine cpu`.
  - [ ] `TestCudaStream100BPerfGate` (`FM-13`) : `fibcpugpu stream 0..100B --format digest --modulus 2^64 --json` → `compute_ms < 450 ms` ; `--precision 7` → **`compute_ms < 2 000 ms`** ; `--precision 34` → `compute_ms < 3 500 ms`, `fallback_bf512_count == 0`.
  - [ ] Validation `GATE-J1` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cuda check && ./scripts/check-wsl.sh'` + `docs/audits/j1-stream.md` + rejeu `fibcpugpu-verify` (`FM-01`–`FM-15`) + revue `IA-R3` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add CUDA stream kernels BlockAdd/Leapfrog Q^32 and J1 audit (T07)`
- **Review Focus** : `__noinline__` impératif sur `tiebreak_bf512` (`0` spill PTX) ; `PATH` `/usr/local/cuda-13.0/bin` dans `build-cuda-wsl.sh` ; portes `mod` brut `< 50 ms`, `P=7 < 2 000 ms` et GDDR7 `Leapfrog` + `smem 32×33`.

---

### Jalon `J2` — Moteur exact `C3` (`cuda-3p64`) `1B..100B` local, politique RAM `O_DIRECT` et repli `C2` (`0 CU`)

#### `T08` — Noyaux CUDA NTT 3×64 bits (`p1` Goldilocks, `p2`/`p3` Mont, Winograd-5, radix-3, sentinelle)
- **Prérequis** : `T03`, `T07` (`GATE-J1` vert).
- **Files** :
  - *Create* : `FibCPUGPU/engines/cuda/include/{primes_device.cuh,ntt_3p64.cuh}`, `FibCPUGPU/engines/cuda/src/ntt_3p64.cu`, `FibCPUGPU/engines/cuda/tests/test_ntt_3p64.cu`.
  - *Modify* : `FibCPUGPU/engines/cuda/Makefile` (cibles `ntt_3p64.o`, `test-ntt`, `check-ptxas-spill`), `FibCPUGPU/scripts/build-cuda-wsl.sh`.
  - *Test* : `FibCPUGPU/engines/cuda/tests/test_ntt_3p64.cu`.
- **Interfaces** :
  - *Consumes* : `engines/common/{primes_3p64.hpp,garner_192.hpp,carry_2pass.hpp}` (`T04`), `engines/cuda/Makefile` (`T07`).
  - *Produces* : `k_reduce_and_zero`, `k_ntt_col_sub`, `k_row_radix5_head`, **`k_row_radix3_head`**, `k_row_col`, `k_row_sqr_roundtrip_1024` (`8,25 Kio` smem), `k_row_mul_pointwise`, `k_check_tail_zero(d_buf, 2*L, N, d_flag)` ; twiddles hybrides avec **`d_tw_m[m_row/2]` alloué dynamiquement** (`65 536 o` jusqu'à `5·2^28`, `131 072 o` à `3·2^30`, `262 144 o` à `3·2^31`) + `c_omega_pow[2][4][256]` (`16 384 o`) + `c_r5` (`40 o`) + **`c_r3` (`16 o` : `w3, w3^2`)** pré-convertis `×R` ; `cuda3p::NttContext` supportant `{2^k, 3·2^k, 5·2^k}` jusqu'à `5·2^28` (`10,00 Gio`) en local (extensible `3·2^30`/`3·2^31` en `T12`/`T17`), modes **`C(ii-b)`** (`5·2^27` 2-buf + `d_in` + `0,60 Gio` = **`12,62 Gio`** `[VÉRIFIÉ]`) et **`C(i)`** (`5·2^28` 1-buf + `0,60 Gio` = **`10,60 Gio`** `[VÉRIFIÉ]`).
- **Étapes TDD atomiques** :
  - [ ] `check-ptxas-spill` : `nvcc -std=c++20 -O3 --cudart static --ptxas-options=-v` → `0` spill stores/loads sur tous les noyaux NTT `sm_120` (dont `k_row_radix3_head`).
  - [ ] Test GPU `100k` mulmod : `p1` Goldilocks PTX, `p2`/`p3` Montgomery `c_128`-safe (`addc.u64` + `+eps_j`), `0` écart vs `__uint128_t` sur `0, 1, p-1, 2^63-1, 2^63`.
  - [ ] Parité bit-à-bit vs `GMP mpn_sqr` & `mpn_mul_n` à $N \in \{5\cdot 2^{20}, 5\cdot 2^{22}, 3\cdot 2^{20}, 2^{20}\}$ (direct + Karatsuba `C(ii-b)` + radix-3 `k_row_radix3_head`) sur motif **saturé `0xffffffffffffffff × L`** (`0` écart) — socle **`FM-16` *(noyaux NTT)***.
  - [ ] Test rouge → vert sentinelle `k_check_tail_zero` : `flag == 0` nominal, `flag == 1` sur injection 1-bit à `d_buf[N-13]`.
  - [ ] Benchmark débit RTX 5080 jusqu'à `5·2^28` (`10,00 Gio`) : assert **`>= 150 G-papillons/s`**.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cuda check && make -C engines/cuda check-ptxas-spill test-ntt && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add CUDA sm_120 3x64b Winograd-5 and radix-3 NTT kernels with sentinel (T08)`
- **Review Focus** : capture `c_128` PTX sur `p2`/`p3 > 2^63` testée sur `0xffffffffffffffff` ; allocation dynamique `d_tw_m` et constante `c_r3` (`16 o`) ; zéro conversion de domaine `to_mont`/`from_mont` sur `d_buf`.

#### `T09` — Pipeline asynchrone 3 étages, politique RAM `"spill-odirect"` et moteur `C2` CPU (`--engine auto = 100M`)
- **Prérequis** : `T04`, `T05`, `T08`.
- **Files** :
  - *Create* : `FibCPUGPU/engines/common/odirect_spill.hpp` *(garde `#ifdef _WIN32` réservant le spill `O_DIRECT` à Linux/WSL)*, `FibCPUGPU/engines/cuda/src/{pipeline_3stage.cu,takahashi_cuda.cu}`, `FibCPUGPU/engines/cpu/src/calc_c2_ntt.cpp`, `FibCPUGPU/engines/cuda/tests/test_pipeline_spill.cu`, `FibCPUGPU/engines/cpu/tests/test_ntt_cpu_c2.cpp`.
  - *Modify* : `FibCPUGPU/engines/cuda/{Makefile,src/main.cu}`, `FibCPUGPU/engines/cpu/{Makefile,src/main.cpp}`, `FibCPUGPU/internal/cli/{exec_worker.go,cmd_calc.go}`, `FibCPUGPU/contracts/cli_contract_test.go` (`FM-16`–`FM-20`).
  - *Test* : `FibCPUGPU/engines/cuda/tests/test_pipeline_spill.cu`, `FibCPUGPU/engines/cpu/tests/test_ntt_cpu_c2.cpp`, `FibCPUGPU/internal/cli/cli_test.go`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `NttContext` (`T08`), `ntt_cpu_3p64.hpp` (`T05`), `garner_192`/`carry_2pass`/`parallel_steal`/`fibc_io`/`protocol_jsonl` (`T04`), `internal/protocol` & `internal/sysinfo` (`T03`).
  - *Produces* : `fib::ODirectSpillFile` (blocs `64 Mio` alignés `4 Kio`, `posix_fallocate` obligatoire, `unlink` garanti sur sortie/`SIGINT`/`EPIPE`, rejet `FAT32`/`/mnt/g` → `exit 4`) ; `cuda3p::Pipeline3Stage` (`StreamCompute(p[j+1]) ‖ StreamDMA(p[j], ring pinné 256 Mio) ‖ 24T CPU Garner 192b in-place + Takahashi + SHA-NI + O_DIRECT`, sélection unifiée sous overhead `0,60 Gio` : **`V_budget >= 13,0 Gio → C(ii-b)` (`12,62 Gio`), `[11,0, 13,0) Gio → C(i)` (`10,60 Gio`), `< required_in_vram(N) → C(iii)`** [`T12`], contrôle `top_limb` pré-`COMMIT`, interdiction $a^2 \parallel c^2$ CPU/GPU) ; moteur `C2` (`calc_c2_ntt.cpp` sur `ntt_cpu_3p64.hpp`) ; routage `resolveEngine` (`--engine auto` : `calc`/`list` → `cuda` dès **`N >= 100M`**, `stream` dès `>= 10M`).
- **Étapes TDD atomiques** :
  - [ ] `test_ntt_cpu_c2` : parité `0` écart vs `GMP`/`FibCPU` (`1M`, `10M`, `100M`), `parallelSteal` > `static` (`>= +10 %`), et `fibcpugpu calc 10B --engine cpu --json` → SHA-256 `725499faec5b`, `verified=true` (`FM-20`).
  - [ ] `test_pipeline_spill` : `1 Gio` `O_DIRECT` + `posix_fallocate` en concurrence GPU DMA → `Δ Cached <= 32 Mio` (`/proc/meminfo`), `memcmp == 0`, `0` `.spill` résiduel.
  - [ ] Tests d'injection de fautes IPC (`FM-19`) & annulation locale (`TestTimeoutAndSIGINTCleanupExit5`) : fautes `COMMIT`/`PROOF`/`tail_zero_ok=false`/`top_limb` → **`exit 3`** (`fibcpugpu: verification failed:`, `0` `.fibc`) ; `--timeout`/`SIGINT` → **`exit 5`** (`0` `.tmp`/`<tmp_ipc>`/`.spill`).
  - [ ] `TestResolveEngineAutoThreshold` (`cli_test.go`) : `calc 10M → cpu`, `calc 99M → cpu`, `calc 100M → cuda`, `list 1M,50M → cpu`, `list 1M,100M → cuda`, `stream 0..10M → cuda`.
  - [ ] Certification locale `FM-16`–`FM-18` : `calc 10B` (parité `725499faec5b`), `calc 50B`, `calc 100B --spill on` (`memory_mode="spill-odirect"`, pic RSS **`<= 21,0 Gio`**, `0` `.spill`, `verified=true`, `tail_zero_ok=true`), et `calc 100B --spill off` sous `< 33 Gio` → **`exit 4`** (jetons `stderr` `mem_available_bytes=`, `required_bytes=`, `max_supported_n=`, `requested_bytes=`, `free_bytes=`).
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1` + `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build build-cpu build-cuda check && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add 3-stage CUDA pipeline, O_DIRECT spill, C2 CPU NTT and 100M auto routing (T09)`
- **Review Focus** : synchronisation `cudaEventSynchronize` sur ring pinné `256 Mio` ; `posix_fallocate` obligatoire ; borne `<= 21,0 Gio` RAM ; `0` fichier `.spill`/`.tmp` après `SIGINT`/`exit 5`.

#### `T10` — Audit certifié `1B..100B` local (`"ram"` vs `"spill-odirect"`) et clôture `J2`
- **Prérequis** : `T09`.
- **Files** :
  - *Create* : `FibCPUGPU/docs/audits/j2-cuda-100b.md`.
  - *Modify* : `FibCPUGPU/CONTEXT.md` (`J2→J3`, index minimal `IA-R5`).
  - *Test* : rejeu complet `.agents/skills/fibcpugpu-verify/SKILL.md` (`FM-01`–`FM-20`).
- **Interfaces** :
  - *Consumes* : `build/fibcpugpu(.exe)`, `build/fibcpugpu-cpu(.exe)`, `build/fibcpugpu-cuda`, `../FibCPU/fibcalc.exe` (Windows) ou ELF temporaire WSL `go build -C ../FibCPU -o "${TMP_DIR}/fibcalc"`, `../FibGPU/build/fibgpu`.
  - *Produces* : rapport `docs/audits/j2-cuda-100b.md` 100 % `[MESURÉ]` (`compute_ms`/`verify_ms`/`wall_ms`, `VmHWM <= 21,0 Gio` en `"spill-odirect"`, `nvidia-smi` VRAM `< 13,51 Gio`, `Δ Cached <= 32 Mio`, tailles IPC `< 2 Ko`, $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`, parité SHA-256 `1M..10B`, preuves certifiées `50B` et `100B` `"spill-odirect"` et `"ram"` si `>= 33 Gio`).
- **Étapes TDD / vérification atomiques** :
  - [ ] Rejouer la matrice de parité SHA-256 `1M`, `10M`, `100M`, `1B`, `10B` (CPU & CUDA vs `FibCPU`/`FibGPU`) + `verify --parity` (`100M`).
  - [ ] Exécuter `calc 1B, 10B, 50B, 100B` (`--spill on`, et `--spill off` si `MemAvailable >= 33 Gio`) avec capture `/usr/bin/time -v`, `/proc/meminfo`, `nvidia-smi`, JSON et contrôle `0` `.tmp`/`<tmp_ipc>`/`.spill` résiduel.
  - [ ] Validation `GATE-J2` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'` + rejeu intégral `fibcpugpu-verify` (`FM-01`–`FM-20`) sur binaire compilé + revue indépendante *Builder ≠ Grader* (`IA-R3`) consignée dans `docs/audits/j2-cuda-100b.md` → **PASS**.
- **Commit cible** : `docs(fibcpugpu): archive certified J2 local 1B-100B audit and advance CONTEXT to J3 (T10)`
- **Review Focus** : zéro chiffre projeté déguisé en mesuré ; présence des commandes exactes et sorties brutes (`IA-R1`).

---

### Jalon `J3` — Ordonnanceur `C4` (`Milestone DAG`), repli `C(iii)` Bailey et `fibcpugpu bench` (`0 CU`)

#### `T11` — Planificateur `Milestone DAG` (`C4`, `localFFTCache`) et `fibcpugpu list`
- **Prérequis** : `T09` (`GATE-J2` vert ; parallélisable avec `T12` hors 2 lignes de dispatch dans `main.cu`/`pipeline_3stage.cu`).
- **Files** :
  - *Create* : `FibCPUGPU/internal/dag/{doc.go,planner.go,liveness.go,plan_wire.go,offsets.go,dag_test.go}`, `FibCPUGPU/internal/cli/cmd_list.go`, `FibCPUGPU/engines/common/dag_executor.hpp`, `FibCPUGPU/engines/cpu/tests/test_dag_ops.cpp`, `FibCPUGPU/engines/cuda/tests/test_dag_ops.cu`.
  - *Modify* : `FibCPUGPU/internal/arch_test.go` (`+dag, protocol->{dag,oracle}`, bijection inverse exacte), `FibCPUGPU/engines/cuda/src/{main.cu,pipeline_3stage.cu}`, `FibCPUGPU/engines/cpu/src/{main.cpp,calc_c2_ntt.cpp}`, `FibCPUGPU/engines/{cpu,cuda}/Makefile`, `FibCPUGPU/internal/cli/dispatch.go`, `FibCPUGPU/contracts/cli_contract_test.go` (`FM-21`, `FM-22`).
  - *Test* : `FibCPUGPU/internal/dag/dag_test.go`, `FibCPUGPU/engines/cpu/tests/test_dag_ops.cpp`, `FibCPUGPU/engines/cuda/tests/test_dag_ops.cu`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/dag` feuille pure Go stdlib ; `internal/cli/cmd_list.go` compose `dag` + `sysinfo` + `protocol` + `oracle` + `fibc` ; workers consomment `--mode dag-list --plan <tmp.json>` (`0600 O_EXCL`, `ToWSLPath`, supprimé sur `defer`/signal ; `INIT` porte `"plan_sha256":"<64 hex>"` et omet `"targets"` dès `--plan` / `item_count > 16`).
  - *Produces* : `dag.BuildPlan(requested)` (`MaxSmallN = 93`, `MaxAddDelta = 64`, `MinMultBase = 32`, `MaxPipeReorderBytes = 256 << 20`, nœuds `SMALL`/`DOUBLE`/`DOUBLE_ADD1`/`ADD_DELTA`/`TRIPLE`/`QUINTUPLE`, `RefCounts`, `MaxLiveNodes`, `SavingsPct`), `dag.ComputeBinetOffsets(requested)` (`pwrite` offsets exacts validés contre `COMMIT_ITEM.bitlen`), `dag.PlanWire` JSON (`schema_version = 1`) ; `dag_executor.hpp` (`TRIPLE(3k)`, `QUINTUPLE(5k, Phi)` à $P_{\text{hi}}$ partagé avec signe de parité explicite **`P_hi,L = P_hi,F - ε·b`** où $\varepsilon = (-1)^k$ et $b \in \{0, 1\}$, `localFFTCache` intra-pas) ; `fibcpugpu list` (`--stdin`, `--preserve-order` défaut `true`, forme négative unique `--preserve-order=false`, duplication doublons sans recalcul, pipe non-monotone `> 256 Mio → exit 2`).
- **Étapes TDD atomiques** :
  - [ ] `TestDAGPlanner5SuitesAndBigInt` (`dag_test.go`) : exactitude `math/big` + Cassini de `SMALL(<=93)` (`L(93)` en 2 limbes, `0` `F(94)` `u64`), `TRIPLE`, `QUINTUPLE(Phi)` (`k` pair et `k` impair), `ADD_DELTA(<=64)` ; assert `{1B,10B,50B,100B}` : **`len(Nodes) == 29`**, **`MaxLiveNodes == 2`**, `SavingsPct >= 35.0`, `len(live) == 0` ; listes non triées, doublons, singleton, `0`, `> 150` cibles `--stdin` (`INIT <= 2 048 o` via `plan_sha256`) ; pipe non-monotone `> 256 Mio → exit 2`.
  - [ ] `TestWorkerTripleQuintupleAndLocalFFTCache` (`test_dag_ops.{cpp,cu}`) : parité `0` écart vs `GMP mpz_fib2_ui` pour `TRIPLE` et `QUINTUPLE(Phi)` (`P_hi,L = P_hi,F - ε·b`, **cas `k` pair ET `k` impair** avec $b \in \{0, 1\}$), réutilisation `localFFTCache` intra-pas (`0` double transformée de $\widehat{P_3}$ / $\widehat{F(k)}$).
  - [ ] `TestListOrderingAndMilestones100B` (`cli_contract_test.go`, `FM-21`, `FM-22`) : `list 100K,1K,10K --format bin -o u.fibc` (ordre exact via `pwrite`), `--preserve-order=false`, `1K,1K,5K` (doublon non recalculé), pipe non-monotone `> 256 Mio → exit 2` ; `fibcpugpu list 1B,10B,50B,100B --format bin -o milestones.fibc --json` → exact **`13 971 618 624 o`**, `dag_nodes == 29`, `4/4` preuves `PASS`, `fibcpugpu verify milestones.fibc` `exit 0`, gain mur **`>= 25 %`** vs 4 `calc`.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1` + `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build build-cpu build-cuda check && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add Milestone DAG planner, Triple/Quintuple ops and list CLI (T11)`
- **Review Focus** : validation `COMMIT_ITEM.bitlen == predicted_bitlen` avant tout `pwrite` (`exit 3` si écart) ; `P_hi,L = P_hi,F - ε·b` testé `k` pair et impair ; `L(93) = F(93) + 2·F(92)` en 2 limbes ; `INIT` `plan_sha256` `<= 2 048 o` et purge `--plan`.

#### `T12` — Repli hors-VRAM `C(iii)` Bailey 4-step tuilé (`<= 2,20 Gio` VRAM, extensible `250B+`)
- **Prérequis** : `T09` (`GATE-J2` vert ; parallélisable avec `T11`).
- **Files** :
  - *Create* : `FibCPUGPU/engines/cuda/include/bailey_4step.cuh`, `FibCPUGPU/engines/cuda/src/bailey_4step.cu`, `FibCPUGPU/engines/cuda/tests/test_bailey_4step.cu`.
  - *Modify* : `FibCPUGPU/engines/cuda/{Makefile,src/pipeline_3stage.cu,src/main.cu}` (déclaration cible **`test-bailey`** dans `Makefile` ; sélection automatique paramétrique **`V_budget < required_in_vram(N)`** [soit `< 11,0 Gio` à `100B`, et automatiquement sur GPU `16 Gio` dès `n > 100B`] + lecture interne `FIBCPUGPU_MAX_VRAM_MIB`, aucun drapeau CLI public), `FibCPUGPU/contracts/cli_contract_test.go` (`FM-23`).
  - *Test* : `FibCPUGPU/engines/cuda/tests/test_bailey_4step.cu`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `primes_device.cuh`, Winograd-5 / radix-3 / roundtrip `1024` + `d_tw_m` dynamique (`T08`), `garner_192`/`carry_2pass`/`parallel_steal` (`T04`).
  - *Produces* : `cuda3p::Bailey4StepExecutor` — NTT 4-step matricielle $N = N_1 \times N_2$ streamée par tuiles pinnées `<= 1,0 Gio` (double-buffering **`<= 2,20 Gio`** VRAM totale), passe 2 fusionnée en `1` aller-retour PCIe/premier, sentinelle `k_check_tail_zero` sur tuiles de queue (`exit 3`), supportant $N = 5\cdot 2^{28}$ (`100B`) et $N = 3\cdot 2^{30}$ (`250B`, CRT `32,42` bits, `d_tw_m = 131 072 o`, facteurs **`c_1 <= 256` [`34,0 Kio` smem] ou factorisation 3 passes `32×32×32`** pour `k1 = 15`).
- **Étapes TDD atomiques** :
  - [ ] `test_bailey_4step` : parité `0` écart vs `GMP mpn_sqr` et vs `C(ii-b)` sur $N \in \{5\cdot 2^{20}, 5\cdot 2^{22}, 3\cdot 2^{20}\}$ (limbes saturés `0xffffffffffffffff`) et détection sentinelle 1-bit (`flag == 1`).
  - [ ] Vérification stricte pic VRAM `<= 2,20 Gio` (`cudaMemGetInfo` avant/pendant/après) sur `50B` (`5·2^27`) et `100B` (`5·2^28`) sous `FIBCPUGPU_MAX_VRAM_MIB=2560`, et test unitaire de la règle paramétrique `V_budget < required_in_vram(N)`.
  - [ ] `FM-23` : `FIBCPUGPU_MAX_VRAM_MIB=2560 build/fibcpugpu calc 50B --engine cuda --json` → `verified=true`, SHA-256 bit-à-bit identique à `C(ii-b)`, `VRAM <= 2,20 Gio`.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cuda check && make -C engines/cuda check-ptxas-spill test-bailey && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add out-of-VRAM Bailey 4-step C(iii) fallback (T12)`
- **Review Focus** : règle paramétrique `V_budget < required_in_vram(N)` (zéro `|| n > 100B` en dur) ; aucun drapeau CLI public ajouté (`GM-SYS-04` fermé) ; `FM-23` exercé activement par `FIBCPUGPU_MAX_VRAM_MIB=2560`.

#### `T13` — Commande `fibcpugpu bench` (ABBA 3 tours + `--calibrate`) et audit consolidé `J3`
- **Prérequis** : `T11`, `T12`.
- **Files** :
  - *Create* : `FibCPUGPU/internal/bench/{doc.go,runner.go,stats.go,calibrate.go,profile.go,bench_test.go}`, `FibCPUGPU/internal/cli/cmd_bench.go`, `FibCPUGPU/docs/audits/j3-dag.md`.
  - *Modify* : `FibCPUGPU/internal/arch_test.go` (atteint la bijection inverse exacte **`10` paquets / `11` arêtes / `4` feuilles pures** : `+bench->{dag,protocol}`), `FibCPUGPU/internal/cli/{dispatch.go,cmd_calc.go,cmd_list.go,exec_worker.go}` (injection `bench.HostSignature`, lecture optionnelle du profil calibré pour `--engine auto` sur `calc` ET `list`, transmission des seuils CPU calibrés `toom3_limbs`/`ntt_limbs_24t` au worker `fibcpugpu-cpu`), `FibCPUGPU/contracts/cli_contract_test.go` (`FM-24`), `FibCPUGPU/CONTEXT.md` (`J3→J4`).
  - *Test* : `FibCPUGPU/internal/bench/bench_test.go`, `FibCPUGPU/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/bench` importe **uniquement** `internal/dag` et `internal/protocol` (`GM-SYS-09` — zéro import `internal/sysinfo`) ; `internal/cli` injecte `bench.HostSignature{OS, Arch, CPUModel, CPUCores, GPUName, VRAMBytes}`.
  - *Produces* : `bench.Run(ctx, cfg)` (`warmup = 1`, `runs = 5`, `Stats{Min, Median, P95, Max}` pour `compute_ms` et `wall_ms`, JSON `schema_version = 1`, `--out PATH` atomique) ; `bench.CalibrateABBA(ctx, hostSig, profilePath)` (`--calibrate [--profile PATH]`, défaut `~/.fibcpugpu_calibration.json`, ABBA `3` tours `[A,B,B,A] × 3`, score `stability × decisiveness`, **bornes dures** `auto_cuda_min_n ∈ [10M, 500M]` [défaut `100M`], `toom3_limbs ∈ [128, 2048]` [défaut `384`/`512`] et `ntt_limbs_24t ∈ [4096, 32768]` [défaut `8 192`], écriture atomique `.tmp` + `Rename`, validation `schema_version = 1` + `host_signature` + `calibrated_at_utc` + TTL **`7` jours**, schémas JSON `snake_case` alignés `PRD.md` § 5.2).
- **Étapes TDD atomiques** :
  - [ ] `bench_test.go` : `min/median/p95/max` exacts (pair/impair/singleton), ordonnancement ABBA 3 tours (rejet d'une dérive linéaire sur faux chronomètre), score `stability × decisiveness`, sérialisation JSON atomique (`bench --calibrate --json` et `~/.fibcpugpu_calibration.json`), invalidation sur TTL `> 7` j ou changement `HostSignature`, bornage dur des trois seuils (`auto_cuda_min_n`, `toom3_limbs`, `ntt_limbs_24t`), couverture `>= 90,0 %`.
  - [ ] `FM-24` (`cli_contract_test.go`) : `fibcpugpu bench --warmup 1 --runs 3 10M 100M --json --out bench.json`, `fibcpugpu bench --calibrate --profile tmp_prof.json --json` (écriture + rechargement sur `calc` et `list`), rejets `exit 2` (`--profile` sans `--calibrate`, `--runs 0`, `-o`/`--format`/`--zstd` sur `bench`).
  - [ ] Vérifier `TestArchitectureLayering` (**`10` paquets / `11` arêtes exacts**) et produire `docs/audits/j3-dag.md` (ABBA DAG `1B,10B,50B,100B` `>= 25 %` gain mur vs 4 ind., analyse `benchstat` optionnelle, Bailey `50B`/`100B`, `"ram"` vs `"spill-odirect"`, rejeu `FM-21`–`FM-24`, revue `IA-R3`).
  - [ ] Validation `GATE-J3` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): implement ABBA bench, --calibrate profile and J3 DAG+Bailey audit (T13)`
- **Review Focus** : zéro import `sysinfo` dans `internal/bench` ; bornes dures sur les 3 seuils calibrés empêchant un profil corrompu de router `calc 100K` sur CUDA ou `100B` sur CPU ; câblage effectif dans `cmd_calc.go`, `cmd_list.go` et `exec_worker.go`.

---

### Jalon `J4` — Intégration monorepo `tests/` et `cockpit/` et clôture locale (`0 CU`)

#### `T14` — Intégration `tests/` (`fibcpugpu:cpu`, `fibcpugpu:cuda`, `TierUltra`, `0 CU`)
- **Prérequis** : `T13` (`GATE-J3` vert).
- **Files** :
  - *Create* : aucun.
  - *Modify* : `tests/runner/{targets.go,tier.go,discover.go,exec.go,runner_test.go}`, `tests/conformance/{helpers_test.go,oracle_parity_test.go,identities_errors_test.go}`, `tests/highvalue/{helpers_test.go,highvalue_test.go}` *(branches `ApproachFibGPU` situées en `highvalue_test.go:95,182,189`, sans champ `MaxROE` dans `helpers_test.go`)*, `tests/README.md`, `scripts/{test-consolidated.ps1,test-consolidated.sh}`.
  - *Test* : `tests/runner/runner_test.go`, `tests/conformance/*_test.go`, `tests/highvalue/highvalue_test.go`.
- **Interfaces** :
  - *Consumes* : binaire boîte noire `FibCPUGPU/build/fibcpugpu(.exe)` (`--json`, `schema_version = 1`, `"FIBC"` v1) — **zéro import Go depuis `FibCPUGPU/`**.
  - *Produces* : `runner.ApproachFibCPUGPU = "FibCPUGPU"`, `runner.FibCPUGPUCPU = "fibcpugpu:cpu"` (`MaxSingleN = 10B`, `SupportsRawFIBCStdout = true`), `runner.FibCPUGPUCUDA = "fibcpugpu:cuda"` (`MaxSingleN = 100B`, `SupportsRawFIBCStdout = false`), `runner.TierUltra = "ultra"` (`tierRank = 4`, `FIB_TEST_TIER=ultra`), `Environment.VerifyWithFibCPUGPU`, `Environment.ComputeStreamDigest` (`0..1B`), sérialisation `isCUDATarget` (`cudaMu`), `isMonorepoRoot` conservé sur `{FibCPU, FibPolyglotte, FibGPU}` + découverte optionnelle de `FibCPUGPU/`, garde `ErrColabForbidden` étendue aux deux nouvelles cibles.
- **Étapes TDD atomiques** :
  - [ ] `TestTargetRegistryInvariants` & `TestTierParsing` (`tests/runner/runner_test.go`) : `len(AllTargets()) == 13`, `MaxSingleN` (`10B`/`100B`), `TierUltra` (`tierRank = 4`), `TestColabGuard` rejetant tout flag Colab sur `FibCPUGPUCPU` et `FibCPUGPUCUDA` (`ErrColabForbidden`).
  - [ ] `tests/conformance` : parité octet par octet `"FIBC"` v1, `sci`, `list`, identités croisées 4 approches, vecteurs `FibCPUGPU/contracts/fib_*.fibc`, contrats négatifs (`InvalidN`, `InvalidPrecision`, `ZeroCUGuardRefusesColab`), sérialisation `cudaMu` (`isCUDATarget` incluant `FibCPUGPUCUDA`).
  - [ ] `tests/highvalue` (`highvalue_test.go:95,182,189`) : `standard` (`1M..10M`), `high` (`100M..1B`), `extreme` (`10B`), `ultra` (`50B` `bitlen=34_712_095_681`, `100B` `bitlen=69_424_191_362`, preuve `< 2 Ko` + `TestHighValueUltraStreamParity1B` `CPU == GPU`).
  - [ ] Contrôle ASCII 7 bits LF PS 5.1 sur `scripts/test-consolidated.ps1` et exécution `FM-25` (`standard`, `high`, `extreme`, `ultra`) : `13/13` cibles, `0` régression sur les `11` existantes, `0 CU`.
  - [ ] Validation : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'` + `powershell -NoProfile -File scripts\test-consolidated.ps1 -Tier standard` (puis `high`, `extreme`, `ultra`) + `wsl -e bash scripts/test-consolidated.sh --tier standard` → **PASS**.
- **Commit cible** : `feat(tests): integrate FibCPUGPU local targets and TierUltra parity suite (T14)`
- **Review Focus** : sérialisation `cudaMu` obligatoire contre `fibgpu:cuda-*` ; `isMonorepoRoot` sans régression sur les tests 3-modules ; `ErrColabForbidden` permanent.

#### `T15` — Intégration `cockpit/` (`AGENTS.md`), documentation 100 % mesurée et clôture `J4`
- **Prérequis** : `T14`.
- **Files** :
  - *Create* : `cockpit/internal/adapters/fibcpugpu/{adapter.go,expert.go,adapter_test.go}`, `cockpit/web/src/views/FibCpuGpuExpertView.tsx`, `cockpit/web/src/__tests__/fibCpuGpuExpert.test.tsx`.
  - *Modify* :
    - Go `cockpit/` (`11` paquets au total avec `internal/adapters/fibcpugpu`) : `internal/invariants_test.go` (`TestZeroCULocalPaths` étendu à `--target=hybrid` / `--target hybrid` dans `internal/adapters/*`, `TestNoNeighborInternalImports` étendu à `FibCPUGPU`), `internal/config/types.go`, `internal/adapters/{exitnorm.go,exitnorm_test.go}`, `internal/adapters/suites/adapter.go`, `internal/adapters/identities/adapter.go` (ajout `isLocalFibCPUGPUTarget` + `fetchFibCPUGPUTerm`/`fetchRawStdoutTerm`), `internal/discovery/{discovery.go,build.go,discovery_test.go}` (mise à jour `discovery_test.go:162` `len(byID)` `11 → 13` / conditionnel), `internal/preflight/{grammar.go,estimator.go,rules_d2.go,preflight.go,preflight_test.go}` (`rules_d2.go` autorisant `export_zstd` sur `FibCPUGPU` en `single` et `list`), `internal/scheduler/{scheduler.go,job.go,benchmark.go}`, `internal/api/{server.go,handlers_experts.go,handlers_runs.go,api_test.go}`, `cmd/cockpit/main.go`.
    - Web `cockpit/web/` (**`17` fichiers prod** créés/modifiés + `4` suites Vitest dont `1` créée + `1` E2E) : `src/types/api.ts`, `src/api/client.ts`, `src/hooks/useEnv.tsx` (`stripColabFromLocalPreset` étendu aux préréglages Colab `FibCPUGPU`), `src/lib/{hashRouter.ts,indicatorsO1.ts,academicExport.ts,validators.ts}`, `src/components/{JobsDrawer.tsx,charts/LogLogChart.tsx}`, `src/views/{ExpertsView.tsx,DashboardView.tsx,StudioView.tsx,StudioConfigForm.tsx,BenchmarksView.tsx,ConformanceView.tsx,HistoryView.tsx}`, `src/__tests__/{stateAndRouting.test.tsx,dashboardAndStudio.test.tsx,validatorsAndFormat.test.ts}`, `e2e/blueprint-refonte.spec.ts`. *(Hors périmètre `J4` explicite : `cockpit/internal/docsapi/` et l'inspection UI `.fibs`/`.fibm` dans `FibcInspectorView.tsx`, couverts par la CLI `fibcpugpu verify` seule.)*
    - Docs `FibCPUGPU/` : `FibCPUGPU/README.md` (100 % chiffres `[MESURÉ]` issus de `j1..j3`), `FibCPUGPU/docs/adr/0001-architecture.md` (*Accepted*), `FibCPUGPU/CONTEXT.md` (`J4` clos).
  - *Test* : `cockpit/internal/...`, `cockpit/web/src/__tests__/...`, `cockpit/web/e2e/blueprint-refonte.spec.ts`.
- **Interfaces** :
  - *Consumes* : binaire boîte noire `FibCPUGPU/build/fibcpugpu(.exe)` via `proc.RunStreamed` (zéro shell, zéro import `FibCPUGPU/internal/...`), `tests/runner` (`FibCPUGPUCPU`, `FibCPUGPUCUDA`, `TierUltra`).
  - *Produces* : `fibcpugpu.Adapter` (`0 CU`), `ModuleFibCPUGPU` (`exitnorm.go`), `5` routes REST sous `X-Cockpit-Token` + `127.0.0.1` (`GET /api/v1/fibcpugpu/doctor`, `POST /api/v1/fibcpugpu/{range,stride,stream,calibrate}`), onglet `Experts → FibCPUGPU` (`#experts/fibcpugpu`, badge `memory_mode` `"ram"` `28,8 Gio` vs `"spill-odirect"` `20,7 Gio`).
- **Étapes TDD atomiques** :
  - [ ] Backend Go (`go test -C cockpit -race -shuffle=on ./...`) : `TestCockpitInvariants` (`TestNoNeighborInternalImports` incluant `FibCPUGPU`, `TestZeroCULocalPaths` incluant `--target hybrid`, `TestNoShellInjection`), `config_test.go` (`22` `ErrorCode` / `16` `ErrorActionID` intacts), `discovery_test.go:162` (`11 → 13`), `TestNormalizeFibCPUGPUExit` (`{0,2,3,4,5}` + `mem_available_bytes=`/`disk_required_bytes=`), `TestAdapterFibCPUGPUExecuteAndExpert`, `TestPreflightTierUltraAndFibCPUGPU` (`preflight/grammar.go:ValidateTier`, `rules_d2.go` `export_zstd`, `adapters/suites/adapter.go:RequiresHeavyLocks`, `identities/adapter.go` `isLocalFibCPUGPUTarget`), `TestSchedulerSerializesFibCPUGPUCUDA` (`hasCUDA` + `ShouldRunTargetsSerially`), `TestAPIFibCPUGPURoutesSecurity` (`403` sans `X-Cockpit-Token` ou via `?token=`).
  - [ ] Frontend (`npm --prefix cockpit/web run typecheck` ; `npm --prefix cockpit/web run test`) : `fibCpuGpuExpert.test.tsx`, `StudioView.tsx` (`req.fibcpugpu`), `useEnv.tsx` (`stripColabFromLocalPreset`), `0` prop `style={{...}}` dans `cockpit/web/src/**/*.tsx`, `0` `@ts-ignore`/`eslint-disable`.
  - [ ] Build embarqué + E2E Playwright (`FM-26`, commandes Windows explicites) : `npm --prefix cockpit/web run build` ; `go build -C cockpit -tags embed_ui -o build/cockpit.exe ./cmd/cockpit` ; `go test -C cockpit -race -tags embed_ui ./...` ; `npm --prefix cockpit/web run test:e2e` → `127.0.0.1`, onglet `Experts → FibCPUGPU`, `0` erreur console, contraste WCAG AA/AAA (`high-contrast`) + `forced-colors`.
  - [ ] Validation `GATE-J4` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'` + `scripts/test-consolidated.{ps1,sh}` + commandes `cockpit/` ci-dessus + `fibcpugpu-verify` (`FM-01`–`FM-26`) + revue `IA-R3` + **approbation humaine *One-Way Door* `IA-R4`** (clôture noyau `0 CU`).
- **Commit cible** : `feat(fibcpugpu,cockpit): integrate FibCPUGPU adapter, Experts tab and J4 measured docs (T15)`
- **Review Focus** : sérialisation `ShouldRunTargetsSerially`/`hasCUDA`, verrous `TierUltra`, `rules_d2.go` `export_zstd`, `discovery_test.go:162`, invariance `22`/`16` `config_test.go`, conformité stricte `AGENTS.md` (`0` inline style).

---

### Jalon `J5` *(Opt-in post-`J4`, feu vert humain `IA-R4` requis)* — Google Colab CPU + GPU et orchestration 4 piliers

#### `T16` — Feuille pure `internal/colab` (CPU + GPU `t4/l4/a100/h100/g4`, `ClusterGuard`, deploy/export/remote-build, `0 CU` mock)
- **Prérequis** : `T15` (`GATE-J4` vert) + approbation humaine *One-Way Door* `IA-R4` d'entrée en `J5`.
- **Files** :
  - *Create* : `FibCPUGPU/internal/colab/{doc.go,errors.go,parse.go,runner.go,guard.go,budget.go,deploy.go,export.go,doctor.go,colab_test.go,guard_test.go,deploy_test.go,export_test.go,doctor_test.go,budget_test.go}`.
  - *Modify* : `FibCPUGPU/internal/arch_test.go` (`10/11` → **`11` paquets / `12` arêtes / `5` feuilles pures** : `"internal/colab": nil` + `"internal/cli" → "internal/colab"`), `FibCPUGPU/internal/invariants_test.go` (**`11 → 12` invariants** : `ZeroColabAndZeroCU` remplacé par **`TestZeroCULocalPaths`** top-level bannissant `--target colab` et `--target hybrid` hors `cli`/`colab` + **`NoColabTPU`** dans `TestRepoInvariants` bannissant `--tpu`/`v5e1`/`v6e1`).
  - *Test* : `FibCPUGPU/internal/colab/*_test.go`, `FibCPUGPU/internal/{arch,invariants}_test.go` (`100 % 0 CU`).
- **Interfaces** :
  - *Consumes* : Go `1.26+` stdlib seule (`0` dép. tierce, `0` import interne `FibCPUGPU`).
  - *Produces* : `Client` CPU+GPU (`ExecRunner` 100 % sans shell : résolution `HOME` WSL via `wsl.exe -e printenv HOME` puis `wsl.exe -e /usr/bin/env PATH=<home>/.local/bin:/usr/local/bin:/usr/bin:/bin colab ...` + `wslpath -u`, `--auth=adc` & `--config` avant sous-commande, rejet `--timeout` sur `colab ssh`, normalisation stricte `lower → UPPER` `T4|L4|A100|H100|G4` anti-fallback `A100`, politique `--high-mem` [auto-activé sur `a100`, obligatoire si `N > 10B` sur `cpu`/`t4` uniquement pour `calc`/`list`/`range`/`stride`, jamais `stream`, omis avec warning sur `L4|G4|H100`], `classifyExitZeroStderrAuth` `EXT-02.4`, `StopAll` 2 passes orphelins `[?]`) ; `SessionGuard`/`ClusterGuard` (armés pré-`new`, `Close()` parallèle sous `context.WithoutCancel(30s)`, plafond `<= 1` GPU + `0..3` CPU, politique **`HTTP 503`** : repli gracieux `k_ok` workers CPU + warning `stderr` + `exit 0` en `hybrid` quand `colab_gpu != none`, échec atomique `Close()` + `exit 4` si VM GPU ou 1er worker échoue ; `--keep` autorisé pour `1` seule VM Colab totale) ; `budget.go` (table recalibrée `GM-COLAB-12`, résolution `auto` préalable dont `stream >= 10M`, **`est_cu = (60 s + T_compute_est) × profile_rate / 3600`**, double garde pré-vol `exit 4` et **coupe-circuit chronomètre mur interne `exit 5`**) ; `deploy.go` (`EnsureBinaryDeployed` fatbinary si `glibc >= 2.39 && driver >= 580` + `DeployRemoteCUDABuild` archive `tar` `os.OpenRoot` + cache `/tmp/fibcpugpu/.build-<sha16>`, appels SSH unitaires sans shell à chemins validés `^[A-Za-z0-9._/-]+$` : `mkdir -p`, `dd of=<tmp> status=none`/`tee`, `chmod +x`, `mv -f`, `tar -xf -`, `env PATH=... make -C <dir> remote-build`) ; `export.go` (`StreamRemoteFile` SSH non-PTY binaire brut octet-exact vers `.tmp` renommé post-`DONE` + `RemoveRemoteTemp` sous `context.WithoutCancel(30s)`) ; `doctor.go` (`0 CU`, appels directs `wsl.exe -e cat /etc/os-release`, `printenv HOME`, `head -n 1`, `/usr/bin/env PATH=... g++ --version`, checks `4` scopes ADC, clé SSH `ed25519`/`ecdsa`, `remote_build_sources` `os.OpenRoot` `engines/{common,cuda}`, `active_sessions == 0`, rejet `--check-mcp → exit 2`).
- **Étapes TDD atomiques** :
  - [ ] `TestParseOutputsAndExitZeroAuth` (`colab_test.go`) : parsing `version`/`whoami`/`sessions` (avec `[?]`) /`status`/`usage`, `ErrAuth` sur `exit 0` + `No valid default credentials found`.
  - [ ] `TestBuildColabArgsAndNoShellRunner` (`colab_test.go`) : `--auth=adc` + `--config` pré-sous-commande, `wsl.exe -e printenv HOME` + `/usr/bin/env PATH=<home>/.local/bin:...` (`0` shell), conversion `t4→T4`..`g4→G4`, rejet TPU (`NoColabTPU`), politique `--high-mem` (`a100` auto, `l4`/`g4`/`h100` jamais passé + warning, `cpu`/`t4` requis `N > 10B` sur `calc`/`list`/`range`/`stride` et jamais sur `stream`).
  - [ ] `TestSessionAndClusterGuardWithoutCancel` (`guard_test.go`) : armement pré-`new`, `Close()` parallèle sous `WithoutCancel(30s)` malgré `ctx` annulé, politique `HTTP 503` (repli gracieux `k_ok` sur worker CPU additionnel en `hybrid` → `exit 0` + `0` orphelin ; `503` sur VM GPU ou 1er worker → `Close()` + `exit 4`), `--keep` refusé dès `> 1` VM Colab totale, `StopAll` 2 passes `[?]`.
  - [ ] `TestDeployTwoLevelAndRemoteBuildOpenRoot` (`deploy_test.go`) & `TestExportStreamAndCleanup` (`export_test.go`) : fatbinary sauté si SHA-256 identique ; repli automatique `DeployRemoteCUDABuild` si `glibc < 2.39` ou `driver < 580` ou binaire absent ; archive `tar` `os.OpenRoot` bornée à `engines/{common,cuda}` ; cache `.build-<sha16>` ; zéro opérateur shell SSH ; rapatriement binaire brut octet-exact `StreamRemoteFile` + purge distante `RemoveRemoteTemp` sous `WithoutCancel(30s)`.
  - [ ] `TestBudgetPreflightAndWallClockBreaker` (`budget_test.go`) & `TestDoctorZeroCU` (`doctor_test.go`, **`FM-27` *(socle)***) : table `GM-COLAB-12` complète, formule `est_cu = (60 s + T_compute_est) × profile_rate / 3600`, résolution `auto` (`stream >= 10M`), dépassement `HardMaxCU → exit 2`, `cu_balance < max_cu || est_cu > max_cu → exit 4`, dépassement chronomètre mur interne → `Close()` + `exit 5`, checks `remote_build_sources` + `active_sessions == 0`, rejet clé `id_rsa` et rejet `--check-mcp → exit 2`.
  - [ ] Validation `0 CU` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check'` (`11/12` `arch_test`, `12/12` invariants : `TestZeroCULocalPaths` + `NoColabTPU`, `NoShellInjection`, `>= 90,0 %`) + `objdump` `0` `zmm` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add isolated internal/colab CPU+GPU leaf package, export, 2-level deploy and guards (T16)`
- **Review Focus** : normalisation `lower → UPPER` anti-fallback `A100` ; zéro shell (`printenv HOME` + SSH unitaire) ; politique `HTTP 503` et `--high-mem` ; coupe-circuit mur interne indépendant du délai `colab usage`.

#### `T17` — Palier CUDA `C(0)` Full-VRAM (`A100`/`H100`), `range_hbm.cu` et cible `remote-build` (`CUDA 12.x/13.x`, `0 CU`)
- **Prérequis** : `GATE-J4` (`T15`) + feu vert humain `J5` (`IA-R4`) *(parallélisable avec `T16` sur fichiers 100 % disjoints ; séquencé après `T16` par défaut dans `PRD.md` § 9.2)*.
- **Files** :
  - *Create* : `FibCPUGPU/engines/cuda/include/full_vram_c0.cuh`, `FibCPUGPU/engines/cuda/src/{full_vram_c0.cu,range_hbm.cu}`, `FibCPUGPU/engines/cuda/tests/test_full_vram_c0.cu`.
  - *Modify* : `FibCPUGPU/engines/cuda/{Makefile,src/pipeline_3stage.cu,src/main.cu}` (aiguillage unifié 6 sous-paliers sous surcoût `0,60 Gio` et règle paramétrique `V_budget < required_in_vram(N)` + cible `remote-build` `nvcc -arch=native` portable `CUDA 12.x/13.x`), `FibCPUGPU/scripts/check-wsl.sh`.
  - *Test* : `FibCPUGPU/engines/cuda/tests/test_full_vram_c0.cu`.
- **Interfaces** :
  - *Consumes* : `ntt_3p64.cuh` (`d_tw_m` dynamique, `k_row_radix3_head`, `c_r3`), `primes_device.cuh`, `bailey_4step.cuh`, `engines/common/{primes_3p64,garner_192,carry_2pass,l1_tiled,digest_3hash}.hpp`.
  - *Produces* : `cuda3p::FullVramC0Executor` (`C(0-direct)` `38,89 Gio` @ `100B` / `19,74 Gio` @ `50B`, `C(0-kara)` `33,89 Gio` @ `100B` / `17,24 Gio` @ `50B`, `C(i)+` `14,64 Gio` — Garner 192b + retenue 2 passes + fusion Takahashi + opérations DAG `TRIPLE`/`QUINTUPLE` 100 % GPU, `0` PCIe inter-étapes ; extensions `250B` `3·2^30` `C(i)-2buf` `58,70 Gio` [`d_tw_m = 131 072 o`, `c_1 <= 256` ou `32×32×32` pour `k1 = 15`] / `500B` `3·2^31` `C(i)` `48,60 Gio` [`d_tw_m = 262 144 o`] ; aiguillage unifié 6 sous-paliers sur `V_budget` : `>= 40,0`, `[35,0, 40,0)`, `[15,5, 35,0)`, **`[13,0, 15,5)` `C(ii-b)` `12,62 Gio`**, **`[11,0, 13,0)` `C(i)` `10,60 Gio`**, **`< required_in_vram(N)` `C(iii)`**) ; `cuda3p::RangeHbmExecutor` (`range_hbm.cu` : `1` tuile sur `L4` `22,5 Gio` et jusqu'à `4` tuiles `64,65 Gio` sur `A100`/`H100 80G` pour `range [100B..100B+W]` + projection `val_k` $O(\log L)$ via `__shfl_xor_sync` + `atomicXor` et digest 3-hash) ; cible `make -C engines/cuda remote-build` (`-arch=native`, `0` API exclusif CUDA 13).
- **Étapes TDD atomiques** :
  - [ ] `TestFullVramC0And250B500B` (`test_full_vram_c0.cu`) : test unitaire de l'aiguilleur 6 sous-paliers sur `V_budget` simulé (`50B`, `100B` [`13,0`/`11,0 Gio`], `250B` `3·2^30` CRT `32,42` b, `500B` `3·2^31` CRT `31,42` b, règle paramétrique `V_budget < required_in_vram(N)`) ; parité bit-à-bit `0` écart contre `GMP mpn_sqr` et `C(ii-b)` pour **`C(0-direct)`, `C(0-kara)`, `C(i)+`, `C(i)-2buf` direct et les opérations DAG `TRIPLE`/`QUINTUPLE` in-VRAM** jusqu'à `5·2^22` sur motif saturé `0xffffffffffffffff` (exécuté localement dans `15,92 Gio` RTX 5080) ; sentinelle `k_check_tail_zero` active (`exit 3`).
  - [ ] `TestRangeHbmParity` (`test_full_vram_c0.cu`) : parité bit-à-bit `range_hbm.cu` (carry-lookahead HBM + projection `val_k` 3-hash) contre `L1-Tiled` CPU sur `1000000..1002000` (indices littéraux sans `+`).
  - [ ] `TestRemoteBuildAndZeroSpill` (**`FM-31` *(build)***) : `make -C engines/cuda check-ptxas-spill remote-build` → `0` spill PTX sur `full_vram_c0.cu` et `range_hbm.cu`, `0` symbole exclusif CUDA 13, `0` `libcudart.so`/`libcufft.so`/`libgmp.so`/`libzstd.so`.
  - [ ] Validation `0 CU` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build-cuda check && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): add CUDA C(0) Full-VRAM tier, range HBM kernel and remote-build target (T17)`
- **Review Focus** : seuils dynamiques `50B` (`20,5`/`18,0 Gio`) vs `100B` (`40,0`/`35,0`/`15,5`/`13,0`/`11,0 Gio`) ; `250B` `3·2^30` (`c_1 <= 256` ou `32×32×32`) ; parité `C(i)+`/`C(i)-2buf`/`TRIPLE`/`QUINTUPLE` ; `0` spill PTX.

#### `T18` — Câblage CLI `--target colab|hybrid` (4 piliers), sharding *pull-queue* et rejets statiques `exit 2` (`0 CU`)
- **Prérequis** : `T16`, `T17`.
- **Files** :
  - *Create* : `FibCPUGPU/internal/cli/{cmd_colab.go,colab_exec.go,hybrid_exec.go,cmd_colab_test.go,colab_exec_test.go,hybrid_exec_test.go}`.
  - *Modify* : `FibCPUGPU/internal/cli/{parse.go,args.go,dispatch.go,output.go}`, `FibCPUGPU/contracts/{cli_contract_test.go,feature_map.md}` (`FM-27`, `FM-28`, `FM-32` *(mock)*).
  - *Test* : `FibCPUGPU/internal/cli/{cmd_colab,colab_exec,hybrid_exec}_test.go`, `FibCPUGPU/contracts/cli_contract_test.go` (`100 % 0 CU`).
- **Interfaces** :
  - *Consumes* : `internal/colab` (y compris `export.go`), `internal/protocol` (IPC v3 `< 2 Ko`), `internal/oracle` (`MergeDigest3Hash`, `CHALLENGE`/`PROOF`), `internal/dag`, `internal/sysinfo`.
  - *Produces* : sous-commande `fibcpugpu colab <doctor|status|usage|stop-all> [--yes] [--colab-config PATH] [--json]` (refus TTY sur `stop-all → exit 0` ; `remaining != [] → exit 4` + JSON ; schémas JSON `schema_version = 1` alignés `cockpit/` ; rejet `--check-mcp → exit 2`) ; drapeaux `--target <local|colab|hybrid>`, `--accelerator <cpu|t4|l4|a100|h100|g4|auto>`, `--workers <1..3>`, `--colab-gpu <none|t4|l4|a100|h100|g4>`, `--colab-cpu-workers <0..3>`, `--high-mem`, `--remote-build`, `--max-cu`, `--keep` *(sans promesse de réutilisation de session chaude, point soumis à arbitrage utilisateur)*, `--colab-config`, `--allow-wan-export` ; bloc JSON `"colab"` `omitempty` (absent sous `--target local` ; sous `--target colab` : `workers`, `session`, `shards[]` ; sous `--target hybrid` : `pillars_active` en `snake_case`, sans `"accelerator"`, `"shards": [{"pillar","start","end","count","compute_ms"}]`) ; orchestrateur 4 piliers `hybrid_exec.go` (double certif `calc` `< 2 Ko` → `exit 3` si divergence SHA-256 ; lots `list` multi-jalons ; file dynamique *pull-queue* sur `range`/`stride`/`stream` avec alignement `stream --precision 34` sur multiples de `L_anchor = 65 536` et sélection `range_hbm` vs `L1-Tiled` + réduction 3-hash N-voies `24 o`/worker).
- **Étapes TDD atomiques** :
  - [ ] `TestColabStaticRejectionsExit2` (`cmd_colab_test.go`) : table exhaustive des combinaisons interdites (`PRD.md` § 5.1 : TPU `v5e1`/`v6e1`, drapeaux Colab avec `local`, `hybrid` sans pilier Colab ou avec `--accelerator`/`--workers`, `colab` avec `--colab-gpu`/`--colab-cpu-workers`, `--engine cuda` + `--accelerator cpu`, `--engine cpu` + GPU Colab, `--workers > 1` sur accélérateur effectif résolu `!= cpu` [y compris via `auto`], `--remote-build` sans GPU Colab, `range`/`stride --format bin`, `range`/`stride --format sci > 100 000` termes / `> 5 Mo` sans `--allow-wan-export`, `stream --format sci|sci-bin|mod`, `--allow-wan-export` hors `calc`/`list --format bin` et `range`/`stride --format sci`, contrôle `sum(ExpectedFIBCSize(n)) > 256 Mio` post-`--stdin` sans `--allow-wan-export`, `verify`/`doctor`/`bench --calibrate`/`bench --target hybrid`, `calc --workers > 1`, `--keep` multi-VM, `--max-cu <= 0` ou `> HardMaxCU`, `colab stop-all` sans `--yes` non-TTY, `--check-mcp`) → `exit 2` et **`0` appel au `CommandRunner` simulé**.
  - [ ] `TestLocalOutputOmitsColabJSONField` : aucune clé `"colab"` sous `--target local` et `0` appel `internal/colab`.
  - [ ] `TestHybrid4PillarPullQueueAndCrossCertMock` (`hybrid_exec_test.go`, **`FM-32` *(mock)***) : double certification `calc` (`sm_120` × mock Colab GPU, `< 2 Ko`, injection 1-bit divergence → `exit 3`) ; file *pull-queue* sur `stream --format digest` (`mod` ET `--precision 34` aligné sur multiples de `L_anchor = 65 536`), `range --format digest` (routage `range_hbm` vs `L1-Tiled`) et `stride --target hybrid` sur `4` piliers simulés (démarrage local à `t = 0`, pilier Colab retardé, politique `HTTP 503` : repli gracieux `k_ok` sur worker CPU additionnel → `exit 0` vs `503` sur VM GPU ou 1er worker → `ClusterGuard.Close()` + `exit 4`, schéma `"shards"`, invariance bit-à-bit `MergeDigest3Hash`, `sessions_leaked == 0`).
  - [ ] `TestContractsFM27AndFM28` (`cli_contract_test.go`, `0 CU`) : rejeu boîte noire sur `build/fibcpugpu(.exe)` (`FM-27`, `FM-28`, contrats `colab doctor|status|usage|stop-all`).
  - [ ] Validation `0 CU` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make build check && ./scripts/check-wsl.sh'` → **PASS**.
- **Commit cible** : `feat(fibcpugpu): wire 4-pillar --target colab/hybrid CLI, pull-queue sharding and exit-2 guards (T18)`
- **Review Focus** : parité stricte du schéma JSON `"colab"` (`snake_case`, `"shards"` structuré, omission totale sous `local`, pas de `"accelerator"` sous `hybrid`) ; garde WAN `<= 100 000` termes `sci` ; zéro attente bloquante sur *pull-queue*.

#### `T19` — Smoke gates CPU + GPU (`check-colab-{cpu,gpu}-smoke.sh`), audit `j5-colab-4pillars.md` et verrou `cockpit/` `SEC-CU-01`
- **Prérequis** : `T18` + approbation humaine *One-Way Door* `IA-R4` pour les smoke gates live (`<= 0,01 CU` CPU `FM-29` + `~0,02 CU` oracle `100B` `FM-30` sous `--max-cu 0.10` + `<= 0,15 CU` GPU `t4`/`l4` `FM-31` [`<= 0,75 CU` si opt-in `--a100`] + `<= 0,15 CU` hybride `FM-32`, soit `<= 0,33 CU` cumulé `t4`/`l4` / `<= 0,93 CU` avec opt-in `--a100`).
- **Files** :
  - *Create* : `FibCPUGPU/scripts/check-colab-cpu-smoke.sh`, `FibCPUGPU/scripts/check-colab-gpu-smoke.sh` (jamais invoqués par `check.{ps1,sh}` ni `tests/`), `FibCPUGPU/docs/audits/j5-colab-4pillars.md`.
  - *Modify* : `FibCPUGPU/contracts/feature_map.md`, `FibCPUGPU/.agents/skills/fibcpugpu-verify/SKILL.md`, `FibCPUGPU/CONTEXT.md` (`J5` clos) ; plomberie Go `cockpit/` complète : `cockpit/internal/colab/{adapter.go,adapter_test.go}` (ajout `FibCPUGPUBin` dans `ServiceOptions`, décodage dual `FibGPU` v2 [`doubling_ok`, `cu_delta` racine] vs `FibCPUGPU` v1 [`step_check_ok`/`tail_zero_ok`, `colab.{cu_delta,sessions_leaked}` imbriqué], conversion `UPPER → lower` pour `fibcpugpu`, rejet TPU), `cockpit/internal/config/types.go`, `cockpit/internal/adapters/exitnorm.go` (extension `EXT-02.4` `exit 0` à `ModuleFibCPUGPU`), `cockpit/internal/preflight/{preflight.go,rules_d2.go}`, `cockpit/internal/api/{server.go,handlers_colab.go,handlers_runs.go,colab_api_test.go}`, `cockpit/cmd/cockpit/main.go`, `cockpit/internal/invariants_test.go` (bannissement `--target hybrid` hors `internal/colab`) ; Web `cockpit/web/` : `src/{types/api.ts,api/client.ts,hooks/useEnv.tsx}`, `src/views/{FibCpuGpuExpertView.tsx,colab/ColabRunBenchForm.tsx}` (tarifs mesurés `0,08/0,26`, `~3,09`, `13,10 CU/h`, `--high-mem` désactivé sur `L4|G4|H100`), `src/components/ColabConfirmModal.tsx` (props `target`, `colabGpu`, `colabCpuWorkers`, `maxCu`, `hardMaxCu`), `src/__tests__/fibCpuGpuExpert.test.tsx`, `e2e/v2-colab-mock.spec.ts`. *(Strictement aucune modification dans `tests/` : `ErrColabForbidden` permanent.)*
  - *Test* : `cockpit/internal/{colab/adapter,api/colab_api,invariants}_test.go`, `cockpit/web/src/__tests__/fibCpuGpuExpert.test.tsx`, `cockpit/web/e2e/v2-colab-mock.spec.ts`, smoke gates live `FM-29`–`FM-32`.
- **Interfaces** :
  - *Consumes* : `build/fibcpugpu(.exe)` (boîte noire), `cockpit/internal/colab/BudgetGuard`, `ColabConfirmModal.tsx`.
  - *Produces* : gates opt-in `check-colab-cpu-smoke.sh` (`<= 0,01 CU`) et `check-colab-gpu-smoke.sh` (`<= 0,15 CU` `t4`/`l4`, `<= 0,75 CU` opt-in `--a100`), audit `docs/audits/j5-colab-4pillars.md`, exposition `cockpit/` verrouillée `SEC-CU-01` (tarifs réels mesurés `CU/h`, `--max-cu`, `cu_delta`, alerte proxy `>= 50 min`).
- **Étapes TDD atomiques** :
  - [ ] Tests `cockpit/` & non-régression `tests/` à **`0 CU`** (commandes Windows explicites) : `TestFibCPUGPUColabAdapterDisabledByDefault`, `TestFibCPUGPUColabDualDecodeV1AndV2`, `TestFibCPUGPUColabUpperToLowerAndRejectsTPU`, `TestNormalizeFibCPUGPUExitZeroAuth` (`go test -C cockpit -race -tags embed_ui ./...`), Vitest (`npm --prefix cockpit/web run typecheck` ; `npm --prefix cockpit/web run test` : `ColabConfirmModal` + `ColabRunBenchForm` + `FibCpuGpuExpertView`), Playwright (`npm --prefix cockpit/web run build` ; `npm --prefix cockpit/web run test:e2e -- v2-colab-mock.spec.ts`), `0` `style={{...}}`, et `scripts/test-consolidated.{ps1,sh}` (`ErrColabForbidden` intact) → **PASS**.
  - [ ] Smoke gate CPU live `FM-29` (`<= 0,01 CU`, après feu vert `IA-R4`) : `wsl -e bash FibCPUGPU/scripts/check-colab-cpu-smoke.sh` → `F(1M)` parité `FibCPU`, `sessions: []`, `sessions_leaked=0`, `0 <= cu_delta <= 0,01 CU`.
  - [ ] Oracle distant `F(100B)` `< 2 Ko` `FM-30` (`~0,02 CU` en `C2` optimisé `<= 11 min`, `--max-cu 0.10` recommandé) : `fibcpugpu calc 100B --target colab --accelerator cpu --high-mem --format none --max-cu 0.10 --json` → `verified=true`, `sha256` identique à `docs/audits/j2-cuda-100b.md`, `sessions_leaked=0`.
  - [ ] Smoke gate GPU live `FM-31` (`<= 0,15 CU` `t4`/`l4` défaut ; `<= 0,75 CU` opt-in `--a100`) : `wsl -e bash FibCPUGPU/scripts/check-colab-gpu-smoke.sh` (fatbinary précompilé + cache SHA-256 + vérification `--remote-build` sur `t4`/`l4`, `F(1B)`/`F(10B)`, `C(0)` sur `--a100` opt-in) → `verified=true`, `tail_zero_ok=true`, parité SHA-256 `FibGPU`/`FibCPU`, `sessions_leaked=0`.
  - [ ] Validation hybride 4 piliers `FM-32` (`<= 0,15 CU`) : `stream 0..100M --format digest` (`5e63c8710f048701 / ac5626fcced45757 / bcd2c465d15cc36b`), double certification `calc` (`sm_120` × Colab GPU `< 2 Ko`), test empirique de la concurrence mixte `1 GPU + K CPU` (avec vérification de la politique `HTTP 503`), suivi de `fibcpugpu colab status --json → sessions: []`.
  - [ ] Validation `GATE-J5` : `powershell -NoProfile -File FibCPUGPU\scripts\check.ps1` + `wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'` + archiver `docs/audits/j5-colab-4pillars.md` + rejouer `fibcpugpu-verify` (`FM-01`–`FM-32`) + revue indépendante `IA-R3` et validation finale `IA-R4` → **PASS**.
- **Commit cible** : `feat(fibcpugpu,cockpit): add Colab CPU+GPU smoke gates, J5 4-pillar audit and SEC-CU-01 UI lock (T19)`
- **Review Focus** : **`sessions_leaked == 0`** vérifié par `fibcpugpu colab status --json` après chaque exécution ; `tests/` non modifié ; décodage dual `FibGPU` v2 / `FibCPUGPU` v1 et conversion `UPPER → lower` dans `cockpit/internal/colab/adapter.go`.

---

## 7. Matrice de traçabilité complète (`0` orphelin)

Couverture exhaustive `7/7` objectifs (`O1`–`O7`), `10/10` critères (`A1`–`A10`), `52/52` décisions (`GM-*`), `32/32` parcours (`FM-01`–`FM-32`), `19/19` tickets (`T01`–`T19`) et `5/5` règles (`IA-R1`–`IA-R5`) :

| Objectif | Critères | Décisions `GM-*` (`52/52`) | Parcours `FM-*` (`32/32`) | Tickets (`19/19`) | Règles `IA-R*` |
|---|---|---|---|---|---|
| **`O1`** Exact local `1B..100B` (`C3`, `O_DIRECT`, `C2`, `C(0)` `J5`) | `A4`, `A5`, `A10` | `GM-SYS-01`, `GM-SYS-02`, `GM-SYS-03`, `GM-EXACT-01`–`06`, `GM-EXACT-12`, `GM-FIBCPU-01`, `GM-FIBCPU-03`, `GM-FIBCPU-04`, `GM-COLAB-02`, `GM-COLAB-03`, `GM-COLAB-09`, `GM-COLAB-10` | `FM-07`, `FM-16`, `FM-17`, `FM-18`, `FM-19`, `FM-20`, `FM-23`, `FM-31` | `T03`, `T04`, `T08`, `T09`, `T10`, `T12`, `T13`, `T17` | `IA-R1`, `IA-R3`, `IA-R4`, `IA-R5` |
| **`O2`** `Milestone DAG` (`C4`) & ordre/doublons | `A6` | `GM-EXACT-07`, `GM-EXACT-08`, `GM-EXACT-12`, `GM-FIBCPU-02`, `GM-FIBCPU-06`, `GM-COLAB-04` | `FM-21`, `FM-22`, `FM-24` | `T03`, `T09`, `T11`, `T13`, `T18` | `IA-R1`, `IA-R2`, `IA-R3` |
| **`O3`** Listes exactes `P2a` (`range` `L1-Tiled`/HBM, `stride` $Q^\Delta$) | `A2`, `A10` | `GM-STREAM-03`, `GM-STREAM-08`, `GM-STREAM-09`, `GM-FIBCPU-02`, `GM-FIBCPU-04`, `GM-FIBCPU-05`, `GM-COLAB-05` | `FM-06`, `FM-08`, `FM-09`, `FM-10`, `FM-32` | `T03`, `T04`, `T05`, `T17`, `T18` | `IA-R1`, `IA-R2`, `IA-R4`, `IA-R5` |
| **`O4`** Streaming `P2b` `0..100B` en $O(1)$ (`sci`/`mod`, 4 piliers `digest`) | `A3`, `A10` | `GM-STREAM-01`, `GM-STREAM-02`, `GM-STREAM-05`, `GM-STREAM-06`, `GM-STREAM-07`, `GM-STREAM-08`, `GM-STREAM-09`, `GM-STREAM-10`, `GM-COLAB-06`, `GM-COLAB-11` | `FM-11`, `FM-12`, `FM-13`, `FM-14`, `FM-15`, `FM-32` | `T02`, `T03`, `T06`, `T07`, `T18` | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R5` |
| **`O5`** Exactitude `< 2 Ko`, `39` premiers, `"FIBC"`/`"FIBS"`/`"FIBM"`, 3-hash | `A3`, `A4`, `A5`, `A6` | `GM-EXACT-04`, `GM-EXACT-09`, `GM-EXACT-10`, `GM-EXACT-11`, `GM-STREAM-04`, `GM-STREAM-05`, `GM-STREAM-06`, `GM-STREAM-07`, `GM-FIBCPU-01`, `GM-FIBCPU-05` | `FM-05`, `FM-12`, `FM-14`, `FM-16`, `FM-19`, `FM-22` | `T02`, `T03`, `T06`, `T07`, `T08`, `T09`, `T11`, `T12`, `T17` | `IA-R1`, `IA-R3`, `IA-R4`, `IA-R5` |
| **`O6`** Socle Go `0-dep`, isolation, `tests/`, `cockpit/`, `J5` 4 piliers | `A1`, `A7`, `A8`, `A10` | `GM-SYS-04`–`12`, `GM-COLAB-01`, `GM-COLAB-07`, `GM-COLAB-08`, `GM-COLAB-11`, `GM-COLAB-12` | `FM-01`, `FM-02`, `FM-03`, `FM-04`, `FM-25`, `FM-26`, `FM-27`, `FM-28`, `FM-29`, `FM-30`, `FM-31`, `FM-32` | `T01`, `T02`, `T03`, `T14`, `T15`, `T16`, `T17`, `T18`, `T19` | `IA-R1`, `IA-R2`, `IA-R4`, `IA-R5` |
| **`O7`** Discipline de vérification IA (`IA-R1`–`IA-R5`) | `A9` *(transversal `A1`–`A10`)* | Transversal `52/52` `GM-*` (`GM-SYS-10`, `GM-COLAB-08`, `GM-FIBCPU-06`) | `FM-01`–`FM-32` *(rejeu intégral binaire compilé)* | `T01`, `T10`, `T13`, `T15`, `T19` *(soutien : `T02`–`T09`, `T11`, `T12`, `T14`, `T16`–`T18`)* | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R4`, `IA-R5` |

---

## 8. Stratégie Git, gestion des risques (`R01`–`R16`), critères de Stop / Re-plan et retour arrière

### 8.1 Stratégie Git et discipline de livraison

- **Granularité** : `1` ticket (`T01`–`T19`) = `1` commit atomique *Conventional Commits* `<type>(<scope>): <desc> (TNN)` ; chaque commit passe `check.ps1` + `check.sh` (+ `check-wsl.sh` dès `T04`) avant d'être validé.
- **Branches & historique** : exécution sur `main` ou branche de jalon `feat/fibcpugpu-j<0..5>` fusionnée uniquement après `GATE-J<n>` vert ; **interdiction dure** de `--no-verify`, `force push`, `reset --hard` ou réécriture de commits publiés (`IA-R4`).
- **Encodage & isolation** : `.gitattributes` (créé en premier en `T01`) force `eol=lf` sur tout texte et `binary` sur `*.fibc`/`*.fibs`/`*.fibm`/`*.zst` ; `git ls-files --eol` (`i/lf w/lf`) et `git status --porcelain` vérifiés à chaque porte de jalon.

### 8.2 Registre opérationnel des `16` risques (`R01`–`R16`)

| ID | Risque (`PRD.md` § 11.2) | Tickets | Parade TDD / garde mécanique |
|---|---|---|---|
| **`R01`** | OOM noyau WSL2 (`31,03 Gio`) à `100B` | `T03`, `T09`, `T10` | `"spill-odirect"` `20,72 Gio` (plafond **`<= 21,0 Gio`**), `Δ Cached <= 32 Mio` (`test_pipeline_spill`), pré-vol `< 23 Gio → exit 4`. |
| **`R02`** | OOM VRAM `< 13,0 Gio` ou `V_budget < required_in_vram(N)` | `T08`, `T09`, `T12`, `T17` | Aiguillage unifié 6 sous-paliers sous overhead `0,60 Gio` (`C(0-direct)`..`C(ii-b)` `12,62 Gio`..`C(i)` `10,60 Gio`..`C(iii)` Bailey `<= 2,20 Gio`), `FM-23`. |
| **`R03`** | Contention DMA `asyncEngineCount = 1` | `T08`, `T09`, `T17` | `C(ii-b)` 2-buf + `cudaEventSynchronize` ; `C(0)` Full-VRAM supprime PCIe sur `A100`/`H100`. |
| **`R04`** | Corruption silencieuse NTT / CRT / queue | `T02`, `T03`, `T08`, `T09`, `T17` | `k_check_tail_zero` (`exit 3`), `top_limb`, `8` défis hors `39` `FORBIDDEN_PRIMES` ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ @ `100B`, $\le 1{,}60 \times 10^{-72}$ jusqu'à `10B`), `GMP mpn_sqr` saturé. |
| **`R05`** | Fichier `"FIBC"`/`"FIBS"`/`"FIBM"` tronqué | `T02`, `T03`, `T06`, `T09`, `T11` | `.tmp` `0600 O_EXCL`, `ftruncate` + `fsync` + `os.Rename` post-`DONE`, purge `.tmp`/`<tmp_ipc>` sur `exit 3`/`4`/`5`. |
| **`R06`** | Saturation `C:` ou écriture `G:`/`FAT32` | `T03`, `T06`, `T09`, `T15` | `CheckDiskBudget` (`D_req`, `R_safe = max(10 %, 4 Gio)`, cap `10 Go`), rejet dur `FAT32`/`G:`, `FM-06`/`FM-15`. |
| **`R07`** | Dérive TMD `sci-stream` `P = 1..34` | `T06`, `T07` | `Q64.64`/`Q116.76` + `BF256` (`L_anchor = 65 536`, `N <= 5,26T`) + `__noinline__ tiebreak_bf512`, `0/214 244` écarts (`FM-11`). |
| **`R08`** | Permutation en réduction parallèle `stream` | `T02`, `T06`, `T07`, `T18` | 3-hash `{xor64, sum64, indexed_mix_xor64}` invariant 7-voies & N-voies (`FM-12`, `FM-32`) + projection `val_k` `range`/`stride`. |
| **`R09`** | `SIGILL` Xeon `sha_ni=0` / 0 AVX-512 | `T04`, `T16` | `-march=haswell -mavx2 -mbmi2 -madx`, CPUID `SHA-NI`, contrôle `objdump` `0` `zmm`. |
| **`R10`** | Fuite CU, fallback `A100`, orphelins `[?]` | `T16`, `T18`, `T19` | Défaut `local`, `TestZeroCULocalPaths`, `NoColabTPU`, `lower→UPPER`, `ClusterGuard` `WithoutCancel(30s)` + `StopAll` 2 passes, coupe-circuit mur, `sessions_leaked == 0`. |
| **`R11`** | Étranglement WAN ou dérive image CUDA Colab | `T16`, `T17`, `T18`, `T19` | Rejets `exit 2` (`bin`/`stream`/`.fibc > 256 Mio`/`sci > 100 000` termes), preuve `< 2 Ko`, fatbinary + repli `--remote-build`, *pull-queue*. |
| **`R12`** | Régression monorepo ou fuite d'imports | `T01`, `T14`, `T15` | `MonorepoIsolation`, `NoNeighborInternalImports`, `arch_test` (`10/11 → 11/12`), boîtes noires `J4`. |
| **`R13`** | Faux vert ou test tautologique (`IA-R3`) | `T01`–`T19` | Oracles externes déterministes (`FibCPU`/`FibGPU`/`GMP`/Binet) + revue *Builder ≠ Grader* par jalon. |
| **`R14`** | Échec binaire réel malgré tests unitaires | `T01`–`T19` | `contracts/feature_map.md` (`FM-01`–`FM-32`) + `fibcpugpu-verify` sur `build/fibcpugpu(.exe)` (`0` `go run`). |
| **`R15`** | Franchissement non autorisé *One-Way Door* | `T01`, `T14`, `T15`, `T16`, `T19` | Blocages mécaniques + approbations humaines obligatoires `GATE-J4`, entrée `J5` et live `T19`. |
| **`R16`** | Empilement de prose ou suppressions lint | `T01`–`T19` | `11` invariants (`J0`–`J4`) → `12` invariants (`J5`), `NoUnjustifiedNolint`, `CONTEXT.md <= 120` l. |

### 8.3 Critères de Stop / Re-plan (arrêt immédiat obligatoire)

Interrompre l'implémentation, documenter l'écart et soumettre une révision avant de poursuivre si l'une des conditions suivantes survient :

1. **Exactitude** : tout écart `> 0` vs `GMP mpn_sqr`/`FibCPU`/`FibGPU`, tout échec sentinelle `k_check_tail_zero`, ou toute divergence `sci-stream` sur `FM-11`/`FM-12`.
2. **Performance / mémoire** : spill de registres `ptxas > 0` sur noyau chaud CUDA ; débit NTT `sm_120 < 150 G-papillons/s` ; `L1-Tiled < 3 500 t/s` (`step_ms`) à `1B` ; `stream 0..100B` `>= 50 ms` (`mod 2^64` brut), `>= 450 ms` (`mod` 3-hash), `>= 2,0 s` (`sci P=7`) ou `>= 3,5 s` (`P=34`) ; saturation GDDR7 `< 750 Go/s` (`Leapfrog Q^32` / `smem 32×33`) ; `Δ Cached > 32 Mio` sous `O_DIRECT` ; pic RSS **`> 21,0 Gio`** en `"spill-odirect"` ; gain mur `Milestone DAG < 25 %`.
3. **Architecture & qualité** : besoin d'une dépendance Go tierce, d'un 11e paquet (`J0`–`J4`) ou 12e paquet (`J5`), couverture Go `< 90,0 %`, ou violation `AGENTS.md` (`style={{...}}`, contraste WCAG).
4. **Budget & sécurité Colab (`J5`)** : **toute session orpheline (`sessions_leaked > 0`)**, tout dépassement de budget `check-colab-cpu-smoke.sh > 0,01 CU` ou `check-colab-gpu-smoke.sh > 0,15 CU` (`t4`/`l4`) / **`> 0,75 CU`** (`--a100` opt-in), toute dérive de tarif Colab invalidant la table `GM-COLAB-12`, ou refus systématique `HTTP 503` en concurrence mixte `1 GPU + K CPU` (repli documenté en `docs/audits/j5-colab-4pillars.md`).

### 8.4 Stratégie de retour arrière (*rollback / backout*)

Tout retour arrière s'opère sans `git reset --hard` ni `force push` sur l'historique publié (§ 8.1) :

- **Jalons `J0`–`J3` (`T01`–`T13`, 100 % isolés dans `FibCPUGPU/`)** : annuler le(s) commit(s) défaillant(s) via `git revert <sha>` en ordre inverse (ou abandonner la branche de jalon `feat/fibcpugpu-j<n>` avant fusion), puis purger localement les artefacts éphémères (`FibCPUGPU/build/`, `*.tmp`, `*.spill`, `~/.fibcpugpu_calibration.json`) et vérifier `git status --short` + `scripts/check.{ps1,sh}`.
- **Jalon `J4` (`T14`–`T15`, extensions `tests/` et `cockpit/`)** : exécuter `git revert` atomique de `T15` puis de `T14` afin de restaurer `cockpit/` et `tests/` exactement à l'état antérieur (`11` cibles dans `tests/runner`, `0` route `/api/v1/fibcpugpu/*`), puis revalider `scripts/test-consolidated.ps1 -Tier standard` et `go test -C cockpit -race -tags embed_ui ./...`.
- **Jalon `J5` (`T16`–`T19`, opt-in Colab)** : **impératif préalable avant tout `git revert`** — exécuter `build/fibcpugpu colab stop-all --yes` puis vérifier `build/fibcpugpu colab status --json` → **`"sessions": []`** (`sessions_leaked == 0`), puis exécuter `git revert` en ordre inverse `T19 → T18 → T17 → T16` pour rétablir le noyau `0 CU` (`10/11` `arch_test`, `11/11` invariants `ZeroColabAndZeroCU`) et revalider `GATE-J4`.

---

## 9. Tableau de suivi d'avancement et historique des révisions

### 9.1 Suivi d'avancement (`T01`–`T19` et `GATE-J0`–`GATE-J5`)

| Élément | Jalon | Coût CU | Statut | Preuve (`IA-R1` / `IA-R3`) | Commit SHA |
|---|---|---:|---|---|---|
| **`T01`** Socle Go `0-dep`, DAG progressif, portes qualité, CLI | `J0` | `0 CU` | `PENDING` | `check.ps1`, `check.sh`, `11/11` inv., `FM-01`–`FM-03` | — |
| **`T02`** Formats `"FIBC"`/`"FIBS"`/`"FIBM"`, `39` premiers, `verify` | `J0` | `0 CU` | `PENDING` | `oracle_test`, `fibc_test`, `FM-05` | — |
| **`T03`** `sysinfo`, gardes $\Theta(N^2)$/`FAT32`, IPC v3 (`--ipc-out`), `doctor` | `J0` | `0 CU` | `PENDING` | `sysinfo_test`, `protocol_test`, `FM-04`, `FM-06` | — |
| **`GATE-J0`** Clôture socle Go & contrats | `J0` | `0 CU` | `PENDING` | `FM-01`–`FM-06` + revue `IA-R3` | — |
| **`T04`** `engines/common` (`10` hpp), `build-cpu.ps1`, `SB→KA→T3`, `L1-Tiled` | `J1` | `0 CU` | `PENDING` | `check-wsl.sh`, banc `1B >= 3 500 t/s`, `FM-07`, `FM-08` | — |
| **`T05`** `stride` 4 régimes, `REV-14`, `ntt_cpu_3p64`, `FM-09` CLI | `J1` | `0 CU` | `PENDING` | `test_stride_cache`, `FM-09` (`step_ms`), `FM-10` | — |
| **`T06`** `sci-stream` `P=1..34`, 3-hash, `"FIBS"`/`"FIBM"`, `stream` CPU | `J1` | `0 CU` | `PENDING` | `0/214 244` écarts, `FM-11`, `FM-14`, `FM-15` | — |
| **`T07`** `stream` GPU CUDA (`BlockAdd`/`Leapfrog Q^32`) + audit `J1` | `J1` | `0 CU` | `PENDING` | `docs/audits/j1-stream.md`, `FM-12`, `FM-13` | — |
| **`GATE-J1`** Clôture socle C++20 & moteur `C5` | `J1` | `0 CU` | `PENDING` | `FM-01`–`FM-15` + `j1-stream.md` + revue `IA-R3` | — |
| **`T08`** Noyaux CUDA NTT 3×64b Winograd-5/radix-3, sentinelle, `C(ii-b)`/`C(i)` | `J2` | `0 CU` | `PENDING` | `0` spill, `0` GMP diff, `>= 150 G-papillons/s`, `FM-16` *(noyaux)* | — |
| **`T09`** Pipeline 3 étages, `"spill-odirect"` `<= 21,0 Gio`, `C2` CPU, `auto=100M` | `J2` | `0 CU` | `PENDING` | `F(50B)`/`F(100B)` local, `FM-16`–`FM-20` | — |
| **`T10`** Audit certifié `1B..100B` local (`j2-cuda-100b.md`) | `J2` | `0 CU` | `PENDING` | `docs/audits/j2-cuda-100b.md`, `FM-01`–`FM-20` | — |
| **`GATE-J2`** Clôture moteur exact `C3` `100B` local | `J2` | `0 CU` | `PENDING` | `j2-cuda-100b.md` + revue `IA-R3` | — |
| **`T11`** `Milestone DAG`, `TRIPLE`/`QUINTUPLE`, `fibcpugpu list` | `J3` | `0 CU` | `PENDING` | `13 971 618 624 o`, `dag_nodes=29`, `FM-21`, `FM-22` | — |
| **`T12`** Repli hors-VRAM `C(iii)` Bailey `<= 2,20 Gio` | `J3` | `0 CU` | `PENDING` | `FIBCPUGPU_MAX_VRAM_MIB=2560`, `FM-23` | — |
| **`T13`** `fibcpugpu bench` ABBA/`--calibrate` + audit `J3` | `J3` | `0 CU` | `PENDING` | `10/11` `arch_test`, `docs/audits/j3-dag.md`, `FM-24` | — |
| **`GATE-J3`** Clôture `Milestone DAG` & Bailey | `J3` | `0 CU` | `PENDING` | `FM-01`–`FM-24` + `j3-dag.md` + revue `IA-R3` | — |
| **`T14`** Intégration `tests/` (`fibcpugpu:cpu+cuda`, `TierUltra`) | `J4` | `0 CU` | `PENDING` | `test-consolidated.{ps1,sh}`, `FM-25` | — |
| **`T15`** Intégration `cockpit/`, `README.md` mesuré, `ADR-0001` *Accepted* | `J4` | `0 CU` | `PENDING` | `go test -C cockpit` + `npm` + E2E, `FM-26` | — |
| **`GATE-J4`** Clôture noyau `0 CU` & feu vert humain `J5` (`IA-R4`) | `J4` | `0 CU` | `PENDING` | `FM-01`–`FM-26` + `IA-R3` + approbation `IA-R4` | — |
| **`T16`** *(Opt-in)* Feuille pure `internal/colab` CPU+GPU, export, guards (`0 CU`) | `J5` | `0 CU` | `PENDING` | `11/12` `arch_test`, `12/12` inv., `FM-27` *(socle)* | — |
| **`T17`** *(Opt-in)* CUDA `C(0)` Full-VRAM, `range_hbm`, `remote-build` | `J5` | `0 CU` | `PENDING` | `test_full_vram_c0`, `0` spill, `FM-31` *(build)* | — |
| **`T18`** *(Opt-in)* CLI `--target colab\|hybrid` 4 piliers, rejets `exit 2` | `J5` | `0 CU` | `PENDING` | `FM-27`, `FM-28`, `FM-32` *(mock)* | — |
| **`T19`** *(Opt-in)* Smoke CPU+GPU, audit `j5`, verrou `cockpit/` `SEC-CU-01` | `J5` | `<= 0,33 CU` *(ou `<= 0,93` `--a100`)* | `PENDING` | `docs/audits/j5-colab-4pillars.md`, `FM-29`–`FM-32` | — |
| **`GATE-J5`** Clôture 4 piliers (`sessions_leaked == 0`, `IA-R4`) | `J5` | `<= 0,33 CU` *(ou `<= 0,93` `--a100`)* | `PENDING` | `FM-01`–`FM-32` + `IA-R3` + approbation `IA-R4` | — |

### 9.2 Historique des révisions

| Version | Date | Résumé des évolutions |
|---|---|---|
| **`1.0`** | 2026-12-13 | Plan d'implémentation opérationnel initial aligné sur `PRD.md` v1.2 (`J0`–`J5`, `T01`–`T19`, `52` `GM-*`, `15` contrats, `FM-01`–`FM-32`). |
| **`1.1`** | 2026-12-13 | Synchronisation sur [`PRD.md`](PRD.md) **v1.3** suite à l'audit d'intégralité complet : ajout *Definition of Done* (§ 1.1), prérequis & toolchain hôte vérifiée (§ 1.2) et retour arrière (§ 8.4) ; DAG Go progressif sans `doc.go` vides (`go list -f`, `11/11` invariants dès `T01` → `12/12` en `J5`) ; surcoût CUDA unifié `0,60 Gio` (**seuils locaux ajustés `12,5/10,8 → 13,0/11,0 Gio`** pour `C(ii-b) = 12,62 Gio` / `C(i) = 10,60 Gio` `[VÉRIFIÉ]`, `C(iii)` paramétrique `V_budget < required_in_vram(N)`) et plafond `"spill-odirect"` aligné `<= 21,0 Gio` ; $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B` ; intégration `SPEC-ST` (séparation canal données / `--ipc-out`, projection `val_k` pour `range`/`stride --format digest`, `DoneMsg` `omitempty`, invariants `"FIBS"`/`"FIBM"`, récurrence `M1,M2,M3` en `T05`) ; déplacement `FM-09` CLI en `T05` (`step_ms` + indices littéraux sans `+`) ; ajout `scripts/build-cpu.ps1`, résolution `HOME`/`PATH` WSL sans shell (`zstd`/`colab`), plomberie complète `cockpit/` (`T15`/`T19` + commandes Windows explicites), `internal/colab/export.go`, politique `HTTP 503`, formule `est_cu` et plafonds smoke GPU séparés (`t4`/`l4` `<= 0,15 CU` vs `--a100` `<= 0,75 CU`). |
