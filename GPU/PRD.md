# PRD — `FibTitan` : Cinquième Moteur Universel Autonome (`F(0)..F(2T)` `<= 60 min` Local `0 CU`, Extension `F(4,4T+)` & `TitanCert v1.1`)

| Métadonnée | Valeur normative |
|---|---|
| **Titre** | Product & Engineering Requirements Document (PRD) — `FibTitan` |
| **Version & Date** | **`2.2`** (spécification de référence autonome : porte qualité bloquante de couverture de tests strictement supérieure à `90 %` `ENF-11`/`D-10` sur toutes les couches `M0`–`M3`, règle « zéro empreinte disque persistante par défaut » `D-08`, intégration complète du Cockpit `cockpit/` 5e moteur `EF-14`/`D-09` & alignement factuel Google Colab `M3` / `B_leaf_GPU` Datacenter, appuyée par campagne PoCs empiriques `[MESURÉ]`) · `2026-12-22` |
| **Statut d'exécution** | **`M0` implémenté en compilation croisée (`GOOS=linux`), acceptation bloquée** : `6/10` paquets Go passent sous Windows (`4/10` échouent sur `syscall.Statfs`, `E-03`) et WSL2 locale dispose de `go 1.22.2` hors-ligne (`go.mod` exige `go 1.24`, cible normative monorepo **`go 1.26`**, `E-13`). Noyau C++20 `engines/common/` compilé et vérifié (`g++ 13.3` + `ASan/UBSan`) ; workers natifs `M1`–`M3` non encore implémentés. Registre complet des écarts : [§9.2](#92-registre-des-écarts-code-restants-e-01-à-e-24). |
| **Décision architecturale** | [`docs/adr/0001-architecture-fibtitan.md`](docs/adr/0001-architecture-fibtitan.md) (**ADR-0001 v2.2**, amendé et aligné) |
| **Périmètre** | Jalons **`M0`–`M3`**, porte qualité bloquante de **couverture de tests strictement `> 90 %`** (`ENF-11`, `D-10` : Go `M0`, C++20 et code hôte CUDA + 100 % chemins kernels `M1`–`M2`, Cockpit Go + TypeScript/Vitest `M3`, sans artefact de profilage résiduel `D-08`), règle « **zéro empreinte disque persistante par défaut** » (`D-08` : `100 %` de l'espace disque temporaire libéré après calcul, seuls les statistiques et `TitanCert v1/v1.1 <= 4 Kio` préservés), attestation cryptographique **`TitanCert v1 / v1.1`** (**`16..32`** premiers de 63 bits stricts, racine Merkle par blocs `.fibc` & Ed25519 optionnels), checkpointing éphémère opt-in `M2` (`--checkpoint-dir` / `--resume`, auto-purgé après succès sauf `--keep-checkpoints`), et **intégration boîte noire complète dans `cockpit/` (`EF-14`, `D-09`), `tests/` et `architecture/atlas/` (`M3`)**. |
| **Module Go** | `github.com/agbruneau/Fibonacci/FibTitan` (cible normative **`go 1.26`**, `go 1.24` actuel sous `E-13` ; `0` dépendance tierce, `0` `go.sum`, `0` paquet `unsafe`, codes de sortie réalignés sur **`ARC-07`** : `4` = infra/ressource/E-S, `5` = timeout/signal) |
| **Double profil disque & Matériel** | **Station locale (`0 CU`)** : `Intel Core Ultra 9 275HX` (`24` cœurs, `SHA-NI`/`AVX2`/`BMI2`/`ADX`), `63,38 Gio` DDR5 hôte (`50,98 Gio` `RAMTotal` WSL2), `RTX 5080 Laptop 16 Go` (`sm_120`, CUDA `13.0`, plafond VRAM sûr WDDM `12,0–12,5 Gio`, `AsyncEngineCount = 1`, feuille optimale **`B_leaf_GPU = 1,50 Gio`** + GPU-Garner `VmHWM ~ 6,0 Gio`).<br>**Profil A (Station actuelle `C:`, garanti)** : `~412 Gio` utiles conservateurs (`447 Gio` libres − `35 Gio` marge, VHDX `SparseFile` + `ext4 discard` mesuré) $\implies$ `F(0)..F(1T)` `<= 60 min` garanti (`18–28 min`), `F(1,5T)..F(2T)` `<= 60 min` avec GPU-Garner + `io_uring` + `SHA-NI` (`41–56 min`), `F(2,42T)` atteignable en Mode Compact `SB2x2` (`342,3 Gio`, `> 60 min`).<br>**Profil B (Volume NVMe local étendu `>= 515 Gio` / SSD dédié `>= 1 To` `0 CU`, ou VM GPU cloud dédiée à NVMe `>= 1 To`)** : `F(3,21T)..F(4,39T)` (`593–828 Gio` pic transitoire ; `~2,3–5,5 h` local sur NVMe unique `0 CU`, `<= 60 min` sur VM GPU dédiée à NVMe `>= 5 Go/s`). Extension opt-in **`M3` Google Colab** (`A100 80 Go`, `167 Gio` RAM, `/tmp` `~166–226 Gio`) recadrée sur la niche mode `sci` / statistiques seules (`<= 4 Kio`) : `F(250B)..F(500B)` `100 %` RAM `0-spill` (`~1,1–1,7 min`), `F(1T)` conditionnel sonde `/tmp`, double certification croisée et repli sans GPU (§6.4). |
| **Politique budgétaire, disque & sécurité** | **`0 CU` local par défaut** (`SEC-CU-01`), **zéro empreinte disque persistante par défaut (`D-08` : `100 %` de l'espace temporaire libéré après calcul, `<= 4 Kio` de statistiques/attestation conservés ; `.fibc` `-o` et `--keep-checkpoints` strictement opt-in)**, **couverture de tests bloquante strictement `> 90 %` sur toutes les couches (`ENF-11`, `D-10`, purge profils `D-08`)**, exécution directe zéro shell (`SEC-EXEC-01`), autonomie boîte noire (`0` import inter-modules), hors-ligne strict, UTF-8 sans BOM + LF strict (`ENF-10`). |
| **Discipline épistémique** | **`[MESURÉ]`** : mesure réelle sur la station cible · **`[VÉRIFIÉ]`** : preuve mathématique, identité algébrique, dimensionnement exact ou inspection directe de `HEAD` · **`[DÉRIVÉ]`** : composition analytique directe de briques mesurées · **`[PROJETÉ]`** : projection complète de palier calibrée sur les débits mesurés (§3.4) · **`[ÉCART]`** : divergence entre cette spécification et le code actuel, suivie en §9.2 (`E-01..E-24`). |

---

## Table des matières

- [1. Vision Produit, Objectifs & Exigences Normatives](#1-vision-produit-objectifs--exigences-normatives)
  - [1.1 Positionnement Boîte Noire dans le Monorepo & Continuité d'Échelle](#11-positionnement-boîte-noire-dans-le-monorepo--continuité-déchelle)
  - [1.2 Exigences Fonctionnelles (`EF-01` à `EF-14`)](#12-exigences-fonctionnelles-ef-01-à-ef-14)
  - [1.3 Exigences Non-Fonctionnelles & Sécurité (`ENF-01` à `ENF-11`, `SEC-CERT-01` à `SEC-CERT-04`)](#13-exigences-non-fonctionnelles--sécurité-enf-01-à-enf-11-sec-cert-01-à-sec-cert-04)
- [2. Diagnostic Monorepo, Matériel Mesuré & Dossier de Preuves Empiriques](#2-diagnostic-monorepo-matériel-mesuré--dossier-de-preuves-empiriques)
  - [2.1 Verrous des Quatre Moteurs Existants & Arbitrage Architectural (`K1` à `K5`)](#21-verrous-des-quatre-moteurs-existants--arbitrage-architectural-k1-à-k5)
  - [2.2 Profil Matériel Mesuré & Double Profil Disque Normatif](#22-profil-matériel-mesuré--double-profil-disque-normatif)
  - [2.3 Dossier de Preuves Empiriques des PoCs (`[MESURÉ]`)](#23-dossier-de-preuves-empiriques-des-pocs-mesuré)
  - [2.4 Tableaux Dimensionnels Exacts de F(N) : de `F(0)` à `F(10T)` (`[VÉRIFIÉ]`)](#24-tableaux-dimensionnels-exacts-de-fn--de-f0-à-f10t-vérifié)
- [3. Architecture d'Aiguillage Universel (`R0` à `R3`) & Modèle de Projection Calibré](#3-architecture-daiguillage-universel-r0-à-r3--modèle-de-projection-calibré)
  - [3.1 Diagramme d'Aiguillage Paresseux & Garde-Fou Disque WSL2](#31-diagramme-daiguillage-paresseux--garde-fou-disque-wsl2)
  - [3.2 Règles Exactes de Transition, Calibration `B_leaf_GPU` & Politique RAM-Aware OOC](#32-règles-exactes-de-transition-calibration-b_leaf_gpu--politique-ram-aware-ooc)
  - [3.3 Matrice Unifiée des Plans d'Exécution (`F(10)` à `F(4,39T)`)](#33-matrice-unifiée-des-plans-dexécution-f10-à-f439t)
  - [3.4 Modèle de Projection Temporelle & Mémoire Calibré sur les PoCs](#34-modèle-de-projection-temporelle--mémoire-calibré-sur-les-pocs)
- [4. Spécifications Mathématiques & Algorithmiques (`M0`, `M1`, `M2`)](#4-spécifications-mathématiques--algorithmiques-m0-m1-m2)
  - [4.1 Triade RNS 3×64 bits en Base Directe 64 bits, Verdict `sm_120` & CRT Garner 192 bits](#41-triade-rns-364-bits-en-base-directe-64-bits-verdict-sm_120--crt-garner-192-bits)
  - [4.2 Transformée NTT `15-Smooth` Sans Permutation Bit-Reversal (`r0 = 1, 3, 5, 15`)](#42-transformée-ntt-15-smooth-sans-permutation-bit-reversal-r0--1-3-5-15)
  - [4.3 Récurrence Takahashi-GMP à 2 Carrés Purs & Pas Final Unifié de Lucas à 1 Produit](#43-récurrence-takahashi-gmp-à-2-carrés-purs--pas-final-unifié-de-lucas-à-1-produit)
  - [4.4 Algèbre Out-of-Core `M2` : Théorème de Pebbling, Matrices Incrémentales `D_k`, Mode Compact `SB2x2` & Solveur Coût Total](#44-algèbre-out-of-core-m2--théorème-de-pebbling-matrices-incrémentales-d_k-mode-compact-sb2x2--solveur-coût-total)
  - [4.5 Formateur Scientifique O(1) à 61 Niveaux, `bitlen` 128 bits Exact & Milestone DAG](#45-formateur-scientifique-o1-à-61-niveaux-bitlen-128-bits-exact--milestone-dag)
- [5. Protocole IPC JSONL `v4` & Attestation Cryptographique `TitanCert v1 / v1.1`](#5-protocole-ipc-jsonl-v4--attestation-cryptographique-titancert-v1--v11)
  - [5.1 Canal de Contrôle IPC JSONL `v4` & Séquence Commit-Then-Challenge](#51-canal-de-contrôle-ipc-jsonl-v4--séquence-commit-then-challenge)
  - [5.2 Banque Interactive Stricte (`16..32` Premiers de 63 Bits) & Primalité Déterministe](#52-banque-interactive-stricte-1632-premiers-de-63-bits--primalité-déterministe)
  - [5.3 Preuve Quantitative contre les Collisions Accidentelles](#53-preuve-quantitative-contre-les-collisions-accidentelles)
  - [5.4 Double Engagement, Re-Dérivation Go, Scellement & Extension Rétrocompatible `TitanCert v1.1` (Merkle + Ed25519)](#54-double-engagement-re-dérivation-go-scellement--extension-rétrocompatible-titancert-v11-merkle--ed25519)
  - [5.5 Schéma JSON Annoté `TitanCert v1.1` (`<= 4 Kio`) & Modèle de Menace](#55-schéma-json-annoté-titancert-v11--4-kio--modèle-de-menace)
- [6. Ingénierie Système Out-of-Core (`SlabFile`), Checkpointing `M2`, CUDA `sm_120`, Cockpit & Colab `M3`](#6-ingénierie-système-out-of-core-slabfile-checkpointing-m2-cuda-sm_120-cockpit--colab-m3)
  - [6.1 Sous-Système `SlabFile`, `io_uring`, Comportement VHDX WSL2 & Sonde `statfs("/mnt/c")`](#61-sous-système-slabfile-io_uring-comportement-vhdx-wsl2--sonde-statfsmntc)
  - [6.2 Checkpointing & Reprise sur Panne Opt-In (`--checkpoint-dir` / `--resume`, `M2`)](#62-checkpointing--reprise-sur-panne-opt-in---checkpoint-dir----resume-m2)
  - [6.3 Moteur Feuille CUDA 13.0 (`engines/cuda/`, Blackwell `sm_120`, GPU-Garner & Profil Thermique)](#63-moteur-feuille-cuda-130-enginescuda-blackwell-sm_120-gpu-garner--profil-thermique)
  - [6.4 Mise à Jour Cockpit (`cockpit/`), Extension Opt-In Google Colab (`M3`) & Amendements Monorepo](#64-mise-à-jour-cockpit-cockpit-extension-opt-in-google-colab-m3--amendements-monorepo)
- [7. Architecture Logicielle Go, Contrats CLI (`ARC-07`) & Format Binaire `"FIBC"` v1](#7-architecture-logicielle-go-contrats-cli-arc-07--format-binaire-fibc-v1)
  - [7.1 Graphe Clean Architecture Verrouillé par Bijection (`10` Paquets / `11` Arêtes / `4` Feuilles Pures)](#71-graphe-clean-architecture-verrouillé-par-bijection-10-paquets--11-arêtes--4-feuilles-pures)
  - [7.2 Spécification Exhaustive de la CLI `fibtitan` & Codes de Sortie Réalignés `ARC-07`](#72-spécification-exhaustive-de-la-cli-fibtitan--codes-de-sortie-réalignés-arc-07)
  - [7.3 Spécification Octet par Octet du Format Binaire `"FIBC"` v1](#73-spécification-octet-par-octet-du-format-binaire-fibc-v1)
- [8. État du Codebase, Plan d'Implémentation Local, Matrice de Tests & Critères d'Acceptation](#8-état-du-codebase-plan-dimplémentation-local-matrice-de-tests--critères-dacceptation)
  - [8.1 Inventaire Précis du Dépôt `FibTitan/` (Livré vs Restant à Coder)](#81-inventaire-précis-du-dépôt-fibtitan-livré-vs-restant-à-coder)
  - [8.2 Spécifications d'Implémentation Poste-par-Poste pour la Station Locale](#82-spécifications-dimplémentation-poste-par-poste-pour-la-station-locale)
  - [8.3 Vecteurs Étalons SHA-256 (`7/7`) & Matrice Complète de Tests / Portes Qualité](#83-vecteurs-étalons-sha-256-77--matrice-complète-de-tests--portes-qualité)
  - [8.4 Critères d'Acceptation Normatifs Jalon par Jalon (`M0`, `M1`, `M2`, `M3`)](#84-critères-dacceptation-normatifs-jalon-par-jalon-m0-m1-m2-m3)
- [9. Décisions Actées, Registre des Écarts, Risques, Traçabilité & Historique](#9-décisions-actées-registre-des-écarts-risques-traçabilité--historique)
  - [9.1 Décisions Produit et Architecture Actées (`D-01` à `D-10`)](#91-décisions-produit-et-architecture-actées-d-01-à-d-10)
  - [9.2 Registre des Écarts Code Restants (`E-01` à `E-24`)](#92-registre-des-écarts-code-restants-e-01-à-e-24)
  - [9.3 Registre des Risques (`R-01` à `R-08`)](#93-registre-des-risques-r-01-à-r-08)
  - [9.4 Matrice de Traçabilité & Non-Objectifs](#94-matrice-de-traçabilité--non-objectifs)
  - [9.5 Historique Concis des Révisions](#95-historique-concis-des-révisions)
- [Annexe A — Commandes Rapides de Démarrage sur le Poste Local](#annexe-a--commandes-rapides-de-démarrage-sur-le-poste-local)
  - [A.1 Validation Immédiate du Socle `M0` (WSL2 / Windows PowerShell 5.1)](#a1-validation-immédiate-du-socle-m0-wsl2--windows-powershell-51)
  - [A.2 Compilation & Validation Déterministe des Workers Natifs `M1`/`M2`](#a2-compilation--validation-déterministe-des-workers-natifs-m1m2)
  - [A.3 Campagne Locale `0 CU` selon le Double Profil Disque (Mode Défaut `D-08` `0 o` Résiduel)](#a3-campagne-locale-0-cu-selon-le-double-profil-disque-mode-défaut-d-08-0-o-résiduel)
- [Annexe B — Glossaire Condensé & Références Croisées Monorepo](#annexe-b--glossaire-condensé--références-croisées-monorepo)
  - [B.1 Glossaire Technique & Mathématique `FibTitan`](#b1-glossaire-technique--mathématique-fibtitan)
  - [B.2 Références Croisées du Monorepo `agbruneau/Fibonacci`](#b2-références-croisées-du-monorepo-agbruneaufibonacci)

---

## 1. Vision Produit, Objectifs & Exigences Normatives

### 1.1 Positionnement Boîte Noire dans le Monorepo & Continuité d'Échelle

Le monorepo `agbruneau/Fibonacci` fédère quatre moteurs spécialisés (`FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`), pilotés exclusivement en boîte noire par le Cockpit web local (`cockpit/`) et documentés dans l'Atlas (`architecture/atlas/`). **`FibTitan` constitue le cinquième moteur autonome du monorepo** ([`ADR-0001`](docs/adr/0001-architecture-fibtitan.md)). Conformément à [`AGENTS.md`](../AGENTS.md) (dont le périmètre `4` moteurs sera étendu à `5` au jalon `M3`, §6.4), `FibTitan` maintient son propre `go.mod` sans dépendance tierce, ses propres en-têtes C++20/CUDA isolés et un contrôle AST interdisant tout import vers les autres modules du dépôt ([`internal/invariants_test.go`](internal/invariants_test.go)). L'interopérabilité repose exclusivement sur trois contrats publics : la CLI `fibtitan` (codes `ARC-07`), le format binaire `"FIBC"` v1 (`24 + 8L` octets, support de la preuve vérifiable de bout en bout) et l'attestation JSON d'intégrité d'exécution `TitanCert v1 / v1.1`.

| Moteur du monorepo | Pile technologique | Isolation | Domaine d'échelle local (`50,98–63,38 Gio` RAM) | Coût défaut | Contrat de sortie & Vérification |
|---|---|---|---|---:|---|
| **`FibCPU`** | Go pur (`0 unsafe`, NTT base $2^{64}$) + opt-in C/GMP | Boîte noire | `0 .. 203,77 B` `[DÉRIVÉ]` (`100 %` RAM) | `0 CU` | Texte / `"FIBC"` v1 + SHA-256 |
| **`FibPolyglotte`** | Go, Rust, TypeScript, Python | 4 binaires | `0 .. 10 B` `[MESURÉ]` (parité `4/4`) | `0 CU` | Empreintes SHA-256 canoniques |
| **`FibGPU`** | Go + C/FLINT + CUDA NTT 2×64b | Boîte noire | `0 .. ~37,1 B` `[MESURÉ]` (`max_supported_n = 37 119 342 902`) | `0 CU` | Texte / JSON + Cassini |
| **`FibCPUGPU`** | Go `0-dep` + C++20/CUDA 3×64b `5-smooth` | Boîte noire | `0 .. 226–295 B` `[DÉRIVÉ]` (`spill-odirect`) | `0 CU` | `"FIBC"` v1 + IPC JSONL `v3` (`8` premiers) |
| **`FibTitan` *(5e moteur)*** | **Go `1.26` `0-dep` + C++20/CUDA `15-smooth` + GPU-Garner + `SlabFile` `io_uring` (`D_k` / `SB2x2`)** | **Boîte noire (AST verrouillé)** | **Profil A (`C:` `~412 Gio`)** : `F(0)..F(1T)` `<= 60 m` garanti, `F(2T)` `<= 60 m` (`io_uring`+GPU-Garner), `F(2,42T)` `SB2x2` (`> 60 m`) ; **Profil B (SSD `>= 1 To` `0 CU` / VM GPU dédiée)** : `F(3,21T)..F(4,39T+)` `[PROJETÉ]` ; **Colab `M3` (opt-in `sci`)** : `F(250B)..F(500B)` `100 %` RAM (`F(1T)` cond.) | **`0 CU`** | **Statistiques + `TitanCert v1/v1.1` (`<= 4 Kio`, `0 o` résiduel par défaut, `D-08`) + IPC `v4` (`16..32` premiers) + `"FIBC"` v1 opt-in (`-o`, preuve bout-en-bout)** |

Un seul binaire frontal (`fibtitan`) couvre sans discontinuité **18 ordres de grandeur d'indices** au niveau du format (`MaxSupportedIndex = 2,5·10^18`, `MaxBitlen = 2^61`) :

- **$\mathcal{R}_0$ microscopique (`F(0)..F(93)`, ex. `F(10) = 55`)** : registres `uint64` en processus Go (`< 50 ns` bibliothèque [`fastpath.ComputeSingle`](internal/fastpath/fastpath.go#L20-L107), `0,33–0,39 ms` en processus, `3–8 ms` CLI WSL2 `[MESURÉ]`), **zéro sonde `nvidia-smi`/`wsl.exe`**, zéro worker, zéro disque.
- **$\mathcal{R}_1$ intermédiaire (`F(94)..F(50M)`)** : récurrence Takahashi-GMP en processus Go (`5,6 ms` à `F(1M)` `[MESURÉ]`, `~1,2–1,7 s` à `F(50M)` `[PROJETÉ]` selon 2-carrés `V3` vs 3-carrés), toujours sans sonde matérielle ni worker externe.
- **$\mathcal{R}_2$ macroscopique `0-spill` (`F(50M)..F(37,12B)` à `B_leaf_GPU = 1,50 Gio`)** : worker natif C++20/CUDA exécutant une unique feuille **NTT 3×64 bits base $2^{64}$ `15-smooth`** ($r_0 \in \{1, 3, 5, 15\}$) + **CRT Garner 192 bits résident GPU** (`VmHWM ~ 6,0 Gio`, `<= 12,0 Gio` VRAM WDDM, zéro spill disque).
- **$\mathcal{R}_3$ *Out-of-Core* trans-milliard et trans-téra (`F(37,12B)..F(4,4T+)`)** : moteur hybride RAM/NVMe `K2` découplant la feuille GPU (`1,50 Gio`) du cache RAM hôte (`39 Gio` libres sous `45 Gio` WSL2) via Toom incrémental $D_k \cdot C(X)$ (`{6, 5, 4, 3, 2}` décroissants), Mode Compact `SB2x2` fusionné, `io_uring` + `O_DIRECT` + `FALLOC_FL_PUNCH_HOLE` (`4–16 Mio`) et fusion `bin == sci` (`+0,00×` surcoût disque transitoire), avec **libération intégrale (`100 %`) de l'espace disque temporaire en fin de calcul** (`0 o` de données résiduelles par défaut, `D-08`).

> [!IMPORTANT]
> **Souveraineté locale `0 CU` (`SEC-CU-01`) & Zéro empreinte disque persistante par défaut (`D-08`) :** Toutes les commandes locales (`calc`, `list`, `verify`, `plan`, `doctor`) s'exécutent à **100 % hors-ligne** et consomment **`0` Compute Unit (CU)** (extension Google Colab `M3` strictement opt-in, isolée dans `cockpit/internal/colab/`). Par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`), **100 % de l'espace disque temporaire mobilisé pendant le calcul** (`SlabFile`, `.tmp`, checkpoints éphémères après succès, extents NVMe via `PUNCH_HOLE` + `unlink` + `discard`/UNMAP WSL2) est **intégralement libéré après le calcul** (et sur erreur/timeout/signal) afin de ne préserver que les statistiques et l'attestation légère (`TitanCert v1.1 <= 4 Kio`, **`0 o` de données de calcul**). La persistance `.fibc` (`--format bin -o <path>`) et `--keep-checkpoints` sont strictement opt-in.

### 1.2 Exigences Fonctionnelles (`EF-01` à `EF-14`)

| ID | Exigence fonctionnelle | Contrat vérifiable & Module responsable |
|---|---|---|
| **`EF-01`** | **Calcul unitaire universel (`calc <N>`) & Zéro empreinte persistante (`D-08`)** | Accepter $0 \le N \le 2{,}5 \times 10^{18}$ (`MaxSupportedIndex`, séparateurs `_`, suffixes `K/M/B/G/T`, syntaxe stricte `ENG-ALL-01` [`E-21`]), calculer $F(N)$ exactement et, **par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`), libérer `100 %` de l'espace disque temporaire à la fin du calcul (et sur erreur/timeout/signal) pour ne préserver que les statistiques d'exécution et l'attestation légère `TitanCert v1/v1.1` (`<= 4 Kio`, `0 o` de données de calcul résiduelles)**. La persistance d'une trame complète `"FIBC"` v1 (`--format bin -o <path>`) demeure strictement opt-in ([`internal/cli/run.go`](internal/cli/run.go)). |
| **`EF-02`** | **Évaluation multi-cibles par DAG (`list <N1,N2,...>`)** | Construire le graphe orienté acyclique dédupliqué et trié topologiquement ([`dag.BuildPlan`](internal/dag/planner.go#L58-L168) : `SMALL`, `DOUBLE`, `DOUBLE_ADD1`, `ADD_DELTA <= 64`, `TRIPLE`), libérer les parents morts via `FreeParents` et restituer les résultats dans l'ordre exact demandé (`[ÉCART]` `E-10` : exécution du DAG en $\mathcal{R}_1$ et côté worker à achever en `M1`). |
| **`EF-03`** | **Vérification `.fibc` & cohérence `TitanCert v1 / v1.1` (`verify <path>`)** | Auto-détecter et vérifier en $O(1)$ RAM (lecture JSON bornée par `io.LimitReader`, `E-14`) soit un flux `"FIBC"` v1 (mono/multi-trames, tirage frais de **`16..32`** premiers 63b — **preuve probabiliste de bout en bout** ; plus vérification de preuve d'inclusion Merkle par bloc en $O(\log C)$ pour `v1.1`), soit une attestation `.cert.json` (`v1` ou `v1.1`, `SEC-CERT-01..03`). |
| **`EF-04`** | **Planification pré-vol déterministe (`plan <N>`)** | Exposer sans calcul lourd le régime ($\mathcal{R}_0..\mathcal{R}_3$), le moteur, la géométrie `15-smooth`, la chaîne Toom/`SB2x2`, le mode RAM-Aware (`FULL_RAM`/`HALF_RAM`), les pics RAM/NVMe et le profil disque applicable, strictement aligné sur `calc` (`E-11`). |
| **`EF-05`** | **Autodiagnostic matériel sans shell (`doctor`)** | Auditer OS, cœurs logiques, `RAMAvail`/`RAMTotal`, FS et espace libre physique réel (`statfs("/mnt/c")` sous WSL2, `E-04`), présence `fibtitan-cpu`/`fibtitan-cuda`, GPU NVIDIA et `"local_cu_cost": 0`. |
| **`EF-06`** | **Aiguillage à 4 régimes & sonde paresseuse** | Zéro appel `sysinfo.Probe` lorsque `--engine inproc` ou (`--engine auto`, `max(Targets) <= 50_000_000`, `--leaf-limbs == 0`), de façon identique entre `calc`/`list` et `plan` (`E-11`). |
| **`EF-07`** | **Notation scientifique $O(1)$ à 61 niveaux** | Formater tout $F(N)$ ($\text{bitlen} \le 2^{61}$) avec `-p / --precision` $P \in [1, 34]$ (défaut `7`), arrondi IEEE 754 *half-to-even*, `0` `float64`/`double`, depuis au plus `8` limbes hauts (`512` bits) et table dirigée `768` bits à `61` niveaux ([`internal/fibc/sci61.go`](internal/fibc/sci61.go)). |
| **`EF-08`** | **Codec binaire canonique `"FIBC"` v1 *(persistance opt-in)*** | Lire/écrire des trames little-endian `24 + 8L` octets (`Magic = "FIBC"`, `Version = 1`, `bitlen == 0 <=> N == 0`, bit de poids fort exact) avec publication atomique exclusive (`os.Rename`) uniquement sur demande opt-in (`--format bin -o <path>`) ; par défaut (`--format sci`), aucun `.fibc` n'est conservé (`D-08`). |
| **`EF-09`** | **Protocole Commit-Then-Challenge IPC `v4`** | Engagement pré-défi (`fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `parent_cassini_ok`, `step_mod_ok`, et optionnellement `merkle_root_sha256`) avant tirage CSPRNG de **`16..32`** premiers de 63 bits (`16` par défaut ; plancher résiduel `8` retiré sous `E-08`). |
| **`EF-10`** | **Algèbre Out-of-Core `M2` (`D_k` incrémental, `SB2x2`, `io_uring`, `PUNCH_HOLE`)** | Découper tout produit $> B_{\text{leaf}}$ via Toom incrémental $D_k \cdot C(X)$ (`{6, 5, 4, 3, 2}` décroissants, accumulateur complément à deux, `ram_leaf`) et Mode Compact `SB2x2`, avec fusion `bin == sci` (`+0,00×` surcoût disque), `io_uring` + `O_DIRECT` + `PUNCH_HOLE` regroupé (`4–16 Mio`), `SHA-NI` et libération intégrale (`PUNCH_HOLE` + `unlink` + `discard`/UNMAP) laissant `0 o` résiduel dans `--spill-dir` (§4.4, §6.1, `D-08`). |
| **`EF-11`** | **Garde-fou pré-vol FS & espace physique *fail-closed*** | Rejeter immédiatement (`ErrSpillFilesystemRejected` / `ErrInsufficientDiskBudget`, code **`4` `ARC-07`**) tout `--spill-dir` sur `FAT32`/`vfat`/`msdos` ou Google Drive (`G:\`, `/mnt/g`, `fuse.drivefs`), et échouer *fail-closed* si l'espace libre physique réel (`statfs("/mnt/c")` sous WSL2 VHDX, `E-04`) est inconnu ou `< PeakDisk + 35 Gio`. |
| **`EF-12`** | **Parité fonctionnelle CPU / CUDA par crochet de feuille** | Partager le même arbre C++20 (`engines/common/`) entre `fibtitan-cpu` et `fibtitan-cuda`, le GPU s'injectant au niveau feuille via `LeafMulHook` pour des sorties bit-à-bit identiques. |
| **`EF-13`** | **Checkpointing & Reprise sur Panne Opt-In auto-purgé (`M2`)** | Sauvegarder de manière atomique (`--checkpoint-dir`, `--checkpoint-policy auto\|half\|quarter\|all`) et reprendre (`--resume`) un calcul $\mathcal{R}_3$ aux frontières de doublement (`m = floor(N/2)` ou `floor(N/4)`), validé *fail-closed* en $O(1)$ RAM (SHA-256 + Cassini + mod $M_1, M_2$), puis **purger automatiquement (`unlink`) l'intégralité des trames de checkpoint dès la réussite complète du calcul** afin de respecter `D-08` (`0 o` résiduel, sauf drapeau opt-in explicite `--keep-checkpoints`, §6.2). |
| **`EF-14`** | **Support complet du 5e moteur dans le Cockpit Web (`cockpit/`, `M3`)** | Enregistrer et piloter `FibTitan` en boîte noire CLI `--json` (`0` import interne, `TestNoNeighborInternalImports`) dans `cockpit/` (backend Go `cockpit/internal/{config,discovery,adapters/fibtitan,adapters/exitnorm.go,api,fibcapi,preflight,scheduler,store,colab}` + frontend React/TS `cockpit/web/src/` conforme `AGENTS.md` : `@layer`, `0` prop `style`, WCAG AA/AAA, hors-ligne strict) : exposition `doctor`, `plan` (régimes $\mathcal{R}_0..\mathcal{R}_3$ et profils A/B), exécution défaut `D-08` (statistiques & `TitanCert v1.1 <= 4 Kio`, `0 o` résiduel, confinement serveur `SEC-FS-01`, `.fibc` opt-in), `verify` (`SEC-CERT-01`), DTOs REST `json:"...,string"` pour tous `uint64 > 2^53 - 1` (`E-18`/`CKP-FE-06`), et pilote Colab opt-in isolé dans `cockpit/internal/colab/fibtitan.go` (§6.4, `D-09`). |

### 1.3 Exigences Non-Fonctionnelles & Sécurité (`ENF-01` à `ENF-11`, `SEC-CERT-01` à `SEC-CERT-04`)

| ID | Catégorie | Cible quantitative & Invariant vérifié |
|---|---|---|
| **`ENF-01`** | **Exactitude déterministe & détection de fautes** | `0` flottant matériel dans les limbes, `sci61` et `bitlen` 128 bits (`SEC-CERT-02`). Faute accidentelle non détectée d'un worker honnête bornée par $P_{\text{miss}}(10\text{T}, 16) \le 2{,}5 \times 10^{-96} \ll 2^{-256}$ (tenue jusqu'à `~160 T` à `k = 16`, `~37 P` à `k = 32`, §5.3). |
| **`ENF-02`** | **Budget temporel réaliste (Double Profil)** | Sur station locale (`RTX 5080`, `B_leaf_GPU = 1,50 Gio` + GPU-Garner, 2-carrés `V3`, `SHA-NI`, `0 CU`) `[PROJETÉ]` (§3.3–3.4) : **`<= 60 min` garanti** pour `F(0)..F(1T)` (`18–28 min` @ `3–5 Go/s`) ; **`<= 60 min` conditionné à `io_uring` `3,5–5,0 Go/s` + GPU-Garner** pour `F(1,5T)` (`41–42 min`) et `F(2T)` (`55–56 min`, `sci` et `.fibc`). `F(2,42T)` (`~88–137 min`) et `F(3,21T)..F(4,39T)` (`~2,3–5,5 h` sur SSD `>= 1 To` local `0 CU`) dépassent `60 min` en NVMe unique local ; `F(4T)..F(4,39T) <= 60 min` relève d'une **VM GPU cloud dédiée à NVMe `>= 1 To` (`>= 5 Go/s`)** et non du `/tmp` Colab standard (`~166–226 Gio`). L'extension `M3` Colab (`A100 80 Go`) accélère la niche `100 %` RAM `0-spill` `F(250B)..F(500B)` (`~1,1–1,7 min`, mode `sci <= 4 Kio`) et conditionnellement `F(1T)` (§6.4). |
| **`ENF-03`** | **Budget disque dynamique (`libre réel − 35 Gio`)** | Pic physique transitoire validé *fail-closed* contre `physFree − 35 Gio` (**Profil A Station `C:` : `~412 Gio` utiles conservateurs** ; **Profil B Étendu : `>= 515 Gio` / SSD `>= 1 To`**). Plancher théorique incompressible $\kappa_{\text{disk}} \ge 1{,}500\times S(N)$ (`[VÉRIFIÉ]`, §4.4) ; cible `M2` : **`2,00–2,33× S(N)`** en Nominal (`M2-A`) et **`1,75–1,83× S(N)`** en Mode Compact `SB2x2` (`M2-C`), avec **`bin == sci`** (`+0,00×`) et **`0 o` résiduel post-calcul** par défaut (`D-08`). |
| **`ENF-04`** | **Budget RAM (`<= 45 Gio` WSL2) & VRAM WDDM (`<= 12,0–12,5 Gio`)** | Sous WSL2 (`50,98 Gio` `RAMTotal`, `15,92 Gio` GDDR7), **`B_leaf_GPU = 3 · 2^26` (`1,50 Gio`, $M = 3 \cdot 2^{27} = 3,00\text{ Gio}$ VRAM)** + **GPU-Garner** maintient la VRAM `<= 12,00 Gio` (100 % GDDR7 natif, zéro dégradation WDDM) et `VmHWM ~ 6,0 Gio`, laissant `39,0 Gio` pour le cache Toom (`RAM_tot <= 45,0 Gio`, marge OS `>= 6 Gio`). Garde pré-vol `PeakRAMBytes <= RAMAvail` obligatoire, y compris pour `--engine inproc` (`E-05`, `E-06`). |
| **`ENF-05`** | **Latence microscopique ($\mathcal{R}_0$)** | `F(0)..F(93)` en **`< 1 ms` en processus Go** (`0,33–0,39 ms` `[MESURÉ]`) et **`< 10 ms` CLI complet sous WSL2** (`3–8 ms` `[MESURÉ]`), avec `0` appel `nvidia-smi`/`wsl.exe`. |
| **`ENF-06`** | **Hors-ligne strict & Zéro dépendance** | Zéro requête réseau, zéro dépendance Go externe (`0` `require`, `0` `go.sum`), zéro dépendance C++20 externe (même `io_uring` utilise le syscall brut `SYS_io_uring_setup`, sans `liburing`). |
| **`ENF-07`** | **Sécurité d'exécution (`SEC-EXEC-01`)** | Interdiction AST de tout shell (`sh`, `bash`, `cmd.exe`, `powershell.exe`, `pwsh`) et de tout binaire hors liste blanche (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`) dans `os/exec` (y compris `cmd.Path`, imports renommés, `exec.Cmd{}`, `*ast.BinaryExpr`), `os.StartProcess` et `syscall.Exec` (`E-07`, `E-20`) ; `0` paquet `unsafe`. |
| **`ENF-08`** | **Souveraineté budgétaire (`SEC-CU-01`) & Codes `ARC-07`** | **`0 CU` local immuable** (`local_cu_cost = 0`) ; bannissement AST de `--target hybrid` hors `cockpit/internal/colab/`. Codes de sortie alignés sur `ARC-07` (`0`, `2`, `3`, **`4` = infra/ressource/E-S**, **`5` = timeout/signal**, `E-17a`). |
| **`ENF-09`** | **Atomicité, Propreté transactionnelle & Zéro empreinte disque persistante (`D-08`)** | Par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`), **`100 %` de l'espace disque temporaire mobilisé pendant le calcul** (`SlabFile`, fichiers `.tmp`/`.fibc.tmp`, trames `--checkpoint-dir` après succès, extents NVMe via `FALLOC_FL_PUNCH_HOLE` + `unlink` + restitution `discard`/SCSI UNMAP sous WSL2 `SparseFile`) est **intégralement libéré à la sortie** (succès, erreur, `--timeout` ou `SIGINT`/`SIGTERM`) : **`0 o` résiduel dans `--spill-dir`**, **`0 o` résiduel dans `--checkpoint-dir` après succès** (sauf `--keep-checkpoints`) et **empreinte disque résiduelle nette `<= 4 Kio`** (statistiques & `TitanCert v1.1` seules, `0 o` de données de calcul). Zéro fichier `.fibc`, `.cert.json` ou `checkpoint.json` partiel au chemin final ; tampon `cmd.Stderr` borné `<= 64 Kio` (`E-19`). |
| **`ENF-10`** | **Hygiène d'encodage, Zéro contournement & Portes `AuditCriteria.md`** | **UTF-8 sans BOM**, **LF strict** (`\n`, zéro `\r`), scripts `.ps1` **ASCII 7 bits pur** conformes PS 5.1 (`HYG-02`), zéro directive de contournement de linter ou d'analyseur (y compris `#pragma` d'ignorance de diagnostic), zéro exclusion artificielle de fichiers métier du calcul de couverture ni tests sans assertions comportementales réelles, zéro lien Markdown brisé (`PRE-16`), parité d'invariants et tests négatifs (`E-20`). |
| **`ENF-11`** | **Couverture de tests bloquante strictement `> 90 %` (`D-10`)** | Seuil bloquant strict **`> 90,0 %`** (toute couverture **`<= 90,0 %`** fait échouer la porte qualité ; remplace et renforce partout le seuil historique `>= 90 %` d'`AuditCriteria.md`) appliqué sur chaque couche sans exclusion artificielle (`ENF-10`) et sans artefact de couverture résiduel sur disque (`coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`, `cockpit/web/coverage/` purgés, ou `--coverage.reporter=text` + ajout à `cockpit/.gitignore` en `M3`, `D-08`) :<br>• **Go (`M0` — `FibTitan/internal/...` et `cmd/fibtitan`)** : couverture de statements **`> 90 %`** au global et **`>= 95 %`** sur les paquets critiques `internal/fibc` et `internal/oracle`, mesurée via `go test -race -shuffle=on -covermode=atomic -coverprofile <fichier>` (forme séparée par espace sans `=` en PS 5.1, `HYG-02`) et appliquée de manière bloquante dans `./scripts/check.sh` (`trap EXIT`) et `.\scripts\check.ps1` (`try-finally`, renforcement explicite de `E-14` et `E-20`).<br>• **C++20 natif (`M1`–`M2` — `engines/common/` et `engines/cpu/`)** : couverture de lignes **`> 90 %`** mesurée par `g++ --coverage` (`gcov` / `gcovr` ou `llvm-cov`, cible `coverage` dans `engines/cpu/Makefile` en §8.2 invoquée par `check.sh`), couvrant les branches RNS/Garner, NTT `15-smooth`, 2-carrés `V3`, `Toom-2..6` $D_k$, `SB2x2`, `SlabFile`/`PUNCH_HOLE`, `SHA-NI`/scalaire, `sci61`, checkpointing et IPC JSONL `v4` (`.gcda`/`.gcno`/`.gcov` purgés après rapport, `D-08`).<br>• **CUDA (`M1`–`M2` — `engines/cuda/`)** : couverture de lignes **`> 90 %`** sur le code hôte C++ (`CudaLeafEngine`, pool `cudaHostAlloc`, orchestration 3-streams, boucle `main.cu`) via la cible `coverage-host` (`make -C engines/cuda coverage-host`, `gcov`/`llvm-cov`, profils purgés `D-08`) *(les kernels device `.cu` n'étant pas instrumentés par `gcov`)*, complétée par **100 % des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1, 3, 5, 15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner) validés sous `compute-sanitizer`.<br>• **Intégration Cockpit & Monorepo (`M3` — `cockpit/` et `tests/`)** : couverture **`> 90 %`** via `go test -coverprofile <fichier>` sur tous les nouveaux paquets/fichiers Go ajoutés au Cockpit (`cockpit/internal/adapters/fibtitan/`, `cockpit/internal/colab/fibtitan.go`, extensions `exitnorm`/`config`/`api`) et couverture **`> 90 %`** via `vitest --coverage` sur les fichiers TypeScript/React ajoutés/modifiés (`FibTitanExpertView.tsx`, validateurs, clients API ; purge de `cockpit/web/coverage/` ou `--coverage.reporter=text` + `cockpit/.gitignore`, `D-08`), en complément des tests E2E Playwright. |
| **`SEC-CERT-01`** | **Portée honnête de `TitanCert`** | Présenter `TitanCert v1 / v1.1` comme *attestation cryptographique d'intégrité d'exécution* (fautes accidentelles d'un worker honnête) ; `verify` sur `.cert.json` affiche un statut de cohérence (jamais `VERIFIED` sans réserve) et rappelle que seul `.fibc` constitue une preuve de bout en bout (§5.5, `E-01`). |
| **`SEC-CERT-02`** | **Contrôles algébriques exacts (`bitlen` 128 bits)** | `verify` contrôle `c.N <= MaxSupportedIndex`, `bitlen == bitlen(F(N))` par formule exacte en **virgule fixe 128 bits (`bits.Mul64`, `0` `float64`, marge `30,79×` / `4,94` bits `[VÉRIFIÉ]`, §4.5)**, `low_limbs == F(N) mod 2^(64·w)`, `top_limbs` dans Binet, et n'inscrit pas `ParentCassiniOK`/`StepModOK` en dur sur `.fibc` (`E-01`). |
| **`SEC-CERT-03`** | **Authenticité optionnelle Ed25519 & Merkle `.fibc` (`v1.1`)** | Extension rétrocompatible `TitanCert v1.1` : racine Merkle RFC 6962 par blocs sur `.fibc` (défaut `16 Mio`) et signature optionnelle Ed25519 (`crypto/ed25519`, `0` dép., clé locale hors dépôt ou éphémère de session en `M3`, §5.4). |
| **`SEC-CERT-04`** | **Preuve sans le fichier `.fibc` (Non-objectif)** | Une preuve d'exactitude succincte opposable à un tiers sans transmettre le `.fibc` ni recalculer indépendamment est hors portée v1/v1.1 (§9.4). |

---

## 2. Diagnostic Monorepo, Matériel Mesuré & Dossier de Preuves Empiriques

### 2.1 Verrous des Quatre Moteurs Existants & Arbitrage Architectural (`K1` à `K5`)

L'analyse du monorepo isole cinq verrous physiques et algébriques indépendants que `FibTitan` résout de concert :

1. **Verrou `V0` — Sonde et démarrage worker à petite échelle** : `FibCPUGPU` mesure `320,8 ms` (WSL2 wall) et jusqu'à `3,59 s` (Windows à froid) sur `F(1M)` CUDA `[MESURÉ]` ([`FibCPUGPU/README.md`](../FibCPUGPU/README.md)) à cause de l'invocation systématique de la sonde GPU/WSL2 et du worker natif.
2. **Verrou `V1` — Mur VRAM WDDM (`12,0–12,5 Gio`) & PCIe half-duplex (`AsyncEngineCount = 1`)** : `FibGPU` plafonne à `~37,1 B` `[MESURÉ]` (`max_supported_n = 37 119 342 902`, `exit 4` dès `50B`) et `FibCPUGPU` bascule sur Bailey hors-VRAM dès `> 12 Gio` (`432,90 s` à `100B` sous garde réduite `[MESURÉ]`, [`j2-cuda-100b.md`](../FibCPUGPU/docs/audits/j2-cuda-100b.md)). Sur `RTX 5080 Laptop` WDDM, un seul moteur DMA sérialise H2D et D2H à `28,6 Go/s` agrégés `[MESURÉ]` ; recalibrer la feuille à `B_leaf_GPU = 1,50 Gio` + GPU-Garner maintient les `4` tampons en `12,00 Gio` VRAM natifs et divise `VmHWM` par `5` (§2.3).
3. **Verrou `V2` — Mur RAM physique (`50,98–63,38 Gio`) entre `156 B` et `295 B`** : `FibCPU` plafonne analytiquement à `156,83 B` (WSL2) / `203,77 B` (Windows) `[DÉRIVÉ]` et `FibCPUGPU` à `226,09 B` (`~295 B` avec swap WSL2) `[DÉRIVÉ]`. À `1T`, un seul opérande $F(1\text{T})$ pèse `80,82 Gio` (`158 %` de la RAM WSL2).
4. **Verrou `V3` — Plancher de pebbling NVMe (`>= 1,500× S(N)`) & budget dynamique `C:` (`~412 Gio`)** : le théorème de pebbling (§4.4) prouve qu'aucune multiplication sans recalcul conservant le résultat sur disque jusqu'au défi ne peut descendre sous `1,500× S(N)`. Le code `M0` actuel (`toom_ooc.hpp`) culmine à `3,00–4,25×` (`sci`) / `5,25×` (`bin`) et `98,6×` d'E/S dès `[4,4]` `[MESURÉ]` (`E-15`, `E-16`) ; l'architecture `M2` (`D_k` incrémental RAM-Aware + Mode Compact `SB2x2` + `io_uring` + fusion `bin == sci`) abaisse le pic à `1,75–2,33×` (`sci == bin`).
5. **Verrou `V4` — Mur mathématique `5 · 2^32` (`~1,9797 T`) & table `sci` `40` niveaux (`5,26 T`)** : `FibCPU` et `FibCPUGPU` plafonnent algébriquement à $M \le 5 \cdot 2^{32}$ (`160 Gio`, `1 979 698 297 865` `[VÉRIFIÉ]`), et la table `pow10Table2J` de `FibCPUGPU` déborde au-delà de `5,26 T` `[VÉRIFIÉ]`. `FibTitan` porte la NTT à `15 · 2^32` (`~5,9391 T` par feuille théorique) et la table `sci61` à `61` niveaux (`MaxBitlen = 2^61`, `2,5·10^18`).

| Moteur / Sous-système | Plafond algébrique ($N_{\max,\text{alg}}$) | Contrainte limitante | Plafond matériel sur station réf. | Latence petit indice |
|---|---:|---|---:|---|
| **`FibPolyglotte`** (4 langages) | `10 B` | `MAX_TERM = 10B` | `10 B` `[MESURÉ]` | `F(10)` : `6,0–41,2 ms` `[MESURÉ]` |
| **`FibGPU`** (`cuda-ntt` 2×64b) | `~222,72 B` | CRT `uint128` 2×64b + 2 tampons VRAM | `~37,1 B` `[MESURÉ]` | `F(1M)` : `129,5 ms` CPU / `360,8 ms` CUDA `[MESURÉ]` |
| **`FibCPU`** (`gmp` / `fast` Go $2^{64}$) | `~197,97 B` / `~1,9797 T` | `int32 _mp_size` / `next5Smooth` `5·2^32` | `156,83 B` (WSL2) / `203,77 B` (Win) `[DÉRIVÉ]` | `F(10)` : `~6 ms` `[DÉRIVÉ]` |
| **`FibCPUGPU`** (`cpu` / `cuda` `5-smooth`) | `~395,94 B` / `~1,9797 T` | `M <= 2^32` / `5·2^32` ; `sci` `40` niv. (`5,26 T`) | `226,09 B` (`~295 B` swap) `[DÉRIVÉ]` | `F(1M)` CUDA : `320,8 ms` WSL2 / `3,59 s` Win `[MESURÉ]` |
| **`FibTitan` ($\mathcal{R}_2$ direct `15-smooth`)** | **`~5,9391 T`** | Feuille unique $15 \cdot 2^{32}$ + Lucas 1-produit | **`37,12 B`** à `B_leaf_GPU = 1,50 Gio` (`VmHWM ~ 6 Gio`) `[VÉRIFIÉ]` | **`F(10)` : `0,33–0,39 ms` inproc / `3–8 ms` CLI `[MESURÉ]`** |
| **`FibTitan` ($\mathcal{R}_0 \to \mathcal{R}_3$, `M2`)** | **`2,5 · 10^18`** | `MaxBitlen = 2^61` (`"FIBC"` v1 & `sci61`) | **Profil A (`C:` `412 Gio`)** : `2T` `<= 60 m`, `2,42T` `SB2x2` ; **Profil B (`>= 1 To`)** : `4,39T+` `[PROJETÉ]` | **`F(10)` : `< 1 ms` inproc / `< 10 ms` CLI** |

#### Arbitrage architectural entre les 5 familles candidates (`K1` à `K5`)

| Candidat | Principe algorithmique | Pic disque transitoire $\kappa_{\text{disk}}$ (`sci == bin` en `K2`) | Verdict à `F(2T)` (`161,64 Gio`) `[PROJETÉ]` | Décision `ADR-0001 v2.2` |
|---|---|---:|---|---|
| **`K1` — Bailey 4-Step Global OOC** | Unique NTT géante transposée par dalles sur SSD | `5,25× S(N)` (RNS 1p : `4,045×` `[MESURÉ]`) | Échec `C:` (`654–849 Gio > 412 Gio`) | **Écarté** ; seule l'extension `15-smooth` est retenue |
| **`K2` — Tuilage Toom Incrémental `D_k` / `SB2x2` × Feuilles `Zero-Spill`** | `{6,5,4,3,2}` décroissants + `SB2x2` compact + cache RAM `39 Gio` + feuilles `1,50 Gio` GPU-Garner + `io_uring` + `PUNCH_HOLE` (`0 o` résiduel `D-08`) | **`2,00–2,33×`** Nominal (`M2-A`) / **`1,75–1,83×`** Compact `SB2x2` (`M2-C`) `[MESURÉ]` | **Succès `C:` (`350,2 Gio` / `282,9 Gio` `SB2x2`)** ; **`55–56 min`** @ `5 Go/s` (`86–88 min` @ `3 Go/s`) | **Retenu comme cœur $\mathcal{R}_3$ (`M2`)** |
| **`K3` — Anneau Externe de Fermat OOC** | FFT négacyclique grossière sur tuiles NVMe | `>= 3,00–4,00×` asym. (`2×` bourrage) `[VÉRIFIÉ]` | Échec `C:` (`>= 485 Gio > 412 Gio`) | **Écarté** sous `12 T+` |
| **`K4` — Secours CPU 24 Cœurs OOC** | Même arbre `K2` avec feuilles `15-smooth` sur 24 threads DDR5 (après `E-23`) | Identique à `K2` (`1,75–2,33×`) | `~90–140 min` (`> 60 min`, `0` GPU requis) | **Retenu comme worker CPU autonome (`fibtitan-cpu`)** |
| **`K5` — Opt-In Google Colab `A100 80 Go`** | Feuilles GPU-Garner `8,00 Gio` (`10,00 Gio` `G4` si dispo) + `167 Gio` RAM + mode `sci` / statistiques & `TitanCert v1.1` (`<= 4 Kio`, `0` `.fibc` WAN) | `0 o` (`100 %` RAM `<= 500B`) ; `/tmp` `overlay` `~166–226 Gio` (zéro `GDrive`) | **Bloqué sur `/tmp` Colab standard** (`>= 242,5 Gio` pebbling `> 225,7 Gio`, `exit 4`) ; niche **`F(250B)..F(500B)` (`~1,1–1,7 m`, `0,24–0,37 CU`, `0` spill)**, `F(1T)` cond. sonde `/tmp` | **Retenu en extension opt-in ciblée (`M3`, `0 CU` défaut, sonde `/tmp` `< 0,15 CU`)** |

### 2.2 Profil Matériel Mesuré & Double Profil Disque Normatif

Toutes les calibrations de cette spécification reposent sur des mesures directes sur la station cible :

| Sous-système | Composant & Environnement mesurés | Caractéristiques physiques mesurées `[MESURÉ]` | Paramètre normatif `FibTitan` |
|---|---|---|---|
| **Système & Noyau** | Windows 11 Pro 64 bits + **WSL2 Ubuntu 24.04 LTS**, noyau `6.18.58.1-microsoft-standard-WSL2` | `ext4 rw,relatime,discard` (`discard_granularity = 1 Mio`, `discard_max = 4 Gio`), `io_uring_disabled = 0`, `ext4.vhdx` avec `SparseFile` actif ; `apt` fournit `go 1.22.2` (`E-13`) | `io_uring` syscall brut (`0` dép. `liburing`), `PUNCH_HOLE` regroupé par `4–16 Mio`, toolchain **`go 1.26`** requise |
| **CPU** | **Intel Core Ultra 9 275HX** (`24` cœurs / `24` threads) | `AVX2`, `FMA`, `BMI2`, `ADX`, **`SHA-NI`** ; `garner_192.hpp` 24T = **`24,6–30,1 Go/s`** (borné calcul 128b, pas `89,42 Go/s` DDR5) ; `Sha256` scalaire = `405,2 MiB/s` (`0,42 Go/s`, `E-24`) | `ThreadPool` 24T (`E-23` à corriger), voie **`SHA-NI`** (`~2,0–2,5 Go/s`), CRT déporté sur GPU en `M1`/`M2` |
| **RAM** | **`63,38 Gio` DDR5** hôte (`50,98 Gio` `RAMTotal` / `50,02 Gio` `RAMAvail` WSL2) | Bande passante DDR5 `89,42 Go/s` (`FibCPUGPU`) | Budget processus **`RAM_tot <= 45,0 Gio`** (marge OS `>= 6 Gio`) : `6,0 Gio` `VmHWM` GPU-Garner + **`39,0 Gio`** cache Toom |
| **GPU** | **NVIDIA GeForce RTX 5080 Laptop** (`15,920 Gio` GDDR7, `sm_120`, driver `595.79`, CUDA `13.0` `V13.0.88`) | `60` SMs (`7 680` FP32), `L2 = 48 Mio`, GDDR7 `714–765 Go/s` (`896,1` théo.), `cudaMemGetInfo` libre `14,692 Gio`, **`AsyncEngineCount = 1`** (PCIe half-duplex **`28,4–28,7 Go/s`**), `FP64 = 0,542 TFLOPS` (`1:65,7`), `0,0 %` bridage thermique sur `55,3 s` (`70–71 °C`, `158 W`) | **Plafond VRAM sûr WDDM `12,0–12,5 Gio`**, feuille optimale **`B_leaf_GPU = 3 · 2^26` (`1,50 Gio`, $M = 3 \cdot 2^{27} = 3,00\text{ Gio}$ VRAM)** + **GPU-Garner (`57,3 ms`)** + pool `cudaHostAlloc` persistant |
| **Stockage NVMe** | **SSD NVMe M.2 SK hynix `1 To`** (`C:`) | `447,0–447,9 Gio` libres avant trim (`480,5 Gio` après UNMAP VHDX) ; `io_uring + O_DIRECT + fallocate` (`2 Mio`, `QD=16`) = **`3,42 Go/s` W / `5,15–5,95 Go/s` R / `5,17 Go/s` R+W** ; bufferisé `RW_2T = 2,29–2,77 Go/s` | **Double profil disque normatif (`D-01`/`D-05`)** + garde *fail-closed* `physFree = min(statfs(spillDir), statfs("/mnt/c"))` (`E-04`), calibration prudente `3,0 Go/s` soutenu / `5,0 Go/s` crête `io_uring` |

#### Double Profil Disque Normatif (Source Unique de Vérité, `D-01` & `D-05`)

| Profil normatif | Enveloppe physique (`libre − 35 Gio` marge) | Contrat de paliers & Temps mur (`0 CU` local) `[PROJETÉ]` |
|---|---|---|
| **Profil A — Station actuelle `C:` *(contrat garanti)*** | **`~412 Gio` utiles conservateurs** (`447 Gio` libres mesurés sur `C:` − `35 Gio` ; VHDX WSL2 `SparseFile` + `ext4 discard` prouvé) | - **`F(0)..F(1T)`** (`161,6 Gio` pic transitoire, `sci == bin`) : **`<= 60 min` garanti** (`18–28 min` @ `3–5 Go/s`).<br>- **`F(1,5T)..F(2T)`** (`262,7–350,2 Gio`, `sci == bin`) : **`<= 60 min` conditionné** à GPU-Garner + `io_uring` (`41–56 min` @ `5 Go/s`, `64–88 min` @ `3 Go/s`).<br>- **`F(2,42T)`** (`342,3 Gio`, Mode Compact `SB2x2+[6,6]`) : **atteignable sur `C:`**, `> 60 min` local (`88–137 min`).<br>- **Post-calcul défaut (`D-08`)** : `100 %` libéré (`0 o` résiduel, seuls statistiques & `TitanCert <= 4 Kio` conservés). |
| **Profil B — Volume NVMe étendu *(local `0 CU` ou VM GPU cloud dédiée)*** | **`>= 515 Gio` libres** (et **SSD NVMe local dédié `>= 1 To`** pour `3,21T..4,39T` : `640–865 Gio` requis avec marge `35 Gio`, `0 CU`) ou **VM GPU cloud dédiée à Local SSD NVMe `>= 1–2 To`** *(hors `/tmp` Colab standard)* | - **`F(3,21T)`** (`605,3 Gio` pic `[6,5,3]`) : `~140–221 min` local (`0 CU`).<br>- **`F(4T)`** (`592,7 Gio` `SB2x2` / `754,3 Gio` nominal) : `~184–293 min` local (`0 CU`, solveur coût total `[6,5,4]`/`[6,5,2]`), **`<= 60 min` uniquement sur VM GPU cloud dédiée à NVMe `>= 1 To` (`>= 5 Go/s`)** *(bloqué sur `/tmp` Colab standard `~166–226 Gio` face au plancher pebbling `484,9 Gio`)*.<br>- **`F(4,39T)`** (`827,9 Gio` `[6,5,4]`) : `~203–322 min` local (`0 CU`), **`<= 60 min` sur VM GPU dédiée à NVMe `>= 1 To`** (`0 o` résiduel post-calcul par défaut, `D-08`). |

### 2.3 Dossier de Preuves Empiriques des PoCs (`[MESURÉ]`)

Trois campagnes PoC exécutées en lecture seule sur la station cible (`g++ 13.3 -std=c++20 -O3` + `ASan/UBSan`, `nvcc V13.0.88 -arch=sm_120`, Go `1.27.5` / WSL2 noyau `6.18.58`) fondent l'intégralité des choix architecturaux de cette spécification v2.2 :

#### 1. PoC Algèbre & Out-of-Core (`g++ 13.3`, `Core Ultra 9 275HX` 24T, `ext4` WSL2)
- **Matrices $D_k \cdot C(X)$ (`[VÉRIFIÉ]`)** : `25/25` coefficients de `Toom-3` ($D_3 = 6$) et `49/49` de `Toom-4` ($D_4 = 360$) exacts par inversion de Vandermonde et test bit-à-bit `ASan/UBSan` ; extension vérifiée à `Toom-5` ($D_5 = 12\,600$, `9` pts) et `Toom-6` ($D_6 = 1\,008\,000$, `11` pts) en accumulateur unique complément à deux (`N_acc = 2kB + 1`, `35` bits de marge dans `__int128`).
- **Récurrence 2-carrés Takahashi-GMP (`V3`) vs 3-carrés (`V1`) (`[MESURÉ]`, 24T CPU, parité `7/7` + `F(1M)` SHA-256)** : `F(10M)` `282,64 -> 206,95 ms`, **`F(50M)` `1 598,77 -> 1 214,23 ms` (`-24,1 %`)**, **`F(50M+1)` `1 574,67 -> 1 192,61 ms` (`-24,3 %`)**, coupant `-33,3 %` de feuilles et de trafic NVMe intérieurs ; mode Spectral $\mathcal{R}_2$ (`1 216,69 ms`, `2×` RAM) rendu obsolète.
- **Pic disque $\kappa_{\text{disk}}$ et trafic NVMe réels (`leaf_limbs = 4 096`, `ext4`, `ASan/UBSan` `0` erreur, `live_bytes == 0`) `[MESURÉ]`** :
  - Code `M0` `toom_ooc.hpp` : `[2]` `3,000×` (`8,21×` RW), `[4]` `4,250×` (`33,02×` RW), `[4,4]` `4,250×` (`98,62×` RW).
  - `M2-A` Toom incrémental `ram_leaf` (`bin == sci`) : `[4]` `sq` `1,519×` / `mul` `2,031×` (`18,28×` RW ; `disk_leaf` monte à `2,287×`), `[6]` `mul` `2,003×` (`29,86×` RW), `[4,4]` `mul` `2,517×` (`58,85×` RW), `[6,5]` `mul` `2,340×` (`89,64×` RW), `[3,3,3]` `2,903×`. Ordre décroissant `k_0 >= k_1` strictement gagnant (`[4,2]` `2,526×` vs `[2,4]` `3,029×`).
  - `M2-C` Mode Compact `SB2x2` fusionné (`bin == sci`) : **`SB2x2+[4]` `1,766×`** (`41,05×` RW), `SB2x2+[4,4]` `2,010×`, **`SB3x3+[4]` `1,673×`**, `SB4x4+[4]` `1,634×`.
  - Alternatives réfutées : `2-Sq ((A+B)^2-(A-B)^2)/4` (`2,389×` `[4,4]`, `2×` feuilles, `103,3×` RW) ; `RNS 1-premier-à-la-fois` (`4,045×`).
- **Goulets C++20 découverts `[MESURÉ]`** : `mul_15smooth_64` ne scale qu'à `2,00×` (`M = 3·2^20`) / `1,61×` (`15·2^18`) sur 24 threads (`E-23`), et `Sha256` scalaire plafonne à `405,2 MiB/s` (`0,42 Go/s`, `E-24`).

#### 2. PoC CUDA Blackwell `sm_120` (`RTX 5080 Laptop`, `nvcc V13.0.88`, `0` spill registre sur `36/36` kernels)
- **VRAM WDDM & PCIe `[MESURÉ]`** : `12,00 Gio` (`2 × 6,00`) passe à `693,2 Go/s` GDDR7 (`2,692 Gio` libres) ; `13,0–13,5 Gio` (double tampon) chute à `579 Go/s` ; `15,5 Gio` chute à `432,3 Go/s`. `cudaHostAlloc` pinned atteint `28,60–28,71 Go/s` unidirectionnel et **`28,30–28,41 Go/s` agrégé** bidirectionnel (`AsyncEngineCount = 1`, `2,06–5,16 s` d'allocation initiale).
- **Arithmétique `sm_120` `[MESURÉ]`** : `FP32 = 35,65 TFLOPS`, `FP64 = 0,542 TFLOPS` (`1:65,7`), `INT32 IMAD = 9,88 T-IMAD/s`, `INT64 mul64 = 1,10 T-mul64/s`. En NTT SMEM (`512 Mio` GDDR7) : `P1` `218,86`, `P2` `198,76`, `P3` `171,47 G-bf/s` (moy. harm. `194,40` $\implies$ `64,80` G-limbe-bf/s), surpassant `4×31b` (`49,73`), `5×31b` (`59,67`), `Barrett 64b` (`89,93`) et évitant le plafond 2-adique des premiers `31b` (`<= 5` premiers `< 2^31` à $2^{25}$ `[VÉRIFIÉ]`).
- **NTT `15-Smooth` Bailey 4-Step bout-en-bout (`16/16` bit-exact vs CPU, `r_0 ∈ {1,3,5,15}`) & GPU-Garner `[MESURÉ]`** :
  - `B_leaf = 1,50 Gio` ($M = 3 \cdot 2^{27} = 3,00\text{ Gio}$ VRAM) + CPU-CRT 24T : `0,988 s` SQ / `1,515 s` MUL, `VRAM = 7,50 / 9,00 Gio`, `VmHWM = 13,61 / 15,11 Gio`.
  - `B_leaf = 3,00 Gio` ($M = 3 \cdot 2^{28} = 6,00\text{ Gio}$ VRAM) + CPU-CRT 24T : `2,674 s` SQ / `3,841 s` MUL (`3×H2D = 38,65 Go` PCIe), `VRAM = 9,00 / 12,00 Gio`, `VmHWM = 27,11 / 30,11 Gio`.
  - `B_leaf = 6,00 Gio` ($M = 3 \cdot 2^{29} = 12,00\text{ Gio}$ VRAM) : **inviable WSL2** (`> 54 Gio` RAM hôte $\implies$ OOM).
  - **CRT Garner 192b résident GPU (`M = 3·2^27`, `0` diff bit-à-bit) `[MESURÉ]`** : **`57,30 ms`** (`224,9 Go/s` GDDR7, **`7,78×`** plus rapide que CPU 24T `446 ms`), tient en `12,00 Gio` VRAM (`10,50` SQ), **`VmHWM ~ 4,5–6,0 Gio`**, donnant des feuilles assemblées `[DÉRIVÉ]` à **`0,59 s` SQ / `1,05 s` MUL** (PoC3) et **`0,47 s` SQ / `0,88 s` MUL** (noyau `140 G-bf/s`).
- **Stabilité thermique `R-05` (`55,3 s`, `149` itérations 3p) `[MESURÉ]`** : `89,96 -> 96,66 G-bf/s` (`avg 93,04`, **`0,0 %` bridage**), plateau `70–71 °C` dès `t = 30 s`, `156–159 W < 175 W` TGP, GDDR7 fixe `14 001 MHz`.

#### 3. PoC Systèmes NVMe / VHDX & Sécurité (`WSL2 6.18.58` & Go)
- **I/O NVMe (`2 Gio` incompressibles, Go/s SI) `[MESURÉ]`** : `pread`/`pwrite` + `DONTNEED` (`512 Kio..4 Mio`) `W_fsync = 1,39–1,60`, `R_cold = 4,19–4,94`, `RW_2T = 2,29–2,77` ; `O_DIRECT` synchrone `512 Kio` à proscrire (`0,69–1,08`, VM-exit Hyper-V) ; **`io_uring` + `O_DIRECT` + `fallocate` (`2 Mio`, `QD=16`) = `3,42 Go/s` W (`fdatasync`), `5,15–5,95 Go/s` R, `5,17 Go/s` R+W agrégé** (`0` pollution page cache).
- **VHDX WSL2 + `PUNCH_HOLE` (`R-01`) `[MESURÉ]`** : `fallocate(PUNCH_HOLE | KEEP_SIZE)` sur `4 Gio` en `131,70 ms` (`st_blocks -> 0`) restitue `-3,809 Gio` (`95,2 %`) de `VHDX_Phys` sur `C:` en `~1 s` via SCSI UNMAP ; un second fichier de `4 Gio` réutilise les extents (`VHDX_Log +0 o`) ; streaming glissant `4 -> 4 Gio` maintient `peak_live = 4,000 Gio` (`1,00×`). Note : le VHDX initial contenait `~109 Gio` d'anciens blocs non trimmés (`C_Free 447 -> 480,5 Gio` après campagne) ; le PRD conserve `~412 Gio` (`447 − 35`) comme plancher conservateur.
- **Sonde WSL2 `statfs("/mnt/c")` (`E-04`) `[MESURÉ]`** : `statfs("/tmp") = 939,543 Gio` (virtuel) vs `statfs("/mnt/c") = 480,528 Gio`, concordant à `590 Kio` près avec `(Get-PSDrive C).Free`.
- **Sécurité `bitlen` 128b & `TitanCert v1.1` `[VÉRIFIÉ]` / `[MESURÉ]`** : `bitlen` 128b `1,18 ns/op`, `0` erreur sur `0..10 000`, `10^1..2,5·10^18` et les `49 997` convergents adversariaux (marge prouvée `30,79×` = `4,94` bits) ; Ed25519 `Sign = 13,57 µs` / `Verify = 29,89 µs` ; Merkle RFC 6962 `16 Mio` à `4,4T` : pile `448 o`, preuve `480 o` (`~7,3 ms`/bloc vs `~85 s` scan complet = `11 600×`), surcoût `< 0,5 %` sur NVMe, JSON pire cas indenté `2 240 o` (`k=16`) / `3 040 o` (`k=32`) `< 4 096 o`.

### 2.4 Tableaux Dimensionnels Exacts de F(N) : de `F(0)` à `F(10T)` (`[VÉRIFIÉ]`)

Pour tout $N \ge 4$ (et $N = 2$ ; seules puissances de 2 de Fibonacci : $F(1)=1, F(2)=1, F(3)=2, F(6)=8$ par Bugeaud–Mignotte–Siksek), les dimensions exactes sont :

$$\text{bitlen}(F(N)) = \left\lfloor N \log_2 \varphi - \frac{1}{2}\log_2 5 \right\rfloor + 1, \qquad L(N) = \left\lfloor \frac{\text{bitlen}(F(N)) - 1}{64} \right\rfloor + 1$$

$$S_{\text{FIBC}}(N) = 24 + 8\,L(N)\ \text{octets}, \qquad D_{10}(F(N)) = \left\lfloor N \log_{10} \varphi - \frac{1}{2}\log_{10} 5 \right\rfloor + 1$$

avec $\log_2 \varphi \approx 0{,}69424191363061730174$ et $\log_{10} \varphi \approx 0{,}20898764024997873377$ :

| Palier $N$ | `bitlen(F(N))` exact `[VÉRIFIÉ]` | Limbes `uint64` $L(N)$ `[VÉRIFIÉ]` | Taille `"FIBC"` v1 ($S(N)$ IEC / SI) `[VÉRIFIÉ]` | Chiffres décimaux $D_{10}$ `[VÉRIFIÉ]` | Ratio RAM WSL2 (`50,98 Gio`) | Profil Disque & Pic cible `M2` (`sci == bin`) `[PROJETÉ]` |
|---|---:|---:|---|---:|---:|---|
| **`F(0)`** (`= 0`) | `0` | `0` | `24 o` | `1` | `~0,00 %` | `0 o` ($\mathcal{R}_0$) |
| **`F(10)`** (`= 55`) | `6` | `1` | `32 o` | `2` | `~0,00 %` | `0 o` ($\mathcal{R}_0$) |
| **`F(93)`** *(plafond $\mathcal{R}_0$)* | `64` | `1` | `32 o` | `20` | `~0,00 %` | `0 o` ($\mathcal{R}_0$) |
| **`F(94)`** *(entrée $\mathcal{R}_1$)* | `65` | `2` | `40 o` | `20` | `~0,00 %` | `0 o` ($\mathcal{R}_1$) |
| **`F(1M)`** ($10^6$) | `694 241` | `10 848` | `84,77 Kio` / `86,81 Ko` | `208 988` | `~0,00 %` | `0 o` ($\mathcal{R}_1$) |
| **`F(50M)`** *(plafond $\mathcal{R}_1$ `auto`)* | `34 712 095` | `542 377` | `4,14 Mio` / `4,34 Mo` | `10 449 382` | `0,01 %` | `0 o` ($\mathcal{R}_1$) |
| **`F(1B)`** ($10^9$) | `694 241 913` | `10 847 530` | `82,76 Mio` / `86,78 Mo` | `208 987 640` | `0,16 %` | `0 o` ($\mathcal{R}_2$ direct) |
| **`F(10B)`** ($10^{10}$) | `6 942 419 136` | `108 475 299` | `827,60 Mio` / `867,80 Mo` | `2 089 876 403` | `1,59 %` | `0 o` ($\mathcal{R}_2$ direct) |
| **`F(37,12B)`** *(`37 119 342 810`, seuil $\mathcal{R}_2$ `1,50 Gio`)* | `25 769 803 584` | `402 653 181` | **`3,00 Gio`** / `3,22 Go` | `7 757 483 862` | `5,88 %` | `0 o` ($\mathcal{R}_2$ max à `B_leaf_GPU = 1,50 Gio`) |
| **`F(100B)`** ($10^{11}$) | `69 424 191 362` | `1 084 752 991` | **`8,08 Gio`** / `8,68 Go` | `20 898 764 025` | `15,85 %` | **Profil A** : `0` spill (tient `100 %` RAM `<= 45 Gio` en `[3]`/`[4]`) |
| **`F(250B)`** ($2{,}5 \cdot 10^{11}$) | `173 560 478 407` | `2 711 882 476` | **`20,21 Gio`** / `21,70 Go` | `52 246 910 063` | `39,63 %` | **Profil A** : `40,4 Gio` (`2,00×`, `FULL_RAM(L>=1)`) |
| **`F(500B)`** ($5 \cdot 10^{11}$) | `347 120 956 815` | `5 423 764 951` | **`40,41 Gio`** / `43,39 Go` | `104 493 820 125` | `79,27 %` | **Profil A** : `80,8 Gio` (`2,00×`, `FULL_RAM(L>=1)`) |
| **`F(1T)`** ($10^{12}$) | `694 241 913 630` | `10 847 529 901` | **`80,82 Gio`** / `86,78 Go` | `208 987 640 250` | **`158,5 %`** | **Profil A** : `161,6 Gio` (`2,00×`, **`<= 60 m` garanti**) |
| **`F(1,5T)`** ($1{,}5 \cdot 10^{12}$) | `1 041 362 870 445` | `16 271 294 851` | **`121,23 Gio`** / `130,17 Go` | `313 481 460 375` | `237,8 %` | **Profil A** : `262,7 Gio` (`2,17×`, `HALF_RAM`, `<= 60 m` @ `>= 3,4 Go/s`) |
| **`F(2T)`** ($2 \cdot 10^{12}$, *> `5·2^32`*) | `1 388 483 827 261` | `21 695 059 801` | **`161,64 Gio`** / `173,56 Go` | `417 975 280 500` | `317,1 %` | **Profil A** : `350,2 Gio` (`2,17×`, `<= 60 m` @ `5 Go/s`) ou `282,9 Gio` (`SB2x2`) |
| **`F(2,42T)`** *(plafond Profil A `C:`)* | `1 680 065 430 985` | `26 251 022 360` | **`195,59 Gio`** / `210,01 Go` | `505 750 089 405` | `383,7 %` | **Profil A (`SB2x2+[6,6]`)** : `342,3 Gio` (`1,75×`, `70 Gio` marge `C:`, `> 60 m`) |
| **`F(3,21T)`** | `2 228 516 542 754` | `34 820 570 981` | **`259,43 Gio`** / `278,56 Go` | `670 850 325 203` | `508,9 %` | **Profil B (SSD `>= 1 To`)** : `605,3 Gio` (`2,33×`) |
| **`F(4T)`** ($4 \cdot 10^{12}$) | `2 776 967 654 522` | `43 390 119 602` | **`323,28 Gio`** / `347,12 Go` | `835 950 561 000` | `634,1 %` | **Profil B (SSD `>= 1 To` / VM GPU dédiée)** : `592,7 Gio` (`SB2x2`) / `754,3 Gio` (nom.) |
| **`F(4,39T)`** | `3 047 722 000 838` | `47 620 656 264` | **`354,80 Gio`** / `380,97 Go` | `917 455 740 698` | `696,0 %` | **Profil B (SSD `>= 1 To` / VM GPU dédiée)** : `827,9 Gio` (`2,33×`, `[6,5,4]`) |
| **`F(10T)`** ($10^{13}$, *SSD `>= 2,5 To`*) | `6 942 419 136 306` | `108 475 299 005` | **`808,20 Gio`** / `867,80 Go` | `2 089 876 402 500` | `1 585,3 %` | Hors profil local (`1,38–1,84 Tio` pic : `1 414–1 886 Gio`) |

---

## 3. Architecture d'Aiguillage Universel (`R0` à `R3`) & Modèle de Projection Calibré

### 3.1 Diagramme d'Aiguillage Paresseux & Garde-Fou Disque WSL2

L'orchestrateur Go sépare strictement la voie arithmétique rapide zéro-sonde ($\mathcal{R}_0, \mathcal{R}_1$) de la sonde matérielle paresseuse ([`sysinfo.Probe`](internal/sysinfo/probe.go#L122-L145)), invoquée uniquement lorsque le calcul quitte `inproc` :

```mermaid
flowchart TD
    IN["Entrée CLI : fibtitan calc / list / plan"]
    PARSE["Validation syntaxique stricte & DAG (BuildPlan si list)"]
    FASTCHK{"engine == inproc OU (engine == auto ET max(N) <= 50M ET leaf_limbs == 0) ?"}

    R0CHK{"N <= 93 ?"}
    R0["Régime R0 (inproc, 0 sonde, 0 worker) : Registres uint64 + Cassini mod M1 (< 1 ms)"]
    R1["Régime R1 (inproc, 0 sonde, 0 worker) : Takahashi-GMP 2-carrés + Lucas 1-produit (borne RAM)"]

    PROBE["Sonde paresseuse sysinfo.Probe (0 shell SEC-EXEC-01) : /proc/meminfo + /proc/mounts + statfs + min(spillDir, /mnt/c) WSL2 + nvidia-smi"]
    LEAF["Calibration B_leaf_GPU = 3*2^26 (1,50 Gio, GPU-Garner VmHWM ~ 6 Gio) OU --leaf-limbs OU B_leaf_CPU (45% RAMAvail)"]
    PARENT["Dimensionnement parent : parentLimbs = floor(L(N)/2) + 2"]
    R2CHK{"parentLimbs <= B_leaf ?"}

    R2["Régime R2 (worker fibtitan-cuda ou fibtitan-cpu) : Feuille unique NTT 3x64b 15-smooth + GPU-Garner + Lucas 1-produit (0 spill)"]
    FSCHK{"IsUnsafeSpillPath (FAT32 / vfat / G: / fuse.drivefs) OU physFree == 0 OU PeakDisk > (physFree - 35 Gio) OU PeakRAM > RAMAvail ?"}
    FAIL["Échec pré-vol fail-closed (ExitRuntimeIO = 4 ARC-07) : zéro octet lourd écrit"]
    R3["Régime R3 (worker Out-of-Core K2) : Solveur coût total T_GPU + T_NVMe ({6..2} / SB2x2, RAM <= 45 Gio) + io_uring O_DIRECT + PUNCH_HOLE (4-16 Mio)"]

    CERT["Commit-Then-Challenge (16..32 premiers 63b) + sci61 + bitlen 128b + Purge 100% disque temp/ckpt (D-08) + Statistiques & TitanCert v1/v1.1 (<= 4 Kio) + Publication atomique"]

    IN --> PARSE --> FASTCHK
    FASTCHK -->|"Oui (0 appel GPU/FS)"| R0CHK
    R0CHK -->|"Oui (ex. F(10)=55)"| R0 --> CERT
    R0CHK -->|"Non (94 <= N <= 50M)"| R1 --> CERT

    FASTCHK -->|"Non (N > 50M ou --engine cpu/cuda ou --leaf-limbs)"| PROBE
    PROBE --> LEAF --> PARENT --> R2CHK
    R2CHK -->|"Oui (N <= 37,12B à 1,50 Gio)"| R2 --> CERT
    R2CHK -->|"Non (paliers 100B .. 4,4T+)"| FSCHK
    FSCHK -->|"Rejeté"| FAIL
    FSCHK -->|"Validé"| R3 --> CERT
```

### 3.2 Règles Exactes de Transition, Calibration `B_leaf_GPU` & Politique RAM-Aware OOC

1. **Régime $\mathcal{R}_0$ (`uint64-registers`)** : sélectionné si $N \le 93$, `--engine ∈ {auto, inproc}` et `--leaf-limbs == 0` (`E-11` : aligner `probe.go:455` sur `opts.LeafLimbsOverride == 0`). Budget : `PeakRAMBytes = 4 096 o`, `PeakDiskBytes = 0`.
2. **Régime $\mathcal{R}_1$ (`inproc-big-int`)** : sélectionné si `--engine inproc` (plafonné contre `RAMAvail` sous `E-06`) ou (`--engine auto`, `--leaf-limbs == 0`, $\max(\text{Targets}) \le 50\,000\,000$). Budget : `PeakRAMBytes = max(64 Kio, 6 × ResultBytes)`, `PeakDiskBytes = 0`.
3. **Sélection du worker natif & Calibration feuille `B_leaf` (`E-05`, `E-09`)** :
   - **Défaut GPU local (`RTX 5080 16 Go`, VRAM libre `<= 20 Gio`)** : **`B_leaf_GPU = 3 · 2^26 = 201 326 592` limbes (`1,50 Gio`)**, produisant une transformée $M = 3 \cdot 2^{27} = 402\,653\,184$ mots = **`3,00 Gio`/tampon VRAM**. Avec **GPU-Garner**, les `4` tampons (`d_r1, d_r2, d_r3, d_out`) tiennent dans **`12,00 Gio` VRAM** (`10,50 Gio` `SQ`, 100 % GDDR7 natif sous WDDM) et **`VmHWM ~ 6,0 Gio`** (contre `13,6–15,1 Gio` en CRT CPU `M1` initial, et `30,1 Gio` / `> 54 Gio` OOM à `3,00` / `6,00 Gio`).
   - **Extension `M3` Datacenter (`L4` / `A100` / `H100` / `G4`, GPU-Garner `4` tampons `4M + ~0,6 Gio` VRAM en `MUL`, `3,5M` en `SQ`, `VmHWM ~ 4·B_leaf`) `[VÉRIFIÉ]`** : les plafonds `15-smooth` exacts sont **`2,50 Gio`** sur `L4 24 Go`, **`4,00 Gio`** sur `A100 40 Go`, **`8,00 Gio`** sur `A100/H100 80 Go` et **`10,00 Gio`** sur `G4 96 Go` *(corrige l'ancien `12,0 Gio` qui exigeait `4 × 24 = 96,0 Gio` VRAM — OOM garanti sur `80 Go` et même sur `G4 96 Go` avec le contexte CUDA ; de même, un CRT CPU à `24,0 Gio` fait `2M = 96 Gio` OOM VRAM et `VmHWM > 167 Gio` OOM RAM, tandis qu'à `12,0 Gio` sur `12` vCPUs Colab le CRT CPU `~11,1 Go/s` coûte `~9,3 s`/feuille — `~83×` plus lent que GPU-Garner HBM2e `~0,11 s` — et détruit le cache Toom)* :

     | Profil GPU (`4` tampons GPU-Garner) | VRAM (`V_budget`) | `B_leaf_GPU` max `15-smooth` | `M` / tampon | `4M` (`+0,6 Gio`) | `VmHWM` (`~4B`) | Cache Toom RAM | Frontière $\mathcal{R}_2/\mathcal{R}_3$ (`0-spill`) |
     |---|---:|---:|---:|---:|---:|---:|---:|
     | **Local `RTX 5080 16 Go`** (`sm_120`) | `15,92` (`12,0–12,5` WDDM) | **`1,50 Gio`** (`3·2^26`) | `3,00 Gio` | `12,0` (`12,6`) | `6,0 Gio` | `39,0 Gio` | **`37,12 B`** |
     | **Colab `L4 24 Go`** (`sm_89`, `52 Gio` RAM) | `22,49` (`~20,7`) `[MESURÉ]` | **`2,50 Gio`** (`5·2^26`, sûr `2,00`) | `5,00 Gio` | `20,0` (`20,6`) | `10,0 Gio` | `36,0 Gio` | **`61,87 B`** (`49,49 B`) |
     | **Colab `A100 40 Go`** (`sm_80`, `~83,5 Gio` RAM) | `39,59` (`~36,4`) `[PROJETÉ]` | **`4,00 Gio`** (`2^29`) | `8,00 Gio` | `32,0` (`32,6`) | `16,0 Gio` | `61,5 Gio` | **`98,98 B`** |
     | **Colab / VM `A100` / `H100 80 Go`** (`167 Gio` RAM) | `80,00` (`~72,8`) `[MESURÉ]` | **`8,00 Gio`** (`2^30`) | `16,00 Gio` | **`64,0`** (`64,6`) | `32,0 Gio` | `129,0 Gio` | **`197,97 B`** |
     | **Colab / VM `G4 96 Go`** (`sm_120`, `~176 Gio` RAM) | `~95–96` (`~87–90`) `[EXT]` | **`10,00 Gio`** (`5·2^28`) | `20,00 Gio` | **`80,0`** (`80,6`) | `40,0 Gio` | `~130 Gio` | **`247,46 B`** |
   - **Mode CPU (`fibtitan-cpu`, secours `K4`)** : `B_leaf_CPU = clamp(floor((0,45 × RAMAvail) / 128), 4 096, Max15SmoothNTTLen / 2)` (`~188,7M` limbes = `1,41 Gio` pour `50,02 Gio` `RAMAvail`).
   - **Propagation au worker (`E-09`)** : `INIT` transmet impérativement les valeurs résolues `leaf_limbs`, `regime`, `ram_budget_bytes` et `compact_mode` ; tout repli `cuda -> cpu` relance `PlanExecution`.
   - **Surcharge `--leaf-limbs <L>`** : exige `L >= 32` (`MinConfigurableLeafLimbs` ; `1..31` rejeté avec `ExitUsage = 2`, `E-14`), permettant de tester $\mathcal{R}_3$ de façon déterministe en `< 1 s` (`--leaf-limbs 64..512`).
4. **Frontière $\mathcal{R}_2 \leftrightarrow \mathcal{R}_3$ (`parentLimbs <= B_leaf`)** :
   - Avec le pas final Lucas 1-produit (§4.3), $L_{\text{parent}} = \lfloor L(N)/2 \rfloor + 2$. À `B_leaf_GPU = 1,50 Gio`, $\mathcal{R}_2$ couvre jusqu'à **`N = 37 119 342 810` (`~37,12 B`, `S(N) = 3,00 Gio`)** avec `PeakDiskBytes = 0` (`sci`/`none`).
   - Au-delà ($\mathcal{R}_3$), le planificateur applique la **politique RAM-Aware OOC découplée** sous budget **`RAM_tot <= RAMAvail − 6 Gio`** (`45,0 Gio` sur `50,98 Gio` WSL2, soit **`39,0 Gio`** disponibles après `VmHWM = 6,0 Gio` GPU-Garner) :
     - **`FULL_RAM(L>=1)`** : $\sum_{r \ge 1} 2 S_r \le 39\text{ Gio}$ $\implies$ `0` E/S disque sous niveau 0, **`Peak_NVMe = 2,00× S(N)`** (`100B` `100 %` RAM, `250B`, `500B`, `1T`).
     - **`HALF_RAM(acc_L1 + L>=2)`** : `e_i(A), e_i(B)` sur disque, `acc_L1` (`v_i`) + `L>=2` en RAM ($S/k_0 + \sum_{r \ge 2} 2 S_r \le 39\text{ Gio}$) $\implies$ **`Peak_NVMe = (2,00 + 1/k_0)·S(N) = 2,17× S(N)`** pour $k_0 = 6$ (`1,5T`, `2T` rapide).
     - **`FULL_RAM(L>=2)`** : niveaux `0` et `1` sur disque, `L>=2` en RAM $\implies$ **`Peak_NVMe = (2,00 + 2/k_0)·S(N) = 2,33× S(N)`** (`3,21T`, `4T` nominal, `4,39T`).
     - **Mode Compact `SB2x2` fusionné (`M2-C`)** : racine `2×2` + `FULL_RAM(L>=2)` $\implies$ **`Peak_NVMe = 1,75× S(N)`** (`2T` compact `282,9 Gio`, `2,42T` `342,3 Gio`), ou `+ HALF_RAM(acc_L2)` $\implies$ **`1,83× S(N)`** (`4T` compact `592,7 Gio`).
   - Grâce à la fusion `div_exact_odd_mag<D_odd>` + `PUNCH_HOLE` + streaming `.fibc.tmp`, **`bin` et `sci` présentent exactement le même pic disque (`+0,00×`)**. La garde pré-vol rejette *fail-closed* (code **`4` `ARC-07`**) si `PeakDiskBytes > physFree − 35 Gio`.

### 3.3 Matrice Unifiée des Plans d'Exécution (`F(10)` à `F(4,39T)`)

Source unique de vérité calibrée sur les PoCs validés (`B_leaf_GPU = 1,50 Gio` + GPU-Garner `VmHWM = 6,0 Gio`, récurrence 2-carrés `V3`, `{6..2}` / `SB2x2`, `SHA-NI` `2,0 Go/s`, `sci == bin` exactement en pic transitoire et RW, `RAM_tot <= 45,0 Gio` ; en mode défaut `--format sci`, `100 %` du pic NVMe est libéré en fin de calcul pour `0 o` résiduel, `D-08`) :

| Palier $N$ | $S(N)$ | Régime / Config `{6..2}` ou `SB2` | Mode RAM (`<= 45G`) | `RAM_tot` | Pic NVMe *(sci == bin)* | `RW (fin + int = tot)` | `T_GPU` (`PoC3` / `140G`) | `T_tot` @ `3 Go/s` (`PoC3` / `140G`) | `T_tot` @ `5 Go/s` (`PoC3` / `140G`) | Verdict Profil Disque & `<= 60 min` (`0 CU`) |
|---|---:|---|---|---:|---:|---|---:|---:|---:|---|
| **`F(10)`** | `32 o` | $\mathcal{R}_0$ (`uint64-registers`) | — | `4 Kio` | `0 o` | `0×` | — | **`0,33–0,39 ms`** inproc (`3–8 ms` CLI) `[MESURÉ]` | idem | **OK Profil A** |
| **`F(1M)`** | `85 Kio` | $\mathcal{R}_1$ (`inproc-big-int`) | — | `509 Kio` | `0 o` | `0×` | — | **`5,6 ms`** inproc (`20 ms` CLI) `[MESURÉ]` | idem | **OK Profil A** |
| **`F(50M)`** | `4,1 Mio` | $\mathcal{R}_1$ (`inproc-big-int`) | — | `25 Mio` | `0 o` | `0×` | — | **`~1,2–1,7 s`** `[PROJETÉ]` | idem | **OK Profil A** |
| **`F(1B)`** | `82,8 Mio` | $\mathcal{R}_2$ (`direct-15smooth`) | — | `~0,5 Gio` | `0 o` | `0×` | `~0,12 s` | **`~0,15 s`** `[PROJETÉ]` | idem | **OK Profil A** |
| **`F(100B)`** | `8,08 Gio` | $\mathcal{R}_3$ RAM (`[3]`/`[4]`) | `100 %` RAM | `~22 Gio` | `0 o` *(sci)* / `8,1G` *(bin)* | `0×` | `~14 s` | **`~16 s`** `[PROJETÉ]` | idem | **OK Profil A** |
| **`F(250B)`** | `20,2 Gio` | $\mathcal{R}_3$ `[4, 2]` | `FULL_RAM(L>=1)` | `16,1 Gio` | **`40,4 Gio`** (`2,00×`) | `18,3 + 0,0 = 18,3×` | `0,60 / 0,50 m` | **`2,9 / 2,8 m`** | **`2,0 / 1,9 m`** | **OK Profil A & `<= 60 m` garanti** |
| **`F(500B)`** | `40,4 Gio` | $\mathcal{R}_3$ `[5, 3]` | `FULL_RAM(L>=1)` | `22,2 Gio` | **`80,8 Gio`** (`2,00×`) | `24,0 + 0,0 = 24,0×` | `1,43 / 1,18 m` | **`7,4 / 7,1 m`** | **`5,1 / 4,9 m`** | **OK Profil A & `<= 60 m` garanti** |
| **`F(1T)`** | `80,8 Gio` | $\mathcal{R}_3$ `[6, 5]` | `FULL_RAM(L>=1)` | `32,9 Gio` | **`161,6 Gio`** (`2,00×`) | `29,9 + 20,9 = 50,8×` | `3,26 / 2,67 m` | **`28,1 / 27,5 m`** | **`18,3 / 17,7 m`** | **OK Profil A & `<= 60 m` garanti** *(même CRT CPU : `22–33 m`)* |
| **`F(1,5T)`** | `121,2 Gio` | $\mathcal{R}_3$ `[6, 4, 2]` | `HALF_RAM(acc_L1+L>1)` | `36,3 Gio` | **`262,7 Gio`** (`2,17×`) | `41,4 + 38,9 = 80,3×` | `6,60 / 5,43 m` | `65,2 / 64,0 m` | **`42,0 / 40,8 m`** | **OK Profil A** ; **`<= 60 m` @ `>= 3,4 Go/s`** |
| **`F(2T)`** *(rapide)* | `161,6 Gio` | $\mathcal{R}_3$ `[6, 5, 2]` | `HALF_RAM(acc_L1+L>1)` | `43,7 Gio` | **`350,2 Gio`** (`2,17×`) | `44,9 + 36,4 = 81,3×` | `8,67 / 7,12 m` | `87,8 / 86,2 m` | **`56,4 / 54,9 m`** | **OK Profil A** ; **`<= 60 m` @ `~5 Go/s` (`io_uring` + GPU-Garner)** |
| **`F(2T)`** *(compact)* | `161,6 Gio` | $\mathcal{R}_3$ `SB2+[6, 5]` | `SB2+FULL_RAM(L>=2)` | `32,9 Gio` | **`282,9 Gio`** (`1,75×`) | `64,2 + 36,4 = 100,6×` | `10,40 / 8,58 m` | `108,1 / 106,3 m` | `69,3 / 67,5 m` | **OK Profil A (`129 Gio` marge `C:`)** ; `> 60 m` local |
| **`F(2,42T)`** *(compact)* | `195,6 Gio` | $\mathcal{R}_3$ `SB2+[6, 6]` | `SB2+FULL_RAM(L>=2)` | `38,6 Gio` | **`342,3 Gio`** (`1,75×`) | `64,2 + 41,7 = 105,9×` | `12,78 / 10,5 m` | `137,2 m` | `87,8 m` | **OK Profil A (`70 Gio` marge `C:`)** ; `> 60 m` local |
| **`F(3,21T)`** | `259,4 Gio` | $\mathcal{R}_3$ `[6, 5, 3]` | `FULL_RAM(L>=2)` | `23,3 Gio` | `605,3 Gio` (`2,33×`) | `87,8 + 44,3 = 132,1×` | `15,65 m` | `221,3 m` | `139,5 m` | **Profil B (SSD `>= 1 To`)** (`> 60 m` local) |
| **`F(4T)`** *(compact)* | `323,3 Gio` | $\mathcal{R}_3$ `SB2+[6, 5, 2]` | `SB2+HALF_RAM(acc_L2)` | `43,7 Gio` | **`592,7 Gio`** (`1,83×`) | `94,4 + 74,0 = 168,3×` | `29,67 m` | `355,8 m` | `225,9 m` | **Profil B (SSD `>= 1 To` `0 CU`)** ; `<= 60 m` sur VM GPU dédiée NVMe `>= 1 To` *(bloqué `/tmp` Colab)* |
| **`F(4T)`** *(opt. coût)* | `323,3 Gio` | $\mathcal{R}_3$ `[6, 5, 4]` *(int. `[6,5,2]`)* | `FULL_RAM(L>=2)` | `27,6 / 41,0G` | `754,3 Gio` (`2,33×`) | `~141×` *(vs `172,5×` `[6,6,3]`)* | `~21,5 m` | **`~293 m`** *(vs `353,5 m`)* | **`~184 m`** *(vs `220,5 m`)* | **Profil B (SSD `>= 1 To` `0 CU`)** ; `<= 60 m` sur VM GPU dédiée NVMe `>= 1 To` (`>= 5 Go/s`) *(bloqué `/tmp` Colab)* |
| **`F(4,39T)`** | `354,8 Gio` | $\mathcal{R}_3$ `[6, 5, 4]` | `FULL_RAM(L>=2)` | `29,7 Gio` | `827,9 Gio` (`2,33×`) | `87,8 + 53,6 = 141,4×` | `21,45 m` | `322,4 m` | `202,6 m` | **Profil B (SSD `>= 1 To` `0 CU`)** ; `<= 60 m` sur VM GPU dédiée NVMe `>= 1 To` (`>= 5 Go/s`) *(bloqué `/tmp` Colab)* |

> [!NOTE]
> **Sensibilité `M1` avant GPU-Garner (CRT CPU 24T, `VmHWM = 15,0 Gio`) `[PROJETÉ]` :** `F(1T)` (`[6, 5]`) reste en `FULL_RAM(L>=1)` (`RAM_tot = 41,9 <= 45 Gio`) et tient largement sous `60 min` (`21,8 m` @ `5 Go/s`, `33,1 m` @ `3 Go/s`). En revanche, `F(1,5T)` et `F(2T)` retombent en `FULL_RAM(L>=2)` (`59,8 / 93,4 m` à `1,5T` ; `86,6 / 136,0 m` à `2T`), démontrant que **GPU-Garner (`VmHWM = 6,0 Gio`) est le véritable déverrouilleur de `HALF_RAM(acc_L1)` pour `1,5T` et `2T <= 60 min`**.

### 3.4 Modèle de Projection Temporelle & Mémoire Calibré sur les PoCs

Le modèle temporel `PRD v2.2` (`[PROJETÉ]`) est calibré exclusivement sur les débits réels mesurés en §2.3 :

$$T_{\text{tot}}(N) = \sum_{\text{pas } t} \Bigl(\sum_{i \in \text{feuilles}(t)} T_{\text{feuille}}(M_i, \text{sq}_t)\Bigr) + \frac{\text{RW}_{\text{tot}}(N) \cdot S_{\text{SI}}(N)}{B_{\text{NVMe,agg}}} + T_{\text{SHA-NI+défi}}(N)$$

1. **Temps unitaire d'une feuille `B_leaf_GPU = 1,50 Gio` ($M = 3 \cdot 2^{27} = 3,00\text{ Gio}$ VRAM)** :
   - **Briques `[MESURÉ]` (§2.3, PoC CUDA `sm_120`)** : NTT 3-premiers PoC3 `361,2 ms` SQ / `545,4 ms` MUL (`~92–104 G-bf/s`), PCIe half-duplex `28,6 Go/s` (`AsyncEngineCount = 1`), `CRT_24T` CPU `446 ms` (`28,9 Go/s`), **GPU-Garner `57,30 ms`** (`224,9 Go/s` GDDR7).
   - **Feuilles assemblées `[DÉRIVÉ]`** :
     - *CRT CPU 24T (`M1` initial, `[MESURÉ]` E2E)* : `0,988 s` SQ / `1,515 s` MUL (`VmHWM = 13,61 / 15,11 Gio`).
     - *GPU-Garner (`M1`/`M2` cible, borne conservative `3×H2D + 1×D2H = 12,00 Gio` PCIe en `MUL`)* : **`0,59 s` SQ / `1,05 s` MUL** (noyau PoC3) et **`0,47 s` SQ / `0,88 s` MUL** (noyau optimisé `140 G-bf/s` 3-premiers, étages Bailey SMEM `L <= 256`). *(Optimisation `M1`/`M2` par packing `d_raw_ab` `1×H2D + 1×D2H = 6,00 Gio` PCIe : `~0,83 s` PoC3 / `~0,65 s` `140G` `[DÉRIVÉ]`, non retenue comme hypothèse par prudence.)*
2. **Bande passante NVMe agrégée $B_{\text{NVMe,agg}}$ (§2.3, PoC Systèmes NVMe)** :
   - **Borne prudente soutenue (post-cache SLC sur `100+ Gio`)** : **`3,0 Go/s` agrégés** (R+W combinés, cohérent avec `1,6–2,2 Go/s` écriture soutenue et `4,2–5,9 Go/s` lecture froide).
   - **Borne crête `io_uring` (`O_DIRECT` + `fallocate` roulant `2 Mio`, `QD=16`)** : **`5,0 Go/s` agrégés** (`5,17 Go/s` mesurés sur `2 Gio` incompressibles).
3. **Hachage `SHA-NI` + Défi `16..32` premiers (§2.3, PoC Algèbre/OOC)** : avec `SHA-NI` (`2,0 Go/s` `[DÉRIVÉ]` de la présence `sha_ni` sur `275HX`, remplaçant le scalaire `0,42 Go/s` `E-24`), la passe finale hachage + réduction modulaire (fusionnée dans la sortie) ajoute `<= 0,7–1,5 min` (`< 1 %` du temps mur sur `1T..4T`).
4. **Marge thermique (`R-05`)** : `0,0 %` de bridage mesuré sur `55,3 s` (`70–71 °C`, `158 W`), avec `5–10 %` de marge conservative gardée sur des campagnes de `20–55 min` (d'autant que le GPU est dominé par le NVMe au-delà de `1T` : `T_GPU` représente seulement `10–15 %` de `T_tot` à `2T`).

---

## 4. Spécifications Mathématiques & Algorithmiques (`M0`, `M1`, `M2`)

### 4.1 Triade RNS 3×64 bits en Base Directe 64 bits, Verdict `sm_120` & CRT Garner 192 bits

`FibTitan` unifie ses noyaux CPU et CUDA autour d'une représentation directe en **base $2^{64}$** sur la triade de nombres premiers de Solinas-Montgomery définie dans [`engines/common/primes_3p64.hpp`](engines/common/primes_3p64.hpp) :

| Premier $P_i$ | Expression algébrique | Littéral hexadécimal `uint64` | Factorisation de $P_i - 1$ | Générateur $g_i$ | Constantes de réduction ($\varepsilon_i$, $-P_i^{-1} \bmod 2^{64}$, $R^2 \bmod P_i$) |
|---|---|---|---|---:|---|
| **$P_1$** *(Goldilocks)* | $2^{64} - 2^{32} + 1$ | `0xffffffff00000001` | $2^{32} \cdot 3 \cdot 5 \cdot 17 \cdot 257 \cdot 65537$ | `7` | $\varepsilon_1 = 2^{32}-1 = \text{0x00000000ffffffff}$ *(réduction directe)* |
| **$P_2$** | $2^{64} - 2^{40} + 1$ | `0xffffff0000000001` | $2^{40} \cdot 3^2 \cdot 5 \cdot 7 \cdot 13 \cdot 17 \cdot 241$ | `19` | $-P_2^{-1} = \text{0xfffffeffffffffff}$, $R^2 \bmod P_2 = \text{0x00fffdffffff0001}$ |
| **$P_3$** | $2^{64} - 241 \cdot 2^{32} + 1$ | `0xffffff0f00000001` | $2^{32} \cdot 3 \cdot 5 \cdot 233 \cdot 1\,228\,889$ | `7` | $-P_3^{-1} = \text{0xffffff0effffffff}$, $R^2 \bmod P_3 = \text{0x00d593eeffff1d20}$ |

#### Preuve de non-débordement en base 64 bits (`[VÉRIFIÉ]`)

Pour deux feuilles $A, B$ en base $2^{64}$ dans une transformée cyclique de longueur $M \le M_{\max} = \gcd(P_1-1, P_2-1, P_3-1) = 15 \cdot 2^{32} = 64\,424\,509\,440$, chaque coefficient exact de convolution vérifie :

$$0 \le C_m = \sum_{i+j=m} a_i b_j \le M_{\max} \cdot (2^{64} - 1)^2 \approx 2{,}19225 \times 10^{49} < 2^{164} \ll \mathcal{P} = P_1 P_2 P_3 \approx 6{,}277101 \times 10^{57} \approx 2^{191{,}999}$$

La reconstruction CRT dans $\mathbb{Z}$ dispose donc de **`28,09` bits de marge absolue** sur tout le domaine `15-smooth`. Les réductions [`reduce_p1`](engines/common/primes_3p64.hpp#L82-L101) (identités $2^{64} \equiv 2^{32}-1$ et $2^{96} \equiv -1 \pmod{P_1}$) et [`mul_mont_c128`](engines/common/primes_3p64.hpp#L107-L127) ($P_2, P_3$ en Montgomery 64 bits) sont vérifiées exactes sur tout le domaine (`M1` : ajouter `static_assert(0ULL - P2*P2_NINV == 1ULL)` et idem pour `P3_NINV`).

#### Verdict empirique `sm_120` : maintien de la triade `3×64 bits` (`[MESURÉ]` + `[VÉRIFIÉ]`)

Les micro-benchmarks CUDA 13.0 sur `RTX 5080 sm_120` (§2.3) tranchent définitivement en faveur de la triade `3×64 bits` :

- **vs `FP64`** : `FP64 = 0,542 TFLOPS` (`1 : 65,7` face aux `35,65 TFLOPS` FP32) — éliminé en local.
- **vs `Barrett` / `Shoup` 64 bits** : `Barrett 64b` plafonne à `89,93 G-bf/s` (`2,2×` plus lent que Montgomery `c128` `198,76 G-bf/s`) ; `Shoup 62b` est incompatible avec $P_i > 2^{63}$ et double les tables twiddles.
- **vs `4×/5×/6×31 bits` (`IMAD` 32b)** : normalisé par limbe 64 bits, `3×64b` délivre **`64,80` G-limbe-bf/s** (`194,40 / 3`, saturant déjà `75–95 %` de la GDDR7), battant `4×31b` (`49,73`, `-23,3 %`, `+33 %` PCIe) et `5×31b` (`59,67`, `-7,9 %`, `+11 %` PCIe + bit-packing 48↔64b) ; `6×31b` (`66,30`) perd sur un CRT 6-premiers `~4×` plus lent et surtout se heurte au **plafond 2-adique des premiers 31 bits** (`<= 5` premiers `< 2^31` divisibles par $2^{25}$, bornant $B_{\text{leaf}} \le 192\text{–}288\text{ Mio}$ et faisant exploser la profondeur Toom `[VÉRIFIÉ]`).

#### Reconstruction CRT de Garner 192 bits (CPU 24T & GPU résident)

À partir de $(r_1, r_2, r_3)$, [`garner_192_fast`](engines/common/garner_192.hpp#L23-L59) reconstruit l'entier exact 192 bits $v = C_m = r_1 + P_1 x_2 + (P_1 P_2) x_3$ :

$$x_2 = (r_2 - r_1)(P_1^{-1} \bmod P_2) \bmod P_2, \qquad x_3 = \bigl(r_3 - (r_1 + P_1 x_2 \bmod P_3)\bigr)\bigl((P_1 P_2)^{-1} \bmod P_3\bigr) \bmod P_3$$

avec $P_1^{-1} \bmod P_2 = \text{0xfffffefffefeff01}$, $(P_1 P_2)^{-1} \bmod P_3 = \text{0x0fedcb9a99abcde0}$ et $P_1 P_2 = \text{0xfffffeff00000101\_fffffeff00000001}_{16}$. La propagation de retenue s'effectue en 2 passes parallèles (`reconstruct_and_carry_64`, retenue `< 2^102`, garde à ajouter si `incoming > 0` en sortie de `out_cap`) :
- **CPU 24 threads (`fibtitan-cpu`, `M1` initial)** : **`24,6–30,1 Go/s`** `[MESURÉ]` (`446 ms` à `M = 3·2^27`).
- **GPU résident (`fibtitan-cuda`, `M1`/`M2` cible)** : à `M = 3·2^27` (`3,00 Gio`/tampon), les trois résidus + sortie résident en `12,00 Gio` VRAM et le noyau `gpu_garner_carry` s'exécute en **`57,30 ms` (`224,9 Go/s` GDDR7, `7,78×` plus rapide)** `[MESURÉ]`, en réduisant `VmHWM` à `~6,0 Gio` (§6.3).

### 4.2 Transformée NTT `15-Smooth` Sans Permutation Bit-Reversal (`r0 = 1, 3, 5, 15`)

Puisque $\gcd(P_1 - 1, P_2 - 1, P_3 - 1) = 15 \cdot 2^{32}$ (`static_assert` dans [`primes_3p64.hpp`](engines/common/primes_3p64.hpp#L174-L186)), l'ensemble des longueurs admissibles est $\mathcal{M}_{15} = \{ r_0 \cdot 2^k \mid r_0 \in \{1, 3, 5, 15\},\ 0 \le k \le 32 \}$ ([`Next15SmoothLen`](internal/sysinfo/probe.go#L283-L314) / [`next_15smooth_len`](engines/common/ntt_15smooth_3p64.hpp#L18-L55), au-dessus de `SCHOOLBOOK_THRESHOLD_64 = 32` limbes), offrant 4 paliers par octave (`1,000`, `1,250`, `1,500`, `1,875 × 2^k`, saut max `+25 %`).

Pour $M = r_0 \cdot N_2$ ($N_2 = 2^k$), [`ntt_15smooth_3p64.hpp`](engines/common/ntt_15smooth_3p64.hpp) évite toute permutation bit-reversal globale :
1. **Aller (`ntt_15smooth_fwd`)** : étage de tête radix-$r_0$ au pas $N_2$ (`dft3_kernel`, `dft5_kernel`, ou papillon composite $3 \times 5$ `dft15_kernel` en `166` ops : `76` muls + `90` adds ; recommandation `M1` : **Winograd-3** `2` muls et **Winograd-5** `5` muls sur CUDA/CPU) + multiplication par $\omega_M^{t \cdot n_0}$, suivi de $r_0$ sous-transformées DIF Gentleman-Sande de longueur $N_2$ produisant le spectre en ordre bit-inversé.
2. **Convolution spectrale** : carré ponctuel $\hat{A}_i^2$ (`is_square == true`, économisant 100 % de la seconde NTT aller) ou produit $\hat{A}_i \hat{B}_i$.
3. **Retour (`ntt_15smooth_inv_to_std`)** : $r_0$ sous-transformées DIT Cooley-Tukey consommant directement l'ordre bit-inversé vers l'ordre naturel, suivies de l'étage de tête inverse radix-$r_0$ fusionné avec la normalisation $M^{-1} \bmod P_i$ et la sortie de Montgomery.

*(Écart `E-23` en `M1` : paralléliser les `r0` blocs, les cas `num_blocks ∈ {2, 4, 8, 16}`, les boucles `from_u64`/point-mul et aligner `next_idx_` sur `64` octets dans `parallel_pool.hpp` pour corriger le scaling mesuré à `1,61–2,00×` sur 24 threads.)*

### 4.3 Récurrence Takahashi-GMP à 2 Carrés Purs & Pas Final Unifié de Lucas à 1 Produit

L'audit PoC Algèbre/OOC (§2.3) a prouvé que la récurrence intérieure à 3 carrés de v1.x consommait en réalité **`6,00` NTT équivalents (`66,7 %` du coût total)** et que la formulation **Takahashi-GMP à 2 carrés purs sur la paire $(F(m), F(m+1))$** (algébriquement isomorphe à Lucas 2-carrés via $F(m) + L(m) = 2F(m+1)$, sans `mul_small(5)` ni `shr1` sur les pas impairs) lui est strictement supérieure :

1. **Préfixe glouton `uint64`** : pour $k = \lfloor N/2 \rfloor$, extraire le plus long préfixe de tête $\text{pref} \le 93$ et initialiser $(F(\text{pref}), F(\text{pref}+1))$ en registres `uint64` (éliminant les 6–7 premiers doublements).
2. **Récurrence intérieure à 2 carrés purs (`V3`, `4` NTT/pas)** : sur chaque bit restant de $k$, à partir de $(F(m), F(m+1))$ :
   $$A = F(m)^2, \qquad B = F(m+1)^2, \qquad F(2m + 1) = B + A$$
   $$F(2m) = \begin{cases} (2B + 2) - 3A & \text{si } m \text{ est impair} \\ 2B - (3A + 2) & \text{si } m \text{ est pair} \end{cases}$$
   *(Forme non signée garantie sans emprunt pour tout $m \ge 1$, y compris $m = 1$ `[VÉRIFIÉ]`.)* Si le bit courant vaut $1$, avancer en une seule addition : $(F(2m+1), F(2m+2)) = (F(2m+1),\, F(2m+1) + F(2m))$.
3. **Pas final unifié de Lucas à 1 seul produit (`1` opération linéaire $L(k) = 2F(k+1) - F(k)$)** :
   $$N = 2k:\quad F(2k) = F(k)\cdot L(k), \qquad N = 2k + 1:\quad F(2k + 1) = F(k + 1)\cdot L(k) - (-1)^k$$
   - **Témoin Cassini pré-défi sur $(F(k), F(k+1))$** : $F(k+1)\bigl(F(k+1) - F(k)\bigr) - F(k)^2 \equiv (-1)^k \pmod{M_1}$, complété par `step_mod_ok` sur $F(N) \bmod (M_1, M_2)$.
4. **Retrait définitif du mode Spectral $\mathcal{R}_2$** : 2 carrés séparés exécute déjà exactement `2 NTT fwd + 2 INTT = 4 NTT/pas`, avec **`-50 %` de pic RAM/VRAM** (`1` tampon spectral), zéro risque de signe négatif CRT et une implémentation uniforme sur $\mathcal{R}_1, \mathcal{R}_2, \mathcal{R}_3$.

| Variante testée (`Core Ultra 9 275HX` 24T, `-O3 -march=native`) `[MESURÉ]` | `F(10M)` méd. | `F(50M)` méd. | `F(50M+1)` méd. | $\sum M_{\text{int}}$ (`50M`, % tot) | Gain vs 3-carrés (`50M`) |
|---|---:|---:|---:|---:|---:|
| **3-carrés v1.2 + 1-prod** | `282,64 ms` | `1 598,77 ms` | `1 574,67 ms` | `3 931 680` (`66,7 %`) | réf. |
| **Lucas 2-carrés + 1-prod unifié** | `212,16 ms` | `1 216,01 ms` | `1 205,15 ms` | `2 621 120` (`57,1 %`) | `-23,9 %` |
| **Takahashi-GMP 2-carrés (`V3`) + 1-prod unifié *(Retenu)*** | **`206,95 ms`** | **`1 214,23 ms`** | **`1 192,61 ms`** | **`2 621 120` (`-33,3 %` int.)** | **`-24,1 % / -24,3 %`** |
| **Spectral $\mathcal{R}_2$ + 1-prod *(Retiré)*** | `212,17 ms` | `1 216,69 ms` | `1 178,23 ms` | `2 621 120` (`57,1 %`) | `≈ V3` (`2×` RAM) |

### 4.4 Algèbre Out-of-Core `M2` : Théorème de Pebbling, Matrices Incrémentales `D_k`, Mode Compact `SB2x2` & Solveur Coût Total

#### 1. Théorème de Pebbling & Plancher Physique Incompressible (`[VÉRIFIÉ]`)

Pour un produit asymétrique $C = A \cdot B$ (`|A| = |B| = 0,50 S(N)`, `|C| = 1,00 S(N)`) dont le résultat `C` doit demeurer intact sur disque jusqu'à `CHALLENGE_ITEM` (`EF-09`, en `sci` comme en `bin`), le limbe critique :

$$C_{L/2 - 1} = \sum_{p = 0}^{L/2 - 1} a_p\, b_{L/2 - 1 - p}$$

dépend simultanément de **100 % des limbes de `A`** et de **100 % des limbes de `B`**. Aucun octet de `A` ni de `B` ne peut être désalloué avant l'émission complète de la moitié basse `0,50 S(N)` de `C` $\implies$ **sans recalcul, tout algorithme OOC vérifie $\kappa_{\text{disk}} \ge 0{,}50 + 0{,}50 + 0{,}50 = \mathbf{1{,}500\times S(N)}$**.

#### 2. Primitives Streaming O(1) RAM & Fusion `bin == sci` (`+0,00×`)

Toutes les combinaisons linéaires (`cmp_mag`, `add_mag`, `sub_mag`, `shl_small_mag`, `shr_small_mag` à limbe de garde `batch + 1`, `mul_scalar_mag`, `div_exact_odd_mag`) opèrent par fenêtres de `SlabFile` en RAM constante (`[ÉCART]` `E-22` : ajouter l'assertion `sign > 0 || is_zero()` dans `toom_ooc.hpp`). En fusionnant la division finale `div_exact_odd_mag<D_odd>` + `punch_consumed_prefix` sur l'accumulateur + streaming `.fibc.tmp` + `SHA-NI`, **le mode `--format bin` ne paie aucun surcoût disque ni trafic par rapport à `--format sci` (`bin == sci`, `+0,00×`)**.

#### 3. Mode Nominal (`M2-A`) : Toom Incrémental `D_k * C(X)` sur `{6, 5, 4, 3, 2}` en Complément à Deux

Au lieu de matérialiser simultanément les $2k - 1$ sous-produits $v_i$ et les temporaires d'interpolation (cause des `3,00–4,25×` / `5,25×` `M0`, `E-15`), `M2-A` maintient **un unique accumulateur en complément à deux dans $\mathbb{Z}/2^{64 N_{\text{acc}}}\mathbb{Z}$** de taille $N_{\text{acc}} = 2kB + 1$ limbes (`1,00 S(N) + 8 o`, zéro `cmp_mag`, zéro tableau de signes, `35` bits de marge dans `__int128` même pour `D_6` où $\max|M_{j,i}| = 52\,920\,000$). Chaque $v_i$ est accumulé directement depuis RAM (`ram_leaf` obligatoire) puis détruit avant $v_{i+1}$, et la division finale se fusionne avec le dernier point $v_{\text{last}}$ :

- **`Karatsuba-2`** ($k = 2$, $3$ pts $\{0, 1, \infty\}$, $D_2 = 1$).
- **`Toom-3`** ($k = 3$, $5$ pts $\{0, +1, -1, -2, \infty\}$, $D_3 = 6 = 2^1 \cdot 3$, $3^{-1} \bmod 2^{64} = \text{0xaaaaaaaaaaaaaaab}$) `[VÉRIFIÉ]` `25/25` :
  - $6\,c_0 = [6,\; 0,\; 0,\; 0,\; 0] \cdot \mathbf{v}$ · $6\,c_1 = [3,\; 2,\; -6,\; 1,\; -12] \cdot \mathbf{v}$ · $6\,c_2 = [-6,\; 3,\; 3,\; 0,\; -6] \cdot \mathbf{v}$
  - $6\,c_3 = [-3,\; 1,\; 3,\; -1,\; 12] \cdot \mathbf{v}$ · $6\,c_4 = [0,\; 0,\; 0,\; 0,\; 6] \cdot \mathbf{v}$
- **`Toom-4`** ($k = 4$, $7$ pts $\{0, +1, -1, +2, -2, 1/2\text{ homog. }2^6 C(1/2), \infty\}$, $D_4 = 360 = 2^3 \cdot 45$, $45^{-1} \bmod 2^{64} = \text{0x4fa4fa4fa4fa4fa5}$) `[VÉRIFIÉ]` `49/49` :
  - $360\,c_0 = [360,\; 0,\; 0,\; 0,\; 0,\; 0,\; 0] \cdot \mathbf{v}$ · $360\,c_1 = [-720,\; -240,\; -80,\; 10,\; 6,\; 16,\; -720] \cdot \mathbf{v}$
  - $360\,c_2 = [-450,\; 240,\; 240,\; -15,\; -15,\; 0,\; 1440] \cdot \mathbf{v}$ · $360\,c_3 = [900,\; 540,\; -140,\; -20,\; 0,\; -20,\; 900] \cdot \mathbf{v}$
  - $360\,c_4 = [90,\; -60,\; -60,\; 15,\; 15,\; 0,\; -1800] \cdot \mathbf{v}$ · $360\,c_5 = [-180,\; -120,\; 40,\; 10,\; -6,\; 4,\; -180] \cdot \mathbf{v}$
  - $360\,c_6 = [0,\; 0,\; 0,\; 0,\; 0,\; 0,\; 360] \cdot \mathbf{v}$
- **`Toom-5`** ($k = 5$, $9$ pts $\{0, \pm 1, \pm 2, \pm 1/2, 3, \infty\}$, $D_5 = 12\,600 = 2^3 \cdot 1\,575$, $1575^{-1} \bmod 2^{64} = \text{0x6ffd663cca330997}$) `[VÉRIFIÉ]`.
- **`Toom-6`** ($k = 6$, $11$ pts $\{0, \pm 1, \pm 2, \pm 1/2, \pm 3, 1/3, \infty\}$, $D_6 = 1\,008\,000 = 2^7 \cdot 7\,875$, $7875^{-1} \bmod 2^{64} = \text{0x499914728ed701eb}$) `[VÉRIFIÉ]`.

**Division exacte mono-passe `LSW -> MSW`** (`div_exact_odd_mag<D, D_inv>`) : pour tout impair $D \in \{3, 5, 15, 45, 1575, 7875\}$, on parcourt $i = 0 \to n - 1$ avec $b_0 = 0$ :

$$\text{cur}_i = (x_i - b_i) \bmod 2^{64}, \quad q_i = (\text{cur}_i \cdot D^{-1}) \bmod 2^{64}, \quad b_{i+1} = \left\lfloor \frac{q_i D}{2^{64}} \right\rfloor + \mathbf{1}_{[x_i < b_i]}$$

et $b_n == 0 \iff D \mid X$ exactement (auto-détection d'une faute NVMe avec probabilité $1 - 1/D$).

**Formule exacte du pic `M2-A` (`ram_leaf`)** : $\kappa_{\text{inc}}([k_0, \dots, k_{d-1}]) = \kappa_0 \sum_{r=0}^{d-1} \prod_{j < r} k_j^{-1}$ ($\kappa_0 = 2{,}00$ `mul`, `1,50` `sq`), réduite à `2,00×` (`FULL_RAM(L>=1)`), `2,00 + 1/k_0 = 2,17×` (`HALF_RAM`), ou `2,00 + 2/k_0 = 2,33×` (`FULL_RAM(L>=2)`) grâce au cache RAM de `39 Gio`.

#### 4. Mode Compact (`M2-C`) : Racine Schoolbook `SB m×m` Fusionnée dans `diag_acc`

Lorsque le budget disque `C:` interdit `M2-A` (ex. `F(2,42T)` sous `412 Gio`), `M2-C` découpe la racine en $m \times m$ blocs (`SB2x2`, optionnel `SB3x3`) et évalue les produits partiels diagonale par diagonale `LSW -> MSW` directement dans `diag_acc` en libérant par `PUNCH_HOLE` les tranches mortes de `A` et `B` dès la diagonale médiane franchie :

$$\kappa_{\text{SB}(m)}([k_1, \dots]) = 1{,}50 + \frac{1}{2m} + \sum_{r \ge 2} \frac{2}{m \prod_{j=1}^{r-1} k_j}$$

soit **`1,75×`** en `SB2x2 + FULL_RAM(L>=2)` (`2T` `282,9 Gio`, `2,42T` `342,3 Gio`) et **`1,83×`** en `SB2x2 + HALF_RAM(acc_L2)` (`4T` `592,7 Gio`).

| Méthode / Chaîne (`leaf_limbs = 4 096`, `ext4`, `ASan/UBSan` `0` err.) `[MESURÉ]` | `Peak/S` mesuré | Théo. | `TotalRW/S` | Feuilles | Verdict `M2` |
|---|---:|---:|---:|---:|---|
| `M0 toom_ooc [4]` / `[4, 4]` `mul` (`punch=1`) | **`4,250×`** / **`4,250×`** | `4,250×` | `33,02×` / `98,62×` | `7` / `49` | Réf. `M0` (`E-15`/`E-16`) |
| `M2-A Inc [4]` `sq` / `mul` (`ram_leaf`, `sci == bin`) | **`1,519×`** / **`2,031×`** | `1,50` / `2,00` | `15,53×` / `18,28×` | `7` | Nominal 1 niveau |
| `M2-A Inc [6]` / `[6, 5]` `mul` (`ram_leaf`, `sci == bin`) | **`2,003×`** / **`2,340×`** | `2,00` / `2,333` | `29,86×` / `89,64×` *(0G RAM)* | `11` / `99` | **Retenu (Nominal `M2-A`)** |
| **`M2-C FUSED SB2x2 + [4]` / `SB2x2 + [4, 4]`** | **`1,766×`** / **`2,010×`** | `1,75` / `2,00` | `41,05×` / `121,44×` | `28` / `196` | **Retenu (Compact `M2-C`)** |
| **`M2-C FUSED SB3x3 + [4]`** | **`1,673×`** | `1,667×` | `60,06×` | `63` | Optionnel ultra-compact |
| `M2-B 2-Sq ((A+B)^2-(A-B)^2)/4` (`[4, 4]`) | `2,389×` | `2,375×` | `103,31×` | `98` | **Écarté** (`2×` feuilles) |
| `M2-D RNS 1-premier-à-la-fois` (`15k`) | `4,045×` | `4,000×` | `10,03×` *(hors Bailey)* | `3×NTT` | **Écarté** (`>= 4×` pic) |

#### 5. Exigence `M2` sur `SolveOptimalToomChain` (Coût Total & Ordre Décroissant)

Les campagnes PoCs (§2.3) imposent deux évolutions normatives de [`SolveOptimalToomChain`](internal/sysinfo/probe.go#L318-L389) (et son miroir `toom_ooc.hpp`, bornes alignées `E-17b`) :
1. **Ordre d'arité décroissant strict (`k_0 >= k_1 >= ...`)** sur `{6, 5, 4, 3, 2}` : à nombre de feuilles égal, `[4, 2]` (`2,526×`) bat `[2, 4]` (`3,029×`), et `[6, 5]` (`2,340×`) maximise la part de sous-arbres absorbés dans le cache RAM `39 Gio`.
2. **Fonction objectif coût total `T_GPU + T_NVMe` sous contraintes `RAM_tot <= RAMAvail - 6 Gio` et `PeakDisk <= physFree - 35 Gio`** (et non le seul compte de feuilles GPU) : évite les régressions non monotones comme `F(4T)` où `[6, 6, 3]` + `[6, 3, 3]` débordait `HALF_RAM` (`353,5 m`) alors que `[6, 5, 4]` + `[6, 5, 2]` tombe à **`~293 m @ 3 Go/s / ~184 m @ 5 Go/s`** `[PROJETÉ]`.

### 4.5 Formateur Scientifique O(1) à 61 Niveaux, `bitlen` 128 bits Exact & Milestone DAG

#### 1. Formateur scientifique O(1) à 61 niveaux (`768` bits dirigés, `0` `float64`)

Implémenté en miroir Go ([`internal/fibc/sci61.go`](internal/fibc/sci61.go)) et C++20 ([`engines/common/sha256_sci61.hpp`](engines/common/sha256_sci61.hpp#L208-L594)), `sci61` formate tout $F(N)$ ($\text{bitlen} \le 2^{61}$) avec $P \in [1, 34]$ (défaut `7`) en arrondi IEEE 754 *half-to-even* à partir d'au plus `8` limbes hauts (`top_limbs`, `512` bits) et de deux tables dirigées `invPow10Lo/Hi[0..60]` en flottants `768` bits (`12 × 64` bits, `> 250` bits de garde au-delà de la troncature, $P_{\text{ambiguïté}} < 10^{-100}$). *(Correctifs `M1` : aligner les 4 gardes d'entrée de `format_scientific_61` C++20 dont `top_limbs.empty()` et `bitlen <= 2^61` [`E-17b`/`E-22`], et passer `exact_in = (skipped_limbs == 0)` en cas de chevauchement de décade.)*

#### 2. Formule exacte `bitlen(F(N))` en virgule fixe 128 bits (`SEC-CERT-02`, `[VÉRIFIÉ]` & `[MESURÉ]`)

L'approximation `EstimateBitlen` en `float64` (`probe.go:273-279`) dérive de `+1` bit dès $10^{16}$, `-1` à $10^{17}$, **`-84` bits à $10^{18}$** et `-21` bits à $2{,}5 \times 10^{18}$ — elle est **strictement interdite pour `SEC-CERT-02`**. Pour tout $0 \le N \le 2{,}5 \times 10^{18}$, `ExactBitlen(N)` traite les cas triviaux (`0 -> 0`, `1,2 -> 1`, `3 -> 2`), puis évalue $\lfloor N\log_2\varphi - f_5 \rfloor$ où $f_5 = \frac{1}{2}\log_2 5 - 1$ en virgule fixe 128 bits sans allocation (**`1,18 ns/op`** `[MESURÉ]` en Go) :

```go
const (
    log2PhiHi          uint64 = 0xb1b9d68a8e53425d
    log2PhiLo          uint64 = 0xe48fc7426f0c4428
    fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
    fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a
)
// ExactBitlen(n >= 4):
p2, p1 := bits.Mul64(n, log2PhiHi)
q1, q0 := bits.Mul64(n, log2PhiLo)
w1, c1 := bits.Add64(p1, q1, 0)
w2 := p2 + c1
_, b0 := bits.Sub64(q0, fracHalfLog2FiveLo, 0)
_, b1 := bits.Sub64(w1, fracHalfLog2FiveHi, b0)
return w2 - b1
```

**Preuve exhaustive `[VÉRIFIÉ]`** : par réseau unimodulaire des convergents de fraction continue de $\log_2 \varphi$ (`49 997` candidats $|\text{err}| \le 10^{-14}$ énumérés sur $[4, 2{,}5 \times 10^{18}]$), l'unique pire indice global est $N^* = 2\,408\,300\,925\,696\,033\,696$ ($|\text{err}| = 2{,}901\,323 \times 10^{-20} \approx 2^{-64{,}90}$), face à une erreur maximale de la formule 128 bits de $9{,}423\,715 \times 10^{-22} \approx 2^{-69{,}85}$, garantissant une **marge de sécurité prouvée de `30,79×` (`4,94` bits)** et **`0` erreur** sur tout le domaine.

#### 3. Milestone DAG multi-cibles (`internal/dag/planner.go`)

Pour `list <N1,N2,...>`, [`dag.BuildPlan`](internal/dag/planner.go#L58-L168) trie et déduplique les cibles avec table de projection `TargetNodeIDs`, en appliquant les opérateurs par ordre de priorité : (1) `SMALL` ($n \le 93$), (2) `ADD_DELTA` ($d \in [1, 64]$, $O(L)$ zéro NTT), (3) `TRIPLE` ($k = n/3$ existant), (4) `DOUBLE` / `DOUBLE_ADD1` (`2` carrés Takahashi-GMP en `M1`), avec calcul exact de `RefCount`, `FreeParents` et `PeakLiveNodes` (`E-10` : exécuter le DAG en $\mathcal{R}_1$ et côté worker en `M1`).

---

## 5. Protocole IPC JSONL `v4` & Attestation Cryptographique `TitanCert v1 / v1.1`

### 5.1 Canal de Contrôle IPC JSONL `v4` & Séquence Commit-Then-Challenge

En $\mathcal{R}_2/\mathcal{R}_3$, l'orchestrateur Go (`internal/protocol`) pilote le worker natif (`fibtitan-cpu` ou `fibtitan-cuda`) en conservant l'autorité d'entropie, de validation, de re-dérivation `sci61`, de scellement et de publication atomique :

1. **Exécution directe sans shell (`SEC-EXEC-01`)** : chemin absolu vérifié par `os.Stat`, liste blanche AST (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`, `E-07`/`E-20`), `cmd.Stderr` capturé dans un tampon circulaire borné `<= 64 Kio` (`E-19`).
2. **Cadrage strict JSONL `v4` (`MaxLineBytes = 4 096`)** : lecture bornée par `io.LimitReader(r, MaxLineBytes + 1)` (`E-12`), `"protocol_version": 4` obligatoire ; toute violation ou erreur handshake tue immédiatement le worker (`cmd.Process.Kill()`) avant `cmd.Wait()` (`E-12`).
3. **Charges massives hors IPC** : en `--format bin`, Go crée `.fibtitan-*.fibc.tmp` dans le dossier cible et passe `output_tmp_path` dans `INIT`.

```mermaid
sequenceDiagram
    autonumber
    participant Go as Orchestrateur Go - internal/protocol
    participant RNG as CSPRNG - crypto/rand
    participant W as Worker Natif - fibtitan-cpu ou fibtitan-cuda
    participant FS as NVMe Local - .fibc.tmp vers .fibc

    Note over Go,FS: Préparation optionnelle (--format bin) — création de .fibtitan-*.fibc.tmp
    Go->>W: INIT (protocol_version=4, mode, targets, format, sci_precision, spill_dir, leaf_limbs, regime, ram_budget_bytes, compact_mode, merkle_chunk_bytes, punch_hole, keep_checkpoints, threads)

    loop Pour chaque cible item_index = 0 .. len(targets)-1 (indice N)
        opt Télémétrie asynchrone non bloquante
            W-->>Go: PROGRESS (phase, step, total_steps, elapsed_ms)
        end
        Note over W,FS: Calcul F(N) (2-carrés V3 + Lucas 1-prod), témoins Cassini + mod (M1, M2), fusion .fibc.tmp + SHA-NI + Merkle opt-in
        W->>Go: COMMIT_ITEM (item_index, n, engine, regime, bitlen, limbs, fibc_sha256, boundary_sha256, low_limbs, top_limbs, sci, parent_cassini_ok, step_mod_ok, merkle_root_sha256?)

        Note over Go: Valide bitlen 128b, témoins, boundary_sha256, low_limbs et re-dérive sci61 O(1)
        Go->>RNG: DrawChallengePrimes(K dans 16..32, défaut 16 strict) APRÈS COMMIT_ITEM
        RNG-->>Go: primes[0..K-1] dans [2^62, 2^63) hors ForbiddenPrimes[42]

        Go->>W: CHALLENGE_ITEM (protocol_version=4, item_index, primes[0..K-1])
        Note over W: Réduction linéaire LSW->MSW sur F(N) engagé (ou .fibc.tmp en bin), puis libération
        W->>Go: PROOF_ITEM (protocol_version=4, item_index, residues[0..K-1])

        Note over Go: Vérifie residues[j] == FastDoublingModUint64(N, primes[j]) et scelle TitanCert v1/v1.1 (+ Ed25519 opt-in)
    end

    W->>Go: DONE (protocol_version=4, items_completed, peak_disk_bytes, ram_peak_bytes)
    Note over Go,W: Fermeture stdin, purge 100% SlabFile/temp/ckpt (D-08) et attente cmd.Wait() == 0
    opt Si --format bin opt-in (output_tmp_path actif)
        Go->>FS: verifyCommittedFIBCFile(.fibc.tmp) en O(1) RAM (SHA256 + BoundarySHA256 + Merkle opt-in)
        Go->>FS: os.Rename(.fibtitan-*.fibc.tmp, FinalOutputPath)
    end
```

| Message | Direction | Champs normatifs (`protocol_version: 4` sur tous) | Sémantique & validation |
|---|---|---|---|
| `INIT` | Go $\to$ Worker | `mode`, `targets`, `format`, `sci_precision`, `punch_hole`, `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode` ; optionnels : `output_tmp_path`, `spill_dir`, `threads`, `merkle_chunk_bytes`, `checkpoint_dir`, `resume_path`, `keep_checkpoints`, `dag` | Émis 1 fois à l'ouverture (`E-09`/`E-10`, `D-08`). |
| `PROGRESS` | Worker $\to$ Go | `phase`, `step`, `total_steps`, `elapsed_ms` | `0..*` occurrences, journalisées sur `stderr` hors `-q`. |
| `COMMIT_ITEM` | Worker $\to$ Go | `item_index`, `n`, `engine`, `regime`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs` (`<=8`), `top_limbs` (`<=8`), `sci`, `parent_cassini_ok`, `step_mod_ok` ; opt. `merkle_chunk_bytes`, `merkle_root_sha256` | Fige le résultat **avant** connaissance des premiers de défi. |
| `CHALLENGE_ITEM` | Go $\to$ Worker | `item_index`, `primes` (`uint64[16..32]`, défaut `16` strict) | Émis uniquement si toutes les validations pré-défi réussissent. |
| `PROOF_ITEM` | Worker $\to$ Go | `item_index`, `residues` (`uint64[16..32]`) | `residues[j] = F(n) mod primes[j]` sur l'entier engagé. |
| `DONE` | Worker $\to$ Go | `items_completed` (`== len(targets)`), `peak_disk_bytes`, `ram_peak_bytes` (opt.) | Clôture de session après purge intégrale des `SlabFile` (`live_bytes == 0`, `D-08`) + statistiques de pic `SlabDiskTracker` / `VmHWM`. |
| `ERROR` | Worker $\to$ Go | `message` | Avorte l'automate (`ExitRuntimeIO = 4` `ARC-07`), tue le worker (`E-12`), supprime `.fibc.tmp` et purge les `SlabFile` (`D-08`). |

### 5.2 Banque Interactive Stricte (`16..32` Premiers de 63 Bits) & Primalité Déterministe

Décision actée **`D-04`** (ex-`Q-04`, fermeture `E-08`) : le plancher résiduel de `8` premiers est définitivement retiré ; la plage normative est strictement **`16..32` premiers de 63 bits** (`16` par défaut) :

- **Domaine 63 bits strict** : $p_j \in [2^{62}, 2^{63})$, garantissant entropie maximale et absence de débordement d'addition ($2 p_j \le 2^{64} - 2$).
- **Échantillonnage CSPRNG sans remise** (`crypto/rand.Reader` par rafales de `512 o`) excluant les **`42` `ForbiddenPrimes`** ([`oracle.go`](internal/oracle/oracle.go#L62-L105) : `39` premiers NTT/contrôle hérités + `StepWitnessPrimeM1 = 2^63 - 25` + `StepWitnessPrimeM2 = 2^62 - 57` + `2^64 - 59`).
- **Primalité 100 % déterministe sur 64 bits (`IsPrime64`)** : pré-crible sur les `15` premiers impairs `3..53`, puis Miller-Rabin en `bits.Mul64`/`bits.Div64` (`0` alloc) sur la base de **Sinclair-7** : $\{2,\; 325,\; 9\,375,\; 28\,178,\; 450\,775,\; 9\,780\,504,\; 1\,795\,265\,022\}$.

### 5.3 Preuve Quantitative contre les Collisions Accidentelles

Pour une corruption involontaire $\Delta = |\tilde{F} - F(N)| \in [1, 2^B)$ survenue dans un worker honnête avant `COMMIT_ITEM`, le nombre maximal de diviseurs premiers dans $\mathcal{P} = (\mathbb{P} \cap [2^{62}, 2^{63})) \setminus \text{ForbiddenPrimes}$ ($|\mathcal{P}| \ge 1{,}057 \times 10^{17}$ par Dusart `[VÉRIFIÉ]`) est $m_{\max}(N) = \lfloor B / 62 \rfloor$. À $N = 10\text{T}$ ($B = 6\,942\,419\,136\,306$ bits, $m_{\max} = 111\,974\,502\,198$, ratio $\le 1{,}0594 \times 10^{-6}$) :

$$P_{\text{miss}}(N, k) = \frac{\binom{m_{\max}}{k}}{\binom{|\mathcal{P}|}{k}} \le \left(\frac{m_{\max}}{|\mathcal{P}|}\right)^k \implies \begin{cases} P_{\text{miss}}(10\text{T},\; 16) \le \mathbf{2{,}5 \times 10^{-96}} \approx 2^{-317{,}6} \ll 2^{-256} \\ P_{\text{miss}}(10\text{T},\; 32) \le \mathbf{6{,}3 \times 10^{-192}} \approx 2^{-635{,}1} \end{cases}$$

La marge supérieure à SHA-256 ($< 2^{-256}$) est tenue jusqu'à **`N ≈ 160 T`** à `k = 16` et **`N ≈ 37 P`** à `k = 32` `[VÉRIFIÉ]` (elle vaut uniquement pour les fautes accidentelles, jamais contre un adversaire, §5.5).

### 5.4 Double Engagement, Re-Dérivation Go, Scellement & Extension Rétrocompatible `TitanCert v1.1` (Merkle + Ed25519)

1. **Double engagement pré-défi** : `fibc_sha256` (sur les `24 + 8L` octets de la trame `"FIBC"` v1) et `boundary_sha256` sous `"FIBTITAN-BOUNDARY-V1"` scellant `(n, bitlen, L, low_limbs[<=8], top_limbs[<=8])`, avec contrôle de recouvrement si $0 < L < 16$ et contrôle direct des limbes si $L \le 8$.
2. **Re-dérivation Go & contrôles `SEC-CERT-02`** : avant tout tirage, Go vérifie `n <= MaxSupportedIndex`, `bitlen == ExactBitlen(n)` (virgule fixe 128 bits, §4.5), `low_limbs == F(n) mod 2^(64·w)`, `bits.Len64(top_limbs[last])`, l'encadrement de Binet sur `top_limbs`, `parent_cassini_ok`, `step_mod_ok`, et re-dérive `sci` via `sci61`.
3. **Scellement `cert_sha256` & Rétrocompatibilité stricte `TitanCert v1 -> v1.1`** :
   - **Mode `v1` (défaut sans extension)** : émet `"cert_version": "titancert-v1"` scellé sous `"FIBTITAN-CERT-V1"`, **octet-identique** à `M0` (rappel normatif `oracle.go:409` : `sci_precision` est encodé en chaîne ASCII via `writeStr(strconv.Itoa(c.SciPrecision))`).
   - **Mode `v1.1` (dès activation de Merkle `--merkle-chunk`, de la signature Ed25519 `--sign-key`, ou des statistiques d'exécution `D-08` ; décisions `D-03` & `D-08`)** : émet `"cert_version": "titancert-v1.1"`, scellé sous `"FIBTITAN-CERT-V1.1"` incluant `merkle_chunk_bytes` (`uint64` LE), `merkle_root_sha256` (`writeStr`) et les quatre statistiques d'exécution entières (`peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `local_cu_cost` en `uint64` LE, `0` flottant ; modélisées en Go par `*uint64` avec `omitempty`, donc **toujours sérialisées explicitement — y compris à `0` — dès que `cert_version == "titancert-v1.1"`** et omises en `titancert-v1`) dans le transcript `cert_sha256`. Ainsi, après libération intégrale du disque temporaire (`D-08`), le seul fichier léger `.cert.json` (`<= 4 Kio`) préserve à la fois l'attestation mathématique et toutes les statistiques du calcul.
   - **Contrôles *fail-closed* de `verify`** : accepte `titancert-v1` et `titancert-v1.1`, impose `len(challenge_primes) ∈ [16, 32]`, **rejette toute paire incomplète** (`merkle_chunk_bytes` sans `merkle_root_sha256` ou `ed25519_pubkey` sans `ed25519_sig`, et réciproquement) et **interdit tout champ `v1.1` lorsque `cert_version == "titancert-v1"`**.
4. **Arbre Merkle par blocs `.fibc` (RFC 6962, immunisé CVE-2012-2459)** :
   - Découpage des `24 + 8L` octets de `.fibc` en blocs de `merkle_chunk_bytes` (puissance de 2 dans `[1 Mio, 64 Mio]`, **défaut recommandé `16 Mio = 16 777 216`**) ; promotion droite sans duplication de feuille :
     - Feuille : $\text{SHA256}(\texttt{"FIBTITAN-MERKLE-LEAF-V1"} \;\|\; \operatorname{LE}_{64}(\text{idx}) \;\|\; \operatorname{LE}_{64}(\text{len}) \;\|\; \text{chunk})$
     - Nœud interne : $\text{SHA256}(\texttt{"FIBTITAN-MERKLE-NODE-V1"} \;\|\; L \;\|\; R)$
   - **Empreinte et performances `[MESURÉ]`** : à `4,4T` (`381,83 Go`, `22 760` blocs de `16 Mio`, profondeur `15`), la pile streaming séquentielle occupe **`448 o`** (`14 × 32 o` ; en hachage parallèle, un tampon transitoire distinct de `16 Mio/thread` est alloué), le pliage final prend **`2,58 ms`**, le double calcul linéaire + Merkle parallèle ajoute **`< 0,5 %`** sur flux NVMe (`+1,47 %` sur flux RAM `4,26 Go/s`), et une preuve d'inclusion d'un bloc pèse **`480 o`** vérifiés en **`~7,3 ms`** (`~11 600×` plus rapide qu'un scan complet `~85 s`).
5. **Signature optionnelle Ed25519 (`SEC-CERT-03`, `crypto/ed25519`, `0` dépendance)** :
   - Signe $\texttt{"FIBTITAN-SIG-V1"} \;\|\; \text{pubkey}_{32\text{B}} \;\|\; \text{cert\_sha256}_{32\text{B}}$ (liant la clé publique contre toute substitution).
   - Performances `[MESURÉ]` : `GenerateKey = 11,14 µs`, **`Sign = 13,57 µs`**, **`Verify = 29,89 µs`**.
   - **Gestion des clés (`D-03`)** : en local, clé privée opt-in `--sign-key <path>` stockée hors dépôt (`0600` POSIX / ACL restreinte Windows, `*.key`/`*.pem` ajoutés à `.gitignore` `E-20`) ; en `M3` Colab, **clé éphémère en RAM de session** dont la `pubkey` est publiée sur le canal de contrôle à l'ouverture de session puis vérifiée localement au rapatriement.
6. **Publication atomique post-`DONE` & `cmd.Wait() == 0`** : en mode `bin`, `verifyCommittedFIBCFile` relit `.fibc.tmp` en $O(1)$ RAM (SHA-256 + `BoundarySHA256` + `merkle_root_sha256` si actif) avant `os.Rename`.

### 5.5 Schéma JSON Annoté `TitanCert v1.1` (`<= 4 Kio`) & Modèle de Menace

Mesuré dans le pire cas (`4,4T`, `P = 34`, `8 + 8` limbes max, indenté) `[MESURÉ]` : **`2 240 o`** (`k = 16`, `+365 o` vs `v1`) et **`3 040 o`** (`k = 32`) ; avec les quatre statistiques d'exécution `v1.1` (`peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `local_cu_cost`, `~120 o` additionnels `[DÉRIVÉ]`), l'empreinte totale reste **`~2 360–3 160 o <= 4 096 o` (`<= 4 Kio`, `< 1` page NVMe)** — **seul artefact persistant sur disque par défaut (`D-08`, `0 o` de données de calcul)**. Ci-dessous un exemple annoté pour `F(94)` illustrant les champs de base `v1`, les quatre statistiques d'exécution `v1.1` (`*uint64`, émises explicitement y compris à `0` en `titancert-v1.1`) et les champs cryptographiques optionnels `v1.1` (`omitempty`) :

```json
{
  "cert_version": "titancert-v1.1",
  "protocol_version": 4,
  "engine": "inproc",
  "regime": "R1",
  "n": 94,
  "bitlen": 65,
  "limbs": 2,
  "fibc_sha256": "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc",
  "boundary_sha256": "9d7e786dac78f7d0c8fc05421579cf91f5d8336493b241d63242538a6f130b66",
  "low_limbs": [1293530146158671551, 1],
  "top_limbs": [1293530146158671551, 1],
  "sci": "1.974027e+19",
  "sci_precision": 7,
  "parent_cassini_ok": true,
  "step_mod_ok": true,
  "challenge_primes": [4892309288323045241, 6326357672723540173, "... (16..32 premiers 63b distincts)"],
  "residues": [171037066576042203, 761201201697602648, "... (16..32 résidus F(n) mod p_j)"],
  "peak_disk_bytes": 0,
  "ram_peak_bytes": 65536,
  "elapsed_ms": 1,
  "local_cu_cost": 0,
  "merkle_chunk_bytes": 16777216,
  "merkle_root_sha256": "<optionnel v1.1 : 64 hex RFC 6962>",
  "cert_sha256": "<64 hex SHA-256 du transcript FIBTITAN-CERT-V1 ou V1.1>",
  "ed25519_pubkey": "<optionnel v1.1 : 64 hex>",
  "ed25519_sig": "<optionnel v1.1 : 128 hex sur FIBTITAN-SIG-V1 || pubkey || cert_sha256>"
}
```

*(Note d'intégration Cockpit `E-18` : les champs `uint64` dépassant $2^{53} - 1$ sont encodés en nombres JSON sur le contrat CLI Go et doivent être ré-encodés en chaînes `json:"...,string"` par l'adaptateur REST `M3` pour le frontend JavaScript.)*

#### Modèle de menace & limites de `TitanCert v1 / v1.1`

> [!CAUTION]
> **Limite fondamentale (reproductible en `~80 ms` `[MESURÉ]`) :** Une attestation JSON pour `F(10^12)` peut être fabriquée hors ligne sans calculer `F(10^12)` en dérivant `bitlen`/`top_limbs` par Binet étendu (`>= 600` bits), `low_limbs` et `16` résidus par doublement modulaire $O(\log N)$, puis en scellant un `fibc_sha256` arbitraire.

| Scénario de menace ou faute | Détecté ? | Portée exacte |
|---|---|---|
| Faute accidentelle (DRAM/VRAM/NVMe, bug Toom/Garner) dans un worker honnête avant `COMMIT` | **Oui**, $P_{\text{miss}} \le 2{,}5 \times 10^{-96}$ à `16` premiers | Les résidus sont réduits sur la valeur réellement engagée. |
| Divergence passe de hachage vs passe de réduction | **Oui en `bin`** (`verifyCommittedFIBCFile`) ; **en `sci`/`none` après `E-02`** | `M1` : passe unique côté worker alimentant SHA-256 et réductions. |
| Worker malveillant ou `.cert.json` fabriqué hors ligne sans signature | **Non** | $F(N) \bmod p$ se calcule en $O(\log N)$ ; Ed25519 (`SEC-CERT-03`) prouve **qui** a mené le défi, pas l'exactitude à un tiers. |
| Fichier `.fibc` altéré vérifié par `fibtitan verify <fichier>` (ou preuve Merkle de bloc) | **Oui (preuve de bout en bout)** | Go tire des premiers frais et réduit lui-même les octets du `.fibc` (et valide la racine Merkle `v1.1`). |

---

## 6. Ingénierie Système Out-of-Core (`SlabFile`), Checkpointing `M2`, CUDA `sm_120`, Cockpit & Colab `M3`

### 6.1 Sous-Système `SlabFile`, `io_uring`, Comportement VHDX WSL2 & Sonde `statfs("/mnt/c")`

#### 1. Abstraction RAII `SlabFile` / `SlabBigInt` & Chemin I/O Optimal `io_uring`

Les dalles temporaires ([`engines/common/slab_file.hpp`](engines/common/slab_file.hpp), `<spill_dir>/.fibtitan_slab_<pid>_<id>.bin`, permissions `0600`, `O_CLOEXEC`, `move-only` RAII avec `unlink` inconditionnel dans `~SlabFile()`) basculent automatiquement de `std::vector<u64>` vers disque dès que la taille dépasse le seuil RAM. Les correctifs `M1` (`E-17b`, §4.4) ajoutent `static std::atomic<u64> fallback_id{1}`, la distinction `w < 0` / `w == 0` sur `pwrite`, `static_assert(sizeof(off_t) >= 8)`, `write_limbs_at` et `punch_range`.

Les mesures PoC sur WSL2 noyau `6.18.58` (`2 Gio` pseudo-aléatoires incompressibles, Go/s SI) `[MESURÉ]` établissent le chemin I/O normatif :

| Mode I/O (`ext4` WSL2 `6.18.58`, `2 Gio`) `[MESURÉ]` | Taille bloc | Écriture soutenue | Lecture froide | R+W simultané (profil Toom) | Recommandation `FibTitan` |
|---|---|---:|---:|---:|---|
| Bufferisé `pread`/`pwrite` + `POSIX_FADV_DONTNEED` | `512 Kio..4 Mio` | `1,39–1,60` (`fsync`) / `1,87–1,94` (`DONTNEED`) | `4,19–4,94` | `2,29–2,77` (`RW_2T`) | **Repli portable `M1`** (tout noyau Linux) |
| `O_DIRECT` synchrone (`QD=1`) | `512 Kio` | `0,69` | `0,98` | `0,70–1,08` | **À proscrire** (surcoût VM-exit Hyper-V) |
| `O_DIRECT` synchrone (`QD=1`) | `4 Mio` | `1,65` | `2,84` | `2,59` (`RW_2T`) | Secours sans `io_uring` |
| **`io_uring` (`SYS_io_uring_setup`, `0` dép. `liburing`) + `O_DIRECT` + `fallocate` roulant** | **`2 Mio`, `QD=16`** | **`3,42` (`fdatasync`)** | **`5,15–5,95`** | **`5,17` (`2,59 R + 2,59 W`)** | **Chemin optimal `M2`** (`0` pollution page cache) |

**Garde-fou `M2`** : en flux avec `PUNCH_HOLE` glissant, préallouer par **fenêtres roulantes de `64–256 Mio`** (jamais `1,00 S(N)` d'avance) afin de ne pas gonfler artificiellement `peak_disk_bytes` ; repli transparent sur `pread`/`pwrite` + `DONTNEED` si `io_uring_disabled != 0`.

#### 2. Comportement mesuré du VHDX WSL2 & `FALLOC_FL_PUNCH_HOLE` (`R-01`)

Le montage `ext4` WSL2 actif est `rw,relatime,discard` (`discard_granularity = 1 Mio`, `discard_max = 4 Gio`) et `ext4.vhdx` possède l'attribut Windows `SparseFile` actif `[MESURÉ]` :
- Un `fallocate(FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE)` de `4,000 Gio` ramène `st_blocks` à `0` en `131,70 ms` et restitue **`-3,809 Gio` (`95,2 %`)** sur `C:` en `~1 s` via SCSI UNMAP ; un second fichier de `4 Gio` réutilise les extents sans augmenter `VHDX_Log` (`+0 o`), et un streaming glissant `4 -> 4 Gio` maintient `peak_live = 4,000 Gio` (`1,00×`).
- **Exigence `M2`** : regrouper les appels `punch_consumed_prefix` en multiples de **`4–16 Mio`** (alignés sur `discard_granularity = 1 Mio`, au lieu de `512 Kio`).
- **Caveat conservateur** : la mesure a montré que le VHDX initial détenait `~109 Gio` d'anciens blocs non trimmés (`C_Free` passant de `447,0` à `480,5 Gio` après campagne) ; le PRD maintient prudemment **`~412 Gio` (`447 − 35`)** comme plancher garanti du Profil A, et documente `wsl --manage <distro> --set-sparse true` pour les postes dont `SparseFile` serait inactif.

#### 3. Garde-fou *fail-closed* `statfs("/mnt/c")` sous WSL2 (`E-04`) & Rejet FS dangereux (`EF-11`)

Sous WSL2, `statfs("/tmp")` retourne la taille virtuelle du VHDX (`939,543 Gio` `[MESURÉ]`), alors que `statfs("/mnt/c")` retourne exactement l'espace libre physique de `C:` (`480,528 Gio` concordant à `590 Kio` près avec `(Get-PSDrive C).Free` `[MESURÉ]`). Le design normatif *fail-closed* (`0` shell, `0` dép.) est :
- **`probe_unix.go`** : si `/proc/version` contient `microsoft`/`wsl` et que le montage le plus long de `spillDir` dans `/proc/mounts` est `ext4` (VHDX, supposé hébergé par défaut sur `C:\`), localiser le montage `9p` (`aname=drvfs`) de `C:\` (`/mnt/c`) et poser `physFree = min(statfs(spillDir), statfs("/mnt/c"))` ; si `spillDir` réside sur un montage `9p` (ex. `/mnt/d`), utiliser `statfs(spillDir)`. Si `/mnt/c` est inaccessible ou `physFree == 0`, échouer *fail-closed* avec `ErrInsufficientDiskBudget` (code **`4` `ARC-07`**).
- **`probe_windows.go` (`E-03`)** : via `syscall.NewLazyDLL("kernel32.dll")` (`GetDiskFreeSpaceExW`, `GlobalMemoryStatusEx`, `GetVolumeInformationW`, `0` dép. tierce), avec arrêt de boucle `filepath.Dir` lorsque `parent == probePath`.
- **`IsUnsafeSpillPath`** : rejette immédiatement (`ErrSpillFilesystemRejected`, code **`4` `ARC-07`**) `FAT32`/`vfat`/`msdos` (plafond `4 Gio`) et les montages Google Drive (`G:\`, `/mnt/g`, `fuse.drivefs`).

#### 4. Libération intégrale post-calcul & Zéro empreinte disque persistante par défaut (`D-08`)

Conformément à la décision **`D-08`** (`EF-01`, `ENF-09`), tout l'espace disque temporaire mobilisé pendant un calcul $\mathcal{R}_3$ (`40–828 Gio` transitoires) obéit à une politique stricte de restitution totale :
- **Pendant le calcul** : chaque dalle morte subit `fallocate(FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE)` (`4–16 Mio`) puis `unlink()` immédiat (`~SlabFile()` RAII) ; l'accumulateur final $F(N)$ est troué et détruit dès l'émission de `PROOF_ITEM` en mode `--format sci` / `none`.
- **En sortie de calcul (succès, erreur, `--timeout` ou `SIGINT`/`SIGTERM`)** : `100 %` des `SlabFile` (`.fibtitan_slab_<pid>_*.bin`) et fichiers `.tmp` (`.fibtitan-*.fibc.tmp`, `*.cert.json.tmp`, `checkpoint.json.tmp`) sont supprimés par `unlink()`, et les extents NVMe sont restitués à l'OS (`ext4 discard` / SCSI UNMAP sur `ext4.vhdx` `SparseFile` sous WSL2, `95,2 %` restitués en `~1 s` `[MESURÉ]`).
- **Empreinte résiduelle nette par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`)** : **`0 o` dans `--spill-dir`**, **`0 o` dans `--checkpoint-dir` après succès** (§6.2) et **`<= 4 Kio` au total** pour les seules statistiques et l'attestation `TitanCert v1.1` (`0 o` de données de calcul). La persistance sur disque du binaire complet `.fibc` (`--format bin -o <path>`) demeure **strictement opt-in**.

### 6.2 Checkpointing & Reprise sur Panne Opt-In (`--checkpoint-dir` / `--resume`, `M2`)

Décision actée (`EF-13`, `D-03`, `D-08`) : le checkpointing est strictement **opt-in** (`0 o` d'impact si les drapeaux sont absents), protège les campagnes longues ($\mathcal{R}_3$) contre une coupure d'alimentation, une réinitialisation WDDM ou une expiration `--timeout`, et **purge automatiquement ses trames dès la réussite complète du calcul** :

1. **Frontières de doublement et impact exact sur le budget disque transitoire (`[VÉRIFIÉ]` sur tableau §3.3)** :
   - **`m = floor(N/2)`** *(juste avant le pas final de Lucas, `~38–48 %` du temps mur acquis en 2-carrés)* : en Mode Nominal `M2-A` (`Toom incrémental`), lire `state_a.fibc` et `state_b.fibc` en lecture seule coûte **`+0,00× S(N)`** au pic final (car `A` et `B` restent intacts jusqu'au dernier point : `1T` = `161,6 Gio`, `1,5T` = `262,7 Gio`, `2T` `[6,5,2]` = `350,2 Gio <= 412 Gio`, `sci` et `bin`). En Mode Compact `SB2x2`, conserver `A, B` sans `PUNCH_HOLE` remonte le pic de `1,75× -> 2,00×` (**`+0,25× S(N)`**, soit `2T` = `323,3 Gio <= 412 Gio`, `2,42T` = `391,2 Gio <= 412 Gio`).
   - **`m = floor(N/4)`** *(`~15–20 %` du temps mur acquis)* : surcoût strictement additif **`+0,50× S(N)`** si le checkpoint partage le même volume que `--spill-dir`.
   - **`--checkpoint-policy auto|half|quarter|all`** (défaut `auto`) : sélectionne la dernière frontière sûre tenant dans le budget pré-vol (`physFree - 35 Gio`) et remplace atomiquement le checkpoint précédent.
2. **Format atomique (`fibtitan-ckpt-v1`) & sécurité chemin** :
   - Trois fichiers dans `--checkpoint-dir` (rejet `IsUnsafeSpillPath`, permissions `0700`/`0600`, ouverture `O_NOFOLLOW` + vérification `Lstat` anti-lien symbolique `CKP-BE-03`, verrou exclusif `.fibtitan.lock`) : deux trames `"FIBC"` v1 (`state_a.fibc`, `state_b.fibc`) et un manifeste JSON `checkpoint.json` (`< 2 Kio`) contenant `checkpoint_version: "fibtitan-ckpt-v1"`, `target_n`, `step_m`, `bit_index`, `state_repr ∈ {"pair_F_Fp1", "pair_F_Fm1", "pair_F_L"}` (compatible 2-carrés `V3` et hérité), les deux `sha256`, `parent_cassini_ok` mod $M_1$, les résidus mod $(M_1, M_2)$ sur `A` et `B`, `manifest_sha256` et une signature Ed25519 optionnelle.
   - **Séquence atomique** : écriture `.tmp` + `fsync` $\to$ `os.Rename` des deux `.fibc` $\to$ écriture `checkpoint.json.tmp` + `fsync` $\to$ `os.Rename` $\to$ `fsync(dirfd)`.
   - **Reprise *fail-closed* (`--resume <dir>`)** : valide en $O(1)$ RAM les trames `"FIBC"` v1, les `sha256`, `Cassini` mod $M_1$, l'oracle mod $(M_1, M_2)$, la cohérence `(step_m, target_n)` et la signature Ed25519 si exigée ; toute anomalie avorte immédiatement avec **`ExitVerifyFail = 3`**.
3. **Purge automatique intégrale après succès (Décision `D-08`)** :
   - **Réussite complète (calcul direct ou reprise `--resume`)** : dès que le résultat est vérifié et les statistiques/`TitanCert` (plus `-o` si opt-in) publiés atomiquement, `fibtitan` libère automatiquement par `PUNCH_HOLE` + `unlink()` + `fsync(dirfd)` l'intégralité des trames (`state_a.fibc`, `state_b.fibc`, `checkpoint.json` et `.fibtitan.lock`), garantissant **`0 o` résiduel dans `--checkpoint-dir`** afin que seuls subsistent les statistiques et l'attestation (`<= 4 Kio`).
   - **Conservation opt-in (`--keep-checkpoints`)** : désactivée par défaut (`false`) ; conserver les trames après succès exige explicitement `--keep-checkpoints`.
   - **Sortie en erreur, `--timeout` ou signal `SIGINT`/`SIGTERM`** : tous les fichiers `.tmp` partiels sont toujours purgés immédiatement (`0` fichier partiel) ; hors `--checkpoint-dir`, `0 o` résiduel est garanti. Avec `--checkpoint-dir`, seul le dernier checkpoint atomiquement commis avant l'interruption subsiste temporairement pour permettre `--resume` (et est intégralement purgé dès la fin réussie de la reprise).

### 6.3 Moteur Feuille CUDA 13.0 (`engines/cuda/`, Blackwell `sm_120`, GPU-Garner & Profil Thermique)

Conformément au principe **« Zéro Spill NTT »**, [`mul_ooc_toom`](engines/common/toom_ooc.hpp#L477-L487) n'invoque le GPU qu'au niveau feuille via [`LeafMulHook`](engines/common/ntt_15smooth_3p64.hpp#L584) :

1. **Calibration feuille prouvée sur `RTX 5080 Laptop 16 Go` (`sm_120`, WDDM WSL2)** :
   - **Défaut normatif (`B_leaf_GPU = 3 · 2^26 = 201 326 592` limbes = `1,50 Gio`, $M = 3 \cdot 2^{27} = 3,00\text{ Gio}$/tampon VRAM)** : les `4` tampons (`d_r1, d_r2, d_r3, d_out`) occupent exactement **`12,00 Gio` VRAM** (`10,50 Gio` `SQ`), restant dans le plafond sûr WDDM (`12,0–12,5 Gio`, 100 % GDDR7 natif `691–717 Go/s`).
   - **CRT Garner 192b résident GPU (`poc3b_gpu_garner`)** : exécuté en **`57,30 ms`** (`224,9 Go/s` GDDR7, `7,78×` plus rapide que CPU 24T), réduisant le D2H de `-67 %` et `VmHWM` à **`~6,0 Gio`** (`5×` sous les `30,1 Gio` d'une feuille `3,00 Gio`). *Optimisation `M1`/`M2`* : en packant `raw_b` (`[0..1,5)`) + `raw_a` (`[1,5..3,0)`) dans un 4e tampon `d_raw_ab` (`3,00 Gio`, pic constant `12,00 Gio`) avant réutilisation en `d_out`, `MUL` passe de `12,0` à `6,0 Gio` PCIe (`~0,83 s` PoC3 / `~0,65 s` `140G` `[DÉRIVÉ]`).
   - **Surcharge manuelle `--leaf-limbs 3G`** : documenter `β_PCIe = 48` (`3×H2D`, `38,65 Go` PCIe en `MUL`) et `VmHWM = 27–30 Gio`. `B_leaf = 6,00 Gio` est rejeté sous WSL2 `50,98 Gio` (OOM hôte `> 54 Gio`).
2. **Pool épinglé persistant & Pipeline 3-Streams (`AsyncEngineCount = 1`)** :
   - `CudaLeafEngine` pré-alloue une seule fois via `cudaHostAlloc(..., cudaHostAllocPortable)` ses tampons épinglés (évitant `2,06–5,16 s` d'allocation répétée `[MESURÉ]`).
   - Comme **`AsyncEngineCount = 1`** sérialise H2D et D2H (`28,4–28,7 Go/s` half-duplex `[MESURÉ]`), les 3 `cudaStream_t` (`stream_h2d`, `stream_compute`, `stream_d2h`, synchronisés par `cudaEventRecord`/`cudaStreamWaitEvent`) recouvrent **Calcul GPU ↔ DMA PCIe** (et non H2D ↔ D2H).
3. **Kernels NTT `15-Smooth` Bailey 4-Step (`0` spill registre sur `36/36` noyaux)** :
   - Tête mixte `dft_head_15smooth_kernel` (`dft3`/`dft5`/`dft15`, optimisation Winograd-3/5 recommandée en `M1`) + Bailey 4-Step en SMEM (`32 × 33` sans conflit de banques) en **limitant la longueur d'étage SMEM à `L <= 256` (`<= 32 Kio` SMEM)** afin de maintenir `>= 2` blocs/SM (`110–140 G-bf/s` 3-premiers) et éviter la chute d'occupation observée à `64 Kio` (`L = 512`).
4. **Profil thermique soutenu (`R-05`) `[MESURÉ]`** : sur `55,3 s` continus (`149` itérations 3p, `M = 3·2^27`), débit stable **`89,96 -> 96,66 G-bf/s` (`0,0 %` bridage)**, plateau **`70–71 °C`** dès `30 s` (`16 °C` sous la limite), `156–159 W < 175 W` TGP, GDDR7 verrouillée à `14 001 MHz`.
5. **Matrice `nvcc` multi-arch (CUDA 13.0+)** : `sm_80` (`A100 80 Go` `M3`), `sm_86` (`RTX 3080/3090`), `sm_89` (`L4 24 Go` `3,09 CU/h` / `RTX 4080/4090`), `sm_90` (`H100 80 Go` `M3`), **`sm_120` + PTX `compute_120`** (`RTX 5080 Laptop` local & `G4 RTX Pro 6000 96 Go`).

### 6.4 Mise à Jour Cockpit (`cockpit/`), Extension Opt-In Google Colab (`M3`) & Amendements Monorepo

L'intégration `M3` de `FibTitan` comme 5e moteur autonome respecte strictement [`AGENTS.md`](../AGENTS.md) et repose sur un relevé vérifié fichier-par-fichier de `cockpit/`, `tests/` et `architecture/atlas/` ainsi que sur les limites réelles mesurées de Google Colab (`EF-14`, `D-08`, `D-09`) :

#### 1. Backend Go du Cockpit (`cockpit/internal/` & `cockpit/cmd/cockpit/`)

Le serveur HTTP/SSE du Cockpit réside dans `cockpit/internal/api/` (aucun dossier `server/`). L'ajout de `FibTitan` en boîte noire CLI `--json` (`0` import interne, `0 CU` local) couvre exactement les composants suivants :

| Couche `cockpit/` | Fichiers à créer / modifier | Spécification normative vérifiée (`EF-14`, `D-08`, `D-09`) |
|---|---|---|
| **Registre cibles & Config** | `tests/runner/targets.go` · `cockpit/internal/config/types.go` | Ajouter `ApproachFibTitan = "FibTitan"`, `FibTitanCPU = "fibtitan:cpu"`, `FibTitanCUDA = "fibtitan:cuda"` (et opt. `FibTitanInproc = "fibtitan:inproc"` natif Windows $\mathcal{R}_0/\mathcal{R}_1$ post-`E-03`) dans `orderedTargets`/`DefaultTargetInfo` ; ajouter `TargetColabFibTitanCUDA = "fibtitan:colab:cuda"` (`IsColabTarget`, `IsFibTitanColabTarget`, `AllExtendedTargets()`), `FibTitanOptions` sur `RunRequest` (`Engine`, `Compact`, `ChallengePrimes` `16..32`, `LeafLimbs` `string`, `MerkleChunk` `string`, `PunchHole *bool`, `Threads *int`, `CheckpointPolicy` `off\|auto\|half\|quarter\|all`, `KeepCheckpoints bool` défaut `false` selon `D-08`, `Colab *ColabRunOptions`), `TitanCertDTO`, champs `TargetExecutionResult` (`Regime`, `PeakDiskBytes`, `RAMPeakBytes`, `DiskReleased`, `CertFileID`, `TitanCert`), `ExtraKindFibTitanPlan`, `ExtraKindFibTitanVerify` et `ErrPreflightDisk` (`AllErrorCodes` symétrique Go/TS). **Confinement `SEC-FS-01`** : interdire tout chemin hôte fourni par client HTTP pour `--spill-dir`, `--checkpoint-dir` et `--sign-key` (chemins confinés côté serveur uniquement). |
| **DTOs REST `uint64` (`E-18`/`CKP-FE-06`)** | `cockpit/internal/config/types.go` · `cockpit/internal/api/` | Passer `IndicatorsO1.EstimatedDigits` (`types.go:383`) en `json:"estimated_digits,string"` (car `N = 2,5·10^18` donne `~5,2·10^17 > 2^53 - 1`), ainsi que **tous** les `uint64` et `[]uint64` des DTOs `FibTitan` (`n`, `bitlen`, `limbs`, `low_limbs`, `top_limbs`, `challenge_primes`, `residues`, `merkle_chunk_bytes`, `peak_disk_bytes`, `ram_peak_bytes`, `peak_ram_bytes`, `elapsed_ms`, `leaf_limbs`, `leaf_ntt_len`, `result_bytes`, `ram_avail_bytes`, `disk_free_bytes`, `local_cu_cost`). |
| **Découverte & Build `0` shell** | `cockpit/internal/discovery/{discovery.go,build.go}` | Ajouter `probeFibTitan(wslReady, hasGPU, bins)` dans `Refresh()` détectant `FibTitan/build/fibtitan(.exe)` (`IsGoSourceFile`), `fibtitan-cpu` (ELF Linux/WSL2) et `fibtitan-cuda` (ELF Linux/WSL2 + `hasGPU`) ; enregistrer les cibles de compilation dans `BuildCommandSpecs` (`go build -trimpath`, `make build-cpu`, `make build-cuda`, zéro shell `SEC-EXEC-01`). |
| **Adaptateur boîte noire `0 CU`** | **Créer `cockpit/internal/adapters/fibtitan/{adapter.go,expert.go,adapter_test.go}`** · `adapters/exitnorm.go` · `adapters/identities/adapter.go` | Exécution `proc.RunStreamed` (`--json`, WSL2 pour workers natifs sous Windows). **Défaut `D-08`** : `fibtitan calc <N> --format sci --json --cert-out <confined_cert.json>` (`<= 4 Kio`, **sans `-o`**, **sans `--keep-checkpoints`**) avec purge garantie du `--spill-dir` confiné serveur (succès, erreur, timeout, annulation) ; export `.fibc` strictement opt-in (`req.ExportBin == true` $\to$ `--format bin -o <exports/*.fibc>`, `--zstd` rejeté). Streaming `stderr` via `proc.NewLineCapWriter` $\to$ SSE `target.log` et parsing `PROGRESS` (`[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` ou JSONL) $\to$ SSE `target.phase`/`target.progress`. **Expert `0 CU`** : `Doctor`, `Plan`, `VerifyFile` (`SEC-CERT-01`). **`exitnorm.go`** : `ModuleFibTitan = "fibtitan"`, `normalizeFibTitanExit` / `classifyFibTitanExit4` alignés `ARC-07` (`0` OK, `2` `ErrUsage`, `3` `ErrVerifyFailed`, `4` `ErrBinaryMissing`/`ErrPreflightRAM`/`ErrPreflightVRAM`/`ErrPreflightDisk`/`ErrRuntimeIO`, `5` `ErrCanceled`/`ErrTimeout`, `130` `ErrCanceled`). Dans `identities/adapter.go` : `fetchFibTitanTerm` via `a.fs.CreateTemp(".fibc")` + `defer os.Remove` (`D-08`). |
| **API HTTP/SSE, `os.Root`, Preflight, Scheduler & Store** | `cockpit/internal/api/{server.go,handlers_fibtitan.go,handlers_fibc.go,tickets.go}` · `fibcapi/files.go` · `preflight/` · `scheduler/` · `store/` · `cmd/cockpit/main.go` | Ajouter `FibTitanExpert` dans `api.Deps`, enregistrer `GET /api/v1/fibtitan/doctor`, `POST /api/v1/fibtitan/plan` (`0 CU`), étendre `POST /api/v1/fibc/verify` (`verifier: "fibtitan"`), protéger le téléchargement `.cert.json` par `[ticket]` (`GET /api/v1/fibtitan/certs/{id}` dans `tickets.go:isTicketProtectedRoute`) et exposer `FibTitan/contracts/` via `ScopeFibTitanContracts` (`os.Root` lecture seule). Étendre `preflight/` (`gpuLocalMu`, `heavyRamMu`, `gpuColabMu`, Profil A `~412 Gio` / Profil B `>= 515 Gio`, rejet `--zstd`, `challenge_primes ∈ [16,32]`, `leaf_limbs == 0 \|\| >= 32`), `scheduler/` (`hasCUDA` + plafond local étendu explicite ex. `28 800 s` pour `F(2,42T)` / Profil B `> 60 min` au-delà de `maxLocalTimeoutSec = 3 600`), `store/` (`Records()` étendu à `250B`, `500B`, `1T`, `2T` ; `is_colab` sur `fibtitan:colab:*`) et câbler `cmd/cockpit/main.go`. |
| **Invariants AST & Tests Go** | `cockpit/internal/invariants_test.go` + suites `*_test.go` | Ajouter `"github.com/agbruneau/Fibonacci/FibTitan"` dans `TestNoNeighborInternalImports` (`forbiddenPrefixes`). `TestZeroCULocalPaths` (couvrant `internal/adapters` + `internal/discovery`) et `TestNoHybridFlagOutsideColab` protègent automatiquement `adapters/fibtitan/`. Compléter `adapters/fibtitan/adapter_test.go`, `exitnorm_test.go`, `discovery_test.go`, `preflight_test.go`, `api_test.go`, `colab/adapter_test.go` et `store/{jsonl,sqlite}_test.go` avec **couverture bloquante strictement `> 90 %` (`ENF-11`, `D-10`)** sur tous les nouveaux paquets/fichiers Go (`cockpit/internal/adapters/fibtitan/`, `cockpit/internal/colab/fibtitan.go`, extensions `exitnorm`/`config`/`api`) via `go test -race -covermode=atomic -coverprofile <fichier>` (profil purgé en sortie `D-08`, zéro exclusion artificielle `ENF-10`). |

#### 2. Frontend Web du Cockpit (`cockpit/web/src/`, conformité stricte `AGENTS.md`)

- **Types, client API & bibliothèques (`cockpit/web/src/{types,api,lib}/`)** :
  - `types/api.ts`, `types/sse.ts`, `api/client.ts` : ajouter `fibtitan:*` dans `TargetID`, `FibTitanOptions`, `TitanCertDTO` (tous les entiers `uint64` et tableaux `low_limbs`/`top_limbs`/`challenge_primes`/`residues` en `string`/`string[]`), `FibTitanDoctorReport`, `FibTitanPlanRequest`, `FibTitanPlanReport` (`regime: "R0"|"R1"|"R2"|"R3"`, `peak_disk_bytes: string`, `peak_ram_bytes: string`, `disk_profile: "A"|"B"`), passer `IndicatorsO1.estimated_digits` en `string`, ajouter `getFibTitanDoctor()`, `planFibTitan(req)` et `verifier: "fibtitan"` sur `verifyFibc`.
  - `lib/hashRouter.ts` (`ExpertTabId += "fibtitan"`), `lib/indicatorsO1.ts` (`TARGET_SUBLABELS`, `estimated_digits` dérivé en `BigInt` sans perte `Number`), `lib/academicExport.ts` (`fibtitan:colab:`, suffixe `T` pour `1T`/`2T`), `lib/validators.ts` (`FIBTITAN_MAX_INDEX = 2_500_000_000_000_000_000n`, `validateFibTitanOptions`, rejet `.zst` sur `fibtitan:*`, avertissement `D-08` si export `.fibc` opt-in activé), `lib/guidedScenarios.ts` (`FIVE_APPROACH_PREFERENCES`, scénario `0 CU` `FibTitan` `D-08`).
- **Composants, styles & vues React (`cockpit/web/src/{components,styles,views}/`)** :
  - **Créer `views/FibTitanExpertView.tsx`** (6e onglet dans `ExpertsView.tsx`, route `#experts/fibtitan`) : panneau `doctor` (`0 CU`, RAM + disque physique `statfs("/mnt/c")`, Profil A `~412 Gio` vs Profil B `>= 515 Gio / 1 To`), panneau pré-vol **`plan`** (`N`, moteur, régimes $\mathcal{R}_0..\mathcal{R}_3$, profil A/B, `compact` `auto|off|sb2|sb3`, `toom_chain`, `peak_ram_bytes`, `peak_disk_bytes`), panneau d'exécution **`D-08`** (défaut `--format sci` statistiques & `TitanCert v1.1 <= 4 Kio` seuls, `0 o` résiduel ; export `.fibc` opt-in explicite), inspecteur résultats & **`TitanCert v1.1` / `verify`** (badge explicite `SEC-CERT-01` distinguant cohérence `.cert.json` et preuve bout-en-bout `.fibc`), et carte Colab opt-in `A100` (`F(250B)..F(500B)` / `F(1T)` conditionnel) protégée par `ColabConfirmModal` (`SEC-CU-01`).
  - **Mettre à jour** : `ExpertsView.tsx` (`5 -> 6` onglets), `DashboardView.tsx` (`MODULE_GROUPS` `4 -> 5`, records `1M..2T`), `StudioView.tsx`, `StudioConfigForm.tsx` (`5` approches, présets `500B`/`1T`, options `FibTitan`, notice `D-08`), `StudioPreflightCard.tsx`, `StudioResultsPanel.tsx` (`regime`, `peak_disk_bytes`, `disk_released`, `TitanCert v1.1`), `BenchmarksView.tsx`, `ConformanceView.tsx` & `FibcInspectorView.tsx` (`fibtitan_contracts`, vérificateur `"fibtitan"`), `HistoryView.tsx`, `components/{StatusBadge,JobsDrawer,ErrorActionBanner}.tsx`, `styles/{tokens,components}.css`.
- **Garde-fous `AGENTS.md` vérifiés par Vitest & Playwright (`ENF-11`, `D-10`)** : cascade CSS `@layer reset, tokens, base, layout, components, views, utilities;`, **`0` prop `style` inline JSX** dans `cockpit/web/src/**/*.tsx` (seule exception CSSOM `--lv-total-h`/`--lv-offset-y` dans `LogViewer.tsx`, compatible CSP `style-src 'self'` dans `api/security.go`), contraste WCAG AA `>= 4,5:1` / non-texte `>= 3,0:1` / `[data-theme="high-contrast"]` AAA `>= 7,0:1`, hors-ligne strict (`0` CDN, `0` nouvelle dépendance npm lourde), TypeScript `ES2023` + `BigInt`/chaînes pour `> 2^53 - 1`, zéro directive de contournement de type ou de lint. **Porte bloquante `> 90 %` (`ENF-11`, `D-10`)** : couverture **`> 90 %`** mesurée via `vitest --coverage` sur tous les fichiers TypeScript/React ajoutés ou modifiés (`FibTitanExpertView.tsx`, validateurs, clients API) avec assertions comportementales réelles, sans exclusion artificielle (`ENF-10`) et avec purge de `cockpit/web/coverage/` (ou `--coverage.reporter=text` + ajout de `web/coverage/` à `cockpit/.gitignore`, `D-08`), en complément des tests E2E Playwright (`e2e/{smoke-mvp,blueprint-refonte,v1-workflows,v2-colab-mock}.spec.ts`) et des suites `__tests__/{tokensAndConfig,academicExport,fibTitanExpert}.test.*`.

#### 3. Extension Opt-In Google Colab (`cockpit/internal/colab/fibtitan.go`) : Limites Vérifiées & Niche Réelle

- **Résolution de l'asymétrie client Colab (`D-09`)** : sur `HEAD`, `cockpit/internal/colab/adapter.go` délègue toutes les opérations Colab aux binaires `fibgpu`/`fibcpugpu` et ne contient pas de client `colab` autonome. Pour maintenir `fibtitan` à `100 %` local (`local_cu_cost = 0`, `ENF-06`) sans rompre son DAG `10/11/4`, le pilote Colab `FibTitan` réside dans un **orchestrateur dédié `cockpit/internal/colab/fibtitan.go`** (pilotant directement `colab` CLI / proxy SSH depuis `internal/colab/`, autorisé par `TestZeroCULocalPaths` qui contrôle `localDirs`, et respectant `NoHybridFlagOutsideColab`) : déploiement/build `fibtitan` + `fibtitan-cuda`, exécution `--format sci --cert-out` exclusivement (`0` `.fibc` WAN, clé Ed25519 éphémère en RAM VM, rapatriement `TitanCert v1.1 <= 4 Kio`), double barrière `SEC-CU-01`, `BudgetGuard` (`25/30 CU`, révision de `HardMaxCUA100 = 2,50 CU` si runs `> 10 min`), garde proxy `50/60 min` (`session.go`) et arrêt garanti `SessionGuard.Close()` / `stop-all`.
- **Limites physiques `/tmp` & pebbling `[VÉRIFIÉ]`** : sur Colab, `/tmp` est un montage `overlay` éphémère de **`~166–226 Gio`** (`225,73 Gio` mesuré PoC sur VM CPU dans `FibCPUGPU/dossiers/07` §2.1 ; `~166–195 Gio` typique GPU `[NON MESURÉ DÉPÔT / EXT]`, soit **`131–191 Gio` utiles** sous `EF-11` `physFree - 35 Gio` ; `drive.mount('/content/drive')` reste banni). Même en cumulant `100 %` de la RAM `A100 80 Go` (`167 Gio`, `0` swap `[MESURÉ]`) + `100 %` d'un `/tmp` optimiste (`225,7 Gio`) = **`392,7 Gio` bruts**, **`F(4T)` (`484,9 Gio` pebbling `1,500×` / `646,6–754,3 Gio` `M2-A`) et `F(4,39T)` (`532,2 Gio` pebbling) sont physiquement impossibles sur Colab standard**, et **`F(2T)` (`242,5` pebbling / `282,9` `SB2x2` / `323,3 Gio` `M2-A`) échoue en pré-vol `exit 4`** (rejet dur `>= 2T` dans `colab/fibtitan.go`).
- **Limites opérationnelles & hors-contrat vérifiés** : **expiration du proxy SSH à `50/60 min`** (`ProxyExpiryWarningSec = 50 min`, `ProxyHardExpirySec = 60 min` dans `cockpit/internal/colab/session.go` ; pics proxy `42 s` / glitch SSL `11 s` `[MESURÉ]`), **perte totale de `/tmp` sur préemption**, quota **`1` GPU simultané**, **indisponibilité mesurée `G4`/`H100` (`HTTP 503`)**, débit `/tmp` GPU (`overlay`) et support `io_uring`/`O_DIRECT`/`PUNCH_HOLE` `[NON MESURÉ DÉPÔT]`. `FP64` (viole `ENF-01`/`EF-12`, divise `B_leaf` par `3,5–4×`) et `TPU` (`NoColabTPU`) restent hors-contrat.
- **Niche gagnante réelle (`--format sci`, statistiques & `TitanCert v1.1 <= 4 Kio`, zéro `.fibc` WAN, `D-08`)** :
  - **`F(250B)..F(500B)` sur `A100 80 Go`** (`B_leaf_GPU = 8,00 Gio`, `167 Gio` RAM, `13,10 CU/h` `[MESURÉ]`) : **`100 %` RAM (`0` spill `/tmp`)** en **`~1,1–1,7 min` (`~0,24–0,37 CU`)**, soit **`2×–4,5×` plus rapide** que la RTX 5080 locale (`2,0–7,4 min`), largement sous la limite proxy `60 min`.
  - **`F(1T)` conditionnel sur `A100 80 Go`** (`~11,6–17,3 min` / `2,5–3,8 CU` @ `3–5 Go/s` vs `18,3–28,1 min` local `0 CU`) : **subordonné à une sonde pré-vol unique (`< 0,15 CU`)** avant tout code `M3` confirmant `df -B1 /tmp >= 197 Gio` (ou split RAM+`/tmp`), support `io_uring`/`O_DIRECT`/`PUNCH_HOLE` et débit soutenu `>= 2–3 Go/s` (à `0,4 Go/s` `overlay`/`pd-ssd`, `F(1T)` chute à `~111 min` / `24 CU`, battu par le local `0 CU`).
  - **Double certification croisée multi-architecture (`sm_120` × `sm_80/89` / `EPYC`)** à `<= 4 Kio` WAN, et **repli sur poste sans RTX 5080 / sans RAM `>= 50 Gio`** (`F(0)..F(100B)` local `<= 16 s` bat le cold boot Colab `21–44 s` ; `L4` `3,09 CU/h` est `2×` plus lent que la RTX 5080 en NTT).
- **Mur WAN `.fibc` & Voie réelle `F(4T)..F(4,39T) <= 60 min`** : au débit WAN mesuré de `4,155 Mo/s` (`FibCPUGPU/dossiers/07`), rapatrier `.fibc` sur `A100` coûterait **`+34,8 min / +7,6 CU`** (`100B`), **`+2,9 h / +38 CU`** (`500B`), **`+5,8 h / +76 CU`** (`1T`), **`+11,6 h / +152 CU`** (`2T`) et **`+23,2 h / +304 CU`** (`4T`) `[DÉRIVÉ]` — `M3` opère donc exclusivement en `--format sci` (statistiques + `.cert.json <= 4 Kio` signé Ed25519 éphémère, purge `/tmp`, arrêt VM immédiat ; la vérification locale prouve la cohérence et l'authenticité de session, non l'exactitude sans confiance dans la VM, §5.5). Pour **`F(4T)..F(4,39T)`**, la voie réelle hors Colab standard est soit un **SSD NVMe local dédié `>= 1 To` (`0 CU`, `~2,3–5,5 h`, `.fibc` opt-in + checkpoints persistants)**, soit une **VM GPU cloud dédiée avec Local SSD NVMe `>= 1–2 To` (`>= 5 Go/s` `io_uring`, sans proxy `60 min` ni quota `/tmp` Colab)** (`~87–92 min` même à `3 Go/s` sur `RW >= 40,4× = 14 To`).

#### 4. Amendements Monorepo Connexes (`AGENTS.md`, `tests/`, `architecture/atlas/`)

- **`AGENTS.md:15`** : passer le périmètre Cockpit & Atlas de `4` à **`5` moteurs autonomes** (`FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`, `FibTitan`).
- **`tests/` & porte couverture `M3` (`ENF-11`, `D-10`)** : étendre `tests/runner/{targets,discover,exec}.go` (`ApproachFibTitan`, `FibTitanCPU`/`CUDA`/`Inproc`, `discoverFibTitan` `0 CU` / `FIB_AUTO_BUILD=0`, `ComputeFIBC*`/`ComputeSci`/`VerifyWithFibTitan`), `tests/conformance/` (`FibTitanGoldenFiles` sur `FibTitan/contracts/`, `pickApproachRepresentatives` `5` approches, `TestCrossModuleVerifyWithFibTitan`, codes `2`/`3`, `scientific_test.go`, `streaming_list_test.go`) et `tests/highvalue/` (parité `1M..100B`, `TierUltra`) ; appliquer la porte bloquante **`> 90 %`** sur les nouveaux paquets/fichiers Go ajoutés au Cockpit (`cockpit/internal/adapters/fibtitan/`, `cockpit/internal/colab/fibtitan.go`, extensions `exitnorm`/`config`/`api`, via `go test -coverprofile <fichier>`) et aux fichiers TypeScript/React ajoutés/modifiés (`vitest --coverage`), avec purge garantie des artefacts de couverture (`coverage.out`, `cockpit/web/coverage/` ou `--coverage.reporter=text` + `cockpit/.gitignore`, `D-08`) et interdiction d'exclusion artificielle (`ENF-10`).
- **`architecture/atlas/` & documentation** : créer `architecture/atlas/artifacts/analysis-fibtitan-go.html`, mettre à jour `manifest.json` & `manifest-data.js` (`11 -> 12` artefacts : `5` diagrammes + `7` diagnostics, `5` approches, IPC `v4`, `TitanCert v1.1`), régénérer les `8` artefacts transversaux (`fibonacci-architecture`, `fibonacci-repo-tree`, `fibgpu-protocol-sequence`, `cockpit-job-lifecycle`, `fibc-parity-dataflow`, `analysis-{cockpit-go,root-ts,tests-go}`), et actualiser `README.md`, `cockpit/README.md`, `tests/README.md`, `architecture/SAD-architecture-detaillee.md` et `architecture/atlas/README.md`.

---

## 7. Architecture Logicielle Go, Contrats CLI (`ARC-07`) & Format Binaire `"FIBC"` v1

### 7.1 Graphe Clean Architecture Verrouillé par Bijection (`10` Paquets / `11` Arêtes / `4` Feuilles Pures)

L'orchestrateur Go (`module github.com/agbruneau/Fibonacci/FibTitan`, cible normative **`go 1.26`** alignée sur le monorepo [`E-13`], `0` dépendance externe, `0` `go.sum`) impose un DAG verrouillé en **bijection stricte** par [`TestArchitectureLayering`](internal/arch_test.go#L28-L70) : toute arête non déclarée ou inutilisée fait échouer `go test ./...`.

```mermaid
graph TD
    CMD["cmd/fibtitan (Entrée processus & signaux OS)"]
    CLI["internal/cli (Parseur manuel 0-flag, dispatch & ARC-07)"]
    FP["internal/fastpath (Régimes R0 registres & R1 Go 2-carrés)"]
    PROTO["internal/protocol (Automate IPC JSONL v4 <= 4096 o)"]

    DAG["internal/dag (Feuille pure #1 : Milestone DAG)"]
    FIBC["internal/fibc (Feuille pure #2 : Codec FIBC v1, sci61 & Merkle)"]
    ORA["internal/oracle (Feuille pure #3 : Sinclair-7, bitlen 128b & TitanCert v1.1)"]
    SYS["internal/sysinfo (Feuille pure #4 : Sonde paresseuse, /mnt/c & Plan R0..R3)"]

    CTR["contracts (*_test.go uniquement : vecteurs fib_0..94.fibc)"]
    INT["internal (*_test.go uniquement : arch_test.go & invariants_test.go)"]

    CMD --> CLI
    CLI --> DAG
    CLI --> FP
    CLI --> FIBC
    CLI --> ORA
    CLI --> PROTO
    CLI --> SYS
    FP --> FIBC
    FP --> ORA
    PROTO --> FIBC
    PROTO --> ORA
```

| Paquet (`FibTitan/`) | Imports autorisés (`11`) | Catégorie | Responsabilités normatives |
|---|---|---|---|
| [`cmd/fibtitan`](cmd/fibtitan/main.go) | `internal/cli` (`1`) | Entrée | Intercepte `SIGINT`/`SIGTERM`, appelle `cli.Run` et quitte par `os.Exit(code)`. |
| [`internal/cli`](internal/cli/run.go) | `dag`, `fastpath`, `fibc`, `oracle`, `protocol`, `sysinfo` (`6`) | Application | Parseur sans `flag`, aiguillage zéro-sonde $\mathcal{R}_0/\mathcal{R}_1$, classification **`ARC-07`** `{0,2,3,4,5}`. |
| [`internal/fastpath`](internal/fastpath/fastpath.go) | `fibc`, `oracle` (`2`) | Moteur Go | Calcul $\mathcal{R}_0$ (`uint64`) et $\mathcal{R}_1$ (Takahashi-GMP 2-carrés + Lucas 1-produit) + scellement `TitanCert`. |
| [`internal/protocol`](internal/protocol/protocol.go) | `fibc`, `oracle` (`2`) | Transport IPC | Exécution directe sans shell (`SEC-EXEC-01`), JSONL `v4` borné (`E-12`), `stderr` borné `64 Kio` (`E-19`), publication atomique. |
| [`internal/dag`](internal/dag/planner.go) | `nil` (`0`) | **Feuille pure #1** | Graphe dédupliqué multi-cibles (`SMALL`, `ADD_DELTA`, `TRIPLE`, `DOUBLE`, `DOUBLE_ADD1`), `FreeParents`, `PeakLiveNodes`. |
| [`internal/fibc`](internal/fibc/fibc.go) | `nil` (`0`) | **Feuille pure #2** | Codec `"FIBC"` v1 $O(1)$ RAM, `BoundarySHA256`, `sci61` (`768` bits), arbre Merkle RFC 6962 (`v1.1`). |
| [`internal/oracle`](internal/oracle/oracle.go) | `nil` (`0`) | **Feuille pure #3** | Sinclair-7, tirage CSPRNG strict `16..32` premiers hors `42` `ForbiddenPrimes`, `ExactBitlen` 128b, `TitanCert v1/v1.1` + Ed25519. |
| [`internal/sysinfo`](internal/sysinfo/probe.go) | `nil` (`0`) | **Feuille pure #4** | Sonde paresseuse (`probe_unix.go` + `statfs("/mnt/c")`, `probe_windows.go` `kernel32.dll`), rejet `FAT32`/`G:\`, `Next15SmoothLen`, `SolveOptimalToomChain` coût total. |
| [`contracts`](contracts/cli_contract_test.go) | `nil` (`0` prod) | Contrats (`*_test.go`) | `6` vecteurs dorés `fib_{0,1,2,10,93,94}.fibc` et tests boîte noire CLI. |
| [`internal`](internal/invariants_test.go) | `nil` (`0` prod) | Garde-fous (`*_test.go`) | Bijection `10/11/4`, `0` dep / `0` `go.sum`, `0` `unsafe`, `SEC-EXEC-01`, UTF-8/LF, PS 5.1, `MarkdownLinksValid` et tests négatifs (`E-07`, `E-20`). |

### 7.2 Spécification Exhaustive de la CLI `fibtitan` & Codes de Sortie Réalignés `ARC-07`

#### 1. Les `7` sous-commandes normatives

| Sous-commande | Syntaxe | Sonde matérielle | Description fonctionnelle |
|---|---|---|---|
| `calc` | `fibtitan calc <N> [flags]` | **Zéro** si $\mathcal{R}_0/\mathcal{R}_1$ (`inproc` ou `auto` avec `N <= 50M` et `--leaf-limbs == 0`) ; paresseuse sinon | Calcule $F(N)$, scelle `TitanCert v1/v1.1`, **libère `100 %` de l'espace disque temporaire/checkpoint après succès (`D-08`, `<= 4 Kio` de statistiques/attestation conservés par défaut)**, émet `sci`/`none` (ou `bin` opt-in `-o`), écrit atomiquement `--cert-out`. |
| `list` | `fibtitan list <N1,N2,...> [flags]` | **Zéro** si $\max(N_i) \le 50\text{M}$ (`auto`, `--leaf-limbs == 0`) ou `inproc` | Exécute `dag.Plan` (`E-10`), applique le mode défaut **`D-08`** (libération `100 %` de l'espace disque temporaire après calcul, `0 o` résiduel), émet les statistiques / tableau `TitanCert` et, sur opt-in `-o`, un flux `"FIBC"` v1 multi-trames. |
| `verify` | `fibtitan verify <path> [flags]` | **Zéro** | Auto-détecte `.cert.json` (`v1`/`v1.1`, `io.LimitReader`, statut de cohérence `SEC-CERT-01..03`) ou `.fibc` (preuve bout-en-bout $O(1)$ RAM contre `16..32` premiers frais + vérification racine Merkle `v1.1`). |
| `plan` | `fibtitan plan <N> [flags]` | Identique à `calc` (`E-11`) | Simule régime, feuille `15-smooth`, chaîne `{6..2}`/`SB2x2`, mode RAM-Aware et pics RAM/NVMe (`--json`). |
| `doctor` | `fibtitan doctor [flags]` | Active (`sysinfo.Probe`) | Audite hôte, RAM, FS et `physFree` réel (`/mnt/c` WSL2), workers natifs, GPU NVIDIA et `"local_cu_cost": 0`. |
| `version` | `fibtitan version` (`-v`, `--version`) | **Zéro** | Affiche la version alignée sur le jalon courant (`0.1.0-m0` avant acceptation `M0` ; actuel `0.2.0-m2`, `E-17a`). |
| `help` | `fibtitan help` (`-h`, `--help`) | **Zéro** | Affiche le synopsis complet (incluant `help`, `--worker-dir` et `<16..32>`, `E-14`). |

#### 2. Catalogue complet des drapeaux CLI ([`internal/cli/parse.go`](internal/cli/parse.go))

Tous les drapeaux acceptent `--flag val` et `--flag=val` (y compris `=false` sur les booléens, `E-14`) :

| Drapeau | Domaine / Type | Défaut | Sémantique normative |
|---|---|---|---|
| `--engine` | `auto\|inproc\|cpu\|cuda` | `auto` | Force le moteur ; `auto` reste `inproc` pour `N <= 50M` (`--leaf-limbs == 0`), puis `cuda` si GPU + binaire présent, sinon `cpu`. |
| `--format` | `sci\|bin\|none` | `sci` *(ou `bin` si `-o *.fibc` opt-in)* | **`sci` (défaut `D-08` : notation 61 niveaux + statistiques/`TitanCert <= 4 Kio`, `0 o` de données de calcul conservés sur disque)** ; `bin` (**opt-in**, `.fibc` requis via `-o` pour preuve bout-en-bout/parité) ; `none` (statistiques/attestation seules, `0 o` de données). |
| `-p`, `--precision` | Entier `[1, 34]` | `7` | Chiffres décimaux significatifs (`sci61`, IEEE *half-to-even*). |
| `--challenge-primes` | Entier **`[16, 32]` strict** | `16` | Nombre de premiers de 63 bits tirés post-engagement (retrait de `8`, `D-04`, `E-08`). |
| `--leaf-limbs` | Littéral indice (`>= 32`) | `0` *(auto)* | Surcharge $B_{\text{leaf}}$ (`1..31` rejeté `ExitUsage = 2`, `E-14`) ; défaut GPU `3 · 2^26` (`1,50 Gio`). |
| `--spill-dir` | Chemin répertoire | `os.TempDir()` | Dossier NVMe temporaire $\mathcal{R}_3$ (rejet `FAT32`/`vfat`/`G:\`/`fuse.drivefs`, code **`4`**) ; **intégralement purgé (`0 o` résiduel) en fin de calcul, d'erreur, de `--timeout` ou de signal (`D-08`)**. |
| `--punch-hole` / `--no-punch-hole` | Booléen | `true` | Active/désactive `fallocate(FALLOC_FL_PUNCH_HOLE \| FALLOC_FL_KEEP_SIZE)` regroupé par `4–16 Mio` (restitution `discard`/UNMAP WSL2 `SparseFile`). |
| `--compact` | `auto\|off\|sb2\|sb3` | `auto` | *(Jalon `M2`)* Sélectionne le Mode Compact `SB2x2`/`SB3x3` fusionné si `M2-A` dépasse le budget disque `physFree - 35 Gio`. |
| `-o`, `--output` | Chemin fichier | `""` *(opt-in)* | **Opt-in** : publication atomique de la trame `.fibc` (par défaut absent : aucun `.fibc` conservé sur disque, `D-08` ; erreur si spécifié avec `--format sci` sans extension `.fibc`, `E-14`). |
| `--cert-out` | Chemin fichier | `""` | Écriture atomique du `.cert.json` (`TitanCert v1` ou `v1.1 <= 4 Kio`, statistiques + attestation). |
| `--merkle-chunk` | Puissance de 2 `[1M, 64M]` | `0` *(désactivé = `v1`)* | *(Extension `v1.1`)* Active l'arbre Merkle RFC 6962 sur `.fibc` (défaut recommandé `16M` = `16 Mio`) et émet `titancert-v1.1`. |
| `--sign-key` / `--verify-pubkey` | Chemin fichier clé (`0600`) | `""` | *(Extension `v1.1`, `SEC-CERT-03`)* Signe/vérifie le transcript `TitanCert v1.1` par Ed25519 (clé locale hors dépôt). |
| `--checkpoint-dir` | Chemin répertoire (`0700`) | `""` *(opt-in)* | *(Jalon `M2`, `EF-13`, `D-08`)* Active la sauvegarde atomique des checkpoints `fibtitan-ckpt-v1` ; **trames automatiquement purgées (`unlink`, `0 o` résiduel) dès la réussite complète du calcul**, sauf `--keep-checkpoints`. |
| `--checkpoint-policy` | `auto\|half\|quarter\|all` | `auto` | *(Jalon `M2`)* Stratégie de frontière de checkpointing (`auto` = dernière frontière sûre dans `physFree - 35 Gio`). |
| `--keep-checkpoints` | Booléen | `false` | *(Jalon `M2`, `D-08`)* **Opt-in explicite** conservant `state_a.fibc`, `state_b.fibc` et `checkpoint.json` après succès ; par défaut (`false`), auto-purge intégrale en fin de calcul réussi. |
| `--resume` | Chemin dossier checkpoint | `""` | *(Jalon `M2`)* Reprend un calcul $\mathcal{R}_3$ après validation *fail-closed* en $O(1)$ RAM (et purge le dossier checkpoint à l'achèvement réussi sauf `--keep-checkpoints`). |
| `--worker-dir` | Chemin répertoire | `""` *(auto)* | Dossier prioritaire de recherche des binaires `fibtitan-cpu` et `fibtitan-cuda`. |
| `-t`, `--threads` | Entier `[0, 4096]` | `0` *(tous cœurs)* | Nombre de threads du `ThreadPool` C++20 (`0` = `hardware_concurrency()`). |
| `--timeout` | Durée Go (`> 0`) | `0` *(illimité)* | Budget temps global ; expiration tue le worker, purge les fichiers temporaires et retourne le code **`5` (`ARC-07`)**. |
| `--json` / `-q`, `--quiet` | Booléen | `false` | Sortie JSON structurée sur `stdout` (statistiques complètes `n`, `bitlen`, `limbs`, `sci`, condensats, `engine`, `regime`, `peak_disk_bytes`, `elapsed_ms`, `ram_peak_bytes`, `local_cu_cost`, `certificate`) / suppression des lignes de progression sur `stderr`. |

#### 3. Grammaire `ParseIndex` (`ENG-ALL-01`) & Codes de sortie réalignés `ARC-07` (`D-07`)

`ParseIndex` accepte les séparateurs `_` internes (sans `_` en tête/fin, sans espace ni zéro de tête `00010`, `E-21`) et les suffixes `k/K` ($10^3$), `m/M` ($10^6$), `b/B/g/G` ($10^9$), `t/T` ($10^{12}$), bornés par $0 \le N \le 2\,500\,000\,000\,000\,000\,000$ ($2{,}5 \times 10^{18}$).

Conformément à la décision actée **`D-07`** (réalignement strict sur [`../AuditCriteria.md`](../AuditCriteria.md) `ARC-07`, `FibGPU`, `FibCPUGPU` et `cockpit/internal/adapters/exitnorm.go` avant acceptation `M0`/`M1` ; inversion actuelle en `parse.go:26-29` suivie sous `E-17a`), la table normative des codes de sortie de `FibTitan` est :

| Code | Constante Go (`internal/cli`) | Conditions exactes de déclenchement (`ARC-07`) |
|---:|---|---|
| **`0`** | `ExitOK` | Succès complet du calcul, de la planification, du diagnostic ou de la vérification. |
| **`2`** | `ExitUsage` | Sous-commande/drapeau invalide, `--format bin` sans `-o`, indice invalide ou $> 2{,}5 \times 10^{18}$, `--precision` $\notin [1,34]$, `--challenge-primes` $\notin [16,32]$, `--leaf-limbs` $\in [1,31]$. |
| **`3`** | `ExitVerifyFail` | Violation d'intégrité mathématique, format `"FIBC"` v1, `TitanCert v1/v1.1`, Merkle/Ed25519, checkpoint corrompu ou protocole IPC `v4`. |
| **`4`** | **`ExitRuntimeIO`** *(aligné `ARC-07`)* | **Erreur d'infrastructure, ressource ou E/S** : erreur disque, binaire worker absent, message `ERROR` worker, `--spill-dir` rejeté (`FAT32`/`G:\`), `physFree` inconnu ou insuffisant, `PeakRAM > RAMAvail` ou plafond `--engine inproc` dépassé. |
| **`5`** | **`ExitTimeout`** *(aligné `ARC-07`)* | **Dépassement de délai ou interruption** : expiration `--timeout` (`context.DeadlineExceeded`) ou annulation par signal OS (`SIGINT`/`SIGTERM`, `context.Canceled`). |

### 7.3 Spécification Octet par Octet du Format Binaire `"FIBC"` v1

`FibTitan` conserve une compatibilité binaire 100 % identique avec `FibCPU` et `FibCPUGPU`. Une trame `"FIBC"` v1 pèse exactement **`24 + 8L` octets**, avec $L = 0$ si $\text{bitlen} = 0$, sinon $L = \lfloor (\text{bitlen} - 1)/64 \rfloor + 1$ :

| Plage d'octets | Taille | Type & Boutisme | Champ | Invariants vérifiés par `internal/fibc` |
|---|---:|---|---|---|
| `0 .. 3` | `4 o` | ASCII fixe | `Magic` | `0x46 0x49 0x42 0x43` (`"FIBC"`). |
| `4 .. 7` | `4 o` | `uint32` LE | `Version` | Fixe `1` (`0x01 0x00 0x00 0x00`). |
| `8 .. 15` | `8 o` | `uint64` LE | `N` | Indice $N$ (`N == 0 <=> Bitlen == 0`). |
| `16 .. 23` | `8 o` | `uint64` LE | `Bitlen` | Bit de poids fort (base 1), borné par `MaxBitlen = 2^61`. |
| `24 .. 24 + 8L - 1` | `8L o` | `uint64[L]` LE | `Limbs` | Limbes base $2^{64}$ LSW-first ; `bits.Len64(Limbs[L-1]) == Bitlen - 64*(L-1)` (zéro bourrage de tête). |

Tout fichier tronqué ou présentant un octet excédentaire en mode mono-trame retourne `ErrInvalidFormat` (code `3`) ; en flux multi-trames (`list -o`), les trames sont concaténées sans séparateur et validées en $O(1)$ RAM (`128 Kio` de tampon).

---

## 8. État du Codebase, Plan d'Implémentation Local, Matrice de Tests & Critères d'Acceptation

### 8.1 Inventaire Précis du Dépôt `FibTitan/` (Livré vs Restant à Coder)

État réel vérifié sur `HEAD` (`2026-12-22`) : `GOOS=linux go build/vet ./...` passe ; sous Windows (`go 1.27.5`), `6/10` paquets Go passent et `4/10` échouent sur `syscall.Statfs` (`E-03`) ; sous WSL2 locale, `/usr/bin/go` est `go 1.22.2` hors-ligne (`go 1.24` dans `go.mod`, cible **`go 1.26`**, `E-13`). Les `7` en-têtes C++20 `engines/common/` compilent et passent `g++ 13.3 -Wall -Wextra -Werror -fsanitize=address,undefined`, mais nécessitent les correctifs `M1` (`E-17b`, `E-22`, `E-23`) et la refonte `M2` (`E-15`, `E-16`, `E-24`).

#### Tableau 8.1.A — Briques présentes sur disque (décomptes exacts `[VÉRIFIÉ]`)

| Sous-système | Fichiers présents dans `FibTitan/` | Lignes | État vérifié |
|---|---|---:|---|
| **Module & Build racine** | `go.mod`, `.gitignore`, `.gitattributes`, `LICENSE`, `Makefile`, `scripts/check.sh`, `scripts/check.ps1`, `docs/adr/0001-architecture-fibtitan.md` | **407** *(206 hors `LICENSE` ; ADR amendé v2.2 : 72 L)* | `ADR-0001` aligné v2.2 ; `check.sh`/`check.ps1` bloqués (`E-03`, `E-13`, `E-14`, `E-20` ; seuil bloquant `> 90 %` `ENF-11` à implanter). |
| **Entrée & CLI Go** | `cmd/fibtitan/main.go`, `internal/cli/{parse.go,run.go,cli_test.go}` | **1 093** | Compilable `GOOS=linux`, tests bloqués localement (`E-03`/`E-13`) ; écarts `E-08`, `E-11`, `E-14`, `E-17a`, `E-18`, `E-21`. |
| **FastPath $\mathcal{R}_0/\mathcal{R}_1$ & DAG** | `internal/fastpath/{fastpath.go,fastpath_test.go}`, `internal/dag/{planner.go,dag_test.go}` | **760** | Testé Windows (`-race`) ; basculer en 2-carrés `V3` & exécuter le DAG (`E-10`, `E-22`). |
| **Codec `"FIBC"` v1 & `sci61`** | `internal/fibc/{fibc.go,sci61.go,fibc_test.go}` | **1 102** | Testé Windows ; ajouter Merkle RFC 6962 `v1.1` et fuzzers. |
| **Oracle, `TitanCert` & IPC `v4`** | `internal/oracle/{oracle.go,oracle_test.go}`, `internal/protocol/{protocol.go,protocol_test.go}` | **1 330** | Testé Windows ; écarts `E-01`, `E-02`, `E-08`, `E-12`, `E-18`, `E-19` + `v1.1` Ed25519/Merkle. |
| **Sonde & Planificateur** | `internal/sysinfo/{probe.go,sysinfo_test.go}` | **716** | Compilable `GOOS=linux` ; scinder `probe_unix.go`/`probe_windows.go` (`E-03`–`E-06`, `E-09`, `E-11`). |
| **Garde-fous & Contrats dorés** | `internal/{arch_test.go,invariants_test.go}`, `contracts/{cli_contract_test.go,fib_*.fibc}` | **367** | `internal` testé Windows (`6/6` vecteurs exacts) ; renforcer `E-07` et parité `E-20`. |
| **Noyau C++20 `engines/common/`** | `primes_3p64.hpp` (`188`), `garner_192.hpp` (`163`), `parallel_pool.hpp` (`139`), `ntt_15smooth_3p64.hpp` (`634`), `sha256_sci61.hpp` (`596`), `slab_file.hpp` (`494`), `toom_ooc.hpp` (`748`) | **2 962** | Compilé & exact (`ASan/UBSan`) ; correctifs `E-17b`, `E-22`, `E-23` (`M1`) et refonte `D_k`/`SB2x2`/`io_uring`/`SHA-NI` (`E-15`, `E-16`, `E-24` en `M2`). |

#### Tableau 8.1.B — Fichiers restants à créer sur le poste local (`M1`–`M3`)

| Ordre | Chemin cible | Jalon | Rôle architectural |
|---:|---|---|---|
| **1** | `FibTitan/engines/common/takahashi_titan.hpp` | `M1`/`M2` | Récurrence Takahashi-GMP 2-carrés `V3` sur `SlabBigInt`, pas final unifié Lucas 1-produit, double témoin `(M1, M2)`, streaming fusionné `.fibc.tmp` + `SHA-NI` + Merkle + checkpointing `fibtitan-ckpt-v1`. |
| **2–4** | `FibTitan/engines/cpu/{Makefile, src/main.cpp, tests/test_titan_m1_m2.cpp}` | `M1`/`M2` | Worker `fibtitan-cpu --stdio-v4` (`g++ -std=c++20 -O3 -march=x86-64-v3 -pthread`) + cible `coverage` (`g++ --coverage`, `> 90 %` lignes, `ENF-11`) + suite native (`15-smooth`, Garner, `D_k`/`SB2x2` + `PUNCH_HOLE`, `SHA-NI`, `F(1M)` SHA-256, `ASan/UBSan`). |
| **5–8** | `FibTitan/engines/cuda/{Makefile, include/cuda_leaf_15smooth.cuh, src/cuda_leaf_15smooth.cu, src/main.cu}` | `M1`/`M2` | Worker `fibtitan-cuda --stdio-v4` (`nvcc` `sm_80..sm_120`) : `CudaLeafEngine` (`B_leaf_GPU = 1,50 Gio`, pool `cudaHostAlloc`, 3 `cudaStream_t`, Bailey SMEM `L <= 256`, **GPU-Garner 192b `57 ms`**), cible `coverage-host` (`> 90 %` hôte C++ via `gcov`/`llvm-cov`) + 100 % chemins kernels sous `compute-sanitizer` (`ENF-11`). |
| **9** | `FibTitan/README.md` | `M2` | Guide opérateur concis du 5e moteur et benchmarks certifiés sur l'hôte. |
| **10** | Mise à jour Cockpit `cockpit/` (backend Go `adapters/fibtitan`, `api`, `colab/fibtitan.go`, frontend React `FibTitanExpertView.tsx` + vues), `tests/` & `architecture/atlas/` | `M3` | Intégration complète du 5e moteur (`EF-14`, `D-09`, `AGENTS.md` `4 -> 5`, `TestNoNeighborInternalImports`, `exitnorm.go` `ARC-07`, DTOs `string` `E-18`, confinement `SEC-FS-01`, défaut `D-08` `0 o` résiduel, couverture `> 90 %` Go + Vitest `ENF-11`/`D-10`, Colab opt-in `0 CU` + Ed25519 éphémère, `analysis-fibtitan-go.html`). |

### 8.2 Spécifications d'Implémentation Poste-par-Poste pour la Station Locale

1. **`engines/common/takahashi_titan.hpp` (Poste 1)** : expose `TitanEvalOptions` (incluant `merkle_chunk_bytes`, `checkpoint_dir`, `resume_path`, `keep_checkpoints`, `compact_mode`), `TitanCommittedItem` et `compute_target_pre_challenge` / `evaluate_challenge_residues_and_release`. Implémente :
   - $N \le 93$ direct en registres `u64` ;
   - $N \ge 94$ : préfixe `u64` ($\le 93$) puis boucle intérieure **Takahashi-GMP 2-carrés purs `V3`** sur $(F(m), F(m+1))$ (§4.3) avec sauvegarde atomique de checkpoint si `step_m` correspond à la politique (`--checkpoint-dir`), et libération immédiate `.clear()` des opérandes morts ;
   - validation `parent_cassini_ok` sur $(F(k), F(k+1))$ mod $M_1$, puis **pas final unifié 1-produit** $L(k) = 2F(k+1) - F(k)$, $F(2k) = F(k)L(k)$ ou $F(2k+1) = F(k+1)L(k) - (-1)^k$ via `mul_ooc_toom` (`M2-A` $D_k$ ou `M2-C` `SB2x2`) ;
   - fusion en une passe finale `LSW -> MSW` : `div_exact_odd_mag<D_odd>` + `punch_consumed_prefix` (`4–16 Mio`) + écriture `.fibc.tmp` (`bin == sci`) + **`SHA-NI`** (`E-24`) + Merkle RFC 6962 opt-in + témoins `mod (M1, M2)` ;
   - réduction post-défi multi-premiers `LSW -> MSW` en une passe avec `punch_consumed_prefix` + `unlink()` (en `sci`/`none`) ou relecture directe `.fibc.tmp` (en `bin` opt-in), suivie de la purge intégrale de `--checkpoint-dir` après succès sauf `keep_checkpoints == true` (`0 o` résiduel, `D-08`).
2. **`engines/cpu/{Makefile, src/main.cpp, tests/test_titan_m1_m2.cpp}` (Postes 2–4)** : parseur/sérialiseur JSONL `v4` `0-dep` (`<= 4 096 o`/ligne, `--stdio-v4`), `Makefile` avec cibles `ASan/UBSan` et **`coverage`** (`g++ --coverage` + `gcov`/`gcovr` ou `llvm-cov`, invoquée par `./scripts/check.sh`) appliquant de façon **bloquante** une couverture de lignes **`> 90 %`** (`<= 90,0 %` $\implies$ échec, `ENF-11`, `D-10`) sur `engines/common/` et `engines/cpu/` (branches RNS/Garner, NTT `15-smooth`, 2-carrés `V3`, `Toom-2..6` $D_k$, `SB2x2`, `SlabFile`/`PUNCH_HOLE`, `SHA-NI`/scalaire, `sci61`, checkpointing et IPC JSONL `v4`) avec purge garantie des artefacts `.gcda`/`.gcno`/`.gcov` après rapport (`D-08`) et interdiction d'exclure artificiellement des fichiers métier (`ENF-10`). Suite vérifiant `r0 ∈ {1,3,5,15}`, Garner parallèle, `M2-A` (`<= 2,05×` 1 niv. / `<= 2,35×` `[6,5]`) et `M2-C` (`<= 1,80×` `SB2x2+[4]`) avec `live_bytes() == 0` et parité SHA-256 `7/7` (`F(0)..F(94)` + `F(1M)`).
3. **`engines/cuda/{Makefile, include/cuda_leaf_15smooth.cuh, src/cuda_leaf_15smooth.cu, src/main.cu}` (Postes 5–8)** : `CudaLeafConfig` avec `max_leaf_limbs{3ULL << 26}` (`1,50 Gio`), `min_gpu_conv_limbs{65536}`, `enable_gpu_garner{true}` ; `CudaLeafEngine` RAII (`cudaHostAllocPortable`, 3 `cudaStream_t`, `d_r1/d_r2/d_r3/d_out` `<= 12,00 Gio` VRAM, étages Bailey SMEM `L <= 256`, `0` spill registre, noyau `gpu_garner_carry`) exposant `LeafMulHook make_hook()`. Le `Makefile` inclut la cible **`coverage-host`** (`make -C engines/cuda coverage-host`, `gcov`/`llvm-cov`, purge `.gcda`/`.gcno`/`.gcov` `D-08`) imposant **`> 90 %`** de lignes sur le code hôte C++ (`CudaLeafEngine`, pool `cudaHostAlloc`, orchestration 3-streams, boucle `main.cu`) *(les kernels device `.cu` n'étant pas instrumentés par `gcov`)*, complétée par la validation sous `compute-sanitizer` de **100 % des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1, 3, 5, 15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner) (`ENF-11`, `D-10`).
4. **Portes Qualité `scripts/check.sh` & `scripts/check.ps1` (`M0`–`M2`, `ENF-11`, `D-10`, `E-14`, `E-20`)** : les deux scripts exécutent `go test -race -shuffle=on -covermode=atomic -coverprofile <fichier>` (forme séparée par espace, **sans `=` en PS 5.1**, `HYG-02`) et font **échouer** la porte dès que la couverture statements globale de `FibTitan/internal/...` et `cmd/fibtitan` est **`<= 90,0 %`** (seuil bloquant strict **`> 90 %`**) ou que `internal/fibc` / `internal/oracle` descend sous **`>= 95 %`**, avec suppression garantie du fichier de profil par `trap EXIT` (`check.sh`) et `try-finally` (`check.ps1`, `D-08`). `check.sh` invoque également `make -C engines/cpu coverage` dès la présence de `engines/cpu/Makefile` (et garantit `0` fichier `.gcda`/`.gcno`/`.gcov`/`coverage.out` résiduel).
5. **Intégration Cockpit `cockpit/`, `tests/` & `architecture/atlas/` (Poste 10, `M3`, `EF-14`, `D-09`, `ENF-11`, `D-10`)** :
   - **Backend Go (`cockpit/internal/` & `tests/runner/`)** : enregistrer `fibtitan:{cpu,cuda,inproc}` dans `tests/runner/targets.go` et `fibtitan:colab:cuda` + `FibTitanOptions`/`TitanCertDTO` dans `cockpit/internal/config/types.go` (`SEC-FS-01` sans chemin hôte HTTP, tous `uint64` et `IndicatorsO1.EstimatedDigits` en `,string` `E-18`) ; créer `cockpit/internal/adapters/fibtitan/{adapter,expert,adapter_test}.go` (`0 CU`, défaut `--format sci --json --cert-out` `D-08`, export `.fibc` opt-in, parsing `PROGRESS` $\to$ SSE `target.phase`/`target.progress`) et étendre `exitnorm.go` (`ARC-07`), `discovery/`, `api/` (`GET /api/v1/fibtitan/doctor`, `POST /api/v1/fibtitan/plan`, `GET /api/v1/fibtitan/certs/{id}` `[ticket]`, `POST /api/v1/fibc/verify`), `fibcapi/` (`ScopeFibTitanContracts`), `preflight/`, `scheduler/`, `store/`, `cmd/cockpit/main.go`, `invariants_test.go` (`TestNoNeighborInternalImports`), ainsi que l'orchestrateur Colab autonome `cockpit/internal/colab/fibtitan.go`. Imposer une couverture bloquante **`> 90 %`** (`go test -coverprofile <fichier>`, profil purgé `D-08`) sur tous ces nouveaux paquets/fichiers Go (`ENF-11`, `D-10`).
   - **Frontend Web (`cockpit/web/src/`)** : mettre à jour `types/{api,sse}.ts`, `api/client.ts`, `lib/{hashRouter,indicatorsO1,academicExport,validators,guidedScenarios}.ts`, `components/{StatusBadge,JobsDrawer,ErrorActionBanner}.tsx`, `styles/{tokens,components}.css`, créer `views/FibTitanExpertView.tsx` (6e onglet `#experts/fibtitan` : `doctor`, `plan`, exécution `D-08`, inspecteur `TitanCert v1.1`/`verify` `SEC-CERT-01`, carte Colab `ColabConfirmModal`) et étendre les vues existantes (`Experts`, `Dashboard`, `Studio*`, `Benchmarks`, `Conformance`, `FibcInspector`, `History`) en stricte conformité `AGENTS.md` (`@layer`, `0` prop `style` inline JSX, WCAG AA/AAA, `ES2023` `BigInt`/chaînes, hors-ligne strict), avec couverture bloquante **`> 90 %`** via `vitest --coverage` sur les fichiers TypeScript/React ajoutés/modifiés (`FibTitanExpertView.tsx`, validateurs, clients API ; purge de `cockpit/web/coverage/` ou `--coverage.reporter=text` + ajout à `cockpit/.gitignore`, `D-08`), en complément des tests E2E Playwright (`ENF-11`, `D-10`).
   - **Monorepo (`AGENTS.md`, `tests/`, `architecture/atlas/`)** : `AGENTS.md` `4 -> 5` moteurs, parité `tests/{conformance,highvalue}` (`FibTitan/contracts/`), `architecture/atlas/artifacts/analysis-fibtitan-go.html` (`11 -> 12` artefacts) et documentation synchronisée (§6.4).

### 8.3 Vecteurs Étalons SHA-256 (`7/7`) & Matrice Complète de Tests / Portes Qualité

Tout moteur (`inproc`, `fibtitan-cpu` $\mathcal{R}_2$/$\mathcal{R}_3$, `fibtitan-cuda` `sm_120`) **doit** reproduire au bit près les `7` vecteurs canoniques `"FIBC"` v1 suivants `[VÉRIFIÉ]` :

| Vecteur / Palier | Indice $N$ | `bitlen` | Limbes $L$ | Taille `.fibc` | `sci` (`P=7`) | `fibc_sha256` canonique (`"FIBC"` v1) |
|---|---:|---:|---:|---:|---|---|
| `contracts/fib_0.fibc` | `0` | `0` | `0` | `24 o` | `0` | `67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a` |
| `contracts/fib_1.fibc` | `1` | `1` | `1` | `32 o` | `1.000000e+00` | `ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9` |
| `contracts/fib_2.fibc` | `2` | `1` | `1` | `32 o` | `1.000000e+00` | `04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e` |
| `contracts/fib_10.fibc` | `10` | `6` | `1` | `32 o` | `5.500000e+01` | `f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b` |
| `contracts/fib_93.fibc` | `93` | `64` | `1` | `32 o` | `1.220016e+19` | `09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c` |
| `contracts/fib_94.fibc` | `94` | `65` | `2` | `40 o` | `1.974027e+19` | `4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc` |
| **Étalon croisé `F(1M)`** | `1 000 000` | `694 241` | `10 848` | `86 808 o` | `1.953282e+208987` | **`465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`** |

| Couche / Porte Qualité ([`../AuditCriteria.md`](../AuditCriteria.md)) | Commande | Invariants et cas critiques exigés |
|---|---|---|
| **Architecture, AST, Hygiène & Tests négatifs (`E-07`, `E-20`)** | `go test -race ./internal` | Bijection `10/11/4`, `0` dep (`replace`/`exclude`/`retract`/`toolchain`/`tool` bannis), UTF-8/LF (rejet `\r` seul & BOM UTF-16), PS 5.1 (`HYG-02`), `SEC-EXEC-01` complet (`cmd.Path`, imports renommés, `BinaryExpr`, `StartProcess`), `NoBase10Residuals`, `MarkdownLinksValid` (`PRE-16`), contrôle porte bloquante **`> 90 %`** / **`>= 95 %`** (`fibc`/`oracle`) + `trap EXIT` / `try-finally` (`ENF-11`, `D-10`, `D-08`), règle anti-triche (`ENF-10`), tests négatifs (`PROTO-04`). |
| **Codec `"FIBC"` v1, `sci61`, Merkle & Fuzz** | `go test -race ./internal/fibc ./contracts` + `go test -fuzz=Fuzz ./internal/fibc` | `6/6` vecteurs dorés, multi-trames $O(1)$ RAM, *half-to-even* jusqu'à `2^61`, Merkle RFC 6962 (promotion droite, preuves d'inclusion), fuzzers sans crash, couverture statements **`>= 95 %`** sur `internal/fibc` (`ENF-11`). |
| **Oracle, `bitlen` 128b & `TitanCert v1.1` (`E-01`, `E-08`)** | `go test -race ./internal/oracle` | Sinclair-7 (Carmichael + pseudo-premiers forts), `16..32` strict (rejet `8`), `ExactBitlen` 128b (`0..10 000` + $N^* = 2\,408\,300\,925\,696\,033\,696$), non-régression `.cert.json` forgé (`SEC-CERT-01..02`), Ed25519 + rejet paires partielles `v1.1`, couverture statements **`>= 95 %`** sur `internal/oracle` (`ENF-11`). |
| **IPC `v4`, CLI `ARC-07`, Purge `D-08` & Sonde WSL2/Windows (`E-03`–`E-06`, `E-11`–`E-14`, `E-19`, `E-21`)** | `go test -race -shuffle=on -covermode=atomic -coverprofile <fichier> ./...` + `GOOS=windows go vet ./...` | Handshake borné `io.LimitReader`, `Kill` sur erreur, `stderr <= 64 Kio`, codes `4`/`5` `ARC-07`, `0` appel `nvidia-smi` en $\mathcal{R}_0/\mathcal{R}_1$, latence `F(10)`, atomicité `SIGINT`/`--timeout`, **assertion explicite `0 o` résiduel dans `--spill-dir` et `--checkpoint-dir` (sauf `--keep-checkpoints`) en sortie de calcul réussi et en sortie d'échec/signal (`D-08`, `ENF-09`)**, `statfs("/mnt/c")` *fail-closed*, `probe_windows.go`, `ParseIndex` strict, couverture statements globale **`> 90 %`** (`ENF-11`). |
| **C++20 Out-of-Core `M1`/`M2`, Sanitizers & Couverture (`E-15`, `E-16`, `E-22`–`E-24`)** | `make -C engines/cpu test coverage` (`-fsanitize=address,undefined` & `g++ --coverage`) | `15-smooth` $r_0 \in \{1,3,5,15\}$, scaling 24T (`E-23`), 2-carrés `V3`, `D_k` (`M2-A`) & `SB2x2` (`M2-C`) sous `--leaf-limbs 64..512`, `live_bytes == 0`, `SHA-NI`, checkpointing `--resume`, **couverture de lignes bloquante `> 90 %`** sur `engines/common/` et `engines/cpu/` via `gcov`/`gcovr` ou `llvm-cov` (RNS/Garner, NTT `15-smooth`, 2-carrés `V3`, `Toom-2..6` $D_k$, `SB2x2`, `SlabFile`/`PUNCH_HOLE`, `SHA-NI`/scalaire, `sci61`, checkpointing, IPC JSONL `v4` ; purge `.gcda`/`.gcno`/`.gcov`, `ENF-11`, `D-08`), **assertion explicite `0 o` résiduel dans `--spill-dir` et `--checkpoint-dir` après succès (sauf `--keep-checkpoints`) et sur échec/signal + restitution `VHDX_Phys` vérifiée sous WSL2 `SparseFile` (`D-08`)**, `0` erreur **ASan/UBSan**. |
| **CUDA `sm_120`, Couverture Hôte & `compute-sanitizer`** | `fibtitan calc 100M --engine cpu` vs `--engine cuda` + `make -C engines/cuda coverage-host` + `compute-sanitizer` | Parité SHA-256 bit-à-bit CPU $\leftrightarrow$ CUDA, GPU-Garner bit-exact, `VmHWM <= 15 Gio` (`M1`) / `~6 Gio` (GPU-Garner), **couverture de lignes bloquante `> 90 %` sur le code hôte C++** (`CudaLeafEngine`, pool `cudaHostAlloc`, orchestration 3-streams, boucle `main.cu`) via `coverage-host` (`gcov`/`llvm-cov` ; *kernels device `.cu` non instrumentés par `gcov`*, profils purgés `D-08`) + **100 % des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1,3,5,15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner) validés à `0` erreur **`compute-sanitizer`** (`ENF-11`). |
| **Portes Globales Monorepo (`ENF-11`, `D-10`)** | `./scripts/check.sh` (WSL2 `go 1.26`) & `.\scripts\check.ps1` (Win PS 5.1) | `-trimpath`, `-Wall -Wextra -Werror`, **`go test -race -shuffle=on -covermode=atomic -coverprofile <fichier>`** (sans `=` en PS 5.1, `HYG-02`) avec porte bloquante strictement **`> 90 %`** global (`<= 90,0 %` fait échouer le script, **`ENF-11`/`D-10`**) et **`>= 95 %`** sur `internal/fibc` et `internal/oracle`, invocation `make -C engines/cpu coverage` (`> 90 %` lignes C++20) dans `check.sh`, nettoyage garanti **`trap EXIT` / `try-finally`** (`0` `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` résiduels, `D-08`), règle anti-triche (`ENF-10` : zéro exclusion artificielle de fichiers métier, assertions comportementales réelles), **`golangci-lint` v2** (`.golangci.yml`) et **`govulncheck`** à `0` erreur. |
| **Cockpit `cockpit/` (Backend Go, Web Vitest & Playwright, `M3`)** | `go test -race -covermode=atomic -coverprofile <fichier> ./...` (`cockpit/`) + `npm run typecheck && npx vitest run --coverage && npm run test:e2e` (`cockpit/web/`) | `TestNoNeighborInternalImports` (`FibTitan` inclus), `TestZeroCULocalPaths`, `TestNoHybridFlagOutsideColab`, `adapters/fibtitan`, `exitnorm` `ARC-07`, `SEC-FS-01` confinement chemins, DTOs `string` (`E-18`), défaut `D-08` `0 o` résiduel ; **couverture bloquante `> 90 %` (`ENF-11`, `D-10`)** sur tous les nouveaux paquets/fichiers Go (`cockpit/internal/adapters/fibtitan/`, `cockpit/internal/colab/fibtitan.go`, extensions `exitnorm`/`config`/`api` ; profil purgé `D-08`) et **`> 90 %`** via `vitest --coverage` sur les fichiers TypeScript/React ajoutés/modifiés (`FibTitanExpertView.tsx`, validateurs, clients API ; `0` prop `style` inline JSX, WCAG AA/AAA, sans exclusion artificielle `ENF-10`, purge de `cockpit/web/coverage/` ou `--coverage.reporter=text` + `cockpit/.gitignore`, `D-08`), en complément de Playwright (`smoke-mvp`, `blueprint-refonte`, `v1-workflows`, `v2-colab-mock`). |

### 8.4 Critères d'Acceptation Normatifs Jalon par Jalon (`M0`, `M1`, `M2`, `M3`)

| Jalon | Périmètre livré | Critères mesurables obligatoires (`0` erreur, `0` contournement) |
|---|---|---|
| **`M0`** — *Socle Go, FastPath $\mathcal{R}_0/\mathcal{R}_1$ & `TitanCert v1`* | Orchestrateur `10/11/4`, `fastpath`, `fibc`/`sci61`, `oracle` `16..32`, `protocol` `v4`, `sysinfo`, `7` en-têtes C++20. | 1. `./scripts/check.sh` (WSL2 **`go 1.26`**) **ET** `.\scripts\check.ps1` (Windows PS 5.1) verts : `10/10` paquets `-race -shuffle=on -covermode=atomic -coverprofile <fichier>` (sans `=` en PS 5.1, `HYG-02`), **couverture statements Go bloquante strictement `> 90 %`** au global (`<= 90,0 %` fait échouer la porte, **`ENF-11`/`D-10`**) et **`>= 95 %` sur `internal/fibc` et `internal/oracle`**, nettoyage garanti du profil par `trap EXIT` / `try-finally` (`0` `coverage.out` résiduel, `D-08`), règle anti-triche (`ENF-10`), `golangci-lint` v2, `govulncheck`, fuzzers, `MarkdownLinksValid`.<br>2. `F(10)` `< 1 ms` inproc / `< 10 ms` CLI WSL2 (`ENF-05`), tests auto `0` appel `nvidia-smi` (`EF-06`), **assertion explicite `0 o` résiduel dans `--spill-dir` (aucun `.tmp`/`.fibc` orphelin) en sortie de calcul réussi `--format sci` et en sortie d'échec/`--timeout`/`SIGINT`/`SIGTERM` (`ENF-09`, `D-08`)** ; parité SHA-256 `7/7`.<br>3. **Tous les bloqueurs `M0` fermés** : **`E-01`, `E-03`, `E-04` (volet sonde *fail-closed*), `E-06`, `E-07`, `E-08`, `E-11`, `E-12`, `E-13`, `E-14` (dont portes `> 90 %`/`>= 95 %` & purge), `E-17a` (dont version `0.1.0-m0` & codes `ARC-07` `4`/`5`), `E-19`, `E-20` (dont contrôle `ENF-11`), `E-21`**. |
| **`M1`** — *Workers Natifs $\mathcal{R}_2$ `15-smooth`, 2-Carrés `V3`, GPU-Garner & `TitanCert v1.1`* | `takahashi_titan.hpp`, `fibtitan-cpu`, `fibtitan-cuda` (`sm_120`, `B_leaf_GPU = 1,50 Gio` + GPU-Garner), `TitanCert v1.1` (Merkle + Ed25519). | 1. Parité SHA-256 `inproc == cpu == cuda` sur indices pairs/impairs couvrant $r_0 \in \{1, 3, 5, 15\}$ (`1M`, `10M`, `100M`, `1B`, `10B`, `35B`).<br>2. `F(35B)` ($\mathcal{R}_2$) et `F(100B)` (`100 %` RAM `<= 25 s`) attestés par `16..32` premiers + `v1.1` Merkle/Ed25519 ; `VmHWM` mesuré `~6 Gio` (GPU-Garner) ou `<= 15,5 Gio` (CPU-CRT), `0` erreur `ASan/UBSan` et `compute-sanitizer`.<br>3. **Porte couverture bloquante `> 90 %` (`ENF-11`, `D-10`)** : couverture de lignes **`> 90 %`** sur `engines/common/` et `engines/cpu/` via `make -C engines/cpu coverage` (`g++ --coverage` + `gcov`/`gcovr` ou `llvm-cov`, invoquée par `check.sh`, couvrant RNS/Garner, NTT `15-smooth`, 2-carrés `V3`, `sci61`, IPC `v4`) ; couverture de lignes **`> 90 %`** sur le code hôte C++ de `engines/cuda/` (`CudaLeafEngine`, pool `cudaHostAlloc`, 3-streams, boucle `main.cu`) via `make -C engines/cuda coverage-host` (`gcov`/`llvm-cov`) *(kernels `.cu` non instrumentés par `gcov`)* + **100 % des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1,3,5,15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner) validés sous `compute-sanitizer` ; couverture Go maintenue **`> 90 %`** (`>= 95 %` `internal/fibc` et `internal/oracle`) ; purge intégrale des profils (`.gcda`/`.gcno`/`.gcov`/`coverage.out`, `D-08`) et zéro exclusion artificielle (`ENF-10`).<br>4. **Bloqueurs `M1` fermés** : **`E-02`, `E-05`, `E-09`, `E-10`, `E-17b`, `E-22` (volet `M1`), `E-23`**. |
| **`M2`** — *Moteur Out-of-Core $\mathcal{R}_3$ (`D_k` / `SB2x2` / `io_uring` / Checkpointing auto-purgé)* | Refonte `toom_ooc.hpp` (`M2-A` + `M2-C`), `SlabFile` `io_uring`, `SHA-NI`, `--checkpoint-dir`/`--resume`/`--keep-checkpoints`, `FibTitan/README.md`. | 1. Tests OOC `--leaf-limbs 64..512` verts sous `ASan/UBSan` : `M2-A` `peak <= 2,05×` (1 niv.) / `<= 2,35×` (`[6,5]`), `M2-C` `SB2x2` `peak <= 1,80×`, `bin == sci`, `live_bytes == 0`, reprise `--resume` bit-exacte ; **assertion explicite de `0 o` résiduel dans `--spill-dir` et `--checkpoint-dir` (sauf `--keep-checkpoints`) en sortie de calcul réussi et en sortie d'échec/signal (`0` fichier partiel/temporaire), avec restitution `VHDX_Phys` vérifiée sous WSL2 `SparseFile` (`D-08`)**.<br>2. **Porte couverture bloquante `> 90 %` (`ENF-11`, `D-10`)** : couverture de lignes **`> 90 %`** sur l'ensemble de `engines/common/` et `engines/cpu/` (`make -C engines/cpu coverage` invoqué par `check.sh`, incluant toutes les branches `Toom-2..6` $D_k$, `SB2x2`, `SlabFile`/`PUNCH_HOLE`/`io_uring`, `SHA-NI`/scalaire, checkpointing `--checkpoint-dir`/`--resume` et IPC `v4`), couverture hôte CUDA **`> 90 %`** via `make -C engines/cuda coverage-host` + **100 % des chemins de kernels device** sous `compute-sanitizer`, et couverture Go maintenue **`> 90 %`** (`>= 95 %` `internal/fibc` et `internal/oracle`), avec purge complète de tous les artefacts de profilage (`.gcda`/`.gcno`/`.gcov`/`coverage.out`, `D-08`) et zéro exclusion artificielle (`ENF-10`).<br>3. **Campagne Profil A (`C:` `~412 Gio`, `0 CU`)** : en mode défaut `--format sci` (`<= 4 Kio` de statistiques/`TitanCert` conservés, `0 o` de données de calcul résiduelles), `F(250B)` (`<= 4 m`), `F(500B)` (`<= 9 m`), **`F(1T)` garanti `<= 35 m <= 60 m`** (`peak <= 165 Gio`), **`F(1,5T)` et `F(2T)` (`<= 60 m` sous `io_uring` + GPU-Garner, `peak <= 355 Gio`)**, et `F(2,42T)` validé en `SB2x2` (`<= 350 Gio` sans checkpoint / `<= 395 Gio` transitoire avec checkpoint `m=floor(N/2)` auto-purgé après succès), complétés par validation opt-in `-o` `.fibc` bout-en-bout (`EF-03`).<br>4. **Bloqueurs `M2` fermés** : **`E-04` (mesure VHDX `F(1T)` + restitution `VHDX_Phys`), `E-15`, `E-16`, `E-22` (volet `M2`), `E-24`**. |
| **`M3`** — *Mise à Jour Cockpit (`cockpit/`), Opt-In Google Colab (Niche `sci` `<= 4 Kio`) & Atlas* | Backend Go `cockpit/internal/{adapters/fibtitan,api,colab/fibtitan.go,...}`, frontend `cockpit/web/src/` (`FibTitanExpertView.tsx`, DTOs `string` `E-18`), amendements `AGENTS.md`/`tests/`/`architecture/atlas/`. | 1. **Cockpit Backend Go (`EF-14`, `D-09`, `ENF-11`, `D-10`)** : `go test -race -covermode=atomic -coverprofile <fichier> ./...` vert dans `cockpit/` avec **couverture bloquante strictement `> 90 %`** sur tous les nouveaux paquets/fichiers Go (`cockpit/internal/adapters/fibtitan/`, `cockpit/internal/colab/fibtitan.go`, extensions `exitnorm`/`config`/`api` ; profil purgé `D-08`, zéro exclusion artificielle `ENF-10`) ; `TestNoNeighborInternalImports` (incluant `FibTitan`), `TestZeroCULocalPaths` et `TestNoHybridFlagOutsideColab` verts ; routes `GET /api/v1/fibtitan/doctor`, `POST /api/v1/fibtitan/plan`, `GET /api/v1/fibtitan/certs/{id}` (`[ticket]`) et `POST /api/v1/fibc/verify` (`verifier: "fibtitan"`) opérationnelles ; confinement serveur `SEC-FS-01` (zéro chemin hôte client HTTP), mode défaut `D-08` (`0 o` résiduel, statistiques + `.cert.json <= 4 Kio` seuls), `exitnorm.go` `ARC-07` et **DTOs `json:"...,string"` (`E-18` fermé, y compris `IndicatorsO1.EstimatedDigits`)** vérifiés.<br>2. **Cockpit Frontend Web & Monorepo (`ENF-11`, `D-10`)** : `FibTitanExpertView.tsx` (`#experts/fibtitan`), vues `Dashboard`/`Studio`/`Benchmarks`/`Conformance`/`FibcInspector`/`History` et `tests/` + `architecture/atlas/` (`12` artefacts, `AGENTS.md` `4 -> 5`) livrés ; `tsc --noEmit`, **`vitest --coverage`** (**couverture bloquante strictement `> 90 %`** sur les fichiers TypeScript/React ajoutés/modifiés : `FibTitanExpertView.tsx`, validateurs, clients API, sans exclusion artificielle ni tests sans assertions réelles `ENF-10`, avec purge de `cockpit/web/coverage/` ou `--coverage.reporter=text` + ajout à `cockpit/.gitignore` `D-08` ; suites `tokensAndConfig`, `academicExport`, `fibTitanExpert`) et Playwright (`smoke-mvp`, `blueprint-refonte`, `v1-workflows`, `v2-colab-mock`) verts à `0` erreur ; conformité stricte `AGENTS.md` (`@layer`, `0` prop `style` inline JSX, WCAG AA/AAA, hors-ligne strict).<br>3. **Préalable sonde live (`< 0,15 CU`) & Niche Colab (`colab/fibtitan.go`)** : sonde sur `A100 --high-mem` mesurant `df -B1 /tmp`, `overlay`, `io_uring`/`O_DIRECT`/`PUNCH_HOLE` et débit R+W `2–4 Gio` ; exécution opt-in `--format sci` (`D-08` : `0` `.fibc` WAN, `0` spill `GDrive`, rejet dur `>= 2T`, purge `/tmp` et arrêt VM immédiat `SessionGuard.Close()`) validant **`F(250B)..F(500B)` (`<= 2 min`, `~0,24–0,37 CU`, `B_leaf_GPU = 8,00 Gio`)**, la double certification (`sm_120` × `sm_80`) et — si sonde `/tmp >= 197 Gio` et `>= 2–3 Go/s` — `F(1T)`, avec `.cert.json <= 4 Kio` signé Ed25519 éphémère et `fibtitan verify` vert localement à `0 CU`. |

---

## 9. Décisions Actées, Registre des Écarts, Risques, Traçabilité & Historique

### 9.1 Décisions Produit et Architecture Actées (`D-01` à `D-10`)

Toutes les décisions produit et architecture sont définitivement tranchées et verrouillées dans `PRD.md` v2.2 et [`ADR-0001` v2.2](docs/adr/0001-architecture-fibtitan.md) :

| ID | Origine / Sujet | Décision actée et justification empirique |
|---|---|---|
| **`D-01`** | `Q-01` *(VHDX `C:` vs NVMe dédié)* | **Double profil disque normatif (§2.2)** : **Profil A** « Station actuelle `C:` (`~412 Gio` utiles conservateurs, VHDX WSL2 `SparseFile` + `ext4 discard` mesuré rendant `95,2 %` des blocs via UNMAP) » comme contrat garanti + **Profil B** « Volume NVMe local étendu (`>= 515 Gio` libres / SSD dédié `>= 1 To`, `0 CU`) ou VM GPU dédiée à NVMe `>= 1 To` » pour `3,21T..4,39T`, gardé *fail-closed* par `min(statfs(spillDir), statfs("/mnt/c"))`. |
| **`D-02`** | `Q-02` *(Calibration `B_leaf_GPU`)* | **Local** : **`B_leaf_GPU = 3 · 2^26` (`1,50 Gio`, $M = 3 \cdot 2^{27} = 3,00\text{ Gio}$ VRAM) + GPU-Garner (`57,3 ms`, `VmHWM ~ 6,0 Gio`, `<= 12,0 Gio` VRAM WDDM)** prouvé optimum par PoC `sm_120` (§2.3, §6.3), libérant `39,0 Gio` RAM pour le cache Toom (`6,00` et `3,00 Gio` supplantés). **Datacenter (`M3`, GPU-Garner `4` tampons)** : `2,50 Gio` `L4 24 Go`, `4,00 Gio` `A100 40 Go`, **`8,00 Gio` `A100/H100 80 Go`**, **`10,00 Gio` `G4 96 Go`** (§3.2). |
| **`D-03`** | `Q-03` *(Ed25519, Merkle & Checkpointing)* | **Extension rétrocompatible `TitanCert v1.1`** actée : racine Merkle RFC 6962 par blocs `.fibc` (défaut `16 Mio`, `< 0,5 %` sur NVMe, preuve `480 o` en `7,3 ms`) + **signature Ed25519 optionnelle (`SEC-CERT-03`)** (clé locale `--sign-key` hors dépôt `0600` ; **clé éphémère RAM de session en `M3` Colab**). **Checkpointing opt-in `M2`** (`--checkpoint-dir`/`--resume`, format `fibtitan-ckpt-v1`) aux frontières `m = floor(N/2)` (`+0,00×` en `M2-A`, `+0,25×` en `SB2x2`) ou `floor(N/4)`, **auto-purgé après succès sauf `--keep-checkpoints` (`D-08`)**. |
| **`D-04`** | `Q-04` *(Plancher `8` premiers)* | **Retrait définitif du plancher `8` premiers** ; plage normative stricte **`16..32` premiers de 63 bits** (`16` par défaut, $P_{\text{miss}}(10\text{T}, 16) \le 2{,}5 \times 10^{-96} \ll 2^{-256}$, `E-08`). |
| **`D-05`** | `Q-05` *(Palier `.fibc` opt-in cible local)* | Grâce à la fusion `bin == sci` (`+0,00×` surcoût transitoire), en mode opt-in `-o`, **`F(0)..F(1T)` `.fibc` est garanti `<= 60 min` sur `C:` (`161,6 Gio`)**, **`F(2T)` `.fibc` tient sur `C:` (`350,2 Gio`, `<= 60 min` sous `io_uring` + GPU-Garner)** et **`F(2,42T)` `.fibc` tient sur `C:` en Mode Compact `SB2x2` (`342,3 Gio`, `> 60 min`)** ; `3,21T..4,39T` relèvent du Profil B (SSD NVMe local dédié `>= 1 To` `0 CU` ou VM GPU dédiée à NVMe `>= 1 To`, hors `/tmp` Colab standard). Par défaut (`D-08`), aucun `.fibc` n'est conservé sur disque. |
| **`D-06`** | `Q-06` *(Approbation `M0`)* | Le statut « bloqué » de `M0` est levé par le propriétaire du dépôt dès fermeture complète de la liste unique des bloqueurs `M0` (§8.4) et passage à `100 %` vert de `./scripts/check.sh` (WSL2 `go 1.26`) et `.\scripts\check.ps1` (Windows). |
| **`D-07`** | `Q-07` *(Codes de sortie `4`/`5`)* | **Réalignement normatif de `FibTitan` sur `ARC-07` avant acceptation `M0`/`M1`** (`ExitRuntimeIO = 4` pour infra/ressource/E-S, `ExitTimeout = 5` pour timeout/signal, `E-17a`), éliminant tout écart avec `FibGPU`, `FibCPUGPU`, `tests/` et `cockpit/internal/adapters/exitnorm.go`. |
| **`D-08`** | Exigence produit `v2.1` *(Libération disque intégrale)* | **Zéro empreinte disque persistante par défaut** : par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`), **`100 %` de l'espace disque temporaire mobilisé pendant le calcul** (`SlabFile`, fichiers `.tmp`, dossiers/trames `--checkpoint-dir` après succès, extents NVMe via `FALLOC_FL_PUNCH_HOLE` + `unlink` + restitution `discard`/SCSI UNMAP sous WSL2 `SparseFile`) est **intégralement libéré à la fin du calcul** (ainsi qu'en cas d'erreur, `--timeout` ou signal `SIGINT`/`SIGTERM`). **Seules les statistiques d'exécution et l'attestation légère du résultat sont préservées** (`TitanCert v1.1` JSON `<= 4 Kio` : `n`, `bitlen`, `limbs`, `sci`, condensats `fibc_sha256`/`boundary_sha256`/`merkle_root_sha256`, `low_limbs`/`top_limbs`, résidus/premiers de défi, `engine`, `regime`, `peak_disk_bytes`, `elapsed_ms`, `ram_peak_bytes`, `local_cu_cost` ; **`0 o` de données de calcul résiduelles**). Même avec `--checkpoint-dir`, la réussite complète purge automatiquement `state_a.fibc`, `state_b.fibc`, `checkpoint.json` et `.fibtitan.lock` (sauf `--keep-checkpoints`), et la persistance `.fibc` (`--format bin -o <path>`) demeure strictement **opt-in**. |
| **`D-09`** | Exigence produit `v2.1` *(Intégration Cockpit 5e moteur)* | **Support complet de `FibTitan` dans le Cockpit (`cockpit/`) en boîte noire strictement découplée (`EF-14`)** : `FibTitan` demeure `100 %` local (`0 CU`, DAG `10/11/4` intact) ; le Cockpit l'intègre au jalon `M3` via `tests/runner/targets.go` (`fibtitan:{cpu,cuda,inproc}`), `cockpit/internal/adapters/fibtitan/` (`0 CU`, défaut `D-08` `0 o` résiduel, confinement `SEC-FS-01`, `exitnorm.go` `ARC-07`), `cockpit/internal/api/` (`doctor`, `plan`, `verify`, `.cert.json` sous `[ticket]`, DTOs `json:"...,string"` `E-18`), un orchestrateur Colab autonome dédié dans `cockpit/internal/colab/fibtitan.go` (résolvant l'asymétrie de `colab/adapter.go` sans importer `FibCPUGPU`), et le frontend `cockpit/web/src/` (`FibTitanExpertView.tsx` 6e onglet + vues existantes conformes `AGENTS.md`), accompagnés de la mise à jour `AGENTS.md` (`4 -> 5`), `tests/` et `architecture/atlas/` (`11 -> 12` artefacts, §6.4). |
| **`D-10`** | Exigence produit `v2.2` *(Couverture de tests bloquante `> 90 %`)* | **Porte qualité bloquante de couverture de tests strictement supérieure à `90 %` (`> 90,0 %`, `ENF-11`)** sur toutes les couches du projet — faisant échouer les scripts de validation dès que la couverture est `<= 90,0 %` (remplaçant et renforçant l'ancien seuil `>= 90 %` d'`AuditCriteria.md`) : (1) **Go (`M0`)** : `> 90 %` statements global sur `FibTitan/internal/...` et `cmd/fibtitan` et `>= 95 %` sur `internal/fibc` et `internal/oracle` via `go test -race -shuffle=on -covermode=atomic -coverprofile <fichier>` (sans `=` en PS 5.1, `HYG-02`), bloquant dans `./scripts/check.sh` (`trap EXIT`) et `.\scripts\check.ps1` (`try-finally`, renforcement `E-14`/`E-20`) ; (2) **C++20 natif (`M1`–`M2`)** : `> 90 %` lignes sur `engines/common/` et `engines/cpu/` via `g++ --coverage` (`gcov`/`gcovr` ou `llvm-cov`, cible `coverage` de `engines/cpu/Makefile` invoquée par `check.sh`) ; (3) **CUDA (`M1`–`M2`)** : `> 90 %` lignes sur le code hôte C++ de `engines/cuda/` (`CudaLeafEngine`, pool `cudaHostAlloc`, 3-streams, `main.cu`) via la cible `coverage-host` (`make -C engines/cuda coverage-host`, `gcov`/`llvm-cov`) *(les kernels device `.cu` n'étant pas instrumentés par `gcov`)* + **100 % des chemins de kernels device** (`P1`/`P2`/`P3`, $r_0 \in \{1,3,5,15\}$, `SQ`/`MUL`, Bailey 4-Step, GPU-Garner) validés sous `compute-sanitizer` ; (4) **Cockpit & Monorepo (`M3`)** : `> 90 %` Go (`go test -coverprofile <fichier>`) sur `cockpit/internal/adapters/fibtitan/`, `cockpit/internal/colab/fibtitan.go` et extensions `exitnorm`/`config`/`api`, et `> 90 %` TypeScript/React (`vitest --coverage`) sur `FibTitanExpertView.tsx`, validateurs et clients API, en complément de Playwright E2E. **Règle anti-triche (`ENF-10`) & Zéro artefact (`D-08`)** : interdiction d'exclure artificiellement des fichiers métier ou d'écrire des tests sans assertions comportementales réelles ; purge garantie de `coverage.out`, `*.gcda`, `*.gcno`, `*.gcov` et `cockpit/web/coverage/` (ou `--coverage.reporter=text` + ajout à `cockpit/.gitignore` en `M3`). |

### 9.2 Registre des Écarts Code Restants (`E-01` à `E-24`)

Un écart se ferme exclusivement par un commit corrigeant le code **et** le test automatisé de non-régression :

| ID | Exigence | Constat vérifié sur `HEAD` | Remédiation exigée | Bloque |
|---|---|---|---|---|
| `E-01` | EF-03, `SEC-CERT-01/02` | `.cert.json` forgé (`~80 ms`) passe `verify` ; `validateCertCore` ne borne pas `c.N` ; `execVerify` sur `.fibc` (`run.go:543-544`) code `ParentCassiniOK`/`StepModOK = true` en dur. | Requalifier sortie `verify` `.cert.json`, borner `c.N`, contrôler `ExactBitlen` 128b (§4.5) et `low_limbs`, supprimer le marquage en dur sur `.fibc`. | `M0` |
| `E-02` | EF-09 | En `sci`/`none`, `fibc_sha256` n'est pas recalculé par Go. | Limite documentée (§5.5) ; en `M1`, passe unique côté worker alimentant SHA-256 et réductions. | `M1` |
| `E-03` | ENF-10, `M0` | `probe.go:220-221` (`syscall.Statfs`) casse `4/10` paquets sous Windows ; boucle infinie `probe.go:214` sur lecteur inexistant ; replis factices RAM/FS. | Scinder `probe_unix.go` / `probe_windows.go` (`kernel32.dll`, `0` dep), arrêt `parent == probePath`, `check.ps1` vert. | `M0` |
| `E-04` | ENF-03, EF-11, `D-08` | `statfs("/tmp")` WSL2 rapporte `939,5 Gio` virtuels au lieu des `~447–480 Gio` de `C:` ; garde *fail-open* si `0`. | Sonde *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))` (`M0`), mesure VHDX sur `F(1T)` et restitution `VHDX_Phys` post-calcul (`M2`). | `M0` / `M2` |
| `E-05` | ENF-04, §3.2 | `probe.go:39` calibre encore `B_leaf = 6,00 Gio` (`OOM > 54 Gio` sous WSL2) et estime `PeakRAM = 48 o × M` sans garde `PeakRAM <= RAMAvail`. | Recalibrer défaut GPU à **`B_leaf_GPU = 3 · 2^26` (`1,50 Gio`)**, modèle RAM-Aware `<= 45 Gio` + garde `PeakRAM <= RAMAvail` + validation `VmHWM`. | `M1` |
| `E-06` | ENF-04, EF-06 | `--engine inproc` accepte tout $N$ sans borne RAM (`1T` -> `485 Gio`). | Plafonner $\mathcal{R}_1$ contre `RAMAvail` (rejet code `4` `ARC-07`). | `M0` |
| `E-07` | ENF-07 | L'invariant AST ignore `cmd.Path = ...` (`protocol.go:143`, `probe.go:234`), imports renommés `os/exec`, `exec.Cmd{}`, `os.StartProcess`, `syscall.Exec`. | Couvrir tous ces vecteurs en AST avec liste blanche (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`). | `M0` |
| `E-08` | EF-09, `D-04` | Plancher résiduel de `8` premiers accepté (`parse.go`, `oracle.go`). | Relever `MinChallengePrimes = 16` strict partout (`16..32`). | `M0` |
| `E-09` | EF-04, §3.2 | `INIT` envoie `leaf_limbs = 0` en `auto` (sans le plan résolu) ; repli `cuda -> cpu` garde la géométrie VRAM. | Transporter `leaf_limbs`, `regime`, `ram_budget_bytes`, `compact_mode` dans `INIT` ; re-planifier sur repli. | `M1` |
| `E-10` | EF-02 | `fastpath.ComputeList` n'exécute pas `dag.Plan` en $\mathcal{R}_1$ ; `INIT` ne transporte que `targets`. | Exécuter `dag.Plan` en $\mathcal{R}_1$ et transmettre/reconstruire le DAG côté worker. | `M1` |
| `E-11` | EF-04, EF-06 | Divergence `plan` vs `calc` sur `N <= 93` avec `--leaf-limbs > 0` (`probe.go:455` vs `run.go:216-217`) et sonde `inproc` (`run.go:160`). | Aligner strictement `probe.go:455` (`opts.LeafLimbsOverride == 0`) et la sonde `plan`/`calc`. | `M0` |
| `E-12` | EF-09, §5.1 | `readNextControlMsg` (`protocol.go:393`) appelle `ReadBytes('\n')` sans `io.LimitReader` ; `RunWorkerProcess` (`L160-163`) attend sans `Kill` sur erreur handshake. | Borner à `MaxLineBytes + 1` via `io.LimitReader` ; appeler `cmd.Process.Kill()` avant `cmd.Wait()` sur erreur. | `M0` |
| `E-13` | `M0`, `PRE-15`/`HYG-10` | WSL2 locale a `go 1.22.2` ; `FibTitan/go.mod` est en `go 1.24` vs **`go 1.26`** sur tout le reste du monorepo. | Installer `go 1.26` dans WSL2, aligner `go.mod` sur **`go 1.26`** et valider `10/10` paquets. | `M0` |
| `E-14` | EF-03, `ENF-11`, `D-10`, §7.2 | `io.ReadAll(f)` non borné (`run.go:467`) ; `printHelp` omet `help`/`--worker-dir` et affiche `<8..32>` ; booléens ignorent `=false` ; `--leaf-limbs 1..31` clampé ; `-o` ignoré en `sci` ; `check.ps1` omet `-covermode=atomic -coverprofile <fichier>` (forme séparée sans `=` en PS 5.1, `HYG-02`), la porte bloquante `> 90 %` (`>= 95 %` `fibc`/`oracle`) et le nettoyage `try-finally` ; `check.sh` omet `-covermode=atomic`, n'applique pas de seuil bloquant `> 90 %` (`>= 95 %` `fibc`/`oracle`), laisse `coverage.out` sans `trap EXIT` et n'invoque pas `make -C engines/cpu coverage`. | Ajouter `io.LimitReader`, corriger `parse.go`/`printHelp`, rejeter `1..31`, et implanter dans `check.sh`/`check.ps1` la porte bloquante **`> 90 %`** global (**`>= 95 %`** `internal/fibc` & `internal/oracle`) avec `-covermode=atomic -coverprofile <fichier>` (sans `=` en PS 5.1, `HYG-02`), nettoyage `trap EXIT`/`try-finally` (`D-08`) et cible C++20 `coverage` (`ENF-11`). | `M0` |
| `E-15` | EF-10, ENF-03 | `toom_ooc.hpp` `M0` mesuré à `3,00–4,25×` (`sci`) / `5,25×` (`bin`). | Implémenter `M2-A` ($D_k$ `{6..2}` complément à deux, `ram_leaf`, RAM-Aware), `M2-C` (`SB2x2` fusionné) et fusion `bin == sci` (§4.4). | `M2` |
| `E-16` | ENF-02, §3.4 | Trafic NVMe `toom_ooc.hpp` `M0` = `98,6×` dès `[4,4]` (`93–242×` sur `1T–4T`). | Refonte `M2-A`/`M2-C` + cache RAM `39 Gio` + `io_uring` `O_DIRECT` `2 Mio` + solveur coût total `T_GPU + T_NVMe` (§4.4, §6.1). | `M2` |
| `E-17` | §7.2, §8.1 | **(a) `M0`** : version `0.2.0-m2` (`parse.go:18`), inversion codes `4`/`5` vs `ARC-07` (`D-07`), absence `MarkdownLinksValid`. **(b) `M1` C++20** : `SlabFile` `tracker==nullptr` (`id=1`) & `pwrite==0`, `ThreadPool` exception safety, `format_scientific_61` gardes d'entrée, `toom_ooc` bornes & `s_div15` 2 passes. | **(a)** Passer à `0.1.0-m0`, réaligner `ExitRuntimeIO = 4` / `ExitTimeout = 5` (`ARC-07`), ajouter `MarkdownLinksValid`. **(b)** Corriger les points C++20 sous `ASan/UBSan`. | `M0` *(a)* / `M1` *(b)* |
| `E-18` | `CKP-FE-06`, `EF-14`, §6.4 | `TitanCertificate` (`oracle.go:114-126`), `renderCalcResult --json` (`run.go:400-415`) et `cockpit/internal/config/types.go:383` (`IndicatorsO1.EstimatedDigits`) émettent des `uint64 > 2^53 - 1` en nombres JSON bruts (perte de précision en JS dès $N = 2{,}5 \times 10^{18}$). | Dans le Cockpit `M3`, passer `IndicatorsO1.EstimatedDigits` et **tous** les `uint64` / `[]uint64` des DTOs REST `FibTitan` en chaînes (`json:"...,string"`) côté Go et `string`/`BigInt` côté TS. | `M3` |
| `E-19` | `ARC-06`, ENF-09 | `protocol.go:153-154` accumule `cmd.Stderr` dans un `bytes.Buffer` non borné (risque OOM sur worker bavard). | Remplacer par un tampon circulaire borné à `<= 64 Kio`. | `M0` |
| `E-20` | `ARC-08`, `PROTO-04`, `HYG-01..12`, `ENF-11`, `D-10` | `invariants_test.go` n'a que `3` tests et `0` test négatif (vs `13` sous-tests `TestRepoInvariants` + `TestInvariantCheckersRejectViolations` dans `FibCPUGPU`). | Ajouter : `\r` seul + BOM UTF-16 (`HYG-01`), règles PS 5.1 complètes (`Set-StrictMode`, `$ErrorActionPreference`, `&&` / `\|\|` / `$IsWindows` / `-coverprofile=`, `HYG-02`), `.golangci.yml` v2 (`PRE-04`) + contrôle des directives `#pragma` d'ignorance de diagnostic (`HYG-04`), `NoBase10Residuals` (`HYG-05`), `replace/exclude/retract/toolchain/tool` (`HYG-08`), `tests` dans `neighborPrefixes` (`ARC-01`), `*ast.BinaryExpr` (`PRE-02`), `trap EXIT` / `try-finally` + Go `>= 1.26` + `-covermode=atomic` + seuils bloquants stricts **`> 90 %`** global et **`>= 95 %`** `internal/fibc` & `internal/oracle` (`HYG-03`, `ENF-11`, `D-10`, zéro exclusion artificielle `ENF-10`), `*.key`/`*.pem`/`coverage.out`/`*.gcda`/`*.gcno`/`*.gcov` dans `.gitignore` (`HYG-12`, `D-08`), et tests négatifs (`PROTO-04`). | `M0` |
| `E-21` | `ENG-ALL-01`, EF-01 | `ParseIndex` (`parse.go:62`) accepte espaces (`TrimSpace`), zéros de tête (`"00010"`) et `"_10_"`. | Durcir `ParseIndex` selon `ENG-ALL-01` (chiffres stricts, `_` interne seul, zéro espace). | `M0` |
| `E-22` | §4.4, §4.5 | `round_bf_to_u128` (`sha256_sci61.hpp:424`) indexe hors bornes si `e2 > 768` sans garde `bitlen <= 2^61` ; `toom_ooc.hpp:600-606,737-745` abandonne `.sign` sans assertion ; commentaires périmés `ntt_15smooth_3p64.hpp:144` (`35` vs `166` ops) et `fastpath.go:2`/`dag/planner.go:18`. | Ajouter les gardes/assertions C++20 et actualiser les commentaires lors du passage 2-carrés `V3`. | `M1` / `M2` |
| `E-23` | §4.2, `K4` | Scaling multi-thread cassé dans `ntt_15smooth_3p64.hpp` : **`2,00×`** (`3·2^20`) et **`1,61×`** (`15·2^18`) sur 24T (`num_blocks ∈ {2,4}` mono-thread, `r0` séquentiels, `from_u64`/point-mul mono-thread, false sharing `parallel_pool.hpp:77,108`). | Paralléliser les `r0` blocs, `num_blocks < 24`, `from_u64`/point-mul et ajouter `alignas(64)` + chunking dans `parallel_pool.hpp`. | `M1` |
| `E-24` | ENF-02, §3.4 | `titan::common::Sha256` scalaire plafonne à **`405,2 MiB/s` (`0,42 Go/s`)** (`6,9 min` à `2T`, `13,8 min` à `4T`). | Ajouter une voie rapide **`SHA-NI`** (`<immintrin.h>`, dispatch `__builtin_cpu_supports("sha")`, `0` dép.) atteignant `~2,0–2,5 Go/s`. | `M2` |

### 9.3 Registre des Risques (`R-01` à `R-08`)

| ID | Risque | Probabilité | Impact | État & Atténuation |
|---|---|---|---|---|
| `R-01` | Croissance du VHDX WSL2 saturant `C:` malgré `PUNCH_HOLE`. | **Faible (atténué empiriquement)** | Élevé | Prouvé sur l'hôte (`SparseFile` + `ext4 discard` : `95,2 %` restitués sur `C:` en `~1 s`, réutilisation d'extents `+0 o` `[MESURÉ]`). Regrouper `PUNCH_HOLE` par `4–16 Mio`, purge intégrale post-calcul (`D-08`), plancher conservateur `412 Gio`, mesure de confirmation `VHDX_Phys` à `F(1T)` (`M2`). |
| `R-02` | OOM hôte WSL2 (`50,98 Gio`) ou pagination WDDM VRAM. | **Atténué par conception** | Élevé | Résolu par `B_leaf_GPU = 1,50 Gio` + GPU-Garner (`<= 12,0 Gio` VRAM WDDM, `VmHWM ~ 6,0 Gio`, budget `RAM_tot <= 45 Gio` `[MESURÉ]`/`[DÉRIVÉ]`). |
| `R-03` | Chute du débit NVMe soutenu post-cache SLC sous `3,0 Go/s` sur `100+ Gio`, faisant dépasser `60 min` à `1,5T`/`2T`. | Moyenne | Moyen à Élevé | `F(1T)` reste garanti `<= 60 min` même à `3,0 Go/s` (`28 min`) ; valider le débit soutenu réel de `io_uring` `O_DIRECT` sur `F(500B)`/`F(1T)` avant d'engager `F(2T)` ; `checkpointing` protège les longues exécutions (auto-purgé après succès `D-08`). |
| `R-04` | Usure TBW du SSD grand public (trafic R+W `~4,0 / 12,8 / 44,6 Tio`, soit **`~1,4 / 4,5 / 16 Tio` écrits TBW** à `1T` / `2T` / `4T` après `M2` `[DÉRIVÉ]`, contre `~76 Tio` R+W sans refonte). | Modérée | Moyen | Interdire toute campagne `>= 1T` avant fermeture de `E-15`/`E-16` ; réserver `>= 3T` à un SSD dédié `>= 1 To` (`0 CU`) ou une VM GPU dédiée à NVMe `>= 1 To` (hors `/tmp` Colab standard) ; suivi SMART TBW. |
| `R-05` | Bridage thermique sur portable (`RTX 5080 Laptop`, `275HX`) lors de campagnes `20–55 min`. | **Faible à Modérée** | Moyen | **`0,0 %` de bridage mesuré sur `55,3 s`** (`70–71 °C`, `158 W < 175 W`, GDDR7 `14 001 MHz` `[MESURÉ]`) ; marge conservative `5–10 %` retenue dans §3.4 (GPU = `10–15 %` de `T_tot` à `2T`). |
| `R-06` | Sur-confiance dans un `.cert.json` seul pris pour une preuve opposable. | Faible post-`SEC-CERT-01` | Élevé | Libellé explicite de `verify`, `SEC-CERT-01..03`, preuve de bout en bout réservée au `.fibc` opt-in (et racine Merkle `v1.1`). |
| `R-07` | Régression d'intégration Cockpit/harnais liée aux codes `4`/`5`. | **Éliminé (`D-07`)** | Moyen | Tranché par réalignement strict sur `ARC-07` avant acceptation `M0`/`M1` (`E-17a`). |
| `R-08` | Blocage `/tmp` (`overlay` `~166–226 Gio`), expiration proxy SSH (`50/60 min`), préemption ou `HTTP 503` (`G4`/`H100`) sur Google Colab `M3`. | **Élevée hors niche RAM** | Moyen | Recadrage `M3` sur la niche `100 %` RAM `0-spill` `F(250B)..F(500B)` (`~1,1–1,7 min`, `A100 80 Go`, mode `sci <= 4 Kio`), sonde pré-vol `< 0,15 CU` avant tout code `M3` pour trancher `F(1T)`, et relocalisation de `F(4T)..F(4,39T)` sur SSD local `>= 1 To` ou VM GPU dédiée (§6.4). |

### 9.4 Matrice de Traçabilité & Non-Objectifs

| Domaine | Exigences couvertes | Preuve / Suite de vérification | Jalon de fermeture |
|---|---|---|---|
| **Calcul, DAG, CLI & Plan** | `EF-01`, `EF-02`, `EF-04`, `EF-05`, `EF-06`, `ENF-05`, `D-08` | `internal/{cli,fastpath,dag,sysinfo}` + tests auto `0`-sonde, latence `F(10)` & `0 o` résiduel | `M0` (`R0/R1`) / `M1` (`R2`, DAG `E-10`) |
| **Codec `"FIBC"` v1, `sci61` & `bitlen` 128b** | `EF-07`, `EF-08`, `SEC-CERT-02` | `internal/fibc`, `contracts/` (`6/6` + `F(1M)`), fuzzers, `ExactBitlen` 128b | `M0` |
| **Protocole `v4`, `TitanCert v1/v1.1` & Sécurité** | `EF-03`, `EF-09`, `ENF-01`, `ENF-06`–`ENF-11`, `SEC-CERT-01/03`, `D-08`, `D-10` | `internal/{oracle,protocol}`, `internal/invariants_test.go` (`E-07`, `E-20`), Merkle & Ed25519, couverture `>= 95 %` `internal/oracle` & `> 90 %` global | `M0` (`v1`, `16..32`) / `M1` (`v1.1`, `E-02`) |
| **Out-of-Core `K2`, `io_uring`, CUDA & Checkpointing** | `EF-10`, `EF-11`, `EF-12`, `EF-13`, `ENF-02`, `ENF-03`, `ENF-04`, `ENF-09`, `ENF-11`, `D-08`, `D-10` | `test_titan_m1_m2` (`ASan/UBSan`), `make -C engines/cpu coverage` (`> 90 %`), `make -C engines/cuda coverage-host` (`> 90 %`) + 100 % chemins kernels `compute-sanitizer`, assertions `0 o` résiduel & `VHDX_Phys`, campagne Profil A (`250B..2T`) | `M1` (`R2`, GPU-Garner) / `M2` (`R3`, `D_k`/`SB2x2`, ckpt auto-purgé) |
| **Cockpit, Colab & Intégration Monorepo** | `EF-14`, `ENF-08`, `ENF-11`, `SEC-CU-01`, `E-18`, `D-08`, `D-09`, `D-10` | `cockpit/` (`go test -race -covermode=atomic -coverprofile <fichier>` `> 90 %`, `invariants_test.go`, `vitest --coverage` `> 90 %`, Playwright), sonde `/tmp` `< 0,15 CU`, `AGENTS.md`, `tests/`, `architecture/atlas/` | `M3` |
| **Qualité & Couverture de tests bloquante (`> 90 %`)** | `ENF-10`, `ENF-11`, `D-10`, `D-08`, `E-14`, `E-20` | `./scripts/check.sh` (`trap EXIT`) & `.\scripts\check.ps1` (`try-finally`, `-coverprofile <fichier>` sans `=`) (`> 90 %` Go / `>= 95 %` `fibc` & `oracle`), `make -C engines/cpu coverage` (`gcov`/`gcovr`/`llvm-cov` `> 90 %`), `make -C engines/cuda coverage-host` (`> 90 %`) + 100 % chemins kernels `compute-sanitizer`, Cockpit Go `> 90 %` + `vitest --coverage` `> 90 %`, purge `coverage.out`/`.gcda`/`.gcno`/`.gcov`/`cockpit/web/coverage/` | `M0`–`M3` (continu) |

**Non-objectifs explicites (`SEC-CERT-04`)** : (1) preuve d'exactitude succincte opposable à un tiers sans `.fibc` ni recalcul indépendant ; (2) exécution distribuée multi-machines (Colab `M3` reste mono-instance opt-in) ; (3) formats autres que `"FIBC"` v1, `sci` et `TitanCert v1/v1.1` ; (4) garantie `<= 60 min` en local sur un seul NVMe ou sur le `/tmp` éphémère de Google Colab standard (`~166–226 Gio`) pour `F(3,21T)..F(4,39T)` (réservé au Profil B SSD local `>= 1 To` `> 60 min` ou à une VM GPU cloud dédiée à NVMe `>= 1 To` `>= 5 Go/s`) ; (5) workers natifs compilés sous Windows MSVC (la cible native des workers C++20/CUDA est WSL2/Linux) ; (6) conservation par défaut sur disque du binaire `.fibc` ou des trames de checkpoint après succès (strictement opt-in via `--format bin -o` / `--keep-checkpoints`, `D-08`).

### 9.5 Historique Concis des Révisions

| Version | Date | Résumé des changements |
|---|---|---|
| `1.0` | 2026-12-22 | Version initiale fondatrice (commit `aed2ef4`). |
| `1.1` | 2026-12-22 | Première consolidation d'audit : requalification de `TitanCert v1`, correction des dimensions exactes et ajout du registre §9. |
| `1.2` | 2026-12-22 | Consolidation autonome post-triple audit : suppression des liens morts, identification des écarts `E-01..E-17` et spécification préliminaire de la refonte $D_k$. |
| `2.0` | 2026-12-22 | Refonte de référence autonome appuyée par 3 campagnes PoCs `[MESURÉ]` (Algèbre/OOC, CUDA `sm_120`, Systèmes/Sécurité ; §2.3) et amendement `ADR-0001` v2.0 : 2-carrés `V3`, pebbling `1,500×`, `M2-A`/`M2-C` (`bin == sci`), `B_leaf_GPU = 1,50 Gio` + GPU-Garner `57,3 ms`, `io_uring` `O_DIRECT`, VHDX `SparseFile`/UNMAP & `statfs("/mnt/c")`, `bitlen` 128b, `TitanCert v1.1` (`16..32` strict), checkpointing `M2`, double profil disque, `go 1.26` + `ARC-07`, `D-01..D-07`, `E-01..E-24`. |
| `2.1` | 2026-12-22 | Exigence « zéro empreinte disque persistante par défaut » (`D-08`), spécification complète de la mise à jour Cockpit (`cockpit/`) 5e moteur (`EF-14`, `D-09`) & alignement factuel Google Colab `M3` / `B_leaf_GPU` Datacenter (et `ADR-0001` v2.1) : (1) libération intégrale (`100 %`) de tout l'espace disque temporaire après calcul (`SlabFile`, `.tmp`, purge automatique de `--checkpoint-dir` après succès sauf `--keep-checkpoints`, `PUNCH_HOLE` + `unlink` + `discard`/UNMAP WSL2) afin de ne préserver que les statistiques et `TitanCert v1.1 <= 4 Kio` (`0 o` de données résiduelles, `.fibc` strictement opt-in), assertions explicites `0 o` résiduel en §8.3–8.4 (`M0`/`M2`) ; (2) spécification fichier-par-fichier de la mise à jour `cockpit/` (`EF-14`, `D-09`, §6.4, §8.2 Poste 10, §8.3–8.4 `M3`) couvrant backend Go (`tests/runner/targets.go`, `config/types.go` `SEC-FS-01` & DTOs `string` `E-18`, `adapters/fibtitan`, `exitnorm.go` `ARC-07`, `api/`, `fibcapi/`, `preflight/`, `scheduler/`, `store/`, `colab/fibtitan.go`, `invariants_test.go`), frontend `cockpit/web/src/` (`FibTitanExpertView.tsx` 6e onglet + vues existantes conformes `AGENTS.md`), `tests/` et `architecture/atlas/` (`11 -> 12` artefacts) ; (3) correction de `B_leaf_GPU` Datacenter GPU-Garner `4` tampons en §3.2 (`2,50` `L4`, `4,00` `A100 40 Go`, `8,00` `A100/H100 80 Go`, `10,00 Gio` `G4 96 Go`) et recadrage factuel Colab `M3` (`/tmp` `~166–226 Gio`, proxy `60 min`, `HTTP 503` `G4`/`H100`, niche `F(250B)..F(500B)` tout-RAM `sci`, `F(1T)` conditionnel sonde `/tmp` `< 0,15 CU`, relocalisation `F(4T)..F(4,39T) <= 60 min` sur VM GPU dédiée à NVMe `>= 1 To`, `R-08`). |
| **`2.2`** | **2026-12-22** | **Exigence bloquante de couverture de tests strictement supérieure à `90 %` (`ENF-11`, `D-10`, alignement `ADR-0001` v2.2)** : (1) ajout de `ENF-11` (§1.3, TdM, §9.4) et `D-10` (§9.1) remplaçant partout l'ancien seuil `>= 90 %` par un **seuil bloquant strict `> 90,0 %`** (`<= 90,0 %` faisant échouer les portes qualité) ; (2) périmètre multi-couches précis et vérifiable sur **Go `M0`** (`> 90 %` statements global et `>= 95 %` sur `internal/fibc` & `internal/oracle` via `go test -race -shuffle=on -covermode=atomic -coverprofile <fichier>` sans `=` en PS 5.1 `HYG-02`, bloquant dans `check.sh`/`check.ps1` avec `trap EXIT`/`try-finally`, renforcement `E-14` et `E-20`), **C++20 `M1`–`M2`** (`> 90 %` lignes via `g++ --coverage` / `gcov`/`gcovr` ou `llvm-cov`, cible `coverage` dans `engines/cpu/Makefile` invoquée par `check.sh`), **CUDA `M1`–`M2`** (`> 90 %` lignes sur le code hôte C++ via cible `coverage-host` `gcov`/`llvm-cov` — kernels `.cu` non instrumentés par `gcov` — complétée par **100 % des chemins de kernels device** validés sous `compute-sanitizer`), et **Cockpit & Monorepo `M3`** (`> 90 %` Go via `go test -coverprofile <fichier>` et `> 90 %` TypeScript/React via `vitest --coverage` en complément de Playwright) ; (3) règle anti-triche (`ENF-10` : zéro exclusion artificielle de fichiers métier, assertions comportementales réelles), purge garantie des profils (`coverage.out`, `*.gcda`, `*.gcno`, `*.gcov`, `cockpit/web/coverage/` ou `--coverage.reporter=text` + `cockpit/.gitignore`, `D-08`), propagation cohérente en §6.4, §8.1–§8.4 (`M0`–`M3`), §9.1–§9.5, Annexe A et Annexe B. |

---

## Annexe A — Commandes Rapides de Démarrage sur le Poste Local

Toutes les commandes ci-dessous s'exécutent hors-ligne à **`0 CU`**. Sous WSL2, toujours placer le dépôt sur le système de fichiers natif `ext4` (`$HOME/...`) et **éviter `/mnt/c/...`** pour les compilations et les fichiers de spill (la passerelle 9P ne supporte pas le *hole punching* `ext4`).

### A.1 Validation Immédiate du Socle `M0` (WSL2 / Windows PowerShell 5.1)

```bash
# WSL2 Ubuntu 24.04 LTS — prérequis : toolchain Go >= 1.26 dans le PATH (E-13)
cd <racine-dépôt>/FibTitan
go version
# Porte bloquante ENF-11/D-10 : -covermode=atomic > 90 % global (>= 95 % internal/fibc & internal/oracle), purge trap EXIT (D-08)
./scripts/check.sh

./build/fibtitan doctor --json
./build/fibtitan calc 10 --json
# Mode défaut D-08 (zéro empreinte disque persistante : statistiques & certificat <= 4 Kio seuls)
./build/fibtitan calc 1M --cert-out /tmp/fib_1M.cert.json --json
./build/fibtitan verify /tmp/fib_1M.cert.json --json
# Mode opt-in --format bin -o (preuve bout-en-bout sur .fibc)
./build/fibtitan calc 1M -o /tmp/fib_1M.fibc --cert-out /tmp/fib_1M.cert.json --json
./build/fibtitan verify /tmp/fib_1M.fibc --challenge-primes 32 --json
./build/fibtitan list 10,93,94,100K,100_005,300K --json
./build/fibtitan plan 1T --engine cuda --format sci --punch-hole --json
./build/fibtitan plan 2T --engine cuda --format sci --punch-hole --json
```

```powershell
# Windows 11 — Windows PowerShell 5.1 (après fermeture de E-03 ; 6/10 paquets passent avant E-03)
Set-Location <racine-dépôt>\FibTitan
# Porte bloquante ENF-11/D-10 : -covermode=atomic > 90 % global (>= 95 % internal/fibc & internal/oracle), purge try-finally (D-08)
.\scripts\check.ps1
.\build\fibtitan.exe calc 10 --json
.\build\fibtitan.exe verify contracts\fib_94.fibc --json
```

### A.2 Compilation & Validation Déterministe des Workers Natifs `M1`/`M2`

```bash
cd <racine-dépôt>/FibTitan
free -h && nvcc --version && nvidia-smi --query-gpu=name,compute_cap,memory.total --format=csv
make build-go build-cpu build-cuda
# Couverture C++20 > 90 % lignes (g++ --coverage + purge .gcda/.gcno/.gcov, ENF-11/D-08) & portes Go (> 90 % / >= 95 % fibc & oracle)
make -C engines/cpu coverage
make -C engines/cuda coverage-host
./scripts/check.sh

# Validation déterministe Out-of-Core R3 (< 1 s) — doit produire le SHA-256 canonique de F(1M)
./build/fibtitan calc 1M --engine cpu  --leaf-limbs 64 --spill-dir /tmp --punch-hole --json
./build/fibtitan calc 1M --engine cuda --leaf-limbs 64 --spill-dir /tmp --punch-hole --json
```

### A.3 Campagne Locale `0 CU` selon le Double Profil Disque (Mode Défaut `D-08` `0 o` Résiduel)

```bash
mkdir -p /var/tmp/fibtitan_spill ~/fibtitan_certs ~/fibtitan_ckpt

# Profil A — Station actuelle C: (~412 Gio utiles) : mode défaut D-08 (--format sci, sans -o ni --keep-checkpoints)
# 100 % de l'espace disque temporaire (spill + checkpoints après succès) est libéré ; seuls ~/fibtitan_certs/*.cert.json (<= 4 Kio) subsistent.
./build/fibtitan calc 250B --engine cuda --spill-dir /var/tmp/fibtitan_spill \
    --punch-hole --cert-out ~/fibtitan_certs/fib_250B.cert.json --timeout 60m --json
./build/fibtitan calc 1T --engine cuda --spill-dir /var/tmp/fibtitan_spill --punch-hole \
    --checkpoint-dir ~/fibtitan_ckpt --cert-out ~/fibtitan_certs/fib_1T.cert.json --timeout 60m --json

# Profil A — F(2T) (<= 60 min sous GPU-Garner + io_uring, 350,2 Gio pic transitoire -> 0 o résiduel)
./build/fibtitan calc 2T --engine cuda --spill-dir /var/tmp/fibtitan_spill --punch-hole \
    --checkpoint-dir ~/fibtitan_ckpt --cert-out ~/fibtitan_certs/fib_2T.cert.json --timeout 60m --json

# Profil A — F(2,42T) Mode Compact SB2x2 (342,3 Gio sans ckpt / 391,2 Gio transitoire avec ckpt auto-purgé <= 412 Gio, > 60 min)
./build/fibtitan calc 2420B --engine cuda --compact sb2 --format sci -p 34 --challenge-primes 32 \
    --spill-dir /var/tmp/fibtitan_spill --punch-hole \
    --checkpoint-dir ~/fibtitan_ckpt --cert-out ~/fibtitan_certs/fib_2_42T.cert.json --json

# Vérification D-08 : 0 octet résiduel dans --spill-dir et --checkpoint-dir (seuls les certificats <= 4 Kio subsistent)
test -z "$(ls -A /var/tmp/fibtitan_spill)" && test -z "$(ls -A ~/fibtitan_ckpt)"

# Opt-in explicite (preuve bout-en-bout ou parité inter-moteurs) : conservation de .fibc via --format bin -o
./build/fibtitan calc 1T --engine cuda --format bin -o /var/tmp/fibtitan_spill/fib_1T.fibc \
    --spill-dir /var/tmp/fibtitan_spill --punch-hole --merkle-chunk 16M \
    --cert-out ~/fibtitan_certs/fib_1T_bin.cert.json --timeout 60m --json

# Re-vérification locale (< 2 ms) de la cohérence des attestations (preuve bout-en-bout sur .fibc opt-in)
for cert in ~/fibtitan_certs/*.cert.json; do ./build/fibtitan verify "$cert" --json; done
```

---

## Annexe B — Glossaire Condensé & Références Croisées Monorepo

### B.1 Glossaire Technique & Mathématique `FibTitan`

| Terme / Symbole | Définition normative |
|---|---|
| **`15-Smooth NTT`** | Transformée de longueur $M = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5, 15\}$, $k \le 32$, $\gcd = 15 \cdot 2^{32}$) en base directe $2^{64}$, sans permutation bit-reversal globale. |
| **`ARC-07`** | Convention de codes de sortie du monorepo : `0` succès, `2` usage, `3` intégrité/format, **`4` infra/ressource/E-S**, **`5` timeout/signal** (`D-07`). |
| **`ExactBitlen` 128b** | Calcul exact en virgule fixe 128 bits (`bits.Mul64`, `0` `float64`, `1,18 ns/op`, marge `30,79×` / `4,94` bits) de $\text{bitlen}(F(N))$ sur `[0, 2,5·10^18]` (`SEC-CERT-02`). |
| **`"FIBC"` v1** | Format binaire canonique inter-moteurs (`24 + 8L` octets LE, `MaxBitlen = 2^61`), support de la preuve probabiliste vérifiable de bout en bout. |
| **`GPU-Garner`** | Reconstruction CRT 192 bits + propagation de retenue exécutée en VRAM (`57,30 ms` à `M = 3·2^27`, `224,9 Go/s` GDDR7, `VmHWM ~ 6,0 Gio`). |
| **`io_uring` (`SYS_io_uring_setup`)** | Interface noyau Linux asynchrone utilisée sans dépendance `liburing` avec `O_DIRECT` `2 Mio` `QD=16` et `fallocate` roulant (`5,17 Go/s` R+W, `0` pollution page cache). |
| **`M2-A` / `M2-C` (`SB2x2`)** | Les deux modes OOC `M2` : `M2-A` Toom incrémental $D_k \cdot C(X)$ (`{6..2}` complément à deux, `2,00–2,33×`) et `M2-C` Mode Compact `SB2x2` fusionné (`1,75–1,83×`), tous deux à `bin == sci`. |
| **Plancher de pebbling (`1,500×`)** | Borne inférieure mathématique de pic disque pour tout $C = A \cdot B$ conservé jusqu'au défi sans recalcul ($C_{L/2-1}$ dépend de `100 %` de `A` et `B`). |
| **Sinclair-7 & `ForbiddenPrimes` (`42`)** | Base déterministe de 7 témoins Miller-Rabin sur `uint64` et liste des `42` premiers exclus de tout défi `16..32` premiers de 63 bits. |
| **Takahashi-GMP 2-carrés (`V3`)** | Récurrence intérieure à 2 carrés purs sur $(F(m), F(m+1))$ + pas final unifié Lucas 1-produit $L(k) = 2F(k+1) - F(k)$ (`-33,3 %` de feuilles intérieures). |
| **`TitanCert v1 / v1.1`** | Attestation JSON (`<= 4 Kio`) d'intégrité d'exécution (`16..32` premiers stricts, double engagement, `sci61`), étendue en `v1.1` par les statistiques d'exécution (`D-08`), la racine Merkle RFC 6962 et la signature Ed25519 optionnelle (`SEC-CERT-03`) — seul artefact persistant par défaut. |
| **Zéro empreinte disque persistante (`D-08`)** | Règle par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`) libérant `100 %` de l'espace disque temporaire (`SlabFile`, `.tmp`, checkpoints après succès, `PUNCH_HOLE` + `unlink` + `discard`/UNMAP WSL2) pour ne conserver que `<= 4 Kio` de statistiques/attestation (`0 o` de données de calcul). |
| **Couverture bloquante `> 90 %` (`ENF-11`, `D-10`)** | Porte qualité bloquante strictement `> 90,0 %` (`<= 90,0 %` $\implies$ échec) sur Go (`M0`, `>= 95 %` `internal/fibc` et `internal/oracle`, `-covermode=atomic -coverprofile <fichier>`), C++20 (`M1`–`M2`, `g++ --coverage`), code hôte CUDA (`M1`–`M2`, cible `coverage-host` + 100 % chemins kernels sous `compute-sanitizer`) et Cockpit Go + TypeScript/Vitest (`M3`), sans exclusion artificielle (`ENF-10`) ni artefact de couverture résiduel (`coverage.out`, `.gcda`/`.gcno`/`.gcov`, `cockpit/web/coverage/`, `D-08`). |

### B.2 Références Croisées du Monorepo `agbruneau/Fibonacci`

| Artefact / Module du Monorepo | Chemin relatif depuis `FibTitan/` | Relation architecturale avec `FibTitan` |
|---|---|---|
| **Présentation racine du Monorepo** | [`../README.md`](../README.md) | Point d'entrée général (à amender en `M3` pour le 5e moteur). |
| **Règles globales & Invariants** | [`../AGENTS.md`](../AGENTS.md) | Hors-ligne strict, boîte noire, `SEC-CU-01`, zéro contournement (extension `4 -> 5` moteurs en `M3`). |
| **Critères d'audit & Portes Qualité** | [`../AuditCriteria.md`](../AuditCriteria.md) | Référentiel monorepo (seuil historique `>= 90 %` Go dépassé et renforcé en **`> 90 %`** strict multi-couches + `>= 95 %` `fibc`/`oracle` par `ENF-11`/`D-10`), `ARC-07`, `ARC-08`, `PRE-15`/`PRE-16`, `HYG-01..12`, `CKP-FE-06`. |
| **Suite de Parité Inter-Moteurs** | [`../tests/README.md`](../tests/README.md) | Harnais de parité croisée accueillant `FibTitan` en boîte noire (`M3`). |
| **ADR fondateur amendé (`v2.2`)** | [`docs/adr/0001-architecture-fibtitan.md`](docs/adr/0001-architecture-fibtitan.md) | Décisions architecturales `FibTitan` alignées sur `PRD.md` v2.2. |
| **Garde-fous AST & DAG `FibTitan`** | [`internal/arch_test.go`](internal/arch_test.go) · [`internal/invariants_test.go`](internal/invariants_test.go) | Bijection `10/11/4`, `0` dep, `SEC-EXEC-01`, UTF-8/LF, PS 5.1 (`E-07`, `E-20`). |
| **Build & Scripts de contrôle** | [`Makefile`](Makefile) · [`scripts/check.sh`](scripts/check.sh) · [`scripts/check.ps1`](scripts/check.ps1) | Portes de compilation, couverture bloquante `> 90 %` (`ENF-11`, purge profils `D-08`) et validation WSL2/Linux et Windows PS 5.1. |
| **Moteur #1 — `FibCPU`** | [`../FibCPU/README.md`](../FibCPU/README.md) | Référence Go pure base $2^{64}$ ayant introduit `"FIBC"` v1. |
| **Moteur #2 — `FibPolyglotte`** | [`../FibPolyglotte/README.md`](../FibPolyglotte/README.md) | Parité croisée 4 langages (`F(0)..F(10B)`, `F(10)` `6,0–41,2 ms`). |
| **Moteur #3 — `FibGPU`** | [`../FibGPU/README.md`](../FibGPU/README.md) | Prototype `cpu-flint` + `cuda-ntt` 2×64b (plafond mesuré `~37,1 B`). |
| **Moteur #4 — `FibCPUGPU`** | [`../FibCPUGPU/README.md`](../FibCPUGPU/README.md) · [`../FibCPUGPU/docs/audits/j2-cuda-100b.md`](../FibCPUGPU/docs/audits/j2-cuda-100b.md) · [`../FibCPUGPU/ANALYSE_SOLUTIONS_CANDIDATES.md`](../FibCPUGPU/ANALYSE_SOLUTIONS_CANDIDATES.md) | Prédécesseur hybride 3×64b `5-smooth` (mesures étalons `320,8 ms`/`3,59 s` sur `F(1M)` CUDA, `432,90 s` `100B`, `37,1 B` `FibGPU`). |
| **Architecture Globale & Atlas** | [`../architecture/SAD-architecture-detaillee.md`](../architecture/SAD-architecture-detaillee.md) · [`../architecture/atlas/README.md`](../architecture/atlas/README.md) | SAD système et Atlas accueillant le 5e moteur (`M3`). |
| **Cockpit Web Local** | [`../cockpit/README.md`](../cockpit/README.md) | Pilotage local `127.0.0.1` (`0 CU`, boîte noire `--json`, `adapters/fibtitan`, `FibTitanExpertView.tsx`, DTOs `string` `E-18`, `EF-14`, `D-09`). |
