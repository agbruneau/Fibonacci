# `FibCockpit v1.3` (`Cockpit/`) — Cockpit Web Local Windows 11 pour `CPU/`, `GPU/` et `Colab/`

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [`CPU/` (`fibcalc`)](../CPU/README.md) · [`GPU/` (`fibtitan`)](../GPU/README.md) · [`Colab/` (`FibColab v1.0.0`)](../Colab/README.md) · **`Cockpit/` (`FibCockpit v1.3`, ici)**

`FibCockpit v1.3` (`module github.com/agbruneau/Fib/Cockpit`, Go `1.26.1`, **`0` dépendance tierce Go**, **`0` `go.sum`**) est l'interface Web locale du monorepo `Fib`. Elle réunit dans un seul exécutable autonome (`cockpit.exe`, avec SPA React `19+` / TypeScript / Vite `8+` embarquée par `//go:embed -tags embed_web`) le diagnostic matériel, la planification pré-vol, l'exécution multi-moteurs (`--sequence fib|lucas|pair`) avec progression temps réel SSE universelle (`stderr` `[worker]` sur `CPU`, `GPU` `inproc`/`cpu`/`cuda` et `Colab`/`SSH`), la gestion confinée des checkpoints OOC (`fibtitan-ckpt-v1`), la vérification cryptographique avec inspecteur visuel SVG **`MerkleProofTree`** (`TitanCert v1.1` / `v1.2`, trames `"FIBC"` v1 & `"LUCC"` v1, identité de Pell et RFC 6962), le pilotage `--provider ssh` (`USD/h`) et l'historique des calculs sur [`CPU/`](../CPU/README.md), [`GPU/`](../GPU/README.md) et [`Colab/`](../Colab/README.md) en boîte noire — sans aucun import Go croisé.

> **Politique `0 CU / 0 USD` par défaut & confinement local strict** : `cockpit.exe` écoute exclusivement sur `127.0.0.1:<port>` (hors-ligne absolu, `0` CDN, `0` télémétrie, `0` cookie). Le démarrage, le diagnostic (`doctor`/`auth-check`), la planification (`plan`), les builds locaux, la gestion des checkpoints, la vérification d'artefacts et **`100 %` des tests automatisés consomment `0 CU / 0 USD`**. Toute action distante payante exige une double barrière (`confirm_spend_cu: true` / `confirm_spend: true` + modale `<dialog>` native unifiée `ColabConfirmModal`, `--max-cu` défaut `10.0` / `1.0` pour `probe`, `--max-usd` défaut `5.00` borné `(0, 100.0]` et `--timeout <= 12h` sur SSH avec notice de résiliation manuelle fournisseur), et la politique disque **`D-08`** ne laisse par défaut `0 o` de `.fibc`/`.lucc` résiduel.

---

## Interface Web — Thème Black Dark Orange Brûlé & `7` vues

L'interface adopte une direction visuelle de salle de contrôle sobre, ergonomique et vérifiée WCAG AA/AAA (**Black Dark Orange Brûlé**, `7` fichiers CSS alignés sur `@layer reset, tokens, base, layout, components, views, utilities;`, `0` prop JSX `style={...}`, initialisation zéro-FOUC par `public/theme-init.js`) :

- **Thème `dark` par défaut (Black Dark Orange Brûlé)** : fond obsidienne `#09090b`, surfaces carbone `#111114` / `#17161a` / `#211e22`, bordures charbon-braise `#272329` / `#47362e`, texte ivoire chaud `#f5f2ed` (`> 17:1` AAA) / `#b8afa5` / `#92887d`, boutons CTA orange brûlé `#ea580c` / `#f97316` avec encre `#09090b` (`font-weight: 600`), accents texte/focus `#fb923c` / `#fdba74`, statuts sémantiques `#4ade80` / `#fbbf24` / `#f87171` / `#38bdf8`.
- **Thème `high-contrast` (`[data-theme="high-contrast"]`)** : noir pur `#000000`, surfaces `#0a0a0c` / `#121215`, bordures `2px` `#ff9f43`, texte `#ffffff` (`21:1` AAA), accents ambre brûlé `#ff9f43` / `#ffb347` (`>= 10:1` AAA), plus support intégral `@media (forced-colors: active)` et `@media (prefers-reduced-motion: no-preference)`.
- **Ergonomie temps réel** : barre latérale fixe (`240px`, repliable), bandeau supérieur persistant (`56px` : état SSE, santé des `3` moteurs, solde CU, compteur de sessions Colab avec bouton rouge `Stop all`, bascule thème), tiroir `JobsDrawer`, chiffres alignés `font-variant-numeric: tabular-nums` et annonces accessibilité (`aria-live="polite"`, `role="alert"`).

| Vue (hash) | Rôle principal |
|---|---|
| **`#dashboard`** | Découverte des `3` modules + `8` boutons de build local (`0 CU`, PGO `-pgo=auto` pour `CPU/`), `doctor` matériel (Windows + WSL2 `/var/tmp`, RTX 5080, profil disque `A`/`B`), statut/solde/orphelins Colab (`0 CU`) et `5` derniers jobs. |
| **`#studio`** | Studio comparatif multi-moteurs (`N` unique `0..2,5e18` en `BigInt`, liste ou plage, sélecteur `--sequence fib\|lucas\|pair`), pré-vol `POST /api/v1/plan`, `--merkle-chunk 16M` synchronisé, bascule `Colab (CU)` vs `SSH VM (USD/h)`, barres `<progress>` déterminées SSE universelles (`<= 5 Hz`) + console `LogViewer`, indicateur `Pell Identity OK/FAIL` et tableau comparatif. |
| **`#cpu`** | Pilotage expert `fibcalc` v6.0.0 (`fast`, `matrix`, `all`), `-sequence fib\|lucas\|pair`, `-list`/`-range` (canonisés en décimal pur), `-memory-limit <entier>[K\|M\|G\|T]` (NTT Compact automatique sous `< 48G`, `<= 32 Gio` à `100B`), `-gc-control`, seuils `-threshold`/`-fft-threshold` (`0` auto, `-1` désactivé) et `-strassen-threshold` (`0` auto), progression déterminée SSE (`-progress-stderr` pour `N >= 1M`) et `TitanCert v1.1 / v1.2`. |
| **`#gpu`** | Pilotage expert `fibtitan` (`doctor` Windows + WSL2 `/var/tmp`, simulateur `plan` `R0..R3` / `B_leaf_GPU` / Toom / `SB2x2`, `calc`/`list` avec `--sequence fib\|lucas\|pair` et progression SSE `inproc`/`cpu`/`cuda`, inventaire des checkpoints OOC `fibtitan-ckpt-v1` Windows + WSL2 avec reprise par ID confiné `resume_checkpoint_id` et purge `D-08` via `DELETE /api/v1/checkpoints/{id}`). |
| **`#colab`** | Planificateur hors-ligne `7` profils (`T4`, `L4`, `A100-40`, `A100-80`, `H100-80`, `G4-96`, `CPU`), sélecteur `--sequence fib\|lucas\|pair`, bascule **`Colab (CU)`** vs **`SSH VM (USD/h, <= 12h)`** (`--provider ssh`, `--hourly-rate-usd`, `--max-usd <= 100.0`, `--remote-work-dir`, reprise OOC), `probe`/`run`/`cross-verify` gardés par `<dialog>` natif unifié `ColabConfirmModal` (`CU`/`USD`, `Esc`, `autofocus` sur `Annuler`), progression distante SSE, sessions (`up`/`url`/`stop`) et coupe-circuits `0 CU` (`--orphans`, `--all`). |
| **`#verify`** | Explorateur d'artefacts confinés (`certs`, `exports` `.fibc`/`.lucc`, `contracts` RO `fib_*.fibc` & `lucas_*.lucc`), `fibtitan verify` / `fibcalc -verify` (avec `boundary_sha256` et `lucas_boundary_sha256`), inspecteur visuel SVG pur **`MerkleProofTree`** (`--verify-merkle-chunk`, RFC 6962, `0` style JSX inline, `dark` + `high-contrast`), `fibcalc -verify <c1> -compare-cert <c2> -machine`, inspecteur `TitanCert v1.1 / v1.2` (`BigInt`, badge `Sequence` + `Pell Identity OK/FAIL`) et téléchargement par ticket `30s`. |
| **`#history`** | Historique JSONL persistant des jobs mathématiques (`compute` uniquement, hors builds), badge `Sequence` + `Pell Identity OK/FAIL`, filtres, graphique SVG natif (`role="img"` + `<title>`) et export JSON/CSV. |

---

## Architecture (`10/22/2` DAG, `0-dep` Go & `//go:embed`)

- **Clean Architecture verrouillée (`internal/arch_test.go`)** : exactement **`10` paquets Go** (`cmd/cockpit`, `internal/api`, `internal/webui`, `internal/scheduler`, `internal/discovery`, `internal/adapters`, `internal/artifacts`, `internal/store`, `internal/domain`, `internal`), **`22` arêtes dirigées exactes** et **`2` feuilles zéro-import interne** (`internal/webui` pour les assets embarqués et `internal/domain` pour les DTOs purs `uint64 -> string` et `wslpath.go`).
- **API `/api/v1/*` (`22` routes : `21` REST + `1` SSE), contrats `error_code` & streaming SSE universel (`internal/api/`)** : `20` routes cœur (`19` REST + `1` SSE `GET /api/v1/events`) + **`GET /api/v1/checkpoints`** (#21) et **`DELETE /api/v1/checkpoints/{id}`** (#22, `204 No Content`, confinement par **`6` poignées `*os.Root`** dans `artifacts` dont `leases/`, + `1` poignée `*os.Root` `history/` dans `store`, + `wsl_supervisor.py`), taxonomie de **`16` `error_code` canoniques** (`internal/domain/errors.go` / `exitnorm.go` synchronisés avec `web/src/types/api.ts`), progression `stderr` `[worker]` unifiée sur les `4` cibles avec throttling SSE `>= 200 ms` (`<= 5 Hz`) par `(job_id, target_id)` et émission terminale garantie, et décodage structuré `merkle_proof` sur `POST /api/v1/verify`.
- **Zéro dépendance tierce Go** : `go.mod` ne contient aucune ligne `require` (`0` `go.sum`, `net/http` stdlib Go `1.26` avec `http.CrossOriginProtection` et `http.NewResponseController`).
- **Empaquetage binaire unique (`//go:embed`)** :
  - `-tags embed_web` (`internal/webui/embed_prod.go`) embarque `internal/webui/dist` produit par `pnpm --dir web build` : **aucun runtime Node n'est requis** pour exécuter `cockpit.exe`.
  - Sans tag (`internal/webui/embed_dev.go`), `go build ./...`, `go vet ./...` et `go test -race ./...` passent sur un clone frais avant tout build frontend.
- **Pont Windows 11 $\leftrightarrow$ WSL2, teardown coopératif & arrêt `CTRL_CLOSE_EVENT` `< 3 s`** :
  - Routage natif Windows pour `fibcalc.exe` (pur Go PGO `-pgo=auto`), `fibtitan.exe` (`R0`/`R1`) et `fibcolab.exe` ; routage WSL2 pour `fibtitan-cpu` et `fibtitan-cuda` avec spill/checkpoints strictement en **`ext4` natif `/var/tmp/fibcockpit/`** (jamais `/mnt/c/...`).
  - Arrêt garanti sans orphelins : **Windows Nested Job Objects** (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, `allowedProcs` strictement limité à `procSetInformationJobObject`), environnement enfant filtré par **`cmd.Env` allowlist**, superviseur Python stdlib embarqué (`internal/adapters/embedded/wsl_supervisor.py`, `--grace-seconds`, normalisation `realpath`/`commonpath` + `shutil.rmtree` strict, `os.setsid()` + watchdog `EOF` `stdin` + inventaire/purge confinés `--list-checkpoints` / `--cleanup-only`) pour WSL2, et `CREATE_NEW_PROCESS_GROUP` + `CTRL_BREAK_EVENT` (`35s` de grâce `SessionLease`, garde `!parsed` *fail-closed* dans `colab.go` + filet `fibcolab stop -s <name>` / `--orphans`) pour Colab.
  - Sur signal OS (`SIGINT` / `SIGTERM` incluant `CTRL_CLOSE_EVENT` Windows), fermeture immédiate de `SSEHub` (`< 50 ms`) puis arrêt **en parallèle** de `httpSrv.Shutdown` et `sched.Shutdown` avec persistance synchrone de l'état `CANCELED` dans `history/jobs.jsonl` en `< 500 ms` (cycle complet mesuré `< 3 s`, `0` nouvel appel Win32).
- **Ordonnanceur, fuzzing & couverture (`2026-12-30`)** : verrous `gpuLocalSem`, `heavyLocalSem` (`N > 50M`), `colabSem` et `engineBuildMu` (`RWMutex` anti-verrou `.exe` Windows) ; tous les `uint64` / `[]uint64` API et SSE sérialisés en `json:",string"` et manipulés via `BigInt()` côté TypeScript ; `--merkle-chunk 16M` synchronisé entre les `3` moteurs ; **`2` fuzzers `testing.F` `0-dep`** ; couverture mesurée **`92,0 %`** Go (`domain` `98,6 %`, `artifacts` `95,3 %`, `scheduler` `97,3 %`), Vitest `57/57` (`93,81 %`) et Playwright E2E `10/10` (`0 CU / 0 USD`).

---

## Prérequis

- **Go `>= 1.26.1`** + compilateur C (`gcc`/`clang`, `CGO_ENABLED=1`) pour `-race` ; outils qualité épinglés dans [`scripts/tools.env`](scripts/tools.env) (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`).
- **Node `>= 22`** et **`pnpm`** : requis **uniquement** pour compiler, linter et tester le frontend (`Cockpit/web/`) ; zéro dépendance Node à l'exécution de `cockpit.exe`.
- **WSL2 Ubuntu** (recommandé sur Windows 11) : optionnel pour `CPU/` natif Windows et `GPU/ inproc`, requis pour `fibtitan-cpu`, `fibtitan-cuda` et `Colab/` (`google-colab-cli` ADC).
- **Playwright** : Chromium (`pnpm --dir web exec playwright install chromium`) ou Microsoft Edge / Google Chrome déjà présents sous Windows 11 pour la suite E2E locale.

---

## Démarrage rapide & Portes qualité (`0 CU`)

### Windows 11 (PowerShell 5.1)

```powershell
# Depuis C:\Github\Fibonacci\Cockpit
# 1. Compiler le frontend et le binaire autonome embarqué (-tags embed_web)
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go build -tags embed_web -trimpath -o build\cockpit.exe ./cmd/cockpit

# 2. Lancer FibCockpit sur 127.0.0.1:8787 et ouvrir le navigateur (0 CU)
.\build\cockpit.exe --open
# Drapeaux utiles : --addr 127.0.0.1:8787  --repo-root ..  --data-dir <dir>  --open  --version

# 3. Porte qualité complète Windows 11 (Go -race + Frontend pnpm + embed_web + Playwright E2E, 0 CU)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1

# 4. Variante backend Go seule (validation rapide sans rebuild frontend, 0 CU)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\check.ps1 -GoOnly
```

### Linux / WSL2 Ubuntu

```bash
# Depuis /mnt/c/Github/Fibonacci/Cockpit (WSL2 local sans Node Linux natif)
# check.sh rejette explicitement les shims Windows /mnt/* pour pnpm et exécute Go + py_compile (0 CU)
bash scripts/check.sh --go-only

# Sur Linux natif (avec Node >= 22 + pnpm Linux) : porte complète Go + Frontend + E2E (0 CU)
bash scripts/check.sh
# Ou via Makefile :
make check
```

---

## Garanties de sécurité & politique `0 CU`

- **Boucle locale stricte (`SEC-CKP-01`)** : refus de démarrer (`ExitUsage = 2`) sur toute adresse autre que `127.0.0.1`, `localhost` ou `::1`.
- **Auth & anti-CSRF (`SEC-CKP-02`)** : allowlist `Host`, jeton CSPRNG `256` bits en `<meta name="cockpit-token">` (`Cache-Control: no-store`) vérifié en temps constant (`X-Cockpit-Token`) sur tous `/api/v1/*` (hors `GET /api/v1/health` et téléchargement par ticket `30s`) — y compris le flux **`fetch()` streaming SSE** `GET /api/v1/events` (`0` `EventSource`, `0` cookie, `0` secret en URL) — et `net/http.CrossOriginProtection` + `Origin`/`Sec-Fetch-Site` sur les mutations ; téléchargements protégés par ticket à usage unique `30s`.
- **CSP stricte & confinement (`SEC-CKP-03`..`05`)** : `default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'` + `X-Frame-Options: DENY`, `nosniff`, `no-referrer`, `CORP`/`COOP`/`Permissions-Policy` ; confinement Windows par **`6` poignées `*os.Root`** (`certs/`, `exports/`, `spill/`, `checkpoints/`, `leases/`, `GPU/contracts/` RO), **`cmd.Env` allowlist**, **Windows Nested Job Objects**, spill WSL2 `ext4` `/var/tmp/fibcockpit/` gardé par `wsl_supervisor.py` (`--grace-seconds`, `realpath`/`commonpath`), garde **`!parsed` *fail-closed*** (`colab.go`), **`16` `error_code` canoniques**, zéro shell (`SEC-EXEC-01`), tampons `stdout`/`stderr` bornés et **`2` fuzzers `testing.F` `0-dep`**.
- **Garde-fou CU / USD (`EF-CKP-08`, `SEC-P2-02`)** : `0 CU / 0 USD` hors consentement explicite (`confirm_spend_cu: true` + `gpu_tier` + `max_cu` `(0, 50.0]` défaut `10.0` + `burn_rate` sur tiers non mesurés pour Colab ; `confirm_spend: true` + `hourly_rate_usd > 0` + `max_usd` `(0, 100.0]` défaut `5.00` + `timeout_sec <= 43200` + validation stricte anti-injection `-` pour SSH), boutons permanents `Stop session` / `Purger orphelins` / `Stop all` à `0 CU`, et arrêt automatique `fibcolab stop` en cas d'annulation ou de fermeture du serveur.

---

## Références

- Architecture technique détaillée : [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)
- Guide du monorepo `Fib` : [`../README.md`](../README.md)
- Moteurs pilotés en boîte noire : [`../CPU/README.md`](../CPU/README.md) · [`../GPU/README.md`](../GPU/README.md) · [`../Colab/README.md`](../Colab/README.md) ([`Colab/docs/ARCH.md`](../Colab/docs/ARCH.md), [`Colab/docs/CONTRACTS.md`](../Colab/docs/CONTRACTS.md))
