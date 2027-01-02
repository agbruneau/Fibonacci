# 12. Feuille de Route de Transition et Adoption

> **Chapitre 12 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md), [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`INV-01..12`, `QAS-01..12`), [`03-applicatif-c4.md`](03-applicatif-c4.md) §3.4, [`08-infra-reversibilite.md`](08-infra-reversibilite.md), [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md), [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md), [`annexes/A4-references.md`](annexes/A4-references.md) et [`Docs/SAD.md`](../SAD.md) §7.
> **En un coup d'œil** : En profil `GREENFIELD` (`has_legacy_migration: false`, [`00-gouvernance.md`](00-gouvernance.md) §0.5), le socle complet des `4` modules, des portes `0 CU / 0 USD`, des preuves formelles et des jalons Out-of-Core jusqu'à **`F(1T)`** (`57 min 18,3 s` mur, `161,64 GiB` pic, `0 o` résiduel `D-08`, restitution VHDX `100,19 %`, `E-04` clos) est **déjà livré (`P0`–`P1` + tranche 1 `P2`, `[VÉRIFIÉ]` / `[MESURÉ]`)**. La feuille de route cible porte sur la qualification matérielle opt-in du reliquat **Profil A (`P2`, `F(1,5T)..F(2,42T)`)** et de **Profil B (`P3`, `[PROJETÉ]`)**, puis sur les évolutions optionnelles d'adoption organisationnelle (`P4`), encadrées par des critères binaires *Go/No-Go* (`GNG-P2` à `GNG-P4`) et des procédures explicites de repli ou d'abandon.

---

## 12.1. Séquencement de livraison par paliers et stratégies de déploiement progressif

**Synthèse exécutive.** La trajectoire sépare rigoureusement l'**état courant livré (`P0`–`P1` + tranche 1 `<= 1T`)**, vérifié dans le dépôt et mesuré jusqu'à **`F(1T)`** OOC (`57 min 18,3 s` mur, `0 o` résiduel `D-08`, restitution VHDX `100,19 %`), de l'**état cible à exécuter (`P2` tranche 2 – `P4`)**, dont chaque franchissement est conditionné par une porte binaire *Go/No-Go* vérifiable mécaniquement.

```mermaid
flowchart TB
    subgraph LIVRE["État courant livré (VÉRIFIÉ / MESURÉ)"]
        P0["P0 : Socle 4 modules, portes 0 CU, Z3/TLA+ et jalons F(10B)..F(1T) OOC"]
        P1["P1 : Transitions achevées (CPU v6 ADR-0019, Docs/, TitanCert v1.2, DAS 2027)"]
        P0 --> P1
    end

    subgraph CIBLE["État cible — Paliers opt-in et adoption (PROJETÉ)"]
        P2["P2 : Reliquat Profil A (F(1,5T)..F(2,42T), C: ~412 GiB, 0 CU — F(1T) validé)"]
        P3["P3 : Campagne OOC Profil B (F(3,21T)..F(4,39T), NVMe ≥ 1 To local ou SSH USD/h)"]
        P4["P4 : Évolutions entreprise optionnelles (6 ADR_REQUIS : PQ, SBOM, CI, OpenAPI, OTLP)"]
        P2 -->|"GNG-P2 validé"| P3
        P3 -.->|"Consolidation retours OOC"| P4
    end

    P1 -->|"GNG-P2 (tranche 1 ≤ 1T validée · E-04 clos)"| P2
    P1 -.->|"GNG-P4 (si adoption organisationnelle)"| P4
```

### Séquencement normatif par paliers (`P0` à `P4`)

| Palier | Statut épistémique | Périmètre livré ou ciblé | Prérequis / Déclencheur | Artefacts & preuves attendues | Coût & risques suivis |
|---|---|---|---|---|---|
| **`P0` — Socle déterministe & jalons `<= 1T`** | **Livré** (`[VÉRIFIÉ]` / `[MESURÉ]`) | Fédération boîte noire des `4` modules (`CPU/` v6.0.0, `GPU/`, `Colab/`, `Cockpit/` v1.3), `titancert-wasm`, portes `0 CU / 0 USD`, preuves formelles (`Z3` `55/55`, `TLA+` `3` modèles, `14/14` mutations), jalons `F(10B)` 3 voies / 4 moteurs, `pair(10B)`, `F(100B)` CPU/GPU, `F(500B)` OOC (`25 min 33,7 s`, `0 o` résiduel) et **`F(1T)` OOC** (`57 min 18,3 s` mur `<= 60 min`, `161,64 GiB` pic, `41,96 GiB` RAM, `0 o` résiduel, VHDX `100,19 %`, `E-04` clos). | Achevé sur `main` (`49ca254`). | `scripts/check.{ps1,sh}` PASS, `make verify-formal` PASS, `test-interop` PASS, `test-wasm-verifier` PASS, certificats `64/64` SHA-256 (`F(1T)` `verify` `8 ms`). | `0 CU / 0 USD` local (`0,04 CU` mesuré sur `F(10B)` 3 voies). |
| **`P1` — Transitions structurelles & DAS 2027** | **Achevé** (`[VÉRIFIÉ]`) | Réécriture `CPU v5 -> v6.0.0` (`ADR-0019`), migration `Architecture/ -> Docs/`, extension `LUCC` v1 + `TitanCert v1.2` (`ADR-0002`), retrait CI cloud (`e4603dc`), publication du présent DAS 2027 (`Docs/das/`, incluant le chapitre [`13`](13-moteurs-calcul-fibonacci.md)). | Achevé et verrouillé par `verify_docs.go` (`7/7`) et `verify_invariants.go`. | `Docs/SAD.md` v3.0.0, `Docs/das/` complet et validé mécaniquement. | `0 CU / 0 USD` ; zéro coexistence patrimoniale (`03-applicatif-c4.md` §3.4). |
| **`P2` — Campagne OOC locale Profil A (`1T..2,42T`)** | **Partiel** (`F(1T)` `[MESURÉ]` · `1,5T..2,42T` `[PROJETÉ]`) | **Tranche 1 (`<= 1T`) validée** (`F(1T)` `57 min 18,3 s` mur, `vhdx_reclaim_ratio = 100,19 % >= 0,90`, `E-04` clos, `0 o` résiduel) ; reliquat opt-in sur station locale `C:` (`~412 GiB` utiles, marge `35 GiB`) : tranche 2 `F(1,5T)`, `F(2T)` (`off`) et `F(2,42T)` (`sb2`) via [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) `-Profile A`. | Franchissement de **`GNG-P2`** (`-DryRun`, `--leaf-limbs 64`, `SparseFile`, `GNG-P2.6` acquis sur `F(1T)`). | `campaign_report.json`, certificats `TitanCert v1.1/v1.2` vérifiés (`exit 0`), `vhdx_reclaim_ratio >= 0,90` à `t + 5 s`, `0 o` résiduel (`D-08`). | **`0 CU / 0 USD`** ; risques `ISS-01` (partiel) / `RSK-01`, `RSK-08`, `RSK-03` (TBW SSD). |
| **`P3` — Campagne OOC Profil B (`3,21T..4,39T`)** | **Cible** (`[PROJETÉ]`) | Exécution matérielle opt-in de `F(3,21T)`, `F(4T)` (`sb2`) et `F(4,39T)` sur volume NVMe dédié `>= 1 To` (`>= 515 GiB` libres, `fibtitan campaign --profile B`) ou VM GPU NVMe distante via `fibcolab campaign --provider ssh --profile B` (`<= 12 h`/palier, `<= 24 h`/campagne). | Franchissement de **`GNG-P3`** (NVMe `>= 515 GiB` ou fumée SSH `ssh_smoke_optin.sh` PASS). | `campaign_report.json`, `TitanCert` signés Ed25519 (`<= 6 KiB` WAN), `remote_purged=true`, arrêt console VM (`teardown_notice`). | `0 USD` en local NVMe ou opt-in `--max-usd <= 100,0` en SSH ; risques `ISS-02`, `RSK-06`, `RSK-03`. |
| **`P4` — Évolutions optionnelles (adoption entreprise)** | **Cible conditionnelle** (`[PROJETÉ]`) | Instruction des `6` sujets `ADR_REQUIS` recensés dans [`11-adr-compromis.md`](11-adr-compromis.md) (signatures post-quantiques `ML-DSA`/`SLH-DSA`, SBOM + Cosign/SLSA, CI/CD distante, OpenAPI 3.1 / AsyncAPI, export OTLP) et clôture des sentinelles organisationnelles (`INDEX.md`). | Franchissement de **`GNG-P4`** si décision d'homologation ou d'exploitation multi-équipes. | Nouvelles ADRs approuvées, DEX formel, conformité réglementaire statuée (`01-contexte-moteurs.md` §1.5). | Budget & jalons entreprise : voir sentinelles en [`01-contexte-moteurs.md`](01-contexte-moteurs.md) §1.2. |

### Traduction des stratégies de déploiement progressif en architecture mono-poste

La plateforme `Fib` étant distribuée en binaires souverains locaux (sans service réseau multi-instances derrière un répartiteur de charge), les pratiques classiques de déploiement progressif s'y traduisent par des mécanismes déterministes vérifiés dans le dépôt :

| Stratégie classique | Traduction factuelle dans `Fib` (`[VÉRIFIÉ]`) | Ancrage dépôt |
|---|---|---|
| **Étranglement (*Strangler Fig*)** | **Non applicable au runtime** (`has_legacy_migration: false`, profil `GREENFIELD` [`00-gouvernance.md`](00-gouvernance.md) §0.5) ; la bascule historique `CPU v5 -> v6.0.0` (`ADR-0019`) a déjà remplacé intégralement l'ancien code sans coexistence active ([`03-applicatif-c4.md`](03-applicatif-c4.md) §3.4). | [`03-applicatif-c4.md`](03-applicatif-c4.md) §3.4 |
| **Canary / Validation incrémentale** | Enchaînement progressif à rayon d'impact croissant avant tout tir coûteux : (1) pré-vol `-DryRun` / `plan` (`0 o` écrit, `0 CU / 0 USD`) ; (2) validation fonctionnelle OOC en échelle réduite `--leaf-limbs 64` (exerce `Toom`, `SlabFile`, `PUNCH_HOLE`, `--resume`, `D-08` en quelques secondes) ; (3) fumées cloud réelles à plafond serré ([`Colab/scripts/remote_smoke_optin.sh`](../../Colab/scripts/remote_smoke_optin.sh) `FIBCOLAB_LIVE_CU=1`, `1M`, `--max-cu 0.35` et [`Colab/scripts/ssh_smoke_optin.sh`](../../Colab/scripts/ssh_smoke_optin.sh) `FIBCOLAB_LIVE_SSH=1`, `1M`, `--max-usd 0.50`) ; (4) découpage automatique de `Profil A` en `2` tranches (`<= 1T` avec contrôle `reclaim_ratio >= 0,90` avant d'engager `> 1T`). | [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1), [`Colab/scripts/remote_smoke_optin.sh`](../../Colab/scripts/remote_smoke_optin.sh), [`Colab/scripts/ssh_smoke_optin.sh`](../../Colab/scripts/ssh_smoke_optin.sh) |
| **Blue-Green** | Pas de bascule réseau multi-nœuds ; appliqué au niveau des artefacts locaux par compilation hors-place dans `build/`, comparaison A/B statistique `benchstat` (`-pgo=auto` vs `-pgo=off`, ASM vs `-tags purego`) et isolation des `14` mutations formelles dans `%TEMP%` via `-overlay` sans jamais altérer les sources suivies. | [`CPU/docs/BUILD.md`](../../CPU/docs/BUILD.md), [`formal/scripts/test-mutations.ps1`](../../formal/scripts/test-mutations.ps1) |
| ***Feature Flags*** | Drapeaux de compilation (`-tags embed_web` / `!embed_web`, `-tags purego`, `-pgo=auto\|off`), sélecteurs CLI explicites (`--sequence fib\|lucas\|pair`, `--engine auto\|cuda\|cpu\|inproc`, `--compact auto\|off\|sb2\|sb3`, `--checkpoint-policy`) et verrous opt-in explicites (`--yes-spend-cu`, `--yes-spend-usd`, `FIBCOLAB_LIVE_CU=1`, `FIBCOLAB_LIVE_SSH=1`). | [`README.md`](../../README.md), [`Colab/README.md`](../../Colab/README.md) |

---

## 12.2. Conduite de la transition technique et opérationnelle, critères *Go/No-Go* et repli

### 12.2.1. Double exécution native et transfert de compétences

- **Double exécution et confrontation cryptographique (`[VÉRIFIÉ]`)** : la validation par double exécution est intégrée au cœur du produit à trois niveaux :
  1. *Intra-module (`CPU/`)* : `fibcalc -algo all` (défaut CLI) exécute `fast` et `matrix` en parallèle et vérifie l'égalité bit à bit (`exit 3` en cas d'écart).
  2. *Inter-moteurs locaux (`CPU/` × `GPU/`)* : `scripts/test-interop.{ps1,sh}`, `StudioView` (`Cockpit/`) et `fibcalc -verify c1.json -compare-cert c2.json -machine` (`CERT_COMPARE: MATCH`).
  3. *Multi-environnements local × cloud (`Colab/`)* : `fibcolab cross-verify` confronte `fibcalc` et `fibtitan` sur la même VM (`REMOTE_DUAL_ENGINE_AGREEMENT`) puis compare le certificat signé Ed25519 aux attestations locales (validé à 3 voies / 4 moteurs sur `F(10B)`).
- **Formation SRE / équipes et conduite du changement** :
  - *État transitoire (mono-mainteneur `agbruneau`)* : appropriation encadrée par les `6` runbooks exécutables recensés en [`09-observabilite-day2-finops.md`](09-observabilite-day2-finops.md) §9.3 et les `3` skills `.agents/skills/verify-formal-*/SKILL.md`.
  - *État cible organisationnel* : [À_ENTRER: plan_formation_equipes_sre_exploitants_et_transfert_competences_hpc_crypto_si_adoption_entreprise].

### 12.2.2. Critères binaires *Go/No-Go* par palier (`GNG-P2` à `GNG-P4`)

Tout critère marqué **FAIL** bloque mécaniquement le passage au palier suivant (aucune dérogation implicite).

| Porte | ID | Critère binaire *Go/No-Go* vérifiable | Commande / Preuve objective |
|---|---|---|---|
| **`GNG-P2`** *(Profil A local `1T..2,42T`)* | `GNG-P2.1` | Porte monorepo complète et preuves formelles au vert (`0 CU / 0 USD`) | `scripts/check.ps1` (`9` étapes, `exit 0`) et `formal/scripts/verify-formal.ps1` (`exit 0`, `55/55` Z3, `3` TLA+) |
| **`GNG-P2`** | `GNG-P2.2` | Attribut `SparseFile` actif sur `ext4.vhdx` WSL2 | `fsutil sparse queryflag` + `FileAttributes.SparseFile == true` dans [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) |
| **`GNG-P2`** | `GNG-P2.3` | Pré-vol Profil A réussi à `0 o` écrit et marge disque `C:` satisfaite (`~412 GiB` utiles + `35 GiB` réserve) | `scripts/campaign-win.ps1 -Profile A -DryRun` (`exit 0`, `0` fichier résiduel) |
| **`GNG-P2`** | `GNG-P2.4` | Répétition fonctionnelle OOC en échelle réduite (`--leaf-limbs 64`) réussie | `fibtitan campaign --profile A --leaf-limbs 64` (`exit 0`, `residual_bytes == 0`, certificat valide) |
| **`GNG-P2`** | `GNG-P2.5` | Débit soutenu NVMe suffisant sur `F(500B)` (`>= 3,0 Go/s`) | `sustained_io_gbs >= 3.0` (`--min-nvme-gbs 3.0`) dans le rapport de campagne |
| **`GNG-P2`** | `GNG-P2.6` | Restitution physique VHDX après tranche 1 (`<= 1T`) conforme avant engagement de la tranche 2 (`> 1T`) | `vhdx_reclaim_ratio >= 0,90` mesuré à `t + 5 s` par `GetCompressedFileSizeW` (`campaign-win.ps1`) — **validé à `100,19 %` sur `F(1T)` (`E-04` clos `[MESURÉ]`)** |
| **`GNG-P2`** | `GNG-P2.7` | Enveloppe d'usure SSD (TBW) respectée sur toute la campagne | Cumul `SlabDiskTracker` (et `smartctl -j -A` si dispo) `<= --max-tbw-gib 2500` |
| **`GNG-P2`** | `GNG-P2.8` | Clôture cryptographique et propreté disque `D-08` sur tous les paliers | `fibtitan verify` (`exit 0`) sur chaque `TitanCert`, `residual_bytes == 0`, `campaign_report.json` archivé |
| **`GNG-P3`** *(Profil B `3,21T..4,39T`)* | `GNG-P3.1` | Pré-qualification `GNG-P2` (ou palier `<= 1T` validé) acquise | Rapport `campaign_report.json` archivé sans violation |
| **`GNG-P3`** | `GNG-P3.2` | Volume NVMe dédié `ext4`/`xfs` disposant de `>= 515 GiB` libres (`ProfileBMinFreeBytes`, `>= 1 To` recommandé) et `O_DIRECT` actif | `fibtitan doctor --spill-dir <dir> --json` : `disk_profile == "B"` et `io_backend_mode` dans `{io_uring_direct, pread_pool_direct}` |
| **`GNG-P3`** | `GNG-P3.3` | *(Si `--provider ssh`)* Fumée SSH réelle opt-in validée sous plafond serré (`<= 0,50 USD`) | `FIBCOLAB_LIVE_SSH=1 bash Colab/scripts/ssh_smoke_optin.sh` (`REMOTE_DUAL_ENGINE_AGREEMENT`, `remote_purged=true`) |
| **`GNG-P3`** | `GNG-P3.4` | *(Si `--provider ssh`)* Pré-vol `--dry-run` PASS + consentement et plafonds FinOps valides | `--yes-spend-usd`, `--hourly-rate-usd > 0`, `--max-usd <= 100,0`, `--timeout <= 12 h`, `--campaign-timeout <= 24 h` |
| **`GNG-P3`** | `GNG-P3.5` | Reprise OOC activée (`--checkpoint-policy auto` ou `half`) sur `--remote-work-dir` | Vérification de faisabilité disque dans `plan` incluant le surcoût checkpoint (`toom.go`) |
| **`GNG-P3`** | `GNG-P3.6` | Clôture cryptographique locale + purge distante + arrêt console VM fournisseur | `fibtitan verify` Ed25519 PASS sur `TitanCert` (`<= 6 KiB`), `remote_purged == true`, **confirmation manuelle d'arrêt VM (`teardown_notice`)** |
| **`GNG-P4`** *(Adoption entreprise optionnelle)* | `GNG-P4.1` | Gouvernance RACI *Build*/*Run* (`00-gouvernance.md` §0.3), criticité `T2_IMPORTANT` et classification duale (`0.5`) approuvées | Décision formelle du comité d'architecture (`ARB`) et de la sécurité (`SEC`) |
| **`GNG-P4`** | `GNG-P4.2` | Instruction et approbation des `6` sujets `ADR_REQUIS` pertinents ([`11-adr-compromis.md`](11-adr-compromis.md)) | ADRs numérotées intégrées dans `Docs/adr/README.md` |
| **`GNG-P4`** | `GNG-P4.3` | Clôture des sentinelles bloquantes `[À_ENTRER]` / `[À_VALIDER]` (`INDEX.md`) et arbitrages réglementaires (`01-contexte-moteurs.md` §1.5) | Revue juridique/DPO/sécurité/FinOps signée et DEX publié (`annexes/A4-references.md` §A.4.5) |
| **`GNG-P4`** | `GNG-P4.4` | Non-régression intégrale des portes déterministes et zéro CVE | `make check` PASS, `make verify-formal` PASS, `14/14` mutations PASS, `govulncheck` `0` CVE |

### 12.2.3. Conditions explicites de repli (*Rollback*) et d'abandon (*Abort*)

| Condition déclenchante | Décision imposée | Procédure de repli ou d'abandon exécutable |
|---|---|---|
| **Échec de vérification ou divergence cryptographique** (`exit 3`, `ERR_VERIFY_FAILED`, `CERT_COMPARE` en écart) | **Abandon immédiat (`Sev1`)** | Arrêt de la campagne, blocage de toute publication de résultat, conservation des certificats divergents pour RCA, encodage du correctif en test/preuve formelle avant reprise. |
| **Déclenchement d'un coupe-circuit matériel OOC** (`SparseFile` absent, `vhdx_reclaim_ratio < 0,90`, `sustained_io_gbs < 3,0`, `TBW > --max-tbw-gib`, `residual_bytes > 0`) | **Abandon automatique *fail-closed* (`exit 4`)** | Interruption immédiate par `fibtitan campaign` / `campaign-win.ps1`, purge `D-08` forcée ; repli vers le palier inférieur validé (`F(500B)` / `F(1T)`) ou bascule vers un volume NVMe dédié (`Profil B`) / hôte Linux natif. |
| **Interruption temporaire ou timeout en cours de palier OOC** | **Repli vers reprise `--resume` ou annulation propre** | Reprendre via `fibtitan calc --resume <ckpt_dir>` (`fibtitan-ckpt-v1`, objectif `RTO <= 5 min`), ou annuler proprement (`CTRL_CLOSE_EVENT < 3 s` / `DELETE /api/v1/checkpoints/{id}`) avec purge `D-08`. |
| **Indisponibilité cloud, HTTP `503` ou dérapage budgétaire (`CU`/`USD`)** | **Repli décroissant ou retour local (`RTO = 0`)** | Repli `--fallback-tier` (`H100 -> G4 -> A100 -> L4 -> T4 -> none`), arrêt d'urgence `fibcolab stop --all` / `--orphans` (`0 CU`), résiliation manuelle console VM SSH (`teardown_notice`) et bascule immédiate sur station locale souveraine. |
| **Régression fonctionnelle ou de performance après mise à jour binaire/toolchain** | **Rollback binaire / repli portable** | Retour au dernier tag Git qualifié (`v2.0.0`..`v1.1.0`), compilation de secours `-tags purego` ou `-pgo=off` (`CPU/`), ou bascule `--engine cpu` (`fibtitan-cpu`) / `inproc` (`N <= 50M`). |

[À_VALIDER: Commanditaire / Gouvernance | L'ordre des paliers P2 (Profil A local 0 CU) puis P3 (Profil B NVMe ou SSH opt-in) puis P4 (évolutions entreprise optionnelles), ainsi que les critères binaires GNG-P2 à GNG-P4 et conditions d'abandon ci-dessus, constituent la feuille de route de transition et d'adoption retenue]
