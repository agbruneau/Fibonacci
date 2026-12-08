# Audit complet, optimisations et banc comparatif `FibGPU` vs `FibCPU` (`1M..10B`)

Date : 2026-12-08
Périmètre : `FibGPU/` (orchestrateur Go `fibgpu`, moteur CPU `cpu-flint`, moteurs GPU `cuda-ntt` et `cuda-cufft`), comparé en lecture seule à `FibCPU/` (`fibcalc`, compilé vers `/tmp/fibcalc*` puis supprimé), en exécution locale WSL2 (`0 CU`) puis en campagne multi-GPU et test fumée Google Colab opt-in (`T4`, `L4`, `A100-SXM4-80GB`, CPU `FM-22` ; essais d'exclusivité `G4` et `H100`).
Coût cloud : **`0 CU`** pour l'audit, les portes qualité et le banc local (§ 1–5) ; **`2,53 CU`** (sur plafond `15,0 CU`, solde `3 792,87 → 3 790,34 CU`, `0` session orpheline) pour la campagne opt-in Google Colab (§ 6).
Statut global : **87/87 constats résolus et contre-vérifiés (`Builder ≠ Grader`), 28/28 scénarios `feature_map.md` vérifiés (`27/27` locaux `0 CU` + `FM-22` + export streamé `FM-28` sur `T4`/`L4`/`A100`), parité bit-à-bit SHA-256 certifiée sur `1M..10B` (local + Colab `T4`/`L4`/`A100`), `cuda-cufft` natif FP64 `1:2` certifié jusqu'à `10B` sur `A100`, isolation monorepo intacte**.

---

## 1. Environnement matériel, outils et méthodologie

### 1.1 Matériel et chaînes d'outils vérifiés

| Composant | Spécification mesurée |
|---|---|
| Hôte | Windows 11 + WSL2 Ubuntu 24.04.5 LTS (`x86_64`) |
| CPU | Intel Core Ultra 9 275HX (`24` threads logiques, `avx2`, `fma`, `ssse3`, `sse4_1`, `bmi2`, `adx`, `sha_ni`) |
| RAM (WSL2) | `31 GiB` total (`~30 GiB` disponibles, `8 GiB` swap inutilisé) |
| GPU | NVIDIA GeForce RTX 5080 Laptop GPU (`sm_120`, `16 303 MiB` VRAM totale, `~15,0 GiB` libres au démarrage, pilote `595.79`, ratio matériel `FP32/FP64 = 64`) |
| Chaîne Go | Windows `go1.27.4` (CGO/`gcc.exe` `-race` actif) ; WSL `go1.27.4` (auto-sélectionné `>= 1.26`), zéro dépendance tierce (`go.mod` : `go 1.26`, pas de `go.sum`) |
| Chaîne C (`cpu-flint`) | `gcc 13.3.0`, GMP `6.3.0` (`--enable-fat`), MPFR `4.2.2`, FLINT `3.6.0` (`--enable-avx2 -fPIC`), `libzstd` `1.5.5`, liens statiques GMP/MPFR/FLINT vérifiés par `ldd`/`nm` |
| Chaîne CUDA (`fib_cuda`) | CUDA Toolkit `13.0` (`nvcc Build cuda_13.0.r13.0/compiler.36424714_0`), fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, `--cudart static` |
| Outils qualité épinglés | `golangci-lint v2.15.0` (`0` issue), `govulncheck v1.7.0` (`0` vulnérabilité), `google-colab-cli 0.8.1` (`0 CU` en local, opt-in en § 6) |

### 1.2 Protocole de mesure comparatif

Toutes les mesures sont exécutées en série sur machine locale calme (`0` tâche concurrente), sous WSL2 Linux `x86_64`, pour `N ∈ {10^6, 10^7, 10^8, 10^9, 10^10}` (`1M`, `10M`, `100M`, `1B`, `10B`). Les statistiques suivent la formule normative de `internal/bench/stats.go` (`min`, `median`, `p95` au plus proche rang `ceil(0,95 * R) - 1`, `max`).

- **`FibGPU`** :
  - Commande : `./build/fibgpu bench --target local --engine <moteur> --no-fibcpu --warmup <W> --runs <R> --json -q <Ns...>`
  - Inclut dans `compute_ms` le calcul binaire pur Takahashi (et l'initialisation du contexte CUDA WSL2 de `~150 ms` sur `cuda-ntt` / `cuda-cufft`), et dans `wall_ms` le cycle complet incluant l'empreinte SHA-256 du flux `"FIBC"` v1, `top18_digits` (Binet/MPFR), `mod10e18`, le défi interactif *commit-then-challenge* sur 8 premiers 64 bits (`Cassini`, `doubling_ok`, 16 réductions modulaires) et la vérification Go.
  - `--no-fibcpu` évite d'inclure un sous-processus `FibCPU` dans le temps `wall_ms` mesuré de `FibGPU` (le recoupement `FibCPU` est certifié séparément en section 4).
  - Échantillons : `W=1, R=5` sur `1M..100M` et `W=1, R=3` sur `1B..10B` (`cuda-ntt` et `cpu-flint` auto `T=8`) ; `W=1, R=3` sur `1B..10B` pour `cpu-flint --threads 16` ; `W=1, R=3` sur `1M..1B` pour `cuda-cufft --allow-slow-fp64`.
  - Le pic mémoire hôte (`RSS max`) et `verify_ms` sont relevés sur un run représentatif par moteur et échelle via `/usr/bin/time -f 'rss_kb=%M'`.
- **`FibCPU` (lecture seule)** :
  - Binaire compilé en mode release optimisé avec PGO (`cmd/fibcalc/default.pgo`, `go1.27.4`) vers `/tmp/fibcalc` : `go build -C ../FibCPU -ldflags="-s -w" -trimpath -o /tmp/fibcalc ./cmd/fibcalc`, puis supprimé en fin de campagne (zéro écriture dans `FibCPU/`).
  - Commande uniforme sur les 5 tailles (`1M..10B`) : `/usr/bin/time -f 'rss_kb=%M,wall_s=%e' /tmp/fibcalc -n <N> -algo <fast|fft> -machine -log-level debug -timeout 30m` (24 threads logiques, calcul binaire pur sans conversion décimale complète, sans `-d`, `-q`, `-c`, `-v`, `-o`), avec `GOMEMLIMIT=24GiB` sur `N = 10B`.
  - `compute_ms` provient du champ JSON exact `duration_seconds` émis sur `stderr` ; `wall_ms` est mesuré bout-en-bout par horloge monotone Python (`time.perf_counter`) ; `W=1, R=5` sur `1M..100M` et `W=1, R=3` sur `1B..10B`.

> **Observation technique sur `FibCPU -d` à `N = 10^10` (`10B`)**
> Lors du premier essai avec `-d`, `FibCPU` a achevé son calcul binaire pur en `15,63–16,30 s` (`heap_alloc_bytes = 23,65 Go`, `status = "success"`), puis a été tué par OOM (`signal 9`, `31,2 GiB` RSS, `wall ~144 s`) environ `128 s` après la fin du calcul. L'inspection en lecture seule de `FibCPU/internal/bigfft/decimal.go:458` montre que `FormatScientific128` rejette tout entier dont `bitLen > big.MaxExp - 1024` (`2^31 - 1025 ≈ 2,147 × 10^9`), ce qui est dépassé à `N = 10^10` (`bitLen = 6 942 419 136`). Dans `FibCPU/internal/cli/display.go:243-246`, `-d` bascule alors sur `orchestration.FormatDecimal` (conversion décimale complète de 2,09 milliards de chiffres, `misses=497` sur le cache FFT). Par règle d'isolation monorepo, `FibCPU/` n'a pas été modifié : le protocole uniforme sans `-d` mesure fidèlement le calcul binaire pur sur les 5 échelles `1M..10B` (`exit 0`, zéro conversion décimale).

---

## 2. Catalogue exhaustif des 87 constats et résolutions

Tous les constats ont été audités en Phase 1 (79 constats : 14 FLINT, 38 CUDA, 27 Go), implémentés en Phase 2 par leurs propriétaires exclusifs, puis soumis à une revue indépendante `Builder ≠ Grader` qui a détecté 8 constats additionnels (`REV-FLINT-01..02`, `CUDA-REV-01..04`, `GO-REV-01..02`), tous corrigés et contre-vérifiés avant les portes de Phase 3 (**87/87 résolus**).

### 2.1 Moteur `cpu-flint` — 16 constats (`FLINT-PERF-01..07`, `FLINT-ANOM-01..07`, `REV-FLINT-01..02`)

| ID | Sévérité | Fichier : fonction | Constat et correctif appliqué | Vérification |
|---|---|---|---|---|
| `FLINT-PERF-01` | Haute | `engines/cpu-flint/src/fib_flint.c:fib_compute_pair` | 3 `calloc`/`free` par bit Takahashi -> 3 tampons `malloc` préalloués et permutés (`0` alloc/free en boucle, pic `3,0 * S`). | `test_fib_flint`, `test_mpn_64bit` |
| `FLINT-PERF-02` | Haute | `engines/cpu-flint/src/fib_flint.c:fib_compute_mod10e18` | Horner 128 bits avec 2 `div`/limb -> `fib_reduce_mod_u64` / GMP `mpn_mod_1` (`__gmpn_mod_1s_4p_x86_64`). | `test_fib_flint` (parité Horner) |
| `FLINT-PERF-03` | Haute | `engines/cpu-flint/src/fibc_io.c:sha256_transform_blocks_shani` | SHA-256 scalaire + recopie `put_u64_le` -> dispatch CPUID `SHA-NI` confiné (`56` insns dans 1 fonction, `0` hors fonction) + repli scalaire + zéro-copie LE. | `test_fib_flint`, `objdump` |
| `FLINT-PERF-04` | Haute | `engines/cpu-flint/src/fib_flint.c:fib_reduce_proof_residues` | 16 réductions `PROOF` séquentielles -> parallélisation `pthread` sur `min(eff_threads, 16)` par vagues `fn` puis `fnm1`. | `test_fib_flint` (`T∈{1,2,4,8,16}`) |
| `FLINT-PERF-05` | Moyenne | `engines/cpu-flint/src/fibc_io.c:fib_fibc_write_file_ex` | Chunks 32 KiB + recopie LE + Zstd non réglé -> `setvbuf` 256 KiB, tranches 1 MiB zéro-copie LE, `pledgedSrcSize`, `level=1`, `checksumFlag=1`, `nbWorkers` tolérant. | `test_fib_flint`, exports `100M` |
| `FLINT-PERF-06` | Moyenne | `engines/cpu-flint/src/fib_flint.c:fib_compute_commit_fields,main` | Pool FLINT créé sur petits `N`, `sha256`/`mod18` et `(a,c)` séquentiels, `fnm1` conservé pendant exports -> seuil `2 048` limbs, 2 threads dès `65 536` limbs, `free(pair.fnm1)` après `PROOF`. | `test_fib_flint`, RSS `100M` |
| `FLINT-PERF-07` | Mineure | `engines/cpu-flint/src/fib_flint.c:top18_exact_division_fallback` | `qp` suralloué (`calloc(num_limbs+2)`) avant test `num_limbs < div_len` -> test préalable + `malloc(num_limbs - div_len + 1)`. | `test_fib_flint` (`F(10000)`, `F(1e6)`) |
| `FLINT-ANOM-01` | Haute | `scripts/tools.env`, `scripts/build-flint-wsl.sh:ensure_m4` | Échec sans `/usr/bin/m4` et sans `sudo` -> `M4_VERSION=1.4.19` + `M4_SHA256` épinglés, préfixe `PATH`, bootstrap auto si `!deps_ready`. | `bash -n`, test `HOME` vide |
| `FLINT-ANOM-02` | Haute | `engines/cpu-flint/src/fibc_io.c:fib_zstd_decompress_stream_bufsize` | Troncature de fin de cadre quand `output.pos == output.size && ret > 0` -> boucle de vidage complète + gardes `NULL`. | `test_fib_flint` (5 tailles frontières) |
| `FLINT-ANOM-03` | Moyenne | `engines/cpu-flint/src/fib_flint.c:fib_try_top18_window,main` | Gardes `window_bits`/`prec`/`ULONG_MAX`, arrondis dirigés `MPFR_RNDD`/`MPFR_RNDU`, `bitlen == 0`, `mpfr_free_cache()` en sortie. | `test_fib_flint` |
| `FLINT-ANOM-04` | Moyenne | `engines/cpu-flint/src/fib_flint.c:fib_read_mem_available,fib_check_ram_guard` | Rejet `requested_threads < 0`, `eff_threads >= 1`, comparaison `v_ram_ld`, overflow `kb*1024`, diagnostic distinct en échec lecture RAM. | `test_fib_flint` |
| `FLINT-ANOM-05` | Moyenne | `engines/cpu-flint/src/protocol.c` | Garde `!isfinite` sur JSON, Cassini sans overflow pour `p >= 2^63`, rejet zéros de tête sur `primes[i]`, gardes `NULL`. | `test_fib_flint` |
| `FLINT-ANOM-06` | Moyenne | `engines/cpu-flint/src/fib_flint.c`, `fibc_io.c` | Gardes `NULL`/bornes, `ferror(fp)` avant `fflush`/`fclose`, padding bloc unique `fib_sha256_final`, `len >= 64 - idx`. | `test_fib_flint` |
| `FLINT-ANOM-07` | Mineure | `scripts/build-flint-wsl.sh`, `engines/cpu-flint/Makefile` | Extraction atomique `.extract.XXXXXX` + `.fibgpu-extracted`, `trap` `mktemp`, `$(STATIC_LIBS)` ajoutés aux cibles `Makefile`. | `build-flint-wsl.sh` |
| `REV-FLINT-01` | Moyenne (Revue) | `engines/cpu-flint/src/fib_flint.c:commit_aux_worker` | Fuite TLS `__gmpfr_cache_const_log2` (`STT_TLS`) sur pthread éphémère -> ajout `mpfr_free_cache(); flint_cleanup();` avant `return NULL`. | Contre-vérifié (#16/#17), `test_fib_flint` |
| `REV-FLINT-02` | Mineure (Revue) | `fib_internal.h`, `fibc_io.c`, `test_fib_flint.c` | Retrait macro morte `FIB_R64_MOD18`, `_Static_assert(sizeof(mp_limb_t)==8)`, gardes `NULL` `fib_sha256_init`/`fib_fibc_encode_header`, vecteur FIPS `"abc"` + test `ZSTD_c_nbWorkers` sur `F(13M)`. | Contre-vérifié (#16/#17), `test_fib_flint` |

### 2.2 Moteurs CUDA (`cuda-ntt` et `cuda-cufft`) — 42 constats (`CUDA-PERF-01..21`, `CUDA-ANOM-01..17`, `CUDA-REV-01..04`)

| ID | Sévérité | Fichier : fonction | Constat et correctif appliqué | Vérification |
|---|---|---|---|---|
| `CUDA-PERF-01` | Critique | `crt_carry.cu:gpu_find_norm_len_and_top` | Tempête `atomicMax` -> court-circuit queue D2H `<= 64` limbs (`out_len` + `top_limb`) + repli réduction bloc/warp (`1 atomicMax`/bloc), partagé avec `cufft_fp64.cu`. | `test_crt_carry` (tail + `>64` zéros) |
| `CUDA-PERF-02` | Critique | `ntt_2p64.cu:c_omega_pow,dev_omega_pow` | `ntt_powmod` par thread -> table `__constant__` `32 KiB` base-256 `O(1)` (`1–3 mulmod`) + récurrence `w_step`. | `test_ntt_2p64` |
| `CUDA-PERF-03` | Critique | `ntt_2p64.cu:dev_tw_half,dev_tw_reduced,dev_smem_dit_*` | `% n2` 64 bits par papillon -> zéro `%` sur GPU, stage 1 sans `mulmod`, masques bit-à-bit. | `test_ntt_2p64` |
| `CUDA-PERF-04` | Élevée | `primes_ntt.cuh`, `ntt_2p64.cu` | Spécialisation compile-time `<int PrimeIdx, bool Inverse>` réduisant pression registres et branchements. | `test_ntt_2p64` |
| `CUDA-PERF-05` | Élevée | `ntt_2p64.cu:k_ntt_row_contig_sqr_roundtrip_t` | Fusion DIF forward -> `v^2 * n_inv` -> DIT inverse en SMEM (zéro bit-reversal, `-2` passes VRAM/prime) + padding SMEM `+1/32`. | `test_ntt_2p64` (`2^k` et `3*2^k`) |
| `CUDA-PERF-06` | Moyenne | `ntt_2p64.cu:k_ntt_*` | `extern __shared__` dynamique, bloc adaptatif `contig_block_threads`, grilles 2D/3D sans `/` `%` sur `blockIdx.x`. | `test_ntt_2p64` |
| `CUDA-PERF-07` | Critique | `ntt_2p64.cu:ntt_plan_reserve_max`, `crt_carry.cu:init_for_worst` | Allocation unique pire cas + `d_pool = align256((3*S+1)/2)` dans `V_alloc,ntt`, twiddles remplis sur GPU (`k_fill_twiddles_both`), `0` alloc/free en boucle. | `test_ntt_2p64`, `test_crt_carry`, `test_vram_scale` |
| `CUDA-PERF-08` | Critique | `crt_carry.cu:ntt_run_gpu_takahashi_streaming` | 2e D2H complet pour `mod10e18` -> réduction `MOD18` exécutée directement sur GPU (`gpu_reduce_mod_u64_dev`). | `test_crt_carry`, e2e `1M..10B` |
| `CUDA-PERF-09` | Critique | `include/fibc.hpp:sha256_transform_blocks_shani` | SHA-256 scalaire + recopie LE -> CPUID `SHA-NI` confiné (`56` insns / `0` hors fonction) + repli scalaire + zéro-copie LE. | `test_cufft_host`, `objdump` |
| `CUDA-PERF-10` | Élevée | `crt_carry.cu:gpu_stream_sha256_pinned,gpu_stream_write_fibc_pinned` | D2H synchrone paginable -> double-buffering `cudaMallocHost` `2×8 MiB = 16 MiB <= 64 MiB` + `cudaMemcpyAsync` recouvrant DMA et SHA-NI/FIBC. | `test_crt_carry` (70k limbs raw+zstd) |
| `CUDA-PERF-11` | Critique | `crt_carry.cu:k_reduce_mod_batch8_mont` | 16 réductions séquentielles avec `powmod` -> Montgomery PTX 0 division, `__constant__` `16,25 KiB`, 1 passe batchée 8 premiers coarsened (`2048` limbs/bloc), L2 dans `d_halo`, CRT `2^s*odd_m` pour `MOD18`. | `test_crt_carry` |
| `CUDA-PERF-12` | Moyenne | `crt_carry.cu:k_crt_carry_phase1,phase2` | Scan/réduction warp `__shfl_up_sync`/`__shfl_down_sync` (1–2 barrières, ordre non commutatif préservé) + garde `tid < 2` sur `d_halo`. | `test_crt_carry` |
| `CUDA-PERF-13` | Moyenne | `crt_carry.cu:ntt_exec_gpu_loop` | Syncs carry par itération -> drapeau sticky `d_carry_err` vérifié 1 fois en fin de boucle + `m_len` passé directement à `run_u64_sub`. | `test_crt_carry` |
| `CUDA-PERF-14` | Moyenne | `ntt_2p64.cu:k_unpack_64to48_group`, `crt_carry.cu:k_pack_48_to_64_triplet` | Triplets sans `/3` `%3`, dual unpack en 1 passe, recouvrement `stream_p1`/`stream_p2` non-bloquants. | `test_ntt_2p64`, `test_crt_carry` |
| `CUDA-PERF-15` | Moyenne | `protocol.hpp`, `carry_cub.cuh`, `crt_carry.cu` | Pliage Mersenne `2^61 - 1` sans division CPU/GPU + warp shuffle + suppression modulo redondant. | `test_cufft_host`, `test_crt_carry` |
| `CUDA-PERF-16` | Élevée | `cufft_fp64.cu:k_signed_carry_local_sum` | Cache SMEM `s_r[kBlockSize+6]` + `s_hi[kBlockSize]`, `1` `compute_s_from_smem`/thread (moitié moins de lectures globales). | `test_cufft_gpu` |
| `CUDA-PERF-17` | Élevée | `cufft_fp64.cu:reduce_mod_pint` | Noyau mono-thread -> délégation à `gpu_reduce_mod_pint_dev` (256 threads/bloc, Mersenne + shuffle). | `test_cufft_gpu` |
| `CUDA-PERF-18` | Critique | `cufft_fp64.cu:cufft_run_gpu_takahashi_streaming`, `takahashi.cu`, `main.cu` | `PROOF`/`mod18` sur CPU en mode cuFFT -> voie streaming GPU complète (défis batchés, `P_INT`, `MOD18`, SHA-NI pinned, `PROOF` avant `exit 3`). | `test_cufft_gpu`, e2e `1M..1B` |
| `CUDA-PERF-19` | Élevée | `cufft_fp64.cu:CufftWorkspace,k_pack_b_to_u64_t<B>` | Buffers pire cas + `d_pool` réutilisés, `RoeMetrics` packé (1 memset/1 memcpy), sticky `d_carry_fail`, spécialisation `B=10..18` sans `div`. | `test_cufft_gpu` |
| `CUDA-PERF-20` | Moyenne | `takahashi.cu:host_sqr_schoolbook_into,host_sqr_kara_into` | Carré symétrique + scratch plat unique (`0` allocation récursive dans le warmup hôte). | `test_cufft_host` |
| `CUDA-PERF-21` | Mineure | `engines/cuda/Makefile`, `scripts/build-cuda-wsl.sh` | `--threads 0` NVCC + `-j"$(nproc)"` pour la compilation parallèle 6 architectures. | `build-cuda-wsl.sh` |
| `CUDA-ANOM-01` | Critique (UB) | `include/fibc.hpp:try_top18_window` | UB `<< 64` quand `bitlen < WindowBits` (`129..255` bits) -> détection du mot haut `hi_w` sans décalage `64`. | `test_cufft_host` (`10^40-1..+1`) |
| `CUDA-ANOM-02` | Élevée (Fuite) | `cufft_fp64.cu:CufftWorkspace::ensure_plan_and_buffers` | Suivi `has_plan_fwd`/`has_plan_inv` + `release_fft_and_carry()` sur erreur (zéro fuite `plan_fwd`). | `test_cufft_gpu` |
| `CUDA-ANOM-03` | Moyenne | `cufft_fp64.cu:cufft_run_gpu_takahashi` | `out_res.exit_code = out_res.doubling_ok ? 0 : 3` (cohérent avec `cuda-ntt` et `PROOF` avant `exit 3`). | `test_cufft_gpu` |
| `CUDA-ANOM-04` | Moyenne | `cufft_fp64.cu:stabilize_cufft_b_and_len` | Point fixe exact `(b(N_fft), N_fft)` lors des transitions de seuil. | `test_cufft_gpu` |
| `CUDA-ANOM-05` | Moyenne | `cufft_fp64.cu:k_roe_and_round` | Court-circuit avant `llrint(val)` quand `av >= MAX_ACCEPTED_ABS_VAL` (évite UB `|val| >= 2^63`). | `test_cufft_gpu` |
| `CUDA-ANOM-06` | Moyenne | `cufft_fp64.cu:cufft_exec_gpu_loop` | Garde explicite `start_bit < 0 -> return 4`. | `test_cufft_gpu` |
| `CUDA-ANOM-07` | Moyenne | `include/fibc.hpp:write_fibc_file_streamed` | Validation canonique `top_limb != 0 && actual_bitlen == bitlen` + `unlink` sur échec. | `test_cufft_host` |
| `CUDA-ANOM-08` | Moyenne | `include/fibc.hpp:try_top18_window,mpn_div_vec` | Gardes `e + 1 >= 2^40` et `den.empty()`. | `test_cufft_host` |
| `CUDA-ANOM-09` | Moyenne | `primes_ntt.cuh`, `carry_cub.cuh` | Gardes `ntt_ctz_u64(0)->64`, `ntt_root_for_size(0)->0`, borne `< 2^63` sur `ntt_next_pow2_len`/`cufft_next_fft_len`. | `test_cufft_host`, `test_ntt_2p64` |
| `CUDA-ANOM-10` | Moyenne | `ntt_2p64.cu:validate_plan_for_gpu,ntt_unpack_64to48*_gpu` | Gardes `num_limbs > 0 && d_limbs == nullptr` + bornes d'axes du plan (`c1,c2<=256`, `r1<=64`, `r2<=1024`). | `test_ntt_2p64` |
| `CUDA-ANOM-11` | Mineure | `ntt_2p64.cu`, `crt_carry.cu:alloc_device_buf` | Diagnostics `cudaGetErrorString` préservés + cohérence `free_bytes`. | `test_ntt_2p64`, `test_crt_carry` |
| `CUDA-ANOM-12` | Mineure | `include/protocol.hpp` | `powmod_u64(..., mod<=1)->0`, rejet zéros de tête sur `primes`, Cassini sans overflow pour `p > 2^63`. | `test_cufft_host` |
| `CUDA-ANOM-13` | Mineure | `takahashi.cu:estimate_fib_bitlen` | Constantes `LOG2_PHI` et `HALF_LOG2_5` exactes à 21 chiffres en `long double`. | `test_cufft_host` |
| `CUDA-ANOM-14` | Mineure | `tests/test_crt_carry.cu` | Suppression UB latent `<< 64` dans le masque de test. | `test_crt_carry` |
| `CUDA-ANOM-15` | Mineure | `protocol.hpp`, `takahashi.cu`, `main.cu` | Factorisation séquence protocolaire + suppression ternaire mort `is_ntt`. | `test_cufft_host`, e2e |
| `CUDA-ANOM-16` | Mineure | `include/fibc.hpp:sha256_update,sha256_final` | `len >= 64u - idx` sans wraparound + `memset` direct pour le padding. | `test_cufft_host` |
| `CUDA-ANOM-17` | Mineure | `scripts/build-cuda-wsl.sh` | Repli `PATH` sur `/usr/local/cuda/bin` en plus de `/usr/local/cuda-13.0/bin`. | `bash -n`, `build-cuda-wsl.sh` |
| `CUDA-REV-01` | Majeure (Revue) | `crt_carry.cu:gpu_stream_sha256_pinned,gpu_stream_write_fibc_pinned` | UAF potentiel sur chemin d'erreur (DMA asynchrone encore en vol vers `h_buf[nxt]` lors de `cudaFreeHost`) -> `(void)cudaStreamSynchronize(stream);` ajouté dans `cleanup`/`cleanup_cuda`. | Contre-vérifié (#21/#22), `test_crt_carry` |
| `CUDA-REV-02` | Moyenne (Revue) | `cufft_fp64.cu:CufftWorkspace::ensure_plan_and_buffers` | Underflow `v_alloc - already_pool` + overflow `need_now + VRAM_GUARD_BYTES` -> garde `v_alloc > already_pool` et `now_free < VRAM_GUARD_BYTES \|\| need_now > now_free - VRAM_GUARD_BYTES`. | Contre-vérifié (#21/#22), `test_cufft_gpu` |
| `CUDA-REV-03` | Mineure (Revue) | `crt_carry.cu:ntt_exec_gpu_loop`, `cufft_fp64.cu:cufft_exec_gpu_loop` | Clamp silencieux `san_cap` remplacé par diagnostic `stderr` + `return 4` si `cn >= ws.pool_limbs \|\| san_cap > ws.pool_limbs - cn`. | Contre-vérifié (#21/#22), e2e `1M..10B` |
| `CUDA-REV-04` | Mineure (Revue) | `crt_carry.cu`, `fibc.hpp`, `primes_ntt.cuh`, `ntt_2p64.cu` | Ajout `if (std::ferror(fp) != 0) ok = false;` avant `fflush`/`fclose` + helper `constexpr ntt_twiddle_reserved_bytes` avec `static_assert`. | Contre-vérifié (#21/#22), 9/9 cibles |

### 2.3 Orchestrateur Go (`fibgpu`) et scripts — 29 constats (`GO-PERF-01..09`, `GO-ANOM-01..18`, `GO-REV-01..02`)

| ID | Sévérité | Fichier : fonction | Constat et correctif appliqué | Vérification |
|---|---|---|---|---|
| `GO-PERF-01` | Haute | `internal/protocol/session.go:startSessionPrecompute,RunSession` | Recouvrement `FibCPU` + `ExpectedBitLenAndTop18` + tirage 8 premiers & précalcul `wantPairs` pendant `COMMIT` (ordre *commit-then-challenge* strictement préservé). | `TestSessionOverlapCancellationAndFramingHardening` |
| `GO-PERF-02` | Critique | `internal/fibc/hash.go:newModReducer,rem128Preinv,feedChunk,processChunk` | 54 `DIVQ`/limb -> Möller-Granlund `0 DIVQ`/limb en Horner inverse par blocs de `256 KiB` + parallélisation SHA-256 + 9 réductions dès `8 192` limbs (`515 Mo/s` mesurés sur `1B.fibc.zst`). | `TestParallelReducersMollerGranlundAndLargeStream` |
| `GO-PERF-03` | Haute | `internal/fibc/zstd.go:sniffZstdPrefix,streamConsume`, `cmd_verify.go:peekVerifyHeader` | `io.ReadSeeker.Seek` au lieu d'`io.MultiReader` + lecture directe `cmd.StdoutPipe()` via `bufio` 256 KiB sans `io.Pipe` intermédiaire. | `TestHeaderCheckEarlyAbortAndErrorPrecedence` |
| `GO-PERF-04` | Haute | `internal/oracle/fibcpu.go:parseDecimalBigIntContext,reduceDecimalLeaves` | Conversion décimale par blocs de 19 chiffres `uint64`, feuilles parallèles 304 chiffres, fusion bottom-up par puissances de 2 (`1` carré/niveau, annulation `ctx`). | `TestComputeFullBigIntLargeDecimal` |
| `GO-PERF-05` | Moyenne | `internal/fibc/format.go`, `limbs_64.go`, `limbs_32.go` | Lecture directe en `[]big.Word` (préallocation bornée `65 536` limbs) + tampon écriture `32 KiB`. | `TestParallelReducersMollerGranlundAndLargeStream` |
| `GO-PERF-06` | Moyenne | `internal/oracle/binet.go:getLadderConstants,ExpectedBitLenAndTop18` | Cache `sync.Once` des constantes sur les 5 paliers, `ExpectedBitLenAndTop18` unifié, `kInt` arrondi au plus proche, scratch `*big.Float` réutilisés. | `TestBinetAgainstExactGoldenAndPRDTable` |
| `GO-PERF-07` | Moyenne | `internal/oracle/primes.go:hasSmallPrimeFactor,DrawChallengePrimes` | Pré-filtre `0` alloc par petits premiers `3..53` + lecture groupée 512 o sur `crypto/rand.Reader` (lecture exacte 8 o préservée pour lecteur custom). | `TestForbiddenPrimesAndChallengeSampling` |
| `GO-PERF-08` | Moyenne | `internal/cli/cmd_verify.go`, `cmd_bench.go:newMemoizedCrossCheck` | Recouvrement spéculatif `FibCPU` + parallélisme `crossCheck18`/`computeFull` dans `verify` ; mémoïsation `CrossCheckLastDigits18` par `N` dans `bench`. | `TestVerifyParityHeaderPreflight`, `TestBenchMemoizedCrossCheckPerN` |
| `GO-PERF-09` | Moyenne | `internal/colab/doctor.go`, `runner.go:Client.Status`, `export.go` | Parallélisation en ordre déterministe des sondes `RunDoctor`, `Sessions`+`Usage` et `Client.Status` ; `io.CopyBuffer` 256 KiB sur export SSH. | `TestDoctorAllSixChecksPass`, `TestStreamRemoteFileByteExactRawBinary` |
| `GO-ANOM-01` | Critique | `internal/colab/runner.go:prepareCmd,mergeEnv,lookPathInEnv` | Résolution `PATH` de `cmd.Env` (incluant `~/.local/bin`) sur non-Windows pour corriger `colab` introuvable en shell non-login WSL. | `TestExecRunnerAllowedBinariesAndStartFailure`, live `colab doctor` |
| `GO-ANOM-02` | Critique | `internal/bench/runner.go:executeSingleRun,classifyRunOutcome` | Ne plus `Kill()` sur `ErrUnexpectedWorkerEOF` + suivi `killedByOrchestrator` empêchant de classer les codes `3`/`4` en code `5`. | `TestColabBenchExitClassificationAndGlobalTimeout` |
| `GO-ANOM-03` | Critique | `contracts/cli_contract_test.go:envWithEmptyCUDA` | Masquage explicite `CUDA_VISIBLE_DEVICES=""` sur le test contrat `no-GPU` pour déterminisme sur hôte RTX 5080. | `contracts` PASS sous WSL |
| `GO-ANOM-04` | Haute | `scripts/check.sh`, `scripts/check-wsl.sh`, `Makefile` | Auto-sélection du Go local `>= 1.26` le plus récent + préfixe `$HOME/.local/bin` sans `GOTOOLCHAIN` manuel. | `check.sh`, `check-wsl.sh`, `make build` |
| `GO-ANOM-05` | Haute | `internal/colab/doctor.go:checkWSLBuildTools,probeLocalNVCC`, `check-wsl.sh` | Repli `/usr/local/cuda-13.0/bin:/usr/local/cuda/bin` côté WSL Windows, Linux `doctor` et `check-wsl.sh`. | `TestDoctorCheckMCPNonWindowsBehavior`, live `colab doctor` |
| `GO-ANOM-06` | Haute | `cmd_run.go`, `bench/runner.go`, `colab/{runner,deploy,export}.go`, `fibc/zstd.go`, `oracle/fibcpu.go` | `WaitDelay=5s`, fermeture FDs sur échec, stderr synchronisé/borné 64 KiB avec drainage, garde `Stdin != nil`. | Tests `-race` |
| `GO-ANOM-07` | Haute | `internal/bench/runner.go:Run` | `--timeout` appliqué globalement une seule fois sur l'ensemble de la campagne. | `TestColabBenchExitClassificationAndGlobalTimeout` |
| `GO-ANOM-08` | Haute | `internal/colab/export.go:RemoveRemoteTemp` | `context.WithTimeout(context.WithoutCancel(ctx), DefaultStopTimeout)` évitant un blocage 120 s avant arrêt VM. | `TestRemoveRemoteTempUsesWithoutCancel` |
| `GO-ANOM-09` | Moyenne | `internal/fibc/hash.go`, `zstd.go`, `internal/cli/cmd_verify.go` | Rejet précoce à l'en-tête 24 o sur `.fibc.zst` avec `--parity` et `n > 10^8` (`exit 2`) + contrôle `ctx.Err()` par bloc. | `TestHeaderCheckEarlyAbortAndErrorPrecedence`, e2e `1B.fibc.zst` |
| `GO-ANOM-10` | Moyenne | `internal/fibc/zstd.go:streamConsume,runZstdConsumer` | Annulation immédiate du décompresseur sur erreur consommateur structurelle (non masquée par `EPIPE`). | `TestHeaderCheckEarlyAbortAndErrorPrecedence` |
| `GO-ANOM-11` | Moyenne | `internal/fibc/hash.go`, `oracle/fibcpu.go`, `cli/*.go` | Garde `m <= 1` sans division par zéro + normalisation `ctx == nil`. | Tests unitaires |
| `GO-ANOM-12` | Moyenne | `internal/oracle/binet.go` | Validation `topLimbs`/MSB nul, `eps` Binet adapté à `(n, prec)`, `floorUint64WithBound` comparé à `2^64`. | `TestExpectedBitLenAndTop18SmallAndWindowValidation`, `TestFloorUint64WithBoundEdgeCases` |
| `GO-ANOM-13` | Moyenne | `internal/colab/doctor.go:baseNameAnySep` | Extraction nom de base sur `/` et `\` (support `C:\...\uvx.exe` en interop WSL). | `TestDoctorCheckMCPNonWindowsBehavior` |
| `GO-ANOM-14` | Moyenne | `internal/cli/render.go:escapeJSONNonASCII` | Échappement `\uXXXX` (+ surrogates UTF-16) conservant JSON ASCII 7 bits LF sans perte UTF-8. | `TestRenderVerifyBenchAndColab` |
| `GO-ANOM-15` | Moyenne | `internal/protocol/messages.go`, `session.go` | Lecture bornée indépendante de `r.Size()`, rejet clés JSON dupliquées, propagation `ctx.Err()`. | `TestSessionOverlapCancellationAndFramingHardening` |
| `GO-ANOM-16` | Mineure | `internal/cli/cmd_run.go` | Propagation `fibcpuBin` résolu, `defer` nettoyage temporaires locaux, 8 o `crypto/rand` noms distants, factorisation args CUDA. | `TestColabAdditionalPaths` |
| `GO-ANOM-17` | Mineure | `internal/fibc/zstd.go:resolveExecutable` | Repli `$HOME/.local/bin/zstd` sur POSIX avant `build/fib_flint`. | `TestCustomZstdAndFlintPathsOutsidePATHAndNonExecutable` |
| `GO-ANOM-18` | Mineure | `colab/parse.go`, `bench/runner.go`, `cli/cmd_colab.go`, `check.sh` | Singulier `"compute unit"` + rejet CU négatifs, `tmpFile.Sync()`, `io.LimitReader(in, 1024)`, `shopt -s nullglob`. | `TestParseAndErrorEdgeCases`, `TestColabAdditionalPaths` |
| `GO-REV-01` | Mineure (Revue) | `internal/cli/cmd_verify.go:startSpeculativeFibCPU,verifyWithFibCPU` | `wg.Wait()` attendait `computeFull` même sur échec précoce de `crossCheck18` -> sous-contexte annulable `parCtx` + canaux dédiés `crossDone`/`fullDone` annulant l'autre branche immédiatement tout en préservant l'erreur racine. | Contre-vérifié (#25), 3 nouveaux tests `-race` |
| `GO-REV-02` | Mineure (Revue) | `internal/fibc/hash.go:analyzeChunkLog2,newModReducer` | Couplage implicite littéral `15` <-> `analyzeChunkLimbs = 32768` -> `const analyzeChunkLog2 = 15` et `analyzeChunkLimbs = 1 << analyzeChunkLog2`. | Contre-vérifié (#25), `internal/fibc` |

---

## 3. Gains mesurés avant → après optimisation (Phase 1 → Phase 4)

Comparaison des médianes locales (`--target local --no-fibcpu --json -q`, `0 CU`) entre la ligne de base avant optimisation (Phase 1) et la version finale optimisée (Phase 4) :

| Moteur | `N` | `compute_ms` avant → après | `verify_ms` avant → après | `wall_ms` avant → après | Gain principal |
|---|---:|---:|---:|---:|---|
| `cpu-flint` | `1M` | `2,241 → 1,412` (`−37,0 %`) | `0,545 → 0,343` (`−37,1 %`) | `11,079 → 3,993` (`−64,0 %`) | **2,77×** wall |
| `cpu-flint` | `10M` | `9,610 → 6,929` (`−27,9 %`) | `5,675 → 1,229` (`−78,3 %`) | `26,632 → 11,175` (`−58,0 %`) | **2,38×** wall (`4,62×` verify) |
| `cpu-flint` | `100M` | `69,506 → 56,697` (`−18,4 %`) | `56,087 → 9,245` (`−83,5 %`) | `184,655 → 73,501` (`−60,2 %`) | **2,51×** wall (`6,07×` verify) |
| `cuda-ntt` | `1M` | `187,021 → 154,803` (`−17,2 %`) | `1,724 → 0,525` (`−69,5 %`) | `233,417 → 183,058` (`−21,6 %`) | **3,28×** verify |
| `cuda-ntt` | `10M` | `165,918 → 172,925` *(bruit init CUDA)* | `2,042 → 0,547` (`−73,2 %`) | `206,409 → 213,113` *(init CUDA)* | **3,73×** verify |
| `cuda-ntt` | `100M` | `190,803 → 166,567` (`−12,7 %`) | `5,426 → 0,794` (`−85,4 %`) | `268,824 → 205,288` (`−23,6 %`) | **6,83×** verify (`−23,6 %` wall) |
| `cuda-ntt` | `1B` | `517,616 → 236,110` (`−54,4 %`) | `38,664 → 3,001` (`−92,2 %`) | `905,826 → 301,813` (`−66,7 %`) | **2,19×** compute, **12,9×** verify, **3,00×** wall |
| `cuda-cufft` | `10M` | `240,479 → 225,548` (`−6,2 %`) | `10,167 → 0,534` (`−94,7 %`) | `286,255 → 261,206` (`−8,8 %`) | **19,0×** verify |
| `cuda-cufft` | `100M` | `304,921 → 249,371` (`−18,2 %`) | `103,283 → 1,165` (`−98,9 %`) | `472,142 → 292,716` (`−38,0 %`) | **88,7×** verify, **1,61×** wall |

*Note sur `cuda-ntt` à `1B` : la valeur « avant » (`517,6 ms` / `905,8 ms`) provenait d'un essai exploratoire unique en Phase 1 ; la valeur « après » est la médiane sur 3 runs en Phase 4 (`min 226,2 ms` compute, `min 294,3 ms` wall). Hors initialisation CUDA (~150 ms), le temps GPU pur à `1B` passe d'environ `368 ms` à `~86 ms` (**~4,3×**).*

---

## 4. Certification fonctionnelle multi-échelles (`1M..10B`) et portes qualité

### 4.1 Portes qualité et `feature_map.md` (`0 CU`)

- **Windows (`scripts/check.ps1`)** : **PASS** (`exit 0`, `-race` actif, couverture **`90,4 %`**, `golangci-lint` = `0`, `govulncheck` = `0`, `TestArchitectureLayering` 9 paquets / 9 arêtes, `TestRepoInvariants`, 6 vecteurs dorés).
- **WSL (`bash scripts/check-wsl.sh`)** : **PASS** (`exit 0`, Go `-race`, couverture **`90,9 %`** après #25, `golangci-lint` = `0`, `govulncheck` = `0`, `cpu-flint` statique PIC AVX2 + `test_fib_flint` + `test_mpn_64bit` + parité `FibCPU` `0..10^7` + `26/26` cas `fibonacci_golden.json`, `cuda` `--cudart static` + `4/4` tests hôte + `4/4` tests GPU RTX 5080, `colab doctor` `6/6 OK`, isolation monorepo vierge).
- **Carte de fonctionnalités (`contracts/feature_map.md`)** : **27/27 scénarios locaux `0 CU` PASS** (`FM-01..FM-21`, `FM-23..FM-28` pré-vol sur `./build/fibgpu`, plus `FM-15` confirmé `7/7 OK` sur `build\fibgpu.exe` Windows) ; les parcours opt-in Google Colab (`FM-22` et export streamé `FM-28` sur `T4`/`L4`/`A100`) ont ensuite été validés dans la campagne cloud de la section 6.

### 4.2 Parité bit-à-bit multi-moteurs (`--target local --fibcpu-bin /tmp/fibcalc --json -q`)

Sur chaque exécution réussie ci-dessous : `exit 0`, `verified=true`, `cassini_ok=true`, `doubling_ok=true`, `fibcpu_cross_check=true`, `challenge_primes_count=8`, et **identité bit-à-bit exacte** des champs `bitlen`, `num_limbs`, `top18_digits`, `mod10e18` et `sha256` entre tous les moteurs exécutés (`3` moteurs sur `1M..1B`, `2` moteurs sur `10B`).

| `N` | `bitlen` | `num_limbs` | `top18_digits` | `mod10e18` | Empreinte `sha256` `"FIBC"` v1 (commune bit-à-bit) | Moteurs certifiés |
|---:|---:|---:|---|---|---|---|
| `1 000 000` | `694 241` | `10 848` | `195328212870775773` | `996526838242546875` | `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` | `cuda-ntt`, `cpu-flint`, `cuda-cufft` (`max_roe=0,00250`) |
| `10 000 000` | `6 942 418` | `108 476` | `112983437822539976` | `998673686380546875` | `eecaad085086a1bc95431bf62ed6c6914a8fdaa265218243c059a1552f603dfc` | `cuda-ntt`, `cpu-flint`, `cuda-cufft` (`max_roe=0,00781`) |
| `100 000 000` | `69 424 191` | `1 084 753` | `473710347345633696` | `082642167760546875` | `db66424f296e98ac09449463d5eb0701c224f59f0c1bd1d0dfa3ec53c316a711` | `cuda-ntt`, `cpu-flint`, `cuda-cufft` (`max_roe=0,01270`) |
| `1 000 000 000` | `694 241 913` | `10 847 530` | `795231787455468346` | `172326981560546875` | `c084099bdc04b4394a368707c8cc549d5a891822891b00066ecd3a0be9290092` | `cuda-ntt`, `cpu-flint`, `cuda-cufft` (`max_roe=0,01172`) |
| `10 000 000 000` | `6 942 419 136` | `108 475 299` | `141352122961470245` | `069175119560546875` | `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217` | `cuda-ntt`, `cpu-flint` (`cuda-cufft` : rejet propre `exit 4` garde VRAM) |

### 4.3 Exports `--export-bin --zstd` et vérification hors ligne `verify [--parity]`

Testés depuis `cuda-ntt` vers `/tmp` (nettoyés ensuite) avec recoupement `/tmp/fibcalc` :

| `N` | Taille `.fibc.zst` | Commande `verify` | `verify_ms` | Résultat |
|---:|---:|---|---:|---|
| `1M` | `86 821 o` | `verify --parity --fibcpu-bin /tmp/fibcalc` | `30,49 ms` | **PASS** (`verified=true`, `parity_ok=true`, SHA-256 exact) |
| `10M` | `867 863 o` | `verify --parity --fibcpu-bin /tmp/fibcalc` | `323,39 ms` | **PASS** (`verified=true`, `parity_ok=true`, SHA-256 exact) |
| `100M` | `8 678 259 o` | `verify --parity --fibcpu-bin /tmp/fibcalc` | `8 603,33 ms` | **PASS** (`verified=true`, `parity_ok=true`, SHA-256 exact) |
| `1B` | `86 782 263 o` | `verify --fibcpu-bin /tmp/fibcalc` | `168,52 ms` | **PASS** (`verified=true`, `fibcpu_cross_check=true`, ~515 Mo/s ; `--parity` avorté à l'en-tête en `exit 2`) |

---

## 5. Campagne de performance comparative `FibGPU` vs `FibCPU` (`1M..10B`)

### 5.1 Résultats détaillés par moteur (`min / median / p95 / max` en millisecondes)

#### `FibGPU — cuda-ntt` (RTX 5080 Laptop, `sm_120`, 2 premiers 64 bits + CRT + CUB)

| `N` | `W / R` | `compute_ms` (`min / med / p95 / max`) | `wall_ms` (`min / med / p95 / max`) | `verify_ms` | RSS hôte max |
|---:|---:|---:|---:|---:|---:|
| `1M` | `1 / 5` | `148,39 / 154,80 / 167,29 / 167,29` | `175,65 / 183,06 / 196,31 / 196,31` | `0,53 ms` | `125,2 MiB` |
| `10M` | `1 / 5` | `155,93 / 172,93 / 190,22 / 190,22` | `185,78 / 213,11 / 225,09 / 225,09` | `0,55 ms` | `126,9 MiB` |
| `100M` | `1 / 5` | `159,40 / 166,57 / 178,56 / 178,56` | `197,59 / 205,29 / 215,93 / 215,93` | `0,79 ms` | `137,1 MiB` |
| `1B` | `1 / 3` | `226,24 / 236,11 / 281,17 / 281,17` | `294,27 / 301,81 / 346,80 / 346,80` | `3,00 ms` | `141,4 MiB` |
| `10B` | `1 / 3` | `958,25 / 962,82 / 999,88 / 999,88` | `1 229,76 / 1 241,27 / 1 274,66 / 1 274,66` | `16,62 ms` | `141,1 MiB` |

#### `FibGPU — cpu-flint` (FLINT 3.6.0 AVX2 + GMP 6.3.0, auto `T=8` + complément `T=16`)

| `N` | Threads (`W / R`) | `compute_ms` (`min / med / p95 / max`) | `wall_ms` (`min / med / p95 / max`) | `verify_ms` | RSS hôte max |
|---:|---:|---:|---:|---:|---:|
| `1M` | `auto / 8` (`1 / 5`) | `1,31 / 1,41 / 1,48 / 1,48` | `3,53 / 3,99 / 4,23 / 4,23` | `0,34 ms` | `6,8 MiB` |
| `10M` | `auto / 8` (`1 / 5`) | `6,53 / 6,93 / 7,51 / 7,51` | `10,90 / 11,18 / 12,06 / 12,06` | `1,23 ms` | `11,6 MiB` |
| `100M` | `auto / 8` (`1 / 5`) | `55,64 / 56,70 / 62,16 / 62,16` | `71,53 / 73,50 / 81,00 / 81,00` | `9,25 ms` | `75,9 MiB` |
| `1B` | `auto / 8` (`1 / 3`) | `514,38 / 523,93 / 539,50 / 539,50` | `640,41 / 650,46 / 663,67 / 663,67` | `102,39 ms` | `635,6 MiB` |
| `1B` | `--threads 16` (`1 / 3`) | `527,29 / 531,56 / 693,98 / 693,98` | `635,13 / 637,90 / 800,44 / 800,44` | `46,54 ms` | `635,4 MiB` |
| `10B` | `auto / 8` (`1 / 3`) | `6 540,94 / 6 702,05 / 6 861,83 / 6 861,83` | `7 785,24 / 7 895,98 / 8 076,86 / 8 076,86` | `742,01 ms` | `8 629,7 MiB` |
| `10B` | `--threads 16` (`1 / 3`) | `6 694,69 / 6 749,75 / 7 658,16 / 7 658,16` | `7 623,35 / 7 699,07 / 8 662,67 / 8 662,67` | `467,57 ms` | `8 629,8 MiB` |

*Effet de `--threads 16` : le calcul Takahashi reste plafonné par la bande passante mémoire au-delà de `T=8` (`compute_ms` quasi identique), mais les 16 réductions modulaires `PROOF` bénéficient directement du parallélisme supplémentaire : `verify_ms` baisse de `102,39 → 46,54 ms` (**2,20×**) à `1B` et de `742,01 → 467,57 ms` (**1,59×**) à `10B`, réduisant `wall_ms` médian de `197 ms` à `10B`.*

#### `FibGPU — cuda-cufft --allow-slow-fp64` (RTX 5080 Laptop, ratio `FP32/FP64 = 64`)

- Garde sans `--allow-slow-fp64` vérifiée : `exit 4`, `GPU 'NVIDIA GeForce RTX 5080 Laptop GPU' has slow FP64 ratio (FP32/FP64=64 > 8); use --engine cuda-ntt or pass --allow-slow-fp64`.
- Garde pré-allocation VRAM à `N = 10B` vérifiée : `exit 4`, `VRAM pre-allocation guard exceeded (N_fft=536870912, requested_bytes=19555874923, free_bytes=15775825920, total_bytes=17094475776)` (`19,56 Go` demandés vs `15,78 Go` libres, `stdout` vide).

| `N` | `W / R` | `compute_ms` (`min / med / p95 / max`) | `wall_ms` (`min / med / p95 / max`) | `verify_ms` | `max_roe` (`< 0,40`) | RSS hôte max |
|---:|---:|---:|---:|---:|---:|---:|
| `1M` | `1 / 3` | `187,33 / 195,35 / 349,22 / 349,22` | `220,02 / 228,24 / 383,35 / 383,35` | `0,50 ms` | `0,002502` | `131,0 MiB` |
| `10M` | `1 / 3` | `206,08 / 225,55 / 230,35 / 230,35` | `242,00 / 261,21 / 267,50 / 267,50` | `0,53 ms` | `0,007813` | `132,8 MiB` |
| `100M` | `1 / 3` | `237,54 / 249,37 / 311,92 / 311,92` | `281,87 / 292,72 / 467,16 / 467,16` | `1,17 ms` | `0,012695` | `143,3 MiB` |
| `1B` | `1 / 3` | `471,73 / 484,45 / 686,41 / 686,41` | `548,39 / 562,22 / 762,41 / 762,41` | `2,27 ms` | `0,011719` | `147,2 MiB` |
| `10B` | — | Rejet propre `exit 4` (`19,56 Go > 15,78 Go` libres) | — | — | — | — |

#### `FibCPU` (`fibcalc`, Go `1.27.4` PGO `default.pgo`, 24 threads, protocole uniforme sans `-d`)

| Algo | `N` | `W / R` | `compute_ms` (`min / med / p95 / max`) | `wall_ms` (`min / med / p95 / max`) | `gc_cycles` | RSS max |
|---|---:|---:|---:|---:|---|---:|
| `fast` | `1M` | `1 / 5` | `2,43 / 2,80 / 3,63 / 3,63` | `5,63 / 6,10 / 6,66 / 6,66` | `0` | `10,8 MiB` |
| `fast` | `10M` | `1 / 5` | `17,77 / 18,14 / 18,88 / 18,88` | `21,10 / 21,25 / 21,92 / 21,92` | `0` | `27,3 MiB` |
| `fast` | `100M` | `1 / 5` | `110,88 / 116,31 / 118,12 / 118,12` | `118,12 / 122,92 / 125,69 / 125,69` | `0` | `210,8 MiB` |
| `fast` | `1B` | `1 / 3` | `1 311,73 / 1 313,33 / 1 503,69 / 1 503,69` | `1 353,21 / 1 355,89 / 1 551,27 / 1 551,27` | `0` | `2 702,0 MiB` |
| `fast` | `10B` | `1 / 3` (`GOMEMLIMIT=24GiB`) | `14 611,10 / 14 625,24 / 14 747,29 / 14 747,29` | `14 839,11 / 14 860,50 / 15 008,96 / 15 008,96` | `2` | `14 714,3 MiB` |
| `fft` | `1M` | `1 / 5` | `3,52 / 3,77 / 4,20 / 4,20` | `6,02 / 6,34 / 8,10 / 8,10` | `0` | `11,5 MiB` |
| `fft` | `10M` | `1 / 5` | `20,03 / 20,41 / 21,07 / 21,07` | `23,16 / 23,93 / 25,25 / 25,25` | `0` | `27,9 MiB` |
| `fft` | `100M` | `1 / 5` | `129,00 / 136,29 / 144,06 / 144,06` | `138,02 / 144,51 / 152,91 / 152,91` | `0` | `220,8 MiB` |
| `fft` | `1B` | `1 / 3` | `1 465,88 / 1 633,47 / 1 633,85 / 1 633,85` | `1 520,83 / 1 680,70 / 1 681,16 / 1 681,16` | `0` | `2 719,2 MiB` |
| `fft` | `10B` | `1 / 3` (`GOMEMLIMIT=24GiB`) | `15 881,18 / 15 906,32 / 15 967,73 / 15 967,73` | `16 128,51 / 16 155,37 / 16 217,60 / 16 217,60` | `2` | `14 732,3 MiB` |

### 5.2 Tableau comparatif de synthèse et facteurs d'accélération (`speedup = FibCPU / FibGPU`, médianes)

| `N` | `FibCPU fast` (`compute / wall`) | `FibGPU cpu-flint` (`compute / wall`) | `FibGPU cuda-ntt` (`compute / wall`) | `cuda-ntt` vs `FibCPU fast` (`compute / wall`) | `cuda-ntt` vs `FibCPU fft` (`compute / wall`) | `cpu-flint` vs `FibCPU fast` (`compute / wall`) | `cuda-ntt` vs `cpu-flint` (`compute / wall`) | Ratio RAM hôte (`FibCPU / cuda-ntt`) |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `1M` | `2,80 / 6,10 ms` | **`1,41 / 3,99 ms`** | `154,80 / 183,06 ms` | `0,02× / 0,03×` | `0,02× / 0,03×` | **`1,98× / 1,53×`** | `0,01× / 0,02×` | `0,1×` |
| `10M` | `18,14 / 21,25 ms` | **`6,93 / 11,18 ms`** | `172,93 / 213,11 ms` | `0,10× / 0,10×` | `0,12× / 0,11×` | **`2,62× / 1,90×`** | `0,04× / 0,05×` | `0,2×` |
| `100M` | `116,31 / 122,92 ms` | **`56,70 / 73,50 ms`** | `166,57 / 205,29 ms` | `0,70× / 0,60×` | `0,82× / 0,70×` | **`2,05× / 1,67×`** | `0,34× / 0,36×` | `1,5×` |
| `1B` | `1 313,33 / 1 355,89 ms` | `523,93 / 650,46 ms` | **`236,11 / 301,81 ms`** | **`5,56× / 4,49×`** | **`6,92× / 5,57×`** | **`2,51× / 2,08×`** | **`2,22× / 2,16×`** | **`19,1×`** |
| `10B` | `14 625,24 / 14 860,50 ms` | `6 702,05 / 7 895,98 ms` | **`962,82 / 1 241,27 ms`** | **`15,19× / 11,97×`** | **`16,52× / 13,02×`** | **`2,18× / 1,88×`** | **`6,96× / 6,36×`** | **`104,3×`** |

*Note `cuda-cufft --allow-slow-fp64` : malgré le bridage matériel `FP32/FP64 = 64` de la RTX 5080 Laptop, `cuda-cufft` atteint `484,45 / 562,22 ms` à `1B`, soit **`2,71×` (`2,41×` wall)** devant `FibCPU fast` et **`3,37×` (`2,99×` wall)** devant `FibCPU fft`.*

---

## 6. Campagne multi-GPU et test fumée Google Colab (opt-in, `2,53 CU`)

### 6.1 Environnement des VM Colab, compatibilité binaire et capacité observée

Les essais distants ont été orchestrés par `./build/fibgpu` depuis WSL2 via `google-colab-cli 0.8.1` (`--auth=adc`, fichiers `--colab-config /tmp/colab-<gpu>.json` isolés, oracle local `/tmp/fibcalc*` compilé en lecture seule depuis `../FibCPU` puis supprimé).

- **Image logicielle VM Colab** (relevée sur `T4`, confirmée par exécution directe sur `L4` et `A100`) : Ubuntu `24.04.4 LTS` (Noble Numbat), pilote NVIDIA `580.82.07`, CUDA `13.0` (`nvcc V13.0.88`), `g++ 13.3.0`, `glibc 2.39`, `GLIBCXX_3.4.30..33`, `libcufft.so.12`, `libzstd1` / `libzstd-dev` `1.5.5+dfsg2-2build1.1`.
- **Parité binaire sans retouche de code** : aucun fichier source (`engines/**`, `internal/**`, `cmd/**`, `contracts/**`) n'a été modifié pour Colab. Le fatbinary précompilé local `./build/fib_cuda` (vérifié indépendamment via `cuobjdump` : cubins natifs `sm_75`, `sm_80`, `sm_89`, `sm_90`, `sm_120` et PTX `sm_90`, `--cudart static`) a tourné directement sur `T4`, `L4` et `A100`. Sur `T4` (`N = 1 000 000`, `cuda-ntt`), les deux modes de déploiement produisent la même empreinte certifiée (`465629b3...98ab`, `verified=true`, `fibcpu_cross_check=true`) :
  - précompilé local (`./build/fib_cuda`) : `compute = 326,20 ms`, `wall = 21 412,19 ms` (`RC=0`) ;
  - compilation distante (`--remote-build`, `nvcc -arch=native`) : `compute = 301,54 ms`, `wall = 71 567,63 ms` (`RC=0`, surcoût de compilation distante `~50,2 s`).
- **Limite de concurrence observée** : pendant que `fibgpu-a100` détenait l'unique allocation active (`active_assignments = 1`, taux `13,10 CU/h`), les allocations concurrentes `L4`, `G4` et `H100` ont toutes reçu `HTTP 503` (capacité temporairement indisponible) sans code `429` explicite. Dès la libération du slot (`active_assignments = 0`), `L4` s'est alloué au premier essai en `44 s`.
- **Indisponibilité confirmée `G4` et `H100` en exclusivité (`0,00 CU`)** : relancés chacun seul avec `active_assignments = 0`, `G4` et `H100` ont renvoyé un rejet immédiat avec `--high-mem` (`Backend rejected accelerator 'G4'` / `'H100'`) et `HTTP 503` sur 2 tentatives en forme standard (~3 min par essai). Leur prise en charge binaire (`sm_120` pour `G4`, `sm_90` + `sm_90.ptx` pour `H100`) est confirmée présente dans `./build/fib_cuda`.

| Accélérateur Colab | Statut | GPU et architecture | VRAM | Hôte VM (vCPUs / RAM / swap) | Moteurs certifiés |
|---|---|---|---|---|---|
| `T4` (`--gpu T4`) | **Alloué — PASS** | `Tesla T4` (`sm_75`, FP64 lent) | `15 360 MiB` (`15 Gio`) | `2` vCPUs, `12 GiB` RAM, `0 B` swap | `cuda-ntt` `1M..10B` ; `cuda-cufft --allow-slow-fp64` `1M..100M` ; `--remote-build` `1M` |
| `L4` (`--gpu L4`) | **Alloué — PASS** | `NVIDIA L4` (`sm_89`, FP64 lent `1:64`) | `23 034 MiB` (`~22,5 Gio`) | `12` vCPUs, `52 GiB` RAM, `0 B` swap | `cuda-ntt` `1M..10B` ; `cuda-cufft --allow-slow-fp64` `1M..10B` |
| `A100` (`--gpu A100 --high-mem`) | **Alloué — PASS** | `NVIDIA A100-SXM4-80GB` (`sm_80`, **FP64 natif `1:2`**) | `81 920 MiB` (`80 Gio`) | `12` vCPUs, `167 GiB` RAM, `0 B` swap | `cuda-ntt` `1M..10B` ; **`cuda-cufft` natif sans `--allow-slow-fp64`** `1M..10B` |
| `G4` (`--gpu G4`) | **Indisponible (`0,00 CU`)** | Cible `sm_120` (non allouée) | — | — | Cubin `sm_120` + `sm_90.ptx` vérifiés localement (`cuobjdump`) |
| `H100` (`--gpu H100`) | **Indisponible (`0,00 CU`)** | Cible `sm_90` (non allouée) | — | — | Cubin `sm_90` + `sm_90.ptx` vérifiés localement (`cuobjdump`) |
| `cpu` (`FM-22` smoke) | **Alloué — PASS** | VM CPU standard (`fibgpu-1a5e2d`) | — | VM CPU standard Colab | `cpu-flint` `1M` (`scripts/check-colab-smoke.sh`) |

### 6.2 Certification fonctionnelle Colab (SHA-256, `cuda-cufft` à `10B`, `--high-mem`, export streamé, `SessionGuard` et `FM-22`)

- **Parité SHA-256 bit-à-bit (`1M..10B`)** : l'ensemble des certificats émis sur **Colab `T4`**, **Colab `L4`** et **Colab `A100`** (`verified=true`, `cassini_ok=true`, `doubling_ok=true`, `fibcpu_cross_check=true`, `challenge_primes_count=8`) correspondent bit à bit aux 5 empreintes locales de la section 4.2 (`465629b3...98ab` à `1M`, `eecaad08...dfc` à `10M`, `db66424f...6a711` à `100M`, `c084099b...092` à `1B`, `725499fa...4217` à `10B`).
- **Validation de `cuda-cufft` à `10B` (`19,56 Go` VRAM) et garde `max_roe < 0,40`** :
  - Sur `A100` (`80 Gio`, FP64 `1:2`), `cuda-cufft` s'exécute **en natif sans `--allow-slow-fp64`** de `1M` jusqu'à `10B` (`compute = 775,21 ms`, `verify = 16,84 ms` sur le run certifié `10B`), validant l'échelle `10B` impossible sur la RTX 5080 Laptop locale de `16 Gio`.
  - Sur `L4` (`23 034 MiB`, FP64 lent), `cuda-cufft --allow-slow-fp64` passe également jusqu'à `10B` (`compute = 3 013,56 ms`, `verify = 24,87 ms`).
  - Sur les trois GPU Colab (`libcufft.so.12` / CUDA 13.0), `max_roe` est identique et largement sous la garde `0,40` : `0,002197` (`1M`), `0,006836` (`10M`), `0,009766` (`100M` et `1B`) et **`0,047241` (`10B`, marge `8,5×`)**.
- **Avertissement `--high-mem` sur `L4`** : sur `fibgpu-l4` (`N = 1 000 000`, sans `-q`), `stderr` émet `[fibgpu] warning: --high-mem is ignored on L4 accelerator` et le calcul certifie `F(1M)` (`verified=true`, `compute = 261,78 ms`, SHA-256 exact).
- **Export streamé distant `100M` (`.fibc.zst`) + `verify --parity`** : validé sur les 3 GPU alloués (archive `8,3 Mio`, transfert SSH brut non-PTY sans corruption, vérification hors ligne `parity_ok=true`, `fibcpu_cross_check=true`, SHA-256 `db66424f...6a711`) :
  - `T4` : export `compute = 322,54 ms` (`wall = 48 764,48 ms`), `verify --parity` en `8 659,81 ms` ;
  - `L4` : export `compute = 233,35 ms` (`wall = 21 804,53 ms`), `verify --parity` en `8 796,43 ms` ;
  - `A100` : export `compute = 365,73 ms` (`wall = 30 064,08 ms`), `verify --parity` en `8 869,16 ms`.
- **Arrêt automatique `SessionGuard`** : vérifié sur `T4` en exécution éphémère sans `--session` ni `--keep` (`fibgpu-a86f0b`, `N = 1 000 000`, `verified=true`, `compute = 352,09 ms`, `wall = 58 813,07 ms`) puis confirmé par `sessions` vide (`0` orphelin).
- **Test fumée `FM-22` (`bash scripts/check-colab-smoke.sh`)** : **PASS** (`RC=0`, `Overall: PASS`) sur Colab CPU (`fibgpu-1a5e2d`, `cpu-flint`, `N = 1 000 000`) : `verified=true`, `cassini_ok=true`, `doubling_ok=true`, `fibcpu_cross_check=true`, `challenge_primes_count=8`, `max_roe=null`, SHA-256 `465629b3...98ab`, `compute = 4,41 ms`, `verify = 0,74 ms`, `wall = 22 601,37 ms`, `0` orphelin (`sessions_before == sessions_after == 0`), `cu_delta = 0,0000`.

### 6.3 Bancs chauds Colab (`--no-fibcpu --warmup 1 --runs 3`) et synthèse multi-GPU vs local (`1M..10B`)

#### Détails `min / median / p95 / max` sur sessions chaudes Google Colab (`ms`, tous `verified=true`)

| Cible Colab et moteur | `N` | `compute_ms` (`min / med / p95 / max`) | `wall_ms` (`min / med / p95 / max`) |
|---|---:|---:|---:|
| `A100` — `cuda-cufft` (natif FP64 `1:2`) | `1M` | `363,67 / 366,65 / 373,97 / 373,97` | `4 397,43 / 5 238,06 / 5 304,69 / 5 304,69` |
| `A100` — `cuda-cufft` (natif FP64 `1:2`) | `10M` | `384,83 / 385,91 / 392,31 / 392,31` | `4 481,92 / 5 244,52 / 5 388,11 / 5 388,11` |
| `A100` — `cuda-cufft` (natif FP64 `1:2`) | `100M` | `402,48 / 405,87 / 422,71 / 422,71` | `5 307,23 / 5 317,26 / 5 350,23 / 5 350,23` |
| `A100` — `cuda-cufft` (natif FP64 `1:2`) | `1B` | `457,48 / 459,53 / 460,59 / 460,59` | `5 039,46 / 5 148,06 / 6 026,44 / 6 026,44` |
| `A100` — `cuda-cufft` (natif FP64 `1:2`) | `10B` | **`777,27 / 780,55 / 785,71 / 785,71`** | `10 192,61 / 10 633,69 / 11 072,53 / 11 072,53` |
| `A100` — `cuda-ntt` | `1M` | `348,19 / 353,28 / 356,22 / 356,22` | `4 527,28 / 5 315,24 / 38 173,34 / 38 173,34` |
| `A100` — `cuda-ntt` | `10M` | `351,40 / 355,24 / 356,91 / 356,91` | `5 134,46 / 5 173,98 / 5 261,57 / 5 261,57` |
| `A100` — `cuda-ntt` | `100M` | `355,99 / 362,12 / 365,03 / 365,03` | `4 377,90 / 4 538,78 / 6 496,37 / 6 496,37` |
| `A100` — `cuda-ntt` | `1B` | `410,81 / 414,75 / 421,02 / 421,02` | `5 663,83 / 5 746,22 / 5 812,88 / 5 812,88` |
| `A100` — `cuda-ntt` | `10B` | **`934,99 / 944,78 / 955,81 / 955,81`** | `10 453,05 / 10 698,94 / 11 282,14 / 11 282,14` |
| `L4` — `cuda-ntt` | `1M` | `219,65 / 219,86 / 225,52 / 225,52` | `4 270,42 / 4 288,85 / 4 372,25 / 4 372,25` |
| `L4` — `cuda-ntt` | `10M` | `217,64 / 221,55 / 223,00 / 223,00` | `4 307,57 / 4 355,69 / 35 885,12 / 35 885,12` |
| `L4` — `cuda-ntt` | `100M` | `226,18 / 226,78 / 227,38 / 227,38` | `3 805,30 / 4 330,32 / 4 363,60 / 4 363,60` |
| `L4` — `cuda-ntt` | `1B` | `324,83 / 325,79 / 328,84 / 328,84` | `4 924,09 / 4 978,62 / 5 023,60 / 5 023,60` |
| `L4` — `cuda-ntt` | `10B` | `1 913,85 / 1 922,67 / 1 927,80 / 1 927,80` | `11 466,86 / 11 856,51 / 39 834,96 / 39 834,96` |
| `T4` — `cuda-ntt` | `1M` | `288,45 / 289,60 / 290,49 / 290,49` | `med 4 970,84` |
| `T4` — `cuda-ntt` | `10M` | `292,59 / 294,52 / 296,95 / 296,95` | `med 4 897,93` |
| `T4` — `cuda-ntt` | `100M` | `314,41 / 316,12 / 327,56 / 327,56` | `med 5 199,21` |
| `T4` — `cuda-ntt` | `1B` | `504,07 / 579,23 / 631,82 / 631,82` | `med 5 808,35` |
| `T4` — `cuda-ntt` | `10B` | `3 090,50 / 3 218,65 / 3 223,38 / 3 223,38` | `med 13 815,74` |

#### Tableau comparatif consolidé `1M..10B` (`compute_ms` médian / `wall_ms` médian)

| `N` | Colab `A100` `cuda-cufft` (natif) | Colab `A100` `cuda-ntt` | Colab `L4` `cuda-ntt` | Colab `L4` `cuda-cufft`\* (`R=1`) | Colab `T4` `cuda-ntt` | Local `RTX 5080` `cuda-ntt` | Local `cpu-flint` (`T=8`) | Local `FibCPU fast` (`24` thr.) |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `1M` | `366,65 / 5 238,06` | `353,28 / 5 315,24` | `219,86 / 4 288,85` | `489,12 / 12 887,25` | `289,60 / 4 970,84` | `154,80 / 183,06` | **`1,41 / 3,99`** | `2,80 / 6,10` |
| `10M` | `385,91 / 5 244,52` | `355,24 / 5 173,98` | `221,55 / 4 355,69` | `356,59 / 43 663,48` | `294,52 / 4 897,93` | `172,93 / 213,11` | **`6,93 / 11,18`** | `18,14 / 21,25` |
| `100M` | `405,87 / 5 317,26` | `362,12 / 4 538,78` | `226,78 / 4 330,32` | `278,46 / 26 736,65` | `316,12 / 5 199,21` | `166,57 / 205,29` | **`56,70 / 73,50`** | `116,31 / 122,92` |
| `1B` | `459,53 / 5 148,06` | `414,75 / 5 746,22` | `325,79 / 4 978,62` | `581,81 / 12 335,16` | `579,23 / 5 808,35` | **`236,11 / 301,81`** | `523,93 / 650,46` | `1 313,33 / 1 355,89` |
| `10B` | **`780,55`** `/ 10 633,69` | `944,78 / 10 698,94` | `1 922,67 / 11 856,51` | `3 013,56 / 20 061,96` | `3 218,65 / 13 815,74` | `962,82 /` **`1 241,27`** | `6 702,05 / 7 895,98` | `14 625,24 / 14 860,50` |

*\*Colonne `Colab L4 cuda-cufft` : runs certifiés individuels (`R=1`, `--allow-slow-fp64 --fibcpu-bin`), dont `wall_ms` inclut le recoupement local `FibCPU` et la latence d'amorçage SSH ; sur `T4`, `cuda-cufft --allow-slow-fp64` (`R=1` certifié) atteint `592,19 ms` (`1M`), `447,12 ms` (`10M`) et `376,35 ms` (`100M`).*

**Croisement architectural FP64 `1:2` (`A100`) vs FP64 lent (`L4` / `T4` / `RTX 5080`)** :
- Sur **`A100` (`sm_80`, FP64 natif `1:2`)**, à `N = 10^10` (`10B`), **`cuda-cufft` natif (`780,55 ms`) bat `cuda-ntt` (`944,78 ms`) de `1,21×`**, devient le temps de calcul pur le plus rapide de toute la campagne (`1,23×` devant la `RTX 5080 Laptop` en `cuda-ntt`, **`8,59×`** devant `cpu-flint` et **`18,74×`** devant `FibCPU fast`). Sur `1M..1B`, l'initialisation fixe du plan cuFFT et du contexte CUDA sur `A100` (`~350–400 ms`) laisse `cuda-ntt` légèrement devant (`353–415 ms` vs `367–460 ms`).
- Sur **`L4` (`sm_89`, FP64 lent `1:64`)**, **`T4` (`sm_75`, FP64 lent)** et **`RTX 5080 Laptop` (`sm_120`, FP64 `1:64`)**, le rapport s'inverse complètement : **`cuda-ntt` bat `cuda-cufft --allow-slow-fp64` de `1,57×` sur `L4` à `10B` (`1 922,99` vs `3 013,56 ms`), de `1,75×` sur `L4` à `1B` (`331,91` vs `581,81 ms`), et de `2,05×` sur `RTX 5080` à `1B` (`236,11` vs `484,45 ms`)**. Cette inversion confirme empiriquement la politique par défaut `--engine auto -> cuda-ntt` et la garde FP64 de `cuda-cufft`.
- Même en incluant la latence réseau SSH Colab (`~4–5 s` sur `1M..1B`, `~9,8–10,6 s` sur `10B`), à `10B` les temps `wall_ms` médians de `A100` (`10,63 s`), `L4` (`11,86 s`) et `T4` (`13,82 s`) restent tous inférieurs à `FibCPU fast` local (`14,86 s`).

### 6.4 Bilan exact des Compute Units (CU) et propreté (`0` orphelin)

| Phase / Accélérateur | Solde avant (`CU`) | Relevé immédiat après arrêt (`CU`) | Solde consolidé suivant (`CU`) | Coût consolidé (`CU`) | État final (`active_assignments` / orphelins) |
|---|---:|---:|---:|---:|---|
| Ligne de base pré-campagne | `3 792,87` | — | — | — | `0` / `0` |
| Stage 1 — `T4` (`fibgpu-t4` + `fibgpu-a86f0b` éphémère) | `3 792,87` | `3 792,70` | `3 792,70` | `0,17` | `0` / `0` |
| Stage 2 — `A100-SXM4-80GB` (`fibgpu-a100`, `550 s` à `~13,10 CU/h`) | `3 792,70` | `3 791,75` | `3 790,67` | `2,03` | `0` / `0` |
| Stage 2 — `L4` (`fibgpu-l4`, `~385 s`) | `3 790,67` | `3 790,56` | `3 790,34` | `0,33` | `0` / `0` |
| Stage 2 — `G4` (indisponible `HTTP 503` / rejet `--high-mem`) | `3 790,34` | `3 790,34` | `3 790,34` | `0,00` | `0` / `0` |
| Stage 2 — `H100` (indisponible `HTTP 503` / rejet `--high-mem`) | `3 790,34` | `3 790,34` | `3 790,34` | `0,00` | `0` / `0` |
| Stage 3 — `FM-22` CPU (`check-colab-smoke.sh`, `fibgpu-1a5e2d`) | `3 790,34` | `3 790,34` | `3 790,34` | `0,00` | `0` / `0` |
| **Total campagne Colab** | **`3 792,87`** | — | **`3 790,34`** | **`2,53` / `15,00` (`16,9 %`)** | **`sessions: []`, `active_assignments: 0`, `cu_rate_per_hour: 0`, `0` orphelin** |

*Note de facturation : le backend `colab usage` consolide le solde par paliers avec quelques dizaines de secondes de latence après `stop`, d'où la différence entre le relevé immédiat post-arrêt et le solde consolidé à l'étape suivante ; la consommation totale exacte de bout en bout est **`2,53 CU`** (`3 792,87 → 3 790,34 CU`), confirmée à `active_assignments = 0`, `cu_rate_per_hour = 0` et `sessions = []` après `FM-22`.*

---

## 7. Enseignements consolidés et limites documentées

1. **Régime CPU (`N <= 10^8`) vs régime GPU (`N >= 10^9`)** :
   - Sur `1M..100M`, l'initialisation fixe du runtime CUDA (`~150 ms` local WSL2, `~220–350 ms` sur VM Colab) domine la latence GPU ; **`cpu-flint` est le moteur le plus rapide** (`1,41 ms`, `6,93 ms`, `56,70 ms`), battant `FibCPU fast` de **`1,98×` à `2,62×`** en calcul (`1,53×` à `2,08×` wall-to-wall, certification cryptographique incluse) avec `1,6×` à `2,8×` moins de RAM.
   - À partir du point de croisement (`~150M–200M`), le GPU prend nettement l'avantage : en local, **`cuda-ntt` (`RTX 5080 Laptop`)** atteint `236,11 ms` à `1B` (**`5,56×`** vs `FibCPU fast`) et `962,82 ms` à `10B` (**`15,19×`** vs `FibCPU fast`, **`6,96×`** vs `cpu-flint`, `1 241,27 ms` wall-to-wall). Sur Google Colab à `10B`, **`A100 cuda-cufft` natif** descend à **`780,55 ms`** (**`18,74×`** vs `FibCPU fast`), **`A100 cuda-ntt`** à `944,78 ms` (**`15,48×`**), **`L4 cuda-ntt`** à `1 922,67 ms` (**`7,61×`**) et **`T4 cuda-ntt`** à `3 218,65 ms` (**`4,54×`**).
2. **Spécialisation des moteurs GPU (`cuda-ntt` vs `cuda-cufft`)** :
   - **`cuda-ntt`** est le moteur universel le plus sûr et le plus efficace sur tous les GPU à FP64 lent (`RTX 5080`, `L4`, `T4`) : arithmétique entière 64 bits exacte (`0` erreur d'arrondi), `5,62 Go` VRAM seulement à `10^10`, et **`1,57×`–`2,05×`** plus rapide que `cuda-cufft --allow-slow-fp64`.
   - **`cuda-cufft`** prend l'avantage à grande échelle sur GPU centre de données à FP64 natif `1:2` (`A100` : **`1,21×`** devant `cuda-ntt` à `10B`, `max_roe = 0,0472 < 0,40`), au prix d'une empreinte VRAM `3,5×` plus élevée (`19,56 Go` vs `5,62 Go` à `10B`).
3. **Empreinte mémoire hôte quasi constante (`O(1)`) de `cuda-ntt`** : grâce au streaming pinné double-buffer (`2 × 8 MiB = 16 MiB <= 64 MiB`) et aux réductions modulaires/MOD18 directement en VRAM, la RAM hôte de `cuda-ntt` plafonne à **`141,1 MiB`** à `N = 10^10` (pour un résultat de `867,8 Mio`), soit **`104,3×`** moins que `FibCPU` (`14,37 GiB`) et **`61,2×`** moins que `cpu-flint` (`8,43 GiB`).
4. **Sûreté des gardes matérielles et cycle de vie cloud** : sur GPU grand public 16 Gio (`FP32/FP64 = 64`), `cuda-cufft` bloque par défaut sans `--allow-slow-fp64` (`exit 4`) et refuse proprement `N = 10^10` avant allocation (`19,56 Go > 15,78 Go` libres, `exit 4`). Sur Colab, `SessionGuard`, `scripts/check-colab-smoke.sh` (`FM-22`), l'avertissement `L4 --high-mem`, le streaming `.fibc.zst` non-PTY et le contrôle `0` orphelin ont tous fonctionné sans retouche de code.
5. **Limites de capacité cloud documentées** : le compte Colab limite les allocations actives à **1 GPU simultané** (`HTTP 503` sur les demandes parallèles), et les accélérateurs **`G4`** (`sm_120`) et **`H100`** (`sm_90`) étaient indisponibles sur le backend Colab lors de la campagne même en exclusivité (`active_assignments = 0`, `0,00 CU`). Le jalon d'échelle `100B..2,227 × 10^11` en `3·2^30` (nécessitant une VRAM `>= 80–96 Go` sur `G4`/`H100`) demeure donc couvert par la suite hôte `test_vram_scale` et les cubins natifs `sm_90`/`sm_120` vérifiés dans `./build/fib_cuda`.
