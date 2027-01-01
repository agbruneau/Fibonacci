# 4. Interopérabilité, Chorégraphie et Orchestration

> **Chapitre 4 du Dossier d'Architecture de Solution (DAS 2027)** · **Solution** : Plateforme `Fib` ([`agbruneau/Fibonacci`](../../README.md), modules Go `github.com/agbruneau/Fib/*`) · **Socle normatif** : [`00-gouvernance.md`](00-gouvernance.md), [`01-contexte-moteurs.md`](01-contexte-moteurs.md) (`INV-01..12`, `QAS-01..12`), [`02-contexte-c4.md`](02-contexte-c4.md) (`BC-01..05`, `FLX-01..09`, `TB-1..3`), [`13-moteurs-calcul-fibonacci.md`](13-moteurs-calcul-fibonacci.md#134-preuve-cryptographique-formats-binaires-et-vérification-croisée), [`annexes/A1-glossaire.md`](annexes/A1-glossaire.md), [`Docs/DATA_AND_CONTRACTS.md`](../DATA_AND_CONTRACTS.md) et [`Docs/architecture/integration-and-dataflow.md`](../architecture/integration-and-dataflow.md).
> **En un coup d'œil** : L'interopérabilité de la plateforme `Fib` repose sur une architecture **boîte noire sans import Go croisé (`0` couplage de compilation, `INV-04`)** combinant une API HTTP/JSON loopback locale (`22` routes `/api/v1/*` dont `1` flux `fetch()` streaming SSE), une invocation directe OS sans shell (`SEC-EXEC-01`), un protocole IPC natif JSONL v4 `Commit-Then-Challenge`, un transport cloud opt-in durci (`google-colab-cli` / OpenSSH + `remote_agent.py`) et un vérificateur WebAssembly hors-ligne. Aucun courtier de messages externe, Service Mesh ni API partenaire hébergée n'est requis au runtime (`[VÉRIFIÉ]`).

---

## 4.1. Patrons d'intégration retenus et niveaux d'exposition API

**Synthèse exécutive.** Chaque frontière entre contextes bornés (`BC-01` à `BC-05`, [`02-contexte-c4.md`](02-contexte-c4.md) §2.2) applique un patron d'intégration synchrone ou de streaming unidirectionnel léger, sans dépendance tierce (`INV-05`) et sans interpréteur shell (`INV-09`). L'exposition HTTP est strictement confinée au **loopback local (`127.0.0.1`, `localhost`, `[::1]`, `0` TLS)** ; le seul artefact destiné à un auditeur externe est le bundle statique hors-ligne `titancert-wasm`.

### 4.1.1. Patrons d'intégration retenus par canal

| Patron d'intégration | Canal & Flux ([`02-contexte-c4.md`](02-contexte-c4.md) §2.3) | Émetteur → Récepteur | Mécanisme technique vérifié (`[VÉRIFIÉ]`) | Statut (courant vs cible) |
|---|---|---|---|---|
| **REST/JSON synchrone + Streaming `fetch()` SSE** | `FLX-01` (`TB-1`) | SPA React (`Cockpit/web/`) ↔ `Cockpit/internal/api` | `21` routes REST JSON (`MaxRequestBodyBytes = 1 MiB`, `DisallowUnknownFields`, `uint64 -> string` / `BigInt`) + `1` flux `GET /api/v1/events` consommé via `fetch()` + `ReadableStream` portant `X-Cockpit-Token` (`0` `EventSource`, `0` cookie). | État courant et cible (`[VÉRIFIÉ]`) |
| **Orchestration CLI boîte noire (zéro shell)** | `FLX-02`, `FLX-03` (`TB-2`) | `Cockpit/internal/adapters` ou `Colab/internal/orchestrator` → `fibcalc`, `fibtitan`, `fibcolab` | `exec.CommandContext` direct sans shell (`SEC-EXEC-01`), `BuildSanitizedEnv` (liste blanche + `GOTOOLCHAIN=local`), modes `-machine`/`-progress-stderr` (`CPU/`) et `--json` (`GPU/`, `Colab/`), supervision Windows Nested Job Objects et `wsl_supervisor.py` (`wsl.exe -e /usr/bin/python3 -I -c`). | État courant et cible (`[VÉRIFIÉ]`) |
| **IPC `stdin`/`stdout` JSONL v4 (`Commit-Then-Challenge`)** | `FLX-04` (`TB-2`/`TB-3`) | `GPU/internal/protocol` ↔ workers natifs `fibtitan-cpu` / `fibtitan-cuda` (`--stdio-v4`) | Machine à états `INIT -> PROGRESS* -> (COMMIT_ITEM -> CHALLENGE_ITEM -> PROOF_ITEM)* -> DONE \| ERROR`, lignes bornées `MaxLineBytes = 4 096 o`, `stderr` circulaire `MaxStderrBytes = 64 KiB`, liste blanche stricte des binaires workers. | État courant et cible (`[VÉRIFIÉ]`) |
| **Transport cloud opt-in durci (RPC encadré par sentinelles)** | `FLX-05`, `FLX-06` (`TB-2`/`TB-3`) | `Colab/internal/colabcli` → VM Colab (`google-colab-cli >= 0.8.1`) ou VM SSH (`OpenSSH`) | Agent Python stdlib embarqué `remote_agent.py` (6 opérations allowlistées : `exec` avec `killpg`, `write_secret` via `dir_fd`+`O_NOFOLLOW`, `probe`, `purge` `64 KiB`, `upload_stream`, `download_stream`), sorties JSON encadrées par `FIBCOLAB_AGENT_BEGIN_7F3A` / `FIBCOLAB_AGENT_END_7F3A` + `AgentSpec.Nonce`. Sous SSH : amorce constante `SSHRemoteBootstrapCmd` (`/usr/bin/python3 -I -c`), flux préfixés par longueur sur `stdin` (`0` `scp`/`sftp`, `0` shell distant). | État courant (`[MESURÉ]` Colab `F(10B)`) ; campagnes SSH `Profil B` `[PROJETÉ]` |
| **Streaming binaire local en RAM $O(1)$ (lot / fichier)** | `FLX-04`, `FLX-07` (`TB-1`/`TB-3`) | `CPU/internal/fibc`, `GPU/internal/fibc`, `GPU/cmd/titancert-wasm` | Lecture/écriture en streaming sans chargement intégral en mémoire : blocs de `StreamChunkLimbs = 16 384` limbes (`128 KiB`) en Go, tampon d'écriture `256 KiB` (`CPU/`), et découpage navigateur `File.slice()` `16 MiB` vers `FrameVerifier.PushChunk` (`titancert-wasm`). | État courant et cible (`[VÉRIFIÉ]`) |
| **Non retenus (absence délibérée)** | — | — | **Zéro gRPC, zéro courtier EDA/Event Mesh (Kafka, NATS, RabbitMQ), zéro Service Mesh (Istio/Linkerd) et zéro transfert de masse WAN** : la synchronisation locale en processus (`SSEHub` + canaux Go) et la vérification par certificats succincts (`<= 4–6 KiB`) suffisent à la topologie mono-poste souveraine. | État courant et cible (`[VÉRIFIÉ]`) |

### 4.1.2. Niveaux d'exposition API et catalogue complet des `22` routes `/api/v1/*`

La plateforme distingue trois niveaux d'exposition stricts (`[VÉRIFIÉ]` dans [`Cockpit/internal/api/server.go`](../../Cockpit/internal/api/server.go), [`Cockpit/internal/api/middleware.go`](../../Cockpit/internal/api/middleware.go) et [`GPU/cmd/titancert-wasm/main_wasm.go`](../../GPU/cmd/titancert-wasm/main_wasm.go)) :

- **Interne loopback uniquement** : serveur `FibCockpit` (`127.0.0.1:8787`, `localhost` ou `[::1]`, `0` TLS), protégé sur chaque requête par `setSecurityHeaders` (`strictCSP`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Cross-Origin-Resource-Policy: same-origin`, `Cross-Origin-Opener-Policy: same-origin`, `Permissions-Policy`), `isAllowedHost` (`ExpectedPort` strict), `checkCrossOrigin` (`http.CrossOriginProtection` + `Sec-Fetch-Site` + `Origin` `http` exact sur `POST`/`PUT`/`PATCH`/`DELETE`) et `X-Cockpit-Token` 256 bits (`subtle.ConstantTimeCompare`).
- **Partenaire / Inter-systèmes hébergé** : **aucune API exposée** (la plateforme est cliente sortante opt-in uniquement vers Google Colab et OpenSSH).
- **Public hors-ligne (statique, `0` backend)** : module `titancert-wasm` (`GPU/build/verifier/`) exposant `4` fonctions globales JavaScript locales (`verifyCertJSON`, `compareCertsJSON`, `newFrameVerifier`, `verifyMerkleInclusionJSON`) sans aucune requête réseau.

[À_VALIDER: Architecture / Sécurité | Maintien de l'exposition stricte en loopback local interne sans API partenaire ni API publique hébergée ; toute ouverture réseau ultérieure exigera une ADR dédiée couvrant TLS, IAM et passerelle API]

Inventaire exhaustif vérifié des **`22` routes `/api/v1/*`** (`21` REST + `1` SSE, complétées par le repli `/api/v1/` renvoyant `404 ERR_NOT_FOUND` dans [`Cockpit/internal/api/server.go`](../../Cockpit/internal/api/server.go)) :

| # | Méthode & Route | Catégorie | Auth & Garde-fous | Réponse & Contrat principal (`[VÉRIFIÉ]`) |
|---:|---|---|---|---|
| 1 | `GET /api/v1/health` | Système | `Host` loopback strict (`0` jeton requis) | `200 OK` · `HealthDTO` (`ok`, `version`, `uptime_ms`, `embedded_ui`) |
| 2 | `GET /api/v1/discovery` | Système | `X-Cockpit-Token` (`0 CU`) | `200 OK` · `DiscoveryDTO` (binaires locaux/WSL2, chaînes d'outils) |
| 3 | `POST /api/v1/build/{target}` | Système | `X-Cockpit-Token` + CSRF + liste blanche `8` cibles (`cpu-{win,wsl}`, `gpu-{win,wsl,cpu,cuda}`, `colab-{win,wsl}`) | `202 Accepted` · `JobDTO` (`job_kind="build"`, non persisté en historique) ; `429 ERR_QUEUE_FULL` |
| 4 | `GET /api/v1/doctor` | Diagnostic | `X-Cockpit-Token` (`0 CU`) | `200 OK` · `DoctorDTO` (publie `colab.status` sur `SSEHub` si présent) |
| 5 | `POST /api/v1/plan` | Planification | `X-Cockpit-Token` + CSRF + JSON strict `<= 1 MiB` (`0 CU`) | `200 OK` · `PlanResponseDTO` (dimensionnement Q128, régimes, RAM/NVMe, estimation CU/USD) |
| 6 | `GET /api/v1/jobs` | Jobs | `X-Cockpit-Token` · filtres `kind` (`all`\|`compute`\|`build`), `limit` `[1..1000]` (défaut `50`) | `200 OK` · `JobListDTO` |
| 7 | `POST /api/v1/jobs` | Jobs | `X-Cockpit-Token` + CSRF + `ValidateCreateJobRequest` (double barrière `confirm_spend_cu`/`confirm_spend`, max `8` cibles) | `202 Accepted` · `JobDTO` ; `429 ERR_QUEUE_FULL` ; `503 ERR_RUNTIME_IO` si arrêt en cours |
| 8 | `GET /api/v1/jobs/{id}` | Jobs | `X-Cockpit-Token` | `200 OK` · `JobDTO` ; `404 ERR_NOT_FOUND` |
| 9 | `POST /api/v1/jobs/{id}/cancel` | Jobs | `X-Cockpit-Token` + CSRF | `200 OK` · `JobDTO` (`canceled`) ; `409 ERR_USAGE` si déjà terminal |
| 10 | `GET /api/v1/colab/status` | Cloud | `X-Cockpit-Token` (`0 CU`) | `200 OK` · `ColabStatusDTO` (publié en cache `SSEHub`) |
| 11 | `POST /api/v1/colab/sessions/up` | Cloud (opt-in) | `X-Cockpit-Token` + CSRF + `ValidateColabSessionUpRequest` (`disableWriteTimeout`) | `200 OK` · `ColabSessionUpResponseDTO` |
| 12 | `POST /api/v1/colab/sessions/url` | Cloud | `X-Cockpit-Token` + CSRF + `ValidateSessionName` | `200 OK` · `ColabSessionURLResponseDTO` |
| 13 | `POST /api/v1/colab/stop` | Cloud | `X-Cockpit-Token` + CSRF · `scope` $\in$ `{single, orphans, all}` (`disableWriteTimeout`) | `200 OK` · `ColabStopResponseDTO` |
| 14 | `POST /api/v1/verify` | Vérification | `X-Cockpit-Token` + CSRF + `ValidateVerifyRequest` (`disableWriteTimeout`, `0 CU`) | `200 OK` · `VerifyResponseDTO` (`6` statuts de preuve canoniques) |
| 15 | `POST /api/v1/compare-certs` | Vérification | `X-Cockpit-Token` + CSRF + `ValidateArtifactScope`/`ValidateArtifactID` (`disableWriteTimeout`) | `200 OK` · `CompareCertsResponseDTO` (`CompareCerts`) |
| 16 | `GET /api/v1/artifacts` | Artefacts | `X-Cockpit-Token` · confinement `certs/`, `exports/`, `contracts/` RO | `200 OK` · `ArtifactListDTO` (aperçu `.cert.json` borné à `MaxCertPreviewBytes = 64 KiB`) |
| 17 | `POST /api/v1/artifacts/{scope}/{id}/ticket` | Artefacts | `X-Cockpit-Token` + CSRF + `Lstat` anti-symlink `*os.Root` | `200 OK` · `DownloadTicketDTO` (ticket `30 s` usage unique, `max 1 024` actifs) ; `429 ERR_QUEUE_FULL` |
| 18 | `GET /api/v1/artifacts/{scope}/{id}` | Artefacts | **Ticket `?ticket=` usage unique** (`30 s`, sans `X-Cockpit-Token` en URL, `disableWriteTimeout`) | `200 OK` · flux binaire ou JSON (`Content-Disposition: attachment`, `Cache-Control: no-store`) ; `401 ERR_FORBIDDEN` |
| 19 | `GET /api/v1/checkpoints` | Checkpoints | `X-Cockpit-Token` · scan `checkpointsRoot` + `wsl_supervisor.py --list-checkpoints` | `200 OK` · `CheckpointListDTO` (`fibtitan-ckpt-v1`, manifeste `<= 8 192 o`) |
| 20 | `DELETE /api/v1/checkpoints/{id}` | Checkpoints | `X-Cockpit-Token` + CSRF + `ValidateArtifactID` + `Lstat` anti-symlink | `204 No Content` · purge `D-08` locale ou WSL2 |
| 21 | `GET /api/v1/history` | Historique | `X-Cockpit-Token` · filtres `format` (`json`\|`csv`), `engine`, `status`, `min_n`, `max_n`, `limit` `[1..1000]` | `200 OK` · `HistoryDTO` JSON ou CSV RFC 4180 (`17` colonnes, neutralisation CWE-1236) |
| 22 | `GET /api/v1/events` | Temps réel | `X-Cockpit-Token` (via `fetch()`) + en-tête optionnel `Last-Event-ID` (`disableWriteTimeout`) | `200 OK` · `text/event-stream` (`snapshot`, `job.updated`, `target.progress`, `target.log`, `colab.status`, `: ping` `15 s`) |

---

## 4.2. Gouvernance des contrats et médiation sémantique

**Synthèse exécutive.** Le dépôt n'utilise ni fichiers OpenAPI/AsyncAPI externes, ni Protobuf, ni *Schema Registry* centralisé : conformément à la politique `0-dep` (`INV-05`) et à l'isolation boîte noire (`INV-04`), la **source de vérité contractuelle réside dans les types Go/TypeScript/C++20 versionnés dans Git**, verrouillés mécaniquement à chaque exécution par la **Règle 1, la Règle 2 et la Règle 7 de [`scripts/verify_docs.go`](../../scripts/verify_docs.go)** et testés bout en bout par [`scripts/test-interop.ps1`](../../scripts/test-interop.ps1).

### 4.2.1. Matrice normative des contrats d'interface et mécanismes de verrouillage

| Famille de contrat | Artefacts sources (vérité canonique) | Format & médiation sémantique | Contrôle anti-dérive exécutable (`[VÉRIFIÉ]`) | Politique de versionnement & rétrocompatibilité |
|---|---|---|---|---|
| **Trames binaires `"FIBC"` v1 & `"LUCC"` v1** | [`CPU/internal/fibc/format.go`](../../CPU/internal/fibc/format.go), [`GPU/internal/fibc/fibc.go`](../../GPU/internal/fibc/fibc.go), [`GPU/internal/fibc/lucc.go`](../../GPU/internal/fibc/lucc.go), [`Cockpit/internal/domain/index.go`](../../Cockpit/internal/domain/index.go), [`Cockpit/web/src/lib/bigint.ts`](../../Cockpit/web/src/lib/bigint.ts) | En-tête fixe `HeaderSize = 24 o` little-endian (`Magic` 4 o, `Version = 1` u32, `N` u64, `Bitlen` u64 $\le 2^{61}$) + `8L` octets de limbes normalisés ; `pair` = `"FIBC"` suivi de `"LUCC"` pour même $N$. | `verify_docs.go` Règle 1 (`HeaderSize = 24` × 4 emplacements) + Règle 7a (`19` constantes `fibc` + `34` fonctions AST SHA-256 dont `25` fonctions `bf768` de `sci61.go`) ; `GoldenVectorsAligned` (`12` binaires). | **Immuable en v1** (`FIBC` v1 inchangé lors de l'ajout de `LUCC` v1 dans [`GPU/docs/adr/0002-lucas-lucc-titancert-v12.md`](../../GPU/docs/adr/0002-lucas-lucc-titancert-v12.md)) ; toute rupture imposerait un nouveau champ `Version >= 2`. |
| **Attestations `TitanCert v1 / v1.1 / v1.2`** | [`CPU/internal/cert/schema.go`](../../CPU/internal/cert/schema.go), [`GPU/internal/oracle/oracle.go`](../../GPU/internal/oracle/oracle.go), [`Colab/internal/report/report.go`](../../Colab/internal/report/report.go), [`Cockpit/internal/domain/types.go`](../../Cockpit/internal/domain/types.go) | JSON strict `37` champs (`DisallowUnknownFields`, clés minuscules canoniques, zéro donnée résiduelle), plafonds `4 096 o` (`v1`/`v1.1`/`v1.2 lucas`) et `6 144 o` (`v1.2 pair`), lecture disque bornée `64 KiB`, séparation stricte des domaines SHA-256 (`FIBTITAN-CERT-V1`, `V1.1`, `V1.2`, `FIBTITAN-SIG-V1`). | `verify_docs.go` Règle 7 (`29` constantes `cert`/`oracle`, `ForbiddenPrimes[42]`, `sinclair7Bases[7]`, `37` tags JSON × 4 modules) + `scripts/test-interop.ps1` (comparaison croisée `CPU` ↔ `GPU`). | **Évolution additive strictement versionnée** (`cert_version` explicite, rejet *fail-closed* des clés `v1.2` sur `v1`/`v1.1` et des `9` clés `fib` sur `v1.2 lucas`). |
| **Protocole IPC natif JSONL v4** | [`GPU/internal/protocol/protocol.go`](../../GPU/internal/protocol/protocol.go), [`GPU/internal/protocol/lucas.go`](../../GPU/internal/protocol/lucas.go) | Lignes JSON UTF-8 terminées par `\n` sur `stdin`/`stdout` (`ProtocolVersion = 4`, `MaxLineBytes = 4 096 o`). Repli automatique si `INIT.dag` dépasse `4 096 o` : `INIT.dag` omis et reconstruit à l'identique par le worker depuis `INIT.targets`. | Validation stricte `protocol_version == 4` et machine à états dans `RunSessionStreams`, tests unitaires Go + intégration C++20/CUDA. | Version entière obligatoire sur chaque message ; toute incompatibilité incrémente `ProtocolVersion` et le drapeau `--stdio-vN`. |
| **API HTTP `/api/v1/*` & SSE (`Cockpit/`)** | [`Cockpit/internal/domain/types.go`](../../Cockpit/internal/domain/types.go), [`Cockpit/internal/domain/errors.go`](../../Cockpit/internal/domain/errors.go), [`Cockpit/web/src/types/api.ts`](../../Cockpit/web/src/types/api.ts), [`Cockpit/web/src/lib/validators.ts`](../../Cockpit/web/src/lib/validators.ts) | Modèle canonique `domain` Go sérialisé avec `json:",string"` sur tous les `uint64` et lu en `BigInt` côté TypeScript ([`bigint.ts`](../../Cockpit/web/src/lib/bigint.ts), `0` `Number()`). Décodage strict `DisallowUnknownFields` + rejet des jetons JSON en queue (`decodeStrictJSON`). | `verify_docs.go` Règle 2 (barèmes Colab `L4=3.09`, `A100=13.10`, `2026-12-23`, `45s` entre Go et TS) + Règle 7c (`16` `error_code` synchronisés sur 5 voies dont `api.ts`) + `tsc --noEmit` + Playwright `10/10`. | Préfixe d'URL `/api/v1/` versionné ; SPA et serveur embarqués dans le même binaire (`-tags embed_web`), éliminant tout décalage client/serveur en production locale. |
| **Protocole agent distant & contrats CLI `FibColab v1.0.0`** | [`Colab/internal/colabcli/client.go`](../../Colab/internal/colabcli/client.go), [`Colab/internal/colabcli/agent.go`](../../Colab/internal/colabcli/agent.go), [`Colab/internal/colabcli/embedded/remote_agent.py`](../../Colab/internal/colabcli/embedded/remote_agent.py), [`Colab/docs/CONTRACTS.md`](../../Colab/docs/CONTRACTS.md) | `AgentSpec` encodé en Base64 (`FIBCOLAB_SPEC_B64` effacé par `os.environ.pop` sous Colab) ou en trames préfixées par taille décimale sur `stdin` (sous SSH) ; réponse `AgentResponse` encadrée par `FIBCOLAB_AGENT_BEGIN_7F3A` / `END_7F3A` + `AgentSpec.Nonce` ; rapports CLI versionnés **`schema_version = "fibcolab-v1"`** (`version --json`, matrice stricte de drapeaux). | Script embarqué via `//go:embed`, syntaxe vérifiée par `py_compile`, tests `FakeClient`, `ssh_client_test.go` et `7` fuzzers `0-dep` `Colab/`. | Couplage atomique par `//go:embed` + schéma JSON `fibcolab-v1` : le binaire `fibcolab` transmet toujours sa propre version exacte de `remote_agent.py` à la VM éphémère. |
| **Checkpoints OOC & Rapports de campagne** | [`GPU/internal/cli/checkpoint.go`](../../GPU/internal/cli/checkpoint.go), [`GPU/engines/common/checkpoint.hpp`](../../GPU/engines/common/checkpoint.hpp), [`GPU/internal/cli/campaign.go`](../../GPU/internal/cli/campaign.go) | Manifeste `fibtitan-ckpt-v1` (`<= 8 192 o`, domaines `FIBTITAN-CKPT-V1` et `FIBTITAN-CKPT-SIG-V1`, `state_repr = "pair_F_Fp1"`, `DisallowUnknownFields`) ; rapport `fibtitan-campaign-v1` (`CampaignReport`). | Tests croisés C++20 ↔ Go (`checkpoint_test.go`, `campaign_test.go`) et parsing strict `Cockpit/internal/artifacts/artifacts.go`. | Champ explicite `checkpoint_version` / `schema_version` ; rejet *fail-closed* de toute version ou représentation non prise en charge. |

### 4.2.2. Modèles canoniques vs modèles locaux et écart OpenAPI/AsyncAPI

- **Médiation sémantique (ACL)** : Chaque module conserve son modèle local interne (`CPU/internal/cli`, `GPU/internal/cli`, `Colab/internal/orchestrator`) sans dépendance partagée. Les couches anticorruption [`Cockpit/internal/adapters/exitnorm.go`](../../Cockpit/internal/adapters/exitnorm.go) et [`Colab/internal/orchestrator/exitnorm.go`](../../Colab/internal/orchestrator/exitnorm.go) traduisent les sorties hétérogènes (`fibcalc` POSIX, `fibtitan` et `fibcolab` `ARC-07`, `google-colab-cli`) vers la taxonomie canonique concentrique **`8` `CPU/` $\subset$ `13` `GPU/`/`Colab/` $\subset$ `16` `Cockpit/`** (`INV-11`) et vers les **`6` statuts de preuve `SEC-CERT-01`** (`LOCAL_FIBC_VERIFIED_END_TO_END`, `VERIFIED_END_TO_END`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `CERT_CONSISTENT_NOT_E2E_PROOF`, `REMOTE_CERT_CONSISTENT`, `NONE`).
- **Absence d'OpenAPI / AsyncAPI / CloudEvents** : aucun fichier `openapi.yaml` ou `asyncapi.yaml` n'est maintenu dans le dépôt car la SPA et le serveur sont compilés conjointement (`//go:embed`) et aucun client tiers externe ne consomme `/api/v1/*`.
  - [ADR_REQUIS: Formalisation d'une spécification OpenAPI 3.1 pour les 22 routes /api/v1/* et d'un contrat AsyncAPI pour GET /api/v1/events si une consommation par des clients tiers externes ou une automatisation hors SPA est décidée]

---

## 4.3. Cohérence distribuée, idempotence, compensation, ordonnancement, *backpressure* et traitement des rejets

**Synthèse exécutive.** Sans transaction distribuée 2PC ni courtier de messages externe, la plateforme garantit l'intégrité bout en bout grâce à quatre mécanismes prouvés ou testés : (1) une **compensation déterministe de type *Saga*** pour les sessions cloud (`SessionLease.Release()` + `leases.json`) et la reprise OOC idempotente (`--resume` sur checkpoints scellés), (2) un **ordonnancement par verrous totalement ordonné** prouvé sans interblocage par TLA+, (3) une **régulation de *backpressure*** bornant strictement mémoire, flux SSE et tampons IPC, et (4) une **normalisation déterministe à 5 niveaux** séparant erreurs techniques et verdicts cryptographiques.

### 4.3.1. Cohérence distribuée, idempotence et compensation (*Saga*)

| Scénario multi-étapes | Idempotence & vérifications préalables | Mécanisme de compensation (*Saga*) en erreur / annulation (`[VÉRIFIÉ]`) | Ancrage code |
|---|---|---|---|
| **Session cloud Google Colab (`--provider colab`)** | `StopSession` sur session déjà disparue (HTTP `404`) réussit de manière idempotente ; pré-vol `budget.Check` et `auth-check` (`>= 0.8.1`) sont en lecture seule (`0 CU`) ; `--keep-session` borné par `--ttl`. | `SessionLease.Release()` s'exécute systématiquement en `defer` dans des **sous-contextes frais isolés (`< 30 s < ColabGracePeriod 35 s`)** : (1) purge `remote_agent.py op="purge"` (`<= 8 s`, `shred_file` par blocs `64 KiB` + `fsync` + `unlink` sur `/dev/shm/fibcolab-<id>` + `rmtree` sur `/tmp/fibcolab-<id>`), (2) export optionnel du journal (`<= 5 s`), (3) `WSLClient.StopSession` (`>= 15 s` garantis, **3 tentatives de backoff `{1 s, 3 s, 7 s}`**, repli sur `Endpoint`), (4) retrait du bail verrouillé (`Flock`/lockfile) dans `~/.config/fibcolab/leases.json` et nettoyage du `--config` éphémère. En cas de coupure brutale hôte, `fibcolab stop --orphans` ou le filet de sécurité `Shutdown` de `CockpitScheduler` (`EX-B8.3`) réconcilie les sessions `[?] <endpoint>`. | [`Colab/internal/orchestrator/lease.go`](../../Colab/internal/orchestrator/lease.go), [`Colab/internal/colabcli/wsl_client.go`](../../Colab/internal/colabcli/wsl_client.go), [`Colab/internal/colabcli/leases.go`](../../Colab/internal/colabcli/leases.go) |
| **Session VM GPU tierce (`--provider ssh`)** | `SSHClient.NewSession` sonde `work_dir`, rejette *fail-closed* `vfat`/`msdos`/`fat32`/`fuse.drivefs` (`SEC-P5-03`) ainsi que CUDA sur `aarch64` (`ErrCUDAAarch64Unsupported`) sans créer de ressource cloud ; `Upload` et `Download` écrivent en fichier temporaire puis `os.replace` / renommage atomique ; reprise `--resume` / `--resume-run-id` validée pré-vol. | `SessionLease.Release()` appelle `SSHClient.StopSession` : `op="purge"` écrase (`64 KiB`) et supprime `/dev/shm/fibcolab-<id>` et `<remote_work_dir>/fibcolab-<id>` (ou uniquement `/spill` si `PreserveCheckpoints == true`), vérifie `rc == 0 && residual == 0` avant de retirer le bail `provider="ssh"` (`RunID`/`RemoteTmpDir`/`RemoteShmDir`) de `leases.json`, puis émet systématiquement **`DefaultSSHTeardownNotice`** (`teardown_notice`) rappelant à l'opérateur d'arrêter la VM dans la console fournisseur. | [`Colab/internal/colabcli/ssh_client.go`](../../Colab/internal/colabcli/ssh_client.go), [`Colab/internal/report/report.go`](../../Colab/internal/report/report.go) |
| **Calcul OOC local avec checkpoints (`--resume`)** | Reprise strictement idempotente : `ValidateResumeCheckpointDir` vérifie en $O(1)$ RAM `O_NOFOLLOW`, `checkpoint.json` (`<= 8 192 o`), `manifest_sha256` (`FIBTITAN-CKPT-V1`), signature Ed25519 optionnelle (`FIBTITAN-CKPT-SIG-V1`), témoins `(M1, M2)`, Cassini et `state_a.fibc` / `state_b.fibc` avant tout lancement. | Verrou exclusif non bloquant `CheckpointDirLock` (`flock(LOCK_EX \| LOCK_NB)` sur `.fibtitan.lock`) empêchant deux écritures concurrentes. En sortie normale, erreur ou signal, `D-08` perfore (`FALLOC_FL_PUNCH_HOLE`) et supprime `100 %` des dalles spill (`wsl_supervisor.py safe_cleanup` + `artifacts.PurgeSpillDir`). | [`GPU/internal/cli/checkpoint.go`](../../GPU/internal/cli/checkpoint.go), [`GPU/engines/common/checkpoint.hpp`](../../GPU/engines/common/checkpoint.hpp), [`Cockpit/internal/adapters/embedded/wsl_supervisor.py`](../../Cockpit/internal/adapters/embedded/wsl_supervisor.py) |
| **Publication de trame binaire worker (`format="bin"`)** | `RunWorkerProcess` génère un chemin temporaire `.fibtitan-*.{fibc,lucc}.tmp` et le vérifie intégralement en RAM $O(1)$ contre `COMMIT_ITEM` et `MerkleBuilder` avant publication. | `defer` supprime le fichier `.tmp` tant que `published == false` ; aucun fichier corrompu ou partiel n'est jamais renommé vers `FinalOutputPath`. | [`GPU/internal/protocol/protocol.go`](../../GPU/internal/protocol/protocol.go) |
| **Annulation / arrêt serveur `FibCockpit`** | `Cancel(jobID)` est protégé contre les transitions invalides (`409 ERR_USAGE` si terminal) ; persistance `history/jobs.jsonl` prouvée **au plus une fois (`AtMostOnceComputePersist`)** par `CockpitScheduler.tla`. | `shutdownServerParallel` ferme `SSEHub` (`< 50 ms`), exécute `httpSrv.Shutdown` (`2 s`) et `sched.Shutdown` (`2,2 s`) en parallèle : marque les jobs en file `canceled`, coupe `stdin` des superviseurs WSL2 (grâce `5 s` + marge Go `3 s` = `8 s`, ou `35 s`/`38 s` Colab), envoie `CTRL_BREAK_EVENT` / `SIGINT` (`ColabGracePeriod = 35 s`) et déclenche `ColabStop(orphans)` si `colabTouched` (`EX-B8.3`). | [`Cockpit/cmd/cockpit/main.go`](../../Cockpit/cmd/cockpit/main.go), [`Cockpit/internal/adapters/proc.go`](../../Cockpit/internal/adapters/proc.go), [`formal/tla/CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla) |

### 4.3.2. Ordonnancement, concurrence et régulation de *backpressure*

- **Ordonnancement `CockpitScheduler` ([`Cockpit/internal/scheduler/scheduler.go`](../../Cockpit/internal/scheduler/scheduler.go))** :
  - File d'attente FIFO bornée à **`MaxQueued = 32`** emplacements (`DefaultMaxWorkers = 4` workers tirant les jobs) ; tout débordement est rejeté immédiatement par **`429 Too Many Requests` (`ERR_QUEUE_FULL`)** sans blocage serveur.
  - **Ordre total canonique d'acquisition des verrous** (prouvé sans interblocage ni famine par [`formal/tla/CockpitScheduler.tla`](../../formal/tla/CockpitScheduler.tla) sur `35 364` états, `INV-11`) :
    1. `engineBuildMu[engine].RLock()` pour tout calcul (ou `.Lock()` exclusif *writer-preference* pour un job `build`, bloquant l'écrasement `.exe` sous Windows) ;
    2. `heavyLocalSem` (sémaphore binaire capacité `1`) pour les calculs locaux lourds ;
    3. `gpuLocalSem` (sémaphore binaire capacité `1`) pour sérialiser l'accès VRAM CUDA local (`M-PROP-6`) ;
    4. `colabSem` (sémaphore binaire capacité `1`) pour sérialiser les sessions distantes Colab/SSH.
  - L'acquisition des sémaphores est **annulable par contexte** (`select` sur `ctx.Done()`), garantissant la libération inverse (`releaseAll`) sur annulation.
- **Contrôle de *backpressure* et plafonds mémoire (`[VÉRIFIÉ]`)** :

| Mécanisme de *backpressure* | Borne exacte vérifiée | Comportement en saturation | Source code |
|---|---|---|---|
| **File FIFO ordonnanceur** | `MaxQueued = 32` jobs, `DefaultMaxWorkers = 4` | Rejet immédiat `429 ERR_QUEUE_FULL` (`scheduler.ErrQueueFull`) | [`Cockpit/internal/scheduler/scheduler.go`](../../Cockpit/internal/scheduler/scheduler.go) |
| **Corps HTTP entrant** | `MaxRequestBodyBytes = 1 MiB` (`1 << 20`) | Rejet immédiat `413 ERR_USAGE` (`http.MaxBytesReader`) | [`Cockpit/internal/api/server.go`](../../Cockpit/internal/api/server.go) |
| **Tickets de téléchargement** | `DefaultTicketTTL = 30 s`, `MaxActiveTickets = 1 024` | Purge des expirés puis rejet `429 ERR_QUEUE_FULL` (`ErrTicketLimit`) | [`Cockpit/internal/artifacts/artifacts.go`](../../Cockpit/internal/artifacts/artifacts.go) |
| **Flux SSE `target.progress`** | `defaultProgressThrottle = 200 ms` (`<= 5 Hz`) par `(job_id, target_id)`, `sseProgressKeyCap = 512` | Événements intermédiaires élagués ; **transitions de phase et événements terminaux (`step >= total`) toujours transmis immédiatement** | [`Cockpit/internal/api/sse.go`](../../Cockpit/internal/api/sse.go) |
| **Diffusion SSE & rejeu** | Canal abonné `sseSubBuffer = 64`, historique circulaire `sseHistoryLimit = 256`, heartbeat `defaultSSEHeartbeat = 15 s` | *Drop* non bloquant sur consommateur lent (`select/default`) afin de ne jamais bloquer les goroutines moteurs ; rattrapage sur reconnexion via `Last-Event-ID` | [`Cockpit/internal/api/sse.go`](../../Cockpit/internal/api/sse.go) |
| **Capture journaux sous-processus** | `MaxLineBytes = 4 KiB` / ligne, `MaxRetainedLogBytes = 256 KiB` / cible, `MaxJSONOutputBytes = 4 MiB` | Troncature bornée sans croissance mémoire non maîtrisée | [`Cockpit/internal/adapters/linecap.go`](../../Cockpit/internal/adapters/linecap.go) |
| **IPC worker natif JSONL v4** | `MaxLineBytes = 4 096 o` / message, `MaxStderrBytes = 64 KiB` (tampon circulaire) | Erreur immédiate `ErrLineTooLong` (`io.LimitReader`) ; `stderr` écrasé en anneau | [`GPU/internal/protocol/protocol.go`](../../GPU/internal/protocol/protocol.go) |
| **Rapatriement WAN Colab/SSH** | `DefaultMaxPullBytes = 64 MiB` (`--max-pull-bytes`) | Rejet côté agent (`rc=4`) et côté client (`ErrDownloadLimitExceeded`, `io.LimitReader`) avant saturation WAN/disque | [`Colab/internal/orchestrator/run.go`](../../Colab/internal/orchestrator/run.go), [`Colab/internal/colabcli/ssh_client.go`](../../Colab/internal/colabcli/ssh_client.go) |

### 4.3.3. Traitement des rejets, rejeu et normalisation déterministe des codes de sortie

La plateforme ne comportant aucun courtier de messages asynchrone, il n'existe **aucune DLQ (*Dead-Letter Queue*) technique de broker** : chaque rejet est traité de façon synchrone ou persisté de manière structurée dans `history/jobs.jsonl` (`status="failed"|"canceled"`, `error_code` canonique, journaux bornés `256 KiB`) pour rejeu explicite par l'opérateur (ou reprise `--resume` sur checkpoint).

[À_VALIDER: Opérations / SRE | Absence de courtier de messages et de DLQ dédiée assumée en régime mono-poste local, la journalisation history/jobs.jsonl et les 16 codes error_code canoniques assurant le triage et le rejeu manuel]

La séparation entre **rejets techniques**, **rejets métiers/usage** et **verdicts cryptographiques critiques (`Sev1`)** est appliquée par deux couches déterministes :
1. **Extraction structurée (`ExtractStructuredErrorCode`, [`Cockpit/internal/adapters/exitnorm.go`](../../Cockpit/internal/adapters/exitnorm.go))** : priorité (1) champ JSON `"error_code"` sur `stdout`, puis (2) dernière ligne `[error] code=<CODE>` sur `stderr`.
2. **Normalisation à 5 niveaux (`NormalizeExitCode`, fuzzée par `FuzzNormalizeExitCode` et mutée par `M-PROP-5`)** :
   - **Niveau 1** : succès uniquement si `exitCode == 0 && ctxErr == nil` → `OK`.
   - **Niveau 2 (verdicts sans ambiguïté prioritaires sur une course tardive `ctxErr`)** : `exitCode == 3` → `ERR_VERIFY_FAILED` ; `exitCode == 2` (`GPU`/`Colab`) → `ERR_USAGE` ; `exitCode == 137` + motif OOM explicite → `ERR_PREFLIGHT_RAM`.
   - **Niveau 3** : erreur de contexte (`context.Canceled` → `ERR_CANCELED`, `context.DeadlineExceeded` → `ERR_TIMEOUT`).
   - **Niveau 4** : signaux POSIX sans `ctxErr` (`130`/`143` → `ERR_CANCELED`, `137` hors OOM → `ERR_RUNTIME_IO`).
   - **Niveau 5** : table spécifique par moteur (`CPU/` POSIX `1`/`2`/`4`, `GPU/` et `Colab/` `ARC-07` `4`/`5`) après filtrage des lignes de progression `[worker] phase=`.

| Classe de rejet | Codes `error_code` canoniques (`16` codes) | Codes sortie (`CPU` / `GPU` / `Colab`) | Statut HTTP Cockpit & action attendue |
|---|---|---|---|
| **Verdict cryptographique / intégrité (`Sev1`)** | `ERR_VERIFY_FAILED` | `3` / `3` / `3` | `200` (payload `verified=false`) ou job `failed` · **aucun rejeu automatique** ; investigation immédiate (divergence moteur, oracle, Merkle ou Ed25519) |
| **Rejet métier / usage / consentement / garde FinOps** | `ERR_USAGE`, `ERR_UNMEASURED_RANGE`, `ERR_FORBIDDEN`, `ERR_NOT_FOUND` | `4` / `2` / `2` (ou `4` unmeasured) | `400` / `401` / `403` / `404` / `409` / `413` · correction de paramètre, consentement explicite (`--yes-spend-*`) ou jeton/ticket valide |
| **Rejet pré-vol capacité / environnement** | `ERR_PREFLIGHT_RAM`, `ERR_PREFLIGHT_DISK`, `ERR_BINARY_MISSING`, `ERR_TOOLCHAIN_MISSING` | `4` / `4` / `4` | Job `failed` · réduction mémoire (`-memory-limit` Compact), libération `ext4`/`C:`, build local (`POST /api/v1/build/{target}`) |
| **Rejet technique cloud / quota / saturation / timeout** | `ERR_AUTH_COLAB`, `ERR_QUOTA_COLAB`, `ERR_QUEUE_FULL`, `ERR_RUNTIME_IO`, `ERR_TIMEOUT`, `ERR_CANCELED` | `1`/`2`/`130` / `4`/`5` / `4`/`5` | `429` (`ERR_QUEUE_FULL`), `503` ou job `failed`/`canceled` · repli `--fallback-tier`, ré-authentification ADC, reprise `--resume` ou relance manuelle |

---

## 4.4. Cinématiques détaillées des parcours critiques et modes dégradés

**Synthèse exécutive.** Les trois diagrammes de séquence ci-dessous modélisent les parcours critiques de la plateforme en incluant explicitement les embranchements d'erreur (`alt` / `else`), les compensations `D-08` / `SessionLease` et les statuts normalisés.

### 4.4.1. Parcours 1 — Orchestration locale `FibCockpit`, streaming SSE et modes dégradés

```mermaid
sequenceDiagram
    participant UI as "SPA FibCockpit (BigInt)"
    participant API as "API & Middleware (127.0.0.1)"
    participant SCH as "CockpitScheduler (4 verrous)"
    participant ADP as "Adapters & wsl_supervisor.py"
    participant ENG as "Moteurs CPU/GPU (Boîte noire)"
    participant STO as "Artifacts (6 os.Root) & Store (jobs.jsonl)"

    UI->>API: POST /api/v1/plan (X-Cockpit-Token, JSON <= 1 MiB)
    API-->>UI: 200 PlanResponseDTO (Q128 exact, 0 CU)

    UI->>API: POST /api/v1/jobs (N, targets, X-Cockpit-Token)
    API->>API: Host loopback + CrossOriginProtection + ValidateCreateJobRequest
    alt Requête invalide ou file FIFO pleine (> 32)
        API-->>UI: 400 ERR_USAGE ou 429 ERR_QUEUE_FULL
    else Job accepté
        API->>SCH: SubmitCompute(req)
        SCH-->>API: JobDTO (status=queued)
        API-->>UI: 202 Accepted (job_id)
        SCH->>SCH: Acquire engineBuildMu.RLock -> heavyLocalSem -> gpuLocalSem
        SCH->>ADP: RunProcess(ProcessModeWSLSupervised / Local)
        ADP->>ENG: exec direct sans shell + BuildSanitizedEnv
        loop Exécution active
            ENG-->>ADP: stderr [worker] phase=... step=s/t
            ADP-->>API: SSEHub.PublishProgress (throttle >= 200 ms, <= 5 Hz)
            API-->>UI: SSE event target.progress (id monotone)
        end
        alt Annulation utilisateur (POST /jobs/{id}/cancel) ou CTRL_CLOSE_EVENT
            ADP->>ENG: Fermeture stdin EOF -> SIGTERM pgid -> SIGKILL (5s+3s) / Job Object
            ADP->>STO: Purge spill D-08 (safe_cleanup / PurgeSpillDir)
            ADP-->>SCH: ExitCode normalisé -> ERR_CANCELED
            SCH->>STO: Record(job canceled, O_APPEND + fsync)
            API-->>UI: SSE event job.updated (status=canceled)
        else Échec pré-vol RAM/Disque ou intégrité (exit 3)
            ENG-->>ADP: JSON error_code / [error] code=... (exit 4 ou exit 3)
            ADP->>ADP: ExtractStructuredErrorCode + NormalizeExitCode (5 tiers)
            ADP->>STO: Purge spill D-08 (0 o résiduel)
            SCH->>STO: Record(job failed, ERR_PREFLIGHT_* ou ERR_VERIFY_FAILED)
            API-->>UI: SSE event job.updated (status=failed)
        else Succès nominal
            ENG-->>ADP: TitanCert v1.2 scellé (<= 6 KiB)
            ADP->>STO: WriteCert atomique 0600 dans certsRoot
            SCH->>STO: Record(job completed, O_APPEND + fsync)
            API-->>UI: SSE event job.updated (status=completed)
        end
        SCH->>SCH: Release verrous en ordre inverse
    end
```

### 4.4.2. Parcours 2 — Session IPC JSONL v4 `Commit-Then-Challenge` (`GPU/`) et publication binaire

```mermaid
sequenceDiagram
    participant ORCH as "GPU/internal/protocol (Go)"
    participant WRK as "Worker natif fibtitan-cuda/cpu (--stdio-v4)"
    participant ORA as "GPU/internal/oracle & fibc"
    participant FS as "Stockage local (ext4 / SlabFile)"

    ORCH->>ORCH: validateWorkerBinary (liste blanche SEC-EXEC-01)
    ORCH->>WRK: stdin INIT (protocol_version=4, targets, sequence, merkle_chunk, <= 4096 o)
    loop Calcul & progression
        WRK-->>ORCH: stdout PROGRESS (phase, step, total_steps, elapsed_ms)
    end
    alt Erreur fatale worker ou ligne > 4096 o
        WRK-->>ORCH: stdout ERROR (message) ou EOF/ErrLineTooLong
        ORCH->>WRK: killAndWait + suppression .fibc.tmp/.lucc.tmp
        ORCH-->>ORCH: Retour ErrWorkerError / ErrLineTooLong (ARC-07 exit 4)
    else Engagement résultat
        WRK-->>ORCH: stdout COMMIT_ITEM (bitlen, sha256, low/top_limbs, sci, merkle_root)
        ORCH->>ORA: ExactBitlen + FastDoublingMod2Pow64W + Binet 832b + sci61
        alt Engagement incohérent
            ORCH->>WRK: killAndWait + nettoyage .tmp
            ORCH-->>ORCH: ErrProtocolViolation (ARC-07 exit 3)
        else Engagement valide
            ORCH->>ORA: DrawChallengePrimes (16..32 premiers 63b CSPRNG hors 42 ForbiddenPrimes)
            ORCH->>WRK: stdin CHALLENGE_ITEM (primes[])
            WRK-->>ORCH: stdout PROOF_ITEM (residues[], lucas_residues[])
            ORCH->>ORA: Vérification résidus + identité de Pell (si lucas/pair)
            alt Résidu ou identité de Pell invalide
                ORCH->>WRK: killAndWait + nettoyage .tmp
                ORCH-->>ORCH: ErrChallengeMismatch (ARC-07 exit 3)
            else Preuve acceptée
                WRK->>FS: Purge 100 % dalles OOC (PUNCH_HOLE + unlink, D-08)
                WRK-->>ORCH: stdout DONE (items_completed, peak_disk_bytes, ram_peak_bytes)
                ORCH->>ORA: SealCert + VerifyCertCore (TitanCert v1.1/v1.2)
                opt format == "bin" (opt-in)
                    ORCH->>FS: verifyCommittedFIBCFile en RAM O(1) + os.Rename atomique
                end
            end
        end
    end
```

### 4.4.3. Parcours 3 — Débordement cloud opt-in `FibColab` (`cross-verify` Colab/SSH) et compensation

```mermaid
sequenceDiagram
    participant OP as "Opérateur / FibCockpit"
    participant CLB as "FibColab Orchestrator & Budget"
    participant TR as "Transport (WSLClient / SSHClient)"
    participant REM as "remote_agent.py (VM distante)"
    participant LOC as "Vérification locale (CompareCerts)"

    OP->>CLB: fibcolab cross-verify N (--provider colab|ssh, --max-cu/--max-usd)
    CLB->>CLB: Vérification consentement (--yes-spend-*) + budget.Check / CheckBudgetUSD
    alt Consentement absent, tier non mesuré ou budget dépassé
        CLB-->>OP: Rejet fail-closed 0 CU / 0 USD (ARC-07 exit 2, ERR_USAGE / ERR_UNMEASURED_RANGE)
    else Budget approuvé
        CLB->>TR: NewSession (fallback décroissant H100->G4->A100->L4->T4->none si 503 Colab)
        CLB->>CLB: Enregistrement atomique verrouillé dans leases.json (Flock/lockfile, 0600 + fsync)
        CLB->>TR: Upload binaires cross-compilés + write_secret Ed25519 -> /dev/shm/fibcolab-id (dir_fd+O_NOFOLLOW 0600)
        TR->>REM: op="exec" fibcalc / fibtitan --cert-out (sans shell, killpg, sentinelles 7F3A + Nonce)
        alt Échec exécution distante, timeout ou SIGINT
            REM-->>TR: RC != 0 ou coupure transport
            CLB->>CLB: defer SessionLease.Release() (sous-contextes < 30s : purge<=8s, log<=5s, stop>=15s)
            CLB->>TR: op="purge" (shred_file /dev/shm + rmtree work_dir)
            CLB->>TR: StopSession (Colab backoff 1s/3s/7s ; SSH purge + retrait lease)
            CLB-->>OP: Exit normalized ARC-07 (4/5) + teardown_notice si SSH
        else Certificats distants signés Ed25519
            REM-->>TR: download_stream TitanCert (<= 6 KiB, plafond 64 MiB)
            CLB->>CLB: defer SessionLease.Release() (shred /dev/shm + D-08 + StopSession)
            CLB->>LOC: Vérification Ed25519 + VerifyCertCore + CompareCerts (CPU vs GPU/local)
            alt Divergence cryptographique détectée
                LOC-->>OP: ARC-07 exit 3 (ERR_VERIFY_FAILED)
            else Parité confirmée
                LOC-->>OP: ARC-07 exit 0 (REMOTE_DUAL_ENGINE_AGREEMENT ou LOCAL_FIBC_VERIFIED_END_TO_END) + teardown_notice si SSH
            end
        end
    end
```

---
*Chapitre lié* : modèle de persistance, confinement `*os.Root` et cycle de vie `D-08` dans [`05-donnees.md`](05-donnees.md).
