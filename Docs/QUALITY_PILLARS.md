# Les cinq piliers Well-Architected — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 9** (*Performance Considerations*), **Chapitre 10** (*Security Considerations*), **Chapitre 11** (*Architectural Reliability Considerations*), **Chapitre 12** (*Operational Excellence Considerations*) et **Chapitre 13** (*Cost Considerations*).

---

## 1. Performance et passage à l'échelle (Chapitre 9)

L'architecture élimine les goulets d'étranglement CPU, mémoire, PCIe et NVMe en adaptant la représentation numérique et l'algorithme à chaque ordre de grandeur de $N$ :

| Échelle d'indice ($N$) | Chemin `CPU/` (*FibCalc v6.0.0*) | Chemin `GPU/` (*FibTitan*) | Leviers de performance clés |
|---|---|---|---|
| **Micro-indices ($N \le 93$ `fib` / $N \le 92$ `lucas`, `pair`)** | Préfixe pur `uint64` (`0` allocation) | Régime $\mathcal{R}_0$ en registres `uint64` (`0` subprocess, `0` sonde GPU) | Latence `< 1 ms` en processus, court-circuit complet des moteurs lourds |
| **Petits & moyens ($N \le 50\text{M}$)** | Takahashi `fast` : Palier 1 `basicMul`/Karatsuba (`<= 220k` bits, ASM BMI2/ARMv8) → Palier 2 Fermat FFT (`> 220k` bits, récursif `> 704` limbes) | Régime $\mathcal{R}_1$ `inproc` (`math/big` Takahashi + Lucas + `Milestone DAG` factorisant `ADD_DELTA <= 64` et `TRIPLE`) | Arène intérieure `~2,66×` et allocateur `Bump` $O(1)$ dans `CPU/` (`FastDoubling/1M` en **`1,43 ms`**, `10M` en **`11,74 ms`** `[MESURÉ]`) |
| **Grande échelle RAM ($50\text{M} < N \le 100\text{B}+$)** | Palier 2 Fermat (`< 192 Mi` limbes = `1 536 MiB` : `100M` en **`73,73 ms`**, `10B` en **`7,37 s`**, `gc=0`) → Palier 3 NTT `3×64` `5-smooth` (`100B` en **`104,38 s`** Direct `40,51 GiB` / **`130,52 s`** Compact `28,34 GiB` `[MESURÉ]`) | Régime $\mathcal{R}_2$ feuille unique NTT `3×64` `15-smooth` + `GPU-Garner` jusqu'à `~37,1B` local (`10B` en **`2,03 s`**, `pair` `10B` en **`2,72 s`**), puis $\mathcal{R}_3$ `ooc-toom-ram` (`100%_RAM`, `0` disque : `100B` `Toom-3` en **`22,43–23,91 s`**, `21,80 GiB` RAM `[MESURÉ]`, jusqu'à `~241B` sur `50,98 GiB` WSL2) | `61` noyaux ASM `CPU/` (`31` `amd64`, `30` `arm64`) + PGO `-pgo=auto` (`-2,59 %`) ; `12` kernels CUDA à **`0` spill** (`300/300`, `sm_80..sm_120`), `GPU-Garner` en **`19,35 ms`**, `SHA-NI` natif `GPU/` à **`4,34 Go/s`** `[MESURÉ]` |
| **Out-of-Core NVMe (au-delà de la RAM jusqu'à $2{,}5 \times 10^{18}$)** | Hors périmètre RAM (rejet pré-vol `ERR_PREFLIGHT_RAM` ou `ERR_USAGE` au-delà de `AddressableHeapBytes`) | Régime $\mathcal{R}_3$ OOC disque Toom-Cook `{6,5,4,3,2}` + `SB2x2`/`SB3x3` sur `SlabFile` (`500B` en **`25 min 33,7 s`**, `46,04 GiB` RAM pic, `80,82 GiB` disque pic ; **`1T`** en **`57 min 18,3 s`** mur `<= 60 min` / `cert.elapsed_ms = 3 612 394` WSL2, `41,96 GiB` RAM pic, `161,64 GiB` disque pic à `+56 o` du plan, `io_uring_direct`, `0 o` résiduel `D-08`, `VHDX_Phys` `100,19 %` → **`E-04` clos** `[MESURÉ]` ; `1,5T..2,42T` Profil A & `3,21T..4,39T` Profil B `[PROJETÉ]`) | Tampons `HugeU64Vec` alignés `2 MiB` THP, double staging épinglé `128 MiB`, chaîne I/O Linux 3 étages (`io_uring_direct` → `pread_pool_direct` `O_DIRECT` → `buffered_fadvise`) et solveur `min(T_GPU + T_NVMe)` |

---

## 2. Sécurité et modèle STRIDE (Chapitre 10)

### 2.1 Principes de sécurité appliqués

1. **Zero-Trust Loopback & moindre privilège [[8]](REFERENCES.md#ref-8)** : `FibCockpit` n'écoute qu'en **HTTP loopback strict (`0` TLS)** sur `127.0.0.1` / `localhost` / `::1`, valide `Host` + `CrossOriginProtection` + `Sec-Fetch-Site` + `Origin` (`http` strict), borne les requêtes JSON à `1 MiB` (`MaxRequestBodyBytes`), exige le jeton CSPRNG 256 bits `X-Cockpit-Token` comparé via `subtle.ConstantTimeCompare` (y compris sur `fetch()` SSE) et émet des tickets de téléchargement `30s` à usage unique (`max 1024`, `0` cookie).
2. **Réduction du rayon d'impact (*Blast radius*)** : zéro shell (`SEC-EXEC-01` vérifié par AST), listes blanches d'exécutables et d'environnement (`BuildSanitizedEnv`), confinement système de fichiers par **`6` poignées `*os.Root` dans `artifacts`** (`certs/`, `exports/`, `spill/`, `checkpoints/`, `leases/`, `GPU/contracts/` RO) + **`1` poignée `*os.Root` dans `store`** (`history/`) et validation `realpath`/`commonpath` sous WSL2 (`wsl_supervisor.py`), isolation des arbres de processus par **Windows Nested Job Objects** (`procSetInformationJobObject`).
3. **Sécurisation de la chaîne d'approvisionnement (*Software Supply Chain*)** : **`0` dépendance Go tierce (`0 go.sum`)** sur `GPU/`, `Colab/` et `Cockpit/`, plafond verrouillé à `3` dépendances directes (`0` indirecte) sur `CPU/`, `0` bibliothèque dynamique C++ externe (`readelf -d`), `0` CDN, versions d'outils épinglées dans les `4` `*/scripts/tools.env` et `formal/tools.env` (SHA-256), images Docker épinglées par digest `@sha256:...`, `golangci-lint` (avec `gosec`), `gosec -tags purego` (`CPU/`) et `govulncheck` bloquants (`0` CVE).
4. **Intégrité cryptographique et agilité post-quantique** : protocole `Commit-Then-Challenge` (`16..32` premiers 63 bits CSPRNG tirés *après* engagement du worker, hors `42 ForbiddenPrimes`), Merkle RFC 6962 [[5]](REFERENCES.md#ref-5) résistant aux collisions feuille/nœud, clés Ed25519 [[6]](REFERENCES.md#ref-6) éphémères confinées en RAM `/dev/shm` (`0600` + `O_NOFOLLOW` + écrasement à zéro et `unlink`), et séparation de domaines versionnés (`FIBTITAN-CERT-V1`/`V1.1`/`V1.2`, `FIBTITAN-SIG-V1`) prête pour l'ajout futur de signatures NIST ML-DSA / SLH-DSA [[7]](REFERENCES.md#ref-7) sans casser `FIBC`/`LUCC` v1.

### 2.2 Synthèse du modèle de menaces STRIDE (`THR-01`..`THR-10`)

| ID | Catégorie STRIDE | Menace ciblée | Contrôle déterministe implanté |
|---|---|---|---|
| `THR-01` | *Spoofing / Elevation* | CSRF ou DNS Rebinding d'un onglet navigateur tiers vers `127.0.0.1:8787` | HTTP loopback strict (`127.0.0.1`/`localhost`/`::1`), `Host` exact, `X-Cockpit-Token` 256 bits, `CrossOriginProtection` + `Sec-Fetch-Site` + `Origin` (`http`), CSP `'self'`, `0` cookie |
| `THR-02` | *Elevation / Tampering* | Injection de commandes shell, d'options SSH ou de variables `FIB*` héritées | `SEC-EXEC-01` (zéro shell AST), `BuildSanitizedEnv`, OpenSSH durci (`-F none`, `StrictHostKeyChecking=yes`, `ClearAllForwardings=yes`, `ForwardAgent=no`, `ForwardX11=no`, `ControlMaster=no`, `GlobalKnownHostsFile=none`, `PermitLocalCommand=no`, `--`), matrice stricte de drapeaux CLI (`Colab/`) |
| `THR-03` | *Disclosure / Tampering* | Traversée de chemin (`../`) ou évasion symlink sur artefacts, historique, baux et checkpoints | `6` `*os.Root` (`artifacts`) + `1` `*os.Root` (`store`, `history/`) avec `Lstat` anti-symlink, regex d'identifiant stricte, `realpath`/`commonpath` (`wsl_supervisor.py`), `dir_fd` + `O_NOFOLLOW` (`remote_agent.py`) |
| `THR-04` | *DoS financier* | Dépense involontaire `CU`/`USD` ou VM Colab/SSH orpheline après crash/annulation | `0 CU / 0 USD` par défaut, double barrière `ColabConfirmModal` + validation backend (`--keep-session`+`--ttl`), sous-contextes `SessionLease.Release()` (`< 30 s`) + `leases.json` verrouillé (`Flock`/lockfile), `Stop all` / `--orphans`, `teardown_notice` sur SSH |
| `THR-05` | *Tampering / Repudiation* | Résultat corrompu ou certificat `.cert.json` présenté à tort comme preuve bout-en-bout | `Commit-Then-Challenge` 63b, Q128, Binet 832b, Cassini, Pell, Merkle RFC 6962, statut honnête `SEC-CERT-01`, `CompareCerts` |
| `THR-06` | *Tampering silencieux* | Troncature IEEE-754 `Number` JavaScript sur indices/limbes `> 2^53 - 1` | Sérialisation `json:",string"` côté Go et arithmétique `BigInt` intégrale côté TypeScript/WASM |
| `THR-07` | *Information Disclosure* | Fuite de graine privée Ed25519 sur le disque d'une VM distante | Écriture directe `0600` via `dir_fd` + `O_NOFOLLOW` en RAM `/dev/shm` (`os.environ.pop`), zéro `colab upload`, `shred_file` à zéros par blocs `64 KiB` + `fsync` + `unlink` en `defer` ([`Colab/docs/SECURITY.md`](../Colab/docs/SECURITY.md)) |
| `THR-08` | *Supply Chain* | Compromission d'un paquet tiers, d'un CDN ou dérive silencieuse d'outil | `0-dep` Go (`GPU`/`Colab`/`Cockpit`, plafond `3` directes `CPU/`) & C++, `0` CDN (`0` requête hors loopback en Playwright), `4` `*/scripts/tools.env` & `formal/tools.env` épinglés |
| `THR-09` | *DoS stockage* | Saturation de la partition hôte `C:` via VHDX WSL2 ou usure excessive SSD TBW | Garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`, `PUNCH_HOLE`, purge `D-08` (`0 o` résiduel), `--max-tbw-gib` (défaut `2500`) |
| `THR-10` | *DoS processus / VRAM* | Processus enfants zombies, verrou `.exe` Windows ou OOM VRAM concurrent | Ordre de verrous `engineBuildMu -> heavyLocalSem -> gpuLocalSem -> colabSem` prouvé TLA+, Nested Job Objects Windows, `os.setsid()` + watchdog EOF `stdin` (`wsl_supervisor.py`), arrêt `CTRL_CLOSE_EVENT < 3 s` |

---

## 3. Fiabilité, tolérance aux pannes et preuves formelles (Chapitre 11)

- **Dégradation gracieuse multi-niveaux** :
  - *Stockage Linux OOC (`SlabFile`)* : `io_uring_direct` → `pread_pool_direct` (`O_DIRECT` maintenu même sous filtre `seccomp` cloud bloquant `io_uring`) → `buffered_fadvise`.
  - *Calcul* : `fibtitan-cuda` → `fibtitan-cpu` → `inproc` (sur les plages éligibles) ; `CPU/` ASM BMI2/ADX ou ARMv8 → repli `purego` toujours compilé ; `Colab/` `--gpu best` et `--fallback-tier` strictement décroissant (`H100 -> G4 -> A100 -> L4 -> T4 -> none`).
- **Auto-guérison et reprise d'état** : écritures de fichiers systématiquement atomiques (`tmp 0600` + renommage, p. ex. `writeAtomicFile` dans `CPU/`, `writeAtomicInRoot` dans `Cockpit/`, `WriteBytesAtomic` dans `Colab/`), reprise exacte après coupure sur checkpoints signés `fibtitan-ckpt-v1` (`--resume`), réconciliation automatique des baux `leases.json` contre les sessions orphelines et reconnexion SSE automatique via `Last-Event-ID`.
- **Assurance mathématique par méthodes formelles (`Phase 4`)** : là où les tests classiques échantillonnent, [`formal/`](../formal/tools.env) prouve exhaustivement par SMT (`Z3 5.4.1` `QF_BV` [[11]](REFERENCES.md#ref-11) `55/55` `unsat`) l'absence de débordement de l'arithmétique NTT/Montgomery/Garner 192 bits, `ExactBitlen`/`ExactBitlenLucas` Q128 et les bornes mémoire saturantes, et par model checking `TLA+` (`TLC 1.8.0` [[10]](REFERENCES.md#ref-10)) la sûreté et la vivacité de `GCController`, `CockpitScheduler` et `ProcessSupervision` (voir [`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md)).

---

## 4. Excellence opérationnelle (Chapitre 12)

- **Prévention de la dérive de configuration (*Anti-drift automation*)** : synchronisation bloquante à 4 voies des outils dans les `4` `*/scripts/tools.env` (`GOLANGCI_LINT`, `GOVULNCHECK`), verrouillage AST du code vers les modèles formels (`formal/smt/ast_lock.json`) et du code vers la documentation (`scripts/verify_docs.go` `7/7`).
- **Diagnostic et observabilité intégrés** : `fibtitan doctor --json` et `fibcolab auth-check --json` (contrôle `google-colab-cli >= 0.8.1`, schéma `fibcolab-v1`, voir [`Colab/docs/OPERATIONS.md`](../Colab/docs/OPERATIONS.md)) qualifient l'environnement en moins d'une seconde à `0 CU` ; la taxonomie normalisée de `16` codes `error_code` ([`Cockpit/internal/domain/errors.go`](../Cockpit/internal/domain/errors.go) / [`exitnorm.go`](../Cockpit/internal/adapters/exitnorm.go), synchronisée avec `Cockpit/web/src/types/api.ts`) permet un triage déterministe immédiat des incidents sans fouille heuristique de journaux libres.
- **Changements réversibles et *Runbooks* exécutables** : campagnes trans-téra encapsulées dans `fibtitan campaign` (`--dry-run` préalable obligatoire) et [`scripts/campaign-win.ps1`](../scripts/campaign-win.ps1).

---

## 5. Optimisation des coûts, FinOps et Green IT (Chapitre 13)

| Levier FinOps & Green IT | Mécanisme architectural | Impact vérifié |
|---|---|---|
| **Politique `0 CU / 0 USD` par défaut** | Exécution locale prioritaire ; garde AST `ZeroCUAutomatedGates` interdisant tout appel payant dans les scripts de test et portes qualité | **`0 CU / 0 USD` OpEx** de développement, de CI locale et de vérification formelle |
| **Double barrière budgétaire cloud** | Consentement explicite UI (`ColabConfirmModal`) + CLI (`--yes-spend-cu` / `--yes-spend-usd`), barèmes calibrés `RateVersion = "2026-12-23"` (`L4 = 3,09 CU/h`, `A100 = 13,10 CU/h`, rejet *fail-closed* des tiers non mesurés sans `--burn-rate` / `--allow-unmeasured`), contrôle pré-vol `rate × (timeout + 45 s) <= max` (`--max-cu` défaut `10,0` / max `50,0`, `<= 50 min` ; `--max-usd` défaut `5,00` / max `100,0`, `<= 12 h`/palier, `<= 24 h`/campagne + `teardown_notice` SSH) | Campagne `F(10B)` 3 voies / 4 moteurs exécutée pour **`0,04 CU`** (`0` session résiduelle `[MESURÉ]`) |
| **Économie de bande passante WAN** | Vérification croisée par certificats succincts `TitanCert` (`<= 4–6 KiB`) sans rapatrier les gigaoctets de `.fibc`/`.lucc`, plafond `--max-pull-bytes 64 MiB` | Élimine le transfert WAN de dizaines de gigaoctets (`F(500B)` = `40,41 GiB`, `F(1T)` = `80,82 GiB` logique attesté par un certificat de `2 065 o` vérifié en `8 ms` `[MESURÉ]`) et les frais d'egress |
| **Zéro résidu disque (`D-08`) & gestion TBW** | Perforation en vol `FALLOC_FL_PUNCH_HOLE` (`4 MiB` par défaut, `4–16 MiB`), purge inconditionnelle en sortie/signal et coupe-circuit `--max-tbw-gib` (défaut `2500 GiB`) | **`0` octet résiduel** après `F(500B)` (`80,82 GiB` mobilisés) et `F(1T)` (`161,64 GiB` pic disque à `+56 o` du plan, `100 %` libérés, restitution `VHDX_Phys` **`100,19 % >= 90 %`** → **`E-04` clos** `[MESURÉ]`) |
| **Sobriété énergétique (Green IT)** | Interdiction d'instructions AVX-512 `zmm` (évite la chute de fréquence thermique CPU), PGO `-pgo=auto`, déport GPU réduisant de `~4,4–4,7×` la durée de calcul à `100B` (`22,43–23,91 s` CUDA vs `104,38 s` CPU Direct `[MESURÉ]`) | Réduction conjointe du temps mur, de l'empreinte RAM (`CPU/` Compact `28,34` vs `40,51 GiB`) et de l'énergie consommée par calcul |

---

> **Référence DAS 2027** : [`das/INDEX.md`](das/INDEX.md) · chapitre 13 (architecture détaillée et vulgarisation `CPU/` & `GPU/`) : [`das/13-moteurs-calcul-fibonacci.md`](das/13-moteurs-calcul-fibonacci.md).
