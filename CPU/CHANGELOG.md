# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [6.0.0] - 2026-12-30

### Réécriture intégrale native `[]uint64` sans état global métier ([ADR-0019](docs/adr/0019-native-uint64-stateless-rewrite.md))

Refonte complète de `FibCalc` autour d'une représentation unifiée `[]uint64` (limbs 64 bits LE constants même sur 32 bits), en **7 packages de production + 2 packages de test** et **7 arêtes d'import internes exactes** ([`internal/arch_test.go`](internal/arch_test.go)), sans état global métier ni dépendance tierce UI/système.

#### Ajouté

- **Noyau arithmétique unifié `internal/arith`** : type `Nat = []uint64`, `*arith.Engine` propriétaire des ressources (budget lock-free `workersInUse`, `scratchPools` à recherche binaire `int`, cache LRU de plans NTT `64 MiB` / `18` entrées, `FermatPlan` et `LocalFFTCache` sur pile `[14]`), Palier 1 Schoolbook + `basicSqr` + Karatsuba symétrique, Palier 2 Fermat FFT récursive (6 fichiers dérivés BSD-3-Clause), Palier 3 NTT 4-step `5-smooth` + Garner direct `[]uint64`, **31 noyaux assembleur `amd64`** (dont `addMulVVWBMI2` et 20 noyaux NTT/Garner BMI2/ADX) et **30 noyaux `arm64`** (`10 + 20`, `0 unsafe`, `0 zmm`).
- **Feuille codec `internal/fibc`** : codecs canoniques `"FIBC"` v1 et `"LUCC"` v1 directement sur `[]uint64`, `StreamWriter` `256 KiB`, Boundary, Merkle RFC 6962 en une passe via `os.OpenRoot`, `ReduceModPrimes` (Montgomery 2-way + `bits.Div64`) et notation scientifique (1)$ (`sci61` + Stage 1 zéro-alloc + Stage 2 privé `sci_fallback.go`).
- **Oracle et attestation `internal/cert`** : oracle modulaire pur, Binet 832 bits (`getBinetConstants` `sync.OnceValue`), `TitanCert v1/v1.1/v1.2`, Ed25519 `FIBTITAN-SIG-V1`, `Build` fail-closed sans écriture disque sur échec de témoin, `Verify` / `VerifyFile` (1 passe Merkle) / `Compare`.
- **Moteur de calcul `internal/fib`** : `*fib.Runner` avec Takahashi `fast` (préfixe `uint64` `<= 93`/`92`, `takahashiCombinePairFinal` en place), `matrix` (`signedNat`, `FibSym`, Strassen-Winograd, `LocalFFTCache`), `StreamRange` / `StreamIndices`, arène `~2,66x`, budget mémoire en 2 régimes et `GCController` (`runtime/metrics`).
- **Interface `internal/cli` & porte `internal/invariants_test.go`** : 37 flags, 21 `FIBCALC_*`, preflight OS sans `gopsutil` ni `unsafe`, `writeAtomicFile` unique en 1 passe crypto, 11 invariants autonomes + 11 témoins négatifs et contrôle `ZeroAVX512ZMM` via `go tool objdump -gnu` (`>= 20` symboles module).

#### Supprimé (rupture)

- **Modules et fonctionnalités retirés** : suppression de la TUI (`-tui`, `-tui-theme`, `charmbracelet/*`), de la calibration sur disque (`-calibrate`, `-auto-calibrate`, `-calibration-profile`, `-profile-max-age`), de la complétion shell (`-completion`), de `-algo fft`, du backend `-tags gmp` (`github.com/ncw/gmp`) et de `github.com/shirou/gopsutil`. Les drapeaux retirés et `-algo fft` échouent explicitement avec le code de sortie `4`.
- **Élimination des états globaux et de la dette sécurité** : `0 func init()` métier, `0 unsafe`, `0 //go:linkname`, `0 //nolint`, `0 #nosec`, `0 runtime.ReadMemStats` et `0` singleton/pool global (hors allowlist nominative à 2 sites : `gcGlobalMu` et `getBinetConstants`).

#### Vérification (J7, 2026-12-30)

- **Parité différentielle & oracles ADR-0017** : `117/117` cas (`13 x 3 x 3`) et croisement bidirectionnel `TitanCert` verts ; `1B` (`0,695 s` pré-PGO, `c084099bdc04...`, `gc=0`), `10B` (`7,374 s` pré-PGO, `725499faec5b...`, `gc=0`), `50B` Direct (`50,71 s`, `20,229 GiB`), `100B` Direct (`104,38 s`, `40,511 GiB`, `a958718e6c54...`) et `100B` Compact `-memory-limit 44G` (`130,52 s`, `28,335 GiB <= 32 GiB`).
- **Protocole ABBA froid-vs-froid (enchstat -ignore pkg, `n=8`)** : `BenchmarkFibonacci` geomean `-6,37 %` `sec/op` / `-12,92 %` `allocs/op` ; `BenchmarkNTT` geomean `-22,97 %` `sec/op` / `-94,57 %` `allocs/op` (`78,00 / 32,00 / 40,50 < 100` sur `32K_words`) ; `default.pgo` frais (`253 372` octets) à `-2,59 %` geomean vs `-pgo=off`.
- **Portes qualité & matrice** : `check.ps1`, `check.sh` (`0 zmm` sur `1 076` symboles, couverture `91,1 % >= 90,0 %`, `golangci-lint v2.15.0`, `gosec -tags purego`, `govulncheck v1.7.0`), `make fuzz-smoke` (10 fuzzers x 30s) et 6 cibles de compilation verts.
## [Unreleased]

### Protocole cryptographique `TitanCert v1/v1.1` compatible `GPU/` et comparaison `F(10B)` (2026-12-23)

Portage complet du protocole cryptographique de `GPU/` (`FibTitan`) dans `CPU/` avec **zéro nouvelle dépendance tierce**, **`0` `unsafe`**, **`0` `//nolint` en production** et **zéro surcoût** lorsque les drapeaux crypto sont inactifs. Porte le graphe vérifié par `internal/arch_test.go` à **24 paquets (`22` prod) et 49 arêtes exactes**.

#### Ajouté

- **Extension `internal/fibc/` (feuille pure, couverture `95,6 %`)** : `BoundarySHA256` (`FIBTITAN-BOUNDARY-V1`), arbre de Merkle RFC 6962 en streaming (`FIBTITAN-MERKLE-LEAF-V1`/`NODE-V1`, preuve d'inclusion et `ComputeFileMerkleRoot`), `InspectSingleFrame`/`InspectFrameStream` en RAM $O(1)$ avec Horner Montgomery 64 bits (`0 DIVQ`), `ReduceWordsModPrimes` parallèle directement sur `val.Bits()` sans copie, `StreamFrameAndHash` en une seule passe et `FormatScientific61`.
- **Nouveau paquet feuille `internal/oracle/` (couverture `95,6 %`)** : `ExactBitlen` 128 bits (`0 float64`), `IsPrime64` Sinclair-7, 42 `ForbiddenPrimes`, `DrawChallengePrimes` CSPRNG (16..32 premiers 63 bits), `FastDoublingModUint64` Montgomery 64 bits, `FastDoublingMod2Pow64W`, encadrement Binet 832 bits, témoins `M1 = 2^63-25` / `M2 = 2^62-57` + Cassini mod `M1`, `TitanCertificate` v1/v1.1 (`<= 4096` o), signatures Ed25519 `FIBTITAN-SIG-V1` (garde `0600` hors Windows) et `CompareCerts`.
- **Intégration CLI & complétion (`internal/{config,cli,app}`, `test/e2e`)** : drapeaux optionnels `-cert-out`, `-merkle-chunk`, `-challenge-primes`, `-sign-key`, `-verify` (`VERIFIED_END_TO_END` / `CERT_CONSISTENT_NOT_E2E_PROOF`), `-merkle-root`, `-verify-pubkey`, `-require-ed25519` et `-compare-cert` (code de sortie `3` en cas de divergence), enregistrés dans les 4 générateurs de complétion shell.

#### Vérification (`F(10 000 000 000)` `CPU` vs `GPU` RTX 5080)

- **Comparaison croisée réelle sur `F(10B)` (WSL2 `go1.27.5`, Core Ultra 9 275HX + RTX 5080)** :
  - `CPU/fibcalc` (`-algo fast -format sci -precision 34 -merkle-chunk 16M -cert-out`) : **`9,019 s`** wall (`7,813 s` calc + certification complète sur 868 Mio).
  - `GPU/fibtitan` (`calc 10B --engine cuda --format sci -p 34 --merkle-chunk 16M --cert-out`) : **`2,045 s`** wall (`1,845 s` calc+cert).
  - **Parité cryptographique 100 % exacte** : `n = 10000000000`, `bitlen = 6942419136`, `limbs = 108475299`, `fibc_sha256 = 725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217`, `boundary_sha256 = 2f7d7597eae91a99b3a04ca1ea6a7dce018025ff6a384722815acf818397ed9d`, `merkle_root_sha256 (16 MiB) = fa794b84144488d5fb07b5a3443aa8677c52f54eb70bc10ad5d8d61ef40dd52d`, `M1 = 6913710879381407361`, `M2 = 2906778216089848510`, `sci (P=7/15/34)` identique (`1.413521229614702456409615186418409e+2089876402`), `fibtitan verify cpu_10b.fibc` & `fibcalc -verify cpu_10b.fibc` = `VERIFIED_END_TO_END`, `fibtitan verify cpu_10b.cert.json` & `fibcalc -verify gpu_10b.cert.json` = `CERT_CONSISTENT_NOT_E2E_PROOF`, `fibcalc -verify cpu_10b.cert.json -compare-cert gpu_10b.cert.json` = `CERT_COMPARE: MATCH`.
- **Portes qualité** : `159` fichiers `*_test.go` (`999` tests), couverture **`93,9 %`** Windows / **`93,8 %`** WSL2, `0` lint, `0` vulnérabilité, `-tags gmp -race` et `-tags purego -race` verts.

### Alignement monorepo `Fib/CPU`, noyaux x86-64 sans `SHLDQ`/`SHRDQ` et réduction des allocations (2026-12-23)

Alignement complet du module Go sur le monorepo `agbruneau/Fib` (`github.com/agbruneau/Fib/CPU`), correction de trois bogues de justesse et de mesure, réduction majeure des allocations `bigfft`/`fibc`, fusion des papillons Fermat en assembleur x86-64 de base (`0 unsafe`, `0 go:linkname`, `0 //nolint` en production) et comblement des écarts de couverture (`>= 90 %` sur chaque paquet de production).

#### Corrigé

- **Alignement module et hygiène dépôt** : renommage complet de l'ancien chemin de module `FibCPU` → `github.com/agbruneau/Fib/CPU` (0 occurrence résiduelle), suppression des binaires locaux périmés `fibcalc`/`fibcalc.exe`, mise à jour des gardes `invariants_test.go` (`isIgnoredOutput`, `neighborModulePrefixes` bloquant `Fib/GPU` et `Fibonacci/FibTitan`, nouveau contrôle `MarkdownLinksValid`) et `.dockerignore` ; réparation des 19 liens Markdown relatifs cassés et des divergences documentaires (`README.md`, `CONTRIBUTING.md`, `NOTICE`, `Audit.md`, `docs/`).
- **Test NTT d'intégration (`internal/fibonacci/ntt_integration_test.go`)** : `TestFastDoublingFullNTTCycle` exerce désormais réellement `executeTakahashiStepNTT` (`80,0 %`), `nttSquareInto` (`66,7 %`) et `executeTakahashiFinalStepNTT` (`87,0 %`) ainsi que l'annulation en vol strictement pendant la phase NTT.
- **Débordement `uint64` sur `ListSpec.Count()` (`internal/orchestration/list.go`)** : saturation propre de `[0, math.MaxUint64]` à `math.MaxUint64` (aligné sur `internal/config/list.go`) avec tests limites dédiés.
- **Biais `TransformCache` en calibration (`internal/calibration/microbench.go`)** : ajout de `bigfft.MulUncached` / `fftmulUncached` pour mesurer la FFT sans cache contre `math/big.Mul` + test de non-régression.
- **Robustesse `"FIBC"` v1 (`internal/fibc/format.go`)** : gardes `w == nil` / `r == nil` sur tous les lecteurs/écrivains, suppression des gardes morts `topBits < 0` et vérification des 6 condensats SHA-256 canoniques (`n=0,1,2,10,93,94`).
- **Zéro `//nolint` en production et zéro code mort** : retrait de `cli.FormatDuration`, `testResult.parallel`, `//nolint:gocritic` (`bash.go`) et `//nolint:unparam` (`executeDoublingStepFFT` dans `fft.go`).

#### Performance

- **Réduction des allocations `bigfft` et `fibc`** : mise en pool de `fourierAsyncState` et `parallelSteal` + `acquireFermatUnsafePtr`/`ba.allocFermatUnsafe` ; `benchstat` contre la baseline `5b93e9a` (`docs/audits/bench-baseline.txt` rafraîchie sous `go1.27.5`) mesure **`−41,51 %` en `allocs/op`** geomean (`FFTBased/1M −61,37 %`, `FFTBased/100K −57,44 %`, `FFTBased/10M −55,06 %`, `FastDoubling/10M −52,14 %`, `MatrixExp/10M −44,58 %`, `FastDoubling/1M −44,49 %`), **`−6,43 %` en `B/op`** (`FFTBased/1M −52,44 %`) et **`−0,21 %` en `sec/op`** (`FFTBased/100K −11,28 %`, `FFTBased/1M −4,72 %`), compensant entièrement le retrait antérieur de `go:linkname` à `0 unsafe`. Sur `internal/fibc`, le pooling `4 KiB` / `256 KiB` et le déroulage `4×` d'`appendLimbsAsWords` ramènent `WriteBigInt/Small_F100` à `38,8 ns/op` (`24 B/op` vs `256 KiB`).
- **Noyaux x86-64 de base (`arith_amd64.s` + parité `arith_purego.go`)** : fusion papillon `addSubVV` / `fermatAddSub` (par ligne de cache 8 mots L1, `−26 %` à `−32 %` vs `subVV`+`addVV`), `negVV` sans `clear` dans `fermat.Shift`, `shrVU` et réécriture `shlVU` déroulée `3×` en `SHLQ`/`SHRQ`/`ORQ` (évitant les décrochages `8×` des `SHLDQ`/`SHRDQ` variables sur E-cores Skymont), déroulage `4×` d'`addMulVVW` et des boucles `copy_loop` d'`addVW`/`subVW`.
- **Recalibrage et micro-optimisations** : seuil FFT récursive Fermat abaissé à `704` mots (`fermat.go`), rembourrage `nttTileStride = rows + 8` anti-aliasing 4K L1D et sortie du dispatch `primeIdx` dans `ntt_4step.go`, tampon pile `4 KiB` dans `ComputePolyKey` (`fft_cache.go`), détachement zéro-copie de `s.FK` dans `CalculatePair` (`list.go`), et régénération de `cmd/fibcalc/default.pgo` (`72 226` octets) pour `github.com/agbruneau/Fib/CPU`.

#### Vérification

- **Suite élargie** : `152` fichiers `*_test.go`, `983` tests, `61` benchmarks (ajouts NTT, `fibc`, `scientific`, noyaux `arith`), `7` fuzzers ; couverture **`93,8 %`** Windows / **`93,5 %`** WSL2 (`>= 90 %` sur chaque paquet de production), `0` lint, `0` vulnérabilité, `-tags gmp -race`, `-tags purego -race` et `make fuzz-smoke` verts.

### Moteur hybride Fermat + NTT 3×64 bits `5-smooth` (`50B`/`100B`) et I/O `"FIBC"` v1 `256 KiB` (2026-12-15)

Extension du noyau `internal/bigfft` vers un moteur hybride conservant la FFT de Fermat jusqu'à `192M` mots (`~F(17,7B)`) et basculant au-delà sur une NTT 4-step *Strip-Mined L2-Fused* à 3 premiers 64 bits `5-smooth` (modes Direct et Compact), documentée dans [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md). Les **23 paquets / 48 arêtes exactes** (`internal/arch_test.go`), `0` `//nolint`/`//nosec` et `0` `unsafe` sont intégralement préservés.

#### Ajouté

- **Moteur NTT 3×64 bits `5-smooth` (`internal/bigfft`, [ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D1/D2)** : nouveaux fichiers `ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_kernels_generic.go`, `ntt_4step.go`, `ntt_words_64.go`, `ntt_words_32.go`, `ntt_3p64.go`, `ntt_primes_test.go`, `ntt_3p64_test.go` et `internal/fibonacci/ntt_integration_test.go`. Trois premiers 64 bits ($P_1 = 2^{64}-2^{32}+1$ Goldilocks, $P_2 = 2^{64}-2^{40}+1$ Solinas, $P_3 = 2^{64}-241\cdot 2^{32}+1$ Montgomery), longueurs `5-smooth` ($r_0 \in \{1, 3, 5\}\cdot 2^k$), NTT 4-step *Strip-Mined L2-Fused* et reconstruction CRT Garner 192 bits parallèle en 2 passes en place (`0 unsafe`, portable `32`/`64` bits).
- **Deux modes finaux Direct / Compact & transition mémoire propre ([ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D3)** : `DiscardBumpAllocator`, `PurgeLargeWordPools()`, `runtime.GC(); debug.FreeOSMemory()` à la transition NTT et avant le produit final (`releaseArenaBeforeGiantFinal`), libération précoce des opérandes `x`/`y` au Premier 3 + `debug.FreeOSMemory()` au-delà de `64M` mots. Mode **Direct** par défaut (ou `--memory-limit >= 48G`) et mode **Compact** (Karatsuba 1 niveau demi-taille `N/2`) activé automatiquement lorsque `0 < --memory-limit < 48 GiB`.

#### Performance

- **Mise à l'échelle `50B` et `100B` en Go pur sans GPU (Intel Core Ultra 9 275HX 24C/24T, 63,38 Gio DDR5, `0 CU`, `0` swap)** :
  - **WSL2 (`./fibcalc`, Go 1.26.1)** : `100M` `81 ms` calc (`0,11 s` wall, `0,11 Gio`), `1B` `836 ms` calc (`0,89 s` wall, `bin 939 ms`, `1,22 Gio`), `10B` **`8,781 s`** calc (`8,96 s` wall, `bin 9,97 s` vs `13,56 s` avant, `10,51 Gio`, `gc=0`), `50B` Direct `59,572 s` calc (`58,36 s` wall, `23,27 Gio`) / Compact `36G` `1m 15,36 s` calc (`15,77 Gio`), **`100B` Direct `1m 59,78 s` wall (`2m 00,55 s` calc, `40,39 Gio` VmHWM, `2129 %` CPU)** / **Compact `44G` `2m 35,72 s` wall (`28,32 Gio <= 32 Gio`)** / Compact `40G` `2m 34,89 s` wall (`31,37 Gio`).
  - **Windows natif (`fibcalc.exe`, Go 1.27.5, post-`wsl --shutdown`)** : `100M` `69 ms`, `1B` `718 ms`, `10B` **`8,130 s`** calc (`8,46 s` wall, `9,81 Gio`, `gc=0`), `50B` `1m 02,65 s` (`20,22 Gio`), **`100B` Direct `2m 13,40 s` calc (`133,69 s` wall, `40,41 Gio` PeakWS)**.
- **Parallélisation 2-passes `takahashiCombine` et I/O `"FIBC"` v1 `256 KiB` déroulé `4×` ([ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D1/D5)** : accélère également `10B` sur le chemin Fermat et l'émission binaire `"FIBC"` v1 (`binary.LittleEndian.PutUint64`, `0 unsafe`).

#### Modifié

- **Budget mémoire par morceaux `EstimateMemoryUsage` ([ADR-0017](docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) D4)** : genou `nttBudgetKneeBytes = 868 MiB` (`~F(10,5B)`), `0..10B` inchangé (`15,81 GiB` à `10B`), pente marginale `3×` au-dessus (`26,10 GiB` à `50B`, `38,22 GiB` à `100B`), garantissant la fenêtre `[39G, 47G]` → Compact (`<= 31,4 Gio`) et `>= 48G` ou défaut → Direct (`~40,4 Gio`).

#### Vérification

- **Parité cryptographique `"FIBC"` v1 `SHA-256` (`FibCPU` ≡ `FibCPUGPU` CUDA, `64/64` exacte)** sur `1B` (`c084099bdc04…`), `10B` (`725499faec5b…`), `50B` (`684aaf382834…`) et `100B` (`a958718e6c54…`).
- **Portes qualité** : `23` paquets / `48` arêtes (`internal/arch_test.go`), `0` `//nolint`/`//nosec`, `0` `unsafe`, couverture **`93,4 %`** Windows / **`93,3 %`** WSL2, `-tags purego`, `GOARCH=386` et `-tags gmp` verts.

### Convergence 100 % binaire `"FIBC"` v1, notation scientifique $O(1)$ et listes en streaming (2026-12-09)

Alignement complet de `FibCPU` sur le format binaire canonique `"FIBC"` v1 partagé avec `FibPolyglotte` et `FibGPU`, avec retrait intégral des chemins de conversion base 10 et du mode modulaire `--last-digits`.

#### Ajouté

- **Paquet feuille [`internal/fibc`](internal/fibc/)** : codec binaire canonique `"FIBC"` v1 (en-tête 24 octets little-endian, normalisation du limbe de tête, `StreamWriter` tamponné 64 Kio, flux multi-trames). Porte l'architecture vérifiée par `internal/arch_test.go` à **23 paquets (`21` de production) et 48 arêtes d'import exactes** (`132` fichiers `.go` prod / `24 047` LOC, `140` fichiers test / `37 228` LOC, `943` tests, `54` benchmarks, `6` fuzzers).
- **Notation scientifique $O(1)$ (`scientific.go`)** : formatage exact à arrondi half-to-even (`-precision 1..34`, défaut `7`, zéro `float64`) utilisé par `-format sci`, `-c`, `-v` et `-d` jusqu'à `10B+` sans conversion base 10.
- **Modes listes et plages en streaming (`-list`, `-range`, `-format none|bin|sci`)** : calcul de `0..N`, de plages contiguës `A..B` (1 seul Fast Doubling initial + additions en place sur 2 tampons roulants, $O(B)$ RAM) et d'indices arbitraires `n1,n2,...`.

#### Supprimé (rupture)

- **Conversion décimale et mode modulaire base 10** : suppression de `internal/bigfft/decimal.go` (`FormatDecimalFast`), des relais `internal/fibonacci/decimal.go` et `internal/orchestration/decimal.go`, de `internal/fibonacci/modular.go` (`FastDoublingMod`), du drapeau `--last-digits` (`-last-digits`) et de sa cible de fuzzing `FuzzFastDoublingMod` (ramenant le module de 7 à **6 fuzzers**).

### Audit exhaustif, mise à l'échelle `F(10B)` et banc `FibCPU` vs `FibGPU` (2026-12-08)

Campagne de **112 constats** (`30` `bigfft` + `25` `fib-engine` + `43` `app-cli-runtime` + `14` revue/certification `REV-01..14`), documentée dans `docs/audits/audit-et-bench-2026-12-08.md` *(archivé dans l'historique Git, voir [`docs/audits/INDEX.md`](docs/audits/INDEX.md))* et [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) (`a3e9b13` → `5b93e9a`). Les 47 arêtes d'`internal/arch_test.go` (portées à 48 lors de la migration `"FIBC"` v1 ci-dessus) et l'isolation monorepo (`0` fichier hors `FibCPU/`) étaient strictement conservées.

#### Performance

- **Gains mesurés `benchstat` (`a3e9b13` → `5b93e9a`, WSL2 `go1.27.4`, Ultra 9 275HX 24 threads)** : geomean **`−15,78 %` en `sec/op`** et **`−43,01 %` en `allocs/op`** (`−15,98 %` / `−43,40 %` sur [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt) rafraîchie ; `MatrixExp/10M` `−35,74 %`, `FastDoubling/100K` `−29,37 %`, `FFTBased/10M` `−17,41 %`, `FastDoubling/10M` `−12,59 %`). Profil `pprof 100M` : `111,67 → 79,55 ms/op` (`−28,8 %`), parallélisme CPU `525,4 % → 802,5 %` (`+52,7 %`), `B/op` `−66,4 %`, `allocs/op` `−68,2 %`.
- **CLI PGO `1M..10B` sans `GOMEMLIMIT` manuel** : `wsl-fast-d` `100M` **`86,04 ms`** (`−32,4 %`, RSS `−27,1 %`), `1B` **`885,88 ms`** (`−38,7 %`, RSS `−43,2 %`), `10B` **`10,662 s`** (`−27,1 %`, RSS `10,63 GiB` `−26,0 %`, **`gc_cycles = 0`** vs `2`) ; `win-fast-d` `10B` **`8,795 s`** (`10,90 GiB`, `gc = 0`, **`1,34×`** de `cpu-flint T=8` et **`4,18×` plus rapide** que `wsl-gmp`).
- **Mémoire `1B..10B` (`ADR-0016 D1/D2`)** : recycleur 64 bits `largeWordPools` (20 classes quart d'octave `20M..512M` mots, `New: nil`) + `ReserveLargeWordCap` scopé ; pools de pointeurs (0 boxing SA6002) étendus jusqu'à `k=18` (`262 144`) ; `ba.save/restore`, découpage 3 indices `[lo:hi:hi]`, `EstimateTransformBumpCapacity`, `PolyFromIntPooled` ; `CalculationArena` ramenée de `10×` à **`~2,66×`** avec transfert zéro-copie `detachedResult` au pas final `i == 0` ; `EstimateMemoryUsage` plafonné (`512 MiB` cache, `768 MiB` pre-warm → `15,8 GiB` à `10B`).
- **Parallélisme hybride et FFT négacyclique (`ADR-0016 D3`)** : `maxParallelFFTDepth` dynamique `max(3, ceil(log2(GOMAXPROCS)))` (`5` sur 24 threads, garde `minDeepParallelWords = 4096`), work-stealing atomique `parallelSteal`, FFT négacyclique 100 % bump worker (`0 alloc/op`, `fourierSequential`), `defaultFermatRecursiveFFTThreshold = 1 152` mots, `fftSizeThreshold[15] = 900<<20`, parallélisation de `prepareTransformInput`/`IntTo`, fenêtre outer-parallel `(1M, 4M]` bits, `DefaultParallelThreshold = 16384`, `DefaultStrassenThreshold = 1024`.
- **Algorithmes, CLI et métriques (`ADR-0016 D4`)** : `matrix` 3 produits symétriques (`isFibSymMatrix`) et 2 carrés `Q^(2^i)` (`knownFibDet`) ; `takahashiCombine` fusionné 1 passe + `addTwoInPlace`/`subTwoInPlace` $O(1)$ ; `FastDoublingMod` Takahashi 2 carrés sur 3 paliers et `uint64` 0-alloc jusqu'à `K <= 19` ; carrés `GMPCalculator` parallèles ; `internal/metrics` tuilé L1 parallèle (stdlib pure) ; aperçu `-c` en $O(1)$ (`TruncatedDecimalPreview`), streaming `-c -v` (`WriteNumberString` 4 KiO + `bufio` 256 KiO) ; TUI `Ring.SliceInto` et flush viewport commité en `Update` ; profil PGO `cmd/fibcalc/default.pgo` régénéré (`402 411` octets, `828,66 s` d'échantillons).

#### Corrigé

- **Critique — Corruption silencieuse `TransformCache` (`REV-14`, `ADR-0016 D5`)** : séparation de domaine (`cacheKeyDomainNat = 0` vs `cacheKeyDomainPoly = 1`) et hachage de `p.M`, `len(p.A)` et `len(a)` par tranche à `0 alloc/op` dans `internal/bigfft/fft_cache.go`, fermant les faux cache hits `m1 != m2` à `(k, n)` identiques (ex. `matrix` à `N = 10 445 568` et `100M`).
- **Critique — OOM `31,2 Gio` sur `F(10B) -d` (`ANOM-BIGFFT-01`, `ADR-0016 D4`)** : `sciFloat{mant big.Float, exp int64}` normalisé `[0.5, 1)` + table 61 bits à arrondi dirigé (`formatScientific128Top`), levant la limite `big.MaxExp`.
- **Mémoire, concurrence et portabilité** : `(*BumpAllocator).Cap()` anti-bloat (`REV-01`), `s = s[:cap]` avant `clear(s)` (`REV-04`), `GCController` monotone/idempotent (`ANOM-FIB-02`), `ArenaSizingForN` portable `bits.UintSize` (`ANOM-FIB-01`), `len(z) != len(y)` dans `fermat.Add`/`Sub` (`ANOM-BIGFFT-05`), `currBytes = 0` sur désactivation cache (`ANOM-BIGFFT-02`), `ParseMemoryLimit` suffixe `T`/`t`, `capETA` sans overflow `int64` (`ANOM-APP-12`).
- **CLI, config, calibration, TUI et scripts** : normalisation casse/espaces `Completion`/`GCControl`/`LogLevel`/`TUITheme` (`REV-02`), propagation des erreurs d'écriture `-q`/`-c`/`-o` (`REV-11`) et export `-o` atomique (`ANOM-APP-20`), `GOMAXPROCS(0)` unifié (`REV-12`), TUI générations `TickMsg`/`MemStatsMsg`/`SysStatsMsg`, `m.cancel()` immédiat, `atomic.Pointer[tuiStyles]`, `SyncHeight` (`REV-09`), `SetFailed` + `SetDone` idempotent (`REV-10`), `RenderSparkline`/`ProgressBar` sans panic `NaN` ; auto-détection Go `>= 1.26` et `LC_ALL=C` dans `scripts/check.sh`, `Makefile` et `scripts/check.ps1` (comparaison numérique `[version]`, `REV-03`).

#### Modifié

- **Baseline `docs/audits/bench-baseline.txt`** rafraîchie via `make bench-baseline` sur `5b93e9a` (`go1.27.4 linux/amd64`, Intel Core Ultra 9 275HX 24 threads).
- **Documentation** : création de `docs/audits/audit-et-bench-2026-12-08.md` *(archivé dans l'historique Git, voir [`docs/audits/INDEX.md`](docs/audits/INDEX.md))* et [ADR-0016](docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) ; mise à jour de `INDEX.md`, `HISTORY.md`, `PERFORMANCE.md` et `README.md`.

#### Vérification

- **Certification croisée `FibGPU` (`--target local`, `0 CU`)** : **`5/5` PASS** sur `1M..10B` (parité SHA-256 `"FIBC"` v1 exacte) ; `matrix -d` **`7/7` PASS** (`1M..1B` + cas `REV-14` `10 445 568`, `44M`, `50M`).
- **Gate WSL2 `bash scripts/check.sh` sans `PATH` manuel** : `Overall: PASS` (`go1.27.4` auto-détecté, `22/22` `-race -shuffle=on -count=1`, `OK: gmp build tag`, `golangci-lint v2.15.0` `0 issues.`, couverture **`93,1 %`**, `govulncheck v1.7.0` `No vulnerabilities found.`) ; `-tags purego` PASS + `0 issues.`, cross-builds `386`/`arm`/`arm64` OK, `7/7` fuzz smoke `> 12,5M` exécutions.
- **Windows `scripts/check.ps1`** : étapes 1–5 PASS (couverture **`93,3 %`**, `golangci-lint` `0 issues.`) ; étape 6 `govulncheck` limitée par le magasin CA TLS de l'hôte Windows (`x509: certificate signed by unknown authority`), compensée par `govulncheck` PASS en WSL2.

## [5.1.0] - 2026-12-04

### Audit de performance et de profilage 2026-12 (`PERF-00` à `PERF-15`)

Audit `audit.md` (`ANOM-01` à `ANOM-14`, `REQ-PERF-01` à `REQ-PERF-12`),
plan `plan.md` (`PERF-00` à `PERF-15`) *(archivés dans l'historique Git, voir [`docs/audits/INDEX.md`](docs/audits/INDEX.md))*, décisions `D1`–`D8` dans
[ADR-0015](docs/adr/0015-perf-audit-2026-12-decisions.md). Aucune rupture d'option
CLI, de variable d'environnement ni de code de sortie POSIX ; les 47 arêtes
d'`internal/arch_test.go` sont strictement conservées (`D3`).

#### Performance

- **Gain global mesuré (`benchstat`, `base-v0.txt` → [`docs/audits/bench-baseline.txt`](docs/audits/bench-baseline.txt))**
  (`go1.26.1 linux/amd64`, Intel Xeon 2,30 GHz, 2 vCPUs, `-count=8 -benchtime=3x`
  après chauffe `1x`, `d861483` + PGO régénéré) : geomean **`−50,49 %` en `sec/op`**
  (`18,28 ms → 9,051 ms`, 9/9 gains significatifs à $p \le 0{,}001$), **`−71,80 %` en `B/op`**
  (`1,373 Mio → 396,4 Kio`) et **`−77,38 %` en `allocs/op`** (`1 505 → 340,4`).
  Détail par point : `FastDoubling/100K` `−43,42 %` (`493,8 µs`), `FastDoubling/1M`
  `−60,31 %` (`5,885 ms`), `FastDoubling/10M` `−49,70 %` (`58,99 ms`, `−87,96 %` B/op,
  `−96,20 %` allocs/op), `MatrixExp/100K` `−30,89 %` (`1,052 ms`), `MatrixExp/1M`
  `−54,13 %` (`21,57 ms`), `MatrixExp/10M` `−50,49 %` (`143,0 ms`, `−93,79 %` allocs/op),
  `FFTBased/100K` `−50,97 %` (`1,605 ms`), `FFTBased/1M` `−59,18 %` (`7,540 ms`),
  `FFTBased/10M` `−49,62 %` (`60,57 ms`, `−93,88 %` B/op, `−92,65 %` allocs/op).
- **Récurrence de Takahashi à 2 carrés adoptée partout (`PERF-09`, `ADR-0015 D2 = (a)`)** :
  remplace la boucle à 3 produits par 2 carrés par bit intérieur (`executeParallel2`
  au-dessus de `ParallelThreshold`, 4 transformées FFT au lieu de 5) et 1 seul produit
  au bit final `i == 0` quelle que soit la parité de $n$ (3 transformées FFT). Duel
  ABBA archivé dans `docs/audits/bench-takahashi-2026-12.txt` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))* :
  `FFTBased/10M-2` `−24,03 %` ($p=0{,}000$), `FastDoubling/10M-2` `−15,93 %` ($p=0{,}002$),
  `FastDoubling/100M-2` `−23,76 %` ($p=0{,}000$), `FFTBased/100M-2` `−21,06 %` ($p=0{,}000$),
  `FastDoubling/1M-2` `−7,61 %` ($p=0{,}001$), mono-cœur `−21,23 %` geomean, zéro
  régression sous-FFT.
- **Préfixe `uint64`, spécialisation du bit final et extrémités matricielles (`PERF-08`)** :
  `advanceUint64Prefix` exécute les premiers bits de poids fort sur registres `uint64`
  purs ($k \le 92$ en interne, $n \le 93$ au bit final) ; `DoublingStepExecutor` gagne
  `ExecuteFinalStep` (repli 3 produits conservé pour les stratégies tierces) ;
  `MatrixFramework` échange `res, p = p, res` en $O(1)$ sur le premier bit à 1 de
  $n-1$ et ne calcule plus que `res.a = res.a*p.a + res.b*p.c` en 2 produits au dernier bit.
- **Récursion FFT négacyclique dans `fermat.Mul`/`Sqr` (`PERF-13`, `REQ-PERF-09`)** :
  au-delà de `1 800` mots de résidu Fermat, `fermat.Mul` et `fermat.Sqr` récursent
  directement via `ntransformWithBump`/`invNTransformWithBump` (`selectNegacyclicFFTParams`,
  `k'` dépassant `16` pour les très grandes tailles), faisant passer `internal/bigfft`
  de $\Theta(n^{\log_2 3})$ à **$O(n \log n \log \log n)$** (`BenchmarkFermatRecursiveVsKaratsuba` :
  `1,81×` à `n=2048`, `2,84×` à `n=3328`, `3,83×` à `n=8192`, `5,80×` / `6,10×` à `n=16384`).
- **`DefaultFFTThreshold` abaissé de `500_000` à `220_000` bits (`PERF-14`, `ANOM-07`)** :
  balayage ABBA `docs/audits/bench-fft-threshold-2026-12.txt` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))* —
  `FastDoubling/1M` **`−40,81 %`** multi-cœur ($p=0{,}000$) et **`−25,92 %`** mono-cœur,
  `FastDoubling/700K` `−30,79 %`, `MatrixExp/1M` `−14,93 %`, `MatrixExp/10M` `−18,42 %`,
  zéro régression de latence ; `estimateFFTThresholdForHeuristic` aligné à `220_000` bits
  (64 bits) et `110_000` bits (32 bits).
- **Élimination des échappements tas, partage FFT local et invariants matriciels (`PERF-10`, `ANOM-08`)** :
  tableaux de tâches pré-alloués (`mulTasks`, `sqrTasks`, `fftProds`) et `fftBump`
  sur `matrixState` (0 échappement de tâche dans `matrix_ops.go`) ; `shouldParallelizeMatrix`
  respecte désormais `ParallelFFTThreshold` (`5M` bits) ; `multiplyMatrixStrassen` saute
  `P1` lorsque `S2 == 0` ou `S6 == 0` (7 → **6 produits** sur toutes les puissances de $Q$) ;
  `squareSymmetricMatrix` exploite $a - d = b \implies b(a+d) = a^2 - d^2$ (4 → **3 carrés**
  sur $Q^k$) ; `localFFTCache` partage les transformées FFT locales au sein d'une même
  opération matricielle ($\le 8$ transformées directes au lieu de 12–14).
- **Optimisations bas niveau `internal/bigfft` (`PERF-02`, `PERF-04`, `ANOM-02`, `04`, `05`, `09`, `10`)** :
  `//go:noescape` sur les 6 déclarations `//go:linkname` d'`arith_decl.go` ; extraction
  de `reconstructRange` hors fermeture (0 échappement tas dans `executeReconstruction`) ;
  `AllocUnsafe` dans `(*Poly).transform` et pooling `*[]fermat` conforme SA6002 ;
  `fermat.Shift` / `basicSqr` (passe linéaire `bits.Add`) / `reduceTo` direct ;
  `normalizeInvTransform` parallèle sur place via `divByPow2` ; clé de cache `TransformCache`
  migrée de FNV-1a octet par octet vers `hash/maphash` (~6 Go/s, 0 alloc).
- **Équilibrage d'arène, alignement `FFTBased` et pré-chauffage paresseux (`PERF-07`, `ANOM-03`, `05`, `11`, `12`)** :
  répartition égale `2 * wordsNeeded` sur chacun des 5 slots de `CalculationArena`
  (budget `10 * wordsNeeded` conservé, `ADR-0015 D4` — 0 réallocation dans `(*Poly).IntTo`) ;
  `stateCache` partagé et parallélisme activé sur `FFTBasedCalculator` ; pré-chauffage
  `bigfft` déplacé paresseusement aux vrais points d'entrée FFT (à froid `FastDoubling/100K`
  `< 150 Kio`, `GMPCalculator/1M` `< 300 Kio`) ; `ProgressSubject` sauté lorsque `progressChan == nil`.
- **Formatage `--details` en $O(1)$, `FormatDecimalFast` et export `-o` dédupliqué (`PERF-04`, `PERF-12`, `ANOM-06`, `ADR-0015 D3`)** :
  `bigfft.FormatScientific128` (arithmétique d'intervalles 256 bits à arrondi dirigé,
  repli exact si `!ok`) + `bigfft.FormatDecimalFast` (diviser-pour-régner Newton-Barrett
  parallèle sur `bigfft.MulTo`/`SqrTo`), relayés sans nouvelle arête d'import par
  `fibonacci/decimal.go` → `orchestration/decimal.go` → `cli/display.go` ; `scientificNotation`
  sur `[7]byte` pile ; déduplication de `-o` dans `app/calculate.go` et tampon `bufio` 256 Kio.
  Mesuré dans `docs/audits/mem-baseline-2026-12.txt` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))* :
  `-algo fast -d` (sans `-c`) prend **`0,088 s`** à F(10M) (`+7 ms` vs `0,081 s` nu) et
  **`0,892 s`** à F(100M) (`+10 ms` vs `0,882 s` nu), et `-d -o` à F(10M) **`0,759 s`**
  (parité SHA-256 exacte avec `-q`).
- **Chemins petits/modulaires/GMP et indicateurs (`PERF-03`, `PERF-11`, `ANOM-12`, `14`)** :
  `digitalRoot` mod 9 (`wordBaseMod9` : `4` en 32 bits, `7` en 64 bits) et `lastNDigits(20)`
  par CRT ($2^d \cdot 5^d$) sans allocation `big.Int` ; `calculateSmall` en registres `uint64`
  (`159,6 ns/op`, 0 alloc intermédiaire) ; `FastDoublingMod` à 3 paliers (`uint64` 0 alloc
  pour $K \le 18$, réductions linéaires + échanges de pointeurs `big.Int`, réduction de
  Barrett sur `bigfft` pour $K > 50\,000$) ; `GMPCalculator` passé à Takahashi 2 carrés +
  échanges de pointeurs + `Clear()` (`3,730 ms` @ 1M / `53,43 ms` @ 10M, `−45 %`,
  `docs/audits/bench-gmp-2026-12.txt` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))*).
- **Profil PGO régénéré (`PERF-15`, `ANOM-14`, `ADR-0015 D7`)** : `cmd/fibcalc/default.pgo`
  reconstruit sur l'arbre finalisé (`411,16 s` d'échantillons CPU ; vérification ABBA CLI
  `-pgo=off` vs `-pgo=auto` : geomean **`−3,02 %`**, `100M` `−1,83 %` $p=0{,}004$, 0 régression).

#### Corrigé

- **`GCController` : plancher OOM `GOMEMLIMIT`, `runtime/metrics` sans STW et préservation des pools (`PERF-01`, `ANOM-01`, `ADR-0015 D5`)** :
  remplacement de tous les `runtime.ReadMemStats` par `runtime/metrics.Read` ; plancher
  `max(3×Sys, 2×EstimateMemoryUsage(n).TotalBytes)` protégé contre le débordement ;
  respect strict d'un `GOMEMLIMIT` utilisateur explicite ; `runtime.GC()` synchrone en
  sortie limité au seul mode `GCModeAggressive`. Vérifié à **`gc_cycles=0`** sous
  `--algo all -log-level debug` à F(10M) et F(100M) (`mem-baseline-2026-12.txt`, historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md)).
- **TUI sans pauses STW périodiques (`PERF-06`, `ANOM-12`)** : `internal/tui/commands.go`
  lit désormais `runtime/metrics` au lieu de `runtime.ReadMemStats` toutes les 500 ms.
- **Estimateurs et barrière de pré-chauffage `bigfft` (`PERF-02`, `ANOM-01`, `02`, `05`)** :
  `EstimateBumpCapacity` aligné sur `GetFFTParams(wordLen+2)` et `valueSize` (support `k=16`,
  0 repli tas jusqu'à $N=10^8$) ; `EstimateMemoryNeeds` basé sur `GetFFTParams(2*wordLen+2)` ;
  `EnsurePoolsWarmed` protégé par mutex + barrière monotone `warmedMaxN` pour bloquer
  les goroutines concurrentes jusqu'à fin du pré-chauffage.
- **Heuristiques matérielles inversées et biais de calibration (`PERF-05`, `PERF-14`, `ANOM-07`, `13`)** :
  `parallelThresholdFromCPUCount` recalé à `0` (1 cœur), `16384` (2–16 cœurs), `32768`
  (> 16 cœurs) et `estimateStrassenThresholdForHeuristic` à `1024` ($\ge 4$ cœurs) /
  `2048` (< 4 cœurs) ; `--calibrate` exécute une chauffe hors mesure, 3 essais entrelacés
  par médiane sans rafraîchissement UI concurrent et enregistre `Confidence = 0.33`
  (au lieu de `1.0`) lorsque FFT et Strassen restent heuristiques ; grilles élargies
  (`parallelThresholdsFor` jusqu'à `65536`, `GenerateFFTThresholds` autour de `220_000`,
  `GenerateQuickStrassenThresholds` `768..4096`).

#### Modifié

- **Format de profil de calibration v4 → v5 (`PERF-14`, `ADR-0015 D6`)** :
  `CurrentProfileVersion = 5` dans `internal/calibration/profile.go` invalide
  proprement les profils antérieurs biaisés.
- **Protocole `make bench-baseline` (`PERF-15`, `ADR-0015 D7`)** : passe de chauffe `1x`
  écartée puis `-count=8 -benchtime=3x` sur `100K/1M/10M` ; nouveaux artefacts archivés
  dans [`docs/audits/INDEX.md`](docs/audits/INDEX.md) (`bench-takahashi-2026-12.txt`,
  `bench-fft-threshold-2026-12.txt`, `bench-scale-2026-12.txt`, `mem-baseline-2026-12.txt`,
  `bench-gmp-2026-12.txt`).

#### Vérification

- Gate `bash scripts/check.sh` (`go1.26.1 linux/amd64`, 2 vCPUs) : `Overall: PASS` —
  `go build`, `go vet`, `go test -race -shuffle=on -count=1` sur les 22 paquets,
  `-tags gmp` (`libgmp 6.3.0`), `golangci-lint@v2.15.0` (`0 issues.`), couverture
  **93,3 %** ($\ge 90{,}0\,\%$), `govulncheck@v1.7.0` (`No vulnerabilities found.`).
- Variantes multi-cibles : `go test -tags purego -count=1 ./internal/bigfft/` vert ;
  `GOOS=linux GOARCH=386` build + vet + tests paquets modifiés verts ; `GOARCH=arm` et
  `GOARCH=arm64` build verts ; fuzzing 15 s sur `FuzzFastDoublingConsistency`,
  `FuzzFastDoublingMod`, `FuzzFFTBasedConsistency`, `FuzzMul`, `FuzzSqr` vert.
- Architecture et traçabilité : `go test -v -count=1 ./internal/` vert (47 arêtes exactes,
  tous les préfixes `PERF-`/`ANOM-` résolus via `docs/audits/INDEX.md`).

### Autres changements inclus depuis `v5.0.0` (2026-10-10 et 2026-11-07)

#### Corrigé

Audit du 2026-11-07 (dépôt `agbruneau/Fibonacci`, go1.27.3 windows/amd64) :

- **Un n non calculable faisait planter le processus** au lieu d'être refusé.
  Sans `--memory-limit`, rien ne bornait n : `fibcalc -n 18446744073709551615`
  paniquait dans l'allocation de l'arène (« makeslice: len out of range »,
  code 2, celui d'un dépassement de délai) dès n = 10¹⁶, et n = 10¹⁴ dépassait
  `--timeout`. Une estimation mémoire au-delà du tas adressable par Go
  (`memory.AddressableHeapBytes` : 2⁴⁸ octets en 64 bits, 4 Gio en 32 bits,
  soit n au-delà d'environ 1,8·10¹³) est maintenant refusée avec une erreur de
  configuration (code 4) qui renvoie à `--last-digits`, par
  `config.ValidateMemoryBudget` (CLI et TUI) et par `fibonacci.CanCalculate`
  à la frontière du calculateur, budget ou non.
- **Arguments positionnels ignorés en silence** : `flag` s'arrête au premier
  mot qui n'est pas un drapeau, si bien que `fibcalc 100` calculait le défaut
  F(100 000 000), et que `fibcalc 100 -n 5` ou `fibcalc -- -algo bogus`
  ignoraient tous les drapeaux suivants, code 0. Un argument positionnel est
  désormais une erreur de configuration (code 4).
- **`--last-digits K -o fichier` n'écrivait pas le fichier** et sortait en 0.
  Le mode écrit maintenant `-o` (`cli.WriteLastDigitsToFile`, même en-tête que
  le résultat complet), et un échec d'écriture sort en 1, comme ailleurs.
- **`fibmath.GrowthFactor` valait 0,69424, une troncature de log₂ φ** : l'écart
  de 1,9·10⁻⁶ croît avec n, et dès n = 10⁸ (le `-n` par défaut) les `big.Int`
  pré-dimensionnés manquaient de 2 mots (29 à n = 10⁹), d'où une réallocation
  hors de l'arène au dernier pas. La constante vaut log₂ φ à la précision du
  float64, de même que la copie de `internal/bigfft` (`log2Phi`), et des tests
  exigent l'égalité exacte.
- **Message de `--memory-limit` invalide** : `invalid memory limit "1.5G":
  invalid memory limit "1.5": strconv.ParseUint: …` répétait son préfixe et
  citait la valeur amputée de son suffixe. La cause ne porte plus que
  l'explication (`want a whole number of bytes with an optional K, M or G
  suffix (invalid syntax)`).
- **`gosec` v2.29.0 → v2.30.0** (`scripts/tools.env`) : comme `golangci-lint`
  v2.13.2, la v2.29.0 ne lisait pas les export data de go1.27.3 (199 erreurs
  d'import) et `make security` n'analysait qu'une partie du module.
- **Tests non portables en 32 bits** : trois constantes 64 bits empêchaient
  les tests de `internal/bigfft` de compiler sous `GOARCH=386`, et quatre tests
  supposaient un mot de 64 bits. `GOARCH=386 go test ./...` passe ; le job CI
  `cross-build` lance `go vet` en 386 (qui type-vérifie les tests) et compile
  enfin `GOARCH=arm`, que `PORTABILITY.md` disait déjà gardé.
- **Documentation** : `docs/BUILD.md` omettait `FIBCALC_LOG_LEVEL` dans un
  tableau qu'il dit refléter `envOverrides`, et décrivait l'ancien sort des
  arguments après `--` ; `docs/PORTABILITY.md` niait tout `unsafe.Pointer` en
  production, alors que `internal/clock/clock_windows.go` en a deux.

- **`golangci-lint` v2.13.2 → v2.15.0** (`scripts/tools.env`) : sous go1.27.3,
  la v2.13.2 ne lisait plus les export data de la bibliothèque standard
  (« export data version 5 is greater than maximum supported version 4 ») et le
  gate échouait à l'étape 4 sans rien analyser. La v2.15.0 analyse le module :
  `0 issues.`, code 0 (2026-11-07).

- **Noms affichés des calculateurs** : `Fast Doubling (O(log n), Parallel,
  Zero-Alloc)` et `Matrix Exponentiation (O(log n), Parallel, Zero-Alloc)`
  deviennent `Fast Doubling` et `Matrix Exponentiation`. Le coût est Θ(M(n)),
  pas O(log n), et il reste environ 80 et 600 allocs/op à F(1M)
  (`BenchmarkFibonacci`, 2026-10-10). Le nom change dans le tableau de
  comparaison, la TUI et la clé `algo` des journaux. Les sections
  « Zero-Allocation » de `PERFORMANCE.md`, `FAST_DOUBLING.md` et `MATRIX.md`
  deviennent « State Pooling ». Constat laissé ouvert par l'évaluation du
  2026-09-15 (§ 7).
- **`docs/audits/mem-baseline-2026-09.txt`** renvoyait à l'annexe A.1 d'un
  `audit.md` retiré de l'arbre : la sonde y est recopiée, avec le commit d'où
  relire l'original, et rejouée à F(1M).
- **Durées sous Windows** (ADR-0014 D1) : l'horloge du runtime Go y avance par
  pas d'environ 0,5 ms. Un calcul de 540 µs s'affichait `< 1µs` une fois sur
  trois, et la calibration rapide lisait ses multiplications de 500 et 2 000
  mots comme 0 ou 0,5 ms. Le nouveau paquet `internal/clock`
  (`QueryPerformanceCounter`, comme le paquet `testing`) chronomètre
  maintenant les calculs, `-last-digits`, le micro-benchmark et les balayages de
  calibration. Le seuil FFT de la passe rapide sort désormais 115 200 bits dix
  fois sur dix, contre sept sur dix avant (addendum de
  `microbench-stability-2026-09.txt`).
- **Alignement du tableau de comparaison** : le remplissage comptait les octets,
  et « µ » en compte deux, si bien qu'une ligne en µs décalait sa colonne
  d'état d'un cran.

#### Modifié

- **Porte d'architecture** (ADR-0014 D4) : `internal/arch_test.go` passe de six
  interdictions à une liste blanche exhaustive. Toute importation interne non
  listée, tout paquet non classé et toute arête listée disparue font échouer
  `go test`.

#### Retiré

- **Étiquettes `rewrite/*`** (ADR-0013 D5, exécutée avec l'accord du
  mainteneur ; ADR-0014 D5) : les 18 étiquettes sont supprimées en local et sur
  `origin`. Sauvegarde dans `docs/audits/tags-rewrite-2026-10.txt`. Chaque
  commit étiqueté reste atteignable depuis `main`.

#### Documenté

- **Surface et documentation** (ADR-0014 D6) : dette acceptée, sans refonte.
- **`go:linkname` reste le défaut** (ADR-0014 D2) : `math/big` garde exprès
  les six symboles pour `bigfft`, et `-tags purego` n'est pas démontré gratuit
  (`docs/audits/bench-purego-2026-10.txt`).
- **Coût de la commande nue** (ADR-0014 D3) : `fibcalc` sans argument prend
  2,1 s et 675 Mo de mémoire résidente sur l'hôte de référence (README,
  tableau des flags).
- **Suites d'ADR-0014 dans la doc de référence** : `PORTABILITY.md` § 2.4
  décrit `internal/clock` (QueryPerformanceCounter sous Windows),
  `CONTRIBUTING.md` explique la liste blanche d'imports de `arch_test.go`,
  `BUILD.md` cite `x/sys/windows`. L'état vérifié du README et de
  `TESTING.md` passe au 2026-10-11 (`0590ab8`, 22 paquets, couverture 96,0 %).

## [5.0.0] - 2026-09-23

### Exécution du plan de l'évaluation académique du 2026-09-15

Plan `docs/audits/plan-evaluation-2026-09-15.md` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))*,
décisions D1–D8 dans [ADR-0013](docs/adr/0013-evaluation-2026-09-decisions.md).
Majeure : le drapeau `-dynamic-thresholds` et la variable
`FIBCALC_DYNAMIC_THRESHOLDS` disparaissent (D7).

#### Supprimé (rupture)

- **Gestionnaire de seuils dynamiques (EVAL-10, D1)** : paquet
  `internal/fibonacci/threshold`, champs `Options.EnableDynamicThresholds`,
  `DynamicAdjustmentInterval` et `ThresholdTuning`, le crochet `CacheStrategy`,
  `config.ThresholdTuningProfile`, `orchestration.ThresholdTuning`, le drapeau
  `-dynamic-thresholds` (désormais « flag provided but not defined », code 4) et
  `FIBCALC_DYNAMIC_THRESHOLDS` (ignorée). Mesuré neutre à `-count=8`, il coûtait
  une branche par itération. `arch_test.go` passe à six règles, le graphe
  d'imports de 48 à 45 arêtes. ADR-0001 est remplacé par ADR-0013. Mesure de la
  suppression contre `main@93af525` :
  `docs/audits/bench-dtm-removal-2026-09.txt` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))* —
  sec/op neutre une fois l'ordre équilibré, allocations de `FastDoubling/1M`
  −21,9 % (le `Options` réduit ne s'échappe plus sur le tas à chaque pas).

#### Ajouté

- **`-algo gmp` atteignable sous `-tags gmp` (EVAL-23, D8)** : les fichiers sous
  tag s'ajoutent à `taggedRegistrations`, que `NewDefaultFactory` applique ;
  `-algo all` compare quatre calculateurs. Le job CI `gmp` le vérifie et mesure
  Fast Doubling contre GMP (artefact `bench-gmp`).
- **Repli Go pur `-tags purego` (EVAL-21)** pour les six fonctions de `math/big`
  liées par `go:linkname` ; testé en CI (`cross-build`).
- **Bibliographie vérifiée** [`docs/REFERENCES.md`](docs/REFERENCES.md) (EVAL-06) :
  15 entrées, chaque DOI résolu et contrôlé sur Crossref le 2026-09-23.
- **Mesures archivées** : courbe d'échelle 100K → 100M
  (`docs/audits/bench-scale-2026-09.txt`, EVAL-09) et
  référence GMP (`docs/audits/bench-gmp-2026-09.txt`,
  EVAL-07) *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))*. À F(1M), `fast` et la boucle GMP ne se distinguent pas ; à F(10M),
  `fast` est 23 % plus rapide en temps écoulé, mais parallèle contre séquentiel.
- **Test au-dessus du seuil FFT par défaut (EVAL-13)** : n = 1 500 000 ; le test à
  n = 1 000 000 qui prétendait couvrir la branche FFT ne l'atteignait pas
  (66,7 % → 100 % sur `AdaptiveStrategy.ExecuteStep`).
- **Règle de revue** pour un projet à un seul mainteneur (EVAL-20).

#### Corrigé

- **La TUI perdait son logger** : `tui.NewModel` recevait le `*slog.Logger` sans
  le conserver depuis `c2329f3`, donc `--tui --log-level debug` ne journalisait
  rien. Trouvé pendant EVAL-10, test ajouté.
- **Attribution de `internal/bigfft` (EVAL-01, constat P1)** : le paquet dérive de
  [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft)
  (BSD-3-Clause, commit `24d4a6f8daec`) sans en avoir gardé la notice. La licence
  amont est conservée telle quelle dans `internal/bigfft/LICENSE` (identique octet
  pour octet au fichier du module amont) et reproduite dans un nouveau `NOTICE` à
  la racine, qui distingue les parties amont (BSD-3-Clause) des modifications
  (Apache-2.0). Les six fichiers dérivés (`arith_decl.go`, `fermat.go`, `fft.go`,
  `fft_core.go`, `fft_poly.go`, `fft_recursion.go`) portent un en-tête d'origine ;
  `doc.go` et `BIGFFT.md` gagnent une section Provenance ; l'image Docker copie
  `LICENSE` et `NOTICE` dans `/usr/share/doc/fibcalc/`. Aucune ligne de code ne
  change (comparaison d'AST sans commentaires, sept fichiers identiques).
- **Bornes de complexité (EVAL-02)** : la multiplication implémentée était
  donnée en O(n log n). Le correctif prévu, O(n log n log log n), était faux lui
  aussi : `bigfft` ne fait qu'un niveau de FFT (produits point à point rendus à
  `math/big`, longueur de transformée plafonnée à 2^16), donc M(n) = Θ(n^1,585)
  avec une constante plus petite ; les boucles de doublement coûtent Θ(M(n)), pas
  O(log n) × M(n). Corrigé dans le README, `FFT.md`, `BIGFFT.md`,
  `FAST_DOUBLING.md`, `MATRIX.md`, `COMPARISON.md`, `PERFORMANCE.md`, `ARCH.md` et
  deux commentaires Go.
- **CHANGELOG 1.0.0 (EVAL-03)** : quatre fonctions jamais présentes retirées,
  entrées 0.1.0 et 1.0.0 marquées « préhistoire ».
- **`HISTORY.md` (EVAL-04)** et **`PERFORMANCE.md` (EVAL-05)** : limites levées
  dites levées ; les deux tableaux de débit sans artefact retirés.
- **Seuils par défaut (EVAL-08)** : chacun dit d'où vient son ordre de grandeur,
  argument et mesure séparés. La mesure d'un hôte contredit deux défauts
  (parallèle perdant à 4 096 bits, Winograd gagnant dès 1 024 bits) — consigné,
  non changé.

#### Modifié

- **Plancher de couverture 80 % → 90 % (EVAL-12, D4)** dans `check.sh`,
  `check.ps1` et la CI. 90 % et non 92 % : la CI Ubuntu mesure 94,0 %
  (2026-09-21), et D4 visait 4 points de marge sous la plateforme la plus basse.
- **Règle de langue amendée (EVAL-19, D2)** : narratif en français, référence
  technique en anglais ; `ARCH.md` et les quinze documents de référence encore
  en français sont traduits.
- **Commentaires Go (EVAL-22)** : phrases d'historique retirées, raisons gardées
  (93 → 29 occurrences de « used to / previously / the previous »), commentaires
  seulement.
- **Corpus de fuzz (EVAL-14)** : douze graines qui répétaient un `f.Add` retirées ;
  51 sous-tests rejoués, 51 entrées distinctes.
- **Étiquettes `rewrite/*` (EVAL-16, D5)** : les 18 étiquettes locales sont
  supprimées après sauvegarde ; celles d'`origin` attendent l'accord du
  mainteneur.

#### Vérification

- Gate `scripts/check.ps1` rejoué sur la branche : build, vet,
  `go test -race -shuffle=on -count=1`, `golangci-lint` 0, plancher 90 %,
  `govulncheck` 0 (voir la ligne HISTORY du 2026-09-23 pour la couverture).
- `-tags gmp` : vet, tests et `-algo all` à quatre calculateurs, vérifiés sous
  WSL2 (go1.26.1, libgmp 6.3.0) ; `-tags purego` : 153 tests `bigfft` verts.
- Ce qui n'est pas vérifié ici : la CI de la branche (non poussée) et
  l'image Docker (pas de client Docker sur l'hôte).

## [4.1.1] - 2026-09-07

### Clôture de l'audit 2026-09-07 (après `v4.1.0`)

#### Modifié

- **SEC-04 fermé** : les deux images de base du `Dockerfile` (`golang:1.26-bookworm`,
  `gcr.io/distroless/base-debian12`) sont épinglées par le digest de leur index
  multi-architecture, résolu par le job CI `docker` (run 34135480664) — le seul
  environnement du projet avec un client Docker et un accès au registre. Le job
  imprime désormais, à chaque exécution, ce vers quoi chaque tag pointe face au
  digest épinglé : rapport de dérive, non bloquant — une dérive est l'épingle
  qui fait son travail, pas une régression.
- **Actions GitHub** passées à la majeure v7 (`checkout`, `setup-go`,
  `upload-artifact`) : v4/v5 visaient Node 20, déprécié et exécuté de force sous
  Node 24 avec une annotation sur chaque job.
- **Documentation resynchronisée** avec l'état final du code : graphe de
  dépendances à 48 arêtes (nœud `fibonacci/fibmath`, `calibration` sans `ui` ni
  `format`, vérifié par le pipeline `go list` du relevé de validation), sept
  règles d'architecture, `ExitCodeFor` / `WriteCalculationStatus` et
  `CalculatorSource` à la place des symboles supprimés, cinq drapeaux
  (`--log-level`, `--tui-theme`, `--profile-max-age`, `--cpuprofile`,
  `--memprofile`) dans la table du README, profilage du binaire et analyse
  d'échappement (`-gcflags=-m`, MEM-03) dans `PERFORMANCE.md`, ligne 2026-09-07
  dans `docs/audits/HISTORY.md`. Relevé du jour : 22 paquets verts sous `-race`,
  couverture 96,1 %.
- `cli.progressLine` compte les runes avec `utf8.RuneCountInString` au lieu
  d'allouer un `[]rune` à chaque redessin.

## [4.1.0] - 2026-09-07

### Audit 2026-09-07 « livre » — exécution complète du plan

Audit du dépôt à l'aune de Saeed Shahsavan, *Building Enterprise Projects with
Go* (Apress 2026, 20 chapitres lus intégralement), puis exécution des 33 tâches
de son plan, les deux optionnelles comprises. Rapport et suivi :
`docs/audits/audit-2026-09-livre.md` *(historique Git, [`docs/audits/INDEX.md`](docs/audits/INDEX.md))*.
Décisions : [ADR-0012](docs/adr/0012-audit-2026-09-livre-decisions.md).

Verdict de l'audit : le projet dépasse le livre sur le modèle d'erreurs, la
concurrence, la profondeur des tests et la traçabilité des décisions ; il restait
en deçà sur l'exécution garantie du gate, l'épinglage des outils et l'étanchéité
des couches.

#### Ajouté

- **CI GitHub Actions** (`.github/workflows/ci.yml`), en renversement d'ADR-0004
  §B3 et d'ADR-0010 D4. Cinq jobs : le gate sur Ubuntu et Windows, la suite
  `-tags gmp` avec libgmp, un build 32/64 bits croisé, la construction de l'image
  Docker, et un fuzzing hebdomadaire. La clause de révision d'ADR-0010 D4 était
  atteinte : `govulncheck`, `gosec` et `staticcheck` étaient **tous trois
  incapables de démarrer** sur l'hôte de référence, binaires go1.26 sous go1.27,
  et rien ne le signalait.
- **Journal de diagnostic** : `--log-level` / `FIBCALC_LOG_LEVEL`, texte sur
  stderr, JSON sous `--machine`. Il rend atteignables quatre enregistrements qui
  existaient déjà dans le code sans qu'aucun ne puisse être vu depuis le binaire :
  GC coupé et rétabli avec taille du tas et cycles, ajustement des seuils
  dynamiques, taux de succès de la cache FFT, résumé par calcul.
- **`--cpuprofile` / `--memprofile`** : `pprof` n'était atteignable que par
  `go test -bench`.
- **`--profile-max-age` et `--tui-theme`**, avec leurs variables
  `FIBCALC_*` : les deux réglages étaient lus directement par `os.Getenv` au fond
  du code, donc absents de `--help`, non surchargeables par un drapeau et invisibles
  au test qui garde la table d'environnement synchronisée.
- **`scripts/tools.env`** : versions d'outils épinglées, lues par les deux gates,
  le `Makefile` et la CI ; exécution par `go run <pkg>@<version>`.
- **`docs/audits/INDEX.md`** : les ~350 identifiants d'audit cités dans les
  commentaires deviennent résolubles. `TestAuditIdentifiersResolve` refuse tout
  nouveau préfixe non listé.

#### Corrigé

- **`--calibrate` et `--auto-calibrate` ignoraient Ctrl-C et `--timeout`.**
  `signal.NotifyContext` était dupliqué dans trois fonctions et absent de ces
  deux modes, qui tournaient sur le contexte brut de `main` ; la branche
  « Calibration interrupted » était inatteignable depuis le binaire. Un seul
  point d'installation dans `Run`, un délai par mode qui calcule, et le code de
  sortie distingue désormais l'expiration (2) de l'annulation (130).
- **`GOARCH=386` ne compilait pas** : `maxReasonableWords = 1 << 60`, déclaré
  deux fois, ne tient pas dans un `int` 32 bits. Une seule définition,
  relative à la taille du mot. `386`, `arm` et `arm64` compilent.
- **Test *flaky* connu, corrigé à la cause** :
  `TestStateBump_PinnedAcrossCachedCalls` échouait parce qu'un autre test laissait
  une arène surdimensionnée dans le `statePool` global. 50 passes isolées et 10
  passes `-race -shuffle=on` du paquet, toutes vertes.
- **`--memory-limit` n'atteignait pas les calculateurs** : `Options.MemoryLimitBytes`
  et `CanCalculate`, documentés comme défense en profondeur, n'étaient renseignés
  par aucun appelant de production.
- **Les graines de fuzzing de `bigfft` n'atteignaient pas la FFT** : toutes sous
  le seuil, donc chaque rejeu comparait `math/big` à lui-même. Le rejeu couvre
  maintenant `fftmul` et `fftsqr` à 100 %.
- **`Register` acceptait tout** : nom vide, créateur nil, et remplaçait
  silencieusement un calculateur existant, tout en obligeant l'appelant à vérifier
  une erreur qui ne pouvait pas survenir.
- **Vulnérabilité atteignable dans la bibliothèque standard** : GO-2026-4602
  (`os`, `FileInfo` s'échappant d'un `Root`) via `gopsutil`. Plancher Go porté à
  1.26.1 ; `golang.org/x/text` monté à v0.39.0 pour GO-2026-5970.
- **`make build` cassé partout où `GOFLAGS` est défini** (devcontainer,
  Dockerfile, CI) : le `Makefile` avait nommé sa propre variable `GOFLAGS`.
- **Test dépendant du nombre de cœurs** : `TestGenerateParallelThresholds`
  attendait une valeur que FIB-02 avait cessé de produire, dans une branche que
  l'hôte à 24 cœurs du mainteneur ne prenait jamais.
- **Tests écrivant hors de leur bac à sable** : le profil de calibration allait
  dans le répertoire personnel réel, le binaire e2e dans un chemin fixe partagé.

#### Modifié

- **Frontières.** `internal/apperrors` ne fait plus de présentation
  (`ExitCodeFor` pur, `cli.WriteCalculationStatus` pour le texte) ;
  `internal/calibration` n'importe plus `internal/ui` et parle par un port
  `Reporter` de quatre méthodes ; l'interface de fabrique à cinq méthodes est
  remplacée par deux interfaces définies côté consommateur. Le gate
  d'architecture passe de 5 à 7 règles.
- **État mutable de paquet supprimé** : `threshold.Tuning` voyage par valeur dans
  chaque manager. Les cinq variables non synchronisées, `SetTuning`, le `sync.Once`
  qui les protégeait et le commentaire d'invariant qui admettait la course
  disparaissent ensemble.
- **`internal/errors` renommé `internal/apperrors`** : le répertoire porte enfin
  le nom du paquet.
- **Deux dépendances directes retirées** : `zerolog` (inerte) et
  `briandowns/spinner` (une ligne de progression payée d'une course contournée en
  relançant une goroutine cinq fois par seconde). Graphe de modules 201 → 198.
- **`AppConfig.Validate` rapporte tous les problèmes**, joints par `errors.Join`,
  au lieu de s'arrêter au premier.
- **`-shuffle=on -count=1`** dans les deux gates, `make test` et la CI.
- **Documentation** : historique des audits sorti du README (494 → 400 lignes),
  chemin d'un calcul déplacé dans `ARCH.md`, dépannage dans `BUILD.md`, règle de
  langue et politique de commentaires inscrites dans `CONTRIBUTING.md`, dix
  fichiers de test renommés par thème.

#### Vérification

Gate vert de bout en bout : build, vet, `go test -race -shuffle=on -count=1` sur
22 paquets, `golangci-lint` à 0 finding, couverture **96,1 %** (plancher 80 %),
`govulncheck` sans vulnérabilité. `benchstat` sur 10 séries de 3 itérations :
geomean sec/op −3,45 %, B/op et allocations plats ; les écarts signalés se
reproduisent sur une comparaison A/A à code identique.


### Documentation resynchronisée sur la source, et dédupliquée (2026-09-04)

Trois passes sur tout le corpus Markdown, chaque affirmation confrontée au code, à
un artefact de [`docs/audits/`](docs/audits/) ou à une commande rejouée sur l'hôte.
Aucun changement de code. Les annotations d'ADR de la même journée font l'objet de
l'entrée ci-dessous.

#### Docs

- **Routage FFT — une seule description, dans
  [`docs/algorithms/FFT.md` § FFT Routing](docs/algorithms/FFT.md#fft-routing)**, à
  laquelle les autres pages renvoient au lieu de la répéter. Le corpus racontait un
  `smartMultiply` « à deux niveaux » valant pour tous les chemins ; il n'y a pas de
  bascule unique. Sur `"fast"`, `AdaptiveStrategy.ExecuteStep` teste `FK1.BitLen()` et
  choisit une implémentation de pas entière, ce qui rend le niveau 1 de `smartMultiply`
  inatteignable ; sur `"matrix"`, la garde est dans `smartMultiply`/`smartSquare` ; sur
  `"fft"`, le seuil n'est **pas lu**. D'où deux premiers `n` distincts au seuil par
  défaut de 500 000 bits — **1 440 422** sur `"fast"`, **1 768 788** sur `"matrix"` —
  arithmétique sur les longueurs en bits de Fibonacci, recoupée par un replay exact de
  la boucle matricielle, pas une mesure.
- **`estimateFFTThresholdForHeuristic` n'est pas « adaptatif »** : c'est un `switch` sur
  la détection SIMD (250 000 / 460 000 AVX-512 / 480 000 AVX2 / 500 000), sans
  chronomètre. Corrigé partout où le corpus promettait une mesure.
- **Diagrammes rendus visibles** : les onze figures `.mermaid` deviennent des `.md` à
  bloc clôturé — GitHub n'affiche pas un `.mermaid` autonome. Neuf étiquettes de
  `BIGFFT.md` contenaient un `\n` littéral que Mermaid ne coupe pas.
- **Duplications supprimées, source unique désignée** : la table de patterns d'`ARCH.md`
  §5 (14 entrées) et l'inventaire de `docs/architecture/patterns/design-patterns.md`
  (11) divergeaient sans se citer → une seule liste réconciliée, **17 patterns** et
  5 mécanismes. La figure du flux CLI passe inline dans
  [`ARCH.md` §6](docs/ARCH.md#6-data-flow-cli-input-to-final-result), au-dessus de sa
  légende, et `docs/architecture/flows/cli-flow.md` est **supprimé** pour qu'il n'en
  reste pas deux copies.
- **Chiffres faux corrigés** : le tableau `PERFORMANCE.md` à N=100M (48 s annoncés,
  566 ms mesurés) ; trois arêtes du graphe de dépendances (`cli → cli/completion`
  n'existe pas — c'est `app`), qui passe à **46** arêtes vérifiées une à une par le
  pipeline `go list` du relevé de validation ; « `bench-baseline.txt` est le seul
  artefact » dans cinq documents alors que `mem-baseline-2026-09.txt` existe.
- **Couverture chiffrée et datée** : `docs/TESTING.md` donne **96,6 %** des instructions
  (2026-09-04, `go1.27.0 windows/amd64`, 21 paquets) au lieu de refuser le chiffre. La
  directive A5-04 est **amendée, pas abandonnée** — daté n'est pas figé, et seul le
  plancher de 80 % est appliqué. La mesure a débusqué une affirmation qualitative
  fausse sur `cmd/generate-golden` (87,9 %, pas « far below »).
- **Fuzzing repositionné** : annoncé comme pilier, il ne tourne sur **aucun** gate
  (`grep fuzz` sur `scripts/` et le `Makefile` ne renvoie rien). Ce qui tourne
  vraiment — 63 entrées de seed rejouées en régression — est maintenant chiffré.

### ADR — annotations au point exact des affirmations périmées (2026-09-04)

Balayage des douze ADR à la recherche des affirmations au présent que le
document dément lui-même plus bas, ou que la source dément aujourd'hui. Forme
appliquée : bandeau en tête et correctif daté inséré à l'endroit de
l'affirmation, sans toucher au raisonnement d'époque ni au champ `Status` — la
même que celle posée sur l'ADR-0001 la veille. Chaque annotation a été vérifiée
avant d'être posée ; les affirmations encore vraies sont laissées intactes.

#### Docs

- **[ADR-0005](docs/adr/0005-gc-control-concurrent.md)** — le §Context et la
  mitigation des Risks laissaient un lecteur avec deux faits faux : la
  confirmation de la course sous `-race` serait à faire, et le détecteur
  indisponible ici (`CGO_ENABLED=0`, « Linux/WSL » requis). Or `go env
  CGO_ENABLED` retourne `1`, `gcc` (MinGW-w64) est sur le `PATH`,
  `scripts/check.ps1` sonde ces deux conditions pour activer `-race`, et la
  commande exacte de la mitigation a été rejouée sur cet hôte Windows sans
  course. La *Status note (2026-09-04)* qui l'établissait vivait ~90 lignes plus
  bas ; le fait est maintenant au point d'énonciation.
- **[ADR-0006](docs/adr/0006-fft-recursion-cancellation.md)**,
  **[ADR-0007](docs/adr/0007-pool-pointer-vs-value.md)**,
  **[ADR-0003](docs/adr/0003-globals-vs-context.md)** — huit renvois d'échéance
  vers « la migration `FFTContext` » (report de l'annulation fine, gain
  zéro-alloc des pools, résorption des globaux) pointent un code supprimé de
  l'arbre le 2026-07-11 (commit `23ab593`) et une migration WONT-FIX
  ([ADR-0004 §B1](docs/adr/0004-backlog-decisions.md)). Les décisions tiennent ;
  ce qui est annoté, c'est que ces reports **n'ont plus d'échéance**.
  Au passage : `fourierRecursiveCtx`, encore nommé au présent par le §Context de
  l'ADR-0006, n'existe plus.
- **[ADR-0004 §B5](docs/adr/0004-backlog-decisions.md)** — l'« action concrète »
  annonce F(100k)/F(500k)/F(1M) ajoutés au golden ; le corpus réel est
  F(50000)/F(100000)/F(200000) (recompté sur
  `internal/fibonacci/testdata/fibonacci_golden.json`), ce que la *Status note
  (2026-06-10)* disait 25 lignes plus bas.
- **[ADR-0009](docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md)** —
  les Consequences donnent le multiplicateur d'arène pour ×15 et le disent
  documenté dans `CLAUDE.md` ; il est à **×10** depuis l'addendum du 2026-07-07
  (`arenaTotalWords` retourne `wordsPerInt * 10`) et `CLAUDE.md` a été retiré du
  dépôt le 2026-07-31.

### Audit de sur-ingénierie 2026-09-03 (ponytail)

Passe repo entier après l'audit exhaustif : ce qui reste à supprimer, replier
ou remplacer par la bibliothèque standard, plus un correctif et une
optimisation trouvés en chemin. Décisions et candidats écartés :
[ADR-0011](docs/adr/0011-audit-2026-09-ponytail.md). Gate : build / vet /
`go test ./...` verts, `golangci-lint` à zéro, `benchstat` A/B en double ordre
sur `BenchmarkFibonacci/(FastDoubling|FFTBased)/1M`.

#### Fixed

- **`go build -tags gmp` ne compilait plus** : `calculator_gmp.go` appelait
  encore `progress.CalcTotalWork`, `progress.PrecomputePowers4` et l'ancienne
  signature à sept paramètres de `ReportStepProgress`, supprimées par L-01.
  Aucun gate ne l'exécute sur cet hôte (pas de `libgmp`), le fichier est aligné
  sur la signature courante sans pouvoir être compilé ici.

#### Performance

- **`--details` payait une seconde conversion décimale complète** pour la
  ligne « Scientific notation » : `fmt.Sprintf("%.6e", big.Float.SetInt(x))`
  matérialise l'entier entier pour le convertir (mesuré : 345 ms à F(10M), le
  même coût que `String()` que L-11 venait de dédupliquer, et `SetPrec(64)`
  n'y change rien). La notation est maintenant dérivée de la chaîne décimale
  déjà calculée, arrondi demi-pair identique à `%.6e`, épinglé par
  `TestScientificNotation_MatchesBigFloat`.

#### Removed / simplified (aucun changement de comportement observable)

- `app.ExitAction` (énumération miroir 1:1 des codes POSIX, aller-retour
  int → enum → int, existant pour encoder un « ne pas appeler `os.Exit` » sur
  `--version` indiscernable de `os.Exit(0)`) : `Application.Run` retourne le
  code POSIX, `main` fait `os.Exit(run(...))`.
- `orchestration.ProgressState` replié dans `ProgressAggregator` ;
  `cli.GenerateCompletion` (enveloppe pure) ; `cli.FormatQuietResult` ;
  `CLIResultPresenter.FormatDuration` / `TUIResultPresenter.FormatDuration`
  (hors interface, sans appelant) ; `tui.ProgressDoneMsg` (puits no-op) ;
  `tui.RingBuffer`/`NewRingBuffer` (alias « compatibilité » d'un paquet
  interne) ; `tui.spaces` et `cli.padSpaces` → `strings.Repeat` ;
  `errors.CalculationContext.ConfigExcerpt` + `sanitizeConfigExcerpt` (jamais
  renseigné en production) ; `config.ThresholdTuningProfile.MemoryLimitMultiplier`
  (miroir sans lecteur) ; `DefaultFactory.MustGet`/`Has` ; les loggers
  `registryLogger`/`taskLogger` figés à `zerolog.Nop()` ;
  `bigfft.allocUnsafe` ; `calibration.QuickCalibrate` et
  `generateQuickFFTThresholds` ; les quatre `get*PoolIndexLinear` et
  `config.validateEnvOverrides` déplacés dans les fichiers de test qui sont
  leurs seuls appelants.
- `config/env.go` : la table de 20 entrées × 7 lignes de boilerplate de
  parsing devient 20 lignes de `override(key, flags, champ, parse)` ;
  `parseBoolEnv` perd son paramètre `defaultVal` jamais lu ;
  `isFlagSet`/`isFlagSetAny` fusionnés.
- `calibration/runner.go` : les trois `findBest*Threshold` identiques deviennent
  un `findBest(calc, candidats, défaut, opts)`.
- `bigfft/fermat.go` : la queue de réduction modulo 2^n+1 dupliquée entre `Mul`
  et `Sqr` devient `reduce` (sentinelles de panic inchangées).
- `completion/bash.go` : quatre collecteurs remplacés par une passe sur le
  registre ; `escape.go` : cinq map-join identiques → `mapJoin`.
- `fibonacci.matrixStateOversized` : quatre prédicats « cyclo ≤ 4 » → une
  boucle ; `configureFFTCache` copie la config par défaut au lieu de la
  recopier champ par champ ; `ApplyAdaptiveThresholds` détecte le matériel une
  fois au lieu de trois.

### Audit exhaustif 2026-09

Audit de tout le code Go de production (rapport `audit.md`, 23 constats), exécuté
phase par phase — Claude Opus 5. Décisions structurantes et candidats rejetés sur
mesure : [ADR-0010](docs/adr/0010-audit-2026-09-decisions.md). Gate à chaque
commit : `go build` / `go vet` / `go test ./...` verts, `golangci-lint` à zéro,
`go test -race ./...` propre sur les 21 paquets, `benchstat` A/B en **double
ordre** pour tout changement du chemin chaud.

#### Changed (comportement observable)

- **Un seuil explicite l'emporte sur le profil de calibration** (M-03,
  [ADR-0010 D1](docs/adr/0010-audit-2026-09-decisions.md)). Un profil valide
  écrasait `--threshold`, `--fft-threshold` et `--strassen-threshold` sans
  condition et sans rien afficher : une valeur explicite était abandonnée en
  silence sur toute machine ayant déjà exécuté `--calibrate`. Le profil ne
  remplit désormais que les seuils laissés à l'outil. Une passe fraîche de
  `--calibrate` / `--auto-calibrate` reste hors de cette règle.
- **`-1` désactive un seuil** (H-02). `config.ThresholdDisabled` est accepté par
  la validation pour `--threshold` et `--fft-threshold` — pas pour
  `--strassen-threshold`, dont le consommateur lirait une valeur négative comme
  « toujours Strassen ». C'est la valeur que la calibration retient depuis
  FIB-02 quand le séquentiel gagne ; la refuser faisait jeter le profil calibré
  **en silence à chaque démarrage**, et `--auto-calibrate` le remplaçait par un
  défaut.
- **`--memory-limit` estime la mémoire de façon réaliste** (H-03). L'estimation
  était sous la consommation réelle d'un facteur 5 à 12 à tous les points
  mesurés. Une limite réglée d'après les chiffres d'une version antérieure sera
  désormais plus contraignante.
- `CurrentProfileVersion` 3 → 4 (M-01) : les profils écrits par l'ancienne
  recherche de crossover FFT sont re-mesurés au lieu d'être rejoués.

#### Added

- `--dynamic-thresholds` / `FIBCALC_DYNAMIC_THRESHOLDS` (M-04), **désactivé par
  défaut**. ADR-0001 avait conservé le gestionnaire de seuils dynamiques sur la
  foi d'un gain de 5-6 % à F(10M), mais aucun chemin de production ne l'activait :
  le gain n'était livré à personne. La mesure faite à travers le nouveau flag
  (`-count=8`) **ne le reproduit pas** — écarts CPU dans le bruit, +17,9 %
  d'allocations à F(1M) — d'où le défaut à `false`
  ([ADR-0001, note 2026-09-03](docs/adr/0001-dtm-decision.md)).
- Cinq artefacts de mesure dans `docs/audits/` : mémoire, cache FFT, memclr des
  pools, A/B du DTM, stabilité du micro-benchmark.

#### Fixed

- **tui** : le code de sortie d'un calcul terminé n'est plus écrasé par une
  annulation ultérieure (H-01). Un tableau de bord laissé ouvert au-delà de
  `--timeout` se fermait avec le code 2, et `q` après complétion pouvait sortir
  130 — de façon intermittente, sur un calcul réussi. `SIGINT` reçu par signal
  (stdin non-TTY) sort désormais 130 au lieu d'afficher « TUI error » et de
  sortir 1 (M-07).
- **calibration** : la recherche du crossover FFT ne compare plus des
  configurations exécutant le même code sous le seuil de `bigfft`, s'exécute
  séquentiellement au lieu de mesurer sa propre contention, exige une marge de
  10 % **et** la monotonicité, et gagne sa confiance depuis zéro au lieu d'un
  socle égal à la barre d'escalade — qui rendait le balayage complet
  inatteignable (M-01). Un agrégateur de progression par passe (L-07).
- **config** : `--memory-limit` malformé et `--last-digits` hors borne sont
  rejetés à l'analyse des arguments, sur tous les modes, au lieu des seuls
  chemins atteignant la vérification (M-02). `--help` avec `--machine`/`-q`
  n'émet plus de séquences ANSI (L-05) ; le balayage de `--version` s'arrête au
  terminateur `--` (L-04).
- **app** : une divergence entre algorithmes en mode `--quiet` est expliquée sur
  stderr au lieu de sortir 3 sans un mot ; le message de divergence se termine
  par un retour à la ligne (M-06).
- **bigfft** : la cache de transformées est bornée en **octets** et plus
  seulement en nombre d'entrées (M-08) ; les `acquire*` ne zéroïsent plus la
  totalité du seau de pool mais la seule portion demandée (M-05).
- **progress** : la mise à jour terminale (1.0) n'est plus abandonnée quand le
  canal est plein, ce qui faisait rapporter un calcul réussi comme interrompu
  (L-03).
- **cli** : la conversion décimale du résultat est faite une fois au lieu de
  jusqu'à quatre (L-11) — plusieurs secondes à F(100M).

#### Removed

- `cli.displayResultWithConfig`, `cli.displayMemoryStats`,
  `format.formatProgressBarWithETA`,
  `orchestration.ProgressAggregator.calculatorCount` (L-02).
- `progress.CalcTotalWork`, `progress.PrecomputePowers4`, la table `powersOf4` et
  les paramètres `totalWork`/`workDone`/`powers` de `ReportStepProgress` (L-01) :
  depuis A-10 le ratio est calculé en forme close et ces valeurs alimentaient un
  total que les deux appelants réassignaient sans jamais le lire.
- Le paramètre `tempAllocator` de `fourierRecursiveUnified` (L-06), seulement
  transporté à travers la récursion sans jamais y allouer quoi que ce soit.
- **Conservés après vérification** comme oracles de test, contre la
  recommandation initiale : `memory.CalculationArena.AllocBigInt`/`UsedWords`,
  `threshold.MetricsBuffer.writtenCount`, `memory.GCController.setLogger`,
  l'alias `"ps"` — voir [ADR-0010 R2](docs/adr/0010-audit-2026-09-decisions.md).

#### Build

- **`golangci-lint` migré en v2 et le lint devient un gate dur** (GATE-01). Le
  binaire épinglé v1.64.8 ne peut pas analyser le module sous go1.27 (`export
  data version 4`), et les deux scripts traitaient le lint comme consultatif :
  ils affichaient l'échec puis `Overall: PASS`. Pendant une période inconnue,
  seul `go vet` tournait réellement. Un binaire **absent** échoue désormais aussi.
- `check.ps1` active `-race` quand l'hôte a CGO et un compilateur C
  ([ADR-0010 D4](docs/adr/0010-audit-2026-09-decisions.md)) : l'en-tête
  affirmait qu'un hôte Windows ne pouvait pas exécuter le détecteur, ce qui
  décrivait une installation et non la plate-forme.

### Lint, gosec et documentation à zéro défaut ; purge du dashboard (2026-07-31 → 2026-08-09)

Trois vagues restées hors de ce fichier jusqu'au 2026-09-04, reconstituées
depuis l'historique git. Elles précèdent l'audit 2026-09 ci-dessus.

#### Build

- **`golangci-lint`, `gosec` et `gofmt` portés à zéro** (commit `c70a495`,
  2026-08-07) : cinq passes bâtisseur/critique sur toute la source Go, les
  documents Markdown et les diagrammes Mermaid. Mesuré à ce moment-là —
  `golangci-lint run ./...` 152 → 0, `gosec ./...` 19 → 0, `gofmt -l .` 1 → 0 —
  **sans desserrer l'outillage** : `.golangci.yml` n'a changé qu'en commentaires
  (aucune exclusion élargie, aucun seuil déplacé, aucune règle ajoutée ni
  retirée). Les `#nosec` tombent de 22 à 13 parce que des sites de suppression
  ont été **retirés** plutôt qu'annotés : conversions supprimées là où Go accepte
  déjà un décalage signé, et un vrai garde de borne ajouté dans
  `internal/bigfft/fft.go:valueSize` (`panic` si `k` dépasse
  `len(fftSizeThreshold)`), après quoi `gosec` accepte la conversion sans
  annotation. Recompté le 2026-09-04 : **13 `#nosec`** subsistent. Les comptes
  de linters ne sont **pas** réexécutés — le gate courant est golangci-lint v2
  (GATE-01 ci-dessus), pas le v1.64.8 de cette passe.

#### Added

- Trois tests, chacun prouvé mordant — il échoue si l'on mute le code qu'il
  couvre (`c70a495`) : bornes de `bigfft.valueSize` (un sous-test de chaque côté de la
  limite), régime permanent d'allocation de `poolAllocator.allocFermatSlice` —
  le paquet ne mesurait aucune allocation sur son allocateur de production — et
  le profil de calibration en cache écrasant les flags CLI explicites. Ce
  dernier épinglait un comportement alors documenté comme délibéré ; il a été
  **renversé depuis** par [ADR-0010 D1](docs/adr/0010-audit-2026-09-decisions.md).

#### Removed

- **`CLAUDE.md`** (commit `869bd6a`, 2026-07-31) — les 214 lignes de directives
  que citaient les ADR 0001 (« directive 1 »), 0003 (« directive 4 »), 0004
  (statut immuable du golden) et 0009 (invariants `bigfft/pool.go`, ×15
  d'arène). Chacun de ces ADR porte depuis une note de statut marquant le renvoi
  comme citation historique ; `CONTRIBUTING.md` est la source de vérité du
  processus, et les invariants concernés vivent dans les doc-comments Go.
- **Dashboard de graphe de connaissances** (commit `408a0c9`, 2026-08-09) —
  `docs/dashboard/` (bundle Vite statique et son `knowledge-graph.json` de
  52 155 lignes), sa publication GitHub Pages, la section de republication de
  `docs/BUILD.md` (67 lignes) et les liens qui pointaient dessus depuis les
  documents. La veille, `191aac7` avait réparé le chemin de base des assets — le
  renommage du dépôt `FibGo` → `Fibonacci` avait cassé les URL Pages, qui ne
  suivent pas les renommages, contrairement aux URL de module et de clone — puis
  l'artefact a été abandonné plutôt que maintenu. `.gitignore`, `.gitattributes`
  et la cible `make stats` perdent leurs exclusions `docs/dashboard/`. L'entrée
  4.0.0 qui l'annonçait est annotée en conséquence.

#### Docs

- Toutes les références `fichier:ligne` vers la source Go remplacées par des
  **ancres de symbole** (121 → 3, les trois restantes étant des sorties de
  compilateur citées) : un refactor ne peut plus les faire pourrir en silence
  (`c70a495`). C'est la passe qui a produit les notes de statut datées
  2026-08-07 des ADR 0003, 0004, 0005, 0006 et 0009, ainsi que les recomptes
  datés du même jour dans les ADR 0001, 0002 et 0007.
- Commentaires et textes d'aide réalignés sur le code (`191aac7`, 2026-08-09) :
  `--no-color` n'existe pas — `internal/ui` est initialisé depuis
  `Config.Quiet || Config.MachineOutput`, et son test `NO_COLOR` utilise
  `LookupEnv`, donc une valeur vide désactive aussi les couleurs, un cran plus
  strict que no-color.org et épinglé par test ; `-memory-limit` avorte sur une
  erreur de configuration au lieu d'avertir ; `MicroBenchTimeout` citait un flag
  `--quick-calibrate` inexistant.
- Resynchronisation d'ensemble de `docs/` sur le code (`07fb2ce`, 2026-08-09 ;
  `b7577a8`, 2026-09-03).

### Vague post-v4.0.0 — audit Fable5 (2026-07-07 → 2026-07-11)

Travail livré après le tag `v4.0.0` et avant les vagues ci-dessus ; renseigné
au commit `b7190c0`. Titre ajouté le 2026-09-04 : ces cinq sections
flottaient sans en-tête de vague et se lisaient comme la suite de l'audit
précédent.

#### Changed

- **Multiplicateur d'arène ×15 → ×10** (`acquireSizingForN`, `arenaTotalWords`) :
  adopté après balayage complet {12, 10, 8, 6} sur la machine de référence Intel
  (≈ −16 % B/op FFT 10M order-stable, CPU dans le bruit) — voir
  [addendum ADR-0009 R4](docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md).
  Ceci remplace la conclusion « ×15 = charge utile intentionnelle » de la section
  Rejected de 4.0.0, vraie sur le Ryzen d'origine seulement (valeur
  microarchitecture-dépendante). Profil PGO (`cmd/fibcalc/default.pgo`) et
  baseline benchstat (`docs/audits/bench-baseline.txt`) régénérés (2026-07-07).
- `AnalyzeComparisonResults` écrit désormais les statuts d'échec et diagnostics
  sur un writer d'erreur dédié (stderr côté CLI) ; la table de comparaison reste
  sur stdout. Codes de sortie inchangés (audit Fable5 ERR-02).

#### Added

- Gate GMP dans `scripts/check.sh` (étape 3b) : build + vet + test
  `-tags gmp -race`, dur quand les headers libgmp sont présents, SKIP sinon
  (2026-07-07).
- `FastDoublingMod` prend un `context.Context` et le re-vérifie à chaque
  itération de doublement : `--last-digits` honore désormais `-timeout` et
  Ctrl-C avec un dépassement borné à une itération (audit Fable5 ERR-03).

#### Removed

- **API opt-in `FFTContext`** (`internal/bigfft/context.go`,
  `fft_recursion_ctx.go` : `NewFFTContext`, `Mul/MulTo/Sqr/SqrToWithContext`,
  `fourierRecursiveCtx` et leur plomberie, ~572 LOC prod + ~530 LOC tests) :
  zéro appelant de production, construite pour la migration classée WONT-FIX
  par ADR-0004 §B1. Décision mainteneur (audit Fable5 DEAD-01, addendum
  ADR-0004 §B1) ; récupérable de l'historique git si la migration renaît.
- **Code mort et surface test-only** (vagues mineures audit Fable5) :
  `internal/parallel` (errgroup + struct `parallel3Result` sur le hot path,
  DEAD-04), `internal/metrics/system` (inliné dans tui, DEAD-05),
  `internal/fibonacci/fibonaccitest` (stub absorbé par son unique test
  appelant, DEAD-06), `getVersionInfo`/`VersionData` (DEAD-03),
  `AsProgressCallback` (DEAD-07), `GCStats`/`stats()` (DEAD-11), alias
  `orchestration.Default*Threshold` (ARCH-04), `threshold.setLogger` (dé-exporté
  puis supprimé, sans appelant) ; dé-exports :
  `threshold.{getThresholds,getFFTThreshold,getParallelThreshold,getStats,reset}`
  + `thresholdStats` (DEAD-08), `bigfft.allocUnsafe` (DEAD-10),
  `ui.setCurrentTheme` (DEAD-13).

#### Fixed

- `.gitattributes` épingle `*.sh` en LF (checkout CRLF cassait `check.sh` sous
  WSL avec `core.autocrlf=true`) (2026-07-07).
- Deux use-after-release dans les tests de pool de `internal/fibonacci`
  (`TestStateBump_FollowsArenaDrop`, sous-cas nominal de
  `TestReleaseState_OverLimit_AliasesCleared`) : l'état était publié dans le
  `statePool` partagé puis relu — re-correction des fixes de vague annulés par
  la restauration `6da3f3b` (audit Fable5 CONC-01/02).
- `WriteResultToFile` remonte désormais les erreurs d'écriture et de `Close` :
  sur disque plein, le CLI n'affiche plus « Result saved » avec exit 0 (audit
  Fable5 ERR-01).
- Erreurs de calcul et de budget mémoire écrites sur stdout au lieu de stderr
  (audit Fable5 ERR-02).
- `-calibrate` honore désormais `--calibration-profile` (audit Fable5 CAL-01) ;
  l'échec d'`--auto-calibrate` émet un avertissement au lieu d'un repli muet
  (ERR-05) ; l'erreur de `p.Run()` TUI est rapportée sur stderr (ERR-04) ;
  `-version`/`-h` listés dans l'aide (ERR-06) ; le mode comparaison rapporte la
  cause racine plutôt qu'une annulation de frère (ERR-07) ; en mode
  comparaison tous en échec, le code de sortie reflète la classe d'erreur
  réelle.
- Outillage : `.gitattributes` épingle tout le texte en LF (BUILD-02, fin des
  faux modifiés WSL/Windows) ; plancher de couverture single-source via
  `check.sh --coverage-only` (BUILD-03) ; golangci-lint épinglé v1.64.8
  (BUILD-04) ; `golang.org/x/sys` v0.47.0, govulncheck zéro vuln (SEC-02).
- Tests durcis : invariant E1-R4 épinglé par assertion de pointeur
  (mutation-validé, TEST-01) ; corpus golden épinglé (TEST-04) ;
  `FreshTimeoutBudget` insensible au stall (TEST-03) ; branches d'échec
  calibration assertées (TEST-02) ; 5e règle d'architecture
  config ↛ {fibonacci, bigfft} (ARCH-02).

#### Docs

- Exemples migrés de l'API supprimée `GlobalFactory`/`RegisterCalculator` vers
  `NewDefaultFactory` (7 documents) ; `BIGFFT.md` purgé des artefacts supprimés
  (`scan.go`, `fftState`, split arith) ; `dependency-graph.mermaid` resynchronisé
  avec le graphe d'imports réel (audit Fable5 DOCS-03/04, ARCH-01).

## [4.0.0] - 2026-07-07

> Note de versionnage : les tags `v2.x`/`v3.0.0` (2026-04-18) n'ont jamais reçu
> d'entrée de version dédiée dans ce fichier ; cette entrée 4.0.0 regroupe donc
> tout le travail livré depuis 1.0.0 (vagues d'audit 2026-04 → 2026-07). Bump
> majeur : codes de sortie CLI modifiés (timeout 2, SIGINT 130, divergence 3),
> nouveaux rejets de combinaisons de flags, exigence Go 1.26.

### Audit exhaustif 2026-07

Audit exhaustif de toute la base (rapport `audit.md`, purgé post-exécution au
commit `d10299b`) exécuté via son plan `auditPlan.md` (idem) en orchestration
multi-agents (modèle exécuteur
Sonnet, vérification adversariale par panels réfutateurs + gate manuel avant
chaque commit). Gate : `go build`/`go vet`/`go test ./...` verts, WSL `-race`
propre, couverture 95,2 % (plancher 80 %), golden intact, `benchstat` A/B sans
régression réelle sur le chemin critique (les écarts 1M mono-shot sont du bruit
thermique, prouvé par inversion d'ordre). Une recommandation (FIB-05) a été
**rejetée sur preuve de performance** — voir [ADR-0009](docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md).

#### Fixed

- **app — panic pointeur invalidé par le tri** : en mode comparaison avec `-o`,
  le meilleur résultat est copié avant `present()` (qui trie le slice en place),
  évitant un nil-deref dans `WriteResultToFile` (APP-01/M1).
- **app,tui — `--gc-control` inerte** : `GCMode` est câblé dans `Options` sur les
  deux chemins CLI et TUI (FIB-01/APP-02/M2).
- **cli/completion — flags fish manquants + valeurs bash erronées** : fish itère
  tout le registre (section « Other » catch-all) ; bash émet les valeurs propres
  de chaque flag ; garde `registre ⊆ script` étendue aux 4 shells (APP-03/APP-11/M3).
- **cli — data race sur `spinner.Suffix`** : `UpdateSuffix` fait Stop→write→Start
  (CONC-01/M4).
- **calibration — baseline non séquentielle + confiance gonflée** : candidat `-1`
  (réellement séquentiel via le garde `> 0`) ; confiance 0.0 sans mesure valide ;
  chemin de profil effectif affiché ; re-validation d'un profil forgé sur les
  deux chemins de confiance (SEC-01) (FIB-02/03/09/M5/M6).
- **bigfft — mémoire pool non initialisée + workers non attendus au panic** :
  `NTransform` utilise un slice zéroïsé ; les 4 sites parallèles attendent
  `wg.Wait()` inconditionnellement avant de re-propager un panic de la moitié
  synchrone (FFT-01/FFT-02/M7/M8).
- **memory — `ParseMemoryLimit` débordait** : multiplication saturante
  (FIB-04/SEC-02).
- **fibonacci — clamp cache + gate matriciel aligné sur `GOMAXPROCS(0)`**
  (FIB-07/FIB-08).
- **config — env `LAST_DIGITS`/`GC_CONTROL`, bool malformé bruyant, erreur typée**
  (APP-08/09/14).
- **tui — codes de sortie timeout/SIGINT (2/130), génération sur `IndicatorsMsg`,
  timeout par génération, rejet `--tui`+`--last-digits`/`--output`**
  (APP-04/06/05/07).
- **bigfft — release des buffers sur chemins d'erreur** (FFT-08/13).
- **app — erreurs de sauvegarde vers `ErrWriter`, borne `--last-digits`** (APP-16/SEC-03).
- **metrics — zero-padding des derniers chiffres corrigé** (APP-18).
- **gmp — build `-tags=gmp` réparé** : `globalFactory` déplacé dans
  `calculator_gmp.go` après la suppression de la fabrique globale.

#### Removed (code mort / sur-ingénierie, ~500 LOC)

- **ui** : `LightTheme`, `OrangeTheme`, `SetTheme` (inatteignables) (OVR-02).
- **tui** : chart braille mort (`RenderBrailleChart`/`brailleDots`/`plotBrailleValue`),
  paramètre `progress` ignoré d'`AddDataPoint` (OVR-09/APP-15).
- **errors** : `TimeoutError`, `ValidationError`, `WrapError`, `IsContextError` (OVR-07).
- **fibonacci/threshold** : `preSizeBigInt` dupliqué, wrappers DTM legacy +
  constructeur jumeau, `AcquireState`, `ShouldParallelizeMultiplication`,
  `setOrReturn`, `GlobalFactory`/`RegisterCalculator`, `MicroBenchPerTestTimeout`
  (OVR-03/04/05/06/FIB-10).
- **bigfft** : `scan.go` (OVR-01), machinerie `fftState`/`fftStatePool` (FFT-05),
  fusion `arith_amd64.go`+`arith_generic.go`→`arith.go` (FFT-06), alias
  `computeKey` (FFT-12) — cluster oracle **conservé** et documenté (OVR-10, ADR-0009).
- Exports test-only dé-exportés (OVR-12), `HexDisplayEdges`, champ `Indicators.Live`.

#### Changed

- **format→orchestration** : `ProgressState` déplacé ; 4ᵉ arrow interdit
  `orchestration → format` dans `TestArchitectureLayering` (APP-10).
- **Dockerfile** : `CGO_ENABLED=0` sans apt (toolchain CGO/libgmp mort retiré) (TOOL-03).
- **gate** : `make check` délègue à `scripts/check.sh` ; test+couverture fusionnés
  en une passe (TOOL-04/05). `docs/audits/bench-baseline.txt` régénérée et
  committée (M9/DOC-01/TOOL-01).
- **.golangci.yml** : blocs G304 morts + `dupl` retirés (TOOL-02).

#### Rejected

- **FIB-05 — réduction du multiplicateur d'arène ×15** : tentée puis abandonnée,
  régression benchstat mesurée (+18 % à +34 % sur F(10M), alloc-neutre). Le ×15
  est charge utile intentionnelle. Détail : [ADR-0009](docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md).

#### Docs

- Purge `cpu_amd64.go` (→ `internal/config/hardware.go`) et `tui/component` des
  docs ; doc-comments bigfft/config/parallel corrigés ; CLAUDE.md synchronisé
  (invariants Phases 1-5, gardiens, décision FIB-05). `govulncheck` (recompilé
  go1.26) : 0 vulnérabilité atteignable.

### Audit Go exhaustif (2026-06-24)

Revue Go exhaustive et vérifiée (Claude Opus 4.8, orchestration multi-agents, vérification
adversariale de chaque trouvaille moyenne/haute). Gate : `go build` / `go vet` / `go test ./...`
verts, `gofmt` propre, couverture 95,0 % (plancher 80 %), aucune nouvelle alerte `golangci-lint`
introduite. Chemin critique T1.1 validé sans régression (`benchstat` A/B, cas 1M-mots p=0,72).
Détail complet et déviations assumées : voir les entrées ci-dessous (le
document de plan `AuditPlan.md` associé à cette passe a depuis été supprimé
du dépôt).

#### Fixed

- **bigfft — panic de récursion FFT parallèle** (`fft_recursion.go`, `fft_recursion_ctx.go`) : les
  goroutines async capturent désormais les panics worker (`panicCh` + re-panic après `wg.Wait()`)
  au lieu de crasher le process sur une goroutine nue (ADR-0002). Gardé par
  `TestFourierRecursiveAsyncPanicPropagates` / `...CtxAsyncPanicPropagates`.
- **app — `--algo all --quiet` masquait une divergence** : le mode quiet vérifie la cohérence
  inter-algorithmes et renvoie `ExitErrorMismatch` (3) au lieu d'un résultat faux avec exit 0
  (helper partagé `orchestration.HasResultMismatch`).
- **tui — corruption d'état après *Restart*** : `ProgressMsg`/`ComparisonResultsMsg`/`FinalResultMsg`/
  `ErrorMsg` portent une `Generation` ; les messages d'une génération obsolète sont ignorés.
- **memory — restauration de `GOMEMLIMIT`** : `GCController.End()` restaure la limite mémoire
  d'origine au lieu de la remettre à « illimité ».
- **errors — troncature UTF-8** : `sanitizeConfigExcerpt` coupe sur une frontière de rune.
- **cli/completion** : 6 flags manquants ajoutés au registre (test de sync contre `config.FlagNames`) ;
  escaper dédié zsh `_arguments` neutralisant `:` `[` `]`.
- **orchestration** : un ensemble de résultats vide renvoie un code d'échec (plus d'exit 0 silencieux).
- **cmd** : erreurs de configuration → `ExitErrorConfig` (4) ; le générateur golden remonte l'erreur
  de `Close()` et échoue vite hors de la racine du module.
- **modular** : suppression d'une branche de correction de modulo négatif inatteignable (Mod euclidien).

#### Removed (code mort)

- Sous-système `internal/bigfft/cpu_amd64.go` (détection CPU sans consommateur de production, doublon
  de la détection de `internal/config`) et ses tests dédiés.
- `internal/tui/component` (commit `b87a342`) : package ne contenant qu'un `doc.go` avec une
  interface `Component` jamais implémentée ni importée (placeholder de refactor jamais réalisé) ;
  zéro importateur confirmé par `go list`.
- 5 helpers `getEnv*` (`config/env.go`), `NewMatrixFrameworkWithSquareFunc`, setter `SetTaskLogger`,
  déclaration `go:linkname mulAddVWW` — tous sans appelant de production.

#### Changed

- `findHighestBit` → `bits.Len64` (backend `gmp`).
- `threshold.ShouldAdjust` : un seul snapshot du buffer de métriques par ajustement (un lock + une
  copie en moins).
- `calibration` : annulation de contexte honorée avant le warm-up multiply.
- Renommage `Claude.md` → `CLAUDE.md` (découvrabilité Claude Code sous système de fichiers sensible à la casse).

#### Docs

- README : bannière d'audit 2026-06-24 ; plancher de couverture délié (directive A5-04).
- `bigfft/doc.go` (claims SIMD/CPU obsolètes), `config/doc.go` (dépendance `internal/ui`),
  `BIGFFT.md` (recomptage, retrait de `cpu_amd64.go`) ; hash de provenance du dashboard réconcilié
  sur l'artefact généré (`f4d3a7f`).

### Audit loop (2026-06-10)

Performance and coverage audit loop (multi-agent workflow, branch
`refactor/audit-loop-2026-06`). Benchmark figures below: Windows 11,
Intel Core Ultra 9 275HX (24 threads), Go 1.26.4, `benchstat` n=6 —
cumulative results and rejected candidates are summarised below. Full
`-race` run validated under WSL (go1.26.0 linux/amd64). The non-regression
baseline is regenerated on demand via `make bench-baseline`.

#### Housekeeping

- **Purge des artefacts d'audit** — suppression de `promptAudit.md`, du contenu
  du répertoire `docs/audits/` (rapports et baselines datées, régénérables via
  `make bench-baseline` / `BenchmarkFibonacciDTM`) et de
  `docs/external-reviews/`, ainsi que des snapshots de travail non suivis à la
  racine (logs, profils, `*.out`, `*.test`, `ruvector.db`). Les références
  documentaires correspondantes ont été redirigées vers ce CHANGELOG.
  **Précision (recomptée le 2026-08-07)** : le répertoire lui-même n'a pas
  disparu. `docs/audits/bench-baseline.txt` est le seul fichier qui subsiste, il
  est suivi par git, et la même entrée 4.0.0 le cite comme vivant plus haut
  (« `docs/audits/bench-baseline.txt` régénérée et committée », TOOL-01) comme
  plus bas (gate de perf à 5 %). Il a été le seul artefact de mesure du dépôt
  jusqu'à l'audit 2026-09, qui en a ajouté cinq (recompté le 2026-09-04 :
  `docs/audits/` contient six fichiers).

#### Performance

- **Per-calculator state+arena cache** (`fa13bfd`) — the GC disable/re-enable
  pattern forces a collection after every calculation ≥ 1M, which purges
  `sync.Pool`: `statePool` never retained the arena between calls (~46 % of
  allocations at F(10M) were arena recreation; mem profile 3.89 GB / ~155 ops).
  A GC-immune single-state slot per `FastDoublingCalculator` instance
  (`cachedState`, `atomic.Pointer`) with `sync.Pool` fallback now retains it,
  bounded by `maxCachedArenaWords` (4M words, ~32 MB); the single teardown
  path is preserved (`finalizeStateReleaseTo`, order checkLimit →
  clearStateAliases → sink, over-limit states never reach the sink).
  benchstat (commit message, n=6, p=0.002): FastDoubling/10M
  33.30 ms → 29.22 ms (−12.3 %, B/op −45.4 %), MatrixExp/10M −25.3 %,
  FFTBased/10M −10.2 %, DTM Off/On 10M −16.8 %/−16.3 %, geomean sec/op
  −7.96 %. 5 guard tests added (`state_cache_test.go`).
- **FFT bump scratch acquired once per calculation** (`7999c39`, implements
  F-012 from the 2026-05-29 audit) — the forward-transform `BumpAllocator`
  was acquired/released at every doubling step and regrown almost every
  iteration (~25 % of the residual allocations after the arena fix). It is
  now sized for the final step (`s.fftBumpCapWords`), carried by the
  `CalculationState`, and `Reset()` between steps; retention follows the
  arena anti-bloat policy. benchstat (commit message, n=6): geomean sec/op
  −4.42 %, DTM Off/On 10M −6.9 %/−6.7 % (p=0.002), fast-doubling B/op −46 %
  (13.57 → 7.25 Mi), no regression ≥ 5 %. +3 bump guard tests.
- **Cumulative effect** (2026-06-10, the two commits above vs the same-day
  `make bench-baseline`) — geomean sec/op **−12.0 %** vs that baseline;
  FastDoubling/10M 33.30 ms → 28.20 ms (−15.3 %); B/op ~**−70 %** cumulative
  at 10M (−61 % at 1M). No significant sec/op regression.

#### Fixed

- **threshold — data race in the dynamic threshold manager** (`a2e4eee`) —
  the first full `-race` pass of the module (WSL) caught a real race:
  `MetricsBuffer.Record` (write, via `RecordIteration`) vs
  `MetricsBuffer.Count` (read, via `GetStats`). All `MetricsBuffer` accesses
  now go through the manager's existing mutex (`snapshotMetrics` copies under
  lock, analysis outside); thresholds/counters stay atomic and the A2-04
  package-level knobs are untouched. Targeted 10M benchmarks neutral
  (p>0.05).
- **TUI keymap** (`7b97d48`) — the help label of the `r` key said "Reset"
  while `footer.go` and the former TUI guide (retired in v6.0.0) say "Restart"; label aligned on
  "Restart".

#### Added

- **Benchmark output hygiene** (`4e34b82`) — `internal/fibonacci` tests gain
  a `TestMain` (`testmain_test.go`) aligning the global zerolog level on
  `InfoLevel` (the production level set by `app.New`); trace-level JSON log
  lines no longer interleave with benchmark result lines, which had made the
  bench output unparseable by `benchstat` (45+ parse errors eliminated).
- **Test repair** (`9cad06e`) — `TestSetTransformCacheConfig` built malformed
  `PolValues` that the A-05 shape guard silently rejected; the test only
  passed through global-cache pollution from neighbouring parallel tests and
  failed deterministically in isolation. Fixed with a conformant mock
  (coefficients of N+1 words) and `t.Parallel` removed from the two subtests
  mutating the global singleton.
- **Coverage wave (Phase 2)** — total coverage 88.9 % → **95.0 %** across
  9 commits (`c306344`..`d549da4`; Phase 2 close `83e3404`): bigfft
  85.3 → 95.9 %, tui 87.8 → 97.3 %, memory 87.9 → 99.1 %, orchestration
  88.0 → 99.1 %, app 88.6 → 94.9 %, config 88.6 → 99.6 %, errors
  89.2 → 100 %, cmd/fibcalc 75.0 → 91.7 %, cmd/generate-golden
  28.6 → 88.6 %. Unreachable paths are documented as exceptions; the golden
  corpus is untouched.

#### Docs

- **Rejected optimization candidates** (`cfb4ff2`, Phase 1 close) — documented
  with evidence: `fermat.Shift` `shlVU` guard refuted by reading `math/big`;
  forward-transform parallelization set aside. The dated benchmark baseline
  that backed them (`docs/audits/bench-audit-loop-2026-06.md`) was purged in the
  Housekeeping wave above; `docs/audits/bench-baseline.txt` survived that purge
  and is still the tracked reference. Regenerate the deleted report via
  `make bench-baseline`.
- **`internal/cli/completion`** (`ed6c334`) — dedicated `doc.go` per project
  convention (package comment moved out of `registry.go`, enriched with the
  shell-escaping note).

### Refactoring audit (2026-06-09)

Audit de refactorisation exhaustif (exploration multi-agents, vérification
par grep/tests avant chaque modification, branche
`refactor/audit-deepening-2026-06`). Les candidats rejetés après
vérification sont matérialisés dans ADR-0008.

#### Performance

- **bigfft** — Les K produits de coefficients fermat des phases pointwise
  (`PolValues.Mul`/`Sqr`) et les butterflies de `executeReconstruction`
  sont désormais répartis sur les cœurs pour les grandes transformées
  (gate 64k mots ; sémaphore FFT global, acquisition non bloquante,
  scratch pool par worker — le bump allocator reste mono-goroutine).
  Mesuré (médianes appariées, hôte 24 threads, 2026-06-09 — chiffres
  antérieurs aux optimisations `fa13bfd`/`7999c39` du 2026-06-10 ci-dessus) :
  **−14 % à −35 %** sur F(10M) selon l'algorithme (FastDoubling −27,6 %,
  FFTBased −22,9 %, MatrixExp −14,0 %, DTM Off/On −34,8 %/−24,6 %),
  **−46 %** sur le calcul seul de F(100M)
  (0,379 s → 0,204 s). Aucune régression à F(1M) ; chemin séquentiel
  strictement préservé sous le gate. Détails :
  `docs/audits/bench-parallel-pointwise-2026-06.md`. Les panics de
  workers sont re-propagées dans la goroutine appelante (politique
  ADR-0002 inchangée) — gardé par `TestPointwiseWorkerPanicPropagates`
  et `TestPointwiseParallelMatchesSequential`.

#### Fixed

- **A-05** — `bigfft.TransformCache.putByKey` rejette désormais les
  `PolValues` dont les coefficients ne font pas exactement `n+1` mots
  (une entrée malformée était silencieusement tronquée par `copy`,
  servant ensuite une transformée corrompue). Fix porté depuis le tag
  `archive/vague-A-bigfft-concurrency` ; garde
  `TestPutByKeyRejectsMalformedShape`.
- **ADR-0002** — Les 4 variantes `*WithContext` de `bigfft` convertissaient
  TOUTES les panics en erreur, y compris les sentinelles post-condition de
  `fermat.go` qui doivent se propager. La politique de panic est extraite
  dans un helper unique (`fermatPanicToError`) partagé par les 8 points
  d'entrée publics.
- **A2-04** — Le câblage documenté `config.DefaultThresholdTuning →
  threshold.SetTuning` n'était exécuté nulle part (zéro appelant de
  production). Réalisé dans `app.New` derrière un `sync.Once` ;
  comportement inchangé aujourd'hui (valeurs identiques), canal de dérive
  fermé.

#### Changed

- **API interne** — Suppression de la surface morte vérifiée :
  `metrics.MemoryCollector`/`MemorySnapshot` (module entier sans
  consommateur), stubs pass-through `calibration.EstimateOptimal*`,
  dé-export de `config.estimate*ThresholdForHeuristic` (×3).
  `CalibrationN` déménage de `fibonacci/constants.go` vers
  `internal/calibration` (son seul domaine consommateur).
- **fibonacci** — Les heuristiques grow/shrink du cache FFT sont extraites
  en fonction pure `decideCacheTuning`, testée unitairement ; le seam
  `CacheStrategy` est conservé (deux adapters — cf. ADR-0008 R3).

#### Added

- **Couverture** — `TestMatrixExponentiation_FFTPathIsolation` (le chemin
  matrix × FFT n'était exercé par aucun test aux seuils par défaut),
  `TestDecideCacheTuning`, `TestFormatBytes`, bornes e2e `--last-digits`
  et contrat e2e des overrides d'environnement `FIBCALC_*`,
  `TestWireThresholdTuning`.

#### Docs

- **ADR-0008** — Sept candidats de refactorisation rejetés après
  vérification (ColorProvider, executeTasks, seam CacheStrategy,
  observers progress, exports bigfft, TestFactory, knobs threshold),
  avec preuves, pour que les audits futurs ne les re-suggèrent pas.

### Audit exactness pass (2026-05-29)

Audit de suivi (23 constats `F-NN`, rapport archivé
`docs/audits/audit-2026-05-29.md`) ciblant correctness fine, durcissement
sécurité et angles morts de couverture. 12 constats corrigés ; le reste différé
ou report-only.

#### Security

- **F-014** — Les 4 générateurs de complétion shell (bash/zsh/fish/powershell)
  échappent désormais `f.Help` et `f.Values` vers le shell (durcissement
  injection ; helpers `escape*` dans `internal/cli/completion/escape.go`).

#### Fixed

- **F-016** — `bigfft.FromDecimalString` rejette désormais une entrée décimale
  malformée (`SetString` tronquait silencieusement) ; le contrat `""` → 0 est
  préservé.
- **F-022** — `internal/errors` : la constante locale `max` (shadowing du builtin)
  renommée `maxLen`.

#### Added

- **Couverture** — Nouveaux tests de garde : F-001 (correction DTM-on de
  `FastDoubling`), F-006 (branche oversize de `releaseMatrixState`), F-007
  (seam `threshold.SetTuning`), F-008 (fallback d'épuisement d'arène
  `preSizeBigInt`).

#### Docs

- **F-015** — Commentaire d'identité erroné corrigé dans `executeDoublingStepFFT`.
- Corrections d'exactitude `CLAUDE.md` / baseline (versions, comptes, renvois)
  alignées sur le code réel.

### Audit remediation (May 2026)

Remédiation des 45 constats de l'audit multi-agents (rapports d'audit archivés
en historique git ; plan et décisions consolidés dans les ADR 0005-0007 + ce
changelog). Chaque constat est soit corrigé, soit
acté comme décision documentée. Nouveaux ADR : 0005 (GC concurrent), 0006
(annulation FFT), 0007 (SA6002 pool).

#### Fixed

- **A2-01 (CRITIQUE)** — Contrôle GC *concurrency-safe* : refcount package-level
  (`gc_control.go`). En mode `--algo all`, seul le 1ᵉʳ `Begin` actif désactive le
  GC / mémorise le vrai `GOGC`, seul le dernier `End` restaure et lève la limite
  mémoire. Invariant `WithGC` panic-safe préservé (ADR-0005).
- **A2-02 (MAJEUR)** — `TransformCache.logger` → `atomic.Pointer[zerolog.Logger]`
  (écriture `SetCacheLogger` / lecture hot path `logPeriodicStats`).
- **A5-01 (MAJEUR)** — Flaky `TestSaveProfile` sous Windows : `renameAtomic`
  backoff exponentiel borné (10→40 tentatives) + tolérance de l'erreur de partage
  côté écrivain dans le test.
- **A1-04 / A1-05 (MINEUR)** — Arithmétique saturante (`EstimateMemoryUsage`) et
  clamp float→int + ×15 (`AcquireStateForN` / `NewCalculationArena`) contre les
  débordements à `n` non borné.
- **A2-05 (MINEUR)** — `releaseFFTState` relâche les buffers `tmp/tmp2` au-delà de
  `maxPooledFFTTmpCap` (anti-rétention de pic).
- **A3-03 (MINEUR)** — `FFTOnlyStrategy.Multiply/Square` écrivent dans `z` via
  `bigfft.MulTo/SqrTo` (suppression alloc neuve + copie O(n)).
- **Correctness/tests** — A1-01 (cross-val régime FFT F(1M) + oracle
  `FastDoublingMod`), A1-02 (cross-val GMP, build tag `gmp`), A1-03 (oracle dans
  `FuzzFastDoublingMod`), A1-08 (assertions T1/T2/T3), A1-06 (métrique `usedFFT`
  alignée sur FK1).
- **Idiomatique** — A4-02 (dead code `formatAlgoList`), A4-03 (`RenderBrailleChart`
  cyclo 17→9), A4-04 (dead store `fermat.norm`), A4-05 (récepteur `fermat`),
  A4-06 (`run() error` generate-golden), A4-08 (octal `0o`, `if`→`switch`,
  `paramTypeCombine` ; `bash.go` `%q` *non* appliqué — annotation), A4-13
  (`#nosec G304`).
- **Structure/doc** — A5-03 (versions Go 1.26.0/toolchain 1.26.3), A5-06 (path
  module `github.com/agbruneau/FibGo`), A5-08/A5-09 (angles morts de couverture
  documentés).

#### Changed

- **A5-02 (MAJEUR) — décision assumée** : pas de CI distante réintroduite.
  Garde-fous **locaux** ajoutés à la place : cibles `make test-win` /
  `make coverage-check` (plancher 80 %) et `scripts/check.ps1` / `scripts/check.sh`.
- **A5-05 / A5-10** — `-race` documenté comme requérant CGO/WSL ; plancher de
  couverture ré-outillé localement.
- **A4-07 / A4-09 / A4-10 / A5-07** — `.golangci.yml` : exclusion *stutter* revive
  ciblée ; `misspell.locale` maintenu **US** (la mesure a infirmé la prémisse
  « britannique cohérent » : ~339 US vs ~50 UK) avec normalisation des ~50
  graphies UK résiduelles ; `.gitattributes` `*.go text eol=lf` (faux positifs
  gofmt CRLF) ; verrou schéma golangci-lint v1 documenté.
- **A3-01 / A3-04 / A3-06** — Documentation perf corrigée : le cache de
  transformées FFT ne bénéficie qu'aux chemins `bigfft.Mul/Sqr` / `FFTOnly` (pas
  au calculateur Fast Doubling par défaut) ; prudence sur l'ordre des algos à
  très grand N ; domination Karatsuba sous le seuil FFT.

#### Decisions (no-fix documenté)

- **A2-03 (MAJEUR)** — Annulation fine *intra*-multiplication FFT **reportée** au
  token par-appel (`FFTContext`, ADR-0004 §B1) ; le drapeau atomic global est
  **rejeté** (clear-race sous FFT concurrentes, ADR-0006). L'annulation grossière
  existante (entre pas + entre les 3 produits) reste fonctionnelle.
- **A4-01 (MAJEUR)** — SA6002 : micro-benchmark (ADR-0007) prouve que le fix
  préservant la signature est **alloc-neutre** ; le vrai zéro-alloc exige le
  refactor `FFTContext`. Exclusion SA6002 ciblée + ADR.
- **A2-04** (knobs `threshold` single-writer-before-use), **A2-06** (LRU correct
  par construction), **A2-07** (deux sémaphores `NumCPU`), **A3-02** (clé cache
  O(n) gatée par `MinBitLen`), **A3-05** (sous-goroutines FFT sur pool — compromis
  sécurité concurrence), **A3-07** (baseline conservatrice), **A4-11**
  (annotations mathématiques conservées), **A4-12** (shadow `err` hot path vérifié
  bénin) — commentés ou documentés sans changement fonctionnel.

#### Deferred verification (indisponible sur l'hôte Windows `CGO_ENABLED=0`)

- `-race` : A2-01/A2-02/A2-06/A4-04/A4-12 — rejouer `CGO_ENABLED=1 go test -race`
  sous Linux/WSL.
- `-tags gmp` : A1-02 — `CGO_ENABLED=1 go test -tags gmp ./internal/fibonacci/`
  avec `libgmp-dev`.
- `ns/op` fiables : A3-04/A3-07 — machine de référence Ryzen/Linux idle.

### Hardening sprint (May 2026)

Architecture / concurrency / security hardening sweep documented in
`docs/adr/0001`..`0004`. Net effect : closed every data race the dual-
audit (Claude + Gemini) had flagged, broke three upward import arrows
gated by `internal/arch_test.go`, restored panic propagation for FFT
post-condition violations, lifted `internal/cli/completion/` coverage
from 0 % to 95.7 %, and added the multi-stage `Dockerfile` /
`.devcontainer/` for reproducible builds. Working audit documents have
been purged ; the ADR series is the surviving source of truth.

### Added (hardening)

- **Concurrence safe** : `DynamicThresholdManager` fields converted to
  `atomic.Int64` / `atomic.Pointer[time.Time]` ; `bigfft` globals
  (`fftThreshold`, `parallelFFTRecursionThreshold`,
  `maxParallelFFTDepth`) routed through atomic accessors (ADR-0003) ;
  `TransformCache.cacheGate()` snapshot under RLock at 5 hot-path sites.
- **Cache FFT** : `putByKey` allocates fresh backing on eviction — no
  recycle — eliminating the use-after-free aliasing window for
  concurrent `Get()` holders.
- **FFT panic policy** : sentinel `isFermatPostConditionPanic` re-
  propagates internal invariant violations instead of masking them as
  opaque errors (ADR-0002).
- **CLI completion security** : per-shell escape helpers
  (`escapeBashDoubleQuoted`, `escapeFishSingleQuoted`,
  `escapeZshSingleQuoted`, `escapePowerShellSingleQuoted`) plus
  9 adversarial tests per shell covering `$(...)`, backticks, `;`,
  spaces, quotes, backslashes, newlines.
- **Reproducible build** : multi-stage `Dockerfile`
  (`golang:1.26-bookworm` builder + distroless runtime) and
  `.devcontainer/devcontainer.json` (VS Code, CGO + libgmp +
  benchstat pre-installed).
- **Architecture gate** : `internal/arch_test.go` blocks PRs that
  reintroduce `threshold → config`, `errors → format`, or
  `tui → fibonacci`.
- **Perf regression gate** : `.github/workflows/ci.yml` `bench` job is
  blocking ; `benchstat` + `.github/scripts/bench_gate.py` compare each
  PR to `docs/audits/bench-baseline.txt` at a 5 % threshold.
  `make bench-baseline` refreshes the file.
- **Cross-compile job** : CI builds `linux/arm64`, `darwin/arm64`,
  `darwin/amd64` on every PR.
- **Fuzz coverage extended** : new `bigfft.FuzzMul` / `FuzzSqr` targets
  validate against `math/big` ; Fibonacci fuzz bounds raised
  50 000 → 200 000 to exercise the FFT regime.
- **Golden corpus extended** : `internal/fibonacci/testdata/fibonacci_golden.json`
  gained F(50 000), F(100 000), F(200 000) under ADR-0004 §B5.
- **Observer counter** : `progress.RecoveredObserverCount()` exposes
  swallowed panics from frozen `ProgressCallback`s.
- **Documentation** : `docs/PORTABILITY.md` (matrix + fallbacks),
  `docs/adr/0001..0004`, enriched `doc.go` for `cli`, `config`,
  `orchestration`, `fibonaccitest`, and a `make stats` target as the
  canonical source for package & LOC counts.

### Removed (hardening)

- Working audit drafts at repo root (`Audit - Claude - FibGo.md`,
  `Audit - Gemini - FibGo.md`, `Audit - Global - FibGo.md`,
  `Audit - Global - FibGo - v2.md`, `Audit - PRD - FibGo.md`,
  `Audit - PRDPLan - FibGo.md`) ; the durable record now lives in
  `docs/adr/` and this CHANGELOG.
- Pre-hardening bench baseline `docs/audits/bench-baseline-pre-hardening.txt`
  (superseded by `docs/audits/bench-baseline.txt`) and the legacy
  `bench-A10-*.txt` artifacts from the previous audit cycle.

### Changed

- **Post-audit remediation period closed.** The audit-driven remediation workflow (A-NN finding tracking, "Vague A" review freeze, post-audit branch gating) is wound down. Project documentation is purged of audit scaffolding: contributor-facing docs no longer route through `audit.md` / `AuditPlanning.md` / `audit-prompt.md`, and the standard `CONTRIBUTING.md` workflow is the single source of process truth going forward. Historical CHANGELOG entries below are retained verbatim as the accurate record of what was done during remediation.
- **Project status repositioned** from `Production-Ready` to `Academic Prototype` (README status badge). Aligns the marketing claim with the actual self-description in the README intro and removes the implicit promise of automated quality gates that the CI removal (below) makes untenable.

### Removed (CI/CD retirement)

- **GitHub Actions workflows deleted** : `.github/workflows/ci.yml` (vet + golangci-lint + 3-OS race matrix + cross-compile + bench gate) and `.github/workflows/coverage.yml` (PR/push coverage with `MIN_COVERAGE=80%` floor). The accompanying regression-gate engine `.github/scripts/bench_gate.py` and the now-empty `.github/` tree are gone as well.
- **Consequence for contributors** : every gate that used to run on push/PR is now the contributor's local responsibility — `make test` (race, requires CGO/gcc), `make lint`, `make coverage`, `make build-all` for cross-compile, and `benchstat` against `docs/audits/bench-baseline.txt` for perf-sensitive changes. `CONTRIBUTING.md` carries the canonical checklist (the `CLAUDE.md` originally cited here was removed from the repo on 2026-07-31, commit `869bd6a`).
- **Documentation refresh** : README/CLAUDE/PORTABILITY/PERFORMANCE/TESTING/BUILD/architecture docs reworded to drop references to `ci.yml`/`coverage.yml` and to reframe gates as local-discipline conventions (no behavioural change to the Go code).

### Added

- **Interactive knowledge-graph dashboard** published on GitHub Pages: `https://agbruneau.github.io/Fibonacci/dashboard/`. 1128 nodes / 4782 edges / 9 architectural layers / 12-step guided tour (counted in the tracked `docs/dashboard/knowledge-graph.json`, regenerated 2026-07-06), generated from `.understand-anything/knowledge-graph.json` via the `understand-anything` plugin and bundled into `docs/dashboard/` as a static Vite build — the `.understand-anything/` source JSON is not tracked in git; only the `docs/dashboard/` bundle is. Republish steps were documented in `docs/BUILD.md — Dashboard statique (GitHub Pages)` (section removed). **Supprimé depuis** (annoté le 2026-09-04, liens désactivés en texte brut le 2026-12-17) : le bundle, la publication Pages et la section BUILD.md citée ici ont été purgés le 2026-08-09 — voir l'entrée « Dashboard de graphe de connaissances » sous Unreleased (2026-07-31 → 2026-08-09).
- **Interactive TUI mode**: btop-style dashboard built with Bubble Tea (Elm architecture), featuring real-time progress charts, algorithm comparison, and keyboard navigation
- Portable arithmetic fallback for non-amd64 architectures (`arith_generic.go`)
- Godoc example functions for `Calculator`, `DefaultFactory`, and `CalculateWithObservers`
- `doc.go` for every internal package; enriched `internal/bigfft`, `internal/calibration`, `internal/app`, `internal/parallel`, `internal/testutil` with role/invariants/example comments (audit P2-13, P2-18)
- Cross-compilation targets for Linux and Windows **arm64** in the Makefile
- `.env.example` coverage for `FIBCALC_TUI_THEME`, `FIBCALC_MACHINE_OUTPUT`, `FIBCALC_MEMORY_LIMIT` (audit P1-13, P1-14)
- `docs/architecture/patterns/design-patterns.md` inventory of concrete design patterns in use (audit P2-21)
- **Arena pooling**: `AcquireStateForN(n)` / `ReleaseStateWithResult(s, src)` API in `internal/fibonacci/` — `CalculationState` now owns its `CalculationArena`, the two pools share a single lifecycle, and all big.Int slot aliases are detached before `sync.Pool.Put` to keep the arena race-free for reuse (audit P1-04)
- New regression tests: `TestArenaPoolingNoAliasing`, `TestArenaStateConcurrent` (16 goroutines × 8 iters × 3 sizes), `TestStateReuseAcrossSizes` in `internal/fibonacci/state_pool_arena_test.go`

### Changed

- **Go toolchain**: bumped the `go.mod` language version — audit P0-02. The "Go 1.25 (toolchain go1.26.2)" originally written here contradicts two later entries in this same 4.0.0 section (A5-03 "versions Go 1.26.0/toolchain 1.26.3", and the version note "exigence Go 1.26"). What `go.mod` actually declares, checked 2026-08-07: `go 1.26.0`, with **no** `toolchain` directive at all.
- **Dependencies**: minor/patch upgrades for `golang.org/x/sync`, `x/sys`, `x/term`, `x/text`, `github.com/rs/zerolog`, and `gopsutil` (audit P1-24)
- **Dependencies (major)**: bumped `github.com/charmbracelet/bubbles` from `v0.21.1` to `v1.0.0`. The bubbles v1.0 release preserved the `key` and `viewport` sub-package surfaces actually used by the TUI; zero source changes were required (audit P0-03)
- **Package restructuring**: Extracted `internal/progress/` package from `internal/fibonacci/` (observer pattern, progress types); backward-compatible type aliases in `progress_aliases.go`
- **Package restructuring**: Extracted `internal/fibonacci/memory/` sub-package (arena, GC control, memory budget)
- **Package restructuring**: Extracted `internal/fibonacci/threshold/` sub-package (dynamic threshold manager)
- Extracted `internal/app/calculate.go` — calculation dispatch logic from `app.go`
- Extracted `internal/config/thresholds.go` — adaptive threshold estimation (canonical implementation)
- Added `internal/orchestration/progress.go` — `ProgressAggregator` for multi-calculator progress
- Dependency injection: `app.New()` accepts `WithFactory()` option for custom `CalculatorFactory`
- Removed `MultiplicationStrategy` deprecated type alias from `strategy.go`
- Removed server, REPL, and observability layers to simplify the codebase
- Documentation restructure: badge coverage updated to 87.5%; README condensed (~38 KB → ≤ 22 KB) with deep-links to `docs/PERFORMANCE.md`, `docs/BUILD.md`, and the former TUI guide (retired in v6.0.0)
- Benchmark reporting unified on AMD Ryzen 9 5900X reference; Intel Core Ultra 9 numbers retained as comparison annex (audit P2-19)
- Dependency graph (`docs/architecture/dependency-graph.mermaid`) now includes `progress`, `memory`, `threshold` nodes (audit P2-22)
- Makefile hygiene: POSIX-only targets, `go mod tidy`, removed dead cross-compile targets (audit P2-23 to P2-26)
- **CI hardening (audit A-12/A-13/A-14)**: pinned `golangci-lint` to `v1.64.8` (was `latest`, non-reproducible); dropped `check-latest: true`; `-race` now runs on Windows too; `coverage.yml` runs on PRs with a minimum-coverage floor; added an informational benchmark job
- **test/e2e (A-15)**: heavy build+subprocess e2e tests are skipped under `-short`; timeout exit-code assertions are now discriminant (`ExitErrorTimeout=2`) instead of accepting any non-zero; `TestCLI_E2E` reuses the shared one-shot build
- **docs (A-16/A-18/A-19)**: clarified `MaxPooledBitLen` (bits) vs `maxArenaPoolWords` (words); documented the `threshold.ShouldAdjust` single-writer invariant; documented that `progress` production path is `Freeze` and annotated the TUI `ProgressDoneMsg` drain sink

### Fixed

- **orchestration**: propagate `errgroup` error instead of silently ignoring (audit P0-08)
- **fibonacci**: check `ctx.Err()` after semaphore acquisition (audit P1-19)
- **bigfft / io**: handle `Flush()` and `fourier()` errors explicitly (audit P2-11, P2-12)
- Documentation links: fixed 20+ broken cross-references across `README.md`, `docs/ARCH.md`, `docs/TESTING.md`, architecture/ hub (audit P0-04 through P0-07, P1-16)
- `docs/TESTING.md` Test Organization table: paths updated for extracted sub-packages (audit P1-15)
- `docs/PERFORMANCE.md`: removed the `FIBCALC_GC_CONTROL` reference, which at the time named a variable the code did not read (audit P1-12). **Superseded within this same 4.0.0 entry**: the later APP-08/09/14 wave added the `GC_CONTROL` env override (see "config — env `LAST_DIGITS`/`GC_CONTROL`" above). `FIBCALC_GC_CONTROL` is implemented today by the `GC_CONTROL` entry of `internal/config/env.go:envOverrides` and documented in `.env.example` and `docs/PERFORMANCE.md`.
- `CONTRIBUTING.md` vs `docs/TESTING.md` mockgen divergence: `TESTING.md` is now the single source of truth (audit P2-17)
- Formatting: applied `gofmt -s` and `goimports` across the tree (audit P1-09)
- **Documentation realignment (audit A-04/A-21/A-23)**: `Claude.md` rewritten to reflect post-refactoring reality (CI exists; R1.1–R1.5 resolved; removed dead `ultrareview.md`/`ultrareviewplan.md` references; `parallel` is alive; pointers now to `audit.md`/`AuditPlanning.md`). `README.md`: linter count 22→24, `sysmon`→`metrics/system`, added `FIBCALC_PROFILE_MAX_AGE`. Former calibration guide (retired in v6.0.0): added `Confidence` field, Strategy-pattern note, `MicroBenchTimeout` var correction, env var documented. `.env.example`: added `FIBCALC_PROFILE_MAX_AGE`
- **config (A-08)**: `Validate()` now rejects `LastDigits < 0` (was silently ignored, falling back to O(memory) full computation), negative `StrassenThreshold`, out-of-set `GCControl`/`Completion`
- **config (A-09)**: malformed explicitly-set env overrides (e.g. `FIBCALC_N=abc`) now return a structured `ConfigError` instead of being silently swallowed (phantom default)
- **calibration (A-11)**: `SaveProfile` is now atomic (temp file + `os.Rename`) — no truncated/corrupt profile under concurrent writers or crash
- **progress (A-10)**: `CalcTotalWork` no longer overflows to `+Inf` (`math.Pow(4,numBits)` past ~512 bits) which froze the progress bar on exactly the large-N calculations; reworked in log-space / closed form
- **build (A-13)**: `.gitignore` `coverage.*` glob was unanchored and also hid `.github/workflows/coverage.yml` — the coverage workflow was never tracked and never ran on GitHub; now kept under version control
- Audit reference: `audit.md` (23 findings), remediation plan `AuditPlanning.md`. Concurrency hardening of `internal/bigfft` (A-01 Critical use-after-free, A-02/A-03 data races, A-05/A-06/A-07) is implemented on the frozen branch `review/vague-A-bigfft-concurrency`, **pending human review before merge** (hot-path concurrency; `-race` validated only in CI)

### Security

- **gosec G115**: explicit whitelist with justification in `.golangci.yml` (audit P1-23, P2-09)
- **gosec G304**: documented file-path inclusion exceptions (audit P2-10)

### Performance

- **FFT pool leak**: release `PolValues` / `Poly` buffers in `internal/bigfft` (audit P0-01, P0-09)
- **Arena reuse**: `CalculationArena` is now retained across calls inside the pooled `CalculationState` (sized once, `Reset()` between uses; rebuilt only when `n` outgrows the previous tenancy). `B/op` improves ~7 % on `BenchmarkFibonacci/FastDoubling/1M`; `ns/op` is unchanged within run-to-run variance. The "steal `s.FK`" zero-copy trick was removed in `ExecuteDoublingLoop` (incompatible with arena reuse) and replaced by a single deep-copy in `ReleaseStateWithResult` (~850 KB memcpy for F(10M), <0.01 % of runtime). Audit P1-04 — previously skipped because `s.FK` aliasing pooled memory raced with the next tenant's `Reset()`; now resolved by detaching the result before pool return.

- **TUI (A-22)**: lazy log-pane content flush — `updateContent()` no longer rebuilds the whole snapshot on every push (O(N²) over a long session). `BenchmarkLogsUpdateContent` ~8× faster, −76 % allocations; observable TUI output unchanged
- Added regression guards: `TestCalculateSmall_OracleEquivalence` (A-20, cross-checks `calculateSmall` vs an independent oracle, no golden tautology) and parallel-FFT arena-aliasing race tests (A-17)

### Removed

- **Audit scaffolding documents**: deleted `audit.md`, `AuditPlanning.md`, and `audit-prompt.md` from the repository. These tracked the now-closed post-audit remediation effort and are intentionally not restored; outstanding follow-ups are carried as normal issues, not audit findings.
- `FIBCALC_GC_CONTROL` environment variable reference from `docs/PERFORMANCE.md` — unimplemented at that point in the 4.0.0 cycle. It was implemented later in the same cycle (APP-08/09/14) and is live today (the `GC_CONTROL` entry of `internal/config/env.go:envOverrides`); the original wording "never implemented" was already false by the time 4.0.0 shipped.
- Tracked development log artifacts and stale files (audit P1-20)

---

## [1.0.0] - 2025-12-22

> Préhistoire : le code Go entre dans ce dépôt le 2026-01-23 (`5bfc50e`) ; les
> entrées 0.1.0 et 1.0.0 ne sont pas vérifiables ici. Quatre lignes de 1.0.0
> (sortie JSON, affichage hexadécimal, politique de sécurité, limitation de
> débit) ont été retirées le 2026-09-23 : `fibcalc --help` et l'arbre les
> réfutent (EVAL-03).

### Added

#### Core Features

- **Fast Doubling Algorithm**: O(log n) Fibonacci calculation with parallel multiplication
- **Matrix Exponentiation**: O(log n) with Strassen's algorithm for large matrices
- **FFT-Based Calculator**: Optimized for extremely large numbers using FFT multiplication
- **GMP Support**: Optional GNU Multiple Precision library integration via build tag

#### Performance Optimizations

- Zero-allocation strategy using `sync.Pool` for 95%+ reduction in GC pressure
- Adaptive parallelism based on input size and hardware capabilities
- Smart multiplication switching (Karatsuba vs FFT) based on operand size
- Symmetric matrix squaring optimization (50% reduction in multiplications)
- Auto-calibration system for hardware-specific threshold optimization

#### User Interface

- Modern CLI with progress spinners, ETA calculation, and colour themes
- Shell autocompletion generation (bash, zsh, fish, PowerShell)

#### Documentation

- Comprehensive README with production deployment guide
- Architecture documentation with ADRs
- Performance tuning guide
- Algorithm-specific documentation (Fast Doubling, Matrix, FFT, GMP)

#### Development

- Comprehensive test suite with 80%+ coverage
- Benchmark suite for performance validation
- Mock generation with mockgen
- golangci-lint configuration

### Security

- Input validation for all parameters
- Maximum N value limit (1 billion) to prevent resource exhaustion
- Configurable request timeouts

---

## [0.1.0] - 2025-11-01

> Préhistoire : voir la note de l'entrée 1.0.0.

### Added

- Initial project structure
- Basic Fast Doubling implementation
- Command-line interface
- Unit tests for core algorithms

---

<!-- v4.0.0 and v3.0.0 are the release tags; no v1.0.0/v0.1.0 tags exist,
so the 1.0.0 and 0.1.0 sections above are intentionally unlinked. -->

[Unreleased]: https://github.com/agbruneau/Fibonacci/compare/v5.1.0...HEAD
[5.1.0]: https://github.com/agbruneau/Fibonacci/compare/v5.0.0...v5.1.0
[5.0.0]: https://github.com/agbruneau/Fibonacci/compare/v4.1.1...v5.0.0
[4.1.1]: https://github.com/agbruneau/Fibonacci/compare/v4.1.0...v4.1.1
[4.1.0]: https://github.com/agbruneau/Fibonacci/compare/v4.0.0...v4.1.0
[4.0.0]: https://github.com/agbruneau/Fibonacci/compare/v3.0.0...v4.0.0
