# Rapport de validation architecturale — FibTitan (`GPU/`)

**Module** : `FibTitan` (`github.com/agbruneau/Fib/GPU`)

Ce document consigne la bijection exacte du graphe de dépendances Go et les portes de vérification automatisées (Go, AST, C++20, CUDA, WebAssembly et documentation) exécutées sur le dépôt.

## Bijection des couches et orientation du DAG (`11 / 13 / 4`)

Le module Go contient exactement **11 paquets**, **13 arêtes d'import internes directes** (`13 direct internal imports`) et **4 feuilles pures** sous `internal/`, verrouillés par [`internal/arch_test.go`](../../../internal/arch_test.go) (`TestArchitectureLayering` et `TestArchitectureLayeringRejectsViolations` : `6` sous-tests = `1` graphe de référence positif `ValidGraphPasses` + `5` témoins négatifs `UndeclaredEdgeRejected`, `DeadDeclaredEdgeRejected`, `UnclassifiedPackageRejected`, `MissingDeclaredPackageRejected`, `CycleRejected`) :

| Paquet Go | Imports internes directs autorisés | Rôle architectural |
|---|---|---|
| `cmd/fibtitan` | `internal/cli` | Exécutable CLI principal (`1` arête) |
| `cmd/titancert-wasm` | `internal/fibc`, `internal/oracle` | Vérificateur public WebAssembly `0-dep` (`2` arêtes) |
| `internal/cli` | `internal/dag`, `internal/fastpath`, `internal/fibc`, `internal/oracle`, `internal/protocol`, `internal/sysinfo` | Couche application et 8 sous-commandes (`6` arêtes) |
| `internal/fastpath` | `internal/fibc`, `internal/oracle` | Évaluation en processus $\mathcal{R}_0 / \mathcal{R}_1$ (`2` arêtes) |
| `internal/protocol` | `internal/fibc`, `internal/oracle` | Protocole IPC JSONL v4 `Commit-Then-Challenge` (`2` arêtes) |
| `internal/dag` | *(aucun — feuille pure)* | Planificateur `Milestone DAG` (`0` arête) |
| `internal/fibc` | *(aucun — feuille pure)* | Trames `"FIBC"`/`"LUCC"` v1, Merkle RFC 6962, `sci61` (`0` arête) |
| `internal/oracle` | *(aucun — feuille pure)* | Oracle Q128, Binet 832b, Sinclair-7, Pell, `TitanCert`, Ed25519 (`0` arête) |
| `internal/sysinfo` | *(aucun — feuille pure)* | Sonde matérielle, profils A/B, calibration VRAM et solveur Toom (`0` arête) |
| `internal` | *(aucun — paquet de test `internal_test`)* | Portes `arch_test.go` et `invariants_test.go` (`14` invariants AST + `--self-test`, `0` arête) |
| `contracts` | *(aucun — paquet de test boîte noire)* | Tests de contrat CLI et parité des jalons `M1`/`M2` (`Fibonacci`, `Lucas`, OOC) + `12` vecteurs dorés (`6` `.fibc` + `6` `.lucc`, `0` arête) |

## Portes de vérification automatisées (Go, C++20, CUDA, WASM et documentation)

### 1. Graphe Go, invariants AST (`14` règles) et cohérence documentaire

```bash
# Depuis GPU/
go list -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' github.com/agbruneau/Fib/GPU/...
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'

# Depuis la racine du monorepo
go run scripts/verify_invariants.go --module gpu
go run scripts/verify_invariants.go --module gpu --self-test
go run scripts/verify_docs.go
go run scripts/verify_docs.go --self-test
```

### 2. Porte Go locale (`scripts/check.sh` et `scripts/check.ps1` dans `GPU/`)

- Exécute `go build ./...`, vérifie le mono-module sans dépendance tierce (`go list -m all`, zéro `go.sum`), compile le binaire réel (`FIBTITAN_BIN`), exécute `go vet ./...` croisé Linux/Windows, `go test -p=1 -race -shuffle=on -count=1 -covermode=atomic ./...`, valide les `12` vecteurs dorés (`6` `.fibc` + `6` `.lucc`) via le binaire compilé, exécute `golangci-lint`, impose les planchers de couverture (`> 90,0 %` strict global, `>= 95,0 %` sur `internal/fibc` et `internal/oracle`) et lance `govulncheck`.

### 3. Portes natives C++20 (`engines/cpu/Makefile`)

- **Dans `./scripts/check.sh`** : `make -C engines/cpu test test-tsan coverage` (`ASan/UBSan` avec détection de fuites, `TSan` sur NTT/pool/`DirectPreadPoolEngine`, couverture `gcov` strictement `> 90,0 %` avec témoin négatif rejetant `90,0 %` via `90.0 > 90.0`).
- **À la compilation release (`make build-cpu`)** : contrôle `objdump -d` (`0` instruction AVX-512 `zmm` sur `x86_64`) et `readelf -d` (`0` bibliothèque dynamique interdite parmi `libgmp`, `libzstd`, `libcudart`, `libcufft`, `libcrypto`, `libssl`, `liburing`, `libaio`, avec témoins négatifs `PROTO-04` validant la détection).

### 4. Portes natives CUDA (`engines/cuda/Makefile`)

- **Dans `./scripts/check.sh`** : `make -C engines/cuda test-host coverage-host` (`ASan/UBSan`, couverture hôte strictement `> 90,0 %`), puis `make -C engines/cuda check-ptxas-spill` lorsque `nvcc` est installé (`0` octet de cadre de pile ou de spill registre sur les `12` kernels chauds à travers `sm_80..sm_120`), et `make -C engines/cuda test-device` lorsqu'un GPU NVIDIA est présent.
- **À la compilation release (`make build-cuda`)** : liaison `--cudart static`, contrôle `objdump -d` (`0 zmm`) et `readelf -d` (`0` bibliothèque dynamique interdite et témoin négatif `PROTO-04` validant la détection). Sur GPU, `make -C engines/cuda test-sanitizer` exécute en complément `compute-sanitizer` (`memcheck`, `racecheck`, `initcheck`).

### 5. Portes WebAssembly hors-ligne (`cmd/titancert-wasm` et `web/verifier/`)

- **Compilation** (`GPU/Makefile`) : `make build-wasm` (`GOOS=js GOARCH=wasm`, `-trimpath -buildvcs=false`, copie de `wasm_exec.js` et de `web/verifier/` dans `GPU/build/verifier/`).
- **Qualification E2E hors-ligne** (depuis la racine du monorepo) : `bash scripts/test-wasm-verifier.sh` (Linux/WSL2) ou `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1` (Windows) — exécute `GOOS=js GOARCH=wasm go vet ./cmd/titancert-wasm`, compile `titancert.wasm`, vérifie `0 package.json` sous `GPU/`, contrôle le typage statique `tsc --noEmit --checkJs` sur `GPU/web/verifier/` et lance la suite E2E Playwright hors-ligne (`0` requête réseau externe, `0` erreur console) sur de vrais artefacts générés par `fibcalc` et `fibtitan`.

---
[← Retour au hub d'architecture](../README.md) · Guides de référence : [`ARCH.md` §9](../../ARCH.md#9-vérification-et-portes-qualité) et [`TESTING.md`](../../TESTING.md).
