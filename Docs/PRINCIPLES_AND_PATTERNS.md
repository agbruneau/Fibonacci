# Principes d'architecture et patrons de conception — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 3** (*Principles of Solution Architecture Design*), **Chapitres 2, 4 & 8** (*Generative & Agentic AI Architectures and Design Patterns*), **Chapitre 6** (*Solution Architecture Design Patterns*) et **Chapitre 7** (*Cloud-Native Architecture Design Patterns*).

---

## 1. Principes directeurs d'architecture (Chapitre 3)

La conception globale du monorepo `agbruneau/Fibonacci` traduit dix principes fondamentaux d'architecture de solution en invariants vérifiés mécaniquement :

| Principe (ch. 3) | Traduction concrète dans la plateforme `Fib` | Vérification mécanique |
|---|---|---|
| **Découplage lâche (*Think loose coupling*)** | Fédération de **4 modules Go `1.26.1` autonomes** (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) communiquant exclusivement en boîte noire (CLI, IPC JSONL v4, fichiers binaires/JSON), avec **zéro import Go croisé**. | Garde AST `NoNeighborInternalImports` / `NoNeighborModuleImports` ([`scripts/verify_invariants.go`](../scripts/verify_invariants.go)) |
| **Conception pilotée par les contrats et les données (*Data-driven design*)** | Trames canoniques little-endian `"FIBC"` v1 et `"LUCC"` v1 (`24 + 8L` octets), attestation `TitanCert v1/v1.1/v1.2` (`37` champs JSON stricts) et taxonomie `error_code` (`8` ⊂ `13` ⊂ `16` codes) faisant foi à travers tous les langages (Go, C++20, CUDA, TypeScript, Python). | Règles 1 & 7 de [`scripts/verify_docs.go`](../scripts/verify_docs.go) + [`scripts/test-interop.ps1`](../scripts/test-interop.ps1) |
| **Immuabilité et absence d'état global (*Immutable & stateless design*)** | `0` `func init()` et `0` état global métier dans `CPU/` (`*arith.Engine` et `*fib.Runner` scopés à l'instance, [`ADR-0019`](../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md), liste blanche stricte de `2` sites techniques : `gcGlobalMu` et `getBinetConstants`), assets SPA immuables embarqués via `//go:embed -tags embed_web`, conteneur distroless multi-arch épinglé par digest SHA-256 (`SOURCE_DATE_EPOCH`). | `NoBusinessInitAndGlobalSync` & `DockerfileMakefileLdflagsParity` ([`CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go)) |
| **Conception pour la performance (*Design for performance*)** | Routage adaptatif multi-paliers évitant tout surcoût fixe à petite échelle (`< 1 ms` en registres `uint64` pour $N \le 93$ `fib` / $92$ `lucas`, `pair`) et saturant les unités vectorielles/GPU/NVMe à grande échelle (`0` conversion base 10, `sci61` en $O(1)$). | Baselines `benchstat`, garde `0` spill PTX (`300/300`) et garde `0` AVX-512 `zmm` |
| **Tolérance aux pannes et résilience (*Fault-tolerant & resilient*)** | Pré-vol *fail-closed* avant toute allocation lourde ou dépense cloud, écritures atomiques (`tmp 0600` + renommage, avec `Sync` sur les sorties CLI et rapports), checkpoints Out-of-Core signés `fibtitan-ckpt-v1` (`--resume`) et baux persistants anti-orphelins (`leases.json`). | Contrats [`m2_ooc_test.go`](../GPU/contracts/m2_ooc_test.go), modèles `TLA+` ([`formal/tla/`](../formal/tla/)) |
| **Sécurité omniprésente (*Add security everywhere*)** | HTTP loopback strict (`127.0.0.1` / `localhost` / `::1`), authentification CSPRNG 256 bits en temps constant, confinement `*os.Root` (`6` poignées `artifacts` + `1` `store`), exécution sans shell (`SEC-EXEC-01`) et protocole cryptographique `Commit-Then-Challenge`. | Suites unitaires sécurité, `golangci-lint`, `gosec` (`CPU/`), `govulncheck`, Playwright CSP (`0` requête externe) |
| **Utilisabilité et accessibilité (*Usable & accessible*)** | Salle de contrôle Web WCAG 2.1 AA/AAA [[9]](REFERENCES.md#ref-9) (`dark` `> 17:1`, `high-contrast` `21:1`, `forced-colors`, `prefers-reduced-motion`, navigation clavier, `aria-live`) et CLI prévisibles à codes de sortie et `error_code` normalisés. | Vitest (`57/57`) et Playwright E2E (`10/10` Cockpit + `5/5` WASM) |
| **Portabilité et interopérabilité (*Interoperable & portable*)** | Représentation unifiée `[]uint64` (`limbBits = 64` même en 32 bits), replis `purego` et CPU C++20 (`x86-64-v3`/`armv8.2-a`), chaîne I/O Linux à 3 étages et vérificateur universel WebAssembly (`titancert-wasm`). | `6` cibles `make build-all` + `linux/386` (`CPU/`), portes Windows 11 & Linux/WSL2 |
| **Automatisation intégrale (*Apply automation everywhere*)** | Portes qualité locales déterministes en une commande (`make check`, `make verify-formal`, `0 CU / 0 USD`), harnais de campagne `fibtitan campaign` et `14` tests de mutation automatisés sous `-overlay`. | [`Makefile`](../Makefile), [`scripts/check.ps1`](../scripts/check.ps1), [`formal/scripts/verify-formal.ps1`](../formal/scripts/verify-formal.ps1) |
| **Dépassement des contraintes (*Overcoming constraints*)** | Contournement du plafond `16 GiB` VRAM WDDM (`~12,0–12,5 GiB` utiles) et du disque local `~412 GiB` (Profil A) par `GPU-Garner`, `PUNCH_HOLE`, modes compacts (`NTT Compact`, `SB2x2`/`SB3x3`) et purge `D-08`. | Jalons `[MESURÉ]` `F(100B)` Compact `CPU/` (`28,34 GiB` RAM), `F(500B)` OOC `GPU/` (`80,82 GiB` disque pic, `0 o` résiduel) et `F(1T)` OOC `GPU/` (`57 min 18,3 s` mur, `161,64 GiB` disque pic à `+56 o` du plan, `41,96 GiB` RAM, `0 o` résiduel, `VHDX_Phys` `100,19 %` → `E-04` clos) |

---

## 2. Patrons d'architecture de solution et cloud-native (Chapitres 6 & 7)

### 2.1 Clean Architecture à graphes d'imports bijectifs (Ch. 6)

Plutôt qu'une architecture en couches permissive sujette à l'érosion structurelle, chacun des quatre modules Go encode son graphe orienté acyclique (DAG) comme une **bijection exacte** dans `internal/arch_test.go` : toute arête non autorisée **comme toute arête déclarée devenue inutilisée** fait échouer la porte `TestArchitectureLayering` (`CPU` `9/7`, `GPU` `11/13/4`, `Colab` `9/10/5`, `Cockpit` `10/22/2`). Les `13` feuilles internes (`CPU/` : `arith`, `fibc` ; `GPU/` : `dag`, `fibc`, `oracle`, `sysinfo` ; `Colab/` : `budget`, `bundle`, `colabcli`, `remoteprobe`, `report` ; `Cockpit/` : `domain`, `webui`) n'ont aucune dépendance interne montante.

### 2.2 Patron Bulkhead — Cloisonnement des ressources concurrentes (Ch. 6)

Dans `FibCockpit` ([`Cockpit/internal/scheduler/scheduler.go`](../Cockpit/internal/scheduler/scheduler.go)), l'ordonnanceur FIFO (`MaxQueued = 32`, `DefaultMaxWorkers = 4`) protège la station locale contre l'épuisement croisé de VRAM, de RAM ou le verrouillage de binaires `.exe` sous Windows grâce à quatre cloisons acquises dans un ordre total strict sans interblocage (prouvé sans *deadlock* par [`formal/tla/CockpitScheduler.tla`](../formal/tla/CockpitScheduler.tla) [[10]](REFERENCES.md#ref-10) sur `35 364` états) :
1. `engineBuildMu[engine]` (`*sync.RWMutex` par moteur `cpu`/`gpu`/`colab` : lecture partagée pour les calculs, écriture exclusive lors d'une recompilation locale) ;
2. `heavyLocalSem` (`cap = 1` : sérialise les cibles locales `cpu:fibcalc`, `gpu:cpu` et `gpu:cuda` dépassant `N > 50M`) ;
3. `gpuLocalSem` (`cap = 1` : protège l'accès exclusif à `gpu:cuda` sur le GPU local WDDM) ;
4. `colabSem` (`cap = 1` : sérialise les exécutions distantes `colab:*`, Colab `CU` comme `SSH` `USD`).

### 2.3 Patron Circuit Breaker *Fail-Closed* (Ch. 6)

Quatre familles de coupe-circuits préventifs interrompent l'exécution **avant** tout dommage matériel ou financier :
- **Coupe-circuit RAM, VRAM & bascule Compact** : côté `CPU/`, `validateMemoryBudget` / `fib.CanCalculate` vérifie l'adressabilité (`IsAddressable`), rejette tout indice dépassant la RAM disponible hôte ou `-memory-limit` (`ERR_PREFLIGHT_RAM`, `exit 4`) et bascule automatiquement `MulNTTFinal` en mode NTT Compact dès que `0 < -memory-limit < 48 GiB`. Côté `GPU/`, `sysinfo.PlanExecution` calibre `B_leaf_GPU` selon la VRAM (`1,50..10,00 GiB`), vérifie `RAMAvail` en $\mathcal{R}_2$, impose la réserve OS `RAMAvail - 6 GiB` en $\mathcal{R}_3$ et bascule vers les modes compacts `SB2x2`/`SB3x3` sous contrainte RAM ou disque.
- **Coupe-circuit disque & VHDX** : sous WSL2, `min(statfs(spillDir), statfs("/mnt/c")) - 35 GiB` bloque la saturation de l'hôte Windows `C:` et rejette `FAT32`/`vfat`/`msdos`/`fuse.drivefs`/Google Drive (`ExitRuntimeIO = 4` / `ERR_PREFLIGHT_DISK`).
- **Coupe-circuit d'endurance SSD (TBW) & débit NVMe** : `fibtitan campaign` interrompt la campagne dès que la projection ou le cumul `SlabDiskTracker::total_write_bytes` dépasse `--max-tbw-gib` (défaut `2500 GiB`), que le débit soutenu au palier `F(500B)` tombe sous `--min-nvme-gbs` (défaut `3,0 Go/s`), que des résidus `D-08` subsistent ou que la restitution physique VHDX tombe sous `90 %` après `F(1T)` (via [`scripts/campaign-win.ps1`](../scripts/campaign-win.ps1) ; seuil vérifié à `100,19 %` sur `F(1T)` `[MESURÉ]`, `E-04` clos).
- **Coupe-circuit FinOps (`0 CU / 0 USD`)** : rejet immédiat (`ExitUsage = 2` dans `Colab/` / `HTTP 400` `ERR_USAGE` dans `Cockpit/`) en l'absence de consentement explicite (`--yes-spend-cu` / `--yes-spend-usd`, `confirm_spend_cu` / `confirm_spend`) ou si `EstimatedMaxCU > --max-cu` / `EstimatedMaxUSD > --max-usd`.

### 2.4 Patrons Pipes-and-Filters, Streaming $O(1)$ et Événementiel (Ch. 7)

- **Streaming binaire et Merkle en une passe** : les trames `.fibc`/`.lucc` de plusieurs dizaines de gigaoctets sont émises, hachées en arbre de Merkle RFC 6962 [[5]](REFERENCES.md#ref-5) (`16 MiB` par défaut) et vérifiées (en CLI comme dans le navigateur via `File.slice()`) en mémoire constante $O(1)$.
- **Télémétrie réactive par `fetch()` SSE** : les workers émettent des lignes normalisées `[worker]` sur `stderr`, agrégées et amorties à `<= 5 Hz` (`>= 200 ms` par `(job_id, target_id)`, heartbeat `15 s`, relecture `Last-Event-ID` sur `256` événements) par `SSEHub` vers l'interface Web via `ReadableStream` authentifié par en-tête `X-Cockpit-Token` (évitant les limitations de sécurité d'`EventSource` qui interdirait les en-têtes personnalisés).
- **Orchestration multi-moteurs de vérification croisée** : `StudioView` (`Cockpit/`) distribue un même indice $N$ en fan-out concurrent (sous réserve des cloisons Bulkhead), tandis que `fibcolab cross-verify` enchaîne `fibcalc` puis `fibtitan` en 2 passes séquentielles sur la même VM cloud ; les deux flux convergent vers la comparaison cryptographique `fibcalc -compare-cert` / `CompareCerts` (`CERT_COMPARE: MATCH`).

### 2.5 Runtime Edge WebAssembly & Conteneur Distroless Immuable (Ch. 6, 7 & 8)

- **Vérification publique décentralisée (`titancert-wasm`)** : en compilant les feuilles pures `internal/fibc` et `internal/oracle` vers `js/wasm` (`wasm32`), la vérification cryptographique s'exécute directement au bord (*edge/browser runtime*) sans aucun serveur backend, coût d'hébergement ni risque d'exfiltration.
- **Conteneur minimaliste reproductible ([`CPU/Dockerfile`](../CPU/Dockerfile))** : construction multi-étages sur images de base épinglées par digest `@sha256:...` (`CGO_ENABLED=0 -pgo=auto -trimpath -buildvcs=false`) vers une image `gcr.io/distroless/base-debian12` sans shell ni gestionnaire de paquets, exécutée sous `nonroot:nonroot`.

---

## 3. Positionnement face aux architectures GenAI et Agentic AI (Chapitres 2, 4 & 8)

Le *Solutions Architect's Handbook (4e éd.)* [[1]](REFERENCES.md#ref-1) insiste (ch. 2 & ch. 4, *How to select the right architecture type*) sur une règle cardinale : **ne jamais introduire un agent probabiliste là où un algorithme déterministe résout le problème avec une exactitude garantie, une latence prévisible et un coût nul**.

| Dimension architecturale | Runtime applicatif `Fib` (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) | Flux d'ingénierie et de vérification du dépôt (AI-DLC, ch. 14 & 17) |
|---|---|---|
| **Paradigme retenu** | **100 % algorithmique et cryptographique déterministe** (`0` LLM, `0` RAG, `0` dépendance modèle) | **Assistants d'ingénierie gouvernés par des skills et des portes mécaniques (HITL)** |
| **Patrons du ch. 8 appliqués à l'ingénierie** | Sans objet au runtime | *Agent skills model* (`3` skills [`verify-formal-{arith,states,concurrency}`](../.agents/skills/verify-formal-arith/SKILL.md)), *Policy guardrails* (`verify_invariants.go`, `verify_docs.go`), *Evaluation loop* (`make verify-formal`, `14` mutations), *Human-in-the-loop (HITL)* |
| **Anti-patrons évités (ch. 6, 7 & 8)** | Évite le monolithe couplé (*Big Ball of Mud*), l'état global partagé, la conversion base 10 quadratique et les dépendances transitives opaques | Évite le *Prompt-only governance* (remplacé par des gardes AST/SMT/TLA+ exécutables), le *No evaluation loop* et l'accès direct non gardé aux actions destructrices |

---

> **Référence DAS 2027** : [`das/INDEX.md`](das/INDEX.md) · chapitre 13 (architecture détaillée et vulgarisation `CPU/` & `GPU/`) : [`das/13-moteurs-calcul-fibonacci.md`](das/13-moteurs-calcul-fibonacci.md).
