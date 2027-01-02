# `FibTitan` (`GPU/`) — Moteur Universel Autonome CPU/CUDA/OOC (`F(N)` / `L(N)`, `F(0)..F(1T)` mesuré `<= 60 min` / `F(1,5T)..F(2T)` projeté Local `0 CU`, `LUCC` v1 & `TitanCert v1.2`)

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [`CPU/` (`fibcalc`)](../CPU/README.md) · **`GPU/` (`FibTitan`, ici)** · [`Colab/` (`FibColab v1.0.0`)](../Colab/README.md) · [`Cockpit/` (`cockpit`)](../Cockpit/README.md)

`FibTitan` (`GPU/`) est le moteur autonome hybride CPU/CUDA/Out-of-Core du monorepo `agbruneau/Fib`, isolé en boîte noire (`0` import interne inter-modules, `0` dépendance tierce Go, `0` `go.sum`, `0 CU` local immuable). Un seul binaire frontal (`fibtitan`, Go `1.26.1+`) aiguille de façon paresseuse sur quatre régimes ($\mathcal{R}_0$ `uint64`, $\mathcal{R}_1$ Takahashi Go `math/big`, $\mathcal{R}_2$ feuille unique NTT `3x64` bits `15-smooth` CPU/CUDA + GPU-Garner 192 bits, $\mathcal{R}_3$ Out-of-Core `K2` Toom incrémental `D_k` / Mode Compact `SB2x2` + `SlabFile` `io_uring` + `PUNCH_HOLE`) pour les suites Fibonacci (`--sequence fib`), Lucas (`--sequence lucas`) et bi-trame (`--sequence pair`), avec attestation cryptographique légère `TitanCert v1 / v1.1 / v1.2` (`<= 4 Kio` / `<= 6 Kio` en `pair`, `16..32` premiers de 63 bits, identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$, Merkle RFC 6962 et signature Ed25519 optionnels).

## 1. Architecture Boîte Noire, DAG `11/13/4` & Contrats

- **Isolation stricte (`ARC-01`)** : module `github.com/agbruneau/Fib/GPU` (`go 1.26.1`, `0` dépendance externe, `0` `package.json`), zéro import vers `CPU` ou les anciens modules frères (vérifié par `TestRepoInvariants/NoNeighborInternalImports`).
- **Bijection Clean Architecture (`ARC-02`)** : exactement **`11` paquets / `13` arêtes / `4` feuilles pures** (`internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`), verrouillés dans [`internal/arch_test.go`](internal/arch_test.go) (`TestArchitectureLayering`), incluant le vérificateur public WebAssembly [`cmd/titancert-wasm`](cmd/titancert-wasm/verifier.go) (`cmd/titancert-wasm` → `internal/fibc`, `internal/oracle`).
- **Exécution directe sans shell (`SEC-EXEC-01`)** : liste blanche AST stricte (`fibtitan-cpu`, `fibtitan-cuda`, `nvidia-smi`), zéro shell (`sh`/`bash`/`cmd`/`powershell`), zéro `os.StartProcess` / `syscall.Exec`, zéro `unsafe` sur 100 % du code Linux/WSL2 (seul confinement AST admis : les `3` appels Win32 `kernel32.dll` de `internal/sysinfo/probe_windows.go` sous `//go:build windows`).
- **Codes de sortie alignés `ARC-07` (`D-07`)** : `0` (`ExitOK`), `2` (`ExitUsage`), `3` (`ExitVerifyFail`), `4` (`ExitRuntimeIO` : infra/ressource/RAM/VRAM/disque/worker/E-S), `5` (`ExitTimeout` : `--timeout` ou signal `SIGINT`/`SIGTERM` ; délai par défaut de `120m` / `7 200 s` pour `calc` et `list`, surchargeable par `--timeout <durée>`).
- **Portée honnête de `verify` (`SEC-CERT-01`)** : sur `.cert.json` seul, `fibtitan verify` retourne `"status": "CERT_CONSISTENT_NOT_E2E_PROOF"` (cohérence algébrique `ExactBitlen`/`ExactBitlenLucas` 128 bits, Binet 832 bits, identité de Pell, résidus `16..32` premiers, intégrité `cert_sha256` et Ed25519 si présent) ; seule la vérification d'un fichier `.fibc`, `.lucc` ou bi-trame `pair` complet retourne `"status": "VERIFIED_END_TO_END"`.
- **Étalons `"FIBC"` v1 & `"LUCC"` v1 (`12` fichiers figés + `F(1M)`/`L(1M)`)** : `6` vecteurs `contracts/fib_{0,1,2,10,93,94}.fibc` (`F(1M)`: `465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab`, `sci = 1.953282e+208987`) et `6` vecteurs `contracts/lucas_{0,1,2,10,92,93}.lucc` (`L(1M)`: `78da303e0d4a90d82d7318ad83ff48b060d3924ba4455f759379f95744908368`, `lucas_sci = 4.367672e+208987`), voir [`docs/adr/0002-lucas-lucc-titancert-v12.md`](docs/adr/0002-lucas-lucc-titancert-v12.md).
- **Chaîne I/O OOC 3 étages (`SlabFile`, `D-PGM-07`) & portage `aarch64`** : (1) `io_uring_direct` (`O_DIRECT` + syscalls natifs Linux, `0` `liburing`) ; (2) repli `pread_pool_direct` (`DirectPreadPoolEngine`, `2..4` threads sur tranches disjointes alignées `2 Mio`, **`O_DIRECT` conservé** sous `seccomp` `ENOSYS`/`EPERM`, `0` `libaio`) ; (3) repli `buffered_fadvise` (`POSIX_FADV_DONTNEED`) uniquement si `O_DIRECT` est refusé (`EINVAL`/`EOPNOTSUPP`). Le mode actif (`io_backend_mode`) est sondé sans `unsafe` dans `fibtitan doctor --json` et propagé dans `DONE` JSONL v4. Le moteur `fibtitan-cpu` compile nativement sur `x86_64` (`-march=x86-64-v3`, `0` `zmm`, SHA-NI) et `aarch64` (`-march=armv8.2-a`, SHA-256 ARMv8.2 `+crypto` via `getauxval(AT_HWCAP)`), validé par `readelf -d` (`0` bibliothèque dynamique interdite, `libaio.so` incluse).

## 2. Règle `D-08` — Zéro Empreinte Disque Persistante par Défaut

Conformément à la décision actée `D-08` (`EF-01`, `ENF-09`) :

- **Mode par défaut (`--format sci`, sans `-o` ni `--keep-checkpoints`)** : **`100 %` de l'espace disque temporaire mobilisé pendant le calcul** (`--spill-dir`, dalles `.fibtitan_slab_*`, fichiers `.tmp`, et trames `--checkpoint-dir` dès la réussite complète) est intégralement libéré (`fallocate(FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE)` par tranches `4–16 Mio` + `unlink` + restitution `ext4 discard` / SCSI UNMAP sur VHDX `SparseFile` WSL2) sur **succès, erreur, `--timeout` et signal (`SIGINT`/`SIGTERM`)**.
- **Seules les statistiques et l'attestation légère subsistent** : `TitanCert v1.1 / v1.2` (`<= 4 Kio`, ou `<= 6 Kio` en `pair` ; `0 o` de données de calcul résiduelles).
- **Persistance strictement opt-in** : `--format bin -o <chemin.fibc|.lucc>` (pour conserver la trame binaire complète `"FIBC"` v1, `"LUCC"` v1 ou bi-trame `pair`, avec fusion `bin == sci` à `+0,00x` de pic transitoire) et `--keep-checkpoints` (pour conserver `state_a.fibc`, `state_b.fibc` et `checkpoint.json` après un calcul réussi).
- **Hygiène des portes qualité (`ENF-11`, `D-10`)** : `scripts/check.sh` (`trap EXIT`) et `scripts/check.ps1` (`try-finally`) ainsi que `engines/cpu/Makefile` et `engines/cuda/Makefile` purgent systématiquement `coverage.out`, `*.gcda`, `*.gcno` et `*.gcov` après vérification.

## 3. Double Profil Disque (`D-01` / `D-05`) & Prérequis WSL2

| Profil normatif | Enveloppe physique (`libre - 35 Gio` marge) | Contrat de paliers & Temps mur (`0 CU` local) (`[MESURÉ]` / `[PROJETÉ]`) |
|---|---|---|
| **Profil A — Station locale `C:` *(garanti)*** | `~412 Gio` utiles conservateurs (`447 Gio` libres mesurés sur `C:` - `35 Gio`), gardé *fail-closed* par `min(statfs(spillDir), statfs("/mnt/c"))` | `F(0)..F(1T)` **`[MESURÉ]`** (`F(500B)` `25 min 33,7 s` / `80,82 Gio` ; **`F(1T)` `57 min 18,3 s` mur `<= 60 min`** / `161,64 Gio` pic, restitution VHDX `100,19 %`, `0 o` résiduel `D-08`) ; `F(1,5T)..F(2T)` **`[PROJETÉ]`** (`262,7–350,2 Gio`) : **`<= 60 min`** sous `io_uring` + GPU-Garner (`41–56 min` @ `5 Go/s`, `64–88 min` @ `3 Go/s`) ; `F(2,42T)` Mode Compact `SB2x2` **`[PROJETÉ]`** (`342,3 Gio`) : atteignable sur `C:` (`> 60 min`). |
| **Profil B — Volume NVMe étendu** | `>= 515 Gio` libres / SSD NVMe local dédié `>= 1 To` (`0 CU`) ou VM GPU dédiée à NVMe `>= 1 To` | **`[PROJETÉ]`** `F(3,21T)` (`605,3 Gio`), `F(4T)` (`592,7 Gio` `SB2x2` / `754,3 Gio` `[6,5,4]`), `F(4,39T)` (`827,9 Gio`) : `~2,3–5,5 h` en local `0 CU` (`<= 60 min` sur VM GPU dédiée NVMe `>= 5 Go/s`). |

### Prérequis poste local (Windows 11 + WSL2 Ubuntu 24.04 LTS)

- **Toolchains** : Go `>= 1.26` (`go1.27.5` recommandé sous Windows et `/home/agbruneau/sdk/go1.27.5` sous WSL2 pour `0` CVE stdlib sous `govulncheck`), `gcc` (pour `-race`), `g++ 13+` (`-std=c++20`), `nvcc 13.0+` (`sm_80..sm_120`, `RTX 5080 Laptop 16 Go`, plafond VRAM sûr WDDM `12,0–12,5 Gio`, `B_leaf_GPU = 3 * 2^26` = `1,50 Gio`).
- **Stockage WSL2 (`R-01`)** : placer `--spill-dir` et `--checkpoint-dir` sur le système de fichiers `ext4` natif WSL2 (ex. `/var/tmp/fibtitan_spill`), jamais sur `/mnt/c`, et vérifier que le VHDX est en mode épars (`wsl --manage <distro> --set-sparse true`). Les systèmes `FAT32`/`vfat`/`msdos` et montages Google Drive (`G:\`, `/mnt/g`, `fuse.drivefs`) sont rejetés *fail-closed* (`ExitRuntimeIO = 4`).

## 4. Commandes Rapides (`0 CU`)

### Compilation & Portes Qualité Bloquantes (`> 90,0 %` global, `>= 95,0 %` `fibc`/`oracle`)

```bash
# WSL2 Ubuntu 24.04 LTS — compilation Go + workers natifs C++20/CUDA
cd /mnt/c/Github/Fibonacci/GPU
make build-go build-cpu build-cuda

# Porte qualité complète POSIX/WSL2 (Go > 90,0 % strict, >= 95,0 % fibc/oracle, C++20 > 90,0 %, CUDA host/spill/device, lint, govulncheck, purge D-08)
./scripts/check.sh

# Vérificateur public WebAssembly hors-ligne (cmd/titancert-wasm + web/verifier/ -> build/verifier/, 0 package.json dans GPU/)
make build-wasm
bash ../scripts/test-wasm-verifier.sh

# Validation native détaillée C++20 et CUDA (ASan/UBSan, TSan, SHA-NI, couverture > 90,0 %, 0 spill PTX, compute-sanitizer)
make -C engines/cpu test test-tsan bench-scaling bench-shani coverage
make -C engines/cuda check-ptxas-spill test test-sanitizer coverage-host
```

```powershell
# Windows 11 — PowerShell 5.1 (porte qualité Go + invariants AST + lint + govulncheck + purge D-08)
Set-Location C:\Github\Fibonacci\GPU
.\scripts\check.ps1

# Vérificateur public WebAssembly hors-ligne (build-wasm + tsc --checkJs + Playwright E2E 0 requête externe)
Set-Location C:\Github\Fibonacci
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1
```

### Vérificateur Public WebAssembly (`cmd/titancert-wasm` & `web/verifier/`)

- **Paquet `0-dep` multi-OS ([`cmd/titancert-wasm/verifier.go`](cmd/titancert-wasm/verifier.go))** : découpé en `verifier.go` (sans tag de build, testé `-race`, linté et couvert sous Linux/Windows), `main_wasm.go` (`//go:build js && wasm`) et `main_stub.go` (`//go:build !(js && wasm)`), sans `net/http` ni dépendance tierce, pour préserver la bijection DAG **`11/13/4`** sur tous les OS.
- **Portail statique autonome ([`web/verifier/index.html`](web/verifier/index.html))** : ES2022 `// @ts-check` (`0` `package.json` dans `GPU/`, `0` CDN, `0` cookie, `0` requête externe, `0` style inline, CSP stricte `default-src 'self'; script-src 'self' 'wasm-unsafe-eval'`, palette Black Dark Orange Brûlé `dark` / `high-contrast`). Vérifie localement `TitanCert v1 / v1.1 / v1.2` (`<= 4 Kio` / `<= 6 Kio` en `pair`, Ed25519 opt-in, `CompareCerts`) et les flux binaires `.fibc` / `.lucc` par tranches `File.slice()` `16 Mio` ($O(1)$ RAM, preuve Merkle RFC 6962).
- **Note historique — Provenance SLSA v1 Build L2** : le workflow `.github/workflows/release.yml` ayant été retiré dans `e4603dc`, aucune publication d'attestation SLSA automatisée n'est active ; les éventuelles archives déjà publiées sur `agbruneau/Fibonacci` demeurent vérifiables par `gh attestation verify <archive> --repo agbruneau/Fibonacci`.

### Utilisation CLI & Validation OOC Déterministe (`--leaf-limbs 64`, `< 1 s`)

```bash
cd /mnt/c/Github/Fibonacci/GPU

# Diagnostic hôte, planification pré-vol, calcul défaut D-08 et vérification
./build/fibtitan version
./build/fibtitan help
./build/fibtitan doctor --json
./build/fibtitan plan 1T --engine cuda --format sci --punch-hole --json
./build/fibtitan plan 2T --engine cuda --format sci --punch-hole --json
./build/fibtitan plan 2420B --engine cuda --compact sb2 --format sci --punch-hole --json
./build/fibtitan calc 10 --json
./build/fibtitan calc 93 --sequence lucas --json
./build/fibtitan calc 93 --sequence pair --json
./build/fibtitan list 10,93,94,100K,100_005,300K --json
./build/fibtitan verify contracts/fib_94.fibc --json
./build/fibtitan verify contracts/lucas_93.lucc --json

# Validation OOC déterministe R3 sur F(1M) + contrôle 0 o résiduel (D-08)
SPILL_TMP="$(mktemp -d)"
CKPT_TMP="$(mktemp -d)"
./build/fibtitan calc 1M --engine cpu --leaf-limbs 64 --compact off --spill-dir "$SPILL_TMP" --checkpoint-dir "$CKPT_TMP" --punch-hole --json
./build/fibtitan calc 1M --engine cpu --leaf-limbs 64 --compact sb2 --spill-dir "$SPILL_TMP" --checkpoint-dir "$CKPT_TMP" --punch-hole --json
test -z "$(ls -A "$SPILL_TMP")" && test -z "$(ls -A "$CKPT_TMP")"
rmdir "$SPILL_TMP" "$CKPT_TMP"
```

## 5. Harnais Automatisé de Campagne Trans-Téra (`fibtitan campaign` & `../scripts/campaign-win.ps1`, `0 CU`)

> [!IMPORTANT]
> **Garde TBW (`R-04`, `SEC-P3-01..04`)** : `fibtitan campaign` remplace le protocole manuel en 7 étapes par une exécution automatisée *fail-closed* : contrôle pré-vol `doctor` + `plan` sur tous les paliers avant le 1er tir, garde TBW cumulée (`--max-tbw-gib 2500` défaut, alimentée par `SlabDiskTracker::total_write_bytes` via JSONL v4 `DONE`), débit soutenu `F(500B) >= 3,0 Go/s` (`--min-nvme-gbs`), vérification post-palier `0 o` résiduel (`D-08`) et rapport atomique `campaign_report.json` (`fibtitan-campaign-v1`) + `campaign_report.md` (`[MESURÉ]`).

### Commandes rapides `fibtitan campaign` (`0 CU`)

```bash
cd /mnt/c/Github/Fibonacci/GPU

# 1. Pré-vol --dry-run Profil A (250B..2420B, 0 octet écrit sur disque)
./build/fibtitan campaign --profile A --dry-run --json

# 2. Validation déterministe OOC R3 sur F(1M) (--leaf-limbs 64, 0 o résiduel D-08)
./build/fibtitan campaign --profile A --steps 1M --leaf-limbs 64 \
  --spill-dir /var/tmp/fibtitan_ci_test --out-dir /tmp/fibtitan_camp_1m --json

# 3. Campagne Profil B sur volume NVMe dédié >= 1 To (Linux autonome, sans dépendance Windows)
./build/fibtitan campaign --profile B --max-tbw-gib 5000 \
  --spill-dir /mnt/nvme0/fibtitan_spill --checkpoint-dir /mnt/nvme0/fibtitan_ckpt \
  --out-dir ./campaign_profile_b --json
```

```powershell
# Depuis la racine du monorepo (scripts/campaign-win.ps1 vit à la racine, hors GPU/scripts/)
Set-Location C:\Github\Fibonacci

# 4. Wrapper hôte Windows PowerShell 5.1 : contrôle VHDX SparseFile, métrologie VHDX_Phys_avant/pic/apres (t+5s, reclaim_ratio >= 0,90) et SMART smartctl facultatif
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\campaign-win.ps1 -Profile A -DryRun

# 5. Tir opt-in station locale RTX 5080 Profil A (0 CU, hors portes automatisées — ISS-01 partiellement validé jusqu'à F(1T) ; paliers F(1,5T)..F(2,42T) & ASM-05 restants)
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\campaign-win.ps1 `
  -Profile A -MaxTbwGib 2500 -MinNvmeGbs 3.0 -Include1TBinE2E -OutDir .\campaign_profile_a
```

### Paliers par défaut & Coupe-circuits *fail-closed*

| Profil | Paliers par défaut | Compact / `p` / `primes` | Coupe-circuits automatiques (`ExitRuntimeIO = 4`) |
|---|---|---|---|
| **Profil A** (`C:` local, `0 CU`) | `250B` → `500B` → `1T` → `1500B` → `2T` → `2420B` | `off` (`250B..2T`), `sb2` + `p=34` + `primes=32` (`2420B`) | `min(statfs(spill), statfs("/mnt/c")) >= peak + 35 Gio`, `ProjectedTBWGiB <= 2500`, débit `500B >= 3,0 Go/s`, `reclaim_ratio >= 0,90` à `t + 5 s` après `1T`, `0 o` résiduel `D-08` |
| **Profil B** (NVMe `>= 1 To`) | `3210B` → `4T` → `4390B` | `off` (`3210B`, `4390B`), `sb2` (`4T`) | `disk_profile == "B"` (`>= 515 Gio` libres) + garde par palier `peak + 35 Gio` (`~863 Gio` pour `4390B`), relèvement explicite `--max-tbw-gib`, `0 o` résiduel `D-08` |

### Étape 0 — Pré-vol manuel de référence (`R-01`, `R-04`)

1. Sous WSL2, vérifier `./build/fibtitan doctor --json` : confirmer `"local_cu_cost": 0`, `"io_backend_mode": "io_uring_direct"` (ou `"pread_pool_direct"` sous `seccomp`), `wsl_mnt_c_free_bytes >= 447 Gio`, `disk_usable_bytes >= 412 Gio`, `spill_fs_safe: true` et présence de `fibtitan-cuda`.
2. Sous PowerShell Windows, confirmer `SparseFile` actif via `fsutil sparse queryflag <chemin-ext4.vhdx>` (contrôlé automatiquement *fail-closed* par [`../scripts/campaign-win.ps1`](../scripts/campaign-win.ps1)).
3. Le délai par palier est dérivé automatiquement par `max(120m, 2 * estimated_cost_sec)` et surchargeable par `--timeout <durée>`. Opt-in `--include-1t-bin-e2e` produit `fib_1T_e2e.fibc` (`--merkle-chunk 16M`), vérifie `VERIFIED_END_TO_END` + `merkle_verified: true`, puis supprime immédiatement `.fibc` (`D-08`).

### Étape 1 — `F(250B)` (`<= 4 min`, `peak <= 45 Gio`)

```bash
./build/fibtitan calc 250B --engine cuda \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --cert-out ~/fibtitan_certs/fib_250B.cert.json --timeout 120m --json
test -z "$(ls -A /var/tmp/fibtitan_spill)"
```

### Étape 2 — `F(500B)` (vérifié live en `25m 33,7 s`, `peak = 80,82 Gio`, calibrage débit `io_uring` `R-03`)

```bash
./build/fibtitan calc 500B --engine cuda \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --cert-out ~/fibtitan_certs/fib_500B.cert.json --timeout 120m --json
test -z "$(ls -A /var/tmp/fibtitan_spill)"
```

Confirmer un débit NVMe agrégé soutenu effectif `>= 3,0 Go/s` avant d'engager les paliers `1T..2T`.

### Étape 3 — `F(1T)` (jalon garanti `<= 60 min`, délai par défaut CLI `120m`, fermeture `E-04` `VHDX_Phys`)

```bash
./build/fibtitan calc 1T --engine cuda \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --checkpoint-dir ~/fibtitan_ckpt \
  --cert-out ~/fibtitan_certs/fib_1T.cert.json --timeout 120m --json
test -z "$(ls -A /var/tmp/fibtitan_spill)" && test -z "$(ls -A ~/fibtitan_ckpt)"
test "$(stat -c%s ~/fibtitan_certs/fib_1T.cert.json)" -le 4096
```

**Vérifié en direct `[MESURÉ]` (`SHA 49ca254`, avec `--merkle-chunk 16M`)** : `57 min 18,3 s` mur (`wall_ms = 3 438 289 <= 60 min`, `cert.elapsed_ms = 3 612 394` / `60 min 12,4 s` horloge WSL2), `peak_disk_bytes = 173 560 478 520 o` (`161,64 Gio`, à `+56 o` du plan), `ram_peak = 41,96 Gio` (`0 o` swap), `io_backend_mode = io_uring_direct`, `cert = 2 065 o` (`verify` PASS `8 ms`), `0 o` résiduel (`D-08`). Restitution VHDX (`R-01`, **`E-04` clos**) : `VHDX_Phys_avant = 28,96 Gio` → `pic = 273,31 Gio` → `apres (t + 5 s) = 28,50 Gio` (`vhdx_reclaim_ratio = 100,19 % >= 90 %`). *(Note : `QAS-07` `--resume >= 1T` demeure non exécuté.)*

### Étape 4 — `F(1,5T)` & `F(2T)` (délai par défaut CLI `120m` sous `io_uring` + GPU-Garner)

```bash
./build/fibtitan calc 1500B --engine cuda \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --checkpoint-dir ~/fibtitan_ckpt \
  --cert-out ~/fibtitan_certs/fib_1_5T.cert.json --timeout 120m --json
test -z "$(ls -A /var/tmp/fibtitan_spill)" && test -z "$(ls -A ~/fibtitan_ckpt)"

./build/fibtitan calc 2T --engine cuda \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --checkpoint-dir ~/fibtitan_ckpt \
  --cert-out ~/fibtitan_certs/fib_2T.cert.json --timeout 120m --json
test -z "$(ls -A /var/tmp/fibtitan_spill)" && test -z "$(ls -A ~/fibtitan_ckpt)"
```

Cibles : `F(1,5T)` `peak <= 268 Gio`, `F(2T)` `peak <= 355 Gio`, `0 o` résiduel dans `--spill-dir` et `--checkpoint-dir`.

### Étape 5 — `F(2,42T)` Mode Compact `SB2x2` (plafond Profil A `C:`)

```bash
./build/fibtitan calc 2420B --engine cuda --compact sb2 \
  --format sci -p 34 --challenge-primes 32 \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --checkpoint-dir ~/fibtitan_ckpt \
  --cert-out ~/fibtitan_certs/fib_2_42T.cert.json --timeout 120m --json
test -z "$(ls -A /var/tmp/fibtitan_spill)" && test -z "$(ls -A ~/fibtitan_ckpt)"
```

Cibles : `peak <= 350 Gio` (sans checkpoint) / `<= 395 Gio` (avec checkpoint `m = floor(N/2)` auto-purgé après succès), `0 o` résiduel.

### Étape 6 — Validation `.fibc` Opt-In Bout-en-Bout (`EF-03`, `D-05`)

```bash
./build/fibtitan calc 1T --engine cuda --format bin \
  -o /var/tmp/fibtitan_spill/fib_1T.fibc \
  --spill-dir /var/tmp/fibtitan_spill --punch-hole \
  --merkle-chunk 16M \
  --cert-out ~/fibtitan_certs/fib_1T_bin.cert.json --timeout 120m --json
./build/fibtitan verify /var/tmp/fibtitan_spill/fib_1T.fibc --challenge-primes 32 --json
rm -f /var/tmp/fibtitan_spill/fib_1T.fibc
```

Confirmer `"status": "VERIFIED_END_TO_END"` et `"merkle_verified": true`, puis supprimer le `.fibc` opt-in après preuve.

### Étape 7 — Procédure Profil B (`>= 1 To` `0 CU` local)

Monter un volume SSD NVMe dédié `ext4` (`rw,relatime,discard`, `>= 1 To` libres), vérifier `./build/fibtitan doctor --spill-dir <montage> --json` (`"disk_profile": "B"`), puis exécuter `F(3,21T)` (`605,3 Gio`), `F(4T)` (`592,7 Gio` `SB2x2` / `754,3 Gio` `[6,5,4]`) et `F(4,39T)` (`827,9 Gio` `[6,5,4]`) avec `--checkpoint-dir` (auto-purgé après succès selon `D-08`) et suivi SMART TBW (`R-04`). En cas d'interruption, reprendre par `--resume <ckpt_dir>`.

## 6. État des Benchmarks & Preuves Vérifiées (`PROTO-01` / `PROTO-02` / `PROTO-06`)

Station de référence : `Intel Core Ultra 9 275HX` (24C/24T, `63,38 Gio` DDR5 hôte / `50,98 Gio` WSL2), `NVIDIA GeForce RTX 5080 Laptop` (`16 303 MiB` GDDR7, `sm_120`, `nvcc 13.0 V13.0.88`), Windows 11 + WSL2 Ubuntu 24.04 LTS (`go 1.27.5`, `g++ 13.3.0`).

| Périmètre | SHA Git | Statut & Mesures vérifiées |
|---|---|---|
| **Orchestrateur Go & WASM (`M0`–`J7`, `v2.1.0`, `2026-12-29`)** | `0f03fba` | `[MESURÉ]` Couverture Go `-race` **`93,5 %`** Win (`Gate 1` `2026-12-29`) / **`93,7 %`** WSL2 (`2026-12-28` ; `internal/fibc` **`95,9 %`**, `internal/oracle` **`95,4 %`**), bijection DAG **`11/13/4`**, `14/14` invariants AST unifiés dans [`../scripts/verify_invariants.go`](../scripts/verify_invariants.go), `12/12` vecteurs dorés (`6 .fibc` + `6 .lucc`), `golangci-lint@v2.15.0` `0` issue, `govulncheck@v1.7.0` `0` CVE, `3/3` fuzzers `internal/fibc` (`11,8M` exécutions, `0` crasher), `contracts` E2E `R2`/`R3` CPU/CUDA + checkpoints/`--resume`/`SIGTERM` `0 o` résiduel `D-08`. |
| **Noyau C++20 & `fibtitan-cpu` (`T1.1`–`J6`, `x86-64-v3` / `aarch64`)** | `ae15c68` · `fc580e9` | `[MESURÉ]` Couverture lignes C++20 `gcov` **`93,60 %`** (`8 298 / 8 865 > 90,0 %`), ASan/UBSan **`50/50`** PASS, TSan **`9/9`** PASS, scaling 24T **`9,85x`** (`947df18`), **`SHA-NI` `4,34 Go/s`** (256 Mio, `947df18`), `0` `zmm`, `0` lib dynamique interdite (`readelf -d`, `libaio.so`/`liburing.so` exclues), `DirectPreadPoolEngine`, R3 OOC `F(1M)` + Lucas/`pair` (`LUCC` v1 & `TitanCert v1.2`) SHA-256 exact & `0 o` résiduel. |
| **Worker CUDA `sm_120` & GPU-Garner (`T1.6`–`J6`, RTX 5080)** | `ae15c68` · `fc580e9` | `[MESURÉ]` **`300/300`** instanciations `0` spill registre / `0` stack frame (`sm_80..sm_120`), `compute-sanitizer` (`memcheck` `0` erreur, `racecheck` `0` hazard, `initcheck` `0` erreur), `test-host` `3/3` ASan/UBSan, `test-device` `3/3` RTX 5080 (incl. OOC R3 `F(20K)` & feuille `1,50 Gio` `peak_vram = 12 295 MiB`, `VmHWM = 6 406 MiB`), **`GPU-Garner` `19,35 ms`** (`947df18`), couverture hôte **`91,48 % > 90,0 %`**. |
| **Vérificateur public WASM (`cmd/titancert-wasm` & `web/verifier/`)** | `a71590d` · `fc580e9` | `[MESURÉ]` `GOOS=js GOARCH=wasm go vet` PASS, `titancert.wasm` (`5 432 862 o` brut / `1 503 803 o` gzip), `0` `package.json` dans `GPU/`, `tsc --noEmit --checkJs` **`0`** erreur, Playwright E2E hors-ligne **`5/5`** PASS (`6,2 s`, `0` requête externe, `0` erreur console, `0` cookie, `0` style inline). |
| **Jalon `F(100B)` CUDA en direct (`100_000_000_000`, `8,68 Gio`, `0 CU`)** | `947df18` | `[MESURÉ]` **`22,43 s`** (`1fd0a6c`) / **`23,91 s <= 25 s`** (`elapsed_ms = 23 914`, `wall_ms = 24 214` sur `947df18`), `ram_peak = 21,80 Gio <= 45 Gio`, `peak_disk_bytes = 0` (`100%_RAM`, `disk_released = true`, `local_cu_cost = 0`), `sci = 4.450291e+20898764024`, `fibc_sha256 = a958718e6c54be3e160dd7deefd93bbda9337995213bda187f0e7400ff3f0f05`, `16/16` premiers + Cassini + StepMod + `fibtitan verify` PASS (`cert = 1 914 o`, `0 o` résiduel). |
| **Jalon `F(500B)` CUDA OOC en direct (`500_000_000_000`, `40,41 Gio`, `0 CU`)** | `947df18` | `[MESURÉ]` **`25m 33,7 s`** (`wall_ms = 1 533 720`, `exit = 0`, régime `R3`), `bitlen = 347 120 956 815`, `limbs = 5 423 764 951`, `sci = 4.363971e+104493820124`, `fibc_sha256 = 52c64c3a69beef4f7d3454137e54f04f4736186a0e82c461c572a2928e90a4ad`, `merkle_root = 015df424da8b18745524ca84b786e160c30b8416154ff803c4735a0c77028cac`, `peak_disk_bytes = 86 780 239 224` (**`80,82 Gio`**, à `40 o` du plan), `ram_peak = 46,04 Gio` (`0 o` swap), `16/16` premiers + Cassini + StepMod, `cert = 2 058 o` (`verify` PASS `10 ms`), **`0 o` résiduel `D-08`**. |
| **Jalon `F(1T)` CUDA OOC en direct (`1_000_000_000_000`, `80,82 Gio`, `0 CU`)** | `49ca254` | `[MESURÉ]` **`57 min 18,3 s`** mur (`wall_ms = 3 438 289 <= 60 min`, `cert.elapsed_ms = 3 612 394` / `60 min 12,4 s` WSL2, `exit = 0`, régime `R3`, `Toom-[6,5]`, `io_uring_direct`), `bitlen = 694 241 913 630`, `limbs = 10 847 529 901`, `result_bytes = 86 780 239 232 o` (`80,82 Gio`), `sci = 4.258423e+208987640249` (`P=7` ; `P=15` `4.25842268899588e+208987640249` ; `P=34` `4.258422688995883588634833694372226e+208987640249`), `fibc_sha256 = a616fd17b779d7eef53f0235649ab4e5bcc8b278f06cbbbbdca25cefe3a3ba80`, `boundary_sha256 = 4dc69375f024e59516f487fe959a7ce4609310649114efa30b4f30523c6a6dab`, `merkle_root = e9411b25eae9fec557f77fed8bcc1a84dc45db3ecc87ca4ce99ac426c35b0690` (`16 MiB`), `peak_disk_bytes = 173 560 478 520 o` (**`161,64 Gio`**, à `+56 o` du plan), `ram_peak = 41,96 Gio` (`0 o` swap), `16/16` premiers + Cassini + StepMod, `cert = 2 065 o` (`verify` PASS `8 ms`), **`0 o` résiduel `D-08`**, VHDX `28,96 → 273,31 → 28,50 Gio` (`reclaim = 100,19 % >= 90 %`, **`E-04` clos**). |
| **Intégration Monorepo (`v2.1.0`, `4` modules isolés, interop, invariants & vérification formelle)** | `0f03fba` · `3e4ad10` | `[MESURÉ]` `4` modules Go `1.26.1` isolés (`CPU 9/7`, `GPU 11/13/4`, `Colab 9/10/5`, `Cockpit 10/22/2`), `tools.env` synchronisés `4` voies (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`), portes locales ([`../scripts/check.ps1`](../scripts/check.ps1), [`../scripts/check.sh`](../scripts/check.sh), [`../Makefile`](../Makefile)), [`../scripts/verify_docs.go`](../scripts/verify_docs.go) (`7/7`), [`../scripts/verify_invariants.go`](../scripts/verify_invariants.go), `make verify-formal` (`Z3`/`TLA+`/`rapid` + `14/14` mutations), [`../scripts/test-interop.ps1`](../scripts/test-interop.ps1) / [`../scripts/test-interop.sh`](../scripts/test-interop.sh) PASS (`FIBC` v1, `LUCC` v1, `pair`, `sci`, `TitanCert v1.1/v1.2`, Merkle `16M`, Ed25519, `CompareCerts`, PROTO-04) et [`../scripts/test-wasm-verifier.ps1`](../scripts/test-wasm-verifier.ps1) / [`../scripts/test-wasm-verifier.sh`](../scripts/test-wasm-verifier.sh) (`0 CU / 0 USD`) *(anciens workflows `.github/workflows/ci.yml` et `release.yml` retirés dans `e4603dc`)*. |
| **Campagne OOC longue (`F(1,5T)..F(2,42T)` Profil A & `F(3,21T)..F(4,39T)` Profil B)** | — | **`PARTIELLEMENT VALIDÉ (ISS-01)` — `F(500B)` (`80,82 Gio`) et `F(1T)` (`161,64 Gio`, `57 min 18,3 s` mur, `E-04` clos) OOC vérifiés ci-dessus (`0 o` résiduel) ; paliers `F(1,5T)..F(4,39T)` et `QAS-07` (`--resume >= 1T`) non encore consignés** (`PROTO-02`). Les chiffres `1,5T..4,39T` du §3 demeurent `[PROJETÉ]` d'après [`docs/adr/0001-architecture-fibtitan.md`](docs/adr/0001-architecture-fibtitan.md) jusqu'à consignation des mesures réelles du protocole §5. |

## 7. Index Documentaire

- **Guides techniques (`docs/`)** : [`docs/ARCH.md`](docs/ARCH.md) · [`docs/BUILD.md`](docs/BUILD.md) · [`docs/PERFORMANCE.md`](docs/PERFORMANCE.md) · [`docs/PORTABILITY.md`](docs/PORTABILITY.md) · [`docs/REFERENCES.md`](docs/REFERENCES.md) · [`docs/TESTING.md`](docs/TESTING.md)
- **Algorithmes et protocoles (`docs/algorithms/`)** : [`COMPARISON.md`](docs/algorithms/COMPARISON.md) · [`TAKAHASHI_LUCAS.md`](docs/algorithms/TAKAHASHI_LUCAS.md) · [`NTT_15SMOOTH_GARNER.md`](docs/algorithms/NTT_15SMOOTH_GARNER.md) · [`OUT_OF_CORE_TOOM.md`](docs/algorithms/OUT_OF_CORE_TOOM.md) · [`TITANCERT_ORACLE.md`](docs/algorithms/TITANCERT_ORACLE.md)
- **Vues d'architecture C4, DAG et flux (`docs/architecture/`)** : [`architecture/README.md`](docs/architecture/README.md) · [`dependency-graph.md`](docs/architecture/dependency-graph.md) · [`design-patterns.md`](docs/architecture/patterns/design-patterns.md) · [`validation-report.md`](docs/architecture/validation/validation-report.md)
- **Décisions ADR, audits et licence** : [`docs/adr/0000-template.md`](docs/adr/0000-template.md) · [`docs/adr/0001-architecture-fibtitan.md`](docs/adr/0001-architecture-fibtitan.md) (ADR-0001 v2.2) · [`docs/adr/0002-lucas-lucc-titancert-v12.md`](docs/adr/0002-lucas-lucc-titancert-v12.md) (ADR-0002 Lucas/`LUCC` v1/`TitanCert v1.2`) · [`docs/audits/INDEX.md`](docs/audits/INDEX.md) · [`LICENSE`](LICENSE)
- **Vérificateur public WASM** : [`cmd/titancert-wasm/verifier.go`](cmd/titancert-wasm/verifier.go) · [`web/verifier/index.html`](web/verifier/index.html) · [`../scripts/test-wasm-verifier.sh`](../scripts/test-wasm-verifier.sh) · [`../scripts/test-wasm-verifier.ps1`](../scripts/test-wasm-verifier.ps1)
- **Portes, build et campagne** : [`Makefile`](Makefile) · [`scripts/check.sh`](scripts/check.sh) · [`scripts/check.ps1`](scripts/check.ps1) · [`scripts/tools.env`](scripts/tools.env) · [`../scripts/campaign-win.ps1`](../scripts/campaign-win.ps1)
- **Référentiels monorepo** : [`../Docs/das/INDEX.md`](../Docs/das/INDEX.md) · [`../Docs/das/13-moteurs-calcul-fibonacci.md`](../Docs/das/13-moteurs-calcul-fibonacci.md) · [`../README.md`](../README.md) · [`../CPU/README.md`](../CPU/README.md) · [`../Colab/README.md`](../Colab/README.md) ([`Colab/docs/ARCH.md`](../Colab/docs/ARCH.md)) · [`../Cockpit/README.md`](../Cockpit/README.md)
