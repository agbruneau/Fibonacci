# Vues architecturales globales — Plateforme `Fib`

Ce répertoire rassemble les diagrammes d'architecture de niveau solution (modèle **C4** et vues **Kruchten 4+1** / *Solutions Architect's Handbook*, ch. 17) couvrant l'ensemble du monorepo `agbruneau/Fibonacci`. Pour les vues internes de niveau paquet/composant, consulter [`../../CPU/docs/architecture/README.md`](../../CPU/docs/architecture/README.md) et [`../../GPU/docs/architecture/README.md`](../../GPU/docs/architecture/README.md).

## 1. Vues structurelles (C4 Niveaux 1 et 2)

- **[Contexte système global (C4 Niveau 1)](system-context.md)** : frontières externes de la plateforme `Fib` avec ses acteurs, la station locale souveraine, les accélérateurs cloud éphémères opt-in et le vérificateur navigateur hors-ligne. — *narration : [`SAD.md` §1 & §3](../SAD.md#3-vue-conceptuelle-de-la-solution)*
- **[Fédération des conteneurs (C4 Niveau 2)](container-diagram.md)** : découplage boîte noire des 4 modules Go `1.26.1` (`CPU/` `9/7`, `GPU/` `11/13/4`, `Colab/` `9/10/5`, `Cockpit/` `10/22/2`), des workers natifs C++20/CUDA et du socle de preuves [`formal/`](../../formal/tools.env). — *narration : [`SAD.md` §4.2](../SAD.md#42-architecture-applicative-et-implantation)*

## 2. Vues dynamiques, hybrides et transversales (Kruchten 4+1 & Well-Architected)

- **[Vue Processus, Intégration et Flux de données](integration-and-dataflow.md)** : ordonnancement concurrent par cloisons (*Bulkheads*), streaming `fetch()` SSE, protocole IPC JSONL v4 `Commit-Then-Challenge` et certification croisée à 3 voies. — *narration : [`DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md)*
- **[Vue Déploiement et Cloud Hybride](deployment-and-hybrid-cloud.md)** : topologie physique Windows 11 + WSL2 `ext4` + GPU WDDM, débordement éphémère Google Colab (`CU`) / OpenSSH (`USD/h`), image Docker distroless et portail WASM. — *narration : [`SAD.md` §4.4](../SAD.md#44-architecture-dinfrastructure-et-déploiement-hybride)*
- **[Vue Sécurité, Frontières STRIDE et Gouvernance Policy-as-Code / HITL](security-and-governance.md)** : les 3 frontières de confiance, les contrôles *Zero-Trust Loopback* et le pipeline de validation déterministe / AI-DLC. — *narration : [`QUALITY_PILLARS.md` §2](../QUALITY_PILLARS.md#2-sécurité-et-modèle-stride-chapitre-10) et [`DEVOPS_AND_VERIFICATION.md`](../DEVOPS_AND_VERIFICATION.md)*
