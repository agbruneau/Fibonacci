# Index des identifiants normatifs et d'audit — FibTitan (`GPU/`)

Ce fichier répertorie les préfixes d'identifiants normatifs utilisés dans le code, les tests, les messages de portes et les ADR de `GPU/` afin d'assurer leur traçabilité directe vers [`ADR-0001`](../adr/0001-architecture-fibtitan.md), [`ADR-0002`](../adr/0002-lucas-lucc-titancert-v12.md) et les gardes mécaniques du dépôt.

## Règle de lisibilité

Un identifiant (`D-08`, `SEC-EXEC-01`, `PROTO-04`, `ARC-07`) dans un commentaire ou un document sert de **renvoi traçable**, jamais de substitut à l'explication : l'énoncé doit rester autonome sans l'identifiant.

## Familles d'identifiants de `GPU/`

| Préfixe | Domaine couvert | Référence normative et vérification mécanique |
|---|---|---|
| `D-01`..`D-10` | Décisions fondatrices de `FibTitan` (double profil disque A/B, calibration `B_leaf_GPU`, `TitanCert` & checkpoints, banque `16..32` premiers, fusion `bin == sci`, portes `M0`, codes `ARC-07`, purge `D-08`, boîte noire `--json`, couverture `> 90,0 %` / `>= 95,0 %`) | [`ADR-0001` §2](../adr/0001-architecture-fibtitan.md#2-décisions-architecturales-actées-d-01-à-d-10) |
| `D-PGM-*`, `RSK-PGM-11` | Décisions de programme transversales (chaîne I/O 3 étages `SlabFile`, harnais `fibtitan campaign`, suite de Lucas / `LUCC` v1 / surcoût OOC `pair`, vérificateur `titancert-wasm`) | [`ADR-0002`](../adr/0002-lucas-lucc-titancert-v12.md), [`README.md` §1 & §5](../../README.md) |
| `ARC-01`, `ARC-02`, `ARC-07` | Isolation boîte noire (`0-dep`, `0` import voisin), bijection DAG `11/13/4` et convention des codes de sortie (`0`, `2`, `3`, `4`, `5`) | [`internal/arch_test.go`](../../internal/arch_test.go), [`internal/cli/parse.go`](../../internal/cli/parse.go) |
| `SEC-EXEC-01`, `SEC-CERT-01`, `SEC-P3-*`, `SEC-P6-*` | Exécution sans shell sur liste blanche AST (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`), statut honnête `CERT_CONSISTENT_NOT_E2E_PROOF`, coupe-circuits TBW de campagne et CSP `'wasm-unsafe-eval'` hors-ligne | [`../../scripts/verify_invariants.go`](../../../scripts/verify_invariants.go), [`cmd/titancert-wasm/verifier.go`](../../cmd/titancert-wasm/verifier.go) |
| `PROTO-01`, `PROTO-02`, `PROTO-04`, `PROTO-06` | Discipline de preuve exécutée : distinction `[MESURÉ]` vs `[PROJETÉ]` et témoins négatifs obligatoires (`--self-test`, rejet `libaio.so`/`liburing.so`, rejet `90,0 % <= 90,0 %`, rejet clés JSON croisées `TitanCert`) | [`README.md` §6](../../README.md#6-état-des-benchmarks--preuves-vérifiées-proto-01--proto-02--proto-06), [`engines/cpu/Makefile`](../../engines/cpu/Makefile), [`engines/cuda/Makefile`](../../engines/cuda/Makefile) |
| `EF-*`, `ENF-*` | Exigences fonctionnelles et non fonctionnelles (`ENF-03` marge disque `35 GiB`, `ENF-04` réserve RAM OS `6 GiB`, `ENF-09` purge `D-08`, `ENF-11` planchers de couverture et nettoyage des profils) | [`internal/sysinfo/probe.go`](../../internal/sysinfo/probe.go), [`scripts/check.sh`](../../scripts/check.sh), [`scripts/check.ps1`](../../scripts/check.ps1) |
| `E-01`..`E-22`, `R-01`..`R-04` | Gardes d'écarts d'audit et de risques matériels (omission `ParentCassiniOK` sur `.fibc` brut, `E-04` restitution VHDX `SparseFile`, `E-06` budget RAM `R1`, `E-11` unicité `ShouldUseInproc`, `E-12` plafond JSONL `4096 o`, `E-14` `MaxCertFileBytes = 64 KiB`, `E-19` `MaxStderrBytes = 64 KiB`, `E-22` assertion positive `SignedSlab`, `R-01` `ext4` natif WSL2, `R-03` débit NVMe `>= 3,0 Go/s`, `R-04` plafond TBW) | [`internal/cli/`](../../internal/cli/), [`internal/protocol/protocol.go`](../../internal/protocol/protocol.go), [`engines/common/toom_ooc.hpp`](../../engines/common/toom_ooc.hpp) |
| `ADR-00NN` | Décisions d'architecture locales du module `GPU/` (`0001`–`0002`) | [`docs/adr/`](../adr/) |

## Étalons versionnés dans `GPU/`

Contrairement à `CPU/` (qui versionne un fichier texte `bench-baseline.txt` pour `benchstat`), `GPU/` versionne ses **12 vecteurs dorés binaires** directement dans [`contracts/`](../../contracts/) (`fib_{0,1,2,10,93,94}.fibc` et `lucas_{0,1,2,10,92,93}.lucc`), verrouillés par SHA-256 dans [`../../scripts/verify_invariants.go`](../../../scripts/verify_invariants.go) (`GoldenVectorsAligned`).
