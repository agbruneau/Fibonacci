// Formatage en notation scientifique O(1) en arithmétique entière pure (zéro float64/Math.log10, zéro base 10 sur x).
// Contrat exact : 0 -> "0", sinon <d0>.<d1..d_{P-1}>e+<exp> (ou <d0>e+<exp> si P == 1), <exp> >= 2 chiffres,
// arrondi half-to-even, 1 <= P <= 34 (défaut 7), report 9.999... -> 1.000...e+(e+1).
import { bitLenBigInt } from './fibc.ts';

export const DEFAULT_PRECISION = 7;
export const MIN_PRECISION = 1;
export const MAX_PRECISION = 34;

// floor(log10(2) * 2^64) : borne inférieure stricte sur log10(2) garantissant e0 <= floor(log10(x)) <= e0 + 1.
const LOG10_2_Q64 = 0x4d104d427de7fbccn;
const FAST_M = 224; // couvre W = 128 (P <= 24) et W = 192 (P > 24) avec M = W + 32 bits

// Table exacte 10^0 .. 10^39 (couvre tout entier <= 128 bits, car 2^128 - 1 < 10^39).
const POW10: readonly bigint[] = (() => {
  const arr = new Array<bigint>(40);
  arr[0] = 1n;
  for (let i = 1; i < 40; i++) arr[i] = arr[i - 1] * 10n;
  return arr;
})();

type Interval = { readonly lo: bigint; readonly hi: bigint; readonly shift: number };

let pow5Table224: readonly Interval[] | undefined;

function checkPrecision(precision: number): void {
  if (!Number.isInteger(precision) || precision < MIN_PRECISION || precision > MAX_PRECISION) {
    throw new RangeError(`précision invalide : ${precision} (${MIN_PRECISION}..${MAX_PRECISION})`);
  }
}

// Longueur en bits sans allocation de chaîne pour tout entier < 2^512 (boucle chaude pow5 à M = 224).
function bitLenFast(x: bigint): number {
  if (x === 0n) return 0;
  if (x >= 1n << 512n) return bitLenBigInt(x);
  let bits = 0;
  let v = x;
  if (v >= 1n << 256n) {
    v >>= 256n;
    bits += 256;
  }
  if (v >= 1n << 128n) {
    v >>= 128n;
    bits += 128;
  }
  if (v >= 1n << 64n) {
    v >>= 64n;
    bits += 64;
  }
  if (v >= 1n << 32n) {
    v >>= 32n;
    bits += 32;
  }
  return bits + (32 - Math.clz32(Number(v)));
}

function mulInterval(a: Interval, b: Interval, mBits: number): Interval {
  let lo = a.lo * b.lo;
  let hi = a.hi * b.hi;
  let shift = a.shift + b.shift;
  const bl = bitLenFast(lo);
  if (bl > mBits) {
    const sh = bl - mBits;
    const shBig = BigInt(sh);
    lo >>= shBig;
    hi = (hi + (1n << shBig) - 1n) >> shBig;
    shift += sh;
  }
  return { lo, hi, shift };
}

function getPow5Table224(): readonly Interval[] {
  if (pow5Table224 !== undefined) return pow5Table224;
  const tbl = new Array<Interval>(32);
  tbl[0] = { lo: 5n, hi: 5n, shift: 0 };
  for (let i = 1; i < 32; i++) tbl[i] = mulInterval(tbl[i - 1], tbl[i - 1], FAST_M);
  pow5Table224 = tbl;
  return tbl;
}

// Encadrement d'intervalle à arrondi dirigé lo * 2^shift <= 5^k <= hi * 2^shift en mBits bits.
function pow5Interval(k: number, mBits: number): Interval {
  let acc: Interval = { lo: 1n, hi: 1n, shift: 0 };
  if (k === 0) return acc;
  if (mBits === FAST_M && k <= 0xffffffff) {
    const tbl = getPow5Table224();
    let e = k;
    let bit = 0;
    while (e > 0) {
      if ((e & 1) !== 0) acc = mulInterval(acc, tbl[bit], FAST_M);
      e = Math.floor(e / 2);
      bit++;
    }
    return acc;
  }
  let base: Interval = { lo: 5n, hi: 5n, shift: 0 };
  let e = k;
  while (e > 0) {
    if (e % 2 === 1) acc = mulInterval(acc, base, mBits);
    e = Math.floor(e / 2);
    if (e > 0) base = mulInterval(base, base, mBits);
  }
  return acc;
}

function pow10Big(k: number): bigint {
  if (k < POW10.length) return POW10[k];
  let r = 1n;
  let b = 10n;
  let e = k;
  while (e > 0) {
    if (e % 2 === 1) r *= b;
    e = Math.floor(e / 2);
    if (e > 0) b *= b;
  }
  return r;
}

// Arrondi half-to-even de u / 2^F (fonction monotone de u).
function rhe(u: bigint, fracBits: number): bigint {
  const fBig = BigInt(fracBits);
  const q = u >> fBig;
  const mask = (1n << fBig) - 1n;
  const rem = u & mask;
  const half = 1n << BigInt(fracBits - 1);
  return rem > half || (rem === half && (q & 1n) === 1n) ? q + 1n : q;
}

// Formate un entier positif non signé en chiffres ASCII (au moins 2 chiffres pour l'exposant).
function formatExpNumber(e: number): string {
  if (e < 10) return `0${String.fromCharCode(0x30 + e)}`;
  if (e < 100) {
    const hi = Math.floor(e / 10);
    return String.fromCharCode(0x30 + hi, 0x30 + (e - hi * 10));
  }
  const codes: number[] = [];
  let v = e;
  while (v > 0) {
    const q = Math.floor(v / 10);
    codes.push(0x30 + (v - q * 10));
    v = q;
  }
  codes.reverse();
  return String.fromCharCode(...codes);
}

// Formate la mantisse finale q (10^(P-1) <= q < 10^P, au plus 34 chiffres) et l'exposant e >= 0.
function formatMantissaExp(q: bigint, precision: number, exp: number): string {
  const codes = new Array<number>(precision === 1 ? 1 : precision + 1);
  if (precision <= 15) {
    let v = Number(q);
    for (let i = precision - 1; i >= 1; i--) {
      const next = Math.floor(v / 10);
      codes[i + 1] = 0x30 + (v - next * 10);
      v = next;
    }
    codes[0] = 0x30 + v;
    if (precision > 1) codes[1] = 0x2e; // '.'
  } else {
    let v = q;
    for (let i = precision - 1; i >= 1; i--) {
      const next = v / 10n;
      codes[i + 1] = 0x30 + Number(v - next * 10n);
      v = next;
    }
    codes[0] = 0x30 + Number(v);
    codes[1] = 0x2e; // '.'
  }
  return `${String.fromCharCode(...codes)}e+${formatExpNumber(exp)}`;
}

// Chemin exact pour tout entier non nul de <= 128 bits.
function formatExpSmall(x: bigint, precision: number): string {
  // Recherche binaire de e dans 0..38 tel que 10^e <= x < 10^(e+1).
  let lo = 0;
  let hi = 38;
  while (lo < hi) {
    const mid = (lo + hi + 1) >>> 1;
    if (POW10[mid] <= x) lo = mid;
    else hi = mid - 1;
  }
  let e = lo;
  if (e + 1 <= precision) {
    return formatMantissaExp(x * POW10[precision - 1 - e], precision, e);
  }
  const d = POW10[e + 1 - precision];
  let q = x / d;
  const r = x % d;
  const twice = r << 1n;
  if (twice > d || (twice === d && (q & 1n) === 1n)) q += 1n;
  if (q === POW10[precision]) {
    q = POW10[precision - 1];
    e += 1;
  }
  return formatMantissaExp(q, precision, e);
}

// Division exacte de dernier recours lorsque W >= bitLen (cas synthétiques exacts tels que 10^50 ou demi-entiers exacts).
function formatExpExactFull(x: bigint, e0: number, precision: number): string {
  const k = e0 + 1 - precision;
  const tenK = pow10Big(k);
  const tenE1 = tenK * POW10[precision];
  let e = e0;
  let d = tenK;
  if (x >= tenE1) {
    e = e0 + 1;
    d = tenK * 10n;
  }
  let q = x / d;
  const r = x % d;
  const twice = r << 1n;
  if (twice > d || (twice === d && (q & 1n) === 1n)) q += 1n;
  if (q === POW10[precision]) {
    q = POW10[precision - 1];
    e += 1;
  }
  return formatMantissaExp(q, precision, e);
}

// Algorithme O(1) à encadrement d'intervalle entier pur pour bitLen > 128.
function formatExpGeneral(
  bitLen: number,
  getTopBits: (w: number) => bigint,
  getExactBigInt: () => bigint,
  precision: number,
): string {
  const e0 = Number((BigInt(bitLen - 1) * LOG10_2_Q64) >> 64n);
  const k = e0 + 1 - precision;
  let w = precision <= 24 ? 128 : 192;
  let f = 16;

  while (true) {
    if (w >= bitLen) return formatExpExactFull(getExactBigInt(), e0, precision);
    const hi = getTopBits(w);
    const mBits = w + 32 <= FAST_M ? FAST_M : w + 32;
    const p5 = pow5Interval(k, mBits);
    const netShift = bitLen - w + f - k - p5.shift;
    let sLo: bigint;
    let sHi: bigint;
    if (netShift >= 0) {
      const sh = BigInt(netShift);
      sLo = (hi << sh) / p5.hi;
      sHi = (((hi + 1n) << sh) + p5.lo - 1n) / p5.lo;
    } else {
      const rsh = BigInt(-netShift);
      const denLo = p5.hi << rsh;
      const denHi = p5.lo << rsh;
      sLo = hi / denLo;
      sHi = (hi + 1n + denHi - 1n) / denHi;
    }

    const thresh = POW10[precision] << BigInt(f);
    if (sHi < thresh) {
      const rLo = rhe(sLo, f);
      const rHi = rhe(sHi, f);
      if (rLo === rHi) {
        let q = rLo;
        let e = e0;
        if (q === POW10[precision]) {
          q = POW10[precision - 1];
          e = e0 + 1;
        }
        return formatMantissaExp(q, precision, e);
      }
    } else if (sLo >= thresh) {
      const sLo10 = sLo / 10n;
      const sHi10 = (sHi + 9n) / 10n;
      const rLo = rhe(sLo10, f);
      const rHi = rhe(sHi10, f);
      if (rLo === rHi) {
        let q = rLo;
        let e = e0 + 1;
        if (q === POW10[precision]) {
          q = POW10[precision - 1];
          e = e0 + 2;
        }
        return formatMantissaExp(q, precision, e);
      }
    }
    w *= 2;
    f *= 2;
  }
}

function words32ToBigInt(limbs: Uint32Array, len: number): bigint {
  let acc = 0n;
  for (let i = len - 1; i >= 0; i--) acc = (acc << 32n) | BigInt(limbs[i]);
  return acc;
}

function base26ToBigInt(limbs: Uint32Array, len: number): bigint {
  let acc = 0n;
  for (let i = len - 1; i >= 0; i--) acc = (acc << 26n) | BigInt(limbs[i]);
  return acc;
}

/** Formate un entier représenté en limbes uint32 base 2^32 en notation scientifique O(1). */
export function formatExpWords32(limbs: Uint32Array, len: number, precision = DEFAULT_PRECISION): string {
  checkPrecision(precision);
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  if (l === 0) return '0';
  const bitLen = (l - 1) * 32 + (32 - Math.clz32(limbs[l - 1]));
  if (bitLen <= 128) return formatExpSmall(words32ToBigInt(limbs, l), precision);
  return formatExpGeneral(
    bitLen,
    (w) => {
      const bitPos = bitLen - w;
      const wordIdx = Math.floor(bitPos / 32);
      const bitOff = bitPos - wordIdx * 32;
      let acc = 0n;
      for (let i = l - 1; i >= wordIdx; i--) acc = (acc << 32n) | BigInt(limbs[i]);
      return bitOff === 0 ? acc : acc >> BigInt(bitOff);
    },
    () => words32ToBigInt(limbs, l),
    precision,
  );
}

/** Formate un entier représenté en limbes base 2^26 (sortie NTT) en notation scientifique O(1). */
export function formatExpBase26(limbs: Uint32Array, len: number, precision = DEFAULT_PRECISION): string {
  checkPrecision(precision);
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  if (l === 0) return '0';
  const bitLen = (l - 1) * 26 + (32 - Math.clz32(limbs[l - 1]));
  if (bitLen <= 128) return formatExpSmall(base26ToBigInt(limbs, l), precision);
  return formatExpGeneral(
    bitLen,
    (w) => {
      const bitPos = bitLen - w;
      const limbIdx = Math.floor(bitPos / 26);
      const bitOff = bitPos - limbIdx * 26;
      let acc = 0n;
      for (let i = l - 1; i >= limbIdx; i--) acc = (acc << 26n) | BigInt(limbs[i]);
      return bitOff === 0 ? acc : acc >> BigInt(bitOff);
    },
    () => base26ToBigInt(limbs, l),
    precision,
  );
}

/** Formate un BigInt positif ou nul en notation scientifique O(1) (zéro base 10 sur x). */
export function formatExpBigInt(x: bigint, precision = DEFAULT_PRECISION): string {
  checkPrecision(precision);
  if (x < 0n) throw new RangeError('formatExpBigInt attend un entier >= 0');
  if (x === 0n) return '0';
  if (x < 1n << 128n) return formatExpSmall(x, precision);
  // Pour un grand BigInt (< 2^30 bits sous NTT_FROM), l'hexadécimal C++ V8 est linéaire en base 16 (zéro base 10)
  // et évite tout décalage >> qui copierait l'entier complet.
  const hex = x.toString(16);
  const c0 = hex.charCodeAt(0);
  const topNib = c0 <= 0x39 ? c0 - 0x30 : (c0 | 0x20) - 0x57;
  const topBits = 32 - Math.clz32(topNib);
  const bitLen = (hex.length - 1) * 4 + topBits;
  return formatExpGeneral(
    bitLen,
    (w) => {
      // Nombre de quartets en tête nécessaires pour couvrir au moins w bits :
      // les nNib premiers quartets portent (nNib - 1) * 4 + topBits bits.
      const nNib = Math.ceil((w - topBits) / 4) + 1;
      const subBits = (nNib - 1) * 4 + topBits;
      const val = BigInt(`0x${hex.slice(0, nNib)}`);
      const drop = subBits - w;
      return drop === 0 ? val : val >> BigInt(drop);
    },
    () => x,
    precision,
  );
}
