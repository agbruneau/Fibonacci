# Configuration de compilation — FibTitan (`GPU/`)

## Vue d'ensemble

Ce guide détaille la compilation de l'orchestrateur Go (`fibtitan`), des deux workers natifs Linux/WSL2 (`fibtitan-cpu` en C++20 et `fibtitan-cuda` en CUDA C++20), ainsi que du vérificateur public WebAssembly hors-ligne (`titancert-wasm` + `web/verifier/`) pour le module `github.com/agbruneau/Fib/GPU`.

## Démarrage rapide

### Linux / WSL2 Ubuntu 24.04 LTS

```bash
cd GPU
make build              # Orchestrateur Go -> build/fibtitan (0 dépendance tierce)
make build-cpu          # Worker natif C++20 -> build/fibtitan-cpu
make build-cuda         # Worker natif CUDA C++20 -> build/fibtitan-cuda (requiert nvcc)
make build-wasm         # Portail hors-ligne -> build/verifier/{titancert.wasm,wasm_exec.js,index.html,...}
```

### Windows 11 (PowerShell 5.1)

```powershell
Set-Location C:\Github\Fibonacci\GPU
go build -trimpath -o build\fibtitan.exe ./cmd/fibtitan
.\build\fibtitan.exe version
```

Sous Windows natif, `fibtitan.exe` exécute directement les régimes en processus $\mathcal{R}_0$ et $\mathcal{R}_1$ ainsi que `verify`, `plan` et `doctor` ; les workers natifs `fibtitan-cpu` et `fibtitan-cuda` (régimes $\mathcal{R}_2$ et $\mathcal{R}_3$ Out-of-Core) compilent et s'exécutent sous Linux ou WSL2 (`ext4` natif).

## Cibles du `Makefile` racine de `GPU/`

| Cible `make` | Artefact produit | Détails techniques |
|---|---|---|
| `build` / `build-go` | `build/fibtitan` | `GOTOOLCHAIN=local go build -trimpath` avec injection `-ldflags` de `Version` et `Commit` |
| `build-win` | `build/fibtitan.exe` | Cross-compilation `GOOS=windows GOARCH=amd64` depuis Linux/WSL2 |
| `build-cpu` | `build/fibtitan-cpu` | Délègue à [`engines/cpu/Makefile`](../engines/cpu/Makefile) (`g++ -std=c++20 -O3`) |
| `build-cuda` | `build/fibtitan-cuda` | Délègue à [`engines/cuda/Makefile`](../engines/cuda/Makefile) (`nvcc -std=c++20 -O3 --cudart static`) |
| `build-wasm` | `build/verifier/*` | Compile `GOOS=js GOARCH=wasm` `./cmd/titancert-wasm`, copie `wasm_exec.js` depuis `GOROOT` et les fichiers de [`web/verifier/`](../web/verifier/index.html) |
| `check` | — | Exécute la porte qualité complète [`scripts/check.sh`](../scripts/check.sh) (`0 CU`) |
| `test` | `build/fibtitan` | Compile le binaire réel puis lance `FIBTITAN_BIN=... go test -v -p=1 -race -shuffle=on -count=1 -timeout 30m ./...` |
| `lint` / `vulncheck` | — | Exécute `golangci-lint` et `govulncheck` selon les versions épinglées dans [`scripts/tools.env`](../scripts/tools.env) |
| `clean` | — | Supprime `build/`, `coverage.out`, `coverage.html` et purge le cache Go |

## Workers natifs C++20 et CUDA C++20 (`engines/`)

Les deux workers partagent les **12 en-têtes C++20 sans dépendance externe** de `engines/common/` et respectent deux gardes binaires bloquantes vérifiées à chaque compilation :

1. **Zéro instruction AVX-512 (`0 zmm`)** : `objdump -d` vérifie l'absence totale de registres `zmm` sur `x86_64` afin d'éviter le sous-cadencement thermique AVX-512 lors des campagnes soutenues.
2. **Zéro bibliothèque dynamique interdite (`readelf -d` + témoin négatif `PROTO-04`)** : rejet immédiat si le binaire lie dynamiquement `libgmp.so`, `libzstd.so`, `libcudart.so`, `libcufft.so`, `libcrypto.so`, `libssl.so`, `liburing.so` ou `libaio.so`.

### Worker CPU (`engines/cpu/Makefile`)

- **Drapeaux de compilation** : `-std=c++20 -pthread -Wall -Wextra -Werror -O3`, avec sélection automatique d'architecture via `TARGET_ARCH` (`-march=x86-64-v3` sur `x86_64`, `-march=armv8.2-a` sur `aarch64`/`arm64`).
- **Accélération SHA-256 matérielle** : détection de cible `SHA-NI` sur `x86_64` et `ARMv8.2 +crypto` (`getauxval(AT_HWCAP)`) sur `aarch64` dans `engines/common/sha256_sci61.hpp`.
- **Cibles spécialisées** : `make -C engines/cpu test` (ASan + UBSan), `test-tsan` (ThreadSanitizer sous `setarch -R`), `bench-scaling`, `bench-shani` et `coverage` (`gcov` strictement `> 90,0 %`).

### Worker CUDA (`engines/cuda/Makefile`)

- **Architectures GPU embarquées (`CUDA_ARCH_FLAGS`)** : fatbinary multi-génération couvrant Ampere (`sm_80`, `sm_86`), Ada Lovelace (`sm_89`), Hopper (`sm_90`) et Blackwell (`sm_120` + PTX `compute_120`), lié statiquement au runtime CUDA (`--cudart static`). Pour une compilation rapide dédiée au GPU local ou distant (`Colab/`), `make -C engines/cuda remote-build` utilise `-arch=native`.
- **Compilation hôte couplée** : `src/main.cu` est compilé côté hôte par `g++` avec `-march=x86-64-v3 -mno-avx512f`, tandis que `src/cuda_leaf_15smooth.cu` est compilé par `nvcc -Werror all-warnings -Xcompiler -Wall,-Wextra,-Werror`.
- **Garde `0` spill PTX (`check-ptxas-spill`)** : compile `cuda_leaf_15smooth.cu` avec `--ptxas-options=-v` sur les 5 architectures (`sm_80..sm_120`) et vérifie par script Python que les **12 kernels chauds** (`300` instanciations template) affichent `0 bytes stack frame`, `0 bytes spill stores` et `0 bytes spill loads`.

## Vérificateur WebAssembly hors-ligne (`cmd/titancert-wasm` & `web/verifier/`)

Le paquet `cmd/titancert-wasm` sépare sa logique pure dans [`verifier.go`](../cmd/titancert-wasm/verifier.go) (sans contrainte de build, testé sous `-race` sur Windows et Linux) des points d'entrée [`main_wasm.go`](../cmd/titancert-wasm/main_wasm.go) (`//go:build js && wasm`) et [`main_stub.go`](../cmd/titancert-wasm/main_stub.go) (`//go:build !(js && wasm)`), préservant la bijection DAG **`11/13/4`** sur tous les systèmes. Le portail [`web/verifier/`](../web/verifier/index.html) est écrit en ES2022 pur annoté `// @ts-check` (`0` `package.json`, `0` bundler, `0` CDN).

## Injection de version et épinglage des outils

Les variables `github.com/agbruneau/Fib/GPU/internal/cli.Version` et `Commit` sont injectées à l'édition de liens dans [`Makefile`](../Makefile), [`scripts/check.sh`](../scripts/check.sh) et [`scripts/check.ps1`](../scripts/check.ps1), et restituées par `fibtitan version` ainsi que `fibtitan doctor --json`. Les outils Go (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`) sont épinglés dans [`scripts/tools.env`](../scripts/tools.env) en synchronisation stricte à 4 voies avec `CPU/`, `Colab/` et `Cockpit/`.
