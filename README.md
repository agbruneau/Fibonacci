# Fibonacci

> **Monorepo `agbruneau/Fibonacci` (ici)** · [Architecture globale](docs/architecture/README.md) · [`FibCPU/` (FibCalc)](FibCPU/README.md) · [`FibPolyglotte/` (Fib)](FibPolyglotte/README.md) · [`FibGPU/`](FibGPU/README.md)

Trois laboratoires d'expérimentation qui prennent un problème volontairement simple, calculer F(n), comme banc d'essai : la réponse est exactement vérifiable, plusieurs algorithmes se comparent entre eux, et le coût grandit avec n, si bien que tout écart de conception se mesure.

| Projet | Dossier | Dépôt d'origine | En bref |
|---|---|---|---|
| [**FibCalc**](FibCPU/README.md) | [`FibCPU/`](FibCPU/) | [agbruneau/FiboGo](https://github.com/agbruneau/FiboGo) | Calculateur haute performance en Go : Fast Doubling de Takahashi, matrices Strassen-Winograd, FFT Schönhage-Strassen récursive, parallélisme adaptatif, PGO, interface TUI. |
| [**Fib**](FibPolyglotte/README.md) | [`FibPolyglotte/`](FibPolyglotte/) | [agbruneau/FiboPolyGlotte](https://github.com/agbruneau/FiboPolyGlotte) | Une même CLI écrite quatre fois (Go, Rust, TypeScript, Python) sous un contrat commun vérifié à l'octet près. |
| [**FibGPU**](FibGPU/README.md) | [`FibGPU/`](FibGPU/) | *(natif au dépôt)* | Calculateur exact accéléré sur CPU AVX2 (FLINT 3.6.0) et GPU CUDA (`cuFFT` FP64, NTT 2×64 bits + CRT + CUB), orchestré en Go en local (`0 CU`) ou sur Google Colab (opt-in). |

FibCalc et Fib ont été intégrés ici en totalité depuis leur dépôt d'origine (`FiboGo@6b51364`, `FiboPolyGlotte@18877d5`), où demeure leur historique de commits antérieur ; les évolutions ultérieures (dont FibCalc `v5.1.0`) et FibGPU sont développées directement dans ce dépôt. Les guides [`FibCPU/README.md`](FibCPU/README.md), [`FibPolyglotte/README.md`](FibPolyglotte/README.md) et [`FibGPU/README.md`](FibGPU/README.md) détaillent l'installation, l'utilisation, les mesures et l'état vérifié de chaque sous-projet.

## Cloner

```bash
git clone https://github.com/agbruneau/Fibonacci.git
```

## FibCalc (`FibCPU/`)

Calcul de nombres de Fibonacci arbitrairement grands, jusqu'à n = 100 000 000 dans les mesures du dépôt (`v5.1.0`). Le projet sert aussi de terrain pour la méthode logicielle : Clean Architecture (22 paquets, 47 arêtes), tests golden et property-based, ADR et porte qualité locale.

- **Prérequis** : Go 1.26.1 ou plus (CGO + `libgmp-dev` optionnels pour `-tags gmp`).
- **Démarrage** :

  ```bash
  cd FibCPU
  go build -o fibcalc ./cmd/fibcalc
  ./fibcalc -n 100 -c
  ```

  Sous Windows : `go build -o fibcalc.exe ./cmd/fibcalc`, puis `.\fibcalc.exe -n 100 -c`.
- **Porte qualité** : `.\scripts\check.ps1` sous Windows, ou `bash scripts/check.sh` sous Linux/WSL (plancher de couverture 90 %, dernière mesure 93,3 %).
- **Licence** : Apache 2.0 ; le code dérivé de `bigfft` reste sous BSD-3-Clause ([`FibCPU/NOTICE`](FibCPU/NOTICE)).
- **Documentation** : [`FibCPU/README.md`](FibCPU/README.md), [`FibCPU/docs/ARCH.md`](FibCPU/docs/ARCH.md), [`FibCPU/docs/architecture/README.md`](FibCPU/docs/architecture/README.md), [`FibCPU/docs/audits/HISTORY.md`](FibCPU/docs/audits/HISTORY.md) et [`FibCPU/docs/adr/`](FibCPU/docs/adr/).

## Fib (`FibPolyglotte/`)

Terrain d'essai académique pour explorer, avec Claude Code, les [skills d'ingénierie de Matt Pocock](https://github.com/mattpocock/skills), du PRD à la revue de code. Les quatre implémentations ne partagent aucun code ; elles ne se rejoignent que par le contrat de la CLI et un oracle de test.

- **Prérequis** : Go 1.26+, Rust stable (édition 2024), Node 24.2+ (ou 22.18+) avec npm, Python 3.12+.
- **Démarrage** :

  ```bash
  cd FibPolyglotte
  npm install
  npm run contract
  ```
- **Porte qualité** : `npm run check` (analyse statique, tests unitaires et 99 cas de contrat sur les quatre langages), `npm run bench` et `npm run differentiel`.
- **Licence** : Apache 2.0 ([`LICENSE`](LICENSE)).
- **Documentation** : [`FibPolyglotte/README.md`](FibPolyglotte/README.md), [`FibPolyglotte/contracts/README.md`](FibPolyglotte/contracts/README.md), [`FibPolyglotte/CONTEXT.md`](FibPolyglotte/CONTEXT.md), [`FibPolyglotte/docs/cas-de-test.md`](FibPolyglotte/docs/cas-de-test.md) et [`FibPolyglotte/docs/adr/`](FibPolyglotte/docs/adr/).

## FibGPU (`FibGPU/`)

Accélération matérielle du calcul exact de F(n) massif combinant un moteur CPU AVX2 multithreadé (`cpu-flint` sur FLINT 3.6.0 / `flint_mpn_*`) et deux moteurs GPU CUDA (`cuda-cufft` FP64 R2C, puis `cuda-ntt` déterministe à 2 premiers 64 bits + CRT + CUB), pilotés par la CLI Go autonome `fibgpu` avec format canonique `"FIBC"` v1, vérification *commit-then-challenge* (`< 2 Ko`) et intégration Google Colab opt-in via WSL (`0 CU` par défaut).

- **Prérequis** : Go 1.26+ (zéro dépendance Go tierce) ; WSL Ubuntu 24.04 avec GCC, FLINT 3.6.0 et CUDA 13.0 selon les moteurs natifs compilés.
- **Démarrage** :

  ```bash
  cd FibGPU
  go build -trimpath -o build/fibgpu ./cmd/fibgpu
  ./build/fibgpu --version
  ./build/fibgpu verify --no-fibcpu contracts/fib_94.fibc
  ```

  Sous Windows : `go build -trimpath -o build\fibgpu.exe ./cmd/fibgpu`, puis `.\build\fibgpu.exe --version` et `.\build\fibgpu.exe verify --no-fibcpu contracts\fib_94.fibc`.
- **Porte qualité** : `.\scripts\check.ps1` sous Windows (`0 CU`, couverture 90,2 %), ou `make check` / `bash scripts/check.sh` et `make check-wsl` sous Linux/WSL (`0 CU` ; `make check-colab-smoke` opt-in).
- **Licence** : Apache 2.0 ([`LICENSE`](LICENSE)).
- **Documentation** : [`FibGPU/README.md`](FibGPU/README.md), [`FibGPU/CONTEXT.md`](FibGPU/CONTEXT.md), [`FibGPU/contracts/feature_map.md`](FibGPU/contracts/feature_map.md), [`FibGPU/docs/colab-antigravity-setup.md`](FibGPU/docs/colab-antigravity-setup.md) et [`FibGPU/docs/adr/0001-architecture.md`](FibGPU/docs/adr/0001-architecture.md).

## Organisation

```text
Fibonacci/
├── README.md           vue d'ensemble et navigation du monorepo
├── LICENSE             Apache 2.0, pour tout le dépôt
├── NOTICE              droits d'auteur et code tiers
├── docs/architecture/  document d'architecture de solution (SAD condensé, exhaustif MD/PDF, fiches et présentation HTML)
├── FibCPU/             FibCalc (README.md, docs/architecture/README.md) — issu de agbruneau/FiboGo
├── FibPolyglotte/      Fib (README.md, contracts/README.md) — issu de agbruneau/FiboPolyGlotte
└── FibGPU/             FibGPU (README.md) — accélération CPU AVX2 (FLINT 3.6.0) et GPU CUDA
```

Le [document d'architecture de solution (SAD)](docs/architecture/README.md) — structuré selon le chapitre 17 du *Solutions Architect's Handbook* (4e éd.) — présente l'architecture globale du monorepo, chacune des trois approches et leur [analyse comparative](docs/architecture/analyse-comparative-et-decision.md). Il est complété par une [version détaillée exhaustive en Markdown](docs/architecture/SAD-architecture-detaillee.md), sa [version PDF imprimable](docs/architecture/SAD-architecture-detaillee.pdf) et une [présentation HTML interactive](docs/architecture/presentation.html) autonome hors ligne. Chaque projet garde ses propres fichiers de configuration (`.gitignore`, `.gitattributes`, `go.mod`, `package.json`…) dans son dossier ; les commandes se lancent depuis ce dossier.

## Limites de l'intégration

- **Historique.** Les commits et étiquettes d'origine (FibCalc `v3.0.0` à `v5.0.0`, intégration de `FiboGo@6b51364` et `FiboPolyGlotte@18877d5`) restent dans `agbruneau/FiboGo` et `agbruneau/FiboPolyGlotte` ; les hashes antérieurs cités dans leurs documents (comme `0590ab8`) ne se résolvent que là. Les évolutions ultérieures (dont FibCalc `v5.1.0`) et FibGPU vivent directement dans l'historique de `agbruneau/Fibonacci`.
- **Issues.** Les issues citées par Fib (`agbruneau/Fib#…`) sont celles de `agbruneau/FiboPolyGlotte` ; l'ancien nom redirige.
- **CI.** Le workflow `FibCPU/.github/workflows/ci.yml` ne s'exécute pas ici : GitHub ne lit que le `.github/` de la racine. Il tourne dans `agbruneau/FiboGo`.
- **Chemins de module Go.** `FibCPU/` (`github.com/agbruneau/Fibonacci/FibCPU`) et `FibGPU/` (`github.com/agbruneau/Fibonacci/FibGPU`) utilisent tous deux un chemin de module du monorepo sous `github.com/agbruneau/Fibonacci/`.

## Licence

Tout le dépôt est sous [licence Apache 2.0](LICENSE), © 2026 André-Guy Bruneau. Le code tiers et ses licences sont recensés dans [`NOTICE`](NOTICE). `FibCPU/` garde sa propre copie de `LICENSE` et `NOTICE`, que son image Docker embarque.
