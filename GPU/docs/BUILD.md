# Configuration de compilation — FibTitan (`GPU/`)

## Vue d'ensemble

Ce guide décrit la compilation de l'orchestrateur Go (`fibtitan`), des deux workers natifs Linux/WSL2 (`fibtitan-cpu` en C++20 et `fibtitan-cuda` en CUDA C++20) ainsi que du vérificateur public WebAssembly hors-ligne (`titancert-wasm` + `web/verifier/`) pour le module autonome `github.com/agbruneau/Fib/GPU`.

Le module Go est verrouillé dans [`go.mod`](../go.mod) à `go 1.26.1` sans aucune dépendance tierce (`0` directive `require`/`toolchain`, absence de `go.sum`) et sans gestionnaire JavaScript (`0` `package.json` dans `GPU/`). Toutes les commandes ci-dessous s'exécutent localement sans appel cloud (**`0 CU`** : zéro unité de calcul Colab).

## Prérequis d'outillage

| Outil | Version / contrainte | Portée |
|---|---|---|
| **Go** | `>= 1.26.1` (`go 1.27.5` recommandé localement pour `0` CVE stdlib sous `govulncheck`), `GOTOOLCHAIN=local` | Orchestrateur `fibtitan`, tests Go, build `titancert.wasm` |
| **Compilateur C (`gcc`/`clang`)** | `CGO_ENABLED=1` requis pour `-race` | Suites `go test -race` (Windows et Linux/WSL2) |
| **Compilateur C++20 (`g++` ou `clang++`)** | `g++ 13+` (`CXX ?= g++`), `-std=c++20` | Worker natif `fibtitan-cpu` et code hôte de `fibtitan-cuda` (Linux/WSL2) |
| **CUDA Toolkit (`nvcc`)** | `nvcc 13.0+` (recherché en priorité dans `/usr/local/cuda-13.0/bin` puis `/usr/local/cuda/bin`) | Worker natif `fibtitan-cuda` et tests GPU (Linux/WSL2) |
| **Outils binaires Linux** | `objdump`, `readelf`, `gcov`, `setarch`, `python3` | Gardes binaires (`0 zmm`, `readelf -d`, `check-ptxas-spill`), TSan et couverture C++/CUDA |
| **Node.js / `tsc` / Playwright** *(hors `GPU/`)* | Résolus depuis `Cockpit/web/node_modules/.bin/` par [`scripts/test-wasm-verifier.sh`](../../scripts/test-wasm-verifier.sh) et [`scripts/test-wasm-verifier.ps1`](../../scripts/test-wasm-verifier.ps1) (racine) | Vérification TypeScript `// @ts-check` et E2E Playwright du portail `web/verifier/` |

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
$env:GOTOOLCHAIN = 'local'
go build -trimpath -o build\fibtitan.exe ./cmd/fibtitan
.\build\fibtitan.exe version
```

Pour injecter automatiquement `Version` et `Commit` via `-ldflags` et exécuter la porte qualité complète Go, lancer `.\scripts\check.ps1` depuis `GPU\`. Pour compiler et valider le portail WebAssembly sous Windows, lancer `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1` depuis la racine du monorepo.

Sous Windows natif, `fibtitan.exe` exécute directement les régimes en processus $\mathcal{R}_0$ et $\mathcal{R}_1$ (`calc`, `list`), ainsi que `verify`, `plan`, `doctor`, `campaign --dry-run` (et `campaign` en processus), `version` et `help`. Les workers natifs `fibtitan-cpu` et `fibtitan-cuda` (régimes $\mathcal{R}_2$ et $\mathcal{R}_3$ Out-of-Core) compilent et s'exécutent sous Linux ou WSL2 (`ext4` natif, voir [`PORTABILITY.md`](PORTABILITY.md)).

## Cibles du `Makefile` racine de `GPU/`

[`Makefile`](../Makefile) sélectionne automatiquement le binaire Go local le plus récent `>= 1.26` (`PATH`, `/usr/local/go/bin/go`, `$HOME/sdk/go1.*/bin/go` ou cache module `GOPATH`), fixe `GOTOOLCHAIN=local` et utilise `BUILD_FLAGS` (sans écraser la variable d'environnement `GOFLAGS`). La cible par défaut (`.DEFAULT_GOAL`) est `help`.

| Cible `make` | Artefact produit | Détails techniques |
|---|---|---|
| `build` / `build-go` | `build/fibtitan` | `GOTOOLCHAIN=local go build -trimpath` avec `-ldflags="-s -w -X .../cli.Version=... -X .../cli.Commit=..."` |
| `build-win` | `build/fibtitan.exe` | Compilation croisée `GOOS=windows GOARCH=amd64` depuis Linux/WSL2 avec les mêmes `-ldflags` |
| `build-cpu` | `build/fibtitan-cpu` | Délègue à [`engines/cpu/Makefile`](../engines/cpu/Makefile) (`g++ -std=c++20 -O3`) |
| `build-cuda` | `build/fibtitan-cuda` | Délègue à [`engines/cuda/Makefile`](../engines/cuda/Makefile) (`nvcc -std=c++20 -O3 --cudart static`) |
| `build-wasm` | `build/verifier/*` | Compile `GOOS=js GOARCH=wasm` `-trimpath -buildvcs=false -ldflags="-s -w"` `./cmd/titancert-wasm`, copie `wasm_exec.js` depuis `$GOROOT/lib/wasm/` (repli `misc/wasm/`) et les 5 fichiers statiques de `web/verifier/` ([`index.html`](../web/verifier/index.html)) |
| `check` | — | Exécute la porte qualité complète [`scripts/check.sh`](../scripts/check.sh) (zéro appel cloud, `0 CU`) |
| `test` | `build/fibtitan` | Compile le binaire réel puis lance `FIBTITAN_BIN=<abs>/build/fibtitan go test -v -p=1 -race -shuffle=on -count=1 -timeout 30m ./...` |
| `lint` | — | Exécute `golangci-lint` (`version: "2"`, [`.golangci.yml`](../.golangci.yml)) selon la version épinglée dans [`scripts/tools.env`](../scripts/tools.env) |
| `vuln` / `vulncheck` | — | Exécute `govulncheck ./...` selon la version épinglée dans [`scripts/tools.env`](../scripts/tools.env) |
| `clean` | — | Supprime `build/`, `coverage.out`, `coverage.html` et exécute `go clean` |
| `help` | — | Affiche la liste des cibles disponibles (cible par défaut) |

## Workers natifs C++20 et CUDA C++20 (`engines/`)

Les deux workers partagent les **12 en-têtes C++20 sans dépendance externe** de `engines/common/` (`checkpoint.hpp`, `dag_eval.hpp`, `fast_mod63.hpp`, `garner_192.hpp`, `jsonl_v4.hpp`, `ntt_15smooth_3p64.hpp`, `parallel_pool.hpp`, `primes_3p64.hpp`, `sha256_sci61.hpp`, `slab_file.hpp`, `takahashi_titan.hpp`, `toom_ooc.hpp`) et appliquent deux gardes binaires bloquantes à chaque compilation :

1. **Absence totale d'instructions AVX-512 (`0 zmm`)** : `objdump -d` vérifie qu'aucun registre `zmm` n'est émis sur `x86_64`, afin d'éviter la baisse de fréquence thermique AVX-512 lors des campagnes soutenues.
2. **Absence de bibliothèque dynamique interdite (`readelf -d` avec témoin négatif `PROTO-04`)** : rejet immédiat si le binaire lie dynamiquement `libgmp.so`, `libzstd.so`, `libcudart.so`, `libcufft.so`, `libcrypto.so`, `libssl.so`, `liburing.so` ou `libaio.so`. Avant d'inspecter le binaire, le filtre regex est auto-testé contre des entrées simulées (`libaio.so.1` et `liburing.so.2` dans le `Makefile` CPU ; `libaio.so.1` dans le `Makefile` CUDA) pour prouver que la garde échoue bien en cas de violation (principe des témoins négatifs `PROTO-04`).

### Worker CPU ([`engines/cpu/Makefile`](../engines/cpu/Makefile))

- **Compilateur et drapeaux** : `CXX ?= g++`, `-std=c++20 -pthread -Wall -Wextra -Werror -O3 -MMD -MP`, avec sélection automatique d'architecture par `TARGET_ARCH ?= $(shell uname -m)` (`-march=x86-64-v3` sur `x86_64`, `-march=armv8.2-a` sur `aarch64`/`arm64`).
- **Accélération SHA-256 matérielle** : sélection dynamique au démarrage de `SHA-NI` (`[[gnu::target("sha,ssse3,sse4.1")]]` via `__builtin_cpu_supports`) sur `x86_64` et d'`ARMv8.2 +crypto` (`getauxval(AT_HWCAP) & HWCAP_SHA2`) sur `aarch64`, avec repli scalaire bit à bit dans [`engines/common/sha256_sci61.hpp`](../engines/common/sha256_sci61.hpp).
- **Cibles disponibles** : `all` / `release` (produit `build/fibtitan-cpu`), `test` / `test-asan` (`ASan` + `UBSan` avec détection de fuites), `test-tsan` (`ThreadSanitizer` sous `setarch $(uname -m) -R`), `bench-scaling` (mise à l'échelle NTT 24 threads), `bench-shani` (débit SHA-NI), `coverage` (`gcov` strictement `> 90,0 %` sur `>= 10` fichiers de production, avec purge automatique des `*.gcda`/`*.gcno`/`*.gcov`) et `clean`.

### Worker CUDA ([`engines/cuda/Makefile`](../engines/cuda/Makefile))

- **Architectures GPU embarquées (`CUDA_ARCH_FLAGS`)** : binaire multi-architectures (*fatbinary*) couvrant Ampere (`sm_80`, `sm_86`), Ada Lovelace (`sm_89`), Hopper (`sm_90`) et Blackwell (`sm_120` + PTX `compute_120`), lié statiquement au runtime CUDA (`--cudart static`). Pour une compilation rapide dédiée au GPU local ou à une VM distante (ex. Tesla `T4` `sm_75` sous `Colab/`), `make -C engines/cuda remote-build` recompile en parallèle (`-j$(nproc)`) avec `-arch=native`.
- **Compilation hôte et GPU couplée** : `src/main.cu` est compilé côté hôte en C++ par `g++ -x c++ -std=c++20 -O3 -march=x86-64-v3 -mno-avx512f -pthread -Wall -Wextra -Werror`, tandis que [`src/cuda_leaf_15smooth.cu`](../engines/cuda/src/cuda_leaf_15smooth.cu) est compilé par `nvcc -std=c++20 -O3 --cudart static --threads 0 -Werror all-warnings -Xcompiler -Wall,-Wextra,-Werror`.
- **Garde `0` spill PTX (`check-ptxas-spill`)** : compile `src/cuda_leaf_15smooth.cu` avec `--ptxas-options=-v` sur les 5 architectures (`sm_80`, `sm_86`, `sm_89`, `sm_90`, `sm_120`) et vérifie par script Python que les **12 kernels chauds** (`60` instanciations template par architecture, soit **`300` instanciations** au total) affichent `0` octet de cadre de pile (`0 bytes stack frame`), `0 bytes spill stores` et `0 bytes spill loads`.
- **Cibles de qualification** : `test-host` (hôte `ASan`/`UBSan` sans GPU), `test-device` (GPU réel via `-arch=native`), `test` (`test-host` + `test-device`), `test-sanitizer` (`compute-sanitizer` `memcheck`/`racecheck`/`initcheck`), `coverage-host` (`gcov` strictement `> 90,0 %` avec purge automatique) et `clean`.

## Vérificateur WebAssembly hors-ligne (`cmd/titancert-wasm` & `web/verifier/`)

Le paquet `cmd/titancert-wasm` isole sa logique pure dans [`verifier.go`](../cmd/titancert-wasm/verifier.go) (sans contrainte de build, testé sous `-race` et linté sous Windows et Linux) des points d'entrée [`main_wasm.go`](../cmd/titancert-wasm/main_wasm.go) (`//go:build js && wasm`) et [`main_stub.go`](../cmd/titancert-wasm/main_stub.go) (`//go:build !(js && wasm)`), préservant sur tous les OS la bijection du graphe de dépendances Go à **`11` paquets / `13` arêtes internes / `4` feuilles pures** (voir [`ARCH.md`](ARCH.md)).

Le portail statique de `web/verifier/` ([`index.html`](../web/verifier/index.html), `styles.css`, `theme-init.js`, `verifier.d.ts`, `verifier.js`) est écrit en ES2022 pur annoté `// @ts-check` (`0` `package.json` dans `GPU/`, `0` empaqueteur JS, `0` CDN). Les harnais [`scripts/test-wasm-verifier.sh`](../../scripts/test-wasm-verifier.sh) et [`scripts/test-wasm-verifier.ps1`](../../scripts/test-wasm-verifier.ps1) à la racine du monorepo compilent `build/verifier/`, vérifient l'absence de `package.json` dans `GPU/`, exécutent `tsc --noEmit` et lancent la suite Playwright hors-ligne (`5/5`).

## Injection de version, analyse statique et épinglage des outils

- **Injection `-ldflags`** : `github.com/agbruneau/Fib/GPU/internal/cli.Version` (défaut `0.2.0-m2`) et `Commit` (défaut `unknown`) sont injectés à l'édition de liens depuis `git describe` / `git rev-parse --short HEAD` dans [`Makefile`](../Makefile), [`scripts/check.sh`](../scripts/check.sh) et [`scripts/check.ps1`](../scripts/check.ps1), puis exposés par `fibtitan version` et `fibtitan doctor --json`.
- **Analyse statique** : [`.golangci.yml`](../.golangci.yml) (`version: "2"`) active `21` linters (`govet`, `errcheck`, `staticcheck`, `revive`, `gocyclo`, `gocognit`, `funlen`, `gocritic`, `gosec`, `nolintlint`, etc.) ainsi que le formateur `gofmt`, avec une seule exclusion ciblée `gosec` `G115` sur les codecs bornés `internal/(fibc|oracle)/`.
- **Épinglage synchronisé** : [`scripts/tools.env`](../scripts/tools.env) épingle `github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0` et `golang.org/x/vuln/cmd/govulncheck@v1.7.0` en synchronisation stricte à 4 voies avec `CPU/`, `Colab/` et `Cockpit/`, vérifiée par [`scripts/check.sh`](../../scripts/check.sh) et [`scripts/check.ps1`](../../scripts/check.ps1) à la racine du monorepo. Pour la stratégie de test complète, voir [`TESTING.md`](TESTING.md).
