# Les cinq piliers Well-Architected — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 9** (*Performance Considerations*), **Chapitre 10** (*Security Considerations*), **Chapitre 11** (*Architectural Reliability Considerations*), **Chapitre 12** (*Operational Excellence Considerations*) et **Chapitre 13** (*Cost Considerations*).

---

## 1. Performance et passage à l'échelle (Chapitre 9)

L'architecture élimine les goulets d'étranglement CPU, mémoire, PCIe et NVMe en adaptant la représentation numérique et l'algorithme à chaque ordre de grandeur de $N$ :

| Échelle d'indice ($N$) | Chemin `CPU/` (*FibCalc v6.0.0*) | Chemin `GPU/` (*FibTitan*) | Leviers de performance clés |
|---|---|---|---|
| **Micro-indices ($N \le 93$ / $92$)** | Préfixe pur `uint64` (`0` allocation) | Régime $\mathcal{R}_0$ en registres `uint64` (`0` subprocess, `0` sonde GPU) | Latence `< 1 ms` en processus, court-circuit complet des moteurs lourds |
| **Petits & moyens ($N \le 50\text{M}$)** | Takahashi `fast` : Palier 1 Karatsuba (`<= 220k` bits, ASM BMI2/ARMv8) → Palier 2 Fermat FFT (`> 704` limbes récursif) | Régime $\mathcal{R}_1$ `inproc` (`math/big` Takahashi + `Milestone DAG` factorisant `ADD_DELTA <= 64` et `TRIPLE`) | Arène intérieure `~2,66×` et allocateur `Bump` $O(1)$ dans `CPU/` (`FastDoubling/1M` en `1,43 ms`, `100M` en `73,7 ms` `[MESURÉ]`) |
| **Grande échelle RAM ($50\text{M} < N \le 100\text{B}+$)** | Palier 2 Fermat (`<= 192M` limbes : `10B` en **`7,37 s`**, `gc=0`) → Palier 3 NTT `3×64` `5-smooth` (`100B` en **`104,38 s`** Direct / **`130,52 s`** Compact `28,34 GiB`) | Régime $\mathcal{R}_2$ feuille unique NTT `3×64` `15-smooth` + `GPU-Garner` (`10B` en **`2,03 s`**, `100B` en **`22,43–23,91 s`**, `0` disque) | `61` noyaux ASM `CPU/`, `12` kernels CUDA à **`0` spill** (`sm_80..sm_120`), `GPU-Garner` en **`19,35 ms`**, `SHA-NI` à **`4,34 Go/s`**, PGO `-pgo=auto` |
| **Échelle Out-of-Core ($N > B_{\text{leaf}}$ jusqu'à $2{,}5 \times 10^{18}$)** | Hors périmètre RAM (rejet pré-vol propre `ERR_PREFLIGHT_RAM`) | Régime $\mathcal{R}_3$ Toom-Cook `{6,5,4,3,2}` + `SB2x2`/`SB3x3` sur `SlabFile` (`500B` en **`25m 33,7 s`**, `80,82 GiB` pic, `0 o` résiduel `[MESURÉ]`) | Tampons `HugeU64Vec` alignés `2 MiB` THP, double staging épinglé `128 MiB`, `io_uring` `O_DIRECT` et solveur `min(T_GPU + T_NVMe)` |

---

## 2. Sécurité et modèle STRIDE (Chapitre 10)

### 2.1 Principes de sécurité appliqués

1. **Zero-Trust Loopback & moindre privilège** : `FibCockpit` refuse toute liaison hors `127.0.0.1` / `localhost` / `::1`, valide `Host` + `CrossOriginProtection` + `Sec-Fetch-Site` + `Origin`, exige le jeton CSPRNG 256 bits `X-Cockpit-Token` comparé via `subtle.ConstantTimeCompare` (y compris sur `fetch()` SSE) et émet des tickets de téléchargement `30s` à usage unique (`0` cookie).
2. **Réduction du rayon d'impact (*Blast radius*)** : zéro shell (`SEC-EXEC-01` vérifié par AST), listes blanches d'exécutables et d'environnement (`BuildSanitizedEnv`), confinement système de fichiers par **`6` poignées `*os.Root`** sous Windows et validation `realpath`/`commonpath` sous WSL2 (`wsl_supervisor.py`), isolation des arbres de processus par **Windows Nested Job Objects**.
3. **Sécurisation de la chaîne logistique (*Software Supply Chain*)** : **`0` dépendance Go tierce** sur `GPU/`, `Colab/` et `Cockpit/`, plafond verrouillé à `3` dépendances directes (`0` indirecte) sur `CPU/`, `0` bibliothèque dynamique C++ externe (`readelf -d`), `0` CDN, versions d'outils et images Docker épinglées par version/digest SHA-256, `govulncheck` et `gosec` bloquants (`0` CVE).
4. **Intégrité cryptographique et agilité post-quantique** : protocole `Commit-Then-Challenge` (`16..32` premiers 63 bits CSPRNG tirés *après* engagement du worker), Merkle RFC 6962 résistant aux collisions feuille/nœud, clés Ed25519 éphémères confinées en RAM `/dev/shm` (`0600` + écrasement à zéro), et séparation de domaines versionnés (`FIBTITAN-CERT-V1.2`, `FIBTITAN-SIG-V1`) prête pour l'ajout futur de signatures NIST ML-DSA / SLH-DSA sans casser `FIBC`/`LUCC` v1.

### 2.2 Synthèse du modèle de menaces STRIDE (`THR-01`..`THR-10`)

| ID | Catégorie STRIDE | Menace ciblée | Contrôle déterministe implanté |
|---|---|---|---|
| `THR-01` | *Spoofing / Elevation* | CSRF ou DNS Rebinding d'un onglet navigateur tiers vers `127.0.0.1:8787` | Loopback strict, `Host` exact, `X-Cockpit-Token` 256 bits, `CrossOriginProtection`, CSP `'self'`, `0` cookie |
| `THR-02` | *Elevation / Tampering* | Injection de commandes shell, d'options SSH ou de variables `FIB*` héritées | `SEC-EXEC-01` (zéro shell AST), `BuildSanitizedEnv`, OpenSSH durci (`-F none`, `PermitLocalCommand=no`, `--`) |
| `THR-03` | *Disclosure / Tampering* | Traversée de chemin (`../`) ou évasion symlink sur artefacts, baux et checkpoints | `6` `*os.Root` (`O_NOFOLLOW`/`Lstat`), regex d'identifiant stricte, `realpath`/`commonpath` dans `wsl_supervisor.py` |
| `THR-04` | *DoS financier* | Dépense involontaire `CU`/`USD` ou VM Colab orpheline après crash/annulation | `0 CU / 0 USD` par défaut, double barrière `ColabConfirmModal` + backend, `SessionLease` + `leases.json`, `Stop all` |
| `THR-05` | *Tampering / Repudiation* | Résultat corrompu ou certificat `.cert.json` présenté à tort comme preuve bout-en-bout | `Commit-Then-Challenge` 63b, Q128, Binet 832b, Cassini, Pell, Merkle RFC 6962, statut honnête `SEC-CERT-01`, `CompareCerts` |
| `THR-06` | *Tampering silencieux* | Troncature IEEE-754 `Number` JavaScript sur indices/limbes `> 2^53 - 1` | Sérialisation `json:",string"` côté Go et arithmétique `BigInt` intégrale côté TypeScript/WASM |
| `THR-07` | *Information Disclosure* | Fuite de graine privée Ed25519 sur le disque d'une VM distante | Écriture directe `0600` en RAM `/dev/shm`, zéro `colab upload`, mise à zéro + `unlink` en `defer` |
| `THR-08` | *Supply Chain* | Compromission d'un paquet tiers, d'un CDN ou dérive silencieuse d'outil | `0-dep` Go/C++, `0` CDN (`0` requête hors `127.0.0.1` vérifiée en Playwright), `tools.env` & `formal/tools.env` épinglés |
| `THR-09` | *DoS stockage* | Saturation de la partition hôte `C:` via VHDX WSL2 ou usure excessive SSD TBW | Garde `min(statfs(spill), statfs("/mnt/c")) - 35 GiB`, `PUNCH_HOLE`, purge `D-08` (`0 o` résiduel), `--max-tbw-gib` |
| `THR-10` | *DoS processus / VRAM* | Processus enfants zombies, verrou `.exe` Windows ou OOM VRAM concurrent | Ordre de sémaphores prouvé TLA+, Nested Job Objects Windows, surveillance EOF `stdin` dans `wsl_supervisor.py` |

---

## 3. Fiabilité, tolérance aux pannes et preuves formelles (Chapitre 11)

- **Dégradation gracieuse multi-niveaux** :
  - *Stockage Linux OOC (`SlabFile`)* : `io_uring_direct` → `pread_pool_direct` (`O_DIRECT` maintenu même sous filtre `seccomp` cloud bloquant `io_uring`) → `buffered_fadvise`.
  - *Calcul* : `fibtitan-cuda` → `fibtitan-cpu` → `inproc` ; `CPU/` ASM BMI2/ADX ou ARMv8 → repli `purego` toujours compilé ; `Colab/` `--gpu best` et `--fallback-tier` strictement décroissant (`H100 -> G4 -> A100 -> L4 -> T4 -> none`).
- **Auto-guérison et reprise d'état** : écritures de fichiers systématiquement atomiques (`writeAtomicFile`), reprise exacte après coupure sur checkpoints signés `fibtitan-ckpt-v1` (`--resume`), réconciliation automatique des baux `leases.json` contre les sessions orphelines et reconnexion SSE automatique via `Last-Event-ID`.
- **Assurance mathématique par méthodes formelles (`Phase 4`)** : là où les tests classiques échantillonnent, [`formal/`](../formal/tools.env) prouve exhaustivement par SMT (`Z3` `QF_BV` `42/42` `unsat`) l'absence de débordement de l'arithmétique NTT/Montgomery/Garner 192 bits, `ExactBitlen` Q128 et les bornes mémoire saturantes, et par model checking `TLA+` (`TLC`) la sûreté et la vivacité de `GCController`, `CockpitScheduler` et `ProcessSupervision` (voir [`DEVOPS_AND_VERIFICATION.md`](DEVOPS_AND_VERIFICATION.md)).

---

## 4. Excellence opérationnelle (Chapitre 12)

- **Prévention de la dérive de configuration (*Anti-drift automation*)** : synchronisation bloquante à 4 voies des outils dans `tools.env`, verrouillage AST du code vers les modèles formels (`formal/smt/ast_lock.json`) et du code vers la documentation (`scripts/verify_docs.go` `7/7`).
- **Diagnostic et observabilité intégrés** : `fibtitan doctor --json` et `fibcolab auth-check --json` qualifient l'environnement en moins d'une seconde à `0 CU` ; la taxonomie normalisée de `16` codes `error_code` (`Cockpit/internal/adapters/exitnorm.go`) permet un triage déterministe immédiat des incidents sans fouille heuristique de journaux libres.
- **Changements réversibles et *Runbooks* exécutables** : campagnes trans-téra encapsulées dans `fibtitan campaign` (`--dry-run` préalable obligatoire) et [`scripts/campaign-win.ps1`](../scripts/campaign-win.ps1).

---

## 5. Optimisation des coûts, FinOps et Green IT (Chapitre 13)

| Levier FinOps & Green IT | Mécanisme architectural | Impact vérifié |
|---|---|---|
| **Politique `0 CU / 0 USD` par défaut** | Exécution locale prioritaire ; garde AST `ZeroCUAutomatedGates` interdisant tout appel payant dans les scripts de test et portes qualité | **`0 $` OpEx** de développement, de CI locale et de vérification formelle |
| **Double barrière budgétaire cloud** | Consentement explicite UI (`ColabConfirmModal`) + CLI (`--yes-spend-cu` / `--yes-spend-usd`) + contrôle pré-vol `rate × (timeout + 45s) <= max` | Campagne `F(10B)` 3 voies exécutée pour **`0,04 CU`** (`0` session résiduelle) |
| **Économie de bande passante WAN** | Vérification croisée par certificats succincts `TitanCert` (`<= 4–6 Kio`) sans rapatrier les gigaoctets de `.fibc`/`.lucc`, plafond `--max-pull-bytes 64 MiB` | Élimine le goulet d'étranglement WAN (`~4,2 Mo/s`) et les frais d'egress |
| **Zéro résidu disque (`D-08`) & gestion TBW** | Perforation en vol `FALLOC_FL_PUNCH_HOLE` (`4–16 MiB`), purge inconditionnelle en sortie/signal et coupe-circuit `--max-tbw-gib` | **`0` octet résiduel** après `F(500B)` (`80,82 GiB` mobilisés puis libérés à 100 %) |
| **Sobriété énergétique (Green IT)** | Interdiction d'instructions AVX-512 `zmm` (évite la chute de fréquence thermique CPU), PGO `-pgo=auto`, déport GPU réduisant de `~4,5×` la durée de calcul à `100B` | Réduction conjointe du temps mur, de l'empreinte RAM (mode Compact) et de l'énergie consommée par calcul |
