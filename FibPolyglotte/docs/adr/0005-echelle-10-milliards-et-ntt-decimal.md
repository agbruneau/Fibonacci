# Passage à l'échelle à 10 milliards, NTT décimale et certification en streaming

## Contexte et décision

Sous l'[ADR-0004](0004-performance-du-calcul.md), la borne d'un terme (F8) était fixée à `1 000 000` (208 988 chiffres) et le calcul restait strictement monothread. Le 2026-12-09, la borne d'un terme est portée de `1 000 000` à **`10 000 000 000`** (10 milliards), tandis que la borne d'une liste (`--list`) demeure à `10 000`.

À `N = 10 000 000 000`, `F(N)` compte **2 089 876 403 chiffres décimaux** (~2,09 Go en ASCII, ~6,94 × 10⁹ bits). Cette échelle dépasse plusieurs plafonds structurels des bibliothèques standard et du harnais :

- les multiplications `math/big` (Karatsuba), `num-bigint` (Toom-3) et V8 `BigInt` décrochent ou échouent avant 10 milliards (en V8, `BigInt` est plafonné à 2³⁰ bits ≈ 1,07 × 10⁹ bits et `String` à `MAX_STRING_LENGTH = 536 870 888` caractères ≈ 512 Mio);
- une conversion binaire → décimal à 2,09 milliards de chiffres en `O(N log² N)` coûterait plus cher que le calcul lui-même et doublerait l'empreinte mémoire;
- la mise en forme d'une chaîne complète de 2,09 Go en mémoire avant écriture provoquerait des pics de 4 à 6 Go (et plante sous V8);
- le harnais synchrone (`spawnSync` en chaîne `latin1`) ne peut pas capturer un flux de 2,09 Go.

Décisions retenues :

1. **Borne F8** : `MAX_TERM = 10 000 000 000` dans les quatre CLI et dans le contrat (`CLI-I12` à `10000000001`, `CLI-I13` avec zéros de tête, `CLI-T15` à `10000000` dans `npm run contract`); `MAX_LIST` reste à `10 000`.
2. **Zéro nouvelle dépendance externe et indépendance préservée** : les quatre implémentations restent strictement indépendantes ([ADR-0001](0001-implementations-independantes.md)), conservent leur analyse manuelle de `argv` ([ADR-0002](0002-analyse-manuelle-des-arguments.md)), préservent l'identité distincte des trois algorithmes (`iterative`, `matrix`, `fast`) et n'ajoutent aucune dépendance externe (GMP, `gmpy2`, `rug`, `rayon` restent exclus). Chaque optimisation conserve un commentaire d'une ligne justifiant son rôle ([ADR-0004](0004-performance-du-calcul.md)).
3. **Levée ciblée du monothread** : le parallélisme multi-cœurs en bibliothèque standard pure est autorisé pour les transformations NTT aux grands indices (Go `sync.WaitGroup`, Rust `std::thread::scope`, TypeScript `worker_threads` + `SharedArrayBuffer` chargés paresseusement à coût nul au démarrage).
4. **Arithmétique NTT décimale et streaming `stdout`** : aux grands indices, Go, Rust et TypeScript calculent directement en base décimale (`10¹⁸` ou `10⁸`) par NTT de Montgomery à trois premiers exacts et CRT de Garner incrémental, puis diffusent `stdout` en flux continu sans matérialiser une chaîne de 2,09 Go; Python conserve `decimal.Decimal` (`libmpdec`, NTT native en base `10¹⁹`) et diffuse `stdout` par tranches de 1 Mio.
5. **Certification en streaming à mémoire constante `O(1)`** : ajout de `launchStream` dans `contracts/lancement.ts` et de l'outil `contracts/echelle.ts` (`npm run echelle`), séparé de `npm run check` et `npm run contract` (et isolé de `differentiel.ts` sous `HAR-6`), certifiant `1M`, `10M`, `100M`, `1B` et `10B` par faits mathématiques indépendants et parité SHA-256 bit-à-bit.

## Architecture par langage et constantes NTT/CRT

### Go et Rust — NTT Montgomery 64 bits à 3 premiers exacts

Go (`math/bits.Mul64` + `sync.WaitGroup` sur `max(GOMAXPROCS, 1)`) et Rust (`u128` + `std::thread::scope` sur `available_parallelism()`) implémentent chacun indépendamment un moteur NTT 64 bits sans dépendance externe, parallélisé dès `nttLen >= 16 384`, avec mise au carré en 2 NTT (`squareNTT` au lieu de 3) et CRT de Garner incrémental 192 bits premier par premier (plafonnant la RAM pic sous 6 Gio à `10B`).

| Premier | Valeur décimale | Forme hexadécimale et factorisation | Racine primitive `g` | `-P⁻¹ mod 2⁶⁴` | `R² mod P` |
|---|---:|---|---:|---:|---:|
| `P1` | `4 179 340 454 199 820 289` | `0x3a00000000000001` = `29 · 2⁵⁷ + 1` | `3` | `4 179 340 454 199 820 287` | `1 878 466 934 230 121 386` |
| `P2` | `1 945 555 039 024 054 273` | `0x1b00000000000001` = `27 · 2⁵⁶ + 1` | `5` | `1 945 555 039 024 054 271` | `269 548 777 697 434 221` |
| `P3` | `1 263 259 695 477 424 129` | `0x1188000000000001` = `561 · 2⁵¹ + 1` | `29` | `1 263 259 695 477 424 127` | `811 450 713 608 930 224` |

- **Marge dynamique** : `P1 · P2 · P3 ≈ 1,0272 × 10⁵⁵`. En base `10¹⁸`, `F(10B)` compte `116 104 245 < 2²⁷` limbes; au dernier produit, chaque opérande compte ≈ `58 052 123` limbes, pour un coefficient de convolution maximal `(10¹⁸ − 1)² × 58 052 123 ≈ 5,805 × 10⁴³` (marge `≈ 1,77 × 10¹¹×`).
- **Seam 2 (CLI)** : `fast` et `matrix` calculent directement en base `10¹⁸` (`DecimalTerm`) au-delà du seuil mesuré et écrivent directement dans un tampon `bufio.Writer` / `BufWriter` de 64 Kio via la table `quads` (hors fenêtre `--time`, conformément à F6).
- **Seam 1 (bibliothèque)** : la base `2³²` (`216 950 598 < 2²⁸` limbes à `10B`) est convertie en `O(N)` vers `*big.Int` (`SetBits`) ou `BigUint` (`BigUint::from_slice`), accélérant aussi la bibliothèque en `O(N log N)`.

### TypeScript (Node / V8) — NTT Montgomery 32 bits mixte `{1, 3, 9} · 2ᵏ`

Pour contourner les limites V8 (`BigInt` à 2³⁰ bits, `String` à 536 870 888 caractères) et éviter tout décalage bitwise 32 bits sur `n > 2³¹ − 1`, TypeScript implémente (`ts/src/ntt.ts`) un moteur NTT 32 bits en base `10⁸` (`261 234 551 ≤ 9 · 2²⁵ = 301 989 888` limbes `Uint32Array` à `10B`), avec radix mixte `{1, 3, 9} · 2ᵏ` et multiplication de Montgomery 32 bits exacte en `Math.imul` / flottants 53 bits sans `BigInt` dans la boucle chaude.

| Premier | Valeur décimale | Forme hexadécimale et factorisation | Racine primitive `g` | `-P⁻¹ mod 2³²` | `R² mod P` |
|---|---:|---|---:|---:|---:|
| `P1` | `1 811 939 329` | `0x6c000001` = `54 · 2²⁵ + 1` = `27 · 2²⁶ + 1` | `13` | `1 811 939 327` | `959 408 210` |
| `P2` | `2 113 929 217` | `0x7e000001` = `63 · 2²⁵ + 1` | `5` | `2 113 929 215` | `2 111 798 781` |
| `P3` | `2 717 908 993` | `0xa2000001` = `81 · 2²⁵ + 1` | `5` | `2 717 908 991` | `2 541 023 286` |

- **Marge dynamique** : `P1 · P2 · P3 ≈ 1,0410 × 10²⁸`. Au dernier produit à `10B`, chaque opérande compte ≈ `130 617 276` limbes en base `10⁸`, pour un coefficient maximal `(10⁸ − 1)² × 130 617 276 ≈ 1,306 × 10²⁴` (marge `≈ 7 970×`).
- **Parallélisme synchrone à coût nul au démarrage** : `worker_threads` et `os` sont chargés paresseusement via `process.getBuiltinModule` uniquement au-delà du seuil NTT, avec `SharedArrayBuffer`, `Atomics.wait`/`Atomics.notify` et `unref()`, préservant `PERF-TS-9` et `PERF-TS-11`.
- **Streaming `stdout`** : en deçà de 64 Mio (dont `--list 10000` et jusqu'à `100M`), la CLI écrit toujours en un seul appel `latin1` (`PERF-TS-6`); au-delà (`1B` et `10B`), elle diffuse par tranches `latin1` depuis les limbes base `10⁸` via `asciiTable()` mis en cache.

### Python (CPython) — `decimal.Decimal` (`libmpdec`) et écriture par tranches

- `_decimal` (`libmpdec`, intégré à CPython sans dépendance) fournit déjà une NTT C en base `10¹⁹` jusqu'à `MAX_PREC`, rendant `F(10B)` calculable sans moteur maison.
- Pour toute ligne dépassant `WRITE_CHUNK = 1 048 576` caractères (1 Mio), `main()` écrit par tranches `line[pos : pos + WRITE_CHUNK]` suivies de `"\n"`, éliminant la concaténation `line + "\n"` qui dupliquait `2,09 Go` en `4,2 Go`, tout en conservant `LINES_PER_WRITE = 50` pour `--list` (`PERF-PY-22`).
- Les grands temporaires de `_fast`, `_matrix` et `compute` sont libérés avant les opérations suivantes afin de réduire la RAM pic. Dans `python/test_fib.py`, `digit_count(n)` passe en `Decimal(prec=50)` car `math.log10` en `float64` dérivait de 7 chiffres à `10B` (`2 089 876 396` au lieu de `2 089 876 403`).

## Harnais et certification en streaming (`contracts/echelle.ts`)

- **`contracts/lancement.ts`** : `maxBuffer` de `launch` passe de `256 Mio` à `512 Mio`; ajout de `launchStream(id, args, onChunk, { env, root, timeout })` basé sur `spawn` (délai par défaut 30 min, `stdio: ['ignore', 'pipe', 'pipe']`, paquets `Buffer` bruts transmis à `onChunk` sans chaîne V8 globale, `stderr` en `latin1`, chronomètre `process.hrtime.bigint()`), gardé par `HAR-9`.
- **`contracts/cli.test.ts`** : `CLI-I12`/`I13` vérifient le refus de `10 000 000 001`; `CLI-T12`/`T13` calculent `mod 2048` et `mod 1000` en `O(1)` grâce à `2¹¹ | 10¹¹` et `10³ | 10³`; ajout de `CLI-T15` (`10 000 000`, 2 089 877 chiffres, `top20`, `last20`, Pisano et divisibilité par `F(2000)`); ajout de `HAR-9`, `HAR-10` et `HAR-11`.
- **`contracts/differentiel.ts`** : `TERMS` remplace `1 000 001` par `10 000 000 001` pour éprouver le refus hors-borne en 0 ms sans lancer `F(10B)`.
- **`contracts/echelle.ts` (`npm run echelle`)** : outil de certification dédié (hors `check*` et `contract`, sans aucun lien avec `differentiel.ts` pour `HAR-6`), exécutant les implémentations en série via `launchStream` sur `1M`, `10M`, `100M`, `1B` et `10B`. En mémoire constante `O(1)` (tampon de `50 × 18 = 900` octets), il vérifie sur chaque flux :
  1. `code === 0` (`X-1`) et `stderr` conforme à `/^fast [0-9]+\.[0-9]{3} ms\n$/` (`X-3`);
  2. format strict `^[1-9][0-9]*\n$` sur les octets bruts (`X-4`);
  3. nombre exact de chiffres, `top20` et `last20` (vérifiés par Binet haute précision et exponentiation modulaire `mod 10²⁰`);
  4. divisibilité exacte par `F(2000)` de `oracle.ts` accumulée en streaming par tranches multiples de 18 chiffres;
  5. résidus indépendants `mod 1 000 000 007` et `mod 998 244 353` comparés à une exponentiation matricielle modulaire `O(log n)` en `BigInt`;
  6. digest `SHA-256` intégral de `stdout` et parité bit-à-bit entre toutes les implémentations.

## Considered Options

- **Maintenir la borne à `1 000 000`** : refusé; ne démontre ni le passage en `O(N log N)` ni la maîtrise mémoire jusqu'à plusieurs gigaoctets de sortie décimale dans les quatre langages.
- **Dépendances natives externes (`GMP`, `gmpy2`, `rug`, `rayon`)** : refusé; contraire à l'ADR-0001 et à l'ADR-0004 (zéro nouvelle dépendance externe, bibliothèque standard pure).
- **Calculer en binaire puis convertir en décimal à `10B`** : impossible sous V8 (`BigInt` plafonné à 2³⁰ bits) et pénalisant en Go/Rust (conversion binaire → décimal en `O(N log² N)` plus lente que le calcul et coûteuse en RAM); la NTT directement en base décimale (`10¹⁸` / `10⁸`) rend la mise en forme linéaire `O(N)` en streaming.
- **Parallélisme Python par `concurrent.interpreters` (PEP 734)** : écarté après mesure empirique sur `_decimal` (`3,095 s` en multi-interpréteurs contre `3,083 s` en séquentiel) — le surcoût de transfert et de coordination entre sous-interpréteurs annule le parallélisme de deux produits indépendants; le chemin séquentiel `libmpdec` reste plus simple et au moins aussi rapide.
- **Capture complète de `stdout` dans `spawnSync` pour certifier `10B`** : impossible sous V8 (`2,09 Go > MAX_STRING_LENGTH ≈ 512 Mio`) et gourmand en mémoire; remplacé par `launchStream` et `StreamVerifier` en mémoire constante `O(1)`.
- **Inclure `100M`–`10B` dans `npm run check` / `npm run contract`** : refusé; `npm run check` doit rester rapide (quelques secondes) avec `CLI-T15` à `10M`, tandis que la certification lourde `1M`–`10B` vit dans `npm run echelle`.

## Consequences

- `MAX_TERM` vaut désormais `10 000 000 000` dans les quatre CLI et le contrat; `npm run contract` passe de 414 à **421 tests** (`6` ORA + `15` harnais + `4 × 100` CLI).
- Le démarrage des quatre CLI sur les petits indices (`petit (10)`, `100000`) reste inchangé grâce au chargement/initialisation paresseux des moteurs NTT et des workers.
- Les algorithmes `iterative` et `all` restent autorisés jusqu'à `MAX_TERM` mais demeurent en `O(n²)` par définition (F2, F8); seuls `fast` et `matrix` visent le passage à l'échelle jusqu'à 10 milliards.
- Les tableaux de mesures ci-dessous sont réservés aux mesures finales en série sur machine au repos après fusion sur `main`.

## Mesures finales et certification (`integrator`)

<!-- À remplir par integrator après fusion des 5 branches et exécution en série sur machine au repos -->

### Banc d'essai (`npm run bench -- --runs 15`, 8 scénarios)

| Scénario | Go (ms) | Rust (ms) | TypeScript (ms) | Python (ms) |
|---|---:|---:|---:|---:|
| petit (`10`) | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| terme `100000` (`fast`) | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| terme `1000000` (`fast`) | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| terme `999999` (`fast`, impair) | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| `--algo matrix 100000` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| `--algo iterative 100000` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| `--algo all 100000` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| `--list 10000` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |

### Certification à l'échelle (`npm run echelle`, `1M` à `10B`)

| Indice `N` | Chiffres | `top20` | `last20` | Go (`--time` / total) | Rust (`--time` / total) | TS (`--time` / total) | Python (`--time` / total) | Empreinte SHA-256 certifiée (parité 4/4) |
|---:|---:|---|---|---:|---:|---:|---:|---|
| `1 000 000` | `208 988` | `19532821287077577316` | `68996526838242546875` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à certifier)* |
| `10 000 000` | `2 089 877` | `11298343782253997603` | `86998673686380546875` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à certifier)* |
| `100 000 000` | `20 898 764` | `47371034734563369625` | `06082642167760546875` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à certifier)* |
| `1 000 000 000` | `208 987 640` | `79523178745546834678` | `03172326981560546875` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à certifier)* |
| `10 000 000 000` | `2 089 876 403` | `14135212296147024564` | `99069175119560546875` | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à certifier)* |

### Coûts et gardes après fusion

| Indicateur | Go | Rust | TypeScript | Python | Contrat / harnais |
|---|---:|---:|---:|---:|---:|
| Lignes prod (`wc -l`) | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* | *(à mesurer)* |
| Gardes `PERF-*` / `HAR-*` | *(à compter)* | *(à compter)* | *(à compter)* | *(à compter)* | `HAR-1` à `HAR-11` (`15` tests) |
