# Index des identifiants d'audit

Ce fichier existe pour une raison simple : le code de production cite environ
**350 identifiants d'audit** dans ses commentaires (`FIB-02`, `OVR-10`, `M-01`,
`A2-04`, `R4.2`…), et jusqu'au 2026-09-07 aucun d'eux ne renvoyait à quoi que ce
soit de présent dans l'arbre. Les rapports d'audit qui les définissaient étaient
**supprimés après exécution** ; il ne restait que le CHANGELOG, les ADR, et un
lecteur obligé de faire `git log -S` pour comprendre une note de trois mots.

C'est le constat DOC-01 de l'audit 2026-09-07. La correction n'est pas de retirer
les identifiants — ils accompagnent le plus souvent une justification déjà écrite
en clair, et les retirer coûterait un diff énorme pour rien — mais de **les rendre
résolubles**.

## Règle

Un identifiant d'audit dans un commentaire est un **renvoi**, jamais l'explication.
Le commentaire doit rester compréhensible si on efface l'identifiant. Voir
`CONTRIBUTING.md`, section *Comments*.

Un identifiant n'est admis que si son préfixe figure dans le tableau ci-dessous.

## Où chaque famille est définie

| Préfixes | Campagne | Où lire le détail |
|---|---|---|
| `PRO-`, `STR-`, `TYP-`, `API-`, `TST-`, `MEM-`, `CON-`, `CFG-`, `ARC-`, `DEP-`, `OBS-`, `DOC-`, `SEC-` | Audit 2026-09-07 « livre » (grille *Building Enterprise Projects with Go*) | [ADR-0012](../adr/0012-audit-2026-09-livre-decisions.md), `CHANGELOG.md` et historique Git |
| `H-`, `M-`, `L-`, `FIB-`, `GATE-` | Audit exhaustif 2026-09 (sévérités Haute / Moyenne / Basse) | `CHANGELOG.md`, section « Audit exhaustif 2026-09 » ; décisions dans [ADR-0010](../adr/0010-audit-2026-09-decisions.md) |
| `DEAD-`, `ERR-`, `CONC-`, `CAL-`, `TEST-` | Vague post-v4.0.0, audit Fable5 (2026-07-07 → 2026-07-11) | `CHANGELOG.md`, section « Vague post-v4.0.0 — audit Fable5 » |
| `APP-`, `SEC-`, `FFT-`, `OVR-` | Audit exhaustif 2026-07 (`OVR-` = *over-engineering*) | `CHANGELOG.md`, section « Audit exhaustif 2026-07 » ; candidats rejetés dans [ADR-0008](../adr/0008-audit-2026-06-rejected-candidates.md) |
| `R1.`–`R4.` | Candidats **rejetés** de l'audit 2026-07, avec la mesure qui les rejette | [ADR-0009](../adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md) |
| `A1-`, `A2-`, `A3-`, `A5-`, `A-` | Audit loop (2026-06-10) et remediation (mai 2026), lots A1 à A5 | `CHANGELOG.md`, sections « Audit loop (2026-06-10) » et « Audit remediation (May 2026) » |
| `F-` | Correctifs de fonctionnement relevés par l'audit loop (2026-06-10), p. ex. `F-012` | `CHANGELOG.md`, section « Audit loop (2026-06-10) » |
| `ARCH-` | Constats de couches, campagne Fable5 (2026-07) | `CHANGELOG.md`, section « Vague post-v4.0.0 — audit Fable5 » |
| `P0-`, `P1-`, `P2-`, `P3-` | Audit remediation (mai 2026), lots de priorité 0 à 3 | `CHANGELOG.md`, section « Audit remediation (May 2026) » |
| `EVAL-` | Évaluation académique 2026-09-15 (grille universitaire C1–C10), tâches du plan d'exécution | [ADR-0013](../adr/0013-evaluation-2026-09-decisions.md), `CHANGELOG.md` et historique Git |
| `PERF-`, `ANOM-`, `REV-` | Audits de performance 2026-12 (`v5.1.0` : `ANOM-01`–`14`, `REQ-PERF-01`–`12`, `PERF-00`–`15`) et mise à l'échelle `F(10B)` 2026-12-08 (`112` constats : `PERF-{BIGFFT,FIB,APP}-*`, `ANOM-{BIGFFT,FIB,APP}-*`, `REV-01`–`14`) | [ADR-0015](../adr/0015-perf-audit-2026-12-decisions.md), [ADR-0016](../adr/0016-audit-2026-12-08-scale-10b-decisions.md), `CHANGELOG.md` et historique Git |
| `ADR-00NN` | Décisions d'architecture (`0001`–`0018`, incluant [ADR-0017](../adr/0017-hybrid-fermat-ntt-scale-100b.md) `F(50B)`/`F(100B)` hybride Fermat + NTT et [ADR-0018](../adr/0018-ntt-asm-amd64-arm64.md) noyaux ASM NTT/Garner `amd64` BMI2/ADX & `arm64`) | [`docs/adr/`](../adr/) |

Une décision notée `D1`…`D8` sans autre contexte appartient à l'ADR cité dans la
même phrase.

## Artefact de mesure conservé ici

Les rapports d'audit et relevés ponctuels antérieurs ont été purgés de l'arbre
(ils restent consultables dans l'historique Git ; les décisions durables sont
dans [`docs/adr/`](../adr/) et [`CHANGELOG.md`](../../CHANGELOG.md)). Seule la
baseline active du gate de non-régression est conservée ici :

| Fichier | Contenu |
|---|---|
| [`bench-baseline.txt`](bench-baseline.txt) | Référence de non-régression comparée par `benchstat` au seuil de 5 % ; rafraîchie le 2026-12-23 (commit `3ee7735` + PGO : `100K/1M/10M`, `-count=8 -benchtime=3x` après chauffe `1x`, `go1.27.5 linux/amd64` Intel Core Ultra 9 275HX 24 threads ; geomean `1,825 ms`, `680,8 KiB`, `216,1 allocs/op`, soit `−41,51 %` `allocs/op` vs `5b93e9a`) |
