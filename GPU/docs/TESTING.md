# Stratégie de test et de qualification — FibTitan (`GPU/`)

## Vue d'ensemble

`FibTitan` applique une stratégie de vérification déterministe à six couches, exécutée à **`0 CU`** sans aucune dépendance réseau :

1. **Tests unitaires et d'intégration Go sous `-race`** (`go test -p=1 -race -shuffle=on -count=1`).
2. **Vecteurs dorés binaires figés** (`12` étalons : `6 .fibc` + `6 .lucc` dans `contracts/`).
3. **Fuzzing natif Go (`3` cibles `Fuzz*`)** sur les trames `"FIBC"`/`"LUCC"` v1 et `FormatScientific61`.
4. **Portes architecturales et AST** (`internal/arch_test.go` `11/13/4` et `internal/invariants_test.go` `14` gardes + témoins négatifs `PROTO-04`).
5. **Qualification native C++20 et CUDA** (ASan/UBSan `50/50`, TSan `9/9`, `gcov > 90,0 %`, `0` spill PTX `300/300`, `compute-sanitizer` `memcheck`/`racecheck`/`initcheck` `0` erreur, contrats E2E `M0`–`M2`).
6. **Validation hors-ligne du vérificateur WebAssembly** (`tsc --noEmit --checkJs` + Playwright E2E `5/5`, `0` requête externe).

## Commandes de référence rapide (`0 CU`)

```bash
# Linux / WSL2 — porte complète (Go -race + C++20 ASan/TSan/gcov + CUDA host/spill/device + lint + govulncheck)
bash scripts/check.sh

# Validation ciblée des workers natifs et sanitizers GPU
make -C engines/cpu test test-tsan coverage
make -C engines/cuda check-ptxas-spill test test-sanitizer coverage-host

# Harnais complet du vérificateur WebAssembly hors-ligne (depuis la racine du monorepo)
bash ../scripts/test-wasm-verifier.sh
```

```powershell
# Windows 11 PowerShell 5.1 — porte Go -race + vet cross-OS + 12 vecteurs dorés + invariants + lint + govulncheck
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1

# Fuzzing Go (depuis GPU\)
go test -fuzz=FuzzValidateFIBCFrame -fuzztime=30s ./internal/fibc
go test -fuzz=FuzzValidateLUCCFrame -fuzztime=30s ./internal/fibc
go test -fuzz=FuzzFormatScientific61 -fuzztime=30s ./internal/fibc
```

## Planchers de couverture bloquants (`ENF-11`, `D-10`)

Les portes [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh), [`engines/cpu/Makefile`](../engines/cpu/Makefile) et [`engines/cuda/Makefile`](../engines/cuda/Makefile) imposent des seuils bloquants stricts et purgent systématiquement tous les profils temporaires (`coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`) en bloc `finally` / `trap EXIT` :

| Périmètre | Plancher bloquant | Mesure vérifiée (`0f03fba`) |
|---|---:|---:|
| **Go global (`./...`, `-covermode=atomic`)** | **`> 90,0 %` strict** (`90,0 %` échoue) | **`93,5 %`** (Windows) / **`93,7 %`** (WSL2) |
| **Feuille critique `internal/fibc`** | **`>= 95,0 %`** | **`95,9 %`** |
| **Feuille critique `internal/oracle`** | **`>= 95,0 %`** | **`95,4 %`** |
| **Noyau C++20 (`engines/common/*.hpp` + `engines/cpu/src/main.cpp`)** | **`> 90,0 %` strict** (`>= 10` fichiers requis) | **`93,60 %`** (`8 298 / 8 865` lignes) |
| **Hôte CUDA (`cuda_leaf_15smooth.cuh` + `cuda_worker_host.hpp`)** | **`> 90,0 %` strict** | **`91,48 %`** |

## Vecteurs dorés binaires (`12` étalons dans `contracts/`)

Vérifiés à la fois par `GoldenVectorsAligned` (taille exacte `24 + 8*L` et empreinte SHA-256 figée dans `scripts/verify_invariants.go`) et par exécution réelle du binaire compilé `fibtitan verify -q` lors de l'étape 4 des portes qualité :

- **Fibonacci (`"FIBC"` v1)** : `contracts/fib_{0,1,2,10,93,94}.fibc` (`fib_0.fibc` = `24 o`, `Bitlen = 0` ; `fib_93.fibc` → `fib_94.fibc` teste la transition exacte `1 → 2` limbes à la frontière $\mathcal{R}_0 \to \mathcal{R}_1$).
- **Lucas (`"LUCC"` v1)** : `contracts/lucas_{0,1,2,10,92,93}.lucc` (`lucas_0.lucc` = `32 o`, `L(0) = 2`, `Bitlen = 2` ; `lucas_92.lucc` → `lucas_93.lucc` teste la frontière `64 → 65` bits propre à Lucas).

## Cibles de fuzzing (`3` cibles `testing.F`)

| Cible `Fuzz*` | Fichier | Propriétés vérifiées |
|---|---|---|
| `FuzzValidateFIBCFrame` | [`internal/fibc/fuzz_test.go`](../internal/fibc/fuzz_test.go) | Décodage de flux `"FIBC"` v1 arbitraires, cohérence `InspectSingleFrame` ↔ `InspectFrameStream`, taille exacte et `BoundarySHA256` |
| `FuzzValidateLUCCFrame` | [`internal/fibc/lucc_test.go`](../internal/fibc/lucc_test.go) | Décodage `"LUCC"` v1 (rejet `Bitlen == 0`) et flux bi-trame `pair` (`InspectMixedFrameStream`) |
| `FuzzFormatScientific61` | [`internal/fibc/fuzz_test.go`](../internal/fibc/fuzz_test.go) | Invariants grammaticaux IEEE 754 *half-to-even* et absence de panique de `Bitlen = 0` jusqu'à `MaxBitlen = 2^61` (`P = 1..34`) |

## Contrats E2E multi-régimes (`contracts/`)

- [`contracts/cli_contract_test.go`](../contracts/cli_contract_test.go) : codes de sortie `ARC-07` (`0/2/3/4/5`), schémas `--json`, statuts honnêtes `CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END`, Ed25519 opt-in et `fibtitan campaign --dry-run`.
- [`contracts/m1_parity_test.go`](../contracts/m1_parity_test.go) : parité bit à bit entre `inproc` ($\mathcal{R}_0/\mathcal{R}_1$), `fibtitan-cpu` ($\mathcal{R}_2$) et `fibtitan-cuda` ($\mathcal{R}_2$) sur `fib`, `lucas`, `pair` et `list` (Milestone DAG).
- [`contracts/m2_ooc_test.go`](../contracts/m2_ooc_test.go) : exécution déterministe Out-of-Core $\mathcal{R}_3$ (`--leaf-limbs 64`, `--compact off|sb2|sb3`), interruption/reprise par checkpoint (`--checkpoint-dir` / `--resume`), gestion de `SIGTERM` et contrôle `0 o` résiduel (`D-08`).

## Portes d'architecture et d'invariants (`internal/`)

- **`TestArchitectureLayering` ([`internal/arch_test.go`](../internal/arch_test.go))** : valide par `go list` la bijection exacte **`11` paquets / `13` arêtes / `4` feuilles pures** + `6` sous-tests négatifs (`TestArchitectureLayeringRejectsViolations` : arête non déclarée, arête morte, paquet inconnu, paquet manquant, cycle).
- **`TestRepoInvariants` ([`internal/invariants_test.go`](../internal/invariants_test.go) → `../../scripts/verify_invariants.go --module gpu`)** : vérifie **14 invariants** accompagnés chacun d'un témoin négatif en mémoire (`TestInvariantCheckersRejectViolations`) :
  1. `EncodingAndLF` (UTF-8 sans BOM + LF `\n` strict) ;
  2. `PowerShell51Rules` (ASCII 7 bits pur, `Set-StrictMode -Version Latest`, `InvariantCulture`, zéro `&&`/`||`/`$IsWindows`/`-coverprofile=`) ;
  3. `ZeroThirdPartyDeps` (`go 1.26.1`, zéro `require`, absence de `go.sum`) ;
  4. `NoUnsafeImports` (`0` `unsafe` hors `internal/sysinfo/probe_windows.go` limité aux 3 appels `kernel32.dll`) ;
  5. `NoGoRunInContracts` (les tests `contracts/` exécutent le binaire compilé `FIBTITAN_BIN`, jamais `go run`) ;
  6. `NoUnjustifiedNolint` (`0` suppression de lint non justifiée ni `#pragma GCC diagnostic ignored` ni commentaire-alibi Go/C++/CUDA) ;
  7. `NoShellInjection` (`SEC-EXEC-01` : liste blanche AST `fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`, zéro shell) ;
  8. `ZeroCULocalPaths` (`0` référence Colab/TPU dans les chemins locaux Go et scripts) ;
  9. `NoNeighborInternalImports` (`0` import vers `CPU/`, `Colab/` ou `Cockpit/`) ;
  10. `MarkdownLinksValid` (`0` lien relatif ou ancre `#L` brisés dans tous les fichiers `*.md` de `GPU/`) ;
  11. `GoldenVectorsAligned` (intégrité SHA-256 et tailles des 12 vecteurs `contracts/*.{fibc,lucc}`) ;
  12. `NoBase10Residuals` (`0` `.Text(10)` / conversion décimale sur les grands entiers Go/C++/CUDA) ;
  13. `CoverageGateAndHygieneRules` (présence des gardes `> 90,0 %` / `>= 95,0 %` et du nettoyage `trap EXIT` / `finally`) ;
  14. `SkillsHygiene` (absence de `.agents/skills.json` interdit).
