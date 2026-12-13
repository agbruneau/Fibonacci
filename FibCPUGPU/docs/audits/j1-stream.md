# Audit J1 — Moteur `C5` CPU & Streaming CUDA (`T04`–`T07`)

Validation factuelle (`IA-R1`) de clôture `GATE-J1` en régime `0 CU` (exécution locale Windows 11 + WSL2 Ubuntu 24.04.5, RTX 5080 Laptop GPU `sm_120`, driver `595.79`, `16 303 MiB` VRAM, `nvcc 13.0.88`).

## 1. Chaîne de jalon et artefacts

| Tâche | Périmètre | Statut | Commit |
|---|---|---|---|
| `T04` | `engines/common/*.hpp`, `build-cpu.ps1`, `SB->KA->T3`, `L1-Tiled` CPU | `DONE` | `4bc2f21` |
| `T05` | `stride` 4 régimes, `TransformCache` `REV-14`, NTT `3x64` CPU, `FM-09`/`10` | `DONE` | `e0f81ec` |
| `T06` | `sci-stream` `Q64.64`/`Q116.76` + `BF512`, 3-hash, `"FIBS"`/`"FIBM"` v1, `FM-11`/`14`/`15` | `DONE` | `9d8a7d0` |
| `T07` | Noyaux CUDA `stream` (`BlockAdd`, `Leapfrog Q^32`, `smem 32x33`), routage `--engine auto`, `FM-12`/`13` | Vérifié (`+ correctifs IA-R3`) | `2d654c5` |

## 2. Profilage `ptxas` et liaison statique (`ldd`)

Compilation multi-cibles `nvcc -std=c++20 -O3 --cudart static` sur `sm_75`, `sm_80`, `sm_89`, `sm_90`, `sm_120` et `compute_90` (`engines/cuda/Makefile`, `scripts/build-cuda-wsl.sh`).

- **Spills / stack frame (`check-ptxas-spill`)** : `0 bytes stack frame, 0 bytes spill stores, 0 bytes spill loads` sur `100 %` des `1 480` fonctions vérifiées (6 noyaux chauds + `tiebreak_bf512` `__noinline__`) :
  - `kernel_mod_blockadd_digest` : `255` instances (`36` reg., `768 B` smem sur `sm_120`)
  - `kernel_mod_leapfrog32_vram` : `250` instances (`36` reg., `0 B` smem sur `sm_120`)
  - `kernel_mod_leapfrog32_digest` : `125` instances (`40` reg., `768 B` smem sur `sm_120`)
  - `kernel_sci_dec_u128` : `80` instances (`164` reg., `1 024 B` smem sur `sm_120`)
  - `kernel_sci_dec_u192` : `40` instances (`166` reg., `1 024 B` smem sur `sm_120`)
  - `kernel_sci_blockadd_smem_transpose` : `480` instances (`162` reg., `33 792 B` smem `4` warps / `16 896 B` `2` warps sur `sm_120`)
  - `tiebreak_bf512` (`__noinline__`) : `300` instances (`0 bytes stack frame, 0 bytes spill`)
- **Dépendances dynamiques (`ldd build/fibcpugpu-cuda`)** : uniquement `linux-vdso.so.1`, `libstdc++.so.6`, `libgcc_s.so.1`, `libc.so.6`, `/lib64/ld-linux-x86-64.so.2`, `libm.so.6` (zéro `libcudart.so`, `libcufft.so`, `libgmp.so`, `libzstd.so`).

## 3. Parité 7 voies et exactitude (`FM-11`–`FM-12`, `FM-14`)

- **Parité modulaire 7 voies `0..10^8`** (`CPU 1T/4T/12T/24T == BlockAdd 128 == BlockAdd 256 == Leapfrog Q^32 256` en C++ et `CPU --threads 1 == CPU --threads 24 == --engine cuda` via CLI) sur `7` moduli (`2^64`, `10^9+7`, `2^61-1`, `crt2x32`, `65537`, `4294967296`, `18446744073709551557`) : `PASS` (`0` écart). Vecteur `2^64` : `5e63c8710f048701/ac5626fcced45757/bcd2c465d15cc36b`.
- **Parité `sci-stream` `1B..1B+10^8`** (`CPU 24T == GPU-128 == GPU-256`) :
  - `P=7` : `mix=50190513c57b2f3f`, `bf512=0` (`PASS`)
  - `P=34` : `mix=6cafd36409d07196`, `bf512=0` (`PASS`)
- **Repli `tiebreak_bf512` (`__noinline__`) forcé** : `205/205` mod `70` à `P=7` et `P=34` (`PASS`), rollover canonique `n=86974243384` : `1.000000e+18176541887` (`P=7`) et `9.999999758339114977475375138857117e+18176541886` (`P=34`).
- **Parité fichiers & Mode B `--ipc-out`** : `SHA-256` `CPU == GPU` sur `0..10K` (`--format sci-bin --precision 7|34`, `--format mod --modulus 18446744073709551557`, vérification `fibcpugpu verify`), plus `smem_transpose` `70 000` termes `P=7|34` et bornes `511/512/16384/131072`.
- **Routage CLI `--engine auto`** : `0..9999999` (`10^7` termes + RTX 5080 présente) bascule vers `cuda-stream` avec digest identique à CPU; `0..1000` reste sur `cpu-stream`.

## 4. Saturation GDDR7 et portes de latence `0..100B` (`FM-13`)

Mesures relevées sur RTX 5080 Laptop GPU (`make -C engines/cuda test-stream`, exécution `check-wsl.sh`) :

| Banc / Porte | Cible | Mesuré | État |
|---|---|---|---|
| `mod 2^64` brut `0..100B` (`xor64`, sans smem/atomic) | `< 50 ms` | `22.813 ms` (`xor=65effde187000d01`) | `PASS` |
| GDDR7 `Leapfrog Q^32` (`0 B` smem, `1B x u64 = 8.00 Go`) | `>= 750 Go/s` | `9.764 ms` => `819.31 Go/s` | `PASS` |
| GDDR7 `smem 32x33` transpose (`8.00 Go`, pas `Sub=512, T=8`) | `>= 750 Go/s` | `10.271 ms` => `778.90 Go/s` | `PASS` |
| `0..100B` `mod 2^64` digest 3-hash (`FM-13`) | `< 450 ms` | `372.646 ms` (`65effde187000d01/355977cf93cccb57/4fcbb2d04a280d8d`) | `PASS` |
| `0..100B` `sci P=7` digest (`FM-13`) | `< 2000 ms` | `1442.781 ms` (`bf512=0`, `mix=237f099571bdc11f`) | `PASS` |
| `0..100B` `sci P=34` digest (`FM-13`) | `< 3500 ms` | `2635.530 ms` (`bf512=0`, `mix=29e1e1e25da49d9c`) | `PASS` |

Validation bout en bout par la CLI compilée (`TestCudaStreamContractFM12` incluant `CPU 1T == CPU 24T == CUDA`, `TestCudaStream100BPerfGateFM13`, suite `contracts` `40.906s` sous Windows `fibcpugpu.exe -> wsl.exe` et `33.591s` en WSL2).

## 5. Synthèse CPU `T04`–`T06` & Qualité Go / Isolation

- **C++20 CPU (`engines/cpu`)** : `build/fibcpugpu-cpu` (`0` instruction `zmm`, `0` lien dynamique GMP/Zstd); `test_mul_sub_gmp` et `test_stride_cache` (`ntt_cpu_3p64`) couvrent `rng()` et le motif saturé `0xffffffffffffffffULL` (`0 GMP diff`); `test_l1tiled_range` `4 567.1 t/s` (`>= 3 500 t/s`); `test_stride_cache` `hits=27 misses=3`, accélération `16.6458 %` (TSAN `21.3909 %`); `test_sci_stream` `0/21 007` GMP, `205/205` BF512 forcés, `0/16 040` Binet `1M..100B`.
- **Porte `--stream-cpu` (`./scripts/check-wsl.sh --stream-cpu`)** : `PASS` (`test_sci_stream`, `test_stream_formats`, CPU `1T/4T/12T/24T` sur `0..10^8`, `FM-11`/`14`/`15`).
- **Go Windows (`scripts/check.ps1`)** : `go test -race -shuffle=on ./...` `PASS`, `golangci-lint` `0` issue, `govulncheck` `0` vulnérabilité, couverture **`90.8 %`** (`>= 90.0 %`), `11/11` invariants + `TestArchitectureLayering` (`8/6` paquets), `6/6` vecteurs `"FIBC"` v1.
- **WSL2 (`scripts/check-wsl.sh`)** : `go test -race -shuffle=on ./...` `PASS`, `golangci-lint` `0`, `govulncheck` `0`, couverture **`90.1 %`** (`>= 90.0 %`), isolation monorepo propre.

## 6. Commandes reproductibles (`IA-R1`)

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\build-cpu.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\check.ps1
wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibCPUGPU && ./scripts/check-wsl.sh --stream-cpu && ./scripts/check-wsl.sh'
```
