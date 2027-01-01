# Architecture de données et contrats d'intégration — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 15** (*Data Engineering for Solution Architecture*, séparation des données faisant autorité et gouvernance du cycle de vie) et **Chapitre 17** (*Data Architecture & Integration Architecture*).

---

## 1. Domaines de données, sources d'autorité et cycle de vie `D-08`

La plateforme classe chaque artefact selon son rôle d'autorité, son propriétaire et sa politique de rétention, en appliquant par défaut la règle **`D-08` (zéro empreinte disque persistante des calculs)** et un confinement strict par **`7` poignées `*os.Root`** dans `Cockpit/` (`6` dans `Cockpit/internal/artifacts` : `certs/`, `exports/`, `spill/`, `checkpoints/`, `leases/`, `contracts/` RO + `1` dans `Cockpit/internal/store` : `history/`) :

```mermaid
erDiagram
    COMPUTE_JOB ||--o{ TITAN_CERTIFICATE : "scelle (<= 4-6 KiB)"
    COMPUTE_JOB ||--o{ BINARY_FRAME_OPTIN : "émet sur opt-in -o (24 + 8L o)"
    COMPUTE_JOB ||--o{ OOC_EPHEMERAL_SLAB : "mobilise puis purge 100 % (D-08)"
    TITAN_CERTIFICATE ||--o| MERKLE_PROOF_RFC6962 : "ancre blocs 16 MiB"
    COLAB_SESSION_LEASE }o--|| COMPUTE_JOB : "encadre VM distante"

    COMPUTE_JOB {
        string job_id PK
        string n_uint64_str "décimal string, 0 Number()"
        string sequence "fib | lucas | pair"
        string status "queued | running | completed | failed | canceled"
        string error_code "16 codes canoniques"
    }
    TITAN_CERTIFICATE {
        string cert_sha256 PK
        string cert_version "titancert-v1 | titancert-v1.1 | titancert-v1.2"
        string fibc_or_lucc_sha256
        string sci_or_lucas_sci
        bool lucas_identity_ok "requis v1.2 lucas et pair"
        string ed25519_sig
    }
    BINARY_FRAME_OPTIN {
        string magic "FIBC | LUCC"
        uint32 version "1"
        uint64 n "0..2.5e18"
        uint64 bitlen "0..2^61 FIBC, 1..2^61 LUCC"
    }
    OOC_EPHEMERAL_SLAB {
        string slab_path ".fibtitan_slab_* et checkpoint.json"
        uint64 peak_disk_bytes
        bool disk_released "true (PUNCH_HOLE + unlink)"
    }
    COLAB_SESSION_LEASE {
        string lease_id PK
        string endpoint
        string max_budget "CU ou USD"
    }
```

| Domaine de données | Source d'autorité (*System of Record*) | Confinement & Emplacement | Rétention et gouvernance |
|---|---|---|---|
| **Vecteurs étalons (*Golden Vectors*)** | Dépôt Git (`38` vecteurs : `26` JSON `CPU/` + `12` binaires `GPU/contracts/`) | Lecture seule (`contracts/` `*os.Root` RO dans `Cockpit/`) | Immuable, verrouillé par SHA-256 (`GoldenVectorsAligned`) |
| **Attestations `TitanCert v1/v1.1/v1.2`** | Moteur émetteur (`CPU/internal/cert` ou `GPU/internal/oracle`) | `certs/` (`*os.Root`, écriture atomique `0600`) | Persisté sur demande (`-cert-out` / `--cert-out`, `<= 4096 o` ou `<= 6144 o` en `pair`, lecteur borné `64 KiB`) |
| **Trames binaires `.fibc` / `.lucc` / `pair`** | Moteur de calcul (`CPU/internal/fibc` ou `GPU/internal/fibc`) | `exports/` (`*os.Root`, écriture atomique `0600`, tampon `256 KiB`, lecture $O(1)$ par blocs de `128 KiB`) | **Éphémère par défaut (`0 o` écrit sans `-o`, `D-08`)** ; opt-in explicite uniquement |
| **Dalles Out-of-Core & Checkpoints `R3`** | Worker natif (`SlabFile`, `checkpoint.hpp`, `fibtitan-ckpt-v1` / `FIBTITAN-CKPT-V1`, signature `FIBTITAN-CKPT-SIG-V1`) | `ext4` natif WSL2 (`/var/tmp/fibcockpit/{spill,checkpoints}/<job_id>` ou `/var/tmp/fibtitan_spill`) + `spill/` et `checkpoints/` `*os.Root` | **Purgé à `100 %` en sortie/erreur/signal (`D-08`)**, sauf `--keep-checkpoints` (ou reprise `--resume`) |
| **Historique d'exécution (`jobs.jsonl`)** | `Cockpit/internal/store` (jobs `compute` uniquement, `0` job `build`) | `<data-dir>/history/jobs.jsonl` (**7e** `*os.Root`, `0600`, `O_APPEND` + `fsync`, rotation `5 000` entrées / `20 MiB`) | Local persistant ; exportable en JSON ou CSV RFC 4180 (`17` colonnes, neutralisation CWE-1236 [[8]](REFERENCES.md#ref-8)) |
| **Baux de sessions distantes (`leases.json`)** | `Colab/internal/colabcli` & poignée `leases/` (`*os.Root`) `Cockpit/` | `$HOME/.config/fibcolab/leases.json` (`0600`, verrou inter-processus `Flock`/lockfile + écriture atomique + `fsync`, suivi `RunID`/`RemoteTmpDir`/`RemoteShmDir`) | Actif pendant le bail ; purgé dès `StopSession` ou `fibcolab stop --orphans` |
| **Clés de signature distantes Ed25519** | `Colab/internal/orchestrator` & `remote_agent.py` | RAM `/dev/shm/fibcolab-<id>/` (`0700` dir via `dir_fd` + `O_NOFOLLOW`, `0600` fichier, `fsync`, `os.environ.pop` côté agent) | Écrasé de zéros par blocs `64 KiB` (`shred_file` + `fsync`) + `unlink` + `rmtree` en `defer` avant libération de la VM |

---

## 2. Contrats binaires et numériques partagés (`CPU` $\leftrightarrow$ `GPU` $\leftrightarrow$ `WASM`)

La cohérence octet par octet entre modules sans import Go partagé est verrouillée par la **Règle 7 de [`scripts/verify_docs.go`](../scripts/verify_docs.go)** : `19` constantes `fibc`, `29` constantes `cert`/`oracle`, `2` tables de primalité (`ForbiddenPrimes` `42` + `sinclair7Bases` `7`), `37` tags JSON `TitanCertificate` × 4 modules, `16` `error_code` × 5 voies, le seuil mémoire `NTTBudgetKneeBytes = 1536 MiB` × 3 modules (`CPU`, `Colab`, `Cockpit`), et `34` fonctions AST normalisées SHA-256 (`9` fonctions cœur + `25` fonctions `bf768` de `sci61.go`) :

### 2.1 Trames binaires `"FIBC"` v1 et `"LUCC"` v1 (`24 + 8L` octets Little-Endian)

| Décalage | Taille | Champ | Invariant `"FIBC"` v1 ($F(N)$) | Invariant `"LUCC"` v1 ($L(N)$, [`ADR-0002`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)) |
|---:|---:|---|---|---|
| `0` | `4 o` | `Magic` | ASCII `"FIBC"` (`0x46 0x49 0x42 0x43`) | ASCII `"LUCC"` (`0x4c 0x55 0x43 0x43`) |
| `4` | `4 o` | `Version` | `uint32` LE `= 1` | `uint32` LE `= 1` |
| `8` | `8 o` | `N` | `uint64` LE $\in [0, 2{,}5 \times 10^{18}]$ (`R0` 1 limbe : $N \le 93$) | `uint64` LE $\in [0, 2{,}5 \times 10^{18}]$ (`R0` 1 limbe : $N \le 92$) |
| `16` | `8 o` | `Bitlen` | `uint64` LE $\in [0, 2^{61}]$, `Bitlen == 0 ⇔ N == 0` | `uint64` LE $\in [1, 2^{61}]$ (**jamais `0`**, car $L(0)=2$, `Bitlen=2`, $L(N) \ge 1$) |
| `24` | `8*L o` | `Limbs` | $L = \lceil \text{Bitlen}/64 \rceil$ mots `uint64` LE normalisés | $L = \lceil \text{Bitlen}/64 \rceil$ mots `uint64` LE normalisés |

- **En-tête & mode `pair`** : `HeaderSize = 24 o` est verrouillé en 4 voies (`CPU`, `GPU`, `Cockpit` Go & TS `24n`) ; le mode `pair` concatène exactement une trame `"FIBC"` v1 suivie d'une trame `"LUCC"` v1 pour le même indice $N$, inspectable en streaming $O(1)$ RAM (blocs de `16 384` limbes = `128 KiB`).
- **Zéro conversion base 10** : l'affichage humain repose exclusivement sur **`FormatScientific61`** (`sci61.go`, `25` fonctions `bf768` identiques par AST SHA-256 entre `CPU/` et `GPU/`), produisant `1..34` chiffres significatifs exacts (défaut `7`, arrondi IEEE 754 *half-to-even*) en temps constant $O(1)$ sans `float64`.

### 2.2 Schéma d'attestation `TitanCert v1 / v1.1 / v1.2`, oracles et Ed25519

- **Séparation cryptographique des domaines** (SHA-256 FIPS 180-4 [[7]](REFERENCES.md#ref-7), Merkle RFC 6962 [[5]](REFERENCES.md#ref-5), Ed25519 RFC 8032 [[6]](REFERENCES.md#ref-6)) :
  - Limbes de frontière (`<= 8` mots bas et hauts) : `"FIBTITAN-BOUNDARY-V1"` (Fibonacci) et `"FIBTITAN-LUCAS-BOUNDARY-V1"` (Lucas).
  - Arbre de Merkle RFC 6962 (`1 MiB..64 MiB`, défaut `16 MiB`) : `"FIBTITAN-MERKLE-LEAF-V1"` et `"FIBTITAN-MERKLE-NODE-V1"`.
  - Transcripts de certificat : `"FIBTITAN-CERT-V1"`, `"FIBTITAN-CERT-V1.1"`, `"FIBTITAN-CERT-V1.2"`.
  - Signature Ed25519 (`titancert-v1.1` et `titancert-v1.2`) : message canonique de `79 o` = `"FIBTITAN-SIG-V1" || pubkey(32 o) || cert_sha256(32 o)` (clés privées POSIX vérifiées `mode & 0077 == 0`, lecture bornée `512 o`) ; les manifestes de reprise `fibtitan-ckpt-v1` utilisent les domaines distincts `"FIBTITAN-CKPT-V1"` et `"FIBTITAN-CKPT-SIG-V1"`.
- **Oracles mathématiques partagés (`CPU/internal/cert` $\leftrightarrow$ `GPU/internal/oracle`)** : `ExactBitlen` / `ExactBitlenLucas` (virgule fixe Q128 sans flottant), `VerifyTopLimbsBinet` / `VerifyLucasTopLimbsBinet` (encadrement de Binet `big.Float` `832` bits), témoins de pas $M_1 = 2^{63} - 25$ et $M_2 = 2^{62} - 57$, identité de Cassini, identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$, et `16..32` (défaut `16`) nombres premiers aléatoires CSPRNG 63 bits dans $[2^{62}, 2^{63})$ hors `ForbiddenPrimes` (primalité déterministe `sinclair7Bases`).
- **Séparation stricte des clés JSON (`37` champs, `DisallowUnknownFields`, clés minuscules canoniques, zéro donnée résiduelle)** :
  - `titancert-v1` (`<= 4096 o`) : Fibonacci uniquement ; interdit les champs `v1.1` (télémétrie, Merkle, Ed25519) ainsi que les `11` clés `v1.2` (`sequence`, `lucc_sha256` et toutes les clés `lucas_*`).
  - `titancert-v1.1` (`<= 4096 o`) : Fibonacci + `4` champs de télémétrie obligatoires (`peak_disk_bytes`, `ram_peak_bytes`, `elapsed_ms`, `local_cu_cost`), Merkle et Ed25519 optionnels ; interdit les `11` clés `v1.2`.
  - `titancert-v1.2` mode `lucas` (`<= 4096 o`) : Lucas + télémétrie obligatoire ; interdit les `9` clés Fibonacci (`bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `residues`, `merkle_root_sha256`) et exige **`lucas_identity_ok == true`**.
  - `titancert-v1.2` mode `pair` (`<= 6144 o`) : réunit Fibonacci et Lucas + télémétrie obligatoire et exige **`lucas_identity_ok == true`**. Lecture disque bornée à `MaxFileBytes = 64 KiB`.
- **Statuts de preuve canoniques (`SEC-CERT-01` / `SEC-COL-06`)** : `6` niveaux distincts distinguant une preuve binaire bout-en-bout d'une simple cohérence de certificat — `LOCAL_FIBC_VERIFIED_END_TO_END`, `VERIFIED_END_TO_END`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `CERT_CONSISTENT_NOT_E2E_PROOF`, `REMOTE_CERT_CONSISTENT`, `NONE`.

---

## 3. Contrats d'intégration, codes de sortie et taxonomie `error_code`

| Interface | Émetteur → Récepteur | Protocole & Garde-fous |
|---|---|---|
| **API Web & Temps réel** | SPA `Cockpit/web/` ↔ `Cockpit/internal/api` | `22` points de terminaison `/api/v1/*` (`21` routes REST + `1` flux `fetch()` streaming SSE `GET /api/v1/events`), **HTTP loopback uniquement** (défaut `127.0.0.1:8787` ; `127.0.0.1`, `localhost` ou `[::1]`, `0` TLS), `X-Cockpit-Token` 256 bits en temps constant, `CrossOriginProtection` + `Sec-Fetch-Site` + `Origin` (`http` strict) + CSP `'self'` [[8]](REFERENCES.md#ref-8), `MaxRequestBodyBytes = 1 MiB`, `DisallowUnknownFields`, tickets `30 s` à usage unique (max `1 024`), SSE heartbeat `15 s` / throttling `>= 200 ms` (`<= 5 Hz`) / rejeu `Last-Event-ID` (`256` événements), et `uint64` sérialisés en `string` JSON lus en `BigInt` ([`bigint.ts`](../Cockpit/web/src/lib/bigint.ts), `0` `Number()`) |
| **Orchestration boîte noire** | `Cockpit/` ou `Colab/` → `fibcalc` / `fibtitan` / `fibcolab` | Processus directs sans shell (`SEC-EXEC-01`), drapeaux `-machine` / `-progress-stderr` (`fibcalc`, `N >= 1M`) et `--json` (`fibtitan`, `fibcolab` schéma `fibcolab-v1` + `version --json`), progression `stderr` `[worker] phase=... step=s/t elapsed=...ms`, erreurs structurées `[error] code=<CODE>` |
| **Session worker natif** | `GPU/internal/protocol` ↔ `fibtitan-{cpu,cuda}` | IPC `stdin`/`stdout` JSONL v4 (`ProtocolVersion = 4`, séquence `INIT -> PROGRESS* -> (COMMIT_ITEM -> CHALLENGE_ITEM -> PROOF_ITEM)* -> DONE | ERROR`, `MaxLineBytes = 4096 o`, tampon `stderr` `64 KiB`) |
| **Transport cloud éphémère** | `Colab/internal/colabcli` → VM Colab / VM SSH | `google-colab-cli >= 0.8.1` (ADC `4` scopes : `openid`, `cloud-platform`, `userinfo.email`, `colaboratory`) ou OpenSSH durci (`-F none`, `-T`, `BatchMode=yes`, `StrictHostKeyChecking=yes`, `IdentitiesOnly=yes`, `ClearAllForwardings=yes`, `ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`, `PermitLocalCommand=no`, `--`) vers `/usr/bin/python3 -I` (`remote_agent.py`, sentinelles `FIBCOLAB_AGENT_BEGIN_7F3A` / `END_7F3A` + `AgentSpec.Nonce`, `killpg` sur timeout/signal) |

### 3.1 Taxonomie des `error_code` (5 voies) et codes de sortie

- **Taxonomie concentrique verrouillée (Règle 7c de [`scripts/verify_docs.go`](../scripts/verify_docs.go))** :
  - **`CPU/` (`8` codes)** : `OK`, `ERR_USAGE`, `ERR_VERIFY_FAILED`, `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_DISK`, `ERR_RUNTIME_IO`, `ERR_TIMEOUT`, `ERR_CANCELED`.
  - **`GPU/` et `Colab/` (`13` codes)** : `8` codes `CPU/` + `ERR_BINARY_MISSING`, `ERR_AUTH_COLAB`, `ERR_QUOTA_COLAB`, `ERR_UNMEASURED_RANGE`, `ERR_TOOLCHAIN_MISSING`.
  - **`Cockpit/` Go et TypeScript (`16` codes)** : `13` codes moteurs + `ERR_FORBIDDEN`, `ERR_NOT_FOUND`, `ERR_QUEUE_FULL`.
- **Normalisation déterministe** : [`Cockpit/internal/adapters/exitnorm.go`](../Cockpit/internal/adapters/exitnorm.go) extrait d'abord `error_code` (`ExtractStructuredErrorCode` : priorité `1.` JSON `stdout` `"error_code"`, `2.` dernière ligne `stderr` `[error] code=<CODE>`), puis applique `NormalizeExitCode` selon une hiérarchie stricte à `5` niveaux (succès pur → verdicts moteurs sans ambiguïté `exit 3` / `exit 2` GPU-Colab / `137`+OOM → `ctxErr` → signaux POSIX `130`/`143`/`137` → table spécifique moteur). [`Colab/internal/orchestrator/exitnorm.go`](../Colab/internal/orchestrator/exitnorm.go) normalise de même les sorties distantes `fibcalc` et `fibtitan` vers `ARC-07`.

| Module | Convention | Codes de sortie process | Correspondance canonique |
|---|---|---|---|
| **`CPU/` (`fibcalc`)** | POSIX | `0` succès · `1` générique/I/O · `2` timeout · `3` échec vérification · `4` usage/pré-contrôle RAM ou disque · `130` `SIGINT` | Mappés vers les `8` codes `CPU/` (`ExitCodeFor`) |
| **`GPU/` (`fibtitan`)** | `ARC-07` | `0` succès · `2` usage/bornes · `3` échec cryptographique/protocole · `4` runtime/ressource/worker/I/O · `5` timeout/signal | Mappés vers les `13` codes `GPU/` |
| **`Colab/` (`fibcolab`)** | `ARC-07` | `0` succès · `2` usage/consentement/budget · `3` échec vérification · `4` auth/quota/transport/I/O · `5` timeout/signal | Mappés vers les `13` codes `Colab/` (`ExitCodeOf`, `ClassifyErrorCode`) |
| **`Cockpit/` (`cockpit`)** | Serveur CLI | `0` arrêt propre/`--version`/`--help` · `1` échec résolution `data-dir`/démarrage serveur · `2` drapeaux/adresse non loopback | Enveloppe HTTP/JSON exposant les `16` `error_code` (`APIErrorDTO`) |

---

> **Référence DAS 2027** : [`das/INDEX.md`](das/INDEX.md) · chapitre 13 (architecture détaillée et vulgarisation `CPU/` & `GPU/`) : [`das/13-moteurs-calcul-fibonacci.md`](das/13-moteurs-calcul-fibonacci.md).
