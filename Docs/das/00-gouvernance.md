# 0. Fiche de Décision, Gouvernance et Profil de Criticité

> **Dossier d'Architecture de Solution (DAS 2027)** — Solution : **Plateforme `Fib`** ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`).
> **En un coup d'œil** : Ce chapitre établit la carte d'identité vérifiée de la plateforme `Fib`, la gouvernance *Build* / *Run*, la délimitation exacte du périmètre alignée sur [`Docs/SAD.md`](../SAD.md) v`3.0.0` et le profil de criticité **`T2_IMPORTANT`** qui conditionne l'activation modulaire de chaque chapitre du DAS.
> **Source lexicale normative** : [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md).

---

## 0.1. Fiche signalétique, statut d'approbation, propriétaires et historique des révisions Git

### 0.1.1. Fiche signalétique et statut d'approbation

| Attribut | Valeur vérifiée ou sentinelle normative | Source / Statut |
|---|---|---|
| **Code solution (portefeuille)** | [À_ENTRER: code_solution_portefeuille] *(identifiant technique dépôt : `agbruneau/Fibonacci`, modules Go `github.com/agbruneau/Fib/*`)* | [`README.md`](../../README.md) · `[VÉRIFIÉ]` |
| **Nom de la solution** | `Plateforme Fib (agbruneau/Fibonacci)` | [`Docs/SAD.md`](../SAD.md) §0.1 · `[VÉRIFIÉ]` |
| **Version du schéma DAS** | `2027.1-final` (`output_root`: `Docs/das/`) | [`Docs/das/INDEX.md`](INDEX.md) · `[VÉRIFIÉ]` |
| **Baseline architecturale de référence** | [`Docs/SAD.md`](../SAD.md) v`3.0.0` (`2026-12-31`, profil `GREENFIELD` déterministe) | [`Docs/SAD.md`](../SAD.md) · `[VÉRIFIÉ]` |
| **Statut d'approbation du DAS** | Consolidé — **Vague 3b+** (chapitres `00` à `13` et annexes `A1` à `A4` finalisés ; synthèse `0.2` complétée ; prêt pour revue comité) · [À_ENTRER: statut_approbation_comite_et_date_cible] | Absent du dépôt individuel |
| **Mainteneur principal & Architecte** | André-Guy Bruneau (`agbruneau`), Mainteneur principal et *Solutions Architect* | [`Docs/SAD.md`](../SAD.md) §0.1, [`LICENSE`](../../LICENSE) · `[VÉRIFIÉ]` |
| **Commanditaire / Instance d'approbation** | [À_ENTRER: nom_commanditaire_et_comite_architecture_approbateur] | Absent du dépôt individuel |
| **Chaîne d'outils Go unifiée** | `go 1.26.1` sur les `4` modules (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) | [`CPU/go.mod`](../../CPU/go.mod), [`GPU/go.mod`](../../GPU/go.mod), [`Colab/go.mod`](../../Colab/go.mod), [`Cockpit/go.mod`](../../Cockpit/go.mod) · `[VÉRIFIÉ]` |
| **Outillage qualité & formel épinglé** | `golangci-lint@v2.15.0`, `govulncheck@v1.7.0` (`4` `tools.env`), `gosec@v2.30.0` + `benchstat` (`CPU/`), `Z3 5.4.1`, `tla2tools.jar 1.8.0` | [`CPU/scripts/tools.env`](../../CPU/scripts/tools.env), [`formal/tools.env`](../../formal/tools.env) · `[VÉRIFIÉ]` |
| **Licence et attributions** | Apache License, Version 2.0 ([`LICENSE`](../../LICENSE), [`CPU/LICENSE`](../../CPU/LICENSE), [`GPU/LICENSE`](../../GPU/LICENSE), [`Colab/LICENSE`](../../Colab/LICENSE)) ; attributions BSD-3-Clause (`bigfft`, Go `math/big`) et MIT (`react`, `react-dom`) | [`LICENSE`](../../LICENSE), [`NOTICE`](../../NOTICE) · `[VÉRIFIÉ]` |
| **Étiquettes Git publiées** | `Colab/v1.0.0`, `v2.0.0`, `v1.6.0`, `v1.5.0`, `v1.4.0`, `v1.3.0`, `v1.2.0`, `v1.1.0` | `git tag --sort=-creatordate` · `[VÉRIFIÉ]` |

### 0.1.2. Inventaire vérifié des versions des 4 modules du monorepo

| Module | Produit & version fonctionnelle | Défaut `-ldflags` dans le code | Module Go & toolchain | Dépendances tierces & DAG (`arch_test.go`) | Source vérifiée |
|---|---|---|---|---|---|
| **`CPU/`** | *FibCalc* `v6.0.0` (`fibcalc`) | `Version = "dev"` (`CPU/cmd/fibcalc/main.go`) | `github.com/agbruneau/Fib/CPU` · `go 1.26.1` | `3` directes (`x/sync v0.22.0`, `x/sys v0.47.0`, `rapid v1.3.0` test), `0` indirecte · DAG **`9/7`** (`7` prod + `2` test) | [`CPU/go.mod`](../../CPU/go.mod), [`CPU/cmd/fibcalc/main.go`](../../CPU/cmd/fibcalc/main.go) · `[VÉRIFIÉ]` |
| **`GPU/`** | *FibTitan* (`J6 · v1.6.0` / spec `v2.2`, `fibtitan`) | `Version = "0.2.0-m2"` (`GPU/internal/cli/run.go`) | `github.com/agbruneau/Fib/GPU` · `go 1.26.1` | **`0` dep Go** (`0 go.sum`), `0 package.json`, `0` lib C++ dynamique · DAG **`11/13/4`** | [`GPU/go.mod`](../../GPU/go.mod), [`GPU/internal/cli/run.go`](../../GPU/internal/cli/run.go) · `[VÉRIFIÉ]` |
| **`Colab/`** | *FibColab* `v1.0.0` (`fibcolab`, tags `Colab/v*`) | `Version = "1.0.0"` (`Colab/internal/cli/run.go`) | `github.com/agbruneau/Fib/Colab` · `go 1.26.1` | **`0` dep Go** (`0 go.sum`), `0 unsafe`, agent Python stdlib embarqué · DAG **`9/10/5`** | [`Colab/go.mod`](../../Colab/go.mod), [`Colab/internal/cli/run.go`](../../Colab/internal/cli/run.go) · `[VÉRIFIÉ]` |
| **`Cockpit/`** | *FibCockpit* `v1.3` (`cockpit`, SPA `fibcockpit-web` `1.0.0`) | `version = "0.1.0-dev"` (`Cockpit/cmd/cockpit/main.go`) | `github.com/agbruneau/Fib/Cockpit` · `go 1.26.1` | **`0` dep Go** (`0 go.sum`), SPA `react ^19.2.0` / `react-dom ^19.2.0` / `typescript ^5.9.3` / `vite ^8.0.0` (`//go:embed`) · DAG **`10/22/2`** | [`Cockpit/go.mod`](../../Cockpit/go.mod), [`Cockpit/cmd/cockpit/main.go`](../../Cockpit/cmd/cockpit/main.go), [`Cockpit/web/package.json`](../../Cockpit/web/package.json) · `[VÉRIFIÉ]` |

### 0.1.3. Historique des révisions Git vérifié (`git log -n 10`)

Extrait vérifié du dépôt principal (`[VÉRIFIÉ]` via `git log -n 10 --date=short` le `2027-01-02`) :

| Révision (hash) | Date | Auteur | Objet vérifié dans l'historique Git |
|---|---|---|---|
| `49ca254` | `2027-01-01` | `agbruneau` | `docs(das): finalize DAS 2027 publication, chapter 13 diagrams and repo-wide sync` |
| `de654ff` | `2027-01-01` | `agbruneau` | `docs(das): revise, correct and enrich chapter 13 on CPU and GPU engines` |
| `da716e3` | `2027-01-01` | `agbruneau` | `docs(das): add chapter 13 documenting and vulgarizing CPU and GPU Fibonacci engines` |
| `76c9711` | `2027-01-01` | `agbruneau` | `docs(das): restore latest Docs/das dossier with HTML and PDF editions` |
| `a264a96` | `2026-12-31` | `agbruneau` | `chore(docs): remove redundant Docs/das/ dossier (18 files)` |
| `ea562e9` | `2026-12-31` | `agbruneau` | `chore(ci): remove all GitHub Actions CI workflows` |
| `2ec0eee` | `2026-12-31` | `agbruneau` | `chore(formal): sync verify-formal skill sync_commit to f17fec4` |
| `f17fec4` | `2026-12-31` | `agbruneau` | `fix(repo): remediate formal proofs, CI/hygiene, HPC metrology, WASM, security, and docs (P1-P6)` |
| `acab093` | `2026-12-31` | `agbruneau` | `docs(das): regenerate consolidated HTML and PDF editions for FibColab v1.0.0` |
| `6864878` | `2026-12-31` | `agbruneau` | `feat(colab): release FibColab v1.0.0 and sync monorepo docs and DAS` |

---

## 0.2. Synthèse exécutive

**Verdict architectural.** La plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md)) répond au calcul exact de $F(N)$ et $L(N)$ jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`) sur un poste souverain local fonctionnant **`100 %` hors-ligne à `0 CU / 0 USD`** (`RTO = 0` sur panne WAN), avec parité cryptographique `SHA-256` `64/64` mesurée jusqu'à `F(1T)` Out-of-Core (`57 min 18,3 s` mur `<= 60 min`, `161,64 GiB` disque pic, `0 o` résiduel `D-08`, restitution VHDX `100,19 %` clôturant `E-04` ; `F(500B)` en `25 min 33,7 s`) et attestation `TitanCert v1.1/v1.2` vérifiable en `8–10 ms` y compris dans un navigateur hors-ligne (`titancert-wasm`). L'architecture repose sur `31` ADRs immuables (`10` Solution + `21` locales), `12` invariants (`INV-01..12`), `12` scénarios de qualité (`QAS-01..12`), `12` menaces maîtrisées (`THR-01..12`) et une pyramide de vérification locale en `< 60 s` (`55/55` preuves `Z3 5.4.1`, `3` modèles `TLA+ TLC 1.8.0` + témoin négatif `SharedBug`, `14/14` mutations `-overlay`, `0` CVE).

### 0.2.1. Décision sollicitée au comité d'approbation

Il est demandé au comité d'approbation de statuer sur cinq actes de gouvernance consolidés à l'issue des chapitres [`01`](01-contexte-moteurs.md) à [`13`](13-moteurs-calcul-fibonacci.md) :

1. **Approuver la ligne de base DAS 2027** de la plateforme `Fib`, alignée sur [`Docs/SAD.md`](../SAD.md) v`3.0.0` et les `31` ADRs versionnées ([`11-adr-compromis.md`](11-adr-compromis.md)).
2. **Valider le profil modulaire [`§0.5`](#05-profil-de-criticité-et-activation-modulaire)** : criticité **`T2_IMPORTANT`** (avec section [`8.5`](08-infra-reversibilite.md) de réversibilité renforcée), classification duale **`PUBLIC`** (code/résultats Apache-2.0) + **`CONFIDENTIEL`** (secrets locaux ADC, SSH/Ed25519, `X-Cockpit-Token`), et activation `GREENFIELD` déterministe (`has_cognitive_components: false`, `has_vector_or_agent_memory: false`, `has_legacy_migration: false`, `has_external_saas_or_third_party: true`).
3. **Entériner les `7` exceptions techniques encadrées par liste blanche AST** (`DER-01`..`DER-07` dans [`annexes/A3-derogations.md`](annexes/A3-derogations.md) : confinement `unsafe` Win32, `2` globaux techniques `CPU/`, `0` TLS sur loopback strict `127.0.0.1`, lien historique `CPU/ADR-0015`, `3` deps `CPU/`, diagnostic `-AllowNoRace` hors porte ; `0 //nolint`, `0 #nosec`).
4. **Approuver la feuille de route par paliers `P2 -> P3 -> P4`** et ses portes binaires *Go/No-Go* (`GNG-P2` Profil A local `0 CU`, `GNG-P3` Profil B NVMe/SSH, `GNG-P4` adoption entreprise optionnelle, [`12-transition-adoption.md`](12-transition-adoption.md)).
5. **Prioriser les `6` ADR prospectives** (`ADR-REQ-01`..`ADR-REQ-06` dans [`11-adr-compromis.md`](11-adr-compromis.md) §11.1.4 : post-quantique `ML-DSA`/`SLH-DSA`, OpenAPI/AsyncAPI, SBOM/Cosign, CI/CD distante, OTLP) et arbitrer les sentinelles ouvertes consolidées dans `INDEX.md`.

### 0.2.2. Options architecturales évaluées et recommandation

| Option évaluée | Description synthétique | Avantages clés | Motifs de rejet ou de sélection (`Docs/adr/README.md`) | Verdict |
|---|---|---|---|---|
| **Option A — Monolithe couplé à des dépendances tierces** | Module `go.mod` racine unique couplant les 4 composants, bibliothèques C/C++ tierces (`libgmp`, `liburing`, `libaio`, `libcufft`), frameworks CLI/HTTP externes. | Développement initial plus rapide, zéro duplication de code entre moteurs. | Surface CVE transitive incontrôlée, échecs de liaison `.so` sur WSL2/Colab/SSH, propagation des dépendances vers les modules critiques et perte de l'isolation `0 CU` ([`ADR-001`](../adr/README.md#adr-001--monorepo-à-4-modules-go-isolés-en-boîte-noire-et-bijection-dag), [`ADR-002`](../adr/README.md#adr-002--politique-zéro-dépendance-tierce-go-et-c-sur-gpu-colab-et-cockpit)). | **Écartée** |
| **Option B — Architecture SaaS / microservices hébergés** | Services réseau permanents avec TLS, IAM OIDC/SPIFFE, cluster GPU hébergé, répartiteur de charge et client Electron/Node. | Accès multi-utilisateurs distant et standardisation entreprise immédiate. | OpEx cloud récurrent incompatible avec `0 CU / 0 USD`, rupture de l'autonomie hors-ligne (`RTO = 0`), surface d'attaque réseau disproportionnée pour un outil scientifique mono-poste ([`ADR-007`](../adr/README.md#adr-007--gouvernance-finops-0-cu--0-usd-par-défaut-et-baux-anti-orphelins), [`ADR-008`](../adr/README.md#adr-008--cockpit-web-local-autonome-embarqué-par-goembed-sur-127001)). | **Écartée** |
| **Option C — Fédération boîte noire `4` modules souverains + burst cloud opt-in** | Monorepo à `4` modules Go `1.26.1` sans import croisé (DAGs bijectifs `9/7`, `11/13/4`, `9/10/5`, `10/22/2`), `0-dep` sur `GPU/`/`Colab/`/`Cockpit/`, HTTP loopback `127.0.0.1` + `fetch()` SSE + `6+1` `*os.Root` + `SEC-EXEC-01`, `titancert-wasm` hors-ligne, double barrière Colab/SSH et preuves `Z3`/`TLA+`/`14` mutations. | Exactitude prouvée, `0 CU / 0 USD` par défaut, `RTO = 0` hors-ligne, réversibilité immédiate (`<= 6 KiB` *egress* WAN), `0` CVE. | Retenue et vérifiée de bout en bout ([`ADR-001`](../adr/README.md#adr-001--monorepo-à-4-modules-go-isolés-en-boîte-noire-et-bijection-dag)..[`ADR-010`](../adr/README.md#adr-010--exécution-zéro-shell-sec-exec-01-confinement-osroot-et-supervision-os)) ; dette consciente (`CMP-01`..`CMP-08`) verrouillée mécaniquement par `verify_docs.go` (`7/7`) et `verify_invariants.go`. | **Recommandée & retenue** |

### 0.2.3. Risques résiduels majeurs et conditions d'acceptation

| Risque (`11-adr-compromis.md` §11.2.2) | Niveau & statut | Mesure d'atténuation exécutable | Condition d'acceptation / Seuil de réévaluation |
|---|---|---|---|
| **`ISS-01` / `RSK-01`, `RSK-08`** — Campagne OOC locale Profil A (reliquat `F(1,5T)..F(2,42T)`, `C:` `~412 GiB`) | Modéré · `[PROJETÉ]` *(partiellement validé : `F(500B)` & `F(1T)` `[MESURÉ]`, `E-04` clos à `100,19 %`)* | [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) : `SparseFile` *fail-closed*, `-DryRun`, `--leaf-limbs 64`, `reclaim_ratio >= 0,90` (`100,19 %` mesuré sur `F(1T)`), `>= 3,0 Go/s`, `D-08` `0 o`. | Franchissement binaire `GNG-P2` ([`12-transition-adoption.md`](12-transition-adoption.md)) ; abandon automatique *fail-closed* si coupe-circuit déclenché. |
| **`ISS-02`** — Campagne OOC Profil B (`F(3,21T)..F(4,39T)`, NVMe `>= 1 To`) | Faible / Modéré · `[PROJETÉ]` | Harnais livré (`fibtitan campaign --profile B` & `fibcolab campaign --provider ssh --profile B`, `<= 12 h`/`24 h`). | Franchissement `GNG-P3` (NVMe `>= 515 GiB` libres ou fumée SSH `<= 0,50 USD` PASS). |
| **`RSK-02`, `RSK-06`** — Dérive tarifaire Colab `CU/h` et arrêt manuel VM SSH | Faible / Modéré · `[VÉRIFIÉ]` | Rejet `ErrUnmeasuredBurnRate`, baux `leases.json` + `StopSession` `3` tentatives, avis `teardown_notice` sur SSH. | Réévaluation si écart tarifaire Colab `> 15 %` vs `2026-12-23` ou incident de facturation SSH. |
| **`RSK-03`** — Usure SSD NVMe (TBW) sur campagnes trans-téra | Faible · `[VÉRIFIÉ]` | `FALLOC_FL_PUNCH_HOLE` (`4 MiB`), modes `SB2x2`/`SB3x3`, plafond `--max-tbw-gib 2500` et suivi `smartctl -j -A`. | Arrêt automatique dès atteinte du plafond `--max-tbw-gib` ou alerte SMART. |
| **`RSK-DAS-PQC`** — Obsolescence long terme d'Ed25519 face au quantique | Faible (court terme) · `[PROJETÉ]` | Séparation versionnée des domaines cryptographiques (`FIBTITAN-SIG-V1`, `TitanCert`) sans rupture de `FIBC`/`LUCC` v1. | Instruction `ADR-REQ-01` / `ADR-REQ-03` (`ML-DSA` FIPS 204 / `SLH-DSA` FIPS 205) sur mandat PQC. |

---

## 0.3. Parties prenantes et matrice RACI

### 0.3.1. Cartographie des parties prenantes (état transitoire vs état cible)

Dans l'**état transitoire actuel (`[VÉRIFIÉ]`)**, la plateforme `Fib` est maintenue par un contributeur unique (`agbruneau`, Mainteneur principal et *Solutions Architect*) assisté dans le cycle d'ingénierie par des agents AI-DLC strictement encadrés en mode *Human-in-the-Loop* (HITL, [`Docs/SAD.md`](../SAD.md) §5.2). Dans un **état cible organisationnel** (si la solution est adoptée ou homologuée en entreprise), les rôles de gouvernance, de sécurité, de FinOps et d'exploitation *Day 2* doivent être formellement désignés :

| Rôle / Partie prenante | Titulaire actuel (état transitoire vérifié) | Titulaire cible / Organisation | Préoccupations principales (`Docs/README.md` §2) |
|---|---|---|---|
| **Mainteneur principal & *Solutions Architect*** (`SA`) | André-Guy Bruneau (`agbruneau`) `[VÉRIFIÉ]` | André-Guy Bruneau (`agbruneau`) ou successeur désigné | Découplage boîte noire, contrats `FIBC`/`LUCC`/`TitanCert`, ADRs, qualité, preuves formelles et intégrité `main` |
| **Commanditaire / Comité d'architecture** (`ARB`) | Cumulé par `agbruneau` (dépôt individuel) | [À_ENTRER: nom_commanditaire_et_instance_ARB] | Proposition de valeur, arbitrage criticité (`T2_IMPORTANT`), budget, gestion des risques résiduels et dérogations |
| **Sécurité / AppSec & Conformité** (`SEC`) | Contrôles locaux `gosec`/`govulncheck`/STRIDE exécutés par `agbruneau` | [À_ENTRER: responsable_securite_appsec_et_conformite] | Modèle STRIDE `THR-01`..`THR-12`, classification `PUBLIC`/`CONFIDENTIEL`, secrets ADC/SSH/Ed25519, chaîne d'approvisionnement `0-dep` |
| **Exploitation *Day 2* / SRE** (`OPS`) | Opérateur local (`agbruneau`) sur station Windows 11 / WSL2 | [À_ENTRER: equipe_sre_ou_exploitant_day2] | Disponibilité locale hors-ligne, campagnes OOC Profil A/B, reprise `--resume`, suivi TBW/VHDX, gestion incidents `Sev1` (`exit 3`) |
| **Gouvernance FinOps / Budgétaire** (`FIN`) | Plafonds locaux `--max-cu`/`--max-usd` pilotés par `agbruneau` | [À_ENTRER: responsable_finops_approbation_depenses_cloud] | Politique `0 CU / 0 USD`, double barrière Colab/SSH, suivi des barèmes `CU/h` et résiliation des VMs SSH tierces |
| **Utilisateur final / Chercheur / Auditeur tiers** (`USR`) | Utilisateurs CLI (`fibcalc`, `fibtitan`, `fibcolab`), `FibCockpit` et portail public `titancert-wasm` | Communauté scientifique, ingénieurs performance et auditeurs indépendants | Exactitude mathématique, vérification cryptographique indépendante (`8–10 ms`), ergonomie WCAG AAA et reproductibilité |
| **Assistants d'ingénierie AI-DLC (HITL)** (`AI`) | Agents soumis aux `3` skills `.agents/skills/verify-formal-*` et aux portes locales `[VÉRIFIÉ]` | Identique : strictement hors runtime, jamais imputables (`A` interdit) | Génération assistée, vérification de cohérence AST/SMT/TLA+ sous contrôle humain bloquant (`--no-verify` interdit) |

### 0.3.2. Matrice RACI distinguant explicitement *Build* et *Run*

Légende : **R** = *Responsible* (exécute), **A** = *Accountable* (imputable final unique — jamais attribué à `AI`), **C** = *Consulted* (consulté avant décision), **I** = *Informed* (informé).

[À_VALIDER: Gouvernance / Commanditaire | La matrice RACI ci-dessous reflète la cible de séparation des tâches Build/Run pour une adoption organisationnelle ; en état transitoire mono-mainteneur, agbruneau cumule les imputabilités A et R de SA, ARB, SEC, OPS et FIN]

| Phase | Activité structurante | `SA` | `ARB` | `SEC` | `OPS` | `FIN` | `USR` | `AI` (HITL) |
|---|---|---|---|---|---|---|---|---|
| **Build** | Conception d'architecture, mise à jour du SAD/DAS et rédaction des ADRs | **R** | **A** | **C** | **C** | **C** | **I** | **C** |
| **Build** | Développement des 4 modules Go/C++20/CUDA/Web et contrats `FIBC`/`LUCC`/`TitanCert` | **A/R** | **I** | **C** | **I** | **I** | **I** | **C** |
| **Build** | Portes qualité locales (`make check`, `test-interop`, `test-wasm-verifier`, `0 CU`) | **A/R** | **I** | **C** | **C** | **I** | **I** | **C** |
| **Build** | Preuves formelles (`make verify-formal` : Z3, TLA+, `rapid`, `14` mutations `-overlay`) | **A/R** | **I** | **C** | **I** | **I** | **I** | **C** |
| **Build** | Revue de sécurité, revue STRIDE (`THR-01`..`THR-12`), `govulncheck`/`gosec` et dérogations | **R** | **C** | **A** | **I** | **I** | **I** | **I** |
| **Build** | Validation des garde-fous FinOps (`budget.go`, `usd.go`, `ZeroCUAutomatedGates`) | **R** | **I** | **C** | **I** | **A** | **I** | **C** |
| **Build** | Approbation finale du DAS, gel de version et intégration sur `main` (`git tag`) | **R** | **A** | **C** | **C** | **C** | **I** | **I** |
| **Run** | Exécution locale quotidienne (`fibcalc`, `fibtitan`, `FibCockpit`, `0 CU / 0 USD`) | **I** | **I** | **I** | **A** | **I** | **R** | **I** |
| **Run** | Campagnes OOC longues Profil A/B (`fibtitan campaign`, VHDX `SparseFile`, suivi TBW) | **C** | **I** | **I** | **A/R** | **I** | **C** | **I** |
| **Run** | Déclenchement d'un burst cloud opt-in (`--provider colab\|ssh`), consentement & arrêt VM SSH | **C** | **I** | **C** | **R** | **A** | **R** | **I** |
| **Run** | Gestion des secrets locaux (ADC 4 scopes, clés SSH/Ed25519, rotation locale) | **C** | **I** | **A** | **R** | **I** | **R** | **I** |
| **Run** | Vérification publique indépendante d'artefacts (`titancert-wasm`, `-compare-cert`) | **I** | **I** | **I** | **I** | **I** | **A/R** | **I** |
| **Run** | Réponse aux incidents `Sev1` (intégrité `exit 3`, fuite/session orpheline, CVE) et RCA | **R** | **I** | **C** | **A** | **C** | **I** | **C** |
| **Run** | Maintien en condition opérationnelle (`tools.env`, mise à jour `go`, `Z3`/`TLC`, barèmes Colab) | **R** | **I** | **C** | **A** | **C** | **I** | **C** |

---

## 0.4. Portée fonctionnelle/technique, hors-portée explicite et alignement sur l'architecture cible d'entreprise

### 0.4.1. Portée fonctionnelle et technique (*In-Scope*) : état livré vs état cible

| Domaine | État livré et vérifié (`[VÉRIFIÉ]` / `[MESURÉ]`) | État cible / extension projetée (`[PROJETÉ]`) | Ancrage dépôt |
|---|---|---|---|
| **Calcul exact CPU (`CPU/`, [`13`](13-moteurs-calcul-fibonacci.md#132-moteur-cpu--fibcalc-v600--du-code-go-pur-au-silicium-asm))** | `FibCalc v6.0.0` : `fib`, `lucas`, `pair` ; algorithmes `fast`, `matrix`, `all` ; 3 paliers (Karatsuba → Fermat `704` limbes → NTT `3×64` `5-smooth` Direct/Compact) ; `F(100B)` certifié en `104,38 s` Direct / `130,52 s` Compact `<= 32 GiB` `[MESURÉ]`. | Maintien de la parité et évolution PGO/ASM sans ajout d'état global ni dépendance CGo. | [`CPU/docs/ARCH.md`](../../CPU/docs/ARCH.md), [`Docs/SAD.md`](../SAD.md) §1.1 |
| **Calcul très grande échelle (`GPU/`, [`13`](13-moteurs-calcul-fibonacci.md#133-moteur-gpu--fibtitan--du-registre-64-bits-à-lout-of-core-nvme))** | `FibTitan` : $\mathcal{R}_0$ (`uint64`), $\mathcal{R}_1$ (`inproc` + Milestone DAG), $\mathcal{R}_2$ (NTT `15-smooth` CPU/CUDA), $\mathcal{R}_3$ (`ooc-toom-ram` `F(100B)` `22,43–23,91 s` ; OOC disque `F(500B)` `25 min 33,7 s` et **`F(1T)` `57 min 18,3 s` mur**, `161,64 GiB` pic, `41,96 GiB` RAM, `0 o` résiduel `D-08`, VHDX `100,19 %`, `E-04` clos `[MESURÉ]`). | Exécution matérielle opt-in du reliquat **Profil A** (`F(1,5T)..F(2,42T)`, `ISS-01` partiel) et de **Profil B** (`F(3,21T)..F(4,39T)` sur NVMe `>= 1 To`, `ISS-02`) `[PROJETÉ]`. | [`GPU/docs/ARCH.md`](../../GPU/docs/ARCH.md), [`Docs/SAD.md`](../SAD.md) §7.1 |
| **Attestation & vérificateur public** | Trames `"FIBC"` v1 & `"LUCC"` v1, `sci61` $O(1)$, `TitanCert v1/v1.1/v1.2`, Merkle RFC 6962 `16 MiB`, Ed25519 opt-in, `CompareCerts` (`8–10 ms` `[MESURÉ]`), portail navigateur hors-ligne `titancert-wasm` (`Playwright 5/5`). | Agilité cryptographique vers signatures post-quantiques NIST ML-DSA / SLH-DSA (FIPS 204/205) par nouveau domaine versionné sans casser `FIBC`/`LUCC` v1. | [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md), [`Docs/QUALITY_PILLARS.md`](../QUALITY_PILLARS.md) §2.1 |
| **Orchestration cloud opt-in (`Colab/`)** | `FibColab v1.0.0` : `--provider colab` (`google-colab-cli >= 0.8.1`, `F(10B)` 3 voies/4 moteurs mesuré pour `0,04 CU`, `--keep-session`+`--ttl`) et `--provider ssh` (OpenSSH durci `x86_64`/`aarch64`, refus *fail-closed* CUDA `aarch64`, garde `USD/h`, `--resume-run-id`, `campaign --profile B`), schéma `fibcolab-v1`, `leases.json` verrouillé (`Flock`/lockfile) et purge `/dev/shm` (`64 KiB`) + `D-08`. | Exécution distante opt-in de campagnes `Profil B` sur VM GPU NVMe dédiée via `--provider ssh` `[PROJETÉ]`. | [`Colab/README.md`](../../Colab/README.md), [`Colab/docs/ARCH.md`](../../Colab/docs/ARCH.md), [`Colab/docs/OPERATIONS.md`](../../Colab/docs/OPERATIONS.md) |
| **Cockpit Web local (`Cockpit/`)** | `FibCockpit v1.3` : binaire unique `cockpit.exe` (`//go:embed`), `127.0.0.1` HTTP loopback, `22` routes `/api/v1/*` (`21` REST + `1` `fetch()` SSE), `7` vues WCAG AAA, `MerkleProofTree`, gestion checkpoints `fibtitan-ckpt-v1`, `6+1` `*os.Root` (`Playwright 10/10`). | Maintien mono-poste souverain hors-ligne ; aucune mutation vers un SaaS multi-locataire sans ADR dédiée. | [`Cockpit/README.md`](../../Cockpit/README.md) |
| **Gouvernance exécutable & preuves** | Portes locales `0 CU / 0 USD` (`scripts/check.{ps1,sh}`, `verify_docs.go` `7/7`, `verify_invariants.go`, `test-interop`), suite formelle `formal/` (`Z3` `55/55` `unsat`, `TLA+` `3` modèles, `rapid`/`testing.F`, `14/14` mutations `-overlay`). | Maintien continu de la synchronisation AST doc ↔ code ↔ preuves formelles dans chaque commit sur `main`. | [`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md) |

### 0.4.2. Hors-portée explicite (*Out-of-Scope*)

Les éléments suivants sont explicitement exclus du périmètre de la solution (`[VÉRIFIÉ]` dans [`Docs/SAD.md`](../SAD.md) §1.2, [`Colab/README.md`](../../Colab/README.md) et [`CPU/docs/adr/0019-native-uint64-stateless-rewrite.md`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md)) :

- **Exposition réseau non-loopback, TLS ou SaaS multi-locataire de `Cockpit/`** : `SEC-CKP-01` interdit toute écoute hors `127.0.0.1` / `localhost` / `::1` ; toute exposition distante exigerait une nouvelle architecture de passerelle/IAM (`ADR` requise).
- **Conversion intégrale en base 10 des grands résultats** : interdite mécaniquement (`ADR-003`, `NoBase10Residuals`), remplacée par `sci61` (`1..34` chiffres) et les trames binaires `"FIBC"`/`"LUCC"` v1.
- **Persistance disque implicite des calculs** : proscrite par la règle `D-08` (`ADR-006`) ; tout `.fibc`, `.lucc` ou checkpoint conservé exige un drapeau opt-in explicite.
- **Composants cognitifs, LLM, RAG, magasins vectoriels ou serveurs MCP au runtime** : strictement absents de `CPU/`, `GPU/`, `Colab/` et `Cockpit/` (`Docs/SAD.md` §0.1 et [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md) §3).
- **Stockage Google Drive (`fuse.drivefs`) et accélérateurs TPU Colab** : explicitement rejetés par les gardes pré-vol et d'invariants (`NoColabTPU`).
- **Gestion de cycle de vie cloud des VMs SSH tierces** : `FibColab` n'invoque aucune API de fournisseur (AWS, GCP, Lambda, RunPod, Vast) pour créer ou détruire une VM SSH ; l'arrêt reste manuel (`teardown_notice`).
- **Capacités retirées de `CPU/` `v6.0.0` (`ADR-0019`) et CI cloud GitHub Actions** : backend CGo `libgmp`, `-algo fft`, TUI terminal, calibration disque et workflows `.github/workflows/{ci,release}.yml` (retirés dans `e4603dc` / `ea562e9`).

### 0.4.3. Alignement sur l'architecture cible (`Docs/SAD.md` v3.0.0 et cadre d'entreprise)

Le présent DAS 2027 prolonge et formalise sans contradiction la baseline [`Docs/SAD.md`](../SAD.md) v`3.0.0` (`[VÉRIFIÉ]`), ainsi que les `10` ADRs transversales (`ADR-001`..`ADR-010`) et `21` ADRs locales (`CPU/ 0001–0019`, `GPU/ 0001–0002`) consignées dans [`Docs/adr/README.md`](../adr/README.md) :

| Domaine cible [`Docs/SAD.md`](../SAD.md) v`3.0.0` | Documents sources du dépôt | Chapitres correspondants du DAS 2027 |
|---|---|---|
| **Gouvernance, profil & contexte d'affaires (§0–§2)** | [`Docs/SAD.md`](../SAD.md), [`Docs/QUALITY_PILLARS.md`](../QUALITY_PILLARS.md) | `00-gouvernance.md` (ce fichier), [`01-contexte-moteurs.md`](01-contexte-moteurs.md), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md) |
| **Vue conceptuelle, applicative & patrons (§3, §4.1–§4.2)** | [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md), [`Docs/architecture/README.md`](../architecture/README.md) | [`02-contexte-c4.md`](02-contexte-c4.md), [`03-applicatif-c4.md`](03-applicatif-c4.md), [`06-cognitif-agentique.md`](06-cognitif-agentique.md) (témoin N/A), [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md) |
| **Données et intégration (§4.3)** | [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md), [`Docs/architecture/integration-and-dataflow.md`](../architecture/integration-and-dataflow.md) | [`04-interoperabilite.md`](04-interoperabilite.md), [`05-donnees.md`](05-donnees.md) |
| **Sécurité par conception (§4.5)** | [`Docs/QUALITY_PILLARS.md`](../QUALITY_PILLARS.md) §2, [`Docs/architecture/security-and-governance.md`](../architecture/security-and-governance.md) | [`07-securite-pac.md`](07-securite-pac.md) |
| **Infrastructure hybride, observabilité & FinOps (§4.4, §6)** | [`Docs/architecture/deployment-and-hybrid-cloud.md`](../architecture/deployment-and-hybrid-cloud.md), [`Docs/QUALITY_PILLARS.md`](../QUALITY_PILLARS.md) §3–§5 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md), [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) |
| **Livraison, preuves, ADRs et cycle de vie (§5, §7)** | [`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md), [`Docs/adr/README.md`](../adr/README.md) | [`10-verification-derive.md`](10-verification-derive.md), [`11-adr-compromis.md`](11-adr-compromis.md), [`12-transition-adoption.md`](12-transition-adoption.md), [`annexes/A2-tracabilite.md`](annexes/A2-tracabilite.md), [`annexes/A3-derogations.md`](annexes/A3-derogations.md), [`annexes/A4-references.md`](annexes/A4-references.md), `INDEX.md` |

- **Alignement sur un référentiel d'architecture d'entreprise externe** : [À_ENTRER: referentiel_architecture_entreprise_cible_et_principes_directeurs] (le dépôt est autonome et ancré sur le cadre normatif *Solutions Architect's Handbook*, 4e éd., [`Docs/REFERENCES.md`](../REFERENCES.md) ; tout alignement sur des standards d'entreprise tiers reste à préciser).

---

## 0.5. Profil de criticité et activation modulaire

### 0.5.1. Paramètres normatifs du profil retenu

| Paramètre (`DAS 2027`) | Valeur retenue | Justification factuelle & gouvernance |
|---|---|---|
| `output_root` | `Docs/das/` | Intégré sous [`Docs/`](../README.md) pour être couvert automatiquement par `scripts/verify_docs.go` (Règle 5) et `scripts/verify_invariants.go` (`EncodingAndLF` + `MarkdownLinksValid`). |
| `solution_id` | [À_ENTRER: code_solution_portefeuille] | Identifiant technique dépôt : `agbruneau/Fibonacci` (modules Go `github.com/agbruneau/Fib/*`). |
| `solution_name` | `Plateforme Fib (agbruneau/Fibonacci)` | Nom canonique aligné sur [`README.md`](../../README.md) et [`Docs/SAD.md`](../SAD.md). |
| `criticality_tier` | **`T2_IMPORTANT`** | [À_VALIDER: Gouvernance / Commanditaire \| Le gabarit source indique T1_CRITIQUE ; T2_IMPORTANT retenu pour un poste souverain local + burst cloud opt-in tout en maintenant la section 8.5 renforcée] — Justification : la solution ne supporte aucun service transactionnel continu `24/7` exposé sur Internet, mais exige une intégrité mathématique/cryptographique stricte (`exit 3` = `Sev1`), la protection budgétaire `0 CU / 0 USD`, l'intégrité matérielle SSD/VHDX et la réversibilité renforcée (`8.5`). |
| `data_classification` | **`PUBLIC`** + **`CONFIDENTIEL`** | Code source, documentation et résultats mathématiques publiés sous licence Apache-2.0 (`PUBLIC`) ; secrets d'exploitation locaux strictement non versionnés (`CONFIDENTIEL` : jetons Google Cloud ADC 4 scopes, clés privées SSH et Ed25519 en `/dev/shm`, jeton de session `X-Cockpit-Token` 256 bits). [À_VALIDER: Sécurité / Gouvernance \| Classification duale PUBLIC (code et résultats Apache-2.0) + CONFIDENTIEL (secrets locaux : jetons ADC, clés SSH/Ed25519, X-Cockpit-Token) proposée en lieu et place de la classification unique CONFIDENTIEL du gabarit source] |
| `has_cognitive_components` | **`false`** | `[VÉRIFIÉ]` dans [`Docs/SAD.md`](../SAD.md) §0.1 et [`Docs/PRINCIPLES_AND_PATTERNS.md`](../PRINCIPLES_AND_PATTERNS.md) §3 : `0` LLM, `0` agent autonome, `0` pipeline RAG et `0` serveur MCP au runtime. L'IA est confinée au cycle d'ingénierie (AI-DLC / HITL). |
| `has_vector_or_agent_memory` | **`false`** | `[VÉRIFIÉ]` dans [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md) : aucun magasin vectoriel, index d'embeddings ni mémoire conversationnelle d'agent au runtime. |
| `has_legacy_migration` | **`false`** | `[VÉRIFIÉ]` dans [`Docs/SAD.md`](../SAD.md) §0.1 : profil `GREENFIELD` ; la réécriture `CPU/` v`6.0.0` (`ADR-0019`) est intégralement basculée sans système patrimonial en coexistence. |
| `has_external_saas_or_third_party` | **`true`** | `[VÉRIFIÉ]` dans [`Colab/README.md`](../../Colab/README.md) et [`Docs/DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md) : burst cloud opt-in vers Google Colab (`google-colab-cli >= 0.8.1`, ADC) et VMs GPU tierces via OpenSSH (`--provider ssh`), ainsi que dépendances de build/outils épinglés (`go.dev`, `pnpm`, images OCI distroless, `Z3 5.4.1`, `tla2tools.jar 1.8.0`). |

### 0.5.2. Grille d'activation booléenne complète des chapitres et sections

| Fichier / Section DAS | Vague | Condition d'activation (`spec 2027.1-final`) | Statut retenu | Justification explicite selon le profil `0.5.1` |
|---|---|---|---|---|
| `INDEX.md` | V3b | Obligatoire | **Activé** | Point d'entrée navigable et registre consolidé de `100 %` des sentinelles ouvertes. |
| `00-gouvernance.md` (`0.1`, `0.3`–`0.5`) | V0 | Obligatoire (`0.2` en V3b) | **Activé** | Socle de décision, RACI *Build*/*Run*, périmètre et activation modulaire. |
| `00-gouvernance.md` (`0.2`) | V3b | Obligatoire (consolidé V3b) | **Activé (V3b)** | Synthèse exécutive consolidée à l'issue des vagues V0–V3a (directive 5). |
| [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | V0 | Obligatoire | **Activé** | Problématique, stratégie *Build/Compose*, invariants `INV-01..12`, scénarios `QAS-01..12` et contraintes. |
| [`02-contexte-c4.md`](02-contexte-c4.md) | V1a | Obligatoire | **Activé** | Vue C4 Niveau 1 (`C4-PlantUML`), *Context Map* DDD (`BC-01..05`) et matrice des flux (`FLX-01..09`) / *Trust Boundaries* (`TB-1..3`). |
| [`03-applicatif-c4.md`](03-applicatif-c4.md) (`3.1`–`3.3`) | V1b | Obligatoire | **Activé** | Vue C4 Niveau 2 (8 conteneurs) et Niveau 3 ciblé sur `CPU/`, `GPU/` et `Cockpit/`. |
| **[`03-applicatif-c4.md`](03-applicatif-c4.md) (`3.4`)** | V1b | `has_legacy_migration == true` | **Omise (N/A)** | `has_legacy_migration = false` : profil `GREENFIELD` ([`Docs/SAD.md`](../SAD.md) §0.1), aucune coexistence patrimoniale ni plan de décommissionnement requis ; mention N/A normée en `3.4`. |
| [`04-interoperabilite.md`](04-interoperabilite.md) | V1b | Obligatoire | **Activé** | Contrats `22` routes `/api/v1/*`, `fetch()` SSE, IPC JSONL v4, `FIBC`/`LUCC`/`TitanCert`, `error_code` et `3` séquences `Mermaid`. |
| [`05-donnees.md`](05-donnees.md) (`5.1`–`5.3`, `5.5`) | V1b | Obligatoire | **Activé** | Modèle conceptuel/logique (`Mermaid` ERD), cycle de vie `D-08`, confinement `6+1` `*os.Root`, `jobs.jsonl`, `leases.json` et cohérence. |
| **[`05-donnees.md`](05-donnees.md) (`5.4`)** | V1b | `has_vector_or_agent_memory == true` | **Omise (N/A)** | `has_vector_or_agent_memory = false` : aucun magasin vectoriel, index hybride ni mémoire d'agent ; mention N/A normée en `5.4`. |
| **[`06-cognitif-agentique.md`](06-cognitif-agentique.md) (`6`)** | V1b | `has_cognitive_components == true` | **Fichier témoin N/A** | `has_cognitive_components = false` : fichier témoin obligatoire déclarant les sections `6.1`–`6.4` non applicables au runtime conformément à `0.5`, tout en documentant la frontière stricte avec l'AI-DLC / HITL et les `3` skills `.agents/skills/verify-formal-*`. |
| [`07-securite-pac.md`](07-securite-pac.md) | V2 | Obligatoire | **Activé** | Posture *Zero-Trust Loopback*, STRIDE + vecteurs AI-DLC `THR-01`..`THR-12`, identités/secrets locaux, crypto-agilité, *Policy-as-Code* et chaîne `0-dep`. |
| [`08-infra-reversibilite.md`](08-infra-reversibilite.md) (`8.1`–`8.4`) | V2 | Obligatoire | **Activé** | Vue déploiement `C4-PlantUML` (Windows 11 + WSL2 + burst Colab/SSH + Docker + WASM), capacité RAM/VRAM/NVMe, reprise `--resume` et portes locales. |
| **[`08-infra-reversibilite.md`](08-infra-reversibilite.md) (`8.5`)** | V2 | Obligatoire (**renforcée** si `T1_CRITIQUE` ou `T2_IMPORTANT`) | **Activée — Renforcée** | `criticality_tier = T2_IMPORTANT` et `has_external_saas_or_third_party = true` : portabilité formats ouverts (`FIBC`/`LUCC`/`TitanCert` JSON), absence d'*egress* WAN (`<= 4–6 KiB`), réversibilité complète et plan de sortie Google Colab / VMs SSH tierces. |
| [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | V2 | Obligatoire | **Activé** | Télémétrie 3 temps (`stderr` `[worker]`, SSE, `SlabDiskTracker`, `jobs.jsonl`), `SLI-01`..`SLI-08`, exploitation *Day 2*, FinOps `0 CU / 0 USD` (`CC-01`..`CC-10`) et GreenOps (`0 zmm`, TBW). |
| [`10-verification-derive.md`](10-verification-derive.md) (`10.1`, `10.2`, `10.4`) | V3a | Obligatoire | **Activé** | Environnements locaux/hors-ligne, `12` preuves automatisées (`PRF-01..12`) et `14` *Fitness Functions* bloquantes (`FF-01..14` : `verify_docs`, `verify_invariants`, `Z3`, `TLA+`, `14` mutations). |
| **[`10-verification-derive.md`](10-verification-derive.md) (`10.3`)** | V3a | `has_cognitive_components == true` | **Omise (N/A)** | `has_cognitive_components = false` : aucun banc d'*Evals* LLM ni *red teaming* de modèles cognitifs au runtime ; mention N/A normée en `10.3` renvoyant vers les preuves déterministes `10.2` et `10.4`. |
| [`11-adr-compromis.md`](11-adr-compromis.md) | V3a | Obligatoire | **Activé** | Index consolidé des `31` ADRs (`10` Solution + `21` locales), `ADR-REQ-01..06`, matrice des compromis (`CMP-01..08`) et risques résiduels. |
| [`12-transition-adoption.md`](12-transition-adoption.md) | V3a | Obligatoire | **Activé** | Jalonnement `Mermaid` (`P0`–`P4`), critères binaires *Go/No-Go* (`GNG-P2..P4`) et procédures de repli/abandon. |
| [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md) | V3b+ | Complément technique & pédagogique | **Activé** | Vulgarisation et architecture détaillée des moteurs `CPU/` (*FibCalc* `v6.0.0`) et `GPU/` (*FibTitan*), preuves et guide de choix. |
| [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md) | V0 | Obligatoire | **Activé** | Source lexicale normative créée en Vague 0. |
| [`annexes/A2-tracabilite.md`](annexes/A2-tracabilite.md) | V3b | Obligatoire | **Activé** | Matrice de traçabilité croisant `100 %` des `INV-01..12`, `QAS-01..12`, contraintes `1.5` et `THR-01..12` avec les contrôles et preuves automatisées. |
| [`annexes/A3-derogations.md`](annexes/A3-derogations.md) | V3a | Obligatoire | **Activé** | Registre des `7` exceptions techniques encadrées mécaniquement (`DER-01..07`, `0 //nolint`, `0 #nosec`). |
| [`annexes/A4-references.md`](annexes/A4-references.md) | V3a | Obligatoire | **Activé** | Liens versionnés vers [`Docs/REFERENCES.md`](../REFERENCES.md), normes RFC/NIST/OWASP/WCAG, DCD (`CPU/docs/`, `GPU/docs/`) et livrables d'exploitation. |
