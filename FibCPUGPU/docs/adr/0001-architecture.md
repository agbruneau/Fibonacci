# ADR-0001: Architecture `FibCPUGPU` (`C3 + C4 + C5`, 4 piliers, `0 CU` local par défaut)

- **Status**: Accepted
- **Date**: 2026-12-13
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: [`../../CONTEXT.md`](../../CONTEXT.md), [`../../README.md`](../../README.md) et dossiers techniques [`01`](../../dossiers/01-infrastructure-et-baselines.md)–[`09`](../../dossiers/09-colab-gpu-et-orchestration-4-piliers.md) (52 décisions `/grill-me` closes).

## Context

`FibCPUGPU` constitue le quatrième sous-projet autonome de `agbruneau/Fibonacci`, conçu pour calculer et certifier `F(1B)` à `F(100B)` (`13,9716 Go` exacts) 100 % en local (`0 CU`) sur Windows 11 + WSL2 (`31,03 Gio` par défaut grâce à `"spill-odirect"` ou `>= 33 Gio` en `"ram"`), traiter les plages parallèles `[A..B]` (`L1-Tiled`), `stride` $Q^\Delta$ et `stream 0..100B` en $O(1)$ (`Q64.64`/`Q116.76` + `BF512`), et ouvrir en jalon opt-in `J5` clos l'orchestration à 4 piliers (`--target colab|hybrid`, `<= 1` GPU Colab + `0..3` CPU Colab, zéro TPU).

## Decision

Les `52` décisions normatives `GM-*` (consolidées dans les dossiers `04`–`09` et verrouillées ci-dessous) sont closes sans branche ouverte :

### 1. Socle système, mémoire et contrats (`GM-SYS-01`..`12`)

| ID | Décision verrouillée |
|---|---|
| `GM-SYS-01` | Socle natif 100 % C++20 unifié (`-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread`, zéro Rust/Mojo, zéro FFI). |
| `GM-SYS-02` | Politique RAM 3 paliers sur `MemAvailable` : `>= 33 Gio` → `"ram"` (`28,80 Gio`), `[23, 33)` → `"spill-odirect"` (`<= 21,0 Gio`, `posix_fallocate`, `Δ Cached <= 32 Mio`), `< 23 Gio` → `exit 4`. |
| `GM-SYS-03` | Exécution locale Windows/WSL2 via `wsl.exe -e` direct (zéro shell) ; `--engine auto` dès `N >= 100M` (`calc`/`list`) et `>= 10M` (`stream`) ; `--target local` (`0 CU`) défaut immuable. |
| `GM-SYS-04` | Analyseur CLI manuel sans `flag` stdlib ; `8` sous-commandes noyau (`+ colab` en `J5`) ; indices `^[0-9]+([KMB])?$` ; exclusions mutuelles `exit 2`. |
| `GM-SYS-05` | JSON fermé `schema_version = 1` (`snake_case`, `SetEscapeHTML(false)`, zéro champ `"colab"` sous `--target local`). |
| `GM-SYS-06` | Codes de sortie `{0, 2, 3, 4, 5}` et jetons `stderr` `fibcpugpu: ...` (`max_supported_n=`, `requested_bytes=`, `free_bytes=`, `mem_available_bytes=`, `disk_required_bytes=`, `disk_free_bytes=`). |
| `GM-SYS-07` | Tolérance `2>&-` sur `stderr` ; `SIGPIPE` ignoré et `EPIPE → exit 4` avec nettoyage `.tmp`/`spill`/`<tmp_ipc>`. |
| `GM-SYS-08` | Sécurité `SEC-EXEC-01`/`SEC-FS`/`SEC-CU-01` et `AGENTS.md` : zéro shell AST, renommage atomique post-`DONE`, rejet `FAT32`/`G:`, zéro base 10. |
| `GM-SYS-09` | DAG Go `0-dep` (`go 1.26`, `0` `require`, `0` `go.sum`) vérifié par bijection progressive (`T01` → `10/11` `T13` → `11/12/5` `T16`, avec `5` feuilles pures : `internal/{colab,dag,fibc,oracle,sysinfo}`). |
| `GM-SYS-10` | Portes `Makefile`, `scripts/tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0` via `go run`), `check.ps1` (PS 5.1 ASCII 7 bits LF), `check.sh` (`-race`, `>= 90,0 %` global / `>= 95,0 %` `internal/fibc`), `13/13` invariants mécanisés. |
| `GM-SYS-11` | Intégration `tests/` (`J4`, `0 CU`) : `fibcpugpu:cpu`, `fibcpugpu:cuda`, `TierUltra`, `ErrColabForbidden` permanent. |
| `GM-SYS-12` | Intégration `cockpit/` (`J4`, `0 CU`) : adaptateur boîte noire, `exitnorm.go`, onglet `Experts → FibCPUGPU` conforme Black Dark Blueprint. |

### 2. Moteur exact CUDA 3×64 bits, `Milestone DAG` et IPC v3 (`GM-EXACT-01`..`12`)

| ID | Décision verrouillée |
|---|---|
| `GM-EXACT-01` | Réduction `sm_120` : Goldilocks PTX pour $p_1$ ; Montgomery 64b `c_128`-safe (`P2_NINV`/`P3_NINV`) avec twiddles `×R` et données en domaine standard pour $p_2, p_3$. |
| `GM-EXACT-02` | Winograd-5 (`5` mulmods) + radix-3 (`k_row_radix3_head`, `c_r3` `16 o`) + 4-step *in-place* et roundtrip fusionné `1024` (`8,25 Kio` smem). |
| `GM-EXACT-03` | Twiddles hybrides : `__constant__` (`16 384 o` + `40 o` `c_r5` + `16 o` `c_r3`) + `d_tw_m[m_row/2]` alloué dynamiquement (`65 536` / `131 072` / `262 144 o`). |
| `GM-EXACT-04` | Sentinelle GPU obligatoire `k_check_tail_zero` sur `[2L..N-1]` avant D2H (`exit 3` si non nul). |
| `GM-EXACT-05` | Aiguillage VRAM paramétrique `req_tier_guard(maxN)` sur `V_budget = min(0,92·free, free - 1,0 Gio)` (overhead `0,60 Gio`) sur `7` sous-paliers unifiés : `C(0-direct)`/`C(0-compact)` (`0 → 25B` 100 % VRAM sur pool `3·B_direct + D_sa`), `C(0-kara)`, **`C(i)-2buf` / `C(i)+` / `C(i)` prioritaires devant `C(ii-b)` Karatsuba** (`d_in_cache_` adaptatif, `50B` en `C(i)-2buf`, `100B` en `C(i)`), et repli `C(iii)` Bailey (`blk_w_` dynamique à `N_fft = 2^32`). |
| `GM-EXACT-06` | Politique RAM alignée `GM-SYS-02` étendue `> 100B` (`SelectRAMPolicy`, `FIBCPUGPU_MAX_RAM_MIB` pour `FM-18`) : `"ram"` (`28,78 Gio` avec `Pipeline3Stage` `cap_words = 2·L + 8` + `MADV_HUGEPAGE` éliminant le `mmap`+`memcpy` `16,16 GiB`) / `"spill-odirect"` (`<= 21,0 Gio`, `20,74 Gio` vérifié, `posix_fallocate`). |
| `GM-EXACT-07` | Planificateur `Milestone DAG` : `MaxSmallN = 93` (sans `F(94)` `u64`), `MaxAddDelta = 64`, `MinMultBase = 32`, relais 5-lisses, *liveness* (`refCnt == 0`). |
| `GM-EXACT-08` | Ordre et doublons en `list` : `none`/`sci` en ordre `Requested`, `-o` via offsets Binet + `pwrite`, pipe `stdout` tamponné `<= 256 Mio` (garde `FM-21` `exit 2` pré-`<tmp_raw>`). |
| `GM-EXACT-09` | IPC JSONL `protocol_version = 3` (`<= 2 048 o`/ligne) : `INIT → (COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM)* → DONE`, `--plan`, `--ipc-out` Mode B, Miller–Rabin 7 bases. |
| `GM-EXACT-10` | Table exacte de `39` `FORBIDDEN_PRIMES` distincts (`36` `FibGPU` + $p_2$ + $p_3$ + $10^9+7$). |
| `GM-EXACT-11` | Contrôle `top_limb` pré-`COMMIT` (`exit 3`) et renommage atomique `os.Rename` + `fsync(dir)` uniquement post-`DONE`. |
| `GM-EXACT-12` | Budget `1B..100B` (`13,9716 Go` exacts, $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`, `0 CU`). |

### 3. Streaming, `stride` et formats binaires (`GM-STREAM-01`..`10`)

| ID | Décision verrouillée |
|---|---|
| `GM-STREAM-01` | ASCII `sci` strict (`"0"`, `<d>e+<exp>`, `<d>.<P-1>e+<exp>`, exposant `>= 2` chiffres, IEEE *half-to-even*, `0` `float64`) porté côté Go par la feuille pure `internal/fibc/` (`sci.go`, intervalles 128/256/512 bits + tables 2048 bits). |
| `GM-STREAM-02` | `sci-stream` : préfixe `u256` (`n <= 250`), `Q64.64` (`P <= 18`), `Q116.76` (`19 <= P <= 34`), `BigFloat<4>` + `INV_POW10_2J` (`N <= 5,26T`), `__noinline__ tiebreak_bf512`. |
| `GM-STREAM-03` | `stride` 4 régimes : `Δ == 0 → exit 2`, `Δ > B-A → {F(A)}`, `[1,12] → L1-Tiled`, `[13,92] → M1,M2,M3` 1-limbe fusionné, `>= 93` (seuil $L_\Delta < 0{,}5 L_B^{0{,}8}$) → `M1,M2,M3` NTT + `REV-14`, sinon Fast Doubling //. |
| `GM-STREAM-04` | Format `"FIBC"` v1 multi-trames (24 o LE + `8L` o limbes LE canoniques) validé et écrit en streaming `O(1)` RAM par la feuille pure `internal/fibc/` (`fibc.go`, réducteur Möller-Granlund + `ReadTopWindow`). |
| `GM-STREAM-05` | Format `"FIBS"` v1 (32 o LE, `start_exp10` et `delta_exp10_mask` sur `e_out` post-arrondi, mantisses canoniques `8/16 o`, pied `SHA-256` 32 o) validé en streaming par la feuille pure `internal/fibc/` (`fibs.go`). |
| `GM-STREAM-06` | Format `"FIBM"` v1 (32 o LE, bijection stricte `word_bytes ∈ {4,8}` ↔ `(modulus_id, modulus_value)`, résidus canoniques dont `crt2x32`, pied `SHA-256` 32 o) validé en streaming par la feuille pure `internal/fibc/` (`fibm.go`). |
| `GM-STREAM-07` | Digest parallèle 3-hash `{xor64, sum64, indexed_mix_xor64}` via `SplitMix64` (couvrant `stream` et projection $O(L)$ `range`/`stride`). |
| `GM-STREAM-08` | Garde pré-vol $\Theta(N^2)$ et disque `C:` (`exit 4`, cap `10 Go` sans `--force-large`, `R_safe = max(10 %, 4 Gio)`, `<tmp_raw>`, rejet `FAT32`/`G:`). |
| `GM-STREAM-09` | `Ordered Ring Buffer` `2P` slots `4 Kio` + `O_DIRECT` + `ftruncate` + repli `EINVAL` + séparation `--ipc-out`. |
| `GM-STREAM-10` | `zstd -1 -T0` subprocess Go direct sans shell dans la feuille pure `internal/fibc/` (`zstd.go`, RFC 8878 + repli WSL2 Windows) autorisé uniquement sur `stream --format sci` et `--format bin` (`exit 2` sinon). |

### 4. Audit `FibCPU` (`GM-FIBCPU-01`..`06`) et Colab 4 piliers `J5` (`GM-COLAB-01`..`12`)

| ID | Décision verrouillée |
|---|---|
| `GM-FIBCPU-01`..`06` | `advanceUint64Prefix` (`<= 92/93`) + `takahashiCombine` 1-passe (`0` raccourci `1-mul`) ; `isFibSymMatrix` réf. + `TransformCache REV-14` (`<= 512 Mio`) + `localFFTCache` ; `SB→KA→Toom-3→NTT 3×64b` (`auto=100M`) ; `parallelSteal` + `a² ‖ c²` `[512, 8 192)` sur `> 16` cœurs ; `BumpAllocator`/arène + `FormatScientific` Go ; `bench --calibrate` ABBA 3 tours dans `bench`. |
| `GM-COLAB-01`..`12` | **`J5` clos et vérifié (opt-in, `0,19 CU <= 0,33 CU`, `13/13` invariants, [`j5-colab-4pillars.md`](../audits/j5-colab-4pillars.md))** : feuille pure `internal/colab` (`11/12/5`, `TestZeroCULocalPaths`, `NoColabTPU`, `MarkdownLinksValid`), portabilité `haswell`/`glibc 2.39 CUDA 13.0`, double certif/lots `M >= 6`, `range 100B` HBM, `stream digest` seul, `ClusterGuard`/`WithoutCancel`, fatbinary + `--remote-build`, `7` sous-paliers VRAM paramétriques, `lower → UPPER`, politique `--high-mem` & `HTTP 503`, budgets `--max-cu` + coupe-circuit mur. |

### 5. Amendement Piste 2 (`2026-12-15` — `C(0-compact)`, `Pipeline3Stage`, hiérarchie `C(i)` et `0` spill PTX)

Sans modifier aucune arête du DAG Go (`11/12/5`, `0` dép. tierce, `13/13` invariants, couverture `>= 90 %` global et `>= 95 %` `internal/fibc`), les optimisations Piste 2 verrouillent :
- **Préfixe `C(0-compact)` 100 % VRAM (`0 → 25B` sans PCIe par étape)** : pool unique `3·B_direct + D_sa`, kernels GPU Mersenne61 et 8-prime Montgomery en VRAM, flux D2H épinglé SHA-NI.
- **Hiérarchie VRAM `C(i)` devant `C(ii-b)` & `Pipeline3Stage` (`cap_words = 2·L + 8`, `MADV_HUGEPAGE`)** : élimination du bug `16,16 GiB` `mmap`+`memcpy` dans `takahashi_combine_inplace_ram`, `50B` en `C(i)-2buf` et `100B` en `C(i)` ; `bailey_4step.cu` `blk_w_` dynamique à `N_fft = 2^32` ; **`0` PTX register spill** sur `sm_75, sm_80, sm_89, sm_90, sm_120`.
- **CPU fallback `cpu-c2` Montgomery 64b (`0 DIVQ`) & `SelectRAMPolicy > 100B`** (`FIBCPUGPU_MAX_RAM_MIB` pour `FM-18`).
- **Gains mesurés (`0 CU`, `0` swap, RTX 5080, `verified: true` 100 %, parité SHA-256 `64/64` avec `FibCPU`)** : `10B` **`1,092 s`** WSL2 / `1,331 s` Win (`4,76×`), `50B` **`8,243 s`** WSL2 / `8,295 s` Win (`2,99×`), `100B` **`18,777 s`** JSON wall WSL2 (`17,71 s` time, `15,291 s` compute) / **`18,549 s`** Win (`14,820 s` compute, `3,56×`/`3,41×`), `100B --spill on` `38,28 s` WSL2 (`20,74 Gio`) / `38,50 s` Win, et `list 1B,10B,50B,100B` **`19,888 s`** Win (`3,17×`, `-30,96 %` vs `4×calc`).

### 6. Politique de liaison CUDA statique (différence intentionnelle vs `FibGPU`, `PRE-14`)

`FibCPUGPU` lie `build/fibcpugpu-cuda` exclusivement en mode statique pour le runtime CUDA (`--cudart static`) et interdit par porte `ldd` toute dépendance dynamique vers `libcudart.so`, `libcufft.so`, `libgmp.so` et `libzstd.so` ([`engines/cuda/Makefile`](../../engines/cuda/Makefile#L49), [`scripts/build-cuda-wsl.sh`](../../scripts/build-cuda-wsl.sh#L21)). Cette politique diffère intentionnellement de `FibGPU` (qui lie dynamiquement `-lcufft -lzstd` pour son chemin FP64 `cuda-cufft` et son compresseur embarqué) : `FibCPUGPU` repose sur une NTT 3×64 bits 100 % autonome sans cuFFT et délègue `zstd` à un sous-processus Go sans shell (`internal/fibc/zstd.go`), ce qui garantit un fatbinary autonome portable sur WSL2 et Google Colab (`~400 Ko` déployable en `< 1 s` WAN).

## Consequences

- **Positive** : Orchestrateur Go stdlib `0-dep` auditable de bout en bout, progression TDD stricte par ticket avec bijection DAG et invariants mécanisés, défaut `0 CU` protégé par AST, fatbinary CUDA autonome sans dépendance `libcufft`/`libzstd`.
- **Negative / Trade-offs** : Analyseur CLI manuel sans bibliothèque tierce, sous-traitance `zstd` via subprocess direct (`wsl.exe -e` sous Windows si absent du `PATH`).

## References

- [`../../CONTEXT.md`](../../CONTEXT.md) · [`../../README.md`](../../README.md) · [`../../contracts/feature_map.md`](../../contracts/feature_map.md) · [`../../docs/audits/j5-colab-4pillars.md`](../../docs/audits/j5-colab-4pillars.md) · [`../../LICENSE`](../../LICENSE)
