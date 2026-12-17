# Contrat commun

> **Monorepo [`agbruneau/Fibonacci`](../../README.md)** · [Architecture globale](../../architecture/README.md) · [Atlas interactif](../../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](../README.md) › **`contracts/` (ici)** · [`FibGPU/`](../../FibGPU/README.md) · [`FibCPUGPU/`](../../FibCPUGPU/README.md) · [`cockpit/` (Web Cockpit)](../../cockpit/README.md) · [`tests/` (Suite consolidée)](../../tests/README.md)

- `oracle.fibc` : l'oracle binaire canonique (F(0) à F(2000)), concaténation de 2 001 trames `"FIBC"` v1 little-endian (229 464 octets, zéro base 10).
- `generer_oracle.py` : génère l'oracle binaire par la formule de Binet en virgule fixe binaire (`math.isqrt`, zéro `decimal` : `python contracts/generer_oracle.py`).
- `oracle.ts` : lecture, décodage `"FIBC"` v1 et vérification de l'oracle (`ORA-01` à `ORA-06`), partagée par `cli.test.ts` et `echelle.ts`. `terms()` (`readonly bigint[]`) et `rawFrames()` (`readonly Buffer[]`) mettent en cache et gèlent (`Object.freeze`) leurs tableaux.
- `lancement.ts` : le seul lieu des commandes de build et de lancement des quatre CLI (PRD § 5), utilisé par `cli.test.ts`, `bench.ts`, `differentiel.ts` et `echelle.ts`.
  - `IDS`, `dirOf`, `present`, `ROOT`, `command`, `build`, `launch` (`maxBuffer` 512 Mio), `launchStream` (flux `Buffer` brut asynchrone sans limite `maxBuffer`), `hostProvenance`, `resolve`, `extract`, `decimalInt`, `revisionArg`, `shown`.
- `cli.test.ts` : le test de contrat (**557 tests** : `134` cas CLI × 4 langages + `6` ORA + `15` HAR). `node contracts/cli.test.ts [go|rust|ts|py …]` vérifie `oracle.fibc`, les 15 tests du groupe harnais (`HAR-1` à `HAR-11` + sonde `CLI-V04`), et joue tous les cas CLI sur chaque implémentation :
  - sortie binaire canonique `"FIBC"` v1 par défaut (termes `0..10M`, listes `--list N`, `--list A..B`, `--list n1,n2,...`, borne `MAX_LIST = 100 000`);
  - sortie exponentielle `O(1)` canonique (`--exp` / `--format exp`, `--precision P` avec `1 <= P <= 34`, half-to-even, report `9.999... → 1.000...`, listes `--list --exp`);
  - mode `--format none` (calcul pur sans écriture sur `stdout`);
  - erreurs d'usage (code 2, ASCII strict sur `stderr`) et durées `--time`.
- `bench.ts` : le banc d'essai (ADR-0004 / ADR-0006), incluant `liste 10000 (bin)`, `liste 10000 (exp)` et `liste 10000 (none)`, la provenance CPU/SHA dans l'en-tête, ainsi que l'A/B apparié (`--contre REF`) et `--nettoyer`.
- `differentiel.ts` : la boucle différentielle (hors `check*` et `contract`, gardée par `HAR-6`). Compare `stdout` à l'octet (trames `"FIBC"` v1 ou lignes `--exp`), `stderr` et code de sortie sur les 4 dimensions (`grammaire`, `valeurs`, `environnement`, `descripteurs`).
- `echelle.ts` : l'outil de certification à l'échelle en flux continu binaire `"FIBC"` v1 (`npm run echelle`, mémoire constante `O(1)`). Applique les paliers certifiés par langage (`CERTIFIED_MAX_N` : `go`/`rust` `10B`, `ts` `1B`, `py` `10M`, surchargeable via `--all`), imprime CPU/SHA et vérifie l'en-tête 24 octets (`bitlen <= 2^61`), la normalisation du limbe de tête, `bitlen`, `low64 = F(n) mod 2⁶⁴`, la divisibilité par `F(2000)`, les résidus `mod 1 000 000 007` et `mod 998 244 353`, la parité SHA-256 bit-à-bit inter-langages et la sortie `--exp` sur `1M..10B`.
