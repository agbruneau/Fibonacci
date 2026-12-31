# Documentation d'architecture de solution — Plateforme `Fib`

> **Portail exécutif du monorepo [`agbruneau/Fibonacci`](../README.md)** (`github.com/agbruneau/Fib/*`)
> Cadre méthodologique : *Solutions Architect's Handbook (Fourth Edition)* — S. Shrivastava et N. Srivastav (Packt, 2026) [[1]](REFERENCES.md#ref-1), modèle multi-vues `4+1` de Kruchten [[2]](REFERENCES.md#ref-2) et modèle `C4` [[3]](REFERENCES.md#ref-3).

Ce répertoire `Docs/` fournit la **synthèse architecturale globale et de haut niveau** de la plateforme `Fib`. Conformément au principe de documentation en couches (*Solutions Architect's Handbook*, ch. 17), il gouverne la stratégie, les attributs de qualité, les contrats transversaux et les décisions structurantes sans dupliquer les détails d'implantation internes propres à chaque module.

---

## 1. Architecture documentaire en trois niveaux

```mermaid
flowchart TB
    subgraph L_SOL["Niveau 1 — Architecture de solution globale (Docs/)"]
        D_SAD["SAD.md — Document d'architecture de solution"]
        D_PAT["PRINCIPLES_AND_PATTERNS.md — Principes et patrons"]
        D_PIL["QUALITY_PILLARS.md — 5 piliers Well-Architected"]
        D_DAT["DATA_AND_CONTRACTS.md — Données et contrats"]
        D_DEV["DEVOPS_AND_VERIFICATION.md — DevSecOps et preuves"]
        D_REF["REFERENCES.md — Bibliographie normative"]
        D_ADR["adr/README.md — ADR-001..010 et fédération"]
        D_ARC["architecture/README.md — Vues C4, flux, hybride et sécurité"]
        D_DAS["das/INDEX.md — Dossier d'architecture de solution (DAS 2027, 18 fichiers)"]
    end

    subgraph L_MOD["Niveau 2 — Documentation d'ingénierie par module"]
        M_CPU["CPU/docs/ — FibCalc v6.0.0 (DAG 9/7, ADR 0001-0019)"]
        M_GPU["GPU/docs/ — FibTitan (DAG 11/13/4, R0..R3, ADR 0001-0002)"]
        M_COL["Colab/docs/ — FibColab v1.0.0 (DAG 9/10/5, Colab CU et SSH USD)"]
        M_CKP["Cockpit/README.md — FibCockpit v1.3 (DAG 10/22/2, SPA et SSE)"]
    end

    subgraph L_PRF["Niveau 3 — Gouvernance exécutable (Policy-as-Code, 0 CU / 0 USD)"]
        P_DOC["scripts/verify_docs.go — Cohérence AST doc ↔ code (7/7)"]
        P_INV["scripts/verify_invariants.go et arch_test.go — Invariants et DAGs"]
        P_FRM["formal/ — Z3 QF_BV (42/42), TLA+ TLC (3), rapid/testing.F et 14 mutations"]
    end

    L_SOL --> L_MOD
    L_MOD --> L_PRF
    L_SOL --> L_PRF
```

---

## 2. Parcours de lecture par partie prenante

| Partie prenante (ch. 1 & ch. 18) | Préoccupations principales | Point d'entrée recommandé |
|---|---|---|
| **Commanditaire / Décideur exécutif** | Proposition de valeur, périmètre MVP, TCO `0 CU / 0 USD`, risques résiduels et feuille de route | [`SAD.md` §1–§2](SAD.md#1-vue-densemble-de-la-solution) · [`das/INDEX.md`](das/INDEX.md) ([HTML](das/DAS-2027-Plateforme-Fib.html) · [PDF](das/DAS-2027-Plateforme-Fib.pdf)) · [`QUALITY_PILLARS.md` §5](QUALITY_PILLARS.md#5-optimisation-des-coûts-finops-et-green-it-chapitre-13) |
| **Architecte de solutions / Entreprise** | Découplage boîte noire, principes, patrons, compromis ADR et gouvernance AI-DLC / HITL | [`SAD.md`](SAD.md) · [`das/INDEX.md`](das/INDEX.md) ([HTML](das/DAS-2027-Plateforme-Fib.html) · [PDF](das/DAS-2027-Plateforme-Fib.pdf)) · [`PRINCIPLES_AND_PATTERNS.md`](PRINCIPLES_AND_PATTERNS.md) · [`adr/README.md`](adr/README.md) · [`architecture/README.md`](architecture/README.md) |
| **Ingénieur HPC, Systèmes ou Web** | Contrats binaires `FIBC`/`LUCC` v1, `TitanCert v1.1/v1.2`, `error_code`, DAGs et détails moteurs | [`DATA_AND_CONTRACTS.md`](DATA_AND_CONTRACTS.md) · [`../CPU/docs/ARCH.md`](../CPU/docs/ARCH.md) · [`../GPU/docs/ARCH.md`](../GPU/docs/ARCH.md) · [`../Colab/docs/ARCH.md`](../Colab/docs/ARCH.md) · [`../Cockpit/README.md`](../Cockpit/README.md) |
| **Auditeur Sécurité, Qualité & Preuves formelles** | Modèle STRIDE, confinement HTTP loopback / `*os.Root` (`6+1`) / `SEC-EXEC-01`, chaîne d'approvisionnement `0-dep`, Z3 & TLA+ | [`QUALITY_PILLARS.md` §2–§3](QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10) · [`architecture/security-and-governance.md`](architecture/security-and-governance.md) · [`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md) |

---

## 3. Sommaire du répertoire `Docs/`

| Document | Portée architecturale | Ancrage *Solutions Architect's Handbook (4e éd.)* |
|---|---|---|
| **[`SAD.md`](SAD.md)** | Document d'architecture de solution maître : contexte, NFRs, vue conceptuelle, 6 domaines d'architecture, livraison, exploitation et cycle de vie | Chapitres 1, 17, 18 |
| **[`PRINCIPLES_AND_PATTERNS.md`](PRINCIPLES_AND_PATTERNS.md)** | Principes directeurs, patrons de conception appliqués (Clean Architecture, Bulkhead, Circuit Breaker, Streaming, WASM Edge) et positionnement déterministe vs IA | Chapitres 2, 3, 4, 6, 7, 8 |
| **[`QUALITY_PILLARS.md`](QUALITY_PILLARS.md)** | Évaluation des 5 piliers Well-Architected : Performance, Sécurité (STRIDE), Fiabilité, Excellence opérationnelle, Coûts/FinOps & Green IT | Chapitres 9, 10, 11, 12, 13 |
| **[`DATA_AND_CONTRACTS.md`](DATA_AND_CONTRACTS.md)** | Gouvernance des données, trames binaires `FIBC`/`LUCC` v1, notation `sci61` $O(1)$, protocole `TitanCert v1.1/v1.2`, taxonomie `error_code` et règle `D-08` | Chapitres 15, 17 |
| **[`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md)** | Ingénierie de plateforme locale, DevSecOps, *Policy-as-Code* AST, tests E2E/interop et pyramide de preuves formelles (`Z3`, `TLA+`, `rapid`/`testing.F`, mutations) | Chapitres 14, 17 |
| **[`REFERENCES.md`](REFERENCES.md)** | Bibliographie normative d'architecture de solution, standards cryptographiques/Web et méthodes formelles | Chapitres 1–18 + normes RFC/NIST |
| **[`adr/README.md`](adr/README.md)** | Registre des **10 ADRs transversales** (`ADR-001`..`ADR-010`) et index fédéré des **21 ADRs locales** (`CPU/` `0001`–`0019`, `GPU/` `0001`–`0002`) | Chapitres 1, 4, 17 |
| **[`architecture/README.md`](architecture/README.md)** | Hub visuel des vues C4, intégration/processus, déploiement hybride local + cloud éphémère et sécurité/gouvernance | Chapitres 5, 10, 14, 17 |
| **[`das/INDEX.md`](das/INDEX.md)** | Dossier d'Architecture de Solution complet (**DAS 2027**, `18` fichiers structurés par vagues `V0–V3` : gouvernance, moteurs, vues C4, interopérabilité, données, frontière AI-DLC, sécurité PaC, infrastructure/réversibilité, observabilité/FinOps, vérification, ADRs, transition et annexes `A1–A4`) et registre des `80` sentinelles ouvertes · **Exports consolidés** : [`DAS-2027-Plateforme-Fib.html`](das/DAS-2027-Plateforme-Fib.html) (HTML5 autonome `0` CDN) & [`DAS-2027-Plateforme-Fib.pdf`](das/DAS-2027-Plateforme-Fib.pdf) (PDF A4 vectoriel) | Spécification DAS `2027.1-final` + Chapitres 1–18 |

---

## 4. Référentiels détaillés des modules du monorepo

- **Guide opérationnel et portes racine** : [`../README.md`](../README.md) · [`../Makefile`](../Makefile) · [`../scripts/check.ps1`](../scripts/check.ps1) · [`../scripts/check.sh`](../scripts/check.sh) · [`../scripts/verify_docs.go`](../scripts/verify_docs.go) · [`../scripts/verify_invariants.go`](../scripts/verify_invariants.go)
- **`CPU/` — FibCalc v6.0.0** : [`../CPU/README.md`](../CPU/README.md) · [`../CPU/docs/ARCH.md`](../CPU/docs/ARCH.md) · [`../CPU/docs/architecture/README.md`](../CPU/docs/architecture/README.md) · [`../CPU/docs/adr/README.md`](../CPU/docs/adr/README.md)
- **`GPU/` — FibTitan** : [`../GPU/README.md`](../GPU/README.md) · [`../GPU/docs/ARCH.md`](../GPU/docs/ARCH.md) · [`../GPU/docs/architecture/README.md`](../GPU/docs/architecture/README.md) · [`../GPU/docs/adr/`](../GPU/docs/adr/)
- **`Colab/` — FibColab v1.0.0** : [`../Colab/README.md`](../Colab/README.md) · [`../Colab/docs/ARCH.md`](../Colab/docs/ARCH.md) · [`../Colab/docs/CONTRACTS.md`](../Colab/docs/CONTRACTS.md) · [`../Colab/docs/OPERATIONS.md`](../Colab/docs/OPERATIONS.md) · [`../Colab/docs/SECURITY.md`](../Colab/docs/SECURITY.md) · [`../Colab/docs/TESTING.md`](../Colab/docs/TESTING.md) · [`../Colab/CHANGELOG.md`](../Colab/CHANGELOG.md) · [`../Colab/notebooks/fibcolab_ondemand.ipynb`](../Colab/notebooks/fibcolab_ondemand.ipynb)
- **`Cockpit/` — FibCockpit v1.3** : [`../Cockpit/README.md`](../Cockpit/README.md)
- **Vérification formelle** : [`../formal/tools.env`](../formal/tools.env) · [`../.agents/skills/verify-formal-arith/SKILL.md`](../.agents/skills/verify-formal-arith/SKILL.md) · [`../.agents/skills/verify-formal-states/SKILL.md`](../.agents/skills/verify-formal-states/SKILL.md) · [`../.agents/skills/verify-formal-concurrency/SKILL.md`](../.agents/skills/verify-formal-concurrency/SKILL.md)
