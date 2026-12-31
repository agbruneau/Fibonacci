# Pipeline Out-of-Core Toom-Cook, `SlabFile` et purge `D-08` (`R3`)

Chemin d'exécution natif des régimes $\mathcal{R}_2$ et $\mathcal{R}_3$ dans [`engines/common/takahashi_titan.hpp`](../../../engines/common/takahashi_titan.hpp), [`toom_ooc.hpp`](../../../engines/common/toom_ooc.hpp), [`slab_file.hpp`](../../../engines/common/slab_file.hpp) et [`engines/cuda/src/cuda_leaf_15smooth.cu`](../../../engines/cuda/src/cuda_leaf_15smooth.cu).

```mermaid
flowchart TD
    A["INIT JSONL v4 (--resume optionnel revalidant checkpoint.json + SHA-256 + M1/M2)"] --> B["Boucle Takahashi à 2 carrés + témoin Cassini mod M1 et step_mod_ok mod (M1, M2)"]
    B --> C{"Taille d'opérande <= B_leaf_GPU ?"}
    C -- "oui (R2 en RAM)" --> D["Feuille NTT 15-smooth 3x64b (P1, P2, P3 : Winograd-3/5 + Bailey 4-step) + CRT Garner 192b"]
    C -- "non (R3 Out-of-Core)" --> E["Décomposition racine CompactRoot (off / SB2x2 / SB3x3) + chaîne Toom-Cook {6,5,4,3,2}"]
    E --> F["Fenêtres HugeU64Vec 32 MiB (THP 2 MiB) sur SlabFile (io_uring_direct -> pread_pool_direct -> buffered_fadvise)"]
    F --> G["Évaluation des feuilles <= B_leaf_GPU via LeafMulHook (12 kernels CUDA 0-spill + GPU-Garner ou CPU 24T)"]
    G --> H["Interpolation exacte de Bodrato (SignedSlab + INV_MOD64_*) + FALLOC_FL_PUNCH_HOLE 4-16 MiB à la volée"]
    D --> I{"Bit final atteint ?"}
    H --> J["Checkpoint atomique opt-in fibtitan-ckpt-v1 (fsync + rename)"]
    J --> I
    I -- "non" --> B
    I -- "oui" --> K["Pas final unifié à 1 produit (fib ou lucas) ou 2 produits (pair) + hachage SHA-NI/ARMv8.2 + Merkle 16 MiB"]
    K --> L["COMMIT_ITEM -> CHALLENGE_ITEM -> PROOF_ITEM -> purge intégrale des dalles et checkpoints (D-08)"]
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §7B](../../ARCH.md#7b-feuille-ntt-15-smooth-3x64-bits-et-crt-garner-192-bits-r2) et [§7C](../../ARCH.md#7c-pipeline-out-of-core-toom-cook-slabfile-et-d-08-r3).
