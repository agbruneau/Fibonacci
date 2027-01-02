# 2. Vue Contextuelle et Frontières du Système (C4 — Niveau 1)

> **Chapitre 2 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md), [`01-contexte-moteurs.md`](01-contexte-moteurs.md), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md), [`Docs/architecture/system-context.md`](../architecture/system-context.md), [`Docs/architecture/security-and-governance.md`](../architecture/security-and-governance.md) et [`Docs/architecture/deployment-and-hybrid-cloud.md`](../architecture/deployment-and-hybrid-cloud.md).
> **En un coup d'œil** : La plateforme `Fib` opère comme un système de calcul scientifique et d'attestation cryptographique **100 % souverain, déterministe et hors-ligne par défaut (`0 CU / 0 USD`)** sur station locale (HTTP loopback strict, `0` TLS), complété par deux extensions périphériques strictement opt-in (débordement GPU distant éphémère Colab/SSH et vérification publique hors-ligne en navigateur WASM). Conformément au profil [`00-gouvernance.md`](00-gouvernance.md) §0.5 (`has_cognitive_components: false`), **aucun agent autonome ni composant cognitif n'intervient au runtime** (`INV-06`).

---

## 2.1. Diagramme de contexte système

**Synthèse exécutive.** À l'échelle C4 Niveau 1, la plateforme `Fib` expose trois points d'interaction humaine (opérateur/chercheur en local, auditeur tiers hors-ligne et mainteneur/ingénierie hors runtime) et dialogue avec cinq systèmes externes nettement cloisonnés : le matériel de la station locale souveraine, deux fournisseurs de débordement GPU éphémères strictement opt-in (Google Colab et VMs GPU NVMe OpenSSH), le navigateur hors-ligne exécutant `titancert-wasm`, et les registres externes épinglés sollicités uniquement lors du *build* et du *bootstrap* de vérification formelle.

```plantuml
@startuml
!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Context.puml

LAYOUT_WITH_LEGEND()

title Vue Contextuelle du Système — Plateforme Fib (C4 Niveau 1)

Person(researcher, "Chercheur HPC / Opérateur", "Pilote les calculs exacts F(N), L(N) et pair, compare les moteurs et vérifie TitanCert via FibCockpit (127.0.0.1) ou CLI locale.")
Person_Ext(auditor, "Auditeur tiers / Vérificateur", "Contrôle hors-ligne des certificats TitanCert v1.1/v1.2 et trames binaires .fibc/.lucc sans installer la chaîne de calcul.")
Person(maintainer, "Mainteneur & Ingénierie AI-DLC (HITL)", "Gouverne le monorepo, exécute les portes locales (make check) et les preuves formelles Z3/TLA+ hors runtime ; zéro agent autonome au runtime.")

System(fib_platform, "Plateforme Fib (agbruneau/Fibonacci)", "Fédération boîte noire de 4 modules Go 1.26.1 (CPU/FibCalc v6.0.0, GPU/FibTitan, Colab/FibColab v1.0.0, Cockpit/FibCockpit v1.3), workers C++20/CUDA, titancert-wasm et gouvernance scripts/ + formal/. 100 % déterministe, 0 CU / 0 USD par défaut.")

System_Ext(local_hw, "Station locale souveraine (Windows 11 + WSL2 / Linux + GPU NVIDIA)", "CPU x86_64/arm64, RAM DDR5, GPU NVIDIA CUDA (WDDM sm_80..sm_120 ou Linux), NTFS os.Root et volume ext4 VHDX SparseFile.")
System_Ext(colab_cloud, "Google Colab (Cloud GPU éphémère opt-in)", "VMs Ubuntu 24.04 (T4/L4/A100/H100/G4/CPU, <= 50 m) via google-colab-cli >= 0.8.1 et ADC 4 scopes ; double barrière CU et baux leases.json.")
System_Ext(ssh_cloud, "VMs GPU NVMe tierces (OpenSSH opt-in)", "Hôtes Linux x86_64/aarch64 dédiés (Profil B >= 1 To, <= 12 h/24 h) via OpenSSH durci ; double barrière USD/h et résiliation manuelle fournisseur.")
System_Ext(wasm_browser, "Navigateur Web hors-ligne (Portail WASM)", "Exécute le bundle GPU/build/verifier/ (titancert.wasm) par tranches File.slice() 16 MiB en RAM O(1) ; 0 backend, 0 CDN, 0 télémétrie.")
System_Ext(ext_registries, "Registres externes épinglés (Build & Bootstrap uniquement)", "proxy.golang.org (3 deps CPU/), registre npm/pnpm (build Cockpit/web), images OCI distroless @sha256, GitHub Releases (Z3 5.4.1, tla2tools.jar 1.8.0).")

Rel(researcher, fib_platform, "Pilote les calculs, plans et audits locaux", "HTTP loopback 127.0.0.1 (0 TLS) / fetch() SSE / CLI")
Rel(auditor, wasm_browser, "Inspecte .cert.json, .fibc et .lucc localement", "File API hors-ligne")
Rel(fib_platform, wasm_browser, "Assemble le bundle statique autonome", "GPU/build/verifier/ (wasm32)")
Rel(maintainer, fib_platform, "Développe, audite et prouve les invariants hors runtime", "make check / make verify-formal (0 CU / 0 USD)")
Rel(fib_platform, local_hw, "Exécute calculs RAM/VRAM/NVMe OOC et purge spill D-08", "Appels système OS / wsl.exe / CUDA / ext4")
Rel(fib_platform, colab_cloud, "Déploie, signe (Ed25519 /dev/shm) et libère sur opt-in", "HTTPS/TLS via colab CLI + ADC 4 scopes")
Rel(fib_platform, ssh_cloud, "Déploie, lance campagnes Profil B et purge D-08 sur opt-in", "OpenSSH durci / python3 -I")
Rel(fib_platform, ext_registries, "Récupère dépendances et outils épinglés hors exécution métier", "HTTPS/TLS + vérification SHA-256")

@enduml
```

### Catalogue normatif des acteurs et systèmes périphériques

| Catégorie | Élément | Rôle et interaction avec la plateforme `Fib` | État (courant vs cible) & ancrage |
|---|---|---|---|
| **Acteur humain** | **Chercheur HPC / Opérateur** | Lance des calculs `fib`/`lucas`/`pair`, simule des plans (`plan`/`doctor`), orchestre des comparaisons multi-moteurs dans `FibCockpit` (`127.0.0.1:8787`) ou en CLI, et valide explicitement tout burst cloud opt-in (`ColabConfirmModal` / `--yes-spend-*`). | État courant `[VÉRIFIÉ]` · [`Docs/architecture/system-context.md`](../architecture/system-context.md) |
| **Acteur humain** | **Auditeur tiers / Vérificateur** | Vérifie de façon indépendante l'intégrité d'un certificat `TitanCert v1.1/v1.2` (`8–10 ms`) ou d'une trame `.fibc`/`.lucc` en local dans le navigateur (`GPU/build/verifier/`) ou via `fibcalc -verify` / `fibtitan verify`. | État courant `[VÉRIFIÉ]` · [`Docs/SAD.md`](../SAD.md) §2.1 |
| **Acteur humain** | **Mainteneur & Ingénierie AI-DLC (HITL)** | Maintient le dépôt (`agbruneau`), approuve les ADRs et exécute les portes déterministes (`make check`, `make verify-formal`). Les assistants IA opèrent **uniquement en cycle d'ingénierie** sous contrôle humain HITL et `3` skills formels (`.agents/skills/verify-formal-*`). | État courant `[VÉRIFIÉ]` ; cible multi-rôles voir [`00-gouvernance.md`](00-gouvernance.md) §0.3 · [`Docs/SAD.md`](../SAD.md) §5.2 |
| **Agents autonomes (runtime)** | **Aucun (`has_cognitive_components: false`)** | **Explicitement absent du runtime** (`INV-06`, [`00-gouvernance.md`](00-gouvernance.md) §0.5) : `0` client LLM, `0` pipeline RAG, `0` serveur MCP et `0` magasin vectoriel dans `CPU/`, `GPU/`, `Colab/` et `Cockpit/`. L'exécuteur `remote_agent.py` est strictement déterministe. | État courant et cible `[VÉRIFIÉ]` · [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md) §3 |
| **Système externe** | **Station locale souveraine** | Hôte Windows 11 + WSL2 Ubuntu 24.04 (ou Linux natif `x86_64`/`aarch64`, macOS pour `CPU/`) fournissant CPU, RAM DDR5, GPU NVIDIA CUDA (`sm_80..sm_120`, plafond WDDM `~12,25 GiB`), stockage NTFS confiné `*os.Root` et `ext4` VHDX `SparseFile` (`Profil A ~412 GiB` / `Profil B >= 515 GiB`). | État courant `[MESURÉ]` (`F(500B)` & `F(1T)`, `E-04` clos à `100,19 %`) ; cible `[PROJETÉ]` (`Profil A/B` `F(1,5T)..F(4,39T)`) · [`Docs/architecture/deployment-and-hybrid-cloud.md`](../architecture/deployment-and-hybrid-cloud.md) |
| **Système externe** | **Google Colab (opt-in)** | Service cloud tiers provisionné à la demande par `FibColab v1.0.0` (`--provider colab` via `google-colab-cli >= 0.8.1` + ADC `4` scopes), borné à `--timeout <= 50 m`, `--keep-session`+`--ttl`, `N < 2T` et `--max-cu` (`10,0` défaut / `50,0` max), avec libération automatique `SessionLease` (`< 30 s`). | État courant `[MESURÉ]` (`F(10B)` `0,04 CU`) · [`Colab/README.md`](../../Colab/README.md), [`Colab/docs/OPERATIONS.md`](../../Colab/docs/OPERATIONS.md) |
| **Système externe** | **VMs GPU NVMe tierces (OpenSSH opt-in)** | Hôtes Linux `x86_64`/`aarch64` accessibles par OpenSSH durci (`--provider ssh`, sans API cloud fournisseur, refus *fail-closed* CUDA sur `aarch64`), bornés à `--max-usd` (`5,00` défaut / `100,0` max), `--timeout <= 12 h`/palier et `--campaign-timeout <= 24 h`, ciblant les campagnes `Profil B >= 1 To` (`teardown_notice` d'arrêt manuel). | État courant livré `[VÉRIFIÉ]` ; tir `Profil B` `[PROJETÉ]` · [`Colab/README.md`](../../Colab/README.md), [`Colab/docs/OPERATIONS.md`](../../Colab/docs/OPERATIONS.md) |
| **Système externe** | **Navigateur Web hors-ligne (WASM)** | Environnement d'exécution client (`Chromium`, `Edge`, `Firefox`, etc.) exécutant `GPU/build/verifier/` (`titancert.wasm`) sans serveur distant, sans CDN et sans requête externe (`Playwright 5/5`). | État courant `[VÉRIFIÉ]` · [`README.md`](../../README.md) |
| **Système externe** | **Registres externes épinglés (Build/Bootstrap)** | Sources sollicitées **hors chemin d'exécution métier** : `3` deps Go directes `CPU/`, outils `*/scripts/tools.env`, paquets `Cockpit/web/package.json` au build, images OCI `@sha256` (`CPU/Dockerfile`) et binaires formels SHA-256 (`formal/tools.env`). | État courant `[VÉRIFIÉ]` · [`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md) §1 |

---

## 2.2. Cartographie des contextes bornés (*Context Map* DDD) et propriété

**Synthèse exécutive.** L'architecture logique du monorepo se découpe en **cinq contextes bornés (*Bounded Contexts*)** : quatre contextes applicatifs runtime strictement isolés au niveau compilation Go (`0` import Go croisé, [`ADR-001`](../adr/README.md#adr-001--monorepo-à-4-modules-go-isolés-en-boîte-noire-et-bijection-dag), `INV-04`) et un cinquième contexte transversal de gouvernance exécutable et de preuves formelles (`scripts/` et `formal/`). Les échanges inter-contextes reposent exclusivement sur un langage publié immuable (*Published Language*) et des couches anticorruption (*ACL*) boîte noire.

```mermaid
flowchart LR
    BC1["BC-01 : Calcul CPU en mémoire (CPU/ FibCalc v6.0.0 — DAG 9/7)"]
    BC2["BC-02 : Calcul GPU/OOC & WASM (GPU/ FibTitan — DAG 11/13/4)"]
    BC3["BC-03 : Orchestration Cloud & FinOps (Colab/ FibColab v1.0.0 — DAG 9/10/5)"]
    BC4["BC-04 : Cockpit Web & Ordonnancement (Cockpit/ FibCockpit v1.3 — DAG 10/22/2)"]
    BC5["BC-05 : Gouvernance Policy-as-Code & Preuves (scripts/ et formal/)"]
    EXT_CLD["Systèmes externes : Google Colab & VMs SSH (opt-in)"]
    EXT_UI["Clients locaux : Navigateur SPA & Portail WASM"]

    BC1 <-->|"Separate Ways (0 import Go) + Published Language (FIBC/LUCC/TitanCert)"| BC2
    BC4 -->|"Customer-Supplier + ACL boîte noire (adapters, exitnorm, wsl_supervisor)"| BC1
    BC4 -->|"Customer-Supplier + ACL boîte noire (adapters, exitnorm, wsl_supervisor)"| BC2
    BC4 -->|"Customer-Supplier + ACL boîte noire (adapters, double barrière CU/USD)"| BC3
    BC3 -->|"Customer-Supplier + Published Language (cross-build & CompareCerts)"| BC1
    BC3 -->|"Customer-Supplier + Published Language (cross-build & engines.tar.gz)"| BC2
    BC3 -->|"ACL transport (colabcli, OpenSSH durci, remote_agent.py)"| EXT_CLD
    BC4 -->|"Open Host Service (22 routes /api/v1/* + fetch SSE BigInt)"| EXT_UI
    BC2 -->|"Open Host Service statique (titancert-wasm 4 exports JS)"| EXT_UI
    BC5 -.->|"Autorité Policy-as-Code (DAG, AST SHA-256, Z3, TLA+, mutations)"| BC1
    BC5 -.->|"Autorité Policy-as-Code (DAG, AST SHA-256, interop, WASM)"| BC2
    BC5 -.->|"Autorité Policy-as-Code (DAG, ZeroCUAutomatedGates, py_compile)"| BC3
    BC5 -.->|"Autorité Policy-as-Code (DAG, TLA+ Scheduler/Supervision, E2E)"| BC4
```

### Inventaire normatif des contextes bornés et propriété

[À_VALIDER: Architecture / Gouvernance | Découpage en 5 contextes bornés (4 contextes applicatifs runtime isolés sans import Go croisé + 1 contexte transversal de gouvernance et preuves formelles) aligné sur ADR-001]

| ID | Contexte borné | Périmètre dépôt & bijection DAG (`[VÉRIFIÉ]`) | Responsabilité métier / langage ubiquitaire cœur | Propriétaire courant (état transitoire) | Propriétaire cible (organisationnel) |
|---|---|---|---|---|---|
| `BC-01` | **Calcul CPU en mémoire** ([`13`](13-moteurs-calcul-fibonacci.md#132-moteur-cpu--fibcalc-v600--du-code-go-pur-au-silicium-asm)) | `CPU/` (`github.com/agbruneau/Fib/CPU`, DAG `9/7`, `3` deps Go directes) | Arithmétique `[]uint64` sans état global (`fast`, `matrix`, `all`), 3 paliers (Karatsuba → Fermat `704` → NTT `3×64`), PGO, émission/vérification `FIBC`/`LUCC`/`TitanCert`. | André-Guy Bruneau (`agbruneau`) `[VÉRIFIÉ]` | [À_ENTRER: equipe_proprietaire_cible_moteurs_calcul_BC01_BC02] |
| `BC-02` | **Calcul GPU, Out-of-Core & Vérification WASM** ([`13`](13-moteurs-calcul-fibonacci.md#133-moteur-gpu--fibtitan--du-registre-64-bits-à-lout-of-core-nvme)) | `GPU/` (`github.com/agbruneau/Fib/GPU`, DAG `11/13/4`, `0-dep` Go/C++) | Routage $\mathcal{R}_0..\mathcal{R}_3$, `Milestone DAG`, workers natifs C++20/CUDA (`12` kernels `0` spill), `SlabFile` OOC (`D-08`, `PUNCH_HOLE`), checkpoints `fibtitan-ckpt-v1`, `campaign`, vérificateur public `titancert-wasm`. | André-Guy Bruneau (`agbruneau`) `[VÉRIFIÉ]` | Rattaché au même propriétaire cible que `BC-01` (moteurs de calcul) |
| `BC-03` | **Orchestration Cloud & FinOps** | `Colab/` (`github.com/agbruneau/Fib/Colab`, DAG `9/10/5`, `0-dep` Go) | Planification hors-ligne `0 CU`, garde budgétaire `CU`/`USD`, cross-compilation `linux/{amd64,arm64}`, `SessionLease`/`leases.json`, signature Ed25519 en `/dev/shm`, `cross-verify` et `campaign --provider ssh`. | André-Guy Bruneau (`agbruneau`) `[VÉRIFIÉ]` | [À_ENTRER: equipe_proprietaire_cible_orchestration_cloud_et_cockpit_BC03_BC04] |
| `BC-04` | **Cockpit Web Local & Ordonnancement** | `Cockpit/` (`github.com/agbruneau/Fib/Cockpit`, DAG `10/22/2`, `0-dep` Go + SPA React `19`) | Serveur HTTP loopback (`22` routes `/api/v1/*`, `fetch()` SSE `<= 5 Hz`), ordonnanceur FIFO à cloisons `CockpitScheduler`, confinement `6+1` `*os.Root`, historique `jobs.jsonl`, UI `7` vues WCAG AAA et `MerkleProofTree`. | André-Guy Bruneau (`agbruneau`) `[VÉRIFIÉ]` | Rattaché au même propriétaire cible que `BC-03` (orchestration et interface) |
| `BC-05` | **Gouvernance Exécutable & Preuves Formelles** | `scripts/`, `formal/`, `.agents/skills/verify-formal-*`, `Docs/` | Portes locales `0 CU / 0 USD`, contrôle AST doc↔code (`verify_docs.go` `7/7`), invariants (`verify_invariants.go`), interopérabilité croisée, preuves `Z3 5.4.1` (`55/55` `unsat`), `TLA+ TLC 1.8.0` (`3` modèles) et `14/14` mutations `-overlay`. | André-Guy Bruneau (`agbruneau`) `[VÉRIFIÉ]` | [À_ENTRER: equipe_proprietaire_cible_plateforme_qualite_et_preuves_formelles_BC05] |

### Matrice des relations DDD (*Context Map*)

| Relation (`Amont → Aval` ou `Pair ↔ Pair`) | Patron DDD retenu | Contrat / Mécanisme concret dans le dépôt | Garde mécanique vérifiée |
|---|---|---|---|
| `BC-01 (CPU)` ↔ `BC-02 (GPU)` | ***Separate Ways* + *Published Language*** | Isolation totale de compilation (`0` import Go partagé) compensée par un langage publié identique octet par octet (`FIBC`/`LUCC` v1, `sci61`, `TitanCert v1/v1.1/v1.2`, `error_code`). | `NoNeighborInternalImports`, Règles 1 & 7 de [`scripts/verify_docs.go`](../../scripts/verify_docs.go) (`34` fonctions AST SHA-256), `test-interop` |
| `BC-01 / BC-02 / BC-03` → `BC-04 (Cockpit)` | ***Customer-Supplier* + *Anti-Corruption Layer (ACL)*** | `Cockpit/internal/adapters/` encapsule l'invocation boîte noire sans shell des `3` CLIs, traduit leurs codes de sortie hétérogènes via `exitnorm.go` vers les `16` `error_code` canoniques et isole Windows/WSL2 via `wsl_supervisor.py` et `BuildSanitizedEnv`. | `SEC-EXEC-01`, `FuzzNormalizeExitCode`, Règle 7c (`error_code` 5 voies), `ProcessSupervision.tla` |
| `BC-01 / BC-02` → `BC-03 (Colab)` | ***Customer-Supplier* + *Published Language* + *ACL*** | `Colab/internal/bundle/` cross-compile `CPU/` et `GPU/` en boîte noire, orchestre la comparaison `TitanCert` (`-compare-cert`) et normalise les statuts/sorties distantes via `Colab/internal/orchestrator/exitnorm.go` (`ARC-07`). | `NoNeighborModuleImports`, `ZeroCUAutomatedGates`, suite E2E locale `0 CU` |
| `Google Colab / VMs SSH` → `BC-03 (Colab)` | ***Anti-Corruption Layer (ACL)*** | `Colab/internal/colabcli/` (`client.go`, `ssh_client.go`, `leases.go`, `remote_agent.py`) absorbe les aléas externes (HTTP `503`, timeouts proxy `60 m`, formats CLI `google-colab-cli`, architectures `x86_64`/`aarch64`, backend I/O) derrière un protocole JSON borné par sentinelles. | Tests unitaires `FakeClient`, garde `py_compile`, validation regex anti-injection `-` |
| `BC-04 (Cockpit)` → Navigateur SPA | ***Open Host Service (OHS)* + *Published Language*** | API HTTP/JSON locale versionnée (`/api/v1/*`, `22` routes) + flux `fetch()` SSE à schémas stricts (`uint64 -> string` / `BigInt`, `DisallowUnknownFields`, `16` `error_code`). | Tests API Go + Vitest `57/57` + Playwright `10/10` |
| `BC-02 (titancert-wasm)` → Auditeur hors-ligne | ***Open Host Service (OHS)* statique** | Module `wasm32` exposant `4` fonctions JS stables (`verifyCertJSON`, `compareCertsJSON`, `newFrameVerifier`, `verifyMerkleInclusionJSON`) sur le *Published Language* `FIBC`/`LUCC`/`TitanCert`. | `test-wasm-verifier` (`tsc --checkJs` + Playwright `5/5`, `0` requête externe) |
| `BC-05 (Gouvernance)` → `BC-01..BC-04` | **Autorité *Policy-as-Code* (*Conformist* contraint)** | Impose mécaniquement aux `4` contextes la conformité DAG, la parité contractuelle, la sécurité statique et les théorèmes formels `Z3`/`TLA+` avant toute intégration. | `scripts/check.{ps1,sh}`, `verify_docs.go` (`--self-test`), `verify_invariants.go` (`--self-test`), `make verify-formal`, `14/14` mutations |

---

## 2.3. Inventaire normatif des flux externes, protocoles macroscopiques et frontières de confiance (*Trust Boundaries*)

**Synthèse exécutive.** Tous les échanges entre la plateforme `Fib` et son environnement sont répertoriés en **neuf flux normalisés (`FLX-01` à `FLX-09`)** traversant **trois frontières de confiance (`TB-1`, `TB-2`, `TB-3`)** ancrées dans [`Docs/architecture/security-and-governance.md`](../architecture/security-and-governance.md). Aucun flux réseau sortant n'est ouvert par défaut (`QAS-08`, `INV-08`).

### Inventaire normatif des flux externes (`FLX-01` à `FLX-09`)

| ID | Source → Destination | Protocole macroscopique & transport | Données échangées & bornes vérifiées | Frontière(s) | Contrôles déterministes & menaces couvertes |
|---|---|---|---|---|---|
| `FLX-01` | Navigateur local ↔ `FibCockpit` (`Cockpit/`) | **HTTP/1.1 loopback strict** (`127.0.0.1:8787`, `localhost` ou `[::1]`, **`0` TLS** sur loopback) : `21` routes REST JSON + `1` flux `fetch()` SSE (`GET /api/v1/events`, `<= 5 Hz`, heartbeat `15 s`) | Requêtes plan/jobs/verify (`<= 1 MiB`), DTOs `uint64 -> string` (`BigInt`), jeton `X-Cockpit-Token` 256 bits, tickets téléchargement `30 s` (`max 1 024`), rejeu `Last-Event-ID` (`256` événements) | `TB-1` | `SEC-CKP-01` (`ValidateLoopbackAddr`), `Host` exact, `CrossOriginProtection`, `Origin` (`http`), `Sec-Fetch-Site`, CSP `'self'`, `0` cookie, `0` `EventSource`, `0` CDN (`INV-10`, `THR-01`, `THR-06`, `THR-08`) |
| `FLX-02` | Chercheur / Opérateur → CLIs (`fibcalc`, `fibtitan`, `fibcolab`) | **Invocation OS directe** (`argv`, `stdin`/`stdout`/`stderr`, codes de sortie POSIX et `ARC-07`) | Indice $N$, `--sequence`, options CLI, JSON `-machine` / `--json`, flux progression `stderr` `[worker]` | `TB-2` | Parseurs stricts, zéro shell (`SEC-EXEC-01`), `BuildSanitizedEnv`, normalisation `exitnorm.go` (`INV-09`, `INV-11`, `THR-02`, `THR-10`) |
| `FLX-03` | Hôte Windows 11 (`Cockpit/` / `Colab/`) ↔ WSL2 Ubuntu 24.04 | **Pont `wsl.exe -e` direct sans shell** (`stdio` pipes + `WSLENV`) vers `wsl_supervisor.py`, `fibtitan-{cpu,cuda}` ou `colab` CLI | Commandes workers/checkpoints, flux `stderr` `[worker]`, signaux de terminaison coopérative (`--grace-seconds 5.0` + marge `3 s`) | `TB-2` | `SEC-EXEC-01`, Windows Nested Job Objects (`procSetInformationJobObject`), `os.setsid()`, watchdog EOF `stdin`, anti-symlink `realpath`/`commonpath` (`INV-09`, `INV-11`, `THR-02`, `THR-03`, `THR-10`) |
| `FLX-04` | Moteurs locaux (`CPU/`, `GPU/`, `Cockpit/`) ↔ Stockage local (NTFS / `ext4` VHDX) & GPU NVIDIA | **Appels système Win32/POSIX**, IPC `stdin`/`stdout` JSONL v4 (`MaxLineBytes = 4 096 o`, `stderr <= 64 KiB`), CUDA WDDM/Linux, `SlabFile` 3 étages (`io_uring_direct` → `pread_pool_direct` `O_DIRECT` → `buffered_fadvise`) | Trames opt-in `.fibc`/`.lucc` (`24 + 8L` o), `TitanCert` (`<= 4–6 KiB`), dalles OOC temporaires (`PUNCH_HOLE`), checkpoints `fibtitan-ckpt-v1`, `history/jobs.jsonl` (`0600`), `leases.json` (`0600`) | `TB-2`, `TB-3` | `6+1` `*os.Root` + `Lstat`, `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`, rejet `FAT32`/`vfat`/`fuse.drivefs`, purge `D-08` (`0 o` résiduel), `--max-tbw-gib 2500`, `Commit-Then-Challenge` (`INV-03`, `INV-07`, `INV-09`, `THR-03`, `THR-05`, `THR-09`) |
| `FLX-05` | `FibColab` (`--provider colab`, **opt-in**) ↔ Google Colab (VM Ubuntu 24.04) | **HTTPS/TLS** via `google-colab-cli >= 0.8.1` authentifié par Google Cloud ADC (`4` scopes : `openid`, `cloud-platform`, `userinfo.email`, `colaboratory`) | Sortant : binaires cross-compilés `linux/amd64`, `engines.tar.gz`, `remote_agent.py`, $N$, graine Ed25519 en RAM `/dev/shm` (`0600`, `0` `colab upload`). Entrant : `TitanCert` (`<= 6 KiB`, plafond `--max-pull-bytes 64 MiB`, `0` `.fibc` par défaut) | `TB-2`, `TB-3` | Double barrière `--yes-spend-cu` / `ColabConfirmModal`, `--max-cu` (`10,0` défaut / `50,0` max), `--timeout <= 50 m`, `SessionLease` + `leases.json` + `StopSession` (`3` tentatives), `shred` `/dev/shm`, purge `D-08`, `CompareCerts` local (`INV-08`, `INV-10`, `THR-04`, `THR-05`, `THR-07`) |
| `FLX-06` | `FibColab v1.0.0` (`--provider ssh`, **opt-in**) ↔ VM GPU NVMe tierce (`x86_64`/`aarch64`) | **OpenSSH durci (TCP/22 ou port `-p`)** sans shell local (`-F none`, `-T`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ClearAllForwardings=yes`, `ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`, `PermitLocalCommand=no`, `--`) vers `/usr/bin/python3 -I -c` | Sortant : binaires `linux/{amd64,arm64}` (refus *fail-closed* CUDA `aarch64`), `engines.tar.gz`, `remote_agent.py` (sentinelles `FIBCOLAB_AGENT_BEGIN_7F3A`/`END_7F3A` + `AgentSpec.Nonce`), $N$, graine Ed25519 `/dev/shm` (`dir_fd`+`O_NOFOLLOW` `0600`). Entrant : `campaign_report.json` + `TitanCert` (`<= 6 KiB`, `0` `.fibc`/`.lucc` WAN) | `TB-2`, `TB-3` | Double barrière `--yes-spend-usd`, `--hourly-rate-usd > 0`, `--max-usd` (`5,00` défaut / `100,0` max), `--timeout <= 12 h` / `--campaign-timeout <= 24 h`, rejet préfixe `-`, purge `/dev/shm` (`shred_file` `64 KiB`) + `D-08`, avis manuel `teardown_notice` (`INV-08`, `INV-09`, `INV-10`, `THR-02`, `THR-04`, `THR-05`, `THR-07`) |
| `FLX-07` | Auditeur tiers ↔ Portail WebAssembly (`GPU/build/verifier/`) | **API navigateur locale `File.slice()`** (`16 MiB` par tranche, RAM $O(1)$) vers `titancert.wasm` (`wasm32`) — **`0` flux réseau** | Fichiers locaux `.cert.json`, `.fibc`, `.lucc` ; rapports JSON de vérification et preuves Merkle | `TB-1`, `TB-3` | `0` serveur backend, `0` CDN, `0` requête externe (`Playwright 5/5`), statuts honnêtes `SEC-CERT-01` (`INV-03`, `INV-05`, `THR-05`, `THR-06`, `THR-08`) |
| `FLX-08` | Poste de *build* / Mainteneur → Registres externes (**hors runtime**) | **HTTPS/TLS** (`go`, `pnpm`, `docker build`, `formal/scripts/bootstrap.{ps1,sh}`) | `3` deps Go `CPU/`, outils `*/scripts/tools.env`, paquets `Cockpit/web/package.json` (`--frozen-lockfile`), images OCI `@sha256` (`CPU/Dockerfile`), `Z3 5.4.1` & `tla2tools.jar 1.8.0` | `TB-2` | Politique `0-dep` Go sur `GPU`/`Colab`/`Cockpit`, digests SHA-256 vérifiés (`formal/tools.env`, `CPU/Dockerfile`), `govulncheck` (`0` CVE), `0` dépendance réseau au runtime (`INV-05`, `THR-08`) |
| `FLX-09` | Station Windows (`scripts/campaign-win.ps1`) → Contrôleur NVMe local (**opt-in campagne**) | **CLI locale lecture seule** (`smartctl -j -A` + `fsutil sparse queryflag`) | Télémétrie SMART SSD (`Data Units Written`, santé NVMe) et statut `SparseFile` / taille VHDX à `t + 5 s` | `TB-2` | Strictement local (`0 CU`), couplé aux garde-fous `--max-tbw-gib` et `reclaim_ratio >= 0,90` (`INV-07`, `THR-09`) |

### Synthèse des trois frontières de confiance (*Trust Boundaries*)

Ancrées sur [`Docs/architecture/security-and-governance.md`](../architecture/security-and-governance.md) et [`Docs/QUALITY_PILLARS.md`](../QUALITY_PILLARS.md) §2 :

| ID | Frontière de confiance | Périmètre et rupture de privilège | Flux concernés | Menaces STRIDE & Invariants verrouillés |
|---|---|---|---|---|
| `TB-1` | **Frontière 1 — Navigateur / Loopback HTTP** | Sépare l'environnement non fiable des onglets navigateur tiers du serveur local privilégié `cockpit.exe` (`127.0.0.1`, `0` TLS) et du portail statique WASM. | `FLX-01`, `FLX-07` | `THR-01`, `THR-06`, `THR-08` · `INV-01`, `INV-05`, `INV-10` |
| `TB-2` | **Frontière 2 — Exécution OS, Stockage & FinOps** | Sépare le plan de contrôle (`Cockpit/`, `Colab/`, CLIs) des sous-processus natifs Windows/WSL2, du système de fichiers hôte/VHDX, des registres de *build* et des engagements budgétaires cloud (`CU`/`USD`). | `FLX-02`, `FLX-03`, `FLX-04`, `FLX-05`, `FLX-06`, `FLX-08`, `FLX-09` | `THR-02`, `THR-03`, `THR-04`, `THR-08`, `THR-09`, `THR-10` · `INV-07`, `INV-08`, `INV-09`, `INV-11` |
| `TB-3` | **Frontière 3 — Preuve Cryptographique & VM Distante** | Sépare la vérification d'intégrité locale faisant autorité (`CPU/internal/cert`, `GPU/internal/oracle`, `titancert-wasm`) des workers natifs C++20/CUDA et des VMs cloud distantes considérés comme **non fiables par défaut** (*untrusted compute*). | `FLX-04`, `FLX-05`, `FLX-06`, `FLX-07` | `THR-05`, `THR-07` · `INV-02`, `INV-03`, `INV-10` |

- **Filtrage réseau et règles pare-feu en contexte d'entreprise** : [À_VALIDER: Sécurité / Réseau | En usage poste individuel, la plateforme fonctionne à 0 flux sortant par défaut et ne requiert que HTTPS/443 (Google Colab ADC opt-in et registres de build épinglés) et TCP/22 (OpenSSH opt-in --provider ssh) ; valider la matrice pare-feu, le proxy sortant et les listes blanches FQDN avant tout déploiement sur un réseau d'entreprise filtré].
