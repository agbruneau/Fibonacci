# Carte des fonctionnalités et parcours utilisateur réel (`IA-R2`)

Ce document inventorie les `32` parcours de bout en bout (`FM-01`–`FM-32`) exécutés exclusivement sur le **binaire compilé réel** (`./build/fibcpugpu` sous Linux/WSL ou `.\build\fibcpugpu.exe` sous Windows — jamais via `go run`).

| ID | Parcours sur binaire compilé | Coût | Observables obligatoires (`stdout` / `stderr` / exit) | Jalon |
|---|---|---:|---|---|
| **FM-01** | `fibcpugpu --help`, `fibcpugpu calc --help`, `fibcpugpu --version`, `-V` | `0 CU` | `stdout` LF sans CR, `fibcpugpu <version> (<commit>)`, `exit 0` | `J0` |
| **FM-02** | Rejets syntaxe `N` (`1b`, `+5`, `-1`, `1_000`, `1e9`, `""`, overflow `u64`, `unknown --help`, `--version extra`) | `0 CU` | `stdout` vide, `stderr` `fibcpugpu: invalid ...`, `exit 2` | `J0` |
| **FM-03** | Sonde `stderr` fermé (`fibcpugpu --version 2>&-`) et `EPIPE` sur pipe `stdout` fermé (`head -c 64`) | `0 CU` | `2>&- → exit 0` ; `EPIPE → exit 4`, `0` `.tmp` résiduel | `J0` |
| **FM-04** | `fibcpugpu doctor --json` (Windows & WSL2) et cas dégradé | `0 CU` | `schema_version=1`, `ok=true → exit 0` (`ok=false → exit 4`), `memory_mode_100b`, `zero_cu` | `J0` |
| **FM-05** | `fibcpugpu verify` sur 6 vecteurs dorés `contracts/fib_*.fibc`, `.fibc.zst`, `.fibs`, `.fibm`, corruption 1-bit, troncature, absent, `--parity` | `0 CU` | `exit 0` valide (`schema_version=1`), `exit 3` corrompu/tronqué (`fibcpugpu: verification failed:`), `exit 2` absent | `J0` |
| **FM-06** | Garde pré-vol $\Theta(N^2)$ : `fibcpugpu range 0..1B --format bin -o tmp.fibc` et cible `G:`/`FAT32` | `0 CU` | Rejet `< 50 ms`, `disk_required_bytes=`, `exit 4`, `0` fichier créé | `J0` |
| **FM-07** | `fibcpugpu calc {0,1,2,93,94,1000,1M} --engine cpu --format bin --json -o tmp.fibc` | `0 CU` | Parité SHA-256 `FibCPU`, `verified=true` | `J1` |
| **FM-08** | `fibcpugpu range 1000000..1002000 --format bin\|sci\|digest` (CPU `L1-Tiled`) | `0 CU` | Parité octet par octet `FibCPU`, digest 3-hash exact | `J1` |
| **FM-09** | `fibcpugpu range 1000000000..1000004096 --format none --json` (CPU 24T, dès `T05`) | `0 CU` | `count = 4097`, `last_bitlen = 694244757` (`step_ms > 0` ; débit `>= 3 500 t/s` exigé sous `FIBCPUGPU_PERF_GATE=1`) | `J1` |
| **FM-10** | `fibcpugpu stride 0..100K --step Δ` (`Δ ∈ {1,12,13,92,93,1000,2000,20000}`), `Δ=0 → exit 2` | `0 CU` | Parité `100 %` 4 régimes, `Δ=0 → exit 2` | `J1` |
| **FM-11** | `fibcpugpu stream 0..50K --format sci --precision P` (`P ∈ {1, 7, 15, 34}`) | `0 CU` | `0/200 004` divergences vs `FibCPU` | `J1` |
| **FM-12** | `fibcpugpu stream 0..100M --format digest --modulus 2^64` (`CPU 1T` vs `24T` vs `CUDA`) | `0 CU` | `{5e63c8710f048701, ac5626fcced45757, bcd2c465d15cc36b}` identique | `J1` |
| **FM-13** | `fibcpugpu stream 0..100B --format digest` (`2^64`, `P=7`, `P=34`, GPU) | `0 CU` | Digests 3-hash + `bf512=0`, `exit 0` (`< 450 ms` `mod`, `< 2 000 ms` `P=7`, `< 3 500 ms` `P=34` exigés sous `FIBCPUGPU_PERF_GATE=1`) | `J1` |
| **FM-14** | `fibcpugpu stream 0..10K --format sci-bin\|mod` + `fibcpugpu verify` | `0 CU` | `"FIBS"`/`"FIBM"` v1 `SHA-256` `PASS`, corrompu `exit 3`, `--zstd → exit 2` | `J1` |
| **FM-15** | `fibcpugpu stream 0..100B --format sci-bin -o big.fibs` | `0 CU` | Rejet pré-vol `exit 4` (`disk_required_bytes=`), `0` fichier créé | `J1` |
| **FM-16** | `fibcpugpu calc 10B --engine cuda --format bin -o f10b.fibc --json` + `verify --parity` (`100M`) | `0 CU` | SHA-256 `725499faec5b` (`10B`), `tail_zero_ok=true` | `J2` |
| **FM-17** | `fibcpugpu calc 50B --engine cuda --json` & `100B --spill auto --json` | `0 CU` | `verified=true`, `C(i)-2buf` (`50B`) / `C(i)` (`100B`, prioritaire devant `C(ii-b)` depuis Piste 2) sous RTX 5080 réelle | `J2` |
| **FM-18** | `fibcpugpu calc 100B --engine cuda --spill on` vs `--spill off` *(+ `FIBCPUGPU_MAX_RAM_MIB`)* | `0 CU` | `--spill on` (`spill-odirect`, `<= 21,0 Gio`, `Δ Cached <= 32 Mio`) ; `--spill off < 33 Gio → exit 4` | `J2` |
| **FM-19** | Injection fautes IPC + `--timeout`/`SIGINT` (`TestTimeoutAndSIGINTCleanupExit5`) | `0 CU` | Faute `exit 3` (`0` `.fibc`) ; signal/timeout `exit 5` (`0` `.tmp`/`.spill`) | `J2` |
| **FM-20** | `fibcpugpu calc 10B --engine cpu --json` (`C2` C++20 pur) | `0 CU` | SHA-256 `725499faec5b`, `verified=true` | `J2` |
| **FM-21** | `fibcpugpu list 100K,1K,10K --format bin -o u.fibc`, doublons & pipe non-monotone `> 256 Mio` | `0 CU` | Ordre `pwrite`, doublons sans recalcul, pipe `> 256 Mio → exit 2` | `J3` |
| **FM-22** | `fibcpugpu list 1B,10B,50B,100B --format bin -o milestones.fibc --json` + `verify` | `0 CU` | `13 971 618 624 o`, `dag_nodes=29`, gain `>= 25 %` | `J3` |
| **FM-23** | `FIBCPUGPU_MAX_VRAM_MIB=2560 fibcpugpu calc 50B --engine cuda` (`C(iii)` Bailey) | `0 CU` | `verified=true`, parité SHA-256 palier actif, `VRAM <= 2,20 Gio` | `J3` |
| **FM-24** | `fibcpugpu bench --warmup 1 --runs 3 10M 100M --json --out bench.json` & `--calibrate` | `0 CU` | Stats `schema_version=1`, profil ABBA atomique | `J3` |
| **FM-25** | `scripts/test-consolidated.{ps1,sh}` (`standard`, `high`, `extreme`, `ultra`) | `0 CU` | `fibcpugpu:cpu` et `fibcpugpu:cuda` verts + `50B`/`100B` | `J4` |
| **FM-26** | Web Cockpit (`127.0.0.1:8765`, `Experts → FibCPUGPU`) Vitest + Playwright | `0 CU` | `0` erreur console, `AGENTS.md` WCAG AA/AAA, `0` inline style | `J4` |
| **FM-27** | `fibcpugpu colab doctor --json` & `fibcpugpu colab status --json` | `0 CU` | `4/4` scopes ADC, `sessions: []`, `0` secret | `J5` |
| **FM-28** | Rejets statiques `J5` (TPU, flags Colab sur `local`, `range bin`, `stream sci/mod`, etc.) | `0 CU` | Rejet immédiat `exit 2` (`0` appel `colab`) | `J5` |
| **FM-29** | `scripts/check-colab-cpu-smoke.sh` (`F(1M)` Colab CPU) | `<= 0,01 CU` | `verified=true`, parité `FibCPU`, `sessions_leaked=0` | `J5` |
| **FM-30** | Oracle distant `100B` (`--target colab --accelerator cpu --high-mem` / `l4`, `--max-cu`) | `~0,02–0,13 CU` | Certificat `< 2 Ko`, parité `j2-cuda-100b.md` (ou arrêt propre `WallClockBreaker`/`timeout`), `sessions_leaked=0` | `J5` |
| **FM-31** | `scripts/check-colab-gpu-smoke.sh` (`t4`/`l4`, ou `--a100` opt-in) | `<= 0,15 CU` | Fatbinary + `--remote-build` (`-arch=native`), `tail_zero_ok=true`, `sessions_leaked=0` | `J5` |
| **FM-32** | Orchestration hybride 4 piliers (`--target hybrid`) + `v2-colab-mock.spec.ts` | `0` / `<= 0,15 CU` | Digest 4 piliers identique, double certif `< 2 Ko`, `1 GPU + K CPU`, `sessions_leaked=0`, verrou `SEC-CU-01` | `J5` |

## Synthèse post-`GATE-J5` (durcissement `internal/fibc` & gains Piste 2 `[MESURÉ]`)

Les **`32/32` parcours (`FM-01`–`FM-32`)** demeurent vérifiés sur binaire compilé (`0 CU` local, `11` paquets / `12` arêtes / `5` feuilles pures, `13/13` invariants) après les deux évolutions post-`GATE-J5` :

- **Durcissement `internal/fibc` (`aed5fa1`, `FM-05`, `FM-14`)** : couverture `-race` **`96,9 %`** Windows / **`95,4 %`** WSL2, **`10,7 M`** d'exécutions fuzz sur `4` cibles (`0` panic, `0` échec), `0` alerte `golangci-lint`/`govulncheck` ; validation streaming `"FIBC"`/`"FIBS"`/`"FIBM"` v1, formateur `sci` `O(1)` vérifié sur tables 2048 bits et streaming `zstd` sans shell (priorité aux erreurs destination et repli Windows → WSL2).
- **Gains mesurés Piste 2 (`f9316d9`, `FM-16`–`FM-23`)** : préfixe **`C(0-compact)`** 100 % VRAM (`0 → 25B`), **`C(i)` prioritaire devant `C(ii-b)`**, `Pipeline3Stage` `cap_words = 2*L+8` + **`MADV_HUGEPAGE`**, Montgomery CPU `0 DIVQ`, `bailey_4step.cu` `blk_w_` dynamique (`N_fft = 2^32`), `SelectRAMPolicy > 100B` + `FIBCPUGPU_MAX_RAM_MIB`, `0` spill PTX (`sm_75..sm_120`) et couverture globale **`91,1 %`** Windows / **`90,7 %`** WSL2. Temps wall-to-wall `[MESURÉ]` sur RTX 5080 (`verified=true`, parité `SHA-256` `64/64` avec `FibCPU`) : **`10B`** en **`1,092 s`** WSL2 (`1,331 s` Win, `4,76×`), **`50B`** en **`8,243 s`** WSL2 (`8,295 s` Win, `2,99×`), **`100B`** en **`18,55 s`** Win / **`18,78 s`** WSL2 (`3,41×`/`3,56×` ; `--spill on` `38,28 s` WSL2 `20,74 Gio`) et **`Milestone DAG`** `{1B,10B,50B,100B}` en **`19,89 s`** Win (`3,17×`, `-30,96 %` vs `4×calc`).
