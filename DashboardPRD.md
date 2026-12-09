# DashboardPRD — Spécifications Produit & Techniques du Cockpit Web Fibonacci

| Champ | Valeur |
|---|---|
| **Document** | `DashboardPRD.md` (racine du dépôt `Fibonacci`) |
| **Version** | `1.0` |
| **Statut** | **Finalisé** — Spécification de référence (Régime **Production**) |
| **Date** | `2026-12-09` |
| **Module cible** | `cockpit/` (`github.com/agbruneau/Fibonacci/cockpit`, 5e module autonome, sans `go.work`) |
| **Modules pilotés** | `FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `tests/` (strictement intouchés) |
| **Portée** | Application Web locale (« cockpit pour jouer avec le repo ») |
| **Convention d'ancrage** | Les sections distinguent explicitement les **[Faits vérifiés]** dans le code source du dépôt des **[Choix de conception]** retenus pour le cockpit. |
| **Convention d'unités** | Préfixes binaires IEC (`Kio`, `Mio`, `Gio`, `Tio`, base `2^10`) partout pour RAM, VRAM, quotas et tailles exactes de fichiers (les capacités marketing GPU en SI décimal sont converties ou précisées entre parenthèses). |

### Historique des révisions

| Version | Date | Statut | Synthèse des changements |
|---|---|---|---|
| `0.9` | `2026-12-09` | Brouillon vérifié | Spécification initiale issue de l'analyse exhaustive des 4 modules du dépôt (`FibCPU`, `FibPolyglotte`, `FibGPU`, `tests`). |
| `1.0` | `2026-12-09` | Finalisé | Ré-audit complet contre le code source, revue d'architecture/sécurité senior et 25 décisions tranchées (`Q01..Q25`, Annexe A) : correction `//go:embed`, sécurité SSE/téléchargements, plafonds streaming `.fibc.zst`, scission Vue 3B local/Colab, complétude API/SSE et `AC-01..AC-12`. |

---

## Table des matières

1. [Résumé exécutif, vision produit et principes directeurs](#1-résumé-exécutif-vision-produit-et-principes-directeurs)
2. [Utilisateurs cibles, scénarios d'usage et critères de succès](#2-utilisateurs-cibles-scénarios-dusage-et-critères-de-succès)
3. [Cartographie technique exhaustive du dépôt piloté](#3-cartographie-technique-exhaustive-du-dépôt-piloté)
4. [Architecture technique du cockpit Web (`cockpit/`)](#4-architecture-technique-du-cockpit-web-cockpit)
5. [Spécifications fonctionnelles détaillées](#5-spécifications-fonctionnelles-détaillées)
6. [Design System & Ergonomie (UX/UI)](#6-design-system--ergonomie-uxui)
7. [Contrats API & Modèle de données](#7-contrats-api--modèle-de-données)
8. [Exigences non fonctionnelles, Sécurité et Stratégie de test](#8-exigences-non-fonctionnelles-sécurité-et-stratégie-de-test)
9. [Risques, mitigations, décisions d'architecture (ADR) et hors-périmètre](#9-risques-mitigations-décisions-darchitecture-adr-et-hors-périmètre)
10. [Feuille de route incrémentale et critères d'acceptation](#10-feuille-de-route-incrémentale-et-critères-dacceptation)
11. [Annexe A. Journal des décisions (`grill-me`)](#annexe-a-journal-des-décisions-grill-me)

---

## 1. Résumé exécutif, vision produit et principes directeurs

### 1.1 Vision produit

Le dépôt `Fibonacci` rassemble trois laboratoires indépendants autour du calcul exact de `F(n)` jusqu'à `10 000 000 000` (et au-delà sur GPU haute capacité), reliés uniquement par un contrat binaire commun (`"FIBC"` v1), une notation scientifique `O(1)` (`sci` / `--exp`) et une suite transversale de vérification (`tests/`). Aujourd'hui, piloter ces trois approches impose de jongler entre trois syntaxes CLI incompatibles, des scripts PowerShell/Bash/Node/Make, un routage Windows 11 / WSL2 manuel et des garde-fous de ressources ou de coûts Google Colab mémorisés par l'opérateur.

Le **Cockpit Web Fibonacci** (`cockpit/`) est une application Web **local-first**, livrée sous forme d'un binaire Go unique embarquant son interface React/TypeScript, conçue comme un véritable **poste de pilotage interactif pour jouer avec le dépôt** :

- **Exécuter et confronter en un clic** les 11 cibles locales de base (`FibCPU`, `FibPolyglotte`, `FibGPU`, plus `fibcpu:gmp` optionnelle sous Linux/WSL) et, sur opt-in explicite, les accélérateurs Google Colab (`cpu`, `T4`, `L4`, `A100`, `G4`, `H100`).
- **Observer en temps réel** les durées (`compute_ms` vs `wall_ms`), la télémétrie hôte/GPU, les journaux bornés et la parité cryptographique (SHA-256 bit-à-bit, 8 nombres premiers de défi, identités algébriques).
- **Explorer les spécialités de chaque module** sans perdre leurs capacités expertes : calibration et tuning de seuils `FibCPU`, gouvernance CU et `max_roe` `FibGPU`, duels différentiels et A/B appariés `FibPolyglotte`, inspection streaming `.fibc`/`.fibc.zst` et campagnes de conformité `tests/`.

### 1.2 Principes directeurs non négociables

| # | Principe | Ancrage dans le dépôt / Conséquence cockpit |
|---|---|---|
| **P1** | **Isolation stricte des 4 modules existants** | **[Fait vérifié]** `FibCPU/` (23 paquets / 48 arêtes, `internal/arch_test.go`), `FibPolyglotte/` (0 code partagé ADR-0001, 549 tests), `FibGPU/` (9 paquets / 9 arêtes, 10 invariants dont `MonorepoIsolation`, `ZeroThirdPartyDeps`) et `tests/` (0 dép. externe, 4 paquets) imposent des invariants stricts. **[Choix de conception]** `cockpit/` est un 5e module autonome à la racine (sans `go.work`). **Aucun fichier** de `FibCPU/`, `FibPolyglotte/`, `FibGPU/` ou `tests/` n'est modifié. |
| **P2** | **Garantie `0 CU` par défaut** | **[Fait vérifié]** `tests/runner` bloque tout appel Colab via `ErrColabForbidden`. **[Choix de conception]** Toute exécution par défaut est strictement locale (`0 CU`). Google Colab est derrière un interrupteur opt-in explicite, un pré-contrôle budgétaire, une confirmation UI et un bouton d'arrêt d'urgence permanent (`fibgpu colab stop-all --yes --json`). |
| **P3** | **Convergence 100 % binaire `O(1)` RAM** | **[Fait vérifié]** Les 3 modules ont éliminé toute conversion base 10 (`ADR-0016` `FibCPU`, `ADR-0006` `FibPolyglotte`, protocole v2 `FibGPU`) au profit de `"FIBC"` v1 et `sci` `O(1)`. **[Choix de conception]** Le backend traite tous les flux `.fibc`/`.fibc.zst` en streaming `O(1)` RAM (y compris `F(10B)` = `827,6 Mio`) et cantonne tout décodage décimal humain à `cockpit/` pour les petits termes uniques uniquement (`bitlen <= 65 536`, soit `N <= ~94 400`, jamais en mode liste, jamais persisté dans `runs.jsonl`, tronqué à `500` chiffres avec dépliage UI). |
| **P4** | **Vérification non tautologique** | **[Fait vérifié]** La confiance repose sur la parité SHA-256 inter-modules, l'oracle modulaire 8 nombres premiers (produit `> 2^501`), les bornes Binet 128 bits / intervalles et les identités algébriques croisées. **[Choix de conception]** Chaque duel ou inspection met en avant ces preuves indépendantes et signale toute discordance (`exit 3`) comme alerte critique. |
| **P5** | **Sécurité local-first et zéro shell** | **[Choix de conception]** Écoute stricte sur `127.0.0.1:<port>`, validation `Host`/`Origin`, aucune concaténation shell (`exec.CommandContext` partout, y compris via `wsl -e`), validation sur liste blanche de toutes les cibles, bornes et chemins confinés. |
| **P6** | **Honnêteté des mesures et des limites** | **[Choix de conception]** Le cockpit sépare systématiquement `compute_ms` et `wall_ms`, expose les seuils effectifs (ex. `~/.fibcalc_calibration.json`), affiche les limites matérielles avant lancement (RAM/VRAM/FP64) et absorbe de manière transparente les divergences connues des 3 CLI. |

---

## 2. Utilisateurs cibles, scénarios d'usage et critères de succès

### 2.1 Personas cibles

1. **Développeur / Chercheur en calcul haute performance (principal)** : modifie un moteur (NTT Go/Rust/TS, FFT `FibCPU`, kernels CUDA `FibGPU`), veut lancer un calcul ciblé, comparer `compute_ms` et `wall_ms` avant/après (A/B), inspecter un profil `pprof` ou `max_roe`, et vérifier la parité SHA-256 sans mémoriser 50 flags.
2. **Mainteneur qualité & conformité multi-modules** : vérifie l'état de santé de la machine (Windows + WSL2 + GPU + toolchains), reconstruit les cibles périmées, exécute les suites `tests/` (`standard`/`high`/`extreme`), les duels différentiels `FibPolyglotte`, ou inspecte un fichier `.fibc`/`.fibc.zst` exporté.
3. **Explorateur / Démonstrateur technique** : découvre le dépôt ou fait une démonstration en direct ; veut lancer un duel visuel `1M → 10B`, voir le point de croisement CPU vs GPU sur une courbe log-log, manipuler la précision `sci` `1..34`, ou lancer ponctuellement un `10B` sur A100 Colab en maîtrisant exactement le coût CU.

### 2.2 Scénarios d'usage (« User Journeys »)

| ID | Parcours | Déclencheur | Étapes clés dans le cockpit | Résultat attendu |
|---|---|---|---|---|
| **UJ-01** | **Premier démarrage & santé `0 CU`** | Lancement via `scripts/cockpit.ps1` ou `scripts/cockpit.sh` | Ouverture du navigateur sur `http://127.0.0.1:8765` → probe asynchrone `0 CU` des toolchains, binaires, WSL2, GPU local → détection de 2 cibles `stale` → clic sur « Reconstruire les cibles périmées » → suivi logs SSE | UI interactive en `< 1,5 s`, sonde complète des 11 cibles locales de base (+ `fibcpu:gmp` si compilée) en `< 5 s` (WSL2 démarré, hors build), aucune requête Colab lancée. |
| **UJ-02** | **Duel multi-modules `1B` ou `10B` avec preuve** | Choix `N = 10 000 000 000` dans le Studio | Sélection de `fibcpu:fast`, `poly:rust`, `fibgpu:cpu-flint`, `fibgpu:cuda-ntt` → pré-vol affiche estimations RAM/VRAM et signale `cuda-cufft` incompatible sur 16 Gio → lancement sérialisé automatique (`heavyRamMu` + `gpuLocalMu`) → streaming SSE des statuts et `nvidia-smi` | 4/4 cibles vertes, badge **Parité SHA-256 unanime** (`725499faec5b…`), tableau `compute_ms` vs `wall_ms`, export `.fibc` optionnel. |
| **UJ-03** | **Tuning & calibration `FibCPU`** | Ouverture du panneau expert `FibCPU` | Inspection de `~/.fibcalc_calibration.json` (version, âge vs `168h`, confiance `[0.0, 1.0]`) → lancement `--auto-calibrate` ou override explicite (`threshold`, `fft-threshold`, `gc-control=aggressive`, `GOMAXPROCS=12`, `--memory-limit 8G`) + capture `--cpuprofile` | Exécution reproductible avec seuils effectifs journalisés, comparaison contre le run précédent, téléchargement du `.pprof`. |
| **UJ-04** | **Run GPU Colab A100 opt-in gouverné** | Activation du commutateur Colab (`0 CU → opt-in`) | `colab doctor --json` + lecture `cu_balance` → sélection `A100` + `cuda-cufft` + `N = 10B` + `--session demo-a100 --keep` → modale de confirmation tarif (`~7,52 CU/h`) → bandeau persistant affiche session active + minuterie proxy `< 60 min` → clic « Arrêter toutes les sessions » en fin de démo | `compute_ms ~780 ms`, `max_roe < 0.40` affiché en jauge verte, `cu_delta` archivé, `0` session orpheline `[?]` après `stop-all`. |
| **UJ-05** | **Duel différentiel & A/B `FibPolyglotte`** | Ouverture du panneau expert `FibPolyglotte` | Sélection `[go, rust, ts, py]`, dimensions `grammaire (--jetons 2)` + `valeurs` + `environnement` (`descripteurs` grisé sur Windows) → inspection des groupes → puis `bench --contre HEAD~1` (100 paires alternées) → clic « Nettoyer `.build/revisions` » | Tableau des divergences sans arbitre, rapport A/B (`médiane B - A`, `%`, `faster/pairs`), nettoyage sécurisé via `bench.ts --nettoyer` (cf. K10). |
| **UJ-06** | **Inspection hors ligne `.fibc`/`.fibc.zst`** | Glisser-déposer d'un fichier `.fibc` ou `.fibc.zst` | Upload streamé `O(1)` RAM vers le backend → lecture en-tête 24 o + 8 résidus + SHA-256 + slider `sci` `1..34` → clic « Vérifier via `fibgpu verify --parity` » | Validation structurelle et mathématique sans pic mémoire, affichage des 8 limbs de tête et du verdict de parité. |

### 2.3 Critères de succès mesurables

| Métrique | Cible | Traçabilité / Vérification |
|---|---|---|
| **Zéro régression du monorepo** | 100 % des suites existantes passent sans modification (`FibCPU/scripts/check.*`, `FibPolyglotte` 549 tests, `FibGPU` `arch_test` + `invariants_test`, `tests/` `standard`) | `P1`, `AC-01` |
| **Garantie `0 CU` par défaut** | `0` invocation de `colab` au démarrage, lors de tout run local, de toute suite `tests/` et de toute inspection `.fibc` | `P2`, `SEC-CU-01`, `AC-02` |
| **Temps de disponibilité au démarrage** | Serveur `< 300 ms`, UI interactive `< 1,5 s`, sonde environnement locale complète `< 5 s` (Windows + WSL2 démarré) | `NFR-PERF-01`, `UJ-01` |
| **Plafond RAM backend en streaming** | RSS OS backend (`PeakWorkingSetSize` Win / `VmHWM` Linux) `< 128 Mio` lors de l'inspection ou l'export en streaming de `F(10B)` (`827,6 Mio` `.fibc` / `.fibc.zst`) | `NFR-MEM-01`, `AC-05`, `AC-10` |
| **Zéro processus orphelin après annulation** | `0` worker résiduel (`fibcalc`, `fib`, `fib_flint`, `fib_cuda`, `node`) `<= 6 s` après `DELETE /api/v1/jobs/{id}` (local Win + WSL2) ou `<= 35 s` (Colab) | `NFR-REL-01`, `AC-06` |
| **Couverture des fonctionnalités CLI** | 100 % des 11 cibles locales de base (+ `fibcpu:gmp` optionnelle Linux/WSL) + Colab opt-in + modes `list`/`verify`/`bench`/`calibrate`/`differentiel`/`echelle` pilotables depuis l'UI | Sections 5 et 10 (`FR-*`, `AC-01..AC-12`) |

---

## 3. Cartographie technique exhaustive du dépôt piloté

> **Statut de cette section** : **[Faits vérifiés]** directement dans le code source, les tests, les ADR et les mesures du dépôt `c:\Github\Fibonacci`.

### 3.1 Architecture et invariants des 4 modules existants

| Module | Langage / Runtime | Architecture & verrouillage | Contrats & tests | Particularités critiques |
|---|---|---|---|---|
| **`FibCPU/`** (`FibCalc`) | Go `1.26.1+` (binaire local compilé Go `1.27.4`), PGO `cmd/fibcalc/default.pgo` (`393 Kio`) | Clean Architecture, **23 paquets / 48 arêtes** verrouillés par `FibCPU/internal/arch_test.go`, **16 ADR** | `scripts/check.ps1` (Win) / `check.sh` (Linux/WSL), couv. `>= 90 %`, 26 vecteurs `fibonacci_golden.json` | Aucune sous-commande (flags purs) ; TUI Bubble Tea embarqué ; horloge QPC Windows ; `-tags gmp` disponible Linux/WSL uniquement |
| **`FibPolyglotte/`** (`Fib`) | Go `>= 1.26`, Rust éd. `2024` (`num-bigint 0.5`), Node `>= 24.2` / `^22.18` (TS `^7.0.2`), Python `>= 3.12` | **0 code partagé** (ADR-0001), 2 *seams* par langage, parsing manuel `argv` (ADR-0002), **6 ADR** | **549 tests de contrat** (`contracts/cli.test.ts`), `oracle.fibc` (`2 001` trames `F(0)..F(2000)`, `229 464 o`), `bench.ts`, `differentiel.ts`, `echelle.ts` | Post-ADR-0006 : 100 % binaire + `--exp` + `--format none` ; Python en `int` natif pur (sans `decimal`) |
| **`FibGPU/`** | Orchestrateur Go `1.26` (**0 dép. tierce**, sans `go.sum`) + moteurs Linux ELF C17/FLINT 3.6.0 & C++20/CUDA 13.0 | DAG verrouillé **9 paquets / 9 arêtes** (`internal/arch_test.go`), **10 invariants** (`internal/invariants_test.go`), **1 ADR** | `MonorepoIsolation`, `ZeroThirdPartyDeps`, 6 vecteurs `contracts/vectors.json`, 28 parcours `FM-01..FM-28`, 7 binaires de tests natifs | Protocole JSONL v2 (`COMMIT`/`CHALLENGE`/`PROOF`), CLI `schema_version = 2`, exécution locale Linux/WSL2 uniquement, Colab opt-in via `google-colab-cli 0.8.1` (`--auth=adc`) |
| **`tests/`** | Go `1.26+` (**0 dép. externe**) | **4 paquets** (`fibc`, `runner`, `conformance`, `highvalue`) | Paliers `standard` (`<= 10M`), `high` (`100M..1B`), `extreme` (`10B`) ; `scripts/test-consolidated.{ps1,sh}` | Garde stricte `0 CU` (`ErrColabForbidden`), `FIB_MONOREPO_ROOT`, `ReportRecorder` `.json` + `.md`, réutilisable par `cockpit/` via `require` + `replace ../tests` |

### 3.2 Matrice exhaustive des cibles, algorithmes et performances mesurées

#### A. Les 11 cibles locales de base (`tests/runner/targets.go`) + cibles optionnelles / Colab opt-in

| `TargetID` | Module | Exécutable / Invocation | Algorithme / Moteur | `MaxSingleN` (`tests/`) | `SupportsList` | `SupportsSci` | `SupportsRawFIBCStdout` |
|---|---|---|---|---:|:---:|:---:|:---:|
| `fibcpu:fast` | `FibCPU` | `FibCPU/fibcalc(.exe) -algo fast` | Takahashi 2-squarings + `AdaptiveStrategy` (`math/big` / `bigfft`) | `10B` | Oui | Oui | Oui |
| `fibcpu:matrix` | `FibCPU` | `FibCPU/fibcalc(.exe) -algo matrix` | Matrice Q symétrique + Strassen-Winograd + cache LRU FFT | `10M` | Oui | Oui | Oui |
| `fibcpu:fft` | `FibCPU` | `FibCPU/fibcalc(.exe) -algo fft` | Takahashi + `FFTOnlyStrategy` (plancher 1 800 words) | `1B` | Oui | Oui | Oui |
| `fibcpu:all` | `FibCPU` | `FibCPU/fibcalc(.exe) -algo all` | Exécution parallèle `fast` + `fft` + `matrix` (+ `gmp` si compilé) + contrôle d'identité | `10M` | Oui | Oui | Oui |
| `poly:go` | `FibPolyglotte` | `.build/fib(.exe)` | `fast` (défaut) / `matrix` / `iterative` / `all` ; NTT Montgomery 64b 2 premiers dès `1,5M` | `10B` | Oui | Oui | Oui |
| `poly:rust` | `FibPolyglotte` | `rust/target/release/fib(.exe)` | `fast` (défaut) / `matrix` / `iterative` / `all` ; NTT Montgomery 64b 2 premiers dès `500k` | `10B` | Oui | Oui | Oui |
| `poly:ts` | `FibPolyglotte` | `node .build/ts/cli.js` (`cwd=FibPolyglotte`) | Lucas `< 8M`, NTT 32b 3 premiers base `2^26` + `worker_threads` / `SharedArrayBuffer` dès `8M` | `1B` (capable `10B` en ~110 s) | Oui | Oui | Oui |
| `poly:py` | `FibPolyglotte` | `python -I -S python/fib.py` (`cwd=FibPolyglotte`) | `int` CPython natif (Karatsuba `O(N^1.585)`, monothread, 0 NTT) | `10M` | Oui | Oui | Oui |
| `fibgpu:cpu-flint` | `FibGPU` | WSL2 : `./build/fibgpu` → `build/fib_flint` | C17 Takahashi `mpn` 64 bits + FLINT 3.6.0 / GMP 6.3.0 / MPFR 4.2.2 statiques AVX2 | `10B` (garde RAM `10.5*S <= 0.90*MemAvail` ; facteur `10.5*7/8 = 9.1875` pour 7 threads dans `final_half_limbs ∈ (144_789_875, 613_493_872]`) | Oui | Oui | Non (JSON v2 + `--export-bin`) |
| `fibgpu:cuda-ntt` | `FibGPU` | WSL2 : `./build/fibgpu` → `build/fib_cuda --mode ntt` | CUDA 13.0 NTT 4-step 2 premiers 64b (`P1`, `P2`) + CRT CUB, 100 % déterministe | `10B` sur 16 Gio (`222,7B` théorique sur 96 Gio) | Oui | Oui | Non (JSON v2 + `--export-bin`) |
| `fibgpu:cuda-cufft` | `FibGPU` | WSL2 : `./build/fibgpu` → `build/fib_cuda --mode cufft` | CUDA 13.0 cuFFT FP64 R2C + découpage équilibré + `max_roe < 0.40` | `1B` sur 16 Gio (`10B` nécessite `>= 20 Gio` VRAM) | **Non** *(bogue `cmd_list.go`)* | Oui | Non (JSON v2 + `--export-bin`) |
| `fibgpu:colab:*` *(opt-in)* | `FibGPU` | Win : `build\fibgpu.exe --target colab` | `cpu-flint`, `cuda-ntt` ou `cuda-cufft` sur `cpu|T4|L4|A100|G4|H100` | Selon RAM/VRAM VM (jusqu'à `222,7B` G4 96 Gio) | **Non** (`list` rejette `colab`) | Oui | Non (JSON v2 + `--export-bin` SSH) |

*(Note `FibCPU` optionnelle : `fibcpu:gmp` (`-algo gmp`) n'est exposée que si `fibcalc` a été compilé sous Linux/WSL avec `-tags gmp` + `libgmp-dev` ; le cockpit la détecte dynamiquement.)*

#### B. Repères de performance vérifiés sur l'hôte de référence

Hôte vérifié : **Intel Core Ultra 9 275HX (24 threads), 64 Gio RAM, RTX 5080 Laptop 16 Gio VRAM, Windows 11 + WSL2, `0 CU`**. Temps mesurés *wall-to-wall* via `tests/` (démarrage + pont `wsl -e` + validation `"FIBC"` v1) et *compute* pur entre parenthèses :

| Échelle | `bitlen` | Taille `.fibc` | `SHA-256[:12]` | `sci` (`P=7`) | Repères vérifiés (ms) |
|---|---:|---:|---|---|---|
| **`1M`** | `694 241` | `84,8 Kio` | `465629b3b1ae` | `1.953282e+208987` | `poly:go` `10,5` · `poly:rust` `11,0` · `fibcpu:fft` `14,0` · `fibcpu:fast` `14,4` (`2,60` PGO) · `poly:py` `40,8` · `poly:ts` `43,5` · `cpu-flint` `129,5` (`1,41` calc) · `cuda-ntt` `360,8` · `cuda-cufft` `378,9` (`roe=0,0025`) |
| **`10M`** | `6 942 418` | `847,5 Kio` | `eecaad085086` | `1.129834e+2089876` | `fibcpu:fast` `27,7` (`13,31` PGO) · `poly:go` `37,5` · `poly:rust` `41,4` · `cpu-flint` `115,4` (`6,93` calc) · `cuda-ntt` `323,8` · `poly:ts` `610,4` · `poly:py` `732,8` |
| **`100M`** | `69 424 191` | `8,28 Mio` | `db66424f296e` | `4.737103e+20898763` | `fibcpu:fast` `135,5` (`72,39` PGO, `~160 Mio`) · `cpu-flint` `174,1` (`56,70` calc) · `poly:go` `266,6` · `poly:rust` `293,0` · `cuda-ntt` `350,7` · `cuda-cufft` `381,0` · `poly:ts` `1 785,8` |
| **`1B`** | `694 241 913` | `82,8 Mio` | `c084099bdc04` | `7.952318e+208987639` | `cuda-ntt` **`476,9`** (`236,1` calc) · `cuda-cufft` `625,5` (`484,5` calc, `roe=0,0117`) · `cpu-flint` `756,6` · `fibcpu:fast` `1 276,6` (`789,8` PGO, `~1,54 Gio`) · `poly:rust` `1 939,3` · `poly:go` `2 231,1` · `poly:ts` `~10–11 s` |
| **`10B`** | `6 942 419 136` | `827,6 Mio` (`867 802 416` o) | `725499faec5b` | `1.413521e+2089876402` | `cuda-ntt` **`1 429,9`** (`962,8` calc, `5,62 Gio` VRAM, `141,1 Mio` RAM hôte) · `cpu-flint` `9 377,6` (`6 702` calc) · `fibcpu:fast` `13 557,6` (`8 800` PGO, `10,9–11,2 Gio`, `0 GC`) · `poly:rust` `19 229,1` · `poly:go` `21 934,2` · `cuda-cufft` **exit 4** (`19,56 Gio > 15,78 Gio`) |

**Repères Colab opt-in mesurés à `10B` (`compute_ms` session chaude)** : `A100 cuda-cufft` **`780,55 ms`** (`max_roe = 0,0472`) · `A100 cuda-ntt` **`944,78 ms`** · `L4 cuda-ntt` `1 922,67 ms` (`L4 cuda-cufft` `3 013,56 ms`) · `T4 cuda-ntt` `3 218,65 ms`.

**Dimensionnement VRAM `cuda-ntt` vérifié (`crt_carry.cu` / `test_crt_carry.cu` / `test_vram_scale.cu`)** : `10B` (`2^28`) → `5,62 Gio` ; `55B` (`3*2^28`) → passe L4 `24 Gio` (vérifié à `23 Gio` libres) ; `70B` (`2^30`) → `26,37 Gio` ; `100B` (`2^31`) → `47,53 Gio` ; `148B` (`2^31`) → `53,78 Gio` ; `190B` (`3*2^30`) → `76,50 Gio` (passe A100/H100 `80 Gio`) ; `222,7B` (`3*2^30`, plafond CRT acyclique `hi = 222_790_000_000`) → `80,76 Gio` (passe G4 `96 Gio`, rejeté exit `4` sur `80 Gio`).

### 3.3 Synthèse des contrats CLI et sémantique des mesures

| Dimension | `FibCPU` (`fibcalc`) | `FibPolyglotte` (`fib`) | `FibGPU` (`fibgpu`) |
|---|---|---|---|
| **Syntaxe** | Flags purs (`flag.FlagSet`), aucun argument positionnel (`-n N`) | Flags manuels + 1 positionnel (`N` ou `A..B` ou `n1,n2,...`) | Sous-commandes : `run`, `list`, `verify`, `bench`, `colab <status\|usage\|stop-all\|doctor>` |
| **Format binaire** | `-format bin` (`stdout` ou `-o PATH`) | `--format bin` (défaut, `stdout`) | `--export-bin PATH` (+ `--zstd` sur `run` uniquement), ou `list --format bin [--export-bin PATH]` |
| **Format `sci` `O(1)`** | `-format sci -precision P` (`1..34`, défaut `7`) | `--format exp` ou `--exp` (règle « dernier gagnant » entre `--exp` et `--format`) + `--precision P` (`1..34`, défaut `7`) | Toujours dans JSON v2 et rendu texte par défaut de `run`/`verify` (`--precision P` `1..34`, défaut `7`) ; sur `list`, `--sci` ou `--format sci` (`--sci` incompatible avec `--format none\|bin` et `--json`) |
| **Format `none`** | `-format none` (défaut, texte structuré `stdout`) ; **promotions silencieuses** : `-q` sans `-format` explicite bascule `stdout` vers `sci` (terme unique) ; `-list`/`-range` avec `-o PATH` et `-format none` bascule le fichier vers `bin` | `--format none` (`0` octet `stdout`) | `list --format none` (défaut) |
| **Sortie JSON** | Non pour les résultats (`stderr` JSON sans timestamp dès `--machine` avec `--log-level error\|warn\|warning\|info\|debug` ; les 4 événements actuels sont émis au niveau `debug`) | Non (parsing lignes structurées ou import sélectif `bench.ts`/`echelle.ts`) | Oui (`--json`, `schema_version = 2`, ASCII 7 bits LF) |
| **Plages / Listes** | `-list "N\|A..B\|n1,n2,..."` ou `-range "A..B"` (mutuellement exclusifs) ; `-algo all` s'y replie sur `fast` ; `--tui` incompatible avec `-list`/`-range`, `-format bin`, `-output` | `--list` (mutuellement exclusif avec `--algo`), `MAX_TERM = 10_000_000_000` (`10B`, exit `2` au-delà), `MAX_LIST = 100 000` (`N <= 100 000`, `B-A <= 100 000`, `<= 100 001` termes) ; `iterative` sur plages (`N`, `A..B`), `fast` sur listes arbitraires (`n1,n2,...`) | `fibgpu list` (`local` seul, `N`, `A..B`, `n1,n2,...`) ; `--json` interdit avec streaming brut `stdout` (`--format sci`, `--sci`, ou `--format bin` sans `--export-bin`) |
| **Mesure `compute_ms`** | Durée interne affichée dans le tableau comparatif (ou `duration_seconds * 1000` sur `stderr` JSON `slog` en mode `-machine --log-level debug`) | `--time` sur `stderr` : calcul pur pour terme unique (`3` lignes sur `--algo all`) ; **inclut encodage + I/O 64 Kio pour `--list` en `bin`/`exp`** (utiliser `--format none` pour isoler le calcul pur) | Champ `compute_ms` du JSON v2 (calcul pur worker), distinct de `verify_ms` et `wall_ms` |
| **Variables d'env.** | `25` variables `FIBCALC_*` (absentes pour `--cpuprofile`, `--memprofile`, `--completion` ; toute erreur = exit `4`, pas de fallback silencieux) + `NO_COLOR` (agit par simple présence via `os.LookupEnv`, même vide) | Aucune dédiée (Python lancé en `-I -S` ignore `PYTHON*`) | `COLAB_CLI_REQUEST_TIMEOUT` **injectée** par `fibgpu` dans le sous-processus `colab` (`DefaultRequestTimeout = 120 s`, borné à la deadline du contexte) ; `FIBGPU_TEST_MEM_AVAIL_BYTES` (tests) ; `FIB_MONOREPO_ROOT` (`tests/runner`) |

### 3.4 Contrat binaire `"FIBC"` v1 et oracles versionnés

- **En-tête fixe 24 octets (little-endian)** : `[0..4]` magie ASCII `"FIBC"` (`0x46 0x49 0x42 0x43`) · `[4..8]` `version = 1` (`uint32_le`) · `[8..16]` `n` (`uint64_le`) · `[16..24]` `bitlen` (`uint64_le`, invariant strict `bitlen == 0 ⇔ n == 0`).
- **Charge utile** : `L = 0` si `bitlen == 0`, sinon `L = floor((bitlen - 1) / 64) + 1` limbes `uint64_le` (LSW-first), limbe de tête strictement non nul (`64*(L-1) + bits.Len64(topLimb) == bitlen`), taille exacte `24 + 8*L` octets, aucun octet parasite.
- **Flux multi-trames** : concaténation directe de trames `"FIBC"` v1 auto-cadrées sans séparateur jusqu'à EOF.
- **Compression `.fibc.zst` (`FibGPU`)** : magic zstd RFC 8878 (`28 B5 2F FD`), décompression streaming via `zstd -dc` (repli `build/fib_flint --decompress-zstd` uniquement si `exec.ErrNotFound`, vérification xxHash64).
- **Oracles versionnés** :
  - `FibCPU/internal/fibonacci/testdata/fibonacci_golden.json` (26 paires `N = 0..200 000` avec `fibc_sha256` et `hex_le`).
  - `FibPolyglotte/contracts/oracle.fibc` (2 001 trames `F(0)..F(2000)`, `229 464` octets).
  - `FibGPU/contracts/vectors.json` + `fib_{0,1,2,10,93,94}.fibc` (6 vecteurs canoniques couvrant la frontière 64→65 bits).
  - `tests/fibc/oracle.go` : 8 premiers 64 bits dans `[2^62, 2^63)` avec `p ≡ 3 (mod 4)` (produit `> 2^501`) + bornes Binet Q64.64 (`maxBits - minBits <= 1`).
  - `FibGPU/internal/oracle/` : tirage aléatoire `crypto/rand` de 8 premiers excluant les 36 `ForbiddenPrimes` (2 NTT CUDA, `2^61-1`, 33 FLINT `fft_small`, `P_miss <= 1,60e-72` à `10B`) + Binet par intervalles `320 → 4096` bits.

### 3.5 Matrice de normalisation des codes de sortie

Les trois modules n'utilisent pas les mêmes codes numériques. Le cockpit **doit** les normaliser en codes métier stables (voir Section 7.4) :

| Code brut | `FibCPU` (`fibcalc`) | `FibPolyglotte` (`fib`) | `FibGPU` (`fibgpu`) | Code métier cockpit normalisé |
|---:|---|---|---|---|
| `0` | Succès (`ExitSuccess`) | Succès | Succès (`ExitOK`) | `OK` |
| `1` | Erreur générique / I/O (`ExitErrorGeneric`) | Erreur écriture `stdout` (Go) / exception non-`CliError` (TS/Py) / échec banc (`echelle`, révision inutilisable `bench`, écart détecté `differentiel`) | Non utilisé | `ERR_RUNTIME_IO` (ou `ERR_SUITE_FAILED` pour bancs) |
| `2` | **Timeout** (`ExitErrorTimeout`) | **Erreur d'usage** | **Erreur d'usage** (`ExitUsage`, `0 CU`) | `ERR_TIMEOUT` (`FibCPU`) vs `ERR_USAGE` (`FibPolyglotte`/`FibGPU`) |
| `3` | **Discordance algos** (`ExitErrorMismatch`) | **Discordance `--algo all`** (CLI `fib`) ; ou sur `differentiel.ts` : **`witness()` rouge, sélection vide ou échec build/extraction/lancement** | **Échec vérification** (`ExitVerifyFailed`, `max_roe >= 0.40`, `FIBC` corrompu) | `ERR_MISMATCH` (`fib`/`fibcalc`) · `ERR_SUITE_FAILED` (`differentiel.ts`) · `ERR_VERIFY_FAILED` (`fibgpu`) |
| `4` | **Config / dépassement `--memory-limit` (`apperrors.MemoryError`) / RAM estimée > `AddressableHeapBytes` (`2^48` o = 256 Tio sur 64 bits / 4 Gio sur 32 bits)** (`ExitErrorConfig`) | Non utilisé | **Infra / binaire absent / RAM-VRAM / FP64 lent / Colab / `zstd`** (`ExitInfra`) | Spécialisé par parsing `stderr` : `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_VRAM`, `ERR_SLOW_FP64`, `ERR_BINARY_MISSING`, `ERR_COLAB_AUTH`, `ERR_CONFIG` |
| `5` | Non utilisé | Non utilisé | **Timeout / Signal** (`ExitTimeoutOrCanceled`, 1er `SIGINT`/`SIGTERM`) | `ERR_TIMEOUT` ou `ERR_CANCELED` |
| `130` | **Annulé / Signal** (`ExitErrorCanceled`) | Signal POSIX | Signal non intercepté / 2e `SIGINT` | `ERR_CANCELED` |

### 3.6 Registre des contraintes réelles, divergences doc/code et bogues existants à gérer côté cockpit

Ce tableau recense tous les pièges vérifiés dans le dépôt que le cockpit **doit** absorber ou exposer explicitement :

| # | Module | Constat vérifié | Impact si non géré | Traitement obligatoire dans le cockpit |
|---|---|---|---|---|
| **K01** | `FibGPU` | Sous Windows, `build\fibgpu.exe run/list/bench --target local` ajoute `.exe` et cherche `fib_flint.exe`/`fib_cuda.exe` inexistants → **exit 4** (`cmd_run.go:735-737`). | Tout run `FibGPU` local échoue sous Windows. | Routage automatique transparent : `run/bench --target local` & `list` → WSL2 `./build/fibgpu` (`ToWSLPath`) ; `--target colab` / `colab *` / `verify` (`.fibc` brut) → `build\fibgpu.exe` ; `verify` `.fibc.zst` sous Windows → `fibgpu.exe` si `zstd.exe` sur `PATH`, sinon décompression streaming pure Go (`cockpit/internal/fibcapi`) vers `.cockpit-data/tmp/` puis `fibgpu.exe verify [--parity]`. |
| **K02** | `FibGPU` | **Bogue vérifié** dans `cmd_list.go:165-190` : `buildListWorkerArgs` omet `--allow-slow-fp64` vers `fib_cuda` même si `parse.go` l'accepte. | `fibgpu list --engine cuda-cufft` échoue exit `4` sur GPU grand public (`RTX 5080`, `T4`, `L4`, `G4`). | Marquer `fibgpu:cuda-cufft` comme `SupportsList = false` (cohérent avec `tests/runner`), griser cette combinaison dans l'UI `list` avec infobulle explicative et orienter vers `cuda-ntt` ou `cpu-flint`. |
| **K03** | `FibCPU` | `--machine`, `-q`, et `--format bin\|sci` vers `stdout` remplacent le reporter par `NullProgressReporter`. En CLI standard, la progression utilise `\r` toutes les `200 ms` sur `stdout`. | Aucun événement de progression natif en mode machine. | En mode sous-processus pur (ADR-C03) : indiquer `progress_supported: false`, afficher chronomètre + télémétrie CPU/RAM hôte + logs `stderr` JSON `slog` (`-machine --log-level debug`) d'où `compute_ms = duration_seconds * 1000` est extrait. |
| **K04** | `FibCPU` | **Latence d'annulation non bornée dans `bigfft` (ADR-0006, `WONT-FIX`)** : `ctx.Err()` non vérifié dans `fourierRecursive*`. | `SIGINT`/timeout peut tarder plusieurs secondes à `N >= 1B`. | Appliquer `SIGINT`/`CTRL_BREAK_EVENT` + fenêtre de grâce courte (`5 s` local), puis kill forcé de l'arbre de processus (Job Object Windows / `PGID` POSIX). |
| **K05** | `FibCPU` | `StrassenThreshold` (`-strassen-threshold`) **rejette `-1`** (contrairement à `-threshold` et `-fft-threshold` qui acceptent `-1` = désactivé). | Exit `4` inattendu si l'UI propose « Désactiver (`-1`) ». | Le contrôle UI `StrassenThreshold` n'offre que `Auto (0)` ou valeur entière strictement positive en bits (`>= 1`). |
| **K06** | `FibCPU` | `--memory-limit` accepte uniquement des **entiers non signés** suivis d'un suffixe mono-lettre `K`, `M`, `G`, `T` (insensible à la casse) ou d'octets nus ; `4GB`, `512MB` ou `1.5G` sortent en **exit 4**. | Erreurs de configuration fréquentes. | Champ UI structuré (entier non signé + sélecteur `K`/`M`/`G`/`T`), normalisation stricte côté backend avant passage au CLI, plus rappel que `EstimateMemoryUsage` est conservateur (`1.0x–2.5x` du RSS réel). |
| **K07** | `FibCPU` | Sans `-n` ni `-algo`, `fibcalc` lance `--algo all` sur `F(100_000_000)` (`~883 Mio` RSS) et charge `~/.fibcalc_calibration.json` pour tout seuil **non explicite** (`!*Explicit` ; passer `-threshold 0` ou `FIBCALC_THRESHOLD=0` explicitement court-circuite le profil au profit d'`ApplyAdaptiveThresholds`). | Exécution lourde accidentelle et résultats de benchmark biaisés. | Toujours passer `-n` et `-algo` explicitement ; afficher l'état du profil `~/.fibcalc_calibration.json` et permettre un profil isolé (`.cockpit-data/profiles/cal_<job_id>.json`) ou des seuils explicites en mode benchmark. |
| **K08** | `FibPolyglotte` | Post-ADR-0006, `poly:py` n'a plus `decimal`/`libmpdec` et utilise Karatsuba CPython (`O(N^1.585)`, monothread). `FibPolyglotte/README.md` (L47-89) cite encore d'anciens chiffres pré-ADR-0006 (`421` tests, base 10). | Timeout garanti si `poly:py` est lancé sur `1B`/`10B` ; confusion documentaire. | Plafonner `poly:py` par défaut à `10M` avec badge « Lent > 10M (Karatsuba, opt-in) » ; aligner toute l'UI sur l'état réel post-ADR-0006 (`549` tests, 100 % binaire). |
| **K09** | `FibPolyglotte` | `CLI-V04` et la dimension `descripteurs` de `differentiel.ts` sont absents sous Windows (`win32`). `lancement.ts` invoque `'python'` (pas `'python3'`). | Échec sur Linux si seul `python3` est sur `PATH` ; confusion UI sous Windows. | Griser la dimension `descripteurs` sur hôte Windows avec explication ; vérifier spécifiquement la résolution de `python` (`>= 3.12`) dans le healthcheck Linux. |
| **K10** | `FibPolyglotte` | `.build/revisions/<sha>` contient une **jonction Windows `node_modules`**. Un `Remove-Item -Recurse` ou `rm -rf` naïf peut vider `FibPolyglotte/node_modules/`. | Destruction des dépendances Node du dépôt. | Interdire toute suppression directe ; le bouton « Nettoyer `.build/revisions` » exécute exclusivement `node contracts/bench.ts --nettoyer` (seul, sans autre flag). |
| **K11** | `FibPolyglotte` | `iterative` et `--algo all` (qui inclut `iterative`) sont `O(n^2)`. Sur `--list` en `bin`/`exp`, `--time` inclut encodage + I/O 64 Kio. | Blocage machine pour `N > 200k` ; interprétation biaisée de `--time`. | Avertissement fort / opt-in pour `iterative` et `all` au-delà de `200 000` ; badge explicite `compute_ms_includes_io` en mode liste + raccourci `--format none`. |
| **K12** | `FibGPU` | `docs/adr/0001-architecture.md` mentionne encore `--export-dec` et `<flint/radix.h>`, alors que le code actuel (`schema_version = 2`) bannit toute base 10 (`nm`). | Risque d'exposer un flag supprimé. | N'exposer que les flags vérifiés dans `internal/cli/parse.go` (`--export-bin`, `--zstd`, `--precision`, `--sci`). |
| **K13** | `FibGPU` | Pièges Colab vérifiés : (a) `EXT-02.4` : `colab sessions`/`status` peuvent sortir `0` avec `No valid default credentials found` sur `stderr` ; (b) `colab stop --all` laisse les orphelins `[?]` ; (c) expiration jeton proxy SSH `~3600 s` ; (d) 1 seul GPU actif par compte (HTTP `503` sinon) ; (e) `--high-mem` ignoré avec warning sur `L4` ; (f) `--yes` obligatoire hors TTY sur `stop-all`. | Sessions facturées oubliées ou échecs silencieux. | Toujours déléguer à `fibgpu colab status/usage/doctor/stop-all --yes --json` (qui gère `[?]` et `EXT-02.4`), imposer un mutex `gpuColabMu`, afficher une alerte proxy à `50 min`, afficher l'avertissement `--high-mem` sur `L4`. |
| **K14** | `FibGPU` | Pour `N <= 10^8`, `fibgpu run`, `bench` (dès qu'un `N <= 10^8` ; cross-check actif seulement si tous les `N <= 10^8`) et `verify` cherchent `../FibCPU/fibcalc(.exe)` par défaut (exit `4` si absent) sauf si `--no-fibcpu` est passé. | Échec inattendu si `FibCPU` n'est pas compilé. | Détecter `FibCPU/fibcalc(.exe)` dans le pré-vol : si absent, avertir et proposer soit de compiler `FibCPU`, soit d'activer `--no-fibcpu`. |
| **K15** | `FibGPU` | Sur OOM pré-allocation GPU, **seul `cuda-ntt`** imprime `max_supported_n=<N>` sur `stderr` avant exit `4` (`crt_carry.cu:1004-1008`). **`cuda-cufft` n'émet jamais `max_supported_n=`** : il imprime `VRAM pre-allocation guard exceeded (N_fft=..., requested_bytes=..., free_bytes=..., total_bytes=...)` ou `VRAM live free_bytes insufficient` (`cufft_fp64.cu:613-636`). | Message brut peu exploitable ou mauvais parsing si traité uniformément. | Traiter les deux cas distinctement : pour `cuda-ntt`, parser `max_supported_n=(\d+)` → bouton « Relancer avec `N = max_supported_n` » ou Colab GPU supérieur ; pour `cuda-cufft`, parser `requested_bytes`/`free_bytes` → bouton « Basculer vers `cuda-ntt` » ou Colab `>= 24/80 Gio`. |

---

## 4. Architecture technique du cockpit Web (`cockpit/`)

> **Statut de cette section** : **[Choix de conception]** proposés pour le module autonome `cockpit/`, ancrés sur la réutilisation directe des paquets publics `tests/runner` et `tests/fibc`.

### 4.1 Topologie d'intégration dans le monorepo

```text
Fibonacci/
├── FibCPU/                     # INTOUCHÉ (23 paq. / 48 arêtes, arch_test.go)
├── FibPolyglotte/              # INTOUCHÉ (0 code partagé, 549 tests)
├── FibGPU/                     # INTOUCHÉ (MonorepoIsolation, ZeroThirdPartyDeps, 10 invariants)
├── tests/                      # INTOUCHÉ (0 dép. externe, garde 0 CU)
├── architecture/               # INTOUCHÉ (référence design system styles.css)
├── cockpit/                    # NOUVEAU 5e module autonome (sans go.work)
│   ├── go.mod                  # go 1.26 ; require github.com/agbruneau/Fibonacci/tests v0.0.0
│   │                           # replace github.com/agbruneau/Fibonacci/tests => ../tests
│   ├── Makefile                # dev, build, test, check
│   ├── .gitignore              # .cockpit-data/, web/node_modules/, web/dist/, build/
│   ├── cmd/cockpit/
│   │   └── main.go             # CLI (--port, --open/--no-open, --data-dir, --root, --max-upload-bytes, --dev, --dev-origin)
│   ├── internal/
│   │   ├── config/             # Configuration serveur, quotas, seuils budget CU
│   │   ├── discovery/          # Sonde asynchrone 0 CU (mtime sources Win/WSL + ELF FibGPU), builds SSE
│   │   ├── preflight/          # Moteur règles D2, estimations RAM/VRAM/durée, validation grammaires
│   │   ├── scheduler/          # Verrous (buildMu, gpuColabMu, heavyRamMu, gpuLocalMu, cpuPool) & file de jobs
│   │   ├── proc/               # exec.CommandContext, limitedBuffer, Job Object Win + PGID POSIX/WSL2
│   │   ├── adapters/           # Adaptateurs : fibcpu, fibgpu, fibpoly, suites, identities
│   │   ├── colab/              # Adaptateur Colab strictement opt-in, isolé hors tests/runner
│   │   ├── telemetry/          # Sonde hôte sans CGO (telemetry_{windows,linux,darwin}.go) & nvidia-smi
│   │   ├── fibcapi/            # Streaming O(1) RAM (tests/fibc + zstd pur Go + sci.go FormatSciFromWindow)
│   │   ├── store/              # Persistance JSONL append-only + index mémoire (+ interface SQLite V2)
│   │   └── api/                # Routeur net/http Go 1.26, garde Host/Origin/Token, REST + SSE hub
│   └── web/                    # Frontend React + Vite + TypeScript (Black Dark, 0 CDN)
│       ├── embed.go            # //go:build embed_ui — //go:embed all:dist (var DistFS embed.FS)
│       ├── embed_stub.go       # //go:build !embed_ui — FS minimal (go test ./... sans build Vite)
│       ├── package.json
│       ├── vite.config.ts      # Proxy dev /api -> http://127.0.0.1:8765 (lit .cockpit-data/.dev-token)
│       └── src/                # Design system, vues 1..6, client SSE fetch+ReadableStream, graphiques
└── scripts/
    ├── test-consolidated.ps1   # INTOUCHÉ
    ├── test-consolidated.sh    # INTOUCHÉ
    ├── cockpit.ps1             # NOUVEAU lanceur Windows PowerShell 5.1+ (ASCII pur 7 bits)
    └── cockpit.sh              # NOUVEAU lanceur Linux / WSL2 / macOS (ensure_go_toolchain >= 1.26)
```

### 4.2 Architecture globale (Mermaid)

```mermaid
flowchart TD
    Browser["Navigateur Web (React + Vite + TS) - Black Dark UI, 0 CDN"]

    subgraph Server["cockpit - Binaire Go 1.26 unique (127.0.0.1:8765)"]
        API["Couche HTTP net/http (REST JSON + SSE Hub, Host/Origin/Token)"]
        Preflight["Moteur Pre-flight (Grammaires, Regles D2, Estimateur RAM/VRAM)"]
        Scheduler["Ordonnanceur et Verrous (buildMu, gpuColabMu, heavyRamMu, gpuLocalMu, cpuPool)"]
        Discovery["Discovery 0 CU et Builds SSE (Probe non bloquant + Fraicheur mtime)"]
        Telemetry["Telemetrie Hote et GPU sans CGO (CPU/RAM, WSL MemAvailable, nvidia-smi)"]
        FibcSvc["Service Streaming FIBC (tests/fibc + zstd pur Go + sci.go O(1) RAM)"]
        Store["Persistance locale (.cockpit-data/runs.jsonl + logs + exports)"]

        subgraph Adapters["Couche Adaptateurs (exec.CommandContext, 0 shell)"]
            AdCPU["Adaptateur FibCPU"]
            AdPoly["Adaptateur FibPolyglotte"]
            AdGPU["Adaptateur FibGPU Local (WSL2/Linux)"]
            AdSuite["Adaptateur Suites tests/ et Identites"]
            AdColab["Adaptateur Colab Opt-in (Isole)"]
        end
    end

    subgraph Targets["Modules du depot (STRICTEMENT INTOUCHES)"]
        BinCPU["FibCPU/fibcalc(.exe) + ~/.fibcalc_calibration.json"]
        BinPoly["FibPolyglotte (go, rust, ts, py) + contracts/*.ts"]
        BinGPU["FibGPU/build/fibgpu (WSL2) -> fib_flint / fib_cuda"]
        BinTests["tests/ (conformance, highvalue, runner, fibc)"]
        BinColab["FibGPU/build/fibgpu.exe -> google-colab-cli (--auth=adc)"]
    end

    Browser -- "REST JSON + X-Cockpit-Token" --> API
    API -- "SSE fetch+ReadableStream (Temps reel)" --> Browser
    API --> Preflight
    API --> Discovery
    API --> FibcSvc
    API --> Store
    Preflight --> Scheduler
    Scheduler --> AdCPU
    Scheduler --> AdPoly
    Scheduler --> AdGPU
    Scheduler --> AdSuite
    Scheduler -. "Opt-in explicite + Budget CU" .-> AdColab
    Telemetry --> API
    Scheduler --> Store

    AdCPU --> BinCPU
    AdPoly --> BinPoly
    AdGPU --> BinGPU
    AdSuite --> BinTests
    AdColab --> BinColab
    Discovery -. "Reutilise symboles exportes tests/runner" .-> BinTests
    FibcSvc -. "Reutilise tests/fibc" .-> BinTests
```

### 4.3 Choix de stack technique

- **Backend : Go `1.26+` (`net/http` stdlib, politique « Go pur sans CGO »)** :
  - **Réutilisation directe de la frontière publique de `tests/`** via `require github.com/agbruneau/Fibonacci/tests v0.0.0` + `replace github.com/agbruneau/Fibonacci/tests => ../tests` (sans `go.work`, afin de ne créer aucun effet de bord sur `FibGPU/internal/invariants_test.go`). Symboles importés :
    - `tests/runner` : `AllTargets`, `DefaultTargetInfo`, `ToWSLPath`, `TargetID`, `TargetInfo`, `Environment`, `ErrColabForbidden`, `ReportRow`, `ReportRecorder`, `Tier`, `TierStandard`, `TierHigh`, `TierExtreme`, `ParseTier` (note : `isStaleAgainstSources`, `limitedBuffer` et `runner.Discover` avec `FIB_AUTO_BUILD=0` sont non exportés ou inadaptés au suivi `ready`/`stale`/`missing`/`unavailable` ; `cockpit/internal/discovery` et `cockpit/internal/proc` implémentent donc leur propre contrôle mtime — étendu aux ELF `FibGPU` — et leur propre `limitedBuffer`).
    - `tests/fibc` : `ValidateFrame`, `ValidateStreamList`, `ReadBigInt`, `EncodeFrame`, `DefaultPrimes`, `FastDoublingModPairUint64`, `FastDoublingModUint64`, `VerifyResidues`, `ExpectedBitlenBounds`.
  - **Compléments `cockpit/internal/fibcapi` en Go pur (sans CGO)** : contrairement à `FibGPU/` (`ZeroThirdPartyDeps`) et `tests/` (`0` dép.), `cockpit/` est autonome et autorise des dépendances Go pures ciblées sans CGO :
    - `github.com/klauspost/compress/zstd` : décompression streaming `.fibc.zst` (RFC 8878 + xxHash64) en `O(1)` RAM sur Windows/Linux/macOS sans dépendre de `zstd.exe` ni de WSL.
    - `cockpit/internal/fibcapi/sci.go` (`FormatSciFromWindow(bitlen, topLimbs, precision)`) : formatage `sci` `O(1)` exact (*half-to-even*, fenêtres 128/256/512 bits sur les `<= 8` limbs de tête de `FrameSummary.TopLimbs`, zéro `float64`, zéro base 10), vérifié par tests de parité croisés contre les 3 modules.
    - Wrapper `io.Reader` atomique + boucle/compteur d'en-têtes `"FIBC"` v1 pour émettre `bytes_streamed` et `frames_validated` toutes les `250 ms` sans attendre EOF.
  - **Déploiement mono-binaire & CI Go sans Node** : `cockpit/web/embed.go` (`//go:build embed_ui`, `//go:embed all:dist`) embarque l'UI compilée pour `go build -tags embed_ui -trimpath -o cockpit/build/cockpit(.exe) ./cmd/cockpit`, tandis que `cockpit/web/embed_stub.go` (`//go:build !embed_ui`) permet à `go test -race ./...` de compiler sans build Vite préalable.
- **Frontend : React 19 + Vite + TypeScript strict (`cockpit/web/`)** :
  - Node `>= 24.2` est déjà requis par `FibPolyglotte/`.
  - Graphiques log-log et barres comparatives en SVG/Canvas léger (ex. `uPlot` ou `Recharts` bundlé localement, **zéro CDN**, fonctionnement 100 % hors ligne).
- **Transport temps réel : REST JSON + SSE via `fetch()` + `ReadableStream`** :
  - Flux unidirectionnel serveur → client (`text/event-stream`), reconnexion automatique avec `Last-Event-ID`, support natif des en-têtes `X-Cockpit-Token` (impossible avec l'API navigateur `EventSource`), traversée triviale du proxy Vite en dev (`--dev`). Les commandes et annulations passent par REST (`POST`, `PUT`, `DELETE`).

### 4.4 Couche d'adaptateurs, pipes et stratégie de progression temps réel

**Invariant commun à tous les adaptateurs** : `stdout` et `stderr` sont **toujours lus concurremment dans deux goroutines distinctes** (évite tout interblocage lorsque `stderr` sature le tampon OS 4–64 Kio) ; si une validation streaming `"FIBC"` échoue avant EOF, la goroutine `stdout` draine `io.Copy(io.Discard, stdout)` avant `cmd.Wait()` (cf. `tests/runner/exec.go:157`).

| Adaptateur | Pilotage technique | Progression temps réel émise en SSE | Points d'attention spécifiques |
|---|---|---|---|
| **`adapters/fibcpu`** | `exec.CommandContext` sur `FibCPU/fibcalc(.exe)` avec flags explicites (`-n`, `-algo`, `-format`, `-precision`, `-machine`, `--log-level debug`). En `-format bin\|sci`, ne passe **pas** `-d`/`-c` (ignorés sur `rawStdout`) et extrait `compute_ms = duration_seconds * 1000` depuis l'enregistrement JSON `slog` `"calculation completed"` sur `stderr` ; réserve `-format none -d -machine` au mode résumé texte. | **Streaming `stderr` JSON `slog`** (`gc disabled/re-enabled`, `TransformCache`, `calculation completed`) + **chronomètre & télémétrie processus** (CPU %, RSS) + **comptage octets/trames** sur pipe `stdout` en `-format bin` (`progress_supported: false`, cf. K03). | Normalisation `--memory-limit` (cf. K06) ; rejet `-strassen-threshold=-1` (cf. K05) ; gestion `~/.fibcalc_calibration.json` + profil isolé (cf. K07) ; indicateurs `O(1)` calculés côté `cockpit/` depuis `(N, bitlen, compute_ms)` ; capture optionnelle `--cpuprofile`/`--memprofile` dans `.cockpit-data/profiles/`. |
| **`adapters/fibgpu`** | **Matrice de routage OS** : sous Windows 11 + WSL2, `run/bench --target local` et `list` → `wsl -e <posix>/FibGPU/build/fibgpu` (`ToWSLPath`) ; `verify` `.fibc` brut → `FibGPU\build\fibgpu.exe` (préserve `--parity` contre `fibcalc.exe`) ; `verify` `.fibc.zst` → `fibgpu.exe` si `zstd.exe` sur `PATH`, sinon décompression pure Go (`fibcapi`) vers `.cockpit-data/tmp/` puis `fibgpu.exe verify [--parity]`. Sous Linux natif : `./build/fibgpu` direct. Sous macOS : cibles locales marquées `unavailable`. | **Automate de phases** parsé ligne à ligne sur `stderr` (`[fibgpu] ...` : `preflight → compute → challenge/proof → export → done`) + **polling `nvidia-smi`** toutes les `500 ms` pendant les jobs CUDA locaux uniquement (suspendu/ralenti en mode benchmark). | Parsing JSON v2 (`schema_version=2`) ; validation `cu_delta == 0` ; pré-vol `../FibCPU/fibcalc` (cf. K14) ; parsing distinct OOM `cuda-ntt` (`max_supported_n=`) vs `cuda-cufft` (`requested_bytes`/`free_bytes`, cf. K15) ; interdiction `list` sur `cuda-cufft` (cf. K02). |
| **`adapters/fibpoly`** | `exec.CommandContext` sur `.build/fib(.exe)`, `rust/target/release/fib(.exe)`, `node .build/ts/cli.js`, `python -I -S python/fib.py` (`cwd = FibPolyglotte`). Bancs via `node contracts/{bench,differentiel,echelle}.ts`. | **Streaming `stdout` brut** (`O(1)` RAM via `fibcapi` + `tests/fibc`) émettant `bytes_streamed` / `frames_validated` toutes les `250 ms` + parsing `--time` sur `stderr` + sortie ligne à ligne des bancs. | Parseurs ligne à ligne couverts par fixtures réelles en V1 ; en V2 optionnelle, un pont TS en lecture seule dans `cockpit/` peut importer des fonctions exportées uniquement pour `bench.ts` et `echelle.ts` (`differentiel.ts` n'exporte aucun symbole et reste piloté via CLI) ; nettoyage révisions strictement via `bench.ts --nettoyer` (cf. K10). |
| **`adapters/suites`** | `go test -v -json -count=1` dans `tests/` sur paquets sélectionnés (`conformance`, `highvalue`, `fibc`, `runner`) avec `FIB_TEST_TIER`, `-short` optionnel, `-run` validé, `FIB_AUTO_BUILD=0`, `FIB_REPORT_PATH=.cockpit-data/reports/<job_id>.json`. | **Décodage natif `go test -json`** (`Action: run/output/pass/fail/skip`) mappé en événements SSE `suite.test` + ingestion finale du `.json`/`.md` `ReportRecorder`. | Strictement `0 CU` ; verrouillage `heavyRamMu` + `gpuLocalMu` sur tiers `high`/`extreme`. |
| **`adapters/identities`** | Orchestre les cibles choisies pour les identités algébriques croisées (`FR-CONF-02`) : vérification exacte `*big.Int` (`fibc.ReadBigInt`) si `bitlen <= 65 536`, modulaire `O(1)` RAM (`fibc.DefaultPrimes` + `Low64`) au-delà. | Progression par terme calculé et statut de chaque identité (`target.progress`, `target.completed`, `parity.evaluated`). | Pour `FibGPU` au-delà de `10M` (JSON v2 n'exposant ni `Low64` ni les résidus `DefaultPrimes`), force un `--export-bin` temporaire confiné dans `.cockpit-data/tmp/`, validé en streaming puis supprimé (plafonné par défaut à `N <= 100M`, opt-in jusqu'à `1B` après contrôle disque). |
| **`colab/` (opt-in)** | Totalement séparé de `tests/runner` (qui conserve `ErrColabForbidden`). Invoque `FibGPU/build/fibgpu(.exe)` natif avec `--target colab` ou `colab <doctor\|status\|usage\|stop-all --yes> --json`. | Automate de phases enrichi (`preflight → provisioning → deploy/remote-build → compute → challenge/proof → export-ssh → cleanup`) + solde CU avant/après + minuterie proxy SSH `60 min`. | Requiert `colab_enabled=true` + `confirmed_cu_optin=true` + vérification budget (`25 CU` alerte / `30 CU` blocage souple) + mutex `gpuColabMu` (cf. K13). |

### 4.5 Flux d'exécution, streaming SSE et annulation (Mermaid)

```mermaid
sequenceDiagram
    autonumber
    actor User as Utilisateur (UI)
    participant API as Backend API / SSE Hub
    participant Pre as Validation statique & Pre-vol
    participant Sch as Ordonnanceur (Verrous)
    participant Adp as Adaptateur Module
    participant Proc as Sous-processus (Win/WSL/Colab)
    participant FIBC as fibcapi + tests/fibc (O(1) RAM)

    User->>API: POST /api/v1/runs (X-Cockpit-Token, targets, N/spec, options)
    API->>Pre: Validation statique synchrone (grammaire, regles D2, opt-in Colab)
    alt Validation statique refusee (422 / 403)
        Pre-->>API: Erreur structuree (aucun job cree)
        API-->>User: HTTP 422 ou 403 ErrorEnvelope
    else Validation statique OK (202)
        Pre-->>API: PreflightEstimate + JobID (queued)
        API-->>User: HTTP 202 {job_id, stream_url}
        User->>API: GET /api/v1/jobs/{id}/events (fetch + ReadableStream, X-Cockpit-Token)
        API->>Sch: Enfiler job -> pre-vol dynamique (RAM/VRAM/binaire/budget) -> verrous
        Sch-->>API: event job.state (queued -> preflight -> waiting_lock -> running)
        API-->>User: SSE job.state
        Sch->>Adp: Lancer cible(s)
        Adp->>Proc: exec.CommandContext(ctx, bin, args...) [goroutines stdout + stderr]
        loop Pendant l'execution
            Proc-->>Adp: stdout (flux FIBC ou JSON v2) / stderr (phases, slog, --time)
            Adp->>FIBC: ValidateFrame / compteur trames en streaming O(1) RAM
            Adp-->>API: SSE target.phase / target.progress / target.log / telemetry.gpu
            API-->>User: Stream temps reel
        end
        opt Annulation utilisateur (DELETE /api/v1/jobs/{id})
            User->>API: DELETE /api/v1/jobs/{id}
            API->>Adp: cancel() -> SIGINT / CTRL_BREAK_EVENT (CREATE_NEW_PROCESS_GROUP)
            Note over Adp,Proc: Grace 5 s (local) ou 30 s (Colab SessionGuard.Close)
            Adp->>Proc: Si vivant -> kill -KILL -pgid (POSIX/WSL2) + TerminateJobObject (Win)
        end
        Proc-->>Adp: ExitCode + resultats finaux (drain stdout si erreur precoce)
        Adp-->>API: Normalisation ExitCode + parite inter-cibles
        API->>API: Persister dans .cockpit-data/runs.jsonl
        API-->>User: SSE parity.evaluated + job.completed
    end
```

### 4.6 Ordonnanceur de concurrence et machine à états d'un job

#### A. Politique de verrous matériels et exécution des duels

Pour empêcher toute saturation mémoire (OOM), contention CUDA, écrasement de binaire Windows (`ACCESS_DENIED`) ou erreur HTTP `503` sur Colab, l'ordonnanceur applique **5 verrous distincts** acquis dans un ordre canonique fixe (prévention d'interblocage : `buildMu` → `gpuColabMu` → `heavyRamMu` → `gpuLocalMu` → `cpuPool`) :

1. **`buildMu` (capacité `1`, mode `TryLock` sur `POST /api/v1/builds` → `409 ERR_LOCK_BUSY`)** : empêche deux compilations simultanées et assure l'exclusion mutuelle entre la compilation d'un module et tout job exécutant son binaire (indispensable sous Windows).
2. **`gpuColabMu` (capacité `1`)** : au plus **1 job Colab GPU actif** à la fois (compte Colab limité à 1 GPU actif, cf. K13). **Découplé de `heavyRamMu` et `gpuLocalMu`** : un calcul Colab tourne sur VM distante (`< 50 Mio` RAM locale) et ne bloque pas les runs locaux.
3. **`heavyRamMu` (capacité `1`)** : acquis exclusivement pour tout job local où `N >= 1_000_000_000`, ou dont l'estimation RAM cumulée `>= 2 Gio`, ou pour tout job de **benchmark** / **calibration** / **suite `high`/`extreme`** (empêche deux `FibCPU 10B` parallèles à `~11 Gio` chacun et garantit zéro interférence CPU/cache).
4. **`gpuLocalMu` (capacité `1`)** : sérialise `fibgpu:cuda-ntt` et `fibgpu:cuda-cufft` sur le GPU local (aligné sur `cudaMu` de `tests/conformance/helpers_test.go`).
5. **`cpuPool` (capacité configurable, défaut `2`, plafonnée à `1` si `N >= 100_000_000`)** : autorise de petits runs exploratoires simultanés (`N <= 10M`) sans sur-souscrire les moteurs NTT/FFT.

**Exécution intra-duel (multi-cibles)** : au sein d'un même job duel, les cibles s'exécutent **en série** dès que `N >= 100_000_000`, ou dès qu'une cible CUDA/Colab est incluse, ou dans toute campagne benchmark (garantie d'honnêteté `P6`). Pour les petits duels exploratoires CPU (`N <= 10M`), les cibles CPU peuvent tourner **en parallèle borné par `cpuPool`**.

#### B. Machine à états d'un job (Mermaid) et agrégation multi-cibles

La **validation statique synchrone** (`422`/`403` sur grammaires, règles `D2`, opt-in Colab) rejette la requête avant toute création de job. Une fois le job créé (`202`, état `queued`), le worker exécute un **pré-vol dynamique** (`preflight` : RAM/VRAM live, présence binaire, budget CU) avant d'attendre les verrous :

```mermaid
stateDiagram-v2
    [*] --> queued : POST /api/v1/runs ou /api/v1/suites/run
    queued --> preflight : Prise en charge worker
    queued --> canceled : DELETE /api/v1/jobs/{id}
    preflight --> failed : Echec pre-vol dynamique (RAM, VRAM, binaire, budget)
    preflight --> waiting_lock : Pre-vol dynamique OK
    preflight --> canceled : DELETE /api/v1/jobs/{id}
    waiting_lock --> running : Verrous acquis (build / GPU / RAM / CPU)
    waiting_lock --> canceled : DELETE /api/v1/jobs/{id}
    running --> verifying : Processus termine (exit 0)
    running --> verify_failed : Exit 3 (mismatch, verify ou max_roe >= 0.40)
    running --> failed : Exit non nul hors 3 (usage, infra, OOM)
    running --> timed_out : Deadline depassee
    running --> canceling : DELETE /api/v1/jobs/{id}
    verifying --> succeeded : Parite et oracles OK
    verifying --> verify_failed : Discordance inter-cibles ou echec oracle
    verifying --> canceling : DELETE /api/v1/jobs/{id}
    canceling --> canceled : Processus et arbre termines (+ SessionGuard)
    succeeded --> [*]
    failed --> [*]
    verify_failed --> [*]
    timed_out --> [*]
    canceled --> [*]
```

**Règle d'agrégation multi-cibles** : l'état terminal d'un job duel suit l'ordre de priorité strict `canceled` > `verify_failed` > `timed_out` > `failed` > `succeeded`. La parité inter-cibles reste évaluée dès qu'au moins `2` cibles ont `status == "succeeded"` (et passe le job en `verify_failed` si une discordance est détectée).

#### C. Terminaison fiable de l'arbre de processus et arrêt gracieux du serveur

- **Windows** : chaque sous-processus est créé avec `SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}`, rattaché à un **Windows Job Object** (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`), et configuré via `cmd.Cancel` + `cmd.WaitDelay` (`5 s` local ; `30 s` Colab). Lors d'une annulation : `GenerateConsoleCtrlEvent(CTRL_BREAK_EVENT, pid)` puis, après expiration de la grâce, `TerminateJobObject` (garantit l'arrêt des `worker_threads` Node et de `fibcalc.exe` bloqué dans `bigfft`, cf. K04).
- **Windows + WSL2** : comme `wsl.exe -e` sans PTY ne propage pas systématiquement la fermeture du Job Object à un worker Linux (`fib_flint`/`fib_cuda`), les commandes WSL2 sont lancées dans un nouveau groupe de processus Linux (`setsid`, PGID enregistré) ; à l'annulation, `proc` envoie `wsl -e kill -INT -<pgid>`, puis `wsl -e kill -KILL -<pgid>` après `5 s` avant de fermer le Job Object Windows (sans aucune entrée utilisateur dans un shell).
- **Linux / WSL2 natif / macOS** : `SysProcAttr{Setpgid: true}` + `cmd.Cancel`/`cmd.WaitDelay` → `SIGINT` sur `-pgid`, grâce `5 s` (ou `30 s` Colab), puis `SIGKILL` sur `-pgid`.
- **Arrêt gracieux du serveur (`SIGINT`/`SIGTERM`) & reprise après crash** :
  - À la réception de `SIGINT`/`SIGTERM`, `cockpit` refuse tout nouveau job (`503`), annule tous les jobs actifs (`5 s` grâce locale / `30 s` grâce Colab pour laisser `SessionGuard.Close()` arrêter la VM), attend l'extinction des arbres de processus (budget global `7 s` local / `35 s` si job Colab actif), écrit l'état `canceled` dans `runs.jsonl`, ferme les flux SSE et sort `0`.
  - Après un crash brutal (`SIGKILL` / coupure), au démarrage suivant, `cockpit` réconcilie tout job resté non terminal dans `runs.jsonl` vers l'état `failed` (`ERR_SERVER_RESTARTED`), purge `.cockpit-data/tmp/`, et — si `colab_enabled == true` — affiche un avertissement invitant à exécuter `colab status --json` pour détecter d'éventuelles sessions ou orphelins `[?]` survivants.

### 4.7 Persistance locale (`cockpit/.cockpit-data/`)

- **MVP / V1 (recommandé, zéro CGO)** :
  - `runs.jsonl` : journal *append-only* (écriture atomique par ligne sous mutex) contenant chaque `JobRecord` complet. Indexé en mémoire au démarrage (`< 50 ms` pour `10 000` entrées). **3 règles de robustesse obligatoires** : (a) tolérance explicite à une dernière ligne tronquée au chargement après crash (ignorée et journalisée en warning sans bloquer le démarrage) ; (b) exclusion des champs éphémères volumineux (`decimal_preview`, logs complets) ; (c) avertissement disque et rotation/archivage au-delà de `50 Mio` ou `25 000` entrées.
  - `campaigns.jsonl` : campagnes benchmarks et suites de conformité (compatibles avec `runner.ReportRow`).
  - `logs/{job_id}.jsonl` : journaux bornés par job (`<= 4 096` lignes / `2 Mio` par cible), conservés selon le quota disque configurable pour permettre la consultation historique (`FR-HIST-02`) après redémarrage.
  - `reports/{job_id}.{json,md}` : rapports `ReportRecorder` générés par `tests/` et `fibgpu bench`.
  - `config.json` : préférences utilisateur (opt-in Colab, seuils budget CU `25`/`30`, thème `dark`/`high-contrast`, timeouts par défaut, `cpuPool`, quota disque défaut `5 Gio`).
  - `exports/` : fichiers `.fibc` / `.fibc.zst` exportés par l'utilisateur (noms UUIDv7/horodatage, quota disque défaut `5 Gio`, purge contrôlée en un clic).
  - `profiles/` : captures `--cpuprofile` / `--memprofile` et profils de calibration isolés `FibCPU` (`cal_<job_id>.json`).
  - `tmp/` : staging temporaire confiné (décompression `.fibc.zst`, `--export-bin` temporaire pour `identities`/`verify`), supprimé en `defer` et purgé au démarrage.
- **Évolution V2 (interface `store.Store` prête dès le MVP)** : bascule transparente vers SQLite pur Go (`modernc.org/sqlite`, zéro CGO) si le volume dépasse plusieurs dizaines de milliers de runs ou requiert des agrégations SQL multi-critères complexes.

---

## 5. Spécifications fonctionnelles détaillées

### 5.1 Vue 1 — Tableau de bord & Santé de l'environnement (`FR-ENV-*`)

| ID | Exigence | Détail & comportement attendu |
|---|---|---|
| `FR-ENV-01` | **Découverte non bloquante `0 CU`** | Au démarrage et sur clic « Rafraîchir », lance une sonde asynchrone avec `FIB_AUTO_BUILD=0` (jamais de compilation bloquante implicite, zéro appel Colab). |
| `FR-ENV-02` | **Matrice de statut des cibles locales** | Affiche les 11 cibles locales de base (+ `fibcpu:gmp` optionnelle sous Linux/WSL) groupées par module (`FibCPU`, `FibPolyglotte`, `FibGPU`) avec badge d'état : `ready` (compilé et à jour), `stale` (source plus récente détectée par `cockpit/internal/discovery` sur les mtime sources, y compris ELF `FibGPU`, puisque `isStaleAgainstSources` n'est pas exportée dans `tests/runner`), `missing` (binaire absent), `unavailable` (ex. pas de WSL2 ou GPU CUDA absent) + `SkipReason` exacte. Une cible `missing`/`unavailable` bloque le pré-vol ; une cible `stale` reste exécutable avec avertissement `TARGET_STALE`, bouton 1-clic « Reconstruire avant de lancer » et drapeau `binary_stale: true` journalisé. |
| `FR-ENV-03` | **Sonde détaillée des prérequis** | Vérifie et affiche : versions Go (`>= 1.26` Win & WSL), Rust (`rustc`/`cargo` + `rustup override` sous Win), Node (`>= 22.18/24.2` + `node_modules`), Python (`>= 3.12`, résolution exacte de `python` sur Linux, cf. K09), `git`, WSL2 Ubuntu, `MemAvailable` WSL, GPU CUDA local (`nvidia-smi` : modèle, VRAM libre/totale, pilote, ratio FP64), `zstd`, `oracle.fibc`, disponibilité `-tags gmp` pour `FibCPU` (via `stderr` de `fibcalc --help`). |
| `FR-ENV-04` | **Actions de build streamées** | Boutons « Compiler cette cible » et « Reconstruire toutes les cibles périmées / manquantes » (incluant `-pgo=cmd/fibcalc/default.pgo` pour `FibCPU`, `cargo build --release`, `tsc`, `build-flint-wsl.sh` / `build-cuda-wsl.sh` sur confirmation). Logs de compilation streamés en SSE sous verrou `buildMu`. |
| `FR-ENV-05` | **Télémétrie hôte temps réel (sans contamination)** | Cartes live sans CGO : **zéro polling** lorsqu'aucun client SSE n'est abonné à `/api/v1/telemetry/stream`. Avec abonné : CPU % et RAM hôte (`2 s` au repos, `500 ms` pendant un job exploratoire) ; `WSL MemAvailable` sondé uniquement au refresh `/api/v1/env`, au pré-vol et au plus toutes les `5 s` pendant un job `cpu-flint` (jamais à `500 ms`) ; `nvidia-smi` (`500 ms`) uniquement pendant un job CUDA local. En mode benchmark / calibration (`heavyRamMu`), le polling haute fréquence est ralenti à `2 s` ou suspendu pendant les tours mesurés (`P6`). |
| `FR-ENV-06` | **Bandeau persistant Colab & arrêt d'urgence** | Visible en haut de toutes les vues dès que l'opt-in Colab est activé (ou en indicateur compact `0 CU — Mode local strict` lorsqu'il est désactivé, présent dès le MVP). En V2, affiche `cu_balance`, sessions actives et orphelines `[?]` (`colab status --json`, cadence `>= 60 s`), et bouton d'urgence rouge **« Arrêter toutes les sessions Colab »** (`fibgpu colab stop-all --yes --json`). |
| `FR-ENV-07` | **Synthèse d'activité & records** | Liste des 5 derniers runs (statut, `N`, cibles, gagnant `compute_ms`, badge parité) + cartes de records locaux par palier (`1M`, `10M`, `100M`, `1B`, `10B`, alimentées par `GET /api/v1/records`) et accès rapide aux scénarios prédéfinis (« Duel 100M express », « Duel 1B CPU vs GPU », « Extrême 10B »). |

### 5.2 Vue 2 — Studio d'exécution (« Playground » multi-modules, `FR-PLAY-*`)

| ID | Exigence | Détail & comportement attendu |
|---|---|---|
| `FR-PLAY-01` | **Modes d'entrée** | Bascule entre **Terme unique (`N`)** (presets `93`, `1000`, `1M`, `10M`, `100M`, `1B`, `10B`, ou saisie libre `uint64` strict `^[0-9]+$`) et **Liste / Plage** (`N` pour `0..N`, `A..B` inclusif, `n1,n2,...`), avec validation syntaxique instantanée et comptage du nombre de termes (`<= 100 001` pour `FibPolyglotte`). |
| `FR-PLAY-02` | **Mode Simple ou Duel multi-cibles** | Permet de cocher 1 à `K` cibles parmi les 3 modules (ex. `fibcpu:fast` + `poly:rust` + `fibgpu:cpu-flint` + `fibgpu:cuda-ntt`) pour un même `N` ou une même liste, et exécute l'ensemble comme un job unifié. |
| `FR-PLAY-03` | **Validation pré-vol & calculateur prédictif** | Avant soumission, appelle `POST /api/v1/preflight` pour afficher : (a) taille `.fibc` estimée (`S ≈ 0.0868 * N` octets) ; (b) estimation RAM `FibCPU` (`1.0x–2.5x` RSS), `cpu-flint` (`10.5 * S` ou `9.1875 * S` à 7 threads `<= 0.90 * MemAvailable`), `poly:go/rust` ; (c) estimation VRAM `cuda-ntt` et `cuda-cufft` (`~19,56 Gio` à `10B`) vs VRAM libre réelle ; (d) avertissements ciblés : cible `stale` (`TARGET_STALE` + bouton rebuild), `poly:py > 10M` (cf. K08), `poly:ts >= 1B` (~10–115 s), `iterative`/`all > 200k` (cf. K11), `cuda-cufft` ratio FP64 lent ou interdit en mode `list` (cf. K02), `FibCPU` absent pour `N <= 10^8` (cf. K14). |
| `FR-PLAY-04` | **Options communes unifiées** | Format de sortie (`bin` streaming vérifié, `sci`/`exp` avec slider précision `1..34` défaut `7`, `none`), timeout global, export fichier `.fibc` (et `.fibc.zst` si `FibGPU`), activation du cross-check `FibCPU` (`N <= 10^8`). |
| `FR-PLAY-05` | **Suivi temps réel SSE & contrôles** | Pour chaque cible du job : état (`waiting_lock`, `running`, `verifying`, `succeeded`, etc.), phase courante, chronomètre live, octets/trames reçus, courbe GPU `nvidia-smi` si CUDA local, logs `stderr` bornés, bouton **Pause affichage UI** (`Space` hors champ de saisie, n'interrompt pas le calcul), bouton **Annuler** (`DELETE /api/v1/jobs/{id}`), bouton **Relancer**. |
| `FR-PLAY-06` | **Panneau résultats & preuve de parité** | Affiche : (a) **Bannière de parité inter-cibles** (`SHA-256` ou `sci` unanime vert, ou alerte critique rouge `ERR_MISMATCH` détaillant les groupes divergents) ; (b) tableau comparatif trié par `compute_ms` (`compute_ms`, `wall_ms`, `verify_ms`, écart relatif vs leader, `bitlen`, `num_limbs`, `SHA-256[:16]` copiable, avec badge visuel explicite si `compute_ms_includes_io == true`, `compute_ms == null` ou `binary_stale == true`) ; (c) **Badge de preuve** (`8 nombres premiers`, `Binet`, `cassini_ok`, `doubling_ok`, `fibcpu_cross_check`, `max_roe`) ; (d) affichage `sci` `O(1)` avec recalcul instantané `P ∈ [1, 34]` via `POST /api/v1/fibc/sci` sur les 8 limbs de tête ; (e) décodage décimal complet **uniquement en mode terme unique** si `bitlen <= 65 536` (`F(0) = "0"`, jamais persisté, tronqué à `500` chiffres avec bouton « Déplier / Copier tout ») ; (f) téléchargement `.fibc`/`.fibc.zst` en streaming via ticket usage unique (`POST /api/v1/downloads/ticket`). |

### 5.3 Vue 3 — Panneaux experts par module (`FR-CPU-*`, `FR-GPU-*`, `FR-POLY-*`)

#### A. Panneau expert `FibCPU` (`FR-CPU-*`, Phase 2 — V1)

| ID | Exigence | Détail |
|---|---|---|
| `FR-CPU-01` | **Tuning complet des seuils** | Contrôles dédiés : `ParallelThreshold` (`Auto 0` / `Désactivé -1` / bits), `FFTThreshold` (`Auto 0` / `Désactivé -1` / bits), `StrassenThreshold` (`Auto 0` / bits `>= 1`, cf. K05), `GCControl` (`auto` / `aggressive` / `disabled`), `GOMAXPROCS` (env. par job), `--memory-limit` (entier non signé + `K`/`M`/`G`/`T`, cf. K06), `--profile-max-age` (`>= 0`, `0` = `168h`), `--calibration-profile` (`default` / `isolated` / `profile_id` confiné), `--log-level` (`off`/`error`/`warn`/`warning`/`info`/`debug`), et sonde `--version`/`-V` pour la version du binaire. |
| `FR-CPU-02` | **Gestionnaire visuel de calibration** | Lit et affiche `~/.fibcalc_calibration.json` (exception constante lecture seule `SEC-FS-01`) : `profile_version` (`5`), `cpu_model`, `num_cpu`, `cpu_heuristic_key` (ex. `amd64-avx2`), validité matérielle, fraîcheur par rapport à `--profile-max-age` (`168h`), score `confidence` continu dans `[0.0, 1.0]` (`0.33` pour `--calibrate`, `1.0` pour `CompleteStrategy`, flottant continu `[0.0, 1.0]` pour `FastStrategy` retenu si `>= 0.5`), seuils optimaux enregistrés. Boutons « Lancer `--calibrate` » (`ParallelThreshold` à `10M`, quitte aussitôt) et « Lancer `--auto-calibrate` » — qui **doit passer `-n 0 -algo fast -q`** (car `--auto-calibrate` enchaîne ensuite avec `runCalculate`, cf. K07) et `--profile-max-age 1ns` (ou profil isolé `.cockpit-data/profiles/cal_<job_id>.json`) pour forcer une remesure fraîche sans court-circuit ni modification de `~/.fibcalc_calibration.json`. |
| `FR-CPU-03` | **Indicateurs `O(1)` & `pprof`** | Les blocs `Detailed result analysis` / `Indicators of interest` de `fibcalc` ne sont émis qu'avec `-d`, sans `-q`, sans `-format bin\|sci` vers `stdout`, et avec `duration > 0`. En mode streaming `-format bin\|sci`, `cockpit/` recalcule ces indicateurs `O(1)` (`GoldenRatioDeviation`, parité `n % 3 == 0`, `DoublingSteps`, `Bits/s`, `Digits/s`, `Steps/s`) directement depuis `(N, bitlen, compute_ms)` ; en mode résumé (`-format none -d -machine` ou `-format bin -o <fichier> -d -machine`), il parse aussi la sortie texte. Interrupteurs `--cpuprofile` et `--memprofile` écrivant dans `.cockpit-data/profiles/` avec téléchargement direct et commande `go tool pprof` prête à copier. |
| `FR-CPU-04` | **Détection dynamique `-algo gmp`** | Sonde `stderr` de `fibcalc --help` (exit `0`, natif et WSL si présent) pour exposer `fibcpu:gmp` uniquement lorsqu'il est réellement compilé. |

#### B. Panneau expert `FibGPU` (`FR-GPU-*` — scindé **V1 local `0 CU`** / **V2 Colab opt-in**)

| ID | Exigence | Phase | Détail |
|---|---|---|---|
| `FR-GPU-01` | **Formulaire dynamique fidèle aux règles `D2`** | **V1** (local) / **V2** (Colab) | Implémente toutes les contraintes de `internal/cli/parse.go` : résolution transparente `--engine auto` (`local`/`cpu` → `cpu-flint`, `colab`+GPU → `cuda-ntt`) ; `--threads` actif uniquement pour `cpu-flint` ; `--allow-slow-fp64` actif uniquement pour `cuda-cufft` (**exigé statiquement** exit `2` sur Colab `T4`/`L4`/`G4`, avertissement perf sur `RTX 5080`) ; `--engine cuda-ntt\|cuda-cufft` interdit avec `--accelerator cpu` ; `--accelerator`, `--high-mem`, `--session`, `--keep`, `--remote-build`, `--colab-config` interdits en `--target local` ; `--remote-build` interdit avec moteur effectif `cpu-flint` ; avertissement « `--high-mem` ignoré sur `L4` » ; `--zstd` lié à `--export-bin` ; `--no-fibcpu` mutuellement exclusif avec `--fibcpu-bin` ; sur `list` : verrouillé `local`, sans `cuda-cufft` (cf. K02), `--sci` interdit avec `--format none\|bin`, `--export-bin` exige `--format bin`, `--zstd` absent, `--json` interdit avec streaming brut `stdout` ; sur `verify` : `--parity` incompatible avec `--no-fibcpu` et rejeté exit `2` si `N > 10^8` ; sur `colab` : `--yes` réservé à `stop-all`, `--check-mcp` réservé à `doctor`. |
| `FR-GPU-02` | **Gouvernance Google Colab opt-in** | **V2** | Interrupteur maître « Activer Google Colab (consomme des CU) » désactivé par défaut. Une fois actif : panneau `colab doctor [--check-mcp] --json` (6 ou 7 checks colorés), sélection accélérateur (`cpu`, `T4`, `L4`, `A100`, `G4`, `H100`, **sensible à la casse**) avec affichage de la VRAM et du tarif indicatif (`~0,14` à `~18,05 CU/h`), options `--session NAME`, `--keep` et `--remote-build` (CUDA uniquement). Le chemin `--colab-config` n'est jamais saisi librement par l'UI (confiné côté configuration serveur ou omis, `SEC-FS-01`). |
| `FR-GPU-03` | **Budget CU, `SessionGuard` & minuterie proxy** | **V2** | Seuils budgétaires configurables portant sur le **cumul `cu_delta` enregistré dans `.cockpit-data/`** (réinitialisable par l'opérateur ; défauts : alerte jaune à `25 CU`, blocage souple à `30 CU` exigeant `budget_override_confirmed: true`, plus alerte complémentaire si `cu_balance < 5 CU`). Pour toute session `--keep`, chronomètre d'âge avec alerte visuelle à `50 min` (expiration jeton proxy SSH `< 60 min`, cf. K13). Polling `colab.sessions` désactivé hors opt-in et plafonné à `>= 60 s` (+ rafraîchissement post-run / post-`stop-all` / manuel). |
| `FR-GPU-04` | **Jauge `max_roe` & assistance OOM différenciée** | **V1** (local) / **V2** (Colab) | Pour `cuda-cufft`, jauge visuelle `max_roe` sur `[0, 0.40]` (vert `< 0.15`, ambre `0.15–0.30`, rouge/alerte `>= 0.30`, échec `>= 0.40` ou non fini). Sur exit `4` OOM, traitement différencié (cf. K15) : pour `cuda-ntt` (`max_supported_n=<N>`), bouton « Appliquer `N = max_supported_n` » ou GPU Colab supérieur ; pour `cuda-cufft` (`requested_bytes`/`free_bytes`, jamais `max_supported_n=`), bouton « Basculer vers `cuda-ntt` » ou Colab `>= 24/80 Gio`. |
| `FR-GPU-05` | **Exécution `fibgpu bench` intégrée** | **V1** (`--target local`) / **V2** (`--target colab`) | Formulaire dédié (`N [N...]`, `--warmup` défaut `1`, `--runs` défaut `5`, session chaude unique) affichant le tableau `min`/`median`/`p95`/`max` (`compute_ms` et `wall_ms`), `cu_before`/`cu_after`/`cu_delta` et export du rapport d'audit texte LF ou JSON (`GET /api/v1/jobs/{id}/report`). |

#### C. Panneau expert `FibPolyglotte` (`FR-POLY-*`, Phase 2 — V1)

| ID | Exigence | Détail |
|---|---|---|
| `FR-POLY-01` | **Matrice 4 langages (`go`, `rust`, `ts`, `py`)** | Sélection libre d'un sous-ensemble de `[go, rust, ts, py]`, choix `--algo` (`fast`, `matrix`, `iterative`, `all` — mutuellement exclusif avec `--list`), `--format` (`bin`, `exp`, `none`), `--precision`, ou `--list`, dans les bornes `MAX_TERM = 10_000_000_000` et `MAX_LIST = 100 000` (`N <= 100 000`, `B-A <= 100 000`, `<= 100 001` termes). Comparaison automatique de parité SHA-256 / texte et rapport `calcMs` (`--time`, 3 lignes `fast`/`iterative`/`matrix` sur `--algo all`) vs `wallMs`. |
| `FR-POLY-02` | **Console différentielle (`differentiel.ts`)** | Sélection de `>= 2` langages, flags CLI exacts `--dimension <nom>` (répétable : `grammaire`, `valeurs`, `environnement`, `descripteurs` grisé sur Windows cf. K09), `--jetons K` (`>= 0`, défaut `2` → `651` entrées), champ optionnel `--revision REF` (qui crée aussi une extraction avec jonction dans `.build/revisions/`). Normalise les codes `0` (0 écart), `1` (écart), `2` (usage), `3` (`witness()` rouge / sélection vide / erreur build/extraction → `ERR_SUITE_FAILED`) et affiche les groupes de langages strictement symétriques (sans arbitre). |
| `FR-POLY-03` | **Certification & scaling (`echelle.ts`)** | Lance `echelle.ts` sur tout sous-ensemble de `[go, rust, ts, py]` et des paliers `[1M, 10M, 100M, 1B, 10B]` (en série ; le backend convertit les libellés en entiers décimaux `1000000`..`10000000000` exigés par `echelle.ts`, qui rejette `1M..10B` en exit `2`). Vérifie aussi `--exp` pour `N <= 10M`. Affiche par cellule : statut PASS/FAIL, `calcMs`, `wallMs`, badges certifiés (`F(2000)`, résidus `1e9+7`/`998244353`, `low64`, parité SHA-256 — reflétant le statut `PASS`/`FAIL` de la CLI, l'affichage des valeurs numériques brutes exigeant un import direct optionnel de `StreamVerifier`/`evaluateRun`) et courbe log-log. |
| `FR-POLY-04` | **Banc A/B apparié (`bench.ts --contre REF`) & nettoyage sûr** | Mode standard (`10` scénarios fixes, `--runs` défaut `11`) et mode A/B apparié (`--contre REF` avec autocomplétion via `GET /api/v1/git/refs`, `--runs` défaut `100`, tout `--runs` impair arrondi automatiquement au pair supérieur `>= 2` avec tour `0` écarté ; mesure **uniquement le temps `wall`**, jamais `--time`). Affiche `médiane A`, `médiane B`, `médiane (B - A)`, `%` et ratio `B < A`. Bouton explicite **« Nettoyer `.build/revisions` »** invoquant exclusivement `node contracts/bench.ts --nettoyer` (seul, sans autre flag, nettoyant aussi les extractions de `differentiel.ts --revision`, cf. K10). |

### 5.4 Vue 4 — Laboratoire Benchmarks & Comparaisons croisées (`FR-BENCH-*`)

| ID | Exigence | Détail |
|---|---|---|
| `FR-BENCH-01` | **Campagnes multi-modules par paliers** | Permet de définir une campagne cross-modules sur une liste d'échelles (`1M`, `10M`, `100M`, `1B`, `10B` ou paliers personnalisés), avec préréglages alignés sur `tests/` (`standard`, `high`, `extreme`), `warmup` (`>= 0`) et `runs` (`>= 1`). |
| `FR-BENCH-02` | **Exécution sérielle isolée & reproductible** | Acquiert `heavyRamMu` + `gpuLocalMu` pendant toute la campagne ; enregistre l'empreinte matérielle, la version git courante (commit SHA + état dirty), les seuils effectifs `FibCPU`, l'indicateur `binary_stale` éventuel et le mode `0 CU` / `cu_delta`. |
| `FR-BENCH-03` | **Visualisations comparatives** | (a) **Courbe log-log** `N` vs `compute_ms` et `wall_ms` par cible (bascule entre les deux métriques, mise en évidence du point de croisement CPU ↔ GPU autour de `1B`, marquage explicite des points où `compute_ms_includes_io == true` ou `compute_ms == null`) ; (b) **Barres groupées** avec moustaches `min` / `médiane` / `p95` / `max` ; (c) **Comparaison mémoire** (RAM hôte pic / VRAM pic) ; (d) **Comparaison A/B historique** entre deux campagnes enregistrées (delta en `%` et facteur d'accélération). |

### 5.5 Vue 5 — Conformité, Parité & Inspecteur `.fibc` (`FR-CONF-*`)

| ID | Exigence | Détail |
|---|---|---|
| `FR-CONF-01` | **Lanceur de suites `tests/` (`0 CU`)** | Exécute les paquets sélectionnés (`conformance`, `highvalue`, `fibc`, `runner`) via `go test -v -json -count=1` selon les 3 vrais paliers `tests/runner` (`standard`, `high`, `extreme`) + booléen `short` (`-short`), avec préréglage UI **« Smoke rapide »** (`{tier: "standard", short: true}`) et filtrage optionnel `-run` validé. Affichage SSE `suite.test` en direct (`pass`/`fail`/`skip` avec justification des skips attendus : `poly:py > 10M`, `cuda-cufft` à `10B`), et téléchargement des rapports `.json`/`.md` via `GET /api/v1/jobs/{id}/report`. |
| `FR-CONF-02` | **Vérificateur d'identités algébriques croisées** | Lance à la demande une vérification d'identités (récurrence `F(n+1) = F(n) + F(n-1)`, Cassini, doublement pair/impair, divisibilité `F(k) | F(m*k)`) en assignant une approche différente à chaque terme (`FibCPU` vs `FibPolyglotte` vs `FibGPU`) : exact `*big.Int` (`fibc.ReadBigInt`) si `bitlen <= 65 536`, modulaire `O(1)` RAM (`fibc.DefaultPrimes` + `Low64 mod 2^64`) au-delà. Pour `FibGPU > 10M`, force un `--export-bin` temporaire confiné dans `.cockpit-data/tmp/` (supprimé après validation), plafonné par défaut à `N <= 100M` (opt-in jusqu'à `1B` après contrôle disque). |
| `FR-CONF-03` | **Laboratoire `sci` `O(1)`** | Compare la sortie `sci`/`--exp` de toutes les cibles disponibles pour un `N` et une précision `P ∈ [1, 34]` (`parity.mode = "sci"`), incluant des presets de cas limites *half-to-even* et report `9.999… → 1.000…`. |
| `FR-CONF-04` | **Inspecteur `.fibc` / `.fibc.zst` en streaming `O(1)` RAM** | Zone glisser-déposer (upload HTTP streamé `r.MultipartReader()` ou `application/octet-stream`, plafond `1 Gio` défaut via `--max-upload-bytes` → `413 ERR_UPLOAD_TOO_LARGE`, décompression `.fibc.zst` pure Go via `klauspost/compress/zstd` avec garde anti-bombe `2 Gio` / `60 s` / en-tête 24 o, plafond multi-trames `100 001` trames et pagination JSON `200` trames/page) + sélecteur de fichiers autorisés alimenté par `GET /api/v1/fibc/files` (`.cockpit-data/exports/` et vecteurs versionnés en lecture seule : `FibGPU/contracts/fib_*.fibc`, `FibPolyglotte/contracts/oracle.fibc`). Affiche : en-tête 24 o (`magic`, `version`, `n`, `bitlen`, `num_limbs`, `byte_count`, nombre de trames si multi-trames), `SHA-256`, `Low64`, fenêtre des 8 limbs de tête (hex), `sci` `O(1)` avec slider `P ∈ [1, 34]` via `POST /api/v1/fibc/sci`, validation Binet Q64.64, 8 résidus modulaires (vert/rouge contre `FastDoublingModPairUint64`), et bouton **« Vérifier avec `fibgpu verify [--parity]` »** (`--parity` actif si `N <= 10^8` et `FibCPU` disponible). |

### 5.6 Vue 6 — Historique, Journalisation & Exports (`FR-HIST-*`)

| ID | Exigence | Détail |
|---|---|---|
| `FR-HIST-01` | **Journal consultable & filtrable** | Tableau paginé (`cursor` UUIDv7, `limit` défaut `50`, max `200`) de tous les jobs, duels, benchmarks et campagnes de conformité avec filtres par `kind`, `target`, `status`, plage `min_n`/`max_n`, dates `from`/`to`, et mode (`colab_only`). |
| `FR-HIST-02` | **Re-run & comparaison en un clic** | Chaque entrée permet : (a) « Ouvrir les détails & logs » (y compris après redémarrage serveur grâce à `runs.jsonl` + `.cockpit-data/logs/{job_id}.jsonl`), (b) « Rejouer dans le Studio » (pré-remplit exactement les paramètres), (c) « Comparer 2 entrées » côte à côte. |
| `FR-HIST-03` | **Exports standardisés** | Export de la sélection ou d'un run en **JSON**, **CSV** ou **Markdown** (tableaux compatibles avec `runner.ReportRecorder` et `FormatAuditText`), téléchargés via ticket usage unique (`POST /api/v1/downloads/ticket`), plus bouton « Copier la commande CLI équivalente » pour chaque cible exécutée. |
| `FR-HIST-04` | **Gestion de l'espace disque** | Affiche l'occupation de `.cockpit-data/` (`runs.jsonl`, `logs/`, `reports/`, `exports/`, `profiles/`) avec actions de purge contrôlées (`POST /api/v1/storage/purge`, actif dès le MVP pour `exports/`). |

---

## 6. Design System & Ergonomie (UX/UI)

### 6.1 Reprise de la charte *Black Dark* existante

**[Fait vérifié]** La charte visuelle du dépôt est définie dans `architecture/presentation/styles.css` (zéro CDN, contraste WCAG AA/AAA). **[Choix de conception]** Le cockpit réutilise exactement ces tokens CSS et ajoute une variante **`high-contrast` conforme WCAG AAA (`>= 7:1`)** inspirée du TUI `FibCPU` (`-tui-theme high-contrast`) :

| Catégorie | Token CSS | Valeur *Black Dark* vérifiée | Override `high-contrast` (AAA `>= 7:1`) | Usage cockpit |
|---|---|---|---|---|
| **Surfaces** | `--bg-void` | `#05070B` | `#000000` | Fond racine, rail latéral |
| | `--bg-canvas` | `#090C12` | `#000000` | Fond principal des vues |
| | `--bg-surface` | `#111622` | `#0A0A0A` | Cartes, tableaux, panneaux formulaire |
| | `--bg-elevated` | `#171E2E` | `#141414` | Modales, tiroir de jobs, popovers |
| **Bordures** | `--border-subtle` / `--border-strong` | `rgba(255,255,255,0.08)` / `0.16` | `rgba(255,255,255,0.35)` / `0.65` | Séparateurs, contours de cartes et focus |
| **Textes** | `--text-primary` / `--text-secondary` / `--text-muted` | `#F1F5F9` / `#A3B1C6` / `#7D8EA8` | `#FFFFFF` / `#E2E8F0` / `#CBD5E1` | Hiérarchie typographique sans éblouissement |
| **Accents modules** | `--accent-cpu` | `#38BDF8` (cyan) | `#7DD3FC` | Tout élément `FibCPU` (`fibcpu:*`, courbe, badges) |
| | `--accent-poly` | `#F59E0B` (ambre) | `#FCD34D` | Tout élément `FibPolyglotte` (`poly:*`, courbe, badges) |
| | `--accent-gpu` | `#A855F7` (violet) | `#D8B4FE` | Tout élément `FibGPU` (`fibgpu:*`, courbe, badges Colab) |
| **États** | `--accent-emerald` | `#10B981` | `#34D399` | Succès, parité unanime, `0 CU`, `max_roe` sûr |
| | `--accent-rose` | `#F43F5E` | `#FB7185` | Erreur, `ERR_MISMATCH`, OOM, bouton `colab stop-all` |
| | `--accent-neutral` | `#94A3B8` | `#CBD5E1` | Cibles `skipped`, `unavailable`, `none` |
| **Typographie** | `--font-sans` | `Inter, "Segoe UI", system-ui, sans-serif` | *(identique)* | Libellés UI, titres, corps |
| | `--font-mono` | `"JetBrains Mono", "Cascadia Code", Consolas, monospace` | *(identique)* | `N`, `SHA-256`, `sci`, limbs hex, flags CLI, logs (`font-variant-numeric: tabular-nums`) |

### 6.2 Architecture de navigation et wireframes ASCII

La mise en page est structurée en **3 zones fixes** :
1. **Barre supérieure (`48px`)** : titre cockpit, statut global verrous (`GPU Libre | RAM Libre`), indicateur `0 CU` ou bandeau Colab actif + bouton d'urgence `stop-all`, bascule thème `Dark / High-Contrast`, compteur de jobs actifs (ouvre le tiroir latéral droit).
2. **Rail latéral gauche (`220px`, repliable à `64px`)** : accès direct aux **6 vues** (`1. Tableau de bord`, `2. Studio`, `3. Experts (CPU/GPU/Poly)`, `4. Benchmarks`, `5. Conformité & .fibc`, `6. Historique`).
3. **Zone principale** : adaptative, inspirée de la grille 60/40 du TUI `FibCPU`.

#### Wireframe 1 — Vue 1 : Tableau de bord & Santé de l'environnement

```text
+---------------------------------------------------------------------------------------------------+
| [FIB COCKPIT] Win11+WSL2 | GPU Libre | RAM Libre | RTX 5080 (15.1/16 Gio) | [0 CU] | [Jobs:0] [T] |
+------------------+--------------------------------------------------------------------------------+
| > 1. Dashboard   |  SANTE DE L'ENVIRONNEMENT (0 CU)              [Rafraichir] [Build stale (2)]   |
|   2. Studio      |  Toolchains: Go 1.26 OK | Rust 1.86 OK | Node 24.2 OK | Py 3.12 OK | CUDA 13   |
|   3. Experts     |  +------------------------+ +------------------------+ +--------------------+  |
|      - FibCPU    |  | FibCPU (#38BDF8)       | | FibPolyglotte (#F59E0B)| | FibGPU (#A855F7)   |  |
|      - FibGPU    |  | fast   [READY] 10B PGO | | go   [READY]   10B     | | cpu-flint [READY]  |  |
|      - Polyglotte|  | matrix [READY] 10M     | | rust [STALE]   10B     | | cuda-ntt  [READY]  |  |
|   4. Benchmarks  |  | fft    [READY] 1B      | | ts   [STALE]   1B      | | cuda-cufft[READY]* |  |
|   5. Conformite  |  | all    [READY] 10M     | | py   [READY]  <=10M    | | WSL2: OK | zstd OK |  |
|      & .fibc     |  | gmp    [UNAVAIL Win]   | | oracle.fibc: OK        | | Colab: OFF (0 CU)  |  |
|   6. Historique  |  +------------------------+ +------------------------+ +--------------------+  |
|                  |                                                                                |
|                  |  TELEMETRIE HOTE (LIVE)                   LANCEMENTS RAPIDES                   |
|                  |  CPU [|||||.....] 18%  RAM Win 24/64 Gio  [Duel 100M Express (7 cibles)]       |
|                  |  WSL MemAvail: 41.2 Gio GPU 0% 39C 12W    [Duel 1B CPU vs GPU (6 cibles)]      |
|                  |                                           [Extreme 10B (5 cibles, ~1 min)]     |
|                  |  RECORDS LOCAUX: 1M 1.4ms | 10M 6.9ms | 100M 56.7ms | 1B 236ms | 10B 963ms     |
|                  |  DERNIERS RUNS                                                                 |
|                  |  #42  10B   cuda-ntt, cpu-flint, fibcpu:fast  [PARITE OK]  1.43s   [Rejouer]   |
|                  |  #41  1B    6 cibles (Duel)                   [PARITE OK]  0.48s   [Rejouer]   |
+------------------+--------------------------------------------------------------------------------+
```

#### Wireframe 2 — Vue 2 : Studio d'exécution (Mode Duel multi-modules)

```text
+---------------------------------------------------------------------------------------------------+
| [STUDIO D'EXECUTION]  Mode: (o) Terme unique  ( ) Liste/Plage   |   N: [ 1000000000           ]   |
| Presets: [93] [1000] [1M] [10M] [100M] [1B] [10B]               |   Precision sci: [====o--] 7    |
+------------------------------------------------+--------------------------------------------------+
| SELECTION DES CIBLES                           | PRE-VOL & ESTIMATIONS                            |
| FibCPU        [x] fast [ ] matrix [ ] fft      | Taille .fibc   : 82.8 Mio (694 241 913 bits)     |
|               [ ] all  [ ] gmp (unavail Win)   | RAM max estimee: 3.1 Gio (FibCPU borne haute)    |
| FibPolyglotte [x] go   [x] rust   [ ] ts       | VRAM cuda-ntt  : ~0.9 Gio / 15.1 Gio libres [OK] |
|               [ ] py (lent >10M)               | Verrous requis : heavyRamMu + gpuLocalMu         |
| FibGPU (WSL2) [x] cpu-flint  [x] cuda-ntt      | Cout estime    : 0.00 CU (Local)                 |
|               [ ] cuda-cufft (FP64 lent*)      | Options: [ ] Export .fibc [ ] .zst  Timeout:300s |
| Format: (o) FIBC verifie  ( ) sci  ( ) none    |          [x] Cross-check FibCPU (N<=10^8)        |
|                                                | [> LANCER (5 cibles)] [Pause][Annuler][Relancer] |
+------------------------------------------------+--------------------------------------------------+
| RESULTATS & PREUVE DE PARITE  [PARITE UNANIME 5/5]  SHA-256: c084099bdc04...  sci: 7.952318e+...  |
| Cible            | Statut  | compute_ms | delta | verify_ms | wall_ms | Preuves         | Actions |
| fibgpu:cuda-ntt  | [OK] #1 |   236.1 ms | 1.00x |   41.2 ms | 476.9ms | 8p+Binet+Cas+Db |[Log][CL]|
| fibgpu:cpu-flint | [OK]    |   540.2 ms | 2.29x |   38.5 ms | 756.6ms | 8p+Binet+Cas+Db |[Log][CL]|
| fibcpu:fast      | [OK]    |   789.8 ms | 3.35x |   12.1 ms |1276.6ms | 8p+Binet+FIBC   |[Log][CL]|
| poly:rust        | [OK]    |  1420.5 ms | 6.02x |   11.8 ms |1939.3ms | 8p+Binet+FIBC   |[Log][CL]|
| poly:go          | [OK]    |  1680.1 ms | 7.12x |   11.9 ms |2231.1ms | 8p+Binet+FIBC   |[Log][CL]|
+---------------------------------------------------------------------------------------------------+
```

#### Wireframe 3 — Vue 5 : Inspecteur `.fibc` / `.fibc.zst` (Simple & Multi-trames)

```text
+---------------------------------------------------------------------------------------------------+
| [INSPECTEUR FIBC STREAMING O(1) RAM]  Mode detecte: Trame unique | [Multi-trames: oracle.fibc]    |
| +-----------------------------------------------------------------------------------------------+ |
| | Glisser-deposer .fibc/.fibc.zst (<=1 Gio) | ou choisir: [exports/fib_10B.fibc v]              | |
| +-----------------------------------------------------------------------------------------------+ |
| EN-TETE & PREUVES (Streaming 64 Kio - <128 Mio RAM)     | NOTATION SCIENTIFIQUE O(1)              |
| Magic / Version : "FIBC" v1  (Valide)                   | Precision P: [======o---------] 15      |
| Indice N        : 10 000 000 000                        | 1.41352105675803e+2089876402            |
| Bitlen / Limbs  : 6 942 419 136 bits / 108 475 299      |                                         |
| Taille exacte   : 867 802 416 octets (827.6 Mio)        | 8 LIMBS DE TETE (MSW -> LSW, hex)       |
| SHA-256         : 725499faec5b...  [Copier]             | [108475298] 0x0000a3f1...               |
| Binet Q64.64    : [OK] dans [6942419136, 6942419136]    | [108475297] 0x9c42e81b...               |
| Oracle 8 prem.  : [8/8 CONFORMES] (produit > 2^501)     | Low64 (LSB) 0x... (pair: non)           |
| [Si multi-trames : 2 001 trames | SHA-256 flux: ... | Page 1/11 (200/page) | Filtrer par N: [  ]] |
| [Lancer fibgpu verify --json]  [verify --parity (N<=10^8 : desactive pour 10B)]                   |
+---------------------------------------------------------------------------------------------------+
```

### 6.3 Accessibilité, raccourcis et états UI (chargement, vide, dégradé, erreur)

- **Raccourcis clavier** : `Ctrl+Enter` lancer le formulaire actif · `Space` pause/reprise du défilement des logs SSE (sans interrompre le calcul ; **strictement ignoré** lorsque le focus est dans `<input>`, `<textarea>`, `<select>` ou `<button>`) · `g d / g s / g e / g b / g i / g h` (ou `g 1..g 6`) navigation rapide vers les 6 vues (incluant `g e` pour Vue 3 Experts) · `Esc` fermer tiroir/modale.
- **Accessibilité (a11y)** : zones `aria-live="polite"` pour les transitions de statut de job et `aria-live="assertive"` pour les alertes critiques (`ERR_MISMATCH`, OOM, budget Colab) ; *focus trap* clavier obligatoire sur les modales de confirmation Colab et de purge ; respect de `prefers-reduced-motion` ; **aucun statut n'est jamais communiqué par la couleur seule** (toujours icône + libellé textuel).
- **États de chargement, vides et dégradés** :
  - *Chargement initial* : squelettes (`probing...`) sur les cartes de cibles et de télémétrie tant que le premier probe `0 CU` est en vol (sans bloquer la navigation).
  - *États vides* : messages guidés au premier démarrage lorsque l'historique `runs.jsonl`, `exports/` ou `~/.fibcalc_calibration.json` sont absents, avec action directe (« Lancer un duel 100M », « Calibrer FibCPU », « Inspecter `oracle.fibc` »).
  - *État dégradé / reconnexion SSE* : bandeau d'avertissement ambre lors d'une coupure du flux SSE avec backoff exponentiel et rattrapage automatique via `Last-Event-ID` / `job.snapshot`.
- **États d'erreur actionnables** : chaque erreur normalisée affiche (1) le résumé clair en français, (2) le code métier (`ERR_PREFLIGHT_VRAM`, `ERR_SLOW_FP64`, etc.), (3) la commande exacte exécutée et l'extrait `stderr` brut (expurgé de tout secret, `SEC-LOG-01`), et (4) un bouton d'action contextuel (« Activer `--allow-slow-fp64` », « Utiliser `N = max_supported_n` », « Basculer vers `cuda-ntt` », « Compiler la cible manquante », « Lancer `colab doctor` »).

---

## 7. Contrats API & Modèle de données

### 7.1 Endpoints REST (`http://127.0.0.1:8765/api/v1`)

> **Authentification & téléchargements** : toutes les routes `/api/v1/*` exigent `X-Cockpit-Token` (et `Host`/`Origin` locaux, cf. `SEC-NET-02`). Les routes de téléchargement streamé marquées `[ticket]` acceptent alternativement un jeton opaque à usage unique (`?ticket=...`, TTL `30 s`) émis par `POST /api/v1/downloads/ticket` pour permettre le téléchargement natif navigateur `O(1)` RAM sans exposer le jeton maître.

| Méthode & Route | Rôle | Codes HTTP |
|---|---|---|
| `GET /api/v1/env` | Snapshot complet : hôte, WSL2, GPU local, toolchains, statut des 11 cibles locales de base (+ `fibcpu:gmp` optionnelle : `ready`/`stale`/`missing`/`unavailable`), état opt-in Colab | `200` |
| `POST /api/v1/env/refresh` | Relance une sonde `0 CU` (`FIB_AUTO_BUILD=0`) et rafraîchit le cache | `200` |
| `GET /api/v1/records` | Records locaux agrégés par palier (`1M`, `10M`, `100M`, `1B`, `10B`) (`FR-ENV-07`) | `200` |
| `GET /api/v1/config` / `PUT /api/v1/config` | Lit/modifie `config.json` (thème `dark`/`high-contrast`, timeouts par défaut, `cpuPool`, quota disque défaut `5 Gio`, opt-in Colab & budget) | `200`, `422` |
| `POST /api/v1/downloads/ticket` | Émet un ticket opaque à usage unique (`TTL 30 s`) lié à une route de téléchargement précise (`exports`, `profiles`, `report`, `history/export`) | `200`, `422` |
| `POST /api/v1/builds` | Lance la compilation d'une ou plusieurs cibles (`{targets: [...]}`) en job asynchrone sous `buildMu` | `202`, `409` (`ERR_LOCK_BUSY`), `422` |
| `POST /api/v1/preflight` | Évalue la validité, les règles `D2`, les estimations RAM/VRAM/durée et les avertissements (`TARGET_STALE`, etc.) sans exécuter | `200`, `422` |
| `POST /api/v1/runs` | Crée et enfile un job (simple, liste/plage ou duel multi-cibles) | `202`, `403` (`ERR_COLAB_DISABLED`), `422` |
| `GET /api/v1/jobs` | Liste des jobs actifs et récents en mémoire | `200` |
| `GET /api/v1/jobs/{id}` | Détail complet d'un job, de ses résultats par cible et de ses logs bornés (relit `runs.jsonl` et `.cockpit-data/logs/{job_id}.jsonl` après redémarrage) | `200`, `404` |
| `GET /api/v1/jobs/{id}/events` | Flux **SSE** (`text/event-stream`, consommé via `fetch()` + `ReadableStream`, `Last-Event-ID` + rattrapage `job.snapshot`) | `200`, `404` |
| `GET /api/v1/jobs/{id}/report` `[ticket]` | Téléchargement du rapport `ReportRecorder` ou `fibgpu bench` (`?format=json\|md\|txt`) (`FR-CONF-01`, `FR-GPU-05`) | `200`, `404` |
| `DELETE /api/v1/jobs/{id}` | Demande l'annulation propre (`SIGINT`/`CTRL_BREAK_EVENT` + grâce `5 s`/`30 s` + kill arbre POSIX/WSL2/Job Object) | `202`, `404`, `409` |
| `POST /api/v1/benchmarks` | Lance une campagne multi-paliers ou `fibgpu bench` (double barrière `SEC-CU-01` si `--target colab`) | `202`, `403`, `422` |
| `POST /api/v1/suites/run` | Exécute `go test -v -json -count=1` sur `tests/` (`tier: standard\|high\|extreme`, `short?: bool`, `packages?: [...]`, `run_filter?`, `0 CU`) | `202`, `422` |
| `POST /api/v1/identities/check` | Lance une vérification d'identités algébriques croisées multi-approches (exact `<= 65 536` bits, modulaire au-delà, `FibGPU > 10M` via `--export-bin` temporaire) | `202`, `422` |
| `GET /api/v1/fibc/files` | Liste blanche des fichiers inspectables (`.cockpit-data/exports/` + vecteurs `FibGPU/contracts/`, `FibPolyglotte/contracts/`) (`FR-CONF-04`) | `200` |
| `POST /api/v1/fibc/inspect` | Analyse en streaming `O(1)` RAM un `.fibc`/`.fibc.zst` (`r.MultipartReader()` ou `application/octet-stream`, plafond `1 Gio`, anti-bombe `2 Gio`, `<= 100 001` trames paginées `200`/page, ou référence autorisée) | `200`, `400`, `413`, `422` |
| `POST /api/v1/fibc/sci` | Recalcul synchrone `O(1)` (`< 1 ms`) de la notation scientifique `P ∈ [1, 34]` depuis `{bitlen, top_limbs, precision}` (`FormatSciFromWindow`) | `200`, `422` |
| `POST /api/v1/fibc/verify` | Lance `fibgpu verify [--parity] --json` sur un fichier confiné ou uploadé (staging `.cockpit-data/tmp/<uuid>.fibc[.zst]` supprimé en `defer`) | `202`, `413`, `422` |
| `GET /api/v1/fibc/exports/{fileId}` `[ticket]` | Téléchargement streamé d'un export `.fibc`/`.fibc.zst` depuis `.cockpit-data/exports/` | `200`, `404` |
| `GET /api/v1/fibcpu/calibration` | Lit `~/.fibcalc_calibration.json` (métadonnées, validité, fraîcheur, `confidence ∈ [0.0, 1.0]`) | `200`, `404` |
| `POST /api/v1/fibcpu/calibrate` | Lance `--calibrate` ou `--auto-calibrate` (avec `-n 0 -algo fast -q`, `--profile-max-age 1ns` ou profil isolé) | `202`, `422` |
| `GET /api/v1/fibcpu/profiles/{fileId}` `[ticket]` | Téléchargement d'un profil `pprof` capturé dans `.cockpit-data/profiles/` | `200`, `404` |
| `GET /api/v1/git/refs` | Liste en lecture seule des branches, tags et 20 derniers commits git (`git for-each-ref`, zéro argument utilisateur) pour autocomplétion `--contre REF` (`FR-POLY-04`) | `200` |
| `POST /api/v1/fibpoly/bench` | Lance `bench.ts` (standard ou `--contre REF`) | `202`, `422` |
| `POST /api/v1/fibpoly/differentiel` | Lance `differentiel.ts` (`langs`, `dimensions`, `tokens_k`, `revision`) | `202`, `422` |
| `POST /api/v1/fibpoly/echelle` | Lance `echelle.ts` (`langs`, `scales` convertis en entiers décimaux) | `202`, `422` |
| `POST /api/v1/fibpoly/revisions/clean` | Exécute exclusivement `node contracts/bench.ts --nettoyer` (seul, cf. K10) | `200`, `500` |
| `GET /api/v1/colab/config` / `PUT /api/v1/colab/config` | Lit/modifie l'opt-in Colab et les seuils budget (`warn_cu`, `soft_block_cu`, réinitialisation du cumul `cu_delta`) | `200`, `422` |
| `GET /api/v1/colab/doctor` | Exécute `fibgpu colab doctor [--check-mcp] --json` (`?check_mcp=true\|false`, requiert opt-in) | `200`, `403` |
| `GET /api/v1/colab/status` | Exécute `fibgpu colab status --json` (inclut orphelins `[?]`, requiert opt-in) | `200`, `403` |
| `GET /api/v1/colab/usage` | Exécute `fibgpu colab usage --json` (`cu_balance`, `cu_rate_per_hour`, requiert opt-in) | `200`, `403` |
| `POST /api/v1/colab/stop-all` | Arrêt d'urgence `fibgpu colab stop-all --yes --json` (toujours autorisé si `fibgpu` présent, même opt-in désactivé). Retourne `200` si `remaining == []`, ou `409` avec le JSON `{stopped, remaining}` si `fibgpu` sort en exit `4` avec sessions restantes | `200`, `409`, `500` |
| `GET /api/v1/history` | Recherche paginée et filtrée dans `runs.jsonl`/`campaigns.jsonl` (`?kind=&target=&status=&min_n=&max_n=&from=&to=&colab_only=&cursor=&limit=50`, max `200`) → `{items, total, next_cursor?}` | `200`, `422` |
| `GET /api/v1/history/export` `[ticket]` | Export `format=json\|csv\|md` de l'historique filtré | `200`, `422` |
| `GET /api/v1/storage` | Occupation disque détaillée de `.cockpit-data/` (`runs.jsonl`, `logs/`, `reports/`, `exports/`, `profiles/`) (`FR-HIST-04`) | `200` |
| `POST /api/v1/storage/purge` | Purge contrôlée d'artefacts confinés (`scope: "exports"\|"profiles"\|"logs"\|"reports"`, `older_than_days?`, `file_ids?`) | `200`, `422` |
| `GET /api/v1/telemetry/stream` | Flux SSE global télémétrie hôte + GPU + sessions Colab (zéro polling tant qu'aucun client connecté) | `200` |

### 7.2 Schémas JSON typés clés (TypeScript / contrats API)

```ts
export type TargetID =
  | "fibcpu:fast" | "fibcpu:matrix" | "fibcpu:fft" | "fibcpu:all"
  | "fibcpu:gmp"                  // optionnel : exposé uniquement si fibcalc est compilé avec -tags gmp (Linux/WSL)
  | "poly:go" | "poly:rust" | "poly:ts" | "poly:py"
  | "fibgpu:cpu-flint" | "fibgpu:cuda-ntt" | "fibgpu:cuda-cufft"
  | "fibgpu:colab:cpu-flint" | "fibgpu:colab:cuda-ntt" | "fibgpu:colab:cuda-cufft";

export interface ErrorEnvelope {
  error: {
    code: ErrorCode;
    message: string;
    field?: string;
    details?: unknown;
    max_supported_n?: string;     // uint64 ASCII (cuda-ntt OOM uniquement)
    suggested_actions?: string[]; // ex. ["switch_cuda_ntt", "apply_max_supported_n", "enable_allow_slow_fp64"]
  };
}

export interface RunRequest {
  mode: "single" | "list";
  n?: string;                     // uint64 en chaîne ASCII strict ^[0-9]+$
  list_spec?: string;             // "N" | "A..B" | "n1,n2,..." (<= 100 001 termes)
  targets: TargetID[];
  format: "bin" | "sci" | "none"; // défaut "bin"
  precision?: number;             // 1..34, défaut 7
  timeout_sec?: number;           // défaut adapté au palier (300..1800)
  export_bin?: boolean;           // sauve dans .cockpit-data/exports/
  export_zstd?: boolean;          // FibGPU run uniquement
  override_warnings?: boolean;    // requis pour poly:py > 10M ou iterative/all > 200k

  fibcpu?: {
    threshold?: number;           // 0=auto, -1=off, >0 bits
    fft_threshold?: number;       // 0=auto, -1=off, >0 bits
    strassen_threshold?: number;  // 0=auto, >0 bits (-1 rejeté)
    gc_control?: "auto" | "aggressive" | "disabled";
    gomaxprocs?: number;
    memory_limit?: string;        // normalisé ^[0-9]+[KMGT]?$ (entier non signé)
    profile_max_age?: string;     // durée Go valide >= 0, ex. "168h" ("0" = 168h)
    calibration_profile?: "default" | "isolated" | string; // confiné dans .cockpit-data/profiles/ via os.Root
    cpuprofile?: boolean;
    memprofile?: boolean;
    log_level?: "off" | "error" | "warn" | "warning" | "info" | "debug";
  };

  fibpoly?: {
    algo?: "fast" | "matrix" | "iterative" | "all";
  };

  fibgpu?: {
    threads?: number;             // cpu-flint uniquement
    allow_slow_fp64?: boolean;    // cuda-cufft uniquement (exigé statiquement sur Colab T4/L4/G4)
    no_fibcpu?: boolean;
    colab?: {
      accelerator: "cpu" | "T4" | "L4" | "A100" | "G4" | "H100";
      high_mem?: boolean;
      session?: string;           // ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$
      keep?: boolean;
      remote_build?: boolean;     // CUDA uniquement
      confirmed_cu_optin: boolean;
      budget_override_confirmed?: boolean; // requis au-delà de soft_block_cu (30 CU)
    };
  };
}

export interface TargetExecutionResult {
  target_id: TargetID;
  status: "succeeded" | "failed" | "verify_failed" | "timed_out" | "canceled" | "skipped";
  error_code?: ErrorCode;
  error_message?: string;
  exit_code: number;
  command_preview: string;        // commande reproductible expurgée de tout secret (SEC-LOG-01)
  binary_stale?: boolean;         // true si la cible était en état stale au lancement
  compute_ms: number | null;      // calcul pur (ou list I/O inclus pour poly --list bin/exp, signalé)
  compute_ms_includes_io?: boolean;
  verify_ms: number | null;
  wall_ms: number;
  bitlen?: string;                // uint64 ASCII
  num_limbs?: string;             // uint64 ASCII
  sha256?: string;                // 64 hex
  sci?: string;
  decimal_preview?: string;       // mode single uniquement si bitlen <= 65536 (jamais persisté dans runs.jsonl)
  frames_count?: number;          // mode "list"
  total_bytes?: string;           // mode "list" (uint64 ASCII)
  first_frame_preview?: { n: string; bitlen: string; sha256: string };
  last_frame_preview?: { n: string; bitlen: string; sha256: string };
  max_roe?: number | null;        // cuda-cufft uniquement
  proof?: {
    verified: boolean;
    challenge_primes_count: number;
    binet_ok: boolean;
    cassini_ok?: boolean | null;
    doubling_ok?: boolean | null;
    fibcpu_cross_check?: boolean | null;
  };
  cu_delta: number;               // 0 pour tout job local
  max_supported_n?: string;       // uint64 ASCII (parsé depuis stderr cuda-ntt sur OOM)
  export_file_id?: string;
  profile_files?: { cpu?: string; mem?: string };
}

export interface JobRecord {
  id: string;                     // UUIDv7 triable chronologiquement
  kind: "run" | "build" | "bench" | "suite" | "identities" | "calibrate" | "differentiel" | "echelle" | "verify";
  state: "queued" | "preflight" | "waiting_lock" | "running" | "verifying" | "canceling"
       | "succeeded" | "failed" | "verify_failed" | "timed_out" | "canceled";
  created_at: string;             // RFC3339 UTC
  started_at?: string;
  finished_at?: string;
  git_commit?: string;
  git_dirty?: boolean;
  request: unknown;
  results: TargetExecutionResult[];
  parity?: {
    evaluated: boolean;
    mode: "sha256" | "sci";       // "sci" utilisé par le labo sci (FR-CONF-03)
    unanimous: boolean;
    value?: string;               // sha256 ou chaîne sci unanime
    divergent_groups?: Array<{ value: string; targets: TargetID[] }>;
  };
  total_cu_delta: number;
}

export interface FibcInspectResponse {
  compressed_zst: boolean;
  multi_frame: boolean;
  total_frames: number;           // <= 100 001
  stream_sha256: string;          // 64 hex du flux décompressé
  page: number;
  page_size: number;              // max 200
  frames: Array<{
    n: string;                    // uint64 ASCII
    bitlen: string;               // uint64 ASCII
    num_limbs: string;            // uint64 ASCII
    byte_count: string;           // uint64 ASCII
    sha256: string;               // 64 hex
    low64: string;                // hex "0x..." (uint64)
    top_limbs: string[];          // <= 8 limbs LSW->MSW en hex "0x..." (uint64)
    sci: string;                  // précision demandée (défaut 7)
    binet_ok: boolean;
    binet_bounds: { min_bitlen: string; max_bitlen: string };
    residues: Array<{ prime: string; actual: string; expected: string; ok: boolean }>; // uint64 ASCII
  }>;
}

export interface BenchmarkCampaignResult {
  job_id: string;
  git_commit: string;
  git_dirty: boolean;
  warmup: number;
  runs: number;
  scales: Array<{
    n: string;                    // uint64 ASCII
    entries: Array<{
      target_id: TargetID;
      binary_stale?: boolean;
      compute_ms_includes_io?: boolean;
      compute_ms: { min: number; median: number; p95: number; max: number } | null;
      wall_ms: { min: number; median: number; p95: number; max: number };
      peak_ram_bytes?: string;    // uint64 ASCII
      peak_vram_mib?: number;
      cu_delta: number;
    }>;
  }>;
}
```

> **Précision sur les entiers 64 bits en JSON** : **100 % des entiers `uint64`** (`n`, `bitlen`, `num_limbs`, `byte_count`, `total_bytes`, `peak_ram_bytes`, `max_supported_n`, les 8 grands nombres premiers de défi `primes` dans `[2^62, 2^63)` et leurs résidus `residues`) sont sérialisés en **chaînes décimales ASCII**, et `low64` / `top_limbs` en **chaînes hexadécimales `"0x..."`**, afin d'éviter toute perte de précision JavaScript au-delà de `Number.MAX_SAFE_INTEGER` (`2^53 - 1`, cohérent avec le protocole JSONL v2 de `FibGPU`).

### 7.3 Catalogue des événements SSE

Chaque événement suit le format SSE standard (`id: <seq>\nevent: <type>\ndata: <json>\n\n`, avec `<seq>` `uint64` monotone par flux) et un heartbeat `: ping\n\n` toutes les `15 s`.

**Reprise `Last-Event-ID`** : chaque job conserve un tampon circulaire mémoire de `4 096` événements pendant `10 min` après `job.completed`. Si un client se reconnecte avec un `Last-Event-ID` encore présent, le serveur rejoue exactement les événements manqués ; si `Last-Event-ID` est hors tampon ou si le job est déjà terminal, le serveur émet immédiatement un événement **`job.snapshot`** contenant l'état courant complet du `JobRecord` avant de reprendre le flux (ou de le fermer si terminal).

| Événement SSE | Flux SSE | Payload principal | Fréquence / Déclencheur |
|---|---|---|---|
| `job.snapshot` | `job` | `JobRecord` (état courant + résultats déjà terminés) | Reconnexion `Last-Event-ID` hors tampon ou connexion sur job déjà terminal |
| `job.state` | `job` | `{job_id, state, locks_held, queue_position}` | À chaque transition de la machine à états |
| `target.started` | `job` | `{job_id, target_id, command_preview, started_at}` | Au démarrage d'une cible |
| `target.phase` | `job` | `{job_id, target_id, phase, detail}` | Sur transition de phase (`preflight`, `provisioning`, `deploy`, `compute`, `challenge`, `export`, `cleanup`) |
| `target.progress` | `job` | `{job_id, target_id, elapsed_ms, bytes_streamed, frames_validated, progress_supported: bool}` | Toutes les `250 ms` en streaming `FIBC` / `1 s` sinon |
| `target.log` | `job` | `{job_id, target_id, stream: "stderr"\|"stdout", line, level}` | Ligne par ligne (borné serveur `4 096` lignes / `2 Mio` par cible, secrets masqués `SEC-LOG-01`) |
| `suite.test` | `job` | `{job_id, package, test, action: "run"\|"pass"\|"fail"\|"skip", elapsed_sec, output?}` | Flux `go test -json` (`adapters/suites`) |
| `bench.iteration` | `job` | `{job_id, target_id, n, phase: "warmup"\|"run", iteration, total, compute_ms, wall_ms}` | Fin de chaque itération d'une campagne (`FR-BENCH-01`, `FR-GPU-05`) |
| `telemetry.host` | `telemetry` | `{cpu_pct, ram_used_bytes, ram_total_bytes, wsl_mem_avail_bytes}` | Uniquement si abonné : `2 s` repos, `500 ms` job exploratoire (`wsl_mem_avail_bytes` rafraîchi max `5 s` sur `cpu-flint`, ralenti en benchmark) |
| `telemetry.gpu` | `job + telemetry` | `{name, util_pct, vram_used_mib, vram_total_mib, temp_c, power_w}` | `500 ms` pendant un job CUDA local uniquement (ralenti/suspendu en benchmark) |
| `target.completed` | `job` | `TargetExecutionResult` | Fin d'une cible |
| `parity.evaluated` | `job` | `{job_id, mode, unanimous, value, divergent_groups}` | Après achèvement des cibles d'un duel |
| `job.completed` | `job` | `{job_id, state, finished_at, total_cu_delta}` | Fin terminale du job (ferme le flux SSE) |
| `colab.sessions` | `telemetry` | `{cu_balance, sessions: [{name, accelerator, orphan, age_sec}]}` | Désactivé hors opt-in ; cadence `>= 60 s` + après `run`/`stop-all`/rafraîchissement manuel |

### 7.4 Codes d'erreur métier normalisés

| Code | Signification | Action UI recommandée |
|---|---|---|
| `ERR_USAGE` | Grammaire invalide, option incompatible (`D2`), `N` hors format | Mettre en surbrillance le champ fautif |
| `ERR_CONFIG` | Paramètre invalide (`-strassen-threshold=-1`, `--memory-limit` suffixe/décimal invalide, `FIBCALC_*`) | Afficher la règle attendue |
| `ERR_WARNING_CONFIRM_REQUIRED` | Avertissement bloquant non confirmé (`override_warnings` requis pour `poly:py > 10M` ou `iterative`/`all > 200k`) | Afficher l'avertissement et la case de confirmation explicite |
| `ERR_PREFLIGHT_RAM` | Estimation RAM > `MemAvailable` (`cpu-flint` ou `FibCPU`) | Réduire `N`, ajuster `--threads` ou `--memory-limit` |
| `ERR_PREFLIGHT_VRAM` | VRAM GPU insuffisante (`max_supported_n` sur `cuda-ntt` ; `requested_bytes`/`free_bytes` sur `cuda-cufft`, cf. K15) | Proposer `N = max_supported_n` (`cuda-ntt`) ou bascule `cuda-ntt` / Colab (`cuda-cufft`) |
| `ERR_SLOW_FP64` | `cuda-cufft` refusé sur GPU ratio FP64 > 8 sans `--allow-slow-fp64` | Proposer case `--allow-slow-fp64` ou bascule `cuda-ntt` |
| `ERR_BINARY_MISSING` | Binaire ou `fibcalc` oracle absent (cf. K14) | Bouton « Compiler la cible » ou « Activer `--no-fibcpu` » |
| `ERR_VERIFY_FAILED` | Échec `FIBC` / `.zst`, 8 nombres premiers, Binet, `cassini_ok`, `doubling_ok` ou `max_roe >= 0.40` | Alerte critique rouge + inspection détaillée |
| `ERR_MISMATCH` | Discordance SHA-256, `sci` ou `big.Int` entre cibles / algorithmes (`exit 3` CLI) | Alerte critique rouge + comparaison des groupes |
| `ERR_COLAB_DISABLED` | Appel Colab tenté alors que l'opt-in est désactivé | Lien vers le commutateur opt-in |
| `ERR_COLAB_BUDGET` | Seuil budgétaire CU atteint (`soft_block_cu`) sans `budget_override_confirmed` | Afficher cumul/solde + exiger confirmation explicite |
| `ERR_COLAB_AUTH` | Échec ADC / scopes / clé SSH / piège `EXT-02.4` | Bouton « Ouvrir `colab doctor` » |
| `ERR_COLAB_RATE_LIMIT` | HTTP `412`/`429`/`503` Colab (ex. 1 GPU déjà actif) | Afficher sessions actives + bouton `stop-all` |
| `ERR_TIMEOUT` | Expiration `--timeout` ou deadline job | Proposer d'augmenter le timeout ou réduire `N` |
| `ERR_CANCELED` | Annulé par l'utilisateur (`DELETE /api/v1/jobs/{id}`) ou arrêt gracieux serveur | Information neutre |
| `ERR_SERVER_RESTARTED` | Job interrompu par crash/redémarrage brutal du serveur `cockpit` (réconcilié au démarrage) | Afficher l'état réconcilié et inviter à relancer (ou vérifier `colab status`) |
| `ERR_RUNTIME_IO` | Erreur générique d'exécution ou d'écriture `stdout`/fichier (`exit 1` `FibCPU` / `FibPolyglotte` Go/TS/Py) | Afficher l'extrait `stderr`, vérifier l'espace disque et les permissions |
| `ERR_SUITE_FAILED` | Échec d'un banc ou d'une suite (`exit 1` `bench.ts`/`echelle.ts`/`differentiel.ts`, `exit 3` `differentiel.ts`, ou `go test`) | Ouvrir le détail des cas en échec ou des groupes divergents |
| `ERR_LOCK_BUSY` | Conflit d'acquisition non bloquant (`buildMu` déjà occupé → HTTP `409`) | Réessayer après fin du build actif |
| `ERR_UPLOAD_TOO_LARGE` | Fichier téléversé > `--max-upload-bytes` (`1 Gio` défaut) ou décompression `.zst` > `2 Gio` (HTTP `413`) | Augmenter `--max-upload-bytes` ou inspecter un export local |
| `ERR_FORBIDDEN` | Rejet sécurité locale : `Host`, `Origin`, `Sec-Fetch-Site` ou `X-Cockpit-Token` invalide/absent (HTTP `403`) | Recharger l'application depuis `http://127.0.0.1:<port>` |
| `ERR_NOT_FOUND` | Ressource (`job`, `fileId`, `calibration`) introuvable ou hors périmètre confiné (HTTP `404`) | Vérifier l'identifiant ou rafraîchir la liste |

---

## 8. Exigences non fonctionnelles, Sécurité et Stratégie de test

### 8.1 Exigences non fonctionnelles (`NFR-*`)

| ID | Exigence | Cible mesurable |
|---|---|---|
| `NFR-PERF-01` | **Démarrage rapide** | Serveur prêt en `< 300 ms` ; UI rendue en `< 1,5 s` ; sonde environnement locale complète en `< 5 s` (WSL2 démarré) sans bloquer l'affichage initial. |
| `NFR-MEM-01` | **Streaming `O(1)` RAM** | Validation, hachage SHA-256, 8 résidus et export de `F(10B)` (`827,6 Mio` `.fibc` ou `.fibc.zst`) avec tampon fixe `64 Kio` et RSS OS backend (`PeakWorkingSetSize` Windows / `VmHWM` Linux) `< 128 Mio`. Plafonds stricts : upload `1 Gio` défaut, décompression `.zst` `2 Gio`, multi-trames `<= 100 001` trames paginées (`200`/page). |
| `NFR-MEM-02` | **Logs bornés** | Serveur : propre `limitedBuffer` (`cockpit/internal/proc`) `32 Kio` pour erreurs courtes, plafond `4 096` lignes / `2 Mio` par cible pour le streaming SSE et `.cockpit-data/logs/`. Client UI : ring buffer de `10 000` lignes (aligné sur le TUI `FibCPU`). |
| `NFR-REL-01` | **Zéro orphelin & arrêt gracieux** | Fin de processus garantie par `CREATE_NEW_PROCESS_GROUP` + Job Object Windows + nettoyage PGID Linux/WSL2 sur annulation, timeout ou arrêt (`SIGINT`/`SIGTERM`, budget global `7 s` local / `35 s` Colab), plus réconciliation au redémarrage après crash (`ERR_SERVER_RESTARTED`). |
| `NFR-PORT-01` | **Portabilité OS** | Support complet **Windows 11 + WSL2** (environnement principal vérifié), **Linux natif** (Ubuntu 24.04+) et **macOS** (CPU/Polyglotte ; `FibGPU` sans moteur local macOS). Télémétrie sans CGO (`telemetry_{windows,linux,darwin}.go`). Lanceurs `scripts/cockpit.ps1` (PowerShell 5.1+ strict, ASCII pur 7 bits, sans `&&`/`||`/`$IsWindows`) et `scripts/cockpit.sh` (`ensure_go_toolchain >= 1.26`). |
| `NFR-OFF-01` | **100 % hors ligne (hors Colab)** | Zéro appel réseau externe, zéro CDN de polices ou de scripts, zéro télémétrie sortante. |

### 8.2 Exigences de sécurité (`SEC-*`)

| ID | Exigence | Mécanisme d'application |
|---|---|---|
| `SEC-NET-01` | **Écoute boucle locale stricte & timeouts HTTP** | Bind exclusif IPv4 sur `127.0.0.1:<port>` (`--port` défaut `8765`, `--port 0` autorisé en tests ; flags `--addr` et `--allow-remote` volontairement **absents** en MVP/V1). `net/http.Server` configuré avec `ReadHeaderTimeout: 10s`, `IdleTimeout: 60s`, `WriteTimeout: 0` (pour les flux SSE longs) et deadlines par requête sur les endpoints REST courts. |
| `SEC-NET-02` | **Protection anti-DNS rebinding, CSRF local, SSE & téléchargements** | (a) `Host` strictement dans `{127.0.0.1:<port>, localhost:<port>}` ; (b) `Origin` (si présent sur `POST`/`PUT`/`DELETE`) exactement égal à l'origine locale + vérification `Sec-Fetch-Site` (`same-origin`/`none`) ; (c) zéro `Access-Control-Allow-Origin`, en-têtes `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store` sur `GET /`, `Content-Security-Policy: default-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:` ; (d) jeton `256 bits` (`crypto/rand`) injecté **uniquement** dans `<meta name="cockpit-token" content="...">` sur `GET /` (**jamais** en query string URL) et exigé dans `X-Cockpit-Token` sur toutes les routes `/api/v1/*` (y compris SSE consommé via `fetch()` + `ReadableStream`) ; (e) téléchargements streamés protégés par ticket usage unique `30 s` (`POST /api/v1/downloads/ticket`) ; (f) mode dev opt-in explicite `--dev` (+ `--dev-origin`, défaut `http://127.0.0.1:5173`, inactif sinon) écrivant `.cockpit-data/.dev-token` (`0600`) pour le proxy Vite. |
| `SEC-EXEC-01` | **Zéro injection shell** | Interdiction absolue de `cmd /c`, `powershell -Command` ou `bash -lc` concaténant des entrées utilisateur. Toutes les invocations utilisent `exec.CommandContext(ctx, bin, args...)`, y compris sous WSL2 (`wsl -e <posix_bin> <args...>`). Les rares commandes de sonde fixes (`grep MemAvailable /proc/meminfo`, `nvidia-smi`) n'acceptent **aucun** argument utilisateur. |
| `SEC-VAL-01` | **Liste blanche & grammaires strictes** | `TargetID` validé contre le registre statique ; `N` validé `^[0-9]+$` (`uint64`) ; `list_spec` validée par grammaire stricte et plafonnée à `<= 100 001` termes ; `--session` validé `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` ; filtre `-run` (`suites/run`) validé `len <= 128` + `regexp.Compile` et passé sous forme `-run=<expr>` ; `REF` git validé `^[A-Za-z0-9._/@~^-]{1,128}$` sans `..`, `@{`, préfixe `/` ou `-`, ni suffixe `.lock`, suivi de `git rev-parse --verify --end-of-options <ref>^{commit}`. |
| `SEC-FS-01` | **Confinement strict des fichiers & uploads** | Aucun chemin arbitraire lu ou écrit depuis une requête HTTP. Les accès passent par `os.Root` (Go `1.26`) ouvert sur les répertoires blancs en écriture (`.cockpit-data/{exports,profiles,reports,logs,tmp}/`) ou lecture seule (`FibGPU/contracts/`, `FibPolyglotte/contracts/`). **Exception constante lecture seule** : `filepath.Join(os.UserHomeDir(), ".fibcalc_calibration.json")` (aucune portion fournie par l'utilisateur, requis par `FR-CPU-02`). Tout `fileId` est validé sur `^[A-Za-z0-9._-]{1,128}$` (sans séparateur) avec rejet des symlinks via `Lstat` avant passage à `fibgpu verify`. Uploads traités via `r.MultipartReader()` + `http.MaxBytesReader` (jamais `ParseMultipartForm`), garde anti-bombe `.zst` (`io.LimitReader` `2 Gio` + contrôle en-tête 24 o + timeout `60 s`), staging `.cockpit-data/tmp/<uuid>.fibc[.zst]` supprimé en `defer` et purgé au démarrage. |
| `SEC-FS-02` | **Protection jonction Windows `node_modules`** | Toute suppression de `.build/revisions` dans `FibPolyglotte` passe exclusivement par `node contracts/bench.ts --nettoyer` (seul, cf. K10). |
| `SEC-CU-01` | **Double barrière `0 CU`** | `POST /api/v1/runs` et `POST /api/v1/benchmarks` refusent tout job Colab (`403 ERR_COLAB_DISABLED`) si `config.colab_enabled != true` **ou** `confirmed_cu_optin != true`. `GET /api/v1/colab/{doctor,status,usage}` exigent `colab_enabled == true` (`NFR-OFF-01`). Seul `POST /api/v1/colab/stop-all` demeure toujours autorisé. `tests/runner` conserve intact `ErrColabForbidden`. |
| `SEC-LOG-01` | **Expurgation des secrets dans les journaux** | Rédaction/masquage systématique de tout secret (`X-Cockpit-Token`, en-têtes `Bearer`, jetons ADC, clés privées SSH) avant émission dans `target.log`, `command_preview` ou persistance dans `runs.jsonl` / `.cockpit-data/logs/`. |

### 8.3 Stratégie de test

1. **Tests unitaires & sécurité Go (`cockpit/internal/...`, `go test -race ./...`, sans matériel spécialisé)** :
   - Validateurs de grammaires, règles `D2` (`preflight`), normalisation des codes de sortie des 3 modules (incluant `exit 3` `differentiel.ts`), parsing distinct `max_supported_n=` (`cuda-ntt`) vs `requested_bytes` (`cuda-cufft`), fixtures réelles `bench.ts`/`differentiel.ts`/`echelle.ts`, parité `FormatSciFromWindow` `P ∈ [1, 34]`.
   - Ordonnanceur : exclusion mutuelle `buildMu`/`gpuColabMu`/`heavyRamMu`/`gpuLocalMu`/`cpuPool`, absence de deadlock, annulation propre d'un faux sous-processus enfant (Job Object / `PGID`), reprise SSE `Last-Event-ID` / `job.snapshot` et troncature `4 096` lignes / `2 Mio`.
   - Sécurité HTTP & fichiers : rejet `Host` invalide, `Origin`/`Sec-Fetch-Site` tiers, `X-Cockpit-Token` absent, traversée `../` et symlinks sur `os.Root`, upload `> MaxUploadBytes` (`413`), bombe `.zst`, refus Colab sans opt-in, rédaction `SEC-LOG-01`.
2. **Tests d'invariants propres à `cockpit/` (`cockpit/internal/invariants_test.go`)** :
   - Zéro `cmd /c`, `powershell -Command` ou `bash -lc` avec entrées utilisateur (`SEC-EXEC-01`).
   - Conformité PowerShell 5.1+ ASCII 7 bits de `scripts/cockpit.ps1`.
   - Zéro appel `colab` dans tous les chemins d'exécution locaux (`0 CU`).
   - Zéro import `internal/` des 4 modules voisins (`FibCPU`, `FibPolyglotte`, `FibGPU`, `tests`).
3. **Tests d'intégration `0 CU` adaptatifs (`cockpit/internal/api`)** :
   - Exécution bout-en-bout (`N = 1000` et `N = 1M`) contre les binaires locaux, flux SSE, parité SHA-256 unanime et inspecteur `.fibc`/`.fibc.zst` sur `FibGPU/contracts/fib_94.fibc` et `FibPolyglotte/contracts/oracle.fibc`.
   - `t.Skip` propre en CI Linux lorsque WSL2 ou GPU CUDA sont absents ; exécution complète obligatoire sur l'hôte de référence Windows 11 + WSL2 + RTX 5080.
4. **Tests Frontend (`cockpit/web/`)** :
   - `tsc --noEmit` + tests unitaires Vitest (calculateur pré-vol, règles `D2`, client SSE `fetch`+`ReadableStream`, sérialisation `uint64` en chaînes, formatage `tabular-nums`) + smoke test E2E Playwright contre `cockpit --port 0 --no-open` en mode local `0 CU`.
5. **Porte de non-régression du monorepo (obligatoire à chaque PR)** :
   - `FibCPU` : `scripts/check.ps1` / `scripts/check.sh` (inclut `arch_test.go`).
   - `FibPolyglotte` : `npm run check` (`549` tests).
   - `FibGPU` : `go test ./...` (inclut `arch_test.go` et `invariants_test.go` : 10 invariants).
   - `tests/` : `scripts/test-consolidated.ps1 -Tier standard` (`0 CU`).

---

## 9. Risques, mitigations, décisions d'architecture (ADR) et hors-périmètre

### 9.1 Registre des risques et mitigations

| Risque | Probabilité | Impact | Mitigation intégrée au design |
|---|---|---|---|
| **OOM hôte lors d'un duel `10B` parallèle** (`FibCPU` ~11 Gio + `cpu-flint` ~9 Gio) | Élevée sans garde | Critique (freeze OS) | Verrou `heavyRamMu` sérialisant tout job `N >= 1B` ou RAM estimée `>= 2 Gio` + exécution sérielle intra-duel dès `N >= 100M` + pré-vol RAM. |
| **Fuite de session GPU Google Colab facturée** (fermeture navigateur, crash serveur, orphelin `[?]`) | Moyenne | Élevé (perte CU) | `SessionGuard` côté `fibgpu`, grâce `30 s` à l'annulation/arrêt serveur, bandeau persistant `colab status --json`, bouton `stop-all --yes --json`, avertissement post-crash, budget `25`/`30 CU` (cf. K13). |
| **Worker orphelin Windows / WSL2 lors d'annulation (`bigfft` ou `fib_cuda`)** | Moyenne | Moyen (CPU/VRAM bloqués) | `CREATE_NEW_PROCESS_GROUP` + Windows Job Object (`KILL_ON_JOB_CLOSE`) + `cmd.Cancel`/`cmd.WaitDelay` (`5 s`) + signalement explicite PGID Linux côté WSL2 (cf. K04). |
| **Fragilité du parsing texte des bancs `FibPolyglotte`** (`bench.ts`, `differentiel.ts`, `echelle.ts` sans `--json`) | Moyenne | Moyen | Parseurs ligne à ligne couverts par fixtures réelles ; en V2 optionnelle, un pont TS en lecture seule dans `cockpit/` peut importer les fonctions exportées de `bench.ts` et `echelle.ts` (`differentiel.ts` n'exporte aucun symbole et reste piloté via CLI + fixtures). |
| **Dérive silencieuse des résultats `FibCPU` via `~/.fibcalc_calibration.json`** | Élevée | Moyen (benchmarks non reproductibles) | Lecture et affichage systématiques du profil actif + mode `calibration_profile: "isolated"` (`.cockpit-data/profiles/cal_<job_id>.json`) et drapeau `binary_stale` (cf. K07). |
| **Échec `FibGPU` sous Windows si lancé sans WSL2** | Élevée sans garde | Élevé | Routage automatique Windows → WSL2 pour `run/bench --target local` et `list`, décompression pure Go pour `verify` `.fibc.zst`, diagnostic WSL2 au démarrage (cf. K01). |

### 9.2 Décisions d'architecture structurantes (ADR du cockpit)

| ADR | Décision | Alternatives écartées & justification |
|---|---|---|
| **ADR-C01** | **Backend Go `1.26+` pur (sans CGO) dans `cockpit/` réutilisant `tests/runner` & `tests/fibc` via `require` + `replace ../tests` (sans `go.work`), avec `klauspost/compress/zstd` et `cockpit/web/embed.go` (`//go:build embed_ui`)** | *Écarté : Backend Node/TS ou `go.work`* — Node/TS dupliquerait `fibc` streaming `O(1)` RAM, l'oracle 128 bits, `ToWSLPath` et le registre des cibles, et perdrait le mono-binaire ; `go.work` risquerait d'interférer avec `FibGPU/internal/invariants_test.go`. Les dépendances Go pures sans CGO (zstd) restent cantonnées à `cockpit/`. |
| **ADR-C02** | **REST JSON + SSE (`text/event-stream`) consommé via `fetch()` + `ReadableStream` et reprise `Last-Event-ID` / `job.snapshot`** | *Écarté : WebSocket, gRPC-Web ou `EventSource` natif* — le flux temps réel est unidirectionnel serveur → client ; `fetch()` + `ReadableStream` supporte `X-Cockpit-Token` et `Last-Event-ID` en en-têtes sans exposer le jeton en URL. |
| **ADR-C03** | **Pilotage 100 % sous-processus sans modifier `FibCPU`/`FibPolyglotte`/`FibGPU`** | *Écarté : Import Go direct de `FibCPU/internal/orchestration` ou ajout d'un flag `--ndjson` dans `FibCPU`* — violerait `P1` et toucherait `FibCPU/internal/arch_test.go`. En contrepartie, `compute_ms` est extrait de `stderr` JSON `slog` (`"calculation completed"`) et l'absence de `%` natif est assumée (cf. K03). |
| **ADR-C04** | **Adaptateur Google Colab strictement isolé dans `cockpit/internal/colab`** | *Écarté : Lever `ErrColabForbidden` dans `tests/runner`* — affaiblirait la garantie `0 CU` de la suite `tests/`. L'isolation garantit que le chemin local ne peut jamais déclencher Colab. |
| **ADR-C05** | **Persistance JSONL append-only robuste en MVP/V1, interface `store.Store` prête pour `modernc.org/sqlite` en V2** | *Écarté : PostgreSQL ou SQLite CGO* — zéro CGO sous Windows, reprise sur ligne tronquée après crash, exclusion des champs volumineux, rotation/alerte à `50 Mio` / `25 000` entrées, fichiers directement auditables. |
| **ADR-C06** | **Routage transparent Windows ↔ WSL2 par type de commande `FibGPU` + décompression `.fibc.zst` pure Go** | *Écarté : Exiger de lancer tout le cockpit dans WSL2* — dégraderait la mesure native Windows de `FibCPU` (`QueryPerformanceCounter`) et `FibPolyglotte` (`.exe` natifs) et casserait `verify --parity` lorsque `FibCPU/fibcalc` ELF Linux n'est pas compilé. |

### 9.3 Hors-périmètre explicite

Ne font **pas** partie du périmètre de `DashboardPRD.md` :
- Toute modification de code, de CLI, de format binaire ou d'algorithme dans `FibCPU/`, `FibPolyglotte/`, `FibGPU/` ou `tests/`.
- L'exposition réseau publique / multi-utilisateurs / authentification OAuth ou SSO (le cockpit est un outil développeur local `127.0.0.1`).
- L'affichage ou la conversion en base 10 complète pour des termes `bitlen > 65 536` (contraire à la convergence 100 % binaire du dépôt).
- Le provisionnement automatique des prérequis système (`gcloud`, pilotes CUDA, `nvcc`, `rustup`) : le cockpit diagnostique et guide, il n'administre pas l'OS.
- L'édition de code source depuis le navigateur (IDE Web).

---

## 10. Feuille de route incrémentale et critères d'acceptation

### 10.1 Découpage en 3 phases

| Phase | Objectif | Livrables inclus | Critère de sortie (« Definition of Done ») |
|---|---|---|---|
| **Phase 1 — MVP Local (`0 CU`)** | Cockpit autonome opérationnel sur les 3 modules en local | Squelette `cockpit/` (`require`+`replace ../tests`, `cockpit/web/embed.go` + `embed_stub.go`) + `scripts/cockpit.{ps1,sh}` ; **Vue 1** (santé `0 CU`, mtime `stale` y compris `FibGPU`, builds SSE sous `buildMu`, télémétrie hôte/`nvidia-smi` sans CGO, badge `0 CU` + rejet `403 ERR_COLAB_DISABLED`) ; **Vue 2** (Studio simple + duel, pré-vol RAM/VRAM/D2, SSE `fetch`+`ReadableStream` + `Last-Event-ID`/`job.snapshot`, parité SHA-256, `sci` `1..34` via `FormatSciFromWindow`, export `.fibc` + tickets téléchargement + quota/purge `exports/` `FR-HIST-04`) ; **Vue 5 (partielle)** (Inspecteur `.fibc`/`.fibc.zst` pure Go streaming `O(1)` RAM, plafonds `1 Gio`/`2 Gio`/`100 001` trames + `fibgpu verify`) ; ordonnanceur complet (`buildMu`, `heavyRamMu`, `gpuLocalMu`, `cpuPool`, Job Object/PGID Win+WSL2, shutdown gracieux) ; persistance `runs.jsonl` robuste ; sécurité `SEC-*`. | Un développeur sous Windows 11 + WSL2 ou Linux lance `scripts/cockpit.*`, vérifie l'état des 11 cibles locales de base en `< 5 s`, lance un duel `1B` cross-modules avec parité SHA-256 verte, annule un job `10B` (local et WSL2) sans processus orphelin, inspecte un `.fibc`/`.fibc.zst` en `< 128 Mio` RAM, le tout à `0 CU`. |
| **Phase 2 — V1 Expertise locale, Benchmarks & Conformité (`0 CU`)** | Exploitation complète des capacités expertes locales de chaque laboratoire | **Vue 3A** (`FibCPU` tuning, gestionnaire `~/.fibcalc_calibration.json`, `--calibrate`/`--auto-calibrate` sûr avec `-n 0 -algo fast -q` et profil isolé, `pprof`) ; **Vue 3B-Local (`FibGPU` `0 CU`)** (`FR-GPU-01` options locales `--threads`/`--allow-slow-fp64`/`--no-fibcpu`, `FR-GPU-04` jauge `max_roe` + assistance OOM différenciée `cuda-ntt`/`cuda-cufft`, `FR-GPU-05` `fibgpu bench --target local`) ; **Vue 3C** (`FibPolyglotte` matrice, `differentiel.ts`, `echelle.ts`, `bench.ts --contre REF` + `GET /api/v1/git/refs` + `--nettoyer`) ; **Vue 4** (campagnes multi-paliers log-log `compute_ms` vs `wall_ms`, `min`/`median`/`p95`/`max`, comparaison A/B) ; **Vue 5 (complète)** (suites `tests/` `standard`/`high`/`extreme` + `-short`, identités croisées, labo `sci`) ; **Vue 6** (historique paginé/filtrable, logs archivés, re-run, exports JSON/CSV/MD). | Tous les workflows locaux avancés des 3 modules (`FibCPU`, `FibGPU` local, `FibPolyglotte`) et de `tests/` sont pilotables sans quitter le navigateur ; 100 % des tests de non-régression du monorepo et `cockpit/internal/invariants_test.go` restent verts. |
| **Phase 3 — V2 Google Colab Opt-in & Analytique** | Pilotage gouverné des GPU distants et analytique historique étendue | **Vue 3B-Colab (opt-in)** (`FR-GPU-02` interrupteur opt-in, `colab doctor/status/usage`, `FR-ENV-06` bandeau persistant + `stop-all`, sessions `--session`/`--keep`, `--remote-build`, `FR-GPU-03` budget cumulatif `25`/`30 CU` + `budget_override_confirmed`, minuterie proxy `< 60 min`, `fibgpu bench --target colab`) ; migration optionnelle du store vers `modernc.org/sqlite` (zéro CGO) ; comparaison graphique local RTX 5080 vs Colab T4/L4/A100/G4/H100 ; pont TS optionnel `bench.ts`/`echelle.ts`. | Un run Colab `A100 10B` est exécuté avec confirmation tarifaire, `cu_delta` archivé, `max_roe < 0.40` validé, et `0` session orpheline après `stop-all` ; le mode par défaut reste `0 CU` vérifié. |

### 10.2 Matrice de critères d'acceptation vérifiables

| ID | Phase | Critère d'acceptation vérifiable | Méthode de preuve |
|---|---|---|---|
| **AC-01** | MVP | **Intégrité du monorepo** : `git status` confirme zéro modification dans `FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `tests/` ; toutes les portes qualité existantes et `cockpit/internal/invariants_test.go` passent. | Exécution `FibCPU/scripts/check.*`, `FibPolyglotte` `npm run check`, `FibGPU` `go test ./...`, `tests/` `standard`, `cockpit` `go test -race ./...`. |
| **AC-02** | MVP | **Garantie `0 CU` par défaut** : au démarrage, sur refresh, sur tout run Studio/Benchmark/Suite/Inspecteur avec Colab désactivé, `0` appel `colab` n'est émis et tout `POST /api/v1/runs` ou `POST /api/v1/benchmarks` avec `fibgpu.colab` renvoie `403 ERR_COLAB_DISABLED`. | Test automatisé d'intégration + garde d'invocation adaptateur. |
| **AC-03** | MVP | **Routage Windows/WSL transparent** : sous Windows 11, un duel combinant `fibcpu:fast`, `poly:rust` et `fibgpu:cuda-ntt` à `N = 100M` réussit (`3/3`, parité SHA-256 `db66424f296e…`) sans intervention manuelle WSL. | Test d'intégration Windows 11 + WSL2. |
| **AC-04** | MVP | **Règles pré-vol & bogues absorbés** : (a) `-strassen-threshold=-1` est impossible côté UI et rejeté `422 ERR_CONFIG` côté API ; (b) `--memory-limit 4GB` ou `1.5G` est rejeté `422 ERR_CONFIG` (ou normalisé côté UI) ; (c) `fibgpu:cuda-cufft` en mode `list` est bloqué avant lancement ; (d) `poly:py` sur `N = 1B` renvoie `422 ERR_WARNING_CONFIRM_REQUIRED` sans `override_warnings=true`. | Tests unitaires `preflight` + tests API HTTP `422`. |
| **AC-05** | MVP | **Streaming `O(1)` RAM sur `10B`** : l'inspection de `F(10B)` (`827,6 Mio` `.fibc` ou `.fibc.zst`) valide `bitlen = 6 942 419 136`, `SHA-256 = 725499faec5b…`, `8/8` résidus premiers et `sci(7) = 1.413521e+2089876402` avec RSS OS backend (`PeakWorkingSetSize` Win / `VmHWM` Linux) `< 128 Mio`. | Test de charge mémoire sur `F(10B)` (`.fibc` et `.fibc.zst`). |
| **AC-06** | MVP | **Annulation propre sans orphelin (Win + WSL2)** : `DELETE /api/v1/jobs/{id}` sur un job `FibCPU 10B`, `FibPolyglotte ts 10B` ou `FibGPU` WSL2 (`cpu-flint`/`cuda-ntt` `10B`) termine le job en état `canceled` sous `<= 6 s` et laisse `0` processus enfant vivant côté Windows et côté WSL2. | Test d'intégration d'annulation (vérification table des processus Windows et WSL2). |
| **AC-07** | V1 | **Nettoyage sécurisé `.build/revisions`** : le clic « Nettoyer `.build/revisions` » supprime les extractions git (`bench.ts --contre` et `differentiel.ts --revision`) tout en laissant `FibPolyglotte/node_modules/` intégralement intact sous Windows. | Test d'intégration après `bench --contre HEAD`. |
| **AC-08** | MVP | **Sécurité locale, SSE & téléchargements** : les requêtes avec `Host: evil.local`, `Origin: http://evil.local`, sans `X-Cockpit-Token` (REST et SSE), ou tentant une traversée `../../FibCPU/go.mod` / symlink sur `/api/v1/fibc/exports/` sont rejetées (`400`/`403`/`404`) ; les téléchargements streamés fonctionnent par ticket usage unique (`30 s`) sans jeton maître en URL. | Suite de tests de sécurité `cockpit/internal/api`. |
| **AC-09** | MVP | **Ordonnanceur, reprise SSE & troncature logs** : deux requêtes `1B` simultanées sont sérialisées par `heavyRamMu` (vérifié sous `go test -race`), un build concurrent renvoie `409 ERR_LOCK_BUSY`, une reconnexion SSE avec `Last-Event-ID` rejoue les événements manqués (ou émet `job.snapshot` si hors tampon) et un flux verbeux est tronqué proprement à `4 096` lignes / `2 Mio`. | Tests de concurrence et SSE `cockpit/internal/{scheduler,api}`. |
| **AC-10** | MVP | **Plafonds `.fibc.zst`, anti-bombe & parité `sci`** : un upload dépassant `--max-upload-bytes` renvoie `413 ERR_UPLOAD_TOO_LARGE`, une bombe `.zst` (> `2 Gio` ou dépassant l'en-tête 24 o) est rejetée sans pic RAM, et `FormatSciFromWindow` atteint `100 %` de parité sur `P ∈ [1, 34]` contre `FibCPU`, `FibPolyglotte` et `FibGPU` (cas *half-to-even* et report `9.999…`). | Tests unitaires et sécurité `cockpit/internal/fibcapi`. |
| **AC-11** | V1 | **Suites `tests/` & isolation calibration `FibCPU`** : `POST /api/v1/suites/run` (`tier: "standard"`, `short: true`) streame les événements `suite.test` et permet le téléchargement des rapports `.json`/`.md` via `GET /api/v1/jobs/{id}/report` ; une exécution `FibCPU` avec `calibration_profile: "isolated"` (et `--auto-calibrate`) laisse `~/.fibcalc_calibration.json` strictement intact (mtime/contenu inchangés). | Tests d'intégration `cockpit/internal/adapters/{suites,fibcpu}`. |
| **AC-12** | V2 | **Gouvernance Colab & arrêt d'urgence** : blocage souple `422 ERR_COLAB_BUDGET` au seuil `30 CU` sans `budget_override_confirmed`, alerte visuelle proxy à `50 min`, exécution `POST /api/v1/colab/stop-all` acceptée même opt-in désactivé (retournant `409` + `{stopped, remaining}` sur exit `4`), et `0` orphelin `[?]` validé par tests simulés CI + test réel opt-in. | Tests simulés `cockpit/internal/colab` + validation opt-in manuelle. |

---

## Annexe A. Journal des décisions (`grill-me`)

Ce journal consigne les **25 décisions d'architecture (`Q01..Q25`)** tranchées par démarche systématique branche par branche et ancrées dans le code source du dépôt :

| ID | Sujet | Décision retenue | Justification courte | Renvois PRD |
|---|---|---|---|---|
| **Q01** | Découpage Vue 3B (`FibGPU`) MVP / V1 / V2 | Maintenir le MVP strictement local (`0 CU`), déplacer **Vue 3B-Local** (`FR-GPU-01` local, `FR-GPU-04`, `FR-GPU-05 --target local`) en **V1**, et réserver **Vue 3B-Colab** (`FR-GPU-02`, `FR-GPU-03`, `bench --target colab`) à la **V2**. | Permet d'exploiter `fibgpu bench --target local`, `max_roe` et l'assistance OOM RTX 5080 dès la V1 sans attendre Colab. | §5.3B, §10.1 |
| **Q02** | Module `cockpit/`, `replace ../tests` et symboles exportés | 5e module autonome avec `require` + `replace ../tests` **sans `go.work`**. N'importer que les symboles réellement exportés (`SupportsRawFIBCStdout`, etc.) ; `cockpit/internal/{discovery,proc}` implémentent mtime et `limitedBuffer`. | `isStaleAgainstSources` et `limitedBuffer` sont non exportés (`tests/runner`) ; l'absence de `go.work` préserve les invariants `FibGPU`. | §3.2A, §4.1, §4.3, `FR-ENV-02`, `ADR-C01` |
| **Q03** | Backend Go vs Node/TS face aux bancs TS `FibPolyglotte` | Conserver Go `1.26+` + parseurs CLI ligne à ligne testés sur fixtures réelles (V1). Pont TS lecture seule optionnel en V2 limité à `bench.ts`/`echelle.ts` (`differentiel.ts` n'exporte aucun symbole). | Évite de dupliquer `tests/fibc` et `tests/runner`, conserve le mono-binaire Go et `os.Root`. | §4.4, §9.1, `ADR-C01` |
| **Q04** | Progression et `compute_ms` de `FibCPU` | Conserver le pilotage 100 % sous-processus (`ADR-C03`). En `-format bin\|sci`, passer `-machine --log-level debug` sans `-d`/`-c`, extraire `compute_ms = duration_seconds * 1000` de `"calculation completed"` (`stderr` JSON `slog`), et calculer les indicateurs `O(1)` dans `cockpit/`. | `rawStdout` instancie `NullProgressReporter` et ignore `-d`/`-c` (`calculate.go:173,270`) ; `slog` JSON fournit `duration_seconds` sans toucher `FibCPU`. | `K03`, §4.4, `FR-CPU-03`, `ADR-C03` |
| **Q05** | Matrice de routage Windows/WSL2/Linux/macOS pour `FibGPU` | Win : `run/bench --target local` et `list` → WSL2 ; `colab *` / `--target colab` / `verify` `.fibc` brut → `fibgpu.exe` ; `verify` `.fibc.zst` → `fibgpu.exe` si `zstd.exe` présent, sinon décompression pure Go vers `.cockpit-data/tmp/` + `fibgpu.exe verify [--parity]`. Linux : direct. macOS : `fibgpu:*` local `unavailable`. | Préserve `--parity` contre `FibCPU/fibcalc.exe` sous Windows même sans binaire ELF Linux `FibCPU`. | `K01`, §4.4, `ADR-C06`, `NFR-PORT-01` |
| **Q06** | Annulation fiable de l'arbre de processus (Win/WSL2/POSIX) | `CREATE_NEW_PROCESS_GROUP` + Job Object (`KILL_ON_JOB_CLOSE`) + `cmd.Cancel`/`cmd.WaitDelay` (`5 s` local / `30 s` Colab) + encadrement `setsid`/PGID suivi côté WSL2 avec `wsl -e kill -INT`/`-KILL -<pgid>` avant `TerminateJobObject`. | `wsl.exe -e` sans PTY ne propage pas toujours la fermeture du Job Object aux workers `fib_flint`/`fib_cuda`. | §4.5, §4.6C, `NFR-REL-01`, `AC-06` |
| **Q07** | Bind `127.0.0.1`, CSRF/DNS rebinding, SSE & téléchargements | Bind exclusif `127.0.0.1:<port>` (`--port` seul, sans `--addr`), `Host` ∈ `{127.0.0.1, localhost}`, jeton `256 bits` uniquement dans `<meta name="cockpit-token">` (`Cache-Control: no-store`, jamais en URL), SSE via `fetch()`+`ReadableStream`, téléchargements par ticket usage unique `30 s` (`POST /api/v1/downloads/ticket`), `--dev`/`--dev-origin` opt-in. | `EventSource` et `<a download>` ne supportent pas d'en-têtes personnalisés ; un jeton en URL fuite via l'historique et `ps`. | §4.1, §4.3, §7.1, `SEC-NET-01`, `SEC-NET-02`, `AC-08` |
| **Q08** | Plafonds upload, bombes `.zst`, multi-trames & `os.Root` | Upload `r.MultipartReader()` plafonné à `1 Gio` défaut (`--max-upload-bytes`, `413 ERR_UPLOAD_TOO_LARGE`) ; anti-bombe `.zst` (`2 Gio` / `60 s` / en-tête 24 o) ; multi-trames plafonné à `100 001` trames avec pagination JSON (`200`/page) ; confinement strict `os.Root` + rejet symlinks `Lstat`. | `ValidateStreamList` accumule `FrameSummary` en tranche (`O(nb_trames)`) et un `.zst` malveillant saturerait la RAM sans borne. | `FR-CONF-04`, §7.1, §7.4, `NFR-MEM-01`, `SEC-FS-01`, `AC-10` |
| **Q09** | Persistance JSONL (MVP/V1) vs SQLite `modernc.org/sqlite` (V2) | Conserver JSONL append-only derrière `store.Store` en MVP/V1, SQLite pur Go en V2. Ajouter 3 règles : reprise sur dernière ligne tronquée, exclusion des champs lourds (`decimal_preview`, logs complets), alerte/rotation à `50 Mio` / `25 000` entrées. | Zéro CGO, démarrage `< 50 ms` pour `10 000` entrées, fichiers directement auditables. | §4.7, `ADR-C05` |
| **Q10** | Hiérarchie de verrous & transitions de la machine à états | Ajouter `buildMu` en tête (`buildMu → gpuColabMu → heavyRamMu → gpuLocalMu → cpuPool`), découpler `gpuColabMu` des verrous locaux, sérialiser les duels dès `N >= 100M`/CUDA/benchmark, ajouter `queued`/`preflight --> canceled` et `verifying --> canceling`, définir l'agrégation multi-cibles. | Empêche `ACCESS_DENIED` lors des builds Windows, évite de bloquer le poste local pendant Colab et couvre toutes les annulations réelles. | §4.6A, §4.6B, `AC-09` |
| **Q11** | Télémétrie hôte/WSL2/GPU sans contamination des benchmarks | Zéro polling sans abonné SSE ; `WSL MemAvailable` max `5 s` sur `cpu-flint` (jamais `500 ms`) ; `nvidia-smi` uniquement pendant un job CUDA local ; suspension/ralentissement du polling haute fréquence pendant les benchmarks (`heavyRamMu`). | Évite que le coût de spawn `wsl.exe`/`nvidia-smi` (`30–80 ms`) ne bruite les paliers `1M`/`10M`. | `FR-ENV-05`, §4.4, §7.3 |
| **Q12** | Renforcement des garde-fous `0 CU` Colab (V2) | Étendre `SEC-CU-01` à `POST /api/v1/benchmarks` ; exiger `colab_enabled == true` sur `GET /colab/{doctor,status,usage}` tout en gardant `POST /colab/stop-all` toujours permis ; définir le budget `25`/`30 CU` sur le cumul `cu_delta` local (+ alerte `cu_balance < 5 CU`, `budget_override_confirmed`) ; polling `colab.sessions >= 60 s`. | Comble toute fuite réseau hors opt-in, rend le seuil budget non ambigu et prévient le rate-limiting HTTP `429`. | `FR-GPU-03`, §7.2, §7.3, `SEC-CU-01`, `AC-02`, `AC-12` |
| **Q13** | Décompression `.fibc.zst` en streaming `O(1)` RAM | Utiliser `github.com/klauspost/compress/zstd` (pur Go, zéro CGO, RFC 8878 + xxHash64) dans `cockpit/internal/fibcapi`. | Rend l'inspecteur `.fibc.zst` 100 % portable Windows/Linux/macOS sans dépendre de `zstd.exe` ni de WSL. | §4.3, `FR-CONF-04`, `ADR-C01`, `AC-10` |
| **Q14** | Formatage `sci` `O(1)` dynamique `P ∈ [1, 34]` | Implémenter `FormatSciFromWindow(bitlen, topLimbs, precision)` dans `cockpit/internal/fibcapi/sci.go` (arrondi *half-to-even*, zéro `float64`) et exposer `POST /api/v1/fibc/sci` (`< 1 ms`). | `tests/fibc` expose `TopLimbs` mais pas de formateur `sci` (confiné dans `FibGPU/internal/fibc`). | §4.1, §4.3, `FR-PLAY-06`, `FR-CONF-04`, §7.1, `AC-10` |
| **Q15** | Décodage décimal borné (`bitlen <= 65 536`) vs principe `P3` | Conserver `bitlen <= 65 536` exclusivement dans `cockpit/` avec 3 garde-fous : mode terme unique uniquement, jamais persisté dans `runs.jsonl`, tronqué à `500` chiffres en UI avec bouton déplier/copier (`F(0) = "0"`). | `8 Kio` binaire décodé en `< 2 ms` sans violer la convergence binaire des 3 modules ni gonfler `runs.jsonl`. | `P3`, `FR-PLAY-06`, §7.2 |
| **Q16** | Suites `tests/` par tier (`standard`/`high`/`extreme`) et `-short` | Aligner l'API sur les 3 vrais tiers (`standard`, `high`, `extreme`) + booléen `short` (`-short`), avec préréglage UI « Smoke rapide » (`standard` + `short`), `-count=1` obligatoire, paquets sélectionnables et téléchargement rapport sur `GET /api/v1/jobs/{id}/report`. | `tests/runner/tier.go` ne définit que ces 3 tiers ; `-count=1` évite les résultats en cache Go. | §4.4, `FR-CONF-01`, §7.1, `AC-11` |
| **Q17** | Vérificateur d'identités algébriques croisées (`FR-CONF-02`) | Exact `*big.Int` si `bitlen <= 65 536`, modulaire `O(1)` RAM (`DefaultPrimes` + `Low64`) au-delà. Pour `FibGPU > 10M`, `--export-bin` temporaire confiné dans `.cockpit-data/tmp/`, plafonné par défaut à `100M` (opt-in `1B`). | Le JSON v2 `FibGPU` ne retourne ni `Low64` ni les résidus de `DefaultPrimes` (premiers tirés par `crypto/rand`). | §4.4, `FR-CONF-02`, §7.1 |
| **Q18** | Contrats experts `FibCPU` (calibration) & `FibPolyglotte` (`bench`/`differentiel`) | Exposer `profile_max_age` et profil `"isolated"` (`cal_<job_id>.json`) ; ajouter `GET /api/v1/git/refs` ; documenter l'arrondi pair et mesure `wall`-only de `bench.ts --contre`, ainsi que `exit 3` de `differentiel.ts` (`ERR_SUITE_FAILED`). | Fidélité exacte aux sources `config.go:389`, `bench.ts:82-151`, `differentiel.ts:7-8`. | §3.5, `FR-CPU-01`, `FR-CPU-02`, `FR-POLY-02`, `FR-POLY-04`, §7.1, §7.2 |
| **Q19** | Packaging `//go:embed`, build dev vs prod et lanceurs | Déplacer `//go:embed all:dist` dans `cockpit/web/embed.go` (`//go:build embed_ui`) + `embed_stub.go` (`//go:build !embed_ui`) ; build prod `go build -tags embed_ui` ; `scripts/cockpit.ps1` strict PS 5.1+ ASCII ; `scripts/cockpit.sh` `ensure_go_toolchain`. | Go interdit `..` dans `//go:embed` (`cmd/cockpit/embed.go` ne compile pas) ; le stub permet `go test ./...` en CI sans Node. | §4.1, §4.3, `NFR-PORT-01`, `ADR-C01`, §10.1 |
| **Q20** | Complétude REST, pagination historique & reprise SSE | Ajouter 7 routes REST (`/records`, `/config`, `/downloads/ticket`, `/jobs/{id}/report`, `/fibc/files`, `/fibc/sci`, `/git/refs`), normaliser la pagination `GET /api/v1/history` (`cursor`/`limit` + filtres), et définir le tampon SSE `4 096` événements (`10 min`) avec rattrapage `job.snapshot`. | Zéro exigence `FR-*` orpheline d'endpoint et cohérence UI garantie après reconnexion SSE (tampon harmonisé à `4 096` avec `NFR-MEM-02`). | §7.1, §7.3, `AC-09` |
| **Q21** | Politique cible `stale` vs `missing` & détection fraîcheur `FibGPU` | `missing`/`unavailable` → blocage pré-vol ; `stale` → autorisée avec avertissement `TARGET_STALE`, bouton rebuild 1-clic et drapeau `binary_stale: true` persisté. Étendre le contrôle mtime aux ELF `FibGPU`. | Préserve l'agilité exploratoire sans fausser l'historique des benchmarks (`P6`). | `FR-ENV-02`, `FR-PLAY-03`, §7.2 |
| **Q22** | Stratégie de test cockpit, invariants locaux & CI sans GPU | Structurer en 5 couches incluant `cockpit/internal/invariants_test.go` (0 shell, PS 5.1, 0 CU local, 0 import `internal/` voisin) et `t.Skip` matériel ciblé en CI sans WSL2/GPU. | Verrouille automatiquement les invariants sécurité/portabilité sans casser la CI sans GPU. | §8.3, `AC-01` |
| **Q23** | Extension des critères d'acceptation (`AC-01..AC-12`) | Ajouter la colonne `Phase` (`MVP`/`V1`/`V2`), enrichir `AC-05`, `AC-06`, `AC-08` et ajouter `AC-09` (verrous/SSE/troncature), `AC-10` (`.fibc.zst`/anti-bombe/`sci`), `AC-11` (suites/isolation `FibCPU`) et `AC-12` (gouvernance Colab). | Rend chaque exigence critique de concurrence, sécurité et phase objectivement vérifiable. | §10.2 |
| **Q24** | Sécurité `uint64` en JSON (`> 2^53`) & schéma `FibcInspectResponse` | Sérialiser 100 % des `uint64` en chaînes (décimal ASCII ou `"0x..."` hex pour `low64`/`top_limbs`), formaliser `FibcInspectResponse` et `BenchmarkCampaignResult`, et marquer visuellement `compute_ms_includes_io` / `compute_ms == null`. | Les 8 nombres premiers de défi dépassent `2^62 > 2^53 - 1` et seraient corrompus en nombre JSON JS. | `FR-PLAY-06`, `FR-BENCH-03`, §7.2 |
| **Q25** | Arrêt gracieux serveur, reprise après crash & sessions Colab | Shutdown `SIGINT`/`SIGTERM` : `503` sur nouveaux jobs, annulation `5 s`/`30 s` (budget `7 s`/`35 s`), écriture `canceled`, fermeture SSE. Après crash : réconciliation des jobs non terminaux en `failed` (`ERR_SERVER_RESTARTED`), purge `tmp/`, avertissement `colab status`. | Empêche les jobs figés en `running` dans l'historique et limite le risque de VM Colab oubliée. | §4.6C, §4.7, §7.4, `NFR-REL-01` |
