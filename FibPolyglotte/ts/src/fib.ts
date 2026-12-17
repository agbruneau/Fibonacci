// Calcule les termes de la suite de Fibonacci : BigInt jusqu'à NTT_FROM, NTT binaire base 2^26 au-delà,
// et additions binaires en place sur tampons roulants Uint32Array (base 2^32) pour les listes en streaming.
import { base26ToHex, base26ToWords32, bigIntToWords32, bitLenWords32 } from './fibc.ts';
import {
  computeDoublingBinary,
  computeDoublingPairBinary,
  computeMatrixBinary,
  disposeNttPool,
  type BinarySink,
} from './ntt.ts';

export type Algo = 'iterative' | 'matrix' | 'fast';
export type { BinarySink };
export { disposeNttPool };

// Seuil où le NTT binaire base 2^26 prend le relais de V8 BigInt (et élimine la limite V8 BigInt de 2^30 bits jusqu'à 10^10).
export const NTT_FROM = 8_000_000;
// Borne sûre pour fibPair(n) en BigInt V8 (limite V8 = 2^30 bits ; F(1 546 000 001) < 2^30 bits). Au-delà, utiliser fibPairBinary(n).
export const MAX_BIGINT_INDEX = 1_546_000_000;

// Applique la définition indice par indice, avec deux termes consécutifs en mémoire.
function iterative(n: number): bigint {
  let [a, b] = [0n, 1n];
  // V8 n'alloue pas le tableau du pas : la variable temporaire ou deux additions par tour ne gagnent rien (mesuré).
  for (let i = 0; i < n; i++) [a, b] = [b, a + b];
  return a;
}

// [[1,1],[1,0]]^k = [[F(k+1), F(k)], [F(k), F(k-1)]] est symétrique : trois coefficients (a, b, c) suffisent.
// Du poids fort au poids faible : un carré par bit, puis un bit à 1 multiplie par Q, ce qui ne coûte que des additions.
function matrix(n: number, out?: BinarySink): bigint {
  if (out !== undefined && n >= NTT_FROM) {
    computeMatrixBinary(n, out);
    return 0n;
  }
  let [a, b, c] = [1n, 0n, 1n]; // k = 0 : la matrice identité
  const bits = n.toString(2);
  // Parcours par indice sur bits : évite slice() et l'itérateur de chaîne, sans aucun opérateur bitwise 32 bits sur n.
  for (let i = 0; i < bits.length - 1; i++) {
    // Trois carrés, aucun produit : le nouveau b = a' − c' = a² − c² = b(a + c), avec les anciens a, b, c et a − c = b.
    const [aa, bb, cc] = [a * a, b * b, c * c];
    [a, c] = [aa + bb, bb + cc];
    b = a - c;
    if (bits.charCodeAt(i) === 49) [a, b, c] = [a + b, a, b]; // fois [[1,1],[1,0]]
  }
  // Dernier bit : seul F(n) est utile. À 0, b·(a + c); à 1, identité de Cassini a·(a + c) − (−1)^k (un seul produit au lieu de deux carrés).
  return bits.charCodeAt(bits.length - 1) === 48
    ? b * (a + c)
    : a * (a + c) + (bits.length > 1 && bits.charCodeAt(bits.length - 2) === 49 ? 1n : -1n);
}

// Doublement rapide par la suite de Lucas L : F(2k) = F(k)·L(k) et L(2k) = L(k)² − 2(−1)^k, du poids fort au faible.
// Un bit à 1 avance d'un cran : F(m+1) = (F(m) + L(m)) / 2 et L(m+1) = (5F(m) + L(m)) / 2, des divisions exactes.
function fast(n: number, out?: BinarySink): bigint {
  if (out !== undefined && n >= NTT_FROM) {
    computeDoublingBinary(n, out);
    return 0n;
  }
  const bits = n.toString(2);
  let f = 0n; // F(k)
  let l = 2n; // L(k)
  let sign = 1n; // (-1)^k
  // Parcours par indice sur bits : évite slice() et l'itérateur de chaîne, sans aucun opérateur bitwise 32 bits sur n.
  for (let i = 0; i < bits.length - 1; i++) {
    const even = f * l; // F(2k)
    const lucas = l * l - 2n * sign; // L(2k)
    if (bits.charCodeAt(i) === 48) [f, l, sign] = [even, lucas, 1n];
    else [f, l, sign] = [(even + lucas) >> 1n, (5n * even + lucas) >> 1n, -1n];
  }
  // Dernier bit : à 0, F(2k) = F·L; à 1, F(2k+1) = (L·(F + L) − 2(−1)^k) / 2, un seul produit au lieu de deux.
  return bits.charCodeAt(bits.length - 1) === 48 ? f * l : (l * (f + l) - 2n * sign) >> 1n;
}

function checkIndex(n: number): void {
  // Number.isSafeInteger rejette aussi les entiers >= 2^53 où i++ bouclerait à l'infini et toString(2) perdrait des bits.
  if (!Number.isSafeInteger(n) || n < 0) throw new RangeError(`indice invalide : ${n}`);
}

/** Rend la paire [F(n), F(n+1)] en limbes base 2^26 par doublement rapide NTT (sans limite V8 BigInt, jusqu'à 10B). */
export function fibPairBinary(n: number): [Uint32Array, Uint32Array] {
  checkIndex(n);
  return computeDoublingPairBinary(n);
}

/** Rend la paire [F(n), F(n+1)] en O(log n) par doublement rapide (amorce des plages A..B).
 * Bascule sur le moteur NTT binaire à partir de NTT_FROM, et rejette au-delà de MAX_BIGINT_INDEX (utiliser fibPairBinary). */
export function fibPair(n: number): [bigint, bigint] {
  checkIndex(n);
  if (n === 0) return [0n, 1n];
  if (n > MAX_BIGINT_INDEX) {
    throw new RangeError(`indice hors limite BigInt (<= ${MAX_BIGINT_INDEX}, utiliser fibPairBinary) : ${n}`);
  }
  if (n >= NTT_FROM) {
    const [f0, f1] = computeDoublingPairBinary(n);
    return [BigInt(`0x${base26ToHex(f0, f0.length)}`), BigInt(`0x${base26ToHex(f1, f1.length)}`)];
  }
  const bits = n.toString(2);
  let f = 0n;
  let f1 = 1n;
  for (let i = 0; i < bits.length; i++) {
    const c = f * (2n * f1 - f);
    const d = f * f + f1 * f1;
    if (bits.charCodeAt(i) === 48) {
      f = c;
      f1 = d;
    } else {
      f = d;
      f1 = c + d;
    }
  }
  return [f, f1];
}

/** Diffuse F(start) … F(end) en O(N) RAM par additions binaires en place sur deux tampons roulants Uint32Array (base 2^32).
 * Aucune allocation par terme; les tampons passés à onTerm sont réutilisés au tour suivant. */
export function streamFibRange(
  start: number,
  end: number,
  onTerm: (n: number, limbs: Uint32Array, len: number, bitLen: number) => void,
): void {
  checkIndex(start);
  checkIndex(end);
  if (start > end) throw new RangeError(`plage invalide : ${start}..${end}`);

  // Capacité en mots u32 pour F(end + 1) : log2(phi) < 0,694242. Arrondie au pair supérieur pour alignement 64 bits.
  const rawCap = end <= 1 ? 2 : Math.ceil(((end + 1) * 0.694242) / 32) + 4;
  const wordsCap = rawCap + (rawCap & 1);
  const a = new Uint32Array(wordsCap);
  let lenA = 0;

  if (start === end && start >= NTT_FROM) {
    const sink: BinarySink = {};
    computeDoublingBinary(start, sink);
    lenA = base26ToWords32(sink.limbs!, sink.len!, a);
    onTerm(start, a, lenA, bitLenWords32(a, lenA));
    return;
  }

  const b = new Uint32Array(wordsCap);
  let lenB = 1;

  if (start === 0) {
    b[0] = 1;
  } else if (start < NTT_FROM) {
    const [f0, f1] = fibPair(start);
    lenA = bigIntToWords32(f0, a);
    lenB = bigIntToWords32(f1, b);
  } else {
    const [f0, f1] = computeDoublingPairBinary(start);
    lenA = base26ToWords32(f0, f0.length, a);
    lenB = base26ToWords32(f1, f1.length, b);
  }

  onTerm(start, a, lenA, bitLenWords32(a, lenA));
  if (start === end) return;
  onTerm(start + 1, b, lenB, bitLenWords32(b, lenB));

  let len = lenB; // F(i+1) >= F(i) pour tout i >= 0, donc lenB >= lenA
  const addInPlace = (x: Uint32Array, y: Uint32Array): void => {
    let carry = 0;
    for (let k = 0; k < len; k++) {
      // 2 * (2^32 - 1) + 1 = 2^33 - 1 << 2^53 : exact en IEEE-754.
      const sum = x[k] + y[k] + carry;
      x[k] = sum >>> 0;
      carry = sum > 0xffffffff ? 1 : 0;
    }
    if (carry !== 0) {
      x[len] = 1;
      len++;
    }
  };

  for (let i = start + 2; i <= end; i += 2) {
    addInPlace(a, b); // F(i)
    onTerm(i, a, len, (len - 1) * 32 + (32 - Math.clz32(a[len - 1])));
    if (i < end) {
      addInPlace(b, a); // F(i+1)
      onTerm(i + 1, b, len, (len - 1) * 32 + (32 - Math.clz32(b[len - 1])));
    }
  }
}

/** F(0) … F(n) en BigInt binaire pur (sans aucune conversion base 10). */
export function fibList(n: number): bigint[] {
  checkIndex(n);
  const terms = new Array<bigint>(n + 1);
  terms[0] = 0n;
  if (n >= 1) terms[1] = 1n;
  let a = 0n;
  let b = 1n;
  for (let i = 2; i <= n; i++) {
    const next = a + b;
    terms[i] = next;
    a = b;
    b = next;
  }
  return terms;
}

// Exportée pour les seules gardes (PERF-TS-10, PERF-TS-12) : les tests du nom lisent la table, les espions de ces deux gardes y écrivent.
// Lecture seule par le type seulement (aucun coût à l'exécution) : une affectation `algos.matrix = …` est une erreur de
// `tsc`, et seuls ces espions la convertissent en `Record` pour écrire. Pas de `Object.freeze` : il ferait rougir les
// espions à tort.
export const algos: Readonly<Record<Algo, (n: number, out?: BinarySink) => bigint>> = { iterative, matrix, fast };

/** Rend F(n) par l'algorithme algo (ou remplit out en base 2^26 au-delà de NTT_FROM).
 * Lève TypeError pour un algorithme inconnu, RangeError pour un indice qui n'est pas un entier sûr >= 0. */
export function fib(n: number, algo: Algo, out?: BinarySink): bigint {
  if (!Object.hasOwn(algos, algo)) throw new TypeError(`algorithme inconnu : ${algo}`);
  checkIndex(n);
  return algos[algo](n, out);
}
