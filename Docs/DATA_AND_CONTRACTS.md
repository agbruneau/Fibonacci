# Architecture de données et contrats d'intégration — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 15** (*Data Engineering for Solution Architecture*, séparation des données faisant autorité et gouvernance du cycle de vie) et **Chapitre 17** (*Data Architecture & Integration Architecture*).

---

## 1. Domaines de données, sources d'autorité et cycle de vie `D-08`

La plateforme classe chaque artefact selon son rôle d'autorité, son propriétaire et sa politique de rétention, en appliquant par défaut la règle **`D-08` (zéro empreinte disque persistante des calculs)** :

```mermaid
erDiagram
    COMPUTE_JOB ||--o{ TITAN_CERTIFICATE : "scelle (<= 4-6 Kio)"
    COMPUTE_JOB ||--o{ BINARY_FRAME_OPTIN : "émet sur opt-in -o (24 + 8L o)"
    COMPUTE_JOB ||--o{ OOC_EPHEMERAL_SLAB : "mobilise puis purge 100 % (D-08)"
    TITAN_CERTIFICATE ||--o| MERKLE_PROOF_RFC6962 : "ancre blocs 16 MiB"
    COLAB_SESSION_LEASE }o--|| COMPUTE_JOB : "encadre VM distante"

    COMPUTE_JOB {
        string job_id PK
        string n_uint64_str
        string sequence "fib | lucas | pair"
        string status
        string error_code "16 codes canoniques"
    }
    TITAN_CERTIFICATE {
        string cert_sha256 PK
        string cert_version "v1 | v1.1 | v1.2"
        string fibc_or_lucc_sha256
        string sci_or_lucas_sci
        bool lucas_identity_ok
        string ed25519_sig
    }
    BINARY_FRAME_OPTIN {
        string magic "FIBC | LUCC"
        uint32 version "1"
        uint64 n
        uint64 bitlen "0..2^61"
    }
    OOC_EPHEMERAL_SLAB {
        string slab_path ".fibtitan_slab_* / fibtitan-ckpt-v1"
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
| **Vecteurs étalons (*Golden Vectors*)** | Dépôt Git (`38` vecteurs : `26` JSON `CPU/` + `12` binaires `GPU/contracts/`) | Lecture seule (`contracts` `*os.Root` RO dans `Cockpit/`) | Immuable, verrouillé par SHA-256 (`GoldenVectorsAligned`) |
| **Attestations `TitanCert v1/v1.1/v1.2`** | Moteur émetteur (`CPU/internal/cert` ou `GPU/internal/oracle`) | `certs/` (`*os.Root`, écriture atomique `0600`) | Persisté sur demande (`-cert-out` / `--cert-out`, `<= 4–6 Kio`) |
| **Trames binaires `.fibc` / `.lucc` / `pair`** | Moteur de calcul (`CPU/internal/fibc` ou `GPU/internal/fibc`) | `exports/` (`*os.Root`, streaming `256 KiB`, écriture atomique) | **Éphémère par défaut (`0 o` écrit sans `-o`, `D-08`)** ; opt-in explicite uniquement |
| **Dalles Out-of-Core & Checkpoints `R3`** | Worker natif (`SlabFile`, `checkpoint.hpp`) | `ext4` natif WSL2 `/var/tmp/...` + `checkpoints/` `*os.Root` | **Purgé à 100 % en sortie/erreur/signal (`D-08`)**, sauf `--keep-checkpoints` |
| **Historique d'exécution (`jobs.jsonl`)** | `Cockpit/internal/store` (jobs `compute` uniquement) | `<data-dir>/history/jobs.jsonl` (`O_APPEND` + `fsync`, rotation `5 000` / `20 MiB`) | Local persistant ; exportable en JSON ou CSV RFC 4180 (`17` colonnes, anti-CWE-1236) |
| **Baux de sessions distantes (`leases.json`)** | `Colab/internal/colabcli` & poignée `leases/` `Cockpit/` | `$HOME/.config/fibcolab/leases.json` (`0600`) | Actif pendant le bail ; purgé dès `StopSession` ou `fibcolab stop --orphans` |
| **Clés de signature distantes Ed25519** | `Colab/internal/orchestrator` | RAM `/dev/shm/fibcolab-<id>/` (`0600`, `O_NOFOLLOW`) | Écrasé de zéros (`shred`) + `unlink` en `defer` avant libération de la VM |

---

## 2. Contrats binaires et numériques partagés (`CPU` $\leftrightarrow$ `GPU` $\leftrightarrow$ `WASM`)

La cohérence octet par octet entre modules sans import Go partagé est verrouillée par la **Règle 7 de [`scripts/verify_docs.go`](../scripts/verify_docs.go)** (`19` constantes `fibc`, `29` constantes `cert`/`oracle`, `2` tables de primalité, `37` tags JSON `TitanCertificate` × 4 modules et `34` fonctions AST normalisées SHA-256) :

### 2.1 Trames binaires `"FIBC"` v1 et `"LUCC"` v1 (`24 + 8L` octets Little-Endian)

| Décalage | Taille | Champ | Invariant `"FIBC"` v1 ($F(N)$) | Invariant `"LUCC"` v1 ($L(N)$, [`ADR-0002`](../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)) |
|---:|---:|---|---|---|
| `0` | `4 o` | `Magic` | ASCII `"FIBC"` (`0x46 0x49 0x42 0x43`) | ASCII `"LUCC"` (`0x4c 0x55 0x43 0x43`) |
| `4` | `4 o` | `Version` | `uint32` LE `= 1` | `uint32` LE `= 1` |
| `8` | `8 o` | `N` | `uint64` LE $\in [0, 2{,}5 \times 10^{18}]$ | `uint64` LE $\in [0, 2{,}5 \times 10^{18}]$ |
| `16` | `8 o` | `Bitlen` | `uint64` LE $\in [0, 2^{61}]$, `Bitlen == 0 ⇔ N == 0` | `uint64` LE $\in [1, 2^{61}]$ (**jamais `0`**, car $L(N) \ge 1$) |
| `24` | `8*L o` | `Limbs` | $L = \lceil \text{Bitlen}/64 \rceil$ mots `uint64` LE normalisés | $L = \lceil \text{Bitlen}/64 \rceil$ mots `uint64` LE normalisés |

- **Mode `pair`** : concaténation séquentielle exacte d'une trame `"FIBC"` v1 suivie d'une trame `"LUCC"` v1 pour le même indice $N$, inspectable en streaming $O(1)$ RAM.
- **Zéro conversion base 10** : l'affichage humain repose exclusivement sur **`FormatScientific61`** (`sci61.go`, `25` fonctions `bf768` identiques par AST SHA-256 entre `CPU/` et `GPU/`), produisant `1..34` chiffres significatifs exacts (arrondi IEEE 754 *half-to-even*) en temps constant $O(1)$ sans `float64`.

### 2.2 Schéma d'attestation `TitanCert v1 / v1.1 / v1.2`

- **Séparation cryptographique des domaines** :
  - Limbes de frontière (`<= 8` mots bas et hauts) : `"FIBTITAN-BOUNDARY-V1"` (Fibonacci) et `"FIBTITAN-LUCAS-BOUNDARY-V1"` (Lucas).
  - Arbre de Merkle RFC 6962 (`1 MiB..64 MiB`, défaut `16 MiB`) : `"FIBTITAN-MERKLE-LEAF-V1"` et `"FIBTITAN-MERKLE-NODE-V1"`.
  - Transcripts de certificat : `"FIBTITAN-CERT-V1"`, `"FIBTITAN-CERT-V1.1"`, `"FIBTITAN-CERT-V1.2"` ; signature Ed25519 : `"FIBTITAN-SIG-V1"`.
- **Séparation stricte des clés JSON (`DisallowUnknownFields`)** : `v1`/`v1.1` (`<= 4096 o`) n'admettent aucune clé `lucas_*` ; `v1.2` mode `lucas` (`<= 4096 o`) n'admet **aucune clé Fibonacci** ; `v1.2` mode `pair` (`<= 6144 o`) réunit les deux ensembles et exige `lucas_identity_ok == true` (identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$).

---

## 3. Contrats d'intégration, `error_code` et préservation 64 bits

| Interface | Émetteur → Récepteur | Protocole & Garde-fous |
|---|---|---|
| **API Web & Temps réel** | SPA `Cockpit/web/` ↔ `Cockpit/internal/api` | `22` routes REST `/api/v1/*` + `fetch()` streaming SSE (`X-Cockpit-Token`, throttling `<= 5 Hz`, tous les `uint64` sérialisés en `string` JSON et lus en `BigInt`) |
| **Orchestration boîte noire** | `Cockpit/` ou `Colab/` → `fibcalc` / `fibtitan` | Processus directs sans shell (`SEC-EXEC-01`), drapeaux `-machine` / `--json`, progression `stderr` `[worker] phase=... step=s/t elapsed=...ms` |
| **Session worker natif** | `GPU/internal/protocol` ↔ `fibtitan-{cpu,cuda}` | IPC `stdin`/`stdout` JSONL v4 `Commit-Then-Challenge` (`MaxLineBytes = 4096 o`, tampon `stderr` `64 KiB`) |
| **Transport cloud éphémère** | `Colab/internal/colabcli` → VM Colab / VM SSH | `google-colab-cli v0.8.1` (ADC 4 scopes) ou OpenSSH durci (`StrictHostKeyChecking=yes`, `PermitLocalCommand=no`, `--`) vers `python3 -I` (`remote_agent.py`) |
| **Taxonomie d'erreurs (`error_code`)** | 5 voies (`CPU`, `GPU`, `Colab`, `Cockpit` Go, `Cockpit` TS) | `8` codes locaux `CPU/` $\subset$ `13` codes moteurs (`OK`, `ERR_USAGE`, `ERR_VERIFY_FAILED`, `ERR_BINARY_MISSING`, `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_DISK`, `ERR_AUTH_COLAB`, `ERR_QUOTA_COLAB`, `ERR_UNMEASURED_RANGE`, `ERR_TOOLCHAIN_MISSING`, `ERR_RUNTIME_IO`, `ERR_TIMEOUT`, `ERR_CANCELED`) $\subset$ `16` codes `Cockpit/` (`+ ERR_FORBIDDEN`, `ERR_NOT_FOUND`, `ERR_QUEUE_FULL`), verrouillés par la Règle 7c de [`scripts/verify_docs.go`](../scripts/verify_docs.go) |
