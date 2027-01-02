# 5. Architecture des Données, Persistance et Index Cognitifs

> **Chapitre 5 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md) (§0.5), [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`INV-01..12`, `QAS-01..12`), [`02-contexte-c4.md`](02-contexte-c4.md) (`BC-01..05`, `FLX-01..09`, `TB-1..3`), [`04-interoperabilite.md`](04-interoperabilite.md), [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md#133-moteur-gpu--fibtitan--du-registre-64-bits-à-lout-of-core-nvme), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md) et [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md).
> **En un coup d'œil** : L'architecture des données de la plateforme `Fib` fonctionne sans SGBD relationnel ni cluster distribué : elle repose sur des fichiers binaires et JSON canoniques auto-vérifiants, sur la **règle `D-08` (zéro résidu disque par défaut, `INV-07`)**, sur un confinement système de fichiers par **`6+1` poignées `*os.Root`** dans `Cockpit/` (`INV-09`), sur un journal d'audit append-only `history/jobs.jsonl` et sur un confinement en RAM `/dev/shm` des clés privées distantes (`INV-10`). Conformément à [`00-gouvernance.md`](00-gouvernance.md) §0.5 (`has_vector_or_agent_memory: false`), la section `5.4` (magasins vectoriels et mémoires d'agents) est **non applicable**.

---

## 5.1. Modèles conceptuel et logique des données opérationnelles et journalisation d'audit immuable

**Synthèse exécutive.** Les données opérationnelles s'articulent autour de sept entités canoniques couvrant les références immuables (vecteurs dorés), les exécutions (`ComputeJob`), leurs preuves cryptographiques (`TitanCertificate` et `MerkleProofRFC6962`), les artefacts binaires opt-in (`BinaryFrameOptIn`), le stockage éphémère Out-of-Core (`OOCEphemeralSlab` et `CheckpointManifestV1`) et le suivi des sessions cloud (`ColabSessionLease`). La journalisation d'audit locale des calculs est assurée en mode *append-only* (`O_APPEND` + `fsync`) dans `history/jobs.jsonl`, sans jamais y mélanger les tâches techniques de compilation (`job_kind == "build"` exclu, prouvé par `NoBuildPersisted` dans [`formal/tla/CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla)).

### 5.1.1. Diagramme entité-relation logique (`Mermaid`)

```mermaid
erDiagram
    GOLDEN_VECTOR ||--o{ COMPUTE_JOB : "etalonne et valide"
    COMPUTE_JOB ||--o{ TARGET_RESULT : "execute 1..8 cibles"
    COMPUTE_JOB ||--o{ TITAN_CERTIFICATE : "scelle 4 a 6 KiB"
    COMPUTE_JOB ||--o{ BINARY_FRAME_OPTIN : "emet sur opt-in -o"
    COMPUTE_JOB ||--o{ OOC_EPHEMERAL_SLAB : "mobilise puis purge D-08"
    COMPUTE_JOB ||--o| CHECKPOINT_MANIFEST_V1 : "reprend via --resume"
    TITAN_CERTIFICATE ||--o| MERKLE_PROOF_RFC6962 : "ancre blocs 1..64 MiB"
    COLAB_SESSION_LEASE }o--|| COMPUTE_JOB : "encadre VM distante"
    COMPUTE_JOB ||--|| HISTORY_JOURNAL_ENTRY : "journalise 1 fois max"

    GOLDEN_VECTOR {
        string vector_id PK "26 JSON CPU + 12 binaires GPU"
        string magic "FIBC | LUCC | JSON"
        uint64 n "indice etalon"
        string sha256 "verrouille GoldenVectorsAligned"
    }
    COMPUTE_JOB {
        string job_id PK
        string job_kind "compute uniquement en historique"
        string n_uint64_str "decimal string 0..2.5e18"
        string sequence "fib | lucas | pair"
        string status "queued | running | completed | failed | canceled"
        string error_code "16 codes canoniques"
    }
    TARGET_RESULT {
        string target_id PK "cpu:fibcalc | gpu:* | colab:*"
        string engine "cpu | gpu | colab"
        string sci "FormatScientific61 O(1)"
        string lucas_sci "FormatScientific61 Lucas"
        string proof_status "6 statuts SEC-CERT-01"
        uint64 elapsed_ms
    }
    TITAN_CERTIFICATE {
        string cert_sha256 PK "transcript SHA-256"
        string cert_version "titancert-v1 | v1.1 | v1.2"
        string fibc_or_lucc_sha256
        string boundary_sha256 "low/top <= 8 limbes"
        bool lucas_identity_ok "requis true en v1.2"
        string ed25519_sig "opt-in FIBTITAN-SIG-V1"
    }
    MERKLE_PROOF_RFC6962 {
        string root_sha256 PK "FIBTITAN-MERKLE-LEAF/NODE-V1"
        uint64 merkle_chunk_bytes "1..64 MiB defaut 16 MiB"
        uint64 total_chunks
    }
    BINARY_FRAME_OPTIN {
        string magic "FIBC | LUCC"
        uint32 version "1"
        uint64 n "0..2.5e18"
        uint64 bitlen "0..2^61 FIBC, 1..2^61 LUCC"
    }
    OOC_EPHEMERAL_SLAB {
        string slab_dir PK "ext4 /var/tmp/fibcockpit/spill"
        uint64 peak_disk_bytes
        bool punch_hole_enabled "4..16 MiB"
        bool disk_released "true en sortie D-08"
    }
    CHECKPOINT_MANIFEST_V1 {
        string checkpoint_id PK "fibtitan-ckpt-v1"
        uint64 target_n
        uint64 step_m
        uint64 bit_index
        string state_repr "pair_F_Fp1"
        string manifest_sha256 "FIBTITAN-CKPT-V1"
        string ed25519_sig "opt-in FIBTITAN-CKPT-SIG-V1"
    }
    COLAB_SESSION_LEASE {
        string session_name PK "fc-* ou fibcolab-*"
        string endpoint "Colab ou ssh://user@host:port"
        string provider "colab | ssh"
        string gpu_tier
        string created_at "UTC RFC3339"
    }
    HISTORY_JOURNAL_ENTRY {
        string job_id PK
        string format "JSONL append-only 0600 + fsync"
        uint64 rotation_threshold "5000 entrees ou 20 MiB"
    }
```

### 5.1.2. Catalogue logique des structures de données et sources d'autorité

| Entité / Magasin | Source d'autorité (*System of Record*) | Schéma & contraintes vérifiées (`[VÉRIFIÉ]`) | Ancrage code |
|---|---|---|---|
| **Vecteurs dorés (*Golden Vectors*)** | Dépôt Git (`38` vecteurs) | `26` vecteurs JSON dans [`CPU/internal/fib/testdata/fibonacci_golden.json`](../../CPU/internal/fib/testdata/fibonacci_golden.json) + `12` trames binaires immuables dans `GPU/contracts/` (`6` `.fibc` $N \in \{0,1,2,10,93,94\}$ + `6` `.lucc` $N \in \{0,1,2,10,92,93\}$), vérifiées par SHA-256 (`GoldenVectorsAligned`). | [`scripts/verify_invariants.go`](../../scripts/verify_invariants.go) |
| **Trames binaires `"FIBC"` v1 & `"LUCC"` v1** | Moteur émetteur (`CPU/internal/fibc` ou `GPU/internal/fibc`) | Taille exacte `24 + 8L` octets little-endian (`HeaderSize = 24 o`, `MaxBitlen = 2^61`, `L = ceil(bitlen/64)`). Invariants : `"FIBC"` `Bitlen == 0 ⇔ N == 0` ; `"LUCC"` `Bitlen >= 1` ($L(0)=2$). En mode `pair`, concaténation exacte `"FIBC"` puis `"LUCC"`. Représentation humaine uniquement via `FormatScientific61` (`sci61.go`, `1..34` chiffres, `0` base 10, `INV-02`). | [`CPU/internal/fibc/format.go`](../../CPU/internal/fibc/format.go), [`GPU/internal/fibc/fibc.go`](../../GPU/internal/fibc/fibc.go), [`GPU/internal/fibc/lucc.go`](../../GPU/internal/fibc/lucc.go) |
| **Attestation `TitanCert v1 / v1.1 / v1.2`** | Moteur émetteur (`CPU/internal/cert` ou `GPU/internal/oracle`) | `37` champs JSON stricts (`DisallowUnknownFields`, clés minuscules). Plafonds : `4 096 o` (`v1`, `v1.1`, `v1.2 lucas`) et `6 144 o` (`v1.2 pair`), lecture bornée `MaxFileBytes = 64 KiB`. Séparation des domaines : `FIBTITAN-CERT-V1`, `V1.1`, `V1.2`, `FIBTITAN-BOUNDARY-V1`, `FIBTITAN-LUCAS-BOUNDARY-V1`, `FIBTITAN-MERKLE-{LEAF,NODE}-V1`, `FIBTITAN-SIG-V1` (`79 o` pour Ed25519). | [`CPU/internal/cert/schema.go`](../../CPU/internal/cert/schema.go), [`GPU/internal/oracle/oracle.go`](../../GPU/internal/oracle/oracle.go), [`GPU/internal/oracle/ed25519.go`](../../GPU/internal/oracle/ed25519.go) |
| **Manifeste checkpoint `fibtitan-ckpt-v1`** | Worker natif `GPU/` (`checkpoint.hpp`) & validation Go (`checkpoint.go`) | Répertoire verrouillé par `.fibtitan.lock` (`flock`), contenant `checkpoint.json` (`<= 8 192 o`, `DisallowUnknownFields`, `state_repr = "pair_F_Fp1"`, `FIBTITAN-CKPT-V1`, Ed25519 optionnel `FIBTITAN-CKPT-SIG-V1`), `state_a.fibc` ($F(m)$) et `state_b.fibc` ($F(m+1)$) avec résidus `(M1, M2)` et Cassini. | [`GPU/engines/common/checkpoint.hpp`](../../GPU/engines/common/checkpoint.hpp), [`GPU/internal/cli/checkpoint.go`](../../GPU/internal/cli/checkpoint.go) |
| **Journal d'audit `history/jobs.jsonl`** | `Cockpit/internal/store` (`HistoryStore`) | Journal local *append-only* (`os.O_CREATE\|os.O_WRONLY\|os.O_APPEND`, `0600` + `f.Sync()`), `maxLineBytes = 4 MiB`, rotation vers `jobs.jsonl.1` au franchissement de `DefaultMaxEntries = 5 000` ou `DefaultMaxBytes = 20 MiB` (conservation de la moitié récente réécrite atomiquement). Exclut `job_kind == "build"`. Tolère une queue tronquée au redémarrage sans bloquer le boot. | [`Cockpit/internal/store/store.go`](../../Cockpit/internal/store/store.go) |
| **Registre des baux `leases.json`** | `Colab/internal/colabcli` (`LeaseStore`) & `Cockpit/` (`leasesRoot`) | Tableau JSON de `LeaseRecord` (`session_name`, `endpoint`, `gpu_tier`, `provider`, `ssh_host`, `remote_work_dir`, `run_id`, `remote_tmp_dir`, `remote_shm_dir`, `created_at`, `expires_at`) protégé par verrou inter-processus (`Flock` Unix / lockfile `O_CREATE\|O_EXCL` Windows) et écrit atomiquement (`0600` + `Sync` + `Rename`) dans `~/.config/fibcolab/leases.json` et suivi par `Cockpit/` sous `<data-dir>/leases/`. | [`Colab/internal/colabcli/leases.go`](../../Colab/internal/colabcli/leases.go), [`Cockpit/internal/artifacts/artifacts.go`](../../Cockpit/internal/artifacts/artifacts.go) |
| **Clés privées Ed25519 éphémères** | `Colab/internal/orchestrator` & `remote_agent.py` | Stockage exclusivement en mémoire vive `/dev/shm/fibcolab-<id>/` (`0700` dir ouvert par `dir_fd` + `O_NOFOLLOW`, `0600` fichier, `fsync`, `os.environ.pop` côté agent, `clear(kp.Seed)` côté Go). Lecture locale bornée `maxKeyFileBytes = 512 o` avec contrôle POSIX `mode & 0077 == 0` (`ErrInsecureKeyPermissions`). | [`Colab/internal/colabcli/embedded/remote_agent.py`](../../Colab/internal/colabcli/embedded/remote_agent.py), [`CPU/internal/cert/ed25519.go`](../../CPU/internal/cert/ed25519.go) |

---

## 5.2. Cycle de vie, classification, rétention, résidence géographique et mécanismes de purge

**Synthèse exécutive.** La plateforme applique la **classification duale `PUBLIC` (code et résultats mathématiques Apache-2.0) + `CONFIDENTIEL` (secrets locaux d'authentification et de signature)** définie dans [`00-gouvernance.md`](00-gouvernance.md) §0.5.1. La résidence est **100 % locale par défaut** (NTFS confiné par **`6+1` poignées `*os.Root`** + WSL2 `ext4` natif `/var/tmp/fibcockpit/`), sans jamais exposer le système de fichiers hôte hors racine ni écrire sur `/mnt/c`, `/mnt/g`, `FAT32` ou `fuse.drivefs`.

### 5.2.1. Confinement système de fichiers : inventaire des `6+1` poignées `*os.Root` (`Cockpit/`)

Vérifié dans [`Cockpit/internal/artifacts/artifacts.go`](../../Cockpit/internal/artifacts/artifacts.go) et [`Cockpit/internal/store/store.go`](../../Cockpit/internal/store/store.go) :

| # | Poignée `*os.Root` | Package propriétaire | Chemin résolu | Mode & permissions | Garde anti-évasion vérifiée |
|---:|---|---|---|---|---|
| 1 | `certsRoot` | `Cockpit/internal/artifacts` | `<data-dir>/certs/` | Lecture/écriture (`0700` dir, `0600` fichiers) | `ValidateArtifactID` (`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`, `0` `..`) + `Lstat` rejetant tout symlink |
| 2 | `exportsRoot` | `Cockpit/internal/artifacts` | `<data-dir>/exports/` | Lecture/écriture (`0700` dir, `0600` fichiers) | Idem + téléchargement uniquement par ticket `30 s` usage unique |
| 3 | `spillRoot` | `Cockpit/internal/artifacts` | `<data-dir>/spill/` | Lecture/écriture (`0700` dir) | Création/purge par `job_id` strictement via `spillRoot.RemoveAll` (`D-08`) |
| 4 | `checkpointsRoot` | `Cockpit/internal/artifacts` | `<data-dir>/checkpoints/` | Lecture/écriture (`0700` dir) | `Lstat` anti-symlink + lecture bornée `checkpoint.json` `<= 8 192 o` + `RemoveAll` |
| 5 | `leasesRoot` | `Cockpit/internal/artifacts` | `<data-dir>/leases/` | Lecture/écriture (`0700` dir) | `Lstat` anti-symlink + filtrage des `.leases-*.tmp` |
| 6 | `contractsRoot` | `Cockpit/internal/artifacts` | `<repo-root>/GPU/contracts/` | **Lecture seule (RO)** | Exposition filtrée aux `.fibc`/`.lucc`/`.cert.json` (aucune écriture exposée) |
| **+1** | `HistoryStore.root` | `Cockpit/internal/store` | `<data-dir>/history/` | Lecture/écriture (`0700` dir, `0600` `jobs.jsonl`) | Confinement exclusif de `jobs.jsonl`, `jobs.jsonl.1` et `.jobs.jsonl.tmp` |

Sous WSL2 (hors NTFS pour éviter la pénalité `9P`/`drvfs`), les répertoires natifs `ext4` confinés sont **`WSLSpillBaseDir = "/var/tmp/fibcockpit/spill"`** et **`WSLCheckpointBaseDir = "/var/tmp/fibcockpit/checkpoints"`**, verrouillés par `is_allowed_cleanup_path` (`realpath` + `commonpath` + contrôle symlink sur chaque segment) dans [`Cockpit/internal/adapters/embedded/wsl_supervisor.py`](../../Cockpit/internal/adapters/embedded/wsl_supervisor.py).

### 5.2.2. Matrice cycle de vie, classification, rétention, résidence et purge

| Domaine de données | Classification ([`00-gouvernance.md`](00-gouvernance.md) §0.5) | Résidence géographique effective | Rétention vérifiée (`[VÉRIFIÉ]`) | Mécanisme de purge / assainissement & export |
|---|---|---|---|---|
| **Vecteurs dorés (`38`)** | `PUBLIC` | Dépôt Git local (`CPU/`, `GPU/contracts/`) | Permanente (versionnée Git) | Immuable (`GoldenVectorsAligned`) |
| **Trames `.fibc` / `.lucc` / `pair`** | `PUBLIC` | **Éphémère (`0 o` écrit par défaut)** ; opt-in `-o` dans `exportsRoot` ou chemin opérateur | **Zéro persistance par défaut (`D-08`)** ; si opt-in, conservée jusqu'à suppression opérateur | Suppression manuelle opérateur ; en cas d'erreur worker, `.tmp` supprimé en `defer` |
| **Certificats `TitanCert` (`<= 4–6 KiB`)** | `PUBLIC` | `certsRoot` (`<data-dir>/certs/`) ou `-cert-out` / `--cert-out` | Persisté sur demande explicite ; aucun effacement automatique | Suppression manuelle opérateur ; export téléchargeable par ticket `30 s` usage unique |
| **Dalles OOC (`SlabFile`)** | `PUBLIC` (calcul intermédiaire) | Local : `ext4` WSL2 `/var/tmp/fibcockpit/spill/<job_id>` ou `/var/tmp/fibtitan_spill` ; Distant : `/tmp/fibcolab-<id>` ou `<remote_work_dir>/fibcolab-<id>` | **Durée du calcul uniquement (`0 o` résiduel en sortie, `D-08`)** | `FALLOC_FL_PUNCH_HOLE` en vol (`4–16 MiB`) + `unlink` + `PurgeSpillDir` / `safe_cleanup` / `remote_agent.py op="purge"` (`reclaim_ratio >= 0,90` sur VHDX) |
| **Checkpoints OOC `fibtitan-ckpt-v1`** | `PUBLIC` | Local : `checkpointsRoot` ou `/var/tmp/fibcockpit/checkpoints/<id>` ; Distant : `<work_dir>/<run_id>/ckpt` si `--keep-checkpoints` | Purgé en fin de calcul réussi sauf `--keep-checkpoints` ou interruption à reprendre (`--resume`) | `DELETE /api/v1/checkpoints/{id}` (`DeleteCheckpoint` / `wsl_supervisor.py --cleanup-only`) + `punch_and_unlink` |
| **Journal `history/jobs.jsonl`** | `PUBLIC` (contient chemins/paramètres locaux, `0` PII métier) | Poste local uniquement (`<data-dir>/history/jobs.jsonl`) | Rotation active `5 000` entrées ou `20 MiB` → `1` archive `jobs.jsonl.1` (conservation moitié récente) | Export JSON ou **CSV RFC 4180 (`17` colonnes)** avec neutralisation CWE-1236 (`sanitizeCSVCell` préfixant d'une apostrophe `'` les cellules débutant par `=`, `+`, `-`, `@`, `\t`, `\r`, ou par `=`, `+`, `-`, `@` après espaces/sauts de ligne) ; purge manuelle du fichier si requise |
| **Baux `leases.json`** | `CONFIDENTIEL` (métadonnées hôte/session) | Poste local (`~/.config/fibcolab/leases.json` & `<data-dir>/leases/`) | Durée de vie de la session distante | Retrait automatique à `StopSession` / `fibcolab stop --orphans` / `Stop all` |
| **Secrets locaux (ADC 4 scopes, clés SSH, `X-Cockpit-Token`, graine Ed25519)** | **`CONFIDENTIEL`** | Local : RAM (`X-Cockpit-Token`), trousseau/profil OS (`0600`, non versionné) ; Distant : **RAM `/dev/shm/fibcolab-<id>/` (`dir_fd` + `O_NOFOLLOW`, `0600`)** | `X-Cockpit-Token` : durée de vie du processus `cockpit` ; graine Ed25519 distante : durée d'un run ; ADC/SSH : cycle utilisateur | Graine distante : **`shred_file` (écrasement zéros par blocs `64 KiB` + `fsync`) + `unlink` + `rmtree` en `defer`** avant `StopSession`. Zéro secret dans Git (`.gitignore` bloque `*.key`, `*.pem`, `*.seed`, `*.pub`). |

- **Gouvernance de rétention et chiffrement au repos en contexte d'entreprise** :
  - [À_ENTRER: durées de rétention maximales et règles d'archivage ou de purge réglementaire pour history/jobs.jsonl, certs/ et exports/ en cas d'exploitation en environnement d'entreprise]
  - [À_VALIDER: Sécurité / Juridique | Absence de chiffrement applicatif au repos dédié (la protection au repos reposant sur le chiffrement de disque OS BitLocker ou LUKS et sur les permissions 0600/0700 + *os.Root) jugée suffisante compte tenu de la classification PUBLIC des artefacts mathématiques et CONFIDENTIEL des secrets locaux]

---

## 5.3. Intégration analytique, produits de données, lignage et contrôles de qualité

**Synthèse exécutive.** La plateforme `Fib` n'intègre ni lac de données, ni *Data Mesh*, ni tables ouvertes (Apache Iceberg / Delta Lake), ni capture de changements (CDC) : en architecture mono-poste souveraine, l'exploitation analytique et de reproductibilité repose sur des **produits de données légers, ouverts et auto-descriptifs** (rapports de campagne `fibtitan-campaign-v1`, benchmarks `benchstat`, exports CSV/JSON et certificats `TitanCert`).

| Produit / Flux analytique | Format & producteur vérifié (`[VÉRIFIÉ]`) | Lignage & contrôles de qualité intégrés | Ancrage dépôt |
|---|---|---|---|
| **Rapport de campagne OOC (`fibtitan-campaign-v1`)** | JSON structuré `CampaignReport` + synthèse Markdown générés par `fibtitan campaign` (`schema_version`, `profile` `A\|B`, `dry_run`, `local_cu_cost`, `projected_tbw_gib`, `measured_tbw_gib`, `host_telemetry`, `steps[]`, `overall_status`, `error_code`, `stop_reason`) | Corrèle chaque palier $N$ à son certificat `TitanCert`, au volume TBW mesuré (`SlabDiskTracker` + `smartctl -j -A` optionnel) et au taux de restitution VHDX (`reclaim_ratio >= 0,90`) ; mode `--dry-run` préalable (`0 o`, `0 CU`). | [`GPU/internal/cli/campaign.go`](../../GPU/internal/cli/campaign.go), [`scripts/campaign-win.ps1`](../../scripts/campaign-win.ps1) |
| **Benchmarks comparatifs reproductibles** | Sortie standard Go `testing.B` analysée statistiquement par `benchstat` (épinglé dans [`CPU/scripts/tools.env`](../../CPU/scripts/tools.env)) et journaux structurés `GPU/docs/PERFORMANCE.md` | Séparation stricte des métriques `[MESURÉ]` vs `[PROJETÉ]` ; suivi PGO `-pgo=auto` (`CPU/cmd/fibcalc/default.pgo`, gain `-2,59 %`). | [`CPU/docs/PERFORMANCE.md`](../../CPU/docs/PERFORMANCE.md), [`GPU/docs/PERFORMANCE.md`](../../GPU/docs/PERFORMANCE.md) |
| **Export historique d'exploitation (`GET /api/v1/history`)** | JSON (`HistoryDTO`) ou CSV RFC 4180 (`17` colonnes : `job_id`, `status`, `sequence`, `n`, `list`, `range`, `targets`, `sci`, `fibc_sha256`, `lucas_sci`, `lucc_sha256`, `lucas_identity_ok`, `proof_status`, `elapsed_ms`, `created_at`, `finished_at`, `error`) | Préservation exacte de tous les `uint64` en chaînes décimales (`0` perte IEEE-754) et neutralisation anti-injection de formules tableur (CWE-1236). | [`Cockpit/internal/store/store.go`](../../Cockpit/internal/store/store.go) |
| **Chaîne de lignage cryptographique bout en bout** | `GoldenVector` (Git) → `FIBC`/`LUCC` SHA-256 → `BoundarySHA256` & `MerkleRootSHA256` (RFC 6962) → `cert_sha256` → signature Ed25519 → `CompareCerts` | Chaque résultat certifié transporte de façon vérifiable son moteur, son régime, sa précision `sci61`, ses `16..32` premiers de défi et sa télémétrie d'exécution, auditables hors-ligne en `8–10 ms` (`QAS-04`) ou via `titancert-wasm`. | [`GPU/internal/oracle/compare.go`](../../GPU/internal/oracle/compare.go), [`GPU/cmd/titancert-wasm/verifier.go`](../../GPU/cmd/titancert-wasm/verifier.go) |

- [À_VALIDER: Architecture / Données | Absence de plateforme Data Mesh, de formats de tables ouvertes Iceberg et de pipeline CDC justifiée par le périmètre mono-poste souverain et la suffisance des exports JSON/CSV RFC 4180 et CampaignReport fibtitan-campaign-v1]

---

## 5.4. Magasins vectoriels, index hybrides et mémoires d'agents

> **Section non applicable — `has_vector_or_agent_memory: false` (selon [`00-gouvernance.md`](00-gouvernance.md) §0.5).**

Conformément à la grille d'activation modulaire de [`00-gouvernance.md`](00-gouvernance.md) §0.5.1 et §0.5.2 et à l'invariant `INV-06` ([`01-contexte-moteurs.md`](01-contexte-moteurs.md) §1.3), la plateforme `Fib` ne comporte **aucun magasin vectoriel, aucun index hybride d'embeddings et aucune mémoire conversationnelle ou épisodique d'agent au runtime** (`[VÉRIFIÉ]` dans les `4` manifestes `go.mod`, `Cockpit/web/package.json` et l'ensemble des sources runtime `CPU/`, `GPU/`, `Colab/` et `Cockpit/`).

En conséquence, les exigences de fraîcheur d'index vectoriel, de versionnement d'embeddings, de propagation d'ACL de recherche sémantique, de droit à l'effacement sur index cognitif et d'isolation multilocataire de mémoire d'agent sont **sans objet** (voir le fichier témoin dédié [`06-cognitif-agentique.md`](06-cognitif-agentique.md) pour la frontière stricte avec le cycle d'ingénierie AI-DLC / HITL).

---

## 5.5. Modèle de cohérence, topologie de réplication et clés de partitionnement

**Synthèse exécutive.** L'architecture privilégie une **cohérence forte locale par écritures atomiques POSIX/NTFS (`write-temp -> fsync -> rename`)** sans réplication distribuée multi-nœuds. Le partitionnement des données est exclusivement **physique et déterministe** (dalles OOC `SlabFile`, blocs Merkle `16 MiB`, découpage `File.slice()` `16 MiB`, sous-répertoires par `job_id`), garantissant une consommation mémoire bornée en $O(1)$ lors des audits et un nettoyage complet par unité d'exécution (`D-08`).

### 5.5.1. Modèle de cohérence et durabilité par magasin

| Magasin / Artefact | Modèle de cohérence | Primitives de durabilité & concurrence vérifiées (`[VÉRIFIÉ]`) | Comportement en cas de panne brutale |
|---|---|---|---|
| **Certificats & exports (`Cockpit/internal/artifacts`)** | Cohérence forte (publication atomique) | `writeAtomicInRoot` : écriture `.tmp_<id>_<rand>` en `0600` puis `root.Rename(tmpID, id)` dans `*os.Root` ; `CPU/` `writeAtomicFile` et `GPU/` `writeBytesAtomically` appliquent le même patron. | Aucun fichier partiel visible ; seul l'ancien ou le nouveau fichier complet existe. |
| **Journal `history/jobs.jsonl` (`Cockpit/internal/store`)** | Cohérence séquentielle *append-only* | Verrou `sync.RWMutex`, ouverture `O_APPEND` (`0600`) + `f.Sync()` par enregistrement ; rotation atomique via `.jobs.jsonl.tmp` → `Rename` ; enregistrement garanti au plus une fois (`AtMostOnceComputePersist`, `CockpitScheduler.tla`). | Au redémarrage, `loadExisting` ignore proprement toute ligne finale tronquée sans bloquer le serveur (`QAS-06`). |
| **Registre `leases.json` (`Colab/internal/colabcli`)** | Cohérence forte mono-hôte inter-processus | Verrou `sync.Mutex` + verrou inter-processus (`syscall.Flock` Unix, lockfile `O_CREATE\|O_EXCL` Windows), lecture via `os.OpenRoot`, écriture dans `.leases-*.tmp` (`0600`) + `tmp.Sync()` + `os.Rename`. | Dernier état cohérent conservé ; réconciliation serveur via `FindOrphans` (`[?] <endpoint>`) et isolation des clés SSH `(Provider, SessionName)`. |
| **Checkpoints `fibtitan-ckpt-v1` (`GPU/`)** | Cohérence forte avec validation cryptographique à la lecture | Verrou exclusif `flock(LOCK_EX \| LOCK_NB)` (`.fibtitan.lock`), écriture `O_CREAT \| O_EXCL \| O_NOFOLLOW` (`0600`) + `fsync` fichier + `fsync_dir` ; manifeste `checkpoint.json` publié en dernier. | Tout checkpoint incomplet ou altéré est rejeté *fail-closed* par `ValidateResumeCheckpointDir` (SHA-256 + `M1`/`M2` + Cassini + Ed25519). |
| **Transferts cloud `Upload` / `Download` (`SSHClient`)** | Cohérence forte atomique | `remote_agent.py op="upload_stream"` : `tempfile.mkstemp` + `fsync` + `os.replace` ; `Download` : staging `.fibcolab-ssh-dl-*.tmp` borné par `io.LimitReader` + `copyBoundedAtomic`. | Fichier temporaire purgé en `finally` / `defer` sur troncature ou dépassement `--max-pull-bytes`. |

### 5.5.2. Topologie de réplication et clés de partitionnement physique

- **Topologie de réplication (état courant vs état cible)** :
  - **État courant (`[VÉRIFIÉ]`)** : **mono-nœud local sans réplication active** (`0` cluster de base de données, `0` réplication synchrone/asynchrone inter-régions). Les vecteurs dorés et le code sont répliqués uniquement via Git (`origin`). En burst cloud opt-in, aucune donnée persistante n'est répliquée vers le cloud : seuls les binaires éphémères sont téléversés et le certificat final (`<= 6 KiB`) est rapatrié localement.
  - **État cible organisationnel** : [À_ENTRER: stratégie cible de sauvegarde externe ou de réplication hors-poste des certificats TitanCert et de history/jobs.jsonl si la conservation long terme des preuves d'audit est exigée].
- **Clés de partitionnement physique vérifiées (`[VÉRIFIÉ]`)** :

| Niveau de partitionnement | Clé / Granularité exacte | Rôle architectural & performance | Source code |
|---|---|---|---|
| **Isolation par exécution (`Cockpit/`)** | `job_id` (`<data-dir>/{spill,checkpoints}/<job_id>`, `/var/tmp/fibcockpit/{spill,checkpoints}/<job_id>`) | Permet la purge `D-08` ciblée d'un job sans interférer avec les `3` autres workers concurrents (`DefaultMaxWorkers = 4`). | [`Cockpit/internal/artifacts/artifacts.go`](../../Cockpit/internal/artifacts/artifacts.go) |
| **Isolation par run distant (`Colab/`)** | `fibcolab-<run_id>` (`/dev/shm/fibcolab-<id>`, `/tmp/fibcolab-<id>` ou `<work_dir>/fibcolab-<id>`) | Confine secrets RAM et fichiers temporaires par run et verrouille `is_allowed_purge_target` (`RUN_ID_RE = ^fibcolab-[a-z0-9-]+$`). | [`Colab/internal/orchestrator/lease.go`](../../Colab/internal/orchestrator/lease.go), [`Colab/internal/colabcli/embedded/remote_agent.py`](../../Colab/internal/colabcli/embedded/remote_agent.py) |
| **Dalles Out-of-Core (`GPU/` $\mathcal{R}_3$)** | Découpage Toom-Cook `{6,5,4,3,2}` + `SlabFile` (`PUNCH_HOLE` `4–16 MiB`, tampons `HugeU64Vec` alignés `2 MiB` THP, double staging `128 MiB`) | Maintient l'empreinte RAM sous la garde `6 GiB` OS et permet la libération en vol sur NVMe/VHDX (`F(500B)` : `80,82 GiB` pic ; `F(1T)` : `161,64 GiB` pic à `+56 o` du plan, `0 o` résiduel et restitution VHDX `100,19 %` `[MESURÉ]`). | [`Docs/QUALITY_PILLARS.md`](../QUALITY_PILLARS.md#1-performance-et-passage-à-léchelle-chapitre-9), [`GPU/engines/common/checkpoint.hpp`](../../GPU/engines/common/checkpoint.hpp) |
| **Blocs Merkle RFC 6962** | `chunkBytes` puissance de 2 dans **`[1 MiB, 64 MiB]`** (défaut **`16 MiB`**) | Garantit une pile de hachage `O(1)` (`[64][32]byte` = `2 KiB` fixe) et des preuves d'inclusion `O(log C)` (suivi jusqu'à `maxTrackedMerkleLeaves = 4 096` feuilles dans `titancert-wasm`). | [`GPU/internal/fibc/merkle.go`](../../GPU/internal/fibc/merkle.go), [`GPU/cmd/titancert-wasm/verifier.go`](../../GPU/cmd/titancert-wasm/verifier.go) |
| **Tranches de streaming binaire** | Go : `StreamChunkLimbs = 16 384` limbes (`128 KiB`), tampon écriture `CPU/` `256 KiB` ; WASM : `File.slice()` `16 MiB` | Permet d'inspecter et de prouver des trames de dizaines de gigaoctets en mémoire constante $O(1)$ (`QAS-04`). | [`GPU/internal/fibc/fibc.go`](../../GPU/internal/fibc/fibc.go), [`CPU/internal/fibc/format.go`](../../CPU/internal/fibc/format.go), [`GPU/cmd/titancert-wasm/verifier.go`](../../GPU/cmd/titancert-wasm/verifier.go) |
| **Rotation du journal d'historique** | `DefaultMaxEntries = 5 000` jobs ou `DefaultMaxBytes = 20 MiB` (`jobs.jsonl` → `jobs.jsonl.1`) | Borne la taille disque et le temps de chargement mémoire au démarrage de `FibCockpit`. | [`Cockpit/internal/store/store.go`](../../Cockpit/internal/store/store.go) |
