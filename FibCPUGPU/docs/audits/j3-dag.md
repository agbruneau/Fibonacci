# Audit J3 — Milestone DAG (`C4`), Bailey 4-step (`C(iii)`) et Bench ABBA (`T11`–`T13`)

Date : `2026-12-13` (UTC) | Jalon : `J3` (`0 CU`) | Hôte mesuré : `linux/amd64`, CPU `24` cœurs (Ryzen 9 9950X, `AVX2/BMI2/ADX/SHA-NI`), GPU `NVIDIA GeForce RTX 5080 Laptop GPU`, WSL2 `31 GiB` RAM (`30 GiB` dispo)

Toutes les métriques ci-dessous proviennent d'exécutions réelles sur binaires compilés (`[MESURÉ]`). Aucune extrapolation ni mesure de démonstration n'est incluse.

## 1. Milestone DAG (`C4`, `localFFTCache`) et `fibcpugpu list` (`T11`, `6dee3de`)

Planificateur DAG sur `{1B, 10B, 50B, 100B}` (`./build/fibcpugpu bench --warmup 1 --runs 3 --timeout 45m 1B 10B 50B 100B --json -q`) :
- Topologie du plan : `dag_nodes = 29`, `max_live_nodes = 2`, réduction théorique d'opérations `savings_pct = 35.10 %` (`35.097291 %`).
- Archive binaire `FM-22` (`TestListOrderingAndMilestones100B`) : `milestones.fibc` = `13 971 618 624 o`, `4/4` preuves `PASS` sous `verify`, supprimée immédiatement après validation.

| Cible | Moteur | `bitlen` | `num_limbs` | Médiane `[MESURÉ]` | Min / P95 (`ms`) | `sha256` (préfixe) |
|---|---|---:|---:|---:|---:|---|
| `F(1B)` | `cuda-3p64` | `694 241 913` | `10 847 530` | `962,55 ms` | `947,79 / 1 287,24` | `c084099bdc04b439` |
| `F(10B)` | `cuda-3p64` | `6 942 419 136` | `108 475 299` | `5 276,89 ms` | `5 234,96 / 5 305,64` | `725499faec5be51a` |
| `F(50B)` | `cuda-3p64` | `34 712 095 681` | `542 376 496` | `24 848,10 ms` | `24 841,58 / 25 005,69` | `684aaf382834a829` |
| `F(100B)` | `cuda-3p64` | `69 424 191 362` | `1 084 752 991` | `62 200,96 ms` | `61 498,97 / 65 158,15` | `a958718e6c54be3e` |

Comparatif ABBA 3 tours (`[A, B, B, A] × 3`, `6` échantillons par candidat) sur `{1B, 10B, 50B, 100B}` :
- Candidat `A` (`independent_calc`, `4` lancements séquentiels) : médiane **`101 856,72 ms`** (`min = 95 563,36 ms`, `p95 = 102 901,62 ms`, `stddev = 2 581,58 ms`). Échantillons (`ms`) : `95 563,36`, `99 919,92`, `101 232,18`, `102 481,27`, `102 883,35`, `102 907,70`.
- Candidat `B` (`dag-list`, `--mode dag-list --plan`) : médiane **`63 003,12 ms`** (`min = 62 113,07 ms`, `p95 = 63 292,88 ms`, `stddev = 479,84 ms`). Échantillons (`ms`) : `63 357,56`, `63 098,86`, `62 113,07`, `62 913,22`, `62 158,56`, `63 093,02`.
- Gain mur ABBA mesuré : **`+38,15 %`** (`38.145352 %`, vainqueur `dag-list`, cible `>= 25 %` atteinte).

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

## 4. Calibration ABBA `--calibrate` (`T13`)

Commande : `./build/fibcpugpu bench --calibrate --warmup 1 --profile <tmp>/profile.json --json -q` (`TTL = 7 jours` : `2026-12-13T23:40:18Z` -> `2026-12-20T23:40:18Z`, écriture atomique `.tmp` + `Rename`) :
- Profil retenu et borné : `auto_cuda_min_n = 50 000 000` (`[10M, 500M]`), `toom3_limbs = 256` (`[128, 2048]`), `ntt_limbs_24t = 8192` (`[4096, 32768]`).

| Balayage ABBA 3 tours | Médiane A (`ms`) | Médiane B (`ms`) | Gain B vs A | Vainqueur |
|---|---:|---:|---:|---|
| `toom3_384` vs `toom3_256` (`N=200k`) | `4,815` | `4,549` | `+5,52 %` | `toom3_256` |
| `toom3_256` vs `toom3_512` (`N=200k`) | `4,434` | `4,942` | `-11,47 %` | `toom3_256` |
| `toom3_256` vs `toom3_768` (`N=200k`) | `5,058` | `5,268` | `-4,14 %` | `toom3_256` |
| `ntt_4096` vs `ntt_8192` (`N=2M`) | `34,666` | `25,495` | `+26,45 %` | `ntt_8192` |
| `ntt_8192` vs `ntt_16384` (`N=2M`) | `25,484` | `29,489` | `-15,72 %` | `ntt_8192` |
| `cpu_10M` vs `cuda_10M` | `81,243` | `250,723` | `-208,61 %` | `cpu_10000000` |
| `cpu_50M` vs `cuda_50M` | `332,966` | `288,556` | `+13,34 %` | `cuda_50000000` |

## 5. Architecture, couverture et couverture contractuelle `FM-21`–`FM-24`

- Graphe `internal/arch_test.go` : bijection exacte `10` paquets / `11` arêtes / `4` feuilles pures (`dag`, `fibc`, `oracle`, `sysinfo`), `0` import `internal/sysinfo` dans `internal/bench`.
- `internal/bench` : couverture mesurée `90,9 %` (`>= 90,0 %`).
- Exigences contractuelles couvertes et rejouées :
  - `FM-21` : garde statique tampon de réordonnancement (`--format bin` sans `-o` non-monotone `> 256 Mio` -> `exit 2` avant création de fichier temporaire).
  - `FM-22` : `fibcpugpu list 1B,10B,50B,100B --format bin -o milestones.fibc --json` -> `13 971 618 624 o`, `29` nœuds DAG, `verify` `exit 0`.
  - `FM-23` : repli `C(iii)` Bailey sous `FIBCPUGPU_MAX_VRAM_MIB=2560` sur `50B`, bit-identique au palier `C(ii-b)` actif; rejet `1024 MiB` (`exit 4`).
  - `FM-24` : `bench 10M 100M` + `--calibrate --profile` (`ABBA` 3 tours, bornes dures, `TTL = 7 j`, écriture atomique, consommation aval par `calc` et `list`).
