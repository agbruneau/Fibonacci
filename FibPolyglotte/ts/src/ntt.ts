// Moteur NTT Montgomery 32 bits mixte {1, 3, 9} * 2^k à trois premiers exacts en base binaire 2^26.
// Aucun import Node en tête de fichier : worker_threads et os sont chargés paresseusement (0 ms au démarrage).

/** Récepteur binaire en base 2^26 (limbes little-endian de 26 bits) rempli par fast/matrix au-delà du seuil NTT. */
export type BinarySink = {
  limbs?: Uint32Array;
  len?: number;
  limbBits?: number;
};

export const LIMB_BITS = 26;
export const LIMB_BASE = 67_108_864; // 2^26 : 26 bits par limbe Uint32Array
export const LIMB_MASK = 0x3ffffff; // 2^26 - 1
const INV2_26 = 2 ** -26; // facteur exact 2^-26 en virgule flottante IEEE-754 (zéro division)
const MAX_POW2 = 1 << 25; // 2^25 : puissance de 2 commune maximale de P1-1, P2-1 et P3-1
const INV2_32 = 2 ** -32; // facteur exact 2^-32 en virgule flottante IEEE-754
const SCHOOLBOOK_LIMIT = 64; // sous 64 limbes (1 664 bits), le produit scolaire bat l'amorçage NTT
const PARALLEL_MIN_N = 131_072; // sous 131 072 éléments, le mono-cœur évite le coût de démarrage des workers
const SMALL_EVEN = 16_384; // 64 Kio en cache L2 pour les exposants pairs de 2
const SMALL_ODD = 32_768; // 128 Kio en cache L2 pour les exposants impairs de 2
const ZERO_COPY_MIN_OUT = 50_000_000; // zéro-copie dans rem1 seulement >= 1,3 Gbits (10B) pour économiser ~1 Gio RAM sans aliasser les appels courts
const EMPTY = new Uint32Array(0);

// Trois premiers NTT c*2^25 + 1 divisibles par 9*2^25 = 301 989 888 (>= 267 016 121 limbes base 2^26 à F(10^10)).
// Produit P1*P2*P3 ≈ 1,041e28 >> 1,203e24 (marge > 8 650x même pour une somme de deux carrés à 10 milliards).
export const NTT_PRIMES = [
  { p: 1811939329, g: 13, ninv: 1811939327, r2: 959408210 },
  { p: 2113929217, g: 5, ninv: 2113929215, r2: 2111798781 },
  { p: 2717908993, g: 5, ninv: 2717908991, r2: 2541023286 },
] as const;

// Constantes du CRT de Garner en forme Montgomery et décomposition en base 2^26 (exactes sous 2^53).
const P1 = 1811939329;
const P2 = 2113929217;
const P3 = 2717908993;
const NINV2 = 2113929215;
const NINV3 = 2717908991;
const INV_P1_MOD_P2_R = 469762034; // (P1^-1 mod P2) * 2^32 mod P2
const P1_MOD_P3_R = 525686101; // (P1 mod P3) * 2^32 mod P3
const INV_P1P2_MOD_P3_R = 905969643; // ((P1*P2)^-1 mod P3) * 2^32 mod P3
const P1_HI = 27; // P1 >>> 26
const P1_LO = 1; // P1 & 0x3ffffff
const P12_2 = 850; // floor(P1*P2 / 2^52)
const P12_1 = 33_554_490; // floor(P1*P2 / 2^26) & 0x3ffffff
const P12_0 = 33_554_433; // (P1*P2) & 0x3ffffff

// Multiplication de Montgomery 32 bits exacte sans BigInt : a*b + m*P est un multiple exact de 2^32 < 2^65,
// donc l'erreur flottante avant arrondi vaut au plus 2^-19 << 0,5 pour tout a, b < P < 2^32.
export function montMul(a: number, b: number, p: number, ninv: number): number {
  const m = Math.imul(Math.imul(a, b), ninv) >>> 0;
  const res = Math.round((a * b + m * p) * INV2_32);
  return res >= p ? res - p : res;
}

// Exponentiation modulaire en forme ordinaire par Montgomery (exposant entier sûr >= 0, sans bitwise 32 bits).
function modPow(base: number, exp: number, p: number, ninv: number, r2: number): number {
  let r = montMul(1, r2, p, ninv);
  let b = montMul(base % p, r2, p, ninv);
  let e = exp;
  while (e > 0) {
    if (e % 2 === 1) r = montMul(r, b, p, ninv);
    e = Math.floor(e / 2);
    if (e > 0) b = montMul(b, b, p, ninv);
  }
  return montMul(r, 1, p, ninv);
}

// Constantes dérivées par premier (racines primitives d'ordre 4 et 3, facteur Winograd 3 points), calculées une seule fois.
type PrimeMeta = {
  p: number;
  g: number;
  ninv: number;
  r2: number;
  oneR: number;
  i4R: number; // W_4 * R mod p
  i4InvR: number; // W_4^-1 * R mod p
  c3R: number; // ((w3 - w3^2) / 2) * R mod p pour la DFT Winograd 3 points (1 seul produit)
};

let primeMetas: PrimeMeta[] | undefined;

function getPrimeMetas(): PrimeMeta[] {
  if (primeMetas !== undefined) return primeMetas;
  primeMetas = NTT_PRIMES.map(({ p, g, ninv, r2 }) => {
    const oneR = montMul(1, r2, p, ninv);
    const i4 = modPow(g, (p - 1) / 4, p, ninv, r2);
    const i4R = montMul(i4, r2, p, ninv);
    const i4InvR = i4R === 0 ? 0 : p - i4R;
    const w3 = modPow(g, (p - 1) / 3, p, ninv, r2);
    const w3sq = modPow(w3, 2, p, ninv, r2);
    const diff = w3 >= w3sq ? w3 - w3sq : w3 - w3sq + p;
    const c3 = diff % 2 === 0 ? diff * 0.5 : (diff + p) * 0.5;
    const c3R = montMul(c3, r2, p, ninv);
    return { p, g, ninv, r2, oneR, i4R, i4InvR, c3R };
  });
  return primeMetas;
}

// Tables compactes de twiddles Radix-4 jusqu'à la taille cache L2 (32 768) partagées en lecture seule par tous les threads.
// Offset d'un étage de longueur len = 4*q : 3*(q - 1), 3 entrées consécutives (W^j, W^2j, W^3j) en forme Montgomery.
const SMALL_TW_ENTRIES = 3 * (SMALL_ODD / 4 * 2 - 1); // 49 149 u32 (~192 Kio par direction et par premier)
const SMALL_TW_PER_PRIME = SMALL_TW_ENTRIES * 2; // fwd puis inv
let smallTwSab: SharedArrayBuffer | undefined;
let smallTwArr: Uint32Array | undefined;

function getSmallTwiddles(): { sab: SharedArrayBuffer; arr: Uint32Array } {
  if (smallTwSab !== undefined && smallTwArr !== undefined) return { sab: smallTwSab, arr: smallTwArr };
  const sab = new SharedArrayBuffer(3 * SMALL_TW_PER_PRIME * 4);
  const arr = new Uint32Array(sab);
  const metas = getPrimeMetas();
  for (let pi = 0; pi < 3; pi++) {
    const { p, g, ninv, r2, oneR } = metas[pi];
    const baseFwd = pi * SMALL_TW_PER_PRIME;
    const baseInv = baseFwd + SMALL_TW_ENTRIES;
    for (let q = 1; q <= SMALL_ODD / 4; q *= 2) {
      const len = 4 * q;
      const off = 3 * (q - 1);
      const wFwd = montMul(modPow(g, (p - 1) / len, p, ninv, r2), r2, p, ninv);
      const wInv = montMul(modPow(g, (p - 1) - (p - 1) / len, p, ninv, r2), r2, p, ninv);
      let curF = oneR;
      let curI = oneR;
      for (let j = 0; j < q; j++) {
        const f2 = montMul(curF, curF, p, ninv);
        const f3 = montMul(f2, curF, p, ninv);
        arr[baseFwd + off + 3 * j] = curF;
        arr[baseFwd + off + 3 * j + 1] = f2;
        arr[baseFwd + off + 3 * j + 2] = f3;
        curF = montMul(curF, wFwd, p, ninv);

        const i2 = montMul(curI, curI, p, ninv);
        const i3 = montMul(i2, curI, p, ninv);
        arr[baseInv + off + 3 * j] = curI;
        arr[baseInv + off + 3 * j + 1] = i2;
        arr[baseInv + off + 3 * j + 2] = i3;
        curI = montMul(curI, wInv, p, ninv);
      }
    }
  }
  smallTwSab = sab;
  smallTwArr = arr;
  return { sab, arr };
}

/** Plus petite longueur NTT N = r * m >= minLen avec r dans {1, 3, 9} et m = 2^k <= 2^25. */
export function chooseNttLen(minLen: number): { n: number; r: 1 | 3 | 9; m: number } {
  let bestN = Infinity;
  let bestR: 1 | 3 | 9 = 1;
  let bestM = 1;
  for (const r of [1, 3, 9] as const) {
    let m = 1;
    while (r * m < minLen || r * m < 2) m *= 2;
    if (m <= MAX_POW2 && r * m < bestN) {
      bestN = r * m;
      bestR = r;
      bestM = m;
    }
  }
  if (!Number.isFinite(bestN)) throw new RangeError(`taille NTT hors capacité : ${minLen}`);
  return { n: bestN, r: bestR, m: bestM };
}

// --- Noyaux NTT (partagés sémantiquement entre le thread principal et le pool de workers) ---

// Étape Radix-3 DIF (avant) sur [0, totalN) découpé en blocs de taille len = 3*s, pour la tranche de papillons [jFrom, jTo).
function stageRadix3Fwd(
  buf: Uint32Array,
  totalN: number,
  len: number,
  jFrom: number,
  jTo: number,
  meta: PrimeMeta,
): void {
  const { p, g, ninv, r2, c3R } = meta;
  const s = len / 3;
  const wBase = modPow(g, (p - 1) / len, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  const w1Init = montMul(modPow(wBase, jFrom, p, ninv, r2), r2, p, ninv);
  const w2Init = montMul(w1Init, w1Init, p, ninv);
  const numBlocks = totalN / len;

  for (let blk = 0; blk < numBlocks; blk++) {
    const base = blk * len;
    let w1 = w1Init;
    let w2 = w2Init;
    for (let j = jFrom; j < jTo; j++) {
      const i0 = base + j;
      const i1 = i0 + s;
      const i2 = i1 + s;
      const a = buf[i0];
      const b = buf[i1];
      const c = buf[i2];
      // DFT Winograd 3 points : 1 seul produit modulaire (c3R) au lieu de 4.
      let t1 = b + c; if (t1 >= p) t1 -= p;
      let t2 = b - c; if (t2 < 0) t2 += p;
      let y0 = a + t1; if (y0 >= p) y0 -= p;
      const half = t1 % 2 === 0 ? t1 * 0.5 : (t1 + p) * 0.5;
      let m1 = a - half; if (m1 < 0) m1 += p;
      const m2 = montMul(t2, c3R, p, ninv);
      let y1 = m1 + m2; if (y1 >= p) y1 -= p;
      let y2 = m1 - m2; if (y2 < 0) y2 += p;
      buf[i0] = y0;
      buf[i1] = montMul(y1, w1, p, ninv);
      buf[i2] = montMul(y2, w2, p, ninv);
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
    }
  }
}

// Étape Radix-3 DIT (inverse), avec fusion facultative du facteur d'échelle N^-1*R^2 sur le dernier étage (évite 1 passe RAM).
function stageRadix3Inv(
  buf: Uint32Array,
  totalN: number,
  len: number,
  jFrom: number,
  jTo: number,
  scaleR: number,
  meta: PrimeMeta,
): void {
  const { p, g, ninv, r2, c3R } = meta;
  const s = len / 3;
  const wInvBase = modPow(g, (p - 1) - (p - 1) / len, p, ninv, r2);
  const w1Step = montMul(wInvBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  let w1Init = montMul(modPow(wInvBase, jFrom, p, ninv, r2), r2, p, ninv);
  let w2Init = montMul(w1Init, w1Init, p, ninv);
  const hasScale = scaleR !== 0;
  if (hasScale) {
    // Linéarité de la DFT : fusionner scale dans w1 et w2 met à l'échelle b et c sans multiplication supplémentaire.
    w1Init = montMul(w1Init, scaleR, p, ninv);
    w2Init = montMul(w2Init, scaleR, p, ninv);
  }
  const numBlocks = totalN / len;

  for (let blk = 0; blk < numBlocks; blk++) {
    const base = blk * len;
    let w1 = w1Init;
    let w2 = w2Init;
    for (let j = jFrom; j < jTo; j++) {
      const i0 = base + j;
      const i1 = i0 + s;
      const i2 = i1 + s;
      const a = hasScale ? montMul(buf[i0], scaleR, p, ninv) : buf[i0];
      const b = montMul(buf[i1], w1, p, ninv);
      const c = montMul(buf[i2], w2, p, ninv);
      let t1 = b + c; if (t1 >= p) t1 -= p;
      let t2 = b - c; if (t2 < 0) t2 += p;
      let y0 = a + t1; if (y0 >= p) y0 -= p;
      const half = t1 % 2 === 0 ? t1 * 0.5 : (t1 + p) * 0.5;
      let m1 = a - half; if (m1 < 0) m1 += p;
      const m2 = montMul(t2, c3R, p, ninv);
      // Sens inverse : w3^-1 = w3^2 inverse simplement le signe de m2.
      let y1 = m1 - m2; if (y1 < 0) y1 += p;
      let y2 = m1 + m2; if (y2 >= p) y2 -= p;
      buf[i0] = y0;
      buf[i1] = y1;
      buf[i2] = y2;
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
    }
  }
}

// Étape Radix-4 DIF (avant) sur les grands étages (> L2), parallélisable sur les indices de papillon globaux [kFrom, kTo).
function stageRadix4Fwd(
  buf: Uint32Array,
  len: number,
  kFrom: number,
  kTo: number,
  meta: PrimeMeta,
): void {
  const { p, g, ninv, r2, i4R } = meta;
  const q = len / 4;
  const wBase = modPow(g, (p - 1) / len, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  const w3Step = montMul(w2Step, w1Step, p, ninv);

  let k = kFrom;
  while (k < kTo) {
    const blk = Math.floor(k / q);
    const jStart = k - blk * q;
    const jEnd = Math.min(q, jStart + (kTo - k));
    const base = blk * len;
    let w1 = montMul(modPow(wBase, jStart, p, ninv, r2), r2, p, ninv);
    let w2 = montMul(w1, w1, p, ninv);
    let w3 = montMul(w2, w1, p, ninv);
    for (let j = jStart; j < jEnd; j++) {
      const i0 = base + j;
      const i1 = i0 + q;
      const i2 = i1 + q;
      const i3 = i2 + q;
      const x0 = buf[i0];
      const x1 = buf[i1];
      const x2 = buf[i2];
      const x3 = buf[i3];
      let t0 = x0 + x2; if (t0 >= p) t0 -= p;
      let t1 = x0 - x2; if (t1 < 0) t1 += p;
      let t2 = x1 + x3; if (t2 >= p) t2 -= p;
      let d13 = x1 - x3; if (d13 < 0) d13 += p;
      const t3 = montMul(d13, i4R, p, ninv);
      let y0 = t0 + t2; if (y0 >= p) y0 -= p;
      let y1 = t1 + t3; if (y1 >= p) y1 -= p;
      let y2 = t0 - t2; if (y2 < 0) y2 += p;
      let y3 = t1 - t3; if (y3 < 0) y3 += p;
      buf[i0] = y0;
      buf[i1] = montMul(y1, w1, p, ninv);
      buf[i2] = montMul(y2, w2, p, ninv);
      buf[i3] = montMul(y3, w3, p, ninv);
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
      w3 = montMul(w3, w3Step, p, ninv);
    }
    k += jEnd - jStart;
  }
}

// Étape Radix-4 DIT (inverse) sur les grands étages (> L2), avec fusion facultative du facteur d'échelle.
function stageRadix4Inv(
  buf: Uint32Array,
  len: number,
  kFrom: number,
  kTo: number,
  scaleR: number,
  meta: PrimeMeta,
): void {
  const { p, g, ninv, r2, i4InvR } = meta;
  const q = len / 4;
  const wBase = modPow(g, (p - 1) - (p - 1) / len, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  const w3Step = montMul(w2Step, w1Step, p, ninv);
  const hasScale = scaleR !== 0;

  let k = kFrom;
  while (k < kTo) {
    const blk = Math.floor(k / q);
    const jStart = k - blk * q;
    const jEnd = Math.min(q, jStart + (kTo - k));
    const base = blk * len;
    let w1 = montMul(modPow(wBase, jStart, p, ninv, r2), r2, p, ninv);
    let w2 = montMul(w1, w1, p, ninv);
    let w3 = montMul(w2, w1, p, ninv);
    if (hasScale) {
      w1 = montMul(w1, scaleR, p, ninv);
      w2 = montMul(w2, scaleR, p, ninv);
      w3 = montMul(w3, scaleR, p, ninv);
    }
    for (let j = jStart; j < jEnd; j++) {
      const i0 = base + j;
      const i1 = i0 + q;
      const i2 = i1 + q;
      const i3 = i2 + q;
      const u0 = hasScale ? montMul(buf[i0], scaleR, p, ninv) : buf[i0];
      const u1 = montMul(buf[i1], w1, p, ninv);
      const u2 = montMul(buf[i2], w2, p, ninv);
      const u3 = montMul(buf[i3], w3, p, ninv);
      let s0 = u0 + u2; if (s0 >= p) s0 -= p;
      let s1 = u0 - u2; if (s1 < 0) s1 += p;
      let s2 = u1 + u3; if (s2 >= p) s2 -= p;
      let d13 = u1 - u3; if (d13 < 0) d13 += p;
      const s3 = montMul(d13, i4InvR, p, ninv);
      let z0 = s0 + s2; if (z0 >= p) z0 -= p;
      let z1 = s1 + s3; if (z1 >= p) z1 -= p;
      let z2 = s0 - s2; if (z2 < 0) z2 += p;
      let z3 = s1 - s3; if (z3 < 0) z3 += p;
      buf[i0] = z0;
      buf[i1] = z1;
      buf[i2] = z2;
      buf[i3] = z3;
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
      w3 = montMul(w3, w3Step, p, ninv);
    }
    k += jEnd - jStart;
  }
}

// Sous-blocs résidant en cache L1/L2 (<= 32 768) : exécute tous les étages restants en une seule passe mémoire.
function smallBlocksFwd(
  buf: Uint32Array,
  blockSize: number,
  blkFrom: number,
  blkTo: number,
  pi: number,
  meta: PrimeMeta,
  tw: Uint32Array,
): void {
  const { p, ninv, i4R } = meta;
  const twBase = pi * SMALL_TW_PER_PRIME;
  for (let b = blkFrom; b < blkTo; b++) {
    const blkStart = b * blockSize;
    const blkEnd = blkStart + blockSize;
    let len = blockSize;
    while (len >= 4) {
      const q = len >>> 2;
      const twOff = twBase + 3 * (q - 1);
      for (let off = blkStart; off < blkEnd; off += len) {
        let tIdx = twOff;
        for (let j = 0; j < q; j++) {
          const i0 = off + j;
          const i1 = i0 + q;
          const i2 = i1 + q;
          const i3 = i2 + q;
          const x0 = buf[i0];
          const x1 = buf[i1];
          const x2 = buf[i2];
          const x3 = buf[i3];
          let t0 = x0 + x2; if (t0 >= p) t0 -= p;
          let t1 = x0 - x2; if (t1 < 0) t1 += p;
          let t2 = x1 + x3; if (t2 >= p) t2 -= p;
          let d13 = x1 - x3; if (d13 < 0) d13 += p;
          const t3 = montMul(d13, i4R, p, ninv);
          let y0 = t0 + t2; if (y0 >= p) y0 -= p;
          let y1 = t1 + t3; if (y1 >= p) y1 -= p;
          let y2 = t0 - t2; if (y2 < 0) y2 += p;
          let y3 = t1 - t3; if (y3 < 0) y3 += p;
          buf[i0] = y0;
          buf[i1] = montMul(y1, tw[tIdx], p, ninv);
          buf[i2] = montMul(y2, tw[tIdx + 1], p, ninv);
          buf[i3] = montMul(y3, tw[tIdx + 2], p, ninv);
          tIdx += 3;
        }
      }
      len = q;
    }
    if (len === 2) {
      for (let off = blkStart; off < blkEnd; off += 2) {
        const x0 = buf[off];
        const x1 = buf[off + 1];
        buf[off] = x0 + x1 >= p ? x0 + x1 - p : x0 + x1;
        buf[off + 1] = x0 >= x1 ? x0 - x1 : x0 - x1 + p;
      }
    }
  }
}

// Miroir exact de smallBlocksFwd en DIT (inverse), avec mise à l'échelle facultative si tout le transformé tient en L2.
function smallBlocksInv(
  buf: Uint32Array,
  blockSize: number,
  blkFrom: number,
  blkTo: number,
  scaleR: number,
  pi: number,
  meta: PrimeMeta,
  tw: Uint32Array,
): void {
  const { p, ninv, i4InvR } = meta;
  const twBase = pi * SMALL_TW_PER_PRIME + SMALL_TW_ENTRIES;
  const startOdd = (Math.clz32(blockSize) & 1) === 0; // blockSize = 2^k : k impair ssi clz32(2^k) = 31-k est pair
  for (let b = blkFrom; b < blkTo; b++) {
    const blkStart = b * blockSize;
    const blkEnd = blkStart + blockSize;
    let len: number;
    if (startOdd) {
      for (let off = blkStart; off < blkEnd; off += 2) {
        const x0 = buf[off];
        const x1 = buf[off + 1];
        buf[off] = x0 + x1 >= p ? x0 + x1 - p : x0 + x1;
        buf[off + 1] = x0 >= x1 ? x0 - x1 : x0 - x1 + p;
      }
      len = 8;
    } else {
      len = 4;
    }
    while (len <= blockSize) {
      const q = len >>> 2;
      const twOff = twBase + 3 * (q - 1);
      for (let off = blkStart; off < blkEnd; off += len) {
        let tIdx = twOff;
        for (let j = 0; j < q; j++) {
          const i0 = off + j;
          const i1 = i0 + q;
          const i2 = i1 + q;
          const i3 = i2 + q;
          const u0 = buf[i0];
          const u1 = montMul(buf[i1], tw[tIdx], p, ninv);
          const u2 = montMul(buf[i2], tw[tIdx + 1], p, ninv);
          const u3 = montMul(buf[i3], tw[tIdx + 2], p, ninv);
          let s0 = u0 + u2; if (s0 >= p) s0 -= p;
          let s1 = u0 - u2; if (s1 < 0) s1 += p;
          let s2 = u1 + u3; if (s2 >= p) s2 -= p;
          let d13 = u1 - u3; if (d13 < 0) d13 += p;
          const s3 = montMul(d13, i4InvR, p, ninv);
          let z0 = s0 + s2; if (z0 >= p) z0 -= p;
          let z1 = s1 + s3; if (z1 >= p) z1 -= p;
          let z2 = s0 - s2; if (z2 < 0) z2 += p;
          let z3 = s1 - s3; if (z3 < 0) z3 += p;
          buf[i0] = z0;
          buf[i1] = z1;
          buf[i2] = z2;
          buf[i3] = z3;
          tIdx += 3;
        }
      }
      len <<= 2;
    }
    if (scaleR !== 0) {
      for (let i = blkStart; i < blkEnd; i++) buf[i] = montMul(buf[i], scaleR, p, ninv);
    }
  }
}

// CRT de Garner exact 96 bits en base 2^26 sur la tranche [from, to) (écrit dans rem1 en place, rend la retenue [c0, c1, c2]).
function crtChunk(
  rem1: Uint32Array,
  rem2: Uint32Array,
  rem3: Uint32Array,
  from: number,
  to: number,
): [number, number, number] {
  let c0 = 0;
  let c1 = 0;
  let c2 = 0;
  for (let i = from; i < to; i++) {
    const u1 = rem1[i];
    const r2 = rem2[i];
    const r3 = rem3[i];
    const d2 = r2 >= u1 ? r2 - u1 : r2 - u1 + P2;
    const u2 = montMul(d2, INV_P1_MOD_P2_R, P2, NINV2);
    const v12p = u1 + montMul(u2, P1_MOD_P3_R, P3, NINV3);
    const v12 = v12p >= P3 ? v12p - P3 : v12p;
    const d3 = r3 >= v12 ? r3 - v12 : r3 - v12 + P3;
    const u3 = montMul(d3, INV_P1P2_MOD_P3_R, P3, NINV3);

    const u1h = u1 >>> 26;
    const u1l = u1 & LIMB_MASK;
    const u2h = u2 >>> 26;
    const u2l = u2 & LIMB_MASK;
    const u3h = u3 >>> 26;
    const u3l = u3 & LIMB_MASK;

    // Colonnes exactes en IEEE-754 (< 0,13 * 2^53) : aucun BigInt ni division dans la boucle chaude.
    const t0 = c0 + u1l + u2l * P1_LO + u3l * P12_0;
    const q0 = Math.floor(t0 * INV2_26);
    rem1[i] = t0 - q0 * LIMB_BASE;

    const t1 = c1 + q0 + u1h + u2h * P1_LO + u2l * P1_HI + u3h * P12_0 + u3l * P12_1;
    const q1 = Math.floor(t1 * INV2_26);
    c0 = t1 - q1 * LIMB_BASE;

    const t2 = c2 + q1 + u2h * P1_HI + u3h * P12_1 + u3l * P12_2;
    const q2 = Math.floor(t2 * INV2_26);
    c1 = t2 - q2 * LIMB_BASE;
    c2 = q2 + u3h * P12_2;
  }
  return [c0, c1, c2];
}

// --- Pool de workers synchrone (SharedArrayBuffer + Atomics.wait) chargé paresseusement ---

const OP_RADIX3_FWD = 1;
const OP_RADIX3_INV = 2;
const OP_RADIX4_FWD = 3;
const OP_RADIX4_INV = 4;
const OP_SMALL_FWD = 5;
const OP_SMALL_INV = 6;
const OP_POINT_MUL = 7;
const OP_POINT_SQR = 8;
const OP_POINT_SUMSQ = 9;
const OP_CRT_CHUNK = 10;
const OP_ZERO_FILL = 11;

// Code inline des workers (eval: true) : fonctionne identiquement en .ts (tests) et .build/ts/*.js (CLI compilée).
const WORKER_SCRIPT = `'use strict';
const { workerData } = process.getBuiltinModule('node:worker_threads');
const { tid, ctrlSab, carrySab, twSab, bufASab, bufBSab, rem1Sab, rem2Sab } = workerData;
const ctrl = new Int32Array(ctrlSab, 0, 16);
const errBytes = new Uint8Array(ctrlSab, 64);
const carryOut = new Int32Array(carrySab);
const tw = new Uint32Array(twSab);
const bufA = new Uint32Array(bufASab);
const bufB = bufBSab ? new Uint32Array(bufBSab) : null;
const rem1 = new Uint32Array(rem1Sab);
const rem2 = new Uint32Array(rem2Sab);

const INV2_32 = 2 ** -32;
const INV2_26 = 2 ** -26;
const LIMB_BASE = ${LIMB_BASE};
const LIMB_MASK = ${LIMB_MASK};
const SMALL_TW_ENTRIES = ${SMALL_TW_ENTRIES};
const SMALL_TW_PER_PRIME = ${SMALL_TW_PER_PRIME};
const P1 = ${P1}, P2 = ${P2}, P3 = ${P3};
const NINV2 = ${NINV2}, NINV3 = ${NINV3};
const INV_P1_MOD_P2_R = ${INV_P1_MOD_P2_R};
const P1_MOD_P3_R = ${P1_MOD_P3_R};
const INV_P1P2_MOD_P3_R = ${INV_P1P2_MOD_P3_R};
const P1_HI = ${P1_HI}, P1_LO = ${P1_LO};
const P12_2 = ${P12_2}, P12_1 = ${P12_1}, P12_0 = ${P12_0};

function montMul(a, b, p, ninv) {
  const m = Math.imul(Math.imul(a, b), ninv) >>> 0;
  const res = Math.round((a * b + m * p) * INV2_32);
  return res >= p ? res - p : res;
}
function modPow(base, exp, p, ninv, r2) {
  let r = montMul(1, r2, p, ninv);
  let b = montMul(base % p, r2, p, ninv);
  let e = exp;
  while (e > 0) {
    if (e % 2 === 1) r = montMul(r, b, p, ninv);
    e = Math.floor(e / 2);
    if (e > 0) b = montMul(b, b, p, ninv);
  }
  return montMul(r, 1, p, ninv);
}

const METAS = ${JSON.stringify(NTT_PRIMES)}.map(({ p, g, ninv, r2 }) => {
  const i4 = modPow(g, (p - 1) / 4, p, ninv, r2);
  const i4R = montMul(i4, r2, p, ninv);
  const i4InvR = p - i4R;
  const w3 = modPow(g, (p - 1) / 3, p, ninv, r2);
  const w3sq = modPow(w3, 2, p, ninv, r2);
  const diff = w3 >= w3sq ? w3 - w3sq : w3 - w3sq + p;
  const c3 = diff % 2 === 0 ? diff * 0.5 : (diff + p) * 0.5;
  return { p, g, ninv, r2, i4R, i4InvR, c3R: montMul(c3, r2, p, ninv) };
});

function sliceRange(total, t, nThreads) {
  const from = Math.floor((total * t) / nThreads);
  const to = Math.floor((total * (t + 1)) / nThreads);
  return [from, to];
}

// Fonctions séparées par noyau pour que V8 TurboFan optimise chaque boucle chaude sans pression de registres ni délai OSR.
function wRadix3Fwd(buf, totalN, stageLen, tid, nThreads, meta) {
  const s = stageLen / 3;
  const [jFrom, jTo] = sliceRange(s, tid, nThreads);
  if (jFrom >= jTo) return;
  const { p, g, ninv, r2, c3R } = meta;
  const wBase = modPow(g, (p - 1) / stageLen, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  const w1Init = montMul(modPow(wBase, jFrom, p, ninv, r2), r2, p, ninv);
  const w2Init = montMul(w1Init, w1Init, p, ninv);
  const numBlocks = totalN / stageLen;
  for (let blk = 0; blk < numBlocks; blk++) {
    const base = blk * stageLen;
    let w1 = w1Init, w2 = w2Init;
    for (let j = jFrom; j < jTo; j++) {
      const i0 = base + j, i1 = i0 + s, i2 = i1 + s;
      const a = buf[i0], b = buf[i1], c = buf[i2];
      let t1 = b + c; if (t1 >= p) t1 -= p;
      let t2 = b - c; if (t2 < 0) t2 += p;
      let y0 = a + t1; if (y0 >= p) y0 -= p;
      const half = t1 % 2 === 0 ? t1 * 0.5 : (t1 + p) * 0.5;
      let m1 = a - half; if (m1 < 0) m1 += p;
      const m2 = montMul(t2, c3R, p, ninv);
      let y1 = m1 + m2; if (y1 >= p) y1 -= p;
      let y2 = m1 - m2; if (y2 < 0) y2 += p;
      buf[i0] = y0;
      buf[i1] = montMul(y1, w1, p, ninv);
      buf[i2] = montMul(y2, w2, p, ninv);
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
    }
  }
}

function wRadix3Inv(buf, totalN, stageLen, tid, nThreads, scaleR, meta) {
  const s = stageLen / 3;
  const [jFrom, jTo] = sliceRange(s, tid, nThreads);
  if (jFrom >= jTo) return;
  const { p, g, ninv, r2, c3R } = meta;
  const wBase = modPow(g, (p - 1) - (p - 1) / stageLen, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  let w1Init = montMul(modPow(wBase, jFrom, p, ninv, r2), r2, p, ninv);
  let w2Init = montMul(w1Init, w1Init, p, ninv);
  const applyScale = scaleR !== 0;
  if (applyScale) {
    w1Init = montMul(w1Init, scaleR, p, ninv);
    w2Init = montMul(w2Init, scaleR, p, ninv);
  }
  const numBlocks = totalN / stageLen;
  for (let blk = 0; blk < numBlocks; blk++) {
    const base = blk * stageLen;
    let w1 = w1Init, w2 = w2Init;
    for (let j = jFrom; j < jTo; j++) {
      const i0 = base + j, i1 = i0 + s, i2 = i1 + s;
      const a = applyScale ? montMul(buf[i0], scaleR, p, ninv) : buf[i0];
      const b = montMul(buf[i1], w1, p, ninv);
      const c = montMul(buf[i2], w2, p, ninv);
      let t1 = b + c; if (t1 >= p) t1 -= p;
      let t2 = b - c; if (t2 < 0) t2 += p;
      let y0 = a + t1; if (y0 >= p) y0 -= p;
      const half = t1 % 2 === 0 ? t1 * 0.5 : (t1 + p) * 0.5;
      let m1 = a - half; if (m1 < 0) m1 += p;
      const m2 = montMul(t2, c3R, p, ninv);
      let y1 = m1 - m2; if (y1 < 0) y1 += p;
      let y2 = m1 + m2; if (y2 >= p) y2 -= p;
      buf[i0] = y0;
      buf[i1] = y1;
      buf[i2] = y2;
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
    }
  }
}

function wRadix4Fwd(buf, totalN, stageLen, tid, nThreads, meta) {
  const [kFrom, kTo] = sliceRange(totalN / 4, tid, nThreads);
  const { p, g, ninv, r2, i4R } = meta;
  const q = stageLen / 4;
  const wBase = modPow(g, (p - 1) / stageLen, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  const w3Step = montMul(w2Step, w1Step, p, ninv);
  let k = kFrom;
  while (k < kTo) {
    const blk = Math.floor(k / q);
    const jStart = k - blk * q;
    const jEnd = Math.min(q, jStart + (kTo - k));
    const base = blk * stageLen;
    let w1 = montMul(modPow(wBase, jStart, p, ninv, r2), r2, p, ninv);
    let w2 = montMul(w1, w1, p, ninv);
    let w3 = montMul(w2, w1, p, ninv);
    for (let j = jStart; j < jEnd; j++) {
      const i0 = base + j, i1 = i0 + q, i2 = i1 + q, i3 = i2 + q;
      const x0 = buf[i0], x1 = buf[i1], x2 = buf[i2], x3 = buf[i3];
      let t0 = x0 + x2; if (t0 >= p) t0 -= p;
      let t1 = x0 - x2; if (t1 < 0) t1 += p;
      let t2 = x1 + x3; if (t2 >= p) t2 -= p;
      let d13 = x1 - x3; if (d13 < 0) d13 += p;
      const t3 = montMul(d13, i4R, p, ninv);
      let y0 = t0 + t2; if (y0 >= p) y0 -= p;
      let y1 = t1 + t3; if (y1 >= p) y1 -= p;
      let y2 = t0 - t2; if (y2 < 0) y2 += p;
      let y3 = t1 - t3; if (y3 < 0) y3 += p;
      buf[i0] = y0;
      buf[i1] = montMul(y1, w1, p, ninv);
      buf[i2] = montMul(y2, w2, p, ninv);
      buf[i3] = montMul(y3, w3, p, ninv);
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
      w3 = montMul(w3, w3Step, p, ninv);
    }
    k += jEnd - jStart;
  }
}

function wRadix4Inv(buf, totalN, stageLen, tid, nThreads, scaleR, meta) {
  const [kFrom, kTo] = sliceRange(totalN / 4, tid, nThreads);
  const { p, g, ninv, r2, i4InvR } = meta;
  const q = stageLen / 4;
  const wBase = modPow(g, (p - 1) - (p - 1) / stageLen, p, ninv, r2);
  const w1Step = montMul(wBase, r2, p, ninv);
  const w2Step = montMul(w1Step, w1Step, p, ninv);
  const w3Step = montMul(w2Step, w1Step, p, ninv);
  const applyScale = scaleR !== 0;
  let k = kFrom;
  while (k < kTo) {
    const blk = Math.floor(k / q);
    const jStart = k - blk * q;
    const jEnd = Math.min(q, jStart + (kTo - k));
    const base = blk * stageLen;
    let w1 = montMul(modPow(wBase, jStart, p, ninv, r2), r2, p, ninv);
    let w2 = montMul(w1, w1, p, ninv);
    let w3 = montMul(w2, w1, p, ninv);
    if (applyScale) {
      w1 = montMul(w1, scaleR, p, ninv);
      w2 = montMul(w2, scaleR, p, ninv);
      w3 = montMul(w3, scaleR, p, ninv);
    }
    for (let j = jStart; j < jEnd; j++) {
      const i0 = base + j, i1 = i0 + q, i2 = i1 + q, i3 = i2 + q;
      const u0 = applyScale ? montMul(buf[i0], scaleR, p, ninv) : buf[i0];
      const u1 = montMul(buf[i1], w1, p, ninv);
      const u2 = montMul(buf[i2], w2, p, ninv);
      const u3 = montMul(buf[i3], w3, p, ninv);
      let s0 = u0 + u2; if (s0 >= p) s0 -= p;
      let s1 = u0 - u2; if (s1 < 0) s1 += p;
      let s2 = u1 + u3; if (s2 >= p) s2 -= p;
      let d13 = u1 - u3; if (d13 < 0) d13 += p;
      const s3 = montMul(d13, i4InvR, p, ninv);
      let z0 = s0 + s2; if (z0 >= p) z0 -= p;
      let z1 = s1 + s3; if (z1 >= p) z1 -= p;
      let z2 = s0 - s2; if (z2 < 0) z2 += p;
      let z3 = s1 - s3; if (z3 < 0) z3 += p;
      buf[i0] = z0; buf[i1] = z1; buf[i2] = z2; buf[i3] = z3;
      w1 = montMul(w1, w1Step, p, ninv);
      w2 = montMul(w2, w2Step, p, ninv);
      w3 = montMul(w3, w3Step, p, ninv);
    }
    k += jEnd - jStart;
  }
}

function wSmallFwd(buf, totalN, stageLen, tid, nThreads, pi, meta) {
  const [blkFrom, blkTo] = sliceRange(totalN / stageLen, tid, nThreads);
  const { p, ninv, i4R } = meta;
  const twBase = pi * SMALL_TW_PER_PRIME;
  for (let b = blkFrom; b < blkTo; b++) {
    const blkStart = b * stageLen, blkEnd = blkStart + stageLen;
    let len = stageLen;
    while (len >= 4) {
      const q = len >>> 2;
      const twOff = twBase + 3 * (q - 1);
      for (let off = blkStart; off < blkEnd; off += len) {
        let tIdx = twOff;
        for (let j = 0; j < q; j++) {
          const i0 = off + j, i1 = i0 + q, i2 = i1 + q, i3 = i2 + q;
          const x0 = buf[i0], x1 = buf[i1], x2 = buf[i2], x3 = buf[i3];
          let t0 = x0 + x2; if (t0 >= p) t0 -= p;
          let t1 = x0 - x2; if (t1 < 0) t1 += p;
          let t2 = x1 + x3; if (t2 >= p) t2 -= p;
          let d13 = x1 - x3; if (d13 < 0) d13 += p;
          const t3 = montMul(d13, i4R, p, ninv);
          let y0 = t0 + t2; if (y0 >= p) y0 -= p;
          let y1 = t1 + t3; if (y1 >= p) y1 -= p;
          let y2 = t0 - t2; if (y2 < 0) y2 += p;
          let y3 = t1 - t3; if (y3 < 0) y3 += p;
          buf[i0] = y0;
          buf[i1] = montMul(y1, tw[tIdx], p, ninv);
          buf[i2] = montMul(y2, tw[tIdx + 1], p, ninv);
          buf[i3] = montMul(y3, tw[tIdx + 2], p, ninv);
          tIdx += 3;
        }
      }
      len = q;
    }
    if (len === 2) {
      for (let off = blkStart; off < blkEnd; off += 2) {
        const x0 = buf[off], x1 = buf[off + 1];
        let y0 = x0 + x1; if (y0 >= p) y0 -= p;
        let y1 = x0 - x1; if (y1 < 0) y1 += p;
        buf[off] = y0; buf[off + 1] = y1;
      }
    }
  }
}

function wSmallInv(buf, totalN, stageLen, tid, nThreads, scaleR, pi, meta) {
  const [blkFrom, blkTo] = sliceRange(totalN / stageLen, tid, nThreads);
  const { p, ninv, i4InvR } = meta;
  const twBase = pi * SMALL_TW_PER_PRIME + SMALL_TW_ENTRIES;
  const startOdd = (Math.clz32(stageLen) & 1) === 0;
  for (let b = blkFrom; b < blkTo; b++) {
    const blkStart = b * stageLen, blkEnd = blkStart + stageLen;
    let len;
    if (startOdd) {
      for (let off = blkStart; off < blkEnd; off += 2) {
        const x0 = buf[off], x1 = buf[off + 1];
        let y0 = x0 + x1; if (y0 >= p) y0 -= p;
        let y1 = x0 - x1; if (y1 < 0) y1 += p;
        buf[off] = y0; buf[off + 1] = y1;
      }
      len = 8;
    } else {
      len = 4;
    }
    while (len <= stageLen) {
      const q = len >>> 2;
      const twOff = twBase + 3 * (q - 1);
      for (let off = blkStart; off < blkEnd; off += len) {
        let tIdx = twOff;
        for (let j = 0; j < q; j++) {
          const i0 = off + j, i1 = i0 + q, i2 = i1 + q, i3 = i2 + q;
          const u0 = buf[i0];
          const u1 = montMul(buf[i1], tw[tIdx], p, ninv);
          const u2 = montMul(buf[i2], tw[tIdx + 1], p, ninv);
          const u3 = montMul(buf[i3], tw[tIdx + 2], p, ninv);
          let s0 = u0 + u2; if (s0 >= p) s0 -= p;
          let s1 = u0 - u2; if (s1 < 0) s1 += p;
          let s2 = u1 + u3; if (s2 >= p) s2 -= p;
          let d13 = u1 - u3; if (d13 < 0) d13 += p;
          const s3 = montMul(d13, i4InvR, p, ninv);
          let z0 = s0 + s2; if (z0 >= p) z0 -= p;
          let z1 = s1 + s3; if (z1 >= p) z1 -= p;
          let z2 = s0 - s2; if (z2 < 0) z2 += p;
          let z3 = s1 - s3; if (z3 < 0) z3 += p;
          buf[i0] = z0; buf[i1] = z1; buf[i2] = z2; buf[i3] = z3;
          tIdx += 3;
        }
      }
      len <<= 2;
    }
    if (scaleR !== 0) {
      for (let i = blkStart; i < blkEnd; i++) buf[i] = montMul(buf[i], scaleR, p, ninv);
    }
  }
}

function wPoint(op, buf, totalN, tid, nThreads, p, ninv) {
  const [from, to] = sliceRange(totalN, tid, nThreads);
  if (op === ${OP_POINT_MUL}) {
    for (let i = from; i < to; i++) bufA[i] = montMul(bufA[i], bufB[i], p, ninv);
  } else if (op === ${OP_POINT_SQR}) {
    for (let i = from; i < to; i++) { const v = buf[i]; buf[i] = montMul(v, v, p, ninv); }
  } else {
    for (let i = from; i < to; i++) {
      const v = bufA[i];
      const s = bufB[i] + montMul(v, v, p, ninv);
      bufA[i] = s >= p ? s - p : s;
    }
  }
}

function wCrt(stageLen, tid, nThreads) {
  const [from, to] = sliceRange(stageLen, tid, nThreads);
  let c0 = 0, c1 = 0, c2 = 0;
  for (let i = from; i < to; i++) {
    const u1 = rem1[i], r2 = rem2[i], r3 = bufA[i];
    const d2 = r2 >= u1 ? r2 - u1 : r2 - u1 + P2;
    const u2 = montMul(d2, INV_P1_MOD_P2_R, P2, NINV2);
    const v12p = u1 + montMul(u2, P1_MOD_P3_R, P3, NINV3);
    const v12 = v12p >= P3 ? v12p - P3 : v12p;
    const d3 = r3 >= v12 ? r3 - v12 : r3 - v12 + P3;
    const u3 = montMul(d3, INV_P1P2_MOD_P3_R, P3, NINV3);
    const u1h = u1 >>> 26, u1l = u1 & LIMB_MASK;
    const u2h = u2 >>> 26, u2l = u2 & LIMB_MASK;
    const u3h = u3 >>> 26, u3l = u3 & LIMB_MASK;
    const t0 = c0 + u1l + u2l * P1_LO + u3l * P12_0;
    const q0 = Math.floor(t0 * INV2_26);
    rem1[i] = t0 - q0 * LIMB_BASE;
    const t1 = c1 + q0 + u1h + u2h * P1_LO + u2l * P1_HI + u3h * P12_0 + u3l * P12_1;
    const q1 = Math.floor(t1 * INV2_26);
    c0 = t1 - q1 * LIMB_BASE;
    const t2 = c2 + q1 + u2h * P1_HI + u3h * P12_1 + u3l * P12_2;
    const q2 = Math.floor(t2 * INV2_26);
    c1 = t2 - q2 * LIMB_BASE;
    c2 = q2 + u3h * P12_2;
  }
  carryOut[tid * 3] = c0;
  carryOut[tid * 3 + 1] = c1;
  carryOut[tid * 3 + 2] = c2;
}

function reportWorkerError(err) {
  if (Atomics.compareExchange(ctrl, 9, 0, 1) === 0) {
    const msg = err instanceof Error ? err.message : String(err);
    const len = Math.min(msg.length, errBytes.length);
    for (let i = 0; i < len; i++) {
      const c = msg.charCodeAt(i);
      errBytes[i] = c >= 0x20 && c <= 0x7e ? c : 0x3f;
    }
    Atomics.store(ctrl, 10, len);
  }
  Atomics.add(ctrl, 1, 1);
  Atomics.notify(ctrl, 1);
}

let gen = 0;
try {
  while (true) {
    Atomics.wait(ctrl, 0, gen);
    gen = Atomics.load(ctrl, 0);
    if (gen < 0) break;
    const nThreads = ctrl[8];
    if (tid < nThreads) {
      const op = ctrl[2];
      const buf = ctrl[3] === 0 ? bufA : bufB;
      const pi = ctrl[4];
      const totalN = ctrl[5];
      const stageLen = ctrl[6];
      const applyScale = ctrl[7] === 1;
      const meta = METAS[pi];
      const { p, ninv, r2 } = meta;
      const scaleR = applyScale ? montMul(montMul(modPow(totalN, p - 2, p, ninv, r2), r2, p, ninv), r2, p, ninv) : 0;

      if (op === ${OP_RADIX3_FWD}) wRadix3Fwd(buf, totalN, stageLen, tid, nThreads, meta);
      else if (op === ${OP_RADIX3_INV}) wRadix3Inv(buf, totalN, stageLen, tid, nThreads, scaleR, meta);
      else if (op === ${OP_RADIX4_FWD}) wRadix4Fwd(buf, totalN, stageLen, tid, nThreads, meta);
      else if (op === ${OP_RADIX4_INV}) wRadix4Inv(buf, totalN, stageLen, tid, nThreads, scaleR, meta);
      else if (op === ${OP_SMALL_FWD}) wSmallFwd(buf, totalN, stageLen, tid, nThreads, pi, meta);
      else if (op === ${OP_SMALL_INV}) wSmallInv(buf, totalN, stageLen, tid, nThreads, scaleR, pi, meta);
      else if (op === ${OP_POINT_MUL} || op === ${OP_POINT_SQR} || op === ${OP_POINT_SUMSQ}) wPoint(op, buf, totalN, tid, nThreads, p, ninv);
      else if (op === ${OP_CRT_CHUNK}) wCrt(stageLen, tid, nThreads);
      else if (op === ${OP_ZERO_FILL}) {
        const [from, to] = sliceRange(totalN - stageLen, tid, nThreads);
        buf.fill(0, stageLen + from, stageLen + to);
      } else {
        throw new Error('operation NTT inconnue : ' + op);
      }
    }
    Atomics.add(ctrl, 1, 1);
    Atomics.notify(ctrl, 1);
  }
} catch (err) {
  // Écrit le diagnostic dans le SAB partagé et réveille immédiatement le thread principal avant de quitter.
  reportWorkerError(err);
}
`;

// Délai maximal d'attente sur une barrière NTT synchrone (empêche tout interblocage permanent en cas de crash natif/OOM d'un worker).
const DEFAULT_WORKER_WAIT_TIMEOUT_MS = 60_000;
const WORKER_WAIT_SLICE_MS = 50;
const CTRL_SAB_BYTES = 1024;

let workerWaitTimeoutMs = DEFAULT_WORKER_WAIT_TIMEOUT_MS;

// Espace de travail NTT et pool de workers persistants (réutilisés entre appels, redimensionnés si maxN croît).
type Workspace = {
  capN: number;
  capOut: number;
  bufASab: SharedArrayBuffer;
  bufBSab: SharedArrayBuffer | undefined;
  rem1Sab: SharedArrayBuffer;
  rem2Sab: SharedArrayBuffer;
  bufA: Uint32Array;
  bufB: Uint32Array | undefined;
  rem1: Uint32Array;
  rem2: Uint32Array;
  ctrl: Int32Array | undefined;
  errBytes: Uint8Array | undefined;
  carryOut: Int32Array | undefined;
  workers: import('node:worker_threads').Worker[];
  numWorkers: number;
  gen: number;
  rem1Borrowed: boolean;
  workerError: unknown;
};

let ws: Workspace | undefined;

function readWorkerErrorMessage(w: Workspace): string | undefined {
  if (w.ctrl === undefined || w.errBytes === undefined) return undefined;
  const len = Atomics.load(w.ctrl, 10);
  if (len <= 0 || len > w.errBytes.length) return undefined;
  let out = '';
  for (let i = 0; i < len; i++) out += String.fromCharCode(w.errBytes[i]);
  return out;
}

function releaseWorkers(w: Workspace): void {
  if (w.ctrl !== undefined && w.numWorkers > 0) {
    // Signale aux workers de quitter proprement leur boucle Atomics.wait puis force la terminaison pour libérer les SAB.
    Atomics.store(w.ctrl, 0, -1);
    Atomics.notify(w.ctrl, 0);
  }
  for (const worker of w.workers) {
    void worker.terminate();
  }
  w.workers.length = 0;
}

/** Libère explicitement le pool de workers NTT et les SharedArrayBuffer associés (sans charger worker_threads si inactif). */
export function disposeNttPool(): void {
  if (ws === undefined) return;
  const current = ws;
  ws = undefined;
  releaseWorkers(current);
}

/** Utilitaire de test interne : éprouve la remontée d'exception d'un worker ou le délai watchdog sans interblocage. */
export function _testNttWorkerFailure(mode: 'exception' | 'timeout', timeoutMs = 100): void {
  const prevTimeout = workerWaitTimeoutMs;
  workerWaitTimeoutMs = timeoutMs;
  try {
    const w = ensureWorkspace(PARALLEL_MIN_N, PARALLEL_MIN_N, false);
    if (w.numWorkers === 0 || w.ctrl === undefined) return;
    if (mode === 'exception') {
      // Déclenche une opération inconnue côté workers (pi=0) pour éprouver le canal d'erreur SAB + nettoyage du pool.
      const ctrl = w.ctrl;
      ctrl[1] = 0;
      ctrl[2] = 999;
      ctrl[3] = 0;
      ctrl[4] = 0;
      ctrl[5] = 0;
      ctrl[6] = 0;
      ctrl[7] = 0;
      ctrl[8] = w.numWorkers + 1;
      w.gen++;
      Atomics.store(ctrl, 0, w.gen);
      Atomics.notify(ctrl, 0);
      waitWorkers(w);
    } else {
      // Simule la disparition silencieuse d'un worker (crash natif / terminate) avant la barrière.
      const ctrl = w.ctrl;
      ctrl[1] = 0;
      // N'incrémente pas gen : les workers dorment, simulant un blocage / crash silencieux de barrière.
      waitWorkers(w);
    }
  } finally {
    workerWaitTimeoutMs = prevTimeout;
  }
}

function targetWorkerCount(maxN: number): number {
  if (maxN < PARALLEL_MIN_N) return 0;
  // Chargement paresseux de node:os (0 ms au démarrage pour les petits n).
  const os = process.getBuiltinModule('node:os') as typeof import('node:os');
  const cores = Math.max(1, os.availableParallelism());
  if (cores <= 1) return 0;
  // Adapte le nombre de threads au volume : 8 threads sur 10M, jusqu'à 16 threads sur 100M..10B.
  const desiredThreads = maxN < 1_048_576 ? Math.min(8, cores) : Math.min(16, cores);
  return Math.max(0, desiredThreads - 1); // le thread principal participe en tant que tid = 0
}

function ensureWorkspace(maxN: number, maxOut: number, needBufB: boolean): Workspace {
  const wantWorkers = targetWorkerCount(maxN);
  if (
    ws !== undefined &&
    !ws.rem1Borrowed &&
    ws.capN >= maxN &&
    ws.capOut >= maxOut &&
    (!needBufB || ws.bufBSab !== undefined) &&
    ws.numWorkers >= wantWorkers
  ) {
    return ws;
  }
  const prev = ws;
  if (prev !== undefined) releaseWorkers(prev);
  // Si rem1 a été emprunté par un grand appel précédent, ne conserve pas son immense capacité pour un appel ultérieur plus petit.
  const keepCap = prev !== undefined && !prev.rem1Borrowed;
  const capN = keepCap ? Math.max(maxN, prev.capN) : maxN;
  const capOut = keepCap ? Math.max(maxOut, prev.capOut) : maxOut;
  const allocB = needBufB || (keepCap && prev.bufBSab !== undefined);
  const bufASab = new SharedArrayBuffer(capN * 4);
  const bufBSab = allocB ? new SharedArrayBuffer(capN * 4) : undefined;
  const rem1Sab = new SharedArrayBuffer(capOut * 4);
  const rem2Sab = new SharedArrayBuffer(capOut * 4);
  const next: Workspace = {
    capN,
    capOut,
    bufASab,
    bufBSab,
    rem1Sab,
    rem2Sab,
    bufA: new Uint32Array(bufASab),
    bufB: bufBSab !== undefined ? new Uint32Array(bufBSab) : undefined,
    rem1: new Uint32Array(rem1Sab),
    rem2: new Uint32Array(rem2Sab),
    ctrl: undefined,
    errBytes: undefined,
    carryOut: undefined,
    workers: [],
    numWorkers: 0,
    gen: 0,
    rem1Borrowed: false,
    workerError: undefined,
  };
  if (wantWorkers > 0) {
    // Chargement paresseux de node:worker_threads uniquement au-delà de PARALLEL_MIN_N (PERF-TS-9/11 intacts).
    const wt = process.getBuiltinModule('node:worker_threads') as typeof import('node:worker_threads');
    const { sab: twSab } = getSmallTwiddles();
    const ctrlSab = new SharedArrayBuffer(CTRL_SAB_BYTES);
    const carrySab = new SharedArrayBuffer((wantWorkers + 1) * 3 * 4);
    next.ctrl = new Int32Array(ctrlSab, 0, 16);
    next.errBytes = new Uint8Array(ctrlSab, 64);
    next.carryOut = new Int32Array(carrySab);
    next.numWorkers = wantWorkers;
    for (let tid = 1; tid <= wantWorkers; tid++) {
      const worker = new wt.Worker(WORKER_SCRIPT, {
        eval: true,
        workerData: { tid, ctrlSab, carrySab, twSab, bufASab, bufBSab, rem1Sab, rem2Sab },
      });
      // Mémorise toute erreur ou sortie inattendue si la boucle d'événements reprend entre deux appels dispatch.
      worker.on('error', (err) => {
        if (next.workerError === undefined) next.workerError = err;
        Atomics.store(next.ctrl!, 9, 1);
        Atomics.add(next.ctrl!, 1, wantWorkers);
        Atomics.notify(next.ctrl!, 1);
      });
      worker.on('exit', (code) => {
        if (Atomics.load(next.ctrl!, 0) >= 0) {
          if (next.workerError === undefined) {
            next.workerError = new Error(`worker NTT interrompu inopinément (code ${code})`);
          }
          Atomics.store(next.ctrl!, 9, 1);
          Atomics.add(next.ctrl!, 1, wantWorkers);
          Atomics.notify(next.ctrl!, 1);
        }
      });
      // unref() : dès que le thread principal termine, le processus sort sans délai ni terminate().
      worker.unref();
      next.workers.push(worker);
    }
  }
  ws = next;
  return next;
}

function sliceRange(total: number, t: number, nThreads: number): [number, number] {
  return [Math.floor((total * t) / nThreads), Math.floor((total * (t + 1)) / nThreads)];
}

function waitWorkers(w: Workspace): void {
  const ctrl = w.ctrl!;
  const deadline = Date.now() + workerWaitTimeoutMs;
  while (true) {
    if (Atomics.load(ctrl, 9) !== 0) break;
    const done = Atomics.load(ctrl, 1);
    if (done >= w.numWorkers) break;
    const remaining = deadline - Date.now();
    if (remaining <= 0) {
      releaseWorkers(w);
      if (ws === w) ws = undefined;
      throw new Error(`délai d'attente dépassé sur le pool de workers NTT (${workerWaitTimeoutMs} ms)`);
    }
    Atomics.wait(ctrl, 1, done, Math.min(remaining, WORKER_WAIT_SLICE_MS));
  }
  if (Atomics.load(ctrl, 9) !== 0) {
    const sabMsg = readWorkerErrorMessage(w);
    const cause = w.workerError ?? (sabMsg !== undefined ? new Error(sabMsg) : undefined);
    // Invalide le pool dégradé avant de lever : tout appel ultérieur recréera un pool sain au lieu de bloquer sur done >= numWorkers.
    releaseWorkers(w);
    if (ws === w) ws = undefined;
    throw new Error(
      sabMsg !== undefined ? `erreur fatale dans un worker NTT : ${sabMsg}` : 'erreur fatale dans un worker NTT',
      cause !== undefined ? { cause } : undefined,
    );
  }
}

// Exécute un travail synchrone sur le thread principal (tid=0) + workers (tid=1..nThreads-1).
function dispatch(
  w: Workspace,
  op: number,
  targetBuf: 0 | 1,
  pi: number,
  totalN: number,
  stageLen: number,
  applyScale: boolean,
  nThreads: number,
): void {
  const parallel = nThreads > 1 && w.ctrl !== undefined && w.numWorkers > 0;
  const activeThreads = parallel ? Math.min(nThreads, w.numWorkers + 1) : 1;
  if (parallel) {
    const ctrl = w.ctrl!;
    if (Atomics.load(ctrl, 9) !== 0) {
      waitWorkers(w);
    }
    ctrl[1] = 0;
    ctrl[2] = op;
    ctrl[3] = targetBuf;
    ctrl[4] = pi;
    ctrl[5] = totalN;
    ctrl[6] = stageLen;
    ctrl[7] = applyScale ? 1 : 0;
    ctrl[8] = activeThreads;
    w.gen++;
    Atomics.store(ctrl, 0, w.gen);
    Atomics.notify(ctrl, 0);
  }

  // Tranche du thread principal (tid = 0), pendant que les workers exécutent leurs tranches en parallèle.
  const buf = targetBuf === 0 ? w.bufA : w.bufB!;
  const meta = getPrimeMetas()[pi];
  const { p, ninv, r2 } = meta;
  const scaleR = applyScale ? montMul(montMul(modPow(totalN, p - 2, p, ninv, r2), r2, p, ninv), r2, p, ninv) : 0;

  if (op === OP_RADIX3_FWD) {
    const [jFrom, jTo] = sliceRange(stageLen / 3, 0, activeThreads);
    if (jFrom < jTo) stageRadix3Fwd(buf, totalN, stageLen, jFrom, jTo, meta);
  } else if (op === OP_RADIX3_INV) {
    const [jFrom, jTo] = sliceRange(stageLen / 3, 0, activeThreads);
    if (jFrom < jTo) stageRadix3Inv(buf, totalN, stageLen, jFrom, jTo, scaleR, meta);
  } else if (op === OP_RADIX4_FWD) {
    const [kFrom, kTo] = sliceRange(totalN / 4, 0, activeThreads);
    if (kFrom < kTo) stageRadix4Fwd(buf, stageLen, kFrom, kTo, meta);
  } else if (op === OP_RADIX4_INV) {
    const [kFrom, kTo] = sliceRange(totalN / 4, 0, activeThreads);
    if (kFrom < kTo) stageRadix4Inv(buf, stageLen, kFrom, kTo, scaleR, meta);
  } else if (op === OP_SMALL_FWD) {
    const [blkFrom, blkTo] = sliceRange(totalN / stageLen, 0, activeThreads);
    if (blkFrom < blkTo) smallBlocksFwd(buf, stageLen, blkFrom, blkTo, pi, meta, getSmallTwiddles().arr);
  } else if (op === OP_SMALL_INV) {
    const [blkFrom, blkTo] = sliceRange(totalN / stageLen, 0, activeThreads);
    if (blkFrom < blkTo) smallBlocksInv(buf, stageLen, blkFrom, blkTo, scaleR, pi, meta, getSmallTwiddles().arr);
  } else if (op === OP_POINT_MUL) {
    const [from, to] = sliceRange(totalN, 0, activeThreads);
    const bArr = w.bufB!;
    for (let i = from; i < to; i++) w.bufA[i] = montMul(w.bufA[i], bArr[i], p, ninv);
  } else if (op === OP_POINT_SQR) {
    const [from, to] = sliceRange(totalN, 0, activeThreads);
    for (let i = from; i < to; i++) {
      const v = buf[i];
      buf[i] = montMul(v, v, p, ninv);
    }
  } else if (op === OP_POINT_SUMSQ) {
    const [from, to] = sliceRange(totalN, 0, activeThreads);
    const bArr = w.bufB!;
    for (let i = from; i < to; i++) {
      const v = w.bufA[i];
      const s = bArr[i] + montMul(v, v, p, ninv);
      w.bufA[i] = s >= p ? s - p : s;
    }
  } else if (op === OP_CRT_CHUNK) {
    const [from, to] = sliceRange(stageLen, 0, activeThreads);
    const [c0, c1, c2] = crtChunk(w.rem1, w.rem2, w.bufA, from, to);
    if (w.carryOut !== undefined) {
      w.carryOut[0] = c0;
      w.carryOut[1] = c1;
      w.carryOut[2] = c2;
    }
  } else if (op === OP_ZERO_FILL) {
    const [from, to] = sliceRange(totalN - stageLen, 0, activeThreads);
    buf.fill(0, stageLen + from, stageLen + to);
  }

  if (parallel) {
    waitWorkers(w);
  }
}

// Transformée avant DIF mixte {1, 3, 9} * 2^k en place dans targetBuf.
function nttForward(w: Workspace, targetBuf: 0 | 1, pi: number, n: number, r: 1 | 3 | 9, m: number, threads: number): void {
  if (r === 9) {
    dispatch(w, OP_RADIX3_FWD, targetBuf, pi, n, n, false, threads);
    dispatch(w, OP_RADIX3_FWD, targetBuf, pi, n, 3 * m, false, threads);
  } else if (r === 3) {
    dispatch(w, OP_RADIX3_FWD, targetBuf, pi, n, n, false, threads);
  }
  if (m === 1) return;
  const kOdd = (Math.clz32(m) & 1) === 0;
  const smallBlock = Math.min(m, kOdd ? SMALL_ODD : SMALL_EVEN);
  for (let len = m; len > smallBlock; len /= 4) {
    dispatch(w, OP_RADIX4_FWD, targetBuf, pi, n, len, false, threads);
  }
  dispatch(w, OP_SMALL_FWD, targetBuf, pi, n, smallBlock, false, threads);
}

// Transformée inverse DIT mixte {1, 3, 9} * 2^k en place dans targetBuf, avec mise à l'échelle N^-1*R^2 fusionnée au dernier étage.
function nttInverse(w: Workspace, targetBuf: 0 | 1, pi: number, n: number, r: 1 | 3 | 9, m: number, threads: number): void {
  if (m > 1) {
    const kOdd = (Math.clz32(m) & 1) === 0;
    const smallBlock = Math.min(m, kOdd ? SMALL_ODD : SMALL_EVEN);
    const scaleOnSmall = r === 1 && m === smallBlock;
    dispatch(w, OP_SMALL_INV, targetBuf, pi, n, smallBlock, scaleOnSmall, threads);
    for (let len = smallBlock * 4; len <= m; len *= 4) {
      const scaleHere = r === 1 && len === m;
      dispatch(w, OP_RADIX4_INV, targetBuf, pi, n, len, scaleHere, threads);
    }
  }
  if (r === 3) {
    dispatch(w, OP_RADIX3_INV, targetBuf, pi, n, n, true, threads);
  } else if (r === 9) {
    dispatch(w, OP_RADIX3_INV, targetBuf, pi, n, 3 * m, false, threads);
    dispatch(w, OP_RADIX3_INV, targetBuf, pi, n, n, true, threads);
  }
}

// Charge src dans buf[0..src.length) et met à zéro [src.length..n).
function loadAndZero(w: Workspace, targetBuf: 0 | 1, src: Uint32Array, n: number, threads: number): void {
  const buf = targetBuf === 0 ? w.bufA : w.bufB!;
  buf.set(src, 0);
  if (src.length < n) {
    if (threads > 1 && n - src.length >= PARALLEL_MIN_N) {
      dispatch(w, OP_ZERO_FILL, targetBuf, 0, n, src.length, false, threads);
    } else {
      buf.fill(0, src.length, n);
    }
  }
}

// Reconstruit la sortie base 2^26 par CRT de Garner (parallélisé par tranches + propagation des retenues de frontière).
function finishCrt(w: Workspace, outLen: number, threads: number, zeroCopy: boolean): Uint32Array {
  const actualThreads = threads > 1 && w.ctrl !== undefined && w.numWorkers > 0 ? Math.min(threads, w.numWorkers + 1) : 1;
  if (actualThreads === 1) {
    const [c0, c1, c2] = crtChunk(w.rem1, w.rem2, w.bufA, 0, outLen);
    let len = outLen;
    if (c0 !== 0 || c1 !== 0 || c2 !== 0) {
      // Le dimensionnement outLen garantit que les retenues résiduelles restent nulles pour les produits exacts,
      // sauf en somme de carrés où un limbe supplémentaire peut dépasser.
      const extra = c2 !== 0 ? 3 : c1 !== 0 ? 2 : 1;
      const out = new Uint32Array(outLen + extra);
      out.set(w.rem1.subarray(0, outLen), 0);
      out[outLen] = c0;
      if (extra >= 2) out[outLen + 1] = c1;
      if (extra >= 3) out[outLen + 2] = c2;
      return trim(out);
    }
    while (len > 0 && w.rem1[len - 1] === 0) len--;
    if (zeroCopy && outLen >= ZERO_COPY_MIN_OUT) {
      w.rem1Borrowed = true;
      return w.rem1.subarray(0, len);
    }
    return w.rem1.slice(0, len);
  }

  dispatch(w, OP_CRT_CHUNK, 0, 0, outLen, outLen, false, actualThreads);
  const carryOut = w.carryOut!;
  // Propage la retenue de sortie [c0, c1, c2] de chaque tranche t dans la tranche t+1 (touche 1..3 limbes par frontière).
  for (let t = 0; t < actualThreads - 1; t++) {
    let c0 = carryOut[t * 3];
    let c1 = carryOut[t * 3 + 1];
    let c2 = carryOut[t * 3 + 2];
    if (c0 === 0 && c1 === 0 && c2 === 0) continue;
    const [nextFrom, nextTo] = sliceRange(outLen, t + 1, actualThreads);
    let i = nextFrom;
    while ((c0 !== 0 || c1 !== 0 || c2 !== 0) && i < nextTo) {
      const s = w.rem1[i] + c0;
      if (s >= LIMB_BASE) {
        w.rem1[i] = s - LIMB_BASE;
        c0 = c1 + 1;
        c1 = c2;
        c2 = 0;
        if (c0 >= LIMB_BASE) {
          c0 -= LIMB_BASE;
          c1++;
        }
      } else {
        w.rem1[i] = s;
        c0 = c1;
        c1 = c2;
        c2 = 0;
      }
      i++;
    }
    if (c0 !== 0 || c1 !== 0 || c2 !== 0) {
      // Retenue traversant toute la tranche t+1 : l'ajoute à la retenue de sortie de t+1.
      const base = (t + 1) * 3;
      let s0 = carryOut[base] + c0;
      let q = 0;
      if (s0 >= LIMB_BASE) { s0 -= LIMB_BASE; q = 1; }
      let s1 = carryOut[base + 1] + c1 + q;
      q = 0;
      if (s1 >= LIMB_BASE) { s1 -= LIMB_BASE; q = 1; }
      carryOut[base] = s0;
      carryOut[base + 1] = s1;
      carryOut[base + 2] += c2 + q;
    }
  }
  const lastBase = (actualThreads - 1) * 3;
  const lc0 = carryOut[lastBase];
  const lc1 = carryOut[lastBase + 1];
  const lc2 = carryOut[lastBase + 2];
  if (lc0 !== 0 || lc1 !== 0 || lc2 !== 0) {
    const extra = lc2 !== 0 ? 3 : lc1 !== 0 ? 2 : 1;
    const out = new Uint32Array(outLen + extra);
    out.set(w.rem1.subarray(0, outLen), 0);
    out[outLen] = lc0;
    if (extra >= 2) out[outLen + 1] = lc1;
    if (extra >= 3) out[outLen + 2] = lc2;
    return trim(out);
  }
  let len = outLen;
  while (len > 0 && w.rem1[len - 1] === 0) len--;
  if (zeroCopy && outLen >= ZERO_COPY_MIN_OUT) {
    // Marque rem1 comme emprunté : tout appel NTT ultérieur allouera un tampon neuf sans corrompre la sortie rendue.
    w.rem1Borrowed = true;
    return w.rem1.subarray(0, len);
  }
  return w.rem1.slice(0, len);
}

// --- Produits scolaires et NTT en base 2^26 ---

function trim(a: Uint32Array): Uint32Array {
  let len = a.length;
  while (len > 0 && a[len - 1] === 0) len--;
  return len === a.length ? a : a.subarray(0, len);
}

function schoolbookMul(a: Uint32Array, b: Uint32Array): Uint32Array {
  const la = a.length;
  const lb = b.length;
  if (la === 0 || lb === 0) return new Uint32Array(0);
  const out = new Uint32Array(la + lb);
  for (let i = 0; i < la; i++) {
    const ai = a[i];
    if (ai === 0) continue;
    let carry = 0;
    for (let j = 0; j < lb; j++) {
      // ai * bj + out[i+j] + carry <= (2^26 - 1)^2 + 2*(2^26 - 1) = 2^52 - 1 < 2^53 : exact en float64 sans découpage ni division.
      const v = ai * b[j] + out[i + j] + carry;
      const q = Math.floor(v * INV2_26);
      out[i + j] = v - q * LIMB_BASE;
      carry = q;
    }
    out[i + lb] = carry;
  }
  return trim(out);
}

/** Carré exact a^2 en base 2^26 via NTT Montgomery 3 premiers (ou scolaire pour petits opérandes). */
export function nttSqr(a: Uint32Array, maxNHint = 0, maxOutHint = 0, zeroCopy = false): Uint32Array {
  if (a.length === 0) return new Uint32Array(0);
  if (a.length <= SCHOOLBOOK_LIMIT) return schoolbookMul(a, a);
  const outLen = 2 * a.length;
  const { n, r, m } = chooseNttLen(outLen);
  // Si maxNHint est fourni (boucle fast/matrix), réserve bufB dès le départ (pages virtuelles non touchées jusqu'au dernier bit) pour éviter de recréer le pool.
  const w = ensureWorkspace(Math.max(n, maxNHint), Math.max(outLen, maxOutHint), maxNHint > 0);
  const threads = n >= PARALLEL_MIN_N ? w.numWorkers + 1 : 1;

  for (let pi = 0; pi < 3; pi++) {
    loadAndZero(w, 0, a, n, threads);
    nttForward(w, 0, pi, n, r, m, threads);
    dispatch(w, OP_POINT_SQR, 0, pi, n, n, false, threads);
    nttInverse(w, 0, pi, n, r, m, threads);
    if (pi === 0) w.rem1.set(w.bufA.subarray(0, outLen), 0);
    else if (pi === 1) w.rem2.set(w.bufA.subarray(0, outLen), 0);
  }
  return finishCrt(w, outLen, threads, zeroCopy);
}

/** Produit exact a*b en base 2^26 via NTT Montgomery 3 premiers (ou scolaire pour petits opérandes). */
export function nttMul(a: Uint32Array, b: Uint32Array, maxNHint = 0, maxOutHint = 0, zeroCopy = false): Uint32Array {
  if (a.length === 0 || b.length === 0) return new Uint32Array(0);
  if (Math.min(a.length, b.length) <= SCHOOLBOOK_LIMIT) return schoolbookMul(a, b);
  const outLen = a.length + b.length;
  const { n, r, m } = chooseNttLen(outLen);
  const w = ensureWorkspace(Math.max(n, maxNHint), Math.max(outLen, maxOutHint), true);
  const threads = n >= PARALLEL_MIN_N ? w.numWorkers + 1 : 1;

  for (let pi = 0; pi < 3; pi++) {
    loadAndZero(w, 0, a, n, threads);
    nttForward(w, 0, pi, n, r, m, threads);
    loadAndZero(w, 1, b, n, threads);
    nttForward(w, 1, pi, n, r, m, threads);
    dispatch(w, OP_POINT_MUL, 0, pi, n, n, false, threads);
    nttInverse(w, 0, pi, n, r, m, threads);
    if (pi === 0) w.rem1.set(w.bufA.subarray(0, outLen), 0);
    else if (pi === 1) w.rem2.set(w.bufA.subarray(0, outLen), 0);
  }
  return finishCrt(w, outLen, threads, zeroCopy);
}

/** Somme de carrés exacte a^2 + b^2 en base 2^26 en une seule INTT par premier (3 NTT au lieu de 4). */
export function nttSumSq(a: Uint32Array, b: Uint32Array, maxNHint = 0, maxOutHint = 0, zeroCopy = false): Uint32Array {
  if (a.length === 0) return nttSqr(b, maxNHint, maxOutHint, zeroCopy);
  if (b.length === 0) return nttSqr(a, maxNHint, maxOutHint, zeroCopy);
  if (Math.max(a.length, b.length) <= SCHOOLBOOK_LIMIT) return addLimbs(schoolbookMul(a, a), schoolbookMul(b, b));
  const outLen = 2 * Math.max(a.length, b.length);
  const { n, r, m } = chooseNttLen(outLen);
  const w = ensureWorkspace(Math.max(n, maxNHint), Math.max(outLen, maxOutHint), true);
  const threads = n >= PARALLEL_MIN_N ? w.numWorkers + 1 : 1;

  for (let pi = 0; pi < 3; pi++) {
    // Calcule NTT(a)^2 directement dans bufB, puis NTT(b)^2 + bufB dans bufA : aucune copie de 1,125 Gio.
    loadAndZero(w, 1, a, n, threads);
    nttForward(w, 1, pi, n, r, m, threads);
    dispatch(w, OP_POINT_SQR, 1, pi, n, n, false, threads);
    loadAndZero(w, 0, b, n, threads);
    nttForward(w, 0, pi, n, r, m, threads);
    dispatch(w, OP_POINT_SUMSQ, 0, pi, n, n, false, threads);
    nttInverse(w, 0, pi, n, r, m, threads);
    if (pi === 0) w.rem1.set(w.bufA.subarray(0, outLen), 0);
    else if (pi === 1) w.rem2.set(w.bufA.subarray(0, outLen), 0);
  }
  return finishCrt(w, outLen, threads, zeroCopy);
}

// --- Opérations linéaires en base 2^26 ---

function addLimbs(a: Uint32Array, b: Uint32Array): Uint32Array {
  const la = a.length;
  const lb = b.length;
  const len = Math.max(la, lb);
  const out = new Uint32Array(len + 1);
  let carry = 0;
  for (let i = 0; i < len; i++) {
    const s = (i < la ? a[i] : 0) + (i < lb ? b[i] : 0) + carry;
    if (s >= LIMB_BASE) {
      out[i] = s - LIMB_BASE;
      carry = 1;
    } else {
      out[i] = s;
      carry = 0;
    }
  }
  if (carry !== 0) {
    out[len] = carry;
    return out;
  }
  return trim(out.subarray(0, len));
}

function subLimbs(a: Uint32Array, b: Uint32Array): Uint32Array {
  const la = a.length;
  const lb = b.length;
  const out = new Uint32Array(la);
  let borrow = 0;
  for (let i = 0; i < la; i++) {
    const d = a[i] - (i < lb ? b[i] : 0) - borrow;
    if (d < 0) {
      out[i] = d + LIMB_BASE;
      borrow = 1;
    } else {
      out[i] = d;
      borrow = 0;
    }
  }
  return trim(out);
}

// Combinaison linéaire exacte coefB*B - coefA*A - 2*sign >= 0 en une seule passe (formules de doublement GMP).
function gmpLinear(a: Uint32Array, b: Uint32Array, coefB: number, coefA: number, sign: number): Uint32Array {
  const la = a.length;
  const lb = b.length;
  const len = Math.max(la, lb);
  const out = new Uint32Array(len + 1);
  let carry = -2 * sign;
  for (let i = 0; i < len; i++) {
    const v = coefB * (i < lb ? b[i] : 0) - coefA * (i < la ? a[i] : 0) + carry;
    const q = Math.floor(v * INV2_26);
    out[i] = v - q * LIMB_BASE;
    carry = q;
  }
  if (carry > 0) {
    out[len] = carry;
    return out;
  }
  return trim(out.subarray(0, len));
}

// Calcule 2*f1 - f >= 0 en une seule passe pour le dernier bit pair du doublement rapide.
function twoF1MinusF(f1: Uint32Array, f: Uint32Array): Uint32Array {
  const l1 = f1.length;
  const lf = f.length;
  const out = new Uint32Array(l1 + 1);
  let carry = 0;
  for (let i = 0; i < l1; i++) {
    const v = 2 * f1[i] - (i < lf ? f[i] : 0) + carry;
    const q = Math.floor(v * INV2_26);
    out[i] = v - q * LIMB_BASE;
    carry = q;
  }
  if (carry > 0) {
    out[l1] = carry;
    return out;
  }
  return trim(out.subarray(0, l1));
}

// Dimensionne d'avance le tampon maximal NTT pour n (évite toute réallocation de SharedArrayBuffer en cours de boucle).
function estimateMaxDims(n: number): { maxN: number; maxOut: number } {
  // log2(phi) < 0,694242 : ceil(n * 0,694242 / 26) + 4 limbes (267 016 158 <= 9*2^25 à F(10^10)).
  const estLimbs = Math.ceil((n * 0.694242) / LIMB_BITS) + 4;
  // Le dernier bit multiplie deux opérandes d'environ estLimbs/2, produisant au plus estLimbs + 2 limbes.
  const maxOut = estLimbs + 2;
  const { n: maxN } = chooseNttLen(maxOut);
  return { maxN, maxOut };
}

/** Doublement rapide GMP (2 carrés par bit, 1 produit ou 1 somme de carrés au dernier bit) en base binaire 2^26. */
export function computeDoublingBinary(n: number, out: BinarySink): void {
  if (n === 0) {
    out.limbs = EMPTY;
    out.len = 0;
    out.limbBits = LIMB_BITS;
    return;
  }
  const bits = n.toString(2);
  const { maxN, maxOut } = estimateMaxDims(n);
  let f: Uint32Array = EMPTY; // F(0) = 0
  let f1: Uint32Array = new Uint32Array([1]); // F(1) = 1
  let sign = 1; // (-1)^0

  for (let i = 0; i < bits.length - 1; i++) {
    // Libère chaque opérande dès son carré calculé pour réduire le pic mémoire aux derniers tours de 10B.
    const a2 = nttSqr(f, maxN, maxOut);
    f = EMPTY;
    const b2 = nttSqr(f1, maxN, maxOut);
    f1 = EMPTY;
    if (bits.charCodeAt(i) === 48) {
      // Bit 0 : F(2k) = 2*F(k+1)^2 - 3*F(k)^2 - 2*(-1)^k, F(2k+1) = F(k+1)^2 + F(k)^2.
      f = gmpLinear(a2, b2, 2, 3, sign);
      f1 = addLimbs(b2, a2);
      sign = 1;
    } else {
      // Bit 1 : F(2k+1) = F(k+1)^2 + F(k)^2, F(2k+2) = 3*F(k+1)^2 - 2*F(k)^2 - 2*(-1)^k.
      f = addLimbs(b2, a2);
      f1 = gmpLinear(a2, b2, 3, 2, sign);
      sign = -1;
    }
  }

  // Dernier bit : 3 NTT (2 avant + 1 arrière), libération de f1 avant le produit final, zéro-copie >= 1,3 Gbits.
  let res: Uint32Array;
  if (bits.charCodeAt(bits.length - 1) === 48) {
    const lucas = twoF1MinusF(f1, f);
    f1 = EMPTY;
    res = nttMul(f, lucas, maxN, maxOut, true);
  } else {
    res = nttSumSq(f, f1, maxN, maxOut, true);
  }
  out.limbs = res;
  out.len = res.length;
  out.limbBits = LIMB_BITS;
}

/** Paire [F(n), F(n+1)] en base binaire 2^26 par doublement rapide (amorce de streamFibRange pour start >= NTT_FROM). */
export function computeDoublingPairBinary(n: number): [Uint32Array, Uint32Array] {
  if (n === 0) return [EMPTY, new Uint32Array([1])];
  const bits = n.toString(2);
  const { maxN, maxOut } = estimateMaxDims(n + 1);
  let f: Uint32Array = EMPTY;
  let f1: Uint32Array = new Uint32Array([1]);
  let sign = 1;

  for (let i = 0; i < bits.length; i++) {
    const a2 = nttSqr(f, maxN, maxOut);
    f = EMPTY;
    const b2 = nttSqr(f1, maxN, maxOut);
    f1 = EMPTY;
    if (bits.charCodeAt(i) === 48) {
      f = gmpLinear(a2, b2, 2, 3, sign);
      f1 = addLimbs(b2, a2);
      sign = 1;
    } else {
      f = addLimbs(b2, a2);
      f1 = gmpLinear(a2, b2, 3, 2, sign);
      sign = -1;
    }
  }
  return [f, f1];
}

/** Exponentiation matricielle symétrique (3 carrés par bit, 1 produit ou 1 somme de carrés au dernier bit) en base binaire 2^26. */
export function computeMatrixBinary(n: number, out: BinarySink): void {
  if (n === 0) {
    out.limbs = EMPTY;
    out.len = 0;
    out.limbBits = LIMB_BITS;
    return;
  }
  const bits = n.toString(2);
  const { maxN, maxOut } = estimateMaxDims(n);
  let a: Uint32Array = new Uint32Array([1]); // matrice identité [[1, 0], [0, 1]]
  let b: Uint32Array = EMPTY;
  let c: Uint32Array = new Uint32Array([1]);

  for (let i = 0; i < bits.length - 1; i++) {
    // Libère a, b, c dès leur carré obtenu, puis aa/bb/cc dès leur addition pour éviter 6 grands tableaux simultanés (~1,5 Go économisés à 10B).
    let aa = nttSqr(a, maxN, maxOut);
    a = EMPTY;
    let bb = nttSqr(b, maxN, maxOut);
    b = EMPTY;
    let cc = nttSqr(c, maxN, maxOut);
    c = EMPTY;
    a = addLimbs(aa, bb);
    aa = EMPTY;
    c = addLimbs(bb, cc);
    bb = EMPTY;
    cc = EMPTY;
    b = subLimbs(a, c);
    if (bits.charCodeAt(i) === 49) {
      // Écrase l'ancien c avant d'allouer le nouveau a = b + c pour éviter trois grands tableaux vivants ensemble.
      c = b;
      b = a;
      a = addLimbs(b, c);
    }
  }

  // Dernier bit : seul F(n) est utile — libère c (et a si pair) avant le produit final pour limiter la RAM pic à 10B.
  let res: Uint32Array;
  if (bits.charCodeAt(bits.length - 1) === 48) {
    const sum = addLimbs(a, c);
    a = EMPTY;
    c = EMPTY;
    res = nttMul(b, sum, maxN, maxOut, true);
  } else {
    c = EMPTY;
    res = nttSumSq(a, b, maxN, maxOut, true);
  }
  out.limbs = res;
  out.len = res.length;
  out.limbBits = LIMB_BITS;
}
