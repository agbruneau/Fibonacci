# Solution Architecture Document (SAD) — Plateforme `Fib`

> **Référence d'architecture (*Approved Architecture Baseline*)** · **Version** : `3.0.0` · **Date** : `2027-01-02` · **Profil** : `GREENFIELD` · **Licence** : Apache-2.0 ([`agbruneau/Fibonacci`](../README.md)).
> Structuré selon le cadre normatif du *Solutions Architect's Handbook (Fourth Edition)*, chapitre 17 [[1]](REFERENCES.md#ref-1). Ce document présente la synthèse exécutive et multi-vues de la solution ; les analyses thématiques approfondies résident dans les documents satellites de [`Docs/`](README.md) et les spécifications internes dans [`CPU/docs/`](../CPU/docs/ARCH.md), [`GPU/docs/`](../GPU/docs/ARCH.md) et [`Colab/docs/`](../Colab/docs/ARCH.md).

---

## Table des matières

- [0. Contrôle du document, profil architectural et matrice des vues](#0-contrôle-du-document-profil-architectural-et-matrice-des-vues)
- [1. Vue d'ensemble de la solution](#1-vue-densemble-de-la-solution)
- [2. Contexte d'affaires et exigences non fonctionnelles](#2-contexte-daffaires-et-exigences-non-fonctionnelles)
- [3. Vue conceptuelle de la solution](#3-vue-conceptuelle-de-la-solution)
- [4. Architecture de la solution](#4-architecture-de-la-solution)
- [5. Livraison de la solution et gouvernance AI-DLC](#5-livraison-de-la-solution-et-gouvernance-ai-dlc)
- [6. Gestion, observabilité et continuité des opérations](#6-gestion-observabilité-et-continuité-des-opérations)
- [7. Risques résiduels, enjeux ouverts et cycle de vie du SAD](#7-risques-résiduels-enjeux-ouverts-et-cycle-de-vie-du-sad)

---

## 0. Contrôle du document, profil architectural et matrice des vues

### 0.1 Métadonnées et gouvernance

| Attribut | Valeur |
|---|---|
| **Solution / Portefeuille** | Plateforme `Fib` — Calcul multiprécision exact Fibonacci $F(N)$ & Lucas $L(N)$, attestation cryptographique et Cockpit Web local (`github.com/agbruneau/Fib/*`) |
| **Architecte & Commanditaire** | André-Guy Bruneau (`agbruneau`), Mainteneur principal et Solutions Architect |
| **Profil architectural actif** | **`GREENFIELD` déterministe** — conception native sans dette patrimoniale ; souveraineté locale (`0 CU / 0 USD`) avec débordement cloud éphémère opt-in |
| **Positionnement GenAI / Agentic AI** | **Zéro IA générative ou agent probabiliste au runtime** (100 % des calculs et preuves sont mathématiquement déterministes). L'assistance IA est confinée au cycle d'ingénierie (**AI-DLC / HITL**, [§5.2](#52-extension-du-sdlc-par-lai-dlc-et-gouvernance-hitl)) sous validation mécanique bloquante |
| **Arbitre automatisé (*Policy-as-Code*)** | [`scripts/verify_docs.go`](../scripts/verify_docs.go) (`7/7` + `--self-test`), [`scripts/verify_invariants.go`](../scripts/verify_invariants.go), `4` `internal/arch_test.go`, [`scripts/check.ps1`](../scripts/check.ps1) / [`scripts/check.sh`](../scripts/check.sh) et `make verify-formal` / [`formal/scripts/verify-formal.ps1`](../formal/scripts/verify-formal.ps1) |
| **Discipline épistémique** | Distinction explicite entre **`[VÉRIFIÉ]`** (inspecté dans le code/AST), **`[MESURÉ]`** (artefact exécuté sur matériel réel) et **`[PROJETÉ]`** (modèle analytique non encore exécuté en campagne longue, p. ex. paliers OOC `F(1,5T)..F(4,39T)`) |

### 0.2 Matrice des vues du SAD (Kruchten 4+1 & Chapitre 17)

Cette matrice aligne les vues multi-perspectives de Kruchten `4+1` [[2]](REFERENCES.md#ref-2), les diagrammes `C4` [[3]](REFERENCES.md#ref-3) et la structure normative du *Solution Architecture Document* [[1]](REFERENCES.md#ref-1) :

| Vue du SAD | Préoccupations adressées | Document et diagramme de référence |
|---|---|---|
| **Vue Affaires (*Business*)** | Problème, résultats mesurables, capacités, parties prenantes et NFRs | [§1](#1-vue-densemble-de-la-solution), [§2](#2-contexte-daffaires-et-exigences-non-fonctionnelles) |
| **Vue Logique (*Logical*)** | Découpage en 4 couches et fédération boîte noire des 4 modules | [§3](#3-vue-conceptuelle-de-la-solution) · [`architecture/system-context.md`](architecture/system-context.md) · [`architecture/container-diagram.md`](architecture/container-diagram.md) |
| **Vue Implantation (*Development*)** | Bijection des 4 DAGs Clean Architecture, politique `0-dep` et patrons | [§4.2](#42-architecture-applicative-et-implantation) · [`PRINCIPLES_AND_PATTERNS.md`](PRINCIPLES_AND_PATTERNS.md) |
| **Vue Processus & Scénarios (*4+1*)** | Concurrence par sémaphores, streaming SSE `fetch()`, IPC JSONL v4, supervision OS | [`architecture/integration-and-dataflow.md`](architecture/integration-and-dataflow.md) |
| **Vue Données (*Data*)** | Contrats binaires `FIBC`/`LUCC` v1, `sci61`, `TitanCert v1.1/v1.2`, cycle `D-08` | [§4.3](#43-architecture-de-données-et-dintégration) · [`DATA_AND_CONTRACTS.md`](DATA_AND_CONTRACTS.md) |
| **Vue Déploiement & Cloud Hybride** | Topologie Windows 11 + WSL2 `ext4`/GPU + burst Colab/SSH + Docker + WASM | [§4.4](#44-architecture-dinfrastructure-et-déploiement-hybride) · [`architecture/deployment-and-hybrid-cloud.md`](architecture/deployment-and-hybrid-cloud.md) |
| **Vue Sécurité (*Security Controls*)** | Périmètre loopback Zero-Trust, confinement OS, modèle STRIDE `THR-01`..`THR-10` | [§4.5](#45-architecture-de-sécurité) · [`QUALITY_PILLARS.md` §2](QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10) · [`architecture/security-and-governance.md`](architecture/security-and-governance.md) |
| **Vue FinOps, Coûts & Green IT** | Gouvernance `0 CU / 0 USD`, double barrière cloud, endurance SSD TBW | [`QUALITY_PILLARS.md` §5](QUALITY_PILLARS.md#5-optimisation-des-coûts-finops-et-green-it-chapitre-13) |
| **Vue Livraison & Exploitation (*Ops*)** | Portes locales, vérification formelle Z3/TLA+, observabilité, reprise DR/BCP | [§5](#5-livraison-de-la-solution-et-gouvernance-ai-dlc), [§6](#6-gestion-observabilité-et-continuité-des-opérations) · [`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md) |

---

## 1. Vue d'ensemble de la solution

### 1.1 Synthèse décisionnelle exécutive

| Dimension | Synthèse |
|---|---|
| **Problématique** | Calculer et certifier exactement des nombres de Fibonacci $F(N)$ et de Lucas $L(N)$ jusqu'à l'échelle exa-indice ($N = 2{,}5 \times 10^{18}$, `MaxBitlen = 2^61`) expose à trois risques structurels : corruption arithmétique silencieuse sans oracle indépendant, saturation brutale de la RAM/NVMe ou des budgets cloud, et fragmentation entre moteurs locaux, workers CUDA sous WSL2 et accélérateurs distants. |
| **Architecture retenue** | Fédération en monorepo de **quatre modules Go `1.26.1` isolés en boîte noire** (`0` import croisé) partageant des contrats binaires et cryptographiques identiques octet par octet : **`CPU/`** (*FibCalc v6.0.0*, Go natif `[]uint64` + ASM `amd64`/`arm64`), **`GPU/`** (*FibTitan*, Go `0-dep` + C++20 + CUDA + Out-of-Core NVMe + vérificateur WebAssembly `titancert-wasm`), **`Colab/`** (*FibColab v1.0.0*, orchestrateur éphémère opt-in Colab `CU` et OpenSSH `USD/h`) et **`Cockpit/`** (*FibCockpit v1.3*, serveur HTTP loopback strict + SPA React `19` embarquée par `//go:embed`). |
| **Résultats vérifiés (`[MESURÉ]`)** | Parité cryptographique `SHA-256` `64/64` et `CERT_COMPARE: MATCH` validée à **3 voies / 4 moteurs** sur `F(10B)` (`2,03 s` RTX 5080 local, `9,54 s` CPU local avec attestation en campagne 3 voies — `7,37 s` en qualification J7 `FibCalc v6.0.0` `-format bin`, `11,04 s` Colab `T4` CUDA, `40,61 s` Colab CPU) ainsi qu'en mode simultané `pair` (`F(10B)` + `L(10B)`, `2,72 s` GPU vs `11,41 s` CPU) ; **`F(100B)`** certifié en **`22,43–23,91 s`** GPU (`0` disque, `R3 ooc-toom-ram`) et **`104,38 s`** CPU Direct (**`130,52 s`** en Compact `28,34 GiB <= 32 GiB`) ; **`F(500B)`** calculé en Out-of-Core CUDA en **`25 min 33,7 s`** (`80,82 GiB` disque transitoires, `46,04 GiB` RAM pic, **`0 o` résiduel `D-08`**) ; **`F(1T)`** (`1 000 000 000 000`, `bitlen = 694 241 913 630`, `limbs = 10 847 529 901`, `80,82 GiB` logique, `sci = 4.258423e+208987640249`) calculé et certifié en Out-of-Core CUDA local (`io_uring_direct`, `SHA 49ca254`) en **`57 min 18,3 s`** mur (`wall_ms = 3 438 289 <= 60 min`, `cert.elapsed_ms = 3 612 394` WSL2, `peak_disk_bytes = 173 560 478 520 o` / `161,64 GiB` à `+56 o` du plan, `41,96 GiB` RAM pic, **`0 o` résiduel `D-08`**, restitution `VHDX_Phys` **`100,19 % >= 90 %`** → **`E-04` clos**, `cert = 2 065 o`, `verify` `8 ms`, `16/16` premiers + Cassini + StepMod, `fibc_sha256 = a616fd17b779d7eef53f0235649ab4e5bcc8b278f06cbbbbdca25cefe3a3ba80`, `merkle_root = e9411b25eae9fec557f77fed8bcc1a84dc45db3ecc87ca4ce99ac426c35b0690`). |
| **Modèle TCO / FinOps** | **`0 CU / 0 USD`** par défaut sur `100 %` des calculs locaux, du cockpit, des portes qualité et des preuves formelles. Toute exécution cloud est strictement opt-in et bornée par double barrière (`--max-cu 10.0` défaut sur Colab ; `--max-usd 5.00` défaut sur SSH). |

### 1.2 Portée, contraintes structurantes et dépendances

- **Périmètre livré (*In-Scope*)** : calcul exact `fib`, `lucas` et `pair` sur `CPU/` (Karatsuba → Fermat FFT → NTT `3×64` `5-smooth`) et `GPU/` ($\mathcal{R}_0$ `uint64` → $\mathcal{R}_1$ `inproc` + Milestone DAG → $\mathcal{R}_2$ feuille NTT `15-smooth` CPU/CUDA → $\mathcal{R}_3$ Out-of-Core Toom-2..6 / `SB2x2` / `SB3x3` / `SlabFile` 3 étages), attestation `TitanCert v1/v1.1/v1.2`, vérificateur public WASM hors-ligne, débordement `Colab/` (`colab` & `ssh`), interface locale `Cockpit/` (`7` vues, `22` points de terminaison `/api/v1/*` : `21` REST + `1` SSE), portes locales cross-OS et suite formelle `formal/` (`Z3`, `TLA+`, `rapid`/`testing.F`, `14` mutations).
- **Exclusions explicites (*Out-of-Scope*)** : exposition réseau non-loopback ou TLS de `Cockpit/`, conversion en base 10 des grands résultats, persistance disque implicite sans opt-in (`D-08`), inférence IA/LLM au runtime, Google Drive (`fuse.drivefs`), TPU Colab, et anciennes options retirées de `CPU/` `v6.0.0` ([`ADR-0019`](../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md) : CGo `libgmp`, `-algo fft`, TUI terminal, calibration disque).
- **Contraintes clés** : licence Apache-2.0 (+ attributions BSD-3-Clause/MIT dans [`NOTICE`](../NOTICE)), **`0` dépendance Go tierce (`0 go.sum`)** sur `GPU/`, `Colab/` et `Cockpit/` (`3` directes / `0` indirecte sur `CPU/`), `0` bibliothèque dynamique C/C++ externe sur les workers natifs (`readelf -d`), `0` instruction AVX-512 `zmm`, `0` appel shell (`SEC-EXEC-01`), encodage UTF-8 sans BOM + LF strict et scripts PowerShell 5.1 ASCII 7 bits pur.
- **Registre décisionnel** : les **10 décisions d'architecture transversales** (`ADR-001`..`ADR-010`) et la fédération des **21 ADRs locales** (`19` `CPU/` + `2` `GPU/`) suivent le format immuable ADR [[4]](REFERENCES.md#ref-4) et sont consignées dans [`adr/README.md`](adr/README.md).

---

## 2. Contexte d'affaires et exigences non fonctionnelles

### 2.1 Capacités d'affaires et parties prenantes

La plateforme délivre cinq capacités principales aux chercheurs en calcul scientifique, ingénieurs performance et auditeurs :
1. **Calcul multiprécision souverain multi-échelles** : latence sub-milliseconde sur petits indices et passage à l'échelle RAM puis NVMe Out-of-Core jusqu'à $N = 2{,}5 \times 10^{18}$.
2. **Preuve cryptographique succincte et vérification croisée indépendante** : certificats `TitanCert v1.1/v1.2` (`<= 4 KiB` / `<= 6 KiB` en `pair`) permettant de confronter des implémentations algorithmiques et matérielles indépendantes (`CPU` Go/ASM vs `GPU` C++20/CUDA, local vs cloud) en `8–10 ms` (`[MESURÉ]`), y compris dans un navigateur hors-ligne (`titancert-wasm`).
3. **Économie FinOps maîtrisée et protection matérielle** : exécution locale gratuite, coupe-circuits budgétaires `CU`/`USD` avant provisionnement distant et préservation de l'endurance TBW des SSD NVMe.
4. **Poste de pilotage ergonomique et accessible** : salle de contrôle locale `FibCockpit v1.3` conforme WCAG 2.1 AA/AAA [[9]](REFERENCES.md#ref-9) (`dark` `> 17:1` et `high-contrast` `21:1`) avec visualisation temps réel SSE et arbre SVG `MerkleProofTree`.
5. **Assurance formelle et non-dérive mécanique** : preuves mathématiques SMT/TLA+ et gardes AST exécutées localement en moins d'une minute pour les preuves formelles et quelques minutes pour la porte monorepo complète.

### 2.2 Exigences non fonctionnelles maîtresses (Chapitres 1, 2 & 17)

| Catégorie NFR | Exigence et cible vérifiable | Preuve d'architecture |
|---|---|---|
| **Scalabilité** | Domaine $N \in [0, 2{,}5 \times 10^{18}]$ (`MaxBitlen = 2^61`), listes jusqu'à `100 000` cibles (`Milestone DAG`), calibration feuille GPU `1,50..10,00 GiB`, file FIFO Cockpit `32` jobs. | [`../GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go), [`../Cockpit/internal/scheduler/scheduler.go`](../Cockpit/internal/scheduler/scheduler.go) |
| **Performance** | `[MESURÉ]` `F(10B)` `2,03 s` GPU / `7,37 s` CPU `v6.0.0` ; `F(100B)` `22,43–23,91 s` GPU / `104,38 s` CPU Direct ; `F(500B)` OOC `25 min 33,7 s` ; `F(1T)` OOC `57 min 18,3 s` mur (`wall_ms = 3 438 289 <= 60 min`, `161,64 GiB` disque, `41,96 GiB` RAM, `0 o` résiduel) ; `verify` `8–10 ms` ; `[PROJETÉ]` `F(1,5T)..F(2,42T)` (Profil A) & `F(3,21T)..F(4,39T)` (Profil B). | [`QUALITY_PILLARS.md` §1](QUALITY_PILLARS.md#1-performance-et-passage-à-léchelle-chapitre-9), [`../CPU/docs/PERFORMANCE.md`](../CPU/docs/PERFORMANCE.md), [`../GPU/docs/PERFORMANCE.md`](../GPU/docs/PERFORMANCE.md) |
| **Disponibilité, RTO & RPO** | `100 %` autonome hors-ligne (`RTO = 0` sur panne WAN) ; reprise OOC `--resume` sur checkpoints signés `fibtitan-ckpt-v1` (objectif `RTO <= 5 min`) ; arrêt Windows `CTRL_CLOSE_EVENT < 3 s` ; `0` zombie / `0` session Colab orpheline. | [`QUALITY_PILLARS.md` §3](QUALITY_PILLARS.md#3-fiabilité-tolérance-aux-pannes-et-preuves-formelles-chapitre-11) |
| **Portabilité & Interopérabilité** | Windows 11, Linux/WSL2, macOS (`CPU/`), `amd64` + `arm64`/`aarch64` (`linux/386` & `purego` sur `CPU/`), `wasm32` (`titancert-wasm`) ; parité bit à bit `FIBC`/`LUCC` v1 et `TitanCert v1.1/v1.2`. | [`DATA_AND_CONTRACTS.md`](DATA_AND_CONTRACTS.md), [`../scripts/test-interop.ps1`](../scripts/test-interop.ps1) / [`../scripts/test-interop.sh`](../scripts/test-interop.sh) |
| **Capacité** | Réserve OS obligatoire `6 GiB` RAM et `35 GiB` disque (`min(statfs(spill), statfs("/mnt/c"))`) ; plafond VRAM WDDM `<= 12,5 GiB` ; mode Compact CPU `< 48 GiB` (`28,34 GiB` à `100B`) et OOC `SB2x2`/`SB3x3`. | [`../CPU/internal/fib/budget.go`](../CPU/internal/fib/budget.go), [`../GPU/internal/sysinfo/toom.go`](../GPU/internal/sysinfo/toom.go) |
| **Sécurité** | Loopback HTTP strict (`127.0.0.1` par défaut, `localhost`/`::1`, `0` TLS), `X-Cockpit-Token` 256 bits, `CrossOriginProtection`, CSP `'self'`, `0` shell (`SEC-EXEC-01`), `*os.Root` (`6` `artifacts` + `1` `history`), Nested Job Objects, `0` CVE `govulncheck`. | [`QUALITY_PILLARS.md` §2](QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10), [`architecture/security-and-governance.md`](architecture/security-and-governance.md) |
| **Maintenabilité & Qualité** | Couverture bloquante `>= 90,0 %` (`CPU/` `91,1 %`, `Cockpit/web/` `93,81 %` et `>= 80 %` branches) et `> 90,0 %` strict (`GPU/` Go `93,5–93,7 %`, `Colab/` `93,8–93,9 %`, `Cockpit/` Go `91,8–92,0 %`, C++20 `93,60 %`, CUDA host `91,48 %`), `>= 95,0 %` `8` paquets critiques, `22` fuzzers `testing.F`, `0 //nolint`. | [`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md) |
| **FinOps & Green IT** | `0 CU / 0 USD` par défaut et dans les portes ; `0 o` résiduel disque (`D-08`) ; coupe-circuit SSD `--max-tbw-gib` ; `0` AVX-512 `zmm` et `0` spill registre PTX. | [`QUALITY_PILLARS.md` §5](QUALITY_PILLARS.md#5-optimisation-des-coûts-finops-et-green-it-chapitre-13) |

---

## 3. Vue conceptuelle de la solution

La plateforme sépare strictement le **plan de présentation et de contrôle** (`Cockpit/`, `Colab/`, CLIs, portail WASM) du **plan d'exécution mathématique déterministe** (`CPU/`, `GPU/`), reliés uniquement par des contrats de processus et de données immuables :

```mermaid
flowchart TB
    subgraph CHANNELS["Canaux d'interaction utilisateur"]
        WEB["FibCockpit v1.3 SPA (127.0.0.1, 7 vues, WCAG AAA)"]
        WASM["Portail public titancert-wasm (Navigateur 100 % hors-ligne)"]
        CLIS["CLIs directs (fibcalc, fibtitan, fibcolab)"]
    end

    subgraph CONTROL["Plan de contrôle, d'ordonnancement et de gouvernance FinOps"]
        CKP["Serveur FibCockpit (Go 0-dep, HTTP loopback, 22 routes /api/v1/* : 21 REST + 1 fetch() SSE, sémaphores, 6+1 os.Root)"]
        CLB["Orchestrateur FibColab (Go 0-dep, garde 0 CU / 0 USD, SessionLease, Colab et OpenSSH)"]
    end

    subgraph COMPUTE["Plan d'exécution mathématique déterministe (Boîtes noires sans import croisé)"]
        CPU["Moteur CPU/ FibCalc v6.0.0 (Nat []uint64 sans état global, Fast/Matrix, ASM amd64/arm64)"]
        GPU["Moteur GPU/ FibTitan (Go R0/R1 + Workers C++20 et CUDA sm_80..sm_120, R2 NTT 15-smooth et R3 OOC)"]
    end

    subgraph CONTRACTS["Socle de contrats partagés et cycle de vie D-08"]
        BIN["Trames binaires FIBC v1 et LUCC v1 (24+8L o, 0 base 10) + Notation sci61 O(1)"]
        CERT["Attestation TitanCert v1.1/v1.2 (Commit-Then-Challenge, Pell, Merkle 16 MiB, Ed25519)"]
        EPH["Stockage éphémère ext4 io_uring / PUNCH_HOLE et /dev/shm 0600 → 0 o résiduel (D-08)"]
    end

    WEB <--> CKP
    CLIS --> CPU
    CLIS --> GPU
    CLIS --> CLB
    CKP --> CPU
    CKP --> GPU
    CKP --> CLB
    CLB -.->|"Déploiement éphémère opt-in"| CPU
    CLB -.->|"Déploiement éphémère opt-in"| GPU
    CPU --> BIN
    CPU --> CERT
    GPU --> BIN
    GPU --> CERT
    GPU --> EPH
    WASM --> BIN
    WASM --> CERT
```

---

## 4. Architecture de la solution

### 4.1 Architecture d'information et d'expérience utilisateur

- **Cockpit Web local (`Cockpit/`)** : application à page unique sans CDN structurée en `7` vues (`#dashboard`, `#studio`, `#cpu`, `#gpu`, `#colab`, `#verify`, `#history`), thème ergonomique **Black Dark Orange Brûlé** (`dark` + `high-contrast` + `forced-colors`), arithmétique `BigInt` de bout en bout (aucune troncature IEEE-754 au-delà de $2^{53}-1$), inspecteur SVG pur `MerkleProofTree` et modale `<dialog>` native unifiée `ColabConfirmModal` (`autoFocus` sur `Annuler`).
- **Portail de vérification publique (`GPU/web/verifier/`)** : interface statique ES2022 `// @ts-check` (`0` `package.json`) couplée à `titancert.wasm`, inspectant certificats et trames géantes via `File.slice()` `16 MiB` en RAM constante $O(1)$.

### 4.2 Architecture applicative et implantation

Chaque module Go applique une **Clean Architecture acyclique verrouillée par bijection AST** dans son fichier `internal/arch_test.go` (et vérifiée globalement par [`scripts/verify_docs.go`](../scripts/verify_docs.go) Règle 3) :

| Module | Rôle applicatif | Bijection DAG Go (`arch_test.go`) | Dépendances Go & Natives | Documentation détaillée |
|---|---|---|---|---|
| **`CPU/`** (*FibCalc v6.0.0*, défaut `-ldflags` `dev`) | Calculateur CPU en mémoire vive (`fast`, `matrix`, `all`), 3 paliers arithmétiques, streaming `-list`/`-range`, PGO | **`9` paquets / `7` arêtes** (`7` prod + `2` test ; `2` feuilles `internal/`) | `3` deps Go directes (`x/sync`, `x/sys`, `rapid` test), `61` noyaux ASM (`31` `amd64` + `30` `arm64`), `0 unsafe` | [`../CPU/docs/ARCH.md`](../CPU/docs/ARCH.md) |
| **`GPU/`** (*FibTitan* `J6 · v1.6.0` / spec `v2.2`, défaut `-ldflags` `0.2.0-m2`) | Moteur multi-régimes $\mathcal{R}_0..\mathcal{R}_3$, workers C++20/CUDA (`12` kernels), Out-of-Core Toom/NVMe, harnais `campaign` et WASM | **`11` paquets / `13` arêtes / `4` feuilles** | **`0` dep Go** (`0 go.sum`, `0 package.json`), **`0` lib C++ externe** (`--cudart static`) | [`../GPU/docs/ARCH.md`](../GPU/docs/ARCH.md) |
| **`Colab/`** (*FibColab v1.0.0*, défaut `-ldflags` `1.0.0`) | Orchestrateur distant éphémère boîte noire (`--provider colab` & `--provider ssh`), schéma `fibcolab-v1`, `cross-verify` et gardes FinOps | **`9` paquets / `10` arêtes / `5` feuilles** | **`0` dep Go** (`0 go.sum`, `0 unsafe`), agent Python stdlib embarqué (`remote_agent.py`) | [`../Colab/docs/ARCH.md`](../Colab/docs/ARCH.md) |
| **`Cockpit/`** (*FibCockpit v1.3*, défaut `-ldflags` `0.1.0-dev`) | Serveur HTTP/SSE loopback, ordonnanceur FIFO/sémaphores, confinement artefacts et SPA React `19` embarquée | **`10` paquets / `22` arêtes / `2` feuilles** | **`0` dep Go** (`0 go.sum`), SPA `react` + `react-dom` compilée (`0` Node au runtime), `wsl_supervisor.py` | [`../Cockpit/README.md`](../Cockpit/README.md) |

Détail des patrons architecturaux : [`PRINCIPLES_AND_PATTERNS.md`](PRINCIPLES_AND_PATTERNS.md), [`architecture/container-diagram.md`](architecture/container-diagram.md) et bibliographies algorithmiques des moteurs [[12]](REFERENCES.md#ref-12).

### 4.3 Architecture de données et d'intégration

L'intégration inter-modules proscrit tout couplage de code au profit de **cinq contrats formels** vérifiés mécaniquement par la Règle 7 de [`scripts/verify_docs.go`](../scripts/verify_docs.go) (`19` constantes `fibc`, `29` constantes `cert`/`oracle`, `37` champs `TitanCert` × 4, `16` `error_code` × 5 et `34` fonctions AST normalisées SHA-256) et [`scripts/test-interop.ps1`](../scripts/test-interop.ps1) / [`scripts/test-interop.sh`](../scripts/test-interop.sh) :
1. **Trames binaires `"FIBC"` v1 et `"LUCC"` v1** : en-tête little-endian fixe de `24` octets + $L$ limbes `uint64` (`24 + 8L` octets, flux séquentiel bi-trame en mode `pair`, zéro conversion base 10).
2. **Notation scientifique exacte `sci61` en $O(1)$** : `1..34` chiffres significatifs arrondis *half-to-even* sur arithmétique d'intervalles `bf768` sans `float64`.
3. **Attestation `TitanCert v1/v1.1/v1.2`** : schéma JSON strict à `37` champs (`<= 4 096 o` / `<= 6 144 o` en `pair`), protocole `Commit-Then-Challenge` (`16..32` premiers 63 bits CSPRNG), identité de Pell, empreintes SHA-256 [[7]](REFERENCES.md#ref-7), arbre de Merkle RFC 6962 (`16 MiB`) [[5]](REFERENCES.md#ref-5) et signature Ed25519 opt-in [[6]](REFERENCES.md#ref-6).
4. **Taxonomie canonique `error_code`** : `8` codes `CPU/` $\subset$ `13` codes moteurs (`GPU/`, `Colab/`) $\subset$ `16` codes API/TS `Cockpit/`, plus le coude mémoire `NTTBudgetKneeBytes = 1536 MiB` aligné à 3 voies.
5. **Transport temps réel et IPC sans shell** : IPC JSONL v4 (`<= 4 096 o`/ligne) vers les workers C++20/CUDA, streaming `fetch()` SSE authentifié (`X-Cockpit-Token`, `<= 5 Hz`) vers le navigateur et supervision coopérative Windows/WSL2/SSH.

Spécification complète : [`DATA_AND_CONTRACTS.md`](DATA_AND_CONTRACTS.md) et [`architecture/integration-and-dataflow.md`](architecture/integration-and-dataflow.md).

### 4.4 Architecture d'infrastructure et déploiement hybride

La topologie hybride combine :
- **Poste souverain Windows 11 + WSL2 Ubuntu 24.04** : `cockpit.exe` en HTTP loopback strict sur `127.0.0.1:8787` (`0` TLS) et binaires Windows natifs sur NTFS confinés par `*os.Root` (`6` poignées `artifacts` + `1` `store/history`) ; workers `fibtitan-cpu`/`fibtitan-cuda` sous WSL2 avec spill/checkpoints exclusivement sur système `ext4` natif (`/var/tmp/...`, VHDX `SparseFile`), GPU NVIDIA sous WDDM (`<= 12,5 GiB` VRAM) et double profil disque **Profil A** (`C:` `~412 GiB` utiles) / **Profil B** (`>= 515 GiB` libres / NVMe dédié `>= 1 To`).
- **Débordement cloud éphémère opt-in** : VMs Google Colab (`T4`, `L4`, `A100`, `H100`, `G4`, `CPU`, fenêtre `<= 50m`) via `google-colab-cli >= 0.8.1` (ADC 4 scopes) ou VMs GPU NVMe dédiées via OpenSSH durci (`--provider ssh`, `x86_64`/`aarch64`, `<= 12h`/palier, `<= 24h`/campagne).
- **Distribution portable** : conteneur multi-arch reproductible distroless [`CPU/Dockerfile`](../CPU/Dockerfile) (`nonroot:nonroot`, `BUILD_DATE` dérivée de `SOURCE_DATE_EPOCH`) et bundle statique hors-ligne `GPU/build/verifier/`.

Vue détaillée : [`architecture/deployment-and-hybrid-cloud.md`](architecture/deployment-and-hybrid-cloud.md).

### 4.5 Architecture de sécurité

La posture de sécurité applique les principes *Zero-Trust Loopback* et *Least Privilege* (ch. 10, OWASP ASVS 4.0.3 [[8]](REFERENCES.md#ref-8)) à travers trois frontières de confiance :
1. **Frontière navigateur / loopback HTTP (`127.0.0.1`, `localhost`, `::1`, `0` TLS)** : refus de démarrage hors loopback (`SEC-CKP-01`), validation `Host` + `CrossOriginProtection` + `Origin` (`http` strict) / `Sec-Fetch-Site`, jeton CSPRNG 256 bits comparé en temps constant (`X-Cockpit-Token`), CSP stricte (`'self'`, `0` CDN, `0` cookie, `0` `EventSource`) et tickets de téléchargement `30s` à usage unique.
2. **Frontière OS, fichiers et budget** : interdiction AST de tout shell (`SEC-EXEC-01`), environnement enfant filtré par liste blanche (`BuildSanitizedEnv`), confinement par `6` poignées `*os.Root` d'artefacts (`certs`, `exports`, `spill`, `checkpoints`, `leases`, `contracts` RO) + `1` `*os.Root` `history/` (`store`), anti-symlink `realpath`/`commonpath` dans `wsl_supervisor.py`, Windows Nested Job Objects et double barrière FinOps `CU`/`USD`.
3. **Frontière cryptographique et VM distante** : protocole `Commit-Then-Challenge` post-engagement, graine Ed25519 éphémère injectée uniquement en `/dev/shm` (`0600` + écrasement à zéro), séparation stricte des statuts de preuve (`VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF`, `SEC-CERT-01`) et vérification croisée locale (`cert.Compare` / `oracle.CompareCerts`).

Modèle STRIDE complet (`THR-01`..`THR-10`) : [`QUALITY_PILLARS.md` §2](QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10) et [`architecture/security-and-governance.md`](architecture/security-and-governance.md).

---

## 5. Livraison de la solution et gouvernance AI-DLC

### 5.1 Portes locales déterministes et pyramide de vérification (`0 CU / 0 USD`)

Conformément au chapitre 14 (*Platform Engineering & DevSecOps*), toute intégration sur `main` est conditionnée par des portes locales reproductibles sans dépendance CI cloud :
- **Porte monorepo unifiée** : [`scripts/check.ps1`](../scripts/check.ps1) / [`scripts/check.sh`](../scripts/check.sh) / `make check` (synchronisation 4 voies `tools.env`, liens Markdown, `verify_docs.go` `7/7`, `verify_invariants.go`, portes `CPU/`, `GPU/`, `Colab/`, `Cockpit/` sous `-race` et `test-interop`).
- **Vérification formelle unifiée (`make verify-formal` / [`formal/scripts/verify-formal.ps1`](../formal/scripts/verify-formal.ps1), `< 60 s`)** : verrou AST `gen_smt.go --check` (`ast_lock.json`), `55/55` preuves SMT `Z3 5.4.1` en logique `QF_BV` pure (`unsat`) [[11]](REFERENCES.md#ref-11), tests à états `rapid` / `testing.F` + parité ASM et model checking exhaustif `TLA+ TLC 1.8.0` (`3` modèles concurrents sans `-deadlock`) [[10]](REFERENCES.md#ref-10) ; complétée par la suite de qualification par mutations [`formal/scripts/test-mutations.ps1`](../formal/scripts/test-mutations.ps1) (`14/14` fautes injectées sous `-overlay` en répertoire temporaire, `0` fichier dépôt modifié). Détails : [`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md).

### 5.2 Extension du SDLC par l'AI-DLC et gouvernance HITL

En appliquant la distinction du chapitre 17 (*Extending the SDLC with AI-driven development*, table 17.1) entre *système IA au runtime* (absent de `Fib`) et *développement assisté par IA* (**AI-DLC**), la plateforme encadre les assistants de génie logiciel par quatre garde-fous **Human-in-the-Loop (HITL)** :
1. **Autorité humaine exclusive** : le mainteneur approuve les décisions ADR, les seuils de risque et les mises en production ; aucun agent ne contourne un contrôle (`--no-verify` interdit).
2. **Skills de vérification spécialisés** : trois procédures locales ([`.agents/skills/verify-formal-arith/`](../.agents/skills/verify-formal-arith/SKILL.md), [`verify-formal-states/`](../.agents/skills/verify-formal-states/SKILL.md), [`verify-formal-concurrency/`](../.agents/skills/verify-formal-concurrency/SKILL.md)) imposent la preuve formelle sur toute retouche arithmétique ou concurrente.
3. **Garde-fou contre la fluidité textuelle** : [`scripts/verify_docs.go`](../scripts/verify_docs.go) rejette mécaniquement tout écart entre la prose architecturale et l'AST réel du code (compteurs DAG, barèmes Colab, constantes protocolaires, liens et ancres GFM).
4. **Zéro secret exposé** : aucun jeton Google Cloud ADC ni clé privée Ed25519/SSH n'est versionné ni transmis.

---

## 6. Gestion, observabilité et continuité des opérations

- **Observabilité en trois temps (ch. 12)** :
  1. *Pré-vol (`0 CU / 0 USD`)* : `fibtitan doctor`, `fibtitan plan`, `fibcolab auth-check`, `fibcolab plan` et `POST /api/v1/plan` ;
  2. *En vol* : streaming `stderr` `[worker]` converti en événements SSE (`<= 5 Hz`), compteurs Go `runtime/metrics` sans pause STW et `SlabDiskTracker` (`total_read_bytes`, `total_write_bytes`, `sustained_io_gbs`) ;
  3. *Post-exécution* : télémétrie scellée dans `TitanCert v1.1/v1.2`, journal atomique `jobs.jsonl` (`5 000` entrées / `20 MiB`), registre `leases.json` et rapports `fibtitan-campaign-v1`.
- **Gestion des incidents et budgets d'erreur** : tolérance **zéro** sur l'intégrité mathématique/cryptographique (`exit 3` : `ExitErrorMismatch` sur `CPU/`, `ExitVerifyFail` sur `GPU/` et `Colab/`, `ERR_VERIFY_FAILED` → `Sev1`) et sur la sécurité/discipline `0 CU / 0 USD` (`Stop all` / `fibcolab stop --all`). Toute analyse de cause racine (RCA) encode le correctif au niveau le plus déterministe (type/AST → test/mutation → documentation).
- **Continuité d'activité et reprise (DR / BCP, ch. 11)** : autonomie locale totale en cas d'indisponibilité cloud ou réseau ; reprise exacte d'un calcul Out-of-Core de plusieurs heures via `--resume <ckpt_dir>` (`fibtitan-ckpt-v1`) ; découplage CLI garantissant l'exploitabilité directe de `fibcalc`, `fibtitan` et `fibcolab` indépendamment de l'interface Web.

---

## 7. Risques résiduels, enjeux ouverts et cycle de vie du SAD

### 7.1 Enjeux ouverts et risques résiduels suivis

| Identifiant | Nature | Statut épistémique & mesure d'atténuation active |
|---|---|---|
| **`ISS-01` / `RSK-01`, `RSK-08`** | Campagne Out-of-Core locale **Profil A** (`F(1T)..F(2,42T)` sur `C:` `~412 GiB` utiles) | **Partiellement validé (`F(500B)` et `F(1T)` `[MESURÉ]` ; `F(1,5T)..F(2,42T)` `[PROJETÉ]`)** — `F(500B)` (`80,82 GiB` disque, `0 o` résiduel) et `F(1T)` (`SHA 49ca254`, `57 min 18,3 s` mur `<= 60 min`, `cert.elapsed_ms = 3 612 394` WSL2, `161,64 GiB` disque à `+56 o` du plan, `41,96 GiB` RAM, `io_uring_direct`, `0 o` résiduel `D-08`, restitution `VHDX_Phys` `100,19 % >= 90 %` → **`E-04` clos**) mesurés sur matériel local (`0 CU / 0 USD`). Harnais `fibtitan campaign` et [`scripts/campaign-win.ps1`](../scripts/campaign-win.ps1) actifs avec coupe-circuits *fail-closed* (`--max-tbw-gib 2500`, débit `>= 3,0 Go/s`, `reclaim_ratio >= 0,90`). Restent en attente : les paliers opt-in `F(1,5T)..F(2,42T)` et le test de reprise `--resume >= 1T` (`QAS-07` non exécuté). |
| **`ISS-02`** | Campagne Out-of-Core **Profil B** (`F(3,21T)..F(4,39T)` sur NVMe `>= 515 GiB` libres / `>= 1 To`) | **`[PROJETÉ]`** — Débloquée logiciellement par `fibtitan campaign --profile B` et `fibcolab campaign --provider ssh --profile B` ; en attente d'un tir matériel opt-in sur volume NVMe dédié `>= 1 To`. |
| **`RSK-02`, `RSK-06`** | Dérive tarifaire externe Colab CU/h (`T4`, `G4`, `H100`, `CPU`) ou oubli de résiliation d'une VM SSH tierce | **Risque résiduel faible/modéré** — Rejet *fail-closed* sans `--burn-rate` (ou `--allow-unmeasured` / `--gpu best`) sur les tiers non mesurés, `SessionLease` + `leases.json` sur Colab, et notice explicite `teardown_notice` rappelant l'arrêt manuel de la VM dans la console du fournisseur SSH. |
| **`RSK-03`** | Usure SSD NVMe (TBW) sur campagnes trans-téra | **Risque résiduel faible** — Validation fonctionnelle préalable `--leaf-limbs 64`, perforation `PUNCH_HOLE`, modes compacts `SB2x2`/`SB3x3` et plafond `--max-tbw-gib`. |

### 7.2 Cycle de vie du SAD

Conformément au cycle en 7 phases du chapitre 17 (*Initiation → Exigences → Rédaction → Revue → Finalisation → Implantation → Maintenance*), ce SAD et l'ensemble du répertoire [`Docs/`](README.md) évoluent dans les mêmes commits Git que le code : tout changement touchant un DAG `arch_test.go`, un contrat `FIBC`/`LUCC`/`TitanCert`/`error_code`, un barème FinOps ou une preuve formelle `formal/` doit mettre à jour conjointement la documentation et passer [`scripts/verify_docs.go`](../scripts/verify_docs.go) ainsi que [`scripts/verify_invariants.go`](../scripts/verify_invariants.go).

---

> **Référence DAS 2027** : [`das/INDEX.md`](das/INDEX.md) · chapitre 13 (architecture détaillée et vulgarisation `CPU/` & `GPU/`) : [`das/13-moteurs-calcul-fibonacci.md`](das/13-moteurs-calcul-fibonacci.md).
