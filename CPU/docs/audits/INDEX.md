# Index des identifiants d'audit

Ce fichier indexe les préfixes historiques utilisés dans la documentation et les journaux d'évolution du projet afin qu'ils restent traçables vers les ADR ou le `CHANGELOG.md` (constat DOC-01).

## Règle

Un identifiant d'audit dans un commentaire ou un document est un **renvoi**, jamais l'explication : la phrase doit rester compréhensible même sans l'identifiant. Voir [`CONTRIBUTING.md`](../../CONTRIBUTING.md).

## Où chaque famille est définie

| Préfixes | Campagne | Où lire le détail |
|---|---|---|
| `PRO-`, `STR-`, `TYP-`, `API-`, `TST-`, `MEM-`, `CON-`, `CFG-`, `ARC-`, `DEP-`, `OBS-`, `DOC-`, `SEC-` | Audit 2026-09-07 « livre » (grille *Building Enterprise Projects with Go*) | [ADR-0012](../adr/0012-audit-2026-09-livre-decisions.md), [`CHANGELOG.md`](../../CHANGELOG.md) et historique Git |
| `H-`, `M-`, `L-`, `FIB-`, `GATE-` | Audit exhaustif 2026-09 | [`CHANGELOG.md`](../../CHANGELOG.md) et [ADR-0010](../adr/0010-audit-2026-09-decisions.md) |
| `DEAD-`, `ERR-`, `CONC-`, `CAL-`, `TEST-` | Vague post-v4.0.0, audit Fable5 (2026-07) | [`CHANGELOG.md`](../../CHANGELOG.md) et historique Git |
| `APP-`, `SEC-`, `FFT-`, `OVR-` | Audit exhaustif 2026-07 | [`CHANGELOG.md`](../../CHANGELOG.md) et [ADR-0008](../adr/0008-audit-2026-06-rejected-candidates.md) |
| `R1.`–`R4.` | Candidats rejetés de l'audit 2026-07 | [ADR-0009](../adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md) |
| `A1-`, `A2-`, `A3-`, `A5-`, `A-`, `F-`, `ARCH-`, `P0-`, `P1-`, `P2-`, `P3-` | Campagnes de remédiation mai–juin 2026 | [`CHANGELOG.md`](../../CHANGELOG.md) et historique Git |
| `EVAL-` | Évaluation académique 2026-09-15 | [ADR-0013](../adr/0013-evaluation-2026-09-decisions.md) et [`CHANGELOG.md`](../../CHANGELOG.md) |
| `PERF-`, `ANOM-`, `REV-` | Audits de performance `v5.1.0` (2026-12-04) et `F(10B)` (2026-12-08) | [ADR-0015](../adr/0015-perf-audit-2026-12-decisions.md), [ADR-0016](../adr/0016-audit-2026-12-08-scale-10b-decisions.md) |
| `ADR-00NN` | Décisions d'architecture (`0001`–`0019`), incluant la réécriture `[]uint64` sans état global (`ADR-0019`) | [`docs/adr/`](../adr/) |

## Artefact de mesure conservé ici

Seule la baseline active du gate de non-régression est conservée dans ce répertoire :

| Fichier | Contenu |
|---|---|
| [`bench-baseline.txt`](bench-baseline.txt) | Référence de non-régression générée par `make bench-baseline` sur `internal/fib/` (`BenchmarkFibonacci/(FastDoubling\|MatrixExp)/(100K\|1M\|10M)`, 1× chauffe écartée puis `-count=8 -benchtime=3x`, sans `FFTBased` ni état global) |
