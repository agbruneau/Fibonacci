# Approche 3 — FibGPU (`FibGPU/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · **Approche 3 — FibGPU (ici)** · [Approche 4 — FibCPUGPU](approche-4-fibcpugpu.md) · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html) · [Atlas interactif](atlas/index.html)

## 1. Rôle et philosophie architecturale

[`FibGPU/`](../FibGPU/README.md) est le troisième sous-projet natif du monorepo [`agbruneau/Fibonacci`](../README.md). Il prolonge l'exploration du calcul exact de *F*(*n*) vers les très grands indices (*n* ≥ 10⁸ jusqu'à *n* ≤ 2,227 × 10¹¹ en capacité théorique VRAM 96 Go, et **vérifié en direct jusqu'à `10B`** sur station locale RTX 5080 et Google Colab `A100`/`L4`/`T4`) en combinant un moteur CPU AVX2 multithreadé (`cpu-flint`) et deux moteurs GPU CUDA (`cuda-cufft` et `cuda-ntt`), orchestrés par une CLI Go autonome (`fibgpu`) en exécution locale (`0 CU` par défaut) ou sur Google Colab (opt-in via WSL).

Sa conception repose sur cinq principes verrouillés dans [`ADR-0001`](../FibGPU/docs/adr/0001-architecture.md) (`D1`–`D13`) et actualisés en **protocole v2 / 100 % binaire** :

1. **Calcul 100 % binaire et notation scientifique `O(1)`** : toute la chaîne de calcul, de stockage et de protocole fonctionne en binaire pur (`"FIBC"` v1) sans aucune conversion base 10 (`--export-dec` supprimé). La représentation humaine est fournie sur demande en notation exponentielle `O(1)` (`sci`, arrondi *half-to-even*, `--precision 1..34`, défaut `7`, zéro `float64`). Chaque résultat de `run` est certifié en *O*(*B*) par un échange *commit-then-challenge* v2 de `< 2 Ko`, et la sous-commande `list` calcule des plages ou listes arbitraires en streaming natif (`O(B)` RAM sur tampons roulants).
2. **Orchestrateur Go zéro dépendance tierce** : le module `github.com/agbruneau/Fibonacci/FibGPU` ([`go.mod`](../FibGPU/go.mod), `go 1.26`, sans `go.sum`, `toolchain` ni `tool`) repose uniquement sur la bibliothèque standard Go ; les outils qualité et archives natives sont épinglés par version et empreinte SHA-256 dans [`scripts/tools.env`](../FibGPU/scripts/tools.env).
3. **Isolation stricte du monorepo** : `FibGPU/` ne modifie aucun fichier de `FibCPU/` ni de `FibPolyglotte/`. Le recoupement externe consomme uniquement `../FibCPU/fibcalc` (en flux binaire `"FIBC"` v1) et `../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json` en lecture seule.
4. **Exclusion des TPU Colab du chemin critique** : les TPU (`v5e-1`/`v6e-1`) restent écartés (`ADR-0001` `D12`) faute de `float64`/`int64` natifs et de premiers NTT 31 bits suffisants pour un unique *F*(*n*) en `batch = 1`.
5. **Invariants mécanisés (`IA-R1`–`IA-R5`)** : la conformité du graphe d'imports, de l'encodage, de PowerShell 5.1, des contrats sur binaire compilé et des symboles C est vérifiée par des tests déterministes à chaque porte qualité (`0 CU`).

---

## 2. Architecture globale et frontières

L'orchestrateur Go suit une architecture en couches strictement verrouillée en bijection par [`internal/arch_test.go`](../FibGPU/internal/arch_test.go) : **9 paquets, 9 arêtes d'import internes, 3 feuilles pures, 2 paquets `*_test.go`-only et zéro cycle**.

```mermaid
flowchart TD
    subgraph GO["Orchestrateur Go (stdlib uniquement, 9 paquets / 9 arêtes)"]
        MAIN["cmd/fibgpu (main.go, signaux OS)"]
        CLI["internal/cli (5 sous-commandes, JSON v2, exit 0/2/3/4/5)"]
        BENCH["internal/bench (session chaude, stats, CU)"]
        PROTO["internal/protocol (JSONL v2 < 2 Ko + LIST_RESULT)"]
        FIBC["internal/fibc (feuille pure : FIBC v1, sci O(1), SHA-256, zstd)"]
        ORACLE["internal/oracle (feuille pure : mod 64b, Binet sci, FibCPU bin)"]
        COLAB["internal/colab (feuille pure : WSL CLI, SessionGuard, SSH)"]
    end

    subgraph NATIVE["Workers natifs compilés (stdin/stdout JSONL v2)"]
        CPU["engines/cpu-flint (fib_flint : C17, FLINT 3.6.0 AVX2, --list-range)"]
        CUDA["engines/cuda (fib_cuda : C++20/CUDA 13.0, cuda-ntt + cuda-cufft)"]
    end

    EXT["FibCPU/fibcalc (oracle local lecture seule : -format bin -q)"]

    MAIN --> CLI
    CLI --> BENCH
    CLI --> COLAB
    CLI --> FIBC
    CLI --> ORACLE
    CLI --> PROTO
    BENCH --> COLAB
    BENCH --> PROTO
    PROTO --> ORACLE

    PROTO -. "JSONL v2 local WSL2 ou SSH non-PTY" .-> CPU
    PROTO -. "JSONL v2 local WSL2 ou SSH non-PTY" .-> CUDA
    ORACLE -. "parité SHA-256 FIBC v1 (N <= 10^8)" .-> EXT
```

### Rôle des paquets Go

| Paquet | Rôle et frontières vérifiées | Source |
|---|---|---|
| `cmd/fibgpu` | Point d'entrée mince : capture `os.Interrupt`/`SIGTERM` via `signal.NotifyContext`, délègue à `cli.Run`, termine par `os.Exit`. | [`cmd/fibgpu/main.go`](../FibGPU/cmd/fibgpu/main.go) |
| `internal/cli` | Analyseur manuel des **5 sous-commandes** (`run`, `list`, `verify`, `bench`, `colab`), résolution `--engine auto`, validations statiques à `0 CU`, mapping unique vers `{0, 2, 3, 4, 5}`, rendu ASCII LF `key=value` ou JSON (**`schema_version = 2`**). | [`internal/cli/parse.go`](../FibGPU/internal/cli/parse.go), [`exitcodes.go`](../FibGPU/internal/cli/exitcodes.go) |
| `internal/protocol` | Machine à états **`protocol_version = 2`** (`COMMIT → CHALLENGE → PROOF`) et `LIST_RESULT`, agnostique du transport (`io.Reader`/`io.WriteCloser`). `protocol.Config` n'expose aucun type `oracle.*` pour garder `internal/bench` découplé d'`internal/oracle`. | [`internal/protocol/messages.go`](../FibGPU/internal/protocol/messages.go), [`session.go`](../FibGPU/internal/protocol/session.go) |
| `internal/bench` | Campagnes sérielles sur session locale ou Colab chaude (`--warmup 1`, `--runs 5` par défaut), statistiques `min`, `median`, `p95`, `max`, et suivi `cu_delta >= 0`. | [`internal/bench/runner.go`](../FibGPU/internal/bench/runner.go), [`stats.go`](../FibGPU/internal/bench/stats.go) |
| `internal/fibc` | Feuille pure : encodage/décodage `"FIBC"` v1 mono- et multi-trames en streaming, SHA-256, formateur exponentiel `O(1)` sans `float64` (avec `Seek` sur fichier non compressé), détection RFC 8878 (`28 B5 2F FD`) et `ZstdDecompressor`. | [`internal/fibc/format.go`](../FibGPU/internal/fibc/format.go), [`zstd.go`](../FibGPU/internal/fibc/zstd.go) |
| `internal/oracle` | Feuille pure : `FastDoublingModPairUint64` (0 alloc, Möller-Granlund Go `0 DIVQ`/limb), Binet par intervalles `big.Float` (`ExpectedSci`, `320 → 4 096` bits), 36 `FORBIDDEN_PRIMES`, adaptateur binaire `FibCPUAdapter`. | [`internal/oracle/mod.go`](../FibGPU/internal/oracle/mod.go), [`binet.go`](../FibGPU/internal/oracle/binet.go), [`primes.go`](../FibGPU/internal/oracle/primes.go), [`fibcpu.go`](../FibGPU/internal/oracle/fibcpu.go) |
| `internal/colab` | Feuille pure : passerelle WSL `google-colab-cli --auth=adc`, `SessionGuard`, `doctor` (6 contrôles + `--check-mcp`), déploiement atomique SHA-256, `--remote-build` et export streamé non-PTY. N'importe jamais `internal/protocol`. | [`internal/colab/guard.go`](../FibGPU/internal/colab/guard.go), [`deploy.go`](../FibGPU/internal/colab/deploy.go), [`export.go`](../FibGPU/internal/colab/export.go), [`doctor.go`](../FibGPU/internal/colab/doctor.go) |
| `internal` *(tests seuls)* | Bijection du DAG d'imports (`TestArchitectureLayering`) et **10 sous-suites d'invariants** du dépôt (`TestRepoInvariants`). | [`internal/arch_test.go`](../FibGPU/internal/arch_test.go), [`invariants_test.go`](../FibGPU/internal/invariants_test.go) |
| `contracts` *(tests seuls)* | Harnais CLI sur binaire compilé (`FIBGPU_BIN`, jamais `go run`), 6 vecteurs dorés `.fibc` + `vectors.json` et carte `FM-01`–`FM-28`. | [`contracts/feature_map.md`](../FibGPU/contracts/feature_map.md), [`vectors.json`](../FibGPU/contracts/vectors.json) |

### Invariants mécanisés (`internal/invariants_test.go`)

`TestRepoInvariants` vérifie **10 règles exécutables** (avec tests négatifs) : `EncodingAndLF`, `PowerShell51Rules`, `ZeroThirdPartyDeps`, `NoGoRunInContracts`, `NoUnjustifiedNolint`, `SkillsHygiene`, `MonorepoIsolation` (`git status --porcelain -- ../FibCPU ../FibPolyglotte` vide), `GoldenVectorsAligned` (6 `.fibc` alignés sur `vectors.json`), `NoLegacyFlintTypes` (rejet mécanique de `fmpz_fib_ui`, `mpz_t`, `fmpz_t`) et **`NoBase10Residuals`** (garantie d'absence de tout résidu de sérialisation base 10).

---

## 3. Moteurs de calcul natifs

Les trois moteurs implémentent le *Fast Doubling* de Takahashi à **2 carrés par bit** sur la paire $(a, c) = (F(k), F(k-1))$ et ont été optimisés puis contre-vérifiés (`87/87` constats d'audit résolus, `Builder ≠ Grader`). `--engine auto` résout vers `cpu-flint` sur `--target local` / `--accelerator cpu`, et vers `cuda-ntt` sur tout accélérateur GPU (`T4`, `L4`, `A100`, `G4`, `H100`).

### 3.1 `cpu-flint` — Moteur CPU AVX2 multithreadé (`build/fib_flint`)

- **Chaîne de compilation statique** : C17 (`-std=c17 -O3 -march=haswell -mavx2 -mfma -Wall -Wextra -Werror`) lié statiquement (`-fPIC`) à GMP 6.3.0 (`--enable-fat`), MPFR 4.2.2 et FLINT 3.6.0 (`--enable-avx2 --disable-assert`), plus `-lzstd -lpthread -lm` (`check-static` vérifié par `ldd`/`nm`, SHA-NI runtime confiné).
- **Arithmétique `mp_ptr` 64 bits** : [`engines/cpu-flint/src/fib_flint.c`](../FibGPU/engines/cpu-flint/src/fib_flint.c) opère directement sur `mp_ptr` / `mp_size_t` 64 bits via `flint_mpn_sqr` (zéro `mpz_t`, zéro `fmpz_t`, zéro base 10), évitant le mur 32 bits `mpz_t._mp_size` ($1{,}9797 \times 10^{11}$).
- **Parallélisme, garde RAM et listes streaming** : politique `--threads 0` jusqu'à `min(nproc, 8)` avec bascule `T = 7` selon `MemAvailable`, garde pré-allocation $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ (`exit 4`), modes natifs `--list-range` (2 tampons roulants `mpn_add`, 0 réalloc/terme) et `--list-stdin`, plus `--decompress-zstd` en repli pour `verify`.

### 3.2 `cuda-cufft` — Moteur GPU FP64 R2C (`build/fib_cuda --mode cufft`)

- **Compilation fatbinary** : C++20 / CUDA 13.0 (`--cudart static`, `-lcufft -lzstd`) en fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + PTX `compute_90` ([`engines/cuda/Makefile`](../FibGPU/engines/cuda/Makefile)).
- **Transformée FP64 et `SignedCarryOp`** : amorçage hôte jusqu'à `100 000` bits puis boucle Takahashi 100 % VRAM ; `CUFFT_D2Z` / `CUFFT_Z2D`, découpage signé équilibré $b(N_{\text{fft}}) \in [13, 18]$ bits ([`carry_cub.cuh`](../FibGPU/engines/cuda/include/carry_cub.cuh)) et résolution de retenues signées `SignedCarryOp` en 1 passe `cub::DeviceScan::ExclusiveScan`.
- **Gardes FP64, `maxROE` et VRAM** : ratio `FP32/FP64 <= 8` (sauf `--allow-slow-fp64`, ex. RTX 5080 ratio `64` : `exit 4` sans le drapeau ; natif sur `A100` `1:2`), `maxROE < 0,40` et `maxAbsVal < 2^52` (sinon réduction `b - 1` jusqu'à `b_min = 10`), garde VRAM $\min(92\% \text{ libre}, \text{libre} - 1\text{ GiB})$ (`exit 4` vérifié en direct à `10B` sur RTX 5080 16 Gio car `19,56 Go > 15,78 Go`).

### 3.3 `cuda-ntt` — Moteur GPU déterministe 2×64 bits + CRT + CUB (`build/fib_cuda --mode ntt`)

- **Arithmétique exacte à 2 premiers 64 bits** ([`primes_ntt.cuh`](../FibGPU/engines/cuda/include/primes_ntt.cuh), [`ntt_2p64.cu`](../FibGPU/engines/cuda/src/ntt_2p64.cu)) : $p_1 = 2^{64} - 2^{32} + 1$ (Goldilocks, $g_1 = 7$) et $p_2 = 2^{64} - 2^{34} + 1$ ($g_2 = 10$), mots de 48 bits, constantes vérifiées par `static_assert`.
- **NTT 4-step DIF/carré/DIT fusionné & réductions batchées Montgomery** : travail *in-place* sur 2 tampons VRAM (`d_ntt1`, `d_ntt2`), table *twiddles* en $O(\sqrt{N})$, extension mixte radix-3 ($N = 3 \cdot 2^k$), CRT `uint128` + `CarryOp` tuilé CUB ([`crt_carry.cu`](../FibGPU/engines/cuda/src/crt_carry.cu)) et streaming hôte pinné fixe (`16 MiB`, `<= 64 MiB` vérifié par `static_assert`).
- **Capacité** : jusqu'à $n \le 1{,}4847 \times 10^{11}$ ($2^{31}$) et $n \le 2{,}227 \times 10^{11}$ ($3 \cdot 2^{30}$, `~80,76 Go` VRAM sur GPU `G4` 96 Go) ; **`max_roe = null`** (entièrement déterministe).

---

## 4. Format `"FIBC"` v1, protocole v2 et vérification

- **Format binaire `"FIBC"` v1** ([`internal/fibc/format.go`](../FibGPU/internal/fibc/format.go)) : en-tête fixe 24 octets LE (`"FIBC"`, `version = 1`, `n`, `bitlen`, invariant `bitlen == 0` ssi `n == 0`) suivi de `L` limbs `uint64_le` normalisés (LSW-first). Les listes (`fibgpu list`) concatènent directement des trames `"FIBC"` v1. Le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé ; `--zstd` ajoute un cadre RFC 8878 + xxHash64 (décompression `zstd -dc`, repli `build/fib_flint --decompress-zstd` uniquement sur `exec.ErrNotFound`).
- **Protocole JSONL v2 (`protocol_version = 2`, `< 2 Ko`, borne `2 048` octets/ligne)** :
  1. **`COMMIT`** (worker → orchestrateur, avant toute lecture `stdin`) : `engine`, `n`, `bitlen`, `num_limbs`, `sha256`, **`sci`** (`O(1)`), `compute_ms`, `max_roe`. L'orchestrateur valide `bitlen`/`sci` contre l'oracle Binet par intervalles (`ExpectedSci`) et — pour `n <= 10^8` sauf `--no-fibcpu` — contre le **digest SHA-256 `"FIBC"` v1 direct de `../FibCPU/fibcalc -n <N> -algo fast -format bin -q`**.
  2. **`CHALLENGE`** (orchestrateur → worker) : 8 premiers distincts tirés via `crypto/rand` dans $[2^{62}, 2^{63})$ hors 36 `FORBIDDEN_PRIMES`, re-vérifiés côté worker par Miller–Rabin déterministe à 7 bases.
  3. **`PROOF`** (worker → orchestrateur) : 16 résidus `(fn_mod_p, fnm1_mod_p)` réduits directement depuis les mêmes tampons de limbs (non-tautologie), `cassini_ok`, `doubling_ok` et `verify_ms`.
- **Modèle de menace & atomicité** : détecte les fautes accidentelles ($P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $n = 10^{10}$, `0` sur bit isolé). Aucun fichier `--export-bin` n'est rendu visible avant validation complète de `PROOF` (renommage atomique local ou streaming SSH brut + `rm -f` distant).
- **Vérification hors ligne (`fibgpu verify`)** : décode un fichier `.fibc` / `.fibc.zst` en une passe streaming (en-tête, limbe de tête, SHA-256, 8 résidus premiers, `sci` `O(1)`, Binet + `FastDoublingModUint64`, et `--parity` contre `FibCPU` pour `N <= 10^8`). Également validé sur les sorties `"FIBC"` v1 produites par `FibCPU` et `FibPolyglotte` dans `tests/conformance` et `tests/highvalue`.

---

## 5. Topologie d'exécution et portes qualité

- **Local (`--target local`, `0 CU`)** : `FibGPU\build\fibgpu.exe` sous Windows 11 (`verify`, `--version`, `colab doctor --check-mcp`) ; `./build/fibgpu` + `./build/fib_flint` + `./build/fib_cuda` depuis `FibGPU/` en WSL2 Ubuntu 24.04 (invoqué aussi directement par `tests/runner` via `wsl -e` et par [Web Cockpit](../cockpit/README.md) via `FibGpuLocalView`).
- **Google Colab (`--target colab`, opt-in et durci en `3941b4e`)** : WSL Ubuntu 24.04 + `google-colab-cli 0.8.1` (`--auth=adc` 4 scopes exacts, clé SSH `ed25519`), `SessionGuard` anti-orphelins (`sync.Once` + `context.WithoutCancel` 30 s), `colab stop-all --yes`, plafonds CU par jalon (`0,50 / 5,00 / 12,00 / 7,50 CU`, alerte `25,00`, arrêt dur `30,00`), et intégration `colab-mcp v1.0.1` validée ([`docs/colab-antigravity-setup.md`](../FibGPU/docs/colab-antigravity-setup.md)). Durcissements clés :
  - **`classifyExitZeroStderrAuth`** ([`internal/colab/errors.go`](../FibGPU/internal/colab/errors.go)) : détecte les échecs d'authentification et HTTP `401`/`403` imprimés sur `stderr` lorsque `google-colab-cli sync_sessions()` avale `SystemExit` sur un store local vide et quitte en code `0`.
  - **Conversion `wslpath -u` pour `--config` Windows** ([`internal/colab/runner.go`](../FibGPU/internal/colab/runner.go), `findWindowsConfigArg`) : traduit automatiquement les chemins de configuration Windows passés au binaire `colab` en WSL2.
  - **Pilotage Web Cockpit** : vue dédiée `FibGpuColabView` (+ 4 sous-panneaux `views/colab/*`), garde double opt-in `SEC-CU-01` et diffusion SSE temps réel `colab.sessions` (`cockpit/internal/api/colab_stream.go`).
- **Codes de sortie** : `0` succès, `2` usage / combinaison invalide (`0 CU`), `3` échec de vérification / format / `maxROE`, `4` infra / binaire manquant / RAM-VRAM / FP64 lent, `5` timeout ou signal.

| Porte qualité | Environnement | Coût CU | Résultat vérifié |
|---|---|---|---|
| [`scripts/check.ps1`](../FibGPU/scripts/check.ps1) | Windows PS 5.1 | `0 CU` | **PASS** (`go1.27.4`, `-race`, couv. **`90,4 %`**, `golangci-lint v2.15.0` `0`, `govulncheck v1.7.0` `0`, 9 paquets / 9 arêtes, **10 invariants**, `118` tests Go, 6 vecteurs `.fibc`). |
| [`scripts/check.sh`](../FibGPU/scripts/check.sh) (`make check`) | Linux / WSL2 | `0 CU` | **PASS** (même chaîne Go avec `-race` obligatoire + sonde `stderr` fermé `2>&-`). |
| [`scripts/check-wsl.sh`](../FibGPU/scripts/check-wsl.sh) (`make check-wsl`) | WSL2 Ubuntu 24.04 | `0 CU` | **PASS** (couv. **`90,9 %`**, `cpu-flint` statique + 2 suites C + parité `FibCPU` `0..10^7` + `26/26` goldens, `cuda` fatbinary + 5 suites C++/CUDA hôte & GPU RTX 5080, `colab doctor` `6/6`, isolation vierge). |
| [`scripts/check-colab-smoke.sh`](../FibGPU/scripts/check-colab-smoke.sh) | WSL2 (opt-in) | `~0,003 CU` | **PASS** (durci `3941b4e`, `FM-22`, `F(10^6)` en `4,41 ms` compute, `0` session orpheline). |

---

## 6. Mesures vérifiées en direct (`0 CU` local & campagne Colab opt-in)

### 6.1 Station locale WSL2 (`0 CU` — Core Ultra 9 275HX 24 threads + RTX 5080 Laptop 16 Gio)

Sources : [`FibGPU/README.md`](../FibGPU/README.md) (médianes `compute_ms` et wall-to-wall) et exécution consolidée `tests/` (`0 CU`, wall-to-wall incluant pont `wsl -e` + certification complète).

| Indice `N` | `cpu-flint` (`compute` / `tests/` wall) | `cuda-ntt` (`compute` / `tests/` wall) | `cuda-cufft --allow-slow-fp64` (`compute` / `tests/` wall) | Parité SHA-256 (`"FIBC"` v1) |
|---:|---|---|---|---|
| `1 000 000` | **`1,41 ms`** / `129,5 ms` | `~256 ms` / `360,8 ms` | `—` / `378,9 ms` (`roe=0,0025`) | `465629b3b1ae` (11/11) |
| `10 000 000` | **`6,93 ms`** / `115,4 ms` | `—` / `323,8 ms` | `—` / `325,8 ms` (`roe=0,0078`) | `eecaad085086` (11/11) |
| `100 000 000` | **`56,70 ms`** / `174,1 ms` | `—` / `350,7 ms` | `—` / `381,0 ms` (`roe=0,0127`) | `db66424f296e` (8/8) |
| `1 000 000 000` | `—` / `756,6 ms` | **`236,11 ms`** / **`476,9 ms`** | `484,45 ms` / `625,5 ms` (`roe=0,0117`) | `c084099bdc04` (6/6) |
| `10 000 000 000` | `6 702,05 ms` / `9 377,6 ms` | **`962,82 ms`** / **`1 429,9 ms`** (`141,1 MiB` RAM hôte) | **Garde VRAM `exit 4`** vérifiée (`287,8 ms`, `19,56 Go > 15,78 Go`) | `725499faec5b` (5/5) |

- À `10B`, `cuda-ntt` sur RTX 5080 (`962,82 ms` compute / `1,24–1,43 s` wall) atteint **`6,96×`** face à `cpu-flint` (`6,70 s` compute) et **`15,19×`** face à `FibCPU fast` en compute (et **`9,48×`** en wall-to-wall consolidé `1,43 s` vs `13,56 s`), avec **`104,3×` moins de RAM hôte** (`141,1 MiB` vs `14,7 GiB`).

### 6.2 Campagne multi-GPU Google Colab (opt-in, `2,53 CU` consommés, `0` orphelin)

Source : [`FibGPU/README.md`](../FibGPU/README.md) (fatbinary `./build/fib_cuda` exécuté sans retouche sur Ubuntu 24.04.4 / CUDA 13.0, parité SHA-256 `1M..10B` certifiée, `28/28` scénarios `feature_map.md` vérifiés) :

| Accélérateur Colab | Moteur à `10B` (`compute_ms` médiane session chaude) | Observation clé vérifiée |
|---|---|---|
| **`A100-SXM4-80GB`** (FP64 `1:2`) | `cuda-cufft` natif **`780,55 ms`** (`roe=0,0472`) · `cuda-ntt` `944,78 ms` | `cuda-cufft` sans `--allow-slow-fp64` devance `cuda-ntt` de **`1,21×`** grâce au FP64 natif `1:2` (`19,56 Go` VRAM). |
| **`L4`** (22,5 Gio, FP64 lent) | `cuda-ntt` **`1 922,67 ms`** · `cuda-cufft --allow-slow-fp64` `3 013,56 ms` | `cuda-ntt` devance `cuda-cufft` de **`1,57×`**. |
| **`T4`** (15 Gio, FP64 lent) | `cuda-ntt` **`3 218,65 ms`** | Fatbinary précompilé et `--remote-build` validés ; export streamé `100M` `.fibc.zst` + `verify --parity` PASS. |
| **`G4` (96 Go) / `H100`** | Non alloués (`0,00 CU`, indisponibles côté backend Colab) | Cubins `sm_120`/`sm_90` + PTX `compute_90` vérifiés dans `./build/fib_cuda` ; jalon `100B` bloqué par l'offre backend. |

---

## 7. Forces, limites et compromis architecturaux

### Forces

- **Accélération prouvée et économe en RAM à `10B`** : `cuda-ntt` franchit `F(10B)` sous la seconde de calcul (`963 ms` RTX 5080 local `0 CU`, `945 ms` A100 ; `781 ms` `A100 cuda-cufft`), avec seulement `141,1 MiB` de RAM hôte et parité SHA-256 certifiée contre `FibCPU` et `FibPolyglotte`.
- **Vérifiabilité de bout en bout sans coût de transfert** : échange *commit-then-challenge* v2 `< 2 Ko`, 8 défis premiers aléatoires hors `FORBIDDEN_PRIMES`, `sci` `O(1)` vs Binet, `Cassini`/`doubling` et pont SHA-256 `"FIBC"` v1 direct vers `FibCPU`.
- **Orchestrateur Go durci et portable** : zéro dépendance tierce, DAG 9 paquets / 9 arêtes verrouillé mécaniquement, `SessionGuard` anti-fuite de CU vérifié en conditions réelles (`0` orphelin sur la campagne `2,53 CU`).
- **Isolation et intégration monorepo** : `FibGPU/` vérifie la parité binaire avec `FibCPU` en lecture seule (`MonorepoIsolation`) et s'intègre proprement dans la suite consolidée `tests/` en `0 CU`.

### Limites et compromis

- **Quirk `fibgpu list` avec `cuda-cufft`** : `cmd_list.go:buildListWorkerArgs` ne transmet pas `--allow-slow-fp64`, si bien que `fibgpu list --engine cuda-cufft --allow-slow-fp64` quitte en code `4` sur GPU grand public (ratio `FP32/FP64 > 8`) ; `cpu-flint` et `cuda-ntt` fonctionnent normalement.
- **Dépendance environnementale des moteurs natifs** : les moteurs `fib_flint` et `fib_cuda` exigent Linux/WSL2 (compilation statique FLINT `3.6.0` et CUDA `13.0`) ; `build\fibgpu.exe` Windows natif ne couvre que `verify`, `--version`, `--help` et `colab doctor --check-mcp`.
- **Jalon `100B` propre à `FibGPU` dépendant de l'offre GPU 96 Go (`G4`)** : `G4` et `H100` restent indisponibles sur le backend Colab au moment de la campagne, limitant les mesures terrain vérifiées de `FibGPU` à `10B` (`100B` local `0 CU` étant désormais certifié par [`FibCPUGPU/`](approche-4-fibcpugpu.md) en `18,55 s` et [`FibCPU/`](approche-1-fibcpu.md) en `1m 59,78 s`).
- **Coût du zéro dépendance Go & portée assumée** : analyseur CLI manuel pour 5 sous-commandes, décompression `.fibc.zst` déléguée à `zstd` externe (ou `fib_flint`), `verify --parity` plafonné à `N <= 10^8`, TPU exclus, et modèle de menace orienté fautes accidentelles (vérification indépendante d'un fichier par `fibgpu verify`).
