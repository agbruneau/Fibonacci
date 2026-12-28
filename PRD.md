# PRD Programme — `Fib v2.0` : Spécification Normative Séquentielle des 7 Projets (`P1 → P4 → P3 → P5 → P2 → P7 → P6`)

| Métadonnée | Valeur normative |
|---|---|
| **Titre** | Product & Engineering Requirements Document (PRD) — Programme `Fib v2.0` (dépôt GitHub `agbruneau/Fibonacci`, modules Go `github.com/agbruneau/Fib/*`) |
| **Identifiant de programme** | `FIB-PGM-V2-2026` (dépôt public [`README.md`](README.md), baseline `SAD v1.0.0` dans `Architecture/Solution Architecture Document - SAD.md`) |
| **Version & Date** | **`1.2.0`** · `2026-12-28` (spécification finalisée révisant `1.0.0` et `1.1.0`, voir [§11](#11-journal-des-révisions-et-décisions-de-clôture)) |
| **Statut** | **Approuvé — Spécification normative finalisée** : `D-PGM-01` à `D-PGM-16` entérinées et `7/7` questions ouvertes de la `1.1.0` tranchées avant l'ouverture de `J1` (voir [§11.2](#112-révision-120--corrections-de-profondeur-et-décisions-de-clôture)) |
| **Séquence normative** | **`P1 → P4 → P3 → P5 → P2 → P7 → P6`** (`7` jalons autonomes `J1`–`J7`, tags SemVer `v1.1.0`..`v2.0.0`, zéro reprise inter-jalons) |
| **Périmètre modules** | 4 modules Go `1.26.1` isolés en boîte noire : `CPU/` (**FibCalc**), `GPU/` (**FibTitan**), `Colab/` (**FibColab**) et `Cockpit/` (**FibCockpit**) + orchestration racine ([`Makefile`](Makefile), `scripts/`, `.github/workflows/`) |
| **Invariants intangibles** | **`0` import Go croisé** (aucun 5e module Go) · **`0` dépendance tierce Go (`0 go.sum`)** sur `GPU/`, `Colab/`, `Cockpit/` · **`0` lib dynamique C/C++ externe** sur `GPU/engines/` · **`0 zmm` AVX-512** · **`0` spill PTX** · **`0` `//nolint`** en prod (`GPU`/`Colab`/`Cockpit`, liste verrouillée `CPU/`) · **`0` `unsafe`** hors confinements Win32 · **`0 CU / 0 USD`** en tests et CI · **`D-08`** (`0 o` disque résiduel par défaut) |
| **Plateforme de référence** | Station locale Windows 11 + WSL2 Ubuntu 24.04 · `Intel Core Ultra 9 275HX` (24C/24T) · `63,38 Gio` DDR5 · `NVIDIA GeForce RTX 5080 Laptop` `16 Go` WDDM · Profil disque **A** (`~412 Gio` utiles, **`0 CU`**) ; CI GitHub Actions publique gratuite (`ubuntu-latest`, `windows-latest`, `ubuntu-24.04-arm`, `0 CU / 0 USD` `[VÉRIFIÉ]`) |
| **Discipline épistémique** | **`[VÉRIFIÉ]`** : constaté directement dans le code source ou les scripts du dépôt · **`[MESURÉ]`** : relevé empirique consigné dans le dépôt (`README.md`, `SAD`, `ADR`, docs de module ; jamais ce PRD lui-même) · **`[PROJETÉ]`** : cible analytique ou estimation non encore mesurée en direct · **`[À SONDER]`** : capacité matérielle ou environnement externe à mesurer au runtime |
| **Références autoritaires** | [`README.md`](README.md) · [Architecture/](Architecture/) (`SAD v1.0.0`) · [`Colab/README.md`](Colab/README.md) · [`Cockpit/README.md`](Cockpit/README.md) · [`GPU/README.md`](GPU/README.md) · [`CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md`](CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) · [`GPU/docs/adr/0001-architecture-fibtitan.md`](GPU/docs/adr/0001-architecture-fibtitan.md) |

> **Convention d'hygiène Markdown :** les fichiers et répertoires **déjà présents sur disque** (sans espace dans le chemin) sont liés en Markdown relatif. Les fichiers et artefacts **à créer** durant les jalons `J1`–`J7`, ainsi que le document `Architecture/Solution Architecture Document - SAD.md` (dont le nom contient des espaces), sont cités en code inline (`` `...` ``) afin que la porte [`scripts/check.sh`](scripts/check.sh) / [`scripts/check.ps1`](scripts/check.ps1) (`--root-only` / `-RootOnly`) passe avec `0` lien brisé. Les PRD et PLAN de module (`Colab/PRD.md`, `Colab/PLAN.md`, `Cockpit/PRD.md`, `Cockpit/PLAN.md`) ont été retirés au commit `254e3c0` : ils sont cités en code inline et leurs mises à jour sont reportées sur les `README.md` de module. Au `2026-12-28`, `scripts/check.ps1 -RootOnly` échoue encore sur `4` liens de [`README.md`](README.md) (lignes `418` et `423`) vers ces fichiers `[VÉRIFIÉ]` ; leur retrait entre dans `J1` (`EF-P1-03`).

---

## Table des matières

- [1. Vision Programme, Baseline Vérifiée, Séquence et Décisions de Cadrage](#1-vision-programme-baseline-vérifiée-séquence-et-décisions-de-cadrage)
  - [1.1 Baseline vérifiée du monorepo `v1.0.0`](#11-baseline-vérifiée-du-monorepo-v100)
  - [1.2 Architecture séquentielle sans reprise `P1 → P4 → P3 → P5 → P2 → P7 → P6`](#12-architecture-séquentielle-sans-reprise-p1--p4--p3--p5--p2--p7--p6)
  - [1.3 Registre complet des décisions `/grill-me` (`D-PGM-01` à `D-PGM-16`)](#13-registre-complet-des-décisions-grill-me-d-pgm-01-à-d-pgm-16)
  - [1.4 Invariants intangibles (`INV-01` à `INV-10`) et évolution des 4 DAGs](#14-invariants-intangibles-inv-01-à-inv-10-et-évolution-des-4-dags)
  - [1.5 Non-objectifs explicites du programme](#15-non-objectifs-explicites-du-programme)
- [2. Jalon 1 (`P1`) — Alignement `ISS-03..05` et Garde Mécanique Doc↔Code (`verify-docs`)](#2-jalon-1-p1--alignement-iss-0305-et-garde-mécanique-doccode-verify-docs)
  - [2.1 Constats vérifiés et dérives à clore](#21-constats-vérifiés-et-dérives-à-clore)
  - [2.2 Exigences fonctionnelles (`EF-P1-01` à `EF-P1-05`)](#22-exigences-fonctionnelles-ef-p1-01-à-ef-p1-05)
  - [2.3 Exigences non fonctionnelles et contrat `PROTO-04` (`ENF-P1-01` à `ENF-P1-03`)](#23-exigences-non-fonctionnelles-et-contrat-proto-04-enf-p1-01-à-enf-p1-03)
  - [2.4 Conception technique, fichiers impactés et critères d'acceptation](#24-conception-technique-fichiers-impactés-et-critères-dacceptation)
- [3. Jalon 2 (`P4`) — Noyaux ASM NTT `CPU/` (`amd64` et `arm64`) et Repli OOC `O_DIRECT` + `aarch64` (`GPU/engines/`)](#3-jalon-2-p4--noyaux-asm-ntt-cpu-amd64-et-arm64-et-repli-ooc-o_direct--aarch64-gpuengines)
  - [3.1 Volet A : noyaux assembleur NTT `CPU/internal/bigfft`](#31-volet-a--noyaux-assembleur-ntt-cpuinternalbigfft)
  - [3.2 Volet B : chaîne I/O 3 étages `SlabFile` et support `aarch64` (`GPU/engines/`)](#32-volet-b--chaîne-io-3-étages-slabfile-et-support-aarch64-gpuengines)
  - [3.3 Exigences fonctionnelles et non fonctionnelles (`EF-P4-01` à `EF-P4-06`, `ENF-P4-01` à `ENF-P4-04`)](#33-exigences-fonctionnelles-et-non-fonctionnelles-ef-p4-01-à-ef-p4-06-enf-p4-01-à-enf-p4-04)
  - [3.4 Protocole statistique `benchstat` ABBA et critères d'acceptation](#34-protocole-statistique-benchstat-abba-et-critères-dacceptation)
- [4. Jalon 3 (`P3`) — Harnais Automatisé de Campagne Trans-Téra (`F(1T)..F(2,42T+)`) et Métrologie VHDX / SMART TBW](#4-jalon-3-p3--harnais-automatisé-de-campagne-trans-téra-f1tf242t-et-métrologie-vhdx--smart-tbw)
  - [4.1 Architecture `fibtitan campaign` et wrapper hôte `scripts/campaign-win.ps1`](#41-architecture-fibtitan-campaign-et-wrapper-hôte-scriptscampaign-winps1)
  - [4.2 Séquence Profil A (`C:` `~412 Gio`) et gabarit Profil B (`>= 1 To`)](#42-séquence-profil-a-c-412-gio-et-gabarit-profil-b--1-to)
  - [4.3 Exigences fonctionnelles et coupe-circuits (`EF-P3-01` à `EF-P3-06`, `SEC-P3-01` à `SEC-P3-04`)](#43-exigences-fonctionnelles-et-coupe-circuits-ef-p3-01-à-ef-p3-06-sec-p3-01-à-sec-p3-04)
  - [4.4 Schéma JSON de rapport de campagne et critères d'acceptation](#44-schéma-json-de-rapport-de-campagne-et-critères-dacceptation)
- [5. Jalon 4 (`P5`) — Transport SSH Générique (`Colab/`) pour VMs GPU NVMe sans Plafond `50 min` ni `2T`](#5-jalon-4-p5--transport-ssh-générique-colab-pour-vms-gpu-nvme-sans-plafond-50-min-ni-2t)
  - [5.1 Architecture `SSHClient` sur l'interface `colabcli.Client`](#51-architecture-sshclient-sur-linterface-colabcliclient)
  - [5.2 Flux d'exécution distante et reprise `> 50 min`](#52-flux-dexécution-distante-et-reprise--50-min)
  - [5.3 Exigences fonctionnelles et sécurité FinOps USD/h (`EF-P5-01` à `EF-P5-06`, `SEC-P5-01` à `SEC-P5-04`)](#53-exigences-fonctionnelles-et-sécurité-finops-usdh-ef-p5-01-à-ef-p5-06-sec-p5-01-à-sec-p5-04)
  - [5.4 Validation CI `0 USD`, fumée opt-in et critères d'acceptation](#54-validation-ci-0-usd-fumée-opt-in-et-critères-dacceptation)
- [6. Jalon 5 (`P2`) — `FibCockpit v1.3` : Progression SSE Universelle, Reprise OOC, Inspecteur Merkle, SSH et `CTRL_CLOSE_EVENT`](#6-jalon-5-p2--fibcockpit-v13--progression-sse-universelle-reprise-ooc-inspecteur-merkle-ssh-et-ctrl_close_event)
  - [6.1 Protocole universel de progression `stderr` vers SSE](#61-protocole-universel-de-progression-stderr-vers-sse)
  - [6.2 Checkpoints OOC, inspecteur Merkle SVG, pilotage SSH et arrêt Windows](#62-checkpoints-ooc-inspecteur-merkle-svg-pilotage-ssh-et-arrêt-windows)
  - [6.3 Exigences fonctionnelles et sécurité (`EF-P2-01` à `EF-P2-07`, `SEC-P2-01` à `SEC-P2-04`)](#63-exigences-fonctionnelles-et-sécurité-ef-p2-01-à-ef-p2-07-sec-p2-01-à-sec-p2-04)
  - [6.4 Évolution API REST (`20 → 22` routes) et critères d'acceptation](#64-évolution-api-rest-20--22-routes-et-critères-dacceptation)
- [7. Jalon 6 (`P7`) — Généralisation Certifiée aux Nombres de Lucas $L(N)$, Trames `LUCC` v1 et `TitanCert v1.2`](#7-jalon-6-p7--généralisation-certifiée-aux-nombres-de-lucas-ln-trames-lucc-v1-et-titancert-v12)
  - [7.1 Contrat mathématique et format binaire canonique `LUCC` v1](#71-contrat-mathématique-et-format-binaire-canonique-lucc-v1)
  - [7.2 Schéma JSON `TitanCert v1.2` et double oracle algébrique](#72-schéma-json-titancert-v12-et-double-oracle-algébrique)
  - [7.3 Exigences fonctionnelles et sécurité (`EF-P7-01` à `EF-P7-07`, `SEC-P7-01` à `SEC-P7-03`)](#73-exigences-fonctionnelles-et-sécurité-ef-p7-01-à-ef-p7-07-sec-p7-01-à-sec-p7-03)
  - [7.4 Propagation sur les 4 modules, vecteurs dorés et critères d'acceptation](#74-propagation-sur-les-4-modules-vecteurs-dorés-et-critères-dacceptation)
- [8. Jalon 7 (`P6`) — Chaîne de Release Reproductible SLSA et Vérificateur Public `TitanCert` WebAssembly Autonome](#8-jalon-7-p6--chaîne-de-release-reproductible-slsa-et-vérificateur-public-titancert-webassembly-autonome)
  - [8.1 Volet A : workflow `release.yml`, SBOM CycloneDX, SLSA et `CPU/Dockerfile` multi-arch](#81-volet-a--workflow-releaseyml-sbom-cyclonedx-slsa-et-cpudockerfile-multi-arch)
  - [8.2 Volet B : vérificateur public `titancert-wasm` et portail statique hors-ligne](#82-volet-b--vérificateur-public-titancert-wasm-et-portail-statique-hors-ligne)
  - [8.3 Exigences fonctionnelles et sécurité (`EF-P6-01` à `EF-P6-06`, `SEC-P6-01` à `SEC-P6-04`)](#83-exigences-fonctionnelles-et-sécurité-ef-p6-01-à-ef-p6-06-sec-p6-01-à-sec-p6-04)
  - [8.4 Critères d'acceptation et preuve de vérifiabilité publique](#84-critères-dacceptation-et-preuve-de-vérifiabilité-publique)
- [9. Matrice Transversale de Traçabilité, Évolution CI et Discipline de Tests (`PROTO-04`)](#9-matrice-transversale-de-traçabilité-évolution-ci-et-discipline-de-tests-proto-04)
  - [9.1 Matrice de traçabilité `J1`–`J7` ↔ `D-PGM` ↔ `ISS` / `ASM` ↔ `INV`](#91-matrice-de-traçabilité-j1j7--d-pgm--iss--asm--inv)
  - [9.2 Évolution de la CI GitHub Actions (`10 → 13` jobs à `0 CU / 0 USD`)](#92-évolution-de-la-ci-github-actions-10--13-jobs-à-0-cu--0-usd)
  - [9.3 Discipline de tests négatifs (`PROTO-04`) et synchronisation `tools.env`](#93-discipline-de-tests-négatifs-proto-04-et-synchronisation-toolsenv)
- [10. Feuille de Route Séquentielle, Portes Go/No-Go, Risques et Gouvernance SAD / ADRs](#10-feuille-de-route-séquentielle-portes-gono-go-risques-et-gouvernance-sad--adrs)
  - [10.1 Enchaînement opérationnel et portes Go/No-Go inter-jalons](#101-enchaînement-opérationnel-et-portes-gono-go-inter-jalons)
  - [10.2 Registre des risques programme (`RSK-PGM-01` à `RSK-PGM-11`)](#102-registre-des-risques-programme-rsk-pgm-01-à-rsk-pgm-11)
  - [10.3 Gouvernance documentaire, ADRs locales et mise à jour incrémentale du SAD](#103-gouvernance-documentaire-adrs-locales-et-mise-à-jour-incrémentale-du-sad)
- [11. Journal des Révisions et Décisions de Clôture](#11-journal-des-révisions-et-décisions-de-clôture)
  - [11.1 Révision `1.1.0` : corrections vérifiées](#111-révision-110--corrections-vérifiées)
  - [11.2 Révision `1.2.0` : corrections de profondeur et décisions de clôture](#112-révision-120--corrections-de-profondeur-et-décisions-de-clôture)
  - [11.3 Glossaire](#113-glossaire)

---

## 1. Vision Programme, Baseline Vérifiée, Séquence et Décisions de Cadrage

### 1.1 Baseline vérifiée du monorepo `v1.0.0`

Le monorepo public GitHub `agbruneau/Fibonacci` (modules Go sous `github.com/agbruneau/Fib/*`) dispose déjà d'une architecture de production complète, validée à **`0 CU`** sur 4 modules Go `1.26.1` isolés en boîte noire ([`README.md`](README.md), `Architecture/Solution Architecture Document - SAD.md`) :

| Module | Rôle actuel | DAG verrouillé (`arch_test.go`) | Échelle / Preuves vérifiées | Dépendances Go |
|---|---|---|---|---|
| **`CPU/`** (`fibcalc`) | Calculateur multi-algos (`fast`, `matrix`, `fft`, `gmp`), hybride Fermat FFT + NTT `3×64` `5-smooth` (`> 192M` mots), TUI Bubble Tea, PGO | `24` paquets / `49` arêtes `[VÉRIFIÉ]` (`SAD` `ISS-05`) | `[MESURÉ]` `F(100B)` : `1m 59,78 s` Direct (`40,39 Gio`) / `2m 35,72 s` Compact (`28,32 Gio`), `0 unsafe` prod, couv. `93,8 %` | `8` directes ([`CPU/go.mod`](CPU/go.mod), incl. `golang.org/x/sys v0.47.0`) |
| **`GPU/`** (`fibtitan`) | Orchestrateur Go + workers C++20 (`x86-64-v3`, `0 zmm`) et CUDA C++20 (`sm_80..sm_120`, `0` spill PTX), OOC `R3` (`io_uring` + `Toom-2..6` + `SB2x2`/`SB3x3`) | `10` paquets / `11` arêtes / `4` feuilles ([`GPU/internal/arch_test.go`](GPU/internal/arch_test.go)) `[VÉRIFIÉ]` | `[MESURÉ]` `F(100B)` : `22,43–23,91 s` (`0` spill) ; `F(500B)` OOC : `25m 33,7 s` (`80,82 Gio`, `0 o` résiduel `D-08`) ; Go `94,9–95,1 %` | **`0` (`0 go.sum`)** |
| **`Colab/`** (`fibcolab`) | Orchestrateur Google Colab opt-in (`google-colab-cli >= 0.8.1`), transport `ssh -> exec`, Ed25519 `/dev/shm` `0600`, `leases.json` anti-orphelins | `9` paquets / `10` arêtes / `5` feuilles ([`Colab/internal/arch_test.go`](Colab/internal/arch_test.go)) `[VÉRIFIÉ]` | `[MESURÉ]` Parité 3 voies / 4 moteurs `F(10B)` (`T4 --high-mem` + `RTX 5080` + CPU local) pour `0,04 CU` run (`0,07 CU` campagne) ; Go `91,0–91,1 %` | **`0` (`0 go.sum`)** |
| **`Cockpit/`** (`cockpit`) | Serveur local `127.0.0.1` + SPA React `19` / TypeScript / Vite `8` (`//go:embed -tags embed_web`), thème **Black Dark Orange Brûlé**, `fetch()` SSE authentifié (`X-Cockpit-Token`), `20` routes REST | `10` paquets / `22` arêtes / `2` feuilles ([`Cockpit/internal/arch_test.go`](Cockpit/internal/arch_test.go)) `[VÉRIFIÉ]` | `[MESURÉ]` Go `91,0–91,2 %`, Vitest `32/32` (`95,53 %`), Playwright E2E `6/6` (`0` requête externe, `0` `EventSource`, `0 CU`) | **`0` (`0 go.sum`)** |

Contrats partagés stables (`v1.0.0`) :

- **`FIBC` v1** ([`GPU/internal/fibc/fibc.go`](GPU/internal/fibc/fibc.go)) : trame *little-endian* de `24 + 8L` octets (`magic = "FIBC"`, `u32 version = 1`, `u64 n`, `u64 bitlen`, `L` limbes `uint64`, `MaxBitlen = 2^61`, `bitlen == 0 ⇔ n == 0`).
- **`TitanCert v1 / v1.1`** ([`GPU/internal/oracle/oracle.go`](GPU/internal/oracle/oracle.go)) : `cert_version = "titancert-v1.1"`, domaines `"FIBTITAN-CERT-V1.1"`, `"FIBTITAN-BOUNDARY-V1"`, `"FIBTITAN-MERKLE-LEAF-V1"`, `"FIBTITAN-MERKLE-NODE-V1"`, `"FIBTITAN-SIG-V1"`, `<= 4 096` octets JSON, `16..32` premiers de défi CSPRNG 63 bits, `ExactBitlen` 128 bits, Binet `832` bits, témoins `M1 = 2^63 - 25` / `M2 = 2^62 - 57` + Cassini, signature Ed25519 opt-in.
- **Portes qualité & CI** ([`.github/workflows/ci.yml`](.github/workflows/ci.yml), [`scripts/check.sh`](scripts/check.sh), [`scripts/check.ps1`](scripts/check.ps1), [`scripts/test-interop.sh`](scripts/test-interop.sh), [`scripts/test-interop.ps1`](scripts/test-interop.ps1)) : `10` jobs GitHub Actions `0 CU`, synchronisation 4 voies `tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`).

### 1.2 Architecture séquentielle sans reprise `P1 → P4 → P3 → P5 → P2 → P7 → P6`

L'ordre retenu élimine tout travail jetable et chaque jalon s'appuie sur le contrat stabilisé du précédent :

```mermaid
flowchart LR
    J1["J1 : P1 - Alignement ISS-03..05 et verify_docs.go"]
    J2["J2 : P4 - ASM NTT amd64/arm64 et O_DIRECT sans io_uring"]
    J3["J3 : P3 - fibtitan campaign, VHDX et SMART TBW (1T..2,42T)"]
    J4["J4 : P5 - SSHClient 0-dep et FinOps USD/h (VMs NVMe)"]
    J5["J5 : P2 - Cockpit v1.3 (SSE, Resume, Merkle, SSH, CTRL_CLOSE)"]
    J6["J6 : P7 - Lucas L(N), LUCC v1 et TitanCert v1.2"]
    J7["J7 : P6 - Release SLSA, SBOM et titancert-wasm hors-ligne"]

    J1 -->|"Constantes et Q128 alignes"| J2
    J2 -->|"O_DIRECT seccomp + gains NTT"| J3
    J3 -->|"Contrat campaign JSON eprouve"| J4
    J4 -->|"SSHClient + campaign --profile B"| J5
    J5 -->|"UX unifiee prete pour v1.2"| J6
    J6 -->|"Format final v1.2 fige"| J7
```

Pourquoi cet ordre évite toute reprise majeure :

1. **`P1` en premier** assainit les constantes partagées (`FIBC_HEADER_BYTES = 24n`, Q128 Web, barèmes CU/h, compteurs DAG, docs `CPU/`/`GPU/`) et installe la garde mécanique avant toute nouvelle évolution.
2. **`P4` avant `P3` et `P5`** résout le défaut structurel de [`downgrade_to_buffered_locked`](GPU/engines/common/slab_file.hpp) (`io_uring` bloqué par `seccomp` sur VMs/conteneurs cloud → bascule en buffered sans `O_DIRECT`) et débloque les gains NTT/ARM64 *avant* les campagnes longues.
3. **`P3` avant `P5`** valide le moteur de campagne `fibtitan campaign` en local à `0 CU` (Profil A `C:` `~412 Gio`, clôture `ISS-01`/`ASM-05`) avant de l'exposer à distance en Profil B (`P5`).
4. **`P5` avant `P2`** fige les drapeaux CLI et DTOs JSON du mode `--provider ssh` (`USD/h`, `> 50 min`) afin que `FibCockpit v1.3` (`P2`) intègre d'un seul coup progression SSE universelle, reprise OOC, inspecteur Merkle, SSH et `CTRL_CLOSE_EVENT`.
5. **`P7` avant `P6`** fige définitivement `LUCC` v1 et `TitanCert v1.2` afin que la chaîne de release SLSA et le vérificateur public WebAssembly (`P6`) supportent nativement `v1`, `v1.1` et `v1.2` dès la première publication.

### 1.3 Registre complet des décisions `/grill-me` (`D-PGM-01` à `D-PGM-16`)

| ID | Décision de cadrage | Option retenue | Origine | Jalon(s) |
|---|---|---|---|---|
| **`D-PGM-01`** | Emplacement et formalisme du PRD programme | `PRD.md` à la racine du dépôt, formalisme normatif aligné sur le `SAD` et les `README.md` de module qui remplacent les anciens `Colab/PRD.md` / `Cockpit/PRD.md` retirés au commit `254e3c0` (français canadien, IDs `EF`/`ENF`/`SEC`/`D-PGM`/`RSK-PGM`, tags épistémiques, Mermaid) | Ronde 1 (validée) | Tous |
| **`D-PGM-02`** | Ordre séquentiel des 7 projets | **`P1 → P4 → P3 → P5 → P2 → P7 → P6`**, chaque jalon livrable en PR/tag SemVer stable (`v1.1.0`..`v1.6.0`, puis `v2.0.0`) avec CI verte et mise à jour incrémentale du `SAD` | Ronde 1 (validée) | Tous |
| **`D-PGM-03`** | Politique d'invariants d'architecture | Tous les invariants intangibles sont préservés (`0` import croisé, `0-dep` Go `GPU`/`Colab`/`Cockpit`, `0` lib C++ externe, `0 CU / 0 USD` en CI, `D-08`, couvertures `> 90 %` / `>= 95 %`). Seules l'évolution bijective de `GPU/internal/arch_test.go` (`J7`), l'extension d'`isBinaryPath`/`.gitignore` pour `.lucc` (`J6`) et la résolution des préfixes d'audit dans [`CPU/docs/audits/INDEX.md`](CPU/docs/audits/INDEX.md) sont permises | Ronde 1 (validée) | Tous |
| **`D-PGM-04`** | Cibles matérielles de dimensionnement et validation | Station de référence Windows 11 + WSL2 Ubuntu 24.04 + RTX 5080 (Profil A `~412 Gio`, `0 CU`). Le dépôt GitHub `agbruneau/Fibonacci` étant **public** `[VÉRIFIÉ]`, `ARM64` est validé sur runner natif gratuit `ubuntu-24.04-arm` (`0 CU / 0 USD`, repli `qemu-aarch64` pour forks privés) ; le Profil B (`>= 1 To`) et les VMs GPU SSH sont validés à `0 USD` (`FakeClient` + mock `ssh`), prêts pour tir réel opt-in | Ronde 1 + clôture `1.2.0` | `P4`, `P3`, `P5` |
| **`D-PGM-05`** | `P1` — Mécanisme de garde Doc↔Code et périmètre `ISS-03..05` | Outil Go stdlib `0-dep` (`scripts/verify_docs.go`, invoqué par `scripts/check.sh --root-only` et `scripts/check.ps1 -RootOnly`, sans Python) + clôture intégrale `ISS-03c`, `ISS-04c`, `ISS-05b` : Q128 et `24n` dans `bigint.ts`, barèmes CU/h et `45s`/`G4` alignés, resynchronisation de **tous** les fichiers vivants `CPU/docs/**` et commentaires Go (`24/49` et `704` mots), ligne `M3` de `GPU/README.md`, retrait des `4` liens morts de `README.md` et des `19` liens morts du `SAD`, contrôle `PowerShell51Rules` sur `scripts/*.ps1` racine et `--self-test` `6/6` (`PROTO-04`) | Ronde 2 (finalisée `1.2.0`) | `J1 (P1)` |
| **`D-PGM-06`** | `P4` — Profondeur ASM NTT `CPU/internal/bigfft` et seuil de gain | Dispatch runtime via `golang.org/x/sys/cpu` (déjà dans [`CPU/go.mod`](CPU/go.mod), `0` nouvelle dép., `0 unsafe`, `0 go:linkname`, `0 zmm`) : `amd64` BMI2/ADX (`MULX`/`ADCX`/`ADOX` sur `p1`/`p2`/`p3`, Radix-4 DIF/DIT, SmallStages, pointwise Sqr/Mul, Garner 192 bits) + repli baseline `amd64` & `-tags purego` ; `arm64` (`arith_arm64.s` parité 9 noyaux + `ntt_kernels_arm64.s` `UMULH`/`ADCS`) validé CI. Seuil `benchstat` ABBA (`-count=8`, `p < 0,01`) : gain `>= 10 %` noyau isolé ou `>= 5 %` sur `F(50B)`/`F(100B)`, régression `<= 2 %` sur la baseline `100K`/`1M`/`10M` (`bench-baseline.txt`) et sur le temps mur `F(1B)`/`F(10B)`. La règle « mesurer ou retirer » empêche le Volet A de bloquer `J3` | Ronde 2 (finalisée `1.2.0`) | `J2 (P4)` |
| **`D-PGM-07`** | `P4` — Repli OOC sans `io_uring` et portage `aarch64` (`GPU/engines/`) | Chaîne I/O 3 étages dans [`GPU/engines/common/slab_file.hpp`](GPU/engines/common/slab_file.hpp) (`0` lib externe) : (1) `io_uring` `O_DIRECT` → (2) `DirectPreadPoolEngine` (`2..4` threads `pread`/`pwrite` alignés `2 MiB` sur `fd_` unique sous `O_DIRECT` après `maybe_rolling_prealloc_locked`, zéro pollution page cache sous `seccomp`/Colab/Docker) → (3) `pread`/`pwrite` buffered + `POSIX_FADV_DONTNEED` si `EINVAL`/`EOPNOTSUPP`. Support `aarch64` dans [`GPU/engines/cpu/Makefile`](GPU/engines/cpu/Makefile) (`ARCH_CXXFLAGS = -march=armv8.2-a` sur `CXXFLAGS` et `BENCH_CXXFLAGS`, `setarch "$$(uname -m)" -R` pour TSan, contrôle ELF statique `readelf -d` incluant `libaio.so`) et [`GPU/engines/common/sha256_sci61.hpp`](GPU/engines/common/sha256_sci61.hpp) (`[[gnu::target("+crypto")]]`, `__ARM_FEATURE_SHA2`, `HWCAP_SHA2`) | Ronde 2 (finalisée `1.2.0`) | `J2 (P4)` |
| **`D-PGM-08`** | `P3` — Forme du harnais Trans-Téra et métrologie VHDX / SMART TBW | Nouvelle sous-commande Go testable `> 90,0 %` `fibtitan campaign` dans `GPU/` (`--profile A|B`, `--steps`, `--dry-run`, `--max-tbw-gib` défaut `2500`, `--min-nvme-gbs` défaut `3.0`, `--spill-dir`, `--checkpoint-dir`, `--out-dir`, `--sign-key`, `--include-1t-bin-e2e`, `--timeout`, `--leaf-limbs`, `--json`) remontant `SlabDiskTracker::total_{read,write}_bytes()` existants via JSONL v4 + wrapper hôte Windows PowerShell 5.1 ASCII 7 bits `scripts/campaign-win.ps1` (`fsutil sparse queryflag`, `VHDX_Phys_avant/pic/apres` à `t + 5 s`, SMART NVMe `Data Units Written` facultatif via `smartctl`), coupe-circuits *fail-closed* et rapport `[MESURÉ]` JSON/Markdown clôturant `ISS-01`/`ASM-05` | Ronde 2 (finalisée `1.2.0`) | `J3 (P3)` |
| **`D-PGM-09`** | `P5` — Transport SSH générique dans `Colab/` (`0-dep` Go) | Backend `SSHClient` (`Colab/internal/colabcli/ssh_client.go`) implémentant [`colabcli.Client`](Colab/internal/colabcli/client.go) existante (`--provider colab|ssh`, défaut `colab`), préservant le DAG `9/10/5` et `0 go.sum`. Exécution zéro-shell **locale** conforme à `SEC-EXEC-01` dans [`Colab/internal/invariants_test.go`](Colab/internal/invariants_test.go) ; options durcies (`-F none`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ConnectTimeout=15`, `ServerAliveInterval=30`, `ServerAliveCountMax=3`), validation par champ de `--ssh-host`/`--ssh-user`/`--ssh-port`/`--ssh-key`, amorce constante `python3 -I -c` à trames préfixées sur `stdin`, généralisation de [`remote_agent.py`](Colab/internal/colabcli/embedded/remote_agent.py) (`op_probe`/`op_purge`) au `--remote-work-dir` canonique, Ed25519 directe `0600` `/dev/shm` + `shred`/`unlink` | Ronde 3 (finalisée `1.2.0`) | `J4 (P5)` |
| **`D-PGM-10`** | `P5` — FinOps `USD/h`, plafond `> 50 min` et reprise Profil B | Miroir strict de `SEC-COL-01` en `USD` : `--yes-spend-usd` (symétrique de `--yes-spend-cu`) + `--hourly-rate-usd` obligatoire + `--max-usd` (défaut `5.00`, borne `(0, 100.0]`, rejet pré-vol `ExitUsage = 2` si `EstimatedMaxUSD > MaxUSD`). Plafond `--timeout` levé à `12h` par palier (et `--campaign-timeout <= 24h` sur `campaign`) uniquement sur `--provider ssh` avec `--checkpoint-policy auto` et `--resume` sur `--remote-work-dir` (`/var/tmp/fibcolab/<run-id>`, rejet `vfat`/`fuse.drivefs`/`/mnt/g`), compatible `fibtitan campaign --profile B` (`ISS-02`). Tests CI `0 USD` (`FakeClient` + mock `ssh`), fumée opt-in derrière `FIBCOLAB_LIVE_SSH=1` | Ronde 3 (finalisée `1.2.0`) | `J4 (P5)` |
| **`D-PGM-11`** | `P2` — Protocole universel de progression `stderr` → SSE | Normalisation de la ligne `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` (déjà parsée par [`ParseWorkerProgressLine`](Cockpit/internal/adapters/gpu.go)) sur `CPU/` (`-progress-stderr` opt-in avec `-machine`), `GPU/` (`--engine inproc` si `!quiet` et `N >= 1_000_000`) et `Colab/` (phases `bundle|provision|remote_build|remote_cpu|remote_gpu|verify|teardown` + relais `[worker]` distant). Throttling SSE `>= 200 ms` dans `Cockpit/`, `<progress>` déterminé sur toutes les cibles | Ronde 3 (finalisée `1.2.0`) | `J5 (P2)` |
| **`D-PGM-12`** | `P2` — Checkpoints, inspecteur Merkle, UI SSH et `CTRL_CLOSE_EVENT` | `+2` routes REST (`GET /api/v1/checkpoints`, `DELETE /api/v1/checkpoints/{id}` → `22` routes), champs `keep_checkpoints` / `resume_checkpoint_id` (ID confiné) sur `POST /api/v1/jobs` ; objet JSON `merkle_proof` dans [`GPU/internal/cli/verify.go`](GPU/internal/cli/verify.go) et décodage dans [`Cockpit/internal/adapters/verify.go`](Cockpit/internal/adapters/verify.go) + composant SVG `MerkleProofTree.tsx` (`0` prop `style={...}`) dans `#verify` ; sélecteur `Colab (CU)` / `SSH VM (USD/h)` dans `#colab` et `#studio` + `ColabConfirmModal` unifiée ; arrêt `CTRL_CLOSE_EVENT` via `SIGTERM` natif Go en parallélisant fermeture `SSEHub`, `httpSrv.Shutdown`, annulation coopérative des jobs et flush `jobs.jsonl` `< 500 ms` dans [`Cockpit/cmd/cockpit/main.go`](Cockpit/cmd/cockpit/main.go) (`0` nouvel appel Win32, `allowedProcs` inchangée) | Ronde 3 (finalisée `1.2.0`) | `J5 (P2)` |
| **`D-PGM-13`** | `P7` — Format binaire `LUCC` v1 et calcul des nombres de Lucas $L(N)$ | `FIBC` v1 strictement figé ; nouvelle trame binaire canonique symétrique **`LUCC` v1** (`24 + 8L` octets : `magic = "LUCC"`, `u32 version = 1`, `u64 n`, `u64 bitlen`, `L` limbes LE, `MaxBitlen = 2^61`, `bitlen >= 1`, $L(0)=2$, $L(1)=1$). $L(N)$ obtenu en **un** produit final sur `GPU/` (`R2` et OOC `R3`), `CPU/` (`fast`, `fft`, `gmp`) et en **`0` produit supplémentaire** sur `CPU/` `matrix` ($\operatorname{Tr}(Q^N) = F(N+1) + F(N-1)$) ; le mode `pair` coûte `+1` produit pleine taille hors `matrix` (voir §7.1). Mode `pair` : flux bi-trames `FIBC` v1 + `LUCC` v1 en streaming $O(1)$ RAM | Ronde 4 (finalisée `1.2.0`) | `J6 (P7)` |
| **`D-PGM-14`** | `P7` — `TitanCert v1.2` rétrocompatible et double oracle algébrique | `CertVersionV12 = "titancert-v1.2"`, `CertDomainV12 = "FIBTITAN-CERT-V1.2"`, `LucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"`, `SigDomainV1 = "FIBTITAN-SIG-V1"` (`<= 4 KiB` `lucas`, `<= 6 KiB` `pair`), émis pour `--sequence lucas|pair` (`--sequence fib` reste `titancert-v1.1`). Séparation stricte des clés Fibonacci (présentes en `fib`/`pair`, omises en `lucas`) et des clés `lucas_*` / `lucc_sha256` (présentes en `lucas`/`pair`). Double oracle : `ExactBitlenLucas` Q128 exact (`ExactBitlenLucas(0) = 2`, `floor(n * log2(phi)) + 1` via `log2PhiHi/Lo` existants pour tout $n \ge 1$), `VerifyLucasTopLimbsBinet` 832 bits, résidus $L(N) \bmod p_i$ + identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ (`lucas_identity_ok`) sur `16..32` premiers CSPRNG 63 bits | Ronde 4 (finalisée `1.2.0`) | `J6 (P7)` |
| **`D-PGM-15`** | `P6` — Chaîne de release reproductible SLSA et `CPU/Dockerfile` | Workflow `.github/workflows/release.yml` sur tags SemVer stables `v[0-9]+.[0-9]+.[0-9]+` (`0 CU`, gating CI préalable, `-trimpath -buildvcs=false`, `SOURCE_DATE_EPOCH`), archives multi-OS/arch (`fibcalc`, `fibtitan`, `fibtitan-cpu`, `fibcolab`, `cockpit -tags embed_web`, `titancert-verifier-web.tar.gz`), `SHA256SUMS.txt`, SBOM CycloneDX 1.5 JSON par module, attestations SLSA v1 Build L2 (`actions/attest-build-provenance`, `gh attestation verify <archive> --repo agbruneau/Fibonacci`), et [`CPU/Dockerfile`](CPU/Dockerfile) sans `apt-get` (`FROM --platform=$BUILDPLATFORM`, `BUILD_DATE` issu de `SOURCE_DATE_EPOCH`, garde de parité `-X` `STR-02` avec [`CPU/Makefile`](CPU/Makefile)) | Ronde 4 (finalisée `1.2.0`) | `J7 (P6)` |
| **`D-PGM-16`** | `P6` — Vérificateur public `TitanCert` WASM autonome hors-ligne | Paquet `GPU/cmd/titancert-wasm` structuré sans exclusion `go list` (`verifier.go` sans tag + `main_wasm.go` `js && wasm` + `main_stub.go` `!(js && wasm)`, importe uniquement `GPU/internal/fibc` et `GPU/internal/oracle`, `0` dep Go, bijection `11/13/4` exacte sur tous les OS) ; artefacts compilés dans `GPU/build/verifier/` + portail statique `GPU/web/verifier/` en ES2022 natif typé JSDoc `// @ts-check` (`0` `package.json` dans `GPU/`, thème Black Dark Orange Brûlé `dark` + `high-contrast`, WCAG AA/AAA, `0` CDN, `0` requête externe, `0` prop `style={...}`, CSP `'self' 'wasm-unsafe-eval'`). Streaming local `.fibc`/`.lucc` via `File.slice()` `16 MiB` en $O(1)$ RAM, validé Playwright E2E CI (`0` requête externe, `0 CU`) | Ronde 4 (finalisée `1.2.0`) | `J7 (P6)` |

### 1.4 Invariants intangibles (`INV-01` à `INV-10`) et évolution des 4 DAGs

Tous les jalons `J1`–`J7` doivent préserver mécaniquement les dix invariants suivants :

| ID | Invariant intangible | Mécanisme de blocage automatisé |
|---|---|---|
| **`INV-01`** | Isolation stricte inter-modules (`0` import Go croisé `CPU` ↔ `GPU` ↔ `Colab` ↔ `Cockpit`, aucun 5e module Go) | `neighborModulePrefixes` dans les 4 `invariants_test.go` |
| **`INV-02`** | Politique `0-dep` Go (`0 go.sum`) sur `GPU/`, `Colab/` et `Cockpit/` ; `0` nouvelle dépendance tierce dans `CPU/go.mod` sans ADR | `ZeroThirdPartyDeps` + `go list -m all` |
| **`INV-03`** | Zéro bibliothèque dynamique C/C++ externe (`libgmp`, `libzstd`, `liburing`, `libaio`, `libcudart`, `libcufft`, `libcrypto`, `libssl`) sur `GPU/engines/` | `readelf -d` / `ldd` dans [`GPU/engines/cpu/Makefile`](GPU/engines/cpu/Makefile) et [`GPU/engines/cuda/Makefile`](GPU/engines/cuda/Makefile) |
| **`INV-04`** | Zéro instruction AVX-512 `zmm` et zéro spill registre PTX (`sm_80..sm_120`, `300/300` instanciations) | `objdump -d` (`zmm`) et `check-ptxas-spill` |
| **`INV-05`** | Zéro `unsafe` en production hors confinements Win32 strictement énumérés (`probe_windows.go`, `proc_windows.go`) ; zéro `//nolint` ni `TODO`/`FIXME` en prod (`GPU`/`Colab`/`Cockpit`) et liste figée `CPU/` ; tout identifiant d'audit dans un commentaire `.go` de `CPU/` doit résoudre dans [`CPU/docs/audits/INDEX.md`](CPU/docs/audits/INDEX.md) | `NoUnsafeImports`, `NoNolintOrTodoComments`, `NoUnjustifiedNolint`, [`TestAuditIdentifiersResolve`](CPU/internal/audit_ids_test.go) |
| **`INV-06`** | Exécution zéro shell (`SEC-EXEC-01`) vérifiée par AST sur les modules Go (interdiction de `cmd /c`, `powershell -c`, `sh -c`, `bash -c`, `os.StartProcess`, `syscall.Exec`, `exec.Cmd{}` littéral, `*.Path = ...` ; liste blanche explicite `allowedExecBinaries` dans `GPU/`) | `NoShellInjection` + tests négatifs `RejectViolations` |
| **`INV-07`** | Discipline budgétaire **`0 CU` et `0 USD`** par défaut, au démarrage, en diagnostic, en planification et sur `100 %` des tests et jobs CI (attention : dans `GPU/`, `ZeroCULocalPaths` interdit même le mot `colab` dans tout script/Makefile) | `ZeroCUAutomatedGates`, `ZeroCUAndNoColab`, `TestZeroCULocalPaths` |
| **`INV-08`** | Règle **`D-08`** : zéro empreinte disque résiduelle par défaut (spill, `.tmp`, checkpoints non conservés, `.fibc`/`.lucc` hors opt-in, artefacts de couverture) sur succès, erreur, timeout et signal | `contracts/m2_ooc_test.go`, `trap EXIT`, `try-finally` |
| **`INV-09`** | Seuils de couverture bloquants : `CPU >= 90,0 %`, `GPU > 90,0 %` (`fibc`/`oracle >= 95,0 %`), `Colab > 90,0 %` (`budget`/`remoteprobe >= 95,0 %`), `Cockpit > 90,0 %` (`domain`/`artifacts`/`scheduler >= 95,0 %`), `Cockpit/web > 90,0 %` lignes | `scripts/check.{sh,ps1}` + CI GitHub Actions |
| **`INV-10`** | Encodage UTF-8 sans BOM + LF strict (`0` CR ; extension `.lucc` ajoutée à `isBinaryPath` en `J6`), scripts `.ps1` (modules **et** racine `scripts/*.ps1`) ASCII 7 bits pur compatibles Windows PowerShell 5.1, `0` prop JSX `style={...}`, `0` `EventSource`, `0` conversion base 10 de $F(N)$ ou $L(N)$ | `EncodingAndLF`, `PowerShell51Rules`, `NoInlineStyleJSX`, `NoBase10Residuals` |

Évolution prévisionnelle contrôlée des bijections DAG `arch_test.go` sur l'ensemble du programme :

| Module | État initial (`v1.0.0`) | Jalon modifiant le DAG | État cible final (`v2.0.0`) | Détail exact de l'évolution autorisée |
|---|---|---|---|---|
| **`CPU/`** | `24` paquets / `49` arêtes | Aucun (`P4`/`P2`/`P7` restent intra-paquets) | `24` paquets / `49` arêtes | Fichiers ajoutés dans `internal/bigfft`, `internal/fibc`, `internal/oracle`, `internal/fibonacci` sans nouvelle arête |
| **`GPU/`** | `10` paquets / `11` arêtes / `4` feuilles | **`J7 (P6)`** uniquement | **`11` paquets / `13` arêtes / `4` feuilles** | Ajout de `cmd/titancert-wasm` → `{internal/fibc, internal/oracle}` (`+1` paquet, `+2` arêtes, visible par `go list ./...` sur tous les OS grâce à `verifier.go` sans tag `js && wasm`). `P3` (`campaign.go` dans `internal/cli`) et `P7` (`lucas.go` dans `internal/fibc`, `internal/oracle`, `internal/fastpath`) n'ajoutent aucune arête |
| **`Colab/`** | `9` paquets / `10` arêtes / `5` feuilles | Aucun (`P5`/`P2`/`P7` restent intra-paquets) | `9` paquets / `10` arêtes / `5` feuilles | Ajout de `ssh_client.go` dans `internal/colabcli` et garde USD dans `internal/budget` sans nouvelle arête |
| **`Cockpit/`** | `10` paquets / `22` arêtes / `2` feuilles | Aucun (`P1`/`P2`/`P7` restent intra-paquets) | `10` paquets / `22` arêtes / `2` feuilles | Nouvelles routes dans `internal/api`, méthodes dans `internal/artifacts`/`internal/adapters`, composants dans `web/src/` |

### 1.5 Non-objectifs explicites du programme

1. **Aucune IA / LLM / RAG / MCP au runtime** : les 4 modules demeurent `100 %` mathématiquement déterministes.
2. **Aucune exposition réseau publique de `FibCockpit`** : écoute strictement loopback `127.0.0.1` / `localhost` / `::1` sans authentification multi-utilisateurs ni cookie de session.
3. **Aucun support `--with-gmp` sur VM Google Colab (`ISS-03a`)** : acté hors périmètre (éviterait l'embarquement de Go `>= 1.26.1` et des dépendances tierces de `CPU/` sur la VM éphémère) ; les algorithmes `fast`/`matrix`/`fft`/`all` restent disponibles en `CGO_ENABLED=0`.
4. **Aucun support TPU ni Google Drive (`fuse.drivefs`, `/mnt/g`)** : maintenus strictement rejetés *fail-closed* (`ExitUsage = 2` / `ExitRuntimeIO = 4`).
5. **Aucune conversion décimale base 10 complète** des résultats $F(N)$ ou $L(N)$ : seules les trames binaires `FIBC`/`LUCC` et la notation scientifique exacte `sci61` ($O(1)$) sont produites.
6. **Aucune dépense cloud automatique** : aucun job CI, test unitaire, test E2E ou script de vérification par défaut ne consomme de CU ni de `USD`.
7. **Aucun 5e module Go** : `SSHClient` (`P5`) vit dans `Colab/`, `fibtitan campaign` (`P3`) et `cmd/titancert-wasm` (`P6`) vivent dans `GPU/`, et `verify_docs.go` (`P1`) vit dans `scripts/` en outil autonome exécuté par `go run` sans `go.mod` racine.

---

## 2. Jalon 1 (`P1`) — Alignement `ISS-03..05` et Garde Mécanique Doc↔Code (`verify-docs`)

### 2.1 Constats vérifiés et dérives à clore

L'audit source de la baseline `v1.0.0`, revérifié le `2026-12-28`, confirme les dérives suivantes :

| Réf. | Emplacement exact | Valeur erronée ou divergente `[VÉRIFIÉ]` | Valeur canonique autoritaire `[VÉRIFIÉ]` |
|---|---|---|---|
| **`ISS-04c`** | [`Cockpit/web/src/lib/bigint.ts`](Cockpit/web/src/lib/bigint.ts) (`FIBC_HEADER_BYTES`, `estimateFibonacciMetrics`) | `FIBC_HEADER_BYTES = 64n` et approximation décimale `SCALE_18` (dérive potentielle `±1` bit près de `2.5e18`) | `FIBC_HEADER_BYTES = 24n` ([`GPU/internal/fibc/fibc.go`](GPU/internal/fibc/fibc.go)) et arithmétique `BigInt` Q128 calquée sur [`Cockpit/internal/domain/index.go`](Cockpit/internal/domain/index.go) |
| **`ISS-03c-1`** | [`Cockpit/web/src/lib/validators.ts`](Cockpit/web/src/lib/validators.ts) (`COLAB_PROFILES`) | `suggestedBurnRate` indicatifs divergents (`L4: 4.82`, `A100-40: 11.77`, `A100-80: 15.0`) | Barèmes mesurés de [`Colab/internal/budget/budget.go`](Colab/internal/budget/budget.go) : `RateL4CUHour = 3.09`, `RateA100CUHour = 13.10` (`RateVersion = "2026-12-23"`) |
| **`ISS-03c-2`** | `Colab/PRD.md` (**retiré** au commit `254e3c0`) | Mentionnait `ProvisionOverhead = 1m` et une chaîne de repli sans `G4` ; dérive éteinte par le retrait, mais [`README.md`](README.md) (`4` liens aux lignes `418` et `423`) et `Architecture/Solution Architecture Document - SAD.md` (`19` lignes : `109`, `384–386`, `556`, `587`, `1363`, `1466`, `1512`, `1537`, `1541`, `1668`, `1767–1768`, `1809–1810`, `1836–1837`, `1915–1916`, `1967–1968`) lient encore les PRD/PLAN de module retirés | `DefaultProvisionOverhead = 45 * time.Second` et `descendingFallbackOrder = ["H100", "G4", "A100", "L4", "T4", "none"]` ([`Colab/internal/budget/budget.go`](Colab/internal/budget/budget.go)) ; remplacement des liens morts par [`Colab/README.md`](Colab/README.md) et [`Cockpit/README.md`](Cockpit/README.md) |
| **`ISS-05b-1`** | [`CPU/docs/ARCH.md`](CPU/docs/ARCH.md), [`CPU/docs/TESTING.md`](CPU/docs/TESTING.md), [`CPU/docs/BUILD.md`](CPU/docs/BUILD.md), [`CPU/docs/PORTABILITY.md`](CPU/docs/PORTABILITY.md), [`CPU/docs/architecture/dependency-graph.md`](CPU/docs/architecture/dependency-graph.md), [`CPU/docs/architecture/README.md`](CPU/docs/architecture/README.md), [`CPU/docs/architecture/validation/validation-report.md`](CPU/docs/architecture/validation/validation-report.md) | Mentionnent `23` paquets / `48` arêtes dans la documentation vivante (hors entrées historiques datées de `CHANGELOG.md` et `ADR-0014`/`0015`) | `24` paquets / `49` arêtes verrouillés par [`CPU/internal/arch_test.go`](CPU/internal/arch_test.go) |
| **`ISS-05b-2`** | [`CPU/docs/PERFORMANCE.md`](CPU/docs/PERFORMANCE.md), [`CPU/docs/ARCH.md`](CPU/docs/ARCH.md), [`CPU/docs/CALIBRATION.md`](CPU/docs/CALIBRATION.md), [`CPU/docs/REFERENCES.md`](CPU/docs/REFERENCES.md), [`CPU/docs/algorithms/BIGFFT.md`](CPU/docs/algorithms/BIGFFT.md), [`CPU/docs/algorithms/COMPARISON.md`](CPU/docs/algorithms/COMPARISON.md), [`CPU/docs/algorithms/FAST_DOUBLING.md`](CPU/docs/algorithms/FAST_DOUBLING.md), [`CPU/docs/algorithms/FFT.md`](CPU/docs/algorithms/FFT.md), [`CPU/docs/algorithms/MATRIX.md`](CPU/docs/algorithms/MATRIX.md), [`CPU/docs/architecture/flows/fastdoubling.md`](CPU/docs/architecture/flows/fastdoubling.md), [`CPU/docs/architecture/flows/fft-pipeline.md`](CPU/docs/architecture/flows/fft-pipeline.md), commentaires Go [`CPU/internal/fibonacci/constants.go`](CPU/internal/fibonacci/constants.go) et [`CPU/internal/fibonacci/fastdoubling.go`](CPU/internal/fibonacci/fastdoubling.go), notes sur `ADR-0016`/`0017` | Citent un seuil récursif Fermat de `1,152` mots | `defaultFermatRecursiveFFTThreshold = 704` et `defaultFermatRecursiveFFTSqrThreshold = 704` ([`CPU/internal/bigfft/fermat.go`](CPU/internal/bigfft/fermat.go)) |
| **`ISS-05b-3`** | [`GPU/README.md`](GPU/README.md) | Anciennes métriques sur la ligne `M3` (ligne `190`) ; les références à `PRD.md` / `PLAN.md` signalées par le `SAD` sont **déjà absentes** (`0` occurrence) | Aligner la ligne `M3` sur les mesures consolidées de la baseline |

### 2.2 Exigences fonctionnelles (`EF-P1-01` à `EF-P1-05`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P1-01`** | **Alignement Q128 et en-tête `FIBC` `24n` côté Web** | Corriger `FIBC_HEADER_BYTES = 24n` dans [`Cockpit/web/src/lib/bigint.ts`](Cockpit/web/src/lib/bigint.ts) et porter `estimateFibonacciMetrics` en constantes Q128 exactes (`LOG2_PHI_HI/LO`, `FRAC_HALF_LOG2_FIVE_HI/LO`) bit-identiques à [`Cockpit/internal/domain/index.go`](Cockpit/internal/domain/index.go). Ajouter un vecteur Vitest croisé couvrant `0`, `1`, `2`, `93`, `94`, `1M`, `10B`, `100B`, `500B`, `1T`, `2T`, `2.5e18`. |
| **`EF-P1-02`** | **Synchronisation des barèmes et paramètres `Colab/` ↔ `Cockpit/`** | Aligner `COLAB_PROFILES` dans [`Cockpit/web/src/lib/validators.ts`](Cockpit/web/src/lib/validators.ts) sur `L4: 3.09`, `A100-40: 13.10`, `A100-80: 13.10` avec export d'une constante `RATE_VERSION = '2026-12-23'`, et documenter dans [`Colab/README.md`](Colab/README.md), qui remplace `Colab/PRD.md` retiré, `45s`, `G4` dans `descendingFallbackOrder` et `--with-gmp` hors périmètre (`ISS-03a`). |
| **`EF-P1-03`** | **Resynchronisation documentaire intégrale `CPU/`, `GPU/`, `README.md` et `SAD`** | Corriger `24` paquets / `49` arêtes dans les `7` documents vivants `CPU/docs/**` listés en `ISS-05b-1`, `704` mots dans les `11` documents vivants `CPU/docs/**` et les `2` commentaires Go (`constants.go`, `fastdoubling.go`) listés en `ISS-05b-2` (avec note de mise à jour datée dans `CPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md` et `0017`, sans réécrire `CHANGELOG.md` ni `ADR-0014`/`0015`), aligner la ligne `M3` de [`GPU/README.md`](GPU/README.md), et remplacer les liens morts vers `{Colab,Cockpit}/{PRD,PLAN}.md` dans [`README.md`](README.md) (`4` liens) et le `SAD` (`19` lignes). |
| **`EF-P1-04`** | **Outil Go stdlib `scripts/verify_docs.go` (`0-dep`, cross-OS)** | Écrire un vérificateur autonome en Go stdlib pur (sans Python, sans nouveau `go.mod`) analysant le code source et la documentation pour contrôler mécaniquement : (1) en-tête `FIBC` = `24` dans `CPU/`, `GPU/`, `Cockpit/internal/domain/index.go` et `Cockpit/web/src/lib/bigint.ts` ; (2) `RateL4CUHour`, `RateA100CUHour`, `RateVersion` et `DefaultProvisionOverhead` concordants entre `budget.go`, `validators.ts` et `Colab/README.md` ; (3) compteurs DAG extraits des 4 `arch_test.go` (paire `(paquets, arêtes)` pour `CPU/` ; triplet `(paquets, arêtes, feuilles)` pour `GPU/`, `Colab/`, `Cockpit/`) vs [`README.md`](README.md), `SAD` et tous les documents vivants `CPU/docs/**/*.md` (hors `CPU/docs/adr/` et `CPU/CHANGELOG.md`) ; (4) absence de la valeur obsolète `1,152` / `1 152` pour le seuil récursif Fermat (`704`) dans `CPU/docs/**/*.md` (hors `adr/`) et `CPU/internal/**/*.go` ; (5) résolution de **tous** les liens relatifs et ancres GFM (y compris chemins `%20` décodés) dans `*.md` racine et `Architecture/Solution Architecture Document - SAD.md` ; (6) conformité `PowerShell51Rules` + UTF-8 LF sur tous les scripts racine `scripts/*.ps1` (comblant l'angle mort entre les 4 `invariants_test.go` de module, qui préparent ainsi l'arrivée de `scripts/campaign-win.ps1` en `J3`). |
| **`EF-P1-05`** | **Intégration dans les portes qualité racine** | Exécuter `go run scripts/verify_docs.go` et `go run scripts/verify_docs.go --self-test` en étape dédiée dans [`scripts/check.sh`](scripts/check.sh) (`--root-only` inclus) et [`scripts/check.ps1`](scripts/check.ps1) (`-RootOnly` inclus), sous le contrôle du job CI `interop-fibc` (`ubuntu-latest` et `windows-latest`). |

### 2.3 Exigences non fonctionnelles et contrat `PROTO-04` (`ENF-P1-01` à `ENF-P1-03`)

- **`ENF-P1-01` — Portabilité et zéro dépendance** : `scripts/verify_docs.go` n'importe que la bibliothèque standard Go (`go/ast`, `go/parser`, `go/token`, `os`, `path/filepath`, `regexp`, `net/url`), fonctionne à l'identique sous Linux, WSL2, macOS et Windows 11, en `< 2 s` (`0 CU`, `0` écriture disque).
- **`ENF-P1-02` — Test négatif obligatoire (`PROTO-04`)** : mode normatif `go run scripts/verify_docs.go --self-test`, invoqué par `check.{sh,ps1}`, prouvant que chaque règle échoue sur fixture synthétique altérée (`6/6` cas négatifs) : (a) `FIBC_HEADER_BYTES = 64n`, (b) `L4: 4.82`, (c) `23 paquets / 48 arêtes`, (d) `1 152` mots Fermat dans `CPU/docs/` ou un commentaire `.go`, (e) lien relatif brisé ou ancre TDM inexistante, (f) script `scripts/*.ps1` violant `PowerShell51Rules` (octet non-ASCII ou opérateur `&&`). Sans `go.mod` racine, `go test ./scripts` échoue `[VÉRIFIÉ]` : `--self-test` constitue donc l'unique contrat d'autotest normatif.
- **`ENF-P1-03` — Déterminisme et non-régression** : aucune modification de logique mathématique ni de contrat binaire ; seuls deux commentaires documentaires `.go` (`constants.go`, `fastdoubling.go`) sont actualisés dans `CPU/`, sans nouvel identifiant d'audit inconnu de [`CPU/docs/audits/INDEX.md`](CPU/docs/audits/INDEX.md).

### 2.4 Conception technique, fichiers impactés et critères d'acceptation

- **Fichiers créés** : `scripts/verify_docs.go` (avec `--self-test` `6/6` intégré).
- **Fichiers modifiés** : [`Cockpit/web/src/lib/bigint.ts`](Cockpit/web/src/lib/bigint.ts), `Cockpit/web/src/lib/bigint.test.ts`, [`Cockpit/web/src/lib/validators.ts`](Cockpit/web/src/lib/validators.ts), [`Colab/README.md`](Colab/README.md), [`README.md`](README.md), les documents `CPU/docs/**` et les `2` commentaires Go listés en §2.1 (`ISS-05b-1`, `ISS-05b-2`), [`GPU/README.md`](GPU/README.md), [`scripts/check.sh`](scripts/check.sh), [`scripts/check.ps1`](scripts/check.ps1), [`scripts/test-interop.ps1`](scripts/test-interop.ps1) (alignés sur `PowerShell51Rules` incluant `InvariantCulture`), `Architecture/Solution Architecture Document - SAD.md` (purge des `19` lignes de liens morts + clôture `ISS-03c`, `ISS-04c`, `ISS-05b`).
- **Critères d'acceptation** :
  1. `bash scripts/check.sh --root-only` et `scripts/check.ps1 -RootOnly` retournent `0` et affichent `verify_docs: PASS` + `self-test (6/6 negative cases): PASS`.
  2. `estimateFibonacciMetrics(n).bitlen` coïncide bit pour bit avec `ExactBitlen(n)` sur les `12` paliers de `0` à `2.5e18` (Vitest vert).
  3. Zéro occurrence résiduelle de `23 packages`/`48 edges`/`1,152 words` dans la documentation vivante et les commentaires Go de `CPU/`, et zéro lien brisé dans [`README.md`](README.md) ni le `SAD`.
  4. `make check` (`0 CU`) et les `10/10` jobs CI sont verts.

---

## 3. Jalon 2 (`P4`) — Noyaux ASM NTT `CPU/` (`amd64` et `arm64`) et Repli OOC `O_DIRECT` + `aarch64` (`GPU/engines/`)

### 3.1 Volet A : noyaux assembleur NTT `CPU/internal/bigfft`

Aujourd'hui, l'arithmétique Fermat de `CPU/` dispose de noyaux assembleur x86-64 baseline ([`CPU/internal/bigfft/arith_amd64.s`](CPU/internal/bigfft/arith_amd64.s)), tandis que **100 % des noyaux NTT `3×64` bits** (`50B`–`100B`) passent par du Go générique ([`CPU/internal/bigfft/ntt_kernels_generic.go`](CPU/internal/bigfft/ntt_kernels_generic.go) → `ntt_kernels_ref.go`) et qu'`arm64` ne dispose d'aucun fichier `.s`.

Architecture cible (`D-PGM-06`) :

- **Détection CPU sans nouvelle dépendance** : utiliser `golang.org/x/sys/cpu` (déjà dépendance directe dans [`CPU/go.mod`](CPU/go.mod)) dans `internal/bigfft/ntt_dispatch_amd64.go` (`//go:build amd64 && !purego`) :
  - Niveau 2 (rapide) : `cpu.X86.HasBMI2 && cpu.X86.HasADX` → noyaux `ntt_kernels_amd64.s` exploitant `MULX`, `ADCX`, `ADOX` (chaînes de retenues doubles sans dépendance séquentielle `MULQ`/`ADCQ`), **`0` instruction `zmm` AVX-512**.
  - Niveau 1 (baseline) : `amd64` sans BMI2/ADX → noyaux de référence Go (ou noyaux baseline uniquement si gain `>= 10 %` démontré).
  - Repli `-tags purego` et `!amd64 && !arm64` : `ntt_kernels_generic.go` inchangé.
- **Périmètre des noyaux `amd64` (`ntt_kernels_amd64.s`)** :
  1. Papillons **Radix-4 DIF/DIT** pour `p1` (Goldilocks `2^64 - 2^32 + 1`), `p2` (Solinas `2^64 - 2^40 + 1`) et `p3` (Montgomery `2^64 - 241·2^32 + 1`) `[VÉRIFIÉ]` (`nttP1`..`nttP3` dans [`ntt_primes.go`](CPU/internal/bigfft/ntt_primes.go)), notés en minuscules pour éviter la collision avec les projets `P1`..`P7`.
  2. Étages L1 **`nttDIFSmallStages` / `nttDITSmallStages`**.
  3. Boucles **`nttPointwiseSqr` / `nttPointwiseMul`** (`p1`/`p2`/`p3`).
  4. Recombinaison **`garnerStage1X2` / `garnerCarryPass1Chunk`** (`192` bits sans branche).
  - Les têtes/queues Radix-3 et Radix-5 ne sont portées en ASM que si leur part de profil CPU (`-cpuprofile` à `F(100B)`) dépasse `5 %` et satisfait la porte `benchstat`.
- **Portage `arm64` (`//go:build arm64 && !purego`)** :
  1. `internal/bigfft/arith_arm64.s` : parité exacte des `9` noyaux de [`arith_amd64.s`](CPU/internal/bigfft/arith_amd64.s) (`UMULH`/`MUL`/`ADDS`/`ADCS`/`SUBS`/`SBCS`).
  2. `internal/bigfft/ntt_kernels_arm64.s` : papillons Radix-4 `p1`/`p2`/`p3`, pointwise Sqr/Mul et Garner `192` bits en `UMULH`/`ADCS`.
  3. `0` `unsafe`, `0` `go:linkname`, annotations `//go:noescape` et conformité `go vet` / `asm` Go `1.26+`.
- **Validations automatiques** : cross-validation exhaustive contre `ntt_*Ref` et `math/big`, `FuzzNTTMulSqr` (`>= 120 s` hebdomadaire), flag de test permettant de forcer le niveau de dispatch (`baseline` vs `BMI2/ADX`) afin de couvrir les deux chemins en `-race`, conformité des commentaires `.go` à [`TestAuditIdentifiersResolve`](CPU/internal/audit_ids_test.go), et job CI `cpu-arm64` sur runner natif gratuit `ubuntu-24.04-arm` (`agbruneau/Fibonacci` étant public `[VÉRIFIÉ]`, avec repli `qemu-aarch64` réservé aux forks privés).

### 3.2 Volet B : chaîne I/O 3 étages `SlabFile` et support `aarch64` (`GPU/engines/`)

Dans [`GPU/engines/common/slab_file.hpp`](GPU/engines/common/slab_file.hpp), lorsque `io_uring_setup` échoue (`ENOSYS` / `EPERM`, situation standard sous profils `seccomp` Google Colab, Docker et certains hébergeurs cloud — `ISS-03b`), `downgrade_to_buffered_locked` retire aujourd'hui `O_DIRECT` et retombe directement sur du `pread`/`pwrite` tamponné séquentiel, polluant le cache de pages OS sur `80..830 Gio` de spill OOC.

Architecture cible de la chaîne I/O 3 étages (`D-PGM-07`) :

```mermaid
flowchart TD
    REQ["Ouverture SlabFile (spill_dir ext4/xfs/nvme)"]
    S1{"Etage 1 : io_uring_setup + O_DIRECT OK ?"}
    U1["io_uring_direct (syscalls natifs, 0 liburing, QD=16)"]
    S2{"Etage 2 : O_DIRECT accepte (sans EINVAL/EOPNOTSUPP) ?"}
    U2["pread_pool_direct (2..4 threads pread/pwrite alignes 2 MiB, O_DIRECT)"]
    U3["buffered_fadvise (pread/pwrite + POSIX_FADV_DONTNEED, repli FS virtuel)"]

    REQ --> S1
    S1 -->|"Oui"| U1
    S1 -->|"Non (ENOSYS/EPERM seccomp)"| S2
    U1 -->|"EINVAL runtime (ex. simulated)"| S2
    S2 -->|"Oui (Colab / Docker / NVMe)"| U2
    S2 -->|"Non (EINVAL / EOPNOTSUPP)"| U3
```

1. **Étage 1 (`io_uring_direct`)** : inchangé (meilleur débit local WSL2 / bare-metal NVMe, `0` `liburing`).
2. **Étage 2 (`pread_pool_direct`)** : nouvelle classe `DirectPreadPoolEngine` dans [`slab_file.hpp`](GPU/engines/common/slab_file.hpp) (`2` à `4` threads dédiés configurables via `SlabIoConfig::direct_pool_threads`, découpage par tranches disjointes alignées `2 MiB`, réutilisation de `HugeU64Vec`, **`O_DIRECT` maintenu actif**, `0` pollution du page cache, `0` `libaio`). Invariant de concurrence TSan : `maybe_rolling_prealloc_locked` (`fallocate`) s'exécute une seule fois sous `mu_` avant l'essaimage, puis les `2..4` workers émettent leurs appels POSIX `pread`/`pwrite` sans course sur `fd_` unique (offsets explicites disjoints, aucune mutation du curseur fichier). Exposition d'un accesseur `SlabFile::io_backend_mode()` retournant `"io_uring_direct" | "pread_pool_direct" | "buffered_fadvise"` propagé dans `fibtitan doctor --json` et les métriques de diagnostic JSONL v4 (rétrocompatible).
3. **Étage 3 (`buffered_fadvise`)** : activé uniquement si `O_DIRECT` échoue à l'ouverture ou en vol (`EINVAL`/`EOPNOTSUPP`).
4. **Injection de faute déterministe** : ajouter `SlabIoConfig::simulate_io_uring_eperm` pour tester l'étage 2 sous ASan/UBSan, TSan et `gcov` même sur une machine où `io_uring` fonctionne.
5. **Portage `aarch64` (`GPU/engines/cpu/`)** :
   - [`GPU/engines/cpu/Makefile`](GPU/engines/cpu/Makefile) : détecter `uname -m` (ou `TARGET_ARCH=x86_64|aarch64`) et factoriser `ARCH_CXXFLAGS` sur **`CXXFLAGS` et `BENCH_CXXFLAGS`** (tous deux codés en dur à `-march=x86-64-v3` aujourd'hui `[VÉRIFIÉ]`). Sur `x86_64`, conserver `-march=x86-64-v3` + contrôle `0 zmm`. Sur `aarch64`, compiler le binaire avec `-O3 -march=armv8.2-a` (cible minimale ARMv8.2 : Graviton2+, Ampere Altra, NVIDIA Grace, runners `ubuntu-24.04-arm` ; les cœurs ARMv8.0 comme le Cortex-A72 sont hors cible), remplacer `setarch x86_64 -R` dans `test-tsan` par `setarch "$$(uname -m)" -R` (`setarch x86_64` échoue sur `aarch64` `[VÉRIFIÉ]`), et remplacer `ldd $@` (inopérant en cross-compilation `aarch64-linux-gnu-g++`) par l'inspection ELF statique `readelf -d $@` vérifiant l'absence de `NEEDED` parmi `libgmp|libzstd|libcudart|libcufft|libcrypto|libssl|liburing|libaio` (`libaio.so` ajouté à la garde actuelle).
   - [`GPU/engines/common/sha256_sci61.hpp`](GPU/engines/common/sha256_sci61.hpp) : conserver `-march=armv8.2-a` global afin de ne jamais émettre d'instruction crypto hors garde, et annoter `compress_blocks_arm_sha2` avec `[[gnu::target("+crypto")]]` (en miroir exact de `[[gnu::target("sha,ssse3,sse4.1")]]` sur `x86_64` `[VÉRIFIÉ]`), `<arm_neon.h>`, `#if defined(__aarch64__)` (`__ARM_FEATURE_SHA2`), intrinsics `vsha256hq_u32` / `vsha256h2q_u32` / `vsha256su0q_u32` / `vsha256su1q_u32`, dispatch runtime `getauxval(AT_HWCAP) & HWCAP_SHA2` honorant le crochet existant `Sha256::set_force_scalar_for_test(bool)` et repli scalaire portable.

### 3.3 Exigences fonctionnelles et non fonctionnelles (`EF-P4-01` à `EF-P4-06`, `ENF-P4-01` à `ENF-P4-04`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P4-01`** | **Noyaux ASM NTT `amd64` BMI2/ADX** | Implémentation dans `CPU/internal/bigfft/ntt_kernels_amd64.s` + dispatch `golang.org/x/sys/cpu` (`0` `zmm`, `0` `unsafe`, `0` `go:linkname`), avec parité bit à bit face à `ntt_*Ref`. |
| **`EF-P4-02`** | **Noyaux ASM `arm64` (`arith` + NTT)** | Implémentation de `arith_arm64.s` (9 noyaux) et `ntt_kernels_arm64.s` (`UMULH`/`ADCS`), compilés et testés en CI sur runner natif gratuit `ubuntu-24.04-arm`. |
| **`EF-P4-03`** | **Étage 2 `DirectPreadPoolEngine` (`O_DIRECT`)** | Active automatiquement un pool parallèle `pread`/`pwrite` `O_DIRECT` si `io_uring_setup` échoue (`ENOSYS`/`EPERM`/`simulate_io_uring_eperm`), sans `libaio` ni `liburing`. |
| **`EF-P4-04`** | **Télémétrie du mode I/O `SlabFile`** | Exposer `io_backend_mode` (`io_uring_direct`, `pread_pool_direct`, `buffered_fadvise`) dans `fibtitan doctor --json` et dans `SlabFile` / `tests` C++20. |
| **`EF-P4-05`** | **Compilation et SHA-256 matériel `aarch64`** | `GPU/engines/cpu/Makefile` supporte `x86_64` et `aarch64` (`ARCH_CXXFLAGS = -march=armv8.2-a`, `setarch "$$(uname -m)" -R`), et `sha256_sci61.hpp` exploite `[[gnu::target("+crypto")]]` + `HWCAP_SHA2` avec parité FIPS 180-4 exacte contre la branche scalaire (`set_force_scalar_for_test`) et `SHA-NI`. |
| **`EF-P4-06`** | **Préservation stricte `R3` et `D-08`** | Validation OOC `F(1M)` (`--leaf-limbs 64`, `off` et `sb2`) réussie sous les 3 modes I/O (`io_uring_direct`, `pread_pool_direct`, `buffered_fadvise`) avec `0 o` résiduel (`D-08`). |
| **`ENF-P4-01`** | **Zéro nouvelle dépendance / lib externe** | `0` modification de [`CPU/go.mod`](CPU/go.mod) ; `readelf -d fibtitan-cpu` exempt de `liburing`, `libaio`, `libgmp`, `libzstd`, `libcudart`, `libcufft`, `libcrypto`, `libssl` sur `x86_64` et `aarch64` (natif et cross-compilé). |
| **`ENF-P4-02`** | **Sûreté mémoire et concurrence C++20** | ASan/UBSan (`100 %` PASS), TSan (`0` data race dans `DirectPreadPoolEngine`), couverture `gcov > 90,0 %` sur `GPU/engines/common/*.hpp`. |
| **`ENF-P4-03`** | **Garde `zmm` et `-tags purego`** | `0` instruction `zmm` dans `fibcalc` (contrôle `objdump` ajouté dans `CPU/scripts/check.sh`) et `fibtitan-cpu` ; `-tags purego -race` et `GOARCH=386` restent `100 %` verts. |
| **`ENF-P4-04`** | **Couverture Go préservée** | `CPU >= 90,0 %`, `GPU > 90,0 %` (`fibc`/`oracle >= 95,0 %`), `0` nouvelle arête dans `arch_test.go`. |

### 3.4 Protocole statistique `benchstat` ABBA et critères d'acceptation

Règle stricte **« mesurer ou retirer »** (`D-PGM-06`) :

- Chaque noyau ASM `amd64` n'est conservé dans la branche principale que s'il démontre, sur `benchstat` ABBA double ordre (chauffe `1×`, `-count=8`, `p < 0,01`, machine au repos) :
  - un gain **`>= 10 %`** sur le micro-benchmark isolé du noyau, **ou** **`>= 5 %`** de temps mur sur `F(50B)` / `F(100B)` ;
  - **et** zéro régression **`> 2 %`** sur la baseline `100K` / `1M` / `10M` (`CPU/docs/audits/bench-baseline.txt`) ni sur le temps mur `F(1B)` / `F(10B)`.
  - **Découplage interne du chemin critique** : seul le Volet B (`DirectPreadPoolEngine` `O_DIRECT`, `io_backend_mode`, `aarch64`) est un prérequis fonctionnel de `J3` et `J4` ; si un noyau ASM `amd64` du Volet A est neutre sous `benchstat`, il est retiré conformément à `D-PGM-06` sans jamais retarder l'ouverture de `J3`.
- **Critères d'acceptation `J2 (P4)`** :
  1. Parité SHA-256 `16/16` (`4` indices `F(1B)`, `F(10B)`, `F(50B)`, `F(100B)` × `4` variantes : `-tags purego`, `baseline`, `BMI2/ADX`, référence `fibtitan-cuda`), exécutée en local opt-in (hors CI, `0 CU`) ; parité `arm64` ↔ `amd64` jusqu'à `F(10M)` en CI.
  2. `FuzzNTTMulSqr` (`>= 120 s`) vert sous `amd64` et cross-test `arm64` vert en CI (`cpu-arm64` + `gpu-native-arm64`).
  3. Test C++20 `simulate_io_uring_eperm` prouvant que `SlabFile` active `pread_pool_direct` (`O_DIRECT` intact, `0 o` résiduel `D-08`) sous ASan/UBSan et TSan.
  4. Mise à jour des mesures `[MESURÉ]` dans [`CPU/docs/PERFORMANCE.md`](CPU/docs/PERFORMANCE.md) et création d'une nouvelle ADR locale `CPU/docs/adr/0018-ntt-asm-amd64-arm64.md`.

---

## 4. Jalon 3 (`P3`) — Harnais Automatisé de Campagne Trans-Téra (`F(1T)..F(2,42T+)`) et Métrologie VHDX / SMART TBW

### 4.1 Architecture `fibtitan campaign` et wrapper hôte `scripts/campaign-win.ps1`

Le protocole manuel en 7 étapes de [`GPU/README.md`](GPU/README.md) est transformé en une capacité logicielle testable, déterministe et réutilisable localement (**Profil A**, `0 CU`) comme sur une VM NVMe distante **Profil B** (`P5`) :

- **Sous-commande Go `fibtitan campaign`** (ajoutée dans `GPU/internal/cli/campaign.go`, `0` nouvelle arête DAG, `0-dep` Go, testable à `> 90,0 %` avec faux runner) :
  - Drapeaux : `--profile A|B` (défaut `A`), `--steps <liste>` (ex. `250B,500B,1T,1500B,2T,2420B`), `--dry-run` (exécute `doctor` + `plan` uniquement, `0` écriture spill), `--max-tbw-gib <uint>` (défaut `2500`), `--min-nvme-gbs <float>` (défaut `3.0`), `--spill-dir`, `--checkpoint-dir`, `--out-dir`, `--sign-key`, `--include-1t-bin-e2e`, `--timeout <dur>` (par palier ; défaut = estimation `plan` × `2`, plancher `120m` : `F(500B)` a pris `25m 33,7 s` `[MESURÉ]` et les paliers `2T`+ dépasseront vraisemblablement `120m` `[PROJETÉ]`), `--leaf-limbs <n>` (relayé à `calc`, utilisé par les tests `1M`), `--json`.
  - Pré-vol obligatoire : exécute le même chemin interne que `doctor` et `plan` sur chaque palier **avant** de lancer le premier calcul, calcule l'estimation totale d'écritures TBW projetées et refuse (`ExitRuntimeIO = 4`) si `ProjectedTBWGiB > MaxTBWGiB`, si `--profile B` est demandé alors que `disk_profile != "B"`, ou si un palier viole `min(statfs(spill), statfs("/mnt/c")) >= peak_disk + 35 Gio` (`DiskSafetyMarginBytes`). `--profile A` reste accepté sur un hôte classé `B` : `classifyDiskProfile` retourne `B` dès `515 Gio` libres `[VÉRIFIÉ]` ([`probe.go`](GPU/internal/sysinfo/probe.go)), une égalité stricte refuserait donc la campagne A sur un grand disque.
  - Exécution séquentielle stricte avec enregistrement des certificats `TitanCert v1.1` (`<= 4 KiB`), contrôle post-run `0` entrée dans `--spill-dir` et `--checkpoint-dir` (`D-08`), et calcul du débit NVMe agrégé soutenu effectif en remontant dans l'événement `RESULT` JSONL v4 → `fibtitan calc --json` les compteurs atomiques `SlabDiskTracker::total_read_bytes()` et `SlabDiskTracker::total_write_bytes()` déjà présents dans [`slab_file.hpp`](GPU/engines/common/slab_file.hpp) `[VÉRIFIÉ]` (aucun fichier de `GPU/` ne doit mentionner le mot `colab`, interdit par `ZeroCULocalPaths` dans [`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go)).
  - Étape opt-in `--include-1t-bin-e2e` : calcule `F(1T)` avec `-o <spill_dir>/fib_1T.fibc --merkle-chunk 16M`, vérifie `VERIFIED_END_TO_END` + `merkle_verified: true`, puis supprime immédiatement `.fibc` (`D-08`).
- **Wrapper hôte Windows PowerShell 5.1 `scripts/campaign-win.ps1`** (ASCII 7 bits pur, `Set-StrictMode -Version Latest`, zéro `&&`/`||`, `0 CU`) :
  - Contrôle `fsutil sparse queryflag <chemin-ext4.vhdx>` (refus *fail-closed* si non épars).
  - Relève `VHDX_Phys_avant`, échantillonne périodiquement `VHDX_Phys_pic` (toutes les `5 s` en tâche de fond), attend `t + 5 s` après la sortie WSL2 puis relève `VHDX_Phys_apres` et calcule `reclaim_ratio = (pic - apres) / (pic - avant)`.
  - Relève le compteur SMART NVMe `Data Units Written` via `smartctl -j -A` (smartmontools, outil hôte facultatif, aucune bibliothèque liée ; `1` unité = `512 000` octets), avec repli `smart_available: false` si l'outil est absent ou les privilèges insuffisants. `Get-StorageReliabilityCounter` ne convient pas : la classe `MSFT_StorageReliabilityCounter` n'expose aucun compteur d'écritures hôte `[VÉRIFIÉ]` (schéma CIM de la station, `2026-12-28`). La garde TBW repose d'abord sur `SlabDiskTracker`.
  - Invoque `wsl.exe -e <abs_fibtitan> campaign ...` sans shell et fusionne la métrologie hôte dans le rapport final `campaign_report.json` + tableau Markdown `[MESURÉ]` prêt à copier dans `SAD` et [`GPU/README.md`](GPU/README.md).

### 4.2 Séquence Profil A (`C:` `~412 Gio`) et gabarit Profil B (`>= 1 To`)

| Profil | Paliers par défaut | Compact / `p` / `primes` | Pic disque `[PROJETÉ]` | Pré-requis et coupe-circuit spécifique |
|---|---|---|---|---|
| **Profil A** (`C:` local, `0 CU`) | `250B` → `500B` → `1T` → `1500B` → `2T` → `2420B` | `off` (`250B..2T`), `sb2` + `p=34` + `primes=32` (`2420B`) | `45` / `80,82 [MESURÉ]` / `161,6` / `262,7` / `350,2` / `342,3 Gio` | `min(statfs(spill), statfs("/mnt/c")) >= peak + 35 Gio`, débit `500B >= 3,0 Go/s`, restitution VHDX `>= 90 %` à `1T` |
| **Profil B** (NVMe dédié `>= 1 To`) | `3210B` → `4T` (`sb2`) → `4390B` | `off` (`3210B`, `4390B`), `sb2` (`4T`) | `605,3` / `592,7` / `827,9 Gio` | `disk_profile == "B"` (`>= 515 Gio` libres) **et** garde par palier `peak + 35 Gio` (soit `~863 Gio` libres pour `4390B`), montage `ext4`/`xfs` avec `discard`, budget `--max-tbw-gib` relevé explicitement |

### 4.3 Exigences fonctionnelles et coupe-circuits (`EF-P3-01` à `EF-P3-06`, `SEC-P3-01` à `SEC-P3-04`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P3-01`** | **Mode `--dry-run` universel (`0 o` écrit)** | Affiche pour chaque palier : `ExactBitlen`, régime, `ToomChain`, `peak_ram_bytes`, `peak_disk_bytes`, `estimated_tbw_gib`, faisabilité et motif d'arrêt éventuel. |
| **`EF-P3-02`** | **Escalade séquentielle conditionnelle** | Un palier `N_{k+1}` n'est jamais lancé si le palier `N_k` échoue, diverge (`exit 3`), laisse un résidu `> 0 o`, ou échoue à la porte de débit/restitution. |
| **`EF-P3-03`** | **Télémétrie disque exacte dans `fibtitan calc`** | Ajouter `total_read_bytes`, `total_write_bytes`, `sustained_io_gbs` et `io_backend_mode` dans la sortie JSON de `fibtitan calc` (rétrocompatible avec `Cockpit/` et `Colab/`). |
| **`EF-P3-04`** | **Signature Ed25519 des jalons** | Propagation optionnelle de `--sign-key` à chaque palier pour signer les `TitanCert v1.1` archivés dans `--out-dir` (`<= 4 KiB` chacun). |
| **`EF-P3-05`** | **Génération de rapport Markdown `[MESURÉ]`** | Produit `campaign_report.json` (tous `uint64` sérialisés en chaînes dans le schéma rapport ou vérifiés compatibles) et `campaign_report.md` prêts à intégrer dans le `SAD` et [`GPU/README.md`](GPU/README.md). |
| **`EF-P3-06`** | **Compatibilité distante (`P5`)** | `fibtitan campaign --profile B --json` fonctionne sans aucune dépendance à Windows ni `powershell` (directement invoqué par `Colab/` en mode `--provider ssh`). |
| **`SEC-P3-01`** | **Garde TBW *fail-closed*** | Arrêt immédiat (`ExitRuntimeIO = 4`) avant le tir si l'écriture cumulée projetée ou mesurée (`SlabDiskTracker`, ou SMART `Data Units Written` si `smart_available`) dépasse `--max-tbw-gib`. |
| **`SEC-P3-02`** | **Garde débit `500B` et restitution VHDX** | Si `sustained_io_gbs < --min-nvme-gbs` (`3,0 Go/s`) sur `500B`, ou si `reclaim_ratio < 0,90` à `t + 5 s` après `1T`, `campaign` stoppe l'escalade vers `1,5T+` (`ExitRuntimeIO = 4`). |
| **`SEC-P3-03`** | **Contrôle strict `D-08` inter-paliers** | Après chaque palier, vérifier que `--spill-dir` et `--checkpoint-dir` sont vides (`0 o` résiduel) ; sinon arrêt immédiat `ExitRuntimeIO = 4` sans écraser les preuves. |
| **`SEC-P3-04`** | **Garde `FAT32` / `Drive` / `/mnt/c` & `0 CU`** | Réutilise `IsUnsafeSpillPath` + `min(statfs(spill), statfs("/mnt/c"))` ; `0 CU` et `0 USD` garantis en tests unitaires (aucun tir `>= 250B` dans la CI). |

### 4.4 Schéma JSON de rapport de campagne et critères d'acceptation

```json
{
  "schema_version": "fibtitan-campaign-v1",
  "profile": "A",
  "dry_run": false,
  "started_at": "2026-12-28T00:00:00Z",
  "local_cu_cost": 0,
  "host_telemetry": {
    "sparse_vhdx_ok": true,
    "vhdx_phys_before_bytes": "0",
    "vhdx_phys_peak_bytes": "0",
    "vhdx_phys_after_bytes": "0",
    "vhdx_reclaim_ratio": 0.96,
    "smart_available": true,
    "smart_written_before_gib": 0.0,
    "smart_written_after_gib": 0.0,
    "max_tbw_gib": 2500.0
  },
  "steps": [
    {
      "n": "1000000000000",
      "regime": "R3",
      "compact": "off",
      "io_backend_mode": "io_uring_direct",
      "status": "PASS",
      "elapsed_ms": "0",
      "peak_ram_bytes": "0",
      "peak_disk_bytes": "0",
      "total_write_bytes": "0",
      "sustained_io_gbs": 3.85,
      "residual_bytes": "0",
      "cert_sha256": "...",
      "verified": true
    }
  ],
  "overall_status": "PASS"
}
```

- **Critères d'acceptation `J3 (P3)`** :
  1. Tests unitaires Go (`GPU/internal/cli/campaign_test.go`) avec exécuteur factice couvrant chaque coupe-circuit (`TBW`, `débit < 3 Go/s`, `résidu D-08 > 0`, `reclaim_ratio < 0,90`, `--dry-run`) et maintenant `GPU > 90,0 %`.
  2. Validation déterministe réelle `fibtitan campaign --profile A --steps 1M --leaf-limbs 64 --json` (`0 o` résiduel, `overall_status: "PASS"`) intégrée aux tests locaux.
  3. Validation PS 5.1 (`PowerShell51Rules` + `InvariantCulture`) sur `scripts/campaign-win.ps1`, vérifiée automatiquement par `scripts/verify_docs.go` (`EF-P1-04`).
  4. **Exécution opt-in station locale** : lorsque le mainteneur déclenche `scripts/campaign-win.ps1` sur la station RTX 5080 Profil A, les mesures réelles `F(250B)..F(2,42T)` et `VHDX_Phys_apres` sont consignées en `[MESURÉ]`, clôturant **`ISS-01`** et **`ASM-05`** dans le `SAD` (les tests CI restent strictement `<= F(1M)` / `--dry-run` à `0 CU`).

---

## 5. Jalon 4 (`P5`) — Transport SSH Générique (`Colab/`) pour VMs GPU NVMe sans Plafond `50 min` ni `2T`

### 5.1 Architecture `SSHClient` sur l'interface `colabcli.Client`

L'interface [`colabcli.Client`](Colab/internal/colabcli/client.go) isole déjà totalement l'orchestrateur de `google-colab-cli`. `P5` introduit un second adaptateur **`SSHClient`** (`Colab/internal/colabcli/ssh_client.go`, **`0` dépendance tierce Go**, `0` modification du DAG `9/10/5`) activé via `--provider ssh` (défaut conservé : `--provider colab`) :

- **Résolution zéro-shell (`SEC-EXEC-01`)** : résolution absolue du binaire `ssh` (via `FIBCOLAB_SSH_BIN` ou sondes `/usr/bin/ssh`, `C:\Windows\System32\OpenSSH\ssh.exe`), invoqué par `exec.CommandContext` sans shell, conformément à `checkNoShellInjection` dans [`Colab/internal/invariants_test.go`](Colab/internal/invariants_test.go) (qui interdit par AST tout shell, `os.StartProcess`, `syscall.Exec`, `exec.Cmd{}` littéral et `*.Path = ...` `[VÉRIFIÉ]`). Les gardes `checkZeroCUGateScript` et `checkOptInSmokeGuard` de [`Colab/internal/invariants_test.go`](Colab/internal/invariants_test.go) sont étendues en miroir à `--yes-spend-usd`, `FIBCOLAB_LIVE_SSH=1` et `Colab/scripts/ssh_smoke_optin.sh`.
- **Flags SSH durcis obligatoires** (non surchargeables par l'utilisateur) :
  `-F none` (ignore `~/.ssh/config`, donc tout `ProxyCommand`/`LocalCommand` hérité), `-T`, `-o BatchMode=yes`, `-o StrictHostKeyChecking=yes`, `-o IdentitiesOnly=yes`, `-o ConnectTimeout=15`, `-o ServerAliveInterval=30`, `-o ServerAliveCountMax=3`, `-o LogLevel=ERROR`, `-o ClearAllForwardings=yes`, `-o PermitLocalCommand=no`, `-o UserKnownHostsFile=<--ssh-known-hosts>` si fourni ; destination toujours précédée de `--`.
- **Anti-injection, validation par champ** : `--ssh-host` = `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$` ou littéral IP accepté par `net.ParseIP` ; `--ssh-user` = `^[a-z_][a-z0-9_-]{0,31}$` ; `--ssh-port` = entier `1..65535` ; `--ssh-key` = chemin absolu vers un fichier régulier existant (mode `0600` sous POSIX, ACL restreinte au propriétaire sous Windows, comme l'exige OpenSSH). Refus d'un préfixe `-`, d'espaces et de caractères de contrôle sur tous les champs.
- **Adaptation de [`remote_agent.py`](Colab/internal/colabcli/embedded/remote_agent.py)** (Python 3.10+ stdlib, validé `py_compile`) :
  1. Transfert binaire `Upload`/`Download` borné (`--max-pull-bytes`) via une amorce constante `/usr/bin/python3 -I -c <amorce>` lisant sur `stdin` des trames préfixées par leur longueur (source de l'agent puis charge utile, sans dépendre de `scp`/`sftp` ni de `contents.py` : `sshd` passe toujours la commande au shell de connexion, ce qui impose une chaîne distante constante sans interpolation de saisie, et `python3 -I -` consommerait tout `stdin` avant d'exécuter).
  2. Généralisation de `op_probe` et `op_purge` au `--remote-work-dir` : aujourd'hui [`remote_agent.py`](Colab/internal/colabcli/embedded/remote_agent.py) sonde uniquement `/tmp` et `op_purge` ignore tout chemin hors `("/tmp/fibcolab-", "/dev/shm/fibcolab-")` `[VÉRIFIÉ]`, ce qui violerait `D-08` sous `/var/tmp/fibcolab/<run-id>` ou `/mnt/nvme0/fibcolab/<run-id>`. `op_probe(spec)` sonde désormais `work_dir` (`statvfs`, type FS, `probe_punch_hole(work_dir)`) et `op_purge(spec)` autorise la purge de `<os.path.realpath(work_dir)>/<run_id>` (`run_id` validé `^fibcolab-[a-z0-9-]+$`, refus de `/`, `/home` et de tout lien symbolique) en sus de `/dev/shm/fibcolab-<run_id>`.
- **Adaptation sémantique de `colabcli.Client`** : `NewSession` ne provisionne aucune VM cloud propriétaire (il valide la joignabilité SSH, l'absence de montage `fuse.drivefs` / `vfat` sur `--remote-work-dir`, et crée un bail `leases.json` de type `provider="ssh"`), `StopSession` purge `/dev/shm/fibcolab-<id>` et `<remote-work-dir>/<id>` sans tenter d'arrêter une VM louée par un fournisseur tiers (notification explicite de l'opérateur pour résilier la VM chez RunPod/Lambda/GCP/AWS).

### 5.2 Flux d'exécution distante et reprise `> 50 min`

```mermaid
sequenceDiagram
    participant OP as "Operateur / FibCockpit"
    participant FC as "fibcolab --provider ssh"
    participant BD as "internal/budget (USD/h)"
    participant VM as "VM GPU Linux NVMe (SSH)"

    OP->>FC: "run/cross-verify/campaign --ssh-host H --hourly-rate-usd R --max-usd M --yes-spend-usd"
    FC->>BD: "CheckBudgetUSD(R, timeout<=12h, overhead=45s, M)"
    BD-->>FC: "OK (sinon ExitUsage=2, 0 USD)"
    FC->>VM: "ssh -F none (StrictHostKeyChecking=yes) python3 -I -c amorce (probe + df + io_backend)"
    VM-->>FC: "Probe JSON (NVMe ext4, GPU, io_uring ou pread_pool_direct)"
    FC->>VM: "Upload linux/amd64 binaries + engines.tar.gz (cache sha16)"
    FC->>VM: "Create /dev/shm/fibcolab-{run}/ed25519.seed (0600 direct)"
    FC->>VM: "Exec fibtitan (--timeout<=12h --checkpoint-policy auto) / campaign --profile B"
    VM-->>FC: "Stream [worker] stderr + TitanCert v1.1 (<=4 KiB)"
    FC->>VM: "Shred /dev/shm + purge spill (D-08) + preserve ckpt si erreur"
    FC->>OP: "Re-verification locale Ed25519 + CompareCerts + rapport JSON (USD estimes)"
```

### 5.3 Exigences fonctionnelles et sécurité FinOps USD/h (`EF-P5-01` à `EF-P5-06`, `SEC-P5-01` à `SEC-P5-04`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P5-01`** | **Sélection explicite `--provider colab\|ssh`** | Défaut `colab` (rétrocompatibilité `100 %` CLI). Nouveaux drapeaux SSH : `--ssh-host`, `--ssh-port` (défaut `22`), `--ssh-user`, `--ssh-key`, `--ssh-known-hosts`, `--remote-work-dir` (racine, défaut `/var/tmp/fibcolab` ; répertoire de run `<racine>/<run-id>` ; `/tmp` écarté car souvent `tmpfs`), `--hourly-rate-usd`, `--max-usd` (défaut `5.00`), `--yes-spend-usd`. |
| **`EF-P5-02`** | **Sonde distante et détection I/O (`P4`)** | Exécute `fibtitan doctor --spill-dir <remote_work_dir> --json` + `remote_agent.py` ; vérifie `io_backend_mode` (`io_uring_direct` ou `pread_pool_direct` livré par `P4`) et émet un avertissement explicite si seul `buffered_fadvise` est disponible. |
| **`EF-P5-03`** | **Levée du plafond `50 min` → `12h` / `24h` (`--provider ssh`)** | Le plafond proxy `50m` (`SEC-COL-05`) demeure intangible sur `--provider colab`, tandis que `--provider ssh` autorise `--timeout` jusqu'à `12h` par calcul ou palier (et `--campaign-timeout` jusqu'à `24h` pour une campagne multi-paliers `3210B..4390B`) avec `--checkpoint-policy auto` et reprise `--resume` sur `<remote_work_dir>/<run-id>/ckpt`. |
| **`EF-P5-04`** | **Orchestration distante de `fibtitan campaign --profile B`** | Nouvelle sous-commande `fibcolab campaign --provider ssh --profile B ...` pilotant le binaire `fibtitan` livré en `P3`, rapatriant `campaign_report.json` + certificats `TitanCert v1.1` signés Ed25519 (`0` `.fibc` WAN par défaut) et préparant la clôture empirique de **`ISS-02`**. |
| **`EF-P5-05`** | **Détection automatique `x86_64` / `aarch64`** | `internal/bundle` cross-compile `linux/amd64` ou `linux/arm64` selon `uname -m` retourné par la sonde SSH (bénéficie directement du portage `P4`). |
| **`EF-P5-06`** | **Extension `leases.json` et `report`** | Ajout des champs `provider`, `estimated_max_usd`, `hourly_rate_usd` (et `uint64` toujours en `json:",string"`) sans casser la lecture des baux `leases.json` v1 existants. |
| **`SEC-P5-01`** | **Garde FinOps `USD/h` *fail-closed*** | Miroir exact de `SEC-COL-01` : refus `ExitUsage = 2` avant toute connexion SSH si `--yes-spend-usd` manque, si `--hourly-rate-usd` est absent / `<= 0` / `NaN` / `Inf`, si `--max-usd` hors `(0, 100.0]`, ou si `EstimatedMaxUSD = hourly_rate_usd * (effective_timeout_h + 45s/3600) > max_usd` (`effective_timeout_h = min(Σ step_timeout_h, campaign_timeout_h)` pour `campaign`). |
| **`SEC-P5-02`** | **SSH durci anti-MITM et anti-injection** | `StrictHostKeyChecking=yes` non désactivable (ou fichier `--ssh-known-hosts` explicite), `-F none`, `BatchMode=yes`, `IdentitiesOnly=yes`, rejet strict des options commençant par `-` dans `--ssh-host`/`--ssh-user`/`--remote-work-dir`. |
| **`SEC-P5-03`** | **Confinement `--remote-work-dir` et purge `D-08`** | Rejet *fail-closed* de `vfat`, `msdos`, `fat32`, `fuse.drivefs`, `/mnt/g` et `/content/drive` ; création de `ed25519.seed` directement en `0600` dans `/dev/shm` + `shred`/`unlink` garanti dans `defer` et `SIGINT`/`SIGTERM`. |
| **`SEC-P5-04`** | **Discipline `0 USD` en tests/CI** | Aucun test automatisé ni job CI n'ouvre de socket SSH réseau ; l'invariant `ZeroCUAutomatedGates` est étendu pour interdire `FIBCOLAB_LIVE_SSH=1` hors script opt-in. |

### 5.4 Validation CI `0 USD`, fumée opt-in et critères d'acceptation

- **Tests unitaires et mock SSH (`0 USD`)** : couverture `Colab > 90,0 %` global, `internal/budget >= 95,0 %` (tous cas limites `CheckBudgetUSD`), `internal/remoteprobe >= 95,0 %`, plus un faux binaire `ssh` en `t.TempDir()` vérifiant l'ordre exact des options `-o ...`, le rejet d'injection `-oProxyCommand=...` dans `--ssh-host`, le transfert `Upload`/`Download` et la purge `D-08`.
- **Script opt-in `Colab/scripts/ssh_smoke_optin.sh`** : refus immédiat sans `FIBCOLAB_LIVE_SSH=1` ; teste `cross-verify 1M --provider ssh` avec plafond `--max-usd 0.50`.
- **Critères d'acceptation `J4 (P5)`** :
  1. `Colab/scripts/check.sh` et `Colab/scripts/check.ps1` verts (`0 CU`, `0 USD`, `0 go.sum`, `0 unsafe`, DAG `9/10/5` inchangé).
  2. Validation E2E locale `0 USD` sous `FakeClient` pour `--provider ssh` couvrant `run`, `cross-verify` (`MATCH`) et `campaign --profile B --dry-run`.
  3. Documentation mise à jour dans [`Colab/README.md`](Colab/README.md) (notice de résiliation fournisseur pour les VMs externes, prêt à clôturer `ISS-02` lors du premier tir NVMe `>= 1 To` opt-in).

---

## 6. Jalon 5 (`P2`) — `FibCockpit v1.3` : Progression SSE Universelle, Reprise OOC, Inspecteur Merkle, SSH et `CTRL_CLOSE_EVENT`

### 6.1 Protocole universel de progression `stderr` vers SSE

Aujourd'hui, [`isStreamingProgressTarget`](Cockpit/web/src/lib/validators.ts) ne retourne `true` que pour `gpu:cpu` et `gpu:cuda` car seuls les workers natifs `fibtitan` émettent `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` ([`ParseWorkerProgressLine`](Cockpit/internal/adapters/gpu.go)).

`P2` généralise **ce format unique** sans casser la compatibilité `stdout`/`--json`/`-machine` (`D-PGM-11`) :

| Moteur | Flag / Activation | Phases `phase=<p>` émises sur `stderr` | Granularité et garde perf |
|---|---|---|---|
| **`CPU/` (`fibcalc`)** | Nouveau flag opt-in **`-progress-stderr`** (compatible `-machine -q`) | `doubling` (`step=<i>/<t>`, `t` = nombre d'étapes de doublement, comme les workers natifs : `progress_cb("doubling", step, total_steps, ms)` dans `takahashi_titan.hpp` `[VÉRIFIÉ]`), `cert` | Uniquement si `N >= 1_000_000` et throttle `>= 200 ms` (`0` surcoût hors flag) ; les sous-phases intra-produit (`ntt_prime1..3`, `garner`) n'ont pas de `step/total` stable et sont exclues |
| **`GPU/` (`fibtitan inproc`)** | Actif automatiquement si `!quiet` et `N >= 1_000_000` (`R1`) | `inproc_doubling`, `inproc_cert` | Throttle `>= 200 ms`, `stdout --json` inchangé |
| **`GPU/` (`fibtitan cpu/cuda`)** | Existant (inchangé) | Phases workers natives | Throttle `>= 200 ms` côté `Cockpit` |
| **`Colab/` (`fibcolab`)** | Actif automatiquement si `!quiet` (ou `--progress-stderr`) | `bundle`, `provision`, `remote_build`, `remote_cpu`, `remote_gpu`, `verify`, `teardown` + relais direct des lignes `[worker]` distantes | Aucune pollution de `stdout --json` |

### 6.2 Checkpoints OOC, inspecteur Merkle SVG, pilotage SSH et arrêt Windows

1. **Gestion et reprise des checkpoints OOC (`#gpu`)** : réutilise [`checkpointsRoot`](Cockpit/internal/artifacts/artifacts.go) (`os.OpenRoot`) déjà présent. Liste les dossiers valides contenant `checkpoint.json` (`fibtitan-ckpt-v1`), permet de relancer `fibtitan calc --resume` par identifiant confiné (`0` chemin brut HTTP), ou de supprimer manuellement un checkpoint conservé (`--keep-checkpoints`).
2. **Inspecteur visuel de preuve d'inclusion Merkle RFC 6962 (`#verify`)** : enrichit [`GPU/internal/cli/verify.go`](GPU/internal/cli/verify.go) pour inclure l'objet JSON structuré `merkle_proof` (`chunk_index`, `total_chunks`, `chunk_bytes`, `leaf_sha256`, `root_sha256`, `siblings: [{hash, side: "left"|"right"}]`, `verified`) lorsque `--verify-merkle-chunk <idx>` est passé avec `--json`. Côté Web, nouveau composant SVG pur accessible `Cockpit/web/src/components/MerkleProofTree.tsx` (`role="img"` + `<title>`, `0` prop JSX `style={...}`, palette **Black Dark Orange Brûlé** `dark` + `high-contrast`).
3. **Pilotage SSH (`P5`) et modale budgétaire unifiée (`#colab`, `#studio`)** : sélecteur `Colab (CU)` vs `SSH VM (USD/h)` exposant `--ssh-host`, `--ssh-port`, `--ssh-user`, `--ssh-key`, `--hourly-rate-usd`, `--max-usd` (avec `validateSSHBudget` dans [`Cockpit/web/src/lib/validators.ts`](Cockpit/web/src/lib/validators.ts)). `ColabConfirmModal` (`<dialog>` natif, `closedby="closerequest"`, `autofocus` sur `Annuler`) affiche clairement la devise (`CU` vs `USD`) et le pire cas calculé avant toute soumission.
4. **Arrêt Windows `CTRL_CLOSE_EVENT` (`ISS-04b`)** : aucun nouvel appel Win32. `os/signal` convertit `CTRL_CLOSE_EVENT` en `syscall.SIGTERM`, déjà capté par `signal.NotifyContext` dans [`Cockpit/cmd/cockpit/main.go`](Cockpit/cmd/cockpit/main.go), et [`Cockpit/internal/adapters/proc_windows.go`](Cockpit/internal/adapters/proc_windows.go) isole déjà les sous-processus avec `CREATE_NEW_PROCESS_GROUP` et `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` `[VÉRIFIÉ]`. En revanche, `main.go` (lignes `179–188`) attend aujourd'hui séquentiellement `sched.Shutdown` (`ColabGracePeriod + 10 s = 45 s`) **avant** d'invoquer `httpSrv.Shutdown`, ce qui maintient les flux SSE ouverts et dépasse la fenêtre Windows `CTRL_CLOSE_EVENT` (~`5 s`) `[VÉRIFIÉ]`. `P2` réordonne `<-ctx.Done()` pour : (a) fermer immédiatement `SSEHub` (`t < 50 ms`), (b) lancer **en parallèle** `httpSrv.Shutdown` et la signalisation immédiate de tous les jobs actifs (`TerminateJobObject`, EOF `stdin` `wsl_supervisor.py`, `CTRL_BREAK_EVENT` `fibcolab`) avec persistance synchrone de l'état `CANCELED` dans `jobs.jsonl` en `< 500 ms`, puis (c) attendre la fin de grâce dans le budget restant (la purge lente de `/var/tmp/fibcockpit/` étant reprise au redémarrage). Selon la documentation Win32 `HandlerRoutine`, `CTRL_LOGOFF_EVENT` et `CTRL_SHUTDOWN_EVENT` ne sont remis qu'aux services : seul `CTRL_CLOSE_EVENT` est visé. La liste blanche AST `allowedProcs` de [`Cockpit/internal/invariants_test.go`](Cockpit/internal/invariants_test.go) reste `{procSetInformationJobObject}` `[VÉRIFIÉ]`, sans nouvelle surface `unsafe`.

### 6.3 Exigences fonctionnelles et sécurité (`EF-P2-01` à `EF-P2-07`, `SEC-P2-01` à `SEC-P2-04`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P2-01`** | **Progression `stderr` universelle** | Les 4 cibles (`cpu:fibcalc`, `gpu:inproc`, `gpu:cpu`/`gpu:cuda`, `colab:*`/`ssh:*`) émettent `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` et pilotent `<progress>` déterminé en SSE. |
| **`EF-P2-02`** | **Throttling SSE `>= 200 ms`** | L'adaptateur/hub SSE agrège les rafales de progression à `<= 5 Hz` tout en délivrant immédiatement l'événement final `step == total`. |
| **`EF-P2-03`** | **Liste, reprise et purge de checkpoints** | `#gpu` liste les checkpoints `fibtitan-ckpt-v1` (Windows `os.Root` et WSL2 `/var/tmp/fibcockpit/checkpoints/`), lance `--resume` par ID et permet la suppression manuelle `D-08`. |
| **`EF-P2-04`** | **Preuve JSON `merkle_proof` (`GPU/`)** | `fibtitan verify <path> --verify-merkle-chunk <idx> --json` inclut la branche d'inclusion complète `O(log C)` avec `side` (`left`/`right`) et `verified`. |
| **`EF-P2-05`** | **Composant `MerkleProofTree.tsx` (`#verify`)** | Saisie de `chunk_idx`, validation d'un `.fibc` confiné, visualisation SVG de la branche jusqu'à `merkle_root_sha256` et statut `VERIFIED_END_TO_END` / rejet `ExitVerifyFail`. |
| **`EF-P2-06`** | **Pilotage `--provider ssh` dans `#colab` / `#studio`** | Support complet du backend `P5` (`USD/h`, `timeout <= 12h`, badge devise `USD` vs `CU`), double barrière backend (`confirm_spend: true`) + `<dialog>` native. |
| **`EF-P2-07`** | **Fermeture console Windows `CTRL_CLOSE_EVENT`** | Le `SIGTERM` issu de `CTRL_CLOSE_EVENT` (`os/signal`) déclenche le même arrêt coopératif que `Ctrl+C` ; un test Windows mesure l'arrêt de la file et du `Job Object` en `< 3 s` (marge sous le délai OS ~`5 s`). |
| **`SEC-P2-01`** | **Zéro chemin brut HTTP** | `resume_checkpoint_id` et `DELETE /api/v1/checkpoints/{id}` valident `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$` et restent confinés sous `os.OpenRoot` / `/var/tmp/fibcockpit/checkpoints/`. |
| **`SEC-P2-02`** | **Double barrière `0 CU / 0 USD` étendue à SSH** | Backend rejette (`400 Bad Request`) tout job `ssh` sans `confirm_spend: true`, `hourly_rate_usd > 0` ou `max_usd` dans `(0, 100.0]`. |
| **`SEC-P2-03`** | **Zéro régression CSP / XSS / `style={...}`** | `MerkleProofTree.tsx` sans `style={...}` ni `innerHTML`, `0` `EventSource`, `0` requête externe Playwright, `X-Cockpit-Token` + `CrossOriginProtection` sur les nouvelles routes. |
| **`SEC-P2-04`** | **Confinement `unsafe` Windows inchangé** | Seul `proc_windows.go` contient `unsafe` dans `Cockpit/` ; `allowedProcs` reste `{procSetInformationJobObject}` (aucun ajout en `J5`), toujours testé négativement. |

### 6.4 Évolution API REST (`20 → 22` routes) et critères d'acceptation

Ajouts sur [`Cockpit/internal/api/server.go`](Cockpit/internal/api/server.go) (`X-Cockpit-Token` requis + `CrossOriginProtection` sur `DELETE`) :

1. `GET /api/v1/checkpoints` → retourne la liste des checkpoints `fibtitan-ckpt-v1` confinés (`id`, `n`, `m`, `bitlen`, `size_bytes` en `json:",string"`, `created_at`, `location: "windows"|"wsl2"`, `signed_ed25519`).
2. `DELETE /api/v1/checkpoints/{id}` → supprime définitivement le checkpoint via `checkpointsRoot.RemoveAll(id)` ou `wsl_supervisor.py --cleanup-dir` (`204 No Content`).
3. Extensions rétrocompatibles : `POST /api/v1/jobs` accepte `keep_checkpoints`, `resume_checkpoint_id`, `provider`, `ssh_*`, `hourly_rate_usd`, `max_usd`, `confirm_spend` ; sur `POST /api/v1/verify` (qui accepte et relaie **déjà** `verify_merkle_chunk` vers `--verify-merkle-chunk` dans [`Cockpit/internal/adapters/verify.go`](Cockpit/internal/adapters/verify.go) `[VÉRIFIÉ]`), `rawFibTitanVerify` et `VerifyResponseDTO` sont étendus pour décoder et exposer `merkle_proof`.

- **Critères d'acceptation `J5 (P2)`** :
  1. Toutes les portes Go + Web (`Cockpit/scripts/check.ps1` et `Cockpit/scripts/check.sh`) vertes à `0 CU / 0 USD` (Go `> 90,0 %`, `domain`/`artifacts`/`scheduler >= 95,0 %`, Vitest `> 90,0 %`, `0` style JSX).
  2. Playwright E2E étendu (`6 → 9+` tests) : progression SSE déterminée sur `cpu:fibcalc` et `gpu:inproc`, reprise/suppression d'un checkpoint factice, inspection SVG `MerkleProofTree` sur `GPU/contracts/fib_94.fibc`, rejet `400` SSH sans `confirm_spend` + modale `USD`, `0` requête externe, `0` erreur console.
  3. Mise à jour de [`Cockpit/README.md`](Cockpit/README.md) (`FibCockpit v1.3`) et clôture de `ISS-04a` et `ISS-04b` dans le `SAD`.

---

## 7. Jalon 6 (`P7`) — Généralisation Certifiée aux Nombres de Lucas $L(N)$, Trames `LUCC` v1 et `TitanCert v1.2`

### 7.1 Contrat mathématique et format binaire canonique `LUCC` v1

Les moteurs de Takahashi manipulent le couple $(F(k), F(k+1))$ jusqu'à l'avant-dernière étape seulement ([`GPU/docs/adr/0001-architecture-fibtitan.md`](GPU/docs/adr/0001-architecture-fibtitan.md)). L'étape finale `lucas_final_one_product_huge` ([`GPU/engines/common/takahashi_titan.hpp`](GPU/engines/common/takahashi_titan.hpp)) forme $L(k) = 2F(k+1) - F(k)$ en $O(L)$, puis **un seul** produit pleine taille donne $F(N)$, avec $k = \lfloor N/2 \rfloor$ ; $F(N+1)$ n'est jamais formé `[VÉRIFIÉ]` (chemin in-core). La formule $L(N) = 2F(N+1) - F(N)$ coûterait donc un produit de plus. On utilise plutôt les identités de duplication sur la même paire :

$$L(2k) = L(k)^2 - 2(-1)^k, \qquad L(2k+1) = L(k)\,L(k+1) - (-1)^k, \qquad L(k+1) = 2F(k) + F(k+1)$$

$$L(0) = 2, \quad L(1) = 1, \quad L(N)^2 - 5F(N)^2 = 4(-1)^N$$

- **État vérifié des 5 chemins d'étape finale dans le dépôt** `[VÉRIFIÉ]` :
  1. **`GPU/` in-core (`R2` / `100%_RAM`)** — `lucas_final_one_product_huge` ([`takahashi_titan.hpp`](GPU/engines/common/takahashi_titan.hpp)) : détient $(F(k), F(k+1))$ en `HugeU64Vec` ; pour `lucas`, `1` élévation au carré NTT (`is_square = true`, une seule NTT directe au lieu de deux pour $N$ pair) ou `1` produit $L(k)L(k+1)$ pour $N$ impair, après libération préalable des buffers inutilisés.
  2. **`GPU/` OOC `R3` (`SlabBigInt`)** — `compute_target_ooc_pre_challenge` ([`takahashi_titan.hpp`](GPU/engines/common/takahashi_titan.hpp)) : utilise déjà exactement la même structure à `1` produit OOC `ooc_mul_slab(..., &lucas_sink)` en streaming LSW→MSW (`FinalStreamSink` étendu de `±1` à `±2` sur `adj_carry`/`adj_borrow` pour $L(2k)$). En mode `lucas` pair, `fm` et `fm1` sont tous deux libérés avant l'élévation au carré OOC de `lk` (`is_square = true`, pic disque `<= fib`) ; en mode `pair`, le 1er produit final ($F(N)$ → trame `FIBC`) s'exécute avec `can_punch_inputs = false`, suivi du 2e produit final ($L(N)$ → trame `LUCC`) avec `can_punch_inputs = true`.
  3. **`CPU/` `fast` & `fft`** — `executeFinalDoublingStepMultiplications` ([`doubling_framework.go`](CPU/internal/fibonacci/doubling_framework.go)) : depuis `(s.FK, s.FK1)` = $(F(k), F(k+1))$, `1` carré ($N$ pair) ou `1` produit $L(k)(2F(k)+F(k+1))$ ($N$ impair, au lieu des `2` carrés de $F(2k+1)$).
  4. **`CPU/` `matrix`** — [`matrix.go`](CPU/internal/fibonacci/matrix.go) : la matrice $Q^N = \begin{pmatrix} F(N+1) & F(N) \\ F(N) & F(N-1) \end{pmatrix}$ fournit directement $L(N) = \operatorname{Tr}(Q^N) = F(N+1) + F(N-1)$ par une simple addition en $O(L)$, soit **`0` produit supplémentaire y compris en mode `pair`**.
  5. **`CPU/` `-tags gmp`** — `takahashiFinalStep` ([`calculator_gmp.go`](CPU/internal/fibonacci/calculator_gmp.go)) : détient $(a, c) = (F(k), F(k-1))$, d'où $L(k) = a + 2c$ et $L(k+1) = 3a + c$ (`1` carré GMP pour $N=2k$, `1` produit GMP pour $N=2k+1$), maintenant la parité `-algo all` dans le job CI `cpu-gmp`.
- **Coût global** : `--sequence lucas` a un coût de produit final inférieur ou égal à `fib` sur les 5 moteurs ; `--sequence pair` ajoute **un produit pleine taille** (sauf sur `matrix`) et double la sortie binaire, donc le pic disque `R3` `[PROJETÉ]`, intégré aux estimations `plan` et aux gardes `P3`.

**Format binaire `LUCC` v1** (`D-PGM-13`, `FIBC` v1 strictement intact) :

| Décalage (octets) | Taille | Champ | Valeur / Invariant strict |
|---|---|---|---|
| `[0:4]` | `4` | `Magic` | `"LUCC"` (`0x4C 0x55 0x43 0x43`, ASCII) |
| `[4:8]` | `4` | `Version` | `uint32 = 1` (*little-endian*) |
| `[8:16]` | `8` | `N` | `uint64` (*little-endian*, `0..2_500_000_000_000_000_000`) |
| `[16:24]` | `8` | `Bitlen` | `uint64` (*little-endian*, **`1 <= Bitlen <= 2^61`**, jamais `0` car $L(N) \ge 1$) |
| `[24:24+8L]` | `8L` | `Limbs` | `L = ceil(Bitlen / 64)` limbes `uint64` *little-endian* normalisés (limbe de tête non nul) |

- **Mode `pair`** : flux séquentiel bi-trames composé d'une trame `FIBC` v1 pour $F(N)$ suivie immédiatement d'une trame `LUCC` v1 pour $L(N)$ en streaming $O(1)$ RAM.
- **Notation scientifique `sci61` Lucas** : strictement réutilisée sans `float64` (résolution exacte d'intervalles sur `bitlen(L(N))`).

### 7.2 Schéma JSON `TitanCert v1.2` et double oracle algébrique

`TitanCert v1.2` est **100 % rétrocompatible** et sans ambiguïté sémantique entre $F(N)$ et $L(N)$ (`D-PGM-14`) :

- `titancert-v1` et `titancert-v1.1` continuent d'être lus ; l'émission pour `--sequence fib` reste inchangée (`v1.1` par défaut, `v1` dans les cas prévus par `GPU/internal/fastpath/fastpath.go`).
- `titancert-v1.2` est émis uniquement lorsque `--sequence lucas` ou `--sequence pair` est demandé :
  - `CertVersionV12 = "titancert-v1.2"`, `CertDomainV12 = "FIBTITAN-CERT-V1.2"`, `LucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"`, `SigDomainV1 = "FIBTITAN-SIG-V1"`.
  - Plafond JSON strict (vérifié sur pire cas `32` premiers 63 bits, `p = 34`, Ed25519, indenté 2 espaces : `~3 320 o` en `lucas`, `4 973 o` en `pair` `[VÉRIFIÉ]`) : **`<= 4 096` octets** pour `lucas`, **`<= 6 144` octets** pour `pair`.
  - **Séparation stricte des clés JSON** (`fibc_sha256` ne porte jamais le condensat d'une trame `LUCC`) :
    - `sequence`: `"lucas" | "pair"` (rejeté sur `v1`/`v1.1`).
    - Clés Fibonacci (`bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `residues`, `merkle_root_sha256`) : obligatoires si `sequence == "pair"`, omises (`omitempty`) et interdites si `sequence == "lucas"`.
    - Clés Lucas (`lucas_bitlen`, `lucas_limbs`, `lucc_sha256`, `lucas_boundary_sha256`, `lucas_low_limbs`, `lucas_top_limbs`, `lucas_sci`, `lucas_residues`, `lucas_merkle_root_sha256`, `lucas_identity_ok`) : obligatoires pour **`sequence == "lucas"` comme pour `sequence == "pair"`** (`lucas_merkle_root_sha256` présent ssi `merkle_chunk_bytes > 0`), interdites sur `v1`/`v1.1`.
- **Double oracle indépendant** :
  1. `ExactBitlenLucas(n uint64) uint64` en arithmétique fixe 128 bits (`0 float64`) : `ExactBitlenLucas(0) = 2` ($L(0) = 2$), et pour **tout** $n \in [1, 2{,}5 \times 10^{18}]$, `ExactBitlenLucas(n) = floor(n * log2(phi)) + 1` calculé avec les **mêmes** constantes Q128 `log2PhiHi` / `log2PhiLo` déjà présentes dans [`GPU/internal/oracle/oracle.go`](GPU/internal/oracle/oracle.go) `[VÉRIFIÉ]` (par fractions continues de $\log_2 \varphi$, l'écart diophantien minimal sur $[1, 2{,}5 \times 10^{18}]$ vaut $2{,}168 \times 10^{-19}$ à $q = 1\,792\,876\,983\,842\,770\,837$, soit `> 29×` la troncature maximale Q128 $7{,}35 \times 10^{-21}$).
  2. `VerifyLucasTopLimbsBinet` en précision `832` bits (`math/big.Float`), sans `float64` (cas exact 1 limbe pour $n \le 92$, encadrement Binet $\varphi^n$ pour $n \ge 93$).
  3. **Identité de Pell/Diophante modulaire** : vérification sur les `16..32` premiers CSPRNG 63 bits ainsi que modulo `M1` et `M2` que $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ (`lucas_identity_ok == true` ; en mode `pair`, confronte directement `lucas_residues[i]` et `residues[i]` ; en mode `lucas`, confronte `lucas_residues[i]` à $F(N) \bmod p_i$ calculé en $O(\log N)$ par `FastDoublingModUint64`).

### 7.3 Exigences fonctionnelles et sécurité (`EF-P7-01` à `EF-P7-07`, `SEC-P7-01` à `SEC-P7-03`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P7-01`** | **Codec streaming `LUCC` v1 (`CPU/` + `GPU/`)** | Lecture/écriture $O(1)$ RAM, validation `Magic`, `Version == 1`, `1 <= Bitlen <= 2^61`, limbe de tête normalisé, détection de trame tronquée ou octets résiduels. |
| **`EF-P7-02`** | **Flag `--sequence <fib\|lucas\|pair>`** | Exposé sur `fibcalc` (`-sequence`), `fibtitan` (`--sequence`), `fibcolab` (`--sequence`), `fibcolab cross-verify` et `FibCockpit` (`#studio`, `#cpu`, `#gpu`, `#colab`). Défaut : `fib` (aucune rupture ascendante). |
| **`EF-P7-03`** | **Calcul $L(N)$ sur l'ensemble des moteurs** | Calcul selon les 5 chemins du §7.1 (`lucas` : `<= 1` produit final ; `pair` : `+1` produit pleine taille, ou `0` sur `matrix`) en `CPU/` (`fast`, `matrix`, `fft`, `gmp`), `GPU/` (`R0..R3` inproc/CPU/CUDA/OOC) et vérification contre oracle itératif indépendant ($L(0)=2, L(1)=1, L(k)=L(k-1)+L(k-2)$). |
| **`EF-P7-04`** | **Émission et validation `TitanCert v1.2`** | Domaines cryptographiques séparés (`FIBTITAN-CERT-V1.2`, `FIBTITAN-LUCAS-BOUNDARY-V1`), séparation stricte des clés Fibonacci vs `lucas_*`, rejet de champs `v1.2` sur `v1`/`v1.1`, signature Ed25519 opt-in. |
| **`EF-P7-05`** | **Parité croisée `CompareCerts` `v1.2`** | [`CompareCerts`](CPU/internal/oracle/compare.go) vérifie l'identité de `sequence`, `lucas_identity_ok`, `lucc_sha256`, `lucas_boundary_sha256`, `lucas_merkle_root_sha256`, `lucas_sci` et refuse de comparer deux certificats de `sequence` différentes (`exit 3`). |
| **`EF-P7-06`** | **Support UI `#verify` et `#history` (`Cockpit/`)** | Badge `Sequence` (`fib` / `lucas` / `pair`), indicateur `Pell Identity OK/FAIL`, conversion Go `uint64 -> string` dans `TitanCertificate.ToDTO()` pour affichage `BigInt` sans perte IEEE-754. |
| **`EF-P7-07`** | **Vecteurs dorés, invariants `.lucc` et interop** | 6 vecteurs `GPU/contracts/lucas_{0,1,2,10,92,93}.lucc` ($L(92) = 16\,860\,207\,025\,497\,407\,047 < 2^{64}$, premier dépassement 2 limbes à $L(93)$ `[VÉRIFIÉ]`), ajout de `.lucc` à `isBinaryPath`/`.gitignore` des 4 modules, extension de `checkGoldenVectors` ([`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go)), des boucles `contracts/` dans `GPU/scripts/check.{sh,ps1}` / [`.github/workflows/ci.yml`](.github/workflows/ci.yml) et de [`scripts/test-interop.sh`](scripts/test-interop.sh) / [`scripts/test-interop.ps1`](scripts/test-interop.ps1). |
| **`SEC-P7-01`** | **Séparation stricte des domaines de hachage** | Impossible de rejouer un `BoundarySHA256` `FIBC` comme `LucasBoundarySHA256` `LUCC` (préfixes distincts vérifiés par tests négatifs). |
| **`SEC-P7-02`** | **Immuabilité de `FIBC` v1 et `TitanCert v1/v1.1`** | `100 %` des 6 vecteurs `.fibc` existants et des certificats `v1`/`v1.1` archivés restent valides octet pour octet. |
| **`SEC-P7-03`** | **Zéro résidu `D-08` et zéro base 10** | Mêmes garanties `D-08` (`0 o` résiduel par défaut) et `NoBase10Residuals` sur les flux `LUCC` v1 et `pair`. |

### 7.4 Propagation sur les 4 modules, vecteurs dorés et critères d'acceptation

- **Impact par module** :
  - `CPU/` : `internal/fibc/lucc.go`, `internal/oracle/lucas.go`, extension `internal/fibonacci/`, `internal/config/`, `internal/cli/` (`0` arête ajoutée, `24/49`).
  - `GPU/` : `internal/fibc/lucc.go`, `internal/oracle/lucas.go`, `internal/fastpath/`, `internal/cli/`, `engines/common/takahashi_titan.hpp` (sortie `pair`/`lucas`), `engines/common/jsonl_v4.hpp` (champs optionnels rétrocompatibles), `contracts/lucas_*.lucc` (`0` arête ajoutée, `10/11/4`).
  - `Colab/` : propagation `--sequence` et validation `v1.2` dans `internal/cli/`, `internal/orchestrator/`, `internal/report/` (`0` arête ajoutée, `9/10/5`).
  - `Cockpit/` : sélecteur `sequence` dans `#studio`/`#cpu`/`#gpu`/`#colab`, inspecteur `v1.2` dans `#verify` (`0` arête ajoutée, `10/22/2`).
- **Critères d'acceptation `J6 (P7)`** :
  1. Identité SHA-256 bit à bit `fibcalc` ↔ `fibtitan` sur `lucas` et `pair` pour `0`, `1`, `2`, `10`, `92`, `93`, `1000`, `10000`, `100000` dans `scripts/test-interop.{sh,ps1}`.
  2. Validation croisée `TitanCert v1.2` (`CERT_COMPARE: MATCH`) avec `lucas_identity_ok: true`, Binet `832` bits `PASS` et Ed25519 `PASS`.
  3. Rejet `ExitVerifyFail = 3` vérifié sur altération d'un limbe de $L(N)$, confusion `FIBC`/`LUCC` ou comparaison `fib` vs `lucas`.
  4. `4/4` portes modules + `test-interop` + `100 %` CI verts à `0 CU / 0 USD`, nouvelle ADR locale `GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`.

---

## 8. Jalon 7 (`P6`) — Chaîne de Release Reproductible SLSA et Vérificateur Public `TitanCert` WebAssembly Autonome

### 8.1 Volet A : workflow `release.yml`, SBOM CycloneDX, SLSA et `CPU/Dockerfile` multi-arch

Aujourd'hui, l'en-tête de [`CPU/Dockerfile`](CPU/Dockerfile) indique explicitement que l'image n'est pas reproductible pour **deux** raisons (`apt-get install make` et `BUILD_DATE` dynamique injecté dans le binaire `[VÉRIFIÉ]`), et aucune release binaire signée n'est publiée. `P6` industrialise la distribution (`D-PGM-15`) :

- **Workflow `.github/workflows/release.yml`** :
  - Déclencheur : tags SemVer stables `v[0-9]+.[0-9]+.[0-9]+` (exclusion explicite de tout suffixe de pré-version `-*` ; `workflow_dispatch` dry-run sans publication).
  - Pré-requis bloquant : exécution/réussite préalable de l'ensemble de la CI (`0 CU / 0 USD`).
  - Permissions moindres privilèges : `contents: write`, `id-token: write`, `attestations: write` (sur le job d'attestation uniquement).
  - Flags de build déterministes : `CGO_ENABLED=0` (sauf `fibtitan-cpu`), `-trimpath -buildvcs=false`, `SOURCE_DATE_EPOCH=$(git log -1 --pretty=%ct)`, et `BUILD_DATE=$(date -u -d "@${SOURCE_DATE_EPOCH}" +%Y-%m-%dT%H:%M:%SZ)` (éliminant l'horodatage non déterministe).
  - Matrice d'artefacts publiés dans la GitHub Release :
    - `fibcalc` (`linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/arm64`),
    - `fibtitan` (`linux/amd64`, `linux/arm64`, `windows/amd64`),
    - `fibtitan-cpu` (`linux/amd64` `x86-64-v3`, `linux/arm64` `armv8.2-a` + `[[gnu::target("+crypto")]]`),
    - `fibcolab` (`linux/amd64`, `windows/amd64`),
    - `cockpit` (`windows/amd64`, `linux/amd64`, compilés avec `-tags embed_web`),
    - `titancert-verifier-web.tar.gz` (portail statique autonome Volet B).
  - Génération de `SHA256SUMS.txt` + **SBOM CycloneDX 1.5 JSON** par module (généré en mode `0-dep` ou via outil d'action épinglé par SHA commit) + **attestations de provenance SLSA v1** (niveau Build L2 sur runner hébergé GitHub) via `actions/attest-build-provenance`, vérifiables sur le dépôt public `agbruneau/Fibonacci` par `gh attestation verify <archive> --repo agbruneau/Fibonacci`.
- **Durcissement multi-arch reproductible de [`CPU/Dockerfile`](CPU/Dockerfile)** :
  - Suppression totale de `RUN apt-get update && apt-get install ... make`.
  - Cross-compilation native sans émulation QEMU : `FROM --platform=$BUILDPLATFORM golang:1.26-bookworm@sha256:... AS builder` + `ARG TARGETOS TARGETARCH` + `CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -pgo=auto -trimpath -buildvcs=false -ldflags="-s -w -X ..." -o /out/fibcalc ./cmd/fibcalc` (smoke test `--version` exécuté lorsque `TARGETARCH == BUILDARCH`, et par job natif `ubuntu-latest` / `ubuntu-24.04-arm` en CI).
  - Préservation mécanique de l'audit `STR-02` ([`CPU/Dockerfile`](CPU/Dockerfile) lignes `17–21`) : une garde dans [`CPU/internal/invariants_test.go`](CPU/internal/invariants_test.go) vérifie que les `3` symboles `-X github.com/agbruneau/Fib/CPU/internal/app.{Version,Commit,BuildDate}` restent strictement identiques entre [`CPU/Makefile`](CPU/Makefile) et [`CPU/Dockerfile`](CPU/Dockerfile), et `cpu-docker` dans [`.github/workflows/ci.yml`](.github/workflows/ci.yml) dérive `BUILD_DATE` de `git log -1 --format=%cI`.
  - Build et vérification multi-plateforme `linux/amd64,linux/arm64` sur les deux digests d'index OCI déjà épinglés (`golang:1.26-bookworm` et `gcr.io/distroless/base-debian12`).

### 8.2 Volet B : vérificateur public `titancert-wasm` et portail statique hors-ligne

Permet à n'importe quel auditeur tiers, sans installer Go ni CLI, de vérifier cryptographiquement un certificat `TitanCert v1 / v1.1 / v1.2` (`fib`, `lucas`, `pair`) et, optionnellement, une trame locale `.fibc`/`.lucc` géante directement dans son navigateur en local (`0` téléversement serveur, `0` CDN) :

```mermaid
flowchart LR
    subgraph BUILD["Build 0-dep (GPU/Makefile -> GPU/build/verifier/)"]
        LIB["GPU/internal/fibc + GPU/internal/oracle (0 dep Go)"]
        WASM["GPU/cmd/titancert-wasm (verifier.go + main_wasm.go)"]
        EX["wasm_exec.js (stdlib Go)"]
    end

    subgraph BROWSER["Navigateur hors-ligne (GPU/web/verifier/)"]
        UI["HTML/CSS/ES2022 @ts-check (Black Dark Orange Brule, 0 style inline, CSP stricte)"]
        CERT["Glisser-deposer .cert.json (<= 6 KiB, v1/v1.1/v1.2) + CompareCerts"]
        FILE["Fichier local .fibc / .lucc (File.slice 16 MiB O(1) RAM)"]
        OUT["Verdict honnete : VERIFIED_END_TO_END vs CERT_CONSISTENT_NOT_E2E_PROOF"]
    end

    LIB --> WASM
    WASM -->|"titancert.wasm"| UI
    EX --> UI
    CERT --> UI
    FILE -->|"Streaming chunks 16 MiB"| UI
    UI --> OUT
```

- **Isolation DAG et visibilité `go list` multi-OS** : dans [`GPU/internal/arch_test.go`](GPU/internal/arch_test.go), `moduleImports` exécute `go list github.com/agbruneau/Fib/GPU/...` sous l'OS hôte (`linux/amd64` ou `windows/amd64`) `[VÉRIFIÉ]`. Si tous les fichiers de `GPU/cmd/titancert-wasm` portaient `//go:build js && wasm`, `go list` omettrait le paquet hors `GOOS=js` et briserait la bijection `11/13/4` (tout en le soustrayant à `go test -race`, `golangci-lint` et `govulncheck`). Le paquet est donc découpé en 3 fichiers :
  1. `verifier.go` (+ `verifier_test.go`) **sans contrainte de build** : logique pure Go stdlib important uniquement `GPU/internal/fibc` et `GPU/internal/oracle`, compilée, lintée et couverte sous `-race` sur Linux, Windows et WASM ;
  2. `main_wasm.go` (`//go:build js && wasm`) : adaptateur mince `syscall/js` enregistrant les fonctions globales ;
  3. `main_stub.go` (`//go:build !(js && wasm)`) : `func main()` minimal retournant `ExitUsage = 2` si invoqué hors navigateur.
  La bijection DAG **`11` paquets / `13` arêtes / `4` feuilles** est ainsi exacte sur toutes les plateformes, avec `0` duplication cryptographique.
- **Fonctions WASM exposées** : `verifyCertJSON(jsonStr, pubkeyHex, requireEd25519)`, `compareCertsJSON(aStr, bStr)`, `newFrameVerifier(expectedKind, merkleChunkBytes, expectedRootHex)` → `pushChunk(uint8Array)` → `finish(challengePrimes)` (permettant de vérifier un `.fibc`/`.lucc` de plusieurs Gio en streaming `File.slice()` `16 MiB` sans dépasser la RAM navigateur).
- **Portail `GPU/web/verifier/` sans `package.json` dans `GPU/`** : afin de préserver `GPU/` pur `0-dep` sans ajouter de seconde chaîne Node/npm, `GPU/web/verifier/` contient uniquement des sources statiques UTF-8 LF sans étape de bundling (`index.html`, `styles.css` `@layer` **Black Dark Orange Brûlé** `dark` + `high-contrast` WCAG AA/AAA, `verifier.js` en modules ES2022 natifs annoté `// @ts-check` + `verifier.d.ts`, `0` prop `style={...}`, `0` CDN, `0` cookie, `0` requête réseau externe), CSP `default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'`. Les binaires générés (`titancert.wasm`, `wasm_exec.js` et l'assemblage `dist`) sont écrits sous `GPU/build/verifier/` (déjà exclu de `EncodingAndLF` par `walkRepoFiles` dans [`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go)). La vérification de types (`tsc --noEmit --allowJs --checkJs`) et la suite Playwright E2E sont orchestrées depuis un script racine `scripts/test-wasm-verifier.{sh,ps1}` réutilisant l'installation `Cockpit/web` sans couplage inter-modules.

### 8.3 Exigences fonctionnelles et sécurité (`EF-P6-01` à `EF-P6-06`, `SEC-P6-01` à `SEC-P6-04`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-P6-01`** | **Workflow `release.yml` multi-OS/arch** | Produit archives, `SHA256SUMS.txt`, SBOM CycloneDX 1.5 et attestations SLSA v1 Build L2 sur tag SemVer stable `v[0-9]+.[0-9]+.[0-9]+` (`0 CU`, `0 USD`). |
| **`EF-P6-02`** | **Dockerfile reproductible multi-arch** | [`CPU/Dockerfile`](CPU/Dockerfile) sans `apt-get`, `FROM --platform=$BUILDPLATFORM`, `BUILD_DATE` déterministe (`SOURCE_DATE_EPOCH`) et garde `STR-02` sur les `3` symboles `-X`, compilé en `linux/amd64` + `linux/arm64`. |
| **`EF-P6-03`** | **Paquet `titancert-wasm` `0-dep` multi-OS** | Découpage `verifier.go` (sans tag) + `main_wasm.go` (`js && wasm`) + `main_stub.go` (`!(js && wasm)`) ; compile sous `GOOS=js GOARCH=wasm` vers `GPU/build/verifier/titancert.wasm` et passe `go test -race` sous Linux/Windows. |
| **`EF-P6-04`** | **Vérification certificats `v1`/`v1.1`/`v1.2` et `CompareCerts`** | Vérifie `ExactBitlen`, `Binet 832` bits, `M1`/`M2`, Cassini, identité de Pell (`v1.2`), `16..32` premiers 63 bits, signature Ed25519 opt-in et comparaison croisée de deux certificats. |
| **`EF-P6-05`** | **Streaming `File.slice()` `O(1)` RAM** | Vérification locale d'un `.fibc` ou `.lucc` par blocs de `16 MiB` sans chargement complet en mémoire JS/WASM ; renvoie `VERIFIED_END_TO_END` + vérification de branche Merkle. |
| **`EF-P6-06`** | **Suite Playwright E2E vérificateur** | Teste hors-ligne sur serveur loopback jetable : `fib_94.fibc`, `lucas_93.lucc`, `TitanCert v1.1`/`v1.2`, Ed25519, `CompareCerts MATCH`/`MISMATCH`, `dark`/`high-contrast`, **`0` requête externe**. |
| **`SEC-P6-01`** | **Actions CI épinglées et moindre privilège** | Toutes les actions tierces ajoutées dans `release.yml` sont épinglées par SHA complet, permissions `contents: read` par défaut (escalade ciblée au seul job de publication/attestation). |
| **`SEC-P6-02`** | **Zéro exfiltration réseau WASM** | Aucun `fetch` externe, aucune télémétrie, aucun cookie ; tous les fichiers inspectés restent dans la mémoire locale du navigateur. |
| **`SEC-P6-03`** | **Bornes strictes d'entrée WASM** | Rejet immédiat des certificats `> 4 KiB` (`v1`/`v1.1`/`lucas`) ou `> 6 KiB` (`pair`), `MaxBitlen = 2^61`, JSON inconnu (`DisallowUnknownFields`). |
| **`SEC-P6-04`** | **Portabilité des notices de licence** | Chaque archive de release et le bundle `titancert-verifier-web.tar.gz` embarquent `LICENSE` et `NOTICE` (conformité Apache-2.0 + BSD-3-Clause). |

### 8.4 Critères d'acceptation et preuve de vérifiabilité publique

1. Dry-run CI de `.github/workflows/release.yml` (`workflow_dispatch`) vert, produisant les archives, `SHA256SUMS.txt`, SBOM CycloneDX et vérifiant la reproductibilité binaire de `fibcalc` (double build → SHA-256 identique).
2. `CPU/Dockerfile` buildé sans `apt-get` en `linux/amd64` et `linux/arm64` avec `--version` exact.
3. `GPU/internal/arch_test.go` vert sur la nouvelle bijection exacte **`11` paquets / `13` arêtes / `4` feuilles** ; `GPU > 90,0 %` (`fibc`/`oracle >= 95,0 %`).
4. Playwright E2E du vérificateur WASM vert (`0` requête externe, `0` erreur console, `0 CU`) et testé sur certificats réels `v1.1` (`F(10B)`) et `v1.2` (`pair`).
5. Après publication du tag `v2.0.0`, `gh attestation verify <archive> --repo agbruneau/Fibonacci` confirme la provenance SLSA v1 Build L2 de chaque archive.

---

## 9. Matrice Transversale de Traçabilité, Évolution CI et Discipline de Tests (`PROTO-04`)

### 9.1 Matrice de traçabilité `J1`–`J7` ↔ `D-PGM` ↔ `ISS` / `ASM` ↔ `INV`

| Jalon | Projet | Décisions `/grill-me` | Enjeux `SAD` adressés | Modules impactés | Évolution DAG | Garde-fous critiques |
|---|---|---|---|---|---|---|
| **`J1`** | **`P1`** | `D-PGM-01..05` | Clôture `ISS-03c`, `ISS-04c`, `ISS-05b` | `scripts/`, `Cockpit/web/`, `Colab/README.md`, `README.md`, `CPU/docs/`, `GPU/README.md`, `SAD` | Aucune | `INV-01`, `INV-07`, `INV-10`, `PROTO-04` |
| **`J2`** | **`P4`** | `D-PGM-06`, `D-PGM-07` | Clôture `ISS-03b` (repli `seccomp`) + `arm64` | `CPU/internal/bigfft/`, `GPU/engines/` | Aucune | `INV-02..05`, `INV-08`, `benchstat` ABBA |
| **`J3`** | **`P3`** | `D-PGM-08` | Clôture `ISS-01`, `ASM-05` (après tir local opt-in) | `GPU/internal/cli/`, `scripts/campaign-win.ps1` | Aucune | `INV-02`, `INV-07..10`, `SEC-P3-01..04` |
| **`J4`** | **`P5`** | `D-PGM-09`, `D-PGM-10` | Débloque `ISS-02` (NVMe `>= 1 To` opt-in) | `Colab/` | Aucune (`9/10/5`) | `INV-01..02`, `INV-05..08`, `SEC-P5-01..04` |
| **`J5`** | **`P2`** | `D-PGM-11`, `D-PGM-12` | Clôture `ISS-04a`, `ISS-04b` | `CPU/`, `GPU/`, `Colab/`, `Cockpit/` | Aucune (`10/22/2`) | `INV-01..10`, `SEC-P2-01..04` |
| **`J6`** | **`P7`** | `D-PGM-13`, `D-PGM-14` | Extension `LUCC` v1 / `TitanCert v1.2` | `CPU/`, `GPU/`, `Colab/`, `Cockpit/`, `scripts/` | Aucune | `INV-01..10`, `SEC-P7-01..03` |
| **`J7`** | **`P6`** | `D-PGM-15`, `D-PGM-16` | Supply-chain SLSA, `CPU/Dockerfile` | `.github/`, `CPU/Dockerfile`, `GPU/cmd/titancert-wasm/`, `GPU/web/verifier/` | `GPU`: `10/11/4 → 11/13/4` | `INV-01..10`, `SEC-P6-01..04` |

### 9.2 Évolution de la CI GitHub Actions (`10 → 13` jobs à `0 CU / 0 USD`)

| Job CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) | État | Jalon d'ajout / évolution | Coût |
|---|---|---|---|
| `cpu-gate`, `cpu-gmp`, `cpu-cross-build`, `cpu-docker`, `cpu-fuzz` | Existants (`5`) | `J2` : contrôle `0 zmm` ; `J7` : `cpu-docker` multi-arch sans `apt-get` | `0 CU / 0 USD` |
| `gpu-go-gate`, `gpu-native-gate` | Existants (`2`) | `J2` : test `simulate_io_uring_eperm` ASan/TSan ; `J3` : tests `campaign` ; `J6` : vecteurs `lucas_*.lucc` | `0 CU / 0 USD` |
| `colab-gate` | Existant (`1`) | `J4` : mock `ssh` + `CheckBudgetUSD` ; `J5` : relais `[worker]` ; `J6` : `--sequence` | `0 CU / 0 USD` |
| `cockpit-gate` | Existant (`1`) | `J1` : `bigint.ts` Q128 ; `J5` : Playwright `MerkleProofTree`, checkpoints, SSH | `0 CU / 0 USD` |
| `interop-fibc` | Existant (`1`) | `J1` : `verify_docs.go` + self-test ; `J6` : `LUCC` v1 + `TitanCert v1.2` | `0 CU / 0 USD` |
| **`cpu-arm64`** | **Nouveau (#11)** | **`J2 (P4)`** : tests `-race` sur `arith_arm64.s` + `ntt_kernels_arm64.s` sur runner natif gratuit `ubuntu-24.04-arm` (dépôt public `agbruneau/Fibonacci` `[VÉRIFIÉ]`) | `0 CU / 0 USD` |
| **`gpu-native-arm64`** | **Nouveau (#12)** | **`J2 (P4)`** : build + tests ASan/TSan/`gcov` `fibtitan-cpu` `aarch64` (`-march=armv8.2-a` + `[[gnu::target("+crypto")]]`, `readelf -d` `0` lib interdite) sur `ubuntu-24.04-arm` | `0 CU / 0 USD` |
| **`wasm-verifier-gate`** | **Nouveau (#13)** | **`J7 (P6)`** : build `titancert-wasm` vers `GPU/build/verifier/`, `tsc --noEmit --checkJs`, tests Node/WASM + Playwright E2E hors-ligne (`0` requête externe) via `scripts/test-wasm-verifier.{sh,ps1}` | `0 CU / 0 USD` |
| *Hors CI continue* : `.github/workflows/release.yml` | **Nouveau** | **`J7 (P6)`** : déclenché uniquement sur tags SemVer stables `v[0-9]+.[0-9]+.[0-9]+` ou `workflow_dispatch` (SLSA v1 Build L2 + SBOM + archives) | `0 CU / 0 USD` |

### 9.3 Discipline de tests négatifs (`PROTO-04`) et synchronisation `tools.env`

Chaque nouvelle garde statique ou runtime introduite par `J1`–`J7` doit être livrée avec un témoin négatif prouvant qu'elle échoue réellement sur une faute injectée :

1. **`J1`** : `verify_docs.go --self-test` (`6/6` fautes synthétiques : `64n`, `4.82`, `23/48`, `1 152`, lien/ancre brisée, violation `PowerShell51Rules` sur `scripts/*.ps1`).
2. **`J2`** : test de rejet `zmm` dans `CPU/scripts/check.sh`, test de rejet `libaio.so` par `readelf -d` et test d'échec `io_uring_setup` (`simulate_io_uring_eperm`).
3. **`J3`** : fixtures négatives `campaign_test.go` (dépassement TBW, débit `< 3 Go/s`, `reclaim_ratio < 0,90`, résidu `D-08 > 0`).
4. **`J4`** : tests négatifs `ssh_client_test.go` (injection `-oProxyCommand=...`, absence `--yes-spend-usd`, absence `--hourly-rate-usd`, `StrictHostKeyChecking` absent, rejet purge hors `<work_dir>/<run_id>` dans `remote_agent.py`).
5. **`J5`** : témoin négatif `allowedProcs` inchangé (`proc_windows.go`), test de délai d'arrêt `< 3 s` sur `SIGTERM` (fermeture `SSEHub` + flush `jobs.jsonl`), rejet traversal sur `DELETE /api/v1/checkpoints/{id}`, rejet `400` SSH sans `confirm_spend`.
6. **`J6`** : rejet confusion domaine `FIBC` ↔ `LUCC`, rejet `bitlen == 0` sur `LUCC`, rejet clés Fibonacci en mode `lucas`, rejet `CompareCerts` `fib` vs `lucas`, rejet `lucas_identity_ok == false`.
7. **`J7`** : témoin négatif de divergence des symboles `-X` `Makefile` ↔ `Dockerfile` (`STR-02`), rejet certificat `> 6 KiB`, rejet JSON inconnu dans WASM, assertion Playwright `0` requête externe.

La synchronisation 4 voies des outils Go épinglés (`tools.env` : `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`) reste vérifiée à chaque exécution de `scripts/check.sh` et `scripts/check.ps1`.

---

## 10. Feuille de Route Séquentielle, Portes Go/No-Go, Risques et Gouvernance SAD / ADRs

### 10.1 Enchaînement opérationnel et portes Go/No-Go inter-jalons

| Jalon | Effort estimé `[PROJETÉ]` | Prérequis d'entrée | Tag SemVer sur `main` | Porte Go / No-Go vers le jalon suivant |
|---|---|---|---|---|
| **`J1 (P1)`** | `1–2 j` | Baseline `v1.0.0` (`main` vert) | `v1.1.0` | `verify_docs.go` + self-test `6/6` PASS, `ISS-03c`/`04c`/`05b` clos, CI `10/10` |
| **`J2 (P4)`** | `1–2 sem.` | `J1` fusionné | `v1.2.0` | Volet B (`pread_pool_direct` ASan/TSan + `aarch64`) PASS ; Volet A filtré par `benchstat` ABBA (`0 zmm`), CI `12/12` |
| **`J3 (P3)`** | `2–4 j` *(+ tir local opt-in)* | `J2` fusionné | `v1.3.0` | `fibtitan campaign` `> 90 %` couv., `campaign-win.ps1` PS 5.1 OK, `1M` `0 o` résiduel, CI `12/12` |
| **`J4 (P5)`** | `5–8 j` | `J3` fusionné | `v1.4.0` | `SSHClient` + `CheckBudgetUSD` `>= 95 %` couv., `remote_agent.py` `work_dir` purgé, E2E mock `0 USD`, DAG `9/10/5`, CI `12/12` |
| **`J5 (P2)`** | `3–5 j` | `J4` fusionné | `v1.5.0` | `22` routes REST, Playwright E2E `0` req. externe, arrêt parallèle `CTRL_CLOSE_EVENT` `< 3 s`, CI `12/12` |
| **`J6 (P7)`** | `5–7 j` | `J5` fusionné | `v1.6.0` | `LUCC` v1 + `TitanCert v1.2` (`lucas_*` séparés) + `lucas_*.lucc` + `test-interop` + `cpu-gmp` verts, CI `12/12` |
| **`J7 (P6)`** | `3–5 j` | `J6` fusionné | **`v2.0.0`** | `release.yml` dry-run + `Dockerfile` reproductible multi-arch + `titancert-wasm` E2E, DAG `GPU` `11/13/4`, CI `13/13` |

*Total estimé `[PROJETÉ]` : `~4 à 6 semaines` d'ingénierie séquentielle, à **`0 CU / 0 USD`** obligatoires en validation continue.*

### 10.2 Registre des risques programme (`RSK-PGM-01` à `RSK-PGM-11`)

| ID | Jalon | Risque identifié | Impact | Atténuation déterministe retenue |
|---|---|---|---|---|
| **`RSK-PGM-01`** | `J1` | Faux positifs / fragilité du parseur regex dans `verify_docs.go` lors d'éditions de prose | Faible | Extraction des constantes de code via AST `go/parser` (jamais regex fragile sur le Go), exclusion explicite de `CPU/docs/adr/` et `CHANGELOG.md` historiques, `--self-test` `6/6` |
| **`RSK-PGM-02`** | `J2` | Noyaux ASM `amd64` plus lents ou neutres face au codegen Go `1.26+/1.27+` | Modéré | Les premiers 64 bits à un mot profitent surtout de `MULX` ; le gain `ADCX`/`ADOX` est attendu surtout sur les noyaux multi-mots (`arith`, Garner `192` bits) `[PROJETÉ]`. Règle « mesurer ou retirer » (`>= 10 %` noyau ou `>= 5 %` `F(50B/100B)`, `p < 0,01`) découplée du Volet B pour ne jamais bloquer `J3` |
| **`RSK-PGM-03`** | `J2` | Portabilité `aarch64` (`setarch`, absence éventuelle de `FEAT_SHA2` sur certains CPU ARMv8.2, forks privés sans runner ARM) | Modéré | Runner gratuit `ubuntu-24.04-arm` sur `agbruneau/Fibonacci` (public `[VÉRIFIÉ]`), `setarch "$$(uname -m)" -R`, `-march=armv8.2-a` global + `[[gnu::target("+crypto")]]` gardé par `HWCAP_SHA2`, repli `qemu-aarch64` sur fork privé |
| **`RSK-PGM-04`** | `J2` | Course `fallocate` / `pread` ou alignement `O_DIRECT` dans `DirectPreadPoolEngine` | Élevé | Pré-allocation `maybe_rolling_prealloc_locked` exécutée une fois sous `mu_` avant le fan-out `pread`/`pwrite` sur tranches alignées `2 MiB` (`HugeU64Vec`), validation TSan + ASan/UBSan + repli `buffered_fadvise` |
| **`RSK-PGM-05`** | `J3` | Usure SSD TBW ou saturation `C:` / rétention VHDX sur `F(1T..2,42T)` | Majeur | `--dry-run`, `--max-tbw-gib` *fail-closed*, contrôle `sparse` VHDX, coupure `500B < 3,0 Go/s` et `reclaim_ratio < 0,90` |
| **`RSK-PGM-06`** | `J4` | Dérive ou dépassement de facturation sur VM GPU SSH tierce (pas d'API d'arrêt fournisseur) | Majeur | Double verrou `--yes-spend-usd` + `--max-usd`, `--timeout <= 12h` par palier / `--campaign-timeout <= 24h`, `ServerAliveInterval=30`, avertissement explicite de résiliation manuelle fournisseur |
| **`RSK-PGM-07`** | `J4` | Injection d'option SSH ou attaque MITM via `--ssh-host` | Critique | Validation regex stricte (refus `-`), zéro shell `SEC-EXEC-01`, `-F none`, `StrictHostKeyChecking=yes` et `BatchMode=yes` forcés |
| **`RSK-PGM-08`** | `J5` | Blocage de `httpSrv.Shutdown` derrière `sched.Shutdown` (`45 s`) excédant le délai Windows `CTRL_CLOSE_EVENT` (~`5 s`) | Modéré | Fermeture immédiate de `SSEHub` + exécution parallèle de `httpSrv.Shutdown`, de la signalisation enfants et du flush `jobs.jsonl` en `< 500 ms` (filet noyau `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` déjà actif) |
| **`RSK-PGM-09`** | `J6` | Confusion entre preuves `FIBC` et `LUCC` ou rupture des certificats `v1`/`v1.1` archivés | Élevé | Domaines SHA-256 séparés (`FIBTITAN-LUCAS-BOUNDARY-V1`, `FIBTITAN-CERT-V1.2`), clés JSON `lucas_*` jamais mélangées avec `fibc_sha256`, rejet champs `v1.2` sur `v1.1`, tests de non-régression |
| **`RSK-PGM-10`** | `J7` | Exclusion `go list` de `cmd/titancert-wasm`, taille excessive de `titancert.wasm` ou dérive `STR-02` de `CPU/Dockerfile` | Modéré | `verifier.go` sans tag `js && wasm` (bijection `11/13/4` sur tous les OS), `-ldflags="-s -w"` sans `net/http` (`< 4 Mio` brut / `< 1,2 Mio` gzip `[PROJETÉ]`), `SOURCE_DATE_EPOCH` + garde `invariants_test.go` sur les symboles `-X` |
| **`RSK-PGM-11`** | `J6` | Surcoût du mode `pair` (`+1` produit pleine taille hors `matrix`, sortie et pic disque `R3` doublés) sous-estimé par `plan` | Modéré | Estimation `plan` dédiée par `--sequence`, gardes disque `P3` appliquées à la somme des deux trames, mesure `[MESURÉ]` `F(10B)` `pair` avant d'ouvrir les paliers OOC |

### 10.3 Gouvernance documentaire, ADRs locales et mise à jour incrémentale du SAD

Chaque jalon `J1`–`J7` est clos par trois actions documentaires atomiques dans sa propre PR :

1. **ADR locale** (pour les décisions structurantes) : `CPU/docs/adr/0018-ntt-asm-amd64-arm64.md` (`J2`), `GPU/docs/adr/0002-lucas-lucc-titancert-v12.md` (`J6`), et mise à jour de [`Colab/README.md`](Colab/README.md) (`J1`, `J4`, `J6`) et [`Cockpit/README.md`](Cockpit/README.md) (`J5`, `J6`), qui remplacent les PRD de module retirés.
2. **Mise à jour incrémentale du `SAD`** (`Architecture/Solution Architecture Document - SAD.md`) : passage de `v1.0.0` → `v1.1.0` (`J1`–`J3`) → `v1.5.0` (`J4`–`J5`) → `v2.0.0` (`J6`–`J7`), clôture des enjeux `ISS-01..05` au fur et à mesure des preuves `[MESURÉ]`, actualisation des tableaux DAG (`GPU` `11/13/4`) et CI (`13` jobs).
3. **Vérification mécanique finale** : exécution réussie de `go run scripts/verify_docs.go`, `scripts/check.sh` / `scripts/check.ps1` et `scripts/test-interop.{sh,ps1}` avant tout tag.

---

## 11. Journal des Révisions et Décisions de Clôture

### 11.1 Révision `1.1.0` : corrections vérifiées

Chaque correction ci-dessous a été vérifiée le `2026-12-28` contre le dépôt (commit `254e3c0`) ou la station de référence.

| # | Section(s) | Constat dans la `1.0.0` | Preuve | Correction appliquée |
|---|---|---|---|---|
| 1 | En-tête, §1.3, §2, §5.4, §6.4, §10.3 | `11` liens vers `Colab/PRD.md` et `Cockpit/PRD.md`, retirés au commit `254e3c0` : la porte racine échouait | `scripts/check.ps1 -RootOnly` : `15` liens brisés, dont `11` dans ce PRD et `4` dans [`README.md`](README.md) | Renvoi vers les `README.md` de module ; retrait des liens morts de `README.md` et du `SAD` ajouté à `EF-P1-03` |
| 2 | En-tête | Statut « Approuvé » alors que `D-PGM-05..16` ont été tranchées sans validation utilisateur | Texte même de la `1.0.0` | Statut « Proposé », validation demandée en §11.2 |
| 3 | §1.3 `D-PGM-13`, §7.1, `EF-P7-03` | « $L(N) = 2F(N+1) - F(N)$ en $O(L)$ sans produit additionnel » : faux pour le moteur actuel | `lucas_final_one_product_huge` ne forme jamais $F(N+1)$ | Identités de duplication ; `lucas` au même coût que `fib`, `pair` à `+1` produit ; `RSK-PGM-11` |
| 4 | `EF-P7-07`, §7.4, `EF-P6-06` | Vecteurs `lucas_91/92` : « premier dépassement `uint64` à $L(92)$ » est faux | $L(92) = 16\,860\,207\,025\,497\,407\,047 < 2^{64}$, $L(93) > 2^{64}$ | Vecteurs `lucas_{0,1,2,10,92,93}` |
| 5 | `D-PGM-12`, §6.2, `EF-P2-07`, `SEC-P2-04` | Ajout de `SetConsoleCtrlHandler` et d'une proc `unsafe` | `os/signal` convertit déjà `CTRL_CLOSE_EVENT` en `SIGTERM` ; `main.go:41` le capte | `0` appel Win32 ajouté ; exigence recentrée sur le délai d'arrêt `< 3 s` |
| 6 | `D-PGM-08`, §4.1, `SEC-P3-01` | SMART `Data Units Written` lu via `Get-StorageReliabilityCounter` | La classe CIM `MSFT_StorageReliabilityCounter` n'a aucun compteur d'écritures | `smartctl -j -A` facultatif ; `SlabDiskTracker` comme source primaire |
| 7 | §4.1, §4.2 | Refus si `disk_profile` ≠ `--profile` : bloquerait le Profil A sur un disque `>= 515 Gio` ; seuil `B` insuffisant pour `4390B` | `classifyDiskProfile` ([`probe.go`](GPU/internal/sysinfo/probe.go)) | Contrôle unidirectionnel `B` + garde `peak + 35 Gio` par palier |
| 8 | `D-PGM-10`, §5, §9.3, `RSK-PGM-06` | Consentement `--yes-spend` | Le consentement Colab est `--yes-spend-cu` (`budget.go:39`) | `--yes-spend-usd` |
| 9 | `D-PGM-09`, §5.1, §5.2 | « Zéro shell » et transfert par `python3 -I -` sur `stdin` | `sshd` exécute toujours via le shell de connexion ; `python3 -` lit tout `stdin` avant d'exécuter | Commande distante constante, amorce `-c` à trames, `-F none`, validation par champ |
| 10 | §2.1, `EF-P1-03`, `EF-P1-04` | Dérive `1,152` mots limitée à `PERFORMANCE.md` | `5` occurrences aussi dans [`CPU/docs/ARCH.md`](CPU/docs/ARCH.md) | `ARCH.md` ajouté au périmètre et à la garde |
| 11 | §2.1 `ISS-05b-3` | Références `PRD.md`/`PLAN.md` dans `GPU/README.md` | `0` occurrence | Périmètre réduit à la ligne `M3` |
| 12 | `EF-P1-04` | « Triplets » DAG pour les `4` modules | `CPU/internal/arch_test.go` ne compte pas les feuilles (`24` paquets / `49` arêtes confirmés) | Paire pour `CPU/`, triplet ailleurs |
| 13 | `D-PGM-06`, §3.4 | Plages de régression divergentes (`100K..10B` contre `100K/1M/10M`) ; parité « `64/64` » sans référentiel | Texte de la `1.0.0` | Plage unifiée ; parité `16/16` explicitée, hors CI |
| 14 | `D-PGM-06`, §3.1 | Premiers NTT nommés `P1`/`P2`/`P3`, comme les projets | Valeurs confirmées dans `ntt_primes.go` | Notés `p1`/`p2`/`p3` |
| 15 | §6.1 | Phases `fibcalc` intra-produit sans `step/total` stable ; seuil sur `bitlen` | Workers natifs : `progress_cb("doubling", step, total_steps, ms)` | Phase `doubling` alignée ; seuil sur `N` |
| 16 | `D-PGM-10`, §5.1, `EF-P5-01` | Trois répertoires distants divergents (`/var/tmp/fibcolab`, `/var/tmp/fibcolab-<run>`, `/tmp/fibcolab-<id>`) | Texte de la `1.0.0` | Racine `/var/tmp/fibcolab`, run `<racine>/<run-id>` |
| 17 | §4.1, §4.4 | Défaut `--timeout 120m` probablement trop court ; `--leaf-limbs` utilisé par les critères mais absent des drapeaux | `F(500B)` = `25m 33,7 s` `[MESURÉ]` | Défaut dérivé de `plan` ; drapeau `--leaf-limbs` ajouté |
| 18 | `D-PGM-07`, §3.2 | `__ARM_FEATURE_CRYPTO` seul, cible ARM implicite | Macro dépréciée par l'ACLE | `__ARM_FEATURE_SHA2` ; cible minimale ARMv8.2 explicite |
| 19 | En-tête | `[MESURÉ]` sourcé dans `PRD.md` et `PLAN.md` (circulaire, puis fichier retiré) | Commit `254e3c0` | Sources : `README.md`, `SAD`, `ADR`, docs de module |
| 20 | `ENF-P1-02`, §2.4, §9.3 | `verify_docs_test.go` présenté comme équivalent à `--self-test` | `go test ./scripts` échoue sans `go.mod` racine | `--self-test` normatif |
| 21 | §8.1 | « Attestations SLSA » sans niveau | `actions/attest-build-provenance` sur runner hébergé | « SLSA v1, Build L2 » |

### 11.2 Révision `1.2.0` : corrections de profondeur et décisions de clôture

L'audit intégral de la `1.1.0` contre le code source des 4 modules, les scripts de portes qualité et les métadonnées GitHub (`2026-12-28`) a permis de corriger `14` failles techniques ou omissions résiduelles et de trancher les `7` questions ouvertes qui bloquaient l'ouverture de `J1`.

#### Corrections techniques vérifiées (`1.1.0 → 1.2.0`)

| # | Section(s) | Constat dans la `1.1.0` | Preuve vérifiée | Correction normative appliquée |
|---|---|---|---|---|
| 1 | En-tête, §1.1, §8.1, §8.4 | Dépôt nommé `agbruneau/Fib` partout ; `gh attestation verify --owner agbruneau` implicite | `git remote -v` + `gh repo view` : dépôt public **`agbruneau/Fibonacci`** (`go.mod` sous `github.com/agbruneau/Fib/*`) | Distinction explicite dépôt GitHub `agbruneau/Fibonacci` vs préfixe de module Go ; `--repo agbruneau/Fibonacci` en §8.1/§8.4 |
| 2 | §2.1, `EF-P1-03`, `EF-P1-04`, §2.4 | Dérives `23/48` limitées à `2` fichiers et `1,152` mots à `2` fichiers ; liens morts `SAD` sous-estimés | Scan exhaustif : `23/48` dans **`7` docs vivantes** `CPU/docs/**` ; `1,152` dans **`11` docs vivantes + `2` fichiers `.go`** (`constants.go`, `fastdoubling.go`) ; **`19` lignes** de liens morts dans le `SAD` | Périmètre `J1` et garde `verify_docs.go` élargis à tout `CPU/docs/**/*.md` (hors `adr/` et `CHANGELOG.md`), aux commentaires `.go` et aux `19` lignes du `SAD` |
| 3 | §1.4 `INV-05`, §3.1 | Ignorait [`CPU/internal/audit_ids_test.go`](CPU/internal/audit_ids_test.go) | `TestAuditIdentifiersResolve` rejette tout préfixe `LETTRES-chiffres` dans les commentaires `.go` de `CPU/` absent de [`CPU/docs/audits/INDEX.md`](CPU/docs/audits/INDEX.md) | Garde intégrée à `INV-05` et aux consignes `CPU/` (`J1`, `J2`, `J5`, `J6`) |
| 4 | `D-PGM-07`, §3.2, §3.3 | `GPU/engines/cpu/Makefile` non audité ligne à ligne pour `aarch64` | `Makefile:19` code `-march=x86-64-v3` dans `BENCH_CXXFLAGS` ; `Makefile:56` appelle `setarch x86_64 -R` (échoue sur `aarch64`) ; `ldd` échoue en cross-build et omet `libaio.so` | `ARCH_CXXFLAGS` partagé, `setarch "$$(uname -m)" -R`, inspection ELF statique `readelf -d` incluant `libaio.so`, `-march=armv8.2-a` + `[[gnu::target("+crypto")]]` sur `compress_blocks_arm_sha2` |
| 5 | §3.2, `RSK-PGM-04` | Concurrence `DirectPreadPoolEngine` vs verrou `SlabFile::mu_` et `fallocate` non spécifiée | [`slab_file.hpp`](GPU/engines/common/slab_file.hpp) exécute `maybe_rolling_prealloc_locked` sous `mu_` | Pré-allocation exécutée une fois sous `mu_` avant le fan-out `pread`/`pwrite` sur tranches disjointes `2 MiB` |
| 6 | §2.2 `EF-P1-04`, §4.1, §4.4 | `SlabDiskTracker` présenté comme à instrumenter ; `scripts/campaign-win.ps1` hors portée des 4 `invariants_test.go` | `total_read_bytes()` / `total_write_bytes()` existent déjà (`slab_file.hpp:267`) ; aucun `invariants_test.go` ne scanne `scripts/*.ps1` racine ; `GPU/` interdit le mot `colab` | Remontée JSONL v4 des compteurs existants ; garde `PowerShell51Rules` sur `scripts/*.ps1` racine ajoutée à `verify_docs.go` (`--self-test` `6/6`) |
| 7 | `D-PGM-09`, §5.1, §9.3 | « Ajout de `ssh` à la liste blanche AST de `Colab/internal/invariants_test.go` » ; `remote_agent.py` supposé prêt pour `/var/tmp/fibcolab` | `Colab/internal/invariants_test.go` n'a pas de liste blanche de binaires nommés ; [`remote_agent.py`](Colab/internal/colabcli/embedded/remote_agent.py) sonde `/tmp` seul et `op_purge` ignore tout hors `("/tmp/fibcolab-", "/dev/shm/fibcolab-")` | Formulation `SEC-EXEC-01` rectifiée ; `op_probe` et `op_purge` paramétrés sur `os.path.realpath(work_dir)` ; `ZeroCUAutomatedGates` étendu à `--yes-spend-usd` / `FIBCOLAB_LIVE_SSH=1` |
| 8 | §6.2, §6.4, `RSK-PGM-08` | Délai `CTRL_CLOSE_EVENT` sans diagnostic de `main.go` ; `verify_merkle_chunk` présenté comme nouveau sur `POST /api/v1/verify` | `main.go:180` bloque sur `sched.Shutdown` (`45 s`) avant `httpSrv.Shutdown` ; [`Cockpit/internal/adapters/verify.go`](Cockpit/internal/adapters/verify.go) passe déjà `--verify-merkle-chunk` | Fermeture immédiate de `SSEHub` + arrêt parallèle HTTP/jobs + flush `jobs.jsonl` `< 500 ms` ; extension `verify` limitée au décodage de `merkle_proof` |
| 9 | §7.1, `EF-P7-03` | `[À SONDER]` laissé sur OOC `R3` et `CPU/` (`fast`, `matrix`, `fft`, `gmp`), et `gmp` omis de `EF-P7-03` | Inspection directe de `takahashi_titan.hpp`, `doubling_framework.go`, `matrix.go` et `calculator_gmp.go` | `5/5` chemins documentés en `[VÉRIFIÉ]` (`matrix` donne $L(N) = \operatorname{Tr}(Q^N)$ à `0` produit supplémentaire même en `pair` ; `gmp` inclus pour tenir `cpu-gmp`) |
| 10 | §7.2, `EF-P7-04`, `EF-P7-07` | Ambiguïté des champs JSON en mode `sequence == "lucas"` (`lucc_sha256` dit « spécifique `pair` ») ; cas de base `ExactBitlenLucas` imprécis ; `.lucc` absent d'`isBinaryPath` | Calcul exact des tailles JSON (`~3 320 o` `lucas`, `4 973 o` `pair`) et des convergents de $\log_2 \varphi$ jusqu'à $2{,}5 \times 10^{18}$ ; `EncodingAndLF` rejetterait `.lucc` | Clés `lucas_*` obligatoires en `lucas` et `pair` (clés Fibonacci interdites en `lucas`) ; preuve Q128 exacte (`ExactBitlenLucas(0) = 2`, `log2PhiHi/Lo` pour $n \ge 1$) ; `.lucc` ajouté à `isBinaryPath`/`.gitignore`/`checkGoldenVectors` |
| 11 | `D-PGM-16`, §1.4, §8.2, `EF-P6-03` | `GPU/cmd/titancert-wasm` entièrement sous `//go:build js && wasm` tout en exigeant `11/13/4` dans `GPU/internal/arch_test.go` | `moduleImports` (`GPU/internal/arch_test.go:216`) exécute `go list ./...` sur l'OS hôte : un paquet `js && wasm` pur est exclu sur Linux/Windows et fait échouer `11/13/4` | Découpage `verifier.go` (sans tag, testé `-race`) + `main_wasm.go` (`js && wasm`) + `main_stub.go` (`!(js && wasm)`) ; binaires écrits dans `GPU/build/verifier/` |
| 12 | `D-PGM-15`, §8.1, `EF-P6-02` | Suppression de `make` dans `CPU/Dockerfile` sans traiter `BUILD_DATE` dynamique ni le contrat `STR-02` ni QEMU | `CPU/Dockerfile:4-21` documente `BUILD_DATE` comme 2e source de non-reproductibilité et `STR-02` comme source unique des symboles `-X` | `FROM --platform=$BUILDPLATFORM`, `BUILD_DATE` dérivé de `SOURCE_DATE_EPOCH`, et garde `invariants_test.go` verrouillant la parité des `3` symboles `-X` avec `CPU/Makefile` |

#### Décisions de clôture des 7 questions ouvertes de la `1.1.0`

| # | Question ouverte en `1.1.0` | Décision normative finalisée en `1.2.0` | Section(s) |
|---|---|---|---|
| **Q1** | Validation des Rondes 2–4 (`D-PGM-05..16`) | **Entérinée** avec l'ensemble des corrections vérifiées `1.1.0` et `1.2.0` | §1.3 |
| **Q2** | Chemin critique de `J2` (Volet A ASM vs Volet B I/O) | Séquence `D-PGM-02` **préservée** (`J2` unique) : le Volet B est bloquant pour `J3`/`J4`, tandis que le Volet A applique « mesurer ou retirer » sans pouvoir bloquer `J3` | §1.3, §3.4, §10.1 |
| **Q3** | Documentation de module (`README.md` vs recréation de PRD) | **Aucun PRD/PLAN de module recréé** (conformément au commit `254e3c0`) : gouvernance unifiée `PRD.md` racine + `SAD` + `ADR` locales + `README.md` de module | En-tête, §10.3 |
| **Q4** | Chaîne JS/TS du portail `GPU/web/verifier/` | **Modules ES2022 natifs sans build + JSDoc `// @ts-check`** dans `GPU/web/verifier/` (`0` `package.json` dans `GPU/`) ; `tsc --checkJs` et Playwright lancés par `scripts/test-wasm-verifier.{sh,ps1}` | §8.2, §9.2 |
| **Q5** | Schéma des tags (`v1.1.0-p1` pré-version vs `release.yml`) | **Tags SemVer stables** `v1.1.0` (`J1`) .. `v1.6.0` (`J6`), puis `v2.0.0` (`J7`) ; `release.yml` filtre strictement `v[0-9]+.[0-9]+.[0-9]+` hors pré-versions `-*` | §8.1, §10.1 |
| **Q6** | Visibilité du dépôt pour runners `ubuntu-24.04-arm` | **`[VÉRIFIÉ]` Public** (`agbruneau/Fibonacci`, `isPrivate: false`) : runners natifs `ubuntu-24.04-arm` gratuits (`0 CU / 0 USD`), `qemu-aarch64` gardé en seul repli de fork privé | En-tête, §1.3, §3.1, §9.2 |
| **Q7** | Tenue du Profil B (`F(4,39T)`) sous plafond `12h` et `--max-usd` | Distinction `--timeout <= 12h` **par palier** et `--campaign-timeout <= 24h` **par campagne** sous `--max-usd <= 100.0` avec reprise `--checkpoint-policy auto` / `--resume` | §5.3 `EF-P5-03`, `SEC-P5-01` |

### 11.3 Glossaire

| Terme | Définition |
|---|---|
| **CU** | *Compute Unit* Google Colab, unité de facturation des VM Colab (`0 CU` = aucune dépense) |
| **OOC** | *Out-of-core* : calcul dont les opérandes débordent de la RAM vers le disque (*spill*) |
| **`R0`..`R3`** | Régimes de calcul de `fibtitan`, de l'in-process au hors-cœur (`R3` = OOC `io_uring` + `Toom-2..6`) ; détail dans le `SAD` |
| **`D-08`** | Règle « `0 o` disque résiduel par défaut » sur succès, erreur, délai et signal |
| **Profil A / B** | Profil disque : A = `C:` local (`~412 Gio` utiles) ; B = NVMe dédié (`>= 515 Gio` libres, `DiskProfileB`) |
| **`FIBC` / `LUCC`** | Trames binaires canoniques *little-endian* de $F(N)$ / $L(N)$ (`24 + 8L` octets) |
| **`TitanCert`** | Certificat JSON signé optionnellement (Ed25519) attestant un résultat sans le transmettre |
| **`SB2x2` / `SB3x3`** | Modes compacts OOC (p. ex. `--compact sb2`) qui réduisent le pic disque |
| **`sci61`** | Notation scientifique exacte de $F(N)$ en $O(1)$, sans conversion base 10 |
| **ABBA** | Protocole de benchmark alterné (A, B, B, A) qui neutralise la dérive thermique |
| **`PROTO-04`** | Discipline « chaque garde livrée avec un témoin négatif qui la fait échouer » |
| **`SEC-EXEC-01`** | Exécution de processus par liste blanche AST, sans shell |
| **`ISS-xx` / `ASM-xx`** | Enjeux ouverts et hypothèses du `SAD` |
| **`VHDX_Phys`** | Taille physique occupée par le disque virtuel `ext4.vhdx` de WSL2 sur `C:` |
