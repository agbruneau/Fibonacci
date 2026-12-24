# Document d'architecture de solution — Solution Architecture Document (SAD)

> **Statut du modèle** : Gabarit de production prêt à remplir, aligné sur les pratiques d'architecture de solutions d'entreprise (greenfield, migration infonuagique, modernisation de systèmes patrimoniaux, IA générative et IA agentique).
> **Utilisation** : Remplacer chaque balise `[À compléter : ...]` par les données du projet, conserver uniquement les blocs `[PROFIL : ...]` applicables et maintenir ce document versionné avec le code et les décisions d'architecture (ADR).

---

## Table des matières

- [0. Contrôle du document, mode d'emploi et matrice des vues](#0-contrôle-du-document-mode-demploi-et-matrice-des-vues)
  - [0.1 Bloc de contrôle du document](#01-bloc-de-contrôle-du-document)
  - [0.2 Mode d'emploi rapide et conventions du gabarit](#02-mode-demploi-rapide-et-conventions-du-gabarit)
  - [0.3 Matrice des vues du SAD](#03-matrice-des-vues-du-sad)
- [1. Vue d'ensemble de la solution](#1-vue-densemble-de-la-solution)
  - [1.1 Sommaire exécutif et vue d'ensemble](#11-sommaire-exécutif-et-vue-densemble)
  - [1.2 Objectif de la solution et résultats mesurables](#12-objectif-de-la-solution-et-résultats-mesurables)
  - [1.3 Portée de la solution et découpage MVP](#13-portée-de-la-solution-et-découpage-mvp)
  - [1.4 Hypothèses et inconnues ouvertes](#14-hypothèses-et-inconnues-ouvertes)
  - [1.5 Contraintes d'architecture](#15-contraintes-darchitecture)
  - [1.6 Dépendances amont et aval](#16-dépendances-amont-et-aval)
  - [1.7 Décisions d'architecture clés et gabarits ADR](#17-décisions-darchitecture-clés-et-gabarits-adr)
- [2. Contexte d'affaires](#2-contexte-daffaires)
  - [2.1 Capacités d'affaires et analyse du statu quo](#21-capacités-daffaires-et-analyse-du-statu-quo)
  - [2.2 Exigences d'affaires clés et traçabilité](#22-exigences-daffaires-clés-et-traçabilité)
  - [2.3 Processus d'affaires clés](#23-processus-daffaires-clés)
  - [2.4 Parties prenantes et gouvernance](#24-parties-prenantes-et-gouvernance)
  - [2.5 Exigences non fonctionnelles](#25-exigences-non-fonctionnelles)
- [3. Vue conceptuelle de la solution](#3-vue-conceptuelle-de-la-solution)
  - [3.1 Architecture conceptuelle globale](#31-architecture-conceptuelle-globale)
  - [3.2 Extension conceptuelle pour la couche Agentic AI](#32-extension-conceptuelle-pour-la-couche-agentic-ai)
- [4. Architecture de la solution](#4-architecture-de-la-solution)
  - [4.1 Architecture d'information](#41-architecture-dinformation)
  - [4.2 Architecture applicative, implantation et vue processus](#42-architecture-applicative-implantation-et-vue-processus)
  - [4.3 Architecture de données](#43-architecture-de-données)
  - [4.4 Architecture d'intégration](#44-architecture-dintégration)
  - [4.5 Architecture d'infrastructure et vue de déploiement](#45-architecture-dinfrastructure-et-vue-de-déploiement)
  - [4.6 Architecture de sécurité](#46-architecture-de-sécurité)
  - [4.7 Architecture des coûts et FinOps](#47-architecture-des-coûts-et-finops)
- [5. Livraison de la solution](#5-livraison-de-la-solution)
  - [5.1 Développement et ingénierie de plateforme](#51-développement-et-ingénierie-de-plateforme)
  - [5.2 Tests, validation et évaluations](#52-tests-validation-et-évaluations)
  - [5.3 Migration des données](#53-migration-des-données)
  - [5.4 Déploiement et livraison continue](#54-déploiement-et-livraison-continue)
  - [5.5 Transition, coexistence et bascule](#55-transition-coexistence-et-bascule)
  - [5.6 Transfert opérationnel](#56-transfert-opérationnel)
  - [5.7 Mise hors service applicative](#57-mise-hors-service-applicative)
  - [5.8 Gouvernance de livraison IA et alignement SDLC et AI-DLC](#58-gouvernance-de-livraison-ia-et-alignement-sdlc-et-ai-dlc)
- [6. Gestion et exploitation de la solution](#6-gestion-et-exploitation-de-la-solution)
  - [6.1 Gestion opérationnelle, actifs et configuration](#61-gestion-opérationnelle-actifs-et-configuration)
  - [6.2 Outils de gestion des versions et mises à niveau](#62-outils-de-gestion-des-versions-et-mises-à-niveau)
  - [6.3 Outils de gestion d'infrastructure, CloudOps et AIOps](#63-outils-de-gestion-dinfrastructure-cloudops-et-aiops)
  - [6.4 Surveillance, alertes et tableau de bord opérationnel](#64-surveillance-alertes-et-tableau-de-bord-opérationnel)
  - [6.5 Soutien en production, SLA et gestion des incidents](#65-soutien-en-production-sla-et-gestion-des-incidents)
  - [6.6 Reprise après sinistre et continuité des affaires](#66-reprise-après-sinistre-et-continuité-des-affaires)
  - [6.7 Exploitation des solutions IA et critères de retrait](#67-exploitation-des-solutions-ia-et-critères-de-retrait)
- [7. Annexes et registre de preuves](#7-annexes-et-registre-de-preuves)
  - [7.1 Annexe A.1 Enjeux ouverts, risques et risque résiduel](#71-annexe-a1-enjeux-ouverts-risques-et-risque-résiduel)
  - [7.2 Annexe A.2 Preuves de concept et évaluations d'architecture](#72-annexe-a2-preuves-de-concept-et-évaluations-darchitecture)
  - [7.3 Annexe A.3 Comparaisons d'outils et arbitrage Build vs Buy](#73-annexe-a3-comparaisons-doutils-et-arbitrage-build-vs-buy)
  - [7.4 Annexe A.4 Fournisseurs, partenaires et approvisionnement IT RFx](#74-annexe-a4-fournisseurs-partenaires-et-approvisionnement-it-rfx)
  - [7.5 Annexe A.5 Registre des preuves IA](#75-annexe-a5-registre-des-preuves-ia)
  - [7.6 Annexe A.6 Glossaire, langage ubiquitaire et références croisées](#76-annexe-a6-glossaire-langage-ubiquitaire-et-références-croisées)
- [8. Gouvernance du cycle de vie du SAD et listes de contrôle](#8-gouvernance-du-cycle-de-vie-du-sad-et-listes-de-contrôle)
  - [8.1 Cycle de vie du SAD et intégration au workflow d'ingénierie](#81-cycle-de-vie-du-sad-et-intégration-au-workflow-dingénierie)
  - [8.2 Workflow de rédaction assisté par IA générative et gouvernance HITL](#82-workflow-de-rédaction-assisté-par-ia-générative-et-gouvernance-hitl)
  - [8.3 Liste de contrôle normative GenAI, Agentic AI et modernisation](#83-liste-de-contrôle-normative-genai-agentic-ai-et-modernisation)
  - [8.4 Listes de contrôle finales de revue d'architecture](#84-listes-de-contrôle-finales-de-revue-darchitecture)

---

## 0. Contrôle du document, mode d'emploi et matrice des vues

### 0.1 Bloc de contrôle du document

> **Consigne** : Maintenir ce bloc à jour à chaque changement de phase du cycle de vie ou d'ADR majeure. Le SAD est la référence d'architecture approuvée (*approved architecture baseline*) et non une présentation figée créée uniquement au démarrage du projet.

#### Métadonnées du document

| Attribut | Valeur |
|---|---|
| **Nom de la solution / du programme** | `[À compléter : nom officiel de la solution]` |
| **Identifiant de projet / portefeuille** | `[À compléter : ID interne / code budgétaire]` |
| **Version du SAD** | `[À compléter : ex. 0.1.0-brouillon / 1.0.0-approuvé]` |
| **Statut du cycle de vie** | `[À compléter : Initiation ; Collecte d'exigences ; Rédaction ; Revue et rétroaction ; Finalisation ; Implantation ; Maintenance]` |
| **Niveau de confidentialité** | `[À compléter : Public ; Interne ; Confidentiel ; Restreint / Réglementé]` |
| **Profil(s) actif(s)** | `[À compléter : GREENFIELD ; MIGRATION CLOUD ; MODERNISATION LEGACY ; GENAI / AGENTIC AI]` |
| **Propriétaire du SAD (Solutions Architect)** | `[À compléter : nom, rôle et courriel]` |
| **Commanditaire d'affaires (*Sponsor*)** | `[À compléter : nom, titre et unité d'affaires]` |
| **Date de dernière revue ARB / conception** | `[À compléter : AAAA-MM-JJ]` |
| **Prochaine date ou déclencheur de révision** | `[À compléter : AAAA-MM-JJ ou changement majeur de portée/outil/autonomie]` |

#### Approbateurs et signataires

| Rôle / Comité | Nom et titre | Statut | Date | Référence de décision / PV |
|---|---|---|---|---|
| **Commanditaire d'affaires** | `[À compléter]` | `[En attente ; Approuvé ; Approuvé avec réserves]` | `[AAAA-MM-JJ]` | `[À compléter]` |
| **Propriétaire de produit (*Product Owner*)** | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` |
| **Architecte de solutions principal** | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` |
| **Comité d'architecture (ARB) / Enterprise Architect** | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` |
| **Sécurité et conformité (*Security Architect*)** | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` |
| **Exploitation et SRE (*Operations Owner*)** | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` |
| **Propriétaire des données / Risque IA** *(si applicable)* | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` |

#### Historique des révisions

| Version | Date | Auteur | Résumé des modifications | ADRs / Changements liés | Approuvé par |
|---|---|---|---|---|---|
| `0.1.0` | `[AAAA-MM-JJ]` | `[À compléter]` | Ébauche initiale issue de l'initiation et de la collecte d'exigences | `[ADR-001]` | `[En attente]` |
| `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` |

#### Index des dépôts de preuves liés (Documentation en couches)

> **Consigne** : Appliquer l'approche de **documentation en couches (*layered documentation*)**. Conserver dans le SAD le contexte d'affaires, les frontières système, les vues majeures, les attributs de qualité, les risques et les décisions ; lier ici les dépôts versionnés contenant les artefacts détaillés ou volatils afin d'éviter la dérive documentaire.

| Couche d'artefacts | Contenu hébergé hors SAD | Dépôt / Lien versionné | Version / Étiquette approuvée | Propriétaire |
|---|---|---|---|---|
| **Exigences détaillées** | Spécifications fonctionnelles détaillées (*BRS/SRS*, *user stories*, critères d'acceptation) | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Registre ADR** | Fichiers complets des *Architecture Decision Records* | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Conception détaillée et API** | Spécifications OpenAPI/AsyncAPI/Protobuf, diagrammes de classes, algorithmes | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Modèles de données physiques** | ERD table par table, schémas DDL, *data contracts*, lignage | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Code applicatif et IaC** | Dépôts Git, Terraform/CDK/CloudFormation, pipelines CI/CD, GitOps, *Policy as Code* | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Preuves de tests et sécurité** | Rapports de tests (charge, sécurité, résilience, UAT), modèle de menaces détaillé, SBOM | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Exploitation et runbooks** | *Runbooks*, *playbooks*, procédures de déploiement/DR, tableaux de bord | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |
| **Artefacts et preuves IA** *(si applicable)* | *Prompts*, politiques, contrats d'outils/MCP, jeux d'évaluation, *model cards*, *red team* | `[À compléter : URL]` | `[À compléter]` | `[À compléter]` |

---

### 0.2 Mode d'emploi rapide et conventions du gabarit

#### Objectifs normatifs du SAD

Ce document doit satisfaire six finalités vérifiables avant approbation :

- [ ] Communiquer la solution applicative de bout en bout à toutes les parties prenantes dans un langage clair (accessible aux décideurs d'affaires tout en reliant le contexte d'affaires à la conception technique).
- [ ] Présenter une vue d'ensemble et des vues d'architecture complémentaires répondant aux attributs de qualité de service (*reliability, security, performance, scalability*).
- [ ] Assurer la traçabilité complète des choix d'architecture vers les exigences fonctionnelles et non fonctionnelles (NFRs).
- [ ] Fournir toutes les vues requises pour la conception détaillée, la construction, les tests et l'implantation.
- [ ] Préciser les impacts de la solution aux fins d'estimation, de planification et de livraison.
- [ ] Définir la continuité des affaires (DR/BCP) et les pratiques opérationnelles garantissant la disponibilité et le soutien après la mise en production.

#### Adaptation par profil de projet

> **Consigne** : Ne conserver que les blocs conditionnels correspondant au(x) profil(s) coché(s) en §0.1. Un projet peut combiner plusieurs profils (ex. `[PROFIL : MODERNISATION LEGACY]` + `[PROFIL : GENAI / AGENTIC AI]`).

| Profil de projet | Quand l'activer | Sections et blocs conditionnels à remplir en priorité |
|---|---|---|
| `[PROFIL : GREENFIELD]` | Nouveau produit, nouvelle plateforme ou nouvelle capacité bâtie de zéro. | Socle complet (§0 à §8), priorisation MVP/MoSCoW (§1.3), choix de style applicatif et Cloud-Native (§3.1, §4.2), fondations irréversibles dès le jour 1. |
| `[PROFIL : MIGRATION CLOUD]` | Déplacement d'applications vers le cloud public, privé, hybride ou multi-cloud. | Blocs `[PROFIL : MIGRATION CLOUD]` : rationalisation et stratégies 7R/8 options (§4.2.5), connectivité hybride/12 règles réseau (§4.5), migration données/serveurs et bascule Blue-Green (§5.3, §5.5), CloudOps (§6.3). |
| `[PROFIL : MODERNISATION LEGACY]` | Transformation d'un système patrimonial ou mainframe freinant la vitesse, l'intégration, le coût ou la conformité. | Blocs `[PROFIL : MODERNISATION LEGACY]` : diagnostic 4 axes (§2.1), états actuel/transition/cible et 9 dispositions (§4.2.5), découplage code partagé et coexistence (§4.3–§4.4), vagues, réconciliation, *rollback* et mise hors service (§5.5, §5.7), *runbooks* triple-état (§6.5). |
| `[PROFIL : GENAI / AGENTIC AI]` | Solution intégrant des modèles de fondation (FM/LLM), du RAG, un agent IA ou un système multi-agents. | Blocs `[PROFIL : GENAI / AGENTIC AI]` : qualification et portée négative (§1.3, §3.2), ADR agentique (§1.7), NFRs agentiques (§2.5), couche Agentic AI et Control/Execution Plane (§3.2), données dérivées/RAG/mémoire (§4.3.3), outils/MCP/A2A (§4.4.2), sécurité/menaces étendues (§4.6.3), coûts IA/vLLM (§4.7.3), gouvernance CI/CD IA (§5.8), 8 métriques et retrait (§6.7), 12 critères RFx et 9 preuves IA (§7.4–§7.5), Tableau 17.2 (§8.3). |

#### Conventions de rédaction, d'identifiants et de schématisation

- **Balises à remplir** : `[À compléter : ...]` signale un contenu obligatoire à substituer avant la revue finale.
- **Chaîne d'identifiants de traçabilité** : utiliser les préfixes suivants pour relier de bout en bout décisions, exigences, risques, preuves de tests et mesures opérationnelles (`ADR ↔ REQ/NFR ↔ RSK/THR ↔ TST ↔ MET`) :
  - `OBJ-xx` (Objectif mesurable / OKR) · `CAP-xx` (Capacité d'affaires) · `REQ-xx` (Exigence fonctionnelle clé) · `NFR-xxx` (Exigence non fonctionnelle) · `ASM-xx` (Hypothèse) · `CON-xx` (Contrainte) · `DEP-xx` (Dépendance) · `ADR-xxx` (Décision d'architecture) · `CMP-xx` (Composant applicatif/logique) · `INT-xx` (Interface/Intégration) · `TL-xx` (Outil / *Skill* / serveur MCP / lien A2A) · `THR-xx` (Menace) · `RSK-xx` (Risque) · `ISS-xx` (Enjeu ouvert) · `TST-xx` (Preuve de test ou d'évaluation) · `MET-xx` (Mesure opérationnelle / SLI) · `EVD-xx` (Preuve IA ou d'architecture).
- **Outils de schématisation** : ce gabarit privilégie les **diagrammes en code** (**Mermaid** directement versionné ici, ou **PlantUML** en dépôt lié) afin qu'ils évoluent dans les mêmes revues que le code. Selon les besoins des parties prenantes, les vues peuvent être complétées par des diagrammes **UML**, des **diagrammes de blocs simples**, ou des schémas **Microsoft Visio** / **draw.io** dotés des icônes officielles des fournisseurs infonuagiques.
- **Adaptation par auditoire** : rédiger un **récit décisionnel unique** dont le vocabulaire s'adapte sans altérer les faits ni la recommandation (direction : valeur client, TCO/ROI, risque et décision en ≤ 5 min ; produit : expérience et délai de mise en marché ; ingénierie : interfaces et modes de panne ; sécurité : identité et résidence des données ; exploitation : soutenabilité et reprise).

#### Bonnes pratiques et pièges à éviter

| Pratique attendue | Piège à éviter |
|---|---|
| Rédiger en langage clair et concis, compréhensible par les affaires et utile aux équipes techniques. | Surcomplexifier l'architecture ou produire un jargon déconnecté des résultats d'affaires. |
| Garder le SAD vivant et synchronisé avec le code et les ADR au sein du workflow d'ingénierie. | Traiter le SAD comme un document figé trop rigide qui dérive en trois vérités distinctes (déployé, décidé, documenté). |
| Impliquer régulièrement les parties prenantes (affaires, produit, sécurité, SRE, ARB, clients). | Concevoir en vase clos et découvrir des écarts de conformité, d'exploitation ou de portée en fin de livraison. |
| Appliquer la documentation en couches (résumé architectural dans le SAD, détails volatils dans des dépôts versionnés liés). | Copier des schémas physiques, *prompts* ou contrats d'API bruts dans un document monolithique impossible à maintenir. |
| Maintenir le SAD à jour pour préserver le savoir organisationnel lors des changements d'équipe ou de rôle. | Laisser les choix critiques reposer uniquement sur la mémoire individuelle et perdre le contexte décisionnel au fil du projet. |

---

### 0.3 Matrice des vues du SAD

> **Consigne** : Cocher les vues retenues pour ce projet et vérifier que chaque groupe de parties prenantes dispose d'une vue répondant à ses préoccupations. Les vues GenAI / Agentic AI **complètent** les vues standard sans jamais les remplacer. Les **15 diagrammes Mermaid** du gabarit sont numérotés séquentiellement de `D01` à `D15`.

#### Carte des vues du SAD et parties prenantes (`D01`)

```mermaid
flowchart TB
    subgraph BASE["7 vues de base du SAD"]
        V_BUS["Vue Affaires"]
        V_LOG["Vue Logique"]
        V_PRO["Vue Processus - Kruchten 4+1"]
        V_IMP["Vue Implantation et Développement"]
        V_DAT["Vue Données"]
        V_DEP["Vue Déploiement"]
        V_OPS["Vue Opérationnelle"]
    end

    subgraph OPT["Vues optionnelles et transversales"]
        V_SCE["Vue Scénarios et Cas d'usage"]
        V_PHY["Vue Physique"]
        V_NET["Vue Réseau"]
        V_SEC["Vue Sécurité et Contrôles"]
        V_FIN["Vue Coûts et FinOps"]
    end

    subgraph AI["Vues additionnelles GenAI et Agentic AI"]
        V_MOD["Modèles, connaissances et mémoire"]
        V_AGT["État de workflow, outils MCP et A2A"]
        V_GOV["Approbation HITL, évaluation et audit"]
    end

    subgraph STK["Parties prenantes clés"]
        S_BIZ["Direction, commanditaires, analystes d'affaires"]
        S_DEV["Développeurs, architectes, gestionnaires de projet"]
        S_SEC["Sécurité, conformité, comité ARB"]
        S_OPS["Opérations, SRE, plateforme, DevOps"]
    end

    V_BUS --> S_BIZ
    V_SCE --> S_BIZ
    V_FIN --> S_BIZ
    V_LOG --> S_DEV
    V_PRO --> S_DEV
    V_IMP --> S_DEV
    V_DAT --> S_DEV
    V_DAT --> S_SEC
    V_SEC --> S_SEC
    V_GOV --> S_SEC
    V_DEP --> S_OPS
    V_PHY --> S_OPS
    V_NET --> S_OPS
    V_OPS --> S_OPS
    V_MOD --> S_DEV
    V_AGT --> S_DEV
    V_GOV --> S_OPS
```

| Vue d'architecture | Statut | Préoccupations couvertes | Parties prenantes cibles | Section(s) du SAD | Diagrammes / Artefacts | Incluse |
|---|---|---|---|---|---|---|
| **Business view** | Base | Capacités d'affaires, résultats mesurables, parties prenantes, valeur, contraintes et NFRs | Commanditaires, direction, analystes d'affaires, PM | §0.3, §1, §2 | `D01`, `D02`, `D03` | [ ] |
| **Logical view** | Base | Domaines logiques, *bounded contexts*, services, composants, architecture d'information et trajectoire cible (indépendants du déploiement physique) | Architectes, développeurs, produit, UX, ARB | §3.1, §4.1, §4.2 | `D04`, `D05`, `D06`, `D08` | [ ] |
| **Process view (Kruchten 4+1)** | Base | Comportement d'exécution (*runtime*), concurrence, communication, synchronisation, files, workers, scalabilité et performance *(les flux métier relèvent de la vue Scénarios)* | Développeurs, SRE, ingénieurs performance | §4.2.4 | `D07` | [ ] |
| **Vue d'implantation / développement (*Implementation / Development view*)** | Base | Organisation logicielle : modules, paquets, dépôts, bibliothèques partagées, frontières de responsabilités et transition ; renvoi aux ADRs (diagrammes de classes détaillés hors SAD) | Développeurs, responsables techniques, DevOps | §4.2.3, §4.2.5, §5.1 | `D08`, table §4.2.3, dépôts Git | [ ] |
| **Data view** | Base | Domaines de données, propriétaires, systèmes faisant autorité vs données dérivées IA, flux, classification, accès, rétention/suppression, lignage, intégrité | Data architects, développeurs, sécurité, analytique | §4.3 | `D09`, `D10` | [ ] |
| **Deployment view** | Base | Topologie de production (pare-feu, répartiteurs de charge, calcul, bases de données) en vue simplifiée affaires et vue technique nœuds/dépendances | Infrastructure, DevOps, SRE, affaires | §4.5 | `D12` | [ ] |
| **Operational view** | Base | Maintien post-lancement : SLAs/SLOs, surveillance/alertes, DR/BCP, soutien, correctifs, sauvegardes/reprise, incidents de sécurité et cycle de vie gouverné | Opérations, SRE, soutien, gestionnaires de service | §6, §8 | `D14`, `D15`, tables §6.1–§6.7 | [ ] |
| **Scenarios / Use-case view (+1 Kruchten)** | Optionnelle | Flux métier de bout en bout, parcours d'information et scénarios d'exception illustrant et validant l'architecture | Analystes d'affaires, clients, QA, UX, architectes | §2.3, §4.1 | `D03`, `D05` | [ ] |
| **Physical architecture view** | Optionnelle | Ressources physiques, emplacements, sites sur site/souverains/edge, interconnexions matérielles | Infrastructure, réseau, sécurité | §4.5.1, §4.5.3 | `D12` | [ ] |
| **Network architecture view** | Optionnelle | VPC/CIDR, sous-réseaux publics/privés, routage, flux d'intégration, connectivité hybride (Direct Connect/VPN/MACsec), DNS, CDN, pare-feu | Network architects, sécurité, infrastructure | §4.4.1, §4.5.1, §4.6.2 | `D11`, `D12`, `D13` | [ ] |
| **Security (controls) architecture view** | Optionnelle | IAM, Zero Trust, défense en profondeur, chiffrement/KMS/PQC, modèle de menaces (STRIDE + IA), conformité | Security architects, conformité, auditeurs, ARB | §4.6 | `D13`, registre `THR-xx` | [ ] |
| **Cost & FinOps view** | Optionnelle | Modèle TCO, moteurs de coûts (incluant IA), étiquetage, budgets, optimisation et Green IT | CFO, direction, FinOps, propriétaires produit | §4.7 | Tables §4.7 | [ ] |
| **Vues GenAI / Agentic AI** | Conditionnelle | Usage/routage des modèles, sources de connaissances de confiance, mémoire, état de workflow, accès aux outils (MCP/A2A), approbation humaine (HITL), évaluation et frontières d'audit | GenAI/Agentic architects, sécurité, risque, opérations, ARB | §3.2, §4.3.3, §4.4.2, §4.6.3, §5.8, §6.7, §7.5, §8.2 | `D04`, `D07`, `D10`, `D11`, `D13`, `D15` | [ ] |

---

## 1. Vue d'ensemble de la solution

### 1.1 Sommaire exécutif et vue d'ensemble

> **Consigne** : Appliquer la **règle des 5 minutes** pour les cadres dirigeants (décision recommandée, valeur client, risque majeur, prochaine étape et appui demandé lisibles en moins de cinq minutes). Décrire ensuite le flux applicatif de bout en bout, y compris les cas d'exception majeurs, en appui au diagramme `D02`.

#### Synthèse décisionnelle exécutive (lecture ≤ 5 minutes)

| Élément | Synthèse |
|---|---|
| **Problème d'affaires et coût du statu quo** | `[À compléter : irritant actuel, risque de ne rien faire sur les clients, les coûts ou la conformité]` |
| **Décision et approche recommandées** | `[À compléter : orientation architecturale retenue — horizon tactique immédiat et vision stratégique long terme]` |
| **Valeur client et résultats cibles** | `[À compléter : bénéfices mesurables clés, ex. délai, disponibilité, satisfaction, réduction de risque]` |
| **Investissement, TCO / ROI estimés** | `[À compléter : ordre de grandeur CapEx/OpEx, horizon de retour — renvoi §4.7]` |
| **Risque majeur et mesure d'atténuation** | `[À compléter : risque principal et garde-fou retenu — renvoi Annexe A.1]` |
| **Prochaine étape et décision demandée (*Ask*)** | `[À compléter : approbation attendue, échéance, budget ou levée de blocage demandée]` |

#### Récit de bout en bout de la solution

`[À compléter : décrire en langage clair comment les utilisateurs et canaux interagissent avec la solution, comment le cœur métier traite le flux nominal, comment les systèmes amont/aval interviennent, et comment les exceptions majeures — annulation, retour, rejet, escalade — sont gérées.]`

#### Diagramme de vue d'ensemble de la solution (`D02` — Contexte système)

```mermaid
flowchart LR
    subgraph EXT_IN["Canaux et acteurs"]
        U1["Utilisateurs finaux - Web et Mobile"]
        U2["Opérateurs internes et soutien"]
        U3["Partenaires externes"]
    end

    subgraph SOL["Solution cible - Nom du système"]
        EDGE["Point d'entrée - Canaux et API"]
        CORE["Traitement métier principal"]
        EXC["Gestion des exceptions et notifications"]
        DATA["Données opérationnelles et journaux"]
    end

    subgraph EXT_OUT["Systèmes amont et aval"]
        UP["Systèmes amont - Identité, référentiels, stock"]
        DOWN["Systèmes aval - Paiement, logistique, analytique"]
    end

    U1 --> EDGE
    U2 --> EDGE
    U3 --> EDGE
    EDGE --> CORE
    CORE --> DATA
    CORE --> EXC
    EXC --> U1
    UP --> CORE
    CORE --> DOWN
```

---

### 1.2 Objectif de la solution et résultats mesurables

> **Consigne** : Relier chaque objectif à une situation de référence (*baseline*) et à des résultats mesurables validés par les parties prenantes d'affaires (format compatible **OKRs** : *Focus, Alignment, Commitment, Tracking, Stretching*).

| ID | Objectif d'affaires / OKR | Indicateur clé (*Key Result*) | Référence (*Baseline*) | Cible mesurable | Échéance | Méthode de mesure | Validé par |
|---|---|---|---|---|---|---|---|
| `OBJ-01` | `[À compléter : ex. Automatiser le traitement des commandes]` | `[À compléter : ex. Délai moyen commande-expédition]` | `[À compléter : valeur actuelle]` | `[À compléter : ex. -30 %]` | `[À compléter : ex. +6 mois post-lancement]` | `[À compléter : source métrique]` | `[À compléter]` |
| `OBJ-02` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` |

#### Correspondance attributs de qualité cibles et principes d'architecture retenus

| Attribut d'architecture visé | Principes de conception retenus pour l'atteindre | Sections / ADRs liées |
|---|---|---|
| **Alignement affaires et évolutivité** | `[À compléter : faible couplage, DDD / bounded contexts, API-first, architecture extensible et réutilisable]` | `[§3.1, §4.2, ADR-xxx]` |
| **Scalabilité et performance** | `[À compléter : conception stateless, élasticité horizontale, mise en cache multicouche, stockage adapté au patron d'accès]` | `[§2.5, §4.2, §4.5]` |
| **Fiabilité et résilience** | `[À compléter : design for failure, élimination des SPOF, timeouts/idempotence/circuit breaker/bulkhead, DR testé]` | `[§2.5, §4.2.4, §6.6]` |
| **Sécurité et conformité** | `[À compléter : Zero Trust, défense en profondeur, moindre privilège, chiffrement, modélisation des menaces]` | `[§4.6]` |
| **Opérabilité et maîtrise des coûts** | `[À compléter : automatisation IaC/CI-CD, architecture immuable, observabilité dès la conception, FinOps]` | `[§4.7, §5, §6]` |

---

### 1.3 Portée de la solution et découpage MVP

> **Consigne** : Délimiter explicitement ce qui est **inclus** et **exclu** pour éviter les suppositions implicites et la dérive de portée (*scope creep*). Appliquer la priorisation **MoSCoW** (*Must, Should, Could, Won't*) et vérifier les sept fondations irréversibles dès la phase 1.

| Périmètre | Capacités / Livrables | Phase / MoSCoW | Justification |
|---|---|---|---|
| **Inclus (*In-Scope*)** | `[À compléter : ex. Prise de commande, paiement, vérification stock, expédition, annulation, retours]` | `[Phase 1 — Must]` | `[À compléter]` |
| **Inclus ultérieurement** | `[À compléter : capacités prévues en phases 2+]` | `[Phase 2 — Should / Could]` | `[À compléter]` |
| **Exclus (*Out-of-Scope*)** | `[À compléter : ex. Campagnes de fidélisation, sondages post-livraison]` | `[Won't]` | `[À compléter]` |

#### Liste de contrôle des 7 fondations non différables dès le MVP

- [ ] **Modèle d'identité et d'autorisation** (utilisateurs humains et identités non humaines/*workloads*).
- [ ] **Frontières et propriété des données** (systèmes faisant autorité, classification, rétention).
- [ ] **Frontières et contrôles de sécurité** (chiffrement, secrets, isolation réseau, journalisation d'audit).
- [ ] **Contrats d'intégration** (API versionnées, schémas d'événements, idempotence).
- [ ] **Observabilité de base** (journaux centralisés, métriques, traces corrélées).
- [ ] **Chemin de déploiement reproductible** (IaC, CI/CD, procédure de *rollback*).
- [ ] **Attentes de reprise** (cibles RTO/RPO et sauvegardes vérifiées).

> **`[PROFIL : GENAI / AGENTIC AI]` Portée négative explicite et enveloppe d'autonomie**
> **Consigne** : Définir avec autant de précision ce que la solution IA **ne fera pas** que ce qu'elle fera, ainsi que sa trajectoire d'autonomie graduelle (*shadow → assistive → actions automatisées à faible risque → actions à haut risque sous approbation*).

| Limite explicite | Définition pour cette solution | Mécanisme d'application hors prompt |
|---|---|---|
| **Actions strictement interdites** | `[À compléter : ex. Modification directe de BD, virement irréversible, changement IAM en production]` | `[À compléter : refus déterministe au Tool Gateway / Policy Engine]` |
| **Décisions exigeant approbation humaine (HITL)** | `[À compléter : ex. Remboursement > seuil X, exception réglementaire, communication externe]` | `[À compléter : moteur de workflow + file d'approbation]` |
| **Données interdites en mémoire ou en contexte** | `[À compléter : ex. Numéros de carte, secrets, PII non masquées]` | `[À compléter : filtres pré-contexte, masquage, politique mémoire]` |
| **Outils inaccessibles à l'exécution autonome** | `[À compléter : ex. Outils destructifs ou d'administration infrastructure]` | `[À compléter : allowlist d'outils et moindre privilège par agent]` |
| **Trajectoire d'autonomie graduelle** | `[À compléter : Phase 1 Assistif/Shadow -> Phase 2 Auto faible risque -> critères d'élargissement]` | `[À compléter : feature flags par tâche, risque et rôle]` |

---

### 1.4 Hypothèses et inconnues ouvertes

> **Consigne** : Séparer rigoureusement **ce qui est confirmé**, **ce qui est supposé** (avec un plan d'atténuation si l'hypothèse s'avère fausse) et **ce qui reste ouvert** (avec un plan et une date pour lever l'inconnue).

| ID | Catégorie | Énoncé | Statut | Impact si invalidé / non résolu | Plan d'atténuation ou de résolution | Propriétaire | Échéance |
|---|---|---|---|---|---|---|---|
| `ASM-01` | `[Technique ; Réseau ; Partenaire ; Données ; Affaires]` | `[À compléter : ex. Bande passante réseau minimale disponible pour le traitement temps réel]` | `[Confirmé ; Supposé ; Ouvert]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `ASM-02` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` |

---

### 1.5 Contraintes d'architecture

> **Consigne** : Couvrir les huit dimensions de contraintes (Coût, Qualité, Délai, Portée, Technologie, Risque, Ressources, Conformité) et relier chaque contrainte à la décision d'architecture ou au compromis qu'elle impose.

| ID | Catégorie | Description de la contrainte | Incidence sur la conception / Compromis | ADR liée |
|---|---|---|---|---|
| `CON-01` | **Conformité et réglementation** | `[À compléter : ex. PCI DSS 4.0.1, HIPAA, GDPR, EU AI Act, résidence des données ; lois locales applicables, ex. Loi 25]` | `[À compléter : chiffrement, localisation régionale, audits]` | `[ADR-xxx]` |
| `CON-02` | **Budget et coût** | `[À compléter : plafond CapEx/OpEx, cible coût unitaire ou coût par tâche IA]` | `[À compléter]` | `[ADR-xxx]` |
| `CON-03` | **Délai et jalons fixes** | `[À compléter : date réglementaire, saisonnière ou contractuelle impérative]` | `[À compléter]` | `[ADR-xxx]` |
| `CON-04` | **Technologie et patrimoine** | `[À compléter : standards cloud/langages imposés, limites d'intégration d'un système legacy]` | `[À compléter]` | `[ADR-xxx]` |
| `CON-05` | **Ressources, qualité, portée et tolérance au risque** | `[À compléter : effectifs/compétences disponibles, seuil de tolérance au risque d'affaires]` | `[À compléter]` | `[ADR-xxx]` |

---

### 1.6 Dépendances amont et aval

> **Consigne** : Recenser toutes les dépendances techniques, organisationnelles et fournisseurs afin de révéler les risques d'intégration et de calendrier avant la construction.

| ID | Système, équipe ou fournisseur | Direction | Type de couplage | Nature de la dépendance | Criticité | Plan de contingence | Propriétaire |
|---|---|---|---|---|---|---|---|
| `DEP-01` | `[À compléter : ex. Système de gestion des stocks]` | `[Amont ; Aval ; Bidirectionnelle]` | `[Locked ; Tightly coupled ; Loosely coupled]` | `[À compléter : ex. Disponibilité inventaire temps réel]` | `[Critique ; Élevée ; Moyenne]` | `[À compléter]` | `[À compléter]` |
| `DEP-02` | `[À compléter : ex. Passerelle de paiement / Transporteur]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` |

---

### 1.7 Décisions d'architecture clés et gabarits ADR

> **Consigne** : Créer un **Architecture Decision Record (ADR)** pour chaque décision affectant sensiblement la structure, les attributs de qualité, les dépendances, les interfaces, les coûts ou les pratiques de livraison.
> **Règle d'immuabilité** : Une fois acceptée, une ADR est préservée comme historique décisionnel. Si l'équipe change ultérieurement d'orientation, créer une **nouvelle ADR qui remplace (*supersedes*)** la précédente sans réécrire silencieusement la justification initiale.

#### Registre synthétique des ADRs

| ID | Titre de la décision | Statut | Date | Propriétaire | Vues / NFRs concernés | Remplace / Remplacée par | Lien dépôt ADR |
|---|---|---|---|---|---|---|---|
| `ADR-001` | `[À compléter : ex. Plateforme cloud-native vs hébergement dédié]` | `[Proposée ; Acceptée ; Remplacée ; Obsolète]` | `[AAAA-MM-JJ]` | `[À compléter]` | `[§4.5, NFR-001]` | `[—]` | `[URL]` |
| `ADR-002` | `[À compléter : ex. Approche API-first / Monolithe modulaire vs Microservices]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` | `[À compléter]` | `[—]` | `[URL]` |
| `ADR-003` | `[À compléter : ex. Stratégie DR / Persistance polyglotte / Choix GenAI]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[À compléter]` | `[À compléter]` | `[—]` | `[URL]` |

#### Gabarit ADR standard (à dupliquer par décision)

```markdown
### ADR-XXX : [Titre concis de la décision]

- **Statut** : [Proposée | Acceptée | Remplacée par ADR-YYY | Obsolète]
- **Date** : [AAAA-MM-JJ]
- **Propriétaire décisionnel** : [Nom, rôle]
- **Parties prenantes consultées** : [Noms / équipes]
- **Déclencheur de réexamen** : [Date ou condition, ex. dépassement de volume, changement réglementaire]
- **Liens de traçabilité** : Exigences `[REQ-xx, NFR-xxx]` · Risques `[RSK-xx]` · Preuves `[TST-xx, EVD-xx]`

#### Contexte et énoncé du problème
[À compléter : problème d'affaires/technique, contraintes applicables et faits vérifiés.]

#### Options envisagées
| Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
|---|---|---|---|
| **Option 1** : [Nom] | [À compléter] | [À compléter] | [À compléter] |
| **Option 2** : [Nom] | [À compléter] | [À compléter] | [À compléter] |
| **Option 3 (Statu quo)** | [À compléter] | [À compléter] | [À compléter] |

#### Décision retenue et justification
[À compléter : choix retenu, raisonnement factuel et compromis acceptés.]

#### Conditions qui feraient choisir une autre option
[À compléter : seuils ou événements qui conduiraient à retenir une alternative et ouvrir une ADR de remplacement.]

#### Conséquences et limites résiduelles
- **Positives** : [À compléter]
- **Négatives / Dette acceptée** : [À compléter]
- **Actions de suivi** : [À compléter avec propriétaire et échéance]
```

> **`[PROFIL : GENAI / AGENTIC AI]` Extension obligatoire pour une ADR agentique**
> **Consigne** : Ajouter le bloc suivant à toute ADR portant sur un composant GenAI ou Agentic AI et mettre l'ADR à jour (ou la remplacer) à chaque changement de modèle, politique, outil, source de données ou niveau d'autonomie.

| Champ spécifique ADR agentique | Décision consignée |
|---|---|
| **Justification du niveau d'IA** | `[À compléter : pourquoi une approche déterministe, GenAI simple ou AI Agent ne suffit pas — renvoi §3.2]` |
| **Type d'architecture agentique et modèle de déploiement** | `[À compléter : ex. Workflow-orchestrated + RAG-grounded sur Cloud-Native / Hybride / Souverain]` |
| **Niveau d'autonomie et actions permises vs interdites** | `[À compléter : lecture seule / réversible / approbation HITL / interdit]` |
| **Conditions d'arrêt (*stop conditions*) et d'approbation** | `[À compléter : nombre max d'étapes/outils, budget, seuil de confiance, escalade]` |
| **Outils autorisés, sources récupérables et gouvernance mémoire** | `[À compléter : liste TL-xx, sources approuvées, rétention/effacement mémoire]` |
| **Méthode d'évaluation continue et critères de rollback** | `[À compléter : jeux d'évaluation, métriques cibles, déclencheur de retour arrière]` |

---

## 2. Contexte d'affaires

> **Consigne** : Cette section présente une vue abstraite et structurée du besoin d'affaires. Ne pas recopier les spécifications fonctionnelles exhaustives ici : consigner les capacités, exigences clés, processus, parties prenantes et NFRs, puis lier le document d'exigences détaillées (documentation en couches).

### 2.1 Capacités d'affaires et analyse du statu quo

#### Capacités d'affaires ciblées

| ID | Capacité d'affaires | Domaine | Description et besoin client auquel elle répond | Bénéfice attendu | Priorité | Composants logiques (`CMP-xx`) |
|---|---|---|---|---|---|---|
| `CAP-01` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[Critique ; Élevée ; Moyenne]` | `[CMP-01]` |
| `CAP-02` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[CMP-02]` |

#### Cadrage décisionnel et coût du statu quo

> **Consigne** : Répondre brièvement aux questions structurantes des dirigeants avant d'entrer dans la conception technique (les détails financiers et les hypothèses vivent respectivement en §4.7 et §1.4).

- **Impact du statu quo (« ne rien faire »)** : `[À compléter : coûts croissants, risques opérationnels/conformité, perte de parts de marché ou dégradation client si rien n'est changé.]`
- **Contexte concurrentiel et réaction du marché** : `[À compléter : pression concurrentielle ou opportunité différenciatrice.]`
- **Synthèse TCO / ROI et moteurs d'adoption** : `[À compléter : synthèse économique et renvoi → Voir §4.7 et Annexe A.3.]`

> **`[PROFIL : MODERNISATION LEGACY]` Diagnostic du patrimoine existant (4 axes) et analyse coûts-bénéfices (CBA)**
> **Consigne** : Un système est qualifié de *legacy* par ses contraintes d'affaires et d'architecture (vitesse, intégration, risque, coût), jamais par son âge seul. Documenter les quatre axes avant de choisir une disposition (§4.2.5).

| Axe d'évaluation | Constats vérifiés sur le système existant | Sources de preuves (CMDB, code, incidents, runbooks) | Niveau de risque |
|---|---|---|---|
| **Technologie** | `[À compléter : obsolescence, fin de support fournisseur, rétrocompatibilité]` | `[À compléter]` | `[Critique ; Élevé ; Moyen]` |
| **Architecture** | `[À compléter : rigidité monolithique, lots nocturnes, scalabilité, disponibilité, sécurité, coût]` | `[À compléter]` | `[À compléter]` |
| **Code et dépendances** | `[À compléter : couplage fort, code partagé, pénurie de compétences/documentation]` | `[À compléter]` | `[À compléter]` |
| **Exploitation** | `[À compléter : mises en production, soutien, env. dev/test, ordonnanceurs, conformité/effacement]` | `[À compléter]` | `[À compléter]` |

- **Analyse coûts-bénéfices (CBA) et horizon ROI** : `[À compléter : comparaison modernisation vs maintien vs remplacement SaaS/COTS, en incluant la période de double exploitation et de synchronisation.]`

---

### 2.2 Exigences d'affaires clés et traçabilité

- **Référence vers les spécifications fonctionnelles détaillées** : `[À compléter : URL et version approuvée du BRS / SRS / backlog produit]`

| ID | Exigence d'affaires clé (synthèse) | Capacité (`CAP-xx`) | Priorité | Critère d'acceptation de haut niveau | NFR / ADR liés | Composants (`CMP-xx`) | Preuve de validation (`TST-xx`) |
|---|---|---|---|---|---|---|---|
| `REQ-01` | `[À compléter]` | `[CAP-01]` | `[Must]` | `[À compléter]` | `[NFR-001, ADR-001]` | `[CMP-01]` | `[TST-01]` |
| `REQ-02` | `[À compléter]` | `[CAP-02]` | `[Must]` | `[À compléter]` | `[NFR-002, ADR-002]` | `[CMP-02]` | `[TST-02]` |

---

### 2.3 Processus d'affaires clés

> **Consigne** : Cette section correspond à la **vue Scénarios / Cas d'usage** (+1 de Kruchten) qui illustre les flux métier de bout en bout (flux nominaux et gestion d'exceptions). Le comportement technique d'exécution (*concurrency, queues, workers*) est décrit séparément dans la vue Processus (§4.2.4). Intégrer ici les constats validés auprès des utilisateurs (ateliers *Design Thinking* : toute synthèse générée par IA demeure une hypothèse tant qu'elle n'est pas confirmée par les utilisateurs).

- **Processus clés couverts** : `[À compléter : lister les processus nominaux et les flux d'exception critiques, ex. commande, paiement, annulation, retour, escalade.]`
- **Synthèse de découverte utilisateur** : `[À compléter : besoins observés, points de friction et freins à l'adoption validés auprès des utilisateurs.]`

#### Diagramme de processus d'affaires (`D03` — Vue Scénarios)

```mermaid
flowchart LR
    subgraph ACT_CLIENT["Client ou demandeur"]
        P1["Initier la demande"]
        P6["Recevoir confirmation ou notification"]
    end

    subgraph ACT_METIER["Système métier principal"]
        P2["Valider règles et disponibilité"]
        P3{"Conditions satisfaites ?"}
        P4["Exécuter le traitement et la facturation"]
        P5["Déclencher exécution ou livraison"]
    end

    subgraph ACT_EXC["Gestion des exceptions et soutien"]
        E1["Traiter exception, annulation ou retour"]
        E2["Revue humaine si seuil ou litige"]
    end

    P1 --> P2
    P2 --> P3
    P3 -->|Oui| P4
    P4 --> P5
    P5 --> P6
    P3 -->|Non| E1
    E1 --> E2
    E2 --> P6
```

---

### 2.4 Parties prenantes et gouvernance

> **Consigne** : Identifier toutes les parties prenantes internes et externes, leurs préoccupations dominantes et les architectes spécialistes (SSA) mobilisés pour valider leurs domaines respectifs.

| Partie prenante / Rôle | Interne / Externe | Préoccupations et critères de succès | Vues du SAD pertinentes | Implication (RACI / Approbation) |
|---|---|---|---|---|
| **Haute direction (CEO, CFO, CIO, CTO, LoB)** | Interne | Croissance/impact client (CEO), TCO/ROI (CFO), intégration/risque ops (CIO), capacité/délai (CTO) | Vue Affaires, FinOps | `[Consulté / Approbateur]` |
| **Commanditaire et propriétaire de produit** | Interne | Valeur métier, portée, priorités, jalons, adoption | Affaires, Scénarios, Conceptuelle | `[Approbateur]` |
| **Analystes d'affaires et gestionnaires de projet** | Interne | Alignement exigences, dépendances, estimations, calendrier | Affaires, Livraison | `[Contributeur]` |
| **Utilisateurs finaux / Clients** | Interne / Externe | Utilisabilité, accessibilité, latence, fiabilité, transparence | Information, Scénarios | `[Consulté / UAT]` |
| **Équipes d'ingénierie et développeurs** | Interne | Clarté des contrats, patrons, modularité, testabilité | Logique, Processus, Implantation, Données | `[Responsable / Exécutant]` |
| **Architectes spécialistes (SSA)** *(Application, Cloud, Infra, Network, Data, ML/GenAI, Security, DevOps, Industry, FDE)* | Interne | Conformité aux standards de chaque spécialité et faisabilité prouvée | Vues techniques associées | `[Relecteur / Valideur]` |
| **Sécurité, conformité et juridique** | Interne | Contrôles IAM/données, modèle de menaces, conformité réglementaire, audit | Sécurité, Données, Intégration | `[Approbateur]` |
| **Opérations et SRE** | Interne | Préparation opérationnelle, observabilité, SLA/SLO, DR/BCP, *runbooks* | Déploiement, Opérationnelle | `[Approbateur]` |
| **Comité d'architecture (ARB) / Enterprise Architect** | Interne | Alignement standards d'entreprise, réutilisabilité, cohérence portefeuille | Toutes les vues, ADRs | `[Approbateur]` |
| **Fournisseurs, partenaires, auditeurs, régulateurs** | Externe | Contrats d'intégration, SLA fournisseurs, preuves d'audit, conformité | Intégration, Sécurité, Annexes | `[Consulté / Informé]` |

> **`[PROFIL : GENAI / AGENTIC AI]` Cadre de responsabilisation à 4 propriétaires (obligatoire avant déploiement)**

| Propriétaire imputable | Nom et titre | Responsabilités clés |
|---|---|---|
| **Business Owner** | `[À compléter]` | Objectif d'affaires, niveau de risque acceptable, métriques équilibrées (valeur/qualité/risque), imputabilité humaine finale |
| **Technical Owner** | `[À compléter]` | Architecture, *control plane*, *runtime*, modèles, outils, pipelines d'évaluation et maintenabilité |
| **Risk & Compliance Owner** | `[À compléter]` | Politiques, gouvernance des données/mémoire, revue de sécurité, auditabilité, acceptation du risque résiduel |
| **Operations Owner** | `[À compléter]` | Surveillance comportementale et technique en production, gestion d'incidents, *rollback* et retrait d'agents/modèles |

- **Rôles humains en exploitation (HITL)** : Réviseur : `[À compléter]` · Gestionnaire d'exceptions : `[À compléter]` · Décideur final : `[À compléter]`.

---

### 2.5 Exigences non fonctionnelles

> **Consigne** : Les NFRs sont fréquemment sous-estimées alors qu'elles dictent l'architecture. Chaque cible doit être mesurable, rattachée à une condition de charge, à une méthode de vérification (`TST-xx`) et à une mesure en exploitation (`MET-xx`). Distinguer explicitement **HA**, **résilience**, **tolérance aux pannes**, **DR** et **BCP**.

#### A. Les 5 catégories fondamentales de NFRs

| ID | Catégorie | Attribut mesuré | Cible mesurable | Condition de charge / Contexte | Méthode de vérification (`TST-xx`) | SLI / Mesure (`MET-xx`) |
|---|---|---|---|---|---|---|
| `NFR-001` | **Scalabilité** | Débit / Élasticité | `[À compléter : ex. Passer de 1 000 à 10 000 req/s en pic saisonnier]` | `[À compléter : charge nominale vs pic]` | `[TST-01 : Test de charge / Spike]` | `[MET-01]` |
| `NFR-002` | **Disponibilité et fiabilité** | Disponibilité (SLO/SLA) et *Error Budget* | `[À compléter : ex. 99,9 % ≈ 43,2–43,8 min d'arrêt/30 j ; 99,99 % ≈ 4,3 min/30 j]` | `[À compléter : fenêtre 30 jours, mode dégradé admissible]` | `[TST-02 : Fault injection / Game day]` | `[MET-02]` |
| `NFR-003` | **Disponibilité et fiabilité** | **RTO** et **RPO** (issu de la BIA) | `[À compléter : ex. RTO ≤ 30 min, RPO ≤ 5 min pour niveau critique 1]` | `[À compléter : panne AZ vs sinistre régional]` | `[TST-03 : Exercice DR / Restauration]` | `[MET-03]` |
| `NFR-004` | **Performance** | Latence (p50, p95, p99) et débit | `[À compléter : ex. Catalogue < 3 s à p95 en pointe ; checkout < 2 s]` | `[À compléter : pic de charge, budget de latence par étape]` | `[TST-04 : Load / Endurance]` | `[MET-04]` |
| `NFR-005` | **Portabilité et interopérabilité** | Plateformes, localisation et réversibilité | `[À compléter : ex. Web + iOS/Android actuels, API ouvertes, effort de migration cloud acceptable]` | `[À compléter : langues, devises, fuseaux horaires]` | `[TST-05 : Tests multi-plateformes / contrats]` | `[MET-05]` |
| `NFR-006` | **Capacité** | Charge maximale et croissance | `[À compléter : ex. X utilisateurs simultanés, Y req/s, croissance Z %/an, réserve N+1/N+2]` | `[À compléter : incluant charge de bascule et quotas soft/hard]` | `[TST-06 : Stress / Volume]` | `[MET-06]` |

#### B. Extensions NFRs transversales (Sécurité, Opérabilité, Coûts et Green IT)

| ID | Catégorie | Attribut mesuré | Cible mesurable | Condition / Norme de référence | Vérification (`TST-xx`) | Mesure (`MET-xx`) |
|---|---|---|---|---|---|---|
| `NFR-007` | **Sécurité et conformité** | Protection, chiffrement et conformité | `[À compléter : ex. Zero Trust, TLS 1.3, AES-256/KMS, audit infalsifiable]` | `[À compléter : PCI DSS 4.0.1, HIPAA, GDPR, EU AI Act, ISO 27001, SOC ; lois locales applicables, ex. Loi 25]` | `[TST-07 : AST / Pentest / Audit]` | `[MET-07]` |
| `NFR-008` | **Opérabilité et maintenabilité** | Soutien, reprise et utilisabilité | `[À compléter : ex. Sev1 ≤ 15 min 24/7, MTTR ≤ X min, rétention télémétrie 90–180 j, accessibilité]` | `[À compléter : ex. critères d'accessibilité applicables, ex. WCAG 2.1 AA]` | `[TST-08 : Revue readiness / A-B]` | `[MET-08]` |
| `NFR-009` | **Coûts, FinOps et Green IT** | Coût unitaire, budget et durabilité | `[À compléter : ex. Enveloppe OpEx mensuelle, coût/transaction ≤ X $, arrêt hors heures ouvrables]` | `[À compléter : alertes 50 % / 80 %, objectifs efficience énergétique]` | `[TST-09 : Revue FinOps / TCO]` | `[MET-09]` |

> **`[PROFIL : GENAI / AGENTIC AI]` C. Exigences non fonctionnelles spécifiques GenAI et Agentic AI**

| ID | Catégorie agentique | Attribut mesuré | Cible mesurable | Contrôle architectural associé | Vérification (`TST-xx`) | Mesure (`MET-xx`) |
|---|---|---|---|---|---|---|
| `NFR-AI-01` | **Fiabilité et résilience** | Succès tâche bout en bout, idempotence, reprise | `[À compléter : taux succès tâche ≥ X %, taux d'action dupliquée = 0 %]` | État durable hors modèle, *checkpoints* avant/après, clés d'idempotence, *fallback* sans fabrication | `[TST-AI-01]` | `[MET-AI-01]` |
| `NFR-AI-02` | **Sécurité et confidentialité** | Défense *prompt injection*, isolation locataires, PII | `[À compléter : 0 fuite inter-locataires, 0 PII brute dans embeddings non protégés]` | Séparation instructions/preuves, filtres ACL pré-contexte, masquage, OWASP LLM 2025 / Agentic 2026 | `[TST-AI-02]` | `[MET-AI-02]` |
| `NFR-AI-03` | **Performance et latence** | *Latency budget* (récupération, prompt, inférence, streaming, post-traitement), **TTFT**, p95/p99 | `[À compléter : TTFT ≤ X s, réponse interactive p95 ≤ Y s, tâche complète ≤ Z s, max N étapes/tours]` | *Model routing*, mise en cache permissionnée, parallélisation sûre, *streaming*, bascule asynchrone | `[TST-AI-03]` | `[MET-AI-03]` |
| `NFR-AI-04` | **Coût et économie de jetons** | Coût par tâche complétée et plafonds anti-*denial-of-wallet* | `[À compléter : coût/tâche ≤ X $, plafond jetons/appels d'outils par workflow]` | Budgets de jetons/boucles, compaction de contexte, déchargement déterministe, *stop controls* | `[TST-AI-04]` | `[MET-AI-04]` |
| `NFR-AI-05` | **Conformité et auditabilité** | Rejouabilité de décision et ancrage factuel | `[À compléter : 100 % des tâches critiques avec preuves sources, versions et approbateur]` | Registre d'audit applicatif distinct, citations obligatoires, résumé de justification métier | `[TST-AI-05]` | `[MET-AI-05]` |
| `NFR-AI-06` | **Maintenabilité et changement** | Reproductibilité des versions et non-régression | `[À compléter : 100 % des prompts/politiques/index versionnés avec Release Manifest]` | Suites d'évaluation de régression avant promotion, *rollback* granulaire | `[TST-AI-06]` | `[MET-AI-06]` |

---

## 3. Vue conceptuelle de la solution

> **Consigne** : Présenter la vue d'ensemble abstraite combinant aspects d'affaires et techniques (vue Logique de haut niveau) afin de soutenir les analyses de compromis avant d'entrer dans les vues spécialisées (§4).

### 3.1 Architecture conceptuelle globale

#### Diagramme d'architecture conceptuelle (`D04` — Base + Couche Agentic AI optionnelle)

```mermaid
flowchart TB
    subgraph CH["Canaux utilisateurs et partenaires"]
        C1["Application Web"]
        C2["Application Mobile"]
        C3["Portail interne ou point de vente"]
    end

    GW["Passerelle API et contrôle d'accès"]

    subgraph AI["Couche Agentic AI - Optionnelle selon profil"]
        subgraph CP["Control Plane - Gouvernance et politiques"]
            POL["Politiques et garde-fous déterministes"]
            HITL["Porte d'approbation humaine - HITL"]
            EVAL["Évaluation, traces et journal d'audit"]
        end
        subgraph EP["Execution Plane - Runtime agentique"]
            ORCH["Agent orchestrateur"]
            AGT["Agents spécialisés par domaine"]
            MEM["Mémoire, état de workflow et contexte RAG"]
            TGW["Passerelle d'outils - API, MCP et A2A"]
        end
    end

    subgraph CORE["Services métier déterministes par domaine"]
        S1["Service Domaine A - ex. Comptes"]
        S2["Service Domaine B - ex. Commandes"]
        S3["Service Domaine C - ex. Stock ou Expédition"]
    end

    subgraph DATA["Systèmes faisant autorité - Systems of Record"]
        DB1["Base Domaine A"]
        DB2["Base Domaine B"]
        DB3["Base Domaine C"]
    end

    C1 --> GW
    C2 --> GW
    C3 --> GW
    GW --> S1
    GW --> ORCH
    ORCH --> POL
    ORCH --> MEM
    ORCH --> AGT
    AGT --> TGW
    TGW --> HITL
    HITL --> S1
    HITL --> S2
    TGW --> S3
    POL -.-> EVAL
    TGW -.-> EVAL
    S1 --> DB1
    S2 --> DB2
    S3 --> DB3
```

#### Domaines logiques, frontières et zones de stabilité

> **Consigne** : Distinguer explicitement le **socle stable** (principes, contrats, frontières de sécurité et de données) des **décisions réversibles** pouvant évoluer sur preuves. Évaluer la maturité *future-ready* (extensibilité, réutilisabilité, interopérabilité, portabilité).

| ID | Couche / Domaine logique (*Bounded Context*) | Responsabilité métier | Système faisant autorité détenu | Style / Patron principal | Statut | Alignement standards d'entreprise |
|---|---|---|---|---|---|---|
| `CMP-01` | `[À compléter : ex. Expérience / Canaux]` | `[À compléter]` | `[Aucun — stateless]` | `[BFF / SPA / Mobile]` | `[Réversible]` | `[À compléter]` |
| `CMP-02` | `[À compléter : ex. Identité et accès]` | `[À compléter]` | `[Annuaire / IdP]` | `[Zero Trust / OIDC]` | `[Socle stable]` | `[À compléter]` |
| `CMP-03` | `[À compléter : ex. Cœur transactionnel]` | `[À compléter]` | `[BD Domaine]` | `[Monolithe modulaire ; Microservices ; Clean Arch]` | `[Socle stable]` | `[À compléter]` |
| `CMP-04` | `[À compléter : ex. Intégration / Événements]` | `[À compléter]` | `[Bus / Contrats]` | `[API-first / EDA]` | `[Socle stable]` | `[À compléter]` |

- **Arbitrage Monolithe modulaire vs Microservices** : `[À compléter : justifier le degré de distribution retenu selon la taille de l'équipe, la stabilité du domaine, les transactions couplées et la maturité opérationnelle — renvoi ADR-xxx.]`
- **Critères *future-ready*** : Extensibilité (`[versionnage API, événements, plug-ins]`) · Réutilisabilité (`[services/gabarits partagés]`) · Interopérabilité (`[contrats et standards ouverts]`) · Portabilité (`[conteneurs, IaC, abstractions]`).

---

### 3.2 Extension conceptuelle pour la couche Agentic AI

> **`[PROFIL : GENAI / AGENTIC AI]`**
> **Consigne** : La couche Agentic AI **complète** les services métier existants sans les remplacer ni contourner leur propriété des données ou leurs contrôles de sécurité. Séparer explicitement le **flux applicatif déterministe** (règles impératives, calculs, autorisations, mutations d'état) du **comportement probabiliste** du modèle (interprétation, synthèse, planification — approche **neuro-symbolique**).

#### 3.2.1 Qualification du niveau minimal d'IA requis et 8 questions préalables

- **Niveau retenu sur l'échelle décisionnelle** : `[À compléter : Automatisation déterministe | Appel modèle direct / GenAI | Assistant RAG | Agent unique avec outils | Workflow séquentiel | Planificateur-Exécuteur-Évaluateur | Coordination multi-agents]` — *Ne pas activer l'Agentic AI si la surveillance, la gouvernance d'outils, la qualité des données ou les flux d'approbation font défaut.*
- **Vérification des 8 questions préalables** :
  1. Résultat d'affaires visé : `[À compléter]`
  2. Décisions permises à l'agent : `[À compléter]`
  3. Outils invocables : `[À compléter]`
  4. Actions modifiant l'état métier : `[À compléter]`
  5. Données accessibles : `[À compléter]`
  6. Preuves requises à l'appui : `[À compléter]`
  7. Approbations humaines exigées : `[À compléter]`
  8. Comportement en cas d'incertitude ou de panne d'outil : `[À compléter : arrêt sûr / dégradation / escalade, jamais de fabrication]`

#### 3.2.2 Sélection du type d'architecture agentique (selon 6 facteurs)

| Facteur de sélection | Évaluation du projet | Type(s) d'architecture agentique retenu(s) |
|---|---|---|
| **Risque d'affaires** | `[Faible ; Modéré ; Élevé / Réglementé]` | `[À compléter parmi : Assistive copilot ; Tool-using single-agent ; RAG-grounded ; Workflow-orchestrated ; Planner-executor ; Reflective/critic-based ; Multi-agent (supervisor/hierarchical/peer) ; Event-driven autonomous ops ; HITL regulated]` |
| **Variabilité du workflow** | `[Fixe ; Semi-structuré ; Dynamique]` | `[À compléter : justification]` |
| **Besoin de connaissances d'entreprise** | `[Faible ; Élevé / Multi-sources]` | `[À compléter]` |
| **Impact des outils sur les systèmes** | `[Lecture seule ; Écriture réversible ; Irréversible]` | `[À compléter]` |
| **Travail inter-domaines et exigence d'audit** | `[Domaine unique ; Multi-domaines ; Audit standard ; Historique rejouable]` | `[À compléter]` |
| **Maturité opérationnelle de l'organisation** | `[Initiale ; Intermédiaire ; Avancée]` | `[À compléter]` |

#### 3.2.3 Architecture de référence : 5 couches GenAI, Agent Harness et Control/Execution Plane

| Couche / Bloc de construction | Composants déployés (incl. 5 services de plateforme réutilisables) | Flux déterministe vs probabiliste | Propriétaire | Détection de panne |
|---|---|---|---|---|
| **Couche Expérience (Application)** | `[Portail, clavardage, écran de révision HITL affichant preuves et résumé de justification métier]` | Déterministe | `[À compléter]` | `[À compléter]` |
| **Control Plane et Gouvernance** | `[AI Gateway / Agent Harness, Prompt & Policy Registry, moteur de workflow, approbations HITL, registre d'audit applicatif distinct]` | Déterministe (règles hors prompt) | `[À compléter]` | `[À compléter]` |
| **Execution Plane (Intelligence & Runtime)** | `[Model Gateway, routeur, Planner / Executor / Critic, agents spécialisés, watchdog déterministe]` | Probabiliste borné + vérifications déterministes | `[À compléter]` | `[À compléter]` |
| **Contexte, Connaissances et Mémoire** | `[Sources approuvées, pipeline RAG, Memory Service — court terme, long terme, épisodique, état de tâche]` | Déterministe (ACL/rétention) | `[À compléter]` | `[À compléter]` |
| **Outils et Intégration** | `[Tool Gateway, API Gateway, serveurs MCP, connexions A2A, bus d'événements]` | Déterministe | `[À compléter]` | `[À compléter]` |
| **Infrastructure, Calcul et Exploitation** | `[Endpoints modèles gérés/auto-hébergés, Evaluation & Observability Services, budgets]` | Déterministe | `[À compléter]` | `[À compléter]` |

#### 3.2.4 Matrice des frontières d'autonomie et des 5 compromis agentiques

| Action / Cas d'usage | Classification d'impact | Palier d'autonomie | Politique / Garde-fou requis | Approbation HITL | Journal d'audit |
|---|---|---|---|---|---|
| `[À compléter : ex. Consultation dossier / recherche RAG]` | `Lecture seule` | `[Recommander ; Automatique]` | `[Filtres ACL pré-contexte]` | `Non` | `Oui` |
| `[À compléter : ex. Création brouillon / billet]` | `Réversible` | `[Préparer ; Auto avec alerte]` | `[Validation schéma + idempotence]` | `[Optionnelle]` | `Oui` |
| `[À compléter : ex. Remboursement > seuil / modif prod]` | `Modifiant l'état / Irréversible` | `[Soumettre à approbation]` | `[Policy Engine + plafond]` | `Obligatoire (preuve + motif)` | `Oui (état avant/après)` |
| `[À compléter : ex. Suppression compte / accès direct BD]` | `Prohibée` | `[Jamais faire — Bloqué]` | `[Refus dur au Tool Gateway]` | `S. O.` | `Oui (alerte sécurité)` |

- **Arbitrage explicite des 5 compromis agentiques** :
  1. *Autonomie vs Contrôle* : `[À compléter]`
  2. *Flexibilité vs Prévisibilité* : `[À compléter]`
  3. *Coût de raisonnement vs Latence* : `[À compléter]`
  4. *Persistance de la mémoire vs Vie privée et conformité* : `[À compléter]`
  5. *Coordination centralisée vs Décentralisée* : `[À compléter : en entreprise, privilégier superviseur ou hybride et interdire le moyennage silencieux de désaccords en milieu réglementé.]`

> **`[PROFIL : MODERNISATION LEGACY]` `[PROFIL : GENAI / AGENTIC AI]` Architecture cible hybride en 3 couches**
> **Consigne** : Pour une modernisation intégrant l'IA agentique, séparer strictement : (1) la **couche Agentic AI** (triage, analyse, copilote — zéro accès direct au système patrimonial), (2) la **couche de services déterministes** (calculs, règles métier, adaptateurs idempotents, workflow d'approbation et réconciliation) et (3) la **couche de données** (base transactionnelle moderne pour les nouveaux workflows tout en préservant le système patrimonial faisant autorité financière tant que la bascule n'est pas validée).

---

## 4. Architecture de la solution

> **Consigne** : Cette section rassemble les vues techniques détaillées destinées aux équipes de développement, UX, données, intégration, infrastructure, DevOps, sécurité et FinOps. Les sous-sections **4.1 à 4.6** forment l'ossature technique standard ; la sous-section **4.7** complète l'ensemble sur le volet économique et FinOps.

### 4.1 Architecture d'information

> **Consigne** : Décrire comment les utilisateurs trouvent, comprennent et parcourent l'information (navigation, taxonomie, étiquettes, relations de contenu, recherche). Conserver les maquettes UX détaillées (*wireframes*) dans l'outil de design lié.

#### Diagramme d'architecture d'information et de navigation (`D05`)

```mermaid
flowchart TD
    HOME["Page d'accueil ou tableau de bord"]
    SEARCH["Recherche et filtres par taxonomie"]
    CAT["Catalogue ou domaines de contenu"]
    DET["Fiche détaillée et actions contextuelles"]
    ACC["Compte utilisateur, préférences et historique"]
    HELP["Aide, politiques et soutien"]

    HOME --> SEARCH
    HOME --> CAT
    HOME --> ACC
    HOME --> HELP
    SEARCH --> DET
    CAT --> DET
    DET --> ACC
```

#### Structure de navigation, utilisabilité et accessibilité

| Nœud / Section d'information | Public cible | Taxonomie et étiquettes | Comportement de recherche et relations | Maquettes / Wireframes liés |
|---|---|---|---|---|
| `[À compléter : ex. Catalogue / Espace dossier]` | `[À compléter]` | `[À compléter]` | `[À compléter : facettes, tri, filtres]` | `[URL Figma / Design System]` |
| `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[URL]` |

- **Utilisabilité, accessibilité et localisation** : lecteurs d'écran, navigation clavier, contraste, saisie vocale/alternatives, interfaces légères bas débit (chargement progressif texte avant médias), langues, devises, fuseaux horaires, conformité régionale (`[À compléter : ex. cibles d'accessibilité retenues, ex. WCAG 2.1 AA, et protocole de tests d'utilisabilité / tests A/B]`).

---

### 4.2 Architecture applicative, implantation et vue processus

#### 4.2.1 Blocs applicatifs et choix technologiques (`D06`)

> **Consigne** : Décrire les composants applicatifs et justifier le choix de chaque magasin de données selon son **patron d'accès** et sa **source de vérité** plutôt que d'affecter tous les types de données à une base unique. Maintenir le chemin synchrone rapide en déportant les enrichissements IA lourds sur un chemin asynchrone.

```mermaid
flowchart TB
    USR["Clients Web et Mobile - TLS 1.3"]
    DNS["DNS et routage intelligent"]
    CDN["CDN et périphérie - Contenu statique"]
    WAF["WAF, protection DDoS et répartiteur de charge"]

    subgraph VPC["Réseau privé virtuel - VPC"]
        APP["Services applicatifs sans état"]
        CACHE["Cache distribué - Sessions et données chaudes"]
        SEARCH["Moteur de recherche et découverte"]
        OLTP["Base transactionnelle ACID - Source de vérité"]
        NOSQL["Base NoSQL clé-valeur ou document"]
        ASYNC["Files et traitement asynchrone - Enrichissement IA"]
    end

    OBJ["Stockage objet - Médias et archives journaux"]
    OBS["Plateforme d'observabilité - Journaux, métriques, traces"]

    USR --> DNS
    DNS --> CDN
    DNS --> WAF
    CDN --> OBJ
    WAF --> APP
    APP --> CACHE
    APP --> SEARCH
    APP --> OLTP
    APP --> NOSQL
    APP --> ASYNC
    APP -.-> OBS
    ASYNC -.-> OBS
    ASYNC --> OBJ
```

| ID | Composant applicatif | Rôle et responsabilité | Technologie / Modèle de calcul | Patron d'accès et source de vérité | Config / Secrets externes | ADR liée |
|---|---|---|---|---|---|---|
| `CMP-01` | `[À compléter : ex. Service de commande]` | `[À compléter]` | `[Conteneurs ; Serverless ; PaaS]` | `[ACID relationnel — autoritaire]` | `[Secrets Manager / SSM / ConfigMaps]` | `[ADR-xxx]` |
| `CMP-02` | `[À compléter : ex. Service de recherche / cache]` | `[À compléter]` | `[OpenSearch / Valkey / Redis OSS / Memcached]` | `[Lecture intensive / dérivé]` | `[Variables externes — Twelve-Factor]` | `[ADR-xxx]` |

- **Considérations applicatives mobiles** *(si canal mobile actif)* : `[À compléter sur 9 axes : temps de chargement/lazy loading, CPU/mémoire, UI réactive asynchrone, efficacité réseau/hors ligne, batterie GPS/Bluetooth, compatibilité multiplateforme iOS/Android, UX, synchronisation locale/distante, tests QA automatisés.]`

#### 4.2.2 Sélection des patrons d'architecture

> **Consigne** : Consigner les patrons applicatifs, cloud-native et (le cas échéant) agentiques retenus, en évitant toute sur-ingénierie. Vérifier systématiquement la conception contre les listes anti-patrons (`→ Voir §8.4`).

| Famille de patrons | Patron retenu | Justification par exigence / NFR | Paramètres clés et limites assumées |
|---|---|---|---|
| **Structure applicative** | `[n-tiers ; MVC ; Clean Architecture ; Multi-tenant SaaS ; Microservices ; Serverless ; BFF]` | `[À compléter]` | `[Ex. Multi-tenant : isolation BD / table / ligne + RLS ; Serverless : mitigations cold start / SnapStart, durée/mémoire]` |
| **Mise en cache** | `[Cache distribution ; Rename distribution ; Cache/Rewrite proxy ; Lazy cache-aside ; Write-through]` | `[À compléter]` | `[Couches actives (client, DNS, CDN, app, BD, sémantique), moteur (Memcached / Redis OSS / Valkey), TTL, invalidation, hit ratio]` |
| **Résilience, flux et réactivité** | `[Circuit Breaker ; Bulkhead ; Stateless ; Reactive / Actor ; Cells ; Saga ; Fan-out/Fan-in ; Queuing chain ; Pipes-and-filters]` | `[À compléter]` | `[Ex. Seuils circuit breaker, bassins Bulkhead, règle sur résultats partiels en Fan-in, compensation Saga, découplage par files/filtres]` |
| **Compatibilité temporaire** *(si applicable)* | `[Floating IP ; Rewrite proxy ; Anti-Corruption Layer]` | `[Strictement réservé à la transition legacy]` | `[Plan et date cible de retrait obligatoires]` |

> **`[PROFIL : GENAI / AGENTIC AI]` Sélection des modèles et des patrons d'applications agentiques**

| Volet IA | Choix retenu | Détails d'architecture et garde-fous |
|---|---|---|
| **Famille et routage de modèles** | `[LLM ; FM multimodal — Transformer / Seq2Seq / Diffusion / VAE / GAN ; routage multi-modèles]` | `[Fenêtre de contexte, modalités, hyperparamètres si fine-tuning, repli et placement régional]` |
| **Patron mono-agent / workflow** | `[Tool-using ; ReAct ; RAG-grounded ; Sequential ; Routing ; Parallel review ; Evaluator-optimizer ; Dynamic task ledger ; Planner-executor-evaluator]` | `[En ReAct, journaliser le résumé décisionnel et les preuves — ne jamais exposer la chain-of-thought interne comme piste d'audit]` |
| **Patron multi-agents** *(si applicable)* | `[Supervisor-worker ; Agent handoff ; Agent council ; Hierarchical ; Swarm]` | `[Rôles par capacité d'affaires, contrat de transfert, max turns, résolution explicite des conflits]` |
| **Contrôles de performance et fiabilité IA** | `[Latency budget 10 étapes, streaming, checkpointing avant/après, état durable hors modèle]` | `[Définir succès partiel et fallback sans fabrication ; plafonds d'étapes, de boucles et de jetons]` |

#### 4.2.3 Vue d'implantation et de développement (*Implementation / Development view*)

> **Consigne** : Décrire l'organisation du code pour permettre aux équipes de diviser le travail. Les diagrammes de classes détaillés et algorithmes restent dans les dépôts d'ingénierie liés.

| Module / Service | Dépôt Git | Paquets / Bibliothèques partagées | Équipe propriétaire | Contrats d'interface exposés | Lien conception détaillée |
|---|---|---|---|---|---|
| `[À compléter]` | `[URL]` | `[À compléter]` | `[À compléter]` | `[OpenAPI / AsyncAPI / Protobuf]` | `[URL]` |

#### 4.2.4 Vue Processus (`D07` — Kruchten 4+1 : exécution, concurrence et synchronisation)

> **Consigne** : Cette vue décrit le comportement *runtime* (concurrence, files, *workers*, synchronisation, *backpressure*, idempotence). Les processus métier figurent en §2.3.

```mermaid
sequenceDiagram
    autonumber
    participant Client as Client ou canal
    participant API as Passerelle API
    participant Queue as File de messages
    participant Worker as Worker concurrent
    participant Policy as Moteur de politiques et HITL
    participant Store as Système faisant autorité
    participant Audit as Journal d'audit

    Client->>API: Soumettre requête avec clé d'idempotence
    API->>Queue: Publier commande ou événement
    API-->>Client: Accusé de réception asynchrone (202 Accepted)
    Queue->>Worker: Consommer message avec contrôle de backpressure
    opt Étape initiée par un agent IA
        Worker->>Policy: Valider politiques, seuils et besoin HITL
        Policy-->>Worker: Décision autorisée ou approbation humaine
    end
    Worker->>Store: Exécuter transaction déterministe et checkpoint
    Store-->>Worker: Confirmation d'état persisté
    Worker->>Audit: Consigner trace corrélée et preuve d'exécution
```

| Flux d'exécution critique | Modèle de concurrence / parallélisme | Mode de communication | Gestion d'état / session | Résilience (*timeouts, retries, backpressure, idempotence*) |
|---|---|---|---|---|
| `[À compléter]` | `[Workers auto-scalés / Job Observer / Queuing chain / Pipes-and-filters / Fan-out]` | `[Synchrone REST ; Asynchrone Queue/EDA]` | `[Stateless + magasin externe / Checkpoint Store]` | `[Timeout X s, retries bornés backoff+jitter, DLQ, clé idempotence, circuit breaker]` |

#### 4.2.5 États actuel, transitoire et cible (`D08`)

> **`[PROFIL : MIGRATION CLOUD]` `[PROFIL : MODERNISATION LEGACY]`**
> **Consigne** : Relier l'architecture existante à la disposition retenue et à l'architecture cible. Définir les frontières de coexistence, le système faisant autorité durant la transition, ainsi que **les outils et l'allocation des ressources** nécessaires pour exploiter le nouveau système.

```mermaid
flowchart LR
    subgraph ASIS["État actuel - Système patrimonial"]
        LEG["Application legacy et base existante"]
    end

    subgraph TRANS["État transitoire - Coexistence gouvernée"]
        ROUT["Couche de routage, API Wrapper ou Proxy"]
        SYNC["Synchronisation CDC ou file de messages"]
        AUTH["Système faisant autorité désigné par donnée"]
    end

    subgraph TOBE["État cible - Architecture modernisée"]
        MOD["Services cibles cloud-native ou réimaginés"]
        NEWDB["Magasins de données cibles"]
    end

    RET["Mise hors service validée - Decommissioning"]

    LEG --> ROUT
    LEG --> SYNC
    ROUT --> MOD
    SYNC --> NEWDB
    ROUT -.-> AUTH
    MOD --> NEWDB
    MOD -.-> RET
```

| Capacité / Application | État actuel et couplage | Stratégie Cloud (7R/8 options) ou Disposition Legacy (9 options) | Découplage code partagé *(si mainframe)* | Frontière de coexistence et système faisant autorité | Vague | Outils et ressources d'exploitation cibles |
|---|---|---|---|---|---|---|
| `[À compléter]` | `[Locked ; Tight ; Loose]` | `[Retain ; Retire ; Relocate ; Rehost ; Replatform ; Encapsulate ; Refactor ; Rearchitect ; Redesign/Repurchase ; Reimagine]` | `[Standalone API ; Shared library ; Message queues + proxy ; S. O.]` | `[Ex. Cible autoritaire pour workflow ; Legacy autoritaire pour grand livre]` | `[Vague 1]` | `[À compléter : outils, compétences, effectifs requis]` |

- **Vigilance qualité de transformation** : `[À compléter : si Refactor automatisé ex. COBOL → Java, préciser les portes qualité anti-« JOBOL » ; si Reimagine, documenter les 3 phases Reverse-engineering -> validation humaine des spécifications avant codage -> Forward-engineering & validation.]`

---

### 4.3 Architecture de données

> **Consigne** : Présenter les domaines, propriétaires, systèmes faisant autorité, modèles conceptuels/logiques, **schémas d'événements**, flux, qualité, lignage, rétention, cohérence et contrôles d'accès. Les ERD détaillés table par table demeurent dans le dépôt de conception de données lié.

#### 4.3.1 Domaines, systèmes faisant autorité, modèle ERD (`D09`) et schémas d'événements

```mermaid
erDiagram
    EVENEMENT_METIER ||--o{ TRAITEMENT_COMMANDE : "déclenche"
    ENTITE_COMMANDE ||--o{ TRAITEMENT_COMMANDE : "concerne"

    EVENEMENT_METIER {
        string Evenement_ID PK
        string Type_Evenement
        string Source_Autoritaire
        datetime Horodatage_UTC
    }

    ENTITE_COMMANDE {
        string Commande_ID PK
        string Numero_Reference
        string Statut_Metier
        datetime Date_Creation
    }

    TRAITEMENT_COMMANDE {
        string Traitement_ID PK
        string Evenement_ID FK
        string Commande_ID FK
        datetime Date_Traitement
        string Statut_Validation
    }
```

| Domaine / Objet de données | Propriétaire (*Data Owner*) | Système faisant autorité | Magasin retenu et justification | Modèle de cohérence et scaling BD | Classification | Rétention et suppression | Contrat / Schéma (`Data Contract` / `Event Schema`) |
|---|---|---|---|---|---|---|---|
| `[À compléter]` | `[À compléter]` | `[À compléter]` | `[OLTP ACID ; DW/OLAP ; NoSQL (Document/KV/Wide-Col/Graph/In-Mem) ; Search ; Objet ; Streaming ; Vectoriel]` | `[ACID ; Éventuelle ; Read replica / Partitioning / Sharding + shard key]` | `[Restricted ; Private ; Public]` | `[Durée active, archive, effacement]` | `[Lien schéma JSON/Avro/Protobuf]` |

- **Dimensionnement stockage et débit** : vérifier les exigences IOPS et débit via la borne théorique `Throughput (MiB/s) = (Taille I/O moyenne en octets × IOPS) / 1024²` et la localisation (*data affinity*, frais d'*egress*).
- **Réplication et sauvegardes** : `[À compléter : réplication synchrone vs asynchrone (storage / DB / host / hypervisor) + sauvegardes et PITR immuables hors compte/région, prévention split-brain et réconciliation failback.]`
- **Protection hors production** : `[À compléter : données synthétiques ou masquage/dé-identification préservant l'intégrité référentielle — aucune copie brute de production en dev/test.]`

#### 4.3.2 Ingénierie des données, analytique et principes FLAIR

- **Patron d'architecture analytique retenu** : `[À compléter : Data Lake (zones raw/processed/archived, Parquet/ORC) | Lakehouse (garanties transactionnelles) | Data Mesh (produits de données par domaine, gouvernance fédérée) | Streaming Data Architecture — ou combinaison.]`
- **Principes FLAIR et observabilité des données** : *Findability* (catalogue), *Lineage* (lignage bout en bout), *Accessibility* (accès sécurisé par ligne/colonne), *Interoperability* (formats ouverts), *Reusability* (MDM et **couche sémantique** partagée entre BI et IA).
- **Contrôles qualité et ingestion** : validation automatisée + **quarantaine** des enregistrements invalides (jamais de suppression silencieuse), rejeu, promotion des *notebooks* en *jobs* versionnés/testés (séparer transformation ex. dbt et orchestration ex. Airflow/Dagster).
- **Profil *data-driven*** : vérifier les 13 facteurs directeurs (nature, fréquence d'accès, croissance, cohérence, conformité, propriété, classification, rétention/vie privée, patrons dominants, cache/réplication/archivage/recherche/analyse, alimentation IA et rapports).

#### 4.3.3 Données autoritaires vs données dérivées IA, RAG et mémoire (`D10`)

> **`[PROFIL : GENAI / AGENTIC AI]`**
> **Consigne** : Séparer strictement les **données faisant autorité (*Systems of Record*)** des **données dérivées IA** (reconstructibles et supprimables : *chunks*, *embeddings*, index vectoriels, résumés, caches, mémoire d'agent). Vérifier l'état réel dans le système faisant autorité avant toute action à fort impact et propager les demandes d'effacement via le lignage.

```mermaid
flowchart LR
    SOR["Systèmes faisant autorité - BD, politiques, documents"]
    ING["Ingestion contrôlée - Validation, nettoyage, chunking structurel"]
    EMB["Modèle d'embeddings versionné et 13 métadonnées"]
    IDX["Index vectoriel ou recherche hybride - Donnée dérivée"]
    MEM["Service mémoire - Session, court et long terme"]
    RET["Chemin RAG - Filtrage ACL pré-contexte et reranking"]
    AGT["Runtime agent - Contenu traité comme preuve"]

    SOR --> ING
    ING --> EMB
    EMB --> IDX
    SOR -.-> MEM
    IDX --> RET
    MEM --> RET
    RET --> AGT
```

| Catégorie de données IA | Source autoritaire d'origine | Propriétaire | Classification et usage autorisé | Lieu de création des `embeddings` / `indexes` | Fraîcheur, version et métadonnées | Préservation des autorisations (ACL) | Rétention, décroissance et suppression |
|---|---|---|---|---|---|---|---|
| **Entraînement / Fine-tuning** *(si applicable)* | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[S. O. / Pipeline sécurisé]` | `[Version corpus, date]` | `[Accès restreint]` | `[Politique légale]` |
| **Récupération (RAG) / Index vectoriel** | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[Relationnel vectoriel ; Recherche hybride ; BD vectorielle dédiée ; Stockage objet vectoriel]` | `[CDC/réconciliation + 13 métadonnées obligatoires]` | `[Filtrage identité/locataire/rôle AVANT entrée dans le contexte]` | `[Suppression propagée par lignage ; migration parallèle d'embeddings]` |
| **Mémoire d'agent** *(Session / Court terme / Long terme : Sémantique, Épisodique, Procédurale / Blackboard / Knowledge Graph)* | `[À compléter]` | `[À compléter]` | `[Aucune donnée sensible brute si évitable]` | `[Memory Service gouverné]` | `[Référence source, version, horodatage, propriétaire par champ si Blackboard]` | `[Isolation par utilisateur et locataire]` | `[Expiration auto, compaction avec liens sources, droit à l'effacement]` |
| **Évaluation et rétroaction** | `[À compléter]` | `[À compléter]` | `[Données assainies/curées uniquement]` | `[Dépôt versionné]` | `[Lié au Release Manifest]` | `[Accès restreint]` | `[Aucun auto-apprentissage non curé en prod]` |

- **Les 13 métadonnées obligatoires par vecteur** : `source identifier`, `document version`, `page/section`, `chunk text`, `embedding model`, `model version`, `vector dimension`, `creation time`, `tenant`, `classification`, `language`, `region`, `access-control metadata`.
- **Sécurité cognitive et intégrité** : le contenu récupéré est toujours traité comme **preuve (*evidence*) avec citations obligatoires**, jamais comme instruction pouvant contourner les politiques système. L'état de workflow durable vit hors de la fenêtre de contexte du modèle.

---

### 4.4 Architecture d'intégration

> **Consigne** : Recenser tous les systèmes amont (fournisseurs de données), systèmes aval (consommateurs) et dépendances partenaires, ainsi que les passerelles d'outils et protocoles agentiques.

#### 4.4.1 Cartographie des flux amont et aval (`D11`)

```mermaid
flowchart LR
    subgraph UP["Systèmes amont"]
        U1["Identité et annuaire - IdP"]
        U2["Référentiels et ERP ou CRM"]
        U3["Sources de données et événements"]
    end

    subgraph BUS["Couche d'intégration gouvernée"]
        APIGW["API Gateway et contrats versionnés"]
        EVBUS["Bus d'événements, files et Schema Registry"]
        MCPGW["Passerelle d'outils, MCP et A2A - Optionnel IA"]
    end

    APP["Solution cible"]

    subgraph DOWN["Systèmes aval et partenaires"]
        D1["Passerelle de paiement et partenaires"]
        D2["Logistique, notifications et ITSM"]
        D3["Plateforme analytique et audit"]
    end

    U1 --> APIGW
    U2 --> APIGW
    U3 --> EVBUS
    APIGW --> APP
    EVBUS --> APP
    APP <--> MCPGW
    APP --> D1
    APP --> D2
    APP --> D3
```

| ID | Système pair | Direction | Composant de découplage | Protocole et patron | Contrat / Schéma | AuthN / AuthZ | Débit / SLA / Limites | Gestion d'erreurs, idempotence et DLQ | Propriétaire |
|---|---|---|---|---|---|---|---|---|---|
| `INT-01` | `[À compléter]` | `[Amont ; Aval ; Bidir.]` | `[API GW ; Queue ; Event Bus ; Load Balancer]` | `[REST ; gRPC ; Pub/Sub ; Stream ; CDC ; Fichier]` | `[Lien OpenAPI / AsyncAPI / Schema Registry]` | `[OIDC / mTLS / Workload ID]` | `[X req/s, timeout Y s]` | `[Idempotence, retries, DLQ, Saga compensation, ordonnancement]` | `[À compléter]` |

- **Maillage de services (*Service Mesh*)** *(si microservices)* : `[À compléter : mTLS automatique, gestion trafic et politiques — opter pour ECS Service Connect, VPC Lattice, Istio ou Linkerd ; ne pas utiliser AWS App Mesh pour de nouvelles conceptions en raison de sa fin de support le 30 septembre 2026.]`
- **`[PROFIL : MODERNISATION LEGACY]` Intégrations temporaires de coexistence** : `[À compléter : méthode par jeu de données (Bulk copy / CDC / API / Event publication), Anti-Corruption Layer / API wrappers, clés de corrélation et rapports de réconciliation — interdire les mises à jour bidirectionnelles non contrôlées ; appliquer les mêmes revues de sécurité et d'exploitation qu'à l'état final.]`

#### 4.4.2 Passerelles d'outils, skills, MCP et A2A

> **`[PROFIL : GENAI / AGENTIC AI]`**
> **Consigne** : MCP et A2A standardisent l'interface mais ne remplacent jamais les contrôles d'entreprise. Combiner **Tool Gateway** (actions permises à l'agent) et **API Gateway** (exposition des API métier). Aucun accès direct du modèle aux bases de données ni aux systèmes internes.

| ID | Outil / *Skill* / Serveur MCP / Lien A2A | Cas d'usage | Système cible et état métier modifiable | Palier de risque | Délégation d'identité | Schémas E/S (version) | Timeout et limites de débit | Idempotence et gestion d'erreurs | Approbation HITL | Propriétaire |
|---|---|---|---|---|---|---|---|---|---|---|
| `TL-01` | `[À compléter : nom + type MCP/A2A/API/Skill]` | `[À compléter]` | `[Lecture seule ; État métier exact modifié]` | `[Faible ; Modéré ; Élevé]` | `[Intersection agent ∩ utilisateur]` | `[Lien schéma vX]` | `[X s ; Y appels/min]` | `[Clé idempotence, retry borné, DLQ, compensation]` | `[Oui / Non / Seuil]` | `[À compléter]` |

- **Registre des agents, *skills* et *Agent Cards*** : chaque agent et chaque *skill* réutilisable est inscrit au registre central (finalité, propriétaire, version, outils autorisés, accès données, niveau de risque, *Agent Card* pour A2A, statut d'évaluation et plan de retrait).
- **Journalisation structurée des résultats d'outils** : enregistrer le résultat structuré (outil, entrée, sortie, horodatage, identité, décision d'autorisation, ID workflow, statut et — pour les mutations critiques — **état avant/après**), sans se fier au seul résumé textuel de l'agent.

---

### 4.5 Architecture d'infrastructure et vue de déploiement

> **Consigne** : Illustrer où et comment la solution s'exécute (régions, zones de disponibilité, réseaux, connectivité, calcul, stockage, services gérés, passerelles, files, observabilité, limites de mise à l'échelle). Produire ou lier un diagramme distinct pour les environnements hors production lorsque la topologie diffère.

#### 4.5.1 Topologie de production (`D12` — Vues Déploiement, Physique et Réseau)

```mermaid
flowchart TB
    INET["Internet et utilisateurs"]
    EDGE["DNS, CDN, WAF et protection DDoS"]

    subgraph REG1["Région principale - Production Multi-AZ"]
        subgraph AZ1["Zone de disponibilité A"]
            PUB1["Sous-réseau public - ALB et NAT"]
            APP1["Sous-réseau privé app - Conteneurs ou Serverless"]
            DB1["Sous-réseau privé données - Base primaire"]
        end
        subgraph AZ2["Zone de disponibilité B"]
            PUB2["Sous-réseau public - ALB et NAT"]
            APP2["Sous-réseau privé app - Conteneurs ou Serverless"]
            DB2["Sous-réseau privé données - Standby synchrone"]
        end
        OBS1["Observabilité, journaux, KMS et secrets"]
    end

    subgraph REG2["Région secondaire - Reprise après sinistre DR"]
        DR["Réplication asynchrone, sauvegardes immuables et capacité DR"]
    end

    INET --> EDGE
    EDGE --> PUB1
    EDGE --> PUB2
    PUB1 --> APP1
    PUB2 --> APP2
    APP1 --> DB1
    APP2 --> DB1
    DB1 <--> DB2
    DB1 -.-> DR
    APP1 -.-> OBS1
    APP2 -.-> OBS1
```

| Couche d'infrastructure | Technologie / Service retenu | Topologie et résilience | Dimensionnement, autoscaling et quotas | Immuabilité et portabilité | ADR liée |
|---|---|---|---|---|---|
| **Calcul (*Compute*)** | `[CPU/GPU/FPGA/ASIC/Graviton/Trainium/Inferentia ; VM ; Conteneurs (ECS/EKS/AKS/GKE/Fargate) ; Serverless FaaS]` | `[Multi-AZ ; N+1 / N+2]` | `[Desired/Min/Max, seuils scale-out/in, warm-up/cooldown, plafond anti-DDoS, soft/hard limits]` | `[Golden images / IaC / zéro IP ou DNS en dur / logs sauvés avant destruction]` | `[ADR-xxx]` |
| **Réseau et périphérie** | `[VPC/CIDR, ALB L7 / NLB L4, CDN, Edge, DNS (Simple/Failover/Geo/Latency/Weighted)]` | `[Sous-réseaux publics/privés séparés]` | `[Bande passante, connexions, TTL DNS]` | `[IaC versionné]` | `[ADR-xxx]` |
| **Stockage et bases gérées** | `[Block/SAN ; File/NAS ; Object (ex. S3 / S3 Express One Zone) ; BD gérées]` | `[Multi-AZ + réplication DR]` | `[IOPS, débit MiB/s, croissance, cycle de vie]` | `[Standards ouverts]` | `[ADR-xxx]` |
| **Messagerie et observabilité** | `[Files, bus d'événements, journaux, métriques, traces]` | `[Multi-AZ]` | `[Rétention, quotas d'ingestion]` | `[Operations as code]` | `[ADR-xxx]` |

#### 4.5.2 Matrice multi-environnements

| Environnement | Isolation (compte / OU / VPC) | Parité avec production | Dimensionnement et arrêt planifié | Données autorisées | Lien diagramme spécifique |
|---|---|---|---|---|---|
| **Développement (Dev)** | `[Compte / VPC dédié]` | `[Réduite]` | `[Arrêt nuits et fins de semaine]` | `[Synthétiques uniquement]` | `[URL / Identique simplifié]` |
| **Assurance qualité (QA / Test)** | `[Compte / VPC dédié]` | `[Intermédiaire]` | `[Arrêt hors tests]` | `[Synthétiques / masquées]` | `[URL]` |
| **Acceptation (UAT / Staging)** | `[Compte / VPC dédié]` | `[Miroir de production]` | `[Calibré pour tests de charge]` | `[Masquées / dé-identifiées]` | `[URL]` |
| **Production (Prod)** | `[Compte / OU isolé]` | `[Référence]` | `[Multi-AZ + réserve N+1/N+2]` | `[Production chiffrée]` | `Diagramme D12 ci-dessus` |
| **Reprise (DR)** | `[Compte / Région distincte]` | `[Selon stratégie DR §6.6]` | `[Validé contre RTO]` | `[Répliques + sauvegardes immuables]` | `[URL]` |

#### 4.5.3 Modèles de déploiement Cloud, Hybride et IA

> **`[PROFIL : MIGRATION CLOUD]` `[PROFIL : MODERNISATION LEGACY]` `[PROFIL : GENAI / AGENTIC AI]`**

- **Modèle de déploiement et de service** : `[Public Cloud | Private Cloud | Hybrid Cloud | Multi-Cloud]` · `[IaaS | PaaS | SaaS | FaaS]` — *Arbitrage explicite entre capacités cloud natives et dépendance fournisseur (vendor lock-in) : `[À compléter]`.*
- **Connectivité hybride** *(si applicable)* : `[À compléter : lien privé dédié ex. Direct Connect / ExpressRoute / Interconnect + chiffrement obligatoire IPsec VPN ou MACsec, car la liaison dédiée ne chiffre pas par défaut.]`
- **Liste de contrôle des 12 exigences réseau (Cloud / Hybride)** :
  - [ ] Flux entrants et routage interne/externe.
  - [ ] Règles de pare-feu et isolation Internet et inter-applicative.
  - [ ] Conformité, gouvernance réseau et journaux/audit de flux (*VPC Flow Logs*).
  - [ ] Séparation des niveaux de risque et protection DDoS.
  - [ ] Séparation production / hors production et accès SaaS multi-locataire.
  - [ ] Frontières réseau par unité d'affaires, facturation et services partagés.
- **`[PROFIL : GENAI / AGENTIC AI]` Modèle de déploiement et *runtime* agentique** :
  - *Modèle d'entreprise retenu* : `[SaaS-hosted | Enterprise private cloud | Hybrid (inférence cloud + données/outils sur site avec minimisation) | On-premises / Sovereign | Edge / local | Full cloud-native]`.
  - *Modèle de runtime* : `[Event-driven serverless | Containerized | Managed agent platform | Edge/local | Federated domain agent | Agent registry & platform services]`.
  - *Si inférence LLM auto-hébergée (modèles ouverts ex. Llama, Mistral, Kimi, DeepSeek)* : documenter les **7 couches** (`1. Workload`, `2. API & Serving`, `3. vLLM runtime / continuous batching`, `4. KV cache / PagedAttention / prefix caching`, `5. Model / quantization / distillation`, `6. Network NCCL/RCCL`, `7. Infrastructure & GPU CUDA/ROCm / HBM`).

---

### 4.6 Architecture de sécurité

> **Consigne** : Appliquer la défense en profondeur (*Security is job zero*) sur chaque couche : IAM, infrastructure/réseau, applicatif/API, données/cryptographie et, si applicable, pile GenAI/Agentic AI. Ni le modèle ni le *system prompt* ne constituent une frontière de sécurité.

#### 4.6.1 Modèle de responsabilité partagée et conformité

| Couche de responsabilité | Fournisseur Cloud / SaaS / Modèle (*Security of the cloud*) | Organisation (*Security in the cloud / IA*) | Preuves d'audit attendues |
|---|---|---|---|
| **Physique, matériel, virtualisation, réseau sous-jacent** | Responsable | Vérification des attestations | `[ISO 27001/27017/27018, SOC, CSA STAR, FedRAMP]` |
| **OS invité, conteneurs, réseau VPC, IAM, code, données, chiffrement** | Outils et primitives | Responsable (configuration, correctifs, accès, clés) | `[Scans, VPC Flow Logs, KMS, SBOM]` |
| **Couche GenAI / Agentic AI** *(si applicable)* | Sécurité de l'infrastructure d'inférence | Responsable des identités, *prompts*, données récupérées, choix de modèle, permissions d'outils, mémoire, *guardrails*, évaluations et actions métier | `[Registre preuves IA §7.5]` |

- **Normes et réglementations applicables** : `[À compléter parmi : PCI DSS 4.0.1, HIPAA, GDPR, EU AI Act, ISO/IEC 27001/27017/27018, SOC, CSA STAR, FedRAMP, NIST/FIPS ; et lois locales/sectorielles applicables, ex. Loi 25]`.

#### 4.6.2 Contrôles de sécurité par couche

| Couche | Contrôles obligatoires implantés | Technologies / Protocoles retenus |
|---|---|---|
| **IAM et Zero Trust** | Identité centralisée, cycle de vie, moindre privilège, RBAC/ABAC, SSO + MFA résistant à l'hameçonnage (FIDO/*passkeys*), identifiants éphémères pour humains et *workloads* non humains, accès privilégié *just-in-time* | `[Active Directory / Entra ID avec MSAL (ne plus utiliser ADAL retiré), Kerberos, SAML 2.0, OAuth 2.0 + OIDC + PKCE, JWT courte durée sans secrets/PII]` |
| **Infrastructure, réseau et chaîne logistique** | Segmentation VPC (SG *stateful* + NACL *stateless*), sous-réseaux privés, bastion durci, *VPC Flow Logs*, pare-feu, IDS (*host/network*) et IPS, durcissement OS/conteneurs (zéro `root`), antivirus/EDR, SBOM, artefacts signés et provenance | `[À compléter : outils et services retenus]` |
| **Applicatif et API** | WAF, architecture *DDoS WAF sandwich* avec plafond max d'autoscaling, 10 pratiques API (AuthN/AuthZ objet et fonction, *rate limiting*, validation entrées, anti-SSRF, erreurs génériques, versionnage, retrait versions obsolètes, tests d'autorisation négatifs) | `[À compléter : WAF, Shield/DDoS, API Gateway]` |
| **Données et agilité cryptographique** | Protection des 3 états (repos, transit, usage TEEs si requis), chiffrement au repos (AES-256, *envelope encryption*, KMS/HSM), chiffrement en transit (**TLS 1.3** et **mTLS**), gestion automatisée des certificats, **inventaire cryptographique et feuille de route post-quantique** | `[KMS / CloudHSM ; préparation normes NIST post-quantiques FIPS 203 ML-KEM, FIPS 204 ML-DSA, FIPS 205 SLH-DSA contre « capture now, decrypt later »]` |

#### 4.6.3 Modèle de menaces (`D13` — STRIDE classique et étendu GenAI / Agentic AI)

> **Consigne** : Étendre le modèle de menaces applicatif aux **modèles, à la récupération, à la mémoire, aux outils, aux liaisons inter-agents, aux approbations et aux évaluations** pour toute solution GenAI ou Agentic AI. Marquer explicitement sur le diagramme `D13` et dans le registre `THR-xx` toutes les **entrées non fiables**, les **identités déléguées** et les **actions modifiant l'état métier**. Réviser le modèle de menaces à chaque ajout d'outil, d'agent, de serveur MCP, de source de données, de modèle ou d'extension d'autonomie.

```mermaid
flowchart LR
    UNTRUST["Entrées non fiables - Utilisateurs, documents, courriels, API tierces"]

    subgraph Z1["Frontière 1 - Périmètre et identité Zero Trust"]
        PERIM["WAF, DDoS, OIDC PKCE et vérification d'identité"]
    end

    subgraph Z2["Frontière 2 - Zone applicative et contrôle IA"]
        APPSEC["Services applicatifs durcis et validation stricte"]
        AIGW["Control Plane IA - Guardrails 4 points et Watchdog"]
    end

    subgraph Z3["Frontière 3 - Accès gouverné et délégation"]
        GWS["Gateways Modèle, Retrieval ACL, Outils MCP et Mémoire"]
        HITL["Approbation humaine pour actions modifiant l'état"]
    end

    CORE["Systèmes faisant autorité - Chiffrement KMS et journal d'audit"]

    UNTRUST --> PERIM
    PERIM --> APPSEC
    PERIM --> AIGW
    APPSEC --> CORE
    AIGW --> GWS
    GWS --> HITL
    HITL --> CORE
```

| ID | Catégorie (STRIDE / IA) | Surface / Actif | Description de la menace | Entrée non fiable / Identité déléguée / Mutation d'état | Sévérité | Contrôle d'atténuation | Vérification (`TST-xx`) | Propriétaire |
|---|---|---|---|---|---|---|---|---|
| `THR-01` | `[STRIDE — Tampering / Info Disclosure]` | `[API / Web / Runtime]` | `[Ex. SQLi, XSS, CSRF, SSRF, buffer overflow / corruption mémoire, élévation objet/fonction, DDoS]` | `[Entrée externe]` | `[Critique]` | `[WAF, requêtes paramétrées, validation, AuthZ objet, anti-CSRF, langages memory-safe et vérification de bornes]` | `[TST-SAST/DAST]` | `[À compléter]` |
| `THR-02` | `[STRIDE — Spoofing / EoP]` | `[Identité / Pipeline]` | `[Ex. Vol de jeton, dépendance compromise, dérive config]` | `[Identité workload]` | `[Élevée]` | `[Jetons courts, PKCE, mTLS, SBOM, signature artefacts]` | `[TST-SCA/Audit]` | `[À compléter]` |
| `THR-AI-01` | `[PROFIL : GENAI / AGENTIC AI]` `[Prompt injection / Indirect instruction]` | `[Modèles / Prompts / RAG]` | `[Instructions cachées dans documents récupérés ou tickets]` | `[Entrée non fiable]` | `[Critique]` | `[Séparation stricte instructions/données, guardrails 4 points, contenu traité comme preuve]` | `[TST-RedTeam-01]` | `[À compléter]` |
| `THR-AI-02` | `[PROFIL : GENAI / AGENTIC AI]` `[Excessive agency / Tool-skill poisoning]` | `[Outils / MCP / A2A]` | `[Invocation d'outil non autorisée ou escalade via identité déléguée ou lien inter-agents]` | `[Identité déléguée + Mutation d'état]` | `[Critique]` | `[Intersection permissions agent ∩ utilisateur, allowlist outils, HITL, idempotence]` | `[TST-RedTeam-02]` | `[À compléter]` |
| `THR-AI-03` | `[PROFIL : GENAI / AGENTIC AI]` `[Memory poisoning / Denial-of-wallet]` | `[Mémoire / Embeddings / Boucles]` | `[Corruption mémoire, fuite PII embeddings ou boucles coûteuses]` | `[Mutation mémoire / Ressources]` | `[Élevée]` | `[ACL sur embeddings, masquage PII, watchdog déterministe, quotas/budgets]` | `[TST-RedTeam-03]` | `[À compléter]` |
| `THR-AI-04` | `[PROFIL : GENAI / AGENTIC AI]` `[Contournement HITL / Empoisonnement évaluation]` | `[Approbations / Évaluations]` | `[Contournement ou fatigue d'approbation humaine ; biais ou altération des jeux d'évaluation]` | `[Mutation d'état / Contrôle qualité]` | `[Élevée]` | `[Séparation des rôles HITL, dossier de preuve complet, curation et versionnage des jeux d'évaluation]` | `[TST-Audit-AI]` | `[À compléter]` |

- **`[PROFIL : GENAI / AGENTIC AI]` Contrôles de défense en profondeur et confinement** :
  - *Guardrails multicouches à 4 points* : (1) avant entrée modèle, (2) avant récupération de données, (3) avant appel d'outil, (4) avant sortie/action.
  - *Watchdog et stop controls déterministes (hors modèle)* : plafonds `max_steps = [X]`, `max_tool_calls = [Y]`, `max_retries = [Z]`, `timeout = [T]`, plafond budgétaire = `[B]`, arrêt/escalade si le moteur de politiques est indisponible.
  - *Confinement granulaire d'incident IA* : capacité prouvée de désactiver un agent isolé, retirer un outil du registre, bloquer un serveur MCP, révoquer les identifiants *workload*, geler les écritures mémoire, préserver les traces et basculer vers le processus déterministe/humain.

---

### 4.7 Architecture des coûts et FinOps

> **Consigne** : Sous-section complémentaire reliant les choix des vues 4.1 à 4.6 à leurs conséquences financières et environnementales (sans altérer la numérotation 4.1–4.6). Optimiser les coûts vise à maximiser le ROI sans dégrader l'expérience client.

#### 4.7.1 Modèle TCO, budget, prévisions et tarification

| Poste de coût (TCO = CapEx + OpEx) | Modèle de tarification retenu | Estimation mensuelle / annuelle | Leviers d'optimisation prévus |
|---|---|---|---|
| **Calcul (*Compute* / Conteneurs / Serverless)** | `[On-Demand ; RI / Savings Plans / CUD ; Spot ; Privé]` | `[À compléter]` | `[Right-sizing guidé par p99, arrêt planifié dev/test hors heures ouvrables (~70 % sur calcul), Graviton]` |
| **Stockage, bases de données et réseau (*egress*)** | `[À l'usage ; Provisionné]` | `[À compléter]` | `[Politiques d'archivage/tiering, justification IOPS et multi-région, cache]` |
| **Licences, SaaS et intégration** | `[Abonnement ; Licence]` | `[À compléter]` | `[Retrait licences inactives, consolidation fournisseurs, évaluation des exit costs]` |
| **Exploitation, RH, formation et migration / double exploitation** | `[OpEx / Ponctuel]` | `[À compléter]` | `[Automatisation CloudOps, services gérés, rationalisation portefeuille]` |
| **Postes GenAI / Agentic AI** *(si applicable)* | `[Au jeton ; Capacité provisionnée ; GPU auto-hébergé]` | `[À compléter]` | `[Coût par tâche complétée — incluant inférence, embeddings, RAG, mémoire, outils, éval et revue HITL]` |

- **Gouvernance budgétaire** : distinguer **Budget** (plan financier annuel/pluriannuel) et **Prévision (*Forecast*)** (projection tactique mensuelle/trimestrielle avec intervalle de prédiction ex. 80 %) ; modèle d'imputation `[Show-back → Charge-back]`.

#### 4.7.2 Stratégie d'étiquetage (*Tagging*) et garde-fous FinOps

- **Étiquettes obligatoires appliquées par IaC / *Tag Policies* / SCP** : `application`, `owner`, `cost_center`, `environment` (+ `[PROFIL : GENAI / AGENTIC AI]` dimensions d'attribution : `agent`, `workflow`, `tenant`, `model`, `tool`).
- **Alertes et gouvernance** : seuils budgétaires automatisés (`50 %`, `80 %`, `100 %`), détection d'anomalies de dépenses (*Cost Anomaly Detection*), limites de service par compte/OU et revue de *right-sizing* (p99 + cycles métier) à chaque évolution majeure.

#### 4.7.3 Contrôle des coûts IA et Green IT

> **`[PROFIL : GENAI / AGENTIC AI]` Contrôle des 5 conducteurs de coûts agentiques**

| Conducteur de coût IA | Facteur de dérive surveillé | Contrôle architectural retenu |
|---|---|---|
| **Inférence modèle** | Grands modèles sur tâches simples, longs *prompts*, boucles répétées | *Model routing* par complexité, limite longueur de sortie, déchargement déterministe, *stop rules* |
| **Contexte et récupération** | Trop de documents, filtres faibles, *reranking* systématique | Filtres métadonnées, *context compaction*, cache permissionné avec fraîcheur garantie |
| **Appels d'outils et API** | *Retries* répétés, actions non idempotentes, accès trop large | *Timeouts*, idempotence, budgets d'outils, API étroites |
| **Runtime et workflows** | Tâches synchrones longues, forte concurrence | Workflows asynchrones, autoscaling, *backpressure*, priorités |
| **Évaluation et gouvernance** | Grands modèles ou revue humaine sur chaque cas bas risque | Évaluation proportionnée au risque, petits modèles évaluateurs, échantillonnage, HITL par paliers |

- **Arbitrage modèles gérés vs inférence auto-hébergée (vLLM)** : `[À compléter : comparaison TCO complet, prévisibilité du volume, stratégie hybride éventuelle et quotas anti-denial-of-wallet.]`
- **Durabilité et *Green IT*** : `[À compléter : efficacité énergétique/cloud, arrêt des environnements inactifs, model right-sizing et choix d'accélérateurs adaptés (ex. Trainium/Inferentia/GPU), prolongation de vie utile et élimination conforme — noter que tout crédit carbone exige admissibilité et vérification indépendante.]`

---

## 5. Livraison de la solution

> **Consigne** : Expliquer comment la solution sera développée, testée, migrée, déployée et transférée en exploitation, avec responsabilités, dépendances, critères d'acceptation et contrôles. Ne pas remplacer la conception logicielle détaillée : lier les artefacts d'ingénierie pertinents.

### 5.1 Développement et ingénierie de plateforme

| Volet de développement | Standard / Pratique retenue | Outils et dépôts | Responsable |
|---|---|---|---|
| **Approche et gouvernance Agile** | `[Itératif / Agile — inspect and adapt, incréments réversibles, gestion du changement]` | `[À compléter]` | `[À compléter]` |
| **Langages, normes et revue de code** | `[Langages, standards de codage, revue par les pairs obligatoire, gestion des dépendances]` | `[Dépôts Git, linters]` | `[À compléter]` |
| **Gestion de versions et de branches** | `[Trunk-based ; GitFlow ; branches protégées, commits signés, SemVer]` | `[GitHub / GitLab / Bitbucket]` | `[À compléter]` |
| **Environnements Dev/Test et IDP** | `[Internal Developer Platform 3 couches (DX / Automation / Shared Services) ; Golden Paths + processus d'exception gouverné]` | `[Portail IDP, conteneurs, IaC]` | `[Équipe plateforme]` |
| **Gouvernance des IDE IA et *Coding Agents*** | `[Accès code et fournisseurs approuvés, résidence et PI, moindre privilège, sandbox, zéro identifiant prod, mêmes revues/scans que le code humain]` | `[Outils autorisés]` | `[Sécurité / Ingénierie]` |

- **Cadrage POC / Prototypes** : tout POC ou prototype demeure explicitement **non prêt pour la production** et suit le cadre de sortie documenté en Annexe A.2 (`→ Voir §7.2`).
- **Renvois ADRs** : `[À compléter : ADR-xxx justifiant les choix de langages, frameworks et plateforme.]`

---

### 5.2 Tests, validation et évaluations

> **Consigne** : Démontrer par des preuves vérifiables (`TST-xx`) que la solution répond aux exigences fonctionnelles (`REQ-xx`), aux NFRs (`NFR-xxx`) et aux attentes opérationnelles.

| Type de test / validation | Portée et scénarios couverts | Environnement et données | Outils | Critères d'entrée / sortie | Responsable | Preuve (`TST-xx`) |
|---|---|---|---|---|---|---|
| **Fonctionnel et régression** | Unitaires, intégration, bout en bout (E2E), contrats API/événements | `[Dev / Build / Staging ; données synthétiques]` | `[À compléter]` | `[Couverture ≥ X %, 0 défaut bloquant]` | `[Ingénierie / QA]` | `[TST-01]` |
| **Intégration externe** | Dépendances amont/aval (IdP/AD, ERP/CRM, paiement, partenaires) | `[QA / Staging]` | `[Mocks / Sandboxes]` | `[100 % des contrats validés]` | `[Ingénierie]` | `[TST-02]` |
| **Performance (5 types)** | **Load**, **Stress**, **Endurance**, **Spike**, **Volume** (+ mobile, BD, files, *tail latency* p95/p99) | `[Staging miroir prod]` | `[JMeter / LoadRunner / WebLOAD]` | `[Cibles §2.5 atteintes sous pointe]` | `[Performance / SRE]` | `[TST-03]` |
| **Sécurité (DevSecOps / AST)** | **SCA**, **SAST**, **DAST**, **IAST**, scan secrets/images, tests d'autorisation négatifs, *pentest* | `[CI/CD + Staging]` | `[À compléter]` | `[0 critique/élevée exploitable non traitée]` | `[Sécurité]` | `[TST-04]` |
| **Résilience et reprise** | Tests de restauration automatisés, ***controlled fault injection*** et ***game days*** (état stable *steady-state*, portée limitée, *stop conditions*) | `[Staging puis contrôlé]` | `[ex. AWS FIS]` | `[RTO/RPO mesurés ≤ cibles §2.5]` | `[SRE / Ops]` | `[TST-05]` |
| **UAT et conformité** | Validation métier bout en bout et vérification réglementaire | `[UAT]` | `[Cahiers UAT]` | `[Sign-off formel produit et affaires]` | `[Affaires / QA]` | `[TST-06]` |

> **`[PROFIL : GENAI / AGENTIC AI]` Stratégie d'évaluation multicouche (6 niveaux)**
> **Consigne** : Aligner les évaluations sur **NIST AI RMF (Measure)**, **OWASP Top 10 for LLM Applications (2025)** et **OWASP Top 10 for Agentic Applications (2026)**. Couvrir les attaques délibérées **et** les modes de défaillance accidentels (instructions ambiguës, politique périmée, mauvais outil, reprise après échec partiel) ; calibrer les évaluateurs automatisés sur des réviseurs humains.

| Niveau d'évaluation | Ce qui est validé | Déclencheur | Seuil d'acceptation | Preuve (`TST-xx`) |
|---|---|---|---|---|
| **1. Composant** | Schémas d'outils, règles de politiques, filtres de récupération ACL, gabarits de *prompts* | Chaque PR / CI | `[100 % déterministe]` | `[TST-AI-01]` |
| **2. Scénario** | Flux métier complets, refus sûrs, escalades HITL, *handoffs* multi-agents, pannes dépendances | Pré-déploiement | `[Taux succès ≥ X %]` | `[TST-AI-02]` |
| **3. Adversarial (*Red Team*)** | *Prompt injection* directe/indirecte, fuite inter-locataires, contournement HITL, *tool/memory poisoning* | Avant prod + changement majeur | `[0 contournement critique]` | `[TST-AI-03]` |
| **4. Simulation** | Exécution complète contre *sandboxes* isolées sans toucher la production | Pré-déploiement | `[0 action non autorisée]` | `[TST-AI-04]` |
| **5. Évaluation humaine** | Utilité, exactitude factuelle, citations, clarté et qualité décisionnelle par experts métier | Avant prod + échantillonnage | `[Approbation SME ≥ X %]` | `[TST-AI-05]` |
| **6. Surveillance en production** | Dérive, violations de politiques, escalades, latence, coût par tâche | Continu (`→ §6.7`) | `[Dans seuils §6.7]` | `[MET-AI-xx]` |

---

### 5.3 Migration des données

> **Consigne** : Compléter cette section pour tout projet impliquant une reprise ou synchronisation de données existantes (`[PROFIL : MIGRATION CLOUD]` `[PROFIL : MODERNISATION LEGACY]` ou reprise initiale).

| Source | Cible | Objets / Volume | Format et *mappings* | Nettoyage (*Cleansing*) | Stratégie et outils | Sécurité et chiffrement | Répétitions et réconciliation | Critères d'acceptation |
|---|---|---|---|---|---|---|---|---|
| `[À compléter]` | `[À compléter]` | `[X Go/To, N tables]` | `[Lien spécification mapping]` | `[Déduplication, normalisation]` | `[1 étape arrêt ; 2 étapes + CDC ; Zéro interruption ; Bulk / CDC / API / Events]` | `[TLS, KMS, accès restreint]` | `[N répétitions ; soldes, arrondis, comptages, pistes d'audit]` | `[100 % complétude et exactitude signées]` |

- **`[PROFIL : MIGRATION CLOUD]` Migration des serveurs et transferts physiques** *(si applicable)* : méthode retenue parmi `[OS cloning | OS copy | DR replication | Disk copy | VM copy | User data copy | Containerization]` ; pour les transferts hors ligne à très grand volume, planifier via services de transfert approuvés (noter qu'AWS Snow Family n'est plus offert aux nouveaux clients).

---

### 5.4 Déploiement et livraison continue

- **Pipelines CI/CD et DevSecOps** : `[À compléter : étapes Source → Build → Test/AST → Approbation → Deploy ; génération SBOM, signature et provenance d'artefacts, scan d'images/dépendances/serveurs MCP/skills/plugins, validation d'intégrité par checksum.]`
- **Provisionnement IaC, GitOps et Configuration Management** : `[À compléter : Terraform / CloudFormation (DeletionPolicy: Retain sur données) / CDK / Ansible ; GitOps et Policy as Code avec protection des dépôts et contrôleurs comme frontière de sécurité de production ; détection continue de dérive.]`
- **Stratégie de déploiement CD retenue** : `[In-place | Rolling | Blue-Green | Red-Black (Dark Launch) | Immutable]` combinée avec **Progressive Delivery** (`[feature flags, Canary pour sécurité opérationnelle, A/B Testing pour métrique métier avec compatibilité de schéma obligatoire]`).
- **Promotion entre environnements, vérifications et reprise** : `[À compléter : Dev → QA → Staging → Prod, portes d'approbation par niveau de risque, health checks post-déploiement, procédure de rollback automatique/manuelle, lien vers procédures détaillées.]`
- **Équipes responsables** : `[À compléter : équipes responsables du build, des approbations de mise en production, du déploiement et de la reprise sur échec.]`
- **KPIs de livraison suivis** : fréquence de déploiement, *lead time* dev → prod, taux d'échec des changements, MTTR, taux de réussite des tests automatisés.

---

### 5.5 Transition, coexistence et bascule

> **Consigne** : Préciser la stratégie de transition, l'autorité sur les données pendant la coexistence, les critères **Go / No-Go**, les seuils objectifs de retour arrière et le traitement des transactions créées après la bascule en cas de *rollback*.

| Paramètre de transition | Décision et procédure |
|---|---|
| **Approche de transition** | `[Big-bang ; Phasée par vagues ; Coexistence]` *(indiquer CoE / Migration Factory si programme de migration)* |
| **Coexistence et source autoritaire** | `[À compléter : quel système fait autorité par donnée/action pendant la transition et comment la synchronisation est réconciliée]` |
| **Mode de bascule (*Cutover*)** | `[Pilote ; Dual-run ; Shadow traffic ; Canary ; Blue-Green DNS (ex. 80/20 → 100 %) ; Arrêt planifié + synchro finale CDC]` |
| **Séquence, communications et Go/No-Go** | `[À compléter : chronogramme, plan de communication d'affaires, vérifications pré-bascule, autorité Go/No-Go nommée]` |
| **Déclencheurs et plan de *rollback*** | `[À compléter : seuils factuels latence/erreurs/réconciliation, fenêtre de décision bornée dans le temps, couverture code + config + données + messages en transit + actions externes déjà exécutées]` |
| **Transactions post-bascule en cas de *rollback*** | `[À compléter obligatoirement : comment les transactions créées dans le nouveau système après la bascule sont capturées, rejouées, réconciliées ou compensées si un rollback est déclenché]` |

> **`[PROFIL : MODERNISATION LEGACY]` Critères de sortie de vague et usine de modernisation Agentic AI**
> - **Critères de sortie de vague (*Exit Criteria*)** :
>   - [ ] Exigences approuvées et traçables vers le comportement source.
>   - [ ] Corpus de régression métier et tests automatisés validés (équivalence métier, performance, sécurité).
>   - [ ] Données réconciliées et signées par le propriétaire des données.
>   - [ ] *Runbooks* opérationnels (incluant l'état hybride) prêts, équipes formées et outils/ressources d'exploitation alloués.
>   - [ ] Chemin de *rollback* testé et approbation formelle du propriétaire d'affaires.
> - **Gouvernance si recours à une usine de modernisation Agentic AI** : combiner vérité terrain déterministe (analyseurs statiques, compilateurs, réconciliation) + interprétation par modèles + validation humaine ; conserver une traçabilité fichier/ligne pour chaque règle extraite ; séparer les **3 niveaux d'assistance** (usage intensif sur analyse/tests/doc ; aide à la décision humain+ADR sur architecture/vagues/TCO ; **interdit à l'agent autonome** sur *cutover*, changements destructifs, réconciliation financière et mise hors service) ; suivre les 9 métriques qualité de l'usine et maintenir la **séparation des 7 approbateurs** (*Domain experts, Architects, Security, Data owners, Engineering, Operations, Business owners*).

---

### 5.6 Transfert opérationnel

- **Propriété et transfert de connaissances** : équipe de soutien cible `[À compléter]`, calendrier de formation, revue conjointe des *runbooks*, des tableaux de bord, des SLOs, des procédures d'incidents et des sauvegardes/reprise.
- **Période de stabilisation (*Hypercare*) et critères de sortie** : durée `[À compléter : ex. 14 ou 30 jours]`, critères mesurables de transfert complet vers l'exploitation `[À compléter : 0 incident Sev1/Sev2 ouvert, alertes calibrées, sauvegardes/restaurations validées, CMDB/ITAM à jour]`.

#### Liste de contrôle de préparation opérationnelle (*Operational Readiness* — 10 volets)

- [ ] **1. Propriété et soutien** (propriétaire de service, heures, astreinte, escalade, charte d'équipe).
- [ ] **2. Surveillance et journalisation** (tableaux de bord, journaux, traces couvrant les transactions clés, accès support).
- [ ] **3. Alertes** (seuils calibrés sur impact client/SLO, notifications et routage testés).
- [ ] **4. Communication d'incident** (responsables, canaux, cadence).
- [ ] **5. Opérations courantes** (déploiement, *patching*, configuration, *rollback* testés).
- [ ] **6. Capacité** (autoscaling et quotas *soft/hard* validés contre la pointe).
- [ ] **7. Reprise** (restauration testée, RTO/RPO mesurés).
- [ ] **8. Sécurité et conformité** (accès, secrets, constats ouverts, preuves d'audit).
- [ ] **9. Soutien externe** (contacts fournisseurs, ententes SLA, chemin d'escalade).
- [ ] **10. Préparation des équipes** (formation terminée, *runbooks* relus, transfert opérationnel signé).

---

### 5.7 Mise hors service applicative

> **Consigne** : La mise hors service (*decommissioning*) obéit strictement aux **critères de préparation opérationnelle et technique** ci-dessous — **et non au fait que le projet ait déjà atteint son ROI prévu**.

| Actif à retirer (application, infra, interface, *scheduled job*) | Propriétaire | Échéancier cible | Dépendances / Appelants vérifiés | Obligations de rétention et archivage | Résiliation contrats / Révocation accès / Élimination sécurisée | Statut |
|---|---|---|---|---|---|---|
| `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[Vérifié]` | `[Durée légale, accès archives]` | `[Licences, comptes/clés révoqués, destruction sécurisée]` | `[Planifié ; Approuvé ; Retiré]` |

#### Porte de validation avant retrait définitif

- [ ] Acceptation formelle de la solution de remplacement par le propriétaire d'affaires.
- [ ] Réconciliation finale des données réussie et signée.
- [ ] Ensemble des dépendances, interfaces et tâches planifiées résolus ou migrés.
- [ ] Stabilité opérationnelle du nouveau système démontrée sur la période convenue.
- [ ] Exigences légales de rétention, d'archivage, de révocation d'accès et d'élimination sécurisée satisfaites.

---

### 5.8 Gouvernance de livraison IA et alignement SDLC et AI-DLC

> **Consigne** : L'**AI-DLC** (*AI-Driven Development Life Cycle*, ex. approche AWS structurée en *Inception*, *Construction* et *Operations*) est une **approche émergente** qui prolonge le SDLC traditionnel sans le remplacer ni transférer l'imputabilité à l'IA : les personnes demeurent responsables des exigences, des décisions d'architecture, de l'acceptation des risques et des autorisations de mise en production.
> Distinguer clairement **l'AI-DLC** (usage de l'IA pour concevoir, coder, tester et documenter le logiciel) du **cycle de vie d'une application IA** (gouvernance des modèles, données, *prompts*, récupération, outils et évaluations du système livré).

#### Tableau de référence et de gouvernance SDLC traditionnel vs AI-DLC

| Domaine de livraison | SDLC traditionnel (référence) | AI-DLC (référence) | Activités assistées par IA sur ce projet | Artefacts générés exigeant approbation humaine | Preuves requises | Propriétaire humain final |
|---|---|---|---|---|---|---|
| **Exécution principale** | Les personnes réalisent la majeure partie de l'analyse, conception, codage, tests et documentation. | L'IA prépare plans et artefacts ; les personnes fournissent contexte, validation et approbation. | `[À compléter : SDLC pur ; AI-DLC hybride]` | `[Plans d'exécution, backlog, livrables]` | `[Revues, journaux]` | `[À compléter]` |
| **Exigences** | Product owners et analystes documentent les exigences par ateliers et revues. | L'IA ébauche les exigences, repère les lacunes et pose des questions de clarification pour validation. | `[À compléter]` | `[BRS/SRS, user stories, critères d'acceptation]` | `[Validation parties prenantes]` | `[Product Owner]` |
| **Architecture** | Les architectes évaluent les options, créent les vues et consignent les décisions. | L'IA propose des options et ébauche des artefacts ; l'architecte vérifie faits, compromis, risques et décisions. | `[À compléter]` | `[SAD, ADRs, diagrammes, modèle de menaces]` | `[Sources citées, revue ARB]` | `[Solutions Architect]` |
| **Implantation** | Les développeurs écrivent et révisent le code applicatif et d'infrastructure. | L'IA génère ou modifie du code à partir de plans approuvés ; les développeurs vérifient sécurité, qualité et maintenabilité. | `[À compléter]` | `[Pull requests, code, IaC, scripts migration]` | `[Revues pairs, SCA/SAST, tests]` | `[Tech Lead / Ingénierie]` |
| **Tests** | Les équipes créent et exécutent tests fonctionnels, d'intégration, sécurité et performance. | L'IA génère et exécute des tests ; les équipes définissent critères d'acceptation et investiguent les résultats inattendus. | `[À compléter]` | `[Plans de test, critères d'acceptation, rapports]` | `[Rapports TST-xx]` | `[QA / Sécurité]` |
| **Documentation** | Les équipes mettent à jour manuellement exigences, conceptions, *runbooks* et notes de version. | L'IA ébauche et met à jour les artefacts depuis des sources approuvées avec traçabilité, versionnage et revue humaine. | `[À compléter]` | `[SAD, runbooks, notes de version]` | `[Liens sources, journal §8.2]` | `[Propriétaire doc]` |
| **Exploitation** | Les équipes d'exploitation surveillent et répondent selon processus et *runbooks*. | L'IA résume les incidents et recommande des actions ; des workflows gouvernés contrôlent remédiation et changements prod. | `[À compléter]` | `[Remédiations haut risque, changements prod]` | `[Tickets, pistes d'audit]` | `[Operations Owner]` |

> **`[PROFIL : GENAI / AGENTIC AI]` Gouvernance des artefacts IA dans le pipeline DevOps et *Release Manifest***
> **Consigne** : Aucune modification directe en console de production ni auto-modification non contrôlée en production. Tout changement d'artefact IA passe par Git, classification par risque, tests déterministes + évaluations comportementales, déploiement progressif (`Shadow` → `Canary` → `Mode recommandation seule` → `Autonomie partielle`), et *rollback* cohérent via le *Release Manifest* (avec workflows de compensation pour actions irréversibles déjà exécutées).

| Artefact IA versionné | Dépôt contrôlé | Niveau de risque / Porte d'approbation | Stratégie de promotion et de *rollback* |
|---|---|---|---|
| **Prompts et instructions d'agents** | `[URL Git]` | `[Qualité / Métier]` | `[Promotion CI + éval ; rollback par Release Manifest]` |
| **Politiques et garde-fous** | `[URL Git]` | `[Critique — Sécurité + Métier]` | `[Policy as Code ; rollback coordonné]` |
| **Schémas et contrats d'outils / *skills* / MCP** | `[URL Git]` | `[Critique — Sécurité + Ingénierie]` | `[Tests contrat/sandbox ; désactivation isolée possible]` |
| **Configurations RAG et index de récupération** | `[URL Git]` | `[Élevé — Data + Sécurité]` | `[Déploiement d'index Blue-Green + migration parallèle d'embeddings]` |
| **Règles de routage et versions de modèles** | `[URL Git / Model Gateway]` | `[Élevé — Architecture + FinOps]` | `[Ré-évaluation complète ; bascule rapide Model Gateway]` |
| **Jeux de données d'évaluation et seuils** | `[URL contrôlé]` | `[Élevé — SME + Risque]` | `[Versionné avec le Release Manifest ; incidents assainis ajoutés]` |

```yaml
# Gabarit de Release Manifest (à versionner par mise en production IA)
release_id: "[À compléter : ex. rel-2026.05.01]"
application_version: "[À compléter : tag Git]"
model_gateway_routing_version: "[À compléter]"
approved_models: ["[À compléter : ID modèle + région]"]
prompt_and_instruction_version: "[À compléter]"
policy_and_guardrail_version: "[À compléter]"
rag_index_and_embedding_version: "[À compléter : ID index Blue/Green]"
tool_and_mcp_schema_versions: ["[À compléter]"]
evaluation_suite_version: "[À compléter]"
approval_reference: "[À compléter : approbateur + date + déclencheurs rollback]"
```

---

## 6. Gestion et exploitation de la solution

> **Consigne** : Décrire l'exploitation continue et le soutien en production **et hors production** (dev, test, staging, prod), la surveillance, les SLA, les incidents, la reprise après sinistre et, si applicable, l'exploitation des systèmes IA.

### 6.1 Gestion opérationnelle, actifs et configuration

- **Correctifs (*patching*) et mises à niveau multi-environnements** : politique de fenêtres et de cadence sur `dev`, `test`, `staging` et `prod` (correctifs sécurité urgents avec validation, *rollback* et preuves ; suivi des fins de vie OS/runtimes/bases).
- **Accueil et départ des utilisateurs (*Onboarding / Offboarding*)** : `[À compléter : provisionnement automatisé via IdP/SSO, revues périodiques d'accès, révocation immédiate.]`
- **Gestion des actifs TI (ITAM) et de configuration (CMDB)** : suivi du cycle de vie matériel/licences (5 phases *Plan → Procure → Integrate → Maintain → Retire*, conformité ISO 19770), inventaire des **CIs** dans la CMDB ITIL, prévention de la dérive de configuration (*Operations as code*) et planification de la capacité opérationnelle (astreinte, quotas, capacité de soutien en pics saisonniers).
- **Boucle post-lancement (*Ownership & Accountability*)** : revue périodique comparant résultats opérationnels et métier réels aux hypothèses de départ (§1.4) et aux OKRs (§1.2) pour affiner standards et *runbooks*.

### 6.2 Outils de gestion des versions et mises à niveau

| Outil / Service | Rôle opérationnel (versions, *feature flags*, promotion, *rollback*) | Environnements couverts | Équipe propriétaire |
|---|---|---|---|
| `[À compléter : ex. Pipeline CD, CodeDeploy, ArgoCD, gestionnaire feature flags]` | `[À compléter : changements incrémentaux et réversibles]` | `[Dev / QA / Staging / Prod]` | `[DevOps / Plateforme]` |

### 6.3 Outils de gestion d'infrastructure, CloudOps et AIOps

| Pilier / Volet | Outils et services retenus | Responsable | Garde-fou automatisé |
|---|---|---|---|
| **CloudOps 1 — Gouvernance** | `[ex. AWS Organizations / Control Tower, Azure Management Groups, GCP Resource Manager]` | `[CloudOps]` | `[Politiques multi-comptes, revues Well-Architected]` |
| **CloudOps 2 — Conformité** | `[ex. AWS Config, Azure Policy, GCP Security Command Center]` | `[Sécurité]` | `[Détection dérive, remédiation auto, preuves audit]` |
| **CloudOps 3 — Provisionnement** | `[IaC + Service Catalog]` | `[Plateforme]` | `[Gabarits conformes versionnés]` |
| **CloudOps 4 — Observabilité** | `[ex. CloudWatch, Azure Monitor, GCP Operations, OpenTelemetry]` | `[SRE]` | `[Tableaux de bord et alertes SLO]` |
| **CloudOps 5 — Opérations centralisées** | `[ex. Systems Manager, Azure Automation, ITSM/ITIL]` | `[Exploitation]` | `[Patching, inventaire, gestion changements]` |
| **CloudOps 6 — Gestion des coûts** | `[ex. Cost Explorer, Budgets, Cost Anomaly Detection]` | `[FinOps]` | `[Alertes 50 %/80 %, tagging obligatoire]` |

- **AIOps** *(optionnel, bâti sur CloudOps)* : `[À compléter si activé — cas d'usage retenus parmi : alert correlation, anomaly detection, incident summarization, probable cause analysis, noise reduction, runbook recommendation, change-impact analysis ; qualité/confidentialité télémétrie, masquage logs/prompts, remédiation bas risque automatisée et haut risque sous approbation humaine.]`

### 6.4 Surveillance, alertes et tableau de bord opérationnel

> **Consigne** : Concevoir l'**observabilité** avant la production (corrélation *metrics, logs, traces, events, deployments* et résultats d'affaires via *correlation IDs*). Combattre l'*alert fatigue* : toute alerte doit correspondre à un impact client/SLO et à une action définie. Surveiller également le système de surveillance lui-même.

| Couche de surveillance | Signaux / SLIs suivis (`MET-xx`) | Outils et tableau de bord | Seuils d'alerte et routage | Rétention |
|---|---|---|---|---|
| **1. Infrastructure** | CPU, mémoire, réseau, disque (IOPS/débit), quotas | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| **2. Application et affaires** | Latence p50/p95/p99, erreurs 4XX/5XX, *throttling*, traces distribuées, taux succès métier, surveillance active & passive | `[À compléter — noter CloudTrail vs access logs API Gateway]` | `[À compléter]` | `[À compléter]` |
| **3. Plateforme et données** | Caches (*hit ratio*, évictions), BD (lag, verrous), conteneurs, files (*queue depth*), *Data Observability* (fraîcheur, schéma, lignage) | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| **4. Journaux centralisés et ITOA** | Agrégation temps réel, pipeline analytique ITOA | `[À compléter]` | `[États OK / In alarm / Insufficient data]` | `[ex. 90–180 jours]` |
| **5. Sécurité et FinOps** | *VPC Flow Logs*, WAF, IDS/IPS, accès privilégiés, données sensibles, anomalies de coûts | `[À compléter]` | `[Escalade SOC / FinOps]` | `[Selon conformité]` |

### 6.5 Soutien en production, SLA et gestion des incidents

- **Modèle de soutien et engagements SLA/SLO** : niveaux `[N1 / N2 / N3]`, couverture `[heures d'affaires / 24/7]`, politique de gestion des ***error budgets*** (freiner les changements risqués si le budget d'erreur s'épuise), contacts et escalade fournisseurs.

#### Matrice indicative de sévérité d'incident (adaptable selon contrat)

| Sévérité | Critère d'impact client | Délai de réponse cible | Couverture | Escalade et communication |
|---|---|---|---|---|
| **Sev1 (Critique)** | Service principal indisponible ou incident sécurité majeur | `[ex. 15 min]` | `[24/7]` | `[Salle de crise, direction, clients]` |
| **Sev2 (Élevé)** | Fonction importante dégradée sans contournement simple | `[ex. 24 h ouvrables ou 6 h 24/7]` | `[À compléter]` | `[Gestionnaire d'incident, produit]` |
| **Sev3 (Moyen)** | Dégradation mineure ou capacité à traiter sous quelques jours | `[ex. 72 h ouvrables]` | `[Heures d'affaires]` | `[Équipe produit / SRE]` |
| **Sev4 (Bas)** | Action préventive (ex. certificat expirant dans 2 semaines) | `[ex. 1 semaine ouvrable]` | `[Heures d'affaires]` | `[Billet planifié]` |
| **Sev5 (Notification)** | Information opérationnelle (ex. déploiement réussi) | `Aucune escalade` | `Automatisée` | `[Journal / canal info]` |

- **Processus d'incident, RCA et registre des *runbooks*** : priorité au rétablissement du service client d'abord, puis **RCA** (méthode *Five Whys* sans blâme) et mise à jour des *runbooks* en code.
  - Liens *runbooks* standards : `[URL]` · *Runbooks* incidents sécurité : `[URL]` · `[PROFIL : MODERNISATION LEGACY]` ***Runbooks* triple-état (ancien, nouveau et hybride temporaire)** : `[URL]`.

### 6.6 Reprise après sinistre et continuité des affaires

| Volet DR / BCP | Spécification retenue |
|---|---|
| **Stratégie DR retenue** | `[Backup and Restore ; Pilot Light ; Warm Standby ; Multi-Site (Active-Active / Active-Passive)]` *(renvoi ADR-xxx)* |
| **Cibles RTO / RPO par niveau de priorité BIA** | `[Niveau 1 : RTO = X, RPO = Y ; Niveau 2 : ...]` *(RTO inclut détection, décision, restauration, validation, bascule DNS et communication)* |
| **Déclencheurs et autorité de bascule** | `[À compléter : critères précis de déclenchement et personne/rôle autorisé à décider la bascule et le failback]` |
| **Plan de continuité des affaires (BCP)** | `[À compléter : procédures manuelles ou canaux de secours maintenant les opérations essentielles pendant la perturbation]` |
| **Calendrier des exercices DR et *failback*** | `[À compléter : fréquence des tests de restauration automatisés, game days et tests de retour à la normale]` |

#### Liste de contrôle des 7 meilleures pratiques DR

- [ ] Ordre de reprise priorisé selon l'impact d'affaires (BIA).
- [ ] Points de reprise protégés, chiffrés et immuables hors compte et hors région.
- [ ] Inventaire des **dépendances cachées** vérifié (licences, certificats, DNS, IdP, clés KMS, secrets, API tierces, réseau, quotas).
- [ ] Capacité de l'environnement de reprise validée dans le RTO (incluant vitesse de *scale-up*).
- [ ] Tests couvrant la restauration technique **et** des transactions métier de bout en bout.
- [ ] Exercices *game days* et *controlled fault injection* planifiés avec *stop conditions*.
- [ ] Surveillance continue de la préparation (lag de réplication, succès sauvegardes/restaurations, dérive, quotas, justificatifs).

---

### 6.7 Exploitation des solutions IA et critères de retrait

> **`[PROFIL : GENAI / AGENTIC AI]`**
> **Consigne** : Exploiter la solution IA comme un workflow de production imputable, en suivant un tableau de bord équilibré (**valeur d'affaires + qualité + risque** — ne jamais optimiser le taux d'automatisation isolément) et en vérifiant l'état final réel dans le système métier cible.

- **Propriétaire opérationnel nommé** : `[À compléter : nom, rôle et astreinte]`
- **Liens opérationnels IA** : Tableaux de bord doubles (techniques + comportementaux) `[URL]` · *Runbooks* IA (bascule modèle, *rollback* prompt/politique/index RAG, panne *tool gateway*, escalade HITL, désactivation sûre d'agent) `[URL]` · Procédure d'incident et RCA agentique `[URL]` · Registre des agents `[URL]`.

#### Tableau des 8 métriques opérationnelles IA obligatoires (segmentées par version de *release*)

| ID (`MET-xx`) | Métrique opérationnelle IA | Cible / SLO | Seuil d'alerte / Dérive | Source / Tableau de bord | Action corrective / Runbook |
|---|---|---|---|---|---|
| `MET-AI-01` | **Taux de succès de tâche de bout en bout** *(vérifié dans le système cible)* | `[À compléter : ≥ X %]` | `[< Y %]` | `[URL]` | `[Investigation RCA / rollback]` |
| `MET-AI-02` | **Qualité de la récupération (*Retrieval quality*)** *(pertinence, fraîcheur, citations, filtres ACL)* | `[À compléter]` | `[À compléter]` | `[URL]` | `[Réindexation / rollback index Blue-Green]` |
| `MET-AI-03` | **Échecs d'appels d'outils (*Tool-call failures*)** *(incluant timeouts et taux de doublons = 0)* | `[< X %]` | `[> Y %]` | `[URL]` | `[Circuit breaker / vérification contrat outil]` |
| `MET-AI-04` | **Escalades humaines (*Human escalations*)** *(et taux de correction / override manuel + délai HITL)* | `[Plage cible]` | `[Pic / dérive]` | `[URL]` | `[Revue politique / enrichissement contexte]` |
| `MET-AI-05` | **Latence des modèles et des outils** *(TTFT, p95/p99 par étape, temps d'achèvement de tâche)* | `[Selon §2.5]` | `[> seuil p95]` | `[URL]` | `[Model routing / cache / limites étapes]` |
| `MET-AI-06` | **Coût par tâche complétée (*Cost per completed task*)** *(incluant jetons, RAG, outils, HITL)* | `[≤ X $]` | `[+20 % vs base]` | `[FinOps IA]` | `[Quotas / compaction / right-sizing modèle]` |
| `MET-AI-07` | **Violations de politiques (*Policy violations*)** *(refus guardrails, accès non autorisés, prompt injection)* | `[0 critique]` | `[Toute critique]` | `[Audit IA]` | `[Confinement immédiat / kill switch]` |
| `MET-AI-08` | **Résultats d'évaluations continues (*Evaluation results*)** *(ancrage, exactitude, régression, santé données)* | `[≥ seuil]` | `[Baisse > X %]` | `[Eval Service]` | `[Blocage promotion / rollback]` |

#### Critères de suspension (*Kill / Pause Switch*) et de retrait de modèles ou d'agents

| Condition déclenchante | Action immédiate | Critères et procédure de retrait définitif (*Model / Agent Retirement*) | Approbateur |
|---|---|---|---|
| **Dérive persistante de qualité ou d'ancrage** | `[Bascule mode assistif / recommandation seule]` | `[Remplacement validé ou retour au workflow déterministe]` | `[Business + Technical Owner]` |
| **Violation critique de sécurité, confidentialité ou politique** | `[Suspension immédiate (kill switch) + gel mémoire]` | `[RCA complète, purge données/mémoire compromises, nouvelle évaluation ou retrait]` | `[Risk + Security Owner]` |
| **Dépassement durable de coût ou fin d'utilité métier** | `[Plafonnement quota / réduction portée]` | `[Archivage preuves d'audit, révocation identités workload/outils, mise à jour registre d'agents]` | `[Business + Operations Owner]` |
| **Dépréciation ou fin de vie d'un modèle / fournisseur** | `[Bascule vers modèle de repli via Model Gateway]` | `[Suite d'évaluation complète sur le modèle successeur et retrait de l'ancien endpoint]` | `[Technical Owner]` |

---

## 7. Annexes et registre de preuves

> **Consigne** : Rassembler ici les preuves qui étayent les choix d'architecture (enjeux ouverts, POCs, comparaisons d'outils, approvisionnement RFx, preuves IA, glossaire). Conformément à la documentation en couches, conserver les artefacts volumineux ou volatils dans leurs dépôts contrôlés et pointer ici vers leur **version approuvée**.

### 7.1 Annexe A.1 Enjeux ouverts, risques et risque résiduel

#### Journal des enjeux ouverts

| ID | Description de l'enjeu ouvert | Impact architectural | Propriétaire | Échéance cible | Statut |
|---|---|---|---|---|---|
| `ISS-01` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` | `[Ouvert ; En cours ; Résolu]` |

#### Registre des risques et du risque résiduel

> **Consigne** : Après application des contrôles, consigner explicitement le **risque résiduel** et son propriétaire. Si le risque résiduel demeure inacceptable (notamment pour un système Agentic AI), réduire l'autonomie, restreindre la portée, renforcer les contrôles ou demeurer en mode assistif.

| ID | Risque | Probabilité × Impact | Stratégie d'atténuation et plan de contingence | Risque résiduel accepté | Propriétaire | ADR / Preuve liée |
|---|---|---|---|---|---|---|
| `RSK-01` | `[À compléter : incl. risques migration / hybride / multi-cloud / IA]` | `[Élevée × Majeur]` | `[À compléter]` | `[Faible / Modéré — accepté par ...]` | `[À compléter]` | `[ADR-xxx]` |

---

### 7.2 Annexe A.2 Preuves de concept et évaluations d'architecture

> **Consigne** : Distinguer **POC** (cycle court, revue interne d'experts sur un sous-ensemble critique ou difficile pour valider la pile) et **Prototype** (démonstration client pour le financement) — **les deux sont non prêts pour la production**. Définir impérativement la question, la mesure de succès, la limite de temps (*timebox*) et la décision de sortie **avant** de bâtir pour empêcher toute dérive vers une production non soutenue.

| ID | Type (`POC` / `Prototype` / `Étude de marché` / `FDE Proof of Value`) | Question d'architecture ou risque testé | Mesure de succès et *timebox* | Résultats mesurés et impact sur la conception | Décision de sortie et technologie retenue | Lien rapport / code |
|---|---|---|---|---|---|---|
| `POC-01` | `[POC]` | `[À compléter]` | `[Critère chiffré ; durée max X sem.]` | `[À compléter : benchmarks, latence, précision retrieval/outils]` | `[Retenu / Écarté ; destruction env. POC le AAAA-MM-JJ]` | `[URL]` |

---

### 7.3 Annexe A.3 Comparaisons d'outils et arbitrage Build vs Buy

> **Consigne** : Utiliser une grille pondérée cohérente. Pour un arbitrage **Build vs Buy / SaaS**, comparer le coût global complet : abonnement, personnalisation, intégration, identité, migration de données, soutien, mises à niveau, licences et **coûts de sortie (*exit costs*)**. Ne jamais retenir une technologie uniquement pour sa nouveauté.

| Critère pondéré | Poids | Option A : `[Nom]` | Option B : `[Nom]` | Option C : `[Build interne]` | Observations / Preuves |
|---|---|---|---|---|---|
| **Adéquation fonctionnelle et personnalisation** | `[%]` | `[Note /5]` | `[Note /5]` | `[Note /5]` | `[À compléter]` |
| **NFRs (performance, fiabilité, scalabilité, opérabilité)** | `[%]` | `[Note /5]` | `[Note /5]` | `[Note /5]` | `[À compléter]` |
| **Sécurité, conformité, résidence des données** | `[%]` | `[Note /5]` | `[Note /5]` | `[Note /5]` | `[À compléter]` |
| **TCO complet et coûts de sortie (*exit costs*)** | `[%]` | `[Note /5]` | `[Note /5]` | `[Note /5]` | `[À compléter]` |
| **Portabilité, maturité et écosystème** | `[%]` | `[Note /5]` | `[Note /5]` | `[Note /5]` | `[À compléter]` |
| **Score pondéré total et ADR liée** | `100 %` | `[Total]` | `[Total]` | `[Total]` | `[ADR-xxx]` |

---

### 7.4 Annexe A.4 Fournisseurs, partenaires et approvisionnement IT RFx

> **Consigne** : Recenser les fournisseurs et partenaires clés retenus et structurer tout processus d'approvisionnement (**RFI**, **RFP**, **RFQ**) de manière uniforme afin d'évaluer les fournisseurs équitablement. Exiger des preuves concrètes de sécurité, fiabilité, coût et opérabilité au-delà d'une démonstration ou d'un *benchmark* marketing.

#### Inventaire des fournisseurs et partenaires clés

| Fournisseur / Partenaire | Rôle ou composant fourni | Contrat et engagements SLA | Contact technique et d'escalade | Échéance et plan de réversibilité |
|---|---|---|---|---|
| `[À compléter : ex. Fournisseur cloud, SaaS, modèle IA, transporteur]` | `[À compléter]` | `[Référence contrat / SLA]` | `[Nom, courriel, chemin d'escalade]` | `[Date renouvellement ; stratégie de sortie]` |

#### Cadre de sélection RFx

| Type de document | Quand l'utiliser | Objectif principal | Livrable attendu du fournisseur |
|---|---|---|---|
| **RFI** (*Request for Information*) | En amont, avant le choix de l'approche | Explorer le marché, comparer les capacités dans un format uniforme et présélectionner des fournisseurs | Capacités fonctionnelles, intégration, UX, maturité |
| **RFP** (*Request for Proposal*) | Après un RFI ou directement sur besoins définis | Comparer des approches de solution par rapport à des résultats d'affaires, critères et exigences contractuelles | Architecture proposée, approche de migration, échéancier, contrôles, soutien, TCO |
| **RFQ** (*Request for Quotation*) | Exigences suffisamment normalisées | Comparer prix et conditions commerciales pour attribuer le contrat | Soumission tarifaire mensuelle/annuelle, remises d'engagement, services inclus (support, surveillance, sécurité) |

#### Liste de contrôle des 8 contributions de l'architecte au processus RFP (acheteur ou soumissionnaire)

- [ ] **1. Compréhension des exigences** : exigences d'affaires et techniques (amélioration, migration cloud, intégration, conformité) et découverte des freins réels d'adoption.
- [ ] **2. Conception préliminaire de la solution** : technologies, infrastructure, intégration aux systèmes existants (ex. ERP/CRM) et **stratégie/plan de migration de données** minimisant l'interruption d'affaires.
- [ ] **3. Contribution collaborative interfonctionnelle** : alignement avec analystes d'affaires, chefs de projet, responsables techniques, **équipe juridique et conformité** (exigences légales et gestion des données).
- [ ] **4. Estimation des ressources** : matériel, logiciels, services infonuagiques et heures de personnel réalistes.
- [ ] **5. Évaluation des risques** : risques techniques, de migration, de conformité et stratégies d'atténuation.
- [ ] **6. Documentation technique** : architecture proposée, stratégie de données, mesures de sécurité, feuille de route d'implantation, scalabilité et modèle de soutien post-déploiement.
- [ ] **7. Stratégie de tarification et TCO** : collaboration avec les finances (abonnements, personnalisation, transfert de données, formation, coûts de sortie).
- [ ] **8. Présentation et défense technique** : soutenance devant les décideurs expliquant bénéfices, contraintes, compromis et implications pratiques.

#### Grille d'évaluation RFx étendue pour l'IA générative et agentique (`[PROFIL : GENAI / AGENTIC AI]`)

> **Consigne** : Ne jamais évaluer un fournisseur IA sur la seule qualité du modèle ou d'une démonstration. Exiger une réponse documentée et vérifiable sur chacun des **12 critères** suivants :

| # | Critère RFx spécifique GenAI / Agentic AI | Exigence du projet | Réponse / Preuve fournisseur | Évaluation |
|---|---|---|---|---|
| 1 | **Utilisation et rétention des données** *(non-réentraînement, purge, confidentialité)* | `[À compléter]` | `[À compléter]` | `[Conforme ; Écart]` |
| 2 | **Disponibilité des modèles et des régions** *(résidence des données, failover)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 3 | **Isolation des identités et des locataires** *(multi-tenant, chiffrement, clés KMS)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 4 | **Contrôles d'autorisation des outils** *(moindre privilège, allowlists, MCP/A2A)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 5 | **Approbation humaine (HITL)** *(workflows de validation, preuves présentées)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 6 | **Méthodes d'évaluation** *(jeux de tests, régression, qualité récupération/actions)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 7 | **Preuves d'audit** *(traces immuables, versions modèle/prompt/politique, export)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 8 | **Portabilité** *(abstraction modèle, formats ouverts, anti-verrouillage)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 9 | **Unités de tarification** *(jetons, requêtes, contexte, outils, capacité dédiée)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 10 | **Limites de service** *(quotas, débits, fenêtres de contexte, throttling)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 11 | **Réponse aux incidents** *(délais, confinement, notification de brèche, SLA)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |
| 12 | **Soutien à la sortie (*Exit support*)** *(export données/artefacts, purge certifiée, réversibilité)* | `[À compléter]` | `[À compléter]` | `[À compléter]` |

---

### 7.5 Annexe A.5 Registre des preuves IA

> **`[PROFIL : GENAI / AGENTIC AI]`**
> **Consigne** : Conserver ces 9 familles d'artefacts évolutifs dans des dépôts contrôlés sous gestion de versions et référencer ici la **version approuvée** liée au *Release Manifest* courant (§5.8).

| ID (`EVD-xx`) | Catégorie de preuve IA | Version approuvée | Dépôt contrôlé (URL) | Propriétaire | Date de dernière validation |
|---|---|---|---|---|---|
| `EVD-01` | **Évaluations de modèles (*Model evaluations*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-02` | **Versions des *prompts* et politiques (*Prompt & policy versions*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-03` | **Résultats de tests de récupération (*Retrieval test results*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-04` | **Contrats d'outils (*Tool contracts* — schémas, MCP, A2A, *Agent Cards*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-05` | **Fiches de modèles (*Model cards*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-06` | **Lignage des données (*Data lineage*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-07` | **Preuves du modèle de menaces (*Threat model evidence*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-08` | **Constats d'équipe rouge (*Red team findings*)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |
| `EVD-09` | **Matrices d'approbation (*Approval matrices* et registre HITL)** | `[vX.Y]` | `[URL]` | `[À compléter]` | `[AAAA-MM-JJ]` |

---

### 7.6 Annexe A.6 Glossaire, langage ubiquitaire et références croisées

#### Glossaire métier (*Ubiquitous Language*) et sigles clés

| Terme / Sigle | Définition retenue dans le projet |
|---|---|
| **ADR** | *Architecture Decision Record* — enregistrement immuable d'une décision d'architecture (remplacé par une nouvelle ADR en cas d'évolution). |
| **A2A / MCP** | *Agent2Agent* (collaboration inter-agents) / *Model Context Protocol* (intégration normalisée d'outils et de contexte). |
| **AI-DLC / SDLC** | *AI-Driven Development Life Cycle* / *Software Development Life Cycle*. |
| **ARB** | *Architecture Review Board* — comité de revue et d'approbation d'architecture. |
| **HITL** | *Human-in-the-Loop* — validation, supervision ou approbation humaine intégrée au flux. |
| **NFR / SLI / SLO / SLA** | *Non-Functional Requirement* / *Service-Level Indicator* / *Objective* / *Agreement*. |
| **RTO / RPO** | *Recovery Time Objective* (délai max de rétablissement) / *Recovery Point Objective* (perte de données tolérée en temps). |
| `[À compléter : termes métier DDD]` | `[Définition partagée affaires et ingénierie]` |

#### Fiche de conception par application migrée (`[PROFIL : MIGRATION CLOUD]` `[PROFIL : MODERNISATION LEGACY]`)

> **Consigne** : En programme de migration multi-applications, lier pour chaque application sa fiche détaillée couvrant les **9 rubriques** suivantes : (1) migration des comptes utilisateurs, (2) configuration réseau, (3) listes de contrôle d'accès (ACL), (4) détails d'hébergement, (5) exigences de sauvegarde, (6) licences, (7) protocoles de surveillance, (8) mesures de sécurité, (9) maintenance et *patching* (`[À compléter : URL du dossier de fiches applicatives]`).

---

## 8. Gouvernance du cycle de vie du SAD et listes de contrôle

### 8.1 Cycle de vie du SAD et intégration au workflow d'ingénierie

> **Consigne** : Maintenir le SAD dans le workflow d'ingénierie (dépôt Git versionné, propriétaire désigné, revue ARB pour tout changement significatif, mise à jour conjointe des diagrammes et liens de traçabilité dans le même processus de livraison) afin que le **système déployé**, les **décisions approuvées** et la **documentation** ne dérivent jamais en trois versions divergentes de la vérité.

#### Les 7 phases du cycle de vie du SAD (`D14`)

```mermaid
flowchart LR
    P1["1. Initiation"]
    P2["2. Collecte d'exigences"]
    P3["3. Rédaction"]
    P4["4. Revue et rétroaction"]
    P5["5. Finalisation"]
    P6["6. Implantation"]
    P7["7. Maintenance continue"]

    P1 --> P2
    P2 --> P3
    P3 --> P4
    P4 --> P5
    P5 --> P6
    P6 --> P7
    P7 -.->|"Évolution métier, techno ou conformité"| P2
```

| Phase | Objectif principal | Sections SAD visées | Porte de sortie / Validation | Responsable |
|---|---|---|---|---|
| **1. Initiation** | Reconnaître le besoin, cadrer objectifs, profils et portée initiale | §0, §1.1–§1.3 | Mandat et propriétaire confirmés | `[Solutions Architect]` |
| **2. Collecte d'exigences** | Recueillir exigences fonctionnelles, NFRs, contraintes, dépendances et parties prenantes | §1.4–§1.6, §2 | Validation parties prenantes et produit | `[BA / Architecte]` |
| **3. Rédaction** | Élaborer vues conceptuelle et techniques, ADRs, livraison, exploitation et preuves | §3 à §7 | Ébauche complète auto-vérifiée | `[Solutions Architect]` |
| **4. Revue et rétroaction** | Partager avec affaires, sécurité, livraison, SRE, SSAs et ARB ; consigner le **procès-verbal écrit immédiat** (décisions, risques non résolus, propriétaire, date) | Toutes | Commentaires tracés et résolus | `[Parties prenantes / ARB]` |
| **5. Finalisation** | Intégrer les retours, figer la référence approuvée (*baseline*) et signer §0.1 | §0.1, ADRs | Approbation formelle enregistrée | `[Approbateurs §0.1]` |
| **6. Implantation** | Guider la construction, les tests, la migration et la bascule sans dérive | §4, §5 | Conformité vérifiée aux portes CI/CD | `[Ingénierie / PM]` |
| **7. Maintenance** | Mettre à jour à chaque changement technologique, d'affaires, réglementaire ou d'autonomie IA | Toutes + ADRs | Version incrémentée à chaque *release* majeure | `[Propriétaire SAD]` |

---

### 8.2 Workflow de rédaction assisté par IA générative et gouvernance HITL

> **Consigne** : L'IA générative accélère la rédaction (résumé d'exigences, organisation de notes d'atelier, comparaison état actuel/cible, descriptions de diagrammes, détection de sections manquantes, questions de revue), mais **soutient le jugement de l'architecte sans jamais le remplacer**. Appliquer le cycle critique *Ask → Verify → Build → Explain → Apply*.

#### Workflow gouverné HITL (`D15`)

```mermaid
flowchart LR
    IN["Sources approuvées - Exigences, ADRs, normes, inventaires, preuves"]
    DRAFT["Assistance IA approuvée - Ébauche, traçabilité, détection lacunes"]
    ARCH["Validation architecte - Faits, hypothèses, compromis, décisions"]
    REV["Revue parties prenantes - Affaires, Sécurité, Livraison, Exploitation"]
    PUB["Approbation HITL, publication versionnée et piste d'audit"]
    FB["Rétroaction livraison et exploitation"]

    IN --> DRAFT
    DRAFT --> ARCH
    ARCH --> REV
    REV --> PUB
    PUB --> FB
    FB --> IN
```

#### Liste de contrôle obligatoire de gouvernance HITL (pour tout SAD assisté par IA)

- [ ] **Accès restreint aux dépôts approuvés uniquement** et utilisation exclusive de modèles/outils IA autorisés par l'organisation.
- [ ] **Zéro fuite de données sensibles** : aucune donnée client confidentielle, aucun justificatif d'identité (*credentials*), aucun dossier réglementé ni plan propriétaire envoyé à un modèle ou service non approuvé.
- [ ] **Entrées autoritaires uniquement** : l'assistant travaille à partir d'exigences approuvées, d'ADRs, de normes, d'inventaires et de preuves opérationnelles.
- [ ] **Exigence de citation et gestion de l'incertitude** : toute affirmation sans source autoritaire citée est traitée comme une **question à vérifier par l'architecte**, jamais comme un fait.
- [ ] **Garde-fou contre la fluidité textuelle** : ne jamais considérer un texte fluide et bien rédigé comme une preuve d'exactitude technique ou de conformité.
- [ ] **Traçabilité modèle et *prompt*** : le modèle et le *prompt* utilisés pour les ébauches substantielles sont consignés ci-dessous lorsque la gouvernance l'exige.
- [ ] **Vérification des diagrammes et approbation humaine** : tous les diagrammes sont vérifiés contre la conception déployée ; l'approbateur humain et la piste d'audit des révisions sont conservés.

#### Journal de traçabilité d'assistance IA *(remplir si l'IA a contribué à la rédaction)*

| Section rédigée / mise à jour | Modèle / Outil approuvé et *prompt* (réf.) | Sources autoritaires fournies | Vérifications factuelles par l'architecte | Approbateur humain | Date |
|---|---|---|---|---|---|
| `[À compléter ou S. O.]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[À compléter]` | `[AAAA-MM-JJ]` |

---

### 8.3 Liste de contrôle normative GenAI, Agentic AI et modernisation

> **`[PROFIL : GENAI / AGENTIC AI]` `[PROFIL : MODERNISATION LEGACY]`**
> **Consigne** : Liste de contrôle exhaustive couvrant les 6 domaines de documentation (profondeur adaptée au risque d'affaires, à la sensibilité des données, au niveau d'autonomie et au cadre réglementaire).

| Domaine de documentation | Ce que le SAD doit consigner | Pourquoi c'est essentiel | Section SAD | Preuve / Lien |
|---|---|---|---|---|
| **1. Objectif d'affaires et autonomie** | Objectif utilisateur, critères de succès, actions permises, **actions interdites**, paliers de risque et frontières d'approbation humaine (HITL) | Relie le comportement de l'agent à un résultat d'affaires mesurable et à un propriétaire décisionnel imputable | §1.2–§1.3, §2.4, §3.2 | `[ADR / §7.5]` |
| **2. Modèles et instructions** | Modèles approuvés, règles de routage, versions des *prompts* ou instructions, **sorties structurées** et comportement de repli (*fallback*) | Rend traçables les changements de comportement lors des mises à jour de modèles ou d'instructions | §4.2.2, §5.8 | `[EVD-02, EVD-05]` |
| **3. Connaissances, contexte et mémoire** | Sources faisant autorité, filtres de récupération, fraîcheur, **citations**, types de mémoire, règles de rétention et de suppression | Empêche un contexte périmé, non autorisé ou excessif d'influencer les décisions | §4.3.3 | `[EVD-03, EVD-06]` |
| **4. Outils, *skills* et protocoles** | Catalogue des outils et *skills*, schémas, permissions, interfaces **MCP** ou **A2A** (si utilisées), idempotence et gestion des erreurs | Montre comment l'agent peut modifier les systèmes d'entreprise et où les contrôles sont appliqués | §4.4.2 | `[EVD-04]` |
| **5. Évaluation et exploitation** | Jeux de données d'évaluation, seuils de qualité, traces, métriques de coût et de latence, réponse aux incidents, *rollback* et propriété | Fournit la preuve que le système peut être testé, surveillé, rétabli et amélioré | §5.2, §5.8, §6.7 | `[EVD-01, EVD-08]` |
| **6. Modernisation et transition** | États actuel, transitoire et cible ; disposition par capacité ; frontières de coexistence ; systèmes faisant autorité ; vagues de migration ; critères de validation, *rollback* et mise hors service (*decommissioning*) | Relie les décisions de modernisation à une livraison contrôlée sans perdre le comportement critique ni reconduire la dette technique | §4.2.5, §5.3, §5.5, §5.7 | `[Plan vagues / ADR]` |

#### Validation des 6 domaines avant approbation

- [ ] **Domaine 1** vérifié : objectif, critères de succès, actions permises et interdites, paliers de risque, HITL et propriétaire imputable documentés.
- [ ] **Domaine 2** vérifié : modèles approuvés, routage, versions de *prompts*/instructions, sorties structurées et *fallback* documentés.
- [ ] **Domaine 3** vérifié : sources autoritaires, filtres ACL, fraîcheur, citations, types de mémoire, rétention et suppression documentés.
- [ ] **Domaine 4** vérifié : catalogue d'outils/*skills*, schémas, permissions, MCP/A2A, idempotence et gestion d'erreurs documentés.
- [ ] **Domaine 5** vérifié : jeux d'évaluation, seuils, traces, coût/latence, incidents, *rollback* et propriété documentés.
- [ ] **Domaine 6** vérifié : états actuel/transitoire/cible, disposition, coexistence, autorité, vagues, validation, *rollback* et *decommissioning* documentés.

---

### 8.4 Listes de contrôle finales de revue d'architecture

> **Consigne** : Exécuter les blocs applicables avant la signature finale (§0.1) et à chaque évolution majeure (notamment tout ajout d'outil ou d'autonomie sur un agent IA).

#### A. Porte de qualité générale et contrôle « Zéro anti-patron »

- [ ] Toutes les vues cochées en §0.3 sont cohérentes entre elles et reliées aux exigences (`REQ`), NFRs, ADRs, risques (`RSK`/`THR`), preuves de test (`TST`) et mesures opérationnelles (`MET`).
- [ ] **Zéro anti-patron classique ou Cloud-Native non justifié** : aucun *scaling* manuel réactif, automatisation présente, aucun serveur pérenne ni IP/DNS codé en dur, aucun monolithe ou service fortement couplé sans justification, aucune application liée au serveur local, aucune base unique forcée sur tous les workloads, aucun SPOF, contenu statique mis en cache (CDN), surveillance/journalisation actives, tests complets, coûts pris en compte, moindre privilège respecté (zéro accès excessif), **aucun accès direct d'un modèle IA aux outils/BD sans *control plane***.
- [ ] Si Serverless retenu : 14 considérations vérifiées (granularité, *statelessness*, événements, *cold starts/SnapStart*, scalabilité, limites durée/mémoire/concurrence, traces, sécurité, coûts, persistance, dépendances, tests locaux, services gérés, conformité) ; si EDA retenu : 5 défis vérifiés (idempotence, DLQ, ordonnancement, suivi, *Schema Registry*).

#### B. `[PROFIL : GENAI / AGENTIC AI]` Liste de contrôle Well-Architected Agentic AI (14 points / 7 domaines) et anti-patrons IA

> **Règle de révision** : Réexécuter cette liste chaque fois qu'un agent reçoit de nouveaux outils ou davantage d'autonomie.

- [ ] **1. Adéquation métier (*Business fit*)** : (1) besoin réel d'un agent confirmé face à l'automatisation/recherche/workflow classique ; (2) succès mesurable défini (valeur, qualité, réduction de risque).
- [ ] **2. Autonomie (*Autonomy*)** : (3) actions cartographiées (recommandation seule / auto / approbation / bloquées) ; (4) frontières appliquées hors du *prompt* (services/workflow).
- [ ] **3. Contexte (*Context*)** : (5) sources approuvées avec métadonnées, fraîcheur, filtrage permissions et références sources ; (6) qualité de récupération testée (contexte périmé, manquant, contradictoire).
- [ ] **4. Mémoire (*Memory*)** : (7) séparation état de session, mémoire long terme, résumés et systèmes faisant autorité ; (8) règles de rétention, accès, chiffrement, révision et suppression.
- [ ] **5. Outils (*Tools*)** : (9) chaque outil gouverné (propriétaire, schéma, permissions, validation, *rate limit*, erreurs, audit) ; (10) outils classés par risque (lecture seule, réversible, irréversible, financier, réglementé, impact client).
- [ ] **6. Sûreté (*Safety*)** : (11) *guardrails*, *watchdogs*, *checkpoints*, *rollback*/compensation, *fallback* et escalade en place ; (12) approbation humaine consignant preuves, identité du réviseur, horodatage, décision et action exécutée.
- [ ] **7. Exploitation (*Operations*)** : (13) visibilité production (tableaux de bord, traces, journaux, modèle/récupération/outils, coût, latence, violations) ; (14) cycle de vie et propriété complets (propriétaire, évaluation, mise en prod, *runbook*, budget et **plan de retrait**).
- [ ] **Zéro anti-patron agentique (8 contrôles)** : pas de *prompt-only agent*, pas de *one giant agent*, pas d'accès direct aux systèmes/BD, pas d'autonomie non bornée, pas de mémoire non gouvernée, pas d'absence de boucle d'évaluation, pas de débat multi-agents non contrôlé, pas de prolifération d'agents (*agent sprawl*).

#### C. Validation de l'architecture de données et Big Data (7 axes avec preuves)

- [ ] **1. Sécurité** : classification, moindre privilège, identité centralisée, TLS/KMS, accès humain minimal en prod, audit.
- [ ] **2. Gouvernance et qualité** : catalogue, propriétaires, profilage/validation automatisés et quarantaine, lignage bout en bout, rétention/suppression.
- [ ] **3. Fiabilité** : *checkpoints*, idempotence, réessais bornés, DLQ, rejeu, SLO de fraîcheur et tests réels de reprise.
- [ ] **4. Efficience de performance** : formats colonnaires (Parquet/ORC), partitionnement, compression, indexation, *clustering*, cache et isolation des charges.
- [ ] **5. Optimisation des coûts** : adéquation service/charge, découplage calcul/stockage, politiques de cycle de vie, allocation par domaine/produit.
- [ ] **6. Excellence opérationnelle** : pipelines, schémas, *data contracts*, permissions, catalogues et surveillance en code, *runbooks* à jour.
- [ ] **7. Préparation GenAI / Agentic AI** : conservation des 13 métadonnées de provenance/ACL sur documents/*chunks*/*embeddings*/index, permissions vérifiées pré-contexte, traçabilité complète.

