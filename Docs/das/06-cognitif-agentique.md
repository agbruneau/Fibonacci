# 6. Architecture Cognitive, Agentique et Enveloppe Déterministe

> **Chapitre 6 du Dossier d'Architecture de Solution (DAS 2027) — Fichier témoin normatif (`Non applicable au runtime`)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Profil actif** : `has_cognitive_components: false`, `has_vector_or_agent_memory: false` ([`00-gouvernance.md`](00-gouvernance.md#05-profil-de-criticité-et-activation-modulaire)) · **Pivots de traçabilité** : `INV-06`, `QAS-10` ([`01-contexte-moteurs.md`](01-contexte-moteurs.md)) et `BC-05` ([`02-contexte-c4.md`](02-contexte-c4.md#22-cartographie-des-contextes-bornés-context-map-ddd-et-propriété)).
> **Source lexicale normative** : [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md).
> **En un coup d'œil (déclaration d'activation)** : Conformément au profil modulaire [`00-gouvernance.md`](00-gouvernance.md#05-profil-de-criticité-et-activation-modulaire) (§0.5) et au schéma normatif DAS `2027.1-final` ([`INDEX.md`](INDEX.md)), ce chapitre constitue un **fichier témoin normatif déclarant les sections `6.1` à `6.4` non applicables au runtime applicatif** de la plateforme `Fib`. L'intégralité des moteurs, orchestrateurs et interfaces exécutés (`CPU/`, `GPU/`, `Colab/`, `Cockpit/` et `titancert-wasm`) est **100 % mathématiquement et algorithmiquement déterministe (`0` LLM, `0` RAG, `0` magasin vectoriel, `0` serveur/client MCP, `0` protocole A2A)**. L'assistance par IA est strictement confinée hors runtime au **cycle d'ingénierie AI-DLC / HITL** (`BC-05`), encadré par `3` skills formels et des portes mécaniques bloquantes.

---

## Déclaration de non-applicabilité au runtime et preuve vérifiée d'absence

### Preuve d'absence de composants cognitifs au runtime (`[VÉRIFIÉ]`)

L'inspection directe des manifestes de dépendances, du code source et des flux réseau des quatre contextes applicatifs runtime (`BC-01` à `BC-04`) confirme la satisfaction intégrale de l'invariant [`INV-06`](01-contexte-moteurs.md#13-exigences-fonctionnelles-structurantes-et-invariants-métier-inv-01-à-inv-12) et du positionnement établi dans [`Docs/SAD.md`](../SAD.md#01-métadonnées-et-gouvernance) (§0.1) et [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md#3-positionnement-face-aux-architectures-genai-et-agentic-ai-chapitres-2-4--8) (§3) :

| Axe de vérification | Périmètre inspecté dans le dépôt | Constat vérifié (`[VÉRIFIÉ]`) | Sources exactes |
|---|---|---|---|
| **Manifestes Go (`4` modules)** | `CPU/`, `GPU/`, `Colab/`, `Cockpit/` (`go 1.26.1`) | `GPU/`, `Colab/` et `Cockpit/` ont **`0` dépendance Go tierce (`0 go.sum`)** ; `CPU/` n'importe que `3` dépendances directes non cognitives (`golang.org/x/sync v0.22.0`, `golang.org/x/sys v0.47.0`, `pgregory.net/rapid v1.3.0` test) et `0` indirecte. | [`CPU/go.mod`](../../CPU/go.mod), [`GPU/go.mod`](../../GPU/go.mod), [`Colab/go.mod`](../../Colab/go.mod), [`Cockpit/go.mod`](../../Cockpit/go.mod) |
| **Manifeste Web & portail WASM** | `Cockpit/web/` et `GPU/web/verifier/` | Dépendances runtime limitées à `react ^19.2.0` et `react-dom ^19.2.0` (compilées statiquement via `//go:embed -tags embed_web`, `0` Node au runtime) ; **`0` `package.json`** dans `GPU/` ; `0` SDK LLM, RAG, MCP ou vecteur. | [`Cockpit/web/package.json`](../../Cockpit/web/package.json), [`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md) |
| **Balayage intégral du code runtime** | **`344` fichiers sources** (`.go`, `.py`, `.ts`, `.tsx`, `.js`, `.cpp`, `.hpp`, `.cu`, `.cuh`) et **`363` fichiers** avec assembleur, scripts, configurations et notebook sous `CPU/`, `GPU/`, `Colab/`, `Cockpit/` | **`0` occurrence** de client LLM (`OpenAI`, `Anthropic`, `Gemini`, `Claude`, `Ollama`, `vLLM`, `LangChain`, `LlamaIndex`, `Bedrock`, `VertexAI`), de magasin vectoriel (`pgvector`, `FAISS`, `Qdrant`, `Chroma`, `Milvus`, `Pinecone`, `Weaviate`), d'embeddings, de pipeline RAG, de serveur/client MCP ou de protocole A2A. | Arborescences `CPU/`, `GPU/`, `Colab/`, `Cockpit/` |
| **Scripts Python embarqués & notebook** | `remote_agent.py`, `wsl_supervisor.py`, `fibcolab_ondemand.ipynb` | Imports strictement limités à la **bibliothèque standard Python** (`base64`, `ctypes`, `datetime`, `hashlib`, `json`, `math`, `os`, `pathlib`, `platform`, `re`, `secrets`, `select`, `shutil`, `signal`, `stat`, `subprocess`, `sys`, `tempfile`, `threading`, `time`) ; `0` dépendance IA tierce. | [`Colab/internal/colabcli/embedded/remote_agent.py`](../../Colab/internal/colabcli/embedded/remote_agent.py), [`Cockpit/internal/adapters/embedded/wsl_supervisor.py`](../../Cockpit/internal/adapters/embedded/wsl_supervisor.py), [`Colab/notebooks/fibcolab_ondemand.ipynb`](../../Colab/notebooks/fibcolab_ondemand.ipynb) |
| **Flux réseau & URLs non-test** | Appels `net/http` et constantes `https?://` hors tests | Limités exclusivement au **loopback HTTP local** `127.0.0.1:8787` (`Cockpit/`, `0` requête externe vérifiée par Playwright `10/10` et WASM `5/5`) et aux **scopes OAuth Google Colab** en mode opt-in (`Colab/internal/orchestrator/probe.go`, `colabcli/{parse,fake_client}.go`). | [`Cockpit/cmd/cockpit/main.go`](../../Cockpit/cmd/cockpit/main.go), [`Colab/internal/orchestrator/probe.go`](../../Colab/internal/orchestrator/probe.go) |

### Désambiguïsation lexicale explicite (composants non cognitifs)

Pour prévenir toute fausse lecture lors d'un audit automatisé ou humain du dépôt, trois identifiants techniques sont explicitement distingués du domaine cognitif/agentique :

- **`Colab/internal/colabcli/embedded/remote_agent.py`** ([source](../../Colab/internal/colabcli/embedded/remote_agent.py)) : le terme `agent` relève exclusivement de l'ingénierie des systèmes distribués. Il s'agit d'un **exécuteur distant déterministe** en Python 3.10+ stdlib pur, chargé de décoder une spécification JSON base64, d'invoquer `fibcalc`/`fibtitan` sans shell (`subprocess`), de confiner la graine Ed25519 en `/dev/shm` (`0600`, `O_NOFOLLOW`, écrasement à zéros) et d'émettre sa sortie bornée par sentinelles — **aucune inférence IA ni autonomie décisionnelle**.
- **`Cockpit/internal/adapters/embedded/wsl_supervisor.py`** ([source](../../Cockpit/internal/adapters/embedded/wsl_supervisor.py)) : **superviseur de processus OS déterministe** en Python stdlib pur assurant l'isolation de groupe de processus (`os.setsid()`), le watchdog EOF `stdin`, la grâce `--grace-seconds` et le nettoyage anti-symlink (`realpath`/`commonpath`) sous WSL2.
- **`std::vector` dans `GPU/engines/`** : conteneur séquentiel standard C++20 servant au stockage de limbes `uint64` et de tampons numériques, sans aucun lien avec un magasin vectoriel ou des plongements sémantiques (*embeddings*).

### Séparation état courant (transitoire) vs état cible

| Horizon | Posture runtime (`BC-01`..`BC-04`) | Posture ingénierie AI-DLC (`BC-05`) |
|---|---|---|
| **État courant livré (transitoire)** (`[VÉRIFIÉ]`) | `100 %` déterministe ; `has_cognitive_components = false`, `has_vector_or_agent_memory = false` (`INV-06`). | Mainteneur unique (`agbruneau`) assisté hors runtime par des assistants de génie logiciel encadrés par `3` skills `.agents/skills/verify-formal-*` et les portes locales (`0 CU / 0 USD`). |
| **État cible** | Maintien permanent du **déterminisme intégral au runtime** (aucun composant cognitif prévu). Toute remise en cause future imposerait une ADR dédiée, la réactivation complète des chapitres `6` et `10.3`, ainsi qu'une réévaluation de `0.5` et `7.1`. | Conservation de la frontière stricte hors runtime ; en cas d'adoption organisationnelle, formalisation d'une politique d'entreprise encadrant les fournisseurs d'assistants IA sur postes développeurs (voir `6.4`). |

---

## 6.1. Topologie d'orchestration cognitive

**Statut runtime : Non applicable au runtime** (`has_cognitive_components: false` selon [`00-gouvernance.md`](00-gouvernance.md#05-profil-de-criticité-et-activation-modulaire)). La plateforme `Fib` n'embarque ni modèle fondationnel, ni médiation d'outils/contexte par protocole MCP, ni protocole inter-agents A2A, ni pipeline RAG, ni routage ou repli multi-modèles dans ses artefacts exécutables (`BC-01` à `BC-04`).

**Cartographie de la frontière d'ingénierie AI-DLC (hors runtime — `BC-05`).** Conformément à [`Docs/SAD.md`](../SAD.md#52-extension-du-sdlc-par-lai-dlc-et-gouvernance-hitl) (§5.2) et [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md#3-positionnement-face-aux-architectures-genai-et-agentic-ai-chapitres-2-4--8) (§3), les assistants d'ingénierie opèrent uniquement côté développement, structurés selon le modèle *Agent Skills* autour de **trois skills formels locaux** ancrés dans `BC-05` :

| Skill AI-DLC (`.agents/skills/`) | `sync_commit` vérifié | Moteur de preuve & version épinglée (`formal/tools.env`) | Périmètre vérifié et couverture mécanique | Mutations associées (`test-mutations.ps1`) |
|---|---|---|---|---|
| **[`verify-formal-arith`](../../.agents/skills/verify-formal-arith/SKILL.md)** | `f17fec444627a1ebeee547152cc8ef0e7582cac9` | `Z3 5.4.1` (logique `QF_BV` pure, `0` script Python Z3) + [`formal/smt/gen_smt.go`](../../formal/smt/gen_smt.go) / [`ast_lock.json`](../../formal/smt/ast_lock.json) | `4` fichiers `.smt2` totalisant **`55/55` obligations `unsat`** (`ntt_arith.smt2`: `23`, `garner_192.smt2`: `18`, `memory_sat.smt2`: `10`, `oracle_bitlen.smt2`: `4`, portée : [`13 §13.4.3`](13-moteurs-calcul-fibonacci.md#1343-portée-exacte-des-preuves-formelles-formal)) ; verrou AST SHA-256 sur **`8` fichiers Go, `31` constantes et `18` fonctions** de `CPU/` ; chaîne composée jusqu'aux `61` noyaux ASM (`31` `amd64` + `30` `arm64`). | `M-SMT-1` à `M-SMT-5` (`Z3 = sat` + rejet `gen_smt --check --overlay`) |
| **[`verify-formal-states`](../../.agents/skills/verify-formal-states/SKILL.md)** | `f17fec444627a1ebeee547152cc8ef0e7582cac9` | `pgregory.net/rapid v1.3.0` (`CPU/`) + Go stdlib `testing.F` `0-dep` (`Cockpit/`, `0 go.sum`) | Pureté Merkle RFC 6962 (`TestMerkleBuilderRapid`), `5` propriétés algébriques (`property_test.go`), comptage de références `GCController` (`arena_gc_test.go`), parité ASM vs PureGo (`TestNTTKernelsParity20`, `TestArithKernelsParity`), normalisation `FuzzNormalizeExitCode` et machine à états `FuzzSchedulerStateMachine`. | `M-PROP-1` à `M-PROP-6` (`go test -overlay` en `%TEMP%`) |
| **[`verify-formal-concurrency`](../../.agents/skills/verify-formal-concurrency/SKILL.md)** | `f17fec444627a1ebeee547152cc8ef0e7582cac9` | `TLA+ TLC 1.8.0` (`tla2tools.jar` sur OpenJDK 21+, **sans `-deadlock`**, `-metadir %TEMP%`) | Exploration exhaustive de [`GCController.tla`](../../formal/tla/GCController.tla) (`44 199` états, `6` invariants, `2` vivacités + témoin négatif [`GCController_SharedBug.cfg`](../../formal/tla/GCController_SharedBug.cfg) en `4` étapes), [`CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla) (`35 364` états, `5` invariants dont correctif `EX-B8.3`, `4` vivacités) et [`ProcessSupervision.tla`](../../formal/tla/ProcessSupervision.tla) (`136` états, `4` invariants). | `M-TLA-1` à `M-TLA-3` (`TLC` non nul + contre-exemple) |

---

## 6.2. Matrice d'autonomie, rayon d'impact et enveloppe de contrôle déterministe

**Statut runtime : Non applicable au runtime** (`has_cognitive_components: false`). Aucun outil n'est invoqué de façon autonome par un modèle IA en production ; les opérations sensibles du runtime (dépenses `CU`/`USD`, campagnes NVMe, exécutions système) obéissent à des pré-vols *fail-closed* déterministes et à un consentement humain explicite (`INV-07`, `INV-08`, `INV-09`).

**Enveloppe de contrôle déterministe du cycle d'ingénierie AI-DLC / HITL (`BC-05`).** Toute proposition produite par un assistant d'ingénierie traverse une boucle de contrôle mécanique bloquante avant toute validation humaine finale (coupe-circuit humain et mécanique) :

```mermaid
flowchart TB
    AI["Assistant IA d'ingénierie (hors runtime — AI-DLC)"]
    SKILLS["3 Skills formels (.agents/skills/verify-formal-*)"]
    DIFF["Proposition de modification (code, docs, .smt2, .tla)"]
    G1["Portes AST & Doc-Code (verify_docs.go 7/7 + verify_invariants.go)"]
    G2["Portes Qualité Monorepo (make check, -race, couverture ≥ 90 %, 0 CU)"]
    G3["Preuves Formelles < 60 s (gen_smt, Z3 55/55, TLA+ 3 modèles, rapid/testing.F)"]
    G4["Qualification Mutations (test-mutations.ps1 14/14 en %TEMP%, 0 modif dépôt)"]
    DEC{"Toutes les portes PASS ?"}
    FIX["Rejet déterministe : correction cause racine (0 //nolint, 0 --no-verify)"]
    HITL["Approbation humaine exclusive HITL (agbruneau : revue diff, ADR, coupe-circuit)"]
    MAIN["Intégration sur main (0 IA dans le runtime livré)"]

    AI --> SKILLS
    SKILLS --> DIFF
    DIFF --> G1
    G1 --> G2
    G2 --> G3
    G3 --> G4
    G4 --> DEC
    DEC -->|"Échec (exit != 0 ou sat)"| FIX
    FIX --> AI
    DEC -->|"Succès 100 %"| HITL
    HITL -->|"Rejet / arbitrage humain"| FIX
    HITL -->|"Validation explicite"| MAIN
```

### Matrice d'autonomie et rayon d'impact par catégorie d'action

| Catégorie d'action | Contexte | Niveau d'autonomie IA autorisé | Rayon d'impact maximal | Enveloppe de contrôle déterministe & coupe-circuit (*kill switch*) |
|---|---|---|---|---|
| **Calculs, API `/api/v1/*`, stockage `D-08` et burst cloud au runtime** | Runtime (`BC-01`..`BC-04`) | **Nul (Interdit / N/A)** | Nul côté IA (système `100 %` déterministe) | Absence vérifiée de tout SDK IA (`INV-06`) ; coupe-circuits logiciels *fail-closed* (`RAM`/`VRAM`/`TBW`/`CU`/`USD`) et `Stop all` / `fibcolab stop --all`. |
| **Inspection en lecture seule et diagnostic statique du dépôt** | Ingénierie AI-DLC | **Autonome supervisé** | Aucun effet de bord (lecture seule) | Périmètre confiné à l'espace de travail ; exclusion stricte des secrets locaux (`ADC`, clés SSH/Ed25519 hors dépôt). |
| **Édition de code, tests, preuves `.smt2`/`.tla` et documentation `Docs/`** | Ingénierie AI-DLC | **Assisté sous portes bloquantes** | Arbre de travail local Git (réversible) | Exécution obligatoire de [`scripts/check.ps1`](../../scripts/check.ps1) / [`scripts/check.sh`](../../scripts/check.sh), [`scripts/verify_docs.go`](../../scripts/verify_docs.go) (`7/7`), [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go), [`formal/scripts/verify-formal.ps1`](../../formal/scripts/verify-formal.ps1) / [`verify-formal.sh`](../../formal/scripts/verify-formal.sh) (`< 60 s`, `QAS-10`) et [`formal/scripts/test-mutations.ps1`](../../formal/scripts/test-mutations.ps1) (`14/14`). |
| **Contournement de contrôle (`--no-verify`, `//nolint`, `-deadlock`, affaiblissement d'assertion SMT/TLA+)** | Ingénierie AI-DLC | **Strictement interdit** | Intégrité mathématique et chaîne de preuve (`Sev1`) | Interdit par gouvernance HITL ([`Docs/SAD.md`](../SAD.md#52-extension-du-sdlc-par-lai-dlc-et-gouvernance-hitl)), bloqué par `NoUnjustifiedNolint` / `NoNolintOrTodoComments`, `PROTO-04` (`--self-test`), `gen_smt --check` et `14/14` mutations. |
| **Opérations Git destructrices (`force push`, `reset --hard`, suppression de branche distante)** | Ingénierie AI-DLC | **Interdit sans feu vert humain** | Intégrité de l'historique publié | Escalade HITL obligatoire ; autorité exclusive du mainteneur humain (`agbruneau`) servant de coupe-circuit d'urgence. |
| **Dépenses cloud réelles (`--yes-spend-cu`, `--yes-spend-usd`) et tirs matériels OOC `Profil A/B`** | Exploitation / Essais | **Interdit sans déclenchement humain** | Budget OpEx (`CU`/`USD`) et endurance SSD (`TBW`) | `ZeroCUAutomatedGates` (`INV-08`), double barrière humaine explicite, plafonds `--max-cu`/`--max-usd`/`--max-tbw-gib` et `teardown_notice` SSH. |
| **Approbation d'ADR, dérogations, seuils de risque et gel de version (`git tag`)** | Gouvernance (`Build`/`Run`) | **Hors mandat (`A` interdit à `AI`)** | Décision d'architecture et conformité | Matrice RACI ([`00-gouvernance.md`](00-gouvernance.md#03-parties-prenantes-et-matrice-raci)) : imputabilité humaine exclusive (`agbruneau` en état transitoire ; comité `ARB`/`SEC`/`FIN` en état cible). |

---

## 6.3. Gestion de l'état, versionnement des instructions et atténuation de la dérive

**Statut runtime : Non applicable au runtime** (`has_cognitive_components: false`, `has_vector_or_agent_memory: false`). La plateforme n'entretient aucun état conversationnel multi-tours, aucune mémoire d'agent et aucun catalogue d'invites (*prompts*) au runtime ; côté calcul, `CPU/` verrouille même l'absence d'état global métier (`ADR-0019`, `INV-04`).

**Gouvernance versionnée des instructions AI-DLC et contrôle mécanique de dérive (`[VÉRIFIÉ]`).** Dans le cycle d'ingénierie (`BC-05`), la prévention de la dérive repose sur quatre verrous exécutables plutôt que sur la seule discipline rédactionnelle (*Prompt-only governance* explicitement rejeté dans [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md#3-positionnement-face-aux-architectures-genai-et-agentic-ai-chapitres-2-4--8)) :

1. **Versionnement Git couplé et hygiène `SkillsHygiene`** : les `3` fichiers `.agents/skills/verify-formal-*/SKILL.md` évoluent dans le même dépôt Git que le code, avec un jalon `sync_commit` explicite (`f17fec444627a1ebeee547152cc8ef0e7582cac9`) et une commande `git diff <sync_commit>..HEAD` ciblant les fichiers couverts. [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go) (`runMonorepoExtraChecks`, `SkillsHygiene` et `checkSkillMD`) interdit mécaniquement le manifeste hérité `.agents/skills.json`, impose UTF-8 sans BOM + LF strict, exige un frontmatter YAML débutant à l'octet `0` avec `name` et `description` non vides, et vérifie `100 %` des liens Markdown des skills.
2. **Verrouillage cryptographique AST code ↔ SMT** : [`formal/smt/gen_smt.go`](../../formal/smt/gen_smt.go) (`--check`) compare les empreintes SHA-256 normalisées de `8` fichiers Go, `31` constantes et `18` fonctions de `CPU/` contre [`formal/smt/ast_lock.json`](../../formal/smt/ast_lock.json) ainsi que les blocs `; BEGIN GEN_SMT CONSTANTS (...)` des `4` fichiers `.smt2`. Toute retouche silencieuse du code arithmétique casse immédiatement la porte `verify-formal`.
3. **Garde-fou contre la fluidité textuelle (`verify_docs.go` `7/7`)** : [`scripts/verify_docs.go`](../../scripts/verify_docs.go) (accompagné de `--self-test` `7/7` `PROTO-04`) rejette mécaniquement toute divergence entre la prose architecturale (`README.md`, `Docs/**`, `GPU/docs/**`) et l'AST réel (en-tête `FIBC`, barèmes Colab `CU/h`, compteurs DAG des `4` `arch_test.go`, seuil Fermat `704`, liens et ancres GFM, PowerShell 5.1 ASCII pur, constantes protocolaires et `34` fonctions AST normalisées SHA-256).
4. **Épinglage cryptographique et preuve de sensibilité par mutations** : [`formal/tools.env`](../../formal/tools.env) épingle `Z3 5.4.1` et `tla2tools.jar 1.8.0` par SHA-256 exacts (`0` plage de version), installés hors dépôt par [`formal/scripts/bootstrap.ps1`](../../formal/scripts/bootstrap.ps1) et [`bootstrap.sh`](../../formal/scripts/bootstrap.sh). [`formal/scripts/test-mutations.ps1`](../../formal/scripts/test-mutations.ps1) injecte `14/14` fautes en répertoire `%TEMP%` via `-overlay` et vérifie `git status`/`git diff` avant et après pour garantir `0` résidu dans l'arbre de travail.

---

## 6.4. Confidentialité d'inférence, non-rétention et propriété intellectuelle

**Statut runtime : Non applicable au runtime** (`has_cognitive_components: false`). Aucune donnée, requête ou sortie de calcul n'est soumise à un service d'inférence IA externe ; la plateforme fonctionne `100 %` hors-ligne par défaut (`QAS-08`, `INV-06`).

**Confidentialité des secrets et propriété intellectuelle dans le cycle d'ingénierie AI-DLC :**

| Dimension | Posture vérifiée dans le dépôt (`[VÉRIFIÉ]`) | Exigence en contexte d'entreprise (sentinelles ouvertes) |
|---|---|---|
| **Zéro secret exposé aux assistants IA** | Conformément à [`Docs/SAD.md`](../SAD.md#52-extension-du-sdlc-par-lai-dlc-et-gouvernance-hitl) (§5.2) et à la classification `CONFIDENTIEL` de [`00-gouvernance.md`](00-gouvernance.md#05-profil-de-criticité-et-activation-modulaire), aucun jeton Google Cloud ADC (`4` scopes), aucune clé privée SSH, aucune graine Ed25519 (confinée en `/dev/shm` `0600` + `shred`) et aucun jeton `X-Cockpit-Token` n'est versionné dans Git ni transmis aux assistants. Les `.gitignore` modulaires bloquent `*.key` et `*.pem` (`GPU/`, `Colab/`, `Cockpit/`), ainsi que `*.seed` et `*.pub` (`Colab/`, `Cockpit/` ; `CoverageGateAndHygieneRules` dans [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go)). | Maintien obligatoire de la stricte séparation secrets / espace de travail ; aucune donnée de production ni PII n'entre dans le domaine mathématique ([`01-contexte-moteurs.md`](01-contexte-moteurs.md#15-contraintes-réglementaires-normatives-et-de-souveraineté)). |
| **Non-rétention & non-entraînement (fournisseurs d'assistants d'ingénierie)** | Sans objet au runtime (`0` appel d'inférence). En état transitoire individuel, le dépôt est publié sous licence libre publique Apache-2.0 et ne contient aucun secret ni renseignement personnel. | [À_VALIDER: Sécurité / Juridique \| En usage individuel sur dépôt public Apache-2.0, l'absence de secrets et de PII suffit ; pour une adoption organisationnelle interne, confirmer l'exigence de clauses contractuelles de non-rétention et de non-entraînement (Zero Data Retention) auprès du fournisseur d'assistant IA d'ingénierie utilisé sur les postes développeurs] |
| **Propriété intellectuelle & licences** | Code source, preuves et documentation publiés sous **Apache License 2.0** ([`LICENSE`](../../LICENSE), [`NOTICE`](../../NOTICE)) avec attributions vérifiées BSD-3-Clause (`bigfft`, Go `math/big`) et MIT (`react`, `react-dom`). Validation humaine HITL sur chaque contribution intégrée. | [À_ENTRER: politique interne de propriété intellectuelle applicable au code assisté par IA et liste des fournisseurs d'assistants de génie logiciel agréés sur les postes développeurs] |
