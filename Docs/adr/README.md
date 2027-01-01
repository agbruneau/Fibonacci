# Registre fédéré des décisions d'architecture (ADR) — Plateforme `Fib`

Conformément au *Solutions Architect's Handbook (Fourth Edition)* (ch. 4 et ch. 17 [[1]](../REFERENCES.md#ref-1)) et au format immuable de M. Nygard [[4]](../REFERENCES.md#ref-4), les décisions architecturales de `Fib` sont gouvernées à deux niveaux :

1. **Niveau Solution (`ADR-001` à `ADR-010`, ci-dessous)** : décisions transversales régissant les frontières entre les 4 modules Go (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`), la politique de dépendances, les contrats binaires et cryptographiques, la gouvernance FinOps et la sécurité loopback/OS.
2. **Niveau Module (`21` ADRs locales numérotées)** : décisions d'ingénierie internes propres à [`CPU/docs/adr/README.md`](../../CPU/docs/adr/README.md) (`19` ADRs : `0001`–`0019` + gabarit `0000`) et [`GPU/docs/adr/`](../../GPU/docs/adr/) (`2` ADRs : `0001`–`0002` + gabarit `0000`). Les modules `Colab/` et `Cockpit/` ne tiennent pas de registre local séparé : leurs décisions structurantes sont consignées dans `ADR-001`, `ADR-002` et `ADR-007` à `ADR-010`.

Une ADR acceptée est un enregistrement historique immuable : toute réorientation ultérieure fait l'objet d'une nouvelle ADR qui la remplace explicitement (*Supersedes*).

---

## 1. Synthèse des 10 décisions transversales de solution (`ADR-001`..`ADR-010`)

| ID | Décision architecturale | Compromis accepté (*Trade-off*) | Vérification mécanique / Ancrage |
|---|---|---|---|
| **[`ADR-001`](#adr-001--monorepo-à-4-modules-go-isolés-en-boîte-noire-et-bijection-dag)** | Monorepo à 4 modules Go `1.26.1` isolés en boîte noire (`0` import croisé) avec graphes d'imports bijectifs (`9/7`, `11/13/4`, `9/10/5`, `10/22/2`) | Duplication contrôlée des feuilles `fibc` et `cert`/`oracle` plutôt qu'un `go.mod` racine partagé | `4` `internal/arch_test.go`, `NoNeighbor*Imports`, Règles 3 et 7 de [`verify_docs.go`](../../scripts/verify_docs.go) |
| **[`ADR-002`](#adr-002--politique-zéro-dépendance-tierce-go-et-c-sur-gpu-colab-et-cockpit)** | Zéro dépendance Go tierce (`0 go.sum`) sur `GPU/`, `Colab/`, `Cockpit/` (`3` directes max sur `CPU/`) et `0` bibliothèque dynamique C/C++ tierce | Parseurs CLI manuels et appels système Linux `io_uring` directs au lieu de frameworks externes | `ZeroThirdPartyDeps`, `DependencyCeiling`, `readelf -d`, `govulncheck` (`0` CVE) |
| **[`ADR-003`](#adr-003--trames-binaires-canoniques-fibc-et-lucc-v1-et-notation-sci61-sans-base-10)** | Contrats binaires `"FIBC"` v1 et `"LUCC"` v1 (`24 + 8L` octets LE) + notation scientifique exacte `sci61` $O(1)$ sans conversion base 10 | Absence d'export décimal complet (impraticable au-delà de $10^8$), remplacé par `sci61` (`1..34` chiffres) et flux binaire | `NoBase10Residuals` / `NoBase10OnBigResults`, Règles 1 et 7 de [`verify_docs.go`](../../scripts/verify_docs.go), [`test-interop.ps1`](../../scripts/test-interop.ps1) |
| **[`ADR-004`](#adr-004--attestation-cryptographique-unifiée-titancert-v11--v12-et-statuts-honnêtes)** | Protocole `TitanCert v1/v1.1/v1.2` (`Commit-Then-Challenge` `16..32` premiers 63b, Pell, Merkle `16 MiB`, Ed25519) et statuts `SEC-CERT-01` | Un `.cert.json` seul atteste la cohérence algébrique (`CERT_CONSISTENT_NOT_E2E_PROOF`), pas la relecture d'un `.fibc`/`.lucc` complet | [`CPU/internal/cert/`](../../CPU/internal/cert/schema.go), [`GPU/internal/oracle/`](../../GPU/internal/oracle/oracle.go), `titancert-wasm` |
| **[`ADR-005`](#adr-005--routage-algorithmique-hybride-multi-régimes-cpu-3-paliers-et-gpu-r0r3)** | Calcul hybride adaptatif : `CPU/` `[]uint64` (Karatsuba → Fermat FFT → NTT `3×64` ASM) et `GPU/` ($\mathcal{R}_0..\mathcal{R}_3$ NTT `15-smooth` + Toom OOC 3 étages) | Complexité interne multi-paliers compensée par l'optimalité de `< 1 ms` jusqu'à $N = 2{,}5 \times 10^{18}$ | Oracles `1B..500B` `[MESURÉ]`, preuves `Z3 5.4.1 QF_BV` (`55/55` `unsat`) |
| **[`ADR-006`](#adr-006--règle-d-08-zéro-empreinte-disque-résiduelle-et-double-profil-disque-ab)** | Zéro empreinte disque persistante par défaut (`D-08`, `PUNCH_HOLE` + purge) et double profil disque A (`C:` `~412 GiB`) / B (`>= 515 GiB` libres / NVMe `>= 1 To`) | La conservation d'un `.fibc`/`.lucc` ou de checkpoints après succès exige un opt-in explicite (`-o`, `--keep-checkpoints`) | [`GPU/contracts/m2_ooc_test.go`](../../GPU/contracts/m2_ooc_test.go), `fibtitan campaign` |
| **[`ADR-007`](#adr-007--gouvernance-finops-0-cu--0-usd-par-défaut-et-baux-anti-orphelins)** | Politique `0 CU / 0 USD` par défaut, double barrière de consentement Colab/SSH, plafonds `--max-cu`/`--max-usd` et registre `leases.json` | Friction volontaire (confirmation modale/drapeau obligatoire) avant tout provisionnement cloud payant | `ZeroCUAutomatedGates`, [`Colab/internal/budget/budget.go`](../../Colab/internal/budget/budget.go), [`usd.go`](../../Colab/internal/budget/usd.go) |
| **[`ADR-008`](#adr-008--cockpit-web-local-autonome-embarqué-par-goembed-sur-127001)** | Binaire unique `cockpit.exe` embarquant la SPA React `19` par `//go:embed -tags embed_web`, lié en HTTP loopback strict (`127.0.0.1`, `0` Node, `0` CDN) | Application strictement mono-poste locale HTTP (non exposable en SaaS multi-locataire sans passerelle dédiée) | `SEC-CKP-01`, [`Cockpit/internal/webui/`](../../Cockpit/internal/webui/webui.go), Playwright `10/10` |
| **[`ADR-009`](#adr-009--streaming-temps-réel-fetch-sse-authentifié-et-intégrité-bigint)** | Flux temps réel via `fetch()` `ReadableStream` SSE portant `X-Cockpit-Token` (`0` `EventSource`, `0` cookie) et encodage `uint64 -> string` / `BigInt` | Client SSE personnalisé en TypeScript plutôt que l'API navigateur native `EventSource` | [`Cockpit/internal/api/sse.go`](../../Cockpit/internal/api/sse.go), [`Cockpit/web/src/lib/bigint.ts`](../../Cockpit/web/src/lib/bigint.ts) |
| **[`ADR-010`](#adr-010--exécution-zéro-shell-sec-exec-01-confinement-osroot-et-supervision-os)** | Exécution subprocess sans shell (`SEC-EXEC-01`), sanitisation `cmd.Env`, `6+1` poignées `*os.Root`, Nested Job Objects Windows et `wsl_supervisor.py` | Construction explicite des tableaux d'arguments et d'un superviseur Python stdlib dédié pour WSL2 | `NoShellInjection`, [`formal/tla/ProcessSupervision.tla`](../../formal/tla/ProcessSupervision.tla) |

---

## 2. Fiches détaillées des décisions transversales

### ADR-001 : Monorepo à 4 modules Go isolés en boîte noire et bijection DAG
- **Contexte** : faire coexister dans un même dépôt un moteur CPU (`x/sync`, `x/sys`, `rapid`), un moteur hybride Go/C++20/CUDA `0-dep`, un orchestrateur cloud et une application Web sans contaminer les graphes de dépendances ni compromettre la garantie `0 CU` locale.
- **Options écartées** : module `go.mod` racine unique (propagerait les dépendances de `CPU/` aux 3 modules `0-dep`) ; 4 dépôts Git distincts (dérive fréquente des contrats `FIBC`/`LUCC`/`TitanCert` et des versions d'outils).
- **Décision** : maintenir 4 modules `go.mod` (`go 1.26.1`) indépendants sans import croisé, verrouiller chaque DAG par bijection dans `internal/arch_test.go` (`CPU` `9/7`, `GPU` `11/13/4`, `Colab` `9/10/5`, `Cockpit` `10/22/2`) et vérifier la parité des feuilles miroirs par empreinte AST SHA-256 (`34` fonctions dans `verify_docs.go` Règle 7) ainsi que par `test-interop`.

### ADR-002 : Politique Zéro dépendance tierce Go et C++ sur `GPU/`, `Colab/` et `Cockpit/`
- **Contexte** : éliminer la surface CVE transitive et les échecs de liaison dynamique (`.so`) lors du déploiement à la volée sur WSL2, Google Colab ou VMs SSH hétérogènes (`x86_64`/`aarch64`).
- **Options écartées** : frameworks CLI/HTTP tiers (Cobra, Gin) et bibliothèques natives tierces (`libgmp`, `liburing`, `libaio`, `libcufft`, `libzstd`).
- **Décision** : interdire `go.sum` sur `GPU/`, `Colab/` et `Cockpit/` (`0` `package.json` dans `GPU/`), plafonner `CPU/` à `3` dépendances directes (`golang.org/x/sync`, `golang.org/x/sys`, `pgregory.net/rapid` en test, `0` indirecte), lier statiquement `cudart` (`--cudart static`) et bannir toute bibliothèque dynamique C/C++ tierce via `readelf -d`.

### ADR-003 : Trames binaires canoniques `FIBC` et `LUCC` v1 et notation `sci61` sans base 10
- **Contexte** : la conversion décimale d'un résultat de plusieurs milliards de bits domine de plus d'un ordre de grandeur le temps de calcul et sature la mémoire.
- **Décision** : proscrire toute conversion base 10 des grands résultats, standardiser les trames binaires little-endian `24 + 8L` octets (`"FIBC"` v1 avec `Bitlen == 0` ssi `N == 0`, `"LUCC"` v1 avec `Bitlen >= 1`, et flux séquentiel bi-trame `pair`) et calculer l'aperçu humain exact (`1..34` chiffres, *half-to-even*) en $O(1)$ par arithmétique d'intervalles `bf768` (`sci61`, `0 float64`).

### ADR-004 : Attestation cryptographique unifiée `TitanCert v1.1 / v1.2` et statuts honnêtes
- **Contexte** : vérifier et comparer des calculs atteignant des dizaines de gigaoctets sans transférer les résultats bruts sur le WAN ni faire confiance aveuglément à un worker GPU ou distant.
- **Décision** : sceller un certificat JSON compact (`<= 4 KiB` / `4096 o` en `v1`/`v1.1`/`v1.2 lucas`, `<= 6 KiB` / `6144 o` en `v1.2 pair`, `37` champs stricts `DisallowUnknownFields`) combinant protocole `Commit-Then-Challenge` (`16..32` premiers 63 bits CSPRNG post-engagement hors `42 ForbiddenPrimes`), `ExactBitlen`/`ExactBitlenLucas` Q128, Binet 832 bits, Cassini, identité de Pell (`v1.2`), racine Merkle RFC 6962 (`1..64 MiB`, défaut `16 MiB`) et Ed25519 opt-in (`FIBTITAN-SIG-V1`), tout en distinguant `CERT_CONSISTENT_NOT_E2E_PROOF` de `VERIFIED_END_TO_END` (`SEC-CERT-01`).

### ADR-005 : Routage algorithmique hybride multi-régimes (`CPU` 3 paliers et `GPU` `R0..R3`)
- **Contexte** : aucun algorithme unique ne couvre efficacement $N = 0$ à $N = 2{,}5 \times 10^{18}$ sous contraintes RAM (`64 GiB`) et VRAM WDDM (`~12,25 GiB`).
- **Décision** : router dynamiquement dans `CPU/` entre Karatsuba (`<= 220 000` bits), Fermat FFT (`< 192 Mi` limbes combinés, seuil récursif `704` limbes) et NTT `3×64` `5-smooth` (`>= 192 Mi` limbes = `192 << 20` = `1 536 MiB`, mode Direct ou Compact si `0 < -memory-limit < 48 GiB`), et dans `GPU/` entre $\mathcal{R}_0$ (`uint64`), $\mathcal{R}_1$ (`inproc` + Milestone DAG), $\mathcal{R}_2$ (feuille NTT `15-smooth` CPU/CUDA + `GPU-Garner`) et $\mathcal{R}_3$ (Out-of-Core Toom-2..6 / `SB2x2` / `SB3x3` sur `SlabFile` 3 étages : `io_uring_direct` → `pread_pool_direct` → `buffered_fadvise`).

### ADR-006 : Règle `D-08` zéro empreinte disque résiduelle et double profil disque A/B
- **Contexte** : les calculs Out-of-Core mobilisent des centaines de gigaoctets transitoires susceptibles de saturer le disque système Windows `C:` via le VHDX WSL2.
- **Décision** : imposer la garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB` (`DiskSafetyMarginBytes`), perforer les dalles en vol (`FALLOC_FL_PUNCH_HOLE`), purger `100 %` des fichiers temporaires en sortie normale, erreur, `--timeout` ou signal (`D-08`) et distinguer formellement le Profil A (`C:` `~412 GiB` utiles) du Profil B (`>= 515 GiB` libres / NVMe dédié `>= 1 To`, `ProfileBMinFreeBytes`).

### ADR-007 : Gouvernance FinOps `0 CU / 0 USD` par défaut et baux anti-orphelins
- **Contexte** : prévenir toute consommation accidentelle de Compute Units Google Colab ou de facturation horaire SSH, y compris lors d'un crash client ou d'un timeout proxy.
- **Décision** : imposer `0 CU / 0 USD` sur tous les chemins par défaut et tests, exiger une double barrière de consentement + plafond (`--max-cu` défaut `10.0` / max `50.0` sur barèmes `RateVersion = "2026-12-23"` `L4 = 3,09` et `A100 = 13,10 CU/h` + marge `45s` ; `--max-usd` défaut `5.00` / max `100.0`, `<= 12h` par palier / `<= 24h` par campagne + rappel manuel `teardown_notice` sur SSH), suivre chaque session dans `leases.json` avec libération `StopSession` à 3 tentatives (`1s/3s/7s`) et repli strictement décroissant (`H100 -> G4 -> A100 -> L4 -> T4 -> none`).

### ADR-008 : Cockpit Web local autonome embarqué par `//go:embed` sur `127.0.0.1`
- **Contexte** : offrir une salle de contrôle graphique riche sans imposer Node.js, Electron, Docker ni connexion Internet à l'utilisateur final sous Windows 11 / Linux.
- **Décision** : compiler la SPA React `19` / TypeScript / Vite `8` dans `cockpit.exe` via `//go:embed -tags embed_web` (avec mode `!embed_web` compilable à froid), écouter exclusivement en HTTP loopback (`127.0.0.1:8787` par défaut ; `SEC-CKP-01` limite strictement à `127.0.0.1`, `localhost` ou `::1`, `0` TLS) et bannir tout CDN externe.

### ADR-009 : Streaming temps réel `fetch()` SSE authentifié et intégrité `BigInt`
- **Contexte** : l'API standard `EventSource` ne permet pas d'envoyer un en-tête d'authentification anti-CSRF personnalisé (obligeant sinon à exposer un secret dans l'URL ou un cookie), et `JSON.parse` standard tronque les entiers `uint64 > 2^53 - 1`.
- **Décision** : diffuser les événements SSE (`snapshot`, `job.updated`, `target.progress` amorti à `>= 200 ms` / `<= 5 Hz`, `target.log`, `colab.status`, reconnexion `Last-Event-ID`) sur `GET /api/v1/events` consommé par `fetch()` + `ReadableStream` avec l'en-tête `X-Cockpit-Token`, encoder tous les `uint64` et `[]uint64` en chaînes décimales JSON (`json:",string"` / `Uint64Slice`) et les manipuler exclusivement en `BigInt`.

### ADR-010 : Exécution zéro-shell (`SEC-EXEC-01`), confinement `os.Root` et supervision OS
- **Contexte** : l'orchestration multi-processus entre Windows 11, WSL2 et SSH expose aux injections shell, aux traversées de chemins et aux processus zombies lors d'annulations.
- **Décision** : interdire tout shell par analyse AST (`SEC-EXEC-01`), filtrer `cmd.Env` par liste blanche (`BuildSanitizedEnv`), confiner les accès disque via **`6` poignées `*os.Root` d'artefacts** (`certs/`, `exports/`, `spill/`, `checkpoints/`, `leases/`, `GPU/contracts/` RO) **+ `1` poignée `*os.Root` d'historique** (`history/` dans `internal/store`, soit `7` au total) et superviser l'extinction des arbres d'exécution par Windows Nested Job Objects (`procSetInformationJobObject`) et `wsl_supervisor.py` (`start_new_session=True` / `setsid`, surveillance EOF `stdin` et garde anti-symlink `realpath`/`commonpath`).

---

## 3. Fédération des 21 ADRs locales des modules

| Module | Registre / Répertoire | Inventaire exact | Répartition des statuts |
|---|---|---|---|
| **`CPU/`** (*FibCalc v6.0.0*) | [`CPU/docs/adr/README.md`](../../CPU/docs/adr/README.md) · [`0000-template.md`](../../CPU/docs/adr/0000-template.md) | **`19` ADRs** (`0001`–`0019`, `21` fichiers `.md` avec gabarit et `README.md`) | `4` Acceptées (`0005`, `0017`–`0019`), `9` Partiellement remplacées (`0004`, `0009`–`0016`), `6` Remplacées (`0001`–`0003`, `0006`–`0008`) |
| **`GPU/`** (*FibTitan*) | [`GPU/docs/adr/`](../../GPU/docs/adr/) · [`0000-template.md`](../../GPU/docs/adr/0000-template.md) | **`2` ADRs** (`0001`–`0002`, `3` fichiers `.md` avec gabarit, aucun `README.md` local) | `2` Acceptées et normatives (`0001`, `0002`) |
| **`Colab/`** & **`Cockpit/`** | Gouvernés par `ADR-001`, `ADR-002`, `ADR-007`–`ADR-010` ci-dessus | `0` ADR locale dédiée | Décisions transversales de niveau Solution en vigueur |

### 3.1 Index complet — `CPU/` (*FibCalc v6.0.0*, `19` ADRs)

Index fédéré aligné sur le registre local [`CPU/docs/adr/README.md`](../../CPU/docs/adr/README.md) (prochain numéro libre : `0020`) :

| ADR | Date | Titre | Statut courant (`v6.0.0`) |
|---|---|---|---|
| [`0001`](../../CPU/docs/adr/0001-dtm-decision.md) | 2026-05-21 | Sort de `DynamicThresholdManager` vs `internal/calibration/` | Remplacé (`0013`, `0019`) |
| [`0002`](../../CPU/docs/adr/0002-recover-strategy.md) | 2026-05-21 | Stratégie `recover()` dans `bigfft` | Remplacé (`0019`) |
| [`0003`](../../CPU/docs/adr/0003-globals-vs-context.md) | 2026-05-21 | Globaux `bigfft` mutables → `atomic.Int64` | Remplacé (`0019`) |
| [`0004`](../../CPU/docs/adr/0004-backlog-decisions.md) | 2026-05-21 | Décisions de backlog formelles post-hardening | Partiellement remplacé (`0012`, `0013`, `0019` ; `B5` active) |
| [`0005`](../../CPU/docs/adr/0005-gc-control-concurrent.md) | 2026-05-28 | Contrôle GC concurrency-safe (refcount package-level) | **Accepté** (affiné `0015`/`0016`, porté `v6`) |
| [`0006`](../../CPU/docs/adr/0006-fft-recursion-cancellation.md) | 2026-05-28 | Annulation de la récursion FFT — report au token par-appel (FFTContext) | Remplacé (`0019`) |
| [`0007`](../../CPU/docs/adr/0007-pool-pointer-vs-value.md) | 2026-05-28 | SA6002 (`sync.Pool.Put` de slice) — décision mesurée | Remplacé (`0016`, `0019`) |
| [`0008`](../../CPU/docs/adr/0008-audit-2026-06-rejected-candidates.md) | 2026-06-09 | Audit de refactorisation 2026-06 — candidats rejetés après vérification | Remplacé (`0013`, `0019`) |
| [`0009`](../../CPU/docs/adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md) | 2026-07-03 | Audit 2026-07 — purge bigfft (Phase 4E), rétention oracle, et rejet FIB-05 | Partiellement remplacé (`0016`, `0019` ; `R1`/`R2` et ABBA actifs) |
| [`0010`](../../CPU/docs/adr/0010-audit-2026-09-decisions.md) | 2026-09-03 | Audit 2026-09 — décisions structurantes et candidats rejetés | Partiellement remplacé (`0012`, `0013`, `0019` ; `D3`/`D4`/`R4` actifs) |
| [`0011`](../../CPU/docs/adr/0011-audit-2026-09-ponytail.md) | 2026-09-03 | Audit de sur-ingénierie 2026-09-03 — décisions et candidats écartés | Partiellement remplacé (`0013`, `0016`, `0019` ; `D1`/`D3` actifs) |
| [`0012`](../../CPU/docs/adr/0012-audit-2026-09-livre-decisions.md) | 2026-09-07 | Audit 2026-09-07 « livre » — décisions D1 à D5 | Partiellement remplacé (`0013`, `0019` ; `D1`/`D2`/`D5` actifs) |
| [`0013`](../../CPU/docs/adr/0013-evaluation-2026-09-decisions.md) | 2026-09-23 | Évaluation académique 2026-09-15 — décisions D1 à D8 | Partiellement remplacé (`0019` retire `D8` GMP ; `D1`–`D7` actifs) |
| [`0014`](../../CPU/docs/adr/0014-suivi-2026-10-decisions.md) | 2026-10-10 | Suivi 2026-10 — horloge, `go:linkname`, défauts, porte d'architecture, ménage | Partiellement remplacé (`0019` ; défauts `D3` et bijection `D4` actifs) |
| [`0015`](../../CPU/docs/adr/0015-perf-audit-2026-12-decisions.md) | 2026-12-04 | Audit de performance 2026-12 (`FibGo v5.1.0`) — décisions D1 à D8 | Partiellement remplacé (`0016`, `0019` ; `D2`/`D5`/`D6`/`D7` actifs) |
| [`0016`](../../CPU/docs/adr/0016-audit-2026-12-08-scale-10b-decisions.md) | 2026-12-08 | Audit 2026-12-08 — mise à l'échelle F(10B), parallélisme hybride et intégrité du cache FFT | Partiellement remplacé (`0019` retire cache global `D5` ; `D1`–`D4`/`D6` actifs) |
| [`0017`](../../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) | 2026-12-15 | Moteur hybride Fermat + NTT 3×64 bits `5-smooth` — mise à l'échelle `F(50B)` et `F(100B)` | **Accepté (porté `v6`)** (`D1`–`D4` et streaming `D5` actifs) |
| [`0018`](../../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md) | 2026-12-28 | Noyaux assembleur NTT 3×64 bits & Garner 192 bits (`amd64` BMI2/ADX et `arm64`) | **Accepté (porté `v6`)** (`20`+`20` NTT/Garner + `9` `arith` `arm64`, étendus en `0019` à `61` noyaux ASM, `0 zmm`) |
| [`0019`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md) | 2026-12-30 | **Réécriture intégrale native `[]uint64` sans état global métier (`CPU_new/` → `CPU/`)** | **Accepté (socle courant `v6.0.0`, DAG `9/7`)** |

### 3.2 Index complet — `GPU/` (*FibTitan*, `2` ADRs)

Prochain numéro libre dans [`GPU/docs/adr/`](../../GPU/docs/adr/) : `0003` (gabarit [`0000-template.md`](../../GPU/docs/adr/0000-template.md)).

| ADR | Date | Titre | Statut courant |
|---|---|---|---|
| [`0001`](../../GPU/docs/adr/0001-architecture-fibtitan.md) | 2026-12-22 | Architecture du moteur autonome `FibTitan` (`GPU/`, v2.2) | **Accepté et normatif** (actes `D-01`..`D-10`, cœur Out-of-Core `K2`, chaîne E/S 3 étages, `campaign`, WASM, DAG `11/13/4`) |
| [`0002`](../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md) | 2026-12-28 | Suite de Lucas $L(N)$, trame binaire `LUCC` v1 et attestation `TitanCert v1.2` (`GPU/`, J6 · `v1.6.0`) | **Accepté et normatif** (`--sequence fib\|lucas\|pair`, `"LUCC"` v1, `TitanCert v1.2`, identité de Pell) |

---

> **Référence DAS 2027** : [`../das/INDEX.md`](../das/INDEX.md) · chapitre 13 (architecture détaillée et vulgarisation `CPU/` & `GPU/`) : [`../das/13-moteurs-calcul-fibonacci.md`](../das/13-moteurs-calcul-fibonacci.md).
