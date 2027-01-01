# A.4. Références normatives et artefacts liés

> **Annexe normative du Dossier d'Architecture de Solution (DAS 2027)** — Solution : **Plateforme `Fib`** ([`agbruneau/Fibonacci`](../../../README.md), modules Go `github.com/agbruneau/Fib/*`).
> **Rôle normatif** : inventaire versionné et vérifié mécaniquement (`scripts/verify_docs.go` Règle 5 & `scripts/verify_invariants.go`) de tous les documents d'architecture, Dossiers de Conception Détaillée (DCD), artefacts de gouvernance/IaC/preuves formelles et standards externes soutenant le présent DAS.
> **Références DAS internes** : [`00-gouvernance.md`](../00-gouvernance.md) · [`01-contexte-moteurs.md`](../01-contexte-moteurs.md) · [`02-contexte-c4.md`](../02-contexte-c4.md) · [`03-applicatif-c4.md`](../03-applicatif-c4.md) · [`04-interoperabilite.md`](../04-interoperabilite.md) · [`05-donnees.md`](../05-donnees.md) · [`06-cognitif-agentique.md`](../06-cognitif-agentique.md) · [`07-securite-pac.md`](../07-securite-pac.md) · [`08-infra-reversibilite.md`](../08-infra-reversibilite.md) · [`09-observabilite-day2-finops.md`](../09-observabilite-day2-finops.md) · [`10-verification-derive.md`](../10-verification-derive.md) · [`11-adr-compromis.md`](../11-adr-compromis.md) · [`12-transition-adoption.md`](../12-transition-adoption.md) · [`A1-glossaire.md`](A1-glossaire.md) · [`A3-derogations.md`](A3-derogations.md).

---

## A.4.1. Spécification DAS et référentiel d'architecture de niveau Solution (`Docs/`)

| Document / Artefact | Version / Baseline (`[VÉRIFIÉ]`) | Portée et rôle dans le DAS | Lien relatif vérifié |
|---|---|---|---|
| **Assemblage normatif DAS 2027** | `schema_version: 2027.1-final` | Point d'entrée, contrat structurel, directives épistémiques, vagues `V0 -> V3` et profil modulaire du DAS | [`Docs/das/INDEX.md`](../INDEX.md) |
| **Guide du monorepo `Fib`** | `agbruneau/Fibonacci` (`go 1.26.1`) | Comparatif des 4 modules, parité mesurée `F(10B)`/`pair(10B)`, arborescence et commandes racine | [`README.md`](../../../README.md) |
| **Portail exécutif `Docs/`** | Architecture 3 niveaux | Sommaire global et parcours par partie prenante | [`Docs/README.md`](../../README.md) |
| **Solution Architecture Document (SAD)** | v`3.0.0` (`2026-12-31`, `GREENFIELD`) | Baseline architecturale approuvée de niveau Solution (vues Kruchten `4+1`, 6 domaines, AI-DLC, risques) | [`Docs/SAD.md`](../../SAD.md) |
| **Principes et patrons** | *Solutions Architect's Handbook* ch. 2–8 | 10 principes directeurs, DAGs bijectifs, Bulkhead, Circuit Breaker, Streaming, WASM Edge, positionnement IA | [`Docs/PRINCIPLES_AND_PATTERNS.md`](../../PRINCIPLES_AND_PATTERNS.md) |
| **Cinq piliers Well-Architected** | *Solutions Architect's Handbook* ch. 9–13 | Performance, Sécurité STRIDE (`THR-01`..`THR-10`), Fiabilité, Excellence opérationnelle, FinOps & Green IT | [`Docs/QUALITY_PILLARS.md`](../../QUALITY_PILLARS.md) |
| **Données et contrats d'intégration** | *Solutions Architect's Handbook* ch. 15, 17 | Trames `FIBC`/`LUCC` v1, `sci61`, `TitanCert v1/v1.1/v1.2`, règle `D-08`, `6+1` `*os.Root`, taxonomie `error_code` | [`Docs/DATA_AND_CONTRACTS.md`](../../DATA_AND_CONTRACTS.md) |
| **DevSecOps et pyramide de preuves** | *Solutions Architect's Handbook* ch. 14, 17 | *Golden Paths* locaux (`0 CU`), *Policy-as-Code* (`PROTO-04`), couverture et vérification formelle `formal/` | [`Docs/DEVOPS_AND_VERIFICATION.md`](../../DEVOPS_AND_VERIFICATION.md) |
| **Bibliographie normative Solution** | `12` références numérotées (`[1]`–`[12]`) | Ouvrages de référence, standards RFC/NIST/OWASP/WCAG et méthodes formelles | [`Docs/REFERENCES.md`](../../REFERENCES.md) |
| **Registre fédéré des ADRs** | `10` ADRs Solution + `21` ADRs locales | `ADR-001`..`ADR-010` transversales et index fédéré `CPU/` (`0001`–`0019`) + `GPU/` (`0001`–`0002`) | [`Docs/adr/README.md`](../../adr/README.md) |
| **Hub des vues architecturales** | `5` vues C4 & Kruchten `4+1` | Index de [`system-context.md`](../../architecture/system-context.md), [`container-diagram.md`](../../architecture/container-diagram.md), [`integration-and-dataflow.md`](../../architecture/integration-and-dataflow.md), [`deployment-and-hybrid-cloud.md`](../../architecture/deployment-and-hybrid-cloud.md) et [`security-and-governance.md`](../../architecture/security-and-governance.md) | [`Docs/architecture/README.md`](../../architecture/README.md) |

---

## A.4.2. Dossiers de Conception Détaillée (DCD) et registres par module

| Module (`go 1.26.1`) | Version vérifiée | Documents DCD & références internes liées |
|---|---|---|
| **`CPU/` — *FibCalc*** | `v6.0.0` (défaut `dev`, DAG `9/7`) | [`CPU/README.md`](../../../CPU/README.md) · [`ARCH.md`](../../../CPU/docs/ARCH.md) · [`BUILD.md`](../../../CPU/docs/BUILD.md) · [`PERFORMANCE.md`](../../../CPU/docs/PERFORMANCE.md) · [`PORTABILITY.md`](../../../CPU/docs/PORTABILITY.md) · [`TESTING.md`](../../../CPU/docs/TESTING.md) · [`REFERENCES.md`](../../../CPU/docs/REFERENCES.md) (`23` réf.) · [`adr/README.md`](../../../CPU/docs/adr/README.md) (`19` ADRs `0001`–`0019`) · [`architecture/README.md`](../../../CPU/docs/architecture/README.md) |
| **`GPU/` — *FibTitan*** | `J6 · v1.6.0` / spec `v2.2` (défaut `0.2.0-m2`, DAG `11/13/4`) | [`GPU/README.md`](../../../GPU/README.md) · [`ARCH.md`](../../../GPU/docs/ARCH.md) · [`BUILD.md`](../../../GPU/docs/BUILD.md) · [`PERFORMANCE.md`](../../../GPU/docs/PERFORMANCE.md) · [`PORTABILITY.md`](../../../GPU/docs/PORTABILITY.md) · [`TESTING.md`](../../../GPU/docs/TESTING.md) · [`REFERENCES.md`](../../../GPU/docs/REFERENCES.md) (`14` réf.) · [`ADR-0001`](../../../GPU/docs/adr/0001-architecture-fibtitan.md) · [`ADR-0002`](../../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) · [`architecture/README.md`](../../../GPU/docs/architecture/README.md) |
| **`Colab/` — *FibColab*** | `v1.0.0` (défaut `1.0.0`, tags `Colab/v*`, DAG `9/10/5`) | [`Colab/README.md`](../../../Colab/README.md) · [`CHANGELOG.md`](../../../Colab/CHANGELOG.md) · [`ARCH.md`](../../../Colab/docs/ARCH.md) · [`CONTRACTS.md`](../../../Colab/docs/CONTRACTS.md) · [`OPERATIONS.md`](../../../Colab/docs/OPERATIONS.md) · [`SECURITY.md`](../../../Colab/docs/SECURITY.md) · [`TESTING.md`](../../../Colab/docs/TESTING.md) · [`fibcolab_ondemand.ipynb`](../../../Colab/notebooks/fibcolab_ondemand.ipynb) · [`remote_smoke_optin.sh`](../../../Colab/scripts/remote_smoke_optin.sh) · [`ssh_smoke_optin.sh`](../../../Colab/scripts/ssh_smoke_optin.sh) |
| **`Cockpit/` — *FibCockpit*** | `v1.3` (défaut `0.1.0-dev`, SPA `1.0.0`, DAG `10/22/2`) | [`Cockpit/README.md`](../../../Cockpit/README.md) · [`Cockpit/docs/ARCHITECTURE.md`](../../../Cockpit/docs/ARCHITECTURE.md) · [`Cockpit/web/package.json`](../../../Cockpit/web/package.json) |

---

## A.4.3. Artefacts de gouvernance exécutable, IaC, licences et vérification formelle

| Catégorie | Artefacts versionnés et liés (`[VÉRIFIÉ]`) | Rôle normatif |
|---|---|---|
| **Licences & attributions** | [`LICENSE`](../../../LICENSE) · [`NOTICE`](../../../NOTICE) · [`CPU/LICENSE`](../../../CPU/LICENSE) · [`CPU/NOTICE`](../../../CPU/NOTICE) · [`GPU/LICENSE`](../../../GPU/LICENSE) · [`Colab/LICENSE`](../../../Colab/LICENSE) | Licence Apache-2.0 racine/modules et attributions BSD-3-Clause (`bigfft`, Go `math/big`) + MIT (`react`, `react-dom`). |
| **IaC, conteneur & dev** | [`Makefile`](../../../Makefile) · [`CPU/Dockerfile`](../../../CPU/Dockerfile) · [`CPU/.devcontainer/devcontainer.json`](../../../CPU/.devcontainer/devcontainer.json) | Orchestration POSIX/WSL racine, image OCI distroless multi-arch épinglée `@sha256` (`SOURCE_DATE_EPOCH`) et Dev Container Go `1.26`. |
| **Portes qualité & interop (`0 CU`)** | [`scripts/check.ps1`](../../../scripts/check.ps1) · [`scripts/check.sh`](../../../scripts/check.sh) · [`scripts/verify_docs.go`](../../../scripts/verify_docs.go) · [`scripts/verify_invariants.go`](../../../scripts/verify_invariants.go) · [`scripts/test-interop.ps1`](../../../scripts/test-interop.ps1) · [`scripts/test-interop.sh`](../../../scripts/test-interop.sh) · [`scripts/test-wasm-verifier.ps1`](../../../scripts/test-wasm-verifier.ps1) · [`scripts/test-wasm-verifier.sh`](../../../scripts/test-wasm-verifier.sh) · [`scripts/campaign-win.ps1`](../../../scripts/campaign-win.ps1) | Portes monorepo `8` étapes, contrôle AST doc↔code `7/7` (`--self-test`), invariants `4` modules + `Docs/`/`formal/`/`.agents/`, parité binaire croisée, E2E WASM hors-ligne et pilote hôte Windows VHDX/SMART. |
| **Épinglage d'outillage (4 voies)** | [`CPU/scripts/tools.env`](../../../CPU/scripts/tools.env) · [`GPU/scripts/tools.env`](../../../GPU/scripts/tools.env) · [`Colab/scripts/tools.env`](../../../Colab/scripts/tools.env) · [`Cockpit/scripts/tools.env`](../../../Cockpit/scripts/tools.env) | Synchronisation bloquante `golangci-lint@v2.15.0`, `govulncheck@v1.7.0` (+ `gosec@v2.30.0`, `benchstat` dans `CPU/`). |
| **Vérification formelle (`formal/`)** | [`formal/tools.env`](../../../formal/tools.env) · [`gen_smt.go`](../../../formal/smt/gen_smt.go) · [`ast_lock.json`](../../../formal/smt/ast_lock.json) · [`ntt_arith.smt2`](../../../formal/smt/ntt_arith.smt2) · [`garner_192.smt2`](../../../formal/smt/garner_192.smt2) · [`memory_sat.smt2`](../../../formal/smt/memory_sat.smt2) · [`oracle_bitlen.smt2`](../../../formal/smt/oracle_bitlen.smt2) · [`GCController.tla`](../../../formal/tla/GCController.tla) · [`CockpitScheduler.tla`](../../../formal/tla/CockpitScheduler.tla) · [`ProcessSupervision.tla`](../../../formal/tla/ProcessSupervision.tla) · [`verify-formal.ps1`](../../../formal/scripts/verify-formal.ps1) · [`verify-formal.sh`](../../../formal/scripts/verify-formal.sh) · [`test-mutations.ps1`](../../../formal/scripts/test-mutations.ps1) · [`test-mutations.sh`](../../../formal/scripts/test-mutations.sh) | Épinglage SHA-256 (`Z3 5.4.1`, `tla2tools.jar 1.8.0`), verrou AST `8` fichiers/`31` const/`18` funcs, `55/55` preuves `QF_BV` `unsat`, `3` modèles `TLA+` sans `-deadlock` + témoin négatif `SharedBug` et qualification par `14/14` mutations `-overlay` (Windows + Linux/WSL2). |
| **Skills d'ingénierie AI-DLC (HITL)** | [`verify-formal-arith/SKILL.md`](../../../.agents/skills/verify-formal-arith/SKILL.md) · [`verify-formal-states/SKILL.md`](../../../.agents/skills/verify-formal-states/SKILL.md) · [`verify-formal-concurrency/SKILL.md`](../../../.agents/skills/verify-formal-concurrency/SKILL.md) | Procédures de vérification formelle encadrant les assistants d'ingénierie hors runtime (`06-cognitif-agentique.md`). |

---

## A.4.4. Standards normatifs externes, cadres réglementaires et bibliographie

| Référence / Norme | Éditeur / Version | Application concrète dans la plateforme `Fib` | Ancrage bibliographique |
|---|---|---|---|
| ***Solutions Architect's Handbook*** | S. Shrivastava & N. Srivastav, 4e éd., Packt, nov. 2026 (ISBN 978-1-80611-413-9) | Cadre méthodologique du SAD, 5 piliers Well-Architected, gouvernance AI-DLC / HITL | [`Docs/REFERENCES.md#ref-1`](../../REFERENCES.md#ref-1) |
| **Modèle de vues `4+1`** | P. B. Kruchten, *IEEE Software* 12(6), 1995 | Séparation Logique / Développement / Processus / Déploiement / Scénarios | [`Docs/REFERENCES.md#ref-2`](../../REFERENCES.md#ref-2) |
| **Modèle `C4` & `C4-PlantUML`** | S. Brown (`c4model.com`) | Vues Contexte (`02`), Conteneurs & Composants (`03`) et Déploiement (`08`) | [`Docs/REFERENCES.md#ref-3`](../../REFERENCES.md#ref-3) |
| **Format ADR immuable** | M. Nygard, Cognitect, 2011 | Structure des `31` ADRs (`10` Solution + `21` locales) | [`Docs/REFERENCES.md#ref-4`](../../REFERENCES.md#ref-4) |
| **IETF RFC 6962** (*Certificate Transparency*) | IETF, juin 2013 | Séparation feuille/nœud des arbres de Merkle en streaming (`16 MiB` défaut) | [`Docs/REFERENCES.md#ref-5`](../../REFERENCES.md#ref-5) |
| **IETF RFC 8032** (*EdDSA / Ed25519*) | IETF, janvier 2017 | Signatures déterministes `FIBTITAN-SIG-V1` (`TitanCert v1.1/v1.2`) et `FIBTITAN-CKPT-SIG-V1` | [`Docs/REFERENCES.md#ref-6`](../../REFERENCES.md#ref-6) |
| **NIST FIPS PUB 180-4** (*SHA-256*) | NIST, août 2015 | Empreintes `FIBC`/`LUCC`, `BoundarySHA256`, Merkle, `cert_sha256` et vérification d'outils | [`Docs/REFERENCES.md#ref-7`](../../REFERENCES.md#ref-7) |
| **NIST FIPS PUB 204 (`ML-DSA`) & 205 (`SLH-DSA`)** | NIST, août 2024 | Trajectoire cible d'agilité cryptographique post-quantique sur domaines versionnés (`07-securite-pac.md` §7.3) | [`Docs/REFERENCES.md#ref-7`](../../REFERENCES.md#ref-7) |
| **OWASP ASVS 4.0.3, Top 10 API, CWE-1236 & RFC 4180** | OWASP / MITRE / IETF | Sécurité HTTP loopback, anti-CSRF, `*os.Root`, bornes payloads et neutralisation CSV (`sanitizeCSVCell`) | [`Docs/REFERENCES.md#ref-8`](../../REFERENCES.md#ref-8) |
| **W3C WCAG 2.1 / 2.2 (AA/AAA)** | W3C | Accessibilité `FibCockpit` et portail WASM (`> 17:1` `dark`, `21:1` `high-contrast`, clavier, ARIA) | [`Docs/REFERENCES.md#ref-9`](../../REFERENCES.md#ref-9) |
| **TLA+ / `TLC 1.8.0`** | L. Lamport, Addison-Wesley, 2002 | Model checking exhaustif concurrent (`GCController`, `CockpitScheduler`, `ProcessSupervision`) | [`Docs/REFERENCES.md#ref-10`](../../REFERENCES.md#ref-10) |
| **Solveur SMT `Z3 5.4.1`** | L. de Moura & N. Bjørner, TACAS 2008 | Preuves `QF_BV` `unsat` (`55/55`) de l'arithmétique NTT/Garner, `ExactBitlen` et budgets saturants | [`Docs/REFERENCES.md#ref-11`](../../REFERENCES.md#ref-11) |
| **Bibliographies algorithmiques moteurs** | `23` réf. `CPU/` + `14` réf. `GPU/` | Takahashi, Schönhage–Strassen, Karatsuba, Bailey, Winograd, Montgomery, Garner, Toom–Cook, Bodrato, Sinclair-7 | [`Docs/REFERENCES.md#ref-12`](../../REFERENCES.md#ref-12) |
| **Cadres réglementaires (contexte entreprise)** | Loi 25 (QC), LPRPDE (CA), RGPD (UE), DORA (UE 2022/2554), BSIF, AI Act (UE) | Hors portée par défaut en outil scientifique local sans PII ni IA runtime ; statuts soumis à validation juridique avant usage réglementé | [`01-contexte-moteurs.md`](../01-contexte-moteurs.md) §1.5 |

---

## A.4.5. Artefacts d'entreprise liés (DEX, standards internes et fiches IA)

| Type d'artefact attendu par le DAS 2027 | État dans le dépôt et référence ou sentinelle |
|---|---|
| **Dossier d'Exploitation (DEX)** | Les procédures opérationnelles locales résident actuellement dans [`README.md`](../../../README.md), [`Docs/DEVOPS_AND_VERIFICATION.md`](../../DEVOPS_AND_VERIFICATION.md) et [`09-observabilite-day2-finops.md`](../09-observabilite-day2-finops.md) §9.3 ; aucun DEX d'entreprise séparé n'existe dans le dépôt : [À_ENTRER: lien_versionne_dossier_exploitation_DEX_entreprise_et_procedures_astreinte]. |
| **Standards internes d'architecture, sécurité et cloud d'entreprise** | Dépôt open source individuel sans rattachement à un référentiel interne d'entreprise : [À_ENTRER: liens_versionnes_standards_internes_securite_cloud_et_architecture_entreprise]. |
| **Fiches d'homologation des modèles IA** | **Non applicable au runtime** conformément à [`00-gouvernance.md`](../00-gouvernance.md) §0.5 (`has_cognitive_components: false`) et [`06-cognitif-agentique.md`](../06-cognitif-agentique.md). Pour l'encadrement éventuel des fournisseurs d'assistants d'ingénierie AI-DLC en entreprise, voir [`06-cognitif-agentique.md`](../06-cognitif-agentique.md) §6.4. |
