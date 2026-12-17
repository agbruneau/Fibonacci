# Élimination de la base 10, listes binaires en streaming et format exponentiel O(1)

## Contexte et décision

Sous l'[ADR-0005](0005-echelle-10-milliards-et-ntt-decimal.md), les quatre implémentations de `FibPolyglotte` avaient structuré toute leur pile grande échelle autour de la base 10 (`10¹⁸` en Go/Rust, `10⁸` en TypeScript, `decimal.Decimal`/`libmpdec` en Python) afin de satisfaire une sortie ASCII décimale intégrale jusqu'à `F(10¹⁰)` (2,09 Go) et des listes `--list N` matérialisées en chaînes décimales (`10,46 Mo` pour `--list 10000`).

Cette architecture imposait une taxe permanente sur tout le calcul et sur les listes :
- densité réduite et troisième premier NTT obligatoire (`P3` + divisions matérielles `bits.Div64` / `u128 / 10^18` dans le CRT de Garner en Go et Rust);
- volume I/O multiplié par `2,408×` (`8 / log₂ 10`) par rapport à une représentation binaire canonique;
- matérialisation de `N + 1` chaînes décimales en RAM (`O(N²)` octets) sur `--list`, limitant `MAX_LIST` à `10 000`;
- code dédié à la base 10 (`decimal.go`, `DecimalTerm`, `QUADS`, `asciiTable`, `_text`, `_powers_5`, oracle `b000045.txt`) représentant ~1 300+ lignes de code de production et plus de la moitié des gardes `PERF-*`.

Décisions retenues :

1. **Élimination complète de la base 10 sur les nombres de Fibonacci** (code, protocole `stdout`, oracle et harnais) :
   - **Format binaire canonique `"FIBC"` v1** (partagé avec `FibCPU` et `FibGPU`) comme sortie par défaut sur `stdout` : en-tête little-endian fixe de 24 octets (`"FIBC"`, `version=1`, `n: uint64_le`, `bitlen: uint64_le` avec `bitlen == 0` ssi `n == 0`), suivi de `L = (bitlen == 0 ? 0 : (bitlen - 1)/64 + 1)` limbs `uint64_le` normalisés.
   - **Flux de liste binaire en streaming `O(N)` RAM** (`--list N`, `--list A..B`, `--list n1,n2,...`, borne portée à `MAX_LIST = 100 000`) : concaténation directe de trames `"FIBC"` v1 auto-cadrées, calculées par additions binaires en place sur **deux tampons roulants** (zéro allocation par terme en Go, Rust et TypeScript; deux `int` roulants en Python). Pour `--list A..B` avec `A > 0`, un doublement rapide initialise `(F(A), F(A+1))` en `O(log A)`.
   - **Format exponentiel `O(1)` canonique sur demande (`--exp` / `--format exp`, `--precision P` avec `1 <= P <= 34`, défaut `P = 7`)** : `0` pour `x == 0`, sinon `<d0>.<d1..d_{P-1}>e+<exp>` (ou `<d0>e+<exp>` si `P == 1`), exposant d'au moins 2 chiffres (`e+00`, `e+05`, `e+2089876`), arrondi **half-to-even** avec report `9.999... → 1.000...e+(e+1)`. Algorithme déterministe en arithmétique entière pure (**zéro `float64`**, **zéro conversion base 10 de `x`**) : chemin exact `uint128` pour `bitlen <= 128`, puis extraction `O(1)` des `W` bits de tête (`128 -> 256 -> 512+`) et encadrement d'intervalle à arrondi dirigé de `5^k` en `M = W + 32` bits. Garantit la parité 4/4 octet à octet entre Go, Rust, TypeScript et Python, ainsi qu'avec `FibCPU` et `FibGPU`.
   - **Mode sans sortie (`--format none`)** : exécute le calcul complet sans écriture sur `stdout`, pour isoler le débit de calcul pur.
2. **Simplification par langage** :
   - **Go (`go/`)** : suppression de `go/decimal.go`, des tables `quads` et des branches décimales de `go/ntt.go`; NTT binaire `base32` simplifiée à **2 premiers 64 bits** (`P1`, `P2`, CRT 128 bits sans division). Listes en streaming sur 2 tampons `[]uint64` (`bits.Add64`).
   - **Rust (`rust/`)** : suppression de `DecimalTerm`, `fib_decimal`, `QUADS`, `put_limb`, `P3` et de toute la pile NTT décimale (~30 % du code prod). Type `BinaryTerm(Vec<u64>)` permettant l'extraction `O(1)` sans `BigUint::to_u32_digits()`. Listes en streaming sur 2 tampons `Vec<u64>` (`add_u64` / `_addcarry_u64`, allocations constantes).
   - **TypeScript (`ts/`)** : suppression de `asciiTable`, `fibList` base `10^4`, `writeDecimalLimbs` et `decimalToString`. Conversion de `ts/src/ntt.ts` de la base `10^8` vers la **base binaire `2^26`** (`LIMB_BASE = 67 108 864`, exact en flottants IEEE-754 53 bits sans division dans le CRT ni découpage dans `schoolbookMul`, marge CRT > 8 650× à `10B`, conservant la montée en charge au-delà du plafond V8 `BigInt` de `2^30` bits). Listes en streaming sur 2 tampons `Uint32Array` base `2^32`.
   - **Python (`python/`)** : élimination totale de `decimal.Decimal` (`libmpdec`), `_text`, `_powers_5`, `STR_FROM_BITS` et `sys.set_int_max_str_digits(0)`. 100 % `int` binaire pur partout, encodage `"FIBC"` v1 par `int.to_bytes(L * 8, "little")` sur `sys.stdout.buffer` et `--exp` `O(1)` par `bit_length()` + `x >> (b - W)`.
3. **Oracle et harnais 100 % binaires (`contracts/`)** :
   - Remplacement de `contracts/b000045.txt` (429 Ko décimal) par `contracts/oracle.fibc` (229 Ko, 2 001 trames `"FIBC"` v1), généré en binaire pur par `contracts/generer_oracle.py` (formule de Binet en virgule fixe binaire via `math.isqrt`, zéro `decimal`).
   - Migration de `contracts/oracle.ts`, `contracts/cli.test.ts`, `contracts/differentiel.ts`, `contracts/echelle.ts` (`StreamVerifier` binaire `"FIBC"` v1 `O(1)` + vérification `--exp`) et `contracts/bench.ts`.

## Arbitrage spécifique à Python (CPython sans `gmpy2`)

En CPython pur (zéro dépendance externe selon l'[ADR-0001](0001-implementations-independantes.md), donc sans `gmpy2`), la bibliothèque standard ne fournit pas de multiplicateur NTT binaire sur `int` : CPython `int` utilise Karatsuba (`O(N^{1,585})`), tandis que `decimal.Decimal` (`libmpdec`) implémentait une NTT C en base `10¹⁹`.

Nous choisissons d'éliminer totalement `decimal.Decimal` de `python/fib.py` au profit du 100 % `int` binaire pur :
- **Gains immédiats** : zéro base 10 dans toute la base de code, suppression du coût d'import de `decimal` (~5 ms au démarrage) et des conversions `str()`, listes `--list` en `int` binaire pur nettement plus rapides et en RAM `O(N)`, et encodage `"FIBC"` v1 natif en C (`to_bytes`).
- **Compromis assumé** : sur un terme isolé massif, CPython `int` reste très rapide jusqu'à `10M` (`17 ms` à `1M`, `~680 ms` à `10M` mesurés sur Python 3.14), mais l'exposant Karatsuba `N^{1,585}` rend `1B`–`10B` nettement plus lent en Python pur qu'avec `libmpdec` ou les moteurs NTT binaires Go/Rust/TS (`O(N log N)`). La priorité architecturale étant l'élimination totale de la base 10 et la performance des listes binaires sans dépendance externe, ce compromis est explicite et réversible si une NTT binaire ou `gmpy2` était un jour autorisée.

## Mesures avant / après (`--list`, médianes sur 5 exécutions après chauffe, Windows x64)

| Langage | Avant `--list 10000` décimal (`10 461 936 o`) wall / calc | Après `bin` (`4 618 120 o`) wall / calc* | Après `--exp` (`144 736 o`) wall / calc* | Après `--format none` (`0 o`) wall / calc | Gain calcul pur (`none` vs avant) | `--list 50000 --format none` wall / calc | `--list 50000 --exp` (`746 885 o`) wall / calc* |
|---|---|---|---|---|---|---|---|
| Go | `24,22 ms` / `4,25 ms` | `17,61 ms` / `7,72 ms` | `9,91 ms` / `3,66 ms` | `6,01 ms` / `0,504 ms` | **8,4×** | `16,43 ms` / `10,40 ms` | `36,20 ms` / `29,30 ms` |
| Rust | `25,34 ms` / `5,97 ms` | `10,44 ms` / `2,55 ms` | `7,21 ms` / `2,32 ms` | `4,37 ms` / `0,202 ms` | **29,6×** | `10,90 ms` / `6,22 ms` | `23,42 ms` / `18,11 ms` |
| TypeScript | `63,56 ms` / `9,01 ms` | `51,00 ms` / `11,29 ms` | `67,09 ms` / `29,16 ms` | `42,96 ms` / `6,687 ms` | **1,35×** | `181,56 ms` / `144,25 ms` | `289,74 ms` / `252,50 ms` |
| Python | `66,16 ms` / `26,61 ms` | `31,83 ms` / `8,07 ms` | `36,57 ms` / `15,59 ms` | `21,25 ms` / `1,062 ms` | **25,1×** | `36,70 ms` / `16,04 ms` | `115,95 ms` / `95,29 ms` |

*\*En mode streaming `O(N)` RAM (`bin` et `--exp`), la fenêtre `--time` de `--list` couvre l'itération + encodage + écriture tamponnée 64 Kio (alors qu'auparavant les 10,46 Mo de chaînes étaient écrits hors `--time`). `--format none` isole le temps de calcul pur.*

## Conséquences

- **Positives** : suppression complète de la base 10 dans le code, les données et les tests; réduction drastique du code (suppression de `go/decimal.go`, `P3` et de toute la pile décimale Go/Rust/TS/Python); streaming `O(N)` RAM permettant `MAX_LIST = 100 000`; volume de sortie réduit de `2,26×` en binaire `"FIBC"` v1 (`4,62 Mo` vs `10,46 Mo` sur `--list 10000`) et de `~75×` en `--exp` (`~140 Ko`); parité binaire et exponentielle exacte avec `FibCPU` et `FibGPU`.
- **Rupture assumée** : la sortie par défaut de la CLI passe du texte décimal au binaire `"FIBC"` v1; les consommateurs humains ou textuels utilisent désormais `--exp` (avec `--precision P`).

## Amendement — Gouvernance mémoire et contrat minimaliste (`2026-12-17`)

Dans le monorepo `agbruneau/Fibonacci`, `FibPolyglotte/` est un banc comparatif de quatre implémentations indépendantes sans dépendance système ([ADR-0001](0001-implementations-independantes.md), [ADR-0002](0002-analyse-manuelle-des-arguments.md) : Go stdlib pure, Rust limité à `num-bigint`, Node natif pur, Python `-I -S` sans `ctypes`/`psutil`).

En cohérence avec le contrat inter-modules (`ARC-07`, `cockpit/internal/adapters/exitnorm.go` qui ne mappe pour `FibPolyglotte` que les codes `0`, `1`, `2`, `3`) :
- **Dérogation documentée vis-à-vis d'`ENG-ALL-03`** : la CLI `FibPolyglotte` ne définit ni drapeau `--memory-limit` ni code de sortie `4` (réservés aux moteurs spécialisés `FibCPU`, `FibGPU`, `FibCPUGPU`). Son enveloppe mémoire est gouvernée par quatre gardes déterministes indépendants de l'OS :
  1. Plafonds statiques stricts à l'analyse d'arguments : `MAX_TERM = 10 000 000 000` (~3–4 Gio en Go/Rust NTT 2×64 bits), `MAX_LIST = 100 000` (listes streamées en `O(N)` RAM), `MAX_BIGINT_INDEX = 1 546 000 000` sur `fibPair` TS (`fibPairBinary` sans limite V8 `BigInt`).
  2. Borne canonique `"FIBC"` v1 `FIBC_MAX_BITLEN = 2^61` et lecture incrémentale par blocs bornés de 64 Kio dans les quatre décodeurs (zéro pré-allocation sur en-tête non fiable).
  3. Paliers certifiés explicites dans `contracts/echelle.ts` (`CERTIFIED_MAX_N` : `go`/`rust` `10B`, `ts` `1B`, `py` `10M`, surchargeable via `--all`).
  4. Libération explicite du pool `worker_threads` / `SharedArrayBuffer` en TypeScript (`disposeNttPool()` dans `finally` de `cli.ts`, watchdog anti-interblocage sur `Atomics.wait`).
