# Pipeline Out-of-Core Toom-Cook, `SlabFile` et règle `D-08` ($\mathcal{R}_3$)

> **Portée** : évaluation exacte de produits dépassant la capacité RAM/VRAM d'une feuille NTT (`parentLimbs > LeafLimbs`), de `F(250B)` jusqu'à $N = 2{,}5 \times 10^{18}$
> **Implantation** : planificateur [`internal/sysinfo/toom.go`](../../internal/sysinfo/toom.go), moteur [`engines/common/toom_ooc.hpp`](../../engines/common/toom_ooc.hpp), stockage [`engines/common/slab_file.hpp`](../../engines/common/slab_file.hpp) et reprise [`engines/common/checkpoint.hpp`](../../engines/common/checkpoint.hpp)

## 1. Solveur de chaîne Toom-Cook optimale (`SolveOptimalToomChain`)

Lorsqu'un opérande de $L$ limbes dépasse `B_leaf_GPU` (par exemple `1,50 GiB` sur GPU `16 GiB` WDDM), `sysinfo.SolveOptimalToomChain` explore les racines compactes `CompactRoot` $\in \{0, 2, 3\}$ (`off`, `sb2`, `sb3`) et les chaînes d'arités décroissantes $k_1 \ge k_2 \ge \dots \ge k_d \in \{6, 5, 4, 3, 2\}$ ($1 \le d \le 4$) [[8]](../REFERENCES.md#ref-8), [[9]](../REFERENCES.md#ref-9) :

- **Contraintes d'admissibilité *fail-closed*** :
  - `PeakRAMBytes <= RAMAvailBytes - 6 GiB` (`RAMOSMarginBytes`, `ENF-04`) ;
  - `PeakDiskBytes <= min(statfs(spillDir), statfs("/mnt/c")) - 35 GiB` (`DiskSafetyMarginBytes`, `ENF-03`, `D-01`).
- **Fonction objectif** : à profondeur minimale réalisable, sélectionne la décomposition minimisant le temps total estimé $T_{\text{total}} = T_{\text{compute}}(\text{feuilles}) + T_{\text{NVMe}}(\text{volume lu/écrit})$.
- **Modes compacts `SB2x2` (`--compact sb2`) et `SB3x3` (`--compact sb3`)** : remplacent le niveau racine Toom par un tuilage *Schoolbook* fusionné `2×2` (3 carrés/produits symétriques pour un carré, 4 pour un produit) ou `3×3` accumulé directement par tranches sans conserver $2k - 1$ points d'évaluation signés simultanés sur disque — réduisant le pic disque de `F(2,42T)` à `342,3 GiB` (compatible Profil A `C:`).

## 2. Tuilage Toom-2..6 incrémental et arithmétique en streaming $O(1)$ RAM

Dans [`engines/common/toom_ooc.hpp`](../../engines/common/toom_ooc.hpp) :

- Chaque grand entier hors-mémoire est représenté par `SlabBigInt` (ou `SignedSlab` avec assertion `assert_positive_or_zero` `E-22` en sortie d'interpolation).
- Les combinaisons linéaires d'évaluation, d'interpolation de Bodrato [[9]](../REFERENCES.md#ref-9), les décalages binaires et les divisions exactes par constantes impaires modulo $2^{64}$ (`INV_MOD64_3`, `INV_MOD64_5`, `INV_MOD64_15`, `INV_MOD64_45`, `INV_MOD64_1575`, `INV_MOD64_7875`, vérifiées par `static_assert`) opèrent par **fenêtres glissantes de `32 MiB`** (`STREAM_WINDOW_LIMBS = 4_194_304` limbes = `16 × 2 MiB`) allouées via `HugeU64Vec` (`posix_memalign` `2 MiB` + `MADV_HUGEPAGE`).
- Dès qu'une feuille atteint une taille $\le B_{\text{leaf}}$, l'évaluation appelle `LeafMulHook` (`fibtitan-cuda` ou `fibtitan-cpu`).

## 3. Stockage `SlabFile` à 3 étages et perforation `PUNCH_HOLE` (`D-08`)

`SlabFile` ([`engines/common/slab_file.hpp`](../../engines/common/slab_file.hpp)) gère les dalles temporaires `.fibtitan_slab_*` avec comptabilisation atomique `SlabDiskTracker` (`total_read_bytes`, `total_write_bytes`, `peak_disk_bytes`) :

1. **Chaîne d'E/S adaptative à 3 étages** : `io_uring_direct` (`O_DIRECT` + syscalls natifs Linux) → `pread_pool_direct` (`DirectPreadPoolEngine` `2..4` threads `O_DIRECT` sous `seccomp`) → `buffered_fadvise` (`POSIX_FADV_DONTNEED`).
2. **Perforation progressive (`--punch-hole`, actif par défaut)** : dès qu'une dalle ou une tranche amont n'est plus référencée, `fallocate(fd, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE, offset, len)` est invoqué par blocs regroupés de `4–16 MiB`, restituant immédiatement les blocs `ext4` / VHDX `SparseFile` sans attendre la fin du calcul.
3. **Invariant `D-08` (zéro empreinte résiduelle)** : un gestionnaire coopératif `SIGINT`/`SIGTERM` et des gardes RAII détruisent `100 %` des dalles `.fibtitan_slab_*` et fichiers `.tmp` sur succès, erreur, `--timeout` ou signal.

## 4. Checkpoints atomiques et reprise (`fibtitan-ckpt-v1`)

En régime $\mathcal{R}_3$, `--checkpoint-dir <dir>` (`--checkpoint-policy auto|half|quarter|all|off`) sauvegarde atomiquement l'état de Takahashi (`state_a.fibc`, `state_b.fibc`, manifeste JSON `checkpoint.json` scellé par SHA-256 et témoins modulaires `M1`/`M2`) après `fsync`. En cas d'interruption matérielle ou d'expiration `--timeout`, `--resume <dir>` revalide intégralement les empreintes et témoins avant de reprendre au bit exact. Conformément à `D-08`, le répertoire de checkpoint est automatiquement purgé dès la réussite complète du calcul (sauf `--keep-checkpoints` explicite).
