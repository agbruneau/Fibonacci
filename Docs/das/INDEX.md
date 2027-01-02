# Dossier d'Architecture de Solution (DAS 2027) — Plateforme `Fib`

> **Point d'entrée et assemblage normatif (`INDEX.md`)** · **Schéma** : `2027.1-final` · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Baseline alignée** : [`Docs/SAD.md`](../SAD.md) v`3.0.0`.
> **Sources normatives Markdown** : Les `19` fichiers Markdown de `Docs/das/` constituent la source unique de vérité versionnée dans Git ; les exports consolidés (`DAS-2027-Plateforme-Fib.html`, `DAS-2027-Plateforme-Fib.pdf`) sont régénérés depuis ces `19` fichiers Markdown et versionnés dans Git.
> **En un coup d'œil** : Ce dossier assemble **`19` fichiers** (`INDEX.md`, `14` chapitres `00` à `13` et `4` annexes `A1` à `A4`) rédigés selon le protocole par vagues `V0 -> V1 -> V2 -> V3` pour une fédération boîte noire `100 %` déterministe de `4` modules Go `1.26.1` (`0 CU / 0 USD` par défaut, profil **`T2_IMPORTANT`**, **`GREENFIELD`**, `has_cognitive_components: false`). Il consolide **`31` ADRs versionnées**, **`6` `ADR-REQ`**, **`12` `INV`**, **`12` `QAS`**, **`9` `REG`**, **`12` `THR`**, **`7` `DER`** et **`80` sentinelles ouvertes** (`47` `À_ENTRER`, `27` `À_VALIDER`, `6` `ADR_REQUIS`) extraites mécaniquement des `18` chapitres et annexes pour revue humaine.

---

## 1. Synthèse d'assemblage et profil d'activation

| Dimension | Valeur consolidée et vérifiée | Référence normative |
|---|---|---|
| **Arborescence assemblée** | **`19` fichiers** sous `Docs/das/` (`INDEX.md`, chapitres `00` à `13`, annexes `A1` à `A4`) · UTF-8 sans BOM, LF strict, `0` art ASCII (`C4-PlantUML` + `Mermaid`) | Schéma DAS `2027.1-final` · [`scripts/verify_docs.go`](../../scripts/verify_docs.go) |
| **Profil de criticité & classification (`0.5`)** | `criticality_tier = T2_IMPORTANT` (section [`8.5`](08-infra-reversibilite.md) renforcée) · `data_classification = PUBLIC` (code et résultats Apache-2.0) + `CONFIDENTIEL` (secrets locaux ADC, SSH/Ed25519, `X-Cockpit-Token`) | [`00-gouvernance.md`](00-gouvernance.md#05-profil-de-criticité-et-activation-modulaire) |
| **Activation modulaire (`feature_flags`)** | `has_cognitive_components = false` (fichier témoin [`06-cognitif-agentique.md`](06-cognitif-agentique.md), `10.3` N/A), `has_vector_or_agent_memory = false` (`5.4` N/A), `has_legacy_migration = false` (`3.4` N/A), `has_external_saas_or_third_party = true` (burst Colab/SSH opt-in) | [`00-gouvernance.md`](00-gouvernance.md#05-profil-de-criticité-et-activation-modulaire) |
| **Pivots de traçabilité (`100 %` couverts)** | **`12` `INV-01..12`**, **`12` `QAS-01..12`**, **`9` `REG-01..09`**, **`12` `THR-01..12`** reliés à **`12` preuves `PRF-01..12`** et **`14` *Fitness Functions* `FF-01..14`** | [`annexes/A2-tracabilite.md`](annexes/A2-tracabilite.md) |
| **Décisions & exceptions encadrées** | **`31` ADRs versionnées** (`10` Solution + `19` `CPU/` + `2` `GPU/`), **`6` `ADR-REQ-01..06`** prospectives et **`7` exceptions techniques `DER-01..07`** (`0 //nolint`, `0 #nosec`) | [`11-adr-compromis.md`](11-adr-compromis.md), [`annexes/A3-derogations.md`](annexes/A3-derogations.md) |
| **Sentinelles ouvertes pour revue humaine** | **`80` occurrences** (`79` distinctes — `code_solution_portefeuille` cité en `0.1.1` et `0.5.1`) : **`47` `À_ENTRER`**, **`27` `À_VALIDER`**, **`6` `ADR_REQUIS`** (`0` sentinelle ajoutée dans `INDEX.md`) | [§3 Registre consolidé](#3-registre-consolidé-des-sentinelles-ouvertes-pour-revue-humaine-80--80) |
| **État courant (transitoire) vs état cible** | **État courant livré (`[VÉRIFIÉ]`/`[MESURÉ]`)** : `4` modules Go `1.26.1`, `F(500B)` OOC `25 min 33,7 s` (`80,82 GiB` pic) & **`F(1T)` OOC `57 min 18,3 s` mur** (`161,64 GiB` pic, `41,96 GiB` RAM, `0 o` résiduel `D-08`, restitution VHDX `100,19 %`, `E-04` clos), `Z3` `55/55` `unsat`, `TLA+` `3` modèles + témoin négatif `SharedBug`, `14/14` mutations, mono-mainteneur `agbruneau`. **État cible (`[PROJETÉ]`)** : approbation comité ([`0.2`](00-gouvernance.md#02-synthèse-exécutive)), reliquat `P2` Profil A (`1,5T..2,42T`) / `P3` Profil B ([`12`](12-transition-adoption.md)), `ADR-REQ-01..06` et clôture des `80` sentinelles. | [`00-gouvernance.md`](00-gouvernance.md#02-synthèse-exécutive), [`12-transition-adoption.md`](12-transition-adoption.md) |

---

## 2. Sommaire navigable du DAS (19 fichiers)

| Fichier | Titre du chapitre / annexe | Vague | Statut d'activation (`0.5`) | Sentinelles (Total : E / V / ADR) |
|---|---|---|---|---|
| `INDEX.md` *(ce fichier)* | Point d'entrée, sommaire navigable et registre consolidé des sentinelles | V3b | Obligatoire | `0` (`0` / `0` / `0`) |
| [`00-gouvernance.md`](00-gouvernance.md) | 0. Fiche de Décision, Gouvernance et Profil de Criticité | V0 / V3b | Obligatoire (`0.2` consolidée en V3b) | **12** (`9` / `3` / `0`) |
| [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 1. Contexte d'Affaires, Moteurs d'Architecture et Contraintes | V0 | Obligatoire | **20** (`13` / `6` / `1`) |
| [`02-contexte-c4.md`](02-contexte-c4.md) | 2. Vue Contextuelle et Frontières du Système (C4 — Niveau 1) | V1a | Obligatoire | **5** (`3` / `2` / `0`) |
| [`03-applicatif-c4.md`](03-applicatif-c4.md) | 3. Architecture Applicative et Logique (C4 — Niveaux 2 et 3 sélectif) | V1b | Obligatoire (`3.4` omise — N/A) | **0** (`0` / `0` / `0`) |
| [`04-interoperabilite.md`](04-interoperabilite.md) | 4. Interopérabilité, Chorégraphie et Orchestration | V1b | Obligatoire | **3** (`0` / `2` / `1`) |
| [`05-donnees.md`](05-donnees.md) | 5. Architecture des Données, Persistance et Index Cognitifs | V1b | Obligatoire (`5.4` omise — N/A) | **4** (`2` / `2` / `0`) |
| [`06-cognitif-agentique.md`](06-cognitif-agentique.md) | 6. Architecture Cognitive, Agentique et Enveloppe Déterministe | V1b | Non applicable au runtime — Témoin | **2** (`1` / `1` / `0`) |
| [`07-securite-pac.md`](07-securite-pac.md) | 7. Sécurité par Conception, Identité et Chaîne d'Approvisionnement | V2 | Obligatoire | **4** (`1` / `1` / `2`) |
| [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 8. Infrastructure, Déploiement, Capacité et Réversibilité | V2 | Obligatoire (`8.5` renforcée) | **8** (`5` / `2` / `1`) |
| [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 9. Observabilité, Modèle Opérationnel (Day 2) et FinOps / GreenOps | V2 | Obligatoire | **10** (`7` / `2` / `1`) |
| [`10-verification-derive.md`](10-verification-derive.md) | 10. Stratégie de Vérification, Données de Test et Détection de Dérive | V3a | Obligatoire (`10.3` omise — N/A) | **3** (`1` / `2` / `0`) |
| [`11-adr-compromis.md`](11-adr-compromis.md) | 11. Registre des Décisions d'Architecture (ADR) et Compromis | V3a | Obligatoire | **2** (`1` / `1` / `0`) |
| [`12-transition-adoption.md`](12-transition-adoption.md) | 12. Feuille de Route de Transition et Adoption | V3a | Obligatoire | **2** (`1` / `1` / `0`) |
| [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md) | 13. Moteurs de Calcul Fibonacci (`CPU/` & `GPU/`) — Architecture Détaillée et Vulgarisation | V3b+ | Complément technique & pédagogique | **0** (`0` / `0` / `0`) |
| [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md) | A.1. Glossaire et langage ubiquitaire | V0 | Obligatoire | **0** (`0` / `0` / `0`) |
| [`annexes/A2-tracabilite.md`](annexes/A2-tracabilite.md) | A.2. Matrice de traçabilité bout en bout | V3b | Obligatoire | **0** (`0` / `0` / `0`) |
| [`annexes/A3-derogations.md`](annexes/A3-derogations.md) | A.3. Registre des dérogations temporaires | V3a | Obligatoire | **3** (`1` / `2` / `0`) |
| [`annexes/A4-references.md`](annexes/A4-references.md) | A.4. Références normatives et artefacts liés | V3a | Obligatoire | **2** (`2` / `0` / `0`) |
| **Total — `19` fichiers** | **`1` index + `14` chapitres + `4` annexes** | **V0–V3b+** | **`100 %` assemblé** | **`80`** (`47` / `27` / `6`) |

---

## 3. Registre consolidé des sentinelles ouvertes pour revue humaine (80 / 80)

Toutes les sentinelles ci-dessous sont extraites mécaniquement des `18` chapitres et annexes du DAS (`0` nouvelle sentinelle introduite dans `INDEX.md`). Leur comptage totalise **`80` occurrences** (`79` libellés distincts, la donnée `code_solution_portefeuille` étant attendue aux lignes `15` et `179` de [`00-gouvernance.md`](00-gouvernance.md)).

### Répartition par type et action de revue attendue

| Type de sentinelle | Occurrences | Action attendue lors de la revue humaine |
|---|---:|---|
| `À_ENTRER` | **47** | Renseigner la valeur organisationnelle, budgétaire, contractuelle ou cible SLO/KPI absente du dépôt. |
| `À_VALIDER` | **27** | Confirmer ou amender formellement l'hypothèse formulée auprès du rôle cible nommé (Gouvernance, Sécurité, SRE, Juridique, Achats, etc.). |
| `ADR_REQUIS` | **6** | Instruire et approuver l'ADR prospective correspondante (recensée en `ADR-REQ-01` à `ADR-REQ-06` dans [`11-adr-compromis.md`](11-adr-compromis.md)). |
| **Total** | **80** | **`100 %` des points ouverts soumis au comité d'approbation** |

### Inventaire exhaustif des `80` sentinelles par chapitre

| # | Fichier | Ligne | Type | Donnée attendue, hypothèse à valider ou sujet ADR |
|---:|---|---:|---|---|
| 1 | [`00-gouvernance.md`](00-gouvernance.md) | 15 | `À_ENTRER` | code_solution_portefeuille |
| 2 | [`00-gouvernance.md`](00-gouvernance.md) | 19 | `À_ENTRER` | statut_approbation_comite_et_date_cible |
| 3 | [`00-gouvernance.md`](00-gouvernance.md) | 21 | `À_ENTRER` | nom_commanditaire_et_comite_architecture_approbateur |
| 4 | [`00-gouvernance.md`](00-gouvernance.md) | 98 | `À_ENTRER` | nom_commanditaire_et_instance_ARB |
| 5 | [`00-gouvernance.md`](00-gouvernance.md) | 99 | `À_ENTRER` | responsable_securite_appsec_et_conformite |
| 6 | [`00-gouvernance.md`](00-gouvernance.md) | 100 | `À_ENTRER` | equipe_sre_ou_exploitant_day2 |
| 7 | [`00-gouvernance.md`](00-gouvernance.md) | 101 | `À_ENTRER` | responsable_finops_approbation_depenses_cloud |
| 8 | [`00-gouvernance.md`](00-gouvernance.md) | 109 | `À_VALIDER` | Gouvernance / Commanditaire \| La matrice RACI ci-dessous reflète la cible de séparation des tâches Build/Run pour une adoption organisationnelle ; en état transitoire mono-mainteneur, agbruneau cumule les imputabilités A et R de SA, ARB, SEC, OPS et FIN |
| 9 | [`00-gouvernance.md`](00-gouvernance.md) | 168 | `À_ENTRER` | referentiel_architecture_entreprise_cible_et_principes_directeurs |
| 10 | [`00-gouvernance.md`](00-gouvernance.md) | 179 | `À_ENTRER` | code_solution_portefeuille |
| 11 | [`00-gouvernance.md`](00-gouvernance.md) | 181 | `À_VALIDER` | Gouvernance / Commanditaire \| Le gabarit source indique T1_CRITIQUE ; T2_IMPORTANT retenu pour un poste souverain local + burst cloud opt-in tout en maintenant la section 8.5 renforcée |
| 12 | [`00-gouvernance.md`](00-gouvernance.md) | 182 | `À_VALIDER` | Sécurité / Gouvernance \| Classification duale PUBLIC (code et résultats Apache-2.0) + CONFIDENTIEL (secrets locaux : jetons ADC, clés SSH/Ed25519, X-Cockpit-Token) proposée en lieu et place de la classification unique CONFIDENTIEL du gabarit source |
| 13 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 44 | `À_ENTRER` | cible chiffrée d'adoption externe ou de nombre mensuel de vérifications publiques via titancert-wasm |
| 14 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 45 | `À_ENTRER` | objectif de valeur d'affaires ou d'économie OpEx annuelle par rapport à une exécution 100 % cloud |
| 15 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 46 | `À_ENTRER` | dates cibles et critères de succès d'affaires pour l'exécution opt-in des campagnes Profil A et Profil B |
| 16 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 66 | `À_VALIDER` | Commanditaire / Gouvernance \| Maintien d'une topologie mono-mainteneur agbruneau soutenue par des portes mécaniques locales, sans équipe d'astreinte 24/7 |
| 17 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 69 | `À_ENTRER` | budget OpEx annuel maximal autorisé pour les exécutions cloud opt-in Colab CU et VMs GPU SSH USD |
| 18 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 70 | `À_ENTRER` | budget CAPEX matériel alloué à l'acquisition d'un stockage NVMe Profil B ou d'une station dédiée |
| 19 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 71 | `À_ENTRER` | calendrier des jalons directeurs, fenêtres de revue de comité d'architecture et dates cibles de mise en service |
| 20 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 102 | `À_ENTRER` | SLO de latence p95 et p99 souhaité pour les requêtes CLI rapides et les endpoints REST /api/v1/* |
| 21 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 103 | `À_ENTRER` | cible p95 de durée pour les jalons 10B et 100B sur la plateforme de référence cible |
| 22 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 105 | `À_ENTRER` | cible de latence p99 ou débit minimal en navigateur pour la vérification WASM de trames binaires > 10 GiB |
| 23 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 106 | `À_ENTRER` | latence p95 maximale acceptable entre émission stderr worker et rafraîchissement DOM en rafale |
| 24 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 108 | `À_ENTRER` | mesure empirique du RTO --resume sur palier >= F(1T) et RPO maximal admissible en minutes |
| 25 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 109 | `À_VALIDER` | Opérations / Commanditaire \| Aucun SLO de disponibilité de service hébergé (ex. 99,9 %) ne s'applique en régime poste souverain mono-utilisateur ; seuls RTO = 0 hors-ligne et reprise --resume font foi |
| 26 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 111 | `À_ENTRER` | temps maximal cible acceptable pour la porte monorepo complète make check |
| 27 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 112 | `À_ENTRER` | cible ou instrumentation GreenOps en Wh ou gCO2e par jalon si requise par une politique RSE |
| 28 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 113 | `À_VALIDER` | Accessibilité / UX \| Ratios AAA et tests E2E validés mécaniquement ; un audit manuel par lecteur d'écran tiers NVDA ou JAWS est requis si diffusion à un public externe |
| 29 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 124 | `ADR_REQUIS` | Stratégie et calendrier de migration vers les signatures post-quantiques NIST ML-DSA (FIPS 204) ou SLH-DSA (FIPS 205) dans une future version de TitanCert |
| 30 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 129 | `À_VALIDER` | Juridique / DPO \| Confirmer la non-applicabilité de la Loi 25 et du RGPD tant que la plateforme demeure un outil scientifique mono-poste sans collecte de PII, et statuer si une authentification multi-utilisateurs est envisagée |
| 31 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 130 | `À_VALIDER` | Risques tiers / Conformité \| Confirmer la hors-portée DORA ou BSIF en usage recherche individuel, ou encadrer contractuellement Google Colab et les fournisseurs de VMs GPU SSH avant un usage en institution financière réglementée |
| 32 | [`01-contexte-moteurs.md`](01-contexte-moteurs.md) | 131 | `À_VALIDER` | Gouvernance IA / Juridique \| Confirmer l'exemption réglementaire au titre des systèmes d'IA au runtime et vérifier la conformité du protocole AI-DLC HITL avec la politique interne d'utilisation d'assistants de génie logiciel |
| 33 | [`02-contexte-c4.md`](02-contexte-c4.md) | 91 | `À_VALIDER` | Architecture / Gouvernance \| Découpage en 5 contextes bornés (4 contextes applicatifs runtime isolés sans import Go croisé + 1 contexte transversal de gouvernance et preuves formelles) aligné sur ADR-001 |
| 34 | [`02-contexte-c4.md`](02-contexte-c4.md) | 95 | `À_ENTRER` | equipe_proprietaire_cible_moteurs_calcul_BC01_BC02 |
| 35 | [`02-contexte-c4.md`](02-contexte-c4.md) | 97 | `À_ENTRER` | equipe_proprietaire_cible_orchestration_cloud_et_cockpit_BC03_BC04 |
| 36 | [`02-contexte-c4.md`](02-contexte-c4.md) | 99 | `À_ENTRER` | equipe_proprietaire_cible_plateforme_qualite_et_preuves_formelles_BC05 |
| 37 | [`02-contexte-c4.md`](02-contexte-c4.md) | 143 | `À_VALIDER` | Sécurité / Réseau \| En usage poste individuel, la plateforme fonctionne à 0 flux sortant par défaut et ne requiert que HTTPS/443 (Google Colab ADC opt-in et registres de build épinglés) et TCP/22 (OpenSSH opt-in --provider ssh) ; valider la matrice pare-feu, le proxy sortant et les listes blanches FQDN avant tout déploiement sur un réseau d'entreprise filtré |
| 38 | [`04-interoperabilite.md`](04-interoperabilite.md) | 31 | `À_VALIDER` | Architecture / Sécurité \| Maintien de l'exposition stricte en loopback local interne sans API partenaire ni API publique hébergée ; toute ouverture réseau ultérieure exigera une ADR dédiée couvrant TLS, IAM et passerelle API |
| 39 | [`04-interoperabilite.md`](04-interoperabilite.md) | 81 | `ADR_REQUIS` | Formalisation d'une spécification OpenAPI 3.1 pour les 22 routes /api/v1/* et d'un contrat AsyncAPI pour GET /api/v1/events si une consommation par des clients tiers externes ou une automatisation hors SPA est décidée |
| 40 | [`04-interoperabilite.md`](04-interoperabilite.md) | 126 | `À_VALIDER` | Opérations / SRE \| Absence de courtier de messages et de DLQ dédiée assumée en régime mono-poste local, la journalisation history/jobs.jsonl et les 16 codes error_code canoniques assurant le triage et le rejeu manuel |
| 41 | [`05-donnees.md`](05-donnees.md) | 144 | `À_ENTRER` | durées de rétention maximales et règles d'archivage ou de purge réglementaire pour history/jobs.jsonl, certs/ et exports/ en cas d'exploitation en environnement d'entreprise |
| 42 | [`05-donnees.md`](05-donnees.md) | 145 | `À_VALIDER` | Sécurité / Juridique \| Absence de chiffrement applicatif au repos dédié (la protection au repos reposant sur le chiffrement de disque OS BitLocker ou LUKS et sur les permissions 0600/0700 + *os.Root) jugée suffisante compte tenu de la classification PUBLIC des artefacts mathématiques et CONFIDENTIEL des secrets locaux |
| 43 | [`05-donnees.md`](05-donnees.md) | 160 | `À_VALIDER` | Architecture / Données \| Absence de plateforme Data Mesh, de formats de tables ouvertes Iceberg et de pipeline CDC justifiée par le périmètre mono-poste souverain et la suffisance des exports JSON/CSV RFC 4180 et CampaignReport fibtitan-campaign-v1 |
| 44 | [`05-donnees.md`](05-donnees.md) | 192 | `À_ENTRER` | stratégie cible de sauvegarde externe ou de réplication hors-poste des certificats TitanCert et de history/jobs.jsonl si la conservation long terme des preuves d'audit est exigée |
| 45 | [`06-cognitif-agentique.md`](06-cognitif-agentique.md) | 124 | `À_VALIDER` | Sécurité / Juridique \| En usage individuel sur dépôt public Apache-2.0, l'absence de secrets et de PII suffit ; pour une adoption organisationnelle interne, confirmer l'exigence de clauses contractuelles de non-rétention et de non-entraînement (Zero Data Retention) auprès du fournisseur d'assistant IA d'ingénierie utilisé sur les postes développeurs |
| 46 | [`06-cognitif-agentique.md`](06-cognitif-agentique.md) | 125 | `À_ENTRER` | politique interne de propriété intellectuelle applicable au code assisté par IA et liste des fournisseurs d'assistants de génie logiciel agréés sur les postes développeurs |
| 47 | [`07-securite-pac.md`](07-securite-pac.md) | 51 | `À_VALIDER` | Sécurité / Architecture \| Absence d'authentification OAuth2/OIDC applicative, de fédération d'entreprise et d'identités machines SPIFFE/mTLS jugée conforme au régime poste souverain mono-utilisateur loopback ; toute évolution vers un service partagé multi-utilisateurs déclenchera une refonte IAM dédiée |
| 48 | [`07-securite-pac.md`](07-securite-pac.md) | 78 | `ADR_REQUIS` | Spécification du schéma hybride post-quantique (Ed25519 + ML-DSA FIPS 204 ou SLH-DSA FIPS 205), des nouveaux domaines de signature et du relèvement des plafonds JSON MaxJSONBytes / MaxPairJSONBytes pour TitanCert et checkpoints |
| 49 | [`07-securite-pac.md`](07-securite-pac.md) | 129 | `ADR_REQUIS` | Mise en place d'une génération automatisée de SBOM (SPDX ou CycloneDX) et d'une signature cryptographique de provenance (Cosign / SLSA) pour les binaires et images OCI distribués en entreprise |
| 50 | [`07-securite-pac.md`](07-securite-pac.md) | 131 | `À_ENTRER` | SLA de remédiation des vulnérabilités CVE par sévérité (Critique, Haute, Moyenne, Basse) exigé pour les dépendances Go, npm/pnpm et images OCI de base |
| 51 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 101 | `À_ENTRER` | environnements_cibles_et_registre_artefacts_entreprise_pour_promotion_ci_cd |
| 52 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 102 | `ADR_REQUIS` | Restauration éventuelle d'une chaîne CI/CD distante reproductible et signature cryptographique des artefacts de livraison (Cosign / provenance SLSA / sommes SHA-256 signées) en complément des portes locales |
| 53 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 134 | `À_ENTRER` | besoins_capacitaires_cibles_nombre_campagnes_mensuelles_et_quotas_gpu_cloud_reserves_en_entreprise |
| 54 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 173 | `À_VALIDER` | Opérations / Commanditaire \| Absence de cluster HA actif/actif en régime poste souverain mono-utilisateur ; le PCA/PRA repose sur l'autonomie locale (RTO = 0 hors-ligne), la reprise OOC --resume (RTO <= 5 min) et la reconstruction complète depuis le dépôt Git |
| 55 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 183 | `À_ENTRER` | frequence_et_protocole_exercices_pra_resume_et_tests_chaos_materiel_sur_paliers_ge_1T |
| 56 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 218 | `À_ENTRER` | conditions_contractuelles_resiliation_abonnement_google_colab_et_preavis_si_compte_entreprise |
| 57 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 219 | `À_ENTRER` | clauses_contractuelles_sortie_effacement_et_preavis_fournisseurs_vm_gpu_ssh_agrees |
| 58 | [`08-infra-reversibilite.md`](08-infra-reversibilite.md) | 224 | `À_VALIDER` | Gouvernance / Achats / Juridique \| Le plan de sortie technique démontre une réversibilité immédiate sans verrouillage propriétaire ni frais d'egress significatifs ; les clauses contractuelles de préavis, de destruction certifiée et de réversibilité des comptes cloud payants restent à formaliser si la plateforme est opérée en entreprise |
| 59 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 22 | `À_VALIDER` | Opérations / Observabilité \| En régime poste souverain mono-utilisateur, la télémétrie structurée locale (JSONL, SSE, TitanCert, CampaignReport) suffit sans exportateur OpenTelemetry ; réévaluer uniquement en cas de déploiement serveur partagé |
| 60 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 22 | `ADR_REQUIS` | Stratégie d'export OpenTelemetry (OTLP) et sélection d'un collecteur centralisé si la plateforme Fib est exploitée en service multi-utilisateurs d'entreprise |
| 61 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 44 | `À_ENTRER` | fenêtre glissante de mesure SLO et budget d'erreur mensuel si exploitation partagée |
| 62 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 57 | `À_ENTRER` | outil d'alerting externe, règles de routage et politique d'astreinte si la plateforme est opérée par une équipe SRE dédiée |
| 63 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 69 | `À_ENTRER` | equipe_produit_et_sre_day2_cible_et_plages_support |
| 64 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 69 | `À_VALIDER` | Opérations / SRE \| Maintien d'un modèle Day 2 autonome sans astreinte 24/7 en usage mono-poste souverain ; formaliser N1/N2/N3 uniquement si ouverture multi-équipes |
| 65 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 91 | `À_ENTRER` | référence du Dossier d'Exploitation (DEX) cible, procédures d'escalade N1/N2/N3 et calendrier de révision opérationnelle périodique |
| 66 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 107 | `À_ENTRER` | grille tarifaire de référence USD/h des fournisseurs GPU NVMe retenus pour les campagnes Profil B |
| 67 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 108 | `À_ENTRER` | budget éventuel de licences d'assistants IA d'ingénierie sur les postes développeurs |
| 68 | [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) | 133 | `À_ENTRER` | instrumentation et objectifs GreenOps chiffrés en Wh par calcul, gCO2e et PUE cible si exigés par une politique RSE d'entreprise |
| 69 | [`10-verification-derive.md`](10-verification-derive.md) | 23 | `À_VALIDER` | Opérations / Qualité \| Absence d'environnements hors-production hébergés dédiés (Dev / Staging / Préproduction) justifiée par l'architecture mono-poste souveraine et la parité complète assurée sur poste local Windows 11 / WSL2 et conteneur OCI CPU/Dockerfile |
| 70 | [`10-verification-derive.md`](10-verification-derive.md) | 96 | `À_VALIDER` | Architecture / SRE \| En état courant mono-poste souverain, la détection de dérive statique locale (verify_docs.go, verify_invariants.go, gen_smt.go --check, DockerfileMakefileLdflagsParity) et le diagnostic pré-vol doctor/discovery suffisent ; aucun détecteur continu de dérive cloud runtime (ex. Terraform drift ou OPA Gatekeeper) n'est requis tant qu'aucune infrastructure cloud permanente n'est provisionnée |
| 71 | [`10-verification-derive.md`](10-verification-derive.md) | 97 | `À_ENTRER` | fréquence cible d'exécution des portes complètes (make check, make verify-formal, test-mutations.ps1) et politique de déclenchement sur un serveur d'intégration continue en cas d'adoption organisationnelle |
| 72 | [`11-adr-compromis.md`](11-adr-compromis.md) | 77 | `À_ENTRER` | ordre de priorité et dates cibles d'instruction des 6 ADR prospectives (ADR-REQ-01 à ADR-REQ-06) par le comité d'architecture |
| 73 | [`11-adr-compromis.md`](11-adr-compromis.md) | 110 | `À_VALIDER` | Commanditaire / Gouvernance \| Acceptation formelle des risques résiduels consignés (ISS-01/RSK-01/RSK-08, ISS-02, RSK-02/RSK-06, RSK-03, RSK-DAS-PQC) et des seuils objectifs déclenchant leur réévaluation |
| 74 | [`12-transition-adoption.md`](12-transition-adoption.md) | 65 | `À_ENTRER` | plan_formation_equipes_sre_exploitants_et_transfert_competences_hpc_crypto_si_adoption_entreprise |
| 75 | [`12-transition-adoption.md`](12-transition-adoption.md) | 102 | `À_VALIDER` | Commanditaire / Gouvernance \| L'ordre des paliers P2 (Profil A local 0 CU) puis P3 (Profil B NVMe ou SSH opt-in) puis P4 (évolutions entreprise optionnelles), ainsi que les critères binaires GNG-P2 à GNG-P4 et conditions d'abandon ci-dessus, constituent la feuille de route de transition et d'adoption retenue |
| 76 | [`annexes/A3-derogations.md`](annexes/A3-derogations.md) | 15 | `À_VALIDER` | Sécurité \| Date d'expiration ou revue périodique requise pour la dérogation HTTP loopback sans TLS sur poste d'entreprise géré |
| 77 | [`annexes/A3-derogations.md`](annexes/A3-derogations.md) | 26 | `À_ENTRER` | identifiant, écart aux standards internes d'entreprise, propriétaire du risque et date d'expiration ferme de toute dérogation temporaire exigée par un comité sécurité ou architecture externe |
| 78 | [`annexes/A3-derogations.md`](annexes/A3-derogations.md) | 27 | `À_VALIDER` | Comité Sécurité / Architecture \| Approbation des 7 exceptions techniques encadrées mécaniquement (DER-01 à DER-07) et confirmation de l'absence de toute autre dérogation active ou suppression de lint dans le dépôt |
| 79 | [`annexes/A4-references.md`](annexes/A4-references.md) | 76 | `À_ENTRER` | lien_versionne_dossier_exploitation_DEX_entreprise_et_procedures_astreinte |
| 80 | [`annexes/A4-references.md`](annexes/A4-references.md) | 77 | `À_ENTRER` | liens_versionnes_standards_internes_securite_cloud_et_architecture_entreprise |
