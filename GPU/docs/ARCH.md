# Architecture de FibTitan (`GPU/`)

> **Ce document expose la narration architecturale ; [`docs/architecture/`](architecture/README.md) contient les diagrammes détaillés** — à l'exception du flux d'exécution CLI illustré directement en [§6](#6-flux-dexécution-cli). Le graphe Go est verrouillé par bijection stricte à **11 paquets / 13 arêtes / 4 feuilles pures** (`13 direct internal imports` sur `11 packages`) dans [`internal/arch_test.go`](../internal/arch_test.go).

## 0. Carte des figures

Le corpus architectural de `GPU/` comprend **10 diagrammes Mermaid** : 9 sous [`docs/architecture/`](architecture/README.md) et 1 intégré en [§6](#6-flux-dexécution-cli).

| Figure (Mermaid) | Objet représenté | Section liée |
|---|---|---|
| [`system-context.md`](architecture/system-context.md) | C4-1 : frontières entre opérateur, orchestrateurs externes, OS/NVMe, GPU NVIDIA et navigateur WASM | [§1](#1-vue-densemble-du-module) |
| [`container-diagram.md`](architecture/container-diagram.md) | C4-2 : binaires Go (`fibtitan`, `titancert-wasm`), paquets `internal/*`, workers C++20/CUDA et portail statique | [§2](#2-architecture-de-haut-niveau-clean-architecture) |
| [`dependency-graph.md`](architecture/dependency-graph.md) | Les **13 arêtes d'import internes** sur **11 paquets Go** + frontière IPC JSONL v4 vers les workers natifs | [§2](#2-architecture-de-haut-niveau-clean-architecture), [§3](#3-structure-des-répertoires) |
| [`component-diagram.md`](architecture/component-diagram.md) | `classDiagram` : `cli.Command`, `sysinfo.ExecutionPlan`, `protocol.SessionConfig`, `fastpath`, `dag`, `fibc`, `oracle` | [§4](#4-paquets-go-workers-natifs-et-types-clés) |
| [`patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md) | Contrats publics Go, DTOs WASM, messages JSONL v4 et crochet natif `LeafMulHook` | [§5](#5-patrons-de-conception) |
| Intégré en [§6](#6-flux-dexécution-cli) | `cmd/fibtitan` → `cli.Run` → 8 sous-commandes → codes de sortie normalisés (`0/2/3/4/5`, `ARC-07`) | [§6](#6-flux-dexécution-cli) |
| [`flows/plan-probe-flow.md`](architecture/flows/plan-probe-flow.md) | Sonde paresseuse `sysinfo.Probe` et planification `PlanExecution` (`R0..R3`, Profils A/B, `SolveOptimalToomChain`) | [§8](#8-planification-pré-vol-et-profils-matériels) |
| [`flows/ipc-commit-challenge.md`](architecture/flows/ipc-commit-challenge.md) | Protocole IPC JSONL v4 `Commit-Then-Challenge` (`INIT` → `COMMIT_ITEM` → `CHALLENGE_ITEM` → `PROOF_ITEM` → `DONE`) | [§7D](#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm) |
| [`flows/ooc-toom-pipeline.md`](architecture/flows/ooc-toom-pipeline.md) | Pipeline `R3` Out-of-Core : Takahashi → Toom-2..6 / `SB2x2` / `SB3x3` → `SlabFile` 3 étages + `PUNCH_HOLE` → purge intégrale des fichiers temporaires (`D-08`) | [§7B](#7b-feuille-ntt-15-smooth-3x64-bits-et-crt-garner-192-bits-r2), [§7C](#7c-pipeline-out-of-core-toom-cook-slabfile-et-d-08-r3) |
| [`flows/wasm-verifier-flow.md`](architecture/flows/wasm-verifier-flow.md) | Vérificateur hors-ligne `titancert-wasm` et streaming `File.slice()` `16 MiB` en RAM navigateur $O(1)$ | [§7D](#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm) |

Documents de référence complémentaires :
- [`../../Docs/das/13-moteurs-calcul-fibonacci.md`](../../Docs/das/13-moteurs-calcul-fibonacci.md) — chapitre 13 du DAS 2027 (synthèse comparée `CPU/`/`GPU/` et vulgarisation).

| Document | Rôle |
|---|---|
| [`patterns/design-patterns.md`](architecture/patterns/design-patterns.md) | Inventaire autoritaire des patrons architecturaux de `GPU/` et sites d'implantation |
| [`validation/validation-report.md`](architecture/validation/validation-report.md) | Vérification reproductible du DAG `11/13/4`, des 14 invariants AST et des portes C++20/CUDA/WASM |
| [`BUILD.md`](BUILD.md) | Compilation Go, workers natifs C++20/CUDA, vérificateur WASM et cibles `Makefile` |
| [`PORTABILITY.md`](PORTABILITY.md) | Matrice OS/architectures, chaîne d'E/S Linux à 3 étages, confinement `unsafe` Windows et cibles CUDA `sm_80..sm_120` |
| [`PERFORMANCE.md`](PERFORMANCE.md) | Jalons `[MESURÉ]` jusqu'à `F(1T)`, micro-benchmarks natifs, calibration `B_leaf_GPU` et enveloppes `[PROJETÉ]` trans-téra (`F(1,5T)..F(4,39T)`) |
| [`TESTING.md`](TESTING.md) | Stratégie de qualification en 6 couches, planchers de couverture, 12 vecteurs dorés, 3 fuzzers et 14 invariants |
| [`REFERENCES.md`](REFERENCES.md) | Bibliographie numérotée (`[1]`–`[14]`) des algorithmes arithmétiques, Out-of-Core et cryptographiques |
| [`audits/INDEX.md`](audits/INDEX.md) | Index de traçabilité des identifiants normatifs et d'audit vers les ADR et gardes mécaniques |
| [`docs/adr/`](adr/) | Décisions d'architecture locales ([ADR-0001](adr/0001-architecture-fibtitan.md), [ADR-0002](adr/0002-lucas-lucc-titancert-v12.md)) et gabarit ([`0000-template.md`](adr/0000-template.md)) |

## 1. Vue d'ensemble du module

**FibTitan** (`github.com/agbruneau/Fib/GPU`) est le moteur autonome hybride CPU, CUDA et Out-of-Core du monorepo, conçu pour évaluer exactement $F(N)$, $L(N)$ et la paire simultanée $(F(N), L(N))$ (`--sequence fib|lucas|pair`) de $N = 0$ jusqu'à `MaxSupportedIndex = 2_500_000_000_000_000_000` ($2{,}5 \times 10^{18}$, `MaxBitlen = 2^61`), avec preuve cryptographique `TitanCert v1/v1.1/v1.2` et vérificateur public WebAssembly hors-ligne ([ADR-0001](adr/0001-architecture-fibtitan.md), [ADR-0002](adr/0002-lucas-lucc-titancert-v12.md)).

- **Toolchain Go** : `go 1.26.1` (`0` dépendance tierce, `0` `go.sum`, `0` `package.json`).
- **Workers natifs sans bibliothèque externe** : C++20 (`fibtitan-cpu`, `-march=x86-64-v3` / `-march=armv8.2-a`) et CUDA C++20 (`fibtitan-cuda`, `--cudart static`, `sm_80..sm_120` + PTX `compute_120`, `12` kernels à `0` spill registre — `[MESURÉ]` `300/300` instanciations), validés par `readelf -d` (`0` dépendance vers `libgmp`, `libzstd`, `libcudart`, `libcufft`, `libcrypto`, `libssl`, `liburing` ou `libaio`).
- **Invariants de sûreté et d'hygiène ([`internal/invariants_test.go`](../internal/invariants_test.go) + [`scripts/verify_invariants.go` (racine)](../../scripts/verify_invariants.go))** : isolation boîte noire (`0` import inter-modules), exécution directe sans shell sur liste blanche AST (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`, `SEC-EXEC-01`), `0` `unsafe` sur `100 %` du code Linux/WSL2/WASM (confinement Windows strict à `internal/sysinfo/probe_windows.go` pour `3` appels Win32 `kernel32.dll`), `0` instruction AVX-512 `zmm`, `0` conversion base 10 sur les résultats, `0 CU` local (aucun appel cloud) et zéro empreinte disque persistante par défaut (`D-08`).

> **Figure — [`architecture/system-context.md`](architecture/system-context.md).** `FibTitan` interagit uniquement avec l'opérateur (ou en boîte noire CLI `--json` avec `Colab/` et `Cockpit/`), le noyau OS / système de fichiers `ext4` NVMe, le GPU NVIDIA local/distant et, pour la vérification publique hors-ligne, un navigateur Web exécutant `titancert.wasm`.

## 2. Architecture de haut niveau (Clean Architecture)

L'orchestrateur Go suit un graphe orienté acyclique strict à **11 paquets / 13 arêtes / 4 feuilles pures** :

- **Points d'entrée (`cmd/fibtitan`, `cmd/titancert-wasm`)** : exécutable CLI avec gestion des signaux `SIGINT`/`SIGTERM` (`cmd/fibtitan` → `internal/cli`) et module WebAssembly sans dépendance réseau (`cmd/titancert-wasm` → `internal/fibc`, `internal/oracle`).
- **Couche application (`internal/cli`)** : parseur manuel sans `flag`, validation stricte des 8 sous-commandes (`calc`, `list`, `verify`, `plan`, `doctor`, `campaign`, `version`, `help`), écriture atomique, coupe-circuits de campagne trans-téra et classification des `13` codes structurés `ErrCode*`.
- **Exécution en processus et transport IPC (`internal/fastpath`, `internal/protocol`)** : évaluation directe des régimes $\mathcal{R}_0$ (`uint64`) et $\mathcal{R}_1$ (`math/big` Takahashi + Lucas + évaluation d'un `DAGPlan` découplé) dans `fastpath`, et session subprocess JSONL v4 `Commit-Then-Challenge` bornée (`MaxLineBytes = 4096`, `MaxStderrBytes = 64 KiB`) dans `protocol`.
- **Feuilles pures (`internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`)** : `0` import interne — planificateur Milestone DAG, codecs `"FIBC"`/`"LUCC"` v1 + Merkle RFC 6962 + `sci61` $O(1)$, oracle mathématique Q128/Binet 832 bits/`TitanCert`/Ed25519, et sonde matérielle + solveur Toom-Cook OOC.
- **Paquets de tests racine (`internal`, `contracts`)** : portes d'architecture/invariants AST et tests de contrat E2E multi-régimes avec `12` vecteurs dorés (`6 .fibc` + `6 .lucc`).

> **Figures — [`architecture/dependency-graph.md`](architecture/dependency-graph.md) et [`architecture/container-diagram.md`](architecture/container-diagram.md).**

## 3. Structure des répertoires

```text
GPU/
├── cmd/
│   ├── fibtitan/          # Point d'entrée CLI Go (signaux OS -> cli.Run)
│   └── titancert-wasm/    # Vérificateur cryptographique WASM 0-dep (verifier.go, main_wasm.go, main_stub.go)
├── internal/
│   ├── arch_test.go       # Garde bijective du DAG (11 paquets / 13 arêtes / 4 feuilles pures)
│   ├── invariants_test.go # 14 invariants de dépôt (dont liens Markdown) + témoins négatifs en mémoire
│   ├── cli/               # Parseur manuel, 8 sous-commandes, écriture atomique, harnais campaign, 13 ErrCode*
│   ├── dag/               # Planificateur Milestone DAG dédupliqué (SMALL, ADD_DELTA, TRIPLE, DOUBLE, DOUBLE_ADD1)
│   ├── fastpath/          # Évaluation en processus R0 (uint64) et R1 (Takahashi + Lucas + ComputeDAG)
│   ├── fibc/              # Codecs FIBC v1 & LUCC v1, BoundarySHA256, Merkle RFC 6962, sci61 O(1), 3 fuzzers
│   ├── oracle/            # ExactBitlen/Lucas Q128, Binet 832b, Sinclair-7, Pell, TitanCert v1/v1.1/v1.2, Ed25519
│   ├── protocol/          # Protocole IPC JSONL v4 Commit-Then-Challenge et supervision subprocess sans shell (SEC-EXEC-01)
│   └── sysinfo/           # Sonde paresseuse RAM/disque/WSL2/GPU/I/O, profils A/B, calibration VRAM et solveur Toom
├── engines/
│   ├── common/            # 12 en-têtes C++20 partagés (NTT 15-smooth, Garner 192b, Toom OOC, SlabFile, checkpoints)
│   ├── cpu/               # Worker natif fibtitan-cpu (C++20 x86-64-v3 / armv8.2-a) + suite ASan/UBSan/TSan/gcov
│   └── cuda/              # Worker natif fibtitan-cuda (CUDA C++20 sm_80..sm_120, 12 kernels 0 spill) + tests hôte/GPU
├── web/verifier/          # Portail statique hors-ligne ES2022 // @ts-check (0 package.json, 0 CDN, File.slice 16 MiB)
├── contracts/             # Suites de contrat CLI et jalons M1/M2 + 12 vecteurs dorés figés (fib_*.fibc, lucas_*.lucc)
├── scripts/               # tools.env, check.ps1 (Windows), check.sh (Linux/WSL2)
└── docs/                  # Guides d'architecture, algorithmes, ADRs (0000-0002), diagrammes C4/flux et audits
```

## 4. Paquets Go, workers natifs et types clés

- **`internal/cli`** : `Command`, `ParseArgs`, `ParseIndex`, `Run`, `ClassifyErrorCode`, `CheckpointManifest`, `DoctorJSONReport`, `CalcJSONReport`, `ListJSONReport`, `VerifyJSONReport`, `CampaignReport`, constantes `ExitOK`..`ExitTimeout` et `ErrCodeOK`..`ErrCodeCanceled`.
- **`internal/sysinfo`** : `HostInfo`, `PlanOptions`, `ExecutionPlan`, `ToomPlanRequest`, `ToomPlan`, `Probe`, `ProbeRAMOnly`, `ShouldUseInproc`, `CalibrateGPULeafLimbs`, `Next15SmoothLen`, `PlanExecution`, `SolveOptimalToomChain`.
- **`internal/protocol`** : `InitMessage`, `ProgressMessage`, `CommitItemMessage`, `ChallengeItemMessage`, `ProofItemMessage`, `DoneMessage`, `ErrorMessage`, `SessionConfig`, `SessionResult`, `RunWorkerProcess`.
- **`internal/fastpath` & `internal/dag`** : `dag.BuildPlan`, `dag.Plan`, `dag.Node`, `fastpath.Options`, `fastpath.ComputeSingle`, `fastpath.ComputeDAG`, `fastpath.EstimateR1RAMBytes`.
- **`internal/fibc` & `internal/oracle`** : `fibc.WriteFrame`, `fibc.WriteLucasFrame`, `fibc.InspectSingleFrame`, `fibc.InspectMixedFrameStream`, `fibc.FormatScientific61`, `fibc.VerifyMerkleInclusion`, `oracle.TitanCertificate`, `oracle.ExactBitlen`, `oracle.ExactBitlenLucas`, `oracle.VerifyTopLimbsBinet`, `oracle.VerifyLucasTopLimbsBinet`, `oracle.CheckPellIdentityMod`, `oracle.VerifyCertJSON`, `oracle.CompareCerts`.
- **`cmd/titancert-wasm`** : `VerifyCertJSON`, `CompareCertsJSON`, `NewFrameVerifier`, `FrameVerifier` (`PushChunk`, `Finish`), `VerifyMerkleInclusionJSON`.
- **`engines/common` & `engines/cuda`** : `titan::common::HugeU64Vec`, `SlabFile` (`io_uring_direct` / `pread_pool_direct` via `DirectPreadPoolEngine` / `buffered_fadvise`), `SlabDiskTracker`, `SlabBigInt`, `SignedSlab`, `LeafMulHook`, `garner_192_fast`, `Sha256` (SHA-NI / ARMv8.2 `+crypto`), `titan::cuda::CudaLeafConfig`, `CudaLeafEngine`, `PrimeTwiddlePack`, `PrimeNttPlan`.

> **Figure — [`architecture/component-diagram.md`](architecture/component-diagram.md).**

## 5. Patrons de conception

`FibTitan` combine l'aiguillage multi-régimes paresseux (`R0..R3`), l'isolation processus par protocole `Commit-Then-Challenge` JSONL v4, l'allocation alignée `2 MiB` THP (`HugeU64Vec`) couplée à une chaîne d'E/S Linux à 3 étages avec perforation à la volée (`PUNCH_HOLE`), l'optimisation de coût total `T_GPU + T_NVMe` pour le tuilage Toom-Cook, et le scellement cryptographique *fail-closed* sans empreinte disque résiduelle par défaut (`D-08`). Voir [`docs/architecture/patterns/design-patterns.md`](architecture/patterns/design-patterns.md) et [`docs/architecture/patterns/interface-hierarchy.md`](architecture/patterns/interface-hierarchy.md).

## 6. Flux d'exécution CLI

```mermaid
flowchart TD
    A["cmd/fibtitan/main.go: signal.NotifyContext"] --> B["cli.Run -> ParseArgs (parseur manuel sans flag)"]
    B --> C{"Sous-commande ?"}
    C -- "version / help" --> D["Sortie version ou aide -> ExitOK (0)"]
    C -- "doctor / plan" --> E["doctor (Probe) / plan (Probe paresseuse + PlanExecution) — 0 CU, 0 donnée persistante -> ExitOK (0) / ExitRuntimeIO (4)"]
    C -- "verify" --> F["Inspection streaming O(1) (.fibc / .lucc / pair) ou VerifyCertJSON (.cert.json) — VERIFIED_END_TO_END ou CERT_CONSISTENT_NOT_E2E_PROOF (ExitOK 0 / ExitVerifyFail 3)"]
    C -- "campaign" --> G["Pré-vol doctor+plan multi-paliers — garde TBW + débit NVMe >= 3,0 Go/s — contrôle 0 o résiduel (D-08) — campaign_report.{json,md}"]
    C -- "calc / list" --> H{"--resume absent et sysinfo.ShouldUseInproc(engine, maxN, leafLimbs) ?"}
    H -- "oui (inproc, ou auto <= 50M sans --leaf-limbs)" --> I["fastpath.ComputeSingle / ComputeDAG (0 subprocess, 0 sonde nvidia-smi)"]
    H -- "non (R2 / R3, cpu/cuda, --leaf-limbs ou --resume)" --> J["sysinfo.Probe + PlanExecution (sûreté FS, budgets RAM et disque min(statfs(spill), statfs(/mnt/c)))"]
    J --> K["protocol.RunWorkerProcess (fibtitan-cpu | fibtitan-cuda, JSONL v4 Commit-Then-Challenge)"]
    I --> L["Scellement atomique opt-in (-o / --cert-out) + purge temporaire garantie (D-08) -> codes de sortie (0/2/3/4/5, ARC-07)"]
    K --> L
```

1. **`cmd/fibtitan/main.go`** installe `signal.NotifyContext` (`SIGINT`, `SIGTERM`) et délègue à `cli.Run`.
2. **`ParseArgs`** valide la sous-commande, les indices (`ParseIndex` avec suffixes `k`/`m`/`b`/`g`/`t` et séparateurs `_`), les bornes d'options et le délai par défaut (`DefaultCalcTimeout = 120m` sur `calc` et `list`) ; toute erreur de syntaxe retourne `ExitUsage = 2` (`ERR_USAGE`).
3. **`ShouldUseInproc`** route en processus Go lorsque `--engine inproc` est demandé ou lorsque `--engine auto` traite `N <= 50M` sans `--leaf-limbs` ni `--resume`, évitant tout lancement de `nvidia-smi` ou de subprocess natif (`< 1 ms` sur `R0`).
4. **En régime natif (`R2` / `R3`)**, `sysinfo.Probe` sonde RAM, disque physique, `/mnt/c` sous WSL2, GPU, workers et mode d'E/S ; `sysinfo.PlanExecution` et `SolveOptimalToomChain` rejettent *fail-closed* les systèmes dangereux (`FAT32`/`vfat`/`msdos`/`fuse.drivefs`, `G:\`, `/mnt/g`) et vérifient les budgets RAM (`RAMAvail` en `R2`, `RAMAvail - 6 GiB` en `R3`) ainsi que le budget disque physique (`min(statfs(spill), statfs("/mnt/c")) - 35 GiB` en `R3`), puis `protocol.RunWorkerProcess` pilote `fibtitan-cpu` ou `fibtitan-cuda` via JSONL v4.
5. **À la sortie** (succès, erreur, `--timeout` ou signal OS), les dalles `--spill-dir` et fichiers `.tmp` sont systématiquement purgés ; en cas de succès, les checkpoints `--checkpoint-dir` sont également supprimés sauf opt-in `--keep-checkpoints` (et conservés en cas d'interruption pour permettre `--resume`), garantissant zéro empreinte disque persistante par défaut (`D-08`).

## 7. Pipelines algorithmiques et régimes

### 7A. Régimes en processus R0 et R1

`internal/fastpath` évalue $\mathcal{R}_0$ directement en registres `uint64` ($N \le 93$ en `fib`, $N \le 92$ en `lucas`/`pair`) et $\mathcal{R}_1$ via la récurrence de Takahashi à 2 carrés sur `math/big`, complétée en mode `list` par `internal/dag.BuildPlan` (jusqu'à `MaxTargets = 100_000`) qui factorise les cibles proches (`SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`, `DOUBLE_ADD1`) et libère immédiatement les parents intermédiaires (`FreeParents`). Voir [`algorithms/COMPARISON.md`](algorithms/COMPARISON.md) et [`algorithms/TAKAHASHI_LUCAS.md`](algorithms/TAKAHASHI_LUCAS.md).

### 7B. Feuille NTT 15-smooth 3x64 bits et CRT Garner 192 bits (R2)

Lorsque l'opérande parent tient dans une feuille calibrée (`parentLimbs <= LeafLimbs`, par exemple `3 * 2^26` limbes = `1,50 GiB` sur GPU `16 GiB` WDDM, soit jusqu'à `~F(37,1B)` en feuille unique locale et davantage sur `L4`/`A100`/`H100`/`G4`), le produit s'exécute 100 % en RAM/VRAM sans écriture disque (`PeakDiskBytes = 0`). Les moteurs C++20 et CUDA partagent la triade première `3×64` bits $(P_1, P_2, P_3)$ sur des longueurs `15-smooth` $M = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5, 15\}$) jusqu'à `15 * 2^32` points, avec têtes Winograd-3/5, passes DIF/DIT tuilées en cache L1 côté CPU (`L1_SUB_NTT_LEN = 4096`, fusion carré L1), décomposition Bailey 4-step en mémoire partagée côté CUDA (`k_bailey_*`), et reconstruction CRT de Garner 192 bits sans division (`garner_192_fast`, exécutée directement sur GPU en `19,35 ms` `[MESURÉ]` sur feuille `1,50 GiB` RTX 5080). Voir [`algorithms/NTT_15SMOOTH_GARNER.md`](algorithms/NTT_15SMOOTH_GARNER.md).

### 7C. Pipeline Out-of-Core Toom-Cook, SlabFile et D-08 (R3)

Au-delà de `LeafLimbs` (`parentLimbs > LeafLimbs`), le régime $\mathcal{R}_3$ démarre en mode `100%_RAM` sans écriture disque (`ooc-toom-ram` via `mul_ram_toom`, par exemple `F(100B)` en `Toom-3` à `PeakDiskBytes = 0`, `[MESURÉ]` `22,43–23,91 s` CUDA, jusqu'au plafond `100%_RAM` d'environ `~F(241B)` sur `50,98 GiB` WSL2), puis bascule en Out-of-Core NVMe au-delà de ce seuil (dès le palier `F(250B)` et jusqu'à $N = 2{,}5 \times 10^{18}$ ; `F(500B)` `[MESURÉ]` `80,82 GiB` pic et `F(1T)` `[MESURÉ]` `161,64 GiB` pic / `57 min 18,3 s` mur / restitution VHDX `100,19 %` (`E-04` clos), paliers `F(1,5T)..F(4,39T)` `[PROJETÉ]`). Dans `toom_ooc.hpp`, chaque carré ou produit de Takahashi est décomposé selon la chaîne Toom-Cook décroissante `{6, 5, 4, 3, 2}` (et racines compactes `SB2x2`/`SB3x3`) sélectionnée par `SolveOptimalToomChain`. Les sous-opérandes résident dans `SlabFile` par fenêtres alignées `2 MiB` (`32 MiB` de streaming, `io_uring_direct` → `pread_pool_direct` `O_DIRECT` → `buffered_fadvise`), avec restitution physique progressive par `FALLOC_FL_PUNCH_HOLE` (granularité `4 MiB` par défaut), checkpoints atomiques opt-in `fibtitan-ckpt-v1` (`--checkpoint-dir` / `--resume`) et zéro résidu disque par défaut (`D-08`). Voir [`flows/ooc-toom-pipeline.md`](architecture/flows/ooc-toom-pipeline.md) et [`algorithms/OUT_OF_CORE_TOOM.md`](algorithms/OUT_OF_CORE_TOOM.md).

### 7D. Protocole IPC JSONL v4, TitanCert et vérificateur WASM

Le worker natif s'engage sur `COMMIT_ITEM` (`fibc_sha256`/`lucc_sha256`, `boundary_sha256`/`lucas_boundary_sha256`, `sci`/`lucas_sci`, témoins modulaires fixes $M_1 = 2^{63}-25$ et $M_2 = 2^{62}-57$, Cassini, identité de Pell, racine Merkle RFC 6962) avant de recevoir les `16..32` premiers aléatoires 63 bits tirés par CSPRNG (hors `42 ForbiddenPrimes`) dans `CHALLENGE_ITEM`. L'orchestrateur Go vérifie `PROOF_ITEM` contre `internal/oracle` avant tout scellement de `TitanCert v1/v1.1/v1.2` (`<= 4096 o`, ou `<= 6144 o` en `pair`). Le paquet `cmd/titancert-wasm` compile cette même logique en WebAssembly `0-dep` pour le portail hors-ligne `web/verifier/`. Voir [`flows/ipc-commit-challenge.md`](architecture/flows/ipc-commit-challenge.md), [`flows/wasm-verifier-flow.md`](architecture/flows/wasm-verifier-flow.md) et [`algorithms/TITANCERT_ORACLE.md`](algorithms/TITANCERT_ORACLE.md).

## 8. Planification pré-vol et profils matériels

Sans effet de bord persistant (`0 CU`, aucune donnée de calcul écrite), `fibtitan plan` expose le dimensionnement exact 128 bits, la classification disque **Profil A** (`C:` local `~412 GiB` utiles, marge obligatoire de `35 GiB`) vs **Profil B** (`>= 515 GiB` libres / NVMe dédié `>= 1 To`), la calibration VRAM `B_leaf_GPU` (`1,50 GiB` local WDDM jusqu'à `10,00 GiB` sur `G4 96 GiB`) et les enveloppes RAM/disque/TBW ; `fibtitan doctor` y ajoute le diagnostic matériel complet incluant le mode d'E/S Linux actif (`io_backend_mode`). Voir [`flows/plan-probe-flow.md`](architecture/flows/plan-probe-flow.md), [`PERFORMANCE.md`](PERFORMANCE.md) et [`PORTABILITY.md`](PORTABILITY.md).

## 9. Vérification et portes qualité

Chaque modification est validée par [`internal/arch_test.go`](../internal/arch_test.go) (`11/13/4`), [`internal/invariants_test.go`](../internal/invariants_test.go) (`14` gardes dont `TestMarkdownLinksValid`, plus témoins négatifs en mémoire), [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh), les portes natives [`engines/cpu/Makefile`](../engines/cpu/Makefile) et [`engines/cuda/Makefile`](../engines/cuda/Makefile), le harnais WASM hors-ligne [`scripts/test-wasm-verifier.ps1` (racine)](../../scripts/test-wasm-verifier.ps1) / [`.sh`](../../scripts/test-wasm-verifier.sh), ainsi que le contrôle de cohérence monorepo [`scripts/verify_docs.go` (racine)](../../scripts/verify_docs.go). Détails complets : [`TESTING.md`](TESTING.md) et [`BUILD.md`](BUILD.md).
