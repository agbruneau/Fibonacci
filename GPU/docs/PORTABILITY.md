# Portabilité — FibTitan (`GPU/`)

Document de référence pour la matrice des plateformes prises en charge, la chaîne de repli d'E/S Linux à 3 étages, le confinement `unsafe` Windows et l'exécution WebAssembly hors-ligne.

## 1. Matrice des plateformes et cibles

| Système / Environnement | Architecture | Composants pris en charge | Accélération matérielle & E/S | Vérification mécanique |
|---|---|---|---|---|
| **Linux & WSL2 Ubuntu 24.04+** | `x86_64` (`amd64`) | `fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`, `titancert-wasm` | `-march=x86-64-v3` (`0 zmm`), `SHA-NI`, CUDA `sm_80..sm_120`, `io_uring` / `O_DIRECT` | `scripts/check.sh` (`-race`, ASan/UBSan, TSan, `gcov`, `0` spill PTX) |
| **Linux** | `aarch64` (`arm64`) | `fibtitan`, `fibtitan-cpu`, `titancert-wasm` | `-march=armv8.2-a`, SHA-256 `ARMv8.2 +crypto` (`getauxval`), `io_uring` / `O_DIRECT` | Compilation native `TARGET_ARCH=aarch64` + `readelf -d` |
| **Windows 11 natif** | `amd64` | `fibtitan.exe` (`R0`, `R1`, `verify`, `plan`, `doctor`) + `../scripts/campaign-win.ps1` | Régimes en processus Go (`uint64`, `math/big`), sonde Win32 `kernel32.dll` | `scripts/check.ps1` (`-race`, `GOOS=linux go vet`, 12 vecteurs dorés) |
| **Navigateur Web hors-ligne** | `wasm32` (`js/wasm`) | `titancert.wasm` + portail statique `web/verifier/` | Streaming `File.slice()` `16 MiB` ($O(1)$ RAM), ES2022, CSP `'wasm-unsafe-eval'` | `../scripts/test-wasm-verifier.{ps1,sh}` (`tsc --checkJs` + Playwright `5/5`) |

## 2. Chaîne de repli d'E/S Out-of-Core à 3 étages (`SlabFile`)

Sous Linux et WSL2 (y compris dans les conteneurs ou VMs cloud soumises à un filtre `seccomp` bloquant `io_uring_setup`), `engines/common/slab_file.hpp` et la sonde sans `unsafe` `internal/sysinfo/probe_io_linux.go` sélectionnent automatiquement l'étage optimal et publient `io_backend_mode` dans `fibtitan doctor --json` et `DONE` JSONL v4 :

1. **Étage 1 — `io_uring_direct`** : `O_DIRECT` + appels système natifs Linux `io_uring` (zéro dépendance `liburing.so`), files profondes sur fenêtres alignées `2 MiB` (`32 MiB` par flux).
2. **Étage 2 — `pread_pool_direct` (`DirectPreadPoolEngine`)** : activé automatiquement lorsque `io_uring` retourne `ENOSYS` ou `EPERM` (`seccomp`) mais que `O_DIRECT` est accepté. Conserve **`O_DIRECT`** (zéro pollution du cache de pages OS) via un pool de `2..4` threads opérant sur des tranches alignées `2 MiB` disjointes (`0` dépendance `libaio.so`).
3. **Étage 3 — `buffered_fadvise`** : repli ultime activé uniquement si le système de fichiers refuse `O_DIRECT` (`EINVAL` / `EOPNOTSUPP`), combinant `pread`/`pwrite` tamponnés et `posix_fadvise(..., POSIX_FADV_DONTNEED)` pour limiter l'éviction RAM.

## 3. Contraintes de systèmes de fichiers et WSL2 (`R-01`, `D-01`)

- **Systèmes rejetés *fail-closed* (`ExitRuntimeIO = 4`)** : `sysinfo.IsUnsafeSpillPath` bloque `FAT32`/`vfat`/`msdos` (limite de fichier `4 GiB - 1`) ainsi que les montages synchronisés Google Drive (`G:\`, `/mnt/g`, `fuse.drivefs`).
- **Protection croisée VHDX sous WSL2** : le disque libre utilisable est borné par `min(statfs(spillDir), statfs("/mnt/c")) - 35 GiB` afin d'empêcher la croissance du fichier `ext4.vhdx` de saturer la partition hôte Windows `C:`.
- **Restitution physique (`D-08`)** : `--spill-dir` et `--checkpoint-dir` doivent résider sur `ext4` natif WSL2 (ex. `/var/tmp/fibtitan_spill`, jamais `/mnt/c`) avec attribut `SparseFile` actif sur le VHDX (`wsl --manage <distro> --set-sparse true`) pour que `fallocate(FALLOC_FL_PUNCH_HOLE)` et `unlink` restituent `>= 90 %` des blocs physiques à l'hôte Windows.

## 4. Confinement `unsafe` et portabilité multi-OS du code Go

- **Linux, WSL2 et WebAssembly (`!windows`)** : **`0` import `"unsafe"`** dans l'intégralité des paquets Go (`internal/sysinfo/probe_unix.go`, `probe_io_linux.go`, `probe_io_other.go`, `cmd/titancert-wasm/*`).
- **Windows (`//go:build windows`)** : l'import `"unsafe"` est confiné par analyse AST (`scripts/verify_invariants.go`, garde `NoUnsafeImports`) au seul fichier `internal/sysinfo/probe_windows.go` et aux **3 procédures `kernel32.dll`** en liste blanche : `procGlobalMemoryStatusEx`, `procGetDiskFreeSpaceExW` et `procGetVolumeInfoW` (zéro arithmétique de pointeurs).
- **Découplage WASM (`cmd/titancert-wasm`)** : `verifier.go` compile sur toutes les cibles (`linux`, `windows`, `js/wasm`), tandis que l'interopérabilité `syscall/js` est isolée dans `main_wasm.go` (`//go:build js && wasm`) avec un bouchon `main_stub.go` (`//go:build !(js && wasm)`), permettant à `go test -race ./...` et `GOOS=windows go vet ./...` de couvrir le vérificateur sans navigateur.

## 5. Architectures GPU CUDA (`sm_80..sm_120`)

Le binaire `fibtitan-cuda` embarque du code natif SASS pour `sm_80` (A100), `sm_86` (RTX 30xx / A40), `sm_89` (L4 / RTX 40xx), `sm_90` (H100) et `sm_120` (RTX 5080 / RTX PRO 6000 Blackwell) ainsi que du PTX `compute_120` pour compatibilité ascendante, tout en liant statiquement `cudart` (`--cudart static`) afin de ne dépendre que du pilote noyau NVIDIA (`libcuda.so.1` / `/usr/lib/wsl/lib`). En l'absence de GPU NVIDIA ou de `fibtitan-cuda`, `--engine auto` bascule automatiquement vers `fibtitan-cpu` (ou `inproc` jusqu'à `N <= 50M`).
