# Document d'architecture de solution — Solution Architecture Document (SAD) : Plateforme Fib

> **Référence d'architecture (*Approved Architecture Baseline Candidate*)** · **Version** : `2.0.0` · **Date** : `2026-12-28` · **Profil actif** : `GREENFIELD` · **Licence** : Apache-2.0 (`agbruneau/Fibonacci`).
> Ce document constitue la référence architecturale vivante du monorepo [`agbruneau/Fibonacci`](../README.md) (préfixe de modules Go `github.com/agbruneau/Fib/*`) réunissant les modules isolés `CPU/` (**FibCalc**), `GPU/` (**FibTitan**), `Colab/` (**FibColab**) et `Cockpit/` (**FibCockpit**). Il suit le principe de documentation en couches en reliant chaque vue aux fichiers sources, ADRs locales et portes qualité versionnés dans le dépôt.

---

## Table des matières

- [0. Contrôle du document, mode d'emploi et matrice des vues](#0-contrôle-du-document-mode-demploi-et-matrice-des-vues)
  - [0.1 Bloc de contrôle du document](#01-bloc-de-contrôle-du-document)
  - [0.2 Mode d'emploi rapide et conventions du document](#02-mode-demploi-rapide-et-conventions-du-document)
  - [0.3 Matrice des vues du SAD](#03-matrice-des-vues-du-sad)
- [1. Vue d'ensemble de la solution](#1-vue-densemble-de-la-solution)
  - [1.1 Sommaire exécutif et vue d'ensemble](#11-sommaire-exécutif-et-vue-densemble)
  - [1.2 Objectif de la solution et résultats mesurables](#12-objectif-de-la-solution-et-résultats-mesurables)
  - [1.3 Portée de la solution et découpage MVP](#13-portée-de-la-solution-et-découpage-mvp)
  - [1.4 Hypothèses et inconnues ouvertes](#14-hypothèses-et-inconnues-ouvertes)
  - [1.5 Contraintes d'architecture](#15-contraintes-darchitecture)
  - [1.6 Dépendances amont et aval](#16-dépendances-amont-et-aval)
  - [1.7 Décisions d'architecture clés et registre ADR](#17-décisions-darchitecture-clés-et-registre-adr)
- [2. Contexte d'affaires](#2-contexte-daffaires)
  - [2.1 Capacités d'affaires et analyse du statu quo](#21-capacités-daffaires-et-analyse-du-statu-quo)
  - [2.2 Exigences d'affaires clés et traçabilité](#22-exigences-daffaires-clés-et-traçabilité)
  - [2.3 Processus d'affaires clés](#23-processus-daffaires-clés)
  - [2.4 Parties prenantes et gouvernance](#24-parties-prenantes-et-gouvernance)
  - [2.5 Exigences non fonctionnelles](#25-exigences-non-fonctionnelles)
- [3. Vue conceptuelle de la solution](#3-vue-conceptuelle-de-la-solution)
  - [3.1 Architecture conceptuelle globale](#31-architecture-conceptuelle-globale)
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
  - [5.3 Évolution des formats et reprise de données](#53-évolution-des-formats-et-reprise-de-données)
  - [5.4 Déploiement et livraison continue](#54-déploiement-et-livraison-continue)
  - [5.5 Transition, coexistence multi-moteurs et bascule de versions](#55-transition-coexistence-multi-moteurs-et-bascule-de-versions)
  - [5.6 Transfert opérationnel](#56-transfert-opérationnel)
  - [5.7 Mise hors service applicative et purge des ressources éphémères](#57-mise-hors-service-applicative-et-purge-des-ressources-éphémères)
  - [5.8 Gouvernance de livraison et alignement SDLC et AI-DLC](#58-gouvernance-de-livraison-et-alignement-sdlc-et-ai-dlc)
- [6. Gestion et exploitation de la solution](#6-gestion-et-exploitation-de-la-solution)
  - [6.1 Gestion opérationnelle, actifs et configuration](#61-gestion-opérationnelle-actifs-et-configuration)
  - [6.2 Outils de gestion des versions et mises à niveau](#62-outils-de-gestion-des-versions-et-mises-à-niveau)
  - [6.3 Outils de gestion d'infrastructure et d'exploitation locale](#63-outils-de-gestion-dinfrastructure-et-dexploitation-locale)
  - [6.4 Surveillance, alertes et tableau de bord opérationnel](#64-surveillance-alertes-et-tableau-de-bord-opérationnel)
  - [6.5 Soutien opérationnel, SLO et gestion des incidents](#65-soutien-opérationnel-slo-et-gestion-des-incidents)
  - [6.6 Reprise après sinistre et continuité des opérations](#66-reprise-après-sinistre-et-continuité-des-opérations)
- [7. Annexes et registre de preuves](#7-annexes-et-registre-de-preuves)
  - [7.1 Annexe A.1 Enjeux ouverts, risques et risque résiduel](#71-annexe-a1-enjeux-ouverts-risques-et-risque-résiduel)
  - [7.2 Annexe A.2 Preuves de concept et évaluations d'architecture](#72-annexe-a2-preuves-de-concept-et-évaluations-darchitecture)
  - [7.3 Annexe A.3 Comparaisons d'outils et arbitrage Build vs Buy](#73-annexe-a3-comparaisons-doutils-et-arbitrage-build-vs-buy)
  - [7.4 Annexe A.4 Fournisseurs, partenaires et approvisionnement IT RFx](#74-annexe-a4-fournisseurs-partenaires-et-approvisionnement-it-rfx)
  - [7.5 Annexe A.5 Registre des preuves déterministes vérifiées](#75-annexe-a5-registre-des-preuves-déterministes-vérifiées)
  - [7.6 Annexe A.6 Glossaire, langage ubiquitaire et références croisées](#76-annexe-a6-glossaire-langage-ubiquitaire-et-références-croisées)
- [8. Gouvernance du cycle de vie du SAD et listes de contrôle](#8-gouvernance-du-cycle-de-vie-du-sad-et-listes-de-contrôle)
  - [8.1 Cycle de vie du SAD et intégration au workflow d'ingénierie](#81-cycle-de-vie-du-sad-et-intégration-au-workflow-dingénierie)
  - [8.2 Workflow de rédaction assisté par IA générative et gouvernance HITL](#82-workflow-de-rédaction-assisté-par-ia-générative-et-gouvernance-hitl)
  - [8.3 Listes de contrôle finales de revue d'architecture](#83-listes-de-contrôle-finales-de-revue-darchitecture)

---

## 0. Contrôle du document, mode d'emploi et matrice des vues

### 0.1 Bloc de contrôle du document

#### Métadonnées du document

| Attribut | Valeur |
|---|---|
| **Nom de la solution / du programme** | Plateforme `Fib` (dépôt GitHub `agbruneau/Fibonacci` ; modules Go `github.com/agbruneau/Fib/*`) — Calcul exact Fibonacci & Lucas haute performance et Cockpit Web local |
| **Identifiant de projet / portefeuille** | `FIB-MONOREPO-2026` (`https://github.com/agbruneau/Fibonacci` · modules Go `github.com/agbruneau/Fib/*`) |
| **Version du SAD** | `2.0.0` *(consolidée `J7` + audit exhaustif pré-push · tag `v2.0.0`)* |
| **Statut du cycle de vie** | `Finalisation — Candidat baseline approuvée` (programme `J1`–`J7` `Fib v2.0` complet et validé à `0 CU / 0 USD` : `ISS-03c`, `ISS-04c`, `ISS-05b` clos en `J1` ; `ISS-03b` `seccomp` clos et jobs ARM64 livrés en `J2` ; `fibtitan campaign` + `scripts/campaign-win.ps1` livrés en `J3` ; transport SSH générique `--provider ssh` + garde FinOps `USD/h` + `fibcolab campaign --profile B` livrés en `J4` débloquant `ISS-02` ; `FibCockpit v1.3` livré en `J5` clôturant `ISS-04a` et `ISS-04b` avec `22` routes REST, SSE universel, checkpoints OOC, `MerkleProofTree`, pilotage SSH `USD/h` et arrêt `CTRL_CLOSE_EVENT < 3 s` ; suite de Lucas $L(N)$, `LUCC` v1, `12` vecteurs dorés GPU, `TitanCert v1.2` et mesure locale `[MESURÉ]` `F(10B)` `pair` livrés en `J6` ; chaîne de release reproductible SLSA v1 Build L2 + SBOM CycloneDX 1.5 [`.github/workflows/release.yml`](../.github/workflows/release.yml), [`CPU/Dockerfile`](../CPU/Dockerfile) multi-arch sans `apt-get` (`SOURCE_DATE_EPOCH`, garde `STR-02`), vérificateur public WebAssembly hors-ligne `GPU/cmd/titancert-wasm` (`GPU` DAG **`11/13/4`**, `0` `package.json`) + portail statique `GPU/web/verifier/` et job CI `#13 wasm-verifier-gate` livrés en `J7` ; validation complète pré-push `CPU` `92,0 %` + `GOARCH=386` `24/24` + `7/7` fuzzers, `GPU` `93,5–93,7 %` + C++20 `50/50`/`9/9` + CUDA `compute-sanitizer` `0` erreur + `3/3` fuzzers + WASM `5/5`, `Colab` `91,4 %` `109/109`, `Cockpit` `91,5–91,6 %` + Vitest `54/54` + Playwright `10/10`, et purge des plans/audits obsolètes `PLAN.md`/`PRD.md`/`CPU/Audit.md`/`Colab/coverage_local` ; tirs opt-in matériels OOC `F(1T)..F(4,39T)` suivis `[PROJETÉ]` en `ISS-01`/`ISS-02`) |
| **Niveau de confidentialité** | `Public` (dépôt Open Source sous licence Apache-2.0, zéro secret et zéro PII) |
| **Profil actif** | `GREENFIELD` (unique profil actif ; gouvernance documentaire HITL conservée en §5.8 et §8.2) |
| **Propriétaire du SAD (Solutions Architect)** | André-Guy Bruneau (`agbruneau`), Mainteneur principal et Architecte de solutions |
| **Commanditaire d'affaires (*Sponsor*)** | André-Guy Bruneau (`agbruneau`), Propriétaire du monorepo `agbruneau/Fibonacci` |
| **Date de dernière revue ARB / conception** | `2026-12-28` |
| **Prochaine date ou déclencheur de révision** | Clôture de la campagne OOC `F(1T)..F(2,42T)` (`ISS-01`), ajout d'un nouveau module/moteur, changement de contrat `FIBC`/`LUCC`/`TitanCert`, ou nouvelle décision ADR transversale |

#### Approbateurs et signataires

| Rôle / Comité | Nom et titre | Statut | Date | Référence de décision / PV |
|---|---|---|---|---|
| **Commanditaire et propriétaire de produit** | André-Guy Bruneau (`agbruneau`, Mainteneur `Fib`) | Soumis à signature finale | `2026-12-28` | Revue baseline `v2.0.0` (dépôt `agbruneau/Fibonacci`) |
| **Architecte de solutions principal** | André-Guy Bruneau (`agbruneau`) + rédaction assistée HITL (§8.2) | Validé (candidat baseline) | `2026-12-28` | Aligné sur `ADR-001`..`ADR-010` et `20` décisions locales (`18` CPU + `2` GPU) |
| **Revue d'architecture et invariants (ARB automatisé)** | Portes AST & DAG (`arch_test.go`, `invariants_test.go`, `verify_docs.go`, CI 13 jobs + `release.yml`) | Approuvé mécaniquement (`0 CU / 0 USD`) | `2026-12-28` | [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh), [`ci.yml`](../.github/workflows/ci.yml), [`release.yml`](../.github/workflows/release.yml) |
| **Sécurité et conformité (*Security Gate*)** | Portes `govulncheck@v1.7.0`, `golangci-lint@v2.15.0`, `gosec@v2.30.0`, Playwright CSP/E2E (`10/10` + WASM `5/5`) | Approuvé mécaniquement (`0 CVE`) | `2026-12-28` | `SEC-CKP-01..05`, `SEC-EXEC-01`, `SEC-CERT-01`, `SEC-P5-01..02`, `SEC-P6-01..04` (`TST-07`) |
| **Exploitation et préparation locale (*Operations Owner*)** | André-Guy Bruneau (`agbruneau`, exploitation station locale & Colab/SSH opt-in) | Validé avec réserves suivies | `2026-12-28` | Réserves `ISS-01`/`ISS-02` (campagne OOC `1T+` `[PROJETÉ]`, harnais `J3`/`J4` livrés) |

#### Historique des révisions

| Version | Date | Auteur | Résumé des modifications | ADRs / Changements liés | Approuvé par |
|---|---|---|---|---|---|
| `0.1.0` | `2026-12-24` | `agbruneau` | Ajout initial du gabarit normatif SAD dans le dépôt (`5bc5270`) | Socle documentaire | `agbruneau` |
| `1.0.0` | `2026-12-24` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Rédaction complète du SAD `Fib` (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`), profil `GREENFIELD`, 12 vues retenues, 14 diagrammes Mermaid `D01`..`D14`, traçabilité complète et audit indépendant | `ADR-001`..`ADR-010` | En revue finale mainteneur (`v1.0.0`) |
| `1.1.0` *(amorce `J1`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J1` (`P1`, tag `v1.1.0`) : purge des 19 références mortes vers les anciens PRD/PLAN de module consolidés à la racine (`PRD.md`, `PLAN.md`, archivés dans l'historique Git après complétion `J7`), clôture de `ISS-03c`, `ISS-04c` et `ISS-05b`, et alignement sur la garde mécanique `scripts/verify_docs.go` | `D-PGM-01`..`D-PGM-05` · `ISS-03c`, `ISS-04c`, `ISS-05b` | Porte `J1` (`v1.1.0`) |
| `1.1.0` *(incrément `J2`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J2` (`P4`, tag `v1.2.0`) : clôture du volet repli `seccomp` d'`ISS-03b` (chaîne I/O 3 étages `SlabFile` + `DirectPreadPoolEngine` `O_DIRECT` + sonde `io_backend_mode` zéro-`unsafe` dans `GPU/`), portage `arm64`/`aarch64` (`CPU/` + `GPU/engines/cpu/` + SHA-256 `ARMv8.2 +crypto` + `readelf -d` incluant `libaio.so`), et extension de la CI GitHub Actions de `10` à `12` jobs (`+ cpu-arm64`, `+ gpu-native-arm64` sur `ubuntu-24.04-arm`, `0 CU / 0 USD`) | `D-PGM-04`, `D-PGM-06`, `D-PGM-07` · `ISS-03b` (`seccomp`) · `CPU/docs/adr/0018-ntt-asm-amd64-arm64.md` | Porte `J2` (`v1.2.0`) |
| `1.1.0` *(consolidée `J3`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J3` (`P3`, tag `v1.3.0`) : consolidation `SAD v1.1.0` — harnais automatisé de campagne trans-téra `fibtitan campaign` (`fibtitan-campaign-v1`, télémétrie `SlabDiskTracker` `total_read_bytes`/`total_write_bytes`/`sustained_io_gbs` dans JSONL v4 `DONE`, coupe-circuits *fail-closed* TBW / débit `500B < 3,0 Go/s` / `reclaim_ratio >= 0,90` / `D-08`) et wrapper hôte Windows PowerShell 5.1 `scripts/campaign-win.ps1` (`fsutil sparse queryflag`, métrologie VHDX `t + 5 s`, `smartctl` facultatif) ; `ISS-01` et `ASM-05` conservés `[PROJETÉ]` en attente du tir opt-in local station RTX 5080 Profil A (`0 CU`) | `D-PGM-04`, `D-PGM-08` · `ISS-01`, `ASM-05` *(prêts pour tir opt-in)* | Porte `J3` (`v1.3.0`) |
| `1.5.0` *(amorce `J4`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J4` (`P5`, tag `v1.4.0`) : amorce `SAD v1.5.0` — second backend `SSHClient` `0-dep` sur `colabcli.Client` (`--provider ssh`, options OpenSSH durcies, `0` shell, `remote_agent.py` confiné sur `work_dir` + trames `stdin`), garde FinOps `USD/h` (`--yes-spend-usd`, `--hourly-rate-usd`, `--max-usd <= 100.0`, `--timeout <= 12h`, `--campaign-timeout <= 24h`), détection `x86_64`/`aarch64` + `io_backend_mode`, `fibcolab campaign --profile B` (`CampaignReport`), fumée opt-in [`Colab/scripts/ssh_smoke_optin.sh`](../Colab/scripts/ssh_smoke_optin.sh) (`exit 2` sans `FIBCOLAB_LIVE_SSH=1`) et déblocage opérationnel d'`ISS-02` (en attente de tir NVMe opt-in) | `D-PGM-09`, `D-PGM-10` · `ISS-02` *(débloqué pour tir NVMe opt-in)* | Porte `J4` (`v1.4.0`) |
| `1.5.0` *(consolidée `J5`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J5` (`P2`, tag `v1.5.0`) : consolidation `SAD v1.5.0` — `FibCockpit v1.3` avec progression `stderr` `[worker]` → SSE universelle (`fibcalc -progress-stderr`, `fibtitan inproc`, `fibcolab` 7 phases + relais, throttling SSE `>= 200 ms`, clôture **`ISS-04a`**), API REST `20 → 22` routes (`GET`/`DELETE /api/v1/checkpoints` confinés `os.OpenRoot` + `wsl_supervisor.py`), preuve structurée `merkle_proof` + inspecteur visuel SVG pur [`MerkleProofTree.tsx`](../Cockpit/web/src/components/MerkleProofTree.tsx) (`0` style inline), pilotage `--provider ssh` (`USD/h`, `<= 12h`, `ColabConfirmModal` unifiée `CU`/`USD` + double barrière `400`), arrêt parallèle Windows `CTRL_CLOSE_EVENT` `< 3 s` (`SSEHub.Close()` + flush synchrone `CANCELED < 500 ms` dans `jobs.jsonl`, `allowedProcs` inchangé, clôture **`ISS-04b`**), et suite Playwright E2E étendue `6 → 9` tests (`0 CU / 0 USD`) | `D-PGM-11`, `D-PGM-12` · clôture `ISS-04a`, `ISS-04b` | Porte `J5` (`v1.5.0`) |
| `2.0.0` *(amorce `J6`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J6` (`P7`, tag `v1.6.0`) : amorce `SAD v2.0.0` — suite de Lucas $L(N)$ et mode simultané `pair` (`--sequence fib\|lucas\|pair`) sur les `4` modules (`CPU/`, `GPU/` `R0..R3` + workers C++20/CUDA, `Colab/`, `Cockpit/`), trame binaire canonique `LUCC` v1 (`24+8L`, `1 <= Bitlen <= 2^61`, `FIBTITAN-LUCAS-BOUNDARY-V1`, `6` vecteurs dorés `GPU/contracts/lucas_*.lucc` portant le total à `12` GPU / `38` monorepo), attestation `TitanCert v1.2` (`FIBTITAN-CERT-V1.2`, séparation stricte des clés, plafonds `4096`/`6144` o, identité de Pell `lucas_identity_ok`, `ExactBitlenLucas` Q128, Binet `832` bits sans $\sqrt{5}$, Merkle `16M`, Ed25519 `v1.1`+`v1.2`), suite `scripts/test-interop.{sh,ps1}` étendue (étapes `7..9`, `3` témoins négatifs `PROTO-04`), Playwright E2E `10/10`, mesure locale `[MESURÉ]` `F(10B)` `pair` (`GPU CUDA 2,72 s / 2,27 GiB` vs `CPU 11,41 s`, `CERT_COMPARE: MATCH`, `0 CU`, `0 o` `D-08`) validant `RSK-PGM-11`, et DAGs intacts (`24/49`, `10/11/4`, `9/10/5`, `10/22/2`) | `D-PGM-13`, `D-PGM-14`, `RSK-PGM-11` · [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) | Porte `J6` (`v1.6.0`) |
| `2.0.0` *(consolidée `J7`)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Jalon `J7` (`P6`, tag `v2.0.0`) : consolidation finale `SAD v2.0.0` — [`CPU/Dockerfile`](../CPU/Dockerfile) multi-arch reproductible (`FROM --platform=$BUILDPLATFORM`, `0` `apt-get`, `SOURCE_DATE_EPOCH`, garde `STR-02` `Makefile`↔`Dockerfile` dans `CPU/internal/invariants_test.go`), vérificateur cryptographique public WebAssembly `GPU/cmd/titancert-wasm` (`verifier.go` + `main_wasm.go` + `main_stub.go`, `0-dep`, faisant évoluer le DAG `GPU/` vers **`11` paquets / `13` arêtes / `4` feuilles pures**) + portail statique hors-ligne `GPU/web/verifier/` (`0` `package.json`, ES2022 `// @ts-check`, CSP `'wasm-unsafe-eval'`, `File.slice()` `16 MiB` $O(1)$ RAM, `0` CDN), harnais cross-OS `scripts/test-wasm-verifier.{sh,ps1}` + job CI **`#13 wasm-verifier-gate`** (`13` jobs CI `0 CU / 0 USD`), et chaîne de release reproductible [`.github/workflows/release.yml`](../.github/workflows/release.yml) (tags SemVer stables hors pré-versions `-*`, dry-run `workflow_dispatch`, 100 % actions épinglées par SHA 40 caractères, double build reproductible `fibcalc`, `SHA256SUMS.txt`, `4` SBOM CycloneDX 1.5 JSON, `LICENSE`+`NOTICE` dans chaque archive et provenance **SLSA v1 Build L2** vérifiable par `gh attestation verify <archive> --repo agbruneau/Fibonacci`) | `D-PGM-15`, `D-PGM-16`, `SEC-P6-01`..`SEC-P6-04`, `STR-02` · [`release.yml`](../.github/workflows/release.yml) | Porte `J7` (`v2.0.0`) |
| `2.0.0` *(audit exhaustif pré-push)* | `2026-12-28` | `agbruneau` (avec assistance IA gouvernée HITL §8.2) | Synchronisation intégrale du SAD `v2.0.0` avec l'état vérifié du dépôt `agbruneau/Fibonacci` après purge (`PLAN.md`, `PRD.md`, `CPU/Audit.md`, `Colab/coverage_local`) et campagne complète de tests (`CPU` `92,0 %` + `GOARCH=386` `24/24` + `7/7` fuzzers, `GPU` `93,5–93,7 %` + C++20 `50/50`/`9/9`/`93,60 %` + CUDA `compute-sanitizer` `0` + `3/3` fuzzers `11,8M` execs + WASM `5/5`, `Colab` `91,4 %` `109/109`, `Cockpit` `91,5–91,6 %` + Vitest `54/54` + Playwright `10/10`, interop `9/9`) : alignement `20` ADRs locales, `22` routes REST, `8` sous-commandes `fibtitan`, `10` sous-commandes `fibcolab`, `13` jobs CI, `38` vecteurs dorés, `58` primitives ASM `CPU` (`amd64`/`arm64`), `201` lignes `wsl_supervisor.py` / `523` lignes `remote_agent.py`, `44` gardes AST, `LUCC` v1/`TitanCert v1.2`/`--provider ssh` et glossaire `v2.0.0` | `ADR-001`..`ADR-010`, `CPU 0001`–`0018`, `GPU 0001`–`0002`, `RSK-PGM-11` | `verify_docs.go` (`6/6`) & `check.ps1 -RootOnly` |

#### Index des dépôts de preuves liés (Documentation en couches)

| Couche d'artefacts | Contenu hébergé hors SAD | Dépôt / Lien versionné | Version / Étiquette approuvée | Propriétaire |
|---|---|---|---|---|
| **Vue d'ensemble monorepo et licences** | Comparatif 4 modules, preuves `F(10B)` 3 voies, attributions Apache-2.0 / BSD-3-Clause | [`README.md`](../README.md), [`LICENSE`](../LICENSE), [`NOTICE`](../NOTICE) | Unification 4 voies (`v2.0.0`) | `agbruneau` |
| **Exigences détaillées produit et ingénierie** | Programme unifié `Fib v2.0`, exigences `EF-*`/`ENF-*`/`SEC-*`, planification atomique `J1`–`J7` et guides de module (`Colab/`, `Cockpit/`) | [`Colab/README.md`](../Colab/README.md), [`Cockpit/README.md`](../Cockpit/README.md) *(anciens `PRD.md` `v1.2.0` et `PLAN.md` `v2.0` archivés dans l'historique Git)* | `v2.0.0` | `agbruneau` |
| **Registre des ADRs locales** | 18 ADRs locales `CPU/` (`0001`–`0018`, dont `0018` NTT ASM `amd64`/`arm64`) et 2 ADRs normatives `GPU/` (`0001` v2.2 `D-01`..`D-10`, `0002` Lucas / `LUCC` v1 / `TitanCert v1.2`) | [`CPU/docs/adr/`](../CPU/docs/adr/), [`GPU/docs/adr/0001-architecture-fibtitan.md`](../GPU/docs/adr/0001-architecture-fibtitan.md), [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) | `CPU 0001`–`0018` · `GPU 0001`–`0002` | `agbruneau` |
| **Conception technique, algorithmes et contrats** | Architecture `CPU/`, FFT/NTT, calibration, portabilité, codecs `FIBC` v1 & `LUCC` v1, `TitanCert v1.1/v1.2`, IPC JSONL v4, API `/api/v1/*`, vérificateur `titancert-wasm` | [`CPU/docs/ARCH.md`](../CPU/docs/ARCH.md), [`CPU/internal/fibc/format.go`](../CPU/internal/fibc/format.go), [`GPU/internal/protocol/protocol.go`](../GPU/internal/protocol/protocol.go), [`Cockpit/internal/api/server.go`](../Cockpit/internal/api/server.go) | Alignement `go 1.26.1` | `agbruneau` |
| **Code applicatif, DAG et invariants AST** | Bijections de graphes d'imports et `44` gardes d'invariants combinées (`9` CPU + `14` GPU + `10` Colab + `11` Cockpit, dont `STR-02` `Dockerfile`↔`Makefile`) + `scripts/verify_docs.go` (`6/6`) | [`CPU/internal/arch_test.go`](../CPU/internal/arch_test.go), [`GPU/internal/arch_test.go`](../GPU/internal/arch_test.go), [`Colab/internal/arch_test.go`](../Colab/internal/arch_test.go), [`Cockpit/internal/arch_test.go`](../Cockpit/internal/arch_test.go), [`scripts/verify_docs.go`](../scripts/verify_docs.go) | `24/49`, `11/13/4`, `9/10/5`, `10/22/2` | `agbruneau` |
| **Preuves de tests, CI, releases SLSA et interopérabilité** | CI 13 jobs (`+ cpu-arm64`, `+ gpu-native-arm64`, `+ wasm-verifier-gate`), chaîne de release SLSA v1 Build L2 + SBOM CycloneDX 1.5, portes locales, interop croisée `FIBC`/`LUCC`/`sci`/`TitanCert`, harnais WASM hors-ligne, baseline `benchstat` | [`.github/workflows/ci.yml`](../.github/workflows/ci.yml), [`.github/workflows/release.yml`](../.github/workflows/release.yml), [`scripts/check.ps1`](../scripts/check.ps1), [`scripts/check.sh`](../scripts/check.sh), [`scripts/test-interop.ps1`](../scripts/test-interop.ps1), [`scripts/test-wasm-verifier.ps1`](../scripts/test-wasm-verifier.ps1), [`CPU/docs/audits/bench-baseline.txt`](../CPU/docs/audits/bench-baseline.txt) | `2026-12-28` (`v2.0.0`) | `agbruneau` |
| **Exploitation locale et campagnes** | Harnais automatisé `fibtitan campaign` (`fibtitan-campaign-v1`), wrapper hôte `scripts/campaign-win.ps1` (Profil A/B), transport SSH `fibcolab campaign --profile B`, Docker distroless, fumées distantes opt-in, notebook Colab | [`GPU/README.md`](../GPU/README.md), [`CPU/Dockerfile`](../CPU/Dockerfile), [`Colab/scripts/remote_smoke_optin.sh`](../Colab/scripts/remote_smoke_optin.sh), [`Colab/scripts/ssh_smoke_optin.sh`](../Colab/scripts/ssh_smoke_optin.sh), [`Colab/notebooks/fibcolab_ondemand.ipynb`](../Colab/notebooks/fibcolab_ondemand.ipynb) | Politique `0 CU / 0 USD` & `D-08` | `agbruneau` |

---

### 0.2 Mode d'emploi rapide et conventions du document

#### Objectifs normatifs du SAD

Ce document satisfait les six finalités normatives suivantes pour la plateforme `Fib` :

- [x] Communiquer la solution de bout en bout (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) dans un langage clair reliant objectifs de calcul/vérification et choix techniques.
- [x] Présenter les 12 vues d'architecture retenues démontrant fiabilité, sécurité locale, performance mesurée et scalabilité jusqu'à $N = 2{,}5 \times 10^{18}$.
- [x] Assurer une traçabilité vérifiable de bout en bout entre décisions (`ADR`), capacités (`CAP`), exigences (`REQ`/`NFR`), composants (`CMP`), interfaces (`INT`), menaces (`THR`), risques (`RSK`), preuves (`TST`) et mesures (`MET`).
- [x] Fournir toutes les vues nécessaires à la maintenance, aux évolutions de moteurs, aux tests cross-OS et au déploiement local/Colab.
- [x] Préciser les contraintes de capacité (RAM, VRAM WDDM, disques Profils A/B, TBW SSD) et les règles budgétaires FinOps (`0 CU` par défaut).
- [x] Définir les mécanismes d'exploitation, de reprise (`--resume`, `leases.json`), d'arrêt gracieux et de purge disque (`D-08`).

#### Profil retenu et justification de l'élagage

Le profil actif unique de ce SAD est **`GREENFIELD`** : les quatre modules du monorepo `Fib` constituent une plateforme déterministe de calcul scientifique haute performance et un cockpit Web local conçus de zéro. Conformément à la règle du gabarit consistant à ne conserver que les blocs applicables, les volets conditionnels suivants ont été élagués :

| Profil non retenu | Motif d'exclusion vérifié dans le dépôt | Traitement appliqué dans ce SAD |
|---|---|---|
| **Migration Cloud** | Aucun parc applicatif ni centre de données patrimonial n'est migré vers un fournisseur cloud ; Google Colab est un accélérateur éphémère opt-in à `0 CU` par défaut. | Suppression des grilles 7R/8 options, de la migration de serveurs et des fiches multi-applications ; conservation de §4.5.3 adapté au modèle hybride local + Colab éphémère. |
| **Modernisation Legacy** | Aucun système mainframe, code COBOL ni dette patrimoniale en coexistence transitoire. | Suppression du diagnostic 4 axes, de l'état transitoire/bascule legacy (§4.2.5) et des *runbooks* triple-état ; §5.3 et §5.5 sont adaptés à l'évolution de formats et à la coexistence multi-moteurs. |
| **GenAI / Agentic AI (runtime)** | **Zéro** LLM, RAG, mémoire vectorielle, serveur MCP, lien A2A ou comportement probabiliste au runtime dans `CPU/`, `GPU/`, `Colab/` ou `Cockpit/` : les calculs et vérifications sont **100 % mathématiquement déterministes**. | Suppression de tous les blocs runtime IA (§3.2, §4.3.3, §4.4.2, §6.7, `THR-AI-*`, `NFR-AI-*`, `TL-*`, `EVD-*`, liste Well-Architected Agentic). **Exception justifiée** : conservation de §5.8 (gouvernance SDLC/AI-DLC de l'assistance au développement) et §8.2 (gouvernance HITL de rédaction documentaire assistée par IA), ainsi que reconversion de §7.5 (Annexe A.5) en registre des preuves déterministes vérifiées. |

#### Conventions de rédaction, d'identifiants et discipline épistémique

- **Langue** : français canadien pour la prose, les tableaux et les schémas ; termes techniques, commandes, drapeaux CLI et identifiants de code conservés en anglais (`Fast Doubling`, `Out-of-Core`, `fetch() streaming SSE`, `io_uring`, `PUNCH_HOLE`, `CrossOriginProtection`).
- **Chaîne d'identifiants de traçabilité** : `OBJ-01`..`OBJ-06` · `CAP-01`..`CAP-08` · `REQ-01`..`REQ-12` · `NFR-001`..`NFR-009` · `ASM-01`..`ASM-06` · `CON-01`..`CON-08` · `DEP-01`..`DEP-07` · `ADR-001`..`ADR-010` · `CMP-01`..`CMP-10` · `INT-01`..`INT-09` · `THR-01`..`THR-10` · `RSK-01`..`RSK-08`, `RSK-PGM-11` · `ISS-01`..`ISS-05` · `TST-01`..`TST-10` · `MET-01`..`MET-10` · `POC-01`..`POC-04`. Les `20` décisions locales propres à `CPU/` (`0001`–`0018`) et `GPU/` (`0001`–`0002`) sont citées par lien relatif et libellé explicite (« décision locale CPU `0017` », « décision locale CPU `0018` », « décision locale GPU `0001` », « décision locale GPU `0002` ») afin de préserver la bijection stricte du registre transversal `ADR-001`..`ADR-010`.
- **Discipline épistémique** : chaque affirmation chiffrée distingue **`[VÉRIFIÉ]`** (inspecté directement dans le code ou les configurations du dépôt), **`[MESURÉ]`** (relevé empirique consigné dans les README, PRD ou baselines) et **`[PROJETÉ]`** (estimation analytique non encore exécutée en direct, notamment les paliers OOC `F(1T)..F(4,39T)`).
- **Schématisation en code** : les **14 diagrammes Mermaid** (`D01`..`D14`) sont versionnés directement dans ce fichier (`flowchart`, `sequenceDiagram`, `erDiagram`, zéro balise HTML, libellés entre guillemets) afin d'évoluer dans les mêmes revues Git que le code.

---

### 0.3 Matrice des vues du SAD

Les **12 vues** pertinentes pour le profil `GREENFIELD` de `Fib` (7 vues de base + 5 vues optionnelles transversales) sont retenues ; la vue conditionnelle GenAI/Agentic AI au runtime est explicitement exclue.

#### Carte des vues du SAD et parties prenantes (`D01`)

```mermaid
flowchart TB
    subgraph BASE["7 vues de base du SAD"]
        V_BUS["Vue Affaires"]
        V_LOG["Vue Logique"]
        V_PRO["Vue Processus (Kruchten 4+1)"]
        V_IMP["Vue Implantation et Développement"]
        V_DAT["Vue Données"]
        V_DEP["Vue Déploiement"]
        V_OPS["Vue Opérationnelle"]
    end

    subgraph OPT["5 vues transversales retenues"]
        V_SCE["Vue Scénarios et Cas d'usage"]
        V_PHY["Vue Physique (Station Win11 / WSL2 / GPU)"]
        V_NET["Vue Réseau (Loopback et Egress Colab)"]
        V_SEC["Vue Sécurité et Contrôles STRIDE"]
        V_FIN["Vue Coûts, FinOps 0 CU et Green IT"]
    end

    subgraph GOV["Gouvernance documentaire"]
        V_HITL["Workflow HITL rédaction SAD (§8.2)"]
    end

    subgraph STK["Parties prenantes Fib"]
        S_MAINT["Mainteneur et Architecte principal"]
        S_HPC["Utilisateurs HPC et chercheurs locaux"]
        S_DEV["Contributeurs Go, C++20, CUDA et Web"]
        S_SEC["Auditeurs sécurité et portes CI"]
    end

    V_BUS --> S_MAINT
    V_SCE --> S_HPC
    V_FIN --> S_MAINT
    V_LOG --> S_DEV
    V_PRO --> S_DEV
    V_IMP --> S_DEV
    V_DAT --> S_DEV
    V_DAT --> S_SEC
    V_SEC --> S_SEC
    V_DEP --> S_HPC
    V_PHY --> S_HPC
    V_NET --> S_SEC
    V_OPS --> S_MAINT
    V_HITL --> S_MAINT
```

| Vue d'architecture | Statut | Préoccupations couvertes dans `Fib` | Parties prenantes cibles | Section(s) du SAD | Diagrammes / Artefacts | Incluse |
|---|---|---|---|---|---|---|
| **Business view** | Base | Objectifs `OBJ-01`..`OBJ-06`, capacités `CAP-01`..`CAP-08`, exigences `REQ-01`..`REQ-12`, contraintes et NFRs `NFR-001`..`NFR-009` | Mainteneur, utilisateurs HPC, contributeurs | §0.3, §1, §2 | `D01`, `D02`, `D03` | [x] |
| **Logical view** | Base | 4 modules boîte noire, composants `CMP-01`..`CMP-10`, architecture d'information (7 vues Cockpit) et séparation des moteurs | Architecte, développeurs Go/C++/CUDA/Web | §3.1, §4.1, §4.2 | `D04`, `D05`, `D06`, `D07` | [x] |
| **Process view (Kruchten 4+1)** | Base | Ordonnanceur FIFO/sémaphores (`gpuLocalSem`, `heavyLocalSem`, `colabSem`, `engineBuildMu`), pont `wsl_supervisor.py`, IPC JSONL v4 Commit-Then-Challenge et streaming `fetch()` SSE | Développeurs, ingénieurs performance | §4.2.4 | `D08` | [x] |
| **Vue d'implantation / développement** | Base | Bijections DAG (`CPU` `24/49`, `GPU` `11/13/4`, `Colab` `9/10/5`, `Cockpit` `10/22/2`), isolation 4 voies, `//go:embed`, `titancert-wasm`, `tools.env` | Contributeurs, mainteneur, CI | §4.2.3, §5.1 | `D07`, table §4.2.3, 4 `arch_test.go` | [x] |
| **Data view** | Base | Trames binaires `FIBC` v1 & `LUCC` v1 (`24+8L`), `sci61` $O(1)$, `TitanCert v1.1/v1.2`, Merkle RFC 6962, checkpoints `fibtitan-ckpt-v1`, `jobs.jsonl`, `leases.json`, règle `D-08` | Développeurs, auditeurs cryptographiques | §4.3 | `D09`, tables §4.3.1–§4.3.2 | [x] |
| **Deployment view** | Base | Topologie locale Windows 11 (`cockpit.exe` `127.0.0.1`) + WSL2 Ubuntu 24.04 (`ext4` + RTX 5080 WDDM) + débordement Colab/SSH éphémère | Utilisateurs locaux, mainteneur | §4.5 | `D11` | [x] |
| **Operational view** | Base | Portes qualité locales/CI (`0 CU / 0 USD`), observabilité `doctor`/`auth-check`/SSE, campagnes `fibtitan campaign` / `scripts/campaign-win.ps1`, gestion d'incidents, reprise `--resume`, cycle de vie SAD et HITL | Mainteneur, exploitation locale | §6, §8 | `D13`, `D14`, tables §6.1–§6.6 | [x] |
| **Scenarios / Use-case view (+1 Kruchten)** | Optionnelle | Parcours bout en bout : pré-vol `0 CU / 0 USD`, calcul `F(N)`/`L(N)`/`pair` CPU/GPU/Colab/SSH, vérification `CompareCerts` & WASM, exceptions fail-closed et purge `D-08` | Utilisateurs HPC, QA, UX | §2.3, §4.1 | `D03`, `D05` | [x] |
| **Physical architecture view** | Optionnelle | Station de référence (Core Ultra 9 275HX 24T, 63,38 GiB DDR5, RTX 5080 16 Go, NVMe Profil A `~412 GiB` / Profil B `>= 1 To`) et 7 profils VM Colab / VM SSH NVMe | Ingénieurs performance, utilisateurs | §4.5.1, §4.5.3 | `D11` | [x] |
| **Network architecture view** | Optionnelle | Confinement loopback strict `127.0.0.1`, pont interne `wsl.exe` sans shell, egress HTTPS/SSH (ADC Colab & OpenSSH durci `--provider ssh`), zéro port entrant et zéro CDN | Sécurité, mainteneur | §4.4.1, §4.5.1, §4.6.2 | `D10`, `D11`, `D12` | [x] |
| **Security (controls) architecture view** | Optionnelle | `SEC-CKP-01..05`, `SEC-EXEC-01`, `SEC-CERT-01`, `SEC-P5-01..02`, `SEC-P6-01..04`, `X-Cockpit-Token`, `CrossOriginProtection`, `os.Root`, Ed25519 `/dev/shm` `0600`, registre STRIDE `THR-01`..`THR-10` | Sécurité, auditeurs | §4.6 | `D12`, registre `THR-01`..`THR-10` | [x] |
| **Cost & FinOps view** | Optionnelle | Politique `0 CU / 0 USD` local/CI, barèmes CU/h (`L4 3,09`, `A100 13,10`) et garde `USD/h` (`--max-usd <= 100,0`), double barrière `--max-cu`/`--max-usd`, protection SMART TBW SSD et Green IT | Mainteneur, utilisateurs Colab/SSH | §4.7 | Tables §4.7.1–§4.7.3 | [x] |
| **Vues GenAI / Agentic AI (runtime)** | Conditionnelle | Non applicable : aucun modèle IA ni agent n'est invoqué au runtime dans `Fib` (seule la gouvernance HITL de rédaction du SAD est active en §8.2) | Sans objet au runtime | Exclue (justifiée §0.2 ; HITL doc en §5.8 & §8.2) | `D14` (rédaction documentaire uniquement) | [ ] |

---

## 1. Vue d'ensemble de la solution

### 1.1 Sommaire exécutif et vue d'ensemble

#### Synthèse décisionnelle exécutive (lecture ≤ 5 minutes)

| Élément | Synthèse |
|---|---|
| **Problème d'affaires et coût du statu quo** | Calculer et prouver cryptographiquement des nombres de Fibonacci géants ($F(N)$ jusqu'à $N = 2{,}5 \times 10^{18}$) expose trois risques majeurs en approche naïve : divergence silencieuse entre moteurs arithmétiques sans format d'échange binaire commun, saturation brutale du disque ou du budget cloud (Compute Units Colab) et fragmentation ergonomique entre CLI Windows, workers WSL2/CUDA et sessions distantes. |
| **Décision et approche recommandées** | Unifier la plateforme dans le monorepo **`agbruneau/Fibonacci`** (préfixe Go `github.com/agbruneau/Fib/*`) structuré en **4 modules Go `1.26.1` isolés en boîte noire** (zéro import croisé verrouillé par AST) : `CPU/` (**FibCalc** Go + ASM `amd64` BMI2/ADX & `arm64` + GMP opt-in), `GPU/` (**FibTitan** Go 0-dep + C++20 `x86-64-v3`/`aarch64` + CUDA C++20 + Out-of-Core I/O 3 étages `io_uring` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise` + vérificateur WebAssembly hors-ligne `titancert-wasm`), `Colab/` (**FibColab** Go 0-dep, orchestration éphémère opt-in `--provider colab\|ssh`) et `Cockpit/` (**FibCockpit v1.3** Go 0-dep + SPA React `19.3.1` embarquée par `//go:embed` sur `127.0.0.1`, `22` routes REST), reliés par des contrats partagés octet par octet : **`FIBC` v1 / `LUCC` v1** et **`TitanCert v1.1 / v1.2`** (`ADR-001`..`ADR-010`). |
| **Valeur utilisateur et résultats mesurés** | `[MESURÉ]` Parité cryptographique `64/64` SHA-256 et `CERT_COMPARE: MATCH` vérifiée à **3 voies / 4 moteurs** sur `F(10B)` (`2,03 s` RTX 5080 local, `8,13–8,78 s` CPU local nu / `9,54 s` wall certifié, `11,04 s` Colab T4 CUDA, `40,61 s` Colab CPU) ainsi qu'en mode simultané **`pair` (`F(10B)`+`L(10B)`, `TitanCert v1.2`)** (`2,72 s` GPU CUDA / `2,27 GiB` vs `11,41 s` CPU, `0 CU`) ; **`F(100B)`** calculé en **`22,43–23,91 s`** sur GPU (`0` disque) et **`1m 59,78 s`** sur CPU Direct (`2m 35,72 s` Compact `<= 28,32 GiB`) ; **`F(500B)`** prouvé en Out-of-Core CUDA en **`25m 33,7 s`** (`80,82 GiB` transitoires, **`0 o` résiduel `D-08`**). Couverture bloquante mesurée sur les 4 modules (`CPU` `92,0 %` + `GOARCH=386` `24/24`, `GPU` `93,5–93,7 %` + C++20 `93,60 %` + CUDA `compute-sanitizer` `0` erreur + `3/3` fuzzers + WASM `5/5`, `Colab` `91,4 %`, `Cockpit` `91,5–91,6 %` + Vitest `54/54` + Playwright `10/10`) et `0` CVE `govulncheck`. |
| **Investissement, TCO / OpEx estimés** | **`0 CU / 0 USD` (0 $ OpEx cloud)** pour l'ensemble des calculs locaux, du cockpit, des builds, des 13 jobs CI et de `.github/workflows/release.yml` (`ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`). L'usage distant est strictement opt-in, plafonné par défaut à `--max-cu 10.0` sur Colab (`0,04 CU` run `F(10B)` `cross-verify`, `0,07 CU` campagne totale, `0` orphelin) et `--max-usd 5.00` (`<= 100,0`) sur `--provider ssh` — voir §4.7. |
| **Risque majeur et mesure d'atténuation** | Saturation du disque local Profil A (`C:` `~412 GiB` utiles), usure SSD TBW et décalage potentiel entre projections `[PROJETÉ]` et mesures réelles pour la campagne OOC `F(1T)..F(4,39T)` (`RSK-01`, `RSK-03`, `RSK-08`). Atténués par la garde *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))` avec marge `35 GiB`, la règle `D-08` (`PUNCH_HOLE` + `unlink` + restitution `SparseFile`), la validation déterministe `--leaf-limbs 64`, le harnais `fibtitan campaign` / `scripts/campaign-win.ps1` et le suivi SMART TBW avant tout tir multi-téra. |
| **Prochaine étape et décision demandée (*Ask*)** | Approuver cette baseline **`SAD v2.0.0`** comme référence d'architecture du monorepo `agbruneau/Fibonacci`, puis autoriser l'exécution séquentielle des campagnes opt-in Profil A (`scripts/campaign-win.ps1`, `F(1T)..F(2,42T)`, `ISS-01`, `0 CU`) et Profil B NVMe (`fibcolab campaign --profile B`, `F(3,21T)..F(4,39T)`, `ISS-02`) pour convertir les cibles `[PROJETÉ]` en mesures vérifiées. |

#### Récit de bout en bout de la solution

Un utilisateur local ouvre l'exécutable autonome `cockpit.exe` (sur `http://127.0.0.1:8787`, hors-ligne absolu) ou invoque directement les binaires CLI `fibcalc`, `fibtitan` ou `fibcolab` (et peut vérifier hors-ligne tout certificat/flux binaire via le portail statique WebAssembly `GPU/web/verifier/`). Le parcours nominal commence toujours à **`0 CU / 0 USD`** par le diagnostic matériel (`doctor` Windows + WSL2 `/var/tmp`, `auth-check` Colab) et la planification pré-vol (`plan`), qui calculent en $O(1)$ la taille exacte `ExactBitlen`/`ExactBitlenLucas` (128 bits, sans `float64`), le régime (`R0`..`R3`), le pic RAM/VRAM/disque et le pire cas CU/USD. L'utilisateur lance ensuite un calcul unique, une liste ou une comparaison multi-moteurs en mode `fib`, `lucas` ou `pair` (`--sequence fib|lucas|pair`) : l'ordonnanceur `FibCockpit v1.3` protège la machine locale par des sémaphores de ressources (`gpuLocalSem`, `heavyLocalSem`, `colabSem`) et un verrou de build (`engineBuildMu`), diffuse l'avancement universel (`stderr` `[worker]`) par `fetch()` streaming SSE authentifié (`X-Cockpit-Token`, throttling `<= 5 Hz`), et délègue sans shell aux moteurs en boîte noire (`fibcalc.exe`, `fibtitan.exe` ou workers WSL2 sous `wsl_supervisor.py`). En mode distant opt-in (`--provider colab` ou `--provider ssh`), la double barrière (`ColabConfirmModal` unifiée `CU`/`USD` + `confirm_spend_cu`/`confirm_spend` + `--yes-spend-cu`/`--yes-spend-usd` + `--max-cu`/`--max-usd`) encadre l'exécution distante signant `TitanCert v1.1/v1.2` via une graine Ed25519 en `/dev/shm` (`0600`), suivie d'une vérification locale native (`fibtitan verify` / `fibcalc -compare-cert`), d'une purge distante et de la libération garantie (`SessionLease` + `leases.json` sur Colab, ou notice explicite de résiliation manuelle fournisseur sur SSH). En cas d'exception (ressources insuffisantes -> rejet *fail-closed* code `4` ; annulation utilisateur -> Job Object Windows, fermeture `stdin` `wsl_supervisor.py`, `CTRL_BREAK_EVENT` `35s` ou arrêt parallèle `CTRL_CLOSE_EVENT < 3 s` ; divergence cryptographique -> code `3`), la règle **`D-08`** garantit la libération intégrale des fichiers temporaires (`0 o` résiduel de spill, de checkpoint non conservé ou de `.fibc`/`.lucc` hors export opt-in).

#### Diagramme de vue d'ensemble de la solution — Contexte système (`D02`)

```mermaid
flowchart LR
    subgraph EXT_IN["Utilisateurs et déclencheurs"]
        U1["Utilisateur local (Navigateur Edge / Chrome)"]
        U2["Opérateur CLI / TUI (PowerShell / WSL2)"]
        U3["CI GitHub Actions (13 jobs + release.yml SLSA 0 CU / 0 USD)"]
    end

    subgraph SOL["Plateforme Fib (agbruneau/Fibonacci — 4 modules Go 1.26.1 isolés)"]
        CKP["FibCockpit v1.3 (Cockpit/ — 127.0.0.1 //go:embed)"]
        CPU["FibCalc (CPU/ — Go, ASM amd64/arm64, GMP opt-in)"]
        GPU["FibTitan (GPU/ — Go 0-dep, C++20, CUDA OOC, WASM)"]
        COL["FibColab (Colab/ — Orchestrateur 0-dep Colab & SSH)"]
        CONTR["Contrats partagés (FIBC v1, LUCC v1, sci61, TitanCert v1.1/v1.2)"]
    end

    subgraph EXT_OUT["Ressources locales et externes"]
        HW["Station locale (CPU 24T, 64 GiB RAM, RTX 5080, WSL2 ext4)"]
        CLOUD["VM distante opt-in (Google Colab ADC ou SSH NVMe)"]
        ART["Artefacts locaux (certs/, exports/, jobs.jsonl, leases.json)"]
    end

    U1 -->|"HTTP loopback + X-Cockpit-Token"| CKP
    U2 --> CPU
    U2 --> GPU
    U2 --> COL
    U3 -->|"Portes check.* + test-interop.* + wasm"| SOL
    CKP -->|"Boîte noire 0 shell"| CPU
    CKP -->|"Win11 / wsl_supervisor.py"| GPU
    CKP -->|"Double barrière 0 CU / 0 USD"| COL
    CPU --> CONTR
    GPU --> CONTR
    COL -->|"Cross-build + cross-verify"| CPU
    COL -->|"Cross-build + engines.tar.gz"| GPU
    CPU --> HW
    GPU --> HW
    COL -.->|"colab CLI ADC / OpenSSH durci (Opt-in)"| CLOUD
    CKP --> ART
    CONTR --> ART
```

---

### 1.2 Objectif de la solution et résultats mesurables

| ID | Objectif d'affaires / OKR | Indicateur clé (*Key Result*) | Référence (*Baseline*) | Cible mesurable | Échéance | Méthode de mesure | Validé par |
|---|---|---|---|---|---|---|---|
| `OBJ-01` | Garantir l'exactitude mathématique et la parité cryptographique multi-moteurs | Taux de parité SHA-256 `FIBC` v1 / `LUCC` v1, `BoundarySHA256`, Merkle `16 MiB`, identité de Pell et `CompareCerts` entre `CPU/`, `GPU/` et `Colab/` | Zéro format binaire ou oracle commun avant unification | `100 %` (`64/64` hex exacts, `0` conversion base 10, `VERIFIED_END_TO_END` sur `.fibc`/`.lucc`) — `[MESURÉ]` atteint jusqu'à `100B` (`CPU`×`GPU`), `10B` 3 voies / 4 moteurs et `10B` `pair` (`TitanCert v1.2`) | Livré `2026-12` (maintenu à chaque commit) | `TST-03`, `MET-04` (`scripts/test-interop.*`) | `agbruneau` & CI |
| `OBJ-02` | Fournir des performances de calcul de pointe en local à `0 CU` | Temps mur `F(10B)`, `F(100B)`, `F(500B)` OOC et trajectoire `F(1T..2T)` | `CPU/` limité `< 10B` (OOM Fermat `> 128 GiB` avant décision locale CPU `0017`) | `[MESURÉ]` `F(100B)` `<= 25 s` GPU (`22,4–23,9 s`) & `< 2m 15s` CPU (`1m 59,8 s` WSL2) ; `F(500B)` OOC `25m 33,7 s` ; `[PROJETÉ]` `F(1T..2T) <= 60 min` | `100B`/`500B` livrés ; `1T..2T` campagne `ISS-01` | `TST-06`, `MET-01`, `MET-02` (`benchstat`, chronos live) | `agbruneau` |
| `OBJ-03` | Imposer une discipline budgétaire stricte `0 CU / 0 USD` par défaut sur Colab et SSH | Coût CU/USD des tests/CI/diagnostics et nombre de sessions orphelines | Risque de fuite de VM cloud et facturation involontaire en usage ad hoc | `0 CU / 0 USD` sur `100 %` des tests/CI/démarrages ; `0` session orpheline résiduelle ; plafonds `--max-cu 10.0` (`<= 50.0`) et `--max-usd 5.00` (`<= 100.0`) — `[MESURÉ]` `0,07 CU` campagne `F(10B)` | Livré `2026-12` (continu) | `TST-01`, `TST-09`, `TST-10`, `MET-06` (`ZeroCUAutomatedGates`, `leases.json`) | `agbruneau` & CI |
| `OBJ-04` | Garantir une empreinte disque résiduelle nulle par défaut (`D-08`) | Octets résiduels dans `--spill-dir`, `--checkpoint-dir` et exports `.fibc`/`.lucc` hors opt-in | Persistance implicite de fichiers géants saturant le SSD local | `0 o` résiduel sur succès, erreur, timeout et signal ; certificat `TitanCert <= 4 KiB` (`<= 6 KiB` `pair`) ; `[PROJETÉ]` restitution VHDX `>= 90 %` sur `1T+` | Livré `0..500B` (`[MESURÉ]`) ; `1T+` en `ISS-01` | `TST-08`, `MET-03` (`contracts/m2_ooc_test.go`, contrôles `ls -A`) | `agbruneau` |
| `OBJ-05` | Verrouiller la maintenabilité par Clean Architecture DAG et qualité bloquante | Respect strict des 4 DAGs, isolation inter-modules, couverture et vulnérabilités | Risque de couplage inter-modules et dérive documentaire | `0` import croisé entre `CPU`/`GPU`/`Colab`/`Cockpit`, couverture `>= 90,0 %` (`CPU`) / `> 90,0 %` strict (`GPU`/`Colab`/`Cockpit`) et `>= 95,0 %` paquets critiques, `0` CVE, `0` lien brisé — `[MESURÉ]` atteint sur 4/4 modules | Livré `2026-12` (bloquant CI) | `TST-01`, `TST-02`, `TST-07`, `MET-07`, `MET-08` | `agbruneau` & CI |
| `OBJ-06` | Offrir un pilotage unifié hors-ligne par cockpit Web local sécurisé et vérificateur WASM | Temps d'exécution sans Node, accessibilité WCAG et conformité sécurité loopback | Utilisation séparée de 3 CLIs aux flags/codes de sortie hétérogènes | `1` exécutable `cockpit.exe` (`FibCockpit v1.3`, `//go:embed`, `0` Node runtime, `0` CDN, `7` vues WCAG AA/AAA, `22` routes REST, Playwright E2E **`10/10`** PASS + vérificateur WASM **`5/5`** PASS à `0 CU / 0 USD`) — `[MESURÉ]` atteint | Livré `2026-12` (`J5`–`J7`) | `TST-07`, `TST-09`, `MET-05` (`Cockpit/scripts/check.ps1`, `scripts/test-wasm-verifier.ps1`) | `agbruneau` |

#### Correspondance attributs de qualité cibles et principes d'architecture retenus

| Attribut d'architecture visé | Principes de conception retenus pour l'atteindre | Sections / ADRs liées |
|---|---|---|
| **Alignement affaires et modularité** | Monorepo à 4 modules isolés en boîte noire, bijection DAG vérifiée par AST (`arch_test.go`), contrats canoniques stables (`FIBC` v1, `LUCC` v1, `TitanCert v1.1/v1.2`) et politique `0-dep` Go sur `GPU`/`Colab`/`Cockpit`. | §3.1, §4.2, `ADR-001`, `ADR-002`, `ADR-003` |
| **Scalabilité et performance** | Routage adaptatif multi-régimes (`R0..R3`, hybride Fermat `<= 192M` mots / NTT `3×64` `> 192M` mots + `58` primitives ASM `amd64`/`arm64`), `0` AVX-512 `zmm`, `0` spill registre PTX, `GPU-Garner`, chaîne I/O 3 étages (`io_uring_direct` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise`) + `Toom`/`SB2x2`, GC non-STW et arène `~2,66×`. | §2.5, §4.2, §4.5, `ADR-005` |
| **Fiabilité et résilience** | Rejet pré-vol *fail-closed* (mémoire, VRAM, disque, profils Colab), protocole Commit-Then-Challenge, checkpoints OOC signés `--resume`, `SessionLease` 3 tentatives + `leases.json`, teardown coopératif à 3 régimes (`Job Object`, `wsl_supervisor.py`, `CTRL_BREAK_EVENT`). | §2.5, §4.2.4, §6.6, `ADR-004`, `ADR-006`, `ADR-010` |
| **Sécurité et confinement local** | Boucle `127.0.0.1` stricte, `Host` allowlist, jeton CSPRNG 256 bits `X-Cockpit-Token`, `CrossOriginProtection`, CSP `'self'`, `0` cookie/`0` CDN, exécution zéro-shell `SEC-EXEC-01`, `os.OpenRoot`, tickets `30s` à usage unique, Ed25519 en `/dev/shm` `0600`. | §4.6, `ADR-008`, `ADR-009`, `ADR-010` |
| **Opérabilité et maîtrise des coûts** | Portes qualité déterministes cross-OS (`check.ps1`/`check.sh`), outils épinglés 4 voies (`tools.env`), CI 13 jobs + `release.yml` SLSA `0 CU / 0 USD`, double barrière FinOps Colab/SSH, purge disque automatique `D-08` et protection SMART TBW. | §4.7, §5, §6, `ADR-006`, `ADR-007` |

---

### 1.3 Portée de la solution et découpage MVP

| Périmètre | Capacités / Livrables | Phase / MoSCoW | Justification |
|---|---|---|---|
| **Inclus — Socle livré (*In-Scope*)** | Programme `Fib v2.0` (`J1`–`J7`) livré : moteur `CPU/` (`fibcalc` `fast`/`matrix`/`fft`/`all`/`gmp`, hybride Fermat + NTT `3×64` jusqu'à `100B`, portage `arm64`, calibration v5, TUI, `LUCC` v1, `TitanCert v1.1/v1.2`, `CPU/Dockerfile` multi-arch reproductible sans `apt-get`) ; moteur `GPU/` (`fibtitan` `R0..R3`, workers C++20 `x86-64-v3`/`aarch64` et CUDA `sm_80..sm_120`, OOC `Toom`/`SB2x2` chaîne I/O 3 étages `io_uring_direct` / `DirectPreadPoolEngine` `O_DIRECT` / `buffered_fadvise`, `D-08`, checkpoints `--resume`, `fibtitan campaign`, `LUCC` v1, `TitanCert v1.2`, vérificateur public WebAssembly hors-ligne `GPU/cmd/titancert-wasm` + `GPU/web/verifier/`) ; orchestrateur `Colab/` (`auth-check`, `plan`, `probe`, `run`, `cross-verify`, `campaign`, `session`, `stop`, `--provider colab\|ssh`, `leases.json`, `0 CU / 0 USD` défaut) ; cockpit Web `Cockpit/` (`FibCockpit v1.3`, `cockpit.exe` `//go:embed`, `7` vues, `22` routes REST, `fetch()` SSE universel, checkpoints OOC, `MerkleProofTree`, `9` builds locaux, `verify`/`compare-certs`, `jobs.jsonl`) ; CI unifiée 13 jobs (`+` ARM64 + `wasm-verifier-gate`), chaîne de release SLSA v1 Build L2 + SBOM CycloneDX 1.5 (`.github/workflows/release.yml`) et interopérabilité croisée. | Phase 1 — **Must** (livrée et vérifiée `2026-12`) | Constitue la plateforme complète `v2.0.0` reliant calcul local/distant, preuves `FIBC`/`LUCC`/`TitanCert v1.1/v1.2`, distribution attestée SLSA et vérification publique hors-ligne sans dépendance serveur. |
| **Inclus ultérieurement (*Roadmap*)** | Exécution et consignation empirique des campagnes matérielles opt-in OOC locale Profil A (`F(1T)..F(2,42T)`, `ISS-01`) et NVMe Profil B (`F(3,21T)..F(4,39T)`, `ISS-02`) ; support différé de `--with-gmp` sur Google Colab (`ISS-03a`). *(Tous les chantiers logiciels `J1`–`J7` — dont `ISS-03b/c`, `ISS-04a/b/c`, `ISS-05b`, `LUCC` v1/`TitanCert v1.2` `J6`, et SLSA/WASM `J7` — sont livrés en `v2.0.0`.)* | Phase 2 — **Should / Could** | Campagnes matérielles opt-in s'appuyant sur les harnais déjà livrés (`fibtitan campaign`, `scripts/campaign-win.ps1`, `fibcolab campaign --profile B`). |
| **Exclus (*Out-of-Scope*)** | Exposition réseau publique ou multi-locataire (`0.0.0.0`) de `Cockpit` ; conversion décimale base 10 des résultats $F(N)$/$L(N)$ ; support TPU Google Colab (`--tpu` rejeté code `2`) ; stockage Google Drive (`fuse.drivefs` / `/content/drive` banni) ; réimplémentation mathématique dans `Colab/` ou `Cockpit/` ; persistance implicite de `.fibc`/`.lucc` sans opt-in ; inférence LLM ou agents IA au runtime ; distribution de binaires 32 bits précompilés (la compilation et la suite de tests `CPU/` `GOARCH=386` `24/24` demeurent néanmoins vérifiées PASS). | **Won't** | Garantit la simplicité opérationnelle, la sûreté mathématique/cryptographique, le confinement local strict et la discipline `0 CU / 0 USD` / `D-08`. |

#### Liste de contrôle des 7 fondations non différables dès le MVP

- [x] **Modèle d'identité et d'autorisation** : jeton de session CSPRNG `256` bits `X-Cockpit-Token` + `Host` allowlist + `CrossOriginProtection` en local (`Cockpit/internal/api/middleware.go`), authentification Google Cloud ADC 4 scopes pour Colab opt-in (`Colab/internal/orchestrator/probe.go`) ou clé OpenSSH durcie (`--provider ssh`), tickets `30s` à usage unique pour téléchargements.
- [x] **Frontières et propriété des données** : séparation stricte entre trames binaires `FIBC` v1 & `LUCC` v1 (`24+8L` o), attestations `TitanCert v1.1/v1.2` (`<= 4 KiB` / `<= 6 KiB` `pair`), historique `jobs.jsonl` (`compute` seul), registre `leases.json` et zones éphémères `ext4` `/var/tmp/fibcockpit/` purgées par `D-08`.
- [x] **Frontières et contrôles de sécurité** : confinement `127.0.0.1`, CSP `'self'` (et `'wasm-unsafe-eval'` sur le portail statique WASM), `0` cookie/`0` CDN, `SEC-EXEC-01` zéro shell vérifié par AST, confinement `os.OpenRoot`, Ed25519 en `/dev/shm` `0600` + shred, `0` CVE `govulncheck`.
- [x] **Contrats d'intégration** : `FIBC` v1, `LUCC` v1, `TitanCert v1.1/v1.2`, IPC JSONL v4 Commit-Then-Challenge, API REST `/api/v1/*` (`22` routes, `uint64 -> string`), `fetch()` SSE universel (`<= 5 Hz`), normalisation des codes de sortie et suites `scripts/test-interop.{ps1,sh}` et `scripts/test-wasm-verifier.{ps1,sh}`.
- [x] **Observabilité de base** : `doctor`, `auth-check`, streaming `stderr` `[worker]` vers SSE `target.progress` / `target.log`, historique `jobs.jsonl`, `bench-baseline.txt`, `fibtitan campaign` (`fibtitan-campaign-v1`), compteurs mémoire/disque dans `TitanCert v1.1/v1.2`.
- [x] **Chemin de déploiement reproductible** : `Makefile` racine et par module, `scripts/check.ps1` / `scripts/check.sh`, outils épinglés 4 voies `tools.env`, CI GitHub Actions 13 jobs, chaîne de release SLSA v1 Build L2 + SBOM CycloneDX 1.5 (`.github/workflows/release.yml`), `CPU/Dockerfile` multi-arch reproductible (`SOURCE_DATE_EPOCH`, `0` `apt-get`), binaire `cockpit.exe -tags embed_web` et vérificateur WASM hors-ligne `titancert-verifier-web.tar.gz`.
- [x] **Attentes de reprise** : checkpoints OOC signés `fibtitan-ckpt-v1` (`--resume`), registre persistant `leases.json` (`fibcolab stop --orphans`), reconnexion SSE `Last-Event-ID`, écritures atomiques `.tmp` + `os.Rename`.

---

### 1.4 Hypothèses et inconnues ouvertes

| ID | Catégorie | Énoncé | Statut | Impact si invalidé / non résolu | Plan d'atténuation ou de résolution | Propriétaire | Échéance |
|---|---|---|---|---|---|---|---|
| `ASM-01` | Technique / OS | Le poste Windows 11 dispose de WSL2 Ubuntu 24.04 LTS avec système de fichiers `ext4` natif sur `/var/tmp`, support `io_uring`/`fallocate(PUNCH_HOLE)` et mode VHDX `SparseFile` activé (`wsl --manage <distro> --set-sparse true`). | Confirmé (station réf.) | Sans WSL2, seuls `CPU/` Windows natif et `GPU/` `inproc` (`R0`/`R1`) tournent ; sans `SparseFile`, le VHDX ne restitue pas l'espace disque à Windows après `D-08`. | Repli automatique de `Cockpit` sur binaires Windows natifs si WSL2 absent ; vérification pré-vol `fibtitan doctor` et rejet *fail-closed* de `/mnt/c` pour le spill performant. | `agbruneau` | Continu |
| `ASM-02` | Matériel / GPU | La station locale dispose d'un GPU NVIDIA compatible `sm_80..sm_120` (référence : RTX 5080 Laptop `16 303 MiB`, plafond VRAM WDDM sûr `12,0–12,5 GiB`) accessible via le pilote WSL2. | Confirmé (station réf.) | Indisponibilité du worker `fibtitan-cuda` (`R2`/`R3` GPU). | Bascule manuelle ou automatique sur `fibtitan-cpu` (C++20 `x86-64-v3`/`aarch64`), `fibcalc` (Go) ou `fibcolab` (GPU distant opt-in Colab/SSH). | `agbruneau` | Continu |
| `ASM-03` | Partenaire / Auth | L'utilisateur activant `Colab/` dispose soit de `google-colab-cli >= 0.8.1` dans WSL2 (`~/.local/bin/colab`) avec Google Cloud ADC (4 scopes : `openid`, `cloud-platform`, `userinfo.email`, `colaboratory`) pour `--provider colab`, soit d'un client OpenSSH `ssh` standard (override `FIBCOLAB_SSH_BIN`) et d'une clé privée pour `--provider ssh`. | Confirmé (`v0.8.1` & OpenSSH vérifiés) | Impossibilité de lancer `probe`/`run`/`cross-verify`/`campaign` à distance. | Contrôle `0 CU` via `fibcolab auth-check --json` avant tout appel payant ; les modules locaux `CPU/`, `GPU/` et `Cockpit/` restent 100 % fonctionnels hors-ligne. | `agbruneau` | Continu |
| `ASM-04` | Partenaire / FinOps | Les barèmes Compute Units mesurés (`L4 = 3,09 CU/h`, `A100 = 13,10 CU/h` au `2026-12-23`) et la fenêtre de session proxy SSH Colab (`~60 min`, plafond logiciel `50 min`) demeurent relativement stables. | Supposé | Sous-estimation du pire cas CU ou coupure prématurée d'un calcul long distant. | Versionnage explicite du barème (`RateVersion = "2026-12-23"`), `--burn-rate` obligatoire sur tiers non mesurés (`T4`/`G4`/`H100`/`CPU`), marge proxy de `10 min` et plafond `--max-cu`. | `agbruneau` | Revue à chaque campagne Colab |
| `ASM-05` | Performance / Stockage | `[PROJETÉ]` Sur la campagne OOC longue `F(1T)..F(4,39T)`, le NVMe local soutient `>= 3–5 Go/s` sous `io_uring` et `ext4 discard` / SCSI UNMAP restitue `>= 90 %` de `VHDX_Phys_pic` à `t + 5 s` post-exécution. | **Ouvert (`[PROJETÉ]`)** (`ISS-01`, `ISS-02` — harnais `J3` prêt pour tir opt-in) | Dépassement de la cible `<= 60 min` sur `F(1T..2T)` ou rétention temporaire d'espace disque dans le VHDX Windows. | Harnais automatisé livré en `J3` (`v1.3.0`) : `fibtitan campaign` (`fibtitan-campaign-v1`, télémétrie `SlabDiskTracker` JSONL v4 `DONE`, coupe-circuits *fail-closed* TBW / débit `500B < 3,0 Go/s` / `reclaim_ratio >= 0,90` / `D-08`) + `scripts/campaign-win.ps1` (`fsutil sparse queryflag`, métrologie VHDX `t + 5 s`, `smartctl` facultatif) ; en attente du tir opt-in station RTX 5080 Profil A (`0 CU`) : `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\campaign-win.ps1 -Profile A -MaxTbwGib 2500 -MinNvmeGbs 3.0 -Include1TBinE2E -OutDir .\campaign_profile_a`. | `agbruneau` | Tir opt-in Profil A (`ISS-01`) |
| `ASM-06` | Outillage / Build | Les postes de développement disposent de Go `>= 1.26.1` (`go1.27.5` recommandé pour `0` CVE stdlib), `gcc`/`g++ 13+` (`CGO_ENABLED=1` pour `-race`), et `Node >= 22` (`v26.15.1` local, `22` en CI) + `pnpm 11.10.0` uniquement pour recompiler/tester `Cockpit/web/` et `scripts/test-wasm-verifier.*`. | Confirmé (Win11 & CI) | Sans `gcc`, `-race` échoue ; sans Node Linux en WSL2, `Cockpit/scripts/check.sh` doit tourner en `--go-only` (`ISS-05`). | Auto-résolution Go `>= 1.26.1` (`ensure_go_toolchain` et `wslGoProbeScript`), `Cockpit/scripts/check.ps1` complet sous Windows 11, mode `!embed_web` compilable sans Node et CI `ubuntu-latest` complète. | `agbruneau` | Continu |

---

### 1.5 Contraintes d'architecture

| ID | Catégorie | Description de la contrainte | Incidence sur la conception / Compromis | ADR liée |
|---|---|---|---|---|
| `CON-01` | **Conformité et licences** | Distribution Open Source sous licence **Apache-2.0** (`LICENSE`), avec préservation obligatoire des attributions **BSD-3-Clause** pour le code dérivé de `bigfft` et `math/big` (`NOTICE`, `CPU/NOTICE`, `CPU/internal/bigfft/LICENSE`, embarqués dans `CPU/Dockerfile` et chaque archive de release `SEC-P6-04`) et **MIT** pour `react`/`react-dom` dans `Cockpit/web/`. | Exclusion de toute dépendance copyleft forte au runtime par défaut ; `libgmp` (LGPL/GPL selon distribution) strictement confiné derrière le build tag opt-in `-tags gmp`. | `ADR-002` |
| `CON-02` | **Budget et coût** | Politique non négociable **`0 CU / 0 USD`** en local, au démarrage de `Cockpit`, en planification et dans `100 %` des tests automatisés et jobs CI ; toute dépense distante est opt-in et bornée à `--max-cu <= 50.0` (défaut `10.0`) sur Colab ou `--max-usd <= 100.0` (défaut `5.00`) sur `--provider ssh`. | Double barrière UI/API (`ColabConfirmModal` unifiée `CU`/`USD` + `confirm_spend_cu`/`confirm_spend` + `--yes-spend-cu`/`--yes-spend-usd`), invariant AST `ZeroCUAutomatedGates` et séparation de `Colab/scripts/remote_smoke_optin.sh` (`FIBCOLAB_LIVE_CU=1`) et `Colab/scripts/ssh_smoke_optin.sh` (`FIBCOLAB_LIVE_SSH=1`). | `ADR-007` |
| `CON-03` | **Délais et fenêtres fixes** | Cible de temps mur `[PROJETÉ]` `<= 60 min` sur `F(1T..2T)` local ; plafond synchrone Colab `<= 50 min` (`10 min` sous la coupure proxy `60 min`) ; plafonds SSH `--timeout <= 12h` par calcul/palier et `--campaign-timeout <= 24h` ; défaut CLI `fibcalc` de `5m` et `fibtitan` de `120m`. | `FibColab` et `FibCockpit` transmettent toujours un `--timeout`/`-timeout` explicite adapté ; mode OOC 3 étages + `GPU-Garner` obligatoire pour tenir la fenêtre locale. | `ADR-005`, `ADR-007` |
| `CON-04` | **Technologie et zéro dépendance** | Go `>= 1.26.1` sur les 4 modules ; **zéro dépendance tierce Go (`0 go.sum`)** sur `GPU/`, `Colab/` et `Cockpit/` et **`0` `package.json` dans `GPU/`** ; **zéro bibliothèque dynamique C/C++ externe** sur `fibtitan-cpu`/`fibtitan-cuda` (`0 libgmp/liburing/libaio/libcufft`, vérifié par `readelf -d`) ; `0` instruction AVX-512 `zmm` (`CPU` étape `1b` + `GPU`) ; `0` spill registre PTX ; `0` `//nolint` en production ; `0` `unsafe` en prod (hors 3 appels Win32 `probe_windows.go` et Job Object `proc_windows.go`). | Implémentation maison de `net/http` stdlib + parseurs CLI manuels + `io_uring` par syscalls Linux directs + `archive/tar` déterministe + `crypto/ed25519` stdlib ; réduit drastiquement la surface CVE et simplifie la portabilité. | `ADR-002`, `ADR-005` |
| `CON-05` | **Sécurité et confinement** | Écoute exclusive sur loopback (`127.0.0.1`/`localhost`/`::1`), zéro exposition réseau, zéro cookie de session, zéro CDN/télémétrie, zéro appel shell (`SEC-EXEC-01`), interdiction de `FAT32`/`vfat`/Google Drive (`fuse.drivefs`, `/content/drive`) pour le spill. | Authentification par jeton CSPRNG `256` bits en `<meta>` + en-tête `X-Cockpit-Token`, streaming SSE via `fetch()` (`0` `EventSource`), téléchargements par ticket `30s`, `os.OpenRoot`, options OpenSSH durcies (`SEC-P5-02`) et `wsl_supervisor.py` Python sans shell. | `ADR-008`, `ADR-009`, `ADR-010` |
| `CON-06` | **Portée numérique et disque** | Zéro conversion décimale base 10 des résultats $F(N)$/$L(N)$ ; zéro import Go croisé entre les 4 modules ; règle `D-08` de zéro empreinte disque résiduelle par défaut ; préservation exacte des `uint64` jusqu'à `2,5×10¹⁸` (`> 2^53 - 1`) jusqu'à l'UI. | Formats binaires `FIBC` v1 & `LUCC` v1, notation scientifique `sci61` sans `float64`, duplication maîtrisée des feuilles `fibc`/`oracle` validée par `test-interop.*`, `json:",string"` + `BigInt` en TypeScript et purge systématique `PUNCH_HOLE`/`unlink`. | `ADR-001`, `ADR-003`, `ADR-006`, `ADR-009` |
| `CON-07` | **Ressources matérielles locales** | Station de référence : Core Ultra 9 275HX (`24` threads), `63,38 GiB` DDR5 (`~51–52 GiB` WSL2), RTX 5080 Laptop `16 Go` (plafond WDDM `<= 12,5 GiB`), disque `C:` Profil A (`~412 GiB` utiles après marge `35 GiB`). | Sémaphores de sérialisation `gpuLocalSem` et `heavyLocalSem` (`N > 50M`), `B_leaf_GPU = 1,50 GiB` en local, mode NTT Compact (`< 48 GiB`) et Mode Compact `SB2x2` en OOC. | `ADR-005`, `ADR-006` |
| `CON-08` | **Qualité et gouvernance CI** | Couverture bloquante `>= 90,0 %` (`CPU/`) et strict **`> 90,0 %`** (`GPU/`, `Colab/`, `Cockpit/`, C++20, CUDA host, Vitest) avec **`>= 95,0 %`** sur paquets critiques (`fibc`, `oracle`, `budget`, `remoteprobe`, `domain`, `artifacts`, `scheduler`) ; `-race` obligatoire ; `tools.env` synchronisé à 4 voies ; UTF-8 sans BOM + LF strict ; PowerShell 5.1 ASCII pur. | Allonge légèrement le temps d'écriture des tests et scripts mais élimine les régressions silencieuses, les courses de données et les dérives d'outillage entre modules. | `ADR-001`, `ADR-002` |

---

### 1.6 Dépendances amont et aval

| ID | Système, outil ou fournisseur | Direction | Type de couplage | Nature de la dépendance | Criticité | Plan de contingence | Propriétaire |
|---|---|---|---|---|---|---|---|
| `DEP-01` | Chaîne Go (`>= 1.26.1` / `1.27.5`), `gcc`/`g++ 13+` et outils `tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `gosec@v2.30.0`, `benchstat`) | Amont | Tightly coupled (build/gates) | Compilation des 4 modules Go, des workers C++20, exécution `-race` et portes qualité. | Critique | Versions épinglées dans `tools.env` via `go run <pkg>@<version>` (synchronisées 4 voies) ; `GOTOOLCHAIN=local` et détection automatique de Go `>= 1.26.1` sous WSL2. | `agbruneau` |
| `DEP-02` | NVIDIA CUDA Toolkit (`nvcc 13.0+`), pilote GPU WDDM/WSL2 et `compute-sanitizer` | Amont | Loosely coupled (opt-in CUDA) | Compilation et exécution de `fibtitan-cuda` (`sm_80..sm_120`) et contrôle `0` spill PTX. | Élevée | Repli complet vers `fibtitan-cpu` (C++20 `x86-64-v3`/`aarch64`), `fibtitan --engine inproc` ou `fibcalc` (Go pur) sans dépendance CUDA. | `agbruneau` |
| `DEP-03` | Windows 11 + WSL2 Ubuntu 24.04 (`wsl.exe`, noyau `io_uring`, `ext4 discard`/`SparseFile`, Python 3 stdlib) | Amont | Tightly coupled (hybride Win11) | Hébergement de `fibtitan-cpu`/`cuda`, `fibcalc-gmp`, spill OOC `/var/tmp/fibcockpit/` et `wsl_supervisor.py`. | Élevée | Sous Windows sans WSL2, `Cockpit` détecte l'absence et opère avec `fibcalc.exe` et `fibtitan.exe` (`R0`/`R1`) ; sous Linux natif, exécution directe sans `wsl.exe`. | `agbruneau` |
| `DEP-04` | `google-colab-cli >= 0.8.1`, Google Cloud ADC (4 scopes), OpenSSH `ssh` (`--provider ssh`) et VM Ubuntu 24.04 (Python 3 stdlib `remote_agent.py`) | Bidirectionnelle | Loosely coupled (opt-in) | Provisionnement de sessions GPU distantes Colab (`ssh`/`exec`), vérification solde CU (`usage`), arrêt sessions (`stop`) et exécution distante sur VM NVMe via OpenSSH durci. | Moyenne | Isolation totale dans `Colab/` ; repli `ssh --force` → `exec --timeout 0` + `--fallback-tier` ; `0` impact sur les calculs locaux `0 CU / 0 USD` en cas d'indisponibilité distante. | `agbruneau` |
| `DEP-05` | Chaîne frontend build/test (`Node >= 22` [`v26.15.1` local, `22` CI], `pnpm 11.10.0`, React `19.3.1`, TypeScript `5.9.3`, Vite `8.4.5`, Vitest `4.1.12`, Playwright `1.66.1`, ESLint `10.17.0`) | Amont (build/test seul) | Loosely coupled | Compilation de `Cockpit/web/` vers `internal/webui/dist/`, tests unitaires/E2E `Cockpit` et harnais hors-ligne `scripts/test-wasm-verifier.*` (`0` `package.json` dans `GPU/`) ; **aucune dépendance au runtime** de `cockpit.exe`. | Moyenne | Lockfile gelé (`pnpm-lock.yaml`), mode `!embed_web` compilable sans Node, détection automatique Edge/Chrome sous Windows 11 pour Playwright hors-ligne. | `agbruneau` |
| `DEP-06` | Dépendances Go confinées à `CPU/` (`8` directes : `x/sync`, `x/sys`, Bubble Tea/Bubbles/Lipgloss, `gopsutil/v4`, `gopter`, `ncw/gmp` + `libgmp-dev` opt-in) | Amont | Loosely coupled | TUI interactif, détection CPU/mémoire, tests par propriétés et backend GMP opt-in dans `CPU/` uniquement. | Moyenne | `go.sum` vérifié (`682` lignes), `govulncheck@v1.7.0` bloquant, backend `gmp` strictement opt-in (`-tags gmp`), aucun impact sur `GPU/`/`Colab/`/`Cockpit/`. | `agbruneau` |
| `DEP-07` | GitHub Actions (`ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`) et registres Docker (`golang:1.26-bookworm`, `distroless/base-debian12`) | Aval / CI | Loosely coupled | Exécution des 13 jobs CI (`.github/workflows/ci.yml`, dont `#11 cpu-arm64`, `#12 gpu-native-arm64` et `#13 wasm-verifier-gate`), chaîne de release SLSA v1 Build L2 + SBOM CycloneDX 1.5 (`.github/workflows/release.yml`, actions épinglées par SHA 40 caractères) et construction multi-arch reproductible de `CPU/Dockerfile` (`SOURCE_DATE_EPOCH`, `0` `apt-get`). | Moyenne | Parité intégrale reproductible en local via `Makefile`, `scripts/check.ps1`, `scripts/check.sh` et `scripts/test-wasm-verifier.{sh,ps1}` (`0 CU / 0 USD`). | `agbruneau` |

---

### 1.7 Décisions d'architecture clés et registre ADR

Les décisions transversales structurant le monorepo `agbruneau/Fibonacci` (plateforme `Fib`) sont consignées ci-dessous (`ADR-001`..`ADR-010`) et s'ajoutent aux **20 décisions locales** versionnées dans [`CPU/docs/adr/`](../CPU/docs/adr/) (`0001`–`0018`) et [`GPU/docs/adr/`](../GPU/docs/adr/) (`0001` et [`0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)). Une fois acceptée, une ADR est immuable et ne peut être modifiée que par une nouvelle ADR de remplacement (*supersedes*).

#### Registre synthétique des ADRs transversales (`ADR-001`..`ADR-010`)

| ID | Titre de la décision | Statut | Date | Propriétaire | Vues / NFRs concernés | Remplace / Remplacée par | Source d'ancrage dans le dépôt |
|---|---|---|---|---|---|---|---|
| `ADR-001` | Monorepo à 4 modules Go isolés en boîte noire et verrouillés en DAG Clean Architecture | Acceptée | `2026-12-24` | `agbruneau` | §3.1, §4.2, `NFR-005`, `NFR-008` | — | [`README.md`](../README.md), 4 `internal/arch_test.go` |
| `ADR-002` | Politique « Zéro dépendance tierce » sur `GPU/`, `Colab/` et `Cockpit/` (et `0` lib C++ externe) | Acceptée | `2026-12-24` | `agbruneau` | §4.2, §4.6, `NFR-005`, `NFR-007` | — | [`GPU/go.mod`](../GPU/go.mod), [`Colab/go.mod`](../Colab/go.mod), [`Cockpit/go.mod`](../Cockpit/go.mod) |
| `ADR-003` | Contrats binaires canoniques `FIBC` v1 & `LUCC` v1 et notation scientifique $O(1)$ sans conversion base 10 | Acceptée | `2026-12-24` | `agbruneau` | §4.3, §4.4, `NFR-001`, `NFR-005` | — | [`CPU/internal/fibc/format.go`](../CPU/internal/fibc/format.go), [`GPU/internal/fibc/fibc.go`](../GPU/internal/fibc/fibc.go), [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) |
| `ADR-004` | Protocole cryptographique unifié `TitanCert v1.1/v1.2` (Commit-Then-Challenge, Pell, Merkle RFC 6962, Ed25519) | Acceptée | `2026-12-24` | `agbruneau` | §4.3, §4.6, `NFR-004`, `NFR-007` | — | [`CPU/internal/oracle/oracle.go`](../CPU/internal/oracle/oracle.go), [`GPU/internal/oracle/oracle.go`](../GPU/internal/oracle/oracle.go) |
| `ADR-005` | Moteur de calcul hybride multi-régimes (`CPU` Fermat+NTT `3×64` ASM `amd64`/`arm64` ; `GPU` `R0..R3` + OOC I/O 3 étages) | Acceptée | `2026-12-24` | `agbruneau` | §4.2, §4.5, `NFR-001`, `NFR-004`, `NFR-006` | — | [`CPU/internal/bigfft/ntt_3p64.go`](../CPU/internal/bigfft/ntt_3p64.go), [`CPU/docs/adr/0018-ntt-asm-amd64-arm64.md`](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md), [`GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go) |
| `ADR-006` | Règle `D-08` de zéro empreinte disque persistante par défaut et double profil disque A/B | Acceptée | `2026-12-24` | `agbruneau` | §4.3, §4.5, §4.7, `NFR-006`, `NFR-009` | — | [`GPU/docs/adr/0001-architecture-fibtitan.md`](../GPU/docs/adr/0001-architecture-fibtitan.md) |
| `ADR-007` | Gouvernance FinOps `0 CU / 0 USD` par défaut, double barrière Colab/SSH et registre anti-orphelins `leases.json` | Acceptée | `2026-12-24` | `agbruneau` | §4.4, §4.7, §6.4, `NFR-002`, `NFR-009` | — | [`Colab/internal/budget/budget.go`](../Colab/internal/budget/budget.go), [`Colab/README.md`](../Colab/README.md) |
| `ADR-008` | Cockpit Web local autonome `cockpit.exe` embarqué par `//go:embed` sur `127.0.0.1` (`0` Node, `0` CDN) | Acceptée | `2026-12-24` | `agbruneau` | §4.1, §4.2, §4.5, `NFR-005`, `NFR-007`, `NFR-008` | — | [`Cockpit/internal/webui/embed_prod.go`](../Cockpit/internal/webui/embed_prod.go), [`Cockpit/README.md`](../Cockpit/README.md) |
| `ADR-009` | Temps réel par `fetch()` streaming SSE authentifié (`X-Cockpit-Token`) et intégrité `uint64 -> string` / `BigInt` | Acceptée | `2026-12-24` | `agbruneau` | §4.2, §4.4, §4.6, `NFR-004`, `NFR-007` | — | [`Cockpit/internal/api/server.go`](../Cockpit/internal/api/server.go), [`Cockpit/README.md`](../Cockpit/README.md) |
| `ADR-010` | Sécurité par exécution zéro-shell (`SEC-EXEC-01`), confinement `os.OpenRoot` et supervision coopérative Win11/WSL2 | Acceptée | `2026-12-24` | `agbruneau` | §4.2, §4.5, §4.6, `NFR-002`, `NFR-007` | — | [`Cockpit/internal/adapters/embedded/wsl_supervisor.py`](../Cockpit/internal/adapters/embedded/wsl_supervisor.py), [`Cockpit/internal/artifacts/artifacts.go`](../Cockpit/internal/artifacts/artifacts.go) |

#### Correspondance avec les 20 décisions locales versionnées dans le dépôt

| Module | Décisions locales versionnées | Synthèse de portée | Référence dépôt |
|---|---|---|---|
| **`CPU/` (`18` décisions)** | Décisions locales CPU `0001`–`0018` (dont `0001` remplacée par `0013`) | `0002` `recover()`, `0003` atomics `bigfft`, `0004` golden `<= 200k`, `0005` `GCController` concurrent, `0006` annulation FFT, `0007` pools, `0008`–`0011` audits et `golangci-lint` v2, `0012` CI + `tools.env`, `0013` retrait DTM & plancher `90 %`, `0014` `internal/clock` + `arith_amd64.s` + bijection `arch_test.go`, `0015` Takahashi 2 carrés + `DefaultFFTThreshold = 220 000` + calibration v5, `0016` échelle `10B` (`largeWordPools`, arène `~2,66×`), `0017` hybride Fermat + NTT `3×64` `5-smooth` `100B`, `0018` `20` noyaux NTT/Garner ASM BMI2/ADX `amd64` (`-56,75 %` geomean) + `9` `arith_arm64.s` & `20` `ntt_kernels_arm64.s` + garde `0 zmm` (`J2`). | [`CPU/docs/adr/`](../CPU/docs/adr/) (notamment [`0015`](../CPU/docs/adr/0015-perf-audit-2026-12-decisions.md), [`0016`](../CPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md), [`0017`](../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), [`0018`](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md)) |
| **`GPU/` (`2` décisions)** | Décisions locales GPU `0001` (v2.2, actes `D-01`..`D-10`) & `0002` (`J6`, `LUCC` v1 / `TitanCert v1.2`) | `0001` : double profil disque A/B (`D-01`), `B_leaf_GPU` (`D-02`), `TitanCert` & checkpoints (`D-03`), `16..32` premiers 63b (`D-04`), fusion `bin == sci` (`D-05`), `M0` (`D-06`), codes `ARC-07` (`D-07`), zéro résidu `D-08`, boîte noire Cockpit (`D-09`), couverture `> 90 %` / `>= 95 %` (`D-10`), cœur OOC `K2` et DAG initial `10/11/4` (étendu en `J7` à **`11/13/4`** par `cmd/titancert-wasm` per `D-PGM-16`). `0002` : suite de Lucas $L(N)$ et mode `pair`, trame binaire `LUCC` v1 (`24+8L`, `6` vecteurs dorés `lucas_*.lucc`), séparation stricte `TitanCert v1.2`, identité de Pell et surcoût `RSK-PGM-11`. | [`GPU/docs/adr/0001-architecture-fibtitan.md`](../GPU/docs/adr/0001-architecture-fibtitan.md), [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) |

---

#### ADR-001 : Monorepo à 4 modules Go isolés en boîte noire et verrouillés en DAG Clean Architecture

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Ajout d'un 5e module ou besoin avéré d'extraire une bibliothèque partagée `pkg/fibc` sans dégrader l'indépendance `0-dep` des moteurs.
- **Traçabilité** : `REQ-12`, `NFR-005`, `NFR-008` · `CON-06`, `CON-08` · `RSK-04` · `TST-02`, `TST-03` · `MET-08`.
- **Contexte** : Réunir `CPU/` (qui utilise Bubble Tea et `gopsutil`), `GPU/` (`0-dep` + C++20/CUDA), `Colab/` (transport cloud opt-in) et `Cockpit/` (serveur Web + SPA) dans un même dépôt sans contaminer le graphe de dépendances ni briser les garanties `0 CU` des moteurs locaux.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : 4 modules Go isolés en boîte noire + bijection DAG AST** | Isolation totale (`0` import croisé), indépendance `0-dep` préservée, validation mécanique par `arch_test.go` et `test-interop.*`. | Duplication maîtrisée des feuilles `fibc`/`oracle` (~1 000 LOC) et traduction CLI/JSON. | Faible (automatisé par CI 13 jobs) |
  | **Option 2 : Module Go unique (`go.mod` racine)** | Partage direct de `fibc`/`oracle` sans duplication. | Propage les 34 dépendances de `CPU/` (`8` directes + `26` indirectes) vers `GPU/`/`Colab/`/`Cockpit/`, brise `0-dep` et affaiblit l'isolation `0 CU`. | Moyen (dette de couplage permanente) |
  | **Option 3 (Statu quo) : 4 dépôts Git séparés** | Séparation physique complète. | Synchronisation manuelle de `tools.env`, dérive fréquente des formats `FIBC`/`TitanCert`, pas de CI unifiée. | Élevé (maintenance multi-dépôts) |
- **Décision et justification** : Conserver 4 modules Go autonomes (`github.com/agbruneau/Fib/{CPU,GPU,Colab,Cockpit}`) sans aucun import croisé (`NoNeighborModuleImports` vérifié en 4 voies), chaque module imposant sa bijection DAG (`24/49`, `11/13/4`, `9/10/5`, `10/22/2`) et validant la parité par la suite boîte noire `scripts/test-interop.ps1` et `scripts/test-interop.sh`.
- **Conditions de réexamen** : Multiplication des contrats partagés au-delà de 3 formats binaires rendant la parité miroir trop coûteuse malgré `test-interop.*`.
- **Conséquences** : **Positives** : découplage strict, builds indépendants, `0 CU` prouvé statiquement sur `CPU/` et `GPU/`. **Dette acceptée** : maintien synchronisé des codecs `fibc`/`oracle` (`RSK-04`), atténué par `TST-03` bloquant en CI.

#### ADR-002 : Politique « Zéro dépendance tierce » sur `GPU/`, `Colab/` et `Cockpit/` (et `0` lib C++ externe)

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Besoin cryptographique ou protocolaire non couvert par la bibliothèque standard Go `1.26+` ou le standard C++20.
- **Traçabilité** : `REQ-05`, `REQ-08`, `REQ-09`, `NFR-005`, `NFR-007` · `CON-01`, `CON-04` · `THR-08` · `TST-01`, `TST-02`, `TST-07` · `MET-07`.
- **Contexte** : Réduire la surface d'attaque chaîne logistique (`govulncheck`), éliminer les problèmes de déploiement dynamique (`libgmp`, `liburing`, `libcufft`) sur WSL2 et VM Google Colab, et éviter le coût d'entretien de frameworks HTTP/CLI externes.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : `0-dep` Go (`0 go.sum`) sur 3 modules + `0` lib dynamique C++ externe** | `0` CVE transitive, binaires statiques portables (`--cudart static`), `net/http` Go 1.26 (`CrossOriginProtection`, `ServeMux` routé, `os.OpenRoot`, `crypto/ed25519`). | Écriture manuelle des parseurs CLI, `io_uring` syscalls et `archive/tar`. | Nul en exploitation, amorti |
  | **Option 2 : Frameworks Go (Cobra/Gin/SQLite) + libs C++ (`libgmp`/`liburing`/`libcufft`)** | Démarrage initial légèrement plus rapide. | Dépendances CGO, conflits de versions `.so` sur Colab/WSL2, surface CVE élargie. | Élevé (maintenance & compatibilité) |
  | **Option 3 (Statu quo mixte non gouverné)** | Libre choix par développeur. | Prolifération de dépendances incompatibles avec l'isolation et l'auditabilité. | Élevé |
- **Décision et justification** : Imposer `0` directive `require` et l'absence de `go.sum` sur `GPU/`, `Colab/` et `Cockpit/` (verrouillé par `ZeroThirdPartyDeps` et `go list -m all`), **`0` `package.json` dans `GPU/`** (`titancert-wasm` + portail statique `GPU/web/verifier/`), et `0` bibliothèque dynamique tierce sur les workers C++20/CUDA (`readelf -d` vérifié en Makefile, incluant `libaio.so`). Seul `CPU/` conserve 8 dépendances directes auditables (TUI Bubble Tea, `gopsutil`, `gopter`, `gmp` opt-in).
- **Conditions de réexamen** : Ajout d'une exigence serveur multi-utilisateurs (SQL distribué, OIDC distant) hors périmètre actuel.
- **Conséquences** : **Positives** : builds reproductibles instantanés, `0` vulnérabilité transitive. **Dette acceptée** : maintenance interne de parseurs CLI et des wrappers syscalls `io_uring`.

#### ADR-003 : Contrat binaire canonique `FIBC` v1 et notation scientifique $O(1)$ sans conversion base 10

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Évolution requise de l'en-tête binaire (passage en `FIBC` v2) ou dépassement de `MaxBitlen = 2^61`.
- **Traçabilité** : `REQ-01`, `REQ-02`, `NFR-001`, `NFR-004`, `NFR-005` · `CON-06` · `TST-03` · `MET-04`.
- **Contexte** : Convertir $F(100\text{B})$ (`20,9` milliards de chiffres décimaux) ou $F(500\text{B})$ en base 10 consommerait plus de temps et de RAM que le calcul lui-même (observé en `v5.1.0` : `18,88 s` de formatage décimal vs `0,88 s` de calcul à `F(100M)`).
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : Trame binaire `FIBC` v1 (`24+8L` o LE) + `sci61` $O(1)$ sans `float64`** | Coût d'affichage $O(1)$ (`1..34` chiffres exacts *half-to-even*), streaming binaire $O(1)$ RAM, parité SHA-256 bit à bit entre Go et C++/CUDA. | Absence d'export décimal complet pour les très grands $N$. | Nul (élimine un goulot ×20) |
  | **Option 2 : Export décimal base 10 (divide-and-conquer)** | Lisible par un humain sur de petits $N$. | Explose RAM/temps et espace disque au-delà de `F(100M)` ; inutile au-delà de quelques milliers de chiffres. | Prohibitif |
  | **Option 3 (Statu quo) : Format texte ad hoc par moteur** | Aucun contrat à maintenir. | Impossible de vérifier la parité binaire entre `fibcalc` et `fibtitan`. | Élevé (perte de vérifiabilité) |
- **Décision et justification** : Interdire toute conversion base 10 sur les résultats Fibonacci (verrouillé par `NoBase10Residuals`), standardiser la trame `FIBC` v1 (`magic="FIBC"`, `version=1`, `n`, `bitlen`, `L` limbes `uint64_le`) et utiliser l'arithmétique d'intervalles sans `float64` (`sci61` / `scientific.go`) pour afficher `1..34` chiffres significatifs exacts en $O(1)$.
- **Conditions de réexamen** : Besoin utilisateur avéré d'un outil autonome séparé de conversion `FIBC -> base 10` pour petits indices (`N <= 10M`).
- **Conséquences** : **Positives** : gain d'un ordre de grandeur sur les sorties et parité exacte `64/64`. **Dette acceptée** : l'utilisateur consomme les grands résultats en notation scientifique ou via outils lisant `FIBC` v1. **Extension `J6` (`v1.6.0`)** : ajout de la trame sœur `LUCC` v1 (`24+8L` o LE, `magic="LUCC"`, `1 <= bitlen <= 2^61`, domaine `FIBTITAN-LUCAS-BOUNDARY-V1`) et du flux bi-trame `pair` (`FIBC`+`LUCC`) spécifiés dans [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md), sans modifier un seul octet de `FIBC` v1.

#### ADR-004 : Protocole cryptographique unifié `TitanCert v1.1` (Commit-Then-Challenge, Merkle RFC 6962, Ed25519)

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Évolution du protocole IPC `v4`, compromission algorithmique de SHA-256/Ed25519 ou exigence de preuve ZK complète.
- **Traçabilité** : `REQ-03`, `REQ-11`, `NFR-004`, `NFR-007` · `THR-05`, `THR-07` · `TST-03`, `TST-07` · `MET-04`.
- **Contexte** : Au-delà de `F(10B)` (`827 MiB` `.fibc`) et `F(500B)` (`40,41 GiB`), transférer ou conserver le résultat complet sur disque pour le vérifier est impraticable (notamment sur WAN Colab à `~4,2 Mo/s`). Il faut une attestation légère (`<= 4 KiB`), infalsifiable par un worker buggué et honnête sur sa portée de preuve.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : `TitanCert v1.1` (`<= 4 KiB`) + Commit-Then-Challenge (`16..32` premiers 63b) + Merkle `16 MiB` + Ed25519 opt-in** | Vérification locale en `~8–10 ms` sans `.fibc`, `0` transfert WAN massif, comparaison croisée multi-moteurs (`CompareCerts`), distinction explicite `VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF`. | Un `.cert.json` seul prouve la cohérence algébrique et les défis, non la matérialisation intégrale du `.fibc` contre une VM distante compromise. | Quasi nul (`< 4 KiB` par run) |
  | **Option 2 : Recalcul complet en double sur le poste local** | Preuve E2E directe. | Annule l'intérêt du déport GPU/Colab pour les très grands $N$. | Prohibitif |
  | **Option 3 (Statu quo) : Simple comparaison de notation scientifique** | Trivial. | Ne détecte aucune erreur dans les limbes médians (99,999 % des bits). | Risque élevé d'erreur silencieuse |
- **Décision et justification** : Unifier `TitanCert v1.1` octet par octet entre `CPU/` et `GPU/` (`ExactBitlen` 128b, Binet 832b, `M1`/`M2` + Cassini, `16..32` défis CSPRNG 63b hors `42 ForbiddenPrimes`, `BoundarySHA256`, Merkle RFC 6962 `16 MiB`, Ed25519 `FIBTITAN-SIG-V1`) et imposer la hiérarchie honnête de statuts (`SEC-CERT-01`).
- **Conditions de réexamen** : Disponibilité pratique d'un système de preuves succinctes vérifiables à coût négligeable pour l'arithmétique multiprécision `> 10^11` bits.
- **Conséquences** : **Positives** : certification 3 voies `F(10B)` en `~8 ms` local, `0` transfert `.fibc` WAN. **Dette acceptée** : portée de preuve explicitement qualifiée dans l'UI et les rapports JSON. **Extension `J6` (`v1.6.0`)** : schéma `TitanCert v1.2` (`FIBTITAN-CERT-V1.2`, plafonds `4 096 o` `lucas` / `6 144 o` `pair`, séparation stricte des clés JSON, identité de Pell `lucas_identity_ok`, `ExactBitlenLucas` Q128, Binet `832` bits sans $\sqrt{5}$, `lucas_merkle_root_sha256`, Ed25519 sur `v1.1`+`v1.2`) spécifié dans [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md), `v1`/`v1.1` strictement immuables.

#### ADR-005 : Moteur de calcul hybride multi-régimes (`CPU` Fermat+NTT `3×64` ; `GPU` `R0..R3` + OOC `io_uring`)

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Apparition d'un GPU local `>= 32 Go` VRAM ou nouvelle génération de CPU/RAM modifiant les seuils de bascule (`192M` mots, `B_leaf_GPU`).
- **Traçabilité** : `REQ-01`, `REQ-04`, `REQ-05`, `NFR-001`, `NFR-004`, `NFR-006` · `CON-03`, `CON-07` · `RSK-05`, `RSK-08` · `TST-04`, `TST-06` · `MET-01`, `MET-02`.
- **Contexte** : Aucun algorithme unique n'est optimal de `F(0)` (`< 1 µs`) à `F(2,5×10¹⁸)` : Fermat FFT OOM au-dessus de `~20B` sur 64 GiB RAM, tandis qu'une NTT GPU a une latence de lancement fixe impropre aux petits $N$.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : Routage adaptatif multi-régimes partageant la triade NTT `3×64` + Garner 192b** | Latence `< 1 ms` sur `R0`/`R1`, `F(100B)` en `22–24 s` GPU / `2 min` CPU, `F(500B)` OOC prouvé en `25m 34s`, `0` spill PTX et mode Compact RAM/disque. | Complexité algorithmique accrue (4 régimes + Toom OOC `K2`). | Amorti ; `0 CU` local |
  | **Option 2 : Moteur unique en mémoire RAM (Fermat ou `math/big`)** | Code simple. | Plafonné vers `F(10B)..F(17B)` en 64 GiB RAM ; impossible d'atteindre `100B..2T`. | Inapte aux objectifs `OBJ-02` |
  | **Option 3 : Déport systématique vers cluster cloud multi-nœuds** | Pas de contrainte OOC locale. | Coût cloud récurrent élevé, viole `0 CU` par défaut et la simplicité mono-poste. | Prohibitif |
- **Décision et justification** : Déployer sur `CPU/` l'hybride Karatsuba → Fermat FFT récursif (`>= 220 000` bits, récursion `704` mots) → NTT `3×64` `5-smooth` (`> 192M` mots, Direct vs Compact `< 48 GiB`, accéléré en `J2` par `20` noyaux ASM BMI2/ADX `amd64` + `29` noyaux `arm64`, décision locale CPU `0018`), et sur `GPU/` les 4 régimes `R0` (`0..93` en `fib`, `0..92` en `lucas`/`pair`), `R1` (`94..50M` Go Takahashi+Lucas), `R2` (feuille `15-smooth` CPU `x86-64-v3`/`aarch64` ou CUDA + GPU-Garner) et `R3` (OOC `K2` Toom `{6,5,4,3,2}` / `SB2x2`/`SB3x3` + `SlabFile` chaîne I/O 3 étages `io_uring_direct` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise`).
- **Conditions de réexamen** : Échec à tenir `<= 60 min` sur `F(1T..2T)` lors de la campagne `ISS-01` (`ASM-05`).
- **Conséquences** : **Positives** : couverture continue sur 18 ordres de grandeur d'indice. **Dette acceptée** : nécessité de tester en continu ASan/UBSan, TSan et `compute-sanitizer` (`TST-04`).

#### ADR-006 : Règle `D-08` de zéro empreinte disque persistante par défaut et double profil disque A/B

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Changement du support de stockage principal (SSD NVMe dédié `>= 2 To` permanent en Profil B).
- **Traçabilité** : `REQ-06`, `NFR-006`, `NFR-009` · `CON-06`, `CON-07` · `THR-09` · `RSK-01`, `RSK-03` · `TST-08` · `MET-03`.
- **Contexte** : Les calculs OOC mobilisent temporairement `80,82 GiB` (`F(500B)` `[MESURÉ]`) jusqu'à `350,2 GiB` (`F(2T)` `[PROJETÉ]`) sur un poste Windows 11 disposant de `~447 GiB` libres sur `C:` (`~412 GiB` utiles après `35 GiB` de marge). Laisser ces dalles ou `.fibc` sur disque saturerait le poste et gonflerait le VHDX WSL2.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : Règle `D-08` (`0 o` résiduel par défaut, `PUNCH_HOLE` + `unlink` + double profil A/B + opt-in `-o`/`--keep-checkpoints`)** | Protège le disque `C:`, libère `100 %` du temporaire même sur erreur/timeout/signal, fusion `bin == sci` `+0,00x` en pic. | L'utilisateur doit passer explicitement `-o` ou `--keep-checkpoints` s'il souhaite conserver un `.fibc` ou un checkpoint. | Nul ; préserve la durée de vie SSD |
  | **Option 2 : Conserver automatiquement les `.fibc` et checkpoints** | Réutilisation immédiate sans recalcul. | Saturation rapide du disque `C:` dès `1–2` runs `>= 500B`. | Risque élevé d'incident poste |
  | **Option 3 : Spill sur `/mnt/c` ou Google Drive** | Pas de configuration `ext4`. | Effondrement des débits (`9p`/DrvFs), casse `O_DIRECT`/`io_uring`/`PUNCH_HOLE` et quota Drive. | Non viable |
- **Décision et justification** : Adopter la règle `D-08` (issue de la décision locale GPU `0001`) sur `GPU/`, `Colab/` et `Cockpit/`, confiner le spill WSL2 sur `ext4` natif (`/var/tmp/fibcockpit/`), appliquer le contrôle *fail-closed* `min(statfs(spillDir), statfs("/mnt/c"))` avec marge `35 GiB` et exécuter `SlabDiskTracker::emergency_cleanup_signal_safe()` sur `SIGINT`/`SIGTERM`.
- **Conditions de réexamen** : Échec de restitution VHDX `SparseFile` (`< 90 %`) lors de la mesure `ISS-01` (imposerait un volume `ext4` dédié Profil B).
- **Conséquences** : **Positives** : `0 o` résiduel prouvé sur `F(500B)` (`80,82 GiB` libérés) et en tests E2E. **Dette acceptée** : dépendance à la configuration `SparseFile` de WSL2 (`ASM-01`).

#### ADR-007 : Gouvernance FinOps `0 CU` par défaut, double barrière Colab et registre anti-orphelins `leases.json`

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Intégration d'un second fournisseur GPU cloud (ex. VM dédiée NVMe Profil B) ou changement d'API `google-colab-cli`.
- **Traçabilité** : `REQ-07`, `REQ-08`, `NFR-002`, `NFR-009` · `CON-02`, `CON-03` · `THR-04` · `RSK-02`, `RSK-06` · `TST-01`, `TST-09`, `TST-10` · `MET-06`.
- **Contexte** : Une VM Google Colab A100 consomme `13,10 CU/h` (`L4` : `3,09 CU/h`). Une session oubliée après crash réseau ou un test CI mal gardé épuiserait silencieusement le solde CU ; de plus, les sessions créées avec `--config` isolé apparaissent `[?] <endpoint>` et sont ignorées par `colab stop --all`.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : `0 CU` par défaut + double barrière (`confirm_spend_cu` / `ColabConfirmModal` / `--yes-spend-cu` / `--max-cu`) + `SessionLease` + `leases.json`** | Empêche toute dépense involontaire, stoppe les orphelins `[?] <endpoint>`, `100 %` des tests à `0 CU`. | Un clic/drapeau de consentement supplémentaire avant chaque run Colab payant. | Économie directe maximale |
  | **Option 2 : Allocation automatique silencieuse sur dépassement local** | Transparent pour l'utilisateur. | Risque critique de facturation surprise et d'exécution en CI. | Inacceptable (`CON-02`) |
  | **Option 3 : Utilisation manuelle de notebooks Colab uniquement** | Aucun code orchestrateur à écrire. | Zéro reproductibilité, pas de cross-verify automatisé ni de purge anti-orphelins garantie. | Perte de fiabilité |
- **Décision et justification** : Imposer `0 CU` par défaut, valider le pire cas `BurnRate * (Timeout + 45s) <= MaxCU` avant allocation (`--max-cu` défaut `10.0`, max `50.0`), exiger `--burn-rate` sur tiers non mesurés, maintenir `leases.json` dans le répertoire utilisateur `$HOME/.config/fibcolab` (`0600` atomique) et libérer toute VM par `SessionLease` (`30s`, `3` retries `1s/3s/7s` + repli endpoint).
- **Conditions de réexamen** : Prise en charge native des labels/identifiants de session isolés dans une future version de `google-colab-cli`.
- **Conséquences** : **Positives** : `0` session orpheline mesurée sur la campagne `F(10B)` (`0,07 CU` total). **Extensions `J1`/`J4`** : la synchronisation des taux `suggestedBurnRate` UI (`validators.ts`) avec `Colab/internal/budget/budget.go` est close en `J1` (`ISS-03c`) et verrouillée par `scripts/verify_docs.go` ; le jalon `J4` a étendu le même modèle *fail-closed* au transport `--provider ssh` (`USD/h`, `--yes-spend-usd`, `--max-usd <= 100.0`, `--timeout <= 12h`, `--campaign-timeout <= 24h`, résiliation manuelle fournisseur, `fibcolab campaign --profile B`) et à la sélection automatique `--gpu best`.

#### ADR-008 : Cockpit Web local autonome `cockpit.exe` embarqué par `//go:embed` sur `127.0.0.1` (`0` Node, `0` CDN)

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Besoin d'accès distant multi-utilisateurs ou d'application desktop native à accès matériel direct.
- **Traçabilité** : `REQ-09`, `NFR-005`, `NFR-007`, `NFR-008` · `CON-04`, `CON-05` · `THR-01`, `THR-08` · `TST-09` · `MET-05`.
- **Contexte** : Unifier le pilotage de `CPU/`, `GPU/` et `Colab/` sur Windows 11 dans une interface riche (7 vues, comparatifs, graphiques, inspecteur `TitanCert`) sans alourdir la distribution ni exiger de serveur Node ou d'accès Internet au runtime.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : Serveur Go `1.26.1` `0-dep` + SPA React `19.3.1`/TS/Vite `8.4.5` embarquée par `//go:embed -tags embed_web`** | Un seul exécutable `cockpit.exe` (`0` Node runtime, `0` CDN), build dev rapide (`!embed_web`), réutilise le navigateur système (Edge/Chrome) sans embarquer Chromium. | Nécessite Node `>= 22` + `pnpm` lors de la compilation frontend uniquement. | Minimal (poids binaire et RAM très faibles) |
  | **Option 2 : Application Electron / Tauri** | Fenêtre native dédiée. | Electron embarque Chromium + Node (`> 150 Mo`, surface CVE lourde) ; Tauri ajoute une toolchain Rust/WebView2 au monorepo Go. | Élevé (nouveau langage/runtime) |
  | **Option 3 (Statu quo) : CLIs et TUI Bubble Tea seuls** | Aucune pile Web. | Ergonomie limitée pour comparer 3 moteurs, inspecter des certificats et piloter 9 builds + 7 profils Colab. | Freine l'adoption |
- **Décision et justification** : Empaqueter la SPA (`2` deps prod : `react` + `react-dom`, `0` lib UI, `0` style JSX inline, polices système) dans `cockpit.exe` via `Cockpit/internal/webui/embed_prod.go` (`-tags embed_web`), avec repli `embed_dev.go` pour la compilation Go pure et écoute strictement loopback `127.0.0.1` (`SEC-CKP-01`).
- **Conditions de réexamen** : Besoin de déploiement multi-utilisateurs en réseau local/entreprise (imposerait TLS, IdP OIDC et stockage concurrent).
- **Conséquences** : **Positives** : démarrage instantané, `0` requête externe prouvée en Playwright E2E, accessibilité WCAG AA/AAA (`dark`/`high-contrast`). **Dette acceptée** : sous WSL2 sans Node Linux natif, la porte frontend s'exécute sous Windows 11 ou en CI (`ISS-05`).

#### ADR-009 : Temps réel par `fetch()` streaming SSE authentifié (`X-Cockpit-Token`) et intégrité `uint64 -> string` / `BigInt`

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Besoin de communication bidirectionnelle haute fréquence à très faible latence justifiant WebSocket authentifié.
- **Traçabilité** : `REQ-10`, `NFR-004`, `NFR-007` · `CON-05`, `CON-06` · `THR-01`, `THR-06` · `TST-07`, `TST-09` · `MET-05`.
- **Contexte** : Diffuser en temps réel l'état des jobs, les logs et la progression GPU sans exposer de jeton en URL ni de cookie (RFC 6265 partage les cookies entre ports de `127.0.0.1`), tout en transportant des entiers `uint64` jusqu'à `2,5×10¹⁸` dépassant `Number.MAX_SAFE_INTEGER` (`2^53 - 1`) en JavaScript.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : `fetch()` streaming SSE (`ReadableStream` + `X-Cockpit-Token` + `Last-Event-ID`) + `json:",string"` / `BigInt`** | En-tête `X-Cockpit-Token` uniforme sur REST et SSE, `0` secret en URL, `0` cookie, `0` dépendance Go, reconnexion avec replay `256` événements, zéro perte de précision sur `2,5×10¹⁸`. | Client SSE maison (~150 LOC TypeScript) au lieu du constructeur natif `EventSource`. | Faible et maîtrisé |
  | **Option 2 : `EventSource` natif avec `?token=...` ou cookie** | 10 lignes côté client. | `EventSource` interdit les en-têtes personnalisés ; un token en URL fuite dans les journaux/historique, un cookie fuite entre ports `127.0.0.1`. | Risque sécurité (`THR-01`) |
  | **Option 3 : WebSocket tiers (ex. `gorilla/websocket`) ou nombres JSON standards** | Bidirectionnel / JSON simple. | Viole `0-dep` Go (`ADR-002`) ; les nombres JSON bruts corrompent silencieusement tout `N > 2^53 - 1`. | Viole `CON-04` et `CON-06` |
- **Décision et justification** : Interdire `EventSource` par ESLint et test E2E, servir `GET /api/v1/events` via `fetch()` streaming avec `http.NewResponseController(w).SetWriteDeadline(time.Time{})` (`Unwrap()`), et sérialiser tous les `uint64` / `[]uint64` en chaînes décimales (`json:",string"`, `domain.Uint64Slice`) manipulées exclusivement en `BigInt` côté TypeScript.
- **Conditions de réexamen** : Normalisation future dans tous les navigateurs d'en-têtes personnalisés sur `EventSource` (sans urgence, `fetch()` fonctionne déjà partout).
- **Conséquences** : **Positives** : modèle d'authentification homogène et exactitude numérique intégrale prouvée en E2E sur `N = 2,5×10¹⁸`. **Suivi `J1`** : `FIBC_HEADER_BYTES = 24n` et l'estimateur Q128 exact de `bigint.ts` sont alignés sur le backend (`ISS-04c` clos en `J1`) et verrouillés par `scripts/verify_docs.go`.

#### ADR-010 : Sécurité par exécution zéro-shell (`SEC-EXEC-01`), confinement `os.OpenRoot` et supervision coopérative Win11/WSL2

- **Statut** : Acceptée · **Date** : `2026-12-24` · **Propriétaire** : `agbruneau`
- **Déclencheur de réexamen** : Migration vers une exécution Linux native exclusive ou évolution majeure de l'API process/WSL2 sous Windows.
- **Traçabilité** : `REQ-09`, `REQ-10`, `REQ-11`, `NFR-002`, `NFR-003`, `NFR-007` · `CON-05` · `THR-02`, `THR-03`, `THR-10` · `TST-02`, `TST-07`, `TST-08` · `MET-05`, `MET-07`.
- **Contexte** : `Cockpit` et `Colab` lancent des binaires Windows, des workers WSL2 (`fibtitan-cpu`/`cuda`, `fibcalc-gmp`, `google-colab-cli`) et gèrent des fichiers d'artefacts/spill. Un appel shell ouvrirait un vecteur d'injection de commande, et un `Kill()` naïf sous Windows laisserait des workers WSL2 orphelins ou empêcherait `fibcolab` d'arrêter sa VM payante.
- **Options envisagées** :
  | Option | Avantages | Inconvénients et risques | Impact TCO / Délai |
  |---|---|---|---|
  | **Option 1 (Retenue) : Exécution `exec.CommandContext` sans shell (`SEC-EXEC-01`) + `os.OpenRoot` + teardown 3 régimes (`Job Object`, `wsl_supervisor.py`, `CTRL_BREAK_EVENT` `35s`)** | Élimine toute injection shell par AST, bloque la traversée de répertoires au niveau OS, empêche les processus zombies et préserve la grâce `SessionLease` Colab. | Nécessite un petit confinement `unsafe` audité dans `proc_windows.go` et un script Python stdlib embarqué de `201` lignes (`wsl_supervisor.py`). | Faible ; fiabilité opérationnelle critique |
  | **Option 2 : Invocation via `cmd /c` / `bash -lc` et `filepath.Join` manuel** | Écriture rapide. | Vecteur d'injection shell (`THR-02`), failles TOCTOU/symlinks (`THR-03`) et processus WSL2 zombies sur annulation. | Inacceptable en sécurité |
  | **Option 3 : Terminaison brutale `Process.Kill()` sur tous les enfants** | Code uniforme. | Tue `fibcolab.exe` avant `colab stop`, créant des sessions Colab orphelines facturées (`THR-04`). | Risque financier direct |
- **Décision et justification** : Verrouiller `SEC-EXEC-01` par test AST dans `GPU/`, `Colab/` et `Cockpit/`, confiner toutes les écritures/lectures fichiers derrière `*os.Root` (Go `1.24+`) et appliquer les 3 modes de supervision (`ProcessModeLocal` Job Object, `ProcessModeWSLSupervised` via `wsl_supervisor.py` `os.setsid()` + watchdog `stdin` EOF + purge `/var/tmp/fibcockpit/`, `ProcessModeColabCooperative` via `CTRL_BREAK_EVENT` + grâce `35s` + filet `fibcolab stop`).
- **Conditions de réexamen** : Support natif de groupes de processus WSL2 propagés automatiquement par `wsl.exe` sur Windows.
- **Conséquences** : **Positives** : zéro shell, zéro fuite de processus local/WSL2 et fermeture propre des sessions Colab. **Suivi `J5`** : la fenêtre de fermeture console Windows (`CTRL_CLOSE_EVENT`) est désormais maîtrisée en `< 3 s` sans aucun nouvel appel Win32 (`allowedProcs = {procSetInformationJobObject}` inchangé) par fermeture immédiate de `SSEHub` (`< 50 ms`) et exécution parallèle `httpSrv.Shutdown` + `sched.Shutdown` avec flush synchrone `CANCELED < 500 ms` dans `jobs.jsonl` (**`ISS-04b` clos en `J5`**).

---

## 2. Contexte d'affaires

### 2.1 Capacités d'affaires et analyse du statu quo

#### Capacités d'affaires ciblées

| ID | Capacité d'affaires | Domaine | Description et besoin utilisateur auquel elle répond | Bénéfice attendu | Priorité | Composants logiques (`CMP-xx`) |
|---|---|---|---|---|---|---|
| `CAP-01` | **Calcul CPU haute performance et laboratoire algorithmique** | Calcul local CPU | Calculer $F(N)$, $L(N)$ et paires simultanées (`-sequence fib\|lucas\|pair`), listes et plages par 4 algorithmes comparables (`fast`, `matrix`, `fft`, `gmp` opt-in), accélérés en ASM `amd64`/`arm64` (`ADR-0018`), calibrer les seuils matériels (profil v5) et observer les métriques en CLI/TUI. | Référence algorithmique reproductible en Go pur jusqu'à `F(100B)` (`< 2 min` WSL2) à `0 CU`. | Critique | `CMP-06`, `CMP-09` |
| `CAP-02` | **Calcul très grande échelle CPU, CUDA et Out-of-Core** | Calcul HPC GPU/OOC | Calculer $F(N)$, $L(N)$ et `pair` de `0` jusqu'à `2,5×10¹⁸` par bascule automatique sur 4 régimes (`R0..R3`), feuilles NTT `15-smooth` sur CPU `x86-64-v3`/`aarch64` ou GPU NVIDIA, débordement NVMe chaîne I/O 3 étages (`io_uring_direct` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise`) à `0 o` résiduel (`D-08`) et harnais `fibtitan campaign`. | Passage à l'échelle `100B` (`~23 s`), `500B` (`~25m 34s`) et trajectoire `1T..4,39T` sans cluster cloud. | Critique | `CMP-07`, `CMP-08`, `CMP-09` |
| `CAP-03` | **Orchestration élastique Google Colab & VM SSH à la demande** | Calcul distant opt-in | Cross-compiler localement (`linux/amd64` et `linux/arm64`), provisionner sur consentement explicite une VM GPU Colab (`7` profils, `CU`) ou piloter une VM GPU NVMe distante via OpenSSH durci (`--provider ssh`, `USD/h`, `fibcolab campaign --profile B`), exécuter `run` ou `cross-verify` 3 voies et garantir la purge distante (`D-08`) et la libération de session. | Accès ponctuel à des GPU Datacenter (`L4`/`A100`/`H100`/`G4` ou NVMe Profil B) et validation indépendante avec contrôle strict des CU/USD. | Élevée | `CMP-05`, `CMP-06`, `CMP-07`, `CMP-08` |
| `CAP-04` | **Attestation cryptographique, comparaison croisée et vérificateur WASM** | Intégrité et preuve | Émettre, signer (Ed25519 opt-in), vérifier (`VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF`) et comparer (`CompareCerts`) des preuves légères `TitanCert v1.1/v1.2` (identité de Pell incluse) et trames `FIBC` v1 / `LUCC` v1 en CLI, dans `FibCockpit` (`MerkleProofTree`) ou dans le vérificateur public WebAssembly hors-ligne (`titancert-wasm`). | Détection déterministe de toute corruption mémoire/GPU/algorithme sans transférer des gigaoctets et vérification tierce sans serveur. | Critique | `CMP-09`, `CMP-06`, `CMP-07` |
| `CAP-05` | **Diagnostic matériel et planification pré-vol `0 CU / 0 USD`** | Pré-vol et capacité | Sonder RAM, VRAM, disque (`C:` + WSL2 `/var/tmp`, `io_backend_mode`), profils A/B, auth ADC et solde CU ; simuler le régime `R0..R3`, les pics et le pire cas CU/USD avant toute exécution. | Évite les OOM, saturations disque et dépenses CU/USD inutiles par rejet *fail-closed* immédiat. | Élevée | `CMP-03`, `CMP-05`, `CMP-07` |
| `CAP-06` | **Pilotage unifié par cockpit Web local et builds locaux** | Expérience utilisateur | Réunir en un binaire `cockpit.exe` (`FibCockpit v1.3`) hors-ligne les 7 vues de contrôle, `22` routes REST, la gestion confinée des checkpoints OOC, l'inspecteur SVG `MerkleProofTree`, le pilotage SSH `USD/h`, `9` cibles de build local (`0 CU / 0 USD`), l'ordonnancement concurrent et le streaming SSE universel temps réel. | Réduit la friction opérationnelle entre Windows 11, WSL2 et Colab/SSH tout en respectant WCAG AA/AAA. | Élevée | `CMP-01`, `CMP-02`, `CMP-03`, `CMP-04` |
| `CAP-07` | **Gestion confinée d'artefacts et historique persistant** | Traçabilité locale | Explorer `certs/`, `exports/` et `contracts/` RO via `os.OpenRoot`, télécharger par ticket `30s`, consigner les calculs dans `jobs.jsonl` et exporter en JSON/CSV (`BigInt`). | Conservation organisée des preuves légères (`<= 4 KiB` / `<= 6 KiB` `pair`) et comparaison historique sans fuite disque. | Moyenne | `CMP-01`, `CMP-02`, `CMP-03` |
| `CAP-08` | **Assurance qualité reproductible, supply-chain SLSA et gouvernance CI** | Ingénierie et CI | Appliquer les bijections DAG, `44` invariants AST (`9+14+10+11`), `scripts/verify_docs.go` (`6/6`), couvertures `>= 90 %` / `> 90 %` / `>= 95 %`, `GOARCH=386` (`24/24`), fuzzing (`7` CPU + `3` GPU), interopérabilité croisée (`9/9`), 13 jobs GitHub Actions et chaîne de release SLSA v1 Build L2 + SBOM CycloneDX 1.5 à `0 CU / 0 USD`. | Garantit la non-régression multi-plateformes, la vérifiabilité publique hors-ligne (`titancert-wasm`) et l'absence de dérive entre code, contrats et documentation. | Critique | `CMP-10` |

#### Cadrage décisionnel et coût du statu quo

- **Impact du statu quo (« ne rien faire »)** : exploiter séparément des prototypes CLI sans contrat binaire unifié ni cockpit local entraîne trois coûts immédiats : (1) impossibilité de certifier bit à bit un calcul GPU/Colab contre une implémentation CPU indépendante, (2) risque élevé de perte financière par sessions Colab orphelines ou de saturation du disque `C:` par fichiers temporaires multi-centaines de gigaoctets, et (3) coût cognitif élevé lié aux différences de syntaxe (`-n` décimal strict vs suffixes `K/M/B/T`, codes de sortie `{0,1,2,3,4,130}` vs `{0,2,3,4,5}`, routage Windows vs WSL2).
- **Contexte technique et valeur différenciatrice** : la plateforme `Fib` démontre qu'une station locale moderne (CPU 24T + RTX 5080 + NVMe) couplée à une ingénierie algorithmique et système rigoureuse (NTT `3×64`, GPU-Garner, `io_uring`, `PUNCH_HOLE`, `TitanCert v1.1/v1.2`) atteint des paliers `100B`–`500B` (et vise `1T..2T`) à **`0 CU`**, tout en offrant un débordement Colab/SSH contrôlé et une salle de contrôle Web locale autonome (`0` cloud obligatoire, `0` dépendance runtime lourde).
- **Synthèse TCO / ROI** : coût d'exploitation local nul (`0 CU`), empreinte disque résiduelle nulle (`D-08`) et dépense Colab strictement opt-in mesurée à `0,04–0,07 CU` sur la certification croisée `F(10B)` — détails complets en §4.7 et Annexe A.3 (§7.3).

---

### 2.2 Exigences d'affaires clés et traçabilité

- **Références vers les spécifications détaillées (documentation en couches)** : [`Colab/README.md`](../Colab/README.md), [`Cockpit/README.md`](../Cockpit/README.md), [`GPU/docs/adr/0001-architecture-fibtitan.md`](../GPU/docs/adr/0001-architecture-fibtitan.md) (`v2.2`), [`CPU/docs/ARCH.md`](../CPU/docs/ARCH.md) et [`README.md`](../README.md) *(les anciens `PRD.md` `v1.2.0` et `PLAN.md` `J1`–`J7` sont archivés dans l'historique Git)*.

| ID | Exigence d'affaires clé (synthèse) | Capacité (`CAP-xx`) | Priorité | Critère d'acceptation de haut niveau | NFR / ADR liés | Composants (`CMP-xx`) | Preuve de validation (`TST-xx`) |
|---|---|---|---|---|---|---|---|
| `REQ-01` | Calculer exactement $F(N)$, $L(N)$ et la paire simultanée (`--sequence fib\|lucas\|pair`) sur $[0, 2{,}5 \times 10^{18}]$ sans conversion décimale base 10 et afficher la notation scientifique $O(1)$ (`1..34` chiffres, arrondi half-to-even). | `CAP-01`, `CAP-02` | Must | `0` résidu base 10 (`NoBase10Residuals`), parité `sci` `24/24` cas (`P=1,7,15,34`) entre `CPU/` et `GPU/`, `0` `float64` sur `sci61`. | `NFR-001`, `NFR-004`, `ADR-003` | `CMP-06`, `CMP-07`, `CMP-08`, `CMP-09` | `TST-02`, `TST-03`, `TST-05` |
| `REQ-02` | Échanger des résultats binaires bit-identiques par trames canoniques `FIBC` v1 et `LUCC` v1 (`24 + 8L` octets LE, mono-, multi-trames et flux bi-trame `pair`, streaming $O(1)$ RAM). | `CAP-04` | Must | Parité SHA-256 `64/64` entre `fibcalc` et `fibtitan` sur les `9/9` phases `scripts/test-interop.*` (`FIBC` v1, `LUCC` v1, `pair`), `38` vecteurs dorés et jalons `1B`/`10B` (`fib` & `pair`)/`50B`/`100B`. | `NFR-005`, `ADR-003` | `CMP-09`, `CMP-06`, `CMP-07` | `TST-03`, `TST-05` |
| `REQ-03` | Produire, vérifier et comparer les attestations `TitanCert v1.1/v1.2` (`<= 4 KiB` `fib`/`lucas`, `<= 6 KiB` `pair`, `16..32` premiers 63b, `ExactBitlen`/`ExactBitlenLucas` 128b, Binet 832b, `M1`/`M2`, Cassini, identité de Pell `lucas_identity_ok`, `BoundarySHA256`, Merkle RFC 6962 `16 MiB`, Ed25519 opt-in) y compris hors-ligne via `titancert-wasm`, avec distinction honnête E2E vs cohérence. | `CAP-04` | Must | `VERIFIED_END_TO_END` réservé aux `.fibc`/`.lucc`/`pair` complets ; `CERT_CONSISTENT_NOT_E2E_PROOF` sur `.cert.json` seul ; divergence et témoins `PROTO-04` rejetés en code `3` ; Playwright WASM `5/5` PASS. | `NFR-007`, `ADR-004` | `CMP-09`, `CMP-06`, `CMP-07` | `TST-03`, `TST-07`, `TST-09` |
| `REQ-04` | Supporter sur `CPU/` les algorithmes `fast`, `matrix`, `fft`, `all` et `gmp` opt-in (`fib`/`lucas`/`pair`), les noyaux ASM `amd64`/`arm64` (`ADR-0018`), `-list`/`-range`, `-progress-stderr`, `27` variables `FIBCALC_*`, la calibration profil v5, le mode NTT Compact (`< 48 GiB`) et le TUI Bubble Tea. | `CAP-01` | Must | Cohérence multi-algos `-algo all`, `26` vecteurs golden, `F(100B)` Direct & Compact vérifiés, `GOARCH=386` `24/24` PASS, `CPU/scripts/check.{ps1,sh}` verts (`92,0 %`). | `NFR-001`, `NFR-004`, `NFR-006`, `ADR-005` | `CMP-06` | `TST-01`, `TST-05`, `TST-06` |
| `REQ-05` | Exécuter sur `GPU/` les régimes `R0` (`0..93` `fib` / `0..92` `lucas`/`pair`), `R1` (`94..50M` + Milestone DAG), `R2` (NTT `15-smooth` CPU `x86-64-v3`/`aarch64` ou CUDA + GPU-Garner) et `R3` (OOC `Toom`/`SB2x2`/`SB3x3` + chaîne I/O 3 étages + checkpoints `--resume` + harnais `fibtitan campaign`). | `CAP-02` | Must | `0` spill PTX (`300/300`), `compute-sanitizer` `0` erreur, C++20 `50/50` ASan + `9/9` TSan, `F(100B)` `<= 25 s`, `F(500B)` OOC vérifié, `--resume` et `campaign --dry-run` validés. | `NFR-001`, `NFR-003`, `NFR-004`, `ADR-005` | `CMP-07`, `CMP-08` | `TST-04`, `TST-06`, `TST-08` |
| `REQ-06` | Appliquer la règle `D-08` : libération de `100 %` de l'espace temporaire (spill, `.tmp`, checkpoints après succès, profils couverture) sur succès, erreur, timeout et signal ; export `.fibc`/`.lucc` strictement opt-in. | `CAP-02`, `CAP-07` | Must | `0 o` résiduel vérifié dans `--spill-dir` et `--checkpoint-dir` après `F(500B)` live, `F(10B)` `pair`, `--leaf-limbs 64`, `SIGTERM` et tests E2E Cockpit. | `NFR-006`, `NFR-009`, `ADR-006` | `CMP-03`, `CMP-04`, `CMP-05`, `CMP-07`, `CMP-08` | `TST-08`, `TST-09` |
| `REQ-07` | Fournir un diagnostic hôte (`doctor`, `auth-check`) et une planification pré-vol (`plan`) à `0 CU / 0 USD`, rejetant *fail-closed* tout calcul dépassant RAM, VRAM, disque ou capacité Colab/SSH. | `CAP-05` | Must | Rejet code `4` sans allocation ni dépense CU/USD sur `N >= 2T` Colab, `FAT32`/Drive ou marge `< 35 GiB` ; `POST /api/v1/plan` retourne `HTTP 200` avec diagnostic clair. | `NFR-006`, `NFR-009`, `ADR-006`, `ADR-007` | `CMP-03`, `CMP-05`, `CMP-07` | `TST-01`, `TST-08`, `TST-09` |
| `REQ-08` | Orchestrer Google Colab (`7` profils, `--gpu best`, `--yes-spend-cu`, `--max-cu`) et toute VM GPU NVMe distante via OpenSSH durci (`--provider ssh`, `x86_64`/`aarch64`, `--yes-spend-usd`, `--max-usd <= 100.0`, `--timeout <= 12h`, `fibcolab campaign --profile B`) avec Ed25519 `/dev/shm` `0600`, `cross-verify` 3 voies et libération anti-orphelins (`SessionLease`, `leases.json`). | `CAP-03` | Must | `0 CU / 0 USD` par défaut et en CI ; `fibcolab cross-verify` 3 voies `F(10B)` `CERT_COMPARE: MATCH` ; `0` session orpheline après exécution ou annulation ; `109/109` tests Linux PASS. | `NFR-002`, `NFR-007`, `NFR-009`, `ADR-007` | `CMP-05` | `TST-01`, `TST-08`, `TST-10` |
| `REQ-09` | Livrer `FibCockpit v1.3` en exécutable autonome `cockpit.exe` (`//go:embed -tags embed_web`) sur `127.0.0.1`, exposant les 7 vues (`#dashboard`..`#history`), `22` routes REST, les thèmes `dark`/`high-contrast` WCAG AA/AAA, l'inspecteur SVG `MerkleProofTree`, le sélecteur `fib\|lucas\|pair`, le pilotage SSH `USD/h` et 9 cibles de build local (`0 CU / 0 USD`). | `CAP-06` | Must | Démarrage hors-ligne sans Node (`0` CDN, `0` erreur console), **`10/10`** tests Playwright E2E PASS (`14,3 s`), Vitest `54/54` PASS, `9` builds liste blanche sans shell. | `NFR-005`, `NFR-007`, `NFR-008`, `ADR-008` | `CMP-01`, `CMP-02`, `CMP-03`, `CMP-04` | `TST-07`, `TST-09` |
| `REQ-10` | Ordonnancer les exécutions multi-moteurs via file FIFO (`maxQueued = 32`) et sémaphores (`gpuLocalSem`, `heavyLocalSem`, `colabSem`, `engineBuildMu`), diffuser l'état en `fetch()` SSE et préserver `uint64 -> string` / `BigInt`. | `CAP-06` | Must | Zéro contention VRAM/RAM sur `N > 50M`, `0` `EventSource`, `N = 2,5×10¹⁸` manipulé sans perte de précision, annulation coopérative sans processus zombie. | `NFR-001`, `NFR-002`, `NFR-004`, `ADR-009`, `ADR-010` | `CMP-01`, `CMP-02`, `CMP-03`, `CMP-04` | `TST-01`, `TST-08`, `TST-09` |
| `REQ-11` | Permettre la vérification/comparaison d'artefacts confinés (`certs/`, `exports/`, `contracts/` RO), la persistance d'historique `jobs.jsonl` (`compute` seul, export JSON/CSV) et le téléchargement par ticket `30s` à usage unique. | `CAP-04`, `CAP-07` | Must | `os.OpenRoot` empêche toute évasion de répertoire ; rejeu d'un ticket `30s` rejeté `401` ; rotation `jobs.jsonl` à `5 000` entrées / `20 MiB`. | `NFR-003`, `NFR-007`, `ADR-010` | `CMP-02`, `CMP-03`, `CMP-04` | `TST-07`, `TST-09` |
| `REQ-12` | Verrouiller l'isolation boîte noire bidirectionnelle des 4 modules Go, la synchronisation `tools.env` à 4 voies et la reproductibilité des portes qualité locales, CI (13 jobs) et releases SLSA (`release.yml`). | `CAP-08` | Must | `scripts/check.ps1`, `scripts/check.sh`, `scripts/test-wasm-verifier.{sh,ps1}`, 13 jobs `.github/workflows/ci.yml` et dry-run `.github/workflows/release.yml` verts à `0 CU / 0 USD` avec bijection DAG et `0` lien Markdown brisé. | `NFR-005`, `NFR-008`, `ADR-001`, `ADR-002` | `CMP-10` | `TST-01`, `TST-02`, `TST-10` |

---

### 2.3 Processus d'affaires clés

Cette vue (**Scénarios / Cas d'usage**, +1 de Kruchten) décrit les flux utilisateur de bout en bout — nominaux et d'exception. Le comportement technique d'exécution concurrente (verrous, IPC, threads) est décrit dans la vue Processus (§4.2.4, `D08`).

- **Processus nominaux couverts** :
  1. **Pré-vol et diagnostic (`0 CU / 0 USD`)** : vérification des binaires (`discovery`), sonde matérielle (`fibtitan doctor` Windows + WSL2 `/var/tmp` avec `io_backend_mode`), contrôle Colab (`fibcolab auth-check` : ADC 4 scopes, solde CU, sessions orphelines) et simulation `plan` (taille `ExactBitlen`/`ExactBitlenLucas`, régime `R0..R3`, pic RAM/disque, pire cas CU/USD).
  2. **Calcul local et attestation (`0 CU / 0 USD`)** : lancement en mode `fib`, `lucas` ou `pair` sur `CPU/` (`fibcalc`) et/ou `GPU/` (`fibtitan` `inproc`/`cpu`/`cuda`) via Cockpit ou CLI, streaming des événements SSE universels (`target.progress`, `target.log`, `<= 5 Hz`), émission `TitanCert v1.1/v1.2` (`--merkle-chunk 16M`), purge automatique `D-08` (`0 o` résiduel) et journalisation dans `jobs.jsonl`.
  3. **Exécution distante Colab / SSH et certification croisée 3 voies (opt-in)** : passage obligé par la double barrière (`ColabConfirmModal` unifiée `CU`/`USD` + `confirm_spend_cu`/`confirm_spend` + `--yes-spend-cu`/`--yes-spend-usd` + `--max-cu`/`--max-usd`), allocation d'une VM GPU Colab ou connexion OpenSSH durcie (`--provider ssh`), exécution `run`, `cross-verify` (`fibcalc` × `fibtitan`) ou `campaign --profile B`, signature Ed25519 éphémère en `/dev/shm`, vérification locale native (`fibtitan verify`, `fibcalc -compare-cert`) ou WASM hors-ligne, purge distante et libération garantie (`SessionLease` + `leases.json` sur Colab ; notice de résiliation manuelle fournisseur sur SSH).
- **Scénarios d'exception critiques** :
  1. **Échec pré-vol *fail-closed*** : RAM, VRAM, disque (`C:` marge `35 GiB`), FS interdit (`FAT32`/Drive) ou plafond `--max-cu`/`--max-usd` dépassé → refus immédiat (code `4` ou `HTTP 400`, `0 CU / 0 USD` dépensé).
  2. **Refus ou annulation utilisateur** : fermeture `ColabConfirmModal` (`Esc` / `Annuler` par défaut) ou `POST /api/v1/jobs/{id}/cancel` → teardown coopératif (`Job Object`, fermeture `stdin` `wsl_supervisor.py`, `CTRL_BREAK_EVENT` `35s` + `fibcolab stop` ou arrêt parallèle `CTRL_CLOSE_EVENT < 3 s`) et purge `D-08`.
  3. **Divergence cryptographique ou échec de vérification** : discordance entre algorithmes (`-algo all`), entre moteurs (`-compare-cert`) ou signature/Merkle/Pell invalide → échec bloquant code `3` (`ExitVerifyFail` / `ExitErrorMismatch`) et alerte explicite dans l'UI.
- **Validation des parcours utilisateurs** : les parcours ergonomiques de `FibCockpit v1.3` (contraste `dark`/`high-contrast`, zéros débordements `1440×900` et `1280×800`, focalisation sûre sur `Annuler` dans `ColabConfirmModal` `CU`/`USD`, progression SSE universelle, checkpoints OOC, `MerkleProofTree` SVG pur, mode Lucas/pair `TitanCert v1.2`, statut de preuve non ambigu) sont validés automatiquement sur le binaire réel par la suite Playwright E2E (`Cockpit/web/e2e/cockpit.spec.ts`, **`10/10` PASS** à `0 CU / 0 USD` — `TST-09`), complétée par les **`5/5`** scénarios Playwright hors-ligne du vérificateur WASM (`scripts/wasm-verifier-e2e/verifier.spec.mjs`).

#### Diagramme de processus d'affaires — Vue Scénarios (`D03`)

```mermaid
flowchart LR
    subgraph ACT_USER["Utilisateur local (Cockpit ou CLI)"]
        P1["1. Diagnostic doctor / auth-check (0 CU / 0 USD)"]
        P2["2. Choisir N, suite fib/lucas/pair, moteurs et plan (0 CU)"]
        P8["7. Consulter résultats, certificats et jobs.jsonl"]
    end

    subgraph ACT_GATE["Contrôles pré-vol et garde-fous"]
        G1{"Capacité RAM, disque et profil valide ?"}
        G2{"Cible distante opt-in (Colab ou SSH) ?"}
        G3{"Double barrière CU/USD validée (Modal + plafond) ?"}
    end

    subgraph ACT_EXEC["Exécution, preuve et purge D-08"]
        E1["3a. Calcul local CPU / GPU (0 CU) + TitanCert v1.1/v1.2"]
        E2["3b. Exécution VM Colab / SSH + Ed25519 /dev/shm"]
        E3["4. Vérification locale (verify / CompareCerts / WASM)"]
        E4{"Parité et intégrité vérifiées ?"}
        E5["5. Purge D-08 (0 o résiduel) + SessionLease / notice SSH"]
    end

    subgraph ACT_EXC["Gestion des exceptions"]
        X1["Rejet fail-closed (code 4 / HTTP 400 — 0 CU / 0 USD)"]
        X2["Annulation coopérative (Job Object / wsl_supervisor / CTRL_BREAK)"]
        X3["Alerte divergence cryptographique (code 3)"]
    end

    P1 --> P2
    P2 --> G1
    G1 -->|"Non"| X1
    G1 -->|"Oui"| G2
    G2 -->|"Non (local)"| E1
    G2 -->|"Oui (distant)"| G3
    G3 -->|"Refus / Annuler"| X1
    G3 -->|"Confirmé"| E2
    E1 --> E3
    E2 --> E3
    E1 -.->|"Annulation / Signal"| X2
    E2 -.->|"Annulation / Signal"| X2
    X2 --> E5
    E3 --> E4
    E4 -->|"Oui"| E5
    E4 -->|"Non"| X3
    X3 --> E5
    E5 --> P8
```

---

### 2.4 Parties prenantes et gouvernance

| Partie prenante / Rôle | Interne / Externe | Préoccupations et critères de succès | Vues du SAD pertinentes | Implication (RACI / Approbation) |
|---|---|---|---|---|
| **Mainteneur et Architecte principal (`agbruneau`)** | Interne | Cohérence du monorepo, exactitude mathématique, discipline `0 CU` / `D-08`, qualité de code, traçabilité des ADRs et pérennité de l'architecture. | Toutes les vues (12 vues retenues), ADRs | Responsable et Approbateur final (**A/R**) |
| **Utilisateurs HPC / Chercheurs locaux** | Interne / Externe | Vitesse sur grands $N$, reproductibilité des preuves `TitanCert v1.1/v1.2`, stabilité du poste Windows 11/WSL2, protection disque/TBW, ergonomie du Cockpit et accessibilité. | Scénarios, Information, Déploiement, Physique, FinOps | Consulté et valideur d'usage (**C**) |
| **Contributeurs Open Source (Go, C++20, CUDA, TypeScript)** | Externe | Clarté des DAGs (`arch_test.go`), simplicité des portes locales (`check.ps1`/`check.sh`), zéro couplage inter-modules, conventions UTF-8/LF et PS 5.1. | Logique, Processus, Implantation, Données, Livraison | Contributeur / Exécutant (**R**) |
| **Auditeurs sécurité, qualité et CI GitHub Actions** | Interne / Automatisé | Confinement `127.0.0.1`, `SEC-EXEC-01`, `SEC-CKP-01..05`, `0` CVE `govulncheck`, `0` spill PTX, `compute-sanitizer`, couverture `> 90 %` / `>= 95 %`, `0 CU` en CI. | Sécurité, Réseau, Données, Livraison, Opérationnelle | Valideur bloquant automatisé (**A** technique) |
| **Écosystème et fournisseurs amont (Go, NVIDIA CUDA, Google Colab, GitHub, Node/pnpm)** | Externe | Compatibilité des toolchains, contrats CLI/API (`google-colab-cli v0.8.1`, ADC), stabilité WDDM/WSL2, tarification CU et conformité licences Apache-2.0 / BSD-3-Clause. | Déploiement, Intégration, FinOps, Annexe A.4 | Informé / Dépendance amont (**I**) |

---

### 2.5 Exigences non fonctionnelles

#### A. Les 5 catégories fondamentales de NFRs

| ID | Catégorie | Attribut mesuré | Cible mesurable | Condition de charge / Contexte | Méthode de vérification (`TST-xx`) | SLI / Mesure (`MET-xx`) |
|---|---|---|---|---|---|---|
| `NFR-001` | **Scalabilité** | Domaine d'indice, parallélisme et file d'attente | Calcul exact sur $N \in [0, 2{,}5 \times 10^{18}]$ (`MaxBitlen = 2^61`) ; scaling CPU 24T `>= 8×` (`[MESURÉ]` `9,85×` C++20) ; calibration `B_leaf_GPU` de `1,50 GiB` (16 Go) à `10,00 GiB` (96 Go) ; file FIFO Cockpit `MaxQueued = 32` (`DefaultMaxWorkers = 4`). | Mono-indice, listes jusqu'à `100 000` cibles (`Milestone DAG`), exécution concurrente locale gardée par sémaphores. | `TST-04`, `TST-06`, `TST-09` | `MET-01`, `MET-05` |
| `NFR-002` | **Disponibilité et fiabilité** | Fonctionnement hors-ligne, absence de zombies et d'orphelins | `100 %` opérationnel hors-ligne pour `CPU/`, `GPU/` et `Cockpit/` ; `0` processus enfant zombie après annulation ; `0` session Colab orpheline résiduelle (`SessionLease` `30s`, `3` retries `1s/3s/7s`, grâce `35s` Cockpit). | Annulation `SIGINT`/`SIGTERM`/`CTRL_BREAK_EVENT`, coupure `stdin` WSL2, erreurs `HTTP 429`/`503` Colab. | `TST-08`, `TST-09`, `TST-10` | `MET-05`, `MET-06`, `MET-09` |
| `NFR-003` | **Disponibilité et fiabilité (Reprise — RTO/RPO)** | Reprise après interruption OOC et durabilité des registres locaux | En `R3` OOC opt-in (`--checkpoint-dir`), **RPO** = dernier jalon signé `fibtitan-ckpt-v1` (`half`/`quarter`/`all`) et **RTO** de validation `--resume` `< 1 min` (lecture $O(1)$ RAM) ; intégrité atomique `jobs.jsonl` et `leases.json` (`fsync` + `os.Rename`) ; reconnexion SSE `Last-Event-ID` (`500 ms..15 s`, buffer `256`). | Interruption volontaire, panne de courant locale ou déconnexion navigateur pendant un calcul long. | `TST-08`, `TST-09` | `MET-09`, `MET-03` |
| `NFR-004` | **Performance** | Temps mur par palier et latence interactive | `[MESURÉ]` `F(10B)` `2,03 s` GPU / `8,13–8,78 s` CPU (`pair` : `2,72 s` GPU CUDA / `11,41 s` CPU) ; `F(100B)` `22,43–23,91 s` (`<= 25 s`) GPU / `1m 59,78 s` CPU Direct ; `F(500B)` `25m 33,7 s` OOC ; `fibtitan verify` `<= 15 ms` (`8–10 ms`) ; accélération NTT/Garner `ADR-0018` `-56,75 %` (`2,31×`) isolé / `-29,73 %` `BenchmarkNTT` ; dérive `benchstat` `<= 5 %` ; `[PROJETÉ]` `F(1T..2T) <= 60 min` sous `io_uring` + GPU-Garner ; API/SSE locale `< 50 ms`. | Station référence (Core Ultra 9 275HX, 64 GiB DDR5, RTX 5080 16 Go, NVMe Profil A) ; charge interactive locale `Cockpit`. | `TST-04`, `TST-06`, `TST-09` | `MET-01`, `MET-05`, `MET-10` |
| `NFR-005` | **Portabilité et interopérabilité** | OS/architectures, formats et dépendances | Windows 11 `amd64` + Linux/WSL2 Ubuntu 24.04 (`CPU/` également macOS, `arm64` natif `cpu-arm64`, `purego`, `GOARCH=386` `24/24` PASS + cross-build CI, Docker distroless multi-arch ; `GPU/` `fibtitan-cpu` `x86_64`/`aarch64` `gpu-native-arm64` + `wasm32` `titancert-wasm`) ; parité bit à bit `FIBC` v1 / `LUCC` v1 & `TitanCert v1.1/v1.2` ; `0` dépendance tierce Go sur `GPU`/`Colab`/`Cockpit` (`0` `package.json` dans `GPU/`) ; `0` Node au runtime `cockpit.exe` ; UTF-8 sans BOM + LF strict. | Cross-OS Windows ↔ WSL2 ↔ Colab/SSH Ubuntu 24.04 (`x86_64`/`aarch64`) et CI multi-OS/arch (`ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`). | `TST-01`, `TST-02`, `TST-03`, `TST-10` | `MET-04`, `MET-08` |
| `NFR-006` | **Capacité** | Enveloppes RAM, VRAM et stockage transitoire | `[MESURÉ]` `CPU/` `100B` `<= 40,4 GiB` Direct / `<= 28,32 GiB` Compact (`< 32 GiB`) avec `gc_cycles = 0` jusqu'à `10B` ; `GPU/` `peak_vram <= 12,5 GiB` (WDDM 16 Go, `[MESURÉ]` `12 295 MiB`), `F(500B)` `80,82 GiB` disque / `46,04 GiB` RAM (`0` swap) ; garde disque Profil A `~412 GiB` utiles (marge `35 GiB`), Profil B `>= 515 GiB` / `>= 1 To`. | Plafonds matériels station locale et limites `/tmp` (`166–226 GiB`) / RAM (`12,7–167 GiB`) des 7 profils Colab. | `TST-06`, `TST-08` | `MET-02`, `MET-03` |

#### B. Extensions NFRs transversales (Sécurité, Opérabilité, Coûts et Green IT)

| ID | Catégorie | Attribut mesuré | Cible mesurable | Condition / Norme de référence | Vérification (`TST-xx`) | Mesure (`MET-xx`) |
|---|---|---|---|---|---|---|
| `NFR-007` | **Sécurité et conformité** | Confinement local, intégrité, chaîne logistique et licences | Liaison `127.0.0.1` exclusive, `Host` allowlist, `X-Cockpit-Token` 256b temps constant, `CrossOriginProtection`, CSP `'self'`, `0` cookie/`0` CDN/`0` télémétrie, tickets `30s` usage unique, `SEC-EXEC-01` zéro shell, `os.OpenRoot`, Ed25519 `/dev/shm` `0600` + shred, `0` CVE `govulncheck`, licences Apache-2.0 + BSD-3-Clause conformes. | `SEC-CKP-01..05`, `SEC-EXEC-01`, `SEC-CERT-01`, `EF-CKP-08`, `LICENSE`, `NOTICE`. | `TST-02`, `TST-07`, `TST-09` | `MET-07`, `MET-04` |
| `NFR-008` | **Opérabilité, maintenabilité et accessibilité** | Qualité de code, DAG, couverture et accessibilité UI | Bijection DAG 4 modules (`0` import croisé), `44` invariants AST, `0` `//nolint` prod, `0` `package.json` `GPU/`, couverture `>= 90,0 %` (`CPU`) / `> 90,0 %` strict (`GPU`/`Colab`/`Cockpit`/C++20/CUDA/Vitest) et `>= 95,0 %` paquets critiques, `0` lien Markdown brisé, `0` style inline JSX ; thèmes `dark` (`> 17:1`) & `high-contrast` (`21:1`) + `forced-colors` + `prefers-reduced-motion`. | WCAG 2.1 AA/AAA, `golangci-lint@v2.15.0` (21 linters), `ESLint 10.17.0`, `tools.env` synchronisé 4 voies, `verify_docs.go` (`6/6`). | `TST-01`, `TST-02`, `TST-09`, `TST-10` | `MET-08`, `MET-05` |
| `NFR-009` | **Coûts, FinOps et Green IT** | Discipline `0 CU / 0 USD`, zéro résidu disque et durabilité SSD (TBW) | `0 CU / 0 USD` par défaut, en tests et en CI ; plafonds `--max-cu 10.0` (`<= 50.0`) et `--max-usd 5.00` (`<= 100.0`) ; `0 o` résiduel disque (`D-08`) ; suivi SMART `Data Units Written` et garde `--max-tbw-gib` avant campagne `>= 1T` ; `0` AVX-512 `zmm` (évite throttling thermique) et `0` spill registre PTX (efficience GPU maximale). | `D-08`, `R-04` (TBW), `EF-CKP-08`, `SEC-COL-01..06`, `SEC-P5-01`, `ZeroCUAutomatedGates`. | `TST-04`, `TST-08`, `TST-09`, `TST-10` | `MET-03`, `MET-06`, `MET-10` |

---

## 3. Vue conceptuelle de la solution

### 3.1 Architecture conceptuelle globale

La plateforme `Fib` adopte une architecture conceptuelle **100 % déterministe en quatre couches** reposant sur l'isolation boîte noire de quatre modules Go autonomes et sur un noyau de contrats binaires et cryptographiques partagés. Aucune couche IA probabiliste n'existe au runtime (le profil `GREENFIELD` exclut l'extension Agentic AI runtime, comme justifié en §0.2).

#### Diagramme d'architecture conceptuelle globale de `Fib` (`D04`)

```mermaid
flowchart TB
    subgraph L1["Couche 1 — Présentation et interfaces utilisateur"]
        UI_WEB["SPA FibCockpit v1.3 (7 vues, React 19, 0 CDN) et Portail WASM titancert-wasm"]
        UI_CLI["CLIs natifs (fibcalc, fibtitan, fibcolab)"]
        UI_TUI["Tableau de bord TUI Bubble Tea (fibcalc -tui)"]
    end

    subgraph L2["Couche 2 — Contrôle local, sécurité et orchestration"]
        CKP_API["Serveur HTTP/SSE loopback (127.0.0.1, 22 routes, X-Cockpit-Token, CSP)"]
        CKP_SCH["Ordonnanceur FIFO et sémaphores (gpuLocalSem, heavyLocalSem, colabSem, engineBuildMu)"]
        CKP_ADP["Adaptateurs boîte noire, Job Object Win11 et wsl_supervisor.py (201 L)"]
        COL_ORC["Orchestrateur FibColab (Colab 0 CU / SSH 0 USD, Bundle amd64/arm64, SessionLease)"]
    end

    subgraph L3["Couche 3 — Moteurs de calcul déterministes (boîte noire)"]
        ENG_CPU["FibCalc CPU/ (Fast Doubling, Matrix, FFT Fermat, NTT 3x64 ASM amd64/arm64, GMP, Lucas/pair)"]
        ENG_GPU_GO["FibTitan GPU/ Go (R0/R1, Milestone DAG, campaign, IPC JSONL v4, Sysinfo, WASM)"]
        ENG_GPU_NAT["Workers natifs GPU/ (fibtitan-cpu C++20 x86-64/arm64, fibtitan-cuda CUDA, OOC I/O 3 étages)"]
    end

    subgraph L4["Couche 4 — Contrats canoniques, preuves et persistance"]
        C_FIBC["Formats binaires FIBC v1 & LUCC v1 (24+8L o) et notation sci61 O(1)"]
        C_CERT["Protocole TitanCert v1.1/v1.2 (Commit-Then-Challenge, Pell, Merkle 16 MiB, Ed25519)"]
        S_PERS["Persistance confinée os.Root (certs/, exports/, jobs.jsonl, leases.json)"]
        S_EPH["Stockage éphémère D-08 (WSL2 ext4 /var/tmp, /dev/shm 0600 — 0 o résiduel)"]
    end

    UI_WEB <-->|"REST JSON + fetch() SSE"| CKP_API
    CKP_API --> CKP_SCH
    CKP_SCH --> CKP_ADP
    CKP_ADP --> ENG_CPU
    CKP_ADP --> ENG_GPU_GO
    CKP_ADP --> COL_ORC
    UI_CLI --> ENG_CPU
    UI_CLI --> ENG_GPU_GO
    UI_CLI --> COL_ORC
    UI_TUI --> ENG_CPU
    COL_ORC -.->|"Cross-build + VM Colab opt-in"| ENG_CPU
    COL_ORC -.->|"Cross-build + engines.tar.gz"| ENG_GPU_GO
    ENG_GPU_GO <-->|"IPC JSONL v4 (0 shell)"| ENG_GPU_NAT
    ENG_CPU --> C_FIBC
    ENG_CPU --> C_CERT
    ENG_GPU_GO --> C_FIBC
    ENG_GPU_GO --> C_CERT
    ENG_GPU_NAT --> S_EPH
    CKP_API --> S_PERS
    COL_ORC --> S_PERS
    COL_ORC --> S_EPH
```

#### Domaines logiques, frontières et zones de stabilité (`CMP-01`..`CMP-10`)

| ID | Couche / Domaine logique (*Bounded Context*) | Responsabilité principale | Artefacts / Données détenus | Style / Patron principal | Zone de stabilité | Alignement standards `Fib` |
|---|---|---|---|---|---|---|
| `CMP-01` | **SPA Web FibCockpit v1.3** (`Cockpit/web/`, `Cockpit/internal/webui`) | Rendu des 7 vues (`#dashboard`..`#history`), thèmes `dark`/`high-contrast`, client REST (`22` routes) + `fetch()` SSE universel, sélecteur `fib\|lucas\|pair`, calculs `BigInt`, inspecteur SVG `MerkleProofTree`, badge `Pell Identity OK/FAIL`, modale unifiée `ColabConfirmModal` (`CU`/`USD`). | Aucun état serveur — assets immuables embarqués (`//go:embed -tags embed_web`), préférence thème `localStorage`. | SPA React `19.3.1` / TS strict / CSS 7 `@layer`, `0` CDN, `0` style JSX inline | Réversible (UI découplée via API `/api/v1/*`) | `SEC-CKP-03`, WCAG AA/AAA, `ADR-008` |
| `CMP-02` | **Serveur API HTTP/SSE et sécurité loopback** (`Cockpit/cmd/cockpit`, `Cockpit/internal/api`) | Exposition de `22` routes `/api/v1/*` (dont `GET`/`DELETE /api/v1/checkpoints`), diffusion SSE (`SSEHub`, replay `256`, throttling `>= 200 ms`, `Close() < 50 ms`), arrêt parallèle `CTRL_CLOSE_EVENT < 3 s`, vérification `127.0.0.1`, `Host`, `X-Cockpit-Token`, `CrossOriginProtection` et CSP. | État volatile de session (jeton CSPRNG 256b en mémoire, abonnés SSE). | `net/http` Go `1.26.1` stdlib `0-dep`, middlewares défensifs | Socle stable | `SEC-CKP-01..03`, `ADR-008`, `ADR-009` |
| `CMP-03` | **Ordonnanceur, découverte, artefacts et historique** (`Cockpit/internal/scheduler`, `Cockpit/internal/discovery`, `Cockpit/internal/artifacts`, `Cockpit/internal/store`, `Cockpit/internal/domain`) | File FIFO (`32`), sémaphores `gpuLocalSem`/`heavyLocalSem`/`colabSem` + `engineBuildMu`, détection binaires & 9 builds locaux, confinement `os.OpenRoot`, tickets `30s`, `jobs.jsonl`. | `certs/`, `exports/`, `history/jobs.jsonl`, `contracts/` RO, DTOs `uint64 -> string`. | Clean Architecture Go `0-dep`, feuilles pures `domain`/`webui` | Socle stable | `EF-CKP-01..11`, `SEC-CKP-04`, `ADR-010` |
| `CMP-04` | **Adaptateurs boîte noire et pont Win11/WSL2** (`Cockpit/internal/adapters`, `proc_windows.go`, `wsl_supervisor.py`) | Invocation zéro-shell de `fibcalc`, `fibtitan` et `fibcolab`, normalisation codes de sortie (`exitnorm`), Job Object Windows, supervision WSL2 (`201` lignes) et grâce Colab `35s`. | Répertoires éphémères `/var/tmp/fibcockpit/` (purgés en `finally:` / `D-08`). | Adaptateurs boîte noire, supervision coopérative 3 régimes | Socle stable | `SEC-EXEC-01`, `EF-CKP-12`, `ADR-010` |
| `CMP-05` | **Orchestrateur Colab & VM SSH à la demande** (`Colab/`, `remote_agent.py`) | Contrôle ADC `0 CU`, planification 7 profils, budgets `--max-cu`/`--max-usd`, cross-build `linux/{amd64,arm64}` + `engines.tar.gz`, transports `colab ssh`/`exec` & OpenSSH durci `--provider ssh`, `SessionLease`, `cross-verify` et `campaign --profile B`. | `leases.json` (`$HOME/.config/fibcolab`, `0600`), clés Ed25519 éphémères `/dev/shm` (shredded), `remote_agent.py` (`523` lignes). | CLI Go `0-dep`, DAG `9/10/5`, boîte noire sans code Fibonacci | Réversible (interface `Client` abstraite) | `SEC-COL-01..06`, `SEC-P5-01..02`, `ADR-007` |
| `CMP-06` | **Moteur CPU multi-algorithmes, calibration et TUI** (`CPU/`) | Calcul `fast`/`matrix`/`fft`/`all`/`gmp` (`-sequence fib\|lucas\|pair`), hybride Fermat FFT (`704` mots) + NTT `3×64` `5-smooth` (`> 192M` mots), `GCController`, calibration v5, `27` variables `FIBCALC_*`, CLI (`-progress-stderr`) et TUI Bubble Tea. | `.fibcalc_calibration.json` (profil utilisateur `v5`), profil PGO `CPU/cmd/fibcalc/default.pgo` (`72 226` o). | Clean Architecture Go DAG `24/49`, `0` `unsafe` prod, `9+20` noyaux ASM `amd64` + `9+20` `arm64` (`4` `.s`) | Socle stable | Décisions locales CPU `0001`–`0018`, `ADR-005` |
| `CMP-07` | **Orchestrateur GPU/OOC Go, chemins rapides et vérificateur WASM** (`GPU/cmd/fibtitan`, `GPU/cmd/titancert-wasm`, `GPU/web/verifier/`, `GPU/internal/cli`, `GPU/internal/dag`, `GPU/internal/fastpath`, `GPU/internal/protocol`, `GPU/internal/sysinfo`) | Parseur 8 sous-commandes (dont `campaign`), régimes in-process `R0`/`R1` + `Milestone DAG`, sonde `doctor` (`io_backend_mode`)/planification `R2`/`R3`/Toom, client IPC JSONL v4 Commit-Then-Challenge, et vérificateur public WebAssembly hors-ligne (`File.slice()` `16 MiB` $O(1)$ RAM, `0` CDN, `0` `package.json`). | Checkpoints opt-in `fibtitan-ckpt-v1` (auto-purgés `D-08`), rapports `--json`, bundle statique `GPU/build/verifier/`. | Clean Architecture Go `0-dep` DAG `11/13/4`, `SEC-EXEC-01`, `SEC-P6-02..03` | Socle stable | Décisions locales GPU `0001` & `0002`, `ADR-005`, `ADR-006`, `D-PGM-16` |
| `CMP-08` | **Workers natifs C++20 et CUDA C++20** (`GPU/engines/common`, `GPU/engines/cpu`, `GPU/engines/cuda`) | NTT `3×64` `15-smooth` (Winograd-3/5), `GPU-Garner` 192 bits, cœur OOC `K2` (`Toom-2..6`, `SB2x2`/`SB3x3`, `SlabFile` chaîne I/O 3 étages `io_uring_direct` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise`, `PUNCH_HOLE`), `SHA-NI` & `ARMv8.2 +crypto`, `fib`/`lucas`/`pair`. | Dalles éphémères `.fibtitan_slab_*` (libérées `100 %` sur sortie/signal `D-08`). | Natif C++20 `x86-64-v3` (`0` `zmm`) / `armv8.2-a` + CUDA `sm_80..sm_120` (`0` spill PTX), `0` lib externe (`readelf -d`) | Socle stable | `D-02`, `D-08`, `ADR-002`, `ADR-005` |
| `CMP-09` | **Contrats numériques et cryptographiques miroir** (`CPU/internal/fibc`, `CPU/internal/oracle`, `GPU/internal/fibc`, `GPU/internal/oracle`) | Encodage/décodage `FIBC` v1 & `LUCC` v1 (`pair` bi-trame) streaming, `BoundarySHA256`, Merkle RFC 6962, `sci61` sans `float64`, `ExactBitlen`/`ExactBitlenLucas` 128b, Binet 832b, défis 63b Sinclair-7, identité de Pell, `TitanCert v1.1/v1.2`, Ed25519, `CompareCerts`. | Schémas canoniques faisant autorité (`GPU/contracts/fib_*.fibc`, `GPU/contracts/lucas_*.lucc`, `CPU/internal/fibonacci/testdata/fibonacci_golden.json`). | Feuilles pures (`0` import interne, `0` dep externe), parité prouvée par `scripts/test-interop.{sh,ps1}` (`9/9`) | Socle ultra-stable | `ADR-003`, `ADR-004` |
| `CMP-10` | **Harnais d'orchestration qualité, interop, CI et release SLSA** (`Makefile`, `scripts/`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`) | Synchronisation `tools.env` 4 voies, portes locales cross-OS, interopérabilité croisée `fibcalc` ↔ `fibtitan`, harnais WASM `scripts/test-wasm-verifier.{sh,ps1}`, 13 jobs GitHub Actions et pipeline de release SLSA v1 Build L2 + SBOM CycloneDX 1.5 (`0 CU / 0 USD`). | Pipelines CI/CD, SBOM CycloneDX 1.5, `SHA256SUMS.txt`, attestations SLSA, règles de qualité et liens Markdown. | Automatisation déterministe cross-OS (`check.ps1`, `check.sh`, `SEC-P6-01`) | Socle stable | `CON-08`, `ADR-001`, `D-PGM-15` |

- **Arbitrage Monorepo à 4 modules isolés vs Monolithe unique vs Microservices distribués** (`ADR-001`) : un monolithe Go unique contaminerait les moteurs `0-dep` (`GPU/`, `Colab/`, `Cockpit/`) avec les 34 dépendances de `CPU/` (`8` directes + `26` indirectes) et affaiblirait l'isolation `0 CU` ; inversement, des microservices réseau distribués ajouteraient une complexité opérationnelle (orchestrateur de conteneurs, découverte réseau, TLS inter-services, sérialisation réseau) sans justification sur une station locale mono-utilisateur. Le choix retenu — **4 modules Go autonomes collaborant par contrats CLI/IPC/fichiers boîte noire** — combine la simplicité de déploiement mono-poste, l'indépendance de compilation et la rigueur de frontières vérifiées mécaniquement par AST.
- **Critères *future-ready*** :
  - *Extensibilité* : ajout d'un nouveau moteur (ex. GPU AMD ROCm, backend Vulkan/SYCL ou nouveau fournisseur VM distant) par simple implémentation du contrat `FIBC`/`LUCC` v1 + `TitanCert v1.1/v1.2` et d'un nouvel adaptateur dans `CMP-04`, sans toucher aux autres modules.
  - *Réutilisabilité* : les 12 en-têtes `GPU/engines/common/` sont partagés entre `fibtitan-cpu` et `fibtitan-cuda` ; `FIBC`/`LUCC` v1 et `TitanCert v1.1/v1.2` servent identiquement en local, en WSL2, en CI, dans le vérificateur WASM et sur Google Colab/SSH.
  - *Interopérabilité* : formats binaires et JSON documentés, encodage `uint64 -> string`, Merkle RFC 6962 et Ed25519 standards.
  - *Portabilité* : repli Go pur (`-tags purego`), compilation `CGO_ENABLED=0` pour `fibcalc`/`fibtitan`/`fibcolab`, empaquetage `//go:embed` autonome et image Docker distroless.

---

## 4. Architecture de la solution

Cette section détaille l'architecture technique de la plateforme `Fib` selon sept vues complémentaires — information (§4.1), applicative, implantation et processus (§4.2), données (§4.3), intégration (§4.4), infrastructure et déploiement (§4.5), sécurité (§4.6) et coûts/FinOps (§4.7) — en traçant directement les composants `CMP-01`..`CMP-10`, les interfaces `INT-01`..`INT-09` et les menaces `THR-01`..`THR-10` vers les décisions `ADR-001`..`ADR-010`, exigences `REQ-01`..`REQ-12` et `NFR-001`..`NFR-009`.

---

### 4.1 Architecture d'information

La plateforme expose une surface Web unifiée hors-ligne (**`FibCockpit v1.3`**, `CMP-01`, `ADR-008`, `REQ-09`) complétée par trois interfaces en ligne de commande spécialisées (`fibcalc`, `fibtitan`, `fibcolab`), une interface terminal interactive **Bubble Tea** (`fibcalc -tui`, `REQ-04`) et le portail statique public WebAssembly hors-ligne (`GPU/web/verifier/`). L'architecture d'information est organisée autour d'une taxonomie déterministe centrée sur trois concepts de premier rang : le **calcul** (indice $N \in [0, 2{,}5 \times 10^{18}]$, suite `--sequence fib|lucas|pair` et cible moteur), la **preuve** (`TitanCert v1.1/v1.2`, `FIBC` v1 / `LUCC` v1, identité de Pell, arbre de Merkle RFC 6962) et le **budget** (`0 CU / 0 USD` local par défaut, garde-fou explicite sur débordement Colab ou SSH).

#### Organisation de la navigation et des 7 vues de `FibCockpit`

Le routeur SPA par fragment d'URL (`parseRouteFromHash` dans [App.tsx](../Cockpit/web/src/App.tsx)) évite toute dépendance de routage externe et s'articule autour d'une charpente persistante :

- **Bandeau supérieur persistant** (`3.5rem` / `56px`) : identité de la plateforme, indicateur d'état du flux `fetch()` SSE, pastilles de santé des trois moteurs (`CPU`, `GPU`, `Colab`), solde Google Colab et compteur de sessions actives avec bouton coupe-circuit rouge **`Stop all`** (`0 CU`), accès au tiroir de tâches (`JobsDrawer`) et commutateur de thème (`ThemeToggle` `dark` / `high-contrast`).
- **Barre latérale** (`15rem` / `240px`, repliable sous `860px`) donnant un accès direct aux **7 vues** sans sous-menu profond.
- **Tiroir latéral `JobsDrawer`** (`26rem`, fermeture au clavier par `Escape`) listant les tâches actives et récentes (`compute` et `build`) avec annulation individuelle.
- **Accessibilité et annonces dynamiques** (`NFR-008`) : région `aria-live="polite"` amortie à `60 ms` ([CockpitContext.tsx](../Cockpit/web/src/context/CockpitContext.tsx)) pour les transitions de statut et `role="alert"` immédiat pour les erreurs critiques ou sessions Colab orphelines.

#### Architecture d'information et navigation de `FibCockpit` et surfaces CLI/TUI (`D05`)

```mermaid
flowchart TD
    USER["Utilisateur local - Navigateur ou Terminal"]

    subgraph WEB["Surface primaire - SPA Web FibCockpit v1.3 sur 127.0.0.1:8787"]
        TOP["TopBar 56px - État SSE, Santé 3 moteurs, Solde CU, Stop all, ThemeToggle"]
        SIDE["Sidebar 240px - Navigation hash 7 vues"]
        DRAWER["JobsDrawer 26rem - File active, Progression, Annulation"]
        MODAL["ColabConfirmModal - Balise dialog native unifiée CU/USD et autoFocus Annuler"]

        V1["Vue #dashboard - 4 KPIs, 9 builds locaux, Doctor Win/WSL2, Statut Colab"]
        V2["Vue #studio - Calcul single/list/range, fib/lucas/pair, 8 cibles, Plan, SSE"]
        V3["Vue #cpu - FibCalc multi-algos, fib/lucas/pair, Mémoire/GC, Calibration v5"]
        V4["Vue #gpu - FibTitan R0..R3, Toom/Compact, Checkpoints OOC, Doctor"]
        V5["Vue #colab - Coupe-circuit 0 CU, 7 profils, SSH VM USD/h, Sessions TTL, Confirm"]
        V6["Vue #verify - Explorateur 3 portées, Verify E2E, MerkleProofTree SVG, Ticket 30s"]
        V7["Vue #history - Filtres JSONL compute, Pell/Sequence, LatencyChart SVG, JSON/CSV"]
    end

    subgraph CLI["Surfaces secondaires - Terminaux locaux et Portail WASM"]
        C1["CLI fibcalc et TUI Bubble Tea - -tui, -machine, -sequence, -progress-stderr"]
        C2["CLI fibtitan - 8 sous-commandes (dont campaign) et mode --json"]
        C3["CLI fibcolab - 10 sous-commandes (dont campaign) et --provider colab/ssh"]
        C4["Portail statique WASM titancert-wasm - Hors-ligne 0 CDN File.slice 16 MiB"]
    end

    USER --> TOP
    USER --> C1
    USER --> C2
    USER --> C3
    USER --> C4
    TOP --> SIDE
    TOP --> DRAWER
    SIDE --> V1
    SIDE --> V2
    SIDE --> V3
    SIDE --> V4
    SIDE --> V5
    SIDE --> V6
    SIDE --> V7
    V2 -.-> MODAL
    V5 -.-> MODAL
```

| Vue / Surface | Route ou entrée | Rôle informationnel principal | Contrôles et garde-fous UX vérifiés | Sources |
|---|---|---|---|---|
| **Tableau de bord** | `#dashboard` | Santé globale (4 KPIs), état `doctor` Windows 11 et WSL2 `/var/tmp` (`io_backend_mode`), statut/orphelins Colab (`0 CU`), 5 derniers calculs | **9 boutons de build local** liste blanche (`0 CU`), rafraîchissement sans effet de bord financier | [DashboardView.tsx](../Cockpit/web/src/views/DashboardView.tsx) |
| **Studio multi-moteurs** | `#studio` | Saisie `BigInt` (`IndexInput`, 7 présets `1M` à `1T`, télémétrie $O(1)$), sélecteur `--sequence fib\|lucas\|pair`, modes `single`, `list`, `range` (expansion GPU `<= 64` termes), sélection jusqu'à 8 cibles + bascule `Colab (CU)` / `SSH VM (USD/h)` | Planification pré-vol `POST /api/v1/plan`, `--merkle-chunk 16M` synchronisé, notice `D-08` et export `.fibc`/`.lucc` opt-in, barres `<progress>` SSE universelles (`<= 5 Hz`), indicateur `Pell Identity OK/FAIL` et bannière de parité | [StudioView.tsx](../Cockpit/web/src/views/StudioView.tsx), [IndexInput.tsx](../Cockpit/web/src/components/IndexInput.tsx) |
| **Moteur CPU** | `#cpu` | Pilotage dédié `fibcalc` (`fast`, `matrix`, `fft`, `all`, `gmp`), `-sequence fib\|lucas\|pair`, `-list`/`-range`, `-memory-limit`, `-gc-control`, progression `-progress-stderr`, seuils et calibration v5 | Désactivation automatique de `-cert-out` sur `-list`/`-range`, validation syntaxique des suffixes mémoire, `TitanCert v1.1/v1.2` | [CPUView.tsx](../Cockpit/web/src/views/CPUView.tsx) |
| **Moteur GPU / OOC** | `#gpu` | `doctor` Windows et WSL2, simulateur `plan` (`R0..R3`, `leaf_limbs`, chaîne Toom, `--compact`), `calc`/`list` (`--sequence fib\|lucas\|pair`), `--punch-hole`, inventaire/reprise `resume_checkpoint_id` et purge `DELETE /api/v1/checkpoints/{id}` | Éclatement automatique des certificats unitaires en mode `list`, contrôle strict `ext4` WSL2, confinement `os.OpenRoot` + `wsl_supervisor.py` | [GPUView.tsx](../Cockpit/web/src/views/GPUView.tsx) |
| **Débordement Colab & SSH** | `#colab` | Planificateur hors-ligne 7 profils (`radiogroup`), sélecteur `--sequence fib\|lucas\|pair`, bascule **`Colab (CU)`** vs **`SSH VM (USD/h, <= 12h)`**, gestion des sessions (`up` TTL `<= 3000s`, `url`, `stop`), lancement opt-in (`probe`, `run-gpu`, `run-cpu`, `cross-verify`) | Barre coupe-circuit `0 CU` (`Purger orphelins`, `Stop all`), double confirmation `<dialog>` unifiée `ColabConfirmModal` (`CU`/`USD`, `closedby="closerequest"`, `autoFocus` sur `Annuler`), notice résiliation manuelle fournisseur SSH | [ColabView.tsx](../Cockpit/web/src/views/ColabView.tsx), [ColabConfirmModal.tsx](../Cockpit/web/src/components/ColabConfirmModal.tsx) |
| **Vérification et artefacts** | `#verify` | Explorateur confiné sur 3 portées (`certs`, `exports` `.fibc`/`.lucc`, `contracts` RO `fib_*.fibc` & `lucas_*.lucc`), vérificateurs `fibtitan verify` et `fibcalc -verify`, comparateur croisé | Inspecteur `TitanCert v1.1/v1.2` en `BigInt` (badge `Sequence` + `Pell Identity OK/FAIL`), inspecteur visuel SVG pur [`MerkleProofTree.tsx`](../Cockpit/web/src/components/MerkleProofTree.tsx) (`--verify-merkle-chunk`, `0` style inline), `--require-ed25519`, téléchargement par ticket à usage unique `30s` | [VerifyView.tsx](../Cockpit/web/src/views/VerifyView.tsx), [MerkleProofTree.tsx](../Cockpit/web/src/components/MerkleProofTree.tsx) |
| **Historique** | `#history` | Filtres (`engine`, `status`, `min_n`, `max_n`), badges `Sequence` et `Pell Identity OK/FAIL`, tri (`date_desc`, `n_desc`, `elapsed_asc`, `elapsed_desc`), graphique SVG natif `LatencyChart` (`role="img"`) | Lecture du journal JSONL (`compute` uniquement), export structuré JSON et CSV RFC 4180 sans troncature `Number()` | [HistoryView.tsx](../Cockpit/web/src/views/HistoryView.tsx), [LatencyChart.tsx](../Cockpit/web/src/components/LatencyChart.tsx) |

#### Système visuel « Black Dark Orange Brûlé », contraste élevé et zéro-FOUC

Le design system (`[VÉRIFIÉ]`, `NFR-008`) bannit tout framework CSS externe, toute police CDN et toute prop JSX `style={...}` (verrouillé par [invariants_test.go](../Cockpit/internal/invariants_test.go) et [eslint.config.js](../Cockpit/web/eslint.config.js)). La feuille de style repose sur **7 couches CSS explicites** déclarées dans [reset.css](../Cockpit/web/src/styles/reset.css) (`@layer reset, tokens, base, layout, components, views, utilities;`) sans sélecteur universel `*` :

- **Thème `dark` par défaut (Black Dark Orange Brûlé)** ([tokens.css](../Cockpit/web/src/styles/tokens.css)) : canevas `#09090b`, surfaces étagées `#111114` / `#17161a` / `#211e22`, bordures `#272329` / `#47362e` / `#ea580c`, texte principal `#f5f2ed` (`> 17:1` WCAG AAA), secondaire `#b8afa5` (`> 8,2:1` AAA), tertiaire `#92887d` (`>= 5,2:1` AA+), CTA `#ea580c` / survol `#f97316` avec encre `#09090b` (`font-weight: 600`, `>= 6,2:1`), focus `#fb923c` / `#fdba74`, halo `rgba(234, 88, 12, 0.14)` et jetons sémantiques `#4ade80` / `#fbbf24` / `#f87171` / `#38bdf8` (`>= 7:1` AAA).
- **Thème `high-contrast` (`[data-theme='high-contrast']`)** : fond noir pur `#000000`, surfaces `#0a0a0c` / `#121215` / `#1c1a1f`, bordures `2px` `#7a6855` / `#ff9f43`, texte `#ffffff` (`21:1` AAA), accents ambre brûlé `#ff9f43` / `#ffb347` sur encre `#000000` (`>= 10:1` AAA), contour focus `3px` et statuts `#6ee7b7` / `#fde047` / `#ff6b6b` / `#7dd3fc`.
- **Ergonomie, accessibilité et zéro-FOUC** : prise en charge de `@media (forced-colors: active)` (`Canvas`, `CanvasText`, `Highlight`, `ButtonBorder`), transitions `140ms` strictement opt-in sous `@media (prefers-reduced-motion: no-preference)`, alignement tabulaire `font-variant-numeric: tabular-nums`, cibles interactives `>= 24×24px`, polices système locales (`Segoe UI`, `Cascadia Code`, `Consolas`). Le document [index.html](../Cockpit/web/index.html) (`lang="fr-CA"`, `data-theme="dark"`, `color-scheme: dark`) exécute de manière synchrone [theme-init.js](../Cockpit/web/public/theme-init.js) avant le premier rendu pour appliquer `localStorage.getItem('fibcockpit-theme')` sans aucun `<script>` inline (compatible `script-src 'self'`).

---

### 4.2 Architecture applicative, implantation et vue processus

#### 4.2.1 Blocs applicatifs et choix technologiques

La plateforme combine un plan de contrôle local en **Go `1.26.1`** (exécuté localement sous toolchain `go1.27.5` `[VÉRIFIÉ]`), une SPA **React `19.3.1` / TypeScript `5.9.3` / Vite `8.4.5`** embarquée dans un binaire unique par `//go:embed` (`ADR-008`), un vérificateur public **WebAssembly** hors-ligne (`GOOS=js GOARCH=wasm`, `0` `package.json`), et des noyaux de calcul haute performance en **Go pur + assembleur `amd64`/`arm64`** (`CPU/`), **C++20 `x86-64-v3`/`armv8.2-a`** et **CUDA C++20 `sm_80..sm_120`** (`GPU/engines/`, `ADR-005`).

#### Blocs applicatifs, moteurs de calcul et magasins de données de `Fib` (`D06`)

```mermaid
flowchart TB
    subgraph UI["Présentation locale hors-ligne"]
        SPA["CMP-01 - SPA FibCockpit v1.3 React 19.3.1 / TS 5.9.3 / Vite 8.4.5"]
        TUI["Surface TUI Bubble Tea, CLIs natifs et Portail WASM titancert-wasm"]
    end

    subgraph CTRL["Plan de contrôle local - cockpit.exe Go 1.26.1 0-dep"]
        API["CMP-02 - Serveur HTTP/SSE, 22 routes /api/v1, Middlewares SEC-CKP"]
        CORE["CMP-03 - Scheduler FIFO, Discovery 9 builds, Artifacts os.Root, Store JSONL"]
        ADAPT["CMP-04 - Adaptateurs boîte noire, Job Object Win et wsl_supervisor.py (201 L)"]
    end

    subgraph ENGINES["Moteurs de calcul et orchestrateur Colab/SSH - Boîte noire"]
        CPUENG["CMP-06 - fibcalc CPU Go : Fast/Matrix/FFT/NTT 3x64 ASM amd64+arm64, gmp, Lucas/pair"]
        GPUORCH["CMP-07 - fibtitan GPU Go : R0/R1 inproc, DAG, campaign, IPC v4, titancert-wasm"]
        GPUNAT["CMP-08 - Workers C++20 x86-64-v3/aarch64 et CUDA sm_80..sm_120 : NTT 15-smooth, OOC I/O 3 étages"]
        COLAB["CMP-05 - fibcolab Go : Colab CU / SSH USD, Bundle amd64+arm64, SessionLease, remote_agent.py"]
        CRYPTO["CMP-09 - Codecs miroir : FIBC v1, LUCC v1, sci61, TitanCert v1.1/v1.2, Pell, Merkle 16M, Ed25519"]
    end

    subgraph DATA["Magasins locaux, éphémères et gouvernance CI"]
        LOCALST["Stockage local confiné : certs, exports, contracts RO, jobs.jsonl, leases.json"]
        SPILL["Spill éphémère WSL2 ext4 /var/tmp/fibcockpit et checkpoints OOC - Purge D-08"]
        CIHARN["CMP-10 - Harnais racine : check.sh/ps1, test-interop, test-wasm-verifier, CI 13 jobs et release.yml SLSA"]
    end

    SPA -->|"REST JSON et fetch SSE"| API
    API --> CORE
    CORE --> ADAPT
    TUI --> CPUENG
    TUI --> GPUORCH
    TUI --> COLAB
    ADAPT --> CPUENG
    ADAPT --> GPUORCH
    ADAPT --> COLAB
    GPUORCH -->|"IPC JSONL v4 --stdio-v4"| GPUNAT
    CPUENG --> CRYPTO
    GPUORCH --> CRYPTO
    GPUNAT --> CRYPTO
    CORE --> LOCALST
    COLAB --> LOCALST
    GPUNAT --> SPILL
    ADAPT --> SPILL
    CIHARN -.->|"Vérification 0 CU"| ENGINES
    CIHARN -.->|"Vérification 0 CU"| CTRL
```

| Composant | Bloc applicatif | Stack et versions exactes `[VÉRIFIÉ]` | Politique de dépendances | Exigences et ADRs |
|---|---|---|---|---|
| `CMP-01` | SPA Web `FibCockpit` ([Cockpit/web](../Cockpit/web), [webui.go](../Cockpit/internal/webui/webui.go)) | React `19.3.1`, React DOM `19.3.1`, TypeScript `5.9.3`, Vite `8.4.5`, CSS `@layer` natif | 2 deps prod (`react`, `react-dom`) ; `0` UI kit, `0` CDN, `0` Node au runtime (`//go:embed -tags embed_web`) | `REQ-09`, `NFR-008`, `ADR-008` |
| `CMP-02` | Serveur HTTP/SSE et sécurité loopback ([main.go](../Cockpit/cmd/cockpit/main.go), [server.go](../Cockpit/internal/api/server.go)) | Go `1.26.1` (`net/http`, `CrossOriginProtection`, `crypto/rand`, `crypto/subtle`, `SSEHub`) | `0` dépendance Go tierce (`0` `go.sum`) | `REQ-09`, `REQ-10`, `NFR-007`, `ADR-002`, `ADR-009` |
| `CMP-03` | Ordonnanceur, découverte, artefacts et historique ([scheduler.go](../Cockpit/internal/scheduler/scheduler.go), [discovery.go](../Cockpit/internal/discovery/discovery.go), [artifacts.go](../Cockpit/internal/artifacts/artifacts.go), [store.go](../Cockpit/internal/store/store.go)) | Go `1.26.1` (`os.OpenRoot`, sémaphores annulables, `sync.RWMutex`, JSONL `O_APPEND` + `fsync`, DTOs `uint64` en `string`) | `0` dépendance Go tierce ; isolation totale via `domain` pur | `REQ-10`, `REQ-11`, `NFR-001`, `NFR-003`, `ADR-002`, `ADR-006` |
| `CMP-04` | Adaptateurs boîte noire et pont Windows/WSL2 ([runner.go](../Cockpit/internal/adapters/runner.go), [proc_windows.go](../Cockpit/internal/adapters/proc_windows.go), [wsl_supervisor.py](../Cockpit/internal/adapters/embedded/wsl_supervisor.py)) | Go `1.26.1` (`kernel32.dll` Job Object, `CTRL_BREAK_EVENT`) + Python 3 stdlib embarqué (`201` lignes) | `0` dépendance Go tierce ; `unsafe` confiné AST à `proc_windows.go` seul | `REQ-07`, `REQ-12`, `NFR-002`, `NFR-007`, `ADR-001`, `ADR-010` |
| `CMP-05` | Orchestrateur Colab & VM SSH à la demande ([Colab/cmd/fibcolab](../Colab/cmd/fibcolab), [orchestrator.go](../Colab/internal/orchestrator/orchestrator.go), [remote_agent.py](../Colab/internal/colabcli/embedded/remote_agent.py)) | Go `1.26.1` (`archive/tar`, `compress/gzip`, Ed25519 stdlib, OpenSSH durci `--provider ssh`) + Python 3 stdlib embarqué (`523` lignes) + `google-colab-cli >= 0.8.1` | `0` dépendance Go tierce (`0` `go.sum`, `0` `unsafe`) | `REQ-08`, `NFR-009`, `ADR-002`, `ADR-007` |
| `CMP-06` | Moteur CPU multi-algorithmes, calibration et TUI ([CPU/cmd/fibcalc](../CPU/cmd/fibcalc), [CPU/internal/fibonacci](../CPU/internal/fibonacci), [CPU/internal/bigfft](../CPU/internal/bigfft)) | Go `1.26.1`, `9+20` noyaux assembleur `amd64` ([arith_amd64.s](../CPU/internal/bigfft/arith_amd64.s), [ntt_kernels_amd64.s](../CPU/internal/bigfft/ntt_kernels_amd64.s)) + `9+20` noyaux `arm64` ([arith_arm64.s](../CPU/internal/bigfft/arith_arm64.s), [ntt_kernels_arm64.s](../CPU/internal/bigfft/ntt_kernels_arm64.s)), repli `purego`, `//go:build gmp` opt-in (`libgmp 6.3.0`), `-sequence fib\|lucas\|pair` | 8 deps Go directes confinées à `CPU/` (`x/sync`, `x/sys`, Charmbracelet TUI, `gopsutil/v4`, `gopter`, `ncw/gmp`) ; `0` `unsafe` en prod | `REQ-01`, `REQ-04`, `NFR-004`, `NFR-005`, `ADR-005` |
| `CMP-07` | Orchestrateur GPU/OOC Go, chemins `R0`/`R1`, IPC et vérificateur WASM ([GPU/cmd/fibtitan](../GPU/cmd/fibtitan), [GPU/cmd/titancert-wasm](../GPU/cmd/titancert-wasm), [planner.go](../GPU/internal/dag/planner.go), [plan.go](../GPU/internal/sysinfo/plan.go), [protocol.go](../GPU/internal/protocol/protocol.go)) | Go `1.26.1` (`math/big` Takahashi-GMP V3 + Lucas, Milestone DAG `<= 100 000` cibles, IPC JSONL v4, `campaign`, `titancert-wasm` + portail `GPU/web/verifier/`) | `0` dépendance Go tierce (`0` `go.sum`, `0` `package.json`) ; `unsafe` confiné AST à `probe_windows.go` seul | `REQ-05`, `REQ-06`, `REQ-07`, `NFR-001`, `ADR-002`, `ADR-005` |
| `CMP-08` | Workers natifs C++20 et CUDA C++20 ([GPU/engines/common](../GPU/engines/common), [GPU/engines/cpu](../GPU/engines/cpu), [GPU/engines/cuda](../GPU/engines/cuda)) | C++20 `g++ -O3 -march=x86-64-v3` (`0` AVX-512 `zmm`, SHA-NI) / `-march=armv8.2-a` (`ARMv8.2 +crypto`, `12` en-têtes partagés) ; CUDA C++20 `nvcc 13.0 --cudart static` (`sm_80..sm_120`, `0` spill PTX) ; chaîne I/O 3 étages (`io_uring_direct` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise`) | **`0` bibliothèque dynamique externe** (`readelf -d` rejette `libgmp`, `libcufft`, `liburing`, `libaio`, `libcrypto`, `libzstd`) ; syscalls Linux `io_uring` directs | `REQ-05`, `REQ-06`, `NFR-004`, `NFR-006`, `ADR-002`, `ADR-005`, `ADR-006` |
| `CMP-09` | Noyau cryptographique et codecs canoniques miroir ([CPU/internal/fibc](../CPU/internal/fibc), [CPU/internal/oracle](../CPU/internal/oracle), [GPU/internal/fibc](../GPU/internal/fibc), [GPU/internal/oracle](../GPU/internal/oracle)) | Implémentations miroirs indépendantes (`0` import partagé) : `FIBC` v1, `LUCC` v1 (`pair` bi-trame), `sci61`, `TitanCert v1.1/v1.2`, identité de Pell, Merkle RFC 6962 `16 MiB`, Ed25519, `CompareCerts` | `0` dépendance externe ; parité bit à bit vérifiée par `test-interop` (`9/9`, `TST-03`) | `REQ-01`, `REQ-02`, `REQ-03`, `NFR-005`, `ADR-001`, `ADR-003`, `ADR-004` |
| `CMP-10` | Harnais qualité, interopérabilité, CI et release SLSA ([Makefile](../Makefile), [scripts/check.sh](../scripts/check.sh), [scripts/check.ps1](../scripts/check.ps1), [ci.yml](../.github/workflows/ci.yml), [release.yml](../.github/workflows/release.yml)) | GNU Make, Bash strict, PowerShell 5.1 ASCII, GitHub Actions (`13` jobs `ubuntu-latest`, `ubuntu-24.04-arm` et `windows-latest` + `release.yml` SLSA v1 Build L2 / SBOM CycloneDX 1.5), outils épinglés 4 voies `tools.env` | `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `gosec@v2.30.0` via `go run` ; 100 % actions `release.yml` épinglées SHA 40 hex ; `0 CU / 0 USD` | `REQ-12`, `NFR-008`, `NFR-009`, `ADR-001`, `D-PGM-15` |

#### Algorithmes, seuils numériques exacts et régimes de calcul (`ADR-005`)

**Moteur `CPU/` (`CMP-06`) — Hybride Fermat FFT + NTT `3×64` bits `5-smooth` (`[VÉRIFIÉ]`)** :

- **Calculateurs** : chemin rapide `uint64` (`0` allocation) pour $n \le 93$ (`fibmath.MaxUint64Index`) ; **`fast`** par récurrence de **Takahashi à 2 carrés** avec recombinaison parallèle en 2 passes (`takahashiCombine >= 65 536` mots) et produit final zéro-copie dans `detachedResult` ([fastdoubling.go](../CPU/internal/fibonacci/fastdoubling.go)) ; **`matrix`** à 3 produits symétriques (`isFibSymMatrix`), carré réduit à 2 carrés via déterminant suivi (`knownFibDet`, décision locale CPU `0016` [0016-audit-2026-12-08-scale-10b-decisions.md](../CPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md)) et repli Strassen (`DefaultStrassenThreshold = 1 024` bits) ; **`fft`** (`FFTOnlyStrategy`) ; **`gmp`** opt-in (`//go:build gmp`, 5 tampons `mpz_t` rotatifs) ; modes `-list` et `-range` en RAM $O(B)$ sur 2 tampons roulants.
- **Seuils et bascules exacts** ([constants.go](../CPU/internal/fibonacci/constants.go), [fermat.go](../CPU/internal/bigfft/fermat.go), [ntt_3p64.go](../CPU/internal/bigfft/ntt_3p64.go)) :
  - `DefaultParallelThreshold = 16 384` bits (`32 768` heuristique CLI pour `17+` CPU), `DefaultFFTThreshold = 220 000` bits en 64 bits (`110 000` en 32 bits, déclenchement dès $n = 633\,790$ sur `fast`), fenêtre outer-parallel FFT `(1 000 000, 4 000 000]` bits, profondeur parallèle interne `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24T) avec work-stealing `parallelSteal`.
  - **Fermat FFT récursive** ($\mathbb{Z}/(2^k+1)$, `9` primitives assembleur `arith_amd64.s` + `arith_arm64.s`, repli `(!amd64 && !arm64) || purego`) : `smallMulThreshold = 30` mots, **`defaultFermatRecursiveFFTThreshold = 704` mots** et **`defaultFermatRecursiveFFTSqrThreshold = 704` mots** *(resynchronisé sur toute la documentation vivante `CPU/docs/**` et les commentaires Go en jalon `J1`, `ISS-05b` clos)*.
  - **Bascule hybride NTT `3×64` bits `5-smooth`** (décisions locales CPU [`0017`](../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) & [`0018`](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md)) : activée dès **`defaultNTTThresholdWords = 192 << 20`** (`192M` mots $\approx 1{,}50\text{ GiB}$, $\approx F(17{,}7\text{B})$), transformation 4-step *strip-mined L2-fused* ($N = r_0 \cdot 2^k, r_0 \in \{1, 3, 5\}, k \in [10, 32]$) + CRT Garner 192 bits parallèle (`nttGarnerChunkWords = 65 536`), accélérée par **`20` noyaux ASM BMI2/ADX `amd64`** (`ntt_kernels_amd64.s`, `-56,75 %` / `2,31×` geomean isolé, `-29,73 %` geomean `BenchmarkNTT`, `0` `zmm` vérifié sur `1 354` symboles module dans `CPU/scripts/check.sh` étape `1b`) et **`20` noyaux ARMv8 `arm64`** (`ntt_kernels_arm64.s`). Mode **Direct** par défaut ; mode **Compact** Karatsuba 1 niveau demi-taille `N/2` activé automatiquement sous **`compactNTTMemoryThreshold = 48 GiB`** (`0 < -memory-limit < 48G`). Suites `-sequence fib|lucas|pair` supportées (`matrix` à `0` produit supplémentaire en Lucas).
- **Mémoire, GC et calibration** : `CalculationArena` à 5 slots ($\approx 2{,}66\times$ `wordsNeeded`), `largeWordPools` 20 classes quart d'octave (`20M..512M` mots), `TransformCache` LRU borné à `min(48 × fibBytes, 512 MiB)`, modèle budgétaire par morceaux à genou **`nttBudgetKneeBytes = 868 MiB`** (`15,81 GiB` @ `10B`, `26,10 GiB` @ `50B`, `38,22 GiB` @ `100B`, [budget.go](../CPU/internal/fibonacci/memory/budget.go)), `GCController` non-STW via `runtime/metrics` (`gc_cycles = 0` mesuré jusqu'à `10B`, [gc_control.go](../CPU/internal/fibonacci/memory/gc_control.go)), calibration 3 niveaux profil **v5** (fraîcheur `168h`).

**Triade NTT `3×64` bits partagée entre `CPU/` et `GPU/` (`[VÉRIFIÉ]`)** ([ntt_primes.go](../CPU/internal/bigfft/ntt_primes.go), [primes_3p64.hpp](../GPU/engines/common/primes_3p64.hpp), [garner_192.hpp](../GPU/engines/common/garner_192.hpp)) :
- $P_1 = 2^{64} - 2^{32} + 1$ (`0xffffffff00000001`, Goldilocks, $g_1 = 7, v_2 = 32$) ;
- $P_2 = 2^{64} - 2^{40} + 1$ (`0xffffff0000000001`, Solinas/Montgomery, $g_2 = 19, v_2 = 40$) ;
- $P_3 = 2^{64} - 241 \cdot 2^{32} + 1$ (`0xffffff0f00000001`, Montgomery, $g_3 = 7, v_2 = 32$) ;
- Marge dynamique Garner 192 bits de `28,09` bits jusqu'à $M \le 15 \cdot 2^{32}$.

**Moteur `GPU/` (`CMP-07`, `CMP-08`) — Quatre régimes adaptatifs `R0..R3` (`[VÉRIFIÉ]`)** (décision locale GPU `0001` [0001-architecture-fibtitan.md](../GPU/docs/adr/0001-architecture-fibtitan.md)) :

| Régime | Domaine d'activation | Algorithme et moteur exact | Empreinte RAM / VRAM / Disque |
|---|---|---|---|
| **`R0`** | $0 \le N \le 93$ en `fib` ($0 \le N \le 92$ en `lucas`/`pair`) en `auto` ou `inproc` | Registres `uint64` en processus (`fibUint64`/`lucasUint64`), `0` sonde matérielle | `4 096` o RAM, `0` o disque |
| **`R1`** | $94 \le N \le 50\,000\,000$ ($93+$ en `lucas`/`pair`) en `auto`, ou `--engine inproc` (garde `6 × ResultBytes <= RAMAvail`) | Go `math/big` Takahashi-GMP 2 carrés V3 + pas final Lucas 1 produit ; multi-cibles par **Milestone DAG** (`SMALL`, `ADD_DELTA <= 64`, `TRIPLE`, `DOUBLE`/`DOUBLE_ADD1`, jusqu'à `100 000` cibles) | `max(64 KiB, 6 × ResultBytes)` RAM, `0` o disque |
| **`R2`** | Worker natif `cpu` ou `cuda` tant que `parentLimbs <= leafLimbs` | Feuille unique **NTT `3×64` bits `15-smooth`** ($M = r_0 \cdot 2^k, r_0 \in \{1, 3, 5, 15\}, k \le 32$, plafond `15 << 32`), têtes Winograd-3/Winograd-5, `SCHOOLBOOK_THRESHOLD_64 = 32`, CRT CPU (`x86-64-v3`/`aarch64`) ou `GPU-Garner` (`19,35 ms` `[MESURÉ]`) | `100%_RAM` (`4×` parent CUDA, `10×` CPU), `0` o disque |
| **`R3`** | Worker natif `cpu` ou `cuda` dès `parentLimbs > leafLimbs` | **Out-of-Core `K2`** : solveur `SolveOptimalToomChain` (`T_GPU + T_NVMe`) sur chaînes décroissantes Toom `{6, 5, 4, 3, 2}` (profondeur `1..4`) + mode Compact racine **`SB2x2`** / **`SB3x3`** sur **`SlabFile`** chaîne I/O 3 étages (`io_uring_direct` → `DirectPreadPoolEngine` `O_DIRECT` sous `seccomp` → `buffered_fadvise`, THP `2 MiB`, `FALLOC_FL_PUNCH_HOLE` `4–16 MiB`, fenêtre `4M` limbes = `32 MiB`) | Modes nominaux (`FULL_RAM`, `HALF_RAM`) ou compacts (`SBm` pic disque $\frac{3m+1}{2m}S$) ; **`0` o résiduel `D-08`** |

- **Calibration `B_leaf_GPU` (`D-02`, `[VÉRIFIÉ]`)** : [plan.go](../GPU/internal/sysinfo/plan.go) calibre par paliers VRAM (`<= 20 GiB` → `1,50 GiB` local 16 Go WDDM `<= 12,5 GiB` ; `<= 28 GiB` → `2,50 GiB` L4 ; `<= 48 GiB` → `4,00 GiB` A100-40 ; `<= 88 GiB` → `8,00 GiB` A100/H100-80 ; `> 88 GiB` → `10,00 GiB` G4-96) ; côté CUDA host ([cuda_leaf_15smooth.cuh](../GPU/engines/cuda/include/cuda_leaf_15smooth.cuh)), des seuils inférieurs compatibles IEC/SI (`>= 88 / 72 / 36 / 21 / 14 / 8 GiB`) ajoutent les paliers `0,75 GiB` et `0,25 GiB`, un double tampon pinned `2 × 64 MiB = 128 MiB` et `300/300` instanciations de kernels à `0` spill registre (`sm_80..sm_120`).
- **Repères de performance vérifiés** : `F(10B)` `[MESURÉ]` `2,03 s` RTX 5080 / `8,13–8,78 s` CPU (`9,54 s` wall certifié) / `11,04 s` Colab T4 (`--high-mem`), et mode simultané **`pair` (`F(10B)`+`L(10B)`)** **`2,72 s`** CUDA (`2,27 GiB`, `+34 %`) / **`11,41 s`** CPU (`+20 %`, `CERT_COMPARE: MATCH`, `0 CU`) ; `F(100B)` `[MESURÉ]` `22,43–23,91 s` CUDA (`21,80 GiB` RAM, `0` o disque) / `1m 59,78 s` CPU Direct (`40,39 GiB`) / `2m 35,72 s` CPU Compact (`28,32 GiB`) ; `F(500B)` OOC `R3` `[MESURÉ]` `25m 33,7 s` (`80,82 GiB` pic disque à `40` o du plan, `46,04 GiB` RAM, `0` swap, `0` o résiduel) ; paliers `F(1T)..F(2,42T)` (Profil A) et `F(3,21T)..F(4,39T)` (Profil B) explicitement **`[PROJETÉ]`** (`ISS-01`, `ISS-02`, `RSK-08`).

#### 4.2.2 Sélection des patrons d'architecture

| Patron d'architecture retenu | Application concrète dans `Fib` | Problème résolu et bénéfice | Alternative rejetée (et raison) | ADRs liées |
|---|---|---|---|---|
| **Clean Architecture en DAG verrouillé par AST** | 4 tests `arch_test.go` imposant une bijection stricte des imports internes par module | Empêche toute dérive cyclique ou fuite de couche dans le temps | Conventions documentaires seules (dérive silencieuse) | `ADR-001` |
| **Isolation boîte noire multi-processus** | Communication entre `CPU/`, `GPU/`, `Colab/` et `Cockpit/` exclusivement par CLI/IPC/fichiers canoniques (`0` import inter-modules) | Déploiement et cycles d'évolution indépendants, zéro couplage ABI/Go | Monolithe Go ou bibliothèque interne partagée (contamine `0-dep` et couple les builds) | `ADR-001`, `ADR-002` |
| **Calcul hybride multi-régimes adaptatif** | Bascule automatique `R0..R3` (`GPU/`), Fermat → NTT `3×64` (`CPU/`) et Direct → Compact sous plafond RAM | Optimisation transparente de $N = 0$ à $2{,}5 \times 10^{18}$ sans réglage manuel | Algorithme unique (trop lent à $100\text{B}+$ ou OOM sur station locale) | `ADR-005` |
| **Streaming Out-of-Core `SlabFile` + `PUNCH_HOLE`** | Décomposition Toom incrémentale sur disque `ext4` avec restitution de blocs en cours de vol et purge `D-08` | Dépasse la RAM locale (`51 GiB`) sur `F(500B)+` avec `0` o résiduel en sortie | Swap OS ou écriture intégrale non libérée (thrashing, saturation `C:` Profil A) | `ADR-005`, `ADR-006` |
| **Protocole cryptographique Commit-Then-Challenge** | Engagement `COMMIT_ITEM` suivi de `16..32` défis 63 bits CSPRNG post-engagement et vérification Merkle RFC 6962 | Détection de corruption mémoire/calcul sans rapatriement intégral `.fibc` | Vérification décimale base 10 (coût prohibitif) ou confiance aveugle dans le worker | `ADR-003`, `ADR-004` |
| **Binaire autonome embarqué (`//go:embed`)** | `cockpit.exe` compilé avec `-tags embed_web` servant la SPA React compilée sans serveur tiers | Expérience mono-fichier hors-ligne (`0` Node runtime, `0` CDN, `0` installateur) | Application Electron ou serveur Node permanent (lourdeur, surface CVE JS runtime) | `ADR-008` |
| **Streaming `fetch()` SSE authentifié** | Flux unidirectionnel `GET /api/v1/events` avec en-tête `X-Cockpit-Token` et reprise `Last-Event-ID` | Temps réel robuste sans exposer le jeton en URL ni créer de cookie | `EventSource` natif (pas d'en-tête custom) ou WebSocket (complexité bidirectionnelle inutile) | `ADR-009` |
| **Supervision coopérative à 3 régimes** | `Job Object` Windows, `wsl_supervisor.py` (EOF `stdin` → `SIGTERM`/`SIGKILL`) et `CTRL_BREAK_EVENT` + `SessionLease` | Élimine processus zombies et sessions Colab orphelines sur annulation ou crash | `exec.CommandContext` brut seul (tue `wsl.exe` en laissant le worker Linux orphelin) | `ADR-007`, `ADR-010` |

#### 4.2.3 Vue d'implantation et de développement

Le dépôt `C:\Github\Fibonacci` matérialise **4 modules Go indépendants** (`go.mod` propres, `0` arête d'import entre `Fib/CPU`, `Fib/GPU`, `Fib/Colab` et `Fib/Cockpit`, vérifié bidirectionnellement par les 4 fichiers `invariants_test.go`, `TST-02`), ainsi que l'arbre natif C++20/CUDA [GPU/engines](../GPU/engines) et l'application frontend [Cockpit/web](../Cockpit/web).

#### Vue d'implantation — Isolation boîte noire et bijection DAG des 4 modules Go (`D07`)

```mermaid
flowchart TB
    subgraph M1["Module CPU/ - 24 paquets, 49 arêtes, 13 feuilles prod"]
        C_CMD["cmd/fibcalc"] --> C_APP["internal/app"]
        C_APP --> C_CLI["internal/cli et internal/tui"]
        C_CLI --> C_CRYPTO["Feuilles : fibc, oracle"]
        C_APP --> C_CAL["internal/calibration et internal/config"]
        C_APP --> C_ORCH["internal/orchestration"]
        C_ORCH --> C_FIB["internal/fibonacci"]
        C_FIB --> C_MEM["internal/fibonacci/memory"]
        C_FIB --> C_BIG["Feuilles : bigfft, fibmath, progress"]
    end

    subgraph M2["Module GPU/ - 11 paquets, 13 arêtes, 4 feuilles pures"]
        G_CMD["cmd/fibtitan"] --> G_CLI["internal/cli"]
        G_WASM["cmd/titancert-wasm"] --> G_CRYPTO["Feuilles crypto : fibc, oracle"]
        G_CLI --> G_FP["internal/fastpath"]
        G_CLI --> G_PR["internal/protocol"]
        G_CLI --> G_SYS["Feuilles système : dag, sysinfo"]
        G_CLI --> G_CRYPTO
        G_FP --> G_SYS
        G_FP --> G_CRYPTO
        G_PR --> G_SYS
        G_PR --> G_CRYPTO
    end

    subgraph M3["Module Colab/ - 9 paquets, 10 arêtes, 5 feuilles"]
        L_CMD["cmd/fibcolab"] --> L_CLI["internal/cli"]
        L_CLI --> L_ORCH["internal/orchestrator"]
        L_CLI --> L_PURE["Feuilles pures : budget, remoteprobe, report"]
        L_ORCH --> L_PURE
        L_ORCH --> L_IO["Feuilles IO : colabcli, bundle"]
    end

    subgraph M4["Module Cockpit/ - 10 paquets, 22 arêtes, 2 feuilles"]
        K_CMD["cmd/cockpit"] --> K_API["internal/api"]
        K_CMD --> K_SCH["internal/scheduler"]
        K_API --> K_SCH
        K_API --> K_WEB["Feuille : internal/webui"]
        K_SCH --> K_ADP["internal/adapters"]
        K_SCH --> K_ART["internal/artifacts et internal/store"]
        K_CMD --> K_DIS["internal/discovery"]
        K_ADP --> K_DOM["Feuille pure : internal/domain"]
        K_ART --> K_DOM
        K_DIS --> K_DOM
    end

    M4 -.->|"CLI boîte noire uniquement - 0 import Go"| M1
    M4 -.->|"CLI boîte noire uniquement - 0 import Go"| M2
    M4 -.->|"CLI boîte noire uniquement - 0 import Go"| M3
```

| Module Go (`go 1.26.1`) | Paquets / Arêtes / Feuilles (`arch_test.go`) `[VÉRIFIÉ]` | Dépendances Go / `go.sum` | Politique `unsafe` AST | `//nolint` prod | Artefacts d'implantation clés | Sources |
|---|---|---|---|---|---|---|
| `github.com/agbruneau/Fib/CPU` (`CMP-06`) | **`24`** (`22` prod + `2` test) / **`49`** / **`13`** prod *(aligné dans `CPU/docs/**` en `J1`, `ISS-05b` clos)* | 8 directes + 26 indirectes (`CPU/go.mod`, `CPU/go.sum` `682` lignes) | **`0`** en prod (2 tests d'arène seuls) | `0` (`16` `#nosec` locaux justifiés) | Binaire `fibcalc` (Win/Linux/macOS/`arm64`/`purego`/`gmp`, `GOARCH=386` `24/24` tests PASS, `157` `.go` + `4` `.s` ASM), image Docker distroless multi-arch [CPU/Dockerfile](../CPU/Dockerfile) | [CPU/internal/arch_test.go](../CPU/internal/arch_test.go), [CPU/internal/invariants_test.go](../CPU/internal/invariants_test.go) |
| `github.com/agbruneau/Fib/GPU` (`CMP-07`, `CMP-08`) | **`11`** (`9` prod + `2` test) / **`13`** / **`4`** pures (`dag`, `fibc`, `oracle`, `sysinfo`) | **`0`** tierce (aucun `go.sum`, `0` `package.json`) | Confiné AST à [probe_windows.go](../GPU/internal/sysinfo/probe_windows.go) (`3` appels `kernel32.dll`) | **`0`** (Go et C++/CUDA) | Binaire `fibtitan` + `titancert-wasm` (`5 432 862 o` brut / `1 503 803 o` gzip + portail statique `GPU/web/verifier/`) + `12` en-têtes C++20 [GPU/engines/common](../GPU/engines/common) + workers `fibtitan-cpu` (`x86_64`/`aarch64`) et `fibtitan-cuda` | [GPU/internal/arch_test.go](../GPU/internal/arch_test.go), [GPU/internal/invariants_test.go](../GPU/internal/invariants_test.go) |
| `github.com/agbruneau/Fib/Colab` (`CMP-05`) | **`9`** (`8` prod + `1` test) / **`10`** / **`5`** (`budget`, `remoteprobe`, `report`, `colabcli`, `bundle`) | **`0`** tierce (aucun `go.sum`) | **`0`** sur 100 % du module | **`0`** | Binaire `fibcolab` (`--provider colab\|ssh`), [remote_agent.py](../Colab/internal/colabcli/embedded/remote_agent.py) (`523` lignes) embarqué, notebook [fibcolab_ondemand.ipynb](../Colab/notebooks/fibcolab_ondemand.ipynb) | [Colab/internal/arch_test.go](../Colab/internal/arch_test.go), [Colab/internal/invariants_test.go](../Colab/internal/invariants_test.go) |
| `github.com/agbruneau/Fib/Cockpit` (`CMP-01`..`CMP-04`) | **`10`** (`9` prod + `1` test) / **`22`** / **`2`** (`webui`, `domain`) | **`0`** tierce (aucun `go.sum`) | Confiné AST à [proc_windows.go](../Cockpit/internal/adapters/proc_windows.go) (`SetInformationJobObject`) | **`0`** | Binaire `cockpit.exe` (`-tags embed_web` via [embed_prod.go](../Cockpit/internal/webui/embed_prod.go) vs dev [embed_dev.go](../Cockpit/internal/webui/embed_dev.go)), [wsl_supervisor.py](../Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`201` lignes) | [Cockpit/internal/arch_test.go](../Cockpit/internal/arch_test.go), [Cockpit/internal/invariants_test.go](../Cockpit/internal/invariants_test.go) |

#### 4.2.4 Vue Processus (Kruchten 4+1 : exécution, concurrence et synchronisation)

La vue processus régit trois niveaux de concurrence distincts : (1) l'ordonnancement multi-jobs dans `Cockpit`, (2) le parallélisme intra-moteur (`CPU` multi-threads, pipeline CUDA + `io_uring`), et (3) l'arrêt coopératif sans zombie entre Windows 11, WSL2 et Google Colab (`REQ-10`, `NFR-001`, `NFR-002`, `ADR-010`).

#### Vue Processus (Kruchten 4+1) — Ordonnancement concurrent, pont WSL2 et Commit-Then-Challenge (`D08`)

```mermaid
sequenceDiagram
    autonumber
    participant UI as Navigateur SPA
    participant API as API et SSEHub
    participant SCH as Scheduler FIFO
    participant ADP as Adapter et wsl_supervisor
    participant TITAN as fibtitan Go WSL2
    participant CUDA as fibtitan-cuda C++20
    participant FS as Stockage ext4 et os.Root

    UI->>API: POST /api/v1/jobs avec X-Cockpit-Token
    API->>SCH: Enqueue compute MaxQueued 32
    API-->>UI: HTTP 202 Accepted job_id
    SCH->>SCH: Acquire ordre strict engineBuildMu.RLock puis heavyLocalSem puis gpuLocalSem
    SCH->>ADP: Démarrage ProcessModeWSLSupervised
    ADP->>TITAN: wsl.exe -e python3 -I wsl_supervisor.py -- fibtitan calc --json
    TITAN->>CUDA: Spawn sans shell fibtitan-cuda --stdio-v4
    TITAN->>CUDA: INIT mode, targets, leaf_limbs, spill_dir ext4
    loop Étapes Fast Doubling ou Toom OOC
        CUDA->>FS: SlabFile io_uring et PUNCH_HOLE 4-16 MiB
        CUDA-->>TITAN: PROGRESS phase, step, total_steps, elapsed_ms
        TITAN-->>ADP: stderr ligne worker phase et step
        ADP-->>API: Diffusion event target.progress
        API-->>UI: Flux fetch SSE frame text/event-stream
    end
    CUDA-->>TITAN: COMMIT_ITEM fibc_sha256, boundary_sha256, low/top, merkle_root
    TITAN->>TITAN: Vérification ExactBitlen, Binet 832b, boundary, sci61
    TITAN->>CUDA: CHALLENGE_ITEM 16..32 premiers 63b CSPRNG
    CUDA-->>TITAN: PROOF_ITEM residues
    TITAN->>TITAN: Vérification FastDoublingModUint64
    CUDA-->>TITAN: DONE peak_disk_bytes, ram_peak_bytes
    TITAN->>FS: Écriture TitanCert v1.1/v1.2 et purge D-08 0 o résiduel
    TITAN-->>ADP: CalcJSONReport sur stdout
    ADP->>FS: Purge safe_cleanup /var/tmp/fibcockpit/spill/job_id
    ADP-->>SCH: Normalisation code sortie ARC-07
    SCH->>FS: Append atomique jobs.jsonl via os.OpenRoot
    SCH->>SCH: Release LIFO gpuLocalSem, heavyLocalSem, engineBuildMu.RUnlock
    SCH-->>API: Diffusion event job.updated
    API-->>UI: Mise à jour statut et preuve VERIFIED
```

- **Ordonnancement et prévention d'interblocage ([scheduler.go](../Cockpit/internal/scheduler/scheduler.go), `[VÉRIFIÉ]`)** :
  - File FIFO bornée à **`MaxQueued = 32`** (rejet `HTTP 429` `ERR_QUEUE_FULL`), pool `DefaultMaxWorkers = 4`, rétention en mémoire `MaxTrackedJobs = 200`, séparation stricte `job_kind: "compute"` vs `"build"`.
  - Les verrous conceptuels `gpuLocalMu`, `heavyLocalMu` et `colabMu` sont implémentés par des **sémaphores canaux bufferisés de capacité `1` annulables par `ctx.Done()`** : `gpuLocalSem` (sérialise `gpu:cuda` pour prévenir le dépassement VRAM WDDM `RSK-05`), `heavyLocalSem` (sérialise `cpu:fibcalc`, `gpu:cpu`, `gpu:cuda` dès $N > 50\,000\,000$), `colabSem` (sérialise `colab:*`), complétés par `engineBuildMu map[string]*sync.RWMutex` (`cpu`, `gpu`, `colab` : `RLock` pendant un calcul, `Lock` exclusif pendant un build pour éviter les verrous `.exe` sous Windows, `THR-10`).
  - **Ordre canonique d'acquisition** (`acquireTargetLocks` dans `scheduler.go` L550–L594) : `engineBuildMu.RLock` → `heavyLocalSem` → `gpuLocalSem` → `colabSem`, avec libération inverse (LIFO), garantissant l'absence structurelle d'interblocage.
- **Parallélisme intra-moteur** : dans `CPU/`, `GCController` sérialise `GOGC`/`GOMEMLIMIT` via `gcGlobalMu` et `gcActiveDepth` (décision locale CPU `0005` [0005-gc-control-concurrent.md](../CPU/docs/adr/0005-gc-control-concurrent.md)) pour `-algo all` ; dans `GPU/`, [parallel_pool.hpp](../GPU/engines/common/parallel_pool.hpp) atteint `9,85×` sur 24T (`[MESURÉ]`) et `fibtitan-cuda` recouvre transferts PCIe et calculs NTT par double tampon pinned (`2 × 64 MiB`).
- **Teardown coopératif à 3 régimes ([proc.go](../Cockpit/internal/adapters/proc.go), [proc_windows.go](../Cockpit/internal/adapters/proc_windows.go), [proc_unix.go](../Cockpit/internal/adapters/proc_unix.go), [wsl_supervisor.py](../Cockpit/internal/adapters/embedded/wsl_supervisor.py), `ADR-010`)** :
  1. **`ProcessModeLocal` (natif Windows / Unix)** : `CREATE_NEW_PROCESS_GROUP` (`0x200`) + attachement au **Job Object Windows** (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE = 0x2000`) garantissant l'arrêt de toute l'arborescence enfant même en cas de crash de `cockpit.exe` (Unix : `Setpgid: true` + `kill(-pid, SIGKILL)`).
  2. **`ProcessModeWSLSupervised` (workers WSL2)** : `wsl.exe -e /usr/bin/python3 -I -c <script> --cleanup-dir /var/tmp/fibcockpit/... -- <bin> <args...>`. Le superviseur démarre le moteur dans sa propre session (`start_new_session=True`), surveille `sys.stdin` dans un thread daemon et, dès EOF (annulation ou crash hôte), envoie `SIGTERM` au groupe de processus, attend `GRACE_SECONDS = 5.0` s (`6s` côté Go) puis escalade en `SIGKILL` avant de purger uniquement les chemins strictement sous `/var/tmp/fibcockpit/`.
  3. **`ProcessModeColabCooperative` (`fibcolab`)** : session pré-nommée `-s fc-ckp-<ts36>-<rand4>`, signal `CTRL_BREAK_EVENT` (`SIGINT` Unix) avec période de grâce **`ColabGracePeriod = 35s`** laissant `SessionLease` libérer la VM (`30s` + 3 tentatives `1s`/`3s`/`7s`), doublé d'un filet de sécurité `fibcolab stop -s` sur annulation et `fibcolab stop --orphans` à l'arrêt du serveur (`NFR-002`, `MET-05`, `MET-06`). Sur fermeture de console Windows (`CTRL_CLOSE_EVENT`), `Cockpit/cmd/cockpit/main.go` ferme `SSEHub` en `< 50 ms` puis arrête en parallèle `httpSrv.Shutdown` et `sched.Shutdown` avec flush synchrone `CANCELED < 500 ms` dans `jobs.jsonl` (cycle complet `< 3 s`, `ISS-04b` clos en `J5`).

---

### 4.3 Architecture de données

#### 4.3.1 Domaines, systèmes faisant autorité, modèle ERD et contrats de données

La plateforme ne gère **aucune donnée personnelle (PII)** et **aucune base de données relationnelle externe** : elle manipule exclusivement des entiers exacts binaires, des attestations cryptographiques JSON, des journaux locaux append-only et des états temporaires de calcul OOC.

#### Modèle conceptuel et logique des données et preuves `Fib` (`D09`)

```mermaid
erDiagram
    JOB_COMPUTE ||--|{ JOB_TARGET : "orchestre"
    JOB_TARGET ||--o| TITAN_CERT : "produit"
    JOB_TARGET ||--o| FIBC_FRAME : "exporte opt-in"
    JOB_TARGET ||--o{ CHECKPOINT_OOC : "sauvegarde R3"
    JOB_TARGET }o--o| COLAB_LEASE : "exécute sur"
    JOB_TARGET }o--o| CALIBRATION_PROFILE : "utilise CPU"
    TITAN_CERT ||--o| MERKLE_TREE : "engage racine 16M"
    FIBC_FRAME ||--o| MERKLE_TREE : "découpe en blocs"

    JOB_COMPUTE {
        string job_id PK
        string job_kind
        string mode
        string n_str
        string status
        string created_at
        string elapsed_ms
    }

    JOB_TARGET {
        string target_id PK
        string job_id FK
        string engine_target
        string regime
        string exit_code
        string proof_status
        string ram_peak_bytes
        string peak_disk_bytes
    }

    TITAN_CERT {
        string cert_sha256 PK
        string cert_version
        string n_str
        string bitlen
        string limbs
        string fibc_sha256
        string boundary_sha256
        string merkle_root_sha256
        string ed25519_sig
        string local_cu_cost
    }

    FIBC_FRAME {
        string fibc_sha256 PK
        string magic_version
        string n_str
        string bitlen
        string limbs
        string byte_size
    }

    MERKLE_TREE {
        string merkle_root_sha256 PK
        string chunk_bytes
        string leaf_count
        string domain_sep
    }

    CHECKPOINT_OOC {
        string manifest_sha256 PK
        string target_n
        string step_m
        string bit_index
        string state_a_sha256
        string state_b_sha256
    }

    COLAB_LEASE {
        string lease_endpoint PK
        string session_name
        string gpu_tier
        string cu_spent
        string state
    }

    CALIBRATION_PROFILE {
        string profile_version PK
        string cpu_heuristic_key
        string fft_threshold
        string parallel_threshold
        string updated_at
    }
```

| Domaine de données | Autorité de production | Format et taille typique | Emplacement et confinement | Rétention par défaut | Exigences et ADRs |
|---|---|---|---|---|---|
| **Trames binaires exactes `FIBC` v1 & `LUCC` v1** | `CPU/` (`fibcalc`) ou `GPU/` (`fibtitan`) | Binaire little-endian `24 + 8·L` o (`8,08 GiB` pour `F(100B)`, `~40,4 GiB` pour `F(500B)` ; flux bi-trame `pair`) | Opt-in seul (`exports/` via `os.OpenRoot`, `contracts/` RO) | **`0` o conservé par défaut (`D-08`)** | `REQ-02`, `REQ-06`, `ADR-003`, `ADR-006` |
| **Attestation `TitanCert v1.1 / v1.2`** | `CPU/`, `GPU/`, `Colab/` | JSON strict **`<= 4 096` o** (`fib`/`lucas`, mesuré `1 914–2 058` o sur `100B`/`500B`) et **`<= 6 144` o** (`pair`) | Répertoire `certs/` via `os.OpenRoot` (`Cockpit`) ou `-cert-out` | Persistant (preuve compacte) | `REQ-03`, `ADR-004` |
| **Historique `jobs.jsonl`** | `Cockpit/internal/store` | NDJSON UTF-8 LF (`job_kind == "compute"` seul) | Dossier `history/` sous `dataDir` via `os.OpenRoot` | Rotation `5 000` entrées ou `20 MiB` (`jobs.jsonl.1`) | `REQ-11`, `NFR-003` |
| **Registre des baux Colab `leases.json`** | `Colab/internal/colabcli` | JSON atomique `0600` (`.tmp` + `fsync` + `Rename`) | Sous `~/.config/fibcolab/` (surcharge `--lease-file`) | Purgé à la libération de session | `REQ-08`, `NFR-002`, `ADR-007` |
| **Checkpoints OOC `fibtitan-ckpt-v1`** | `GPU/` (`fibtitan-cpu`/`cuda`) | `checkpoint.json` (`<= 8 192` o) + `state_a.fibc` + `state_b.fibc` | `ext4` `/var/tmp/fibcockpit/checkpoints/` (`O_NOFOLLOW` + `os.OpenRoot`) | **Auto-purgé en fin de succès (`D-08`)** sauf `--keep-checkpoints` | `REQ-05`, `REQ-06`, `NFR-003`, `ADR-006` |
| **Spill transitoire `SlabFile` OOC** | `GPU/engines/` (`R3`) | Fichiers clairsemés `O_DIRECT` + `PUNCH_HOLE` (`80,82 GiB` pic à `500B`) | `ext4` `/var/tmp/fibcockpit/spill/` (jamais `/mnt/c`, FAT32 ou Drive) | **Purge inconditionnelle (`0` o résiduel)** | `REQ-06`, `NFR-006`, `ADR-006` |
| **Profil de calibration CPU v5** | `CPU/internal/calibration` | JSON v5 (`CurrentProfileVersion = 5`) | `.fibcalc_calibration.json` dans `$HOME` | Fraîcheur `168h` (`FIBCALC_PROFILE_MAX_AGE`) | `REQ-04` |

#### Contrats de données canoniques détaillés (`[VÉRIFIÉ]`)

1. **Trame binaire `FIBC` v1 (`ADR-003`)** ([CPU/internal/fibc/format.go](../CPU/internal/fibc/format.go), [GPU/internal/fibc/fibc.go](../GPU/internal/fibc/fibc.go)) :
   - Disposition exacte **`24 + 8·L` octets** en *little-endian* : `[0..3]` magic `"FIBC"`, `[4..7]` `version = uint32_le(1)`, `[8..15]` `n = uint64_le`, `[16..23]` `bitlen = uint64_le` (`<= MaxBitlen = 2^61`), `[24..]` `L` limbes `uint64_le` avec $L = 0$ si $\text{bitlen} = 0$ sinon $\lfloor(\text{bitlen}-1)/64\rfloor + 1$.
   - Invariants durs : `bitlen == 0 <=> n == 0`, limbe supérieur non nul et `bits.Len64(topLimb) == bitlen - 64*(L-1)`, rejet des octets résiduels en trame simple (`InspectSingleFrame`), lecture/écriture de flux concaténés multi-trames en RAM $O(1)$ (`128 KiB` lecture / `256 KiB` écriture déroulée `4×` sans `unsafe`).
   - Empreintes associées : `fibc_sha256` (accéléré `SHA-NI` à `4,34 Go/s` `[MESURÉ]` côté C++20/CUDA), `boundary_sha256` sur `"FIBTITAN-BOUNDARY-V1" || LE64(n, bitlen, limbs, len(low), low, len(top), top)` avec fenêtre `w = min(L, 8)`, et **arbre de Merkle RFC 6962** par blocs puissance de 2 dans `[1 MiB, 64 MiB]` (défaut **`16 MiB`**) sur pile `[64][32]byte` à promotion droite (immunisé contre CVE-2012-2459, domaines `"FIBTITAN-MERKLE-LEAF-V1"` et `"FIBTITAN-MERKLE-NODE-V1"`, preuves d'inclusion $O(\log C)$ via `--verify-merkle-chunk`).
   - *Note de parité client/backend (`J1` / `ISS-04c` clos)* : l'estimateur client instantané [bigint.ts](../Cockpit/web/src/lib/bigint.ts) emploie désormais **`FIBC_HEADER_BYTES = 24n`** et l'arithmétique `BigInt` Q128 exacte, bit-identique au contrat binaire autoritaire partout côté Go/C++/CUDA ([format.go](../CPU/internal/fibc/format.go), [index.go](../Cockpit/internal/domain/index.go), [probe.go](../Colab/internal/remoteprobe/probe.go)) et verrouillée par `scripts/verify_docs.go`.
   - *Extension `LUCC` v1 et bi-trame `pair` (`J6`, [`0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md))* : même disposition canonique `24 + 8·L` octets LE avec `magic = "LUCC"`, `1 <= bitlen <= 2^61` (jamais `0` car $L(N) \ge 1$, borne registre $\mathcal{R}_0$ à $N \le 92$), domaine disjoint `"FIBTITAN-LUCAS-BOUNDARY-V1"`, mode `pair` en flux séquentiel `FIBC` v1 + `LUCC` v1 inspectable en RAM $O(1)$ (`InspectMixedFrameStream`).
2. **Notation scientifique canonique `sci61` en $O(1)$ (`ADR-003`)** ([CPU/internal/fibc/sci61.go](../CPU/internal/fibc/sci61.go), [GPU/internal/fibc/sci61.go](../GPU/internal/fibc/sci61.go), [sha256_sci61.hpp](../GPU/engines/common/sha256_sci61.hpp), [scientific.go](../CPU/internal/bigfft/scientific.go)) : format `"0"` ou `<d>[.<P-1 chiffres>]e+<exp>` (`P` dans `[1, 34]`, défaut `7`), arrondi **IEEE 754 *half-to-even***, **zéro `float64`** et **zéro conversion base 10**, calculé par arithmétique d'intervalles (`bf768` sur 61 niveaux $10^{-2^j}$ couvrant `bitlen <= 2^61`) avec résolution exacte de point milieu et rejet *fail-closed* en cas d'ambiguïté.
3. **Attestation `TitanCert v1 / v1.1 / v1.2` (`ADR-004`)** ([CPU/internal/oracle](../CPU/internal/oracle), [GPU/internal/oracle](../GPU/internal/oracle)) :
   - Schéma JSON strict plafonné à **`MaxCertJSONBytes = 4 096` o** (lecture bornée `64 KiB`, `DisallowUnknownFields`, zéro jeton trailing) : **18 champs communs** (`cert_version`, `protocol_version = 4`, `engine`, `regime`, `n`, `bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `sci_precision`, `parent_cassini_ok`, `step_mod_ok`, `challenge_primes`, `residues`, `cert_sha256`), **4 champs v1.1** (`peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `local_cu_cost`) et **2 paires optionnelles tout-ou-rien** (Merkle `merkle_chunk_bytes` + `merkle_root_sha256` ; Ed25519 `ed25519_pubkey` + `ed25519_sig` sur `"FIBTITAN-SIG-V1" || pubkey || cert_sha256`).
   - Oracles de validation : `ExactBitlen` 128 bits, `FastDoublingMod2Pow64W` sur `low_limbs`, Binet 832 bits sur `top_limbs`, témoins `M1 = 2^63 - 25` et `M2 = 2^62 - 57` + Cassini mod `M1`, `16..32` défis 63 bits CSPRNG dans $[2^{62}, 2^{63})$ hors `42 ForbiddenPrimes` vérifiés par Miller-Rabin déterministe Sinclair-7.
   - **Statuts de preuve honnêtes (`SEC-CERT-01`)** : `"VERIFIED_END_TO_END"` uniquement si la trame `.fibc` (ou `.lucc` / flux bi-trame `pair`) complète a été vérifiée localement ; `"CERT_CONSISTENT_NOT_E2E_PROOF"` sur `.cert.json` seul ; côté `Colab/` ([report.go](../Colab/internal/report/report.go)), hiérarchie ordonnée `LOCAL_FIBC_VERIFIED_END_TO_END` (rang 3) > `REMOTE_DUAL_ENGINE_AGREEMENT` (rang 2) > `REMOTE_CERT_CONSISTENT` (rang 1) > `NONE` (rang 0).
   - *Extension `TitanCert v1.2` (`J6`, [`0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md))* : `cert_version = "titancert-v1.2"`, domaine `"FIBTITAN-CERT-V1.2"`, plafonds `4 096` o (`lucas`) / `6 144` o (`pair`), séparation stricte des clés JSON (`0` clé Fibonacci en `lucas`, `0` clé Lucas en `v1`/`v1.1`), clés `sequence`, `lucas_*`, `lucc_sha256` et `lucas_identity_ok` (identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$), `ExactBitlenLucas` Q128 et Binet `832` bits sans $\sqrt{5}$, signature Ed25519 opt-in (`FIBTITAN-SIG-V1`) supportée sur `v1.1` et `v1.2`.
4. **Checkpoints OOC `fibtitan-ckpt-v1`** ([checkpoint.go](../GPU/internal/cli/checkpoint.go), [checkpoint.hpp](../GPU/engines/common/checkpoint.hpp)) : manifeste `checkpoint.json` (`<= 8 192` o, `15` champs, `state_repr = "pair_F_Fp1"`, témoins `M1`/`M2` + Cassini, domaine `"FIBTITAN-CKPT-V1"`, signature Ed25519 optionnelle sur domaine distinct `"FIBTITAN-CKPT-SIG-V1"`) + `state_a.fibc` ($F(m)$) + `state_b.fibc` ($F(m+1)$), validés en $O(1)$ RAM avant tout `--resume`.

#### 4.3.2 Cycle de vie des données, règles de qualité, OOC et politique D-08

- **Politique `D-08` — Zéro empreinte disque persistante par défaut (`ADR-006`, `REQ-06`, `OBJ-04`)** :
  - En exécution nominale (`fibcalc`, `fibtitan`, `fibcolab`, `FibCockpit`), aucun fichier `.fibc`/`.lucc` n'est conservé : le calcul s'effectue en mode `--format sci` avec attestation `TitanCert v1.1/v1.2` (`<= 4 KiB` / `<= 6 KiB` `pair`), et l'export `.fibc`/`.lucc` requiert un drapeau ou une case à cocher explicite (`-o`, `export_fibc: true`, `--pull-fibc <= --max-pull-bytes`).
  - Sur `R3` OOC, les fichiers `SlabFile` libèrent activement leurs blocs libérés pendant le calcul par `FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE` (tranches `4–16 MiB`), puis sont supprimés inconditionnellement sur succès, erreur, timeout et signal (`SlabDiskTracker::emergency_cleanup_signal_safe()` avant `_exit(128 + sig)`, `spillRoot.RemoveAll`, `wsl_supervisor.py --cleanup-dir`). Les checkpoints OOC sont également auto-purgés en fin de succès sauf `--keep-checkpoints` et gérés manuellement via `GET`/`DELETE /api/v1/checkpoints` confinés (`os.OpenRoot` + `wsl_supervisor.py`).
  - **Gardes système de fichiers (`[VÉRIFIÉ]`)** : rejet *fail-closed* de `FAT32`, `vfat`, `msdos`, `fuse`, `fuseblk`, `fuse.drivefs`, `G:\`, `/mnt/g` et `/content/drive` ; sous WSL2 sur `ext4`, double contrôle d'espace libre `min(statfs(spillDir), statfs("/mnt/c"))` avec marge incompressible `DiskSafetyMarginBytes = 35 GiB` ([probe.go](../GPU/internal/sysinfo/probe.go)) et recommandation d'activation `SparseFile` VHDX (`RSK-01`).
- **Règles de qualité et d'intégrité des données** :
  - **Zéro perte de précision `uint64`** (`THR-06`, `ADR-009`) : tous les entiers 64 bits (indices, tailles, latences, limbes, défis, résidus) transitent en chaînes JSON décimales (`json:",string"`, `domain.Uint64Slice`) et sont manipulés exclusivement en `BigInt` dans le navigateur ([bigint.ts](../Cockpit/web/src/lib/bigint.ts)).
  - **Confinement d'accès fichier (`SEC-CKP-04`)** : toutes les lectures/écritures de `Cockpit` passent par `*os.Root` (`os.OpenRoot`) avec identifiants restreints à `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$` et rejet des liens symboliques (`O_NOFOLLOW`/`os.Lstat`).
  - **Vérité terrain et régression** : `26` vecteurs dorés CPU ([fibonacci_golden.json](../CPU/internal/fibonacci/testdata/fibonacci_golden.json), $N \le 200\,000$), `12` vecteurs binaires dorés GPU (`6` `GPU/contracts/fib_*.fibc` `0..94` + `6` `GPU/contracts/lucas_*.lucc` `0, 1, 2, 10, 92, 93` — soit **`38` vecteurs dorés**) vérifiés en SHA-256 par `invariants_test.go`, et suite croisée [scripts/test-interop.sh](../scripts/test-interop.sh) / [scripts/test-interop.ps1](../scripts/test-interop.ps1) (`TST-03`, `9` étapes dont `LUCC` v1, `pair`, `TitanCert v1.2` et `3` témoins négatifs `PROTO-04`).

---

### 4.4 Architecture d'intégration

#### 4.4.1 Cartographie des flux amont, aval et boîte noire

Tous les échanges inter-modules reposent sur des interfaces explicites, bornées et versionnées sans aucun couplage de code source (`ADR-001`).

#### Cartographie des flux d'intégration boîte noire et protocoles (`D10`)

```mermaid
flowchart LR
    NAV["Navigateur local - SPA FibCockpit"]
    CKP["CMP-02/03/04 - cockpit.exe sur 127.0.0.1:8787"]
    CPU["CMP-06 - fibcalc CPU Win ou WSL2 gmp"]
    GPU["CMP-07 - fibtitan GPU Go Win R0-R1 ou WSL2"]
    NAT["CMP-08 - Workers fibtitan-cpu et fibtitan-cuda"]
    CLB["CMP-05 - fibcolab Orchestrateur Go (Colab & SSH)"]
    VM["VM distante opt-in (Colab ADC ou SSH NVMe) - remote_agent.py"]
    CI["CMP-10 - CI GitHub Actions (13 jobs), release.yml SLSA et test-interop"]

    NAV -->|"INT-01 REST JSON /api/v1 (22 routes)"| CKP
    CKP -->|"INT-02 fetch SSE /api/v1/events"| NAV
    CKP -->|"INT-03 Ticket 30s artefacts"| NAV
    CKP -->|"INT-04 CLI fibcalc sans shell"| CPU
    CKP -->|"INT-05 CLI fibtitan --json et wsl_supervisor"| GPU
    GPU <-->|"INT-06 IPC JSONL v4 Commit-Then-Challenge"| NAT
    CKP -->|"INT-07 CLI fibcolab --json et CTRL_BREAK"| CLB
    CLB <-->|"INT-08 colab CLI ADC ou OpenSSH durci"| VM
    CI -.->|"INT-09 Contrats FIBC/LUCC v1, TitanCert v1.1/v1.2, tools.env"| CPU
    CI -.->|"INT-09 Interop croisée 9/9 et WASM 0 CU"| GPU
    CI -.->|"INT-09 Portes 0 CU / 0 USD"| CLB
    CI -.->|"INT-09 E2E Playwright 10/10 0 CU / 0 USD"| CKP
```

| ID | Source | Cible | Protocole et format | Mode et cadence | Authentification et sécurité | Gestion d'erreurs et SLA | Exigences et ADRs |
|---|---|---|---|---|---|---|---|
| `INT-01` | Navigateur (`CMP-01`) | `cockpit.exe` (`CMP-02`) | HTTP/1.1 loopback `127.0.0.1:8787`, REST JSON `/api/v1/*` (`22` routes dont `GET`/`DELETE /api/v1/checkpoints`, `uint64 -> string`, corps `<= 1 MiB`, `DisallowUnknownFields`) | Synchrone requête/réponse (`POST /api/v1/jobs` → `202 Accepted`, `DELETE /api/v1/checkpoints/{id}` → `204 No Content`) | Allowlist `Host`, `X-Cockpit-Token` 256b temps constant (sauf `GET /api/v1/health` et `?ticket=`), `CrossOriginProtection`, `Sec-Fetch-Site`, `Origin` (`0` cookie) | Latence locale `< 50 ms`, rejet `400`/`401`/`403`/`429` (`ERR_QUEUE_FULL`) | `REQ-09`, `REQ-10`, `NFR-004`, `NFR-007`, `ADR-008`, `ADR-009` |
| `INT-02` | `cockpit.exe` (`CMP-02`) | Navigateur (`CMP-01`) | HTTP streaming `text/event-stream` consommé via `fetch()` (`GET /api/v1/events`, `5` types d'événements, `0` `EventSource`, throttling `target.progress >= 200 ms`) | Asynchrone push temps réel (`<= 5 Hz` par `(job_id, target_id)` + émission terminale garantie), heartbeat `: ping` `15s`, reprise `Last-Event-ID` | `X-Cockpit-Token`, `credentials: 'same-origin'`, `SetWriteDeadline(0)` via `Unwrap()` | Replay `256` trames, canal `64` (drop non-bloquant), `SSEHub.Close() < 50 ms`, backoff `500 ms`→`15 s` | `REQ-10`, `NFR-004`, `NFR-007`, `ADR-009` |
| `INT-03` | `cockpit.exe` (`CMP-02`, `CMP-03`) | Navigateur (`CMP-01`) | Téléchargement confiné en 2 temps : `POST /api/v1/artifacts/{scope}/{id}/ticket` puis `GET ...?ticket=...` | Synchrone à la demande (`certs`, `exports`, `contracts` RO) | Ticket CSPRNG `32` o à usage unique TTL `30s` (consommation atomique, `os.OpenRoot`, `0` secret de session en URL) | Rejeu ou expiration → `401` ; chemin invalide → `400`/`404` | `REQ-11`, `NFR-007`, `ADR-010` |
| `INT-04` | `Cockpit` (`CMP-04`) | `CPU/` `fibcalc` (`CMP-06`) | Invocation CLI directe sans shell (`exec.CommandContext`), `-machine`, `-sequence fib\|lucas\|pair`, `-progress-stderr` (`N >= 1M`), `-cert-out`, `-verify`, `-compare-cert` (Win natif ou WSL2 `fibcalc-gmp`) | Asynchrone piloté par `scheduler`, lignes bornées `4 KiB` / logs `256 KiB` | `SEC-EXEC-01` zéro shell, `Job Object` Win ou `wsl_supervisor.py`, liste blanche drapeaux | Normalisation codes CPU `{0,1,2,3,4,130}` → `ARC-07` ; surcharge explicite `-timeout` (`5m` par défaut `fibcalc`) | `REQ-04`, `REQ-12`, `ADR-001`, `ADR-010` |
| `INT-05` | `Cockpit` (`CMP-04`) | `GPU/` `fibtitan` (`CMP-07`) | Invocation CLI directe `--json` (`--sequence fib\|lucas\|pair`, `campaign`, Win natif `R0`/`R1` ou WSL2 via `wsl_supervisor.py`), flux progression `stderr` `[worker] phase=...` | Asynchrone piloté par `scheduler`, sorties JSON `<= 4 MiB` | `SEC-EXEC-01` zéro shell, traduction pure `WindowsToWSLPath`, confinement spill `ext4` `/var/tmp/fibcockpit/` | Codes `ARC-07` `{0,2,3,4,5}`, `POST /api/v1/plan` tolérant (`HTTP 200` `ok: false`), purge `D-08` garantie | `REQ-05`, `REQ-07`, `REQ-12`, `ADR-001`, `ADR-006`, `ADR-010` |
| `INT-06` | `GPU/` `fibtitan` (`CMP-07`) | `fibtitan-cpu` / `fibtitan-cuda` (`CMP-08`) | IPC NDJSON bidirectionnel **`JSONL v4`** sur `stdin`/`stdout` (`--stdio-v4`, ligne `<= 4 096` o, `stderr <= 64 KiB`, `INIT.sequence`, champs `lucas_*`, `io_backend_mode` et télémétrie `SlabDiskTracker` dans `DONE`) | Synchrone par étapes avec `PROGRESS` asynchrone + Commit-Then-Challenge | Liste blanche stricte des 2 binaires workers (`SEC-EXEC-01`), défis CSPRNG post-engagement, vérification `.fibc`/`.lucc` `.tmp` avant `os.Rename` | Divergence crypto → exit `3` ; erreur worker/disque → exit `4` ; timeout/signal → exit `5` + nettoyage signal-safe | `REQ-03`, `REQ-05`, `ADR-004`, `ADR-005` |
| `INT-07` | `Cockpit` (`CMP-04`) | `Colab/` `fibcolab` (`CMP-05`) | Invocation CLI `--json` (`uint64 -> string`, `--provider colab\|ssh`, `--sequence`, `--progress-stderr`), pré-allocation nom `-s fc-ckp-...`, double barrière `--yes-spend-cu` / `--yes-spend-usd` | Asynchrone (`colabSem` exclusif) ; `auth-check` et `plan` à `0 CU / 0 USD` | `SEC-EXEC-01`, `confirm_spend_cu: true` (`max_cu`/`burn_rate`) ou `confirm_spend: true` (`max_usd <= 100.0`/`timeout_sec <= 43200`) vérifiés backend, `CREATE_NEW_PROCESS_GROUP` + `CTRL_BREAK_EVENT` | Grâce `35s` + filet `fibcolab stop -s` / `stop --orphans`, codes `ARC-07` `{0,2,3,4,5}` | `REQ-08`, `NFR-002`, `NFR-009`, `ADR-007`, `ADR-010` |
| `INT-08` | `Colab/` `fibcolab` (`CMP-05`) | VM Google Colab ou VM SSH NVMe (externe opt-in) | `google-colab-cli >= 0.8.1` (`--auth=adc`, `--gpu best`, canal `ssh` / repli `exec` + `remote_agent.py` `FIBCOLAB_AGENT_BEGIN_7F3A`/`END_7F3A`) **ou** OpenSSH durci (`--provider ssh` : `-F none`, `-T`, `-p`, `-i`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`, `--`) | Colab borné `<= 50m` (`MaxSyncTimeout`) ; SSH borné `<= 12h`/palier et `<= 24h`/campagne ; `0 CU / 0 USD` pour `whoami`/`usage`/`sessions`/`--dry-run` | ADC 4 scopes ou clé SSH + `known_hosts` (`SEC-P5-02`), `Ed25519` graine `32` o en `0600` (`O_NOFOLLOW`) dans `/dev/shm` + shred, `io.LimitReader` `--max-pull-bytes 64 MiB` | Retry `--force` sur `HTTP 429`, `--fallback-tier` descendant sur `HTTP 503`, `SessionLease` 3 retries `1s`/`3s`/`7s` ; sous SSH : purge `D-08` + notice résiliation manuelle fournisseur | `REQ-08`, `NFR-007`, `NFR-009`, `ADR-004`, `ADR-007` |
| `INT-09` | Harnais racine et CI (`CMP-10`) | 4 modules (`CMP-01`..`CMP-09`) | Contrats fichiers transversaux (`FIBC` v1, `LUCC` v1, `TitanCert v1.1/v1.2`, `tools.env` 4 voies, [scripts/test-interop.sh](../scripts/test-interop.sh), [scripts/test-interop.ps1](../scripts/test-interop.ps1), `scripts/test-wasm-verifier.{sh,ps1}`, CI 13 jobs + [release.yml](../.github/workflows/release.yml)) | Événementiel (`push`/`PR` `main`, tags SemVer `vX.Y.Z`, cron fuzz lundi 04:17 UTC) | `permissions: contents: read` (escalade SLSA/release confinée), actions `release.yml` épinglées SHA 40 hex, outils épinglés `@version`, `0 CU / 0 USD` imposé par AST | Échec bloquant sur toute divergence `FIBC`/`LUCC`/`sci`/`TitanCert`, désync `tools.env`, non-reproductibilité `fibcalc` ou couverture `<= 90 %` | `REQ-02`, `REQ-03`, `REQ-12`, `NFR-005`, `NFR-008`, `ADR-001`, `ADR-003`, `D-PGM-15`, `D-PGM-16` |

#### 4.4.2 Contrats CLI, IPC JSONL v4, API REST/SSE et transport Colab

- **Normalisation des codes de sortie (`[VÉRIFIÉ]`, [errors.go](../CPU/internal/apperrors/errors.go), [parse.go](../GPU/internal/cli/parse.go), [exitnorm.go](../Cockpit/internal/adapters/exitnorm.go), [exitnorm.go](../Colab/internal/orchestrator/exitnorm.go))** :
  Les modules `GPU/`, `Colab/` et `Cockpit/` appliquent le contrat canonique **`ARC-07` (`D-07`)**, tandis que `CPU/` conserve son schéma historique normalisé par les adaptateurs :

| Signification opérationnelle | Code `CPU/ fibcalc` | Code canonique `ARC-07` (`GPU/`, `Colab/`, `Cockpit/`) | Exemples déclencheurs vérifiés |
|---|---:|---:|---|
| Succès | `0` (`ExitSuccess`) | `0` (`ExitOK`) | Calcul vérifié, `CERT_COMPARE: MATCH`, `doctor`/`plan` valide |
| Erreur d'usage, configuration ou consentement | `4` (`ExitErrorConfig`) | `2` (`ExitUsage`) | Drapeau inconnu, argument positionnel `fibcalc`, absence `--yes-spend-cu`, `--max-cu` dépassé, adresse hors loopback |
| Échec de vérification ou divergence cryptographique | `3` (`ExitErrorMismatch`) | `3` (`ExitVerifyFail`) | Échec `-verify`/`-compare-cert`, corruption `FIBC`, Merkle/Ed25519 invalide, violation IPC JSONL v4 |
| Erreur d'exécution, matériel ou E/S | `1` (`ExitErrorGeneric`) | `4` (`ExitRuntimeIO`) | Budget RAM/VRAM/disque insuffisant, `N >= 2T` Colab standard, FS interdit (`FAT32`/Drive), crash worker |
| Timeout ou annulation par signal | `2` (`ExitErrorTimeout`) / `130` (`ExitErrorCanceled`) | `5` (`ExitTimeout`) | Dépassement `--timeout` (`120m` `fibtitan`, `<= 50m` `fibcolab`, `5m` défaut `fibcalc`), `SIGINT`/`SIGTERM`/`CTRL_BREAK_EVENT` |

- **Contrats API REST et streaming `fetch()` SSE (`INT-01`, `INT-02`, `INT-03`)** :
  - Les **22 routes** de [server.go](../Cockpit/internal/api/server.go) se répartissent en : Système et planification (`GET /api/v1/health`, `GET /api/v1/discovery`, `POST /api/v1/build/{target}` pour `9` cibles liste blanche, `GET /api/v1/doctor`, `POST /api/v1/plan`), Jobs (`GET`/`POST /api/v1/jobs`, `GET /api/v1/jobs/{id}`, `POST /api/v1/jobs/{id}/cancel`), Colab/SSH (`GET /api/v1/colab/status`, `POST /api/v1/colab/sessions/up`, `POST /api/v1/colab/sessions/url`, `POST /api/v1/colab/stop`), Checkpoints OOC (`GET /api/v1/checkpoints`, `DELETE /api/v1/checkpoints/{id}`), Vérification/artefacts/historique/SSE (`POST /api/v1/verify` incluant `merkle_proof`, `POST /api/v1/compare-certs`, `GET /api/v1/artifacts`, `POST /api/v1/artifacts/{scope}/{id}/ticket`, `GET /api/v1/artifacts/{scope}/{id}`, `GET /api/v1/history`, `GET /api/v1/events`).
  - `POST /api/v1/plan` retourne systématiquement `HTTP 200` avec `GPUPlanDTO{ok: false}` même si `fibtitan plan` sort en code `4` avec `stdout` vide, afin que l'UI affiche le motif structuré.
  - Les 5 événements SSE (`snapshot`, `job.updated`, `target.progress`, `target.log`, `colab.status`) sont lus via `ReadableStream` + `TextDecoderStream` ([sse.ts](../Cockpit/web/src/api/sse.ts)), avec interdiction formelle d'`EventSource` vérifiée au lint et par proxy E2E (`TST-09`).
- **Protocole IPC `JSONL v4` (`INT-06`)** ([protocol.go](../GPU/internal/protocol/protocol.go), [jsonl_v4.hpp](../GPU/engines/common/jsonl_v4.hpp)) : si le message `INIT` avec le Milestone DAG dépasse `MaxLineBytes = 4 096` octets, l'hôte omet `INIT.dag` et le worker reconstruit localement le même DAG déterministe à partir de `targets`. En mode `bin`, l'hôte revalide `.fibc.tmp` en $O(1)$ RAM contre tous les engagements `COMMIT_ITEM` avant `os.Rename` atomique ; en cas d'échec, le fichier temporaire est détruit.
- **Synchronisation cross-module et transport Colab (`INT-07`, `INT-08`)** : `Cockpit` et `Colab` synchronisent systématiquement `--merkle-chunk 16M`, `--challenge-primes` (`16` en Studio, `32` en `cross-verify`) et `-p 34` entre `fibcalc` et `fibtitan` pour garantir l'égalité bit à bit `CERT_COMPARE: MATCH`. La traduction de chemins Windows ↔ WSL2 repose sur [wslpath.go](../Cockpit/internal/domain/wslpath.go) (`0` appel externe à `wslpath`, rejet des chemins relatifs, UNC et octets NUL).

---

### 4.5 Architecture d'infrastructure et vue de déploiement

#### 4.5.1 Topologie de production locale et débordement Colab

L'architecture d'infrastructure suit un modèle **station souveraine locale (`0 CU`)** articulée autour d'un poste Windows 11 + VM WSL2 Ubuntu 24.04 avec accès GPU WDDM, complété en option par une **VM Google Colab éphémère** joignable uniquement en flux sortant authentifié ADC (`ASM-01`..`ASM-04`, `CON-07`).

#### Topologie de déploiement hybride local Windows 11 / WSL2 et débordement Google Colab (`D11`)

```mermaid
flowchart TB
    subgraph HOST["Nœud 1 - Poste Windows 11 local - Loopback 127.0.0.1"]
        BRW["Navigateur local - SPA FibCockpit"]
        CKPEXE["cockpit.exe Go 1.26.1 -tags embed_web sur 127.0.0.1:8787"]
        WINBIN["Binaires natifs Win : fibcalc.exe, fibtitan.exe R0/R1, fibcolab.exe"]
        DISKWIN["Stockage NTFS C: os.Root - certs, exports, jobs.jsonl - Profil A 412 GiB ou Profil B >= 1 To"]
    end

    subgraph WSL["Nœud 2 - VM WSL2 Ubuntu 24.04 - 51 GiB RAM, 0 swap"]
        SUP["wsl_supervisor.py et google-colab-cli v0.8.1 ADC"]
        WSLBIN["Binaires Linux : fibtitan, fibtitan-cpu C++20, fibtitan-cuda CUDA, fibcalc-gmp"]
        EXT4["Disque virtuel VHDX SparseFile ext4 /var/tmp/fibcockpit/ - io_uring et PUNCH_HOLE"]
        GPUHW["GPU local WDDM : NVIDIA RTX 5080 Laptop 16 Go GDDR7 sm_120 - Plafond 12,5 GiB VRAM"]
    end

    subgraph COLAB["Nœud 3 - VM distante opt-in Ubuntu 24.04 (Google Colab ADC ou SSH NVMe Profil B) - 0 CU / 0 USD par défaut"]
        AGENT["remote_agent.py (523 L) et cache /content/fibcolab ou /var/tmp/fibcolab"]
        CLBBIN["Binaires cross-compilés linux/amd64 ou linux/arm64 : fibcalc, fibtitan et CUDA -arch=native"]
        CLBGPU["Accélérateurs opt-in : Colab T4/L4/A100/H100/G4/CPU ou VM GPU NVMe >= 1 To"]
        SHM["Mémoire /dev/shm 0600 graine Ed25519 et spill purgé D-08 - 0 Google Drive"]
    end

    BRW -->|"HTTP/SSE 127.0.0.1"| CKPEXE
    CKPEXE --> WINBIN
    CKPEXE --> DISKWIN
    CKPEXE -->|"wsl.exe -e sans shell"| SUP
    SUP --> WSLBIN
    WSLBIN --> EXT4
    WSLBIN --> GPUHW
    WINBIN -.->|"Egress TLS/SSH ADC opt-in uniquement"| AGENT
    SUP -.->|"Egress TLS/SSH ADC opt-in uniquement"| AGENT
    AGENT --> CLBBIN
    CLBBIN --> CLBGPU
    CLBBIN --> SHM
```

| Couche d'infrastructure | Technologie et station de référence `[VÉRIFIÉ]` / `[MESURÉ]` | Topologie et résilience | Dimensionnement, plafonds et profils | Immuabilité et portabilité | ADRs liées |
|---|---|---|---|---|---|
| **Calcul local (*Compute*)** | Intel Core Ultra 9 275HX (`24C/24T`, 8P+16E), `63,38 GiB` DDR5 (`50,98–52 GiB` WSL2, `0` swap), NVIDIA RTX 5080 Laptop (`16 303 MiB` GDDR7, `sm_120`, `nvcc 13.0.88`) | Mono-station locale `100 %` hors-ligne ; sérialisation `gpuLocalSem` et `heavyLocalSem` | Plafond VRAM WDDM **`12,0–12,5 GiB`** (`B_leaf_GPU = 1,50 GiB`) ; `F(100B)` GPU `21,80 GiB` RAM ; `F(500B)` OOC `46,04 GiB` RAM | Binaires reproductibles par [Makefile](../Makefile), [scripts/check.sh](../scripts/check.sh) et [scripts/check.ps1](../scripts/check.ps1), zéro dépendance runtime C++/Go | `ADR-002`, `ADR-005`, `ADR-008` |
| **Calcul cloud éphémère (opt-in)** | VM Google Colab Ubuntu 24.04 (`T4`, `L4`, `A100-40/80`, `H100-80`, `G4-96`, `CPU`) ou VM GPU NVMe distante via OpenSSH (`--provider ssh`, `x86_64`/`aarch64`) | Allocation à la demande `0 CU / 0 USD` par défaut, `--gpu best` et repli descendant `--fallback-tier` sur `HTTP 503` | Colab : fenêtre dure **`<= 50m`** (`ProxyWindow = 60m`), rejet `N >= 2T`, repli `DirectPreadPoolEngine O_DIRECT` sous `seccomp` (`J2`) ; SSH : **`<= 12h`**/palier, **`<= 24h`**/campagne, Profil B NVMe | VM jetable ou résiliation manuelle fournisseur SSH, cache `<work_dir>/cache/<sha16>/`, purge `D-08` + `SessionLease`/`leases.json` | `ADR-007` |
| **Réseau** | Loopback strict `127.0.0.1:8787`, pont processus `wsl.exe -e`, egress HTTPS/SSH Google Cloud ADC ou OpenSSH durci (`--provider ssh`) | **`0` port ouvert sur LAN/Internet**, `0` socket TCP exposé sur WSL2 | Latence locale `< 50 ms` ; mur WAN Colab `~4,2 Mo/s` (`--max-pull-bytes 64 MiB`) | Zéro IP distante ou CDN codé en dur ; CSP `'self'` | `ADR-008`, `ADR-009`, `ADR-010` |
| **Stockage** | NTFS local (`os.OpenRoot`) + `ext4` natif WSL2 `/var/tmp/fibcockpit/` sur VHDX `SparseFile` (`O_DIRECT` + `io_uring`) | **Profil A (`C:` `~412 GiB` utiles)** jusqu'à `F(2,42T)` `[PROJETÉ]` ; **Profil B (`>= 515 GiB` libres / NVMe `>= 1 To`)** jusqu'à `F(4,39T)` `[PROJETÉ]` | Marge de sécurité `35 GiB`, garde `min(statfs(spillDir), statfs("/mnt/c"))`, **`0` o résiduel `D-08`** ; rejet `FAT32`/`vfat`/Google Drive | Formats ouverts `FIBC` v1, JSONL, JSON ; restitution VHDX `>= 90 %` ciblée (`ASM-05`) | `ADR-003`, `ADR-006` |
| **Observabilité et diagnostic** | `fibtitan doctor`, `fibcolab auth-check`, flux `fetch()` SSE, journal `jobs.jsonl`, `leases.json`, compteurs SMART TBW | Localement autonome (`0` agent cloud externe) | Logs bornés `256 KiB` / ligne `4 KiB`, `stderr` worker `64 KiB`, rotation `jobs.jsonl` `5 000` entrées / `20 MiB` | `Operations as code` via scripts `check` et tests `invariants_test.go` | `ADR-009`, `ADR-010` |

#### 4.5.2 Matrice multi-environnements

| Environnement | Isolation et support d'exécution | Parité avec la production locale | Dimensionnement et budget | Données et secrets autorisés | Référence |
|---|---|---|---|---|---|
| **Développement local (Windows natif)** | Poste développeur, `cockpit` sans tag (`embed_dev.go`), Vite dev/Vitest/Playwright (`Node >= 22` [`v26.15.1` local], `pnpm 11.10.0`) | Partielle (`fibcalc`, `fibtitan` `R0`/`R1` `inproc`, `fibcolab`, frontend complet, WASM verifier) | Ressources poste local, **`0 CU / 0 USD`** | Vecteurs dorés, indices synthétiques, stub `fibcolab` `0 CU` | [Cockpit/Makefile](../Cockpit/Makefile) |
| **Production locale hybride (Windows 11 + WSL2)** | `cockpit.exe -tags embed_web` sur `127.0.0.1:8787` + WSL2 Ubuntu 24.04 (`ext4` `/var/tmp/fibcockpit/`, RTX 5080 WDDM) | **Référence complète** (`CPU`, `GPU` `R0..R3` C++20/CUDA, `gmp`, `Cockpit`, `Colab` `0 CU / 0 USD` défaut) | `24T`, `51–64 GiB` RAM, `12,5 GiB` VRAM, Profil A `412 GiB` / Profil B `>= 1 To`, **`0 CU / 0 USD`** | Calculs réels, certificats `TitanCert v1.1/v1.2`, `jobs.jsonl`, `leases.json` | Diagramme `D11` ci-dessus |
| **Accélérateur cloud éphémère (Colab & SSH opt-in)** | VM Ubuntu 24.04 Google Colab (ADC, détruite en `defer lease.Release()`) ou VM GPU NVMe distante via `--provider ssh` (`x86_64`/`aarch64`, résiliation manuelle fournisseur) | Haute pour `fibcalc`, `fibtitan-cpu`/`cuda` (`-arch=native`, `punch_hole_ok=true`, repli `DirectPreadPoolEngine O_DIRECT` sous `seccomp`) | Colab : `T4`..`G4-96`, `--max-cu <= 50.0`, `<= 50m` ; SSH : `--max-usd <= 100.0`, `<= 12h`/`<= 24h`, Profil B NVMe | Binaires compilés, graine Ed25519 éphémère `/dev/shm` `0600` purgée, **`0` PII**, **`0` Drive** | [Colab/README.md](../Colab/README.md) |
| **Intégration continue et Releases (GitHub Actions)** | Runners éphémères `ubuntu-latest`, `ubuntu-24.04-arm` et `windows-latest` (`13` jobs CI `permissions: contents: read` + `release.yml` sur tags SemVer stables) | Complète hors GPU physique CUDA device (inclut C++20 `x86_64`/`aarch64` ASan/TSan/gcov, ARM64 Go `-race`, CUDA host, Playwright Cockpit & WASM verifier, `test-interop`, double build reproductible `fibcalc`, SBOM CycloneDX 1.5, SLSA v1 Build L2, fuzzing hebdo) | Runners publics GitHub, **`0 CU / 0 USD` garanti par AST** | Vecteurs dorés et cas déterministes ; aucun secret cloud ni ADC | [.github/workflows/ci.yml](../.github/workflows/ci.yml), [.github/workflows/release.yml](../.github/workflows/release.yml) |
| **Conteneur autonome `CPU/` (Docker distroless multi-arch)** | Multi-étages reproductible `FROM --platform=$BUILDPLATFORM golang:1.26-bookworm` → `gcr.io/distroless/base-debian12` épinglés par digest SHA-256 (`0` `apt-get`, `SOURCE_DATE_EPOCH`, `linux/amd64,linux/arm64`, `USER nonroot:nonroot`, garde `STR-02`) | Complète pour `fibcalc` pur Go (`CGO_ENABLED=0`, `-pgo=auto -trimpath -buildvcs=false`, sans `gmp`) | Limitable via `-memory-limit` et cgroups conteneur, **`0 CU`** | Entrées CLI/fichiers montés explicitement (`LICENSE` + `NOTICE` embarqués) | [CPU/Dockerfile](../CPU/Dockerfile) |

#### 4.5.3 Modèle de déploiement hybride local et Google Colab éphémère

- **Modèle retenu — Local-first souverain + Burst cloud éphémère opt-in** : l'ensemble des calculs quotidiens (`F(0)..F(500B)+`), la vérification cryptographique et le cockpit Web s'exécutent localement sans aucune dépendance cloud ni *vendor lock-in* (`ADR-007`, `ADR-008`). Google Colab intervient uniquement en débordement ponctuel (validation croisée indépendante multi-architectures GPU ou capacité VRAM supérieure `L4`/`A100`/`H100`/`G4`) via `google-colab-cli` et `remote_agent.py` sans aucune infrastructure cloud permanente à administrer.
- **Empaquetage et portabilité** : `cockpit.exe` embarque la SPA compilée (`//go:embed all:dist` sous `-tags embed_web`), supprimant tout besoin de Node.js ou `pnpm` en exploitation ; `Colab/internal/bundle` cross-compile `fibcalc` et `fibtitan` en `GOOS=linux GOARCH={amd64,arm64} CGO_ENABLED=0` et produit une archive `engines.tar.gz` déterministe (`ModTime = 0`, `OS = 255`) compilée sur place en `-arch=native`.
- **Contrôle des 12 exigences réseau adaptées au modèle loopback + egress seul (`[VÉRIFIÉ]`, `NFR-007`)** :
  - [x] **1. Flux entrants bloqués** : écoute stricte `127.0.0.1` / `localhost` / `::1` validée avant `Listen` (`SEC-CKP-01`), zéro exposition LAN/WAN.
  - [x] **2. Routage interne sans socket réseau inutile** : pont Windows ↔ WSL2 par pipes `stdin`/`stdout`/`stderr` de `wsl.exe -e`, sans démon réseau WSL2.
  - [x] **3. Pare-feu et isolation Internet** : aucune dépendance CDN, police distante ou télémétrie (`0` requête hors `127.0.0.1` prouvée en Playwright E2E `TST-09` sur Cockpit `10/10` et WASM `5/5`).
  - [x] **4. Isolation inter-applicative** : validation stricte de l'en-tête `Host` (port exact) + `CrossOriginProtection` + `Sec-Fetch-Site` + `Origin`.
  - [x] **5. Chiffrement en transit externe** : tout flux sortant vers Colab ou VM SSH transite exclusivement par HTTPS/TLS ADC (`google-colab-cli`) ou OpenSSH durci (`StrictHostKeyChecking=yes`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`).
  - [x] **6. Authentification de flux local** : jeton CSPRNG 256 bits en `X-Cockpit-Token` sur REST et `fetch()` SSE (sauf `GET /api/v1/health` et téléchargement `?ticket=`), tickets `30s` à usage unique sur téléchargements.
  - [x] **7. Contrôle d'exfiltration navigateur** : CSP stricte `default-src 'self'; connect-src 'self'; frame-ancestors 'none'`, `Referrer-Policy: no-referrer`, `CORP`/`COOP` `same-origin`.
  - [x] **8. Gouvernance et journalisation des flux** : historique des appels `compute` dans `jobs.jsonl`, traçabilité des baux distants dans `leases.json`, journalisation structurée `log/slog`.
  - [x] **9. Séparation des niveaux de risque** : frontière stricte entre zone locale fiable (`0 CU / 0 USD`), pont WSL2 supervisé et VM distante non pleinement fiable (vérification cryptographique locale obligatoire).
  - [x] **10. Protection contre déni de service local** : file `MaxQueued = 32` (`HTTP 429`), `MaxRequestBodyBytes = 1 MiB`, `MaxLineBytes = 4 KiB`, `MaxRetainedLogBytes = 256 KiB`, `MaxJSONOutputBytes = 4 MiB`.
  - [x] **11. Séparation production / hors production (CI)** : CI GitHub Actions 100 % isolée sans accès Colab/SSH (`0 CU / 0 USD`), `permissions: contents: read`, zéro accès réseau externe requis par Playwright.
  - [x] **12. Frontière budgétaire réseau/egress** : `--max-pull-bytes 64 MiB` (`io.LimitReader`) empêchant tout transfert WAN massif involontaire depuis Colab.

---

### 4.6 Architecture de sécurité

#### 4.6.1 Modèle de responsabilité partagée et conformité

| Couche de responsabilité | Fournisseur OS / Cloud (Microsoft Windows / WSL2, Google Cloud Colab, GitHub) | Mainteneur et plateforme `Fib` (`agbruneau`) | Preuves et contrôles vérifiables |
|---|---|---|---|
| **Matériel local, noyau Windows 11, hyperviseur WSL2, pilotes NVIDIA WDDM** | Correctifs OS, isolation VM WSL2, pilote GPU | Vérification versions, configuration VHDX `SparseFile`, suivi SMART TBW | `fibtitan doctor`, diagnostic Windows/WSL2 |
| **Infrastructure VM Google Colab et authentification ADC (opt-in)** | Isolation hyperviseur/conteneur Colab (`seccomp`), transport TLS/SSH, IAM Google Cloud | Consentement `--yes-spend-cu`, vérification 4 scopes ADC, `SessionLease` + `leases.json`, vérification locale des preuves | `fibcolab auth-check`, `leases.json`, `TitanCert v1.1/v1.2` + `CompareCerts` |
| **Code source, binaires, API loopback, confinement fichiers et chaîne logistique** | Exécution CI GitHub Actions (`ubuntu-latest`/`windows-latest`) | Zéro shell (`SEC-EXEC-01`), `os.OpenRoot`, CSP `'self'`, jeton 256b, `0-dep` Go/C++, `tools.env` épinglé, `0` CVE | `invariants_test.go`, `golangci-lint`, `govulncheck`, `gosec`, Playwright E2E (`TST-02`, `TST-07`, `TST-09`) |

- **Conformité, licences et confidentialité (`CON-01`, `CON-05`)** : licence **Apache-2.0** sur le monorepo et les 4 sous-projets ([LICENSE](../LICENSE), [NOTICE](../NOTICE)) avec préservation explicite de la licence **BSD-3-Clause** pour les fichiers dérivés de `bigfft` et `math/big` (incluant `arith_amd64.{go,s}`, `arith_arm64.{go,s}`, `arith_purego.go`, [CPU/internal/bigfft/LICENSE](../CPU/internal/bigfft/LICENSE)) et de la licence **MIT** (`react`/`react-dom`) pour `Cockpit/web/`. La plateforme ne collecte, ne stocke et ne transmet **aucune donnée personnelle (PII)**, aucune télémétrie et aucun secret versionné ; elle s'aligne sur les contrôles techniques **OWASP API Security / ASVS** (authentification temps constant, anti-CSRF, bornes strictes, tests négatifs), **RFC 6962** (arbre de Merkle résistant aux secondes préimages) et les principes **Zero Trust** appliqués au périmètre local et au débordement cloud éphémère.

#### 4.6.2 Contrôles de sécurité par couche

| Couche | Contrôles obligatoires implantés `[VÉRIFIÉ]` | Mécanismes et fichiers sources |
|---|---|---|
| **Périmètre loopback et identité (`SEC-CKP-01`, `SEC-CKP-02`)** | Confinement strict `127.0.0.1` / `localhost` / `::1` avant `Listen` ; validation `Host` + port exact (`403`) ; jeton CSPRNG `256` bits (`crypto/rand`, 64 hex) injecté sur `GET /` (`Cache-Control: no-store`) et comparé via `crypto/subtle.ConstantTimeCompare` dans `X-Cockpit-Token` (exceptions explicites : `GET /api/v1/health` et téléchargement par `?ticket=`) ; `net/http.NewCrossOriginProtection()` + `Sec-Fetch-Site` + `Origin` ; tickets téléchargement `32` o TTL `30s` à usage unique ; **`0` cookie**, **`0` secret de session en URL** ; ADC Google 4 scopes explicites ou clé OpenSSH durcie | [validate.go](../Cockpit/internal/domain/validate.go), [middleware.go](../Cockpit/internal/api/middleware.go), [webui.go](../Cockpit/internal/webui/webui.go), [probe.go](../Colab/internal/orchestrator/probe.go) |
| **Présentation Web et CSP (`SEC-CKP-03`)** | `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'` ; `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `CORP`/`COOP: same-origin`, `Permissions-Policy` ; `0` CDN, `0` style JSX inline, `0` `EventSource` | [middleware.go](../Cockpit/internal/api/middleware.go), [invariants_test.go](../Cockpit/internal/invariants_test.go), [cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts) |
| **Exécution, OS et confinement disque (`SEC-EXEC-01`, `SEC-CKP-04`, `SEC-CKP-05`, `SEC-P5-02`)** | Interdiction AST absolue de tout shell (`cmd /c`, `powershell -command`, `bash -lc/-c`, `sh -c`, `os.StartProcess`, `syscall.Exec`, `exec.Cmd{}`) vérifiée dans les `44` gardes AST ; options OpenSSH durcies (`-F none`, `-T`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`, `--`, rejet préfixe `-`) ; listes blanches binaires et 9 cibles de build ; confinement fichiers par `*os.Root` (`os.OpenRoot`) + regex ID `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$` + anti-symlink (`O_NOFOLLOW`/`os.Lstat`) ; confinement `unsafe` AST strict (Win `kernel32.dll` uniquement dans `GPU/` et `Cockpit/`, `0` dans `CPU/` prod et `Colab/`) ; conteneur `CPU/` `nonroot:nonroot` ; bornes d'E/S (`1 MiB` requête, `4 KiB` ligne, `256 KiB` log, `4 MiB` JSON) | [GPU/internal/invariants_test.go](../GPU/internal/invariants_test.go), [Colab/internal/invariants_test.go](../Colab/internal/invariants_test.go), [Cockpit/internal/artifacts/artifacts.go](../Cockpit/internal/artifacts/artifacts.go), [linecap.go](../Cockpit/internal/adapters/linecap.go), [CPU/Dockerfile](../CPU/Dockerfile) |
| **Données, cryptographie et agilité (`SEC-CERT-01`)** | `Commit-Then-Challenge` (`16..32` premiers 63b CSPRNG hors `42 ForbiddenPrimes`), `SHA-256` intégral (`FIBC` v1 & `LUCC` v1) et `boundary_sha256` / `lucas_boundary_sha256`, identité de Pell (`lucas_identity_ok`), séparation stricte des clés JSON `TitanCert v1.2` (`4 096` o `lucas` / `6 144` o `pair`), Merkle RFC 6962 `16 MiB` anti-CVE-2012-2459, statuts honnêtes (`VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF`), clé Ed25519 éphémère (`v1.1`+`v1.2`, `32` o écrits en `0600` `O_NOFOLLOW` dans `/dev/shm/fibcolab-<id>/` sans `colab upload`, puis écrasés à zéro et déliés en `defer`). *Limite explicite du modèle* : Ed25519 lie le certificat à la session et protège contre la falsification en transit, sans protéger contre une VM distante compromise ; la preuve forte repose sur la vérification croisée locale (`CompareCerts`). *Agilité cryptographique* : les domaines séparés versionnés (`FIBTITAN-CERT-V1.1`, `FIBTITAN-CERT-V1.2`, `FIBTITAN-SIG-V1`) autorisent l'ajout ultérieur d'un champ de signature post-quantique (NIST FIPS 204 ML-DSA / FIPS 205 SLH-DSA) en version `v2` sans rupture des contrats binaires `FIBC` v1 / `LUCC` v1 | [GPU/internal/oracle/oracle.go](../GPU/internal/oracle/oracle.go), [CPU/internal/oracle/compare.go](../CPU/internal/oracle/compare.go), [remote_agent.py](../Colab/internal/colabcli/embedded/remote_agent.py) |
| **Chaîne logistique logicielle, SLSA et vérificateur WASM** | Politique `0` dépendance Go tierce (`GPU/`, `Colab/`, `Cockpit/`), `0` `package.json` dans `GPU/` et `0` lib C++ externe (`readelf -d` vérifié) ; lockfile frontend [pnpm-lock.yaml](../Cockpit/web/pnpm-lock.yaml) ; digests SHA-256 épinglés dans [CPU/Dockerfile](../CPU/Dockerfile) (`0` `apt-get`, `SOURCE_DATE_EPOCH`, garde `STR-02`) ; outils qualité épinglés et synchronisés 4 voies (`tools.env`) ; `govulncheck@v1.7.0` (`0` CVE), `gosec@v2.30.0`, `golangci-lint@v2.15.0` (21 linters), `0` `//nolint` en prod ; chaîne de release [release.yml](../.github/workflows/release.yml) avec **100 % des actions tierces épinglées par SHA complet 40 caractères** (`SEC-P6-01`), permissions `contents: read` par défaut, double build reproductible `fibcalc`, `4` **SBOM CycloneDX 1.5 JSON**, `LICENSE`+`NOTICE` dans chaque archive (`SEC-P6-04`), et **attestations SLSA v1 Build L2** vérifiables via `gh attestation verify <archive> --repo agbruneau/Fibonacci` ; portail statique WASM `GPU/web/verifier/` sous CSP `'wasm-unsafe-eval'` (`SEC-P6-02` `0` requête externe, `SEC-P6-03` bornes strictes `4 KiB`/`6 KiB`, `DisallowUnknownFields`) | [scripts/check.sh](../scripts/check.sh), [CPU/scripts/tools.env](../CPU/scripts/tools.env), [.github/workflows/ci.yml](../.github/workflows/ci.yml), [.github/workflows/release.yml](../.github/workflows/release.yml) |

#### 4.6.3 Modèle de menaces STRIDE et frontières de confiance

Le modèle de menaces couvre **3 frontières de confiance** : (1) l'interface navigateur/loopback contre les onglets ou sites malveillants locaux, (2) l'orchestration OS Windows/WSL2/disque et la barrière budgétaire `0 CU`, et (3) l'attestation cryptographique face aux calculs natifs ou à une VM Google Colab distante.

#### Modèle de menaces STRIDE et frontières de confiance de `Fib` (`D12`)

```mermaid
flowchart LR
    EXT["Entrées potentiellement non fiables - Onglets tiers, arguments CLI, artefacts importés, VM Colab"]

    subgraph F1["Frontière 1 - Périmètre loopback 127.0.0.1 et navigateur"]
        P1["THR-01 THR-06 THR-08 : Host allowlist, X-Cockpit-Token 256b, CrossOriginProtection, CSP self, Ticket 30s, BigInt"]
    end

    subgraph F2["Frontière 2 - Exécution OS, confinement disque et garde 0 CU"]
        P2["THR-02 THR-03 THR-04 THR-09 THR-10 : SEC-EXEC-01 zéro shell, os.Root, ext4 anti-FAT32/Drive, ColabConfirmModal, Job Object et wsl_supervisor"]
    end

    subgraph F3["Frontière 3 - Intégrité cryptographique et VM distante"]
        P3["THR-05 THR-07 : Commit-Then-Challenge 16..32 premiers 63b, Ed25519 /dev/shm 0600 et shred, TitanCert v1.1/v1.2, CompareCerts local"]
    end

    ASSETS["Actifs protégés - Intégrité F(N), Solde CU, Disque NVMe et Poste Windows/WSL2"]

    EXT --> P1
    EXT --> P2
    EXT --> P3
    P1 --> P2
    P2 --> P3
    P3 --> ASSETS
    P2 --> ASSETS
```

| ID | Catégorie STRIDE | Surface et actif | Description de la menace | Vecteur / Frontière | Sévérité | Contrôle d'atténuation implanté | Vérification (`TST-xx`) | Propriétaire |
|---|---|---|---|---|---|---|---|---|
| `THR-01` | *Spoofing* / *Tampering* / *Elevation of Privilege* | API REST `/api/v1/*` et flux SSE `FibCockpit` (`CMP-02`) | DNS Rebinding, CSRF ou détournement cross-origin d'un onglet tiers vers `127.0.0.1:8787` | Requête HTTP/browser cross-origin (Frontière 1) | Critique | Loopback strict (`SEC-CKP-01`), allowlist `Host` + port, `X-Cockpit-Token` 256b temps constant, `CrossOriginProtection`, `Sec-Fetch-Site`, `Origin`, CSP `'self'`, `0` cookie, `0` `EventSource`, ticket `30s` usage unique | `TST-07`, `TST-09` | Mainteneur (`agbruneau`) |
| `THR-02` | *Elevation of Privilege* / *Tampering* | Ponts Windows, WSL2, Colab et SSH (`CMP-04`, `CMP-05`, `CMP-07`) | Injection de commandes shell ou d'options SSH via un argument CLI, un chemin de fichier ou un identifiant de session | Entrée CLI/UI non fiable (Frontière 2) | Critique | `SEC-EXEC-01` zéro shell vérifié par AST dans `GPU/`, `Colab/` et `Cockpit/`, options OpenSSH durcies (`SEC-P5-02`, `-F none`, `-T`, `PermitLocalCommand=no`, `--`, rejet préfixe `-`), listes blanches binaires/builds, `WindowsToWSLPath` pur sans `wslpath`, `python3 -I` | `TST-02`, `TST-07` | Mainteneur (`agbruneau`) |
| `THR-03` | *Information Disclosure* / *Tampering* | Artefacts, checkpoints OOC et spill (`CMP-03`, `CMP-07`, `CMP-08`) | Traversée de répertoires (`../`), évasion par lien symbolique ou écrasement de fichier hôte arbitraire | Chemin artefact/checkpoint/spill (Frontière 2) | Élevée | Confinement `*os.Root` (`os.OpenRoot`), regex ID stricte, `O_NOFOLLOW`/`os.Lstat`, préfixe immuable `/var/tmp/fibcockpit/` dans `wsl_supervisor.py` | `TST-01`, `TST-07`, `TST-08` | Mainteneur (`agbruneau`) |
| `THR-04` | *Denial of Service* (financier) / *Elevation of Privilege* | Orchestrateur Colab / SSH et budget CU/USD (`CMP-02`, `CMP-05`) | Dépense involontaire de Compute Units / USD ou fuite de VM distante facturant en continu | Action UI accidentelle, coupure réseau ou crash (Frontière 2) | Élevée | Politique `0 CU / 0 USD` par défaut, double barrière `ColabConfirmModal` unifiée `CU`/`USD` (`autoFocus Annuler`) + `confirm_spend_cu`/`confirm_spend` + `--yes-spend-cu`/`--yes-spend-usd`, plafonds `--max-cu`/`--max-usd`, `SessionLease` + `leases.json`, `CTRL_BREAK_EVENT` `35s`, `Stop all` / `stop --orphans`, notice de résiliation manuelle fournisseur SSH | `TST-01`, `TST-07`, `TST-09` | Mainteneur (`agbruneau`) |
| `THR-05` | *Tampering* / *Repudiation* | Preuves `FIBC` v1 / `LUCC` v1 et `TitanCert v1.1/v1.2` (`CMP-06`..`CMP-09`) | Falsification de résultat $F(N)$/$L(N)$, collision Merkle ou présentation abusive d'un `.cert.json` seul comme preuve E2E | Worker défaillant ou VM distante (Frontière 3) | Élevée | `Commit-Then-Challenge` (`16..32` premiers 63b CSPRNG post-engagement), `ExactBitlen`/`ExactBitlenLucas` 128b, Binet 832b, `M1`/`M2` + Cassini + Pell (`lucas_identity_ok`), Merkle RFC 6962 anti-CVE-2012-2459, statuts explicites `VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF`, `CompareCerts`, vérificateur WASM `titancert-wasm` | `TST-03`, `TST-05`, `TST-09` | Mainteneur (`agbruneau`) |
| `THR-06` | *Tampering* (silencieux) | Interface SPA TypeScript / API JSON (`CMP-01`, `CMP-02`, `CMP-05`) | Perte silencieuse de précision sur les grands `uint64 > 2^53 - 1` convertis en IEEE-754 `Number` JavaScript | Sérialisation JSON / saisie UI (Frontière 1) | Moyenne | `json:",string"` et `domain.Uint64Slice` côté Go (`Cockpit/`, `Colab/`), arithmétique intégrale `BigInt` côté TypeScript jusqu'à `2_500_000_000_000_000_000n` | `TST-01`, `TST-09` | Mainteneur (`agbruneau`) |
| `THR-07` | *Information Disclosure* / *Spoofing* | Clé Ed25519 éphémère sur VM Google Colab (`CMP-05`) | Lecture ou persistance de la graine privée Ed25519 sur disque temporaire ou via historique de commande | Transport et stockage VM distante (Frontière 3) | Moyenne | Génération locale, écriture directe en `0600` (`O_NOFOLLOW`) dans `/dev/shm/fibcolab-<id>/` (`0700`, jamais `colab upload`), écrasement zéros + `unlink` en `defer` ; limite documentée face à une VM compromise (mitigée par `CompareCerts` local) | `TST-01`, `TST-10` | Mainteneur (`agbruneau`) |
| `THR-08` | *Tampering* / *Information Disclosure* | Chaîne logistique logicielle et navigateur (`CMP-01`..`CMP-10`) | Compromission d'une dépendance tierce, d'un CDN externe ou dérive d'outil d'audit | Dépendances build / requêtes externes (Frontière 1 & 2) | Élevée | `0` dep Go (`GPU/`, `Colab/`, `Cockpit/`), `0` `package.json` `GPU/`, `0` lib C++ externe (`readelf -d`), `0` CDN (`0` requête hors `127.0.0.1`), `tools.env` synchronisé 4 voies, `govulncheck@v1.7.0`, `gosec@v2.30.0`, digests SHA-256 Docker, actions `release.yml` épinglées SHA 40 hex + SBOM CycloneDX 1.5 + SLSA v1 Build L2 | `TST-02`, `TST-07`, `TST-09`, `TST-10` | Mainteneur (`agbruneau`) |
| `THR-09` | *Denial of Service* | Stockage NVMe local `C:` et VHDX WSL2 (`CMP-07`, `CMP-08`) | Saturation disque Profil A (`412 GiB`), gonflement VHDX non restitué ou usure prématurée SSD TBW en OOC | Campagne `R3` OOC ou crash en cours de spill (Frontière 2) | Élevée | Rejet *fail-closed* `min(statfs(spill), statfs("/mnt/c"))` + marge `35 GiB`, rejet `FAT32`/Drive, `PUNCH_HOLE` `4–16 MiB`, purge signal-safe `D-08` (`0` o résiduel), validation `--leaf-limbs 64` préalable | `TST-08`, `MET-03` | Mainteneur (`agbruneau`) |
| `THR-10` | *Denial of Service* | Processus enfants, fichiers `.exe` Windows et VRAM GPU (`CMP-03`, `CMP-04`) | Processus worker zombie, échec de rebuild sur `.exe` verrouillé ou OOM VRAM WDDM par exécution concurrente | Annulation, crash `cockpit.exe` ou requêtes parallèles (Frontière 2) | Moyenne | Ordre de verrous `engineBuildMu` → `heavyLocalSem` → `gpuLocalSem` → `colabSem`, `MaxQueued = 32`, `Job Object` Windows `KILL_ON_JOB_CLOSE`, `wsl_supervisor.py` EOF `stdin` | `TST-01`, `TST-08` | Mainteneur (`agbruneau`) |

---

### 4.7 Architecture des coûts et FinOps

#### 4.7.1 Modèle TCO, budget, tarification locale et barèmes Colab

La plateforme suit un modèle **FinOps « zéro coût cloud par défaut » (`OBJ-03`, `NFR-009`, `ADR-007`)** : 100 % du développement, des portes qualité locales, de la CI GitHub Actions et des calculs sur station locale s'exécutent à **`0 CU`**. Les dépenses variables n'apparaissent que sur invocation explicite de Google Colab (`Colab/`).

| Poste de coût (TCO = CapEx + OpEx) | Modèle de tarification | Estimation / Mesure vérifiée | Leviers d'optimisation architecturaux |
|---|---|---|---|
| **Calcul local (CPU 24T + RTX 5080 + NVMe)** | CapEx poste déjà acquis ; coût marginal électricité seule | **`0 CU`**, `0 $` cloud (`[VÉRIFIÉ]`) | Calcul local par défaut, mode GPU `R2`/`R3` plus rapide et sobre en durée que CPU seul, `D-08` préservant l'espace disque |
| **Débordement Google Colab (opt-in)** | OpEx à la consommation en Compute Units (CU/h, barème `RateVersion = "2026-12-23"`) | **`0,04 CU`** sur `F(10B)` `cross-verify` 3 voies (`README.md`) ; **`0,07 CU`** total campagne `2026-12-23` (`6 285,56 -> 6 285,49 CU`, `0` orphelin, [Colab/README.md](../Colab/README.md)) `[MESURÉ]` | Planification `plan` `0 CU`, `--gpu best`, cache distant `/content/fibcolab/cache/<sha16>/`, auto-test `F(1M)`, `--max-cu`, `--fallback-tier` descendant |
| **Débordement VM SSH NVMe (opt-in `--provider ssh`)** | Facturation horaire fournisseur externe en USD (`--hourly-rate-usd > 0`) | **`0 USD`** par défaut, en `--dry-run`, en tests et en CI ; plafonné `--max-usd` (`5,00` défaut, `<= 100,0`) (`[VÉRIFIÉ]`) | Double barrière `--yes-spend-usd`/`confirm_spend`, `--timeout <= 12h`, `--campaign-timeout <= 24h`, purge `D-08` + notice explicite de résiliation manuelle fournisseur |
| **CI/CD GitHub Actions (`13` jobs + `release.yml`)** | Quota public open-source GitHub (`ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`) | **`0 CU / 0 USD`** (`[VÉRIFIÉ]`) | Exécution `0 CU / 0 USD` verrouillée par AST (`ZeroCUAutomatedGates`), `concurrency: cancel-in-progress: true`, fuzzing isolé en cron hebdomadaire, `release.yml` déclenché sur tags SemVer stables uniquement |
| **Licences logicielles et dépendances** | Open Source (Apache-2.0, BSD-3-Clause, MIT) | **`0 $`** (`[VÉRIFIÉ]`) | Zéro dépendance Go tierce sur `GPU/`/`Colab/`/`Cockpit/`, zéro lib C++ externe, zéro service SaaS tiers |
| **Usure matérielle NVMe (TBW)** | Amortissement matériel (campagnes OOC `R3`) | `F(500B)` : `80,82 GiB` pic disque `[MESURÉ]` ; `F(1T)..F(4,39T)` : `[PROJETÉ]` | Validation `--leaf-limbs 64`, `PUNCH_HOLE`, `Compact SB2x2`/`SB3x3`, suivi compteur SMART TBW (`RSK-03`) |

**Barème des 7 profils Google Colab ([probe.go](../Colab/internal/remoteprobe/probe.go), [budget.go](../Colab/internal/budget/budget.go), `[VÉRIFIÉ]`)** :

| Profil (`--gpu-profile`) | Tier (`--gpu`) | VRAM / RAM / `/tmp` modélisés | `B_leaf_GPU` | Taux CU/h autoritaire (`2026-12-23`) | Exigence de lancement |
|---|---|---|---|---|---|
| **`T4`** | `T4` | `16 GiB` / `12,7 GiB` (`51 GiB` `--high-mem`) / `166 GiB` | `1,50 GiB` | **Non mesuré** | `--burn-rate` explicite requis (sauf `--allow-unmeasured`) |
| **`L4`** *(défaut `plan`)* | `L4` | `24 GiB` / `52 GiB` / `201 GiB` | `2,50 GiB` | **`3,09 CU/h`** `[MESURÉ]` | `--yes-spend-cu` + `--max-cu` |
| **`A100-40`** | `A100` | `40 GiB` / `83,5 GiB` / `166 GiB` | `4,00 GiB` | **`13,10 CU/h`** `[MESURÉ]` | `--yes-spend-cu` + `--max-cu` |
| **`A100-80`** | `A100` | `80 GiB` / `167 GiB` / `226 GiB` | `8,00 GiB` | **`13,10 CU/h`** `[MESURÉ]` | `--yes-spend-cu` + `--max-cu` |
| **`H100-80`** | `H100` | `80 GiB` / `167 GiB` / `226 GiB` | `8,00 GiB` | **Non mesuré** | `--burn-rate` explicite requis |
| **`G4-96`** | `G4` | `96 GiB` / `167 GiB` / `226 GiB` | `10,00 GiB` | **Non mesuré** | `--burn-rate` explicite requis |
| **`CPU`** | `none` | `0` / `12,7 GiB` (`51 GiB` `--high-mem`) / `107 GiB` | Dérivé RAM | **Non mesuré** | `--burn-rate` explicite requis (`N > 100B` exige `--allow-unmeasured`) |

*(Aligné en jalon `J1` / `ISS-03c` : [validators.ts](../Cockpit/web/src/lib/validators.ts) exporte `RATE_VERSION = '2026-12-23'` et les taux `L4: 3.09`, `A100-40: 13.10`, `A100-80: 13.10` synchronisés avec [budget.go](../Colab/internal/budget/budget.go) et vérifiés par `scripts/verify_docs.go` ; les contrôles et calculs FinOps faisant autorité demeurent exécutés côté backend par `fibcolab`.)*

#### 4.7.2 Stratégie de garde-fous FinOps et traçabilité budgétaire

Les garde-fous FinOps sont **mécaniques et non contournables** (`CON-02`, `ADR-007`, `EF-CKP-08`, `MET-06`) :

- **Double barrière UI et backend** : aucune opération distante payante ne démarre sans confirmation explicite dans la modale native unifiée `ColabConfirmModal` (`CU` / `USD`, `autoFocus` sur **`Annuler`**, `closedby="closerequest"`) transmettant `confirm_spend_cu: true` / `confirm_spend: true` côté API (`400 Bad Request` sinon) et `--yes-spend-cu` / `--yes-spend-usd` côté CLI (`ErrConsentRequired`, exit `2`).
- **Calcul pré-vol borné (`budget.Check`)** : sur Colab, `EstimatedMaxCU = BurnRateCUHour × (Timeout + 45s)` (`DefaultProvisionOverhead = 45s` vérifié dans [budget.go](../Colab/internal/budget/budget.go)), comparé à `--max-cu` (défaut **`10.0 CU`**, **`1.0 CU`** sur `colab:probe`, plafond dur **`MaxAllowedMaxCU = 50.0 CU`**). Sur `--provider ssh`, `EstimatedMaxUSD = HourlyRateUSD × (Timeout + 45s)` comparé à `--max-usd` (défaut **`5,00 USD`**, plafond dur **`100,0 USD`**), avec `--timeout <= 12h` par calcul/palier et `--campaign-timeout <= 24h`. Tout dépassement est rejeté *fail-closed* avant allocation (`ErrBudgetExceeded`, exit `2`).
- **Dérivation de timeout, sélection `--gpu best` et repli descendant** : `DeriveTimeout` applique les planchers `2m` (`probe`) / `3m` (`run`) et le plafond synchrone dur **`MaxSyncTimeout = 50m`** (`10m` avant `ProxyWindow = 60m`) sur Colab (`<= 12h` sous SSH). En cas d'indisponibilité `HTTP 400/503`, `--fallback-tier` et `--gpu best` suivent uniquement l'ordre descendant strict **`H100 -> G4 -> A100 -> L4 -> T4 -> none`** — jamais vers un GPU plus onéreux.
- **Anti-orphelins et traçabilité d'imputation** : chaque session Colab est enregistrée avant utilisation dans `leases.json` (`0600`), libérée dans `defer lease.Release()` (`30s` + 3 retries `1s`/`3s`/`7s` avec repli par `endpoint`), et surveillée en permanence dans le bandeau de `FibCockpit` (`Stop all`, `Purger orphelins`, `fibcolab stop --orphans` à l'arrêt serveur) ; sous `--provider ssh`, `FibColab` purge `/dev/shm` + `<work_dir>` (`D-08`) et affiche le rappel de résiliation manuelle fournisseur (`teardown_notice`). Chaque `TitanCert v1.1/v1.2` consigne `local_cu_cost` (`0` en local) et chaque tâche `compute` est historisée dans `jobs.jsonl` avec export JSON/CSV.

#### 4.7.3 Contrôle des coûts Colab (CU), durabilité SSD (TBW) et Green IT

| Axe d'efficience | Facteur de dérive surveillé | Contrôle architectural implanté | Métrique et risque liés |
|---|---|---|---|
| **Contrôle des Compute Units (Colab)** | Allocation inutile, recompilations répétées, transfert WAN `.fibc` (`~4,2 Mo/s`), sessions oubliées | Planification `plan` `0 CU`, cache distant `/content/fibcolab/cache/<sha16>/`, auto-test `F(1M)` avant gros calcul, `cross-verify` sans `.fibc` disque par défaut, `--max-pull-bytes 64 MiB`, `SessionLease` + `leases.json` | `MET-06`, `MET-10`, `RSK-02` |
| **Durabilité SSD (TBW en mode OOC `R3`)** | Amplification d'écriture sur campagnes multi-téra et échecs tardifs sur gros volumes | Validation fonctionnelle systématique à échelle réduite **`--leaf-limbs 64`** (TBW négligeable) avant toute campagne longue (`1T+`), libération en cours de vol `PUNCH_HOLE` (`4–16 MiB`), mode Compact `SB2x2`/`SB3x3`, et harnais automatisé `fibtitan campaign` (`--dry-run`, `--max-tbw-gib` `2500`, `--min-nvme-gbs` `3.0`, télémétrie `SlabDiskTracker` `total_read_bytes`/`total_write_bytes`/`sustained_io_gbs` dans JSONL v4 `DONE`, garde `D-08` inter-paliers) piloté sous Windows 11 par `scripts/campaign-win.ps1` (`fsutil sparse queryflag`, `reclaim_ratio >= 0,90` à `t + 5 s`, `smartctl -j -A` facultatif avec repli `smart_available: false`) | `MET-03`, `MET-10`, `RSK-03`, `RSK-01` |
| **Sobriété énergétique (Green IT)** | Calculs redondants, transfert réseau massif, gaspillage CPU/RAM et instances cloud oisives | Priorité au calcul local ; accélération CUDA réduisant fortement la durée énergétique (`2,03 s` vs `8,13–8,78 s` calcul CPU nu / `9,54 s` wall CPU certifié 3 voies à `10B`, `22,4 s` vs `120 s` à `100B` `[MESURÉ]`) ; mode `CPU` Compact plafonnant la RAM (`28,32 GiB` vs `40,39 GiB` à `100B` `[MESURÉ]`) ; zéro polling réseau/télémétrie ; zéro VM Colab résiduelle (`0` idle cloud) | `MET-01`, `MET-02`, `MET-10` |

---

## 5. Livraison de la solution

### 5.1 Développement et ingénierie de plateforme

La plateforme `Fib` est construite en régime **GREENFIELD** au sein d'un monorepo Git unique (dépôt GitHub `agbruneau/Fibonacci` ; préfixe de modules Go `github.com/agbruneau/Fib/*`) hébergeant quatre modules Go autonomes (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) strictement isolés en boîte noire (`ADR-001`, `CON-06`, `CMP-01`..`CMP-10`). Chaque incrément est verrouillé par des tests structurels exécutables (`arch_test.go`, `invariants_test.go`, `scripts/verify_docs.go`) et par une porte monorepo locale reproductible avant toute intégration sur `main`.

| Volet de développement | Standard et pratique retenus `[VÉRIFIÉ]` | Outils, scripts et dépôts autoritaires | Responsable |
|---|---|---|---|
| **Approche et gouvernance itérative** | Développement incrémental par jalons vérifiables (`M0`–`M3` sur `GPU/`, `C0`–`C3` sur `Colab/`, `K0`–`K4` sur `Cockpit/`, vagues d'audits `CPU/`, programme `J1`–`J7`), changements réversibles, règle « code source prévaut sur la prose ». | [README.md](../README.md), [CPU/docs/audits/INDEX.md](../CPU/docs/audits/INDEX.md) | Mainteneur (`agbruneau`) |
| **Langages, normes et hygiène AST** | Go `1.26.1` (`go1.27.5` local avec `GOTOOLCHAIN=local`), politique `0-dep` et absence de `go.sum` sur `GPU/`, `Colab/` et `Cockpit/` (`0` `package.json` dans `GPU/`, `ADR-002`) ; ASM `CPU` `amd64`/`arm64` (`4` `.s`, `0` `zmm`) ; C++20 `-march=x86-64-v3` (`0` `zmm`) / `-march=armv8.2-a` (`ARMv8.2 +crypto`) et CUDA C++20 `sm_80..sm_120` (`0` spill PTX, `0` lib externe `readelf -d` incluant `libaio.so`) ; React `19.3.1` / TypeScript `5.9.3` / Vite `8.4.5` (`2` dép. prod, `0` style JSX inline) ; encodage UTF-8 sans BOM et LF strict ; scripts `.ps1` compatibles PowerShell 5.1 ASCII pur ; zéro `//nolint` en production (`CON-04`, `CON-08`). | [CPU/.golangci.yml](../CPU/.golangci.yml), [GPU/.golangci.yml](../GPU/.golangci.yml), [Colab/.golangci.yml](../Colab/.golangci.yml), [Cockpit/.golangci.yml](../Cockpit/.golangci.yml), [Cockpit/web/eslint.config.js](../Cockpit/web/eslint.config.js), [scripts/verify_docs.go](../scripts/verify_docs.go) | Mainteneur et contributeurs |
| **Outils qualité épinglés à 4 voies** | Invocation par `go run <pkg>@<version>` (sans directive `tool` dans `go.mod` afin de préserver la politique `0-dep` — décision locale CPU `0012`) ; synchronisation 4 voies bloquante de `golangci-lint@v2.15.0` et `govulncheck@v1.7.0` (+ `gosec@v2.30.0` et `benchstat` dans `CPU/`). | [CPU/scripts/tools.env](../CPU/scripts/tools.env), [GPU/scripts/tools.env](../GPU/scripts/tools.env), [Colab/scripts/tools.env](../Colab/scripts/tools.env), [Cockpit/scripts/tools.env](../Cockpit/scripts/tools.env), [scripts/check.sh](../scripts/check.sh), [scripts/check.ps1](../scripts/check.ps1) | Mainteneur (`agbruneau`) |
| **Gestion de versions et de branches** | Flux trunk-based centré sur `main` protégé par 13 jobs CI GitHub Actions et pipeline de release SLSA v1 Build L2 (`0 CU / 0 USD`), commits atomiques conventionnels, `SemVer` (`vMAJOR.MINOR.PATCH`), licence Apache-2.0 et attribution BSD-3-Clause `bigfft` préservée (`CON-01`, `SEC-P6-04`). | [LICENSE](../LICENSE), [NOTICE](../NOTICE), [CPU/CONTRIBUTING.md](../CPU/CONTRIBUTING.md), [ci.yml](../.github/workflows/ci.yml), [release.yml](../.github/workflows/release.yml) | Mainteneur (`agbruneau`) |
| **Environnements Dev/Test et empaquetage** | Développement dual Windows 11 natif + WSL2 Ubuntu 24.04 (`DEP-01`..`DEP-05`) ; mode dev Cockpit sans build web préalable (`!embed_web` via [embed_dev.go](../Cockpit/internal/webui/embed_dev.go)) et binaire autonome embarqué (`-tags embed_web` via [embed_prod.go](../Cockpit/internal/webui/embed_prod.go)) ; zéro runtime Node à l'exécution (`ADR-008`). | [Makefile](../Makefile), [Cockpit/Makefile](../Cockpit/Makefile), [CPU/Dockerfile](../CPU/Dockerfile), [Cockpit/web/vite.config.ts](../Cockpit/web/vite.config.ts) | Mainteneur (`agbruneau`) |
| **Gouvernance des assistants de codage IA** | Accès limité au dépôt local, zéro justificatif ADC ou clé privée transmis, chaque modification soumise aux mêmes portes déterministes (`arch_test.go`, `invariants_test.go`, `-race`, `golangci-lint`, `govulncheck`, `test-interop`) et à une revue humaine explicite (`§5.8`, `§8.2`). | [CPU/internal/invariants_test.go](../CPU/internal/invariants_test.go), [GPU/internal/invariants_test.go](../GPU/internal/invariants_test.go), [Colab/internal/invariants_test.go](../Colab/internal/invariants_test.go), [Cockpit/internal/invariants_test.go](../Cockpit/internal/invariants_test.go) | Mainteneur (`agbruneau`) |

- **Cadrage des POC et prototypes** : les évaluations critiques (`POC-01`..`POC-04`) ont été bornées par critères chiffrés mesurés avant promotion dans l'architecture de production (`→ Voir §7.2`).
- **Renvois d'architecture** : `ADR-001` (isolation boîte noire et DAG), `ADR-002` (politique `0-dep`), `ADR-008` (binaire autonome `cockpit.exe`), `ADR-010` (`SEC-EXEC-01` et supervision Windows/WSL2), ainsi que les décisions locales [CPU 0012](../CPU/docs/adr/0012-audit-2026-09-livre-decisions.md), [CPU 0014](../CPU/docs/adr/0014-suivi-2026-10-decisions.md), [CPU 0018](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md), [GPU 0001](../GPU/docs/adr/0001-architecture-fibtitan.md) et [GPU 0002](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md).

---

### 5.2 Tests, validation et évaluations

L'assurance qualité de `Fib` repose intégralement sur des **preuves déterministes automatisées** (`TST-01`..`TST-10`) exécutées à **`0 CU / 0 USD`** sur Windows 11, WSL2 et CI GitHub Actions (`OBJ-05`, `CON-02`, `CON-08`). Le profil runtime GenAI / Agentic AI étant inactif (système 100 % déterministe sans LLM, RAG ni agent runtime), la grille d'évaluation comportementale IA à 6 niveaux est **Non applicable (`N/A`)** et remplacée par la validation mathématique, cryptographique, mémoire, fuzzing, sécurité et E2E ci-dessous.

#### Registre maître des preuves de tests (`TST-01`..`TST-10`)

| ID | Type de test / validation | Portée et scénarios couverts | Environnement et données | Outils et sources vérifiées | Critères d'entrée / sortie mesurés | Exigences et menaces couvertes | Responsable |
|---|---|---|---|---|---|---|---|
| `TST-01` | **Tests unitaires Go, `-race`, portabilité 32 bits et couverture** | Suites unitaires, intégration interne et détecteur de courses (`-race -shuffle=on -count=1 -covermode=atomic`) sur les 4 modules (`1 024` `Test*` `CPU`, `123` `Test*` `GPU`, `68` `Test*` `Colab` [`109` exécutions Linux / `108 PASS, 1 SKIP` Win], `46` `Test*` `Cockpit`) + `-tags gmp -race` (`fib`/`lucas`/`pair`) + `-tags purego -race` + `9/9` cross-builds + suite complète 32 bits `CPU/` `GOARCH=386` (`24/24` paquets PASS) + `7/7` tests `!race` pool-leak `CPU/`. | Windows 11 (`CGO_ENABLED=1`), WSL2 Ubuntu 24.04, CI (`go1.27.5`) ; données synthétiques et vecteurs dorés (`0 CU / 0 USD`). | [scripts/check.sh](../scripts/check.sh), [scripts/check.ps1](../scripts/check.ps1), [CPU/scripts/check.sh](../CPU/scripts/check.sh), [GPU/scripts/check.sh](../GPU/scripts/check.sh), [Colab/scripts/check.sh](../Colab/scripts/check.sh), [Cockpit/scripts/check.sh](../Cockpit/scripts/check.sh) | `[MESURÉ]` Global `>= 90,0 %` (`CPU` **`92,0 %`** Win & WSL2) et strict `> 90,0 %` (`GPU` **`93,5 %`** Win / **`93,7 %`** WSL2, `Colab` **`91,4 %`** Win & WSL2, `Cockpit` **`91,6 %`** Win / **`91,5 %`** WSL2) ; critiques `>= 95,0 %` (`CPU` `fibc 96,5 %` / `oracle 95,7 %`, `GPU` `fibc 96,1 %` / `oracle 95,4–95,5 %`, `Colab` `budget 98,8 %` / `remoteprobe 99,7 %`, `Cockpit` `domain 99,0 %` / `artifacts 95,4 %` / `scheduler 96,3 %`). | `REQ-04`, `REQ-05`, `REQ-09`, `REQ-10`, `NFR-008` | Mainteneur / CI |
| `TST-02` | **Bijection Clean Architecture DAG, invariants AST et `verify_docs.go`** | Vérification exhaustive `go list` des 4 DAGs (`24/49`, `11/13/4`, `9/10/5`, `10/22/2`), `44` sous-tests `TestRepoInvariants` (`9` CPU + `14` GPU + `10` Colab + `11` Cockpit) : `0` cycle, `0` import inter-modules, `0` dépendance tierce (`GPU`/`Colab`/`Cockpit`), `0` `package.json` dans `GPU/`, garde `STR-02` `Dockerfile`↔`Makefile`, `SEC-EXEC-01`, encodage UTF-8 LF, PS 5.1, `0` `//nolint`, `0` style JSX inline, `0` lien brisé, + `scripts/verify_docs.go` (`6/6` + `--self-test` `6/6`) + témoins négatifs (`RejectViolations`). | Windows 11, WSL2, CI ; arbres sources et dépôts synthétiques injectant des violations. | [CPU/internal/arch_test.go](../CPU/internal/arch_test.go), [GPU/internal/arch_test.go](../GPU/internal/arch_test.go), [Colab/internal/arch_test.go](../Colab/internal/arch_test.go), [Cockpit/internal/arch_test.go](../Cockpit/internal/arch_test.go), les 4 `invariants_test.go`, [scripts/verify_docs.go](../scripts/verify_docs.go) | `[VÉRIFIÉ]` `0` violation autorisée ; 100 % des témoins négatifs de `RejectViolations` et `verify_docs --self-test` (`6/6`) rejettent les dérives ; sync `tools.env` 4 voies exacte. | `REQ-12`, `NFR-005`, `NFR-007`, `NFR-008`, `THR-02`, `THR-08`, `STR-02` | Mainteneur / CI |
| `TST-03` | **Interopérabilité croisée `FIBC` v1, `LUCC` v1, `pair`, `sci61` et `TitanCert v1.1/v1.2`** | `9/9` phases `scripts/test-interop.{sh,ps1}` : `9` trames simples `fibcalc -> fibtitan verify`, `1` flux multi-trames (`6` items), `7` parités SHA-256 inverses, `24` cas `sci` (`P=1, 7, 15, 34`), `TitanCert v1.1` + Merkle `16M` + `CompareCerts: MATCH` + garde `exit 3`, `9` indices `LUCC` v1 & `pair`, `TitanCert v1.2` (`lucas`/`pair` + Pell + Binet `832` b + Ed25519 + Merkle `16M`), et `3` témoins négatifs `PROTO-04` (`exit 3`) ; **`38` vecteurs dorés** (`26` CPU `N <= 200K` + `12` GPU = `6 .fibc` + `6 .lucc`). | Windows 11, WSL2, CI (`interop-fibc`) ; répertoire temporaire purgé en sortie (`D-08`). | [scripts/test-interop.sh](../scripts/test-interop.sh), [scripts/test-interop.ps1](../scripts/test-interop.ps1), [CPU/internal/fibonacci/testdata/fibonacci_golden.json](../CPU/internal/fibonacci/testdata/fibonacci_golden.json), [GPU/contracts/fib_94.fibc](../GPU/contracts/fib_94.fibc), [GPU/contracts/lucas_93.lucc](../GPU/contracts/lucas_93.lucc) | `[MESURÉ]` 100 % bit-exactitude `64/64` hex ; `0` divergence sur les `24` cas `sci` et `38` vecteurs dorés ; `9/9` phases Win & WSL2 PASS ; rejet garanti des trames/certificats altérés (`exit 3`). | `OBJ-01`, `REQ-01`, `REQ-02`, `REQ-03`, `REQ-11`, `INT-09`, `THR-05` | Mainteneur / CI |
| `TST-04` | **Validation native C++20 (`x86_64` & `aarch64`) et CUDA (`GPU/engines/`)** | Tests natifs `fibtitan-cpu` sous ASan/UBSan (`50/50` tests dont `simulate_io_uring_eperm` → `DirectPreadPoolEngine` `O_DIRECT` et SHA-256 `ARMv8.2 +crypto`), TSan (`9/9` via `setarch "$(uname -m)" -R`), `gcov`, absence `zmm` (`x86_64`) et `0` lib dynamique `readelf -d` (incluant `libaio.so`) ; tests CUDA `test-host` ASan/UBSan (`3/3`) + `gcov`, `check-ptxas-spill` (`sm_80..sm_120`), `test-device` (`3/3`) et `compute-sanitizer` (`memcheck`, `racecheck`, `initcheck`). | WSL2 Ubuntu 24.04 (RTX 5080 `sm_120`, `nvcc 13.0.88`, `g++ 13.3.0`), CI `gpu-native-gate` (`ubuntu-latest`) et CI `gpu-native-arm64` (`ubuntu-24.04-arm`). | [GPU/engines/cpu/Makefile](../GPU/engines/cpu/Makefile), [GPU/engines/cuda/Makefile](../GPU/engines/cuda/Makefile), [GPU/contracts/m1_parity_test.go](../GPU/contracts/m1_parity_test.go) | `[MESURÉ]` C++20 ASan/UBSan **`50/50`** PASS, TSan **`9/9`** PASS, `gcov` **`93,60 %`** (`8 298 / 8 865 > 90,0 %`) ; CUDA host **`3/3`** & **`91,48 %`** (`> 90,0 %`), **`300/300`** instanciations à `0` spill / `0` stack frame sur `12` kernels, `test-device` **`3/3`** PASS, `compute-sanitizer` **`0` erreur / `0` hazard**, `0` `zmm`, `0` lib interdite `readelf -d`. | `REQ-05`, `NFR-001`, `NFR-004`, `NFR-006`, `INT-06` | Mainteneur / CI |
| `TST-05` | **Fuzzing mutationnel et tests par propriétés (`gopter`)** | `7` cibles fuzz `CPU/` (`FuzzMul`, `FuzzSqr`, `FuzzNTTMulSqr`, `FuzzFastDoublingConsistency`, `FuzzFFTBasedConsistency`, `FuzzFibonacciIdentities`, `FuzzProgressMonotonicity`), `4` propriétés `gopter`, et **`3` cibles fuzz `GPU/`** (`FuzzValidateFIBCFrame`, `FuzzFormatScientific61`, `FuzzMerkleBuilderAndProof`). | Exécution locale (`2026-12-28`) + CI hebdomadaire `cpu-fuzz` (`120 s` par cible, cron lundi 04:17 UTC) ; corpus mutationnel sans panic. | [ci.yml](../.github/workflows/ci.yml), [GPU/internal/fibc/fuzz_test.go](../GPU/internal/fibc/fuzz_test.go), [GPU/internal/fibc/merkle_test.go](../GPU/internal/fibc/merkle_test.go), [CPU/docs/TESTING.md](../CPU/docs/TESTING.md) | `[MESURÉ]` **`7/7` `CPU` PASS** (`6 113 658` exécutions, `0` crasher) et **`3/3` `GPU` PASS** (`11 797 476` exécutions : `5 136 404` + `5 074 302` + `1 586 770`, `0` crasher) ; `0` corruption arithmétique ni dépassement de tampon. | `REQ-01`, `REQ-02`, `NFR-002`, `THR-05` | Mainteneur / CI |
| `TST-06` | **Benchmarks `benchstat` et campagnes haute échelle** | Micro-benchmarks de non-régression `CPU/` (`-count=8 -benchtime=3x`, geomean `1,825 ms`, `680,8 KiB`, `216,1 allocs/op`, `62` `Benchmark*`) + `ADR-0018` ABBA (`-56,75 %` / `2,31×` sur `20` noyaux NTT/Garner, `-29,73 %` `BenchmarkNTT`) ; validations pleine échelle `F(10B)` 3 voies/4 moteurs & mode `pair` (`TitanCert v1.2`), `F(100B)` CPU/GPU, `F(500B)` GPU OOC `R3` et pré-vol `scripts/campaign-win.ps1 -Profile A -DryRun`. | Station locale (Core Ultra 9 275HX / 64 GiB / RTX 5080 16 Go) + Colab `T4 --high-mem` (`0,04 CU` run `F(10B)`). | [CPU/docs/audits/bench-baseline.txt](../CPU/docs/audits/bench-baseline.txt), [CPU/docs/PERFORMANCE.md](../CPU/docs/PERFORMANCE.md), [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), [CPU/docs/adr/0018-ntt-asm-amd64-arm64.md](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md), [GPU/README.md](../GPU/README.md), [Colab/README.md](../Colab/README.md) | `[MESURÉ]` Dérive locale `benchstat <= 5 %` ; `F(10B)` `pair` `2,72 s` CUDA / `11,41 s` CPU ; `F(100B)` CPU `1m 59,78 s` / GPU `22,43–23,91 s` ; `F(500B)` OOC `25m 33,7 s` (`80,82 GiB` disque, `0` swap) ; `campaign-win.ps1 -DryRun` PASS (`sparse_vhdx_ok: true`, `io_backend_mode: io_uring_direct`). Campagne `1T..4,39T` ouverte (`ISS-01`, `ISS-02`). | `OBJ-02`, `NFR-001`, `NFR-004`, `NFR-006`, `POC-01`..`POC-03` | Mainteneur (`agbruneau`) |
| `TST-07` | **Sécurité automatisée (SAST/SCA) et autorisation négative** | `golangci-lint@v2.15.0` (21 linters + `gosec`), `govulncheck@v1.7.0`, `gosec@v2.30.0` (`CPU/`), rejets `401`/`403` sans `X-Cockpit-Token` ou mauvais `Host`/`Origin`/`Sec-Fetch-Site`, rejeu ticket `30s`, rejets `400` Colab/SSH sans `confirm_spend_cu`/`confirm_spend`/`burn_rate`/paramètres valides, confinement `os.OpenRoot`, permissions `0600` Ed25519 `/dev/shm`, témoins `PROTO-04` WASM verifier. | Windows 11, WSL2, CI ; suites `api_test.go`, `artifacts_test.go`, `budget_test.go`, `cockpit.spec.ts`, `verifier.spec.mjs`. | [Cockpit/internal/api/middleware.go](../Cockpit/internal/api/middleware.go), [Cockpit/internal/artifacts/artifacts.go](../Cockpit/internal/artifacts/artifacts.go), [Colab/internal/budget/budget.go](../Colab/internal/budget/budget.go), [Cockpit/web/e2e/cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts), [scripts/wasm-verifier-e2e/verifier.spec.mjs](../scripts/wasm-verifier-e2e/verifier.spec.mjs) | `[VÉRIFIÉ]` `0` vulnérabilité `govulncheck` (`go1.27.5`), `0` issue `golangci-lint` sur `4/4` modules, 100 % des scénarios négatifs loopback/CSRF/traversal/CU/USD/PROTO-04 rejetés. | `NFR-007`, `NFR-009`, `THR-01`..`THR-08` | Mainteneur / CI |
| `TST-08` | **Résilience OOC, annulation coopérative et preuve `D-08`** | Parité OOC `--leaf-limbs 64` en modes `off`/`sb2`/`sb3`, génération et validation checkpoints `fibtitan-ckpt-v1` + reprise `--resume`, annulation `SIGTERM` / `Job Object` / `wsl_supervisor.py` / `CTRL_BREAK_EVENT` / `CTRL_CLOSE_EVENT < 3 s`, et contrôle strict `0 o` résiduel (`D-08`) + `SessionLease` sous `FakeClient`. | Windows 11, WSL2, CI ; [m2_ooc_test.go](../GPU/contracts/m2_ooc_test.go), `cli_contract_test.go`, tests `adapters` & `orchestrator`. | [GPU/contracts/m2_ooc_test.go](../GPU/contracts/m2_ooc_test.go), [GPU/contracts/cli_contract_test.go](../GPU/contracts/cli_contract_test.go), [Cockpit/internal/adapters/proc.go](../Cockpit/internal/adapters/proc.go), [Colab/internal/orchestrator/lease.go](../Colab/internal/orchestrator/lease.go) | `[MESURÉ]` Reprise `--resume` bit-exacte, arrêt propre `<= 6 s` WSL2, `<= 35 s` Colab et `< 3 s` `CTRL_CLOSE_EVENT`, `0` processus zombie, `0 o` résiduel `.fibc`/`.lucc`/spill/checkpoint hors opt-in. | `OBJ-04`, `REQ-06`, `REQ-08`, `NFR-002`, `NFR-003`, `THR-09`, `THR-10` | Mainteneur / CI |
| `TST-09` | **Validation frontend (Vitest), E2E Playwright `Cockpit` & vérificateur WASM hors-ligne** | `tsc --noEmit`, ESLint (`0` `EventSource`, `0` `style={...}`), Vitest (`8` fichiers, `54` tests), **`10` scénarios Playwright E2E** sériels sur le vrai binaire `cockpit.exe -tags embed_web` (CSP, `403`, `400` Colab/SSH, Studio `BigInt 2.5e18` + SSE universel, checkpoints OOC + `MerkleProofTree`, `fib_94.fibc` & `lucas_93.lucc`, mode `pair` `TitanCert v1.2`, ticket `30s`, `dark`/`high-contrast` zéro-FOUC), + harnais WASM `scripts/test-wasm-verifier.{sh,ps1}` (`titancert.wasm` `5 432 862 o` / `1 503 803 o` gzip, `tsc --noEmit --checkJs`, **`5` scénarios Playwright** hors-ligne). | Windows 11 (`Node v26.15.1`, `pnpm 11.10.0`, Edge/Chrome/Chromium) et CI `cockpit-gate` + `wasm-verifier-gate` (`ubuntu-latest`/`windows-latest`) ; `0 CU / 0 USD`, stub `fibcolab`. | [Cockpit/web/vitest.config.ts](../Cockpit/web/vitest.config.ts), [Cockpit/web/playwright.config.ts](../Cockpit/web/playwright.config.ts), [Cockpit/web/e2e/cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts), [scripts/test-wasm-verifier.ps1](../scripts/test-wasm-verifier.ps1), [scripts/wasm-verifier-e2e/verifier.spec.mjs](../scripts/wasm-verifier-e2e/verifier.spec.mjs) | `[MESURÉ]` Vitest **`54/54`** (`94,72 %` lignes, `94,71 %` statements, `94,06 %` fonctions, `83,51 %` branches) ; Playwright `Cockpit` **`10/10`** (`14,3 s`) & WASM **`5/5`** (`6,2 s`) : `0` requête externe, `0` erreur console, `0` `EventSource`, `0` style inline, `0` débordement horizontal. | `OBJ-06`, `REQ-09`, `REQ-10`, `REQ-11`, `NFR-008`, `INT-01`..`INT-03`, `THR-01`, `THR-06`, `POC-04` | Mainteneur / CI |
| `TST-10` | **CI GitHub Actions (13 jobs + `release.yml`), vérificateur WASM et fumées distantes opt-in** | Intégration continue multi-OS & multi-arch (`ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest` : `cpu-gate`, `cpu-gmp`, `cpu-cross-build`, `cpu-arm64`, `cpu-docker` multi-arch, `cpu-fuzz`, `gpu-go/native`, `gpu-native-arm64`, `colab-gate`, `cockpit-gate`, `interop-fibc`, `wasm-verifier-gate`), dry-run `release.yml` (double build reproductible `fibcalc`, `4` SBOM CycloneDX 1.5, SLSA v1 Build L2) à `0 CU / 0 USD`, complétée par les fumées réelles opt-in `FIBCOLAB_LIVE_CU=1` (`remote_smoke_optin.sh`) et `FIBCOLAB_LIVE_SSH=1` (`ssh_smoke_optin.sh`, `exit 2` sinon). | GitHub Actions (`0 CU / 0 USD`) et poste WSL2 avec ADC Google Cloud / clé SSH pour les fumées opt-in explicites. | [ci.yml](../.github/workflows/ci.yml), [release.yml](../.github/workflows/release.yml), [Colab/scripts/remote_smoke_optin.sh](../Colab/scripts/remote_smoke_optin.sh), [Colab/scripts/ssh_smoke_optin.sh](../Colab/scripts/ssh_smoke_optin.sh), [Colab/README.md](../Colab/README.md) | `[MESURÉ]` 13/13 jobs CI + `scripts/test-wasm-verifier.{sh,ps1}` verts à `0 CU / 0 USD` ; double build `fibcalc` identique ; fumée Colab opt-in plafonnée `<= 0,35 CU` (mesurée `0,03–0,04 CU`), `CERT_COMPARE: MATCH`, `0` session résiduelle. | `OBJ-03`, `REQ-08`, `REQ-12`, `NFR-005`, `NFR-009`, `INT-08`, `THR-04`, `D-PGM-15`, `D-PGM-16` | Mainteneur (`agbruneau`) |

#### Synthèse de la couverture mesurée par module `[MESURÉ]` (`2026-12-28`, `go1.27.5`)

| Module | Couverture Go globale (seuil) | Paquets critiques `>= 95,0 %` | Couverture native / Web / portabilité | Coût des portes auto |
|---|---|---|---|---|
| **`CPU/`** | **`92,0 %`** Win & WSL2 (seuil `>= 90,0 %`) | `fibc` **`96,5 %`**, `oracle` **`95,7 %`** (`bigfft` `94,4 %`) | `-tags gmp`/`-tags purego` `-race`, `GOARCH=386` **`24/24`** PASS, `7/7` fuzzers (`6,11M` exéc.) | `0 CU / 0 USD` |
| **`GPU/`** | **`93,5 %`** Win / **`93,7 %`** WSL2 (seuil strict `> 90,0 %`) | `fibc` **`96,1 %`**, `oracle` **`95,4–95,5 %`** (`cmd/titancert-wasm` `91,6 %`) | C++20 `gcov` **`93,60 %`** (`50/50` ASan, `9/9` TSan), CUDA host **`91,48 %`** (`0` sanitizer), `3/3` fuzzers (`11,8M` exéc.), WASM Playwright **`5/5`** | `0 CU / 0 USD` |
| **`Colab/`** | **`91,4 %`** Win & WSL2 (seuil strict `> 90,0 %`) | `budget` **`98,8 %`**, `remoteprobe` **`99,7 %`** | `109/109` Linux (`108 PASS / 1 SKIP` Win), `py_compile` sur [remote_agent.py](../Colab/internal/colabcli/embedded/remote_agent.py) (`523` lignes) | `0 CU / 0 USD` |
| **`Cockpit/`** | **`91,6 %`** Win / **`91,5 %`** WSL2 (seuil strict `> 90,0 %`) | `domain` **`99,0 %`**, `artifacts` **`95,4 %`**, `scheduler` **`96,3 %`** | Vitest **`54/54`** (**`94,72 %`** lignes / `94,71 %` stmts), Playwright **`10/10`** (`14,3 s`), `py_compile` [wsl_supervisor.py](../Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`201` lignes) | `0 CU / 0 USD` |

---

### 5.3 Évolution des formats et reprise de données

Le profil actif étant **GREENFIELD**, la plateforme ne réalise aucune migration de base de données patrimoniale ni transfert physique de parc serveur. Les enjeux de reprise et d'évolution de données portent exclusivement sur la **compatibilité ascendante des formats canoniques**, la **reprise de calculs Out-of-Core** et la **continuité de l'état local** (`ADR-003`, `ADR-004`, `ADR-006`).

| Contrat / Magasin | Version courante et compatibilité | Objets et volumétrie typique | Règles d'évolution, nettoyage et migration | Sécurité et intégrité | Réconciliation et critères d'acceptation | Preuve liée |
|---|---|---|---|---|---|---|
| **Trames binaires `FIBC` & `LUCC`** | `version = 1` (`24 + 8L` o, *little-endian*, `MaxBitlen = 2^61` ; `FIBC` `bitlen == 0 <=> n == 0`, `LUCC` `bitlen >= 1`, flux bi-trame `pair`) | De `24 o` (`F(0)`) / `32 o` (`L(0)`) à `8,08 GiB` (`F(100B)`) ou `40,41 GiB` (`F(500B)`), mono-, multi-trames ou `pair` (opt-in `D-08`). | Champs `FIBC` v1 strictement immuables ; `LUCC` v1 ajouté en `J6` avec domaine disjoint ; toute évolution majeure incrémente `version` et conserve le lecteur `v1` ; rejet *fail-closed* des octets résiduels ou `bitlen` incohérent. | `fibc_sha256` / `lucc_sha256`, `boundary_sha256` / `lucas_boundary_sha256`, Merkle RFC 6962 `16 MiB`, publication atomique `.tmp` -> `os.Rename`. | Validation croisée `fibcalc` / `fibtitan` sur **`38` vecteurs dorés** (`26` CPU + `12` GPU) et `scripts/test-interop.{sh,ps1}` (`9/9`, `64/64` SHA-256). | `ADR-003`, `TST-03` |
| **Attestation `TitanCert`** | `titancert-v1` (lu), `titancert-v1.1` (défaut `fib`, `<= 4 096 o`) et `titancert-v1.2` (`lucas` `<= 4 096 o` / `pair` `<= 6 144 o`) | `~1,9–2,1 KiB` (`v1.1`) à `<= 6 KiB` (`v1.2 pair`) dans `certs/` (`Cockpit`) ou sortie `--cert-out`. | Lecture tolérant `v1`, `v1.1` et `v1.2` ; séparation stricte des domaines `"FIBTITAN-CERT-V1"`, `"FIBTITAN-CERT-V1.1"` et `"FIBTITAN-CERT-V1.2"` ainsi que des clés JSON `fib`/`lucas` ; champs optionnels Merkle et Ed25519 en paires atomiques tout-ou-rien ; `DisallowUnknownFields`. | `cert_sha256`, défis `16..32` premiers 63b, identité de Pell (`lucas_identity_ok`), signature Ed25519 `"FIBTITAN-SIG-V1"` (`v1.1`+`v1.2`, clé `0600`). | `CompareCerts: MATCH` entre moteurs ; distinction non ambiguë `VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF` ; `3` témoins `PROTO-04` (`exit 3`) et vérificateur WASM `5/5`. | `ADR-004`, `TST-03`, `TST-07`, `TST-09` |
| **Checkpoint OOC (`R3`)** | `fibtitan-ckpt-v1` (`checkpoint.json` `<= 8 192 o` + `state_a.fibc` + `state_b.fibc`) | Deux trames d'état intermédiaire $F(m), F(m+1)$ en cours de calcul `R3`, purgées en fin de run (`D-08`) sauf `--keep-checkpoints`. | Reprise strictement conditionnée à `state_repr == "pair_F_Fp1"` ; rejet immédiat si manifeste altéré ou lien symbolique détecté (`O_NOFOLLOW` / `os.OpenRoot`). | `manifest_sha256` (`"FIBTITAN-CKPT-V1"`), témoins `M1`/`M2`, Cassini, signature Ed25519 dédiée `"FIBTITAN-CKPT-SIG-V1"`. | Reprise `--resume` vérifiée bit-identique à un calcul continu dans [m2_ooc_test.go](../GPU/contracts/m2_ooc_test.go). | `ADR-006`, `TST-08`, `MET-09` |
| **Profil calibration CPU** | `ProfileVersion = 5` (`.fibcalc_calibration.json` dans le dossier utilisateur) | `< 4 KiB` JSON (seuils calibrés, `NumCPU`, `GOARCH`, `WordSize`, `CPUHeuristicKey`). | Invalidé automatiquement si version `!= 5` (ex. migration depuis `v4`), changement matériel ou expiration `FIBCALC_PROFILE_MAX_AGE = 168h` ; recalibration sûre sans perte de service. | Validation stricte des bornes et priorité constante `CLI > env > profil v5 > heuristiques`. | Tests unitaires `internal/calibration` et non-régression [CPU/docs/CALIBRATION.md](../CPU/docs/CALIBRATION.md). | `TST-01`, `TST-06` |
| **Historique `jobs.jsonl`** | Schéma JSONL v1 (`Cockpit`, champs `uint64` encodés en chaînes décimales) | Max `5 000` entrées ou `20 MiB` actifs + archive rotative `jobs.jsonl.1`. | Persiste uniquement `job_kind == "compute"` ; rotation atomique conservant la moitié récente via fichier temporaire + `os.Rename` ; export JSON et CSV RFC 4180 sans troncature `BigInt`. | Ouverture confinée `os.OpenRoot`, `O_APPEND` + `fsync` sous `sync.RWMutex`. | Tests `internal/store` (`TST-01`) et vérification E2E export/filtrage (`TST-09`). | `ADR-009`, `TST-01`, `TST-09` |
| **Registre `leases.json`** | Schéma JSON v1 (`FibColab`, `$HOME/.config/fibcolab`, fichier `leases.json`) | `< 16 KiB` (baux `endpoint`, `session_name`, `gpu_tier`, horodatage). | Écriture atomique `.tmp` + `fsync` + `os.Rename` ; réconciliation à chaque `auth-check` et `stop --orphans` contre `colab sessions` (couvre les sessions `[?] <endpoint>`). | Permissions POSIX `0600`, aucun jeton OAuth/ADC stocké dans le fichier. | Tests `internal/colabcli` et `internal/orchestrator` (`FakeClient`) prouvant `0` orphelin non détecté. | `ADR-007`, `TST-01`, `TST-08` |

---

### 5.4 Déploiement et livraison continue

#### Pipeline CI/CD GitHub Actions (`13` jobs à `0 CU / 0 USD`, [ci.yml](../.github/workflows/ci.yml))

Le workflow [ci.yml](../.github/workflows/ci.yml) s'exécute sur chaque `push` et `pull_request` vers `main`, ainsi qu'en mode planifié (`cron` lundi 04:17 UTC pour le fuzzing) et manuel (`workflow_dispatch`). Il impose `permissions: contents: read` (moindre privilège), `concurrency: cancel-in-progress: true`, et **zéro dépense Colab (`0 CU / 0 USD`)** (`CON-02`, `DEP-07`, `CMP-10`).

| # | Job CI (`.github/workflows/ci.yml`) | Runners | Contrôles exécutés | Preuve liée |
|---|---|---|---|---|
| 1 | `cpu-gate` | `ubuntu-latest`, `windows-latest` | [CPU/scripts/check.sh](../CPU/scripts/check.sh) / [CPU/scripts/check.ps1](../CPU/scripts/check.ps1) (`build`, `vet`, `-race`, garde `0 zmm`, `golangci-lint`, couverture `>= 90 %`, `govulncheck`) | `TST-01`, `TST-02`, `TST-07` |
| 2 | `cpu-gmp` | `ubuntu-latest` | Installation `libgmp-dev`, `go test -tags gmp -race` et benchmark de comparaison vs GMP | `TST-01`, `TST-06` |
| 3 | `cpu-cross-build` | `ubuntu-latest` | Compilation croisée + `go vet` sur `386`, `arm`, `arm64`, `windows`, `darwin` et `-tags purego` | `TST-01`, `NFR-005` |
| 4 | `cpu-arm64` | `ubuntu-24.04-arm` | `go build`/`vet`, `go test -race` sur noyaux ASM `arm64` (`arith_arm64.s`, `ntt_kernels_arm64.s`), `-tags purego -race` et parité binaire/sci/`TitanCert` jusqu'à `F(10M)` | `TST-01`, `TST-03`, `NFR-005` |
| 5 | `cpu-docker` | `ubuntu-latest` | Vérification `0` `apt-get`, `BUILD_DATE` déterministe (`SOURCE_DATE_EPOCH`), build Docker Buildx multi-arch `linux/amd64,linux/arm64` [CPU/Dockerfile](../CPU/Dockerfile) (`distroless` `nonroot:nonroot`), contrôle `--version` et smoke test | `TST-10`, `DEP-07`, `STR-02` |
| 6 | `cpu-fuzz` | `ubuntu-latest` | Exécution hebdomadaire / manuelle des `7` cibles fuzz `CPU/` (`120 s` chacune) | `TST-05` |
| 7 | `gpu-go-gate` | `ubuntu-latest`, `windows-latest` | [GPU/scripts/check.sh](../GPU/scripts/check.sh) / [GPU/scripts/check.ps1](../GPU/scripts/check.ps1) (`0-dep`, DAG `11/13/4`, `cmd/titancert-wasm` `-race`, `> 90 %` global, `>= 95 %` `fibc`/`oracle`, `12` vecteurs dorés `6 .fibc` + `6 .lucc`) | `TST-01`, `TST-02`, `TST-03` |
| 8 | `gpu-native-gate` | `ubuntu-latest` | C++20 `fibtitan-cpu` (ASan/UBSan dont `simulate_io_uring_eperm`, TSan, `gcov > 90 %`, `0` `zmm`, `readelf -d` incluant `libaio.so`) + CUDA host tests et `gcov` | `TST-04` |
| 9 | `gpu-native-arm64` | `ubuntu-24.04-arm` | `make build-cpu` (`-march=armv8.2-a`, `readelf -d` `0` lib interdite), ASan/UBSan (`ARMv8.2 +crypto`, `DirectPreadPoolEngine`), TSan (`setarch "$(uname -m)" -R`), `gcov > 90 %`, tests Go `GPU/` `-race`, `12` vecteurs et `doctor --json` (`io_backend_mode`) | `TST-01`, `TST-04`, `NFR-005` |
| 10 | `colab-gate` | `ubuntu-latest`, `windows-latest` | [Colab/scripts/check.sh](../Colab/scripts/check.sh) / [Colab/scripts/check.ps1](../Colab/scripts/check.ps1) (`0-dep`, `0 CU / 0 USD`, `> 90 %` global, `>= 95 %` `budget`/`remoteprobe`) | `TST-01`, `TST-02`, `TST-07` |
| 11 | `cockpit-gate` | `ubuntu-latest`, `windows-latest` | Node `22`, `pnpm 11.10.0`, Vitest (`54/54`), `vite build`, `go build -tags embed_web`, Playwright Chromium `10/10` (`0 CU / 0 USD`) | `TST-01`, `TST-07`, `TST-09` |
| 12 | `interop-fibc` | `ubuntu-latest`, `windows-latest` | Sync 4 voies `tools.env`, liens Markdown racine, `verify_docs.go` (`--self-test` `6/6`) et suite croisée [scripts/test-interop.sh](../scripts/test-interop.sh) / [scripts/test-interop.ps1](../scripts/test-interop.ps1) (`FIBC` v1, `LUCC` v1, `pair`, `TitanCert v1.1/v1.2`) | `TST-02`, `TST-03`, `TST-10` |
| 13 | `wasm-verifier-gate` | `ubuntu-latest` | `GOOS=js GOARCH=wasm go vet ./cmd/titancert-wasm` et `scripts/test-wasm-verifier.sh` (`make -C GPU build-wasm` → `GPU/build/verifier/`, `tsc --noEmit --checkJs`, Playwright Chromium hors-ligne `0` requête externe, `0` erreur console, `0 CU / 0 USD`) | `TST-02`, `TST-09`, `TST-10`, `D-PGM-16` |

#### Distribution reproductible SLSA v1 Build L2, SBOM CycloneDX 1.5 et vérificateur public WASM

- **Chaîne de release automatisée ([`.github/workflows/release.yml`](../.github/workflows/release.yml))** : déclenchée uniquement sur tags SemVer stables `v[0-9]+.[0-9]+.[0-9]+` (exclusion explicite des pré-versions `-*` par `!v*-*`, `!contains(github.ref_name, '-')` et garde regex `^v[0-9]+\.[0-9]+\.[0-9]+$`) ou en **dry-run** sans publication via `workflow_dispatch`. Applique `SEC-P6-01` (**100 % des actions tierces épinglées par SHA complet de 40 caractères**, `permissions: contents: read` par défaut, escalade `contents: write` / `id-token: write` / `attestations: write` confinée au seul job `publish-and-attest`).
- **Reproductibilité binaire, SBOM et notices de licence (`SEC-P6-04`)** : horodatage déterministe dérivé de `SOURCE_DATE_EPOCH=$(git log -1 --pretty=%ct)`, double compilation indépendante bloquante de `fibcalc` (`SHA-256 A == SHA-256 B`, `-pgo=auto -trimpath -buildvcs=false`), matrice d'archives complète incluant [`LICENSE`](../LICENSE) et [`NOTICE`](../NOTICE) (`fibcalc` 4 cibles, `fibtitan` 3 cibles, `fibtitan-cpu` natif `linux/amd64` + `linux/arm64`, `fibcolab` 2 cibles, `cockpit -tags embed_web` 2 cibles, `titancert-verifier-web.tar.gz`), `SHA256SUMS.txt`, `4` **SBOM CycloneDX 1.5 JSON** (`sbom-{cpu,gpu,colab,cockpit}.cdx.json`) et **attestations de provenance SLSA v1 Build L2** via `actions/attest-build-provenance` vérifiables publiquement par `gh attestation verify <archive> --repo agbruneau/Fibonacci`.
- **Vérificateur public autonome WebAssembly (`GPU/cmd/titancert-wasm` & `GPU/web/verifier/`)** : découpé en `verifier.go` (sans contrainte de build, testé `-race`), `main_wasm.go` (`js && wasm`) et `main_stub.go` (`!(js && wasm)`) pour préserver la bijection multi-OS **`11` paquets / `13` arêtes / `4` feuilles pures** dans `GPU/internal/arch_test.go` (`D-PGM-16`), compilé vers `GPU/build/verifier/titancert.wasm` avec zéro `package.json` dans `GPU/`. Le portail statique ES2022 `// @ts-check` (palette Black Dark Orange Brûlé `dark`/`high-contrast`, CSP stricte `'wasm-unsafe-eval'`, `0` CDN, `0` cookie, `0` requête externe) vérifie `TitanCert v1/v1.1/v1.2`, `CompareCerts`, Ed25519 et les trames `.fibc`/`.lucc` en streaming `File.slice()` `16 MiB` ($O(1)$ RAM).

#### Livraison des artefacts et chaîne de build locale reproductible

- **Porte monorepo locale (8 étapes + cible WASM)** : `make check` ([Makefile](../Makefile)), [scripts/check.sh](../scripts/check.sh) ou [scripts/check.ps1](../scripts/check.ps1) enchaînent : (1) sync `tools.env`, (2) liens Markdown racine, (3) `verify_docs.go` (`--self-test` `6/6`), (4) `CPU/`, (5) `GPU/`, (6) `Colab/` (`0 CU / 0 USD`), (7) `Cockpit/` (`0 CU / 0 USD` ; bascule `--go-only` sous WSL2 sans Node `>= 22` Linux natif, voir `ISS-05`), (8) `test-interop` ; la cible racine `make test-wasm-verifier` (`scripts/test-wasm-verifier.{sh,ps1}`) valide `titancert-wasm` + `tsc --checkJs` + Playwright E2E hors-ligne (`5/5`).
- **Empaquetage binaire autonome `FibCockpit`** : `pnpm --dir web build` génère les assets minifiés (`sourcemap: false`, `cssCodeSplit: false`, `es2023`) embarqués via `//go:embed all:dist` par `go build -tags embed_web` (`ADR-008`). En développement pur Go, `embed_dev.go` (`!embed_web`) permet de compiler et tester sans chaîne Node.
- **9 cibles de build local liste blanche (`Cockpit`)** : `POST /api/v1/build/{target}` ([Cockpit/internal/discovery/discovery.go](../Cockpit/internal/discovery/discovery.go)) reconstruit localement sans shell `cpu-win`, `cpu-wsl`, `cpu-gmp`, `gpu-win`, `gpu-wsl`, `gpu-cpu`, `gpu-cuda`, `colab-win` et `colab-wsl` sous verrou exclusif `engineBuildMu.Lock` (prévenant tout verrouillage `.exe` sous Windows, `THR-10`).
- **Livraison conteneurisée (`CPU/`) et packaging Colab (`Colab/`)** :
  - [CPU/Dockerfile](../CPU/Dockerfile) fige `FROM --platform=$BUILDPLATFORM golang:1.26-bookworm` et `gcr.io/distroless/base-debian12` par digests d'index OCI multi-arch SHA-256 (`0` `apt-get`, `CGO_ENABLED=0`, `-pgo=auto -trimpath -buildvcs=false`, `SOURCE_DATE_EPOCH`, garde `STR-02` `Makefile`↔`Dockerfile`, `USER nonroot:nonroot`, copie `LICENSE` et `NOTICE`).
  - [Colab/internal/bundle/bundle.go](../Colab/internal/bundle/bundle.go) produit à `0 CU` des binaires `linux/{amd64,arm64}` (`CGO_ENABLED=0`) et une archive `engines.tar.gz` bit-déterministe (`ModTime = 0`, `OS = 255`) mise en cache sur la VM distante sous `/content/fibcolab/cache/<sha16>/` ou `<work_dir>/cache/<sha16>/` puis compilée nativement (`make -C engines/cuda remote-build` avec `-arch=native`).
- **Stratégie de promotion et KPIs de livraison** : livraison locale immuable par recompilation propre depuis Git (`build/` non versionné) et releases binaires attestées SLSA v1 Build L2 sur tags SemVer stables ; KPIs suivis dans `MET-08` (succès 13/13 jobs CI + `release.yml`, couverture `> 90 %`/`>= 95 %`, `0` CVE, `0` lien brisé, reproductibilité binaire `fibcalc`).

---

### 5.5 Transition, coexistence multi-moteurs et bascule de versions

En régime **GREENFIELD**, aucune application patrimoniale n'est à migrer. La transition opérationnelle couvre trois axes maîtrisés : (1) la **coexistence permanente des 4 moteurs** sous un contrat commun, (2) l'**escalade progressive de régimes** (`R0` -> `R1` -> `R2` -> `R3` OOC, Profil disque A -> Profil B, local `0 CU` -> Colab opt-in), et (3) la **bascule et le retour arrière (*rollback*)** lors des mises à niveau de binaires ou de compilateurs.

| Paramètre de transition | Décision et procédure appliquée dans `Fib` `[VÉRIFIÉ]` |
|---|---|
| **Approche de transition et coexistence** | Coexistence permanente en boîte noire (`ADR-001`) : `fibcalc`, `fibtitan` (`inproc`/`cpu`/`cuda`) et `fibcolab` cohabitent sans import partagé et peuvent calculer le même $N$ en parallèle dans `#studio` pour certification croisée multi-moteurs (`REQ-04`, `REQ-05`, `REQ-08`). |
| **Source faisant autorité par domaine** | L'exactitude mathématique et la parité sont arbitrées par les contrats canoniques `FIBC` v1 / `LUCC` v1 + `TitanCert v1.1/v1.2` + `CompareCerts` (`OBJ-01`) ; l'état des jobs locaux par `jobs.jsonl` ; l'état des baux Colab par le recoupement `colab sessions` + `leases.json`. |
| **Escalade de régimes et bascule matérielle** | Sélection automatique `auto` (`R0` `<= 93` -> `R1` `<= 50M` -> `R2` feuille unique NTT -> `R3` OOC Toom/`SB2x2`/`SB3x3`), bascule `CPU/` Fermat -> NTT à `192M` mots et Direct -> Compact si `0 < --memory-limit < 48 GiB` (`ADR-005`) ; passage Profil disque A (`~412 GiB` `C:`) vers Profil B (`>= 515 GiB` libres sur NVMe dédié) entièrement piloté par `--spill-dir` sans recompilation. |
| **Critères Go / No-Go avant promotion sur `main`** | 13/13 jobs CI verts (`TST-10`), `scripts/test-interop.sh` et `scripts/test-interop.ps1` verts (`TST-03`), `scripts/test-wasm-verifier.{sh,ps1}` verts (`D-PGM-16`), `0` régression `benchstat > 5 %` sur `CPU/` (`TST-06`), `0` spill PTX et `0` erreur `compute-sanitizer` (`TST-04`), `0` CVE `govulncheck` (`TST-07`), autorité Go/No-Go exercée par le mainteneur (`agbruneau`). |
| **Déclencheurs et procédures de *rollback*** | **Code/binaire** : `git revert` + recompilation propre via `make build` ou `POST /api/v1/build/{target}` sous `engineBuildMu.Lock`. **Exécution CUDA Colab** : échec de l'auto-test `F(1M)` `cuda` vs `inproc` déclenche un rejet *fail-closed* ou un repli contrôlé `--fallback-cpu` (`EF-COL-04`). **Indisponibilité GPU Colab (`HTTP 400/503`)** : repli descendant `--fallback-tier` (`H100 -> G4 -> A100 -> L4 -> T4 -> none`, jamais d'upgrade coûteux, `ADR-007`). |
| **Artefacts produits post-bascule en cas de *rollback*** | Les certificats `TitanCert v1.1/v1.2` (`certs/`), l'historique `jobs.jsonl` et les exports `.fibc`/`.lucc` opt-in demeurent lisibles et vérifiables après retour à une version antérieure grâce à la stabilité binaire `FIBC`/`LUCC` v1 et JSON `TitanCert` (`§5.3`) ; tout checkpoint OOC en cours reste validable par `manifest_sha256` et purgé proprement si incompatible. |

---

### 5.6 Transfert opérationnel

La plateforme `Fib` est opérée en mode poste de travail local autonome et projet open-source (licence Apache-2.0) sous la propriété directe du mainteneur principal (`agbruneau`). Le transfert vers l'exploitation quotidienne s'appuie sur la documentation auto-portante versionnée dans chaque module (`README.md`, `docs/`) et sur les commandes de diagnostic embarquées (`fibtitan doctor`, `fibtitan plan`, `fibcolab auth-check`, `fibcolab plan`, vue `#dashboard` de `FibCockpit`).

- **Stabilisation validée** : les quatre modules ont franchi l'intégralité du programme `v2.0.0` (`J1`–`J7`) et la campagne de validation complète pré-push (`CPU` `92,0 %` + `F(100B)` + `GOARCH=386` `24/24` + `7/7` fuzzers, `GPU` `93,5–93,7 %` + `F(500B)` OOC + C++20 `50/50`/`9/9` + CUDA `compute-sanitizer` `0` erreur + `3/3` fuzzers + WASM `5/5`, `Colab` `91,4 %` `109/109` + `F(10B)` 3 voies + `--provider ssh`, `Cockpit` `FibCockpit v1.3` `91,5–91,6 %` + Vitest `54/54` + Playwright `10/10` à `0 CU / 0 USD`, interop `9/9`). La seule période de validation demeurant ouverte concerne les tirs matériels opt-in de la campagne OOC longue Profil A/B `F(1T)..F(4,39T)` (`ISS-01`, `ISS-02`).

#### Liste de contrôle de préparation opérationnelle (`Operational Readiness` — 10 volets)

- [x] **1. Propriété et soutien** : propriétaire unique nommé (`agbruneau`), dépôts et licences (`LICENSE`, `NOTICE`) alignés, processus de contribution documenté dans [CPU/CONTRIBUTING.md](../CPU/CONTRIBUTING.md).
- [x] **2. Surveillance et journalisation** : diagnostics `0 CU` (`doctor`, `auth-check`, `GET /api/v1/health`), streaming SSE `fetch()` (`5` événements), journaux bornés (`256 KiB`), `jobs.jsonl` et `leases.json` actifs (`MET-01`..`MET-10`).
- [x] **3. Alertes et garde-fous proactifs** : rejets *fail-closed* RAM/VRAM/disque/FS/CU (`exit 2`/`4`), bannières d'orphelins `role="alert"` dans `FibCockpit`, alerte `D-08` et seuils `benchstat <= 5 %`.
- [x] **4. Communication d'incident** : codes de sortie normalisés (`ARC-07` `{0,2,3,4,5}`, `CPU` `{0,1,2,3,4,130}`), erreurs structurées JSON et suivi via GitHub Issues.
- [x] **5. Opérations courantes** : `9` builds locaux liste blanche Cockpit, portes `scripts/check.sh` / `scripts/check.ps1`, `Makefile` et procédure de recompilation/rollback vérifiés (`TST-01`, `TST-09`).
- [ ] **6. Capacité extrême (campagne `1T+`)** : capacités `<= 500B` vérifiées en direct (`POC-01`..`POC-03`) ; paliers `F(1T)..F(4,39T)` et restitution `VHDX_Phys_apres` encore `[PROJETÉ]` (`ISS-01`, `ISS-02`).
- [x] **7. Reprise** : checkpoints `fibtitan-ckpt-v1` + `--resume` vérifiés (`TST-08`), reconnexion SSE `Last-Event-ID` testée, `fibcolab stop --orphans` validé.
- [x] **8. Sécurité et conformité** : `SEC-CKP-01..05`, `SEC-EXEC-01`, `EF-CKP-08`, `os.OpenRoot`, `0` CVE `govulncheck`, `0` requête externe Playwright vérifiés (`TST-07`, `TST-09`).
- [x] **9. Soutien externe et dépendances** : outils Go épinglés `tools.env`, `pnpm-lock.yaml` verrouillé, dépendance Colab strictement opt-in (`0 CU` local) et réversible (`§7.4`).
- [x] **10. Préparation documentaire** : `README.md`, `NOTICE`, les `20` ADRs locales (`18` CPU + `2` GPU) et le présent SAD `v2.0.0` sont alignés et verrouillés par `scripts/verify_docs.go` (`6/6`) et `MarkdownLinksValid` (`ISS-03c`, `ISS-04c` et `ISS-05b` clos ; seules les campagnes matérielles `ISS-01`/`ISS-02` et les points externes `ISS-03a`/`b`, `ISS-05a` restent suivis).

---

### 5.7 Mise hors service applicative et purge des ressources éphémères

Dans `Fib`, le cycle de retrait s'applique selon deux horizons : (1) la **purge déterministe immédiate des ressources éphémères** à la fin de chaque calcul (garantie `D-08` et politique `0` orphelin Colab, `ADR-006`, `ADR-007`), et (2) la **mise hors service contrôlée de composants ou d'artefacts obsolètes** selon des critères stricts de vérification technique.

| Actif ou ressource visé | Propriétaire | Fréquence / Échéancier | Dépendances vérifiées | Rétention et archivage | Révocation et élimination sécurisée | Statut |
|---|---|---|---|---|---|---|
| **Spill OOC local et WSL2** (`/var/tmp/fibcockpit/spill/<job_id>`, `SlabFile`) | `GPU/` et `Cockpit/` (`CMP-04`, `CMP-08`) | À chaque fin de job, erreur, timeout ou signal | Aucune dépendance après calcul `sci`/`TitanCert` | `0 o` persistant par défaut (`D-08`) | `FALLOC_FL_PUNCH_HOLE` en vol, `emergency_cleanup_signal_safe()`, `wsl_supervisor.py` `--cleanup-dir` sous `/var/tmp/fibcockpit/` | Actif `[VÉRIFIÉ]` |
| **Checkpoints OOC `fibtitan-ckpt-v1`** | `GPU/` et `Cockpit/` (`CMP-03`, `CMP-07`) | Fin de calcul réussi (sauf `--keep-checkpoints`) | Vérifié inutile dès émission du `TitanCert` final | Purgé par défaut ; opt-in sur échec pour `--resume` | Suppression atomique `RemoveAll` confinée `os.OpenRoot` / `wsl_supervisor.py` | Actif `[VÉRIFIÉ]` |
| **Sessions VM Colab / SSH et secrets `/dev/shm`** | `Colab/` (`CMP-05`, `SessionLease`) | Fin de `probe`/`run`/`cross-verify`/`campaign`, `CTRL_BREAK_EVENT` ou arrêt Cockpit | Aucun autre job distant concurrent (`colabSem`) | Journal `leases.json` apuré ; notebook exportable via `--export-notebook` | Écrasement zéros + `unlink` `/dev/shm/fibcolab-<id>` (`0600`), purge `/tmp/fibcolab-<id>` / `<work_dir>/<run_id>`, `StopSession` (`3` retries `1s/3s/7s`) + `stop --orphans`/`--all` ; sous `--provider ssh`, notice explicite de résiliation manuelle fournisseur | Actif `[VÉRIFIÉ]` |
| **Tickets de téléchargement `Cockpit`** | `Cockpit/` (`CMP-02`, `CMP-03`) | À la première consommation ou expiration `30 s` | Téléchargement ponctuel `INT-03` | Aucune persistance disque (mémoire uniquement) | Suppression atomique `delete(m.tickets, token)` à l'usage ; rejeu rejeté `401` | Actif `[VÉRIFIÉ]` |
| **Composants et artefacts retirés : `DynamicThresholdManager`, ancien `scan.go` (`bigfft`), tags `rewrite/*`, plans/audits archivés (`PLAN.md`, `PRD.md`, `CPU/Audit.md`, `Colab/coverage_local`)** | Mainteneur (`agbruneau`) | Retirés (`2026-07` à `2026-12`) | Remplacés par `internal/calibration` v5, `arch_test.go`, `README.md` et SAD `v2.0.0` | Historique Git conservé | Suppression code mort, 18 tags obsolètes et fichiers de travail/plans archivés ; zéro lien cassé vérifié (`verify_docs.go` `6/6`) et `.gitignore` durcis | Retiré `[VÉRIFIÉ]` |
| **Profil GPU Colab ou version binaire dépréciée (futur)** | Mainteneur (`agbruneau`) | À la dépréciation fournisseur ou majeure `SemVer` | Audit des usages dans `probe.go`, `budget.go`, `validators.ts`, tests | Certificats historiques `TitanCert v1.1/v1.2` préservés | Retrait de la liste blanche, mise à jour tests + SAD, révocation ADC si fin de compte Colab | Planifié selon évolution |

#### Porte de validation avant retrait définitif d'un composant

- [x] Acceptation explicite du composant de remplacement par le mainteneur (`agbruneau`).
- [x] Vérification de parité cryptographique (`TST-03`) et absence de régression `benchstat` (`TST-06`).
- [x] Mise à jour des tables DAG `arch_test.go`, des invariants `invariants_test.go` et des 13 jobs CI (`TST-02`, `TST-10`).
- [x] Purge des références mortes vérifiée par `MarkdownLinksValid` (`0` lien brisé).
- [x] Révocation des accès externes (ADC Google Cloud) et suppression des fichiers temporaires/clés si retrait complet d'environnement.

---

### 5.8 Gouvernance de livraison et alignement SDLC et AI-DLC

La plateforme `Fib` est **100 % déterministe au runtime** (zéro modèle de langage, zéro *prompt*, zéro RAG, zéro outil MCP/A2A et zéro agent exécuté par `fibcalc`, `fibtitan`, `fibcolab` ou `cockpit.exe`). En conséquence, le bloc conditionnel *Release Manifest* IA runtime du gabarit est **élagué (`N/A`)**.

En revanche, l'**AI-DLC** (*AI-Driven Development Life Cycle*) est employé de manière encadrée pour accélérer les audits de code, l'analyse de performance, la détection d'écarts documentaires et la rédaction du présent SAD, **sans jamais transférer l'imputabilité** : toute sortie assistée par IA est traitée comme hypothèse jusqu'à validation par les portes déterministes du dépôt (`TST-01`..`TST-10`) et approbation humaine finale (`→ Voir §8.2`).

| Domaine de livraison | SDLC traditionnel (référence) | AI-DLC (référence) | Activités assistées par IA sur `Fib` | Artefacts générés exigeant approbation humaine | Preuves déterministes requises | Propriétaire humain final |
|---|---|---|---|---|---|---|
| **Exécution principale** | L'ingénieur conduit l'analyse, la conception, le codage, les tests et la documentation. | L'IA prépare plans, audits et ébauches ; l'humain fournit le cadre, vérifie les faits et tranche. | AI-DLC hybride sur audits, plans d'exécution et rédaction documentaire ; exécution des calculs 100 % déterministe sans IA. | Plans de jalons (`PLAN.md` archivé dans l'historique Git), décisions d'audit, SAD. | Portes `scripts/check.sh` / `scripts/check.ps1`, historique Git. | Mainteneur (`agbruneau`) |
| **Exigences** | Rédaction manuelle des PRD, critères d'acceptation et NFRs. | L'IA structure les exigences, détecte les contradictions et liste les zones d'ombre. | Structuration de `PRD.md` *(archivé dans l'historique Git, consolidant les spécifications historiques `Colab/` et `Cockpit/`)* et cadrage `REQ-01`..`REQ-12` / `NFR-001`..`NFR-009`. | PRD, exigences de sécurité (`SEC-*`) et garde-fous FinOps (`0 CU`). | Traçabilité `REQ`/`NFR` <-> tests et validation mainteneur. | Mainteneur (`agbruneau`) |
| **Architecture** | L'architecte évalue les compromis, rédige les ADRs et produit les vues. | L'IA recense les faits sources, ébauche les vues Mermaid et vérifie la cohérence croisée. | Ébauche structurée du SAD (`D01`..`D14`), extraction des DAGs réels et inventaire des `20` ADRs locales (`18` CPU + `2` GPU). | SAD (`Architecture/Solution Architecture Document - SAD.md`), `ADR-001`..`ADR-010`, modèle `THR-01`..`THR-10`. | Vérification mécanique `scripts/verify_docs.go` (`6/6` + `--self-test`), `scripts/check.{ps1,sh}`, revue indépendante, signature §0.1. | Mainteneur / Architecte (`agbruneau`) |
| **Implantation** | Écriture et revue manuelles du code Go, C++20, CUDA et TypeScript. | L'IA propose des correctifs bornés à partir de plans approuvés ; l'humain contrôle sûreté et lisibilité. | Assistance ponctuelle sur refactorings, durcissements et tests, sous contrainte `0` `//nolint` et `0` `unsafe` non confiné. | Commits et PR sur `CPU/`, `GPU/`, `Colab/`, `Cockpit/`. | `TST-01`, `TST-02`, `TST-04`, `TST-07`, `git diff` revu par humain. | Mainteneur (`agbruneau`) |
| **Tests** | Conception manuelle des tests unitaires, contrats, fuzzers et benchmarks. | L'IA génère des cas limites, témoins négatifs et harnais ; l'humain valide les oracles. | Génération de cas négatifs (`RejectViolations`, `api_test.go`, `cockpit.spec.ts`) et scripts de vérification. | Suites de tests, vecteurs dorés (`GPU/contracts/`, `CPU/`), critères `benchstat`. | Exécution réelle verte (`TST-01`..`TST-10`), `0` contournement. | Mainteneur (`agbruneau`) |
| **Documentation** | Mise à jour manuelle des `README`, `docs/` et notes de version. | L'IA rédige depuis les fichiers sources vérifiés et signale les dérives doc/code. | Rédaction/synchronisation du présent SAD `v2.0.0`, des `README` et clôture des écarts (`ISS-03c`, `ISS-04c`, `ISS-05b`). | SAD, `README.md`, `NOTICE`, `docs/`. | Liens vérifiés sur disque (`scripts/verify_docs.go` `6/6`, `MarkdownLinksValid`), journal HITL `§8.2`. | Mainteneur (`agbruneau`) |
| **Exploitation** | Exécution manuelle des diagnostics, builds et purges selon *runbooks*. | L'IA synthétise les constats d'incidents et recommande des actions ; l'humain exécute les actions critiques. | Assistance au diagnostic d'erreurs CI ou de profilage uniquement ; **aucune action autonome sur Colab (`--yes-spend-cu`) ni purge non supervisée**. | Commandes Colab payantes, changements `tools.env`, campagnes OOC `1T+`. | Logs `doctor`/`auth-check`, solde CU réel (`MET-06`), contrôle `D-08` (`MET-03`). | Mainteneur (`agbruneau`) |

---

## 6. Gestion et exploitation de la solution

### 6.1 Gestion opérationnelle, actifs et configuration

La plateforme `Fib` est exploitée principalement en mode **poste de travail local hors-ligne** (Windows 11 + WSL2 Ubuntu 24.04 + RTX 5080) avec débordement cloud éphémère opt-in vers Google Colab (`ADR-007`, `ADR-008`) et intégration continue GitHub Actions (`DEP-07`).

- **Correctifs (*patching*) et mises à niveau multi-environnements** :
  - **Chaîne Go** : déclaration `go 1.26.1` dans les 4 `go.mod` ; toolchain locale maintenue à `go1.27.5` (`GOTOOLCHAIN=local`) pour garantir `0` CVE stdlib sous `govulncheck@v1.7.0` (`MET-07`).
  - **Outils d'analyse épinglés** : mise à jour atomique et synchronisée sur les 4 fichiers `tools.env` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, + `gosec@v2.30.0` et `benchstat` dans `CPU/`), contrôlée à chaque exécution de [scripts/check.sh](../scripts/check.sh) / [scripts/check.ps1](../scripts/check.ps1).
  - **Dépendances tierces** : confinées à [CPU/go.mod](../CPU/go.mod) (`8` directes + `26` indirectes = `34` dépendances, [CPU/go.sum](../CPU/go.sum) `682` lignes, `DEP-06`), à [Cockpit/web/pnpm-lock.yaml](../Cockpit/web/pnpm-lock.yaml) (`2` dép. prod `react`/`react-dom` `19.3.1`, build/test uniquement, `DEP-05`) et aux digests SHA-256 de [CPU/Dockerfile](../CPU/Dockerfile) (revue manuelle périodique documentée, aucun bot automatique Dependabot/Renovate configuré).
  - **Pilotes système et accélérateurs** : mises à jour WSL2 Ubuntu 24.04 (`g++ 13+`, `libgmp-dev`), NVIDIA CUDA Toolkit (`nvcc 13.0+`) / pilote WDDM Windows 11 et `google-colab-cli >= 0.8.1` vérifiées par `fibtitan doctor` et `fibcolab auth-check` (`0 CU`).
- **Gestion des accès (*Onboarding / Offboarding*)** : outil mono-utilisateur local sans comptes applicatifs ni base d'identités (`ADR-008`). L'accès Colab opt-in repose exclusivement sur Google Cloud ADC (`4` scopes vérifiés par `auth-check`, `ASM-03`) ; la révocation immédiate s'effectue par `gcloud auth application-default revoke` et `fibcolab stop --all`.
- **Inventaire des actifs et configuration (ITAM / CMDB simplifié en code)** : chaque élément de configuration (*CI*) est versionné dans Git (`4` modules Go, `12` en-têtes C++20, `4` fichiers ASM `CPU/`, `2` scripts Python embarqués [`201` + `523` lignes], `9` cibles build Cockpit, `38` vecteurs dorés [`26` CPU + `12` GPU], `20` ADRs locales, `13` jobs CI + `release.yml` SLSA, `4` `tools.env`). Les actifs matériels locaux sont caractérisés par `fibtitan doctor` (CPU 24T, 63,38 GiB RAM, RTX 5080 16 Go, Profil disque A `C:` `~412 GiB` vs Profil B `>= 1 To`, `io_backend_mode`, SMART TBW).
- **Boucle post-lancement (*Ownership & Accountability*)** : chaque campagne d'envergure (`F(10B)`, `F(100B)`, `F(500B)` et future `F(1T+)`) confronte les mesures réelles (`MET-01`..`MET-10`) aux objectifs `OBJ-01`..`OBJ-06` et aux hypothèses `ASM-01`..`ASM-06`, et met à jour les baselines (`bench-baseline.txt`, `README.md`, SAD).

---

### 6.2 Outils de gestion des versions et mises à niveau

| Outil / Mécanisme | Rôle opérationnel (versionnage, build, promotion, *rollback*) | Environnements couverts | Propriétaire |
|---|---|---|---|
| **Git & GitHub (`agbruneau/Fibonacci`)** | Source unique de vérité, historique immuable des commits/ADRs, tags `SemVer`, *rollback* instantané par `git revert` / `git checkout`. | Tous (Dev, WSL2, CI, Releases) | Mainteneur (`agbruneau`) |
| **Makefiles racine et par module** | Cibles normalisées (`build`, `build-win`, `build-dev`, `test`, `check`, `interop`, `clean`) garantissant la reproductibilité cross-OS. | Windows 11, WSL2, Linux CI | Mainteneur (`agbruneau`) |
| **Builds liste blanche `FibCockpit` (`9` cibles)** | Recompilation locale à la demande (`POST /api/v1/build/{target}`) de `CPU/`, `GPU/` et `Colab/` Windows/WSL2 sous verrou exclusif `engineBuildMu.Lock` (`0 CU`, zéro shell, résolution Go `>= 1.26.1` WSL2 via sonde Python `-I`). | Windows 11 + WSL2 | `CMP-03` (`discovery`) |
| **`pnpm --frozen-lockfile` + Vite `8.4.5` + `//go:embed`** | Construction déterministe de la SPA React/TS (`Cockpit/web/`) et fusion dans le binaire unique `cockpit.exe -tags embed_web` (zéro dérive d'assets à l'exécution). | Windows 11, Linux CI | `CMP-01` / `CMP-02` |
| **Empaquetage `Colab/internal/bundle`** | Cross-build parallèle `linux/amd64` et `linux/arm64` (`CGO_ENABLED=0`) + `engines.tar.gz` déterministe avec cache distant indexé par empreinte `<sha16>` et compilation CUDA `-arch=native` + auto-test `F(1M)`. | WSL2 / Windows -> VM Colab / SSH | `CMP-05` (`bundle`) |
| **Docker Buildx ([CPU/Dockerfile](../CPU/Dockerfile))** | Image multi-étages multi-arch reproductible `distroless` épinglée par digest SHA-256 (`0` `apt-get`, `SOURCE_DATE_EPOCH`, `linux/amd64,linux/arm64`, `nonroot:nonroot`, garde `STR-02`) pour distribution portable de `fibcalc`. | Linux / CI `cpu-docker` | `CMP-06` / `CMP-10` |
| **Release SLSA v1 Build L2 ([release.yml](../.github/workflows/release.yml))** | Distribution automatisée sur tags SemVer stables (`vX.Y.Z`) + dry-run `workflow_dispatch` : archives multi-OS/arch (`LICENSE`+`NOTICE`), double build reproductible `fibcalc`, `SHA256SUMS.txt`, `4` SBOM CycloneDX 1.5 JSON, `titancert-verifier-web.tar.gz` et attestations SLSA vérifiables via `gh attestation verify --repo agbruneau/Fibonacci`. | GitHub Actions (`ubuntu-latest`, `ubuntu-24.04-arm`, `0 CU / 0 USD`) | `CMP-10` |

---

### 6.3 Outils de gestion d'infrastructure et d'exploitation locale

L'exploitation repose sur un socle léger `Operations as Code` sans plateforme cloud managée permanente ni agent SaaS externe (`0` télémétrie, `CON-05`). Les 6 piliers opérationnels sont couverts localement :

| Pilier d'exploitation | Outils et primitives retenus `[VÉRIFIÉ]` | Responsable | Garde-fou automatisé |
|---|---|---|---|
| **1. Gouvernance et architecture** | Bijection DAG `arch_test.go` (`4` modules), registre `ADR-001`..`ADR-010`, `20` ADRs locales (`18` CPU + `2` GPU), `scripts/verify_docs.go` (`6/6`), présent SAD `v2.0.0`. | Mainteneur (`agbruneau`) | Échec bloquant `go test` / `verify_docs.go` sur toute arête, cycle, import inter-modules ou dérive doc/code (`TST-02`). |
| **2. Conformité et sécurité** | `invariants_test.go` (`44` gardes AST), `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `gosec@v2.30.0`, `CrossOriginProtection`, `os.OpenRoot`, `SEC-EXEC-01`. | Mainteneur / CI | Bloque tout shell, `unsafe` hors confinement, `//nolint`, `EventSource`, `style={...}` ou CVE (`TST-07`). |
| **3. Provisionnement et builds** | [Makefile](../Makefile), `Cockpit/internal/discovery` (`9` cibles), `Colab/internal/bundle`, [GPU/Makefile](../GPU/Makefile) (`build-wasm`), [GPU/engines/cpu/Makefile](../GPU/engines/cpu/Makefile), [GPU/engines/cuda/Makefile](../GPU/engines/cuda/Makefile). | Mainteneur / `CMP-03` | Verrou exclusif `engineBuildMu`, `GOTOOLCHAIN=local`, vérification `readelf -d` `0` lib externe (`libaio.so` incluse) et `0` spill PTX. |
| **4. Observabilité locale (`0 CU / 0 USD`)** | `fibtitan doctor`/`plan`/`campaign`, `fibcolab auth-check`/`plan`, `FibCockpit v1.3` (`#dashboard`, `#studio`, `#history`, `GET /api/v1/health`, SSE `fetch()`), `runtime/metrics` non-STW. | Mainteneur / `CMP-02` | Sonde double OS Windows/WSL2, heartbeat SSE `15 s`, throttling `<= 5 Hz`, journalisation atomique `jobs.jsonl`. |
| **5. Opérations et teardown coopératif** | `Job Object` Windows (`proc_windows.go`), [wsl_supervisor.py](../Cockpit/internal/adapters/embedded/wsl_supervisor.py) (`201` lignes), `CTRL_BREAK_EVENT`, arrêt parallèle `CTRL_CLOSE_EVENT < 3 s`, `SessionLease` + `leases.json`, `fibcolab stop --orphans`/`--all`. | `CMP-04` / `CMP-05` | Nettoyage garanti `D-08` sous `/var/tmp/fibcockpit/`, grâce `6 s` WSL2 et `35 s` Colab, `0` zombie (`TST-08`). |
| **6. Gestion des coûts (FinOps & TBW)** | [Colab/internal/budget/budget.go](../Colab/internal/budget/budget.go) (`CU/h` & `USD/h`), `ColabConfirmModal` unifiée, `colab usage` (`0 CU`), `GPU/internal/sysinfo/probe.go` (`min(statfs)`, Profil A/B), `fibtitan campaign` + `scripts/campaign-win.ps1`, SMART SSD (`smartctl`/PowerShell). | Mainteneur / `CMP-05` | `0 CU / 0 USD` par défaut, `--max-cu <= 50.0` / `--max-usd <= 100.0`, repli descendant uniquement, rejet *fail-closed* disque/RAM/VRAM (`MET-03`, `MET-06`). |

- **AIOps** : volontairement **non activé** (`N/A`) ; aucun collecteur externe, service de corrélation cloud ou remédiation automatique par IA n'est connecté au poste local afin de respecter la posture zéro télémétrie et 100 % hors-ligne (`CON-05`, `ADR-008`).

---

### 6.4 Surveillance, alertes et tableau de bord opérationnel

L'observabilité de `Fib` est conçue **avant l'exécution** (pré-vol `doctor`/`plan`/`auth-check` à `0 CU`), **pendant l'exécution** (streaming SSE `fetch()`, progression `stderr` `[worker]`, `runtime/metrics`, `SlabDiskTracker`) et **après l'exécution** (`TitanCert v1.1/v1.2`, `jobs.jsonl`, `leases.json`, `benchstat`). Chaque indicateur opérationnel clé est défini dans le registre maître `MET-01`..`MET-10` ci-dessous.

#### Registre maître des métriques et seuils opérationnels (`MET-01`..`MET-10`)

| ID | Couche d'observabilité | Signaux et SLIs suivis | Sources et tableau de bord | Seuils cibles et alertes | Rétention et action corrective | Exigences et risques liés |
|---|---|---|---|---|---|---|
| `MET-01` | **Performance calculatoire et débit** | `elapsed_ms`, `wall_ms`, débit NTT/FFT, scaling `24T` C++20, latence `GPU-Garner`, débit `SHA-NI`. | `TitanCert v1.1/v1.2`, `#studio`, `#history` (`LatencyChart` SVG), `bench-baseline.txt`. | `[MESURÉ]` `F(10B)` `2,03 s` GPU / `8,13–8,78 s` calcul CPU nu (`9,54 s` wall certifié) et `pair` `2,72 s` GPU CUDA / `11,41 s` CPU ; `F(100B)` `22,43–23,91 s` GPU / `1m 59,78 s` CPU ; `F(500B)` `25m 33,7 s` ; scaling `9,85x`, `GPU-Garner` `19,35 ms`, `SHA-NI` `4,34 Go/s` ; `ADR-0018` `-56,75 %` sur `20` noyaux NTT/Garner. `[PROJETÉ]` `F(1T..2T) <= 60 min`. Alerte si régression `> 5 %`. | Historique `jobs.jsonl` (`5 000` entrées / `20 MiB`). Action : profilage `-cpuprofile`, `benchstat`, vérification `B_leaf_GPU`. | `OBJ-02`, `NFR-004`, `RSK-08`, `RSK-PGM-11` |
| `MET-02` | **Empreinte RAM / VRAM et GC** | `VmHWM` / `PeakWS`, `ram_peak_bytes`, `gc_cycles` (`runtime/metrics`), `peak_vram`, utilisation swap. | `TitanCert v1.1/v1.2`, `fibcalc -d`, `fibtitan doctor`/`plan`, `nvidia-smi`, `#gpu`. | `[MESURÉ]` `0 o` swap nominal ; `gc_cycles = 0` jusqu'à `F(10B)` ; `F(100B)` CPU `40,39 GiB` Direct / `28,32 GiB` Compact, GPU `21,80 GiB` RAM ; `F(500B)` `46,04 GiB` RAM ; VRAM WDDM `<= 12,5 GiB` (`12 295 MiB` mesuré). Alerte / rejet *fail-closed* si marge OS `< 6 GiB`. | Par exécution dans `TitanCert` + `jobs.jsonl`. Action : mode Compact (`-memory-limit < 48G` ou `--compact sb2`/`sb3`), ajustement `--leaf-limbs`. | `NFR-006`, `CON-07`, `RSK-05` |
| `MET-03` | **Disque transitoire, `D-08`, VHDX et SMART TBW** | `peak_disk_bytes`, `total_read_bytes`, `total_write_bytes`, `sustained_io_gbs` (`SlabDiskTracker` → JSONL v4 `DONE`), résidu disque post-run (`D-08`), `min(statfs(spill), statfs(/mnt/c))`, ratio de restitution `VHDX_Phys_apres` à `t + 5 s`, compteur SMART `Data Units Written` (`smartctl -j -A` facultatif). | `TitanCert v1.1/v1.2`, `fibtitan doctor`/`plan`/`campaign` (`fibtitan-campaign-v1`), `scripts/campaign-win.ps1`, `wsl_supervisor.py`. | `[MESURÉ]` Résidu `D-08 = 0 o` (alerte et coupure immédiate si `> 0 o`) ; marge disque `>= 35 GiB` ; `F(500B)` `80,82 GiB` (à `40 o` du plan). `[PROJETÉ]` Débit `500B >= 3,0 Go/s` et restitution VHDX `reclaim_ratio >= 0,90` sur `1T..2,42T` (coupe-circuits *fail-closed* actifs en `J3`, en attente du tir opt-in `ISS-01`). | Certificat + `campaign_report.json` (`fibtitan-campaign-v1`). Action : coupure pré-vol/inter-paliers, `Optimize-VHD` / `fstrim` WSL2, bascule Profil B (`>= 1 To`), test préalable `--leaf-limbs 64`. | `OBJ-04`, `REQ-06`, `NFR-006`, `RSK-01`, `RSK-03`, `ISS-01`, `ISS-02` |
| `MET-04` | **Intégrité cryptographique et parité** | `verified`, `step_mod_ok`, `parent_cassini_ok`, `lucas_identity_ok` (Pell), `ed25519_verified`, `merkle_verified`, `CERT_COMPARE` (`MATCH`/`MISMATCH`), `proof_status`. | `#verify` (`MerkleProofTree`), `#studio` (bannière parité), `fibtitan verify --json`, `fibcalc -verify -compare-cert`, portail WASM `titancert-wasm`. | Tolérance **zéro** : 100 % `true` et `CERT_COMPARE: MATCH` ; toute divergence ou témoin `PROTO-04` retourne `exit 3` (alerte `Sev1`). | Certificats `<= 4 KiB` (`<= 6 KiB` `pair`) conservés dans `certs/` (`os.OpenRoot`). Action : blocage publication `.fibc`/`.lucc`, invalidation résultat, RCA immédiate. | `OBJ-01`, `REQ-03`, `THR-05` |
| `MET-05` | **Santé locale `FibCockpit`, REST/SSE et file** | Disponibilité `GET /api/v1/health`, latence REST/SSE (`22` routes), état connexion SSE (heartbeat `15 s`, throttling `<= 5 Hz`), profondeur file FIFO, taille logs retenus, délai d'arrêt gracieux (`CTRL_CLOSE_EVENT`). | TopBar `#dashboard`, `JobsDrawer`, `SSEHub` (`256` événements replay, canal `64`), `scheduler.go`. | Latence locale `< 50 ms` ; file `<= 32` (`HTTP 429` au-delà) ; logs `<= 256 KiB` ; arrêt gracieux `< 3 s` `CTRL_CLOSE_EVENT`, `<= 6 s` WSL2 et `<= 35 s` Colab ; `0` processus zombie. | Mémoire `200` jobs + `jobs.jsonl`. Action : annulation job (`POST .../cancel`), bouton rouge `Stop all`, redémarrage propre `cockpit.exe`. | `OBJ-06`, `REQ-10`, `NFR-002`, `NFR-004`, `THR-10` |
| `MET-06` | **Discipline FinOps Colab & SSH (`0 CU / 0 USD` et anti-orphelins)** | `local_cu_cost`, `usage_balance_cu` (`colab usage`), `cu_spent` vs `--max-cu`, `estimated_max_usd` vs `--max-usd`, nombre de sessions actives et orphelines (`leases.json` vs `colab sessions`). | TopBar Cockpit (badge CU + compteur sessions), `#colab`, `fibcolab auth-check`, `TitanCert`. | `local_cu_cost = 0` et `0 USD` (local/CI) ; `cu_spent <= max_cu <= 50,0` ; `max_usd <= 100,0` ; sessions orphelines `= 0` (bannière `role="alert"` immédiate si `> 0`). `[MESURÉ]` `F(10B)` `0,04 CU` run / `0,07 CU` campagne. | `leases.json` + `jobs.jsonl`. Action : clic `Purger orphelins` ou `Stop all`, exécution `fibcolab stop --orphans` / `--all`, résiliation manuelle VM fournisseur sous `--provider ssh`. | `OBJ-03`, `REQ-08`, `NFR-009`, `THR-04`, `RSK-02` |
| `MET-07` | **Posture sécurité et conformité AST** | Vulnérabilités `govulncheck` / `gosec`, rejets HTTP `401`/`403` (loopback, `Host`, CSRF, ticket rejoué), violations AST (`44` gardes : `SEC-EXEC-01`, `unsafe`, `//nolint`, `style={...}`), requêtes externes Playwright (`Cockpit` `10/10` + WASM `5/5`). | [scripts/check.sh](../scripts/check.sh), [scripts/check.ps1](../scripts/check.ps1), [ci.yml](../.github/workflows/ci.yml), `api_test.go`, [cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts), [verifier.spec.mjs](../scripts/wasm-verifier-e2e/verifier.spec.mjs). | `0` CVE exploitable, `0` violation AST, `0` requête externe (`hostname !== '127.0.0.1'`), `0` `EventSource`, 100 % des tentatives non authentifiées rejetées (`401`/`403`). | Rapports CI (90 jours GitHub Actions). Action : blocage fusion `main`, mise à jour toolchain Go / lockfile immédiate. | `NFR-007`, `THR-01`..`THR-08` |
| `MET-08` | **Santé ingénierie, couverture et CI** | Couverture Go/C++/CUDA/Vitest, taux de succès des `13` jobs CI + `release.yml`, `GOARCH=386` `24/24` PASS, synchronisation 4 voies `tools.env`, `scripts/verify_docs.go` (`6/6`), liens Markdown valides, respect `21` linters `golangci-lint`. | GitHub Actions (`ci.yml`, `release.yml`), `scripts/check.sh`, `scripts/check.ps1`, `scripts/verify_docs.go`, `scripts/test-wasm-verifier.{sh,ps1}`. | Couverture `> 90,0 %` global (`CPU >= 90,0 %`) et `>= 95,0 %` paquets critiques ; `13/13` jobs CI verts ; `0` lien Markdown brisé ; `4/4` `tools.env` identiques ; `0` `package.json` `GPU/` ; double build `fibcalc` identique. | Historique GitHub Actions + `CPU/docs/audits/INDEX.md`. Action : blocage PR, correction avant fusion. | `OBJ-05`, `REQ-12`, `NFR-008`, `CON-08`, `RSK-04` |
| `MET-09` | **Reprise et résilience opérationnelle** | Taux de réussite reprise OOC `--resume`, latence de reconnexion SSE (`Last-Event-ID`, backoff `500 ms` -> `15 s`), délai de purge `stop --orphans`, taux de succès repli `--fallback-tier` / `ssh -> exec`. | `m2_ooc_test.go`, `CockpitSSEClient`, `Colab/internal/orchestrator`, `leases.json`. | 100 % de parité après `--resume` ; reconnexion SSE transparente sans perte dans la fenêtre `256` événements ; purge orphelin `<= 30 s` (`3` retries `1s/3s/7s`). | Tests automatisés (`TST-08`, `TST-09`) + journaux session. Action : repli `exec` ou `--fallback-tier`, purge manuelle `colab stop -s <endpoint>`. | `NFR-002`, `NFR-003`, `RSK-02`, `RSK-06` |
| `MET-10` | **Efficience énergétique, coût unitaire et dérive perf** | Coût `CU / palier` Colab, volume TBW écrit par run OOC, dérive `benchstat` (`sec/op`, `B/op`, `allocs/op`), utilisation CPU/GPU locale vs débordement cloud. | `bench-baseline.txt`, `TitanCert v1.1/v1.2`, `colab usage`, `GPU/README.md` §6. | Dérive `benchstat <= 5 %` ; `0 CU` pour tout travail `<= F(500B)` réalisable localement ; mode `Compact`/`PUNCH_HOLE` actif pour minimiser l'écriture NVMe et la consommation mémoire. | Baselines versionnées dans Git (`CPU/docs/audits/bench-baseline.txt`). Action : profilage PGO (`-pgo=auto`), tuning seuils, révision barèmes `budget.go`. | `NFR-009`, `CON-02`, `RSK-03`, `RSK-06` |

- **Auto-surveillance du dispositif d'observabilité** : `FibCockpit` sonde `GET /api/v1/health` et surveille le heartbeat SSE `15 s` (affichage d'un indicateur de déconnexion/reconnexion dans le bandeau supérieur), tandis que `scripts/check.sh` / `scripts/check.ps1` et `TestInvariantCheckersRejectViolations` vérifient que les capteurs et garde-fous eux-mêmes détectent réellement les fautes injectées (`TST-02`).

---

### 6.5 Soutien opérationnel, SLO et gestion des incidents

- **Modèle de soutien et *error budgets*** : exploitation mono-utilisateur locale et soutien communautaire open-source assurés par le mainteneur principal (`agbruneau`) via le dépôt GitHub, sans astreinte 24/7 ni SLA commercial externe. Trois *error budgets* techniques gouvernent les livraisons :
  1. **Intégrité mathématique/cryptographique (`OBJ-01`, `MET-04`)** : budget d'erreur **nul (`0`)** — toute divergence bloque immédiatement toute publication.
  2. **Sécurité et discipline `0 CU / 0 USD` (`OBJ-03`, `MET-06`, `MET-07`)** : budget d'erreur **nul (`0`)** — toute fuite de session, contournement `--yes-spend-cu`/`--yes-spend-usd` ou violation `SEC-*` est traitée en priorité absolue.
  3. **Performance et outillage (`OBJ-02`, `MET-01`, `MET-10`)** : tolérance de bruit `<= 5 %` sur `benchstat` et contournement temporaire documenté (`--go-only` sous WSL2 sans Node, `ISS-05a`) tant que la CI 13 jobs demeure verte.

#### Matrice de sévérité d'incident adaptée à `Fib`

| Sévérité | Critères d'impact dans `Fib` | Délai de prise en charge cible | Couverture | Escalade et confinement immédiat |
|---|---|---|---|---|
| **Sev1 (Critique)** | Divergence cryptographique (`exit 3`, échec `CompareCerts`/`verify`), fuite CU/USD ou session Colab orpheline non arrêtée, saturation critique disque `C:` / VHDX, faille sécurité loopback/RCE. | Immédiat (session active) / `<= 24 h` (issue critique) | À la demande / mainteneur | Arrêt immédiat (`Stop all` / `fibcolab stop --all`), résiliation VM fournisseur SSH si active, purge `/var/tmp/fibcockpit/`, quarantaine de l'artefact, `git revert` si régression sur `main`. |
| **Sev2 (Élevé)** | Rupture de build natif C++/CUDA ou `cockpit.exe`, panne du pont Windows/WSL2 ou de `google-colab-cli`, échec bloquant d'un job CI `main`. | `<= 48 h` ouvrables | Mainteneur (`agbruneau`) | Bascule sur moteur alternatif (`inproc`/`cpu` local ou `fibcalc`), diagnostic `doctor`/`auth-check`, correctif prioritaire avant tout autre merge. |
| **Sev3 (Moyen)** | Régression performance `> 5 %` (`benchstat`), anomalie UI/SSE non bloquante, écart mineur de barème indicatif externe (`ISS-03`). | `<= 7 jours` | Mainteneur / contributeurs | Ouverture d'issue tracée, contournement CLI direct documenté, correction dans la prochaine itération. |
| **Sev4 (Bas)** | Mise à jour préventive `tools.env` / `pnpm-lock.yaml` / digest Docker, asymétrie outillage WSL2 (`ISS-05a`), amélioration ergonomie. | Planifié au backlog | Mainteneur / contributeurs | Lot de maintenance regroupé validé par les 13 jobs CI. |
| **Sev5 (Notification)** | Exécution CI hebdomadaire `cpu-fuzz` verte, fin normale de calcul `F(N)` avec `TitanCert` validé, build local Cockpit terminé. | Aucune escalade | Automatisée | Consigné dans GitHub Actions, `jobs.jsonl` et journal SSE. |

- **Processus RCA et *runbooks* de référence** : chaque incident `Sev1`/`Sev2` suit une analyse de cause racine (*Five Whys* sans blâme) qui **descend au niveau le plus déterministe** (encodage en type, garde AST `invariants_test.go`, test de contrat `contracts/` ou `test-interop`, puis documentation en dernier). Les procédures opérationnelles font autorité dans :
  - Exploitation générale et interop : [README.md](../README.md), [scripts/check.sh](../scripts/check.sh), [scripts/test-interop.sh](../scripts/test-interop.sh).
  - Diagnostic et reprise OOC / disque : [GPU/README.md](../GPU/README.md), [GPU/docs/adr/0001-architecture-fibtitan.md](../GPU/docs/adr/0001-architecture-fibtitan.md).
  - Coupe-circuit CU et orphelins Colab : [Colab/README.md](../Colab/README.md).
  - Sécurité loopback, SSE et dépannage Cockpit : [Cockpit/README.md](../Cockpit/README.md).
  - Profilage et baselines CPU : [CPU/docs/PERFORMANCE.md](../CPU/docs/PERFORMANCE.md), [CPU/docs/TESTING.md](../CPU/docs/TESTING.md).

---

### 6.6 Reprise après sinistre et continuité des opérations

Compte tenu de l'architecture **locale autonome + Git distant + Colab éphémère opt-in** (`ADR-007`, `ADR-008`), la résilience repose sur la stratégie **`Backup and Restore` (code et preuves légères) + reprise par checkpoints OOC (`--resume`) + autonomie locale totale hors-ligne**.

| Volet DR / BCP | Spécification retenue pour `Fib` `[VÉRIFIÉ]` |
|---|---|
| **Stratégie DR retenue** | **Code et configuration** : réplication Git distribuée (poste local + dépôt distant GitHub `agbruneau/Fibonacci`). **Calculs longs OOC (`R3`)** : reprise locale déterministe par checkpoints `fibtitan-ckpt-v1` (`--resume`, `ADR-006`). **Indisponibilité Colab / WAN** : continuité immédiate en mode local `0 CU / 0 USD` (`CPU/` + `GPU/` + `Cockpit/`). |
| **Cibles RTO / RPO par classe d'actif** | **(1) Code source, ADRs et SAD** : `RPO = 0` au dernier `git push`, `RTO <= 15 min` (clone + `make build` / `cockpit.exe`). **(2) Calcul OOC `R3` en cours (`>= 500B`)** : `RPO =` intervalle du dernier checkpoint validé (`--checkpoint-policy auto/quarter/half`), `RTO <= 5 min` via `--resume` (`MET-09`). **(3) Certificats `certs/` et `jobs.jsonl`** : `RPO = 24 h` (sauvegarde poste/copie externe utilisateur), recalculables de façon déterministe à partir de $N$. **(4) Registre `leases.json`** : `RPO = 0` (reconstituable immédiatement par `colab sessions` + `fibcolab stop --all`). **(5) Panne réseau WAN / Google Colab** : `RTO = 0` pour toutes les fonctions locales (`100 %` hors-ligne, `NFR-002`). |
| **Déclencheurs et autorité de reprise** | Décision exercée par l'opérateur local / mainteneur (`agbruneau`) sur : crash matériel ou coupure électrique pendant un run `R3` (relance `--resume`), corruption VHDX WSL2 (réimportation Ubuntu + recompilation `make build`), perte du poste (clone GitHub + réinstallation Go/CUDA/Node), ou panne Google Colab (poursuite locale à `0 CU`). |
| **Continuité des opérations (BCP)** | En cas d'indisponibilité de `FibCockpit` (ex. build frontend cassé), les 3 moteurs CLI (`fibcalc`, `fibtitan`, `fibcolab`) demeurent intégralement utilisables de manière autonome grâce au découplage boîte noire (`ADR-001`). En cas d'indisponibilité WSL2 sous Windows 11, `fibcalc.exe`, `fibtitan.exe` (`R0`/`R1`) et `cockpit.exe` continuent de fonctionner nativement (atténuant l'asymétrie `RSK-07`). |
| **Exercices et tests de reprise** | Reprise OOC `--resume`, arrêt brutal `SIGTERM` avec purge `D-08` et vérification `0` orphelin Colab testés automatiquement à chaque exécution des portes locales et CI (`TST-08`, `TST-10`). |

#### Liste de contrôle des 7 pratiques de reprise vérifiées

- [x] **1. Priorisation par impact** : code source et intégrité cryptographique (priorité 1), reprise OOC `--resume` et arrêt orphelins Colab (priorité 2), historique/artefacts locaux (priorité 3).
- [x] **2. Copies externes hors poste** : code, ADRs, vecteurs dorés et workflows CI répliqués sur GitHub ; aucune dépendance à un état binaire non reconstructible.
- [x] **3. Inventaire des dépendances externes vérifié** : Go `>= 1.26.1`, `g++ 13+`, `nvcc 13.0+`, `Node >= 22` + `pnpm 11.10.0` (build web seul), `google-colab-cli` + ADC (opt-in Colab seul) documentés en `DEP-01`..`DEP-07`.
- [x] **4. Reconstitution complète validée** : CI `ubuntu-latest`, `ubuntu-24.04-arm` et `windows-latest` prouvent à chaque commit la reconstruction à froid intégrale des 4 modules, de `cockpit.exe -tags embed_web` et du vérificateur WASM `titancert-wasm` en moins de 15 minutes (`TST-10`).
- [x] **5. Tests de reprise métier bout en bout** : parité bit à bit validée après reprise `--resume` (`m2_ooc_test.go`, `TST-08`) et interopérabilité croisée après recompilation (`TST-03`).
- [x] **6. Injection contrôlée de fautes** : `SIGTERM` en vol, rejeu de ticket, `HTTP 429`/`503` simulés sous `FakeClient`, et témoins négatifs `RejectViolations` intégrés aux suites automatisées (`TST-02`, `TST-08`).
- [x] **7. Surveillance continue de la préparation** : `fibtitan doctor`, `fibcolab auth-check` et la CI 13 jobs détectent en continu la dérive d'outillage, d'espace disque ou de sessions orphelines (`MET-03`, `MET-06`, `MET-08`).

---

## 7. Annexes et registre de preuves

### 7.1 Annexe A.1 Enjeux ouverts, risques et risque résiduel

#### Journal des enjeux ouverts (`ISS-01`..`ISS-05`)

Le journal ci-dessous consigne les cinq enjeux ouverts identifiés lors de l'audit factuel complet du dépôt, incluant les campagnes OOC `[PROJETÉ]` et l'ensemble des micro-dérives doc/code relevées afin qu'aucun angle mort ne subsiste.

| ID | Description de l'enjeu ouvert | Impact architectural et opérationnel | Propriétaire | Échéance / Jalon cible | Statut |
|---|---|---|---|---|---|
| `ISS-01` | **Campagne OOC Profil A (`F(1T)..F(2,42T)`) non exécutée `[PROJETÉ]`** : le harnais automatisé `fibtitan campaign` (`fibtitan-campaign-v1`, télémétrie `SlabDiskTracker` `total_read_bytes`/`total_write_bytes`/`sustained_io_gbs` dans JSONL v4 `DONE`, coupe-circuits *fail-closed* TBW / débit `500B < 3,0 Go/s` / `reclaim_ratio >= 0,90` / `D-08`) et le wrapper hôte Windows PowerShell 5.1 `scripts/campaign-win.ps1` (`fsutil sparse queryflag`, métrologie VHDX `t + 5 s`, `smartctl` facultatif) sont livrés en `J3` (`v1.3.0`), mais les paliers réels `1T`, `1,5T`, `2T` et `2,42T` ainsi que `VHDX_Phys_apres` restent `[PROJETÉ]` dans l'attente du tir opt-in local station RTX 5080 Profil A (`0 CU`) : `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\campaign-win.ps1 -Profile A -MaxTbwGib 2500 -MinNvmeGbs 3.0 -Include1TBinE2E -OutDir .\campaign_profile_a` ([GPU/README.md](../GPU/README.md)). | Maintient ouverte l'hypothèse `ASM-05` (`[PROJETÉ]`) et le risque `RSK-01`/`RSK-08` sur la marge réelle `C:` (`~412 GiB`) et la tenue du SLA `< 60 min` à `1T..2T` jusqu'à exécution du tir opt-in local. | Mainteneur (`agbruneau`) | Tir opt-in local Profil A (`0 CU`) | Ouvert (`[PROJETÉ]` · harnais `J3` livré) |
| `ISS-02` | **Campagne OOC Profil B (`F(3,21T)..F(4,39T)`) non exécutée `[PROJETÉ]` — débloquée en `J4` (`v1.4.0`)** : le transport SSH générique `0-dep` (`--provider ssh` sur `colabcli.Client`, options OpenSSH durcies, `remote_agent.py` confiné sur `--remote-work-dir`, détection `x86_64`/`aarch64` + `io_backend_mode`, garde FinOps `USD/h` `--yes-spend-usd` / `--max-usd <= 100.0` / `--timeout <= 12h` / `--campaign-timeout <= 24h`, purge `D-08` + notice de résiliation manuelle fournisseur) et la sous-commande `fibcolab campaign --profile B` ([Colab/README.md](../Colab/README.md), [Colab/scripts/ssh_smoke_optin.sh](../Colab/scripts/ssh_smoke_optin.sh)) lèvent désormais les plafonds Colab `50 min` et `2T` ; l'exécution empirique `F(3,21T)..F(4,39T)` reste `[PROJETÉ]` dans l'attente de la location opt-in d'une VM GPU NVMe `>= 1 To` (`DiskProfileB`) par le mainteneur. | Débloqué côté logiciel en `J4` (`0 CU / 0 USD` en tests/CI) ; la certification empirique `> 2,42T` reste en attente du tir opt-in NVMe Profil B. | Mainteneur (`agbruneau`) | Tir opt-in VM NVMe Profil B | Débloqué en `J4` (`[PROJETÉ]` · attente tir NVMe opt-in) |
| `ISS-03` | **Périmètre Colab différé et micro-écarts de barèmes/overhead** : (a) `--with-gmp` sur VM Colab explicitement documenté hors périmètre dans [Colab/README.md](../Colab/README.md) ; **(b) Volet `seccomp` clos en `J2` (`v1.2.0`)** : chaîne I/O 3 étages `SlabFile` ([GPU/engines/common/slab_file.hpp](../GPU/engines/common/slab_file.hpp) : `io_uring_direct` → `DirectPreadPoolEngine` `pread_pool_direct` conservant `O_DIRECT` sous `ENOSYS`/`EPERM`/`seccomp` → `buffered_fadvise`), sonde zéro-`unsafe` `io_backend_mode` exposée dans `fibtitan doctor --json` et JSONL v4, et portage `aarch64` (`-march=armv8.2-a`, SHA-256 `ARMv8.2 +crypto`, `readelf -d` incluant `libaio.so`) ; seuls les taux CU/h non mesurés pour `T4`, `G4`, `H100`, `CPU` (gardés *fail-closed* par `--burn-rate`) demeurent en suivi externe (`RSK-06`) ; **(c) Clos en `J1` (`v1.1.0`)** : [Colab/README.md](../Colab/README.md) aligné sur `DefaultProvisionOverhead = 45s` et `descendingFallbackOrder` incluant `G4`, [Cockpit/web/src/lib/validators.ts](../Cockpit/web/src/lib/validators.ts) synchronisé sur `L4: 3.09`, `A100-40: 13.10`, `A100-80: 13.10` et `RATE_VERSION = '2026-12-23'` ([Colab/internal/budget/budget.go](../Colab/internal/budget/budget.go)), verrouillé mécaniquement par `scripts/verify_docs.go`. | `ISS-03c` et `ISS-03b` (repli `seccomp` `O_DIRECT`) clos ; seuls les barèmes CU/h externes non mesurés restent suivis sous `RSK-06`. | Mainteneur (`agbruneau`) | `ISS-03c` clos `J1` · `ISS-03b` (`seccomp`) clos `J2` | Partiellement clos (`c` clos `J1` · `b`/`seccomp` clos `J2`) |
| `ISS-04` | **Progression granulaire universelle, `CTRL_CLOSE_EVENT` et estimateur client `FIBC` — intégralement clos (`J1` + `J5`)** : **(a) Clos en `J5` (`v1.5.0`)** : protocole `stderr` `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` unifié sur `CPU/` (`fibcalc -progress-stderr`, `N >= 1M`), `GPU/` (`fibtitan --engine inproc`, `cpu`, `cuda`) et `Colab/` (`fibcolab --progress-stderr` 7 phases + relais distant) avec throttling SSE `>= 200 ms` (`<= 5 Hz`) dans [Cockpit/internal/api/sse.go](../Cockpit/internal/api/sse.go) et barres `<progress>` déterminées dans `#studio`/`#cpu`/`#gpu`/`#colab` ; **(b) Clos en `J5` (`v1.5.0`)** : arrêt parallèle `CTRL_CLOSE_EVENT` / `SIGTERM` dans [Cockpit/cmd/cockpit/main.go](../Cockpit/cmd/cockpit/main.go) (`SSEHub.Close() < 50 ms`, arrêt parallèle `httpSrv.Shutdown` + `sched.Shutdown` avec flush synchrone `CANCELED < 500 ms` dans `jobs.jsonl`, cycle complet vérifié **`< 3 s`** sans nouvel appel Win32 — `allowedProcs = {procSetInformationJobObject}` inchangé) ; **(c) Clos en `J1` (`v1.1.0`)** : [Cockpit/web/src/lib/bigint.ts](../Cockpit/web/src/lib/bigint.ts) aligné sur `FIBC_HEADER_BYTES = 24n` et l'arithmétique `BigInt` Q128 exacte, verrouillé par `scripts/verify_docs.go`. | Enjeu intégralement résolu et verrouillé par tests unitaires, d'intégration (`< 3 s`) et Playwright E2E (**`10/10`** PASS à `0 CU / 0 USD`, incluant scénario 10 Lucas/`TitanCert v1.2`). | Mainteneur (`agbruneau`) | `ISS-04c` clos `J1` · `ISS-04a/b` clos `J5` (`v1.5.0`) | **Clos (`a`, `b`, `c`)** |
| `ISS-05` | **Porte frontend WSL2 `--go-only` et micro-dérives documentaires d'audit** : (a) sous WSL2 local sans Node Linux natif (`>= 22`), [scripts/check.sh](../scripts/check.sh) bascule `Cockpit/` en `--go-only` (compensé par [Cockpit/scripts/check.ps1](../Cockpit/scripts/check.ps1) Windows et CI `cockpit-gate`) ; **(b) Clos en `J1` (`v1.1.0`)** : toute la documentation vivante `CPU/docs/**` et les 2 commentaires Go (`constants.go`, `fastdoubling.go`) alignés sur **`24` paquets / `49` arêtes** ([CPU/internal/arch_test.go](../CPU/internal/arch_test.go)) et **`704` mots** Fermat ([CPU/internal/bigfft/fermat.go](../CPU/internal/bigfft/fermat.go)), notes datées ajoutées à `ADR-0016`/`ADR-0017`, ligne `M3` de [GPU/README.md](../GPU/README.md) alignée sur la baseline `v1.0.0`, purge de tous les liens morts (`README.md`, `SAD`, `Colab/README.md`, `Cockpit/README.md`), et garde mécanique `scripts/verify_docs.go` (`--self-test` `6/6`) intégrée dans `scripts/check.{sh,ps1}`. | `ISS-05b` clos et verrouillé mécaniquement contre toute régression (`RSK-04`) ; `ISS-05a` documenté et couvert en CI. | Mainteneur (`agbruneau`) | `ISS-05b` clos `J1` (`v1.1.0`) | Clos (`b` clos `J1` · `a` documenté) |

#### Registre des risques et du risque résiduel (`RSK-01`..`RSK-08`, `RSK-PGM-11`)

| ID | Risque | Probabilité × Impact | Stratégie d'atténuation et plan de contingence | Risque résiduel accepté | Propriétaire | ADR / Preuve liée |
|---|---|---|---|---|---|---|
| `RSK-01` | **Saturation disque `C:` (Profil A `~412 GiB`) ou restitution VHDX WSL2 incomplète** lors des campagnes OOC `F(1T..2,42T)`. | Modérée × Majeur | Garde pré-vol *fail-closed* `min(statfs(spillDir), statfs(/mnt/c))` avec marge `35 GiB`, `FALLOC_FL_PUNCH_HOLE`, purge inconditionnelle `D-08` et bascule vers Profil B (`--spill-dir` sur NVMe `>= 1 To`) ; contingence : `fstrim` / `Optimize-VHD`. | **Modéré** jusqu'à mesure réelle `ISS-01` — accepté pour `<= 500B` (prouvé `0 o` résiduel). | Mainteneur (`agbruneau`) | `ADR-006`, `THR-09`, `TST-08`, `MET-03`, `ISS-01` |
| `RSK-02` | **Dépassement de budget CU/USD ou session distante oubliée** après coupure réseau ou arrêt brutal du processus local. | Faible × Majeur | `0 CU / 0 USD` par défaut, `--yes-spend-cu`/`--yes-spend-usd`, plafonds `--max-cu <= 50.0` / `--max-usd <= 100.0`, double barrière `ColabConfirmModal` unifiée, `SessionLease` (`30 s`, `3` retries), registre `leases.json`, grâce `35 s` `CTRL_BREAK_EVENT`, filet `stop --orphans`/`--all`, et notice explicite de résiliation manuelle fournisseur sous `--provider ssh`. | **Faible** — accepté par le mainteneur ; surveillance permanente TopBar `MET-06`. | Mainteneur (`agbruneau`) | `ADR-007`, `THR-04`, `TST-07`, `TST-08`, `MET-06` |
| `RSK-03` | **Usure SSD (TBW) accélérée** lors de campagnes OOC répétées sans pré-validation. | Modérée × Modéré | Exécution OOC systématiquement précédée de tests fonctionnels en `--leaf-limbs 64` (empreinte négligeable), `PUNCH_HOLE` + modes compacts `SB2x2`/`SB3x3`, coupe-circuits *fail-closed* automatisés dans `fibtitan campaign` (`--dry-run`, `--max-tbw-gib` sur `SlabDiskTracker` primaire) et relevé SMART `smartctl -j -A` facultatif dans `scripts/campaign-win.ps1` (repli `smart_available: false`). | **Faible** — accepté ; gouverné par `MET-03` et `MET-10`. | Mainteneur (`agbruneau`) | `ADR-006`, `THR-09`, `MET-03`, `MET-10` |
| `RSK-04` | **Dérive de contrat CLI, JSON, `FIBC`/`LUCC` v1, `tools.env` ou documentation** entre les 4 modules isolés en boîte noire. | Modérée × Élevé | Suite croisée bloquante `scripts/test-interop.sh` / `scripts/test-interop.ps1` en CI (`interop-fibc`, `9/9`), sync 4 voies `tools.env`, `38` vecteurs dorés (`26` CPU + `12` GPU), `DisallowUnknownFields`, `scripts/verify_docs.go` (`6/6`) et invariants AST `MarkdownLinksValid`. | **Faible** — contrats exécutables et règles documentaires clés verrouillés mécaniquement (`ISS-03c`, `ISS-04c` et `ISS-05b` clos). | Mainteneur (`agbruneau`) | `ADR-001`, `ADR-003`, `INT-09`, `TST-02`, `TST-03`, `MET-08` |
| `RSK-05` | **Dépassement du plafond VRAM WDDM (`12–12,5 GiB`) ou contention GPU et RAM** sous charge concurrente locale. | Faible × Élevé | Calibration `B_leaf_GPU = 1,50 GiB` (`peak_vram 12 295 MiB` mesuré sur RTX 5080), `0` spill PTX vérifié (`300/300`), sérialisation stricte par sémaphores Cockpit `gpuLocalSem` et `heavyLocalSem` (`N > 50M`), pré-vol `fibtitan plan`. | **Faible** — accepté ; vérifié jusqu'à `F(500B)` (`0` swap, `MET-02`). | Mainteneur (`agbruneau`) | `ADR-005`, `THR-10`, `TST-04`, `MET-02` |
| `RSK-06` | **Évolution non rétrocompatible de `google-colab-cli`, Google Cloud ADC ou des quotas/tarifs Colab** (`HTTP 503`/`429`, changement CU/h). | Modérée × Modéré | Zéro dépendance Colab pour les usages locaux (`0 CU`), `auth-check` pré-vol, canal double `ssh -> exec` + retry `--force`, `--fallback-tier` descendant, `--burn-rate` surchargeable, barème versionné (`RateVersion`). | **Modéré** (dépendance externe hors contrôle) — accepté grâce à l'autonomie locale `100 %` hors-ligne. | Mainteneur (`agbruneau`) | `ADR-007`, `DEP-04`, `INT-08`, `MET-06`, `MET-09`, `ISS-03` |
| `RSK-07` | **Asymétrie de portabilité des backends natifs** (`fibtitan-cpu` Linux/WSL2 `x86_64`/`aarch64` et `fibtitan-cuda` Linux/WSL2 uniquement ; `gmp` hors Windows natif et Docker ; `32-bit` compilé/vetté en CI sans exécution runner 32 bits dédiée). | Certaine × Faible | Routage transparent Windows <-> WSL2 dans `FibCockpit` (`CMP-04`), repli natif Windows (`fibcalc.exe` et `fibtitan.exe` `R0`/`R1`), portage natif `arm64`/`aarch64` validé sur `ubuntu-24.04-arm` (`cpu-arm64`, `gpu-native-arm64`), suite complète `CPU/` `GOARCH=386` validée **`24/24` paquets PASS** (`2026-12-28`, après 4 correctifs de tests 32 bits) + cross-build CI `cpu-cross-build` (`-tags purego`), documentation explicite [CPU/docs/PORTABILITY.md](../CPU/docs/PORTABILITY.md). | **Faible** — assumé et documenté dans la matrice multi-environnements (`§4.5.2`). | Mainteneur (`agbruneau`) | `ADR-001`, `ADR-010`, `NFR-005`, `TST-01`, `TST-10` |
| `RSK-08` | **Écart entre les projections `F(1T)..F(4,39T)` et les performances réelles** (débit soutenu NVMe `io_uring`, thermal throttling laptop). | Modérée × Modéré | Étiquetage épistémique strict `[PROJETÉ]` dans toute la documentation, calibration empirique sur `F(500B)` (`peak_disk` exact à `40 o` près), checkpoints `--resume` résilients aux interruptions. | **Modéré** jusqu'à exécution des campagnes `ISS-01` et `ISS-02` — accepté avec transparence totale. | Mainteneur (`agbruneau`) | `ADR-005`, `ASM-05`, `TST-06`, `MET-01`, `ISS-01`, `ISS-02` |
| `RSK-PGM-11` | **Sous-estimation du surcoût du mode simultané `pair`** (`+1` produit pleine taille hors `matrix`, sortie bi-trame `FIBC`+`LUCC` et pic disque OOC `R3` doublés). | Modérée × Modéré | Estimation dédiée par `--sequence` dans [`GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go) (dalle Fibonacci conservée + sortie bi-trame dans `ResultBytes`, `PeakDiskBytes`, `EstimatedTBWGiB`), gardes disque `P3` sur la somme `FIBC + LUCC`, et mesure locale `[MESURÉ]` `F(10B)` `pair` (`GPU CUDA 2,72 s / 2,27 GiB` soit `+34 %` temps / `+21 %` RAM vs `fib` ; `CPU 11,41 s` soit `+20 %`, `0 CU`, `0 o` résiduel `D-08`) consignée avant tout tir OOC `pair`. | **Faible** en `R0..R2` (`[MESURÉ]`) ; **Modéré** en `R3` OOC `pair` jusqu'aux campagnes `ISS-01`/`ISS-02`. | Mainteneur (`agbruneau`) | [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md), `ADR-006`, `MET-03`, `TST-03` |

---

### 7.2 Annexe A.2 Preuves de concept et évaluations d'architecture

Chaque choix structurant de la plateforme `Fib` a été validé par une évaluation empirique bornée avant intégration en production (`POC-01`..`POC-04`).

| ID | Type | Question d'architecture ou risque testé | Mesure de succès et jalon | Résultats mesurés et impact sur la conception `[MESURÉ]` | Décision de sortie et technologie retenue | Source vérifiée |
|---|---|---|---|---|---|---|
| `POC-01` | Évaluation d'échelle (`CPU/`) | Un moteur hybride pur Go Fermat FFT + NTT `3×64` `5-smooth` peut-il calculer `F(100B)` sous `<= 45 GiB` (Direct) et `<= 32 GiB` (Compact) en parité bit à bit avec CUDA sans `unsafe` ni CGo ? | `F(100B)` `< 3 min`, Compact `<= 32 GiB`, parité `64/64` SHA-256 avec CUDA ; jalon décision locale CPU `0017` (2026-12-15). | Direct `1m 59,78 s` (`40,39 GiB` WSL2) / `2m 13,40 s` (`40,41 GiB` Win) ; Compact `-memory-limit 44G` `2m 35,72 s` (`28,32 GiB <= 32 GiB`) ; `64/64` SHA-256 identique à CUDA ; `0 unsafe`. | **Retenu en production** : bascule `192M` mots, mode Compact `< 48 GiB`, genou budget `868 MiB` (`ADR-005`, `TST-06`). | [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) |
| `POC-02` | Évaluation d'échelle (`GPU/` OOC `R3`) | Le cœur OOC `K2` (NTT `15-smooth` CUDA + GPU-Garner + Toom + `SlabFile` `io_uring` + `PUNCH_HOLE`) tient-il `F(500B)` dans le plafond VRAM WDDM `12,5 GiB`, `0` swap et `0 o` résiduel `D-08` ? | `F(500B)` réussi sous WDDM 16 Go, `0` spill PTX, `0` erreur `compute-sanitizer`, `0` swap, `0 o` résiduel ; jalon `M2`/`M3` `GPU/`. | `25m 33,7 s` (`wall_ms = 1 533 720`), `peak_disk = 80,82 GiB` (à `40 o` du plan), `ram_peak = 46,04 GiB` (`0` swap), `GPU-Garner 19,35 ms`, `peak_vram = 12 295 MiB`, `300/300` `0` spill PTX, `0 o` résiduel `D-08`. | **Retenu en production** : moteur `fibtitan-cuda` + `K2` validé jusqu'à `500B` (`ADR-005`, `ADR-006`, `TST-04`, `TST-06`, `TST-08`). | [GPU/README.md](../GPU/README.md), [GPU/docs/adr/0001-architecture-fibtitan.md](../GPU/docs/adr/0001-architecture-fibtitan.md) |
| `POC-03` | Proof of Value (`Colab/` 3 voies) | L'orchestrateur `FibColab` (`google-colab-cli` ADC, `bundle`, `remote_agent.py`, `SessionLease`) peut-il certifier `F(10B)` sur 4 moteurs distincts pour `< 0,10 CU` avec `0` session orpheline ? | Parité `64/64` `fibc_sha256` / `boundary_sha256` / `merkle_root` `16M` + `CERT_COMPARE: MATCH` entre Colab et poste local, coût `< 0,10 CU`, `0` orphelin ; jalon `C3` (2026-12-23). | Parité exacte 4 moteurs (`Colab T4 --high-mem` CUDA `11,04 s` + CPU `40,61 s`, RTX 5080 `2,03 s` moteur / `2,25 s` wall, CPU local `9,54 s`) ; coût **`0,04 CU`** run / **`0,07 CU`** campagne complète ; `0` session résiduelle. | **Retenu en production** : transport `ssh -> exec`, Ed25519 `/dev/shm` `0600`, `leases.json`, `0 CU` par défaut (`ADR-004`, `ADR-007`, `TST-06`, `TST-10`). | [Colab/README.md](../Colab/README.md), [README.md](../README.md) |
| `POC-04` | Évaluation d'intégration (`Cockpit/` embarqué) | Un binaire Go `0-dep` unique (`cockpit.exe -tags embed_web`) avec `fetch()` streaming SSE (`0` `EventSource`) et `os.OpenRoot` peut-il piloter les 3 moteurs en local hors-ligne avec `0` Node runtime et `0` requête externe ? | Playwright E2E `100 %` vert sur le vrai binaire embarqué, Vitest `>= 90 %`, `0` requête externe, `0` `EventSource`, `0` style JSX inline, `0 CU` ; jalon `K4` (2026-12-24). | Jalon `K4` : Playwright `6/6` (`12,5 s`), Vitest `32/32` (`95,53 %` lignes), `0` requête externe ; étendu en `J5`–`J7` (`FibCockpit v1.3` + Lucas/`TitanCert v1.2` + WASM) à Vitest **`54/54`** (`94,72 %` lignes), Playwright `Cockpit` **`10/10`** (`14,3 s`, `22` routes) et Playwright WASM **`5/5`** (`6,2 s`, `0 CU / 0 USD`). | **Retenu en production** : architecture `cockpit.exe` embarqué, `fetch()` SSE, `CrossOriginProtection` (`ADR-008`, `ADR-009`, `ADR-010`, `TST-09`). | [Cockpit/README.md](../Cockpit/README.md), [Cockpit/web/e2e/cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts) |

---

### 7.3 Annexe A.3 Comparaisons d'outils et arbitrage Build vs Buy

Les deux arbitrages technologiques majeurs de `Fib` (pilote Web local et moteurs haute échelle `GPU/engines/`) sont évalués sur une grille pondérée cohérente (total `100 %`, notes sur `5`).

#### Arbitrage #1 — Interface de pilotage local `FibCockpit` (`ADR-002`, `ADR-008`, `ADR-009`)

| Critère pondéré | Poids | Option A : Electron / Tauri + serveur Node | Option B : CLI pur + scripts ad hoc | Option C (retenue) : `cockpit.exe` Go `0-dep` + `//go:embed` React/Vite | Observations et preuves vérifiées |
|---|---|---|---|---|---|
| **Adéquation fonctionnelle et UX multi-moteurs** | `25 %` | `4,5` | `2,0` | `4,8` | Option C couvre les 7 vues, `#studio` comparatif, `ColabConfirmModal` `<dialog>`, thèmes WCAG AA/AAA et `BigInt`. |
| **NFRs (empreinte, démarrage, zéro runtime tiers)** | `20 %` | `2,5` | `5,0` | `4,8` | Option C évite Chromium embarqué (`> 150 Mo`) et tout runtime Node ; démarrage instantané, `fetch()` SSE `< 50 ms`. |
| **Sécurité, confinement local et chaîne logistique** | `25 %` | `2,5` | `4,5` | `5,0` | Option C : `0` dép. Go, `0` `go.sum`, `CrossOriginProtection`, `os.OpenRoot`, CSP `'self'`, `0` CDN (`TST-07`, `TST-09`). |
| **TCO complet, maintenance et coûts de sortie** | `15 %` | `2,0` | `4,5` | `4,7` | Option C : `0 $` licence, `2` dép. prod npm (`react`/`react-dom`), `0` risque CVE backend tiers. |
| **Portabilité Windows 11 / WSL2 / Linux** | `15 %` | `3,5` | `4,5` | `4,5` | Option C compile nativement en binaire unique sous Windows et Linux (`embed_dev.go` pour build pur Go). |
| **Score pondéré total (`/5`) et ADR liée** | `100 %` | **`3,08`** | **`3,98`** | **`4,79`** | **Option C retenue** — actée dans `ADR-002`, `ADR-008`, `ADR-009` et validée par `POC-04`. |

#### Arbitrage #2 — Noyaux calculatoires très grande échelle `GPU/engines/` (`ADR-002`, `ADR-005`)

| Critère pondéré | Poids | Option A : `libgmp` + `libcufft` + `liburing` | Option B : Pur Go `math/big` sans CUDA | Option C (retenue) : Workers C++20/CUDA `0` lib externe (`NTT 15-smooth 3×64` + syscalls `io_uring`) | Observations et preuves vérifiées |
|---|---|---|---|---|---|
| **Exactitude entière et contrôle OOC `K2`** | `25 %` | `3,5` | `4,5` | `5,0` | `libcufft` est flottant (`float64`) et inadapté à l'arithmétique exacte sans perte ; Option C garantit CRT Garner 192b exact (`28,09` bits de marge). |
| **Performance GPU / OOC (`100B`..`500B+`)** | `25 %` | `4,0` | `1,5` | `4,9` | Option C : `F(100B)` `22,43 s`, `F(500B)` `25m 33,7 s`, `GPU-Garner 19,35 ms`, `0` spill PTX (`POC-02`). |
| **Sécurité, reproductibilité et déploiement Colab** | `20 %` | `2,0` | `5,0` | `4,8` | Option C compile en 1 commande (`-arch=native`) sur VM Colab éphémère sans installer de paquets système (`ldd` `0` lib externe). |
| **TCO, licences et absence de verrouillage** | `15 %` | `3,0` | `5,0` | `4,8` | Option C : 100 % Apache-2.0 propre, zéro contrainte LGPL/propriétaire de bibliothèques partagées (alors que `gmp` reste opt-in dans `CPU/`). |
| **Maintenabilité et testabilité (`gcov`, ASan/TSan)** | `15 %` | `3,5` | `5,0` | `4,3` | Option C demande une rigueur C++20/CUDA mais atteint **`93,60 %`** `gcov` C++20 (`50/50` ASan, `9/9` TSan), **`91,48 %`** CUDA host et `0` erreur `compute-sanitizer` (`TST-04`). |
| **Score pondéré total (`/5`) et ADR liée** | `100 %` | **`3,25`** | **`4,00`** | **`4,80`** | **Option C retenue** — actée dans `ADR-002`, `ADR-005` et décision locale [GPU 0001](../GPU/docs/adr/0001-architecture-fibtitan.md). |

---

### 7.4 Annexe A.4 Fournisseurs, partenaires et approvisionnement IT RFx

#### Inventaire des fournisseurs et écosystèmes externes clés

| Fournisseur / Écosystème | Rôle ou composant fourni | Licence / Modèle et engagements | Point d'escalade / Canal technique | Échéance et stratégie de réversibilité (*Exit strategy*) |
|---|---|---|---|---|
| **GitHub (Microsoft)** | Hébergement Git public (`agbruneau/Fibonacci`), exécution CI GitHub Actions (`13` jobs `ubuntu-latest`/`ubuntu-24.04-arm`/`windows-latest`, `DEP-07`) et attestations SLSA v1 Build L2 (`release.yml`). | Plan open-source public ; pas de SLA financier contractuel ; `permissions: contents: read` par défaut. | GitHub Status & Support ; miroir local Git complet. | Réversibilité immédiate : `Makefile`, [scripts/check.sh](../scripts/check.sh), [scripts/check.ps1](../scripts/check.ps1) et `scripts/test-wasm-verifier.{sh,ps1}` reproduisent 100 % des portes hors CI (migration GitLab/Forgejo triviale). |
| **Google Cloud / Google Colab** | Accélérateurs GPU éphémères opt-in (`T4`/`L4`/`A100`/`H100`/`G4`), authentification ADC et `google-colab-cli >= 0.8.1` (`DEP-04`). | Facturation à l'usage en Compute Units (CU), best-effort sans SLA de disponibilité GPU (`HTTP 503` fréquents, proxy `60 min`). | Documentation Google Cloud / Colab et issues `google-colab-cli`. | Réversibilité totale à coût nul : `0 CU` par défaut (`ADR-007`), aucune donnée persistée dans Colab, remplacement possible par toute VM Linux SSH/CUDA via l'interface `Client` de `Colab/internal/colabcli`. |
| **NVIDIA (CUDA Toolkit & pilotes)** | Compilateur `nvcc 13.0+`, `compute-sanitizer`, pilote WDDM/WSL2 pour RTX 5080 et GPU datacenter (`DEP-02`). | Licence gratuite CUDA Toolkit EULA (`--cudart static`, zéro bibliothèque propriétaire tierce). | NVIDIA Developer / CUDA Toolkit releases. | Repli complet sur `CPU/` (`fibcalc`) et `fibtitan-cpu` (C++20 `x86-64-v3`/`armv8.2-a`) sans CUDA ; portage futur HIP/ROCm isolé dans `GPU/engines/cuda/`. |
| **Microsoft (Windows 11 & WSL2)** | Système hôte Windows 11, sous-système WSL2 Ubuntu 24.04 (`ext4` `SparseFile`, `Job Object`, `DEP-03`). | Licence OS poste de travail ; cycle de support Windows 11 / Ubuntu LTS 24.04. | Windows Update / dépôts Ubuntu LTS. | Tous les modules (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) compilent et s'exécutent nativement sous Linux pur sans Windows ni WSL2. |
| **Écosystèmes Open Source (Go, GCC, Node/pnpm, React, Vite, Playwright)** | Compilateurs Go `1.26+` / `g++ 13+` (`DEP-01`), chaîne de build/test web (`DEP-05`) et 8 dépendances confinées à `CPU/` (`DEP-06`). | Licences permissives (BSD-3-Clause, MIT, Apache-2.0, LGPL opt-in `libgmp`). | Suivi CVE via `govulncheck@v1.7.0` et lockfiles (`CPU/go.sum`, `Cockpit/web/pnpm-lock.yaml`). | Politique `0-dep` sur `GPU`/`Colab`/`Cockpit` ; Node/pnpm absent du runtime `cockpit.exe` (`ADR-008`). |

#### Cadre RFx applicable aux futurs achats matériels ou capacité GPU

Aucun appel d'offres commercial n'est en cours pour la version `2.0.0` (exécution locale + Colab/SSH à la demande). Si le projet engage ultérieurement l'acquisition d'une station NVMe Profil B (`>= 1 To`, `ISS-02`) ou d'une capacité GPU dédiée (`A100-80` / `H100` / `G4` hors Colab), la sélection suivra le cadre standard :

| Type de document | Usage prévu pour `Fib` | Objectif principal | Livrable attendu du fournisseur |
|---|---|---|---|
| **RFI** (*Request for Information*) | Veille sur hébergeurs GPU bare-metal / NVMe haute endurance TBW. | Comparer compatibilité CUDA `sm_80..sm_120`, `io_uring`, `ext4` et absence de verrouillage `seccomp`. | Fiches matérielles, disponibilité GPU, politique réseau/egress. |
| **RFP** (*Request for Proposal*) | Sélection d'une capacité de calcul dédiée pour campagnes `F(1T)..F(4,39T)`. | Vérifier débits soutenus NVMe (`>= 3–5 Go/s`), VRAM réelle, sécurité d'isolation et TCO complet. | Architecture proposée, preuves de débit disque, engagements d'accès et sortie. |
| **RFQ** (*Request for Quotation*) | Achat de matériel standardisé (SSD NVMe Gen4/Gen5 `>= 2 To`, haute endurance DWPD/TBW). | Comparer prix unitaire, garantie constructeur et endurance TBW certifiée. | Devis ferme, fiche d'endurance TBW et délai de livraison. |

#### Liste de contrôle des 8 contributions de l'architecte pour un futur RFP

- [x] **1. Compréhension des exigences** : profils `R2`/`R3`, débits NVMe `>= 3–5 Go/s`, `io_uring` et endurance TBW déjà formalisés (`NFR-001`, `NFR-004`, `NFR-006`).
- [x] **2. Conception préliminaire** : compatibilité `--spill-dir` Profil B et absence de refactoring applicatif vérifiées (`ADR-006`).
- [x] **3. Alignement conformité et licences** : compatibilité Apache-2.0 / CUDA EULA et absence de données réglementées confirmées (`CON-01`).
- [x] **4. Estimation des ressources** : enveloppes RAM, VRAM et disque calculées en arithmétique 128 bits par `fibtitan plan` (`REQ-07`).
- [x] **5. Évaluation des risques** : risques `RSK-01`, `RSK-03`, `RSK-05`, `RSK-06` et `RSK-08` quantifiés en §7.1.
- [x] **6. Documentation technique** : présente architecture de référence (`§4`–`§6`) prête comme annexe technique.
- [x] **7. Stratégie de tarification et TCO** : comparaison CU Colab vs matériel local amorti documentée en §4.7 et §7.3.
- [x] **8. Validation technique par preuve** : exigence contractuelle d'exécuter `fibtitan doctor`, `fibtitan plan` et `scripts/test-interop.sh` avant acceptation.

---

### 7.5 Annexe A.5 Registre des preuves déterministes vérifiées

> **Portée du profil actif** : Le profil runtime `GENAI / AGENTIC AI` est **Non applicable (`N/A`)** — la plateforme `Fib` n'embarque ni modèle IA, ni *prompt*, ni index RAG, ni serveur MCP/A2A au runtime. Cette annexe recense en contrepartie les **10 familles de preuves déterministes versionnées** qui attestent l'exactitude, la sécurité, la performance et la conformité architecturale de la version `2.0.0`.

| Catégorie de preuve déterministe | Version / Jalon vérifié | Emplacement versionné dans le dépôt | Preuves et métriques liées | Propriétaire | Date de vérification |
|---|---|---|---|---|---|
| **1. Bijection Clean Architecture DAG (4 modules)** | `v2.0.0` (`24/49`, `11/13/4`, `9/10/5`, `10/22/2`) | [CPU/internal/arch_test.go](../CPU/internal/arch_test.go), [GPU/internal/arch_test.go](../GPU/internal/arch_test.go), [Colab/internal/arch_test.go](../Colab/internal/arch_test.go), [Cockpit/internal/arch_test.go](../Cockpit/internal/arch_test.go) | `TST-02`, `MET-08`, `ADR-001`, `D-PGM-16` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **2. Invariants AST, sécurité, `verify_docs.go` et `0-dep`** | `v2.0.0` (`44` gardes AST : `SEC-EXEC-01`, `0` `go.sum` `GPU`/`Colab`/`Cockpit`, `0` `package.json` `GPU/`, garde `STR-02`, `0` `//nolint`, `verify_docs.go` `6/6` + `--self-test` `6/6`) | [CPU/internal/invariants_test.go](../CPU/internal/invariants_test.go), [GPU/internal/invariants_test.go](../GPU/internal/invariants_test.go), [Colab/internal/invariants_test.go](../Colab/internal/invariants_test.go), [Cockpit/internal/invariants_test.go](../Cockpit/internal/invariants_test.go), [scripts/verify_docs.go](../scripts/verify_docs.go) | `TST-02`, `TST-07`, `MET-07`, `ADR-002`, `ADR-010`, `STR-02` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **3. Corpus de vecteurs dorés et interopérabilité croisée** | `FIBC` v1 + `LUCC` v1 + `TitanCert v1.1/v1.2` (`26` CPU + `12` GPU [`6 .fibc` + `6 .lucc`] + `24` `sci` + `9` indices `LUCC`/`pair` + `3` témoins `PROTO-04`) ; `[MESURÉ]` `F(10B)` `pair` local `CPU` (`11,41 s`) × `GPU CUDA` (`2,72 s`, `2,27 GiB`, `lucc_sha256=2938c1eb…ace20d`, `CERT_COMPARE: MATCH`, `0 CU`, `0 o` `D-08`) | [scripts/test-interop.sh](../scripts/test-interop.sh), [scripts/test-interop.ps1](../scripts/test-interop.ps1), [CPU/internal/fibonacci/testdata/fibonacci_golden.json](../CPU/internal/fibonacci/testdata/fibonacci_golden.json), [GPU/contracts/fib_94.fibc](../GPU/contracts/fib_94.fibc), [GPU/contracts/lucas_93.lucc](../GPU/contracts/lucas_93.lucc) | `TST-03`, `MET-04`, `ADR-003`, `ADR-004`, `RSK-PGM-11` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **4. Baselines de performance `CPU/`, ASM `ADR-0018`, 32 bits et fuzzing** | `v2.0.0` (`go1.27.5`, `3ee7735` geomean `1,825 ms`, `ADR-0017` `100B`, `ADR-0018` `-56,75 %` NTT ASM `amd64`/`arm64`, couverture `92,0 %`, `GOARCH=386` `24/24` PASS, `7/7` fuzzers `6,11M` exéc.) | [CPU/docs/audits/bench-baseline.txt](../CPU/docs/audits/bench-baseline.txt), [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), [CPU/docs/adr/0018-ntt-asm-amd64-arm64.md](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md) | `TST-01`, `TST-05`, `TST-06`, `MET-01`, `MET-10`, `POC-01` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **5. Preuves natives C++20 / CUDA, `F(500B)` OOC et vérificateur WASM** | `v2.0.0` (Go `93,5–93,7 %`, C++20 `50/50` ASan + `9/9` TSan + `93,60 %` gcov, CUDA `300/300` `0` spill + `91,48 %` host + `compute-sanitizer` `0/0/0`, `3/3` fuzzers `11,8M` exéc., WASM `titancert.wasm` Playwright `5/5`, `0 o` `D-08`) | [GPU/README.md](../GPU/README.md), [GPU/contracts/m1_parity_test.go](../GPU/contracts/m1_parity_test.go), [GPU/contracts/m2_ooc_test.go](../GPU/contracts/m2_ooc_test.go), [GPU/engines/cuda/Makefile](../GPU/engines/cuda/Makefile), [scripts/test-wasm-verifier.ps1](../scripts/test-wasm-verifier.ps1) | `TST-04`, `TST-05`, `TST-06`, `TST-08`, `TST-09`, `MET-01`..`MET-03`, `POC-02` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **6. Preuve FinOps, `--provider ssh` et parité 3 voies `F(10B)`** | `v2.0.0` (`C3` `0,04 CU` run / `0,07 CU` campagne `0` orphelin ; `J4` `--provider ssh` `USD/h` ; Go `91,4 %`, `109/109` Linux) | [Colab/README.md](../Colab/README.md), [Colab/scripts/remote_smoke_optin.sh](../Colab/scripts/remote_smoke_optin.sh), [Colab/scripts/ssh_smoke_optin.sh](../Colab/scripts/ssh_smoke_optin.sh) | `TST-01`, `TST-06`, `TST-10`, `MET-04`, `MET-06`, `POC-03` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **7. Preuves frontend Vitest et E2E Playwright `cockpit.exe`** | `v2.0.0` (`FibCockpit v1.3` + Lucas/`TitanCert v1.2` : Go `91,5–91,6 %`, Vitest `54/54` `94,72 %` lignes, Playwright `10/10` `14,3 s` `0 CU / 0 USD`, `22` routes) | [Cockpit/README.md](../Cockpit/README.md), [Cockpit/web/e2e/cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts), [Cockpit/web/vitest.config.ts](../Cockpit/web/vitest.config.ts) | `TST-01`, `TST-09`, `MET-05`, `MET-07`, `POC-04` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **8. Contrôles sécurité loopback, CSRF, OpenSSH, tickets et `os.OpenRoot`** | `SEC-CKP-01..05`, `EF-CKP-08`, `SEC-P5-01..02`, `SEC-P6-01..04`, `0` CVE `govulncheck` (`4/4` modules) | [Cockpit/internal/api/middleware.go](../Cockpit/internal/api/middleware.go), [Cockpit/internal/artifacts/artifacts.go](../Cockpit/internal/artifacts/artifacts.go), [Cockpit/internal/domain/validate.go](../Cockpit/internal/domain/validate.go), [Colab/internal/colabcli/ssh_client.go](../Colab/internal/colabcli/ssh_client.go) | `TST-07`, `MET-07`, `THR-01`..`THR-08` | Mainteneur (`agbruneau`) | `2026-12-28` |
| **9. Intégration continue 13 jobs, release SLSA v1 Build L2 et outils épinglés 4 voies** | `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `ubuntu-24.04-arm` (`+2` jobs ARM64), `wasm-verifier-gate`, `release.yml` (actions SHA 40 hex, SBOM CycloneDX 1.5, SLSA v1 Build L2), `0 CU / 0 USD` | [ci.yml](../.github/workflows/ci.yml), [release.yml](../.github/workflows/release.yml), [CPU/Dockerfile](../CPU/Dockerfile), [CPU/scripts/tools.env](../CPU/scripts/tools.env), [GPU/scripts/tools.env](../GPU/scripts/tools.env), [Colab/scripts/tools.env](../Colab/scripts/tools.env), [Cockpit/scripts/tools.env](../Cockpit/scripts/tools.env) | `TST-01`, `TST-04`, `TST-05`, `TST-10`, `MET-08`, `D-PGM-15`, `D-PGM-16` | Mainteneur / CI | `2026-12-28` |
| **10. Gouvernance documentaire HITL (rédaction du SAD)** | SAD `v2.0.0` (journal d'assistance IA et audit indépendant `J1`–`J7`) | Présent document (`§8.2`, `§8.3`) et registre des 20 ADRs locales (`CPU/docs/adr/`, `GPU/docs/adr/`) | `MET-08`, `§8.2` | Mainteneur (`agbruneau`) | `2026-12-28` |

---

### 7.6 Annexe A.6 Glossaire, langage ubiquitaire et références croisées

#### Glossaire métier (*Ubiquitous Language*) et sigles techniques

| Terme / Sigle | Définition retenue dans la plateforme `Fib` |
|---|---|
| **ADC** | *Application Default Credentials* — mécanisme d'authentification Google Cloud utilisé par `google-colab-cli` (`4` scopes vérifiés par `fibcolab auth-check` à `0 CU`). |
| **ADR** | *Architecture Decision Record* — enregistrement immuable d'une décision d'architecture (`ADR-001`..`ADR-010` transversales en §1.7 ; `20` décisions locales : `18` dans `CPU/docs/adr/` `0001`–`0018` et `2` dans `GPU/docs/adr/` `0001`–`0002`). |
| **AI-DLC / SDLC** | *AI-Driven Development Life Cycle* / *Software Development Life Cycle* — dans `Fib`, l'AI-DLC encadre uniquement l'assistance documentaire et d'audit sous contrôle humain (`§5.8`, `§8.2`), sans IA au runtime. |
| **ARC-07** | Convention normative des codes de sortie de `fibtitan` et `fibcolab` : `0` (OK), `2` (usage/budget/consentement), `3` (échec vérification/crypto/format), `4` (ressources/IO/FS/infra), `5` (timeout/annulation). |
| **`B_leaf_GPU`** | Taille maximale d'opérande feuille (en limbes 64 bits) traitée en une seule passe NTT GPU sous contrainte VRAM (ex. `3 << 26` = `1,50 GiB` sur RTX 5080 16 Go WDDM ; jusqu'à `10,00 GiB` sur `G4-96`). |
| **Binet `832` bits** | Oracle analytique à haute précision utilisé par `VerifyTopLimbsBinet` pour vérifier les limbes de tête de $F(N)$ sans recalculer l'entier complet ni utiliser `float64`. |
| **`BoundarySHA256`** | Empreinte SHA-256 canonique (domaine `"FIBTITAN-BOUNDARY-V1"`) scellant `n`, `bitlen`, `limbs` et les fenêtres de tête/queue (`<= 8` limbes chacune). |
| **Commit-Then-Challenge** | Protocole IPC JSONL v4 (`GPU/internal/protocol`) où le worker natif s'engage sur `COMMIT_ITEM` *avant* que l'hôte Go ne tire `16..32` premiers aléatoires CSPRNG 63 bits (`CHALLENGE_ITEM`), interdisant la triche précalculée. |
| **CU** | *Compute Unit* — unité de facturation Google Colab. Politique stricte de `Fib` : **`0 CU`** par défaut en local et en CI ; toute dépense exige consentement explicite (`--yes-spend-cu` / `confirm_spend_cu`) et plafond `--max-cu`. |
| **`D-08`** | Décision normative de **zéro empreinte disque persistante par défaut** : aucun fichier `.fibc`/`.lucc`, spill OOC ou checkpoint n'est conservé après exécution hors opt-in explicite (`ADR-006`). |
| **DAG** | *Directed Acyclic Graph* — graphe orienté acyclique utilisé à la fois pour verrouiller la Clean Architecture des 4 modules (`arch_test.go`) et pour planifier les multi-cibles (`Milestone DAG` dans `GPU/internal/dag`). |
| **Ed25519 (`/dev/shm` `0600`)** | Signature cryptographique opt-in des certificats `TitanCert v1.1/v1.2` et checkpoints ; sur Colab, la graine privée `32 o` est injectée directement en mémoire vive `/dev/shm` en mode `0600` puis écrasée de zéros à la libération. |
| **Fast Doubling (Takahashi)** | Algorithme $O(\log N)$ de calcul de $F(N)$ réduisant chaque bit intérieur à 2 élévations au carré (récurrence de Takahashi) et 1 seul produit final. |
| **`FIBC` v1** | Format binaire canonique sans base 10 de `Fib` : en-tête `24` octets (`"FIBC"`, `version=1`, `n`, `bitlen`) suivi de `L` limbes `uint64` *little-endian* (`24 + 8L` octets, `ADR-003`). |
| **Garner `192` bits (CRT)** | Recombinaison exacte par théorème des restes chinois des 3 résidus premiers 64 bits (`P1`, `P2`, `P3`) de la NTT (exécutée en parallèle CPU ou sur GPU en `19,35 ms` mesurés). |
| **HITL** | *Human-in-the-Loop* — validation, vérification factuelle et approbation humaine obligatoires pour tout artefact d'architecture assisté par IA (`§8.2`). |
| **`io_uring` & `PUNCH_HOLE`** | Primitives Linux utilisées en `O_DIRECT` dans `SlabFile` (syscalls directs sans `liburing`) et libération immédiate de blocs disque (`FALLOC_FL_PUNCH_HOLE`) pour borner le pic disque OOC. |
| **`Job Object` / `wsl_supervisor.py`** | Mécanismes de supervision coopérative Windows 11 (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) et WSL2 (`201` lignes : `os.setsid()` + surveillance `stdin` + `SIGTERM`/`SIGKILL` + inventaire/purge `/var/tmp/fibcockpit/`) garantissant `0` zombie (`ADR-010`). |
| **`LUCC` v1** | Trame binaire canonique de la suite de Lucas $L(N)$ : en-tête `24` octets (`"LUCC"`, `version=1`, `n`, `1 <= bitlen <= 2^61`) + `L` limbes `uint64` LE (`24 + 8L` o), domaine `"FIBTITAN-LUCAS-BOUNDARY-V1"`, `6` vecteurs dorés `GPU/contracts/lucas_*.lucc`, mode bi-trame `pair` (`FIBC`+`LUCC`, [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)). |
| **Merkle RFC 6962 (`16 MiB`)** | Arbre de hachage en streaming $O(1)$ RAM sur blocs de `16 MiB` (défaut synchronisé entre les 4 modules) permettant des preuves d'inclusion $O(\log C)$ (`merkle_proof`, inspecteur SVG `MerkleProofTree`) sans charger le résultat complet en mémoire. |
| **NFR / SLI / SLO / SLA** | *Non-Functional Requirement* / *Service-Level Indicator* / *Objective* / *Agreement* — cadrage mesurable de la qualité et des seuils opérationnels (`§2.5`, `§6.4`, `§6.5`). |
| **NTT `3×64` (`5-smooth` / `15-smooth`)** | Transformée de Fourier discrète exacte modulo trois grands premiers 64 bits (`P1`, `P2`, `P3`) : longueurs `5-smooth` dans `CPU/` (`>= 192M` mots, accélérée par `20` noyaux ASM BMI2/ADX `amd64` + `20` `arm64`, `ADR-0018`) et longueurs `15-smooth` dans `GPU/` (têtes Winograd-3/5). |
| **OOC (`R3`) / Toom / `SB2x2` / `SB3x3`** | Calcul *Out-of-Core* (`R3`) décomposant les produits dépassant `B_leaf_GPU` via une chaîne Toom-Cook `{6,5,4,3,2}` et des racines compactes *Schoolbook* `2×2`/`3×3` sur `SlabFile` (chaîne I/O 3 étages `io_uring_direct` → `DirectPreadPoolEngine O_DIRECT` → `buffered_fadvise`). |
| **Pell (identité de)** | Identité algébrique $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ vérifiée sur `M1`/`M2` et chaque premier de défi 63 bits (`lucas_identity_ok` dans `TitanCert v1.2`). |
| **`PROTO-04`** | Discipline de témoins négatifs automatisés prouvant que chaque garde ou validateur (`verify_docs.go --self-test`, `RejectViolations`, `0 zmm`, `test-interop` étape 9, WASM verifier test 5) rejette réellement une faute injectée. |
| **RTO / RPO** | *Recovery Time Objective* (délai maximal de rétablissement) / *Recovery Point Objective* (perte de travail maximale tolérée, bornée par les checkpoints `--resume` en `R3`). |
| **`sci61`** | Algorithme déterministe de notation scientifique en $O(1)$ sans `float64` ni base 10 (`1..34` chiffres significatifs, arrondi *half-to-even*, arithmétique d'intervalles `bf768` sur `61` niveaux). |
| **`SEC-EXEC-01`** | Invariant de sécurité vérifié par AST interdisant toute invocation de shell (`cmd /c`, `powershell -c`, `bash -c`, `sh -c`) ou construction brute `exec.Cmd{}` dans le code Go de production. |
| **`SessionLease` & `leases.json`** | Contrat Go de cycle de vie d'une session Colab garantissant la purge `/dev/shm` + `/tmp` et l'appel `StopSession` (`3` retries), doublé d'un registre local persistant contre les sessions orphelines `[?] <endpoint>`. |
| **SLSA v1 Build L2 & SBOM CycloneDX 1.5** | Provenance cryptographique de build et nomenclature logicielle générées par `.github/workflows/release.yml` (100 % actions épinglées SHA 40 hex, double build `fibcalc`, `4` SBOM JSON), vérifiables via `gh attestation verify <archive> --repo agbruneau/Fibonacci`. |
| **STRIDE** | Méthode de modélisation des menaces (*Spoofing, Tampering, Repudiation, Information Disclosure, Denial of Service, Elevation of Privilege*) appliquée en §4.6 (`THR-01`..`THR-10`). |
| **TBW** | *Terabytes Written* — endurance cumulative en écriture d'un SSD NVMe, suivie avant et après les campagnes OOC multi-téra (`MET-03`, `MET-10`, `RSK-03`, `fibtitan campaign`). |
| **`TitanCert v1.1 / v1.2`** | Attestation cryptographique JSON compacte (`<= 4 KiB` en `fib`/`lucas`, `<= 6 KiB` en `pair`) unifiant empreintes `FIBC`/`LUCC`/`Boundary`, `sci`, témoins `M1`/`M2`, Cassini, identité de Pell (`v1.2`), `16..32` défis 63b, Merkle `16 MiB`, métriques d'exécution et signature Ed25519 opt-in (`ADR-004`, `GPU ADR-0002`). |
| **`titancert-wasm`** | Vérificateur cryptographique public WebAssembly `0-dep` (`GPU/cmd/titancert-wasm`, DAG `GPU` `11/13/4`) et portail statique hors-ligne (`GPU/web/verifier/`, `0` `package.json`, `0` CDN, `File.slice()` `16 MiB` $O(1)$ RAM, Playwright `5/5`). |
| **WDDM** | *Windows Display Driver Model* — modèle de pilote graphique Windows 11 qui plafonne l'allocation VRAM utilisable sous WSL2 autour de `12,0–12,5 GiB` sur une RTX 5080 Laptop 16 Go (`ASM-02`, `RSK-05`). |

#### Références croisées vers la documentation autoritaire du dépôt

| Domaine | Documents sources vérifiés (liens relatifs depuis `Architecture/`) |
|---|---|
| **Monorepo, CI, release et interop** | [README.md](../README.md), [NOTICE](../NOTICE), [Makefile](../Makefile), [ci.yml](../.github/workflows/ci.yml), [release.yml](../.github/workflows/release.yml), [scripts/verify_docs.go](../scripts/verify_docs.go), [scripts/check.sh](../scripts/check.sh), [scripts/check.ps1](../scripts/check.ps1), [scripts/test-interop.sh](../scripts/test-interop.sh), [scripts/test-interop.ps1](../scripts/test-interop.ps1), [scripts/test-wasm-verifier.sh](../scripts/test-wasm-verifier.sh), [scripts/test-wasm-verifier.ps1](../scripts/test-wasm-verifier.ps1), [scripts/campaign-win.ps1](../scripts/campaign-win.ps1) |
| **Moteur `CPU/` (`FibCalc`)** | [CPU/README.md](../CPU/README.md), [CPU/Dockerfile](../CPU/Dockerfile), [CPU/docs/ARCH.md](../CPU/docs/ARCH.md), [CPU/docs/PERFORMANCE.md](../CPU/docs/PERFORMANCE.md), [CPU/docs/TESTING.md](../CPU/docs/TESTING.md), [CPU/docs/CALIBRATION.md](../CPU/docs/CALIBRATION.md), [CPU/docs/PORTABILITY.md](../CPU/docs/PORTABILITY.md), [CPU/CONTRIBUTING.md](../CPU/CONTRIBUTING.md), [CPU/docs/audits/INDEX.md](../CPU/docs/audits/INDEX.md), [CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md](../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md), [CPU/docs/adr/0018-ntt-asm-amd64-arm64.md](../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md) |
| **Moteur `GPU/` (`FibTitan`)** | [GPU/README.md](../GPU/README.md), [GPU/docs/adr/0001-architecture-fibtitan.md](../GPU/docs/adr/0001-architecture-fibtitan.md), [GPU/docs/adr/0002-lucas-lucc-titancert-v12.md](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md), [GPU/Makefile](../GPU/Makefile), [GPU/cmd/titancert-wasm/verifier.go](../GPU/cmd/titancert-wasm/verifier.go), [GPU/web/verifier/index.html](../GPU/web/verifier/index.html), [GPU/engines/cpu/Makefile](../GPU/engines/cpu/Makefile), [GPU/engines/cuda/Makefile](../GPU/engines/cuda/Makefile) |
| **Orchestrateur `Colab/` (`FibColab`)** | [Colab/README.md](../Colab/README.md), [Colab/scripts/remote_smoke_optin.sh](../Colab/scripts/remote_smoke_optin.sh), [Colab/scripts/ssh_smoke_optin.sh](../Colab/scripts/ssh_smoke_optin.sh), [Colab/notebooks/fibcolab_ondemand.ipynb](../Colab/notebooks/fibcolab_ondemand.ipynb) |
| **Interface `Cockpit/` (`FibCockpit`)** | [Cockpit/README.md](../Cockpit/README.md), [Cockpit/web/package.json](../Cockpit/web/package.json), [Cockpit/web/e2e/cockpit.spec.ts](../Cockpit/web/e2e/cockpit.spec.ts) |

---

## 8. Gouvernance du cycle de vie du SAD et listes de contrôle

### 8.1 Cycle de vie du SAD et intégration au workflow d'ingénierie

Le présent SAD est versionné directement dans le dépôt Git (`Architecture/Solution Architecture Document - SAD.md`) aux côtés du code source, des `20` ADRs locales (`18` CPU + `2` GPU) et des workflows CI/Release. Tout changement architectural structurant (nouveau module, évolution de `FIBC` v1 / `LUCC` v1 / `TitanCert v1.1-v1.2`, modification d'un DAG `arch_test.go`, nouveau profil GPU ou exécution de la campagne OOC `F(1T)+`) impose la mise à jour conjointe du SAD, des diagrammes `D01`..`D14` et des tables de traçabilité dans le même flux Git afin que le **système exécuté**, les **décisions approuvées** et la **documentation** demeurent synchronisés.

#### Les 7 phases du cycle de vie du SAD `Fib` intégré au workflow Git et CI (`D13`)

```mermaid
flowchart LR
    P1["1. Initiation - Mandat, profil GREENFIELD et périmètre"]
    P2["2. Collecte d'exigences - REQ, NFR, ASM, CON, DEP"]
    P3["3. Rédaction - Vues, ADR-001..010, D01..D14 et preuves"]
    P4["4. Revue et rétroaction - Audit indépendant et verify_docs 6/6"]
    P5["5. Finalisation - Baseline v2.0.0 et signature mainteneur"]
    P6["6. Implantation - Portes check, test-interop, WASM verifier et CI 13 jobs"]
    P7["7. Maintenance continue - Évolution Git, ADR et campagnes OOC"]

    P1 --> P2
    P2 --> P3
    P3 --> P4
    P4 --> P5
    P5 --> P6
    P6 --> P7
    P7 -.->|"Nouvelle ADR, campagne OOC 1T+ ou évolution CI"| P2
```

| Phase | Objectif principal dans `Fib` | Sections SAD visées | Porte de sortie et validation | Responsable |
|---|---|---|---|---|
| **1. Initiation** | Confirmer le mandat, le profil unique `GREENFIELD` et le périmètre des 4 modules (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`). | §0, §1.1–§1.3 | Cadrage validé, profils inactifs élagués | Mainteneur / Architecte (`agbruneau`) |
| **2. Collecte d'exigences** | Extraire de façon factuelle `REQ-01`..`REQ-12`, `NFR-001`..`NFR-009`, `ASM`, `CON`, `DEP` depuis le code, les spécifications et la CI. | §1.4–§1.6, §2 | Aucune supposition présentée comme fait vérifié | Mainteneur / Architecte (`agbruneau`) |
| **3. Rédaction** | Produire les 12 vues retenues, `ADR-001`..`ADR-010`, `D01`..`D14`, livraison, exploitation et annexes de preuves. | §3 à §7 | Ébauche complète, `0` balise gabarit résiduelle | Architecte (avec assistance IA encadrée §8.2) |
| **4. Revue et rétroaction** | Soumettre le SAD assemblé à la vérification automatisée (`scripts/verify_docs.go` `6/6` + `--self-test`, `scripts/check.{ps1,sh}` `-RootOnly`/`--root-only` : liens relatifs, ancres TDM GFM, DAGs, barèmes, Fermat) et à l'audit factuel indépendant. | Toutes | `0` erreur bloquante, enjeux ouverts consignés (`ISS-01`..`ISS-05`) | Vérificateur indépendant et mainteneur |
| **5. Finalisation** | Intégrer les corrections, figer la référence `2.0.0` (*baseline*) et consigner l'approbation HITL en §0.1 et §8.2. | §0.1, §8.2, §8.3 | Approbation formelle enregistrée dans Git | Mainteneur (`agbruneau`) |
| **6. Implantation** | Faire respecter les invariants architecturaux par les portes automatiques (`arch_test.go`, `invariants_test.go`, `scripts/check.sh`, `scripts/check.ps1`, `scripts/test-wasm-verifier.{sh,ps1}`, `ci.yml`, `release.yml`). | §4, §5 | 13/13 jobs CI + `release.yml` verts (`TST-01`..`TST-10`) | Mainteneur / CI GitHub Actions |
| **7. Maintenance continue** | Incrémenter la version du SAD à chaque nouvelle ADR, mise à niveau majeure ou clôture d'enjeu (`ISS-01`..`ISS-02`, campagne OOC `1T+`). | Toutes + ADRs | Version incrémentée, liens et métriques ré-audités | Mainteneur (`agbruneau`) |

---

### 8.2 Workflow de rédaction assisté par IA générative et gouvernance HITL

L'élaboration et la consolidation de cette version `2.0.0` du SAD ont appliqué le cycle critique ***Ask → Verify → Build → Explain → Apply*** : l'IA accélère l'inventaire factuel du dépôt, la structuration des vues et la vérification mécanique de cohérence, mais **n'exerce aucune autorité décisionnelle** et chaque chiffre ou chemin de fichier doit être prouvé directement dans le dépôt.

#### Workflow de rédaction assisté par IA générative et gouvernance HITL (`D14`)

```mermaid
flowchart LR
    IN["Sources autoritaires Fib - Code, ADRs, CI, release.yml, baselines"]
    DRAFT["Assistance IA contrôlée - Audits factuels, tranches et verify_docs"]
    ARCH["Validation architecte - Faits, statuts VÉRIFIÉ/MESURÉ/PROJETÉ, ADR"]
    REV["Revue indépendante - Vérificateur et contrôle mécanique 0 erreur"]
    PUB["Approbation HITL mainteneur - Commit Git versionné et piste d'audit"]
    FB["Rétroaction livraison, CI 13 jobs, release SLSA et campagnes OOC"]

    IN --> DRAFT
    DRAFT --> ARCH
    ARCH --> REV
    REV --> PUB
    PUB --> FB
    FB --> IN
```

#### Liste de contrôle obligatoire de gouvernance HITL

- [x] **Accès restreint aux dépôts approuvés uniquement** : audit conduit exclusivement en lecture sur le dépôt local `C:\Github\Fibonacci` avec les outils autorisés.
- [x] **Zéro fuite de données sensibles** : aucune donnée personnelle, aucun jeton ADC Google Cloud, aucune clé privée Ed25519 ni secret d'infrastructure lu ou transmis.
- [x] **Entrées autoritaires uniquement** : tous les faits proviennent des fichiers sources (`go.mod`, `arch_test.go`, `invariants_test.go`, `Makefile`, `ci.yml`, `release.yml`, `tools.env`, `docs/adr/`, `bench-baseline.txt`, `package.json`, `pnpm-lock.yaml`, ainsi que `PRD.md` et `PLAN.md` archivés dans l'historique Git).
- [x] **Discipline épistémique et gestion de l'incertitude** : distinction systématique entre `[VÉRIFIÉ]`, `[MESURÉ]` et `[PROJETÉ]` (`F(1T)..F(4,39T)` explicitement étiqueté `[PROJETÉ]`), et consignation transparente des enjeux ouverts (`ISS-01`..`ISS-05`).
- [x] **Garde-fou contre la fluidité textuelle** : contrôle mécanique continu par `scripts/verify_docs.go` (`6/6` + `--self-test` `6/6`) et `scripts/check.{ps1,sh}` (`-RootOnly`/`--root-only`), en continuité de la vérification initiale `verify_sad.py` (`v1.0.0`) : ancres TDM GFM, liens relatifs sur disque, compteurs DAG, taux Colab, seuil Fermat `704` mots et syntaxe Mermaid `D01`..`D14`.
- [x] **Traçabilité modèle, rôles et tranches** : chaque étape d'audit, de rédaction et de validation automatisée est consignée dans le journal ci-dessous.
- [ ] **Approbation humaine finale et signature de référence** : vérification finale des diagrammes et signature de la baseline `2.0.0` par le mainteneur (`agbruneau`) avant publication définitive sur `main`.

#### Journal de traçabilité d'assistance IA

| Section rédigée / mise à jour | Outil / Rôle d'assistance et référence | Sources autoritaires fournies | Vérifications factuelles et mécaniques effectuées | Approbateur humain | Date |
|---|---|---|---|---|---|
| **Audit factuel Phase 1 (`CPU/` & `GPU/`)** | Antigravity (swarm `repo-engines`, lecture seule) | `README.md`, `CPU/`, `GPU/`, `18` ADRs locales, `bench-baseline.txt`, `Makefile`, `ci.yml` | Inspection directe des fichiers sources (`0` fichier dépôt modifié) ; détection des micro-dérives `CPU/docs/ARCH.md`, `fermat.go` (seuil récursif Fermat `704` mots) et ligne `M3` de `GPU/README.md`. | Mainteneur (`agbruneau`, revue finale) | `2026-12-24` |
| **Audit factuel Phase 1 (`Colab/`, `Cockpit/` & CI)** | Antigravity (swarm `repo-platform`, lecture seule) | `Colab/`, `Cockpit/`, `Cockpit/web/`, `scripts/check.*`, `scripts/test-interop.*`, `ci.yml` | Inspection directe du code Go/TS/Python et du lockfile `pnpm-lock.yaml` (`0` fichier dépôt modifié) ; détection des micro-écarts `budget.go`, `validators.ts` et `bigint.ts`. | Mainteneur (`agbruneau`, revue finale) | `2026-12-24` |
| **Tranche 1 (§0, §1, §2, §3, TDM, `D01`..`D04`)** | Antigravity (swarm `architect`, profil `GREENFIELD`) | Gabarit SAD, décisions de cadrage, dossiers factuels Phase 1 | Contrôle de la numérotation `OBJ`/`CAP`/`REQ`/`NFR`/`ASM`/`CON`/`DEP`/`ADR`/`CMP`, cohérence §0.3 <-> `D01`..`D14`, élagage des profils inactifs. | Mainteneur (`agbruneau`, revue finale) | `2026-12-24` |
| **Tranche 2 (§4.1–§4.7, `D05`..`D12`)** | Antigravity (swarm `repo-engines`, profil `GREENFIELD`) | Dossiers factuels Phase 1, `CPU/`, `GPU/`, `Colab/`, `Cockpit/` | Contrôle des seuils algorithmiques, formats `FIBC`/`TitanCert`, interfaces `INT-01`..`INT-09`, menaces `THR-01`..`THR-10` et barèmes CU/TBW. | Mainteneur (`agbruneau`, revue finale) | `2026-12-24` |
| **Tranche 3 (§5, §6, §7, §8, `D13`..`D14`)** | Antigravity (swarm `repo-platform`, profil `GREENFIELD`) | Dossiers factuels Phase 1, `ci.yml`, `scripts/*`, `PRD.md` *(archivé)*, `PLAN.md` *(archivé)* | Contrôle de `TST-01`..`TST-10`, `MET-01`..`MET-10`, `ISS-01`..`ISS-05`, `RSK-01`..`RSK-08`, `POC-01`..`POC-04`, vérification sur disque de tous les chemins cités et syntaxe `D13`/`D14`. | Mainteneur (`agbruneau`, revue finale) | `2026-12-24` |
| **Assemblage et validation indépendante Phase 3** | Antigravity (swarm `architect` + `verifier` via `verify_sad.py`) | Tranches 1–3 assemblées dans `Architecture/Solution Architecture Document - SAD.md` | Exécution `verify_sad.py` (stdlib Python `3.14.11`) : `0` balise gabarit, `100 %` ancres TDM GFM, `14/14` blocs Mermaid valides, `0` erreur de colonnes, `0` référence orpheline, `100 %` chemins dépôt exacts. | Mainteneur (`agbruneau`, approbation finale) | `2026-12-24` |
| **Amorce `SAD v1.1.0` (jalon `J1` / `P1`)** | Antigravity (swarm `architect-core` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, code et docs `CPU/`, `GPU/`, `Colab/`, `Cockpit/` | Purge des `19` lignes de liens morts `{Colab,Cockpit}/{PRD,PLAN}.md`, clôture de `ISS-03c`, `ISS-04c` et `ISS-05b`, validation par `scripts/verify_docs.go` et portes `check.{sh,ps1}`. | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Incrément `SAD v1.1.0` (jalon `J2` / `P4`)** | Antigravity (swarm `architect-cloud-ui` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, [`.github/workflows/ci.yml`](../.github/workflows/ci.yml), `CPU/` et `GPU/` | Ajout des jobs CI `#11 cpu-arm64` et `#12 gpu-native-arm64` (`ubuntu-24.04-arm`, `0 CU / 0 USD`), clôture du volet repli `seccomp` d'`ISS-03b` (`DirectPreadPoolEngine` `O_DIRECT` + `io_backend_mode`), portage `arm64`/`aarch64` et validation `scripts/verify_docs.go`. | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Consolidation `SAD v1.1.0` (jalon `J3` / `P3`)** | Antigravity (swarm `architect-cloud-ui` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, [`GPU/README.md`](../GPU/README.md), [`README.md`](../README.md) | Documentation du harnais `fibtitan campaign` (`fibtitan-campaign-v1`, télémétrie `SlabDiskTracker` dans JSONL v4 `DONE`, coupe-circuits TBW / `3,0 Go/s` / `reclaim_ratio >= 0,90` / `D-08`) et de `scripts/campaign-win.ps1` ; maintien épistémique honnête `[PROJETÉ]` sur `ISS-01`/`ASM-05` jusqu'au tir opt-in local station RTX 5080 Profil A (`0 CU`) ; validation `scripts/verify_docs.go`. | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Amorce `SAD v1.5.0` (jalon `J4` / `P5`)** | Antigravity (swarm `architect-cloud-ui` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, [`Colab/README.md`](../Colab/README.md), [`Colab/scripts/ssh_smoke_optin.sh`](../Colab/scripts/ssh_smoke_optin.sh), [`README.md`](../README.md) | Documentation du transport SSH générique `--provider ssh`, de la garde FinOps `USD/h` (`<= 12h`/`<= 24h`, résiliation manuelle fournisseur), de `fibcolab campaign --profile B` et du déblocage d'`ISS-02` (en attente de tir NVMe opt-in) ; validation `scripts/verify_docs.go`. | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Consolidation `SAD v1.5.0` (jalon `J5` / `P2`)** | Antigravity (swarm `architect-core` + `architect-lucas-rel` + `architect-cloud-ui` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, [`Cockpit/README.md`](../Cockpit/README.md), [`Cockpit/web/src/components/MerkleProofTree.tsx`](../Cockpit/web/src/components/MerkleProofTree.tsx), [`Cockpit/web/e2e/cockpit.spec.ts`](../Cockpit/web/e2e/cockpit.spec.ts), [`README.md`](../README.md) | Documentation de `FibCockpit v1.3` (`22` routes REST, progression SSE universelle `<= 5 Hz`, inventaire/purge checkpoints OOC, inspecteur SVG `MerkleProofTree`, pilotage `--provider ssh` `USD/h`, arrêt parallèle `CTRL_CLOSE_EVENT < 3 s`, Playwright `9/9`), clôture d'`ISS-04a` et `ISS-04b`, validation `scripts/verify_docs.go` (`6/6`). | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Amorce `SAD v2.0.0` (jalon `J6` / `P7`)** | Antigravity (swarm `architect-core` + `architect-lucas-rel` + `architect-cloud-ui` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md), [`scripts/test-interop.sh`](../scripts/test-interop.sh), [`scripts/test-interop.ps1`](../scripts/test-interop.ps1), [`README.md`](../README.md) | Documentation de la suite de Lucas $L(N)$, `LUCC` v1 (`12` vecteurs dorés GPU / `38` monorepo), `TitanCert v1.2` (séparation stricte des clés, Pell, `ExactBitlenLucas` Q128, Binet `832` bits, Ed25519 `v1.1`+`v1.2`), mesure locale `[MESURÉ]` `F(10B)` `pair` (`GPU CUDA 2,72 s / 2,27 GiB` vs `CPU 11,41 s`, `CERT_COMPARE: MATCH`, `0 CU`, `0 o` `D-08`) validant `RSK-PGM-11`, Playwright `10/10`, validation `scripts/verify_docs.go` (`6/6`) et `scripts/check.{ps1,sh}` (`-RootOnly`/`--root-only`). | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Consolidation `SAD v2.0.0` (jalon `J7` / `P6`)** | Antigravity (swarm `architect-core` + `architect-lucas-rel` + `architect-cloud-ui` + `verifier`) | `PRD.md` *(archivé)*, `PLAN.md` *(archivé)*, [`CPU/Dockerfile`](../CPU/Dockerfile), [`.github/workflows/ci.yml`](../.github/workflows/ci.yml), [`.github/workflows/release.yml`](../.github/workflows/release.yml), [`Makefile`](../Makefile), [`README.md`](../README.md) | Consolidation `SAD v2.0.0` : `GPU` DAG `11/13/4` (`cmd/titancert-wasm` 0-dep + portail statique hors-ligne `GPU/web/verifier/` `0` `package.json`), `CPU/Dockerfile` multi-arch reproductible (`SOURCE_DATE_EPOCH`, `0` `apt-get`, garde `STR-02`), CI `13` jobs (`+ wasm-verifier-gate`), chaîne de release SLSA v1 Build L2 + `4` SBOM CycloneDX 1.5 JSON (100 % actions épinglées SHA 40 hex, double build reproductible `fibcalc`, `gh attestation verify --repo agbruneau/Fibonacci`), validation YAML + témoin négatif rejet `v2.0.0-rc1` + `scripts/verify_docs.go` (`6/6` + `--self-test`). | Mainteneur (`agbruneau`) | `2026-12-28` |
| **Audit exhaustif et synchronisation intégrale `SAD v2.0.0` (pré-push)** | Antigravity (swarm `sad-architect`, en cohérence avec `audit-root`, `audit-cpu`, `audit-gpu`, `audit-cockpit-colab`) | Code source des `4` modules, `arch_test.go`, `invariants_test.go`, `tools.env`, `ci.yml`, `release.yml`, `Makefile`, `scripts/*`, `20` ADRs locales, résultats réels de tests `2026-12-28` | Alignement complet §0–§8 sur le dépôt `agbruneau/Fibonacci` (`v2.0.0`) après purge (`PLAN.md`, `PRD.md`, `CPU/Audit.md`, `Colab/coverage_local`) : `20` ADRs locales, `22` routes REST, `8` sous-commandes `fibtitan`, `10` sous-commandes `fibcolab`, `13` jobs CI, `38` vecteurs dorés, `58` primitives ASM `CPU`, `201` L `wsl_supervisor.py` / `523` L `remote_agent.py`, `44` gardes AST, `GOARCH=386` `24/24` PASS, `7/7` fuzzers `CPU` + `3/3` `GPU`, couvertures mesurées (`CPU 92,0 %`, `GPU 93,5–93,7 %` / C++20 `93,60 %`, `Colab 91,4 %`, `Cockpit 91,5–91,6 %` / Vitest `54/54` / Playwright `10/10` / WASM `5/5`), glossaire & références ; validation `scripts/verify_docs.go` (`6/6` + `--self-test` `6/6`) et `scripts/check.ps1 -RootOnly` PASS (`UTF-8` sans BOM, `LF` strict `CR=0`). | Mainteneur (`agbruneau`) | `2026-12-28` |

---

### 8.3 Listes de contrôle finales de revue d'architecture

> Les blocs propres aux profils inactifs (`MIGRATION CLOUD`, `MODERNISATION LEGACY` et `GENAI / AGENTIC AI` runtime — liste normative GenAI 6 domaines et Well-Architected Agentic AI 14 points) sont intentionnellement omis conformément au profil `GREENFIELD` retenu en §0.2 et §0.3.

#### A. Porte de qualité générale et contrôle « Zéro anti-patron »

- [x] **Cohérence inter-vues et traçabilité complète** : les 12 vues retenues en §0.3 (`D01`..`D14`) sont cohérentes entre elles et reliées sans référence orpheline aux identifiants `OBJ-01`..`OBJ-06`, `CAP-01`..`CAP-08`, `REQ-01`..`REQ-12`, `NFR-001`..`NFR-009`, `ASM-01`..`ASM-06`, `CON-01`..`CON-08`, `DEP-01`..`DEP-07`, `ADR-001`..`ADR-010`, `CMP-01`..`CMP-10`, `INT-01`..`INT-09`, `THR-01`..`THR-10`, `TST-01`..`TST-10`, `MET-01`..`MET-10`, `RSK-01`..`RSK-08`, `RSK-PGM-11`, `ISS-01`..`ISS-05` et `POC-01`..`POC-04`.
- [x] **Zéro anti-patron d'architecture non justifié** :
  - Automatisation intégrale des builds, tests et portes qualité (`scripts/check.sh`, `scripts/check.ps1`, `scripts/verify_docs.go`, `ci.yml`, `release.yml`, `9` cibles Cockpit) ; zéro serveur pérenne ni IP/DNS public codé en dur.
  - Découplage strict en 4 modules boîte noire sans couplage inter-modules (`ADR-001`, `arch_test.go`) ; confinement volontaire sur loopback `127.0.0.1` et poste local pleinement justifié par l'usage HPC mono-utilisateur hors-ligne (`ADR-008`, `SEC-CKP-01`).
  - Magasins spécialisés adaptés à chaque besoin (`FIBC`/`LUCC` binaire, `TitanCert` JSON, `SlabFile` `O_DIRECT`/`io_uring`, `jobs.jsonl` append-only, `leases.json`) sans base monolithique forcée ; zéro CDN externe assumé pour la posture hors-ligne (`SEC-CKP-03`, `SEC-P6-02`), assets statiques embarqués servis avec `Cache-Control: immutable`.
  - Observabilité locale active (`MET-01`..`MET-10`), couverture `>= 90,0 %` / `> 90,0 %` / `>= 95,0 %` (`TST-01`..`TST-10`), discipline FinOps `0 CU / 0 USD` et suivi TBW (`ADR-007`), moindre privilège appliqué (`SEC-EXEC-01`, `os.OpenRoot`, `CrossOriginProtection`, `nonroot:nonroot`, actions `release.yml` SHA 40 hex), et zéro modèle IA accédant aux outils ou données au runtime.
- [x] **Architecture Serverless / EDA distribuée** : **Non applicable (`N/A`)** — le système repose sur un ordonnanceur local FIFO borné (`maxQueued = 32`), un bus SSE en mémoire (`SSEHub`) et des processus locaux/distants éphémères sans FaaS ni courtier d'événements distribué.

#### B. Validation de l'architecture de données et haute volumétrie OOC (7 axes — 6 applicables avec preuves, 1 N/A)

- [x] **1. Sécurité des données** : confinement disque strict `os.OpenRoot` (`certs/`, `exports/`, `spill/`, `checkpoints/`, `GPU/contracts/` RO), validation stricte d'identifiants (`SEC-CKP-04`), téléchargements par ticket CSPRNG `30 s` à usage unique, graine Ed25519 Colab/SSH isolée dans `/dev/shm` `0600` (`O_NOFOLLOW`) et écrasée de zéros en sortie (`TST-07`, `THR-03`, `THR-07`).
- [x] **2. Gouvernance et qualité des données** : contrats binaires et JSON canoniques (`FIBC` v1, `LUCC` v1, `TitanCert v1.1/v1.2`, `fibtitan-ckpt-v1`), `DisallowUnknownFields`, validation cryptographique systématique (`ExactBitlen`/`ExactBitlenLucas`, Binet `832` bits, `M1`/`M2`, Cassini, Pell, `16..32` défis 63b, Merkle RFC 6962 `16 MiB`), et `38` vecteurs dorés verrouillés (`26` CPU + `12` GPU, `TST-03`, `MET-04`).
- [x] **3. Fiabilité et reprise** : publication atomique `.tmp` -> `os.Rename`, checkpoints OOC signés et vérifiés en $O(1)$ RAM avant `--resume`, écriture `O_APPEND` + `fsync` + rotation atomique sur `jobs.jsonl`, écriture atomique `0600` sur `leases.json` (`TST-08`, `MET-09`).
- [x] **4. Efficience de performance haute échelle** : `SlabFile` chaîne I/O 3 étages (`io_uring_direct` / `DirectPreadPoolEngine O_DIRECT` / `buffered_fadvise`) + `HugeU64Vec` THP `2 MiB`, fenêtre streaming `32 MiB`, écriture `FIBC`/`LUCC` tamponnée `256 KiB` déroulée `4×`, Merkle streaming $O(1)$ RAM, notation scientifique `sci61` en $O(1)$ sans base 10 (`POC-01`, `POC-02`, `MET-01`, `MET-02`).
- [x] **5. Optimisation des coûts, cycle de vie et empreinte disque** : garantie `D-08` (`0 o` résiduel par défaut), libération en vol `FALLOC_FL_PUNCH_HOLE`, modes compacts `Compact` (`CPU`) et `SB2x2`/`SB3x3` (`GPU`), profils disque A/B, harnais `fibtitan campaign` / `scripts/campaign-win.ps1` et suivi TBW SSD (`ADR-006`, `MET-03`, `MET-10`). Note : la validation empirique Profil A/B `1T..4,39T` reste tracée dans `ISS-01` et `ISS-02`.
- [x] **6. Excellence opérationnelle** : schémas, invariants (`44` gardes AST), `scripts/verify_docs.go` (`6/6`), contrôles de liens et suite d'interopérabilité (`9/9`) entièrement encodés dans le dépôt et exécutés en CI sur 2 OS et 2 architectures (`ubuntu-latest`, `ubuntu-24.04-arm`, `windows-latest`, `TST-02`, `TST-03`, `TST-10`, `MET-08`).
- [x] **7. Préparation GenAI / Agentic AI (13 métadonnées RAG)** : **Non applicable (`N/A`)** — aucun pipeline d'embeddings, d'index vectoriel ni de récupération RAG n'existe dans la plateforme `Fib`.
