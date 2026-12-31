# Stratégie de test et de qualification — FibTitan (`GPU/`)

## Vue d'ensemble

`FibTitan` applique une stratégie de vérification déterministe à six couches, exécutée localement sans appel cloud (**`0 CU`**) et sans aucune dépendance réseau :

1. **Tests unitaires et d'intégration Go sous `-race`** (`go test -p=1 -race -shuffle=on -count=1`).
2. **Vecteurs dorés binaires figés** (`12` étalons : `6 .fibc` + `6 .lucc` dans `contracts/`).
3. **Fuzzing natif Go (`3` cibles `testing.F`)** sur le décodage `"FIBC"` v1, `FormatScientific61` et l'arbre de Merkle RFC 6962 dans `internal/fibc/`.
4. **Portes architecturales et AST** (`internal/arch_test.go` `11/13/4`, `internal/invariants_test.go` `14` gardes + témoins négatifs en mémoire selon la discipline `PROTO-04`, et `scripts/verify_docs.go` `7/7` à la racine du monorepo).
5. **Qualification native C++20 et CUDA** (C++20 : `ASan`/`UBSan` `50/50`, `TSan` `9/9`, `gcov > 90,0 %` ; CUDA : hôte `ASan`/`UBSan` `3/3`, `gcov > 90,0 %`, `0` spill PTX `300/300`, GPU `test-device` `3/3` + `--full-leaf`, `compute-sanitizer` `memcheck`/`racecheck`/`initcheck` `0` erreur ; contrats E2E des jalons `M0` à `M2`).
6. **Validation hors-ligne du vérificateur WebAssembly et interopérabilité inter-moteurs** (`tsc --noEmit --checkJs` + Playwright E2E `5/5` à `0` requête externe, plus `scripts/test-interop.{sh,ps1}` à la racine du monorepo entre `CPU/` et `GPU/`).

## Commandes de référence rapide (`0 CU`)

### Depuis `GPU/` (Linux / WSL2)

```bash
# Porte complète POSIX/WSL2 (Go -race + C++20 ASan/TSan/gcov + CUDA host/spill/device + lint + govulncheck)
bash scripts/check.sh

# Validation ciblée des workers natifs et sanitizers GPU
make -C engines/cpu test test-tsan coverage
make -C engines/cuda check-ptxas-spill test test-sanitizer coverage-host
./build/test_cuda_leaf_device --full-leaf   # Validation complète feuille 1,50 GiB (VRAM <= 12,5 GiB, VmHWM <= 8 GiB)

# Fuzzing Go (3 cibles testing.F dans internal/fibc)
go test -fuzz=FuzzValidateFIBCFrame -fuzztime=30s ./internal/fibc
go test -fuzz=FuzzFormatScientific61 -fuzztime=30s ./internal/fibc
go test -fuzz=FuzzMerkleBuilderAndProof -fuzztime=30s ./internal/fibc
```

### Depuis `GPU\` (Windows 11 PowerShell 5.1)

```powershell
# Porte Go -race + go vet multi-OS (GOOS=linux) + 12 vecteurs dorés + invariants + lint + govulncheck
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1

# Fuzzing Go
go test -fuzz=FuzzValidateFIBCFrame -fuzztime=30s ./internal/fibc
go test -fuzz=FuzzFormatScientific61 -fuzztime=30s ./internal/fibc
go test -fuzz=FuzzMerkleBuilderAndProof -fuzztime=30s ./internal/fibc
```

### Depuis la racine du monorepo (`Fibonacci/`)

```bash
# Harnais complet du vérificateur WebAssembly hors-ligne (build-wasm + tsc --checkJs + Playwright 5/5)
bash scripts/test-wasm-verifier.sh

# Interopérabilité croisée CPU (fibcalc) <-> GPU (fibtitan) : FIBC v1, LUCC v1, pair, sci, TitanCert v1.1/v1.2, PROTO-04
bash scripts/test-interop.sh

# Garde doc<->code AST (7/7) et invariants unifiés + témoins négatifs
go run scripts/verify_docs.go && go run scripts/verify_docs.go --self-test
go run scripts/verify_invariants.go --module gpu && go run scripts/verify_invariants.go --module gpu --self-test
```

```powershell
# Équivalents Windows PowerShell 5.1 (sans opérateur &&)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-interop.ps1
go run scripts\verify_docs.go; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go run scripts\verify_docs.go --self-test; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

## Planchers de couverture bloquants (`ENF-11`, `D-10`)

Les portes [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh), [`engines/cpu/Makefile`](../engines/cpu/Makefile) et [`engines/cuda/Makefile`](../engines/cuda/Makefile) imposent des planchers bloquants sans exclusion artificielle et purgent systématiquement les profils temporaires (`coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`) en bloc `finally` ou `trap EXIT` (politique zéro résidu `D-08`) :

| Périmètre | Plancher bloquant | Mesure `[MESURÉ]` | Commit vérifié |
|---|---:|---:|---|
| **Go global (`./...`, `-covermode=atomic`)** | **`> 90,0 %` strict** (`90,0 %` échoue) | **`93,5 %`** (Windows) / **`93,7 %`** (WSL2) | `0f03fba` |
| **Feuille critique `internal/fibc`** | **`>= 95,0 %`** | **`95,9 %`** | `0f03fba` |
| **Feuille critique `internal/oracle`** | **`>= 95,0 %`** | **`95,4 %`** | `0f03fba` |
| **Noyau C++20 (`engines/common/*.hpp` + `engines/cpu/src/main.cpp`)** | **`> 90,0 %` strict** (`>= 10` fichiers requis) | **`93,60 %`** (`8 298 / 8 865` lignes) | `ae15c68` · `fc580e9` |
| **Hôte CUDA (`cuda_leaf_15smooth.cuh` + `cuda_worker_host.hpp`)** | **`> 90,0 %` strict** | **`91,48 %`** | `ae15c68` · `fc580e9` |

## Vecteurs dorés binaires (`12` étalons dans `contracts/`)

Vérifiés à la fois par `GoldenVectorsAligned` (taille exacte `24 + 8*L` et empreinte SHA-256 figée dans [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go) à la racine du monorepo) et par exécution réelle du binaire compilé `fibtitan verify -q` lors de l'étape 4 de `scripts/check.{sh,ps1}` :

- **Fibonacci (`"FIBC"` v1)** : `contracts/fib_{0,1,2,10,93,94}.fibc` (`fib_0.fibc` = `24 o`, `Bitlen = 0` ; `fib_93.fibc` → `fib_94.fibc` teste la transition exacte `1 → 2` limbes à la frontière $\mathcal{R}_0 \to \mathcal{R}_1$).
- **Lucas (`"LUCC"` v1)** : `contracts/lucas_{0,1,2,10,92,93}.lucc` (`lucas_0.lucc` = `32 o`, `L(0) = 2`, `Bitlen = 2` ; `lucas_92.lucc` → `lucas_93.lucc` teste la frontière `64 → 65` bits propre à la suite de Lucas).

## Cibles de fuzzing (`3` cibles `testing.F`)

| Cible `Fuzz*` | Fichier | Propriétés vérifiées |
|---|---|---|
| `FuzzValidateFIBCFrame` | [`internal/fibc/fuzz_test.go`](../internal/fibc/fuzz_test.go) | Décodage de flux `"FIBC"` v1 arbitraires, cohérence `InspectSingleFrame` ↔ `InspectFrameStream`, taille exacte `FrameByteSize` et `BoundarySHA256` |
| `FuzzFormatScientific61` | [`internal/fibc/fuzz_test.go`](../internal/fibc/fuzz_test.go) | Invariants grammaticaux IEEE 754 *half-to-even* et absence de panique de `Bitlen = 0` jusqu'à `MaxBitlen = 2^61` (`P = 1..34`) |
| `FuzzMerkleBuilderAndProof` | [`internal/fibc/merkle_test.go`](../internal/fibc/merkle_test.go) | Invariance de la racine Merkle RFC 6962 au morcellement arbitraire des écritures (`Write`) et validité des preuves d'inclusion (`buildMerkleProofUnchecked` / `verifyMerkleInclusionUnchecked`, noyaux internes de `BuildMerkleProofFromReader` / `VerifyMerkleInclusion`) |

Le format `"LUCC"` v1 et les flux bi-trames `pair` sont couverts en complément par les tests unitaires et témoins négatifs de [`internal/fibc/lucc_test.go`](../internal/fibc/lucc_test.go) (`TestLUCCGoldenVectorsAndStreaming`, `TestLUCCNegativeGuardsPROTO04`), par [`contracts/cli_contract_test.go`](../contracts/cli_contract_test.go) et par la suite d'interopérabilité à la racine du monorepo [`scripts/test-interop.sh`](../../scripts/test-interop.sh) / [`scripts/test-interop.ps1`](../../scripts/test-interop.ps1).

## Contrats E2E multi-régimes (`contracts/`)

- [`contracts/cli_contract_test.go`](../contracts/cli_contract_test.go) : `7` étalons Fibonacci (`0..1M`), `7` étalons Lucas (`0..1M`) + `pair` bi-trame `TitanCert v1.2`, codes de sortie normalisés (`ARC-07` : `0`/`2`/`3`/`4`/`5`), latence CLI $\mathcal{R}_0$, statuts honnêtes `CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END`, purge `0 o` résiduel (`D-08`) sur succès/erreur/timeout/signal, `list` + contrôle `stderr` fermé, et `fibtitan campaign` (`--dry-run` + `F(1M)`).
- [`contracts/m1_parity_test.go`](../contracts/m1_parity_test.go) : parité bit à bit entre `inproc` ($\mathcal{R}_0/\mathcal{R}_1$), `fibtitan-cpu` ($\mathcal{R}_2$) et `fibtitan-cuda` ($\mathcal{R}_2$) sur les `7` étalons Fibonacci (`0..1M`, Ed25519 + Merkle `16M`), sur `1M..1B` (`P = 7, 34`) et sur `list` (`Milestone DAG`).
- [`contracts/m2_ooc_test.go`](../contracts/m2_ooc_test.go) : `doctor --json` (`io_backend_mode`), exécution déterministe Out-of-Core $\mathcal{R}_3$ (`--leaf-limbs 64` et `1024`, `--compact off|sb2|sb3`, CPU vs CUDA), auto-purge/conservation/reprise de checkpoints signés (`--checkpoint-dir`, `--keep-checkpoints`, `--resume`, rejets `exit 3` sur altération ou lien symbolique `O_NOFOLLOW`), `--timeout` (`exit 5`), `SIGTERM` et contrôle `0 o` résiduel (`D-08`).

## Qualification native C++20, CUDA et WASM

- **Noyau C++20 ([`engines/cpu/tests/test_titan_m1_m2.cpp`](../engines/cpu/tests/test_titan_m1_m2.cpp))** : **`50/50`** tests sous `ASan` + `UBSan` (`detect_leaks=1`), **`9/9`** tests concurrents sous `TSan` (`t1_2` [4], `t1_5` [3], `test_slab_direct_pread_pool_o_direct_and_tsan` [1], `test_parallel_fastmod_merkle_and_toom_perf_parity` [1]), incluant Lucas/`pair` en $\mathcal{R}_2$, `DAG`, $\mathcal{R}_3$ OOC et IPC JSONL v4 (`j6_lucas`).
- **Worker CUDA ([`test_cuda_leaf_host.cpp`](../engines/cuda/tests/test_cuda_leaf_host.cpp), [`test_cuda_leaf_device.cu`](../engines/cuda/tests/test_cuda_leaf_device.cu))** : **`3/3`** tests hôte `ASan`/`UBSan` (calibration VRAM de feuille GPU `D-02`, pool 3 flux, boucle JSONL v4 avec OOM, `lucas` et `pair`), **`3/3`** tests GPU par défaut + test opt-in `--full-leaf` (`1,50 GiB`), `compute-sanitizer` (`memcheck` complet, `racecheck --quick`, `initcheck --quick`) à `0` erreur et garde `check-ptxas-spill` (`300/300` à `0` spill).
- **Vérificateur WASM ([`scripts/wasm-verifier-e2e/verifier.spec.mjs`](../../scripts/wasm-verifier-e2e/verifier.spec.mjs), racine)** : `GOOS=js GOARCH=wasm go vet`, `0` `package.json` dans `GPU/`, `tsc --noEmit --checkJs` (`0` erreur) et **`5/5`** scénarios Playwright hors-ligne (boot/CSP/thèmes, streaming `fib_94.fibc`/`lucas_93.lucc`/`pair_100k.fibc`, `TitanCert v1.1/v1.2` + Ed25519, `CompareCerts`, rejets de témoins négatifs `PROTO-04`), avec contrôle `0` requête hors loopback, `0` cookie, `0` erreur console et `0` style inline.

## Portes d'architecture, invariants et témoins négatifs (`PROTO-04`)

Toute garde mécanique est accompagnée de **témoins négatifs obligatoires (`PROTO-04`)** prouvant qu'elle rejette effectivement une violation construite (faux positifs impossibles) :

- **`TestArchitectureLayering` ([`internal/arch_test.go`](../internal/arch_test.go))** : valide par `go list` la bijection exacte **`11` paquets / `13` arêtes internes / `4` feuilles pures** ; `TestArchitectureLayeringRejectsViolations` exécute `6` sous-tests (`1` graphe valide de contrôle + **`5` témoins négatifs** : arête non déclarée, arête morte, paquet non classifié, paquet manquant, cycle).
- **Gardes natives et interopérabilité** : rejet simulé de `libaio.so.1`/`liburing.so.2` avant `readelf -d`, rejet de `90,0 %` par la porte `> 90,0 %` dans les `Makefile` CPU/CUDA, rejet `exit 3` sur altération 1 bit / confusion d'en-tête `FIBC`↔`LUCC` / comparaison croisée `fib` vs `lucas` dans `scripts/test-interop.{sh,ps1}` (racine), et `7/7` auto-tests en mémoire dans [`scripts/verify_docs.go`](../../scripts/verify_docs.go) (racine, `--self-test`).
- **`TestRepoInvariants` ([`internal/invariants_test.go`](../internal/invariants_test.go) → [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go) racine, `--module gpu`)** : vérifie **14 invariants** accompagnés chacun de témoins négatifs en mémoire (`TestInvariantCheckersRejectViolations` → `--self-test`, zéro écriture disque) :
  1. `EncodingAndLF` : UTF-8 valide sans BOM et fins de ligne LF (`\n`) strictes ;
  2. `PowerShell51Rules` : ASCII 7 bits pur, UTF-8 sans BOM/LF, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, `InvariantCulture`, zéro `&&`/`||`/`$IsWindows`/`-coverprofile=`/`Set-Content -Encoding UTF8` ;
  3. `ZeroThirdPartyDeps` : `go.mod` limité strictement à `module github.com/agbruneau/Fib/GPU` et `go 1.26.1` (rejet de `require`, `replace`, `exclude`, `retract`, `toolchain`, `tool`), et absence de `go.sum` ;
  4. `NoUnsafeImports` : `0` import `"unsafe"` hors [`internal/sysinfo/probe_windows.go`](../internal/sysinfo/probe_windows.go) (`//go:build windows`), restreint aux 3 procédures `kernel32.dll` en liste blanche sans arithmétique de pointeurs ;
  5. `NoGoRunInContracts` : les tests de `contracts/` exécutent le binaire compilé `FIBTITAN_BIN`, jamais `go run` ;
  6. `NoUnjustifiedNolint` : interdiction absolue (`0` directive `nolint` ou `nosec`, même justifiée) dans Go/scripts/configs, zéro `#pragma ... diagnostic ignored` dans C++/CUDA et zéro commentaire-alibi ;
  7. `NoShellInjection` : exécution directe sans shell (règle `SEC-EXEC-01`), liste blanche AST (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`), interdiction des shells, de `os.StartProcess`, `syscall.{Exec,ForkExec,StartProcess}` et des littéraux ou affectations directes `exec.Cmd{}` / `*.Path` ;
  8. `ZeroCULocalPaths` : `0` référence Colab, `--target hybrid` ou `--tpu` dans le code Go de production, les scripts et les `Makefile` ;
  9. `NoNeighborInternalImports` : `0` import vers `CPU/`, `Colab/`, `Cockpit/` ou l'ancien chemin `Fibonacci/` ;
  10. `MarkdownLinksValid` : `0` lien relatif ou ancre de ligne `#L` brisés dans tous les fichiers `*.md` de `GPU/` ;
  11. `GoldenVectorsAligned` : intégrité SHA-256 et taille exacte des `12` vecteurs `contracts/*.{fibc,lucc}` ;
  12. `NoBase10Residuals` : absence de résidus historiques de conversion décimale FLINT/GMP (`flint/radix.h`, `--export-dec`, `fib_export_decimal_file`, `mod10e18`, `top18_digits`, `CrossCheckLastDigits18`, `parseDecimalBigInt`, `mpz_get_str`, `fmpz_get_str`) dans Go, C/C++, CUDA, scripts, JSON et `Makefile` ;
  13. `CoverageGateAndHygieneRules` : `.golangci.yml` en `version: "2"`, entrées `.gitignore` (`*.key`, `*.pem`, `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`), présence des planchers `> 90,0 %` / `>= 95,0 %` (`internal/fibc`, `internal/oracle`), `GOTOOLCHAIN=local`, `-covermode=atomic` et nettoyage `trap EXIT` / `try-finally` dans `scripts/check.{sh,ps1}` ;
  14. `SkillsHygiene` : absence de `.agents/skills.json` à la racine du monorepo et validité du frontmatter YAML (`name`, `description`, UTF-8 sans BOM, LF) de tout `SKILL.md` présent sous `GPU/.agents/skills/`.
