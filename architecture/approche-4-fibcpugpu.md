# Approche 4 — FibCPUGPU (`FibCPUGPU/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · [Approche 3 — FibGPU](approche-3-fibgpu.md) · **Approche 4 — FibCPUGPU (ici)** · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)

## 1. Rôle et philosophie architecturale

[`FibCPUGPU/`](../FibCPUGPU/README.md) est le quatrième sous-projet natif du monorepo [`agbruneau/Fibonacci`](../README.md) (licence Apache 2.0). Il franchit le cap de l'exactitude **`F(1B)` à `F(100B)` (`13,9716 Go` exacts, `69 424 191 362` bits) 100 % en local (`0 CU`)** sur station Windows 11 + WSL2 (`31,03 Gio` RAM grâce au débordement `"spill-odirect"` ou `>= 33 Gio` en `"ram"`), tout en ajoutant le streaming `0..100B` en mémoire $O(1)$ (`Q64.64`/`Q116.76` + repli `BF512`), les plages parallèles `L1-Tiled` (`range`), les progressions à pas arbitraire `stride` $Q^\Delta$, l'ordonnancement `Milestone DAG` (`C4`) et l'orchestration opt-in `J5` Google Colab à **4 piliers** (`--target colab|hybrid`, jusqu'à `1` GPU Colab + `0..3` CPU Colab, zéro TPU).

Sa conception est verrouillée dans [`ADR-0001`](../FibCPUGPU/docs/adr/0001-architecture.md) (*Accepted*, `2026-12-13`, `52` décisions normatives `GM-*` closes) autour de cinq principes structurants :

1. **Socle natif 100 % C++20 AVX2 + CUDA `13.0` autonome** : moteurs unifiés sans lien dynamique GMP, Zstd ni cuFFT (`-std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx`, `--cudart static`, fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`), `0` instruction `zmm` sur CPU et `0` octet de stack/spill `ptxas` sur `100 %` des noyaux CUDA vérifiés.
2. **Orchestrateur Go `1.26+` zéro dépendance tierce** : le module `github.com/agbruneau/Fibonacci/FibCPUGPU` ([`go.mod`](../FibCPUGPU/go.mod), `0` `require`, `0` `go.sum`) repose uniquement sur la stdlib Go, avec `9` sous-commandes CLI analysées manuellement, JSON fermé `schema_version = 1` (ASCII 7 bits LF) et exécution directe `wsl.exe -e` sans shell (`SEC-EXEC-01`).
3. **Codecs binaires 100 % sans base 10 dans la feuille pure `internal/fibc`** : validation streaming $O(1)$ RAM des formats canoniques `"FIBC"` v1, `"FIBS"` v1 et `"FIBM"` v1, formatage scientifique `sci` en $O(1)$ sans `float64` (`P ∈ [1, 34]`, IEEE *half-to-even*) et compression/décompression `zstd` par sous-processus direct sans shell.
4. **Préfixe `C(0-compact)` 100 % VRAM, gestion adaptative VRAM / RAM et `Milestone DAG` (Piste 2)** : préfixe `C(0-compact)` (`0 → 25B` sans PCIe par étape sur pool unique `3·B_direct + D_sa`), hiérarchie VRAM corrigée plaçant **`C(i)` (Direct 2-buffer / 1-buffer) devant `C(ii-b)` (Karatsuba)** (`50B` en `C(i)-2buf`, `100B` en `C(i)`), repli hors-VRAM `C(iii)` Bailey (`blk_w_` dynamique à `N_fft = 2^32`, `<= 2,20 GiB`), correctif `Pipeline3Stage` `cap_words = 2·L + 8` + espace de travail persistant `MADV_HUGEPAGE` (éliminant le `mmap`+`memcpy` `16,16 GiB`), politique RAM `SelectRAMPolicy > 100B` (`"ram"` / `"spill-odirect"` `<= 21,0 Gio`, `FIBCPUGPU_MAX_RAM_MIB` pour `FM-18`), et `Milestone DAG` (`-35,1 %` d'opérations NTT, **`19,888 s`** Windows soit **`3,17×` plus rapide** qu'avant Piste 2).
5. **Invariants mécanisés & garantie `0 CU` par défaut** : bijection du graphe d'imports (`11` paquets / `12` arêtes / `5` feuilles pures), `12/12` `TestRepoInvariants` (incluant `ZeroCULocalPaths`, `NoColabTPU`, `NoShellInjection`, `NoNeighborInternalImports`, `NoBase10Residuals`), preuve IPC JSONL `protocol_version = 3` (`< 2 Ko`, `39` `FORBIDDEN_PRIMES`, $P_{\text{miss}} \le 1{,}60 \times 10^{-64}$ à `100B`) et `32/32` scénarios `FM-01`–`FM-32` exécutés sur binaire compilé.

---

## 2. Architecture globale, frontières Go et invariants (`11/12/5` & `12/12`)

L'orchestrateur Go suit une Clean Architecture strictement verrouillée en bijection aller-retour par [`internal/arch_test.go`](../FibCPUGPU/internal/arch_test.go) : **11 paquets, 12 arêtes d'import internes, 5 feuilles pures (`internal/{colab,dag,fibc,oracle,sysinfo}`), 2 paquets `*_test.go`-only (`internal`, `contracts`) et zéro cycle**, regroupant **`58` fichiers `.go` de production**, **`29` fichiers `*_test.go`** (`126` `Test*`, `7` `Benchmark*`, `4` `Fuzz*`) et **`18` en-têtes `engines/common/*.hpp`**.

```mermaid
flowchart TD
    subgraph GO["Orchestrateur Go 0-dep (11 paquets / 12 arêtes / 5 feuilles pures)"]
        MAIN["cmd/fibcpugpu (main.go, signaux OS)"]
        CLI["internal/cli (9 sous-commandes, JSON v1, exit 0/2/3/4/5)"]
        BENCH["internal/bench (ABBA 3 tours, calibration TTL 7 j)"]
        PROTO["internal/protocol (IPC JSONL v3 < 2 Ko, Mode A / --ipc-out)"]
        FIBC["internal/fibc (feuille pure : FIBC/FIBS/FIBM v1, sci O(1), zstd)"]
        DAG["internal/dag (feuille pure : Milestone DAG, liveness, offsets Binet)"]
        ORACLE["internal/oracle (feuille pure : mod 64b, Binet, 39 primes, 3-hash)"]
        SYS["internal/sysinfo (feuille pure : RAM/VRAM, garde Theta(N^2), FAT32)"]
        COLAB["internal/colab (feuille pure : WSL CLI, SessionGuard/ClusterGuard)"]
    end

    subgraph NATIVE["Workers natifs C++20 / CUDA 13.0 (IPC JSONL v3)"]
        CPU["engines/cpu (fibcpugpu-cpu : C2 NTT CPU, L1-Tiled, stride, stream)"]
        CUDA["engines/cuda (fibcpugpu-cuda : C3 NTT 3x64b, C(0)..C(iii), range_hbm, stream)"]
    end

    EXT["FibCPU/fibcalc & FibGPU/contracts (lecture seule : parité & 6 vecteurs)"]

    MAIN --> CLI
    CLI --> BENCH
    CLI --> COLAB
    CLI --> DAG
    CLI --> FIBC
    CLI --> ORACLE
    CLI --> PROTO
    CLI --> SYS
    BENCH --> DAG
    BENCH --> PROTO
    PROTO --> DAG
    PROTO --> ORACLE

    PROTO -. "JSONL v3 local WSL2 ou SSH Colab" .-> CPU
    PROTO -. "JSONL v3 local WSL2 ou SSH Colab" .-> CUDA
    ORACLE -. "parité SHA-256 FIBC v1 (lecture seule)" .-> EXT
```

### Inventaire des 11 paquets Go (`internal/arch_test.go`)

| # | Paquet Go | Nature | Arêtes | Imports internes autorisés (12) | Responsabilité vérifiée |
|---:|---|---|---:|---|---|
| 1 | `cmd/fibcpugpu` | Entrée | 1 | `internal/cli` | Point d'entrée mince (`signal.NotifyContext`, délégation à `cli.Run`, `os.Exit`). |
| 2 | `internal/cli` | Application | 7 | `bench`, `colab`, `dag`, `fibc`, `oracle`, `protocol`, `sysinfo` | Analyseur manuel des **9 sous-commandes** (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), résolution `--engine auto`, routage `--target local\|colab\|hybrid`, JSON `schema_version = 1`, codes `{0, 2, 3, 4, 5}`. |
| 3 | `internal/bench` | Orchestration | 2 | `dag`, `protocol` | Campagnes `--warmup`/`--runs`, protocole ABBA 3 tours (`--calibrate`), profil atomique `~/.fibcpugpu_calibration.json` (`TTL = 7 j`). N'importe jamais `sysinfo` ni `colab`. |
| 4 | `internal/protocol` | Protocole | 2 | `dag`, `oracle` | Machine à états IPC JSONL **`protocol_version = 3`** (`INIT → COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM → DONE`), modes `calc`/`dag-list`/`range`/`stride`/`stream`, Mode B `--ipc-out`, renommage atomique post-`DONE` (`atomic_commit.go`). |
| 5 | `internal/fibc` | **Feuille pure** | 0 | *(aucun)* | Codecs canoniques streaming `"FIBC"` v1, `"FIBS"` v1 et `"FIBM"` v1, formateur `sci` `O(1)` (`P ∈ [1, 34]`, 0 `float64`) et streaming subprocess direct `zstd` sans shell (`doc.go`, `fibc.go`, `fibs.go`, `fibm.go`, `sci.go`, `zstd.go`). |
| 6 | `internal/dag` | **Feuille pure** | 0 | *(aucun)* | Planificateur `Milestone DAG` (`MaxSmallN = 93`, `MaxAddDelta = 64`, `MinMultBase = 32`, relais 5-lisses), analyse de vivacité (`liveness.go`), offsets Binet (`offsets.go`) et encodage `--plan` (`plan_wire.go`). |
| 7 | `internal/oracle` | **Feuille pure** | 0 | *(aucun)* | Arithmétique modulaire `FastDoubling` (`modfib.go`), bornes Binet (`binet.go`), table des **`39` `FORBIDDEN_PRIMES`** (`primes.go`) et fusion de digests 3-hash (`digest.go`). |
| 8 | `internal/sysinfo` | **Feuille pure** | 0 | *(aucun)* | Sondes RAM/VRAM/CPU (`probe_{unix,windows}.go`), résolution des binaires natifs (`workers.go`), garde pré-vol disque $\Theta(N^2)$, cap `10 Go` sans `--force-large`, rejet `FAT32`/`G:` (`disk_guard.go`). |
| 9 | `internal/colab` | **Feuille pure** | 0 | *(aucun)* | Passerelle WSL `google-colab-cli --auth=adc` sans shell, `SessionGuard`/`ClusterGuard` (`HTTP 503` + `Context.WithoutCancel(30s)`), gouvernance budgétaire `budget.go`, déploiement 2 niveaux `os.OpenRoot`, `StreamRemoteFile`, `doctor`. |
| 10 | `internal` | Test-only | 0 | *(aucun)* | Bijection DAG (`arch_test.go`, `11/12/5`) et **12 sous-suites d'invariants** (`invariants_test.go`). |
| 11 | `contracts` | Test-only | 0 | *(aucun)* | Harnais boîte noire sur binaire compilé (`cli_contract_test.go`, jamais `go run`), 6 vecteurs `.fibc` (`fib_{0,1,2,10,93,94}.fibc`) et carte `FM-01`–`FM-32`. |

### Invariants mécanisés (`12/12` dans `internal/invariants_test.go`)

`TestRepoInvariants` vérifie **12 règles exécutables** (chacune accompagnée de tests négatifs `TestInvariantCheckersRejectViolations`) : `EncodingAndLF` (UTF-8 sans BOM + LF strict), `PowerShell51Rules` (ASCII 7 bits, `Set-StrictMode`, zéro `&&`/`||`/`$IsWindows`), `ZeroThirdPartyDeps` (`0` `require`/`toolchain`/`tool`/`go.sum`), `NoGoRunInContracts`, `NoUnjustifiedNolint` (zéro `//nolint`, `//nosec` ni commentaire-alibi), `NoShellInjection` (AST Go zéro shell), `ZeroCULocalPaths`, `NoColabTPU`, `SkillsHygiene`, `NoNeighborInternalImports` (incluant `MonorepoIsolation` sur `../FibCPU`, `../FibGPU`, `../FibPolyglotte`, `../architecture`, `../tests`, `../scripts`), `GoldenVectorsAligned` (`6/6` `.fibc` alignés bit-à-bit sur `FibGPU/contracts`), et `NoBase10Residuals`.

---

## 3. Zoom technique — Feuille pure `FibCPUGPU/internal/fibc`

Le paquet feuille [`FibCPUGPU/internal/fibc/`](../FibCPUGPU/internal/fibc/doc.go) concentre toute la couche binaire, scientifique et de compression côté Go en **6 fichiers de production** (`doc.go`, `fibc.go`, `fibs.go`, `fibm.go`, `sci.go`, `zstd.go`) et **6 suites de tests/benchmarks/fuzzing** (`fibc_test.go`, `sci_test.go`, `zstd_test.go`, `internal_test.go`, `bench_test.go`, `fuzz_test.go`), avec `0` dépendance interne ou externe, `0 CU`, mémoire bornée $O(1)$ et sûreté concurrentielle sur flux distincts.

### 3.1 Taxonomie d'erreurs sentinelles (`doc.go`)

- **`ErrInvalidFormat`** : en-tête/magie/version invalides, troncature ou octets parasites en fin de flux (`assertEOF`), valeurs non canoniques, discordance SHA-256, poignée `io.Reader`/`io.Writer` nulle ou flux `zstd` corrompu.
- **`ErrZstdUnavailable`** : binaire `zstd` (ou repli WSL2 sous Windows) absent ou impossible à démarrer.
- **`ErrReadIO`** : erreur de lecture ou de `Seek` non-EOF sur la source sous-jacente, encapsulée par `wrapReadErr` sans jamais double-envelopper les sentinelles classifiées ni les erreurs de contexte.
- **`ErrInvalidPrecision`** : précision scientifique hors `[1, 34]`.
- **`context.Canceled` / `context.DeadlineExceeded`** : propagées directement ; un `context.Context` nul retombe sur `context.Background()`.

### 3.2 Codec `"FIBC"` v1 et réducteur modulaire Möller–Granlund (`fibc.go`)

- **En-tête & bornes sans débordement** : `Magic = "FIBC"`, `Version = 1` (`uint32_le`), `n` (`uint64_le`), `bitlen` (`uint64_le`, invariant strict `bitlen == 0` ssi `n == 0`), `HeaderSize = 24` octets. `LimbsCount` (`(bitlen-1)/64 + 1`), `ExpectedByteLen` (`24 + 8L`, borné à `24 + 2^61`) et `validateTopLimb` (vérifiant `topLimb != 0` et `bits.Len64(topLimb) == bitlen - 64*(L-1)`) sont exempts de tout débordement `uint64`.
- **Écriture et lecture streaming mono-/multi-trames** : `WriteFIBCFrame` sérialise `*big.Int` via `streamBigWords` (compatible mots 32 et 64 bits, tampon `32 Kio`). `ValidateFIBCFrame` valide une trame unique et rejette tout octet parasite (`assertEOF`). `ValidateFIBCStream` et `ValidateFIBCStreamWithHeaderCheck` valident `1..N` trames concaténées en distinguant proprement la fin de flux (`errCleanStreamEOF`) d'une troncature d'en-tête. `ReadTopWindow` extrait l'en-tête et les `<= 8` limbes de tête en `Seek` $O(1)$ tout en rejetant les fichiers tronqués ou multi-trames.
- **État réutilisable & réduction modulaire sans division** : `fibcFrameState` réutilise le hasher `sha256.New()`, les tampons de lecture par tranches de `32 768` limbes (`fibcChunkLimbs = 1 << 15`, `256 Kio`) et les réducteurs d'une trame à l'autre. Chaque premier de défi utilise un réducteur **Möller–Granlund 64 bits** (`modReducer`, précalcul de l'inverse `v = floor((2^128 - 1)/d) - 2^64` et de `rChunk = 2^(64·32768) mod m`, noyau `rem128Preinv` n'employant que `bits.Mul64`/`bits.Add64` sans `DIVQ` par limbe).

### 3.3 Codec `"FIBS"` v1 — Flux scientifique compressé par deltas (`fibs.go`, `GM-STREAM-05`)

- **En-tête fixe `32` octets LE** : `[0..4]` `"FIBS"`, `[4..6]` `version = 1` (`uint16`), `[6]` `precision ∈ [1, 34]`, `[7]` `flags` (requis `0x06` = `0x02` pied SHA-256 | `0x04` blocs delta ; bit `0x01` `u128` obligatoire ssi `precision >= 19`), `[8..16]` `start`, `[16..24]` `end` (`start <= end`, rejet du débordement `[0..MaxUint64]`), `[24]` `mantissa_bytes ∈ {8, 16}`, `[25]` `block_terms = 64`, `[26..32]` `start_exp10` sur `48` bits (`< 2^40`, `0` ssi `start <= 6`).
- **Blocs de `64` termes lus par lots de `128` blocs (`fibsBatchBlocks = 128`)** : chaque bloc commence par `uint64 delta_exp10_mask` (bit 0 du bloc 0 nul, bits excédentaires sur le dernier bloc partiel nuls, cumul `exp10 + bits.OnesCount64(mask) < 2^40`), suivi des mantisses LE `8` ou `16` octets vérifiées dans l'intervalle canonique $[10^{P-1}, 10^P - 1]$ (avec `q_0 == 0` si `start == 0`).
- **Intégrité** : `ValidateFIBS` calcule le `SHA-256` en une passe sur en-tête + blocs et exige l'égalité exacte avec le pied final de `32` octets, sans octet parasite.

### 3.4 Codec `"FIBM"` v1 — Flux modulaire et CRT `2×32` (`fibm.go`, `GM-STREAM-06`)

- **En-tête fixe `32` octets LE** : `[0..4]` `"FIBM"`, `[4..6]` `version = 1` (`uint16`), `[6]` `word_bytes ∈ {4, 8}`, `[7]` `modulus_id ∈ [0..4]`, `[8..16]` `start`, `[16..24]` `end`, `[24..32]` `modulus_value`.
- **Bijection stricte `word_bytes ↔ (modulus_id, modulus_value)`** :
  - `ModIDCustom (0)` : `modulus_value >= 2` ; `word_bytes = 4` si `modulus_value <= 2^32`, sinon `8`.
  - `ModIDPow2_64 (1)` : `modulus_value = 0`, `word_bytes = 8`.
  - `ModID1e9p7 (2)` : `modulus_value = 1 000 000 007`, `word_bytes = 4`.
  - `ModIDMers61 (3)` : `modulus_value = 2^61 - 1`, `word_bytes = 8`.
  - `ModIDCRT2x32 (4)` : `modulus_value = (10^9 + 7 << 32) | 998 244 353`, `word_bytes = 8` (deux résidus 32 bits empaquetés vérifiés `< 998 244 353` en bas et `< 10^9 + 7` en haut).
- **Validation streaming & chemin rapide $O(1)$** : `ValidateFIBM` lit par lots de `8 192` mots (`fibmStreamChunkWords`). Pour `ModIDPow2_64` et `ModIDCustom` avec $M = 2^{32}$, `classifyFIBMCheck` sélectionne `fibmCheckNone` (tout mot 64 ou 32 bits étant déjà canonique) et se limite au hachage `SHA-256` + vérification du pied de `32` octets.

### 3.5 Notation scientifique `O(1)` sans `float64` (`sci.go`)

- **API et précision** : `FormatSciFromSeeker` (lecture `Seek` $O(1)$) et `FormatScientificFromTopLimbs` formatent $F(n)$ en notation canonique `"0"` ou `<d>[.<P-1>]e+<exp>` (`P ∈ [1, 34]`, défaut `7`, exposant `>= 2` chiffres, arrondi IEEE *half-to-even* avec report `9.999… → 1.000…e+(e+1)`), sans aucun `float64` ni conversion base 10 complète.
- **Chemin exact 128 bits** : pour `bitlen <= 128`, calcul exact sur `u128` (`u128.divMod` sans `big.Int`).
- **Fenêtrage par intervalles borné à 512 bits** : pour `bitlen > 128`, `trySciWindow` tente successivement des fenêtres de `128`, `256` et `512` bits (`4`, `6` et `10` mots `sciFloat`), construites par `buildWindowBounds` avec borne supérieure stricte (`strictUpper`) dès `shift > 0`. Les puissances $10^{\pm e}$ sont évaluées par arrondi dirigé (`pow10Interval`, `sciFloatMul`, `sciFloatMulSmall`) depuis deux tables statiques de 40 entrées (`pow10Table2J` et `invPow10Table2J`, $10^{\pm 2^j}$ pour $j \in [0, 39]$), prouvées exactes à **2 048 bits** par `TestPow10Tables2048BitExact`. Les cas limites au voisinage d'une puissance de 10 sont tranchés par `resolveNormalSciInterval` et `resolveRolloverSciInterval`, avec repli exact `formatSciExactSmallWindow` pour `skippedLimbs == 0 && bitlen <= 512`.

### 3.6 Streaming `zstd` sans shell et repli WSL borné (`zstd.go`)

- **Détection RFC 8878 sans re-lecture** : `HasZstdMagic` reconnaît `28 B5 2F FD` via un `prefixReader` fixe de `4` octets (`runWithAutoZstd`) alimentant `AnalyzeAutoWithHeaderCheck` et `ValidateFIBCStreamAuto` (tampon `256 Kio` sur flux décompressé).
- **Exécution directe sans shell (`SEC-EXEC-01`)** : `OpenZstdReader` (`zstd -dc`) et `NewZstdWriter` (`zstd -1 -T0`) invoquent `zstd` directement via `os/exec` (zéro lien `libzstd`, zéro shell). Sous Windows, en l'absence de `zstd` natif sur le `PATH`, `resolveWSLZstd` bascule sur `wsl.exe -e /usr/bin/env LC_ALL=C PATH=<HOME>/.local/bin:/usr/local/bin:/usr/bin:/bin zstd`, avec un **cache `HOME` WSL borné** (`maxWSLZstdCacheSize = 16`, protégé par `sync.RWMutex`).
- **Cycle de vie robuste et priorité `EPIPE`** : `stderr` est plafonné à `64 Kio` (`limitedBuffer`), `WaitDelay = 5 s`. `ZstdStreamReader.Close()` gère les fermetures anticipées (`canceledByClose`) sans faux `ErrInvalidFormat`. `ZstdStreamWriter.Close()` applique une priorité d'erreur déterministe sûre en cas d'`EPIPE` (`ctx.Err()` > erreur de copie vers `dst` > statut `zstd` mappé > erreur `stdin.Close()`).

### 3.7 Vérification indépendante, fuzzing et benchmarks `[MESURÉ]` (`internal/fibc`)

Vérification indépendante en régime strict `0 CU` (Windows 11 + WSL2 Ubuntu `24.04.5`, Intel Core Ultra 9 275HX, `go1.27.5`, `golangci-lint@v2.15.0` `0` issue, `govulncheck@v1.7.0` `0` CVE) :

- **Couverture `-race`** : **`96,9 %`** sous Windows / **`95,4 %`** sous WSL2 sur `internal/fibc` (couverture globale dépôt post-Piste 2 : **`91,1 %`** Windows / **`90,7 %`** WSL2, plus `10× TestZstdConcurrencyRace -race` PASS en `1,066 s`).
- **Fuzzing smoke (`3 s` par cible, `10 702 980` exécutions totales, `0` panic, `0` échec)** :
  - `FuzzValidateFIBCFrame` : `1 653 456` exécutions (`550 812/s`)
  - `FuzzValidateFIBS` : `3 276 010` exécutions (`1 090 441/s`)
  - `FuzzValidateFIBM` : `2 972 760` exécutions (`990 687/s`)
  - `FuzzFormatScientificFromTopLimbs` : `2 800 754` exécutions (`933 342/s`)

| Benchmark (`-bench=. -benchmem`, Win amd64) | Itérations `N` | Latence (`ns/op`) | Débit | Allocation (`B/op` / `allocs/op`) |
|---|---:|---:|---:|---:|
| `FormatScientificFromTopLimbs/F94_P7` | `31 377 141` | `34,10` | — | `16` / `1` |
| `FormatScientificFromTopLimbs/F1B_P7` / `P34` | `420 687` / `402 759` | `2 925` / `2 961` | — | `24` / `1` · `48` / `1` |
| `FormatScientificFromTopLimbs/F100B_P7` / `P34` | `354 264` / `340 183` | `3 412` / `3 617` | — | `24` / `1` · `48` / `1` |
| `FormatScientificFromTopLimbs/Exact10Pow40` | `1 823 571` | `655,3` | — | `16` / `1` |
| `FormatScientificFromTopLimbs/Rollover10Pow180` | `1 370 244` | `874,3` | — | `16` / `1` |
| `ReadTopWindow` | `10 724 924` | `120,4` | `8 711 970 Mo/s` | `176` / `4` |
| `AnalyzeAutoUncompressedSmall` | `4 058 497` | `282,9` | `141,39 Mo/s` | `441` / `11` |
| `ValidateFIBCFrameLarge/NilPrimes` | `4 542` | `273 601` | **`3 832,59 Mo/s`** | `262 571` / `10` |
| `ValidateFIBCFrameLarge/With8Primes` | `262` | `4 471 227` | `234,52 Mo/s` | `525 294` / `13` |
| `ValidateFIBCStream1000` | `2 394` | `446 166` | `159,71 Mo/s` | `645 468` / `8 037` |
| `ValidateFIBS/P7_65536` / `P34_65536` | `7 442` / `3 826` | `162 076` / `340 811` | **`3 285,76`** / **`3 100,94 Mo/s`** | `74 081` / `8` · `139 617` / `8` |
| `ValidateFIBM/ModIDPow2_64_65536` | `9 214` | `144 818` | **`3 620,76 Mo/s`** | `65 889` / `8` |
| `ValidateFIBM/ModID1e9p7_65536` | `14 340` | `83 830` | `3 127,84 Mo/s` | `33 121` / `8` |
| `ValidateFIBM/ModIDCRT2x32_65536` | `7 718` | `171 994` | `3 048,66 Mo/s` | `65 889` / `8` |

---

## 4. Moteurs de calcul natifs (`C2`–`C5` + `C(0)`–`C(iii)`)

Les workers natifs partagent un socle de **`18` en-têtes C++20** ([`engines/common/`](../FibCPUGPU/engines/common/)) et sont compilés sans aucune bibliothèque tierce dynamique (zéro `libgmp.so`, zéro `libzstd.so`, zéro `libcudart.so`, zéro `libcufft.so`).

### 4.1 Moteurs CPU `C2` & `C5` (`engines/cpu`, `build/fibcpugpu-cpu[.exe]`)

- **Chaîne exacte `C2` ([`calc_c2_ntt.cpp`](../FibCPUGPU/engines/cpu/src/calc_c2_ntt.cpp), [`ntt_cpu_3p64.hpp`](../FibCPUGPU/engines/common/ntt_cpu_3p64.hpp))** : seuil progressif `Schoolbook → Karatsuba → Toom-3 → NTT 3×64b` (seuil auto-calibrable `--toom3-limbs` / `--ntt-limbs`), multiplication **Montgomery 64 bits (`0 DIVQ`)** sur le repli `cpu-c2` (Piste 2), ordonnancement `parallelSteal` (`+26,90 %` sous `check-wsl.sh`, `+30,24 %` isolé `[MESURÉ J2]`), `BumpAllocator`, zéro instruction `zmm`.
- **Plages `range` `L1-Tiled` & `stride` $Q^\Delta$ (`C5`)** : [`range_l1tiled.cpp`](../FibCPUGPU/engines/cpu/src/range_l1tiled.cpp) soutient **`4 567,1 termes/s`** à `1B` (`>= 3 500 t/s` `[MESURÉ J1]`) ; [`stride_qdelta.cpp`](../FibCPUGPU/engines/cpu/src/stride_qdelta.cpp) couvre 4 régimes (`Δ ∈ [1, 12]` `L1-Tiled`, `[13, 92]` 1-limbe fusionné, `>= 93` `M1,M2,M3` NTT + `TransformCache REV-14` livrant `+16,65 %` à `21,39 %`, ou Fast Doubling parallèle).
- **Streaming `stream` CPU (`C5`, [`stream_cpu.cpp`](../FibCPUGPU/engines/cpu/src/stream_cpu.cpp))** : préfixe `u256` (`n <= 250`), `Q64.64` (`P <= 18`), `Q116.76` (`19 <= P <= 34`) et repli `__noinline__ tiebreak_bf512`, parité 7 voies `CPU 1T/4T/12T/24T == CUDA` vérifiée sur `7` moduli et `sci` `P=7`/`P=34`.

### 4.2 Moteur CUDA exact `C3` & Piste 2 (`engines/cuda`, `build/fibcpugpu-cuda`)

- **Arithmétique NTT 3×64 bits & préfixe `C(0-compact)` 100 % VRAM ([`primes_3p64.hpp`](../FibCPUGPU/engines/common/primes_3p64.hpp), [`ntt_3p64.cu`](../FibCPUGPU/engines/cuda/src/ntt_3p64.cu), [`full_vram_c0.cu`](../FibCPUGPU/engines/cuda/src/full_vram_c0.cu))** : trois premiers 64 bits $p_1 = 2^{64} - 2^{32} + 1$ (Goldilocks PTX, $g_1 = 7$), $p_2 = 2^{64} - 2^{40} + 1$ ($g_2 = 19$) et $p_3 = 2^{64} - 241 \cdot 2^{32} + 1$ ($g_3 = 7$) avec réduction Montgomery `c128`-safe (`P2_NINV`/`P3_NINV`), Winograd-5 + radix-3, roundtrip fusionné `1024`, Garner 192 bits *in-place* ([`garner_192.hpp`](../FibCPUGPU/engines/common/garner_192.hpp)) et sentinelle GPU obligatoire `k_check_tail_zero` sur `[2L..N-1]` (`exit 3` si bit non nul). Le préfixe **`C(0-compact)`** exécute `0 → 25B` 100 % en VRAM sans transfert PCIe par étape sur un pool VRAM unique `3·B_direct + D_sa`, avec kernels GPU Mersenne61 et 8-prime Montgomery en VRAM et flux D2H épinglé SHA-NI. Débit mesuré RTX 5080 : **`152,55 G-papillons/s`** à `N = 5·2^28` (`167,26 G-papillons/s` à `5·2^20`), **`0` PTX register spill** sur `sm_75, sm_80, sm_89, sm_90, sm_120`.
- **Hiérarchie VRAM corrigée (`C(0)`–`C(iii)`), `Pipeline3Stage` & RAM `MADV_HUGEPAGE` / `O_DIRECT`** :
  - Aiguillage paramétrique `req_tier_guard(maxN)` sur $V_{\text{budget}} = \min(0{,}92 \cdot \text{free}, \text{free} - 1{,}0\text{ Gio})$ couvrant les `7` sous-paliers avec **`C(i)` (Direct 2-buffer / 1-buffer) prioritaire devant `C(ii-b)` (Karatsuba)**, `d_in_cache_` adaptatif (`C(i)+`) et split `Ci2Buf` (**`50B` en `C(i)-2buf`**, **`100B` en `C(i)`**), et repli hors-VRAM **`C(iii)` Bailey 4-step tuilé** ([`bailey_4step.cu`](../FibCPUGPU/engines/cuda/src/bailey_4step.cu), `blk_w_` dynamique résolvant `tile_bcs = 0` à `N_fft = 2^32`, `peak_delta = 0,251953 GiB <= 2,20 GiB` `[MESURÉ J3]`).
  - Dans [`pipeline_3stage.cu`](../FibCPUGPU/engines/cuda/src/pipeline_3stage.cu), la correction `cap_words = 2·L + 8` supprime le bug `16,16 GiB` `mmap`+`memcpy` dans `takahashi_combine_inplace_ram` avec un espace de travail RAM persistant **`MADV_HUGEPAGE`** (Linux `#if defined(__linux__)`).
  - Politique RAM `SelectRAMPolicy` étendue `> 100B` (`FIBCPUGPU_MAX_RAM_MIB` pour contrat `FM-18`) : `>= 33 Gio` → `"ram"` (`28,78 Gio` à `100B`) ; `[23, 33)` ou `--spill on` → **`"spill-odirect"`** (`ODirectSpillFile` + `posix_fallocate`, `VmHWM = 20,74 Gio <= 21,0 Gio`, `Δ Cached = -0,230 MiB` `[MESURÉ J2]`) ; `< 23 Gio` → rejet immédiat `exit 4`.
- **`Milestone DAG` (`C4`) & `range_hbm` / `stream` CUDA (`C5`)** :
  - `dag_executor.hpp` exécute le plan topologique `--plan` (`dag_nodes = 29`, `max_live_nodes = 2`, `-35,1 %` NTT sur `{1B, 10B, 50B, 100B}`) en **`19,888 s`** mur Windows (`-30,96 %` vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s` avant Piste 2) et `24,493 s` en WSL2 (`36,87 Gio`).
  - [`range_hbm.cu`](../FibCPUGPU/engines/cuda/src/range_hbm.cu) calcule les plages exactes en HBM sur GPU haute capacité ; [`stream_mod.cu`](../FibCPUGPU/engines/cuda/src/stream_mod.cu) et [`stream_sci.cu`](../FibCPUGPU/engines/cuda/src/stream_sci.cu) saturent la GDDR7 RTX 5080 (`819,31 Go/s` `Leapfrog Q^32`, `778,90 Go/s` `smem 32x33` `[MESURÉ J1]`).

---

## 5. Protocole IPC JSONL v3 (`< 2 Ko`), `FM-01`–`FM-32` et gouvernance `J5`

- **IPC JSONL `protocol_version = 3` ([`internal/protocol/messages.go`](../FibCPUGPU/internal/protocol/messages.go), borne `<= 2 048` octets/ligne)** :
  - Séquence : **`INIT`** (`111 o`, `mode ∈ {calc, dag-list, range, stride, stream}`, `plan_sha256`) → boucle **`COMMIT_ITEM`** (`271 o`, `sha256`, `sci`, `bitlen`, `num_limbs`, `step_op`) → **`CHALLENGE_ITEM`** (`8` premiers de `63` bits dans $[2^{62}, 2^{63})$ hors **`39` `FORBIDDEN_PRIMES`** : `36` de `FibGPU` + $p_2$ + $p_3$ + $10^9 + 7$, re-vérifiés par Miller–Rabin 7 bases) → **`PROOF_ITEM`** (`514 o`, `16` résidus `fn_mod_p`/`fnm1_mod_p`, `cassini_ok`, `step_check_ok`, `tail_zero_ok`) → **`DONE`** (`111 o`, totaux et digest 3-hash `{xor64, sum64, indexed_mix_xor64}` via `SplitMix64`).
  - **Mode A vs Mode B (`--ipc-out`)** : en sortie binaire brute sur `stdout` (`--format bin|sci-bin|mod`), les messages IPC transitent sur un canal dédié `--ipc-out` (évitant toute corruption de flux), et le renommage atomique (`os.Rename` + `fsync(dir)`) n'a lieu qu'après validation complète de `DONE`.
  - **Sûreté mathématique** : $P_{\text{miss}} \le \mathbf{1{,}60 \times 10^{-64}}$ à `100B` ($\le 1{,}60 \times 10^{-72}$ jusqu'à `10B`), `0` sur bit isolé, confirmé par injection de fautes (`FM-19` : `tail_zero_bit`, `commit_bitlen`, `proof_residue`, `top_limb` → `exit 3`, `0` fichier résiduel).
- **Contrat CLI, codes de sortie et `FM-01`–`FM-32`** :
  - `9` sous-commandes (`calc`, `list`, `range`, `stride`, `stream`, `verify`, `bench`, `doctor`, `colab`), JSON fermé `schema_version = 1`, tolérance `2>&-` (`stderr` fermé) et gestion `EPIPE → exit 4` avec nettoyage `.tmp`/`.spill`.
  - **Codes de sortie** : `0` succès, `2` usage / rejet statique (`0 CU`), `3` échec de vérification / format / sentinelle `tail_zero`, `4` infra / RAM / VRAM / disque / `FAT32`, `5` timeout ou signal (`SIGINT`/`SIGTERM`).
  - **`32/32` scénarios [`contracts/feature_map.md`](../FibCPUGPU/contracts/feature_map.md)** couvrant `J0`–`J5` (`FM-01`–`FM-32`) exécutés exclusivement sur binaire compilé (`NoGoRunInContracts`).
- **Orchestration opt-in `J5` à 4 piliers (`--target colab|hybrid`)** :
  - `fibcpugpu colab <doctor|status|usage|stop-all>` ; exécution distante CPU/GPU (`--remote-build -arch=native -j$(nproc)`) ou hybride 4 piliers (`local_cpu`, `local_gpu`, `colab_cpu`, `colab_gpu`, *pull-queue* `L_anchor = 65 536` + `MergeDigest3Hash`, double certification `< 2 Ko`).
  - Protection anti-fuite : `SessionGuard` / `ClusterGuard` (`Context.WithoutCancel(30s)`), repli gracieux `HTTP 503`, `WallClockBreaker` sur `--max-cu`, exclusion permanente des TPU (`NoColabTPU`), et verrou `cockpit/` `SEC-CU-01` + `NoHybridFlagOutsideColab`.

---

## 6. Mesures vérifiées en direct (`[MESURÉ]`, Piste 2 `2026-12-15` & `J1`–`J5`)

Station de référence : `Intel Core Ultra 9 275HX` (24C/24T, 63,38 Gio DDR5), `NVIDIA RTX 5080 Laptop` (`16 303 MiB` GDDR7, `sm_120`, `nvcc 13.0.88`), Windows 11 + WSL2 Ubuntu `24.04.5` (`52G` RAM / `16G` swap, `0` swap consommé ; mode `--spill on` également mesuré). Audits sources : campagne Piste 2 (`2026-12-15`), [`j1-stream.md`](../FibCPUGPU/docs/audits/j1-stream.md), [`j2-cuda-100b.md`](../FibCPUGPU/docs/audits/j2-cuda-100b.md), [`j3-dag.md`](../FibCPUGPU/docs/audits/j3-dag.md), [`j5-colab-4pillars.md`](../FibCPUGPU/docs/audits/j5-colab-4pillars.md).

### 6.1 Exactitude locale `1M..100B` (`0 CU`, `verified: true` 100 %, Piste 2)

| Palier | `bitlen` | `CUDA` WSL2 (`compute / wall`, palier, `VmHWM`) | `CUDA` Win (`compute / wall`) | `CPU C2` (`wall` WSL2 / Win) | Parité SHA-256 (`"FIBC"` v1) & gains Piste 2 |
|---:|---:|---|---|---|---|
| `1M` | `694 241` | `11,34 ms / 320,8 ms` (`C(0-direct)`, `0,15 Gio`) | `9,66 ms / 3,59 s` *(boot froid)* | — | `465629b3…` (`verify 4,28 ms`) |
| `10M` | `6 942 418` | `12,85 ms / 255,3 ms` (`C(0-direct)`, `0,15 Gio`) | `12,34 ms / 566,7 ms` | — | `eecaad08…` (`verify 3,84 ms`) |
| `100M` | `69 424 191` | `19,28 ms / 284,5 ms` (`C(0-direct)`, `0,15 Gio`) | `18,74 ms / 590,4 ms` | `866,5 ms` / `612,0 ms` | `db66424f…` (`verify 4,20 ms`) |
| `1B` | `694 241 913` | `61,64 ms / 345,5 ms` (`C(0-direct)`, `0,15 Gio`) | `57,88 ms / 630,9 ms` | `5,310 s` / `3,997 s` | `c084099b…` (`bin 529 ms`, parité 64/64 `FibCPU`) |
| **`10B`** | `6 942 419 136` | **`506,1 ms / 1,092 s`** (`C(0-direct)`, `0,15 Gio`) | **`480,3 ms / 1,331 s`** | `45,156 s` / `35,612 s` | `725499fa…` (**`4,76×` plus rapide** vs `5,204 s`, `bin 2,36 s`, parité `FibCPU`) |
| **`50B`** | `34 712 095 681` | **`6,306 s / 8,243 s`** (`C(i)-2buf`, `16,66 Gio`) | **`6,140 s / 8,295 s`** | — | `684aaf38…` (**`2,99×` plus rapide** vs `24,654 s`, `bin 16,35 s`, parité `FibCPU`) |
| **`100B`** | `69 424 191 362` | **`15,291 s / 18,777 s`** *(JSON ; `17,71 s` time, `C(i)`, `28,78 Gio`)* | **`14,820 s / 18,549 s`** | — | **`a958718e…`** (**`3,56×` WSL2 / `3,41×` Win** vs `66,89 s`/`63,32 s`, `bin 38,58 s`, parité `FibCPU`) |
| `100B --spill on` | `69 424 191 362` | `34,614 s / 38,276 s` (`C(i)` / `spill-odirect`, `20,74 Gio`) | `36,168 s / 38,498 s` | — | `verify 1,009 s` WSL2 / `877,5 ms` Win (`VmHWM <= 21,0 Gio`) |

- **`Milestone DAG` (`list 1B,10B,50B,100B`, `dag_nodes = 29`, `max_live = 2`, `dag_savings = 35,1 %`)** : **`19,888 s`** mur Windows (`compute 17,775 s`, `verify 1,761 s`, `-30,96 %` vs `4×calc`, **`3,17×` plus rapide** vs `63,00 s` avant Piste 2) et `24,493 s` mur WSL2 (`compute 21,386 s`, `verify 1,932 s`, `36,87 Gio`) ; archive jalons `FM-22` `milestones.fibc = 13 971 618 624 o`, `4/4` preuves `verify` `PASS`.
- **Repli `C(iii)` Bailey (`2 560 MiB`, `J3`)** : `50B` `59,98 s`, `100B` `432,90 s` (`peak_delta = 0,252 GiB <= 2,20 GiB`).

### 6.2 Streaming `0..100B` GDDR7 (`J1`, `0 CU`) & campagne Colab `J5` (`0,19 CU`)

| Charge mesurée (`[MESURÉ]`) | Cible | Mesuré | Observation clé |
|---|---:|---:|---|
| `mod 2^64` brut `0..100B` (`xor64`, RTX 5080) | `< 50 ms` | `22,813 ms` | Zéro smem/atomic |
| GDDR7 `Leapfrog Q^32` / `smem 32x33` (`8,00 Go`) | `>= 750 Go/s` | **`819,31`** / **`778,90 Go/s`** | Saturation bande passante GDDR7 (`9,76` / `10,27 ms`) |
| `0..100B` digest 3-hash (`mod 2^64`, `sci P=7`, `P=34`) | `< 450` / `< 2 000` / `< 3 500 ms` | **`372,65`** / **`1 442,78`** / **`2 635,53 ms`** | `bf512 = 0`, parité 7 voies CPU/GPU `PASS` |
| `J5` `FM-29` (`F(1M)` Colab CPU) & `FM-31` (`T4` `1B`/`10B`) | `<= 0,15 CU` | `36,7 ms` (`1M`), `921 ms` (`1B`), `9,12 s` (`10B`) | Fatbinary + `--remote-build` (`-arch=native`), `0` fuite |
| `J5` `FM-32` (`stream 0..100M` 4 piliers & `calc 1B` hybride) | `<= 0,33 CU` cumul | `37,99 ms` compute / `554,96 ms` compute | **`0,19 CU`** cumul total `J5` (`6 290,33 → 6 290,14`), `0` fuite |

### 6.3 Portes qualité vérifiées (`0 CU` & smokes opt-in)

| Porte qualité | Environnement | Coût CU | Résultat vérifié (`[MESURÉ]`) |
|---|---|---|---|
| [`scripts/check.ps1`](../FibCPUGPU/scripts/check.ps1) | Windows PS 5.1 | `0 CU` | **PASS** (`-race -shuffle=on`, couv. dépôt **`91,1 %`**, `internal/fibc` **`96,9 %`**, `11/12/5` DAG, `12/12` invariants, `6/6` `.fibc`, `golangci-lint@v2.15.0` `0`, `govulncheck@v1.7.0` `0`). |
| `make check` ([`scripts/check.sh`](../FibCPUGPU/scripts/check.sh)) | Linux / WSL2 | `0 CU` | **PASS** (`-race -shuffle=on`, couv. dépôt **`90,7 %`**, `internal/fibc` **`95,4 %`**, sonde `2>&-`, `0` issue/CVE). |
| [`scripts/check-wsl.sh`](../FibCPUGPU/scripts/check-wsl.sh) | WSL2 Ubuntu 24.04 | `0 CU` | **PASS** (`test_full_vram_c0`, `remote-build`, `test_ntt_3p64`, `test_pipeline_spill`, `test_dag_ops`, `test_bailey_4step`, `test_stream_cuda`, `0` spill PTX, `0` `zmm`, isolation monorepo). |
| [`check-colab-{cpu,gpu}-smoke.sh`](../FibCPUGPU/scripts/check-colab-gpu-smoke.sh) | WSL2 *(opt-in)* | `<= 0,15 CU` | **PASS** (`FM-29`–`FM-32`, `0,19 CU` cumulés sur campagne `J5`, `0` session résiduelle). |

---

## 7. Forces, limites et compromis architecturaux

### Forces

- **Moteur GPU le plus rapide du monorepo de `1B` à `100B` en local (`0 CU`)** : grâce au préfixe `C(0-compact)` 100 % VRAM, à la hiérarchie `C(i)` prioritaire et au correctif `Pipeline3Stage` (`MADV_HUGEPAGE`), `FibCPUGPU` atteint désormais **`1B` en `345,5 ms`** (`61,6 ms` compute), **`10B` en `1,092 s` WSL2** (`506,1 ms` compute, `0,15 Gio`, **`4,76×` plus rapide** et devant `FibGPU cuda-ntt`), **`50B` en `8,243 s`** (`2,99×`) et **`100B` en `18,777 s` JSON wall WSL2 / `18,549 s` Win (`3,56×`/`3,41×`)**, tout en conservant `--spill on` (`38,28 s`, `20,74 Gio`) et `C(iii)` Bailey (`<= 2,20 GiB` VRAM).
- **Couverture complète au-delà du terme isolé** : streaming `0..100B` en mémoire $O(1)$ (`372,6 ms` mod / `1,44 s` `P=7` / `2,64 s` `P=34`), plages `L1-Tiled` (`4 567 t/s` à `1B`), `stride` $Q^\Delta$, `Milestone DAG` (**`19,888 s`** Win pour `{1B, 10B, 50B, 100B}`, `3,17×` plus rapide) et orchestration hybride 4 piliers (`J5`).
- **Feuille `internal/fibc` de référence** : `3` codecs binaires stricts (`"FIBC"`/`"FIBS"`/`"FIBM"` v1), `sci` `O(1)` sans `float64` certifié à `2 048` bits, streaming `zstd` sans shell, couverture `96,9 %`/`95,4 %` et `10,7M` exécutions de fuzzing sans défaut.
- **Discipline d'ingénierie verrouillée** : zéro dépendance tierce Go/C++, `0` PTX register spill (`sm_75..sm_120`), `11/12/5` en bijection, `12/12` invariants mécanisés, intégration transparente dans `tests/` (`TierUltra`) et `cockpit/` (`Experts → FibCPUGPU`, `SEC-CU-01`).

### Limites et compromis

- **Latence d'initialisation sur petits indices (`N <= 10M`)** : le pont `wsl.exe` et l'initialisation CUDA placent `FibCPUGPU` derrière `FibCPU` et `FibPolyglotte` sous `100M` (`--engine auto` bascule à `100M`, ou `50M` après `--calibrate`).
- **Repli CPU `cpu-c2` face à `FibCPU`** : même accéléré par Montgomery 64 bits (`0 DIVQ`), le repli CPU `cpu-c2` (`3,997 s` Win / `5,310 s` WSL2 à `1B`, `35,61 s` Win / `45,16 s` WSL2 à `10B`) demeure en retrait face au moteur dédié `FibCPU` (`0,72 s` / `8,13 s`).
- **Dépendance environnementale & isolation stricte** : les moteurs CUDA requièrent Linux/WSL2 + CUDA `13.0` (Windows natif exécute `fibcpugpu-cpu.exe` et `verify` ; `zstd` sous Windows recourt au repli WSL si absent du `PATH`) ; l'invariant `NoNeighborInternalImports` (`MonorepoIsolation`) exige un `git status` propre sur les dossiers voisins lors des portes `FibCPUGPU`.
- **Colab `100B` sous contrainte de budget serré** : `FM-30` sur CPU HM (`15 m`) ou `L4` (`--max-cu 0.13`) déclenche légitimement le timeout ou le coupe-circuit mur `WallClockBreaker` ; la référence `100B` rapide et gratuite demeure le calcul local `0 CU` (`18,55 s` Win / `18,78 s` WSL2).
