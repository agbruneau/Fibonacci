# Approche 3 — FibGPU (`FibGPU/`)

> **Dossier d'architecture globale (SAD)** · [SAD global](README.md) · [Approche 1 — FibCPU](approche-1-fibcpu.md) · [Approche 2 — FibPolyglotte](approche-2-fibpolyglotte.md) · **Approche 3 — FibGPU (ici)** · [Analyse comparative et décision](analyse-comparative-et-decision.md) · [Présentation HTML](presentation.html)

## 1. Rôle et philosophie architecturale

[`FibGPU/`](../../FibGPU/README.md) est le troisième sous-projet natif du monorepo [`agbruneau/Fibonacci`](../../README.md). Il prolonge l'exploration du calcul exact de *F*(*n*) au-delà du plafond bande passante/CPU local de [`FibCPU/`](../../FibCPU/README.md) (*n* ≥ 10⁸ jusqu'à *n* ≤ 2,227 × 10¹¹) en combinant un moteur CPU AVX2 multithreadé (`cpu-flint`) et deux moteurs GPU CUDA (`cuda-cufft` et `cuda-ntt`), orchestrés par une CLI Go autonome (`fibgpu`) en exécution locale (`0 CU` par défaut) ou sur Google Colab (opt-in via WSL).

Sa conception repose sur cinq principes verrouillés dans [`ADR-0001`](../../FibGPU/docs/adr/0001-architecture.md) (`D1`–`D13`, statut *Proposed*) :

1. **Séparation des trois complexités** : le chemin nominal mesure uniquement le calcul binaire exact en *O*(*M*(*B*)) par *Fast Doubling* de Takahashi (2 carrés par bit). La conversion décimale en *O*(*M*(*B*) log *B*) (15×–35× plus coûteuse) est exclue par défaut et réservée à `--export-dec` (`cpu-flint`). Chaque résultat est certifié en *O*(*B*) par un protocole *commit-then-challenge* de `< 2 Ko`.
2. **Orchestrateur Go zéro dépendance tierce** : le module `github.com/agbruneau/Fibonacci/FibGPU` ([`go.mod`](../../FibGPU/go.mod), `go 1.26`, sans `go.sum`, `toolchain` ni `tool`) repose uniquement sur la bibliothèque standard Go ; les outils qualité et archives natives sont épinglés par version et empreinte SHA-256 dans [`scripts/tools.env`](../../FibGPU/scripts/tools.env).
3. **Isolation stricte du monorepo** : `FibGPU/` ne modifie aucun fichier de `FibCPU/` ni de `FibPolyglotte/`. Le recoupement externe consomme uniquement `../FibCPU/fibcalc` et `../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json` en lecture seule.
4. **Exclusion des TPU Colab du chemin critique** : les TPU (`v5e-1`/`v6e-1`) sont écartés (`ADR-0001` `D12`) faute de `float64`/`int64` natifs et de premiers NTT 31 bits suffisants pour un unique *F*(*n*) en `batch = 1`.
5. **Invariants mécanisés (`IA-R1`–`IA-R5`)** : plutôt que des règles en prose, la conformité du graphe d'imports, de l'encodage, de PowerShell 5.1, des contrats sur binaire compilé et des symboles C est vérifiée par des tests déterministes exécutés à chaque porte qualité.

---

## 2. Architecture globale et frontières

L'orchestrateur Go suit une architecture en couches strictement verrouillée en bijection par [`internal/arch_test.go`](../../FibGPU/internal/arch_test.go) : **9 paquets, 9 arêtes d'import internes, 3 feuilles pures, 2 paquets `*_test.go`-only et zéro cycle**.

```mermaid
flowchart TD
    subgraph GO["Orchestrateur Go (stdlib uniquement, 9 paquets / 9 arêtes)"]
        MAIN["cmd/fibgpu (main.go, signaux OS)"]
        CLI["internal/cli (parse, rendu, exit 0/2/3/4/5)"]
        BENCH["internal/bench (session chaude, stats, CU)"]
        PROTO["internal/protocol (machine JSONL < 2 Ko)"]
        FIBC["internal/fibc (feuille pure : FIBC v1, SHA-256, zstd)"]
        ORACLE["internal/oracle (feuille pure : mod 64b, Binet, FibCPU)"]
        COLAB["internal/colab (feuille pure : WSL CLI, SessionGuard, SSH)"]
    end

    subgraph NATIVE["Workers natifs (stdin/stdout JSONL)"]
        CPU["engines/cpu-flint (fib_flint : C17, FLINT 3.6.0 AVX2)"]
        CUDA["engines/cuda (fib_cuda : C++20/CUDA 13.0, cuFFT + NTT)"]
    end

    EXT["FibCPU/fibcalc (oracle local lecture seule)"]

    MAIN --> CLI
    CLI --> BENCH
    CLI --> COLAB
    CLI --> FIBC
    CLI --> ORACLE
    CLI --> PROTO
    BENCH --> COLAB
    BENCH --> PROTO
    PROTO --> ORACLE

    PROTO -. "JSONL local ou SSH non-PTY" .-> CPU
    PROTO -. "JSONL local ou SSH non-PTY" .-> CUDA
    ORACLE -. "flag -last-digits 18 / -algo fast" .-> EXT
```

### Rôle des paquets Go

| Paquet | Rôle et frontières vérifiées | Source |
|---|---|---|
| `cmd/fibgpu` | Point d'entrée mince (23 lignes) : capture `os.Interrupt`/`SIGTERM` via `signal.NotifyContext`, délègue à `cli.Run`, termine par `os.Exit`. | [`cmd/fibgpu/main.go`](../../FibGPU/cmd/fibgpu/main.go) |
| `internal/cli` | Analyseur manuel des 4 sous-commandes (`run`, `verify`, `bench`, `colab`), résolution centralisée `--engine auto`, validations statiques sur moteur effectif, mapping unique des erreurs sentinelles vers `{0, 2, 3, 4, 5}`, rendu ASCII LF ou JSON (`schema_version = 1`). | [`internal/cli/parse.go`](../../FibGPU/internal/cli/parse.go), [`exitcodes.go`](../../FibGPU/internal/cli/exitcodes.go) |
| `internal/protocol` | Machine à états `COMMIT → CHALLENGE → PROOF` agnostique du transport (`io.Reader`/`io.WriteCloser`). `protocol.Config` n'expose aucun type `oracle.*` afin d'empêcher `internal/bench` d'importer `internal/oracle`. | [`internal/protocol/messages.go`](../../FibGPU/internal/protocol/messages.go), [`session.go`](../../FibGPU/internal/protocol/session.go) |
| `internal/bench` | Campagnes sérielles sur session locale ou Colab chaude (`--warmup 1`, `--runs 5` par défaut), statistiques `min`, `median` (moyenne des 2 centraux si *R* pair), `p95` (*nearest-rank* `sorted[ceil(0.95*R)-1]`), `max`, et suivi `cu_delta >= 0`. | [`internal/bench/runner.go`](../../FibGPU/internal/bench/runner.go), [`stats.go`](../../FibGPU/internal/bench/stats.go) |
| `internal/fibc` | Feuille pure : encodage/décodage `"FIBC"` v1 en streaming (blocs de 4 096 limbs), SHA-256, détection de la magie RFC 8878 (`28 B5 2F FD`) et seam `ZstdDecompressor`. | [`internal/fibc/format.go`](../../FibGPU/internal/fibc/format.go), [`zstd.go`](../../FibGPU/internal/fibc/zstd.go) |
| `internal/oracle` | Feuille pure : `FastDoublingModPairUint64` (0 allocation), `bigFloatLn`/`bigFloatExp` par intervalles dirigés (`320 → 640 → 1 280 → 2 560 → 4 096` bits), 36 `ForbiddenPrimes`, adaptateur `FibCPUAdapter`. | [`internal/oracle/mod.go`](../../FibGPU/internal/oracle/mod.go), [`binet.go`](../../FibGPU/internal/oracle/binet.go), [`primes.go`](../../FibGPU/internal/oracle/primes.go), [`fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go) |
| `internal/colab` | Feuille pure : passerelle WSL `google-colab-cli --auth=adc`, `SessionGuard`, `doctor` (6 contrôles + `--check-mcp`), déploiement atomique SHA-256 (`EnsureBinaryDeployed`), `--remote-build` et streaming d'export non-PTY. N'importe jamais `internal/protocol`. | [`internal/colab/guard.go`](../../FibGPU/internal/colab/guard.go), [`deploy.go`](../../FibGPU/internal/colab/deploy.go), [`export.go`](../../FibGPU/internal/colab/export.go), [`doctor.go`](../../FibGPU/internal/colab/doctor.go) |
| `internal` *(tests seuls)* | Bijection du DAG d'imports (`TestArchitectureLayering`) et 9 sous-suites d'invariants du dépôt (`TestRepoInvariants`). | [`internal/arch_test.go`](../../FibGPU/internal/arch_test.go), [`invariants_test.go`](../../FibGPU/internal/invariants_test.go) |
| `contracts` *(tests seuls)* | Harnais CLI sur binaire compilé (`FIBGPU_BIN`, jamais `go run`), 6 vecteurs dorés `.fibc` + `vectors.json` et carte `FM-01`–`FM-28`. | [`contracts/feature_map.md`](../../FibGPU/contracts/feature_map.md), [`vectors.json`](../../FibGPU/contracts/vectors.json) |

### Invariants mécanisés (`internal/invariants_test.go`)

`TestRepoInvariants` vérifie 9 règles exécutables (plus leurs tests négatifs dans `TestInvariantCheckersRejectViolations`) :
- `EncodingAndLF` : UTF-8 valide sans BOM et fins de ligne LF pures sur tout fichier texte.
- `PowerShell51Rules` : scripts `.ps1` en ASCII 7 bits pur, sans `&&`, `||`, `Set-Content -Encoding UTF8` ni `$IsWindows`.
- `ZeroThirdPartyDeps` : `go.mod` limité à `module` et `go 1.26` (aucun `require`/`replace`/`toolchain`/`tool`), absence de `go.sum`.
- `NoGoRunInContracts` : inspection AST interdisant tout appel ou littéral `go run` dans `contracts/`.
- `NoUnjustifiedNolint` : tout `//nolint` ou `nosec` exige une justification explicite ; les commentaires d'excuse sont bannis.
- `SkillsHygiene` : présence et frontmatter YAML (octet 0 `---`) des skills `fibgpu-verify` et `colab-operator`, absence de `Fibonacci/.agents/skills.json`.
- `MonorepoIsolation` : `git status --porcelain -- ../FibCPU ../FibPolyglotte` strictement vide.
- `GoldenVectorsAligned` : exactement 6 fichiers `contracts/fib_{0,1,2,10,93,94}.fibc` concordant en taille et SHA-256 avec `contracts/vectors.json`.
- `NoLegacyFlintTypes` : rejet mécanique de `fmpz_fib_ui`, `mpz_t` et `fmpz_t` dans `engines/cpu-flint/src/`.

---

## 3. Moteurs de calcul natifs

Les trois moteurs implémentent le *Fast Doubling* de Takahashi à **2 carrés par bit** sur la paire $(a, c) = (F(k), F(k-1))$ :
- $S_a = a^2$, $S_c = c^2$ ;
- $F(2k - 1) = S_a + S_c$ ;
- $F(2k + 1) = 4 S_a - S_c + 2(-1)^k$ ;
- $F(2k) = F(2k + 1) - F(2k - 1)$.

Dans l'état courant du code ([`internal/cli/parse.go`](../../FibGPU/internal/cli/parse.go)), `--engine auto` résout vers `cpu-flint` sur `--target local` ou `--accelerator cpu`, et vers `cuda-ntt` sur tout accélérateur GPU (`T4`, `L4`, `A100`, `G4`, `H100`).

### 3.1 `cpu-flint` — Moteur CPU AVX2 multithreadé (`build/fib_flint`)

- **Chaîne de compilation** : C17 (`-std=c17 -O3 -march=haswell -mavx2 -mfma -Wall -Wextra -Werror`) lié statiquement (`-fPIC`) à GMP 6.3.0 (`--enable-fat --enable-static --disable-shared --with-pic`), MPFR 4.2.2 et FLINT 3.6.0 (`--enable-avx2 --disable-assert`), plus `-lzstd -lpthread -lm`. `check-static` dans [`engines/cpu-flint/Makefile`](../../FibGPU/engines/cpu-flint/Makefile) et [`scripts/build-flint-wsl.sh`](../../FibGPU/scripts/build-flint-wsl.sh) vérifie par `ldd` l'absence de lien dynamique vers `libflint`/`libgmp`/`libmpfr` et par `nm` l'absence des symboles interdits (`fmpz_fib_ui`, `mpz_fib_ui`, `fmpz_init`, `mpz_init`).
- **Contournement des plafonds natifs** : [`engines/cpu-flint/src/fib_flint.c`](../../FibGPU/engines/cpu-flint/src/fib_flint.c) opère directement sur des tampons `mp_ptr` (`uint64_t *`) indexés par `mp_size_t` 64 bits (`_Static_assert(sizeof(mp_size_t) == 8)`) via `flint_mpn_sqr` (et `flint_mpn_mul` en repli exact `top18`). Ce choix évite `fmpz_fib_ui` (mono-thread dès *n* ≥ 184) et le plafond 32 bits `mpz_t._mp_size` ($n_{\max} = 1{,}9797 \times 10^{11}$).
- **Amorçage et auto-contrôle** : table directe pour *n* ≤ 93, doublement `uint64_t` tant que l'indice reste ≤ 92, puis boucle `flint_mpn_sqr`. Sur le dernier bit (`i == 0`), le moteur mémorise $(a, c) \bmod (2^{61} - 1)$ et vérifie l'identité de doublement sur les limbs finaux (`doubling_ok`).
- **Parallélisme et garde RAM** : `--threads 0` choisit la plus grande puissance de 2 $\le \min(\text{nproc}, 8)$ (`flint_set_num_threads`), mais bascule automatiquement à `T = 7` lorsque la demi-taille finale est dans `(144 789 875, 613 493 872]` limbs si `MemAvailable` couvre le facteur réduit `10,5 × 7/8` et non `10,5`. Avant toute allocation, `fib_check_ram_guard` exige $V_{\text{ram}} \le 0{,}90 \times \text{MemAvailable}$ (sinon code `4`).
- **Fonctions auxiliaires** : `--export-dec` convertit les limbs `mpn` via `<flint/radix.h>` (`radix_init(rad, 10, 19)`) ; `--decompress-zstd` décompresse `stdin → stdout` via `libzstd` avec vérification xxHash64 (code `3` si corrompu ou tronqué).

### 3.2 `cuda-cufft` — Moteur GPU FP64 R2C (`build/fib_cuda --mode cufft`)

- **Compilation fatbinary** : C++20 / CUDA 13.0 (`--cudart static`, `-lcufft -lzstd`) compilé en *fatbinary* `sm_75;sm_80;sm_89;sm_90;sm_120` + PTX `compute_90` ([`engines/cuda/Makefile`](../../FibGPU/engines/cuda/Makefile)), ou `-arch=native` via la cible `remote-build` (`--remote-build`).
- **Amorçage hôte puis exécution 100 % VRAM** : [`engines/cuda/src/takahashi.cu`](../../FibGPU/engines/cuda/src/takahashi.cu) exécute les petits pas sur CPU (table *n* ≤ 93, `uint64_t`, puis Karatsuba seuil 32 limbs) jusqu'à `100 000` bits (`kHostWarmupBitLimit`), avant un unique transfert H2D et une boucle Takahashi entièrement en VRAM suivie d'un unique D2H.
- **Transformée FP64 et découpage signé** : [`engines/cuda/src/cufft_fp64.cu`](../../FibGPU/engines/cuda/src/cufft_fp64.cu) utilise `CUFFT_D2Z` / `CUFFT_Z2D` avec un découpage signé équilibré dans $[-2^{b-1}+1, 2^{b-1}]$ régi par la table normative `b(N_fft)` dans [`carry_cub.cuh`](../../FibGPU/engines/cuda/include/carry_cub.cuh) : `18` bits ($N_{\text{fft}} \le 2^{18}$), `17` ($\le 2^{22}$), `16` ($\le 2^{26}$), `15` ($\le 2^{29}$), `14` ($\le 2^{30}$), `13` ($> 2^{30}$).
- **Résolution de retenues signées (`SignedCarryOp`)** : après arrondi `llrint`, une décomposition sur 6 tranches et 6 mots de garde (`N_ext = N_fft + 6`) résout les retenues/emprunts $\{-1, 0, +1\}$ en un passage `cub::DeviceScan::ExclusiveScan` à l'aide de l'opérateur associatif **non commutatif** `SignedCarryOp` (encodage 6 bits, élément neutre `INIT_SIGNED = 0x24`).
- **Gardes FP64, `maxROE` et VRAM** :
  - *Ratio FP64* : `cudaDevAttrSingleToDoublePrecisionPerfRatio` doit satisfaire `perfRatio <= 8` (sauf `--allow-slow-fp64`, sinon rejet pré-vol CLI code `2` sur `T4|L4|G4` et code `4` côté worker).
  - *Erreur d'arrondi (`maxROE`)* : critère `isfinite(maxROE) && isfinite(maxAbsVal) && maxROE < 0,40 && maxAbsVal < 2^52`. Toute valeur non finie déclenche un rejet immédiat en code `3` ; une valeur finie hors borne réduit $b \leftarrow b - 1$ jusqu'à `b_min = 10` (`MAX_ROE_RETRIES = 3`).
  - *Budget VRAM* : allocation bornée par $\min(92\% \text{ libre}, \text{libre} - 1\text{ GiB})$, sinon sortie propre en code `4`.

### 3.3 `cuda-ntt` — Moteur GPU déterministe 2×64 bits + CRT + CUB (`build/fib_cuda --mode ntt`)

- **Arithmétique exacte à 2 premiers 64 bits** ([`engines/cuda/include/primes_ntt.cuh`](../../FibGPU/engines/cuda/include/primes_ntt.cuh), [`src/ntt_2p64.cu`](../../FibGPU/engines/cuda/src/ntt_2p64.cu)) :
  - $p_1 = 2^{64} - 2^{32} + 1 = 18\,446\,744\,069\,414\,584\,321$ (Goldilocks, $g_1 = 7$, réduction PTX rapide via $2^{64} \equiv 2^{32}-1$ et $2^{96} \equiv -1 \pmod{p_1}$).
  - $p_2 = 2^{64} - 2^{34} + 1 = 18\,446\,744\,056\,529\,682\,433$ ($g_2 = 10$, repli PTX exact en 3 passes avec $\varepsilon_2 = 2^{34} - 1$).
  - Les limbs 64 bits sont dépaquetés en mots de **48 bits** (`NTT_WORD_BITS = 48`, périodicité exacte 4 mots ↔ 3 limbs / 192 bits). Toutes les constantes, racines d'ordre $2^{31}$, $2^{32}$, $2^{34}$, racines cubiques $\omega_{1,3}/\omega_{2,3}$, inverses CRT et bornes acycliques sont vérifiés à la compilation par `static_assert`.
- **NTT 4-step *in-place* et empreinte mémoire minimale** : la transformée factorise $N = N_1 \cdot N_2$ ($N_1 \mid N_2$) et travaille *in-place* sur 2 tampons VRAM (`d_ntt1`, `d_ntt2`, soit $16 \cdot N$ octets) avec une table de *twiddles* en $O(\sqrt{N})$ (`< 2 MiB` à $N = 2^{31}$). L'extension mixte radix-3 ($N = 3 \cdot 2^k$, $N_1 = 2^{\lfloor k/2 \rfloor}$, $N_2 = 3 \cdot 2^{\lceil k/2 \rceil}$) évite le doublement brutal de taille VRAM entre puissances de 2.
- **CRT `uint128`, `CarryOp` tuilé et Takahashi sur GPU** ([`engines/cuda/src/crt_carry.cu`](../../FibGPU/engines/cuda/src/crt_carry.cu)) : reconstruction CRT en 3 tranches $(c_0, c_1, c_2)$ sans débordement, puis résolution des retenues 48 bits en 3 phases (résumé par tuile `B_tile = 256` + halo inter-tuiles → `cub::DeviceScan::ExclusiveScan` sur `CarryOp` non commutatif `(G, P)`, neutre `0x01` → application locale par tuile), suivie du repaquetage 48→64 bits et des combinaisons linéaires Takahashi $\pm 2$ directement en VRAM.
- **Capacité et streaming hôte borné** :
  - Capacité puissances de 2 ($N = 2^{31}$) : jusqu'à $n \le 1{,}4847 \times 10^{11}$.
  - Extension mixte radix-3 ($N = 3 \cdot 2^{30}$) : jusqu'à $n \le 2{,}227 \times 10^{11}$ (`V_alloc ≈ 80,76 Go` = `75,21 GiB`, accepté sur `G4` 96 Go et refusé en code `4` sur GPU 80 Go ; borne de recherche `222 790 000 000` dans `ntt_max_supported_n_for_vram`).
  - En fin de calcul, le mode streamé (`run_takahashi_ntt_streaming`) calcule SHA-256, `mod10e18`, `top18_digits`, les 16 résidus de `PROOF` et l'export `.fibc(.zst)` avec un tampon hôte fixe de **16 MiB** (`NTT_HOST_STAGE_BYTES`, vérifié `<= 64 MiB` par `static_assert` dans [`include/fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp)).

| Moteur | Cible & précision | Algorithme de multiplication | Résolution des retenues | Plafond théorique / garde |
|---|---|---|---|---|
| `cpu-flint` | CPU x86-64 AVX2 (`mp_ptr` 64 bits) | `flint_mpn_sqr` (FLINT 3.6.0, multithread `T <= 8`) | Native GMP/FLINT `mpn` | $V_{\text{ram}} \le 0{,}90 \cdot \text{MemAvailable}$ (pas de mur 32 bits `mpz_t`) |
| `cuda-cufft` | GPU NVIDIA FP64 (`perfRatio <= 8`) | `CUFFT_D2Z` / `CUFFT_Z2D` + découpage signé $b \in [10, 18]$ | `SignedCarryOp` 6 bits + CUB (`N_ext = N_fft + 6`) | `maxROE < 0,40`, `maxAbsVal < 2^52`, VRAM $\min(92\%, \text{libre} - 1\text{ GiB})$ |
| `cuda-ntt` | Tout GPU NVIDIA `sm_75..sm_120` (int64 exact) | NTT 4-step 2 premiers 64 bits + radix-3 + CRT `uint128` | `CarryOp` `(G, P)` tuilé `B_tile = 256` + CUB | $N \le 3 \cdot 2^{30}$ ($n \le 2{,}227 \times 10^{11}$, `~80,76 Go` VRAM sur `G4` 96 Go) |

---

## 4. Format `"FIBC"` v1, protocole et vérification

### Format binaire canonique `"FIBC"` v1

Spécifié et validé dans [`internal/fibc/format.go`](../../FibGPU/internal/fibc/format.go) ainsi que dans [`engines/cpu-flint/src/fibc_io.c`](../../FibGPU/engines/cpu-flint/src/fibc_io.c) et [`engines/cuda/include/fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp) :

- **En-tête fixe de 24 octets (petit-boutiste)** :
  - octets `0..3` : magie ASCII `"FIBC"` ;
  - octets `4..7` : `version = 1` (`uint32_le`) ;
  - octets `8..15` : `n` (`uint64_le`) ;
  - octets `16..23` : `bitlen` (`uint64_le`).
- **Charge utile canonique** : $L = \lceil \text{bitlen}/64 \rceil$ limbs `uint64_le` (`L = 0` si et seulement si `n = 0` et `bitlen = 0`), taille totale exacte $24 + 8L$ octets, aucun limb de poids fort nul et aucun octet parasite après le dernier limb.
- **Empreinte et compression optionnelle** : le SHA-256 porte toujours sur le flux `"FIBC"` v1 décompressé. L'option `--zstd` encapsule ce flux dans un cadre `libzstd` (magie RFC 8878 `28 B5 2F FD`) avec somme xxHash64 (`ZSTD_c_checksumFlag = 1`). Pour conserver zéro dépendance Go, [`internal/fibc/zstd.go`](../../FibGPU/internal/fibc/zstd.go) délègue la décompression à `zstd -dc`, avec repli sur `build/fib_flint --decompress-zstd` **uniquement sur `exec.ErrNotFound`** (code `4` si absent ; code `3` sur flux tronqué ou somme xxHash64 invalide).

### Protocole JSONL *commit-then-challenge* (`< 2 Ko`)

Le protocole ([`internal/protocol/messages.go`](../../FibGPU/internal/protocol/messages.go), [`session.go`](../../FibGPU/internal/protocol/session.go)) échange exactement trois lignes JSONL bornées chacune à **`2 048` octets** (`\n` compris), avec validation stricte de présence de tous les champs requis et `DisallowUnknownFields()` :

1. **`COMMIT` (worker → orchestrateur, avant toute lecture `stdin`)** : `engine`, `n`, `bitlen`, `num_limbs`, `sha256`, `top18_digits`, `mod10e18`, `compute_ms`, `max_roe` (numérique `< 0,40` pour `cuda-cufft`, `null` pour `cpu-flint` et `cuda-ntt`). L'orchestrateur prévalide immédiatement `bitlen`, `num_limbs`, `top18_digits`, `mod10e18` et l'oracle `FibCPU`.
2. **`CHALLENGE` (orchestrateur → worker)** : 8 nombres premiers distincts tirés uniformément par **échantillonnage par rejet** (`crypto/rand` + `big.Int.ProbablyPrime(0)`) dans $[2^{62}, 2^{63})$, à l'exclusion des 36 `ForbiddenPrimes` (les 2 premiers CUDA NTT $p_1, p_2$, le premier d'auto-contrôle $2^{61}-1$, et 33 premiers FLINT `fft_small` $< 2^{50}$). Le worker vérifie la primalité des 8 défis par Miller–Rabin 64 bits déterministe (7 bases de Sinclair 2011) et rejette tout défi invalide en code `2`.
3. **`PROOF` (worker → orchestrateur)** : 16 résidus `(fn_mod_p, fnm1_mod_p)` encodés en chaînes décimales ASCII (`^[0-9]+$`), `cassini_ok` ($F(n+1)F(n-1) - F(n)^2 \equiv (-1)^n \pmod{p_i}$), `doubling_ok` (dernier pas de doublement mod $2^{61}-1$) et `verify_ms`.

### Non-tautologie, oracles indépendants et pont `FibCPU`

- **Non-tautologie et modèle de menace** : côté worker, `sha256`, `top18_digits`, `mod10e18` et les 16 résidus de `PROOF` réduisent directement les mêmes tampons de limbs calculés (sans récurrence modulaire séparée). Ce protocole détecte les fautes accidentelles (calcul, arrondi FP64, retenue, mémoire ou transport) avec probabilité de non-détection $P_{\text{miss}} \le 1{,}60 \times 10^{-72}$ à $n = 10^{10}$ et `0` pour tout basculement d'un bit isolé (`CONTEXT.md`, `ADR-0001` `D6`). Il ne vise pas un worker malveillant ; le contrôle indépendant d'un fichier exporté passe par `fibgpu verify`.
- **Oracles côté orchestrateur Go** :
  - `FastDoublingModPairUint64` (0 allocation, `math/bits`) pour les 8 paires modulaires et `mod10e18` ;
  - Binet par intervalles `big.Float` (`bigFloatLn`/`bigFloatExp`, escalier `320 → 640 → 1 280 → 2 560 → 4 096` bits, exact en entiers pour `n < 100`) pour `bitlen` et `top18_digits` ;
  - **Pont oracle `FibCPU`** ([`internal/oracle/fibcpu.go`](../../FibGPU/internal/oracle/fibcpu.go)) : résout localement `../FibCPU/fibcalc(.exe)` (ou `--fibcpu-bin PATH`, désactivable par `--no-fibcpu`) et l'invoque uniquement par drapeaux nommés : `-n <N> -last-digits 18 -q -machine` pour le recoupement systématique `mod10e18`, et `-n <N> -algo fast -q -machine` pour `verify --parity` (parité SHA-256 complète, plafonnée à $N \le 10^8$).
- **Atomicité des exports** : le worker n'écrit `--export-bin`/`--export-dec` qu'après émission et `fflush` de `PROOF`. L'orchestrateur valide intégralement `PROOF` avant de renommer atomiquement le fichier temporaire (en local) ou de rapatrier par streaming SSH brut `cat <tmp> </dev/null` suivi d'un `rm -f` distant sous `context.WithoutCancel` (en Colab).
- **Vecteurs de contrat** : 6 fichiers dorés dans [`contracts/vectors.json`](../../FibGPU/contracts/vectors.json) (`fib_0`, `fib_1`, `fib_2`, `fib_10`, `fib_93` à 64 bits / 1 limb, `fib_94` à 65 bits / 2 limbs) et 26 cas de référence lus dans [`FibCPU/internal/fibonacci/testdata/fibonacci_golden.json`](../../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json) lors de `check-wsl.sh`.

---

## 5. Topologie d'exécution et portes qualité

### Local (`0 CU`) vs Google Colab (opt-in)

- **Mode local par défaut (`--target local`, `0 CU`)** : l'orchestrateur Go fonctionne sur Windows 11 (PowerShell 5.1), Linux et WSL Ubuntu 24.04 ; les moteurs natifs `build/fib_flint` et `build/fib_cuda` s'exécutent sur tout hôte Linux x86-64 / NVIDIA.
- **Mode Google Colab (`--target colab`, opt-in)** : l'orchestrateur passe par WSL Ubuntu 24.04 et `google-colab-cli` (`0.8.1`) avec `--auth=adc` placé avant la sous-commande (4 scopes exacts : `openid`, `cloud-platform`, `userinfo.email`, `colaboratory`, afin d'éviter le blocage D-Bus/keyring de `oauth2`) et une clé SSH `ed25519` obligatoire (`X-Colab-Ssh-Pubkey` rejette `ssh-rsa` en HTTP 400).
- **Protection contre les fuites de Compute Units (`SessionGuard`)** : armé **avant** `colab --auth=adc new -s <name>` (sauf session réutilisée `--session NAME` ou `--keep`), protégé par `sync.Once`, il exécute `colab --auth=adc stop -s <name>` sous `context.WithTimeout(context.WithoutCancel(ctx), 30s)` même après `SIGINT`/`SIGTERM` ou `--timeout` (défaut `15m`). `colab stop-all` exige `--yes` hors TTY (code `2` sinon) et libère explicitement les sessions orphelines `[?]`. Les plafonds budgétaires définis par jalon (`ADR-0001` `D12`) sont `0,50 / 5,00 / 12,00 / 7,50 CU` (alerte à `25,00 CU`, arrêt dur à `30,00 CU`).
- **Intégration interactive Antigravity (`colab-mcp`)** : documentée dans [`docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md), exécutée côté Windows natif (`uvx git+https://github.com/googlecolab/colab-mcp`, `ws://localhost`) et auditée sans fuite de secrets par `fibgpu colab doctor --check-mcp` (7e contrôle en plus des 6 contrôles WSL `wsl`, `colab_cli`, `ssh_key`, `adc_scopes`, `sessions_usage`, `wsl_build_tools`).

### Codes de sortie contractuels et portes qualité

La CLI distingue cinq codes de sortie stables (`0` succès, `2` erreur d'usage ou combinaison interdite à `0 CU` avec `stdout` vide, `3` échec de vérification/format/`maxROE`/`Cassini`/`doubling`, `4` infrastructure/moteur/RAM/VRAM/Colab, `5` timeout ou signal OS). Toutes les vérifications de contrat exécutent le binaire compilé (`build/fibgpu` ou `build\fibgpu.exe`), jamais `go run`.

| Porte qualité | Environnement | Coût CU | Étapes vérifiées |
|---|---|---|---|
| [`scripts/check.ps1`](../../FibGPU/scripts/check.ps1) | Windows PowerShell 5.1 | `0 CU` | `go build`, `go list -m all` (1 seul module), compilation `build\fibgpu.exe`, `go vet`, `go test -shuffle=on -count=1` (`-race` si CGO+gcc/clang), `arch_test` + `invariants_test`, 6 vecteurs `contracts/fib_*.fibc`, `golangci-lint@v2.15.0` (21 linters dans [`.golangci.yml`](../../FibGPU/.golangci.yml)), couverture `>= 90,0 %` (`InvariantCulture`), `govulncheck@v1.7.0`. |
| [`scripts/check.sh`](../../FibGPU/scripts/check.sh) (`make check`) | Linux / WSL | `0 CU` | Même chaîne Go avec `-race` obligatoire et sonde descripteur `stderr` fermé (`./build/fibgpu --version 2>&-`, zéro CR). |
| [`scripts/check-wsl.sh`](../../FibGPU/scripts/check-wsl.sh) (`make check-wsl`) | WSL Ubuntu 24.04 | `0 CU` | `check.sh`, compilation statique `cpu-flint` + `test` + `test-mpn64`, parité SHA-256 contre `FibCPU` (`0, 1, 2, 93, 94, 1000, 10^6, 10^7`), `--zstd` + `--export-dec` sur `1000`, 26 cas `fibonacci_golden.json`, build/tests `cuda` si `nvcc` présent (hôte + GPU si `nvidia-smi` répond), `fibgpu colab doctor`, contrôle d'isolation `../FibCPU` / `../FibPolyglotte`. |
| [`scripts/check-colab-smoke.sh`](../../FibGPU/scripts/check-colab-smoke.sh) (`make check-colab-smoke`) | WSL Ubuntu 24.04 (opt-in) | `~0,002–0,005 CU` | Pré-vol `colab doctor --json`, calcul certifié *F*(10⁶) sur Colab CPU (`bitlen = 694 241`, `num_limbs = 10 848`, `top18_digits = 195328212870775773`) recoupé avec `FibCPU`, assertion `sessions_after == sessions_before` (`0` orphelin `[?]`) et `cu_delta >= 0`. |

---

## 6. Mesures vérifiées dans le dépôt

Conformément à la discipline factuelle du sous-projet (`ADR-0001` `D12`, `IA-R1`–`IA-R3`), seules les vérifications effectivement observées et consignées dans le dépôt sont rapportées ci-dessous ; aucune estimation analytique de latence GPU ni grille communautaire CU/h n'est présentée comme mesure.

| Domaine | Résultat vérifié | Environnement / cadre | Source interne |
|---|---|---|---|
| Porte qualité Go Windows | **PASS** (`-race`, `golangci-lint` : `0 issues`, `govulncheck` : `0` vulnérabilité, 6 vecteurs dorés, bijection 9 paquets / 9 arêtes, 9 invariants) | Windows 11 / PowerShell 5.1 (`0 CU`) | [`FibGPU/README.md`](../../FibGPU/README.md) |
| Couverture Go Windows | **`90,2 %`** (statements, plancher `90,0 %`) | Windows 11 (`go tool cover -func coverage.out`, artefact local non versionné) | [`FibGPU/README.md`](../../FibGPU/README.md) |
| Suite Go WSL | `go test -race` **PASS**, couverture **`91,4 %`** | WSL Ubuntu 24.04, Go 1.27 (`0 CU`) | [`FibGPU/README.md`](../../FibGPU/README.md) |
| Reconfirmations outillage Colab (`EXT-02` / `EXT-03`) | `google-colab-cli 0.8.1` vérifié ; `colab-mcp v1.0.1` (`Python >= 3.13`, `UI_CONNECTION_TIMEOUT = 60.0 s`, verrou `asyncio.Lock` → `1013 Server is busy`) ; écart `sync_sessions()` sans ADC gardé dans `internal/colab/errors.go` | WSL / inspection source (`T03`, `0 CU`) | [`FibGPU/docs/colab-antigravity-setup.md`](../../FibGPU/docs/colab-antigravity-setup.md) |
| Vérifications statiques / tests hôte natifs | Sources complètes présentes (`cpu-flint`, `cuda-cufft`, `cuda-ntt`, extension `3·2^30`, tests unitaires C/C++/CUDA et `static_assert` sur `primes_ntt.cuh` / `fibc.hpp`) | Code prêt dans le dépôt | [`engines/cpu-flint/Makefile`](../../FibGPU/engines/cpu-flint/Makefile), [`engines/cuda/Makefile`](../../FibGPU/engines/cuda/Makefile) |
| Benchmarks CPU/GPU et campagnes Colab (`J0`–`J3`) | **Non encore générés** (`docs/audits/j0..j3-*.md` absents du dépôt ; pas de latences CPU/GPU ni de mesures CU réelles publiées) | En attente du provisionnement `m4`/`libzstd-dev`/FLINT 3.6.0/CUDA 13.0 et des campagnes opt-in Colab | [`FibGPU/README.md`](../../FibGPU/README.md), [`FibGPU/CONTEXT.md`](../../FibGPU/CONTEXT.md) |

---

## 7. Forces, limites et compromis architecturaux

### Forces

- **Vérifiabilité de bout en bout sans coût de transfert** : l'échange *commit-then-challenge* (`< 2 Ko`) combine 8 défis premiers aléatoires hors `ForbiddenPrimes`, Binet par intervalles, `mod10e18`, auto-contrôles `Cassini`/`doubling` et recoupement local `FibCPU` sans jamais transférer les gigaoctets de *F*(*n*) hors du worker (sauf export explicite post-`PROOF`).
- **Échelle déterministe sur GPU grand public et datacenter** : `cuda-ntt` supprime la dépendance au FP64 matériel (utilisable à plein régime sur `T4`, `L4` et `G4`), élimine le risque d'arrondi flottant et pousse la capacité en VRAM unique jusqu'à $n \le 2{,}227 \times 10^{11}$ grâce à la décomposition mixte $3 \cdot 2^{30}$ et au staging hôte borné à `16 MiB`.
- **Orchestrateur Go durci et portable** : zéro dépendance tierce, DAG 9 paquets / 9 arêtes verrouillé mécaniquement, `SessionGuard` anti-fuite de CU, compatibilité Windows PowerShell 5.1 / WSL et séparation stricte entre transport (`internal/colab`) et protocole (`internal/protocol`).
- **Isolation et réutilisation du monorepo** : `FibGPU/` s'appuie sur `FibCPU` comme oracle indépendant en lecture seule sans altérer ni son graphe d'architecture (47 arêtes) ni son code.

### Limites et compromis

- **Exécution native et audits matériels non encore complétés** : seul l'orchestrateur Go (`90,2 %` Windows / `91,4 %` WSL) est vérifié à ce stade ; la compilation sur cible et les benchmarks mesurés de `cpu-flint`, `cuda-cufft` et `cuda-ntt` (`docs/audits/j0..j3-*.md`, `ADR-0002`, `ADR-0003`) restent à exécuter après provisionnement des chaînes d'outils natives et campagnes Colab opt-in.
- **Coût d'ingénierie du zéro dépendance Go** : l'absence de bibliothèques tierces a imposé un analyseur CLI manuel (`994` lignes dans [`internal/cli/parse.go`](../../FibGPU/internal/cli/parse.go)), une implémentation interne de `bigFloatLn`/`bigFloatExp` par intervalles, et une délégation externe pour `.fibc.zst` (qui retourne code `4` sous Windows nu sans `zstd.exe` sur `PATH`).
- **Coût de préparation de la chaîne native** : le rejet de `libflint-dev` d'Ubuntu 24.04 (FLINT 3.0.1) impose la compilation statique depuis sources de GMP 6.3.0, MPFR 4.2.2 et FLINT 3.6.0 ; l'absence d'`nvcc` 13.0 en local impose `--remote-build` sur la VM Colab.
- **Portée fonctionnelle assumée** : `cuda-cufft` reste limité aux GPU à ratio FP32/FP64 ≤ 8 (`A100`, `H100`, sauf `--allow-slow-fp64`), `--export-dec` est réservé à `cpu-flint`, `verify --parity` est plafonné à $N \le 10^8$, les TPU Colab sont exclus, et le modèle de menace du protocole couvre les fautes accidentelles plutôt qu'un worker hostile.
