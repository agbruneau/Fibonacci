# NTT `15-smooth` `3×64` bits et reconstruction CRT Garner 192 bits

> **Portée** : moteur de multiplication de feuilles partagé par `fibtitan-cpu` (`engines/common/ntt_15smooth_3p64.hpp`, `garner_192.hpp`) et `fibtitan-cuda` (`engines/cuda/include/cuda_leaf_15smooth.cuh`, `src/cuda_leaf_15smooth.cu`)
> **Capacité algébrique** : longueurs $M = r_0 \cdot 2^k$ avec $r_0 \in \{1, 3, 5, 15\}$ et $0 \le k \le 32$, jusqu'à `MAX_15SMOOTH_NTT_LEN` $= 15 \cdot 2^{32} = 64\,424\,509\,440$ points

## 1. Triade première Solinas-Montgomery `3×64` bits

Contrairement à une FFT complexe flottante sujette aux erreurs d'arrondi, `FibTitan` opère directement sur les limbes `uint64` (base $2^{64}$) dans le système modulaire exact (RNS) formé par trois nombres premiers de 64 bits vérifiés par `static_assert` à la compilation ([`engines/common/primes_3p64.hpp`](../../engines/common/primes_3p64.hpp)) [[6]](../REFERENCES.md#ref-6) :

| Premier | Valeur hexadécimale | Forme algébrique | 2-adicité | Factorisation impaire de $P_i - 1$ | Réduction modulaire |
|---|---|---|---|---|---|
| **$P_1$** | `0xffffffff00000001` | $2^{64} - 2^{32} + 1$ (Goldilocks) | $2^{32}$ | Divisible par $3 \times 5 = 15$ ($g_1 = 7$) | Réduction directe de Solinas ($2^{64} \equiv 2^{32} - 1$) |
| **$P_2$** | `0xffffff0000000001` | $2^{64} - 2^{40} + 1$ | $2^{40}$ | Divisible par $3 \times 5 = 15$ ($g_2 = 19$) | Multiplication de Montgomery 64 bits (`P2_NINV`) |
| **$P_3$** | `0xffffff0f00000001` | $2^{64} - 241 \cdot 2^{32} + 1$ | $2^{32}$ | Divisible par $3 \times 5 = 15$ ($g_3 = 7$) | Multiplication de Montgomery 64 bits (`P3_NINV`) |

**Marge dynamique sans débordement** : chaque coefficient de convolution de longueur $M \le 15 \cdot 2^{32}$ sur des mots de base $2^{64}$ est majoré par $M \cdot (2^{64} - 1)^2 < 15 \cdot 2^{160} < 2^{164}$, alors que le produit $P_1 P_2 P_3 \approx 2^{192}$ offre **plus de `28,09` bits de marge exacte** (verrouillé par `static_assert((MAX_15SMOOTH_NTT_LEN >> 36U) == 0ULL)` dans `garner_192.hpp`).

## 2. Longueurs `15-smooth`, têtes Winograd-3/5 et Bailey 4-step

Pour multiplier deux opérandes de $L_a$ et $L_b$ limbes, `next_15smooth_len(L_a + L_b)` choisit le plus petit $M = r_0 \cdot 2^k \ge L_a + L_b$ ($r_0 \in \{1, 3, 5, 15\}$) :

1. **Tête factorisée `Winograd-3` et `Winograd-5`** [[5]](../REFERENCES.md#ref-5) : lorsque $r_0 \in \{3, 5, 15\}$, une passe papillon initiale de taille $3$ (`2` multiplications modulaires), $5$ (`5` multiplications modulaires) ou $15 = 3 \times 5$ découple la longueur en $r_0$ sous-transformées puissances de 2 de taille $N_2 = 2^k$.
2. **Décomposition matricielle de Bailey à 4 étapes** [[4]](../REFERENCES.md#ref-4) : pour les grandes puissances de 2 ($N_2 = R \times C$), la transformée évite les accès mémoire à grand pas hors cache L1/VRAM :
   - **CPU (`ntt_15smooth_3p64.hpp`)** : sous-blocs résidents L1 (`L1_SUB_NTT_LEN = 4096`) parallélisés sur `parallel_pool.hpp` (`9,85×` mesuré sur 24 threads, `0` AVX-512 `zmm`).
   - **CUDA (`cuda_leaf_15smooth.cu`)** : **12 kernels spécialisés à `0` spill** sur `sm_80..sm_120`, utilisant des tables de puissances radix-256 à 4 niveaux en mémoire constante/partagée (`PrimeTwiddlePack` `~51 Kio`), des sous-transformées radix-256 en mémoire partagée (`k_bailey_col_ntt_256`, `k_bailey_row_ntt_256`, `k_bailey_row_sqr_roundtrip_256` fusionné pour les carrés) et une transposition tuilée `32×33` sans conflit de banques (`k_bailey_twiddle_transpose_32x33`).

## 3. Les 12 kernels CUDA vérifiés à `0` spill (`check-ptxas-spill`)

| Famille | Kernels CUDA (`src/cuda_leaf_15smooth.cu`) | Rôle |
|---|---|---|
| **Chargement & rembourrage** | `k_reduce_pad_u64`, `k_reduce_from_tail` | Réduction initiale `u64 -> mod P_i` et mise à zéro de la queue de convolution |
| **Têtes `15-smooth`** | `k_dft_head_15smooth_fwd`, `k_dft_head_15smooth_inv` | Papillons Winograd-3/5 directs et inverses + multiplication par twiddles de tête |
| **Bailey 4-step & produit** | `k_bailey_col_ntt_256`, `k_bailey_twiddle_transpose_32x33`, `k_bailey_row_ntt_256`, `k_bailey_row_sqr_roundtrip_256`, `k_pointwise_sqr_mul` | Transformées colonnes/lignes en shared memory, transposition `32×33` coalescente et produit/carré point-à-point |
| **CRT GPU-Garner & retenues** | `k_gpu_garner_local`, `k_gpu_carry_scan_blocks`, `k_gpu_carry_propagate` | Reconstruction Garner 192 bits par mot + propagation parallèle hiérarchique des retenues sur GPU |

## 4. Reconstruction CRT de Garner 192 bits (`garner_192_fast`)

À partir des trois résidus standards $(r_1, r_2, r_3) \in [0, P_1) \times [0, P_2) \times [0, P_3)$, [`engines/common/garner_192.hpp`](../../engines/common/garner_192.hpp) reconstruit l'entier unique $X \in [0, P_1 P_2 P_3)$ sous forme mixte $X = r_1 + x_2 P_1 + x_3 P_1 P_2$ sans aucune division entière [[7]](../REFERENCES.md#ref-7) :

- $x_2 = (r_2 - (r_1 \bmod P_2)) \cdot P_1^{-1} \bmod P_2$ (via `mul_mont_c128<P2>`) ;
- $x_3 = (r_3 - (r_1 \bmod P_3) - (P_1 x_2 \bmod P_3)) \cdot (P_1 P_2)^{-1} \bmod P_3$ (via `mul_mont_c128<P3>`) ;
- Assemblage exact `u192` `(lo, mid, hi)` puis propagation des retenues 128 bits par tranches parallèles (ou sur GPU via `k_gpu_garner_local` → `k_gpu_carry_scan_blocks` → `k_gpu_carry_propagate` en **`19,35 ms`** mesurés pour une feuille de `1,50 GiB`, abaissant l'empreinte RAM hôte `VmHWM` de `10×` à **`4×`** la taille de feuille).
