# FibGPU

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · **`FibGPU/` (ici)** · [`FibCPUGPU/`](../FibCPUGPU/README.md) · [`cockpit/` (Web Cockpit)](../cockpit/README.md) · [`tests/` (Suite consolidée)](../tests/README.md)

Calculateur exact de grands nombres de Fibonacci *F*(*n*) combinant un moteur CPU AVX2 multithreadé (`cpu-flint` sur FLINT 3.6.0 / `flint_mpn_*`) et deux moteurs GPU CUDA (`cuda-cufft` FP64 R2C, puis `cuda-ntt` déterministe à 2 premiers 64 bits + CRT + CUB), pilotés par une CLI Go autonome (`fibgpu`) en exécution locale (`0 CU` par défaut) ou sur Google Colab (opt-in via WSL).

## Vue d'ensemble et positionnement

`FibGPU/` est le troisième sous-projet natif du monorepo [`agbruneau/Fibonacci`](../README.md). Son nom reste indépendant de l'hébergeur : les moteurs natifs tournent sur tout hôte Linux x86-64 / NVIDIA local ou distant, et Google Colab sert de cible d'orchestration opt-in dans le cadre des Compute Units (CU) d'un abonnement.

La conception repose sur quatre principes :

- **Calcul 100 % binaire et notation exponentielle `O(1)` sur demande.** Toute la chaîne de calcul, de stockage et de protocole fonctionne en binaire pur (`"FIBC"` v1) sans aucune conversion base 10. La représentation humaine est fournie sur demande en notation exponentielle `O(1)` (`sci`, arrondi half-to-even, précision `--precision 1..34`, défaut `7`, zéro `float64`). Chaque résultat de `run` est certifié en *O*(*B*) par un échange *commit-then-challenge* v2 de `< 2 Ko`, et la sous-commande `list` calcule des plages ou listes arbitraires en streaming natif (`O(B)` RAM sur tampons roulants).
- **Zéro dépendance Go tierce.** Le module `github.com/agbruneau/Fibonacci/FibGPU` (`go 1.26`) s'appuie uniquement sur la bibliothèque standard Go ; les outils qualité et les archives natives sont épinglés avec leurs empreintes dans [`scripts/tools.env`](scripts/tools.env).
- **Isolation stricte du monorepo.** `FibGPU/` ne modifie aucun fichier de [`FibCPU/`](../FibCPU/), [`FibPolyglotte/`](../FibPolyglotte/) ni [`FibCPUGPU/`](../FibCPUGPU/). Le recoupement externe utilise `../FibCPU/fibcalc` et `../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json` en lecture seule uniquement.
- **Positionnement complémentaire avec [`FibCPUGPU/`](../FibCPUGPU/README.md).** `FibGPU/` couvre l'accélération locale (`cpu-flint` FLINT 3.6.0 AVX2, `cuda-cufft` FP64 R2C et `cuda-ntt` 2×64 bits + CRT/CUB, vérifié jusqu'à `10B` en `962,82 ms` compute / `1,24–1,43 s` wall sur RTX 5080) ainsi que l'orchestration Colab mono-session (`T4`/`L4`/`A100`), tandis que [`FibCPUGPU/`](../FibCPUGPU/README.md) étend le monorepo au calcul exact local `1B..100B` en NTT 3×64 bits (`C(0-compact)`–`C(iii)` + `"spill-odirect"` + `Milestone DAG`), au streaming `0..100B` en mémoire `O(1)` (`"FIBS"`/`"FIBM"` v1) et à l'orchestration opt-in Google Colab à 4 piliers (`J5`).
- **Périmètre matériel.** Les TPU Colab restent hors du chemin critique (absence de `float64`/`int64` natifs et de premiers NTT 31 bits suffisants pour un unique *F*(*n*) en `batch = 1`).

## Architecture et moteurs

L'orchestrateur Go suit une architecture en couches verrouillée par [`internal/arch_test.go`](internal/arch_test.go) (**9 paquets, 9 arêtes d'import internes, 3 feuilles pures, zéro cycle**) et **10 invariants** mécanisés dans [`internal/invariants_test.go`](internal/invariants_test.go) (`TestRepoInvariants`, incluant `NoBase10Residuals`).

| Composant | Rôle | Détails clés |
|---|---|---|
| [`cmd/fibgpu/`](cmd/fibgpu/) | Point d'entrée mince | Gestion des signaux OS (`SIGINT`/`SIGTERM`), délégation à `internal/cli`, `os.Exit`. |
| [`internal/cli/`](internal/cli/) | Façade CLI et rendu | Analyse manuelle des arguments, résolution `--engine auto`, sous-commande `list`, mapping des codes `0/2/3/4/5`, sorties ASCII LF ou JSON (`schema_version = 2`). |
| [`internal/protocol/`](internal/protocol/) | Machine à états JSONL v2 | Protocole *commit-then-challenge* (`protocol_version = 2`, `< 2 Ko`, borne `2 048` octets/ligne) et `LIST_RESULT`, agnostique du transport. |
| [`internal/fibc/`](internal/fibc/) | Codec `"FIBC"` v1 & `sci` `O(1)` | Feuille pure : lecture/écriture mono- et multi-trames petit-boutiste, SHA-256, formateur exponentiel `O(1)` sans `float64` (incluant `Seek` sur fichier non compressé), détection/décompression `zstd` (RFC 8878). |
| [`internal/oracle/`](internal/oracle/) | Oracles indépendants | Feuille pure : `FastDoublingModPairUint64` (0 alloc), Binet par intervalles `big.Float` (`ExpectedSci`, 320→4 096 bits), 36 `FORBIDDEN_PRIMES`, adaptateur binaire `FibCPU`. |
| [`internal/colab/`](internal/colab/) | Adaptateur Google Colab | Feuille pure : passerelle WSL `google-colab-cli --auth=adc`, `SessionGuard` (`sync.Once` + `context.WithoutCancel`), `doctor`, `deploy`, `export` streamé. |
| [`internal/bench/`](internal/bench/) | Banc en série | Exécution sur session chaude (`warmup`, `runs`), statistiques `min`/`median`/`p95`/`max`, suivi `cu_delta >= 0`. |
| [`engines/cpu-flint/`](engines/cpu-flint/) | Moteur CPU AVX2 (`fib_flint`) | C17 lié statiquement à FLINT 3.6.0 (`--enable-avx2`) + GMP 6.3.0 (`--enable-fat`) + `libzstd`. Utilise `flint_mpn_sqr` sur `mp_ptr` / `mp_size_t` 64 bits (zéro `fmpz_fib_ui`, `mpz_t`, `fmpz_t` ni base 10), politique de threads `k = 7`, garde pré-allocation RAM et modes natifs `--list-range` (2 tampons roulants `mpn_add` 0 réalloc/terme) et `--list-stdin`. |
| [`engines/cuda/`](engines/cuda/) | Moteurs GPU CUDA (`fib_cuda`) | C++20 / CUDA 13.0 (*fatbinary* `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, `--cudart static`) : `cuda-cufft` (FP64 R2C `CUFFT_D2Z`/`CUFFT_Z2D`, découpage signé équilibré, `SignedCarryOp`, garde `maxROE < 0,40` et `perfRatio <= 8`) et `cuda-ntt` (2 premiers 64 bits `p₁ = 2⁶⁴ − 2³² + 1`, `p₂ = 2⁶⁴ − 2³⁴ + 1`, CRT `uint128`, `CarryOp` CUB, 2 tampons VRAM *in-place*, capacité déterministe `N = 2³¹` jusqu'à *n* ≤ 1,4847 × 10¹¹ et extension mixte `N = 3·2³⁰` jusqu'à *n* ≤ 2,227 × 10¹¹). |

### Organisation du dossier

```text
FibGPU/
├── README.md, CONTEXT.md
├── Makefile, go.mod, .golangci.yml, .gitattributes, .gitignore
├── cmd/fibgpu/              point d'entrée CLI Go
├── internal/                arch_test.go, invariants_test.go et paquets internes (cli, bench, colab, fibc, oracle, protocol)
├── contracts/               harnais contrat binaire, feature_map.md, 6 vecteurs dorés fib_*.fibc et vectors.json
├── engines/
│   ├── cpu-flint/           moteur C17 FLINT 3.6.0 / flint_mpn_* et tests natifs
│   └── cuda/                moteurs CUDA cuda-cufft + cuda-ntt (2x64 bits + CRT + CUB) et suites hôte/GPU
├── scripts/                 tools.env, check.ps1, check.sh, check-wsl.sh, check-colab-smoke.sh, build-*-wsl.sh
├── docs/
│   ├── adr/                 0001-architecture.md
│   └── colab-antigravity-setup.md
└── .agents/skills/          fibgpu-verify/SKILL.md et colab-operator/SKILL.md
```

## Prérequis

- **Orchestrateur Go et vérification locale (`0 CU`)** : Go 1.26 ou plus (Windows 11 avec PowerShell 5.1, Linux ou WSL Ubuntu 24.04). Optionnel : `zstd` sur `PATH` pour vérifier des archives `.fibc.zst` sans `build/fib_flint`.
- **Compilation du moteur `cpu-flint` (Linux / WSL Ubuntu 24.04)** : `gcc`, `make`, `m4`, `xz-utils`, `libzstd-dev`, `curl` (téléchargement vérifié par SHA-256 et compilation statique de GMP 6.3.0, MPFR 4.2.2 et FLINT 3.6.0 dans `$HOME/.cache/fibgpu-deps` via [`scripts/build-flint-wsl.sh`](scripts/build-flint-wsl.sh) ; `libflint-dev` d'Ubuntu n'est pas utilisé).
- **Compilation du moteur `cuda` (Linux / WSL ou `--remote-build` sur VM Colab)** : `nvcc` (CUDA Toolkit 13.0), `g++`, `libzstd-dev` via [`scripts/build-cuda-wsl.sh`](scripts/build-cuda-wsl.sh).
- **Exécution Google Colab (opt-in uniquement)** : WSL Ubuntu 24.04 avec `google-colab-cli` (`uv tool install google-colab-cli`), `gcloud` configuré en ADC 4 scopes (`--auth=adc`) et clé SSH `ed25519` ; pour l'intégration interactive Antigravity, `uvx` Windows natif pour `colab-mcp`. Voir [`docs/colab-antigravity-setup.md`](docs/colab-antigravity-setup.md).

## Démarrage rapide et commandes CLI

Toutes les commandes ci-dessous se lancent depuis le dossier `FibGPU/`. Exécuter toujours le binaire compilé (`build/fibgpu` ou `build\fibgpu.exe`), jamais `go run` (qui masque les codes de sortie contractuels `2`, `3`, `4` et `5`).

### Compiler et vérifier le binaire (`0 CU`)

Sous Linux / WSL :

```bash
make build
./build/fibgpu --version
./build/fibgpu verify --no-fibcpu contracts/fib_94.fibc
```

Sous Windows PowerShell 5.1 :

```powershell
go build -trimpath -o build\fibgpu.exe ./cmd/fibgpu
.\build\fibgpu.exe --version
.\build\fibgpu.exe verify --no-fibcpu contracts\fib_94.fibc
```

### Grammaire des sous-commandes

```text
usage: fibgpu run [OPTIONS] N
       fibgpu list [OPTIONS] <N | A..B | n1,n2,...>
       fibgpu verify [OPTIONS] <file.fibc>
       fibgpu bench [OPTIONS] N [N...]
       fibgpu colab <status|usage|stop-all|doctor> [OPTIONS]
       fibgpu --help | -h
       fibgpu --version | -V
```

| Sous-commande | Usage principal | Options clés |
|---|---|---|
| `run` | Calcule *F*(*N*) via le moteur sélectionné et exécute la vérification *commit-then-challenge* v2. | `--target <local\|colab>`, `--engine <auto\|cpu-flint\|cuda-cufft\|cuda-ntt>`, `--accelerator <cpu\|T4\|L4\|A100\|G4\|H100>`, `--high-mem`, `--threads N`, `--allow-slow-fp64`, `--remote-build`, `--export-bin PATH`, `--zstd`, `--precision P`, `--fibcpu-bin PATH`, `--no-fibcpu`, `--timeout DURATION`, `--json`, `-q` |
| `list` | Calcule une plage contiguë (`N` = `0..N`, `A..B`) ou une liste arbitraire (`n1,n2,...`) via un worker natif persistant (`O(B)` RAM sur tampons roulants). | `--engine <auto\|cpu-flint\|cuda-cufft\|cuda-ntt>`, `--format <none\|bin\|sci>`, `--sci`, `--precision P` (`1..34`, défaut `7`), `--export-bin PATH`, `--threads N`, `--allow-slow-fp64`, `--timeout DURATION`, `--json`, `-q` |
| `verify` | Vérifie hors ligne un fichier `.fibc` ou `.fibc.zst` (en-tête canonique, SHA-256, 8 résidus modulaires, Binet `sci` `O(1)` et recoupement binaire `FibCPU`). | `--parity` (parité SHA-256 complète contre `FibCPU`, `N <= 10^8`), `--precision P`, `--fibcpu-bin PATH`, `--no-fibcpu`, `--json`, `-q` |
| `bench` | Mesure en série sur session chaude (`warmup` + `runs`) et calcule `min`/`median`/`p95`/`max` + `cu_delta`. | Mêmes options de ciblage que `run` (sans `--export-*`), plus `--warmup N` (défaut `1`), `--runs N` (défaut `5`), `--out PATH` |
| `colab` | Diagnostique et administre l'environnement Google Colab en lecture seule ou nettoyage sécurisé. | `status`, `usage`, `doctor [--check-mcp]`, `stop-all [--yes]` (`--yes` obligatoire hors TTY), `--colab-config PATH`, `--json`, `-q` |

Exemples courants (une fois les moteurs natifs compilés ou l'environnement Colab configuré) :

```bash
# Calcul local certifié avec cpu-flint (0 CU)
./build/fibgpu run --target local --engine cpu-flint 1000000

# Vérification d'un vecteur doré avec parité SHA-256 contre FibCPU (0 CU)
./build/fibgpu verify --parity --fibcpu-bin ../FibCPU/fibcalc contracts/fib_94.fibc

# Banc local reproductible en JSON (0 CU)
./build/fibgpu bench --target local --warmup 1 --runs 5 --json 100000 1000000

# Diagnostic de la pile Colab dans WSL (0 CU)
./build/fibgpu colab doctor
```

Pour inclure le contrôle du serveur `colab-mcp` côté Windows natif (`0 CU`) :

```powershell
.\build\fibgpu.exe colab doctor --check-mcp
```

### Codes de sortie

| Code | Signification |
|---|---|
| `0` | Succès (calcul ou fichier vérifié, ou commande diagnostique verte). |
| `2` | Erreur d'usage, argument invalide ou combinaison d'options interdite (rejet statique à `0 CU`, `stdout` vide). |
| `3` | Échec de vérification (format `"FIBC"` v1 ou `.zst` invalide, discordance modulaire/Binet/`FibCPU`, échec `Cassini`/`doubling`, dépassement `maxROE`). |
| `4` | Erreur d'infrastructure ou de ressource (moteur ou `fibcalc` introuvable, garde RAM/VRAM, GPU FP64 lent sans `--allow-slow-fp64`, échec Colab/SSH/ADC). |
| `5` | Dépassement de `--timeout` ou annulation par signal (`SIGINT`/`SIGTERM`). |

## Format `"FIBC"` v1 et protocole *commit-then-challenge*

- **Format binaire `"FIBC"` v1** : en-tête canonique de 24 octets (`magic` `"FIBC"`, `version = 1` en `uint32_le`, `n` en `uint64_le`, `bitlen` en `uint64_le`), suivi de `L = ⌈bitlen / 64⌉` limbs `uint64_le` sans limb de poids fort nul (`L = 0` si et seulement si `n = 0`). Un flux de liste est une concaténation directe de trames `"FIBC"` v1 valides. Le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé ; l'option `--zstd` encapsule ce flux dans un cadre `libzstd` avec somme xxHash64 (RFC 8878, magie `28 B5 2F FD`).
- **Protocole JSONL v2 (`protocol_version = 2`, `< 2 Ko` total, borne `2 048` octets/ligne)** :
  1. Le worker calcule `(F(n), F(n − 1))` puis émet `COMMIT` (`sha256`, `bitlen`, `num_limbs`, `sci`, `max_roe`) avant toute lecture sur `stdin`.
  2. L'orchestrateur tire 8 nombres premiers distincts dans `[2⁶², 2⁶³)` (hors des 36 `FORBIDDEN_PRIMES`) par échantillonnage par rejet (`crypto/rand`) et envoie `CHALLENGE`.
  3. Le worker réduit directement les mêmes tampons de limbs (non-tautologie) pour émettre `PROOF` (`fn_mod_p`, `fnm1_mod_p`, `cassini_ok`, `doubling_ok`).
  4. L'orchestrateur valide les 8 paires modulaires contre `FastDoublingModPairUint64`, `sci` contre l'oracle Binet par intervalles (`ExpectedSci`) et le digest SHA-256 `"FIBC"` v1 contre `../FibCPU/fibcalc -format bin -q` (pour `n <= 10^8`, sauf `--no-fibcpu`).
- **Modèle de menace et atomicité** : le protocole détecte les fautes accidentelles (calcul, arrondi FP64, retenue, mémoire ou transport) avec probabilité de non-détection `P_miss ≤ 1,60 × 10⁻⁷²` à *n* = 10¹⁰ et `0` pour tout basculement d'un bit isolé. Aucun fichier `--export-bin` n'est rendu visible avant validation complète de `PROOF` (écriture en fichier temporaire puis renommage atomique).

## Portes qualité

Toutes les portes locales et WSL consomment strictement **`0 CU`** et ne créent aucune VM Colab.

| Commande | Environnement | Coût CU | Contenu vérifié |
|---|---|---|---|
| `.\scripts\check.ps1` | Windows PowerShell 5.1 | `0 CU` | `go build`, 0 dépendance tierce, `go vet`, `go test -shuffle=on -count=1` (avec `-race` si CGO disponible), `arch_test.go`, `invariants_test.go`, 6 vecteurs dorés `contracts/fib_*.fibc`, `golangci-lint` (0 finding), couverture `>= 90,0 %`, `govulncheck`. |
| `make check` (`bash scripts/check.sh`) | Linux / WSL | `0 CU` | Même chaîne Go avec `-race` obligatoire et sonde `stderr` fermé (`2>&-`) sur le binaire compilé. |
| `make check-wsl` (`bash scripts/check-wsl.sh`) | WSL Ubuntu 24.04 | `0 CU` | `scripts/check.sh`, compilation statique `cpu-flint` + `test` + `test-mpn64`, parité SHA-256 contre `FibCPU` (`0..10^7`), 26 cas de `fibonacci_golden.json`, build/tests `cuda` si `nvcc` présent, `fibgpu colab doctor` et contrôle d'isolation `../FibCPU` / `../FibPolyglotte`. |
| `make check-colab-smoke` | WSL Ubuntu 24.04 (opt-in) | Opt-in faible | Pré-vol `colab doctor`, calcul certifié *F*(10⁶) sur Colab CPU via `SessionGuard`, vérification `0` session orpheline après arrêt et `cu_delta >= 0`. |

## État vérifié

Conformément à la discipline factuelle du projet (`IA-R1`–`IA-R3`, [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) `D12`), seules les mesures réellement exécutées (en local `0 CU` et lors de la campagne opt-in Google Colab `2,53 CU`) sont rapportées ci-dessous ; aucune latence d'accélérateur non alloué (`G4`, `H100`) n'est extrapolée.

- **Portes qualité et conformité (`0 CU`)** :
  - **Windows (`scripts/check.ps1`)** : **PASS** (`go1.27.4`, `-race` actif, couverture **`90,4 %`** ≥ `90,0 %`, `golangci-lint v2.15.0` **`0 issues`**, `govulncheck v1.7.0` **`0`** vulnérabilité, 9 paquets / 9 arêtes `internal/arch_test.go`, **10 invariants** `internal/invariants_test.go` dont `NoBase10Residuals`, 6 vecteurs dorés `contracts/fib_*.fibc`).
  - **WSL2 Ubuntu 24.04 (`bash scripts/check-wsl.sh`)** : **PASS** (Go `-race`, couverture **`90,9 %`**, `golangci-lint` **`0`**, `govulncheck` **`0`**, `cpu-flint` statique PIC AVX2 FLINT 3.6.0 + `test_fib_flint` + `test_mpn_64bit` + parité `FibCPU` `0..10⁷` + `26/26` cas `fibonacci_golden.json`, `cuda` fatbinary `sm_75..sm_120` `--cudart static` + `4/4` suites hôte + `4/4` suites GPU RTX 5080, `colab doctor` `6/6 OK`, isolation `../FibCPU` et `../FibPolyglotte` vierge).
  - **Carte de fonctionnalités (`contracts/feature_map.md`)** : **28/28 scénarios vérifiés** (`27/27` locaux `0 CU` PASS sur binaire compilé + `FM-15` `7/7 OK` Windows, `FM-22` `scripts/check-colab-smoke.sh` PASS sur Colab CPU, et export streamé `FM-28` `.fibc.zst` `100M` → `verify --parity` validé sur Colab `T4`/`L4`/`A100` ; le jalon `100B` sur `G4` reste bloqué par l'indisponibilité backend `G4`).
- **Audit et optimisation (`87/87` constats résolus et contre-vérifiés `Builder ≠ Grader`)** :
  - `cpu-flint` (`16` constats), `cuda` (`42` constats) et orchestrateur Go (`29` constats) optimisés et validés (SHA-NI runtime confiné, NTT 4-step DIF/carré/DIT fusionné, réductions batchées Montgomery GPU, streaming pinné `<= 64 MiB`, Möller-Granlund Go `0 DIVQ`/limb).
- **Certification bit-à-bit et banc local `FibGPU` vs `FibCPU` (`1M..10B`, WSL2, Core Ultra 9 275HX 24 threads + RTX 5080 Laptop 16 Gio)** :
  - Parité SHA-256 bit-à-bit exacte entre `cuda-ntt`, `cpu-flint`, `cuda-cufft` (`1M..1B`), `cuda-ntt` == `cpu-flint` (`10B`), recoupement binaire `FibCPU` (`-format bin -q` ; anciennement `-last-digits 18` lors du relevé pré-convergence `"FIBC"` v1) et `verify --parity` sur exports `.fibc.zst` (`1M..100M`, plus `verify` sur `1B` en `168,5 ms`).
  - Sur `1M..100M`, `cpu-flint` est le plus rapide (`1,41 ms`, `6,93 ms`, `56,70 ms` médianes `compute_ms`, soit **`1,98×`–`2,62×`** plus rapide que `FibCPU fast`).
  - Sur `1B` et `10B`, `cuda-ntt` domine largement : **`236,11 ms`** à `1B` (**`5,56×`** vs `FibCPU fast`, **`6,92×`** vs `FibCPU fft`) et **`962,82 ms`** à `10B` (`1 241,27 ms` wall-to-wall avec certification complète, **`15,19×`** vs `FibCPU fast` `14 625,24 ms`, **`16,52×`** vs `FibCPU fft` `15 906,32 ms`, **`6,96×`** vs `cpu-flint` `6 702,05 ms`), avec seulement **`141,1 MiB`** de RAM hôte (**`104,3×`** moins que `FibCPU` `14 714,3 MiB`).
  - `cuda-cufft --allow-slow-fp64` (ratio matériel RTX 5080 `FP32/FP64 = 64`) certifie `1M..1B` (`484,45 ms` à `1B`, `max_roe = 0,0117 < 0,40`, **`2,71×`** vs `FibCPU fast`) et déclenche proprement la garde VRAM (`exit 4`, `19,56 Go > 15,78 Go` libres) à `10B`.
- **Campagne multi-GPU et test fumée Google Colab (opt-in, `2,53 CU` / `15,0 CU`, `0` orphelin)** :
  - Compatibilité VM Colab (Ubuntu 24.04.4, CUDA 13.0, pilote `580.82.07`) confirmée **sans retouche de code** : fatbinary précompilé `./build/fib_cuda` exécuté directement sur `T4`, `L4` et `A100`, `--remote-build` validé sur `T4`, `SessionGuard` éphémère, avertissement `L4 --high-mem`, export streamé `100M` `.fibc.zst` + `verify --parity` sur les 3 GPU et test fumée `FM-22` (`scripts/check-colab-smoke.sh`) **PASS** (`compute = 4,41 ms`, `0` orphelin).
  - Parité SHA-256 bit-à-bit certifiée sur `1M..10B` (`T4`, `L4`, `A100`) ; **`cuda-cufft` certifié jusqu'à `10B`** (`19,56 Go` VRAM, `max_roe = 0,0472 < 0,40`) en natif **sans `--allow-slow-fp64`** sur **`A100-SXM4-80GB`** (FP64 `1:2`) et avec `--allow-slow-fp64` sur **`L4`** (`22,5 Gio`).
  - Médianes `compute_ms` sur session chaude à `10B` : **`A100 cuda-cufft` natif `780,55 ms`** (**`1,21×`** devant **`A100 cuda-ntt` `944,78 ms`**, **`18,74×`** devant `FibCPU fast`), **`L4 cuda-ntt` `1 922,67 ms`** (**`1,57×`** devant `L4 cuda-cufft` `3 013,56 ms`), **`T4 cuda-ntt` `3 218,65 ms`** — illustrant le croisement FP64 `1:2` (`A100`) vs FP64 lent (`L4`/`T4`/`RTX 5080`).
  - Concurrence de compte limitée à `1` GPU actif (`HTTP 503` sur allocations parallèles) ; **`G4`** et **`H100`** confirmés indisponibles même en exclusivité (`0,00 CU`, cubins `sm_120`/`sm_90` + `sm_90.ptx` vérifiés dans `./build/fib_cuda`). Solde final `3 792,87 → 3 790,34 CU` (`active_assignments = 0`, `cu_rate_per_hour = 0`, `0` session orpheline).

## Documentation

- [`CONTEXT.md`](CONTEXT.md) : index minimal et glossaire du domaine (`"FIBC"` v1, `SessionGuard`, `maxROE`, `flint_mpn_*`, `SignedCarryOp`/`CarryOp`).
- [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) : décisions d'architecture initiales (`D1`–`D13` ; la spécification, le plan d'origine et le rapport d'audit `2026-12` restent consultables dans l'historique Git).
- [`docs/colab-antigravity-setup.md`](docs/colab-antigravity-setup.md) : configuration WSL `google-colab-cli`, clé `ed25519`, ADC 4 scopes, skill `colab-operator` et `colab-mcp` sous Windows.
- [`contracts/feature_map.md`](contracts/feature_map.md) : carte des parcours observables sur binaire compilé (`FM-01`–`FM-28`).
- [`.agents/skills/fibgpu-verify/SKILL.md`](.agents/skills/fibgpu-verify/SKILL.md) et [`.agents/skills/colab-operator/SKILL.md`](.agents/skills/colab-operator/SKILL.md) : skills Antigravity versionnés dans le sous-projet.

## Licence

`FibGPU` est distribué sous [licence Apache 2.0](../LICENSE), la licence du dépôt `agbruneau/Fibonacci`. Voir [`LICENSE`](../LICENSE) et [`NOTICE`](../NOTICE) à la racine.
