# Registre fédéré des décisions d'architecture (ADR) — Plateforme `Fib`

Conformément au *Solutions Architect's Handbook (Fourth Edition)* (ch. 4 & ch. 17 [[1]](../REFERENCES.md#ref-1)) et au format immuable de M. Nygard [[4]](../REFERENCES.md#ref-4), les décisions architecturales de `Fib` sont gouvernées à deux niveaux :

1. **Niveau Solution (`ADR-001` à `ADR-010`, ci-dessous)** : décisions transversales régissant les frontières entre les 4 modules, la politique de dépendances, les contrats binaires/cryptographiques, la gouvernance FinOps et la sécurité loopback/OS.
2. **Niveau Module (`21` ADRs locales)** : décisions d'ingénierie internes propres à [`CPU/docs/adr/`](../../CPU/docs/adr/) (`0001`–`0019`) et [`GPU/docs/adr/`](../../GPU/docs/adr/) (`0001`–`0002`).

Une ADR acceptée est un enregistrement historique immuable : toute réorientation ultérieure fait l'objet d'une nouvelle ADR qui la remplace explicitement (*Supersedes*).

---

## 1. Synthèse des 10 décisions transversales de solution (`ADR-001`..`ADR-010`)

| ID | Décision architecturale | Compromis accepté (*Trade-off*) | Vérification mécanique / Ancrage |
|---|---|---|---|
| **[`ADR-001`](#adr-001--monorepo-à-4-modules-go-isolés-en-boîte-noire-et-bijection-dag)** | Monorepo à 4 modules Go `1.26.1` isolés en boîte noire (`0` import croisé) avec graphes d'imports bijectifs (`9/7`, `11/13/4`, `9/10/5`, `10/22/2`) | Duplication contrôlée des feuilles `fibc` et `cert`/`oracle` plutôt qu'un `go.mod` racine partagé | `4` `internal/arch_test.go`, `NoNeighbor*Imports`, Règle 7 de [`verify_docs.go`](../../scripts/verify_docs.go) |
| **[`ADR-002`](#adr-002--politique-zéro-dépendance-tierce-go-et-c-sur-gpu-colab-et-cockpit)** | Zéro dépendance Go tierce (`0 go.sum`) sur `GPU/`, `Colab/`, `Cockpit/` (`3` directes max sur `CPU/`) et `0` lib dynamique C++ externe | Parseurs CLI manuels et appels système Linux `io_uring` directs au lieu de frameworks externes | `ZeroThirdPartyDeps`, `DependencyCeiling`, `readelf -d`, `govulncheck` (`0` CVE) |
| **[`ADR-003`](#adr-003--trames-binaires-canoniques-fibc-et-lucc-v1-et-notation-sci61-sans-base-10)** | Contrats binaires `"FIBC"` v1 et `"LUCC"` v1 (`24 + 8L` octets LE) + notation scientifique exacte `sci61` $O(1)$ sans conversion base 10 | Absence d'export décimal complet (impraticable au-delà de $10^8$), remplacé par `sci61` (`1..34` chiffres) et flux binaire | `NoBase10Residuals`, Règles 1 & 7 de [`verify_docs.go`](../../scripts/verify_docs.go), [`test-interop.ps1`](../../scripts/test-interop.ps1) |
| **[`ADR-004`](#adr-004--attestation-cryptographique-unifiée-titancert-v11--v12-et-statuts-honnêtes)** | Protocole `TitanCert v1.1/v1.2` (`Commit-Then-Challenge` `16..32` premiers 63b, Pell, Merkle `16 MiB`, Ed25519) et statuts `SEC-CERT-01` | Un `.cert.json` seul atteste la cohérence algébrique (`CERT_CONSISTENT_NOT_E2E_PROOF`), pas la relecture d'un `.fibc` complet | [`CPU/internal/cert/`](../../CPU/internal/cert/schema.go), [`GPU/internal/oracle/`](../../GPU/internal/oracle/oracle.go), `titancert-wasm` |
| **[`ADR-005`](#adr-005--routage-algorithmique-hybride-multi-régimes-cpu-3-paliers-et-gpu-r0r3)** | Calcul hybride adaptatif : `CPU/` `[]uint64` (Karatsuba → Fermat → NTT `3×64` ASM) et `GPU/` ($\mathcal{R}_0..\mathcal{R}_3$ NTT `15-smooth` + Toom OOC 3 étages) | Complexité interne multi-paliers compensée par l'optimalité de `< 1 ms` jusqu'à $N = 2{,}5 \times 10^{18}$ | Oracles `1B..500B`, preuves `Z3 QF_BV` (`42/42` `unsat`) |
| **[`ADR-006`](#adr-006--règle-d-08-zéro-empreinte-disque-résiduelle-et-double-profil-disque-ab)** | Zéro empreinte disque persistante par défaut (`D-08`, `PUNCH_HOLE` + purge) et double profil disque A (`C:` `~412 GiB`) / B (NVMe `>= 1 To`) | La conservation d'un `.fibc`/`.lucc` ou de checkpoints après succès exige un opt-in explicite (`-o`, `--keep-checkpoints`) | [`GPU/contracts/m2_ooc_test.go`](../../GPU/contracts/m2_ooc_test.go), `fibtitan campaign` |
| **[`ADR-007`](#adr-007--gouvernance-finops-0-cu--0-usd-par-défaut-et-baux-anti-orphelins)** | Politique `0 CU / 0 USD` par défaut, double barrière de consentement Colab/SSH, plafonds `--max-cu`/`--max-usd` et registre `leases.json` | Friction volontaire (confirmation modale/drapeau obligatoire) avant tout provisionnement cloud payant | `ZeroCUAutomatedGates`, [`Colab/internal/budget/budget.go`](../../Colab/internal/budget/budget.go) |
| **[`ADR-008`](#adr-008--cockpit-web-local-autonome-embarqué-par-goembed-sur-127001)** | Binaire unique `cockpit.exe` embarquant la SPA React `19` par `//go:embed -tags embed_web`, lié exclusivement à `127.0.0.1` (`0` Node, `0` CDN) | Application strictement mono-poste locale (non exposable en SaaS multi-locataire sans passerelle dédiée) | `SEC-CKP-01`, [`Cockpit/internal/webui/`](../../Cockpit/internal/webui/webui.go), Playwright `10/10` |
| **[`ADR-009`](#adr-009--streaming-temps-réel-fetch-sse-authentifié-et-intégrité-bigint)** | Flux temps réel via `fetch()` `ReadableStream` SSE portant `X-Cockpit-Token` (`0` `EventSource`, `0` cookie) et encodage `uint64 -> string` / `BigInt` | Client SSE personnalisé en TypeScript plutôt que l'API navigateur native `EventSource` | [`Cockpit/internal/api/sse.go`](../../Cockpit/internal/api/sse.go), [`Cockpit/web/src/lib/bigint.ts`](../../Cockpit/web/src/lib/bigint.ts) |
| **[`ADR-010`](#adr-010--exécution-zéro-shell-sec-exec-01-confinement-osroot-et-supervision-os)** | Exécution subprocess sans shell (`SEC-EXEC-01`), sanitisation `cmd.Env`, `6` poignées `*os.Root`, Nested Job Objects Windows et `wsl_supervisor.py` | Construction explicite des tableaux d'arguments et d'un superviseur Python stdlib dédié pour WSL2 | `NoShellInjection`, [`formal/tla/ProcessSupervision.tla`](../../formal/tla/ProcessSupervision.tla) |

---

## 2. Fiches détaillées des décisions transversales

### ADR-001 : Monorepo à 4 modules Go isolés en boîte noire et bijection DAG
- **Contexte** : faire coexister dans un même dépôt un moteur CPU (`x/sync`, `x/sys`, `rapid`), un moteur hybride Go/C++20/CUDA `0-dep`, un orchestrateur cloud et une application Web sans contaminer les graphes de dépendances ni compromettre la garantie `0 CU` locale.
- **Options écartées** : module `go.mod` racine unique (propagerait les dépendances de `CPU/` aux 3 modules `0-dep`) ; 4 dépôts Git distincts (dérive fréquente des contrats `FIBC`/`TitanCert` et des versions d'outils).
- **Décision** : maintenir 4 modules `go.mod` indépendants sans import croisé, verrouiller chaque DAG par bijection dans `arch_test.go` et vérifier la parité des feuilles miroirs par AST SHA-256 (`verify_docs.go` Règle 7) et `test-interop`.

### ADR-002 : Politique Zéro dépendance tierce Go et C++ sur `GPU/`, `Colab/` et `Cockpit/`
- **Contexte** : éliminer la surface CVE transitive et les échecs de liaison dynamique (`.so`) lors du déploiement à la volée sur WSL2, Google Colab ou VMs SSH hétérogènes (`x86_64`/`aarch64`).
- **Options écartées** : frameworks CLI/HTTP tiers (Cobra, Gin) et bibliothèques natives (`libgmp`, `liburing`, `libcufft`).
- **Décision** : interdire `go.sum` sur `GPU/`, `Colab/` et `Cockpit/` (`0` `package.json` dans `GPU/`), plafonner `CPU/` à `3` dépendances directes (`0` indirecte), lier statiquement `cudart` et bannir toute bibliothèque dynamique tierce via `readelf -d`.

### ADR-003 : Trames binaires canoniques `FIBC` et `LUCC` v1 et notation `sci61` sans base 10
- **Contexte** : la conversion décimale d'un résultat de plusieurs milliards de bits domine de plus d'un ordre de grandeur le temps de calcul et sature la mémoire.
- **Décision** : proscrire toute conversion base 10 des grands résultats, standardiser la trame binaire little-endian `24 + 8L` octets (`"FIBC"` v1, `"LUCC"` v1 et flux bi-trame `pair`) et calculer l'aperçu humain exact (`1..34` chiffres, *half-to-even*) en $O(1)$ par arithmétique d'intervalles `bf768` (`sci61`).

### ADR-004 : Attestation cryptographique unifiée `TitanCert v1.1 / v1.2` et statuts honnêtes
- **Contexte** : vérifier et comparer des calculs atteignant des dizaines de gigaoctets sans transférer les résultats bruts sur le WAN ni faire confiance aveuglément à un worker GPU ou distant.
- **Décision** : sceller un certificat JSON compact (`<= 4–6 Kio`) combinant protocole `Commit-Then-Challenge` (`16..32` premiers 63 bits CSPRNG post-engagement), `ExactBitlen` Q128, Binet 832 bits, Cassini, identité de Pell (`v1.2`), racine Merkle RFC 6962 (`16 MiB`) et Ed25519 opt-in, tout en distinguant `CERT_CONSISTENT_NOT_E2E_PROOF` de `VERIFIED_END_TO_END`.

### ADR-005 : Routage algorithmique hybride multi-régimes (`CPU` 3 paliers et `GPU` `R0..R3`)
- **Contexte** : aucun algorithme unique ne couvre efficacement $N = 0$ à $N = 2{,}5 \times 10^{18}$ sous contraintes RAM (`64 GiB`) et VRAM WDDM (`~12,25 GiB`).
- **Décision** : router dynamiquement dans `CPU/` entre Karatsuba, Fermat FFT (`<= 192M` limbes) et NTT `3×64` `5-smooth` (Direct ou Compact `< 48 GiB`), et dans `GPU/` entre $\mathcal{R}_0$ (`uint64`), $\mathcal{R}_1$ (`inproc` + Milestone DAG), $\mathcal{R}_2$ (feuille NTT `15-smooth` CPU/CUDA + `GPU-Garner`) et $\mathcal{R}_3$ (Out-of-Core Toom-2..6 / `SB2x2` sur `SlabFile` 3 étages).

### ADR-006 : Règle `D-08` zéro empreinte disque résiduelle et double profil disque A/B
- **Contexte** : les calculs Out-of-Core mobilisent des centaines de gigaoctets transitoires susceptibles de saturer le disque système Windows `C:` via le VHDX WSL2.
- **Décision** : imposer la garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`, perforer les dalles en vol (`FALLOC_FL_PUNCH_HOLE`), purger `100 %` des fichiers temporaires en sortie normale ou anormale (`D-08`) et distinguer formellement le Profil A (`C:` `~412 GiB` utiles) du Profil B (NVMe dédié `>= 1 To`).

### ADR-007 : Gouvernance FinOps `0 CU / 0 USD` par défaut et baux anti-orphelins
- **Contexte** : prévenir toute consommation accidentelle de Compute Units Google Colab ou de facturation horaire SSH, y compris lors d'un crash client ou d'un timeout proxy.
- **Décision** : imposer `0 CU / 0 USD` sur tous les chemins par défaut et tests, exiger une double barrière de consentement + plafond (`--max-cu` / `--max-usd`), suivre chaque session Colab dans `leases.json` avec libération à 3 tentatives et repli strictement décroissant des GPU.

### ADR-008 : Cockpit Web local autonome embarqué par `//go:embed` sur `127.0.0.1`
- **Contexte** : offrir une salle de contrôle graphique riche sans imposer Node.js, Electron, Docker ni connexion Internet à l'utilisateur final sous Windows 11 / Linux.
- **Décision** : compiler la SPA React `19` / TypeScript dans `cockpit.exe` via `//go:embed -tags embed_web` (avec mode `!embed_web` compilable à froid), écouter exclusivement sur `127.0.0.1` et bannir tout CDN externe.

### ADR-009 : Streaming temps réel `fetch()` SSE authentifié et intégrité `BigInt`
- **Contexte** : l'API standard `EventSource` ne permet pas d'envoyer un en-tête d'authentification anti-CSRF personnalisé (obligeant sinon à exposer un secret dans l'URL ou un cookie), et `JSON.parse` standard tronque les entiers `uint64 > 2^53 - 1`.
- **Décision** : diffuser les événements SSE sur `GET /api/v1/events` consommé par `fetch()` + `ReadableStream` avec l'en-tête `X-Cockpit-Token` (amorti à `<= 5 Hz`), encoder tous les `uint64` en chaînes décimales JSON et les manipuler exclusivement en `BigInt`.

### ADR-010 : Exécution zéro-shell (`SEC-EXEC-01`), confinement `os.Root` et supervision OS
- **Contexte** : l'orchestration multi-processus entre Windows 11, WSL2 et SSH expose aux injections shell, aux traversées de chemins et aux processus zombies lors d'annulations.
- **Décision** : interdire tout shell par analyse AST (`SEC-EXEC-01`), filtrer `cmd.Env` par liste blanche, confiner les accès disque via `6` poignées `*os.Root` et superviser l'extinction des arbres d'exécution par Windows Nested Job Objects et `wsl_supervisor.py` (`os.setsid()` + surveillance EOF `stdin`).

---

## 3. Fédération des 21 ADRs locales des modules

| Module | Répertoire | Plage et décisions majeures |
|---|---|---|
| **`CPU/`** (*FibCalc v6.0.0*) | [`../../CPU/docs/adr/`](../../CPU/docs/adr/) (`19` ADRs : `0001`–`0019` + gabarit `0000`) | Historique complet d'évolution du calculateur CPU, culminant avec [`0017`](../../CPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md) (hybride Fermat + NTT `3×64` à l'échelle `100B`), [`0018`](../../CPU/docs/adr/0018-ntt-asm-amd64-arm64.md) (`20` noyaux ASM NTT/Garner `amd64` BMI2/ADX & `arm64`, `0 zmm`) et **[`0019`](../../CPU/docs/adr/0019-native-uint64-stateless-rewrite.md)** (réécriture native `[]uint64` sans état global métier, réduction du DAG à `9/7`). |
| **`GPU/`** (*FibTitan*) | [`../../GPU/docs/adr/`](../../GPU/docs/adr/) (`2` ADRs : `0001`–`0002` + gabarit `0000`) | **[`0001`](../../GPU/docs/adr/0001-architecture-fibtitan.md)** (actes `D-01`..`D-10`, cœur Out-of-Core `K2` Toom/`SlabFile`, DAG `11/13/4`) et **[`0002`](../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)** (suite de Lucas $L(N)$, trame binaire `"LUCC"` v1, `TitanCert v1.2` et identité de Pell). |
