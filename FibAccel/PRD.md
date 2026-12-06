# PRD — FibAccel : calculateur Fibonacci exact accéléré sur CPU AVX2 (FLINT 3.6) et GPU CUDA (Google Colab)

Version 1.3 (version finale pour lancement du développement — discipline `IA-R1`–`IA-R5`) · 2026-12-05 · André-Guy Bruneau (voir § 12 ; audit v1.1 archivé dans l'historique Git au commit `83fd139`, retiré de l'arbre de travail au commit `1011a05`, et plan opérationnel autonome v1.2 dans [`PLAN.md`](PLAN.md)). Spécification normative autonome déposée dans [`agbruneau/Fibonacci/FibAccel/PRD.md`](https://github.com/agbruneau/Fibonacci). L'index de contexte minimal et le vocabulaire par vague vivent dans `CONTEXT.md` (sans empilement de règles en prose, § 6.1 et § 8.1), les décisions d'architecture durables dans `docs/adr/`, et les campagnes de mesures reproductibles dans `docs/audits/`.

## 1. Contexte, finalité et objectifs mesurables

Le dépôt [`agbruneau/Fibonacci`](https://github.com/agbruneau/Fibonacci) utilise le calcul exact du *n*-ième nombre de Fibonacci *F*(*n*) comme banc d'essai reproductible et vérifiable à l'octet près. L'étalon local [`FibGo/`](../FibGo/) (`FibCalc` v5.1.0, Go 1.26.1+) atteint à *n* = 10⁸ (69 424 191 bits), en mesures vérifiées de décembre 2026 (`benchstat`, médiane de 5 échantillons, `go1.26.1 linux/amd64`, Intel Xeon 2,30 GHz, `GOMAXPROCS=2`, PGO), **881,2 ms** en Fast Doubling et **825,7 ms** avec le calculateur FFT-Based ; le relevé historique de **193,2 ms** (Fast Doubling, `v5.0.0`, septembre 2026, Windows 11, Intel Core Ultra 9 275HX 24 fils, `go1.27.0`) n'est pas directement comparable (`FibGo/README.md`). `FibGo` bute sur le temps CPU et la bande passante mémoire locale dès *n* ≥ 10⁹–10¹⁰.

**Finalité de `FibAccel/`** : pousser la vitesse et l'échelle du calcul binaire exact d'un unique *F*(*n*) massif (*n* = 10⁸ à 10¹¹+) bien au-delà de `FibGo/` en combinant un moteur CPU AVX2 multithreadé (FLINT 3.6.0) et deux moteurs GPU CUDA (FFT FP64 `cuFFT`, puis NTT déterministe 2 premiers 64 bits + CRT + CUB), orchestrés depuis Windows 11 + WSL Ubuntu 24.04 dans le cadre des Compute Units (CU) incluses dans un abonnement Google Colab (Colab Pro/Pro+, Google AI Pro 200 CU/mois ou Google AI Ultra 2 000 CU/mois), sans facturation cloud à la carte.

### Séparation normative des trois complexités

1. **Calcul binaire exact** — Fast Doubling de Takahashi en *O*(*M*(*B*)) (~3,5 à 4,0 équivalents-carrés de taille finale *B*, concentrés dans les 4 à 6 derniers pas). C'est le seul temps mesuré par `compute_ms`.
2. **Conversion binaire vers base 10** — *O*(*M*(*B*) log *B*), 15× à 35× plus coûteuse que le calcul binaire et gonflant la sortie d'un facteur 2,408× (mesuré dans `FibGo` à *n* = 10⁸ : `0,882 s` et `203,4 MiB` pic RSS en calcul binaire pur contre `16,541–18,881 s` et `1 525–1 530 MiB` dès qu'on formate la chaîne décimale). Elle est exclue du chemin par défaut et réservée à `--export-dec` via `cpu-flint` (`radix`).
3. **Vérification exacte** — Protocole cryptographique et modulaire *commit-then-challenge* en *O*(*B*) échangeant **< 2 Ko** (~1 000 octets) en quelques millisecondes, sans convertir en décimal ni rapatrier des centaines de mégaoctets.

**Principe directeur de construction avec l'IA (`IA-R1`–`IA-R5`)** : dans un développement assisté par agents de code, le coût de génération de code plausible s'est effondré tandis que le goulot réel demeure la **vérification fiable** (~70 % du budget de calcul IA consacré à prouver la justesse plutôt qu'à produire du code ; source : *« SpaceX Engineer Explains: The New Rules of Building With AI »*, Nate Herk, 2026-12-05, [`M7DZS0WnrGA`](https://www.youtube.com/watch?v=M7DZS0WnrGA&t=252s), synthétisant Lauren Tan / SpaceX Grokbot, Anthropic / Boris Cherny, Laurie Voss, Armin Ronacher, Matt Pocock et Cognition/Devin). En conséquence, toute exigence de ce PRD obéit aux cinq règles normatives **`IA-R1`–`IA-R5`** (§ 8.1) : rien n'est fini sans preuve exécutable (`IA-R1`), le binaire compilé réel est exercé comme un véritable utilisateur (`IA-R2`), le bâtisseur ne s'évalue jamais lui-même (`IA-R3`), chaque porte à sens unique est verrouillée (`IA-R4`), et chaque correction devient un contrôle déterministe `PASS/FAIL` (`IA-R5`).

> **Distinction faits mesurés vs estimations analytiques (`IA-R1`, `IA-R3`)** : les mesures de `FibGo` v5.1.0, les benchmarks mono-thread FLINT 3.5-dev (Fredrik Johansson, février 2026) et les résultats TPU CROSS/MORPH sont des mesures publiées par des tiers (citées, non rejouées dans ce dépôt). Toutes les latences GPU CUDA et Colab CPU 8 vCPUs présentées en § 3.5 sont des **estimations analytiques** (modèle Roofline HBM/GDDR6 et extrapolation multithread), et les taux CU/h proviennent de relevés communautaires 2024–2026 non contractuels. Les jalons `J0` à `J3` ont pour objet de les remplacer par des mesures archivées dans `docs/audits/`, relues à contexte vierge (`IA-R3`) afin qu'aucune estimation ne glisse dans `README.md` ni dans un ADR. Les constantes mathématiques ont été recalculées en v1.1 (audit archivé dans l'historique Git au commit `83fd139`) et revérifiées en v1.2 (elles seront gardées nativement par les suites de tests compilées Go/C/CUDA en `T02`, `T04`, `T06`, `T08`, `T09`) ; les faits locaux (`FibGo/`, référence Antigravity intégrée) ont été vérifiés dans le dépôt, tandis que les faits externes non rejoués sur cible (internes FLINT 3.6.0, détails `google-colab-cli`/`colab-mcp`, images Colab, limites CUDA 13.0, latences) font l'objet du registre `EXT-01`–`EXT-06` dans [`PLAN.md`](PLAN.md) § 3.3, à reconfirmer obligatoirement aux tickets `T03`–`T07` et `T10`–`T11`.

### Objectifs mesurables (`O1`–`O5`)

Chaque objectif ci-dessous n'est réputé atteint qu'une fois son **contrat de preuve exécutable** produit et audité (`IA-R1`–`IA-R3`) :

- **O1 — Orchestration reproductible sans fuite de Compute Units** : binaire Go 1.26+ `fibaccel` pilotant l'exécution locale et Google Colab via WSL Ubuntu 24.04 (`google-colab-cli --auth=adc`), avec contrat CLI déterministe, garde `SessionGuard` idempotente sur erreurs et signaux (`SIGINT`/`SIGTERM`), et zéro session orpheline. *Preuve (`IA-R1`, `IA-R2`)* : `make check` / `scripts/check.ps1` verts, parcours CLI rejoué sur le binaire compilé réel (`contracts/feature_map.md`, § 5.6), test d'interruption `SIGINT`/`SIGTERM` prouvant `colab stop`, et `make check-colab-smoke` avec `0` orphelin.
- **O2 — Étalon CPU AVX2 multithreadé et haute RAM (`cpu-flint`, J0)** : moteur C17 lié statiquement à FLINT 3.6.0 (`--enable-avx2`) + GMP 6.3.0, contournant `fmpz_fib_ui` et la limite 32 bits `mpz_t`, validé sur Colab CPU High-RAM (8 vCPUs, 51 Go RAM, ~0,14 CU/h) jusqu'à *n* = 10¹⁰ (plafond RAM de cette VM ≈ 5 × 10¹⁰ selon la garde du § 3.2), et conçu pour franchir le mur `1,98 × 10¹¹` grâce à l'indexation 64 bits `flint_mpn_*` ; la démonstration effective au-delà du mur exige un hôte offrant ≈ 200 Go de `MemAvailable` (hors VM CPU High-RAM) et n'est pas un critère bloquant. *Preuve (`IA-R1`, `IA-R5`)* : `make check-wsl` vert (parité SHA-256 `n = 0..10⁸` contre `../FibGo/fibcalc` + 26 cas `fibonacci_golden.json`, `internal/invariants_test.go` confirmant l'absence de `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/`), reconfirmation `EXT-01`, et audit mesuré `docs/audits/j0-cpu-flint.md` (`n = 10⁸..10¹⁰`, `lscpu`, `free -h`, pic RSS et CU/h réels).
- **O3 — Accélération GPU mesurée puis exactitude déterministe (`cuda-cufft` J1, `cuda-ntt` J2)** : prototype `cuFFT` FP64 R2C avec garde `maxROE < 0,40` sur `A100` 80 Go / `H100` 80 Go, suivi du moteur phare CUDA NTT à 2 premiers 64 bits + CRT + `cub::DeviceScan` Look-Back Carry compilé en *fatbinary* `sm_75;sm_80;sm_89;sm_90;sm_120`, couvrant `A100`, `H100` et `G4` 96 Go jusqu'à *n* ≤ 1,4847 × 10¹¹ (`N = 2³¹`), puis jusqu'à la borne CRT *n* ≤ 2,227 × 10¹¹ en extension mixte `N = 3 · 2³⁰` sur `G4` 96 Go (`J3`). *Preuve (`IA-R1`, `IA-R3`)* : suites unitaires hôte/GPU (`SignedCarryOp`, `maxROE`, `perfRatio > 8`, `p₁`/`p₂`, CRT, `CarryOp`), parité SHA-256 `n = 10⁶..10⁸`, concordance inter-moteurs sur mêmes défis et audits mesurés `j1-cuda-cufft.md`, `j2-cuda-ntt-compare.md` et `j3-scale-record.md` relus à contexte vierge.
- **O4 — Certificat universel `< 2 Ko` et parité bit à bit** : format binaire canonique `"FIBC"` v1, protocole JSONL *commit-then-challenge* à 8 premiers 64 bits disjoints (probabilité de non-détection `≤ 1,60 × 10⁻⁷²` à *n* = 10¹⁰, strictement `0` pour tout basculement d'un bit isolé), parité SHA-256 complète contre `FibGo/` jusqu'à *n* = 10⁸ et recoupement `mod10e18` contre `../FibGo/fibcalc`. *Preuve (`IA-R1`, `IA-R2`, `IA-R5`)* : validation des 6 vecteurs dorés `contracts/*.fibc` par le binaire compilé `fibaccel verify`, tests d'injection de fautes prouvés rouge → vert (code `3`), et parité SHA-256 / `mod10e18` contre `../FibGo/fibcalc`.
- **O5 — Intégration complète de `googlecolab` dans Antigravity (`agy`) et poussée d'échelle (`J3`)** : activation documentée et vérifiée de `google-colab-cli` + skill `colab-operator` (WSL), du skill persistant `fibaccel-verify` (§ 7.4) et de `colab-mcp` (Windows natif), calcul certifié à *n* = 10¹¹ sur GPU 80–96 Go, et ADR statuant sur l'intégration éventuelle à `FibGo/`. *Preuve (`IA-R1`–`IA-R4`)* : `fibaccel colab doctor --check-mcp` vert à 100 % (0 CU, zéro fuite de secret), rejeu complet de `fibaccel-verify` sur binaire compilé, certificat réel *n* = 10¹¹, audit `j3-scale-record.md` et `docs/adr/0003-integration-fibgo.md` validés en revue indépendante et approbation humaine (*one-way door*).

## 2. Positionnement dans `agbruneau/Fibonacci`

`FibAccel/` est le troisième sous-projet autonome à la racine du monorepo `agbruneau/Fibonacci`, aux côtés de `FibGo/` et `FibPolyglotte/`. Son nom demeure agnostique de l'hébergeur : Colab est la cible d'orchestration prioritaire, mais les moteurs `cpu-flint`, `cuda-cufft` et `cuda-ntt` s'exécutent à l'identique sur tout hôte Linux x86-64 / NVIDIA local ou cloud.

| Dimension | `FibGo/` (`FibCalc` v5.1.0) | `FibPolyglotte/` (`Fib` v1.15) | `FibAccel/` (présent PRD) |
|---|---|---|---|
| **Vocation** | Calculateur Go de production haute précision, local et autonome | Banc académique comparatif en 4 langages et terrain d'essai des skills | Accélération matérielle CPU AVX2 + GPU CUDA pour *F*(*n*) massifs (*n* = 10⁸ à 10¹¹+) |
| **Langages** | Go 1.26.1+ (+ GMP optionnel `-tags gmp`) | Go, Rust, TypeScript, Python | Go 1.26+ (CLI/oracle/Colab), C17 (FLINT 3.6), C++20/CUDA 13.0 (`cuFFT`, NTT/CUB) |
| **Algorithmes / moteurs** | Fast Doubling Takahashi, Matrix Strassen, `bigfft`, GMP | `iterative`, `matrix` (sans Strassen), `fast` | `cpu-flint` (Takahashi sur `flint_mpn_*` + `radix`), `cuda-cufft` (FP64 R2C), `cuda-ntt` (2×64b + CRT + CUB) |
| **Échelle visée (*n*)** | 0 à ~10⁸–10⁹ (RAM CPU locale) | 0 à 10⁶ (terme) ; 0 à 10⁴ (liste) | 0 à 10¹¹+ (zone de supériorité nette Colab : *n* ≥ 10⁹, écrasante dès *n* ≥ 10¹⁰) |
| **Sortie par défaut** | Texte décimal / résumé CLI | Texte décimal exact `F(N)\n` | Certificat `< 2 Ko` (`sha256` `"FIBC"` v1, `bitlen`, `top18_digits`, `mod10e18`, 8 défis) ; export binaire/décimal sur option |
| **Oracle / vérification** | Comparaison inter-algorithmes + `fibonacci_golden.json` (26 cas) | `contracts/b000045.txt` (Binet 600 chiffres) | Protocole *commit-then-challenge* 8 premiers 64 bits + recoupement `../FibGo/fibcalc` + `fibonacci_golden.json` |
| **Réseau / matériel externe** | Aucune dépendance réseau, CUDA ou WSL | Aucun réseau, aucune accélération | Local 0 CU par défaut ; Colab opt-in via WSL `google-colab-cli --auth=adc` |
| **Codes de sortie** | `0, 1, 2 (timeout), 3 (mismatch), 4 (config), 130 (canceled)` | `0, 2 (usage), 3 (discordance)` | `0 (OK), 2 (usage), 3 (vérification), 4 (infra/OOM/GPU), 5 (timeout/signal)` |
| **Portes qualité** | `scripts/check.sh` / `check.ps1`, 47 arêtes `arch_test.go`, > 90 % | `npm run check`, `contract`, `bench`, `differentiel` | `make check` (`scripts/check.sh`) / `scripts/check.ps1`, `make check-wsl`, `make check-colab-smoke` (opt-in), `arch_test.go`, `invariants_test.go`, `fibaccel-verify`, ≥ 90 % |

### Garanties strictes d'isolation et contrat de lecture avec `FibGo/`

1. **Intégrité absolue des sous-projets voisins (*one-way door* dure, `IA-R4`)** : `FibAccel/` ne modifie aucun fichier de `FibGo/` ni de `FibPolyglotte/`. Les 47 arêtes d'import internes de `FibGo/internal/arch_test.go`, sa couverture de 93,3 %, `golangci-lint` à zéro alerte et son absence de dépendance réseau/CUDA/WSL restent strictement intacts. Ce verrou est contrôlé mécaniquement (`git status --short ../FibGo ../FibPolyglotte` vide à chaque jalon et rejeu intégral de `../FibGo/scripts/check.{sh,ps1}` en `T12`).
2. **Note CI** : GitHub Actions ne lit que `.github/` à la racine de `agbruneau/Fibonacci`. Les portes qualité de `FibAccel/` s'exécutent localement et en WSL via `Makefile` / `scripts/check.ps1` / `scripts/check.sh` (une intégration CI racine reste hors périmètre J0–J3 ; constaté le 2026-12-05 : la racine du monorepo n'a aucun `.github/`, si bien que `FibGo/.github/` n'y est pas exécuté non plus).
3. **Interface réelle vérifiée de `../FibGo/fibcalc`** (vérifiée dans `FibGo/internal/config/config.go`, `apperrors/errors.go`, `orchestration/lastdigits.go` et `fibonacci/modular.go`) :
   - `fibcalc` utilise `flag.FlagSet` standard Go et **rejette tout argument positionnel en code `4`**.
   - **Recoupement `mod10e18`** : `fibcalc -n <N> -last-digits 18 -q -machine` → exécute `orchestration.ComputeLastDigits`, qui délègue à `fibonacci.FastDoublingMod` puis, pour tout module de `≤ 63` bits (dont 10¹⁸), à `fastDoublingModUint64` (aucune allocation multi-précision dans la boucle, `< 10 µs`), et écrit exactement **18 chiffres décimaux ASCII complétés à gauche par des zéros** + `\n` (`000000000000000000\n` pour *n* = 0, `000000000000000055\n` pour *n* = 10, `037656499560546875\n` pour *n* = 10¹¹ ; sorties relevées le 2026-12-05 sur `FibGo` au commit `d72c2db`).
   - **Parité SHA-256 complète (*n* ≤ 10⁸)** : `fibcalc -n <N> -algo fast -q -machine` → écrit la représentation décimale nue de *F*(*n*) + `\n` sur `stdout`, parsée en `big.Int`, sérialisée en `"FIBC"` v1 puis hachée en SHA-256. Coût mesuré dans `FibGo` à *n* = 10⁸ : `16,541 s` et `1 525,2 MiB` de RSS ; cette parité est donc réservée à `fibaccel verify --parity` et aux suites de tests, jamais exécutée par `run`.
   - **Jeu d'essai doré partagé** : `../FibGo/internal/fibonacci/testdata/fibonacci_golden.json` est un tableau JSON de **26 objets** au schéma exact `{"n": <uint64>, "result": "<chaîne décimale ASCII>"}` (clé `"result"`, jamais `"value"`), couvrant *n* ∈ `{0, 1, 2, 3, 4, 5, 10, 20, 50, 92, 93, 94, 100, 128, 256, 512, 1000, 1024, 2000, 2048, 5000, 8192, 10000, 50000, 100000, 200000}`.
4. **Exclusion des TPU Colab (`v5e-1`, `v6e-1`) du chemin critique et proportionnalité des régimes (`IA-R4`)** : l'absence de `float64`/`int64` natifs, la pénurie arithmétique de premiers NTT `≤ 31` bits (0 premier `< 2²⁸` pour `2²⁶`, 3 premiers `< 2³¹` pour `2²⁶`, 1 seul pour `2²⁷`), l'effondrement en `batch = 1` sur puce unique mesuré dans CROSS (HPCA 2026) et MORPH (DAC 2026, pénalité 3,9×–5,4×), l'expansion mémoire RNS/BAT (`n_max ≈ 1–2 × 10¹⁰` sur `v6e-1`) et la compilation XLA à froid (10–40+ s) rendent le TPU perdant en latence et en plafond mémoire sur un unique *F*(*n*). Conformément au principe de proportionnalité aux risques (`IA-R4`), le chemin critique `FibAccel/` (`J0`–`J3`) relève du régime **Production** (soumis à toutes les portes `check*` et à `IA-R1`–`IA-R5`), tandis qu'un dossier optionnel `tpu-exp/` reste isolé en régime **Exploratoire** hors des portes qualité, sans impact possible sur les livrables de production ni dépense de CU hors autorisation explicite.

## 3. Domaine mathématique et spécification normative des trois moteurs

### 3.1 Récurrence, formules de Takahashi et tables de référence

- **Domaine** : entiers exacts non signés pour tout indice *n* ∈ ℕ (`0 ≤ n ≤ 2⁶⁴ − 1` dans la grammaire CLI, borné en exécution par la RAM/VRAM disponible).
- **Définition canonique et cas limite *n* = 0** : *F*(0) = 0, *F*(1) = 1, *F*(*n*) = *F*(*n* − 1) + *F*(*n* − 2) pour *n* ≥ 2. Par prolongement néga-Fibonacci *F*(−*k*) = (−1)<sup>*k*+1</sup> *F*(*k*), on fixe ***F*(−1) = 1**. Tout moteur calcule en interne la paire `(F(n), F(n − 1))` pour tout *n* ≥ 0 ; avec *F*(*n* + 1) = *F*(*n*) + *F*(*n* − 1), l'identité de Cassini tient universellement :
  ```text
  F(n + 1) * F(n - 1) - F(n)^2 = (-1)^n
  n = 0 : (0, 1), F(1) = 1  =>  1*1 - 0^2 = +1 = (-1)^0
  n = 1 : (1, 0), F(2) = 1  =>  1*0 - 1^2 = -1 = (-1)^1
  n = 2 : (1, 1), F(3) = 2  =>  2*1 - 1^2 = +1 = (-1)^2
  ```
- **Formules de Takahashi (2000) à 2 carrés par bit** : pour *k* ≥ 1, l'invariant est la paire `(a, c) = (F(k), F(k − 1))` et le bit de parité `s = k & 1 ∈ {0, 1}` codant `(−1)ᵏ = 1 − 2s`. À chaque bit `b_i = (n >> i) & 1` :
  1. Calculer les deux carrés (aucune multiplication générale) : `S_a = a² = F(k)²`, `S_c = c² = F(k − 1)²`.
  2. Former les combinaisons linéaires exactes :
     ```text
     F(2k - 1) = S_a + S_c
     F(2k + 1) = 4*S_a - S_c + 2*(-1)^k
     F(2k)     = F(2k + 1) - F(2k - 1) = 3*S_a - 2*S_c + 2*(-1)^k
     ```
  3. Mettre à jour l'invariant :
     - si `b_i == 0` (*k'* = 2*k*, pair) : `(a, c) ← (F(2k), F(2k − 1))`, `s ← 0` ;
     - si `b_i == 1` (*k'* = 2*k* + 1, impair) : `(a, c) ← (F(2k + 1), F(2k))`, `s ← 1`.
  - **Invariant de non-négativité** : pour tout *k* ≥ 1, `a ≥ c ≥ 0`, donc `4 S_a − S_c + 2(−1)ᵏ ≥ 3 S_a − 2 ≥ 1` et `F(2k + 1) > F(2k) ≥ F(2k − 1) ≥ 1` (aucun intermédiaire négatif).
- **Dernier pas (`i = 0`)** :
  - **Chemin normatif `FibAccel`** : exécuter la même étape de Takahashi à **2 carrés** au bit `i = 0`. Elle fournit directement la paire `(F(n), F(n − 1))` requise par `PROOF` et l'auto-contrôle de Cassini, tout en évitant de maintenir deux opérandes transformés simultanément en VRAM (gain d'environ +33 % sur le *n* maximal logeable en VRAM ; les noyaux GPU n'implémentent que `sqr`).
  - **Variante hors protocole de paire** (Takahashi 2000 / `FibGo`, 1 multiplication pour *F*(*n*) seul) : `F(2k) = a(a + 2c)` (pair) et `F(2k + 1) = (2a + c)(2a − c) + 2(−1)ᵏ` (impair). Non utilisée pour les certificats `FibAccel`.
- **Préfixe scalaire `uint64` (jusqu'à *F*(93)) et amorce hôte GPU** :
  - Constantes exactes : `F(92) = 7 540 113 804 746 346 429 < 2⁶³`, `F(93) = 12 200 160 415 121 876 738 < 2⁶⁴` (`MAX_FIB_UINT64 = 93`), `F(94) = 19 740 274 219 868 223 167 ≥ 2⁶⁴`.
  - **`0 ≤ n ≤ 93`** : résolution en *O*(1) depuis la table statique `SMALL_FIB[94]` (avec `F(−1) = 1` pour *n* = 0), zéro allocation multi-précision, zéro transfert GPU.
  - **Préfixe scalaire pour `n ≥ 94`** : consommation des bits de poids fort de *n* en registres `uint64` sur `(F(k), F(k + 1))` tant que, sur tout bit intérieur `i > 0`, `nextIdx = (k << 1) | bit <= 92`. Cette borne garantit exactement :
    - si `bit == 0` : `k ≤ 46`, donc `F(2k) ≤ F(92) < 2⁶³` et `F(2k + 1) ≤ F(93) < 2⁶⁴` (sans calculer `F(2k + 2)`) ;
    - si `bit == 1` : `k ≤ 45`, donc `F(2k + 1) ≤ F(91)` et `F(2k + 2) ≤ F(92) < 2⁶³` ;
    - dans tous les cas : `F(nextIdx + 1) ≤ F(93) < 2⁶⁴` et `2 F(k + 1) − F(k) ≤ 2 F(47) < 2³⁴` (zéro débordement `uint64`).
    En sortie du préfixe, `k ∈ [46, 92]`. On définit **`startBit`** comme l'indice du **premier bit restant non consommé** de *n* (la boucle de Takahashi itère ensuite pour `i = startBit` décroissant jusqu'à `0` inclus) ; le dernier bit consommé dans le préfixe est `startBit + 1`, d'où l'initialisation exacte de l'invariant :
    ```text
    a = F(k),   c = F(k + 1) - F(k),   s = k & 1 = (n >> (startBit + 1)) & 1
    ```
  - **Amorce hôte GPU (`cuda-cufft`, `cuda-ntt`)** : le CPU hôte poursuit les 15–18 premiers bits en multi-précision légère tant que `bitlen(F(k)) < 10⁵` bits (*k* ≲ 144 000, durée `< 0,1 ms`), puis effectue **un unique transfert H2D** vers la VRAM ; les 10–23 derniers pas (*n* = 10⁸ à 10¹²) s'exécutent intégralement en VRAM sans aller-retour PCIe.

#### Table des tailles exactes de *F*(*n*) (10⁶ à 10¹²)

Calculée par Binet en précision 80 chiffres (toutes parties fractionnaires éloignées des entiers d'au moins 0,024) et recoupée à l'unité près contre `FibGo/` jusqu'à *n* = 10⁸ :

| *n* | Pas (`⌊log₂ n⌋ + 1`) | `bitlen` exact | Limbs `uint64` (`⌈bitlen/64⌉`) | Taille binaire (`limbs × 8` o) | Chiffres décimaux exacts | `top18_digits` (référence) |
|---|---|---|---|---|---|---|
| 10⁶ | 20 | `694 241` | `10 848` | `86 784` o (`0,08 MiB`) | `208 988` | `195328212870775773` |
| 10⁷ | 24 | `6 942 418` | `108 476` | `867 808` o (`0,83 MiB`) | `2 089 877` | `112983437822539976` |
| 10⁸ | 27 | `69 424 191` | `1 084 753` | `8 678 024` o (`8,28 MiB`) | `20 898 764` | `473710347345633696` |
| 10⁹ | 30 | `694 241 913` | `10 847 530` | `86 780 240` o (`82,76 MiB`) | `208 987 640` | `795231787455468346` |
| 10¹⁰ | 34 | `6 942 419 136` | `108 475 299` | `867 802 392` o (`827,60 MiB`) | `2 089 876 403` | `141352122961470245` |
| 10¹¹ | 37 | `69 424 191 362` | `1 084 752 991` | `8 678 023 928` o (`8,082 GiB`) | `20 898 764 025` | `445029063904865895` |
| 10¹² | 40 | `694 241 913 630` | `10 847 529 901` | `86 780 239 208` o (`80,820 GiB`) | `208 987 640 250` | `425842268899588358` |

### 3.2 Moteur `cpu-flint` (J0 — `engines/cpu-flint/` → `build/fib_flint`)

- **Interface binaire interne** : `build/fib_flint --n <N> [--threads <T>] [--export-bin <PATH>] [--zstd] [--export-dec <PATH>]` ; sous-mode autonome `build/fib_flint --decompress-zstd` (mutuellement exclusif avec `--n` : décompresse un cadre `libzstd` de `stdin` vers `stdout`, vérifie xxHash64 et sort en **code `3`** si le cadre est tronqué ou corrompu). En mode calcul, parle exclusivement le protocole JSONL sur `stdin`/`stdout` (§ 4.2), écrit ses diagnostics sur `stderr` et respecte les codes de sortie `0, 2, 3, 4`.
- **API FLINT 3.6.0 exacte** (relevé externe `flintlib/flint` v3.6.0, à reconfirmer sur l'archive en `T04`, `EXT-01`) :
  - En-têtes : `<flint/flint.h>`, `<flint/mpn_extras.h>`, `<flint/radix.h>` (`--export-dec`), `<gmp.h>` (`mpn_add`, `mpn_sub`, `mpn_lshift`, `mpn_add_1`, `mpn_sub_1` sur `mp_size_t` 64 bits).
  - Threads et cycle de vie : `void flint_set_num_threads(int num_threads);` avant la boucle ; `void flint_cleanup_master(void);` avant la sortie du processus.
  - Carrés et produits :
    - `mp_limb_t flint_mpn_sqr(mp_ptr r, mp_srcptr x, mp_size_t n);` (`n >= 1`, `r != x` au-delà du basecase ; écrit `2*n` limbs, normaliser par `MPN_NORM(r, rn)` ; au-delà de `FLINT_FFT_SMALL_SQR_THRESHOLD`, dispatche vers `mpn_mul_default_mpn_ctx` où `squaring = (a == b) && (an == bn)` économise la seconde transformée avant).
    - `mp_limb_t flint_mpn_mul(mp_ptr r, mp_srcptr x, mp_size_t xn, mp_srcptr y, mp_size_t yn);` (`xn >= yn >= 1`, `r != x && r != y` ; réservée aux modes hors paire ou tests croisés).
- **Contournements obligatoires** (relevés externes FLINT 3.6.0 et GMP 6.3.0, à reconfirmer sur les sources extraites en `T04`, `EXT-01`) :
  1. **Interdiction absolue de `fmpz_fib_ui`** : `src/fmpz/fib_ui.c` délègue pour tout *n* ≥ 184 à `flint_mpz_fib_ui` (`mpz_fib_ui` de GMP), **mono-thread** et **sans `fft_small`**.
  2. **Contournement du plafond 32 bits `_mp_size` de `mpz_t`** : sous Linux x86-64 LP64, `mpz_t._mp_size` est un `int` signé 32 bits (`≤ 2³¹ − 1` limbs = `16,00 GiB`), bloquant `mpz_t` et `fmpz_t` à *n*<sub>max</sub> = `1,9797 × 10¹¹`. Tous les tampons de `fib_flint` sont des `mp_ptr` (`uint64_t *`) indexés par `mp_size_t` (`long` 64 bits signé), sans aucun `mpz_t` ni `fmpz_t`.
- **Gestion de la règle de divisibilité threads / profil impair `k = 7`** (relevé externe `src/fft_small/mpn_mul.c` ~ligne 1933, à reconfirmer en `T04`, `EXT-01`) :
  - `mpn_ctx_best_profile` plafonne `thread_limit = 8` (pour `zn >= 32768`) et filtre les profils `np ∈ {4, 5, 6, 7, 8}` par `if (np % P->nthreads != 0) goto find_next;` ; sans profil divisible admissible (`bn <= bn_bound`), il retombe sur `np = 4, bits = 84` mal équilibré.
  - Bornes `bn_bound` relevées (en limbs `uint64`, à reconfirmer sur l'archive FLINT 3.6.0 en `T04`, `EXT-01`) : `np=4/84b ≤ 2 536 637 511`, `np=5/112b ≤ 32 822 700`, `np=6/136b ≤ 144 789 875`, **`np=7/160b ≤ 613 493 872`**, `np=8/184b ≤ 2 177 184 315`.
  - **Politique normative `--threads 0` (auto)** :
    - Hors fenêtre contrainte en RAM, choisir *T* dans `{1, 2, 4, 8}` (plus grande puissance de 2 `≤ min(nproc, 8)`, soit ***T* = 8** sur Colab CPU High-RAM 8 vCPUs, évitant tout repli dégénéré sur `T ∈ {3, 5, 6}`).
    - Dans la fenêtre `bn ∈ (144 789 875, 613 493 872]` limbs (qui inclut le dernier pas de *n* = 10¹¹, *k* = 5 × 10¹⁰ ⇒ `bn ≈ 542,4 M` limbs ; d'après la garde RAM ci-dessous, ce cas exige ≈ 101 Go de `MemAvailable`, donc un autre hôte que la VM CPU High-RAM de 51 Go) : avec `T = 8`, FLINT saute `np = 7` et sélectionne proprement **`np = 8, bits = 184`** (`8 % 8 == 0`, 1 premier/thread) ; si `MemAvailable` ne couvre pas le pic `np = 8` mais couvre `np = 7` (~12,5 % plus léger), l'auto-sélection RAM ou l'utilisateur règle explicitement **`flint_set_num_threads(7)`** pour activer `np = 7, bits = 160` (`7 % 7 == 0`).
- **Option décimale `radix` FLINT 3.5+ (`--export-dec`)** : utilise `<flint/radix.h>` avec `radix_init(rad, 10, 19)` (base de limb `10¹⁹ < 2⁶⁴`, 19 chiffres/limb). Le chemin certifié `fibaccel run --export-dec` convertit depuis le résultat binaire `mpn` (`radix_set_mpn_need_alloc`, `radix_set_mpn`, `radix_get_str_decimal`) afin de conserver l'engagement `"FIBC"` v1 (`sha256`) sur les limbs binaires ; la boucle de Takahashi directe en base `10¹⁹` (`radix_sqr`, `radix_add`, `radix_sub`, supprimant le facteur log *B*) reste réservée à un éventuel mode décimal hors certificat.
- **Garde pré-allocation RAM** : avant allocation, vérifier que le pic estimé (`V_ram ≈ 10,5 · S` en `fft_small`, où `S = 8 · ⌈bitlen / 64⌉`) vérifie `V_ram ≤ 0,90 · MemAvailable` (lu dans `/proc/meminfo`) ; en cas de dépassement, refuser proprement en **code `4`**. Le facteur `10,5` est une estimation à calibrer en `J0` (`T04` : pic RSS réel consigné dans `docs/audits/j0-cpu-flint.md`). Conséquences estimées : `MemAvailable` requis ≈ `10,1 Go` à *n* = 10¹⁰, `50,6 Go` à 5 × 10¹⁰, `101,2 Go` à 10¹¹ et `200,5 Go` à `1,98 × 10¹¹`.
- **Gardes déterministes et preuve `cpu-flint` (`IA-R1`, `IA-R5`)** : l'interdiction absolue de `fmpz_fib_ui`, `mpz_t` et `fmpz_t` dans `engines/cpu-flint/src/` est verrouillée automatiquement par `internal/invariants_test.go` (`PASS/FAIL`), jamais laissée à la vigilance en prose ; la garde RAM (refus **code `4`** avant `malloc`), le décodage `--decompress-zstd` corrompu (**code `3`**), la règle `k = 7` et la parité SHA-256 `n = 0..10⁸` contre `../FibGo/fibcalc` sont prouvés par tests compilés exécutables dès `T04`.

### 3.3 Moteur `cuda-cufft` (J1 — `engines/cuda/` → `build/fib_cuda --mode cufft`)

- **Interface binaire interne** : `build/fib_cuda --mode cufft --n <N> [--allow-slow-fp64] [--export-bin <PATH>] [--zstd]`.
- **Garde matérielle FP64 obligatoire (avant toute allocation GPU)** :
  - Sous CUDA 13.0 (où `cudaDeviceProp::singleToDoublePrecisionPerfRatio` est retiré), interroger :
    ```cpp
    int perfRatio = 0; // rapport FP32 / FP64 (A100/H100 = 2, T4 = 32, L4/G4 = 64)
    cudaDeviceGetAttribute(&perfRatio, cudaDevAttrSingleToDoublePrecisionPerfRatio, dev);
    ```
  - La condition de rejet « ratio FP64 `< 1/8` » équivaut exactement à **`perfRatio > 8`** (bloque par défaut `T4`, `L4` et `G4`). Si `perfRatio > 8` et `--allow-slow-fp64` est absent : diagnostic sur `stderr` (nom GPU, `perfRatio`, recommandation `--engine cuda-ntt`) et sortie immédiate en **code `4`** (doublée d'un refus pré-vol **code `2`** côté `fibaccel` sur `--accelerator T4|L4|G4` avant tout provisioning Colab).
- **Planification 64 bits `cuFFT` R2C/C2R (`CUFFT_D2Z` / `CUFFT_Z2D`)** :
  - `cufftCreate(&plan_fwd)` / `cufftCreate(&plan_inv)` + `cufftSetAutoAllocation(plan, 0)` pour partager **un seul** tampon workspace de taille `max(workSize_fwd, workSize_inv)` via `cufftSetWorkArea`.
  - `cufftGetSizeMany64` puis `cufftMakePlanMany64` (`rank = 1`, `long long int n[1] = {N_fft}`, `inembed = NULL`, `istride = 1`, `idist = 0`, `onembed = NULL`, `ostride = 1`, `odist = 0`, `batch = 1`, `CUFFT_D2Z` puis `CUFFT_Z2D`).
  - Tampon spectral dimensionné à `N_fft + 2` `double` (`(N_fft / 2 + 1) * 16` octets). Noyau de carré ponctuel fusionné avec la normalisation `1 / N_fft` pour `k ∈ [0, N_fft / 2]` :
    ```text
    Re' = (x^2 - y^2) / N_fft,   Im' = (2 * x * y) / N_fft
    ```
  - Libérer les plans des tailles précédentes dès que `N_fft` augmente.
- **Découpage signé équilibré dans `[−2^(b−1) + 1, 2^(b−1)] ⊂ [−2^(b−1), 2^(b−1)]`** : tout opérande `x ≥ 0` de `B_x` bits est découpé en `L = ⌈(B_x + 1) / b⌉` mots signés `d_i ∈ [−2^(b−1) + 1, 2^(b−1)]` avec la règle à **inégalité stricte** : si `w_i = x_i + c_i > 2^(b−1)` alors `d_i = w_i − 2^b` et `c_{i+1} = 1`, sinon `d_i = w_i` et `c_{i+1} = 0` (résolu en parallèle via `cub::DeviceScan`). Le `+1` bit en tête garantit `x_{L-1} ≤ 2^(b−1) − 1 ⇒ w_{L-1} ≤ 2^(b−1) ⇒ c_L == 0` sans perte de retenue (contrairement à `w_i ≥ 2^(b−1)`, qui perd `c_L = 1` dès que `B_x = Lb − 1`, par ex. sur *F*(1674) à `b = 14`). Remplissage acyclique : `buf[0..L-1] = (double)d[i]`, `buf[L..N_fft-1] = 0.0` avec `N_fft = 2^⌈log₂(2L)⌉`. La moyenne quadratique `E[d²]` des mots est divisée par 4 (`2^(2b)/12` contre `2^(2b)/3` pour des mots non signés uniformes ; la variance, elle, est identique), ce qui divise par 4 l'énergie L2 `‖d‖₂²` gouvernant l'erreur d'arrondi FFT de Percival (offrant +1 bit de densité par mot) et supprime la composante continue des coefficients du produit en réduisant `RMS(r_k)` d'un facteur `~√(3L)`.
- **Table normative de `b` (bits/mot) en fonction de `N_fft`** (calibrée sur la loi RMS de Percival `√(N_fft log₂ N_fft) · (2^(2b) / 12) · 2⁻⁵³` et `PRPLL`/`gpuowl` `src/fftbpw.h` sous `cuFFT` stock) :

| Plage de `N_fft` | `b` nominal (bits/mot) | Capacité max produit `N_fft · b` | *n*<sub>max</sub> couvert | `maxROE` estimé |
|---|---|---|---|---|
| `N_fft ≤ 2¹⁸` | **18** | 4,72 Mbits | ~6,8 × 10⁶ | `< 0,04` |
| `2¹⁹ ≤ N_fft ≤ 2²²` | **17** | 71,3 Mbits | ~1,03 × 10⁸ | `< 0,06` |
| `2²³ ≤ N_fft ≤ 2²⁶` | **16** | 1,07 Gbits | ~1,55 × 10⁹ | `< 0,10` |
| `2²⁷ ≤ N_fft ≤ 2²⁹` | **15** | 8,05 Gbits | ~1,16 × 10¹⁰ | `< 0,15` |
| `N_fft = 2³⁰` | **14** | 15,03 Gbits | ~2,17 × 10¹⁰ | `< 0,18` |
| `N_fft = 2³¹` | **13** | 27,92 Gbits | ~4,02 × 10¹⁰ *(capacité `b(N_fft)` ; voir budget VRAM)* | `< 0,22` |

- **Garde obligatoire `maxROE < 0,40` et protocole de reprise** :
  - Post-`CUFFT_Z2D`, le noyau calcule `r = llrint(val)` et `err = fabs(val - (double)r)`, réduit `maxROE = max_i err_i` et `maxAbsVal = max_i fabs(val_i)` (mémoire partagée + `atomicMax` sur `uint64_t` IEEE 754 positif monotone, propageant `+Inf`/`NaN` au-dessus de tout fini) et met à jour `max_roe_global` (rapporté dans `COMMIT`).
  - **Acceptation stricte** : `isfinite(maxROE) && maxROE < 0.40 && maxAbsVal < (double)(1ULL << 52)`. La borne `|val_i| < 2⁵²` ferme l'angle mort IEEE 754 `double` où tout flottant `|val| ≥ 2⁵²` a `ULP ≥ 1` (rendant `err == 0.0` aveugle aux bits entiers perdus) et garantit la précondition `|r_i| < 2⁵³` de `SignedCarryOp`.
  - **Échec non fini immédiat** : tester **`!isfinite(maxROE)` (ou `!isfinite(maxAbsVal)`) en premier** → avortement immédiat sans reprise ni `COMMIT`, diagnostic sur `stderr` et **code `3`** (`ExitVerifyFailed`).
  - **Reprise (valeurs finies uniquement)** : si `isfinite(maxROE)` et (`maxROE >= 0.40` ou `maxAbsVal >= (double)(1ULL << 52)`) et `b > b_min = 10` (et moins de 3 reprises sur ce pas) : décrémenter `b ← b − 1`, recalculer `L` et `N_fft`, revérifier le budget VRAM via `cufftGetSizeMany64` (**code `4`** si OOM), puis relancer le carré depuis les opérandes `(a, c)` intacts (jamais écrasés avant validation).
  - **Échec hors borne** : si la condition d'acceptation échoue encore à `b = 10` ou après 3 reprises, avorter sans `COMMIT` avec diagnostic sur `stderr` et **code `3`** (`ExitVerifyFailed`).
- **Résolution signée des retenues post-`CUFFT_Z2D` (`SignedCarryOp`)** :
  - Allouer **`N_ext = N_fft + 6`** positions (6 mots de garde en tête empêchant tout débordement d'emprunt négatif).
  - Décomposer chaque `r[i]` (`int64_t`, `|r_i| < 2⁵³`) par décalage arithmétique plancher vers `−∞` en 6 tranches de `b` bits (`b ≥ 10`) : `r0..r4 ∈ [0, 2^b − 1]`, `r5 = r >> (5 * b) ∈ [−8, 7]` pour `b = 10` (et `[−1, 0]` pour `b ≥ 11`).
  - **Somme locale 1** : `s_i = Σ_{k=0..5} r_{k, i-k}` → `lo_i = s_i & (2^b − 1) ∈ [0, 2^b − 1]` et `hi_i = s_i >> b ∈ [−1, 5]` (`[−1, 4]` pour `b ≥ 11`).
  - **Somme locale 2** : `e_i = lo_i + hi_{i-1} ∈ [−1, 2^b + 4]` (`[−1, 2^b + 3]` pour `b ≥ 11`). Pour tout `b ≥ 10` et `c ∈ {−1, 0, +1}`, `e_i + c ∈ [−2, 2^b + 5] ⊂ [−2^b, 2·2^b − 1]`, donc la fonction de transfert `f_i(c) = (e_i + c) >> b` demeure strictement dans `{−1, 0, +1}` (constante `+1` dès `e_i ≥ 2^b + 1`).
  - **Encodage 6 bits dans `uint8_t`** : `code(c) = c + 1 ∈ {0, 1, 2}` ; bits `[1:0] = code(f_i(−1))`, bits `[3:2] = code(f_i(0))`, bits `[5:4] = code(f_i(+1))`, bits `[7:6] = 0`. Élément neutre **`INIT_SIGNED = 0x24`** (`0b00_10_01_00`). Composition associative non commutative pour `cub::DeviceScan::ExclusiveScan(d_in, d_out, SignedCarryOp{}, 0x24, N_ext)` (`left` = indices inférieurs, `right` = indice supérieur, soit `right(left(c))`) :
    ```cpp
    struct SignedCarryOp {
        __host__ __device__ __forceinline__
        uint8_t operator()(uint8_t left, uint8_t right) const {
            uint8_t o0 = (right >> (2u * ( left       & 3u))) & 3u;
            uint8_t o1 = (right >> (2u * ((left >> 2) & 3u))) & 3u;
            uint8_t o2 = (right >> (2u * ((left >> 4) & 3u))) & 3u;
            return static_cast<uint8_t>(o0 | (o1 << 2) | (o2 << 4));
        }
    };
    ```
  - Retenue entrante : `c_in = int((d_out[i] >> 2) & 3u) - 1`, mot final `out[i] = (e[i] + c_in) & ((1ULL << b) - 1)`. Assertion de sécurité : les 6 mots de garde `[N_fft..N_fft+5]` et la retenue finale valent strictement `0`.
- **Budget VRAM pré-vol (sans double comptage de `V_guard`)** : définir `V_guard = 1 GiB = 1 073 741 824` o et la mémoire allouée `V_alloc,cufft` **hors `V_guard`** :
  ```text
  V_alloc,cufft = 2 * (8 * N_fft + 16) + max(workSize_fwd, workSize_inv) + align256(ceil(1.5 * S)) + W_carry
  Condition     : V_alloc,cufft <= min(0.92 * free_bytes, free_bytes - V_guard)
  ```
  où `W_carry = 10 · N_ext + temp_storage_CUB(N_ext)` (8 o par position pour `e_i` en `int64_t`, 2 × 1 o pour les codes `SignedCarryOp` d'entrée et de sortie du scan, plus le stockage temporaire renvoyé par `cub::DeviceScan::ExclusiveScan` appelé avec `d_temp_storage = NULL`). Vérifiée via `cudaMemGetInfo(&free_bytes, &total_bytes)` avant tout `cudaMalloc` ; dépassement → refus immédiat en **code `4`**. *(Conséquence VRAM sur GPU 80 GiB : sous `W_carry` non tuilé, `N_fft = 2³⁰` — `n ≤ ~2,17 × 10¹⁰` — consomme `28,62 GiB` avant `workSize`, alors que `N_fft = 2³¹` consomme déjà `56,85 GiB` à `4,0 × 10¹⁰`, ne laissant que `~15,8 GiB` pour `workSize` sous `0,92 · free_bytes` ; atteindre `N_fft = 2³¹` exige donc un `workSize < 15,8 GiB` à mesurer en `EXT-05`, ou le tuilage de `SignedCarryOp` à `B_tile = 256` ramenant `W_carry` de `20 GiB` à `≤ 32 MiB`, ou des tampons *in-place*. Le jalon `J1` jusqu'à `n = 10¹⁰`, `N_fft = 2²⁹`, n'utilise que `14,21 GiB` hors `workSize`.)*
- **Preuve exécutable et non-régression `cuda-cufft` (`IA-R1`, `IA-R5`)** : avant toute consommation de CU GPU (`T07`), les gardes `perfRatio > 8` (refus pré-vol **code `2`** et côté GPU **code `4`**), la table `b(N_fft)`, l'inégalité stricte `w_i > 2^(b−1)`, les 19 683 triplets associatifs non commutatifs de `SignedCarryOp` (`0x24`), l'injection `NaN`/`Inf`/`|val_i| ≥ 2⁵²`/`maxROE ≥ 0,40` (**code `3`** ou reprise `b − 1`) et la garde VRAM pré-vol (**code `4`**) doivent passer en tests natifs compilés validés rouge → vert.

### 3.4 Moteur `cuda-ntt` (J2–J3 — `engines/cuda/` → `build/fib_cuda --mode ntt`)

- **Interface binaire interne** : `build/fib_cuda --mode ntt --n <N> [--export-bin <PATH>] [--zstd]`.
- **Premiers exacts 64 bits, racines primitives et constantes CRT (vérifiés par factorisation complète)** :
  - **`p₁ = 2⁶⁴ − 2³² + 1 = 18 446 744 069 414 584 321 = 0xffffffff00000001`** (Goldilocks) :
    - `p₁ − 1 = 2³² · 3 · 5 · 17 · 257 · 65537` (`v₂(p₁ − 1) = 32`, `3 · 2³² ∣ p₁ − 1`).
    - Plus petite racine primitive : **`g₁ = 7`**.
    - Racine primitive d'ordre `2³¹` : **`ω_{1, 2^31} = 4 614 640 910 117 430 873 = 0x400a7f755588e659`** (`ω^{2^30} ≡ p₁ − 1 mod p₁`) ; d'ordre `2³²` : `ω_{1, 2^32} = 0x185629dcda58878c`.
    - Réduction rapide : `2⁶⁴ ≡ 2³² − 1 (mod p₁)`, `2⁹⁶ ≡ −1 (mod p₁)` (PTX `mul.hi.u64`/`addc.cc.u64`).
  - **`p₂ = 2⁶⁴ − 2³⁴ + 1 = 18 446 744 056 529 682 433 = 0xfffffffc00000001`** :
    - `p₂ − 1 = 2³⁴ · 3² · 7 · 11 · 31 · 151 · 331` (`v₂(p₂ − 1) = 34`, `9 · 2³⁴ ∣ p₂ − 1`).
    - Plus petite racine primitive : **`g₂ = 10`**.
    - Racine primitive d'ordre `2³¹` : **`ω_{2, 2^31} = 1 196 351 234 150 955 959 = 0x109a4b1be22afbb7`** ; d'ordre `2³²` : `0x805ff23193e9a2a6` ; d'ordre `2³⁴` : `0x7d8837688c46c287`.
    - Réduction rapide : `2⁶⁴ ≡ 2³⁴ − 1 (mod p₂)` (**3 passes** de repliement exact avec `ε₂ = 2³⁴ − 1` : un produit 128 bits `< p₂²` descend en 98 → 69 → 64 bits + retenue `∈ {0, 1}`, car chaque passe abaisse la partie haute de `64 − 34 = 30` bits ; suivies du repli final de retenue `+ hi₃ · ε₂` et d'une soustraction conditionnelle de `p₂`).
  - **Produit et inverses CRT exacts** :
    - `P = p₁ · p₂ = 340 282 366 524 797 651 002 733 383 884 830 932 993 = 0xfffffffb00000005fffffffb00000001 < 2¹²⁸`.
    - `p₁⁻¹ mod p₂ = 18 446 744 055 098 026 669 = 0xfffffffbaaaaaaad`.
    - `p₂⁻¹ mod p₁ = 1 431 655 765 = 0x0000000055555555` (constante 31 bits exacte).
- **Condition normative acyclique (`N ≤ 2³¹`, `b = 48` bits/mot)** :
  - Pour `L ≤ N / 2 ≤ 2³⁰` mots non signés de `b = 48` bits complétés par `N − L` zéros :
    ```text
    L * (2^48 - 1)^2 <= 2^30 * (2^48 - 1)^2 < 2^126 ~= 0.2500000003 * P < p1 * p2
    ```
  - Capacité déterministe absolue à `N = 2³¹` : opérande jusqu'à `51,54 Gbits`, produit / *F*(*n*) jusqu'à **`103,08 Gbits`**, soit ***n* ≤ `1,4847 × 10¹¹`**.
  - *Extension J3 mixte `N = 3 · 2^k ≤ 3 · 2³⁰` (pour `G4` 96 Go)* : nativement prise en charge puisque `3 · 2³² ∣ (p₁ − 1)` et `3 · 2³⁴ ∣ (p₂ − 1)`, avec `L = 3 · 2²⁹ ⇒ L(2⁴⁸ − 1)² < 3 · 2¹²⁵ ≈ 0,375 P < P` : produit / *F*(*n*) jusqu'à `154,62 Gbits`, soit la borne CRT ***n* ≤ `2,227 × 10¹¹`** (au-delà du mur `mpz_t` de `1,98 × 10¹¹`, qui ne concerne pas le chemin GPU). À cette borne, `V_alloc,ntt ≈ 80,76 Go` (`75,21 GiB`) hors garde : seule la `G4` 96 Go l'admet ; sur 80 Go, la condition pré-vol fixe le plafond effectif (≈ 1,9–2,0 × 10¹¹ selon `free_bytes`, à mesurer en `J3`).
- **Ordonnancement VRAM à 2 tampons *in-place* et budget exact** :
  - Deux tampons NTT `d_ntt1` (`8N` o) et `d_ntt2` (`8N` o) = **`16N` octets** (`0,333 o/bit` utile = `2,67×` la taille binaire brute de *F*(*n*) à remplissage plein).
  - Chronologie d'un pas de Takahashi :
    1. `a²` : dépaquetage 64→48 bits de `a` dans `d_ntt1` → NTT 4-step/6-step mod `p₁` + carré ponctuel fusionné avec `N⁻¹ mod p₁` + INTT mod `p₁` → `R₁` dans `d_ntt1` ; même passe de `a` dans `d_ntt2` mod `p₂` → `R₂` dans `d_ntt2`. Dès que `a` est dépaqueté dans `d_ntt2` (et, au pas final `i = 0`, après capture de `a mod p_int` pour `doubling_ok`, § 4.2), **libérer `a` (`S/2` o) AVANT d'allouer/écrire `S_a` (`S` o)** par CRT + retenues CUB + repaquetage 48→64 bits (4 mots 48 b ↔ 3 limbs 64 b, alignement 192 bits exact), ce qui maintient strictement le pic opérandes à `c + S_a = 1,5 · S` (et non `2,0 · S`).
    2. `c²` : exécution séquentielle dans `d_ntt1` (`R₁`) et `d_ntt2` (`R₂`) pendant que `S_a` (`S` o) et `c` (`S/2` o) résident en VRAM ; au pas `i = 0`, capturer `c mod p_int` avant libération de `c`. Avant l'écriture *in-place* de `S_c` (`≤ 6N < 8N` o) dans `d_ntt1`, sauvegarder les 2 mots de halo par tuile (`c_{1,last}`, `c_{2,last-1}`, `c_{2,last}` — `16` o/tuile comptés dans `W_cub(N)`) afin d'éviter toute course inter-blocs lors de la lecture parallèle `(i, i−1, i−2)` de `R₁`/`R₂` ; libérer `c` et utiliser `d_ntt2` (`8N > S`) comme troisième tampon pour les combinaisons linéaires de Takahashi.
  - **Formule exacte du budget VRAM (`V_alloc,ntt` hors `V_guard`, `B_tile = 256`, `V_guard = 1 GiB`)** :
    ```text
    V_alloc,ntt(N, S) = 16*N + align256(ceil(1.5 * S)) + W_twiddles(N) + W_cub(N)
    Condition pré-vol : V_alloc,ntt(N, S) <= min(0.92 * free_bytes, free_bytes - V_guard)
    ```
    où `W_twiddles(N) ≤ 32 ⌈√N⌉` o (`< 2 MiB` en 4-step factorisé) et `W_cub(N) = 2 ⌈N / 256⌉ + W_halo(N) + temp_storage(⌈N / 256⌉)` avec `W_halo(N) = 16 ⌈N / 256⌉` o pour les halos inter-tuiles de `c²` (soit `W_cub(N) ≤ 160 MiB` à `N = 2³¹` et `≤ 240 MiB` à `N = 3 · 2³⁰` ; `≤ 48 MiB` si `B_tile = 1024`). En cas de dépassement, refuser avant tout `cudaMalloc`, écrire `requested_bytes`, `free_bytes`, `total_bytes`, `max_supported_n` sur `stderr` et quitter en **code `4`**.

| *n* | `N` | `S` (taille *F*(*n*)) | `V_alloc,ntt` (hors garde) | `V_alloc,ntt + V_guard` (1 GiB) | Cibles GPU Colab admissibles |
|---|---|---|---|---|---|
| 10¹⁰ | `2²⁸` | `0,868 Go` (`0,808 GiB`) | **`5,62 Go` (`5,23 GiB`)** | `6,69 Go` (`6,23 GiB`) | `T4`, `L4`, `A100`, `G4`, `H100` |
| 7 × 10¹⁰ | `2³⁰` | `6,075 Go` (`5,657 GiB`) | **`26,37 Go` (`24,56 GiB`)** | `27,44 Go` (`25,56 GiB`) | `A100` 40/80 Go, `G4` 96 Go, `H100` 80 Go |
| 10¹¹ | `2³¹` | `8,678 Go` (`8,082 GiB`) | **`47,53 Go` (`44,27 GiB`)** | `48,60 Go` (`45,27 GiB`) | `A100` 80 Go, `G4` 96 Go, `H100` 80 Go |
| 1,48 × 10¹¹ | `2³¹` | `12,843 Go` (`11,961 GiB`) | **`53,78 Go` (`50,08 GiB`)** | `54,85 Go` (`51,08 GiB`) | `A100` 80 Go, `G4` 96 Go, `H100` 80 Go |
| 1,9 × 10¹¹ | `3 · 2³⁰` | `16,488 Go` (`15,356 GiB`) | **`76,50 Go` (`71,25 GiB`)** | `77,57 Go` (`72,25 GiB`) | `G4` 96 Go ; 80 Go limite selon `free_bytes` (`J3`) |
| 2,227 × 10¹¹ | `3 · 2³⁰` | `19,326 Go` (`17,999 GiB`) | **`80,76 Go` (`75,21 GiB`)** | `81,83 Go` (`76,21 GiB`) | `G4` 96 Go uniquement |

- **Reconstruction CRT exacte en `uint128`** (fusionnée après la passe inverse de `p₂`, bit à bit identique dans ses deux formes) :
  ```cpp
  // Forme optimisée (aucune pré-réduction car r2 < p2 < p1 ; multiplicateur 31 bits exact) :
  uint64_t diff = (r1 >= r2) ? (r1 - r2) : (r1 + P1 - r2);
  uint64_t k    = mulmod_p1(diff, 0x0000000055555555ULL); // p2^-1 mod p1
  unsigned __int128 x = (unsigned __int128)r2 + (unsigned __int128)k * P2; // exact < P < 2^128

  // Forme canonique équivalente (pré-réduction obligatoire car p1 > p2) :
  // uint64_t r1_m2 = (r1 >= P2) ? (r1 - P2) : r1;
  // uint64_t diff  = (r2 >= r1_m2) ? (r2 - r1_m2) : (r2 + P2 - r1_m2);
  // uint64_t k     = mulmod_p2(diff, 0xfffffffbaaaaaaadULL); // p1^-1 mod p2
  // unsigned __int128 x = (unsigned __int128)r1 + (unsigned __int128)k * P1;
  ```
- **Propagation globale des retenues par `cub::DeviceScan` (Decoupled Look-Back) et signe `±2` de Takahashi** :
  1. **Réduction locale 48 bits** : découper chaque `x_i < 2¹²⁶` en 3 tranches de 48 bits (`c_{0,i} = x_i & (2⁴⁸ − 1)`, `c_{1,i} = (x_i >> 48) & (2⁴⁸ − 1)`, `c_{2,i} = x_i >> 96 < 2³⁰` ; avec `L ≤ N / 2`, `x_{N-1} = 0` et `c_{2, N-2} = 0`). Somme locale `s_i = c_{0,i} + c_{1,i-1} + c_{2,i-2} < 2⁴⁹ + 2³⁰` (et en extension `N = 3 · 2³⁰` avec `L = 3 · 2²⁹` : `x_i < 3 · 2¹²⁵`, `c_{2,i} < 3 · 2²⁹`, `s_i < 2⁴⁹ + 3 · 2²⁹`, préservant les mêmes bornes sur `hi_i` et `d_i`) → `low_i = s_i & (2⁴⁸ − 1)` et `hi_i = s_i >> 48 ∈ {0, 1, 2}`. Somme pré-scan `d_i = low_i + hi_{i-1} ∈ [0, 2⁴⁸ + 1]`. Les indicateurs `G_i = [d_i >= 2⁴⁸]` et `P_i = [d_i == 2⁴⁸ − 1]` sont mutuellement exclusifs (`G_i ∧ P_i = 0`).
  2. **Opérateur associatif non commutatif `CarryOp` (`uint8_t`)** : `bit 0 = P (Propagate)`, `bit 1 = G (Generate)` (`0b00 = Kill`, **`0b01 = Propagate = INIT`**, `0b10 = Generate`). Dans `cub::DeviceScan::ExclusiveScan(d_in, d_out, CarryOp{}, 0x01, num_items)`, `left` désigne les indices inférieurs `[0..i−1]` et `right` l'indice supérieur `i` :
     ```cpp
     struct CarryOp {
         __host__ __device__ __forceinline__
         uint8_t operator()(uint8_t left, uint8_t right) const {
             uint8_t lg = (left  >> 1) & 1u;
             uint8_t lp =  left        & 1u;
             uint8_t rg = (right >> 1) & 1u;
             uint8_t rp =  right       & 1u;
             uint8_t g  = rg | (rp & lg);
             uint8_t p  = rp & lp;
             return static_cast<uint8_t>((g << 1) | p);
         }
     };
     ```
     En mode tuilé (`B_tile = 256`), chaque bloc réduit son résumé `(G_tile, P_tile)` dans `tile_summary[0..T-1]` (`T = ⌈N / 256⌉`), le scan CUB porte sur `T` octets (`≤ 8 MiB` à `N = 2³¹`), puis la passe d'application injecte `c_in = (scan_out[tile] >> 1) & 1u`. Retenue finale `c_out = (CarryOp(scan_out[T - 1], tile_summary[T - 1]) >> 1) & 1u` (ou `CarryOp(scan_out[N - 1], state[N - 1])` en mode non tuilé) ; assertion obligatoire `c_out == 0` sur `a²`.
  3. **Combinaisons linéaires de Takahashi et signe `±2` sur `M = ⌈bitlen(4 S_a + 2) / 64⌉` limbs `uint64_t`** (même `CarryOp`, `sum_i = A[i] + B[i]`, `G_i = [sum_i < A[i]]`, `P_i = [sum_i == UINT64_MAX]`, `INIT = (c_0 == 1) ? 0b10 : 0b01`) :
     - **`F(2k − 1) = S_a + S_c`** : `A = S_a`, `B = S_c`, `INIT = 0b01` (`c_0 = 0`).
     - **`F(2k + 1) = 4 S_a − S_c + 2(−1)ᵏ`** (complément à deux exact mod `2^(64M)` avec `sa4[i] = (S_a[i] << 2) | (i > 0 ? S_a[i-1] >> 62 : 0)` et `inv_sc[i] = ~S_c[i]`) :
       - **Si *k* pair (`+2`)** : les 2 bits bas de `sa4[0]` valent `00` ⇒ poser `sa4[0] |= 2ULL` (zéro retenue), calculer `sa4 + inv_sc + 1` avec `INIT = 0b10` (`c_0 = 1`), assertion `c_out == 1`.
       - **Si *k* impair (`−2`)** : `S_c = c²` est un carré parfait, donc `S_c mod 4 ∈ {0, 1}` et `(~S_c[0]) mod 4 ∈ {2, 3} ⇒ ~S_c[0] ≥ 2` toujours ⇒ poser `inv_sc[0] -= 1ULL` (zéro sous-dépassement garanti mathématiquement), calculer `sa4 + inv_sc + 0` avec `INIT = 0b01` (`c_0 = 0`), assertion `c_out == 1`.
     - **`F(2k) = F(2k + 1) − F(2k − 1)`** : `F(2k + 1) + (~F(2k − 1)) + 1` avec `INIT = 0b10`, assertion `c_out == 1`.
- **Preuve exécutable et non-régression `cuda-ntt` (`IA-R1`, `IA-R3`, `IA-R5`)** : les constantes exactes `p₁`/`p₂`/`g₁`/`g₂`/`ω`, l'identité `INTT(NTT(a)) == a`, l'équivalence bit à bit des deux formes CRT (y compris le bord `r1 >= P2` et `x ∈ {0, P − 1}`), les 27 triplets de `CarryOp` (`0x01`), le complément à deux Takahashi `±2` (`k` pair/impair) et la garde pré-vol `V_alloc,ntt` (**code `4`**) sont vérifiés en tests natifs compilés (`T08`–`T09`) avant les bancs multi-GPU, puis corroborés par concordance déterministe `sha256` contre `cuda-cufft` et `cpu-flint` sur mêmes défis.

### 3.5 Profils matériels Colab et repères de performance (mesurés vs estimés)

| Plateforme / moteur | Statut des temps | *n* = 10⁸ (pur) | *n* = 10⁹ (pur) | *n* = 10¹⁰ (pur) | *n*<sub>max</sub> en mémoire | CU/h communautaire (2 min) |
|---|---|---|---|---|---|---|
| **`FibGo` v5.1.0** (local) | **Mesuré** à 10⁸ | **881,2 ms** Fast Doubling / **825,7 ms** FFT-Based *(2 vCPU, déc. 2026)* ; **193,2 ms** *(v5.0.0, 24 fils, sept. 2026, non comparable)* | *~10–15 s (est.)* | *~150–250 s (est.)* | RAM poste local | `0 CU` (local) |
| **Colab CPU High-RAM** (8 vCPUs, 51 Go) + **`cpu-flint`** | Extrapolé depuis FLINT 1T Zen 3 (`22,0 s` mesuré à 10¹⁰) | ~70–110 ms | ~0,7–1,2 s | ~9–16 s | ~5 × 10¹⁰ (garde `10,5 · S`, 51 Go) ; 10¹¹ exige ≈ 101 Go de RAM hôte | ~0,14 CU/h (~0,005 CU) |
| **Colab `T4` / `L4`** (16 / 24 Go GDDR6) + **`cuda-ntt`** | Estimation analytique | ~5–10 ms | ~35–55 ms | ~335–520 ms *(FP64 bloqué)* | ~3,7 × 10¹⁰ (`T4` et `L4` en `N = 2²⁹`) ; jusqu'à ~5,5 × 10¹⁰ sur `L4` en extension mixte `3 · 2²⁸` (`J3`) | ~1,07–1,71 CU/h (~0,04–0,06 CU) |
| **Colab `A100` 80 Go** (`--high-mem`) + **`cuda-cufft`** | Estimation Roofline HBM | ~5–10 ms | ~19–32 ms | ~155–250 ms | ~2,17 × 10¹⁰ (`N_fft = 2³⁰`, `W_carry` non tuilé ; jusqu'à ~4,0 × 10¹⁰ à `N_fft = 2³¹` selon `workSize` ou avec `SignedCarryOp` tuilé) | ~6,77–7,52 CU/h (~0,23–0,25 CU) |
| **Colab `A100` 80 Go** + **`cuda-ntt`** | Estimation analytique | ~2,5–5 ms | ~12–20 ms | ~120–185 ms | ~1,48 × 10¹¹ (`N = 2³¹`) | ~6,77–7,52 CU/h (~0,23–0,25 CU) |
| **Colab `G4`** (RTX PRO 6000 Blackwell 96 Go) + **`cuda-ntt`** | Estimation analytique | ~2,5–5 ms | ~12–20 ms | ~100–170 ms *(FP64 bloqué)* | **~1,48 × 10¹¹** (`N = 2³¹`) ; **~2,2 × 10¹¹** (`3 · 2³⁰`, `J3`) | ~8,71–8,90 CU/h (~0,29–0,30 CU) |
| **Colab `H100` 80 Go** + **`cuda-cufft`** / **`cuda-ntt`** | Estimation analytique | ~5–10 ms / ~2–4 ms | ~13–24 ms / ~8–14 ms | ~95–160 ms / ~75–120 ms | ~2,17 × 10¹⁰ *(jusqu'à ~4,0 × 10¹⁰ si `workSize`/tuilage)* / ~1,48 × 10¹¹ | ~18,05 CU/h (~0,60 CU) |

> **Règle de remplacement factuel (`IA-R1`, `IA-R3`, `EXT-06`)** : aucune estimation analytique de ce tableau ne peut être publiée comme performance observée dans `README.md` ni servir à trancher `ADR-0002` ou `ADR-0003`. Chaque jalon remplace les estimations par des médianes/p95 mesurées dans `docs/audits/j0..j3`, recoupées par un évaluateur indépendant à contexte vierge contre les sorties brutes `fibaccel bench --out`.

## 4. Format binaire canonique `"FIBC"` v1 et protocole JSONL *commit-then-challenge*

### 4.1 Format binaire canonique `"FIBC"` v1

Représentation unique et déterministe de *F*(*n*) pour tout *n* ≥ 0, avec en-tête de **24 octets** aligné sur 64 bits :

| Décalage (octets) | Taille | Champ | Type / Encodage | Règle normative |
|---|---|---|---|---|
| `0..3` | 4 | `magic` | ASCII fixe `46 49 42 43` | Chaîne littérale `"FIBC"` |
| `4..7` | 4 | `version` | `uint32_le` | Exactement `1` (`01 00 00 00`) |
| `8..15` | 8 | `n` | `uint64_le` | Indice *n* de *F*(*n*) |
| `16..23` | 8 | `bitlen` | `uint64_le` | `0` ssi *F*(*n*) = 0 ; sinon `⌊log₂ F(n)⌋ + 1` |
| `24..24+8L-1` | `8L` | `limbs` | `L = ⌈bitlen / 64⌉` mots `uint64_le` | Ordre **petit-boutiste des mots** (`limbs[0]` poids faible, `limbs[L-1]` poids fort) et **petit-boutiste des octets** dans chaque mot |

- **Règles d'unicité et de rejet** (toute violation détectée par `fibaccel verify` → **code `3`**) :
  1. Si `L > 0`, `limbs[L-1] != 0` et `64 * (L - 1) + bits.Len64(limbs[L-1]) == bitlen` (aucun limb nul en tête).
  2. Taille exacte du flux : `24 + 8 * L` octets où `L = 0` si `bitlen == 0` sinon `(bitlen - 1) / 64 + 1` (calcul sans débordement `uint64`, contrairement à `(bitlen + 63) / 64` qui reboucle pour `bitlen ≥ 2⁶⁴ − 63`, assorti d'une garde de non-débordement sur `24 + 8 * L`), zéro octet résiduel en fin de flux.
  3. `bitlen == 0` ssi `n == 0` (alors `L = 0`, flux exact de 24 octets).
- **Enveloppe optionnelle `zstd` (`--export-bin --zstd`)** : cadre `libzstd` (4 octets magiques RFC 8878 `28 B5 2F FD`, soit `0xFD2FB528` little-endian) avec `ZSTD_c_checksumFlag = 1` (xxHash64). Les limbs binaires ayant une entropie proche de 8 bits/octet, `zstd` produit un ratio ~1,00× et sert au cadrage d'intégrité rapide, non à la compression. Le SHA-256 canonique porte **toujours** sur le flux `"FIBC"` v1 décompressé.
- **Immutabilité et preuve négative (`IA-R4`, `IA-R5`)** : le schéma `"FIBC"` v1 est une **porte à sens unique (*one-way door*)** gelée sur `J0`–`J3` ; les 6 vecteurs dorés ci-dessous sont vérifiés bit à bit par le binaire compilé `fibaccel verify`, et chacune des 3 règles d'unicité ainsi que la corruption/troncature `.zst` sont validées par des tests négatifs prouvant le rejet en **code `3`** (rouge → vert).

#### Vecteurs dorés vérifiés bit à bit (`contracts/`)

| *n* | `bitlen` | `L` | Taille (o) | Hexadécimal complet (cas limites) / SHA-256 canonique `"FIBC"` v1 |
|---|---|---|---|---|
| `0` | `0` | `0` | `24` | Hex : `464942430100000000000000000000000000000000000000`<br>SHA-256 : `67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a` |
| `1` | `1` | `1` | `32` | Hex : `4649424301000000010000000000000001000000000000000100000000000000`<br>SHA-256 : `ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9` |
| `2` | `1` | `1` | `32` | Hex : `4649424301000000020000000000000001000000000000000100000000000000`<br>SHA-256 : `04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e` |
| `10` | `6` | `1` | `32` | SHA-256 : `f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b` |
| `93` | `64` | `1` | `32` | SHA-256 : `09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c` |
| `94` | `65` | `2` | `40` | SHA-256 : `4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc` |

### 4.2 Protocole JSONL *commit-then-challenge* (`< 2 Ko`)

Le dialogue entre l'orchestrateur Go et le worker (`build/fib_flint` ou `build/fib_cuda`) transite par lignes JSON compactes terminées par `\n` (LF, ASCII/UTF-8 pur) sur `stdin`/`stdout`. Aucun autre octet n'est écrit sur `stdout` (les diagnostics vont sur `stderr` ; tout export `--export-bin` écrit dans un fichier séparé, jamais sur `stdout`). Les entiers 64 bits pouvant excéder `2⁵³` (`primes`, `fn_mod_p`, `fnm1_mod_p`) sont encodés en **chaînes décimales ASCII** (`^[0-9]+$`) ; `n`, `bitlen` et `num_limbs` demeurent `< 2⁵³` sur toute la plage exécutable en RAM/VRAM. Chaque ligne fait au plus **2 048 octets**, `\n` compris ; l'orchestrateur lit sous cette borne et traite comme une violation de protocole (**code `3`**) toute ligne plus longue, tout JSON invalide, tout champ manquant ou inconnu, tout `type` inattendu et tout octet hors ligne JSON sur `stdout`.

1. **Message 1 — `COMMIT`** (worker → orchestrateur Go sur `stdout`, ~300 o), émis **avant** toute lecture de `stdin` dès l'engagement linéaire de `(F(n), F(n − 1))` :
   ```json
   {"type":"COMMIT","protocol_version":1,"engine":"cuda-ntt","n":100000000000,"bitlen":69424191362,"num_limbs":1084752991,"sha256":"<64 hex minuscules>","top18_digits":"445029063904865895","mod10e18":"037656499560546875","compute_ms":912.40,"max_roe":null}
   ```
   - `engine` ∈ `{"cpu-flint", "cuda-cufft", "cuda-ntt"}` ; `max_roe` vaut un réel `< 0.40` pour `"cuda-cufft"`, `null` pour `"cpu-flint"` et `"cuda-ntt"`.
2. **Message 2 — `CHALLENGE`** (orchestrateur Go → worker sur `stdin`, ~230 o), émis **uniquement après** pré-validation de `COMMIT` (`bitlen`, `top18_digits`, `mod10e18` contre l'oracle intégré et `FibGo`) :
   ```json
   {"type":"CHALLENGE","protocol_version":1,"primes":["5764607523034235009","6123456789012345773","6891234567890123467","7234567890123456823","7789012345678901279","8123456789012345743","8567890123456789067","9123456789012345697"]}
   ```
   - Exactement **8 nombres premiers distincts** tirés uniformément via `crypto/rand` dans **`[2⁶², 2⁶³)`**, hors `FORBIDDEN_PRIMES` (§ 4.3), par **échantillonnage par rejet** : tirer un entier impair uniforme de l'intervalle, le garder s'il est premier (`big.Int.ProbablyPrime(0)`, exact sous `2⁶⁴`), sinon recommencer. Ce procédé rend tous les premiers équiprobables, hypothèse de la borne du § 4.3 ; la méthode « premier suivant un entier aléatoire » est interdite (biais proportionnel aux écarts entre premiers). Les 8 premiers de l'exemple ci-dessus sont réels (primalité vérifiée le 2026-12-05).
   - **Validation côté worker** : vérifie `len(primes) == 8`, l'appartenance à `[2⁶², 2⁶³)`, l'unicité deux à deux, l'exclusion de `FORBIDDEN_PRIMES`, **et la primalité exacte** de chaque `p_i` par **Miller–Rabin déterministe 64 bits** avec les 7 bases prouvées suffisantes pour tout entier `< 2⁶⁴` (`{2, 325, 9375, 28178, 450775, 9780504, 1795265022}`, Sinclair 2011). Tout défi invalide ou composé est rejeté immédiatement en **code `2`**.
3. **Message 3 — `PROOF`** (worker → orchestrateur Go sur `stdout`, ~475 o) :
   ```json
   {"type":"PROOF","protocol_version":1,"fn_mod_p":["...","...","...","...","...","...","...","..."],"fnm1_mod_p":["...","...","...","...","...","...","...","..."],"cassini_ok":true,"doubling_ok":true,"verify_ms":0.84}
   ```
   - `fn_mod_p[i] = F(n) mod p_i` et `fnm1_mod_p[i] = F(n − 1) mod p_i` (avec `F(−1) = 1` pour *n* = 0), dans `[0, p_i − 1]`. **Règle de non-tautologie** : ces résidus sont obtenus par réduction (Horner `uint128` ou réduction tuilée GPU) des **mêmes tampons de limbs** que ceux hachés dans `sha256` et réduits pour `mod10e18`, jamais par une récurrence modulaire indépendante dans le worker ; sans cette règle, `PROOF` ne prouverait rien sur le résultat calculé.
   - `cassini_ok` : auto-contrôle local vérifiant `((r_n + r_{n-1}) mod p_i) · r_{n-1} − r_n² ≡ (−1)ⁿ (mod p_i)` pour les 8 `p_i`.
   - `doubling_ok` : auto-contrôle local du dernier pas vérifié pendant `i = 0` (avant libération de `(a, c)`) modulo `p_int = 2⁶¹ − 1 = 2 305 843 009 213 693 951` (`true` trivialement pour `n ≤ 93`).
   - **Volume total échangé** : **~1 000 octets** (997 o recalculés `\n` compris sur l'exemple *n* = 10¹¹ ci-dessus : `299 + 229 + 469` o ; tous les champs étant de longueur bornée, le total reste `< 2 Ko`).
   - **Validation souveraine Go** : recalcul indépendant de `(F(n) mod p_i, F(n − 1) mod p_i)` par `fastDoublingModPairUint64` (0 allocation, `< 10 µs` total). Exige l'égalité exacte des 16 résidus + `cassini_ok == true` + `doubling_ok == true` ; tout écart → **code `3`** (`ExitVerifyFailed`). *(L'égalité des 16 résidus implique déjà algébriquement Cassini mod `p_i` ; `cassini_ok`/`doubling_ok` fournissent une détection précoce côté worker.)*
   - **Séquence d'export post-`PROOF` (`--export-bin` / `--export-dec`)** : `compute → COMMIT → CHALLENGE → PROOF + fflush(stdout) → écriture dans <tmp> → exit 0`. L'orchestrateur valide `PROOF` dès sa réception (tuant immédiatement le worker sur échec avant toute conversion décimale ou écriture, et purgeant `<tmp>`), puis attend `exit 0` avant de renommer/streamer `<tmp>` vers la destination finale (§ 5.2).
   - **Modèle de menace, séparation *Builder ≠ Grader* (`IA-R3`) et preuve rouge → vert (`IA-R5`)** : le protocole incarne la séparation structurelle *Builder ≠ Grader* entre le worker natif (qui s'engage par `COMMIT` avant de connaître les 8 défis) et l'orchestrateur Go (qui tire les 8 premiers indépendants et recalcule les 16 résidus sans partager les moteurs). Il détecte les fautes accidentelles (matériel, arrondi FP64, bogue de retenue, corruption mémoire ou de transport) avec la probabilité du § 4.3 ; il ne protège pas contre un worker malveillant qui violerait la règle de non-tautologie — le contrôle indépendant d'un résultat exporté passe par `fibaccel verify`, qui recalcule tout depuis le fichier. Toute modification du contrat JSONL `< 2 Ko` est une *one-way door* (`IA-R4`), et chaque violation (ligne `> 2 048 o`, champ inconnu, octet parasite sur `stdout`, premier composé ou interdit, résidu altéré, `cassini_ok`/`doubling_ok` faux) est gardée par un test d'injection de faute validé rouge → vert (**code `3`** côté `fibaccel`, **code `2`** côté worker sur défi invalide).

### 4.3 Borne probabiliste et liste explicite des 36 premiers interdits (`FORBIDDEN_PRIMES`)

- **Borne probabiliste** : le bassin `[2⁶², 2⁶³)` contient `M ≈ 2⁶² / (63 ln 2) ≈ 1,056 × 10¹⁷` nombres premiers (estimation affinée `1,0636 × 10¹⁷`). Une erreur arbitraire non nulle `D = |F̃(n) − F(n)| < 2^B` admet au plus `m = ⌊B / 62⌋` facteurs premiers dans ce bassin. Sur `k = 8` tirages distincts sans remise :
  ```text
  P_miss <= C(m, 8) / C(M, 8) <= (m / M)^8
  ```
  Avec l'estimation prudente `M ≈ 1,056 × 10¹⁷` (qui sous-estime `M`, donc majore la borne), soit `≤ 1,60 × 10⁻¹⁰⁴` (*n* = 10⁶), `≤ 1,60 × 10⁻⁹⁶` (10⁷), **`≤ 1,60 × 10⁻⁸⁸` (10⁸)**, **`≤ 1,60 × 10⁻⁸⁰` (10⁹)**, **`≤ 1,60 × 10⁻⁷²` (10¹⁰)**, **`≤ 1,60 × 10⁻⁶⁴` (10¹¹)**, **`≤ 1,60 × 10⁻⁵⁶` (10¹²)** — et **strictement `0`** pour tout basculement isolé d'un bit (`D = 2^j` n'a aucun facteur premier impair). Avec `M ≈ 1,0636 × 10¹⁷` (intégrale de `1/ln t` sur l'intervalle), chaque borne tombe à `1,51 × 10⁻ᵏ`.
- **Liste noire explicite (`FORBIDDEN_PRIMES`, 36 premiers)** : bien que `[2⁶², 2⁶³)` soit déjà disjoint de `< 2⁵⁰`, de `2⁶¹ − 1` et de `> 2⁶³`, l'orchestrateur Go et les workers maintiennent explicitement ces 36 premiers interdits (gardés par tests unitaires) :
  1. **2 premiers NTT CUDA 64 bits** : `18446744069414584321` (`p₁`), `18446744056529682433` (`p₂`).
  2. **1 premier interne d'auto-contrôle** : `2305843009213693951` (`p_int = 2⁶¹ − 1`).
  3. **33 premiers `< 2⁵⁰` de FLINT `fft_small`** (`p = k · 2⁴¹ + 1`, `k ∈ [1, 511]`, satisfaisant `fft_small_mulmod_satisfies_bounds(p)` ; les **8 premiers par défaut** de `get_default_mpn_ctx()` sont marqués `[*]`) :
     `6597069766657` (`k=3`), `39582418599937` (`18`), `46179488366593` (`21`), `50577534877697` (`23`), `79164837199873` (`36`), `96757023244289` (`44`), `171523813933057` (`78`), `215504279044097` (`98`), `217703302299649` (`99`), `255086697644033` (`116`), `263882790666241` (`120`), `310062279032833` (`141`), `321057395310593` (`146`), `340848604610561` (`155`), `409018325532673` (`186`), `420013441810433` (`191`), `435406604599297` (`198`), `448600744132609` (`204`), `474989023199233` (`216`), `505775348776961` (`230`), `560750930165761` (`255`), `600333348765697` (`273`), `659706976665601` (`300 [*]`), `699289395265537` (`318 [*]`), `815837627809793` (`371`), `837827860365313` (`381`), `864216139431937` (`393`), `868614185943041` (`395 [*]`), `910395627798529` (`414 [*]`), `1013749720809473` (`461 [*]`), `1022545813831681` (`465 [*]`), `1086317488242689` (`494 [*]`), `1108307720798209` (`504 [*]`).

### 4.4 Calcul exact de `top18_digits`, `mod10e18` et recoupement `FibGo`

- **`top18_digits`** :
  - **Convention exacte** : pour **`0 ≤ n ≤ 87`** (`≤ 18` chiffres décimaux : `F(87) = 679891637638612258` a 18 chiffres ; `F(88) = 1100087778366101931` est le premier terme à 19 chiffres), chaîne décimale exacte sans zéro de tête (`"0"`, `"1"`, `"55"`, …) ; pour **`n ≥ 88`**, les **18 premiers chiffres décimaux significatifs par troncature** (`decimal(F(n))[:18]`, sans arrondi).
  - **Calcul côté worker en *O*(1) à partir des limbs produits** *(jamais recalculé depuis Binet côté worker, afin d'engager les bits de poids fort calculés)* :
    1. Si `bitlen ≤ 128` (**`0 ≤ n ≤ 186`** : `F(186)` a 128 bits, `F(187)` en a 129) : conversion exacte `uint128` → décimal ASCII, tronquée à 18 caractères.
    2. Si `bitlen > 128` (`n ≥ 187`) : extraire les 128 bits de poids fort `(hi, lo) = floor(F(n) / 2^(bitlen − 128))` depuis `limbs[L-1..L-3]`, encadrer `x_lo = (2⁶⁴·hi + lo)·2^(bitlen−128) ≤ F(n) < (2⁶⁴·hi + lo + 1)·2^(bitlen−128) = x_hi` en arithmétique d'intervalles à arrondi dirigé (`MPFR` dans `cpu-flint`, table statique `10^(2^j)` 256 bits `j ∈ [0, 39]` dans `cuda`), aligner `e = ⌊log₁₀ F(n)⌋` et encadrer `[m_lo, m_hi) = [x_lo / 10^(e−17), x_hi / 10^(e−17))`. Si `⌊m_lo⌋ == ⌈m_hi⌉ − 1` (l'intervalle semi-ouvert ne contient qu'un candidat ; probabilité d'échec ≈ 6 × 10⁻²¹ avec 128 bits), formater `%018llu` ; sinon élargir l'extraction à 256 puis 512 bits de poids fort en augmentant conjointement la précision d'intervalle (`≥ 320` puis `≥ 576` bits sous `MPFR` / table `10^(2^j)`, ou repli exact direct après 256 bits dans `cuda`, toujours *O*(1)) ; si l'ambiguïté persiste, repli exact par la division `F(n) / 10^(e−17)` (coût *O*(*M*(*B*) log *B*), événement journalisé sur `stderr`), jamais de troncature devinée.
  - **Recoupement côté orchestrateur Go** : calcul exact pour `n < 100` ; formule de Binet en `big.Float` (précision initiale **320 bits**, `x = n log₁₀ φ − ½ log₁₀ 5 ⇒ ⌊10^({x} + 17)⌋`) pour `n ≥ 100` (`> 41` chiffres exacts, soit `> 23` chiffres de garde au-delà des 18 chiffres, car `φ⁻²ⁿ < 10⁻⁴¹`). **Piège** : `math/big` ne fournit ni `Log` ni `Exp` ; `internal/oracle` implémente `ln` et `exp` en `big.Float` (réduction d'argument et série, précision de travail initiale ≥ 320 bits) et encadre le résultat par arithmétique d'intervalles. Si l'encadrement chevauche une frontière entière, doubler la précision jusqu'à 4 096 bits ; au-delà, sortir en **code `4`** plutôt que conclure. Validation : égalité avec la conversion exacte `big.Int` sur les 26 cas de `fibonacci_golden.json` et avec la colonne `top18_digits` de la table du § 3.1.
- **`mod10e18`** :
  - **Convention exacte** : `F(n) mod 10¹⁸` formaté en **18 chiffres décimaux ASCII avec zéros de tête (`%018llu`)**, identique à l'octet près à `../FibGo/fibcalc -n <N> -last-digits 18 -q -machine`.
  - **Calcul côté worker en *O*(*L*) sur les limbs canoniques** (Horner `uint128` CPU ou réduction tuilée GPU avec `R64 = 2⁶⁴ mod 10¹⁸ = 446 744 073 709 551 616`) :
    ```cpp
    constexpr uint64_t MOD18 = 1000000000000000000ULL;
    constexpr uint64_t R64   = 446744073709551616ULL; // 2^64 mod 10^18
    uint64_t acc = 0;
    for (int64_t i = num_limbs - 1; i >= 0; --i) {
        acc = (uint64_t)(((__uint128_t)acc * R64 + (limbs[i] % MOD18)) % MOD18);
    }
    ```
    Aucun débordement intermédiaire (`acc * R64 < 10³⁶ < 2¹²⁰ < 2¹²⁸`).
  - **Recoupement Go** : égalité stricte contre `fastDoublingModUint64(n, 10¹⁸)` **et** (sauf `--no-fibgo`) contre `fibcalc -n <N> -last-digits 18 -q -machine`. Les congruences de Pisano `π(10^K) = 15 · 10^(K−1)` (`K ≥ 3`) et la divisibilité `F(m) ∣ F(km)` sont exercées en suite de tests.

## 5. Contrat complet de la CLI `fibaccel`

`fibaccel` est un binaire Go 1.26+ autonome compilé par `go build` (**jamais** invoqué par `go run` dans les tests de contrat, car `go run` substitue le code de sortie `1` et pollue `stderr`). L'analyse des arguments est écrite **à la main** de façon déterministe (même discipline que `FibPolyglotte/PRD.md` § 4).

### 5.1 Grammaire et validation stricte de `N`

1. **Pré-règle prioritaire** : si le premier argument vaut exactement `--help` ou `-h` (quels que soient les arguments suivants), l'usage racine va sur `stdout`, code `0`. Si le premier argument est une sous-commande valide (`run`, `verify`, `bench`, `colab`) et qu'un argument suivant placé avant tout `--` vaut `--help` ou `-h`, l'usage de cette sous-commande va sur `stdout`, code `0`, quels que soient les autres arguments (y compris ex. `fibaccel colab badaction --help` ; en revanche, tout premier argument invalide suivi de `--help`, ex. `fibaccel --bogus --help` ou `fibaccel foo --help`, sort en **code `2`**). Au niveau racine uniquement, `--version` ou `-V` exige une arité exacte de 1 (tout argument supplémentaire → **code `2`**) et écrit `fibaccel <version> (<commit>)\n` sur `stdout`, code `0`.
2. **Sous-commandes** : le premier argument (hors aide/version) doit être exactement l'une des quatre sous-commandes : `run`, `verify`, `bench`, `colab`. Absence d'argument ou sous-commande inconnue → **code `2`**.
3. **Options** : formes `--opt VAL` et `--opt=VAL` pour les options à valeur ; drapeaux booléens `--flag` (`-q` alias de `--quiet`). Options et arguments positionnels peuvent apparaître dans n'importe quel ordre avant `--` ; après `--`, tous les arguments sont positionnels. Chaque occurrence d'une option répétée doit être valide (sinon code `2`) ; la dernière gagne. Valeur manquante ou vide sur option à valeur → code `2`. Tout argument inconnu commençant par `-` (dont `-1`) avant `--` → code `2`.
4. **Validation stricte de `N`** : chaque indice `N` positionnel doit correspondre octet par octet à **`^[0-9]+$`** (chiffres ASCII `0`–`9` uniquement) **avant toute conversion**. Les zéros de tête sont permis (`007` → `7`). Sont rejetés en **code `2`** : `""`, `+5`, `-1`, `1_000`, `1,000`, `0x10`, `1e8`, `" 5 "`, chiffres non ASCII (`٣`), saut de ligne final, et tout débordement `uint64` (`> 18446744073709551615`). Les cas limites `0`, `1` et `2` sont valides.
5. **Arité positionnelle** : `run` exige exactement 1 `N`, `verify` exactement 1 chemin, `bench` au moins 1 `N`, et `colab` exactement 1 action parmi `status`, `usage`, `stop-all` et `doctor` ; tout manque ou surplus → **code `2`**.

Texte d'usage racine (identique à l'octet près sur `stdout` avec `--help` / `-h`) :

```text
usage: fibaccel run [OPTIONS] N
       fibaccel verify [OPTIONS] <file.fibc>
       fibaccel bench [OPTIONS] N [N...]
       fibaccel colab <status|usage|stop-all|doctor> [OPTIONS]
       fibaccel --help | -h
       fibaccel --version | -V
```

### 5.2 Sous-commandes et options normatives

#### 1. `fibaccel run [OPTIONS] N`

Calcule *F*(*N*) sur la cible et le moteur demandés, exécute obligatoirement le protocole *commit-then-challenge* (`< 2 Ko`, 8 premiers 64 bits disjoints) et le recoupement `mod10e18` contre `FibGo` (sauf `--no-fibgo` ; aucune parité SHA-256 complète dans `run`), exporte le fichier demandé uniquement après validation complète de `PROOF`, puis libère toute session Colab créée (sauf `--keep`).

| Option | Valeurs / Type | Défaut | Règles et contraintes |
|---|---|---|---|
| `--target` | `local\|colab` | `local` | Défaut `local` : 0 CU consommée sans demande explicite. |
| `--engine` | `auto\|cpu-flint\|cuda-cufft\|cuda-ntt` | `auto` | `auto` → `cpu-flint` si `local` ou `--accelerator cpu` ; sur GPU : en `J0` (avant livraison de `J1`/`T06`), refus pré-vol en **code `4`** (0 CU) ; en `J1` (`T06`–`T08`), résout à `cuda-cufft` (avec ses gardes FP64) ; dès `J2` (`T09`), résout à `cuda-ntt`. `--engine cuda-*` avec `--target colab --accelerator cpu` → code `2`. Les contraintes de moteur des autres options (`--threads`, `--allow-slow-fp64`, `--remote-build`, `--export-dec`) portent sur le **moteur effectif**, après résolution de `auto`. |
| `--accelerator` | `cpu\|T4\|L4\|A100\|G4\|H100` | `cpu` *(si `colab`)* | **Sensible à la casse** (toute autre valeur ou casse → code `2`). Interdit avec `--target local` (code `2`). |
| `--high-mem` | bool | `false` | Interdit avec `--target local` (code `2`). Sur `L4` (forme unique), avertissement sur `stderr` puis ignoré comme `google-colab-cli`. |
| `--session` | `NAME` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`) | auto (`fibaccel-<6hex>`) | Interdit avec `--target local` (code `2`). Si `NAME` existe déjà, `fibaccel` la réutilise et ne la détruit jamais ; sinon il la crée sous ce nom et la détruit en fin de commande, sauf `--keep`. |
| `--keep` | bool | `false` | Interdit avec `--target local` (code `2`). Conserve la session créée pour appels chauds ultérieurs. |
| `--threads` | entier `>= 0` | `0` *(auto)* | Applicable à `cpu-flint` (`0` = auto § 3.2). Interdit si le moteur effectif n'est pas `cpu-flint` (code `2`). |
| `--allow-slow-fp64` | bool | `false` | Lève la garde FP64 (`perfRatio > 8`) de `cuda-cufft` sur `T4`/`L4`/`G4` ; interdit si le moteur effectif n'est pas `cuda-cufft` (code `2`). Sans ce drapeau : rejet pré-vol **code `2`** (0 CU) sur `--accelerator T4\|L4\|G4` **et** vérification côté GPU (code `4`). |
| `--timeout` | durée Go `> 0` (ex. `15m`) | `15m` | Délai mur global côté orchestrateur Go (sous `bench`, appliqué à la phase provisioning/déploiement `colab new` + `deploy` ainsi qu'à chaque exécution individuelle, de chauffe ou mesurée). `fibaccel` pilote `colab ssh` via ce délai Go et la variable `COLAB_CLI_REQUEST_TIMEOUT` pour le provisioning HTTP (ne jamais passer `--timeout 0` à `colab ssh` ; `--timeout 0` ou un entier positif, à valider en `EXT-02`, ne concerne que `colab exec`/`run`). |
| `--remote-build` | bool | `false` | Compile les sources CUDA sur la VM Colab (`nvcc -arch=native`) au lieu d'envoyer le fatbinary local. Interdit avec `--target local` ou `--engine cpu-flint` (code `2`). |
| `--export-bin` | `PATH` | vide | Exporte le flux `"FIBC"` v1 sur disque uniquement après validation complète de `PROOF` (séquence worker § 4.2 : `PROOF + fflush` → écriture `<tmp>` → `exit 0`) : en `--target local`, `fibaccel` valide `PROOF`, attend `exit 0` et renomme atomiquement `<tmp>` vers `PATH` (ou tue le worker et supprime `<tmp>` sur échec) ; en `--target colab`, même validation puis streaming via `colab ssh -s <name> -- cat <tmp> </dev/null` sans PTY vers un temporaire local renommé atomiquement, suivi d'un `rm -f <tmp>` distant exécuté en `defer` sous `context.WithoutCancel` (essentiel sur `--keep` ou session réutilisée). |
| `--zstd` | bool | `false` | Exige `--export-bin` (sinon code `2`). Encapsule `"FIBC"` v1 dans un cadre `libzstd` avec somme xxHash64 (`ZSTD_c_checksumFlag = 1`). |
| `--export-dec` | `PATH` | vide | Exporte *F*(*N*) en décimal ASCII via `cpu-flint` (`radix` depuis `mpn`), avec la même séquence post-`PROOF` et la même atomicité que `--export-bin` (le worker ne lance la conversion décimale vers `<tmp>` qu'après `PROOF + fflush` ; renommage atomique local ou streaming Colab + `rm -f <tmp>` sous `WithoutCancel` ; tué et supprimé sur échec). Interdit si le moteur effectif n'est pas `cpu-flint` (code `2`). Combinable avec `--export-bin` uniquement sous `--engine cpu-flint` et vers deux chemins distincts (chemins identiques → code `2`). |
| `--fibgo-bin` | `PATH` | auto | Binaire `FibGo` invoqué **toujours en local**, jamais sur la VM : pour `mod10e18` (`-n <N> -last-digits 18 -q -machine`) et, sous `verify --parity` seulement, pour la parité SHA-256 (`-n <N> -algo fast -q -machine`). Résolution auto : `<racine FibAccel>/../FibGo/fibcalc(.exe)`, la racine étant le parent du dossier `build/` qui contient `fibaccel`. Hors d'un dossier `build/` (ex. `t.TempDir()`) ou si le binaire résolu est introuvable, sans `--fibgo-bin` ni `--no-fibgo` → **code `4`**, avec un message qui nomme `--fibgo-bin` et `--no-fibgo`. Combiner `--fibgo-bin` et `--no-fibgo` → **code `2`**. |
| `--no-fibgo` | bool | `false` | Désactive le recoupement externe par `fibcalc` (l'oracle modulaire 64 bits intégré et les 8 défis premiers restent **toujours** obligatoires). Interdit avec `--fibgo-bin` (code `2`). |
| `--colab-config` | `PATH` | défaut CLI | Propagé à `colab --config PATH` pour isoler l'état local entre exécutions parallèles. Interdit avec `--target local` (**code `2`**). |
| `--json` | bool | `false` | Écrit un unique objet JSON canonique sur `stdout` (`schema_version: 1`). |
| `--quiet`, `-q` | bool | `false` | Supprime les lignes de progression `[fibaccel]` sur `stderr` (conserve `stdout` et les erreurs fatales). |

#### 2. `fibaccel verify [OPTIONS] <file.fibc>`

Validation hors-ligne (**0 CU**) d'un fichier `"FIBC"` v1 ou `.fibc.zst` (détection automatique par les 4 octets magiques RFC 8878 `28 B5 2F FD`, soit `0xFD2FB528` little-endian) : vérifie les 3 règles d'unicité d'en-tête et de taille (§ 4.1), recalcule `sha256`, `top18_digits`, `mod10e18`, rejoue 8 défis premiers 64 bits disjoints contre l'oracle modulaire intégré, et recoupe `FibGo` (sauf `--no-fibgo`). Sous contrainte 0 dépendance Go, la décompression `.fibc.zst` invoque `zstd -dc`, avec repli sur `build/fib_flint --decompress-zstd` (§ 3.2) **uniquement sur `exec.ErrNotFound`** (jamais sur corruption) ; si aucun outil de décompression n'est disponible → **code `4`**. Options : `--parity` (parité SHA-256 complète contre `FibGo` pour *N* ≤ 10⁸ ; combiner `--parity` avec `--no-fibgo` ou sur *N* > 10⁸ → **code `2`**), `--fibgo-bin PATH`, `--no-fibgo`, `--json`, `--quiet`/`-q`. Fichier introuvable, répertoire ou inaccessible à l'ouverture → **code `2`** ; erreur d'E/S en cours de lecture → **code `4`** ; corruption (y compris cadre `.zst` tronqué ou somme xxHash64 invalide) ou divergence mathématique → **code `3`**.

#### 3. `fibaccel bench [OPTIONS] N [N...]`

Campagne reproductible sur un ou plusieurs indices `N` (chacun validé `^[0-9]+$`), exécutée **strictement en série** dans **une seule session chaude** sur Colab : `--warmup W` (défaut `1`, `>= 0`), `--runs R` (défaut `5`, `>= 1`), statistiques `min`, `median` (`sorted[R/2]` si `R` impair, moyenne des deux centraux si `R` pair), `p95` (*nearest-rank* `sorted[⌈0,95 · R⌉ − 1]`, indexé à partir de 0 : vaut `sorted[0]` pour `R = 1` et `max` pour `R = 5`) et `max` sur `compute_ms` et `wall_ms`, relevé `colab usage` avant/après, export optionnel `--out PATH` (format d'audit aligné sur `FibGo/docs/audits/`). Accepte les options de ciblage/moteur de `run` (`--target`, `--engine`, `--accelerator`, `--high-mem`, `--session`, `--keep`, `--threads`, `--allow-slow-fp64`, `--timeout`, `--remote-build`, `--fibgo-bin`, `--no-fibgo`, `--colab-config`, `--json`, `--quiet`/`-q`), à l'exclusion de `--export-bin`, `--zstd` et `--export-dec`.

#### 4. `fibaccel colab <status|usage|stop-all|doctor> [OPTIONS]`

- `colab status [--colab-config PATH] [--json] [--quiet|-q]` : exécute `colab --auth=adc sessions` + `status` (**0 CU**), liste les sessions actives et signale tout endpoint orphelin `[?]`.
- `colab usage [--colab-config PATH] [--json] [--quiet|-q]` : exécute `colab --auth=adc usage` (**0 CU**), expose solde CU, taux horaire agrégé et nombre d'affectations actives.
- `colab stop-all [--yes] [--colab-config PATH] [--json] [--quiet|-q]` : en mode interactif (TTY), demande confirmation sauf si `--yes` est passé (un refus `n`/EOF sort proprement en **code `0`** sans rien arrêter, `stopped: []`). **Hors TTY (scripts, pipelines, agents), `--yes` est strictement obligatoire ; son omission sort immédiatement en code `2` sans arrêter aucune session.** Une fois confirmé, appelle `colab --auth=adc stop --all`, libère ensuite chaque endpoint orphelin `[?]` restant via `colab --auth=adc stop -s <endpoint>`, puis vérifie que `colab --auth=adc sessions` est vide.
- `colab doctor [--check-mcp] [--colab-config PATH] [--json] [--quiet|-q]` : audit complet **0 CU** contrôlant : (1) `wsl` + Ubuntu 24.04 sous Windows (ou environnement Linux/WSL natif lorsque `runtime.GOOS == "linux"`), (2) binaire `colab` dans WSL et version, (3) clé SSH `id_ed25519.pub` ou `id_ecdsa.pub` (alerte si seule `id_rsa` existe), (4) `colab --auth=adc whoami` et présence exacte des 4 scopes (`openid`, `cloud-platform`, `userinfo.email`, `colaboratory`), (5) `colab --auth=adc sessions` et `usage`, (6) outils de build WSL (`gcc`, `nvcc` si présent). Avec `--check-mcp`, vérifie en plus la présence de `uvx` côté Windows et de la clé `"colab-mcp"` dans `%USERPROFILE%\.gemini\config\mcp_config.json` (résolu via `os.UserHomeDir()`, ex. `C:\Users\agbru\.gemini\config\mcp_config.json`) **sans jamais lire ni afficher d'autres clés ou secrets** ; hors Windows (`runtime.GOOS != "windows"`), résout le profil Windows via `cmd.exe`/`wslpath` + `uvx.exe` ou retourne un contrôle explicite invitant à exécuter `build/fibaccel.exe colab doctor --check-mcp` sous Windows (sans jamais lire `/home/<user>`).

### 5.3 Sorties `stdout`/`stderr`, schéma `--json` et hors-contrat

- **Encodage et fins de ligne** : `stdout` et `stderr` utilisent exclusivement `\n` (LF) sur toutes les plateformes (Windows compris), sans séquence ANSI ni BOM. Les nombres décimaux utilisent toujours le point `.` (indépendant de la locale `fr-CA`).
- **`stdout` mode humain (défaut)** : lignes `clé=valeur` déterministes. Sur `run` : `n`, `engine`, `target`, `accelerator`, `verified`, `bitlen`, `num_limbs`, `sha256`, `top18_digits`, `mod10e18`, `max_roe`, `cassini_ok`, `doubling_ok`, `fibgo_cross_check`, `compute_ms`, `verify_ms`, `wall_ms`, `cu_delta`.
- **`stdout` mode `--json`** : unique objet JSON valide suivi de `\n`, harmonisé avec `COMMIT`/`PROOF` (§ 4.2) :
  - Sur `run` : `schema_version` (`1`), `n`, `engine`, `target`, `accelerator` (`"local"` sous `--target local`, sinon `"cpu"`/`"T4"`/`"L4"`/`"A100"`/`"G4"`/`"H100"`), `bitlen`, `num_limbs`, `sha256`, `top18_digits`, `mod10e18`, `max_roe`, `verified`, `challenge_primes_count` (`8`), `cassini_ok`, `doubling_ok`, `fibgo_cross_check` (`true`, ou `null` sous `--no-fibgo`), `compute_ms`, `verify_ms`, `wall_ms`, `cu_delta` (`>= 0`, CU consommées ; `0` sous `--target local`).
  - Sur `verify` : `schema_version` (`1`), `file`, `n`, `bitlen`, `num_limbs`, `sha256`, `top18_digits`, `mod10e18`, `verified`, `challenge_primes_count` (`8`), `fibgo_cross_check` (`true|null`), `parity_ok` (`true` avec `--parity`, sinon `null`), `verify_ms`.
  - Sur `bench` : `schema_version` (`1`), `engine`, `target`, `accelerator` (`"local"` ou accélérateur Colab), `warmup`, `runs`, `cu_before` (`null` sous `--target local`), `cu_after` (`null` sous `--target local`), `cu_delta` (`0` sous `--target local`), et `results`, tableau d'objets `{n, verified, compute_ms: {min, median, p95, max}, wall_ms: {min, median, p95, max}}` dans l'ordre des `N` fournis.
  - Sur `colab status|usage|stop-all|doctor` : `schema_version` (`1`), `action`, puis respectivement `sessions` (`[{name, accelerator, orphan}]`), `cu_balance` / `cu_rate_per_hour` / `active_assignments`, `stopped` (noms libérés) et `remaining` (vide exigé), ou `checks` (`[{id, ok, detail}]` : 6 contrôles, plus `colab-mcp` sous `--check-mcp`).
- **`stdout` mode humain hors `run`** : mêmes champs et valeurs nulles (`null`) que `--json`, en lignes `clé=valeur` ; pour `bench`, une ligne par `N` préfixée `n=<N>` ; pour `doctor`, une ligne `check=<id> ok=<true|false> detail=<texte ASCII>` par contrôle.
- **`stderr` et erreurs** : progression préfixée `[fibaccel] ...` (coupée par `-q`). Sur toute erreur (`code != 0`), **`stdout` reste strictement vide** — à l'exception explicite de `colab doctor` (échec d'un contrôle) et `colab stop-all` (`remaining` non vide) qui, sur **code `4`**, émettent leur rapport structuré (`checks` / `remaining`, humain ou `--json`) sur `stdout` afin que le diagnostic reste exploitable (les erreurs d'usage **code `2`** laissent toujours `stdout` strictement vide) — et `stderr` reçoit exactement une ligne finale préfixée `fibaccel: <message>\n` (pas de panique, pas de trace de pile, pas de texte d'usage recopié).
- **Hors contrat** (aligné sur `FibPolyglotte/PRD.md` § 4) : `stdout` fermé au lancement ou en cours d'écriture (`EPIPE`), flux ouvert dont l'écriture échoue (`/dev/full`, `ENOSPC`), limites OS (`ulimit`), ordre d'entrelacement sur flux fusionné (`2>&1`). **Exception dans le contrat** : un `stderr` fermé au lancement (`2>&-`) ne modifie ni `stdout` ni le code de sortie.

### 5.4 Codes de sortie (`0, 2, 3, 4, 5`)

| Code | Constante Go | Signification normative | Exemples déclencheurs |
|---|---|---|---|
| **`0`** | `ExitOK` | Succès complet | Calcul + certificat validés ; `verify`, `bench`, `colab`, `--help`, `--version` réussis |
| **`2`** | `ExitUsage` | Erreur d'usage ou de configuration statique (**0 CU consommée**) | Option inconnue, valeur manquante, `N` hors `^[0-9]+$` ou débordement `uint64`, `--target local --accelerator A100`, `--engine cuda-cufft --accelerator T4` sans `--allow-slow-fp64`, `colab stop-all` sans `--yes` hors TTY, fichier `verify` absent |
| **`3`** | `ExitVerifyFailed` | Échec d'exactitude ou discordance (aligné sur `FibGo` et `FibPolyglotte`) | Divergence `COMMIT` (`bitlen`, `top18_digits`, `mod10e18`), échec d'un des 8 défis `PROOF`, `cassini_ok`/`doubling_ok` faux, `maxROE >= 0,40` irrécupérable (`cuda-cufft`), `"FIBC"` v1 corrompu ou divergence SHA-256 |
| **`4`** | `ExitInfra` | Erreur d'infrastructure, d'authentification, de transport ou de capacité matérielle | WSL/`colab`/clé `ed25519`/ADC 4 scopes absent ; HTTP `400`/`401`/`403`/`404`/`412 TooManyAssignmentsError`/`429`/`502` ; erreur SSH (`255`) ou jeton proxy expiré ; refus pré-allocation RAM/VRAM (avant OOM) ou GPU FP64 bridé détecté ; échec compilation distante `nvcc` |
| **`5`** | `ExitTimeoutOrCanceled` | Expiration du délai (`--timeout`) ou interruption par signal (`SIGINT`/`SIGTERM`) | Délai mur global dépassé ; `Ctrl+C` (`SIGINT`) ou `SIGTERM` (après exécution garantie du nettoyage Colab) |

Tout autre code (ex. `1`) signale une défaillance interne non prévue hors contrat.

**Correspondance des codes des workers** (`build/fib_flint`, `build/fib_cuda` ; codes internes, jamais renvoyés tels quels par `fibaccel`) :

| Issue du worker | Code `fibaccel` | Justification |
|---|---|---|
| `0` après validation complète de `PROOF` | `0` | Succès |
| `2` (`CHALLENGE` invalide ou composé) | `3` | Violation de protocole : seuls un bogue ou une altération de l'orchestrateur la produisent, jamais une erreur d'usage |
| `3` (`maxROE` irrécupérable, assertion de retenue, auto-contrôle faux) | `3` | Échec d'exactitude |
| `4` (garde RAM/VRAM, GPU FP64 bridé, erreur CUDA/FLINT) | `4` | Infrastructure ou capacité |
| JSONL invalide, octets parasites sur `stdout`, ou sortie `0` sans `PROOF` complet | `3` | Violation de protocole |
| Tout autre code ou mort par signal (`SIGSEGV`, OOM killer, etc.) | `4` | Défaillance native, diagnostic sur `stderr` |
| Worker interrompu par `fibaccel` sur `--timeout` ou sur signal reçu | `5` | Expiration ou annulation |

### 5.5 Garanties anti-fuite de Compute Units (`SessionGuard` / signaux)

1. **Pré-vol intégral avant allocation** : aucune commande `colab new` n'est lancée avant la validation syntaxique complète, le contrôle des prérequis locaux (`wsl`, `colab`, `ed25519`, 4 scopes) et les gardes statiques (`--engine`/`--accelerator`).
2. **`SessionGuard` idempotent armé avant allocation** : pour toute session `<name>` que `fibaccel` s'apprête à créer (hors `--session` préexistante réutilisée et hors `--keep`), `SessionGuard` enregistre `<name>` et arme `defer guard.Close()` (protégé par `sync.Once`) **avant** d'appeler `colab --auth=adc new -s <name>`, afin qu'une interruption (`SIGINT`/`SIGTERM`/`--timeout`) en plein provisioning (10–60 s+) déclenche tout de même l'arrêt et évite une VM orpheline `[?]` ; `guard.Close()` tolère proprement l'erreur « session inexistante » si la VM n'a jamais été créée.
3. **Signaux et contexte détaché** : le point d'entrée utilise `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`. Sur signal, erreur, expiration `--timeout` ou `panic` récupéré au sommet, `guard.Close()` s'exécute sous `context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)` afin que l'arrêt de la session (`wsl -e bash -lc 'colab --auth=adc stop -s <name>'` sous Windows, ou `colab --auth=adc stop -s <name>` directement sous Linux/WSL) aboutisse même après annulation du contexte parent.
4. **Visibilité d'échec résiduel** : si `colab stop` échoue (coupure réseau totale ou `SIGKILL`), un message explicite sur `stderr` nomme `<name>` et la commande de rattrapage `fibaccel colab stop-all --yes`.
5. **Transport SSH et jeton proxy 1 h** : toute commande `colab ssh -s <name> -- ...` sans `stdin` utile (téléchargement `cat <tmp>`, `rm -f`, sondes) redirige `</dev/null` afin d'éviter tout PTY ; le déploiement binaire (`< build/...`) et le dialogue JSONL (`CHALLENGE` sur `stdin`) connectent `stdin` via un tube Go (`StdinPipe`, sans PTY tant que `stdin` n'est pas un TTY, flux exact à l'octet près). En campagne `bench` longue (`> 45 min`), chaque exécution est une commande SSH courte afin que `State.get_session()` renouvelle automatiquement le jeton proxy entre deux appels.
6. **Verrou de porte à sens unique financière (`IA-R4`)** : toute allocation de VM Colab et toute dépense de Compute Units relèvent d'une *one-way door* (§ 8.1). Le défaut `--target local` garantit `0 CU` sans opt-in explicite ; le budget cumulé est soumis aux plafonds jalons (`0,50 / 5,00 / 12,00 / 7,50 CU`), à un seuil d'alerte exigeant une validation humaine à **`25,00 CU`** et à un arrêt dur à **`30,00 CU`** ([`PLAN.md`](PLAN.md) § 5.3). Aucun agent ne peut boucler automatiquement sur un échec d'infrastructure Colab ni exécuter `colab stop-all` hors TTY sans `--yes`.

### 5.6 Carte des fonctionnalités et parcours utilisateur réel (*Feature Map*, `IA-R2`)

Les tests unitaires et la compilation Go/C/CUDA ne suffisent pas à prouver que la CLI réalise l'intention attendue d'un utilisateur réel (`IA-R2`, repère `t=252s`). Le fichier versionné **`contracts/feature_map.md`** tient donc l'inventaire normatif, orienté utilisateur, de tous les parcours observables à exercer de bout en bout sur le **binaire compilé réel** `build/fibaccel(.exe)` (jamais via `go run` ni via mocks seuls) :

| Domaine de parcours | Exécution minimale requise sur binaire compilé | Coût CU | Observables obligatoires (`IA-R1`, `IA-R2`) | Jalon |
|---|---|---|---|---|
| **CLI noyau & erreurs** | `--help`, `--version`, `run` invalides (`+5`, `-1`, `1_000`, `1e8`, débordement `uint64`), flux `stderr` fermé (`2>&-`) | `0 CU` | `stdout` LF/ASCII exact, `stdout` vide sur erreur, une ligne `fibaccel: ...` sur `stderr`, codes `0` et `2` | `J0` (`T01`) |
| **Vérification `"FIBC"` v1** | `verify` sur les 6 vecteurs `contracts/fib_*.fibc`, sur `.fibc.zst`, avec `--parity`, sur fichier corrompu/tronqué et sur chemin absent | `0 CU` | `verified=true` / `parity_ok=true` (code `0`), rejet corruption/troncature (code `3`), fichier absent (code `2`), schéma `--json` v1 | `J0` (`T02`) |
| **Colab pré-vol & sécurité** | `colab doctor`, `colab doctor --check-mcp`, `colab status`, `colab usage`, `colab stop-all` hors TTY sans `--yes`, refus pré-vol `cuda-cufft` sur `T4`/`L4`/`G4` | `0 CU` | Contrôles `checks` au vert, **0 secret tiers** dans `stdout`/`stderr`, refus hors TTY et FP64 bridé en code `2` | `J0` (`T03`), `J1` (`T06`) |
| **Calcul local & exports** | `run --target local --engine cpu-flint` sur `n ∈ {0, 1, 2, 93, 94, 1000, 10⁶}`, `--json`, `-q`, `--export-bin --zstd` + `verify`, `--export-dec` | `0 CU` | Certificat `< 2 Ko` (`sha256`, `top18_digits`, `mod10e18`, `cassini_ok`, `doubling_ok`), parité `FibGo`, fichier exporté validé par `verify` | `J0` (`T04`) |
| **Banc local (`bench`)** | `bench --target local --warmup 1 --runs 3 1000 10000 --json --out <tmp>` | `0 CU` | Statistiques `min`/`median`/`p95`/`max` non nulles, `cu_delta=0`, export d'audit valide | `J0` (`T05`) |
| **Parcours Colab opt-in** | `make check-colab-smoke`, campagnes `bench` GPU `J1`/`J2`, certificat `10¹¹` et export streamé `verify --parity` (`10⁸`) en `J3` | Opt-in borné | Certificats réels + audits `j0`–`j3`, `cu_delta >= 0`, **`0` session orpheline** avant/après (`colab sessions`) | `J0`–`J3` (`T05`, `T07`, `T10`, `T11`) |

Chaque entrée de `contracts/feature_map.md` (créé en `T01`, enrichi en `T02`–`T12`) précise la commande exacte, les préconditions, la sortie observable attendue et le jalon d'activation. Ces parcours sont rejoués à l'identique par le skill persistant `fibaccel-verify` (§ 7.4) et consignés dans le dossier de preuve de chaque ticket et jalon.

## 6. Organisation du dossier `FibAccel/`, build, dépendances et portes qualité

### 6.1 Arborescence exacte

```text
Fibonacci/
├── FibGo/                          # Existant — intact (oracle fibcalc & fibonacci_golden.json)
├── FibPolyglotte/                  # Existant — intact
└── FibAccel/                       # Sous-projet autonome
    ├── PRD.md                      # Présente spécification normative
    ├── PLAN.md                     # Plan d'exécution opérationnel (J0 à J3)
    ├── README.md                   # Démarrage, architecture, mesures vérifiées
    ├── CONTEXT.md                  # Index de contexte minimal et vocabulaire par vague (jamais dépotoir de règles en prose, IA-R5)
    ├── Makefile                    # Portes qualité POSIX/WSL (build, check, check-wsl, check-colab-smoke)
    ├── go.mod                      # Module github.com/agbruneau/Fibonacci/FibAccel (go 1.26+, 0 dep tierce)
    ├── .golangci.yml               # golangci-lint v2 (0 alerte attendue)
    ├── .gitignore
    ├── .gitattributes              # * text=auto eol=lf ; *.go, *.c, *.cu, *.h, *.hpp, *.cuh, *.cpp, *.sh, *.ps1, *.md, *.json, *.yml, *.env, Makefile eol=lf ; *.fibc, *.zst binary
    ├── .agents/
    │   └── skills/
    │       ├── colab-operator/
    │       │   └── SKILL.md        # Skill colab-operator enrichi Windows/WSL (actif si le CWD de session est sous FibAccel/, § 7.1)
    │       └── fibaccel-verify/
    │           └── SKILL.md        # Skill persistant de vérification d'usage réel sur binaire compilé (IA-R2, § 7.4)
    ├── cmd/
    │   └── fibaccel/
    │       └── main.go             # Point d'entrée mince (signaux, code de sortie)
    ├── internal/
    │   ├── arch_test.go            # Garde stricte des arêtes d'import internes (9 paquets / 9 arêtes)
    │   ├── invariants_test.go      # Garde déterministe multiplateforme des invariants dépôt/build/code (IA-R5, 0 nouveau paquet Go)
    │   ├── cli/                    # Analyseur manuel, sous-commandes, rendu LF/ASCII/JSON
    │   ├── oracle/                 # FastDoublingMod64 (0 alloc), Top18Digits O(1), 8 premiers disjoints, adaptateur FibGo
    │   ├── fibc/                   # Codec + SHA-256 "FIBC" v1 + détection zstd RFC 8878
    │   ├── protocol/               # Machine à états JSONL commit-then-challenge (< 2 Ko)
    │   ├── colab/                  # Adaptateur WSL google-colab-cli, SessionGuard, parseurs, interface CommandRunner
    │   └── bench/                  # Session chaude, chauffe, médiane/p95, delta CU, rapport d'audit
    ├── engines/
    │   ├── cpu-flint/              # J0 : C17 Takahashi sur flint_mpn_* + radix (FLINT 3.6.0 statique AVX2)
    │   │   ├── Makefile
    │   │   ├── src/                # fib_flint.c, fibc_io.c, protocol.c
    │   │   └── tests/              # Tests unitaires C + parité SHA-256 contre FibGo
    │   └── cuda/                   # J1–J3 : C++20/CUDA 13.0 (cuda-cufft + cuda-ntt + CUB carry)
    │       ├── Makefile            # Fatbinary sm_75;sm_80;sm_89;sm_90;sm_120 + PTX compute_90
    │       ├── include/            # fibc.hpp, protocol.hpp, carry_cub.cuh, primes_ntt.cuh
    │       ├── src/                # main.cu, takahashi.cu, cufft_fp64.cu, ntt_2p64.cu, crt_carry.cu
    │       └── tests/              # Tests unitaires hôte/GPU (tables b(N), maxROE, NTT, CRT, CUB carry)
    ├── contracts/                  # Vecteurs dorés "FIBC" v1 (n=0,1,2,10,93,94) et harnais CLI
    │   └── feature_map.md          # Carte des fonctionnalités et parcours utilisateur réel (IA-R2, § 5.6)
    ├── scripts/
    │   ├── tools.env               # Versions épinglées (GOLANGCI_LINT, GOVULNCHECK, GMP, MPFR, FLINT) — source unique
    │   ├── check.sh                # Porte locale POSIX/WSL
    │   ├── check.ps1               # Porte locale Windows PowerShell 5.1 (InvariantCulture fr-CA)
    │   ├── check-wsl.sh            # Porte WSL (Go + cpu-flint + cuda si nvcc + parité FibGo + doctor + isolation)
    │   ├── check-colab-smoke.sh    # Porte smoke Colab opt-in (~0,002–0,005 CU, 0 orphelin)
    │   ├── build-flint-wsl.sh      # Compilation statique GMP 6.3.0 + MPFR + FLINT 3.6.0 (--enable-avx2)
    │   └── build-cuda-wsl.sh       # Compilation fatbinary CUDA 13.0 multi-architectures
    ├── tpu-exp/                    # Optionnel, hors chemin critique : bac exploratoire JAX/Pallas isolé
    └── docs/
        ├── colab-antigravity-setup.md
        ├── adr/                    # 0001-architecture.md, 0002-h100-specialization.md, 0003-integration-fibgo.md
        └── audits/                 # Artefacts reproductibles : j0-cpu-flint.md, j1-cuda-cufft.md, j2-cuda-ntt-compare.md, j3-scale-record.md
```

**Règles normatives d'arborescence (`IA-R2`, `IA-R5`)** :
- **`internal/invariants_test.go`** réside dans le paquet `internal` existant (fichier `*_test.go` uniquement, créé en `T01`) : il n'ajoute **aucun nouveau paquet Go** et préserve exactement les **9 paquets et 9 arêtes** vérifiés par `internal/arch_test.go`. Il contrôle en Go stdlib multiplateforme (Windows et WSL) : encodage UTF-8 sans BOM et LF pur (`CRLF = 0`), ASCII pur dans `scripts/check.ps1`, 0 dépendance tierce dans `go.mod`, absence d'appels `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/`, absence de `go run` dans `contracts/`, absence de directives `//nolint` ou `#nosec` non justifiées, et cohérence des bornes de contrat.
- **`CONTEXT.md`** (créé en `T01`, mis à jour en `T05`/`T07`/`T10` et consolidé en `T12`) sert strictement d'**index de contexte minimal** et de vocabulaire normatif (pointeurs ciblés vers `PRD.md`, `PLAN.md` et ADR par vague pour éviter la dilution du contexte agent). Il ne reçoit **jamais** de règles correctives en prose (*applied learnings*) : toute correction durable migre dans un contrôle déterministe (`IA-R5`).
- **`.agents/skills/fibaccel-verify/SKILL.md`** et **`contracts/feature_map.md`** (créés en `T01`, enrichis en `T02`–`T12`) vivent exclusivement dans `FibAccel/` (sans créer `Fibonacci/.agents/skills.json`).

### 6.2 Exigences de build par composant et dépendances autorisées

D'après les relevés externes `googlecolab/backend-info` (décembre 2026 ; versions mineures et paquets absents à reconfirmer sur VM réelle en `T05`/`T07`/`T10`, `EXT-04`), les images VM Google Colab embarquent **Ubuntu 24.04.4/5 LTS** (`libc6` 2.39), `gcc`/`g++-13`, `cmake` 3.28, `openssh-server`, `rsync`, la pile **CUDA 13.0 complète** (`cuda-nvcc-13-0` 13.0.88, `cuda-cudart-dev-13-0`, `cuda-cccl-13-0` incluant CUB, `libcufft-dev-13-0` 12.0, `cuda-nsight-compute-13-0`), `libzstd-dev` 1.5.5 et `libgmp10` 6.3.0 (runtime seul). Sont absents : `libgmp-dev`, `libflint-dev`, `golang`, `rustc` et la CLI `zstd`.

| Composant | Chaîne d'outils minimale | Règles de compilation et d'édition de liens | Dépendances autorisées |
|---|---|---|---|
| **Orchestrateur `fibaccel`** | Go 1.26+ (Windows 11 et WSL Ubuntu 24.04) | `go build -trimpath -ldflags ... -o build/fibaccel(.exe) ./cmd/fibaccel` | **0 dépendance tierce** dans `go.mod` (stdlib Go seule). Outils qualité épinglés dans `scripts/tools.env` (`golangci-lint`, `govulncheck`) via `go run <pkg>@<ver>`. |
| **Moteur `cpu-flint`** | `gcc-13` (C17) en WSL Ubuntu 24.04 (`libc6` 2.39), avec `build-essential`, `m4` (exigé par le `configure` de GMP), `xz-utils` (archive officielle `gmp-6.3.0.tar.xz`) et `libzstd-dev` | Compilation depuis les archives de version (versions épinglées dans `scripts/tools.env`) : GMP 6.3.0 (`--enable-fat --enable-static --disable-shared --with-pic`, portabilité CPUID anti-`SIGILL` Arrow Lake → Xeon), MPFR 4.x stable épinglée (`--enable-static --disable-shared --with-pic`), FLINT 3.6.0 (`--enable-avx2 --enable-static --disable-shared --with-pic --disable-assert`), avec `CFLAGS="-O3 -march=haswell -mavx2 -mfma -fPIC"` sur MPFR et FLINT (évite à la fois `SIGILL` et l'échec PIE `R_X86_64_PC32` sous `gcc-13` Ubuntu 24.04). Binaire `build/fib_flint` compilé avec `-O3 -march=haswell -mavx2 -mfma -Wall -Wextra -Werror`, lié statiquement à `libflint.a libmpfr.a libgmp.a` (`-lpthread -lm`, lien dynamique `-lzstd` fourni par `libzstd1` préinstallé sur Ubuntu 24.04 Colab/WSL). Interdiction d'`apt install libflint-dev` (3.0.1). | GMP 6.3.0, MPFR, FLINT 3.6.0, `libzstd`. |
| **Moteurs `cuda-cufft` et `cuda-ntt`** | `nvcc` 13.0 (C++20) en WSL Ubuntu 24.04 ou sur VM Colab (`--remote-build`) | Fatbinary `build/fib_cuda` : `-std=c++20 -O3 -gencode arch=compute_75,code=sm_75 -gencode arch=compute_80,code=sm_80 -gencode arch=compute_89,code=sm_89 -gencode arch=compute_90,code=sm_90 -gencode arch=compute_120,code=sm_120 -gencode arch=compute_90,code=compute_90`. Lien statique `libcudart_static`, lien dynamique `libcufft` et `libzstd` (préinstallés sur Colab). Repli `--remote-build` : `-std=c++20 -O3 -arch=native` sur la VM. | CUDA 13.0 (`cudart`, `cufft`, `CCCL`/`CUB`), `libzstd`. |
| **Orchestration Colab** | WSL Ubuntu 24.04 + Windows 11 | `google-colab-cli` (`uv tool install`) + `google-cloud-cli` (`gcloud`) + `openssh-client` + `rsync` en WSL ; `uvx` + `colab-mcp` côté Windows natif pour notebooks interactifs. | `google-colab-cli`, `colab-mcp`. |

### 6.3 Cibles `Makefile` et portes qualité

| Cible / commande | Coût CU | Contenu normatif (arrêt dur au premier échec) |
|---|---|---|
| `make build` / `make build-win` | 0 CU | Compile `build/fibaccel` (Linux/WSL) ou `build/fibaccel.exe` (Windows). |
| `make build-flint` | 0 CU | Exécute `scripts/build-flint-wsl.sh` et produit `build/fib_flint` (FLINT 3.6.0 statique AVX2). |
| `make build-cuda` | 0 CU | Exécute `scripts/build-cuda-wsl.sh` et produit le fatbinary `build/fib_cuda` (`sm_75..sm_120`). |
| **`make check`** *(WSL/Linux)*<br>`powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1` *(Windows PS 5.1 / `pwsh`)* | **0 CU** | Porte locale canonique (`scripts/check.ps1` 100 % compatible Windows PowerShell 5.1, primauté des contrôles déterministes `IA-R5`) : (1a) `go build ./...`, (1b) compilation de `build/fibaccel(.exe)` et export de `FIBACCEL_BIN` (requis avant `go test` pour `contracts/cli_contract_test.go`), (2) `go vet ./...`, (3) `go test -race -shuffle=on -count=1 -coverprofile coverage.out ./...` (`-coverprofile` en deux arguments sous PowerShell 5.1 ; `-race` si CGO+CC présents), (4) tests de contrat CLI sur binaire compilé + vecteurs `"FIBC"` v1 + `internal/arch_test.go` + **`internal/invariants_test.go`** (UTF-8 sans BOM/LF, ASCII `check.ps1`, 0 dep `go.mod`, absence de `fmpz_fib_ui`/`mpz_t`/`fmpz_t` (`engines/cpu-flint/src/`), `go run` (`contracts/`), `//nolint`/`#nosec` non justifié), (5) `go run $(GOLANGCI_LINT) run ./...` (0 alerte), (6) plancher de couverture Go **≥ 90,0 %** (`InvariantCulture`), (7) `go run $(GOVULNCHECK) ./...`. |
| **`make check-wsl`** | **0 CU** | Exécute `scripts/check-wsl.sh` dans WSL Ubuntu 24.04 : (1) `make check` avec `-race` garanti (incluant `internal/invariants_test.go` et `internal/arch_test.go`), (2) build + tests unitaires `engines/cpu-flint` + parité SHA-256 contre `../FibGo/fibcalc` (repli lecture seule `go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc` + `--fibgo-bin "$TMP_DIR/fibcalc"` si `../FibGo/fibcalc` est absent car ignoré par `FibGo/.gitignore`) sur *n* ∈ `{0, 1, 2, 93, 94, 1000, 10⁶, 10⁷}` + 26 cas `fibonacci_golden.json`, (3) si `nvcc` est installé en WSL, build + tests hôte/unitaires `engines/cuda` (sinon `SKIP` explicite), (4) `fibaccel colab doctor`, (5) contrôle mécanique d'isolation (`git status --short ../FibGo ../FibPolyglotte` vide, `IA-R4`). |
| **`make check-colab-smoke`** | **~0,002–0,005 CU** | **Opt-in explicite uniquement** (`scripts/check-colab-smoke.sh`, *one-way door* `IA-R4`) : (1) `fibaccel colab doctor` (0 CU), (2) relevé `sessions` avant test, (3) `fibaccel run --target colab --accelerator cpu --engine cpu-flint 1000000` (certificat + recoupement `FibGo` avec le même repli lecture seule `$TMP_DIR/fibcalc` + `--fibgo-bin` si absent), (4) assertion **0 session orpheline** (`sessions` identique avant/après) et delta CU via `colab usage`. |

> **Primauté des contrôles déterministes (`IA-R5`)** : aucune porte `check*` ne peut être contournée par un commentaire d'excuse, une désactivation silencieuse de test, un `//nolint` non justifié ou un relâchement de `.golangci.yml`. Tout défaut découvert en cours de développement ou de revue entraîne l'ajout d'un contrôle permanent dans `internal/invariants_test.go`, `contracts/` ou la suite du composant concerné, prouvé en rouge → vert.

## 7. Activation et configuration de `https://github.com/googlecolab` dans Antigravity (`agy`)

L'organisation officielle [`googlecolab`](https://github.com/googlecolab) maintient trois intégrations distinctes. Sur Windows 11 + WSL Ubuntu 24.04, deux voies officielles s'articulent dans Antigravity (`agy`) ; la troisième relève d'un usage IDE humain hors chaîne agentique :

| Dépôt `googlecolab` | Rôle dans Antigravity / `FibAccel` | Emplacement sur Windows 11 | Protocole / Mécanisme |
|---|---|---|---|
| **`google-colab-cli`** + skill **`colab-operator`** | **Voie principale sans tête** : provisioning VM, exécution de binaires via SSH, benchmarks reproductibles, suivi CU (`FibAccel`) | **WSL Ubuntu 24.04** (`wsl -e bash -lc 'colab --auth=adc ...'`) | CLI Python + API Colab + SSH-over-WebSocket (`wss://.../colab/ssh`) |
| **`colab-mcp`** | **Voie complémentaire interactive** : prototypage de noyaux et profilage dans un notebook `.ipynb` piloté par l'agent | **Windows natif** (`uvx` Windows dans `mcp_config.json`) | Serveur MCP `stdio` ouvrant un onglet Colab connecté à `ws://localhost:<port>` |
| **`colab-vscode`** | **Hors voie agentique** : extension VS Code / Open VSX (`google.colab` sur `ms-toolsai.jupyter`) pour édition humaine de notebooks | Éditeur VS Code / Open VSX | Extension IDE seule (aucun serveur MCP, aucun CLI sans tête, non pilotable par `fibaccel`) |

> **Prérequis compte** : `google-colab-cli` exige un abonnement payant (Colab Pro/Pro+, Google AI Pro 200 CU/mois, Google AI Ultra 2 000 CU/mois) ou un solde positif de CU ; sur Colab Gratuit sans solde CU, l'accès SSH et les exécutions sans interface sont interdits par la FAQ officielle.

### 7.1 Voie principale sans tête : `google-colab-cli` + skill `colab-operator` (WSL Ubuntu 24.04)

**Pourquoi WSL Ubuntu 24.04** : bien que `google-colab-cli` (`docs/06_ssh_access.md`) ait ajouté un support Windows via OpenSSH / Git for Windows pour `colab ssh`, WSL Ubuntu 24.04 demeure la voie normative de `FibAccel` car il réunit dans un seul environnement POSIX la chaîne de compilation native (`gcc-13`, FLINT 3.6.0, `nvcc` 13.0), l'alignement ABI exact (`libc6` 2.39) avec les VM Colab et les scripts shell de portes qualité.

#### Étape 1 — Prérequis et installation dans WSL Ubuntu 24.04

Dans WSL Ubuntu 24.04, installer `openssh-client`, `rsync`, `curl`, `uv`, `google-cloud-cli` (`gcloud` est **absent** des dépôts Ubuntu 24.04 par défaut : il doit être installé depuis le dépôt APT officiel Google Cloud `packages.cloud.google.com/apt`), puis `google-colab-cli` :

```bash
# Dans WSL Ubuntu 24.04 — outils système et dépôt APT officiel Google Cloud
sudo apt-get update && sudo apt-get install -y openssh-client rsync curl apt-transport-https ca-certificates gnupg
curl -fsSL https://packages.cloud.google.com/apt/doc/apt-key.gpg \
  | sudo gpg --batch --yes --dearmor -o /usr/share/keyrings/cloud.google.gpg
echo "deb [signed-by=/usr/share/keyrings/cloud.google.gpg] https://packages.cloud.google.com/apt cloud-sdk main" \
  | sudo tee /etc/apt/sources.list.d/google-cloud-sdk.list >/dev/null
sudo apt-get update && sudo apt-get install -y google-cloud-cli

# Installer uv si absent, puis le CLI Colab officiel
curl -LsSf https://astral.sh/uv/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
uv tool install google-colab-cli
uv tool update-shell

# Garantir la résolution de `colab` dans les appels non interactifs `wsl -e bash -lc '...'`
# (Note : bash -lc lit ~/.bash_profile ou ~/.bash_login avant ~/.profile s'ils existent ;
#  cibler le fichier de login réellement actif.)
LOGIN_RC="$HOME/.profile"
[ -f "$HOME/.bash_profile" ] && LOGIN_RC="$HOME/.bash_profile"
grep -qxF 'export PATH="$HOME/.local/bin:$PATH"' "$LOGIN_RC" \
  || echo 'export PATH="$HOME/.local/bin:$PATH"' >> "$LOGIN_RC"
```

#### Étape 2 — Clé SSH `ed25519` obligatoire

Le serveur Colab transmet la clé publique dans l'en-tête WebSocket `X-Colab-Ssh-Pubkey` et n'accepte **que `ssh-ed25519` ou `ecdsa-sha2-nistp{256,384,521}`** : toute clé `ssh-rsa` est rejetée en **HTTP 400** (ordre d'auto-détection du CLI : `~/.ssh/id_ed25519.pub`, puis `~/.ssh/id_ecdsa.pub`, ou `-i KEY`).

```bash
# Dans WSL Ubuntu 24.04 (passphrase vide sur clé dédiée sans tête)
ssh-keygen -t ed25519 -N "" -f ~/.ssh/id_ed25519 -C "fibaccel-wsl-colab"
chmod 600 ~/.ssh/id_ed25519
chmod 644 ~/.ssh/id_ed25519.pub
```

#### Étape 3 — Authentification ADC sans tête (4 scopes obligatoires)

Par défaut, `colab` utilise `--auth=oauth2` qui tente d'écrire dans le trousseau Linux (`keyring` / `SecretService` via D-Bus), absent ou bloquant en WSL sans bureau (`KEYRING_TIMEOUT_SECONDS = 30.0` s). La voie **ADC (`--auth=adc`)** lit `~/.config/gcloud/application_default_credentials.json` sans trousseau ni interaction.

Exécuter dans WSL Ubuntu 24.04 (ajouter `--no-launch-browser` si WSL n'ouvre pas le navigateur Windows) :

```bash
gcloud auth application-default login \
  --scopes=openid,https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/userinfo.email,https://www.googleapis.com/auth/colaboratory
```

- **Pourquoi ces 4 scopes exacts** (relevé externe `src/colab_cli/auth.py` et `docs/04_automation_and_utility.md`, à reconfirmer en `T03`, `EXT-02`) : les justificatifs utilisateur `gcloud` ignorent le paramètre `scopes=` de `google.auth.default()` et lèvent `NotImplementedError` sur `creds.with_scopes(...)` ; `colaboratory` et `userinfo.email` sont tous deux exigés par le backend Colab (sinon HTTP 401/403) ; `openid` et `cloud-platform` sont exigés par `gcloud` lui-même.
- **Règles d'invocation** :
  - Toujours placer `--auth=adc` **avant** la sous-commande (`colab --auth=adc sessions`, jamais `colab sessions --auth=adc`).
  - **Ne pas confondre avec `colab auth`** : `colab auth [-s NAME]` exécute `auth.authenticate_user()` *dans le noyau distant* pour accéder à GCS/BigQuery ; il exige un TTY humain (interdit aux agents) et ne répare jamais un HTTP 401/403 du CLI.
  - Révocation : `gcloud auth application-default revoke` (`colab --auth=adc logout` ne modifie pas les justificatifs ADC).

#### Étape 4 — Vérification en lecture seule (0 CU) depuis Windows PowerShell 5.1

Vérifier `$LASTEXITCODE -eq 0` après chaque commande (pas de `&&` ni `||` en PowerShell 5.1) :

```powershell
wsl -e bash -lc 'colab --auth=adc whoami'; if ($LASTEXITCODE -ne 0) { throw "whoami failed" }
wsl -e bash -lc 'colab --auth=adc sessions'; if ($LASTEXITCODE -ne 0) { throw "sessions failed" }
wsl -e bash -lc 'colab --auth=adc usage'; if ($LASTEXITCODE -ne 0) { throw "usage failed" }
wsl -e bash -lc 'colab --auth=adc test-public-api'; if ($LASTEXITCODE -ne 0) { throw "api probe failed" }
```

Attendus (0 VM créée, 0 CU) : `whoami` affiche `Auth provider: adc`, `Email`, `Expires in` et les 4 scopes ; `sessions` confirme l'absence de session active ; `usage` affiche le solde CU et le taux horaire ; `test-public-api` valide les APIs Public et Tunnel.

#### Étape 5 — Installation du skill `colab-operator` dans Antigravity (`agy`)

Antigravity découvre les skills à deux niveaux (skill intégré `agy-customizations` : `SKILL.md` § *Customization Discovery and Locations* et `docs/skills.md`, vérifiés le 2026-12-05) :
- **Global (App, IDE et CLI)** : `%USERPROFILE%\.gemini\config\skills\colab-operator\SKILL.md` (ex. `C:\Users\agbru\.gemini\config\skills\colab-operator\SKILL.md`, équivalent `~/.gemini/config/skills/colab-operator/SKILL.md`).
- **Projet (prioritaire sur le global, versionnable)** : `.agents/skills/colab-operator/SKILL.md`, dans un dossier situé entre le répertoire de travail (CWD) de la session et la racine du dépôt (dossier contenant `.git`). La découverte remonte du CWD vers la racine, jamais vers les sous-dossiers : `FibAccel/.agents/skills/colab-operator/SKILL.md` n'est donc actif que si la session démarre dans `FibAccel/` ou plus bas. Depuis la racine du monorepo, le déclarer dans `Fibonacci/.agents/skills.json` (`{"entries": [{"path": "FibAccel/.agents/skills"}]}`) ou l'installer en portée globale.

> **Piège PowerShell 5.1 vérifié** : ne **jamais** utiliser `Set-Content -Encoding UTF8` sous Windows PowerShell 5.1, car il écrit un BOM UTF-8 (`EF BB BF`) + CRLF susceptible de casser le frontmatter YAML `---` de `SKILL.md`. Utiliser l'une des deux commandes suivantes (UTF-8 sans BOM + LF `\n`) :

```powershell
# Option 1 (recommandée) — écriture atomique depuis WSL via temporaire + mv (UTF-8 sans BOM, LF)
$winSkillDir = Join-Path $env:USERPROFILE '.gemini\config\skills\colab-operator'
New-Item -ItemType Directory -Force -Path $winSkillDir | Out-Null
wsl --cd $winSkillDir -e bash -lc 'colab skill > SKILL.md.tmp && mv SKILL.md.tmp SKILL.md || { rm -f SKILL.md.tmp; exit 1; }'
if ($LASTEXITCODE -ne 0) { throw "colab skill export failed ($LASTEXITCODE)" }

# Option 2 — PowerShell 5.1 pur (UTF-8 sans BOM, LF)
$skillDir = Join-Path $env:USERPROFILE '.gemini\config\skills\colab-operator'
New-Item -ItemType Directory -Force -Path $skillDir | Out-Null
$skillPath = Join-Path $skillDir 'SKILL.md'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)  # sinon PowerShell 5.1 décode la sortie de wsl avec la page OEM et corrompt tout caractère non ASCII
$raw = (wsl -e bash -lc 'colab skill') -join "`n"
if ($LASTEXITCODE -ne 0) { throw "colab skill failed ($LASTEXITCODE)" }
[System.IO.File]::WriteAllText($skillPath, $raw + "`n", [System.Text.UTF8Encoding]::new($false))
```

*(Adapter le chemin cible vers `FibAccel\.agents\skills\colab-operator\SKILL.md` pour l'installation en portée projet.)*

**Enrichissement obligatoire à ajouter à la fin de `SKILL.md`** — section `## Windows 11 + WSL Execution Rules` :
1. Toujours invoquer `colab` dans WSL (`wsl -e bash -lc 'colab --auth=adc <subcommand> ...'`) ; ne jamais appeler `colab` nativement dans PowerShell 5.1 ni chaîner par `&&`/`||` dans PowerShell 5.1.
2. Toujours placer `--auth=adc` **avant** la sous-commande, nommer chaque session (`-s <name>`), passer `--timeout 0` (ou un délai explicite, à reconfirmer en `EXT-02`) sur `colab exec`/`run` silencieux uniquement (jamais sur `colab ssh`, dont le provisioning HTTP utilise `COLAB_CLI_REQUEST_TIMEOUT`), et rediriger `</dev/null` sur `colab ssh -s <name> -- <cmd>` sans `stdin` utile pour un flux exact sans PTY.
3. Isoler toute exécution parallèle d'agents via `--config /tmp/colab-<id>.json`.
4. Libérer chaque session (`colab --auth=adc stop -s <name>` ou `stop --all`) en fin de tâche ou sur erreur.
5. Ne jamais invoquer de commandes TTY interactives depuis un agent (`colab repl`, `colab ssh` sans `-- CMD`, `colab auth`, `colab drivemount`).

Prise en compte dans Antigravity : `/skills reload` est confirmé dans la documentation en ligne (`https://antigravity.google/docs/skills.md`, bien qu'absent de la référence hors-ligne locale) — à tester sur l'instance locale en `T03` (`EXT-03`) ; ouvrir une nouvelle conversation reste la méthode de repli sûre, et vérifier dans le panneau **Customizations** (App / IDE).

### 7.2 Voie complémentaire interactive : `googlecolab/colab-mcp` (Windows natif + `mcp_config.json`)

**Rôle** : pilotage interactif d'un notebook Colab (`.ipynb`) depuis Antigravity pour l'exploration rapide. Ne remplace pas `google-colab-cli` pour les calculs binaires sans tête ni les campagnes reproductibles de `FibAccel`.

**Pourquoi installer/exécuter `colab-mcp` côté Windows natif (`uvx` Windows) et NON dans WSL** :
1. L'outil d'amorçage `open_colab_browser_connection` (`src/colab_mcp/session.py`) appelle `webbrowser.open_new("https://colab.research.google.com/notebooks/empty.ipynb#mcpProxyToken=<token>&mcpProxyPort=<port>")` dans le processus serveur ; sous Windows natif, cela ouvre directement le navigateur Windows déjà authentifié.
2. `ColabWebSocketServer` (`src/colab_mcp/websocket_server.py`) écoute `ws://localhost:<port>` (port éphémère, sous-protocole `mcp`, origines autorisées `https://colab.research.google.com` et `https://colab.google.com`) ; l'exécution native évite tout écart de loopback WSL2.
3. `colab-mcp` requiert Python ≥ 3.13 (`pyproject.toml`), résolu automatiquement par `uvx` Windows (`winget install astral-sh.uv`). La prise en charge de `notifications/tools/list_changed` par Antigravity (rechargement dynamique des outils notebook après connexion) reste à tester localement en `T03` (`EXT-03`) ; à défaut, rouvrir une conversation après connexion.

#### Configuration dans `%USERPROFILE%\.gemini\config\mcp_config.json`

Fusionner uniquement l'entrée `"colab-mcp"` dans l'objet `"mcpServers"` de `%USERPROFILE%\.gemini\config\mcp_config.json` (ex. `C:\Users\agbru\.gemini\config\mcp_config.json`, portée globale commune App, IDE et CLI ; la référence locale `agy-customizations/docs/mcp_servers.md` ne documente que cette portée globale et la portée plugin, pas de `mcp_config.json` de projet), sans écraser les autres serveurs existants :

```json
{
  "mcpServers": {
    "colab-mcp": {
      "command": "uvx",
      "args": ["git+https://github.com/googlecolab/colab-mcp"]
    }
  }
}
```

*(Équivalent CLI : `agy mcp add colab-mcp -- uvx git+https://github.com/googlecolab/colab-mcp` — commande `agy mcp add` confirmée sur `https://antigravity.google/docs/cli/reference.md`, syntaxe exacte des drapeaux à tester localement par `agy --help` en `T03`.)*

> **Piège de schéma** : ne **pas** recopier `"timeout": 30000` depuis le `README.md` de `colab-mcp` (champ en millisecondes propre à Gemini CLI) : un délai de 30 s interromprait la fenêtre de connexion navigateur de 60 s. La propriété `timeoutSeconds` (défauts `300` s à la connexion / `180` s par appel d'outil, `-1` pour désactiver) est confirmée sur `https://antigravity.google/docs/mcp.md`, bien qu'absente de la référence hors-ligne locale `agy-customizations/docs/mcp_servers.md` (qui ne cite que `command`, `args`, `env` et `url`) ; il est inutile de la renseigner pour `colab-mcp`.

#### Vérification dans Antigravity et cycle de connexion

1. Ouvrir **Additional Options (...) > MCP Servers** dans l'IDE (**Customizations > Installed > MCP Servers** dans l'App ; `/mcp` ou `agy mcp list` en CLI) et vérifier que `colab-mcp` est connecté et expose `open_colab_browser_connection`.
2. Appeler `open_colab_browser_connection` : confirmer la connexion dans l'onglet navigateur ouvert dans les **60 s** (`UI_CONNECTION_TIMEOUT = 60.0`), ce qui déclenche `notifications/tools/list_changed` et expose les outils notebook.
3. **Limite mono-onglet** (relevé externe `websocket_server.py`, à reconfirmer en `T03`, `EXT-03`) : un `asyncio.Lock` exclusif n'autorise qu'**un seul onglet connecté** par instance `colab-mcp` (toute seconde connexion reçoit le code WebSocket `1013 Server is busy`). Fermer l'onglet termine la session MCP.

### 7.3 Test de fumée sans fuite de Compute Units

1. **Niveau 0 CU (pré-vol complet)** : exécuter `build/fibaccel.exe colab doctor --check-mcp` (Windows) ou `build/fibaccel colab doctor` (WSL). Doit retourner le code `0` avec les 6 contrôles WSL + contrôle `colab-mcp` au vert.
2. **Niveau opt-in (~0,002–0,005 CU)** : exécuter `make check-colab-smoke` dans WSL. Provisionne une VM CPU standard, calcule et certifie *F*(10⁶) via `cpu-flint`, recoupe `../FibGo/fibcalc`, libère la VM et vérifie que `colab --auth=adc sessions` est identique avant et après (0 session orpheline).

### 7.4 Skill persistant `fibaccel-verify` (`IA-R2`)

Pour traduire normativement la règle `IA-R2` (*Use it like a real person*, repère `t=252s`), `FibAccel/` versionne le skill persistant **`.agents/skills/fibaccel-verify/SKILL.md`** (créé en `T01`, maintenu en phase avec `contracts/feature_map.md` jusqu'à `T12` ; actif dès que le CWD de session est sous `FibAccel/`, sans jamais créer `Fibonacci/.agents/skills.json`) :

1. **Rôle normatif** : remplacer les vérifications ad hoc de fin de tâche par une procédure persistante et reproductible qui exerce le **binaire compilé réel** (`build/fibaccel.exe` sous Windows, `build/fibaccel` et `build/fib_flint`/`build/fib_cuda` sous WSL — **jamais `go run`**) sur chaque parcours actif de `contracts/feature_map.md` (§ 5.6).
2. **Séparation stricte `0 CU` vs opt-in (`IA-R4`)** :
   - **Par défaut (`0 CU`)** : rejoué avant la clôture de chaque ticket (`T01`–`T12`) ; exécute les parcours CLI, `verify`, `run`/`bench` locaux et `colab doctor` (0 VM allouée).
   - **Mode Colab opt-in** : déclenché uniquement sur autorisation explicite pour les tickets/portes Colab (`T05`, `T07`, `T10`, `T11`, `GATE-J0`–`GATE-J3`), avec contrôle systématique `colab --auth=adc sessions` avant/après (`0` session orpheline) et relevé `cu_delta`.
3. **Sortie de preuve (`IA-R1`)** : produit un relevé structuré vérifiable (commandes exactes exécutées, codes de sortie réels, extraits `stdout`/`--json`, empreintes `"FIBC"` v1, verdict `PASS`/`FAIL` par entrée de `contracts/feature_map.md`), directement consommable par l'évaluateur indépendant à contexte vierge (`IA-R3`).
4. **Conformité mécanique (`IA-R5`)** : encodé en UTF-8 sans BOM et LF pur (vérifié par `internal/invariants_test.go`), avec commandes PowerShell 5.1 sans `&&`/`||` ni `Set-Content -Encoding UTF8`.

## 8. Stratégie de tests, discipline IA (`IA-R1`–`IA-R5`) et critères d'acceptation (`A1`–`A7`)

### 8.1 Cadre normatif de construction avec l'IA (`IA-R1`–`IA-R5`) et matrice *One-Way Doors* (`IA-R4`)

Le développement de `FibAccel/` (code Go/C/CUDA, scripts, skills, audits et ADR) applique les cinq règles normatives de construction avec l'IA issues de la synthèse *« SpaceX Engineer Explains: The New Rules of Building With AI »* (Nate Herk, 2026-12-05, [`https://www.youtube.com/watch?v=M7DZS0WnrGA&t=252s`](https://www.youtube.com/watch?v=M7DZS0WnrGA&t=252s), consolidant Lauren Tan / SpaceX Grokbot, Anthropic / Boris Cherny, Laurie Voss, Armin Ronacher, Matt Pocock et Cognition/Devin), formalisées dans `docs/adr/0001-architecture.md` (`D13`, [`PLAN.md`](PLAN.md) § 2.1) :

| ID | Règle originale (`horodatage`) | Formulation normative | Exigence dans `FibAccel/` | Mécanisme exécutable |
|---|---|---|---|---|
| **`IA-R1`** | `Done means proven` (`02:57–03:56`) | *« Fini » veut dire « prouvé »* | Aucune exigence, aucun ticket ni jalon n'est clos sur simple affirmation ou « tous les tests passent ». La *Definition of Good* (§ 8.3) impose un **dossier de preuve exécutable** (commandes exactes, codes de sortie, valeurs observées, statut des oracles et artefacts archivés). | Contrats de preuve `O1`–`O5` / `A1`–`A7`, sorties brutes `fibaccel bench --out`, audits `docs/audits/j0..j3`. |
| **`IA-R2`** | `Use it like a real person` (`03:56–05:23`, **`t=252s`**) | *Utiliser le livrable comme une vraie personne* | Tests unitaires et compilation ne prouvent pas l'intention d'usage. Le **binaire compilé réel** (`build/fibaccel(.exe)`, `build/fib_flint`, `build/fib_cuda` — jamais `go run`) est exercé de bout en bout selon un parcours utilisateur complet et reproductible. | `contracts/feature_map.md` (§ 5.6), skill persistant `.agents/skills/fibaccel-verify/SKILL.md` (§ 7.4), `contracts/cli_contract_test.go`. |
| **`IA-R3`** | `The builder never grades` (`05:23–06:50`) | *Le bâtisseur ne s'évalue jamais lui-même* | L'agent bâtisseur ne valide jamais seul ses livrables. Une revue indépendante en **contexte vierge** (et, au besoin, passe inter-modèles) contrôle les tests contre la tautologie, vérifie la non-régression globale du dépôt et recoupe chaque chiffre publié dans `docs/audits/` et `README.md`. **Frontière stricte** : les revues/juges LLM servent à auditer les tests, le code, les diffs et la fidélité factuelle des rapports — **jamais** à remplacer les oracles mathématiques exacts (100 % déterministes). | Séparation *Builder ≠ Grader* (§ 8.2), oracles indépendants (`FibGo`, 8 défis, vecteurs `"FIBC"` v1), revue factuelle à contexte vierge des audits et ADR. |
| **`IA-R4`** | `Guard the one-way doors` (`06:50–07:52`) | *Verrouiller les portes à sens unique* | L'attention humaine se concentre sur les actions irréversibles ou coûteuses (*one-way doors*), protégées par blocage dur technique (*hard block*) ou approbation humaine explicite ; les actions aisément réversibles (*two-way doors*) sont automatisées sous chaîne de vérifications, proportionnellement aux enjeux (Production vs `tpu-exp/` exploratoire). | Matrice *One-Way/Two-Way Doors* ci-dessous, `SessionGuard`, plafonds CU `25/30`, `--yes` hors TTY, isolation dure `FibGo/`/`FibPolyglotte/`. |
| **`IA-R5`** | `Every correction becomes a check` (`07:52–10:13`) | *Chaque correction devient une vérification déterministe* | Primauté absolue des contrôles déterministes `PASS/FAIL` en code sur les règles en prose (`CONTEXT.md` reste un index minimal, jamais un journal d'*applied learnings*). Toute correction de défaut significatif ajoute — idéalement en session fraîche — un contrôle permanent prouvé par casse volontaire **rouge → vert**. **Règle sur les commentaires** : interdiction totale des commentaires d'excuse ou rationalisations textuelles justifiant un contournement, un test relâché ou une non-conformité ; seuls de rares commentaires brefs en anglais expliquant un invariant mathématique ou matériel non trivial sont admis. Un plafond anti-boucle de *slop* ([`PLAN.md`](PLAN.md) § 5.4) arrête toute itération répétée sans nouveau contrôle déterministe. | `internal/invariants_test.go`, `internal/arch_test.go`, portes `check.sh`/`check.ps1`/`check-wsl.sh`, boucle *Correction → Check* rouge → vert. |

#### Matrice normative *One-Way Doors* vs *Two-Way Doors* (`IA-R4`)

| Catégorie | Actions couvertes | Régime d'exécution et barrière obligatoire |
|---|---|---|
| **One-Way Door — Finance & Colab (CU)** | Allocation VM Colab (`--target colab`), campagnes GPU `J1`–`J3`, `make check-colab-smoke`, `colab stop-all` hors TTY | **Opt-in explicite + blocage dur** : défaut `--target local` (`0 CU`) ; pré-vol complet avant `colab new` ; `SessionGuard` armé avant allocation ; plafonds jalons `0,50 / 5,00 / 12,00 / 7,50 CU`, validation humaine obligatoire à **`25,00 CU`**, arrêt dur à **`30,00 CU`** ([`PLAN.md`](PLAN.md) § 5.3) ; `--yes` obligatoire hors TTY ; zéro boucle de relance automatique sur erreur infra. |
| **One-Way Door — Isolation monorepo** | Toute création, modification ou suppression dans `FibGo/` ou `FibPolyglotte/` | **Interdiction dure absolue** : lecture seule uniquement ; `git status --short ../FibGo ../FibPolyglotte` vide contrôlé en porte `check-wsl` et à chaque jalon ; rejeu intégral de `../FibGo/scripts/check.{sh,ps1}` (47 arêtes intactes) en `T12`. |
| **One-Way Door — Authentification & secrets** | `gcloud auth application-default login/revoke`, génération/révocation `~/.ssh/id_ed25519`, édition de `%USERPROFILE%\.gemini\config\mcp_config.json`, exposition de clés/jetons dans journaux ou sorties | **Approbation humaine explicite + garde mécanique** : `colab auth` TTY interdit aux agents ; fusion minimale de la seule clé `mcpServers.colab-mcp` ; `colab doctor --check-mcp` prouvé sans fuite de secret tiers (`SUPER_SECRET_DO_NOT_LEAK`). |
| **One-Way Door — Contrats durables** | Rupture du format `"FIBC"` v1 (§ 4.1), du protocole JSONL `< 2 Ko` (§ 4.2), de la grammaire / codes CLI `0/2/3/4/5` ou `--json` `schema_version: 1` (§ 5), ou d'une constante mathématique verrouillée (§ 3–§ 4) | **Gelé sur `J0`–`J3` (approbation humaine + révision PRD/ADR)** : gardé par les 6 vecteurs dorés `contracts/`, `cli_contract_test.go` et les suites natives compilées. |
| **One-Way Door — Arbitrages ADR & qualité** | Passage *Accepted* d'`ADR-0001`, décisions `ADR-0002` (`H100`) et `ADR-0003` (`FibGo/`), modification de `.golangci.yml` ou abaissement du seuil `90,0 %` | **Revue factuelle à contexte vierge (`IA-R3`) + validation humaine explicite** ; `.golangci.yml` et le seuil `90,0 %` sont intangibles. |
| **One-Way Door — Git & publication** | `force push`, `hard reset`, réécriture de commits publiés, suppression de branches distantes | **Approbation humaine préalable obligatoire** ; jamais de contournement `--no-verify`. |
| **Two-Way Door — Boucles locales réversibles** | Édition locale dans `FibAccel/`, refactorisations internes sans rupture d'interface, ajout de tests unitaires/contrat/`invariants_test.go`, mise à jour `feature_map.md` / `fibaccel-verify`, expérimentations isolées dans `tpu-exp/` (`0 CU`) | **Automatisable sous contrôles déterministes** (`make check`, `scripts/check.ps1`, `make check-wsl`, `fibaccel-verify` mode `0 CU`), puis revue *Grader* indépendante avant clôture de ticket. |

### 8.2 Seams TDD, oracle indépendant et non-tautologie (`IA-R3`)

#### Seams TDD convenues

Les cycles TDD ciblent exclusivement les quatre frontières suivantes :
1. **CLI et contrat binaire** : `internal/cli` (`Run(args, io)`) + binaire compilé `build/fibaccel(.exe)` (jamais `go run`) — grammaire, validation `^[0-9]+$`, codes `0, 2, 3, 4, 5`, LF/ASCII, `2>&-`, schéma `--json`, plus parcours complet `contracts/feature_map.md` (§ 5.6).
2. **Format, oracle et protocole** : `internal/fibc`, `internal/oracle` (0 allocation sur `fastDoublingModPairUint64`, liste des 36 premiers interdits, `top18_digits` sur `n ∈ {0..190}`), `internal/protocol` (machine à états JSONL et injection de fautes sur `COMMIT`/`CHALLENGE`/`PROOF` → code `2` ou `3`).
3. **Adaptateur Colab et banc** : `internal/colab` derrière l'interface `CommandRunner` (faux `colab` déterministe : parseurs `whoami`/`sessions`/`usage`, détection 4 scopes + `ed25519`, nettoyage `SessionGuard` sur `SIGINT`/`SIGTERM` via `WithoutCancel`, erreurs HTTP `400`/`412`/`429`, orphelins `[?]`) et `internal/bench`.
4. **Workers natifs C/CUDA** : protocole JSONL `stdin`/`stdout` de `build/fib_flint` et `build/fib_cuda`, complété par des tests unitaires ciblés (`SignedCarryOp`, table `b(N_fft)`, injection `maxROE >= 0,40`, garde FP64 `perfRatio > 8`, arithmétique `p₁`/`p₂`, `INTT(NTT(a)) == a`, CRT `r1 >= P2`, `CarryOp` + complément à deux Takahashi `k` pair/impair, garde pré-allocation RAM/VRAM).

#### Oracle de référence, non-tautologie et revue *Builder ≠ Grader* (`IA-R3`)

- **Vérité externe statique** : les 26 cas de `../FibGo/internal/fibonacci/testdata/fibonacci_golden.json` (`n = 0..200 000`) et les 6 vecteurs dorés `"FIBC"` v1 de `contracts/` (§ 4.1).
- **Vérité externe dynamique** : `../FibGo/fibcalc` (parité SHA-256 complète jusqu'à *n* = 10⁸ ; `mod10e18` pour tout *n*).
- **Oracle mathématique indépendant** : `fastDoublingModPairUint64` sur 8 premiers aléatoires 64 bits disjoints des moteurs, Binet 320 bits (doublement adaptatif jusqu'à 4 096 bits, `top18_digits`), congruences de Pisano `π(10^K) = 15 · 10^(K−1)` (`K ≥ 3`), divisibilité `F(m) ∣ F(km)` et identité de Cassini. Les attendus ne sont jamais recalculés par le moteur testé.
- **Exigence normative *Builder ≠ Grader* (`IA-R3`)** : au-delà de la non-tautologie mathématique, tout livrable critique (code de moteur, suite de tests, porte qualité, audit `docs/audits/j0..j3`, ADR, `README.md`) fait l'objet d'une revue indépendante menée dans un **contexte vierge** (sans l'historique de génération du bâtisseur, éventuellement en passe inter-modèles). Cette revue recherche activement les « faux verts » (tests qui reflètent l'implémentation, relâchement silencieux d'assertions ou de `maxROE`, bascule cachée sur `--no-fibgo` ou `--allow-slow-fp64`, `//nolint` ou commentaires d'excuse), vérifie la non-régression globale du dépôt (`FibAccel/` et isolation `FibGo/`), et contrôle la correspondance exacte de chaque chiffre publié avec sa mesure brute source. Les oracles mathématiques demeurent 100 % déterministes et ne sont jamais substitués par un jugement LLM.

### 8.3 Critères d'acceptation globaux (`A1`–`A7`) et *Definition of Good* (`IA-R1`)

***Definition of Good* (`IA-R1`)** : aucun critère `A1`–`A7` n'est accepté sur déclaration verbale ni sur la seule réussite de tests unitaires ; sa validation exige un **dossier de preuve exécutable** (commandes exactes, codes de sortie, sorties mesurées et artefacts archivés), le rejeu d'usage réel sur le binaire compilé (`IA-R2`) et l'audit indépendant à contexte vierge (`IA-R3`).

- **A1 — Intégrité du monorepo et porte locale (`make check`)** : `FibGo/` et `FibPolyglotte/` restent intacts (*one-way door*, `git status` vide) ; `FibAccel/` passe `scripts/check.ps1` sous Windows PowerShell 5.1 et `make check` sous WSL avec 0 alerte `golangci-lint`, 0 vulnérabilité `govulncheck`, couverture Go ≥ 90,0 %, `internal/arch_test.go` (9 paquets / 9 arêtes) et `internal/invariants_test.go` verts, contrat CLI conforme à l'octet près (`0, 2, 3, 4, 5`, LF, ASCII, `2>&-`) et parcours locaux de `contracts/feature_map.md` validés sur binaire compilé (`IA-R1`, `IA-R2`).
- **A2 — Intégration Antigravity + `googlecolab` sans fuite de CU** : `fibaccel colab doctor --check-mcp` passe à 100 % sur Windows 11 + WSL Ubuntu 24.04 (ADC 4 scopes, `ed25519`, `whoami`/`sessions`/`usage` 0 CU, `colab-mcp` configuré côté Windows sans exposition d'aucun secret tiers), les skills `colab-operator` (enrichi WSL) et `fibaccel-verify` (§ 7.4) sont actifs dans Antigravity, et `make check-colab-smoke` réussit avec **0 session orpheline** (nettoyage `SIGINT`/`SIGTERM` prouvé par test et relevé `colab sessions` avant/après, `IA-R1`, `IA-R2`, `IA-R4`).
- **A3 — Exactitude cryptographique et parité bit à bit (`J0`–`J2`)** : `cpu-flint`, `cuda-cufft` et `cuda-ntt` concordent en SHA-256 `"FIBC"` v1 avec `../FibGo/fibcalc` sur *n* ∈ `{0, 1, 2, 93, 94, 1000, 10⁶, 10⁷, 10⁸}` et les 26 cas de `fibonacci_golden.json`, valident les 8 défis disjoints (`< 2 Ko`) à *n* = 10⁹ et 10¹⁰, sortent en code `3` sur toute faute injectée (prouvé rouge → vert, `IA-R5`) et passent l'audit anti-tautologie *Builder ≠ Grader* (`IA-R3`).
- **A4 — Étalon CPU High-RAM (`J0`) mesuré** : `cpu-flint` (FLINT 3.6.0 `--enable-avx2`, Takahashi sur `flint_mpn_*`, absence de `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/` prouvée par `invariants_test.go`) certifie *F*(10⁹) et *F*(10¹⁰) sur Colab CPU High-RAM (`--high-mem`), avec parcours réel `fibaccel run`/`bench` sur binaire compilé, relevés `lscpu`, `free -h`, pic RSS, médianes et CU/h réel consignés dans `docs/audits/j0-cpu-flint.md` et recoupés à contexte vierge (`IA-R1`–`IA-R3`).
- **A5 — Accélération GPU mesurée et exactitude déterministe (`J1`–`J2`)** : `cuda-cufft` (`J1`, `A100` 80 Go / `H100`, `maxROE < 0,40`, refus FP64 bridé sans `--allow-slow-fp64`) puis `cuda-ntt` (`J2`, 2×64 bits + CRT + `cub::DeviceScan`, fatbinary `sm_75..sm_120`) démontrent un croisement net face à `cpu-flint` et `FibGo` dès *n* ≥ 10⁹–10¹⁰, avec preuves d'exécution réelles, concordance `sha256` inter-moteurs et banc comparatif mesuré (`A100` 80 Go vs `G4` 96 Go vs `H100` 80 Go) dans `docs/audits/j1-cuda-cufft.md` et `docs/audits/j2-cuda-ntt-compare.md` revus à contexte vierge (`IA-R1`–`IA-R3`).
- **A6 — Échelle record (`J3`) et décision d'intégration** : calcul certifié `< 2 Ko` à *n* = 10¹¹ sur GPU 80–96 Go (`cuda-ntt`), validation du chemin 64 bits `flint_mpn_*` au-delà du plafond `mpz_t` (`1,98 × 10¹¹`), par des tests d'indexation `mp_size_t` et un refus propre en code `4` quand `MemAvailable` ne couvre pas le pic (démonstration réelle optionnelle, sur un hôte ≈ 200 Go), export binaire streamé sans PTY validé par le binaire compilé `fibaccel verify --parity` (`n = 10⁸`, `IA-R2`), et ADR `docs/adr/0003-integration-fibgo.md` (revu à contexte vierge `IA-R3` et approuvé comme *one-way door* `IA-R4`) statuant sur le maintien autonome de `FibAccel/` ou la spécification éventuelle d'un pont sous-processus opt-in (`//go:build fibaccel`, 0 dépendance réseau/CUDA/WSL dans `FibGo/`).
- **A7 — Discipline de vérification IA (`IA-R1`–`IA-R5`)** : chaque ticket (`T01`–`T12`) et chaque jalon (`J0`–`J3`) livre un dossier de preuve exécutable (`IA-R1`) ; `contracts/feature_map.md` et le skill persistant `.agents/skills/fibaccel-verify/SKILL.md` sont à jour et rejoués de bout en bout sur le binaire compilé réel (`IA-R2`) ; une revue indépendante *Builder ≠ Grader* à contexte vierge valide chaque jalon, chaque changement critique de tests/moteurs et chaque rapport chiffré (`IA-R3`) ; toutes les *one-way doors* (§ 8.1) sont verrouillées par blocage dur ou feu vert humain (`IA-R4`) ; `internal/invariants_test.go` mécanise les invariants de dépôt/build/code en `PASS/FAIL` et chaque correction significative suit la boucle *Correction → Check* prouvée rouge → vert sans commentaire d'excuse (`IA-R5`).

### 8.4 Traçabilité objectifs → critères → règles IA → tickets

| Objectif | Critères d'acceptation | Règles IA dominantes | Tickets primaires | Tickets de soutien |
|---|---|---|---|---|
| `O1` Orchestration sans fuite de CU | `A1`, `A2`, `A7` | `IA-R1`, `IA-R2`, `IA-R4`, `IA-R5` | `T01`, `T03`, `T05` | `T12` *(non-régression `A1`/`A7`)* |
| `O2` Étalon `cpu-flint` | `A3`, `A4`, `A6` *(+ `A7`)* | `IA-R1`, `IA-R3`, `IA-R5` | `T04`, `T05`, `T11` | `T12` |
| `O3` Moteurs GPU | `A3`, `A5`, `A6` *(+ `A7`)* | `IA-R1`, `IA-R3`, `IA-R4`, `IA-R5` | `T06` à `T11` | `T12` |
| `O4` Certificat et parité | `A1`, `A3`, `A7` | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R5` | `T02`, `T04`, `T06`, `T09` | `T05`, `T07`, `T10`, `T11` |
| `O5` Intégration Antigravity et échelle | `A2`, `A6`, `A7` | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R4` | `T03`, `T05`, `T11`, `T12` | `T01`, `T10` |

*Note de traçabilité `A7`* : `A7` (Discipline de vérification IA `IA-R1`–`IA-R5`) est transversal à `O1`–`O5` : primaire sur `O1`/`O4`/`O5` dès `T01`–`T03` (création de `internal/invariants_test.go`, `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md` en `T01`), et soutenu sur tous les tickets `T01`–`T12` ainsi que sur chaque jalon `J0`–`J3` (voir [`PLAN.md`](PLAN.md) § 3.1–§ 3.2).

## 9. Feuille de route (`J0`–`J3`) et catalogue de tickets atomiques (`T01`–`T12`)

### Jalons

Chaque jalon `J0`–`J3` n'est clos qu'après production d'un **dossier de preuve exécutable** (`IA-R1`), rejeu de `contracts/feature_map.md` via `fibaccel-verify` sur le binaire compilé réel (`IA-R2`), **revue indépendante à contexte vierge** (`IA-R3`), contrôle des *one-way doors* (`IA-R4`, dont `0` orphelin et intégrité `FibGo/`), vérification `internal/invariants_test.go` + boucle *Correction → Check* (`IA-R5`) et mise à jour de l'index minimal `CONTEXT.md` :

- **J0 (`T01`–`T05`) — Socle Go/WSL, intégration Colab/Antigravity, étalon `cpu-flint` et vérificateur** : livre le contrat CLI, la garde `internal/invariants_test.go`, `contracts/feature_map.md` + skill `fibaccel-verify`, le protocole `< 2 Ko`, la garde anti-fuite CU, FLINT 3.6.0 statique AVX2 et le premier audit Colab CPU High-RAM jusqu'à *n* = 10¹⁰, avec validation *one-way door* d'`ADR-0001` (`D1`–`D13`).
- **J1 (`T06`–`T07`) — Prototype GPU `cuda-cufft` FP64 R2C** : prouve le croisement de vitesse GPU face à `cpu-flint` et `FibGo` sur `A100` 80 Go / `H100` avec garde `maxROE < 0,40`, tests d'injection de fautes rouge → vert et audit `j1-cuda-cufft.md` relu à contexte vierge.
- **J2 (`T08`–`T10`) — Moteur phare déterministe `cuda-ntt` 2×64 bits + CRT + CUB** : lève le verrou FP64 (`G4`, `L4`, `T4`), double à triple le plafond VRAM, compare `A100`/`G4`/`H100` avec concordance `sha256` inter-moteurs et tranche en ADR *one-way door* (`ADR-0002`, relu à contexte vierge) une éventuelle spécialisation `H100` (`cuFFTDx` ou 3×50b FMA FP64).
- **J3 (`T11`–`T12`) — Poussée d'échelle *n* ≥ 10¹¹ et décision d'intégration** : optimisation VRAM *in-place*, franchissement du mur `mpz_t` sur `flint_mpn_*`, export binaire streamé vérifié par `fibaccel verify --parity`, `README.md` 100 % mesuré (0 estimation) et ADR *one-way door* d'intégration `FibGo/` (`ADR-0003`, relu à contexte vierge).

### Catalogue de tickets atomiques (`T01`–`T12`)

| Ticket | Jalon | Titre | Bloqueurs | Seams TDD | Livrables, preuves (`IA-R1`–`IA-R5`) et commande de validation |
|---|---|---|---|---|---|
| **`T01`** | `J0` | Socle `FibAccel/`, portes qualité et contrat CLI noyau | Aucun | `internal/cli` (`Run(args, io)`), `internal/arch_test.go`, `internal/invariants_test.go`, binaire compilé `build/fibaccel(.exe)` | Arborescence, `CONTEXT.md` (index minimal), `go.mod` (0 dep), `Makefile`, `scripts/{tools.env,check.sh,check.ps1}`, `.golangci.yml`, `.gitignore`, `.gitattributes`, `docs/adr/0001-architecture.md` (`D1`–`D13`, *Proposed*), créateur unique de `internal/invariants_test.go`, `contracts/feature_map.md` (socle CLI) et `.agents/skills/fibaccel-verify/SKILL.md` (maintenu synchronisé à chaque mise à jour de `contracts/feature_map.md`), analyseur manuel + tests contrat (`^[0-9]+$`, codes `0/2/3/4/5`, LF/ASCII, `2>&-`). Valid : `make check` / `scripts/check.ps1` + rejeu `fibaccel-verify` (`0 CU`) + revue contexte vierge. |
| **`T02`** | `J0` | Format `"FIBC"` v1, oracle modulaire 64 bits et protocole JSONL | `T01` | `internal/fibc`, `internal/oracle` (0 alloc, 36 premiers interdits, `top18_digits` `n=0..190`, adaptateur `fibcalc -n <N> -last-digits 18 -q -machine`), `internal/protocol` (injection fautes rouge → vert → code `3`) | Paquets `fibc`/`oracle`/`protocol`, vecteurs dorés `contracts/` (*n*=0,1,2,10,93,94), `fibaccel verify`, mise à jour `contracts/feature_map.md` & `fibaccel-verify` (`verify`). Valid : `make check` + `fibaccel verify` (binaire compilé) sur `contracts/*.fibc` + audit anti-tautologie `IA-R3`. |
| **`T03`** | `J0` | Adaptateur WSL `google-colab-cli`, `SessionGuard` et `fibaccel colab` | `T01` | `internal/colab` via `CommandRunner` (faux `colab` : parseurs `whoami`/`sessions`/`usage`, 4 scopes + `ed25519`, `SIGINT`/`SIGTERM` → `colab stop` via `WithoutCancel`, `--yes` hors TTY, HTTP `400`/`412`/`429`, 0 fuite secret `mcp_config.json`) | `internal/colab`, `fibaccel colab {status,usage,stop-all,doctor}`, `docs/colab-antigravity-setup.md`, skill `colab-operator` enrichi WSL, mise à jour `contracts/feature_map.md` (`colab` `0 CU`). Valid : `make check` + `fibaccel colab doctor --check-mcp` (`0 CU`, garde *one-way door* secrets) + revue `IA-R3`. |
| **`T04`** | `J0` | Moteur CPU étalon `cpu-flint` (FLINT 3.6.0 statique AVX2) | `T02` | Protocole JSONL `build/fib_flint` (Miller–Rabin 7 bases inclus) ; parité SHA-256 contre `../FibGo/fibcalc` et `fibonacci_golden.json` (*n*=0..10⁸) ; multithread `flint_mpn_*` (hors `fmpz_fib_ui`), règle `k=7`, `--export-dec` (`radix`) | `scripts/build-flint-wsl.sh`, `scripts/check-wsl.sh`, `engines/cpu-flint/`, intégration `fibaccel run --target local --engine cpu-flint`, verrou `invariants_test.go` (0 `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/`), mise à jour `contracts/feature_map.md` (`run` local & exports). Valid : `make check-wsl` + `fibaccel-verify` (`0 CU`) + audit `IA-R3`. |
| **`T05`** | `J0` | Orchestration Colab CPU High-RAM, `fibaccel bench` et audit J0 | `T03`, `T04` | `internal/bench` (session chaude, chauffe, médiane/p95, delta CU sur `CommandRunner` simulé) + smoke réel Colab (`0` orphelin) | `fibaccel run`/`bench` sur `--target colab` (déploiement binaire via `colab ssh` `< build/fib_flint`, sans PTY), `scripts/check-colab-smoke.sh`, `docs/audits/j0-cpu-flint.md` (`lscpu`, `free -h`, *n*=10⁸..10¹⁰, CU/h réel), mise à jour `contracts/feature_map.md` (`bench`/Colab) et `CONTEXT.md` (`J0→J1`). Valid : `make check-colab-smoke` + revue factuelle contexte vierge `j0-cpu-flint.md` + approbation humaine `ADR-0001` *Accepted* (`IA-R4`). |
| **`T06`** | `J1` | Moteur GPU `cuda-cufft` FP64 R2C, `SignedCarryOp` et garde `maxROE` | `T02`, `T04` | Tests hôte/GPU : table `b(N_fft)`, découpage signé équilibré, `SignedCarryOp` (`0x24`, 19 683 triplets, `N_ext = N_fft + 6`), injection `maxROE >= 0,40` / `NaN` / `fabs(val_i) >= 2⁵²` (rouge → vert : reprise `b-1` ou code `3`), garde `perfRatio > 8` (code `4`), protocole JSONL | `engines/cuda/` (`cufft_fp64.cu`, `carry_cub.cuh`, `takahashi.cu`), `scripts/build-cuda-wsl.sh` + repli `--remote-build`, mise à jour `contracts/feature_map.md` (refus pré-vol `T4`/`L4`/`G4` `0 CU`). Valid : `make check-wsl` + parité SHA-256 GPU *n*=10⁶..10⁸ + revue anti-tautologie `IA-R3` avant CU GPU. |
| **`T07`** | `J1` | Validation et banc `cuda-cufft` sur `A100` 80 Go / `H100` | `T05`, `T06` | Tests orchestrateur repli `--remote-build` + refus pré-vol `T4`/`L4`/`G4` (code `2`, 0 CU) ; certificats réels *n*=10⁸..10¹⁰ | `docs/audits/j1-cuda-cufft.md` (parité SHA-256 *n*=10⁸, certificats 10⁹/10¹⁰, `maxROE` observé, courbes pur/chaud/froid vs `cpu-flint` et `FibGo`), mise à jour `contracts/feature_map.md` (`--remote-build`) et `CONTEXT.md` (`J1→J2`). Valid : `fibaccel bench --target colab --accelerator A100 --high-mem --engine cuda-cufft 100000000 1000000000 10000000000` + `0` orphelin (`IA-R4`) + revue factuelle contexte vierge (`IA-R3`). |
| **`T08`** | `J2` | Noyaux CUDA NTT 2 premiers 64 bits (`p₁`, `p₂`) | `T06` | Tests unitaires arithmétique `p₁`/`p₂` (PTX `mul.hi.u64`/`addc.cc.u64`), racines primitives `2^k`, `INTT(NTT(a)) == a`, borne acyclique `L(2⁴⁸−1)² < p₁p₂` jusqu'à `N=2³¹, b=48` (validation rouge → vert) | `engines/cuda/include/primes_ntt.cuh`, `engines/cuda/src/ntt_2p64.cu`, suite tests NTT, fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120`. Valid : `make build-cuda` + tests NTT + revue indépendante `IA-R3`. |
| **`T09`** | `J2` | Reconstruction CRT `uint128`, `CarryOp` CUB et VRAM 2 tampons | `T07`, `T08` | Tests unitaires CRT (`r1 >= P2`, `x = 0, P−1`), `CarryOp` (`0x01`, 27 triplets) + signe `±2` Takahashi (`k` pair/impair), garde pré-allocation `V_alloc` (code `4` avant OOM, rouge → vert), parité SHA-256 *n*=10⁶..10⁸ | `engines/cuda/src/crt_carry.cu`, moteur complet `--engine cuda-ntt` intégré à `fibaccel`, mise à jour `contracts/feature_map.md` (`cuda-ntt`). Valid : parité SHA-256 *n*=10⁸ + certificats *n*=10⁹..10¹⁰ + audit anti-tautologie `IA-R3`. |
| **`T10`** | `J2` | Banc comparatif multi-GPU (`A100` / `G4` / `H100`) et ADR `H100` | `T07`, `T09` | Concordance déterministe croisée (`cuda-ntt` vs `cuda-cufft` vs `cpu-flint`) sur mêmes défis | `docs/audits/j2-cuda-ntt-compare.md` (latences pur/chaud/froid, débit effectif, CU/calcul sur `A100` 80 Go, `G4` 96 Go, `H100` 80 Go) + `docs/adr/0002-h100-specialization.md` (`cuFFTDx` / 3×50b FMA FP64), mise à jour `CONTEXT.md` (`J2→J3`). Valid : audits archivés + `0` orphelin + revue factuelle contexte vierge (`IA-R3`) + validation humaine *one-way door* `ADR-0002` (`IA-R4`). |
| **`T11`** | `J3` | Optimisation VRAM *in-place* (*n*=10¹¹+), `flint_mpn_*` > `mpz_t` et export streamé | `T07`, `T09` | Tests budget VRAM/RAM aux bornes (*n*=10¹¹, mixte `3·2³⁰` sur `G4`, > `1,98×10¹¹` sur `mpn`), export `--export-bin` (+ `--zstd`) vérifié par `fibaccel verify` (simulé + *n*=10⁸ réel) | Tampons *in-place* GPU, chemin 64 bits `mpn` sur RAM hôte, streaming `colab ssh -- cat ... </dev/null` sans PTY, mise à jour `contracts/feature_map.md` (export streamé `J3`). Valid : certificat *n*=10¹¹ validé + `fibaccel verify --parity` (binaire compilé) sur export *n*=10⁸ + `0` orphelin (`IA-R4`) + revue `IA-R3`. |
| **`T12`** | `J3` | Audit final de record, documentation consolidée et ADR `FibGo` | `T10`, `T11` | `make check`, `make check-wsl`, `fibaccel-verify` complet, vérification non-régression `../FibGo` (`check.sh` / `check.ps1` intact) | `docs/audits/j3-scale-record.md`, `FibAccel/README.md` (chiffres exclusivement mesurés, 0 estimation § 3.5), `CONTEXT.md` consolidé (index minimal sans prose accumulée, `IA-R5`), `docs/adr/0003-integration-fibgo.md`. Valid : `make check` + `make check-wsl` + rejeu complet `fibaccel-verify` + revue factuelle contexte vierge (`IA-R3`) + approbation humaine *one-way door* `ADR-0003` (`IA-R4`). |

## 10. Hors périmètre

Sont explicitement exclus de ce PRD (J0–J3) :

- Toute modification de `FibGo/` ou `FibPolyglotte/`, l'ajout de dépendances réseau/CUDA/WSL dans `FibGo/`, et toute altération des 47 arêtes de `FibGo/internal/arch_test.go`.
- L'accélération TPU Colab (`v5e-1`/`v6e-1`) sur le chemin de vitesse pure (seul un bac exploratoire isolé `tpu-exp/` est permis, hors portes `check*`).
- Les instances cloud facturées à la carte hors abonnement Colab, le calcul distribué multi-GPU/multi-nœuds, `y-cruncher` (*closed-source*), `NVlabs/CGBN` (limité à 32 Kbits), la NTT 3 premiers 31 bits et Schönhage–Strassen pur sur GPU.
- La conversion décimale par défaut, le rapatriement automatique du nombre complet sans `--export-bin`/`--export-dec`, les listes de termes (`--list`), les indices négafibonacci (*n* < 0), une interface TUI, un mode serveur/daemon, la complétion de shell, des images Docker, un workflow GitHub Actions propre à `FibAccel/`, et l'implémentation d'un moteur spécialisé `H100` (`cuFFTDx` ou 3×50b FMA FP64) avant l'ADR `T10`.
- **Gouvernance IA hors périmètre (`IA-R3`–`IA-R5`)** : le remplacement d'un oracle mathématique exact par un juge LLM ; l'exécution autonome non bornée ou sans approbation humaine sur des *one-way doors* (budget CU > 25/30, écriture dans `FibGo/`/`FibPolyglotte/`, gestion automatique de `gcloud auth` ou de `mcp_config.json`) ; l'accumulation de règles correctives en prose (*applied learnings*) dans `CONTEXT.md` ou dans des commentaires d'excuse en lieu et place de contrôles déterministes.

## 11. Pièges techniques et registre des risques

### 11.1 Pièges techniques (vérifiés localement, relevés externes `EXT-01`–`EXT-05` et discipline IA `IA-R1`–`IA-R5`)

- **FLINT 3.6 et GMP 6.3.0** *(internes sources : relevés externes à reconfirmer en `T04`, `EXT-01`)* : `fmpz_fib_ui` délègue à `mpz_fib_ui` mono-thread dès *n* ≥ 184 ; `mpz_t._mp_size` (32 bits signé sur LP64) plafonne dur à `n = 1,9797 × 10¹¹` ; `apt install libflint-dev` sur Ubuntu 24.04 Noble livre FLINT 3.0.1 sans `radix` ni `--enable-avx2` ; `mpn_ctx_best_profile` rejette tout profil `np` non divisible par `nthreads` (effet `k = 7` à *n* = 10¹¹) ; `fft_small` utilise `vec8d` (2× `__m256d` AVX2/FMA) et ne requiert pas AVX-512.
- **CUDA 13.0 et arithmétique GPU** : `cudaDeviceProp::singleToDoublePrecisionPerfRatio` est retiré en CUDA 13.0 → utiliser `cudaDeviceGetAttribute(..., cudaDevAttrSingleToDoublePrecisionPerfRatio)` ; `G4` (RTX PRO 6000 Blackwell, 96 Go GDDR7) a un ratio FP64 de `1/64` (`perfRatio = 64`), inadapté à `cuda-cufft` mais optimal pour `cuda-ntt` ; `INT64` est émulé par `IMAD` 32 bits sur CC 7.5–12.0 ; dans le CRT 2 premiers, `p₁ > p₂` impose une pré-réduction `r1 >= P2` si l'on réduit mod `p₂` (évitée par la forme optimisée mod `p₁` avec `p₂⁻¹ mod p₁ = 0x55555555`) ; `CarryOp` et `SignedCarryOp` sont associatifs mais **non commutatifs** (`left` = indices inférieurs, `right` = indice supérieur) ; ne jamais compter `V_guard` à la fois dans `V_alloc` et dans `free_bytes − V_guard`.
- **Go, PowerShell 5.1, JSON et `FibGo`** : `go run` écrase le code de sortie par `1` et pollue `stderr` ; sous PowerShell 5.1, `&&`/`||` sont invalides (utiliser `;` et `$LASTEXITCODE`) et `Set-Content -Encoding UTF8` ajoute un BOM `EF BB BF` + CRLF cassant le YAML de `SKILL.md` ; les entiers 64 bits `> 2⁵³` perdent en précision dans les parseurs JSON JS/jq → encodage en chaînes décimales ASCII dans `CHALLENGE`/`PROOF` ; les limbs binaires ont une entropie ~8 bits/octet (`zstd` donne ~1,00× et sert au cadrage xxHash64) ; `../FibGo/fibcalc` interdit les arguments positionnels et `fibonacci_golden.json` utilise la clé `"result"` ; `math/big` n'offre ni `Log` ni `Exp` (Binet de `top18_digits` à implémenter, § 4.4) ; sous PowerShell 5.1, la sortie capturée d'un exécutable natif (`wsl ...`) est décodée selon `[Console]::OutputEncoding` (page OEM par défaut) : la passer en UTF-8 avant toute capture de texte non ASCII.
- **`google-colab-cli`, `colab-mcp` et Antigravity** *(détails internes : relevés externes à reconfirmer en `T03`/`T05`, `EXT-02`/`EXT-03`)* : placer `--auth=adc` **avant** la sous-commande ; ne jamais appeler `colab auth` (TTY distant) ; réserver `--timeout 0` (ou un délai explicite, `EXT-02`) à `colab exec`/`run` silencieux (jamais sur `colab ssh`, dont le provisioning HTTP utilise `COLAB_CLI_REQUEST_TIMEOUT`) ; `ssh-rsa` est rejeté en HTTP 400 (`ed25519`/`ecdsa` requis) ; `colab upload`/`download` encode en Base64 en RAM et perd `+x` → streamer via `colab ssh` sans PTY (`</dev/null` en téléchargement, `< fichier` ou tube Go en téléversement/JSONL) ; le jeton proxy expire après 1 h ; `colab-mcp` doit tourner côté Windows natif (`webbrowser.open_new` + `ws://localhost`), ne doit pas reprendre `"timeout"` (en ms, propre à Gemini CLI) et refuse toute seconde connexion onglet en WebSocket `1013`.
- **Construction assistée par IA (`IA-R1`–`IA-R5`)** : s'arrêter dès que le code « a l'air fini » ou que les tests unitaires passent sans exercer le binaire compilé réel (`t=252s`, `IA-R1`/`IA-R2`) ; laisser l'agent bâtisseur noter son propre diff ou produire des tests tautologiques en miroir de l'implémentation (`IA-R3`) ; recopier une estimation analytique (§ 3.5) comme mesure réelle dans `README.md` ou un audit ; empiler des règles correctives en prose (*applied learnings*) dans `CONTEXT.md` au lieu de les convertir en contrôle `PASS/FAIL` validé rouge → vert ; tolérer des commentaires d'excuse ou `//nolint` non justifiés ; automatiser une boucle interne défectueuse qui multiplie le *slop*, les tokens et les CU sans nouveau contrôle déterministe (`IA-R5`).

### 11.2 Registre des risques

Les risques techniques ci-dessous sont opérationnalisés sous les identifiants `R1`–`R12` dans [`PLAN.md`](PLAN.md) § 6 et complétés en miroir par les risques de construction avec l'IA **`R13`–`R16`** :

| Risque | Parade |
|---|---|
| Estimations de latence GPU/CPU non encore mesurées en direct | Présentation explicite comme estimations analytiques (§ 1, § 3.5) ; remplacement systématique par des audits mesurés dès `J0` (`j0-cpu-flint.md`) et `J1` (`j1-cuda-cufft.md`), revus à contexte vierge (`IA-R3`). |
| Fuite de Compute Units (session oubliée, erreur, `Ctrl+C` ou `SIGKILL`) | Défaut `--target local` (0 CU) ; pré-vol complet avant `colab new` ; `SessionGuard` idempotent (`sync.Once`) armé **avant** `colab new` sous `context.WithoutCancel` sur `SIGINT`/`SIGTERM` ; commande de rattrapage `fibaccel colab stop-all --yes` libérant aussi les orphelins `[?]` ; plafonds `25/30 CU` (*one-way door*, `IA-R4`) ; test smoke vérifiant 0 orphelin. |
| Instruction illégale `SIGILL` (écart CPUID entre hôte local Arrow Lake et Xeon Colab sur `build/fib_flint` statique) | Compilation GMP 6.3.0 avec `--enable-fat` et `CFLAGS="-O3 -march=haswell -mavx2 -mfma -fPIC"` sur MPFR, FLINT 3.6.0 (`--enable-avx2`) et `build/fib_flint` (§ 6.2), vérifiée sur VM réelle dès `T05`. |
| Indisponibilité momentanée d'un GPU premium ou quota Colab (`HTTP 412`/`429`, taux CU/h non contractuels) | Fatbinary multi-architectures `sm_75;sm_80;sm_89;sm_90;sm_120`, repli automatique ou manuel `H100` → `A100` 80 Go → `G4` → CPU High-RAM, et sortie propre en code `4` avec diagnostic explicite. |
| Plafond ALU `INT32` ralentissant la NTT 2×64 bits face à la FFT FP64 sur `H100` | Séquencement `J1` (`cuda-cufft` FP64) avant `J2` (`cuda-ntt`) garantissant un étalon rapide dès `J1`, puis arbitrage mesuré sur `H100` dans `docs/adr/0002-h100-specialization.md` (`T10`). |
| Dépassement silencieux d'erreur d'arrondi FP64 dans `cuda-cufft` | Table conservatrice `b(N_fft)`, réduction obligatoire `maxROE < 0,40` et `max_i fabs(val_i) < 2⁵²` à chaque carré, avortement immédiat code `3` sur `NaN`/`Inf`, reprise automatique à `b − 1` sur opérandes intacts, avortement code `3` si hors borne, et protocole *commit-then-challenge* à 8 premiers 64 bits disjoints. |
| Échec OOM brutal sur GPU ou VM CPU aux tailles extrêmes (*n* ≥ 10¹¹) | Garde pré-allocation `V_alloc ≤ min(0,92 · free_bytes, free_bytes − 1 GiB)` et `V_ram ≤ 0,90 · MemAvailable` avant allocation (code `4`), contournement intégral de `mpz_t` via `flint_mpn_*`, et extension mixte `3 · 2³⁰` sur `G4` 96 Go (`J3`). |
| RAM hôte effective des VM GPU Colab inférieure aux relevés antérieurs (84–176 Go) | Mesure réelle `lscpu` / `free -h` imposée dès `J0` (`T05`) et consignée dans `docs/audits/j0-cpu-flint.md` avant dimensionnement `J3`. |
| Blocage trousseau WSL, clé SSH rejetée, BOM PowerShell 5.1 ou jeton proxy expiré | Authentification `--auth=adc` (4 scopes) vérifiée par `fibaccel colab doctor`, génération `ed25519`, écriture `SKILL.md` sans BOM + LF (gardée par `invariants_test.go`), et commandes SSH courtes renouvelant le jeton proxy `< 1 h`. |
| Saturation réseau/disque lors d'un export complet à *n* = 10¹¹ (8,08 GiB incompressibles) | Certificat `< 2 Ko` seul par défaut ; export binaire opt-in (`--export-bin`) streamé sans PTY via `colab ssh </dev/null` (jamais `colab download` Base64). |
| Régression involontaire dans `FibGo/` ou `FibPolyglotte/` | Isolation totale dans `FibAccel/` (*one-way door* `IA-R4`), lecture seule de `../FibGo/fibcalc` et `fibonacci_golden.json`, `git status` vide vérifié en porte `check-wsl`, et vérification de non-régression `../FibGo` incluse dans `T12`. |
| Mauvaise configuration `colab-mcp` ou exposition de secrets locaux dans `mcp_config.json` | Fusion documentée de la seule clé `mcpServers.colab-mcp` (`command` + `args`) côté Windows natif ; `colab doctor --check-mcp` ne lit ni n'affiche aucune autre clé ni valeur secrète. |
| Faits externes (internes FLINT 3.6.0, `google-colab-cli`, `colab-mcp`, images Colab, CUDA 13.0, latences) divergents de la spécification | Reconfirmation obligatoire contre les sources épinglées et environnements réels aux tickets `T03`–`T07` et `T10`–`T11` (registre `EXT-01`–`EXT-06` dans [`PLAN.md`](PLAN.md) § 3.3) ; constantes mathématiques gardées nativement par les suites de tests compilées Go (`T02`), C (`T04`) et CUDA (`T06`/`T08`/`T09`). |
| **`R13` — Faux vert, tests tautologiques ou biais positif d'auto-évaluation (`IA-R3`)** | Séparation stricte *Builder ≠ Grader* avec revue indépendante à contexte vierge (et passe inter-modèles si critique), audit anti-tautologie des tests (exclusion des tests miroirs, relâchements d'assertions et drapeaux dégradés `--no-fibgo`/`--allow-slow-fp64`), oracles externes 100 % déterministes et recoupement factuel de tous les audits/ADR/`README.md`. |
| **`R14` — Échec non capté en usage réel malgré tests unitaires et compilation verts (`IA-R2`)** | Carte `contracts/feature_map.md` (§ 5.6) et skill persistant `.agents/skills/fibaccel-verify/SKILL.md` (§ 7.4) rejoués systématiquement sur le **binaire compilé réel** (`build/fibaccel(.exe)`, jamais `go run`), avec dossier de preuve observable exigé avant clôture (`IA-R1`). |
| **`R15` — Franchissement non autorisé d'une *one-way door* (`IA-R4` : fuite CU, écriture `FibGo/`/`FibPolyglotte/`, exposition secrets ADC/`mcp_config.json`, rupture `"FIBC"` v1 / JSONL / ADR)** | Matrice *One-Way Doors* (§ 8.1) adossée à des blocages durs techniques (défaut `local` `0 CU`, `SessionGuard`, plafonds `25/30 CU`, `--yes` hors TTY, contrôle `git status ../FibGo ../FibPolyglotte`, test anti-fuite `doctor --check-mcp`, vecteurs `"FIBC"` v1) et validation humaine explicite sur ADR et dérogations. |
| **`R16` — Spirale de *slop*, empilement de règles en prose ou commentaires d'excuse sans contrôle déterministe (`IA-R5`)** | Primauté de `internal/invariants_test.go` et des portes `check*` sur toute règle en prose ; `CONTEXT.md` borné au rôle d'index minimal ; boucle *Correction → Check* en session fraîche validée rouge → vert ; interdiction des commentaires d'excuse et `//nolint` non justifiés ; plafond anti-boucle d'itérations ([`PLAN.md`](PLAN.md) § 5.4). |

## 12. Historique des révisions

| Version | Date | Changements |
|---|---|---|
| 1.0 | 2026-12-05 | Version initiale. |
| 1.1 | 2026-12-05 | Audit de validation (archivé dans l'historique Git au commit `83fd139`, retiré de l'arbre de travail au commit `1011a05`) : constantes mathématiques recalculées sans écart (71 vérifications). Corrections : repères `FibGo` (§ 1, § 3.5) ; borne de l'extension NTT mixte, 2,227 × 10¹¹ (§ 3.4) ; plafonds RAM de `cpu-flint` (§ 1, § 3.2, `A6`) ; plafonds `cuda-cufft` (§ 3.5) ; intégration Antigravity (§ 7). Ajouts : règle de non-tautologie et modèle de menace, échantillonnage par rejet des défis, borne de 2 048 o par ligne JSONL (§ 4.2) ; correspondance des codes des workers (§ 5.4) ; arité positionnelle et moteur effectif (§ 5.1–5.2) ; schémas `bench`/`colab` (§ 5.3) ; définition de `W_carry` (§ 3.3) ; traçabilité O → A → T (§ 8). |
| 1.2 | 2026-12-05 | **Version finale pour lancement du développement** (audit croisé mathématiques/algorithmes, opérations/CLI et cohérence `PLAN.md`). Correctifs mathématiques et GPU : inégalité stricte `w_i > 2^(b−1)` du découpage signé (`M-01`) ; réduction mod `p₂` en 3 passes exactes (`M-02`) ; garde `max_i fabs(val_i) < 2⁵²` et avortement immédiat code `3` sur `NaN`/`Inf` dans `cuda-cufft` (`M-05`, `M-06`/`P-16`) ; qualification des plafonds VRAM `cuda-cufft` sur 80 GiB (`M-03`) et `cuda-ntt` sur `T4`/`L4` (`M-09`) ; libération de `a` avant `S_a` + halos inter-tuiles `W_halo` dans `W_cub(N)` (`M-04`) ; borne `n ≤ 1,4847 × 10¹¹` en `O3` (`M-07`/`P-19`) ; loi de Percival (`M-08`) ; bornes `3 · 2³⁰` (`M-10`) ; indexation `CarryOp` tuilé (`M-11`) ; calcul `L` `"FIBC"` v1 sans débordement `uint64` (`M-12`) ; précision `top18_digits` uniformisée à `320` bits (`M-13`) ; arrondis/comptages § 3.3 et § 4.2–4.3 (`M-14`). Correctifs CLI, build et opérations : exception `stdout` `colab doctor`/`stop-all` sur code `4` (`O-01`) ; `SessionGuard` armé avant `colab new` (`O-03`) ; `stdin` actif sur déploiement/JSONL `colab ssh` (`O-02`) ; retrait `--timeout 0` sur `colab ssh` (`O-06`) ; build statique `cpu-flint` (`--enable-fat`, `--with-pic`/`-fPIC`, `xz-utils`, `O-04`/`P-22`/`O-24`) ; décompression `--decompress-zstd` et codes `verify` (`O-05`/`P-22`) ; portabilité Linux/WSL et `%USERPROFILE%` (`O-07`/`O-20`) ; valeurs nulles/locales `--json`, séquence d'export post-`PROOF` et stats `bench` (`O-12`) ; cas limites CLI (`O-13`, `O-14`, `P-17`, `P-18`) ; ordre `make check`/`check.ps1` et repli `FibGo` (`O-10`, `O-15`) ; suppression des liens cassés v1.1 + ajout `PLAN.md` § 6.1 (`O-08`/`P-06`/`P-07`) ; statut épistémique `EXT-01`–`EXT-06` (`O-11`/`P-04`) ; bloqueurs `T09`/`T11` (`O-09`) ; `.gitattributes`, livrables `T01`/`T04` et traçabilité `O → A → T` (`O-16`, `O-17`, `O-18`) ; § 7 Antigravity/WSL (`O-19`, `O-20`) ; `A6` pont sous-processus (`P-23`) ; risque `SIGILL` § 11.2 (`O-24`). |
| 1.3 | 2026-12-05 | **Intégration complète des 5 règles de construction avec l'IA (`IA-R1`–`IA-R5`)**, synchronisée avec `PLAN.md` v1.2 (source : *SpaceX Engineer Explains: The New Rules of Building With AI*, Nate Herk, 2026-12-05, `M7DZS0WnrGA`, repère `t=252s`). Ajouts et révisions : thèse vérification + contrats de preuve `O1`–`O5` (§ 1) ; isolation `FibGo/` qualifiée *one-way door* et proportionnalité Production vs `tpu-exp/` (§ 2) ; gardes déterministes, preuves exécutables et règle de remplacement factuel (§ 3.2–§ 3.5) ; immutabilité `"FIBC"` v1, séparation *Builder ≠ Grader* et tests négatifs rouge → vert (§ 4.1–§ 4.2) ; verrou financier CU `25/30` (§ 5.5) et *Feature Map* `contracts/feature_map.md` (§ 5.6) ; arborescence § 6.1 complétée de `internal/invariants_test.go` (0 nouveau paquet Go, 9 paquets / 9 arêtes intacts), `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md`, rôle minimal de `CONTEXT.md` et primauté des contrôles déterministes (§ 6.1–§ 6.3) ; skill persistant `fibaccel-verify` (§ 7.4) ; restructuration de § 8 en `§ 8.1` (cadre `IA-R1`–`IA-R5` + matrice *One-Way/Two-Way Doors*), `§ 8.2` (seams TDD, oracle indépendant et revue *Builder ≠ Grader*), `§ 8.3` (*Definition of Good*, `A1`–`A6` enrichis et nouveau critère `A7`), `§ 8.4` (traçabilité `O → A → IA-R → T`) ; jalons `J0`–`J3` et tickets `T01`–`T12` enrichis de preuves/parcours/revues (§ 9) ; gouvernance IA hors périmètre (§ 10) ; pièges IA (§ 11.1) et risques `R13`–`R16` synchronisés avec `PLAN.md` § 6 (§ 11.2). Aucune modification des constantes mathématiques, matérielles, `"FIBC"` v1, JSONL ni du contrat CLI. |
