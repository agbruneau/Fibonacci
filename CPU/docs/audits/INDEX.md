# Index des identifiants d'audit

Ce fichier indexe les préfixes historiques et normatifs utilisés dans le code, les portes de vérification, la documentation et les journaux d'évolution du module `CPU/` afin qu'ils restent traçables vers les ADR ou le `CHANGELOG.md` (constat `DOC-01`).

## Règle

Un identifiant d'audit dans un commentaire ou un document est un **renvoi**, jamais l'explication : la phrase doit rester compréhensible même sans l'identifiant. Voir [`CONTRIBUTING.md`](../../CONTRIBUTING.md).

## Où chaque famille est définie

| Préfixes | Campagne / domaine | Où lire le détail |
|---|---|---|
| `PRO-`, `STR-`, `TYP-`, `API-`, `TST-`, `MEM-`, `CON-`, `CFG-`, `ARC-`, `DEP-`, `OBS-`, `DOC-`, `SEC-` | Audit 2026-09-07 « livre » (grille *Building Enterprise Projects with Go* ; voir aussi `ARC-03` ci-dessous pour le contrat binaire FIBC) | [ADR-0012](../adr/0012-audit-2026-09-livre-decisions.md), [`CHANGELOG.md`](../../CHANGELOG.md) et historique Git |
| `H-`, `M-`, `L-`, `FIB-`, `GATE-` | Audit exhaustif 2026-09 | [`CHANGELOG.md`](../../CHANGELOG.md) et [ADR-0010](../adr/0010-audit-2026-09-decisions.md) |
| `DEAD-`, `ERR-`, `CONC-`, `CAL-`, `TEST-` | Vague post-v4.0.0, audit Fable5 (2026-07) | [`CHANGELOG.md`](../../CHANGELOG.md) et historique Git |
| `APP-`, `FFT-`, `OVR-`, `SEC-` *(juillet 2026)* | Audit exhaustif 2026-07 (`OVR-01/08/10`, `FFT-05..07`, `APP-*`, `SEC-*`) | [`CHANGELOG.md`](../../CHANGELOG.md) et [ADR-0009](../adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md) |
| `R1`–`R7` / `R1.`–`R4.` | Candidats rejetés ou révisés lors des audits 2026-06 à 2026-09 (`R1`–`R7` dans ADR-0008, `R1`–`R5` dans ADR-0009, `R1`–`R4` dans ADR-0010, `R1`–`R3` dans ADR-0011) | [ADR-0008](../adr/0008-audit-2026-06-rejected-candidates.md), [ADR-0009](../adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md), [ADR-0010](../adr/0010-audit-2026-09-decisions.md), [ADR-0011](../adr/0011-audit-2026-09-ponytail.md) |
| `A1-`, `A2-`, `A3-`, `A4-`, `A5-`, `A-`, `F-`, `ARCH-`, `BUILD-`, `DOCS-`, `TOOL-`, `E1-R*`, `E9-R*`, `E10-R*`, `P0-`, `P1-`, `P2-`, `P3-` | Campagnes de durcissement et remédiation mai–juin 2026 (`A4-01` dans ADR-0007, `E*-R*` dans ADR-0001/0004, `BUILD-*`/`DOCS-*`/`TOOL-*` dans le journal) | [ADR-0001](../adr/0001-dtm-decision.md), [ADR-0004](../adr/0004-backlog-decisions.md), [ADR-0007](../adr/0007-pool-pointer-vs-value.md), [`CHANGELOG.md`](../../CHANGELOG.md) et historique Git |
| `EVAL-` | Évaluation académique 2026-09-15 | [ADR-0013](../adr/0013-evaluation-2026-09-decisions.md) et [`CHANGELOG.md`](../../CHANGELOG.md) |
| `PERF-`, `REQ-PERF-`, `ANOM-`, `REV-`, `EX-`, `ISS-` | Audits de performance `v5.1.0` (2026-12-04), mise à l'échelle `F(10B)` (2026-12-08, incluant sous-préfixes `*-BIGFFT-*`/`*-FIB-*`/`*-APP-*`) et jalons `J1`/`Phase 3a` (`ISS-05b`, `EX-C2.*`) | [ADR-0015](../adr/0015-perf-audit-2026-12-decisions.md), [ADR-0016](../adr/0016-audit-2026-12-08-scale-10b-decisions.md), [ADR-0017](../adr/0017-hybrid-fermat-ntt-scale-100b.md) |
| `PROTO-`, `INV-`, `D-PGM-`, `ARC-03` | Invariants et protocole de preuve du programme plateforme (`PROTO-04` témoin négatif `0 zmm`, `INV-04`/`INV-05`, `D-PGM-06` discipline ABBA, `ARC-03` borne `MaxBitlen = 2^61` dans [`internal/fibc/format.go`](../../internal/fibc/format.go)) | [ADR-0018](../adr/0018-ntt-asm-amd64-arm64.md), [`docs/TESTING.md`](../TESTING.md), [`internal/invariants_test.go`](../../internal/invariants_test.go), [`scripts/check.sh`](../../scripts/check.sh), [`scripts/check.ps1`](../../scripts/check.ps1) |
| `ADR-00NN` | Décisions d'architecture locales du module `CPU/` (`0001`–`0019`), culminant avec la réécriture native `[]uint64` sans état global (`ADR-0019`) | [`docs/adr/README.md`](../adr/README.md) |

## Artefact de mesure conservé ici

Seule la baseline active du gate de non-régression est conservée dans ce répertoire :

| Fichier | Contenu et provenance |
|---|---|
| [`bench-baseline.txt`](bench-baseline.txt) | Référence active `v6.0.0` de non-régression générée lors de la qualification `J7` (`2026-12-30T19:07:52Z`, `go1.27.5 linux/amd64`, Intel Core Ultra 9 275HX 24 threads) via `make bench-baseline` sur `internal/fib/` (`BenchmarkFibonacci/(FastDoubling\|MatrixExp)/(100K\|1M\|10M)`, 1× chauffe écartée puis `-count=8 -benchtime=3x`, sans `FFTBased` ni état global). Note de traçabilité : le champ `# commit: cac4623...` en en-tête reflète le commit local pré-squash de la branche de réécriture antérieur à l'intégration `9bd667d` sur `main`. Pour rafraîchir la baseline localement sous WSL/POSIX depuis `CPU/` : exécuter `make bench-baseline`. |
