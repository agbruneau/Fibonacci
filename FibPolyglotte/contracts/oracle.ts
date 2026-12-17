// Lecture et vérification de l'oracle binaire canonique « FIBC » v1 (F(0) … F(2000)). Aucun terme n'est calculé ici.
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const file = fileURLToPath(new URL('./oracle.fibc', import.meta.url));

export const FIBC_MAGIC = 'FIBC';
export const FIBC_VERSION = 1;
export const FIBC_HEADER_SIZE = 24;
/** Borne maximale canonique de bitlen (2^61 bits, ARC-03) : évite tout débordement uint64 sur 24 + 8*L. */
export const FIBC_MAX_BITLEN = 1n << 61n;

export type FibcFrame = {
  readonly n: bigint;
  readonly bitlen: bigint;
  readonly limbs: readonly bigint[];
  readonly raw: Buffer;
  readonly value: bigint;
};

/** Nombre de limbs uint64 pour bitlen : 0 si bitlen == 0, sinon floor((bitlen - 1)/64) + 1. */
export function limbsCount(bitlen: bigint): bigint {
  return bitlen === 0n ? 0n : (bitlen - 1n) / 64n + 1n;
}

/** Longueur en bits d'un uint64 non nul (1..64), ou 0 pour 0n. */
export function bitLen64(v: bigint): bigint {
  if (v === 0n) return 0n;
  let b = 0n;
  let x = v;
  if (x >= 1n << 32n) { x >>= 32n; b += 32n; }
  if (x >= 1n << 16n) { x >>= 16n; b += 16n; }
  if (x >= 1n << 8n) { x >>= 8n; b += 8n; }
  if (x >= 1n << 4n) { x >>= 4n; b += 4n; }
  if (x >= 1n << 2n) { x >>= 2n; b += 2n; }
  if (x >= 1n << 1n) { x >>= 1n; b += 1n; }
  return b + 1n;
}

/** Longueur en bits exacte d'un bigint >= 0, en base 16 (zéro base 10). */
export function bitLenBig(v: bigint): bigint {
  if (v < 0n) throw new RangeError(`valeur négative : ${v}`);
  if (v === 0n) return 0n;
  const hex = v.toString(16);
  const topNibble = parseInt(hex[0], 16);
  const topBits = topNibble >= 8 ? 4 : topNibble >= 4 ? 3 : topNibble >= 2 ? 2 : 1;
  return BigInt((hex.length - 1) * 4 + topBits);
}

/** Encode (n, value) en trame binaire canonique « FIBC » v1 little-endian. */
export function encodeFibc(n: number | bigint, value: bigint): Buffer {
  const nBig = typeof n === 'bigint' ? n : BigInt(n);
  if (nBig < 0n) throw new RangeError(`indice négatif : ${nBig}`);
  if (value < 0n) throw new RangeError(`valeur négative`);
  const bitlen = bitLenBig(value);
  if ((bitlen === 0n) !== (nBig === 0n)) {
    throw new Error(`invariant bitlen==0 ssi n==0 violé (n=${nBig}, bitlen=${bitlen})`);
  }
  if (bitlen > FIBC_MAX_BITLEN) {
    throw new RangeError(`bitlen FIBC hors limite (> 2^61) : ${bitlen}`);
  }
  const count = Number(limbsCount(bitlen));
  const out = Buffer.allocUnsafe(FIBC_HEADER_SIZE + count * 8);
  out.write(FIBC_MAGIC, 0, 4, 'ascii');
  out.writeUInt32LE(FIBC_VERSION, 4);
  out.writeBigUInt64LE(nBig, 8);
  out.writeBigUInt64LE(bitlen, 16);
  let x = value;
  const mask = 0xffff_ffff_ffff_ffffn;
  for (let i = 0; i < count; i++) {
    out.writeBigUInt64LE(x & mask, FIBC_HEADER_SIZE + i * 8);
    x >>= 64n;
  }
  return out;
}

/** Décode une trame « FIBC » v1 depuis buf à partir de offset, et rend la trame et le nouvel offset. */
export function decodeFibcFrame(buf: Buffer, offset = 0): { frame: FibcFrame; nextOffset: number } {
  if (offset + FIBC_HEADER_SIZE > buf.length) {
    throw new Error(`trame FIBC tronquée à l'octet ${offset} (reste ${buf.length - offset} o < 24 o)`);
  }
  const magic = buf.toString('latin1', offset, offset + 4);
  if (magic !== FIBC_MAGIC) {
    throw new Error(`magic FIBC invalide à l'octet ${offset} : ${JSON.stringify(magic)}`);
  }
  const version = buf.readUInt32LE(offset + 4);
  if (version !== FIBC_VERSION) {
    throw new Error(`version FIBC non supportée : ${version}`);
  }
  const n = buf.readBigUInt64LE(offset + 8);
  const bitlen = buf.readBigUInt64LE(offset + 16);
  if ((bitlen === 0n) !== (n === 0n)) {
    throw new Error(`invariant bitlen==0 ssi n==0 violé (n=${n}, bitlen=${bitlen})`);
  }
  if (bitlen > FIBC_MAX_BITLEN) {
    throw new RangeError(`bitlen FIBC hors limite (> 2^61) : ${bitlen}`);
  }
  const countBig = limbsCount(bitlen);
  const payloadBytesBig = countBig * 8n;
  const availBig = BigInt(buf.length - offset - FIBC_HEADER_SIZE);
  if (payloadBytesBig > availBig) {
    throw new Error(`payload FIBC tronqué pour n=${n} (attendu ${payloadBytesBig} o, disponible ${availBig} o)`);
  }
  const count = Number(countBig);
  const payloadBytes = Number(payloadBytesBig);
  const end = offset + FIBC_HEADER_SIZE + payloadBytes;
  const limbs: bigint[] = new Array(count);
  for (let i = 0; i < count; i++) {
    limbs[i] = buf.readBigUInt64LE(offset + FIBC_HEADER_SIZE + i * 8);
  }
  if (count > 0) {
    const top = limbs[count - 1];
    if (top === 0n) throw new Error(`limbe de tête nul interdit (n=${n})`);
    const actualBits = 64n * BigInt(count - 1) + bitLen64(top);
    if (actualBits !== bitlen) {
      throw new Error(`bitlen incohérent pour n=${n} : en-tête=${bitlen}, réel=${actualBits}`);
    }
  }
  // Reconstruction BigInt par concaténation hexadécimale en O(L) (zéro boucle quadratique, zéro base 10).
  let value = 0n;
  if (count > 0) {
    const hexParts = new Array<string>(count);
    hexParts[0] = limbs[count - 1].toString(16);
    for (let i = 1; i < count; i++) {
      hexParts[i] = limbs[count - 1 - i].toString(16).padStart(16, '0');
    }
    value = BigInt(`0x${hexParts.join('')}`);
  }
  const raw = buf.subarray(offset, end);
  return { frame: { n, bitlen, limbs: Object.freeze(limbs), raw, value }, nextOffset: end };
}

/** Décode un flux concaténé de trames « FIBC » v1 (sans octet résiduel). */
export function decodeFibcAll(buf: Buffer): FibcFrame[] {
  const frames: FibcFrame[] = [];
  let offset = 0;
  while (offset < buf.length) {
    const { frame, nextOffset } = decodeFibcFrame(buf, offset);
    frames.push(frame);
    offset = nextOffset;
  }
  return frames;
}

/** Lecture brute de contracts/oracle.fibc. Lève si le fichier manque. */
export function rawOracle(): Buffer {
  if (!existsSync(file)) throw new Error('oracle absent : contracts/oracle.fibc');
  return readFileSync(file);
}

/** Trames décodées de l'oracle binaire, telles quelles. */
export function frames(): FibcFrame[] {
  return decodeFibcAll(rawOracle());
}

/** ORA-01 à ORA-06 : [identifiant, comportement, vérification] sur l'oracle binaire « FIBC » v1. */
export const CHECKS: [id: string, title: string, run: (f: FibcFrame[]) => void][] = [
  ['ORA-01', 'le fichier oracle.fibc contient 2 001 trames « FIBC » v1 valides', (f) => assert.equal(f.length, 2001)],
  ['ORA-02', 'chaque trame respecte l’en-tête « FIBC » v1 et ses limbs normalisés', (f) => {
    for (const fr of f) {
      assert.equal(fr.raw.toString('latin1', 0, 4), FIBC_MAGIC);
      assert.equal(fr.raw.readUInt32LE(4), FIBC_VERSION);
      assert.equal(fr.bitlen === 0n, fr.n === 0n);
      assert.equal(fr.limbs.length, Number(limbsCount(fr.bitlen)));
      if (fr.limbs.length > 0) assert.notEqual(fr.limbs[fr.limbs.length - 1], 0n);
    }
  }],
  ['ORA-03', 'les indices vont de 0 à 2000, consécutifs et dans l’ordre', (f) =>
    f.forEach((fr, i) => assert.equal(fr.n, BigInt(i)))],
  ['ORA-04', 'F(0) = 0 (bitlen 0) et F(1) = 1 (bitlen 1)', (f) => {
    assert.equal(f[0].value, 0n);
    assert.equal(f[0].bitlen, 0n);
    assert.equal(f[1].value, 1n);
    assert.equal(f[1].bitlen, 1n);
  }],
  ['ORA-05', 'chaque terme est la somme binaire exacte des deux précédents', (f) => {
    for (let i = 2; i < f.length; i++) assert.equal(f[i].value, f[i - 1].value + f[i - 2].value, `n = ${i}`);
  }],
  ['ORA-06', 'F(2000) compte exactement 1 388 bits (22 limbs uint64)', (f) => {
    assert.equal(f[2000].bitlen, 1388n);
    assert.equal(f[2000].limbs.length, 22);
  }],
];

let cacheTerms: readonly bigint[] | undefined;
let cacheRawFrames: readonly Buffer[] | undefined;

function ensureValidated(): FibcFrame[] {
  const f = frames();
  for (const [id, , run] of CHECKS) {
    try {
      run(f);
    } catch (cause) {
      throw new Error(`oracle invalide : ${id} échoue`, { cause });
    }
  }
  return f;
}

/** F(0) … F(2000) en BigInt binaire pur (tableau gelé). Un oracle absent ou corrompu lève. */
export function terms(): readonly bigint[] {
  if (cacheTerms) return cacheTerms;
  const f = ensureValidated();
  cacheRawFrames = Object.freeze(f.map((fr) => fr.raw));
  return (cacheTerms = Object.freeze(f.map((fr) => fr.value)));
}

/** Trames « FIBC » v1 brutes pour F(0) … F(2000) (tableau gelé). */
export function rawFrames(): readonly Buffer[] {
  if (cacheRawFrames) return cacheRawFrames;
  terms();
  return cacheRawFrames!;
}
