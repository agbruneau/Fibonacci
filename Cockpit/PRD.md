# PRD — `FibCockpit` (`Cockpit/`) : Cockpit Web Local Windows 11 pour Piloter `CPU/`, `GPU/` et `Colab/`

| Métadonnée | Valeur normative |
|---|---|
| **Titre** | Product & Engineering Requirements Document (PRD) — `FibCockpit` (`Cockpit/`) |
| **Version & Date** | **`1.0`** · `2026-12-23` |
| **Statut** | **Spécification prête pour implémentation (`K0`–`K4`)** |
| **Architecture retenue** | **Option A** : serveur HTTP/SSE en Go `1.26.1` (`module github.com/agbruneau/Fib/Cockpit`, **`0` dépendance tierce Go**, **`0` `go.sum`**) + SPA React/TypeScript (Vite, `pnpm`) embarquée dans un binaire unique `cockpit.exe` via `//go:embed` (`-tags embed_web`) |
| **Plateforme cible** | **Laptop Windows 11 (`amd64`) + WSL2 Ubuntu** (également compilable et testable sous Linux/WSL2) ; écoute stricte **`127.0.0.1:<port>`**, hors-ligne absolu (`0` CDN) |
| **Moteurs pilotés (boîte noire)** | [`../CPU/`](../CPU/README.md) (**FibCalc** / `fibcalc`), [`../GPU/`](../GPU/README.md) (**FibTitan** / `fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`) et [`../Colab/`](../Colab/README.md) (**FibColab** / `fibcolab`) |
| **Contrat d'isolation** | **`0` import Go depuis `CPU`, `GPU` ou `Colab`**, **`0` modification requise dans `CPU/`, `GPU/` ou `Colab/`**, préservation intégrale des gardes `0 CU` ([`CPU`](../CPU/internal/invariants_test.go), [`GPU`](../GPU/internal/invariants_test.go), [`Colab`](../Colab/internal/invariants_test.go)) |
| **Politique budgétaire & disque** | **`0 CU` au démarrage, en diagnostic, en planification et dans `100 %` des tests automatisés** ; lancement Colab opt-in protégé par double barrière (`confirm_spend_cu` + `--max-cu`) ; politique défaut **`D-08`** (`0 o` `.fibc` résiduel, seuls statistiques et `TitanCert <= 4 Kio` conservés ; chemins confinés par `os.Root`) |
| **Outils épinglés** | Go `>= 1.26.1` (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0` synchronisés 4-way avec [`../scripts/check.ps1`](../scripts/check.ps1)) ; Node `>= 22` (`v26.15.1` vérifié) + `pnpm` (`v11.10.0` vérifié) requis **uniquement au build/tests frontend** (zéro runtime Node à l'exécution de `cockpit.exe`) |
| **Discipline épistémique** | **`[VÉRIFIÉ]`** : contrat vérifié dans le code source actuel de `CPU/`, `GPU/`, `Colab/` et de la racine · **`[À VALIDER EN RUNTIME]`** : comportements dépendants de l'OS Windows 11 / WSL2 à prouver sur le binaire exécuté (`K1`–`K4`) |

---

## 1. Vision Produit, Périmètre & Principes Architecturaux

### 1.1 Problème résolu

Le monorepo [`Fib`](../README.md) réunit trois modules autonomes aux interfaces CLI, formats de sortie et contraintes d'exécution distincts :

- **`CPU/` (`fibcalc`)** : binaire natif Windows ou Linux/WSL2, 4 algorithmes (`fast`, `matrix`, `fft`, `gmp` opt-in), calibration, `TitanCert v1.1`, sortie texte `-machine` (sans `-json`), défaut `-algo all` et `-timeout 5m`, codes de sortie propres `{0, 1, 2, 3, 4, 130}` ([`../CPU/internal/apperrors/errors.go`](../CPU/internal/apperrors/errors.go) `[VÉRIFIÉ]`).
- **`GPU/` (`fibtitan`)** : orchestrateur natif Windows (`R0`/`R1` in-process) + exécution WSL2 obligatoire pour les workers C++20 (`fibtitan-cpu`) et CUDA (`fibtitan-cuda`, `R2`/`R3`), sortie `--json` structurée contenant des **`uint64` JSON bruts** ([`../GPU/internal/cli/run.go`](../GPU/internal/cli/run.go) `[VÉRIFIÉ]`), défaut `--timeout 120m`, codes `ARC-07` `{0, 2, 3, 4, 5}`.
- **`Colab/` (`fibcolab`)** : orchestrateur distant opt-in via WSL2 et `google-colab-cli` (`--auth=adc`), sortie `--json` déjà sérialisée en `json:",string"` ([`../Colab/internal/report/report.go`](../Colab/internal/report/report.go) `[VÉRIFIÉ]`), codes `ARC-07` `{0, 2, 3, 4, 5}`, plafond `--max-cu` (`10.0` par défaut dans [`../Colab/internal/budget/budget.go`](../Colab/internal/budget/budget.go) `[VÉRIFIÉ]`, max `50.0`) et gestion des sessions/orphelins (`leases.json`).

**`FibCockpit` (`Cockpit/`)** fournit une interface Web locale unique sur Windows 11 permettant d'observer l'état du matériel et du solde Colab (`0 CU`), planifier un calcul avant de le lancer, exécuter et comparer les 3 moteurs en temps réel (SSE), inspecter les certificats `TitanCert v1.1` / trames `"FIBC"` v1 et garder un historique consultable — le tout empaqueté dans **un seul exécutable `cockpit.exe`** sans modifier aucun moteur.

```mermaid
flowchart LR
    subgraph BROWSER["Navigateur Windows 11 (Edge / Chrome — Hors-ligne strict, CSP 'self')"]
        SPA["SPA React / TypeScript (BigInt, 0 style inline JSX)"]
        SSE["EventSource /api/v1/events (progression, logs, statut)"]
    end

    subgraph SERVER["cockpit.exe — Serveur Go 1.26.1 (127.0.0.1:<port>, 0 dep Go)"]
        API["internal/api (ServeMux, CSRF/Token/Origin, DTOs uint64->string)"]
        WEB["internal/webui (//go:embed dist/** via -tags embed_web)"]
        SCH["internal/scheduler (FIFO + verrous gpuLocalMu / heavyLocalMu / colabMu)"]
        DISC["internal/discovery (sonde 0 CU binaires, WSL2, builds liste blanche)"]
        ADP["internal/adapters (cpu, gpu, colab, exitnorm, pont Windows<->WSL2)"]
        ART["internal/artifacts (os.Root confiné + tickets téléchargement 30s)"]
        STO["internal/store (JSONL atomique + index mémoire)"]
    end

    subgraph ENGINES["Exécution boîte noire (0 shell, 0 import interne)"]
        WINCPU["Windows : CPU/build/fibcalc.exe"]
        WINGPU["Windows : GPU/build/fibtitan.exe (R0/R1)"]
        WSL["WSL2 (wsl.exe -e) : fibtitan Linux + fibtitan-cpu / fibtitan-cuda (R2/R3)"]
        COL["Windows ou WSL2 : fibcolab (.exe) -> colab CLI (opt-in CU)"]
    end

    SPA <-->|"REST JSON + X-Cockpit-Token"| API
    SSE <---|"SSE text/event-stream"| API
    BROWSER <---|"GET / (assets embarqués)"| WEB
    API --> SCH
    API --> DISC
    API --> ART
    API --> STO
    SCH --> ADP
    ADP --> WINCPU
    ADP --> WINGPU
    ADP --> WSL
    ADP --> COL
```

### 1.2 Non-objectifs explicites

1. **Aucune logique mathématique Fibonacci dans `Cockpit/`** : ni `math/big`, ni FFT/NTT, ni calcul de résidus ou vérification cryptographique réimplémentée — toute vérification passe par `fibtitan verify` ou `fibcalc -verify` / `-compare-cert`.
2. **Aucune exposition réseau** : `Cockpit` est un outil mono-utilisateur local sur `127.0.0.1`. Aucun mode multi-tenant, aucune authentification distante, aucun bind `0.0.0.0`.
3. **Aucune dépendance tierce Go ni CGO requis à l'exécution** : `Cockpit/go.mod` n'a aucune ligne `require` (pas de `go.sum`, pas de SQLite CGO, pas de framework HTTP externe — `net/http` de Go `1.26` suffit).
4. **Aucune requête réseau externe côté navigateur** : polices système, icônes SVG inline, graphiques SVG natifs légers, `0` CDN, `0` télémétrie.
5. **Aucun couplage inverse** : ni `CPU/`, ni `GPU/`, ni `Colab/` ne connaissent l'existence de `Cockpit/`.

---

## 2. Exigences Fonctionnelles (`EF-CKP-01` à `EF-CKP-12`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-CKP-01`** | **Découverte & build local des 3 moteurs (`0 CU`)** | Détecter automatiquement la présence et la fraîcheur des binaires `fibcalc` (Windows + WSL2), `fibtitan` (Windows + WSL2), `fibtitan-cpu`, `fibtitan-cuda` (WSL2) et `fibcolab` (Windows + WSL2), ainsi que `wsl.exe` et `go`. Proposer `POST /api/v1/build/{target}` (liste blanche stricte `cpu`, `gpu-win`, `gpu-wsl`, `gpu-cpu`, `gpu-cuda`, `colab`) exécutant les commandes de build sans shell avec logs en SSE. |
| **`EF-CKP-02`** | **Diagnostic matériel, disque & solde Colab (`0 CU`)** | Exposer `GET /api/v1/doctor` agrégeant : (1) `fibtitan doctor --json` (Windows natif et, si WSL2 présent, WSL2 pour obtenir `statfs("/mnt/c")`, profil disque `A`/`B`, GPU NVIDIA et chemins workers), et (2) `fibcolab auth-check --json` (`colab` version, email, 4 scopes ADC, solde `usage_balance_cu`, taux `usage_rate_cu_hour`, sessions actives et orphelines `fc-*`). |
| **`EF-CKP-03`** | **Planification pré-vol unifiée (`0 CU`)** | Exposer `POST /api/v1/plan` pour un indice strict `N` (`0..2_500_000_000_000_000_000`, transmis en chaîne décimale ou suffixée `K/M/B/G/T`) : invoque `fibtitan plan <N> --json` pour `GPU/`, `fibcolab plan <N> --gpu-profile <...> --mode <...> --json` pour `Colab/`, et calcule la taille exacte `bitlen`/`limbs`/`S_FIBC` + budget mémoire pour `CPU/`. Retourne les avertissements et l'admissibilité avant tout lancement. |
| **`EF-CKP-04`** | **Studio d'exécution multi-moteurs & streaming SSE** | Exposer `POST /api/v1/jobs` lançant `1` à `N` cibles parmi `cpu:fibcalc`, `gpu:inproc`, `gpu:cpu`, `gpu:cuda`, `colab:gpu`, `colab:cpu`, `colab:cross-verify` sur le même `N` (ou sur une liste/plage selon la cible). Par défaut (**`D-08`**) : `--format sci` + attestation `TitanCert v1.1` (`<= 4 Kio`) dans le dossier confiné `certs/`, `0 o` `.fibc` résiduel ; export `.fibc` strictement opt-in vers `exports/`. Diffuser les événements de cycle de vie, progression et logs sur `GET /api/v1/events`. |
| **`EF-CKP-05`** | **Ordonnanceur et verrous de ressources (`scheduler`)** | Protéger la stabilité du laptop Windows 11 : (1) `gpuLocalMu` : au plus `1` job `gpu:cuda` local simultané (`12 Go` VRAM / `16 Go` RTX 5080) ; (2) `heavyLocalMu` : sérialise les calculs locaux `N > 50M` (`cpu:fibcalc`, `gpu:cpu`, `gpu:cuda`) ; (3) `colabMu` : au plus `1` job Colab actif simultané (quota `1` GPU Colab). File FIFO bornée (`maxQueued = 32`), annulation immédiate (`POST /api/v1/jobs/{id}/cancel`) en file ou en cours d'exécution. |
| **`EF-CKP-06`** | **Pilotage expert `CPU/` (`FibCalc`)** | Exposer les options réelles de [`../CPU/internal/config/config.go`](../CPU/internal/config/config.go) `[VÉRIFIÉ]` : `-algo fast\|matrix\|fft\|all\|gmp` (**toujours passé explicitement**, défaut cockpit `fast` afin d'éviter le défaut CLI `all` qui triple le coût), `-timeout` (**toujours passé explicitement**, défaut CLI `5m`), `-memory-limit`, `-gc-control`, `-list` / `-range`, `-threshold` / `-fft-threshold` / `-strassen-threshold`, `-auto-calibrate`, `-cert-out` / `-merkle-chunk` / `-challenge-primes`, `-machine -q -d`. |
| **`EF-CKP-07`** | **Pilotage expert `GPU/` (`FibTitan`)** | Exposer les options réelles de [`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go) `[VÉRIFIÉ]` : `calc` / `list`, `--engine auto\|inproc\|cpu\|cuda`, `--compact auto\|off\|sb2\|sb3`, `--leaf-limbs`, `--punch-hole` / `--no-punch-hole`, `--challenge-primes 16..32`, `--merkle-chunk`, `--checkpoint-policy auto\|half\|quarter\|all\|off` (dossier confiné uniquement, auto-purgé `D-08`), `--threads`, `--timeout`. **Invariants imposés par l'adaptateur** : ne jamais combiner `-o` et `--format sci` (rejeté en code `2` par `finalizeAndValidateCommand` `[VÉRIFIÉ]`), router automatiquement `cpu`/`cuda` (et `auto` avec `N > 50M` ou `--leaf-limbs > 0`) vers le binaire Linux WSL2. |
| **`EF-CKP-08`** | **Pilotage expert `Colab/` (`FibColab`) & garde-fou CU** | Exposer `auth-check`, `plan`, `probe`, `run`, `cross-verify`, `session` (`up`/`status`/`url`/`stop`) et `stop` (`-s` / `--orphans` / `--all`). Le backend **refuse (`400 Bad Request`)** toute requête susceptible de consommer des CU si `confirm_spend_cu != true`, si `gpu_tier` est vide ou hors liste blanche `{A100, L4, T4, G4, H100, none}`, ou si `max_cu` est hors `(0, 50.0]`. L'UI impose une modale `ColabConfirmModal` affichant le plan (`estimated_max_cu`, `derived_timeout_sec`, `%` du solde réel) avant validation. Boutons `0 CU` permanents : `Stop session`, `Purger orphelins` (`--orphans`), `Arrêt d'urgence` (`--all`). |
| **`EF-CKP-09`** | **Vérification & comparaison d'artefacts (`FIBC` v1 / `TitanCert v1.1`)** | Exposer `POST /api/v1/verify` (choix du vérificateur `fibtitan` ou `fibcalc`, cible par identifiant d'artefact confiné dans `exports/`, `certs/` ou `contracts/` lecture seule) et `POST /api/v1/compare-certs` (`fibcalc -compare-cert`). Restituer et afficher sans ambiguïté le statut de preuve exact (`VERIFIED_END_TO_END`, `LOCAL_FIBC_VERIFIED_END_TO_END`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `CERT_CONSISTENT_NOT_E2E_PROOF`, `REMOTE_CERT_CONSISTENT`). |
| **`EF-CKP-10`** | **Historique persistant & export (`store`)** | Enregistrer chaque job terminé/échoué/annulé dans `<dataDir>/history/jobs.jsonl` par écriture atomique protégée par mutex (rotation automatique au-delà de `5 000` entrées ou `20 Mio`), avec filtres (`engine`, `status`, `min_n`, `max_n`) et export JSON/CSV (tous les grands entiers en chaînes décimales). |
| **`EF-CKP-11`** | **Sérialisation `uint64 -> string` & normalisation des codes de sortie** | Décoder les sorties JSON natives de `fibtitan` (`uint64` bruts) et `fibcolab` (`uint64` chaînes) dans des structs Go typées, puis exposer **exclusivement des chaînes décimales (`json:",string"`)** pour tous les `uint64` / `[]uint64` dans les réponses REST et événements SSE (`n`, `bitlen`, `limbs`, `low_limbs`, `top_limbs`, `challenge_primes`, `residues`, `*_bytes`, `*_ms`, `local_cu_cost`). Normaliser les codes de sortie des 3 moteurs vers un enum d'erreurs canonique (§6.3). |
| **`EF-CKP-12`** | **Ergonomie Windows 11 & arrêt gracieux** | Binaire `cockpit.exe` autonome (`--addr 127.0.0.1:8787`, `--repo-root`, `--data-dir`, `--open`, `--version`). Au `SIGINT`/`SIGTERM`, rejeter de nouveaux jobs, annuler les jobs locaux et laisser `35s` de grâce aux jobs Colab (avec filet `fibcolab stop --orphans` en cas de dépassement) avant arrêt du serveur HTTP. |

---

## 3. Exigences Non-Fonctionnelles & Sécurité Locale (`SEC-CKP-01` à `SEC-CKP-08`)

1. **`SEC-CKP-01` — Liaison strictement loopback (`127.0.0.1` / `[::1]`)** :
   - Au démarrage, `cmd/cockpit` résout l'hôte de `--addr` et **refuse de démarrer** (`ExitUsage = 2`) si l'adresse n'est pas strictement loopback (`127.0.0.1`, `localhost`, `::1`).
2. **`SEC-CKP-02` — Défense CSRF, DNS Rebinding & Tickets de téléchargement** :
   - Tout middleware vérifie `Host` (`127.0.0.1:<port>` ou `localhost:<port>`) ; toute requête non-`GET`/`HEAD` (`POST`/`DELETE`) exige à la fois :
     1. un en-tête `Origin` correspondant exactement à l'origine du serveur (ou absent uniquement si `Sec-Fetch-Site: same-origin`),
     2. l'en-tête `X-Cockpit-Token` égal au jeton CSPRNG `256` bits généré au démarrage du serveur et injecté dans une balise `<meta name="cockpit-token" content="...">` servie exclusivement sur `GET /` (jamais mis en cache : `Cache-Control: no-store`).
   - Le téléchargement direct par le navigateur (`GET /api/v1/artifacts/{scope}/{id}?ticket=<tok>`) passe par un ticket à usage unique valide `30s` émis par `POST /api/v1/artifacts/{scope}/{id}/ticket` (protégé par `X-Cockpit-Token`), afin que le jeton de session n'apparaisse jamais dans une URL ou l'historique navigateur.
3. **`SEC-CKP-03` — CSP stricte & Zéro ressource externe** :
   - En-têtes systématiques :
     - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`
     - `X-Content-Type-Options: nosniff`
     - `Referrer-Policy: no-referrer`
   - **Invariant statique** : `0` prop `style={...}` inline JSX dans `web/src/**/*.tsx` (vérifié par `invariants_test.go`), pour compatibilité native avec `style-src 'self'`.
   - **Invariant E2E Playwright** : `0` requête HTTP vers un hôte externe à `127.0.0.1` pendant le chargement et la navigation.
4. **`SEC-CKP-04` — Confinement disque par `os.Root` (`0` chemin client)** :
   - Aucune requête HTTP ne transmet de chemin filesystem brut (`--spill-dir`, `--checkpoint-dir`, `-o`, `--cert-out`, `--sign-key`, `-verify`).
   - Le paquet `internal/artifacts` ouvre des racines confinées via `os.OpenRoot` (`<dataDir>/certs`, `<dataDir>/exports`, `<dataDir>/spill`, `<dataDir>/checkpoints`, et `<repoRoot>/GPU/contracts` en lecture seule). Les identifiants d'artefacts sont validés par `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$` (rejet de `..`, `/`, `\`, `:`).
   - Sous politique `D-08`, le dossier temporaire `<dataDir>/spill/<job_id>` est supprimé par `os.RemoveAll` dans un `defer` sur succès, erreur ou annulation.
5. **`SEC-CKP-05` — Zéro shell (`SEC-EXEC-01`) & Tampons bornés** :
   - Aucun appel à `cmd.exe`, `powershell`, `pwsh`, `sh -c`, `bash -c` dans le code de production de `Cockpit/` (verrouillé par contrôle AST dans `internal/invariants_test.go`).
   - Tous les appels utilisent `exec.CommandContext(ctx, absBin, argv...)` (et `wsl.exe -e <absLinuxPath> <argv...>` pour les cibles WSL2).
   - Chaque flux `stdout`/`stderr` est borné par `LineCapWriter` (ligne max `4 Kio`, buffer mémoire max `256 Kio` par cible) et chaque réponse JSON CLI est lue avec `io.LimitReader` (`4 Mio` max).
6. **`SEC-CKP-06` — Gestion des processus enfants & arrêt Colab sécurisé sous Windows 11** :
   - Les processus locaux (`fibcalc.exe`, `fibtitan.exe`) sont rattachés à un Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) dans `internal/adapters/proc_windows.go` (seul fichier autorisé à utiliser `unsafe` pour les appels `kernel32.dll`, vérifié par `invariants_test.go`, à l'image de [`../GPU/internal/sysinfo/probe_windows.go`](../GPU/internal/sysinfo/probe_windows.go)) afin qu'aucun worker orphelin ne survive à une annulation ou fermeture.
   - Pour les jobs `Colab/`, l'annulation laisse jusqu'à `35s` de grâce à `fibcolab` pour exécuter son `SessionLease` (`colab stop` avec `3` tentatives + backoff) ; si le processus ne termine pas dans ce délai ou meurt anormalement, `scheduler` déclenche automatiquement `fibcolab stop -s <session>` (ou `--orphans`) en filet de sécurité (`0 CU` laissée active).
7. **`SEC-CKP-07` — Isolation boîte noire, zéro suppression de lint & `0 CU` en CI** :
   - `0` dépendance tierce Go (`0` `go.sum`), `0` `//nolint` en production, `0` `@ts-ignore`/`eslint-disable`/`any` en TypeScript, `0` import Go depuis `CPU/`, `GPU/` ou `Colab/`.
   - Encodage UTF-8 sans BOM + fins de lignes LF sur tous les fichiers texte, scripts `.ps1` conformes PowerShell 5.1 (ASCII 7 bits pur, `Set-StrictMode -Version Latest`, sans `&&`/`||`).
   - `100 %` des portes qualité (`scripts/check.ps1`, `scripts/check.sh`, CI GitHub Actions) s'exécutent à **`0 CU`** (vérifié par `ZeroCUAutomatedGates`).
8. **`SEC-CKP-08` — Accessibilité, thèmes & robustesse Frontend** :
   - Cascade CSS `@layer reset, tokens, base, layout, components, views, utilities;` ; thèmes `dark` (défaut) et `high-contrast` (`[data-theme="high-contrast"]`, persisté dans `localStorage`).
   - Contraste WCAG AA (`>= 4,5:1` texte, `>= 3,0:1` éléments interactifs) et AAA (`>= 7,0:1` en mode contraste élevé), focus visible au clavier, modales piégeant le focus (`<dialog>` natif / `Escape`), `aria-live="polite"` sur la progression et les alertes.

---

## 4. Architecture Logicielle Détaillée (Option A : Go + React/TS/Vite)

### 4.1 Choix d'empaquetage `//go:embed` sans polluer Git

Pour livrer un binaire unique `cockpit.exe` tout en évitant de commiter les bundles JS minifiés dans Git (et pour que `go test ./...` fonctionne toujours sur un clone frais avant `pnpm build`) :

- `internal/webui/embed_prod.go` (`//go:build embed_web`) embarque `//go:embed all:dist` produit par `pnpm --dir web build` (le dossier `internal/webui/dist/` est listé dans `Cockpit/.gitignore`).
- `internal/webui/embed_dev.go` (`//go:build !embed_web`) sert une page HTML minimale d'état (ou redirige/proxy en développement local avec Vite) afin que `go build ./...`, `go vet ./...` et `go test -race ./...` passent toujours indépendamment du build frontend.
- Les cibles `Makefile` (`build`, `build-win`) et les portes qualité (`scripts/check.ps1`, `scripts/check.sh`) compilent le frontend (`pnpm --dir web build`) puis construisent le binaire final avec **`go build -tags embed_web -trimpath`** et vérifient qu'il sert bien la SPA réelle (`GET /` retourne `200`, assets JS/CSS servis avec `200`, en-têtes CSP présents).

### 4.2 Arborescence cible de `C:\Github\Fib\Cockpit\`

```text
Cockpit/
├── PRD.md                            # Présent document de spécification
├── README.md                         # Guide de démarrage Windows 11 / WSL2 et architecture
├── Makefile                          # build-web, build, build-win, test, lint, vulncheck, check, clean
├── go.mod                            # module github.com/agbruneau/Fib/Cockpit (go 1.26.1, 0 dep)
├── .gitignore                        # build/, internal/webui/dist/, web/node_modules/, web/coverage/, *.exe, *.out
├── .golangci.yml                     # Configuration golangci-lint v2 stricte alignée sur CPU/GPU/Colab
├── cmd/
│   └── cockpit/
│       └── main.go                   # Parseur flags, garde 127.0.0.1, ouverture navigateur --open, arrêt gracieux
├── internal/
│   ├── api/                          # ServeMux HTTP, middlewares (Host/Origin/Token/CSP), handlers REST, hub SSE
│   ├── webui/                        # embed_prod.go (//go:build embed_web) & embed_dev.go + injection <meta> token
│   ├── scheduler/                    # File FIFO, verrous gpuLocalMu / heavyLocalMu / colabMu, annulation + filet Colab
│   ├── discovery/                    # Sonde 0 CU des binaires CPU/GPU/Colab + WSL2 + builds liste blanche
│   ├── adapters/                     # Adaptateurs boîte noire : cpu.go, gpu.go, colab.go, exitnorm.go, wslpath.go, proc_{windows,unix}.go
│   ├── artifacts/                    # Confinement os.Root (certs, exports, spill, checkpoints, contracts RO) & tickets 30s
│   ├── store/                        # Journal JSONL atomique + index mémoire + filtres + export CSV/JSON
│   ├── domain/                       # Feuille pure #1 : DTOs API (uint64 -> string), enum erreurs, validation indices 128b
│   ├── arch_test.go                  # Bijection stricte du DAG Clean Architecture (9 paquets / 18 arêtes / 1 feuille pure)
│   └── invariants_test.go            # 0 dep/go.sum, 0 import CPU/GPU/Colab, 0 shell, 0 style JSX, unsafe confiné, UTF-8/LF, PS 5.1, ZeroCU, MarkdownLinksValid
├── web/                              # Frontend React 19 + TypeScript strict + Vite 6 + Vitest + Playwright (pnpm)
│   ├── package.json                  # Dépendances prod minimales : react, react-dom ; dev : vite, typescript, vitest, @testing-library/react, playwright, eslint
│   ├── pnpm-lock.yaml
│   ├── tsconfig.json                 # strict, noUncheckedIndexedAccess, exactOptionalPropertyTypes, target ES2023
│   ├── vite.config.ts                # outDir: '../internal/webui/dist', emptyOutDir: true
│   ├── eslint.config.js              # Règles strictes TS/React, 0 any, 0 inline style
│   ├── index.html
│   ├── e2e/                          # Tests Playwright sur cockpit.exe réel avec faux moteurs (0 CU, 0 requête externe)
│   └── src/
│       ├── main.tsx
│       ├── App.tsx                   # Routeur par hash (#dashboard, #studio, #cpu, #gpu, #colab, #verify, #history)
│       ├── api/                      # client.ts (fetch + X-Cockpit-Token) & sse.ts (EventSource typé avec reconnexion)
│       ├── types/                    # api.ts & sse.ts (tous uint64 en string, unions discriminées strictes)
│       ├── lib/                      # bigint.ts (parseIndex, formatBytes, estimation O(1)), validators.ts, export.ts
│       ├── styles/                   # tokens.css, reset.css, layout.css, components.css, views.css (@layer, dark & high-contrast)
│       ├── components/               # StatusBadge, ProofBadge, IndexInput, LogViewer, ColabConfirmModal, JobsDrawer, ErrorBanner, ThemeToggle
│       └── views/                    # DashboardView, StudioView, CPUView, GPUView, ColabView, VerifyView, HistoryView
└── scripts/
    ├── check.ps1                     # Porte qualité Windows PowerShell 5.1 (Go + frontend pnpm, 0 CU)
    ├── check.sh                      # Porte qualité Linux/WSL2 équivalente (0 CU)
    └── tools.env                     # GOLANGCI_LINT et GOVULNCHECK synchronisés 4-way avec CPU/, GPU/, Colab/
```

### 4.3 Graphe Clean Architecture verrouillé (`arch_test.go`)

```mermaid
graph TD
    CMD["cmd/cockpit"]
    API["internal/api"]
    WEB["internal/webui"]
    SCH["internal/scheduler"]
    DISC["internal/discovery"]
    ADP["internal/adapters"]
    ART["internal/artifacts"]
    STO["internal/store"]
    DOM["internal/domain (Feuille pure #1)"]

    CMD --> API
    CMD --> WEB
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

`internal/domain` n'importe aucun paquet interne (`0` arête sortante). L'injection de dépendances par interfaces (`Executor`, `Discoverer`, `ArtifactStore`, `JobStore`, `EventBroker`) dans `api` et `scheduler` permet de tester `100 %` du backend en parallèle (`t.Parallel()`) et à `0 CU`.

---

## 5. Contrat API REST & Flux SSE (`/api/v1/*`)

### 5.1 Endpoints REST

Tous les corps JSON utilisent `Content-Type: application/json; charset=utf-8` et rejettent les champs inconnus (`dec.DisallowUnknownFields()`, corps plafonné à `1 Mio` via `http.MaxBytesReader`).

| Méthode & Route | Coût CU | Auth | Rôle |
|---|---:|---|---|
| `GET /api/v1/health` | `0` | Same-origin | État du processus (`ok`, `version`, `uptime_ms`, `embedded_ui`). |
| `GET /api/v1/discovery` | `0` | Token | État des 3 modules (`CPU/`, `GPU/`, `Colab/`), chemins des binaires détectés (Windows + WSL2), disponibilité `wsl.exe` / `go`. |
| `POST /api/v1/build/{target}` | `0` | Token + Origin | Lance un build local liste blanche (`cpu`, `gpu-win`, `gpu-wsl`, `gpu-cpu`, `gpu-cuda`, `colab`) dans le `scheduler` ; retourne `202 Accepted` + `job_id`. |
| `GET /api/v1/doctor` | `0` | Token | Agrège `fibtitan doctor --json` (Windows + WSL2) et `fibcolab auth-check --json` (scopes ADC, solde CU, sessions/orphelins). |
| `POST /api/v1/plan` | `0` | Token + Origin | Planification pré-vol unifiée pour `n` (`string`) et cibles sélectionnées (`fibtitan plan --json`, `fibcolab plan --json`, estimation `CPU/`). |
| `GET /api/v1/colab/status` | `0` | Token | Raccourci léger sur `fibcolab auth-check --json` (solde CU, taux actif, sessions actives et orphelines `fc-*`). |
| `POST /api/v1/colab/sessions/up` | **Opt-in** | Token + Origin + `confirm_spend_cu` | Démarre une session réutilisable bornée (`gpu_tier`, `ttl_sec <= 3000`, `max_cu`, `high_mem`). |
| `POST /api/v1/colab/sessions/url` | `0` | Token + Origin | Récupère l'URL Web d'une session active (`fibcolab session url -s <name> --json`). |
| `POST /api/v1/colab/stop` | `0` | Token + Origin | Coupe-circuit immédiat : `{ "scope": "single" \| "orphans" \| "all", "session": "..." }`. |
| `GET /api/v1/jobs` | `0` | Token | Liste des jobs actifs, en file et récents (`?limit=50`). |
| `POST /api/v1/jobs` | `0` ou **Opt-in** | Token + Origin (+ `confirm_spend_cu` si cible Colab) | Crée et enfile un job mono ou multi-cibles ; retourne `202 Accepted` + snapshot `JobDTO`. |
| `GET /api/v1/jobs/{id}` | `0` | Token | Détail complet d'un job (résultats par cible, certificats résumés, derniers logs bornés). |
| `POST /api/v1/jobs/{id}/cancel` | `0` | Token + Origin | Annule un job `queued` ou `running` (libération GPU/RAM et `colab stop` garanti). |
| `GET /api/v1/events` | `0` | Cookie/Token `GET` (same-origin) | Flux SSE (`text/event-stream`) avec `Last-Event-ID` et heartbeat `: ping` toutes les `15s`. |
| `POST /api/v1/verify` | `0` | Token + Origin | Vérifie un artefact confiné (`scope`, `id`, `verifier: "fibtitan" \| "fibcalc"`, `challenge_primes`, `merkle_chunk`, `require_ed25519`). |
| `POST /api/v1/compare-certs` | `0` | Token + Origin | Compare deux certificats confinés via `fibcalc -compare-cert`. |
| `GET /api/v1/artifacts` | `0` | Token | Liste les artefacts disponibles par portée (`certs`, `exports`, `contracts`). |
| `POST /api/v1/artifacts/{scope}/{id}/ticket` | `0` | Token + Origin | Émet un ticket à usage unique (`30s`) pour télécharger un artefact confiné. |
| `GET /api/v1/artifacts/{scope}/{id}?ticket=...` | `0` | Ticket 30s | Sert le fichier confiné (`Content-Disposition: attachment`) via `os.Root`. |
| `GET /api/v1/history` | `0` | Token | Requête filtrée sur l'historique JSONL (`?engine=...&status=...&format=json\|csv`). |

### 5.2 Contrat de sérialisation `uint64` et payload d'exemple

Tout entier potentiellement supérieur à `2^53 - 1` (et par cohérence **tous** les champs `uint64` / `[]uint64` des DTOs `domain`) est sérialisé en chaîne décimale :

```json
{
  "job_id": "job_20261223_123500_a1b2",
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
      "cert_artifact_id": "job_20261223_123500_a1b2_gpu_cuda.cert.json"
    }
  ]
}
```

### 5.3 Événements SSE (`GET /api/v1/events`)

| Événement | Payload clé |
|---|---|
| `snapshot` | État initial envoyé à la connexion (jobs actifs/en file + résumé `colab` en cache). |
| `job.updated` | Transition d'état d'un job (`queued` $\to$ `running` $\to$ `completed` / `failed` / `canceled`). |
| `target.progress` | `{ job_id, target_id, phase, step, total, percent, elapsed_ms }`. |
| `target.log` | `{ job_id, target_id, stream: "stdout"\|"stderr", line }` (débit borné, max `4 Kio`/ligne). |
| `colab.status` | Mise à jour du solde CU et des sessions actives après `auth-check`, `run`, `session` ou `stop`. |

Sur le handler SSE, le serveur appelle `http.NewResponseController(w).SetWriteDeadline(time.Time{})` afin que le `WriteTimeout` global du `http.Server` ne coupe jamais un flux SSE légitime, et `Flush()` après chaque événement.

---

## 6. Adaptation Boîte Noire des 3 Moteurs & Pont Windows 11 / WSL2

### 6.1 Matrice de routage Windows 11 ↔ WSL2

| Cible Cockpit | Exécuteur sur Windows 11 | Chemin binaire résolu | Raison vérifiée |
|---|---|---|---|
| `cpu:fibcalc` | **Natif Windows** (ou WSL2 si `-algo gmp` demandé) | `CPU/build/fibcalc.exe` (fallback `CPU/fibcalc.exe`) ; WSL2 `CPU/build/fibcalc-gmp` pour `gmp` | `fibcalc` tourne nativement sur Windows (`0` CGO) ; `-tags gmp` nécessite `libgmp-dev` sous WSL2 `[VÉRIFIÉ]`. |
| `gpu:inproc` | **Natif Windows** | `GPU/build/fibtitan.exe` | Régimes `R0`/`R1` (`N <= 50M`) tournent en pur Go natif Windows avec `0` sonde `[VÉRIFIÉ]`. |
| `gpu:cpu` / `gpu:cuda` | **WSL2 (`wsl.exe -e`)** | `/mnt/<drive>/.../GPU/build/fibtitan` + `--worker-dir .../GPU/build` | Les workers natifs `fibtitan-cpu` (C++20 `x86-64-v3`) et `fibtitan-cuda` (CUDA 13.0 `sm_120`, `io_uring`, `PUNCH_HOLE`) sont des binaires ELF Linux `[VÉRIFIÉ]`. |
| `colab:*` | **Natif Windows** (qui appelle lui-même `wsl.exe -e` pour `colab`) ou **WSL2** | `Colab/build/fibcolab.exe` | `fibcolab` gère déjà nativement `wsl.exe -e` et le registre `~/.config/fibcolab/leases.json` `[VÉRIFIÉ]`. |

**Traduction de chemins Windows ↔ WSL2 (`internal/adapters/wslpath.go`)** : conversion pure en Go des chemins locaux confinés (`C:\...` $\leftrightarrow$ `/mnt/c/...`, validation stricte lettre de lecteur ASCII `A-Z`, rejet des chemins UNC `\\server\...`), testée unitairement sans invoquer `wslpath`.

### 6.2 Drapeaux imposés par l'adaptateur (anti-pièges vérifiés dans le code)

1. **`CPU/` (`fibcalc`)** ([`../CPU/internal/config/config.go`](../CPU/internal/config/config.go) `[VÉRIFIÉ]`) :
   - Toujours passer `-algo <fast|matrix|fft|all|gmp>` explicitement (jamais laisser le défaut `all` par surprise).
   - Toujours passer `-timeout <dur>` explicitement (le défaut `5m` couperait les calculs longs).
   - Toujours passer `-machine -q` (sortie sans ANSI), `-format sci` + `-cert-out <confined>` par défaut (`D-08`), et `-format bin -o <confined>` uniquement si export `.fibc` opt-in activé.
   - Pour extraire des métriques structurées fiables de `fibcalc` (qui n'a pas de flag `-json`), l'adaptateur lit le `TitanCert v1.1` JSON écrit via `-cert-out` (pour les calculs unitaires) et parse les lignes déterministes `-machine -d` pour la durée et les listes/plages.
2. **`GPU/` (`fibtitan`)** ([`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go) `[VÉRIFIÉ]`) :
   - Toujours passer `--json` et `--timeout <dur>` (défaut `120m`).
   - En mode défaut `D-08` : `--format sci --cert-out <confined>` **sans `-o`** ; en mode export `.fibc` opt-in : `-o <confined>.fibc` **sans `--format sci`** (rejeté sinon en `ExitUsage = 2`).
   - Toujours passer `--spill-dir <confined_spill>` (jamais un chemin client, jamais Drive `G:\` ou `FAT32`).
   - Décoder `stdout` JSON en structs Go `uint64` puis convertir vers les DTOs `domain` (`json:",string"`).
3. **`Colab/` (`fibcolab`)** ([`../Colab/internal/cli/parse.go`](../Colab/internal/cli/parse.go) `[VÉRIFIÉ]`) :
   - Toujours passer `--json`, `--auth adc` (ou `oauth2` si configuré), `--gpu <tier>` explicite (jamais vide sur `probe`/`run`/`cross-verify`/`session up`), `--max-cu <float>` (défaut UI `1.0` conservateur pour l'interactivité, ou valeur ajustée par l'utilisateur dans `(0, 50.0]` ; rappel : `DefaultMaxCU` CLI de `fibcolab` vaut `10.0` `[VÉRIFIÉ]`), et `--yes-spend-cu` **uniquement** quand `confirm_spend_cu == true`.
   - Ne jamais passer `--pull-fibc` sauf opt-in explicite avec `--max-pull-bytes <= 64M`.

### 6.3 Normalisation canonique des codes de sortie (`internal/adapters/exitnorm.go`)

| Moteur | Code brut | Code canonique Cockpit | Gravité / Action UI proposée |
|---|---:|---|---|
| `CPU/` (`fibcalc`) | `0` | `OK` | Succès |
| `CPU/` (`fibcalc`) | `1` | `ERR_RUNTIME_IO` | Afficher logs `stderr` |
| `CPU/` (`fibcalc`) | `2` | `ERR_TIMEOUT` | Proposer d'augmenter `-timeout` |
| `CPU/` (`fibcalc`) | `3` | `ERR_VERIFY_FAILED` | Alerte divergence entre algorithmes / comparaison certificats |
| `CPU/` (`fibcalc`) | `4` | `ERR_PREFLIGHT_RAM` ou `ERR_USAGE` *(classifié via `stderr`)* | Ajuster `-memory-limit` ou paramètres |
| `CPU/` (`fibcalc`) | `130` | `ERR_CANCELED` | Annulé par utilisateur |
| `GPU/` (`fibtitan`) | `0` | `OK` | Succès |
| `GPU/` (`fibtitan`) | `2` | `ERR_USAGE` | Erreur de paramètres |
| `GPU/` (`fibtitan`) | `3` | `ERR_VERIFY_FAILED` | Échec intégrité `.fibc` / `TitanCert` / Ed25519 / Merkle |
| `GPU/` (`fibtitan`) | `4` | `ERR_BINARY_MISSING` / `ERR_PREFLIGHT_RAM` / `ERR_PREFLIGHT_DISK` / `ERR_RUNTIME_IO` *(classifié via JSON `reason`/`stderr`)* | Proposer build worker manquant ou mode `--compact sb2` |
| `GPU/` (`fibtitan`) | `5` | `ERR_TIMEOUT` ou `ERR_CANCELED` *(selon `ctx.Err()`)* | Augmenter `--timeout` ou confirmer annulation |
| `Colab/` (`fibcolab`) | `0` | `OK` | Succès |
| `Colab/` (`fibcolab`) | `2` | `ERR_USAGE` | Consentement CU, `--max-cu`, `--burn-rate` ou flag invalide |
| `Colab/` (`fibcolab`) | `3` | `ERR_VERIFY_FAILED` | Divergence `CPU` × `GPU`, Ed25519 ou auto-test `sm_75` |
| `Colab/` (`fibcolab`) | `4` | `ERR_AUTH_COLAB` / `ERR_QUOTA_COLAB` / `ERR_PREFLIGHT_DISK` / `ERR_RUNTIME_IO` *(classifié via JSON `reason`/`stderr`)* | Afficher commande `gcloud auth` ou repli `--fallback-tier` |
| `Colab/` (`fibcolab`) | `5` | `ERR_TIMEOUT` ou `ERR_CANCELED` *(selon `ctx.Err()`)* | Vérifier `colab sessions` (`0` orphelin) |

---

## 7. Conception UX & Vues du Cockpit Web (`web/src/`)

L'interface est structurée en **7 vues** accessibles par barre latérale fixe (routeur par hash `#dashboard`, `#studio`, `#cpu`, `#gpu`, `#colab`, `#verify`, `#history`), accompagnées d'un **tiroir global des jobs (`JobsDrawer`)** et d'un **bandeau supérieur** affichant en permanence : statut connexion SSE, santé des 3 moteurs, solde Colab (`CU`), compteur de sessions Colab actives (avec bouton `Stop all` rouge si `> 0`) et bascule de thème `dark` / `high-contrast`.

1. **Tableau de bord (`#dashboard`)** :
   - 3 cartes moteur (`CPU/ FibCalc`, `GPU/ FibTitan`, `Colab/ FibColab`) indiquant les binaires détectés (Windows/WSL2) avec bouton de build local `0 CU` si manquant.
   - Carte matériel local (`doctor`) : CPU, RAM disponible, GPU NVIDIA (`VRAM`), profil disque `A`/`B` (`statfs("/mnt/c")`).
   - Carte Google Colab (`0 CU`) : statut ADC / 4 scopes, solde CU, sessions actives et alerte orphelins `fc-*`.
   - Liste des 5 derniers jobs et raccourcis vers le Studio.
2. **Studio comparatif (`#studio`)** :
   - Saisie d'indice `N` validée en `BigInt` (`0`..`2,5e18`, présets `1M`, `100M`, `1B`, `10B`, `100B`, `500B`, `1T`) avec indicateurs $O(1)$ instantanés côté client (`bitlen`, `limbs`, taille `FIBC`, chiffres décimaux estimés).
   - Sélection multi-cibles (`CPU`, `GPU inproc/cpu/cuda`, `Colab gpu/cpu/cross-verify`), panneau pré-vol en temps réel (`POST /api/v1/plan`, `0 CU`), notice `D-08` (et case opt-in export `.fibc`).
   - Tableau comparatif des résultats (`sci`, `fibc_sha256`, durée, pic RAM/disque, badge de preuve honnête) + console de logs SSE filtrable par cible.
3. **Expert `CPU/` (`#cpu`)** : formulaires dédiés algorithmes (`fast`/`matrix`/`fft`/`all`/`gmp`), listes/plages (`-list`/`-range`), mémoire/GC, calibration et génération `TitanCert v1.1`.
4. **Expert `GPU/` (`#gpu`)** : panneau `doctor` détaillé, simulateur `plan` (`R0..R3`, `B_leaf_GPU`, chaîne Toom, mode compact `SB2x2`/`SB3x3`), exécution `calc`/`list`, options Merkle/checkpointing confiné.
5. **Expert `Colab/` (`#colab`)** : planificateur CU hors-ligne par profil GPU (`L4`, `A100-40`, `A100-80`, `H100-80`, `G4-96`, `T4`), actions `probe`, `run`, `cross-verify` (toutes gardées par `ColabConfirmModal`), gestion de session (`up`/`url`/`stop`) et panneau de coupe-circuit (`--orphans` / `--all`).
6. **Vérification & Artefacts (`#verify`)** : explorateur des artefacts confinés (`certs`, `exports`, `contracts` dorés), lancement `fibtitan verify` / `fibcalc -verify` et `fibcalc -compare-cert`, inspecteur visuel `TitanCert v1.1` (tous les grands entiers affichés sans troncature `Number`), téléchargement sécurisé par ticket `30s`.
7. **Historique (`#history`)** : tableau filtrable et triable des jobs JSONL, graphique comparatif SVG natif (latence par indice/moteur), export CSV/JSON.

---

## 8. Plan d'Implémentation (`K0`–`K4`), Matrice de Tests & Critères d'Acceptation

### 8.1 Découpage en 5 jalons incrémentaux

1. **Jalon `K0` — Socle Go `0-dep`, Domaine, Confinement `os.Root` & Invariants (`0 CU`)**
   - Créer `Cockpit/go.mod` (`module github.com/agbruneau/Fib/Cockpit`, `go 1.26.1`), `.gitignore`, `.golangci.yml`, `Makefile`, `scripts/tools.env` (aligné sur `CPU/`, `GPU/`, `Colab/`), `scripts/check.ps1` et `scripts/check.sh`.
   - Implémenter `internal/domain` (DTOs `uint64 -> string`, parseur d'indices `0..2.5e18`, enum d'erreurs canonique, requêtes typées avec validation stricte), `internal/artifacts` (`os.Root` + tickets `30s`), `internal/store` (JSONL atomique + export CSV/JSON), `internal/webui` (`embed_dev.go` + `embed_prod.go`).
   - Mettre en place `internal/arch_test.go` (bijection DAG) et `internal/invariants_test.go` (`0` dep, `0` `go.sum`, `0` import `CPU`/`GPU`/`Colab`, `0` shell, `unsafe` limité à `proc_windows.go`, `0` `//nolint`, `0` prop `style` JSX, UTF-8/LF, PowerShell 5.1, `ZeroCUAutomatedGates`, `MarkdownLinksValid` + tests négatifs).
2. **Jalon `K1` — Découverte, Adaptateurs Boîte Noire (`CPU/`, `GPU/`, `Colab/`), Pont WSL2 & Ordonnanceur**
   - Implémenter `internal/discovery` (détection Windows + WSL2, liste blanche build `0` shell), `internal/adapters` (`cpu.go`, `gpu.go`, `colab.go`, `exitnorm.go`, `wslpath.go`, `proc_windows.go` Job Object, `proc_unix.go`) et `internal/scheduler` (`gpuLocalMu`, `heavyLocalMu`, `colabMu`, FIFO, annulation + grâce `35s` + filet `fibcolab stop`).
   - Tests unitaires exhaustifs avec faux exécutables Go compilés en `t.TempDir()` couvrant chaque code de sortie, chaque drapeau obligatoire (`-algo`, `-timeout`, `-o` vs `--format`), la normalisation `uint64 -> string` et le filet `colab stop` sur annulation.
3. **Jalon `K2` — API REST, Hub SSE & Tests d'Intégration Réels Locaux (`0 CU`)**
   - Implémenter `internal/api` (middlewares `Host`/`Origin`/`X-Cockpit-Token`/CSP, tous les handlers REST §5.1, hub SSE avec `Last-Event-ID` et `SetWriteDeadline`) et `cmd/cockpit/main.go` (garde loopback `127.0.0.1`, `--open`, arrêt gracieux).
   - Tests d'intégration réels locaux (`0 CU`) contre les vrais binaires `CPU/` et `GPU/` (sur `F(0)`, `F(93)`, `F(94)`, `F(100_000)` et vecteurs `GPU/contracts/fib_*.fibc`) : `doctor`, `plan`, `POST /api/v1/jobs`, SSE, `verify`, `compare-certs`, téléchargement par ticket, et rejet `400` sur requête Colab sans `confirm_spend_cu`.
4. **Jalon `K3` — Frontend React 19 / TypeScript / Vite (`pnpm`), Thèmes & Couverture Vitest (`> 90 %`)**
   - Initialiser `Cockpit/web/` avec `pnpm` (`react`, `react-dom`, `vite`, `typescript`, `vitest`, `@testing-library/react`, `eslint`), CSS `@layer` (`dark` + `high-contrast`, `0` style inline JSX).
   - Implémenter `api/`, `lib/bigint.ts`, composants réutilisables (`ColabConfirmModal`, `ProofBadge`, `LogViewer`, `JobsDrawer`) et les 7 vues (§7).
   - Vérifier `tsc --noEmit`, `eslint`, `vitest --coverage` (`> 90 %` sur `web/src/`) et build embarqué `go build -tags embed_web` servant la SPA complète.
5. **Jalon `K4` — Tests E2E Playwright (`0 CU`), Documentation & Intégration Monorepo**
   - Ajouter `Cockpit/web/e2e/` (Playwright lancé contre le vrai binaire `cockpit.exe` embarqué avec adaptateurs locaux réels + faux `colab` `0 CU`) : vérification CSP, `0` requête réseau externe, parcours Studio + Verify + `ColabConfirmModal` + bascule thème `high-contrast` + navigation clavier.
   - Rédiger `Cockpit/README.md`, ajouter `Cockpit/` à [`../README.md`](../README.md), [`../Makefile`](../Makefile), [`../scripts/check.ps1`](../scripts/check.ps1) (sync `tools.env` 4-way), `scripts/check.sh` et [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) (`100 %` `0 CU`).

### 8.2 Matrice de tests obligatoire (`100 %` à `0 CU`)

| Couche | Vérification exécutée | Coût CU | Seuil d'acceptation |
|---|---|---:|---|
| **Invariants & DAG (`Cockpit/internal/`)** | `TestArchitectureLayering` + `TestRepoInvariants` (`0` dep, `0` `go.sum`, `0` import `CPU`/`GPU`/`Colab`, `0` shell, `0` style inline JSX, `0` `//nolint`, UTF-8/LF, PS 5.1, `ZeroCUAutomatedGates`, `MarkdownLinksValid`) + tests négatifs | `0 CU` | `100 %` PASS |
| **Backend Go (`Cockpit/`)** | `go vet ./...`, `go test -race -shuffle=on -count=1 -covermode=atomic ./...`, `golangci-lint@v2.15.0`, `govulncheck@v1.7.0` | `0 CU` | `100 %` PASS, couverture globale **`> 90,0 %`** (`>= 95,0 %` sur `domain`, `artifacts`, `scheduler`), `0` issue, `0` vuln. |
| **Frontend React/TS (`Cockpit/web/`)** | `pnpm typecheck` (`tsc --noEmit`), `pnpm lint`, `pnpm test:coverage` (`vitest`), `pnpm build` | `0 CU` | `100 %` PASS, couverture **`> 90,0 %`**, `0` erreur/avertissement |
| **Binaire embarqué & E2E Playwright** | `go build -tags embed_web -trimpath` + suite `playwright test` sur binaire réel | `0 CU` | `100 %` PASS, `0` requête externe, `0` erreur console, CSP & token vérifiés |
| **Non-régression monorepo** | `scripts/check.ps1` (Windows) et `scripts/check.sh` (WSL2) sur `CPU/`, `GPU/`, `Colab/` et interop | `0 CU` | `100 %` PASS (`0` régression) |

### 8.3 Critères d'acceptation finaux

- [ ] `Cockpit/scripts/check.ps1` (Windows 11 PowerShell 5.1) et `Cockpit/scripts/check.sh` (WSL2 Ubuntu) passent à `100 %` à `0 CU` sans laisser de fichier temporaire (`coverage.*`, `dist/` non suivi, processus fils orphelin).
- [ ] `cockpit.exe` (compilé avec `-tags embed_web`) démarre en autonome sur `127.0.0.1:<port>` sans Node en cours d'exécution, sert la SPA complète, bloque toute liaison non-loopback et valide `Host`, `Origin`, `X-Cockpit-Token` et CSP.
- [ ] Un calcul `CPU/` (`fibcalc`) et un calcul `GPU/` (`fibtitan` Windows `inproc` + WSL2 `cuda`/`cpu`) s'exécutent depuis le Studio, diffusent leur progression en SSE, produisent des `TitanCert v1.1` inspectables et conservent la précision exacte sur `N = 2_500_000_000_000_000_000` (`BigInt` / `json:",string"`).
- [ ] Toute action Colab payante exige `confirm_spend_cu: true` + `gpu_tier` explicite + `max_cu` valide côté serveur et UI ; les boutons `Stop` / `Purger orphelins` fonctionnent à `0 CU` ; l'annulation d'un job Colab déclenche l'arrêt garanti de la session.
- [ ] Les suites de tests et d'invariants de `CPU/`, `GPU/` et `Colab/` passent à `100 %` sans aucune régression.

### 8.4 Points `[À VALIDER EN RUNTIME]` sur Windows 11 lors de `K1`–`K4`

1. Comportement exact de l'interruption coopérative d'un enfant `wsl.exe -e` sous Windows 11 lors d'un `POST /api/v1/jobs/{id}/cancel` (vérifier que le worker Linux `fibtitan-cuda` et le filet `fibcolab stop` libèrent bien VRAM, `/tmp` et session Colab dans le délai de grâce `35s`).
2. Gestion de `CTRL_CLOSE_EVENT` (fermeture de la fenêtre console Windows) pour garantir le teardown propre des jobs et des fichiers temporaires de `<dataDir>/spill/`.
3. Latence d'installation et d'exécution headless de Playwright (`chromium`) sur Windows 11 et sur runner CI `ubuntu-latest` / `windows-latest`.
