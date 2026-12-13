# CONTEXT — Index minimal et glossaire `FibCPUGPU`

Index de contexte minimal (`IA-R5`) pointant vers [`PRD.md`](PRD.md), [`PLAN.md`](PLAN.md), [`README.md`](README.md) et [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md).

## État courant et jalons

- **Jalon actif** : **`J2` (`T08`–`T10`, `GATE-J0` `DONE` à `93925c7`, `GATE-J1` `DONE` à `30942a9` : `T04=4bc2f21`, `T05=e0f81ec`, `T06=9d8a7d0`, `T07=2d654c5`/`30942a9`)** — socle Go `1.26+` `0-dep` + C++20 CPU (`L1-Tiled`, `stride` 4 régimes `REV-14`, `sci-stream` `P=1..34` + `BF512`) et moteur CUDA `stream` (`BlockAdd`/`Leapfrog Q^32`/`smem 32x33` coalescé `>= 750 Go/s`, `0` spill, `FM-12`/`FM-13`, audit [`docs/audits/j1-stream.md`](docs/audits/j1-stream.md)) ; prochain jalon : noyaux CUDA NTT 3×64b (`C3`) et pipeline local `F(100B)`.
- **Défaut immuable** : `--target local` (`0 CU`, zéro code Colab sur `J0`–`J4`, `ZeroColabAndZeroCU`).
- **ADR de référence** : [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) (*Proposed* en `T01` → *Accepted* en `T15`, verrouillant `52` décisions `GM-*`).
- **Parcours vérifiés** : [`contracts/feature_map.md`](contracts/feature_map.md) (`FM-01`–`FM-32` sur `build/fibcpugpu(.exe)`, zéro `go run`).

## Glossaire du domaine

- **`C3 + C4 + C5`** : Architecture composite combinant le moteur exact NTT 3×64 bits (`p1` Goldilocks, `p2`/`p3` Montgomery), le planificateur `Milestone DAG` (`C4`) et le streaming parallèle `L1-Tiled` / `stride` $Q^\Delta$ / `stream` $O(1)$ (`C5`).
- **`"FIBC"` / `"FIBS"` / `"FIBM"` v1** : Formats binaires canoniques petit-boutistes — `"FIBC"` (24 o + limbes exacts), `"FIBS"` (32 o + blocs 64 termes + `SHA-256` 32 o, `e_out` post-arrondi), `"FIBM"` (32 o + résidus + `SHA-256` 32 o).
- **IPC `protocol_version = 3`** : Protocole JSONL (`<= 2 048 o`/ligne) `INIT → (COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM)* → DONE` (+ `--plan` `0600 O_EXCL` et `--ipc-out` en Mode B).
- **Politique RAM & VRAM** : `"ram"` (`>= 33 Gio`) ou `"spill-odirect"` (`[23, 33) Gio`, `<= 21,0 Gio`, `Δ Cached <= 32 Mio`) ; aiguillage VRAM paramétrique `req_tier_guard(maxN)` sur `V_budget = min(0,92·free, free - 1,0 Gio)`.
- **Digest 3-hash** : Triplet commutatif/associatif et sensible aux permutations `{xor64, sum64, indexed_mix_xor64}` via `SplitMix64`.
