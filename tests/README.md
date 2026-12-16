# Suite de tests consolidée (`tests/`)

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](../FibPolyglotte/README.md) · [`FibGPU/`](../FibGPU/README.md) · [`FibCPUGPU/`](../FibCPUGPU/README.md) · [`cockpit/` (Web Cockpit)](../cockpit/README.md) · **`tests/` (ici)**

Module Go autonome (`github.com/agbruneau/Fibonacci/tests`, zéro dépendance externe) qui valide la conformité, la parité binaire exacte et les hautes valeurs des quatre approches du monorepo : [`FibCPU/`](../FibCPU/), [`FibPolyglotte/`](../FibPolyglotte/), [`FibGPU/`](../FibGPU/) et [`FibCPUGPU/`](../FibCPUGPU/).

> **Garantie stricte `0 CU` :** la suite s'exécute à 100 % en local (Windows natif et WSL2). Aucun test n'appelle `fibgpu colab`, `fibcpugpu --target colab|hybrid` ni Google Colab (`ErrColabForbidden`).

## Architecture des paquets

| Paquet | Rôle |
|---|---|
| `./fibc` | Parseur et validateur FIBC v1 en streaming `O(1)` RAM, hachage SHA-256 à la volée et oracle modulaire à 8 nombres premiers (`FastDoublingModUint64`). |
| `./runner` | Registre unifié des 13 cibles, compilation optionnelle (`FIB_AUTO_BUILD`), pont WSL2 pour les moteurs natifs `FibGPU` / `FibCPUGPU` et normalisation des invocations/codes de sortie. |
| `./conformance` | Parité contre les vecteurs golden (`N = 0..200000`), parité FIBC v1 octet à octet, notation scientifique `O(1)` (précisions `1`, `7`, `15`, `34`), listes et plages FIBC v1 en streaming (`0..100`, `90..100`, indices arbitraires), identités algébriques sur 4 approches (récurrence, Cassini, doublement, divisibilité), vérification croisée `fibgpu verify` et `fibcpugpu verify` sur les sorties de `FibCPU`, `FibPolyglotte` et `FibCPUGPU`, et contrats d'erreur négatifs. |
| `./highvalue` | Banc de validation hautes valeurs piloté par `FIB_TEST_TIER` (`1M`, `10M`, `100M`, `1B`, `10B`, `50B`, `100B`), avec parité SHA-256 en streaming `O(1)` RAM, preuve modulaire `< 2 Ko` (`8` premiers + Cassini + `step_check_ok` + `tail_zero_ok`), parité scientifique `O(1)`, garde VRAM `cuda-cufft` à `10B` et parité `stream 0..1B` `CPU == CUDA` (`TierUltra`). |

## Cibles et binaires

| Cible | Approche | Binaire / commande | Environnement | Hautes valeurs supportées |
|---|---|---|---|---|
| `fibcpu:fast` | FibCPU | `FibCPU/fibcalc(.exe)` (`-algo fast`) | Windows / Linux | `MaxSingleN = 10B` dans `tests/runner` (`FibCPU` certifié jusqu'à `100B`, [`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)) |
| `fibcpu:matrix` | FibCPU | `FibCPU/fibcalc(.exe)` (`-algo matrix`) | Windows / Linux | `standard` (`1M`, `10M`) |
| `fibcpu:fft` | FibCPU | `FibCPU/fibcalc(.exe)` (`-algo fft`) | Windows / Linux | Runner `1B` ; `./highvalue` jusqu'à `100M` (`high`, ignoré à `1B`/`10B` car redondant avec `fibcpu:fast`) |
| `fibcpu:all` | FibCPU | `FibCPU/fibcalc(.exe)` (`-algo all`) | Windows / Linux | `standard` (`1M`, `10M`, croisement interne) |
| `poly:go` | FibPolyglotte | `FibPolyglotte/.build/fib(.exe)` | Windows / Linux | Jusqu'à `10B` (NTT 2×64 bits) |
| `poly:rust` | FibPolyglotte | `FibPolyglotte/rust/target/release/fib(.exe)` | Windows / Linux | Jusqu'à `10B` (NTT 2×64 bits) |
| `poly:ts` | FibPolyglotte | `node FibPolyglotte/.build/ts/cli.js` | Windows / Linux | Runner `1B` (NTT 3×32 bits, `worker_threads`) ; `./highvalue` jusqu'à `100M` (`1M`, `10M`, `100M` ; ignoré à `1B`, ~10 s sous V8) |
| `poly:py` | FibPolyglotte | `python -I -S FibPolyglotte/python/fib.py` | Windows / Linux | `standard` (`1M`, `10M`) — `int` natif Karatsuba post-ADR-0006 |
| `fibgpu:cpu-flint` | FibGPU | `FibGPU/build/fibgpu` + `build/fib_flint` | WSL2 / Linux | Jusqu'à `10B` (FLINT 3.6.0 AVX2) |
| `fibgpu:cuda-ntt` | FibGPU | `FibGPU/build/fibgpu` + `build/fib_cuda` | WSL2 / Linux + GPU CUDA | Jusqu'à `10B` (NTT 2×64 bits + CRT, déterministe) |
| `fibgpu:cuda-cufft` | FibGPU | `FibGPU/build/fibgpu` + `build/fib_cuda` (`--allow-slow-fp64`) | WSL2 / Linux + GPU CUDA | `1M..1B` ; garde VRAM `exit 4` vérifiée à `10B` sur GPU 16 Gio |
| `fibgpu verify` | FibGPU | `FibGPU/build/fibgpu(.exe) verify --no-fibcpu` | Windows / WSL2 / Linux | Vérification hors ligne de trames FIBC v1 (0 CU) |
| `fibcpugpu:cpu` | FibCPUGPU | `FibCPUGPU/build/fibcpugpu(.exe)` + `build/fibcpugpu-cpu(.exe)` (`--engine cpu`) | Windows / WSL2 / Linux | Jusqu'à `10B` (`C2` NTT CPU + `range` L1-Tiled + `stream`) |
| `fibcpugpu:cuda` | FibCPUGPU | `FibCPUGPU/build/fibcpugpu(.exe)` + `build/fibcpugpu-cuda` (`--engine cuda`) | WSL2 / Linux + GPU CUDA | Jusqu'à `100B` (`C3` NTT 3×64b + `"spill-odirect"` + `stream 0..1B`) |
| `fibcpugpu verify` | FibCPUGPU | `FibCPUGPU/build/fibcpugpu(.exe) verify --no-fibcpu` | Windows / WSL2 / Linux | Vérification hors ligne de trames FIBC v1 (0 CU) |

Notes opérationnelles :
- **Borne `MaxSingleN` de `fibcpu:fast` (`10B`) vs certification `FibCPU` (`100B`) :** [`FibCPU/`](../FibCPU/README.md) est certifié en parité `SHA-256` `64/64` jusqu'à `100B` ([`ADR-0017`](../FibCPU/docs/adr/0017-hybrid-fermat-ntt-scale-100b.md)), tandis que `tests/runner` borne volontairement `MaxSingleN` de `fibcpu:fast` à `10B` pour maîtriser la durée des paliers `extreme`/`ultra` (où `50B` et `100B` tournent en preuve `< 2 Ko` sur `fibcpugpu:cuda`).
- **Détection et exécution WSL2 / CUDA :** sous Windows, `./runner` sonde la disponibilité via `wsl -e bash -lc ...` puis exécute directement les moteurs natifs `FibGPU` et `FibCPUGPU` via `wsl -e <chemin> ...` s'ils sont présents dans `FibGPU/build/` (`fibgpu`, `fib_flint`, `fib_cuda`) et `FibCPUGPU/build/` (`fibcpugpu`, `fibcpugpu-cpu`, `fibcpugpu-cuda`). Si WSL2, un moteur natif ou CUDA est absent, les cibles concernées sont ignorées proprement (`t.Skip`) sans casser le reste de la suite.
- **Python (`poly:py`) :** depuis ADR-0006 (zéro base 10), Python utilise `int` natif (Karatsuba `O(N^1.585)` sans `decimal.Decimal` ni `gmpy2`). Il est couvert jusqu'à `10M`, mais exclu des paliers `100M`–`10B`.
- **Quirk `fibgpu list` :** `cuda-cufft` n'accepte pas `--allow-slow-fp64` sur `fibgpu list` sur GPU grand public (ratio FP32/FP64 > 8) ; les listes `FibGPU` utilisent `cpu-flint` et `cuda-ntt`.

## Paliers d'exécution (`FIB_TEST_TIER`)

| Palier | Cibles hautes valeurs (`TestHighValueParity`) | Timeout (`scripts/`) | Durée indicative |
|---|---|---|---|
| `standard` *(défaut)* | `1M` et `10M` sur les 13 cibles disponibles (`-short` restreint `1M` à 6 cibles rapides et saute `10M`) | `5m` | `< 30 s` |
| `high` | `standard` + `100M` (10 cibles : `fibcpu:fast/fft`, `poly:go/rust/ts`, `fibgpu:cpu-flint/cuda-ntt/cuda-cufft`, `fibcpugpu:cpu/cuda`, plus `FibCPU -> fibgpu/fibcpugpu verify`) et `1B` (8 cibles : `fibcpu:fast`, `poly:go/rust`, `fibgpu:cpu-flint/cuda-ntt/cuda-cufft`, `fibcpugpu:cpu/cuda`) | `15m` | Quelques minutes |
| `extreme` | `high` + `10B` (`10_000_000_000`, flux FIBC v1 ~868 Mo en streaming `O(1)` RAM) sur `fibcpu:fast`, `poly:go`, `poly:rust`, `fibgpu:cpu-flint`, `fibgpu:cuda-ntt`, `fibcpugpu:cpu`, `fibcpugpu:cuda` | `30m` | Variable selon matériel (RAM ≥ 16 Gio recommandée) |
| `ultra` | `extreme` + `50B` (`bitlen=34_712_095_681`) et `100B` (`bitlen=69_424_191_362`) en preuve `< 2 Ko` sur `fibcpugpu:cuda`, plus `TestHighValueUltraStreamParity1B` (`stream 0..1B` `fibcpugpu:cpu == fibcpugpu:cuda`) | `45m` | ~2–3 min de plus que `extreme` |

Dans **tous les paliers** (`standard`, `high`, `extreme`, `ultra`), `./highvalue` exécute également `TestHighValueModularIdentities` (récurrence, Cassini et doublement mod 8 premiers à `1M` entre `FibCPU`, `FibPolyglotte` et `FibGPU`) ainsi que `TestHighValueVRAMGuard10B` (vérification que `fibgpu:cuda-cufft` à `10B` quitte proprement avec le code `4` sur GPU 16 Gio).

## Exécution

### Windows (PowerShell 5.1 ou PowerShell 7+)

```powershell
# Palier standard (défaut, < 30 s, 0 CU)
.\scripts\test-consolidated.ps1

# Palier high avec export de rapport et réutilisation des binaires
.\scripts\test-consolidated.ps1 -Tier high -NoBuild -Report rapport-high.md

# Palier extreme (10B en streaming) et ultra (50B/100B + stream 0..1B)
.\scripts\test-consolidated.ps1 -Tier extreme
.\scripts\test-consolidated.ps1 -Tier ultra

# Cibler un paquet ou un test précis
.\scripts\test-consolidated.ps1 -Package ./conformance -Filter TestFIBC
.\scripts\test-consolidated.ps1 -Short
```

Paramètres disponibles : `-Tier standard|high|extreme|ultra`, `-Package <pkg>`, `-Short`, `-NoBuild`, `-Report <path>`, `-Filter <regex>`.

### Linux / WSL2 (Bash)

```bash
# Palier standard (sélectionne automatiquement Go 1.26+ dans le cache toolchain si /usr/bin/go est plus ancien)
bash scripts/test-consolidated.sh

# Palier high sans recompilation
bash scripts/test-consolidated.sh --tier high --no-build --report rapport-high.md

# Palier extreme (10B en streaming) et ultra (50B/100B + stream 0..1B)
bash scripts/test-consolidated.sh --tier extreme
bash scripts/test-consolidated.sh --tier ultra

# Cibler un paquet ou un filtre
bash scripts/test-consolidated.sh --package ./conformance --filter TestFIBC
bash scripts/test-consolidated.sh --short
```

Options disponibles : `--tier standard|high|extreme|ultra`, `--package <pkg>`, `--short`, `--no-build`, `--report <path>`, `--filter <regex>`, `--help`.

### Exécution directe via `go test`

```bash
cd tests
FIB_TEST_TIER=standard go test -v -count=1 -timeout 5m ./...
```

## Variables d'environnement

| Variable | Valeurs | Défaut | Effet |
|---|---|---|---|
| `FIB_TEST_TIER` | `standard`, `high`, `extreme`, `ultra` | `standard` | Sélectionne l'amplitude des tests `./highvalue`. |
| `FIB_AUTO_BUILD` | `1`, `0` | `1` | Recompile automatiquement les binaires requis (`0` les réutilise tels quels). |
| `FIB_REPORT_PATH` | Chemin / préfixe de fichier | *(vide)* | Écrit systématiquement les deux fichiers frères `.json` et `.md` (ex. `rapport.md` écrit `rapport.md` + `rapport.json` ; `rapport` sans extension écrit `rapport.json` + `rapport.md`). |
| `FIB_MONOREPO_ROOT` | Chemin de répertoire | *(autodétecté)* | Remplace l'autodétection de la racine du monorepo contenant `FibCPU/`, `FibPolyglotte/`, `FibGPU/` et `FibCPUGPU/`. |

## Contrat commun vérifié

Les quatre approches convergent sur un contrat binaire pur (zéro sortie décimale base 10) :

- **Trame FIBC v1 (little-endian, sans checksum interne) :** en-tête fixe de 24 octets (`"FIBC"` sur 4 o, `version = 1` en `uint32`, `n` en `uint64`, `bitlen` en `uint64` avec `bitlen == 0` ssi `n == 0`), suivi de `L = 0` ou `floor((bitlen - 1)/64) + 1` limbes `uint64` LE normalisés (limbe de tête non nul). Les listes en streaming sont une concaténation directe de trames FIBC v1, interopérables octet à octet avec la feuille pure `FibCPUGPU/internal/fibc` (qui valide également nativement les formats `"FIBS"` v1 et `"FIBM"` v1 via `fibcpugpu verify`).
- **Notation scientifique `O(1)` :** `"0"` pour `F(0)`, sinon `<d>.<P-1 chiffres>e+<exp>` (`<d>e+<exp>` si `P = 1`), `P ∈ [1, 34]` (défaut `7`), exposant d'au moins 2 chiffres, arrondi IEEE *half-to-even* sans `float64`.
- **Codes de sortie :** seuls `0` (succès) et `3` (discordance / échec de vérification) sont identiques entre les quatre projets ; `./runner` tient compte des divergences (`FibCPU` : `2` timeout, `4` config/RAM, `130` signal ; `FibPolyglotte` : `2` usage ; `FibGPU` : `2` usage, `4` infra/RAM/VRAM, `5` timeout/signal ; `FibCPUGPU` : `2` usage, `4` infra/RAM/VRAM/disque, `5` timeout/signal).

## Prérequis

- **Obligatoire :** Go 1.26+ (en WSL2, `scripts/test-consolidated.sh` détecte automatiquement le toolchain Go mis en cache dans `~/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.*`).
- **Pour `FibPolyglotte` :** Rust stable (`cargo`), Node.js 24+ (`node`, `npm install` déjà effectué dans `FibPolyglotte/`), Python 3.12+.
- **Pour `FibGPU` (optionnel) :** WSL2 Ubuntu 24.04 avec `build/fibgpu`, `build/fib_flint` (FLINT 3.6.0) et `build/fib_cuda` (CUDA 13.0 + GPU compatible).
- **Pour `FibCPUGPU` (optionnel) :** `FibCPUGPU/build/fibcpugpu(.exe)` et `FibCPUGPU/build/fibcpugpu-cpu(.exe)`, plus `FibCPUGPU/build/fibcpugpu-cuda` sous Linux/WSL2 avec GPU CUDA.
