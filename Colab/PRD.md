# PRD — `FibColab` (`Colab/`) : Orchestrateur Externe Google Colab à la Demande Fondé sur `CPU/` et `GPU/`

| Métadonnée | Valeur normative |
|---|---|
| **Titre** | Product & Engineering Requirements Document (PRD) — `FibColab` (`Colab/`) |
| **Version & Date** | **`1.2`** · `2026-12-23` (révision : intégration complète de la pile crypto `CPU/` post-`12c6080` et de l'audit réel de `google-colab-cli v0.8.1` dans WSL2, voir [§8](#8-historique-des-révisions--points-à-sonder)) |
| **Statut** | **Implémenté et vérifié (`C0`–`C3`)** — portes `0 CU` Windows + WSL2 `100 %` PASS & validation réelle 3 voies `F(10B)` (`0,07 CU` total) · Plan détaillé : [`PLAN.md`](PLAN.md) |
| **Emplacement & Module Go** | `Colab/` · `module github.com/agbruneau/Fib/Colab` (`go 1.26.1`, **`0` dépendance tierce Go**, **`0` `go.sum`**, **`0` `unsafe`**, **`0` `//nolint`** en production) |
| **Moteurs pilotés (boîte noire)** | [`../CPU/`](../CPU/README.md) (**FibCalc** / `fibcalc`) et [`../GPU/`](../GPU/README.md) (**FibTitan** / `fibtitan`, `fibtitan-cpu`, `fibtitan-cuda`) |
| **Transport distant** | `google-colab-cli v0.8.1` dans WSL2/Linux (résolution zéro-shell de `colab`, typiquement `$HOME/.local/bin/colab` ; version via `colab version` ; `--auth=adc` ; état isolé `--config` + registre local persistant `leases.json`) via `colab ssh` (retry `--force` sur `HTTP 429`) et repli `colab exec --timeout 0` |
| **Contrat d'isolation** | **`0` modification de code de production dans `CPU/` et `GPU/`**, **`0` import Go croisé** (`CPU` ↔ `Colab` ↔ `GPU`, verrouillé dans `neighborModulePrefixes`), préservation intégrale des gardes `0 CU` (`TestRepoInvariants/ZeroCUAndNoColab` dans [`../CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go) et `TestZeroCULocalPaths` dans [`../GPU/internal/invariants_test.go`](../GPU/internal/invariants_test.go)) |
| **Politique budgétaire & disque** | **`0 CU` par défaut et dans `100 %` des tests automatisés** ; allocation VM strictement opt-in (`--yes-spend-cu` + plafond `--max-cu`) ; `0` montage Google Drive (`fuse.drivefs` banni) ; purge distante intégrale `D-08` avant `colab stop` garantie |
| **Discipline épistémique** | **`[VÉRIFIÉ]`** : code source actuel de `CPU/`, `GPU/` et `google-colab-cli v0.8.1` inspecté dans WSL2 · **`[MESURÉ]`** : mesures empiriques consignées dans [`../GPU/README.md`](../GPU/README.md), [`../README.md`](../README.md) et sonde lecture seule `0 CU` WSL2 · **`[À SONDER]`** : capacité réelle de la VM Colab attribuée au runtime (modèle GPU, `nvcc`, `/tmp`, débit E/S, support `io_uring`) |

---

## 1. Objectif, Positionnement Architectural & Périmètre

### 1.1 Problème résolu et philosophie « moteurs agnostiques, orchestration isolée »

Les deux moteurs du monorepo [`Fib`](../README.md) sont conçus pour s'exécuter à `100 %` hors-ligne à **`0 CU`** et verrouillent cette propriété par test d'invariant (`TestRepoInvariants/ZeroCUAndNoColab` dans [`../CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go) et `TestZeroCULocalPaths` dans [`../GPU/internal/invariants_test.go`](../GPU/internal/invariants_test.go)). Parallèlement, leurs binaires Linux `x86-64` et CUDA sont déjà autonomes (`CGO_ENABLED=0` pour `fibcalc` et `fibtitan`, `--cudart static` et cible `remote-build` `-arch=native` dans [`../GPU/engines/cuda/Makefile`](../GPU/engines/cuda/Makefile), calibration VRAM multi-paliers jusqu'à `96 Gio` dans [`../GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go), et pile cryptographique unifiée `TitanCert v1/v1.1` + Merkle RFC 6962 + Ed25519 + `CompareCerts` partagée octet par octet entre `CPU/` et `GPU/`).

Créer un troisième moteur arithmétique dédié à Google Colab dupliquerait inutilement la FFT/NTT, le CRT de Garner et l'oracle cryptographique. **`Colab/` (`FibColab`) adopte l'approche inverse** : un orchestrateur mince, isolé dans son propre module Go à la racine du dépôt, qui déploie et exécute **à la demande** les binaires de `CPU/` et `GPU/` sur une session Google Colab éphémère ou contrôlée, puis rapatrie uniquement des résultats compacts et vérifiables (`<= 8 Kio` par défaut) avant de libérer immédiatement la VM.

```mermaid
flowchart LR
    subgraph HOST["Poste local (Windows 11 / WSL2 — 0 CU hors run opt-in)"]
        FC["CLI fibcolab (Colab/cmd/fibcolab)"]
        CPUB["Cross-build linux/amd64 + natif hôte : fibcalc (CPU/)"]
        GPUB["Cross-build linux/amd64 + natif hôte : fibtitan + engines.tar.gz (GPU/)"]
        VER["Vérification locale native : fibtitan verify & fibcalc -verify -compare-cert"]
        CCLI["WSL2 zéro-shell : colab --auth=adc --config /tmp/fc.json + leases.json"]
    end

    subgraph VM["VM Google Colab éphémère (Linux x86-64 + GPU NVIDIA)"]
        RPROBE["Sonde pré-vol VM : fibtitan doctor/plan, nvcc, make, objdump, ldd, /tmp, io_uring"]
        NBUILD["Build natif worker : make -C engines/cuda remote-build (-arch=native)"]
        RRUN["Exécution supervisée : fibtitan (GPU/CPU) et/ou fibcalc (CPU) --merkle-chunk 16M"]
        SHM["Graine Ed25519 32 o : /dev/shm/fibcolab-<run>/ (0700 / 0600 direct, jamais upload)"]
        TMP["Spill & .fibc opt-in : /tmp/fibcolab-<run>/ (purgé avant stop)"]
    end

    FC --> CPUB
    FC --> GPUB
    FC --> CCLI
    CCLI -->|"ssh (--force) / exec --timeout 0 + upload"| RPROBE --> NBUILD --> RRUN
    RRUN --- SHM
    RRUN --- TMP
    RRUN -->|"JSON stats + sci + TitanCert v1.1 (<= 8 Kio)"| FC --> VER
```

### 1.2 Pertinence par échelle, contraintes physiques Colab & référence `F(10B)`

L'orchestrateur encode dès la planification pré-vol les limites matérielles et réseau d'une VM Colab afin de ne jamais gaspiller de Compute Units (CU) sur un calcul perdant ou voué à l'échec :

| Domaine d'indice $N$ | Comportement local (`RTX 5080 16 Go`, `0 CU`) `[MESURÉ]` | Comportement sur Google Colab (`A100 80 Go` / `L4` / `G4`) | Politique `fibcolab` normative |
|---|---|---|---|
| **`F(0)..F(100B)`** *(dont **`F(10B)`**)* | `<= 16 s` (`0` spill en RAM locale `51 Gio` WSL2 ; `F(10B)` : `2,05 s` GPU / `9,02 s` CPU) | Cold boot + build `25–60 s` domine le temps de calcul. Attention `F(10B)` côté `CPU/` : `EstimateMemoryUsage(10B) ≈ 15,8 Gio` (RSS `14,37 Gio`) $\implies$ **exclu sur `T4` standard (`12,7 Gio` RAM)**, nominal sur **`L4` (`52 Gio`)**, `A100` ou `--high-mem`. | **Déconseillé en performance pure** (avertissement pré-vol) ; nominal pour **certification croisée 3 voies `Colab` × `Local GPU` × `Local CPU`** ou depuis un hôte local sans GPU NVIDIA. |
| **`F(100B)..F(500B)`** | `R3` Out-of-Core NVMe (`B_leaf_GPU = 1,50 Gio`, `~2,0–7,4 min`) | **Niche optimale `A100/H100 80 Go`** (`B_leaf_GPU = 8,00 Gio`, `167 Gio` RAM `[MESURÉ]`) : `R2` `0-spill` jusqu'à `F(197,97B)`, puis `100 %` RAM `0-spill` jusqu'à `F(500B)` (`~1,1–1,7 min`, `~0,24–0,37 CU` `[PROJETÉ]`) | **Cible nominale** en mode `--format sci` + `TitanCert v1.1` (`--merkle-chunk 16M`) signé Ed25519 (`0` transfert `.fibc` WAN). |
| **`F(500B)..F(1T)`** | `R3` Profil A `~161,6 Gio` NVMe (`18–28 min`, `0 CU`) | **Conditionnel `[À SONDER]`** : exige `/tmp` libre `>= PeakDisk + 35 Gio` (`~197 Gio` en nominal ou `SB2x2`), débit soutenu `/tmp` `>= 2,0 Go/s` et durée estimée `<= 45 min` | **Autorisé uniquement après sonde pré-vol distante réussie** (`remoteprobe`) ; sinon arrêt immédiat `ExitRuntimeIO = 4` avant calcul lourd (`< 0,15 CU`). |
| **`N >= 2T`** | Profil A `SB2x2` jusqu'à `F(2,42T)` ; Profil B (`SSD >= 1 To`) au-delà | `/tmp` overlay éphémère (`~166–226 Gio` `[MESURÉ]`) insuffisant pour `282,9–350,2 Gio + 35 Gio` et fenêtre proxy SSH bornée à `50/60 min` `[MESURÉ]` | **Rejet pré-vol *fail-closed* immédiat (`ExitRuntimeIO = 4`, `0 CU` allouée)** sauf si l'utilisateur attache explicitement un runtime personnalisé vérifié disposant de `physFree >= PeakDisk + 35 Gio` et d'un budget temps `< 45 min`. |

**Vecteurs canoniques de référence `F(10B)` (`10 000 000 000`, `[MESURÉ]` dans [`../README.md`](../README.md))** :
- `bitlen = 6942419136`, `limbs = 108475299`, taille `.fibc` = `867 802 416` octets (`827,60 Mio` `> 64 Mio` `--max-pull-bytes` : comparaison par `TitanCert v1.1` + `sci P=34`, sans `--pull-fibc`).
- `M1 (2^63 - 25) = 6913710879381407361`, `M2 (2^62 - 57) = 2906778216089848510` (`step_mod_ok = true`, `parent_cassini_ok = true`).
- `fibc_sha256 = 725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217`.
- `boundary_sha256 = 2f7d7597eae91a99b3a04ca1ea6a7dce018025ff6a384722815acf818397ed9d`.
- `merkle_chunk_bytes = 16777216` (`16 MiB`), `merkle_root_sha256 = fa794b84144488d5fb07b5a3443aa8677c52f54eb70bc10ad5d8d61ef40dd52d`.
- `sci` : `P=7` `1.413521e+2089876402` · `P=15` `1.41352122961470e+2089876402` · `P=34` `1.413521229614702456409615186418409e+2089876402`.

**Mur réseau WAN sur `.fibc` (`[MESURÉ]` / `[DÉRIVÉ]`)** : au débit WAN mesuré de `~4,2 Mo/s` (référence `GPU/PRD.md` §6.4, voir [`../GPU/README.md`](../GPU/README.md)), rapatrier une trame `.fibc` de `F(500B)` (`40,41 Gio`) immobiliserait la VM payante pendant plusieurs heures. Par conséquent, **`fibcolab` n'exporte ni ne télécharge aucun fichier `.fibc` par défaut** : la parité cryptographique s'établit en streaming mémoire via `TitanCert v1.1` (`--merkle-chunk 16M`) + `CompareCerts`, l'option `--remote-fibc-verify` valide `.fibc` **à l'intérieur de la VM** avant purge, et le téléchargement `.fibc` opt-in (`--pull-fibc`) est plafonné par `--max-pull-bytes` (défaut `64 Mio`).

### 1.3 Non-objectifs explicites

1. **Aucune réécriture algorithmique** : `Colab/` ne contient aucun code de calcul de Fibonacci (ni FFT, ni NTT, ni `math/big`).
2. **Aucun support TPU** : les TPU Google Colab sont orientés algèbre linéaire flottante basse précision (`bf16`/`fp16`/`int8`) et sont impropres à la NTT modulaire exacte `3×64` bits ; `--tpu` est rejeté dès le parseur CLI (`ExitUsage = 2`).
3. **Aucun usage de Google Drive (`/content/drive`)** : lent, soumis aux quotas et incompatible avec `O_DIRECT` / `fallocate(PUNCH_HOLE)` (déjà banni par `IsUnsafeSpillPath` dans [`../GPU/internal/sysinfo/probe.go`](../GPU/internal/sysinfo/probe.go)).
4. **Aucune modification de code de production dans `CPU/` ou `GPU/`** : les deux moteurs restent 100 % autonomes ; seul l'ajout de `"github.com/agbruneau/Fib/Colab"` dans `neighborModulePrefixes` de leurs tests d'invariants renforce la frontière d'isolation.
5. **Report explicite de `--with-gmp` hors `C0–C3`** : compiler `fibcalc -tags gmp` sur la VM Colab nécessiterait d'embarquer Go `>= 1.26.1` ainsi que les sources et dépendances tierces de `CPU/` sur la VM. Les algorithmes `fast`, `matrix`, `fft` et `all` s'exécutent en binaire statique `CGO_ENABLED=0` dès `C0–C3` ; `--with-gmp` est différé à une itération ultérieure.

---

## 2. Modes d'Exécution Fondés sur `CPU/` et `GPU/`

`FibColab` exploite conjointement les deux moteurs du dépôt selon trois modes complémentaires :

### 2.1 Mode `gpu` — Exécution grande échelle via `GPU/` (`fibtitan` + `fibtitan-cuda` / `fibtitan-cpu`)

- Déploie l'orchestrateur `fibtitan` (compilé localement pour `linux/amd64`) et compile sur la VM le worker natif `fibtitan-cuda` (avec `-arch=native` adapté au GPU réellement attribué) ou `fibtitan-cpu` si `--gpu none`.
- Exploite automatiquement la calibration VRAM native de `CalibrateGPULeafLimbs` ([`../GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go) `[VÉRIFIÉ]`) :
  - `<= 20 Gio` (`T4 16 Go`) : `B_leaf_GPU = 1,50 Gio` (`3 · 2^26` limbes),
  - `<= 28 Gio` (`L4 24 Go`) : `B_leaf_GPU = 2,50 Gio` (`5 · 2^26` limbes, `R2` `0-spill` jusqu'à `F(61,87B)`),
  - `<= 48 Gio` (`A100 40 Go`) : `B_leaf_GPU = 4,00 Gio` (`2^29` limbes, `R2` `0-spill` jusqu'à `F(98,98B)`),
  - `<= 88 Gio` (`A100/H100 80 Go`) : `B_leaf_GPU = 8,00 Gio` (`2^30` limbes, `R2` `0-spill` jusqu'à `F(197,97B)`),
  - `> 88 Gio` (`G4 96 Go`) : `B_leaf_GPU = 10,00 Gio` (`5 · 2^28` limbes, `R2` `0-spill` jusqu'à `F(247,46B)`).
- Exécute `fibtitan calc <N> --engine <cuda|cpu|auto> --format sci -p <P> --merkle-chunk <M> --challenge-primes <K> --worker-dir <root>/build --spill-dir /tmp/fibcolab-<run>/spill --cert-out /dev/shm/fibcolab-<run>/gpu.cert.json --sign-key /dev/shm/fibcolab-<run>/ed25519.seed --timeout <T> --json` :
  - `--timeout` est toujours explicite (le défaut `fibtitan` vaut `120m` `[VÉRIFIÉ]`, incompatible avec le plafond proxy `50m`).
  - `--merkle-chunk` est toujours explicite (défaut `16M` côté `fibcolab` quand un certificat est émis, car `fibtitan calc --cert-out` laisse `MerkleChunkBytes = 0` par défaut dans [`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go) `[VÉRIFIÉ]`).
- **Clé Ed25519 éphémère générée localement** (`crypto/ed25519` + `crypto/rand` dans `fibcolab`) : seule la graine brute de `32 o` (format accepté par `parseEd25519PrivateKey` dans [`../GPU/internal/oracle/ed25519.go`](../GPU/internal/oracle/ed25519.go) `[VÉRIFIÉ]`) est créée **directement en mode `0600`** dans `/dev/shm/fibcolab-<run>/` (dossier `0700`, création atomique via `os.open(..., 0o600)` / `umask 077` sur le canal `ssh`/`exec`, **jamais** via `colab upload` qui crée un fichier `0644` provoquant `ErrInsecureKeyPermissions` et une fenêtre TOCTOU `[VÉRIFIÉ]`). La clé publique locale (`32` octets bruts ou `64` hex, format exigé par `parseEd25519PublicKey` dans [`../GPU/internal/oracle/ed25519.go`](../GPU/internal/oracle/ed25519.go) `[VÉRIFIÉ]`, ni PEM ni OpenSSH) reste sur le poste local et n'est **jamais** lue depuis le certificat distant.
- Rapatrie le rapport JSON et `TitanCert v1.1` (`<= 4 Kio` ; ne jamais hacher le fichier `.json` brut téléchargé par `colab download` car l'API Jupyter Contents le ré-sérialise via `json.dumps(..., indent=2)` `[VÉRIFIÉ]`), puis exécute **localement** le binaire natif hôte (`fibtitan` Linux ou `fibtitan.exe` Windows via `internal/bundle`) : `fibtitan verify <cert.json> --verify-pubkey <local.pub> --require-ed25519`. Statut attendu : `CERT_CONSISTENT_NOT_E2E_PROOF` ([`../GPU/internal/cli/verify.go`](../GPU/internal/cli/verify.go) `[VÉRIFIÉ]`) : cohérence mathématique du certificat (`ExactBitlen` 128 bits, Binet 832 bits, résidus, racine Merkle) et liaison à la session, **pas** une preuve de bout en bout de $F(N)$.

### 2.2 Mode `cpu` — Laboratoire algorithmique haute mémoire & attestation via `CPU/` (`fibcalc`)

- Compile localement `fibcalc` en binaire statique `linux/amd64` (`CGO_ENABLED=0`, `-pgo=auto` avec `../CPU/cmd/fibcalc/default.pgo`) pour exécuter `fast`, `matrix`, `fft` ou `all` sur une VM haute mémoire (`52 Gio` `L4`, `83,5`/`167 Gio` `A100` `[MESURÉ]`, ou `--high-mem` sur CPU/T4/A100 `[VÉRIFIÉ]` dans `google-colab-cli 0.8.1`). `--with-gmp` est explicitement différé hors `C0–C3` (§1.3).
- **Pile cryptographique `CPU/` exploitée (`TitanCert v1.1` à `0 o` `.fibc` disque)** : depuis le commit `12c6080`, `fibcalc` supporte nativement `-cert-out`, `-merkle-chunk`, `-challenge-primes`, `-sign-key`, `-verify`, `-verify-pubkey`, `-require-ed25519` et `-compare-cert` ([`../CPU/internal/config/crypto.go`](../CPU/internal/config/crypto.go), [`../CPU/internal/cli/cert.go`](../CPU/internal/cli/cert.go), [`../CPU/internal/oracle/oracle.go`](../CPU/internal/oracle/oracle.go), [`../CPU/internal/oracle/ed25519.go`](../CPU/internal/oracle/ed25519.go), [`../CPU/internal/oracle/compare.go`](../CPU/internal/oracle/compare.go) `[VÉRIFIÉ]`). `run --mode cpu` émet donc un `TitanCert v1.1` signé Ed25519 (incluant `fibc_sha256` et `merkle_root_sha256` calculés en streaming mémoire sans écrire de `.fibc`) et le re-vérifie localement via le binaire natif hôte `fibcalc -verify <cert.json> -verify-pubkey <local.pub> -require-ed25519` (ou `fibtitan verify`).
- **Commande distante nominale** : `fibcalc -n <N_dec> -algo <fast|matrix|fft|all> -format sci -precision <P> -cert-out /dev/shm/fibcolab-<run>/cpu.cert.json -merkle-chunk <M> -challenge-primes <K> -sign-key /dev/shm/fibcolab-<run>/ed25519.seed -timeout <T> [-memory-limit <int>[K|M|G|T]] -machine -q`.
- **Contrats CLI `fibcalc` obligatoires `[VÉRIFIÉ]`** :
  - `-n <N_dec>` : `parseStrictDecimalUint64` ([`../CPU/internal/config/config.go`](../CPU/internal/config/config.go)) refuse tout suffixe (`1B`) ou underscore (`1_000_000`) ; `fibcolab` transmet toujours l'entier décimal pur (`strconv.FormatUint`).
  - `-timeout <T>` explicite : le défaut `fibcalc` vaut `5m` (`DefaultTimeout`, [`../CPU/internal/config/config.go`](../CPU/internal/config/config.go)) et couperait tout calcul long.
  - `-algo` explicite (`fast` par défaut côté `fibcolab`) : le défaut `fibcalc` est `all` (exécute `fast`, `matrix` et `fft` en parallèle et triple le coût).
  - **Ne pas passer `-d`** : dans [`../CPU/internal/app/calculate.go`](../CPU/internal/app/calculate.go), `-q` ou `-format sci` sans `-o` passe par `WriteFormattedOutput` et ignore totalement `-d` ; les métadonnées (durée, pic RAM, empreintes) proviennent du certificat `-cert-out`.
  - **`-memory-limit` strict** : `ParseMemoryLimit` ([`../CPU/internal/fibonacci/memory/budget.go`](../CPU/internal/fibonacci/memory/budget.go)) n'accepte qu'un entier + suffixe d'une lettre optionnel `K|M|G|T` (rejette `kB`, `KiB`, `MiB`, `GiB`, décimaux et espaces). Par ailleurs, [`../CPU/internal/config/validator.go`](../CPU/internal/config/validator.go) sonde déjà `MemAvailable` via `gopsutil` si `-memory-limit` est omis, et `0 < -memory-limit < 48 GiB` bascule le NTT en mode Compact plus lent ([`../CPU/internal/fibonacci/fft.go`](../CPU/internal/fibonacci/fft.go)) — piège sur `L4` (`52 Gio` total si `MemAvailable < 48 Gio`). `fibcolab` formate donc `-memory-limit` en `<entier>M` uniquement lorsqu'un plafond explicite est imposé (ou `< 48G` assumé) et laisse la sonde `gopsutil` native de `fibcalc` gérer les VM `>= 48 Gio` en mode nominal.
  - **Seuil RAM `F(10B)`** : `EstimateMemoryUsage(10B) ≈ 15,8 Gio` (RSS mesuré `14,37 Gio`) $\implies$ rejet pré-vol sur `T4` standard (`12,7 Gio` RAM) ; nominal sur `L4` (`52 Gio`), `A100` (`83,5`/`167 Gio`) ou `--high-mem`.
- **Domaine conseillé** : `N <= 100B` par défaut (`[À SONDER]` au-delà sur `8–12` vCPU Colab) ; au-delà, `fibcolab plan` exige `--allow-unmeasured`.

### 2.3 Mode `cross-verify` — Certification croisée `CPU/` × `GPU/` (zéro `.fibc` disque par défaut + opt-in `.fibc` E2E)

C'est la synergie principale réunissant `CPU/` et `GPU/` sur une même VM Colab haute mémoire :

1. **Indépendance algorithmique totale** : `CPU/` calcule $F(N)$ en Go pur (FFT de Fermat Schönhage-Strassen / NTT `5-smooth` CPU) tandis que `GPU/` calcule $F(N)$ en C++20/CUDA (NTT `15-smooth` Bailey 4-Step + CRT Garner 192 bits sur GPU + oracle `16..32` premiers 63 bits).
2. **Voie par défaut (`0 o` de `.fibc` sur disque dans `/tmp`) — Parité cryptographique `TitanCert v1.1` + `CompareCerts`** :
   - **Parité Merkle obligatoire** : `fibcalc -cert-out` active `-merkle-chunk 16M` par défaut ([`../CPU/internal/config/crypto.go`](../CPU/internal/config/crypto.go)) tandis que `fibtitan calc --cert-out` laisse `MerkleChunkBytes = 0` par défaut ([`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go)). Sans alignement explicite, `CompareCerts` ([`../CPU/internal/oracle/compare.go`](../CPU/internal/oracle/compare.go)) échoue en code `3`. `fibcolab` transmet donc **toujours le même `--merkle-chunk`** (défaut `16M`) et le même `--challenge-primes` (défaut `32`) aux deux moteurs.
   - Passe `CPU` : `fibcalc -n <N_dec> -algo fast -format sci -precision 34 -cert-out /dev/shm/fibcolab-<run>/cpu.cert.json -merkle-chunk <M> -challenge-primes <K> -sign-key /dev/shm/fibcolab-<run>/ed25519.seed -timeout <T> -q -machine` produit `cpu.cert.json` (`fibc_sha256` et `merkle_root_sha256` calculés en streaming mémoire à `0 o` disque).
   - Passe `GPU` : `fibtitan calc <N> --engine <cuda|auto> --format sci -p 34 --merkle-chunk <M> --challenge-primes <K> --worker-dir <root>/build --spill-dir /tmp/fibcolab-<run>/spill --cert-out /dev/shm/fibcolab-<run>/gpu.cert.json --sign-key /dev/shm/fibcolab-<run>/ed25519.seed --timeout <T> --json` (`--engine auto` requis pour `N <= 50M`, régime `inproc`).
   - Purge immédiate de `ed25519.seed`, rapatriement des deux `TitanCert v1.1` (`<= 8 Kio`), puis vérifications **locales** via les binaires natifs hôte :
     - signatures Ed25519 et cohérence interne des deux certificats (`--verify-pubkey <local.pub> --require-ed25519`),
     - **`fibcalc -verify <cpu.cert.json> -compare-cert <gpu.cert.json>`** prouvant l'identité exacte de `n`, `bitlen`, `limbs`, `fibc_sha256`, `merkle_chunk_bytes`, `merkle_root_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `M1`/`M2`, `parent_cassini_ok`, `step_mod_ok` et `sci` (`P = 34`) $\implies$ statut `"REMOTE_DUAL_ENGINE_AGREEMENT"`.
3. **Voie opt-in (`--remote-fibc-verify`) — Validation binaire `.fibc` de bout en bout intra-VM**, toujours en **deux passes séquentielles** (jamais simultanées) pour borner le pic disque à `1,00 × S_FIBC(N)` ; admissible si $S_{\text{FIBC}}(N) + \text{PeakDisk}_{\text{GPU}}(N) + 35\text{ Gio} \le \text{DiskFree}(\texttt{/tmp})$ :
   - Passe `CPU` : `fibcalc -n <N_dec> -algo fast -format bin -o /tmp/fibcolab-<run>/cpu.fibc -cert-out /dev/shm/fibcolab-<run>/cpu.cert.json -merkle-chunk <M> -challenge-primes <K> -sign-key /dev/shm/fibcolab-<run>/ed25519.seed -timeout <T> -q -machine` produit la trame `"FIBC"` v1 ([`../CPU/internal/fibc/format.go`](../CPU/internal/fibc/format.go)).
   - Vérification croisée en une passe : `fibtitan verify /tmp/fibcolab-<run>/cpu.fibc --merkle-chunk <M> --merkle-root <cpu_merkle_root> --challenge-primes <K> --json` ([`../GPU/internal/fibc/fibc.go`](../GPU/internal/fibc/fibc.go), [`../GPU/internal/fibc/merkle.go`](../GPU/internal/fibc/merkle.go)) relit la trame de `CPU/` en $O(1)$ RAM et atteste **`VERIFIED_END_TO_END`** ainsi que la racine Merkle RFC 6962.
   - `sha256sum` (argv direct) consigne l'empreinte de `cpu.fibc`, puis `unlink`.
   - Passe `GPU` : `fibtitan calc <N> --engine <cuda|auto> -o /tmp/fibcolab-<run>/gpu.fibc --merkle-chunk <M> --challenge-primes <K> --cert-out /dev/shm/fibcolab-<run>/gpu.cert.json --sign-key /dev/shm/fibcolab-<run>/ed25519.seed --timeout <T> --json` (sans `--format` : `-o *.fibc` implique `bin`, alors que `-o` combiné à `--format sci` est rejeté en `ExitUsage = 2` par `finalizeAndValidateCommand` dans [`../GPU/internal/cli/parse.go`](../GPU/internal/cli/parse.go) `[VÉRIFIÉ]`).
   - Assertion `SHA-256(cpu.fibc) == SHA-256(gpu.fibc)`, purge de `gpu.fibc` et `/dev/shm`, rapatriement des certificats (`<= 8 Kio`) et contrôle local `CompareCerts` + Ed25519.

---

## 3. Exigences Fonctionnelles & Garde-Fous de Sécurité / Budget

### 3.1 Exigences fonctionnelles (`EF-COL-01` à `EF-COL-10`)

| ID | Exigence | Contrat vérifiable |
|---|---|---|
| **`EF-COL-01`** | **Vérification d'authentification & solde à `0 CU` (`auth-check`)** | Résoudre `colab` sans shell (`SEC-COL-03`), vérifier sa version via `colab version` (jamais `--version`, qui échoue en `RC=2` sur `v0.8.1`), invoquer `colab --auth=<mode> whoami`, `colab --auth=<mode> sessions` et `colab --auth=<mode> usage` (`0 CU`, solde et taux CU) sans allouer de VM ; diagnostiquer l'absence des 4 scopes ADC requis (`openid`, `cloud-platform`, `userinfo.email`, `colaboratory`) avec la commande `gcloud auth application-default login` exacte. |
| **`EF-COL-02`** | **Planification pré-vol hors-ligne (`plan`)** | Simuler à **`0 CU`** (sans contacter Colab) l'admissibilité, le palier `B_leaf_GPU`, le régime `R0..R3`, le budget `/tmp` et RAM (`CPU/` vs `GPU/`, dont le seuil `F(10B)` `~15,8 Gio` sur `T4`), la durée estimée et la consommation CU projetée pour un profil cible (`--gpu-profile T4\|L4\|A100-40\|A100-80\|H100-80\|G4-96\|CPU`). |
| **`EF-COL-03`** | **Sonde matérielle distante réelle (`probe`)** | Source de vérité : **`fibtitan doctor --json` et `fibtitan plan <N> --spill-dir /tmp/fibcolab-<run>/spill --json` exécutés sur la VM** (même logique de sonde, de calibration `B_leaf_GPU`, de lecture `/proc/mounts` `spill_fs` et de rejet *fail-closed* que le moteur ; `0` réimplémentation divergente). `fibcolab` y ajoute exactement ce que `fibtitan` ne sonde pas : versions et présence de **`nvcc`, `g++`, `make`, `objdump` (`binutils`), `ldd`, `nproc`, `bash`** (tous requis par les recettes `$(BIN)` de [`../GPU/engines/cuda/Makefile`](../GPU/engines/cuda/Makefile) et [`../GPU/engines/cpu/Makefile`](../GPU/engines/cpu/Makefile)), drapeaux CPU `avx2`/`bmi2` (`-march=x86-64-v3`), présence et taille de `/dev/shm`, type FS `stat -f -c %T /tmp`, test effectif `io_uring_setup` + `fallocate(PUNCH_HOLE)`. |
| **`EF-COL-04`** | **Compatibilité toolchain & architecture GPU (cas limite `T4` `sm_75`)** | Compiler `fibtitan-cuda` via `make -C <root>/engines/cuda remote-build` (`CUDA_ARCH_FLAGS="-arch=native"`, binaire produit dans `<root>/build/` car `BUILD_DIR := ../../build` `[VÉRIFIÉ]`). **Risque toolchain `[À SONDER]`** : le Makefile compile avec `-Werror all-warnings` et privilégie `/usr/local/cuda-13.0` ; un `nvcc` 12.x de Colab peut émettre des avertissements absents en 13.0 et faire échouer le build : échec traité en `ExitRuntimeIO = 4` avec journal `nvcc` rapatrié (ou repli `--engine cpu` si `--fallback-cpu`), sans modifier `GPU/`. Après **tout** build distant, exécuter un auto-test de parité court (`fibtitan calc 1M --engine cuda --format sci -p 34 --json` vs `--engine inproc`, égalité `sci` `P = 34`) ; obligatoire aussi si `compute_cap < 8.0` (`T4`, hors des `6` entrées `-gencode` statiques de [`../GPU/engines/cuda/Makefile`](../GPU/engines/cuda/Makefile)). Échec : `ExitVerifyFail = 3` ou repli `--engine cpu` si `--fallback-cpu`. |
| **`EF-COL-05`** | **Exécution supervisée `run --mode gpu\|cpu`** | Déployer les binaires requis (cache de session indexé par `SHA-256` des binaires/sources), exécuter `fibtitan` (`gpu`) ou `fibcalc` (`cpu`) avec `--merkle-chunk`, `TitanCert v1.1` et signature Ed25519 éphémère (`0600` en `/dev/shm`), streamer la progression sur `stderr`, rapatrier le rapport structuré sur `stdout` (`--json`), re-vérifier localement avec le binaire natif hôte et sauvegarder `--cert-out` / `--report-out` atomiquement. |
| **`EF-COL-06`** | **Certification croisée `cross-verify` (`CPU` × `GPU`)** | Orchestrer `fibcalc` et `fibtitan` sur la même VM avec le même `--merkle-chunk` (défaut `16M`) et `--challenge-primes` (défaut `32`), valider l'égalité cryptographique complète (`fibc_sha256`, `merkle_root_sha256`, `boundary_sha256`, `M1`/`M2`, `Cassini`, `sci` `P = 34`) via `TitanCert v1.1` + `fibcalc -compare-cert` à `0 o` `.fibc` disque par défaut ; si `--remote-fibc-verify`, exécuter en sus les deux passes `.fibc` séquentielles à pic disque `1,00 × S(N)` (`fibtitan verify --merkle-chunk <M> --merkle-root <root>` + `SHA-256` identique + purge). |
| **`EF-COL-07`** | **Gestion explicite de sessions réutilisables (`session`)** | Permettre `session up` (amortissant le build sur plusieurs runs interactifs avec bail `--ttl <= 50m` et option `--high-mem`), `session status`, `session url` (pour inspecter la VM dans le navigateur sans allouer une seconde VM) et `session stop`. |
| **`EF-COL-08`** | **Transport `google-colab-cli v0.8.1` (`colab ssh` $\to$ `colab exec` & contrats `contents.py`)** | 1. Canal principal `colab ssh -s <name> -- <argv...>` (`</dev/null`, échoue `RC=2` si session inexistante, ne crée jamais de VM) ; sur `HTTP 429` (connexions concurrentes / `sshd` zombies), tenter d'abord `colab ssh --force` avant de basculer sur `colab exec`.<br>2. Repli `colab exec -s <name> --timeout 0 --env FIBCOLAB_SPEC_B64=...` (`--timeout 0` **obligatoire** car le défaut `v0.8.1` est `30.0 s` sans sortie) exécutant `embedded/remote_agent.py` via `subprocess.run(argv, check=False)` (`0` interpolation shell).<br>3. Filtrer les bannières `[colab] ...` injectées sur `stdout` par `auto_update` et encadrer la charge JSON de `remote_agent.py` par un marqueur sentinelle dédié.<br>4. `colab upload` (`contents.py`) ne fait ni `mkdir -p` ni `chmod` : créer les dossiers avant et appliquer `chmod +x` après ; ne **jamais** utiliser `colab upload` pour la graine Ed25519 (création directe en `0600` dans `/dev/shm`, `SEC-COL-06`).<br>5. `colab download` ré-sérialise les fichiers `.json` (`json.dumps(..., indent=2)`) : ne jamais calculer de `SHA-256` brut sur un `.json` téléchargé via `colab download` ; vérifier le transcript canonique `TitanCert` après désérialisation.<br>6. Supporter `colab new --high-mem` (forme haute RAM sur CPU/T4/A100, ignoré sur L4). |
| **`EF-COL-09`** | **Reprise sur checkpoint intra-session uniquement (`--checkpoint`)** | Passer `--checkpoint-dir /tmp/fibcolab-<run>/ckpt` à `fibtitan` pour survivre à une coupure SSH ou à `colab restart-kernel` (reprise par `--resume` sur la **même** VM). Pas de synchronisation vers le poste : un checkpoint `R3` (`2 × state_*.fibc` au demi-indice, `≈ 1,00 × S_FIBC(N)`) dépasse toujours `--max-pull-bytes` dans le domaine `R3` et le mur WAN le rend inutilisable. Perte assumée et documentée en cas de préemption VM. |
| **`EF-COL-10`** | **Traçabilité & export notebook optionnel (`--export-notebook`)** | Permettre l'export du journal de session via `colab log -s <name> -o <path.ipynb|.jsonl>` avant `colab stop`, ainsi que le notebook compagnon autonome [`notebooks/fibcolab_ondemand.ipynb`](notebooks/fibcolab_ondemand.ipynb). |

### 3.2 Garde-fous budgétaires et sécurité (`SEC-COL-01` à `SEC-COL-07`)

1. **`SEC-COL-01` — Double verrou anti-dépense accidentelle (`--yes-spend-cu` + `--max-cu`)** :
   - Aucune commande ne peut appeler `colab new` ou `colab run` sans `--yes-spend-cu`.
   - Avant toute allocation, `budget.Check` calcule le pire cas `EstimatedMaxCU = BurnRateCUHour(gpu) * (TimeoutHours + ProvisionOverheadHours)` (`ProvisionOverhead = 1m` conservateur) et refuse l'allocation (`ExitUsage = 2`, `0 CU` dépensée) si `EstimatedMaxCU > MaxCU` (défaut **`--max-cu 10.0`**).
   - **`--timeout` par défaut dérivé du plan** : `T = clamp(2 × EstimatedRun + BuildOverhead, T_min, 50m)` avec plancher **`T_min = 2m`** pour `probe` et les petits indices (`EstimatedRun <= 30s`), **`T_min = 3m`** pour les runs courts, et plafond dur `50m`. Conséquences vérifiées :
     - `probe` sur `A100` (`13,10 CU/h`) : `T = 2m` + `1m` provision = `0,655 CU <= 10,0 CU` (passe largement par défaut).
     - Runs de calcul sur `A100` (`13,10 CU/h`) : le plafond par défaut `--max-cu 10.0` couvre jusqu'à `~44 min` d'exécution (`13,10 × 45/60 = 9,825 CU <= 10,0 CU`), incluant la niche nominale `F(100B)..F(500B)` sans surcharge manuelle.
     - Fumée `C3` sur `L4` (`3,09 CU/h`, avec repli `--fallback-tier` vers `T4` en cas de `HTTP 503`) : surcharge volontairement serrée `--fallback-tier --timeout 4m --max-cu 0.35` (`3,09 × 5/60 = 0,2575 CU <= 0,35 CU` au pire cas ; mesuré `0,03–0,04 CU` en réel `[MESURÉ]`), propre au script `Colab/scripts/remote_smoke_optin.sh`.
   - **Consultation du solde à `0 CU`** : `colab --auth=<mode> usage` (`v0.8.1`, lecture seule `0 CU`) expose le solde courant, le taux horaire actif et le nombre d'assignations actives.
   - **Barème versionné** dans `internal/budget` : `L4` `3,09 CU/h` et `A100` `13,10 CU/h` `[MESURÉ]` ([`../GPU/README.md`](../GPU/README.md)) ; `T4`, `G4`, `H100` et CPU `[À SONDER]` : tant qu'un taux n'est pas mesuré, `fibcolab` refuse l'allocation sauf `--burn-rate <CU/h>` explicite.
   - En cas de `HTTP 400` / `503` sur le GPU demandé (quota/disponibilité Colab), **ne jamais basculer silencieusement vers un GPU plus coûteux** : `fibcolab` valide strictement `--gpu ∈ {none, T4, L4, G4, A100, H100}` par liste blanche avant d'appeler `colab` (défense en profondeur s'ajoutant au rejet `RC=2` introduit dans `google-colab-cli 0.8.1` `[VÉRIFIÉ]`). Un repli vers un GPU moins coûteux (`H100 -> A100 -> L4 -> T4 -> none`) n'a lieu que si `--fallback-tier` est explicitement activé.
2. **`SEC-COL-02` — Arrêt VM inconditionnel (`Teardown Guarantee`) & Réconciliation par `leases.json`** :
   - Toute session créée par `run`, `cross-verify` ou `probe` est protégée par un `SessionLease` Go qui exécute `colab --auth=<mode> --config <cfg> stop -s <session_or_endpoint>` dans un `defer` doté d'un `context.Background()` indépendant (`timeout = 30s`), ainsi que sur réception de `SIGINT`/`SIGTERM`, panique ou erreur de build/vérification.
   - Si `colab stop` échoue au premier essai (erreur réseau transitoire), effectuer `3` tentatives avec backoff (`1s`, `3s`, `7s`) et journaliser un avertissement critique affichant la commande exacte `colab --auth=adc stop -s <endpoint>` en cas d'échec persistant.
   - **Réconciliation réelle des orphelins (`google-colab-cli v0.8.1` `[VÉRIFIÉ]`)** : le serveur Google Colab **ne stocke pas** le nom local (`fc-*`). Avec un `--config /tmp/fibcolab-<id>.json` isolé par run, toute session orpheline apparaît dans `colab sessions` sous la forme `[?] <endpoint> | Hardware: ... | Shape: ... | Variant: ...` (jamais préfixée `fc-`), et `colab stop --all` ignore les entrées `[?]`, tandis que `colab stop -s <endpoint>` arrête effectivement l'orphelin côté serveur. Par conséquent, `fibcolab` maintient un **registre local persistant des baux** (`~/.config/fibcolab/leases.json`, mode `0600`, surchargeable via `--lease-file`) dans lequel chaque `endpoint` créé est enregistré atomiquement dès le retour de `colab new` et purgé après `colab stop`. Au démarrage, `fibcolab` recoupe `colab sessions` (`0 CU`) avec `leases.json` par `endpoint`, signale les orphelins qui lui appartiennent (sans jamais toucher aux sessions externes `[?]` inconnues) et les libère sur `fibcolab stop --orphans` via `colab stop -s <endpoint>`.
3. **`SEC-COL-03` — Exécution directe zéro shell (`SEC-EXEC-01` étendu à WSL & Colab)** :
   - Côté hôte Windows : invoquer `exec.CommandContext(ctx, "wsl.exe", "-e", colabBin, ...)` avec un tableau `argv` strict (**zéro** `sh -c`, **zéro** `bash -lc`, **zéro** PowerShell `Invoke-Expression`). Comme `wsl.exe -e` ne charge pas le `PATH` de connexion (`~/.local/bin` absent, et `sh -c "command -v colab"` retourne `NOT_FOUND` sur WSL Ubuntu `[VÉRIFIÉ]`), `colabBin` est résolu **100 % sans shell** :
     1. Variable d'environnement `FIBCOLAB_COLAB_BIN` si définie (vérifiée via `wsl.exe -e /usr/bin/test -x <path>`),
     2. Sinon `wsl.exe -e /usr/bin/printenv HOME` suivi de sondes directes `wsl.exe -e /usr/bin/test -x` sur `[$HOME/.local/bin/colab, /usr/local/bin/colab, /usr/bin/colab]`.
   - Côté VM Colab : passer tous les chemins et drapeaux sous forme de vecteur `argv` (`colab ssh -s <name> -- /content/fibcolab/bin/fibtitan calc ...`) ou de charge JSON via `--env FIBCOLAB_SPEC_B64=...` décodée par `subprocess.run(spec["argv"], check=False)` dans `remote_agent.py` (`0` `!cmd`, `0` `%%bash` dynamique).
   - Valider `--session` contre `^[a-z0-9][a-z0-9-]{1,30}$`.
4. **`SEC-COL-04` — Interdiction de Google Drive & Purge distante `D-08`** :
   - Le répertoire `--spill-dir` distant est toujours créé sous `/tmp/fibcolab-<run_id>/spill` (`0700`) après double vérification : `stat -f -c %T /tmp` ne retourne ni `vfat`/`msdos` ni `fuse`/`fuseblk`, **et** `/proc/mounts` (déjà inspecté par `fibtitan doctor` $\to$ `spill_fs` dans [`../GPU/internal/sysinfo/probe_unix.go`](../GPU/internal/sysinfo/probe_unix.go) `[VÉRIFIÉ]`) ne signale ni `fuse.drivefs` ni chemin rejeté par `IsUnsafeSpillPath`.
   - Avant `colab stop` (ou avant de rendre la main sur `--keep-session`), `fibcolab` supprime `/tmp/fibcolab-<run_id>` et `/dev/shm/fibcolab-<run_id>` et vérifie `0` octet résiduel.
5. **`SEC-COL-05` — Garde d'expiration proxy (`50/60 min`)** :
   - `--timeout` est dérivé du plan (`SEC-COL-01`) et plafonné en dur à `50m` pour une exécution synchrone unique, afin de garder `10 min` de marge pour la vérification, le rapatriement et `colab stop` avant l'expiration du proxy à `60 min` `[MESURÉ]`.
6. **`SEC-COL-06` — Clé Ed25519 éphémère (`0600` direct) et honnêteté du modèle de menace** :
   - La graine Ed25519 (`32 o`) est générée **localement** pour un seul run, écrite **directement en mode `0600`** dans `/dev/shm/fibcolab-<run_id>/ed25519.seed` (dossier `0700`, `os.open(..., 0o600)` ou `umask 077` via `ssh`/`exec`, jamais via `colab upload`), puis supprimée dès la fin du calcul (`shred -u` si disponible, sinon `unlink` ; `tmpfs` n'écrit pas sur disque). La clé publique locale transmise à `--verify-pubkey <local.pub>` est encodée en `32` octets bruts (ou `64` hex).
   - **Modèle de menace** : la VM Colab est un environnement tiers ; la signature lie le certificat à la session ouverte par `fibcolab`, elle ne prouve rien contre une VM malveillante. L'objectif réaliste est de **détecter les erreurs accidentelles** (défaut matériel GPU/RAM, bogue d'un moteur, build `nvcc` divergent), ce que la double exécution indépendante `CPU/` × `GPU/` couvre.
   - Le rapport JSON distingue explicitement le statut de preuve (du plus fort au plus faible) :
     - `"LOCAL_FIBC_VERIFIED_END_TO_END"` : trame `.fibc` rapatriée (`--pull-fibc`, `S_FIBC(N) <= --max-pull-bytes`) et re-vérifiée **localement** par `fibtitan verify` avec un tirage CSPRNG local frais de `16..32` premiers de 63 bits. Seul statut indépendant de la VM.
     - `"REMOTE_DUAL_ENGINE_AGREEMENT"` : sur la VM, `fibcalc` et `fibtitan` (implémentations indépendantes) produisent des attestations `TitanCert v1.1` concordantes (`fibcalc -verify cpu.cert.json -compare-cert gpu.cert.json` $\implies$ `CERT_COMPARE: MATCH` sur `fibc_sha256`, `merkle_root_sha256`, `boundary_sha256`, `M1`/`M2`, `Cassini`, `sci P=34`, signées Ed25519 et re-vérifiées localement avec `<local.pub>`) ; si `--remote-fibc-verify` est activé, inclut en sus `VERIFIED_END_TO_END` + égalité `SHA-256` des trames `"FIBC"` v1 sur la VM.
     - `"REMOTE_CERT_CONSISTENT"` : correspond au statut `CERT_CONSISTENT_NOT_E2E_PROOF` de `fibtitan verify` / `fibcalc -verify` sur `.cert.json` + signature valide avec la clé publique locale ; pas de preuve de bout en bout de $F(N)$.
7. **`SEC-COL-07` — Non-intrusion dans `CPU/` et `GPU/`** :
   - Aucun fichier (production ni `*_test.go`) de `CPU/` ni de `GPU/` n'importe `github.com/agbruneau/Fib/Colab` (verrouillé via `neighborModulePrefixes` dans [`../CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go) et [`../GPU/internal/invariants_test.go`](../GPU/internal/invariants_test.go)).
   - Aucun test unitaire ou porte qualité (`scripts/check.ps1`, `scripts/check.sh`, CI `colab-gate`) de `Colab/` n'invoque le réseau ni ne consomme la moindre fraction de CU.

---

## 4. Architecture Logicielle de `Colab/`

### 4.1 Choix technologique

- **Orchestrateur en Go `1.26.1` (`0` dépendance tierce, `0` `go.sum`, `0` `unsafe`)** : homogénéité totale avec `CPU/` et `GPU/`, typage fort des contrats JSON (`TitanCert`, rapports `fibtitan plan/doctor/calc`), gestion native des contextes/signaux/timeouts pour garantir `colab stop`, et portabilité directe Windows + Linux/WSL2.
- **Runner distant Python stdlib embarqué (`//go:embed`)** : un unique fichier Python stdlib (`<= 140` lignes, Python 3.10+ déjà présent sur tout kernel Colab) utilisé pour la sonde atomique (`remoteprobe`), l'écriture sécurisée `0600` de la graine Ed25519 en `/dev/shm` et le canal de repli `colab exec --timeout 0` (`EF-COL-08`), validé localement par `python3 -m py_compile`.

### 4.2 Arborescence cible de `C:\Github\Fib\Colab\`

```text
Colab/
├── PRD.md                            # Présent document de spécification (v1.2)
├── PLAN.md                           # Plan d'implémentation détaillé C0–C3 et validation 3 voies F(10B)
├── README.md                         # Guide rapide d'utilisation et prérequis ADC
├── Makefile                          # Cibles POSIX/WSL : build, build-win, test, lint, vulncheck, check, clean
├── go.mod                            # module github.com/agbruneau/Fib/Colab (go 1.26.1, 0 dépendance)
├── .gitignore                        # build/, /coverage.*, coverage.out, *.exe, *.test, *.out, *.tmp, *.key, *.pem, *.seed, *.pub, *.fibc, *.cert.json
├── .golangci.yml                     # Configuration golangci-lint v2 stricte alignée sur CPU/ et GPU/
├── cmd/
│   └── fibcolab/
│       └── main.go                   # Point d'entrée CLI, signaux OS et os.Exit(ARC-07)
├── internal/
│   ├── cli/                          # Parseur manuel sans flag global, sous-commandes et rendu texte/JSON
│   ├── orchestrator/                 # Workflows auth-check, plan, probe, run, cross-verify, session, stop
│   ├── colabcli/                     # Interface colabcli.Client + implémentation WSL/Linux v0.8.1 + leases.json + FakeClient
│   │   └── embedded/
│   │       └── remote_agent.py       # Sonde VM, écriture 0600 /dev/shm & exécuteur argv encadré pour colab exec
│   ├── bundle/                       # Cross-build linux/amd64 + build natif hôte (runtime.GOOS) + archive déterministe engines.tar.gz
│   ├── budget/                       # Feuille pure #1 : barème CU, validation --max-cu, dérivation timeout & garde proxy 50m
│   ├── remoteprobe/                  # Feuille pure #2 : modèle VM, vérification /tmp, compute_cap, vecteurs dorés & faisabilité N
│   ├── report/                       # Feuille pure #3 : schéma JSON (uint64 string), niveaux de preuve et synthèse CPU x GPU
│   ├── arch_test.go                  # Verrouillage par bijection du DAG (9 paquets / 10 arêtes / 5 feuilles : 3 pures + 2 I/O)
│   └── invariants_test.go            # 0 dep/go.sum, 0 unsafe, 0 //nolint, 0 import CPU/GPU, SEC-EXEC-01, UTF-8/LF, PS 5.1, MarkdownLinksValid, 0 CU
├── scripts/
│   ├── check.ps1                     # Porte qualité Windows PowerShell 5.1 (7-bit ASCII, StrictMode, 0 CU)
│   ├── check.sh                      # Porte qualité Linux/WSL2 (ensure_go_toolchain, -race, lint, couverture > 90 %, govulncheck, py_compile, 0 CU)
│   ├── tools.env                     # golangci-lint@v2.15.0, govulncheck@v1.7.0 (synchro 3 voies CPU/ + GPU/ + Colab/)
│   └── remote_smoke_optin.sh         # Test E2E réel opt-in (L4 --fallback-tier, --timeout 4m --max-cu 0.35, refusé sans FIBCOLAB_LIVE_CU=1)
└── notebooks/
    └── fibcolab_ondemand.ipynb       # Notebook compagnon autonome (nbformat 4.5, cellules # @title, 0 Drive, purge D-08)
```

### 4.3 Graphe Clean Architecture verrouillé (`arch_test.go`)

`go list github.com/agbruneau/Fib/Colab/...` expose exactement **`9` paquets** (`8` paquets applicatifs ci-dessous + le paquet de tests racine `internal` portant `arch_test.go` et `invariants_test.go`), **`10` arêtes** internes et **`5` feuilles sans import interne** (`3` feuilles domaine pures `budget`, `remoteprobe`, `report` + `2` feuilles I/O `colabcli`, `bundle`) :

```mermaid
graph TD
    CMD["cmd/fibcolab"]
    CLI["internal/cli"]
    ORCH["internal/orchestrator"]
    CCLI["internal/colabcli (Feuille I/O #1)"]
    BND["internal/bundle (Feuille I/O #2)"]

    BDG["internal/budget (Feuille pure #1)"]
    RPR["internal/remoteprobe (Feuille pure #2)"]
    REP["internal/report (Feuille pure #3)"]

    CMD --> CLI
    CLI --> ORCH
    CLI --> BDG
    CLI --> RPR
    CLI --> REP
    ORCH --> CCLI
    ORCH --> BND
    ORCH --> BDG
    ORCH --> RPR
    ORCH --> REP
```

`internal/colabcli` et `internal/bundle` sont des feuilles I/O sans dépendance interne vers les autres paquets de `Colab/` (le transport renvoie des octets, des sorties structurées et des codes de sortie ; l'interprétation appartient à `orchestrator` et `remoteprobe`). Aucune dépendance circulaire, `0` import externe hors stdlib Go, et `100 %` des appels à `colab` passent par l'interface unique **`colabcli.Client`** injectable dans `orchestrator` pour tester tous les scénarios à `0 CU`.

---

## 5. Protocole de Déploiement des Binaires & Flux d'Exécution Distant

### 5.1 Stratégie de compilation hybride (Cold Start minimal & vérification locale native)

Pour minimiser la durée facturée sur la VM Colab tout en supportant Windows 11 et Linux/WSL2 en local :

1. **Avant `colab new` (`0 CU`, sur le poste local)** :
   - **`bundle.BuildLocalLinuxArtifacts` (`GOOS=linux GOARCH=amd64 CGO_ENABLED=0`)** compile en parallèle les artefacts destinés à la VM Colab :
     - `fibcalc` (si mode `cpu` ou `cross-verify`) : `go build -trimpath -pgo=auto -o <staging>/fibcalc ./cmd/fibcalc` dans `../CPU`.
     - `fibtitan` (si mode `gpu` ou `cross-verify`) : `go build -trimpath -o <staging>/fibtitan ./cmd/fibtitan` dans `../GPU`.
     - `engines.tar.gz` (si mode `gpu` ou `cross-verify`, `~100 Kio`) : archive tar.gz déterministe en mémoire Go (`archive/tar` + `compress/gzip`, timestamps à `0`, `SHA-256` stable, `0` outil externe `tar` requis sous Windows) contenant uniquement `GPU/engines/{common,cpu,cuda}/` (sources `.hpp`/`.cpp`/`.cu`/`.cuh` et `Makefile`s, en excluant `GPU/build/` et `tests/`). L'archive se décompresse sous `<root> = /content/fibcolab/cache/<sha256>/` en reproduisant `engines/` ; les Makefiles écrivent alors dans `<root>/build/` (`BUILD_DIR := ../../build` `[VÉRIFIÉ]`), passé à `fibtitan` via `--worker-dir <root>/build`.
   - **`bundle.BuildLocalHostArtifacts` (`GOOS=runtime.GOOS GOARCH=runtime.GOARCH`)** résout ou compile les binaires **natifs hôte** (`fibtitan` / `fibcalc`, suffixés `.exe` sous Windows 11) pour la re-vérification locale (`fibtitan verify`, `fibcalc -verify -compare-cert`) ainsi que les tests d'intégration `FakeClient` sous `check.ps1` et `check.sh`.
   - Si l'une de ces étapes locales échoue, `fibcolab` échoue immédiatement **avant** d'allouer une VM (`0 CU` consommée).
2. **Après `colab new` (sur la VM Colab)** :
   - Pré-création des dossiers (`/content/fibcolab/cache/<sha256>/`) avant téléversement et `chmod +x` explicite sur les binaires après `colab upload` (`contents.py` ne fait ni `mkdir -p` ni `chmod`). Cache de session par `SHA-256` instantané sur une session réutilisée.
   - Vérification préalable de `make`, `g++`, `objdump`, `ldd`, `nproc`, `bash` (et `nvcc` en mode GPU) + drapeaux `avx2` et `bmi2` (`-march=x86-64-v3`) : abandon `ExitRuntimeIO = 4` avant build si un outil ou drapeau manque.
   - Compilation native ciblée uniquement sur l'architecture GPU présente :
     - Si GPU NVIDIA détecté : `make -C <root>/engines/cuda remote-build` (`-arch=native` pour le code device, `-O3 -march=x86-64-v3 -mno-avx512f` pour le code hôte ; `1` seule architecture native au lieu des `6` entrées `-gencode` — `5` SASS `sm_80..sm_120` + `1` PTX `compute_120` — de [`../GPU/engines/cuda/Makefile`](../GPU/engines/cuda/Makefile)). Durée de build `[À SONDER]` sur les `8–12` vCPU Colab.
     - Si mode sans GPU (`--gpu none` ou `--engine cpu` / `--fallback-cpu`) : `make -C <root>/engines/cpu release`.

### 5.2 Séquence nominale d'un run `cross-verify` (`CPU` × `GPU`)

```mermaid
sequenceDiagram
    participant U as Utilisateur / Agent
    participant FC as fibcolab (Local)
    participant COL as colab CLI v0.8.1 (WSL2 --auth=adc)
    participant VM as VM Colab (GPU)

    U->>FC: fibcolab cross-verify 10B --gpu L4 --merkle-chunk 16M --yes-spend-cu
    FC->>FC: 1. Validation args, budget.Check (<= 10.0 CU défaut), N < 2T & réconciliation leases.json (0 CU)
    FC->>FC: 2. Cross-build linux/amd64 + verifiers natifs hôte + engines.tar.gz (0 CU)
    FC->>COL: 3. colab --auth=adc --config /tmp/fc.json new -s fc-run --gpu L4
    COL->>VM: Provisionne VM L4 (retourne endpoint)
    Note over FC,VM: SessionLease actif + endpoint écrit dans leases.json : defer colab stop garanti
    FC->>VM: 4. Sonde pré-vol (fibtitan doctor/plan, nvcc, make, objdump, ldd, nproc, /tmp != fuse)
    FC->>VM: 5. Upload fibcalc + fibtitan + engines.tar.gz -> build fibtitan-cuda (-arch=native) + auto-test 1M
    FC->>VM: 6. Création directe 0600 de ed25519.seed (32 o) dans /dev/shm/fibcolab-<run>/ (0700)
    FC->>VM: 7. Passe CPU : fibcalc -n 10000000000 -algo fast -format sci -precision 34 -merkle-chunk 16M -challenge-primes 32 -cert-out .../cpu.cert.json -sign-key .../ed25519.seed -timeout T -q -machine
    FC->>VM: 8. Passe GPU : fibtitan calc 10B --engine cuda --format sci -p 34 --merkle-chunk 16M --challenge-primes 32 --cert-out .../gpu.cert.json --sign-key .../ed25519.seed --timeout T --json
    Note over FC,VM: Si --remote-fibc-verify : passes séquentielles .fibc + fibtitan verify --merkle-chunk 16M + SHA-256 == puis unlink
    FC->>VM: 9. Purge immédiate /dev/shm (shred/unlink) & /tmp (D-08 : 0 o résiduel)
    VM-->>FC: 10. Rapports JSON + cpu.cert.json + gpu.cert.json (<= 8 Kio)
    FC->>COL: 11. colab --auth=adc --config /tmp/fc.json stop -s <endpoint> (retiré de leases.json)
    FC->>FC: 12. Vérif locale native : fibtitan verify & fibcalc -verify cpu.cert.json -compare-cert gpu.cert.json (--verify-pubkey local.pub --require-ed25519)
    FC-->>U: 13. Rapport final JSON (status = REMOTE_DUAL_ENGINE_AGREEMENT, exit 0)
```

---

## 6. Spécification CLI de `fibcolab` & Codes de Sortie (`ARC-07`)

### 6.1 Sous-commandes

| Sous-commande | Coût CU | Description |
|---|---|---|
| `fibcolab auth-check [--auth adc\|oauth2] [--lease-file <path>] [--json]` | **`0 CU`** | Résout `colab` sans shell, contrôle `colab version`, valide l'identité/scopes via `colab whoami`, relève le solde CU via `colab usage` (`0 CU`) et signale les sessions actives / orphelins connus via `colab sessions` + `leases.json`. |
| `fibcolab plan <N> [--gpu-profile A100-80\|L4\|T4\|H100-80\|G4-96\|A100-40\|CPU] [--mode gpu\|cpu\|cross-verify] [--merkle-chunk <M>] [--json]` | **`0 CU`** | Calcule hors-ligne le dimensionnement exact (`bitlen`, `limbs`, `S_FIBC`), le régime `R0..R3`, `B_leaf_GPU`, le pic RAM/`/tmp` (dont le seuil RAM `CPU/` `F(10B)` sur `T4`), la faisabilité Colab et l'estimation de coût CU. |
| `fibcolab probe --gpu <tier> [-s <session>] [--high-mem] --yes-spend-cu [--max-cu <float>] [--json]` | `~0,05–0,66 CU` selon le palier (ex. `L4` `~0,15 CU`, `A100` `2m+1m` = `0,655 CU` max) | Exécute la sonde matérielle distante (`fibtitan doctor/plan`, `nvcc`, `g++`, `make`, `objdump`, `ldd`, `nproc`, `bash`, `/dev/shm`, `/tmp`, `io_uring`, `PUNCH_HOLE`) et libère la VM (sauf `-s` existante avec `--keep-session`). |
| `fibcolab run <N> [--mode gpu\|cpu] [--gpu <tier>] [--merkle-chunk <M>] --yes-spend-cu [--max-cu <float>] [flags]` | Opt-in borné | Compile, déploie, exécute `fibtitan` (`gpu`) ou `fibcalc` (`cpu`) avec `TitanCert v1.1` signé Ed25519, vérifie le certificat localement via le binaire natif hôte et libère la VM. |
| `fibcolab cross-verify <N> [--gpu <tier>] [--merkle-chunk <M>] [--remote-fibc-verify] --yes-spend-cu [--max-cu <float>] [flags]` | Opt-in borné | Exécute `fibcalc` (`CPU/`) et `fibtitan` (`GPU/`) sur la VM, vérifie leur parité cryptographique complète (`TitanCert v1.1` + `CompareCerts`, et `.fibc` optionnel en VM), rapatrie les attestations signées et libère la VM. |
| `fibcolab session <up\|status\|url\|stop> [-s <session>] [--ttl <dur>] [--high-mem] [flags]` | Opt-in (`up`) / `0 CU` (`status`/`url`/`stop`) | Gère explicitement une session réutilisable bornée par `--ttl` (`<= 50m`) et suivie dans `leases.json`. |
| `fibcolab stop [-s <session\|endpoint> \| --orphans \| --all] [--lease-file <path>]` | **`0 CU`** | Coupe-circuit immédiat libérant une session/endpoint précis, les orphelins connus de `leases.json` via `colab stop -s <endpoint>`, ou toutes les sessions visibles. |
| `fibcolab version` / `fibcolab help` | **`0 CU`** | Affiche la version (`0.1.0`) ou le synopsis complet. |

### 6.2 Drapeaux normatifs complets

| Drapeau | Domaine | Défaut | Règle normative |
|---|---|---|---|
| `--mode` | `gpu\|cpu` (`run`) ; `gpu\|cpu\|cross-verify` (`plan`) | `gpu` | Sélectionne le moteur distant (`fibtitan` ou `fibcalc`) ou le mode planifié. |
| `--gpu` | `A100\|L4\|T4\|G4\|H100\|none` | **Aucun** (obligatoire pour `probe`, `run`, `cross-verify`, `session up`) | Liste blanche stricte (défense en profondeur en plus du rejet `RC=2` de `v0.8.1`). Aucun défaut afin qu'un palier coûteux ne soit jamais choisi implicitement. La variante `A100` (`40` ou `80 Go`) provient de la sonde distante. |
| `--gpu-profile` | `T4\|L4\|A100-40\|A100-80\|H100-80\|G4-96\|CPU` | `L4` (`plan`) | Profil matériel simulé hors-ligne par `fibcolab plan` (`0 CU`). |
| `--high-mem` | Booléen | `false` | Passe `--high-mem` à `colab new` (forme haute RAM sur CPU/T4/A100 ; ignoré par Colab sur L4). |
| `--fallback-tier` | Booléen | `false` | Autorise uniquement un repli descendant (`H100 -> A100 -> L4 -> T4 -> none`) sur `HTTP 400/503` à l'allocation. |
| `--fallback-cpu` | Booléen | `false` | Sur une VM déjà allouée, autorise le repli vers `fibtitan-cpu` (`--engine cpu`) si le build `nvcc` (`-Werror all-warnings`) ou l'auto-test CUDA (`sm_75`) échoue. Distinct de `--fallback-tier`. |
| `--auth` | `adc\|oauth2` | `adc` | Mode d'authentification passé avant la sous-commande `colab` (`adc` recommandé pour l'automatisation). |
| `--yes-spend-cu` | Booléen | `false` | **Obligatoire** pour toute opération susceptible d'allouer ou de maintenir une VM Colab. |
| `--max-cu` | Flottant `(0, 50.0]` | `10.0` | Plafond budgétaire pré-vol au-delà duquel la commande refuse de démarrer (`ExitUsage = 2`). Le défaut `10.0` couvre les runs nominaux y compris sur `A100` (`13,10 CU/h`, jusqu'à `~44 min`) ; le script de fumée `C3` `L4` (`remote_smoke_optin.sh`) applique une surcharge serrée explicite `--max-cu 0.35`. |
| `--burn-rate` | Flottant CU/h | Barème `internal/budget` | Obligatoire pour un palier dont le taux n'est pas `[MESURÉ]` (`T4`, `G4`, `H100`, CPU). |
| `--timeout` | Durée Go `(0, 50m]` | Dérivé du plan (`SEC-COL-01` : `2m` `probe`/petits `N`, `3m` courts, max `50m`) | Budget temps global, transmis explicitement à `fibtitan --timeout` et `fibcalc -timeout` (marge `10m` avant coupure proxy `60m`). |
| `--ttl` | Durée Go `(0, 50m]` | `30m` | Durée de vie maximale d'une session réutilisable (`session up` ou `--keep-session`), inscrite dans `leases.json`. |
| `--allow-unmeasured` | Booléen | `false` | Autorise un `N` hors domaine mesuré (ex. `fibcalc` au-delà de `100B`). |
| `-s`, `--session` | `^[a-z0-9][a-z0-9-]{1,30}$` (ou `endpoint` pour `stop`) | Auto `fc-<ts>-<rand4>` | Nom explicite de session passé à `colab -s <name>` (jamais omis). |
| `--keep-session` | Booléen | `false` | Conserve une session nommée ouverte après le run (uniquement si créée via `session up` ou bornée par `--ttl <= 50m`). |
| `--lease-file` | Chemin local | `~/.config/fibcolab/leases.json` | Chemin du registre local persistant des `endpoint` actifs pour le suivi des orphelins (`SEC-COL-02`). |
| `--orphans` / `--all` | Booléens (`stop` uniquement) | `false` | `--orphans` arrête uniquement les sessions `[?] <endpoint>` répertoriées dans `leases.json` ; `--all` arrête toutes les sessions retournées par `colab sessions`. Mutuellement exclusifs avec `-s`. |
| `-p`, `--precision` | Entier `[1, 34]` | `7` (`34` en `cross-verify`) | Précision de la notation scientifique $O(1)$. |
| `--merkle-chunk` | `0` ou puissance de 2 `1M..64M` | `16M` (quand certificat actif) | Taille de bloc de l'arbre de Merkle RFC 6962, propagée **à l'identique** à `fibtitan --merkle-chunk` et `fibcalc -merkle-chunk` pour garantir la parité `CompareCerts`. |
| `--challenge-primes` | Entier `[16, 32]` | `16` (`32` en `cross-verify`) | Nombre de premiers de 63 bits pour les oracles `fibtitan` et `fibcalc`. |
| `--cpu-algo` | `fast\|matrix\|fft\|all` | `fast` | Algorithme `fibcalc` en mode `cpu` ou `cross-verify` (`gmp` / `--with-gmp` explicitement différé hors `C0–C3`). |
| `--checkpoint` | Booléen | `false` | Active le checkpointing intra-session (`--checkpoint-dir /tmp/fibcolab-<run>/ckpt`) sur `fibtitan` (`EF-COL-09`). |
| `--remote-fibc-verify` | Booléen | `false` | En `cross-verify`, active en sus la génération `.fibc` séquentielle en `/tmp` sur la VM + `fibtitan verify --merkle-chunk <M> --merkle-root <root>` + égalité `SHA-256` suivie de purge. |
| `--pull-fibc` | Chemin local `.fibc` | `""` *(désactivé)* | Opt-in : télécharge le `.fibc` distant **uniquement** si `S_FIBC(N) <= --max-pull-bytes`, puis lance `fibtitan verify` localement. |
| `--max-pull-bytes` | Taille octets (`K/M/G`) | `64M` (`64 Mio`) | Garde-fou anti-mur WAN bloquant tout téléchargement `.fibc` excessif avant exécution. |
| `--cert-out` / `--report-out` | Chemin fichier local | `""` | Écriture atomique locale (`.tmp` + `os.Rename`) du `TitanCert v1.1` (schéma JSON natif `TitanCert`) et du rapport JSON complet. |
| `--export-notebook` | Chemin `.ipynb` / `.jsonl` | `""` | Exporte l'historique de la session via `colab log -o` juste avant `colab stop`. |
| `--json` / `-q`, `--quiet` | Booléen | `false` | Sortie JSON structurée sur `stdout` (**`json:",string"` inconditionnel sur tous les champs `uint64` de `internal/report`** ; les fichiers `.cert.json` conservent le schéma natif `TitanCert` requis par `verify`) / silence sur `stderr`. |

### 6.3 Codes de sortie alignés `ARC-07`

| Code | Constante (`internal/cli`) | Déclencheur & Garantie de nettoyage |
|---:|---|---|
| **`0`** | `ExitOK` | Succès complet du calcul, de la vérification locale/croisée et de la purge/arrêt VM. |
| **`2`** | `ExitUsage` | Drapeau/indice invalide, `--tpu` interdit, `--with-gmp` non pris en charge en `C0–C3`, `--yes-spend-cu` manquant, estimation `> --max-cu`, ou `S_FIBC(N) > --max-pull-bytes` (`0 CU` allouée). |
| **`3`** | `ExitVerifyFail` | Divergence `CPU` ≠ `GPU` (`CompareCerts` ou `sci` ou `SHA-256`), échec `fibtitan verify` / `fibcalc -verify` distant ou local, signature Ed25519 invalide, ou échec auto-test CUDA (`colab stop` exécuté avant sortie). |
| **`4`** | `ExitRuntimeIO` | Échec auth/scopes ADC (`401`/`403`), quota GPU indisponible (`400`/`503`), `/tmp` insuffisant (`< PeakDisk + 35 Gio`), RAM insuffisante (`F(10B)` `CPU/` sur `T4`), `N >= 2T` sur Colab standard, outil manquant (`make`/`objdump`/`ldd`), échec build `nvcc`, ou erreur transport WSL/`colab` (`colab stop` exécuté si une session a été ouverte). |
| **`5`** | `ExitTimeout` | Dépassement de `--timeout` ou signal `SIGINT`/`SIGTERM` (`colab stop` exécuté avec contexte de nettoyage dédié `30s` avant sortie). |

### 6.4 Normalisation des codes de sortie distants

`fibcalc` n'utilise **pas** la table `ARC-07` (`ExitErrorTimeout = 2`, `ExitErrorMismatch = 3`, `ExitErrorConfig = 4`, `ExitErrorCanceled = 130` dans [`../CPU/internal/apperrors/errors.go`](../CPU/internal/apperrors/errors.go) `[VÉRIFIÉ]`, et `ExitErrorMismatch = 3` couvre aussi les échecs de `-verify`, `-cert-out` et `-compare-cert` dans [`../CPU/internal/app/crypto.go`](../CPU/internal/app/crypto.go) `[VÉRIFIÉ]`). `fibcolab` normalise tous les codes distants :

| Moteur distant | Code distant | Code `fibcolab` |
|---|---:|---:|
| `fibcalc` | `0` | `0` |
| `fibcalc` | `1` (générique) | `4` |
| `fibcalc` | `2` (timeout) | `5` |
| `fibcalc` | `3` (divergence entre algorithmes ou échec `-verify`/`-cert-out`/`-compare-cert`) | `3` |
| `fibcalc` | `4` (configuration, budget mémoire ou disque) | `4` (les arguments sont validés localement avant envoi ; un `4` distant reflète une ressource VM) |
| `fibcalc` | `130` (annulation) | `5` |
| `fibtitan` | `0`, `2`, `3`, `4`, `5` (`ARC-07`) | identique, sauf `2` distant reclassé `4` (bogue d'orchestration, journal joint) |
| `colab` CLI | non nul (transport, `401`/`403`/`400`/`503`/`404`) | `4` |

---

## 7. Plan d'Implémentation (`C0`–`C3`), Matrice de Tests & Critères d'Acceptation

Le détail atomique par tâche (`T0.1`–`T3.5`), fichiers et commandes de validation figure dans [`PLAN.md`](PLAN.md).

### 7.1 Découpage en 4 jalons incrémentaux

1. **Jalon `C0` — Socle Go `0-dep`, Feuilles Pures, Parseur CLI & Portes Qualité (`0 CU`)**
   - Initialiser `Colab/go.mod` (`module github.com/agbruneau/Fib/Colab`, `go 1.26.1`), `.gitignore` (`/coverage.*`, `*.seed`, `*.pub`, `*.cert.json`), `.golangci.yml`, `Makefile`, `scripts/tools.env`, `scripts/check.ps1` et `scripts/check.sh` (avec `ensure_go_toolchain` pour contourner `/usr/bin/go` `1.22.2` dans WSL2).
   - Implémenter les 3 feuilles pures :
     - `internal/budget` : barèmes CU/h versionnés (`L4 = 3,09`, `A100 = 13,10`), dérivation `--timeout` (`2m` `probe`/petits `N`, `3m` courts, max `50m`), validation `--max-cu` et repli descendant `--fallback-tier`.
     - `internal/remoteprobe` : structures `VMInfo`, parsing `fibtitan doctor` / `fibtitan plan` + sondes complémentaires (`nvcc`, `g++`, `make`, `objdump`, `ldd`, `nproc`, `bash`, `avx2`/`bmi2`, `/dev/shm`, `stat -f /tmp`, `io_uring`, `PUNCH_HOLE`), formule exacte `bitlen` 128 bits (`0` `float64`), réplication `CalibrateGPULeafLimbs` et règles d'admissibilité (`/tmp < PeakDisk + 35 Gio`, `N >= 2T`, seuil RAM `CPU/` `F(10B)` sur `T4`). **Verrouillage CI-safe** : verrouiller `F(0)..F(10T)` par **vecteurs dorés statiques** issus de `GPU/` (`GPU/PRD.md` §2.4, voir [`../GPU/README.md`](../GPU/README.md)), et limiter les appels live `fibtitan plan --json` en test aux indices `inproc` (`N <= 50M` : `0`, `93`, `94`, `1M`, `50M`) afin d'éviter l'échec `exit 4` sur GitHub Actions (`< 197 Gio` libres).
     - `internal/report` : schéma JSON unifié (`json:",string"` inconditionnel sur tous les `uint64`), niveaux de preuve `SEC-COL-06` et comparateur `CPU` × `GPU` (et 3 voies `Colab` × `Local GPU` × `Local CPU`).
   - Implémenter `internal/cli` + `cmd/fibcolab` (`plan`, `version`, `help` dès `C0`), `internal/arch_test.go` (`9` paquets / `10` arêtes / `5` feuilles) et `internal/invariants_test.go` (avec tests négatifs prouvant chaque garde, dont `SEC-EXEC-01` et `0 CU`).
2. **Jalon `C1` — Transport `colabcli` (`v0.8.1`) & Packaging Local `bundle` (`0 CU` en tests)**
   - Implémenter `internal/colabcli` : interface `colabcli.Client`, résolution zéro-shell (`FIBCOLAB_COLAB_BIN`, sinon `/usr/bin/printenv HOME` + `/usr/bin/test -x`), isolation `--config`, registre persistant `leases.json`, filtrage des bannières `[colab] ...`, `Version` (`colab version`), `WhoAmI`, `Usage`, `Sessions`, `NewSession` (`--high-mem`), `StopSession` (`3` tentatives + backoff `1s/3s/7s`), `Upload`, `Download` borné par `io.LimitReader`, `RunSSH` (`</dev/null`, retry `--force` sur `HTTP 429`) et bascule automatique vers `RunExec` (`--timeout 0`, `embedded/remote_agent.py` avec marqueur sentinelle et écriture directe `0600` de la graine Ed25519 en `/dev/shm`).
   - Implémenter `internal/bundle` : cross-compilation `linux/amd64` (`fibcalc` `-pgo=auto`, `fibtitan`), **compilation/résolution native hôte** (`runtime.GOOS`, `.exe` sous Windows 11) pour la re-vérification locale et les tests `FakeClient`, et construction déterministe en mémoire de `engines.tar.gz`.
   - Construire `colabcli.FakeClient` couvrant tous les chemins nominaux et de panne (`401`, `400`, `404` préemption, `429` retry `--force` puis repli `exec`, `[colab] ...` parasite sur `stdout`, erreur réseau sur `stop` avec retry, interruption `SIGINT`, orphelins `[?] <endpoint>`).
3. **Jalon `C2` — Orchestrateur Complet (`auth-check`, `probe`, `run`, `cross-verify`, `session`, `stop`)**
   - Implémenter `internal/orchestrator` : `SessionLease` + `leases.json` (`SEC-COL-02`), normalisation des codes `fibcalc`/`fibtitan` (§6.4), build distant `-arch=native` + auto-test `1M` (`EF-COL-04`), clé Ed25519 `0600` en `/dev/shm` + purge, modes `run --mode gpu`, `run --mode cpu` (avec `TitanCert v1.1` signé), `cross-verify` (`TitanCert v1.1` + `--merkle-chunk 16M` + `CompareCerts` par défaut et `--remote-fibc-verify` opt-in), `session`, `stop`, `--export-notebook`, `--pull-fibc`, et re-vérification locale via les binaires natifs hôte.
   - Test d'intégration local `local_e2e_test.go` (`0 CU`) exécutant les **vrais** binaires natifs `fibcalc` et `fibtitan` via `FakeClient` sur `F(0)`, `F(93)`, `F(94)`, `F(100_000)` : prouve `TitanCert v1.1` Ed25519, `--merkle-chunk 16M`, `CompareCerts` (`MATCH`), `VERIFIED_END_TO_END` et égalité `SHA-256` `.fibc` sous Windows 11 et Linux/WSL2 sans dépenser `1` seul CU.
4. **Jalon `C3` — Notebook Compagnon, Intégration Monorepo & Validation Réelle `F(10B)`**
   - Livrer `Colab/README.md`, [`notebooks/fibcolab_ondemand.ipynb`](notebooks/fibcolab_ondemand.ipynb) et `Colab/scripts/remote_smoke_optin.sh` (verrouillé derrière `FIBCOLAB_LIVE_CU=1`, exécutant `cross-verify 1M --gpu L4 --fallback-tier --merkle-chunk 16M --remote-fibc-verify --timeout 4m --yes-spend-cu --max-cu 0.35` puis vérifiant `0` session résiduelle dans `colab sessions`).
   - Intégration monorepo (`0 CU`) : ajouter `"github.com/agbruneau/Fib/Colab"` dans `neighborModulePrefixes` de [`../CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go) et [`../GPU/internal/invariants_test.go`](../GPU/internal/invariants_test.go) ; étendre la synchro `tools.env` aux `3` modules (`CPU/` + `GPU/` + `Colab/`), [`../Makefile`](../Makefile) (`check-colab`), [`../scripts/check.ps1`](../scripts/check.ps1), [`../scripts/check.sh`](../scripts/check.sh), [`../.gitattributes`](../.gitattributes) (`*.py`, `*.ipynb`) et [`../.github/workflows/ci.yml`](../.github/workflows/ci.yml) (job `colab-gate` sur `ubuntu-latest` + `windows-latest` à `0 CU`).
   - Exécuter la validation réelle opt-in `F(10B)` sur `L4` et consigner le comparatif 3 voies (`Google Colab L4` × `GPU local RTX 5080` × `CPU local fibcalc`) dans [`../README.md`](../README.md) ainsi que les mesures `[À SONDER]` du §8.2.

### 7.2 Matrice de tests obligatoire

| Couche | Vérification exécutée | Coût CU | Seuil d'acceptation |
|---|---|---:|---|
| **Invariants & DAG (`internal/`)** | `TestArchitectureLayering` (`9` paquets / `10` arêtes / `5` feuilles) + `TestRepoInvariants` (`0` dep, `0` `go.sum`, `0` `unsafe`, `0` `//nolint`, `0` import `CPU`/`GPU`, `SEC-EXEC-01`, UTF-8/LF, PS 5.1 7-bit ASCII, `MarkdownLinksValid`, `0 CU`) + tests négatifs prouvant que chaque garde sait échouer | `0 CU` | `100 %` PASS |
| **Tests unitaires & pannes simulées** | `go test -race -shuffle=on -count=1 -covermode=atomic ./...` couvrant `budget`, `remoteprobe` (vecteurs dorés `F(0)..F(10T)` + `fibtitan plan` live `N <= 50M`), `report`, `cli`, `bundle`, `colabcli` (`401`/`400`/`404`/`429`+`--force`/bannières `[colab]`/`leases.json`/retry `stop`), `orchestrator` | `0 CU` | `100 %` PASS, couverture globale **`> 90,0 %`** (`>= 95,0 %` sur `budget` et `remoteprobe`) |
| **Interopérabilité réelle locale sous `FakeClient`** | Exécution réelle des binaires natifs hôte compilés depuis `../CPU` et `../GPU` (`fibcalc[.exe]` et `fibtitan[.exe]`) orchestrés par `orchestrator` sur un répertoire temporaire local : `cross-verify` (`TitanCert v1.1` + `--merkle-chunk 16M` + `CompareCerts`) + `--remote-fibc-verify` + Ed25519 + `fibtitan verify` | `0 CU` | `100 %` PASS (`CERT_COMPARE: MATCH`, `VERIFIED_END_TO_END`, `SHA-256` identique `CPU` == `GPU`, Windows 11 + WSL2) |
| **Qualité statique & sécurité** | `golangci-lint@v2.15.0` (`0` `//nolint` en prod) + `govulncheck@v1.7.0` + `python3 -m py_compile internal/colabcli/embedded/remote_agent.py` + validation JSON de `notebooks/fibcolab_ondemand.ipynb` | `0 CU` | `0` avertissement, `0` vulnérabilité |
| **Non-régression monorepo** | Exécution complète de `scripts/check.{ps1,sh}` (racine + `CPU/` + `GPU/` + `Colab/` + `test-interop`) | `0 CU` | `100 %` PASS (`CPU/` et `GPU/` intacts) |
| **Fumée distante opt-in (`C3`)** | `FIBCOLAB_LIVE_CU=1 bash Colab/scripts/remote_smoke_optin.sh` (`L4 --fallback-tier`, `--timeout 4m --max-cu 0.35`, uniquement sur demande utilisateur avec ADC actif) | `<= 0,35 CU` (`0,03–0,04 CU` `[MESURÉ]`) | `REMOTE_DUAL_ENGINE_AGREEMENT` + `0` session résiduelle dans `colab sessions` |

### 7.3 Critères d'acceptation finaux

- [x] `Colab/scripts/check.ps1` (Windows PowerShell 5.1 : **`91,1 %`** global) et `Colab/scripts/check.sh` (WSL2 Ubuntu : **`91,0 %`** global) passent à `100 %` (code `0`, `-race`, couverture `> 90,0 %` global et `>= 95,0 %` sur `budget` **`98,7 %`** & `remoteprobe` **`99,7 %`**, `0` issue `golangci-lint`, `0` vulnérabilité `govulncheck`, `0` artefact temporaire résiduel).
- [x] `fibcolab plan` reproduit exactement les paliers `CalibrateGPULeafLimbs` de [`../GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go), les vecteurs dorés `F(0)..F(10T)` de `GPU/` (`GPU/PRD.md` §2.4, voir [`../GPU/README.md`](../GPU/README.md)), signale le seuil RAM `CPU/` `F(10B)` sur `T4`, et rejette `N >= 2T` sur profil Colab standard avec le code `4` (`ARC-07`).
- [x] Toute commande susceptible de consommer des CU échoue avec le code `2` sans `--yes-spend-cu` ou au-delà de `--max-cu`, enregistre son `endpoint` (`m-|gpu-|tpu-`) dans `leases.json`, et garantit l'appel à `colab stop` sur succès, erreur, timeout ou signal.
- [x] Le test d'intégration local sous `FakeClient` (Windows 11 + WSL2) prouve de bout en bout que `fibcalc` (`CPU/`) et `fibtitan` (`GPU/`) produisent la même notation scientifique `P = 34`, des `TitanCert v1.1` concordants (`--merkle-chunk 16M`, `CompareCerts: MATCH`, signatures Ed25519 validées avec `<local.pub>`) et la même trame `"FIBC"` v1 (`SHA-256` identique, `VERIFIED_END_TO_END`).
- [x] Les suites de tests et d'invariants de `CPU/`, `GPU/` (`neighborModulePrefixes` étendu) et `Colab/` passent à `100 %` sans aucune régression.
- [x] Les codes de sortie distants de `fibcalc` (incluant `3` pour `-verify`/`-cert-out`/`-compare-cert`) et de `fibtitan` sont normalisés selon §6.4 (test unitaire par code).

---

## 8. Historique des Révisions & Points à Sonder

### 8.1 Historique des révisions

#### 8.1.1 Révision `1.1` (alignement initial sur le code `CPU/` et `GPU/`)

| Point corrigé | Version `1.0` | Version `1.1` et preuve |
|---|---|---|
| Format de clé Ed25519 | Clé générée sur la VM, clé publique lue du rapport distant | Graine `32 o` générée localement ; formats acceptés vérifiés dans `parseEd25519PrivateKey` ; clé publique jamais auto-déclarée |
| Statut de `verify` sur `.cert.json` | « prouve la cohérence mathématique et l'authenticité » | Statut réel `CERT_CONSISTENT_NOT_E2E_PROOF` ; niveaux de preuve renommés et ordonnés ; modèle de menace explicité |
| `fibtitan calc -o` | Combinable implicitement avec `--format sci` | `-o` + `--format sci` est rejeté (`finalizeAndValidateCommand`) ; `-o *.fibc` sans `--format` |
| Timeouts & `-algo` moteurs | Non transmis / implicite | `fibcalc` (`5m`, `all`) et `fibtitan` (`120m`) toujours explicites ; normalisation §6.4 |
| Budget, sonde & chemins build | Constante `30m` / sonde réimplémentée / sans racine | `--timeout` dérivé du plan, `fibtitan doctor`/`plan` source de vérité, `<root>/build/`, passes séquentielles `cross-verify` |

#### 8.1.2 Révision `1.2` (audit complet post-`12c6080` & `google-colab-cli v0.8.1`)

| ID | Point corrigé | Version `1.1` | Version `1.2` et preuve vérifiée |
|---|---|---|---|
| **C1** | Résolution `colab` WSL2 & version | `wsl.exe -e sh -c "command -v colab"` | Résolution `0` shell : `FIBCOLAB_COLAB_BIN`, sinon `/usr/bin/printenv HOME` + `/usr/bin/test -x` (`sh -c` échoue `NOT_FOUND` et viole `SEC-EXEC-01`) ; `colab version` (`--version` échoue `RC=2`) |
| **C2** | Plancher `--timeout`, défaut `--max-cu` & fumée `C3` | Plancher `5m` + défaut `--max-cu 1.0` auto-rejetant `A100` (`1,09 CU > 1,0`) et fumée `L4` (`0,2575 > 0,25`) | Plancher `2m` (`probe`/petits `N`) / `3m` (runs courts), défaut `--max-cu` relevé à `10.0` (couvre les runs `A100` nominaux), surcharge serrée `--fallback-tier --timeout 4m --max-cu 0.35` réservée à la fumée `C3` `L4`, support `colab usage` (`0 CU`) |
| **C3** | Vérification locale & tests sous Windows 11 | `bundle` compilait uniquement `GOOS=linux` | Ajout `BuildLocalHostArtifacts` natif hôte (`runtime.GOOS`, `.exe` sous Windows) pour `fibtitan verify`, `fibcalc -verify -compare-cert` et `FakeClient` |
| **C4** | Test doré `fibtitan plan 1T --json` | Appels live `fibtitan plan 1T` (cassent CI `< 197 Gio` libres) | Vecteurs dorés statiques `F(0)..F(10T)` (`GPU/PRD.md` §2.4, [`../GPU/README.md`](../GPU/README.md)) + tests live `fibtitan plan --json` limités à `N <= 50M` (`inproc`) |
| **C5** | Pile crypto `CPU/` (`12c6080`) & piège Merkle | `CPU/` traité sans `TitanCert` ; défauts Merkle divergents (`16M` vs `0`) | `--merkle-chunk` explicite (défaut `16M`) sur les deux moteurs ; `run --mode cpu` signé `TitanCert v1.1` ; `cross-verify` par `TitanCert` + `CompareCerts` à `0 o` `.fibc` disque par défaut (`--remote-fibc-verify` opt-in) |
| **C6** | Réconciliation orphelins Colab | Supposait le préfixe `fc-` visible sur le serveur | Registre persistant `~/.config/fibcolab/leases.json` (`--lease-file`) des `endpoint` créés + arrêt via `colab stop -s <endpoint>` (le serveur affiche `[?] <endpoint>` et `stop --all` les ignore) |
| **C7** | Contrats `google-colab-cli v0.8.1` | Non documentés (`exec` timeout `30s`, `auto_update`, `upload`/`download`) | `colab exec --timeout 0`, filtrage `[colab] ...` + sentinelle `remote_agent.py`, retry `colab ssh --force` sur `429`, écriture `0600` directe de la graine Ed25519 en `/dev/shm`, pas de hachage sur `.json` téléchargé via `colab download`, support `colab new --high-mem` |
| **M1** | Liens périmés post-`12c6080` | `probe.go` et `run.go` | Corrigés vers [`../GPU/internal/sysinfo/plan.go`](../GPU/internal/sysinfo/plan.go) (`CalibrateGPULeafLimbs`) et [`../GPU/internal/cli/verify.go`](../GPU/internal/cli/verify.go) (`CERT_CONSISTENT_NOT_E2E_PROOF`) |
| **M2** | Décompte DAG & interface transport | `8` paquets / `3` feuilles ; `SessionClient` vs `colabcli.Client` | `9` paquets (`8` applicatifs + `internal`) / `10` arêtes / `5` feuilles sans import interne (`3` pures + `2` I/O) ; unifié sur `colabcli.Client` |
| **M3** | Drapeaux orphelins & `--with-gmp` | Drapeaux absents de §6.2 ; `--with-gmp` non packagé | §6.2 complet (`--merkle-chunk`, `--gpu-profile`, `--high-mem`, `--fallback-cpu`, `--ttl`, `--checkpoint`, `--lease-file`, `--orphans`, `--all`) ; `--with-gmp` différé hors `C0–C3` |
| **M4** | Contrats CLI `fibcalc` | `-d` avec `-q`/`sci`, `-memory-limit` libre, `-n` non précisé | `-n` décimal strict, `-d` retiré, `-memory-limit <int>[K|M|G|T]` strict (attention seuil Compact `< 48 GiB`) |
| **M5–M6** | JSON `uint64` & format `<local.pub>` | Polymorphe `> 2^53 - 1` ; format clé publique omis | `json:",string"` inconditionnel dans `internal/report` (natif conservé pour `.cert.json`) ; `<local.pub>` `32` octets bruts ou `64` hex |
| **M7–M8** | Monorepo, `engines.tar.gz` & `F(10B)` | `coverage.*` non ancré ; `objdump`/`ldd`/`make` non sondés ; `F(10B)` omis | `/coverage.*` + `*.seed`/`*.pub`, `PLAN.md`, `neighborModulePrefixes`, synchro 3 voies `tools.env`, `colab-gate` ; sonde `make`/`objdump`/`ldd`/`nproc`/`bash` ; seuil RAM `F(10B)` sur `T4` + vecteurs canoniques `F(10B)` |
| **m1–m7** | Précisions mineures | Confusions mineures FS/exit/gencode/merkle | `stat -f /tmp` vs `/proc/mounts` ; exit `3` `fibcalc` pour `-verify`/`-cert-out`/`-compare-cert` ; `TestRepoInvariants/ZeroCUAndNoColab` ; lien `finalizeAndValidateCommand` -> `parse.go` ; `6` `-gencode` (`5` SASS + `1` PTX) ; `--merkle-chunk` sur `fibtitan verify` ; `*.py`/`*.ipynb` dans `.gitattributes` |

### 8.2 Points vérifiés (`[MESURÉ]`) sur VM Colab réelle & points résiduels `[À SONDER]`

**Vérifiés localement (`0 CU`, `google-colab-cli v0.8.1` dans WSL2)** :
- Présence ADC actif (`4` scopes requis), `colab version` (`0.8.1`), `colab usage` (`0 CU`), rejet `RC=2` de `--gpu` invalide, support `colab new --high-mem`, comportement `[?] <endpoint>` / `colab stop -s <endpoint>`, défaut `colab exec --timeout 30.0`, ré-sérialisation JSON par `colab download`.

**Mesurés sur VM Google Colab réelle (`[MESURÉ]`, campagne `2026-12-23`, coût total `0,07 CU` : `6 285,56` $\to$ `6 285,49 CU`, `0` session résiduelle)** :
1. **Toolchain & build CUDA `sm_75` (`[MESURÉ]`)** : Ubuntu `24.04`, **`nvcc 13.0.88`**, **`g++ 13.3.0`**, `toolchain_ready=true` (`make`, `g++`, `objdump`, `ldd`, `nproc`, `bash`, `nvcc`). `make -C engines/cuda remote-build` (`-arch=native`, `-Werror all-warnings`) sur **`Tesla T4` (`compute_cap 7.5` / `sm_75`)** réussit avec **`0` warning / `0` erreur**, et l'auto-test `F(1M)` (`cuda` vs `inproc`, `sci P=34`) passe à `100 %` (**PASS**).
2. **Profils matériels VM Colab sondés (`[MESURÉ]`)** :
   - **`T4` standard** (`gpu-t4-s-...`, boot `20,6 s`) : `Tesla T4` (`sm_75`), VRAM `15,00 Gio` (`14,56 Gio` libre), **RAM `12,67 Gio` (`11,64 Gio` dispo)** — confirme que `CPU/fibcalc` `F(10B)` ne passe pas sur `T4` standard — `/tmp` `overlayfs` **`235,58 Gio`** libre, `/dev/shm` **`5,62 Gio`**.
   - **`T4 --high-mem`** (`gpu-t4-hm-...`, boot `13,0 s`) : `Tesla T4` (`sm_75`), VRAM `15,00 Gio` (`14,56 Gio` libre), **RAM `50,99 Gio` (`49,58 Gio` dispo)**, `/tmp` `overlayfs` **`235,58 Gio`** libre, **`/dev/shm` `24,60 Gio`**.
   - **`CPU` (`--gpu none`)** (`m-s-...`, boot `10,2 s`) : RAM `12,67 Gio` (`11,76 Gio` dispo), `/tmp` `overlayfs` **`225,73 Gio`** libre, `/dev/shm` **`5,66 Gio`**.
   - **Capacités système communes** : `avx2=true`, `bmi2=true`, **`io_uring_ok=false`** (bloqué par `seccomp` dans le conteneur Colab), **`punch_hole_ok=true`**.
3. **Disponibilité paliers & format d'`endpoint` (`[MESURÉ]`)** : durant la fenêtre de test, `L4`, `A100`, `G4` et `H100` ont retourné `HTTP 503` sur `/tun/m/assign` $\implies$ le repli automatique **`--fallback-tier`** vers `T4` fonctionne en production. Les préfixes réels d'`endpoint` serveur sont **`m-|gpu-|tpu-`** (`\b(?:m|gpu|tpu)-[a-z0-9-]{6,}\b`), pris en charge par `internal/colabcli/parse.go` et `leases.json`.
4. **Fumée `C3` (`Colab/scripts/remote_smoke_optin.sh`, `[MESURÉ]`)** : commande `--gpu L4 --fallback-tier --merkle-chunk 16M --remote-fibc-verify --timeout 4m --yes-spend-cu --max-cu 0.35` $\implies$ **EXIT 0 (`PASS`, `0,03–0,04 CU`)** sur `T4` (`F(1M)`, `REMOTE_DUAL_ENGINE_AGREEMENT`, `ed25519_verified=true`, `remote_fibc_verified=true`, `compare_cert_exit_code=0`, `remote_purged=true`, `session_stopped=true`, `0` session résiduelle).
5. **Validation cryptographique 3 voies / 4 moteurs `F(10,000,000,000)` (`10B`, `[MESURÉ]`)** — **parité bit-exacte `100 %`** sur `bitlen` (`6942419136`), `limbs` (`108475299`), `M1` (`6913710879381407361`), `M2` (`2906778216089848510`), `fibc_sha256` (`725499fa...4217`), `boundary_sha256` (`2f7d7597...ed9d`), `merkle_root_sha256` (`fa794b84...dd52d`, `16 MiB`) et `sci` (`P=7/15/34`), avec `CERT_COMPARE: MATCH` sur les `3` paires et `ed25519_verified=true` :
   - **Google Colab `T4 --high-mem` — `fibtitan-cuda` (`sm_75`, `R2`, `0` spill)** : **`11,04 s`** (`11 037 ms`, `peak_ram = 1,86 Gio`).
   - **Google Colab `T4 --high-mem` — `fibcalc` (`-algo fast`)** : **`40,61 s`** (`40 611 ms`, `peak_ram = 12,29 Gio`) — run E2E complet `243,1 s` (`4m03s`), **`0,04 CU`**, `0` session résiduelle.
   - **GPU local (`RTX 5080`, `sm_120`, `R2`, `0` spill)** : **`2,03 s`** (`2 032 ms` moteur / `2 249 ms` wall, `peak_ram = 1,87 Gio`, `0 CU`).
   - **CPU local (`Core Ultra 9 275HX`, `fibcalc -algo fast`)** : **`9,54 s`** (`9 538 ms` wall, `0 CU`).

**Points résiduels `[À SONDER]` (hors disponibilité `HTTP 503` de cette fenêtre)** :
1. Variante `A100` attribuée (`40` ou `80 Go`) et RAM hôte réelle des paliers `L4` / `G4` / `H100` (standard vs `--high-mem`).
2. Taux CU/h nominaux de `T4`, `G4`, `H100` et du runtime CPU (le coût observé `0,07 CU` confirme la très faible consommation de `T4`).
3. Débit soutenu `/tmp` sur `F(1T)` (sans `io_uring`, bloqué par `seccomp`).
4. Temps et pic mémoire de `fibcalc` au-delà de `F(100B)` sur VM Colab.
