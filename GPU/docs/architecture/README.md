# Architecture de FibTitan (`GPU/`) — Référence visuelle détaillée

Ce répertoire regroupe les diagrammes C4, le graphe de dépendances Go/IPC, les flux d'exécution et l'inventaire des patrons de conception de `FibTitan` (**11 paquets Go / 13 arêtes / 4 feuilles pures** + workers natifs C++20/CUDA et portail WASM). Voir [`docs/ARCH.md`](../ARCH.md) pour la narration complète et [`docs/adr/`](../adr/) pour les décisions d'architecture (`0000`–`0002`).

## 1. Diagrammes d'architecture (modèle C4)

- **[Contexte système (C4 Niveau 1)](system-context.md)** : frontières de `FibTitan` avec l'opérateur, les orchestrateurs boîte noire (`Colab/`, `Cockpit/`), l'OS/NVMe, le GPU NVIDIA et le navigateur WASM. — *légende : [`ARCH.md` §1](../ARCH.md#1-vue-densemble-du-module)*
- **[Diagramme de conteneurs (C4 Niveau 2)](container-diagram.md)** : binaires Go (`cmd/fibtitan`, `cmd/titancert-wasm`), 7 paquets `internal/*`, workers natifs `fibtitan-cpu`/`fibtitan-cuda` et portail `web/verifier/`. — *légende : [`ARCH.md` §2](../ARCH.md#2-architecture-de-haut-niveau-clean-architecture)*
- **[Diagramme de composants](component-diagram.md)** : `classDiagram` des types principaux (`cli`, `sysinfo`, `protocol`, `fastpath`, `dag`, `fibc`, `oracle`, `titancert-wasm`). — *légende : [`ARCH.md` §4](../ARCH.md#4-paquets-go-workers-natifs-et-types-clés)*

## 2. Graphe de dépendances

- **[Graphe de dépendances internes](dependency-graph.md)** : les **13 arêtes d'import internes** sur **11 paquets Go** (`4` feuilles pures), verrouillées par [`internal/arch_test.go`](../../internal/arch_test.go), ainsi que la frontière IPC JSONL v4 vers `engines/{cpu,cuda}`.

## 3. Flux de données et chemins d'exécution

- **Exécution CLI (`8` sous-commandes)** : [`ARCH.md` §6](../ARCH.md#6-flux-dexécution-cli)
- **[Sonde matérielle et planification pré-vol (`doctor` / `plan`)](flows/plan-probe-flow.md)** — *légende : [`ARCH.md` §8](../ARCH.md#8-planification-pré-vol-et-profils-matériels)*
- **[Protocole IPC JSONL v4 `Commit-Then-Challenge`](flows/ipc-commit-challenge.md)** — *légende : [`ARCH.md` §7D](../ARCH.md#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm)*
- **[Pipeline Out-of-Core Toom-Cook, `SlabFile` et purge zéro résidu (`D-08`)](flows/ooc-toom-pipeline.md)** — *légende : [`ARCH.md` §7B](../ARCH.md#7b-feuille-ntt-15-smooth-3x64-bits-et-crt-garner-192-bits-r2) et [§7C](../ARCH.md#7c-pipeline-out-of-core-toom-cook-slabfile-et-d-08-r3)*
- **[Vérificateur WebAssembly hors-ligne (`titancert-wasm`)](flows/wasm-verifier-flow.md)** — *légende : [`ARCH.md` §7D](../ARCH.md#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm)*

## 4. Patrons de conception et validation

- **[Inventaire des patrons de conception](patterns/design-patterns.md)** — *légende : [`ARCH.md` §5](../ARCH.md#5-patrons-de-conception)*
- **[Hiérarchie des interfaces et contrats](patterns/interface-hierarchy.md)** — *légende : [`ARCH.md` §5](../ARCH.md#5-patrons-de-conception)*
- **[Rapport de validation architecturale](validation/validation-report.md)** — reproduction `go list`, `14` invariants AST et gardes natives C++20/CUDA/WASM.
