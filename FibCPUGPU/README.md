# `FibCPUGPU` — Moteur haute performance `1B` à `100B` (`C2 + C3 + C4 + C5`, `0 CU` local)

Sous-projet autonome du monorepo [`Fibonacci`](../README.md) dédié au calcul exact Fibonacci de **`F(0)` à `F(100B)` (`13,9716 Go` exacts, `0 CU` local)**, au streaming `0..100B` en mémoire $O(1)$ (`Q64.64`/`Q116.76` + repli `BF512`) et à la progression parallèle `L1-Tiled` / `stride` $Q^\Delta$. L'orchestrateur Go `1.26+` (`0` dépendance externe) pilote en boîte noire un socle natif 100 % C++20 AVX2 + CUDA `13.0` (`sm_75..sm_120`).

> Tous les résultats chiffrés ci-dessous proviennent exclusivement d'exécutions réelles compilées sur l'hôte de référence (`[MESURÉ]`, audits [`j1-stream.md`](docs/audits/j1-stream.md), [`j2-cuda-100b.md`](docs/audits/j2-cuda-100b.md), [`j3-dag.md`](docs/audits/j3-dag.md)) : CPU `Intel Core Ultra 9 275HX` (24 cœurs), GPU `NVIDIA RTX 5080 Laptop` (`16 303 MiB` VRAM GDDR7, `sm_120`, driver `595.79`, `nvcc 13.0.88`), Windows 11 + WSL2 Ubuntu `24.04.5` (`31,03 Gio` RAM WSL2 par défaut).

## 1. Architecture réalisée (`C2 + C3 + C4 + C5`)

- **Orchestrateur Go 0-dep (`internal/`)** : `10` paquets / `11` arêtes vérifiés par bijection (`arch_test.go`), analyseur CLI manuel, JSON fermé `schema_version = 1`, exécution directe `wsl.exe -e` sans shell (`SEC-EXEC-01`), renommage atomique post-`DONE` et `11` invariants mécanisés (`TestZeroCULocalPaths`, séparation `NoColabTPU`).
- **Moteur CPU `C2` & `C5` (`engines/cpu`)** : chaîne `SB → KA → Toom-3 → NTT 3×64b` avec `parallelSteal` (`+26,90 %` sous `check-wsl.sh`, `+30,24 %` isolé `[MESURÉ J2]`), `L1-Tiled` (`4 567,1 t/s` à `1B` `[MESURÉ J1]`), `TransformCache REV-14` (`+16,65 %` à `21,39 %` `[MESURÉ J1]`), zéro instruction `zmm`, zéro lien dynamique GMP/Zstd.
- **Moteur CUDA `C3` (`engines/cuda`)** : NTT 3×64 bits base $2^{64}$ (`p1` Goldilocks PTX, `p2`/`p3` Montgomery `c128`-safe, Winograd-5 + radix-3), débit mesuré **`152,55 G-papillons/s`** à `N=5·2^28` (`167,26 G-papillons/s` à `5·2^20`), `0` octet de stack/spill `ptxas` sur `100 %` des noyaux vérifiés, sentinelle GPU `k_check_tail_zero`.
- **Politique VRAM & RAM `O_DIRECT`** : sélection automatique sur `V_budget = min(0,92·free, free - 1,0 Gio)` entre `C(ii-b)` Karatsuba, `C(i)` Direct et repli hors-VRAM **`C(iii)` Bailey 4-step** (`peak_delta = 0,251953 GiB <= 2,20 GiB` `[MESURÉ J3]`). En RAM `< 33 Gio`, bascule automatique `"spill-odirect"` plafonnée à **`20,62 Gio` `VmHWM`** (`<= 21,0 Gio`) avec **`Δ Cached = -0,230 MiB`** (`+0,398 MiB` en concurrence `1 Gio` + DMA CUDA `[MESURÉ J2]`).
- **`Milestone DAG` (`C4`) & IPC v3** : ordonnancement topologique (`dag_nodes = 29`, `max_live_nodes = 2`, `-35,10 %` d'opérations NTT sur `{1B,10B,50B,100B}`) livrant un gain mur ABBA de **`+38,15 %`** (`63 003,12 ms` vs `101 856,72 ms` `[MESURÉ J3]`). Preuve IPC JSONL `protocol_version = 3` (`INIT 111 o`, `COMMIT_ITEM 271 o`, `PROOF_ITEM 514 o`, `DONE 111 o`, `< 2 Ko`) sur `8` premiers de `63` bits hors `39` `FORBIDDEN_PRIMES` ($P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`).

## 2. Résultats `[MESURÉ]` (`J1`–`J3`, `0 CU`)

### 2.1 Exactitude `1M..100B` (`CPU C2`, `CUDA C3`, `C(iii)` Bailey, `O_DIRECT`)

| Palier | `bitlen` | `CPU C2` (`compute / wall` WSL2) | `CUDA C3` (`compute / wall` WSL2) | `CUDA C3` Win `wall` | Vérifications & notes (`[MESURÉ]`) |
|---:|---:|---:|---:|---:|---|
| `1M` | `694 241` | `8,715 ms / 66,34 ms` | `9,804 ms / 269,62 ms` | — | `CPU ≡ CUDA` (`sha256=465629b3...`) |
| `10M` | `6 942 418` | `64,028 ms / 121,74 ms` | `51,345 ms / 298,88 ms` | — | `CPU ≡ CUDA` (`sha256=eecaad08...`) |
| `100M` | `69 424 191` | `642,107 ms / 707,44 ms` | `111,979 ms / 369,77 ms` | `912,52 ms` | Bascule `--engine auto = 100M` (`1,91×` vs CPU), parité `FibCPU` |
| `1B` | `694 241 913` | `4 714,921 ms / 4 850,75 ms` | `559,468 ms / 1 007,71 ms` | `1 296,75 ms` | Parité `FibGPU cpu-flint` (`sha256=c084099b...`) |
| `10B` | `6 942 419 136` | `33 877,368 ms / 36 909,53 ms` | `4 082,623 ms / 5 204,35 ms` | `5 491,36 ms` | Parité `FibGPU cpu-flint` (`sha256=725499fa...`) |
| `50B` | `34 712 095 681` | — | `20 060,43 ms / 24 654,33 ms` (`ram`) | — | `spill-odirect`: `28 063,43 ms / 32 548,92 ms`; `C(iii)` 2560 MiB: `59 979,30 ms` |
| `100B` | `69 424 191 362` | — | `58 335,103 ms / 66 894,06 ms` (`spill-odirect`) | `63 320,27 ms` | `VmHWM = 20,62 Gio`, `Δ Cached = -0,230 MiB`; `C(iii)` 2560 MiB: `432 904,23 ms` |

- **Archive jalons `FM-22` (`list 1B,10B,50B,100B --format bin`)** : `milestones.fibc = 13 971 618 624 o`, `4/4` preuves `verify` `PASS`.
- **Calibration ABBA (`bench --calibrate`)** : `auto_cuda_min_n = 50 000 000`, `toom3_limbs = 256`, `ntt_limbs_24t = 8192`, TTL `7` jours (`~/.fibcpugpu_calibration.json`).

### 2.2 Streaming `0..100B` & saturation GDDR7 (`J1`)

| Charge RTX 5080 (`sm_120`) | Cible | `[MESURÉ]` |
|---|---:|---:|
| `mod 2^64` brut `0..100B` (`xor64`) | `< 50 ms` | `22,813 ms` |
| GDDR7 `Leapfrog Q^32` (`8,00 Go`) | `>= 750 Go/s` | `819,31 Go/s` (`9,764 ms`) |
| GDDR7 `smem 32x33 transpose` (`8,00 Go`) | `>= 750 Go/s` | `778,90 Go/s` (`10,271 ms`) |
| `0..100B mod 2^64` digest 3-hash (`FM-13`) | `< 450 ms` | `372,646 ms` |
| `0..100B sci P=7` digest (`FM-13`) | `< 2 000 ms` | `1 442,781 ms` (`bf512=0`) |
| `0..100B sci P=34` digest (`FM-13`) | `< 3 500 ms` | `2 635,530 ms` (`bf512=0`) |

## 3. Commandes & intégration monorepo (`J4`, `0 CU`)

```powershell
# Compilation CPU statique Windows + suite complète Go/invariants (0 CU)
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\build-cpu.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\check.ps1

# WSL2 Ubuntu (C++20 CPU + CUDA sm_75..sm_120 + tests Go -race)
wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && make check && ./scripts/check-wsl.sh'

# Suite consolidée 13/13 cibles locales (inclut fibcpugpu:cpu, fibcpugpu:cuda et TierUltra)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-consolidated.ps1 -Tier standard
wsl -e bash scripts/test-consolidated.sh --tier standard
```

## 4. Index documentaire

- [`PRD.md`](PRD.md) (v1.4) · [`PLAN.md`](PLAN.md) (v1.2) · [`CONTEXT.md`](CONTEXT.md) · [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) (*Accepted*)
- [`contracts/feature_map.md`](contracts/feature_map.md) · [Audits `J1`–`J3`](docs/audits/j3-dag.md) · [Dossiers `01`–`09`](dossiers/01-infrastructure-et-baselines.md)
- Intégrations aval : [`tests/README.md`](../tests/README.md) · [`cockpit/`](../cockpit/README.md) · [`AGENTS.md`](../AGENTS.md)
