# Fib (`agbruneau/Fibonacci`)

Monorepo ([`agbruneau/Fibonacci`](https://github.com/agbruneau/Fibonacci), modules Go `github.com/agbruneau/Fib/*`) réunissant quatre modules complémentaires autour du calcul exact des nombres de Fibonacci $F(N)$ et de Lucas $L(N)$ (`--sequence fib|lucas|pair`) :

- **[`CPU/`](CPU/)** (**FibCalc v6.0.0** / `fibcalc`, module `github.com/agbruneau/Fib/CPU`) : calculateur CPU haute performance réécrit en Go natif autour d'une représentation unifiée `[]uint64` (`limbBits = 64`, [ADR-0019](CPU/docs/adr/0019-native-uint64-stateless-rewrite.md), DAG `9/7` à `7` packages de production, `0` état global métier), réunissant Fast Doubling de Takahashi (`fast`), exponentiation matricielle symétrique (`matrix`) et vérification croisée concurrente (`all`), prenant en charge Fibonacci $F(N)$, Lucas $L(N)$ et les paires simultanées (`-sequence fib|lucas|pair`, `LUCC` v1, `TitanCert v1.1 / v1.2`), avec moteur arithmétique 3 paliers (Karatsuba → Fermat FFT → NTT `3×64` bits), profiling PGO (`-pgo=auto`) et écriture atomique.
- **[`GPU/`](GPU/)** (**FibTitan** / `fibtitan`, module `github.com/agbruneau/Fib/GPU`) : moteur autonome orienté très grande échelle jusqu'à $N = 2{,}5 \times 10^{18}$ (`MaxBitlen = 2^61`), orchestré en Go stdlib sans dépendance tierce (`0` `go.sum`, `0` `package.json`, DAG `11/13/4`) avec workers natifs C++20 et CUDA C++20, exécution Out-of-Core (`io_uring` + `Toom-2..6`), empreinte disque résiduelle nulle par défaut (`0 CU` en local), vérification cryptographique (`TitanCert v1.1 / v1.2`, `FIBC` v1 et `LUCC` v1) et vérificateur public WebAssembly hors-ligne (`GPU/cmd/titancert-wasm` + portail statique `GPU/web/verifier/`).
- **[`Colab/`](Colab/)** (**FibColab v1.0.0** / `fibcolab`, module `github.com/agbruneau/Fib/Colab`, tags `Colab/v*`) : orchestrateur cloud à la demande en boîte noire en Go stdlib sans dépendance tierce (`0` `go.sum`, `0` `unsafe`, `0` `//nolint`, schéma JSON `fibcolab-v1`), pilotant les binaires compilés `CPU/` et `GPU/` sur une VM Google Colab éphémère (`--provider colab` via `google-colab-cli` `>= 0.8.1`) ou sur une VM GPU NVMe distante via OpenSSH durci (`--provider ssh`, `x86_64`/`aarch64`, refus *fail-closed* CUDA sur `aarch64`, `--timeout <= 12h`, `--campaign-timeout <= 24h`, `fibcolab campaign --profile B`), avec politique **`0 CU / 0 USD`** par défaut (`--yes-spend-cu` / `--yes-spend-usd`, `0 CU / 0 USD` en tests et portes locales).
- **[`Cockpit/`](Cockpit/)** (**FibCockpit v1.3** / `cockpit`, module `github.com/agbruneau/Fib/Cockpit`) : cockpit Web local Windows 11 / WSL2 en Go `1.26.1` stdlib sans dépendance tierce (`0` `go.sum`, `0` `//nolint`, `unsafe` confiné à `proc_windows.go`, DAG `10/22/2`, `22` routes `/api/v1/*` (`21` REST + `1` SSE), arrêt `CTRL_CLOSE_EVENT < 3 s`) + SPA React `19+` / TypeScript / Vite `8+` embarquée via `//go:embed -tags embed_web`, thème ergonomique **Black Dark Orange Brûlé** (`dark` + `high-contrast`, `7` vues), temps réel par **`fetch()` streaming SSE universel** (`X-Cockpit-Token`, `0` cookie, `0` `EventSource`, `0` CDN, throttling `<= 5 Hz`), gestion des checkpoints OOC, inspecteur SVG **`MerkleProofTree`** et pilotage `--provider ssh` (`USD/h`), pilotant `CPU/`, `GPU/` et `Colab/` en boîte noire sur `127.0.0.1` avec portes qualité **`0 CU / 0 USD`**.

## Comparatif `CPU/` vs `GPU/` vs `Colab/` vs `Cockpit/`

| Dimension | `CPU/` — FibCalc (`fibcalc`) | `GPU/` — FibTitan (`fibtitan`) | `Colab/` — FibColab v1.0.0 (`fibcolab`) | `Cockpit/` — FibCockpit (`cockpit`) |
| --- | --- | --- | --- | --- |
| **Module Go & toolchain** | `github.com/agbruneau/Fib/CPU` · Go `>= 1.26.1` | `github.com/agbruneau/Fib/GPU` · Go `>= 1.26.1` | `github.com/agbruneau/Fib/Colab` · Go `>= 1.26.1` | `github.com/agbruneau/Fib/Cockpit` · Go `>= 1.26.1` (Node `>= 22` + `pnpm` au build/tests web uniquement) |
| **Rôle** | Calculateur CPU haute performance (`fast`, `matrix`, `all`), moteur arithmétique 3 paliers (`Karatsuba`/`Fermat`/`NTT`), streaming `-list`/`-range` et attestation `TitanCert v1.1/v1.2` | Calcul exact à très grande échelle (in-process, natif CPU/CUDA et Out-of-Core) avec preuve cryptographique | Orchestrateur cloud à la demande en boîte noire (`--provider colab` & `--provider ssh` : cross-build `linux/{amd64,arm64}`, exécution distante, certification croisée CPU × GPU, `campaign`, purge & arrêt garantis) | Cockpit Web local unifié en boîte noire (découverte & `8` builds locaux, `doctor`/`auth-check`, pré-vol `plan`, studio SSE, `verify`/`compare-certs`, historique JSONL) |
| **Échelle cible** | En mémoire vive (hybride Fermat FFT $< 192\text{ Mi}$ limbs / NTT 3 premiers $\ge 192\text{ Mi}$ limbs ; mode Compact si `0 < -memory-limit < 48 GiB` ; $F(100\text{B})$ certifié `64/64` en `104,38 s` Direct / `130,52 s` Compact `<= 32 GiB`) | $F(0)$ jusqu'à `2_500_000_000_000_000_000` ($2{,}5 \times 10^{18}$, `MaxBitlen = 2^61`) avec débordement NVMe Out-of-Core (`[MESURÉ]` local `0 CU` : $F(100\text{B})$ `22,43–23,91 s` `100%_RAM`, $F(500\text{B})$ `25 min 33,7 s` / `80,82 Gio`, $F(1\text{T})$ `57 min 18,3 s` mur / `161,64 Gio` pic, `0 o` résiduel `D-08` ; $F(1{,}5\text{T})..F(4{,}39\text{T})$ `[PROJETÉ]`) | VM Google Colab (`T4` / `T4 --high-mem` / `L4` / `A100` / `G4` / `H100` / `CPU`) ou VM GPU NVMe distante via OpenSSH (`--provider ssh`), planification hors-ligne `R0..R3` (`N < 2T`), vérification croisée zéro-`.fibc`-disque (`TitanCert v1.1/v1.2`) | Pilote `CPU/`, `GPU/` et `Colab/` jusqu'à `2_500_000_000_000_000_000` (`BigInt` côté web, `uint64 -> string` JSON/SSE), confinement `6` `*os.Root` Windows + spill WSL2 `ext4` `/var/tmp/fibcockpit/`, `0 o` `.fibc` résiduel (`D-08`) |
| **Langages et backends** | Go natif `[]uint64` (`0` `unsafe`, `0` `//go:linkname`, `0` `//nolint`, `0` `#nosec` prod+tests), `11` noyaux vectoriels `amd64` ([`arith_amd64.s`](CPU/internal/arith/arith_amd64.s), dont `addMulVVWBMI2`) / `10` `arm64` ([`arith_arm64.s`](CPU/internal/arith/arith_arm64.s)) + `20` noyaux NTT/Garner ([`ntt_amd64.s`](CPU/internal/arith/ntt_amd64.s), [`ntt_arm64.s`](CPU/internal/arith/ntt_arm64.s), `0` AVX-512 `zmm`) + repli Go pur (`-tags purego`) | Orchestrateur Go (`unsafe` confiné à `probe_windows.go`), worker CPU C++20 (`x86-64-v3` / `armv8.2-a`, `0` AVX-512 `zmm`), worker CUDA C++20 (`nvcc`, `--cudart static`, `sm_80..sm_120`, `0` spill PTX) | Orchestrateur Go (`0` `unsafe`, `0` `//nolint`) + agent Python 3 embarqué ([`remote_agent.py`](Colab/internal/colabcli/embedded/remote_agent.py) : `dir_fd`+`O_NOFOLLOW`, `shred_file` `64 KiB`, `os.environ.pop`, `killpg`, `AgentSpec.Nonce`); pilote `fibcalc` et `fibtitan`/`fibtitan-cuda`/`fibtitan-cpu` via `colab` CLI (`>= 0.8.1`, `0` shell) ou OpenSSH durci (`--provider ssh`, `ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`, refus *fail-closed* CUDA `aarch64`, `0` shell) | Serveur Go `1.26.1` (`unsafe` confiné à `proc_windows.go`, Job Object + `CTRL_BREAK_EVENT`) + superviseur Python 3 embarqué ([`wsl_supervisor.py`](Cockpit/internal/adapters/embedded/wsl_supervisor.py), `0` shell) + SPA React `19+` / TypeScript strict / Vite `8+` embarquée (`//go:embed -tags embed_web`, `0` style JSX inline) |
| **Dépendances tierces** | `golang.org/x/sync`, `golang.org/x/sys`, `pgregory.net/rapid` (tests uniquement) — `0` TUI, `0` `gopsutil`, `0` `gmp` | **Zéro** dépendance tierce Go (`0` `go.sum`) et **zéro** bibliothèque C/C++ externe (`0` `libgmp`, `libzstd`, `liburing`, `libcufft`) | **Zéro** dépendance tierce Go (`0` `go.sum`); dépendance runtime externe `google-colab-cli` (`>= 0.8.1`, ADC) dans WSL2/Linux ou client OpenSSH (`--provider ssh`) | **Zéro** dépendance tierce Go (`0` `go.sum`); frontend prod minimal (`react`, `react-dom`); zéro runtime Node à l'exécution de `cockpit.exe` |
| **Algorithmes et régimes** | `fast` (Takahashi à 2 carrés + préfixe `uint64` + arène `~2,66×`), `matrix` (`signedNat`, `FibSym` + Strassen-Winograd + `LocalFFTCache`), `all` (`fast` + `matrix` concurrents avec contrôle d'égalité), streaming (`StreamRange`, `StreamIndices`) | `R0` (`0..93` `uint64`), `R1` (`94..50M` Go `math/big` Takahashi + Lucas + Milestone DAG), `R2` (feuille unique NTT `3×64` `15-smooth` CPU/CUDA), `R3` (Out-of-Core `Toom-2..6`, `SB2x2`/`SB3x3`, `io_uring` / repli `O_DIRECT` 3 niveaux) | Délégation boîte noire aux moteurs `CPU/` et `GPU/`; gardes budgétaires `CU` & `USD/h` (`--yes-spend-cu` / `--yes-spend-usd`, `--max-cu 10.0` défaut, `--timeout <= 50m` Colab / `<= 12h` SSH, `--keep-session`+`--ttl`, `--fallback-tier`, `--fallback-cpu`, reprise `--resume`/`--resume-run-id`), auto-test `F(1M)` post-build CUDA, sous-contextes `SessionLease.Release()` (`< 30 s`), `leases.json` verrouillé (`Flock`/lockfile) anti-orphelins | Délégation boîte noire aux `3` moteurs (`0` calcul Fibonacci réimplémenté); ordonnanceur FIFO (`gpuLocalSem`, `heavyLocalSem`, `colabSem`, `engineBuildMu`), `--merkle-chunk 16M` synchronisé, progression SSE universelle (`<= 5 Hz`), double barrière `0 CU / 0 USD` (`confirm_spend_cu` / `confirm_spend` + `<dialog>` `ColabConfirmModal` unifiée) et arrêt parallèle `CTRL_CLOSE_EVENT < 3 s` |
| **Vérification et oracle** | Oracle indépendant [`generate-golden`](CPU/cmd/generate-golden/main.go), 12 empreintes canoniques `FIBC`/`LUCC` v1 (`0..94`), attestation cryptographique `TitanCert v1/v1.1/v1.2` (`16..32` premiers 63 bits, `ExactBitlen`/`ExactBitlenLucas` 128 bits, Binet 832 bits, `M1`/`M2`, Cassini, Pell, `BoundarySHA256`, Merkle RFC 6962, Ed25519 opt-in, `cert.Compare`), `-algo all`, `10` cibles `Fuzz*` (`make fuzz-smoke`), suite e2e & différentielle | Protocole Commit-Then-Challenge (`16..32` premiers 63 bits CSPRNG), `ExactBitlen`/`ExactBitlenLucas` 128 bits, Binet 832 bits, témoins `M1`/`M2` + Pell, `BoundarySHA256`, Merkle RFC 6962 (`merkle_proof` JSON), `TitanCert v1.1/v1.2` ($\le 4\text{ KiB}$ / $\le 6\text{ KiB}$ `pair`, Ed25519 opt-in), 12 vecteurs dorés (`6 .fibc` + `6 .lucc`), vérificateur public WebAssembly hors-ligne `titancert-wasm` (`GPU/web/verifier/`, streaming `File.slice()` `16 MiB` $O(1)$ RAM, `0` CDN), 3 cibles `Fuzz*` (`3/3` PASS, `11,8M` exécutions, `0` crasher) | Signature Ed25519 éphémère en `/dev/shm` (`dir_fd`+`O_NOFOLLOW`, `0600` + `shred_file` `64 KiB`), `TitanCert v1.1/v1.2` (`--sequence fib\|lucas\|pair`) + Merkle `16 MiB`, `fibcalc -compare-cert` + `fibtitan verify`, `--remote-fibc-verify` opt-in en 2 passes, `7` cibles `Fuzz*` `0-dep` (`make fuzz-smoke`), E2E local réel `0 CU` (`F(0)`, `F(93)`, `F(94)`, `F(100 000)`), fumées distantes opt-in (`FIBCOLAB_LIVE_CU=1` / `FIBCOLAB_LIVE_SSH=1`) | Délégation à `fibtitan verify` (`.fibc`/`.lucc`, `merkle_proof` SVG `MerkleProofTree`) et `fibcalc -verify` / `-compare-cert -machine`, inspecteur `TitanCert v1.1/v1.2` (`BigInt`, badge `Pell Identity OK/FAIL`), gestion confinée checkpoints OOC (`22` routes `/api/v1/*` : `21` REST + `1` SSE, `6` `*os.Root` + `1` `history/`), tickets `30s` à usage unique, `5` statuts de preuve honnêtes, E2E Playwright sur `cockpit.exe` embarqué (`10/10`, `0 CU / 0 USD`, `0` requête externe) |
| **Couverture & invariants** | `91,1 %` (qualification J7 `2026-12-30`, ADR-0019 ; plancher `>= 90,0 %` ; `9` paquets (`7` prod) / `7` arêtes ; `11` invariants autonomes + témoins négatifs : `0 unsafe`, `0 //nolint`, `0 #nosec`, `0 ReadMemStats`, `0 AVX-512 zmm` ; `6` cibles cross-build incl. `linux/386` et `-tags purego -race` ; garde `STR-02` `Dockerfile`↔`Makefile` ; `0` lien Markdown brisé) | Go `93,5 %` (`Gate 1` `2026-12-29` `0f03fba`; `fibc` `95,9 %`, `oracle` `95,4 %`; `11` paquets / `13` arêtes / `4` feuilles; `0` `package.json`; `0` lien Markdown brisé); C++20 `50/50` ASan/UBSan + `9/9` TSan (`93,60 %` gcov); CUDA host `91,48 %` gcov (`300/300` `0` spill, `compute-sanitizer` `0` erreur); WASM `tsc --checkJs` + Playwright E2E `5/5` (`0` req. externe) | Go `93,9 %` Win / `93,8 %` WSL2 (`2026-12-31`; `> 90,0 %` global, `internal/budget` `98,3 %`, `internal/remoteprobe` `99,8 %`, `internal/report` `97,6 %` Win / `95,7 %` WSL2; `9` paquets / `10` arêtes / `5` feuilles; `7` fuzzers `testing.F` `0-dep`; `0` lien Markdown brisé; `py_compile` + test Linux `remote_agent.py`; **`0 CU / 0 USD`** en tests et portes locales) | Go `92,0 %` Win / `91,8 %` WSL2 (`2026-12-30`; `> 90,0 %` global, `domain` `98,6 %`, `artifacts` `95,3 %`, `scheduler` `97,3 %`; DAG `10` paquets / `22` arêtes / `2` feuilles; `2` fuzzers `testing.F` `0-dep`; `0` lien Markdown brisé; `py_compile` sur `wsl_supervisor.py`); Web `typecheck`/`lint` `0`, Vitest `57/57` (`93,81 %` Stmts / `93,87 %` Lines), Playwright E2E `10/10` PASS; **`0 CU / 0 USD`** |
| **Interface (UI / CLI)** | CLI pur `37` flags (incluant `-cert-out`, `-verify`, `-compare-cert`, `-progress-stderr`, `-machine`, `-q`, `-list`, `-range`) + `21` variables `FIBCALC_*` et `NO_COLOR` | CLI à 8 sous-commandes (`calc`, `list`, `verify`, `plan`, `doctor`, `campaign`, `version`, `help`), parseur manuel sans `flag`, suffixes `k`/`m`/`b`/`g`/`t`, `--json`, `-q` + portail statique WASM `GPU/web/verifier/` (`dark`/`high-contrast`) | CLI à parseur manuel sans `flag` + matrice stricte de drapeaux (`auth-check`, `plan`, `probe`, `run`, `cross-verify`, `campaign`, `session`, `stop`, `version [--json]`, `help [<cmd>]`), `--provider colab\|ssh`, schéma `fibcolab-v1`, `--json`, `-q`; notebook compagnon [`fibcolab_ondemand.ipynb`](Colab/notebooks/fibcolab_ondemand.ipynb) | Interface Web locale **Black Dark Orange Brûlé** (`dark` + `high-contrast`, `7` vues : `#dashboard`, `#studio`, `#cpu`, `#gpu`, `#colab`, `#verify`, `#history`), `fetch()` streaming SSE (`X-Cockpit-Token`, `0` `EventSource`); CLI `cockpit` (`--addr`, `--repo-root`, `--data-dir`, `--open`, `--version`) |
| **Plateformes** | Linux, Windows, macOS (`amd64`, `arm64`, cross-build `linux/386`, `windows/arm64`, `darwin/arm64`, `purego`), Docker distroless multi-arch reproductible (`SOURCE_DATE_EPOCH`, `-pgo=auto`, `0` `apt-get`) | Orchestrateur Go Linux/WSL2 et Windows (`R0`/`R1`); workers natifs `fibtitan-cpu` (`x86_64`/`aarch64`) et `fibtitan-cuda` sous Linux/WSL2; navigateur hors-ligne (`wasm32` `titancert-wasm`) | Orchestrateur Go Windows (via pont `wsl.exe` sans shell) et Linux/WSL2; cibles VM Google Colab Ubuntu 24.04 (`linux/amd64`) et VM GPU NVMe OpenSSH (`linux/{amd64,arm64}`) | Windows 11 (`amd64`, binaire autonome `cockpit.exe` + pont WSL2) et Linux / WSL2 (`127.0.0.1` strict) |
| **Licence** | Apache-2.0 ([`CPU/LICENSE`](CPU/LICENSE)) + attributions BSD-3-Clause ([`CPU/NOTICE`](CPU/NOTICE)) | Apache-2.0 ([`GPU/LICENSE`](GPU/LICENSE)) | Apache-2.0 ([`Colab/LICENSE`](Colab/LICENSE)) | Apache-2.0 ([`LICENSE`](LICENSE) racine) |

## Socle technique partagé

Les moteurs `CPU/` et `GPU/`, ainsi que l'orchestrateur `Colab/` et le cockpit Web `Cockpit/` qui les pilotent en boîte noire, partagent un contrat numérique, binaire et architectural cohérent, validé de bout en bout par la suite d'interopérabilité croisée ([`scripts/test-interop.ps1`](scripts/test-interop.ps1) / [`scripts/test-interop.sh`](scripts/test-interop.sh)) :

- **Format binaire `FIBC` v1 & extension `LUCC` v1 (`ADR-0002`)** ([`CPU/internal/fibc/format.go`](CPU/internal/fibc/format.go), [`GPU/internal/fibc/fibc.go`](GPU/internal/fibc/fibc.go), [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)) : trame little-endian de `24 + 8*L` octets (`magic = "FIBC"` ou `"LUCC"`, `u32 version = 1`, `u64 n`, `u64 bitlen` $\le 2^{61}$) suivie des `L` limbes `uint64` little-endian, avec `bitlen == 0 ⇔ n == 0` en `FIBC` v1 (strictement immuable) et `bitlen >= 1` en `LUCC` v1 ($L(N) \ge 1$, borne registre $\mathcal{R}_0$ à $N \le 92$), mode `pair` en flux séquentiel bi-trame `FIBC`+`LUCC`, écriture en streaming tamponné `O(1)` RAM, **`12` vecteurs dorés binaires** (`6 .fibc` + `6 .lucc`) et parité SHA-256 bit à bit entre `fibcalc` et `fibtitan`.
- **Zéro conversion en base 10 sur les résultats** : aucun chemin de calcul ne convertit $F(N)$ en chaîne décimale; la règle est verrouillée par les suites d'invariants des deux sous-projets.
- **Notation scientifique exacte en $O(1)$** ([`CPU/internal/fibc/scientific.go`](CPU/internal/fibc/scientific.go), [`CPU/internal/fibc/sci61.go`](CPU/internal/fibc/sci61.go), [`CPU/internal/fibc/sci_fallback.go`](CPU/internal/fibc/sci_fallback.go), [`GPU/internal/fibc/sci61.go`](GPU/internal/fibc/sci61.go), [`GPU/engines/common/sha256_sci61.hpp`](GPU/engines/common/sha256_sci61.hpp)) : précision configurable de `1` à `34` chiffres significatifs (défaut `7`), arrondi IEEE 754 *half-to-even* et zéro `float64` (arithmétique d'intervalles sur table précalculée $10^{-2^j}$ couvrant jusqu'à `bitlen <= 2^61`, avec rejet *fail-closed* en cas de chevauchement réel de point milieu sous limbes tronqués dans `sci61` et repli binaire exact dans `sci_fallback.go`).
- **Fast Doubling de Takahashi à 2 carrés + pas final à 1 produit** : chaque bit intérieur n'exécute que 2 carrés, et le dernier bit se réduit à un seul produit ([`CPU/internal/fib/fast.go`](CPU/internal/fib/fast.go), identité de Lucas $L(k) = 2F(k+1) - F(k)$ dans `GPU/`).
- **Triade NTT `3×64` bits et CRT Garner 192 bits** ([`CPU/internal/arith/ntt_primes.go`](CPU/internal/arith/ntt_primes.go), [`GPU/engines/common/primes_3p64.hpp`](GPU/engines/common/primes_3p64.hpp)) :
  - `P1 = 2^64 - 2^32 + 1` (`0xffffffff00000001`, Goldilocks),
  - `P2 = 2^64 - 2^40 + 1` (`0xffffff0000000001`),
  - `P3 = 2^64 - 241·2^32 + 1` (`0xffffff0f00000001`),
  - suivie d'une reconstruction CRT de Garner 192 bits en 2 passes parallèles (longueurs `5-smooth` dans `CPU/`, longueurs `15-smooth` jusqu'à $15 \cdot 2^{32}$ avec têtes Winograd-3/5 dans `GPU/`).
- **Attestation cryptographique unifiée (`TitanCert v1/v1.1/v1.2`)** ([`CPU/internal/fibc/boundary.go`](CPU/internal/fibc/boundary.go), [`CPU/internal/fibc/merkle.go`](CPU/internal/fibc/merkle.go), [`CPU/internal/cert/schema.go`](CPU/internal/cert/schema.go), [`CPU/internal/cert/oracle.go`](CPU/internal/cert/oracle.go), [`CPU/internal/cert/ed25519.go`](CPU/internal/cert/ed25519.go), [`CPU/internal/cert/compare.go`](CPU/internal/cert/compare.go), [`GPU/internal/fibc/merkle.go`](GPU/internal/fibc/merkle.go), [`GPU/internal/oracle/oracle.go`](GPU/internal/oracle/oracle.go), [`GPU/internal/oracle/ed25519.go`](GPU/internal/oracle/ed25519.go)) : protocole identique octet par octet entre `CPU/` et `GPU/` sans aucune dépendance tierce — `BoundarySHA256` (`FIBTITAN-BOUNDARY-V1` / `FIBTITAN-LUCAS-BOUNDARY-V1`), arbre de Merkle RFC 6962 en streaming (`FIBTITAN-MERKLE-LEAF-V1` / `FIBTITAN-MERKLE-NODE-V1`, blocs puissance de 2 de `1 MiB` à `64 MiB`, défaut `16 MiB`), `ExactBitlen` & `ExactBitlenLucas` 128 bits, Binet 832 bits, témoins `M1 = 2^63 - 25` / `M2 = 2^62 - 57` + identité de Cassini et identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ (`lucas_identity_ok`), `16..32` premiers de 63 bits CSPRNG, séparation cryptographique stricte des clés JSON `v1.2` (`FIBTITAN-CERT-V1.2`, plafonds `4 096 o` `lucas` / `6 144 o` `pair`), signature Ed25519 opt-in (`FIBTITAN-SIG-V1`, `v1.1`+`v1.2`), statuts honnêtes `VERIFIED_END_TO_END` vs `CERT_CONSISTENT_NOT_E2E_PROOF` et comparaison croisée (`cert.Compare` / `-compare-cert`).
- **Clean Architecture en DAG et invariants de dépôt** : graphe d'imports verrouillé par bijection exhaustive ([`CPU/internal/arch_test.go`](CPU/internal/arch_test.go) : `9` paquets Go (`7` prod + `2` test) / `7` arêtes ; [`GPU/internal/arch_test.go`](GPU/internal/arch_test.go) : `11` paquets Go / `13` arêtes / `4` feuilles pures ; [`Colab/internal/arch_test.go`](Colab/internal/arch_test.go) : `9` paquets Go / `10` arêtes / `5` feuilles ; [`Cockpit/internal/arch_test.go`](Cockpit/internal/arch_test.go) : `10` paquets Go / `22` arêtes / `2` feuilles), isolation mutuelle stricte `CPU` $\leftrightarrow$ `GPU` $\leftrightarrow$ `Colab` $\leftrightarrow$ `Cockpit` sans aucun import croisé, zéro lien Markdown brisé (`MarkdownLinksValid`) et gardes d'hygiène automatisées dans [`scripts/verify_invariants.go`](scripts/verify_invariants.go) (`--module all`, couvrant les `4` modules + `formal/` & `.agents/skills/` ; complétées par [`CPU/internal/invariants_test.go`](CPU/internal/invariants_test.go) autonome et déléguées par [`GPU/internal/invariants_test.go`](GPU/internal/invariants_test.go), [`Colab/internal/invariants_test.go`](Colab/internal/invariants_test.go) et [`Cockpit/internal/invariants_test.go`](Cockpit/internal/invariants_test.go)).

## Comparaison cryptographique vérifiée — `F(10 000 000 000)` (`10B`) (3 voies / 4 moteurs)

Validation croisée réelle à **3 voies / 4 moteurs** entre Google Colab (`Tesla T4 --high-mem`, `sm_75`, `50,99 Gio` RAM, `nvcc 13.0.88`, `g++ 13.3.0`, Ubuntu 24.04), GPU local (WSL2, NVIDIA `RTX 5080`, `sm_120`) et CPU local (WSL2, Intel `Core Ultra 9 275HX`), avec attestations `TitanCert v1.1`, racine Merkle RFC 6962 (`16 MiB`) et `32` premiers de défi 63 bits :

| Champ vérifié | Colab `T4 --high-mem` (`fibtitan-cuda`, `sm_75`) | Colab `T4 --high-mem` (`fibcalc -algo fast`) | GPU local (`RTX 5080`, `sm_120`) | CPU local (`Core Ultra 9 275HX`) | Parité |
| --- | --- | --- | --- | --- | --- |
| `n` | `10000000000` | `10000000000` | `10000000000` | `10000000000` | Exacte |
| `bitlen` / `limbs` (`result_bytes`) | `6942419136` / `108475299` (`867802416` o / `827,60 Mio`) | Identique | Identique | Identique | Exacte |
| `M1` (`2^63 - 25`) | `6913710879381407361` (`step_mod_ok=true`, `parent_cassini_ok=true`) | Identique | Identique | Identique | Exacte |
| `M2` (`2^62 - 57`) | `2906778216089848510` | Identique | Identique | Identique | Exacte |
| `fibc_sha256` | `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217` | Identique | Identique | Identique | Exacte (`64/64`) |
| `boundary_sha256` | `2f7d7597eae91a99b3a04ca1ea6a7dce018025ff6a384722815acf818397ed9d` | Identique | Identique | Identique | Exacte (`64/64`) |
| `merkle_chunk_bytes` | `16777216` (`16 MiB`) | `16777216` (`16 MiB`) | `16777216` (`16 MiB`) | `16777216` (`16 MiB`) | Exacte |
| `merkle_root_sha256` | `fa794b84144488d5fb07b5a3443aa8677c52f54eb70bc10ad5d8d61ef40dd52d` | Identique | Identique | Identique | Exacte (`64/64`) |
| `sci` (`P = 7`) | `1.413521e+2089876402` | Identique | Identique | Identique | Exacte |
| `sci` (`P = 15`) | `1.41352122961470e+2089876402` | Identique | Identique | Identique | Exacte |
| `sci` (`P = 34`) | `1.413521229614702456409615186418409e+2089876402` | Identique | Identique | Identique | Exacte |
| **Temps calcul + cert** | **`11,04 s`** (`11 037 ms`, `R2`, `0` spill, `peak_ram 1,86 Gio`) | **`40,61 s`** (`40 611 ms`, `peak_ram 12,29 Gio`) | **`2,03 s`** (`2 032 ms` moteur / `2 249 ms` wall, `R2`, `0` spill, `peak_ram 1,87 Gio`) | **`9,54 s`** (`9 538 ms` wall) | — |
| **Coût & résiduel** | `0,04 CU` (run E2E `fibcolab cross-verify` complet : `4 min 03 s`, `0` session résiduelle) | Inclus dans le même run (`0,04 CU`) | `0 CU` | `0 CU` | — |

Vérifications croisées sur les 3 voies (toutes code de sortie `0`, `proof_status=REMOTE_DUAL_ENGINE_AGREEMENT` sur le rapport Colab) :

- `fibcalc -verify colab_10b.cert.json -compare-cert local_gpu_10b.cert.json` → **`CERT_COMPARE: MATCH`** (`cuda vs cuda`, `ed25519_verified=true`)
- `fibcalc -verify colab_10b.cert.json -compare-cert local_cpu_10b.cert.json` → **`CERT_COMPARE: MATCH`** (`cuda vs fibcalc-fast-doubling`, `ed25519_verified=true`)
- `fibcalc -verify local_gpu_10b.cert.json -compare-cert local_cpu_10b.cert.json` → **`CERT_COMPARE: MATCH`** (`cuda vs fibcalc-fast-doubling`)
- `fibtitan verify colab_10b.cert.json --json` → **`CERT_CONSISTENT_NOT_E2E_PROOF`** (`verified=true`, `ed25519_verified=true`, `parent_cassini_ok=true`, `step_mod_ok=true`, `8 ms`)

### Parité locale mesurée — `F(10B)` & `L(10B)` en mode `pair` (`TitanCert v1.2`, `0 CU`)

Validation croisée locale `[MESURÉ]` (`0 CU`, `0 o` résiduel `D-08`) du mode simultané `pair` (`F(10B)` + `L(10B)`) sur la station de référence WSL2 (NVIDIA `RTX 5080`, `sm_120` vs Intel `Core Ultra 9 275HX`, `TitanCert v1.2`, Merkle `16 MiB`), validant le surcoût `RSK-PGM-11` avant tout tir OOC `pair` :

| Champ vérifié (`N = 10 000 000 000`, `pair`) | GPU CUDA local (`fibtitan-cuda`, `R2`) | CPU local (`fibcalc -pgo=auto -algo fast`) | Parité |
| --- | --- | --- | --- |
| `F(10B)` `bitlen` / `limbs` / `fibc_sha256` | `6 942 419 136` / `108 475 299` / `725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217` | Identique | Exacte (`64/64`) |
| `L(10B)` `lucas_bitlen` / `lucas_limbs` | `6 942 419 137` / `108 475 300` (`lucas_sci` `P=7` : `3.160730e+2089876402`) | Identique | Exacte |
| `lucc_sha256` | `2938c1eb7e42e1bb5c9caee150454aa13caf5becd49dcc2963be85f14ace20d` | Identique | Exacte (`64/64`) |
| `lucas_boundary_sha256` | `917c9c9b45969202036fa87d2d251a33d063f59612aac53a483881e6ee82a18a` | Identique | Exacte (`64/64`) |
| `lucas_merkle_root_sha256` (`16 MiB`) | `1fd6a87432b10c866223bab7e0364083629a046577dbb5d4a3b371e65d5785a5` | Identique | Exacte (`64/64`) |
| **Temps calcul + cert / RAM pic** | **`2,72 s`** (`2 717 ms`, `ram_peak 2,27 GiB`, `0` disque, `+34 %` vs `fib`) | **`11,41 s`** (`608,31 Mbit/s`, `+20 %` vs `fib`) | `0 CU` · `0 o` résiduel |

- `fibcalc -verify cpu_10b_pair.cert.json -compare-cert gpu_10b_pair.cert.json` → **`CERT_COMPARE: MATCH (fibcalc-fast-doubling vs cuda)`**
- `fibtitan verify cpu_10b_pair.cert.json --json` → **`CERT_CONSISTENT_NOT_E2E_PROOF`** (`verified=true`, `lucas_identity_ok=true`, `parent_cassini_ok=true`, `step_mod_ok=true`, `8 ms`)

## Structure du dépôt

```text
Fibonacci/                            # Dépôt GitHub agbruneau/Fibonacci (modules Go github.com/agbruneau/Fib/*)
├── .agents/
│   └── skills/                       # 3 skills locaux de vérification formelle (verify-formal-{arith,concurrency,states}/SKILL.md)
├── Docs/                             # Architecture de solution globale (SAD, principes/patrons, 5 piliers Well-Architected, contrats, DevSecOps, ADRs, vues C4/Kruchten)
├── .gitattributes                    # Normalisation LF (*.py, *.ipynb inclus) et règles binaires monorepo
├── .gitignore                        # Exclusions monorepo (go.work, secrets, builds, coverage, résultats tests, artefacts locaux)
├── LICENSE                           # Licence Apache-2.0 (racine)
├── NOTICE                            # Attributions Apache-2.0 + BSD-3-Clause + MIT (4 modules)
├── Makefile                          # Orchestration POSIX/WSL (check, check-cpu, check-gpu, check-colab, check-cockpit, test-interop, test-wasm-verifier, verify-formal, build, clean)
├── README.md                         # Guide du monorepo
├── formal/                           # Vérification formelle Phase 4 (tools.env, smt/ Z3 + gen_smt.go + ast_lock.json, tla/ TLC 3 modèles, scripts/{bootstrap,verify-formal,test-mutations})
├── scripts/
│   ├── campaign-win.ps1              # Wrapper hôte Windows PS 5.1 pour campagnes OOC (VHDX sparse + SMART smartctl, 0 CU)
│   ├── check.ps1                     # Porte qualité racine Windows (PS 5.1 / pwsh, sync tools.env 4 voies + verify_docs + verify_invariants)
│   ├── check.sh                      # Porte qualité racine Linux / WSL / macOS (sync tools.env 4 voies + verify_docs + verify_invariants)
│   ├── test-interop.ps1              # Suite d'interopérabilité croisée FIBC v1, LUCC v1, pair, sci & TitanCert v1.1/v1.2 (Windows)
│   ├── test-interop.sh               # Suite d'interopérabilité croisée FIBC v1, LUCC v1, pair, sci & TitanCert v1.1/v1.2 (POSIX/WSL)
│   ├── test-wasm-verifier.ps1        # Harnais Windows PS 5.1 build-wasm + tsc --checkJs + Playwright E2E hors-ligne (0 CU / 0 USD)
│   ├── test-wasm-verifier.sh         # Harnais POSIX/WSL build-wasm + tsc --checkJs + Playwright E2E hors-ligne (0 CU / 0 USD)
│   ├── wasm-verifier-e2e/            # Config tsc --checkJs & suite Playwright E2E hors-ligne du portail titancert-wasm
│   ├── verify_docs.go                # Garde mécanique doc<->code Go stdlib 0-dep (--self-test 7/7)
│   └── verify_invariants.go          # Garde d'invariants unifiée 4 modules + formal/ & .agents/skills/ Go stdlib 0-dep (--self-test)
├── CPU/                              # FibCalc v6.0.0 (module github.com/agbruneau/Fib/CPU, go 1.26.1, DAG 9/7, ADR-0019)
│   ├── cmd/
│   │   ├── fibcalc/                  # Point d'entrée CLI + profil PGO default.pgo
│   │   └── generate-golden/          # Générateur d'oracle indépendant (math/big itératif)
│   ├── internal/
│   │   ├── arch_test.go              # Bijection DAG 9 paquets / 7 arêtes
│   │   ├── invariants_test.go        # 11 invariants autonomes + témoins négatifs + liens Markdown
│   │   ├── arith/                    # Nat ([]uint64), Engine, 11 amd64 / 10 arm64 + 20 NTT/Garner ASM & PureGo, Karatsuba, Fermat FFT, NTT 3×64
│   │   ├── fibc/                     # Codecs FIBC v1 & LUCC v1, BoundarySHA256, Merkle RFC 6962, ReduceModPrimes, sci61, scientific/sci_fallback
│   │   ├── cert/                     # ExactBitlen/ExactBitlenLucas 128b, Binet 832b, TitanCert v1/v1.1/v1.2, Ed25519, Build/Verify/Compare
│   │   ├── fib/                      # Runner, Takahashi fast, matrix, StreamRange/Indices, arène ~2,66×, budget, GCController
│   │   └── cli/                      # 37 flags, 21 FIBCALC_*, preflight (0 unsafe), writeAtomicFile, affichage, Main/Run
│   ├── scripts/                      # check.ps1, check.sh, tools.env
│   ├── test/e2e/                     # Tests end-to-end et différentiels
│   ├── docs/                         # Architecture, algorithmes, ADR 0001–0019, audits
│   ├── Dockerfile                    # Image multi-étages multi-arch reproductible distroless (-pgo=auto, SOURCE_DATE_EPOCH, 0 apt-get)
│   └── Makefile                      # Cibles POSIX/WSL (build, build-pgo, build-all, test, fuzz-smoke, lint, bench)
├── GPU/                              # FibTitan (module github.com/agbruneau/Fib/GPU, go 1.26.1, DAG 11/13/4, 0 package.json)
│   ├── cmd/
│   │   ├── fibtitan/                 # Point d'entrée CLI Go (0 dépendance tierce)
│   │   └── titancert-wasm/           # Vérificateur cryptographique WASM 0-dep (verifier.go + main_wasm.go + main_stub.go)
│   ├── internal/
│   │   ├── cli/                      # Parseur manuel, 8 sous-commandes (calc, list, verify, plan, doctor, campaign, version, help)
│   │   ├── dag/                      # Planificateur Milestone DAG pour list
│   │   ├── fastpath/                 # Régimes in-process R0 (uint64) et R1 (Takahashi+Lucas)
│   │   ├── fibc/                     # Codec FIBC v1 & LUCC v1, sci61, arbre de Merkle RFC 6962
│   │   ├── oracle/                   # ExactBitlen/ExactBitlenLucas 128b, Binet 832b, TitanCert v1/v1.1/v1.2, Ed25519
│   │   ├── protocol/                 # IPC JSONL v4 Commit-Then-Challenge (liste blanche SEC-EXEC-01)
│   │   └── sysinfo/                  # Sonde paresseuse RAM/disque/GPU, planification & Toom
│   ├── engines/
│   │   ├── common/                   # 12 en-têtes C++20 (fast_mod63, dag_eval, jsonl_v4, NTT 15-smooth, Garner, Toom OOC, io_uring/O_DIRECT, sci61)
│   │   ├── cpu/                      # Worker natif fibtitan-cpu (C++20 x86-64-v3 / armv8.2-a) + 50 tests
│   │   └── cuda/                     # Worker natif fibtitan-cuda (CUDA C++20, 12 kernels 0 spill)
│   ├── web/verifier/                 # Portail statique hors-ligne ES2022 @ts-check (Black Dark Orange Brûlé, 0 CDN, 0 package.json)
│   ├── contracts/                    # Tests de contrat E2E (M0–M2) + 12 vecteurs dorés (6 .fibc + 6 .lucc)
│   ├── scripts/                      # check.ps1, check.sh, tools.env
│   ├── docs/                         # Architecture, algorithmes, ADR 0001–0002, audits
│   └── Makefile                      # Orchestration build/test Go, CPU, CUDA et build-wasm (-> GPU/build/verifier/)
├── Colab/                            # FibColab v1.0.0 (module github.com/agbruneau/Fib/Colab, go 1.26.1, 0 dep, tags Colab/v*)
│   ├── cmd/fibcolab/                 # Point d'entrée CLI Go (0 dépendance tierce, 0 unsafe)
│   ├── internal/
│   │   ├── budget/                   # Barèmes CU, garde FinOps USD/h (--max-usd <= 100, <= 12h/24h, --keep-session+--ttl), repli tiers & timeouts
│   │   ├── bundle/                   # Cross-build parallèle linux/{amd64,arm64} (fibcalc + fibtitan) & engines.tar.gz
│   │   ├── cli/                      # Parseur manuel sans flag + matrice stricte (auth-check, plan, probe, run, cross-verify, campaign, session, stop, version --json, help <cmd>)
│   │   ├── colabcli/                 # Clients colab CLI >= 0.8.1 & OpenSSH durci 0-dep sans shell + embedded/remote_agent.py + leases.json verrouillé (Flock/lockfile)
│   │   ├── orchestrator/             # Cycle SessionLease (< 30 s), purge work_dir+/dev/shm (64 KiB), Ed25519, cross-verify, --resume-run-id, campaign & E2E local 0 CU/0 USD
│   │   ├── remoteprobe/              # ExactBitlen 128b, planification hors-ligne R0..R3, sonde io_backend_mode & x86_64/aarch64 (refus fail-closed CUDA arm64)
│   │   └── report/                   # Schémas JSON canoniques fibcolab-v1 (uint64 en chaînes, CampaignReport, VersionReport), statuts SEC-COL-06 & écriture atomique
│   ├── docs/                         # Corpus v1.0.0 : ARCH.md, CONTRACTS.md, OPERATIONS.md, SECURITY.md, TESTING.md
│   ├── notebooks/                    # Notebook compagnon fibcolab_ondemand.ipynb
│   ├── scripts/                      # check.ps1, check.sh (0 CU/0 USD), remote_smoke_optin.sh, ssh_smoke_optin.sh, tools.env
│   ├── CHANGELOG.md                  # Journal des versions (v1.0.0)
│   ├── LICENSE                       # Licence Apache-2.0 du module
│   ├── README.md                     # Guide module FibColab v1.0.0
│   └── Makefile                      # Orchestration build/build-all/test/coverage-check/fuzz-smoke/lint/vulncheck/format/stats (0 CU)
└── Cockpit/                          # FibCockpit (module github.com/agbruneau/Fib/Cockpit, go 1.26.1, 0 dep)
    ├── cmd/cockpit/                  # Point d'entrée serveur HTTP/SSE loopback (127.0.0.1, --open, arrêt gracieux)
    ├── internal/
    │   ├── adapters/                 # Adaptateurs boîte noire CPU/GPU/Colab, exitnorm, Job Object Windows & embedded/wsl_supervisor.py
    │   ├── api/                      # ServeMux REST, middlewares (Host/CrossOriginProtection/X-Cockpit-Token/CSP) & hub fetch() SSE
    │   ├── artifacts/                # Confinement os.Root Windows (6 poignées : certs, exports, spill, checkpoints, leases, contracts RO) & tickets 30s
    │   ├── discovery/                # Sonde 0 CU des binaires CPU/GPU/Colab + WSL2 & 8 cibles de build liste blanche (-pgo=auto CPU)
    │   ├── domain/                   # Feuille pure : DTOs uint64->string, wslpath, indices 128 bits & validation budgétaire 0 CU
    │   ├── scheduler/                # File FIFO bornée, verrous gpuLocalSem/heavyLocalSem/colabSem/engineBuildMu & annulation coopérative
    │   ├── store/                    # Historique JSONL atomique (jobs compute) & export JSON/CSV
    │   └── webui/                    # Feuille assets : //go:embed -tags embed_web (dist/) & injection <meta name="cockpit-token">
    ├── web/                          # SPA React 19+ / TypeScript strict / Vite 8+ (Black Dark Orange Brûlé, 7 vues, MerkleProofTree, Vitest, Playwright 10/10)
    ├── scripts/                      # check.ps1 (complet Win11), check.sh (complet Linux / --go-only WSL2), tools.env (0 CU / 0 USD)
    ├── README.md                     # Guide module FibCockpit v1.3
    └── Makefile                      # build-web, build, build-win, build-dev, check, check-go, test, lint, vulncheck, clean
```

Accès rapide : [`Docs/`](Docs/) · [`Makefile`](Makefile) · [`formal/`](formal/) · [`scripts/`](scripts/) · [`scripts/check.ps1`](scripts/check.ps1) · [`scripts/check.sh`](scripts/check.sh) · [`CPU/`](CPU/) · [`GPU/`](GPU/) · [`Colab/`](Colab/) · [`Cockpit/`](Cockpit/).

## Orchestration racine et portes locales

### Portes qualité, vérification formelle et interopérabilité à la racine

```bash
# Linux / WSL / macOS (depuis la racine Fibonacci/)
make check                          # Porte complète : sync tools.env 4 voies + liens Markdown + verify_docs + verify_invariants + CPU/ + GPU/ + Colab/ (0 CU) + Cockpit/ (0 CU) + interop
make check-cpu                      # Porte CPU/ uniquement
make check-gpu                      # Porte GPU/ uniquement
make check-colab                    # Porte Colab/ uniquement (0 CU)
make check-cockpit                  # Porte Cockpit/ uniquement (0 CU; --go-only auto sous WSL2 sans Node >= 22 + pnpm natif)
make test-interop                   # Interopérabilité croisée FIBC v1, LUCC v1, sci (P=1,7,15,34), TitanCert v1.1/v1.2, Merkle RFC 6962 & CompareCerts
make test-wasm-verifier             # Build titancert-wasm + tsc --checkJs + Playwright E2E hors-ligne (0 CU / 0 USD, 0 requête externe)
make verify-formal                  # Porte de vérification formelle unifiée (gen_smt, Z3, rapid/fuzz, TLA+ TLC ; < 60 s, 0 CU / 0 USD)
make build                          # Compile CPU/build/fibcalc, GPU/build/fibtitan, Colab/build/fibcolab et Cockpit/build/cockpit
make clean                          # Purge les artefacts build/coverage à la racine, dans CPU/, GPU/, Colab/ et Cockpit/
bash scripts/check.sh --root-only   # Vérifie la sync tools.env (4 voies), les liens Markdown racine, verify_docs (7/7) et verify_invariants
go run scripts/verify_invariants.go --module all # Garde d'invariants unifiée (4 modules + formal/ & .agents/skills/, --self-test disponible)
```

```powershell
# Windows PowerShell 5.1 / 7+ (depuis la racine Fibonacci\)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1             # Porte complète (racine + CPU/ + GPU/ + Colab/ 0 CU + Cockpit/ 0 CU + interop)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1 -RootOnly   # Sync tools.env (4 voies) + liens Markdown racine + verify_docs (7/7) + verify_invariants
powershell -ExecutionPolicy Bypass -File scripts\test-interop.ps1      # Interopérabilité croisée FIBC v1, LUCC v1, sci, TitanCert v1.1/v1.2 & Merkle (binaires temporaires nettoyés)
powershell -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1 # Build titancert-wasm + tsc --checkJs + Playwright E2E hors-ligne (0 CU / 0 USD)
powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1      # Installe/vérifie Z3 et TLA+ TLC épinglés (formal/tools.env)
powershell -ExecutionPolicy Bypass -File formal\scripts\verify-formal.ps1  # Porte de vérification formelle unifiée (gen_smt, Z3, rapid/fuzz, TLA+ TLC ; < 60 s, 0 CU / 0 USD)
powershell -ExecutionPolicy Bypass -File formal\scripts\test-mutations.ps1 # Suite de mutations -overlay (14/14, 0 CU / 0 USD)
go run scripts\verify_invariants.go --module all                           # Garde d'invariants unifiée (4 modules + formal/ & .agents/skills/)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\campaign-win.ps1 -Profile A -DryRun  # Pré-vol campagne OOC Profil A (0 CU, 0 o écrit)
```

### Gouvernance locale déterministe et vérificateur WASM hors-ligne (`0 CU / 0 USD`)

> *Note historique* : les anciens workflows GitHub Actions `.github/workflows/ci.yml` et `.github/workflows/release.yml` ont été retirés dans `e4603dc`. La validation complète du monorepo repose sur les portes locales déterministes ([`scripts/check.ps1`](scripts/check.ps1), [`scripts/check.sh`](scripts/check.sh), [`Makefile`](Makefile), [`scripts/verify_docs.go`](scripts/verify_docs.go), [`scripts/verify_invariants.go`](scripts/verify_invariants.go), `make verify-formal` / [`formal/scripts/bootstrap.ps1`](formal/scripts/bootstrap.ps1) / [`formal/scripts/verify-formal.ps1`](formal/scripts/verify-formal.ps1) / [`formal/scripts/test-mutations.ps1`](formal/scripts/test-mutations.ps1), [`scripts/test-interop.ps1`](scripts/test-interop.ps1) / [`scripts/test-interop.sh`](scripts/test-interop.sh) et [`scripts/test-wasm-verifier.ps1`](scripts/test-wasm-verifier.ps1) / [`scripts/test-wasm-verifier.sh`](scripts/test-wasm-verifier.sh)) exécutées à **`0 CU / 0 USD`** :

```bash
# Construire et tester le vérificateur public TitanCert WASM 100 % hors-ligne (0 serveur tiers, 0 CDN, File.slice 16 MiB O(1) RAM)
make -C GPU build-wasm
python3 -m http.server 8080 --bind 127.0.0.1 --directory GPU/build/verifier
# Ouvrir http://127.0.0.1:8080/ dans un navigateur local
```

## `CPU/` — FibCalc v6.0.0 (`fibcalc`)

### Prérequis

- **Go `>= 1.26.1`** ([`CPU/go.mod`](CPU/go.mod)).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` (obligatoire par défaut dans [`CPU/scripts/check.ps1`](CPU/scripts/check.ps1) sauf `-AllowNoRace`, ainsi que dans [`CPU/scripts/check.sh`](CPU/scripts/check.sh)).
- **Optionnel** : GNU `make` sous Linux/WSL/macOS, Docker ([`CPU/Dockerfile`](CPU/Dockerfile)) ou Dev Container ([`CPU/.devcontainer/devcontainer.json`](CPU/.devcontainer/devcontainer.json)).
- Outils dev épinglés ([`CPU/scripts/tools.env`](CPU/scripts/tools.env)) : `golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, `gosec@v2.30.0`, `benchstat` (exécutés via `go run <pkg>@<version>`).

### Compilation et démarrage rapide

> **Défauts CLI importants** ([`CPU/internal/cli/config.go`](CPU/internal/cli/config.go)) : `-algo` vaut **`all`** par défaut (exécute `fast` et `matrix` en parallèle), `-n` vaut `100000000`, `-format` vaut `none`, `-precision` vaut `7` et `-timeout` vaut `5m`. Passez `-algo fast` pour n'exécuter que Fast Doubling.

**Linux / WSL :**

```bash
cd CPU
make build                                            # Compile build/fibcalc avec -pgo=auto (default.pgo) et -trimpath
./build/fibcalc -n 1000000 -algo fast -format sci     # Notation scientifique O(1)
./build/fibcalc -n 1000000 -algo all -d               # Comparaison concurrente fast/matrix + détails
./build/fibcalc -n 1000000 -algo fast -format bin -o f1m.fibc
```

**Windows PowerShell :**

```powershell
cd CPU
go build -pgo=auto -trimpath -o build\fibcalc.exe ./cmd/fibcalc
.\build\fibcalc.exe -n 1000000 -algo fast -format sci -precision 12
.\build\fibcalc.exe -n 1000000 -algo all -d
```

Options de compilation spécialisées : `go build -tags purego -o build/fibcalc ./cmd/fibcalc` (repli Go pur sans assembleur `amd64`/`arm64`) et `-pgo=off` (comparaison A/B sans PGO).

### Essentiel CLI et environnement

- **Sélection et calcul** : `-n <uint>` (décimal strict, aucun argument positionnel), `-algo <all|fast|matrix>` (`-algo fft` rejeté, `exit 4`), `-sequence <fib|lucas|pair>` (défaut `fib`; `matrix` à `0` produit supplémentaire en Lucas), `-list <N|A..B|n1,n2,...>`, `-range <A..B>`.
- **Sorties et interface** : `-format <none|bin|sci>`, `-precision <1..34>`, `-c`/`-calculate`, `-v`/`-verbose`, `-d`/`-details`, `-o`/`-output <path>`, `-q`/`-quiet`, `-machine`, `-progress-stderr`, `-version`/`-V`.
- **Attestation et vérification cryptographique (`TitanCert v1/v1.1/v1.2`)** : `-cert-out <path>`, `-merkle-chunk <0|1M..64M>` (défaut `16M` avec `-cert-out`), `-challenge-primes <16..32>` (défaut `16`), `-sign-key <path>`, `-verify <path>` (`.fibc`, `.lucc`, flux bi-trame `pair` ou `.cert.json`), `-merkle-root <64-hex>`, `-verify-pubkey <path>`, `-require-ed25519`, `-compare-cert <path>` (code de sortie `3` en cas de divergence; surcoût nul hors usage).
- **Mémoire, seuils et profilage** : `-memory-limit <N[K|M|G|T]>` (bascule automatiquement le NTT en mode Compact sous `48 GiB`), `-gc-control <auto|aggressive|disabled>`, `-timeout <dur>`, `-threshold` (`0` auto, `-1` désactivé), `-fft-threshold` (`0` auto, `-1` désactivé), `-strassen-threshold` (`0` auto, `< 0` rejeté), `-cpuprofile`, `-memprofile`, `-log-level`.
- **Configuration par environnement** : `21` variables `FIBCALC_*` documentées dans [`CPU/.env.example`](CPU/.env.example) ([`CPU/internal/cli/env.go`](CPU/internal/cli/env.go); priorité : CLI > `FIBCALC_*` > heuristiques adaptatives) et prise en charge de `NO_COLOR`.
- **Codes de sortie** : `0` succès, `1` erreur générique, `2` timeout, `3` échec de vérification / divergence entre algorithmes ou certificats, `4` erreur de configuration / budget mémoire / espace disque, `130` annulation (`SIGINT`/`SIGTERM`).

### Portes qualité et `Makefile` (`CPU/`)

```powershell
# Windows PowerShell (depuis CPU\)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1
```

```bash
# Linux / WSL / macOS (depuis CPU/)
bash scripts/check.sh                                 # build, vet, test -race -shuffle=on, arch+invariants, purego -race, cross-build, golangci-lint, gosec, couverture >= 90 %, govulncheck
make check                                            # Cible Makefile correspondante
make fuzz-smoke                                       # Fuzzing rapide sur les 10 cibles Fuzz*
make bench-versioned                                  # Benchmarks versionnés (comparaison via benchstat contre docs/audits/bench-baseline.txt)
```

Autres cibles clés de [`CPU/Makefile`](CPU/Makefile) : `build`, `build-pgo`, `build-all`, `build-pgo-all`, `pgo-profile`, `test`, `coverage-check`, `fuzz-smoke`, `benchmark`, `bench-baseline`, `lint`, `security`, `vulncheck`, `stats`.

## `GPU/` — FibTitan (`fibtitan`)

### Prérequis

- **Go `>= 1.26.1`** ([`GPU/go.mod`](GPU/go.mod), zéro dépendance tierce, aucun `go.sum`).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` dans les portes qualité (`FIBTITAN_ALLOW_NO_RACE=1` possible hors porte pour diagnostics).
- **Worker CPU natif (`fibtitan-cpu`, Linux/WSL2)** : `g++` C++20 (`-O3 -march=x86-64-v3` ou `-march=armv8.2-a`), `objdump`, `readelf`, `ldd`, `gcov` et `setarch` (pour `test-tsan`).
- **Worker GPU CUDA (`fibtitan-cuda`, Linux/WSL2)** : CUDA Toolkit (`nvcc`), `g++` C++20, GPU NVIDIA compatible `sm_80..sm_120`, `python3` (contrôle `check-ptxas-spill` à `0` spill registre) et `compute-sanitizer` pour la validation device.
- Outils Go épinglés dans [`GPU/scripts/tools.env`](GPU/scripts/tools.env) : `golangci-lint@v2.15.0` et `govulncheck@v1.7.0` (synchronisés à 4 voies avec `CPU/`, `Colab/` et `Cockpit/`).

### Compilation et démarrage rapide

**Linux / WSL2 :**

```bash
cd GPU
make build                                            # Orchestrateur Go -> build/fibtitan
make build-cpu                                        # Worker C++20 -> build/fibtitan-cpu
make build-cuda                                       # Worker CUDA C++20 -> build/fibtitan-cuda (si nvcc présent)

./build/fibtitan doctor                               # Diagnostic matériel, FS, profil disque A/B et GPU
./build/fibtitan plan 100B                            # Planification régime/Toom/disque sans calcul
./build/fibtitan calc 1M --json                       # Calcul exact (--engine auto, --format sci, -p 7)
./build/fibtitan calc 10000 -o f10k.fibc --cert-out f10k.cert.json
./build/fibtitan verify f10k.fibc                     # Retourne VERIFIED_END_TO_END
./build/fibtitan campaign --profile A --dry-run --json # Pré-vol campagne OOC Profil A (0 CU, 0 o écrit)
```

**Windows PowerShell (orchestrateur natif `R0`/`R1`) :**

```powershell
cd GPU
go build -trimpath -o build\fibtitan.exe ./cmd/fibtitan
.\build\fibtitan.exe doctor
.\build\fibtitan.exe calc 1M --engine inproc --json
.\build\fibtitan.exe list 10,93,94,1000
```

### Essentiel CLI et vérification

- **8 sous-commandes** ([`GPU/internal/cli/parse.go`](GPU/internal/cli/parse.go)) : `calc <N>`, `list <N1,N2,...>`, `verify <path>`, `plan <N>`, `doctor`, `campaign`, `version` (`-v`/`--version`), `help` (`-h`/`--help`).
- **Campagne OOC automatisée (`fibtitan campaign` & `scripts/campaign-win.ps1`)** : exécution séquentielle Profil A (`250B..2420B`) ou Profil B (`3210B..4390B`) avec pré-vol `--dry-run`, rapport canonique `fibtitan-campaign-v1`, télémétrie `SlabDiskTracker` (`total_read_bytes`, `total_write_bytes`, `sustained_io_gbs` dans JSONL v4 `DONE`), coupe-circuits *fail-closed* (`--max-tbw-gib` `2500`, débit `500B < 3,0 Go/s`, `reclaim_ratio >= 0,90`, `0 o` résiduel `D-08`) et wrapper hôte Windows PowerShell 5.1 `scripts/campaign-win.ps1` (`fsutil sparse queryflag`, métrologie VHDX `t + 5 s`, `smartctl -j -A` facultatif ; tir opt-in local Profil A à `0 CU`).
- **Jalons OOC locaux vérifiés (`[MESURÉ]`, `0 CU`, `0 o` résiduel `D-08`)** : sur station locale `RTX 5080` WSL2 (`io_uring_direct`), `F(100B)` (`22,43–23,91 s`, `0 o` disque), `F(500B)` (`25 min 33,7 s`, `80,82 Gio` pic) et **`F(1T)`** (`SHA 49ca254`, `57 min 18,3 s` mur `<= 60 min`, `41,96 Gio` RAM, `161,64 Gio` pic disque à `+56 o` du plan, restitution VHDX `100,19 % >= 90 %` closant `E-04`, `sci = 4.258423e+208987640249`, `fibc_sha256 = a616fd17...`, `merkle_root = e9411b25...`, `TitanCert v1.1` `2 065 o` vérifié en `8 ms`) sont mesurés (`ISS-01` partiellement validé ; `QAS-07` `--resume >= 1T` non exécuté) ; les paliers `F(1,5T)..F(2,42T)` (Profil A) et `F(3,21T)..F(4,39T)` (Profil B) demeurent `[PROJETÉ]` (voir [`GPU/docs/PERFORMANCE.md`](GPU/docs/PERFORMANCE.md)).
- **Indices** : décimal strict avec séparateurs `_` optionnels et suffixes `k`/`K`, `m`/`M`, `b`/`B`/`g`/`G` ($10^9$), `t`/`T` ($10^{12}$), jusqu'à `2_500_000_000_000_000_000`.
- **Défauts et drapeaux clés** : `--engine <auto|inproc|cpu|cuda>` (défaut `auto`; `inproc` pour `R0`/`R1` jusqu'à `50M`), `--sequence <fib|lucas|pair>` (défaut `fib`; `LUCC` v1 et `TitanCert v1.2` sur `R0..R3` + workers CPU/CUDA), `--format <sci|bin|none>` (défaut `sci`), `-p`/`--precision <1..34>` (défaut `7`), `--challenge-primes <16..32>` (défaut `16`), `--timeout <dur>` (défaut `120m` sur `calc`/`list`), `-o`/`--output <path>`, `--cert-out <path>`, `--merkle-chunk <0|1M..64M>`, `--merkle-root <64-hex>`, `--verify-merkle-chunk <idx>`, `--sign-key`/`--verify-pubkey`/`--require-ed25519`, `--spill-dir`, `--compact <auto|off|sb2|sb3>`, `--punch-hole`/`--no-punch-hole`, `--checkpoint-dir`, `--checkpoint-policy <auto|half|quarter|all|off>`, `--keep-checkpoints`, `--resume`, `--worker-dir`, `-t`/`--threads`, `--json`, `-q`/`--quiet`.
- **Sémantique honnête de `verify`** ([`GPU/internal/cli/verify.go`](GPU/internal/cli/verify.go)) : distingue explicitement `VERIFIED_END_TO_END` (validation complète d'une trame `.fibc`, `.lucc` ou d'un flux multi-trames / bi-trame `pair`) de `CERT_CONSISTENT_NOT_E2E_PROOF` (cohérence d'un certificat `.cert.json` `v1`/`v1.1`/`v1.2` seul).
- **Codes de sortie** : `0` succès, `2` erreur d'usage/arguments, `3` échec de vérification cryptographique/format/protocole, `4` erreur runtime/ressources/I/O, `5` timeout ou signal OS.

### Portes qualité et `Makefile` (`GPU/`)

```bash
# Linux / WSL2 (depuis GPU/)
bash scripts/check.sh                                 # Go (0 dép., vet linux+windows, -race, arch+invariants, 12 vecteurs, lint, >90 % global & >=95 % fibc/oracle) + C++ (50 tests ASan/UBSan + 9 TSan & >90 % gcov) + CUDA host/spill/device + govulncheck
make check                                            # Équivalent Makefile
make -C engines/cpu test-tsan                         # Validation TSan du worker CPU
make -C engines/cuda check-ptxas-spill test-host test-device test-sanitizer
```

```powershell
# Windows PowerShell 5.1 / 7+ (depuis GPU\)
powershell -ExecutionPolicy Bypass -File scripts\check.ps1
```

Autres cibles : [`GPU/Makefile`](GPU/Makefile) (`build`, `build-go`, `build-win`, `build-cpu`, `build-cuda`, `build-wasm`, `test`, `lint`, `vulncheck`, `clean`), [`GPU/engines/cpu/Makefile`](GPU/engines/cpu/Makefile) et [`GPU/engines/cuda/Makefile`](GPU/engines/cuda/Makefile).

## `Colab/` — FibColab v1.0.0 (`fibcolab`)

### Prérequis (`0 CU`)

- **Go `>= 1.26.1`** ([`Colab/go.mod`](Colab/go.mod), zéro dépendance tierce, aucun `go.sum`).
- **Compilateur C (`gcc` ou `clang`) avec `CGO_ENABLED=1`** : requis pour `-race` dans les portes qualité (`FIBCOLAB_ALLOW_NO_RACE=1` possible hors porte pour diagnostics).
- **`google-colab-cli` (`>= 0.8.1`)** dans WSL2/Linux (`~/.local/bin/colab`, résolu automatiquement sans shell via `FIBCOLAB_COLAB_BIN` ou `wsl.exe`) avec authentification ADC (4 scopes : `openid`, `cloud-platform`, `userinfo.email`, `colaboratory`) pour `--provider colab`, ou client OpenSSH (`ssh`) pour `--provider ssh` (VM GPU NVMe distante `x86_64`/`aarch64`, garde FinOps `USD/h`).
- Outils Go épinglés dans [`Colab/scripts/tools.env`](Colab/scripts/tools.env) : `golangci-lint@v2.15.0` et `govulncheck@v1.7.0` (synchronisés à 4 voies avec `CPU/`, `GPU/` et `Cockpit/`).

### Compilation et démarrage rapide

```bash
# Linux / WSL2 (depuis Colab/)
make build                                            # Compile build/fibcolab (0 CU)
./build/fibcolab version --json                       # Version compilée, commit VCS, Go et RateVersion (0 CU, schéma fibcolab-v1)
./build/fibcolab auth-check --json                    # Contrôle colab CLI >= 0.8.1, ADC 4 scopes, solde CU et sessions (0 CU)
./build/fibcolab plan 10B --gpu-profile L4 --mode cross-verify --json
./build/fibcolab campaign --provider ssh --profile B --dry-run --json  # Pré-vol campagne SSH Profil B (0 USD)

# Exécutions distantes opt-in (--yes-spend-cu obligatoire, plafond --max-cu 10.0 par défaut)
./build/fibcolab probe --gpu L4 --fallback-tier --yes-spend-cu --max-cu 1.0 --json
./build/fibcolab run 10B --gpu L4 --fallback-tier --yes-spend-cu --max-cu 10.0 --cert-out colab_10b.cert.json --json
./build/fibcolab cross-verify 10B --gpu L4 --fallback-tier --merkle-chunk 16M --challenge-primes 32 \
  --yes-spend-cu --max-cu 10.0 --cert-out colab_10b.cert.json --report-out colab_10b.report.json --json
./build/fibcolab stop --orphans                       # Libère toute session orpheline suivie dans leases.json (0 CU)
```

### Portes qualité (`0 CU`) et fumée distante opt-in (`Colab/`)

```powershell
# Windows PowerShell 5.1 / 7+ (depuis Colab\, 0 CU)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1
```

```bash
# Linux / WSL2 (depuis Colab/, 0 CU)
bash scripts/check.sh                                 # build, 0 dep/go.sum, vet linux+windows, py_compile + test Linux remote_agent.py, -race, arch+invariants, E2E local 0 CU/0 USD, lint, >90 % global & >=95 % budget/remoteprobe/report, govulncheck
make check                                            # Équivalent Makefile (0 CU)
make fuzz-smoke                                       # Fuzzing rapide sur les 7 cibles Fuzz* 0-dep (0 CU)

# Fumée distante réelle opt-in (L4 -> repli T4, cross-verify 1M --remote-fibc-verify, plafond 0.35 CU, vérifie 0 session résiduelle)
FIBCOLAB_LIVE_CU=1 bash scripts/remote_smoke_optin.sh

# Fumée SSH générique opt-in (VM GPU NVMe externe, --provider ssh, plafond 0.50 USD, exit 2 sans FIBCOLAB_LIVE_SSH=1)
FIBCOLAB_LIVE_SSH=1 bash scripts/ssh_smoke_optin.sh
```

Autres cibles de [`Colab/Makefile`](Colab/Makefile) : `build`, `build-win`, `build-linux-arm64`, `build-all`, `check`, `test`, `coverage-check`, `fuzz-smoke`, `lint`, `vuln`, `vulncheck`, `format`, `stats`, `clean`, `help`.

## `Cockpit/` — FibCockpit v1.3 (`cockpit`)

### Prérequis (`0 CU / 0 USD`)

- **Go `>= 1.26.1`** ([`Cockpit/go.mod`](Cockpit/go.mod), zéro dépendance tierce, aucun `go.sum`) et compilateur C (`gcc`/`clang`, `CGO_ENABLED=1`) pour `-race`.
- **Node `>= 22`** et **`pnpm`** : requis **uniquement** pour compiler, linter et tester la SPA dans `Cockpit/web/` (aucun runtime Node requis pour exécuter `cockpit.exe` empaqueté avec `-tags embed_web`).
- **Playwright Chromium** (ou Microsoft Edge / Google Chrome sous Windows 11) pour la suite E2E locale (`10/10` tests incluant `lucas_93.lucc` et `pair` `N=93` `CPU × GPU`, `0 CU / 0 USD`, `0` requête externe).
- **WSL2 Ubuntu** (optionnel) : requis uniquement pour piloter `fibtitan-cpu`, `fibtitan-cuda` et `Colab/` depuis Windows 11.
- Outils Go épinglés dans [`Cockpit/scripts/tools.env`](Cockpit/scripts/tools.env) : `golangci-lint@v2.15.0` et `govulncheck@v1.7.0` (synchronisés à 4 voies avec `CPU/`, `GPU/` et `Colab/`).

### Interface, architecture et sécurité locale

- **Thème Black Dark Orange Brûlé & `7` vues** : direction visuelle de salle de contrôle vérifiée WCAG AA/AAA (`dark` par défaut `#09090b` / `#ea580c` / `#fb923c` + `high-contrast` `#000000` / `#ff9f43` + `@media (forced-colors: active)`, `7` couches CSS `@layer`, `0` prop JSX `style={...}`, `theme-init.js` zéro-FOUC) couvrant `#dashboard`, `#studio`, `#cpu`, `#gpu` (avec inventaire/reprise/purge `D-08` des checkpoints OOC), `#colab` (bascule `Colab (CU)` vs `SSH VM (USD/h)`), `#verify` (`.fibc`/`.lucc`, `TitanCert v1.1/v1.2`, badge `Pell Identity OK/FAIL` et inspecteur SVG pur **`MerkleProofTree`** RFC 6962) et `#history` (sélecteur `--sequence fib|lucas|pair` sur toutes les vues de calcul).
- **Architecture `10/22/2`, `22` routes `/api/v1/*` (`21` REST + `1` SSE), `6 + 1` poignées `*os.Root` & empaquetage `//go:embed`** : `10` paquets Go, `22` arêtes dirigées et `2` feuilles zéro-import (`internal/webui`, `internal/domain`), `0` dépendance tierce Go, `22` points de terminaison `/api/v1/*` (`21` REST incluant `GET`/`DELETE /api/v1/checkpoints` + `1` SSE `GET /api/v1/events`), `8` cibles de build local (`-pgo=auto` pour `CPU/`), arrêt parallèle `CTRL_CLOSE_EVENT` `< 3 s` (`SSEHub.Close()` + flush synchrone `jobs.jsonl < 500 ms`), binaire autonome `cockpit.exe` (`-tags embed_web`) et mode dev (`!embed_web`) compilable sur un clone frais.
- **Temps réel `fetch()` SSE universel & confinement strict** : liaison loopback exclusive (`127.0.0.1` / `localhost` / `::1`), `X-Cockpit-Token` comparé en temps constant sur `/api/v1/*` y compris `GET /api/v1/events` (`fetch()` `ReadableStream`, throttling `>= 200 ms`, `0` `EventSource`, `0` cookie, `0` secret en URL), `net/http.CrossOriginProtection`, CSP stricte (`'self'`, `0` CDN), `6` poignées `*os.Root` Windows (`certs`, `exports`, `spill`, `checkpoints`, `leases`, `GPU/contracts` RO) + spill/checkpoints WSL2 `ext4` `/var/tmp/fibcockpit/` et double barrière `0 CU / 0 USD` (`confirm_spend_cu` / `confirm_spend` + `<dialog>` `ColabConfirmModal` unifiée).

### Compilation, démarrage rapide et portes qualité (`0 CU`)

```powershell
# Windows 11 PowerShell 5.1 / 7+ (depuis Cockpit\)
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go build -tags embed_web -trimpath -o build\cockpit.exe ./cmd/cockpit
.\build\cockpit.exe --open                                              # Ouvre http://127.0.0.1:8787 (0 CU)

powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1         # Porte complète Go + web + embed_web + Playwright E2E (0 CU)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1 -GoOnly # Variante backend Go seule (0 CU)
```

```bash
# Linux / WSL2 (depuis Cockpit/, 0 CU)
bash scripts/check.sh --go-only                       # WSL2 sans Node Linux natif (Go -race, py_compile, arch+invariants, lint, couverture, govulncheck)
bash scripts/check.sh                                 # Linux natif (Node >= 22 + pnpm) : Go + web + embed_web + Playwright E2E
make check                                            # Équivalent Makefile complet (0 CU)
```

Autres cibles de [`Cockpit/Makefile`](Cockpit/Makefile) : `build-web`, `build`, `build-win`, `build-dev`, `check`, `check-go`, `test`, `lint`, `vuln`, `vulncheck`, `clean`, `help`.

## Index de la documentation

- **Dossier d'Architecture de Solution (DAS 2027, 19 fichiers)** : [`Docs/das/INDEX.md`](Docs/das/INDEX.md) — synthèse complète, dont le chapitre 13 (vulgarisation et architecture comparée `CPU/` & `GPU/`) : [`Docs/das/13-moteurs-calcul-fibonacci.md`](Docs/das/13-moteurs-calcul-fibonacci.md).

### `Docs/` (Architecture de solution globale)

- **Portail et SAD exécutif** : [`Docs/README.md`](Docs/README.md) · [`Docs/SAD.md`](Docs/SAD.md) *(vérifiés mécaniquement par [`scripts/verify_docs.go`](scripts/verify_docs.go) et [`scripts/verify_invariants.go`](scripts/verify_invariants.go))*
- **Principes, piliers et contrats** : [`PRINCIPLES_AND_PATTERNS.md`](Docs/PRINCIPLES_AND_PATTERNS.md) · [`QUALITY_PILLARS.md`](Docs/QUALITY_PILLARS.md) · [`DATA_AND_CONTRACTS.md`](Docs/DATA_AND_CONTRACTS.md) · [`DEVOPS_AND_VERIFICATION.md`](Docs/DEVOPS_AND_VERIFICATION.md) · [`REFERENCES.md`](Docs/REFERENCES.md)
- **Décisions et vues globales** : [`Docs/adr/README.md`](Docs/adr/README.md) (`ADR-001`–`ADR-010` + fédération) · [`Docs/architecture/README.md`](Docs/architecture/README.md) (C4, flux, cloud hybride & sécurité)

### `CPU/` (FibCalc v6.0.0)

- **Guides généraux** : [`CPU/README.md`](CPU/README.md) · [`CPU/CONTRIBUTING.md`](CPU/CONTRIBUTING.md) · [`CPU/CHANGELOG.md`](CPU/CHANGELOG.md)
- **Référence technique** : [`ARCH.md`](CPU/docs/ARCH.md) · [`BUILD.md`](CPU/docs/BUILD.md) · [`PERFORMANCE.md`](CPU/docs/PERFORMANCE.md) · [`PORTABILITY.md`](CPU/docs/PORTABILITY.md) · [`REFERENCES.md`](CPU/docs/REFERENCES.md) · [`TESTING.md`](CPU/docs/TESTING.md)
- **Algorithmes et architecture** : [`COMPARISON.md`](CPU/docs/algorithms/COMPARISON.md) · [`FAST_DOUBLING.md`](CPU/docs/algorithms/FAST_DOUBLING.md) · [`MATRIX.md`](CPU/docs/algorithms/MATRIX.md) · [`FFT.md`](CPU/docs/algorithms/FFT.md) · [`BIGFFT.md`](CPU/docs/algorithms/BIGFFT.md) · [`architecture/README.md`](CPU/docs/architecture/README.md) · [`dependency-graph.md`](CPU/docs/architecture/dependency-graph.md)
- **Décisions et audits** : [`CPU/docs/adr/`](CPU/docs/adr/) (`0001`–`0019`) · [`CPU/docs/audits/INDEX.md`](CPU/docs/audits/INDEX.md)

### `GPU/` (FibTitan)

- **Guide général** : [`GPU/README.md`](GPU/README.md)
- **Référence technique** : [`ARCH.md`](GPU/docs/ARCH.md) · [`BUILD.md`](GPU/docs/BUILD.md) · [`PERFORMANCE.md`](GPU/docs/PERFORMANCE.md) · [`PORTABILITY.md`](GPU/docs/PORTABILITY.md) · [`REFERENCES.md`](GPU/docs/REFERENCES.md) · [`TESTING.md`](GPU/docs/TESTING.md)
- **Algorithmes et architecture** : [`COMPARISON.md`](GPU/docs/algorithms/COMPARISON.md) · [`TAKAHASHI_LUCAS.md`](GPU/docs/algorithms/TAKAHASHI_LUCAS.md) · [`NTT_15SMOOTH_GARNER.md`](GPU/docs/algorithms/NTT_15SMOOTH_GARNER.md) · [`OUT_OF_CORE_TOOM.md`](GPU/docs/algorithms/OUT_OF_CORE_TOOM.md) · [`TITANCERT_ORACLE.md`](GPU/docs/algorithms/TITANCERT_ORACLE.md) · [`architecture/README.md`](GPU/docs/architecture/README.md) · [`dependency-graph.md`](GPU/docs/architecture/dependency-graph.md)
- **Décisions et audits** : [`GPU/docs/adr/`](GPU/docs/adr/) (`0001`–`0002`) · [`GPU/docs/audits/INDEX.md`](GPU/docs/audits/INDEX.md)

### `Colab/` (FibColab v1.0.0)

- **Guide général, journal et notebook** : [`Colab/README.md`](Colab/README.md) · [`Colab/CHANGELOG.md`](Colab/CHANGELOG.md) · [`fibcolab_ondemand.ipynb`](Colab/notebooks/fibcolab_ondemand.ipynb)
- **Référence technique (`Colab/docs/`)** : [`ARCH.md`](Colab/docs/ARCH.md) · [`CONTRACTS.md`](Colab/docs/CONTRACTS.md) · [`OPERATIONS.md`](Colab/docs/OPERATIONS.md) · [`SECURITY.md`](Colab/docs/SECURITY.md) · [`TESTING.md`](Colab/docs/TESTING.md)

### `Cockpit/` (FibCockpit)

- **Guide principal** : [`Cockpit/README.md`](Cockpit/README.md)

## État d'unification du monorepo

L'unification du monorepo `agbruneau/Fibonacci` (modules Go `github.com/agbruneau/Fib/*`) est complétée sur ses 4 modules :

- **Modules Go unifiés et alignés** : `github.com/agbruneau/Fib/CPU`, `github.com/agbruneau/Fib/GPU`, `github.com/agbruneau/Fib/Colab` et `github.com/agbruneau/Fib/Cockpit` déclarent tous `go 1.26.1` avec isolation mutuelle bidirectionnelle vérifiée par AST (`NoNeighborInternalImports` / `NoNeighborModuleImports`) et outils épinglés synchronisés à 4 voies (`tools.env`).
- **Portes qualité et orchestration racine actives** : [`Makefile`](Makefile), [`scripts/check.ps1`](scripts/check.ps1), [`scripts/check.sh`](scripts/check.sh), [`scripts/verify_docs.go`](scripts/verify_docs.go), [`scripts/verify_invariants.go`](scripts/verify_invariants.go), `make verify-formal` ([`formal/scripts/bootstrap.ps1`](formal/scripts/bootstrap.ps1), [`formal/scripts/verify-formal.ps1`](formal/scripts/verify-formal.ps1) / [`formal/scripts/verify-formal.sh`](formal/scripts/verify-formal.sh), [`formal/scripts/test-mutations.ps1`](formal/scripts/test-mutations.ps1)), [`scripts/test-interop.ps1`](scripts/test-interop.ps1) / [`scripts/test-interop.sh`](scripts/test-interop.sh) et [`scripts/test-wasm-verifier.ps1`](scripts/test-wasm-verifier.ps1) / [`scripts/test-wasm-verifier.sh`](scripts/test-wasm-verifier.sh) fournissent les portes locales déterministes (`0 CU / 0 USD`) couvrant les 4 modules, la vérification formelle, l'interopérabilité croisée et le vérificateur WASM hors-ligne *(les anciens workflows `.github/workflows/ci.yml` et `.github/workflows/release.yml` ont été retirés dans `e4603dc`)*.
- **Documentation et liens vérifiés** : zéro lien Markdown relatif brisé à la racine (`scripts/check.{ps1,sh}`), dans `Docs/` (`scripts/verify_docs.go` & `scripts/verify_invariants.go`), dans `CPU/`, dans `GPU/`, dans `Colab/` et dans `Cockpit/` (`MarkdownLinksValid`).

## Licence et attributions tierces

- Le monorepo et ses quatre sous-projets sont distribués sous licence **Apache 2.0** : [`LICENSE`](LICENSE), [`CPU/LICENSE`](CPU/LICENSE), [`GPU/LICENSE`](GPU/LICENSE) et [`Colab/LICENSE`](Colab/LICENSE) (`Cockpit/` hérite de [`LICENSE`](LICENSE)).
- **Attributions tierces** — consolidées dans [`NOTICE`](NOTICE) et détaillées dans [`CPU/NOTICE`](CPU/NOTICE) :
  - Code dérivé de `github.com/remyoudompheng/bigfft` (révision `24d4a6f8daec`, **BSD-3-Clause**, licence complète conservée dans [`CPU/internal/arith/LICENSE`](CPU/internal/arith/LICENSE)) dans `CPU/internal/arith/`.
  - [`CPU/internal/arith/arith_amd64.s`](CPU/internal/arith/arith_amd64.s), [`CPU/internal/arith/arith_arm64.s`](CPU/internal/arith/arith_arm64.s), [`CPU/internal/arith/kernels_purego.go`](CPU/internal/arith/kernels_purego.go) et [`CPU/internal/arith/arith_ref.go`](CPU/internal/arith/arith_ref.go) suivent la sémantique de `math/big` de la bibliothèque standard Go (**BSD-3-Clause**).
  - La SPA embarquée dans `Cockpit/web/` (`-tags embed_web`) inclut uniquement `react` et `react-dom` (**MIT**, aucun runtime Node à l'exécution).
- **`GPU/`**, **`Colab/`** et **`Cockpit/`** n'incluent aucune dépendance tierce Go (`0` `go.sum`); `GPU/` n'inclut aucune bibliothèque C/C++ externe.
