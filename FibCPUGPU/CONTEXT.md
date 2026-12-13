# CONTEXT — Index minimal et glossaire `FibCPUGPU`

Index de contexte minimal (`IA-R5`) pointant vers [`PRD.md`](PRD.md), [`PLAN.md`](PLAN.md), [`README.md`](README.md) et [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md).

## État courant et jalons

- **Jalon actif** : **`J1` (`T04`–`T07`, `GATE-J0` `DONE` à `93925c7`)** — socle Go `1.26` stdlib `0-dep` progressif (`T03` → `8/6` en `J0`, jusqu'à `10/11` en `T13`), `11` invariants mécanisés (`TestRepoInvariants`), CLI manuelle (`8` sous-commandes), codecs `"FIBC"`/`"FIBS"`/`"FIBM"` v1, oracle `39` `FORBIDDEN_PRIMES`, `sysinfo` & IPC `protocol_version = 3` ; prochain jalon : socle C++20 `engines/common/*.hpp` & `C5`.
- **Défaut immuable** : `--target local` (`0 CU`, zéro code Colab sur `J0`–`J4`, `ZeroColabAndZeroCU`).
- **ADR de référence** : [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) (*Proposed* en `T01` → *Accepted* en `T15`, verrouillant `52` décisions `GM-*`).
- **Parcours vérifiés** : [`contracts/feature_map.md`](contracts/feature_map.md) (`FM-01`–`FM-32` sur `build/fibcpugpu(.exe)`, zéro `go run`).

## Glossaire du domaine

- **`C3 + C4 + C5`** : Architecture composite combinant le moteur exact NTT 3×64 bits (`p1` Goldilocks, `p2`/`p3` Montgomery), le planificateur `Milestone DAG` (`C4`) et le streaming parallèle `L1-Tiled` / `stride` $Q^\Delta$ / `stream` $O(1)$ (`C5`).
- **`"FIBC"` / `"FIBS"` / `"FIBM"` v1** : Formats binaires canoniques petit-boutistes — `"FIBC"` (24 o + limbes exacts), `"FIBS"` (32 o + blocs 64 termes + `SHA-256` 32 o, `e_out` post-arrondi), `"FIBM"` (32 o + résidus + `SHA-256` 32 o).
- **IPC `protocol_version = 3`** : Protocole JSONL (`<= 2 048 o`/ligne) `INIT → (COMMIT_ITEM → CHALLENGE_ITEM → PROOF_ITEM)* → DONE` (+ `--plan` `0600 O_EXCL` et `--ipc-out` en Mode B).
- **Politique RAM & VRAM** : `"ram"` (`>= 33 Gio`) ou `"spill-odirect"` (`[23, 33) Gio`, `<= 21,0 Gio`, `Δ Cached <= 32 Mio`) ; aiguillage VRAM paramétrique `req_tier_guard(maxN)` sur `V_budget = min(0,92·free, free - 1,0 Gio)`.
- **Digest 3-hash** : Triplet commutatif/associatif et sensible aux permutations `{xor64, sum64, indexed_mix_xor64}` via `SplitMix64`.
