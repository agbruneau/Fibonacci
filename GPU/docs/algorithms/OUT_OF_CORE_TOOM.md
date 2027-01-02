# Pipeline Out-of-Core Toom-Cook, `SlabFile` et zéro résidu (`D-08`) ($\mathcal{R}_3$)

> **Portée** : évaluation exacte de produits dépassant la taille d'une feuille NTT (`parentLimbs > LeafLimbs`), en mode `100%_RAM` (`ooc-toom-ram`, de `~F(37,1B)` à `~F(241B)` sur station `50,98 GiB`) puis en spill disque NVMe dès `F(250B)` jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`)
> **Implantation** : planificateur [`internal/sysinfo/toom.go`](../../internal/sysinfo/toom.go), moteur [`engines/common/toom_ooc.hpp`](../../engines/common/toom_ooc.hpp), stockage [`engines/common/slab_file.hpp`](../../engines/common/slab_file.hpp) et reprise [`engines/common/checkpoint.hpp`](../../engines/common/checkpoint.hpp)

## 1. Solveur de chaîne Toom-Cook optimale (`SolveOptimalToomChain`)

Lorsqu'un opérande parent de $L$ limbes dépasse `LeafLimbs` (par exemple `3 << 26 = 201 326 592` limbes = `1,50 GiB` sur GPU `16 GiB` WDDM), `sysinfo.SolveOptimalToomChain` (et son homologue C++ `solve_optimal_toom_chain` dans [`toom_ooc.hpp`](../../engines/common/toom_ooc.hpp)) explore les racines compactes `CompactRoot` $\in \{0, 2, 3\}$ (`off`, `sb2`, `sb3`) et, à profondeur minimale réalisable $1 \le d \le 4$ par racine, les chaînes d'arités décroissantes $k_1 \ge k_2 \ge \dots \ge k_d \in \{6, 5, 4, 3, 2\}$ [[8]](../REFERENCES.md#ref-8), [[9]](../REFERENCES.md#ref-9) :

- **Contraintes d'admissibilité *fail-closed*** :
  - **Réserve RAM OS** (`ENF-04`) : `PeakRAMBytes <= RAMAvailBytes - 6 GiB` (`RAMOSMarginBytes = 6 << 30`, avec `baseRAM = 4 × leafBytes` sous `GPU-Garner` ou `10 × leafBytes` sur CPU-CRT) ;
  - **Marge disque physique** (`ENF-03`, `D-01`) : `PeakDiskBytes + CheckpointBytes <= DiskUsableBytes` où `DiskUsableBytes = DiskFreeBytes - 35 GiB` (`DiskSafetyMarginBytes = 35 << 30`), `DiskFreeBytes` valant `min(statfs(spillDir), statfs("/mnt/c"))` sur `ext4` sous WSL2 ;
  - **Sûreté du système de fichiers de spill** (`EF-11`) : rejet *fail-closed* de `FAT32`, `vfat`, `msdos`, `fuse.drivefs`, `G:` et `/mnt/g`.
- **Fonction objectif et hiérarchie de modes RAM** : minimise le temps total estimé $T_{\text{total}} = T_{\text{compute}}(\text{feuilles}) + T_{\text{NVMe}}(\text{rwFactor} \cdot S / \text{NVMeAggGBs})$ (avec départage déterministe sur `PeakDiskBytes`, `EstimatedLeaves` puis `PeakRAMBytes`). Selon la RAM disponible (avec $S = \text{productBytes} = 16 \cdot L$), le solveur choisit parmi :
  - **Nominal (`CompactRoot = 0`)** : `100%_RAM` (`0` disque, `baseRAM + 2S` RAM), `FULL_RAM(L>=1)` (pic disque `2S` en produit ou `1,5S` en carré), `HALF_RAM(acc_L1+L>=2)` (`+ ceil(S/k_1)` disque), `FULL_RAM(L>=2)` (`+ ceil(2S/k_1)` disque) ;
  - **Modes compacts `SB2x2` (`--compact sb2`) et `SB3x3` (`--compact sb3`)** : remplacent le niveau racine Toom par un tuilage *Schoolbook* fusionné `m×m` évalué diagonale par diagonale (`2m - 1` diagonales ; `3` / `4` sous-produits pour `SB2` carré/produit, `6` / `9` pour `SB3` carré/produit) sans conserver $2k - 1$ points d'évaluation signés sur disque. Le pic disque de `SBm+FULL_RAM(L>=2)` est borné à $\lceil \frac{3m+1}{2m} S \rceil$ (`1,75 S` en `SB2x2`, `1,67 S` en `SB3x3`, plus `+ ceil(S/(2 k_1))` en `SB2+HALF_RAM(acc_L2)`). Sur le disque local Profil A (`~412 GiB` utiles), `SB2x2` étend le plafond atteignable de `F(2T)` `[PROJETÉ]` (`350,2 GiB`) jusqu'à **`F(2,42T)` `[PROJETÉ]`** (`342,3 GiB` transitoires, voir [`../PERFORMANCE.md`](../PERFORMANCE.md)). En validation réelle, `F(500B)` **`[MESURÉ]`** atteint `80,82 GiB` de pic disque (`86 780 239 224` octets, à **40 octets près** de `fibtitan plan`) et **`F(1T)` `[MESURÉ]`** (`Toom-[6,5]`, `io_uring_direct`) atteint `161,64 GiB` de pic disque (`173 560 478 520` octets, à **`+56 octets`** près de la prédiction analytique `173 560 478 464` octets), avec `0 o` résiduel (`D-08`) et restitution physique VHDX de `100,19 %` (`E-04` clos).

## 2. Tuilage Toom-2..6 en complément à deux et streaming $O(1)$ RAM

Dans [`engines/common/toom_ooc.hpp`](../../engines/common/toom_ooc.hpp) :

- Chaque grand entier hors-mémoire est représenté par `SlabBigInt` (ou `SignedSlab` avec assertion `assert_positive_or_zero`, rejetant toute valeur négative en sortie d'interpolation, renvoi `E-22`).
- Les évaluations homogènes $A_{\text{homog}}(p, q) = \sum_{j=0}^{k-1} a_j p^j q^{k-1-j}$ sont accumulées directement selon les coefficients entiers de la matrice inverse de Vandermonde $M^{(k)}$ dans un **accumulateur unique en complément à deux** représentant $D_k \cdot C(X)$ [[9]](../REFERENCES.md#ref-9) :

| Arité `Toom-k` | Points $m = 2k - 1$ | Dénominateur exact $D_k$ | Décalage (`shift_bits`) | Facteur impair $D_{\text{odd}}$ | Inverse exact mod $2^{64}$ (`static_assert`) |
|---|---:|---:|---:|---:|---|
| `Toom-2` | `3` | `1` | `0` | `1` | `1` |
| `Toom-3` | `5` | `6` | `1` | `3` | `INV_MOD64_3 = 0xaaaaaaaaaaaaaaab` |
| `Toom-4` | `7` | `360` | `3` | `45` | `INV_MOD64_45 = 0x4fa4fa4fa4fa4fa5` |
| `Toom-5` | `9` | `12 600` | `3` | `1 575` | `INV_MOD64_1575 = 0x6ffd663cca330997` |
| `Toom-6` | `11` | `1 008 000` | `7` | `7 875` | `INV_MOD64_7875 = 0x499914728ed701eb` |

  (`INV_MOD64_5 = 0xcccccccccccccccd` et `INV_MOD64_15 = 0xeeeeeeeeeeeeeeef` sont également définis et vérifiés par `static_assert`.)

- **Finalisation fusionnée en une passe (`finalize_acc_fused`)** : vérifie que le bit de signe MSB de l'accumulateur vaut `0` (`E-22`), applique en streaming par **fenêtres de `32 MiB`** (`STREAM_WINDOW_LIMBS = 4 194 304` limbes = `16 × 2 MiB`, allouées via `HugeU64Vec` aligné `2 MiB` + `MADV_HUGEPAGE`) le décalage droit exact (`shr_exact_small_buf_par`) puis la division exacte parallèle 24 threads (`div_exact_odd_chunk_par`), et perfore le préfixe consommé de l'accumulateur **avant** d'écrire la destination afin que `live(acc) + live(dst)` reste borné à `1,00 × S` (fusion `bin == sci`, renvoi `D-05`).
- Dès qu'un sous-opérande atteint la taille $\le B_{\text{leaf}}$, l'évaluation délègue à `LeafMulHook` (`fibtitan-cuda` ou `fibtitan-cpu`).

## 3. Stockage `SlabFile` à 3 étages et perforation `PUNCH_HOLE` (`D-08`)

`SlabFile` ([`engines/common/slab_file.hpp`](../../engines/common/slab_file.hpp)) gère les dalles temporaires `.fibtitan_slab_<pid>_<id>.bin` (permissions `0600`, préallocation glissante `FALLOC_FL_KEEP_SIZE` par tranches de `64 MiB`) avec comptabilisation atomique `SlabDiskTracker` (`live_bytes`, `peak_bytes`, `total_read_bytes`, `total_write_bytes`) :

1. **Chaîne d'E/S adaptative à 3 étages (`IoBackendMode`)** :
   - **Étage 1 — `io_uring_direct`** : `O_DIRECT` avec appels système Linux natifs (`__NR_io_uring_setup` / `__NR_io_uring_enter`, `queue_depth = 16`, blocs de `2 MiB`, `0` dépendance `liburing` ou `libaio`) ;
   - **Étage 2 — `pread_pool_direct`** : repli automatique vers `DirectPreadPoolEngine` (`2..4` threads `pread`/`pwrite` `O_DIRECT` sur tranches disjointes de `2 MiB`) lorsque la sonde `doctor` ([`internal/sysinfo/probe_io_linux.go`](../../internal/sysinfo/probe_io_linux.go)) détecte `io_uring_disabled` ou `ENOSYS`/`EPERM`/`EACCES` (tandis qu'`EINVAL` sur `io_uring_setup(0, 0)` confirme la disponibilité), ou en cours d'exécution dans [`slab_file.hpp`](../../engines/common/slab_file.hpp) sur échec d'initialisation d'`IoUringEngine` ou retour `ENOSYS`/`EPERM`/`EINVAL` ;
   - **Étage 3 — `buffered_fadvise`** : repli ultime vers `pread`/`pwrite` tamponné + `POSIX_FADV_DONTNEED` si `O_DIRECT` renvoie `EINVAL`/`EOPNOTSUPP`.
2. **Perforation progressive (`--punch-hole`, actif par défaut)** : dès qu'une tranche amont n'est plus référencée, `fallocate(fd, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE, offset, len)` est invoqué par granularité regroupée de `4 MiB` par défaut (bornée dans `[4 KiB, 16 MiB]`), restituant immédiatement les blocs `ext4` / VHDX `SparseFile` sans attendre la fin du calcul.
3. **Zéro empreinte disque résiduelle (`D-08`)** : un registre atomique sans verrou (`MAX_ACTIVE_SLABS = 1 024`) purgé par un gestionnaire *async-signal-safe* (`emergency_cleanup_signal_safe` sur `SIGINT`/`SIGTERM`) et les destructeurs RAII garantissent la destruction de `100 %` des dalles `.fibtitan_slab_*` et fichiers `.tmp` sur succès, erreur, `--timeout` ou signal.

## 4. Checkpoints atomiques et reprise (`fibtitan-ckpt-v1`)

En régime $\mathcal{R}_3$, `--checkpoint-dir <dir>` (`--checkpoint-policy auto|half|quarter|all|off`) protège le répertoire par verrou exclusif `.fibtitan.lock` (`flock(LOCK_EX | LOCK_NB)`) et ouvertures `O_NOFOLLOW` (`0600`/`0700`), puis sauvegarde atomiquement l'état de Takahashi (`state_repr = "pair_F_Fp1"`, fichiers `state_a.fibc` pour $F(m)$ et `state_b.fibc` pour $F(m+1)$ au format `FIBC` v1, manifeste `checkpoint.json` `<= 8 192` octets scellé par `manifest_sha256` sous domaine `"FIBTITAN-CKPT-V1"`, modules témoins fixes $M_1 = 2^{63} - 25$ et $M_2 = 2^{62} - 57$, Cassini mod $M_1$ et signature Ed25519 optionnelle sous domaine distinct `"FIBTITAN-CKPT-SIG-V1"` dans [`internal/cli/checkpoint.go`](../../internal/cli/checkpoint.go), renvoi `SEC-CERT-03`) via écriture `.tmp` → `fsync` fichier → `rename` atomique → `fsync` répertoire.

- **Surcoût disque par politique** : `half` ($m = \lfloor N/2 \rfloor$) ajoute `0` en nominal, `0,25 S` en `SB2x2`, `S/3` en `SB3x3` ; `quarter` ($m = \lfloor N/4 \rfloor$) ajoute `0,50 S` ; `all` cumule les deux ; `auto` sélectionne `half` s'il tient dans le budget disque utile, sinon `quarter`.
- **Reprise (`--resume <dir>`)** : revalide intégralement `manifest_sha256`, les résidus modulo $M_1$ et $M_2$, l'identité de Cassini mod $M_1$ et le contenu complet en streaming de `state_a.fibc` et `state_b.fibc` avant de reprendre au bit exact. Conformément à la garantie zéro résidu (`D-08`), le répertoire de checkpoint est automatiquement purgé dès la réussite complète du calcul (sauf `--keep-checkpoints` explicite).
