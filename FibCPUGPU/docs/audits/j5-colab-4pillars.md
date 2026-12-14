# Audit J5 — Google Colab CPU+GPU, `C(0)` Full-VRAM, Orchestration 4 Piliers & Cockpit `SEC-CU-01` (`T16`–`T19`)

Validation factuelle (`IA-R1`, 100 % `[MESURÉ]`) de clôture `GATE-J5` sur la branche `main` : suite locale `0 CU` (Windows 11 + WSL2 Ubuntu `24.04.5 LTS`, `RTX 5080 Laptop GPU sm_120`, `nvcc 13.0.88`) et campagne live opt-in Google Colab (`cpu`, `cpu --high-mem`, `t4`, `l4` — zéro `--a100`, cumul total **`0,19 CU <= 0,33 CU`**, **`0` session résiduelle**).

## 1. Chaîne de jalon `J5` (`T16`–`T19`)

| Tâche | Périmètre | Statut | Commit |
|---|---|---|---|
| `T16` | Feuille pure `internal/colab` (runner sans shell, `SessionGuard`/`ClusterGuard`, `budget.go`, déploiement 2 niveaux `os.OpenRoot`, `StreamRemoteFile`, `doctor`), `11` paquets / `12` arêtes / `5` feuilles (`arch_test`), `12/12` `TestRepoInvariants` | `DONE` | `b536a24` |
| `T17` | Palier CUDA `C(0)` Full-VRAM (`C(0-direct)`, `C(0-kara)`, `C(i)-2buf`, `C(i)+`, `7` sous-paliers `req_tier_guard`), `range_hbm.cu`, cible `remote-build` (`-arch=native`), `0` spill PTX | `DONE` | `71c5632` |
| `T18` | Câblage CLI `--target colab\|hybrid` (4 piliers), `fibcpugpu colab <doctor\|status\|usage\|stop-all>`, *pull-queue* `L_anchor=65536`, rejets statiques `exit 2` | `DONE` | `ee47905` |
| `T19` | Verrou `cockpit/` `SEC-CU-01` (Go + Web `AGENTS.md` `0` `style={{...}}`), `check-colab-{cpu,gpu}-smoke.sh`, campagne live `<= 0,33 CU`, correctifs CLI/Makefile, audit `j5-colab-4pillars.md` | `DONE` (ce commit) | — |

## 2. Pré-vol Colab `0 CU` & gouvernance budgétaire `[MESURÉ]`

Sonde `build/fibcpugpu.exe colab doctor --json` :

- `wsl`: `Ubuntu 24.04.5 LTS`
- `colab_cli`: `google-colab-cli 0.8.1`
- `ssh_key`: `id_ed25519.pub` (`id_rsa` absent)
- `adc_scopes`: `4/4 scopes (agbruneau@gmail.com)`
- `active_sessions`: `0` (`[colab] No active sessions found on server.`)
- `wsl_build_tools`: `g++ (Ubuntu 13.3.0-6ubuntu2~24.04.2) 13.3.0; nvcc=Build cuda_13.0.r13.0/compiler.36424714_0`
- `remote_build_sources`: `engines/{common,cuda}`

Bilan CU global mesuré via `colab --auth=adc usage` :
- **Solde initial** (avant `FM-29`) : **`6 290,33 CU`**
- **Solde final** (après `FM-32` & tir unique `L4`) : **`6 290,14 CU`**
- **Cumul réel consommé** : **`0,19 CU`** (`<= 0,33 CU` plafond pré-autorisé ; `--a100` strictement non invoqué)
- **Fuites de sessions** : **`0`** (`fibcpugpu colab status --json -> "sessions": []` et `colab --auth=adc sessions -> No active sessions found on server.` vérifiés après chaque exécution).

## 3. Campagne live séquentielle `FM-29`–`FM-32` `[MESURÉ]`

| Parcours | Exécution réelle | Résultat & parité | Temps `compute` / `verify` / `wall` | Delta CU / Solde | Fuites |
|---|---|---|---|---:|---:|
| **`FM-29`** | `wsl -e bash FibCPUGPU/scripts/check-colab-cpu-smoke.sh` (`calc 1000000 --target colab --accelerator cpu --engine cpu --max-cu 0.05 --json`) | `PASS` (`fibcpugpu-cpu1-46ca24`, `cpu-c2`, `bitlen=694241`, `num_limbs=10848`, `sha256=465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` ≡ `FibCPU fibcalc` local, `step_check_ok=true`, `tail_zero_ok=true`) | `36,741 ms` / `6,215 ms` / `15 912,149 ms` | `0,00 CU` (`6 290,33 → 6 290,33`) | `0` |
| **`FM-30` (CPU HM)** | `fibcpugpu.exe calc 100B --target colab --accelerator cpu --high-mem --format none --max-cu 0.10 --json` | `exit 5` (`context deadline exceeded` à `DefaultTimeout=15m` sur VM `fibcpugpu-cpu1-2897b6` `m-hm-ase1b0-1khyjt7bysha1` tarif `0,26 CU/h` ; arrêt propre `SessionGuard.Close()`) | `15 m 04 s` mur | **`0,07 CU`** (`6 290,33 → 6 290,26`) | `0` |
| **`FM-30` (tir `L4` `#255`)** | `fibcpugpu.exe calc 100B --target colab --accelerator l4 --format none --max-cu 0.13 --timeout 4m --json` *(après correctif `estimateColabComputeSec(..., isGPU)` à `0 CU`)* | Coupe-circuit mur déclenché proprement à `projected=0.1300 CU >= max_cu=0.1300 CU` (`~151 s` à `3,09 CU/h`, arrêt `SessionGuard` ; référence `100B` locale certifiée dans [`j2-cuda-100b.md`](j2-cuda-100b.md) `a958718e6c54...`). Zéro relance Colab additionnelle selon `#255`. | `2 m 43 s` mur (`151 s` breaker) | `0,00 CU` mesuré (`6 290,14 → 6 290,14`) | `0` |
| **`FM-31` (`T4` fatbinary)** | `check-colab-gpu-smoke.sh t4` — étape 2 `F(1B)` (`--max-cu 0.08`) | `PASS` (`fibcpugpu-gpu-9f9df4`, `cuda-3p64`, `C(ii-b)` remote, `remote_build=false`, `bitlen=694241913`, `num_limbs=10847530`, `sha256=c084099bdc04b4394a368707c8cc549d5a891822891b00066ecd3a0be9290092`, `tail_zero_ok=true`) | `921,064 ms` / `3 445,831 ms` / `43 595,301 ms` | `0,00 CU` incrémental | `0` |
| **`FM-31` (`T4` `--remote-build`)** | `check-colab-gpu-smoke.sh t4` — étape 3 `F(10B)` (`--remote-build --max-cu 0.14`, `make -j$(nproc)`) | `PASS` (`fibcpugpu-gpu-e09a51`, `cuda-3p64`, `C(ii-b)` remote, `remote_build=true`, `bitlen=6942419136`, `num_limbs=108475299`, `sha256=725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217`, `tail_zero_ok=true`) | `9 116,37 ms` / `40 925,72 ms` / `225 925,058 ms` | **`0,02 CU`** (`6 290,18 → 6 290,16`) | `0` |
| **`FM-32` (`stream` 4 piliers)** | `fibcpugpu.exe stream 0..100M --target hybrid --colab-gpu t4 --colab-cpu-workers 2 --format digest --max-cu 0.10 --json` | `PASS` (`hybrid-4pillar`, `pillars_active=["local_cpu","local_gpu","colab_cpu","colab_gpu"]`, `1 GPU T4 + 2 CPU` sans `HTTP 503`, `20` shards *pull-queue*, digest `5e63c8710f048701 / ac5626fcced45757 / bcd2c465d15cc36b`, `fallback_bf512_count=0`) | `37,987 ms` compute / `38 281,349 ms` mur | `0,00 CU` (`6 290,16 → 6 290,16`) | `0` |
| **`FM-32` (double cert `calc`)** | `fibcpugpu.exe calc 1B --target hybrid --colab-gpu t4 --colab-cpu-workers 0 --format none --max-cu 0.08 --json` | `PASS` (`local_gpu` × `colab_gpu` `t4` `C(ii-b)`, `sha256=c084099bdc04b4394a368707c8cc549d5a891822891b00066ecd3a0be9290092`, `< 2 Ko` IPC v3, `tail_zero_ok=true`) | `554,961 ms` / `50,913 ms` / `38 478,161 ms` | **`0,02 CU`** (`6 290,16 → 6 290,14`) | `0` |

*Note d'exécution `FM-31` & concurrence mixte `HTTP 503`* : Un premier essai `--remote-build --max-cu 0.08` sans `-j$(nproc)` a atteint le coupe-circuit mur (`0,08 CU` cumulés avec un `F(1B)` antérieur `6 290,26 → 6 290,18 CU`), plus un glitch réseau SSL Colab WebSocket de `11 s` (`0 CU`) ; après ajout de `$(MAKE) -j$$(nproc)` dans `engines/cuda/Makefile`, `check-colab-gpu-smoke.sh t4` a réussi de bout en bout. Sous `FM-32`, l'allocation mixte `1 GPU T4 + 2 CPU` simultanée a été servie sans `HTTP 503` ; la politique de repli gracieux `ClusterGuard` en cas de `HTTP 503` reste couverte par tests unitaires déterministes (`internal/colab/guard_test.go`).

## 4. Anomalies CLI réelles corrigées pendant `FM-31`/`FM-32` (`0 CU`)

1. **`defaultColabExecDeps()` / `withDefaults()` (`internal/cli/colab_exec.go`)** : `workerResolver` restait à zéro (`findBin == nil`), provoquant un déréférencement nul dès l'exécution réelle de `--target hybrid` (`deps.localRunner == nil`). Corrigé avec `defaultWorkerDeps(context.Background())` et testé dans `TestDefaultColabExecDepsInitializesWorkerResolver` (`cmd_range.go` corrigé de même pour CUDA).
2. **`ModeStream` / `ModeRange` CUDA `INIT.step` (`colab_exec.go`, `hybrid_exec.go`, `cmd_range.go`)** : l'envoi de `Step: 1` dans `protocol.Config` sur `ModeStream` et `cuda-range-hbm` rejetait l'`INIT` réel sans champ `step`. Aligné sur `cmd_stream.go` (`Step: 0` sur `ModeStream` et `cuda-range-hbm`).
3. **`engines/cuda/Makefile` (`remote-build`)** : ajout de `-j$$(nproc)` sur la cible récursive pour diviser par `> 2×` la compilation distante `-arch=native`.
4. **`estimateColabComputeSec` (`colab_exec.go`, `hybrid_exec.go`)** : prise en compte de `isGPU bool` (`60,0 s` / `10,0 s` / `2,0 s` vs `600,0 s` / `15,0 s` / `1,0 s` CPU) pour éviter un faux rejet budgétaire `exit 4` sur `L4`/`A100` à `100B`.

## 5. Couverture des portes locales `0 CU` (Windows, WSL2 & Cockpit) `[MESURÉ]`

- **`FibCPUGPU\scripts\check.ps1`** : `Overall: PASS`, Go `-race -shuffle=on`, `golangci-lint` `0` issue, `govulncheck` `0` CVE, `arch_test` `11/12/5`, `TestRepoInvariants` `12/12`, `6/6` vecteurs `"FIBC"` v1.
- **WSL2 `./scripts/check-wsl.sh`** : `Overall: PASS`, `test_full_vram_c0` (`7` sous-paliers `C(0)`–`C(iii)` + `TestRangeHbmParity` + `remote-build` `-arch=native` `0` spill PTX), `test_ntt_3p64`, `test_pipeline_spill`, `test_dag_ops_cuda`, `test_bailey_4step`, `test_stream_cuda`, tests C++ (`0` `zmm`), `golangci-lint` `0`, `govulncheck` `0`, isolation monorepo `PASS`.
- **Cockpit Go + Web + E2E (`0 CU`, `tests/` intact)** :
  - `go test -C cockpit -race -tags embed_ui ./...` : `PASS` (`SEC-CU-01`, décodage dual `FibGPU` v2 / `FibCPUGPU` v1, `DoctorCheck.Name` `"id"`/`"name"`, `StopAll.Aborted`, `UPPER->lower`, rejet TPU, bannissement `--target hybrid` hors `internal/colab`).
  - `npm --prefix cockpit/web run typecheck && test && build` : `22` fichiers / `125` tests `PASS`, `0` prop `style={{...}}`.
  - `npm --prefix cockpit/web run test:e2e -- v2-colab-mock.spec.ts` : `PASS`.
- **Suites consolidées (`0 CU`)** : `scripts\test-consolidated.ps1` et `./scripts/test-consolidated.sh` `PASS` (`ErrColabForbidden` permanent préservé dans `tests/`).

## 6. Commandes reproductibles (`IA-R1`)

```powershell
# Validation 0 CU complète
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\check.ps1
wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && ./scripts/check-wsl.sh'
go test -C cockpit -race -tags embed_ui ./...
npm --prefix cockpit\web run typecheck
npm --prefix cockpit\web run test
npm --prefix cockpit\web run build
npm --prefix cockpit\web run test:e2e -- v2-colab-mock.spec.ts
powershell -NoProfile -File scripts\test-consolidated.ps1

# Smokes opt-in Google Colab (<= 0,33 CU ; t4/l4 uniquement, jamais --a100)
wsl -e bash FibCPUGPU/scripts/check-colab-cpu-smoke.sh
wsl -e bash FibCPUGPU/scripts/check-colab-gpu-smoke.sh t4
```
