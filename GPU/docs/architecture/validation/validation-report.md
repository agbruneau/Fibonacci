# Rapport de validation architecturale — FibTitan (`GPU/`)

**Module** : `FibTitan` (`github.com/agbruneau/Fib/GPU`)

Ce document consigne la bijection exacte du graphe de dépendances Go et les portes de vérification automatisées exécutées à chaque cycle de test.

## Bijection des couches et orientation du DAG (`11 / 13 / 4`)

Le module Go contient exactement **11 paquets**, **13 arêtes d'import internes directes** (`13 direct internal imports`) et **4 feuilles pures** sous `internal/`, verrouillés par [`internal/arch_test.go`](../../../internal/arch_test.go) (`TestArchitectureLayering` + `6` témoins négatifs dans `TestArchitectureLayeringRejectsViolations`) :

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
| `internal` | *(aucun — paquet de test `internal_test`)* | Portes `arch_test.go` et `invariants_test.go` (`0` arête) |
| `contracts` | *(aucun — paquet de test boîte noire)* | Contrats CLI/M1/M2 et `12` vecteurs dorés (`0` arête) |

### Commandes de re-vérification directe

```bash
go list -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' github.com/agbruneau/Fib/GPU/...
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'
```

Sous Linux/WSL2, `./scripts/check.sh` complète cette validation Go par les portes natives C++20 (`ASan/UBSan`, `TSan`, `gcov > 90,0 %`, `0 zmm`, `readelf -d`) et CUDA (`check-ptxas-spill` `0` spill sur `sm_80..sm_120`, `coverage-host > 90,0 %`, `test-device`).
