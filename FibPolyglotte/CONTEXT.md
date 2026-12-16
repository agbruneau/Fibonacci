# Fib

> **Monorepo [`agbruneau/Fibonacci`](../README.md)** · [Architecture globale](../architecture/README.md) · [Atlas interactif](../architecture/atlas/README.md) · [`FibCPU/` (FibCalc)](../FibCPU/README.md) · [`FibPolyglotte/` (Fib)](README.md) › **`CONTEXT.md` (ici)** · [`FibGPU/`](../FibGPU/README.md) · [`FibCPUGPU/`](../FibCPUGPU/README.md) · [`cockpit/` (Web Cockpit)](../cockpit/README.md) · [`tests/` (Suite consolidée)](../tests/README.md)

Calcul exact des termes de la suite de Fibonacci, réalisé quatre fois (Go, Rust, TypeScript, Python) derrière un même contrat 100 % binaire (`"FIBC"` v1, [ADR-0006](docs/adr/0006-elimination-base-10-et-listes-binaires.md)), pour explorer des pratiques d'ingénierie assistée par agents.

## Suite et termes

**Suite de Fibonacci** :
La suite infinie F(0), F(1), F(2), … définie par F(0) = 0, F(1) = 1 et F(n) = F(n−1) + F(n−2).
_Avoid_ : série, séquence

**Indice** :
L'entier n ≥ 0 qui désigne une position dans la suite de Fibonacci.
_Avoid_ : rang, position, N-ième

**Terme** :
Le nombre F(n) à un indice donné, toujours un entier exact.
_Avoid_ : valeur, résultat, nombre

**Liste** :
Une suite finie de termes demandée par `--list` en streaming `O(N)` RAM : préfixe `0..N` (`--list N`), plage contiguë `A..B` (`--list A..B`, initialisée en `O(log A)`), ou liste d'indices arbitraires (`--list n1,n2,...`), émise en trames `"FIBC"` v1 concaténées (`--format bin`), en notation exponentielle (`--exp`) ou sans sortie (`--format none`), avec borne `MAX_LIST = 100 000` (ADR-0006).
_Avoid_ : suite (réservé à la suite infinie), séquence, préfixe

**`"FIBC"` v1** :
Le format binaire canonique little-endian par défaut sur `stdout` (partagé avec `FibCPU`, `FibGPU` et `FibCPUGPU`) : en-tête fixe de 24 octets (`"FIBC"`, `version = 1`, `n`, `bitlen`) suivi de `⌈bitlen / 64⌉` limbs `uint64_le` normalisés sans zéro de tête (ADR-0006).
_Avoid_ : sortie décimale brute, format texte par défaut

**Format exponentiel (`--exp` / `--format exp`)** :
La représentation humaine ASCII `O(1)` sur demande (`--precision P` de `1` à `34`, défaut `7`), arrondie half-to-even en arithmétique entière pure sans `float64` ni conversion base 10 complète (ADR-0006).
_Avoid_ : float64, notation approximative

**Borne** :
Le plus grand indice accepté, plus bas pour une liste que pour un terme seul.
_Avoid_ : limite, maximum

## Calcul

**Algorithme** :
Une méthode de calcul d'un terme : `iterative`, `matrix` ou `fast`.
_Avoid_ : méthode, mode, stratégie, calculateur

**Itératif** (`iterative`) :
L'algorithme qui applique la définition indice par indice, avec deux termes consécutifs en mémoire.
_Avoid_ : naïf, linéaire

**Matriciel** (`matrix`) :
L'algorithme qui élève la matrice [[1,1],[1,0]] à la puissance n par carrés successifs.
_Avoid_ : puissance de matrice

**Doublement rapide** (`fast`) :
L'algorithme qui double l'indice à chaque bit de n, du poids fort au poids faible : de F(k) à F(2k), puis F(2k+1) si le bit vaut 1. Il s'appuie sur des termes voisins, F(k−1) ou F(k+1), ou sur le nombre de Lucas L(k).
_Avoid_ : fast doubling, doubling, rapide

**Comparaison** (`all`) :
Le calcul d'un même terme par les trois algorithmes, suivi de la vérification qu'ils concordent. Ce n'est pas un algorithme.
_Avoid_ : benchmark, mode all

**Discordance** :
Le cas où deux algorithmes d'une même implémentation rendent des termes différents pour le même indice.
_Avoid_ : mismatch, incohérence

**Écart** :
Ce qu'une implémentation produit (stdout, stderr ou code de sortie) autrement que le contrat l'exige, ou autrement qu'une autre implémentation pour les mêmes arguments, dans un cas que le contrat couvre.
_Avoid_ : divergence, bug

## Vérification

**Oracle** :
La table binaire canonique `contracts/oracle.fibc` (2 001 trames `"FIBC"` v1 pour F(0) à F(2000), générée en virgule fixe binaire par `contracts/generer_oracle.py` sans `decimal` et vérifiée par la définition de la suite). Elle coïncide avec la suite A000045 de l'OEIS.
_Avoid_ : golden, fixture, valeurs attendues, `b000045.txt`

**Contrat** :
Le comportement observable que les quatre implémentations doivent partager à l'octet près : sorties, erreurs et codes de sortie.
_Avoid_ : spec CLI, interface

**Implémentation** :
L'une des quatre réalisations de Fib, une par langage.
_Avoid_ : port, version, variante

**Test de garde** :
Un test propre à une implémentation, hors du catalogue de cas, qui protège ce que les cas du catalogue ne peuvent pas éprouver : une optimisation (ADR-0004), un correctif, ou une exigence que le contrat ne sait pas provoquer.
_Avoid_ : test de performance

**Contrôle du harnais** :
Un test du harnais lui-même, qui ne lance aucune implémentation et rougit quand le harnais ferait passer un cas à vide ou fausserait une mesure. Le harnais est le code qui compile et lance les quatre CLI (y compris en flux continu par `launchStream`), pour le contrat, le banc d'essai, la boucle différentielle et la certification à l'échelle.
_Avoid_ : test de garde, test du runner

**Banc d'essai** :
La mesure du temps de réponse de chaque implémentation sur des scénarios fixes : temps total du processus et durée de calcul rapportée par `--time`, en médianes.
_Avoid_ : benchmark

**A/B apparié** :
Le banc d'essai joué contre une révision (`--contre REF`) : la révision et l'arbre de travail se lancent en alternance, et l'écart retenu est la médiane des différences par paire, sur le seul temps total, 100 paires par défaut, toujours en nombre pair pour que chaque côté parte le premier aussi souvent (la médiane d'un nombre pair de valeurs est la moyenne des deux éléments centraux). Il tranche des écarts que les médianes de deux passes séparées noient dans leur bruit.
_Avoid_ : benchmark comparatif, deux passes du banc

**Travail de démarrage** :
Un changement qui touche ce que la CLI fait avant de calculer : imports, chargement des modules, point d'entrée, préparation des flux. Son effet se mesure par l'A/B apparié (ADR-0004).
_Avoid_ : cold start

**Boucle différentielle** :
L'outil de recherche (`npm run differentiel`) qui lance les implémentations d'une même révision sur les mêmes entrées et regroupe celles dont les sorties diffèrent. Elle n'a ni référence, ni majorité, ni attendu : elle trouve un écart, que le PRD § 4 puis un cas du catalogue tranchent. Elle reste hors de `check` et du contrat (ADR-0001).
_Avoid_ : fuzzing, oracle par vote

**Certification à l'échelle** :
L'outil de vérification en flux continu à mémoire constante (`npm run echelle`, ADR-0005 / ADR-0006) qui valide les implémentations en série jusqu'à la borne `10 000 000 000` (de `1M` à `10B`) sur le flux binaire canonique `"FIBC"` v1 par faits mathématiques indépendants (`bitlen`, `low64 = F(n) mod 2⁶⁴`, normalisation du limbe de tête, divisibilité par `F(2000)`, résidus modulaires `mod 1 000 000 007` et `mod 998 244 353`), parité SHA-256 bit-à-bit entre langages et vérification `--exp`. Elle reste séparée de `check`, de `contract` et de la boucle différentielle (`HAR-6`).
_Avoid_ : benchmark massif, test de charge
