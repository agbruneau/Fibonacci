---
artifact_type: solution_architecture_document_spec
schema_version: "2027.1-final"
output_root: "docs/das/"
solution_metadata:
  solution_id: "[À_ENTRER: code_solution]"
  solution_name: "[À_ENTRER: nom_solution]"
  criticality_tier: "T1_CRITIQUE" # Valeurs : T1_CRITIQUE | T2_IMPORTANT | T3_STANDARD
  data_classification: "CONFIDENTIEL" # Valeurs : PUBLIC | INTERNE | CONFIDENTIEL | RESTREINT
  feature_flags:
    has_cognitive_components: true
    has_vector_or_agent_memory: true
    has_legacy_migration: true
    has_external_saas_or_third_party: true
workspace_sources:
  adr_dir: "docs/adr/"
  contracts_dir: "specs/"
  iac_dir: "infra/"
  code_roots: ["src/", "services/"]
---

# Spécification de Rédaction Agentique — Dossier d'Architecture de Solution (DAS 2027)

## Directives Système pour l'Agent Rédacteur (Antigravity)

1. **Enveloppe épistémique stricte** : Ne fabrique aucune métrique (latence, débit, RPO/RTO, coûts), aucun choix technologique ni aucune politique absente des sources du dépôt (`workspace_sources`). En cas d'information manquante, insère exclusivement l'une des sentinelles normalisées suivantes :
   - `[À_ENTRER: <description précise de la donnée attendue>]`
   - `[À_VALIDER: <rôle cible — ex. Sécurité, SRE, Affaires> | <hypothèse formulée>]`
   - `[ADR_REQUIS: <sujet architectural non tranché>]`
2. **Ancrage documentaire** : Référence systématiquement les chemins relatifs des fichiers sources inspectés dans le dépôt (contrats d'interface, modules IaC, ADR existants).
3. **Modélisation Diagrams-as-Code** : Proscris tout diagramme en art ASCII. Génère les vues statiques (C4 Niveaux 1, 2, 3 et Déploiement) en `C4-PlantUML` et les cinématiques ou machines à états en `Mermaid`.
4. **Style et densité** : Rédige en français technique précis, selon le principe de la pyramide inversée par section. Privilégie les tableaux normatifs aux longs développements narratifs. Sépare explicitement l'état cible de l'état transitoire.
5. **Protocole d'exécution** : Génère un fichier Markdown distinct par chapitre sous `output_root` en respectant l'ordre des vagues `V0 -> V1 -> V2 -> V3`. Ne rédige la section `0.2` (Synthèse exécutive) et l'annexe `A.2` (Traçabilité) qu'à l'issue de la `Vague 3`.

---

## Arborescence Cible et Contrats par Chapitre

### Fichier `INDEX.md` — Point d'Entrée et Assemblage
- **Vague** : V3 (clôture)
- **Activation** : Obligatoire
- **Livrable attendu** : Sommaire navigable vers chaque fichier du DAS, tableau récapitulatif des sentinelles ouvertes (`[À_ENTRER]`, `[À_VALIDER]`, `[ADR_REQUIS]`) extraites de l'ensemble des chapitres pour revue humaine.

---

### Fichier `00-gouvernance.md` — 0. Fiche de Décision, Gouvernance et Profil de Criticité
- **Vague** : V0 (sauf `0.2` générée en V3)
- **Activation** : Obligatoire
- **Format attendu** : Tableaux de métadonnées, matrice RACI et grille d'activation booléenne.
- **Structure normative** :
  - `0.1.` Fiche signalétique, statut d'approbation, propriétaires et historique des révisions Git
  - `0.2.` Synthèse exécutive *(générée en V3)* : décision sollicitée au comité, options évaluées, recommandation et risques résiduels majeurs
  - `0.3.` Parties prenantes et matrice RACI (distinguant explicitement l'imputabilité du *Build* et du *Run*)
  - `0.4.` Portée fonctionnelle/technique, hors-portée explicite et alignement sur l'architecture cible d'entreprise
  - `0.5.` Profil de criticité et activation modulaire (justification des sections activées ou omises selon `criticality_tier` et `feature_flags`)

---

### Fichier `01-contexte-moteurs.md` — 1. Contexte d'Affaires, Moteurs d'Architecture et Contraintes
- **Vague** : V0
- **Activation** : Obligatoire
- **Entrées requises** : Documents de cadrage, exigences métier, contraintes de conformité.
- **Format attendu** : Prose concise et tableau de scénarios de qualité mesurables (identifiés `QAS-01..N` pour traçabilité en `A.2`).
- **Structure normative** :
  - `1.1.` Problématique métier, capacités d'affaires visées et indicateurs de valeur (KPI / OKR)
  - `1.2.` Stratégie d'approvisionnement (*Build / Buy / Compose*) et contraintes organisationnelles (topologie d'équipes, budget, jalons)
  - `1.3.` Exigences fonctionnelles structurantes et invariants métier (`INV-01..N`)
  - `1.4.` Scénarios de qualité quantifiés (stimulus, contexte opérationnel, réponse mesurée : latence p95/p99, débit, SLO, RPO/RTO)
  - `1.5.` Contraintes réglementaires, normatives et de souveraineté (protection des renseignements personnels, résilience opérationnelle des tiers, gouvernance IA, localisation)
  - `1.6.` Hypothèses structurantes et dépendances externes critiques

---

### Fichier `02-contexte-c4.md` — 2. Vue Contextuelle et Frontières du Système (C4 — Niveau 1)
- **Vague** : V1 (prérequis aux autres fichiers de V1)
- **Activation** : Obligatoire
- **Format attendu** : Bloc `C4-PlantUML` (`C4_Context`), carte de contextes DDD et matrice des flux externes.
- **Structure normative** :
  - `2.1.` Diagramme de contexte système (acteurs humains, systèmes pairs, partenaires/SaaS, agents autonomes)
  - `2.2.` Cartographie des contextes bornés (*Context Map* DDD : relations *Upstream/Downstream*, *Conformist*, *ACL*, *Open Host Service*) et propriété
  - `2.3.` Inventaire normatif des flux externes, protocoles macroscopiques et frontières de confiance (*Trust Boundaries*)

---

### Fichier `03-applicatif-c4.md` — 3. Architecture Applicative et Logique (C4 — Niveaux 2 et 3 sélectif)
- **Vague** : V1
- **Activation** : Obligatoire (`3.4` conditionnelle à `has_legacy_migration == true`)
- **Entrées requises** : `02-contexte-c4.md`, arborescence `code_roots`, `adr_dir`.
- **Format attendu** : Blocs `C4-PlantUML` (`C4_Container`, `C4_Component` ciblé) et catalogue tabulaire des conteneurs.
- **Structure normative** :
  - `3.1.` Diagramme des conteneurs (services applicatifs, progiciels/SaaS, moteurs BPM/BDM, passerelles API, courtiers d'événements, orchestrateurs)
  - `3.2.` Catalogue des responsabilités applicatives et justification de la pile technologique par conteneur
  - `3.3.` Décomposition sélective des modules à haute complexité (C4 — Niveau 3 uniquement sur les composants critiques ; renvoi au DCD ou au code pour le reste)
  - `3.4.` Stratégie de coexistence patrimoniale, couche anticorruption (*ACL*) et séquencement de décommissionnement *(si `has_legacy_migration`)*

---

### Fichier `04-interoperabilite.md` — 4. Interopérabilité, Chorégraphie et Orchestration
- **Vague** : V1
- **Activation** : Obligatoire
- **Entrées requises** : `contracts_dir` (OpenAPI, AsyncAPI, Protobuf, schémas CloudEvents).
- **Format attendu** : Matrice des contrats d'interface et diagrammes de séquence `Mermaid` incluant les embranchements d'erreur.
- **Structure normative** :
  - `4.1.` Patrons d'intégration retenus (REST/gRPC, EDA, Event Mesh, Service Mesh, streaming/lot) et niveaux d'exposition API (interne, partenaire, public)
  - `4.2.` Gouvernance des contrats et médiation sémantique (OpenAPI, AsyncAPI, CloudEvents, Schema Registry, modèles canoniques vs locaux, politique de versionnement et rétrocompatibilité)
  - `4.3.` Cohérence distribuée, idempotence, compensation (*Saga*), ordonnancement, *backpressure*, rejeu et traitement des rejets (DLQ techniques vs rejets métiers)
  - `4.4.` Cinématiques détaillées des parcours critiques et modes dégradés (diagrammes de séquence)

---

### Fichier `05-donnees.md` — 5. Architecture des Données, Persistance et Index Cognitifs
- **Vague** : V1
- **Activation** : Obligatoire (`5.4` conditionnelle à `has_vector_or_agent_memory == true`)
- **Format attendu** : Diagramme entité-relation `Mermaid` logique, matrice de cycle de vie/classification et topologie de réplication.
- **Structure normative** :
  - `5.1.` Modèles conceptuel et logique des données opérationnelles (OLTP) et journalisation d'audit immuable (*Event Sourcing* / *ledger*)
  - `5.2.` Cycle de vie, classification, durées de rétention, anonymisation, résidence géographique et mécanismes de purge réglementaire
  - `5.3.` Intégration analytique et produits de données (*Data Mesh*, formats de tables ouvertes type Iceberg, capture de changements CDC), lignage et contrôles de qualité
  - `5.4.` Magasins vectoriels, index hybrides et mémoires d'agents : fraîcheur, versionnement d'index, propagation des ACL sources, droit à l'effacement et isolation multilocataire *(si `has_vector_or_agent_memory`)*
  - `5.5.` Modèle de cohérence, topologie de réplication et clés de partitionnement

---

### Fichier `06-cognitif-agentique.md` — 6. Architecture Cognitive, Agentique et Enveloppe Déterministe
- **Vague** : V1
- **Activation** : Conditionnelle (`has_cognitive_components == true` ; si `false`, générer un fichier témoin déclarant la section non applicable selon `0.5`)
- **Format attendu** : Schéma de boucle de contrôle déterministe `Mermaid` et matrice d'autonomie par action/outil.
- **Structure normative** :
  - `6.1.` Topologie d'orchestration cognitive (modèles fondationnels, médiation d'outils et de contexte via MCP, protocole inter-agents A2A, pipelines RAG, routage et repli déterministe ou multi-modèles)
  - `6.2.` Matrice d'autonomie, rayon d'impact et enveloppe de contrôle déterministe (validation stricte de schémas en sortie, vérification d'invariants pré/post-action, seuils d'escalade humaine HITL, coupe-circuit d'urgence / *kill switch*)
  - `6.3.` Gestion de l'état conversationnel ou d'exécution multi-tours, gouvernance et versionnement des invites, traçabilité décisionnelle et atténuation de la dérive
  - `6.4.` Confidentialité d'inférence, clauses techniques de non-rétention/non-entraînement par les fournisseurs et gouvernance de la propriété intellectuelle

---

### Fichier `07-securite-pac.md` — 7. Sécurité par Conception, Identité et Chaîne d'Approvisionnement
- **Vague** : V2
- **Activation** : Obligatoire
- **Entrées requises** : Fichiers de la `Vague 1`, politiques de sécurité, configurations IAM/OPA sous `iac_dir`.
- **Format attendu** : Tableau STRIDE / menaces IA (identifiées `THR-01..N`) lié aux contrôles compensatoires.
- **Structure normative** :
  - `7.1.` Posture *Zero Trust*, modélisation des menaces (STRIDE et vecteurs propres aux composants IA : injection indirecte, exfiltration, empoisonnement) et micro-segmentation
  - `7.2.` Identités, fédération et délégation (IAM humain, OAuth2/OIDC, identités machines SPIFFE/mTLS, identité agentique distincte, jetons à portée atténuée *on-behalf-of* et révocation)
  - `7.3.` Protection cryptographique et crypto-agilité (chiffrement en transit/au repos, gestion du cycle des clés KMS/HSM, coffres de secrets, inventaire et trajectoire de migration post-quantique)
  - `7.4.` Autorisation fine et conformité exécutable (ABAC/ReBAC applicatif, *Policy-as-Code* d'admission réseau, infonuagique et passerelles)
  - `7.5.` Intégrité de la chaîne d'approvisionnement et gestion des vulnérabilités (génération SBOM et AI-BOM, provenance et signature cryptographique des conteneurs/modèles, SLA de remédiation)

---

### Fichier `08-infra-reversibilite.md` — 8. Infrastructure, Déploiement, Capacité et Réversibilité
- **Vague** : V2
- **Activation** : Obligatoire (`8.5` renforcée si `criticality_tier` est `T1_CRITIQUE` ou `T2_IMPORTANT`)
- **Entrées requises** : `iac_dir`, pipelines CI/CD, `01-contexte-moteurs.md` (`1.4`).
- **Format attendu** : Bloc `C4-PlantUML` (`C4_Deployment`), tableau de dimensionnement et matrice de portabilité/sortie.
- **Structure normative** :
  - `8.1.` Vue de déploiement (C4 — *Deployment View* : régions, zones de disponibilité, sous-réseaux privés, liens dédiés, résidence effective des charges et données)
  - `8.2.` Chaîne CI/CD, *Infrastructure-as-Code* (IaC) et promotion d'artefacts immuables signés entre environnements
  - `8.3.` Planification de capacité (*Capacity Planning*), réservations de quotas infonuagiques/accélérateurs (CPU/GPU/TPU) et analyse des goulots d'étranglement
  - `8.4.` Haute disponibilité, mécanismes de bascule, plan de reprise (PRA/PCA aligné sur RPO/RTO) et scénarios d'ingénierie du chaos
  - `8.5.` Portabilité, réversibilité des données (formats ouverts, coûts et bande passante d'*egress*) et plan de sortie technique/contractuel (fournisseurs infonuagiques, SaaS et modèles d'IA)

---

### Fichier `09-observabilite-day2-finops.md` — 9. Observabilité, Modèle Opérationnel (Day 2) et FinOps / GreenOps
- **Vague** : V2
- **Activation** : Obligatoire
- **Format attendu** : Catalogue SLI/SLO/budgets d'erreur, matrice d'exploitation *Day 2* et tableau des coupe-circuits budgétaires.
- **Structure normative** :
  - `9.1.` Télémétrie unifiée (journaux structurés, métriques, traces distribuées OpenTelemetry, traces sémantiques d'agents) et pipeline d'assainissement (masquage déterministe des PII/secrets avant indexation)
  - `9.2.` Indicateurs de niveau de service (SLI), consommation des budgets d'erreur et routage actionnable des alertes
  - `9.3.` Modèle opérationnel *Day 2* (partage des responsabilités SRE / équipe produit / éditeurs tiers, procédures d'escalade, cycle de mise à jour des modèles, arrimage au Dossier d'Exploitation — DEX)
  - `9.4.` Modèle économique et sobriété (coûts unitaires FinOps, *Tokenomics* d'inférence, quotas et coupe-circuits budgétaires automatisés, métriques d'empreinte énergétique GreenOps)

---

### Fichier `10-verification-derive.md` — 10. Stratégie de Vérification, Données de Test et Détection de Dérive
- **Vague** : V3
- **Activation** : Obligatoire (`10.3` conditionnelle à `has_cognitive_components == true`)
- **Format attendu** : Matrice des environnements et catalogue exécutable des *Fitness Functions*.
- **Structure normative** :
  - `10.1.` Topologie des environnements, parité hors-production et gouvernance des données de test (génération synthétique, masquage irréversible, isolation des bacs à sable d'agents)
  - `10.2.` Stratégie de tests automatisés en pipeline (contrats consommateurs/fournisseurs, charge et résilience, sécurité SAST/DAST/IaC)
  - `10.3.` Évaluation continue des composants cognitifs (bancs d'*Evals* déterministes et statistiques, non-régression des invites, tests adversariaux / *red teaming* automatisé) *(si `has_cognitive_components`)*
  - `10.4.` Fonctions d'aptitude architecturale (*Fitness Functions* bloquantes en CI/CD) et détection continue de dérive entre le DAS, l'IaC et la topologie en cours d'exécution

---

### Fichier `11-adr-compromis.md` — 11. Registre des Décisions d'Architecture (ADR) et Compromis
- **Vague** : V3
- **Activation** : Obligatoire
- **Entrées requises** : `adr_dir` et l'ensemble des sentinelles `[ADR_REQUIS]` levées en `Vagues 1 et 2`.
- **Format attendu** : Index tabulaire normatif et matrice multicritère des compromis et dettes techniques.
- **Structure normative** :
  - `11.1.` Index consolidé des ADR versionnés (statut, date, résumé de la décision, options écartées) et liste des ADR restant à instruire
  - `11.2.` Matrice des compromis assumés, registre de la dette technique consciente, risques résiduels acceptés et seuils objectifs déclenchant une réévaluation

---

### Fichier `12-transition-adoption.md` — 12. Feuille de Route de Transition et Adoption
- **Vague** : V3
- **Activation** : Obligatoire
- **Format attendu** : Diagramme de jalonnement `Mermaid` et liste de critères binaires *Go/No-Go*.
- **Structure normative** :
  - `12.1.` Séquencement de livraison par paliers (MVP, migration graduelle par étranglement, stratégies de déploiement progressif *canary* / *blue-green* / *feature flags*)
  - `12.2.` Conduite de la transition technique et opérationnelle (double exécution, formation SRE/équipes, critères d'acceptation *Go/No-Go* par palier et conditions explicites de repli ou d'abandon)

---

### Répertoire `annexes/` — Annexes Normatives
- **Vague** : `A1` en V0 ; `A2`, `A3`, `A4` en V3
- **Structure normative** :
  - `annexes/A1-glossaire.md` — **A.1. Glossaire et langage ubiquitaire** : définitions univoques des termes métier et techniques propres au domaine (source lexicale normative pour tous les sous-agents).
  - `annexes/A2-tracabilite.md` — **A.2. Matrice de traçabilité bout en bout** : table croisant chaque exigence/contrainte (`1.3`, `1.4`, `1.5`) et menace (`7.1`) avec le composant/contrôle architectural correspondant et sa preuve de vérification automatisée (`10.2` à `10.4`).
  - `annexes/A3-derogations.md` — **A.3. Registre des dérogations temporaires** : écarts aux standards d'entreprise, propriétaire du risque, mesures compensatoires actives et date d'expiration ferme.
  - `annexes/A4-references.md` — **A.4. Références normatives et artefacts liés** : liens versionnés vers les standards internes, cadres réglementaires, DCD, DEX et fiches d'homologation des modèles IA.