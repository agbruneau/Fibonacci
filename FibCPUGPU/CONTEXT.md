# CONTEXT — FibCPUGPU (Index minimal, IA-R5)

- **Jalon courant** : `J3` clôturé (`T11`–`T13` `DONE`, `0 CU`) → prochain jalon **`J4`** (`T14`–`T16` : orchestration `Colab` `0 CU` par défaut, pont `TUI`/observabilité et `GATE-J4`).
- **Références normatives** : [`PRD.md`](PRD.md) (v1.4), [`PLAN.md`](PLAN.md), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md), [`contracts/feature_map.md`](contracts/feature_map.md), [`.agents/skills/fibcpugpu-verify/SKILL.md`](.agents/skills/fibcpugpu-verify/SKILL.md).
- **Portes qualité (`0 CU`)** :
  - Windows PS 5.1 : `powershell -NoProfile -ExecutionPolicy Bypass -File FibCPUGPU\scripts\build-cpu.ps1` puis `check.ps1` (`-race`, `>= 90,0 %`, `0` lint/CVE, `10/11` arch, `11/11` invariants, `FM-01`–`FM-24`).
  - WSL2 : `./scripts/build-cpu-wsl.sh`, `./scripts/build-cuda-wsl.sh`, `./scripts/check-wsl.sh` (`check-ptxas-spill`, `test-stream`, `test-ntt`, `test-pipeline-spill`, `test-c2`, `test-dag-ops`, `test-bailey`, `check.sh`, isolation monorepo).
- **Audits archivés** : [`docs/audits/j1-stream.md`](docs/audits/j1-stream.md) (`J1`), [`docs/audits/j2-cuda-100b.md`](docs/audits/j2-cuda-100b.md) (`J2`), [`docs/audits/j3-dag.md`](docs/audits/j3-dag.md) (`J3`).
- **Rappel strict `IA-R4` / `IA-R5`** : `0` modification hors `FibCPUGPU/` (`J0`–`J3`), `0` shell AST Go, `0` `--no-verify` / `//nolint`, zéro processus CUDA concurrents, supprimer immédiatement tout `.fibc` géant éphémère.
