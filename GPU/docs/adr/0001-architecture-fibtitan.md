# ADR-0001 : Architecture du Moteur Autonome `FibTitan` (`GPU/`, v2.2)

- **Statut** : Accepté et normatif (issu de la spécification historique `PRD.md` v2.2 du `2026-12-22`, désormais archivée ; aligné monorepo `C:\Github\Fibonacci\GPU`)
- **Module Go** : `github.com/agbruneau/Fib/GPU` (`go 1.26.1`, `0` dépendance tierce, `0` `go.sum`)
- **Références normatives** : [`README.md`](../../README.md) · [`../README.md`](../../../README.md) · [`CPU/README.md`](../../../CPU/README.md)

## 1. Contexte et Objectifs

`FibTitan` (`GPU/`) est le moteur autonome hybride CPU/CUDA/Out-of-Core du monorepo `agbruneau/Fib`, isolé en boîte noire (`0` import interne inter-modules) et conçu pour calculer $F(N)$ de $F(0)$ jusqu'aux paliers trans-téra ($F(2\text{T})$ `<= 60 min` en local à `0 CU`, extension $F(4{,}39\text{T}+)$ sur profil disque étendu), tout en conservant une latence microscopique (`< 1 ms` en processus Go, `< 10 ms` CLI WSL2) sur $F(0)..F(93)$.

## 2. Décisions Architecturales Actées (`D-01` à `D-10`)

| ID | Décision normative |
|---|---|
| **`D-01`** | **Double profil disque normatif** : Profil A (station locale `C:` `~412 Gio` utiles conservateurs, VHDX WSL2 `SparseFile` + `ext4 discard`) et Profil B (volume NVMe étendu `>= 515 Gio` / SSD `>= 1 To` `0 CU` ou VM GPU dédiée), protégés *fail-closed* par `min(statfs(spillDir), statfs("/mnt/c"))` sous WSL2. |
| **`D-02`** | **Calibration de feuille GPU `B_leaf_GPU`** : `3 * 2^26` limbes (`1,50 Gio`, $M = 3 \cdot 2^{27} = 3{,}00\text{ Gio}$ VRAM) + CRT Garner 192 bits résident GPU (`<= 12,0 Gio` VRAM WDDM, `VmHWM ~ 6,0 Gio`, `39,0 Gio` de cache Toom RAM). Calibration Datacenter : `2,50 Gio` (`L4 24 Go`), `4,00 Gio` (`A100 40 Go`), `8,00 Gio` (`A100/H100 80 Go`), `10,00 Gio` (`G4 96 Go`). |
| **`D-03`** | **Attestation `TitanCert v1 / v1.1` & checkpointing** : racine Merkle RFC 6962 par blocs (défaut `16 Mio`) et signature Ed25519 optionnelle (`crypto/ed25519`, `0` dépendance). Checkpointing opt-in `M2` (`--checkpoint-dir`/`--resume`), auto-purgé après succès sauf `--keep-checkpoints`. |
| **`D-04`** | **Banque interactive stricte `16..32` premiers de 63 bits** : retrait définitif du plancher `8` premiers ; tirage CSPRNG dans $[2^{62}, 2^{63})$ hors `42 ForbiddenPrimes`, primalité déterministe Sinclair-7. |
| **`D-05`** | **Fusion `bin == sci` (`+0,00x`)** : par défaut (`--format sci`), aucun `.fibc` n'est conservé sur disque ; en mode opt-in `-o`, `.fibc` partage exactement le même pic disque transitoire que `sci`. |
| **`D-06`** | **Levée d'acceptation `M0`** : subordonnée au passage à `100 %` vert des portes `./scripts/check.sh` (WSL2 `go >= 1.26`) et `.\scripts\check.ps1` (Windows PowerShell 5.1) et à la fermeture des `14` écarts `M0`. |
| **`D-07`** | **Alignement strict des codes de sortie `ARC-07`** : `0` (`ExitOK`), `2` (`ExitUsage`), `3` (`ExitVerifyFail`), `4` (`ExitRuntimeIO` : infra/ressource/E-S), `5` (`ExitTimeout` : `--timeout`/signal OS). |
| **`D-08`** | **Zéro empreinte disque persistante par défaut** : libération de `100 %` de l'espace disque temporaire (`--spill-dir`, `.tmp`, `--checkpoint-dir` après succès, profils de couverture `coverage.out`/`*.gcda`/`*.gcno`/`*.gcov`) sur succès, erreur, `--timeout` et signal. Seules les statistiques et `TitanCert v1/v1.1` (`<= 4 Kio`) subsistent par défaut (`0 o` de données de calcul résiduelles). |
| **`D-09`** | **Intégration Cockpit 5e moteur (`M3`)** : pilotage boîte noire exclusif par CLI `--json` (`0` import interne), DTOs `uint64` encodés `,string` pour `> 2^53 - 1`, extension Colab opt-in isolée hors `FibTitan/` (`0 CU` local garanti). |
| **`D-10`** | **Couverture bloquante strictement `> 90,0 %` (`ENF-11`)** : `> 90,0 %` strict au global (`<= 90,0 %` échoue) et `>= 95,0 %` sur `internal/fibc` et `internal/oracle`, sans exclusion artificielle ni fichier de profil résiduel. |

## 3. Choix du Cœur Out-of-Core (`K2`) & Récurrence

- **Candidat `K2` retenu** : tuilage Toom incrémental $D_k \cdot C(X)$ (`M2-A`, arités décroissantes `{6, 5, 4, 3, 2}` en accumulateur complément à deux, solveur coût total `T_GPU + T_NVMe`) et Mode Compact `SB2x2`/`SB3x3` fusionné (`M2-C`), sur `SlabFile` (`io_uring` + `O_DIRECT` + `FALLOC_FL_PUNCH_HOLE` regroupé `4–16 Mio`) et feuilles `15-smooth` `3x64` bits (`P1, P2, P3`).
- **Récurrence** : Takahashi-GMP à 2 carrés purs (`V3`) dans la boucle intérieure + pas final unifié de Lucas à 1 produit (`L(k) = 2F(k+1) - F(k)`), avec témoin de Cassini mod `M1` et `step_mod_ok` mod `(M1, M2)`.

## 4. Topologie Go Clean Architecture (`11` Paquets / `13` Arêtes / `4` Feuilles Pures)

Le graphe de dépendances internes Go est verrouillé par bijection stricte dans [`internal/arch_test.go`](../../internal/arch_test.go) (initialement `10` paquets / `11` arêtes / `4` feuilles pures en `M0`–`M3`, étendu en `J7` / `v2.0.0` par le vérificateur public WebAssembly `cmd/titancert-wasm`) :

- **Entrées** : `cmd/fibtitan` -> `internal/cli` (`1`) ; `cmd/titancert-wasm` -> `internal/fibc`, `internal/oracle` (`2`).
- **Application** : `internal/cli` -> `internal/dag`, `internal/fastpath`, `internal/fibc`, `internal/oracle`, `internal/protocol`, `internal/sysinfo` (`6`).
- **Moteur & Transport** : `internal/fastpath` -> `internal/fibc`, `internal/oracle` (`2`) ; `internal/protocol` -> `internal/fibc`, `internal/oracle` (`2`).
- **Feuilles pures (`0` import interne)** : `internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo` (`4`).
- **Tests racine** : `contracts`, `internal` (`*_test.go` uniquement).

## 5. Sécurité et Hygiène

- **Exécution sans shell (`SEC-EXEC-01`)** : liste blanche AST stricte (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`), interdiction totale des shells, `os.StartProcess` et `syscall.Exec`.
- **Confinement `unsafe`** : `0` import `unsafe` sur `100 %` du code Linux/WSL2 et de tous les paquets métier ; seul confinement AST admis sous `//go:build windows` pour les `3` appels Win32 `kernel32.dll` de `internal/sysinfo/probe_windows.go`.
- **Encodage & Portabilité** : UTF-8 sans BOM + LF (`\n`) strict ; scripts `.ps1` ASCII 7 bits pur compatibles Windows PowerShell 5.1.
