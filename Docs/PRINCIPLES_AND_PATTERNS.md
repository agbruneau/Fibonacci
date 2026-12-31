# Principes d'architecture et patrons de conception — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 3** (*Principles of Solution Architecture Design*), **Chapitres 2, 4 & 8** (*Generative & Agentic AI Architectures and Design Patterns*), **Chapitre 6** (*Solution Architecture Design Patterns*) et **Chapitre 7** (*Cloud-Native Architecture Design Patterns*).

---

## 1. Principes directeurs d'architecture (Chapitre 3)

La conception globale du monorepo `agbruneau/Fibonacci` traduit dix principes fondamentaux d'architecture de solution en invariants vérifiés mécaniquement :

| Principe (ch. 3) | Traduction concrète dans la plateforme `Fib` | Vérification mécanique |
|---|---|---|
| **Découplage lâche (*Think loose coupling*)** | Fédération de **4 modules Go autonomes** (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) communiquant exclusivement en boîte noire (CLI, JSONL v4, fichiers binaires/JSON), avec **zéro import Go croisé**. | Garde AST `NoNeighborInternalImports` / `NoNeighborModuleImports` ([`scripts/verify_invariants.go`](../scripts/verify_invariants.go)) |
| **Conception pilotée par les contrats et les données (*Data-driven design*)** | Trames canoniques little-endian `"FIBC"` v1 et `"LUCC"` v1 (`24 + 8L` octets), attestation `TitanCert v1.1/v1.2` (`37` champs) et taxonomie `error_code` faisant foi à travers tous les langages (Go, C++20, CUDA, TypeScript, Python). | Règle 7 de [`scripts/verify_docs.go`](../scripts/verify_docs.go) + [`scripts/test-interop.ps1`](../scripts/test-interop.ps1) |
| **Immuabilité et absence d'état global (*Immutable & stateless design*)** | Zéro état global métier dans `CPU/` (`*arith.Engine` et `*fib.Runner` scopés à l'instance, [`ADR-0019`](../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md)), assets SPA immuables embarqués via `//go:embed`, conteneur distroless reproductible (`SOURCE_DATE_EPOCH`). | Garde `NoBusinessInitAndGlobalSync` ([`CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go)) |
| **Conception pour la performance (*Design for performance*)** | Routage adaptatif multi-paliers évitant tout surcoût fixe à petite échelle (`< 1 ms` en registres `uint64`) et saturant les unités vectorielles/GPU/NVMe à grande échelle (`0` conversion base 10, `sci61` en $O(1)$). | Baselines `benchstat`, garde `0` spill PTX (`300/300`) et garde `0 zmm` |
| **Tolérance aux pannes et résilience (*Fault-tolerant & resilient*)** | Pré-vol *fail-closed* avant toute allocation lourde ou dépense cloud, écritures atomiques (`Sync` + `Rename`), checkpoints Out-of-Core signés (`--resume`) et baux persistants anti-orphelins (`leases.json`). | Contrats `m2_ooc_test.go`, modèles `TLA+` (`formal/tla/`) |
| **Sécurité omniprésente (*Add security everywhere*)** | Loopback `127.0.0.1` strict, authentification CSPRNG temps constant, confinement `*os.Root`, exécution sans shell (`SEC-EXEC-01`) et protocole cryptographique `Commit-Then-Challenge`. | Suites unitaires sécurité, `gosec`, `govulncheck`, Playwright CSP |
| **Utilisabilité et accessibilité (*Usable & accessible*)** | Salle de contrôle Web WCAG 2.1 AA/AAA (`dark` `> 17:1`, `high-contrast` `21:1`, `forced-colors`, navigation clavier, `aria-live`) et CLI prévisibles à codes de sortie normalisés. | Vitest (`57/57`) et Playwright E2E (`10/10` + WASM `5/5`) |
| **Portabilité et interopérabilité (*Interoperable & portable*)** | Représentation unifiée `[]uint64` (`limbBits = 64` même en 32 bits), replis `purego` et CPU C++20 (`x86_64`/`aarch64`), chaîne I/O Linux à 3 étages et vérificateur universel WebAssembly. | `6` cibles cross-build `CPU/`, portes Windows 11 & Linux/WSL2 |
| **Automatisation intégrale (*Apply automation everywhere*)** | Portes qualité déterministes en une commande (`make check`, `make verify-formal`), harnais de campagne `fibtitan campaign` et tests de mutation automatisés. | [`Makefile`](../Makefile), [`scripts/check.ps1`](../scripts/check.ps1), [`formal/scripts/verify-formal.ps1`](../formal/scripts/verify-formal.ps1) |
| **Dépassement des contraintes (*Overcoming constraints*)** | Contournement du plafond `16 GiB` VRAM WDDM (`~12,25 GiB` utiles) et du disque local `~412 GiB` par `GPU-Garner`, `PUNCH_HOLE`, modes compacts (`NTT Compact`, `SB2x2`) et purge `D-08`. | Jalons vérifiés `F(100B)` Compact (`28,34 GiB`) et `F(500B)` OOC (`0 o` résiduel) |

---

## 2. Patrons d'architecture de solution et cloud-native (Chapitres 6 & 7)

### 2.1 Clean Architecture à graphes d'imports bijectifs (Ch. 6)

Plutôt qu'une architecture en couches permissive sujette à l'érosion structurelle, chacun des quatre modules Go encode son graphe orienté acyclique (DAG) comme une **bijection exacte** dans `internal/arch_test.go` : toute arête non autorisée **comme toute arête déclarée devenue inutilisée** fait échouer la compilation de test (`CPU` `9/7`, `GPU` `11/13/4`, `Colab` `9/10/5`, `Cockpit` `10/22/2`). Les feuilles métier (`arith`, `fibc`, `dag`, `oracle`, `sysinfo`, `budget`, `remoteprobe`, `domain`, `webui`) n'ont aucune dépendance interne montante.

### 2.2 Patron Bulkhead — Cloisonnement des ressources concurrentes (Ch. 6)

Dans `FibCockpit` ([`Cockpit/internal/scheduler/scheduler.go`](../Cockpit/internal/scheduler/scheduler.go)), l'ordonnanceur protège la station locale contre l'épuisement croisé de VRAM, de RAM ou le verrouillage de binaires `.exe` sous Windows grâce à quatre cloisons ordonnées sans interblocage (prouvées sans *deadlock* par [`formal/tla/CockpitScheduler.tla`](../formal/tla/CockpitScheduler.tla) sur `35 364` états) :
1. `engineBuildMu` (`RWMutex` : lecture partagée pour les calculs, écriture exclusive lors d'une recompilation locale) ;
2. `heavyLocalSem` (sérialise les calculs locaux dépassant `N > 50M`) ;
3. `gpuLocalSem` (protège l'accès exclusif au GPU local WDDM) ;
4. `colabSem` (borne les sessions distantes concurrentes).

### 2.3 Patron Circuit Breaker *Fail-Closed* (Ch. 6)

Cinq coupe-circuits préventifs interrompent l'exécution **avant** tout dommage matériel ou financier :
- **Coupe-circuit RAM & VRAM** : `fib.CanCalculate` (`CPU/`) et `sysinfo.PlanExecution` (`GPU/`) refusent tout indice excédant `RAMAvail - 6 GiB` ou basculent automatiquement en mode Compact.
- **Coupe-circuit disque & VHDX** : sous WSL2, `min(statfs(spillDir), statfs("/mnt/c")) - 35 GiB` bloque la saturation de l'hôte Windows `C:` et rejette `FAT32`/`vfat`/Google Drive (`ExitRuntimeIO = 4`).
- **Coupe-circuit d'endurance SSD (TBW)** : `fibtitan campaign` coupe la campagne dès que la projection ou le cumul `SlabDiskTracker::total_write_bytes` dépasse `--max-tbw-gib` (défaut `2500 GiB`) ou que le débit NVMe tombe sous `3,0 Go/s`.
- **Coupe-circuit FinOps (`0 CU / 0 USD`)** : rejet immédiat (`ExitUsage = 2` / `HTTP 400`) en l'absence de consentement explicite ou si `EstimatedMaxCU > --max-cu` / `EstimatedMaxUSD > --max-usd`.

### 2.4 Patrons Pipes-and-Filters, Streaming $O(1)$ et Événementiel (Ch. 7)

- **Streaming binaire et Merkle en une passe** : les trames `.fibc`/`.lucc` de plusieurs dizaines de gigaoctets sont émises, hachées en arbre de Merkle RFC 6962 (`16 MiB`) et vérifiées (en CLI comme dans le navigateur via `File.slice()`) en mémoire constante $O(1)$.
- **Télémétrie réactive par `fetch()` SSE** : les workers émettent des lignes normalisées `[worker]` sur `stderr`, agrégées et amorties à `<= 5 Hz` (`>= 200 ms`) par `SSEHub` vers l'interface Web via `ReadableStream` authentifié par en-tête `X-Cockpit-Token` (évitant les limitations de sécurité d'`EventSource` qui interdirait les en-têtes personnalisés).
- **Fan-out / Fan-in de vérification croisée** : `StudioView` (`Cockpit/`) et `fibcolab cross-verify` distribuent un même indice $N$ sur plusieurs moteurs indépendants puis convergent vers `CompareCerts` (`CERT_COMPARE: MATCH`).

### 2.5 Runtime Edge WebAssembly & Conteneur Distroless Immuable (Ch. 6, 7 & 8)

- **Vérification publique décentralisée (`titancert-wasm`)** : en compilant les feuilles pures `internal/fibc` et `internal/oracle` vers `wasm32`, la vérification cryptographique s'exécute directement au bord (*edge/browser runtime*) sans aucun serveur backend, coût d'hébergement ni risque d'exfiltration.
- **Conteneur minimaliste reproductible ([`CPU/Dockerfile`](../CPU/Dockerfile))** : construction multi-étages `CGO_ENABLED=0 -pgo=auto -trimpath -buildvcs=false` vers une image `distroless` sans shell ni gestionnaire de paquets, exécutée sous `nonroot:nonroot`.

---

## 3. Positionnement face aux architectures GenAI et Agentic AI (Chapitres 2, 4 & 8)

Le *Solutions Architect's Handbook (4e éd.)* insiste au chapitre 2 et au chapitre 4 (*How to select the right architecture type*, p. 159) sur une règle cardinale : **ne jamais introduire un agent probabiliste là où un algorithme déterministe résout le problème avec une exactitude garantie, une latence prévisible et un coût nul**.

| Dimension architecturale | Runtime applicatif `Fib` (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) | Flux d'ingénierie et de vérification du dépôt (AI-DLC, ch. 14 & 17) |
|---|---|---|
| **Paradigme retenu** | **100 % algorithmique et cryptographique déterministe** (`0` LLM, `0` RAG, `0` dépendance modèle) | **Assistants d'ingénierie gouvernés par des skills et des portes mécaniques (HITL)** |
| **Patrons du ch. 8 appliqués à l'ingénierie** | Sans objet au runtime | *Agent skills model* ([`.agents/skills/verify-formal-*`](../.agents/skills/verify-formal-arith/SKILL.md)), *Policy guardrails* (`verify_invariants.go`, `verify_docs.go`), *Evaluation loop* (`make verify-formal`, `14` mutations), *Human-in-the-loop (HITL)* |
| **Anti-patrons évités (ch. 6, 7 & 8)** | Évite le monolithe couplé (*Big Ball of Mud*), l'état global partagé, la conversion base 10 quadratique et les dépendances transitives opaques | Évite le *Prompt-only governance* (remplacé par des gardes AST/SMT/TLA+ exécutables), le *No evaluation loop* et l'accès direct non gardé aux actions destructrices |
