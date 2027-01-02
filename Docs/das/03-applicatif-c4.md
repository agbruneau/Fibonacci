# 3. Architecture Applicative et Logique (C4 — Niveaux 2 et 3 sélectif)

> **Chapitre 3 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md), [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`INV-01..12`, `QAS-01..12`), [`02-contexte-c4.md`](02-contexte-c4.md) (`BC-01..05`, `FLX-01..09`, `TB-1..3`), [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md), [`Docs/architecture/container-diagram.md`](../architecture/container-diagram.md) et [`Docs/adr/README.md`](../adr/README.md).
> **En un coup d'œil** : L'architecture applicative fédère **huit conteneurs** adossés à **quatre modules Go `1.26.1` isolés en boîte noire** (`0` import Go inter-modules, `INV-04`), verrouillés chacun par une bijection DAG exacte (`CPU` `9/7`, `GPU` `11/13/4`, `Colab` `9/10/5`, `Cockpit` `10/22/2`), complétés par des workers natifs C++20/CUDA `0-dep`, le vérificateur public `titancert-wasm`, la SPA React embarquée (`//go:embed`) et la gouvernance *Policy-as-Code*. La section `3.4` est déclarée **non applicable** au titre d'une migration patrimoniale (`has_legacy_migration: false`, profil `GREENFIELD`), tout en consignant les bascules déjà achevées et la rétrocompatibilité contractuelle.

---

## 3.1. Diagramme des conteneurs (C4 — Niveau 2)

**Synthèse exécutive.** À l'échelle C4 Niveau 2, aucun courtier d'événements asynchrone, aucune base de données SQL/NoSQL, aucune passerelle API exposée ni aucun progiciel tiers n'intervient au runtime : l'orchestration concurrente locale est assurée directement par `FibCockpit Server` (`Cockpit/internal/scheduler`), l'orchestration cloud éphémère par `FibColab` (`Colab/internal/orchestrator`), et le calcul lourd par les moteurs déterministes `FibCalc v6.0.0` (`CPU/`) et `FibTitan` (`GPU/` + workers C++20/CUDA). L'ensemble communique exclusivement par contrats boîte noire (`FLX-01` à `FLX-09`).

```plantuml
@startuml
!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Container.puml

LAYOUT_WITH_LEGEND()

title Architecture des Conteneurs — Plateforme Fib (C4 Niveau 2)

Person(researcher, "Chercheur HPC / Opérateur", "Lance calculs F(N)/L(N)/pair, plans pré-vol et comparaisons croisées en local.")
Person_Ext(auditor, "Auditeur tiers", "Vérifie hors-ligne certificats TitanCert v1.1/v1.2 et trames .fibc/.lucc.")
Person(maintainer, "Mainteneur & AI-DLC (HITL)", "Gouverne le monorepo et exécute les portes locales et preuves formelles hors runtime.")

System_Boundary(fib_monorepo, "Plateforme Fib — Monorepo agbruneau/Fibonacci (0 import Go inter-modules)") {
    Container(cockpit_spa, "FibCockpit SPA (Cockpit/web/)", "React 19.2 / TypeScript 5.9 / Vite 8 / CSS @layer", "Interface locale 7 vues (Black Dark Orange Brûlé WCAG AAA, BigInt, MerkleProofTree SVG, ColabConfirmModal), embarquée par //go:embed -tags embed_web.")
    Container(cockpit_srv, "FibCockpit Server (Cockpit/)", "Go 1.26.1 (0-dep, DAG 10/22/2)", "Serveur HTTP loopback 127.0.0.1 (22 routes /api/v1/* : 21 REST + 1 fetch() SSE <= 5 Hz), ordonnanceur FIFO 4 verrous, 6+1 os.Root, Nested Job Objects et wsl_supervisor.py.")

    Container(cpu_eng, "FibCalc v6.0.0 (CPU/)", "Go 1.26.1 + 61 noyaux ASM amd64/arm64 (DAG 9/7, 3 deps)", "Calculateur RAM sans état global métier (Nat []uint64) : fast/matrix/all, Karatsuba -> Fermat FFT 704 -> NTT 3x64 5-smooth, PGO -pgo=auto, TitanCert.")
    Container(gpu_orch, "FibTitan Orchestrator (GPU/)", "Go 1.26.1 (0-dep, DAG 11/13/4)", "Aiguillage R0/R1 inproc + Milestone DAG, sonde doctor/plan Toom (Profils A/B), IPC JSONL v4 Commit-Then-Challenge, harnais campaign et verify.")
    Container(gpu_workers, "Workers natifs FibTitan (GPU/engines/)", "C++20 & CUDA C++20 (12 en-têtes common/, 0 lib tierce)", "fibtitan-cpu (x86-64-v3/armv8.2-a, SHA-NI, 0 zmm) et fibtitan-cuda (12 kernels sm_80..sm_120 0-spill, --cudart static), R2 NTT 15-smooth et R3 OOC SlabFile D-08.")
    Container(wasm_ver, "Vérificateur WASM (GPU/cmd/titancert-wasm)", "Go -> wasm32 + ES2022 @ts-check (0-dep, 0 package.json)", "Bundle statique hors-ligne GPU/build/verifier/ : VerifyCertJSON, CompareCertsJSON, VerifyMerkleInclusionJSON et FrameVerifier File.slice() 16 MiB O(1) RAM.")

    Container(colab_orch, "FibColab v1.0.0 (Colab/)", "Go 1.26.1 (0-dep, DAG 9/10/5, 0 unsafe)", "Orchestrateur cloud éphémère opt-in (--provider colab et --provider ssh), cross-build linux/{amd64,arm64}, double barrière CU/USD, schéma fibcolab-v1, SessionLease et remote_agent.py.")
    Container(gov_gates, "Gouvernance & Preuves (scripts/ & formal/)", "Go 0-dep, Z3 5.4.1, TLA+ TLC 1.8.0", "verify_docs.go (7/7), verify_invariants.go, test-interop, test-wasm-verifier, 55 preuves SMT QF_BV, 3 modèles TLA+ et 14 mutations -overlay.")
}

System_Ext(local_hw, "Station locale souveraine (Windows 11 + WSL2 / Linux + GPU)", "CPU, RAM DDR5, GPU NVIDIA sm_80..sm_120 (WDDM), NTFS os.Root et ext4 VHDX SparseFile.")
System_Ext(colab_cloud, "Google Colab (opt-in)", "VMs Ubuntu 24.04 (T4/L4/A100/H100/G4/CPU, <= 50 m) via colab CLI >= 0.8.1 et ADC.")
System_Ext(ssh_cloud, "VMs GPU NVMe tierces (OpenSSH opt-in)", "Hôtes Linux x86_64/aarch64 (Profil B >= 1 To, <= 12 h/24 h) sans API fournisseur.")
System_Ext(wasm_browser, "Navigateur Web hors-ligne", "Exécute GPU/build/verifier/ en local sans serveur ni CDN.")
System_Ext(ext_registries, "Registres externes épinglés (Build/Bootstrap)", "Modules Go CPU/, npm/pnpm build web, OCI distroless @sha256, GitHub Releases Z3/TLC.")

Rel(researcher, cockpit_spa, "Pilote via navigateur local", "FLX-01 : HTTP 127.0.0.1:8787 (0 TLS)")
Rel(researcher, cpu_eng, "Exécute directement en CLI", "FLX-02 : argv / -machine")
Rel(researcher, gpu_orch, "Exécute directement en CLI", "FLX-02 : argv / --json")
Rel(researcher, colab_orch, "Pilote burst opt-in en CLI", "FLX-02 : argv / --json")
Rel(cockpit_spa, cockpit_srv, "Appelle API et flux temps réel", "FLX-01 : REST JSON + fetch() SSE (X-Cockpit-Token)")
Rel(cockpit_srv, cpu_eng, "Invoque en boîte noire (0 shell)", "FLX-02 : -machine -q -progress-stderr")
Rel(cockpit_srv, gpu_orch, "Invoque en boîte noire (Win ou wsl.exe)", "FLX-02 / FLX-03 : --json + wsl_supervisor.py")
Rel(cockpit_srv, colab_orch, "Invoque en boîte noire (double barrière)", "FLX-02 / FLX-03 : --json (CU/USD)")
Rel(gpu_orch, gpu_workers, "Supervise calcul et défis CSPRNG", "FLX-04 : stdin/stdout JSONL v4 (SEC-EXEC-01)")
Rel(colab_orch, cpu_eng, "Cross-compile et exécute sur VM", "linux/{amd64,arm64} + CompareCerts")
Rel(colab_orch, gpu_orch, "Cross-compile et déploie engines.tar.gz", "linux/{amd64,arm64} + TitanCert")
Rel(auditor, wasm_browser, "Vérifie artefacts localement", "FLX-07 : File.slice() 16 MiB")
Rel(wasm_ver, wasm_browser, "Déploie bundle statique autonome", "GPU/build/verifier/ (wasm32)")
Rel(cpu_eng, local_hw, "Calcule en RAM et écrit atomiquement", "FLX-04 : runtime/metrics / os.OpenRoot")
Rel(gpu_workers, local_hw, "Exécute CUDA/CPU et dalles OOC D-08", "FLX-04 : CUDA / SlabFile ext4 / PUNCH_HOLE")
Rel(cockpit_srv, local_hw, "Confine artefacts et historique", "FLX-04 : 6+1 os.Root / Nested Job Objects")
Rel(colab_orch, colab_cloud, "Provisionne, signe /dev/shm et libère", "FLX-05 : HTTPS/TLS colab CLI + ADC")
Rel(colab_orch, ssh_cloud, "Exécute et purge D-08 (teardown_notice)", "FLX-06 : OpenSSH durci / python3 -I")
Rel(maintainer, gov_gates, "Exécute portes locales et preuves", "make check / make verify-formal (0 CU)")
Rel(gov_gates, cpu_eng, "Vérifie DAG 9/7, AST, SMT Z3 et TLA+", "Policy-as-Code")
Rel(gov_gates, gpu_orch, "Vérifie DAG 11/13/4, AST, interop et WASM", "Policy-as-Code")
Rel(gov_gates, colab_orch, "Vérifie DAG 9/10/5 et ZeroCUAutomatedGates", "Policy-as-Code")
Rel(gov_gates, cockpit_srv, "Vérifie DAG 10/22/2, TLA+ et Playwright 10/10", "Policy-as-Code")
Rel(gov_gates, ext_registries, "Télécharge outils épinglés au bootstrap", "FLX-08 : HTTPS + SHA-256")

@enduml
```

---

## 3.2. Catalogue des responsabilités applicatives et justification de la pile technologique

**Synthèse exécutive.** Le choix de pile par conteneur suit une discipline déterministe dictée par [`ADR-001`](../adr/README.md#adr-001--monorepo-à-4-modules-go-isolés-en-boîte-noire-et-bijection-dag) et [`ADR-002`](../adr/README.md#adr-002--politique-zéro-dépendance-tierce-go-et-c-sur-gpu-colab-et-cockpit) : **Go `1.26.1` stdlib `0-dep`** pour l'orchestration système, l'API HTTP/SSE et les contrats portables ; **Plan 9 ASM (`amd64`/`arm64`)** pour les boucles chaudes CPU sans quitter Go ; **C++20 / CUDA C++20 sans bibliothèque externe** pour saturer la VRAM WDDM et l'I/O Linux `io_uring`/`O_DIRECT` ; **React `19` / TypeScript / Vite `8` embarqués via `//go:embed`** pour livrer un exécutable unique sans Node.js au runtime ; et **WebAssembly (`wasm32`)** pour la vérification publique hors-ligne.

### Catalogue normatif des huit conteneurs

| Conteneur (`Contexte`) | Pile technologique vérifiée (`[VÉRIFIÉ]`) | Bijection DAG & feuilles pures | Responsabilités applicatives principales | Justification technologique & ADRs |
|---|---|---|---|---|
| **FibCockpit SPA** (`BC-04`, `Cockpit/web/`) | React `^19.2.0`, `react-dom ^19.2.0`, TypeScript `5.9.3`, Vite `8.0.0`, CSS `@layer` (`7` feuilles, `0` style JSX inline), embarquée via `//go:embed -tags embed_web` (`0` Node au runtime, `0` CDN) | Actif statique embarqué par la feuille `Cockpit/internal/webui` (`!embed_web` compilable à froid) | Salle de contrôle `7` vues (`#dashboard`, `#studio`, `#cpu`, `#gpu`, `#colab`, `#verify`, `#history`), thème Black Dark Orange Brûlé WCAG AAA (`dark` / `high-contrast`), arithmétique `BigInt` (`0` `Number()`), client `fetch()` SSE, modale `<dialog>` `ColabConfirmModal`, inspecteur SVG `MerkleProofTree`. | Livraison mono-binaire autonome sans Electron ni Node.js installé ; typage strict `tsc --noEmit` et `BigInt` éliminant toute troncature `> 2^53 - 1` ([`ADR-008`](../adr/README.md#adr-008--cockpit-web-local-autonome-embarqué-par-goembed-sur-127001), [`ADR-009`](../adr/README.md#adr-009--streaming-temps-réel-fetch-sse-authentifié-et-intégrité-bigint)). |
| **FibCockpit Server** (`BC-04`, `Cockpit/`) | Go `1.26.1` stdlib **`0-dep`** (`0 go.sum`), `unsafe` confiné à `proc_windows.go`, superviseur Python 3 stdlib embarqué (`wsl_supervisor.py`) | **`10` paquets / `22` arêtes / `2` feuilles pures** (`internal/domain`, `internal/webui`) | Serveur HTTP loopback strict (`127.0.0.1:8787`, `22` routes `/api/v1/*` : `21` REST + `1` SSE), middlewares anti-CSRF / `X-Cockpit-Token`, ordonnanceur FIFO (`MaxQueued = 32`, `DefaultMaxWorkers = 4`) à 4 verrous, découverte + `8` builds locaux, confinement `6+1` `*os.Root`, historique `jobs.jsonl`, supervision Windows/WSL2/Colab. | `net/http` stdlib Go `1.26` (`CrossOriginProtection`, `ResponseController`) et `os.Root` éliminent tout framework tiers et toute CVE transitive ; supervision native Win32/WSL2 garantit `< 3 s` sur `CTRL_CLOSE_EVENT` ([`ADR-002`](../adr/README.md#adr-002--politique-zéro-dépendance-tierce-go-et-c-sur-gpu-colab-et-cockpit), [`ADR-010`](../adr/README.md#adr-010--exécution-zéro-shell-sec-exec-01-confinement-osroot-et-supervision-os)). |
| **FibCalc v6.0.0** (`BC-01`, `CPU/`) | Go `1.26.1` `[]uint64` (`0 unsafe`, `0 //go:linkname`), `3` deps Go directes (`x/sync v0.22.0`, `x/sys v0.47.0`, `rapid v1.3.0` test) / `0` indirecte, `61` noyaux ASM (`31` `amd64` + `30` `arm64`, `0 zmm`) + repli `purego`, PGO `-pgo=auto` (`default.pgo` `253 372 o`) | **`9` paquets (`7` prod + `2` test) / `7` arêtes / `2` feuilles `internal/`** (`internal/arith`, `internal/fibc`) | Calcul RAM exact `fast` (Takahashi), `matrix` (`FibSym`/Strassen-Winograd) et `all` (vérification croisée concurrente), moteur arithmétique 3 paliers (Karatsuba → Fermat `704` → NTT `3×64` `5-smooth` Direct/Compact), streaming `-list`/`-range`, `TitanCert v1/v1.1/v1.2`, conteneur distroless [`CPU/Dockerfile`](../../CPU/Dockerfile). | Réécriture native `[]uint64` sans état global métier ([`CPU/ADR-0019`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md)) donnant `-6,37 %` sur `BenchmarkFibonacci`, `-22,97 %` (`-94,57 %` allocs) sur `BenchmarkNTT` et `-56,75 %` sur les `20` noyaux NTT/Garner BMI2/ADX (`[MESURÉ]`). |
| **FibTitan Orchestrator** (`BC-02`, `GPU/`) | Go `1.26.1` stdlib **`0-dep`** (`0 go.sum`, `0 package.json`), `unsafe` confiné à `probe_windows.go` (`3` appels Win32 `kernel32.dll`) | **`11` paquets / `13` arêtes / `4` feuilles pures** (`internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`) | CLI manuelle à `8` sous-commandes (`calc`, `list`, `verify`, `plan`, `doctor`, `campaign`, `version`, `help`), exécution en processus `R0`/`R1` + `Milestone DAG` (`<= 100 000` cibles), sonde matérielle + solveur Toom-Cook (Profils A/B), supervision IPC JSONL v4 `Commit-Then-Challenge`, harnais `campaign`. | Séparation stricte entre l'orchestrateur/oracle Go (sûr en mémoire, audit cryptographique indépendant) et les workers natifs non fiables par défaut (`TB-3`, [`GPU/ADR-0001`](../../GPU/docs/adr/0001-architecture-fibtitan.md)). |
| **Workers natifs FibTitan** (`BC-02`, `GPU/engines/`) | C++20 (`fibtitan-cpu`, `-march=x86-64-v3`/`armv8.2-a`, `0 zmm`, `SHA-NI`/`+crypto`) et CUDA C++20 (`fibtitan-cuda`, `nvcc`, `--cudart static`, `sm_80..sm_120`, `12` kernels à `0` spill PTX `300/300`), `12` en-têtes `engines/common/`, **`0` lib dynamique C/C++ tierce** (`readelf -d`) | Sous-système natif isolé derrière la frontière processus `GPU/internal/protocol` (IPC JSONL v4) | Exécution `R2` feuille unique NTT `3×64` `15-smooth` + `GPU-Garner` 192 bits (`19,35 ms` sur feuille `1,50 GiB`) et `R3` Out-of-Core Toom-Cook `{6..2}` / `SB2x2`/`SB3x3` sur `SlabFile` 3 étages (`io_uring_direct` → `pread_pool_direct` → `buffered_fadvise`), `HugeU64Vec` `2 MiB` THP, `PUNCH_HOLE`, checkpoints `fibtitan-ckpt-v1`, purge `D-08`. | Seul chemin permettant de saturer la VRAM WDDM (`~12,25 GiB`), le DMA PCIe (double staging `128 MiB`) et `io_uring`/`O_DIRECT` sans GC ni dépendance `.so` externe (`readelf -d`, [`ADR-005`](../adr/README.md#adr-005--routage-algorithmique-hybride-multi-régimes-cpu-3-paliers-et-gpu-r0r3), [`ADR-006`](../adr/README.md#adr-006--règle-d-08-zéro-empreinte-disque-résiduelle-et-double-profil-disque-ab)). |
| **Vérificateur WASM** (`BC-02`, `GPU/cmd/titancert-wasm` & `GPU/web/verifier/`) | Go `1.26.1` compilé `GOOS=js GOARCH=wasm` + portail statique ES2022 `// @ts-check` (`0-dep`, `0 package.json`, `0` CDN) | Point d'entrée `cmd/titancert-wasm` du DAG `GPU/` (`-> internal/fibc`, `internal/oracle`) | Exécution client hors-ligne de `VerifyCertJSON`, `CompareCertsJSON`, `VerifyMerkleInclusionJSON` et `FrameVerifier` (`File.slice()` `16 MiB` en RAM constante $O(1)$). | Réutilisation directe des feuilles pures Go auditées sans duplication JS de l'oracle cryptographique et sans coût d'hébergement backend ([`ADR-004`](../adr/README.md#adr-004--attestation-cryptographique-unifiée-titancert-v11--v12-et-statuts-honnêtes)). |
| **FibColab v1.0.0** (`BC-03`, `Colab/`) | Go `1.26.1` stdlib **`0-dep`** (`0 go.sum`, `0 unsafe`) + agent Python 3 stdlib embarqué (`remote_agent.py`) | **`9` paquets / `10` arêtes / `5` feuilles pures** (`internal/budget`, `internal/bundle`, `internal/colabcli`, `internal/remoteprobe`, `internal/report`) | Planification hors-ligne `0 CU`, double barrière `CU`/`USD/h` (`--keep-session`+`--ttl`), matrice stricte de drapeaux (`version --json`, `help <subcommand>`, `--resume-run-id`), schéma `fibcolab-v1`, cross-build `linux/{amd64,arm64}` (refus *fail-closed* CUDA `aarch64`), transport `colab` CLI (`>= 0.8.1`) et OpenSSH durci, baux `leases.json` verrouillés (`Flock`/lockfile), signature Ed25519 `/dev/shm` (`dir_fd`+`O_NOFOLLOW`, `shred_file` `64 KiB`), `cross-verify` et `campaign --provider ssh`. | Isolation totale des dépendances cloud hors `CPU/`/`GPU/` garantissant `0 CU / 0 USD` en local et déployant un agent distant stdlib sans `pip` sur toute VM Ubuntu/Linux ([`ADR-007`](../adr/README.md#adr-007--gouvernance-finops-0-cu--0-usd-par-défaut-et-baux-anti-orphelins)). |
| **Gouvernance & Preuves** (`BC-05`, `scripts/` & `formal/`) | Go stdlib `0-dep` (`verify_docs.go`, `verify_invariants.go`, `gen_smt.go`), `Makefile`, PowerShell 5.1 ASCII pur, `Z3 5.4.1`, `TLA+ TLC 1.8.0` (OpenJDK 21+), `pgregory.net/rapid` & `testing.F` | Hors runtime applicatif ; vérifie par AST, SMT et model checking les 4 modules (`0 CU / 0 USD`) | Synchronisation `tools.env` 4 voies, `verify_docs.go` (`7/7` + `--self-test`), `verify_invariants.go`, `test-interop`, `test-wasm-verifier`, `55` preuves SMT `QF_BV` (`ast_lock.json`), `3` modèles TLA+ et `14/14` mutations `-overlay`. | Remplace la gouvernance documentaire manuelle par des *Fitness Functions* locales exécutables en `< 60 s` (preuves formelles) et résistantes à la dérive (`INV-12`, `QAS-10`). |

### Récapitulatif bijectif des quatre DAGs Go (`internal/arch_test.go`)

| Module | Source verrouillée | Paquets (`allowedImports`) | Arêtes internes exactes | Feuilles pures `internal/` |
|---|---|---|---|---|
| **`CPU/`** | [`CPU/internal/arch_test.go`](../../CPU/internal/arch_test.go) | **`9`** (`7` prod + `2` test : `internal`, `test/e2e`) | **`7`** (`cmd/fibcalc -> cli`, `cli -> {arith,cert,fib,fibc}`, `fib -> arith`, `cert -> fibc`) | **`2`** (`internal/arith`, `internal/fibc`) |
| **`GPU/`** | [`GPU/internal/arch_test.go`](../../GPU/internal/arch_test.go) | **`11`** (`9` prod + `2` test : `internal`, `contracts`) | **`13`** (`cmd/fibtitan -> cli`, `cmd/titancert-wasm -> {fibc,oracle}`, `cli -> {dag,fastpath,fibc,oracle,protocol,sysinfo}`, `fastpath -> {fibc,oracle}`, `protocol -> {fibc,oracle}`) | **`4`** (`internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`) |
| **`Colab/`** | [`Colab/internal/arch_test.go`](../../Colab/internal/arch_test.go) | **`9`** (`8` prod + `1` test : `internal`) | **`10`** (`cmd/fibcolab -> cli`, `cli -> {budget,orchestrator,remoteprobe,report}`, `orchestrator -> {budget,bundle,colabcli,remoteprobe,report}`) | **`5`** (`internal/budget`, `internal/bundle`, `internal/colabcli`, `internal/remoteprobe`, `internal/report`) |
| **`Cockpit/`** | [`Cockpit/internal/arch_test.go`](../../Cockpit/internal/arch_test.go) | **`10`** (`9` prod + `1` test : `internal`) | **`22`** (`cmd/cockpit -> 7 internal/*`, `api -> 6 internal/*`, `scheduler -> 4 internal/*`, `adapters -> {artifacts,domain}`, `discovery/artifacts/store -> domain`) | **`2`** (`internal/domain`, `internal/webui`) |

---

## 3.3. Décomposition sélective des modules à haute complexité (C4 — Niveau 3)

**Synthèse exécutive.** Conformément au contrat de sélectivité du DAS 2027, la vue C4 Niveau 3 cible exclusivement les **trois conteneurs à forte complexité algorithmique, protocolaire ou concurrentielle** : le moteur hybride `CPU/` (`3.3.1`), le tandem orchestrateur/workers natifs `GPU/` (`3.3.2`) et le plan de contrôle `Cockpit/` (`3.3.3`). Les autres conteneurs (`Colab/`, `titancert-wasm`, `Cockpit/web/`) sont référencés en `3.3.4` vers leurs documents d'ingénierie détaillés (DCD) et le code source.

### 3.3.1. Moteur hybride `CPU/` — *FibCalc v6.0.0* (C4 — Niveau 3 · [`13 §13.2`](13-moteurs-calcul-fibonacci.md#132-moteur-cpu--fibcalc-v600--du-code-go-pur-au-silicium-asm))

```plantuml
@startuml
!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Component.puml

LAYOUT_WITH_LEGEND()

title Composants critiques — Moteur CPU/ FibCalc v6.0.0 (C4 Niveau 3, DAG 9/7)

Container_Boundary(cpu_container, "FibCalc v6.0.0 (github.com/agbruneau/Fib/CPU)") {
    Component(cpu_cmd, "cmd/fibcalc", "Point d'entrée Go", "Transmet argv et -ldflags (Version, Commit, BuildDate) + default.pgo (253 372 o).")
    Component(cpu_cli, "internal/cli", "Couche CLI & Pré-vol", "37 flags, 21 FIBCALC_*, ParseConfig, preflight OS (0 unsafe), writeAtomicFile (0600+Sync+Rename), 8 error_code.")
    Component(cpu_fib, "internal/fib", "Orchestrateur de calcul", "Runner, Takahashi fast, matrix (FibSym + Strassen-Winograd + LocalFFTCache), StreamRange/Indices, Arena ~2,66x, budget piecewise, GCController monotone.")
    Component(cpu_arith, "internal/arith", "Feuille pure — Moteur 3 paliers", "Nat ([]uint64), Engine sans état global, 61 noyaux ASM (31 amd64 + 30 arm64, 0 zmm) + purego, Karatsuba, Fermat FFT (704 limbes), NTT 3x64 5-smooth + Garner 192b, LRU 64 MiB.")
    Component(cpu_cert, "internal/cert", "Oracle & Attestation", "ExactBitlen/Lucas Q128, Binet 832b, M1/M2, Cassini, Pell, 16..32 premiers 63b CSPRNG, TitanCert v1/v1.1/v1.2, Ed25519, Build/VerifyFile/Compare.")
    Component(cpu_fibc, "internal/fibc", "Feuille pure — Codecs & Merkle", "FIBC v1 et LUCC v1 (24+8L o), StreamWriter 256 KiB, BoundarySHA256, MerkleBuilder RFC 6962 (16 MiB), ReduceModPrimes, sci61 O(1).")
}

Rel(cpu_cmd, cpu_cli, "Appelle Main / Run")
Rel(cpu_cli, cpu_fib, "Exécute Calculate / Stream* sous context")
Rel(cpu_cli, cpu_arith, "Construit et ferme *arith.Engine")
Rel(cpu_cli, cpu_cert, "Scelle, vérifie et compare TitanCert")
Rel(cpu_cli, cpu_fibc, "Formate sci61 et écrit flux FIBC/LUCC")
Rel(cpu_fib, cpu_arith, "Délègue Mul / Sqr / MulNTTFinal / SqrNTT et Bump")
Rel(cpu_cert, cpu_fibc, "Lit trames, réduit mod p_i et calcule racines Merkle")

@enduml
```

| Composant critique (`CPU/`) | Mécanisme interne déterminant | Paramètres vérifiés (`[VÉRIFIÉ]`) | Référence DCD / Preuve |
|---|---|---|---|
| `internal/arith` (`Engine`) | Routage 3 paliers sans état global métier ; annulation fine par jeton `*atomic.Bool` (`bindCancelToken`) | Palier 1 : `basicMul` `< 40` / `Karatsuba` `>= 40` (`Sqr` : `basicMul` `< 12`, `basicSqr` `12..80`, `karatsubaSqr` `> 80`) ; Palier 2 : Fermat FFT `> 220 000` bits (récursif `> 704` limbes) ; Palier 3 : NTT `3×64` `5-smooth` `>= 192 Mi` limbes (`1 536 MiB`), cache LRU `64 MiB` / `18` entrées, Direct vs Compact `< 48 GiB`. | [`CPU/docs/ARCH.md`](../../CPU/docs/ARCH.md), `formal/smt/{ntt_arith,garner_192}.smt2` (`Z3`) |
| `internal/fib` (`Runner`, `Arena`, `GCController`) | Arène intérieure `~2,66×` (5 slots non-aliasés) libérée avant produit géant NTT (`releaseArenaBeforeGiantFinal`) ; contrôle GC monotone | `NTTBudgetKneeBytes = 1 536 MiB` (`15,81 GiB` à `10B`, `37,51 GiB` à `100B`) ; `GOGC = -1` en `auto` (`N >= 1M`) via `runtime/metrics` (`0 ReadMemStats`) ; porte le site global allowlisté `gcGlobalMu` (`1/2` des sites globaux autorisés dans `CPU/`). | [`CPU/docs/architecture/component-diagram.md`](../../CPU/docs/architecture/component-diagram.md), [`formal/tla/GCController.tla`](../../formal/tla/GCController.tla) |
| `internal/cert` & `internal/fibc` | Vérification *fail-closed* avant écriture `-o` ; streaming $O(1)$ RAM et notation `sci61` sans `float64` | `HeaderSize = 24 o`, `StreamWriter` `256 KiB`, `MerkleBuilder` `[64][32]byte` (`1..64 MiB`, défaut `16 MiB`), `TitanCert` `37` champs struct Go (`28` champs `lucasWire`/`lucasOnlyCertWire` en `v1.2 lucas`, `<= 4 096 o` / `<= 6 144 o` `pair`) ; `internal/cert/binet.go` porte le second site global allowlisté `getBinetConstants` (`sync.OnceValue`, `2/2` des sites globaux autorisés dans `CPU/`). | [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md), `formal/smt/oracle_bitlen.smt2` |

### 3.3.2. Orchestrateur et workers natifs `GPU/` — *FibTitan* (C4 — Niveau 3 · [`13 §13.3`](13-moteurs-calcul-fibonacci.md#133-moteur-gpu--fibtitan--du-registre-64-bits-à-lout-of-core-nvme))

```plantuml
@startuml
!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Component.puml

LAYOUT_WITH_LEGEND()

title Composants critiques — Moteur GPU/ FibTitan et Workers natifs (C4 Niveau 3, DAG 11/13/4)

Container_Boundary(gpu_go, "FibTitan Orchestrator Go (github.com/agbruneau/Fib/GPU, 0-dep)") {
    Component(gpu_cmd, "cmd/fibtitan", "Point d'entrée Go", "Installe signal.NotifyContext et délègue à internal/cli.")
    Component(gpu_wasm, "cmd/titancert-wasm", "Entrée WebAssembly", "Expose 4 exports JS hors-ligne sur fibc + oracle.")
    Component(gpu_cli, "internal/cli", "Couche CLI & Campaign", "Parseur manuel (8 sous-commandes), harnais campaign (TBW/NVMe/VHDX), 13 error_code, ARC-07.")
    Component(gpu_sysinfo, "internal/sysinfo", "Feuille pure — Sonde & Toom", "Probe paresseuse RAM/disque/GPU/IO, CalibrateGPULeafLimbs (D-02), PlanExecution R0..R3, SolveOptimalToomChain, Profils A/B.")
    Component(gpu_dag, "internal/dag", "Feuille pure — Milestone DAG", "BuildPlan dédupliqué jusqu'à 100 000 cibles (SMALL, ADD_DELTA<=64, TRIPLE, DOUBLE).")
    Component(gpu_fast, "internal/fastpath", "Exécution en processus", "Régimes R0 (uint64 <= 93/92) et R1 (Takahashi + Lucas + ComputeDAG), 0 subprocess.")
    Component(gpu_proto, "internal/protocol", "Supervision IPC JSONL v4", "RunWorkerProcess sans shell (SEC-EXEC-01), Commit-Then-Challenge (MaxLineBytes=4096, stderr<=64 KiB).")
    Component(gpu_fibc, "internal/fibc", "Feuille pure — Codecs & Merkle", "FIBC/LUCC v1, sci61 O(1), Merkle RFC 6962, vérification d'inclusion.")
    Component(gpu_oracle, "internal/oracle", "Feuille pure — Oracle TitanCert", "Q128, Binet 832b, Sinclair-7, Pell, TitanCert v1/v1.1/v1.2, Ed25519, CompareCerts.")
}

Container_Boundary(gpu_native, "Workers natifs C++20 / CUDA (GPU/engines/, 0 lib tierce)") {
    Component(nat_common, "engines/common (12 en-têtes)", "C++20 pur", "NTT 15-smooth, garner_192_fast, toom_ooc, HugeU64Vec 2 MiB THP, SlabFile 3 étages + PUNCH_HOLE, checkpoint.hpp, sha256_sci61.")
    Component(nat_cpu, "fibtitan-cpu", "Worker natif C++20", "x86-64-v3 / armv8.2-a, 0 zmm, L1 sub-NTT 4096, SHA-NI 4,34 Go/s.")
    Component(nat_cuda, "fibtitan-cuda", "Worker natif CUDA C++20", "CudaLeafEngine (12 kernels sm_80..sm_120 0-spill, --cudart static), double staging épinglé 128 MiB, GPU-Garner 19,35 ms.")
}

Rel(gpu_cmd, gpu_cli, "Appelle cli.Run")
Rel(gpu_wasm, gpu_fibc, "Streaming File.slice 16 MiB")
Rel(gpu_wasm, gpu_oracle, "Valide et compare TitanCert")
Rel(gpu_cli, gpu_sysinfo, "Planifie régimes et budgets")
Rel(gpu_cli, gpu_dag, "Construit DAG pour list")
Rel(gpu_cli, gpu_fast, "Délègue R0 / R1 inproc")
Rel(gpu_cli, gpu_proto, "Délègue R2 / R3 natifs")
Rel(gpu_cli, gpu_fibc, "Inspecte et écrit trames")
Rel(gpu_cli, gpu_oracle, "Scelle et vérifie certificats")
Rel(gpu_fast, gpu_fibc, "Encode FIBC/LUCC et sci61")
Rel(gpu_fast, gpu_oracle, "Produit attestations R0/R1")
Rel(gpu_proto, gpu_fibc, "Vérifie frontières et Merkle")
Rel(gpu_proto, gpu_oracle, "Tire défis CSPRNG et vérifie PROOF_ITEM")
Rel(gpu_proto, nat_cpu, "IPC JSONL v4 (--stdio-v4)")
Rel(gpu_proto, nat_cuda, "IPC JSONL v4 (--stdio-v4)")
Rel(nat_cpu, nat_common, "Inclut noyaux NTT/Toom/SlabFile")
Rel(nat_cuda, nat_common, "Inclut noyaux Toom/SlabFile/JSONL")

@enduml
```

| Composant critique (`GPU/`) | Mécanisme interne déterminant | Paramètres vérifiés (`[VÉRIFIÉ]` / `[MESURÉ]`) | Référence DCD / Preuve |
|---|---|---|---|
| `internal/sysinfo` (`PlanExecution`, `SolveOptimalToomChain`) | Calibration VRAM adaptative (`D-02`) et solveur minimisant `T_GPU + T_NVMe` sous réserves strictes | `B_leaf_GPU` : `1,50 GiB` (WDDM `<= 20 GiB`) à `10,00 GiB` (`G4 96 GiB`) ; chaînes Toom décroissantes `{6,5,4,3,2}` + `SB2x2`/`SB3x3` ; réserves `6 GiB` RAM OS et `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`. | [`GPU/docs/ARCH.md`](../../GPU/docs/ARCH.md), [`GPU/docs/PERFORMANCE.md`](../../GPU/docs/PERFORMANCE.md) |
| `internal/protocol` ↔ Workers C++20/CUDA | Séparation de confiance `TB-3` par protocole `Commit-Then-Challenge` JSONL v4 | `ProtocolVersion = 4`, `MaxLineBytes = 4 096 o`, `MaxStderrBytes = 64 KiB`, workers allowlistés `fibtitan-{cpu,cuda}` (`SEC-EXEC-01`), `16..32` premiers 63 bits tirés *après* `COMMIT_ITEM`. | [`GPU/docs/architecture/component-diagram.md`](../../GPU/docs/architecture/component-diagram.md), [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md) |
| `engines/common` (`SlabFile`, `toom_ooc`) & `fibtitan-cuda` | Débordement Out-of-Core NVMe à 3 étages et restitution physique `D-08` | Chaîne Linux `io_uring_direct` → `pread_pool_direct` `O_DIRECT` → `buffered_fadvise` ; `HugeU64Vec` `2 MiB` THP ; `PUNCH_HOLE` `4 MiB` défaut (`4–16 MiB`) ; `300/300` instanciations CUDA `0` spill PTX ; `0 o` résiduel après `F(500B)` (`80,82 GiB`) et `F(1T)` (`161,64 GiB`, restitution VHDX `100,19 %`, `E-04` clos). | [`GPU/docs/ARCH.md`](../../GPU/docs/ARCH.md) §7B–7C, [`GPU/docs/PERFORMANCE.md`](../../GPU/docs/PERFORMANCE.md) |

### 3.3.3. Plan de contrôle local `Cockpit/` — *FibCockpit v1.3* (C4 — Niveau 3)

```plantuml
@startuml
!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Component.puml

LAYOUT_WITH_LEGEND()

title Composants critiques — Plan de contrôle Cockpit/ FibCockpit v1.3 (C4 Niveau 3, DAG 10/22/2)

Container_Boundary(ckp_container, "FibCockpit Server (github.com/agbruneau/Fib/Cockpit, 0-dep)") {
    Component(ckp_cmd, "cmd/cockpit", "Point d'entrée serveur", "ValidateLoopbackAddr (127.0.0.1), assemblage des dépendances, arrêt parallèle CTRL_CLOSE_EVENT < 3 s.")
    Component(ckp_api, "internal/api", "ServeMux REST & SSEHub", "22 routes /api/v1/* (21 REST + 1 fetch() SSE <= 5 Hz), Host/CrossOriginProtection/X-Cockpit-Token/CSP, tickets 30 s, tampon Last-Event-ID 256.")
    Component(ckp_webui, "internal/webui", "Feuille pure — Assets SPA", "//go:embed -tags embed_web (dist/ React 19) + injection balise meta cockpit-token (Cache-Control: no-store).")
    Component(ckp_sched, "internal/scheduler", "Ordonnanceur Bulkhead FIFO", "File MaxQueued=32, DefaultMaxWorkers=4, 4 verrous ordonnés (engineBuildMu -> heavyLocalSem -> gpuLocalSem -> colabSem), annulation coopérative.")
    Component(ckp_disc, "internal/discovery", "Découverte & Builds 0 CU", "Sonde binaires Windows/WSL2 et exécution liste blanche des 8 cibles de build (-pgo=auto CPU, 0 shell).")
    Component(ckp_adapt, "internal/adapters", "ACL Boîte noire & Supervision", "Runner CPU/GPU/Colab, BuildSanitizedEnv, exitnorm (5 tiers -> 16 error_code), Nested Job Objects (proc_windows.go), embedded/wsl_supervisor.py.")
    Component(ckp_art, "internal/artifacts", "Confinement fichiers (6 os.Root)", "6 poignées *os.Root (certs, exports, spill, checkpoints, leases, GPU/contracts RO), Lstat anti-symlink, tickets 30 s (max 1024).")
    Component(ckp_store, "internal/store", "Historique atomique (7e os.Root)", "history/jobs.jsonl (0600, O_APPEND+fsync, 5000 entrées / 20 MiB, jobs compute seuls), export JSON et CSV CWE-1236.")
    Component(ckp_dom, "internal/domain", "Feuille pure — DTOs & Contrats", "DTOs uint64->string, wslpath, indices 128 bits, validation budgétaire 0 CU / 0 USD, 16 error_code canoniques.")
}

Container_Ext(ext_engines, "CLIs boîte noire (fibcalc, fibtitan, fibcolab)", "Processus locaux / WSL2", "Exécutés sans shell avec -machine / --json et stderr [worker].")

Rel(ckp_cmd, ckp_api, "Démarre HTTP/SSE et arrête en parallèle")
Rel(ckp_cmd, ckp_sched, "Configure et arrête ordonnanceur")
Rel(ckp_cmd, ckp_adapt, "Initialise Nested Job Objects et Runner")
Rel(ckp_cmd, ckp_art, "Ouvre les 6 poignées os.Root")
Rel(ckp_cmd, ckp_disc, "Configure service de découverte")
Rel(ckp_cmd, ckp_store, "Ouvre history/ os.Root")
Rel(ckp_cmd, ckp_dom, "Valide adresse loopback")
Rel(ckp_api, ckp_webui, "Sert SPA et injecte jeton")
Rel(ckp_api, ckp_sched, "Soumet, suit et annule jobs")
Rel(ckp_api, ckp_disc, "Déclenche doctor et builds locaux")
Rel(ckp_api, ckp_art, "Gère artefacts, checkpoints et tickets")
Rel(ckp_api, ckp_store, "Lit et exporte historique JSON/CSV")
Rel(ckp_api, ckp_dom, "Valide DTOs et mappe erreurs")
Rel(ckp_sched, ckp_adapt, "Exécute cibles et kill-switch Colab")
Rel(ckp_sched, ckp_art, "Provisionne chemins confinés")
Rel(ckp_sched, ckp_store, "Persiste jobs terminés / CANCELED")
Rel(ckp_sched, ckp_dom, "Gère états de jobs et erreurs")
Rel(ckp_adapt, ckp_art, "Résout répertoires confinés")
Rel(ckp_adapt, ckp_dom, "Normalise sorties et budgets")
Rel(ckp_adapt, ext_engines, "Pilote sans shell (SEC-EXEC-01 + wsl_supervisor.py)")
Rel(ckp_disc, ckp_dom, "Retourne diagnostics typés")
Rel(ckp_art, ckp_dom, "Expose métadonnées et erreurs")
Rel(ckp_store, ckp_dom, "Sérialise JobDTO")

@enduml
```

| Composant critique (`Cockpit/`) | Mécanisme interne déterminant | Paramètres vérifiés (`[VÉRIFIÉ]`) | Référence DCD / Preuve |
|---|---|---|---|
| `internal/scheduler` (`Scheduler`) | Cloisonnement Bulkhead par ordre total strict des 4 verrous + arrêt parallèle | `MaxQueued = 32`, `DefaultMaxWorkers = 4`, `MaxTrackedJobs = 200`, `DefaultBuildTimeout = 15 m` ; ordre `engineBuildMu[engine]` (`RWMutex` *writer-preference*) `-> heavyLocalSem (N > 50M) -> gpuLocalSem -> colabSem`. | [`Cockpit/internal/scheduler/scheduler.go`](../../Cockpit/internal/scheduler/scheduler.go), [`formal/tla/CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla) (`35 364` états) |
| `internal/adapters` (`Runner`, `exitnorm`, `wsl_supervisor.py`) | ACL multi-OS sans shell et supervision sans orphelins | `BuildSanitizedEnv`, `NormalizeExitCode` (5 tiers → `16` `error_code`), Windows Nested Job Objects (`procSetInformationJobObject`), `wsl_supervisor.py` (`os.setsid()`, EOF `stdin`, `realpath`/`commonpath`, grâce `5 s` + marge `3 s`), grâce Colab `35 s` + filet `EX-B8.3`. | [`Cockpit/README.md`](../../Cockpit/README.md), [`formal/tla/ProcessSupervision.tla`](../../formal/tla/ProcessSupervision.tla) (`136` états), `FuzzNormalizeExitCode` |
| `internal/api`, `internal/artifacts`, `internal/store` | Surface HTTP loopback durcie, `fetch()` SSE amorti et confinement disque `6+1` `*os.Root` | `22` routes (`/api/v1/*`), `MaxRequestBodyBytes = 1 MiB`, `X-Cockpit-Token` 256 bits, throttling SSE `>= 200 ms` (`<= 5 Hz`), heartbeat `15 s`, rejeu `256` événements, `SSEHub.Close < 50 ms`, persistance `CANCELED < 500 ms` (`jobs.jsonl` `5 000` entrées / `20 MiB`). | [`Cockpit/README.md`](../../Cockpit/README.md), [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md) |

### 3.3.4. Renvoi vers les DCD et le code pour les modules hors décomposition C4-3

| Module / Composant | Raison de l'omission en C4-3 | Référence normative de détail (DCD / code) |
|---|---|---|
| **`Colab/` (*FibColab v1.0.0*, DAG `9/10/5`)** | Structure linéaire transparente (`cmd/fibcolab -> cli -> orchestrator` + `5` feuilles pures `budget`, `bundle`, `colabcli`, `remoteprobe`, `report`) entièrement lisible au niveau conteneur. | [`Colab/README.md`](../../Colab/README.md), [`Colab/docs/ARCH.md`](../../Colab/docs/ARCH.md), [`Colab/docs/CONTRACTS.md`](../../Colab/docs/CONTRACTS.md), [`Colab/docs/SECURITY.md`](../../Colab/docs/SECURITY.md), [`Colab/internal/arch_test.go`](../../Colab/internal/arch_test.go) |
| **`GPU/cmd/titancert-wasm` & `GPU/web/verifier/`** | Enveloppe mince (`4` exports JS) réutilisant sans logique propre les feuilles `GPU/internal/fibc` et `GPU/internal/oracle` déjà représentées en `3.3.2`. | [`GPU/docs/ARCH.md`](../../GPU/docs/ARCH.md) §4 & §7D, [`GPU/docs/architecture/component-diagram.md`](../../GPU/docs/architecture/component-diagram.md) |
| **SPA `Cockpit/web/`** | Arbre de composants React standard (`7` vues, clients typés `src/lib/` et `src/types/api.ts`) gouverné par les contrats REST/SSE de `3.3.3` et détaillé dans le guide du module. | [`Cockpit/README.md`](../../Cockpit/README.md) |

---

## 3.4. Stratégie de coexistence patrimoniale, couche anticorruption et rétrocompatibilité

**Déclaration d'activation (`0.5`).** **Section non applicable au titre d'une migration patrimoniale (`has_legacy_migration: false`)**, conformément au profil modulaire retenu dans [`00-gouvernance.md`](00-gouvernance.md) §0.5 et au profil `GREENFIELD` établi dans [`Docs/SAD.md`](../SAD.md) §0.1 (`[VÉRIFIÉ]`). La plateforme `Fib` ne coexiste avec aucun système patrimonial externe, ne nécessite aucune couche anticorruption (*ACL*) de transition *strangler fig* ni aucun séquencement de décommissionnement d'application tierce.

À titre de traçabilité factuelle (état courant livré sans dette active), le tableau ci-dessous consigne les bascules internes **déjà achevées** ainsi que les garanties permanentes de **rétrocompatibilité contractuelle** :

| Élément historique ou contractuel | Statut vérifié (`[VÉRIFIÉ]`) | Impact applicatif et mécanisme de garde actif | Source dépôt |
|---|---|---|---|
| **Refonte `CPU/` v5 → v6.0.0 (`CPU_new/` → `CPU/`)** | **Bascule achevée** (`2026-12-30`, commit `9bd667d`) — `0` coexistence de code | Réduction du DAG vers `9` paquets (`7` prod) / `7` arêtes sans état global métier ; les `7` anciens drapeaux (`-tui`, `-calibrate`, `-completion`, etc.), `-algo fft` et `-tags gmp` sont retirés et rejetés explicitement en `exit 4` (`ERR_USAGE`). | [`CPU/docs/adr/0019-native-uint64-stateless-rewrite.md`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md) |
| **Remplacement `Architecture/` → `Docs/`** | **Bascule achevée** (`2026-12-31`, commit `5a49365`) | Répertoire historique supprimé et interdit en réintroduction par `runMonorepoExtraChecks` dans `verify_invariants.go`. | [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go) |
| **Retrait CI GitHub Actions → Local IDP** | **Bascule achevée** (`e4603dc` / `ea562e9`) | Remplacement complet des workflows cloud par les portes locales reproductibles (`scripts/check.{ps1,sh}`, `make check`, `make verify-formal`) à `0 CU / 0 USD`. | [`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md) §1 |
| **Immuabilité `"FIBC"` v1 & évolution `TitanCert v1 -> v1.1 -> v1.2`** | **Rétrocompatibilité active permanente** | La trame binaire `"FIBC"` v1 (`24 + 8L` o) demeure strictement immuable ; Lucas s'ajoute via un magic dédié `"LUCC"` v1 ([`GPU/ADR-0002`](../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)) ; les vérificateurs (`CPU/`, `GPU/`, `titancert-wasm`) acceptent les certificats `v1`, `v1.1` et `v1.2` avec séparation stricte des domaines cryptographiques et `DisallowUnknownFields`. | [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md) §2, [`scripts/verify_docs.go`](../../scripts/verify_docs.go) |
