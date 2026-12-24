# PRD — `FibCockpit` (`Cockpit/`) : Cockpit Web Local Windows 11 pour Piloter `CPU/`, `GPU/` et `Colab/`

| Métadonnée | Valeur normative |
|---|---|
| **Titre** | Product & Engineering Requirements Document (PRD) — `FibCockpit` (`Cockpit/`) |
| **Version & Date** | **`1.2`** · `2026-12-24` |
| **Statut** | **Implémentée & validée (`v1.2`, thème normatif Black Dark Orange Brûlé, jalons `K0`–`K4`, QA E2E Playwright & audit visuel complétés à `0 CU`)** |
| **Architecture retenue** | **Option A** : serveur HTTP/SSE en Go `1.26.1` (`module github.com/agbruneau/Fib/Cockpit`, **`0` dépendance tierce Go**, **`0` `go.sum`**) + SPA React `19+` / TypeScript / Vite `8+` (`pnpm`) embarquée dans un binaire unique `cockpit.exe` via `//go:embed` (`-tags embed_web`) |
| **Plateforme cible** | **Laptop Windows 11 (`amd64`) + WSL2 Ubuntu** (également compilable et testable sous Linux/WSL2) ; écoute stricte **`127.0.0.1:<port>`**, hors-ligne absolu (`0` CDN) |
| **Moteurs pilotés (boîte noire)** | [`../CPU/`](../CPU/README.md) (**FibCalc** / `fibcalc`), [`../GPU/`](../GPU/README.md) (**FibTitan** / `fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`) et [`../Colab/`](../Colab/README.md) (**FibColab** / `fibcolab`) |
| **Contrat d'isolation** | **`0` import Go depuis `CPU`, `GPU` ou `Colab`**, **`0` modification de code de production dans `CPU/`, `GPU/` ou `Colab/`** (seul ajout en `K4` de `"github.com/agbruneau/Fib/Cockpit"` dans `neighborModulePrefixes` des 3 fichiers de test [`CPU`](../CPU/internal/invariants_test.go), [`GPU`](../GPU/internal/invariants_test.go) et [`Colab`](../Colab/internal/invariants_test.go) pour verrouiller l'isolation bidirectionnelle), préservation intégrale des gardes `0 CU` |
| **Politique budgétaire & disque** | **`0 CU` au démarrage, en diagnostic, en planification et dans `100 %` des tests automatisés** ; lancement Colab opt-in protégé par double barrière (`confirm_spend_cu` + `--max-cu`, défaut `10.0` aligné sur `fibcolab`, `1.0` pour `probe`) ; politique défaut **`D-08`** (`0 o` `.fibc` résiduel, seuls statistiques et `TitanCert <= 4 Kio` conservés ; racines Windows confinées par `os.Root`, spill/checkpoints WSL2 confinés en `ext4` natif `/var/tmp/fibcockpit/`) |
| **Outils épinglés** | Go `>= 1.26.1` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0` — synchronisation actuellement 3-way dans [`../scripts/check.ps1`](../scripts/check.ps1) et [`../scripts/check.sh`](../scripts/check.sh), portée en **4-way au jalon `K4`**) ; Node `>= 22` (`v26.15.1` vérifié Windows) + `pnpm` (`v11.10.0` vérifié Windows) requis **uniquement au build/tests frontend** (zéro runtime Node à l'exécution de `cockpit.exe` ; voir §8.1–§8.2 pour le comportement WSL2 sans Node Linux natif) |
| **Discipline épistémique** | **`[VÉRIFIÉ]`** : contrat vérifié dans le code source actuel de `CPU/`, `GPU/`, `Colab/` et de la racine · **`[À VALIDER EN RUNTIME]`** : comportements dépendants de l'OS Windows 11 / WSL2 à prouver sur le binaire exécuté (`K1`–`K4`) |

---

## 1. Vision Produit, Périmètre & Principes Architecturaux

### 1.1 Problème résolu

Le monorepo [`Fib`](../README.md) réunit trois modules autonomes aux interfaces CLI, formats de sortie et contraintes d'exécution distincts :

- **`CPU/` (`fibcalc`)** : binaire natif Windows ou Linux/WSL2, 4 algorithmes (`fast`, `matrix`, `fft`, `gmp` opt-in), calibration (`-calibrate`, `-calibration-profile`, `-auto-calibrate`), `TitanCert v1.1` (`-merkle-chunk 16M` par défaut), entrée `-n` strictement décimale (sans suffixes `K/M/B/G/T` ni `_`), `-memory-limit <entier>[K|M|G|T]`, sortie texte `-machine` (sans `-json`, `0` progression granulaire en `-machine -q`), défaut `-algo all` et `-timeout 5m`, codes de sortie propres `{0, 1, 2, 3, 4, 130}` ([`../CPU/internal/apperrors/errors.go`](../CPU/internal/apperrors/errors.go) `[VÉRIFIÉ]`).
- **`GPU/` (`fibtitan`)** : orchestrateur natif Windows (`R0`/`R1` in-process) + exécution WSL2 obligatoire pour les workers C++20 (`fibtitan-cpu`) et CUDA (`fibtitan-cuda`, `R2`/`R3`, spill/checkpoints OOC obligatoirement sur **`ext4` natif** hors `/mnt/c`), sortie `--json` structurée contenant des **`uint64` JSON bruts** ([`../GPU/internal/cli/run.go`](../GPU/internal/cli/run.go) `[VÉRIFIÉ]`), défaut `--merkle-chunk 0`, défaut `--timeout 120m`, codes `ARC-07` `{0, 2, 3, 4, 5}` (avec `fibtitan plan --json` retournant `stdout` vide en code `4` si le plan échoue).
- **`Colab/` (`fibcolab`)** : orchestrateur distant opt-in via WSL2 et `google-colab-cli` (`--auth=adc`), 7 profils (`T4`, `L4`, `A100-40`, `A100-80`, `H100-80`, `G4-96`, `CPU`), sortie `--json` déjà sérialisée en `json:",string"` ([`../Colab/internal/report/report.go`](../Colab/internal/report/report.go) `[VÉRIFIÉ]`), défaut `--merkle-chunk 16M`, codes `ARC-07` `{0, 2, 3, 4, 5}`, plafond `--max-cu` (`10.0` par défaut dans [`../Colab/internal/budget/budget.go`](../Colab/internal/budget/budget.go) `[VÉRIFIÉ]`, max `50.0`), `--burn-rate` obligatoire sur les tiers non mesurés (`T4`, `G4`, `H100`, `none`) et gestion des sessions/orphelins (`leases.json`).

**`FibCockpit` (`Cockpit/`)** fournit une interface Web locale unique sur Windows 11 permettant d'observer l'état du matériel et du solde Colab (`0 CU`), planifier un calcul avant de le lancer, exécuter et comparer les 3 moteurs en temps réel (SSE par `fetch()` streaming), inspecter les certificats `TitanCert v1.1` / trames `"FIBC"` v1 et garder un historique consultable — le tout empaqueté dans **un seul exécutable `cockpit.exe`** sans modifier le code de production d'aucun moteur.

```mermaid
flowchart LR
    subgraph BROWSER["Navigateur Windows 11 (Edge / Chrome — Hors-ligne strict, CSP 'self')"]
        SPA["SPA React 19+ / TypeScript (BigInt, 0 style inline JSX)"]
        SSE["fetch() streaming SSE /api/v1/events (ReadableStream + X-Cockpit-Token)"]
    end

    subgraph SERVER["cockpit.exe — Serveur Go 1.26.1 (127.0.0.1:<port>, 0 dep Go)"]
        API["internal/api (ServeMux, CrossOriginProtection, Host/Token, DTOs uint64->string)"]
        WEB["internal/webui (//go:embed dist/** via -tags embed_web)"]
        SCH["internal/scheduler (FIFO + gpuLocalMu / heavyLocalMu / colabMu + RWMutex build)"]
        DISC["internal/discovery (sonde 0 CU binaires, WSL2, 9 builds liste blanche)"]
        ADP["internal/adapters (cpu, gpu, colab, exitnorm, Job Object / wsl_supervisor.py / CTRL_BREAK)"]
        ART["internal/artifacts (os.Root Windows + spill WSL2 /var/tmp + tickets 30s)"]
        STO["internal/store (JSONL atomique compute + index mémoire)"]
    end

    subgraph ENGINES["Exécution boîte noire (0 shell, 0 import interne)"]
        WINCPU["Windows : CPU/build/fibcalc.exe"]
        WINGPU["Windows : GPU/build/fibtitan.exe (R0/R1)"]
        WSL["WSL2 (wsl.exe -e /usr/bin/python3 -I) : fibtitan Linux + fibtitan-cpu / fibtitan-cuda / fibcalc-gmp"]
        COL["Windows ou WSL2 : fibcolab (.exe) -> colab CLI (opt-in CU)"]
    end

    SPA <-->|"REST JSON + X-Cockpit-Token"| API
    SSE <---|"fetch() text/event-stream + X-Cockpit-Token + Last-Event-ID"| API
    BROWSER <---|"GET / (SPA + theme-init.js via API)"| API
    API --> WEB
    API --> SCH
    API --> DISC
    API --> ART
    API --> STO
    SCH --> ADP
    SCH --> ART
    SCH --> STO
    ADP --> WINCPU
    ADP --> WINGPU
    ADP --> WSL
    ADP --> COL
```

### 1.2 Non-objectifs explicites

1. **Aucune logique mathématique Fibonacci dans `Cockpit/`** : ni `math/big`, ni FFT/NTT, ni calcul de résidus ou vérification cryptographique réimplémentée — toute vérification passe par `fibtitan verify` ou `fibcalc -verify` (et `fibcalc -verify <c1> -compare-cert <c2> -machine` pour la comparaison).
2. **Aucune exposition réseau** : `Cockpit` est un outil mono-utilisateur local sur `127.0.0.1`. Aucun mode multi-tenant, aucune authentification distante, aucun bind `0.0.0.0`.
3. **Aucune dépendance tierce Go ni CGO requis à l'exécution** : `Cockpit/go.mod` n'a aucune ligne `require` (pas de `go.sum`, pas de SQLite CGO, pas de framework HTTP externe — `net/http` de Go `1.26` suffit).
4. **Aucune requête réseau externe côté navigateur** : polices système, icônes SVG inline, graphiques SVG natifs légers, `0` CDN, `0` télémétrie.
5. **Aucun couplage de production inverse** : ni `CPU/`, ni `GPU/`, ni `Colab/` n'importent `Cockpit/` ni ne nécessitent de modification de code de production (seul l'ajout de `"github.com/agbruneau/Fib/Cockpit"` dans `neighborModulePrefixes` de leurs 3 `invariants_test.go` est planifié en `K4`).

---

## 2. Exigences Fonctionnelles (`EF-CKP-01` à `EF-CKP-12`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-CKP-01`** | **Découverte & build local des 3 moteurs (`0 CU`)** | Détecter automatiquement la présence et la fraîcheur des binaires `fibcalc` (Windows, WSL2, `fibcalc-gmp`), `fibtitan` (Windows + WSL2), `fibtitan-cpu`, `fibtitan-cuda` (WSL2) et `fibcolab` (Windows + WSL2), ainsi que `wsl.exe` et `go`. Proposer `POST /api/v1/build/{target}` sur une liste blanche stricte de **9 cibles** (`cpu-win`, `cpu-wsl`, `cpu-gmp`, `gpu-win`, `gpu-wsl`, `gpu-cpu`, `gpu-cuda`, `colab-win`, `colab-wsl`) sans shell, avec résolution Go `>= 1.26.1` dans `~/go/pkg/mod/golang.org/toolchain@...` sous WSL2 et streaming des logs en SSE. |
| **`EF-CKP-02`** | **Diagnostic matériel, disque & solde Colab (`0 CU`)** | Exposer `GET /api/v1/doctor` agrégeant : (1) `fibtitan doctor --json` Windows natif et, si WSL2 présent, WSL2 avec **`--spill-dir /var/tmp`** (sonde `ext4` natif + `min(statfs(ext4), statfs("/mnt/c"))`, profil disque `A`/`B`, GPU NVIDIA et chemins workers), et (2) `fibcolab auth-check --json` (`colab` version, email, 4 scopes ADC, solde `usage_balance_cu`, taux `usage_rate_cu_hour`, sessions actives et orphelines `fc-*`). |
| **`EF-CKP-03`** | **Planification pré-vol unifiée (`0 CU`)** | Exposer `POST /api/v1/plan` pour un indice strict `N` (`0..2_500_000_000_000_000_000`, chaîne décimale ou suffixée `K/M/B/G/T`) : route `fibtitan plan <N> --json` vers **WSL2 (`--spill-dir /var/tmp`)** si `N > 50M` ou moteur `cpu`/`cuda`, et sur code de sortie non nul avec `stdout` vide classe `stderr` pour retourner **HTTP `200`** avec `GPUPlanDTO{ok: false, reason, bitlen, limbs, result_bytes}` calculés en $O(1)$ (parité avec `fibcolab plan`). Appelle `fibcolab plan <N> --gpu-profile <...> --mode <...> --json` (7 profils) et estime `bitlen`/`limbs`/`S_FIBC` + budget mémoire pour `CPU/`. |
| **`EF-CKP-04`** | **Studio d'exécution multi-moteurs & streaming SSE** | Exposer `POST /api/v1/jobs` lançant `1` à `N` cibles parmi `cpu:fibcalc`, `gpu:inproc`, `gpu:cpu`, `gpu:cuda`, `colab:probe`, `colab:gpu`, `colab:cpu`, `colab:cross-verify` sur un même `N` ou en mode liste/plage (`n1,n2,...` sur `CPU`+`GPU` ; `A..B` sur `CPU`, avec expansion optionnelle `<= 64` termes sur `GPU`). Par défaut (**`D-08`**) : `--format sci` + attestation `TitanCert v1.1` (`<= 4 Kio`, **`--merkle-chunk 16M` synchronisé sur les 3 moteurs**) dans `certs/`, `0 o` `.fibc` résiduel ; les certificats de `fibtitan list` (`ListJSONReport.Items[i].Certificate`) sont éclatés en fichiers unitaires `<job_id>_n<N>.cert.json` (`<= 4 Kio`) ; export `.fibc` opt-in vers `exports/`. Diffusion en temps réel via **`fetch()` streaming SSE** sur `GET /api/v1/events`. |
| **`EF-CKP-05`** | **Ordonnanceur, `job_kind` et verrous de ressources (`scheduler`)** | Protéger la stabilité du laptop Windows 11 : (1) `gpuLocalMu` : au plus `1` job `gpu:cuda` local simultané (RTX 5080 Laptop `16 Go` VRAM physiques, budget WDDM utile `~12–14 Go`) ; (2) `heavyLocalMu` : sérialise les calculs locaux `N > 50M` (`cpu:fibcalc`, `gpu:cpu`, `gpu:cuda`) ; (3) `colabMu` : au plus `1` job Colab actif simultané (quota `1` GPU Colab) ; (4) `engineBuildMu` (`RWMutex` par moteur `cpu`/`gpu`/`colab`) : empêche tout build concurrent (`Lock`) pendant un calcul actif (`RLock`), évitant les verrous `.exe` sous Windows. Distinguer `job_kind: "compute" \| "build"` (file FIFO bornée `maxQueued = 32`, annulation `POST /api/v1/jobs/{id}/cancel`). |
| **`EF-CKP-06`** | **Pilotage expert `CPU/` (`FibCalc`)** | Exposer les options réelles de [`../CPU/internal/config/config.go`](../CPU/internal/config/config.go) `[VÉRIFIÉ]` : `-algo fast\|matrix\|fft\|all\|gmp` (**toujours explicite**, défaut cockpit `fast`), `-timeout` (**toujours explicite**), `-n <decimal>` (décimal pur strict sans `K/M/B/G/T` ni `_`), `-memory-limit <entier>[K\|M\|G\|T]` (sans `GiB`/`MB`/décimales), `-gc-control`, `-list` / `-range` (**jamais** avec `-cert-out` ni `-compare-cert`, sinon exit `4`), `-threshold` / `-fft-threshold` / `-strassen-threshold`, `-calibrate`, `-calibration-profile`, `-auto-calibrate`, `-cert-out` (sur `N` unique), `-merkle-chunk` (défaut `16M`), `-challenge-primes`, `-format sci -machine -q` (**sans `-d`**). Extraire les métriques exactes du `TitanCert v1.1` JSON (`uint64 -> string`) sur `N` unique, chronométrer en Go sur `-list`/`-range`, et documenter **`0` progression granulaire** sur `fibcalc`. |
| **`EF-CKP-07`** | **Pilotage expert `GPU/` (`FibTitan`)** | Exposer les options réelles de [`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go) `[VÉRIFIÉ]` : `calc` / `list`, `--engine auto\|inproc\|cpu\|cuda`, `--compact auto\|off\|sb2\|sb3`, `--leaf-limbs`, `--punch-hole` / `--no-punch-hole`, `--challenge-primes 16..32`, `--merkle-chunk` (défaut `16M` explicite), `--verify-merkle-chunk`, `-p` / `--precision`, `--checkpoint-policy auto\|half\|quarter\|all\|off`, `--resume`, `--keep-checkpoints` (dossier WSL2 `ext4` `/var/tmp/fibcockpit/checkpoints/<job_id>`, auto-purgé `D-08` sauf `--keep-checkpoints`), `--threads`, `--timeout`. **Invariants adaptateur** : ne jamais combiner `-o` et `--format sci` (rejeté en code `2` `[VÉRIFIÉ]`), **ne pas passer `-q`** sur `cpu`/`cuda` pour streamer `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` sur `stderr` vers SSE `target.progress` (`inproc` sans progression granulaire), router `cpu`/`cuda` (et `auto` avec `N > 50M` ou `--leaf-limbs > 0`) vers WSL2 avec `--spill-dir /var/tmp/fibcockpit/spill/<job_id>` (jamais `/mnt/c/...`). |
| **`EF-CKP-08`** | **Pilotage expert `Colab/` (`FibColab`) & garde-fou CU** | Exposer `auth-check`, `plan`, `probe` (`colab:probe`), `run`, `cross-verify`, `session` (`up`/`status`/`url`/`stop`) et `stop` (`-s` / `--orphans` / `--all`), les **7 profils** (`T4`, `L4`, `A100-40`, `A100-80`, `H100-80`, `G4-96`, `CPU`), ainsi que `burn_rate`, `fallback_tier`, `fallback_cpu`, `high_mem`, `allow_unmeasured`, `remote_fibc_verify`, `checkpoint`, `session` / `keep_session` (réutilisation d'une session `up`), `merkle_chunk` (défaut `16M`), `export_notebook`, `cpu_algo`, `precision`, `challenge_primes` et `lease_file` (`ttl_sec` converti en `<N>s`). Le backend **refuse (`400 Bad Request`)** toute requête payante si `confirm_spend_cu != true`, si `gpu_tier` est vide ou hors `{A100, L4, T4, G4, H100, none}`, si `max_cu` est hors `(0, 50.0]` (défaut **`10.0`**, `1.0` pour `probe`), ou si `burn_rate` manque sur `T4`/`G4`/`H100`/`none` (hors `allow_unmeasured`). L'UI impose la modale `<dialog>` native `ColabConfirmModal` + boutons `0 CU` permanents (`Stop session`, `Purger orphelins`, `Arrêt d'urgence`). |
| **`EF-CKP-09`** | **Vérification & comparaison d'artefacts (`FIBC` v1 / `TitanCert v1.1`)** | Exposer `POST /api/v1/verify` (gérant les deux formats : `fibtitan verify --json` en JSON sans `boundary_sha256` et `fibcalc -verify` en texte `key=value` avec `boundary_sha256`, cible par identifiant confiné dans `exports/`, `certs/` ou `contracts/` RO) et `POST /api/v1/compare-certs` invoquant **toujours `fibcalc -verify <cert1> -compare-cert <cert2> -machine` sans `-q`** (jamais `-compare-cert` seul). Restituer sans ambiguïté le statut de preuve exact (`VERIFIED_END_TO_END`, `LOCAL_FIBC_VERIFIED_END_TO_END`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `CERT_CONSISTENT_NOT_E2E_PROOF`, `REMOTE_CERT_CONSISTENT`). |
| **`EF-CKP-10`** | **Historique persistant & export (`store`)** | Enregistrer chaque job mathématique (`job_kind == "compute"`, hors jobs `"build"`) terminé/échoué/annulé dans `<dataDir>/history/jobs.jsonl` par écriture atomique protégée par mutex (rotation automatique au-delà de `5 000` entrées ou `20 Mio`), avec filtres (`engine`, `status`, `min_n`, `max_n`) et export JSON/CSV (tous les grands entiers en chaînes décimales). |
| **`EF-CKP-11`** | **Sérialisation `uint64 -> string` & normalisation des codes de sortie** | Décoder les sorties JSON natives (`fibtitan` et `TitanCert` `fibcalc` en `uint64` bruts, `fibcolab` en `uint64` chaînes) dans des structs Go typées, puis exposer **exclusivement des chaînes décimales (`json:",string"`)** pour tous les `uint64` / `[]uint64` et compteurs d'avancement/durée dans les réponses REST et événements SSE (`n`, `bitlen`, `limbs`, `low_limbs`, `top_limbs`, `challenge_primes`, `residues`, `*_bytes`, `*_ms`, `uptime_ms`, `step`, `total`, `local_cu_cost`). Normaliser les codes de sortie vers l'enum canonique (§6.3). |
| **`EF-CKP-12`** | **Ergonomie Windows 11 & arrêt gracieux** | Binaire `cockpit.exe` autonome (`--addr 127.0.0.1:8787`, `--repo-root`, `--data-dir`, `--open`, `--version`). Au `SIGINT`/`SIGTERM`, rejeter de nouveaux jobs, annuler les jobs locaux (Job Object Windows + fermeture `stdin` `wsl_supervisor.py` en WSL2) et interrompre coopérativement `fibcolab.exe` (`CTRL_BREAK_EVENT`, `35s` de grâce pour `SessionLease`) avec filet inconditionnel `fibcolab stop -s <name>` puis `fibcolab stop --orphans` avant arrêt du serveur HTTP. |

---

## 3. Exigences Non-Fonctionnelles & Sécurité Locale (`SEC-CKP-01` à `SEC-CKP-08`)

1. **`SEC-CKP-01` — Liaison strictement loopback (`127.0.0.1` / `[::1]`)** :
   - Au démarrage, `cmd/cockpit` résout l'hôte de `--addr` et **refuse de démarrer** (`ExitUsage = 2`) si l'adresse n'est pas strictement loopback (`127.0.0.1`, `localhost`, `::1`).
2. **`SEC-CKP-02` — Défense CSRF, DNS Rebinding, Auth unifiée & Tickets de téléchargement** :
   - Chaque middleware vérifie en premier la liste blanche `Host` (`127.0.0.1:<port>`, `localhost:<port>`, `[::1]:<port>`) contre le DNS rebinding.
   - **TOUS** les endpoints `/api/v1/*` — y compris `GET /api/v1/events` consommé en **`fetch()` streaming SSE** — exigent l'en-tête `X-Cockpit-Token` comparé en temps constant (`crypto/subtle.ConstantTimeCompare`) au jeton CSPRNG `256` bits généré au démarrage du serveur et injecté dans `<meta name="cockpit-token" content="...">` exclusivement sur `GET /` (`Cache-Control: no-store`). **Seules deux exceptions** :
     1. `GET /api/v1/health` (statut minimal sans donnée sensible),
     2. `GET /api/v1/artifacts/{scope}/{id}?ticket=<tok>` (ticket à usage unique valide `30s` émis par `POST /api/v1/artifacts/{scope}/{id}/ticket` protégé par `X-Cockpit-Token`, afin que le jeton de session n'apparaisse jamais dans une URL ou l'historique navigateur).
   - Toutes les routes mutantes (`POST`/`DELETE`) ajoutent la protection stdlib Go `1.25+` **`net/http.CrossOriginProtection`** doublée de la validation stricte `Origin` / `Sec-Fetch-Site: same-origin`. **`0` cookie de session** (RFC 6265 partageant les cookies entre ports sur `127.0.0.1`), **`0` secret ou ticket SSE en URL**, isolation stricte `host:port`.
3. **`SEC-CKP-03` — CSP stricte (`embed_web`), En-têtes compagnons & Zéro ressource externe** :
   - La CSP stricte s'applique à **`cockpit.exe`** (`-tags embed_web` prod et E2E Playwright) et **non** au serveur de développement HMR `vite dev` (qui injecte `<script>`/`<style>` inline en mode dev).
   - En-têtes systématiques servis par `cockpit.exe` :
     - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`
     - `X-Content-Type-Options: nosniff`
     - `X-Frame-Options: DENY`
     - `Referrer-Policy: no-referrer`
     - `Cross-Origin-Resource-Policy: same-origin`
     - `Cross-Origin-Opener-Policy: same-origin`
     - `Permissions-Policy: camera=(), geolocation=(), microphone=()`
   - Initialisation du thème sans FOUC et sans `<script>` inline : chargement d'un script externe synchrone **`theme-init.js`** (`'self'`) dans `<head>`.
   - **Invariant statique** : `0` prop `style={...}` inline JSX dans `web/src/**/*.tsx` (vérifié par `invariants_test.go`), pour compatibilité native avec `style-src 'self'`.
   - **Invariant E2E Playwright** : `0` requête HTTP vers un hôte externe à `127.0.0.1` pendant le chargement et la navigation.
4. **`SEC-CKP-04` — Confinement disque `os.Root` (Windows) & Spill `ext4` natif (WSL2)** :
   - Aucune requête HTTP ne transmet de chemin filesystem brut (`--spill-dir`, `--checkpoint-dir`, `-o`, `--cert-out`, `--sign-key`, `-verify`).
   - Le paquet `internal/artifacts` ouvre des racines Windows confinées via `os.OpenRoot` (`<dataDir>/certs`, `<dataDir>/exports`, `<dataDir>/spill` natif Windows, `<dataDir>/checkpoints` natif Windows, et `<repoRoot>/GPU/contracts` en lecture seule). Les identifiants d'artefacts sont validés par `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$` (rejet de `..`, `/`, `\`, `:`, y compris après unescape `%2f` de `net/http.ServeMux`).
   - Sous politique `D-08`, la purge Windows utilise **`spillRoot.RemoveAll(jobID)`** (Go `1.25+`, jamais `os.RemoveAll` brut) dans un `defer`. Sous Windows (`os/root_windows.go`), `os.OpenRoot` conserve un `syscall.Handle` ouvert jusqu'à `root.Close()` : **fermer systématiquement `root.Close()`** en `defer` et dans `t.Cleanup` avant le teardown de `t.TempDir()`.
   - **Spill & checkpoints WSL2 (`D1` / `CRIT-01`)** : **NE JAMAIS** passer `/mnt/c/...` (`9p`/DrvFs) comme `--spill-dir` ou `--checkpoint-dir` à `fibtitan` sous WSL2 (`O_DIRECT` échoue en `EINVAL` et bascule hors `io_uring`, et `fallocate(FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE)` échoue silencieusement en `EOPNOTSUPP`, faisant exploser physiquement `C:` en `R3` OOC). Utiliser exclusivement un dossier Linux **`ext4` natif confiné** (`/var/tmp/fibcockpit/spill/<job_id>` et `/var/tmp/fibcockpit/checkpoints/<job_id>`, purgé en `defer` sous `D-08` sauf `--keep-checkpoints`), tout en gardant `<dataDir>` Windows (`os.Root`) pour `certs/`, `exports/` et le spill natif Windows.
5. **`SEC-CKP-05` — Zéro shell (`SEC-EXEC-01`) & Tampons bornés** :
   - Aucun appel à `cmd.exe`, `powershell`, `pwsh`, `sh -c`, `bash -c` dans le code de production de `Cockpit/` (verrouillé par contrôle AST dans `internal/invariants_test.go`).
   - Tous les appels utilisent `exec.CommandContext(ctx, absBin, argv...)` (et `wsl.exe -e /usr/bin/python3 -I - ...` pour les workers WSL2 supervisés, ou `wsl.exe -e <absLinuxPath> <argv...>` pour les sondes/builds WSL2).
   - Chaque flux `stdout`/`stderr` est borné par `LineCapWriter` (ligne max `4 Kio`, buffer mémoire max `256 Kio` par cible) et chaque réponse JSON CLI est lue avec `io.LimitReader` (`4 Mio` max).
6. **`SEC-CKP-06` — Teardown coopératif Windows 11 + WSL2 + Colab (`D3` / `CRIT-07`)** :
   - **Moteurs natifs Windows (`fibcalc.exe`, `fibtitan.exe`)** : Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) dans `internal/adapters/proc_windows.go` (seul fichier autorisé à utiliser `unsafe` pour les appels `kernel32.dll`, vérifié par `invariants_test.go`, à l'image de [`../GPU/internal/sysinfo/probe_windows.go`](../GPU/internal/sysinfo/probe_windows.go)).
   - **Workers WSL2 (`fibtitan-cuda`, `fibtitan-cpu`, `fibcalc-gmp`)** : superviseur Python stdlib embarqué (`internal/adapters/embedded/wsl_supervisor.py`, invoqué via `wsl.exe -e /usr/bin/python3 -I`, `0` shell, contrôlé par `python3 -m py_compile` dans `Cockpit/scripts/check.sh`) qui crée une session isolée (`os.setsid()`), surveille `EOF` sur `stdin` et déclenche `os.killpg(pgid, SIGTERM)` puis `SIGKILL` après `5s` — garantissant la libération de la VRAM RTX 5080 et du spill `/var/tmp/fibcockpit/` même si `cockpit.exe` plante.
   - **Colab (`fibcolab.exe`)** : pré-génération du nom de session `-s fc-ckp-<ts>-<rand4>` avant lancement, démarrage avec `CREATE_NEW_PROCESS_GROUP` et arrêt coopératif Windows via `GenerateConsoleCtrlEvent(CTRL_BREAK_EVENT, pid)` laissant **`35s` de grâce** à `SessionLease` (`colab stop` avec `3` tentatives + backoff), complété par le filet inconditionnel `fibcolab stop -s <name>` (et `fibcolab stop --orphans` lors de l'arrêt global du serveur).
7. **`SEC-CKP-07` — Isolation boîte noire, zéro suppression de lint & `0 CU` en CI** :
   - `0` dépendance tierce Go (`0` `go.sum`), `0` `//nolint` en production, `0` `@ts-ignore`/`eslint-disable`/`any` en TypeScript, `0` import Go depuis `CPU/`, `GPU/` ou `Colab/`.
   - Encodage UTF-8 sans BOM + fins de lignes LF sur tous les fichiers texte, scripts `.ps1` conformes PowerShell 5.1 (ASCII 7 bits pur, `Set-StrictMode -Version Latest`, sans `&&`/`||`).
   - `100 %` des portes qualité (`scripts/check.ps1`, `scripts/check.sh`, CI GitHub Actions) s'exécutent à **`0 CU`** (vérifié par `ZeroCUAutomatedGates`).
8. **`SEC-CKP-08` — Standards Web modernes, Accessibilité & Thème normatif Black Dark Orange Brûlé (`D12` / `v1.2`)** :
   - Cascade CSS à **7 couches exactes** (`@layer reset, tokens, base, layout, components, views, utilities;`, 1 fichier CSS par couche dans `web/src/styles/`, aucun reset global `*`).
   - `<meta name="color-scheme" content="dark">` + `color-scheme` sur `:root` ; identité visuelle normative **Black Dark Orange Brûlé** ergonomique, professionnelle et vérifiée WCAG AA/AAA, déclinée en deux thèmes persistés dans `localStorage` et appliqués sans FOUC par `theme-init.js` :
     - **Thème `dark` par défaut (`Black Dark Orange Brûlé`)** : fond canvas obsidienne `#09090b` (`--bg-canvas`), surface primaire carbone mat `#111114` (`--bg-surface`), surface secondaire/cartes charbon chaud `#17161a` (`--bg-surface-2`), survol interactif `#211e22` (`--bg-surface-3`), bordures `#272329` (`--border-subtle`) et `#47362e` (`--border-strong`), texte `#f5f2ed` (`--text-primary`, `> 17:1` AAA) / `#b8afa5` (`--text-secondary`, `> 8,2:1` AAA) / `#92887d` (`--text-muted`, `>= 5,2:1` AA+), CTA orange brûlé `#ea580c` (`--accent-solid`) / survol `#f97316` (`--accent-solid-hover`) avec encre AAA `#09090b` (`--accent-on-solid`, `font-weight: 600`, `>= 6,2:1`), accent texte/icône/focus `#fb923c` (`--accent-text`, `> 8,5:1` AAA) / `#fdba74` actif (`--accent-text-strong`, halo `rgba(234, 88, 12, 0.14)`), couleurs sémantiques `#4ade80` (succès) / `#fbbf24` (avertissement) / `#f87171` (danger) / `#38bdf8` (info, `>= 7:1` AAA).
     - **Thème `high-contrast` (`[data-theme="high-contrast"]`)** : fond canvas noir pur `#000000`, surfaces `#0a0a0c` / `#121215` / `#1c1a1f`, bordures `#7a6855` / `#ff9f43` (`2px`), texte `#ffffff` (`21:1` AAA) / `#e8e2da` / `#c8bfb4`, accents ambre brûlé `#ff9f43` / `#ffb347` avec encre `#000000` (`>= 10:1` AAA) et focus `#ffb347` (`> 11:1` AAA, `outline: 2px solid`), sémantique `#6ee7b7` / `#fde047` / `#ff6b6b` / `#7dd3fc`, complété par le support intégral **`@media (forced-colors: active)`** (Windows High Contrast Mode : bordures/`outline` avec mots-clés système, jamais couleur ou `box-shadow` seule).
   - Contraste WCAG AA (`>= 4,5:1` texte, `>= 3,0:1` éléments interactifs) et AAA (`>= 7,0:1` en mode contraste élevé, `>= 10:1` sur CTA ambre brûlé), `:focus-visible` orange brûlé avec `outline: 2px solid var(--accent-text)` + `outline-offset: 2px` (`>= 3:1`), cibles `>= 24x24px` (`min-block-size`/`min-inline-size`), unités `rem` sans `height` fixe sur boutons/badges, animations en opt-in **`@media (prefers-reduced-motion: no-preference)`**, **`font-variant-numeric: tabular-nums`** sur les métriques, indices et CU temps réel.
   - Modale `ColabConfirmModal` sur **`<dialog>` natif** : `showModal()`, `closedby="closerequest"` (`Esc` uniquement, empêchant tout clic extérieur accidentel), `aria-labelledby` + `<h1>`, `<form method="dialog">`, **`autofocus` sur `Annuler`** (action sûre), reset `dialog.returnValue = ''` sur `close`, blocage du scroll arrière-plan via `dialog:modal { overscroll-behavior: contain; }` et `dialog::backdrop { overflow: hidden; overscroll-behavior: contain; }` (`0` `role="dialog"`, `0` `aria-modal`, `0` focus-trap manuel, `0` `body { overflow: hidden }`).
   - Sémantique temps réel & SVG : `<progress>` pour l'avancement, `aria-live="polite"` centralisé/debounced pour les statuts, `role="alert"` uniquement pour les erreurs critiques et orphelins Colab, `role="img"` + `<title>` sur les graphiques SVG, `aria-hidden="true"` sur les icônes décoratives.

---

## 4. Architecture Logicielle Détaillée (Option A : Go + React/TS/Vite)

### 4.1 Choix d'empaquetage `//go:embed` sans polluer Git

Pour livrer un binaire unique `cockpit.exe` tout en évitant de commiter les bundles JS minifiés dans Git (et pour que `go test ./...` fonctionne toujours sur un clone frais avant `pnpm build`) :

- `internal/webui/embed_prod.go` (`//go:build embed_web`) embarque `//go:embed all:dist` produit par `pnpm --dir web build` (le dossier `internal/webui/dist/` est listé dans `Cockpit/.gitignore`).
- `internal/webui/embed_dev.go` (`//go:build !embed_web`) sert une page HTML minimale d'état afin que `go build ./...`, `go vet ./...` et `go test -race ./...` passent toujours indépendamment du build frontend (la CSP stricte `SEC-CKP-03` est imposée par `cockpit.exe` en `-tags embed_web` prod/E2E et non sur le serveur HMR `vite dev`).
- Les cibles `Makefile` (`build`, `build-win`) et les portes qualité (`scripts/check.ps1`, `scripts/check.sh`) compilent le frontend (`pnpm --dir web build`) puis construisent le binaire final avec **`go build -tags embed_web -trimpath`** et vérifient qu'il sert bien la SPA réelle (`GET /` retourne `200`, assets JS/CSS et `theme-init.js` servis avec `200`, en-têtes CSP et sécurité présents).

### 4.2 Arborescence cible de `C:\Github\Fib\Cockpit\`

```text
Cockpit/
├── PRD.md                            # Présent document de spécification (v1.2)
├── PLAN.md                           # Plan d'architecture, jalons K0-K4 et décisions détaillées
├── README.md                         # Guide de démarrage Windows 11 / WSL2 et architecture
├── Makefile                          # build-web, build, build-win, test, lint, vulncheck, check, clean
├── go.mod                            # module github.com/agbruneau/Fib/Cockpit (go 1.26.1, 0 dep)
├── .gitignore                        # build/, internal/webui/dist/, /coverage.*, *.test, *.tmp, *.exe, *.out, *.cert.json, *.fibc, *.key, *.pem, *.pub, *.seed, web/node_modules/, web/coverage/, web/test-results/, web/playwright-report/
├── .golangci.yml                     # Configuration golangci-lint v2 stricte alignée sur CPU/GPU/Colab
├── cmd/
│   └── cockpit/
│       └── main.go                   # Parseur flags, garde 127.0.0.1, câblage DI, --open, arrêt gracieux
├── internal/
│   ├── doc.go                        # Paquet racine internal (porte arch_test.go & invariants_test.go)
│   ├── api/                          # ServeMux HTTP, middlewares (Host/CrossOriginProtection/Token/CSP + Unwrap), handlers REST, hub SSE
│   ├── webui/                        # Feuille zéro-import #1 : embed_prod.go (//go:build embed_web) & embed_dev.go + injection <meta> token
│   ├── scheduler/                    # File FIFO, verrous gpuLocalMu / heavyLocalMu / colabMu + RWMutex build, JobKind, annulation + filet Colab
│   ├── discovery/                    # Sonde 0 CU des binaires CPU/GPU/Colab + WSL2 (Go >= 1.26.1 cache) + 9 builds liste blanche
│   ├── adapters/                     # Adaptateurs boîte noire : cpu.go, gpu.go, colab.go, exitnorm.go, proc_{windows,unix}.go
│   │   └── embedded/
│   │       └── wsl_supervisor.py     # Ressource //go:embed (aucun .go) : superviseur WSL2 setsid + EOF watchdog (0 shell)
│   ├── artifacts/                    # Confinement os.Root Windows (certs, exports, spill, checkpoints, contracts RO), spill WSL2 /var/tmp, tickets 30s
│   ├── store/                        # Journal JSONL atomique (jobs compute uniquement) + index mémoire + filtres + export CSV/JSON
│   ├── domain/                       # Feuille zéro-import #2 (pure) : DTOs API (uint64 -> string), wslpath.go, enum erreurs, validation indices 128b
│   ├── arch_test.go                  # Bijection stricte du DAG Clean Architecture (10 paquets Go / 22 arêtes / 2 feuilles zéro-import : webui + domain)
│   └── invariants_test.go            # 0 dep/go.sum, 0 import CPU/GPU/Colab, 0 shell, 0 style JSX, unsafe confiné, UTF-8/LF, PS 5.1, ZeroCU, MarkdownLinksValid
├── web/                              # Frontend React 19+ / TypeScript strict / Vite 8+ / Vitest / ESLint flat config / Playwright (pnpm)
│   ├── package.json                  # Dépendances prod minimales : react, react-dom ; dev : vite, typescript, vitest, @testing-library/react, @playwright/test, eslint
│   ├── pnpm-lock.yaml
│   ├── tsconfig.json                 # strict, noUncheckedIndexedAccess, exactOptionalPropertyTypes, target ES2023
│   ├── vite.config.ts                # outDir: '../internal/webui/dist', emptyOutDir: true
│   ├── eslint.config.js              # ESLint flat config strict TS/React, 0 any, 0 inline style
│   ├── index.html                    # <meta name="color-scheme" content="dark"> + <script src="/theme-init.js">
│   ├── public/
│   │   └── theme-init.js             # Script externe synchrone ('self') zéro-FOUC pour le thème
│   ├── e2e/                          # Tests Playwright sur cockpit.exe réel avec faux moteurs (0 CU, 0 requête externe)
│   └── src/
│       ├── main.tsx
│       ├── App.tsx                   # Routeur par hash (#dashboard, #studio, #cpu, #gpu, #colab, #verify, #history)
│       ├── api/                      # client.ts (fetch + X-Cockpit-Token) & sse.ts (fetch() streaming SSE : ReadableStream + TextDecoderStream + AbortController + backoff)
│       ├── types/                    # api.ts & sse.ts (tous uint64 en string, unions discriminées strictes)
│       ├── lib/                      # bigint.ts (BigInt() explicite, parseIndex, formatBytes, estimation O(1)), validators.ts, export.ts
│       ├── styles/                   # 7 fichiers alignés sur les 7 @layer : reset.css, tokens.css, base.css, layout.css, components.css, views.css, utilities.css
│       ├── components/               # StatusBadge, ProofBadge, IndexInput, LogViewer, ColabConfirmModal (<dialog> natif), JobsDrawer, ErrorBanner, ThemeToggle
│       └── views/                    # DashboardView, StudioView, CPUView, GPUView, ColabView, VerifyView, HistoryView
└── scripts/
    ├── check.ps1                     # Porte qualité complète Windows 11 PowerShell 5.1 (Go + frontend pnpm + E2E, 0 CU)
    ├── check.sh                      # Porte qualité Linux/WSL2 (ensure_go_toolchain, py_compile, rejet shim /mnt/* pnpm, mode --go-only WSL2 sans Node Linux, 0 CU)
    └── tools.env                     # GOLANGCI_LINT et GOVULNCHECK (sync 3-way actuelle étendue en 4-way au jalon K4)
```

### 4.3 Graphe Clean Architecture verrouillé (`arch_test.go`)

Bijection exacte vérifiée par `internal/arch_test.go` selon la convention de [`../GPU/internal/arch_test.go`](../GPU/internal/arch_test.go) et [`../Colab/internal/arch_test.go`](../Colab/internal/arch_test.go) : **`10` paquets Go (`9` applicatifs + `internal`), `22` arêtes dirigées exactes, `2` feuilles zéro-import interne** (`internal/webui` assets + `internal/domain` pure ; `internal` portant `doc.go`, `arch_test.go` et `invariants_test.go` sans arête sortante).

```mermaid
graph TD
    CMD["cmd/cockpit"]
    API["internal/api"]
    WEB["internal/webui (Feuille zéro-import #1 : assets)"]
    SCH["internal/scheduler"]
    DISC["internal/discovery"]
    ADP["internal/adapters"]
    ART["internal/artifacts"]
    STO["internal/store"]
    DOM["internal/domain (Feuille zéro-import #2 : pure)"]
    INT["internal (doc.go, arch_test.go, invariants_test.go)"]

    CMD --> API
    CMD --> SCH
    CMD --> DISC
    CMD --> ADP
    CMD --> ART
    CMD --> STO
    CMD --> DOM

    API --> WEB
    API --> SCH
    API --> DISC
    API --> ART
    API --> STO
    API --> DOM

    SCH --> ADP
    SCH --> ART
    SCH --> STO
    SCH --> DOM

    DISC --> DOM
    ADP --> ART
    ADP --> DOM
    ART --> DOM
    STO --> DOM
```

- **Comptage exact des 22 arêtes** : `cmd/cockpit` (`7`, sans arête vers `webui` car `api` encapsule `webui`) + `internal/api` (`6`) + `internal/scheduler` (`4`) + `internal/discovery` (`1`) + `internal/adapters` (`2`) + `internal/artifacts` (`1`) + `internal/store` (`1`) + `internal/webui` (`0`) + `internal/domain` (`0`) + `internal` (`0`) = **`22` arêtes**.
- **Traduction de chemins partagée (`0` duplication)** : les fonctions pures `WindowsToWSLPath` et `WSLToWindowsPath` résident dans `internal/domain/wslpath.go` et sont partagées entre `internal/discovery` et `internal/adapters` sans ajouter d'arête ni de couplage entre eux.
- **Interfaces d'injection de dépendances (DI)** câblées dans `cmd/cockpit` (permettant `100 %` de tests backend parallèles `t.Parallel()` à `0 CU`) :
  - `internal/api` déclare `EngineRunner` (implémentée par `internal/adapters`, couvrant `doctor`, `plan`, `verify`, `compare-certs`, `colab/*`), `JobScheduler` (`internal/scheduler`), `Discoverer` (`internal/discovery`), `ArtifactStore` (`internal/artifacts`), `JobStore` (`internal/store`) et `EventBroker`.
  - `internal/scheduler` déclare `Builder` (implémentée par `internal/discovery`, couvrant `POST /api/v1/build/{target}`), `Executor` (`internal/adapters`), `ArtifactStore` (`internal/artifacts`), `JobStore` (`internal/store`) et `EventBroker`.

---

## 5. Contrat API REST & Flux SSE (`/api/v1/*`)

### 5.1 Endpoints REST

Tous les corps JSON utilisent `Content-Type: application/json; charset=utf-8` et rejettent les champs inconnus (`dec.DisallowUnknownFields()`, corps plafonné à `1 Mio` via `http.MaxBytesReader`). Toutes les routes valident la liste blanche `Host` ; **toutes** les routes `/api/v1/*` exigent `X-Cockpit-Token` (`crypto/subtle.ConstantTimeCompare`), à l'exception unique de `GET /api/v1/health` et du téléchargement par ticket `30s` (`GET /api/v1/artifacts/{scope}/{id}?ticket=...`) ; toutes les routes mutantes (`POST`/`DELETE`) passent en outre par `net/http.CrossOriginProtection` + validation `Origin`/`Sec-Fetch-Site`.

| Méthode & Route | Coût CU | Auth | Rôle |
|---|---:|---|---|
| `GET /api/v1/health` | `0` | `Host` uniquement | État du processus (`ok`, `version`, `uptime_ms` en `string`, `embedded_ui`). |
| `GET /api/v1/discovery` | `0` | `Host` + Token | État des 3 modules (`CPU/`, `GPU/`, `Colab/`), chemins des binaires détectés (Windows + WSL2, dont `fibcalc-gmp`), disponibilité `wsl.exe` / `go` (`>= 1.26.1`). |
| `POST /api/v1/build/{target}` | `0` | `Host` + Token + CSRF/Origin | Lance un build local liste blanche (`cpu-win`, `cpu-wsl`, `cpu-gmp`, `gpu-win`, `gpu-wsl`, `gpu-cpu`, `gpu-cuda`, `colab-win`, `colab-wsl`) avec `job_kind: "build"` sous `engineBuildMu.Lock()` ; retourne `202 Accepted` + `job_id`. |
| `GET /api/v1/doctor` | `0` | `Host` + Token | Agrège `fibtitan doctor --json` (Windows + WSL2 avec `--spill-dir /var/tmp`) et `fibcolab auth-check --json` (scopes ADC, solde CU, sessions/orphelins). |
| `POST /api/v1/plan` | `0` | `Host` + Token + CSRF/Origin | Planification pré-vol unifiée pour `n` (`string`) et cibles sélectionnées (`fibtitan plan --json` routé WSL2 `--spill-dir /var/tmp` pour `N > 50M`/`cpu`/`cuda`, HTTP `200` + `GPUPlanDTO{ok: false, ...}` si exit `!= 0` sans JSON ; `fibcolab plan --json` sur les 7 profils ; estimation `CPU/`). |
| `GET /api/v1/colab/status` | `0` | `Host` + Token | Raccourci léger sur `fibcolab auth-check --json` (solde CU, taux actif, sessions actives et orphelines `fc-*`). |
| `POST /api/v1/colab/sessions/up` | **Opt-in** | `Host` + Token + CSRF/Origin + `confirm_spend_cu` | Démarre une session réutilisable bornée (`gpu_tier`, `ttl_sec <= 3000` converti en `<N>s`, `max_cu` défaut `10.0`, `burn_rate` si tier non mesuré, `high_mem`, `allow_unmeasured`, `lease_file`). |
| `POST /api/v1/colab/sessions/url` | `0` | `Host` + Token + CSRF/Origin | Récupère l'URL Web d'une session active (`fibcolab session url -s <name> --json`). |
| `POST /api/v1/colab/stop` | `0` | `Host` + Token + CSRF/Origin | Coupe-circuit immédiat : `{ "scope": "single" \| "orphans" \| "all", "session": "..." }`. |
| `GET /api/v1/jobs` | `0` | `Host` + Token | Liste des jobs actifs, en file et récents (`?limit=50&kind=compute\|build\|all`). |
| `POST /api/v1/jobs` | `0` ou **Opt-in** | `Host` + Token + CSRF/Origin (+ `confirm_spend_cu` si cible Colab) | Crée et enfile un job `job_kind: "compute"` mono ou multi-cibles (`cpu:fibcalc`, `gpu:inproc`, `gpu:cpu`, `gpu:cuda`, `colab:probe`, `colab:gpu`, `colab:cpu`, `colab:cross-verify`) ; retourne `202 Accepted` + snapshot `JobDTO`. |
| `GET /api/v1/jobs/{id}` | `0` | `Host` + Token | Détail complet d'un job (résultats par cible, certificats résumés, derniers logs bornés). |
| `POST /api/v1/jobs/{id}/cancel` | `0` | `Host` + Token + CSRF/Origin | Annule un job `queued` ou `running` (Job Object Windows, `stdin` EOF `wsl_supervisor.py` en WSL2, `CTRL_BREAK_EVENT` + `fibcolab stop` garanti). |
| `GET /api/v1/events` | `0` | `Host` + Token (`fetch()` streaming) | Flux SSE (`Accept: text/event-stream`) via `fetch()` avec `X-Cockpit-Token`, `Last-Event-ID` et heartbeat `: ping` toutes les `15s` (`0` cookie, `0` secret/ticket en URL). |
| `POST /api/v1/verify` | `0` | `Host` + Token + CSRF/Origin | Vérifie un artefact confiné (`scope`, `id`, `verifier: "fibtitan" \| "fibcalc"`, `challenge_primes`, `merkle_chunk`, `require_ed25519`), en parsant `fibtitan verify --json` ou `fibcalc -verify` (`key=value` + `boundary_sha256`). |
| `POST /api/v1/compare-certs` | `0` | `Host` + Token + CSRF/Origin | Compare deux certificats confinés via `fibcalc -verify <cert1> -compare-cert <cert2> -machine` (**sans `-q`**). |
| `GET /api/v1/artifacts` | `0` | `Host` + Token | Liste les artefacts disponibles par portée (`certs`, `exports`, `contracts`). |
| `POST /api/v1/artifacts/{scope}/{id}/ticket` | `0` | `Host` + Token + CSRF/Origin | Émet un ticket à usage unique (`30s`) pour télécharger un artefact confiné. |
| `GET /api/v1/artifacts/{scope}/{id}?ticket=...` | `0` | `Host` + Ticket 30s | Sert le fichier confiné (`Content-Disposition: attachment`) via `os.Root`. |
| `GET /api/v1/history` | `0` | `Host` + Token | Requête filtrée sur l'historique JSONL des jobs `compute` uniquement (`?engine=...&status=...&format=json\|csv`). |

### 5.2 Contrat de sérialisation `uint64` et payload d'exemple

Tout entier potentiellement supérieur à `2^53 - 1` (et par cohérence **tous** les champs `uint64` / `[]uint64` ainsi que les compteurs `uptime_ms`, `step`, `total`, `elapsed_ms` des DTOs `domain`) est sérialisé en chaîne décimale (`json:",string"`). Côté frontend TypeScript, tous ces champs sont parsés explicitement via `BigInt()` (jamais `Number()`) et reconvertis en `string` avant tout `JSON.stringify` (`BigInt` lève `TypeError`).

```json
{
  "job_id": "job_20261224_123500_a1b2",
  "job_kind": "compute",
  "n": "1000000000",
  "status": "completed",
  "targets": [
    {
      "target_id": "gpu:cuda",
      "engine": "cuda",
      "regime": "R2",
      "status": "completed",
      "error_code": "OK",
      "bitlen": "694241913",
      "limbs": "10847530",
      "sci": "4.346656e+208987639",
      "sci_precision": 7,
      "fibc_sha256": "...",
      "peak_ram_bytes": "6442450944",
      "peak_disk_bytes": "0",
      "elapsed_ms": "412",
      "local_cu_cost": "0",
      "disk_released": true,
      "proof_status": "CERT_CONSISTENT_NOT_E2E_PROOF",
      "cert_artifact_id": "job_20261224_123500_a1b2_gpu_cuda.cert.json"
    }
  ]
}
```

### 5.3 Événements SSE (`GET /api/v1/events`)

Le client Web consomme le flux par **`fetch()` streaming SSE** (`Accept: text/event-stream`, en-tête `X-Cockpit-Token`, en-tête `Last-Event-ID` sur reprise, lecture `ReadableStream` + `TextDecoderStream`, annulation `AbortController`, reconnexion automatique avec backoff exponentiel) — `0` cookie, `0` secret ni ticket en URL, isolation stricte `host:port`.

| Événement | Payload clé |
|---|---|
| `snapshot` | État initial envoyé à la connexion (jobs actifs/en file `compute` + `build` et résumé `colab` en cache). |
| `job.updated` | Transition d'état d'un job (`queued` -> `running` -> `completed` / `failed` / `canceled`, incluant `job_kind`). |
| `target.progress` | `{ job_id, target_id, phase, step, total, percent, elapsed_ms }` avec **`step`, `total`, `elapsed_ms` encodés en `string` (`json:",string"`)**. Émis pour `fibtitan` `cpu`/`cuda` (lignes `stderr` `[worker] ...` sans `-q`) ; `fibcalc`, `fibtitan inproc` et `fibcolab` n'émettent pas de progression granulaire. |
| `target.log` | `{ job_id, target_id, stream: "stdout"\|"stderr", line }` (débit borné, max `4 Kio`/ligne). |
| `colab.status` | Mise à jour du solde CU et des sessions actives après `auth-check`, `probe`, `run`, `session` ou `stop`. |

Sur le handler SSE, le serveur appelle `http.NewResponseController(w).SetWriteDeadline(time.Time{})` afin que le `WriteTimeout` global du `http.Server` ne coupe jamais un flux légitime, et `Flush()` après chaque événement. **Invariant middleware** : tout `http.ResponseWriter` wrappé (logging, métriques, capture de statut) **DOIT** implémenter **`Unwrap() http.ResponseWriter`**, sans quoi `http.NewResponseController` échoue avec `http.ErrNotSupported`.

---

## 6. Adaptation Boîte Noire des 3 Moteurs & Pont Windows 11 / WSL2

### 6.1 Matrice de routage Windows 11 <-> WSL2

| Cible Cockpit | Exécuteur sur Windows 11 | Chemin binaire résolu | Raison vérifiée |
|---|---|---|---|
| `cpu:fibcalc` | **Natif Windows** (ou WSL2 supervisé par `wsl_supervisor.py` si `-algo gmp`) | `CPU/build/fibcalc.exe` (fallback `CPU/fibcalc.exe`) ; WSL2 `CPU/build/fibcalc-gmp` (cible build `cpu-gmp`) pour `gmp` | `fibcalc` tourne nativement sur Windows (`0` CGO) ; `-tags gmp` nécessite `libgmp-dev` sous WSL2 (`go build -tags gmp -o build/fibcalc-gmp ./cmd/fibcalc`) `[VÉRIFIÉ]`. |
| `gpu:inproc` | **Natif Windows** | `GPU/build/fibtitan.exe` | Régimes `R0`/`R1` (`N <= 50M`), `doctor` Windows et `plan` `inproc` (`N <= 50M`) tournent en pur Go natif Windows `[VÉRIFIÉ]`. |
| `gpu:cpu` / `gpu:cuda` (+ `doctor`/`plan` WSL2) | **WSL2 (`wsl.exe -e /usr/bin/python3 -I` + `wsl_supervisor.py` pour jobs ; `wsl.exe -e` pour sondes/plans)** | `/mnt/<drive>/.../GPU/build/fibtitan` + `--worker-dir .../GPU/build` + `--spill-dir /var/tmp/fibcockpit/spill/<job_id>` (`--spill-dir /var/tmp` pour `doctor`/`plan`) | Les workers natifs `fibtitan-cpu` (C++20 `x86-64-v3`) et `fibtitan-cuda` (CUDA 13.0 `sm_120`, `O_DIRECT`/`io_uring`, `PUNCH_HOLE`) sont des ELF Linux exigeant un spill **`ext4` natif hors `/mnt/c`** `[VÉRIFIÉ]`. |
| `colab:*` (`probe`, `gpu`, `cpu`, `cross-verify`, `auth-check`, `plan`, `session`, `stop`) | **Natif Windows** (`CREATE_NEW_PROCESS_GROUP` + `CTRL_BREAK_EVENT`) ou **WSL2** | `Colab/build/fibcolab.exe` (ou WSL2 `Colab/build/fibcolab`) | `fibcolab` gère déjà nativement `wsl.exe -e` et le registre `~/.config/fibcolab/leases.json` `[VÉRIFIÉ]`. |

- **Traduction de chemins Windows <-> WSL2 (`internal/domain/wslpath.go`)** : conversion pure en Go partagée entre `discovery` et `adapters` (`C:\...` <-> `/mnt/c/...`, validation stricte lettre de lecteur ASCII `A-Z`, rejet des chemins UNC `\\server\...`), testée unitairement sans invoquer `wslpath`. Cette traduction s'applique aux binaires, `certs/` et `exports/`, **jamais** aux dossiers `--spill-dir` / `--checkpoint-dir` WSL2 qui restent strictement en `ext4` natif `/var/tmp/fibcockpit/`.
- **Résolution Go WSL2 pour les builds (`cpu-wsl`, `cpu-gmp`, `gpu-wsl`, `colab-wsl`)** : sous WSL2 Ubuntu 24.04, `/usr/bin/go` étant `go1.22.2` `[VÉRIFIÉ]`, `internal/discovery` résout sans shell le binaire Go `>= 1.26.1` en cache dans `~/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-amd64/bin/go` (`GOTOOLCHAIN=local`, zéro tentative réseau).

### 6.2 Drapeaux imposés par l'adaptateur (anti-pièges vérifiés dans le code)

1. **`CPU/` (`fibcalc`)** ([`../CPU/internal/config/config.go`](../CPU/internal/config/config.go) `[VÉRIFIÉ]`) :
   - Toujours passer `-algo <fast|matrix|fft|all|gmp>` explicitement (défaut cockpit `fast`, jamais laisser le défaut CLI `all` par surprise).
   - Toujours passer `-timeout <dur>` explicitement (le défaut CLI `5m` couperait les calculs longs).
   - Normaliser `-n <decimal>` en **décimal pur strict** (`parseStrictDecimalUint64` rejette suffixes `K/M/B/G/T` et `_`) et `-memory-limit` au format **`<entier>[K|M|G|T]`** (`ParseMemoryLimit` rejette `GiB`, `MB` et décimales).
   - Passer `-format sci -machine -q` (**ne PAS passer `-d`**, court-circuité dès `-q` ou `-format sci`), et `-format bin -o <confined>` uniquement si export `.fibc` opt-in activé. Documenter **`0` progression granulaire** sur `fibcalc` (`NullProgressReporter` actif dès `Quiet || rawStdout || MachineOutput`).
   - Sur `N` unique : toujours passer `-cert-out <confined>` et **`-merkle-chunk 16M`** (défaut Cockpit synchronisé, `{0, 1M..64M}`), puis extraire `elapsed_ms`, `ram_peak_bytes`, `peak_disk_bytes`, `local_cu_cost`, `sci`, `fibc_sha256`, `merkle_root_sha256` du `TitanCertificate` JSON (convertissant ses `uint64` bruts en `string`).
   - En mode `-list` / `-range` : **ne JAMAIS passer `-cert-out`** ni `-compare-cert` (incompatible, `ExitErrorConfig = 4`), chronométrer côté Go et lire les lignes `sci` sur `stdout`.
   - Calibration : exposer `-calibrate` et `-calibration-profile` aux côtés de `-auto-calibrate`.
   - **Comparaison de certificats (`CRIT-03`)** : **TOUJOURS** invoquer `fibcalc -verify <cert1> -compare-cert <cert2> -machine` (**sans `-q`**, afin que `WriteCompareReport` imprime son rapport ; **jamais** `-compare-cert` seul qui déclenche `F(100_000_000) -algo all`!).
   - **Vérification (`MAJ-09`)** : parser la sortie texte `key=value` de `fibcalc -verify` (qui inclut `boundary_sha256`).
2. **`GPU/` (`fibtitan`)** ([`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go) `[VÉRIFIÉ]`) :
   - Toujours passer `--json`, `--timeout <dur>` (défaut `120m`) et **`--merkle-chunk 16M`** (défaut Cockpit explicite dans `{0, 1M..64M}`, afin d'éviter le défaut `0` de `fibtitan` qui casserait `CompareCerts` en `MISMATCH` face à `fibcalc`/`fibcolab`).
   - **Ne PAS passer `-q`** sur `cpu`/`cuda` afin que `stderr` diffuse `[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms` vers SSE `target.progress` (note : `inproc` n'émet aucune progression granulaire).
   - Mode défaut `D-08` : `--format sci --cert-out <confined>` **sans `-o`** ; mode export `.fibc` opt-in : `-o <confined>.fibc` **sans `--format sci`** (rejeté sinon en `ExitUsage = 2`).
   - **Spill & checkpoints (`D1`)** : pour les cibles WSL2 (`cpu`/`cuda`), toujours passer `--spill-dir /var/tmp/fibcockpit/spill/<job_id>` (et `--checkpoint-dir /var/tmp/fibcockpit/checkpoints/<job_id>` si checkpointing actif) sur `ext4` natif — **jamais `/mnt/c/...`** (`9p`), ni Drive `G:\` / `FAT32` — avec purge en `defer` (sauf `--keep-checkpoints`). Pour `inproc` natif Windows, spill confiné via `os.Root` (`spillRoot.RemoveAll(jobID)`).
   - **Planification (`D6` / `CRIT-05`)** : router `fibtitan plan <N> --json` vers WSL2 avec `--spill-dir /var/tmp` pour `N > 50M` ou `cpu`/`cuda` ; si le processus sort en code non nul avec `stdout` vide, classer `stderr` et retourner HTTP `200` avec `GPUPlanDTO{ok: false, reason, bitlen, limbs, result_bytes}` calculés en $O(1)$.
   - **Mode liste (`D11`)** : `fibtitan list` accepte `n1,n2,...` (expansion optionnelle `<= 64` termes d'une plage `A..B`) ; éclater `ListJSONReport.Items[i].Certificate` en fichiers unitaires `<job_id>_n<N>.cert.json` (`<= 4 Kio`) directement vérifiables par `fibtitan verify` et `fibcalc -verify`/`-compare-cert`.
   - Exposer `--resume`, `--keep-checkpoints`, `-p`/`--precision`, `--verify-merkle-chunk`. Décoder `fibtitan verify --json` (JSON sans `boundary_sha256`) et convertir tous les `uint64` bruts en `json:",string"`.
3. **`Colab/` (`fibcolab`)** ([`../Colab/internal/cli/parse.go`](../Colab/internal/cli/parse.go) `[VÉRIFIÉ]`) :
   - Toujours passer `--json`, `--auth adc` (ou `oauth2`), `--gpu <tier>` explicite (jamais vide sur `probe`/`run`/`cross-verify`/`session up`), **`--max-cu <float>` avec défaut Cockpit `10.0`** (aligné sur `budget.DefaultMaxCU`, **`1.0` pour `colab:probe`**, borné à `(0, 50.0]`), **`--merkle-chunk 16M`** (défaut Cockpit synchronisé), et `--yes-spend-cu` **uniquement** quand `confirm_spend_cu == true`.
   - Passer **`--burn-rate <float>`** dès qu'un tier non mesuré (`T4`, `G4`, `H100`, `none`) est ciblé (obligatoire dans `Colab/internal/budget/budget.go` sous peine de `ErrUnmeasuredBurnRate` en code `2`, hors `--allow-unmeasured`).
   - Exposer `fallback_tier`, `fallback_cpu`, `high_mem`, `allow_unmeasured`, `remote_fibc_verify`, `checkpoint`, `session` / `keep_session` (réutilisation d'une session `up`), `export_notebook`, `cpu_algo`, `-p`/`--precision`, `--challenge-primes`, `--lease-file` ; convertir `ttl_sec` en `<N>s` pour `time.ParseDuration`.
   - Pré-générer `-s fc-ckp-<ts>-<rand4>` avant lancement (sauf réutilisation explicite d'une session active) afin que le filet `fibcolab stop -s <name>` connaisse toujours la session à arrêter.
   - Ne jamais passer `--pull-fibc` sauf opt-in explicite avec `--max-pull-bytes <= 64M`. Note : `fibcolab` émet des logs `info:`/`warn:` sur `stderr` (pas de `target.progress` granulaire).

### 6.3 Normalisation canonique des codes de sortie (`internal/adapters/exitnorm.go`)

| Moteur | Code brut | Code canonique Cockpit | Gravité / Action UI proposée |
|---|---:|---|---|
| `CPU/` (`fibcalc`) | `0` | `OK` | Succès |
| `CPU/` (`fibcalc`) | `1` | `ERR_RUNTIME_IO` | Afficher logs `stderr` |
| `CPU/` (`fibcalc`) | `2` | `ERR_TIMEOUT` | Proposer d'augmenter `-timeout` |
| `CPU/` (`fibcalc`) | `3` | `ERR_VERIFY_FAILED` | Alerte divergence entre algorithmes / comparaison certificats |
| `CPU/` (`fibcalc`) | `4` | `ERR_PREFLIGHT_RAM` / `ERR_PREFLIGHT_DISK` / `ERR_USAGE` *(incluant `DiskSpaceError` et `IndexTooLargeError`, classifiés via `stderr`)* | Ajuster `-memory-limit`, l'espace disque ou l'indice `N` |
| `CPU/` (`fibcalc`) | `130` | `ERR_CANCELED` | Annulé par utilisateur |
| `GPU/` (`fibtitan`) | `0` | `OK` | Succès |
| `GPU/` (`fibtitan`) | `2` | `ERR_USAGE` | Erreur de paramètres |
| `GPU/` (`fibtitan`) | `3` | `ERR_VERIFY_FAILED` | Échec intégrité `.fibc` / `TitanCert` / Ed25519 / Merkle |
| `GPU/` (`fibtitan`) | `4` | `ERR_BINARY_MISSING` / `ERR_PREFLIGHT_RAM` / `ERR_PREFLIGHT_DISK` / `ERR_RUNTIME_IO` *(classifié via JSON `reason`/`stderr`)* | Proposer build worker manquant ou mode `--compact sb2` |
| `GPU/` (`fibtitan`) | `5` | `ERR_TIMEOUT` ou `ERR_CANCELED` *(selon `ctx.Err()`)* | Augmenter `--timeout` ou confirmer annulation |
| `Colab/` (`fibcolab`) | `0` | `OK` | Succès |
| `Colab/` (`fibcolab`) | `2` | `ERR_USAGE` | Consentement CU, `--max-cu`, `--burn-rate` ou flag invalide |
| `Colab/` (`fibcolab`) | `3` | `ERR_VERIFY_FAILED` | Divergence `CPU` x `GPU`, Ed25519 ou auto-test `sm_75` |
| `Colab/` (`fibcolab`) | `4` | `ERR_AUTH_COLAB` / `ERR_QUOTA_COLAB` / `ERR_PREFLIGHT_RAM` / `ERR_PREFLIGHT_DISK` / `ERR_UNMEASURED_RANGE` / `ERR_TOOLCHAIN_MISSING` / `ERR_BINARY_MISSING` / `ERR_RUNTIME_IO` *(classifié via JSON `reason`/`stderr`)* | Afficher commande `gcloud auth`, repli `--fallback-tier` ou diagnostic pré-vol |
| `Colab/` (`fibcolab`) | `5` | `ERR_TIMEOUT` ou `ERR_CANCELED` *(selon `ctx.Err()`)* | Vérifier `colab sessions` (`0` orphelin) |

---

## 7. Conception UX, Thème Black Dark Orange Brûlé & Vues du Cockpit Web (`web/src/`)

### 7.1 Identité visuelle normative — Black Dark Orange Brûlé (`tokens.css`) & Ergonomie

L'interface adopte une identité de salle de contrôle sobre, ergonomique et professionnelle fondée sur le thème **Black Dark Orange Brûlé** (défini dans `web/src/styles/tokens.css`, couches `@layer reset, tokens, base, layout, components, views, utilities;`, `0` prop JSX `style={...}`) :

| Rôle visuel & Token CSS | Thème `dark` par défaut (**Black Dark Orange Brûlé**) | Thème `high-contrast` (`[data-theme="high-contrast"]`) | Contraste vérifié |
|---|---|---|---|
| **Fond canvas (`--bg-canvas`)** | `#09090b` (noir obsidienne profond) | `#000000` (noir pur) | — |
| **Surface primaire (`--bg-surface`)** | `#111114` (carbone mat) | `#0a0a0c` | — |
| **Surface secondaire / cartes (`--bg-surface-2`)** | `#17161a` (charbon chaud) | `#121215` | — |
| **Surface interactive hover (`--bg-surface-3`)** | `#211e22` | `#1c1a1f` | — |
| **Bordures (`--border-subtle` / `--border-strong`)** | `#272329` / `#47362e` (charbon-braise) ; accent `#ea580c` | `#7a6855` / `#ff9f43` (`2px`) | `>= 3,0:1` |
| **Texte principal (`--text-primary`)** | `#f5f2ed` (ivoire chaud) | `#ffffff` | `> 17:1` / `21:1` (AAA) |
| **Texte secondaire (`--text-secondary`)** | `#b8afa5` | `#e8e2da` | `> 8,2:1` (AAA) |
| **Texte discret (`--text-muted`)** | `#92887d` | `#c8bfb4` | `>= 5,2:1` (AA+) |
| **CTA Orange Brûlé (`--accent-solid` / hover)** | `#ea580c` / `#f97316` avec encre `#09090b` (`font-weight: 600`) | `#ff9f43` / `#ffb347` avec encre `#000000` (`font-weight: 600`) | `>= 6,2:1` / `>= 10:1` (AA+/AAA) |
| **Accent texte / icône / focus (`--accent-text` / actif)** | `#fb923c` / `#fdba74` (halo subtil `rgba(234, 88, 12, 0.14)`) | `#ffb347` (`outline: 2px solid`) | `> 8,5:1` / `> 11:1` (AAA) |
| **Sémantique (`ok` / `warn` / `danger` / `info`)** | `#4ade80` / `#fbbf24` / `#f87171` / `#38bdf8` | `#6ee7b7` / `#fde047` / `#ff6b6b` / `#7dd3fc` | `>= 7,0:1` (AAA) |

Contraintes ergonomiques normatives :

- **Gabarit fixe & lisible** : barre latérale fixe (`240px`, repliable sur fenêtres étroites), bandeau supérieur persistant (`56px`), zone principale bornée (`max-inline-size: 1440px`) et tiroir global `JobsDrawer` escamotable sans déplacement de mise en page.
- **Typographie scientifique** : polices système hors-ligne (`0` CDN), `font-variant-numeric: tabular-nums` sur tous les compteurs, durées, octets et CU temps réel, police monospace système pour les empreintes `SHA-256`, notations `sci`, indices `BigInt` et journaux SSE.
- **Accessibilité & sobriété** : anneau `:focus-visible` orange brûlé très lisible (`outline: 2px solid var(--accent-text); outline-offset: 2px`), cibles interactives `>= 24x24px` (`min-block-size`/`min-inline-size`, unités `rem`), support complet `@media (forced-colors: active)`, animations strictement en opt-in `@media (prefers-reduced-motion: no-preference)` et bascule sans FOUC `dark` ↔ `high-contrast` via `public/theme-init.js`.

### 7.2 Les 7 vues du Cockpit Web

L'interface est structurée en **7 vues** accessibles par barre latérale fixe (routeur par hash `#dashboard`, `#studio`, `#cpu`, `#gpu`, `#colab`, `#verify`, `#history`), accompagnées d'un **tiroir global des jobs (`JobsDrawer`)** et d'un **bandeau supérieur** affichant en permanence : statut connexion SSE (`fetch()` streaming), santé des 3 moteurs, solde Colab (`CU`), compteur de sessions Colab actives (avec bouton `Stop all` rouge si `> 0`) et bascule de thème `dark` (Black Dark Orange Brûlé) ↔ `high-contrast`. Toutes les valeurs numériques temps réel utilisent `font-variant-numeric: tabular-nums` ; les mises à jour de statut passent par un canal `aria-live="polite"` centralisé/debounced et les erreurs critiques ou orphelins Colab par `role="alert"`.

1. **Tableau de bord (`#dashboard`)** :
   - 3 cartes moteur (`CPU/ FibCalc`, `GPU/ FibTitan`, `Colab/ FibColab`) indiquant les binaires détectés (Windows/WSL2, dont `fibcalc-gmp`) avec déclenchement des 9 cibles de build local `0 CU` si manquant.
   - Carte matériel local (`doctor` Windows + WSL2 `--spill-dir /var/tmp`) : CPU, RAM disponible, RTX 5080 Laptop (`16 Go` VRAM physiques, budget WDDM utile `~12–14 Go`), espace `ext4` `/var/tmp` & `/mnt/c` (profil disque `A`/`B`).
   - Carte Google Colab (`0 CU`) : statut ADC / 4 scopes, solde CU, sessions actives et alerte orphelins `fc-*`.
   - Liste des 5 derniers jobs mathématiques et raccourcis vers le Studio.
2. **Studio comparatif (`#studio`)** :
   - Saisie d'indice `N` validée en `BigInt` (`0`..`2,5e18`, présets `1M`, `100M`, `1B`, `10B`, `100B`, `500B`, `1T`) ou liste/plage (`n1,n2,...` sur `CPU`+`GPU`, `A..B` sur `CPU` et expansion `<= 64` termes sur `GPU`), avec indicateurs $O(1)$ instantanés côté client (`bitlen`, `limbs`, taille `FIBC`, chiffres décimaux estimés).
   - Sélection multi-cibles (`cpu:fibcalc`, `gpu:inproc/cpu/cuda`, `colab:probe/gpu/cpu/cross-verify`), `--merkle-chunk` synchronisé (défaut `16M`), panneau pré-vol temps réel (`POST /api/v1/plan`, HTTP `200` même si `GPU` infaisable), notice `D-08` (et case opt-in export `.fibc`).
   - Barre `<progress>` pour `gpu:cpu`/`gpu:cuda` (état indéterminé explicite pour `fibcalc`, `gpu:inproc` et `colab:*`), tableau comparatif des résultats (`sci`, `fibc_sha256`, durée, pic RAM/disque, badge de preuve honnête) + console `LogViewer` SSE filtrable par cible.
3. **Expert `CPU/` (`#cpu`)** : formulaires dédiés algorithmes (`fast`/`matrix`/`fft`/`all`/`gmp`), listes/plages (`-list`/`-range`, sans `-cert-out`), mémoire (`<entier>[K|M|G|T]`)/GC, calibration (`-calibrate`, `-calibration-profile`, `-auto-calibrate`) et génération `TitanCert v1.1`.
4. **Expert `GPU/` (`#gpu`)** : panneau `doctor` détaillé (Windows + WSL2 `/var/tmp`), simulateur `plan` (`R0..R3`, `B_leaf_GPU`, chaîne Toom, mode compact `SB2x2`/`SB3x3`), exécution `calc`/`list` (éclatement des certificats unitaires), options `--resume`, `--keep-checkpoints`, `-p`/`--precision`, `--merkle-chunk` et `--verify-merkle-chunk`.
5. **Expert `Colab/` (`#colab`)** : planificateur CU hors-ligne sur les **7 profils** (`T4`, `L4`, `A100-40`, `A100-80`, `H100-80`, `G4-96`, `CPU`), `--max-cu` (défaut `10.0`, `1.0` pour `probe`), `--burn-rate` (obligatoire sur `T4`/`G4`/`H100`/`none`), `--fallback-tier`/`--fallback-cpu`, `--high-mem`, `--allow-unmeasured`, `--remote-fibc-verify`, `--checkpoint`, `--export-notebook`, `--cpu-algo`, `-p`/`--challenge-primes`/`--merkle-chunk`/`--lease-file`, actions `probe`, `run`, `cross-verify` (toutes gardées par `<dialog>` natif `ColabConfirmModal` : `showModal()`, `closedby="closerequest"`, `autofocus` sur `Annuler`), gestion de session (`up`/`url`/`stop` + réutilisation `-s`/`--keep-session`) et panneau de coupe-circuit (`--orphans` / `--all`).
6. **Vérification & Artefacts (`#verify`)** : explorateur des artefacts confinés (`certs`, `exports`, `contracts` dorés), lancement `fibtitan verify --json` / `fibcalc -verify` (avec `boundary_sha256`) et `fibcalc -verify <c1> -compare-cert <c2> -machine`, inspecteur visuel `TitanCert v1.1` (tous les grands entiers lus via `BigInt()`), téléchargement sécurisé par ticket `30s`.
7. **Historique (`#history`)** : tableau filtrable et triable des jobs mathématiques `compute` (`jobs.jsonl`, hors builds), graphique comparatif SVG natif (`role="img"` + `<title>`, `aria-hidden="true"` sur icônes décoratives), export CSV/JSON.

---

## 8. Plan d'Implémentation (`K0`–`K4`), Matrice de Tests & Critères d'Acceptation

### 8.1 Découpage en 5 jalons incrémentaux

1. **Jalon `K0` — Socle Go `0-dep`, Domaine, Confinement `os.Root` & Invariants (`0 CU`)**
   - Créer `Cockpit/go.mod` (`module github.com/agbruneau/Fib/Cockpit`, `go 1.26.1`), `Cockpit/PLAN.md`, `.gitignore` complet (`/coverage.*`, `*.test`, `*.tmp`, `*.cert.json`, `*.fibc`, `*.key`, `*.pem`, `*.pub`, `*.seed`, `web/test-results/`, `web/playwright-report/`), `.golangci.yml`, `Makefile`, `scripts/tools.env`, `scripts/check.ps1` et `scripts/check.sh`.
   - Dans `Cockpit/scripts/check.sh` : réutiliser `ensure_go_toolchain()` (`~/go/pkg/mod/golang.org/toolchain@...`), exécuter `python3 -m py_compile` sur `wsl_supervisor.py`, **rejeter explicitement tout shim Windows `/mnt/*` pour `pnpm`** sous WSL2, lancer la suite complète Go + frontend + E2E sur Linux CI (`ubuntu-latest`) et supporter un mode explicite **`--go-only`** (avec diagnostic clair si `node >= 22`/`pnpm` Linux natif est absent sous WSL2 local, `check.ps1` demeurant la porte complète Windows 11).
   - Implémenter `internal/doc.go`, `internal/domain` (DTOs `uint64 -> string`, `wslpath.go`, parseur d'indices `0..2.5e18`, enum d'erreurs canonique, requêtes typées), `internal/artifacts` (`os.Root` Windows, `spillRoot.RemoveAll(jobID)`, `root.Close()` dans `t.Cleanup` avant `t.TempDir()`, chemin WSL2 `/var/tmp/fibcockpit/`, tickets `30s`), `internal/store` (JSONL atomique `compute` + export CSV/JSON), `internal/webui` (`embed_dev.go` + `embed_prod.go`).
   - Mettre en place `internal/arch_test.go` (bijection exacte **`10` paquets / `22` arêtes / `2` feuilles zéro-import `webui` + `domain`**) et `internal/invariants_test.go` (`0` dep, `0` `go.sum`, `0` import `CPU`/`GPU`/`Colab`, `0` shell, `unsafe` limité à `proc_windows.go`, `0` `//nolint`, `0` prop `style` JSX, UTF-8/LF, PowerShell 5.1, `ZeroCUAutomatedGates`, `MarkdownLinksValid` + tests négatifs).
2. **Jalon `K1` — Découverte, Adaptateurs Boîte Noire (`CPU/`, `GPU/`, `Colab/`), Superviseur WSL2 & Ordonnanceur**
   - Implémenter `internal/discovery` (détection Windows + WSL2, résolution Go `>= 1.26.1` WSL2 sans shell, liste blanche de 9 cibles build), `internal/adapters` (`cpu.go`, `gpu.go`, `colab.go`, `exitnorm.go`, `proc_windows.go` Job Object + `CREATE_NEW_PROCESS_GROUP` + `CTRL_BREAK_EVENT`, `proc_unix.go`, `embedded/wsl_supervisor.py`) et `internal/scheduler` (`gpuLocalMu`, `heavyLocalMu`, `colabMu`, `engineBuildMu` `RWMutex`, `job_kind`, FIFO, annulation + grâce `35s` + filet `fibcolab stop -s <name>`).
   - Tests unitaires exhaustifs avec faux exécutables Go compilés en `t.TempDir()` couvrant chaque code de sortie (§6.3), chaque drapeau obligatoire (`-algo`, `-timeout`, `-n` décimal strict, `-memory-limit`, `--merkle-chunk 16M`, `-o` vs `--format`, absence de `-q` sur `fibtitan` `cpu`/`cuda`, `fibcalc -verify <c1> -compare-cert <c2> -machine` sans `-q`), `fibtitan plan` `stdout` vide -> HTTP `200`, éclatement des certificats `fibtitan list`, spill WSL2 `/var/tmp/fibcockpit/` (zéro `/mnt/c`), `wsl_supervisor.py` EOF watchdog, `CTRL_BREAK_EVENT` et filet `fibcolab stop -s <name>`.
3. **Jalon `K2` — API REST, Hub SSE (`fetch()` streaming) & Tests d'Intégration Réels Locaux (`0 CU`)**
   - Implémenter `internal/api` (middlewares `Host`, `X-Cockpit-Token` en temps constant sur tous `/api/v1/*` hors `/health` et ticket download, `net/http.CrossOriginProtection` + `Origin`/`Sec-Fetch-Site`, CSP + en-têtes compagnons, `Unwrap() http.ResponseWriter` sur tout wrapper, handlers REST §5.1, hub SSE `fetch()` streaming avec `Last-Event-ID` et `SetWriteDeadline`) et `cmd/cockpit/main.go` (garde loopback `127.0.0.1`, `--open`, arrêt gracieux + `fibcolab stop --orphans`).
   - Tests d'intégration réels locaux (`0 CU`) contre les vrais binaires `CPU/` et `GPU/` (sur `F(0)`, `F(93)`, `F(94)`, `F(100_000)` et vecteurs `GPU/contracts/fib_*.fibc`) : `doctor`, `plan` (dont cas infaisable -> HTTP `200`), `POST /api/v1/jobs`, SSE, `verify` (`fibtitan` JSON + `fibcalc` `key=value`), `compare-certs` croisé `fibcalc` x `fibtitan` (`--merkle-chunk 16M`), téléchargement par ticket, et rejet `400` sur requête Colab sans `confirm_spend_cu` ou sans `burn_rate` sur tier non mesuré.
4. **Jalon `K3` — Frontend React `19+` / TypeScript / Vite `8+` (`pnpm`), Thèmes & Couverture Vitest (`> 90 %`)**
   - Initialiser `Cockpit/web/` avec `pnpm` (`react`, `react-dom`, `vite`, `typescript`, `vitest`, `@testing-library/react`, `eslint` flat config), 7 fichiers CSS correspondant aux 7 `@layer`, `public/theme-init.js` zéro-FOUC, `<meta name="color-scheme" content="dark">`, `@media (forced-colors: active)`, `@media (prefers-reduced-motion: no-preference)`, `font-variant-numeric: tabular-nums`, `0` style inline JSX.
   - Implémenter `api/client.ts`, `api/sse.ts` (`fetch()` streaming + `ReadableStream` + `TextDecoderStream` + `AbortController` + backoff), `lib/bigint.ts` (`BigInt()` explicite), composants réutilisables (`ColabConfirmModal` sur `<dialog>` natif `closedby="closerequest"` + `autofocus` sur `Annuler`, `ProofBadge`, `LogViewer`, `JobsDrawer`) et les 7 vues (§7).
   - Vérifier `tsc --noEmit`, `eslint`, `vitest --coverage` (`> 90 %` sur `web/src/`) et build embarqué `go build -tags embed_web` servant la SPA complète.
5. **Jalon `K4` — Tests E2E Playwright (`0 CU`), Documentation & Intégration Monorepo**
   - Ajouter `Cockpit/web/e2e/` (Playwright lancé contre le vrai binaire `cockpit.exe` embarqué avec adaptateurs locaux réels + faux `colab` `0 CU`) : vérification CSP, `0` requête réseau externe, parcours Studio + Verify + `ColabConfirmModal` + bascule thème `high-contrast` + navigation clavier. Sur Windows 11 local, installer Chromium via `pnpm exec playwright install chromium` (ou utiliser `channel: 'msedge'` / `'chrome'` en mode hors-ligne sur Edge/Chrome déjà présents).
   - Rédiger `Cockpit/README.md` et mettre à jour `Cockpit/PLAN.md`.
   - Ajouter `"github.com/agbruneau/Fib/Cockpit"` à `neighborModulePrefixes` dans [`../CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go), [`../GPU/internal/invariants_test.go`](../GPU/internal/invariants_test.go) et [`../Colab/internal/invariants_test.go`](../Colab/internal/invariants_test.go) (`0` modification de code de production).
   - Intégrer `Cockpit/` dans [`../README.md`](../README.md), [`../Makefile`](../Makefile), [`../scripts/check.ps1`](../scripts/check.ps1) (sync `tools.env` portée de 3-way à **4-way**), [`../scripts/check.sh`](../scripts/check.sh) et [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) (`100 %` `0 CU`).

### 8.2 Matrice de tests obligatoire (`100 %` à `0 CU`)

| Couche | Vérification exécutée | Coût CU | Seuil d'acceptation |
|---|---|---:|---|
| **Invariants, DAG & Superviseur (`Cockpit/internal/`)** | `TestArchitectureLayering` (`10` paquets / `22` arêtes / `2` feuilles) + `TestRepoInvariants` (`0` dep, `0` `go.sum`, `0` import `CPU`/`GPU`/`Colab`, `0` shell, `0` style inline JSX, `0` `//nolint`, UTF-8/LF, PS 5.1, `ZeroCUAutomatedGates`, `MarkdownLinksValid`) + `python3 -m py_compile` sur `wsl_supervisor.py` + tests négatifs | `0 CU` | `100 %` PASS |
| **Backend Go (`Cockpit/`)** | `go vet ./...`, `go test -race -shuffle=on -count=1 -covermode=atomic ./...`, `golangci-lint@v2.15.0`, `govulncheck@v1.7.0` | `0 CU` | `100 %` PASS, couverture globale **`> 90,0 %`** (`>= 95,0 %` sur `domain`, `artifacts`, `scheduler`), `0` issue, `0` vuln. |
| **Frontend React/TS (`Cockpit/web/`)** | `pnpm typecheck` (`tsc --noEmit`), `pnpm lint`, `pnpm test:coverage` (`vitest`), `pnpm build` (Windows `check.ps1` et Linux CI `ubuntu-latest` ; en WSL2 local sans Node Linux natif, `check.sh` rejette le shim `/mnt/*` et exige `--go-only` explicite avec diagnostic) | `0 CU` | `100 %` PASS, couverture **`> 90,0 %`**, `0` erreur/avertissement |
| **Binaire embarqué & E2E Playwright** | `go build -tags embed_web -trimpath` + suite `playwright test` sur binaire réel (`chromium` ou `channel: 'msedge'`/`'chrome'` hors-ligne) | `0 CU` | `100 %` PASS, `0` requête externe, `0` erreur console, CSP & token vérifiés |
| **Non-régression monorepo** | [`../scripts/check.ps1`](../scripts/check.ps1) (Windows) et [`../scripts/check.sh`](../scripts/check.sh) (WSL2/Linux) sur `CPU/`, `GPU/`, `Colab/` et interop | `0 CU` | `100 %` PASS (`0` régression) |

### 8.3 Critères d'acceptation finaux

- [x] `Cockpit/scripts/check.ps1` (porte complète Windows 11 PowerShell 5.1) et `Cockpit/scripts/check.sh` (complet Linux CI `ubuntu-latest` ; mode `--go-only` explicite avec diagnostic sous WSL2 local sans Node Linux natif, rejet du shim `/mnt/*`) passent à `100 %` à `0 CU` sans laisser de fichier temporaire (`/coverage.*`, `dist/` non suivi, processus fils orphelin).
- [x] `cockpit.exe` (compilé avec `-tags embed_web`) démarre en autonome sur `127.0.0.1:<port>` sans Node en cours d'exécution, sert la SPA complète et `theme-init.js`, bloque toute liaison non-loopback et valide `Host`, `X-Cockpit-Token` (y compris sur `fetch()` streaming SSE), `CrossOriginProtection` / `Origin`, CSP et en-têtes compagnons.
- [x] Un calcul `CPU/` (`fibcalc`) et un calcul `GPU/` (`fibtitan` Windows `inproc` + WSL2 `cuda`/`cpu` avec spill `ext4` `/var/tmp/fibcockpit/`) s'exécutent depuis le Studio avec `--merkle-chunk 16M` synchronisé, diffusent logs/progression en SSE, produisent des `TitanCert v1.1` inspectables et comparables par `fibcalc -verify <c1> -compare-cert <c2> -machine` sans `MISMATCH`, et conservent la précision exacte sur `N = 2_500_000_000_000_000_000` (`BigInt` / `json:",string"`).
- [x] Toute action Colab payante exige `confirm_spend_cu: true` + `gpu_tier` explicite + `max_cu` valide (défaut `10.0`, `1.0` pour `probe`) + `burn_rate` sur tiers non mesurés côté serveur et `<dialog>` natif UI ; les boutons `Stop` / `Purger orphelins` fonctionnent à `0 CU` ; l'annulation d'un job Colab déclenche `CTRL_BREAK_EVENT` (`35s`) puis le filet `fibcolab stop -s <name>`.
- [x] Les suites de tests et d'invariants de `CPU/`, `GPU/` et `Colab/` (incluant le verrou bidirectionnel `Fib/Cockpit` ajouté en `K4`) passent à `100 %` sans aucune régression.

> **Synthèse de validation QA (`2026-12-24`, `0 CU`) :** les `5/5` critères d'acceptation ci-dessus sont validés (voir [`PLAN.md`](PLAN.md) §8) — porte Windows complète `Cockpit/scripts/check.ps1` **PASS** (Go `-race` **`91,2 %`** global, `domain` **`98,7 %`**, `artifacts` **`95,5 %`**, `scheduler` **`96,8 %`**, `golangci-lint` `0`, `govulncheck` `0`, DAG `10/22/2` ; Vitest **`32/32` PASS**, **`95,53 %`** lignes / **`97,77 %`** fonctions ; Vite `8.4.5` `-tags embed_web` ; Playwright E2E **`6/6` PASS** `12,5 s`, `0` erreur console, `0` requête externe, `6` captures visuelles `1440×900` auditées avec `2` cycles QA résolus) et porte WSL2 `Cockpit/scripts/check.sh --go-only` **PASS** (Go **`91,0 %`**, `py_compile` + watchdog EOF `wsl_supervisor.py` vérifié).

### 8.4 Points `[À VALIDER EN RUNTIME]` sur Windows 11 lors de `K1`–`K4`

1. Comportement réel du teardown coopératif sur `POST /api/v1/jobs/{id}/cancel` et sur crash brutal simulé : vérifier que `wsl_supervisor.py` (EOF `stdin` -> `SIGTERM -pgid` -> `5s` -> `SIGKILL`) libère intégralement VRAM RTX 5080 et `/var/tmp/fibcockpit/` pour `fibtitan-cuda`, et que `CREATE_NEW_PROCESS_GROUP` + `CTRL_BREAK_EVENT` laisse `35s` au `SessionLease` de `fibcolab.exe` avant le filet `fibcolab stop -s <name>`.
2. Gestion de `CTRL_CLOSE_EVENT` (fermeture de la fenêtre console Windows) pour garantir la fermeture propre des `os.Root` (`root.Close()`), la purge `spillRoot.RemoveAll(jobID)` / `/var/tmp/fibcockpit/` et l'exécution du filet `fibcolab stop --orphans`.
3. Exécution headless de Playwright sur Windows 11 (`pnpm exec playwright install chromium` ou `channel: 'msedge'`/`'chrome'` en mode hors-ligne) et sur runners CI `ubuntu-latest` / `windows-latest`.

---

## 9. Historique des révisions (`v1.0 → v1.2`) & Synthèse `/grill-me` (`D1`–`D12`)

- **`v1.0` (`2026-12-23`)** : spécification initiale `FibCockpit` (Option A : Go `1.26.1` `0-dep` + SPA React/TS/Vite embarquée `//go:embed`).
- **`v1.1` (`2026-12-24`)** : intégration complète de l'audit adversaire (`9` critiques `CRIT-01..09`, `9` majeures `MAJ-01..09`, `8` mineures `MIN-01..08`), de l'audit environnement Windows 11 / WSL2 / Go `1.26.1` / Web 2026, et des **12 décisions `/grill-me` (`D1`–`D12`)** ci-dessous.
- **`v1.2` (`2026-12-24`)** : formalisation du thème visuel obligatoire **Black Dark Orange Brûlé** (palette `dark` obsidienne `#09090b` / surfaces `#111114`–`#211e22` / accents orange brûlé `#ea580c`–`#fdba74` vérifiés WCAG AA/AAA, palette `high-contrast` noir pur `#000000` / ambre brûlé `#ff9f43`–`#ffb347` `>= 10:1` AAA / texte `#ffffff` `21:1` + `@media (forced-colors: active)`, gabarit ergonomique de salle de contrôle) dans §3 `SEC-CKP-08`, §7 et §9, tout en conservant `100 %` des décisions `v1.1` (`D1`–`D12`).

| ID | Décision `/grill-me` | Option retenue & justification concise | Anomalies résolues |
|---|---|---|---|
| **`D1`** | **Spill & checkpoints WSL2 + `os.Root`** | Chemin Linux `ext4` natif `/var/tmp/fibcockpit/{spill,checkpoints}/<job_id>` (jamais `/mnt/c/...` `9p` qui casse `O_DIRECT`/`io_uring` et ignore `PUNCH_HOLE`), `doctor`/`plan` WSL2 avec `--spill-dir /var/tmp` ; `<dataDir>` Windows sous `os.OpenRoot`, purge via `spillRoot.RemoveAll(jobID)` et `root.Close()` en `t.Cleanup`. | `CRIT-01`, audit WSL2/Go |
| **`D2`** | **Auth unifiée & SSE (`fetch()` streaming)** | `Host` allowlist + `X-Cockpit-Token` (`ConstantTimeCompare`) sur tous `/api/v1/*` (hors `/health` et ticket download `30s`), `net/http.CrossOriginProtection` + `Origin`/`Sec-Fetch-Site` sur mutations ; **`fetch()` streaming SSE** (`ReadableStream` + `TextDecoderStream` + `AbortController`) remplaçant l'ancien transport `EventSource` (`0` cookie, `0` secret/ticket en URL) ; `Unwrap() http.ResponseWriter` obligatoire sur tout wrapper. | `CRIT-06`, audit Web/Go |
| **`D3`** | **Teardown coopératif Windows 11 + WSL2 + Colab** | Job Object Windows (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) sur moteurs locaux Windows ; superviseur Python stdlib embarqué (`wsl_supervisor.py`, `wsl.exe -e /usr/bin/python3 -I`, `0` shell, `setsid` + `EOF` watchdog `SIGTERM`/`5s`/`SIGKILL`) pour WSL2 ; session pré-générée `-s fc-ckp-<ts>-<rand4>`, `CREATE_NEW_PROCESS_GROUP` + `CTRL_BREAK_EVENT` (`35s` grâce) + filet inconditionnel `fibcolab stop -s <name>` / `--orphans` pour Colab. | `CRIT-07` |
| **`D4`** | **Contrats CLI `CPU/` & `GPU/` (métriques, progression, verify/compare)** | `fibcalc` : `-algo`/`-timeout` explicites, `-n` décimal pur, `-memory-limit <entier>[K\|M\|G\|T]`, `-format sci -machine -q` (retrait de `-d` inopérant), métriques lues depuis `TitanCert` JSON sur `N` unique, `0` progression granulaire, chronométrage Go sans `-cert-out` sur `-list`/`-range`, calibration complète (`-calibrate`/`-calibration-profile`), `fibcalc -verify <c1> -compare-cert <c2> -machine` sans `-q` ; `fibtitan` sans `-q` sur `cpu`/`cuda` pour `stderr` `[worker] ...` + `--resume`/`--keep-checkpoints`/`-p`/`--verify-merkle-chunk` ; `verify` gère JSON (`fibtitan`) et `key=value` (`fibcalc`). | `CRIT-02`, `CRIT-03`, `MAJ-01`, `MAJ-02`, `MAJ-09`, `MIN-07`, `MIN-08` |
| **`D5`** | **Synchronisation `--merkle-chunk`** | Défaut Cockpit explicite `--merkle-chunk 16M` (`{0, 1M..64M}`) propagé aux 3 moteurs (`fibcalc`, `fibtitan`, `fibcolab`), éliminant le `MISMATCH` (`16M` vs `0`) dans `CompareCerts`. | `CRIT-04` |
| **`D6`** | **Résilience `POST /api/v1/plan` sur `fibtitan plan`** | Routage WSL2 (`--spill-dir /var/tmp`) pour `N > 50M` ou `cpu`/`cuda` ; si exit `!= 0` avec `stdout` vide, classification `stderr` et retour HTTP `200` avec `GPUPlanDTO{ok: false, reason, bitlen/limbs/result_bytes O(1)}` (parité `fibcolab plan`). | `CRIT-05` |
| **`D7`** | **Complétude `Colab/` & `--max-cu 10.0`** | Défaut `max_cu = 10.0` (`1.0` pour `probe`), exposition complète (`burn_rate` requis sur `T4`/`G4`/`H100`/`none`, `fallback_tier`, `fallback_cpu`, `high_mem`, `allow_unmeasured`, `remote_fibc_verify`, `checkpoint`, `session`/`keep_session`, `merkle_chunk`, `export_notebook`, `cpu_algo`, `precision`, `challenge_primes`, `lease_file`), 7 profils (`+ CPU`), conversion `ttl_sec -> <N>s`, ajout cible `colab:probe`. | `CRIT-08`, `MAJ-03` |
| **`D8`** | **DAG exact `arch_test.go` & `wslpath` partagé** | **`10` paquets Go (`9` applicatifs + `internal`), `22` arêtes exactes, `2` feuilles zéro-import (`webui` + `domain`)** (`CMD -> WEB` retirée car `API` possède `WEB`), `WindowsToWSLPath`/`WSLToWindowsPath` dans `internal/domain/wslpath.go` (`0` duplication), interfaces DI (`EngineRunner`, `Builder`) explicitées. | `CRIT-09` |
| **`D9`** | **Builds locaux & concurrence** | Liste blanche de 9 cibles (`cpu-win`, `cpu-wsl`, `cpu-gmp`, `gpu-win`, `gpu-wsl`, `gpu-cpu`, `gpu-cuda`, `colab-win`, `colab-wsl`), résolution Go `>= 1.26.1` WSL2 sans shell, `RWMutex` par moteur anti-verrou `.exe` Windows et `job_kind: "compute" \| "build"` (builds exclus de `history/jobs.jsonl`). | `MAJ-04`, audit WSL2 |
| **`D10`** | **Monorepo, `PLAN.md`, `.gitignore` & WSL2 Node/Go** | Nuance d'isolation (`0` modif prod, ajout `Fib/Cockpit` aux 3 `invariants_test.go` et sync `tools.env` 4-way en `K4`), ajout `Cockpit/PLAN.md`, `.gitignore` complété (`/coverage.*`, artefacts, rapports Playwright), lien `../scripts/check.sh`, `check.sh` avec `ensure_go_toolchain()`, rejet shim `/mnt/*` `pnpm` et `--go-only` WSL2. | `MAJ-05`, `MAJ-06`, `MAJ-07`, `MIN-01`, `MIN-02`, `MIN-03`, audit WSL2 |
| **`D11`** | **Mode liste/plage & certificats unitaires** | `n1,n2,...` sur `CPU`+`GPU` ; `A..B` sur `CPU` (expansion `<= 64` termes sur `GPU`) ; éclatement de `ListJSONReport.Items[i].Certificate` en fichiers unitaires `<job_id>_n<N>.cert.json` (`<= 4 Kio`) vérifiables par `fibtitan verify` et `fibcalc -verify`. | `MAJ-02` |
| **`D12`** | **Web moderne 2026, codes §6.3 & précisions** | Stack `React 19+ / Vite 8+ / Vitest / ESLint flat config / Playwright` (install Chromium ou `msedge`/`chrome` hors-ligne) ; CSP prod `embed_web` + `form-action 'self'` + `X-Frame-Options`/`CORP`/`COOP`/`Permissions-Policy` + `theme-init.js` ; `<dialog>` natif (`closedby="closerequest"`, `autofocus` `Annuler`, `overscroll-behavior`) ; `<meta color-scheme>`, `forced-colors`, `prefers-reduced-motion`, `tabular-nums`, 7 fichiers CSS `@layer` ; codes §6.3 (`CPU`/`Colab` code `4`) ; RTX 5080 `16 Go` / `~12–14 Go` WDDM ; `uptime_ms`/`step`/`total`/`elapsed_ms` en `json:",string"`. | `MAJ-08`, `MIN-04`, `MIN-05`, `MIN-06`, audit Web 2026 |
