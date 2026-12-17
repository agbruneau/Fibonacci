// Certification à l'échelle (ADR-0005 / ADR-0006) : valide les implémentations jusqu'à F(10 000 000 000) en mémoire constante O(1),
// sur le flux binaire canonique « FIBC » v1 (launchStream) et parité SHA-256 bit-à-bit inter-langages, plus vérification `--exp` O(1).
// Hors de `npm run check` et `npm run contract`.
// Usage : node contracts/echelle.ts [--all] [go|rust|ts|py …] [N …]
// Code 0 si 100 % PASS et parité SHA-256 unanime, 1 en cas d'échec ou de discordance, 2 pour une erreur d'usage.
import { createHash, type Hash } from 'node:crypto';
import { build, decimalInt, hostProvenance, IDS, launch, launchStream, present, type StreamResult } from './lancement.ts';
import { bitLen64, FIBC_HEADER_SIZE, FIBC_MAGIC, FIBC_MAX_BITLEN, FIBC_VERSION, limbsCount, terms } from './oracle.ts';

// Palier maximal certifié par langage après élimination de la base 10 / libmpdec (ADR-0006) :
// Go et Rust (NTT 2×64 bits) jusqu'à 10B, TypeScript (NTT 3×32 bits) jusqu'à 1B, Python (int natif Karatsuba) jusqu'à 10M.
export const CERTIFIED_MAX_N: Readonly<Record<string, number>> = Object.freeze({
  go: 10_000_000_000,
  rust: 10_000_000_000,
  ts: 1_000_000_000,
  py: 10_000_000,
});

export type ScaleTarget = {
  readonly n: number;
  readonly bitlen: bigint;
  readonly low64: bigint;
  readonly exp7: string;
};

// Cibles certifiées binaires (1M à 10B) : bitlen exact, low64 = F(n) mod 2^64, notation exponentielle canonique P=7.
export const TARGETS: readonly ScaleTarget[] = Object.freeze([
  Object.freeze({ n: 1_000_000, bitlen: 694_241n, low64: 0xc506ab88705714bbn, exp7: '1.953282e+208987' }),
  Object.freeze({ n: 10_000_000, bitlen: 6_942_418n, low64: 0x8b7158eda9a60b3bn, exp7: '1.129834e+2089876' }),
  Object.freeze({ n: 100_000_000, bitlen: 69_424_191n, low64: 0xc437dbe96c6dec3bn, exp7: '4.737103e+20898763' }),
  Object.freeze({ n: 1_000_000_000, bitlen: 694_241_913n, low64: 0x2df4d2d25b5db63bn, exp7: '7.952318e+208987639' }),
  Object.freeze({ n: 10_000_000_000, bitlen: 6_942_419_136n, low64: 0xc9f9f851459f9a3bn, exp7: '1.413521e+2089876402' }),
]);

const TARGET_BY_N = new Map<number, ScaleTarget>(TARGETS.map((t) => [t.n, t]));

// Deux grands premiers indépendants : combinés à F(2000), ils rendent toute altération interne mathématiquement indétectable impossible.
export const MOD_PRIMES = [1_000_000_007n, 998_244_353n] as const;
const [MOD1, MOD2] = MOD_PRIMES;

// Regroupe 64 limbs uint64 (512 octets = 4 096 bits) par bloc de réduction modulaire en streaming LE, mémoire O(1).
const BLOCK_LIMBS = 64;
const BLOCK_BYTES = BLOCK_LIMBS * 8;
const POW64_MOD1 = (1n << 64n) % MOD1;
const POW64_MOD2 = (1n << 64n) % MOD2;
const POW_BLOCK_MOD1 = (1n << BigInt(BLOCK_LIMBS * 64)) % MOD1;
const POW_BLOCK_MOD2 = (1n << BigInt(BLOCK_LIMBS * 64)) % MOD2;
const FAST_TIME = /^fast ([0-9]+\.[0-9]{3}) ms\n$/;

let cachedF2000: { value: bigint; pow64: bigint; powBlock: bigint } | undefined;

// Chargement paresseux de F(2000) depuis l'oracle binaire : importer ce module ne lit jamais le disque (catalogue § 3).
function getF2000(): { value: bigint; pow64: bigint; powBlock: bigint } {
  if (cachedF2000) return cachedF2000;
  const value = terms()[2000];
  return (cachedF2000 = {
    value,
    pow64: (1n << 64n) % value,
    powBlock: (1n << BigInt(BLOCK_LIMBS * 64)) % value,
  });
}

type Mat2 = readonly [a: bigint, b: bigint, c: bigint, d: bigint];

function matMulMod(x: Mat2, y: Mat2, mod: bigint): Mat2 {
  return [
    (x[0] * y[0] + x[1] * y[2]) % mod,
    (x[0] * y[1] + x[1] * y[3]) % mod,
    (x[2] * y[0] + x[3] * y[2]) % mod,
    (x[2] * y[1] + x[3] * y[3]) % mod,
  ];
}

// Exponentiation matricielle modulaire O(log n) en BigInt de [[1, 1], [1, 0]]^n mod m : totalement indépendante des implémentations testées.
export function fibMod(n: number | bigint, mod: bigint): bigint {
  if (mod <= 0n) throw new Error(`module invalide : ${mod}`);
  let k = typeof n === 'bigint' ? n : BigInt(n);
  if (k < 0n) throw new Error(`indice négatif : ${k}`);
  if (mod === 1n || k === 0n) return 0n;
  let res: Mat2 = [1n, 0n, 0n, 1n];
  let base: Mat2 = [1n, 1n, 1n, 0n];
  while (k > 0n) {
    if ((k & 1n) !== 0n) res = matMulMod(res, base, mod);
    base = matMulMod(base, base, mod);
    k >>= 1n;
  }
  return res[1];
}

export type StreamSummary = {
  readonly n: bigint;
  readonly bitlen: bigint;
  readonly limbs: bigint;
  readonly low64: bigint;
  readonly formatError?: string;
  readonly rF2000: bigint;
  readonly rMod1: bigint;
  readonly rMod2: bigint;
  readonly sha256: string;
};

// Convertit `count` limbs uint64_le en BigInt en O(count) via hexadécimal (zéro base 10).
function limbsBufferToBigInt(buf: Buffer, offset: number, count: number): bigint {
  const parts = new Array<string>(count);
  for (let i = 0; i < count; i++) {
    parts[i] = buf.readBigUInt64LE(offset + (count - 1 - i) * 8).toString(16).padStart(16, '0');
  }
  return BigInt(`0x${parts.join('')}`);
}

// Analyseur streaming « FIBC » v1 à mémoire constante O(1) : vérifie en-tête 24 o, normalisation du limbe de tête,
// exactitude de la taille, low64, divisibilité par F(2000), résidus premiers et SHA-256 intégral.
export class StreamVerifier {
  readonly #hash: Hash = createHash('sha256');
  readonly #headerBuf: Buffer = Buffer.allocUnsafe(FIBC_HEADER_SIZE);
  readonly #stageBuf: Buffer = Buffer.allocUnsafe(BLOCK_BYTES);
  readonly #f2000: bigint;
  readonly #pow64F2000: bigint;
  readonly #powBlockF2000: bigint;
  #headerLen = 0;
  #headerParsed = false;
  #n = 0n;
  #bitlen = 0n;
  #expectedLimbs = 0n;
  #seenLimbs = 0n;
  #low64 = 0n;
  #lastLimb = 0n;
  #stageLen = 0;
  #formatError: string | undefined;
  #rF2000 = 0n;
  #rMod1 = 0n;
  #rMod2 = 0n;
  #curPowF2000 = 1n;
  #curPowMod1 = 1n;
  #curPowMod2 = 1n;
  #finished = false;

  constructor(f2000?: bigint) {
    if (f2000 !== undefined) {
      if (f2000 <= 0n) throw new Error(`module F(2000) invalide : ${f2000}`);
      this.#f2000 = f2000;
      this.#pow64F2000 = (1n << 64n) % f2000;
      this.#powBlockF2000 = (1n << BigInt(BLOCK_LIMBS * 64)) % f2000;
    } else {
      const f = getF2000();
      this.#f2000 = f.value;
      this.#pow64F2000 = f.pow64;
      this.#powBlockF2000 = f.powBlock;
    }
  }

  #parseHeader(): void {
    this.#headerParsed = true;
    const magic = this.#headerBuf.toString('latin1', 0, 4);
    if (magic !== FIBC_MAGIC) {
      this.#formatError = `FIBC : magic invalide (${JSON.stringify(magic)})`;
      return;
    }
    const ver = this.#headerBuf.readUInt32LE(4);
    if (ver !== FIBC_VERSION) {
      this.#formatError = `FIBC : version non supportée (${ver})`;
      return;
    }
    this.#n = this.#headerBuf.readBigUInt64LE(8);
    this.#bitlen = this.#headerBuf.readBigUInt64LE(16);
    if ((this.#bitlen === 0n) !== (this.#n === 0n)) {
      this.#formatError = `FIBC : invariant bitlen==0 ssi n==0 violé (n=${this.#n}, bitlen=${this.#bitlen})`;
      return;
    }
    if (this.#bitlen > FIBC_MAX_BITLEN) {
      this.#formatError = `FIBC : bitlen hors limite (> 2^61 : ${this.#bitlen})`;
      return;
    }
    this.#expectedLimbs = limbsCount(this.#bitlen);
  }

  #consumeLimbs(buf: Buffer, offset: number, count: number): void {
    if (this.#formatError !== undefined || count === 0) return;
    if (this.#seenLimbs + BigInt(count) > this.#expectedLimbs) {
      this.#formatError = 'FIBC : octets excédentaires après le payload';
      return;
    }
    if (this.#seenLimbs === 0n) {
      this.#low64 = buf.readBigUInt64LE(offset);
    }
    this.#lastLimb = buf.readBigUInt64LE(offset + (count - 1) * 8);
    this.#seenLimbs += BigInt(count);

    if (count === BLOCK_LIMBS) {
      const val = limbsBufferToBigInt(buf, offset, BLOCK_LIMBS);
      this.#rF2000 = (this.#rF2000 + (val % this.#f2000) * this.#curPowF2000) % this.#f2000;
      this.#rMod1 = (this.#rMod1 + (val % MOD1) * this.#curPowMod1) % MOD1;
      this.#rMod2 = (this.#rMod2 + (val % MOD2) * this.#curPowMod2) % MOD2;
      this.#curPowF2000 = (this.#curPowF2000 * this.#powBlockF2000) % this.#f2000;
      this.#curPowMod1 = (this.#curPowMod1 * POW_BLOCK_MOD1) % MOD1;
      this.#curPowMod2 = (this.#curPowMod2 * POW_BLOCK_MOD2) % MOD2;
      return;
    }

    for (let i = 0; i < count; i++) {
      const w = buf.readBigUInt64LE(offset + i * 8);
      this.#rF2000 = (this.#rF2000 + (w % this.#f2000) * this.#curPowF2000) % this.#f2000;
      this.#rMod1 = (this.#rMod1 + (w % MOD1) * this.#curPowMod1) % MOD1;
      this.#rMod2 = (this.#rMod2 + (w % MOD2) * this.#curPowMod2) % MOD2;
      this.#curPowF2000 = (this.#curPowF2000 * this.#pow64F2000) % this.#f2000;
      this.#curPowMod1 = (this.#curPowMod1 * POW64_MOD1) % MOD1;
      this.#curPowMod2 = (this.#curPowMod2 * POW64_MOD2) % MOD2;
    }
  }

  update(buf: Buffer): void {
    if (this.#finished) throw new Error('StreamVerifier déjà finalisé');
    if (buf.length === 0) return;
    this.#hash.update(buf);
    if (this.#formatError !== undefined) return;

    let pos = 0;
    if (!this.#headerParsed) {
      const need = Math.min(FIBC_HEADER_SIZE - this.#headerLen, buf.length);
      buf.copy(this.#headerBuf, this.#headerLen, 0, need);
      this.#headerLen += need;
      pos = need;
      if (this.#headerLen < FIBC_HEADER_SIZE) return;
      this.#parseHeader();
      if (this.#formatError !== undefined) return;
    }

    if (pos >= buf.length) return;
    if (this.#expectedLimbs === 0n) {
      this.#formatError = 'FIBC : octets excédentaires après le payload';
      return;
    }

    if (this.#stageLen > 0) {
      const need = Math.min(BLOCK_BYTES - this.#stageLen, buf.length - pos);
      buf.copy(this.#stageBuf, this.#stageLen, pos, pos + need);
      this.#stageLen += need;
      pos += need;
      if (this.#stageLen === BLOCK_BYTES) {
        this.#consumeLimbs(this.#stageBuf, 0, BLOCK_LIMBS);
        this.#stageLen = 0;
        if (this.#formatError !== undefined) return;
      }
    }

    while (pos + BLOCK_BYTES <= buf.length) {
      this.#consumeLimbs(buf, pos, BLOCK_LIMBS);
      pos += BLOCK_BYTES;
      if (this.#formatError !== undefined) return;
    }

    if (pos < buf.length) {
      const rem = buf.length - pos;
      buf.copy(this.#stageBuf, 0, pos, buf.length);
      this.#stageLen = rem;
    }
  }

  finish(): StreamSummary {
    if (this.#finished) throw new Error('StreamVerifier déjà finalisé');
    this.#finished = true;

    if (this.#formatError === undefined) {
      if (!this.#headerParsed) {
        this.#formatError = this.#headerLen === 0 ? 'FIBC : stdout vide' : 'FIBC : en-tête tronqué (< 24 octets)';
      } else {
        if (this.#stageLen % 8 !== 0) {
          this.#formatError = 'FIBC : payload non aligné sur 8 octets';
        } else if (this.#stageLen > 0) {
          this.#consumeLimbs(this.#stageBuf, 0, this.#stageLen / 8);
          this.#stageLen = 0;
        }
        if (this.#formatError === undefined && this.#seenLimbs !== this.#expectedLimbs) {
          this.#formatError = `FIBC : payload tronqué (${this.#seenLimbs}/${this.#expectedLimbs} limbs)`;
        }
        if (this.#formatError === undefined && this.#expectedLimbs > 0n) {
          if (this.#lastLimb === 0n) {
            this.#formatError = 'FIBC : limbe de tête nul interdit';
          } else {
            const actualBits = 64n * (this.#expectedLimbs - 1n) + bitLen64(this.#lastLimb);
            if (actualBits !== this.#bitlen) {
              this.#formatError = `FIBC : bitlen incohérent (en-tête=${this.#bitlen}, réel=${actualBits})`;
            }
          }
        }
      }
    }

    return {
      n: this.#n,
      bitlen: this.#bitlen,
      limbs: this.#seenLimbs,
      low64: this.#low64,
      formatError: this.#formatError,
      rF2000: this.#rF2000,
      rMod1: this.#rMod1,
      rMod2: this.#rMod2,
      sha256: this.#hash.digest('hex'),
    };
  }
}

export type RunVerdict = {
  readonly id: string;
  readonly n: number;
  readonly ok: boolean;
  readonly errors: readonly string[];
  readonly wallMs: number;
  readonly calcMs?: number;
  readonly bitlen: bigint;
  readonly sha256: string;
};

// Évalue un lancement complet face aux critères binaires « FIBC » v1 (X-1, X-3, format FIBC, bitlen, low64, F(2000), mod primes).
export function evaluateRun(id: string, target: ScaleTarget, result: StreamResult, summary: StreamSummary): RunVerdict {
  const errors: string[] = [];
  if (result.code !== 0) errors.push(`X-1 : code ${result.code}`);
  const timeMatch = FAST_TIME.exec(result.err);
  let calcMs: number | undefined;
  if (!timeMatch) errors.push(`X-3 : stderr invalide (${JSON.stringify(result.err.slice(0, 120))})`);
  else calcMs = Number(timeMatch[1]);
  if (summary.formatError !== undefined) errors.push(summary.formatError);
  if (summary.formatError === undefined) {
    if (summary.n !== BigInt(target.n)) errors.push(`indice en-tête : attendu ${target.n}, reçu ${summary.n}`);
    if (summary.bitlen !== target.bitlen) errors.push(`bitlen : attendu ${target.bitlen}, reçu ${summary.bitlen}`);
    if (summary.low64 !== target.low64) errors.push(`low64 : attendu 0x${target.low64.toString(16)}, reçu 0x${summary.low64.toString(16)}`);
    if (target.n % 2000 === 0 && summary.rF2000 !== 0n) errors.push('non divisible par F(2000)');
    const exp1 = fibMod(target.n, MOD1);
    const exp2 = fibMod(target.n, MOD2);
    if (summary.rMod1 !== exp1) errors.push(`mod ${MOD1} : attendu ${exp1}, reçu ${summary.rMod1}`);
    if (summary.rMod2 !== exp2) errors.push(`mod ${MOD2} : attendu ${exp2}, reçu ${summary.rMod2}`);
  }
  return {
    id,
    n: target.n,
    ok: errors.length === 0,
    errors,
    wallMs: result.ms,
    calcMs,
    bitlen: summary.bitlen,
    sha256: summary.sha256,
  };
}

export type ParityVerdict = {
  readonly ok: boolean;
  readonly sha256?: string;
  readonly detail: string;
};

// Vérifie la parité SHA-256 bit-à-bit entre toutes les implémentations ayant tourné sur un même indice n.
export function checkParity(verdicts: readonly Pick<RunVerdict, 'id' | 'ok' | 'sha256'>[]): ParityVerdict {
  if (verdicts.length === 0) return { ok: false, detail: 'aucune implémentation' };
  const hashes = new Map<string, string[]>();
  for (const v of verdicts) hashes.set(v.sha256, [...(hashes.get(v.sha256) ?? []), v.id]);
  if (hashes.size > 1) {
    const groups = [...hashes.entries()].map(([h, ids]) => `${ids.join(', ')}: ${h.slice(0, 12)}…`).join(' | ');
    return { ok: false, detail: `DISCORDANCE SHA-256 (${groups})` };
  }
  const [sha256] = hashes.keys();
  const failed = verdicts.filter((v) => !v.ok);
  if (failed.length > 0) return { ok: false, sha256, detail: `échec sur ${failed.map((v) => v.id).join(', ')}` };
  return { ok: true, sha256, detail: `OK (${verdicts.length}/${verdicts.length})` };
}

const USAGE = 'usage : node contracts/echelle.ts [--all] [go|rust|ts|py …] [N …]';

export type ScaleArgs = {
  readonly ids: string[];
  readonly targets: ScaleTarget[];
  readonly all: boolean;
  readonly explicitTargets: boolean;
};

export function parseArgs(args: readonly string[]): ScaleArgs {
  const ids: string[] = [];
  const targets: ScaleTarget[] = [];
  let all = false;
  for (const arg of args) {
    if (arg === '--all') {
      all = true;
      continue;
    }
    if (IDS.includes(arg)) {
      if (!ids.includes(arg)) ids.push(arg);
      continue;
    }
    const n = decimalInt(arg);
    if (n !== undefined) {
      const target = TARGET_BY_N.get(n);
      if (!target) {
        throw new Error(`indice non certifié : ${arg} (attendus : ${TARGETS.map((t) => t.n).join(', ')})`);
      }
      if (!targets.includes(target)) targets.push(target);
      continue;
    }
    throw new Error(`argument inconnu : ${JSON.stringify(arg)} (identifiants : ${IDS.join(', ')}; indices : ${TARGETS.map((t) => t.n).join(', ')}; option : --all)`);
  }
  return { ids, targets: targets.length ? targets : [...TARGETS], all, explicitTargets: targets.length > 0 };
}

/** Filtre les implémentations retenues pour la cible targetN selon CERTIFIED_MAX_N, sauf si forceAll est vrai. */
export function selectIdsForTarget(ids: readonly string[], targetN: number, forceAll: boolean): string[] {
  if (forceAll) return [...ids];
  return ids.filter((id) => targetN <= (CERTIFIED_MAX_N[id] ?? 0));
}

const fmtMs = (ms: number | undefined): string => (ms === undefined ? '—' : `${ms.toFixed(1)} ms`);

export async function main(argv: readonly string[]): Promise<number> {
  let parsed: ScaleArgs;
  try {
    parsed = parseArgs(argv);
  } catch (e) {
    console.error(`echelle: ${(e as Error).message}\n${USAGE}`);
    return 2;
  }

  const available = present();
  const ids = parsed.ids.length ? parsed.ids : available;
  const missing = ids.filter((id) => !available.includes(id));
  if (missing.length > 0) {
    console.error(`echelle: implémentation absente : ${missing.join(', ')}`);
    return 1;
  }
  if (ids.length === 0) {
    console.error('echelle: aucune implémentation présente');
    return 1;
  }

  const { cpu, sha } = hostProvenance();
  console.log(`Certification à l’échelle (« FIBC » v1 binaire + --exp O(1)) — ${cpu} · SHA ${sha}`);

  try {
    getF2000();
    for (const id of ids) build(id);
  } catch (e) {
    console.error(`echelle: ${(e as Error).message}`);
    return 1;
  }

  // En mode par défaut (ou filtre partiel), on respecte les paliers certifiés CERTIFIED_MAX_N par langage.
  // `--all` ou une sélection explicite de couples (langage(s) + cible(s)) force l'exécution hors palier.
  const forceAll = parsed.all || (parsed.ids.length > 0 && parsed.explicitTargets);
  let allOk = true;
  let totalExecuted = 0;
  const rows: { target: ScaleTarget; verdicts: RunVerdict[]; parity: ParityVerdict }[] = [];

  for (const target of parsed.targets) {
    const activeIds = selectIdsForTarget(ids, target.n, forceAll);
    for (const id of ids) {
      if (!activeIds.includes(id)) {
        const cap = CERTIFIED_MAX_N[id] ?? 0;
        console.log(`[${String(target.n).padStart(11)}] ${id.padEnd(4)} | hors palier certifié (<= ${cap}, --all pour forcer) | SKIP`);
      }
    }
    if (activeIds.length === 0) continue;

    const verdicts: RunVerdict[] = [];
    for (const id of activeIds) {
      totalExecuted++;
      const verifier = new StreamVerifier();
      let verdict: RunVerdict;
      let result: StreamResult | undefined;
      let launchError: string | undefined;
      try {
        result = await launchStream(id, ['--time', String(target.n)], (buf) => verifier.update(buf));
      } catch (e) {
        launchError = e instanceof Error ? e.message : String(e);
      }
      const summary = verifier.finish();
      if (result !== undefined) {
        verdict = evaluateRun(id, target, result, summary);
      } else {
        verdict = {
          id,
          n: target.n,
          ok: false,
          errors: [launchError ?? 'erreur de lancement inconnue'],
          wallMs: 0,
          bitlen: summary.bitlen,
          sha256: summary.sha256,
        };
      }
      // Vérifie également --exp (P = 7) sur toutes les cibles (1M..10B) lorsque le flux binaire passe.
      if (verdict.ok) {
        const expRun = launch(id, ['--exp', String(target.n)]);
        if (expRun.code !== 0 || expRun.out !== `${target.exp7}\n`) {
          verdict = {
            ...verdict,
            ok: false,
            errors: [...verdict.errors, `--exp : attendu ${JSON.stringify(`${target.exp7}\n`)}, reçu ${JSON.stringify(expRun.out)}`],
          };
        }
      }
      verdicts.push(verdict);
      const status = verdict.ok ? 'PASS' : `FAIL (${verdict.errors.join('; ')})`;
      console.log(`[${String(target.n).padStart(11)}] ${id.padEnd(4)} | calcul ${fmtMs(verdict.calcMs).padStart(11)} | total ${fmtMs(verdict.wallMs).padStart(11)} | ${status}`);
    }
    const parity = checkParity(verdicts);
    if (!parity.ok || verdicts.some((v) => !v.ok)) allOk = false;
    rows.push({ target, verdicts, parity });
  }

  if (totalExecuted === 0) {
    console.error('echelle: aucune exécution dans les paliers certifiés (utilisez --all pour forcer)');
    return 1;
  }

  console.log('\nRésumé de certification à l’échelle (« FIBC » v1 binaire + --exp) :');
  console.log(`${'N'.padStart(11)} | ${'bits'.padStart(13)} | ${'parité SHA-256'.padEnd(20)} | empreinte SHA-256`);
  for (const { target, parity } of rows) {
    console.log(
      `${String(target.n).padStart(11)} | ${String(target.bitlen).padStart(13)} | ${parity.detail.padEnd(20)} | ${parity.sha256 ?? '—'}`,
    );
  }
  console.log(`\nVerdict global : ${allOk ? 'PASS (100 % certifié)' : 'FAIL'}`);
  return allOk ? 0 : 1;
}

if (import.meta.main === undefined) throw new Error('echelle demande Node ^22.18 ou >=24.2 (import.meta.main est absent)');
if (import.meta.main) {
  main(process.argv.slice(2)).then(
    (code) => {
      process.exitCode = code;
    },
    (e: unknown) => {
      console.error(`echelle: ${e instanceof Error ? e.message : String(e)}`);
      process.exitCode = 1;
    },
  );
}
