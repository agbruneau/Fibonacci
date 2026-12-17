// Encodage, diffusion tamponnée et décodage du format binaire canonique « FIBC » v1 (little-endian, zéro base 10).
// Aucun import Node : zéro coût au démarrage.

export type ByteOutput = {
  write(chunk: Uint8Array | string, encoding?: 'latin1'): unknown;
};

export type FibcFrame = {
  readonly n: number;
  readonly bitLen: number;
  readonly value: bigint;
};

export const FIBC_HEADER_BYTES = 24;
export const FIBC_VERSION = 1;
/** Borne maximale canonique de bitlen (2^61 bits, ARC-03) : empêche tout débordement uint64 sur 24 + 8*L. */
export const FIBC_MAX_BITLEN = 1n << 61n;
export const STREAM_BUF_SIZE = 64 * 1024; // 64 Kio

const MAX_SAFE_BIGINT = BigInt(Number.MAX_SAFE_INTEGER);

const IS_LE = new Uint8Array(new Uint32Array([1]).buffer)[0] === 1;
const TWO32 = 4_294_967_296;
const U32_MASK = 0xffffffffn;
const SMALL_BIGINT_LIMIT = 1n << 256n;
const HEX_CHARS = '0123456789abcdef';

// Table de décodage d'un chiffre hexadécimal ASCII ('0'-'9', 'a'-'f', 'A'-'F').
function hexVal(code: number): number {
  if (code <= 0x39) return code - 0x30;
  return (code | 0x20) - 0x57;
}

/** Tampon réutilisable de diffusion binaire/ASCII (64 Kio par défaut), sans allocation par terme. */
export class BufferedWriter {
  readonly buf: Uint8Array;
  readonly view: DataView;
  readonly out: ByteOutput;
  pos = 0;

  constructor(out: ByteOutput, size = STREAM_BUF_SIZE) {
    this.out = out;
    this.buf = new Uint8Array(size);
    this.view = new DataView(this.buf.buffer, this.buf.byteOffset, this.buf.byteLength);
  }

  flush(): void {
    if (this.pos === 0) return;
    // Copie la tranche pleine (1 alloc par 64 Kio) : protège contre le tamponnage asynchrone des tubes Node et les harnais de test.
    this.out.write(this.buf.slice(0, this.pos));
    this.pos = 0;
  }

  ensure(need: number): void {
    if (this.pos + need > this.buf.length) this.flush();
  }

  writeHeader(n: number, bitLen: number): void {
    if (!Number.isSafeInteger(n) || n < 0) throw new RangeError(`indice FIBC invalide : ${n}`);
    if (!Number.isSafeInteger(bitLen) || bitLen < 0) throw new RangeError(`bitLen FIBC invalide : ${bitLen}`);
    if ((n === 0) !== (bitLen === 0)) {
      throw new Error(`invariant bitlen==0 ssi n==0 violé (n=${n}, bitLen=${bitLen})`);
    }
    this.ensure(FIBC_HEADER_BYTES);
    const b = this.buf;
    const v = this.view;
    const p = this.pos;
    b[p] = 0x46; // 'F'
    b[p + 1] = 0x49; // 'I'
    b[p + 2] = 0x42; // 'B'
    b[p + 3] = 0x43; // 'C'
    v.setUint32(p + 4, FIBC_VERSION, true);
    v.setUint32(p + 8, n >>> 0, true);
    v.setUint32(p + 12, Math.floor(n / TWO32), true);
    v.setUint32(p + 16, bitLen >>> 0, true);
    v.setUint32(p + 20, Math.floor(bitLen / TWO32), true);
    this.pos = p + FIBC_HEADER_BYTES;
  }

  writeU32LE(word: number): void {
    this.ensure(4);
    this.view.setUint32(this.pos, word >>> 0, true);
    this.pos += 4;
  }

  writeByte(byte: number): void {
    if (this.pos >= this.buf.length) this.flush();
    this.buf[this.pos++] = byte;
  }

  writeZeros(count: number): void {
    let rem = count;
    while (rem > 0) {
      if (this.pos >= this.buf.length) this.flush();
      const take = Math.min(rem, this.buf.length - this.pos);
      this.buf.fill(0, this.pos, this.pos + take);
      this.pos += take;
      rem -= take;
    }
  }

  writeBytes(src: Uint8Array): void {
    const n = src.length;
    if (n === 0) return;
    if (this.pos + n <= this.buf.length) {
      this.buf.set(src, this.pos);
      this.pos += n;
      return;
    }
    this.flush();
    if (n < this.buf.length) {
      this.buf.set(src, 0);
      this.pos = n;
      return;
    }
    let off = 0;
    while (off < n) {
      const take = Math.min(this.buf.length, n - off);
      this.buf.set(src.subarray(off, off + take), 0);
      this.pos = take;
      this.flush();
      off += take;
    }
  }

  writeAscii(text: string): void {
    const n = text.length;
    if (n === 0) return;
    let i = 0;
    while (i < n) {
      if (this.pos >= this.buf.length) this.flush();
      const cap = Math.min(n - i, this.buf.length - this.pos);
      const b = this.buf;
      let p = this.pos;
      for (let k = 0; k < cap; k++) b[p++] = text.charCodeAt(i + k);
      this.pos = p;
      i += cap;
    }
  }
}

/** Longueur en bits d'un entier représenté en limbes uint32 base 2^32 (strict O(1)). */
export function bitLenWords32(limbs: Uint32Array, len: number): number {
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  if (l === 0) return 0;
  return (l - 1) * 32 + (32 - Math.clz32(limbs[l - 1]));
}

/** Longueur en bits d'un entier représenté en limbes base 2^26 (strict O(1)). */
export function bitLenBase26(limbs: Uint32Array, len: number): number {
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  if (l === 0) return 0;
  return (l - 1) * 26 + (32 - Math.clz32(limbs[l - 1]));
}

/** Longueur en bits d'un BigInt positif ou nul (zéro base 10 : shifts directs <= 256 bits, sinon hexadécimal linéaire C++). */
export function bitLenBigInt(x: bigint): number {
  if (x === 0n) return 0;
  if (x < SMALL_BIGINT_LIMIT) {
    let bits = 0;
    let v = x;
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
  const hex = x.toString(16);
  return (hex.length - 1) * 4 + (32 - Math.clz32(hexVal(hex.charCodeAt(0))));
}

/** Écrit une trame « FIBC » v1 depuis des limbes base 2^32 (tampons roulants de streamFibRange, zéro allocation par terme). */
export function writeFibcWords32(
  w: BufferedWriter,
  n: number,
  limbs: Uint32Array,
  len: number,
  knownBitLen?: number,
): void {
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  const actualBitLen = l === 0 ? 0 : (l - 1) * 32 + (32 - Math.clz32(limbs[l - 1]));
  if (knownBitLen !== undefined && knownBitLen !== actualBitLen) {
    throw new Error(`bitLen FIBC incohérent pour n=${n} (fourni=${knownBitLen}, réel=${actualBitLen})`);
  }
  w.writeHeader(n, actualBitLen);
  if (l === 0) return;
  if (IS_LE) {
    w.writeBytes(new Uint8Array(limbs.buffer, limbs.byteOffset, l * 4));
    if ((l & 1) !== 0) w.writeU32LE(0);
    return;
  }
  for (let i = 0; i < l; i++) w.writeU32LE(limbs[i]);
  if ((l & 1) !== 0) w.writeU32LE(0);
}

/** Écrit une trame « FIBC » v1 depuis des limbes base 2^26 (sortie NTT) en streaming bit-à-bit par blocs de 64 Kio. */
export function writeFibcBase26(w: BufferedWriter, n: number, limbs: Uint32Array, len: number): void {
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  const bitLen = l === 0 ? 0 : (l - 1) * 26 + (32 - Math.clz32(limbs[l - 1]));
  w.writeHeader(n, bitLen);
  if (l === 0) return;

  const totalU32 = (Math.floor((bitLen - 1) / 64) + 1) * 2;
  let acc = 0;
  let bits = 0;
  let emitted = 0;

  for (let i = 0; i < l; i++) {
    const v = limbs[i];
    if (bits === 0) {
      acc = v;
      bits = 26;
    } else if (bits <= 6) {
      acc |= v << bits;
      bits += 26;
      if (bits === 32) {
        if (w.pos + 4 > w.buf.length) w.flush();
        w.view.setUint32(w.pos, acc >>> 0, true);
        w.pos += 4;
        emitted++;
        acc = 0;
        bits = 0;
      }
    } else {
      const word = (acc | (v << bits)) >>> 0;
      if (w.pos + 4 > w.buf.length) w.flush();
      w.view.setUint32(w.pos, word, true);
      w.pos += 4;
      emitted++;
      acc = v >>> (32 - bits);
      bits -= 6;
    }
  }
  while (emitted < totalU32) {
    if (w.pos + 4 > w.buf.length) w.flush();
    w.view.setUint32(w.pos, acc >>> 0, true);
    w.pos += 4;
    emitted++;
    acc = 0;
  }
}

/** Écrit une trame « FIBC » v1 depuis un BigInt (extraction binaire directe, zéro base 10). */
export function writeFibcBigInt(w: BufferedWriter, n: number, value: bigint): void {
  if (value < 0n) throw new RangeError('valeur FIBC négative interdite');
  if (value === 0n) {
    w.writeHeader(n, 0);
    return;
  }
  if (value < SMALL_BIGINT_LIMIT) {
    const bitLen = bitLenBigInt(value);
    const limbs64 = Math.floor((bitLen - 1) / 64) + 1;
    w.writeHeader(n, bitLen);
    let v = value;
    for (let i = 0; i < limbs64; i++) {
      w.writeU32LE(Number(v & U32_MASK));
      v >>= 32n;
      w.writeU32LE(Number(v & U32_MASK));
      v >>= 32n;
    }
    return;
  }
  const hex = value.toString(16);
  const bitLen = (hex.length - 1) * 4 + (32 - Math.clz32(hexVal(hex.charCodeAt(0))));
  const payloadBytes = (Math.floor((bitLen - 1) / 64) + 1) * 8;
  w.writeHeader(n, bitLen);
  let written = 0;
  for (let i = hex.length - 1; i >= 0; i -= 2) {
    const lo = hexVal(hex.charCodeAt(i));
    const hi = i > 0 ? hexVal(hex.charCodeAt(i - 1)) : 0;
    if (w.pos >= w.buf.length) w.flush();
    w.buf[w.pos++] = (hi << 4) | lo;
    written++;
  }
  if (written < payloadBytes) w.writeZeros(payloadBytes - written);
}

/** Convertit un entier base 2^26 en chaîne hexadécimale canonique (sans zéro de tête, zéro base 10). */
export function base26ToHex(limbs: Uint32Array, len: number): string {
  let l = len;
  while (l > 0 && limbs[l - 1] === 0) l--;
  if (l === 0) return '0';
  const bitLen = (l - 1) * 26 + (32 - Math.clz32(limbs[l - 1]));
  const totalNibbles = Math.ceil(bitLen / 4);
  const chars = new Array<string>(totalNibbles);
  let outIdx = totalNibbles - 1;
  let acc = 0;
  let bits = 0;
  for (let i = 0; i < l; i++) {
    const v = limbs[i];
    if (bits === 0) {
      acc = v;
      bits = 26;
    } else if (bits <= 6) {
      acc |= v << bits;
      bits += 26;
    } else {
      // Draine d'abord des quartets pour laisser la place à 26 bits dans un uint32.
      while (bits >= 4 && outIdx >= 0) {
        chars[outIdx--] = HEX_CHARS[acc & 0xf];
        acc >>>= 4;
        bits -= 4;
      }
      acc |= v << bits;
      bits += 26;
    }
    while (bits >= 4 && outIdx >= 0) {
      chars[outIdx--] = HEX_CHARS[acc & 0xf];
      acc >>>= 4;
      bits -= 4;
    }
  }
  if (outIdx >= 0) chars[outIdx] = HEX_CHARS[acc & 0xf];
  return chars.join('');
}

/** Convertit des limbes base 2^26 en limbes base 2^32 dans dst et rend le nombre de mots u32 normalisés. */
export function base26ToWords32(src: Uint32Array, srcLen: number, dst: Uint32Array): number {
  let l = srcLen;
  while (l > 0 && src[l - 1] === 0) l--;
  if (l === 0) return 0;
  let acc = 0;
  let bits = 0;
  let out = 0;
  for (let i = 0; i < l; i++) {
    const v = src[i];
    if (bits === 0) {
      acc = v;
      bits = 26;
    } else if (bits <= 6) {
      acc |= v << bits;
      bits += 26;
      if (bits === 32) {
        dst[out++] = acc >>> 0;
        acc = 0;
        bits = 0;
      }
    } else {
      dst[out++] = (acc | (v << bits)) >>> 0;
      acc = v >>> (32 - bits);
      bits -= 6;
    }
  }
  if (bits > 0 && (acc >>> 0) !== 0) {
    dst[out++] = acc >>> 0;
  }
  while (out > 0 && dst[out - 1] === 0) out--;
  return out;
}

/** Convertit un BigInt positif ou nul en limbes base 2^32 dans dst et rend le nombre de mots u32 normalisés. */
export function bigIntToWords32(value: bigint, dst: Uint32Array): number {
  if (value === 0n) return 0;
  if (value < SMALL_BIGINT_LIMIT) {
    let v = value;
    let out = 0;
    while (v > 0n) {
      dst[out++] = Number(v & U32_MASK);
      v >>= 32n;
    }
    return out;
  }
  const hex = value.toString(16);
  let out = 0;
  for (let end = hex.length; end > 0; end -= 8) {
    const start = Math.max(0, end - 8);
    let word = 0;
    for (let j = start; j < end; j++) {
      word = ((word << 4) | hexVal(hex.charCodeAt(j))) >>> 0;
    }
    dst[out++] = word;
  }
  while (out > 0 && dst[out - 1] === 0) out--;
  return out;
}

type ParsedHeader = {
  readonly nBig: bigint;
  readonly bitLenBig: bigint;
  readonly limbs64Big: bigint;
  readonly payloadBytesBig: bigint;
};

function parseFibcHeader(data: Uint8Array, view: DataView, off: number): ParsedHeader {
  if (
    data[off] !== 0x46 ||
    data[off + 1] !== 0x49 ||
    data[off + 2] !== 0x42 ||
    data[off + 3] !== 0x43
  ) {
    throw new Error(`magie FIBC invalide à l'octet ${off}`);
  }
  const version = view.getUint32(off + 4, true);
  if (version !== FIBC_VERSION) {
    throw new Error(`version FIBC non supportée : ${version}`);
  }
  const nBig = view.getBigUint64(off + 8, true);
  const bitLenBig = view.getBigUint64(off + 16, true);
  // Validation stricte en bigint AVANT toute conversion Number (ARC-03).
  if ((bitLenBig === 0n) !== (nBig === 0n)) {
    throw new Error(`invariant bitlen==0 ssi n==0 violé (n=${nBig}, bitLen=${bitLenBig})`);
  }
  if (bitLenBig > FIBC_MAX_BITLEN) {
    throw new RangeError(`bitLen FIBC hors limite (> 2^61) : ${bitLenBig}`);
  }
  if (nBig > MAX_SAFE_BIGINT) {
    throw new RangeError(`indice FIBC hors entier sûr JS : ${nBig}`);
  }
  const limbs64Big = bitLenBig === 0n ? 0n : (bitLenBig - 1n) / 64n + 1n;
  const payloadBytesBig = limbs64Big * 8n;
  return { nBig, bitLenBig, limbs64Big, payloadBytesBig };
}

function decodeFibcPayload(
  data: Uint8Array,
  view: DataView,
  payloadOff: number,
  hdr: ParsedHeader,
): FibcFrame {
  const n = Number(hdr.nBig);
  const bitLen = Number(hdr.bitLenBig);
  const limbs64 = Number(hdr.limbs64Big);
  const payloadBytes = Number(hdr.payloadBytesBig);
  let value = 0n;
  if (limbs64 > 0) {
    // Vérifie la normalisation du limbe haut (exact bitLen, aucun bit excédentaire) et reconstruit la valeur en BigInt.
    const top = view.getBigUint64(payloadOff + (limbs64 - 1) * 8, true);
    const topBits = Number(((hdr.bitLenBig - 1n) % 64n) + 1n);
    const expectedMsb = 1n << BigInt(topBits - 1);
    if (top === 0n || (top & expectedMsb) === 0n || (topBits < 64 && top >> BigInt(topBits) !== 0n)) {
      throw new Error(`limbe haut FIBC non normalisé pour n=${hdr.nBig} (bitLen=${hdr.bitLenBig})`);
    }
    if (limbs64 <= 64) {
      for (let i = limbs64 - 1; i >= 0; i--) {
        value = (value << 64n) | view.getBigUint64(payloadOff + i * 8, true);
      }
    } else {
      // Linéaire O(N) via hexadécimal pour les grandes trames (zéro base 10).
      const chars = new Array<string>(payloadBytes * 2);
      let c = 0;
      for (let i = payloadBytes - 1; i >= 0; i--) {
        const byte = data[payloadOff + i];
        chars[c++] = HEX_CHARS[byte >>> 4];
        chars[c++] = HEX_CHARS[byte & 0xf];
      }
      value = BigInt(`0x${chars.join('')}`);
    }
  }
  return { n, bitLen, value };
}

/** Décode un flux binaire « FIBC » v1 trame par trame en mémoire O(1) par rapport au nombre de trames. */
export function* iterFibcFrames(data: Uint8Array): Generator<FibcFrame> {
  const view = new DataView(data.buffer, data.byteOffset, data.byteLength);
  let off = 0;
  while (off < data.byteLength) {
    if (off + FIBC_HEADER_BYTES > data.byteLength) {
      throw new RangeError(`trame FIBC tronquée à l'octet ${off}`);
    }
    const hdr = parseFibcHeader(data, view, off);
    const payloadOff = off + FIBC_HEADER_BYTES;
    const availBig = BigInt(data.byteLength - payloadOff);
    if (hdr.payloadBytesBig > availBig) {
      throw new RangeError(
        `charge FIBC tronquée pour n=${hdr.nBig} (attendu ${hdr.payloadBytesBig} o, disponible ${availBig} o)`,
      );
    }
    const payloadBytes = Number(hdr.payloadBytesBig);
    yield decodeFibcPayload(data, view, payloadOff, hdr);
    off = payloadOff + payloadBytes;
  }
}

/** Décode un flux binaire « FIBC » v1 découpé en paquets arbitraires en mémoire O(1) par trame,
 * sans pré-allocation sur en-tête non fiable (ARC-03). */
export function* iterFibcChunks(chunks: Iterable<Uint8Array>): Generator<FibcFrame> {
  const hdrBuf = new Uint8Array(FIBC_HEADER_BYTES);
  const hdrView = new DataView(hdrBuf.buffer);
  let hdrLen = 0;
  let currentHdr: ParsedHeader | undefined;
  let payloadParts: Uint8Array[] = [];
  let payloadLen = 0n;

  for (const chunk of chunks) {
    let pos = 0;
    while (pos < chunk.byteLength) {
      if (currentHdr === undefined) {
        const take = Math.min(FIBC_HEADER_BYTES - hdrLen, chunk.byteLength - pos);
        hdrBuf.set(chunk.subarray(pos, pos + take), hdrLen);
        hdrLen += take;
        pos += take;
        if (hdrLen < FIBC_HEADER_BYTES) continue;
        currentHdr = parseFibcHeader(hdrBuf, hdrView, 0);
        hdrLen = 0;
        if (currentHdr.payloadBytesBig === 0n) {
          yield { n: 0, bitLen: 0, value: 0n };
          currentHdr = undefined;
        }
        continue;
      }
      const needBig = currentHdr.payloadBytesBig - payloadLen;
      const avail = chunk.byteLength - pos;
      const take = needBig < BigInt(avail) ? Number(needBig) : avail;
      payloadParts.push(chunk.subarray(pos, pos + take));
      payloadLen += BigInt(take);
      pos += take;
      if (payloadLen === currentHdr.payloadBytesBig) {
        const total = Number(payloadLen);
        let assembled: Uint8Array;
        if (payloadParts.length === 1) {
          assembled = payloadParts[0];
        } else {
          assembled = new Uint8Array(total);
          let dst = 0;
          for (const p of payloadParts) {
            assembled.set(p, dst);
            dst += p.byteLength;
          }
        }
        const pView = new DataView(assembled.buffer, assembled.byteOffset, assembled.byteLength);
        yield decodeFibcPayload(assembled, pView, 0, currentHdr);
        currentHdr = undefined;
        payloadParts = [];
        payloadLen = 0n;
      }
    }
  }

  if (hdrLen > 0) {
    throw new RangeError(`en-tête FIBC tronqué (${hdrLen}/${FIBC_HEADER_BYTES} o)`);
  }
  if (currentHdr !== undefined) {
    throw new RangeError(
      `charge FIBC tronquée pour n=${currentHdr.nBig} (attendu ${currentHdr.payloadBytesBig} o, reçu ${payloadLen} o)`,
    );
  }
}

/** Décode un flux binaire « FIBC » v1 complet (concaténation de trames) et vérifie tous les invariants. */
export function decodeFibcStream(data: Uint8Array): FibcFrame[] {
  return [...iterFibcFrames(data)];
}
