# Audit J3 — Milestone DAG (`C4`), Bailey 4-step (`C(iii)`) et Bench ABBA (`T11`–`T13`)

Date : `2026-12-14` (UTC) | Jalon : `J3` (`0 CU`) | Hôte mesuré : `linux/amd64`, CPU `Intel(R) Core(TM) Ultra 9 275HX` (`24` cœurs), GPU `NVIDIA GeForce RTX 5080 Laptop GPU` (`vram_bytes = 17 094 934 528`), WSL2 `31 GiB` RAM (`30 GiB` dispo)

Toutes les métriques ci-dessous proviennent d'exécutions réelles sur binaires compilés (`[MESURÉ]`). Aucune extrapolation ni mesure de démonstration n'est incluse.

## 1. Milestone DAG (`C4`, `localFFTCache`) et `fibcpugpu list` (`T11`, `6dee3de`)

Planificateur DAG sur `{1B, 10B, 50B, 100B}` (`./build/fibcpugpu bench --warmup 1 --runs 3 --timeout 45m 1B 10B 50B 100B --json -q`) :
- Topologie du plan : `dag_nodes = 29`, `max_live_nodes = 2`, réduction théorique d'opérations `savings_pct = 35,10 %` (`35.097291 %`).
- Archive binaire `FM-22` (`TestListOrderingAndMilestones100B`) : `milestones.fibc` = `13 971 618 624 o`, `4/4` preuves `PASS` sous `verify`, supprimée immédiatement après validation.

| Cible | Moteur | `bitlen` | `num_limbs` | Médiane mur `[MESURÉ]` | Min / P95 (`ms`) | `sha256` (préfixe) |
|---|---|---:|---:|---:|---:|---|
| `F(1B)` | `cuda-3p64` | `694 241 913` | `10 847 530` | `962,55 ms` | `947,79 / 1 287,24` | `c084099bdc04b439` |
| `F(10B)` | `cuda-3p64` | `6 942 419 136` | `108 475 299` | `5 276,89 ms` | `5 234,96 / 5 305,64` | `725499faec5be51a` |
| `F(50B)` | `cuda-3p64` | `34 712 095 681` | `542 376 496` | `24 848,10 ms` | `24 841,58 / 25 005,69` | `684aaf382834a829` |
| `F(100B)` | `cuda-3p64` | `69 424 191 362` | `1 084 752 991` | `62 200,96 ms` | `61 498,97 / 65 158,15` | `a958718e6c54be3e` |

Comparatif ABBA 3 tours (`[A, B, B, A] × 3`, `6` échantillons par candidat) sur `{1B, 10B, 50B, 100B}` :
- Candidat `A` (`independent_calc`, `4` lancements séquentiels) : médiane **`101 856,72 ms`** (`min = 95 563,36 ms`, `p95 = 102 901,62 ms`, `stddev = 2 581,58 ms`). Échantillons (`ms`) : `95 563,36`, `99 919,92`, `101 232,18`, `102 481,27`, `102 883,35`, `102 907,70`.
- Candidat `B` (`dag-list`, `--mode dag-list --plan`) : médiane **`63 003,12 ms`** (`min = 62 113,07 ms`, `p95 = 63 292,88 ms`, `stddev = 479,84 ms`). Échantillons (`ms`) : `63 357,56`, `63 098,86`, `62 113,07`, `62 913,22`, `62 158,56`, `63 093,02`.
- Gain mur ABBA mesuré : **`+38,15 %`** (`38.145352 %`, vainqueur `dag-list`, cible `>= 25 %` atteinte).
- Vérification `dag_executor.hpp` (`step_ok` + `tail_zero_ok`) : `step_pair_mod` exécuté systématiquement dès `node.parent >= 0` (y compris sur cibles intermédiaires à `out_deg > 0` avec `state.l` non vide) et propagation réelle du statut `IDagBackend::last_tail_zero_ok()` (`test_dag_ops.{cpp,cu}`).

## 2. Repli hors-VRAM `C(iii)` Bailey 4-step tuilé (`T12`, `4127b6e`)

Validation noyau et géométrie (`make -C engines/cuda test-bailey`, `ALL_BAILEY_4STEP_TESTS_PASS`) :
- Extensibilité `5·2^28` (`100B`) et `3·2^30` (`250B+`) : `d_tw_m = 131 072 o`, `c1 = 128`, `smem = 32 768 o`, marge CRT `32,415 bits`.
- Parité exacte `0` écart vs `GMP mpn_sqr`/`mpn_mul` et vs palier actif sur mots saturés `0xffffffffffffffff`; sentinelle GPU `k_check_tail_zero` (`exit 3` sur corruption `1` bit).
- Empreinte VRAM mesurée par `cudaMemGetInfo` (`pinned = 256 MiB`, budget cible `<= 2,20 GiB`) : `peak_delta = 0,251953 GiB` (`accounted = 0,250647 GiB`) pour `nfft = 671 088 640` (`50B`) et `nfft = 1 342 177 280` (`100B`).

Validation E2E sous contrainte `FIBCPUGPU_MAX_VRAM_MIB=2560` vs palier actif :

| Cas | Palier VRAM | Mode mémoire | `compute_ms` | `verify_ms` | `wall_ms` | Verdict / Digest |
|---|---|---|---:|---:|---:|---|
| `calc 50B --engine cuda` | `C(ii-b)` | `ram` | `20 212,92` | `2 614,63` | `24 676,40` | `8` primes, `sha256=684aaf38...` |
| `FIBCPUGPU_MAX_VRAM_MIB=2560 calc 50B` | `C(iii)` Bailey | `ram` | `55 457,15` | `2 557,15` | `59 979,30` | Bit-identique `sha256=684aaf38...` |
| `calc 100B --engine cuda` | `C(i)` | `spill-odirect` | `62 005,01` | `5 043,28` | `70 652,86` | `8` primes, `sha256=a958718e...` |
| `FIBCPUGPU_MAX_VRAM_MIB=2560 calc 100B` | `C(iii)` Bailey | `spill-odirect` | `424 121,69` | `5 145,70` | `432 904,23` | Bit-identique `sha256=a958718e...` |

## 3. Comparaison `"ram"` vs `"spill-odirect"`

Mesures sur WSL2 (`30 GiB` RAM disponible) avec `cuda-3p64` :
- `F(50B)` `--spill off` (`memory_mode="ram"`, `C(ii-b)`) : `compute_ms = 20 060,43`, `verify_ms = 2 723,61`, `wall_ms = 24 654,33`.
- `F(50B)` `--spill on --spill-dir /tmp` (`memory_mode="spill-odirect"`, `C(ii-b)`) : `compute_ms = 28 603,69`, `verify_ms = 2 479,46`, `wall_ms = 32 939,08` (surcoût E/S `O_DIRECT` mesuré `+33,6 %`, même `sha256 = 684aaf38...`).
- `F(100B)` `--spill auto` (`memory_mode="spill-odirect"`, `C(i)`) : bascule automatique en `spill-odirect` (`wall_ms = 70 652,86`), car l'estimation de pic RAM dépasse les `30 GiB` disponibles dans WSL2.

## 4. `fibcpugpu bench` et calibration ABBA `--calibrate` (`schema_version=1`, `T13`)

### 4.1 Campagne `bench` (`schema_version=1`, `results[]` `compute_ms` & `wall_ms`)

Commande : `./build/fibcpugpu bench --warmup 1 --runs 3 10M 100M 1B --json -q` (`engine = "cuda-3p64"`, `memory_mode = "ram"`) :

| Cible | `verified` | `compute_ms` (`min / median / p95 / max`) | `wall_ms` (`min / median / p95 / max`) |
|---|:---:|---|---|
| `10M` | `true` | `59,331 / 71,370 / 71,924 / 71,986` | `69,491 / 80,858 / 82,798 / 83,013` |
| `100M` | `true` | `117,760 / 118,799 / 119,154 / 119,193` | `312,614 / 320,888 / 334,469 / 335,978` |
| `1B` | `true` | `544,593 / 549,867 / 557,025 / 557,820` | `892,555 / 892,817 / 937,808 / 942,807` |

- Comparatif ABBA DAG `{10M, 100M, 1B}` (`45` nœuds, `max_live_nodes = 2`) : `independent_calc` médiane `1 348,136 ms` vs `dag-list` médiane `898,652 ms` → **`+33,34 %`** (`stability = 0,9041`, `decisiveness = 0,7441`, `confidence_score = 0,6727`, vainqueur `dag-list`).

### 4.2 Calibration `--calibrate` et profil `~/.fibcpugpu_calibration.json`

Commande : `./build/fibcpugpu bench --calibrate --warmup 1 --json -q` :
- `calibrated_at = "2026-12-14T02:47:56Z"`, `ttl_days = 7`, `abba_tours = 3`, `confidence_score = 0,4187` (`stability × decisiveness`).
- `host_signature` réel : `os = "linux"`, `arch = "amd64"`, `cpu_model = "Intel(R) Core(TM) Ultra 9 275HX"`, `cpu_cores = 24`, `gpu_name = "NVIDIA GeForce RTX 5080 Laptop GPU"`, `vram_bytes = 17 094 934 528`.
- `thresholds` retenus et bornés : `auto_cuda_min_n = 50 000 000` (`[10M, 500M]`), `toom3_limbs = 256` (`[128, 2048]`), `ntt_limbs_24t = 8192` (`[4096, 32768]`).
- Fichier `~/.fibcpugpu_calibration.json` écrit atomiquement (`.tmp` + `fsync` + `Rename`) sans `"command"`, `"profile_path"` ni `"calibrate"` (`schema_version=1`), et consommé par `calc` et `list` (`--engine auto` + `--toom3-limbs` / `--ntt-limbs`).

## 5. Architecture, couverture et couverture contractuelle `FM-21`–`FM-24`

- Graphe `internal/arch_test.go` : bijection exacte `10` paquets / `11` arêtes / `4` feuilles pures (`dag`, `fibc`, `oracle`, `sysinfo`), `0` import `internal/sysinfo` dans `internal/bench`.
- Couverture `internal/bench` : **`92,5 %`** (Windows `-race`) / **`92,6 %`** (WSL2 `-race`, `>= 90,0 %`).
- Exigences contractuelles vérifiées :
  - `FM-21` : garde statique tampon de réordonnancement (`--format bin` sans `-o` non-monotone `> 256 Mio` → `exit 2` avant création de fichier temporaire).
  - `FM-22` : `fibcpugpu list 1B,10B,50B,100B --format bin -o milestones.fibc --json` → `13 971 618 624 o`, `29` nœuds DAG, `verify` `exit 0`.
  - `FM-23` : repli `C(iii)` Bailey sous `FIBCPUGPU_MAX_VRAM_MIB=2560` sur `50B`, bit-identique au palier `C(ii-b)` actif; rejet `1024 MiB` (`exit 4`).
  - `FM-24` : `bench 10M 100M` (`results[]` `compute_ms` & `wall_ms`, `memory_mode`) + `--calibrate` (`~/.fibcpugpu_calibration.json` conforme `schema_version=1`, `TTL = 7 j`, écriture atomique, consommation aval par `calc` et `list`).
