# Plan d'Implémentation — `FibTitan` (`PRD.md` v2.2)

| Métadonnée | Valeur normative |
|---|---|
| **Spécification de référence** | [`PRD.md`](PRD.md) (**v2.2**, `1 207` lignes, `2026-12-22`) |
| **Ancrage dépôt (Greenfield)** | `c:\Github\Fibonacci` · branche `main` · `HEAD` **`ddb418e`** (`FibTitan/` ne contient que [`PRD.md`](PRD.md) — implémentation 100 % greenfield prévenant dès l'écriture les `24/24` écarts `E-01`..`E-24`) |
| **Architecture retenue** | **Scénario A — Go `1.26` (`0-dep`) + C++20 + CUDA `sm_80..sm_120`** *(confirmé supérieur aux variantes Rust : stdlib Go `0-dep` sur `crypto/ed25519`+`sha256`+`json`+`big`+`go/ast`, partage header-only C++20/`nvcc`, `--remote-build` natif Colab `A100` `0` téléchargement, et conservation de l'artefact Atlas `analysis-fibtitan-go.html`)* |
| **Granularité TDD** | **`46` tâches TDD autonomes** : **`13` `M0`** (`T0.1`–`T0.13`) + **`11` `M1`** (`T1.1`–`T1.11`) + **`10` `M2`** (`T2.1`–`T2.10`) + **`12` `M3`** (`T3.1`–`T3.12`) |
| **Couverture `PRD.md` v2.2** | `14/14` `EF` · `11/11` `ENF` · `4/4` `SEC-CERT` · `10/10` `D` · `24/24` `E` (`E-17a`/`E-17b`) · `8/8` `R` · `7/7` étalons SHA-256 · `7/7` sous-commandes CLI · `5/5` codes `ARC-07` |
| **Garde-fous transversaux** | **`0 CU` local** (`SEC-CU-01`), **zéro empreinte disque persistante par défaut** (`D-08`, `<= 4 Kio`), **couverture bloquante strictement `> 90,0 %`** multi-couches (`ENF-11`, `D-10`, `>= 95,0 %` `internal/fibc` & `internal/oracle`), **hors-ligne strict** (`ENF-06`), **UTF-8 sans BOM + LF strict** (`HYG-01`) |
| **Référentiels monorepo** | [`../AGENTS.md`](../AGENTS.md) · [`../AuditCriteria.md`](../AuditCriteria.md) |

> **Méthodologie d'exécution (TDD strict) :** Chaque tâche `Tx.y` s'exécute selon la boucle stricte *test qui échoue* -> *vérification de l'échec attendu* -> *implémentation minimale conforme* -> *validation complète (tests `-race`/`ASan`/`UBSan`/`compute-sanitizer`, couverture `> 90,0 %`, lint)* -> *commit atomique*. Tous les fichiers greenfield à créer sont volontairement notés en code inline (`` `...` ``) ; seuls les fichiers déjà présents sur `HEAD` et les ancres internes sont liés en Markdown afin de satisfaire `MarkdownLinksValid` (`PRE-16`) dès `M0`.

## Table des matières

- [1. Contraintes Globales (`Global Constraints`) & Contrats Inter-Jalons Figés](#1-contraintes-globales-global-constraints--contrats-inter-jalons-figés)
  - [1.1 Contraintes Globales applicables à tout `FibTitan`](#11-contraintes-globales-applicables-à-tout-fibtitan)
  - [1.2 Contrats Partagés Figés (`M0` <-> `M1` / `M2` / `M3`)](#12-contrats-partagés-figés-m0---m1--m2--m3)
  - [1.3 Constantes Mathématiques et Vecteurs Étalons Figés (`7/7` SHA-256)](#13-constantes-mathématiques-et-vecteurs-étalons-figés-77-sha-256)
- [2. Jalon `M0` : Socle Go `1.26` Greenfield (`T0.1`–`T0.13`)](#2-jalon-m0--socle-go-126-greenfield-t01t013)
  - [2.1 Carte Complète des Fichiers `M0` & Responsabilités Uniques](#21-carte-complète-des-fichiers-m0--responsabilités-uniques)
  - [2.2 Tâches TDD Granulaires `M0` (`T0.1` à `T0.13`)](#22-tâches-tdd-granulaires-m0-t01-à-t013)
  - [2.3 `Review Focus` propre à `M0` (Classes de défaillances subtiles épinglées aux tests)](#23-review-focus-propre-à-m0-classes-de-défaillances-subtiles-épinglées-aux-tests)
  - [2.4 Critères d'Acceptation `M0` & Commandes de Validation Exactes](#24-critères-dacceptation-m0--commandes-de-validation-exactes)
- [3. Jalon `M1` : Noyau C++20, Workers CPU/CUDA `sm_120`, GPU-Garner & `TitanCert v1.1` (`T1.1`–`T1.11`)](#3-jalon-m1--noyau-c20-workers-cpucuda-sm_120-gpu-garner--titancert-v11-t11t111)
  - [3.1 Contexte Greenfield, Frontière `M1` / `M2` & Contraintes Normatives](#31-contexte-greenfield-frontière-m1--m2--contraintes-normatives)
  - [3.2 Carte Complète des Fichiers du Jalon `M1`](#32-carte-complète-des-fichiers-du-jalon-m1)
  - [3.3 Tâches TDD Granulaires `M1` (`T1.1` à `T1.11`)](#33-tâches-tdd-granulaires-m1-t11-à-t111)
  - [3.4 `Review Focus` — Risques Subtils Spécifiques à `M1`](#34-review-focus--risques-subtils-spécifiques-à-m1)
  - [3.5 Critères d'Acceptation `M1`, Traçabilité & Commandes de Validation](#35-critères-dacceptation-m1-traçabilité--commandes-de-validation)
- [4. Jalon `M2` : Moteur Out-of-Core R3 (`K2`), `SlabFile`/`io_uring`, `SB2x2`, `SHA-NI`, Checkpointing & Campagne (`T2.1`–`T2.10`)](#4-jalon-m2--moteur-out-of-core-r3-k2-slabfileio_uring-sb2x2-sha-ni-checkpointing--campagne-t21t210)
  - [4.1 Vue d'ensemble, Contexte Greenfield & Contraintes `M2`](#41-vue-densemble-contexte-greenfield--contraintes-m2)
  - [4.2 Carte Complète des Fichiers Créés et Étendus en `M2`](#42-carte-complète-des-fichiers-créés-et-étendus-en-m2)
  - [4.3 Tâches TDD Granulaires `M2` (`T2.1` à `T2.10`)](#43-tâches-tdd-granulaires-m2-t21-à-t210)
  - [4.4 `Review Focus` Propre à `M2` (Modes de Défaillance Subtils Épinglés aux Tests)](#44-review-focus-propre-à-m2-modes-de-défaillance-subtils-épinglés-aux-tests)
  - [4.5 Critères d'Acceptation & Commandes de Validation Exactes `M2`](#45-critères-dacceptation--commandes-de-validation-exactes-m2)
  - [4.6 Matrice Synthétique de Traçabilité `M2`](#46-matrice-synthétique-de-traçabilité-m2)
- [5. Jalon `M3` : Intégration Cockpit (`cockpit/`), Colab Opt-In (`fibtitan.go`), `tests/`, Atlas & `AGENTS.md` (`T3.1`–`T3.12`)](#5-jalon-m3--intégration-cockpit-cockpit-colab-opt-in-fibtitango-tests-atlas--agentsmd-t31t312)
  - [5.1 Carte Complète des Fichiers `M3` (Créés et Modifiés, Vérifiés sur `HEAD` `ddb418e`)](#51-carte-complète-des-fichiers-m3-créés-et-modifiés-vérifiés-sur-head-ddb418e)
  - [5.2 Tâches TDD Granulaires `M3` (`T3.1` à `T3.12`)](#52-tâches-tdd-granulaires-m3-t31-à-t312)
  - [5.3 `Review Focus` propre à `M3` (7 modes de défaillance subtils)](#53-review-focus-propre-à-m3-7-modes-de-défaillance-subtils)
  - [5.4 Critères d'Acceptation et Commandes de Validation Exactes `M3`](#54-critères-dacceptation-et-commandes-de-validation-exactes-m3)
- [6. Synthèse Consolidée `Review Focus` (Top 8) & Matrice Maîtresse de Traçabilité (`100 %` `PRD.md` v2.2)](#6-synthèse-consolidée-review-focus-top-8--matrice-maîtresse-de-traçabilité-100--prdmd-v22)
  - [6.1 Synthèse Consolidée `Review Focus` (Top 8 Modes de Défaillance Transversaux)](#61-synthèse-consolidée-review-focus-top-8-modes-de-défaillance-transversaux)
  - [6.2 Matrice Maîtresse de Traçabilité Complète (`PRD.md` v2.2 -> Tâches `T0.1`–`T3.12`)](#62-matrice-maîtresse-de-traçabilité-complète-prdmd-v22---tâches-t01t312)

---

## 1. Contraintes Globales (`Global Constraints`) & Contrats Inter-Jalons Figés

### 1.1 Contraintes Globales applicables à tout `FibTitan`

Les contraintes suivantes s'appliquent **de manière impérative et non négociable** à `M0` ainsi qu'aux jalons ultérieurs `M1`–`M3` :

| Domaine | Contrainte normative (`PRD.md` v2.2 & `AuditCriteria.md`) | Vérification mécanique |
|---|---|---|
| **Module & Toolchain Go** | `module github.com/agbruneau/Fibonacci/FibTitan`, directive normative **`go 1.26`** (`E-13`, `HYG-10`). | `checkGoMod` (`T0.13`), `ensure_go_toolchain` (`T0.12`). |
| **Zéro dépendance & zéro `unsafe`** | `0` directive `require`/`replace`/`exclude`/`retract`/`toolchain`/`tool` dans `go.mod`, **`0` fichier `go.sum`**, **`0` import `unsafe`** sur 100 % du code Linux/WSL2 et de tous les paquets métier/arithmétique/codec/protocole/CLI (seul confinement AST autorisé sous `//go:build windows` : `unsafe.Pointer`/`unsafe.Sizeof` strictement bornés aux 3 appels Win32 `kernel32.dll` exigés par `PRD.md` §6.1.3 dans `internal/sysinfo/probe_windows.go`, identique à `FibCPUGPU/internal/sysinfo/probe_windows.go`), `0` requête réseau hors-ligne (`ENF-06`, `ENF-07`, `HYG-08`). | `ZeroThirdPartyDeps`, `NoUnsafeImports`, `go list -m all` (`T0.12`, `T0.13`). |
| **Isolation boîte noire** | **`0` import interne inter-modules** vers `FibCPU`, `FibGPU`, `FibCPUGPU`, `FibPolyglotte`, `cockpit` ou `tests` (`ARC-01`, `AGENTS.md`). | `NoNeighborInternalImports` (`T0.13`). |
| **Bijection DAG Go** | Graphe verrouillé en bijection stricte : exactement **`10` paquets / `11` arêtes / `4` feuilles pures** (`internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`), zéro cycle (`ARC-02`, `PRD.md` §7.1). | `TestArchitectureLayering` (`T0.11`). |
| **Souveraineté `0 CU`** | **`local_cu_cost = 0`** immuable dans `FibTitan/` (`SEC-CU-01`, `ENF-08`). Bannissement AST de `--target hybrid`, `--target colab`, `--tpu`, et de toute référence Colab dans `FibTitan/`. | `ZeroCULocalPaths`, `NoColabTPU` (`T0.13`). |
| **Exécution directe zéro shell** | **`SEC-EXEC-01`** (`ENF-07`, `E-07`) : `0` shell (`sh`, `bash`, `cmd`, `cmd.exe`, `powershell`, `powershell.exe`, `pwsh`, `pwsh.exe`) ; liste blanche AST stricte (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`) couvrant `exec.Command`, `exec.CommandContext`, `exec.Cmd{}`, `cmd.Path = ...`, imports renommés `os/exec`, `*ast.BinaryExpr`, `os.StartProcess`, `syscall.Exec`. | `NoShellInjection` + tests négatifs `PROTO-04` (`T0.13`). |
| **Zéro empreinte disque persistante par défaut (`D-08`)** | Par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`), **`100 %` de l'espace disque temporaire** (`--spill-dir`, `.tmp`, `--checkpoint-dir` après succès) est libéré à la sortie (succès, erreur, `--timeout`, `SIGINT`/`SIGTERM`) : **`0 o` résiduel** de données de calcul ; seuls les statistiques et `TitanCert v1/v1.1 <= 4 Kio` subsistent (`EF-01`, `ENF-09`). `.fibc` (`--format bin -o`) et `--keep-checkpoints` sont strictement opt-in. Purge garantie des profils de couverture (`coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`) via `trap EXIT` / `try-finally`. | Tests purge `T0.9`/`T0.10`, `CoverageGateAndHygieneRules` (`T0.13`). |
| **Couverture bloquante `> 90,0 %` (`ENF-11`, `D-10`)** | Seuil bloquant **strictement `> 90,0 %`** (`<= 90,0 %` fait échouer la porte ; remplace l'ancien `>= 90 %`) au global sur `FibTitan/internal/...` et `cmd/fibtitan`, ET **`>= 95,0 %`** sur `internal/fibc` et `internal/oracle`, mesuré par `go test -race -shuffle=on -covermode=atomic -coverprofile <fichier>` (forme séparée sans `=` en PS 5.1, `HYG-02`). Zéro exclusion artificielle de fichier métier, assertions comportementales réelles obligatoires (`ENF-10`). | `scripts/check.sh`, `scripts/check.ps1` (`T0.12`), `CoverageGateAndHygieneRules` (`T0.13`). |
| **Codes de sortie `ARC-07` (`D-07`)** | `0` (`ExitOK`), `2` (`ExitUsage`), `3` (`ExitVerifyFail`), **`4` (`ExitRuntimeIO` : infra/ressource/E-S/worker/disque/RAM)**, **`5` (`ExitTimeout` : `--timeout`/signal OS)** (`ENF-08`, `E-17a`). | `cli_test.go` (`T0.9`), `cli_contract_test.go` (`T0.10`). |
| **Exactitude & zéro flottant** | `0` `float64`/`double` dans les limbes, `sci61` (`61` niveaux, `768` bits, `P ∈ [1, 34]`, défaut `7`, *half-to-even*) et `ExactBitlen` 128 bits (`bits.Mul64`, marge `30,79×` / `4,94` bits, `SEC-CERT-02`). Banque interactive stricte **`16..32`** premiers de 63 bits hors `42 ForbiddenPrimes` (`D-04`, `E-08`) + Sinclair-7. Portée honnête de `verify` sur `.cert.json` (`SEC-CERT-01`). | `fibc_test.go` (`T0.3`, `T0.4`), `oracle_test.go` (`T0.5`), `cli_contract_test.go` (`T0.10`). |
| **Hygiène, encodage & PS 5.1** | **UTF-8 sans BOM + LF strict** (`\n`, rejet `\r` seul et BOM UTF-16, `HYG-01`) ; `.ps1` **ASCII 7 bits pur**, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, ni `&&`/`||`/`$IsWindows`/`Set-Content -Encoding UTF8`/`-coverprofile=`, parsing `InvariantCulture` (`HYG-02`) ; zéro suppression de lint (`nolint`, `nosec`, `#pragma ... diagnostic ignored`) ni commentaire-alibi (`ENF-10`, `HYG-04`) ; zéro résidu base 10 (`HYG-05`) ; liens Markdown valides (`PRE-16`) ; tests négatifs prouvant chaque garde (`PROTO-04`). | `TestRepoInvariants` & `TestInvariantCheckersRejectViolations` (`T0.13`). |

### 1.2 Contrats Partagés Figés (`M0` <-> `M1` / `M2` / `M3`)

1. **Protocole IPC JSONL `v4`** (`protocol_version: 4`, `MaxLineBytes = 4096`) : types exacts `INIT`, `PROGRESS`, `COMMIT_ITEM`, `CHALLENGE_ITEM`, `PROOF_ITEM`, `DONE`, `ERROR`. `INIT` transmet `mode`, `targets`, `format`, `sci_precision`, `punch_hole`, `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode` + optionnels `output_tmp_path`, `spill_dir`, `threads`, `merkle_chunk_bytes`, `checkpoint_dir`, `checkpoint_policy`, `resume_path`, `keep_checkpoints`, `dag {nodes, target_node_ids}`. `DONE` retourne `items_completed`, `peak_disk_bytes`, `ram_peak_bytes`. Progression `stderr` hors `-q` : `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms`.
2. **`BoundarySHA256` canonique** (`internal/fibc` $\leftrightarrow$ `engines/common/sha256_sci61.hpp`) :
   `SHA256("FIBTITAN-BOUNDARY-V1" || LE64(n) || LE64(bitlen) || LE64(limbs) || LE64(len(low_limbs)) || LE64(low_limbs...) || LE64(len(top_limbs)) || LE64(top_limbs...))`
   (pour `F(94)` : `n=94`, `bitlen=65`, `limbs=2`, `low_limbs=top_limbs=[1293530146158671551, 1]` $\implies$ `ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e` ; *note : ce condensé binaire LE vérifié prime sur l'exemple illustratif `9d7e786d...` de `PRD.md` §5.5 et est partagé au bit près entre Go `M0` et C++20 `M1`*).
3. **`TitanCert v1 / v1.1`** (`internal/oracle.TitanCertificate`, `<= 4 Kio`) :
   - Encodage transcript `writeStr(s) = LE64(len(s)) || s`, `writeU64(v) = LE64(v)`, `writeBool(b) = 0x01|0x00`, `writeU64Slice(xs) = LE64(len(xs)) || LE64(xs...)`.
   - `titancert-v1` (`"FIBTITAN-CERT-V1"`) : `cert_version`, `protocol_version`, `engine`, `regime`, `n`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `writeStr(strconv.Itoa(sci_precision))`, `parent_cassini_ok`, `step_mod_ok`, `challenge_primes`, `residues`.
   - `titancert-v1.1` (`"FIBTITAN-CERT-V1.1"`) : tous les champs `v1` suivis de `merkle_chunk_bytes` (`u64`), `merkle_root_sha256` (`writeStr`), `*peak_disk_bytes`, `*ram_peak_bytes`, `*elapsed_ms`, `*local_cu_cost` (`*uint64`, sérialisés explicitement y compris à `0` en `v1.1`, omis en `v1`). Signature Ed25519 (`M1`) sur `"FIBTITAN-SIG-V1" || pubkey_32B || cert_sha256_32B`.
4. **Planificateur Toom (`internal/sysinfo`, aligné `M2` `T2.5`)** : `ToomPlanRequest{OperandLimbs, LeafLimbs, RAMAvailBytes, PhysFreeBytes uint64; CompactMode, CheckpointPolicy string; IsSquare, GPUGarner bool; LeafSecSq, LeafSecMul, NVMeAggGBs float64}` et `ToomPlan{CompactRoot int (0|2|3), Chain []int ({6..2} décroissant), RAMMode string, PeakRAMBytes uint64, PeakDiskBytes uint64, CheckpointBytes uint64, EstimatedLeaves uint64, EstimatedRWFactor float64, EstimatedCostSec float64}` avec libellés `RAMMode` canoniques du PRD (`"100%_RAM"`, `"FULL_RAM(L>=1)"`, `"HALF_RAM(acc_L1+L>=2)"`, `"FULL_RAM(L>=2)"`, `"SB2+FULL_RAM(L>=2)"`, `"SB2+HALF_RAM(acc_L2)"`, `"SB3+FULL_RAM(L>=2)"`).
5. **Sorties CLI `--json` (alignées `M1` (`T1.10`) & `M3` (`T3.2`), `uint64` natifs CLI ré-encodés `json:"...,string"` par `cockpit/` sous `E-18`)** : `DoctorJSONReport`, `ExecutionPlan`, `CalcJSONReport`, `ListJSONReport`, `VerifyJSONReport` (`status`: `"VERIFIED_END_TO_END"` pour `.fibc` vs `"CERT_CONSISTENT_NOT_E2E_PROOF"` pour `.cert.json`, `target_kind`: `"fibc"|"cert"`, `verified`, `items`, `n`, `bitlen`, `limbs`, `fibc_sha256`, `sci`, `cert_version`, `challenge_primes_count`, `parent_cassini_ok` (`*bool,omitempty`, émis uniquement sur `"cert"`, jamais sur `"fibc"`, `E-01`), `step_mod_ok` (`*bool,omitempty`, idem), `merkle_root_sha256` (`string,omitempty`), `merkle_verified`, `ed25519_verified`, `verify_ms`, `notice`).

### 1.3 Constantes Mathématiques et Vecteurs Étalons Figés (`7/7` SHA-256)

| Constante / Vecteur | Valeur exacte (`PRD.md` §3.2, §4.1, §4.3, §4.4, §5.2, §8.3) | Usage |
|---|---|---|
| `P1`, `EPS1`, `G1`, `TWO_ADICITY_1` | `0xffffffff00000001ULL`, `0x00000000ffffffffULL`, `7ULL`, `32U` | Premier Goldilocks Solinas |
| `P2`, `EPS2`, `G2`, `P2_NINV`, `P2_R2`, `TWO_ADICITY_2` | `0xffffff0000000001ULL`, `0x000000ffffffffffULL`, `19ULL`, `0xfffffeffffffffffULL`, `0x00fffdffffff0001ULL`, `40U` | Premier Montgomery #2 (`0ULL - P2*P2_NINV == 1ULL`) |
| `P3`, `EPS3`, `G3`, `P3_NINV`, `P3_R2`, `TWO_ADICITY_3` | `0xffffff0f00000001ULL`, `0x000000f0ffffffffULL`, `7ULL`, `0xffffff0effffffffULL`, `0x00d593eeffff1d20ULL`, `32U` | Premier Montgomery #3 (`0ULL - P3*P3_NINV == 1ULL`) |
| `MAX_15SMOOTH_NTT_LEN`, `SCHOOLBOOK_THRESHOLD_64` | `15ULL << 32` (`64 424 509 440`), `32` | Bornes NTT `15-smooth` (marge CRT `28,09` bits) |
| `P1_INV_MOD_P2`, `P1P2_INV_MOD_P3` | `0xfffffefffefeff01ULL`, `0x0fedcb9a99abcde0ULL` | CRT Garner 192 bits |
| `P1P2_HI`, `P1P2_LO` | `0xfffffeff00000101ULL`, `0xfffffeff00000001ULL` | Produit exact `P1 * P2` sur 128 bits |
| `StepWitnessPrimeM1`, `StepWitnessPrimeM2` | `0x7fffffffffffffe7ULL` ($2^{63}-25$), `0x3fffffffffffffc7ULL` ($2^{62}-57$) | Témoins Cassini & pas final |
| `D_3`, `INV_3_MOD_2_64` ; `D_4`, `INV_45_MOD_2_64` | `6`, `0xaaaaaaaaaaaaaaabULL` ; `360`, `0x4fa4fa4fa4fa4fa5ULL` | `mul_ram_toom` (`F(100B)` `100 %` RAM) |
| `B_leaf_GPU` (`D-02`) | Local `16 Go` : `3ULL << 26` (`1,50 Gio`) ; `L4 24 Go` : `5ULL << 26` (`2,50 Gio`) ; `A100 40 Go` : `1ULL << 29` (`4,00 Gio`) ; `A100/H100 80 Go` : `1ULL << 30` (`8,00 Gio`) ; `G4 96 Go` : `5ULL << 28` (`10,00 Gio`) | Calibration feuille CUDA + `sysinfo` |
| `F(0)` (`bitlen=0, L=0, 24 o, sci="0"`) | `67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a` | Étalon SHA-256 #1 |
| `F(1)` (`bitlen=1, L=1, 32 o, sci="1.000000e+00"`) | `ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9` | Étalon SHA-256 #2 |
| `F(2)` (`bitlen=1, L=1, 32 o, sci="1.000000e+00"`) | `04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e` | Étalon SHA-256 #3 |
| `F(10)` (`bitlen=6, L=1, 32 o, sci="5.500000e+01"`) | `f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b` | Étalon SHA-256 #4 |
| `F(93)` (`bitlen=64, L=1, 32 o, sci="1.220016e+19"`) | `09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c` | Étalon SHA-256 #5 |
| `F(94)` (`bitlen=65, L=2, 40 o, sci="1.974027e+19"`) | `4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc` | Étalon SHA-256 #6 |
| `F(1M)` (`bitlen=694241, L=10848, 86808 o, sci="1.953282e+208987"`) | `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` | Étalon SHA-256 #7 |

---

## 2. Jalon `M0` : Socle Go `1.26` Greenfield (`T0.1`–`T0.13`)

> **Contexte Greenfield vérifié (`HEAD` = `ddb418e`) :** Le répertoire `FibTitan/` ne contient actuellement que [`PRD.md`](PRD.md) (`1 207` lignes, version `2.2`). Ce plan `M0` construit **de zéro (greenfield)** l'intégralité du socle Go `1.26` de `FibTitan` en intégrant nativement dès le premier commit toutes les décisions actées `D-01` à `D-10` et en prévenant par construction tous les écarts `M0` documentés dans `PRD.md` §9.2 (`E-01`, `E-03`, `E-04` [volet sonde *fail-closed*], `E-06`, `E-07`, `E-08`, `E-11`, `E-12`, `E-13`, `E-14`, `E-17a`, `E-19`, `E-20`, `E-21`) sans aucun héritage défectueux.

### 2.1 Carte Complète des Fichiers `M0` & Responsabilités Uniques

Tous les chemins ci-dessous sont relatifs à `c:\Github\Fibonacci\FibTitan\`.

#### 2.1.1 Racine du module, documentation et portes qualité (`10` fichiers)

| Fichier | Responsabilité unique | Tâche |
|---|---|---|
| `go.mod` | Déclaration du module `github.com/agbruneau/Fibonacci/FibTitan` sous `go 1.26` (`0` dépendance, `0` `go.sum`). | `T0.1` |
| `.gitignore` | Ignore `build/`, `/coverage.*`, `*.exe`, `*.test`, `*.tmp`, `*.spill`, `*.prof`, `*.out`, `*.o`, `*.a`, `*.so`, `*.gcda`, `*.gcno`, `*.gcov`, `*.key`, `*.pem` (`D-08`, `E-20`, `HYG-12`). | `T0.1` |
| `.gitattributes` | Force `* text=auto eol=lf`, règles explicites texte LF et règles binaires `*.fibc`, `*.fibs`, `*.fibm`, `*.zst` (`HYG-01`). | `T0.1` |
| `.golangci.yml` | Configuration `golangci-lint` v2 stricte alignée sur `FibCPUGPU/.golangci.yml` (`nolintlint`, `gosec`, `G115` borné à `internal/(fibc|oracle)/`, `E-20`, `PRE-04`). | `T0.1` |
| `LICENSE` | Licence Apache 2.0 identique à la racine du monorepo (`HYG-09`). | `T0.1` |
| `Makefile` | Cibles POSIX/WSL (`build`, `build-go`, `build-win`, `build-cpu`, `build-cuda`, `check`, `test`, `lint`, `vuln`, `vulncheck`, `clean`, `help`) avec `BUILD_FLAGS` (jamais `GOFLAGS`, `HYG-03`) et auto-détection Go `>= 1.26` (`E-13`). | `T0.1` |
| `scripts/tools.env` | Versions épinglées `GOLANGCI_LINT=github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0` et `GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.7.0` (`HYG-08`). | `T0.1` |
| `docs/adr/0001-architecture-fibtitan.md` | ADR-0001 v2.2 : décisions `D-01..D-10`, DAG `10/11/4`, double profil disque A/B, choix `K2`, codes `ARC-07`, `D-08`, `ENF-11`. | `T0.1` |
| `scripts/check.sh` | Porte qualité POSIX/WSL2 (`set -euo pipefail`, Go `>= 1.26`, `trap EXIT`, `-covermode=atomic`, `> 90,0 %` strict global, `>= 95,0 %` `fibc` & `oracle`, hook `make -C engines/cpu coverage`, `golangci-lint`, `govulncheck`). | `T0.12` |
| `scripts/check.ps1` | Porte qualité Windows PowerShell 5.1 pure ASCII 7 bits (`Set-StrictMode -Version Latest`, `try-finally`, `-coverprofile coverage.out` sans `=`, `InvariantCulture`, `> 90,0 %` strict global, `>= 95,0 %` `fibc` & `oracle`, `-race` exigé, `golangci-lint`, `govulncheck`). | `T0.12` |

#### 2.1.2 Graphe Go `10` paquets / `11` arêtes / `4` feuilles pures

| # | Paquet | Imports internes autorisés (`11` arêtes) | Fichiers créés | Responsabilité unique | Tâche |
|---:|---|---|---|---|---|
| 1 | `internal/dag` | `nil` (**Feuille pure #1**) | `doc.go`, `planner.go`, `dag_test.go` | Planificateur Milestone DAG multi-cibles (`SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`, `DOUBLE_ADD1`), `RefCount`, `FreeParents`, `PeakLiveNodes`. | `T0.2` |
| 2 | `internal/fibc` | `nil` (**Feuille pure #2**) | `doc.go`, `fibc.go`, `sci61.go`, `fibc_test.go`, `fuzz_test.go` | Codec `"FIBC"` v1 (`24+8L` o LE) en $O(1)$ RAM mono/multi-trames, `BoundarySHA256`, formateur `sci61` (`61` niveaux, `768` bits, `0` `float64`), fuzzers (`>= 95 %` couv.). | `T0.3`, `T0.4` |
| 3 | `internal/oracle` | `nil` (**Feuille pure #3**) | `doc.go`, `oracle.go`, `oracle_test.go` | `ExactBitlen` 128b (`bits.Mul64`), Sinclair-7 `IsPrime64`, `42 ForbiddenPrimes`, tirage CSPRNG strict `16..32` (`[2^62, 2^63)`), `FastDoublingModUint64`/`Mod2Pow64W`, encadrement Binet, `TitanCertificate` `v1` + hooks `v1.1` (`>= 95 %` couv.). | `T0.5` |
| 4 | `internal/sysinfo` | `nil` (**Feuille pure #4**) | `doc.go`, `probe.go`, `probe_unix.go`, `probe_windows.go`, `sysinfo_test.go` | Sonde paresseuse (`0` appel `nvidia-smi` en $\mathcal{R}_0/\mathcal{R}_1$), WSL2 *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))`, Windows `kernel32.dll`, rejet `FAT32`/`vfat`/`msdos`/`G:\`/`fuse.drivefs`, `Next15SmoothLen`, `SolveOptimalToomChain` (`{6..2}` coût total), `PlanExecution`. | `T0.6` |
| 5 | `internal/fastpath` | `internal/fibc`, `internal/oracle` (`2`) | `doc.go`, `fastpath.go`, `fastpath_test.go` | Calcul $\mathcal{R}_0$ (`uint64`, `< 1 ms`) & $\mathcal{R}_1$ (Takahashi-GMP 2-carrés `V3` + Lucas 1-produit + exécution DAG `ComputeDAG` via type local sans import `dag` + garde RAM `E-06`), scellement `TitanCert`. | `T0.7` |
| 6 | `internal/protocol` | `internal/fibc`, `internal/oracle` (`2`) | `doc.go`, `protocol.go`, `protocol_test.go` | Transport IPC JSONL `v4` (`<= 4 096 o`, `io.LimitReader`, `stderr <= 64 Kio`, `Kill` avant `Wait` sur erreur), séquence Commit-Then-Challenge, `verifyCommittedFIBCFile` $O(1)$ RAM + `os.Rename` atomique + purge `.fibc.tmp` (`D-08`). | `T0.8` |
| 7 | `internal/cli` | `dag`, `fastpath`, `fibc`, `oracle`, `protocol`, `sysinfo` (`6`) | `doc.go`, `parse.go`, `run.go`, `cli_test.go` | Parseur manuel 0-`flag` (`ParseIndex` strict `ENG-ALL-01`, `7` sous-commandes, tous les drapeaux, `ARC-07` `{0,2,3,4,5}`), dispatch zéro-sonde unifié `plan`/`calc`/`list`, purge `D-08` `--spill-dir`/`--checkpoint-dir`, `verify` honnête `SEC-CERT-01`. | `T0.9` |
| 8 | `cmd/fibtitan` | `internal/cli` (`1`) | `main.go`, `main_test.go` | Point d'entrée processus, interception `SIGINT`/`SIGTERM` via `signal.NotifyContext`, délégation à `cli.Run` et `os.Exit(code)`. | `T0.9` |
| 9 | `contracts` | `nil` (`*_test.go` uniquement) | `fib_{0,1,2,10,93,94}.fibc`, `cli_contract_test.go` | `6` vecteurs dorés binaires + suite boîte noire contre `$FIBTITAN_BIN` (`7/7` SHA-256 dont `F(1M)`, latence `F(10)`, codes `ARC-07`, `0 o` résiduel `D-08`). | `T0.10` |
| 10 | `internal` | `nil` (`*_test.go` uniquement) | `arch_test.go`, `invariants_test.go` | Bijection `10/11/4`, `SEC-EXEC-01` complet (`E-07`), `HYG-01..12`, `PRE-16`, `CoverageGateAndHygieneRules`, tests négatifs `PROTO-04` (`E-20`). | `T0.11`, `T0.13` |

### 2.2 Tâches TDD Granulaires `M0` (`T0.1` à `T0.13`)

---

#### `T0.1` — Initialisation du module Go `1.26`, configuration monorepo et ADR-0001 v2.2

- **Objectif & IDs PRD couverts** : Créer le squelette racine du module Go `0-dep` aligné `go 1.26`, la configuration linter v2, l'hygiène Git LF/secrets/artefacts de couverture, le `Makefile` POSIX/WSL, les outils épinglés et l'ADR fondateur v2.2. Couvre `ENF-06`, `ENF-08`, `ENF-10`, `D-01`..`D-10`, `E-13`, `E-20`, `HYG-01`, `HYG-03`, `HYG-08`, `HYG-09`, `HYG-10`, `HYG-12`, `PRE-04`.
- **Fichiers** :
  - *Create* : `FibTitan/go.mod`, `FibTitan/.gitignore`, `FibTitan/.gitattributes`, `FibTitan/.golangci.yml`, `FibTitan/LICENSE`, `FibTitan/Makefile`, `FibTitan/scripts/tools.env`, `FibTitan/docs/adr/0001-architecture-fibtitan.md`.
  - *Test* : vérifié par `go list -m all`, `make -n build`, et les invariants `T0.13` (`ZeroThirdPartyDeps`, `EncodingAndLF`, `CoverageGateAndHygieneRules`).
- **Interfaces** :
  - *Consumes* : conventions monorepo [`../FibCPUGPU/.golangci.yml`](../FibCPUGPU/.golangci.yml), [`../FibCPUGPU/scripts/tools.env`](../FibCPUGPU/scripts/tools.env), [`../FibCPUGPU/Makefile`](../FibCPUGPU/Makefile).
  - *Produces* : module `github.com/agbruneau/Fibonacci/FibTitan` (`go 1.26`), `GOLANGCI_LINT` (`v2.15.0`) & `GOVULNCHECK` (`v1.7.0`), `ADR-0001 v2.2`.
- **Étapes TDD** :
  - [ ] **Vérifier l'état initial avant création (échec attendu)** : exécuter `go -C FibTitan list -m all` ; l'échec attendu est `go: go.mod file not found in current directory or any parent directory`.
  - [ ] **Créer `FibTitan/go.mod`** : exactement 2 directives non vides (`module github.com/agbruneau/Fibonacci/FibTitan` et `go 1.26`), encodage UTF-8 sans BOM + LF, zéro `go.sum`.
  - [ ] **Créer `FibTitan/.gitattributes`** : `* text=auto eol=lf`, règles explicites LF (`*.go`, `*.c`, `*.cu`, `*.h`, `*.hpp`, `*.cuh`, `*.cpp`, `*.sh`, `*.ps1`, `*.md`, `*.json`, `*.yml`, `*.env`, `Makefile`) et binaires (`*.fibc`, `*.fibs`, `*.fibm`, `*.zst`).
  - [ ] **Créer `FibTitan/.gitignore`** : inclure `build/`, `/coverage.*`, `coverage.out`, `*.exe`, `*.test`, `*.tmp`, `*.spill`, `*.prof`, `*.out`, `*.o`, `*.a`, `*.so`, `*.gcda`, `*.gcno`, `*.gcov`, `*.key`, `*.pem` (`D-08`, `E-20`, `HYG-12`).
  - [ ] **Créer `FibTitan/.golangci.yml`** : `version: "2"`, même liste de 21 linters stricts que `FibCPUGPU/.golangci.yml` (`govet` `enable-all` hors `fieldalignment`, `errcheck`, `staticcheck`, `unused`, `ineffassign`, `revive`, `gocyclo: 15`, `gocognit: 30`, `funlen: 100/50`, `whitespace`, `misspell`, `bodyclose`, `noctx`, `prealloc`, `gocritic`, `unparam`, `unconvert`, `nakedret`, `copyloopvar`, `gosec` hors `G104`, `nolintlint`), règle `G115` bornée **exclusivement** à `^internal/(fibc|oracle)/`, formateur `gofmt`, zéro exclusion artificielle de fichiers métier (`ENF-10`).
  - [ ] **Créer `FibTitan/LICENSE`** (Apache 2.0) et **`FibTitan/scripts/tools.env`** (`GOLANGCI_LINT=github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`, `GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.7.0`).
  - [ ] **Créer `FibTitan/Makefile`** : sélecteur `GO` détectant automatiquement Go `>= 1.26` (`/usr/local/go/bin/go`, `$HOME/sdk/go1.*/bin/go`, `$GOPATH/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go`), `BUILD_FLAGS` (jamais `GOFLAGS`, `HYG-03`) injectant `internal/cli.Version` et `internal/cli.Commit`, cibles `build`, `build-go` (alias de `build` requis par Annexe A.2), `build-win`, `build-cpu` (`$(MAKE) -C engines/cpu`), `build-cuda` (`$(MAKE) -C engines/cuda`), `check`, `test`, `lint`, `vuln`, `vulncheck`, `clean`, `help`.
  - [ ] **Créer `FibTitan/docs/adr/0001-architecture-fibtitan.md`** : ADR-0001 v2.2 concis documentant les décisions `D-01..D-10`, la topologie `10/11/4`, le double profil disque A/B (`~412 Gio` vs `>= 515 Gio` / `>= 1 To`), `K2` (`M2-A` $D_k$ + `M2-C` `SB2x2`), `ARC-07` (`4`/`5`), `D-08` (`0 o` résiduel), `ENF-11` (`> 90,0 %` strict), avec liens relatifs valides uniquement vers des fichiers existants (`PRE-16`).
  - [ ] **Valider (succès attendu)** : exécuter `go -C FibTitan list -m all` (doit afficher uniquement `github.com/agbruneau/Fibonacci/FibTitan`, 1 ligne), vérifier l'absence de `FibTitan/go.sum`, et en WSL2 `make -C FibTitan help` (`exit 0`).
  - [ ] **Commit** : `chore(FibTitan): initialiser le module Go 1.26, le linter v2, le Makefile et ADR-0001 v2.2`

---

#### `T0.2` — Feuille pure #1 : Milestone DAG multi-cibles (`internal/dag`)

- **Objectif & IDs PRD couverts** : Implémenter le planificateur DAG orienté acyclique dédupliqué pour `fibtitan list <N1,N2,...>`, priorisant `SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`, `DOUBLE_ADD1`, avec calcul exact de `RefCount`, `FreeParents` et `PeakLiveNodes`. Couvre `EF-02`, `PRD.md` §4.5.3, §7.1, prévention `E-22` (commentaires exacts 2-carrés dès la conception).
- **Fichiers** :
  - *Create* : `FibTitan/internal/dag/doc.go`, `FibTitan/internal/dag/planner.go`.
  - *Test* : `FibTitan/internal/dag/dag_test.go`.
- **Interfaces** :
  - *Consumes* : stdlib Go uniquement (`errors`, `fmt`, `slices`, `sort`).
  - *Produces* (`package dag`) :
    - Constantes : `SmallThreshold uint64 = 93`, `MaxAddDelta uint64 = 64`, `MaxTargets = 100_000`, `MaxSupportedIndex uint64 = 2_500_000_000_000_000_000`.
    - Type `OpKind string` : `OpSmall = "SMALL"`, `OpDouble = "DOUBLE"`, `OpDoubleAdd1 = "DOUBLE_ADD1"`, `OpAddDelta = "ADD_DELTA"`, `OpTriple = "TRIPLE"`.
    - `type Node struct { ID int; N uint64; Op OpKind; ParentA int; ParentB int; Delta uint64; RefCount int; FreeParents []int }` (`ParentA`/`ParentB == -1` si absent).
    - `type Plan struct { Targets []uint64; TargetNodeIDs []int; Nodes []Node; PeakLiveNodes int }`.
    - `var ErrEmptyTargets, ErrTargetOutOfRange, ErrTooManyTargets error`.
    - `func BuildPlan(targets []uint64) (*Plan, error)`.
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/dag/dag_test.go`)** :
    - `TestBuildPlanErrors` : rejette `nil`/`[]uint64{}` (`ErrEmptyTargets`), `MaxSupportedIndex + 1` (`ErrTargetOutOfRange`), `len > MaxTargets` (`ErrTooManyTargets`).
    - `TestBuildPlanDeduplicationAndOrder` : entrée `[100, 10, 100, 93, 94]` -> `len(TargetNodeIDs) == 5`, `TargetNodeIDs[0] == TargetNodeIDs[2]`, `Nodes[TargetNodeIDs[i]].N == targets[i]` pour tout `i`, ordre topologique strict (`ParentA < ID`, `ParentB < ID`).
    - `TestBuildPlanOperatorPriorities` : (1) `N <= 93` -> `OpSmall` ; (2) `[100000, 100005]` -> `100005` utilise `OpAddDelta` avec `Delta == 5` et `ParentA == id(100000)` ; (3) `[100000, 300000]` -> `300000` utilise `OpTriple` avec `ParentA == id(100000)` ; (4) `[100000]` -> chaîne de `OpDouble`/`OpDoubleAdd1` remontant à un nœud `OpSmall` `<= 93`.
    - `TestBuildPlanLivenessAndFreeParents` : simule l'exécution du plan `[10, 93, 94, 100000, 100005, 300000]` ; vérifie qu'aucun parent n'est libéré dans `FreeParents` avant son dernier lecteur, que tous les nœuds non-cibles ont été libérés à la fin, et que le pic live simulé égale exactement `plan.PeakLiveNodes`.
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/dag` -> échec de compilation attendu (`undefined: BuildPlan`).
  - [ ] **Implémenter `internal/dag/doc.go` et `internal/dag/planner.go`** :
    - Dédupliquer et trier les cibles en ordre croissant ; construire les dépendances récursivement : `n <= 93` $\to$ `OpSmall` ; sinon chercher le plus proche prédécesseur déjà planifié `p` tel que `1 <= n - p <= 64` $\to$ `OpAddDelta` ; sinon si `n % 3 == 0` et `n/3` est déjà dans l'ensemble des cibles/ancêtres $\to$ `OpTriple` ; sinon décomposer par `k = n / 2` en `OpDouble` (pair) ou `OpDoubleAdd1` (impair).
    - Trier topologiquement les nœuds, calculer `RefCount` (incluant `+1` pour chaque cible finale), remplir `FreeParents` sur le dernier consommateur de chaque nœud intermédiaire non-cible, et calculer `PeakLiveNodes`.
  - [ ] **Valider (succès + couverture + lint)** : `go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic ./internal/dag` (exiger couverture `> 95 %`) et `go -C FibTitan vet ./internal/dag`.
  - [ ] **Commit** : `feat(FibTitan/dag): ajouter le planificateur Milestone DAG multi-cibles et la gestion de liveness`

---

#### `T0.3` — Feuille pure #2A : Codec binaire canonique `"FIBC"` v1 & `BoundarySHA256` (`internal/fibc`)

- **Objectif & IDs PRD couverts** : Implémenter le codec binaire `"FIBC"` v1 (`24 + 8L` octets LE) en mémoire constante $O(1)$ (tampon `128 Kio` = `16 384` limbes), mono-trame et multi-trames, le digest `BoundarySHA256` et le fuzzer `FuzzValidateFIBCFrame`. Couvre `EF-03`, `EF-08`, `ENF-01`, `ENF-11` (`>= 95 %` `internal/fibc`), `ARC-03`, `PRD.md` §5.4, §7.3, §8.3 (`7/7` vecteurs).
- **Fichiers** :
  - *Create* : `FibTitan/internal/fibc/doc.go`, `FibTitan/internal/fibc/fibc.go`, `FibTitan/internal/fibc/fibc_test.go`, `FibTitan/internal/fibc/fuzz_test.go`.
- **Interfaces** :
  - *Consumes* : stdlib Go uniquement (`crypto/sha256`, `encoding/binary`, `encoding/hex`, `errors`, `fmt`, `io`, `math/bits`).
  - *Produces* (`package fibc`) :
    - Constantes : `Magic = "FIBC"`, `Version uint32 = 1`, `HeaderSize = 24`, `MaxBitlen uint64 = 1 << 61`, `BoundaryLimbWindow = 8`, `BoundaryDomain = "FIBTITAN-BOUNDARY-V1"`, `StreamChunkLimbs = 16384` (`128 Kio`).
    - Erreurs sentinelles : `ErrInvalidFormat`, `ErrTrailingBytes`, `ErrReadIO`.
    - `type Header struct { Version uint32; N uint64; Bitlen uint64; Limbs uint64 }`.
    - `type FrameSummary struct { N uint64; Bitlen uint64; Limbs uint64; FIBCSHA256 string; BoundarySHA256 string; LowLimbs []uint64; TopLimbs []uint64; Residues []uint64 }`.
    - `func LimbsCount(bitlen uint64) uint64`
    - `func FrameByteSize(bitlen uint64) (uint64, error)` (calcul sans débordement `uint64`, rejette `bitlen > MaxBitlen`).
    - `func EncodeHeader(n, bitlen uint64) ([HeaderSize]byte, error)`
    - `func DecodeHeader(buf []byte) (Header, error)` (valide `Magic == "FIBC"`, `Version == 1`, `N == 0 <=> Bitlen == 0`, `Bitlen <= MaxBitlen`).
    - `func WriteFrame(w io.Writer, n, bitlen uint64, limbs []uint64) (string, error)` (écrit `24 + 8L` octets en validant `bits.Len64(limbs[L-1]) == int(bitlen - 64*(L-1))` et renvoie `fibc_sha256` 64 hex).
    - `func BoundarySHA256(n, bitlen, limbs uint64, lowLimbs, topLimbs []uint64) string` (schéma canonique `SHA256("FIBTITAN-BOUNDARY-V1" || LE64(n) || LE64(bitlen) || LE64(limbs) || LE64(len(low)) || LE64(low...) || LE64(len(top)) || LE64(top...))`).
    - `func InspectSingleFrame(r io.Reader, primes []uint64) (*FrameSummary, error)` (lit exactement 1 trame en $O(1)$ RAM, vérifie `MSB`, calcule `FIBCSHA256`, `BoundarySHA256`, `LowLimbs[<=8]`, `TopLimbs[<=8]`, `Residues[j] = F(N) mod primes[j]` en Horner `LSW->MSW` via `2^64 mod p`, rejette tout octet excédentaire avec `ErrTrailingBytes`).
    - `func InspectFrameStream(r io.Reader, primes []uint64, onFrame func(*FrameSummary) error) (int, error)` (flux multi-trames sans séparateur en $O(1)$ RAM ; rejette flux vide `0` trame avec `ErrInvalidFormat`).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/fibc/fibc_test.go` et `fuzz_test.go`)** :
    - `TestWriteAndInspectGoldenVectors` : encode `F(0)=0`, `F(1)=1`, `F(2)=1`, `F(10)=55`, `F(93)=12200160415121876738`, `F(94)=[1293530146158671551, 1]` ; vérifie les tailles exactes (`24, 32, 32, 32, 32, 40`) et les `6/6` SHA-256 canoniques de `PRD.md` §8.3 (`67b6ceb9...`, `ecf68c74...`, `04430251...`, `f79e2580...`, `09d4cd1a...`, `4ceedd99...`) ainsi que `BoundarySHA256(F(94)) == "ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e"` (digest binaire LE canonique qui prime sur l'exemple illustratif `9d7e786d...` de `PRD.md` §5.5).
    - `TestDecodeAndInspectRejectsMalformedFrames` : rejette mauvais `Magic`, `Version != 1`, `N == 0 && Bitlen == 1`, `N == 1 && Bitlen == 0`, `Bitlen = (1<<61) + 1`, limbe de tête `0` (dénormalisé), bit positionné au-dessus de `bitlen`, trame tronquée à `23 o` ou `24 + 8L - 1`, octet excédentaire en mode mono-trame (`ErrTrailingBytes`), flux vide.
    - `TestInspectFrameStreamMultiFrameAndModularResidues` : concatène les 6 trames dorées + une trame artificielle de `20 000` limbes (`> StreamChunkLimbs`, testant le passage multi-fenêtres `LowLimbs[0..7]` et `TopLimbs[L-8..L-1]` + réductions modulaires sur premiers `63b` vérifiées contre `math/big.Int.Mod`).
    - `FuzzValidateFIBCFrame` (`fuzz_test.go`) : alimente `InspectSingleFrame` et `InspectFrameStream` sur entrées arbitraires sans panique ni allocation excessive (`bitlen` absurdes rejetés avant lecture).
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/fibc` -> échec de compilation attendu.
  - [ ] **Implémenter `internal/fibc/doc.go` et `internal/fibc/fibc.go`** :
    - Calcul de réduction modulaire LSW-first sur flux de limbes `uint64` pour tout premier `p ∈ [2^62, 2^63)` : maintenir `base = (2^(64*k)) mod p` (`base = 1`, puis `base = (base * (2^64 mod p)) mod p` via `bits.Mul64`/`bits.Div64`), accumuler `acc = (acc + (limb mod p) * base) mod p` — zéro allocation, zéro dépassement, `O(1)` RAM quelle que soit la taille de la trame.
    - Capture glissante de `LowLimbs` (8 premiers limbes) et `TopLimbs` (tampon circulaire/fenêtre des 8 derniers limbes), validation exacte du dernier limbe `bits.Len64(lastLimb) == int(bitlen - 64*(L-1))`.
  - [ ] **Valider (succès + fuzz + couverture)** : `go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic ./internal/fibc` (`>= 95 %` statements) et `go -C FibTitan test -run=^$ -fuzz=^FuzzValidateFIBCFrame$ -fuzztime=5s ./internal/fibc`.
  - [ ] **Commit** : `feat(FibTitan/fibc): implémenter le codec FIBC v1 streaming O(1) RAM, BoundarySHA256 et fuzzer`

---

#### `T0.4` — Feuille pure #2B : Formateur scientifique $O(1)$ à 61 niveaux `768` bits (`internal/fibc/sci61.go`)

- **Objectif & IDs PRD couverts** : Implémenter le formateur scientifique `sci61` $O(1)$ sans aucun `float64`/`double`, supportant $\text{bitlen} \le 2^{61}$ et `P ∈ [1, 34]` (défaut `7`), arrondi IEEE 754 *half-to-even*, à partir d'au plus `8` limbes hauts et d'une table dirigée `768` bits à `61` niveaux. Couvre `EF-07`, `ENF-01`, `ENF-11` (`>= 95 %` `internal/fibc`), `ARC-05`, `HYG-05`, `PRD.md` §4.5.1.
- **Fichiers** :
  - *Create* : `FibTitan/internal/fibc/sci61.go`, `FibTitan/internal/fibc/sci61_test.go`.
  - *Modify* : `FibTitan/internal/fibc/fuzz_test.go` (ajout `FuzzFormatScientific61`).
- **Interfaces** :
  - *Consumes* : `internal/fibc` (`MaxBitlen`, `LimbsCount`), stdlib Go (`errors`, `fmt`, `math/bits`, `strconv`, `strings`).
  - *Produces* (`package fibc`) :
    - Constantes : `MinSciPrecision = 1`, `MaxSciPrecision = 34`, `DefaultSciPrecision = 7`, `Sci61Levels = 61`.
    - `var ErrInvalidPrecision, ErrInvalidTopLimbs error`.
    - `func FormatScientific61(bitlen uint64, topLimbs []uint64, exactIn bool, precision int) (string, error)` (renvoie `"0"` si `bitlen == 0`, `<d>e+<exp>` si `precision == 1`, `<d>.<P-1>e+<exp>` sinon, exposant sur au moins 2 chiffres).
    - `func FormatScientificFromLimbs(bitlen uint64, limbs []uint64, precision int) (string, error)` (extrait les `min(len(limbs), 8)` limbes hauts, pose `exactIn = (len(limbs) <= 8)` et délègue à `FormatScientific61`).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/fibc/sci61_test.go` et `fuzz_test.go`)** :
    - `TestSci61TableEnclosures` : reconstruit par `math/big` exact ($10^{2^j}$ par élévations au carré entières sur $j = 0..60$ dans `*_test.go`) la vérification que chaque paire `invPow10Lo[j]` / `invPow10Hi[j]` encadre strictement $10^{-2^j}$ (`lo < 10^{-2^j} < hi`) à `<= 2 ULP` sur `768` bits (`12 × uint64`).
    - `TestFormatScientific61GoldenAndEdgeCases` : vérifie `F(0) -> "0"`, `F(1) -> "1.000000e+00"`, `F(10) -> "5.500000e+01"`, `F(93) -> "1.220016e+19"`, `F(94) -> "1.974027e+19"`, `F(1M)` (`P=7`) `-> "1.953282e+208987"`, `P=1` (`55 -> "6e+01"`, `50 -> "5e+01"`), `P=34` (`F(93)` exact sur 20 chiffres + zéros), report `9.9999999... -> 1.000000e+(exp+1)` (ex. `99999995` à `P=7` -> `"1.000000e+08"`), arrondi *half-to-even* (`1.25 -> "1.2e+00"`, `1.35 -> "1.4e+00"` à `P=2`), grandes échelles jusqu'à `bitlen = 1<<61` (`10^{6.9e17}` sans panique ni overflow), et rejets (`precision = 0`, `35`, `bitlen > MaxBitlen`, `topLimbs` vide avec `bitlen > 0`, MSB de `topLimbs[last]` incohérent).
    - `TestFormatScientific61ParityWithBigInt` : vérifie parité exacte contre conversion `math/big` de référence (en test uniquement) sur `200` valeurs aléatoires de `1` à `4 096` bits pour `P ∈ {1, 2, 7, 15, 34}`.
    - `FuzzFormatScientific61` (`fuzz_test.go`) : teste des `(bitlen, topLimbs, precision)` arbitraires sans panique et vérifie la grammaire de sortie.
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/fibc -run TestFormatScientific61` -> échec attendu.
  - [ ] **Implémenter `internal/fibc/sci61.go`** :
    - Représentation interne `bf768` (`mant [12]uint64` normalisée MSB=1 au bit `767`, `exp int64`) avec multiplication dirigée `mulBF768Lo`/`mulBF768Hi` en `bits.Mul64`/`bits.Add64` (zéro `float64`, zéro allocation).
    - Tables constantes précalculées `invPow10Lo[61]` et `invPow10Hi[61]` (paires dirigées 768 bits de $10^{-2^j}$, $j = 0..60$).
    - Encadrement d'entrée `[lo, hi]` depuis `topLimbs[<=8]` (`lo == hi` si `exactIn == true`, sinon `hi = lo + 1 ULP` à la position du bit tronqué), estimation initiale de l'exposant décimal par multiplication entière `e10 = floor((bitlen - 1) * log10(2))` (constante 64 bits entière), application binaire de `invPow10Lo/Hi` sur les bits de `e10`, renormalisation d'un pas si `[lo, hi]` chevauche `10.0` ou `< 1.0`, mise à l'échelle par $10^{P-1}$ (entier `uint128` exact jusqu'à `10^33 < 2^110`), et arrondi IEEE 754 *half-to-even* avec détection de report `10^P`.
  - [ ] **Valider (succès + couverture `>= 95 %` + fuzz)** : sous bash/WSL2, exécuter `(trap 'rm -f FibTitan/cov_fibc.out' EXIT; go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic -coverprofile cov_fibc.out ./internal/fibc && go -C FibTitan tool cover -func cov_fibc.out)` (vérifier `>= 95,0 %`, purge garantie `D-08`) et `go -C FibTitan test -run=^$ -fuzz=^FuzzFormatScientific61$ -fuzztime=5s ./internal/fibc`.
  - [ ] **Commit** : `feat(FibTitan/fibc): ajouter le formateur scientifique O(1) 61 niveaux 768 bits sans float64`

---

#### `T0.5` — Feuille pure #3 : Oracle cryptographique, `ExactBitlen` 128 bits, Sinclair-7, `42 ForbiddenPrimes` & `TitanCert v1` (hooks `v1.1`) (`internal/oracle`)

- **Objectif & IDs PRD couverts** : Implémenter la feuille pure cryptographique et arithmétique : `ExactBitlen` 128 bits (`bits.Mul64`, `0` `float64`), test de primalité déterministe Sinclair-7 sur `uint64`, les `42` `ForbiddenPrimes`, le tirage CSPRNG strict `16..32` premiers dans `[2^62, 2^63)`, le doublement modulaire `FastDoublingModUint64` et `FastDoublingMod2Pow64W`, l'encadrement Binet sur `top_limbs`, et le scellement/vérification `TitanCertificate` (`v1` complet + structure et validation *fail-closed* prêtes pour `v1.1` Merkle/Ed25519/stats `D-08`). Couvre `EF-03`, `EF-09`, `ENF-01`, `ENF-11` (`>= 95 %` `internal/oracle`), `SEC-CERT-01`, `SEC-CERT-02`, `SEC-CERT-03` (hooks), `SEC-CERT-04`, `D-03`, `D-04`, `D-08`, `E-01`, `E-08`, `PRD.md` §4.5.2, §5.2–§5.5.
- **Fichiers** :
  - *Create* : `FibTitan/internal/oracle/doc.go`, `FibTitan/internal/oracle/oracle.go`.
  - *Test* : `FibTitan/internal/oracle/oracle_test.go`.
- **Interfaces** :
  - *Consumes* : stdlib Go uniquement (`crypto/rand`, `crypto/sha256`, `encoding/binary`, `encoding/hex`, `errors`, `fmt`, `io`, `math/bits`, `slices`, `strconv`).
  - *Produces* (`package oracle`) :
    - Constantes exactes :
      - `CertVersionV1 = "titancert-v1"`, `CertVersionV11 = "titancert-v1.1"`, `ProtocolVersion = 4`
      - `MaxSupportedIndex uint64 = 2_500_000_000_000_000_000`, `MaxBitlen uint64 = 1 << 61`
      - `MinChallengePrimes = 16`, `MaxChallengePrimes = 32`, `DefaultChallengePrimes = 16` (`D-04`, `E-08`)
      - `MinChallengePrime uint64 = 1 << 62`, `MaxChallengePrimeExclusive uint64 = 1 << 63`
      - `StepWitnessPrimeM1 uint64 = (1 << 63) - 25` (`9223372036854775783` = `0x7fffffffffffffe7`)
      - `StepWitnessPrimeM2 uint64 = (1 << 62) - 57` (`4611686018427387847` = `0x3fffffffffffffc7`)
      - Constantes `ExactBitlen` 128b : `log2PhiHi = 0xb1b9d68a8e53425d`, `log2PhiLo = 0xe48fc7426f0c4428`, `fracHalfLog2FiveHi = 0x2934f0979a3715fc`, `fracHalfLog2FiveLo = 0x9257edfe9b5fb69a`
      - Base Sinclair-7 : `[7]uint64{2, 325, 9375, 28178, 450775, 9780504, 1795265022}`
      - `ForbiddenPrimes = [42]uint64{...}` : les `39` premiers hérités (`18446744069414584321`, `18446744056529682433`, `2305843009213693951`, `6597069766657`, `39582418599937`, `46179488366593`, `50577534877697`, `79164837199873`, `96757023244289`, `171523813933057`, `215504279044097`, `217703302299649`, `255086697644033`, `263882790666241`, `310062279032833`, `321057395310593`, `340848604610561`, `409018325532673`, `420013441810433`, `435406604599297`, `448600744132609`, `474989023199233`, `505775348776961`, `560750930165761`, `600333348765697`, `659706976665601`, `699289395265537`, `815837627809793`, `837827860365313`, `864216139431937`, `868614185943041`, `910395627798529`, `1013749720809473`, `1022545813831681`, `1086317488242689`, `1108307720798209`, `18446742974197923841`, `18446743038622433281`, `1000000007`) + `StepWitnessPrimeM1` (`9223372036854775783`) + `StepWitnessPrimeM2` (`4611686018427387847`) + `18446744073709551557` (`2^64 - 59`).
    - Struct `TitanCertificate` (tags JSON exacts alignés `PRD.md` §5.5 & `M1`/`M3`) :
      `CertVersion string`, `ProtocolVersion int`, `Engine string`, `Regime string`, `N uint64`, `Bitlen uint64`, `Limbs uint64`, `FIBCSHA256 string`, `BoundarySHA256 string`, `LowLimbs []uint64`, `TopLimbs []uint64`, `Sci string`, `SciPrecision int`, `ParentCassiniOK bool`, `StepModOK bool`, `ChallengePrimes []uint64`, `Residues []uint64`, `PeakDiskBytes *uint64` (`omitempty`), `RAMPeakBytes *uint64` (`omitempty`), `ElapsedMS *uint64` (`omitempty`), `LocalCUCost *uint64` (`omitempty`), `MerkleChunkBytes uint64` (`omitempty`), `MerkleRootSHA256 string` (`omitempty`), `CertSHA256 string`, `Ed25519Pubkey string` (`omitempty`), `Ed25519Sig string` (`omitempty`).
    - Fonctions exportées :
      - `func ExactBitlen(n uint64) uint64`
      - `func IsPrime64(n uint64) bool` (pré-crible 15 premiers impairs `3..53` + Miller-Rabin Sinclair-7 en `bits.Mul64`/`bits.Div64`, `0` alloc).
      - `func IsForbiddenPrime(p uint64) bool`
      - `func ValidateChallengePrime(p uint64) bool`
      - `func DrawChallengePrimes(count int) ([]uint64, error)` et `func DrawChallengePrimesFrom(rng io.Reader, count int) ([]uint64, error)` (rejette `count < 16 || count > 32`, lecture par rafales de `512 o`).
      - `func FastDoublingModUint64(n, mod uint64) (fn, fn1 uint64)` (arithmétique modulaire `bits.Mul64`/`bits.Div64` sans débordement pour tout `mod < 2^64`).
      - `func FastDoublingMod2Pow64W(n uint64, words int) []uint64` (calcule $F(n) \bmod 2^{64 w}$ pour `1 <= words <= 8`, vérifiant `low_limbs` sous `SEC-CERT-02`).
      - `func VerifyTopLimbsBinet(n, bitlen uint64, topLimbs []uint64) error` (encadrement entier 128b/256b sans `float64` des bits hauts de $F(n)$ pour $n \ge 4$, contrôle exact pour $n \le 93$).
      - `func ComputeCertSHA256(c *TitanCertificate) (string, error)` (transcript `FIBTITAN-CERT-V1` ou `FIBTITAN-CERT-V1.1`, `writeStr(strconv.Itoa(c.SciPrecision))`).
      - `func SealCert(c *TitanCertificate) error` (fixe `CertVersion` par défaut si vide, vérifie invariants de structure, écrit `c.CertSHA256`).
      - `func VerifyCertCore(c *TitanCertificate) error` (vérifie `c.N <= MaxSupportedIndex`, `ProtocolVersion == 4`, `CertVersion ∈ {"titancert-v1", "titancert-v1.1"}`, `Bitlen == ExactBitlen(c.N)`, `Limbs == limbs(Bitlen)`, cohérence recouvrement `LowLimbs`/`TopLimbs` si `0 < L < 16` et égalité si `L <= 8`, `LowLimbs == FastDoublingMod2Pow64W(c.N, len(LowLimbs))`, `VerifyTopLimbsBinet`, `len(ChallengePrimes) ∈ [16, 32]` distincts valides hors `ForbiddenPrimes`, `Residues[j] == FastDoublingModUint64(c.N, p_j)`, rejet de toute paire partielle Merkle/Ed25519 et de tout champ `v1.1` sur `titancert-v1`, et égalité constante `CertSHA256`).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/oracle/oracle_test.go`)** :
    - `TestExactBitlen128AdversarialNStar` : vérifie `ExactBitlen(n)` contre `math/big` sur tous les `n ∈ [0, 10000]`, puis les paliers exacts de `PRD.md` §2.4 (`1M -> 694241`, `37119342810 -> 25769803584`, `1T -> 694241913630`, `2T -> 1388483827261`, `10T -> 6942419136306`), l'indice adversarial global $N^* = 2\,408\,300\,925\,696\,033\,696 \to \mathbf{1\,671\,943\,443\,253\,601\,520}$ et `MaxSupportedIndex = 2_500_000_000_000_000_000 -> 1_735_604_784_076_543_254`.
    - `TestIsPrime64Sinclair7AndCarmichael` : vérifie `0, 1, 2, 3, 4, 53`, nombres de Carmichael (`561, 1105, 1729, 41041`), pseudo-premiers forts connus (`341550071728321`, `3825123056546413051`), les `42` `ForbiddenPrimes` (tous premiers) et `StepWitnessPrimeM1`/`M2`.
    - `TestDrawChallengePrimesStrict16To32` : rejette `count ∈ {0, 1, 8, 15, 33, 64}` (`E-08`) ; accepte `16` et `32`, vérifie distincts, dans `[2^62, 2^63)`, premiers et hors `ForbiddenPrimes[42]` ; vérifie la gestion d'erreur d'un `io.Reader` défaillant.
    - `TestFastDoublingModAndLowLimbs` : vérifie `FastDoublingModUint64` sur `n ∈ {0, 1, 2, 10, 93, 94, 1_000_000}` et identité de Cassini $F(k+1)(F(k+1)-F(k)) - F(k)^2 \equiv (-1)^k \pmod{M_1}$ ; vérifie `FastDoublingMod2Pow64W(94, 2) == [1293530146158671551, 1]`.
    - `TestVerifyCertCoreFailClosedAndV11Hooks` : teste scellement + vérification `titancert-v1` (sans champs `v1.1`) et `titancert-v1.1` (avec les 4 `*uint64` dont `0`) ; vérifie le rejet sur : `N > MaxSupportedIndex` (`E-01`), `Bitlen != ExactBitlen(N)` (`SEC-CERT-02`), `LowLimbs` altéré d'un bit, `TopLimbs` hors encadrement Binet, `len(ChallengePrimes) == 8` (`E-08`), premier dupliqué ou interdit, résidu faux, `CertSHA256` altéré, paire partielle (`MerkleChunkBytes > 0` sans `MerkleRootSHA256`, `Ed25519Pubkey` sans `Ed25519Sig`), champ `v1.1` présent sur `titancert-v1`.
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/oracle` -> échec de compilation attendu.
  - [ ] **Implémenter `internal/oracle/doc.go` et `internal/oracle/oracle.go`** :
    - Implémenter `ExactBitlen` avec la formule exacte `bits.Mul64` / `bits.Add64` / `bits.Sub64` de `PRD.md` §4.5.2.
    - Implémenter `mulMod64` / `powMod64` en `bits.Mul64`/`bits.Div64` pour Sinclair-7 et `FastDoublingModUint64` (`0` allocation).
    - Implémenter `VerifyTopLimbsBinet` par exponentiation entière en virgule fixe `128+` bits de $\varphi^n / \sqrt{5}$ (zéro `float64`) comparant les bits de poids fort avec tolérance d'arrondi prouvée `<= 2` ULP sur le mot bas de la fenêtre.
    - Implémenter `ComputeCertSHA256`, `SealCert` et `VerifyCertCore` en conformité totale avec `PRD.md` §5.4–§5.5.
  - [ ] **Valider (succès + couverture `>= 95 %`)** : sous bash/WSL2, exécuter `(trap 'rm -f FibTitan/cov_oracle.out' EXIT; go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic -coverprofile cov_oracle.out ./internal/oracle && go -C FibTitan tool cover -func cov_oracle.out)` (vérifier `>= 95,0 %`, purge garantie `D-08`).
  - [ ] **Commit** : `feat(FibTitan/oracle): implémenter ExactBitlen 128b, Sinclair-7, 42 ForbiddenPrimes, 16..32 CSPRNG et TitanCert v1/v1.1`

---

#### `T0.6` — Feuille pure #4 : Sonde matérielle paresseuse WSL2/Windows *fail-closed*, `Next15SmoothLen` & `SolveOptimalToomChain` (`internal/sysinfo`)

- **Objectif & IDs PRD couverts** : Implémenter la sonde matérielle scindée POSIX (`probe_unix.go` avec `min(statfs(spillDir), statfs("/mnt/c"))` *fail-closed* sous WSL2) et Windows (`probe_windows.go` via `kernel32.dll`, `0` dep, fin de boucle `parent == probePath`), le rejet `FAT32`/`vfat`/`msdos`/`G:\`/`fuse.drivefs`, la calibration `B_leaf_GPU = 3 · 2^26` (`1,50 Gio`) + Datacenter (`D-02`), `Next15SmoothLen`, le solveur `SolveOptimalToomChain` (ordre décroissant `{6..2}`, coût total `T_GPU + T_NVMe`, `RAMMode` & `SB2x2`/`SB3x3`), et `PlanExecution` aligné sur `calc`/`list` (`E-11`). Couvre `EF-04`, `EF-05`, `EF-06`, `EF-11`, `ENF-03`, `ENF-04`, `ENF-07`, `ENF-08`, `D-01`, `D-02`, `D-05`, `E-03`, `E-04` (sonde *fail-closed*), `E-05` (défaut `1,50 Gio` + RAM-Aware), `E-06`, `E-11`, `R-01`, `R-02`, `PRD.md` §3.1–§3.2, §4.2, §4.4.5, §6.1.3.
- **Fichiers** :
  - *Create* : `FibTitan/internal/sysinfo/doc.go`, `FibTitan/internal/sysinfo/probe.go`, `FibTitan/internal/sysinfo/probe_unix.go`, `FibTitan/internal/sysinfo/probe_windows.go`.
  - *Test* : `FibTitan/internal/sysinfo/sysinfo_test.go`.
- **Interfaces** :
  - *Consumes* : stdlib Go uniquement (`bufio`, `context`, `errors`, `fmt`, `math`, `math/bits`, `os`, `os/exec`, `path/filepath`, `runtime`, `strconv`, `strings`, `syscall`, `time`). *(Note : `sysinfo` est une feuille pure #4, il n'importe donc pas `internal/oracle` ; il inclut un helper interne privé `estimateBitlenExact` en 128 bits identique aux 4 constantes de §4.5.2, vérifié par test contre les paliers du PRD.)*
  - *Produces* (`package sysinfo`) :
    - Constantes :
      - `R0MaxIndex uint64 = 93`, `R1AutoMaxIndex uint64 = 50_000_000`
      - `MinConfigurableLeafLimbs uint64 = 32`, `Max15SmoothNTTLen uint64 = 15 << 32` (`64_424_509_440`)
      - `DefaultGPULeafLimbs uint64 = 3 << 26` (`201_326_592` limbes = `1,50 Gio`, $M = 3 \cdot 2^{27} = 3,00\text{ Gio}$ VRAM, `D-02`)
      - `DiskSafetyMarginBytes uint64 = 35 << 30` (`35 Gio`), `RAMOSMarginBytes uint64 = 6 << 30` (`6 Gio`), `ProfileBMinFreeBytes uint64 = 515 << 30`
      - `DiskProfileA = "A"`, `DiskProfileB = "B"`
    - Erreurs sentinelles : `ErrSpillFilesystemRejected`, `ErrInsufficientDiskBudget`, `ErrInsufficientRAMBudget`, `ErrInvalidNTTLen`, `ErrInvalidLeafLimbs`, `ErrInprocRAMExceeded`.
    - Types :
      - `HostInfo`: `OS`, `Arch`, `GoVersion`, `CPUCores int`, `RAMTotalBytes`, `RAMAvailBytes`, `SpillDir`, `SpillFS`, `SpillFSSafe bool`, `DiskFreeBytes`, `DiskUsableBytes`, `WSL2 bool`, `WSLMntCFreeBytes`, `DiskProfile string`, `HasGPU bool`, `GPUName string`, `GPUVRAMTotalBytes`, `GPUVRAMFreeBytes`, `CPUWorkerPath`, `CUDAWorkerPath string`.
      - `ToomPlanRequest` *(aligné `M2` `T2.5`)* : `OperandLimbs`, `LeafLimbs`, `RAMAvailBytes`, `PhysFreeBytes uint64`, `CompactMode`, `CheckpointPolicy string`, `IsSquare`, `GPUGarner bool`, `LeafSecSq`, `LeafSecMul`, `NVMeAggGBs float64` (défauts `0.59`, `1.05`, `3.0` lorsque `<= 0`).
      - `ToomPlan` *(aligné `M2` `T2.5`)* : `CompactRoot int` (`0|2|3`), `Chain []int`, `RAMMode string`, `PeakRAMBytes uint64`, `PeakDiskBytes uint64`, `CheckpointBytes uint64`, `EstimatedLeaves uint64`, `EstimatedRWFactor float64`, `EstimatedCostSec float64`.
      - `PlanOptions`: `TargetN uint64`, `Engine string`, `Format string`, `LeafLimbsOverride uint64`, `CompactMode string`, `SpillDir string`, `WorkerDir string`, `PunchHole bool`, `CheckpointPolicy string`.
      - `ExecutionPlan` *(tags JSON alignés §1.2 et `T3.2`)* : `N uint64`, `Regime string`, `Engine string`, `Strategy string`, `Bitlen uint64`, `Limbs uint64`, `ResultBytes uint64`, `LeafLimbs uint64`, `LeafNTTLen uint64`, `ToomChain []int`, `CompactRoot int`, `RAMMode string`, `PeakRAMBytes uint64`, `PeakDiskBytes uint64`, `RAMAvailBytes uint64`, `DiskFreeBytes uint64`, `DiskUsableBytes uint64`, `DiskProfile string`, `ProbeInvoked bool`, `LocalCUCost uint64`, `OK bool`, `Reason string`.
    - Fonctions exportées :
      - `func ShouldUseInproc(engine string, maxN, leafLimbs uint64) bool` (source unique de vérité pour `calc`/`list`/`plan` : `engine == "inproc" || (engine == "auto" && maxN <= R1AutoMaxIndex && leafLimbs == 0)` — ferme `E-11`).
      - `func ProbeRAMOnly() (totalBytes, availBytes uint64, err error)` (zéro `nvidia-smi`, zéro `statfs`, zéro sous-processus ; utilisé pour la garde `E-06` `--engine inproc` lorsque `N > 50M`).
      - `func Probe(ctx context.Context, spillDir, workerDir string) (*HostInfo, error)` (paresseuse : jamais appelée pour $\mathcal{R}_0/\mathcal{R}_1$ ; invoque uniquement `"nvidia-smi"` sans shell avec `CommandContext` timeout `3 s`).
      - `func IsUnsafeSpillPath(path, fsType string) (bool, string)` (rejette `FAT32`, `vfat`, `msdos`, `fuse.drivefs`, préfixes `G:\`, `g:\`, `/mnt/g`, `/mnt/g/...`).
      - `func Next15SmoothLen(minLen uint64) (uint64, error)` (`r0 ∈ {1, 3, 5, 15}`, `0 <= k <= 32`, plancher `32`, plafond `15 << 32`).
      - `func CalibrateGPULeafLimbs(vramTotalBytes uint64) uint64` (`<= 20 Gio -> 3<<26` [`1,50 Gio`] ; `<= 28 Gio -> 5<<26` [`2,50 Gio` `L4`] ; `<= 48 Gio -> 1<<29` [`4,00 Gio` `A100 40G`] ; `<= 88 Gio -> 1<<30` [`8,00 Gio` `A100/H100 80G`] ; `> 88 Gio -> 5<<28` [`10,00 Gio` `G4 96G`], `D-02`).
      - `func SolveOptimalToomChain(req ToomPlanRequest) (ToomPlan, error)` (arités décroissantes strictes `k_0 >= k_1 >= ...` dans `{6, 5, 4, 3, 2}`, coût total `T_GPU + T_NVMe`, gestion des libellés canoniques `RAMMode` du PRD : `"100%_RAM"`, `"FULL_RAM(L>=1)"`, `"HALF_RAM(acc_L1+L>=2)"`, `"FULL_RAM(L>=2)"`, `"SB2+FULL_RAM(L>=2)"`, `"SB2+HALF_RAM(acc_L2)"`, `"SB3+FULL_RAM(L>=2)"`, et surcoût `CheckpointBytes` selon `CheckpointPolicy`).
      - `func PlanExecution(opts PlanOptions, host *HostInfo) (*ExecutionPlan, error)` (si `ShouldUseInproc` : `host` peut être `nil`, `ProbeInvoked = false`, vérifie `E-06` si `N > 50M` ; sinon valide `IsUnsafeSpillPath`, `DiskFreeBytes > 0` *fail-closed*, `PeakDiskBytes <= DiskUsableBytes`, `PeakRAMBytes <= RAMAvailBytes`).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/sysinfo/sysinfo_test.go`)** :
    - `TestNext15SmoothLen` : vérifie `0 -> 32`, `32 -> 32`, `33 -> 40` (`5*8`), `41 -> 48` (`3*16`), `49 -> 60` (`15*4`), `61 -> 64`, `402653184 -> 402653184` (`3*2^27`), `Max15SmoothNTTLen -> Max15SmoothNTTLen`, `Max15SmoothNTTLen + 1 -> ErrInvalidNTTLen`.
    - `TestIsUnsafeSpillPath` : rejette `("D:\\tmp", "FAT32")`, `("/mnt/d", "vfat")`, `("/mnt/d", "msdos")`, `("G:\\My Drive\\fib", "NTFS")`, `("/mnt/g/fib", "9p")`, `("/content/drive", "fuse.drivefs")` ; accepte `("/var/tmp/spill", "ext4")` et `("C:\\Temp", "NTFS")`.
    - `TestProbeWSL2FailClosedMinMntC` : injecte des fixtures de `/proc/version` (`microsoft-standard-WSL2`), `/proc/mounts` (`ext4` + `/mnt/c 9p aname=drvfs`) et `statfsFn` simulé (`statfs("/tmp") = 939 Gio`, `statfs("/mnt/c") = 447 Gio`) -> vérifie `DiskFreeBytes == 447 Gio`, `DiskUsableBytes == 412 Gio`, `DiskProfile == "A"` ; puis injecte `/mnt/c` inaccessible (`ENOENT`) -> vérifie échec *fail-closed* `ErrInsufficientDiskBudget` (`E-04`).
    - `TestProbeWindowsMissingDriveTerminates` : teste l'ascension `resolveExistingAncestry` sur un lecteur inexistant (`Z:\nonexistent\deep\path`) -> termine sans boucle infinie (`parent == probePath`) et retourne une erreur explicite (`E-03`).
    - `TestSolveOptimalToomChainDescendingAndTotalCost` : vérifie que pour tout `F(250B)`, `F(500B)`, `F(1T)`, `F(1.5T)`, `F(2T)`, `F(2.42T)` sous `HostInfo` Profil A (`50,98 Gio` RAM, `447 Gio` libres / `412 Gio` utiles, `B_leaf_GPU = 1,50 Gio`, `GPUGarner = true`), la chaîne est strictement décroissante (`k_0 >= k_1 >= ...`), `PeakRAMBytes <= 45 Gio`, `PeakDiskBytes + CheckpointBytes <= 412 Gio`, que `F(100B)` choisit `RAMMode == "100%_RAM"`, `F(1T)` choisit `RAMMode == "FULL_RAM(L>=1)"` (`~161,6 Gio`, `CheckpointBytes == 0` en `"half"`), `F(2T)` choisit `[6,5,2]` avec `RAMMode == "HALF_RAM(acc_L1+L>=2)"` (`<= 355 Gio`), `F(2,42T)` bascule en `CompactRoot == 2` (`SB2x2`, `RAMMode == "SB2+FULL_RAM(L>=2)"`, `<= 350 Gio` sans checkpoint et `CheckpointBytes == 0,25× S(N)` en `"half"`), et `F(4T)` échoue sous Profil A (`412 Gio`) mais réussit sous Profil B (`935 Gio` libres / `900 Gio` utiles) avec un coût total moindre que `[6,6,3]` (`[6,5,4]`).
    - `TestPlanExecutionParityE11AndInprocGuardE06` : vérifie `PlanExecution(N=10, Engine="auto", LeafLimbsOverride=64)` ne reste PAS en `R0` (`Regime != "R0"`, ferme `E-11`) ; vérifie `PlanExecution(N=1T, Engine="inproc")` sur hôte `50 Gio` RAM rejette avec `ErrInprocRAMExceeded` (`E-06`).
    - `TestCalibrateGPULeafLimbsDatacenter` : vérifie les 5 paliers `D-02` (`16G -> 1,50 Gio`, `24G -> 2,50 Gio`, `40G -> 4,00 Gio`, `80G -> 8,00 Gio`, `96G -> 10,00 Gio`).
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/sysinfo` -> échec attendu.
  - [ ] **Implémenter `probe.go`, `probe_unix.go`, `probe_windows.go`** :
    - `probe_unix.go` (`//go:build unix`) : parse `/proc/meminfo` (`MemTotal`, `MemAvailable`), `/proc/version`, `/proc/mounts` (longest prefix match), `syscall.Statfs`, logique *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))` lorsque WSL2 + `ext4`.
    - `probe_windows.go` (`//go:build windows`) : appelle `syscall.NewLazyDLL("kernel32.dll")` (`GlobalMemoryStatusEx`, `GetDiskFreeSpaceExW`, `GetVolumeInformationW`, `0` dépendance tierce, même convention que `FibCPUGPU/internal/sysinfo/probe_windows.go`), avec boucle `filepath.Dir` terminant impérativement dès `parent == probePath` (`E-03`) et échec *fail-closed* (aucun repli RAM/FS factice). Les appels Win32 `LazyProc.Call` utilisent exclusivement `unsafe.Pointer`/`unsafe.Sizeof` sur les 3 structures/tampons Win32 (confiné sous `//go:build windows` et verrouillé par l'invariant AST `NoUnsafeImports` en `T0.13`, `0` `unsafe` sur 100 % du code Linux/WSL2 et de tous les autres fichiers Go).
    - Sonde GPU `probeGPU(ctx)` : `exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name,memory.total,memory.free", "--format=csv,noheader,nounits")` (zéro shell, timeout `3 s`, binaire dans la liste blanche `SEC-EXEC-01`).
    - Implémenter `SolveOptimalToomChain` sur toutes les chaînes décroissantes `{6, 5, 4, 3, 2}` jusqu'à profondeur `4` (plus racines compactes `SB2x2`/`SB3x3` si `CompactMode ∈ {"auto", "sb2", "sb3"}`), évaluant `RAMMode` (`"100%_RAM"`, `"FULL_RAM(L>=1)"`, `"HALF_RAM(acc_L1+L>=2)"`, `"FULL_RAM(L>=2)"`, `"SB2+FULL_RAM(L>=2)"`, `"SB2+HALF_RAM(acc_L2)"`, `"SB3+FULL_RAM(L>=2)"`), `PeakRAMBytes`, `PeakDiskBytes`, `CheckpointBytes`, `EstimatedLeaves`, `EstimatedRWFactor` et `EstimatedCostSec = T_GPU + T_NVMe` calibré sur `PRD.md` §3.4 (défauts `LeafSecSq = 0.59`, `LeafSecMul = 1.05`, `NVMeAggGBs = 3.0`).
  - [ ] **Valider (cross-OS + couverture)** :
    - `go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic ./internal/sysinfo` (`> 90 %` statements)
    - `GOOS=windows go -C FibTitan vet ./internal/sysinfo` ET `GOOS=linux go -C FibTitan vet ./internal/sysinfo` (`0` erreur sur les deux OS, `E-03`).
  - [ ] **Commit** : `feat(FibTitan/sysinfo): scinder probe_unix/probe_windows fail-closed (/mnt/c), Next15SmoothLen et SolveOptimalToomChain`

---

#### `T0.7` — Moteur rapide Go en processus : Régimes $\mathcal{R}_0$ (`uint64`) & $\mathcal{R}_1$ (Takahashi-GMP 2-carrés `V3` + Lucas 1-produit + DAG `list` + garde RAM `E-06`) (`internal/fastpath`)

- **Objectif & IDs PRD couverts** : Implémenter le calcul en processus Go $\mathcal{R}_0$ (`F(0)..F(93)` en registres `uint64`, `< 1 ms`) et $\mathcal{R}_1$ (`F(94)..F(50M)` en récurrence Takahashi-GMP 2-carrés purs `V3` + pas final unifié Lucas 1-produit), avec exécution du Milestone DAG (`ComputeDAG`) sans violer la bijection `10/11/4`, garde RAM pré-vol `E-06`, témoins Cassini mod $M_1$ + `step_mod_ok` mod $(M_1, M_2)$, et scellement `TitanCert`. Couvre `EF-01`, `EF-02`, `EF-06`, `ENF-01`, `ENF-04`, `ENF-05` (`< 1 ms` inproc), `D-08`, `E-06`, `E-10` (volet $\mathcal{R}_1$), `E-22`, `PRD.md` §4.3, §8.3 (`7/7` vecteurs dont `F(1M)`).
- **Fichiers** :
  - *Create* : `FibTitan/internal/fastpath/doc.go`, `FibTitan/internal/fastpath/fastpath.go`.
  - *Test* : `FibTitan/internal/fastpath/fastpath_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/fibc`, `internal/oracle` (**strictement 2 arêtes — zéro import `internal/dag`** pour préserver la bijection `10/11/4`), stdlib Go (`context`, `errors`, `fmt`, `io`, `math/big`, `math/bits`, `time`).
  - *Produces* (`package fastpath`) :
    - `var ErrRAMBudgetExceeded, ErrInvalidDAGPlan error`.
    - `type Options struct { SciPrecision int; ChallengePrimes int; MaxRAMBytes uint64; EmitV11Stats bool; WriteFIBC io.Writer }` (`ChallengePrimes` dans `[16, 32]`, défaut `16`).
    - `type DAGOp string` (`DAGOpSmall = "SMALL"`, `DAGOpDouble = "DOUBLE"`, `DAGOpDoubleAdd1 = "DOUBLE_ADD1"`, `DAGOpAddDelta = "ADD_DELTA"`, `DAGOpTriple = "TRIPLE"`).
    - `type DAGNode struct { ID int; N uint64; Op DAGOp; ParentA int; ParentB int; Delta uint64; FreeParents []int }` (types locaux découplés de `internal/dag`, mappés par `internal/cli`, alignés `M1` `T1.10`).
    - `type DAGPlan struct { Nodes []DAGNode; TargetNodeIDs []int }`.
    - `type Result struct { N uint64; Regime string; Bitlen uint64; Limbs uint64; FIBCSHA256 string; BoundarySHA256 string; Sci string; ElapsedMS uint64; RAMPeakBytes uint64; Certificate oracle.TitanCertificate }`.
    - `func EstimateR1RAMBytes(n uint64) uint64` (`max(64 Kio, 6 * ResultBytes)` pour `n >= 94`, `4096` pour `n <= 93`).
    - `func ComputeSingle(ctx context.Context, n uint64, opts Options) (*Result, error)`
    - `func ComputeDAG(ctx context.Context, plan DAGPlan, opts Options) ([]*Result, error)` (exécute le DAG en partageant les paires `(F(m), F(m+1))`, libérant immédiatement `FreeParents` et restituant les résultats dans l'ordre exact de `TargetNodeIDs`).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/fastpath/fastpath_test.go`)** :
    - `TestComputeSingleAll7GoldenVectors` : calcule `F(0)`, `F(1)`, `F(2)`, `F(10)`, `F(93)`, `F(94)` et **`F(1_000_000)`** ; vérifie `Regime` (`"R0"` pour `0..93`, `"R1"` pour `94` et `1M`), `Bitlen`, `Limbs`, `Sci` (`P=7`), les `7/7` SHA-256 exacts (`PRD.md` §8.3, dont `F(1M) == "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"`), `oracle.VerifyCertCore(&res.Certificate) == nil`, `ParentCassiniOK == true`, `StepModOK == true`, et `len(Certificate.ChallengePrimes) == 16`.
    - `TestComputeSingleR0LatencyUnder1ms` : mesure `ComputeSingle(ctx, 10, opts)` sur `20` exécutions chaudes -> médiane **`< 1 ms`** (`ENF-05`).
    - `TestComputeSingleParityOddEvenTakahashiV3` : vérifie `F(94)..F(250)` (pairs et impairs, incluant `m=1` sans emprunt) contre la récurrence additive simple `a, b = b, a+b`.
    - `TestComputeSingleRAMGuardE06` : appelle `ComputeSingle(ctx, 1_000_000_000_000, Options{MaxRAMBytes: 50 << 30})` -> rejette **avant toute allocation** avec `errors.Is(err, ErrRAMBudgetExceeded)` (`E-06`).
    - `TestComputeDAGMatchesSingleAndFreesParents` : construit un `DAGPlan` pour `[10, 93, 94, 1000, 1005, 3000, 1000]` (couvrant `SMALL`, `DOUBLE`, `DOUBLE_ADD1`, `ADD_DELTA`, `TRIPLE`, déduplication) -> vérifie que chaque `Result` est bit-identique (`FIBCSHA256`, `Sci`, `Bitlen`) à `ComputeSingle` et que l'annulation `ctx` interrompt proprement `ComputeDAG`.
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/fastpath` -> échec de compilation attendu.
  - [ ] **Implémenter `internal/fastpath/doc.go` et `internal/fastpath/fastpath.go`** :
    - Garde pré-vol : si `opts.MaxRAMBytes > 0 && EstimateR1RAMBytes(n) > opts.MaxRAMBytes` $\to$ retourner `ErrRAMBudgetExceeded` avant toute allocation (`E-06`).
    - Voie $\mathcal{R}_0$ (`n <= 93`) : calcul en registres `uint64`, contrôle Cassini mod $M_1$, encodage direct `"FIBC"` v1 (`<= 40 o`), `BoundarySHA256`, `FormatScientificFromLimbs`, tirage `16..32` premiers et scellement `TitanCert`.
    - Voie $\mathcal{R}_1$ (`n >= 94`) : préfixe glouton `uint64` (`<= 93`) sur `k = n / 2`, puis boucle intérieure **Takahashi-GMP 2-carrés purs `V3`** (`PRD.md` §4.3) : `A = F(m)^2`, `B = F(m+1)^2`, `F(2m+1) = B + A`, `F(2m) = (2B + 2) - 3A` (si `m` impair) ou `2B - (3A + 2)` (si `m` pair), avance d'un pas par addition si bit courant == 1 ; vérification `ctx.Err()` à chaque itération ; témoin Cassini sur $(F(k), F(k+1))$ mod $M_1$, puis **pas final unifié de Lucas à 1 produit** $L(k) = 2F(k+1) - F(k)$, $F(2k) = F(k)\cdot L(k)$ ou $F(2k+1) = F(k+1)\cdot L(k) - (-1)^k$ ; témoin `step_mod_ok` mod $(M_1, M_2)$.
    - Conversion `big.Int` $\to$ limbes `uint64` LSW-first (`Bits()` portable 64b), streaming `"FIBC"` v1 (en mémoire vers `io.Discard` ou `opts.WriteFIBC` + SHA-256), `sci61`, tirage CSPRNG post-calcul et scellement `TitanCert` (`v1` ou `v1.1` si `EmitV11Stats`).
    - `ComputeDAG` : exécute les `Nodes` en ordre topologique en stockant les paires `(F(m), F(m+1))` dans une carte `live[id]`, applique `ADD_DELTA` (additions successives $O(L)$), `TRIPLE` ($F(3k) = F(k)\cdot(5F(k)^2 + 3(-1)^k)$ sans emprunt ou via `DOUBLE`+addition), `DOUBLE`/`DOUBLE_ADD1` (`V3`), et `delete(live, pid)` sur `FreeParents`.
  - [ ] **Valider (succès + couverture + bench R0)** : `go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic ./internal/fastpath` (`> 92 %` statements).
  - [ ] **Commit** : `feat(FibTitan/fastpath): implémenter R0 uint64 (<1ms), R1 Takahashi-GMP 2-carrés V3, DAG list et garde RAM E-06`

---

#### `T0.8` — Transport IPC JSONL `v4` Commit-Then-Challenge, `stderr <= 64 Kio`, `Kill` sur erreur & publication atomique (`internal/protocol`)

- **Objectif & IDs PRD couverts** : Implémenter l'automate IPC JSONL `v4` (`MaxLineBytes = 4096`, `io.LimitReader(r, MaxLineBytes+1)`), l'exécution directe sans shell liste blanche (`fibtitan-cpu`, `fibtitan-cuda`), le tampon circulaire `cmd.Stderr <= 64 Kio`, l'arrêt forcé `cmd.Process.Kill()` avant `cmd.Wait()` sur toute erreur de handshake/protocole/contexte, la propagation dans `INIT` de `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode`, `checkpoint_*`, `keep_checkpoints`, `merkle_chunk_bytes` et `dag`, la vérification pré-défi + tirage CSPRNG `16..32` post-`COMMIT_ITEM`, et la validation `verifyCommittedFIBCFile` en $O(1)$ RAM suivie de `os.Rename` atomique (et purge garantie `.fibc.tmp` sur erreur/annulation). Couvre `EF-08`, `EF-09`, `ENF-06`, `ENF-07`, `ENF-09`, `D-04`, `D-07`, `D-08`, `E-07`, `E-08`, `E-09`, `E-10`, `E-12`, `E-19`, `ARC-06`, `PRD.md` §5.1, §5.4.
- **Fichiers** :
  - *Create* : `FibTitan/internal/protocol/doc.go`, `FibTitan/internal/protocol/protocol.go`.
  - *Test* : `FibTitan/internal/protocol/protocol_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/fibc`, `internal/oracle` (**strictement 2 arêtes — zéro import `internal/dag`**), stdlib Go (`bufio`, `bytes`, `context`, `encoding/json`, `errors`, `fmt`, `io`, `os`, `os/exec`, `path/filepath`, `strings`, `sync`, `time`).
  - *Produces* (`package protocol`) :
    - Constantes : `ProtocolVersion = 4`, `MaxLineBytes = 4096`, `MaxStderrBytes = 64 * 1024` (`65536`, `E-19`).
    - Erreurs sentinelles : `ErrWorkerBinaryDisallowed`, `ErrWorkerBinaryMissing`, `ErrLineTooLong`, `ErrProtocolViolation`, `ErrWorkerError`, `ErrChallengeMismatch`, `ErrCommittedFileMismatch`.
    - Types messages IPC `v4` exacts (`PRD.md` §5.1, alignés §1.2, `T1.5` et `T2.8`) :
      - `DAGNodePayload { ID int; N uint64; Op string; ParentA int; ParentB int; Delta uint64; FreeParents []int }` & `DAGPayload { Nodes []DAGNodePayload; TargetNodeIDs []int }`.
      - `InitMessage` (`type:"INIT"`, `protocol_version:4`, `mode`, `targets`, `format`, `sci_precision`, `punch_hole`, `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode`, opt. `output_tmp_path`, `spill_dir`, `threads`, `merkle_chunk_bytes`, `checkpoint_dir`, `checkpoint_policy`, `resume_path`, `keep_checkpoints`, `dag`).
      - `ProgressMessage` (`type:"PROGRESS"`, `phase`, `step`, `total_steps`, `elapsed_ms`).
      - `CommitItemMessage` (`type:"COMMIT_ITEM"`, `item_index`, `n`, `engine`, `regime`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `parent_cassini_ok`, `step_mod_ok`, opt. `merkle_chunk_bytes`, `merkle_root_sha256`).
      - `ChallengeItemMessage` (`type:"CHALLENGE_ITEM"`, `item_index`, `primes`).
      - `ProofItemMessage` (`type:"PROOF_ITEM"`, `item_index`, `residues`).
      - `DoneMessage` (`type:"DONE"`, `items_completed`, `peak_disk_bytes`, opt. `ram_peak_bytes`).
      - `ErrorMessage` (`type:"ERROR"`, `message`).
    - `type SessionConfig struct { WorkerBinaryPath string; Init InitMessage; ChallengePrimes int; FinalOutputPath string; EmitV11Stats bool; ProgressWriter io.Writer; Quiet bool; RandReader io.Reader }`.
    - `type SessionResult struct { Items []CommittedResult; PeakDiskBytes uint64; RAMPeakBytes uint64; ElapsedMS uint64; StderrTail string }`.
    - `func RunSessionStreams(ctx context.Context, stdin io.Writer, stdout io.Reader, cfg SessionConfig) (*SessionResult, error)` (testable en mémoire sans sous-processus).
    - `func RunWorkerProcess(ctx context.Context, cfg SessionConfig) (*SessionResult, error)` (valide nom de base allowlist `fibtitan-cpu`/`fibtitan-cuda`, `os.Stat`, lance `exec.CommandContext(ctx, absPath, "--stdio-v4")` sans shell, `cmd.Stderr = newBoundedRingBuffer(MaxStderrBytes)`, prépare `.fibtitan-*.fibc.tmp` si `format == "bin"`, appelle `Kill()` avant `Wait()` sur toute erreur, vérifie `.fibc.tmp` via `verifyCommittedFIBCFile` en $O(1)$ RAM avant `os.Rename`, et supprime `.fibc.tmp` sur tout échec).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/protocol/protocol_test.go`)** :
    - `TestProtocolHappyPathCommitThenChallenge` : simule via `io.Pipe` un worker honnête produisant `PROGRESS` -> `COMMIT_ITEM` (`F(94)`) -> reçoit `CHALLENGE_ITEM` (`16` premiers 63b) -> répond `PROOF_ITEM` -> `DONE` ; vérifie la ligne `PROGRESS` formatée `[worker] phase=... step=.../... elapsed=...ms`, `INIT` contenant `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode` (`E-09`), et `oracle.VerifyCertCore` vert.
    - `TestProtocolOversizedLineRejected` : envoie `4 097` octets sans `\n` -> vérifie que `readNextControlMsg` échoue immédiatement avec `ErrLineTooLong` sans allouer au-delà de `MaxLineBytes + 1` (`E-12`).
    - `TestProtocolBoundedStderrRing64KiB` : écrit `256 Kio` dans le `boundedRingBuffer` -> vérifie `Len() == 65536` et conservation exacte des `64 Kio` de queue (`E-19`).
    - `TestProtocolRejectsProtocolViolations` : rejette `protocol_version != 4`, `PROOF_ITEM` avant `COMMIT_ITEM`, `item_index` hors séquence, `bitlen != ExactBitlen(n)`, `boundary_sha256` incohérent, `sci` incohérent avec la re-dérivation Go `sci61`, `parent_cassini_ok == false`, `step_mod_ok == false`, résidu modulaire faux (`ErrChallengeMismatch`), message `ERROR` worker (`ErrWorkerError`), `DONE.items_completed != len(targets)`.
    - `TestProtocolKillsWorkerOnHandshakeError` : utilise le motif `TestHelperProcess` Go (auto-exécutant le binaire de test uniquement dans `*_test.go`) pour lancer un faux worker qui envoie une ligne invalide puis dort `30 s` ; vérifie que `RunWorkerProcess` (via helper interne ou test d'arrêt) tue le processus immédiatement (`< 2 s`, zéro attente `30 s`, `E-12`).
    - `TestProtocolRejectsDisallowedWorkerBinary` : appelle `RunWorkerProcess` avec `bash`, `sh`, `cmd.exe`, `/usr/bin/echo` -> rejette immédiatement avec `ErrWorkerBinaryDisallowed` (`SEC-EXEC-01`).
    - `TestProtocolBinModeAtomicPublishAndCleanupOnFailure` : (1) succès : écrit une trame `F(94)` valide dans `output_tmp_path`, vérifie que `verifyCommittedFIBCFile` valide `FIBCSHA256` + `BoundarySHA256` et publie atomiquement à `FinalOutputPath` sans laisser de `.fibc.tmp` ; (2) corruption d'un octet dans `.fibc.tmp` -> retourne `ErrCommittedFileMismatch`, supprime `.fibc.tmp`, et `FinalOutputPath` n'existe pas (`ENF-09`, `D-08`).
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/protocol` -> échec de compilation attendu.
  - [ ] **Implémenter `internal/protocol/doc.go` et `internal/protocol/protocol.go`** :
    - `boundedRingBuffer` thread-safe (`sync.Mutex`) de capacité fixe `MaxStderrBytes = 65536`.
    - `readNextControlMsg(r *bufio.Reader)` lisant via `io.LimitReader(r, MaxLineBytes+1)` caractère/tranche jusqu'à `\n` ; rejette toute ligne `> MaxLineBytes` avec `ErrLineTooLong`.
    - Validation du chemin worker : `filepath.Base(abs)` strictement dans `{"fibtitan-cpu", "fibtitan-cuda", "fibtitan-cpu.exe", "fibtitan-cuda.exe"}` (aucune affectation `cmd.Path = ...`, passe directement `absPath` à `exec.CommandContext(ctx, absPath, "--stdio-v4")` — conforme `E-07`).
    - Validation pré-défi sur `COMMIT_ITEM` : `ExactBitlen`, `LimbsCount`, `BoundarySHA256`, `FastDoublingMod2Pow64W`, `VerifyTopLimbsBinet`, re-dérivation `fibc.FormatScientific61` comparée à `commit.Sci`, `ParentCassiniOK && StepModOK`, puis seulement `oracle.DrawChallengePrimesFrom` (`16..32`).
    - Sur toute erreur après `cmd.Start()`, fermer `stdin`, appeler `_ = cmd.Process.Kill()` (en ignorant `os.ErrProcessDone`) avant `cmd.Wait()`, et purger `.fibc.tmp`.
  - [ ] **Valider (succès + couverture)** : `go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic ./internal/protocol` (`> 90 %` statements).
  - [ ] **Commit** : `feat(FibTitan/protocol): implémenter l'automate IPC JSONL v4 borné, stderr 64 Kio, Kill sur erreur et publication atomique`

---

#### `T0.9` — Parseur CLI manuel 0-`flag` (`ENG-ALL-01`, `ARC-07`), Orchestrateur des `7` sous-commandes avec purge `D-08` (`internal/cli`) & Point d'entrée (`cmd/fibtitan`)

- **Objectif & IDs PRD couverts** : Implémenter le parseur CLI sans `flag` (toutes les `7` sous-commandes et tous les drapeaux `PRD.md` §7.2, grammaire `ParseIndex` stricte `ENG-ALL-01`, codes `ARC-07` `0/2/3/4/5`), l'orchestrateur unifié (`calc`, `list`, `verify`, `plan`, `doctor`, `version`, `help`) respectant `0` sonde en $\mathcal{R}_0/\mathcal{R}_1$, la purge intégrale `D-08` de `--spill-dir` et `--checkpoint-dir` (sauf `--keep-checkpoints`), la lecture bornée `io.LimitReader` de `.cert.json`, l'affichage honnête `SEC-CERT-01` (`CERT_CONSISTENT_NOT_E2E_PROOF`), et le binaire `cmd/fibtitan/main.go`. Couvre `EF-01`..`EF-09`, `EF-11`, `ENF-05`, `ENF-08`, `ENF-09`, `SEC-CERT-01`, `SEC-CERT-02`, `D-04`, `D-07`, `D-08`, `E-01`, `E-06`, `E-08`, `E-11`, `E-14`, `E-17a`, `E-21`, `ARC-07`, `ENG-ALL-01`.
- **Fichiers** :
  - *Create* : `FibTitan/internal/cli/doc.go`, `FibTitan/internal/cli/parse.go`, `FibTitan/internal/cli/run.go`, `FibTitan/internal/cli/cli_test.go`, `FibTitan/cmd/fibtitan/main.go`, `FibTitan/cmd/fibtitan/main_test.go`.
- **Interfaces** :
  - *Consumes* : `internal/dag`, `internal/fastpath`, `internal/fibc`, `internal/oracle`, `internal/protocol`, `internal/sysinfo` (`6` arêtes exactes pour `internal/cli` ; `1` arête `cmd/fibtitan -> internal/cli`).
  - *Produces* (`package cli`) :
    - `var Version = "0.1.0-m0"`, `var Commit = "unknown"` (`E-17a`).
    - Constantes `ARC-07` (`D-07`, `E-17a`) : `ExitOK = 0`, `ExitUsage = 2`, `ExitVerifyFail = 3`, `ExitRuntimeIO = 4`, `ExitTimeout = 5`.
    - `const MaxCertFileBytes = 64 * 1024` (`E-14`).
    - `func ParseIndex(raw string) (uint64, error)` (strict `ENG-ALL-01`, `E-21` : rejette espaces, `+`/`-`, zéros de tête `"00"`, `"00010"`, `"01K"`, `_` en tête/fin/consécutif/`10_K`, `0x10`, `1e9`, vide, overflow `> 2_500_000_000_000_000_000` ; accepte `"0"`, `[1-9](_?[0-9])*[kKmMbBgGtT]?`).
    - `func ParseArgs(args []string) (*Command, error)` :
      - `7` sous-commandes : `calc`, `list`, `verify`, `plan`, `doctor`, `version` (`-v`/`--version`), `help` (`-h`/`--help`).
      - Tous les drapeaux (`--flag val` et `--flag=val`, booléens acceptant explicitement `=true`/`=false` `E-14`) : `--engine` (`auto|inproc|cpu|cuda`), `--format` (`sci|bin|none`), `-p`/`--precision` (`[1,34]`, défaut `7`), `--challenge-primes` (`[16,32]` strict, défaut `16`, `E-08`), `--leaf-limbs` (`0` ou `>= 32`, rejette `1..31` `E-14`), `--spill-dir`, `--punch-hole` / `--no-punch-hole` (défaut `true`), `--compact` (`auto|off|sb2|sb3`, défaut `auto`), `-o`/`--output` (opt-in ; erreur si `--format sci` explicite ou sans `.fibc` ; bascule `--format bin` si `-o *.fibc` sans `--format` explicite `E-14` ; `--format bin` sans `-o` -> `ExitUsage = 2`), `--cert-out`, `--merkle-chunk` (`0` ou puissance de 2 dans `[1M, 64M]`), `--sign-key`, `--verify-pubkey`, `--checkpoint-dir`, `--checkpoint-policy` (`auto|half|quarter|all`, défaut `auto`), `--keep-checkpoints` (défaut `false`, `D-08`), `--resume`, `--worker-dir`, `-t`/`--threads` (`[0, 4096]`), `--timeout` (`> 0`), `--json`, `-q`/`--quiet`.
    - `func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int`
    - Structs JSON exportés exacts (`DoctorJSONReport`, `CalcJSONReport`, `ListJSONReport`, `VerifyJSONReport` incluant `merkle_root_sha256`, `parent_cassini_ok` et `step_mod_ok` `*bool,omitempty` émis uniquement sur `"cert"` — schémas figés en §1.2 alignés `M1` & `M3`).
    - Politique `TitanCert v1.1` par défaut sur `calc`/`list` (`D-08`, `PRD.md` §5.4) : `cli` passe `EmitV11Stats = true` à `fastpath`/`protocol` afin de sceller les 4 statistiques d'exécution (`peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `local_cu_cost = 0`, `*uint64` toujours sérialisés y compris à `0`) dans `"cert_version": "titancert-v1.1"` (`<= 4 Kio`), tout en conservant `"titancert-v1"` (`EmitV11Stats = false`) rétrocompatible pour les appels programmatiques sans extension et pour `verify` (rejet strict de tout champ `v1.1` sur `titancert-v1`).
- **Étapes TDD** :
  - [ ] **Écrire les tests qui échouent (`internal/cli/cli_test.go` et `cmd/fibtitan/main_test.go`)** :
    - `TestParseIndexStrictENGALL01` : valide `"0"`, `"10"`, `"1_000_000"`, `"1M"`, `"250B"`, `"1T"`, `"2500000B"`, `"2_500_000_000_000_000_000"` ; rejette `""`, `" 10"`, `"10 "`, `"-1"`, `"+5"`, `"00"`, `"00010"`, `"01K"`, `"_10"`, `"10_"`, `"1__0"`, `"10_K"`, `"0x10"`, `"1e9"`, `"2500000000000000001"`, `"3T"`.
    - `TestParseFlagsAllSubcommandsAndEdgeCases` : vérifie `--json=false`, `--punch-hole=false`, `--keep-checkpoints=false`, `--quiet=false` (`E-14`) ; rejette `--challenge-primes 8` / `15` / `33` (`E-08`), `--leaf-limbs 1` / `31` (`E-14`), `--format bin` sans `-o`, `-o out.txt --format sci` (`E-14`), `--merkle-chunk 3M` (non puissance de 2), `--precision 0` / `35`, `--timeout -1s` ; vérifie `printHelp` mentionne `help`, `--worker-dir`, `<16..32>`, `--keep-checkpoints` (`E-14`).
    - `TestPlanCalcRoutingParityZeroProbe` : injecte un hook de comptage `probeHook` dans `cli` (variable interne testable) ; vérifie `probeCount == 0` sur `calc 10`, `calc 1000`, `list 10,93,94`, `plan 10`, `plan 50M`, `verify`, `version`, `help` ; et vérifie que `plan 10 --leaf-limbs 64` et `calc 10 --leaf-limbs 64` quittent tous deux $\mathcal{R}_0$ (`E-11`).
    - `TestRunCalcVerifyAndHonestCertStatus` : exécute `calc 94 --cert-out <tmp>/f94.cert.json --json` (défaut `D-08` : aucun `.fibc` créé), vérifie `disk_released == true`, `local_cu_cost == 0`, taille `.cert.json <= 4096 o` ; exécute `verify <tmp>/f94.cert.json --json` -> `status == "CERT_CONSISTENT_NOT_E2E_PROOF"`, `target_kind == "cert"`, `notice` mentionnant explicitement que seul `.fibc` est une preuve de bout en bout (`SEC-CERT-01`, `E-01`) ; rejette un `.cert.json` de `> 64 Kio` (`E-14`). Puis exécute `calc 94 --format bin -o <tmp>/f94.fibc --json` + `verify <tmp>/f94.fibc --json` -> `status == "VERIFIED_END_TO_END"`, `target_kind == "fibc"`, et aucune valeur codée en dur de `ParentCassiniOK`/`StepModOK` (`E-01`).
    - `TestCLIDefaultModePurgesSpillAndCheckpoints` : crée un dossier `--spill-dir` avec un fichier `.fibtitan_slab_test.tmp` et un `--checkpoint-dir` avec `state_a.fibc`/`state_b.fibc`/`checkpoint.json`/`.fibtitan.lock`, exécute `calc 94 --spill-dir <d1> --checkpoint-dir <d2>` (sans `--keep-checkpoints`) -> vérifie `0 o` résiduel dans `<d1>` et `<d2>` (`D-08`) ; puis avec `--keep-checkpoints` -> vérifie que `<d2>` est préservé.
    - `TestRunExitCodesARC07` : vérifie `0` (`version`), `2` (drapeau invalide / indice invalide), `3` (`.fibc` corrompu / `.cert.json` altéré), `4` (`--engine inproc` sur `1T` `E-06` ou worker absent ou `--spill-dir` `G:\`), `5` (contexte annulé / `--timeout` expiré, `D-07`, `E-17a`).
    - `TestMainRunHelper` (`cmd/fibtitan/main_test.go`) : teste `run(ctx, []string{"version"}, &out, &errOut) == 0` et `== 2` sur commande inconnue.
  - [ ] **Exécuter pour vérifier l'échec** : `go -C FibTitan test ./internal/cli ./cmd/fibtitan` -> échec attendu.
  - [ ] **Implémenter `parse.go`, `run.go`, `cmd/fibtitan/main.go`** :
    - Publication atomique `.cert.json` via fichier temporaire dans le dossier cible + `Sync` + `Close` + `os.Rename` + suppression `.tmp` en `defer` sur échec.
    - Helper `purgeRunArtifacts(spillDir, ckptDir string, succeeded, keepCheckpoints bool)` : supprime systématiquement tous les `.fibtitan_slab_*` et `.fibtitan-*.tmp` dans `spillDir` (succès, erreur, timeout, signal) ; en cas de succès avec `ckptDir != ""` et `!keepCheckpoints`, supprime `state_a.fibc`, `state_b.fibc`, `checkpoint.json`, `.fibtitan.lock` (`D-08`).
    - Mappage propre `dag.Plan -> fastpath.DAGPlan` (pour `list` en $\mathcal{R}_0/\mathcal{R}_1$) et `dag.Plan -> protocol.DAGPayload` (pour `list` en $\mathcal{R}_2/\mathcal{R}_3$), préservant la bijection `10/11/4`.
    - Repli `cuda -> cpu` en mode `--engine auto` : si `cuda` absent, re-appelle `sysinfo.PlanExecution` avec `Engine: "cpu"` (`E-09`) et transmet le plan résolu dans `INIT`.
    - Classification centrale `classifyError(err) int` mappant `context.DeadlineExceeded`/`context.Canceled` $\to$ `ExitTimeout (5)`, erreurs intégrité/format/cert/protocole $\to$ `ExitVerifyFail (3)`, erreurs usage $\to$ `ExitUsage (2)`, erreurs infra/disque/RAM/worker/E-S $\to$ `ExitRuntimeIO (4)`.
  - [ ] **Valider (succès + couverture)** : `go -C FibTitan test -race -shuffle=on -count=1 -covermode=atomic ./internal/cli ./cmd/fibtitan` (`> 90 %` statements).
  - [ ] **Commit** : `feat(FibTitan/cli): implémenter la CLI 7 sous-commandes, codes ARC-07, purge D-08 et binaire cmd/fibtitan`

---

#### `T0.10` — Vecteurs dorés `contracts/fib_{0,1,2,10,93,94}.fibc` & Suite de contrats CLI boîte noire (`contracts/cli_contract_test.go`)

- **Objectif & IDs PRD couverts** : Générer les `6` vecteurs dorés binaires `"FIBC"` v1 conformes bit-à-bit aux SHA-256 de `PRD.md` §8.3 et créer la suite de tests boîte noire exécutant le binaire compilé `$FIBTITAN_BIN` (zéro `go run`) sur les `7/7` étalons (`F(0)..F(94)` + `F(1M)`), la latence `F(10)`, les codes `ARC-07`, le statut `SEC-CERT-01` et l'assertion explicite **`0 o` résiduel** dans `--spill-dir` (succès, échec, `--timeout`, signal). Couvre `EF-01`..`EF-08`, `ENF-05`, `ENF-09`, `SEC-CERT-01`, `D-07`, `D-08`, `E-01`, `E-17a`, `ARC-03`, `ARC-07`, `PRD.md` §8.3.
- **Fichiers** :
  - *Create* : `FibTitan/contracts/fib_0.fibc`, `FibTitan/contracts/fib_1.fibc`, `FibTitan/contracts/fib_2.fibc`, `FibTitan/contracts/fib_10.fibc`, `FibTitan/contracts/fib_93.fibc`, `FibTitan/contracts/fib_94.fibc`, `FibTitan/contracts/cli_contract_test.go`.
- **Interfaces** :
  - *Consumes* : binaire compilé via variable d'environnement `FIBTITAN_BIN` (si absent, compilation unique dans `t.TempDir()` via `go build -trimpath` — **jamais `go run`**), stdlib Go uniquement (`package contracts_test`).
  - *Produces* : `6` fichiers binaires de référence + suite de non-régression boîte noire CLI.
- **Étapes TDD** :
  - [ ] **Générer les `6` vecteurs dorés** en utilisant `./build/fibtitan calc <N> --format bin -o contracts/fib_<N>.fibc` pour `N ∈ {0, 1, 2, 10, 93, 94}` (ou via script temporaire supprimé immédiatement) et vérifier leurs tailles (`24, 32, 32, 32, 32, 40`) et SHA-256 exacts (`PRD.md` §8.3).
  - [ ] **Écrire la suite boîte noire (`contracts/cli_contract_test.go`)** :
    - `TestContractAll7GoldenSHA256` : exécute `$FIBTITAN_BIN calc <N> --format bin -o <tmp>/out.fibc --json` pour `0, 1, 2, 10, 93, 94, 1M` ; compare octet-à-octet avec `contracts/fib_*.fibc` et vérifie les `7/7` condensés SHA-256 (`F(1M) == 465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`).
    - `TestContractVerifyGoldenAndForgedCert` : exécute `verify` sur les `6/6` `.fibc` (`exit 0`, `status == "VERIFIED_END_TO_END"`), sur un `.fibc` muté d'1 bit (`exit 3`), sur un `.cert.json` valide (`exit 0`, `status == "CERT_CONSISTENT_NOT_E2E_PROOF"`, `SEC-CERT-01`) et sur un `.cert.json` forgé avec `N > MaxSupportedIndex` ou `bitlen` décalé (`exit 3`, `E-01`).
    - `TestContractR0CLILatency` : mesure `$FIBTITAN_BIN calc 10 --json` sous Linux/WSL2 -> médiane sur `5` exécutions `< 10 ms` (`ENF-05` ; sur Windows où la création de processus est plus lente, asserte `< 250 ms` et documente le seuil WSL2 `< 10 ms`).
    - `TestContractARC07ExitCodes` : vérifie `0` (`version`, `help`, `plan 10 --json`, `doctor --json`), `2` (`calc --bad-flag`, `calc 00010`, `calc 10 --challenge-primes 8`, `calc 10 --leaf-limbs 16`), `3` (`verify` corrompu), `4` (`calc 1T --engine inproc`, `calc 10 --engine cpu --worker-dir <empty>`), `5` (`calc 50M --timeout 1ns`).
    - `TestContractZeroResidualDiskOnSuccessErrorTimeoutSignal` (`D-08`, `ENF-09`) : pour chaque scénario (succès `--format sci --cert-out`, échec `exit 4`, expiration `--timeout` `exit 5`, interruption signal OS), vérifie explicitement que `--spill-dir` contient **`0` fichier et `0 o` résiduel**, que `--checkpoint-dir` est vide après succès (sauf `--keep-checkpoints`), et que le seul artefact conservé par défaut est `.cert.json <= 4096 o`.
    - `TestContractListMultiTargetAndClosedStderr` : exécute `list 10,93,94,100K,100_005,300K --json` (parité exacte) et `version` avec `stderr` fermé (aucune panique, `0` octet `\r`, `stdout` non vide).
  - [ ] **Valider (succès)** : compiler `build/fibtitan`, exporter `FIBTITAN_BIN`, exécuter `go -C FibTitan test -race -shuffle=on -count=1 ./contracts` (`exit 0`).
  - [ ] **Commit** : `test(FibTitan/contracts): ajouter les 6 vecteurs dorés FIBC v1 et la suite boîte noire CLI`

---

#### `T0.11` — Verrouillage architectural par bijection `10/11/4` (`internal/arch_test.go`)

- **Objectif & IDs PRD couverts** : Verrouiller par bijection stricte le graphe de paquets Go (`10` paquets / `11` arêtes / `4` feuilles pures) et détecter tout cycle ou dérive d'import. Couvre `ENF-06`, `ENF-10`, `ARC-01`, `ARC-02`, `PRD.md` §7.1.
- **Fichiers** :
  - *Create* : `FibTitan/internal/arch_test.go`.
- **Interfaces** :
  - *Consumes* : `go list -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' github.com/agbruneau/Fibonacci/FibTitan/...` (`package internal_test`).
  - *Produces* : `TestArchitectureLayering` (bijection aller + retour + détection de cycle + assertion `packages == 10 && edges == 11 && pureLeaves == 4`).
- **Étapes TDD** :
  - [ ] **Écrire `internal/arch_test.go`** avec la carte exacte `allowedImports` (`PRD.md` §7.1) :
    - `"cmd/fibtitan": {"internal/cli"}` (`1`)
    - `"internal/cli": {"internal/dag", "internal/fastpath", "internal/fibc", "internal/oracle", "internal/protocol", "internal/sysinfo"}` (`6`)
    - `"internal/fastpath": {"internal/fibc", "internal/oracle"}` (`2`)
    - `"internal/protocol": {"internal/fibc", "internal/oracle"}` (`2`)
    - `"internal/dag": nil`, `"internal/fibc": nil`, `"internal/oracle": nil`, `"internal/sysinfo": nil` (`4` feuilles pures)
    - `"contracts": nil`, `"internal": nil` (`2` paquets de tests)
    - Ajouter `TestArchitectureLayeringRejectsViolations` (`PROTO-04`) : test unitaire sur la fonction pure `validateLayering(graph, allowed)` vérifiant qu'elle échoue sur (a) une arête non déclarée (`fastpath -> dag`), (b) une arête déclarée devenue morte, (c) un paquet non classifié, (d) un cycle (`A -> B -> A`).
  - [ ] **Valider (succès)** : `go -C FibTitan test -race -count=1 ./internal -run TestArchitectureLayering` (`exit 0`, confirme `10/11/4`).
  - [ ] **Commit** : `test(FibTitan/arch): verrouiller la bijection Clean Architecture 10 paquets / 11 arêtes / 4 feuilles pures`

---

#### `T0.12` — Portes qualité bloquantes multi-OS `scripts/check.sh` (WSL2 `go 1.26`) & `scripts/check.ps1` (Windows PS 5.1) avec couverture `> 90,0 %` strict & purge `D-08`

- **Objectif & IDs PRD couverts** : Créer les deux portes qualité bloquantes POSIX/WSL2 et Windows PowerShell 5.1 appliquant strictement `ENF-11`/`D-10` (**`> 90,0 %` strict global** où `<= 90,0 %` échoue, **`>= 95,0 %` sur `internal/fibc` ET `internal/oracle`**), `-covermode=atomic -coverprofile coverage.out` (séparé par espace sans `=` en PS 5.1), nettoyage garanti des profils (`trap EXIT` / `try-finally`, `D-08`), auto-sélection Go `>= 1.26` (`E-13`), validation des 6 vecteurs dorés, `golangci-lint` v2, `govulncheck`, et hook `make -C engines/cpu coverage` dès `M1`. Couvre `ENF-06`, `ENF-08`, `ENF-09`, `ENF-10`, `ENF-11`, `D-06`, `D-08`, `D-10`, `E-03`, `E-13`, `E-14`, `E-20`, `HYG-02`, `HYG-03`, `HYG-06`, `HYG-08`, `PRD.md` §8.2 Poste 4, §8.3, §8.4, Annexe A.1.
- **Fichiers** :
  - *Create* : `FibTitan/scripts/check.sh`, `FibTitan/scripts/check.ps1`.
  - *Test* : validation syntaxique `bash -n scripts/check.sh`, exécution réelle WSL2 `./scripts/check.sh` et Windows `powershell.exe -NoProfile -File .\scripts\check.ps1`, plus invariants `PowerShell51Rules` et `CoverageGateAndHygieneRules` (`T0.13`).
- **Interfaces** :
  - *Consumes* : `scripts/tools.env`, `.golangci.yml`, `cmd/fibtitan`, `contracts/fib_*.fibc`.
  - *Produces* : portes qualité locales `0 CU` retournant `0` si et seulement si toutes les étapes (dont `> 90,0 %` global, `>= 95,0 %` `fibc` & `oracle`, `0` fichier `coverage.out`/temp résiduel) passent.
- **Étapes TDD** :
  - [ ] **Écrire `FibTitan/scripts/check.sh`** (UTF-8 sans BOM, LF, `chmod +x`) :
    - `set -euo pipefail`, `export GOTOOLCHAIN=local` (100 % hors-ligne strict `ENF-06`, aucun téléchargement réseau de toolchain), `COVERAGE_FLOOR=90.0`, `FIBC_COVERAGE_FLOOR=95.0`, `ORACLE_COVERAGE_FLOOR=95.0`, `EXPECTED_MODULE="github.com/agbruneau/Fibonacci/FibTitan"`.
    - `trap cleanup EXIT` supprimant systématiquement `coverage.out`, tout fichier temporaire `mktemp` (`fibc_cov_tmp`, `oracle_cov_tmp`) et tout `*.gcda`/`*.gcno`/`*.gcov` résiduel (`D-08`).
    - `ensure_go_toolchain` détectant une installation locale Go `>= 1.26` (`PATH`, `/usr/local/go/bin/go`, `$HOME/sdk/go1.*/bin/go`, `$GOPATH/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go`) et échouant explicitement hors-ligne avec message clair si seul Go `< 1.26` (ex. `1.22.2` apt) est présent (`E-13`, `ENF-06`).
    - Étape 1a : `go build ./...` + `go list -m all` (`1` ligne == `EXPECTED_MODULE`) + absence de `go.sum`.
    - Étape 1b : compilation `build/fibtitan` avec `-trimpath` et `BUILD_ARGS` (`Version`, `Commit`), `export FIBTITAN_BIN="${REPO_ROOT}/build/fibtitan"`.
    - Étape 2 : `go vet ./...` et `GOOS=windows go vet ./...` (`E-03`).
    - Étape 3 : `go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile coverage.out ./...`.
    - Étape 4 : `go test -count=1 ./internal -run '^(TestArchitectureLayering|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'`, vérification des `6/6` vecteurs `contracts/fib_*.fibc` via `./build/fibtitan verify -q`, smoke test `./build/fibtitan --version 2>&-` (non vide, zéro `\r`).
    - Étape 5 : `go run "${GOLANGCI_LINT}" run ./...`.
    - Étape 6 : vérification **bloquante stricte** :
      - Global : `awk -v t="${total}" -v f="${COVERAGE_FLOOR}" 'BEGIN { exit !(t+0 > f+0) }'` (**strict `>`** : `90.0` échoue !).
      - `internal/fibc` : `awk -v t="${fibc_total}" -v f="${FIBC_COVERAGE_FLOOR}" 'BEGIN { exit !(t+0 >= f+0) }'`.
      - `internal/oracle` : `awk -v t="${oracle_total}" -v f="${ORACLE_COVERAGE_FLOOR}" 'BEGIN { exit !(t+0 >= f+0) }'`.
    - Étape 6b (hook `M1`/`M2`) : si `[ -f engines/cpu/Makefile ]`, invoque `make -C engines/cpu coverage` (`> 90 %` lignes C++20 + purge `.gcda`/`.gcno`/`.gcov`).
    - Étape 7 : `go run "${GOVULNCHECK}" ./...`.
    - Résumé final explicite listant `race detector: ENABLED` et `Overall: PASS`.
  - [ ] **Écrire `FibTitan/scripts/check.ps1`** (**ASCII 7 bits pur**, LF strict, PS 5.1 compatible) :
    - `[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)`, `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)`, `$ErrorActionPreference = 'Stop'`, `Set-StrictMode -Version Latest`, `$env:GOTOOLCHAIN = 'local'` (100 % hors-ligne strict `ENF-06`).
    - Zéro `&&`, zéro `||`, zéro `$IsWindows` (utiliser `[System.Environment]::OSVersion.Platform -eq 'Win32NT'`), zéro `Set-Content -Encoding UTF8`, zéro `-coverprofile=` (toujours `-coverprofile coverage.out` séparé par espace, `HYG-02`).
    - Bloc englobant `try { ... } finally { ... }` garantissant la suppression de `coverage.out`, `$fibcCoverPath` et `$oracleCoverPath` sur succès comme sur échec (`D-08`).
    - Même séquence 1a -> 7 que `check.sh`, `-race` exigé (`CGO_ENABLED=1` + `gcc`/`clang`, sauf `FIBTITAN_ALLOW_NO_RACE=1` clairement affiché `SKIPPED` dans le résumé, `PRE-13`), parsing `InvariantCulture`, test bloquant **strict** `$total -le $CoverageFloor` $\implies$ `FAIL` (`> 90.0 %` strict !), `$fibcTotal -lt 95.0` $\implies$ `FAIL`, `$oracleTotal -lt 95.0` $\implies$ `FAIL`.
  - [ ] **Valider la syntaxe et le comportement sur violation simulée** :
    - WSL2 : `bash -n FibTitan/scripts/check.sh`.
    - Windows PS 5.1 : `[System.Management.Automation.Language.Parser]::ParseFile(...)` sans erreur de syntaxe.
    - Vérifier que `90.0` est bien rejeté (`<= 90.0` $\to$ `FAIL`) et `90.1` accepté dans les deux scripts.
  - [ ] **Commit** : `ci(FibTitan): ajouter check.sh et check.ps1 avec couverture bloquante > 90% strict, >= 95% fibc/oracle et purge D-08`

---

#### `T0.13` — Garde-fous AST complets (`SEC-EXEC-01`, `E-07`, `E-20`, `PRE-16`), tests négatifs (`PROTO-04`) & validation complète `M0` (`internal/invariants_test.go`)

- **Objectif & IDs PRD couverts** : Implémenter la suite complète `TestRepoInvariants` et sa contrepartie négative `TestInvariantCheckersRejectViolations` (`PROTO-04`) prouvant que chaque garde échoue sur une violation témoin, puis exécuter la validation complète `M0` sur WSL2 (`./scripts/check.sh`) et Windows PowerShell 5.1 (`.\scripts\check.ps1`). Couvre `ENF-06`, `ENF-07`, `ENF-08`, `ENF-10`, `ENF-11`, `D-06`, `D-08`, `D-10`, `E-07`, `E-17a`, `E-20`, `ARC-01`, `ARC-08`, `HYG-01`..`HYG-05`, `HYG-08`, `HYG-12`, `PRE-02`, `PRE-16`, `PROTO-04`.
- **Fichiers** :
  - *Create* : `FibTitan/internal/invariants_test.go`.
  - *Modify* (réconciliation liens `PRD.md` si requis avant passe finale `M0` — voir note `PRE-16` ci-dessous) : aucun contournement dans `invariants_test.go`.
- **Interfaces** :
  - *Consumes* : `go/ast`, `go/parser`, `go/token`, stdlib Go (`package internal_test`).
  - *Produces* :
    - `TestRepoInvariants` (`14` sous-tests) :
      1. `EncodingAndLF` : UTF-8 valide, zéro BOM UTF-8 (`EF BB BF`) / UTF-16 (`FF FE`, `FE FF`), zéro `\r` (`CRLF` ou `\r` isolé, `HYG-01`).
      2. `PowerShell51Rules` : ASCII 7 bits pur, `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, interdit `&&`, `||`, `$IsWindows`, `Set-Content -Encoding UTF8`, `-coverprofile=`, exige `InvariantCulture` (`HYG-02`).
      3. `ZeroThirdPartyDeps` : `go.mod` exact (`module ...`, `go 1.26`), interdit `require`/`replace`/`exclude`/`retract`/`toolchain`/`tool`, absence de `go.sum` (`HYG-08`, `E-13`).
      4. `NoUnsafeImports` : interdit `import "unsafe"` dans 100 % des fichiers Go hors `internal/sysinfo/probe_windows.go` (zéro `unsafe` sur Linux/WSL2) ; dans `probe_windows.go` (`//go:build windows`), vérifie par AST que seuls `unsafe.Pointer` et `unsafe.Sizeof` sont utilisés, exclusivement en arguments des 3 appels Win32 `kernel32.dll` (`GetDiskFreeSpaceExW`, `GlobalMemoryStatusEx`, `GetVolumeInformationW`), et interdit tout `unsafe.Slice`/`Add`/`String` ou arithmétique de pointeur.
      5. `NoGoRunInContracts` : aucun `"go run"` ni `exec.Command("go", "run", ...)` dans `contracts/*.go`.
      6. `NoUnjustifiedNolint` : rejette tout `nolint`, `nosec`, `#pragma ... diagnostic ignored`, et commentaires-alibis (`temporary workaround`, `quick hack`, `silence linter`, etc.) dans Go, C/C++/CUDA, scripts et configs (`ENF-10`, `HYG-04`).
      7. `NoShellInjection` (**`SEC-EXEC-01` complet `E-07`**) :
         - Détecte littéraux et `*ast.BinaryExpr` (`PRE-02`) de chaînes shell (`cmd /c`, `cmd.exe /c`, `powershell -command`, `pwsh -command`, `bash -lc`, `bash -c`, `sh -c`).
         - Suit les imports `"os/exec"` **y compris renommés/aliasés** (`import ex "os/exec"`) et dot-imports.
         - Inspecte `exec.Command`, `exec.CommandContext`, littéraux `&exec.Cmd{Path: ...}` et affectations `*.Path = ...` dans tout fichier important `os/exec` : seuls les binaires de la liste blanche (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`, ou la constante/variable validée par `validateAllowedWorkerBinary`) sont admis ; tout shell ou commande arbitraire échoue.
         - Interdit totalement `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec`, `syscall.StartProcess` en code de production.
      8. `ZeroCULocalPaths` & `NoColabTPU` : interdit toute importation `/colab`, binaire `colab`, URL `colab.research.google.com`, `--target hybrid`, `--target colab`, `--tpu` dans tous les fichiers Go de production et tous les scripts/Makefiles (`SEC-CU-01`).
      9. `NoNeighborInternalImports` : interdit `FibCPU`, `FibGPU`, `FibCPUGPU`, `FibPolyglotte`, `cockpit`, `tests` (`ARC-01`, `AGENTS.md`, `E-20`).
      10. `MarkdownLinksValid` (`PRE-16`, `E-17a`) : vérifie que chaque lien Markdown relatif et ancre `#L<start>-L<end>` dans les `.md` du module résout vers un fichier existant et une plage de lignes valide (ignore blocs de code clôturés et code inline).
      11. `GoldenVectorsAligned` : vérifie les `6/6` fichiers `contracts/fib_{0,1,2,10,93,94}.fibc` (tailles exactes `24, 32, 32, 32, 32, 40`, SHA-256 canoniques `PRD.md` §8.3, parité octet-à-octet avec `../FibCPUGPU/contracts/` s'il est présent).
      12. `NoBase10Residuals` : rejette `flint/radix.h`, `mpz_get_str`, `fmpz_get_str`, `--export-dec`, `mod10e18`, `top18_digits`, `CrossCheckLastDigits18`, `parseDecimalBigInt`, `fib_export_decimal_file` (`HYG-05`).
      13. `CoverageGateAndHygieneRules` (`ENF-06`, `ENF-11`, `D-10`, `D-08`, `E-20`) : vérifie que `.golangci.yml` est en `version: "2"`, que `.gitignore` couvre `*.key`, `*.pem`, `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`, que `scripts/check.sh` contient `set -euo pipefail`, `GOTOOLCHAIN=local`, `trap`, `EXIT`, `-covermode=atomic`, la comparaison stricte `> f` sur `90.0`, les seuils `95.0` pour `internal/fibc` et `internal/oracle`, et que `scripts/check.ps1` contient `GOTOOLCHAIN = 'local'`, `try`/`finally`, `-covermode=atomic`, `-coverprofile `, la comparaison stricte `-le $CoverageFloor` (`90.0`) et les seuils `95.0` pour `internal/fibc` et `internal/oracle`.
      14. `SkillsHygiene` (`HYG-07`, parité `FibCPUGPU`) : vérifie l'absence de `../.agents/skills.json` à la racine du monorepo et valide le frontmatter YAML (`---\n` à l'octet 0, `name:` et `description:` non vides, UTF-8 sans BOM + LF strict) de tout fichier `SKILL.md` présent sous `FibTitan/.agents/skills/`.
    - `TestInvariantCheckersRejectViolations` (`PROTO-04`, `E-20`) : exerce **chaque** fonction `check*` sur des entrées violantes synthétiques : BOM UTF-8/UTF-16, `\r` isolé, non-ASCII PS1, `&&`, `||`, `$IsWindows`, `Set-Content -Encoding UTF8`, `-coverprofile=`, `require`/`toolchain`/`tool` dans `go.mod`, **`NoUnsafeImports` (rejet `import "unsafe"` dans `internal/fibc/bad.go` hors `probe_windows.go` ET rejet `unsafe.Slice`/`unsafe.Add` dans `internal/sysinfo/probe_windows.go`)**, `nolint`, `#pragma GCC diagnostic ignored`, commentaire-alibi, `import ex "os/exec"; ex.Command("bash", "-"+"lc", "x")`, `cmd.Path = "/bin/sh"`, `&exec.Cmd{Path: "sh"}`, `os.StartProcess(...)`, `syscall.Exec(...)`, `--target hybrid`, `--tpu`, **imports voisins `github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc` et `github.com/agbruneau/Fibonacci/tests/runner`**, lien Markdown cassé et ancre `#L1-L99999`, vecteur doré manquant, résidu base 10, `check.sh` sans `trap EXIT` ou sans `GOTOOLCHAIN=local` ou avec `>= 90.0` non strict, et **`SkillsHygiene` (rejet `SKILL.md` avec BOM UTF-8, saut de ligne initial avant `---`, ou `description:` absent)**.
- **Étapes TDD** :
  - [ ] **Écrire `internal/invariants_test.go`** complet avec les `14` sous-tests `TestRepoInvariants` et tous les tests négatifs `TestInvariantCheckersRejectViolations`.
  - [ ] **Note critique `PRE-16` sur `FibTitan/PRD.md`** : `TestMarkdownLinksValid` est 100 % strict (zéro exemption dans le code de test, `ENF-10`). Avant de lancer la porte `M0`, vérifier les liens relatifs présents dans `FibTitan/PRD.md` : tout lien vers des fichiers `M1`/`M2` non encore créés (`engines/common/*.hpp`) ou des ancres `#L` historiques antérieures à la purge `ddb418e` provoquera un échec légitime de `TestMarkdownLinksValid` ; il faudra alors soit actualiser ces références dans `PRD.md` (en code inline jusqu'à `M1`/`M2`), soit créer le document `PLAN.md` sans lien mort, **sans jamais affaiblir `TestMarkdownLinksValid`**.
  - [ ] **Exécuter la suite d'invariants** : `go -C FibTitan test -race -shuffle=on -count=1 ./internal` (`exit 0`, tous les sous-tests `TestArchitectureLayering`, `TestRepoInvariants` et `TestInvariantCheckersRejectViolations` verts).
  - [ ] **Exécuter les portes complètes `M0` sur les deux OS** :
    - WSL2 Linux (`go >= 1.26`) : `cd FibTitan && ./scripts/check.sh`
    - Windows PowerShell 5.1 : `Set-Location FibTitan; .\scripts\check.ps1`
  - [ ] **Vérifier l'hygiène finale (`D-08`, `HYG-06`)** : vérifier que `coverage.out` n'existe pas après `./scripts/check.sh` et `.\scripts\check.ps1`, et que `git status --porcelain` ne montre aucun artefact temporaire.
  - [ ] **Commit** : `test(FibTitan/invariants): ajouter les 14 garde-fous AST/hygiène complets (E-07, E-20, HYG-07) et leurs tests négatifs PROTO-04`

### 2.3 `Review Focus` propre à `M0` (Classes de défaillances subtiles épinglées aux tests)

| # | Classe d'entrée / Mode de défaillance subtil | Conséquence évitée | Test propriétaire & Tâche |
|---:|---|---|---|
| **1** | **Dérive silencieuse de `bitlen` en `float64` (`-84` bits à $10^{18}$) & attestation `.cert.json` forgée hors-ligne (`~80 ms`) présentée comme « VERIFIED »** (`E-01`, `SEC-CERT-01`, `SEC-CERT-02`) | Faux positif cryptographique ou rejet erroné de vrais grands indices ($N^* = 2\,408\,300\,925\,696\,033\,696$). | `TestExactBitlen128AdversarialNStar` (`T0.5`), `TestVerifyCertCoreFailClosedAndV11Hooks` (`T0.5`), `TestRunCalcVerifyAndHonestCertStatus` (`T0.9`), `TestContractVerifyGoldenAndForgedCert` (`T0.10`). |
| **2** | **Mirage `statfs("/tmp") = 939,5 Gio` du VHDX WSL2 vs `~447 Gio` physiques sur `C:` & boucle infinie `filepath.Dir` sur lecteur Windows inexistant (`Z:\...`)** (`E-03`, `E-04`, `R-01`) | Saturation silencieuse du disque système `C:` en cours de campagne $\mathcal{R}_3$ ou blocage infini de `doctor`/`plan` sous Windows. | `TestProbeWSL2FailClosedMinMntC` & `TestProbeWindowsMissingDriveTerminates` (`T0.6`). |
| **3** | **Épuisement mémoire ou interblocage sur canal IPC `v4` (`ReadBytes` sans limite, `stderr` non borné, worker bloqué après erreur de handshake)** (`E-12`, `E-19`, `ARC-06`) | OOM de l'orchestrateur Go ou processus worker zombie gelant indéfiniment le CLI/Cockpit. | `TestProtocolOversizedLineRejected`, `TestProtocolBoundedStderrRing64KiB`, `TestProtocolKillsWorkerOnHandshakeError` (`T0.8`). |
| **4** | **Contournement furtif `SEC-EXEC-01` (`import ex "os/exec"`, `cmd.Path = ...`, `&exec.Cmd{}`, `"bash -"+"lc"`, `os.StartProcess`) & rupture involontaire de la bijection `10/11/4` lors de l'implémentation DAG (`E-10`)** (`E-07`, `E-20`, `PROTO-04`) | Injection de commande shell non détectée par un garde AST naïf, ou ajout illégal d'arête `fastpath -> dag` / `protocol -> dag`. | `TestInvariantCheckersRejectViolations` (`T0.13`) & `TestArchitectureLayering` / `TestArchitectureLayeringRejectsViolations` (`T0.11`). |
| **5** | **Fuites d'espace disque persistant (`--spill-dir`, `.fibc.tmp`, `--checkpoint-dir`, `coverage.out`) sur chemin d'erreur, `--timeout` ou `SIGINT`/`SIGTERM`** (`D-08`, `ENF-09`, `E-14`) | Violation de la règle zéro empreinte disque persistante par défaut (`<= 4 Kio`), pollution du dépôt par `coverage.out` ou fichier `.fibc` corrompu publié à sa destination finale. | `TestProtocolBinModeAtomicPublishAndCleanupOnFailure` (`T0.8`), `TestCLIDefaultModePurgesSpillAndCheckpoints` (`T0.9`), `TestContractZeroResidualDiskOnSuccessErrorTimeoutSignal` (`T0.10`), `CoverageGateAndHygieneRules` (`T0.13`). |
| **6** | **Divergence subtile `plan` vs `calc`, sonde `nvidia-smi` déclenchée en $\mathcal{R}_0/\mathcal{R}_1$, `--engine inproc` sans plafond RAM sur `1T`, ou `ParseIndex`/drapeaux laxistes (`"00010"`, `"_10_"`, `--json=false`, `--leaf-limbs 16`)** (`E-06`, `E-11`, `E-14`, `E-21`) | Explosion de la latence `F(10)` (`> 10 ms`), OOM immédiat sur `calc 1T --engine inproc`, ou comportements incohérents entre pré-vol et exécution. | `TestPlanExecutionParityE11AndInprocGuardE06` (`T0.6`), `TestComputeSingleRAMGuardE06` (`T0.7`), `TestParseIndexStrictENGALL01`, `TestParseFlagsAllSubcommandsAndEdgeCases`, `TestPlanCalcRoutingParityZeroProbe` (`T0.9`). |
| **7** | **Faux vert des portes qualité (`coverage == 90,0 %` accepté alors que `ENF-11` exige strictement `> 90,0 %`, virgule décimale `fr-CA` sous PS 5.1, `-coverprofile=` cassé en PS 5.1, ou lien mort `PRD.md` sous `PRE-16`)** (`ENF-11`, `D-10`, `HYG-02`, `PRE-16`) | Passage d'une couverture insuffisante, crash de `check.ps1` sur poste francophone canadien, ou désynchronisation de l'invariant `MarkdownLinksValid`. | `TestInvariantCheckersRejectViolations` (`PowerShell51Rules`, `CoverageGateAndHygieneRules`, `MarkdownLinksValid` en `T0.13`) + exécution réelle `check.sh` / `check.ps1` (`T0.12`). |
| **8** | **Tension Win32 `kernel32.dll` (`E-03`) vs interdiction stricte `0 unsafe` (`ENF-07`)** | Blocage de compilation croisée Windows ou violation non contrôlée de `NoUnsafeImports`. | `NoUnsafeImports` (`T0.13` : zéro `unsafe` sur 100 % des fichiers Linux/WSL2, confinement AST strict aux seuls 3 appels `kernel32.dll` de `probe_windows.go` sous `//go:build windows`). |

### 2.4 Critères d'Acceptation `M0` & Commandes de Validation Exactes

#### 2.4.1 Checklist d'acceptation `M0` (`PRD.md` §8.4, `D-06`)

Le jalon `M0` est accepté si et seulement si **toutes** les conditions suivantes sont prouvées par exécution réelle (`PROTO-01`) :

1. **Portes multi-OS vertes à `100 %`** : `./scripts/check.sh` (WSL2 Linux, `go >= 1.26`) **ET** `.\scripts\check.ps1` (Windows PowerShell 5.1) retournent `exit 0` avec `race detector: ENABLED` et `Overall: PASS`.
2. **Couverture bloquante `ENF-11`/`D-10`** : `go test -race -shuffle=on -covermode=atomic -coverprofile coverage.out ./...` atteint strictement **`> 90,0 %`** au global (`<= 90,0 %` échoue), **`>= 95,0 %`** sur `internal/fibc` et **`>= 95,0 %`** sur `internal/oracle` ; **`0` fichier `coverage.out`** résiduel après sortie (`trap EXIT` / `try-finally`, `D-08`).
3. **Qualité statique & sécurité** : `golangci-lint` v2 (`0` erreur, `0` suppression `nolint`/`nosec`), `govulncheck` (`0` vulnérabilité), `FuzzValidateFIBCFrame` & `FuzzFormatScientific61` (`0` crash), bijection `10/11/4` verte, `14/14` sous-tests `TestRepoInvariants` et tous les tests négatifs `TestInvariantCheckersRejectViolations` verts.
4. **Latence, sonde & zéro empreinte (`D-08`)** : `F(10)` `< 1 ms` inproc / `< 10 ms` CLI WSL2 (`ENF-05`), `0` appel `nvidia-smi` en $\mathcal{R}_0/\mathcal{R}_1$ (`EF-06`), `7/7` vecteurs étalons SHA-256 identiques au bit près (`F(0)..F(94)` + `F(1M)`), et **`0 o` résiduel** dans `--spill-dir` / `--checkpoint-dir` (sauf `--keep-checkpoints`) en sortie réussie et en sortie d'erreur/`--timeout`/`SIGINT`.
5. **Fermeture exhaustive des `14` écarts `M0` (`PRD.md` §9.2)** :

| Écart `M0` | Tâche(s) de prévention greenfield | Preuve de fermeture |
|---|---|---|
| `E-01` | `T0.5`, `T0.9`, `T0.10` | `ExactBitlen` 128b, borne `c.N`, `low_limbs`, `status="CERT_CONSISTENT_NOT_E2E_PROOF"`, zéro hardcode sur `.fibc`. |
| `E-03` | `T0.6`, `T0.12` | `probe_unix.go` / `probe_windows.go`, arrêt `parent == probePath`, `check.ps1` vert `10/10` paquets. |
| `E-04` *(sonde)* | `T0.6` | `min(statfs(spillDir), statfs("/mnt/c"))` *fail-closed* si `/mnt/c` absent ou `0`. |
| `E-06` | `T0.6`, `T0.7`, `T0.9` | Garde RAM pré-vol `--engine inproc` (`ProbeRAMOnly` sans GPU) -> `ExitRuntimeIO = 4`. |
| `E-07` | `T0.8`, `T0.13` | `NoShellInjection` couvrant `cmd.Path`, alias `os/exec`, `exec.Cmd{}`, `BinaryExpr`, `StartProcess`, `syscall.Exec`. |
| `E-08` | `T0.5`, `T0.9` | `MinChallengePrimes = 16` strict (`16..32`), rejet `8` (`ExitUsage = 2` / `ExitVerifyFail = 3`). |
| `E-11` | `T0.6`, `T0.9` | Prédicat unique `sysinfo.ShouldUseInproc` partagé par `plan`, `calc`, `list`. |
| `E-12` | `T0.8` | `io.LimitReader(r, MaxLineBytes+1)` et `cmd.Process.Kill()` avant `cmd.Wait()` sur erreur. |
| `E-13` | `T0.1`, `T0.12` | `go 1.26` dans `go.mod`, détection Go `>= 1.26` dans `Makefile` & `check.sh`. |
| `E-14` | `T0.9`, `T0.12` | `io.LimitReader` `.cert.json`, `printHelp`, `=false` booléens, rejet `--leaf-limbs 1..31`, rejet `-o` en `sci`, portes `> 90 %` / `>= 95 %` & purge `trap EXIT`/`try-finally`. |
| `E-17a` | `T0.9`, `T0.10`, `T0.13` | `Version = "0.1.0-m0"`, `ExitRuntimeIO = 4` / `ExitTimeout = 5` (`ARC-07`), `MarkdownLinksValid`. |
| `E-19` | `T0.8` | Tampon circulaire borné `<= 64 Kio` pour `cmd.Stderr`. |
| `E-20` | `T0.1`, `T0.13` | `.golangci.yml` v2, `.gitignore` étendu, `14/14` sous-tests `TestRepoInvariants` (dont `SkillsHygiene` & `FibCPUGPU`) + tests négatifs `PROTO-04`. |
| `E-21` | `T0.9` | `ParseIndex` strict `ENG-ALL-01` (zéro espace, zéro de tête, zéro `_` extrême). |

#### 2.4.2 Commandes de validation exactes (`0 CU`)

##### WSL2 Linux (`Ubuntu 24.04 LTS`, toolchain `go >= 1.26`)

```bash
cd <racine-dépôt>/FibTitan
go version
./scripts/check.sh

# Fuzzers obligatoires internal/fibc (0 crash)
go test -run=^$ -fuzz=^FuzzValidateFIBCFrame$ -fuzztime=30s ./internal/fibc
go test -run=^$ -fuzz=^FuzzFormatScientific61$ -fuzztime=30s ./internal/fibc

# Fumée CLI complète (0 CU, mode défaut D-08 + mode opt-in -o)
./build/fibtitan doctor --json
./build/fibtitan calc 10 --json
./build/fibtitan calc 1M --cert-out /tmp/fib_1M.cert.json --json
./build/fibtitan verify /tmp/fib_1M.cert.json --json
./build/fibtitan calc 1M --format bin -o /tmp/fib_1M.fibc --cert-out /tmp/fib_1M_bin.cert.json --json
./build/fibtitan verify /tmp/fib_1M.fibc --challenge-primes 32 --json
./build/fibtitan list 10,93,94,100K,100_005,300K --json
./build/fibtitan plan 1T --engine cuda --format sci --punch-hole --json
./build/fibtitan plan 2T --engine cuda --format sci --punch-hole --json
rm -f /tmp/fib_1M.cert.json /tmp/fib_1M.fibc /tmp/fib_1M_bin.cert.json

# Vérification zéro artefact résiduel (D-08, HYG-06)
test ! -e coverage.out && git status --porcelain
```

##### Windows 11 (`Windows PowerShell 5.1`)

```powershell
Set-Location c:\Github\Fibonacci\FibTitan
.\scripts\check.ps1
.\build\fibtitan.exe doctor --json
.\build\fibtitan.exe calc 10 --json
.\build\fibtitan.exe verify contracts\fib_94.fibc --json
if (Test-Path coverage.out) { throw 'coverage.out residual detected (D-08 violation)' }
```

---

## 3. Jalon `M1` : Noyau C++20, Workers CPU/CUDA `sm_120`, GPU-Garner & `TitanCert v1.1` (`T1.1`–`T1.11`)

### 3.1 Contexte Greenfield, Frontière `M1` / `M2` & Contraintes Normatives

- **Base vérifiée sur `HEAD` (`ddb418e`)** : `FibTitan/` ne contient que `PRD.md` (v2.2, `1 207` lignes). Le jalon **M1** s'implémente en **greenfield** directement au-dessus du socle Go 1.26 livré en **M0** (`T0.1`–`T0.13`), en intégrant par construction toutes les décisions **`D-01` à `D-10`** et en prévenant dès l'écriture tous les écarts M1 documentés en `PRD.md` §9.2 : **`E-02`, `E-05`, `E-09`, `E-10`, `E-17b`, `E-22` (volet M1), `E-23`** (ainsi que le renforcement `SEC-CERT-02` lié à `E-01` pour l'encadrement de Binet sur `top_limbs` et l'honnêteté de `ParentCassiniOK`/`StepModOK`).
- **Frontière exacte M1 ↔ M2** :
  - **Livré par M1 (`T1.1` à `T1.11`)** :
    1. Noyau C++20 `engines/common/` (`namespace titan::common`) : `primes_3p64.hpp`, `garner_192.hpp`, `parallel_pool.hpp`, `ntt_15smooth_3p64.hpp`, `sha256_sci61.hpp`, `takahashi_titan.hpp` (régime $\mathcal{R}_2$ direct + décomposition RAM `mul_ram_toom` `Karatsuba-2`/`Toom-3`/`Toom-4` pour `F(100B)` `100 %` RAM `<= 25 s` + point d'injection `LeafMulHook` & crochet extensible `OocMulHook` pour M2).
    2. Worker CPU natif `engines/cpu/` : `Makefile` (cibles `all`, `test` `ASan/UBSan`, `test-tsan`, `coverage` bloquant **`> 90,0 %` lignes**), `src/main.cpp` (`fibtitan-cpu --stdio-v4`, parseur JSONL `v4` `0-dep` `<= 4 096 o`), `tests/test_titan_m1_m2.cpp` (volets M1).
    3. Worker CUDA `sm_80..sm_120` `engines/cuda/` (`namespace titan::cuda`) : `Makefile` (cibles `all`, `remote-build`, `check-ptxas-spill` **`0` spill registre**, `test`, `test-sanitizer` **`100 %` chemins kernels**, `coverage-host` bloquant **`> 90,0 %` lignes code hôte C++**), `include/cuda_leaf_15smooth.cuh`, `include/cuda_worker_host.hpp`, `src/cuda_leaf_15smooth.cu` (`B_leaf_GPU = 3 · 2^26 = 1,50 Gio`, $M = 3 \cdot 2^{27} = 3,00\text{ Gio}$/tampon, `<= 12,0 Gio` VRAM WDDM, pool `cudaHostAllocPortable` persistant, 3 `cudaStream_t`, Bailey 4-Step SMEM `L <= 256`, **GPU-Garner 192b `gpu_garner_carry` `57 ms`, `VmHWM ~ 6,0 Gio`**), `src/main.cu`, `tests/test_cuda_leaf_host.cpp`, `tests/test_cuda_leaf_device.cu`.
    4. Extension Go + C++ **`TitanCert v1.1`** et intégration M1 sur M0 (préservant la bijection stricte **`10` paquets / `11` arêtes / `4` feuilles pures** de `internal/arch_test.go`) : Merkle RFC 6962 (`internal/fibc/merkle.go` + `engines/common/sha256_sci61.hpp`), Ed25519 + transcript `FIBTITAN-CERT-V1.1` + stats `*uint64` + encadrement Binet `VerifyTopLimbsBinet` (`internal/oracle/ed25519.go`, `internal/oracle/oracle.go` `SealCert`/`VerifyCertCore`), calibration `CalibrateGPULeafLimbs` locale + Datacenter `D-02` et garde `PeakRAMBytes <= RAMAvail` (`internal/sysinfo/`), durcissement & parité `ComputeDAG` en $\mathcal{R}_1$ sans import `internal/dag` (`internal/fastpath/fastpath.go`), transport `INIT`/`COMMIT_ITEM`/`DONE` complet (`internal/protocol/`), drapeaux CLI `--merkle-chunk`/`--sign-key`/`--verify-pubkey` + repli `cuda -> cpu` relançant `PlanExecution` (`internal/cli/`), et porte racine `Makefile` / `scripts/check.sh`.
  - **Réservé à M2 (§4, `T2.1`–`T2.10`)** : `engines/common/slab_file.hpp` (`io_uring` + `O_DIRECT` + `PUNCH_HOLE`), `engines/common/toom_ooc.hpp` (`M2-A` `{6..2}` + `M2-C` `SB2x2`/`SB3x3`), voie rapide `SHA-NI` dans `sha256_sci61.hpp`, checkpointing `--checkpoint-dir`/`--resume`/`--keep-checkpoints` et branchement `SlabBigInt`/OOC dans `takahashi_titan.hpp`, synchronisation `SolveOptimalToomChain` coût total OOC, et tests OOC $\mathcal{R}_3$ / campagne `250B..2,42T`.

- **Contraintes non négociables de M1** :
  - **Isolation & Zéro dépendance (`ENF-06`, `ARC-01`)** : `0` import inter-modules (`FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`, `tests`), `0` dépendance tierce Go (`0` `go.sum`, `crypto/ed25519` stdlib), `0` bibliothèque dynamique interdite (`libcudart.so`, `libcufft.so`, `libgmp.so`, `libzstd.so` bannis via `ldd`), `0` instruction `zmm` AVX-512 dans `fibtitan-cpu` (`objdump -d`), `--cudart static` sur `fibtitan-cuda`.
  - **Compilateurs stricts & Zéro contournement (`ENF-10`, `HYG-04`)** : `g++ -std=c++20 -O3 -march=x86-64-v3 -pthread -Wall -Wextra -Werror`, `nvcc -std=c++20 -O3 --cudart static -Werror all-warnings -Xcompiler -Wall,-Wextra,-Werror`, `0` `#pragma` d'ignorance de diagnostic, `0` `//nolint` ou `#nosec` injustifié, UTF-8 sans BOM + LF strict (`\n`).
  - **Souveraineté `0 CU` & Zéro empreinte disque persistante (`SEC-CU-01`, `D-08`, `ENF-09`)** : `0 CU` local, `0 o` résiduel dans `--spill-dir` après succès/erreur/timeout/signal, `<= 4 096 o` pour `TitanCert v1.1`, purge systématique de `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`.
  - **Couverture bloquante strictement `> 90,0 %` (`ENF-11`, `D-10`)** : Go `> 90,0 %` statements global et `>= 95,0 %` sur `internal/fibc` et `internal/oracle` ; C++20 `> 90,0 %` lignes sur `engines/common/` + `engines/cpu/` (`make -C engines/cpu coverage`) ; hôte CUDA `> 90,0 %` lignes (`make -C engines/cuda coverage-host`) + **`100 %` des chemins de kernels device** validés sous `compute-sanitizer` ; zéro exclusion artificielle de fichier métier.

> **Constantes mathématiques & étalons :** voir [§1.3](#13-constantes-mathématiques-et-vecteurs-étalons-figés-77-sha-256) pour la table normative unique (`P1..P3`, Garner 192 bits, `D_3..D_4`, `B_leaf_GPU` et `7/7` vecteurs SHA-256).

### 3.2 Carte Complète des Fichiers du Jalon `M1`

| Chemin relatif (`FibTitan/`) | Action | Responsabilité unique | Tâche |
|---|---|---|---|
| `engines/common/primes_3p64.hpp` | `Create` | Triade `3×64` Solinas-Montgomery (`P1, P2, P3`), réductions 0-`DIVQ`, `static_assert` algébriques et marge `28,09` bits | `T1.1` |
| `engines/common/garner_192.hpp` | `Create` | Reconstruction CRT Garner 192 bits (`garner_192_fast`) et propagation de retenue 2 passes parallèle avec garde `incoming > 0` | `T1.1` |
| `engines/common/parallel_pool.hpp` | `Create` | Pool de threads RAII `alignas(64)` sans *false sharing* (`E-23`), chunking adaptatif, propagation d'exceptions sans deadlock (`E-17b`) | `T1.2` |
| `engines/common/ntt_15smooth_3p64.hpp` | `Create` | NTT `15-smooth` `r0 ∈ {1,3,5,15}` Winograd-3/5, zéro bit-reversal global, scaling 24T (`E-23`), `LeafMulHook`, `next_15smooth_len`, `mul_15smooth_64` | `T1.2` |
| `engines/common/sha256_sci61.hpp` | `Create` | `Sha256` (point d'extension `compress_blocks` pour `SHA-NI` M2), `BoundarySHA256`, `format_scientific_61` (`E-17b`/`E-22`), `MerkleTreeBuilder` RFC 6962 | `T1.3` |
| `engines/common/takahashi_titan.hpp` | `Create` | Récurrence Takahashi-GMP 2-carrés `V3`, pas final Lucas 1-produit, témoins `(M1, M2)`, passe unique `E-02`, DAG `E-10`, `mul_ram_toom` (`F(100B)` RAM), crochet OOC M2, boucle générique JSONL `v4` `run_worker_stdio_v4`, purge RAII `D-08` | `T1.4` / `T1.5` |
| `engines/cpu/Makefile` | `Create` | Build `fibtitan-cpu` (`-march=x86-64-v3`, `0` `zmm`, `0` dép. dyn.), cibles `test` (`ASan/UBSan`), `test-tsan`, `bench-scaling` (`-O3` sans sanitizer), `coverage` (`> 90,0 %` `gcovr`/`gcov`+`awk` + `PROTO-04` + purge `D-08`) | `T1.5` |
| `engines/cpu/src/main.cpp` | `Create` | Worker `fibtitan-cpu --stdio-v4`, parseur JSONL `v4` `0-dep` `<= 4 096 o`, gestion signaux `SIGINT`/`SIGTERM` `D-08`, point d'entrée testable `run_worker_stdio_v4` | `T1.5` |
| `engines/cpu/tests/test_titan_m1_m2.cpp` | `Create` | Suite unitaire & intégration C++20 M1 (RNS, Garner, NTT 24T, `sci61`, Merkle, Takahashi `V3`, DAG, JSONL `v4`, purge `D-08`, étalons `7/7`) | `T1.1`–`T1.5` |
| `engines/cuda/include/cuda_leaf_15smooth.cuh` | `Create` | API `titan::cuda` (`CudaLeafConfig`, `CudaLeafStats`, `ICudaRuntimeOps`, `CudaLeafEngine::make_hook()`, calibration `B_leaf_GPU` `D-02`) | `T1.6` |
| `engines/cuda/src/cuda_leaf_15smooth.cu` | `Create` | Kernels `sm_80..sm_120` `0` spill registre (`P1/P2/P3`, tête `15-smooth` Winograd-3/5, Bailey 4-Step SMEM `L <= 256`, **GPU-Garner 192b `gpu_garner_carry` `57 ms`**), pool `cudaHostAllocPortable`, 3 `cudaStream_t` | `T1.6` |
| `engines/cuda/include/cuda_worker_host.hpp` | `Create` | Logique hôte C++ pur du worker CUDA (calibration VRAM `D-02`, orchestration 3-streams/pool, boucle `run_cuda_worker_stdio_v4`) instrumentable par `gcov` | `T1.7` |
| `engines/cuda/src/main.cu` | `Create` | Point d'entrée minimal `fibtitan-cuda --stdio-v4` branchant le runtime CUDA réel sur `cuda_worker_host.hpp` | `T1.7` |
| `engines/cuda/Makefile` | `Create` | Build `nvcc` `sm_80..sm_120` + `compute_120`, `--cudart static`, `ldd` check, `check-ptxas-spill`, `test`, `test-sanitizer` (`100 %` kernels), `coverage-host` (`> 90,0 %` + purge `D-08`) | `T1.7` |
| `engines/cuda/tests/test_cuda_leaf_device.cu` | `Create` | Tests GPU réels `100 %` chemins kernels (`P1/P2/P3`, `r0 ∈ {1,3,5,15}`, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner, chaînes `0xFFFF...`, `B_leaf = 1,50 Gio`) sous `compute-sanitizer` | `T1.6` |
| `engines/cuda/tests/test_cuda_leaf_host.cpp` | `Create` | Tests hôte C++ (`g++ --coverage`) sur `CudaLeafEngine` + `cuda_worker_host.hpp` (calibration `16/24/40/80/96 Go`, repli `min_gpu_conv_limbs`, erreurs CUDA/JSONL) | `T1.7` |
| `internal/fibc/merkle.go` + `merkle_test.go` | `Create` | Arbre Merkle RFC 6962 `O(1)` RAM, preuves d'inclusion `O(log C)`, fuzzer `FuzzMerkleBuilderAndProof` (feuille pure `0` import interne, couverture `>= 95 %`) | `T1.8` |
| `internal/oracle/ed25519.go` + `ed25519_test.go` | `Create` | Signature/vérification Ed25519 (`crypto/ed25519` 0-dep, `"FIBTITAN-SIG-V1"`), chargement clé `0600` | `T1.9` |
| `internal/oracle/oracle.go` + `oracle_test.go` | `Modify (sur M0)` | Extension rétrocompatible `TitanCert v1.1` dans `SealCert`/`VerifyCertCore` (`FIBTITAN-CERT-V1.1`, stats `*uint64`, Merkle + Ed25519, rejet paires partielles & fuites `v1.1 -> v1`), durcissement `VerifyTopLimbsBinet` (`Prec = 768` bits), couverture `>= 95 %` | `T1.9` |
| `internal/sysinfo/probe.go` + `sysinfo_test.go` | `Modify (sur M0)` | Finalisation `CalibrateGPULeafLimbs` (`DefaultGPULeafLimbs = 3 << 26` `1,50 Gio` + table Datacenter `D-02`) et validation GPU-Garner `PeakRAMBytes <= RAMAvail` (`E-05`) dans `PlanExecution` | `T1.10` |
| `internal/fastpath/fastpath.go` + `fastpath_test.go` | `Modify (sur M0)` | Durcissement `ComputeDAG` en $\mathcal{R}_1$ (`E-10`, parité croisée `inproc == cpu == cuda`, bijection `10/11/4` intacte sans import `internal/dag`) | `T1.10` |
| `internal/protocol/protocol.go` + `protocol_test.go` | `Modify (sur M0)` | `DAGPayload`, champs `INIT` (`E-09`/`E-10`), `COMMIT_ITEM` Merkle, `DONE` pics, `verifyCommittedFIBCFile` avec racine Merkle | `T1.10` |
| `internal/cli/{parse.go,run.go,cli_test.go}` | `Modify (sur M0)` | Drapeaux `--merkle-chunk`/`--sign-key`/`--verify-pubkey`, repli `cuda -> cpu` relançant `PlanExecution` (`E-05`/`E-09`), mapping DAG `E-10`, `verify --json` `v1.1`, version `0.1.0-m1` | `T1.10` |
| `contracts/m1_parity_test.go` | `Create` | Tests boîte noire E2E parité `7/7` + `inproc == cpu == cuda` (`1M..35B`), `TitanCert v1.1` Merkle/Ed25519, `0 o` résiduel `D-08` | `T1.11` |
| `Makefile`, `scripts/check.sh` | `Modify (sur M0)` | Cibles `build-cpu`, `build-cuda`, invocation bloquante `make -C engines/cpu test coverage` (`> 90,0 %`) et `engines/cuda` (`coverage-host` + `check-ptxas-spill`) avec `trap EXIT` purge `D-08` | `T1.11` |

### 3.3 Tâches TDD Granulaires `M1` (`T1.1` à `T1.11`)

#### `T1.1` — Triade RNS `3×64` bits Solinas-Montgomery & CRT Garner 192 bits

- **Objectif & IDs PRD** : Implémenter l'arithmétique modulaire sans division (`0 DIVQ` en boucle chaude) sur la triade `P1, P2, P3` en base directe $2^{64}$ (marge `28,09` bits prouvée à la compilation) et la reconstruction CRT de Garner 192 bits à 2 passes parallèles avec garde de débordement `incoming > 0`. Couvre **`EF-12`, `ENF-01`, `ENF-06`, `ENF-10`, `ENF-11`, `D-10`, `E-17b`**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/common/primes_3p64.hpp`, `FibTitan/engines/common/garner_192.hpp`
  - `Test` : `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp` (section `T1.1`, exécutable isolément via `--filter=t1_1`)
- **Interfaces** :
  - `Consumes` : `<cstdint>`, `<cstddef>`, `<stdexcept>`, `<vector>`, `__uint128_t` (`0` dépendance externe).
  - `Produces` (dans `namespace titan::common`) :
    - Constantes `inline constexpr u64` : `P1 = 0xffffffff00000001ULL`, `EPS1 = 0x00000000ffffffffULL`, `G1 = 7ULL`, `P2 = 0xffffff0000000001ULL`, `EPS2 = 0x000000ffffffffffULL`, `G2 = 19ULL`, `P2_NINV = 0xfffffeffffffffffULL`, `P2_R2 = 0x00fffdffffff0001ULL`, `P3 = 0xffffff0f00000001ULL`, `EPS3 = 0x000000f0ffffffffULL`, `G3 = 7ULL`, `P3_NINV = 0xffffff0effffffffULL`, `P3_R2 = 0x00d593eeffff1d20ULL`, `MAX_15SMOOTH_NTT_LEN = 15ULL << 32`.
    - `static_assert` obligatoires :
      - `static_assert(static_cast<u64>(0ULL - P2 * P2_NINV) == 1ULL);`
      - `static_assert(static_cast<u64>(0ULL - P3 * P3_NINV) == 1ULL);`
      - `static_assert((P1 - 1ULL) % MAX_15SMOOTH_NTT_LEN == 0ULL && (P2 - 1ULL) % MAX_15SMOOTH_NTT_LEN == 0ULL && (P3 - 1ULL) % MAX_15SMOOTH_NTT_LEN == 0ULL);`
    - Primitives `constexpr noexcept` : `add_mod<P>`, `sub_mod<P>`, `reduce_p1(u128)`, `mul_mod_p1(u64, u64)`, `mul_mont_c128<P, NINV>(u64, u64)`, `to_mont<P, NINV, R2>(u64)`, `from_mont<P, NINV>(u64)`, `pow_mod<P>(u64, u64)`, `inv_mod<P>(u64)`, `primitive_root_15smooth<PrimeIdx>(u64 m, bool inverse)`.
    - Dans `garner_192.hpp` : `P1_INV_MOD_P2 = 0xfffffefffefeff01ULL`, `P1P2_INV_MOD_P3 = 0x0fedcb9a99abcde0ULL`, `P1P2_HI = 0xfffffeff00000101ULL`, `P1P2_LO = 0xfffffeff00000001ULL`, `struct u192 { u64 lo, mid, hi; }`, `garner_192_fast(u64 r1, u64 r2, u64 r3) noexcept -> u192`, `reconstruct_and_carry_64(const u64* r1, const u64* r2, const u64* r3, size_t n, u64* out, size_t out_cap, const std::function<void(size_t, const std::function<void(size_t, size_t)>&)>& parallel_chunks)`.
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    - `test_primes_3p64_identities` : vérifie les identités modulaires sur les bornes `{0, 1, 2, P_i - 2, P_i - 1, 2^64 - 1}` contre l'arithmétique `__uint128_t % P_i` pour `P1` (`reduce_p1`, `mul_mod_p1`), `P2` et `P3` (`to_mont`/`mul_mont_c128`/`from_mont`), et l'ordre exact $\omega^M \equiv 1 \pmod{P_i}$ et $\omega^{M/2} \equiv P_i - 1 \pmod{P_i}$ pour $M \in \{3\cdot 2^{10}, 5\cdot 2^{10}, 15\cdot 2^{10}, 15\cdot 2^{32}\}$.
    - `test_garner_192_exact_and_margin` : teste `garner_192_fast` sur `0`, `1`, `P1-1`, `P1`, `P1*P2-1`, `P1*P2`, et des coefficients synthétiques jusqu'à $M_{\max} \cdot (2^{64}-1)^2 \approx 2^{163,91}$ (vérifiant la marge de `28,09` bits sans débordement).
    - `test_garner_carry_chain_overflow_guard` : reconstruit un entier dont `4 096` limbes consécutifs valent `0xffffffffffffffffULL` (propagation maximale de retenue sur 2 passes parallèles), puis appelle `reconstruct_and_carry_64` avec un `out_cap` trop court d'un limbe provoquant `incoming > 0` en sortie et vérifie que `std::overflow_error` est levée (`E-17b`).
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `g++ -std=c++20 -O2 -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_1` -> échoue sur en-têtes absents (`primes_3p64.hpp: No such file or directory`).
  - [ ] **3. Implémenter `primes_3p64.hpp` et `garner_192.hpp`** :
    - `reduce_p1` applique $2^{64} \equiv 2^{32}-1$ et $2^{96} \equiv -1 \pmod{P_1}$ sans division matérielle.
    - `mul_mont_c128<P, NINV>` implémente la réduction CIOS/REDC 64 bits (`t = a*b`, `m = u64(t) * NINV`, `u = (t + u128(m) * P) >> 64`, soustraction conditionnelle de `P` sans branchement UB).
    - `garner_192_fast` calcule $x_2 = (r_2 - r_1) P_1^{-1} \bmod P_2$, $t = (r_1 + P_1 x_2) \bmod P_3$, $x_3 = (r_3 - t) (P_1 P_2)^{-1} \bmod P_3$, puis somme $r_1 + P_1 x_2 + (P_1 P_2) x_3$ sur `u192`.
    - `reconstruct_and_carry_64` découpe `n` en blocs parallèles (Passe 1 : Garner local + retenue interne sur 128 bits `< 2^102`, export `block_carry[b]` ; Passe 2 séquentielle des `block_carry` + propagation de retenue par bloc en parallèle ; garde finale : si `incoming > 0` après `out_cap - 1`, `throw std::overflow_error("garner carry overflow beyond out_cap")`).
  - [ ] **4. Vérifier le succès (GREEN) et sanitizers** :
    `g++ -std=c++20 -O2 -g -fsanitize=address,undefined -fno-omit-frame-pointer -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_1 && /tmp/test_t1_1 --filter=t1_1 && rm -f /tmp/test_t1_1` -> `0` erreur `ASan/UBSan`, `ALL t1_1 PASS`.
  - [ ] **5. Commit** : `feat(FibTitan): ajouter primes_3p64.hpp et garner_192.hpp (triade 3x64b et CRT Garner 192b)`

---

#### `T1.2` — Pool de Threads sans *False Sharing* & NTT `15-Smooth` 3×64 bits Scalable 24T

- **Objectif & IDs PRD** : Construire `parallel_pool.hpp` (prévention par construction de `E-23` sur le *false sharing* et `E-17b` sur l'*exception safety*) et `ntt_15smooth_3p64.hpp` ($r_0 \in \{1, 3, 5, 15\}$, Winograd-3/5, zéro bit-reversal global, parallélisation complète 24 threads `E-23`, commentaires exacts `E-22`, et crochet `LeafMulHook` aligné sur M2). Couvre **`EF-12`, `ENF-01`, `ENF-06`, `ENF-10`, `ENF-11`, `D-10`, `E-17b`, `E-22`, `E-23`**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/common/parallel_pool.hpp`, `FibTitan/engines/common/ntt_15smooth_3p64.hpp`
  - `Test` : `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp` (section `T1.2`)
- **Interfaces** :
  - `Consumes` : `primes_3p64.hpp`, `garner_192.hpp`.
  - `Produces` (dans `namespace titan::common`) :
    - `class ThreadPool` (`parallel_pool.hpp`) :
      - `explicit ThreadPool(size_t num_threads = 0);` (`0` = `std::thread::hardware_concurrency()`, minimum `1`)
      - `~ThreadPool() noexcept;` (réveille et joint tous les threads proprement)
      - `size_t thread_count() const noexcept;`
      - `void parallel_for(size_t total_items, size_t min_chunk, const std::function<void(size_t begin, size_t end)>& fn);` (aligne `alignas(64) std::atomic<size_t> next_idx_`, propage la première `std::exception_ptr` capturée sans deadlock ni `std::terminate` `E-17b`).
    - Dans `ntt_15smooth_3p64.hpp` :
      - `inline constexpr size_t SCHOOLBOOK_THRESHOLD_64 = 32;`
      - `using LeafMulHook = std::function<void(const u64* a, size_t na, const u64* b, size_t nb, u64* out, size_t nout, bool is_square)>;` *(signature exacte alignée sur M2 : écrit `na + nb` limbes dans `out`, zéro-bourré jusqu'à `nout`, sans réallocation superflue)*
      - `[[nodiscard]] u64 next_15smooth_len(u64 min_len);` (miroir exact de `sysinfo.Next15SmoothLen`, lève `std::overflow_error` si `> MAX_15SMOOTH_NTT_LEN`)
      - `template <int PrimeIdx> void ntt_15smooth_fwd(u64* data, size_t m, ThreadPool& pool);`
      - `template <int PrimeIdx> void ntt_15smooth_inv_to_std(u64* data, size_t m, ThreadPool& pool);`
      - `void mul_15smooth_64(const u64* a, size_t na, const u64* b, size_t nb, u64* out, size_t nout, bool is_square, ThreadPool& pool);`
      - `[[nodiscard]] LeafMulHook make_cpu_leaf_mul_hook(ThreadPool& pool);`
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    - `test_threadpool_exception_propagation` : lance `parallel_for(256, 1, ...)` qui lève `std::runtime_error("injected")` à l'indice `42` sur `8` threads ; vérifie que l'exception est exactement réémise dans l'appelant, qu'aucun thread n'est bloqué, et qu'un second appel `parallel_for` sur le même pool réussit (`E-17b`).
    - `test_next_15smooth_len_boundaries` : vérifie `next_15smooth_len(1) == 1`, `next_15smooth_len(33) == 40`, `next_15smooth_len(65) == 80`, `next_15smooth_len(97) == 120`, `next_15smooth_len(15ULL << 32) == (15ULL << 32)` et rejet `> MAX_15SMOOTH_NTT_LEN`.
    - `test_ntt_15smooth_all_radices_parity` : pour chaque $r_0 \in \{1, 3, 5, 15\}$ et tailles autour des frontières (`32`, `33`, `96`, `160`, `240`, `480`, `1920` limbes), compare `mul_15smooth_64` en `SQ` (`is_square = true`) et `MUL` (`is_square = false`) bit-à-bit contre `mul_schoolbook_ref` (`u128`), sur entrées aléatoires déterministes et sur entrées saturées `0xffffffffffffffffULL`.
    - `test_ntt_24t_scaling_and_determinism` : vérifie l'égalité bit-à-bit de `mul_15smooth_64` à `1`, `4`, `12` et `24` threads (`M = 3 * 2^17` et `M = 15 * 2^15`) dans tous les modes de compilation (`ASan/UBSan`, `TSan`, `-O3`), et garde l'assertion de débit multi-threads `>= 4,0×` (fermeture préventive de `E-23` qui stagnait à `1,61–2,00×` sur hôte `>= 8` cœurs) par `#if !defined(__SANITIZE_ADDRESS__) && !defined(__SANITIZE_THREAD__)` afin d'être exécutée en build `-O3` sans sanitizer (cible `bench-scaling` de `engines/cpu/Makefile`) sans floconnement lié au surcoût *shadow memory*.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `g++ -std=c++20 -O2 -pthread -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_2` -> échoue sur `parallel_pool.hpp` / `ntt_15smooth_3p64.hpp` absents.
  - [ ] **3. Implémenter `parallel_pool.hpp` et `ntt_15smooth_3p64.hpp`** :
    - `parallel_pool.hpp` : structure `alignas(64) std::atomic<size_t> next_idx_` séparée des verrous/CV sur sa propre ligne de cache (`64` octets), prise par lots dynamiques `chunk = max(min_chunk, remaining / (4 * threads))` ; capture `std::current_exception()` sous `std::mutex`, décrémente un compteur `remaining_workers_` même en cas d'exception, puis `std::rethrow_exception` dans le thread appelant.
    - `ntt_15smooth_3p64.hpp` :
      - Étage de tête radix-$r_0$ (`r0 ∈ {3, 5, 15}`) : **Winograd-3** (`2` muls modulaires par triplet : $m_1 = (x_1 + x_2) \cdot (-\tfrac{3}{2})$, $m_2 = (x_1 - x_2) \cdot (\omega_3 - \omega_3^2)/2$), **Winograd-5** (`5` muls modulaires par quintuplet selon le schéma de Winograd sur $\mathbb{Z}_5^\times$), et composite $3 \times 5$ (`dft15_kernel`, commentaire exact sur le décompte réel d'opérations Winograd `E-22`) + twist $\omega_M^{t \cdot n_0}$.
      - Sous-transformées puissance de 2 ($N_2 = 2^k$) : DIF Gentleman-Sande aller produisant l'ordre bit-inversé, produit/carré ponctuel directement en ordre bit-inversé, DIT Cooley-Tukey retour vers l'ordre naturel + étage de tête inverse fusionnant $M^{-1} \bmod P_i$ et sortie de Montgomery (`from_mont`). **Zéro permutation bit-reversal globale**.
      - Correctifs `E-23` intégrés nativement : (a) parallélisation sur les `r0` blocs simultanément ; (b) pour les étages où `num_blocks ∈ {2, 4, 8, 16} < thread_count`, parallélisation **intra-bloc** sur les `half_len` papillons (`pool.parallel_for(num_blocks * half_len, 256, ...)`) ; (c) parallélisation complète de `from_u64` (réduction mod `P1/P2/P3` + zero-pad) et de la multiplication ponctuelle $\hat{A}_i^2$ / $\hat{A}_i \hat{B}_i$.
  - [ ] **4. Vérifier le succès (GREEN), `ASan/UBSan`, `TSan` et scaling `-O3`** :
    - `g++ -std=c++20 -O2 -g -fsanitize=address,undefined -fno-omit-frame-pointer -pthread -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_2 && /tmp/test_t1_2 --filter=t1_2`
    - `g++ -std=c++20 -O2 -g -fsanitize=thread -pthread -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_2_tsan && TSAN_OPTIONS="halt_on_error=1" setarch x86_64 -R /tmp/test_t1_2_tsan --filter=t1_2`
    - `g++ -std=c++20 -O3 -march=x86-64-v3 -pthread -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_2_o3 && /tmp/test_t1_2_o3 --filter=t1_2 && rm -f /tmp/test_t1_2 /tmp/test_t1_2_tsan /tmp/test_t1_2_o3` (valide le ratio `>= 4,0×` hors sanitizers).
  - [ ] **5. Commit** : `feat(FibTitan): ajouter parallel_pool.hpp (alignas 64, exception-safe) et ntt_15smooth_3p64.hpp scalable 24T`

---

#### `T1.3` — SHA-256 Extensible `SHA-NI`, Formateur `sci61` 61 Niveaux & Arbre Merkle RFC 6962 C++20

- **Objectif & IDs PRD** : Implémenter dans `sha256_sci61.hpp` : (1) `Sha256` avec point d'extension interne `compress_blocks` prêt pour la branche `SHA-NI` M2 (`E-24`) ; (2) `compute_boundary_sha256` ; (3) `format_scientific_61` 61 niveaux `768` bits dirigés avec les `4` gardes d'entrée strictes alignées sur Go (`E-17b`, `E-22`) et `exact_in = (skipped_limbs == 0)` ; (4) `MerkleTreeBuilder` RFC 6962 par blocs (défaut `16 Mio`, promotion droite immunisée CVE-2012-2459). Couvre **`EF-07`, `EF-08`, `EF-09`, `ENF-01`, `ENF-06`, `ENF-10`, `ENF-11`, `SEC-CERT-02`, `SEC-CERT-03`, `D-03`, `E-17b`, `E-22`, `E-24` (point d'extension)**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/common/sha256_sci61.hpp`
  - `Test` : `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp` (section `T1.3`)
- **Interfaces** :
  - `Consumes` : `<array>`, `<cstdint>`, `<stdexcept>`, `<string>`, `<vector>`.
  - `Produces` (dans `namespace titan::common`) :
    - `inline constexpr u64 MAX_BITLEN = 1ULL << 61;`
    - `inline constexpr u64 MIN_MERKLE_CHUNK_BYTES = 1ULL << 20;` (`1 Mio`)
    - `inline constexpr u64 DEFAULT_MERKLE_CHUNK_BYTES = 16ULL << 20;` (`16 Mio`)
    - `inline constexpr u64 MAX_MERKLE_CHUNK_BYTES = 64ULL << 20;` (`64 Mio`)
    - `class Sha256` : `void update(const uint8_t* data, size_t len) noexcept;`, `void update_u32_le(uint32_t v) noexcept;`, `void update_u64_le(u64 v) noexcept;`, `std::array<uint8_t, 32> finalize() noexcept;`, `static std::string to_hex(const std::array<uint8_t, 32>& d);`, méthode protégée/interne `static void compress_blocks(uint32_t state[8], const uint8_t* blocks, size_t num_blocks) noexcept;` (point de branchement `SHA-NI` M2 sans casser M1).
    - `[[nodiscard]] std::array<uint8_t, 32> compute_boundary_sha256(u64 n, u64 bitlen, u64 limbs, const std::vector<u64>& low_limbs, const std::vector<u64>& top_limbs);` — encodage canonique aligné octet-à-octet sur `internal/fibc.BoundarySHA256` : `SHA256("FIBTITAN-BOUNDARY-V1" || LE64(n) || LE64(bitlen) || LE64(limbs) || LE64(len(low_limbs)) || LE64(low_limbs...) || LE64(len(top_limbs)) || LE64(top_limbs...))` (vecteur `F(94)` = `ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e`).
    - `[[nodiscard]] std::string format_scientific_61(u64 bitlen, const std::vector<u64>& top_limbs, u64 skipped_limbs, int precision);`
    - `[[nodiscard]] bool is_valid_merkle_chunk_bytes(u64 chunk_bytes) noexcept;`
    - `class MerkleTreeBuilder` : `explicit MerkleTreeBuilder(u64 chunk_bytes = DEFAULT_MERKLE_CHUNK_BYTES);`, `void update(const uint8_t* data, size_t len);`, `std::array<uint8_t, 32> finalize();`, `u64 total_chunks() const noexcept;`, `u64 chunk_bytes() const noexcept;`.
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    - `test_sha256_nist_and_fibc_golden` : vérifie SHA-256 NIST (`""`, `"abc"`), l'empreinte exacte des trames `"FIBC"` v1 de `F(0)`, `F(1)`, `F(2)`, `F(10)`, `F(93)`, `F(94)` contre les 6 condensats hexadécimaux exacts du tableau §1, et `compute_boundary_sha256(94, 65, 2, {1293530146158671551ULL, 1ULL}, {1293530146158671551ULL, 1ULL}) == "ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e"`.
    - `test_sci61_guards_and_decade_boundary` :
      - Vérifie `format_scientific_61` (`P ∈ {1, 7, 15, 34}`) sur `F(0)` (`"0"`), `F(1)` (`"1.000000e+00"`), `F(10)` (`"5.500000e+01"`), `F(93)` (`"1.220016e+19"`), `F(94)` (`"1.974027e+19"`), et sur un nombre synthétique à `bitlen = 2^61` (zéro débordement d'index dans `round_bf_to_u128`, `E-22`).
      - Vérifie les `4` gardes d'entrée rejetant par `std::invalid_argument` (`E-17b`, `E-22`) : `precision == 0 || precision == 35`, `bitlen == (1ULL << 61) + 1`, `bitlen > 0 && top_limbs.empty()`, et `bits_len64(top_limbs.back())` incohérent avec `bitlen`.
      - Vérifie le report de décade `9.9999995... -> 1.000000e+(exp+1)` et la différence de règle *half-to-even* exact vs tronqué lorsque `skipped_limbs == 0` (`exact_in = true`) par rapport à `skipped_limbs > 0` (`exact_in = false`, bris d'égalité strictement au-dessus du point milieu).
    - `test_merkle_rfc6962_right_promotion` : construit l'arbre Merkle par blocs sur des flux de `0`, `1`, `2`, `3`, `5`, `7` blocs (avec un constructeur interne de test `chunk_bytes` réduit ou blocs réels `1 Mio` via flux synthétique) et vérifie : (a) égalité bit-à-bit avec la définition récursive RFC 6962 (`"FIBTITAN-MERKLE-LEAF-V1" || LE64(idx) || LE64(len) || chunk`, `"FIBTITAN-MERKLE-NODE-V1" || L || R`, promotion droite sans duplication) ; (b) `hash(3 blocs) != hash(4 blocs avec bloc 3 dupliqué)` (immunité CVE-2012-2459) ; (c) rejet de `chunk_bytes ∈ {0, 512K, 3M, 128M}` par `std::invalid_argument`.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `g++ -std=c++20 -O2 -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_3` -> échoue sur `sha256_sci61.hpp` absent.
  - [ ] **3. Implémenter `sha256_sci61.hpp`** :
    - `Sha256` conforme FIPS 180-4 avec `compress_blocks` isolé prêt pour le dispatch `SHA-NI` de M2 (`E-24`).
    - `format_scientific_61` : `0` `float`/`double`, tables dirigées `invPow10Lo[61]` et `invPow10Hi[61]` en flottants `768` bits (`12 × u64`) strictement identiques aux constantes de `internal/fibc/sci61.go` (M0), bornage `e2 <= 768` garanti par la garde `bitlen <= MAX_BITLEN`, `bool exact_in = (skipped_limbs == 0)`.
    - `MerkleTreeBuilder` : pile fixe `std::array<std::array<uint8_t, 32>, 64>` + masque de bits `u64 count_` ; à chaque bloc complet, pousse le hash feuille et replie tant que `(count_ & (1ULL << level)) != 0` ; dans `finalize()`, replie les niveaux actifs du plus bas au plus haut par **promotion droite** (`node(left_higher_level, right_lower_level)` sans jamais dupliquer une feuille).
  - [ ] **4. Vérifier le succès (GREEN) et sanitizers** :
    `g++ -std=c++20 -O2 -g -fsanitize=address,undefined -fno-omit-frame-pointer -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_3 && /tmp/test_t1_3 --filter=t1_3 && rm -f /tmp/test_t1_3` -> `ALL t1_3 PASS`.
  - [ ] **5. Commit** : `feat(FibTitan): ajouter sha256_sci61.hpp (Sha256 extensible SHA-NI, sci61 61 niveaux et Merkle RFC 6962)`

---

#### `T1.4` — Récurrence Takahashi-GMP 2-Carrés `V3`, Pas Final Lucas 1-Produit, DAG Multi-Cibles & `mul_ram_toom`

- **Objectif & IDs PRD** : Implémenter le moteur d'évaluation Fibonacci dans `takahashi_titan.hpp` : préfixe glouton `u64` (`<= 93`), boucle intérieure **Takahashi-GMP 2-carrés purs `V3`** (forme sans emprunt pair/impair, zéro mode Spectral $\mathcal{R}_2$), pas final unifié Lucas 1-produit $L(k) = 2F(k+1) - F(k)$, témoins `(M1, M2)` + `parent_cassini_ok`, passe unique post-calcul `E-02` (SHA-256 + Merkle + témoins + `.fibc.tmp`), exécution DAG multi-cibles (`E-10`), `LeafMulHook`, `mul_ram_toom` (`Karatsuba-2`/`Toom-3`/`Toom-4` 100 % RAM permettant `F(100B)` `<= 25 s` en M1), point d'extension `OocMulHook` pour M2, et purge RAII garantie (`D-08`, `0 o` résiduel). Couvre **`EF-01`, `EF-02`, `EF-07`, `EF-08`, `EF-09`, `EF-12`, `ENF-01`, `ENF-04`, `ENF-09`, `ENF-10`, `ENF-11`, `SEC-CERT-02`, `D-03`, `D-08`, `E-02`, `E-10`, `E-17b`, `E-22`**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/common/takahashi_titan.hpp`
  - `Test` : `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp` (section `T1.4`)
- **Interfaces** :
  - `Consumes` : `primes_3p64.hpp`, `garner_192.hpp`, `parallel_pool.hpp`, `ntt_15smooth_3p64.hpp`, `sha256_sci61.hpp`.
  - `Produces` (dans `namespace titan::common`) :
    - `inline constexpr u64 STEP_WITNESS_PRIME_M1 = 0x7fffffffffffffe7ULL;` ($2^{63} - 25$)
    - `inline constexpr u64 STEP_WITNESS_PRIME_M2 = 0x3fffffffffffffc7ULL;` ($2^{62} - 57$)
    - `using OocMulHook = std::function<void(const std::vector<u64>& a, const std::vector<u64>& b, bool is_square, std::vector<u64>& out)>;` *(forme M1 sur `std::vector<u64>`, repliée sur `mul_ram_toom` `100 %` RAM pour `F(100B)` ; généralisée et remplacée en M2 `T2.8` par `SlabBigInt` + `mul_ooc_toom`/`mul_ooc_sb_compact`, tout en préservant la signature `run_worker_stdio_v4`)*
    - `struct TitanEvalOptions` :
      ```cpp
      struct TitanEvalOptions {
          u64 leaf_limbs = 3ULL << 26;         // Défaut GPU 1,50 Gio, résolu par INIT (E-09)
          u64 ram_budget_bytes = 45ULL << 30;  // Budget RAM <= 45 Gio WSL2 (E-05/E-09)
          std::string regime = "R2";           // "R2" | "R3"
          std::string engine_name = "cpu";     // "cpu" | "cuda"
          std::string format = "sci";          // "sci" | "bin" | "none"
          std::string compact_mode = "auto";   // "auto" | "off" | "sb2" | "sb3"
          int sci_precision = 7;               // [1, 34]
          bool punch_hole = true;              // Utilisé en M2, propagé dès M1
          u64 merkle_chunk_bytes = 0;          // 0 (v1) ou 2^k dans [1M, 64M] (v1.1)
          std::string output_tmp_path;         // Non vide si format == "bin" (opt-in)
          std::string spill_dir;               // Utilisé en M2, purgé D-08
          std::string checkpoint_dir;          // Réservé M2
          std::string checkpoint_policy = "auto"; // Réservé M2
          std::string resume_path;             // Réservé M2
          bool keep_checkpoints = false;       // Défaut false (D-08)
          int threads = 0;
          LeafMulHook leaf_mul_hook;           // CPU ou CUDA
          OocMulHook ooc_mul_hook;             // Optionnel M2 (null => mul_ram_toom en M1)
          std::function<void(const std::string&, u64, u64, u64)> progress_cb;
      };
      ```
    - `struct TitanCommittedItem` : `item_index`, `n`, `engine`, `regime`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `parent_cassini_ok`, `step_mod_ok`, `merkle_chunk_bytes`, `merkle_root_sha256`.
    - `enum class DagOp { SMALL, ADD_DELTA, TRIPLE, DOUBLE, DOUBLE_ADD1 };`
    - `struct TitanDagNode { int id; u64 n; DagOp op; int parent_a; int parent_b; u64 delta; int ref_count; std::vector<int> free_parents; };`
    - `struct TitanDagPlan { std::vector<TitanDagNode> nodes; std::vector<int> target_node_ids; };`
    - `class TitanSessionState` (move-only RAII : libère immédiatement les vecteurs engagés et supprime tout descripteur temporaire dans `~TitanSessionState()`, garantissant `0 o` résiduel `D-08`).
    - Fonctions normatives (`PRD.md` §8.2 Poste 1) :
      - `[[nodiscard]] TitanDagPlan build_deterministic_dag(const std::vector<u64>& targets);` *(mêmes 4 priorités exactes que `internal/dag/planner.go` : `SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`/`DOUBLE_ADD1`)*
      - `[[nodiscard]] TitanCommittedItem compute_target_pre_challenge(u64 target_n, int item_index, const TitanEvalOptions& opts, ThreadPool& pool, TitanSessionState& state);`
      - `[[nodiscard]] std::vector<u64> evaluate_challenge_residues_and_release(const std::vector<u64>& challenge_primes, TitanSessionState& state);`
      - `void execute_dag_session(const std::vector<u64>& targets, const TitanDagPlan* optional_dag, const TitanEvalOptions& opts, ThreadPool& pool, const std::function<std::vector<u64>(const TitanCommittedItem&)>& on_commit_get_challenge, const std::function<void(int, const std::vector<u64>&)>& on_proof);`
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    - `test_takahashi_v3_no_underflow_m1_to_1024` : teste **tous** les indices $N \in [0, 1024]$ (pairs et impairs, incluant $m = 1, 2, 3, 4, 46, 47, 93, 94, 95$) et vérifie la récurrence exacte $F(n) = F(n-1) + F(n-2)$, `parent_cassini_ok == true`, `step_mod_ok == true` et zéro emprunt non signé dans la branche `m` pair (`2B - (3A + 2)`) et `m` impair (`(2B + 2) - 3A`).
    - `test_takahashi_7_golden_sha256_and_challenge` : exécute `compute_target_pre_challenge` + `evaluate_challenge_residues_and_release` sur les **`7/7` vecteurs étalons** (`F(0), F(1), F(2), F(10), F(93), F(94), F(1M)`), vérifie chaque `fibc_sha256`, `bitlen`, `limbs`, `sci` (`P=7`), les `16` résidus contre `fast_doubling_mod_u64(N, p_j)`, et que `state.live_ram_bytes() == 0` après `evaluate_challenge_residues_and_release` (`D-08`).
    - `test_mul_ram_toom_f1m_small_leaf` : exécute `F(1M)` avec `opts.leaf_limbs = 64` (forçant `mul_ram_toom` `Toom-3`/`Toom-4` en RAM avec `D_3 = 6`, `D_4 = 360` et `div_exact_odd_mag`) et vérifie le SHA-256 canonique exact `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab` (prouvant la mécanique RAM utilisée pour `F(100B)` à `B_leaf_GPU = 1,50 Gio`).
    - `test_dag_execution_list_e10` : exécute `execute_dag_session` sur `{10, 93, 94, 100000, 100005, 300000, 94}` (doublon + `ADD_DELTA = 5` + `TRIPLE = 3 * 100000`), vérifie l'égalité bit-à-bit de chaque `fibc_sha256` avec le calcul isolé, le nombre minimal de nœuds calculés (`ADD_DELTA` et `TRIPLE` utilisés), l'ordre restitué et `0` parent vivant résiduel en fin de session.
    - `test_single_pass_e02_and_fault_detection` : vérifie que le mode `bin` écrit `.fibc.tmp` dans la même passe que `fibc_sha256` + `merkle_root_sha256` (`E-02`), et qu'une mutation de 1 bit sur le résultat engagé avant `evaluate_challenge_residues_and_release` produit un résidu qui échoue le défi `16` premiers.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `g++ -std=c++20 -O2 -pthread -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_4` -> échoue sur `takahashi_titan.hpp` absent.
  - [ ] **3. Implémenter `takahashi_titan.hpp`** :
    - Préfixe glouton `u64` (`<= 93`), boucle intérieure **Takahashi-GMP 2-carrés `V3`** (`A = F(m)^2`, `B = F(m+1)^2`, `F(2m+1) = B + A`, `F(2m) = (2B + 2) - 3A` si `m & 1`, sinon `2B - (3A + 2)`, puis si bit courant `== 1` : `(F(2m+1), F(2m+1) + F(2m))`).
    - Contrôle `parent_cassini_ok` sur $(F(k), F(k+1)) \bmod M_1$, puis pas final Lucas 1-produit : $L(k) = 2F(k+1) - F(k)$, $F(2k) = F(k) L(k)$ ou $F(2k+1) = F(k+1) L(k) - (-1)^k$.
    - `mul_ram_toom` : si `max(na, nb) <= opts.leaf_limbs` -> `opts.leaf_mul_hook` ; sinon si `opts.ooc_mul_hook` est fourni (M2) -> `opts.ooc_mul_hook` ; sinon décomposition RAM récursive `Karatsuba-2` / `Toom-3` ($D_3 = 6$, `0xaaaaaaaaaaaaaaabULL`) / `Toom-4` ($D_4 = 360$, `0x4fa4fa4fa4fa4fa5ULL`) en accumulateur unique complément à deux + `div_exact_odd_mag` (avec assertion `borrow == 0` et résultat positif `E-22`).
    - Passe unique post-calcul `LSW -> MSW` (`E-02`) : en-tête `"FIBC"` v1 (`24` o LE) + limbes alimentent simultanément `Sha256`, `MerkleTreeBuilder` (si `merkle_chunk_bytes > 0`), réductions `(M1, M2)` (`step_mod_ok`), capture `low_limbs` (`<= 8`) & `top_limbs` (`<= 8`), et `write()` vers `output_tmp_path` si `--format bin`.
    - `evaluate_challenge_residues_and_release` : lit les limbes engagés (ou relit `.fibc.tmp` en mode `bin`) en une passe `LSW -> MSW`, évalue `F(N) mod p_j` pour les `16..32` premiers en `u128` (`0` allocation par limbe), puis appelle `state.release()` (`vector::clear` + `shrink_to_fit`, `D-08`).
  - [ ] **4. Vérifier le succès (GREEN) et sanitizers** :
    `g++ -std=c++20 -O2 -g -fsanitize=address,undefined -fno-omit-frame-pointer -pthread -Wall -Wextra -Werror -Iengines/common engines/cpu/tests/test_titan_m1_m2.cpp -o /tmp/test_t1_4 && /tmp/test_t1_4 --filter=t1_4 && rm -f /tmp/test_t1_4` -> `ALL t1_4 PASS`.
  - [ ] **5. Commit** : `feat(FibTitan): ajouter takahashi_titan.hpp (2-carrés V3, Lucas 1-produit, DAG E-10 et passe unique E-02)`

---

#### `T1.5` — Worker CPU `fibtitan-cpu --stdio-v4`, Parseur JSONL `v4` 0-dep & Porte Couverture C++20 `> 90,0 %`

- **Objectif & IDs PRD** : Créer le binaire worker `fibtitan-cpu` (`engines/cpu/src/main.cpp`) parlant le protocole IPC JSONL `v4` (`<= 4 096 o`/ligne, `0` dép.), et son `engines/cpu/Makefile` incluant les portes `ASan/UBSan`, `TSan`, `0` instruction `zmm`, `0` dépendance dynamique interdite et la cible bloquante **`coverage`** (**`> 90,0 %` lignes** via `g++ --coverage` + purge `*.gcda`/`*.gcno`/`*.gcov` `D-08`). Couvre **`EF-01`, `EF-02`, `EF-09`, `EF-12`, `ENF-06`, `ENF-09`, `ENF-10`, `ENF-11`, `D-08`, `D-10`, `E-02`, `E-09`, `E-10`, `E-17b`, `E-23`**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/cpu/Makefile`, `FibTitan/engines/cpu/src/main.cpp`
  - `Modify` : `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp` (ajout section `T1.5` JSONL `v4` + couverture complète des branches d'erreur)
- **Interfaces** :
  - `Consumes` : tous les en-têtes `engines/common/*.hpp` (`T1.1`–`T1.4`), contrat IPC JSONL `v4` (`PRD.md` §5.1).
  - `Produces` :
    - Binaire : `FibTitan/build/fibtitan-cpu` acceptant exclusivement `--stdio-v4`.
    - Boucle générique injectable (définie dans `engines/common/takahashi_titan.hpp` et appelée directement par `engines/cpu/src/main.cpp` et `engines/cuda/include/cuda_worker_host.hpp`, évitant toute duplication du parseur JSONL `v4`) :
      `int run_worker_stdio_v4(std::istream& in, std::ostream& out, std::ostream& err_log, const std::string& engine_name, const std::function<titan::common::LeafMulHook(const titan::common::TitanEvalOptions&, titan::common::ThreadPool&)>& hook_factory);`
    - Point d'entrée testable de `engines/cpu/src/main.cpp` (sous garde `#ifndef FIBTITAN_CPU_NO_MAIN`) : `int run_cpu_cli(int argc, char** argv, std::istream& in, std::ostream& out, std::ostream& err_log);`.
    - Messages JSONL `v4` produits/consommés (`protocol_version: 4`, `MaxLineBytes = 4 096`) :
      - Reçoit `INIT` (`mode`, `targets`, `format`, `sci_precision`, `punch_hole`, `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode`, `output_tmp_path`, `spill_dir`, `threads`, `merkle_chunk_bytes`, `checkpoint_dir`, `checkpoint_policy`, `resume_path`, `keep_checkpoints`, `dag`) et `CHALLENGE_ITEM` (`item_index`, `primes[16..32]`).
      - Émet `PROGRESS` (JSONL sur `stdout` + `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` sur `stderr`), `COMMIT_ITEM`, `PROOF_ITEM`, `DONE` (`items_completed`, `peak_disk_bytes`, `ram_peak_bytes` depuis `/proc/self/status` `VmHWM`), ou `ERROR` (`message`).
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `engines/cpu/tests/test_titan_m1_m2.cpp` (`T1.5`) :
    - `test_cpu_worker_ipc_v4_calc_and_list` : pilote `run_worker_stdio_v4` avec `std::istringstream`/`std::ostringstream` sur `calc 1M` (`format="sci"`, `merkle_chunk_bytes=16777216`), `calc 94` (`format="bin"`, `output_tmp_path` temporaire), et `list [10, 93, 94, 1000, 1005, 3000]` (avec et sans `dag` explicite dans `INIT`), vérifie chaque champ JSON `COMMIT_ITEM`, `PROOF_ITEM`, `DONE` (`items_completed`, `ram_peak_bytes > 0`) et la ligne `stderr` `[worker] phase=...`.
    - `test_cpu_worker_ipc_v4_rejects_malformed_and_oversized` : vérifie l'émission d'`ERROR` + code de retour non nul sur : `protocol_version = 3`, ligne `> 4 096` octets, JSON tronqué, `CHALLENGE_ITEM` avec `15` premiers (`< 16`, `D-04`) ou `33` premiers (`> 32`), `item_index` incohérent, `format = "bin"` sans `output_tmp_path`, et `merkle_chunk_bytes = 3000000` (non puissance de 2).
    - `test_worker_d08_cleanup_on_error_and_sigterm` : injecte une erreur en cours de flux `--format bin` et vérifie que `.fibc.tmp` n'est pas laissé corrompu/ouvert par le worker et que la mémoire de session est libérée (`D-08`).
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `make -C FibTitan/engines/cpu test` -> échoue (`engines/cpu/Makefile` absent).
  - [ ] **3. Implémenter `engines/cpu/src/main.cpp` et `engines/cpu/Makefile`** :
    - `main.cpp` : lecteur borné à `4 097` octets (`getline` sur compteur strict, rejet immédiat si `> 4 096` sans EOF), parseur JSON minimaliste `0-dep` (chaînes échappées, `uint64`, booléens, tableaux `[]uint64`, sous-objet `dag`), gestionnaire `SIGINT`/`SIGTERM` positionnant `std::atomic<bool> g_stop_requested` vérifié entre chaque étape et nettoyant tout état temporaire (`D-08`).
    - `engines/cpu/Makefile` :
      - `CXXFLAGS := -std=c++20 -O3 -march=x86-64-v3 -pthread -Wall -Wextra -Werror -MMD -MP -I../common`
      - Vérification post-link dans `$(TARGET)` : `objdump -d $@ | grep -q 'zmm'` interdit (`0` instruction `zmm`) et `ldd $@ | grep -qE 'libgmp\.so|libzstd\.so'` interdit.
      - Cible `test` : compile et exécute `test_titan_m1_m2.cpp` avec `-fsanitize=address,undefined -fno-omit-frame-pointer` (`ASAN_OPTIONS=detect_leaks=1:halt_on_error=1 UBSAN_OPTIONS=print_stacktrace=1:halt_on_error=1`).
      - Cible `test-tsan` : compile et exécute les tests multi-threads sous `-fsanitize=thread`.
      - Cible `bench-scaling` : compile et exécute `test_ntt_24t_scaling_and_determinism` en `-O3 -march=x86-64-v3` (sans sanitizer) pour prouver le speedup `>= 4,0×` (`E-23`).
      - Cible **`coverage`** (`ENF-11`, `D-10`, `D-08`, `PROTO-04`) : compile dans un dossier temporaire `$(BUILD_DIR)/cpu_cov` avec `-std=c++20 -O0 -g --coverage -pthread -Wall -Wextra -Werror -DFIBTITAN_CPU_NO_MAIN`, exécute le binaire de tests complet, mesure la couverture de lignes sur `engines/common/*.hpp` et `engines/cpu/src/main.cpp` via `gcovr` (ou `gcov` + `awk` sans dépendre de Python 3, aligné sur M2 `T2.9`, **zéro exclusion artificielle**), valide d'abord par contrôle négatif **`PROTO-04`** que `pct == 90.0` échoue (`! awk 'BEGIN { exit !(90.0 > 90.0) }'`), échoue avec code `1` si `!(pct > 90.0)` (seuil strict `> 90,0 %`), et exécute en `trap EXIT` `rm -rf $(BUILD_DIR)/cpu_cov && find .. -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov' | xargs -r rm -f` (`D-08`).
  - [ ] **4. Vérifier le succès (GREEN), sanitizers, scaling & couverture `> 90,0 %`** :
    - `make -C FibTitan/engines/cpu all test test-tsan bench-scaling coverage` -> `0` erreur `ASan/UBSan`/`TSan`, speedup `>= 4,0×`, `0` `zmm`, `0` `libgmp`/`libzstd`, couverture lignes C++20 strictement `> 90,0 %`, test négatif `PROTO-04` (`90.0 %` rejeté) vert, et `find FibTitan/engines -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov'` renvoie vide (`D-08`).
  - [ ] **5. Commit** : `feat(FibTitan): implémenter worker fibtitan-cpu --stdio-v4 et porte couverture C++20 > 90 %`

---

#### `T1.6` — Moteur Feuille CUDA `sm_80..sm_120` : Bailey 4-Step SMEM (`0` spill) & **GPU-Garner 192 bits**

- **Objectif & IDs PRD** : Concevoir et implémenter `cuda_leaf_15smooth.cuh` et `cuda_leaf_15smooth.cu` : `CudaLeafConfig` (`B_leaf_GPU = 3 · 2^26 = 1,50 Gio` local + table Datacenter `D-02`), `CudaLeafEngine` RAII (pool `cudaHostAllocPortable` persistant, 3 `cudaStream_t` recouvrant Calcul ↔ PCIe sous `AsyncEngineCount = 1`), kernels NTT `15-smooth` (`r0 ∈ {1, 3, 5, 15}`, Winograd-3/5, Bailey 4-Step SMEM `32×33` `L <= 256` à **`0` spill registre** sur `sm_80..sm_120`), et **CRT Garner 192 bits résident GPU (`gpu_garner_carry`, `57,3 ms`, `<= 12,0 Gio` VRAM WDDM, `VmHWM ~ 6,0 Gio`)**. Couvre **`EF-12`, `ENF-01`, `ENF-02`, `ENF-04`, `ENF-06`, `ENF-10`, `ENF-11`, `D-02`, `D-10`, `E-05`, `R-02`, `R-05`**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/cuda/include/cuda_leaf_15smooth.cuh`, `FibTitan/engines/cuda/src/cuda_leaf_15smooth.cu`, `FibTitan/engines/cuda/tests/test_cuda_leaf_device.cu`
- **Interfaces** :
  - `Consumes` : `engines/common/{primes_3p64.hpp,garner_192.hpp,parallel_pool.hpp,ntt_15smooth_3p64.hpp}`, CUDA Runtime API 13.0 (`--cudart static`).
  - `Produces` (dans `namespace titan::cuda`) :
    - Constantes de calibration Datacenter & locale (`D-02`) :
      - `inline constexpr u64 LEAF_LIMBS_LOCAL_16G = 3ULL << 26;` (`1,50 Gio`)
      - `inline constexpr u64 LEAF_LIMBS_L4_24G = 5ULL << 26;` (`2,50 Gio`)
      - `inline constexpr u64 LEAF_LIMBS_A100_40G = 1ULL << 29;` (`4,00 Gio`)
      - `inline constexpr u64 LEAF_LIMBS_A100_80G = 1ULL << 30;` (`8,00 Gio`)
      - `inline constexpr u64 LEAF_LIMBS_G4_96G = 5ULL << 28;` (`10,00 Gio`)
      - `[[nodiscard]] u64 calibrate_gpu_leaf_limbs(u64 vram_total_bytes) noexcept;`
    - `struct CudaLeafConfig` :
      ```cpp
      struct CudaLeafConfig {
          u64 max_leaf_limbs = LEAF_LIMBS_LOCAL_16G; // 3 * 2^26 = 1,50 Gio
          u64 min_gpu_conv_limbs = 65536ULL;         // Seuil rentabilité PCIe
          bool enable_gpu_garner = true;             // 57 ms, VmHWM ~ 6,0 Gio, <= 12 Gio VRAM
          int device_id = 0;
          u64 vram_budget_bytes = 0;                 // 0 = auto (plafonné 12,0 Gio WDDM 16 Go)
      };
      ```
    - `struct CudaLeafStats { u64 leaves_gpu{0}; u64 leaves_cpu_fallback{0}; u64 peak_vram_bytes{0}; u64 peak_pinned_bytes{0}; bool gpu_garner_active{true}; };`
    - `class CudaLeafEngine` :
      - `explicit CudaLeafEngine(const CudaLeafConfig& cfg, titan::common::ThreadPool& fallback_pool);`
      - `~CudaLeafEngine() noexcept;`
      - `void multiply_leaf(const u64* a, size_t na, const u64* b, size_t nb, u64* out, size_t nout, bool is_square);`
      - `[[nodiscard]] titan::common::LeafMulHook make_hook();`
      - `[[nodiscard]] const CudaLeafStats& stats() const noexcept;`
    - Kernels device chauds (`__global__`, tous vérifiés à **`0` byte stack frame / spill stores / spill loads** par `ptxas -v`) :
      - `k_reduce_pad_u64` (conversion + zero-pad mod `P1/P2/P3`)
      - `k_dft_head_15smooth_fwd` & `k_dft_head_15smooth_inv` ($r_0 \in \{3, 5, 15\}$, Winograd-3/5, fusion $M^{-1} \bmod P_i$ + sortie Montgomery)
      - `k_bailey_col_ntt_256`, `k_bailey_twiddle_transpose_32x33`, `k_bailey_row_ntt_256` (SMEM `L <= 256`, `<= 32 Kio` SMEM, `>= 2` blocs/SM)
      - `k_pointwise_sqr_mul` ($\hat{A}^2$ ou $\hat{A}\hat{B}$)
      - `k_gpu_garner_local`, `k_gpu_carry_scan_blocks`, `k_gpu_carry_propagate` (GPU-Garner 192 bits + propagation hiérarchique 128 bits + `overflow_flag` device vérifié avant D2H).
- **Étapes TDD** :
  - [ ] **1. Écrire les tests GPU qui échouent** dans `engines/cuda/tests/test_cuda_leaf_device.cu` :
    - `test_cuda_bailey_smem_256_all_radices` : teste `CudaLeafEngine::multiply_leaf` avec `min_gpu_conv_limbs = 1` (pour forcer le chemin GPU même sur tailles rapides) sur **tous** les chemins : `P1/P2/P3`, $r_0 \in \{1, 3, 5, 15\}$ (ex. longueurs de convolution $M \in \{2^{16}, 3\cdot 2^{15}, 5\cdot 2^{15}, 15\cdot 2^{14}, 3\cdot 2^{18}\}$), `is_square = true` et `is_square = false`, mode `enable_gpu_garner = true` ET `enable_gpu_garner = false` (CPU-CRT), et compare **bit-à-bit** avec `titan::common::mul_15smooth_64`.
    - `test_cuda_gpu_garner_max_carry_chain` : multiplie deux opérandes saturés `0xffffffffffffffffULL` de `65 536` et `196 608` limbes (forçant une retenue en cascade à travers tous les blocs GPU-Garner), vérifie la parité bit-à-bit exacte avec CPU et vérifie le rejet propre si `nout` est insuffisant (`overflow_flag != 0`).
    - `test_cuda_1_5gio_leaf_vram_vmhwm` (étiqueté `--full-leaf` sur GPU `>= 16 Go`) : exécute une feuille complète `B_leaf_GPU = 3 * 2^26` (`201 326 592` limbes = `1,50 Gio`), vérifie explicitement que la longueur NTT résolue vaut `M = 3ULL << 27` (`402 653 184` mots = `3,00 Gio`/tampon VRAM) en `SQ` et `MUL` avec `enable_gpu_garner = true`, vérifie `peak_vram_bytes <= 12,5 Gio` (`12,00 Gio` tampons + contexte CUDA), lit le champ `VmHWM:` dans `/proc/self/status` et affirme `VmHWM <= 8,0 Gio` (cible `~6,0 Gio`), ainsi que la parité sur un échantillon de résidus mod `P1/P2/P3` + `M1/M2`.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `nvcc -std=c++20 -O3 -Iengines/common -Iengines/cuda/include engines/cuda/tests/test_cuda_leaf_device.cu -o /tmp/test_cuda_dev` -> échoue (`cuda_leaf_15smooth.cuh` absent).
  - [ ] **3. Implémenter `cuda_leaf_15smooth.cuh` et `cuda_leaf_15smooth.cu`** :
    - Macro `CUDA_CHECK(call)` levant `std::runtime_error` avec `cudaGetErrorString(err)` + `CUDA_CHECK(cudaGetLastError())` après **chaque** lancement de kernel avant tout `cudaMemcpyAsync` D2H (`ENG-GPU-03`).
    - Allocation VRAM plafonnée à `4` tampons de `M` mots `u64` (`d_r1, d_r2, d_r3, d_out` ; à `B_leaf = 1,50 Gio`, `M = 3 * 2^27` = `3,00 Gio`/tampon $\implies$ `12,00 Gio` exacts en `MUL`, `10,50 Gio` en `SQ`, 100 % GDDR7 natif WDDM).
    - Allocation persistante unique du pool hôte `cudaHostAlloc(..., cudaHostAllocPortable)` à la construction de `CudaLeafEngine` (évite `2,06–5,16 s` par feuille) ; 3 `cudaStream_t` (`stream_h2d_`, `stream_compute_`, `stream_d2h_`) synchronisés par `cudaEvent_t` pour recouvrir le calcul NTT du premier `P_{i}` avec le transfert DMA du premier `P_{i+1}` (respectant `AsyncEngineCount = 1`).
    - Arithmétique device `P1/P2/P3` en PTX `mul.hi.u64` / `add.cc.u64` / `addc.u64` à **`0` spill registre** ; étages Bailey SMEM strictement bornés à `L <= 256` (`<= 32 Kio` SMEM avec padding `32 × 33` anti-conflit de banques) pour maintenir `>= 2` blocs/SM sur `sm_120`.
    - **GPU-Garner 192 bits** (`gpu_garner_carry`) :
      1. `k_gpu_garner_local` : chaque bloc de `256` threads lit `(d_r1, d_r2, d_r3)` pour `1 024` indices, reconstruit `u192` par Garner, propage localement la retenue 128 bits sur le segment, écrit les `u64` provisoires dans `d_out` et stocke `(block_carry_lo, block_carry_hi, all_ones_flag)` dans le tampon compact de blocs (`< 16 Mio` VRAM).
      2. `k_gpu_carry_scan_blocks` : préfixe parallèle hiérarchique des retenues de blocs (gérant les blocs propagateurs `all_ones_flag` sur chaîne arbitraire `0xFFFF...`).
      3. `k_gpu_carry_propagate` : ajoute la retenue entrante de chaque bloc dans `d_out`, lève `d_overflow_flag` si une retenue sortante persiste au-delà de `nout`, puis copie uniquement `d_out` (`1×` D2H au lieu de `3×`, `-67 %` PCIe, `VmHWM ~ 6,0 Gio`).
    - Repli automatique interne vers `fallback_pool` (`mul_15smooth_64`) dès que `min(na, nb) < cfg.min_gpu_conv_limbs` (ou si `na + nb <= 2 * SCHOOLBOOK_THRESHOLD_64`).
  - [ ] **4. Vérifier le succès (GREEN), `ptxas -v` (`0` spill) et `compute-sanitizer` (`100 %` chemins kernels)** :
    - `make -C FibTitan/engines/cuda check-ptxas-spill test test-sanitizer`
    - Assertions : `PTXAS_BAD` vide (`0` stack frame, `0` spill store/load sur tous les kernels chauds sur `sm_80, sm_86, sm_89, sm_90, sm_120`), `0` erreur sous `compute-sanitizer --tool memcheck --error-exitcode=1`, `--tool racecheck --error-exitcode=1` et `--tool initcheck --error-exitcode=1` couvrant **100 % des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1, 3, 5, 15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner, `ENF-11`).
  - [ ] **5. Commit** : `feat(FibTitan): implémenter CudaLeafEngine sm_80..sm_120 Bailey 4-Step SMEM <= 256 et GPU-Garner 192b`

---

#### `T1.7` — Worker CUDA `fibtitan-cuda --stdio-v4`, `engines/cuda/Makefile` & Porte `coverage-host > 90,0 %`

- **Objectif & IDs PRD** : Créer le worker `fibtitan-cuda --stdio-v4` (`cuda_worker_host.hpp`, `src/main.cu`) et `engines/cuda/Makefile` avec fatbin multi-arch `sm_80..sm_120` + PTX `compute_120`, contrôle `ldd` (`--cudart static`), contrôle `ptxas -v`, validation `compute-sanitizer` et porte **`coverage-host`** (**`> 90,0 %` lignes** sur tout le code hôte C++ via `gcov`/`llvm-cov` + purge profils `D-08`, `ENF-11`, `D-10`). Couvre **`EF-09`, `EF-12`, `ENF-04`, `ENF-06`, `ENF-09`, `ENF-10`, `ENF-11`, `D-02`, `D-08`, `D-10`, `E-05`, `E-09`, `E-10`**.
- **Fichiers** :
  - `Create` : `FibTitan/engines/cuda/include/cuda_worker_host.hpp`, `FibTitan/engines/cuda/src/main.cu`, `FibTitan/engines/cuda/Makefile`, `FibTitan/engines/cuda/tests/test_cuda_leaf_host.cpp`
- **Interfaces** :
  - `Consumes` : `engines/common/*.hpp` (incluant `run_worker_stdio_v4` dans `takahashi_titan.hpp`), `engines/cuda/include/cuda_leaf_15smooth.cuh`.
  - `Produces` :
    - Binaire : `FibTitan/build/fibtitan-cuda` acceptant exclusivement `--stdio-v4`.
    - `struct ICudaRuntimeOps` (interface virtuelle hôte découplant `cudaHostAlloc`/`cudaFreeHost`/`cudaStreamCreate`/`cudaEventRecord`/`cudaMemGetInfo`/lancement kernels afin que `CudaLeafEngine` et `cuda_worker_host.hpp` soient **100 % testables et instrumentés par `g++ --coverage`** sur tous les chemins nominaux et d'erreur CUDA sans exclusion artificielle `ENF-10`).
    - `int run_cuda_worker_stdio_v4(std::istream& in, std::ostream& out, std::ostream& err_log, ICudaRuntimeOps& rt);`
    - Cibles `engines/cuda/Makefile` : `all`, `remote-build` (`-arch=native`), `check-ptxas-spill`, `test`, `test-sanitizer`, **`coverage-host`**, `clean`.
- **Étapes TDD** :
  - [ ] **1. Écrire les tests hôte qui échouent** dans `engines/cuda/tests/test_cuda_leaf_host.cpp` :
    - `test_cuda_calibrate_leaf_limbs_d02` : vérifie `calibrate_gpu_leaf_limbs` sur les 5 profils exacts du PRD §3.2 (`16 Go -> 3<<26` = `1,50 Gio`, `24 Go -> 5<<26` = `2,50 Gio`, `40 Go -> 1<<29` = `4,00 Gio`, `80 Go -> 1<<30` = `8,00 Gio`, `96 Go -> 5<<28` = `10,00 Gio`) et l'application de `opts.leaf_limbs` reçu dans `INIT` (`E-09`).
    - `test_cuda_host_pool_3streams_and_fallback` : avec un `MockCudaRuntimeOps` fidèle (exécutant les opérations feuilles en mémoire hôte et traçant les appels `HostAlloc`/`StreamCreate`/`EventRecord`/`StreamWaitEvent`/`MemcpyAsync`/`Free`), vérifie : (a) une seule allocation pinned persistante sur `5` feuilles consécutives ; (b) la bascule CPU sous `min_gpu_conv_limbs` (`leaves_cpu_fallback++`) ; (c) l'exécution GPU-Garner vs CPU-CRT ; (d) la libération RAII complète (`0` fuite de stream/event/buffer) même quand `cudaMalloc` retourne `cudaErrorMemoryAllocation` (émet `ERROR` JSONL `v4` proprement sans crash ni fuite).
    - `test_cuda_worker_stdio_v4_e2e_host` : exécute `run_cuda_worker_stdio_v4` sur `calc 1M` (avec Merkle `16M`), `list [10, 93, 94, 1000, 1005]` (DAG `E-10`), vérifie `"engine": "cuda"`, le SHA-256 canonique de `F(1M)`, `PROOF_ITEM`, `DONE` (`peak_disk_bytes == 0`, `ram_peak_bytes > 0`) et la gestion d'erreurs `INIT` / `CHALLENGE_ITEM`.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `make -C FibTitan/engines/cuda coverage-host` -> échoue (`engines/cuda/Makefile` absent).
  - [ ] **3. Implémenter `cuda_worker_host.hpp`, `src/main.cu` et `engines/cuda/Makefile`** :
    - `CUDA_ARCH_FLAGS` (`PRD.md` §6.3 point 5) :
      `-gencode arch=compute_80,code=sm_80 -gencode arch=compute_86,code=sm_86 -gencode arch=compute_89,code=sm_89 -gencode arch=compute_90,code=sm_90 -gencode arch=compute_120,code=sm_120 -gencode arch=compute_120,code=compute_120`
    - Contrôle `ldd` dans `$(BIN)` : interdit `libcudart.so`, `libcufft.so`, `libgmp.so`, `libzstd.so`.
    - `check-ptxas-spill` : compile avec `--ptxas-options=-v` et vérifie par script Python 3 que **tous** les kernels chauds de `cuda_leaf_15smooth.cu` apparaissent et ont exactement `0` `stack frame`, `0` `spill stores`, `0` `spill loads` sur les 5 architectures cibles.
    - `test-sanitizer` : exécute `compute-sanitizer --tool memcheck --error-exitcode=1`, `--tool racecheck --error-exitcode=1` et `--tool initcheck --error-exitcode=1` sur `test_cuda_leaf_device` couvrant 100 % des chemins kernels.
    - **`coverage-host`** (`ENF-11`, `D-10`, `D-08`, `PROTO-04`) : compile `test_cuda_leaf_host.cpp` (incluant `cuda_leaf_15smooth.cuh` + `cuda_worker_host.hpp` + code hôte de `CudaLeafEngine`) avec `g++ -std=c++20 -O0 -g --coverage -pthread -Wall -Wextra -Werror`, extrait le pourcentage de lignes couvertes via `gcovr` ou `gcov` + `awk` (sans dépendre de Python 3, aligné sur M2 `T2.9`, zéro exclusion artificielle), valide le contrôle négatif **`PROTO-04`** prouvant que `pct == 90.0` échoue (`! awk 'BEGIN { exit !(90.0 > 90.0) }'`), échoue si `!(pct > 90.0)` (seuil strict `> 90,0 %`), puis purge inconditionnellement (`trap EXIT`) tous les `*.gcda`, `*.gcno`, `*.gcov` (`D-08`).
  - [ ] **4. Vérifier le succès (GREEN), sanitizers & couverture hôte `> 90,0 %`** :
    `make -C FibTitan/engines/cuda all check-ptxas-spill test test-sanitizer coverage-host` -> `0` erreur `compute-sanitizer`, `0` spill PTX, `ldd` propre, couverture hôte C++ strictement `> 90,0 %`, `0` fichier `.gcda`/`.gcno`/`.gcov` résiduel.
  - [ ] **5. Commit** : `feat(FibTitan): implémenter worker fibtitan-cuda --stdio-v4, check-ptxas-spill et coverage-host > 90 %`

---

#### `T1.8` — Extension `TitanCert v1.1` Go : Arbre Merkle RFC 6962 & Preuves d'Inclusion $O(\log C)$

- **Objectif & IDs PRD** : Implémenter l'arbre Merkle RFC 6962 par blocs dans `internal/fibc` (feuille pure, `0` import interne préservant la bijection `10/11/4`) avec parité bit-à-bit contre `titan::common::MerkleTreeBuilder` (`T1.3`), génération et vérification de preuves d'inclusion $O(\log C)$, immunité CVE-2012-2459, fuzzer dédié et couverture **`>= 95,0 %`** sur `internal/fibc`. Couvre **`EF-03`, `EF-08`, `ENF-06`, `ENF-10`, `ENF-11`, `SEC-CERT-03`, `D-03`, `D-10`**.
- **Fichiers** :
  - `Create` : `FibTitan/internal/fibc/merkle.go`, `FibTitan/internal/fibc/merkle_test.go`
- **Interfaces** :
  - `Consumes` : stdlib Go uniquement (`crypto/sha256`, `encoding/binary`, `errors`, `fmt`, `io`, `os`).
  - `Produces` (dans `package fibc`) :
    - Constantes : `MinMerkleChunkBytes uint64 = 1 << 20`, `DefaultMerkleChunkBytes uint64 = 16 << 20`, `MaxMerkleChunkBytes uint64 = 64 << 20`, `MerkleLeafDomain = "FIBTITAN-MERKLE-LEAF-V1"`, `MerkleNodeDomain = "FIBTITAN-MERKLE-NODE-V1"`.
    - Erreurs sentinelles : `ErrInvalidMerkleChunk`, `ErrInvalidMerkleProof`.
    - `func ValidateMerkleChunkBytes(chunkBytes uint64) error`
    - `type MerkleBuilder struct` : `NewMerkleBuilder(chunkBytes uint64) (*MerkleBuilder, error)`, `Write(p []byte) (int, error)`, `Sum() ([32]byte, uint64, error)` (retourne `(root, totalChunks, err)`).
    - `type MerkleProof struct { ChunkIndex uint64; ChunkLen uint64; TotalChunks uint64; ChunkBytes uint64; Siblings [][32]byte }`
    - `func BuildMerkleProofFromReader(r io.Reader, chunkBytes uint64, targetChunkIdx uint64) (MerkleProof, [32]byte, error)`
    - `func VerifyMerkleInclusion(chunkData []byte, proof MerkleProof, expectedRoot [32]byte) error`
    - `func ComputeFileMerkleRoot(path string, chunkBytes uint64) ([32]byte, uint64, error)`
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `internal/fibc/merkle_test.go` :
    - `TestValidateMerkleChunkBytes` : accepte `{1M, 2M, 4M, 8M, 16M, 32M, 64M}` ; rejette `{0, 512K, 1M+1, 3M, 128M}` avec `errors.Is(err, ErrInvalidMerkleChunk)`.
    - `TestMerkleCVE20122459RightPromotion` : pour `totalChunks ∈ {1, 2, 3, 4, 5, 7, 8, 9, 16}`, compare `MerkleBuilder` streaming contre le calcul récursif RFC 6962 par promotion droite, prouve `root([c0, c1, c2]) != root([c0, c1, c2, c2])` (immunité CVE-2012-2459), et vérifie le vecteur croisé identique au C++20 `T1.3` sur `contracts/fib_{0,1,2,10,93,94}.fibc`.
    - `TestMerkleInclusionProofAllChunks` : génère et vérifie `MerkleProof` pour chaque bloc d'un flux à `1, 3, 5, 7` blocs ; vérifie le rejet (`ErrInvalidMerkleProof`) si 1 bit est altéré dans `chunkData`, si un `Sibling` est modifié, si `ChunkIndex >= TotalChunks`, si `len(Siblings)` est tronqué ou excédentaire, ou si `expectedRoot` diffère.
    - `FuzzMerkleBuilderAndProof` : fuzzer sur découpages arbitraires d'appels `Write(p)` prouvant l'invariance au découpage tampon et la réussite de `VerifyMerkleInclusion`.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `go test -race ./internal/fibc -run TestMerkle` -> échoue (`undefined: NewMerkleBuilder`).
  - [ ] **3. Implémenter `internal/fibc/merkle.go`** :
    - Pile fixe `[64][32]byte` (`<= 2 Kio` RAM, `448 o` utilisés à `4,4T` pour `22 760` blocs de `16 Mio`), hachage feuille `SHA256("FIBTITAN-MERKLE-LEAF-V1" || LE64(idx) || LE64(len) || chunk)`, nœud interne `SHA256("FIBTITAN-MERKLE-NODE-V1" || L || R)`, promotion droite dans `Sum()`.
    - `BuildMerkleProofFromReader` et `VerifyMerkleInclusion` dérivent les côtés gauche/droite de manière déterministe depuis `(ChunkIndex, TotalChunks)` selon le découpage binaire RFC 6962 (aucun tableau de bits superflu, preuve de `<= 15 × 32 = 480 o` à `4,4T`).
  - [ ] **4. Vérifier le succès (GREEN), fuzzer, bijection & couverture `>= 95 %`** :
    - `go test -race -shuffle=on -covermode=atomic -coverprofile /tmp/fibc_cov.out ./internal/fibc && go tool cover -func=/tmp/fibc_cov.out | tail -n 1 && rm -f /tmp/fibc_cov.out` -> couverture `internal/fibc >= 95,0 %`.
    - `go test -run=^$ -fuzz=^FuzzMerkleBuilderAndProof$ -fuzztime=15s ./internal/fibc` -> `0` crash.
    - `go test -race ./internal` -> `TestArchitectureLayering` (`10/11/4`) vert.
  - [ ] **5. Commit** : `feat(FibTitan): ajouter arbre Merkle RFC 6962 et preuves d'inclusion O(log C) dans internal/fibc`

---

#### `T1.9` — Extension `TitanCert v1.1` Go : Transcript `V1.1`, Statistiques `D-08`, Signature Ed25519 & Vérification Binet `top_limbs`

- **Objectif & IDs PRD** : Étendre `internal/oracle` (feuille pure `0` import interne) avec la version rétrocompatible **`TitanCert v1.1`** : transcript `"FIBTITAN-CERT-V1.1"`, quatre statistiques d'exécution `*uint64` (`peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `local_cu_cost`, toujours sérialisées y compris à `0` en `v1.1`, omises en `v1`), champs Merkle, signature/vérification **Ed25519** (`crypto/ed25519` `0-dep`, `"FIBTITAN-SIG-V1" || pubkey_32B || cert_sha256_32B`, contrôle permissions clé `0600`), contrôle **fail-closed** des paires partielles, vérification de **`top_limbs` dans l'encadrement de Binet** (`SEC-CERT-02`, `0` `float64`), maintien de l'empreinte JSON `<= 4 096 o` et couverture **`>= 95,0 %`**. Couvre **`EF-03`, `EF-09`, `ENF-01`, `ENF-06`, `ENF-10`, `ENF-11`, `SEC-CERT-01`, `SEC-CERT-02`, `SEC-CERT-03`, `D-03`, `D-04`, `D-08`, `D-10`, `E-01`, `E-02`, `R-06`**.
- **Fichiers** :
  - `Create` : `FibTitan/internal/oracle/ed25519.go`, `FibTitan/internal/oracle/ed25519_test.go`
  - `Modify (sur M0)` : `FibTitan/internal/oracle/oracle.go`, `FibTitan/internal/oracle/oracle_test.go`
- **Interfaces** :
  - `Consumes` : stdlib Go uniquement (`crypto/ed25519`, `crypto/sha256`, `encoding/binary`, `encoding/hex`, `math/big`, `os`, `runtime`, `strconv`).
  - `Produces` (dans `package oracle`) :
    - Constantes *(conformes `revive: var-naming`, zéro underscore)* : `CertVersionV1 = "titancert-v1"`, `CertVersionV11 = "titancert-v1.1"`, `CertDomainV1 = "FIBTITAN-CERT-V1"`, `CertDomainV11 = "FIBTITAN-CERT-V1.1"`, `SigDomainV1 = "FIBTITAN-SIG-V1"`, `MaxCertJSONBytes = 4096`.
    - Champs ajoutés sur `TitanCertificate` (`oracle.go`, rétrocompatibles `v1`) :
      ```go
      PeakDiskBytes    *uint64 `json:"peak_disk_bytes,omitempty"`
      RAMPeakBytes     *uint64 `json:"ram_peak_bytes,omitempty"`
      ElapsedMS        *uint64 `json:"elapsed_ms,omitempty"`
      LocalCUCost      *uint64 `json:"local_cu_cost,omitempty"`
      MerkleChunkBytes uint64  `json:"merkle_chunk_bytes,omitempty"`
      MerkleRootSHA256 string  `json:"merkle_root_sha256,omitempty"`
      Ed25519Pubkey    string  `json:"ed25519_pubkey,omitempty"`
      Ed25519Sig       string  `json:"ed25519_sig,omitempty"`
      ```
    - `type VerifyCertOptions struct { ExpectedEd25519Pubkey ed25519.PublicKey; RequireEd25519 bool }`
    - `func ComputeCertSHA256(c *TitanCertificate) (string, error)` *(calcule `cert_sha256` pour `titancert-v1` bit-à-bit identique à M0 et pour `titancert-v1.1` avec `FIBTITAN-CERT-V1.1` + stats `*uint64` + Merkle)*
    - `func SealCert(c *TitanCertificate) error` *(signature alignée sur M0 : appelle `ComputeCertSHA256`, affecte `c.CertSHA256` et vérifie la cohérence de version/stats)*
    - `func LoadEd25519PrivateKeyFile(path string) (ed25519.PrivateKey, error)` (vérifie `mode.Perm() & 0o077 == 0` sous POSIX `0600`, accepte 32 o seed ou 64 o clé brute/hex)
    - `func LoadEd25519PublicKeyFile(path string) (ed25519.PublicKey, error)` (accepte 32 o bruts ou 64 hex)
    - `func SignCertificateEd25519(c *TitanCertificate, priv ed25519.PrivateKey) error`
    - `func VerifyCertificateEd25519(c *TitanCertificate, expectedPub ed25519.PublicKey) error`
    - `func VerifyTopLimbsBinet(n uint64, bitlen uint64, topLimbs []uint64) error` *(étend/durcit M0 : `0` `float64`, `math/big.Float` haute précision `Prec = 768` bits)*
    - `func VerifyCertCore(c *TitanCertificate) error` & `func VerifyCertV11(c *TitanCertificate, opts VerifyCertOptions) error` *(extension rétrocompatible sur `VerifyCertCore` de M0, conforme `revive: var-naming`)*
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** dans `internal/oracle/ed25519_test.go` et `oracle_test.go` :
    - `TestTitanCertV1BackwardCompatibility` : vérifie qu'un certificat `titancert-v1` de M0 garde **exactement** le même `cert_sha256` et n'émet aucun champ `v1.1` en JSON.
    - `TestValidateCertV11RejectsPartialPairsAndV1Leak` : vérifie le rejet *fail-closed* des `6` cas invalides : (1) `merkle_chunk_bytes > 0` sans `merkle_root_sha256` ; (2) `merkle_root_sha256 != ""` sans `merkle_chunk_bytes` ; (3) `ed25519_pubkey != ""` sans `ed25519_sig` ; (4) `ed25519_sig != ""` sans `ed25519_pubkey` ; (5) tout champ `v1.1` (Merkle, Ed25519 ou stats) présent sur `cert_version == "titancert-v1"` ; (6) un des 4 pointeurs stats `nil` sur `cert_version == "titancert-v1.1"`.
    - `TestEd25519SignVerifyAndKeyPerms` : cycle génération -> sauvegarde clé `0600` -> `SignCertificateEd25519` -> `VerifyCertificateEd25519` ; vérifie le rejet sur clé `0644` (POSIX), sur substitution de `ed25519_pubkey`, sur altération de 1 bit de `ed25519_sig` ou de `peak_disk_bytes`, et lorsque `expectedPub != pubkey`.
    - `TestVerifyTopLimbsBinetRejects1ULP` : vérifie l'acceptation des `top_limbs` exacts de `F(0), F(1), F(10), F(93), F(94), F(1M)` et d'un vecteur Binet haute précision pour `F(1T)`, et vérifie le rejet dès qu'un limbe de `top_limbs` est perturbé de `±1` (`SEC-CERT-02`).
    - `TestTitanCertV11WorstCaseSizeUnder4KiB` : sérialise en JSON indenté un `TitanCertificate` `v1.1` pire cas (`N = 4_390_000_000_000`, `P = 34`, `8 + 8` limbes max, `k = 32` premiers, 4 stats, Merkle + Ed25519) et affirme `len(rawJSON) <= 4096` (`~3 160 o <= 4 096 o`).
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `go test -race ./internal/oracle -run "TestTitanCertV1|TestValidateCertV11|TestEd25519|TestVerifyTopLimbs"` -> échoue (`undefined: SignCertificateEd25519`).
  - [ ] **3. Implémenter `ed25519.go` et mettre à jour `oracle.go`** :
    - `ComputeCertSHA256` & `SealCert` : conservent `FIBTITAN-CERT-V1` intact (`writeStr(strconv.Itoa(c.SciPrecision))`) ; pour `titancert-v1.1`, utilisent `"FIBTITAN-CERT-V1.1"` et ajoutent dans l'ordre fixe `LE64(merkle_chunk_bytes)`, `writeStr(merkle_root_sha256)`, `LE64(*peak_disk_bytes)`, `LE64(*ram_peak_bytes)`, `LE64(*elapsed_ms)`, `LE64(*local_cu_cost)` ; `SealCert` affecte `c.CertSHA256` et retourne `error`.
    - `VerifyCertCore` / `VerifyCertV11` : appliquent les 6 contrôles *fail-closed* `v1`/`v1.1` (paires partielles, fuites `v1.1 -> v1`, stats non-nil en `v1.1`, `VerifyTopLimbsBinet`, `ParentCassiniOK`, `StepModOK`, taille JSON `<= 4 096 o`) puis délèguent à `VerifyCertificateEd25519` lorsque la signature est présente ou exigée.
    - `SignCertificateEd25519` / `VerifyCertificateEd25519` : calcule `msg = "FIBTITAN-SIG-V1" || pubkey(32B) || cert_sha256_raw(32B)` (`79` octets), signe/vérifie via `crypto/ed25519`.
    - `VerifyTopLimbsBinet` : pour `n <= 93`, vérifie la valeur exacte `u64` ; pour `n >= 94`, calcule $\log_2(\varphi^n / \sqrt{5}) = n \log_2 \varphi - \tfrac{1}{2}\log_2 5$ en `math/big.Float` (`Prec = 768` bits : `61` bits entiers à $2{,}5\times 10^{18}$ + `512` bits de tête + `195` bits de garde, constantes précalculées en base 16, zéro `float64`), dérive les `min(8, L)` limbes de tête via `exp2(frac)` avec borne d'incertitude `±2 ULP` sur le dernier limbe transmis, et vérifie l'encadrement exact de `topLimbs`.
  - [ ] **4. Vérifier le succès (GREEN), bijection & couverture `>= 95 %`** :
    - `go test -race -shuffle=on -covermode=atomic -coverprofile /tmp/oracle_cov.out ./internal/oracle && go tool cover -func=/tmp/oracle_cov.out | tail -n 1 && rm -f /tmp/oracle_cov.out` -> couverture `internal/oracle >= 95,0 %`.
    - `go test -race ./internal` -> `TestArchitectureLayering` (`10/11/4`) et `TestRepoInvariants` verts.
  - [ ] **5. Commit** : `feat(FibTitan): étendre internal/oracle avec TitanCert v1.1 (stats D-08, Merkle, Ed25519 et Binet top_limbs)`

---

#### `T1.10` — Calibration `B_leaf_GPU` (`D-02`), DAG `list` ($\mathcal{R}_1$ & Worker `E-10`), Propagation `INIT` (`E-09`) & CLI `TitanCert v1.1`

- **Objectif & IDs PRD** : Câbler l'ensemble des évolutions M1 dans l'orchestrateur Go sans rompre la bijection `10/11/4` : (1) calibration `B_leaf_GPU = 3 << 26` (`1,50 Gio`) + profils Datacenter `D-02` et garde `PeakRAMBytes <= RAMAvail` (`E-05`) dans `internal/sysinfo` ; (2) durcissement et parité de `ComputeDAG` en $\mathcal{R}_1$ (`internal/fastpath/fastpath.go`, zéro import `internal/dag`) et transport/reconstruction du DAG côté worker (`E-10`) ; (3) propagation résolue de `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode`, `merkle_chunk_bytes` dans `INIT` et re-planification obligatoire sur repli `cuda -> cpu` (`E-05`, `E-09`) ; (4) activation CLI de `--merkle-chunk`, `--sign-key`, `--verify-pubkey`, `verify --json` `v1.1` (`CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END`, sans `ParentCassiniOK`/`StepModOK` codés en dur sur `.fibc`, `E-01`/`E-02`), version `0.1.0-m1`. Couvre **`EF-02`, `EF-03`, `EF-04`, `EF-06`, `EF-09`, `ENF-04`, `ENF-09`, `ENF-11`, `SEC-CERT-01..03`, `D-02`, `D-03`, `D-07`, `D-08`, `D-10`, `E-01`, `E-02`, `E-05`, `E-09`, `E-10`, `R-02`**.
- **Fichiers** :
  - `Modify (sur M0)` : `FibTitan/internal/sysinfo/{probe.go,sysinfo_test.go}`, `FibTitan/internal/fastpath/{fastpath.go,fastpath_test.go}`, `FibTitan/internal/protocol/{protocol.go,protocol_test.go}`, `FibTitan/internal/cli/{parse.go,run.go,cli_test.go}`
- **Interfaces** :
  - `Consumes` : `internal/dag`, `internal/fibc` (`T1.8`), `internal/oracle` (`T1.9`), workers `fibtitan-cpu` (`T1.5`) & `fibtitan-cuda` (`T1.7`).
  - `Produces` :
    - `internal/sysinfo` : `const DefaultGPULeafLimbs uint64 = 3 << 26` (`1,50 Gio`), `func CalibrateGPULeafLimbs(vramTotalBytes uint64) uint64` (`1,50 / 2,50 / 4,00 / 8,00 / 10,00 Gio`), garde `ErrInsufficientRAMBudget` (classifiée `ExitRuntimeIO = 4` `ARC-07`) si `plan.PeakRAMBytes > info.RAMAvailBytes` (`E-05`).
    - `internal/fastpath` : `type DAGOp string`, `type DAGNode struct { ID int; N uint64; Op DAGOp; ParentA int; ParentB int; Delta uint64; FreeParents []int }`, `type DAGPlan struct { Nodes []DAGNode; TargetNodeIDs []int }`, `func ComputeDAG(ctx context.Context, plan DAGPlan, opts Options) ([]*Result, error)` *(aligné 100 % sur M0 `T0.7`, annulation/`--timeout` `ENG-ALL-04`, zéro import de `internal/dag` ; le mapping `dag.Plan -> fastpath.DAGPlan` est fait dans `internal/cli` pour préserver les `11` arêtes exactes)*.
    - `internal/protocol` : `type DAGPayload struct { Nodes []DAGNodePayload; TargetNodeIDs []int }`, extension de `RunSessionStreams` / `RunWorkerProcess`, champs `InitMessage` (`LeafLimbs`, `Regime`, `RAMBudgetBytes`, `CompactMode`, `MerkleChunkBytes`, `CheckpointDir`, `CheckpointPolicy`, `ResumePath`, `KeepCheckpoints`, `DAG *DAGPayload` omis automatiquement si la ligne `INIT` dépasserait `MaxLineBytes = 4096`), `CommitItemMessage` (`MerkleChunkBytes`, `MerkleRootSHA256`), `DoneMessage` (`PeakDiskBytes`, `RAMPeakBytes`), et `verifyCommittedFIBCFile` validant aussi la racine Merkle RFC 6962 si `merkle_chunk_bytes > 0`.
    - `internal/cli` : drapeaux `--merkle-chunk`, `--sign-key`, `--verify-pubkey` ; rapport `VerifyJSONReport` aligné 100 % sur M0 (§1.2, `T0.9`) et M3 (`T3.2`) : `status` (`"VERIFIED_END_TO_END"` vs `"CERT_CONSISTENT_NOT_E2E_PROOF"`), `target_kind` (`"fibc"|"cert"`), `verified`, `items`, `n`, `bitlen`, `limbs`, `fibc_sha256`, `sci`, `cert_version` (`omitempty`), `parent_cassini_ok` (`*bool,omitempty`, émis uniquement sur `"cert"`, jamais codé en dur sur `"fibc"` `E-01`), `step_mod_ok` (`*bool,omitempty`, idem), `challenge_primes_count`, `merkle_root_sha256` (`string,omitempty`), `merkle_verified`, `ed25519_verified`, `verify_ms`, `notice` ; `Version = "0.1.0-m1"`.
- **Étapes TDD** :
  - [ ] **1. Écrire les tests qui échouent** :
    - `internal/sysinfo/sysinfo_test.go` :
      - `TestCalibrateGPULeafLimbsAllProfiles` (`16/24/40/80/96 Go` -> `1,50/2,50/4,00/8,00/10,00 Gio`, frontière $\mathcal{R}_2/\mathcal{R}_3$ à `37 119 342 810` pour `1,50 Gio`).
      - `TestPlanExecutionRejectsPeakRAMAboveAvail` : simule `RAMAvail = 8 Gio` sur `F(100B)` (`PeakRAM ~ 22 Gio`) -> retourne erreur classifiée `ExitRuntimeIO = 4` (`E-05`).
    - `internal/fastpath/fastpath_test.go` :
      - `TestComputeDAGParityAndLiveness` : évalue `{10, 93, 94, 100000, 100005, 300000, 94}` via `ComputeDAG` (Takahashi-GMP 2-carrés `V3` + `ADD_DELTA` + `TRIPLE` + libération `FreeParents`) et prouve l'identité bit-à-bit de chaque résultat et SHA-256 avec `ComputeSingle` (`E-10`).
    - `internal/protocol/protocol_test.go` :
      - `TestInitPropagatesResolvedPlanAndHandlesOversizedDAG` : vérifie la sérialisation exacte de `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode`, `merkle_chunk_bytes` dans `INIT` (`E-09`), et que si `dag` rend `INIT > 4 096 o`, `DAG` est omis de la ligne `INIT` tout en restant `<= 4 096 o` (le worker reconstruisant le DAG déterministe depuis `targets`).
      - `TestVerifyCommittedFIBCFileChecksMerkle` : altère 1 octet dans `.fibc.tmp` et vérifie le rejet sur discordance `merkle_root_sha256` avant `os.Rename`.
    - `internal/cli/cli_test.go` :
      - `TestFallbackCudaToCpuReplansGeometry` : simule `--engine auto` avec GPU détecté mais binaire `fibtitan-cuda` absent, vérifie que `PlanExecution` est relancé pour `"cpu"` et que `INIT.leaf_limbs` vaut `B_leaf_CPU` et jamais `B_leaf_GPU` (`E-05`, `E-09`).
      - `TestCLICalcVerifyTitanCertV11MerkleEd25519` : génère une paire Ed25519 dans `t.TempDir()` (`0600`), exécute `calc 1M --merkle-chunk 16M --sign-key <priv> --cert-out <cert> --json` (mode défaut `D-08` `0 o` `.fibc`), puis : (a) `verify <cert> --verify-pubkey <pub> --json` affirme `status == "CERT_CONSISTENT_NOT_E2E_PROOF"`, `ed25519_verified == true`, `merkle_verified == false` (car aucun `.fibc` n'est lu), `parent_cassini_ok != nil && *parent_cassini_ok == true`, `step_mod_ok != nil && *step_mod_ok == true` ; (b) en mode opt-in `-o <fibc>`, `verify <fibc> --merkle-chunk 16M --json` affirme `status == "VERIFIED_END_TO_END"`, `parent_cassini_ok == nil`, `step_mod_ok == nil` (`E-01`), recalcule `merkle_root_sha256` en $O(1)$ RAM et laisse `merkle_verified == false` tant qu'aucune racine attendue n'est fournie ; (c) vérifie enfin que `merkle_root_sha256` recalculée égale exactement celle du `.cert.json` associé et valide une preuve d'inclusion de bloc via `fibc.BuildMerkleProofFromReader` + `fibc.VerifyMerkleInclusion` (seul cas établissant `merkle_verified == true`).
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `go test -race ./internal/sysinfo ./internal/fastpath ./internal/protocol ./internal/cli` -> échoue sur nouveaux symboles absents.
  - [ ] **3. Implémenter les 4 paquets Go** en vérifiant strictement qu'aucun nouvel import inter-paquets n'est introduit (`10/11/4` intact).
  - [ ] **4. Vérifier le succès (GREEN), bijection & couverture `> 90,0 %`** :
    `go test -race -shuffle=on -covermode=atomic -coverprofile /tmp/m1_go_cov.out ./... && go tool cover -func=/tmp/m1_go_cov.out | tail -n 1 && rm -f /tmp/m1_go_cov.out` -> `10/10` paquets verts, `TestArchitectureLayering` vert, couverture globale **`> 90,0 %`**, `internal/fibc >= 95 %`, `internal/oracle >= 95 %`.
  - [ ] **5. Commit** : `feat(FibTitan): calibrer B_leaf_GPU D-02, exécuter DAG R1/worker E-10, replanifier repli E-09 et câbler CLI TitanCert v1.1`

---

#### `T1.11` — Parité Croisée E2E `inproc == cpu == cuda`, Campagne $\mathcal{R}_2$ (`35B`) & `F(100B)` (`<= 25 s`), & Portes Qualité M1

- **Objectif & IDs PRD** : Intégrer la compilation et les portes qualité C++20/CUDA dans `Makefile` et `scripts/check.sh`, ajouter les tests E2E de parité croisée `inproc == cpu == cuda` (`contracts/m1_parity_test.go`), et exécuter la validation complète M1 : `7/7` vecteurs étalons, parité sur `1M, 10M, 100M, 1B, 10B, 35B` couvrant $r_0 \in \{1, 3, 5, 15\}$, **`F(100B)` `100 %` RAM (`<= 25 s`)** attesté par `TitanCert v1.1` (`16..32` premiers + Merkle + Ed25519), `0 o` résiduel (`D-08`), et portes bloquantes **`> 90,0 %`** sur Go, C++20 et hôte CUDA + `100 %` chemins kernels `compute-sanitizer`. Couvre **`EF-01`, `EF-02`, `EF-03`, `EF-09`, `EF-12`, `ENF-01`, `ENF-02`, `ENF-04`, `ENF-09`, `ENF-10`, `ENF-11`, `SEC-CERT-01..03`, `D-02`, `D-03`, `D-04`, `D-08`, `D-10`, `E-02`, `E-05`, `E-09`, `E-10`, `E-17b`, `E-22`, `E-23`, `R-02`, `R-05`**.
- **Fichiers** :
  - `Create` : `FibTitan/contracts/m1_parity_test.go`
  - `Modify (sur M0)` : `FibTitan/Makefile`, `FibTitan/scripts/check.sh`
- **Interfaces** :
  - `Consumes` : binaires `build/fibtitan`, `build/fibtitan-cpu`, `build/fibtitan-cuda`, cibles `engines/cpu/Makefile` et `engines/cuda/Makefile`.
  - `Produces` :
    - Cibles `FibTitan/Makefile` : `build-go`, `build-cpu`, `build-cuda`, `test-cpu`, `test-cuda`, `coverage-cpu`, `coverage-cuda-host`, `check`.
    - `scripts/check.sh` mis à jour : ajoute après les portes Go (`> 90,0 %` global, `>= 95 %` `fibc`/`oracle`) l'exécution bloquante de `make -C engines/cpu all test bench-scaling coverage` et, si `nvcc` est disponible dans le `PATH`, `make -C engines/cuda coverage-host check-ptxas-spill` (et `test-sanitizer` si GPU détecté) ; si `nvcc` ou le GPU CUDA manque, affiche explicitement **`CUDA: SKIPPED (prerequis: nvcc/GPU)`** dans le résumé final (`HYG-03`, `PRE-13`, `PROTO-02`, aligné sur M2 `T2.9`) ; conserve un `trap EXIT` vérifiant qu'aucun `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` ne subsiste (`D-08`).
- **Étapes TDD** :
  - [ ] **1. Écrire les tests d'intégration qui échouent** dans `contracts/m1_parity_test.go` :
    - `TestM1SevenGoldenVectorsInprocVsCPU` : compare `inproc` et `fibtitan-cpu` sur les `7/7` vecteurs étalons (`F(0), F(1), F(2), F(10), F(93), F(94), F(1M)`), vérifie SHA-256 exact, `TitanCert v1.1` signé Ed25519 + Merkle `16M`, et `0 o` résiduel dans `--spill-dir` (`D-08`).
    - `TestM1CrossEngineParityCPUvsCUDA` (exécuté dès présence de `build/fibtitan-cuda` + GPU, `t.Skip` justifié uniquement si matériel CUDA absent `PROTO-02`) : compare `inproc` (`<= 50M`), `fibtitan-cpu` et `fibtitan-cuda` sur indices pairs et impairs couvrant $r_0 \in \{1, 3, 5, 15\}$ (`1M`, `10M`, `10M+1`, `100M`, `100M+1`, `1B`), vérifiant `fibc_sha256`, `boundary_sha256`, `merkle_root_sha256`, `sci` (`P = 7` et `P = 34`) et `0 o` résiduel (`D-08`).
    - `TestM1ListDAGParityAcrossEngines` : exécute `fibtitan list 10,93,94,100K,100_005,300K --json` sur `inproc`, `cpu` et `cuda` et vérifie l'égalité bit-à-bit de tous les `fibc_sha256`.
  - [ ] **2. Vérifier l'échec initial (RED)** :
    `go test -race ./contracts -run TestM1` -> échoue si `build/fibtitan-cpu` n'est pas câblé dans le `Makefile` / `check.sh`.
  - [ ] **3. Mettre à jour `Makefile` et `scripts/check.sh`**, puis exécuter la suite E2E + validation paliers lourds `10B`, `35B` ($\mathcal{R}_2$ direct) et `100B` (`100 %` RAM `<= 25 s`).
  - [ ] **4. Vérifier le succès complet (GREEN)** :
    - `make build-go build-cpu build-cuda`
    - `./scripts/check.sh` (WSL2 `go 1.26` : Go `> 90,0 %` / `>= 95 %` `fibc` & `oracle` + C++20 `> 90,0 %` + CUDA `coverage-host > 90,0 %` + `check-ptxas-spill` + `test-sanitizer` + `golangci-lint` v2 + `govulncheck` + `0` profil résiduel `D-08`)
    - Validation `10B`, `35B` et `100B` (`100 %` RAM `<= 25 s`, `VmHWM ~ 6 Gio` par feuille GPU-Garner, `<= 4 096 o` `.cert.json`, `0 o` résiduel dans `--spill-dir`, `fibtitan verify --verify-pubkey` vert).
  - [ ] **5. Commit** : `feat(FibTitan): finaliser jalon M1 (parité E2E inproc/cpu/cuda, portes couverture > 90 % et validation F(35B)/F(100B))`

### 3.4 `Review Focus` — Risques Subtils Spécifiques à `M1`

Chaque risque subtil de M1 ci-dessous est épinglé à un ou plusieurs tests précis pour audit ciblé avant acceptation :

| # | Risque subtil / Mode de défaillance | Impact & Mécanisme de prévention par construction | Tests propriétaires épinglés |
|---|---|---|---|
| **RF-M1-1** | **Débordement silencieux de retenue Garner (`incoming > 0`) ou bris de propagation de chaîne `0xFFFF...` en GPU-Garner hiérarchique** | Produit un limbe haut tronqué ou corrompu sans alarme (faute numérique critique). Prévenu par la garde `if (incoming > 0) throw std::overflow_error` dans `reconstruct_and_carry_64`, le flag propagateur `all_ones_flag` + `d_overflow_flag` dans `k_gpu_garner_local`/`k_gpu_carry_propagate`, et les `static_assert` de marge `28,09` bits. | `T1.1` : `test_garner_carry_chain_overflow_guard`<br>`T1.6` : `test_cuda_gpu_garner_max_carry_chain` |
| **RF-M1-2** | **Effondrement du scaling 24 threads (`E-23` : `1,61–2,00×`) ou deadlock sur exception dans `ThreadPool` (`E-17b`)** | Rend le secours CPU (`K4`) inutilisable et gèle le worker sur erreur mémoire. Prévenu par `alignas(64) next_idx_`, chunking adaptatif, parallélisation des `r0` blocs, des `num_blocks ∈ {2,4,8,16}`, de `from_u64`/point-mul, et capture `std::exception_ptr` avec décrémentation inconditionnelle de `remaining_workers_`. | `T1.2` : `test_ntt_24t_scaling_and_determinism`, `test_threadpool_exception_propagation`<br>`T1.5` : cibles `make test-tsan` & `bench-scaling` (`-O3` sans sanitizer) |
| **RF-M1-3** | **Spill registre PTX caché, chute d'occupation SMEM `L = 512` (`64 Kio`) ou erreur kernel asynchrone ignorée avant D2H (`ENG-GPU-03`)** | Dégrade le débit GPU de `> 2×` ou transfère de la mémoire non initialisée. Prévenu par `L <= 256` (`<= 32 Kio` SMEM, padding `32×33`), `CUDA_CHECK(cudaGetLastError())` après chaque kernel avant D2H, gate `check-ptxas-spill` (`0` stack/spill sur `sm_80..sm_120`) et `compute-sanitizer` (`memcheck` + `racecheck` + `initcheck`) sur `100 %` des chemins kernels. | `T1.6` : `test_cuda_bailey_smem_256_all_radices`<br>`T1.7` : `make -C engines/cuda check-ptxas-spill test-sanitizer` |
| **RF-M1-4** | **OOM hôte WSL2 (`50,98 Gio`) / pagination WDDM VRAM (`> 12,0 Gio`) ou repli `cuda -> cpu` héritant d'un `B_leaf_GPU` inadapté (`E-05`, `E-09`)** | Provoque un crash OOM tardif ou une chute GDDR7 `693 -> 432 Go/s`. Prévenu par `B_leaf_GPU = 3 · 2^26` (`1,50 Gio`) + GPU-Garner (`12,00 Gio` VRAM, `VmHWM ~ 6,0 Gio`), garde pré-vol `PeakRAMBytes <= RAMAvail`, et relance obligatoire de `sysinfo.PlanExecution` sur repli `cuda -> cpu` avant émission d'`INIT`. | `T1.6` : `test_cuda_1_5gio_leaf_vram_vmhwm`<br>`T1.10` : `TestPlanExecutionRejectsPeakRAMAboveAvail`, `TestFallbackCudaToCpuReplansGeometry` |
| **RF-M1-5** | **Faille Merkle CVE-2012-2459 (duplication de feuille impaire), fuite de champs `v1.1` dans `v1`, paires partielles Ed25519/Merkle ou `top_limbs` falsifiés hors Binet (`SEC-CERT-02/03`)** | Permet une seconde préimage Merkle, casse la rétrocompatibilité `v1` ou laisse passer un `.cert.json` incohérent. Prévenu par la promotion droite stricte RFC 6962, le rejet *fail-closed* des 6 combinaisons invalides `v1`/`v1.1`, la liaison `pubkey` dans `"FIBTITAN-SIG-V1"` et `VerifyTopLimbsBinet` en `math/big` (`0` `float64`). | `T1.8` : `TestMerkleCVE20122459RightPromotion`, `FuzzMerkleBuilderAndProof`<br>`T1.9` : `TestTitanCertV1BackwardCompatibility`, `TestValidateCertV11RejectsPartialPairsAndV1Leak`, `TestEd25519SignVerifyAndKeyPerms`, `TestVerifyTopLimbsBinetRejects1ULP` |
| **RF-M1-6** | **Emprunt non signé dans la récurrence 2-carrés `V3`, indexation hors bornes `round_bf_to_u128` (`e2 > 768`) / `exact_in` erroné (`E-17b`, `E-22`), ou `INIT.dag` dépassant `MaxLineBytes = 4 096 o`** | Corrompt $F(2m)$ sur petits $m$, déclenche un UB mémoire dans `sci61` ou bloque l'IPC `v4` sur `list` long. Prévenu par la forme pair/impair sans emprunt prouvée dès $m = 1$, les 4 gardes strictes `sci61` (`bitlen <= 2^61`, `exact_in = (skipped_limbs == 0)`), et l'omission automatique de `INIT.dag` si `> 4 096 o` avec reconstruction déterministe identique côté worker. | `T1.3` : `test_sci61_guards_and_decade_boundary`<br>`T1.4` : `test_takahashi_v3_no_underflow_m1_to_1024`<br>`T1.10` : `TestInitPropagatesResolvedPlanAndHandlesOversizedDAG` |
| **RF-M1-7** | **Fuite d'artefacts temporaires (`.fibc.tmp`) ou de fichiers de couverture (`.gcda`, `.gcno`, `.gcov`, `coverage.out`) violant `D-08` (`0 o` résiduel)** | Pollue l'arbre Git (`HYG-06`) ou laisse des dizaines de Gio sur disque après échec/signal. Prévenu par RAII `TitanSessionState`, gestionnaires `SIGINT`/`SIGTERM`, et nettoyage `trap EXIT` dans `engines/cpu/Makefile`, `engines/cuda/Makefile` et `scripts/check.sh`. | `T1.5` : `test_worker_d08_cleanup_on_error_and_sigterm`, `make -C engines/cpu coverage`<br>`T1.7` : `make -C engines/cuda coverage-host`<br>`T1.11` : `./scripts/check.sh` |

### 3.5 Critères d'Acceptation `M1`, Traçabilité & Commandes de Validation

#### 3.5.1 Critères d'acceptation normatifs M1 (`PRD.md` §8.4)

Le jalon **M1** est accepté si et seulement si **tous** les critères suivants sont prouvés sur artefacts exécutés (`PROTO-01`, `0` erreur, `0` contournement) :

1. **Parité SHA-256 bit-à-bit** : `inproc == cpu == cuda` vérifiée sur les `7/7` vecteurs étalons (`F(0), F(1), F(2), F(10), F(93), F(94), F(1M)`) et sur indices pairs/impairs couvrant $r_0 \in \{1, 3, 5, 15\}$ aux paliers `1M`, `10M`, `100M`, `1B`, `10B`, `35B`, plus parité DAG `list`.
2. **Validation $\mathcal{R}_2$ (`35B`) & `F(100B)` `100 %` RAM (`<= 25 s`)** : `F(35B)` (feuille unique `B_leaf_GPU = 1,50 Gio`) et `F(100B)` (`100 %` RAM `<= 25 s`, `mul_ram_toom`) attestés par `TitanCert v1.1` (`16..32` premiers stricts + Merkle RFC 6962 + Ed25519 vérifié localement, `<= 4 096 o`) ; `VmHWM` mesuré `~6 Gio` par feuille GPU-Garner (ou `<= 15,5 Gio` CPU-CRT), VRAM `<= 12,0 Gio` WDDM, **`0 o` résiduel dans `--spill-dir` (`D-08`)**, `0` erreur `ASan/UBSan`, `TSan` et `compute-sanitizer`, `0` spill PTX (`ptxas -v`), `0` instruction `zmm` (`objdump -d`), `0` bibliothèque dynamique interdite (`ldd`).
3. **Porte couverture bloquante strictement `> 90,0 %` (`ENF-11`, `D-10`)** :
   - C++20 (`engines/common/` + `engines/cpu/`) : **`> 90,0 %` lignes** via `make -C engines/cpu coverage` (`g++ --coverage` + `gcov`/`gcovr`/`llvm-cov`, invoqué par `scripts/check.sh`).
   - Code hôte CUDA (`engines/cuda/`) : **`> 90,0 %` lignes** via `make -C engines/cuda coverage-host` (`gcov`/`llvm-cov`), complété par **`100 %` des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1,3,5,15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner) validés sous `compute-sanitizer`.
   - Go : maintenue **`> 90,0 %` statements** au global et **`>= 95,0 %`** sur `internal/fibc` et `internal/oracle` (bijection `10/11/4` intacte).
   - Purge garantie (`D-08`) : `0` fichier `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` résiduel, et zéro exclusion artificielle (`ENF-10`).
4. **Tous les bloqueurs M1 fermés par construction et testés** : **`E-02`, `E-05`, `E-09`, `E-10`, `E-17b`, `E-22` (volet M1), `E-23`**.

#### 3.5.2 Table de traçabilité M1

| Catégorie | IDs couverts en M1 | Tâches propriétaires |
|---|---|---|
| **Exigences fonctionnelles** | `EF-01`, `EF-02`, `EF-03`, `EF-04`, `EF-06`, `EF-07`, `EF-08`, `EF-09`, `EF-12` | `T1.1`–`T1.11` |
| **Exigences non-fonctionnelles** | `ENF-01`, `ENF-02` (feuille `sm_120` & `100B <= 25 s`), `ENF-04`, `ENF-06`, `ENF-09`, `ENF-10`, `ENF-11` | `T1.1`–`T1.11` |
| **Sécurité certificat** | `SEC-CERT-01`, `SEC-CERT-02`, `SEC-CERT-03` | `T1.3`, `T1.4`, `T1.8`, `T1.9`, `T1.10`, `T1.11` |
| **Décisions actées** | `D-02`, `D-03`, `D-04`, `D-07`, `D-08`, `D-10` *(respect continu `D-01`, `D-05`, `D-06`, `D-09`)* | `T1.3`–`T1.11` |
| **Écarts M1 prévenus** | `E-02` (`T1.4`, `T1.5`, `T1.9`, `T1.10`), `E-05` (`T1.6`, `T1.7`, `T1.10`), `E-09` (`T1.5`, `T1.7`, `T1.10`), `E-10` (`T1.4`, `T1.5`, `T1.10`, `T1.11`), `E-17b` (`T1.1`–`T1.5`), `E-22` volet M1 (`T1.2`, `T1.3`, `T1.4`), `E-23` (`T1.2`, `T1.5`) *(+ renforcement `E-01` en `T1.9`/`T1.10`)* | `T1.1`–`T1.11` |
| **Risques mitigés** | `R-02` (`T1.6`, `T1.10`), `R-05` (`T1.6`), `R-06` (`T1.9`, `T1.10`), `R-07` (`T1.10`) | `T1.6`, `T1.9`, `T1.10` |

#### 3.5.3 Commandes exactes de validation M1 (WSL2 Ubuntu 24.04 LTS, `0 CU`)

```bash
# 1. Prérequis & compilation complète M1 (Go 1.26, g++ 13.3, nvcc 13.0 sm_80..sm_120)
cd <racine-dépôt>/FibTitan
go version && g++ --version && nvcc --version
make build-go build-cpu build-cuda

# 2. Portes C++20 natives : ASan/UBSan, TSan, bench-scaling (-O3 >= 4x), 0 zmm, ldd propre, couverture > 90,0 % + PROTO-04 + purge D-08
make -C engines/cpu test test-tsan bench-scaling coverage

# 3. Portes CUDA natives : 0 spill PTX sm_80..sm_120, 100 % chemins kernels compute-sanitizer, coverage-host > 90,0 % + purge D-08
make -C engines/cuda check-ptxas-spill test test-sanitizer coverage-host

# 4. Portes globales Go + C++20 + invariants AST + fuzzers Merkle + zéro profil résiduel
./scripts/check.sh
go test -run=^$ -fuzz=^FuzzMerkleBuilderAndProof$ -fuzztime=30s ./internal/fibc
test -z "$(find . -name 'coverage.out' -o -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov')"

# 5. Parité croisée E2E inproc == cpu == cuda (7/7 étalons + 1M, 10M, 100M, 1B, 10B, 35B) & DAG list
go test -race -v ./contracts -run TestM1
for N in 1M 10M 100M 1B 10B 35B; do
  h_cpu=$(./build/fibtitan calc "$N" --engine cpu  --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["fibc_sha256"])')
  h_gpu=$(./build/fibtitan calc "$N" --engine cuda --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["fibc_sha256"])')
  test "$h_cpu" = "$h_gpu" || { echo "DIVERGENCE at $N: cpu=$h_cpu cuda=$h_gpu"; exit 1; }
done

# 6. Validation F(100B) 100 % RAM (<= 25 s) + TitanCert v1.1 (Merkle 16M + Ed25519) + 0 o résiduel D-08
mkdir -p /tmp/fibtitan_m1_spill /tmp/fibtitan_m1_keys
# Générer une paire Ed25519 éphémère hors dépôt (permissions 0600 strictes sur clé privée)
openssl genpkey -algorithm ED25519 -out /tmp/fibtitan_m1_keys/test.pem 2>/dev/null
openssl pkey -in /tmp/fibtitan_m1_keys/test.pem -outform DER 2>/dev/null | tail -c 32 > /tmp/fibtitan_m1_keys/test.key
openssl pkey -in /tmp/fibtitan_m1_keys/test.pem -pubout -outform DER 2>/dev/null | tail -c 32 > /tmp/fibtitan_m1_keys/test.pub
chmod 600 /tmp/fibtitan_m1_keys/test.key /tmp/fibtitan_m1_keys/test.pem
./build/fibtitan calc 100B --engine cuda --format sci --merkle-chunk 16M \
  --challenge-primes 16 --spill-dir /tmp/fibtitan_m1_spill \
  --sign-key /tmp/fibtitan_m1_keys/test.key \
  --cert-out /tmp/fibtitan_m1_100B.cert.json --timeout 25s --json
test "$(stat -c %s /tmp/fibtitan_m1_100B.cert.json)" -le 4096
test -z "$(ls -A /tmp/fibtitan_m1_spill)"
./build/fibtitan verify /tmp/fibtitan_m1_100B.cert.json --verify-pubkey /tmp/fibtitan_m1_keys/test.pub --json
rm -rf /tmp/fibtitan_m1_spill /tmp/fibtitan_m1_keys /tmp/fibtitan_m1_100B.cert.json
```

---

## 4. Jalon `M2` : Moteur Out-of-Core R3 (`K2`), `SlabFile`/`io_uring`, `SB2x2`, `SHA-NI`, Checkpointing & Campagne (`T2.1`–`T2.10`)

### 4.1 Vue d'ensemble, Contexte Greenfield & Contraintes `M2`

- **Ancrage réel sur `HEAD` (`ddb418e`)** : `FibTitan/` ne contient que [`PRD.md`](PRD.md) (v2.2, `1 207` lignes). L'architecture M2 est conçue **100 % greenfield** directement dans sa version cible v2.2 — aucune version intermédiaire à pic disque `3,00–4,25×` ou trafic `98,6×` RW n'est jamais implémentée.
- **Frontière exacte M0 / M1 $\to$ M2** :
  - **Consommé de M0 (`internal/`)** : graphe Clean Architecture verrouillé en bijection `10/11/4` (aucune nouvelle arête d'import Go autorisée), parseur CLI manuel et codes `ARC-07` (`0, 2, 3, 4, 5`), protocole IPC JSONL `v4` (`<= 4 096` octets, `INIT`/`PROGRESS`/`COMMIT_ITEM`/`CHALLENGE_ITEM`/`PROOF_ITEM`/`DONE`/`ERROR`), sonde *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))` et `IsUnsafeSpillPath` (`FAT32`/`vfat`/`msdos`/`G:\`/`fuse.drivefs`), contrat `SolveOptimalToomChain(ToomPlanRequest) (ToomPlan, error)` (`CompactRoot ∈ {0, 2, 3}`).
  - **Consommé de M1 (`engines/`)** : `primes_3p64.hpp`, `garner_192.hpp`, `parallel_pool.hpp`, `ntt_15smooth_3p64.hpp` (`LeafMulHook = std::function<void(const uint64_t* a, size_t na, const uint64_t* b, size_t nb, uint64_t* out, size_t nout, bool is_square)>`), `sha256_sci61.hpp` (`titan::common::Sha256` avec méthode interne `compress_blocks` isolée, `MerkleTreeBuilder`, `format_scientific_61`), `takahashi_titan.hpp` (Takahashi-GMP 2-carrés `V3` + Lucas 1-produit + `TitanEvalOptions`/`TitanCommittedItem`), `cuda_leaf_15smooth.cuh` (`B_leaf_GPU = 3ULL << 26` = `1,50 Gio`, GPU-Garner `57,3 ms`, `VmHWM ~ 6,0 Gio`, `CudaLeafEngine::make_hook()`), et `TitanCert v1.1` (Merkle RFC 6962 + Ed25519).
  - **Livré par M2** : le cœur Out-of-Core $\mathcal{R}_3$ `K2` complet (`SlabFile` + `IoUringEngine` syscall brut `0 liburing` + `O_DIRECT` + `PUNCH_HOLE` regroupé `4–16 Mio`, primitives streaming $O(1)$ RAM, Mode Nominal `M2-A` Toom incrémental $D_k \cdot C(X)$ `{6..2}` en complément à deux + `ram_leaf` + fusion `bin == sci`, Mode Compact `M2-C` `SB2x2`/`SB3x3` fusionné dans `diag_acc`, solveur coût total `T_GPU + T_NVMe` RAM-Aware synchronisé Go $\leftrightarrow$ C++20, accélération `SHA-NI`, checkpointing atomique `fibtitan-ckpt-v1` + `--resume` *fail-closed* + auto-purge `D-08`, porte couverture bloquante `> 90,0 %` C++20 & code hôte CUDA + `100 %` kernels `compute-sanitizer`, `FibTitan/README.md` et protocole de campagne Profil A / Profil B).

#### Contraintes Normatives M2 (Non Négociables)

| Règle / ID PRD | Exigence vérifiable en M2 |
|---|---|
| **`D-01`, `D-05`, `EF-11`, `ENF-03`** | Double profil disque : **Profil A** (`C:` `~412 Gio` utiles = `447 − 35 Gio`) garantissant `F(0)..F(1T) <= 60 min`, `F(1,5T)..F(2T) <= 60 min` (sous `io_uring` + GPU-Garner), `F(2,42T)` `SB2x2` (`342,3 Gio`, `> 60 min`) ; **Profil B** (SSD `>= 1 To` `0 CU` / VM GPU dédiée `>= 1 To`) pour `F(3,21T)..F(4,39T)`. Garde *fail-closed* `PeakDiskBytes <= physFree - 35 Gio` (code `4` `ARC-07`). |
| **`D-08`, `EF-01`, `EF-13`, `ENF-09`** | **Zéro empreinte disque persistante par défaut** : `--format sci` sans `-o` ni `--keep-checkpoints` libère **`100 %`** de l'espace disque temporaire (`SlabFile`, `.tmp`, checkpoints après succès, `PUNCH_HOLE` + `unlink` + `discard`/UNMAP VHDX WSL2), laissant **`0 o` résiduel** dans `--spill-dir` et `--checkpoint-dir` et **`<= 4 Kio`** de statistiques/`TitanCert v1.1` seuls. |
| **`ENF-04`, `D-02`** | `RAM_tot <= RAMAvail - 6 Gio` (`<= 45,0 Gio` sous WSL2 `50,98 Gio`, soit **`39,0 Gio`** de cache Toom après `VmHWM ~ 6,0 Gio` GPU-Garner à `B_leaf_GPU = 1,50 Gio` et `<= 12,0 Gio` VRAM WDDM). |
| **`ENF-06`, `ENF-10`** | Zéro dépendance externe (`0 liburing`, syscalls Linux bruts ; `0` OpenSSL, intrinsèques `SHA-NI` natifs). UTF-8 sans BOM + LF strict, `-Wall -Wextra -Werror`, zéro `#pragma ... diagnostic ignored`, zéro `//nolint`, zéro exclusion artificielle de fichiers métier du calcul de couverture. |
| **`ENF-11`, `D-10`** | Porte couverture bloquante strictement **`> 90,0 %`** (`<= 90,0 %` $\implies$ échec) : `make -C engines/cpu coverage` (`g++ --coverage` sur `engines/common/` + `engines/cpu/`), `make -C engines/cuda coverage-host` (`> 90,0 %` sur code hôte C++) + **`100 %` des chemins de kernels device** sous `compute-sanitizer`, Go maintenu `> 90,0 %` global et `>= 95 %` sur `internal/fibc` & `internal/oracle`. Purge garantie de `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` (`D-08`). |
| **Écarts prévenus par construction** | **`E-04`** (mesure VHDX `F(1T)` & restitution `VHDX_Phys`), **`E-15`** (`M2-A` `2,00–2,33×` + `M2-C` `1,75–1,83×` + `bin == sci`), **`E-16`** (cache RAM `39 Gio` + `io_uring` `O_DIRECT` + solveur coût total), **`E-17b`** (`SlabFile` `fallback_id` atomique, `pwrite == 0`, `sizeof(off_t) >= 8`, bornes `toom_ooc` alignées Go/C++, `div_exact_odd_mag<15>` mono-passe), **`E-22`** (assertion `sign > 0 || is_zero()`), **`E-24`** (`SHA-NI` `~2,0–2,5 Go/s`). |
| **Risques mitigés (`R-01..R-08`)** | **`R-01`** (`PUNCH_HOLE` `4–16 Mio` aligné `discard_granularity = 1 Mio` + UNMAP VHDX), **`R-02`** (budget `<= 45 Gio` RAM / `<= 12 Gio` VRAM), **`R-03`** (calibration `3,0–5,0 Go/s` + mesure `F(500B)`/`F(1T)` + checkpointing), **`R-04`** (réduction TBW à `~1,4 / 4,5 / 16 Tio` écrits + interdiction campagne `>= 1T` avant `E-15`/`E-16` + suivi SMART), **`R-05`** (marge thermique `5–10 %`). *(Note : `R-06` et `R-07` sont couverts en M0/M1 ; `R-08` est traité en M3.)* |

### 4.2 Carte Complète des Fichiers Créés et Étendus en `M2`

| Fichier (relatif à `FibTitan/`) | Action | Responsabilité unique en M2 | Tâches |
|---|---|---|---|
| `engines/common/slab_file.hpp` | `Create` | Abstraction RAII `SlabFile` / `SlabBigInt`, `SlabDiskTracker` (comptabilité `live_bytes`/`peak_bytes`/`RW` + purge d'urgence `SIGINT`/`SIGTERM`), `IoUringEngine` (`SYS_io_uring_setup` brut `0 liburing`, `O_DIRECT`, `fallocate` roulant `64–256 Mio`, bloc `2 Mio`, `QD=16`, repli `pread`/`pwrite` + `DONTNEED`), `punch_range` & `punch_consumed_prefix` regroupé `4–16 Mio`. | `T2.1` |
| `engines/common/toom_ooc.hpp` | `Create` | Primitives streaming $O(1)$ RAM (`cmp_mag`, `add_mag`, `sub_mag`, `shl_small_mag`, `shr_small_mag` à garde `batch+1`, `mul_scalar_mag`, `SignedSlab` + assertion `E-22`, `div_exact_odd_mag<D, D_inv>`), matrices $D_3..D_6$, `M2-A` `mul_ooc_toom` (`{6..2}` complément à deux + `ram_leaf` + fusion `bin == sci`), `M2-C` `mul_ooc_sb_compact` (`SB2x2`/`SB3x3` diagonale par diagonale + `PUNCH_HOLE`), miroir C++20 `solve_optimal_toom_chain`. | `T2.2`, `T2.3`, `T2.4`, `T2.5` |
| `engines/common/sha256_sci61.hpp` | `Modify` | Ajout de la voie `SHA-NI` (`__builtin_cpu_supports("sha")` + `[[gnu::target("sha,ssse3,sse4.1")]]` `_mm_sha256*`) dans `titan::common::Sha256::compress_blocks` avec repli scalaire bit-à-bit identique et commutateur de test `set_force_scalar_for_test`. | `T2.6` |
| `engines/common/takahashi_titan.hpp` | `Modify` | Branchement OOC complet (`SlabBigInt`, `mul_ooc_toom`, `mul_ooc_sb_compact`, passe finale fusionnée `div_exact_odd_mag` + `punch_consumed_prefix` + `.fibc.tmp` + `SHA-NI` + Merkle), checkpointing atomique `fibtitan-ckpt-v1` (`.fibtitan.lock`, `O_NOFOLLOW`, `state_a.fibc`, `state_b.fibc`, `checkpoint.json`), reprise *fail-closed* `--resume` et auto-purge `D-08`. | `T2.7`, `T2.8` |
| `engines/cpu/src/main.cpp` | `Modify` | Lecture complète des champs M2 de `INIT` (`compact_mode`, `ram_budget_bytes`, `punch_hole`, `checkpoint_dir`, `checkpoint_policy`, `resume_path`, `keep_checkpoints`), installation du handler `SIGINT`/`SIGTERM` vers `SlabDiskTracker::emergency_cleanup()`, émission de `peak_disk_bytes` et `ram_peak_bytes` (`VmHWM`) dans `DONE`. | `T2.7`, `T2.8` |
| `engines/cuda/src/main.cu` | `Modify` | Câblage identique à `engines/cpu/src/main.cpp` pour les options OOC/checkpointing M2, injection `CudaLeafEngine::make_hook()` (`B_leaf_GPU = 1,50 Gio` + GPU-Garner) dans `takahashi_titan.hpp` et nettoyage signaux `D-08`. | `T2.7`, `T2.8` |
| `internal/sysinfo/probe.go` & `sysinfo_test.go` | `Modify` | Synchronisation complète de `SolveOptimalToomChain(ToomPlanRequest) (ToomPlan, error)` (arités décroissantes `{6..2}`, `CompactRoot ∈ {0, 2, 3}`, objectif coût total `T_GPU + T_NVMe`, politiques RAM-Aware `<= RAMAvail - 6 Gio`, `SB2x2`/`SB3x3`, prise en compte du surcoût disque checkpointing `half`/`quarter` dans `<= physFree - 35 Gio`). | `T2.5` |
| `internal/cli/{parse.go,run.go,cli_test.go}` & `internal/protocol/{protocol.go,protocol_test.go}` | `Modify` | Branchement de bout en bout de `--compact`, `--checkpoint-dir`, `--checkpoint-policy`, `--keep-checkpoints`, `--resume`, contrôle *fail-closed* `IsUnsafeSpillPath` + budget disque checkpoint, re-vérification manifeste/Ed25519 à la reprise (`exit 3`), purge de secours Go sur sortie/signal (`D-08`) et tests E2E OOC/purge/reprise. | `T2.7`, `T2.8` |
| `engines/cpu/tests/test_titan_m1_m2.cpp`, `engines/cpu/Makefile`, `engines/cuda/Makefile`, `scripts/check.sh` | `Modify` | Suite OOC déterministe complète (`--leaf-limbs 64..512`, `ASan/UBSan`), cibles `coverage` C++20 (`> 90,0 %` lignes) & `coverage-host` CUDA (`> 90,0 %` hôte C++) + `test-sanitizer` (`100 %` chemins kernels `compute-sanitizer`), intégration dans `check.sh` et purge garantie des profils (`D-08`). | `T2.1`–`T2.9` |
| `FibTitan/README.md` | `Create` | Guide opérateur concis du 5e moteur (profils A/B, mode défaut `D-08`, prérequis WSL2 `SparseFile`, commandes rapides, protocole de campagne locale Profil A/B et tableau de paliers). | `T2.10` |

### 4.3 Tâches TDD Granulaires `M2` (`T2.1` à `T2.10`)

#### `T2.1` — Sous-système `SlabFile`, `IoUringEngine` (`SYS_io_uring_setup` brut + `O_DIRECT`), `PUNCH_HOLE` (`4–16 Mio`) & Purge RAII/Signaux

- **Objectif & IDs PRD** : Construire la couche de stockage temporaire Out-of-Core haute performance (`3,42 Go/s` W / `5,15–5,95 Go/s` R / `5,17 Go/s` R+W `io_uring`, `0` pollution page cache, `0` dépendance `liburing`) avec libération physique des extents NVMe/VHDX par `FALLOC_FL_PUNCH_HOLE` regroupé (`4–16 Mio`) et garantie `0 o` résiduel sur destruction normale ou signal (`EF-10`, `EF-11`, `ENF-03`, `ENF-06`, `ENF-09`, `D-08`, `E-04`, `E-17b`, `R-01`).
- **Fichiers** :
  - `Create`: `FibTitan/engines/common/slab_file.hpp`
  - `Modify`: `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : en-têtes noyau Linux gardés par `#ifdef __linux__` (`#include <sys/syscall.h>`, `#include <linux/io_uring.h>`) et appels POSIX/Linux (`open`, `pread`, `pwrite`, `fallocate`, `fstat`, `posix_fadvise`, `posix_memalign`, `unlink`, `mmap`, `syscall(__NR_io_uring_setup/__NR_io_uring_enter/__NR_io_uring_register)`), `<atomic>`, `<cstdint>`, `<vector>`.
  - `Produces` dans `namespace titan::common` :
    - `static_assert(sizeof(off_t) >= 8, "64-bit off_t required");` (`E-17b`)
    - `class SlabDiskTracker` :
      - `uint64_t next_slab_id() noexcept;`
      - `void on_alloc(uint64_t bytes) noexcept;` / `void on_free(uint64_t bytes) noexcept;`
      - `void on_read(uint64_t bytes) noexcept;` / `void on_write(uint64_t bytes) noexcept;`
      - `uint64_t live_bytes() const noexcept;` / `uint64_t peak_bytes() const noexcept;`
      - `uint64_t total_read_bytes() const noexcept;` / `uint64_t total_write_bytes() const noexcept;`
      - `int register_active_path(const char* path) noexcept;` / `void unregister_active_path(int slot) noexcept;`
      - `static void emergency_cleanup_signal_safe() noexcept;` *(table statique fixe pré-allouée `MAX_ACTIVE_SLABS = 1024 × PATH_MAX`, utilisant uniquement `unlink()` dans le handler `SIGINT`/`SIGTERM`, 100 % async-signal-safe)*
    - `struct SlabIoConfig` : `std::string spill_dir; bool punch_hole{true}; bool prefer_io_uring{true}; bool force_buffered_fallback{false}; bool simulate_odirect_einval{false};` *(hook de test déterministe pour `O_DIRECT` `EINVAL`)* `uint64_t punch_granularity_bytes{4ULL << 20};` *(borné à `[4 Mio, 16 Mio]`)* `uint64_t prealloc_window_bytes{64ULL << 20};` *(fenêtre roulante `[64 Mio, 256 Mio]`, jamais `1,00 S(N)` d'avance)* `uint64_t io_block_bytes{2ULL << 20}; uint32_t queue_depth{16};`
    - `class IoUringEngine` :
      - `explicit IoUringEngine(uint32_t qd = 16);` *(sous `#ifdef __linux__`, initialise via `<sys/syscall.h>` + `<linux/io_uring.h>` et appels système bruts `syscall(__NR_io_uring_setup [= 425], qd, &params)` + `mmap` des anneaux SQ/CQ/SQEs, opcodes `IORING_OP_READ` / `IORING_OP_WRITE`, `0` bibliothèque `liburing` ; si `ENOSYS`/`EPERM`/`EACCES` ou hors Linux, positionne `available_ = false` sans lever d'exception)*
      - `bool is_available() const noexcept;`
      - `void pread_direct(int fd, void* aligned_buf, size_t len, uint64_t off);` / `void pwrite_direct(int fd, const void* aligned_buf, size_t len, uint64_t off);` *(soumet par lots `<= QD = 16` de `2 Mio` via `syscall(__NR_io_uring_enter [= 426], ...)` avec barrières `memory_order_release`/`acquire` et gère les retours courts / `EINTR`)*
    - `class SlabFile` *(non copiable, `move-only` RAII)* :
      - `SlabFile(const SlabIoConfig& cfg, SlabDiskTracker* tracker, uint64_t initial_limbs = 0);` *(utilise `static std::atomic<uint64_t> fallback_id{1}` quand `tracker == nullptr` [`E-17b`], ouvre `<spill_dir>/.fibtitan_slab_<pid>_<id>.bin` avec `O_RDWR | O_CREAT | O_EXCL | O_CLOEXEC` permissions `0600` ; tente `O_DIRECT` si `io_uring` actif et `!cfg.simulate_odirect_einval`, et bascule automatiquement sur une réouverture sans `O_DIRECT` + `pread`/`pwrite` + `POSIX_FADV_DONTNEED` si le FS renvoie `EINVAL`, ex. `tmpfs`)*
      - `~SlabFile() noexcept;` *(si `punch_hole_`, appelle `punch_range(0, file_size_bytes_)` ; ferme `fd_`, appelle `unlink(path_.c_str())`, désenregistre le slot et crédite `tracker->on_free(live_bytes_)`)*
      - `void read_limbs(uint64_t limb_offset, uint64_t* dst, size_t count) const;`
      - `void write_limbs_at(uint64_t limb_offset, const uint64_t* src, size_t count);` *(préallocation roulante `fallocate(fd, 0, prealloc_end_, prealloc_window_bytes_)` ; distinction explicite `w < 0` vs `w == 0` [`E-17b`])*
      - `void punch_range(uint64_t byte_off, uint64_t byte_len);`
      - `void punch_consumed_prefix(uint64_t consumed_bytes);` *(n'émet `fallocate(fd, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE, last_punched_, chunk)` que lorsque `consumed_bytes - last_punched_ >= punch_granularity_bytes` aligné sur `[4 Mio, 16 Mio]`)*
      - `uint64_t live_bytes() const noexcept;` / `uint64_t size_limbs() const noexcept;` / `bool using_io_uring() const noexcept;`
    - `class SlabBigInt` :
      - stockage hybride `std::vector<uint64_t> ram_` / `std::unique_ptr<SlabFile> disk_`
      - `void switch_to_disk(const SlabIoConfig& cfg, SlabDiskTracker* tracker);`
      - `void read_window(uint64_t limb_off, uint64_t* dst, size_t count) const;`
      - `void write_window(uint64_t limb_off, const uint64_t* src, size_t count);`
      - `void punch_consumed_prefix_limbs(uint64_t consumed_limbs);`
      - `void clear() noexcept;` / `bool is_on_disk() const noexcept;` / `uint64_t size_limbs() const noexcept;` / `bool is_zero() const noexcept;`
- **Étapes TDD** :
  - [ ] Ajouter dans `engines/cpu/tests/test_titan_m1_m2.cpp` les tests :
    1. `test_slab_io_uring_and_buffered_fallback_parity` : écrit `8 Mio` pseudo-aléatoires (`1 048 576` limbes) en mode `io_uring + O_DIRECT` (ou repli si `io_uring_disabled != 0`) et en mode `force_buffered_fallback = true`, relit par fenêtres non alignées (`13 337` limbes) et vérifie l'égalité bit-à-bit ainsi que `total_read_bytes > 0`, `total_write_bytes > 0`.
    2. `test_slab_o_direct_einval_fallback` : active `cfg.simulate_odirect_einval = true` (et teste un dossier `tmpfs` `/dev/shm` si disponible) ; vérifie que `SlabFile` bascule sans exception sur `pread`/`pwrite` + `POSIX_FADV_DONTNEED`, que `using_io_uring() == false`, que la lecture/écriture de `4 Mio` est bit-exacte et que `tracker.live_bytes() == 0` à la destruction.
    3. `test_slab_punch_hole_4mib_zero_blocks` : écrit `16 Mio`, appelle `punch_consumed_prefix` par pas de `1 Mio` (vérifie qu'aucun trou n'est percé avant `4 Mio`), puis atteint `16 Mio` et vérifie via `fstat` que `st.st_blocks == 0` et `tracker.live_bytes() == 0`.
    4. `test_slab_null_tracker_distinct_ids` (`E-17b`) : ouvre deux `SlabFile` simultanés avec `tracker = nullptr` et vérifie deux noms de fichiers distincts sans collision `EEXIST`.
    5. `test_slab_raii_and_sigterm_zero_residual` (`D-08`) : crée un répertoire temporaire dédié, détruit un `SlabBigInt` disque normalement puis lance un processus fils (`fork`) créant un `SlabFile` de `4 Mio` avant de lui envoyer `SIGTERM` ; vérifie dans les deux cas que le répertoire temporaire est strictement vide (`0` fichier, `0 o` résiduel).
  - [ ] Exécuter la commande d'échec attendue : `make -C engines/cpu test` $\implies$ échec de compilation (`slab_file.hpp: No such file or directory`).
  - [ ] Implémenter `FibTitan/engines/common/slab_file.hpp` (`#ifdef __linux__`, `<sys/syscall.h>`, `<linux/io_uring.h>`) avec `IoUringEngine` syscall brut (`__NR_io_uring_setup`, `__NR_io_uring_enter`), tampons `O_DIRECT` alignés `4096` octets (gérant les têtes/queues non alignées par tampon interne de rebond `4 Kio`), préallocation roulante `fallocate` (`64 Mio` par défaut), repli automatique sur `pread`/`pwrite` + `POSIX_FADV_DONTNEED` si `io_uring` indisponible ou `O_DIRECT` renvoie `EINVAL`, regroupement `PUNCH_HOLE` `4–16 Mio`, `SlabDiskTracker` et table async-signal-safe `emergency_cleanup_signal_safe()`.
  - [ ] Exécuter la commande de succès sous sanitizers : `make -C engines/cpu test` (`g++ -std=c++20 -O2 -g -Wall -Wextra -Werror -fsanitize=address,undefined`) $\implies$ `5/5` tests `SlabFile` verts, `0` fuite `ASan/LSan/UBSan`, `0 o` résiduel.
  - [ ] Vérifier UTF-8 sans BOM + LF strict et zéro `#pragma` d'ignorance.
  - [ ] Commit : `feat(FibTitan): add SlabFile with raw io_uring O_DIRECT, 4-16MiB PUNCH_HOLE and RAII/signal purge (T2.1)`.

---

#### `T2.2` — Primitives Streaming O(1) RAM & Division Exacte Mono-Passe `div_exact_odd_mag<D, D_inv>`

- **Objectif & IDs PRD** : Implémenter dans `engines/common/toom_ooc.hpp` l'ensemble des opérations arithmétiques streaming en RAM constante $O(1)$ sur `SlabBigInt`, la division exacte mono-passe `LSW -> MSW` avec détection de faute NVMe (`b_n == 0`), et la fermeture définitive du volet M2 de `E-22` (`sign > 0 || is_zero()`). (`EF-10`, `ENF-01`, `ENF-03`, `E-17b`, `E-22`).
- **Fichiers** :
  - `Create`: `FibTitan/engines/common/toom_ooc.hpp` *(section 1 : primitives streaming & `div_exact_odd_mag`)*
  - `Modify`: `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : `SlabBigInt`, `SlabIoConfig`, `SlabDiskTracker` (`engines/common/slab_file.hpp`).
  - `Produces` dans `namespace titan::common` :
    - `inline constexpr size_t STREAM_WINDOW_LIMBS = 262144;` *(`2 Mio` par tampon ; surchargeable dans les tests à `64` limbes pour exercer les frontières multi-fenêtres)*
    - `struct SignedSlab { int sign{0}; SlabBigInt mag; void assert_positive_or_zero(const char* ctx) const; };` *(lève `std::runtime_error` si `sign < 0 && !mag.is_zero()`, jamais d'abandon silencieux de `.sign` [`E-22`])*
    - `int cmp_mag(const SlabBigInt& a, const SlabBigInt& b, size_t win_limbs = STREAM_WINDOW_LIMBS);`
    - `void add_mag(const SlabBigInt& a, const SlabBigInt& b, SlabBigInt& out, size_t win_limbs = STREAM_WINDOW_LIMBS);`
    - `void sub_mag(const SlabBigInt& a, const SlabBigInt& b, SlabBigInt& out, size_t win_limbs = STREAM_WINDOW_LIMBS);` *(exige `a >= b`, lève `std::runtime_error` si emprunt final non nul)*
    - `void shl_small_mag(const SlabBigInt& a, unsigned shift, SlabBigInt& out, size_t win_limbs = STREAM_WINDOW_LIMBS);` *(`shift ∈ [1, 63]`)*
    - `void shr_small_mag(const SlabBigInt& a, unsigned shift, SlabBigInt& out, size_t win_limbs = STREAM_WINDOW_LIMBS);` *(`shift ∈ [1, 63]`, tampon de lecture de taille **`batch + 1`** limbes avec limbe de garde `next_limb` pour éviter toute troncature aux frontières de fenêtre)*
    - `void mul_scalar_mag(const SlabBigInt& a, uint64_t scalar, SlabBigInt& out, size_t win_limbs = STREAM_WINDOW_LIMBS);`
    - Constantes exactes mod $2^{64}$ vérifiées par `static_assert` :
      - `INV_MOD64_3 = 0xaaaaaaaaaaaaaaabULL` (`3 * INV_MOD64_3 == 1ULL`)
      - `INV_MOD64_5 = 0xcccccccccccccccdULL` (`5 * INV_MOD64_5 == 1ULL`)
      - `INV_MOD64_15 = 0xeeeeeeeeeeeeeeefULL` (`15 * INV_MOD64_15 == 1ULL`, remplace `s_div15` 2 passes [`E-17b`])
      - `INV_MOD64_45 = 0x4fa4fa4fa4fa4fa5ULL` (`45 * INV_MOD64_45 == 1ULL`)
      - `INV_MOD64_1575 = 0x6ffd663cca330997ULL` (`1575 * INV_MOD64_1575 == 1ULL`)
      - `INV_MOD64_7875 = 0x499914728ed701ebULL` (`7875 * INV_MOD64_7875 == 1ULL`)
    - `template <uint64_t D, uint64_t D_inv> void div_exact_odd_mag(SlabBigInt& x, bool punch_consumed = false, size_t win_limbs = STREAM_WINDOW_LIMBS);`
      - `static_assert((D & 1ULL) == 1ULL && D * D_inv == 1ULL);`
      - Itération `LSW -> MSW` : `cur = x_i - b_i`, `uf = (x_i < b_i) ? 1ULL : 0ULL`, `q_i = cur * D_inv`, `b_{i+1} = uint64_t(((__uint128_t)q_i * D) >> 64) + uf`.
      - **Post-condition bloquante** : si `b_n != 0`, lève `std::runtime_error("div_exact_odd_mag: non-zero final borrow")` (auto-détection d'erreur arithmétique/NVMe avec probabilité $1 - 1/D$).
- **Étapes TDD** :
  - [ ] Ajouter dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    1. `test_ooc_primitives_multi_window_boundaries` : force `win_limbs = 16` sur opérandes disque de longueurs `15, 16, 17, 31, 32, 33, 65` limbes ; compare `cmp_mag`, `add_mag`, `sub_mag`, `shl_small_mag(shift ∈ {1, 7, 31, 63})`, `shr_small_mag(shift ∈ {1, 7, 31, 63})` (validant le limbe de garde `batch + 1`) et `mul_scalar_mag` contre des vecteurs RAM de référence.
    2. `test_div_exact_odd_mag_all_six_divisors` : multiplie un `SlabBigInt` disque de `137` limbes (`win_limbs = 16`) par `D ∈ {3, 5, 15, 45, 1575, 7875}`, applique `div_exact_odd_mag<D, D_inv>`, vérifie l'égalité bit-à-bit exacte avec l'original.
    3. `test_div_exact_odd_fault_injection_rejected` : inverse `1` bit dans le limbe médian d'un multiple de `7875` (`D_6` impair), vérifie que `div_exact_odd_mag<7875, INV_MOD64_7875>` lève `std::runtime_error` (`b_n != 0`).
    4. `test_signed_slab_negative_rejected` (`E-22`) : construit un `SignedSlab` avec `sign = -1` et `mag = {42}`, vérifie que `assert_positive_or_zero` lève `std::runtime_error`, et qu'un zéro (`sign = -1`, `mag = {}`) est normalisé sans erreur.
  - [ ] Exécuter `make -C engines/cpu test` $\implies$ échec de compilation (`toom_ooc.hpp` inexistant).
  - [ ] Implémenter les primitives streaming et `div_exact_odd_mag<D, D_inv>` dans `FibTitan/engines/common/toom_ooc.hpp`.
  - [ ] Exécuter `make -C engines/cpu test` (`ASan/UBSan`) $\implies$ `4/4` tests verts, `0` erreur sanitizer.
  - [ ] Commit : `feat(FibTitan): add O(1)-RAM streaming primitives and div_exact_odd_mag<D,D_inv> (T2.2)`.

---

#### `T2.3` — Mode Nominal `M2-A` : Toom Incrémental $D_k \cdot C(X)$ sur `{6, 5, 4, 3, 2}` en Complément à Deux, `ram_leaf` & Fusion `bin == sci`

- **Objectif & IDs PRD** : Implémenter le moteur Toom incrémental `M2-A` en accumulateur unique complément à deux (`N_acc = 2kB + 1`, `35` bits de marge `__int128`), `ram_leaf` obligatoire, et passe finale fusionnée (`shr` + `div_exact_odd_mag` + `punch_consumed_prefix` + `.fibc.tmp` + sink `SHA-NI`/Merkle) prouvant `peak <= 2,05×` (1 niv.) / `<= 2,35×` (`[6, 5]`), **`bin == sci` (`+0,00×`)** et `live_bytes == 0` (`EF-10`, `ENF-01`, `ENF-02`, `ENF-03`, `ENF-04`, `D-05`, `D-08`, `E-15`, `E-16`, `E-22`).
- **Fichiers** :
  - `Modify`: `FibTitan/engines/common/toom_ooc.hpp`
  - `Modify`: `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : `LeafMulHook` (`ntt_15smooth_3p64.hpp`), `SlabFile`/`SlabBigInt`/`SlabDiskTracker` (`slab_file.hpp`), primitives `T2.2`.
  - `Produces` dans `namespace titan::common` :
    - Tables matrices exactes $M^{(k)} = D_k \cdot V_k^{-1}$ (en `int64_t` constants `constexpr`, vérifiées par `M^{(k)} · V_k == D_k · I_{2k-1}`) :
      - `k = 2` (`Karatsuba-2`, 3 pts $\{0, 1, \infty\}$, $D_2 = 1$, $s_2 = 0$, $D_{2,\text{odd}} = 1$) : $c_0 = v_0$, $c_1 = v_1 - v_0 - v_2$, $c_2 = v_2$.
      - `k = 3` (`Toom-3`, 5 pts $\{0, +1, -1, -2, \infty\}$, $D_3 = 6 = 2^1 \cdot 3$, `25/25` coefficients PRD §4.4, $\max|M| = 12$) :
        `[6, 0, 0, 0, 0]`, `[3, 2, -6, 1, -12]`, `[-6, 3, 3, 0, -6]`, `[-3, 1, 3, -1, 12]`, `[0, 0, 0, 0, 6]`.
      - `k = 4` (`Toom-4`, 7 pts $\{0, +1, -1, +2, -2, 1/2\text{ homog. } 2^6 C(1/2), \infty\}$, $D_4 = 360 = 2^3 \cdot 45$, `49/49` coefficients PRD §4.4, $\max|M| = 1\,800$) :
        `[360, 0, 0, 0, 0, 0, 0]`, `[-720, -240, -80, 10, 6, 16, -720]`, `[-450, 240, 240, -15, -15, 0, 1440]`, `[900, 540, -140, -20, 0, -20, 900]`, `[90, -60, -60, 15, 15, 0, -1800]`, `[-180, -120, 40, 10, -6, 4, -180]`, `[0, 0, 0, 0, 0, 0, 360]`.
      - `k = 5` (`Toom-5`, 9 pts $\{0, \pm 1, \pm 2, \pm 1/2, 3, \infty\}$, $D_5 = 12\,600 = 2^3 \cdot 1\,575$, `81/81` coefficients exacts par inversion de Vandermonde homogène, $\max|M| = 198\,450$).
      - `k = 6` (`Toom-6`, 11 pts $\{0, \pm 1, \pm 2, \pm 1/2, \pm 3, 1/3, \infty\}$, $D_6 = 1\,008\,000 = 2^7 \cdot 7\,875$, `121/121` coefficients exacts par inversion de Vandermonde homogène, $\max|M| = 52\,920\,000$).
    - `struct FinalStreamSink` : callback streaming `std::function<void(const uint64_t* limbs, size_t count)> on_limbs;` recevant les limbes finaux exacts $C_0, C_1, \dots$ en une unique passe `LSW -> MSW` (alimentant simultanément `.fibc.tmp` si `--format bin`, `Sha256` `SHA-NI`, `MerkleTreeBuilder`, témoins `(M1, M2)`, `low_limbs` et `top_limbs`).
    - `struct OocContext` : `SlabIoConfig io; SlabDiskTracker* tracker{nullptr}; LeafMulHook leaf_hook; uint64_t leaf_limbs{0}; uint64_t ram_cache_bytes{0}; size_t stream_window_limbs{STREAM_WINDOW_LIMBS};`
    - `void mul_ooc_toom(const SlabBigInt& a, const SlabBigInt& b, SlabBigInt& out, const std::vector<int>& chain, size_t depth, bool is_square, const OocContext& ctx, FinalStreamSink* root_sink = nullptr);`
      - **Invariant `ram_leaf`** : quand `depth == chain.size()` (ou `max(|a|, |b|) <= ctx.leaf_limbs`), charge la feuille directement dans un `std::vector<uint64_t>` en RAM, invoque `ctx.leaf_hook`, et accumule directement depuis RAM sans jamais écrire de dalle feuille sur disque.
      - **Politique RAM-Aware par profondeur** : si l'empreinte restante `<= ctx.ram_cache_bytes`, maintient `e_i(A)`, `e_i(B)` et/ou `acc` en RAM (`FULL_RAM(L>=1)`, `HALF_RAM(acc_L1+L>=2)`, `FULL_RAM(L>=2)`).
      - **Accumulateur unique en complément à deux** : `N_acc = 2 * k * B + 1` limbes (`1,00 S(N) + 8 o`). Pour chaque point $i \in [0, 2k-2]$ : évalue $e_i(A)$ (et $e_i(B)$ si `!is_square`), calcule `v_i` (avec signe $s_i = \text{sign}(e_i(A)) \cdot \text{sign}(e_i(B))$), accumule `acc[j*B ..] += (s_i * M[j][i]) * |v_i|` en `__int128` modulo $2^{64 N_{\text{acc}}}$, puis appelle immédiatement `e_i(A).clear()`, `e_i(B).clear()`, `v_i.clear()`.
      - **Preuve de non-débordement de l'accumulateur** : $0 \le D_k \cdot C < D_6 \cdot 2^{64 \cdot 2kB} < 2^{20 + 64 \cdot 2kB} \ll 2^{63 + 64 \cdot 2kB}$, donc le limbe de poids fort `acc[N_acc - 1]` est strictement `< 2^20` (jamais négatif en complément à deux). L'assertion finale vérifie `(acc[N_acc - 1] >> 63) == 0` (`E-22`) et `b_n == 0` lors de la division finale fusionnée `shr(s_k)` + `div_exact_odd_mag<D_odd, D_inv>` + `punch_consumed_prefix` + `root_sink`.
- **Étapes TDD** :
  - [ ] Ajouter dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    1. `test_toom_matrices_vandermonde_exact` : vérifie algébriquement $M^{(k)} \cdot V_k == D_k \cdot I_{2k-1}$ pour tous $k \in \{2, 3, 4, 5, 6\}$ (`25/25`, `49/49`, `81/81`, `121/121`) et vérifie $\max|M^{(3)}|=12$, $\max|M^{(4)}|=1\,800$, $\max|M^{(5)}|=198\,450$, $\max|M^{(6)}|=52\,920\,000$.
    2. `test_ooc_toom_m2a_bitexact_all_arities` : avec `leaf_limbs ∈ {64, 128, 256, 512}`, vérifie la parité bit-à-bit de `mul_ooc_toom` (`mul` et `sq`) sur `[2]`, `[3]`, `[4]`, `[5]`, `[6]`, `[4, 2]`, `[6, 5]` contre `mul_15smooth_64` direct en RAM.
    3. `test_ooc_toom_peak_disk_bounds` (`E-15`) : mesure `tracker.peak_bytes() / result_bytes` en forçant `punch_granularity_bytes = 4096` (tests déterministes rapides) et `ram_cache_bytes = 0` sur opérandes disque (`leaf_limbs = 512`, `N_op = 16 384` limbes) :
       - `[4]` `sq` `<= 1,55×` ; `[4]` `mul` `<= 2,05×` ; `[6]` `mul` `<= 2,05×` ; `[6, 5]` `mul` `<= 2,35×` ;
       - `tracker.live_bytes() == 0` après destruction.
    4. `test_toom_descending_arity_beats_ascending` : vérifie sur la même taille que le pic disque de `[4, 2]` est strictement inférieur à celui de `[2, 4]` (ordre décroissant PRD §4.4).
    5. `test_ooc_bin_equals_sci_peak` : compare `peak_bytes()` d'un calcul racine avec `root_sink` écrivant `.fibc.tmp` (`bin`) vs `root_sink` calculant uniquement SHA-256 (`sci`) et prouve `PeakDisk(bin) == PeakDisk(sci)` (`+0,00×` à la granularité d'une fenêtre `punch`).
  - [ ] Exécuter `make -C engines/cpu test` $\implies$ échec (symbole `mul_ooc_toom` non défini).
  - [ ] Implémenter les matrices $D_2..D_6$, l'évaluation homogène, l'accumulateur complément à deux, `ram_leaf` et la passe finale fusionnée `bin == sci` dans `FibTitan/engines/common/toom_ooc.hpp`.
  - [ ] Exécuter `make -C engines/cpu test` (`ASan/UBSan`) $\implies$ `5/5` tests verts, `0` erreur sanitizer, `live_bytes == 0`.
  - [ ] Commit : `feat(FibTitan): implement M2-A incremental Toom D_k {6..2} with two's-complement acc and fused bin==sci pass (T2.3)`.

---

#### `T2.4` — Mode Compact `M2-C` : Racine `SB2x2` (et `SB3x3`) Fusionnée Diagonale par Diagonale dans `diag_acc`

- **Objectif & IDs PRD** : Implémenter le Mode Compact `M2-C` (`--compact auto|off|sb2|sb3`) abaissant le pic disque transitoire à `1,75× S(N)` (`SB2x2 + FULL_RAM(L>=2)`), `1,83× S(N)` (`SB2x2 + HALF_RAM`) et `1,67× S(N)` (`SB3x3`), tout en conservant `bin == sci` et en respectant la lecture seule des opérandes checkpoint (`+0,25×` quand `allow_punch_inputs == false`) (`EF-10`, `ENF-02`, `ENF-03`, `D-01`, `D-05`, `E-15`, `E-16`).
- **Fichiers** :
  - `Modify`: `FibTitan/engines/common/toom_ooc.hpp`
  - `Modify`: `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : `mul_ooc_toom`, `FinalStreamSink`, `OocContext`, `SlabBigInt::punch_range` (`T2.1`–`T2.3`).
  - `Produces` dans `namespace titan::common` :
    - `void mul_ooc_sb_compact(SlabBigInt& a, SlabBigInt& b, SlabBigInt& out, int radix_m, const std::vector<int>& sub_chain, bool is_square, bool allow_punch_inputs, const OocContext& ctx, FinalStreamSink* root_sink = nullptr);`
      - Valide `radix_m ∈ {2, 3}` (lève `std::invalid_argument` sinon).
      - Découpe `a` et `b` en `radix_m` tranches virtuelles de longueur $T = \lceil \max(|a|, |b|) / m \rceil$ limbes (lecture directe par offset dans `a`/`b`, zéro copie initiale).
      - Parcours **diagonale par diagonale** $d = 0 \dots 2m - 2$ (`LSW -> MSW`) :
        - `diag_acc` de taille `2T + 1` limbes (`1/m` de $S(N)$) initialisé avec la retenue haute de $d - 1$.
        - Pour tout $(p, q)$ tel que $p + q = d$, $0 \le p, q < m$ : si `is_square && p < q`, calcule une fois `prod = mul_ooc_toom(a_p, a_q, sub_chain)` et ajoute `2 * prod` dans `diag_acc` ; si `is_square && p > q`, saute ; sinon ajoute `mul_ooc_toom(a_p, b_q, sub_chain)` et libère `prod` immédiatement.
        - Émet les `T` limbes bas de `diag_acc` directement vers `out` et/ou `root_sink` (fusion `bin == sci`), conserve `diag_acc[T ..]` comme retenue de $d + 1$.
        - **Libération précoce `PUNCH_HOLE`** : si `allow_punch_inputs == true` et `d >= m - 1`, la tranche morte d'indice `dead = d - (m - 1)` n'interviendra dans aucune diagonale future ($p + q > d \implies p, q > d - (m - 1)$) $\implies$ appelle `a.punch_range(dead * T * 8, T * 8)` (et `b.punch_range(...)` si `!is_square`) regroupé sur `4–16 Mio` !
- **Étapes TDD** :
  - [ ] Ajouter dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    1. `test_ooc_sb2x2_and_sb3x3_bitexact` : vérifie la parité bit-à-bit de `SB2x2+[4]`, `SB2x2+[4, 4]` et `SB3x3+[4]` en `mul` et `sq` (`leaf_limbs ∈ {64, 256}`) contre `mul_15smooth_64` RAM.
    2. `test_ooc_sb2x2_compact_peak` (`E-15`) : vérifie `peak_bytes() / result_bytes <= 1,80×` pour `SB2x2+[4]`, `<= 2,05×` pour `SB2x2+[4, 4]` (`0` cache RAM), `<= 1,70×` pour `SB3x3+[4]`, `PeakDisk(bin) == PeakDisk(sci)`, et `tracker.live_bytes() == 0`.
    3. `test_sb2x2_readonly_inputs_preserved` : exécute `SB2x2+[4]` avec `allow_punch_inputs = false` (mode reprise checkpoint `m = floor(N/2)`), vérifie que le SHA-256 de `a` et `b` est strictement identique avant/après et que le pic disque reste `<= 2,05×` (`+0,25×` PRD §6.2).
  - [ ] Exécuter `make -C engines/cpu test` $\implies$ échec (`mul_ooc_sb_compact` non défini).
  - [ ] Implémenter `mul_ooc_sb_compact` dans `FibTitan/engines/common/toom_ooc.hpp`.
  - [ ] Exécuter `make -C engines/cpu test` (`ASan/UBSan`) $\implies$ `3/3` tests verts, `0` erreur sanitizer.
  - [ ] Commit : `feat(FibTitan): implement M2-C fused SB2x2/SB3x3 compact mode with early diagonal PUNCH_HOLE (T2.4)`.

---

#### `T2.5` — Solveur `SolveOptimalToomChain` Coût Total RAM-Aware (Synchronisation Go `internal/sysinfo/` $\leftrightarrow$ C++20 `toom_ooc.hpp`)

- **Objectif & IDs PRD** : Implémenter et verrouiller l'identité stricte entre le solveur Go (`internal/sysinfo/probe.go`) et son miroir C++20 (`engines/common/toom_ooc.hpp`) minimisant le coût total **`T_GPU + T_NVMe`** sur arités décroissantes `{6, 5, 4, 3, 2}` et racines `SB2`/`SB3` sous les contraintes dures `PeakRAMBytes <= RAMAvail - 6 Gio` (`39 Gio` cache après `VmHWM = 6,0 Gio` GPU-Garner) et `PeakDiskBytes <= physFree - 35 Gio` (`EF-04`, `EF-10`, `EF-11`, `ENF-02`, `ENF-03`, `ENF-04`, `D-01`, `D-02`, `D-05`, `E-15`, `E-16`, `E-17b`, `R-02`).
- **Fichiers** :
  - `Modify`: `FibTitan/internal/sysinfo/probe.go`, `FibTitan/internal/sysinfo/sysinfo_test.go`
  - `Modify`: `FibTitan/engines/common/toom_ooc.hpp`, `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : contrat M0 `ToomPlanRequest` / `ToomPlan` (§1.2 & `T0.6`, `CompactRoot ∈ {0, 2, 3}`), `Next15SmoothLen`, sonde `physFree` (`min(statfs(spillDir), statfs("/mnt/c"))`).
  - `Produces` :
    - Go (`internal/sysinfo/probe.go`) :
      ```go
      type ToomPlanRequest struct {
          OperandLimbs     uint64
          LeafLimbs        uint64
          RAMAvailBytes    uint64
          PhysFreeBytes    uint64
          CompactMode      string  // "auto" | "off" | "sb2" | "sb3"
          CheckpointPolicy string  // "" | "auto" | "half" | "quarter" | "all"
          IsSquare         bool
          GPUGarner        bool
          LeafSecSq        float64 // défaut 0.59 (GPU-Garner) / 0.988 (CPU-CRT)
          LeafSecMul       float64 // défaut 1.05 (GPU-Garner) / 1.515 (CPU-CRT)
          NVMeAggGBs       float64 // défaut 3.0 Go/s soutenu (calibré PoC §3.4)
      }
      type ToomPlan struct {
          CompactRoot       int     // 0 (M2-A), 2 (SB2x2), 3 (SB3x3)
          Chain             []int   // k_0 >= k_1 >= ... dans {6,5,4,3,2}
          RAMMode           string  // "100%_RAM" | "FULL_RAM(L>=1)" | "HALF_RAM(acc_L1+L>=2)" | "FULL_RAM(L>=2)" | "SB2+FULL_RAM(L>=2)" | "SB2+HALF_RAM(acc_L2)" | "SB3+FULL_RAM(L>=2)"
          PeakRAMBytes      uint64
          PeakDiskBytes     uint64
          CheckpointBytes   uint64
          EstimatedLeaves   uint64
          EstimatedRWFactor float64
          EstimatedCostSec  float64
      }
      func SolveOptimalToomChain(req ToomPlanRequest) (ToomPlan, error)
      ```
    - C++20 (`engines/common/toom_ooc.hpp`) : structures miroirs exactes `ToomPlanRequest` et `ToomPlan` (`compact_root ∈ {0, 2, 3}`) + `ToomPlan solve_optimal_toom_chain(const ToomPlanRequest& req);` utilisant les mêmes constantes de marge (`OS_RAM_MARGIN = 6ULL << 30`, `DISK_SAFETY_MARGIN = 35ULL << 30`, `GPU_GARNER_VMHWM = 6ULL << 30`, `CPU_CRT_VMHWM = 15ULL << 30`), la même énumération décroissante (`d <= 4`, `k_0 >= k_1 >= ...`) et les mêmes formules exactes $\kappa_{\text{disk}}$ et $\text{RW}$.
    - Règles exactes de sélection :
      - Contrainte RAM : `ramCache = (RAMAvailBytes > osMargin + vhwm) ? (RAMAvailBytes - osMargin - vhwm) : 0`. Évalue les politiques `100%_RAM`, `FULL_RAM(L>=1)` (`2,00×` `mul` / `1,50×` `sq`), `HALF_RAM(acc_L1+L>=2)` (`2,00 + 1/k_0`), `FULL_RAM(L>=2)` (`2,00 + 2/k_0`), `SB2+FULL_RAM(L>=2)` (`1,75×`), `SB2+HALF_RAM(acc_L2)` (`1,83×`), `SB3+FULL_RAM(L>=2)` (`1,67×`).
      - Surcoût disque checkpointing (`PRD §6.2`) : `half` $\implies$ `+0,00× S(N)` (`M2-A`) ou `+0,25× S(N)` (`SB2x2`) ; `quarter` $\implies$ `+0,50× S(N)` ; `auto` sélectionne `half` s'il tient dans `physFree - 35 Gio`, sinon `quarter` s'il tient, sinon erreur *fail-closed* `ErrInsufficientDiskBudget` (code `4`).
      - Minimise `EstimatedCostSec = T_GPU + T_NVMe` parmi tous les candidats respectant `PeakRAMBytes <= RAMAvail - 6 Gio` ET `PeakDiskBytes <= physFree - 35 Gio`.
- **Étapes TDD** :
  - [ ] Ajouter `TestSolveOptimalToomChainPRDMatrix` dans `internal/sysinfo/sysinfo_test.go` et `test_solve_optimal_toom_chain_matches_go_and_prd` dans `engines/cpu/tests/test_titan_m1_m2.cpp` vérifiant la matrice PRD §3.3 (`RAMTotal = 50,98 Gio`, `B_leaf = 3 << 26` = `1,50 Gio`, `GPUGarner = true`) :
    1. `F(100B)` (`100 %` RAM, `PeakDiskBytes == 0`) ;
    2. `F(250B)` (`[4, 2]`, `FULL_RAM(L>=1)`, `PeakDisk <= 41 Gio`) ;
    3. `F(500B)` (`[5, 3]`, `FULL_RAM(L>=1)`, `PeakDisk <= 82 Gio`) ;
    4. `F(1T)` (`[6, 5]`, `FULL_RAM(L>=1)`, `PeakDisk <= 165 Gio`, Profil A `447 Gio` libres) ;
    5. `F(1,5T)` (`[6, 4, 2]`, `HALF_RAM(acc_L1+L>=2)`, `PeakDisk <= 265 Gio`, Profil A) ;
    6. `F(2T)` (`[6, 5, 2]`, `HALF_RAM(acc_L1+L>=2)`, `PeakDisk <= 355 Gio`, Profil A ; et sous `--compact sb2` $\implies$ `SB2+[6, 5]`, `PeakDisk <= 285 Gio`) ;
    7. `F(2,42T)` sous Profil A (`447 Gio`, `--compact auto`) : bascule automatiquement en `SB2+[6, 6]` (`PeakDisk <= 345 Gio <= 412 Gio`), et sous `--compact off` retourne `ErrInsufficientDiskBudget` (code `4`) ;
    8. `F(4T)` sous Profil B (`1 000 Gio` libres) : sélectionne `[6, 5, 4]` (et non `[6, 6, 3]`, prouvant la non-régression coût total PRD §4.4) ;
    9. Sensibilité `GPUGarner = false` (`VmHWM = 15 Gio`) : `F(1T)` reste `FULL_RAM(L>=1)` (`RAM_tot <= 45 Gio`) tandis que `F(2T)` bascule en `FULL_RAM(L>=2)` (PRD §3.3 Note).
  - [ ] Exécuter `go test -race ./internal/sysinfo` et `make -C engines/cpu test` $\implies$ échec sur les nouvelles assertions coût total / `SB2` / checkpoint.
  - [ ] Implémenter la version complète synchronisée dans `internal/sysinfo/probe.go` et `engines/common/toom_ooc.hpp`.
  - [ ] Exécuter `go test -race -covermode=atomic ./internal/sysinfo` et `make -C engines/cpu test` $\implies$ `100 %` vert, concordance exacte Go $\leftrightarrow$ C++20 sur les 9 paliers.
  - [ ] Commit : `feat(FibTitan): synchronize total-cost RAM-aware SolveOptimalToomChain between Go and C++20 (T2.5)`.

---

#### `T2.6` — Accélération Matérielle `SHA-NI` dans `engines/common/sha256_sci61.hpp` (`E-24`)

- **Objectif & IDs PRD** : Éliminer le goulet scalaire SHA-256 mesuré à `405,2 MiB/s` (`0,42 Go/s`, `6,9 min` à `2T`, `13,8 min` à `4T`) en ajoutant un chemin rapide matériel **`SHA-NI`** (`~2,0–2,5 Go/s`, `0` dépendance externe) à sélection dynamique `__builtin_cpu_supports("sha")` et repli scalaire strictement identique bit-à-bit (`ENF-02`, `ENF-06`, `ENF-11`, `E-24`).
- **Fichiers** :
  - `Modify`: `FibTitan/engines/common/sha256_sci61.hpp`
  - `Modify`: `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : `titan::common::Sha256` créé en M1 (`engines/common/sha256_sci61.hpp`, méthode interne `compress_blocks`).
  - `Produces` dans `titan::common::Sha256` :
    - `static bool shani_supported() noexcept;` *(détecte une seule fois via `__builtin_cpu_supports("sha") && __builtin_cpu_supports("ssse3") && __builtin_cpu_supports("sse4.1")` sous `#if defined(__x86_64__) && (defined(__GNUC__) || defined(__clang__))`, retourne `false` sur toute autre architecture)*
    - `static void set_force_scalar_for_test(bool force) noexcept;` *(permet de tester et couvrir les deux chemins dans le même binaire `-march=x86-64-v3`, `ENF-11`)*
    - `[[gnu::target("sha,ssse3,sse4.1")]] static void compress_blocks_shani(uint32_t state[8], const uint8_t* data, size_t num_blocks) noexcept;` *(intrinsèques `<immintrin.h>` : `_mm_sha256rnds2_epu32`, `_mm_sha256msg1_epu32`, `_mm_sha256msg2_epu32`, endianness swap `_mm_shuffle_epi8`, `64` rondes exactes en 16 groupes de 4, zéro allocation)*
    - `static void compress_blocks_scalar(uint32_t state[8], const uint8_t* data, size_t num_blocks) noexcept;`
- **Étapes TDD** :
  - [ ] Ajouter dans `engines/cpu/tests/test_titan_m1_m2.cpp` :
    1. `test_sha256_shani_scalar_parity_and_vectors` : vérifie les vecteurs NIST FIPS 180-4 (`""` = `e3b0c442...`, `"abc"` = `ba7816bf...`, `"abcdbcde..."`, `1 000 000 × 'a'` = `cdc76e5c...`), des buffers de tailles `0..4 099` octets découpés aléatoirement en appels `update()`, et les `7/7` condensats étalons `"FIBC"` v1 (`F(0)..F(94)` + `F(1M)` = `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`) en mode `SHA-NI` ET en mode `set_force_scalar_for_test(true)` : `0` bit de différence.
    2. `test_sha256_shani_throughput_sanity` *(activé en build `-O3` non-sanitizer, `bench-shani`)* : hache `256 Mio` en mémoire sur CPU supportant `SHA-NI` et vérifie débit `>= 1,80 Go/s` (cible `2,0–2,5 Go/s` sur Core Ultra 9 275HX, `>= 4×` vs scalaire `0,42 Go/s`).
  - [ ] Exécuter `make -C engines/cpu test` $\implies$ échec (`shani_supported` non défini).
  - [ ] Implémenter `compress_blocks_shani` et le dispatch dynamique dans `FibTitan/engines/common/sha256_sci61.hpp` (compilation `-march=x86-64-v3` intacte sans exiger `-msha` global, empêchant tout `SIGILL` sur CPU sans `SHA-NI`).
  - [ ] Exécuter `make -C engines/cpu test` (`ASan/UBSan`) et `make -C engines/cpu bench-shani` (`-O3`) $\implies$ parité bit-à-bit `100 %`, débit `>= 1,80 Go/s`, `0` avertissement `-Wall -Wextra -Werror`.
  - [ ] Commit : `perf(FibTitan): add runtime-dispatched SHA-NI acceleration to Sha256 with bit-exact scalar fallback (T2.6)`.

---

#### `T2.7` — Checkpointing Atomique `fibtitan-ckpt-v1`, Reprise *Fail-Closed* `--resume` & Auto-Purge `D-08`

- **Objectif & IDs PRD** : Implémenter le checkpointing opt-in résilient aux pannes/timeouts sur les frontières de doublement (`m = floor(N/2)` ou `floor(N/4)`), la reprise *fail-closed* $O(1)$ RAM (`ExitVerifyFail = 3` sur toute corruption ou lien symbolique) et l'**auto-purge intégrale des trames dès la réussite complète** (`0 o` résiduel sauf `--keep-checkpoints`) (`EF-01`, `EF-11`, `EF-13`, `ENF-09`, `D-03`, `D-08`, `R-03`).
- **Fichiers** :
  - `Modify`: `FibTitan/engines/common/takahashi_titan.hpp`, `FibTitan/engines/cpu/src/main.cpp`, `FibTitan/engines/cuda/src/main.cu`
  - `Modify`: `FibTitan/internal/cli/parse.go`, `FibTitan/internal/cli/run.go`, `FibTitan/internal/protocol/protocol.go`
  - `Modify`: `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`, `FibTitan/internal/cli/cli_test.go`, `FibTitan/internal/protocol/protocol_test.go`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : codec `"FIBC"` v1 (`internal/fibc`), oracle `FastDoublingModUint64` & Ed25519 (`internal/oracle`), `IsUnsafeSpillPath` (`internal/sysinfo`), `Sha256` `SHA-NI` (`T2.6`), `SlabFile` (`T2.1`).
  - `Produces` :
    - **Format sur disque `fibtitan-ckpt-v1` (PRD §6.2)** dans `--checkpoint-dir` (`0700`, fichiers `0600`, ouverture `O_NOFOLLOW` + contrôle `lstat` anti-lien symbolique `CKP-BE-03`, verrou exclusif `.fibtitan.lock` via `flock(LOCK_EX | LOCK_NB)`) :
      - `state_a.fibc`, `state_b.fibc` (trames `"FIBC"` v1 canoniques)
      - `checkpoint.json` (`< 2 Kio`) :
        ```json
        {
          "checkpoint_version": "fibtitan-ckpt-v1",
          "target_n": 1000000,
          "step_m": 500000,
          "bit_index": 1,
          "state_repr": "pair_F_Fp1",
          "state_a_sha256": "<64 hex>",
          "state_b_sha256": "<64 hex>",
          "parent_cassini_ok": true,
          "state_a_mod_m1": 0,
          "state_a_mod_m2": 0,
          "state_b_mod_m1": 0,
          "state_b_mod_m2": 0,
          "manifest_sha256": "<64 hex SHA-256 de FIBTITAN-CKPT-V1>",
          "ed25519_pubkey": "<optionnel 64 hex>",
          "ed25519_sig": "<optionnel 128 hex>"
        }
        ```
      - Transcript normatif `manifest_sha256` : `SHA256("FIBTITAN-CKPT-V1" || LE64(target_n) || LE64(step_m) || LE64(bit_index) || writeStr(state_repr) || writeStr(state_a_sha256) || writeStr(state_b_sha256) || u8(parent_cassini_ok) || LE64(state_a_mod_m1) || LE64(state_a_mod_m2) || LE64(state_b_mod_m1) || LE64(state_b_mod_m2))`.
      - **Signature Ed25519 optionnelle du checkpoint (`SEC-CERT-03`, `D-03`)** : lorsque `--sign-key <path>` (`0600`) est fourni lors d'un calcul avec `--checkpoint-dir`, l'orchestrateur Go signe atomiquement `checkpoint.json` (remplissant `ed25519_pubkey` [64 hex] et `ed25519_sig` [128 hex]) sur le **domaine cryptographique distinct** :
        `Ed25519.Sign(priv, "FIBTITAN-CKPT-SIG-V1" || pubkey_32B || manifest_sha256_32B)`
        *(strictement séparé de `"FIBTITAN-SIG-V1"` de `TitanCert v1.1` afin d'interdire toute confusion cross-domaine)*.
    - **Séquence d'écriture atomique** : `state_a.fibc.tmp` + `fsync` $\to$ `state_b.fibc.tmp` + `fsync` $\to$ `rename` des deux `.fibc` $\to$ `checkpoint.json.tmp` (incluant signature Ed25519 si `--sign-key` actif) + `fsync` $\to$ `rename` $\to$ `fsync(dirfd)`.
    - **Validation *fail-closed* $O(1)$ RAM à `--resume <dir>`** (dans Go `internal/cli/run.go` avant le lancement du worker ET vérifiée côté C++20 `takahashi_titan.hpp` à l'ouverture `O_NOFOLLOW`) :
      - Rejette (`ExitVerifyFail = 3`) tout lien symbolique sur le dossier ou les 3 fichiers, toute version `!= "fibtitan-ckpt-v1"`, `target_n != N`, `step_m` incohérent avec `N >> bit_index`, `state_repr ∉ {"pair_F_Fp1", "pair_F_Fm1", "pair_F_L"}`, `manifest_sha256` invalide, **toute paire Ed25519 partielle** (`ed25519_pubkey` sans `ed25519_sig` ou réciproquement), toute signature invalide sous `"FIBTITAN-CKPT-SIG-V1"` (y compris signature cross-domaine forgée avec `"FIBTITAN-SIG-V1"`), ou absence de signature lorsque `--verify-pubkey` est exigé, trame `.fibc` tronquée/malformée, `sha256` non concordant, `parent_cassini_ok != true` mod $M_1 = 2^{63} - 25$ (`0x7fffffffffffffe7ULL`), ou résidu `state_{a,b} mod (M1, M2)` ($M_2 = 2^{62} - 57 = \texttt{0x3fffffffffffffc7ULL}$) différent de `FastDoublingModUint64(step_m / step_m+1, M1/M2)`.
    - **Politique de purge `D-08`** :
      - `purge_checkpoint_dir(dir)` : `PUNCH_HOLE` (`4–16 Mio`) + `unlink` de `state_a.fibc`, `state_b.fibc`, `checkpoint.json`, `.fibtitan.lock` + tout `*.tmp` résiduel + `fsync(dirfd)`.
      - Appelée automatiquement après succès complet si `!keep_checkpoints` (défaut strict `false`).
      - Sur erreur / `--timeout` / `SIGINT`/`SIGTERM` : seuls les `*.tmp` et `.fibtitan.lock` sont supprimés ; le dernier checkpoint commis reste utilisable pour `--resume`, puis est intégralement purgé à l'issue réussie de `--resume`.
- **Étapes TDD** :
  - [ ] Ajouter dans `engines/cpu/tests/test_titan_m1_m2.cpp` et `internal/cli/cli_test.go` :
    1. `test_checkpoint_write_interrupt_resume_and_autopurge` (`D-08`, `EF-13`) : exécute `F(1M)` (`--leaf-limbs 64`, `--checkpoint-dir <dir>`, `--checkpoint-policy half`, plus variante signée `--sign-key <key>` + `--resume --verify-pubkey <pub>`) avec un hook d'interruption de test déclenché immédiatement après le commit atomique à `m = 500 000` ; vérifie présence exacte de `state_a.fibc`, `state_b.fibc`, `checkpoint.json` (avec `ed25519_pubkey`/`ed25519_sig` valides sous `"FIBTITAN-CKPT-SIG-V1"` dans la variante signée) et `0` fichier `.tmp` ; relance avec `--resume <dir>` ; vérifie : (a) `fibc_sha256 == 465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`, (b) `--checkpoint-dir` **strictement vide (`0 o` résiduel)**, (c) `--spill-dir` **strictement vide (`0 o` résiduel)**.
    2. `test_checkpoint_keep_checkpoints_optin` : exécute le même flux avec `--keep-checkpoints`, vérifie que `state_a.fibc`, `state_b.fibc` et `checkpoint.json` sont conservés (`0` `.tmp`, `0` `.fibtitan.lock`).
    3. `test_checkpoint_policies_quarter_all_and_lock` : vérifie `--checkpoint-policy quarter` (`step_m == 250 000`), `--checkpoint-policy all` (remplacement atomique `250 000 -> 500 000`), et le rejet immédiat (`ExitRuntimeIO = 4`) d'une deuxième instance concurrente quand `.fibtitan.lock` est détenu.
    4. `test_checkpoint_resume_rejects_corrupt_and_symlink` : vérifie `ExitVerifyFail = 3` pour 7 mutations indépendantes : (a) `1` bit inversé dans `state_a.fibc`, (b) `manifest_sha256` falsifié, (c) `target_n` différent (`1 000 001`), (d) `state_a.fibc` remplacé par un lien symbolique (`O_NOFOLLOW`), (e) résidu `state_a_mod_m1` falsifié, (f) paire Ed25519 partielle (`ed25519_pubkey` seul sans `ed25519_sig`, et réciproquement), (g) signature cross-domaine forgée avec `"FIBTITAN-SIG-V1"` au lieu de `"FIBTITAN-CKPT-SIG-V1"` (ou absence de signature alors que `--verify-pubkey` est fourni).
    5. `test_checkpoint_unsafe_dir_rejected` (`EF-11`) : vérifie `ExitRuntimeIO = 4` sur `--checkpoint-dir /mnt/g/ckpt` (`IsUnsafeSpillPath`).
  - [ ] Exécuter `make -C engines/cpu test` et `go test -race ./internal/cli ./internal/protocol` $\implies$ échec (checkpointing non câblé).
  - [ ] Implémenter `fibtitan-ckpt-v1`, la validation *fail-closed* $O(1)$ RAM et l'auto-purge `D-08` dans `takahashi_titan.hpp`, `main.cpp`, `main.cu`, `internal/cli/{parse,run}.go` et `internal/protocol/protocol.go`.
  - [ ] Exécuter `make -C engines/cpu test` (`ASan/UBSan`) et `go test -race ./internal/cli ./internal/protocol` $\implies$ `5/5` suites vertes, `0 o` résiduel prouvé.
  - [ ] Commit : `feat(FibTitan): implement atomic fibtitan-ckpt-v1 checkpointing, fail-closed --resume and D-08 auto-purge (T2.7)`.

---

#### `T2.8` — Intégration OOC Complète dans `takahashi_titan.hpp`, Workers CPU/CUDA & E2E Go IPC `v4`

- **Objectif & IDs PRD** : Relier toutes les briques M2 (`SlabFile`, `M2-A`, `M2-C`, `SolveOptimalToomChain`, `SHA-NI`, `fibtitan-ckpt-v1`) dans `takahashi_titan.hpp`, `fibtitan-cpu`, `fibtitan-cuda` et l'orchestrateur Go `v4`, et prouver la parité bit-à-bit `inproc == cpu (R3) == cuda (R3)` ainsi que la purge `D-08` sur tous les chemins de sortie (succès, erreur, `--timeout`, `SIGTERM`) (`EF-01`, `EF-02`, `EF-09`, `EF-10`, `EF-12`, `ENF-04`, `ENF-09`, `D-07`, `D-08`).
- **Fichiers** :
  - `Modify`: `FibTitan/engines/common/takahashi_titan.hpp`, `FibTitan/engines/cpu/src/main.cpp`, `FibTitan/engines/cuda/src/main.cu`
  - `Modify`: `FibTitan/internal/cli/parse.go`, `FibTitan/internal/cli/run.go`, `FibTitan/internal/protocol/protocol.go`, `FibTitan/internal/cli/cli_test.go`, `FibTitan/internal/protocol/protocol_test.go`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : `SlabFile`/`SlabBigInt` (`T2.1`), `mul_ooc_toom` (`T2.3`), `mul_ooc_sb_compact` (`T2.4`), `solve_optimal_toom_chain` (`T2.5`), `Sha256` `SHA-NI` (`T2.6`), checkpointing (`T2.7`), `CudaLeafEngine::make_hook()`, `run_worker_stdio_v4` (`T1.5`), `cuda_worker_host.hpp` / `ICudaRuntimeOps` / `run_cuda_worker_stdio_v4` (`T1.7`).
  - `Produces` :
    - Dans `takahashi_titan.hpp` :
      - **Compatibilité M1 $\to$ M2 préservée** : la migration de `takahashi_titan.hpp` depuis le crochet RAM M1 (`OocMulHook` sur `std::vector<uint64_t>` en `T1.4`) vers `SlabBigInt` + `mul_ooc_toom`/`mul_ooc_sb_compact` **préserve intégralement la signature `run_worker_stdio_v4` (`T1.5`)** ainsi que la compatibilité complète avec **`engines/cuda/include/cuda_worker_host.hpp`, `ICudaRuntimeOps` et `run_cuda_worker_stdio_v4` (`T1.7`)**, garantissant que `make -C engines/cuda coverage-host` demeure vert (`> 90,0 %`).
      - Boucle intérieure Takahashi-GMP 2-carrés `V3` (`A = F(m)^2`, `B = F(m+1)^2`, `F(2m+1) = B + A`, forme non signée sans emprunt pour `F(2m)`) opérant sur `SlabBigInt` avec bascule automatique sur `SlabFile` dès que `size_limbs > ram_threshold_limbs` et délégation à `mul_ooc_toom` / `mul_ooc_sb_compact`.
      - Pas final unifié de Lucas $L(k) = 2F(k+1) - F(k)$ : exécute le produit final via `FinalStreamSink` fusionné (`div_exact_odd_mag` + `punch_consumed_prefix` + `.fibc.tmp` si `--format bin` + `SHA-NI` + `MerkleTreeBuilder` + `(M1, M2)` + `low_limbs`/`top_limbs`).
      - Phase post-défi `evaluate_challenge_residues_and_release` : réduit `F(N)` contre `primes[0..K-1]` (`16..32`) en une passe `LSW -> MSW` tout en appelant `punch_consumed_prefix` (`4–16 Mio`) puis `.clear()` (`unlink`) en `sci`/`none` (ou relecture `.fibc.tmp` en `bin`), puis vérifie `tracker.live_bytes() == 0` avant émission de `DONE{items_completed, peak_disk_bytes, ram_peak_bytes}` (`ram_peak_bytes` lu depuis `/proc/self/status` `VmHWM`).
      - Émission télémétrie `PROGRESS` respectant exactement le format M0/M3 `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` sur `stderr` (hors `-q`) et message JSONL `PROGRESS`.
    - Dans `engines/cpu/src/main.cpp` et `engines/cuda/src/main.cu` : installation via `sigaction` (`SA_RESETHAND`) d'un handler `SIGINT`/`SIGTERM` appelant `SlabDiskTracker::emergency_cleanup_signal_safe()` puis `_exit(128 + sig)` ; respect strict du DAG Go `10/11/4` (aucun nouvel import côté Go).
    - Dans `internal/cli/parse.go` : mise à jour de `internal/cli.Version` vers **`"0.2.0-m2"`** à la clôture du jalon M2 (aligné `PRD.md` §7.2 : `0.1.0-m0` $\to$ `0.1.0-m1` $\to$ `0.2.0-m2`).
- **Étapes TDD** :
  - [ ] Ajouter dans `internal/cli/cli_test.go` et `internal/protocol/protocol_test.go` les tests E2E déterministes (exécutés dès présence de `build/fibtitan-cpu`, et `build/fibtitan-cuda` si GPU disponible) :
    1. `TestE2E_OOC_Parity_7of7_NominalAndCompact` : exécute `fibtitan calc <N> --engine cpu --leaf-limbs 64 --spill-dir <tmp>` pour les `7/7` vecteurs étalons (`0, 1, 2, 10, 93, 94, 1M`) avec `--compact off`, `--compact sb2`, `--compact sb3`, en `--format sci` ET en `--format bin -o <out.fibc> --merkle-chunk 1M` ; vérifie `fibc_sha256` exact (`F(1M) == 465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`), `fibtitan verify <out.fibc> --challenge-primes 32` = `"VERIFIED_END_TO_END"`, `disk_released == true`, **`0 o` résiduel dans `--spill-dir`** (`D-08`) et `fibtitan version` == `"0.2.0-m2"`.
    2. `TestE2E_OOC_CPU_CUDA_Parity_R3` *(si `fibtitan-cuda` + GPU présents, sinon `t.Skip` documenté `PROTO-02`)* : compare `fibtitan calc 1M --engine cpu --leaf-limbs 64` vs `--engine cuda --leaf-limbs 64` (modes `auto` et `sb2`), vérifie SHA-256 et `TitanCert v1.1` identiques, `0 o` résiduel.
    3. `TestE2E_OOC_ListDAG_ZeroResidual` : exécute `fibtitan list 10,93,94,100K,100_005,300K --engine cpu --leaf-limbs 64 --spill-dir <tmp> --json` et vérifie l'ordre exact, les `6` condensats et `0 o` résiduel dans `<tmp>`.
    4. `TestE2E_OOC_TimeoutAndSignal_Exit5_ZeroResidual` (`D-07`, `D-08`, `ENF-09`) : lance un calcul $\mathcal{R}_3$ sous `--timeout 10ms` (et un second interrompu par `SIGTERM`), vérifie code de sortie **`5` (`ARC-07`)**, absence de processus worker survivant et **`0 o` résiduel** dans `--spill-dir` (aucun `.fibtitan_slab_*` ni `.fibc.tmp`).
  - [ ] Exécuter `go test -race ./internal/cli ./internal/protocol` $\implies$ échec avant câblage complet M2.
  - [ ] Compléter l'intégration dans `takahashi_titan.hpp`, `engines/cpu/src/main.cpp`, `engines/cuda/src/main.cu`, `internal/cli/run.go` et `internal/protocol/protocol.go`.
  - [ ] Compiler `make build-go build-cpu` (et `make build-cuda` sur hôte CUDA) puis exécuter `go test -race -shuffle=on ./internal/... ./contracts/...` $\implies$ `100 %` vert, `TestArchitectureLayering` (`10/11/4`) toujours vert, `0 o` résiduel.
  - [ ] Commit : `feat(FibTitan): wire R3 Out-of-Core engine end-to-end across C++20/CUDA workers and Go IPC v4 (T2.8)`.

---

#### `T2.9` — Porte Couverture Bloquante `> 90,0 %` C++20 & Code Hôte CUDA + `100 %` Kernels `compute-sanitizer` + Purge Profils (`ENF-11`, `D-10`, `D-08`)

- **Objectif & IDs PRD** : Verrouiller mécaniquement la porte qualité de couverture de tests strictement **`> 90,0 %`** sur l'ensemble du code C++20 (`engines/common/` + `engines/cpu/`) et du code hôte CUDA (`engines/cuda/`), plus **`100 %` des chemins de kernels device** sous `compute-sanitizer`, avec purge garantie de tous les artefacts de couverture (`*.gcda`, `*.gcno`, `*.gcov`, `coverage.out`) et vérification anti-faux-positif (`PROTO-04`, `ENF-10`, `ENF-11`, `D-08`, `D-10`).
- **Fichiers** :
  - `Modify`: `FibTitan/engines/cpu/Makefile`, `FibTitan/engines/cuda/Makefile`, `FibTitan/engines/cpu/tests/test_titan_m1_m2.cpp`, `FibTitan/scripts/check.sh`
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : suite `test_titan_m1_m2.cpp` (`T2.1`–`T2.8`), `scripts/check.sh` (M0), `engines/cuda/Makefile` (M1).
  - `Produces` :
    - Cible `make -C engines/cpu coverage` :
      1. Compile un binaire dédié dans un dossier éphémère (`mktemp -d`, nettoyé par `trap EXIT` en cas de succès OU d'échec, `D-08`) avec `-std=c++20 -O0 -g --coverage -Wall -Wextra -Werror` incluant `engines/common/*.hpp` et `engines/cpu/src/main.cpp` (via test d'intégration compilé avec le parseur/boucle `main.cpp` sans exclusion artificielle de fichier métier, `ENF-10`).
      2. Exécute tous les cas couvrant chaque branche M1+M2 : `primes_3p64`, `garner_192`, `parallel_pool`, `ntt_15smooth_3p64` (`r0 ∈ {1,3,5,15}`), `sha256_sci61` (**les deux voies `SHA-NI` natif ET `Sha256::set_force_scalar_for_test(true)` sur l'hôte cible `Core Ultra 9 275HX` pour couvrir `> 90,0 %` sans aucune exclusion artificielle `ENF-10`/`ENF-11`** ; sur un CPU dépourvu de `SHA-NI`, seule la voie scalaire s'exécute et la voie `SHA-NI` est consignée `NON EXÉCUTÉ — prérequis : SHA-NI` selon `PROTO-02` + `sci61` + Merkle), `slab_file` (`io_uring` + repli bufferisé + `O_DIRECT` `EINVAL` + `PUNCH_HOLE` + `tracker == nullptr` + erreurs E/S), `toom_ooc` (`Toom-2..6` $D_k$, `SB2x2`, `SB3x3`, `SolveOptimalToomChain`, `div_exact_odd_mag`, assertions `E-22`), `takahashi_titan` (2-carrés `V3`, Lucas 1-produit, checkpointing, `--resume`, auto-purge, chemins d'erreur) et protocole IPC JSONL `v4` (`engines/cpu/src/main.cpp`).
      3. Calcule le pourcentage de lignes exécutées via `gcovr` (si présent) ou `gcov` + `awk` déterministe (zéro dépendance externe) sur **tous** les fichiers métier `engines/common/*.hpp` et `engines/cpu/src/*.cpp` (excluant uniquement le harnais `tests/` et les en-têtes système `/usr/include`).
      4. Applique le test strict **`awk -v pct="$PCT" 'BEGIN { exit !(pct > 90.0) }'`** : **`90.0%` exactement échoue (`exit 1`)**, seul `> 90.0%` passe.
      5. Purge inconditionnellement tous les `*.gcda`, `*.gcno`, `*.gcov` et vérifie `find engines/cpu engines/common -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov'` vide (`D-08`).
    - Cible `make -C engines/cuda coverage-host` :
      1. Instrumente le code hôte C++ de `engines/cuda/` (`CudaLeafEngine`, `cuda_worker_host.hpp`/`ICudaRuntimeOps`, gestion du pool `cudaHostAllocPortable`, orchestration 3-streams, boucle `main.cu`, chemins d'erreur/repli) avec `--coverage` (`gcov`/`llvm-cov`) dans un répertoire temporaire `trap EXIT`, impose strictement **`pct > 90.0`** et purge tous les `.gcda`/`.gcno`/`.gcov` (`D-08`).
      2. Cible `make -C engines/cuda test-sanitizer` : exécute les **3 outils `compute-sanitizer`** alignés sur M1 `T1.7` (`compute-sanitizer --tool memcheck --error-exitcode=1`, `compute-sanitizer --tool racecheck --error-exitcode=1`, `compute-sanitizer --tool initcheck --error-exitcode=1`) sur un scénario exerçant **`100 %` des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1, 3, 5, 15\}$, `SQ` et `MUL`, Bailey 4-Step SMEM `L <= 256`, `gpu_garner_carry`, et invocation en feuille OOC `--leaf-limbs 64`).
    - Extension `scripts/check.sh` :
      1. Vérifie Go `> 90,0 %` global et `>= 95,0 %` `internal/fibc` & `internal/oracle` (`-covermode=atomic -coverprofile <tmp>`).
      2. Si `engines/cpu/Makefile` existe, exécute `make -C engines/cpu test` (`ASan/UBSan`) ET `make -C engines/cpu coverage` (`> 90,0 %` lignes).
      3. Si `nvcc` et un GPU CUDA sont présents, exécute `make -C engines/cuda coverage-host test-sanitizer` ; sinon affiche explicitement **`CUDA: SKIPPED (prerequis: nvcc/GPU)`** dans le résumé final (`HYG-03`, `PRE-13`, `PROTO-02`, aligné M1 `T1.11`).
      4. `trap EXIT` garantit `0` fichier `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` résiduel dans l'arbre (`D-08`).
- **Étapes TDD** :
  - [ ] Écrire un test de validation de porte (`PROTO-04`) vérifiant que l'expression `awk -v pct="$PCT" 'BEGIN { exit !(pct > 90.0) }'` retourne `1` pour `pct=90.0` et `pct=89.99`, et `0` pour `pct=90.01`, et vérifier qu'avant l'ajout de la cible, `make -C engines/cpu coverage` échoue (cible inexistante ou couverture insuffisante sur les branches M2).
  - [ ] Implémenter les cibles `coverage` (`engines/cpu/Makefile`), `coverage-host` + `test-sanitizer` (`engines/cuda/Makefile`), l'invocation dans `scripts/check.sh` et compléter les cas de branches d'erreur dans `test_titan_m1_m2.cpp` si une branche reste sous `90,1 %`.
  - [ ] Exécuter `./scripts/check.sh`, `make -C engines/cpu coverage`, et (sur hôte CUDA) `make -C engines/cuda coverage-host test-sanitizer`.
  - [ ] Vérifier `git status --porcelain --ignored` : `0` fichier `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` présent (`D-08`).
  - [ ] Commit : `test(FibTitan): enforce >90.0% C++20 and CUDA host coverage gates with compute-sanitizer and D-08 purge (T2.9)`.

---

#### `T2.10` — `FibTitan/README.md` & Protocole de Campagne Locale Profil A / Profil B (`E-04`, `D-01`, `D-05`, `D-08`)

- **Objectif & IDs PRD** : Rédiger le guide opérateur concis `FibTitan/README.md` et exécuter/consigner le protocole normatif de campagne locale `0 CU` Profil A (`C:` `~412 Gio`) — incluant la mesure `VHDX_Phys` et sa restitution post-calcul à `F(1T)` fermant **`E-04`** — ainsi que la procédure Profil B (`>= 1 To` `0 CU`) (`EF-01`, `EF-03`, `EF-05`, `EF-11`, `ENF-02`, `ENF-03`, `ENF-09`, `ENF-10`, `D-01`, `D-05`, `D-08`, `E-04`, `R-01`, `R-03`, `R-04`, `R-05`).
- **Fichiers** :
  - `Create`: `FibTitan/README.md`
  - `Test`: `FibTitan/internal/invariants_test.go` (`MarkdownLinksValid`, `EncodingAndLF`)
- **Interfaces (`Consumes` / `Produces`)** :
  - `Consumes` : CLI `fibtitan` complète (`M0`–`M2`), `docs/adr/0001-architecture-fibtitan.md`, `PRD.md` v2.2.
  - `Produces` : `FibTitan/README.md` (français canadien, UTF-8 sans BOM + LF strict, zéro lien Markdown brisé `PRE-16`) contenant :
    1. Présentation boîte noire (`5e` moteur autonome, `0 CU` local, `0` dépendance, DAG `10/11/4`, `TitanCert v1.1`).
    2. Règle **`D-08` (zéro empreinte disque persistante par défaut)** : `--format sci` conserve `<= 4 Kio` (statistiques + `.cert.json`) et libère `100 %` du disque temporaire (`--spill-dir` et `--checkpoint-dir` auto-purgés) ; `.fibc` (`--format bin -o`) et `--keep-checkpoints` sont opt-in.
    3. Double profil disque (Profil A `C:` `~412 Gio` vs Profil B SSD `>= 1 To` `0 CU` / VM GPU dédiée `>= 1 To`) et prérequis WSL2 (`ext4` natif hors `/mnt/c`, `wsl --manage <distro> --set-sparse true`, `go >= 1.26`, `g++ 13+`, `nvcc 13.0+` `sm_120`).
    4. Commandes rapides (compilation, `./scripts/check.sh`, `.\scripts\check.ps1`, `make -C engines/cpu coverage`, `make -C engines/cuda coverage-host`, validation OOC `--leaf-limbs 64`, `calc`, `list`, `plan`, `verify`, `doctor`, `--resume`).
    5. **Protocole exécutable de campagne locale Profil A (`C:` `~412 Gio`, `0 CU`)** :
       - **Étape 0 — Pré-vol & garde TBW (`R-04`)** : vérifier fermeture `E-15`/`E-16` (interdiction de lancer `>= 1T` avant `M2` vert), exécuter `./build/fibtitan doctor --json` (`local_cu_cost == 0`, `wsl_mnt_c_free_bytes >= 447 Gio`, `disk_usable_bytes >= 412 Gio`, `disk_profile == "A"`), relever sous PowerShell `(Get-PSDrive C).Free`, `fsutil sparse queryflag <ext4.vhdx>` (`SparseFile` actif) et `(Get-Item <ext4.vhdx>).Length` / taille allouée sur disque (`VHDX_Phys_avant`), plus compteur SMART `Data Units Written` (`R-04`).
       - **Étape 1 — `F(250B)`** : `./build/fibtitan calc 250B --engine cuda --spill-dir /var/tmp/fibtitan_spill --punch-hole --cert-out ~/fibtitan_certs/fib_250B.cert.json --timeout 60m --json` $\implies$ cible **`<= 4 min`**, `peak_disk_bytes <= 45 Gio`, `test -z "$(ls -A /var/tmp/fibtitan_spill)"` (`0 o` résiduel).
       - **Étape 2 — `F(500B)` (calibrage débit `io_uring` `R-03`)** : même commande pour `500B` $\implies$ cible **`<= 9 min`**, `peak_disk_bytes <= 85 Gio`, vérifier débit NVMe soutenu effectif `>= 3,0 Go/s` avant d'engager `1T..2T`, `0 o` résiduel.
       - **Étape 3 — `F(1T)` (jalon garanti `<= 60 min` & fermeture `E-04`)** : `./build/fibtitan calc 1T --engine cuda --spill-dir /var/tmp/fibtitan_spill --punch-hole --checkpoint-dir ~/fibtitan_ckpt --cert-out ~/fibtitan_certs/fib_1T.cert.json --timeout 60m --json` $\implies$ cible **`<= 35 min <= 60 min`**, `peak_disk_bytes <= 165 Gio`, mesurer `VHDX_Phys_pic` pendant le calcul puis `VHDX_Phys_apres` (`t + 5 s` post-sortie) prouvant restitution `>= 90 %` via `ext4 discard`/UNMAP (`R-01`, `E-04`), vérifier `test -z "$(ls -A /var/tmp/fibtitan_spill)" && test -z "$(ls -A ~/fibtitan_ckpt)"` (`0 o` résiduel `D-08`) et `stat -c%s ~/fibtitan_certs/fib_1T.cert.json <= 4096`.
       - **Étape 4 — `F(1,5T)` & `F(2T)` (`<= 60 min` sous `io_uring` + GPU-Garner)** : même commande avec `--timeout 60m` $\implies$ `F(1,5T)` `<= 60 min` (`peak <= 268 Gio`), `F(2T)` `<= 60 min` (`peak <= 355 Gio`), `0 o` résiduel dans `--spill-dir` et `--checkpoint-dir`.
       - **Étape 5 — `F(2,42T)` Mode Compact `SB2x2`** : `./build/fibtitan calc 2420B --engine cuda --compact sb2 --format sci -p 34 --challenge-primes 32 --spill-dir /var/tmp/fibtitan_spill --punch-hole --checkpoint-dir ~/fibtitan_ckpt --cert-out ~/fibtitan_certs/fib_2_42T.cert.json --json` $\implies$ `peak <= 350 Gio` (sans ckpt) / `<= 395 Gio` (avec ckpt `m = floor(N/2)` auto-purgé après succès), `0 o` résiduel.
       - **Étape 6 — Validation `.fibc` opt-in bout-en-bout (`EF-03`, `D-05`)** : `./build/fibtitan calc 1T --engine cuda --format bin -o /var/tmp/fibtitan_spill/fib_1T.fibc --spill-dir /var/tmp/fibtitan_spill --punch-hole --merkle-chunk 16M --cert-out ~/fibtitan_certs/fib_1T_bin.cert.json --timeout 60m --json` suivi de `./build/fibtitan verify /var/tmp/fibtitan_spill/fib_1T.fibc --challenge-primes 32 --json` (`status == "VERIFIED_END_TO_END"`, `merkle_verified == true`), puis suppression manuelle du `.fibc` opt-in après preuve.
       - **Étape 7 — Procédure Profil B (`>= 1 To` `0 CU` local)** : montage ext4 sur SSD dédié (`>= 1 To`), exécution documentée de `F(3,21T)` (`605,3 Gio`), `F(4T)` (`592,7 Gio` `SB2x2` / `754,3 Gio` `[6,5,4]`) et `F(4,39T)` (`827,9 Gio` `[6,5,4]`) avec `--checkpoint-dir` auto-purgé après succès (`D-08`) et suivi SMART TBW (`R-04`).
- **Étapes TDD** :
  - [ ] Avant rédaction, exécuter un test vérifiant que `FibTitan/README.md` est absent (ou non encore référencé par les contrôles de liens) et noter les cibles de liens relatives exactes (`PRD.md`, `docs/adr/0001-architecture-fibtitan.md`, `../README.md`, `../AuditCriteria.md`).
  - [ ] Rédiger `FibTitan/README.md` (UTF-8 sans BOM + LF strict, zéro lien cassé, chiffres strictement alignés sur `PRD.md` v2.2 §2.2, §3.3 et §8.4).
  - [ ] Exécuter `go test -race ./internal -run TestRepoInvariants` (`MarkdownLinksValid`, `EncodingAndLF`) et les commandes pré-vol documentées (`./build/fibtitan version` == `"0.2.0-m2"`, `./build/fibtitan plan 1T --engine cuda --json`, `./build/fibtitan plan 2T --engine cuda --json`, `./build/fibtitan plan 2420B --engine cuda --compact sb2 --json`) $\implies$ `100 %` vert, `0` lien brisé, `0` CR.
  - [ ] Sur la station cible équipée `RTX 5080`, exécuter la campagne Profil A (`250B`, `500B`, `1T` + mesure `VHDX_Phys`, `1,5T`, `2T`, `2,42T`, `.fibc` opt-in `1T`) et consigner les résultats mesurés (horodatage, SHA Git, temps mur, `peak_disk_bytes`, `VHDX_Phys_avant/pic/apres`, `0 o` résiduel) dans la section benchmarks certifiés de `FibTitan/README.md` (`PROTO-06`, `ENG-ALL-05`).
  - [ ] Commit : `docs(FibTitan): add operator README and execute Profil A/B campaign protocol (T2.10)`.

### 4.4 `Review Focus` Propre à `M2` (Modes de Défaillance Subtils Épinglés aux Tests)

| # | Mode de défaillance subtil | Cause racine redoutée | Tâche & Test précis qui le verrouille |
|---|---|---|---|
| **1** | **Non-restitution silencieuse de `VHDX_Phys` sur `C:` ou fuite de `.fibtitan_slab_*` sur interruption** (`R-01`, `D-08`, `E-04`) | Appels `PUNCH_HOLE` `< 1 Mio` (inférieurs à `discard_granularity` `ext4` WSL2) qui fragmentent sans déclencher SCSI UNMAP, ou handler `SIGTERM` non async-signal-safe laissant des dalles orphelines dans `--spill-dir`. | **`T2.1`** : `test_slab_punch_hole_4mib_zero_blocks` (`st_blocks == 0` uniquement par tranches `4–16 Mio`) + `test_slab_raii_and_sigterm_zero_residual` (`0 o` résiduel après `SIGTERM`) ; **`T2.8`** : `TestE2E_OOC_TimeoutAndSignal_Exit5_ZeroResidual` ; **`T2.10`** : mesure `VHDX_Phys` à `F(1T)` (`>= 90 %` restitué). |
| **2** | **Explosion du pic disque transitoire au-delà de `2,05×`/`2,35×` ou surcoût caché en `--format bin`** (`E-15`, `ENF-03`) | `fallocate` préalloué sur `1,00 S(N)` d'avance au lieu de fenêtres roulantes `64–256 Mio`, écriture disque de feuilles au lieu de `ram_leaf`, ou double copie `.fibc.tmp` non fusionnée avec `div_exact_odd_mag` + `PUNCH_HOLE`. | **`T2.3`** : `test_ooc_toom_peak_disk_bounds` (`[4]` `<= 2,05×`, `[6, 5]` `<= 2,35×`) et `test_ooc_bin_equals_sci_peak` (`PeakDisk(bin) == PeakDisk(sci)`) ; **`T2.4`** : `test_ooc_sb2x2_compact_peak` (`<= 1,80×`). |
| **3** | **Corruption arithmétique silencieuse en streaming O(1) RAM ou faute NVMe non détectée** (`ENF-01`, `E-22`) | Troncature du bit de poids faible lors du franchissement de frontière dans `shr_small_mag` sans limbe de garde `batch + 1`, abandon silencieux d'un `.sign < 0` (`E-22`), ou emprunt final `b_n != 0` ignoré dans `div_exact_odd_mag`. | **`T2.2`** : `test_ooc_primitives_multi_window_boundaries` (`win_limbs = 16`, tailles `15..65`), `test_div_exact_odd_fault_injection_rejected` (`1` bit inversé $\implies$ `std::runtime_error`), `test_signed_slab_negative_rejected` (`E-22`). |
| **4** | **Corruption de checkpoint en lecture seule par `SB2x2` ou reprise `--resume` permissive / fuyarde / cross-domaine** (`EF-13`, `SEC-CERT-03`, `D-08`, `CKP-BE-03`) | `mul_ooc_sb_compact` perforant par `PUNCH_HOLE` les fichiers `state_a.fibc`/`state_b.fibc` d'un checkpoint, acceptation d'un lien symbolique (TOCTOU sans `O_NOFOLLOW`), paire Ed25519 partielle ou réutilisation cross-domaine de `"FIBTITAN-SIG-V1"` au lieu de `"FIBTITAN-CKPT-SIG-V1"`, ou oubli de purger `--checkpoint-dir` après succès (`--keep-checkpoints=false`). | **`T2.4`** : `test_sb2x2_readonly_inputs_preserved` (`allow_punch_inputs = false` + SHA-256 intact) ; **`T2.7`** : `test_checkpoint_write_interrupt_resume_and_autopurge` (`0 o` résiduel + Ed25519 `"FIBTITAN-CKPT-SIG-V1"`) et `test_checkpoint_resume_rejects_corrupt_and_symlink` (`exit 3` sur 7 mutations : bit flip, manifeste faux, `target_n` différent, lien symbolique, résidu faux, paire Ed25519 partielle, signature cross-domaine). |
| **5** | **Dérive Go $\leftrightarrow$ C++20 de `SolveOptimalToomChain` ou choix d'une chaîne sous-optimale non monotone** (`E-16`, `E-17b`) | Ordre d'arité croissant `[2, 4]` (`3,029×`) au lieu de `[4, 2]` (`2,526×`), ou optimisation naïve du seul nombre de feuilles choisissant `[6, 6, 3]` (`353,5 m`) au lieu de `[6, 5, 4]` (`~293 m`) à `F(4T)`. | **`T2.3`** : `test_toom_descending_arity_beats_ascending` ; **`T2.5`** : `TestSolveOptimalToomChainPRDMatrix` (Go) + `test_solve_optimal_toom_chain_matches_go_and_prd` (C++20) vérifiant l'identité sur les 9 paliers dont `F(2T)`, `F(2,42T)` et `F(4T)`. |
| **6** | **Crash `SIGILL` `SHA-NI` ou échec brutal lorsque `io_uring`/`O_DIRECT` est indisponible** (`E-24`, `ENF-06`) | Compilation globale `-msha` émettant des instructions `SHA-NI` hors fonction ciblée, ou `SlabFile` échouant au lieu de basculer proprement sur `pread`/`pwrite` + `DONTNEED` si `io_uring_disabled != 0` ou sur `tmpfs` (`EINVAL` `O_DIRECT`). | **`T2.1`** : `test_slab_io_uring_and_buffered_fallback_parity` + `test_slab_o_direct_einval_fallback` ; **`T2.6`** : `test_sha256_shani_scalar_parity_and_vectors` (les deux chemins testés dans le même binaire `-march=x86-64-v3`). |
| **7** | **Porte couverture `<= 90,0 %` laxiste ou pollution du dépôt par artefacts `.gcda`/`.gcno`/`.gcov`/`coverage.out`** (`ENF-11`, `D-10`, `D-08`) | Comparaison `>= 90.0` acceptant `90.0 %` exactement, exclusion silencieuse d'un header `engines/common/*.hpp`, ou absence de `trap EXIT` laissant des fichiers de profilage sur disque après un échec de test. | **`T2.9`** : test négatif `PROTO-04` (`pct=90.0` $\implies$ `exit 1`) + contrôle `find ... *.gcda/*.gcno/*.gcov` vide après `make -C engines/cpu coverage`, `make -C engines/cuda coverage-host` et `./scripts/check.sh`. |

### 4.5 Critères d'Acceptation & Commandes de Validation Exactes `M2`

Conformément à `PRD.md` §8.4 (jalon `M2`), le jalon M2 est accepté **si et seulement si** l'ensemble des 4 critères normatifs ci-dessous passent à `0` erreur et `0` contournement :

1. **Suite déterministe OOC (`--leaf-limbs 64..512`, `ASan/UBSan`) & Purge `D-08`** :
   - `M2-A` : `peak <= 2,05×` (1 niv.) / `<= 2,35×` (`[6, 5]`) ; `M2-C` `SB2x2` : `peak <= 1,80×` (`SB2x2+[4]`) / `<= 2,05×` (`SB2x2+[4, 4]`) ; `bin == sci` (`+0,00×`) ; `live_bytes == 0`.
   - Parité SHA-256 `7/7` (`F(0)..F(94)` + `F(1M)` = `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`) entre `inproc`, `fibtitan-cpu` ($\mathcal{R}_3$) et `fibtitan-cuda` ($\mathcal{R}_3$).
   - Reprise `--resume` bit-exacte, rejet `exit 3` sur corruption/lien symbolique, et **assertion explicite `0 o` résiduel dans `--spill-dir` et `--checkpoint-dir` (sauf `--keep-checkpoints`) en sortie de calcul réussi et en sortie d'échec/`--timeout`/`SIGTERM` (`exit 5`)**.
2. **Porte couverture bloquante `> 90,0 %` (`ENF-11`, `D-10`, `D-08`)** :
   - `engines/common/` + `engines/cpu/` : **`> 90,0 %`** lignes (`make -C engines/cpu coverage` invoqué par `./scripts/check.sh`).
   - `engines/cuda/` : **`> 90,0 %`** lignes sur code hôte C++ (`make -C engines/cuda coverage-host`) + **`100 %` des chemins de kernels device** validés à `0` erreur sous `compute-sanitizer`.
   - Go : maintenu **`> 90,0 %`** global et **`>= 95,0 %`** sur `internal/fibc` & `internal/oracle`.
   - `0` fichier `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` résiduel (`git status --porcelain --ignored` propre).
3. **Campagne Locale Profil A (`C:` `~412 Gio`, `0 CU`)** :
   - Mode défaut `--format sci` (`<= 4 Kio` de statistiques/`TitanCert v1.1`, `0 o` résiduel dans `--spill-dir` & `--checkpoint-dir`) : `F(250B) <= 4 m`, `F(500B) <= 9 m`, **`F(1T) <= 35 m <= 60 m`** (`peak <= 165 Gio`, restitution `VHDX_Phys` confirmée sous WSL2 `SparseFile` **`E-04`**), **`F(1,5T)` et `F(2T) <= 60 m`** sous `io_uring` + GPU-Garner (`peak <= 355 Gio`), `F(2,42T)` validé en `SB2x2` (`<= 350 Gio` sans ckpt / `<= 395 Gio` avec ckpt auto-purgé).
   - Validation opt-in `.fibc` bout-en-bout (`--format bin -o ... --merkle-chunk 16M` + `fibtitan verify --challenge-primes 32`).
4. **Fermeture complète des bloqueurs M2** : `E-04` (mesure VHDX `F(1T)` + restitution `VHDX_Phys`), `E-15`, `E-16`, `E-22` (volet M2), `E-24`, `internal/cli.Version == "0.2.0-m2"` (`PRD.md` §7.2) et `FibTitan/README.md` validé (`MarkdownLinksValid`).

#### Commandes Exactes de Validation M2 (WSL2 Ubuntu 24.04 LTS, `0 CU`)

```bash
cd <racine-dépôt>/FibTitan

# 1. Compilation & portes qualité complètes (Go > 90 % / >= 95 % fibc+oracle + C++20 ASan/UBSan + C++20 coverage > 90 %)
make build-go build-cpu build-cuda
./build/fibtitan version   # attendu : 0.2.0-m2
./scripts/check.sh
make -C engines/cpu test coverage bench-shani
make -C engines/cuda coverage-host test-sanitizer   # memcheck + racecheck + initcheck

# 2. Vérification déterministe R3 (< 1 s) — F(1M) SHA-256 canonique + 0 o résiduel (D-08)
SPILL_TMP="$(mktemp -d)"
CKPT_TMP="$(mktemp -d)"
./build/fibtitan calc 1M --engine cpu  --leaf-limbs 64 --compact off --spill-dir "$SPILL_TMP" --checkpoint-dir "$CKPT_TMP" --punch-hole --json
./build/fibtitan calc 1M --engine cpu  --leaf-limbs 64 --compact sb2 --spill-dir "$SPILL_TMP" --checkpoint-dir "$CKPT_TMP" --punch-hole --json
./build/fibtitan calc 1M --engine cuda --leaf-limbs 64 --compact auto --spill-dir "$SPILL_TMP" --checkpoint-dir "$CKPT_TMP" --punch-hole --json
test -z "$(ls -A "$SPILL_TMP")" && test -z "$(ls -A "$CKPT_TMP")"
rmdir "$SPILL_TMP" "$CKPT_TMP"

# 3. Vérification zéro artefact de profilage/temporaire résiduel (D-08, HYG-06)
find . \( -name 'coverage.out' -o -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov' \) | grep -q . && exit 1 || true
```

### 4.6 Matrice Synthétique de Traçabilité `M2`

| ID PRD | Tâches M2 propriétaires | Preuve / Assertion clé |
|---|---|---|
| `EF-01`, `EF-02`, `EF-03`, `EF-04`, `EF-05` | `T2.5`, `T2.7`, `T2.8`, `T2.10` | `plan` aligné Go/C++, `list` DAG R3, `verify` `.fibc` opt-in `1T`, `doctor` pré-vol, `0 o` résiduel défaut `D-08` |
| `EF-09`, `EF-12` | `T2.8` | IPC `v4` `16..32` premiers sur R3, parité `inproc == fibtitan-cpu == fibtitan-cuda` via `LeafMulHook` |
| `EF-10` | `T2.1`, `T2.2`, `T2.3`, `T2.4`, `T2.5`, `T2.8` | `SlabFile` `io_uring` + `PUNCH_HOLE` `4–16 Mio`, `M2-A` $D_k$ `{6..2}`, `M2-C` `SB2x2`/`SB3x3`, `bin == sci` |
| `EF-11` | `T2.1`, `T2.5`, `T2.7`, `T2.10` | Rejet *fail-closed* `FAT32`/`vfat`/`G:\`/`fuse.drivefs` et `PeakDisk > physFree - 35 Gio` (code `4`) |
| `EF-13`, `SEC-CERT-03` | `T2.7`, `T2.10` | Checkpointing `fibtitan-ckpt-v1` (domaine Ed25519 `"FIBTITAN-CKPT-SIG-V1"` distinct, rejet paire partielle), `--resume` *fail-closed* (`exit 3`), auto-purge `D-08` sauf `--keep-checkpoints` |
| `ENF-01`, `ENF-02`, `ENF-03`, `ENF-04` | `T2.2`–`T2.6`, `T2.8`, `T2.10` | `div_exact_odd_mag` (`b_n == 0`), `SHA-NI`, `peak <= 2,05×`/`2,35×`/`1,80×`, `RAM_tot <= 45 Gio`, campagne `250B..2,42T` |
| `ENF-06`, `ENF-09`, `ENF-10`, `ENF-11` | `T2.1`, `T2.6`, `T2.7`, `T2.8`, `T2.9`, `T2.10` | `0 liburing`, `0` OpenSSL, `0 o` résiduel, `> 90,0 %` bloquant C++20 & hôte CUDA + `100 %` kernels `compute-sanitizer`, purge profils |
| `D-01`, `D-02`, `D-03`, `D-05`, `D-07`, `D-08`, `D-10` | `T2.1`, `T2.3`–`T2.5`, `T2.7`–`T2.10` | Double profil A/B, `B_leaf_GPU = 1,50 Gio` + GPU-Garner, ckpt auto-purgé, `bin == sci`, codes `4`/`5`, `0 o` résiduel, `> 90,0 %` |
| `E-04`, `E-15`, `E-16`, `E-17b`, `E-22`, `E-24` | `T2.1`–`T2.6`, `T2.10` | Mesure `VHDX_Phys` `F(1T)` + UNMAP, pics `M2-A`/`M2-C`, coût total + `io_uring`, `fallback_id`/`pwrite==0`/`off_t`, `assert_positive_or_zero`, `SHA-NI` |
| `R-01`..`R-05` | `T2.1`, `T2.5`, `T2.7`, `T2.10` | `PUNCH_HOLE` `4–16 Mio` + UNMAP, budget `<= 45 Gio`, calib `500B` + ckpt, TBW + SMART, marge thermique `5–10 %` |

---

## 5. Jalon `M3` : Intégration Cockpit (`cockpit/`), Colab Opt-In (`fibtitan.go`), `tests/`, Atlas & `AGENTS.md` (`T3.1`–`T3.12`)

> **Ancrage dépôt vérifié** : `c:\Github\Fibonacci`, branche `main`, commit `HEAD` `ddb418e` (`go 1.27.5`, `node v26.15.1`, `vitest ^3.1.1`, `react ^19.0.0`, `typescript ^5.8.3`).
> **Alignement contrats inter-jalons** : aligné à 100 % sur §1.2, M0 (`T0.5`–`T0.9`), M1 (`T1.8`–`T1.10`) et M2 (`T2.5`, `T2.8`) : IPC JSONL `v4` (`protocol_version: 4`, `<= 4096 o`), `TitanCert v1 / v1.1` (`<= 4 Kio`, Ed25519 + Merkle RFC 6962), `BoundarySHA256` canonique (`FIBTITAN-BOUNDARY-V1`), schémas CLI `--json` (`DoctorJSONReport`, `ExecutionPlan`, `CalcJSONReport`, `ListJSONReport`, `VerifyJSONReport`), statuts `verify` honnêtes (`CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END`, `SEC-CERT-01`), codes de sortie `ARC-07` (`0/2/3/4/5/130`), progression stderr `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` et politique zéro artefact résiduel (`D-08`).
> **Invariant fondamental** : `FibTitan/` demeure un module **100 % local, `0 CU`** (bijection DAG Go `10/11/4`, aucun package `internal/colab/` dans `FibTitan/`). Toute logique Google Colab est strictement isolée dans `cockpit/internal/colab/fibtitan.go` (`SEC-CU-01`, `D-02`, `D-03`, `NoHybridFlagOutsideColab`).

### 5.1 Carte Complète des Fichiers `M3` (Créés et Modifiés, Vérifiés sur `HEAD` `ddb418e`)

#### 5.1.1 Registre partagé `tests/` (Go)

| Action | Chemin relatif dépôt | Symboles / zones exacts |
| --- | --- | --- |
| **Modify** | `tests/runner/targets.go` | Ajouter `ApproachFibTitan = "FibTitan"`, `FibTitanCPU`, `FibTitanCUDA`, `FibTitanInproc` ; étendre `orderedTargets` (`13 -> 16`) et `DefaultTargetInfo`. |
| **Modify** | `tests/runner/discover.go` | Ajouter `discoverFibTitan` (détection `FibTitan/build/fibtitan(.exe)`, `fibtitan-cpu`, `fibtitan-cuda`, `0 CU`, `FIB_AUTO_BUILD=0` par défaut). |
| **Modify** | `tests/runner/exec.go` | Ajouter exécution `fibtitan:{cpu,cuda,inproc}` (`ComputeFIBC`, `ComputeFIBCFile`, `ComputeSci`, `ComputeListFIBC`, `VerifyWithFibTitan`), nettoyage strict des fichiers temporaires (`D-08`). |
| **Modify** | `tests/runner/runner_test.go` | Tests unitaires découverte, capacités `DefaultTargetInfo`, arguments CLI boîte noire `FibTitan`. |
| **Modify** | `tests/conformance/helpers_test.go` | Ajouter `FibTitanGoldenFiles` (`FibTitan/contracts/`), `pickApproachRepresentatives` (`4 -> 5` approches), aide `verifyWithFibTitan`. |
| **Modify** | `tests/conformance/oracle_parity_test.go` | Parité inter-approches incluant `fibtitan:inproc` / `fibtitan:cpu` / `fibtitan:cuda` + `TestCrossModuleVerifyWithFibTitan`. |
| **Modify** | `tests/conformance/identities_errors_test.go` | Codes de sortie `ARC-07` (`2` usage, `3` corruption `.fibc`/`.cert.json`, rejet `--zstd`) et identités algébriques sur `FibTitan`. |
| **Modify** | `tests/conformance/scientific_test.go` | Parité `--format sci --precision` (`P ∈ {1, 7, 15, 34}`, borne `[1, 34]`, `ARC-05`/`TST-03`, formateur `sci61` à 61 niveaux) de `FibTitan` contre `FibCPU`/`FibCPUGPU`. |
| **Modify** | `tests/conformance/streaming_list_test.go` | Parité multi-trames `list` positionnelle (`fibtitan list <N1,N2,...> --format bin -o <tmp.fibc>`) de `FibTitan`. |
| **Modify** | `tests/highvalue/helpers_test.go` | Enregistrement `FibTitan` dans `highvalue` (`0 CU`, garde disque `D-08`). |
| **Modify** | `tests/highvalue/highvalue_test.go` | Parité haute valeur `1M..100B` (`TierUltra` `F(100B)` inclus en mode `--format sci` / `TitanCert v1.1`). |

#### 5.1.2 Backend Go Cockpit (`cockpit/`)

| Action | Chemin relatif dépôt | Symboles / zones exacts |
| --- | --- | --- |
| **Modify** | `cockpit/internal/config/types.go` | `TargetColabFibTitanCUDA = "fibtitan:colab:cuda"`, `IsColabTarget`, `IsFibTitanColabTarget`, `AllExtendedTargets`, `ErrPreflightDisk` (`22 -> 23`), `ErrorActionEnableCompactSB2` (`16 -> 17`), `FibTitanOptions` (zéro chemin hôte `SEC-FS-01`), `TitanCertDTO` (tous `uint64`/`[]uint64` en `,string`/ASCII décimal), `IndicatorsO1.EstimatedDigits` en `json:"estimated_digits,string"` (`E-18`/`CKP-FE-06`), `TargetExecutionResult` (`Regime`, `PeakDiskBytes`, `RAMPeakBytes`, `DiskReleased`, `CertFileID`, `TitanCert`), `ExtraKindFibTitanPlan`, `ExtraKindFibTitanVerify`. |
| **Modify** | `cockpit/internal/config/indicators.go` | Conserver l'arithmétique Q64 exacte ; documenter sérialisation `,string` (`E-18`). |
| **Modify** | `cockpit/internal/config/indicators_test.go` | Vérifier encodage JSON string pour `estimated_digits` y compris `> 2^53 - 1` (`F(10^17)`+). |
| **Create** | `cockpit/internal/adapters/fibtitan/adapter.go` | `Adapter`, `NewAdapter`, `Execute` (`0 CU`, défaut `--format sci --json --cert-out` `D-08`, `--spill-dir` confiné sous `fs.TmpDir()` purgé dans `defer`, export `.fibc` opt-in, parsing `PROGRESS` stderr -> SSE `target.phase`/`target.progress`). |
| **Create** | `cockpit/internal/adapters/fibtitan/expert.go` | `Doctor`, `Plan`, `VerifyFile` (`FibTitanDoctorReport`, `FibTitanPlanRequest`, `FibTitanPlanReport`, `FibTitanVerifyOutput` avec `status: "CERT_CONSISTENT_NOT_E2E_PROOF" | "VERIFIED_END_TO_END"`). |
| **Create** | `cockpit/internal/adapters/fibtitan/adapter_test.go` | Suite unitaire hermétique (`CommandRunner` injecté, `0 CU`, couverture `> 90,0 %`). |
| **Modify** | `cockpit/internal/adapters/exitnorm.go` | `ModuleFibTitan = "fibtitan"`, `normalizeFibTitanExit`, `classifyFibTitanExit4` (`ARC-07` `0/2/3/4/5/130`, détection `ERR_PREFLIGHT_DISK`). |
| **Modify** | `cockpit/internal/adapters/exitnorm_test.go` | Tests table-driven `ARC-07` `FibTitan` (`0/2/3/4[RAM/VRAM/Disk/Bin/IO]/5/130`). |
| **Modify** | `cockpit/internal/adapters/identities/adapter.go` | `isLocalFibTitanTarget`, `fetchFibTitanTerm` via `a.fs.CreateTemp(".fibc")` + `defer os.Remove` (`D-08`). |
| **Modify** | `cockpit/internal/adapters/identities/adapter_test.go` | Test `fetchFibTitanTerm` et garantie `0` fichier temporaire résiduel. |
| **Modify** | `cockpit/internal/discovery/discovery.go` | `probeFibTitan(wslReady, hasGPU, bins)` détectant `FibTitan/build/fibtitan(.exe)`, `fibtitan-cpu`, `fibtitan-cuda` + `WSL2` `/mnt/c` (`statfs`). |
| **Modify** | `cockpit/internal/discovery/build.go` | `BuildCommandSpecs` pour `FibTitan` (`go build -trimpath`, `make build-cpu`, `make build-cuda`, sans shell `SEC-EXEC-01`). |
| **Modify** | `cockpit/internal/discovery/discovery_test.go` | Tests `probeFibTitan` et `BuildCommandSpecs` (`FibTitan`). |
| **Modify** | `cockpit/internal/fibcapi/files.go` | `ScopeFibTitanContracts = "fibtitan-contracts"` (`FibTitan/contracts/`), racine écriture `certs *os.Root` (`.cockpit-data/certs/`, `0700`), `CertsDir()`, `OpenCert(fileID)`, `WriteCert(fileID, data)` (`Lstat` + `os.SameFile` anti-symlink). |
| **Modify** | `cockpit/internal/fibcapi/files_test.go` | Tests confinement `ScopeFibTitanContracts` et `certs *os.Root` (rejet `..`, symlink, contrôle `<= 4 Kio`). |
| **Modify** | `cockpit/internal/preflight/preflight.go` | `BenchmarkPreflightInput.FibTitan`, intégration cibles `fibtitan:{cpu,cuda,inproc}` et `fibtitan:colab:cuda`, verrous (`gpuLocalMu`, `heavyRamMu`, `gpuColabMu`), double barrière `SEC-CU-01`. |
| **Modify** | `cockpit/internal/preflight/rules_d2.go` | Rejet `--zstd` sur `fibtitan:*`, `challenge_primes ∈ [16,32]`, `leaf_limbs == 0 || >= 32`, `compact ∈ {"","auto","off","sb2","sb3"}`, `checkpoint_policy ∈ {"","off","auto","half","quarter","all"}`, rejet Colab `N >= 2T` (`ErrPreflightDisk`), rejet `export_bin` sur `fibtitan:colab:cuda`. |
| **Modify** | `cockpit/internal/preflight/estimator.go` | Estimation Profil A (`~412 Gio`) / Profil B (`>= 515 Gio`) NVMe + RAM + VRAM `FibTitan` (`EstDiskBytes` ou alerte `ERR_PREFLIGHT_DISK`). |
| **Modify** | `cockpit/internal/preflight/preflight_test.go` | Tests pré-vol `FibTitan` local + Colab (rejet `>= 2T`, rejet `--zstd`, Profil A/B, double barrière `0 CU`). |
| **Modify** | `cockpit/internal/scheduler/scheduler.go` | Constante `maxExtendedLocalTimeoutSec = 28800` (8 h) activée uniquement pour `FibTitan` (`F(2,42T)` / Profil B), `FibTitanCUDA` dans `hasCUDA`. |
| **Modify** | `cockpit/internal/scheduler/job.go` | `ShouldRunTargetsSerially` incluant `runner.FibTitanCUDA`. |
| **Modify** | `cockpit/internal/scheduler/benchmark.go` | `BenchmarkRequest.FibTitan`, routage `fibtitan:colab:cuda` et campagnes locales `FibTitan`. |
| **Modify** | `cockpit/internal/scheduler/scheduler_test.go` | Tests plafond `28800 s`, sérialisation CUDA `FibTitanCUDA`, verrous canoniques. |
| **Modify** | `cockpit/internal/store/jsonl.go` | `canonicalScales` étendu (`250B`, `500B`, `1T`, `2T`), `isColabJob` couvrant `req.FibTitan.Colab`, catégorie `"certs"` dans `StorageUsage` et `Purge`. |
| **Modify** | `cockpit/internal/store/sqlite.go` | Symétrie stricte avec `jsonl.go` (`canonicalScales`, `isColabJob`, catégorie `"certs"` dans `StorageUsage` et `Purge`). |
| **Modify** | `cockpit/internal/store/jsonl_test.go` & `sqlite_test.go` | Tests parité `JSONLStore` / `SQLiteStore` sur records `250B..2T`, `isColabJob` et purge `"certs"`. |
| **Create** | `cockpit/internal/colab/fibtitan.go` | Extension opt-in Google Colab isolée : `ProbeColabHost` (`< 0,15 CU`), table `DatacenterLeafProfile` (`D-02`), rejet `>= 2T` (`exit 4`), clé Ed25519 éphémère RAM (`D-03`), `RunFibTitan`, mode `sci` seul (`<= 4 Kio`), double certification `sm_120 × sm_80`, purge `/tmp` + `SessionGuard.Close()`, vérification locale `fibtitan verify` à `0 CU`. |
| **Create** | `cockpit/internal/colab/fibtitan_test.go` | Suite unitaire hermétique (`CommandRunner` injecté, `0 CU`, couverture `> 90,0 %`). |
| **Modify** | `cockpit/internal/colab/adapter.go` | Ajouter `FibTitanBin string` dans `ServiceOptions` / `Service`, méthode `RunFibTitanBench` / délégation vers `fibtitan.go`. |
| **Modify** | `cockpit/internal/colab/budget.go` | Ajouter la nouvelle constante `HardMaxCUA100` calibrée pour campagnes `> 10 min` (`F(250B)..F(500B)` / `F(1T)` cond.) sans relâcher les seuils `25/30 CU`. |
| **Create** | `cockpit/internal/colab/budget_test.go` | Tests unitaires dédiés à `BudgetGuard` et à la nouvelle constante `HardMaxCUA100` (`25/30 CU`, solde bas `< 5 CU`). |
| **Modify** | `cockpit/internal/api/server.go` | Interface `FibTitanExpert` dans `Deps`, enregistrement `GET /api/v1/fibtitan/doctor`, `POST /api/v1/fibtitan/plan`, `GET /api/v1/fibtitan/certs/{fileId}` (`[ticket]`), `POST /api/v1/fibtitan/colab/probe` (opt-in `SEC-CU-01`). |
| **Create** | `cockpit/internal/api/handlers_fibtitan.go` | Handlers `handleGetFibTitanDoctor`, `handlePostFibTitanPlan`, `handleGetFibTitanCert` (confiné `os.Root` + `Cache-Control: no-store`), `handlePostFibTitanColabProbe` (double barrière `SEC-CU-01`, délégation `s.deps.Colab.ProbeColabHost`). |
| **Create** | `cockpit/internal/api/handlers_fibtitan_test.go` | Tests HTTP/SSE/ticket complets (`> 90,0 %` couverture). |
| **Modify** | `cockpit/internal/api/tickets.go` | Étendre `isTicketProtectedRoute` avec préfixe `/api/v1/fibtitan/certs/` (`4 -> 5` routes `[ticket]`). |
| **Modify** | `cockpit/internal/api/handlers_fibc.go` | `scopeToFrontendSource` / `normalizeInspectScope` (`"fibtitan_contracts"` <-> `ScopeFibTitanContracts`), `handlePostFibcVerify` (`case "fibtitan":`). |
| **Modify** | `cockpit/internal/api/handlers_runs.go` | Câblage `req.FibTitan` dans `BenchmarkPreflightInput`, `RunRequest`, `hasOptIn` (`IsFibTitanColabTarget`) et `colabBenchFn`. |
| **Modify** | `cockpit/cmd/cockpit/main.go` | Instanciation `fibtitan.NewAdapter(disc, fileStore)`, injection `FibTitanExpert` dans `api.Deps`, branchement `runner.FibTitanCPU`, `runner.FibTitanCUDA`, `runner.FibTitanInproc` et `TargetColabFibTitanCUDA` dans `targetExec`. |
| **Modify** | `cockpit/internal/invariants_test.go` | Ajouter `"github.com/agbruneau/Fibonacci/FibTitan"` dans `TestNoNeighborInternalImports` ; vérifier couverture AST de `adapters/fibtitan/` dans `TestZeroCULocalPaths` et `TestNoHybridFlagOutsideColab`. |
| **Modify** | `cockpit/.gitignore` | Ajouter `web/coverage/` (`D-08`). |
| **Modify** | `cockpit/Makefile` | Ajouter cibles `coverage-go`, `coverage-web`, `coverage-check` appliquant la porte bloquante **`> 90,0 %`** avec purge garantie de `coverage.out` et `web/coverage/` (`ENF-11`, `D-10`, `D-08`). |

#### 5.1.3 Frontend Web Cockpit (`cockpit/web/`)

| Action | Chemin relatif dépôt | Symboles / zones exacts |
| --- | --- | --- |
| **Modify** | `cockpit/web/package.json` | Ajouter `"@vitest/coverage-v8": "^3.1.1"` dans `devDependencies` uniquement (zéro dépendance runtime) et script `"test:coverage"`. |
| **Modify** | `cockpit/web/vite.config.ts` | Configurer `test.coverage` (`provider: "v8"`, `reporter: ["text", "json-summary"]`, périmètre fichiers ajoutés/modifiés, aucune exclusion artificielle `ENF-10`). |
| **Create** | `cockpit/web/scripts/check-coverage-gate.mjs` | Script Node natif (0 dépendance) vérifiant strictement **`> 90.0 %`** (`lines`/`statements` et `branches`/`functions`) sur la liste M3 puis supprimant `cockpit/web/coverage/` dans `finally` (`D-08`, `D-10`). |
| **Modify** | `cockpit/web/src/types/api.ts` | Étendre `TargetID` (`+4`), `ALL_ERROR_CODES` (`+ERR_PREFLIGHT_DISK`), `ALL_ERROR_ACTION_IDS` (`+enable_compact_sb2`), ajouter `FibTitanOptions`, `TitanCertDTO`, `FibTitanDoctorReport`, `FibTitanPlanRequest`, `FibTitanPlanReport`, `FibTitanVerifyOutput`, `FibTitanColabProbeReport`, migrer `IndicatorsO1.estimated_digits: string` (`E-18`), étendre `RunRequest`, `TargetExecutionResult`, `FibcFileSource`, `FibcVerifier`. |
| **Modify** | `cockpit/web/src/types/sse.ts` | Ajouter types de charge `target.phase` / `target.progress` enrichis pour phases `FibTitan` (`plan`, `ntt_leaf`, `toom_ooc`, `commit`, `challenge`, `merkle`, `verify`) et `extra_kind` `"fibtitan_plan" | "fibtitan_verify"`. |
| **Modify** | `cockpit/web/src/api/client.ts` | Ajouter `getFibTitanDoctor`, `planFibTitan`, `downloadFibTitanCert` (`[ticket]` `POST /api/v1/downloads/ticket` -> `GET /api/v1/fibtitan/certs/{fileId}?ticket=...`), `probeFibTitanColab`, étendre `verifyFibc` (`verifier: "fibtitan"`). |
| **Modify** | `cockpit/web/src/lib/hashRouter.ts` | Ajouter `"fibtitan"` à `ExpertTab` (`6` onglets : `#experts/fibtitan`). |
| **Modify** | `cockpit/web/src/lib/indicatorsO1.ts` | Calcul `estimated_digits` 100 % `BigInt` renvoyé en `string` (zéro `Number(...)` sur `exp10 + 1n` `E-18`), ajouter sous-libellés `TARGET_SUBLABELS` pour les 4 cibles `fibtitan:*`. |
| **Modify** | `cockpit/web/src/lib/academicExport.ts` | Étendre `isColabOrHybridTarget` (`id.startsWith("fibtitan:colab:")`, ligne 25), `TARGET_SHORT_LABELS` (`+4` cibles `fibtitan:*`, ligne 33), `formatCompactScale` (ajout suffixe `T` `10^12`, ligne 185) et colonnes/métadonnées `TitanCert v1.1` (`cert_sha256`, `merkle_root_sha256`). |
| **Modify** | `cockpit/web/src/lib/validators.ts` | `FIBTITAN_MAX_INDEX = 2_500_000_000_000_000_000n` (`2.5e18`), validation `challenge_primes` (`16..32`), `leaf_limbs` (`0 || >= 32`), `compact`, `checkpoint_policy`. |
| **Modify** | `cockpit/web/src/lib/format.ts` | Conserver et tester `formatUint64Grouped(n: string)` existant (ligne 41, zéro doublon) sur des chaînes `> 2^53 - 1` (`E-18`) et valider `formatBytesIEC` sur des volumes Tio OOC. |
| **Modify** | `cockpit/web/src/lib/guidedScenarios.ts` | Étendre `FOUR_APPROACH_PREFERENCES` -> `FIVE_APPROACH_PREFERENCES` (ligne 48), `HIGH_SCALE_CANDIDATES`, `LIST_LOCAL_CANDIDATES` et ajouter le scénario guidé `FibTitan` local `0 CU` (`--format sci`, `TitanCert v1.1`, `0 o` résiduel `D-08`). |
| **Modify** | `cockpit/web/src/hooks/useEnv.tsx` | Mettre à jour `stripColabFromLocalPreset` (`fibtitan:colab:*`, `fibtitan.colab`) et `openColabReplayPreset` (routage `expertTab = "fibtitan"`). |
| **Modify** | `cockpit/web/src/styles/tokens.css` | Dans `@layer tokens` : `--accent-titan: #FB923C`, `--accent-titan-text: #FDBA74` (AA `9,87:1` sur `#171E2E`), `--accent-titan-soft: rgba(251, 146, 60, 0.13)`, et variante `[data-theme="high-contrast"]` (`--accent-titan: #FDBA74`, `--accent-titan-text: #FED7AA` AAA `13,61:1` sur `#141414`). |
| **Modify** | `cockpit/web/src/styles/components.css` | Dans `@layer components` : classes `.badge--titan`, `.badge--cert-consistent`, `.titan-plan-grid`, `.titan-cert-card`, `.titan-colab-card` (zéro `style={{...}}` inline JSX). |
| **Modify** | `cockpit/web/src/components/StatusBadge.tsx` | Supporter variantes `"titan"` et `"cert_consistent"` (distinction visuelle stricte `CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END`, `SEC-CERT-01`). |
| **Modify** | `cockpit/web/src/components/JobsDrawer.tsx` | Routage `fibtitan:colab:cuda`, `fibtitan_plan`, `fibtitan_verify` dans `resolveRouteForJob` et `jobUsesColabTarget`. |
| **Modify** | `cockpit/web/src/components/ErrorActionBanner.tsx` | Gérer `ERR_PREFLIGHT_DISK` et action `enable_compact_sb2`. |
| **Create** | `cockpit/web/src/views/FibTitanExpertView.tsx` | Vue experte `#experts/fibtitan` (`doctor`, `plan` R0..R3 & Profils A/B, exécution défaut `D-08`, inspecteur `TitanCert v1.1` / `verify` honnête `SEC-CERT-01`, carte Colab opt-in gardée par `ColabConfirmModal`). |
| **Modify** | `cockpit/web/src/views/ExpertsView.tsx` | Ajouter 6e onglet `FibTitan` (`id: "fibtitan"`, rendu `FibTitanExpertView`). |
| **Modify** | `cockpit/web/src/views/DashboardView.tsx` | Ajouter 5e pilier `FibTitan` dans la grille d'état des moteurs et les records `250B..2T`. |
| **Modify** | `cockpit/web/src/views/StudioView.tsx`, `StudioConfigForm.tsx`, `StudioPreflightCard.tsx`, `StudioResultsPanel.tsx` | Sélecteur cibles `fibtitan:*`, options `FibTitanOptions`, affichage `IndicatorsO1.estimated_digits` directement via `formatUint64Grouped(unifiedIndicators.estimated_digits)` (ligne 352, zéro `String(number)`), affichage `Regime`, `PeakDiskBytes`, `DiskReleased`, badge `TitanCert v1.1` + lien téléchargement `[ticket]`. |
| **Modify** | `cockpit/web/src/views/BenchmarksView.tsx`, `ConformanceView.tsx`, `FibcInspectorView.tsx`, `HistoryView.tsx` | Support 5e moteur `FibTitan` : campagnes locales/Colab, vérificateur `verifier="fibtitan"` + scope `fibtitan_contracts` + statut honnête `SEC-CERT-01`, filtre historique `fibtitan:*` et bucket stockage `"certs"`. |
| **Create** | `cockpit/web/src/__tests__/fibTitanExpert.test.tsx` | Tests Vitest dédiés `FibTitanExpertView` (`doctor`, `plan`, exécution `D-08`, statut honnête `SEC-CERT-01`, modale `ColabConfirmModal`, `> 90,0 %`). |
| **Modify** | `cockpit/web/src/__tests__/{tokensAndConfig,academicExport,indicatorsO1,validatorsAndFormat,apiAndSse,stateAndRouting,dashboardAndStudio,benchmarksAndConformance,fibcInspector,historyView}.test.{ts,tsx}` | Extension assertions 5e moteur, vérification contraste AA/AAA `--accent-titan-text`, zéro `style={{...}}`, `BigInt` `> 2^53 - 1` (`E-18`). |
| **Modify** | `cockpit/web/e2e/{smoke-mvp,blueprint-refonte,v1-workflows,v2-colab-mock}.spec.ts` | Scénarios E2E M3 : onglet `#experts/fibtitan`, `plan`/`doctor`, `TitanCert v1.1` honnête, flux mock Colab `fibtitan:colab:cuda`, mise à jour `pillarOverflows.count === 7` dans `blueprint-refonte.spec.ts`. |

#### 5.1.4 Monorepo, `AGENTS.md`, Atlas & Documentation

| Action | Chemin relatif dépôt | Symboles / zones exacts |
| --- | --- | --- |
| **Modify** | `AGENTS.md` | Amender la section « Périmètre des 4 moteurs » -> « Périmètre des 5 moteurs » (`FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`, `FibTitan`) et confirmer les 6 invariants AST. |
| **Create** | `architecture/atlas/artifacts/analysis-fibtitan-go.html` | 12e artefact HTML standalone Bauify 2D hors ligne pour le module Go `FibTitan` (`10/11/4`, zéro CDN). |
| **Modify** | `architecture/atlas/manifest.json` & `manifest-data.js` | Passer de `11 -> 12` artefacts (`6` diagnostics Go + `1` TS 3D + `5` diagrammes Archify), ajouter le 7e pilier `FibTitan`. |
| **Modify** | `architecture/atlas/index.html`, `architecture/atlas/app.js`, `architecture/atlas/styles.css`, `architecture/presentation/styles.css` | Compteurs `12 artefacts`, `1 TS (3D Three.js) · 6 Go (Atlas 2D)`, `7 piliers`, sélection `fibtitan-go`, et synchronisation des jetons `--accent-titan`, `--accent-titan-text` (`9,87:1` AA / `#FED7AA` `13,61:1` AAA / `#9A3412` clair), `--accent-titan-soft` (`CKP-FE-03`). |
| **Modify** | `architecture/atlas/artifacts/{fibonacci-architecture,fibonacci-repo-tree,fibgpu-protocol-sequence,cockpit-job-lifecycle,fibc-parity-dataflow,analysis-cockpit-go,analysis-tests-go,analysis-root-ts}.html` | Régénération des 8 artefacts transversaux pour intégrer `FibTitan`. |
| **Modify** | `architecture/scripts/harmonize-atlas-artifacts.mjs` | Ajouter `"analysis-fibtitan-go.html"` dans `GO_STANDALONE_ARTIFACTS` (`5 -> 6`), `ANALYSIS_RESUME_SCOPE`, mettre à jour `EXPECTED_VENDORED_SCRIPT_HASHES`. |
| **Modify** | `architecture/scripts/verify-atlas-portal.mjs` | Mettre à jour assertions : `6` diagnostics Go (`7` lignes `diagnostics-tbody`), `7` piliers (`pillars-grid`), libellé `1 TS (3D Three.js) · 6 Go (Atlas 2D)`, ouverture `fibtitan-go` sans `&present=1`. |
| **Modify** | `README.md`, `cockpit/README.md`, `tests/README.md`, `architecture/README.md`, `architecture/SAD-architecture-detaillee.md`, `architecture/atlas/README.md` | Synchronisation documentaire 5 moteurs, portes `> 90,0 %`, Colab opt-in `FibTitan`. |

### 5.2 Tâches TDD Granulaires `M3` (`T3.1` à `T3.12`)

#### `T3.1` — Registre cibles `tests/runner/targets.go` & Contrats Go `cockpit/internal/config` (`E-18` / `SEC-FS-01`)

- **Objectif & IDs PRD** : enregistrer les cibles locales et Colab `FibTitan`, définir `FibTitanOptions` sans aucun chemin hôte (`SEC-FS-01`), `TitanCertDTO` 100 % sérialisé en chaînes décimales ASCII pour tout `uint64`, et migrer `IndicatorsO1.EstimatedDigits` en `json:"estimated_digits,string"` (`EF-14`, `CKP-FE-06`, `E-18`, `D-08`, `D-09`, `SEC-CERT-01`, `SEC-FS-01`, `ENF-11`).
- **Fichiers** :
  - `Modify`: `tests/runner/targets.go` (`ApproachFibTitan`, `FibTitanCPU`, `FibTitanCUDA`, `FibTitanInproc`, `orderedTargets`, `DefaultTargetInfo`)
  - `Modify`: `cockpit/internal/config/types.go` (`TargetColabFibTitanCUDA`, `IsColabTarget`, `IsFibTitanColabTarget`, `AllExtendedTargets`, `ErrPreflightDisk`, `ErrorActionEnableCompactSB2`, `FibTitanOptions`, `TitanCertDTO`, `IndicatorsO1`, `RunRequest`, `TargetExecutionResult`, `ExtraKindFibTitanPlan`, `ExtraKindFibTitanVerify`)
  - `Modify`: `cockpit/internal/config/indicators.go`
  - `Test`: `tests/runner/runner_test.go`, `cockpit/internal/config/indicators_test.go`, `cockpit/internal/config/types_test.go` (Create si absent)
- **Interfaces** :
  - **Consumes** : contrat `TitanCertificate` §1.2 / M0 (`T0.5`) / M1 (`T1.9`), constantes `runner.TargetID`.
  - **Produces** :
    - `tests/runner`: `ApproachFibTitan = "FibTitan"`, `FibTitanCPU = "fibtitan:cpu"`, `FibTitanCUDA = "fibtitan:cuda"`, `FibTitanInproc = "fibtitan:inproc"` (`MaxSingleN: 2_500_000_000_000_000_000`, `SupportsList: true`, `SupportsSci: true`, `SupportsRawFIBCStdout: false`).
    - `cockpit/internal/config`:
      - `TargetColabFibTitanCUDA runner.TargetID = "fibtitan:colab:cuda"` ; `IsFibTitanColabTarget(id runner.TargetID) bool`.
      - `ErrPreflightDisk ErrorCode = "ERR_PREFLIGHT_DISK"` (`AllErrorCodes()` passe à `23` codes) ; `ErrorActionEnableCompactSB2 ErrorActionID = "enable_compact_sb2"` (`AllErrorActionIDs()` passe à `17` actions).
      - `FibTitanOptions` (strictement zéro chemin hôte `SEC-FS-01`) :
        ```go
        type FibTitanOptions struct {
            Engine           string           `json:"engine,omitempty"`            // "auto"|"inproc"|"cpu"|"cuda"
            Compact          string           `json:"compact,omitempty"`           // "auto"|"off"|"sb2"|"sb3"
            ChallengePrimes  *int             `json:"challenge_primes,omitempty"`  // 16..32
            LeafLimbs        string           `json:"leaf_limbs,omitempty"`        // uint64 decimal ASCII ("0" ou >= 32)
            MerkleChunk      string           `json:"merkle_chunk,omitempty"`      // uint64 decimal ASCII (puissance de 2 [1M..64M])
            PunchHole        *bool            `json:"punch_hole,omitempty"`
            Threads          *int             `json:"threads,omitempty"`
            CheckpointPolicy string           `json:"checkpoint_policy,omitempty"` // "off"|"auto"|"half"|"quarter"|"all"
            KeepCheckpoints  bool             `json:"keep_checkpoints,omitempty"`  // défaut false (D-08)
            Colab            *ColabRunOptions `json:"colab,omitempty"`
        }
        ```
      - `TitanCertDTO` (100 % aligné sur `internal/oracle.TitanCertificate` (§1.2, `T0.5`, `T1.9`) et `PRD.md` §5.5 : tous les compteurs/indices/résidus `uint64` encodés en chaînes décimales ASCII via `config.FormatUint64Decimal`, et `LowLimbs`/`TopLimbs` en hexadécimal `"0x..."` via `config.FormatUint64Hex` comme `FibcFrameDTO.TopLimbs`) :
        ```go
        type TitanCertDTO struct {
            CertVersion      string   `json:"cert_version"`       // "titancert-v1" | "titancert-v1.1"
            ProtocolVersion  int      `json:"protocol_version"`   // 4 (PRD §5.5 / M0 T0.5)
            N                string   `json:"n"`                  // uint64 decimal ASCII
            Engine           string   `json:"engine"`             // "inproc" | "cpu" | "cuda"
            Regime           string   `json:"regime"`             // "R0" | "R1" | "R2" | "R3"
            Bitlen           string   `json:"bitlen"`             // uint64 decimal ASCII
            Limbs            string   `json:"limbs"`              // uint64 decimal ASCII
            FIBCSHA256       string   `json:"fibc_sha256"`        // 64 hex
            BoundarySHA256   string   `json:"boundary_sha256"`    // 64 hex (FIBTITAN-BOUNDARY-V1)
            LowLimbs         []string `json:"low_limbs"`          // <= 8 limbs hex "0x..." (FormatUint64Hex)
            TopLimbs         []string `json:"top_limbs"`          // <= 8 limbs hex "0x..." (FormatUint64Hex)
            Sci              string   `json:"sci"`
            SciPrecision     int      `json:"sci_precision"`
            ParentCassiniOK  bool     `json:"parent_cassini_ok"`
            StepModOK        bool     `json:"step_mod_ok"`
            ChallengePrimes  []string `json:"challenge_primes"`   // 16..32 uint64 decimal ASCII
            Residues         []string `json:"residues"`           // 16..32 uint64 decimal ASCII
            MerkleChunkBytes string   `json:"merkle_chunk_bytes,omitempty"` // uint64 decimal ASCII (v1.1)
            MerkleRootSHA256 string   `json:"merkle_root_sha256,omitempty"` // 64 hex (v1.1)
            PeakDiskBytes    string   `json:"peak_disk_bytes,omitempty"`    // uint64 decimal ASCII (v1.1, "0" inclus)
            RAMPeakBytes     string   `json:"ram_peak_bytes,omitempty"`     // uint64 decimal ASCII (v1.1)
            ElapsedMS        string   `json:"elapsed_ms,omitempty"`         // uint64 decimal ASCII (v1.1)
            LocalCUCost      string   `json:"local_cu_cost,omitempty"`      // "0" en local (v1.1)
            Ed25519Pubkey    string   `json:"ed25519_pubkey,omitempty"`     // 64 hex
            Ed25519Sig       string   `json:"ed25519_sig,omitempty"`        // 128 hex
            CertSHA256       string   `json:"cert_sha256"`                  // 64 hex
        }
        ```
      - `IndicatorsO1.EstimatedDigits uint64 \`json:"estimated_digits,string"\`` (`E-18` / `CKP-FE-06`).
      - Champs ajoutés à `TargetExecutionResult` : `Regime string`, `PeakDiskBytes string`, `RAMPeakBytes string`, `DiskReleased *bool`, `CertFileID string`, `TitanCert *TitanCertDTO`.
      - Constantes `ExtraKindFibTitanPlan = "fibtitan_plan"`, `ExtraKindFibTitanVerify = "fibtitan_verify"`.
- **Étapes TDD** :
  - [ ] Écrire les tests qui échouent dans `tests/runner/runner_test.go` (`TestAllTargetsIncludesFibTitan` vérifiant `16` cibles et `MaxSingleN == 2_500_000_000_000_000_000`), `cockpit/internal/config/indicators_test.go` (`TestIndicatorsO1EstimatedDigitsJSONString` vérifiant `estimated_digits` encodé `"9007199254740993"` et non nombre JSON) et `cockpit/internal/config/types_test.go` (`TestFibTitanOptionsNoHostPathFields` par réflexion rejetant tout champ `path`/`dir`/`key`, `TestTitanCertDTODecimalStringsBeyondMaxSafeInt`, `TestAllErrorCodesIncludesPreflightDisk`).
  - [ ] Vérifier l'échec initial : `go test ./tests/runner/...` puis `(cd cockpit && go test ./internal/config/...)`.
  - [ ] Implémenter les ajouts dans `tests/runner/targets.go` et `cockpit/internal/config/{types,indicators}.go`.
  - [ ] Vérifier le passage : `go test -count=1 ./tests/runner/...` et `(cd cockpit && go test -count=1 ./internal/config/...)`.
  - [ ] Vérifier la couverture `> 90,0 %` sur `cockpit/internal/config` avec suppression garantie du profil même en cas d'échec (`HYG-02`, `D-08`) : `(cd cockpit && trap 'rm -f coverage.out' EXIT && go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/config/... && go tool cover -func coverage.out)`.
  - [ ] Commiter : `git add tests/runner/ cockpit/internal/config/ && git commit -m "feat(cockpit,tests): register FibTitan targets, TitanCertDTO and string uint64 E-18"`.

---

#### `T3.2` — Adaptateur boîte noire `cockpit/internal/adapters/fibtitan`, normalisation `exitnorm.go` & `identities`

- **Objectif & IDs PRD** : piloter `FibTitan/build/fibtitan` exclusivement en boîte noire (`0 CU`), appliquer la politique par défaut `D-08` (`--format sci --json --cert-out <confined>` + `--spill-dir` confiné sous `fs.TmpDir()` purgé dans `defer`), convertir le JSON CLI (`uint64` natif) en `TitanCertDTO` (chaînes `E-18`), relayer la progression stderr en événements SSE `target.phase`/`target.progress`, normaliser les codes `ARC-07` et brancher `identities` sans fichier résiduel (`EF-14`, `ARC-07`, `D-08`, `E-18`, `SEC-CERT-01`, `SEC-CU-01`, `SEC-FS-01`, `ENF-11`).
- **Fichiers** :
  - `Create`: `cockpit/internal/adapters/fibtitan/adapter.go`
  - `Create`: `cockpit/internal/adapters/fibtitan/expert.go`
  - `Create`: `cockpit/internal/adapters/fibtitan/adapter_test.go`
  - `Modify`: `cockpit/internal/adapters/exitnorm.go` (`ModuleFibTitan`, `normalizeFibTitanExit`, `classifyFibTitanExit4`)
  - `Modify`: `cockpit/internal/adapters/exitnorm_test.go`
  - `Modify`: `cockpit/internal/adapters/identities/adapter.go` (`isLocalFibTitanTarget`, `fetchFibTitanTerm`)
  - `Modify`: `cockpit/internal/adapters/identities/adapter_test.go`
- **Interfaces** :
  - **Consumes** : `discovery.Service`, `fibcapi.FileStore`, `proc.CommandSpec`/`proc.RunStreamed`, contrat CLI `--json` M0 (§1.2, `T0.9` : `calc`, `list`, `doctor`, `plan`, `verify`), progression stderr `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms`.
  - **Produces** :
    - `fibtitan.NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter` et `NewAdapterWithRunner(..., run CommandRunner)` (injection déterministe pour tests `0 CU`).
    - `Execute(ctx, jobID, req config.RunRequest, target runner.TargetID, sink adapters.EventSink) config.TargetExecutionResult` :
      - Refuse immédiatement toute cible Colab (`config.IsColabTarget(target)`) avec `ErrColabDisabled` (`SEC-CU-01`).
      - Force `--format sci --json --cert-out <certsDir>/<jobID>-<target>.cert.json` lorsque `req.ExportBin == false` (`D-08`, `0 o` résiduel `.fibc` ; fichier `.cert.json <= 4 Kio` confiné dans `certs *os.Root`).
      - Crée un répertoire temporaire dédié `<tmpDir>/fibtitan-spill-<jobID>-<rand>` passé via `--spill-dir` (jamais fourni par HTTP `SEC-FS-01`) et le supprime inconditionnellement dans `defer os.RemoveAll(spillDir)` ; vérifie `disk_released == true` dans `CalcJSONReport`.
      - Exporte `--format bin -o <exportsDir>/<fileID>.fibc` (`-o` / `--output`, drapeau normatif `PRD.md` §7.2 & M0 `T0.9`, jamais `--out`) uniquement si `req.ExportBin == true` (opt-in explicite) ; rejette `req.ExportZstd == true` (`ErrUsage`).
      - Parse les lignes stderr `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` et publie `sink.Publish(jobID, "target.phase", ...)` et `sink.Publish(jobID, "target.progress", ...)`.
      - Parse `CalcJSONReport` (`n`, `engine`, `regime`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `sci`, `sci_precision`, `peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `disk_released`, `local_cu_cost`, `certificate`) ou `ListJSONReport` (`items`, `dag_nodes`, `peak_live_nodes`, `peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `disk_released`, `local_cu_cost`), convertit les compteurs/indices/tailles/résidus `uint64` via `config.FormatUint64Decimal` (`E-18`) et `low_limbs`/`top_limbs` en hexadécimal `"0x..."` via `config.FormatUint64Hex` (cohérence `FibcFrameDTO`), sans jamais exposer `output_path`/`cert_path` hôtes en REST (`export_file_id`/`cert_file_id` confinés `SEC-FS-01`).
    - `Doctor(ctx) (FibTitanDoctorReport, error)` : invoque `fibtitan doctor --json` (`0 CU`), parse `DoctorJSONReport` (§1.2, `T0.9`) et expose en REST les champs sanitizés (tous `uint64` en `string` `E-18`, zéro chemin hôte brut `spill_dir`/`cpu_worker_path`/`cuda_worker_path` `SEC-FS-01`) : `os`, `arch`, `go_version`, `cpu_cores`, `ram_total_bytes`, `ram_avail_bytes`, `spill_fs`, `spill_fs_safe`, `disk_free_bytes`, `disk_usable_bytes`, `wsl2`, `wsl_mnt_c_free_bytes`, `disk_profile` (`"A"|"B"`), `has_gpu`, `gpu_name`, `gpu_vram_total_bytes`, `gpu_vram_free_bytes`, `cpu_worker_ok`, `cuda_worker_ok`, `local_cu_cost` (`"0"`), `warnings`.
    - `Plan(ctx, req FibTitanPlanRequest) (FibTitanPlanReport, error)` : invoque `fibtitan plan <N> --engine <e> --compact <c> --json`, parse `ExecutionPlan` (§1.2, `T0.6`, `T0.9`) et renvoie tous les `uint64` en `string` (`E-18`) : `n`, `regime` (`"R0"|"R1"|"R2"|"R3"`), `engine`, `strategy`, `bitlen`, `limbs`, `result_bytes`, `leaf_limbs`, `leaf_ntt_len`, `toom_chain` (`[]int`), `compact_root` (`0|2|3`), `ram_mode`, `peak_ram_bytes`, `peak_disk_bytes`, `ram_avail_bytes`, `disk_free_bytes`, `disk_usable_bytes`, `disk_profile`, `probe_invoked`, `local_cu_cost` (`"0"`), `ok`, `reason`.
    - `VerifyFile(ctx, filePath string, parity, noFibCPU bool) (FibTitanVerifyOutput, error)` : rejette explicitement `parity || noFibCPU` (`ErrUsage`, car `fibtitan verify` n'accepte pas `--parity`/`--no-fibcpu`), invoque `fibtitan verify <filePath> --json` (avec `--verify-pubkey` si configuré côté serveur), parse `VerifyJSONReport` (§1.2, `T0.9`, `T1.10`) : `status` (`"VERIFIED_END_TO_END"` vs `"CERT_CONSISTENT_NOT_E2E_PROOF"`), `target_kind` (`"fibc"|"cert"`), `verified`, `items`, `n`, `bitlen`, `limbs` (chaînes `E-18`), `fibc_sha256`, `sci`, `cert_version`, `challenge_primes_count`, `merkle_root_sha256` (`string`, `omitempty`), `merkle_verified`, `ed25519_verified`, `parent_cassini_ok` (`*bool`, `omitempty` — renseigné uniquement sur `target_kind == "cert"`, jamais codé en dur sur `"fibc"` `E-01`), `step_mod_ok` (`*bool`, `omitempty` — idem `E-01`), `verify_ms`, `notice`, et fixe `end_to_end_proof: status == "VERIFIED_END_TO_END"` (`SEC-CERT-01`, jamais `true` sur `.cert.json` seul).
    - `exitnorm.NormalizeExit(ModuleFibTitan, code, stderr, subcmd)` : `0 -> OK`, `2 -> ErrUsage`, `3 -> ErrVerifyFailed`, `4 -> ErrBinaryMissing | ErrPreflightRAM | ErrPreflightVRAM | ErrPreflightDisk | ErrRuntimeIO`, `5 -> ErrTimeout | ErrCanceled`, `130 -> ErrCanceled`.
- **Étapes TDD** :
  - [ ] Écrire `cockpit/internal/adapters/fibtitan/adapter_test.go`, compléter `exitnorm_test.go` et `identities/adapter_test.go` couvrant : défaut `--format sci --json --cert-out` + purge `spillDir` même en cas d'erreur/timeout (`D-08`), conversion `TitanCertDTO` `> 2^53 - 1` (`E-18`), rejet cible Colab (`SEC-CU-01`), parsing `PROGRESS` -> SSE `target.phase`/`target.progress`, `VerifyFile` distinguant `CERT_CONSISTENT_NOT_E2E_PROOF` (`end_to_end_proof=false`) de `VERIFIED_END_TO_END` (`SEC-CERT-01`), matrice complète `ARC-07` (`0/2/3/4/5/130`), et `fetchFibTitanTerm` avec `0` fichier temporaire laissé après retour.
  - [ ] Vérifier l'échec initial : `(cd cockpit && go test ./internal/adapters/...)`.
  - [ ] Implémenter `fibtitan/{adapter,expert}.go`, `exitnorm.go` et `identities/adapter.go`.
  - [ ] Vérifier le passage et la couverture `> 90,0 %` avec purge garantie (`HYG-02`, `D-08`) : `(cd cockpit && trap 'rm -f coverage.out' EXIT && go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/adapters/fibtitan/... ./internal/adapters ./internal/adapters/identities/... && go tool cover -func coverage.out)`.
  - [ ] Commiter : `git add cockpit/internal/adapters/ && git commit -m "feat(cockpit): add FibTitan black-box adapter, ARC-07 exitnorm and identities support"`.

---

#### `T3.3` — Découverte, Confinement `os.Root`, Pré-vol, Ordonnanceur & Persistance

- **Objectif & IDs PRD** : intégrer `FibTitan` dans les cinq services cœur du backend (`discovery`, `fibcapi`, `preflight`, `scheduler`, `store`) en préservant `0 CU`, confinement `os.Root`, profils disque A/B, plafond timeout 8 h pour les calculs OOC locaux et parité stricte `JSONLStore`/`SQLiteStore` (`EF-14`, `D-08`, `D-09`, `SEC-CU-01`, `SEC-EXEC-01`, `SEC-FS-01`, `ENF-11`).
- **Fichiers** :
  - `Modify`: `cockpit/internal/discovery/discovery.go` (`probeFibTitan`) & `build.go` (`BuildCommandSpecs` `FibTitan`, 0 shell)
  - `Modify`: `cockpit/internal/fibcapi/files.go` (`ScopeFibTitanContracts`, `certs *os.Root`, `CertsDir`, `OpenCert`, `WriteCert`)
  - `Modify`: `cockpit/internal/preflight/{preflight,rules_d2,estimator}.go`
  - `Modify`: `cockpit/internal/scheduler/{scheduler,job,benchmark}.go`
  - `Modify`: `cockpit/internal/store/{jsonl,sqlite}.go`
  - `Test`: `discovery_test.go`, `files_test.go`, `preflight_test.go`, `scheduler_test.go`, `jsonl_test.go`, `sqlite_test.go`
- **Interfaces** :
  - **Consumes** : `config.FibTitanOptions`, `config.TargetColabFibTitanCUDA`, `config.ErrPreflightDisk`, `runner.FibTitan*`.
  - **Produces** :
    - `discovery`: détection `fibtitan:inproc` (binaire Go `FibTitan/build/fibtitan(.exe)`), `fibtitan:cpu` (`fibtitan-cpu` ELF Linux/WSL2), `fibtitan:cuda` (`fibtitan-cuda` ELF + GPU NVIDIA), `fibtitan:colab:cuda` (exposé uniquement si `ColabEnabled == true`, jamais au démarrage `0 CU`). Build sans shell via `proc.CommandSpec` (`go build -trimpath`, `make -C FibTitan build-cpu`, `make -C FibTitan build-cuda`).
    - `fibcapi.FileStore`:
      - Lecture seule `ScopeFibTitanContracts = "fibtitan-contracts"` (`FibTitan/contracts/`).
      - Écriture confinée `certs *os.Root` sur `.cockpit-data/certs/` (`0700`) ; `WriteCert(fileID string, data []byte) error` (valide `fileID` + `len(data) <= 4096` + `Lstat`/`os.SameFile` anti-symlink) ; `OpenCert(fileID string) (*os.File, error)`.
    - `preflight`:
      - Rejette `ExportZstd == true` si une cible `fibtitan:*` est présente (`ErrUsage`).
      - Valide `FibTitanOptions` : `challenge_primes ∈ [16,32]`, `leaf_limbs == 0 || >= 32`, `compact ∈ {"","auto","off","sb2","sb3"}`, `checkpoint_policy ∈ {"","off","auto","half","quarter","all"}`, `merkle_chunk` puissance de 2 dans `[1<<20, 64<<20]`.
      - Contrôle disque dynamique : Profil A (`~412 Gio` libre requis pour `F(2,42T)` / `compact=auto|sb2`) vs Profil B (`>= 515 Gio` requis pour `F(3,21T)` (`> 2,42T`) ou `compact=off`), renvoie `ErrPreflightDisk` avec `SuggestedActions: [ErrorActionEnableCompactSB2, ErrorActionReduceN]` si insuffisant.
      - Pour `fibtitan:colab:cuda` : double barrière `SEC-CU-01` (`cfg.ColabEnabled && req.FibTitan.Colab.ConfirmedCUOptIn`), rejet dur `N >= 2_000_000_000_000` (`>= 2T` sur `/tmp` standard -> `ErrPreflightDisk`), rejet dur `req.ExportBin == true` (`ErrUsage`, mode `sci <= 4 Kio` obligatoire), verrous `gpuColabMu`.
      - Pour `fibtitan:cuda` : verrous `gpuLocalMu` + `heavyRamMu` (si `N >= 10B`) ; `fibtitan:cpu`/`inproc` : `cpuSlots` + `heavyRamMu` (si `N >= 10B`).
    - `scheduler`: `maxExtendedLocalTimeoutSec = 28800` (8 h) lorsque le job cible `fibtitan:{cpu,cuda,inproc}` ; `ShouldRunTargetsSerially` et `hasCUDA` incluent `runner.FibTitanCUDA` ; `BenchmarkRequest.FibTitan` propagé.
    - `store` (`JSONLStore` & `SQLiteStore`): `canonicalScales` enrichi avec `250B`, `500B`, `1T`, `2T` ; `isColabJob` inclut `req.FibTitan.Colab` et `"fibtitan"` ; `StorageUsage` et `Purge` incluent la catégorie `"certs"` (`.cockpit-data/certs/`).
- **Étapes TDD** :
  - [ ] Écrire les tests qui échouent dans les 6 fichiers `*_test.go` couvrant : `probeFibTitan` + `BuildCommandSpecs` sans shell, `WriteCert`/`OpenCert` rejetant `> 4096 o` et symlinks, rejet pré-vol `>= 2T` sur Colab (`ErrPreflightDisk`), rejet `--zstd` sur `FibTitan`, rejet `export_bin` sur `fibtitan:colab:cuda`, timeout `28800 s` `FibTitan` vs `3600 s` autres moteurs, parité `JSONLStore`/`SQLiteStore` sur `250B..2T` et purge `"certs"`.
  - [ ] Vérifier l'échec initial : `(cd cockpit && go test ./internal/discovery/... ./internal/fibcapi/... ./internal/preflight/... ./internal/scheduler/... ./internal/store/...)`.
  - [ ] Implémenter les évolutions dans les 5 paquets.
  - [ ] Vérifier le passage et la couverture `> 90,0 %` sur les fonctions ajoutées/modifiées avec purge garantie (`HYG-02`, `D-08`) : `(cd cockpit && trap 'rm -f coverage.out' EXIT && go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/discovery/... ./internal/fibcapi/... ./internal/preflight/... ./internal/scheduler/... ./internal/store/... && go tool cover -func coverage.out)`.
  - [ ] Commiter : `git add cockpit/internal/discovery/ cockpit/internal/fibcapi/ cockpit/internal/preflight/ cockpit/internal/scheduler/ cockpit/internal/store/ && git commit -m "feat(cockpit): wire FibTitan into discovery, os.Root certs, preflight, scheduler and store"`.

---

#### `T3.4` — API HTTP/SSE, Câblage `cmd/cockpit/main.go` & Invariants AST (`cockpit/internal/invariants_test.go`)

- **Objectif & IDs PRD** : exposer les endpoints REST/ticket `FibTitan`, étendre `POST /api/v1/fibc/verify`, câbler le binaire `cockpit` et durcir les 6 invariants AST statiques pour couvrir `FibTitan` (`EF-14`, `SEC-CERT-01`, `SEC-CU-01`, `SEC-FS-01`, `SEC-EXEC-01`, `ENF-11`).
- **Fichiers** :
  - `Create`: `cockpit/internal/api/handlers_fibtitan.go`, `cockpit/internal/api/handlers_fibtitan_test.go`
  - `Modify`: `cockpit/internal/api/server.go`, `tickets.go`, `handlers_fibc.go`, `handlers_runs.go`
  - `Modify`: `cockpit/cmd/cockpit/main.go`
  - `Modify`: `cockpit/internal/invariants_test.go`
  - `Test`: `cockpit/internal/api/handlers_fibtitan_test.go`, `cockpit/internal/api/api_test.go`, `cockpit/internal/invariants_test.go`, `cockpit/cmd/cockpit/main_test.go`
- **Interfaces** :
  - **Consumes** : `fibtitan.Adapter`, `colab.Service`, `fibcapi.FileStore`, `scheduler.Scheduler`.
  - **Produces** :
    - Interface `api.FibTitanExpert`:
      ```go
      type FibTitanExpert interface {
          Doctor(ctx context.Context) (fibtitan.DoctorReport, error)
          Plan(ctx context.Context, req fibtitan.PlanRequest) (fibtitan.PlanReport, error)
          VerifyFile(ctx context.Context, filePath string, parity, noFibCPU bool) (fibtitan.VerifyOutput, error)
      }
      ```
    - Routes HTTP enregistrées dans `server.go` (`registerRoutes`) :
      1. `GET /api/v1/fibtitan/doctor` -> `200 OK` JSON `DoctorReport` (`0 CU`, en-tête `X-Cockpit-Token` requis, chemins hôtes omis `SEC-FS-01`).
      2. `POST /api/v1/fibtitan/plan` -> `200 OK` JSON `PlanReport` (validation `N <= 2.5e18`, `compact`, `engine`, zéro chemin hôte accepté `SEC-FS-01`).
      3. `GET /api/v1/fibtitan/certs/{fileId}` -> `[ticket]` (usage unique 30 s ajouté dans `tickets.go:isTicketProtectedRoute`, `Content-Type: application/json`, `Cache-Control: no-store`, lu depuis `s.deps.Files.OpenCert(fileId)`).
      4. `POST /api/v1/fibtitan/colab/probe` -> `200 OK` JSON `FibTitanColabProbeReport` (strictement gardé par double barrière `SEC-CU-01` `cfg.ColabEnabled && req.ConfirmedCUOptIn`, délègue à `s.deps.Colab.ProbeColabHost`, `< 0,15 CU`, renvoie `403 ERR_COLAB_DISABLED` sinon).
      5. `POST /api/v1/fibc/verify` -> accepte `verifier: "fibtitan"` en plus de `"fibgpu"` et `"fibcpugpu"`, ainsi que `source: "fibtitan_contracts"` (et `certs` pour vérification honnête d'un `.cert.json` `SEC-CERT-01`) ; lorsque `verifier == "fibtitan"` et `req.Parity || req.NoFibCPU`, renvoie explicitement `422 Unprocessable Entity` (`config.ErrUsage`, car `fibtitan verify` ne supporte pas `--parity`/`--no-fibcpu`).
    - `cmd/cockpit/main.go`: instancie `fibTitanAdapter := fibtitan.NewAdapter(disc, fileStore)`, injecte `FibTitanExpert: fibTitanAdapter`, route `runner.FibTitanCPU`, `runner.FibTitanCUDA`, `runner.FibTitanInproc` dans `targetExec` et étend `hasOptIn` avec `config.IsFibTitanColabTarget(target) && req.FibTitan != nil && req.FibTitan.Colab != nil && req.FibTitan.Colab.ConfirmedCUOptIn`.
    - `cockpit/internal/invariants_test.go`:
      - `TestNoNeighborInternalImports` ajoute `"github.com/agbruneau/Fibonacci/FibTitan"` dans `forbiddenPrefixes`.
      - `TestZeroCULocalPaths` et `TestNoHybridFlagOutsideColab` inspectent automatiquement `cockpit/internal/adapters/fibtitan/` et garantissent zéro import `internal/colab` et zéro flag `--target colab`/`--target hybrid` hors `cockpit/internal/colab/`.
- **Étapes TDD** :
  - [ ] Écrire `cockpit/internal/api/handlers_fibtitan_test.go` testant : `GET /api/v1/fibtitan/doctor`, `POST /api/v1/fibtitan/plan` (valide + rejet `N` invalide + rejet champ inconnu/chemin hôte), `POST /api/v1/downloads/ticket` + `GET /api/v1/fibtitan/certs/{fileId}` (ticket valide, réutilisation refusée `401`, traversal `..` refusé `404`/`403`), `POST /api/v1/fibtitan/colab/probe` (`403 ERR_COLAB_DISABLED` sans double opt-in, `200 OK` avec stub), `POST /api/v1/fibc/verify` avec `verifier: "fibtitan"` (rejet `422 ErrUsage` si `parity || no_fibcpu`, statut `CERT_CONSISTENT_NOT_E2E_PROOF` sur `.cert.json` et `VERIFIED_END_TO_END` sur `.fibc`, `parent_cassini_ok`/`step_mod_ok` absents sur `"fibc"` `E-01`), et test `TestNoNeighborInternalImports` vérifiant le rejet d'un import fictif `Fibonacci/FibTitan/internal/...`.
  - [ ] Vérifier l'échec initial : `(cd cockpit && go test ./internal/api/... ./internal/ ./cmd/cockpit/...)`.
  - [ ] Implémenter `handlers_fibtitan.go`, mettre à jour `server.go`, `tickets.go`, `handlers_fibc.go`, `handlers_runs.go`, `cmd/cockpit/main.go` et `invariants_test.go`.
  - [ ] Vérifier le passage et la couverture `> 90,0 %` sur `handlers_fibtitan.go` et les invariants AST avec purge garantie (`HYG-02`, `D-08`) : `(cd cockpit && trap 'rm -f coverage.out' EXIT && go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/api/... ./internal/ ./cmd/cockpit/... && go tool cover -func coverage.out)`.
  - [ ] Commiter : `git add cockpit/internal/api/ cockpit/cmd/cockpit/ cockpit/internal/invariants_test.go && git commit -m "feat(cockpit): expose FibTitan REST/ticket routes, main wiring and AST invariants"`.

---

#### `T3.5` — Extension Opt-In Google Colab isolée (`cockpit/internal/colab/fibtitan.go`)

- **Objectif & IDs PRD** : implémenter l'extension Google Colab strictement isolée dans `cockpit/internal/colab/` (`0 CU` local intact), avec préalable sonde live `< 0,15 CU`, table Datacenter `B_leaf_GPU` (`D-02`), mode `sci` exclusif (`<= 4 Kio`, `0` `.fibc` WAN, `0` spill `GDrive`), rejet dur `>= 2T` (`exit 4`), clé Ed25519 éphémère RAM de session (`D-03`), niche `F(250B)..F(500B)` (`100 %` RAM `0-spill`), `F(1T)` conditionnel sonde `/tmp >= 197 Gio`, double certification `sm_120 × sm_80`, purge `/tmp` + `SessionGuard.Close()` immédiat, résilience `R-08` (blocage `/tmp` `~166–226 Gio`, expiration proxy SSH `50/60 min`, préemption de VM, `HTTP 503` `G4`/`H100`) et vérification locale `fibtitan verify` à `0 CU` (`EF-14`, `D-02`, `D-03`, `D-08`, `SEC-CERT-01..03`, `SEC-CU-01`, `R-02`, `R-05`, `R-07`, `R-08`, `ENF-11`).
- **Fichiers** :
  - `Create`: `cockpit/internal/colab/fibtitan.go`
  - `Create`: `cockpit/internal/colab/fibtitan_test.go`
  - `Create`: `cockpit/internal/colab/budget_test.go` (nouveau fichier sur HEAD)
  - `Modify`: `cockpit/internal/colab/adapter.go` (`ServiceOptions.FibTitanBin`, `FibTitanBinaryPath`, délégation `RunFibTitan` / `RunFibTitanBench`)
  - `Modify`: `cockpit/internal/colab/budget.go` (nouvelle constante `HardMaxCUA100` pour campagnes `> 10 min`, conservation `25/30 CU`)
  - `Test`: `cockpit/internal/colab/fibtitan_test.go`, `cockpit/internal/colab/budget_test.go`
- **Interfaces** :
  - **Consumes** : `colab.Service`, `colab.CommandRunner`, `colab.SessionMonitor`, `colab.BudgetGuard`, `config.FibTitanOptions`, `config.ColabRunOptions`, binaire local `fibtitan` (`0 CU` pour `verify`).
  - **Produces** :
    - Table normative Datacenter `B_leaf_GPU` (`D-02`, `ResolveDatacenterLeafProfile(gpuName string, vramMiB int) DatacenterLeafProfile`) :
      - `L4` (`24 Go`) -> `LeafLimbs = 5 << 26` (`2,50 Gio`)
      - `A100-40GB` (`40 Go`) -> `LeafLimbs = 1 << 29` (`4,00 Gio`)
      - `A100-80GB` / `H100-80GB` (`80 Go`) -> `LeafLimbs = 1 << 30` (`8,00 Gio`)
      - `G4` (`96 Go`) -> `LeafLimbs = 5 << 28` (`10,00 Gio`)
    - Constantes normatives :
      - `FibTitanColabMaxN uint64 = 1_999_999_999_999` (rejet dur `>= 2_000_000_000_000` -> `ErrPreflightDisk`, `exit 4`, jamais de spill sur `GDrive`).
      - `FibTitanColab1TMinTmpBytes uint64 = 197 << 30` (`197 Gio` requis sur `/tmp` pour autoriser `F(1T)` conditionnel).
      - `FibTitanColab1TMinRWBytesPerSec uint64 = 2 << 30` (`>= 2 Go/s` R+W requis pour autoriser `F(1T)` conditionnel).
      - `FibTitanColabMaxRepatriatedBytes = 4096` (`<= 4 Kio` par `.cert.json`, `0` `.fibc` WAN).
      - `FibTitanColabProbeMaxCU = 0.15` (`< 0,15 CU` pour la sonde préalable).
    - `ProbeColabHost(ctx, cfg config.ColabConfig, opts config.ColabRunOptions) (FibTitanColabProbeReport, error)` :
      - Exige double opt-in `SEC-CU-01` + budget `BudgetGuard.Check`.
      - Mesure sur la VM distante (`df -B1 /tmp`, type FS `overlay`/`ext4`/`tmpfs`, test `fallocate(PUNCH_HOLE)`, détection `io_uring`/`O_DIRECT`, benchmark séquentiel R+W `2–4 Gio` immédiatement purgé sur `/tmp`).
      - Détermine `Supports1T bool`, `Supports250B500BRAMOnly bool`, `LeafProfile DatacenterLeafProfile`, `CUDelta float64` (`< 0,15 CU`).
    - `SessionKeyPair` (`D-03`) : `GenerateEphemeralSessionKey() (pubHex string, priv ed25519.PrivateKey, zeroize func())` : générée en RAM uniquement (`crypto/ed25519`), clé publique publiée à l'ouverture de session, clé privée transmise exclusivement via stdin/descripteur mémoire (zéro écriture disque local ou distant), effacée (`clear(priv)`) dans `defer zeroize()`.
    - `RunFibTitan(ctx, jobID string, req config.RunRequest, cfg config.ColabConfig, cumulatedCU float64, sink EventSink) (config.TargetExecutionResult, error)` :
      - Vérifie double barrière `SEC-CU-01`, `BudgetGuard.Check` (`25/30 CU` + `HardMaxCUA100`), rejette `N >= 2T` (`exit 4` / `ErrPreflightDisk`), rejette `req.ExportBin == true` (`ErrUsage`).
      - Si `N > 500_000_000_000` (`> 500B`), exige un `FibTitanColabProbeReport` valide prouvant `/tmp >= 197 Gio` et débit R+W `>= 2 Go/s` (sinon rejet `ErrPreflightDisk`).
      - Transfère `--leaf-limbs <B_leaf_GPU>` (`D-02`), `--format sci --json --cert-out /tmp/fibtitan-<jobID>.cert.json`, rapatrie **uniquement** le `.cert.json` (`<= 4096 o`), purge `/tmp` et déclenche `SessionGuard.Close()` / `colab stop-all` dans un `defer` inconditionnel (y compris en cas d'annulation `ctx.Done()` ou d'erreur).
      - Exécute ensuite **localement à `0 CU`** `fibtitan verify <localCertPath> --verify-pubkey <pubHex> --json` et, en cas de double certification `sm_120 × sm_80`, compare `boundary_sha256`, `sci` et les `16..32` résidus modulaires avec la référence locale.
      - Suit l'âge de session via `SessionMonitor` (alerte proxy à `50/60 min`, `ProxyExpiryWarningSec = 3000`) et gère explicitement `R-08` : détection `HTTP 503` / indisponibilité `G4`/`H100` (`ErrColabRateLimit` avec suggestion repli `A100`), détection préemption VM / coupure SSH (`ErrRuntimeIO` + `stop-all` immédiat) et blocage `/tmp` Colab `~166–226 Gio` (`ErrPreflightDisk`).
- **Étapes TDD** :
  - [ ] Écrire `cockpit/internal/colab/fibtitan_test.go` et `cockpit/internal/colab/budget_test.go` avec `CommandRunner` injecté (`0 CU`) vérifiant : (1) table `ResolveDatacenterLeafProfile` (`L4`, `A100-40GB`, `A100-80GB`, `H100`, `G4`), (2) `ProbeColabHost` mesurant `df -B1 /tmp`, `overlay`, `io_uring`/`O_DIRECT`/`PUNCH_HOLE`, R+W `2–4 Gio` et refusant `F(1T)` si `/tmp < 197 Gio` ou R+W `< 2 Go/s`, (3) rejet dur `N = 2_000_000_000_000` (`exit 4` / `ErrPreflightDisk`), (4) rejet dur `ExportBin = true` (`0` `.fibc` WAN), (5) rejet rapatriement `> 4096 o`, (6) clé Ed25519 éphémère zéroïsée en `defer` (vérification `bytes.Equal(priv, zeros)` + 0 fichier créé dans `t.TempDir()`), (7) purge `/tmp` + `stop-all` exécutés même sur erreur distante, préemption VM ou annulation contexte (`R-08`), (8) normalisation `HTTP 503` sur `G4`/`H100` vers `ErrColabRateLimit` (`R-08`), (9) vérification locale `fibtitan verify --verify-pubkey` à `0 CU` + double certification `sm_120 × sm_80`, (10) détection `EXT-02.4` (`DetectEXT024`), nouvelle constante `HardMaxCUA100`, garde `25/30 CU` et alerte proxy `50/60 min`.
  - [ ] Vérifier l'échec initial : `(cd cockpit && go test ./internal/colab/...)`.
  - [ ] Implémenter `cockpit/internal/colab/fibtitan.go`, mettre à jour `adapter.go` et `budget.go`.
  - [ ] Vérifier le passage, les invariants AST (`TestZeroCULocalPaths` & `TestNoHybridFlagOutsideColab`) et la couverture `> 90,0 %` avec purge garantie (`HYG-02`, `D-08`) : `(cd cockpit && trap 'rm -f coverage.out' EXIT && go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/colab/... ./internal/ && go tool cover -func coverage.out)`.
  - [ ] Commiter : `git add cockpit/internal/colab/ && git commit -m "feat(cockpit/colab): add isolated opt-in FibTitan Colab runner, probe, B_leaf_GPU and ephemeral Ed25519"`.

---

#### `T3.6` — Contrats TypeScript, Client API, Hooks & Bibliothèques (`cockpit/web/src/`)

- **Objectif & IDs PRD** : aligner 100 % des types TypeScript (`ES2023`), client REST/ticket, calcul O(1) `BigInt` sans perte (`E-18`/`CKP-FE-06`), routeur `#experts/fibtitan`, export académique et scénarios guidés `0 CU` (`EF-14`, `CKP-FE-06`, `E-18`, `D-08`, `SEC-CERT-01`, `ENF-09`, `ENF-11`).
- **Fichiers** :
  - `Modify`: `cockpit/web/src/types/api.ts`, `cockpit/web/src/types/sse.ts`
  - `Modify`: `cockpit/web/src/api/client.ts`
  - `Modify`: `cockpit/web/src/lib/{hashRouter,indicatorsO1,academicExport,validators,format,guidedScenarios}.ts`
  - `Modify`: `cockpit/web/src/hooks/useEnv.tsx`
  - `Test`: `cockpit/web/src/__tests__/{indicatorsO1.test.tsx,academicExport.test.ts,validatorsAndFormat.test.ts,apiAndSse.test.ts,stateAndRouting.test.tsx}`
- **Interfaces** :
  - **Consumes** : routes HTTP/SSE Go (`T3.1`–`T3.4`).
  - **Produces** :
    - `TargetID` inclut `"fibtitan:cpu" | "fibtitan:cuda" | "fibtitan:inproc" | "fibtitan:colab:cuda"` (`20 -> 24` cibles).
    - `ALL_ERROR_CODES` inclut `"ERR_PREFLIGHT_DISK"` (`22 -> 23`) ; `ALL_ERROR_ACTION_IDS` inclut `"enable_compact_sb2"` (`16 -> 17`).
    - `IndicatorsO1.estimated_digits: string` (plus jamais `number` `E-18`). `computeIndicatorsO1Fallback` calcule `((bitBig - 1n) * LOG10_TWO_Q64) >> 64n` + `1n` et retourne `.toString()` sans conversion `Number(...)` sur la valeur retournée (uniquement pour le taux flottant `digits_per_sec`).
    - Interfaces TS `FibTitanOptions`, `TitanCertDTO` (incluant `protocol_version: number` et `low_limbs`/`top_limbs: string[]` hex `"0x..."`), `FibTitanDoctorReport`, `FibTitanPlanRequest`, `FibTitanPlanReport`, `FibTitanVerifyOutput` (`status: "CERT_CONSISTENT_NOT_E2E_PROOF" | "VERIFIED_END_TO_END"`, `end_to_end_proof: boolean`, `merkle_root_sha256?: string`, `parent_cassini_ok?: boolean`, `step_mod_ok?: boolean`).
    - `client.ts`: `getFibTitanDoctor()`, `planFibTitan(req)`, `downloadFibTitanCert(fileId)` (via `requestDownloadTicket("/api/v1/fibtitan/certs/" + encodeURIComponent(fileId))`, jamais `X-Cockpit-Token` en URL `SEC-NET-02`), `probeFibTitanColab(req)` (`POST /api/v1/fibtitan/colab/probe`), `verifyFibc` acceptant `verifier: "fibtitan"`.
    - `validators.ts`: `FIBTITAN_MAX_INDEX = 2_500_000_000_000_000_000n` (`validateFibTitanOptions`).
    - `format.ts`: réutilisation stricte de `formatUint64Grouped(n: string)` existant (ligne 41, zéro doublon) + tests sur entiers `> 2^53 - 1` (`E-18`).
    - `academicExport.ts`: étendre `isColabOrHybridTarget` (ligne 25 : ajouter `id.startsWith("fibtitan:colab:")` afin que `guidedScenarios.ts` n'expose jamais `fibtitan:colab:cuda` en local), `TARGET_SHORT_LABELS` (ligne 33 : 4 cibles `fibtitan:*`), `formatCompactScale` (ligne 185 : ajout suffixe `T` `>= 1_000_000_000_000n`), et colonnes/métadonnées `TitanCert v1.1`.
    - `guidedScenarios.ts`: renommer/étendre `FOUR_APPROACH_PREFERENCES` -> `FIVE_APPROACH_PREFERENCES` (ligne 48), ajouter `fibtitan:{cuda,cpu,inproc}` dans `HIGH_SCALE_CANDIDATES` et `LIST_LOCAL_CANDIDATES`, et ajouter le scénario `fibtitan-local-cert-0cu` (`fibtitan:inproc`, `format: "sci"`, `0 CU`, `0 o` résiduel `D-08`).
    - `useEnv.tsx`: `stripColabFromLocalPreset` nettoie `fibtitan:colab:*` et `fibtitan.colab` ; `openColabReplayPreset` route vers `expertTab = "fibtitan"`.
- **Étapes TDD** :
  - [ ] Mettre à jour les tests Vitest (`indicatorsO1.test.tsx`, `academicExport.test.ts`, `validatorsAndFormat.test.ts`, `apiAndSse.test.ts`, `stateAndRouting.test.tsx`) avec assertions : `computeIndicatorsO1Fallback` sur `N = "100000000000000000"` (`bitlen > 2^53`) renvoie une chaîne exacte sans arrondi IEEE-754 (`E-18`), `formatUint64Grouped("9007199254740993")` conserve le chiffre final `3`, `isColabOrHybridTarget("fibtitan:colab:cuda") === true`, `formatCompactScale("2000000000000") === "2T"`, `downloadFibTitanCert` passe par `POST /api/v1/downloads/ticket`, `parseHashRoute("#experts/fibtitan")` -> `{ view: "experts", expertTab: "fibtitan" }`, `stripColabFromLocalPreset` supprime `fibtitan:colab:cuda`, `guidedScenarios` sélectionne `5` approches locales sans aucune cible Colab.
  - [ ] Vérifier l'échec initial : `(cd cockpit/web && npm run typecheck; npx vitest run src/__tests__/indicatorsO1.test.tsx src/__tests__/academicExport.test.ts src/__tests__/validatorsAndFormat.test.ts src/__tests__/apiAndSse.test.ts src/__tests__/stateAndRouting.test.tsx)`.
  - [ ] Implémenter les évolutions dans `types/`, `api/client.ts`, `lib/` et `hooks/useEnv.tsx`.
  - [ ] Vérifier le passage `tsc --noEmit` + Vitest ciblé (zéro `@ts-ignore` / `@ts-expect-error` / `eslint-disable`).
  - [ ] Commiter : `git add cockpit/web/src/types/ cockpit/web/src/api/ cockpit/web/src/lib/ cockpit/web/src/hooks/ cockpit/web/src/__tests__/ && git commit -m "feat(cockpit/web): add FibTitan TS contracts, BigInt E-18 indicators and client API"`.

---

#### `T3.7` — Design System CSS `@layer` (`Black Dark Blueprint`) & Composants partagés

- **Objectif & IDs PRD** : ajouter l'accent sémantique `FibTitan` conforme WCAG AA `>= 4,5:1` / AAA `>= 7,0:1` dans la cascade `@layer` stricte, maintenir **`0` prop `style={{...}}`** dans `cockpit/web/src/**/*.tsx` (`AGENTS.md`), et étendre `StatusBadge`, `JobsDrawer` et `ErrorActionBanner` (`EF-14`, `SEC-CERT-01`, `ENF-09`, `ENF-11`).
- **Fichiers** :
  - `Modify`: `cockpit/web/src/styles/tokens.css`, `cockpit/web/src/styles/components.css`
  - `Modify`: `cockpit/web/src/components/{StatusBadge,JobsDrawer,ErrorActionBanner}.tsx`
  - `Test`: `cockpit/web/src/__tests__/tokensAndConfig.test.ts`, `cockpit/web/src/__tests__/components.test.tsx` (Create si absent ou extension test composants existant)
- **Interfaces** :
  - **Consumes** : `ErrorCode`, `ErrorActionId`, `JobRecord`, `TargetID`.
  - **Produces** :
    - Tokens CSS dans `@layer tokens` (`tokens.css`) :
      - Mode sombre standard : `--accent-titan: #FB923C;` ; `--accent-titan-text: #FDBA74;` (contraste `9,87:1` sur `#171E2E`, `>= 4,5:1` AA) ; `--accent-titan-soft: rgba(251, 146, 60, 0.13);`.
      - Mode `[data-theme="high-contrast"]` : `--accent-titan: #FDBA74;` ; `--accent-titan-text: #FED7AA;` (contraste `13,61:1` sur `#141414`, `>= 7,0:1` AAA) ; `--accent-titan-soft: rgba(253, 186, 116, 0.16);`.
    - Styles dans `@layer components` (`components.css`) : `.badge--titan`, `.badge--cert-consistent` (couleur neutre/ambre informative distincte d'emerald `VERIFIED_END_TO_END`), `.titan-plan-grid`, `.titan-cert-card`, `.titan-colab-card`, compatibles `@media (forced-colors: active)`.
    - `StatusBadge`: variantes `"titan"` et `"cert_consistent"` ; interdit de mapper `CERT_CONSISTENT_NOT_E2E_PROOF` sur le ton `"success"` / libellé `"VERIFIED"` (`SEC-CERT-01`).
    - `JobsDrawer`: route les jobs `fibtitan_plan`, `fibtitan_verify` et `fibtitan:colab:cuda` vers `#experts/fibtitan` ; `jobUsesColabTarget` détecte `fibtitan:colab:cuda`.
    - `ErrorActionBanner`: libellé et action dédiés pour `ERR_PREFLIGHT_DISK` et `enable_compact_sb2`.
- **Étapes TDD** :
  - [ ] Étendre `cockpit/web/src/__tests__/tokensAndConfig.test.ts` avec : vérification mathématique WCAG AA `>= 4,5:1` (`--accent-titan-text` sur `#111622` et `#171E2E`), WCAG AAA `>= 7,0:1` (`--accent-titan-text` HC sur `#0A0A0A` et `#141414`), garde AST/regex **`0` prop `style={{...}}`** sur `src/**/*.tsx`, zéro CDN, et tester `StatusBadge` / `JobsDrawer` / `ErrorActionBanner` sur `ERR_PREFLIGHT_DISK` et `cert_consistent`.
  - [ ] Vérifier l'échec initial : `(cd cockpit/web && npx vitest run src/__tests__/tokensAndConfig.test.ts)`.
  - [ ] Implémenter les ajouts dans `tokens.css`, `components.css`, `StatusBadge.tsx`, `JobsDrawer.tsx` et `ErrorActionBanner.tsx`.
  - [ ] Vérifier le passage : `(cd cockpit/web && npm run typecheck && npx vitest run src/__tests__/tokensAndConfig.test.ts)`.
  - [ ] Commiter : `git add cockpit/web/src/styles/ cockpit/web/src/components/ cockpit/web/src/__tests__/tokensAndConfig.test.ts && git commit -m "feat(cockpit/web): add Black Dark Blueprint FibTitan tokens and shared component support"`.

---

#### `T3.8` — Création de la vue experte `FibTitanExpertView.tsx` (`#experts/fibtitan`)

- **Objectif & IDs PRD** : construire la 6e vue experte dédiée à `FibTitan` (`doctor`, `plan` R0..R3 & Profils A/B, exécution défaut `D-08` `0 o` résiduel, inspecteur `TitanCert v1.1` / `verify` au statut honnête `SEC-CERT-01`, carte Colab opt-in `A100` gardée par `ColabConfirmModal`) sans aucun style inline JSX (`EF-14`, `D-02`, `D-03`, `D-08`, `E-18`, `SEC-CERT-01`, `SEC-CU-01`, `ENF-09`, `ENF-11`).
- **Fichiers** :
  - `Create`: `cockpit/web/src/views/FibTitanExpertView.tsx`
  - `Create`: `cockpit/web/src/__tests__/fibTitanExpert.test.tsx`
  - `Modify`: `cockpit/web/src/views/ExpertsView.tsx` (`5 -> 6` onglets : ajout `fibtitan`)
- **Interfaces** :
  - **Consumes** : `getFibTitanDoctor`, `planFibTitan`, `probeFibTitanColab`, `submitRun`, `verifyFibc`, `downloadFibTitanCert`, `ColabConfirmModal`, `StatusBadge`, `ErrorActionBanner`, `useEnv`.
  - **Produces** :
    - `export function FibTitanExpertView(): React.JSX.Element` composé de 5 sections accessibles (`<section aria-labelledby="...">`) :
      1. **Diagnostic matériel (`doctor`, `0 CU`)** : `os`/`arch`, `cpu_cores`, `ram_total_bytes`/`ram_avail_bytes` (`string`), `gpu_name`/`gpu_vram_free_bytes`, `wsl2`/`wsl_mnt_c_free_bytes` (`statfs("/mnt/c")`), `spill_fs`/`spill_fs_safe`, détection automatique **Profil A (`~412 Gio`)** vs **Profil B (`>= 515 Gio`)** (`disk_profile`), état des workers (`cpu_worker_ok`, `cuda_worker_ok`, `local_cu_cost: "0"`).
      2. **Planificateur de régime (`plan`, `0 CU`)** : saisie `N` (jusqu'à `2.5e18` validé `BigInt`), sélection `engine` (`auto|inproc|cpu|cuda`) et `compact` (`auto|off|sb2|sb3`), affichage du régime (`R0`..`R3`), `strategy`, `ram_mode`, `compact_root` (`0|2|3`), chaîne Toom (`toom_chain`), `leaf_limbs`, `leaf_ntt_len`, `peak_ram_bytes`, `peak_disk_bytes`, `disk_profile` (chaînes `E-18`) et `ok`/`reason`.
      3. **Exécution locale contrôlée (`0 CU`, défaut `D-08`)** : défaut verrouillé sur `--format sci` + `TitanCert v1.1` (`0 o` résiduel `.fibc`), case opt-in explicite « Exporter `.fibc` brut » (désactivée par défaut), case opt-in `keep_checkpoints` (désactivée par défaut), `challenge_primes` (`16..32`), `checkpoint_policy` (`off|auto|half|quarter|all`), suivi temps réel SSE `target.phase`/`target.progress`.
      4. **Inspecteur `TitanCert v1.1` & Vérification (`verify`)** : affichage intégral des champs chaînes (`n`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `sci`, `merkle_root_sha256`, `ed25519_pubkey`, `cert_sha256`), bouton téléchargement `[ticket]` (`.cert.json <= 4 Kio`), et affichage **strictement honnête** du verdict `verify` (`SEC-CERT-01`) :
         - Sur `.cert.json` seul : badge `"cert_consistent"` + mention explicite **`CERT_CONSISTENT_NOT_E2E_PROOF — Cohérence interne / signature OK, ne constitue pas une preuve de bout en bout sans le fichier .fibc`** (le mot `VERIFIED` seul n'apparaît jamais).
         - Sur `.fibc` complet : badge `"success"` + **`VERIFIED_END_TO_END`**.
      5. **Extension Google Colab Opt-In (`fibtitan:colab:cuda`)** : grisée/désactivée si `!colabEnabled` (`0 CU` strict) ; lorsque activée, affiche le profil `B_leaf_GPU` Datacenter (`L4`/`A100-40G`/`A100-80G`/`H100`/`G4`), le statut de la sonde préalable `< 0,15 CU`, les préconfigurations `F(250B)..F(500B)` (`100 %` RAM `0-spill`) et `F(1T)` (verrouillé si sonde `/tmp < 197 Gio`), bloque `>= 2T` côté client avec message explicite, et ouvre systématiquement `ColabConfirmModal` avant toute soumission.
- **Étapes TDD** :
  - [ ] Écrire `cockpit/web/src/__tests__/fibTitanExpert.test.tsx` couvrant : chargement `doctor` (Profil A/B), appel `plan` affichant `R2`/`R3` et `peak_disk_bytes > 2^53`, exécution par défaut (`format === "sci"`, `export_bin === false`, `keep_checkpoints === false`), téléchargement `[ticket]` du certificat, affichage verdict `CERT_CONSISTENT_NOT_E2E_PROOF` (assertion explicite `expect(screen.queryByText(/^VERIFIED$/)).toBeNull()`) vs `VERIFIED_END_TO_END`, garde Colab (`0 CU` désactivé -> bouton désactivé ; activé -> passage obligatoire par `ColabConfirmModal`, rejet `N >= 2T`).
  - [ ] Vérifier l'échec initial : `(cd cockpit/web && npx vitest run src/__tests__/fibTitanExpert.test.tsx)`.
  - [ ] Créer `cockpit/web/src/views/FibTitanExpertView.tsx` et brancher l'onglet `#experts/fibtitan` dans `ExpertsView.tsx` (zéro `style={{...}}`).
  - [ ] Vérifier le passage et la conformité `tokensAndConfig.test.ts` (`0` inline style) : `(cd cockpit/web && npm run typecheck && npx vitest run src/__tests__/fibTitanExpert.test.tsx src/__tests__/tokensAndConfig.test.ts)`.
  - [ ] Commiter : `git add cockpit/web/src/views/FibTitanExpertView.tsx cockpit/web/src/views/ExpertsView.tsx cockpit/web/src/__tests__/fibTitanExpert.test.tsx && git commit -m "feat(cockpit/web): add FibTitanExpertView (#experts/fibtitan) with honest SEC-CERT-01 UI"`.

---

#### `T3.9` — Extension des 7 vues existantes (`Dashboard`, `Studio*`, `Benchmarks`, `Conformance`, `FibcInspector`, `History`)

- **Objectif & IDs PRD** : rendre `FibTitan` citoyen de première classe dans l'ensemble des vues du Cockpit (sélection de cibles, pré-vol, résultats avec `IndicatorsO1.estimated_digits` chaîne `E-18`, badges `TitanCert`, vérification `.fibc`/`.cert.json`, campagnes benchmark, historique et purge stockage `"certs"`) (`EF-14`, `CKP-FE-06`, `E-18`, `D-08`, `SEC-CERT-01`, `ENF-09`, `ENF-11`).
- **Fichiers** :
  - `Modify`: `cockpit/web/src/views/DashboardView.tsx`
  - `Modify`: `cockpit/web/src/views/{StudioView,StudioConfigForm,StudioPreflightCard,StudioResultsPanel}.tsx`
  - `Modify`: `cockpit/web/src/views/{BenchmarksView,ConformanceView,FibcInspectorView,HistoryView}.tsx`
  - `Test`: `cockpit/web/src/__tests__/{dashboardAndStudio,benchmarksAndConformance,fibcInspector,historyView}.test.tsx`
- **Interfaces** :
  - **Consumes** : `FibTitanOptions`, `TitanCertDTO`, `IndicatorsO1` (`estimated_digits: string`), `verifyFibc(..., verifier: "fibtitan")`, `downloadFibTitanCert`.
  - **Produces** :
    - `DashboardView`: 5e carte moteur `FibTitan` (état binaires `inproc`/`cpu`/`cuda`, lien direct `#experts/fibtitan`, records `250B..2T`).
    - `StudioConfigForm`: groupe `FibTitan` (`fibtitan:inproc`, `fibtitan:cpu`, `fibtitan:cuda`, et `fibtitan:colab:cuda` si `colabEnabled`), sous-panneau `FibTitanOptions` (défaut `format: "sci"`, `export_bin: false` `D-08`, `export_zstd` désactivé avec info-bulle explicative dès qu'une cible `fibtitan:*` est cochée).
    - `StudioPreflightCard`: affiche estimation RAM/disque OOC et avertissement Profil A/B ; action `enable_compact_sb2` si `ERR_PREFLIGHT_DISK`.
    - `StudioResultsPanel`: simplifie l'appel existant ligne 352 en `formatUint64Grouped(unifiedIndicators.estimated_digits)` (directement typé `string` sans coercition `String(number)` `E-18`), affiche `regime`, `peak_disk_bytes`, `ram_peak_bytes`, `disk_released`, et bouton téléchargement `[ticket]` pour `cert_file_id`.
    - `BenchmarksView`: inclut cibles locales `fibtitan:*` + `fibtitan:colab:cuda` (gardé par `ColabConfirmModal`) et échelles `250B`, `500B`, `1T`.
    - `ConformanceView`: inclut `FibTitan` dans les cibles d'identités algébriques et la suite `tests/conformance`.
    - `FibcInspectorView`: ajoute source `fibtitan_contracts`, sélecteur vérificateur `"fibtitan"` (`fibgpu | fibcpugpu | fibtitan`) et rendu honnête `SEC-CERT-01` (`CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END`).
    - `HistoryView`: filtre cible `fibtitan:*`, bouton « Relancer » préservant `FibTitanOptions` (tout en nettoyant Colab en mode local via `stripColabFromLocalPreset`), et catégorie stockage `"certs"` dans le panneau de purge.
- **Étapes TDD** :
  - [ ] Étendre `dashboardAndStudio.test.tsx`, `benchmarksAndConformance.test.tsx`, `fibcInspector.test.tsx`, `historyView.test.tsx` avec assertions : rendu 5 moteurs sur `DashboardView`, affichage exact de `estimated_digits = "100000000000000001"` dans `StudioResultsPanel`, désactivation `export_zstd` quand `fibtitan:cuda` est coché, `verifier="fibtitan"` + statut honnête dans `FibcInspectorView`, purge `"certs"` dans `HistoryView`.
  - [ ] Vérifier l'échec initial : `(cd cockpit/web && npx vitest run src/__tests__/dashboardAndStudio.test.tsx src/__tests__/benchmarksAndConformance.test.tsx src/__tests__/fibcInspector.test.tsx src/__tests__/historyView.test.tsx)`.
  - [ ] Implémenter les extensions dans les 7 vues (zéro prop `style={{...}}`, zéro `@ts-ignore`).
  - [ ] Vérifier le passage complet TypeScript + toute la suite Vitest : `(cd cockpit/web && npm run typecheck && npm run test)`.
  - [ ] Commiter : `git add cockpit/web/src/views/ cockpit/web/src/__tests__/ && git commit -m "feat(cockpit/web): integrate FibTitan across Dashboard, Studio, Benchmarks, Inspector and History"`.

---

#### `T3.10` — Portes Qualité & Couverture **`> 90,0 %`** (`ENF-11`, `D-10`, `D-08`) & Suites Playwright E2E

- **Objectif & IDs PRD** : installer la mesure de couverture Vitest V8 strictement en `devDependency` (`0` dépendance runtime ajoutée `HYG-08`, verrouillée hors-ligne via `npm ci --offline`), mettre en place la porte bloquante strictement **`> 90,0 %`** (Go + Vitest) avec purge garantie des artefacts de couverture (`D-08`), et mettre à jour les 4 suites Playwright E2E (`ENF-09`, `ENF-10`, `ENF-11`, `HYG-02`, `HYG-08`, `D-08`, `D-10`, `SEC-CERT-01`, `SEC-CU-01`).
- **Fichiers** :
  - `Modify`: `cockpit/web/package.json` & `package-lock.json` (`"@vitest/coverage-v8": "^3.1.1"` dans `devDependencies` uniquement, `0` dépendance runtime `HYG-08`, script `"test:coverage"`)
  - `Modify`: `cockpit/web/vite.config.ts` (`test.coverage`)
  - `Create`: `cockpit/web/scripts/check-coverage-gate.mjs`
  - `Modify`: `cockpit/.gitignore` (`web/coverage/`)
  - `Modify`: `cockpit/Makefile` (`coverage-go`, `coverage-web`, `coverage-check`)
  - `Modify`: `cockpit/web/e2e/{smoke-mvp,blueprint-refonte,v1-workflows,v2-colab-mock}.spec.ts`
- **Interfaces** :
  - **Consumes** : tests Go `cockpit/...`, tests Vitest `cockpit/web/src/__tests__/**`, serveur `cockpit` compilé (`-tags embed_ui`).
  - **Produces** :
    - `cockpit/web/scripts/check-coverage-gate.mjs` : exécute `vitest run --coverage --coverage.reporter=text --coverage.reporter=json-summary`, lit `coverage/coverage-summary.json`, exige **`pct > 90.0`** (strict, `90.0 %` exactement échoue) sur chaque fichier M3 ajouté/modifié (`FibTitanExpertView.tsx`, `indicatorsO1.ts`, `academicExport.ts`, `validators.ts`, `format.ts`, `guidedScenarios.ts`, `client.ts`, `hashRouter.ts`, `StatusBadge.tsx`, `JobsDrawer.tsx`, `ErrorActionBanner.tsx`), sans exclusion artificielle (`ENF-10`), puis exécute `fs.rmSync(coverageDir, { recursive: true, force: true })` dans `finally` (`D-08`).
    - Cible `cockpit/Makefile` `coverage-go` : exécute `trap 'rm -f coverage.out' EXIT; $(GO) test $(RACE_FLAG) -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/adapters/fibtitan/... ./internal/colab/... ./internal/api/... ./internal/config/... ./internal/preflight/... ./internal/fibcapi/...` (`HYG-02`), vérifie strictement **`> 90,0 %`** sur tous les nouveaux fichiers/paquets M3 (`adapters/fibtitan`, `colab/fibtitan.go`, `api/handlers_fibtitan.go`) et garantit la suppression de `coverage.out` même en cas d'échec (`D-08`).
    - Suites Playwright E2E mises à jour :
      - `smoke-mvp.spec.ts` : navigation vers `#experts/fibtitan`, vérification zéro erreur console et affichage des 5 moteurs sur le Dashboard.
      - `blueprint-refonte.spec.ts` : mise à jour de l'assertion Atlas `expect(pillarOverflows.count).toBe(7)` (anciennement `6`, **ligne 525** sur HEAD) et vérification contraste/layout sur `#experts/fibtitan` en modes `dark` et `high-contrast`.
      - `v1-workflows.spec.ts` : workflow `doctor` -> `plan` -> exécution défaut `D-08` (`0 o` résiduel) -> inspection `TitanCert v1.1` et contrôle statut honnête `CERT_CONSISTENT_NOT_E2E_PROOF` (`SEC-CERT-01`).
      - `v2-colab-mock.spec.ts` : scénario mock opt-in `fibtitan:colab:cuda` (`ColabConfirmModal` obligatoire, rejet `>= 2T`, rapatriement `.cert.json <= 4 Kio`, `stop-all`).
- **Étapes TDD** :
  - [ ] Écrire `cockpit/web/scripts/check-coverage-gate.mjs` et ajouter un test unitaire (ou invocation de garde) vérifiant qu'un taux `<= 90.0` (ex. `90.0`) fait échouer la porte (code sortie `1`) et que `cockpit/web/coverage/` est supprimé même en cas d'échec (`D-08`).
  - [ ] Mettre à jour `package.json`, régénérer `package-lock.json` et valider le verrou hors-ligne (`npm ci --offline` + `tokensAndConfig.test.ts` vert, `dependencies` inchangé `HYG-08`), puis mettre à jour `vite.config.ts`, `cockpit/.gitignore`, `cockpit/Makefile` et les 4 specs Playwright E2E.
  - [ ] Exécuter la porte de couverture Go + Vitest (`> 90,0 %` strict) et vérifier `git status` (`0` répertoire `coverage/` ou `coverage.out` résiduel `D-08`) : `(cd cockpit && make coverage-check && test ! -e coverage.out && test ! -e web/coverage)`.
  - [ ] Reconstruire le Cockpit intégré et exécuter les 4 suites Playwright E2E : `(cd cockpit && make build && make test-e2e)`.
  - [ ] Vérifier zéro contournement de lint/type dans `cockpit/` (`@ts-ignore`, `@ts-expect-error`, `eslint-disable`, `nolint`, `nosec`).
  - [ ] Commiter : `git add cockpit/.gitignore cockpit/Makefile cockpit/web/package.json cockpit/web/package-lock.json cockpit/web/vite.config.ts cockpit/web/scripts/ cockpit/web/e2e/ && git commit -m "test(cockpit): enforce strict >90% Go+Vitest coverage gates (D-08) and update Playwright E2E"`.

---

#### `T3.11` — Suites consolidées `tests/` (`runner`, `conformance`, `highvalue`)

- **Objectif & IDs PRD** : intégrer `FibTitan` comme 5e moteur dans la suite consolidée `tests/` (`0 CU`, `FIB_AUTO_BUILD=0` par défaut), couvrant découverte, exécution boîte noire, parité croisée `1M..100B`, vérification croisée `TestCrossModuleVerifyWithFibTitan`, contrats dorés `FibTitan/contracts/` et codes d'erreur `ARC-07` (`EF-14`, `D-08`, `ARC-07`, `SEC-CERT-01`, `ENF-06`, `ENF-11`).
- **Fichiers** :
  - `Modify`: `tests/runner/{discover,exec,runner_test}.go`
  - `Modify`: `tests/conformance/{helpers_test,oracle_parity_test,identities_errors_test,scientific_test,streaming_list_test}.go`
  - `Modify`: `tests/highvalue/{helpers_test,highvalue_test}.go`
- **Interfaces** :
  - **Consumes** : binaires `FibTitan/build/fibtitan(.exe)`, `fibtitan-cpu`, `fibtitan-cuda`, vecteurs dorés `FibTitan/contracts/` (produits en M0/M1).
  - **Produces** :
    - `runner.Discover(repoRoot)` peuple `FibTitanInproc`, `FibTitanCPU`, `FibTitanCUDA` (jamais `fibtitan:colab:cuda`, `0 CU` absolu).
    - `runner.ComputeFIBC`, `ComputeFIBCFile`, `ComputeSci`, `ComputeListFIBC`, `VerifyWithFibTitan` : pilotes boîte noire `fibtitan` utilisant les drapeaux normatifs `-o` / `--output`, `--precision` (`P ∈ [1, 34]`, testé sur `{1, 7, 15, 34}`) et `fibtitan list <N1,N2,...> --format bin -o <tmp.fibc>` (positionnel), avec `defer os.Remove(...)` sur tout fichier temporaire (`D-08`).
    - `conformance`: `FibTitanGoldenFiles` charge `FibTitan/contracts/*.fibc`, `pickApproachRepresentatives` sélectionne `5` représentants (1 par approche), `TestCrossModuleVerifyWithFibTitan` valide les `.fibc` générés par `FibCPU`, `FibPolyglotte`, `FibGPU` et `FibCPUGPU` via `fibtitan verify`, `scientific_test.go` valide `--precision` sur `{1, 7, 15, 34}` (`ARC-05`/`TST-03`), `streaming_list_test.go` valide `fibtitan list <N1,N2,...>`, et `identities_errors_test.go` valide les codes `2` (usage) et `3` (fichier corrompu).
    - `highvalue`: parité `1M`, `10M`, `100M`, `1B`, `10B`, `100B` (`TierUltra`, gated `FIB_HIGHVALUE_TIER=ultra`, `--format sci` + `TitanCert v1.1` sans export `.fibc` résiduel `D-08`).
- **Étapes TDD** :
  - [ ] Écrire les tests qui échouent dans `tests/runner/runner_test.go`, `tests/conformance/oracle_parity_test.go` (`TestCrossModuleVerifyWithFibTitan`), `identities_errors_test.go` (`TestFibTitanExitCodesARC07`), `scientific_test.go` (`P ∈ {1, 7, 15, 34}`), `streaming_list_test.go` (`fibtitan list <N1,N2,...>`) et `tests/highvalue/highvalue_test.go`.
  - [ ] Vérifier l'échec initial : `(cd tests && go test ./runner/... ./conformance/...)`.
  - [ ] Implémenter `discoverFibTitan`, l'exécution `FibTitan` dans `exec.go` et l'extension des helpers `conformance` et `highvalue`.
  - [ ] Vérifier le passage complet et la couverture `> 90,0 %` sur `tests/runner` avec purge garantie (`HYG-02`, `D-08`) : `(cd tests && trap 'rm -f coverage.out' EXIT && go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./runner/... && go tool cover -func coverage.out && go test -count=1 ./conformance/...)`.
  - [ ] Commiter : `git add tests/ && git commit -m "test(tests): integrate FibTitan into runner, conformance and highvalue suites"`.

---

#### `T3.12` — Amendement `AGENTS.md`, Atlas `architecture/atlas/` (`11 -> 12` artefacts) & Documentation

- **Objectif & IDs PRD** : amender `AGENTS.md` (`4 -> 5` moteurs), intégrer le 12e artefact `analysis-fibtitan-go.html` et le 7e pilier dans le portail hors ligne `architecture/atlas/`, synchroniser les jetons `--accent-titan*` dans `architecture/atlas/styles.css` et `architecture/presentation/styles.css` (`CKP-FE-03`), mettre à jour les scripts d'harmonisation et de vérification Atlas, et synchroniser l'ensemble des `README.md` et du SAD (`EF-14`, `CKP-FE-03`, `ENF-09`, `AGENTS.md`).
- **Fichiers** :
  - `Modify`: `AGENTS.md`
  - `Create`: `architecture/atlas/artifacts/analysis-fibtitan-go.html`
  - `Modify`: `architecture/atlas/{manifest.json,manifest-data.js,index.html,app.js,styles.css,README.md}`
  - `Modify`: `architecture/presentation/styles.css`
  - `Modify`: `architecture/atlas/artifacts/{fibonacci-architecture,fibonacci-repo-tree,fibgpu-protocol-sequence,cockpit-job-lifecycle,fibc-parity-dataflow,analysis-cockpit-go,analysis-tests-go,analysis-root-ts}.html`
  - `Modify`: `architecture/scripts/{harmonize-atlas-artifacts.mjs,verify-atlas-portal.mjs}`
  - `Modify`: `README.md`, `cockpit/README.md`, `tests/README.md`, `architecture/README.md`, `architecture/SAD-architecture-detaillee.md`
- **Interfaces** :
  - **Consumes** : graphes statiques `FibTitan` (`10/11/4`), scripts Node natifs sans CDN `architecture/scripts/*.mjs`, tokens `cockpit/web/src/styles/tokens.css`.
  - **Produces** :
    - `AGENTS.md`: section « Périmètre des 5 moteurs » nommant explicitement `FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`, `FibTitan` (`0` import interne inter-modules, `TestNoNeighborInternalImports`).
    - `architecture/atlas/styles.css` & `architecture/presentation/styles.css` (`CKP-FE-03`) : ajout symétrique de `--accent-titan: #FB923C`, `--accent-titan-text: #FDBA74` (`9,87:1` AA sur `#171E2E`), `--accent-titan-soft: rgba(251, 146, 60, 0.13)`, variante `[data-theme="high-contrast"]` (`--accent-titan: #FDBA74`, `--accent-titan-text: #FED7AA` `13,61:1` AAA sur `#141414`), et variante `[data-theme="light"]` de l'Atlas (`--accent-titan: #C2410C`, `--accent-titan-text: #9A3412`).
    - `architecture/atlas/`: `12` artefacts HTML autonomes hors ligne (`5` diagrammes Archify + `1` analyse hybride TS 3D + `6` diagnostics Go Bauify 2D dont `analysis-fibtitan-go.html`), `7` piliers dans `#pillars-grid`, zéro URL `http(s)://`, aucun `data-theme="high-contrast"` sur les artefacts (utilise `data-theme="dark" + data-contrast="high"`), et `EXPECTED_VENDORED_SCRIPT_HASHES` mis à jour bit-à-bit.
    - `architecture/scripts/verify-atlas-portal.mjs`: vérifie `7` lignes dans `diagnostics-tbody`, `7` piliers dans `pillars-grid`, présence et contraste AA/AAA de `--accent-titan-text` dans `atlas/styles.css` et `presentation/styles.css` (`CKP-FE-03`), ouverture de `fibtitan-go` vers `artifacts/analysis-fibtitan-go.html?theme=dark&contrast=normal` (sans `&present=1`), zéro CDN et rejet `postMessage` cross-origin/`null`.
- **Étapes TDD** :
  - [ ] Mettre à jour en premier les assertions cibles dans `architecture/scripts/verify-atlas-portal.mjs` (`7` diagnostics, `7` piliers, docId `"fibtitan-go"`, libellé `1 TS (3D Three.js) · 6 Go (Atlas 2D)`) et `harmonize-atlas-artifacts.mjs` (`GO_STANDALONE_ARTIFACTS` à `6` éléments).
  - [ ] Vérifier l'échec initial : `node architecture/scripts/verify-atlas-portal.mjs` et `node architecture/scripts/harmonize-atlas-artifacts.mjs --check`.
  - [ ] Générer `analysis-fibtitan-go.html`, régénérer les 8 artefacts transversaux, mettre à jour `manifest.json`, `manifest-data.js`, `index.html`, `app.js`, appliquer `node architecture/scripts/harmonize-atlas-artifacts.mjs --apply`, actualiser `EXPECTED_VENDORED_SCRIPT_HASHES`, amender `AGENTS.md` et synchroniser les 6 fichiers de documentation (`README.md`, `cockpit/README.md`, `tests/README.md`, `architecture/README.md`, `architecture/SAD-architecture-detaillee.md`, `architecture/atlas/README.md`).
  - [ ] Vérifier le passage complet Atlas + E2E `blueprint-refonte.spec.ts` + invariants Go Cockpit :
    - `node architecture/scripts/harmonize-atlas-artifacts.mjs --check`
    - `node architecture/scripts/verify-atlas-portal.mjs`
    - `(cd cockpit && go test -count=1 ./internal/ ./internal/docsapi/...)`
    - `(cd cockpit/web && npx playwright test e2e/blueprint-refonte.spec.ts)`
  - [ ] Commiter : `git add AGENTS.md architecture/ README.md cockpit/README.md tests/README.md && git commit -m "docs(monorepo,atlas): amend AGENTS.md to 5 engines and add 12th Atlas artifact for FibTitan"`.

### 5.3 `Review Focus` propre à `M3` (7 modes de défaillance subtils)

Chaque risque ci-dessous est épinglé à un garde-fou déterministe et à un test précis devant obligatoirement passer en CI :

1. **Troncature silencieuse IEEE-754 au-delà de `2^53 - 1` (`E-18` / `CKP-FE-06`)**
   - *Mode de défaillance* : un champ `uint64` (`IndicatorsO1.EstimatedDigits`, `TitanCertDTO.N`/`Bitlen`/`PeakDiskBytes`/`ChallengePrimes`, `PlanReport.PeakDiskBytes`) sérialisé en nombre JSON ou converti via `Number(...)` en TypeScript perd ses bits de poids faible au-delà de `9 007 199 254 740 991` (faussant `F(10^17)` ou les résidus modulaires `64` bits).
   - *Tests épinglés* : `cockpit/internal/config/indicators_test.go::TestIndicatorsO1EstimatedDigitsJSONString`, `cockpit/internal/config/types_test.go::TestTitanCertDTODecimalStringsBeyondMaxSafeInt`, `cockpit/web/src/__tests__/indicatorsO1.test.tsx` (assertion stricte `estimated_digits` en `string` exact `BigInt`), et `StudioResultsPanel` testé avec `estimated_digits = "9007199254740993"`.

2. **Fuite ou injection de chemin hôte depuis le client HTTP (`SEC-FS-01`)**
   - *Mode de défaillance* : exposer `spill_dir`, `checkpoint_dir`, `sign_key` ou un chemin arbitraire dans `FibTitanOptions`, `POST /api/v1/fibtitan/plan` ou `GET /api/v1/fibtitan/certs/{fileId}` permettrait une lecture/écriture arbitraire hors `.cockpit-data/`.
   - *Tests épinglés* : `cockpit/internal/config/types_test.go::TestFibTitanOptionsNoHostPathFields`, `cockpit/internal/fibcapi/files_test.go::TestFileStoreCertsConfinementRejectsTraversalAndSymlink`, `cockpit/internal/api/handlers_fibtitan_test.go::TestCertDownloadRequiresSingleUseTicketAndConfinement`.

3. **Fuite Google Colab ou `--target hybrid` hors `cockpit/internal/colab/` (`SEC-CU-01` / `NoHybridFlagOutsideColab`)**
   - *Mode de défaillance* : un adaptateur local (`adapters/fibtitan/`), `discovery/` ou `tests/runner/` invoque `colab`, passe `--target colab`/`--target hybrid` ou contourne la double barrière (`ColabEnabled && ConfirmedCUOptIn`), brisant la garantie `0 CU` par défaut.
   - *Tests épinglés* : `cockpit/internal/invariants_test.go::TestZeroCULocalPaths`, `TestNoHybridFlagOutsideColab`, `TestNoNeighborInternalImports`, `cockpit/internal/adapters/fibtitan/adapter_test.go::TestExecuteRejectsColabTarget`, et `cockpit/internal/preflight/preflight_test.go::TestFibTitanColabDoubleBarrier`.

4. **Fuite disque temporaire ou artefacts de couverture résiduels (`D-08`)**
   - *Mode de défaillance* : un run local `FibTitan` en mode défaut laisse un `.fibc` massif sur disque, oublie de purger `--spill-dir` après une erreur/timeout, ou l'outillage de couverture laisse `coverage.out` ou `cockpit/web/coverage/` dans le dépôt.
   - *Tests épinglés* : `cockpit/internal/adapters/fibtitan/adapter_test.go::TestExecuteDefaultSciZeroResidualAndSpillCleanupOnFailure`, `cockpit/internal/adapters/identities/adapter_test.go::TestFetchFibTitanTermRemovesTempFile`, `cockpit/internal/colab/fibtitan_test.go::TestColabPurgesTmpAndClosesSessionOnError`, et porte `cockpit/web/scripts/check-coverage-gate.mjs` (`finally` purge `web/coverage/`).

5. **Affichage trompeur `VERIFIED` sur un `.cert.json` seul (`SEC-CERT-01`)**
   - *Mode de défaillance* : la vue `FibTitanExpertView` ou `FibcInspectorView` simplifie `CERT_CONSISTENT_NOT_E2E_PROOF` en badge vert `VERIFIED`, laissant croire à l'utilisateur qu'un certificat JSON sans fichier `.fibc` prouve l'intégrité matérielle de bout en bout.
   - *Tests épinglés* : `cockpit/internal/adapters/fibtitan/adapter_test.go::TestVerifyFilePreservesHonestCertStatus`, `cockpit/internal/api/handlers_fibtitan_test.go::TestFibcVerifyFibTitanHonestStatus`, `cockpit/web/src/__tests__/fibTitanExpert.test.tsx` (`expect(screen.queryByText(/^VERIFIED$/)).toBeNull()`), et `cockpit/web/e2e/v1-workflows.spec.ts`.

6. **Risques Colab (`R-08`, `D-02`, `D-03`, `R-02`) — blocage `/tmp`, proxy `50/60 min`, préemption, `HTTP 503` `G4`/`H100` & transfert WAN**
   - *Mode de défaillance* : un appel `fibtitan:colab:cuda` tente `N >= 2T` sur `/tmp` (`~166–226 Gio`) saturant la VM, transfère un `.fibc` multi-Go sur le WAN, écrit la clé Ed25519 sur disque, omet de conditionner `F(1T)` à la sonde live `/tmp >= 197 Gio`, laisse une session orpheline après préemption ou expiration proxy `50/60 min`, ou ne normalise pas `HTTP 503` sur `G4`/`H100` vers `ErrColabRateLimit`.
   - *Tests épinglés* : `cockpit/internal/preflight/preflight_test.go::TestFibTitanColabRejects2TAndWANExport`, `cockpit/internal/colab/fibtitan_test.go::TestColabProbeGate1TAndHardReject2T`, `TestColabEphemeralEd25519ZeroizedInRAM`, `TestColabHandles503PreemptionAndProxyWarning50Min`, et `cockpit/internal/colab/budget_test.go::TestBudgetGuardHardMaxCUA100`.

7. **Régression Design System (`style={{...}}` inline, contraste AA/AAA, parité `CKP-FE-03`) ou désynchronisation Atlas/Playwright (`AGENTS.md`)**
   - *Mode de défaillance* : un composant React introduit une prop `style={{...}}` incompatible CSP `style-src 'self'`, un jeton `--accent-titan*` diverge entre `cockpit/web/src/styles/tokens.css`, `architecture/atlas/styles.css` et `architecture/presentation/styles.css`, ou l'ajout du 7e pilier casse `blueprint-refonte.spec.ts:525` (`pillarOverflows.count === 6 -> 7`) ou `verify-atlas-portal.mjs` (`EXPECTED_VENDORED_SCRIPT_HASHES`).
   - *Tests épinglés* : `cockpit/web/src/__tests__/tokensAndConfig.test.ts`, `node architecture/scripts/harmonize-atlas-artifacts.mjs --check`, `node architecture/scripts/verify-atlas-portal.mjs`, et `cockpit/web/e2e/blueprint-refonte.spec.ts`.

### 5.4 Critères d'Acceptation et Commandes de Validation Exactes `M3`

#### 5.4.1 Critères d'acceptation normatifs

1. **Zéro CU local & Confinement** : les 6 invariants AST (`TestCockpitInvariants`) passent avec `FibTitan` inclus dans `TestNoNeighborInternalImports` ; `0` appel Colab lors du démarrage, de `discovery`, `doctor`, `plan`, `calc` local et des suites `tests/`.
2. **Parité 5 moteurs & `E-18`** : tous les `uint64` REST (`TitanCertDTO`, `IndicatorsO1.EstimatedDigits`, `PlanReport`, `TargetExecutionResult`) sont transmis en chaînes décimales ASCII et rendus sans perte `> 2^53 - 1`.
3. **Intégrité honnête `SEC-CERT-01` & zéro artefact résiduel `D-08`** : défaut `--format sci --json --cert-out` (`<= 4 Kio` sous `.cockpit-data/certs/`), `0 o` résiduel `.fibc`/spill, distinction stricte `CERT_CONSISTENT_NOT_E2E_PROOF` vs `VERIFIED_END_TO_END` en API et en UI.
4. **Couverture bloquante `> 90,0 %` (`ENF-11`, `D-10`, `D-08`)** : couverture strictement supérieure à `90,0 %` sur tous les nouveaux fichiers/paquets Go `cockpit/` et sur tous les fichiers TS/React ajoutés/modifiés dans `cockpit/web/`, sans exclusion artificielle (`ENF-10`), sans contournement (`@ts-ignore`, `@ts-expect-error`, `eslint-disable`, `nolint`, `nosec`), et `0` fichier `coverage.out` / `cockpit/web/coverage/` résiduel après validation.
5. **Atlas & Monorepo** : `AGENTS.md` amendé à `5` moteurs, `12` artefacts Atlas hors ligne vérifiés bit-à-bit (`0 CDN`), `4` suites Playwright E2E vertes, `tests/{runner,conformance,highvalue}` verts.
6. **Validation Colab opt-in (uniquement sur autorisation explicite utilisateur)** : préalable sonde live `< 0,15 CU`, campagne `F(250B)..F(500B)` (`100 %` RAM `0-spill`, `0,24–0,37 CU`), `F(1T)` conditionnel `/tmp >= 197 Gio`, double certification `sm_120 × sm_80`, vérification locale `fibtitan verify` à `0 CU`, purge `/tmp` + `stop-all` vérifié (`0` session résiduelle).

#### 5.4.2 Commandes de validation exactes (exécutables telles quelles)

**1. Backend Go Cockpit, invariants AST et couverture `> 90,0 %` (PowerShell 5.1, `HYG-02` sans `=` sur `-coverprofile`, purge garantie `D-08`)** :
```powershell
Set-Location c:\Github\Fibonacci\cockpit
go vet -tags embed_ui ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go test -tags embed_ui -shuffle=on -count=1 ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$raceFlag = if ((Get-Command gcc -ErrorAction SilentlyContinue) -or (Get-Command clang -ErrorAction SilentlyContinue)) { @('-race') } else { @() }
try {
    go test @raceFlag -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./internal/adapters/fibtitan/... ./internal/colab/... ./internal/api/... ./internal/config/... ./internal/preflight/... ./internal/fibcapi/...
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    go tool cover -func coverage.out
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Remove-Item -Force -ErrorAction SilentlyContinue coverage.out
}
```

**2. Frontend TypeScript, Vitest, couverture bloquante `> 90,0 %` (`D-08`) & Build UI** :
```powershell
Set-Location c:\Github\Fibonacci\cockpit\web
npm run typecheck
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
npm run test:coverage
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
if (Test-Path .\coverage) { Write-Error "D-08 violation: cockpit/web/coverage non purgé"; exit 1 }
npm run build
```

**3. Build binaire Cockpit embarqué & 4 suites Playwright E2E** :
```powershell
Set-Location c:\Github\Fibonacci\cockpit
go build -tags embed_ui -trimpath -o .\build\cockpit.exe .\cmd\cockpit
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Set-Location c:\Github\Fibonacci\cockpit\web
npm run test:e2e
```

**4. Suites consolidées `tests/` (`0 CU`, `FIB_AUTO_BUILD=0`)** :
```powershell
Set-Location c:\Github\Fibonacci\tests
$env:FIB_AUTO_BUILD = "0"
go test -count=1 ./runner/... ./conformance/...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
$env:FIB_HIGHVALUE_TIER = "ultra"
go test -count=1 -timeout 45m ./highvalue/...
```

**5. Portail Atlas (`12` artefacts, `0 CDN`) & vérification zéro contournement** :
```powershell
Set-Location c:\Github\Fibonacci
node architecture/scripts/harmonize-atlas-artifacts.mjs --check
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
node architecture/scripts/verify-atlas-portal.mjs
```

**6. Validation Colab opt-in live (uniquement après opt-in utilisateur explicite, hors CI par défaut)** :
- Préalable sonde live `< 0,15 CU` via `POST /api/v1/fibtitan/colab/probe` (ou `ProbeColabHost`), suivie de `F(250B)` et `F(500B)` (`--format sci`, `B_leaf_GPU` calibré `D-02`, clé Ed25519 éphémère `D-03`), puis `F(1T)` uniquement si `/tmp >= 197 Gio` & R+W `>= 2 Go/s`, puis `fibtitan verify <cert.json> --verify-pubkey <pubHex> --json` local à `0 CU` et `POST /api/v1/colab/stop-all` (`remaining: []`).

---

## 6. Synthèse Consolidée `Review Focus` (Top 8) & Matrice Maîtresse de Traçabilité (`100 %` `PRD.md` v2.2)

### 6.1 Synthèse Consolidée `Review Focus` (Top 8 Modes de Défaillance Transversaux)

| # | Mode de défaillance transversal | Jalons concernés | Tâches & Tests propriétaires qui le verrouillent |
|---:|---|---|---|
| **1** | **Faux positif cryptographique ou dérive silencieuse `bitlen` / `top_limbs` / `.cert.json` forgé (`E-01`, `SEC-CERT-01/02/03`)** | `M0`, `M1`, `M3` | `T0.5` (`TestExactBitlen128AdversarialNStar`, `TestVerifyCertCoreFailClosedAndV11Hooks`), `T0.9` (`TestRunCalcVerifyAndHonestCertStatus`), `T1.8` (`TestMerkleCVE20122459RightPromotion`), `T1.9` (`TestValidateCertV11RejectsPartialPairsAndV1Leak`, `TestVerifyTopLimbsBinetRejects1ULP`), `T3.2` (`TestVerifyFilePreservesHonestCertStatus`), `T3.8` (`fibTitanExpert.test.tsx`). |
| **2** | **Saturation disque `C:` (mirage `statfs("/tmp")`, pic `> 2,35×`, `PUNCH_HOLE < 1 Mio`, fuite `.fibtitan_slab_*` / checkpoint / `coverage.out`) (`D-08`, `E-04`, `E-15`, `R-01`)** | `M0`, `M2`, `M3` | `T0.6` (`TestProbeWSL2FailClosedMinMntC`), `T0.10` (`TestContractZeroResidualDiskOnSuccessErrorTimeoutSignal`), `T2.1` (`test_slab_punch_hole_4mib_zero_blocks`, `test_slab_raii_and_sigterm_zero_residual`), `T2.3` (`test_ooc_toom_peak_disk_bounds`, `test_ooc_bin_equals_sci_peak`), `T2.4` (`test_ooc_sb2x2_compact_peak`), `T2.7` (`test_checkpoint_write_interrupt_resume_and_autopurge`), `T2.8` (`TestE2E_OOC_TimeoutAndSignal_Exit5_ZeroResidual`), `T2.10` (mesure `VHDX_Phys` `F(1T)`), `T3.2` (`TestExecuteDefaultSciZeroResidualAndSpillCleanupOnFailure`). |
| **3** | **Corruption numérique silencieuse RNS/Garner/CUDA/Streaming OOC (retenue `0xFFFF...`, `incoming > 0`, spill PTX, emprunt `V3`, `shr_small_mag`, `div_exact_odd_mag`, `.sign < 0`) (`ENF-01`, `E-17b`, `E-22`)** | `M1`, `M2` | `T1.1` (`test_garner_carry_chain_overflow_guard`), `T1.3` (`test_sci61_guards_and_decade_boundary`), `T1.4` (`test_takahashi_v3_no_underflow_m1_to_1024`), `T1.6` (`test_cuda_bailey_smem_256_all_radices`, `test_cuda_gpu_garner_max_carry_chain`), `T1.7` (`check-ptxas-spill`, `test-sanitizer`), `T2.2` (`test_ooc_primitives_multi_window_boundaries`, `test_div_exact_odd_fault_injection_rejected`, `test_signed_slab_negative_rejected`). |
| **4** | **OOM hôte WSL2 (`50,98 Gio`), pagination WDDM VRAM (`> 12 Gio`), repli `cuda -> cpu` non replanifié ou divergence Go $\leftrightarrow$ C++20 du solveur Toom (`E-05`, `E-06`, `E-09`, `E-16`, `R-02`)** | `M0`, `M1`, `M2` | `T0.6` (`TestPlanExecutionParityE11AndInprocGuardE06`), `T0.7` (`TestComputeSingleRAMGuardE06`), `T1.6` (`test_cuda_1_5gio_leaf_vram_vmhwm`), `T1.10` (`TestPlanExecutionRejectsPeakRAMAboveAvail`, `TestFallbackCudaToCpuReplansGeometry`), `T2.3` (`test_toom_descending_arity_beats_ascending`), `T2.5` (`TestSolveOptimalToomChainPRDMatrix`, `test_solve_optimal_toom_chain_matches_go_and_prd`). |
| **5** | **Contournement de sécurité (`SEC-EXEC-01`, `SEC-FS-01`, `SEC-CU-01`, `NoHybridFlagOutsideColab`), rupture bijection `10/11/4`, ou blocage IPC `v4` (`E-07`, `E-12`, `E-19`)** | `M0`, `M2`, `M3` | `T0.8` (`TestProtocolOversizedLineRejected`, `TestProtocolBoundedStderrRing64KiB`, `TestProtocolKillsWorkerOnHandshakeError`), `T0.11` (`TestArchitectureLayering` + négatifs), `T0.13` (`TestRepoInvariants` `14/14` + `TestInvariantCheckersRejectViolations` `PROTO-04`), `T2.7` (`test_checkpoint_resume_rejects_corrupt_and_symlink` `O_NOFOLLOW` + domaine `FIBTITAN-CKPT-SIG-V1`), `T3.1` (`TestFibTitanOptionsNoHostPathFields`), `T3.4` (`TestNoNeighborInternalImports`, `TestZeroCULocalPaths`, `TestNoHybridFlagOutsideColab`). |
| **6** | **Troncature silencieuse JS/TS au-delà de `2^53 - 1` (`E-18` / `CKP-FE-06`) ou désynchronisation contrat CLI $\leftrightarrow$ Cockpit** | `M0`, `M1`, `M3` | `T0.9`/`T1.10` (`VerifyJSONReport`/`CalcJSONReport`), `T3.1` (`TestIndicatorsO1EstimatedDigitsJSONString`, `TestTitanCertDTODecimalStringsBeyondMaxSafeInt`), `T3.2` (`adapter_test.go`), `T3.6` (`indicatorsO1.test.tsx`, `validatorsAndFormat.test.ts`), `T3.9` (`StudioResultsPanel` `formatUint64Grouped`). |
| **7** | **Faux vert des portes qualité (`coverage == 90,0 %` accepté, `-coverprofile=` PS 5.1, `fr-CA`, `SIGILL` `SHA-NI`, `O_DIRECT` `EINVAL`, `SKIPPED` silencieux, `style={{...}}` inline) (`ENF-10`, `ENF-11`, `D-10`, `HYG-02/03`)** | `M0`, `M1`, `M2`, `M3` | `T0.12`/`T0.13` (`PowerShell51Rules`, `CoverageGateAndHygieneRules`), `T1.2`/`T1.5`/`T1.7` (`bench-scaling`, `PROTO-04` `90.0 %` échoue, `CUDA: SKIPPED`), `T2.1` (`test_slab_o_direct_einval_fallback`), `T2.6` (`test_sha256_shani_scalar_parity_and_vectors`), `T2.9` (`PROTO-04` C++/CUDA), `T3.7`/`T3.10` (`tokensAndConfig.test.ts`, `check-coverage-gate.mjs` strict `> 90.0`). |
| **8** | **Dépassement Colab `/tmp` `>= 2T`, transfert `.fibc` WAN / `GDrive`, fuite clé Ed25519 sur disque ou désynchronisation Atlas/Playwright (`R-08`, `D-02`, `D-03`, `CKP-FE-03`)** | `M3` | `T3.3` (`TestFibTitanColabDoubleBarrier`), `T3.5` (`TestColabProbeGate1TAndHardReject2T`, `TestColabEphemeralEd25519ZeroizedInRAM`, `TestColabPurgesTmpAndClosesSessionOnError`), `T3.10` (`blueprint-refonte.spec.ts:525`, `v2-colab-mock.spec.ts`), `T3.12` (`harmonize-atlas-artifacts.mjs --check`, `verify-atlas-portal.mjs`). |

### 6.2 Matrice Maîtresse de Traçabilité Complète (`PRD.md` v2.2 -> Tâches `T0.1`–`T3.12`)

#### 6.2.1 Exigences Fonctionnelles (`EF-01` à `EF-14`)

| ID PRD | Synthèse de l'exigence | Tâches propriétaires (`M0`–`M3`) | Preuves / Tests clés |
|---|---|---|---|
| **`EF-01`** | Calcul unitaire `calc <N>` (`0..2,5·10^18`), syntaxe stricte `ENG-ALL-01`, zéro empreinte disque par défaut (`D-08`, `<= 4 Kio`) | `T0.7`, `T0.9`, `T0.10`, `T1.4`, `T1.5`, `T1.11`, `T2.7`, `T2.8`, `T2.10` | `TestParseIndexStrictENGALL01`, `TestContractAll7GoldenSHA256`, `TestContractZeroResidualDiskOnSuccessErrorTimeoutSignal`, `TestE2E_OOC_Parity_7of7_NominalAndCompact` |
| **`EF-02`** | Évaluation multi-cibles par Milestone DAG (`list <N1,N2,...>`, `SMALL`/`ADD_DELTA`/`TRIPLE`/`DOUBLE`/`DOUBLE_ADD1`, `FreeParents`) | `T0.2`, `T0.7`, `T0.9`, `T0.10`, `T1.4`, `T1.5`, `T1.10`, `T1.11`, `T2.8` | `TestBuildPlanLivenessAndFreeParents`, `TestComputeDAGMatchesSingleAndFreesParents`, `test_dag_execution_list_e10`, `TestM1ListDAGParityAcrossEngines`, `TestE2E_OOC_ListDAG_ZeroResidual` |
| **`EF-03`** | Vérification `verify <path>` $O(1)$ RAM (`.fibc` preuve bout-en-bout `16..32` premiers + Merkle `v1.1` ; `.cert.json` cohérence `SEC-CERT-01`) | `T0.3`, `T0.5`, `T0.9`, `T0.10`, `T1.8`, `T1.9`, `T1.10`, `T1.11`, `T2.10` | `TestRunCalcVerifyAndHonestCertStatus`, `TestContractVerifyGoldenAndForgedCert`, `TestMerkleInclusionProofAllChunks`, `TestCLICalcVerifyTitanCertV11MerkleEd25519` |
| **`EF-04`** | Planification pré-vol déterministe `plan <N>` alignée sur `calc` (`E-11`, `SolveOptimalToomChain`) | `T0.6`, `T0.9`, `T1.10`, `T2.5`, `T2.10` | `TestPlanExecutionParityE11AndInprocGuardE06`, `TestPlanCalcRoutingParityZeroProbe`, `TestSolveOptimalToomChainPRDMatrix`, `test_solve_optimal_toom_chain_matches_go_and_prd` |
| **`EF-05`** | Autodiagnostic `doctor` sans shell (RAM, FS, `statfs("/mnt/c")`, workers, GPU, `local_cu_cost: 0`) | `T0.6`, `T0.9`, `T0.10`, `T2.10` | `TestProbeWSL2FailClosedMinMntC`, `TestProbeWindowsMissingDriveTerminates`, `TestContractARC07ExitCodes` |
| **`EF-06`** | Aiguillage 4 régimes ($\mathcal{R}_0..\mathcal{R}_3$) & sonde paresseuse (`0` appel `nvidia-smi` en $\mathcal{R}_0/\mathcal{R}_1$) | `T0.6`, `T0.7`, `T0.9`, `T1.10` | `TestPlanCalcRoutingParityZeroProbe`, `TestComputeSingleR0LatencyUnder1ms` |
| **`EF-07`** | Formateur scientifique $O(1)$ à `61` niveaux (`768` bits, `P ∈ [1, 34]`, *half-to-even*, `0` `float64`) | `T0.4`, `T1.3`, `T1.4` | `TestSci61TableEnclosures`, `TestFormatScientific61ParityWithBigInt`, `FuzzFormatScientific61`, `test_sci61_guards_and_decade_boundary` |
| **`EF-08`** | Codec binaire canonique `"FIBC"` v1 (`24+8L` o LE, opt-in `-o`, publication atomique `os.Rename`) | `T0.3`, `T0.8`, `T0.10`, `T1.3`, `T1.4`, `T1.8` | `TestWriteAndInspectGoldenVectors`, `FuzzValidateFIBCFrame`, `TestProtocolBinModeAtomicPublishAndCleanupOnFailure` |
| **`EF-09`** | Protocole Commit-Then-Challenge IPC `v4` (`<= 4 096 o`, `16..32` premiers stricts, re-dérivation Go) | `T0.5`, `T0.8`, `T0.9`, `T1.3`, `T1.4`, `T1.5`, `T1.7`, `T1.9`, `T1.10`, `T1.11`, `T2.8` | `TestProtocolHappyPathCommitThenChallenge`, `TestProtocolOversizedLineRejected`, `test_cpu_worker_ipc_v4_calc_and_list`, `test_cuda_worker_stdio_v4_e2e_host` |
| **`EF-10`** | Algèbre Out-of-Core `M2` (`D_k` `{6..2}` complément à deux, `SB2x2`/`SB3x3`, `bin == sci`, `io_uring`, `PUNCH_HOLE` `4–16 Mio`) | `T2.1`, `T2.2`, `T2.3`, `T2.4`, `T2.5`, `T2.8` | `test_ooc_toom_peak_disk_bounds`, `test_ooc_bin_equals_sci_peak`, `test_ooc_sb2x2_compact_peak`, `test_slab_punch_hole_4mib_zero_blocks` |
| **`EF-11`** | Garde-fou pré-vol FS (`FAT32`/`vfat`/`msdos`/`G:\`/`fuse.drivefs`) & espace physique *fail-closed* (`physFree - 35 Gio`, code `4`) | `T0.6`, `T0.9`, `T2.1`, `T2.5`, `T2.7`, `T2.10` | `TestIsUnsafeSpillPath`, `TestProbeWSL2FailClosedMinMntC`, `test_checkpoint_unsafe_dir_rejected` |
| **`EF-12`** | Parité fonctionnelle CPU / CUDA par crochet de feuille `LeafMulHook` | `T1.1`, `T1.2`, `T1.4`, `T1.5`, `T1.6`, `T1.7`, `T1.11`, `T2.8` | `test_cuda_bailey_smem_256_all_radices`, `TestM1CrossEngineParityCPUvsCUDA`, `TestE2E_OOC_CPU_CUDA_Parity_R3` |
| **`EF-13`** | Checkpointing & reprise `--resume` opt-in (`fibtitan-ckpt-v1`, `O_NOFOLLOW`, auto-purgé `D-08` sauf `--keep-checkpoints`) | `T2.7`, `T2.10` | `test_checkpoint_write_interrupt_resume_and_autopurge`, `test_checkpoint_keep_checkpoints_optin`, `test_checkpoint_resume_rejects_corrupt_and_symlink` |
| **`EF-14`** | Intégration boîte noire complète 5e moteur dans `cockpit/` (Go + React/TS `AGENTS.md`), Colab opt-in isolé, `tests/`, `architecture/atlas/` | `T3.1`–`T3.12` | `adapters/fibtitan/adapter_test.go`, `handlers_fibtitan_test.go`, `colab/fibtitan_test.go`, `fibTitanExpert.test.tsx`, `tokensAndConfig.test.ts`, Playwright `4` specs, `verify-atlas-portal.mjs` |

#### 6.2.2 Exigences Non-Fonctionnelles & Sécurité (`ENF-01` à `ENF-11`, `SEC-CERT-01` à `SEC-CERT-04`)

| ID PRD | Synthèse de l'exigence | Tâches propriétaires (`M0`–`M3`) | Preuves / Tests clés |
|---|---|---|---|
| **`ENF-01`** | Exactitude déterministe (`0` flottant dans limbes/`sci61`/`bitlen` 128b), détection fautes $P_{\text{miss}} \le 2{,}5 \times 10^{-96}$ | `T0.3`, `T0.4`, `T0.5`, `T0.7`, `T1.1`–`T1.4`, `T1.6`, `T1.9`, `T1.11`, `T2.2`, `T2.3` | `TestExactBitlen128AdversarialNStar`, `TestDrawChallengePrimesStrict16To32`, `test_div_exact_odd_fault_injection_rejected`, `test_garner_carry_chain_overflow_guard` |
| **`ENF-02`** | Budget temporel réaliste Double Profil (`F(1T) <= 60 m` garanti, `F(1,5T..2T) <= 60 m` sous `io_uring` + GPU-Garner, `F(100B) <= 25 s`) | `T1.6`, `T1.11`, `T2.3`, `T2.4`, `T2.5`, `T2.6`, `T2.10` | `test_sha256_shani_throughput_sanity`, `test_cuda_1_5gio_leaf_vram_vmhwm`, campagne Profil A `T2.10` (`250B..2,42T`) |
| **`ENF-03`** | Budget disque dynamique (`physFree - 35 Gio`, Profil A `~412 Gio` / Profil B `>= 515 Gio` / `>= 1 To`, `M2-A` `2,00–2,33×`, `M2-C` `1,75–1,83×`, `bin == sci`) | `T0.6`, `T2.1`–`T2.5`, `T2.10` | `test_ooc_toom_peak_disk_bounds`, `test_ooc_sb2x2_compact_peak`, `test_ooc_bin_equals_sci_peak`, `TestSolveOptimalToomChainPRDMatrix` |
| **`ENF-04`** | Budget RAM (`<= 45 Gio` WSL2) & VRAM WDDM (`<= 12,0–12,5 Gio`, `B_leaf_GPU = 1,50 Gio` + GPU-Garner `VmHWM ~ 6,0 Gio`, garde `PeakRAM <= RAMAvail`) | `T0.6`, `T0.7`, `T1.4`, `T1.6`, `T1.7`, `T1.10`, `T1.11`, `T2.3`, `T2.5`, `T2.8` | `TestComputeSingleRAMGuardE06`, `TestPlanExecutionRejectsPeakRAMAboveAvail`, `test_cuda_1_5gio_leaf_vram_vmhwm` |
| **`ENF-05`** | Latence microscopique $\mathcal{R}_0$ (`F(10)` `< 1 ms` inproc, `< 10 ms` CLI WSL2, `0` sonde) | `T0.7`, `T0.9`, `T0.10` | `TestComputeSingleR0LatencyUnder1ms`, `TestContractR0CLILatency`, `TestPlanCalcRoutingParityZeroProbe` |
| **`ENF-06`** | Hors-ligne strict (`GOTOOLCHAIN=local`, `0` CDN, `0` dép. Go/`go.sum`, `0 liburing`, `0` OpenSSL) | `T0.1`, `T0.8`, `T0.11`, `T0.12`, `T0.13`, `T1.1`–`T1.9`, `T2.1`, `T2.6`, `T3.10`, `T3.11`, `T3.12` | `ZeroThirdPartyDeps`, `CoverageGateAndHygieneRules` (`GOTOOLCHAIN=local`), `npm ci --offline`, `verify-atlas-portal.mjs` |
| **`ENF-07`** | Sécurité d'exécution `SEC-EXEC-01` (liste blanche AST, zéro shell, zéro `unsafe` Linux/confinement Win32 strict) | `T0.6`, `T0.8`, `T0.13`, `T3.3`, `T3.4` | `NoShellInjection`, `NoUnsafeImports`, `TestInvariantCheckersRejectViolations` (`PROTO-04`), `cockpit/internal/invariants_test.go` |
| **`ENF-08`** | Souveraineté budgétaire `0 CU` (`SEC-CU-01`, `NoHybridFlagOutsideColab`) & codes `ARC-07` (`4`/`5`) | `T0.1`, `T0.6`, `T0.9`, `T0.12`, `T0.13`, `T3.2`–`T3.5`, `T3.8`, `T3.11` | `ZeroCULocalPaths`, `NoColabTPU`, `TestRunExitCodesARC07`, `TestNoHybridFlagOutsideColab`, `TestExecuteRejectsColabTarget` |
| **`ENF-09`** | Atomicité, propreté transactionnelle, `stderr <= 64 Kio`, zéro empreinte disque persistante par défaut (`D-08`, `0 o` résiduel) | `T0.8`, `T0.9`, `T0.10`, `T0.12`, `T1.4`, `T1.5`, `T1.7`, `T1.10`, `T1.11`, `T2.1`, `T2.7`, `T2.8`, `T2.10`, `T3.2`, `T3.6`–`T3.12` | `TestProtocolBoundedStderrRing64KiB`, `TestContractZeroResidualDiskOnSuccessErrorTimeoutSignal`, `test_slab_raii_and_sigterm_zero_residual`, `TestE2E_OOC_TimeoutAndSignal_Exit5_ZeroResidual`, `TestExecuteDefaultSciZeroResidualAndSpillCleanupOnFailure` |
| **`ENF-10`** | Encodage UTF-8 sans BOM + LF strict, PS 5.1 ASCII pur, zéro contournement lint/`#pragma`, liens Markdown `PRE-16`, règle anti-triche couverture | `T0.1`, `T0.11`, `T0.12`, `T0.13`, `T1.1`–`T1.9`, `T1.11`, `T2.9`, `T2.10`, `T3.10` | `EncodingAndLF`, `PowerShell51Rules`, `NoUnjustifiedNolint`, `MarkdownLinksValid`, `TestInvariantCheckersRejectViolations` |
| **`ENF-11`** | Porte couverture bloquante **strictement `> 90,0 %`** (`<= 90,0 %` échoue) sur Go (`>= 95 %` `fibc`/`oracle`), C++20, code hôte CUDA + `100 %` kernels `compute-sanitizer`, Cockpit Go + Vitest, avec purge profils `D-08` | `T0.3`–`T0.5`, `T0.12`, `T0.13`, `T1.1`–`T1.11`, `T2.6`, `T2.9`, `T3.1`–`T3.11` | `scripts/check.sh`, `scripts/check.ps1`, `CoverageGateAndHygieneRules`, `make -C engines/cpu coverage`, `make -C engines/cuda coverage-host test-sanitizer`, `cockpit/Makefile coverage-check`, `check-coverage-gate.mjs` |
| **`SEC-CERT-01`** | Portée honnête de `TitanCert` (`CERT_CONSISTENT_NOT_E2E_PROOF` sur `.cert.json` vs `VERIFIED_END_TO_END` sur `.fibc`, jamais `VERIFIED` seul en UI) | `T0.5`, `T0.9`, `T0.10`, `T1.9`, `T1.10`, `T1.11`, `T3.1`, `T3.2`, `T3.4`, `T3.5`, `T3.6`–`T3.11` | `TestRunCalcVerifyAndHonestCertStatus`, `TestVerifyFilePreservesHonestCertStatus`, `fibTitanExpert.test.tsx` (`queryByText(/^VERIFIED$/).toBeNull()`) |
| **`SEC-CERT-02`** | Contrôles algébriques exacts (`c.N <= MaxSupportedIndex`, `ExactBitlen` 128b, `low_limbs`, `VerifyTopLimbsBinet`, zéro hardcode `ParentCassiniOK`/`StepModOK` sur `.fibc`) | `T0.5`, `T0.9`, `T1.3`, `T1.4`, `T1.9`, `T1.10`, `T1.11`, `T3.2`, `T3.5` | `TestExactBitlen128AdversarialNStar`, `TestVerifyCertCoreFailClosedAndV11Hooks`, `TestVerifyTopLimbsBinetRejects1ULP`, `TestCLICalcVerifyTitanCertV11MerkleEd25519` |
| **`SEC-CERT-03`** | Extension rétrocompatible `TitanCert v1.1` (Merkle RFC 6962 + Ed25519 `0600` local / clé éphémère RAM Colab) | `T0.5` (hooks), `T1.3`, `T1.8`, `T1.9`, `T1.10`, `T1.11`, `T3.5` | `TestMerkleCVE20122459RightPromotion`, `TestEd25519SignVerifyAndKeyPerms`, `TestColabEphemeralEd25519ZeroizedInRAM` |
| **`SEC-CERT-04`** | Non-objectif documenté : preuve succincte opposable à un tiers sans `.fibc` ni recalcul indépendant | `T0.1` (`ADR-0001`), `T0.5`, `T0.9`, `T3.8` (`SEC-CERT-01` UI) | Documenté dans `ADR-0001 v2.2`, libellé `verify` (`notice`) et inspecteur `FibTitanExpertView` |

#### 6.2.3 Décisions Actées (`D-01` à `D-10`)

| ID | Décision | Tâches propriétaires |
|---|---|---|
| **`D-01`** | Double profil disque normatif (Profil A `C:` `~412 Gio` / Profil B `>= 515 Gio` ou `>= 1 To`) + garde `min(statfs, /mnt/c)` | `T0.1`, `T0.6`, `T2.4`, `T2.5`, `T2.10`, `T3.3`, `T3.8` |
| **`D-02`** | Calibration `B_leaf_GPU = 1,50 Gio` + GPU-Garner local (`<= 12,0 Gio` VRAM, `VmHWM ~ 6,0 Gio`) & Datacenter (`2,50 / 4,00 / 8,00 / 10,00 Gio`) | `T0.1`, `T0.6`, `T1.6`, `T1.7`, `T1.10`, `T1.11`, `T2.5`, `T3.5`, `T3.8` |
| **`D-03`** | `TitanCert v1.1` (Merkle `16 Mio` + Ed25519 `0600` local / clé éphémère RAM Colab) & Checkpointing `M2` auto-purgé | `T0.1`, `T0.5`, `T1.3`, `T1.4`, `T1.8`, `T1.9`, `T1.10`, `T1.11`, `T2.7`, `T3.5`, `T3.8` |
| **`D-04`** | Retrait du plancher `8` premiers ; plage stricte `16..32` premiers de 63 bits (`16` défaut) | `T0.1`, `T0.5`, `T0.8`, `T0.9`, `T1.5`, `T1.9`, `T1.11`, `T3.1`, `T3.3` |
| **`D-05`** | Fusion `bin == sci` (`+0,00×`) : `.fibc` opt-in `F(1T)`/`F(2T)`/`F(2,42T)` sur `C:`, `3,21T..4,39T` Profil B | `T0.1`, `T0.6`, `T2.3`, `T2.4`, `T2.5`, `T2.10` |
| **`D-06`** | Critère d'acceptation `M0` (`check.sh` WSL2 `go 1.26` + `check.ps1` Windows PS 5.1 100 % verts) | `T0.1`, `T0.12`, `T0.13` |
| **`D-07`** | Réalignement codes de sortie `ARC-07` (`4` infra/ressource/E-S, `5` timeout/signal) | `T0.1`, `T0.8`, `T0.9`, `T0.10`, `T1.10`, `T2.8`, `T3.2`, `T3.11` |
| **`D-08`** | Zéro empreinte disque persistante par défaut (`100 %` temporaire/ckpt libéré, `<= 4 Kio` stats/`TitanCert`, purge profils couverture) | `T0.1`, `T0.5`, `T0.7`–`T0.10`, `T0.12`, `T0.13`, `T1.4`, `T1.5`, `T1.7`, `T1.9`–`T1.11`, `T2.1`, `T2.3`, `T2.7`–`T2.10`, `T3.1`–`T3.11` |
| **`D-09`** | Intégration complète boîte noire 5e moteur dans `cockpit/` + orchestrateur Colab dédié `cockpit/internal/colab/fibtitan.go` | `T0.1`, `T3.1`–`T3.12` |
| **`D-10`** | Porte qualité bloquante couverture strictement `> 90,0 %` multi-couches (`>= 95 %` `fibc`/`oracle`) + `100 %` kernels `compute-sanitizer` | `T0.1`, `T0.12`, `T0.13`, `T1.1`–`T1.11`, `T2.9`, `T3.1`–`T3.10` |

#### 6.2.4 Écarts Prévenus par Construction (`E-01` à `E-24`)

| Écart | Jalon PRD | Tâches de prévention greenfield | Mécanisme / Test de non-régression |
|---|---|---|---|
| **`E-01`** | `M0` *(renforcé `M1`)* | `T0.5`, `T0.9`, `T0.10`, `T1.9`, `T1.10`, `T3.2` | `ExactBitlen` 128b, borne `c.N`, `low_limbs`, `VerifyTopLimbsBinet`, `CERT_CONSISTENT_NOT_E2E_PROOF`, `ParentCassiniOK`/`StepModOK` `*bool,omitempty` jamais codés en dur sur `.fibc` |
| **`E-02`** | `M1` | `T1.4`, `T1.5`, `T1.9`, `T1.10`, `T1.11` | Passe unique C++20 alimentant SHA-256 + Merkle + témoins + `.fibc.tmp` (`test_single_pass_e02_and_fault_detection`) |
| **`E-03`** | `M0` | `T0.6`, `T0.12` | Scission `probe_unix.go` / `probe_windows.go` (`kernel32.dll`), arrêt `parent == probePath`, `TestProbeWindowsMissingDriveTerminates`, `check.ps1` `10/10` paquets |
| **`E-04`** | `M0` / `M2` | `T0.6` (`M0`), `T2.1`, `T2.10` (`M2`) | Sonde *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))` (`TestProbeWSL2FailClosedMinMntC`) + mesure `VHDX_Phys` & UNMAP à `F(1T)` (`T2.10`) |
| **`E-05`** | `M1` | `T0.6`, `T1.6`, `T1.7`, `T1.10`, `T1.11` | `DefaultGPULeafLimbs = 3 << 26` (`1,50 Gio`) + GPU-Garner `VmHWM ~ 6 Gio` + garde `PeakRAMBytes <= RAMAvail` (`TestPlanExecutionRejectsPeakRAMAboveAvail`) |
| **`E-06`** | `M0` | `T0.6`, `T0.7`, `T0.9` | Garde pré-vol `--engine inproc` via `ProbeRAMOnly` -> `ExitRuntimeIO = 4` (`TestComputeSingleRAMGuardE06`) |
| **`E-07`** | `M0` | `T0.8`, `T0.13` | `NoShellInjection` AST couvrant `cmd.Path`, imports renommés `os/exec`, `exec.Cmd{}`, `*ast.BinaryExpr`, `os.StartProcess`, `syscall.Exec` + tests négatifs `PROTO-04` |
| **`E-08`** | `M0` | `T0.5`, `T0.8`, `T0.9` | `MinChallengePrimes = 16` strict (`16..32`), rejet `8` en CLI (`exit 2`), `oracle` (`exit 3`) et worker C++20 |
| **`E-09`** | `M1` | `T0.8`, `T0.9`, `T1.5`, `T1.7`, `T1.10`, `T1.11` | Propagation `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode` dans `INIT` + re-planification `PlanExecution` sur repli `cuda -> cpu` (`TestFallbackCudaToCpuReplansGeometry`) |
| **`E-10`** | `M1` | `T0.7`, `T0.8`, `T0.9`, `T1.4`, `T1.5`, `T1.10`, `T1.11` | `fastpath.ComputeDAG` (`ctx`, sans import `dag` -> `10/11/4` intact) + `INIT.dag` (ou reconstruction déterministe si `> 4 096 o`) + `test_dag_execution_list_e10` |
| **`E-11`** | `M0` | `T0.6`, `T0.9` | Prédicat unique `sysinfo.ShouldUseInproc` partagé par `plan`, `calc`, `list` (`TestPlanExecutionParityE11AndInprocGuardE06`, `TestPlanCalcRoutingParityZeroProbe`) |
| **`E-12`** | `M0` | `T0.8` | `io.LimitReader(r, MaxLineBytes+1)` + `cmd.Process.Kill()` avant `cmd.Wait()` (`TestProtocolOversizedLineRejected`, `TestProtocolKillsWorkerOnHandshakeError`) |
| **`E-13`** | `M0` | `T0.1`, `T0.12`, `T0.13` | `go 1.26` dans `go.mod`, détection Go `>= 1.26` dans `Makefile`/`check.sh`, `GOTOOLCHAIN=local` |
| **`E-14`** | `M0` | `T0.9`, `T0.12`, `T0.13` | `io.LimitReader` `<= 64 Kio` sur `.cert.json`, `printHelp`, booléens `=false`, rejet `--leaf-limbs 1..31`, rejet `-o` en `sci`, portes `> 90 %`/`>= 95 %` & purge `trap EXIT`/`try-finally` |
| **`E-15`** | `M2` | `T2.3`, `T2.4`, `T2.5`, `T2.10` | `M2-A` ($D_k$ `{6..2}` complément à deux, `ram_leaf`, `<= 2,05×`/`<= 2,35×`), `M2-C` (`SB2x2` `<= 1,80×`), `bin == sci` (`+0,00×`) |
| **`E-16`** | `M2` | `T2.3`, `T2.4`, `T2.5`, `T2.10` | Cache RAM `39 Gio` + `io_uring` `O_DIRECT` `2 Mio` `QD=16` + solveur coût total `T_GPU + T_NVMe` |
| **`E-17a`** | `M0` | `T0.9`, `T0.10`, `T0.13` | `Version = "0.1.0-m0"` (puis `0.1.0-m1` / `0.2.0-m2`), codes `ARC-07` `ExitRuntimeIO = 4` / `ExitTimeout = 5`, `MarkdownLinksValid` |
| **`E-17b`** | `M1` / `M2` | `T1.1`–`T1.5` (`M1`), `T2.1`, `T2.2`, `T2.5` (`M2`) | Garde `incoming > 0` Garner, `ThreadPool` exception-safe, 4 gardes `format_scientific_61`, `SlabFile` `fallback_id` atomique / `pwrite==0` / `sizeof(off_t)>=8`, `div_exact_odd_mag<15>` mono-passe, bornes `toom_ooc` alignées Go/C++ |
| **`E-18`** | `M3` | `T3.1`, `T3.2`, `T3.6`, `T3.8`, `T3.9` | `IndicatorsO1.EstimatedDigits` en `,string`, tous les `uint64`/`[]uint64` de `TitanCertDTO`/`DoctorReport`/`PlanReport`/`TargetExecutionResult` en chaînes ASCII + `BigInt` / `formatUint64Grouped` côté TS |
| **`E-19`** | `M0` | `T0.8` | Tampon circulaire borné `<= 64 Kio` pour `cmd.Stderr` (`TestProtocolBoundedStderrRing64KiB`) |
| **`E-20`** | `M0` | `T0.1`, `T0.12`, `T0.13` | `.golangci.yml` v2, `.gitignore` étendu, `14/14` sous-tests `TestRepoInvariants` (dont `SkillsHygiene`, `CoverageGateAndHygieneRules`, `NoBase10Residuals`, `NoUnsafeImports`) + tests négatifs `PROTO-04` |
| **`E-21`** | `M0` | `T0.9` | `ParseIndex` strict `ENG-ALL-01` rejetant espaces, zéros de tête et `_` extrêmes (`TestParseIndexStrictENGALL01`) |
| **`E-22`** | `M1` / `M2` | `T0.2`, `T0.7`, `T1.2`–`T1.4` (`M1`), `T2.2`, `T2.3` (`M2`) | Garde `bitlen <= 2^61` dans `round_bf_to_u128`, `exact_in = (skipped_limbs == 0)`, `SignedSlab::assert_positive_or_zero` (`test_signed_slab_negative_rejected`), commentaires exacts 2-carrés `V3` & Winograd |
| **`E-23`** | `M1` | `T1.2`, `T1.5`, `T1.11` | `alignas(64) next_idx_`, chunking adaptatif, parallélisation `r0` blocs / `num_blocks < 24` / `from_u64` / point-mul (`test_ntt_24t_scaling_and_determinism` + cible `bench-scaling`) |
| **`E-24`** | `M2` | `T1.3` (hook), `T2.6`, `T2.10` | Voie rapide `SHA-NI` (`__builtin_cpu_supports("sha")` + `[[gnu::target("sha,ssse3,sse4.1")]]`, `>= 1,80 Go/s`, repli scalaire bit-exact) |

#### 6.2.5 Registre des Risques (`R-01` à `R-08`)

| Risque | Description synthétique | Tâches d'atténuation | Tests / Contrôles clés |
|---|---|---|---|
| **`R-01`** | Croissance VHDX WSL2 malgré `PUNCH_HOLE` | `T0.6`, `T2.1`, `T2.10` | `TestProbeWSL2FailClosedMinMntC`, `test_slab_punch_hole_4mib_zero_blocks` (`4–16 Mio`), mesure `VHDX_Phys` & UNMAP à `F(1T)` |
| **`R-02`** | OOM hôte WSL2 (`50,98 Gio`) ou pagination WDDM VRAM (`> 12,0 Gio`) | `T0.6`, `T1.6`, `T1.10`, `T2.5`, `T3.5` | `B_leaf_GPU = 1,50 Gio` + GPU-Garner (`test_cuda_1_5gio_leaf_vram_vmhwm`), `TestPlanExecutionRejectsPeakRAMAboveAvail`, `RAM_tot <= RAMAvail - 6 Gio` |
| **`R-03`** | Chute débit NVMe post-cache SLC sous `3,0 Go/s` sur `100+ Gio` | `T2.5`, `T2.7`, `T2.10` | Calibration `3,0 Go/s` soutenu dans `SolveOptimalToomChain`, validation palier `F(500B)`/`F(1T)` avant `F(2T)`, checkpointing `fibtitan-ckpt-v1` |
| **`R-04`** | Usure TBW SSD grand public | `T2.3`–`T2.5`, `T2.10` | Interdiction campagne `>= 1T` avant fermeture `E-15`/`E-16`, `M2-A`/`M2-C` ramenant les écritures à `~1,4 / 4,5 / 16 Tio`, suivi SMART TBW dans `T2.10` |
| **`R-05`** | Bridage thermique portable (`RTX 5080 Laptop`) | `T1.6`, `T2.10`, `T3.5` | Marge conservative `5–10 %`, GPU `10–15 %` de `T_tot` à `2T`, profil thermique suivi en campagne `T2.10` |
| **`R-06`** | Sur-confiance dans un `.cert.json` seul pris pour une preuve opposable | `T0.5`, `T0.9`, `T0.10`, `T1.9`, `T1.10`, `T3.2`, `T3.8`, `T3.9` | `CERT_CONSISTENT_NOT_E2E_PROOF` (jamais `VERIFIED` seul en CLI ni en UI `SEC-CERT-01`), preuve bout-en-bout réservée au `.fibc` opt-in |
| **`R-07`** | Régression d'intégration Cockpit/harnais liée aux codes `4`/`5` | `T0.9`, `T0.10`, `T1.10`, `T3.2`, `T3.11` | Réalignement normatif `ARC-07` (`D-07`) vérifié par `TestRunExitCodesARC07`, `exitnorm_test.go`, `TestFibTitanExitCodesARC07` |
| **`R-08`** | Blocage `/tmp` Colab (`~166–226 Gio`), expiration proxy SSH (`50/60 min`), préemption, `HTTP 503` (`G4`/`H100`) | `T3.3`, `T3.5`, `T3.8`, `T3.10` | Sonde préalable `< 0,15 CU` (`ProbeColabHost`), rejet dur `>= 2T` (`exit 4`/`ErrPreflightDisk`), `F(1T)` conditionnel `/tmp >= 197 Gio` & `>= 2 Go/s`, `SessionMonitor` `50/60 min`, `HTTP 503 -> ErrColabRateLimit`, niche `F(250B)..F(500B)` `100 %` RAM |
