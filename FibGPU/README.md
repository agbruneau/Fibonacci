# FibGPU

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [`FibGo/` (FibCalc)](../FibGo/README.md) · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · **`FibGPU/` (ici)**

Calculateur exact de grands nombres de Fibonacci *F*(*n*) combinant un moteur CPU AVX2 multithreadé (`cpu-flint` sur FLINT 3.6.0 / `flint_mpn_*`) et deux moteurs GPU CUDA (`cuda-cufft` FP64 R2C, puis `cuda-ntt` déterministe à 2 premiers 64 bits + CRT + CUB), pilotés par une CLI Go autonome (`fibgpu`) en exécution locale (`0 CU` par défaut) ou sur Google Colab (opt-in via WSL).

## Vue d'ensemble et positionnement

`FibGPU/` est le troisième sous-projet natif du monorepo [`agbruneau/Fibonacci`](../README.md). Son nom reste indépendant de l'hébergeur : les moteurs natifs tournent sur tout hôte Linux x86-64 / NVIDIA local ou distant, et Google Colab sert de cible d'orchestration opt-in dans le cadre des Compute Units (CU) d'un abonnement.

La conception repose sur quatre principes :

- **Séparation des trois complexités.** Le chemin par défaut mesure uniquement le calcul binaire exact en *O*(*M*(*B*)) (Fast Doubling de Takahashi à 2 carrés par bit). La conversion binaire vers base 10 (*O*(*M*(*B*) log *B*)) est exclue par défaut et réservée à `--export-dec` (`cpu-flint` via `<flint/radix.h>`). Chaque résultat est certifié en *O*(*B*) par un échange *commit-then-challenge* de `< 2 Ko`.
- **Zéro dépendance Go tierce.** Le module `github.com/agbruneau/Fibonacci/FibGPU` (`go 1.26`) s'appuie uniquement sur la bibliothèque standard Go ; les outils qualité et les archives natives sont épinglés avec leurs empreintes dans [`scripts/tools.env`](scripts/tools.env).
- **Isolation stricte du monorepo.** `FibGPU/` ne modifie aucun fichier de [`FibGo/`](../FibGo/) ni de [`FibPolyglotte/`](../FibPolyglotte/). Le recoupement externe utilise `../FibGo/fibcalc` et `../FibGo/internal/fibonacci/testdata/fibonacci_golden.json` en lecture seule uniquement.
- **Périmètre matériel.** Les TPU Colab restent hors du chemin critique (absence de `float64`/`int64` natifs et de premiers NTT 31 bits suffisants pour un unique *F*(*n*) en `batch = 1`).

## Architecture et moteurs

L'orchestrateur Go suit une architecture en couches verrouillée par [`internal/arch_test.go`](internal/arch_test.go) (**9 paquets, 9 arêtes d'import internes, 3 feuilles pures, zéro cycle**) et des invariants mécanisés dans [`internal/invariants_test.go`](internal/invariants_test.go).

| Composant | Rôle | Détails clés |
|---|---|---|
| [`cmd/fibgpu/`](cmd/fibgpu/) | Point d'entrée mince | Gestion des signaux OS (`SIGINT`/`SIGTERM`), délégation à `internal/cli`, `os.Exit`. |
| [`internal/cli/`](internal/cli/) | Façade CLI et rendu | Analyse manuelle des arguments, résolution `--engine auto`, mapping des codes `0/2/3/4/5`, sorties ASCII LF ou JSON (`schema_version = 1`). |
| [`internal/protocol/`](internal/protocol/) | Machine à états JSONL | Protocole *commit-then-challenge* (`< 2 Ko`, borne `2 048` octets/ligne), agnostique du transport. |
| [`internal/fibc/`](internal/fibc/) | Codec `"FIBC"` v1 | Feuille pure : lecture/écriture canonique petit-boutiste, SHA-256, détection/décompression `zstd` (RFC 8878). |
| [`internal/oracle/`](internal/oracle/) | Oracles indépendants | Feuille pure : `FastDoublingModPairUint64` (0 alloc), Binet par intervalles `big.Float` (320→4 096 bits), 36 `FORBIDDEN_PRIMES`, adaptateur `FibGo`. |
| [`internal/colab/`](internal/colab/) | Adaptateur Google Colab | Feuille pure : passerelle WSL `google-colab-cli --auth=adc`, `SessionGuard` (`sync.Once` + `context.WithoutCancel`), `doctor`, `deploy`, `export` streamé. |
| [`internal/bench/`](internal/bench/) | Banc en série | Exécution sur session chaude (`warmup`, `runs`), statistiques `min`/`median`/`p95`/`max`, suivi `cu_delta >= 0`. |
| [`engines/cpu-flint/`](engines/cpu-flint/) | Moteur CPU AVX2 (`fib_flint`) | C17 lié statiquement à FLINT 3.6.0 (`--enable-avx2`) + GMP 6.3.0 (`--enable-fat`) + MPFR 4.2.2 + `libzstd`. Utilise `flint_mpn_sqr` sur `mp_ptr` / `mp_size_t` 64 bits (zéro `fmpz_fib_ui`, `mpz_t` ni `fmpz_t`), politique de threads `k = 7`, garde pré-allocation RAM et `--export-dec` (`radix`). |
| [`engines/cuda/`](engines/cuda/) | Moteurs GPU CUDA (`fib_cuda`) | C++20 / CUDA 13.0 (*fatbinary* `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, `--cudart static`) : `cuda-cufft` (FP64 R2C `CUFFT_D2Z`/`CUFFT_Z2D`, découpage signé équilibré, `SignedCarryOp`, garde `maxROE < 0,40` et `perfRatio <= 8`) et `cuda-ntt` (2 premiers 64 bits `p₁ = 2⁶⁴ − 2³² + 1`, `p₂ = 2⁶⁴ − 2³⁴ + 1`, CRT `uint128`, `CarryOp` CUB, 2 tampons VRAM *in-place*, capacité déterministe `N = 2³¹` jusqu'à *n* ≤ 1,4847 × 10¹¹ et extension mixte `N = 3·2³⁰` jusqu'à *n* ≤ 2,227 × 10¹¹). |

### Organisation du dossier

```text
FibGPU/
├── README.md, PRD.md, PLAN.md, CONTEXT.md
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
./build/fibgpu verify --no-fibgo contracts/fib_94.fibc
```

Sous Windows PowerShell 5.1 :

```powershell
go build -trimpath -o build\fibgpu.exe ./cmd/fibgpu
.\build\fibgpu.exe --version
.\build\fibgpu.exe verify --no-fibgo contracts\fib_94.fibc
```

### Grammaire des sous-commandes

```text
usage: fibgpu run [OPTIONS] N
       fibgpu verify [OPTIONS] <file.fibc>
       fibgpu bench [OPTIONS] N [N...]
       fibgpu colab <status|usage|stop-all|doctor> [OPTIONS]
       fibgpu --help | -h
       fibgpu --version | -V
```

| Sous-commande | Usage principal | Options clés |
|---|---|---|
| `run` | Calcule *F*(*N*) via le moteur sélectionné et exécute la vérification *commit-then-challenge*. | `--target <local\|colab>`, `--engine <auto\|cpu-flint\|cuda-cufft\|cuda-ntt>`, `--accelerator <cpu\|T4\|L4\|A100\|G4\|H100>`, `--high-mem`, `--threads N`, `--allow-slow-fp64`, `--remote-build`, `--export-bin PATH`, `--zstd`, `--export-dec PATH`, `--fibgo-bin PATH`, `--no-fibgo`, `--timeout DURATION`, `--json`, `-q` |
| `verify` | Vérifie hors ligne un fichier `.fibc` ou `.fibc.zst` (en-tête canonique, SHA-256, 8 résidus modulaires, Binet `top18_digits`, `mod10e18` et recoupement `FibGo`). | `--parity` (parité SHA-256 complète contre `FibGo`, `N <= 10^8`), `--fibgo-bin PATH`, `--no-fibgo`, `--json`, `-q` |
| `bench` | Mesure en série sur session chaude (`warmup` + `runs`) et calcule `min`/`median`/`p95`/`max` + `cu_delta`. | Mêmes options de ciblage que `run` (sans `--export-*`), plus `--warmup N` (défaut `1`), `--runs N` (défaut `5`), `--out PATH` |
| `colab` | Diagnostique et administre l'environnement Google Colab en lecture seule ou nettoyage sécurisé. | `status`, `usage`, `doctor [--check-mcp]`, `stop-all [--yes]` (`--yes` obligatoire hors TTY), `--colab-config PATH`, `--json`, `-q` |

Exemples courants (une fois les moteurs natifs compilés ou l'environnement Colab configuré) :

```bash
# Calcul local certifié avec cpu-flint (0 CU)
./build/fibgpu run --target local --engine cpu-flint 1000000

# Vérification d'un vecteur doré avec parité SHA-256 contre FibGo (0 CU)
./build/fibgpu verify --parity --fibgo-bin ../FibGo/fibcalc contracts/fib_94.fibc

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
| `3` | Échec de vérification (format `"FIBC"` v1 ou `.zst` invalide, discordance modulaire/Binet/`FibGo`, échec `Cassini`/`doubling`, dépassement `maxROE`). |
| `4` | Erreur d'infrastructure ou de ressource (moteur ou `fibcalc` introuvable, garde RAM/VRAM, GPU FP64 lent sans `--allow-slow-fp64`, échec Colab/SSH/ADC). |
| `5` | Dépassement de `--timeout` ou annulation par signal (`SIGINT`/`SIGTERM`). |

## Format `"FIBC"` v1 et protocole *commit-then-challenge*

- **Format binaire `"FIBC"` v1** : en-tête canonique de 24 octets (`magic` `"FIBC"`, `version = 1` en `uint32_le`, `n` en `uint64_le`, `bitlen` en `uint64_le`), suivi de `L = ⌈bitlen / 64⌉` limbs `uint64_le` sans limb de poids fort nul (`L = 0` si et seulement si `n = 0`). Le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé ; l'option `--zstd` encapsule ce flux dans un cadre `libzstd` avec somme xxHash64 (RFC 8878, magie `28 B5 2F FD`).
- **Protocole JSONL (`< 2 Ko` total, borne `2 048` octets/ligne)** :
  1. Le worker calcule `(F(n), F(n − 1))` puis émet `COMMIT` (`sha256`, `bitlen`, `num_limbs`, `top18_digits`, `mod10e18`, `max_roe`) avant toute lecture sur `stdin`.
  2. L'orchestrateur tire 8 nombres premiers distincts dans `[2⁶², 2⁶³)` (hors des 36 `FORBIDDEN_PRIMES`) par échantillonnage par rejet (`crypto/rand`) et envoie `CHALLENGE`.
  3. Le worker réduit directement les mêmes tampons de limbs (non-tautologie) pour émettre `PROOF` (`fn_mod_p`, `fnm1_mod_p`, `cassini_ok`, `doubling_ok`).
  4. L'orchestrateur valide les 8 paires modulaires contre `FastDoublingModPairUint64`, `top18_digits` contre l'oracle Binet par intervalles et `mod10e18` contre `../FibGo/fibcalc` (sauf `--no-fibgo`).
- **Modèle de menace et atomicité** : le protocole détecte les fautes accidentelles (calcul, arrondi FP64, retenue, mémoire ou transport) avec probabilité de non-détection `P_miss ≤ 1,60 × 10⁻⁷²` à *n* = 10¹⁰ et `0` pour tout basculement d'un bit isolé. Aucun fichier `--export-bin` ni `--export-dec` n'est rendu visible avant validation complète de `PROOF` (écriture en fichier temporaire puis renommage atomique).

## Portes qualité

Toutes les portes locales et WSL consomment strictement **`0 CU`** et ne créent aucune VM Colab.

| Commande | Environnement | Coût CU | Contenu vérifié |
|---|---|---|---|
| `.\scripts\check.ps1` | Windows PowerShell 5.1 | `0 CU` | `go build`, 0 dépendance tierce, `go vet`, `go test -shuffle=on -count=1` (avec `-race` si CGO disponible), `arch_test.go`, `invariants_test.go`, 6 vecteurs dorés `contracts/fib_*.fibc`, `golangci-lint` (0 finding), couverture `>= 90,0 %`, `govulncheck`. |
| `make check` (`bash scripts/check.sh`) | Linux / WSL | `0 CU` | Même chaîne Go avec `-race` obligatoire et sonde `stderr` fermé (`2>&-`) sur le binaire compilé. |
| `make check-wsl` (`bash scripts/check-wsl.sh`) | WSL Ubuntu 24.04 | `0 CU` | `scripts/check.sh`, compilation statique `cpu-flint` + `test` + `test-mpn64`, parité SHA-256 contre `FibGo` (`0..10^7`), 26 cas de `fibonacci_golden.json`, build/tests `cuda` si `nvcc` présent, `fibgpu colab doctor` et contrôle d'isolation `../FibGo` / `../FibPolyglotte`. |
| `make check-colab-smoke` | WSL Ubuntu 24.04 (opt-in) | Opt-in faible | Pré-vol `colab doctor`, calcul certifié *F*(10⁶) sur Colab CPU via `SessionGuard`, vérification `0` session orpheline après arrêt et `cu_delta >= 0`. |

## État vérifié

Conformément à la discipline factuelle du projet (`IA-R1`–`IA-R3`, [`PLAN.md`](PLAN.md) `D12`), aucune estimation analytique de latence GPU ni taux communautaire CU/h n'est présentée ici comme mesure.

- **Orchestrateur Go (`fibgpu`) — vérifié (`0 CU`)** :
  - `scripts/check.ps1` sous Windows : **PASS** avec `-race`, couverture **`90,2 %`** (plancher `90,0 %`), `golangci-lint` **`0 issues`**, `govulncheck` **`0`** vulnérabilité.
  - Sous WSL (Go 1.27) : `go test -race` **PASS**, couverture **`91,4 %`**.
  - Sont couverts et vérifiés : CLI manuelle (`run`, `verify`, `bench`, `colab`), bijection 9 paquets / 9 arêtes (`internal/arch_test.go`), invariants du dépôt (`internal/invariants_test.go`), codec `"FIBC"` v1, protocole JSONL `< 2 Ko`, oracles modulaire / Binet / `FibGo`, 6 vecteurs dorés (`contracts/fib_{0,1,2,10,93,94}.fibc`), adaptateur Colab WSL, `SessionGuard` et `colab doctor --check-mcp`.
- **Moteurs natifs (`engines/cpu-flint`, `engines/cuda`) — code et harnais de tests prêts, en attente d'exécution sur cible** :
  - Les sources C17 (`cpu-flint` : `flint_mpn_*`, `radix`, `--decompress-zstd`, tests unitaires et 64 bits `test_mpn_64bit.c`) et C++20/CUDA (`cuda-cufft` FP64 R2C + `cuda-ntt` 2×64 bits + CRT + CUB + extension mixte `3·2³⁰`, suites hôte et GPU) sont implémentées dans le dépôt.
  - Leur compilation et leurs mesures effectives attendent le provisionnement des chaînes d'outils locales/WSL (`m4`, `libzstd-dev`, FLINT 3.6.0, CUDA 13.0 `nvcc`) ou l'exécution opt-in sur Google Colab ; les rapports d'audit mesurés des jalons `J0` à `J3` ne sont pas encore générés.

## Documentation

- [`PRD.md`](PRD.md) : spécification normative complète (exigences, algorithmes, contrat CLI, protocole `"FIBC"` v1 / JSONL, discipline `IA-R1`–`IA-R5`).
- [`PLAN.md`](PLAN.md) : plan d'exécution opérationnel par jalons (`J0`–`J3`), tickets (`T01`–`T12`), décisions `D1`–`D13` et registre de faits externes `EXT-01`–`EXT-06`.
- [`CONTEXT.md`](CONTEXT.md) : index minimal et glossaire du domaine (`"FIBC"` v1, `SessionGuard`, `maxROE`, `flint_mpn_*`, `SignedCarryOp`/`CarryOp`).
- [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) : décisions d'architecture initiales (`D1`–`D13`).
- [`docs/colab-antigravity-setup.md`](docs/colab-antigravity-setup.md) : configuration WSL `google-colab-cli`, clé `ed25519`, ADC 4 scopes, skill `colab-operator` et `colab-mcp` sous Windows.
- [`contracts/feature_map.md`](contracts/feature_map.md) : carte des parcours observables sur binaire compilé (`FM-01`–`FM-28`).
- [`.agents/skills/fibgpu-verify/SKILL.md`](.agents/skills/fibgpu-verify/SKILL.md) et [`.agents/skills/colab-operator/SKILL.md`](.agents/skills/colab-operator/SKILL.md) : skills Antigravity versionnés dans le sous-projet.

## Licence

`FibGPU` est distribué sous [licence Apache 2.0](../LICENSE), la licence du dépôt `agbruneau/Fibonacci`. Voir [`LICENSE`](../LICENSE) et [`NOTICE`](../NOTICE) à la racine.
