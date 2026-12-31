# Pipeline Out-of-Core Toom-Cook, `SlabFile` et purge zéro résidu (`R3`, `D-08`)

Chemin d'exécution natif des régimes $\mathcal{R}_2$ et $\mathcal{R}_3$ dans [`engines/common/takahashi_titan.hpp`](../../../engines/common/takahashi_titan.hpp), [`toom_ooc.hpp`](../../../engines/common/toom_ooc.hpp), [`slab_file.hpp`](../../../engines/common/slab_file.hpp), [`checkpoint.hpp`](../../../engines/common/checkpoint.hpp), [`ntt_15smooth_3p64.hpp`](../../../engines/common/ntt_15smooth_3p64.hpp) et [`engines/cuda/src/cuda_leaf_15smooth.cu`](../../../engines/cuda/src/cuda_leaf_15smooth.cu). Les témoins modulaires fixes utilisent $M_1 = 2^{63}-25$ et $M_2 = 2^{62}-57$.

```mermaid
flowchart TD
    A["INIT JSONL v4 (--resume optionnel revalidant checkpoint.json + SHA-256 + modules témoins M1/M2)"] --> B["Boucle Takahashi à 2 carrés (parent_cassini_ok mod M1 sur état parent k = floor(N/2) et checkpoints)"]
    B --> C{"Taille d'opérande <= LeafLimbs (B_leaf) ?"}
    C -- "oui (R2 direct en RAM)" --> D["Feuille NTT 15-smooth 3×64b (P1, P2, P3) + CRT Garner 192b : CUDA Winograd-3/5/15 + Bailey 4-step (12 kernels 0-spill + GPU-Garner) ou CPU Winograd-3/5/15 + DIF/DIT L1 (4096)"]
    C -- "non (R3 : parentLimbs > LeafLimbs)" --> C2{"Budget RAM suffisant (mode R3 100%_RAM) ?"}
    C2 -- "oui (ooc-toom-ram, 0 o disque)" --> E1["Toom-Cook {6,5,4,3,2} en RAM (mul_ram_toom_huge) -> feuilles <= LeafLimbs via LeafMulHook"]
    C2 -- "non (R3 Out-of-Core disque)" --> E["Décomposition racine CompactRoot (off / SB2x2 / SB3x3) + chaîne Toom-Cook {6,5,4,3,2}"]
    E --> F["Fenêtres HugeU64Vec 32 MiB (THP 2 MiB) sur SlabFile (io_uring_direct -> pread_pool_direct -> buffered_fadvise)"]
    F --> G["Évaluation des feuilles <= LeafLimbs via LeafMulHook (CUDA 12 kernels 0-spill + GPU-Garner ou CPU ThreadPool)"]
    G --> H["Interpolation exacte de Bodrato (SignedSlab + INV_MOD64_*) + FALLOC_FL_PUNCH_HOLE (4 MiB par défaut) à la volée"]
    D --> J["Checkpoint atomique opt-in fibtitan-ckpt-v1 (--checkpoint-policy, fsync + rename)"]
    E1 --> J
    H --> J
    J --> I{"Bit final atteint ?"}
    I -- "non" --> B
    I -- "oui" --> K["Pas final unifié à 1 produit (fib ou lucas) ou 2 produits (pair) + step_mod_ok mod (M1, M2) + Pell + SHA-NI/ARMv8.2 + Merkle opt-in [1..64 MiB] (défaut 16 MiB)"]
    K --> L["COMMIT_ITEM -> CHALLENGE_ITEM -> PROOF_ITEM -> DONE -> purge intégrale zéro résidu des dalles et checkpoints (D-08)"]
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §7B](../../ARCH.md#7b-feuille-ntt-15-smooth-3x64-bits-et-crt-garner-192-bits-r2) et [§7C](../../ARCH.md#7c-pipeline-out-of-core-toom-cook-slabfile-et-d-08-r3).
