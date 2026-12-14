# CONTEXT — FibCPUGPU (Index minimal, IA-R5)

- **Jalon courant** : `J4` réalisé (`T14` intégré dans `tests/`, `T15` intégré dans `cockpit/` Go+Web+docs `[MESURÉ]`, `0 CU`) ; prêt pour `GATE-J4` (prochain jalon opt-in `J5` : `T16`–`T19` hors périmètre `J4`).
- **Références normatives** : [`PRD.md`](PRD.md) (v1.4), [`PLAN.md`](PLAN.md), [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) (*Accepted*), [`README.md`](README.md) (100 % `[MESURÉ]`), [`contracts/feature_map.md`](contracts/feature_map.md), [`.agents/skills/fibcpugpu-verify/SKILL.md`](.agents/skills/fibcpugpu-verify/SKILL.md).
- **Intégration `J4` (`0 CU`)** :
  - `tests/` (`T14`) : `13/13` cibles locales (`fibcpugpu:cpu` 10B, `fibcpugpu:cuda` 100B), `TierUltra` (`50B`, `100B`, parité stream `1B`), `ErrColabForbidden`, `scripts/test-consolidated.{ps1,sh}`.
  - `cockpit/` (`T15`) : adaptateur boîte noire `internal/adapters/fibcpugpu`, `5` routes `/api/v1/fibcpugpu/{doctor,range,stride,stream,calibrate}` (`127.0.0.1` + `X-Cockpit-Token`), onglet UI `Experts -> FibCPUGPU` (`#experts/fibcpugpu`) conforme `AGENTS.md` (zéro JSX `style={{...}}`, badge `memory_mode` `"ram"`/`"spill-odirect"`).
- **Portes qualité (`0 CU`)** :
  - `FibCPUGPU\scripts\build-cpu.ps1` + `check.ps1` ; WSL2 `make check && ./scripts/check-wsl.sh` (`ptxas`, `stream`, `ntt`, `spill`, `dag`, `bailey`).
  - `scripts\test-consolidated.ps1` / `.sh` ; `go test -C cockpit -race -shuffle=on ./...` + `npm --prefix cockpit/web` (`typecheck|test|build|test:e2e`) + `embed_ui`.
- **Audits archivés** : [`docs/audits/j1-stream.md`](docs/audits/j1-stream.md) (`J1`), [`docs/audits/j2-cuda-100b.md`](docs/audits/j2-cuda-100b.md) (`J2`), [`docs/audits/j3-dag.md`](docs/audits/j3-dag.md) (`J3`).
- **Rappel strict `IA-R4` / `IA-R5`** : `0` shell AST Go, `0` `--no-verify`/`//nolint`/`@ts-ignore`/`eslint-disable`/`style={{...}}`, zéro processus CUDA concurrents, supprimer aussitôt tout `.fibc` géant éphémère.
