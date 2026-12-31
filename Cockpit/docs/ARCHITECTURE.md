# Architecture technique — `FibCockpit` (`Cockpit/`)

> **Module** : `github.com/agbruneau/Fib/Cockpit` (`go 1.26.1`, `0` dépendance tierce Go, `0` `go.sum`)
> **Rôle** : Interface Web locale souveraine sur boucle locale stricte (`127.0.0.1`) pilotant en boîte noire les trois moteurs [`CPU/`](../../CPU/README.md), [`GPU/`](../../GPU/README.md) et [`Colab/`](../../Colab/README.md).
> **Références** : [`Cockpit/README.md`](../README.md) · [`Docs/SAD.md`](../../Docs/SAD.md) · [`Docs/DATA_AND_CONTRACTS.md`](../../Docs/DATA_AND_CONTRACTS.md)

---

## 1. Couches Clean Architecture & DAG bijectif (`10/22/2`)

Le graphe des imports internes est verrouillé de manière bijective dans [`internal/arch_test.go`](../internal/arch_test.go) (`10` paquets, `22` arêtes dirigées exactes, `2` feuilles sans import interne) :

```mermaid
flowchart TB
    CMD["cmd/cockpit"] --> API["internal/api"]
    CMD --> SCHED["internal/scheduler"]
    CMD --> DISC["internal/discovery"]
    CMD --> ADPT["internal/adapters"]
    CMD --> ART["internal/artifacts"]
    CMD --> STORE["internal/store"]
    CMD --> DOM["internal/domain (feuille)"]

    API --> WEBUI["internal/webui (feuille //go:embed)"]
    API --> SCHED
    API --> DISC
    API --> ADPT
    API --> ART
    API --> STORE
    API --> DOM

    SCHED --> ADPT
    SCHED --> ART
    SCHED --> STORE
    SCHED --> DOM

    DISC --> DOM
    ADPT --> ART
    ADPT --> DOM
    ART --> DOM
    STORE --> DOM
```

- **Mode `//go:embed` dual** : `-tags embed_web` (`internal/webui/embed_prod.go`) embarque le bundle Vite/React compilé (`internal/webui/dist/`) dans un binaire unique sans dépendance Node au runtime ; sans tag (`embed_dev.go`), `go test -race ./...` passe sur un clone nu.
- **Intégrité `BigInt` (`ADR-009`)** : tous les champs `uint64` et `[]uint64` (`Uint64Slice`) de l'API REST et du flux SSE sont encodés en chaînes décimales JSON (`json:",string"`) pour prévenir toute troncature IEEE 754 au-delà de $2^{53} - 1$.

---

## 2. Surface HTTP locale (`22` routes) & sécurité par conception

- **Loopback strict (`SEC-CKP-01`)** : `domain.ValidateLoopbackAddr` n'autorise que `127.0.0.1`, `localhost` ou `[::1]` (`ExitUsage = 2` sur toute autre adresse).
- **Authentification & anti-CSRF (`SEC-CKP-02`)** : jeton CSPRNG `256` bits injecté dans `<meta name="cockpit-token">` (`Cache-Control: no-store`), vérifié en temps constant (`X-Cockpit-Token`) sur les `22` routes `/api/v1/*` (`21` REST + `1` flux SSE `GET /api/v1/events` consommé via `fetch()` + `ReadableStream`, `0` `EventSource`, `0` cookie) et complété par `http.CrossOriginProtection` + validation `Host`/`Origin`/`Sec-Fetch-Site`. Les téléchargements passent par un ticket éphémère `30 s` à usage unique (`max 1 024` actifs).
- **CSP & confinement fichiers (`SEC-CKP-03..05`)** : CSP `default-src 'self'; script-src 'self'; style-src 'self'; ...`, `0` style JSX inline (`eslint` + `verify_invariants.go`), **`6` poignées `*os.Root`** dans `internal/artifacts` (`certs/`, `exports/`, `spill/`, `checkpoints/`, `leases/`, `GPU/contracts/` RO) + **`1` poignée `*os.Root`** dans `internal/store` (`history/`).
- **Vérification cryptographique Ed25519** : `domain.VerifyNativeCertEd25519` vérifie cryptographiquement `ed25519.Verify` sur le domaine canonique `"FIBTITAN-SIG-V1" || pubkey(32 o) || cert_sha256(32 o)` avant de renseigner `ed25519_verified` dans les adaptateurs `cpu.go` et `gpu.go` (une signature malformée ou falsifiée rapporte explicitement `false`).

---

## 3. Concurrence, ordonnanceur & supervision OS

### Ordre de verrouillage déterministe (`internal/scheduler`)

`Scheduler` applique un ordre strict et sans interblocage prouvé par `formal/tla/CockpitScheduler.tla` et fuzze par `FuzzSchedulerStateMachine` :

1. **`engineBuildMu[engine]` (`ctxRWMutex`)** : verrou lecteur/écrivain à préférence écrivain **annulable par contexte** (`RLockCtx` / `LockCtx`) empêchant toute collision entre un build local et l'exécution d'un binaire `.exe`, tout en garantissant qu'un calcul annulé débloque immédiatement derrière un build actif (`<= 15 min`).
2. **`heavyLocalSem` (`N > 50M`)** : sérialise les calculs locaux lourds CPU/GPU pour protéger la RAM hôte.
3. **`gpuLocalSem`** : garantit l'exclusion mutuelle sur le GPU CUDA local (VRAM WDDM `<= 12,5 GiB`).
4. **`colabSem`** : garantit l'exclusion mutuelle des sessions distantes Colab/SSH (double barrière budgétaire `0 CU / 0 USD` par défaut).

Un contrôle final `ctx.Err()` après l'acquisition des sémaphores élimine la fenêtre de non-déterminisme de `select` Go avant tout marquage `colabTouched` ou exécution de cible.

### Supervision OS et contrat d'arrêt `CTRL_CLOSE_EVENT` (`<= 2,2 s`)

- **Windows 11 (`internal/adapters/proc_windows.go`)** : **Nested Job Objects** (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, seul site `unsafe` du module) + `CREATE_NEW_PROCESS_GROUP` et `CTRL_BREAK_EVENT` pour `fibcolab.exe` (`35 s` de grâce `SessionLease`), environnement filtré par liste blanche (`BuildSanitizedEnv`), zéro shell (`SEC-EXEC-01`).
- **WSL2 (`internal/adapters/embedded/wsl_supervisor.py`)** : `os.setsid()`, watchdog `EOF` sur `stdin`, grâce `--grace-seconds`, escalade `SIGTERM -> SIGKILL` sur tout le groupe de processus, et confinement anti-symlink `realpath`/`commonpath` pour la purge `ext4` (`/var/tmp/fibcockpit/`).
- **Contrat d'arrêt `CTRL_CLOSE_EVENT` (`cmd/cockpit/main.go`)** : sur signal OS (`SIGINT`/`SIGTERM`/`CTRL_CLOSE_EVENT`, fenêtre Windows `< 3 s`), `shutdownServerParallel` ferme `SSEHub` en `< 50 ms`, puis exécute en parallèle `httpSrv.Shutdown` (`2,0 s`) et `sched.Shutdown` (`2,2 s`, avec persistance synchrone des jobs actifs/en file à l'état `CANCELED` dans `history/jobs.jsonl` en `< 500 ms`). Si l'arrêt d'une session distante Colab/SSH dépasse cette fenêtre de `2,2 s`, le bail persistant `leases.json` (`0600`) garantit sa détection dès la reprise via `GET /api/v1/colab/status` et son arrêt déterministe par `fibcolab stop --orphans` (`0 CU`).
