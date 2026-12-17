// Seam 1 : la bibliothèque binaire. Les attendus viennent de l'oracle binaire (contracts/oracle.fibc) ou de faits mathématiques.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { formatExpBase26, formatExpBigInt, formatExpWords32 } from './exp.ts';
import { algos, disposeNttPool, fib, fibList, fibPair, fibPairBinary, MAX_BIGINT_INDEX, NTT_FROM, streamFibRange, type Algo, type BinarySink } from './fib.ts';
import {
  base26ToHex,
  bigIntToWords32,
  bitLenBase26,
  bitLenBigInt,
  bitLenWords32,
  BufferedWriter,
  decodeFibcStream,
  FIBC_HEADER_BYTES,
  FIBC_MAX_BITLEN,
  FIBC_VERSION,
  iterFibcChunks,
  iterFibcFrames,
  writeFibcBase26,
  writeFibcBigInt,
  writeFibcWords32,
} from './fibc.ts';
import {
  _testNttWorkerFailure,
  chooseNttLen,
  computeDoublingBinary,
  computeDoublingPairBinary,
  computeMatrixBinary,
  LIMB_BASE,
  LIMB_BITS,
  LIMB_MASK,
  montMul,
  NTT_PRIMES,
  nttMul,
  nttSqr,
  nttSumSq,
} from './ntt.ts';

const ORACLE_PATH = fileURLToPath(new URL('../../contracts/oracle.fibc', import.meta.url));
const ORACLE_BYTES = new Uint8Array(readFileSync(ORACLE_PATH));
const ORACLE_FRAMES = decodeFibcStream(ORACLE_BYTES);
const oracle = (n: number) => ORACLE_FRAMES[n].value;

function base26ToBigInt(limbs: Uint32Array): bigint {
  if (limbs.length === 0) return 0n;
  return BigInt(`0x${base26ToHex(limbs, limbs.length)}`);
}

function bigIntToBase26(v: bigint): Uint32Array {
  if (v === 0n) return new Uint32Array(0);
  const bl = bitLenBigInt(v);
  const len = Math.ceil(bl / LIMB_BITS);
  const out = new Uint32Array(len);
  const mask = BigInt(LIMB_MASK);
  let cur = v;
  for (let i = 0; i < len; i++) {
    out[i] = Number(cur & mask);
    cur >>= BigInt(LIMB_BITS);
  }
  return out;
}

function words32ToBigInt(limbs: Uint32Array, len: number): bigint {
  let acc = 0n;
  for (let i = len - 1; i >= 0; i--) acc = (acc << 32n) | BigInt(limbs[i]);
  return acc;
}

function collectBytes(fn: (w: BufferedWriter) => void, bufSize?: number): Uint8Array {
  const chunks: Uint8Array[] = [];
  const w = new BufferedWriter(
    {
      write(chunk) {
        chunks.push(typeof chunk === 'string' ? Buffer.from(chunk, 'latin1') : chunk);
      },
    },
    bufSize,
  );
  fn(w);
  w.flush();
  return new Uint8Array(Buffer.concat(chunks));
}

test('BIB-00 : oracle.fibc contient F(0)..F(2000) valides et F(2000) compte 1 388 bits', () => {
  assert.equal(ORACLE_FRAMES.length, 2001);
  assert.equal(ORACLE_FRAMES[0].n, 0);
  assert.equal(ORACLE_FRAMES[0].value, 0n);
  assert.equal(ORACLE_FRAMES[1].value, 1n);
  for (let i = 2; i <= 2000; i++) {
    assert.equal(ORACLE_FRAMES[i].n, i);
    assert.equal(ORACLE_FRAMES[i].value, ORACLE_FRAMES[i - 1].value + ORACLE_FRAMES[i - 2].value, `n = ${i}`);
  }
  assert.equal(ORACLE_FRAMES[2000].bitLen, 1388);
});

test('BIB-01 : fib(0, iterative) vaut 0', () => {
  assert.equal(fib(0, 'iterative'), oracle(0));
});

test('BIB-02 : fib(1, iterative) vaut 1', () => {
  assert.equal(fib(1, 'iterative'), oracle(1));
});

test('BIB-03 : fib(2, iterative) vaut 1', () => {
  assert.equal(fib(2, 'iterative'), oracle(2));
});

test('BIB-04 : fib(10, iterative) vaut 55', () => {
  assert.equal(fib(10, 'iterative'), oracle(10));
});

test('BIB-05 : fib(n, iterative) égale l’oracle pour n = 0..2000, au-delà d’int64 et d’uint64', async (t) => {
  for (let n = 0; n <= 2000; n++) await t.test(`n = ${n}`, () => assert.equal(fib(n, 'iterative'), oracle(n)));
});

test('BIB-06 : fib(n, fast) égale l’oracle pour n = 0..2000', async (t) => {
  for (let n = 0; n <= 2000; n++) await t.test(`n = ${n}`, () => assert.equal(fib(n, 'fast'), oracle(n)));
});

test('BIB-07 : fib(n, matrix) égale l’oracle pour n = 0..2000', async (t) => {
  for (let n = 0; n <= 2000; n++) await t.test(`n = ${n}`, () => assert.equal(fib(n, 'matrix'), oracle(n)));
});

const ALGOS: Algo[] = ['iterative', 'matrix', 'fast'];

test('BIB-08 : fib(100000, A) rend le même terme de 69 424 bits pour les trois algorithmes', () => {
  const [first, ...others] = ALGOS.map((a) => fib(100000, a));
  for (const t of others) assert.equal(t, first);
  assert.equal(bitLenBigInt(first), 69424);
});

for (const algo of ALGOS) {
  test(`BIB-09 : ${algo} respecte l’identité de Cassini à n = 100 000`, () => {
    const [before, at, after] = [99999, 100000, 100001].map((n) => fib(n, algo));
    assert.equal(before * after - at * at, 1n);
  });
}

test('BIB-10 : fibList(0) vaut [0n]', () => {
  assert.deepEqual(fibList(0), [0n]);
});

test('BIB-11 : fibList(1) vaut [0n, 1n]', () => {
  assert.deepEqual(fibList(1), [0n, 1n]);
});

test('BIB-12 : fibList(2000) rend les 2 001 termes de l’oracle, dans l’ordre', () => {
  assert.deepEqual(
    fibList(2000),
    ORACLE_FRAMES.map((f) => f.value),
  );
});

// PERF-TS-1 : streamFibRange(0, 10000) émet 10 001 termes consécutifs en indices exacts.
test('PERF-TS-1 : streamFibRange(0, 10000) émet 10 001 termes', () => {
  let count = 0;
  streamFibRange(0, 10000, (n) => {
    assert.equal(n, count);
    count++;
  });
  assert.equal(count, 10001);
});

// PERF-TS-2 : le dernier terme de streamFibRange(0, 10000) compte 6 942 bits et son limbe haut est normalisé.
test('PERF-TS-2 : le dernier terme de streamFibRange(0, 10000) compte 6 942 bits et égale fib(10000, fast)', () => {
  let lastVal = 0n;
  let lastBits = 0;
  let lastTop = 0;
  streamFibRange(0, 10000, (n, limbs, len, bitLen) => {
    if (n === 10000) {
      lastBits = bitLen;
      lastTop = limbs[len - 1];
      lastVal = words32ToBigInt(limbs, len);
    }
  });
  const expected = fib(10000, 'fast');
  assert.equal(lastBits, 6942);
  assert.equal(bitLenBigInt(expected), 6942);
  assert.notEqual(lastTop, 0);
  assert.equal(lastVal, expected);
});

// PERF-TS-3 : streamFibRange réutilise les 2 mêmes tampons Uint32Array (O(N) RAM, zéro allocation par terme).
test('PERF-TS-3 : streamFibRange(0, 10000) réutilise uniquement deux tampons Uint32Array (zéro allocation par terme)', () => {
  const buffers = new Set<ArrayBufferLike>();
  streamFibRange(0, 10000, (n, limbs, len, bitLen) => {
    buffers.add(limbs.buffer);
    assert.equal(bitLen, bitLenWords32(limbs, len), `bitLen n=${n}`);
    if (n === 0) assert.equal(len, 0);
    else assert.notEqual(limbs[len - 1], 0, `limbe haut nul n=${n}`);
  });
  assert.equal(buffers.size, 2);
});

// PERF-TS-4 : récurrence binaire sur 0..10000, plages A..B (start > 0) et fibPair.
test('PERF-TS-4 : streamFibRange vérifie la récurrence jusqu’à 10 000 et amorce exactement toute plage A..B', () => {
  let prev2 = 0n;
  let prev1 = 1n;
  streamFibRange(0, 10000, (n, limbs, len) => {
    const val = words32ToBigInt(limbs, len);
    if (n === 0) assert.equal(val, 0n);
    else if (n === 1) assert.equal(val, 1n);
    else {
      assert.equal(val, prev1 + prev2, `n = ${n}`);
      prev2 = prev1;
      prev1 = val;
    }
  });

  // Vérifie fibPair sur 0..100 et 10 000.
  for (let n = 0; n <= 100; n++) {
    assert.deepEqual(fibPair(n), [oracle(n), oracle(n + 1)], `fibPair(${n})`);
  }
  assert.deepEqual(fibPair(10_000), [fib(10_000, 'fast'), fib(10_001, 'fast')]);

  // Vérifie streamFibRange(A, B) pour plages paires, impaires, singleton et au-delà de 64 bits.
  for (const [start, end] of [
    [0, 0],
    [1, 1],
    [1, 4],
    [5, 5],
    [5, 6],
    [5, 25],
    [90, 120],
    [1990, 2000],
  ] as const) {
    const got: [number, bigint][] = [];
    streamFibRange(start, end, (n, limbs, len) => got.push([n, words32ToBigInt(limbs, len)]));
    assert.equal(got.length, end - start + 1);
    for (let i = 0; i < got.length; i++) {
      assert.equal(got[i][0], start + i);
      assert.equal(got[i][1], oracle(start + i), `range ${start}..${end} at ${start + i}`);
    }
  }
});

// PERF-TS-5 : garde de la taille du tampon aux petits n et de la fin impaire de la boucle.
test('PERF-TS-5 : streamFibRange(0, n) égale l’oracle pour chaque n de 0 à 300', () => {
  for (let n = 0; n <= 300; n++) {
    let count = 0;
    streamFibRange(0, n, (k, limbs, len, bitLen) => {
      assert.equal(k, count);
      assert.equal(bitLen, ORACLE_FRAMES[k].bitLen);
      assert.equal(words32ToBigInt(limbs, len), oracle(k));
      count++;
    });
    assert.equal(count, n + 1);
  }
});

for (const bogus of ['all', 'bogus', '', 'FAST', 'toString']) {
  test(`BIB-13 : fib(5, ${JSON.stringify(bogus)}) est refusé`, () => {
    assert.throws(() => fib(5, bogus as Algo), { name: 'TypeError', message: /algorithme inconnu/ });
  });
}

const BAD_INDEXES = [-1, 1.5, NaN, Infinity, -Infinity, Number.MAX_SAFE_INTEGER + 1];

for (const algo of ALGOS) {
  for (const n of BAD_INDEXES) {
    test(`BIB-14 : fib refuse ${n} pour ${algo}`, () => {
      assert.throws(() => fib(n, algo), { name: 'RangeError', message: /indice invalide/ });
    });
  }
}

for (const n of BAD_INDEXES) {
  test(`BIB-14 : fibList, fibPair et streamFibRange refusent ${n}`, () => {
    assert.throws(() => fibList(n), { name: 'RangeError', message: /indice invalide/ });
    assert.throws(() => fibPair(n), { name: 'RangeError', message: /indice invalide/ });
    assert.throws(() => streamFibRange(0, n, () => {}), { name: 'RangeError', message: /indice invalide/ });
    assert.throws(() => streamFibRange(n, 5, () => {}), { name: 'RangeError', message: /indice invalide/ });
  });
}

test('BIB-14 : streamFibRange refuse une plage inversée', () => {
  assert.throws(() => streamFibRange(10, 5, () => {}), { name: 'RangeError', message: /plage invalide/ });
});

// PERF-TS-10 : garde d'identité de la table `algos` (F2, F6).
for (const algo of ALGOS) {
  test(`PERF-TS-10 : la table algos range la fonction ${algo} sous le nom ${algo}`, () => {
    assert.equal(algos[algo].name, algo);
    assert.ok(algos[algo].toString().startsWith(`function ${algo}(`));
  });
}

const SPIED_INDEXES = [3, 1_000_000, 10_000_000_000];

for (const n of SPIED_INDEXES) {
  for (const algo of ALGOS) {
    test(`PERF-TS-10 : fib(${n}, ${algo}) appelle l’entrée ${algo} de la table, et elle seule`, () => {
      const table = algos as Record<Algo, (n: number) => bigint>;
      const original = { ...table };
      const called: Algo[] = [];
      try {
        for (const name of ALGOS) {
          table[name] = () => {
            called.push(name);
            return 0n;
          };
        }
        fib(n, algo);
      } finally {
        Object.assign(table, original);
      }
      assert.deepEqual(called, [algo]);
    });
  }
}

const FORBIDDEN = [...ALGOS, 'fib', 'fibList', 'algos', 'this'];

for (const algo of ALGOS) {
  test(`PERF-TS-10 : le corps de ${algo} ne nomme ni un autre algorithme, ni fib, ni fibList, ni algos, ni this`, () => {
    const source = algos[algo].toString();
    const named = FORBIDDEN.filter((name) => name !== algo && new RegExp(`\\b${name}\\b`, 'u').test(source));
    assert.deepEqual(named, [], source);
  });
}

// PERF-TS-13 : parité octet-à-octet des 3 encodeurs FIBC v1 (Words32, BigInt, Base26) avec contracts/oracle.fibc.
test('PERF-TS-13 : les encodeurs FIBC v1 (Words32, BigInt, Base26) reproduisent contracts/oracle.fibc à l’octet près', () => {
  const fromWords32 = collectBytes((w) => {
    streamFibRange(0, 2000, (n, limbs, len, bitLen) => writeFibcWords32(w, n, limbs, len, bitLen));
  });
  assert.deepEqual(fromWords32, ORACLE_BYTES, 'writeFibcWords32 diverge de oracle.fibc');

  const fromBigInt = collectBytes((w) => {
    for (let n = 0; n <= 2000; n++) writeFibcBigInt(w, n, oracle(n));
  });
  assert.deepEqual(fromBigInt, ORACLE_BYTES, 'writeFibcBigInt diverge de oracle.fibc');

  const fromBase26 = collectBytes((w) => {
    for (let n = 0; n <= 2000; n++) {
      const limbs = bigIntToBase26(oracle(n));
      writeFibcBase26(w, n, limbs, limbs.length);
    }
  });
  assert.deepEqual(fromBase26, ORACLE_BYTES, 'writeFibcBase26 diverge de oracle.fibc');

  // Test du bit-packer base 2^26 sur des frontières exactes de 26/32/64 bits (bitLen = 1, 26, 27, 32, 33, 52, 64, 65, 128, 129, 256).
  for (const bits of [1, 25, 26, 27, 31, 32, 33, 51, 52, 53, 63, 64, 65, 127, 128, 129, 256, 513]) {
    const val = (1n << BigInt(bits - 1)) | ((1n << BigInt(bits - 1)) - 1n);
    const b26 = bigIntToBase26(val);
    const enc26 = collectBytes((w) => writeFibcBase26(w, bits, b26, b26.length), 64);
    const encBig = collectBytes((w) => writeFibcBigInt(w, bits, val), 64);
    assert.deepEqual(enc26, encBig, `parité FIBC base26 vs BigInt à bitLen=${bits}`);
    const decoded = decodeFibcStream(enc26);
    assert.equal(decoded.length, 1);
    assert.equal(decoded[0].bitLen, bits);
    assert.equal(decoded[0].value, val);
  }
});

// PERF-TS-14 : constantes NTT Montgomery 32 bits, primalité, racines primitives, marge CRT base 2^26 à 10B et chooseNttLen.
test('PERF-TS-14 : les trois premiers NTT, leurs constantes Montgomery, la base 2^26 et chooseNttLen sont exacts', () => {
  assert.equal(LIMB_BITS, 26);
  assert.equal(LIMB_BASE, 1 << 26);
  assert.equal(LIMB_MASK, 0x3ffffff);

  const modPowBig = (a: bigint, e: bigint, m: bigint): bigint => {
    let r = 1n;
    let b = a % m;
    let ee = e;
    while (ee > 0n) {
      if ((ee & 1n) !== 0n) r = (r * b) % m;
      b = (b * b) % m;
      ee >>= 1n;
    }
    return r;
  };
  const maxN = 9n * (1n << 25n);
  let prod = 1n;
  for (const { p, g, ninv, r2 } of NTT_PRIMES) {
    const P = BigInt(p);
    prod *= P;
    assert.equal((P - 1n) % maxN, 0n, `${p} - 1 non divisible par 9*2^25`);
    for (let d = 2; d * d <= p; d++) assert.notEqual(p % d, 0, `${p} n'est pas premier`);
    let tmp = P - 1n;
    const factors: bigint[] = [];
    for (let d = 2n; d * d <= tmp; d++) {
      if (tmp % d === 0n) {
        factors.push(d);
        while (tmp % d === 0n) tmp /= d;
      }
    }
    if (tmp > 1n) factors.push(tmp);
    for (const f of factors) assert.notEqual(modPowBig(BigInt(g), (P - 1n) / f, P), 1n, `${g} non primitif mod ${p}`);
    assert.equal((BigInt(ninv) * P) % (1n << 32n), (1n << 32n) - 1n, `ninv faux pour ${p}`);
    assert.equal((1n << 64n) % P, BigInt(r2), `r2 faux pour ${p}`);
    const rinv = modPowBig(1n << 32n, P - 2n, P);
    const edges = [0, 1, 2, p - 2, p - 1, p >>> 1, 0x7fffffff % p, 0x80000000 % p];
    for (const a of edges) {
      for (const b of edges) {
        assert.equal(montMul(a, b, p, ninv), Number((BigInt(a) * BigInt(b) * rinv) % P));
      }
    }
    let s = 42;
    for (let i = 0; i < 2_000; i++) {
      s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
      const a = s % p;
      s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
      const b = s % p;
      assert.equal(montMul(a, b, p, ninv), Number((BigInt(a) * BigInt(b) * rinv) % P));
    }
  }
  // Marge dynamique CRT base 2^26 à F(10^10) (6 942 419 136 bits -> 267 016 121 limbes < 9*2^25 = 301 989 888) : > 8 650x.
  const limbs10B = Math.ceil(6_942_419_136 / LIMB_BITS);
  assert.ok(limbs10B < Number(maxN), 'F(10^10) doit tenir dans 9*2^25 limbes base 2^26');
  const maxSumSq = 2n * BigInt(Math.ceil(limbs10B / 2)) * BigInt(LIMB_BASE - 1) ** 2n;
  assert.ok(prod > maxSumSq * 8_650n, 'marge dynamique CRT base 2^26 insuffisante à 10B');

  assert.deepEqual(chooseNttLen(1), { n: 2, r: 1, m: 2 });
  assert.deepEqual(chooseNttLen(3), { n: 3, r: 3, m: 1 });
  assert.deepEqual(chooseNttLen(5), { n: 6, r: 3, m: 2 });
  assert.deepEqual(chooseNttLen(9), { n: 9, r: 9, m: 1 });
  assert.deepEqual(chooseNttLen(limbs10B), { n: 301_989_888, r: 9, m: 33_554_432 });
  assert.throws(() => chooseNttLen(301_989_889), RangeError);
});

// PERF-TS-15 : exactitude de nttSqr, nttMul et nttSumSq en base 2^26 (scolaire, mono-thread mixte et multi-thread SAB).
test('PERF-TS-15 : nttSqr, nttMul et nttSumSq base 2^26 égalent BigInt sur tous les radices (mono et multi-thread)', () => {
  const makeLimbs = (len: number, seed: number): Uint32Array => {
    const arr = new Uint32Array(len);
    let s = seed >>> 0;
    for (let i = 0; i < len; i++) {
      s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
      arr[i] = s & LIMB_MASK;
    }
    if (arr[len - 1] === 0) arr[len - 1] = 1;
    return arr;
  };
  for (const len of [1, 64, 65, 90, 120, 200, 1_500]) {
    const a = makeLimbs(len, 100 + len);
    const b = makeLimbs(len, 500 + len);
    const A = base26ToBigInt(a);
    const B = base26ToBigInt(b);
    assert.equal(base26ToBigInt(nttSqr(a)), A * A, `nttSqr len=${len}`);
    assert.equal(base26ToBigInt(nttMul(a, b)), A * B, `nttMul len=${len}`);
    assert.equal(base26ToBigInt(nttSumSq(a, b)), A * A + B * B, `nttSumSq len=${len}`);
  }
  // Saturation CRT multi-thread et propagation inter-tranches : (B^L - 1)^2 = (B^L - 2)*B^L + 1.
  for (const L of [70_000, 100_000]) {
    const allMax = new Uint32Array(L).fill(LIMB_MASK);
    const sq = nttSqr(allMax);
    assert.equal(sq.length, 2 * L);
    assert.equal(sq[0], 1);
    for (let i = 1; i < L; i++) assert.equal(sq[i], 0, `sq[${i}] L=${L}`);
    assert.equal(sq[L], LIMB_MASK - 1);
    for (let i = L + 1; i < 2 * L; i++) assert.equal(sq[i], LIMB_MASK, `sq[${i}] L=${L}`);
    if (L === 70_000) {
      assert.deepEqual(nttMul(allMax, allMax), sq);
      const sumSq = nttSumSq(allMax, new Uint32Array([1]));
      assert.equal(sumSq.length, 2 * L);
      assert.equal(sumSq[0], 2);
      for (let i = 1; i < L; i++) assert.equal(sumSq[i], 0, `sumSq[${i}]`);
      assert.equal(sumSq[L], LIMB_MASK - 1);
      for (let i = L + 1; i < 2 * L; i++) assert.equal(sumSq[i], LIMB_MASK, `sumSq[${i}]`);
    }
  }
});

// PERF-TS-16 : exactitude de computeDoublingBinary, computeDoublingPairBinary, computeMatrixBinary et frontière NTT_FROM.
test('PERF-TS-16 : moteurs binaires fast/matrix concordent avec l’oracle, Cassini, non-aliasing et le seuil NTT_FROM', () => {
  for (const n of [0, 1, 2, 3, 4, 5, 7, 8, 9, 10, 15, 16, 31, 32, 92, 93, 94, 500, 1000, 1999, 2000]) {
    const sFast: BinarySink = {};
    const sMat: BinarySink = {};
    computeDoublingBinary(n, sFast);
    computeMatrixBinary(n, sMat);
    assert.equal(sFast.limbBits, LIMB_BITS);
    assert.equal(sMat.limbBits, LIMB_BITS);
    assert.equal(base26ToBigInt(sFast.limbs!), oracle(n), `doubling n=${n}`);
    assert.equal(base26ToBigInt(sMat.limbs!), oracle(n), `matrix n=${n}`);
    if (n < 2000) {
      const [p0, p1] = computeDoublingPairBinary(n);
      assert.equal(base26ToBigInt(p0), oracle(n), `pair[0] n=${n}`);
      assert.equal(base26ToBigInt(p1), oracle(n + 1), `pair[1] n=${n}`);
    }
  }

  const s99: BinarySink = {};
  const s100: BinarySink = {};
  const s101: BinarySink = {};
  computeDoublingBinary(99_999, s99);
  computeMatrixBinary(100_000, s100);
  computeDoublingBinary(100_001, s101);
  assert.notStrictEqual(s99.limbs!.buffer, s100.limbs!.buffer);
  assert.notStrictEqual(s100.limbs!.buffer, s101.limbs!.buffer);
  const f99 = base26ToBigInt(s99.limbs!);
  const f100 = base26ToBigInt(s100.limbs!);
  const f101 = base26ToBigInt(s101.limbs!);
  assert.equal(f99, fib(99_999, 'fast'));
  assert.equal(f100, fib(100_000, 'matrix'));
  assert.equal(f101, fib(100_001, 'fast'));
  assert.equal(f99 * f101 - f100 * f100, 1n, 'Cassini en NTT base 2^26');
  assert.deepEqual(s100.limbs, bigIntToBase26(f100));

  // Frontière exacte NTT_FROM : NTT_FROM - 1 -> BigInt, NTT_FROM -> BinarySink base 2^26 identique pour fast et matrix.
  assert.equal(NTT_FROM, 8_000_000);
  const bigBelow2 = fib(NTT_FROM - 2, 'fast');
  const expectedLowLimb = Number((fib(NTT_FROM - 1, 'fast') + bigBelow2) & BigInt(LIMB_MASK));
  const atLimbs: Uint32Array[] = [];
  for (const algo of ['fast', 'matrix'] as const) {
    const sBelow: BinarySink = {};
    const bigBelow = fib(NTT_FROM - 1, algo, sBelow);
    assert.equal(sBelow.limbs, undefined, `${algo} à NTT_FROM - 1 ne doit pas passer par le NTT`);
    assert.ok(bigBelow > 0n);
    const sAt: BinarySink = {};
    const retAt = fib(NTT_FROM, algo, sAt);
    assert.equal(retAt, 0n);
    assert.equal(sAt.limbBits, LIMB_BITS);
    assert.ok(sAt.limbs !== undefined && (sAt.len ?? 0) > 200_000, `${algo} à NTT_FROM doit remplir BinarySink`);
    assert.equal(sAt.limbs[0], expectedLowLimb, `${algo} à NTT_FROM : limbe bas 26 bits exact`);
    assert.equal(bitLenBase26(sAt.limbs, sAt.len!), 5_553_935);
    atLimbs.push(sAt.limbs);
  }
  assert.deepEqual(atLimbs[0], atLimbs[1], 'fast et matrix doivent produire exactement les mêmes limbes base 2^26 à NTT_FROM');

  // Plage streamFibRange démarrant à NTT_FROM (amorce par computeDoublingPairBinary + additions base 2^32).
  const rangeBits: [number, number][] = [];
  streamFibRange(NTT_FROM, NTT_FROM + 2, (k, limbs, len, bitLen) => {
    assert.equal(bitLen, bitLenWords32(limbs, len));
    rangeBits.push([k, limbs[0] & LIMB_MASK]);
  });
  assert.equal(rangeBits.length, 3);
  assert.equal(rangeBits[0][0], NTT_FROM);
  assert.equal(rangeBits[0][1], expectedLowLimb);
  assert.equal(rangeBits[2][1], (rangeBits[0][1] + rangeBits[1][1]) & LIMB_MASK);
});

// PERF-TS-20 : format exponentiel O(1) — exactitude, arrondi half-to-even, reports, parité BigInt/Words32/Base26.
test('PERF-TS-20 : formatExp* respecte le contrat (0, P=1..34, half-to-even, reports, parité des 3 représentations)', () => {
  // Cas de base et arrondis half-to-even <= 128 bits.
  assert.equal(formatExpBigInt(0n), '0');
  assert.equal(formatExpBigInt(0n, 1), '0');
  assert.equal(formatExpBigInt(0n, 34), '0');
  assert.equal(formatExpBigInt(1n), '1.000000e+00');
  assert.equal(formatExpBigInt(1n, 1), '1e+00');
  assert.equal(formatExpBigInt(55n), '5.500000e+01');
  assert.equal(formatExpBigInt(55n, 1), '6e+01'); // 5.5 -> tie to even (6)
  assert.equal(formatExpBigInt(25n, 1), '2e+01'); // 2.5 -> tie to even (2)
  assert.equal(formatExpBigInt(35n, 1), '4e+01'); // 3.5 -> tie to even (4)
  assert.equal(formatExpBigInt(45n, 1), '4e+01'); // 4.5 -> tie to even (4)
  assert.equal(formatExpBigInt(95n, 1), '1e+02'); // report 9.5 -> 10 -> 1e+02
  assert.equal(formatExpBigInt(995n, 2), '1.0e+03'); // report 9.95 -> 1.0e+03
  assert.equal(formatExpBigInt(99_999_995n, 7), '1.000000e+08'); // report 9.9999995 -> 1.000000e+08
  assert.equal(formatExpBigInt(99_999_994n, 7), '9.999999e+07');

  // Cas synthétiques > 128 bits : puissances exactes de 10, demi-entiers exacts (half-to-even) et reports 9.999...
  const ten45 = 10n ** 45n;
  const ten50 = 10n ** 50n;
  const ten200 = 10n ** 200n;
  const scratchSynth = new Uint32Array(128);
  const synthCases: [bigint, number, string][] = [
    [ten50, 7, '1.000000e+50'],
    [ten50 - 1n, 7, '1.000000e+50'],
    [ten50 + 1n, 7, '1.000000e+50'],
    [ten50 - 1n, 34, '1.000000000000000000000000000000000e+50'],
    [12_345_675n * ten45, 7, '1.234568e+52'],
    [12_345_665n * ten45, 7, '1.234566e+52'],
    [12_345_665n * ten45 + 1n, 7, '1.234567e+52'],
    [99_999_995n * ten45, 7, '1.000000e+53'],
    [ten200, 1, '1e+200'],
    [ten200 - 1n, 1, '1e+200'],
  ];
  for (const [val, p, exp] of synthCases) {
    assert.equal(formatExpBigInt(val, p), exp);
    const l32 = bigIntToWords32(val, scratchSynth);
    assert.equal(formatExpWords32(scratchSynth, l32, p), exp);
    const b26 = bigIntToBase26(val);
    assert.equal(formatExpBase26(b26, b26.length, p), exp);
  }

  // Précisions invalides rejetées.
  for (const bad of [0, 35, -1, 1.5, NaN]) {
    assert.throws(() => formatExpBigInt(10n, bad), RangeError);
    assert.throws(() => formatExpWords32(new Uint32Array([10]), 1, bad), RangeError);
    assert.throws(() => formatExpBase26(new Uint32Array([10]), 1, bad), RangeError);
  }

  // Parité exacte des 3 représentations (BigInt, Words32, Base26) sur oracle + F(100 000) pour P = 1, 7, 17, 25, 34.
  const samples = [0, 1, 2, 10, 92, 93, 94, 185, 186, 187, 500, 1000, 2000];
  const scratch32 = new Uint32Array(2500);
  for (const n of samples) {
    const val = oracle(n);
    const len32 = bigIntToWords32(val, scratch32);
    const b26 = bigIntToBase26(val);
    for (const p of [1, 7, 17, 25, 34]) {
      const sBig = formatExpBigInt(val, p);
      const s32 = formatExpWords32(scratch32, len32, p);
      const s26 = formatExpBase26(b26, b26.length, p);
      assert.equal(s32, sBig, `Words32 vs BigInt n=${n} P=${p}`);
      assert.equal(s26, sBig, `Base26 vs BigInt n=${n} P=${p}`);
    }
  }
  // Valeurs connues de référence pour F(1000), F(2000), F(10000) et F(100000).
  assert.equal(formatExpBigInt(oracle(1000), 7), '4.346656e+208');
  assert.equal(formatExpBigInt(oracle(2000), 7), '4.224696e+417');
  assert.equal(formatExpBigInt(fib(10_000, 'fast'), 7), '3.364476e+2089');
  const f100k = fib(100_000, 'fast');
  const len32 = bigIntToWords32(f100k, scratch32);
  const sink100k: BinarySink = {};
  computeDoublingBinary(100_000, sink100k);
  for (const p of [1, 7, 17, 34]) {
    const sBig = formatExpBigInt(f100k, p);
    assert.equal(formatExpWords32(scratch32, len32, p), sBig);
    assert.equal(formatExpBase26(sink100k.limbs!, sink100k.len!, p), sBig);
  }
  assert.equal(formatExpBigInt(f100k, 7), '2.597407e+20898');
});

// PERF-TS-21 (AUDIT-FIBPOLY-001 / 003) : validation stricte FIBC v1 (bitlen <= 2^61 en bigint, bijection n==0 <=> bitlen==0,
// normalisation du limbe haut) et décodeurs streaming O(1) iterFibcFrames / iterFibcChunks sans pré-allocation sur en-tête non fiable.
test('PERF-TS-21 : FIBC v1 rejette bitlen > 2^61, bijection invalide, normalisation et décode en streaming O(1)', () => {
  const makeHdr = (n: bigint, bitLen: bigint, ver = FIBC_VERSION, magic = 'FIBC'): Uint8Array => {
    const buf = new Uint8Array(FIBC_HEADER_BYTES);
    for (let i = 0; i < 4; i++) buf[i] = magic.charCodeAt(i);
    const v = new DataView(buf.buffer);
    v.setUint32(4, ver, true);
    v.setBigUint64(8, n, true);
    v.setBigUint64(16, bitLen, true);
    return buf;
  };
  const concat = (...parts: Uint8Array[]): Uint8Array => new Uint8Array(Buffer.concat(parts));
  const u64 = (x: bigint): Uint8Array => {
    const b = new Uint8Array(8);
    new DataView(b.buffer).setBigUint64(0, x, true);
    return b;
  };

  // Rejets décodeurs (decodeFibcStream, iterFibcFrames et iterFibcChunks).
  const badFrames: [string, Uint8Array, RegExp][] = [
    ['en-tête tronqué', makeHdr(0n, 0n).subarray(0, 12), /tronqu/],
    ['magic invalide', makeHdr(0n, 0n, FIBC_VERSION, 'NOPE'), /magie FIBC invalide/],
    ['version invalide', makeHdr(0n, 0n, 2), /version FIBC/],
    ['n != 0 avec bitlen == 0', makeHdr(5n, 0n), /bitlen==0 ssi n==0/],
    ['n == 0 avec bitlen != 0', concat(makeHdr(0n, 1n), u64(1n)), /bitlen==0 ssi n==0/],
    ['bitlen = 2^61 + 1', makeHdr(1n, FIBC_MAX_BITLEN + 1n), /hors limite/],
    ['bitlen = 2^61 tronqué (taille exacte en bigint)', makeHdr(1n, FIBC_MAX_BITLEN), /attendu 288230376151711744 o/],
    ['bitlen = 2^64 - 1', makeHdr(1n, (1n << 64n) - 1n), /hors limite/],
    ['limbe de tête nul', concat(makeHdr(10n, 65n), u64(55n), u64(0n)), /non normalis/],
    ['bits excédentaires au-dessus de bitlen', concat(makeHdr(10n, 5n), u64(55n)), /non normalis/],
    ['bitlen surestimé', concat(makeHdr(10n, 64n), u64(55n)), /non normalis/],
  ];
  for (const [label, raw, pattern] of badFrames) {
    assert.throws(() => decodeFibcStream(raw), pattern, `decodeFibcStream(${label})`);
    assert.throws(() => [...iterFibcFrames(raw)], pattern, `iterFibcFrames(${label})`);
    assert.throws(() => [...iterFibcChunks([raw.subarray(0, 7), raw.subarray(7)])], pattern, `iterFibcChunks(${label})`);
  }

  // Rejets encodeurs (bijection n==0 <=> bitlen==0, valeur négative).
  assert.throws(() => collectBytes((w) => writeFibcBigInt(w, 5, 0n)), /bitlen==0 ssi n==0/);
  assert.throws(() => collectBytes((w) => writeFibcBigInt(w, 0, 1n)), /bitlen==0 ssi n==0/);
  assert.throws(() => collectBytes((w) => writeFibcBigInt(w, 1, -1n)), /négative/);
  assert.throws(() => collectBytes((w) => writeFibcWords32(w, 5, new Uint32Array(0), 0)), /bitlen==0 ssi n==0/);
  assert.throws(() => collectBytes((w) => writeFibcBase26(w, 5, new Uint32Array(0), 0)), /bitlen==0 ssi n==0/);

  // Streaming O(1) multi-trames sur oracle.fibc découpé en paquets irréguliers.
  const chunks: Uint8Array[] = [];
  for (let off = 0, step = 1; off < ORACLE_BYTES.byteLength; ) {
    const take = Math.min(step, ORACLE_BYTES.byteLength - off);
    chunks.push(ORACLE_BYTES.subarray(off, off + take));
    off += take;
    step = ((step * 7) % 131) + 1;
  }
  let count = 0;
  for (const fr of iterFibcChunks(chunks)) {
    assert.equal(fr.n, count);
    assert.equal(fr.bitLen, ORACLE_FRAMES[count].bitLen);
    assert.equal(fr.value, ORACLE_FRAMES[count].value);
    count++;
  }
  assert.equal(count, 2001);
});

// PERF-TS-22 (AUDIT-FIBPOLY-005 / 014) : résilience du pool worker_threads NTT (exception, watchdog timeout,
// disposeNttPool, récupération) et fibPair / fibPairBinary autour de NTT_FROM et MAX_BIGINT_INDEX.
test('PERF-TS-22 : pool NTT résiste aux pannes workers (sans interblocage), disposeNttPool nettoie, et fibPairBinary couvre >= NTT_FROM', () => {
  // 1) fibPairBinary et fibPair aux petits indices, à NTT_FROM et au-delà de MAX_BIGINT_INDEX.
  for (const n of [0, 1, 2, 10, 93, 1999]) {
    const [b0, b1] = fibPairBinary(n);
    assert.equal(base26ToBigInt(b0), oracle(n), `fibPairBinary(${n})[0]`);
    assert.equal(base26ToBigInt(b1), oracle(n + 1), `fibPairBinary(${n})[1]`);
  }
  assert.throws(() => fibPairBinary(-1), RangeError);
  assert.throws(() => fibPair(MAX_BIGINT_INDEX + 1), RangeError);
  assert.throws(() => fibPair(2_000_000_000), RangeError);

  const [pAt0, pAt1] = fibPair(NTT_FROM);
  const [bAt0, bAt1] = fibPairBinary(NTT_FROM);
  assert.equal(pAt0, base26ToBigInt(bAt0));
  assert.equal(pAt1, base26ToBigInt(bAt1));

  // 2) Exception dans un worker NTT -> diagnostic exact transmis via SAB, pool détruit, récupération saine.
  assert.throws(() => _testNttWorkerFailure('exception', 5_000), /operation NTT inconnue/);
  const probe = new Uint32Array(70_000).fill(LIMB_MASK);
  const sqAfterErr = nttSqr(probe);
  assert.equal(sqAfterErr.length, 140_000);
  assert.equal(sqAfterErr[0], 1);
  assert.equal(sqAfterErr[70_000], LIMB_MASK - 1);

  // 3) Blocage silencieux d'un worker -> sortie rapide par watchdog (sans deadlock), pool détruit, récupération saine.
  const t0 = Date.now();
  assert.throws(() => _testNttWorkerFailure('timeout', 120), /délai d'attente dépassé/);
  assert.ok(Date.now() - t0 < 5_000, 'le watchdog devait interrompre rapidement sans interblocage');
  const sqAfterTimeout = nttSqr(probe);
  assert.equal(sqAfterTimeout[0], 1);
  assert.equal(sqAfterTimeout[70_000], LIMB_MASK - 1);

  // 4) Libération explicite du pool et réutilisation transparente.
  disposeNttPool();
  disposeNttPool(); // idempotent
  const sqAfterDispose = nttSqr(new Uint32Array([123, 456]));
  assert.equal(base26ToBigInt(sqAfterDispose), ((456n << 26n) | 123n) ** 2n);
  disposeNttPool();
});
