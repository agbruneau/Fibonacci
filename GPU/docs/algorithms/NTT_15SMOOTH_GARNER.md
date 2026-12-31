# NTT `15-smooth` `3×64` bits et reconstruction CRT Garner 192 bits

> **Portée** : moteur de multiplication de feuilles partagé par `fibtitan-cpu` ([`engines/common/ntt_15smooth_3p64.hpp`](../../engines/common/ntt_15smooth_3p64.hpp), [`garner_192.hpp`](../../engines/common/garner_192.hpp)) et `fibtitan-cuda` ([`engines/cuda/include/cuda_leaf_15smooth.cuh`](../../engines/cuda/include/cuda_leaf_15smooth.cuh), [`src/cuda_leaf_15smooth.cu`](../../engines/cuda/src/cuda_leaf_15smooth.cu))
> **Capacité algébrique** : longueurs $M = r_0 \cdot 2^k$ avec $r_0 \in \{1, 3, 5, 15\}$ et $0 \le k \le 32$, jusqu'à `MAX_15SMOOTH_NTT_LEN` $= 15 \cdot 2^{32} = 64\,424\,509\,440$ points

## 1. Triade première Solinas-Montgomery `3×64` bits

Contrairement à une FFT complexe flottante sujette aux erreurs d'arrondi, `FibTitan` opère directement sur les limbes `uint64` (base $2^{64}$) dans le système modulaire exact (RNS) formé par trois nombres premiers de 64 bits vérifiés par `static_assert` à la compilation ([`engines/common/primes_3p64.hpp`](../../engines/common/primes_3p64.hpp)) [[6]](../REFERENCES.md#ref-6) :

| Premier | Valeur hexadécimale | Forme algébrique | 2-adicité | Factorisation impaire de $P_i - 1$ | Racine primitive | Réduction modulaire |
|---|---|---|---|---|---|---|
| **$P_1$** | `0xffffffff00000001` | $2^{64} - 2^{32} + 1$ (Goldilocks) | $2^{32}$ | $3 \times 5 \times 286\,331\,153$ | $g_1 = 7$ | Réduction de Solinas sans division ($2^{64} \equiv 2^{32} - 1$, $2^{96} \equiv -1$) |
| **$P_2$** | `0xffffff0000000001` | $2^{64} - 2^{40} + 1$ | $2^{40}$ | $3 \times 5 \times 1\,118\,481$ | $g_2 = 19$ | Montgomery 64 bits (`P2_NINV = 0xfffffeffffffffff`, `P2_R2 = 0x00fffdffffff0001`) |
| **$P_3$** | `0xffffff0f00000001` | $2^{64} - 241 \cdot 2^{32} + 1$ | $2^{32}$ | $3 \times 5 \times 286\,331\,137$ | $g_3 = 7$ | Montgomery 64 bits (`P3_NINV = 0xffffff0effffffff`, `P3_R2 = 0x00d593eeffff1d20`) |

Propriétés structurelles vérifiées à la compilation (`static_assert`) :
- **Ordre et réduction immédiate** : $P_1 > P_3 > P_2 > 2^{63}$, de sorte que tout limbe `uint64` est réduit modulo $P_i$ par au plus une soustraction conditionnelle (`reduce_u64<P>`), et tout résidu modulo $P_2$ est déjà canoniquement inférieur à $P_3$.
- **Marge dynamique sans débordement** : chaque coefficient de convolution de longueur $M \le 15 \cdot 2^{32}$ sur des mots de base $2^{64}$ est majoré par $M \cdot (2^{64} - 1)^2 < 15 \cdot 2^{160} \approx 2^{163{,}91}$, alors que le produit $P_1 P_2 P_3 \approx 2^{192{,}00}$ offre **`28,09` bits de marge exacte** (verrouillé par `static_assert((MAX_15SMOOTH_NTT_LEN >> 36U) == 0ULL)` dans [`garner_192.hpp`](../../engines/common/garner_192.hpp)).

## 2. Longueurs `15-smooth`, têtes Winograd-3/5/15 et architectures CPU / CUDA

Pour multiplier deux opérandes de $L_a$ et $L_b$ limbes, `next_15smooth_len(L_a + L_b)` sélectionne le plus petit $M = r_0 \cdot 2^k \ge L_a + L_b$ ($r_0 \in \{1, 3, 5, 15\}$, $0 \le k \le 32$), plafonnant le sur-rembourrage relatif $(M - (L_a+L_b))/(L_a+L_b)$ à **`+25 %`** au pire cas (`10,0 %` en moyenne uniforme, contre `+100 %` / `38,6 %` en puissances de 2 pures).

1. **Tête factorisée `Winograd-3`, `Winograd-5` et `Good-Thomas PFA 3×5`** [[5]](../REFERENCES.md#ref-5) : lorsque $r_0 \in \{3, 5, 15\}$, une passe initiale découple la transformée en $r_0$ sous-transformées puissances de 2 de longueur $N_2 = 2^k$ :
   - `dft3_winograd` ($r_0 = 3$) : `2` multiplications modulaires et `6` additions/soustractions par triplet ;
   - `dft5_winograd` ($r_0 = 5$) : `5` multiplications modulaires et `17` additions/soustractions par quintuplet ;
   - `dft15_winograd` ($r_0 = 15$) : algorithme à facteurs premiers de Good-Thomas $3 \times 5$ sans twiddle inter-étage (`5` × `dft3` + `3` × `dft5` = `25` multiplications modulaires + `81` additions/soustractions).
2. **Exécution CPU (`engines/common/ntt_15smooth_3p64.hpp`)** :
   - Repli *Schoolbook* (`mul_schoolbook_64`) pour $\min(L_a, L_b) \le 32$ (`SCHOOLBOOK_THRESHOLD_64`).
   - Passes externes DIF (`ntt_pow2_dif_outer`) et DIT (`ntt_pow2_dit_outer`) parallélisées sur [`parallel_pool.hpp`](../../engines/common/parallel_pool.hpp), aboutissant à des sous-blocs résidents L1 (`L1_SUB_NTT_LEN = 4096`) avec **fusion aller-retour (*roundtrip*) L1 pour les carrés** (`dif_small_block` → carré → `dit_small_block`, éliminant `2` passes RAM par premier, soit `6` passes sur la triade). Accélération mesurée sur 24 threads : **`9,85×` `[MESURÉ]`** (`0` instruction AVX-512 `zmm`, déterminisme bit à bit).
3. **Exécution CUDA (`engines/cuda/include/cuda_leaf_15smooth.cuh`, `src/cuda_leaf_15smooth.cu`)** [[4]](../REFERENCES.md#ref-4) :
   - Les petites feuilles ($\min(L_a, L_b) < 65\,536$ limbes, `min_gpu_conv_limbs`) basculent sur CPU pour amortir la latence PCIe.
   - Les transferts hôte ↔ GPU utilisent 3 flux (*streams*) CUDA (`stream_h2d_`, `stream_compute_`, `stream_d2h_`) et un double tampon hôte épinglé (`PINNED_STAGE_MAX_WORDS = 8 << 20`, soit `64 MiB × 2 = 128 MiB`).
   - Six paquets de twiddles `PrimeTwiddlePack` (`~51 KiB` chacun, tables de puissances radix-256 à 4 niveaux `RootPowTables` + constantes Winograd + petits twiddles) résident en mémoire globale du GPU (*device*, `d_tw_packs_`), les petits twiddles de passe étant mis en cache en mémoire partagée (`s_tw_r`).
   - `build_prime_ntt_plan` choisit automatiquement la décomposition selon $k = \log_2 N_2$ :
     - $k \le 8$ : transformée ligne directe en mémoire partagée (SMEM) (`k_bailey_row_ntt_256` ou `k_bailey_row_sqr_roundtrip_256`) ;
     - $k = 9$ : `1` passe colonne radix-2 (`stride = 256`, `k_bailey_col_ntt_256`) suivie d'une passe ligne directe `256` points (`bailey_side = 0`, sans transposition `32×33`) ;
     - $k \in \{10, 12, 14, 16\}$ (ou $k \in \{11, 13\}$ précédé d'une passe colonne radix-2) : décomposition matricielle carrée de Bailey à 4 étapes avec transposition tuilée en place `32×33` sans conflit de banques (`k_bailey_twiddle_transpose_32x33`) ;
     - $k = 15$ et $k \ge 17$ (dont les feuilles multi-GiB telles que $M = 3 \cdot 2^{27}$) : passes colonnes équilibrées `k_bailey_col_ntt_256` (radix $\le 128$, `<= 17 KiB` de mémoire partagée, jusqu'à `MAX_COL_STAGES = 4` étages) suivies d'une passe ligne `256` points (fusionnée en aller-retour SMEM `k_bailey_row_sqr_roundtrip_256` pour les carrés, réduisant $2^{27}$ de 6 passes à 4 passes GDDR7).
   - Calibration VRAM automatique (`sysinfo.CalibrateGPULeafLimbs` / `titan::cuda::calibrate_gpu_leaf_limbs`, renvoi `D-02`) : `3 << 26` (`1,50 GiB`, local `16 GiB` WDDM plafonné à `~12,25 GiB` VRAM), `5 << 26` (`2,50 GiB`, L4 `24 GiB`), `1 << 29` (`4,00 GiB`, A100 `40 GiB`), `1 << 30` (`8,00 GiB`, A100/H100 `80 GiB`), `5 << 28` (`10,00 GiB`, RTX PRO 6000 / G4 `96 GiB`).

## 3. Les 12 kernels CUDA vérifiés à `0` spill (`check-ptxas-spill`)

La porte `make -C engines/cuda check-ptxas-spill` ([`engines/cuda/Makefile`](../../engines/cuda/Makefile)) compile les 12 kernels critiques sur les 5 architectures ciblées (`sm_80`, `sm_86`, `sm_89`, `sm_90`, `sm_120` + PTX `compute_120`) et vérifie **`300 / 300` instanciations `[MESURÉ]`** à `0` octet de cadre de pile (*stack frame*) et `0` débordement de registres (*register spill*) :

| Famille | Kernels CUDA (`engines/cuda/src/cuda_leaf_15smooth.cu`) | Rôle |
|---|---|---|
| **Chargement & rembourrage** | `k_reduce_pad_u64`, `k_reduce_from_tail` | Réduction initiale `u64 -> domaine P_i` et mise à zéro de la queue de convolution (lecture en place de la queue pour $B$ au 3e premier) |
| **Têtes `15-smooth`** | `k_dft_head_15smooth_fwd`, `k_dft_head_15smooth_inv` | Papillons Winograd-3/5 et Good-Thomas $3 \times 5$ directs/inverses, twiddles de tête et normalisation $M^{-1}$ |
| **Colonnes, Bailey & produit** | `k_bailey_col_ntt_256`, `k_bailey_twiddle_transpose_32x33`, `k_bailey_row_ntt_256`, `k_bailey_row_sqr_roundtrip_256`, `k_pointwise_sqr_mul` | Transformées colonnes (radix $\le 128$) et lignes ($\le 256$) en mémoire partagée, transposition carrée `32×33` sans conflit de banques, aller-retour carré fusionné et produit point-à-point |
| **CRT GPU-Garner & retenues** | `k_gpu_garner_local`, `k_gpu_carry_scan_blocks`, `k_gpu_carry_propagate` | Reconstruction Garner 192 bits par blocs de `1 024` limbes, scan hiérarchique des propagations (super-blocs de `2 048`) et propagation finale + détection de débordement sur GPU |

## 4. Reconstruction CRT de Garner 192 bits (`garner_192_fast`)

À partir des trois résidus standards $(r_1, r_2, r_3) \in [0, P_1) \times [0, P_2) \times [0, P_3)$, [`engines/common/garner_192.hpp`](../../engines/common/garner_192.hpp) reconstruit l'entier unique $X \in [0, P_1 P_2 P_3)$ sous forme mixte $X = r_1 + x_2 P_1 + x_3 P_1 P_2$ sans aucune division entière [[7]](../REFERENCES.md#ref-7). Les constantes inverses sont pré-encodées en domaine de Montgomery (`P1_INV_MOD_P2_MONT`, `P1_MOD_P3_MONT`, `P1P2_INV_MOD_P3_MONT`), ce qui permet à `mul_mont_c128` de produire directement le résultat en domaine standard sans conversion d'entrée ni de sortie :

- $x_2 = \bigl(r_2 - (r_1 \bmod P_2)\bigr) \cdot P_1^{-1} \bmod P_2$ via `mul_mont_c128<P2, P2_NINV>(diff2, P1_INV_MOD_P2_MONT)` (`P1_INV_MOD_P2 = 0xfffffefffefeff01`) ;
- $x_3 = \bigl(r_3 - (r_1 \bmod P_3) - (P_1 x_2 \bmod P_3)\bigr) \cdot (P_1 P_2)^{-1} \bmod P_3$ via `mul_mont_c128<P3, P3_NINV>(diff3, P1P2_INV_MOD_P3_MONT)` (`P1P2_INV_MOD_P3 = 0x0fedcb9a99abcde0`, avec $x_2 < P_2 < P_3$ déjà réduit) ;
- Assemblage exact `u192` `(lo, mid, hi)` à partir de `v12 = r1 + P1 * x2` $< 2^{128}$ et de `P1 * P2` (`P1P2_HI = 0xfffffeff00000101`, `P1P2_LO = 0xfffffeff00000001`), suivi de la propagation des retenues 128 bits :
  - **Sur CPU (`reconstruct_and_carry_64`)** : reconstruction parallèle en 2 passes (`block_size = 512` pour $m \le 65\,536$, `4 096` au-delà) avec préfixe séquentiel exact des retenues (`tail2_all_ones`) et contrôle de débordement au-delà de `out_cap`.
  - **Sur GPU (`GPU-Garner`)** : chaîne `k_gpu_garner_local` → `k_gpu_carry_scan_blocks` → `k_gpu_carry_propagate` exécutée en **`19,35 ms` `[MESURÉ]`** sur une feuille complète de `1,50 GiB` (`peak_vram = 12 295 MiB`, `VmHWM = 6 406 MiB`, abaissant l'empreinte RAM hôte `VmHWM` de `10×` à **`4×`** la taille de feuille).
