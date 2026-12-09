// Certification à l'échelle (ADR-0005) : valide les implémentations jusqu'à F(10 000 000 000) en mémoire constante O(1),
// par flux continu (launchStream) et parité SHA-256 bit-à-bit inter-langages. Hors de `npm run check` et `npm run contract`.
// Usage : node contracts/echelle.ts [go|rust|ts|py …] [N …]
// Code 0 si 100 % PASS et parité SHA-256 unanime, 1 en cas d'échec ou de discordance, 2 pour une erreur d'usage.
import { createHash, type Hash } from 'node:crypto';
import { build, decimalInt, IDS, launchStream, present, type StreamResult } from './lancement.ts';
import { terms } from './oracle.ts';

export type ScaleTarget = {
  readonly n: number;
  readonly digits: number;
  readonly top20: string;
  readonly last20: string;
};

// Cibles certifiées (1M à 10B) : nombre exact de chiffres (Binet haute précision), 20 premiers et 20 derniers chiffres (mod 10^20).
export const TARGETS: readonly ScaleTarget[] = Object.freeze([
  Object.freeze({ n: 1_000_000, digits: 208_988, top20: '19532821287077577316', last20: '68996526838242546875' }),
  Object.freeze({ n: 10_000_000, digits: 2_089_877, top20: '11298343782253997603', last20: '86998673686380546875' }),
  Object.freeze({ n: 100_000_000, digits: 20_898_764, top20: '47371034734563369625', last20: '06082642167760546875' }),
  Object.freeze({ n: 1_000_000_000, digits: 208_987_640, top20: '79523178745546834678', last20: '03172326981560546875' }),
  Object.freeze({ n: 10_000_000_000, digits: 2_089_876_403, top20: '14135212296147024564', last20: '99069175119560546875' }),
]);

const TARGET_BY_N = new Map<number, ScaleTarget>(TARGETS.map((t) => [t.n, t]));

// Deux grands premiers indépendants : combinés à F(2000), ils rendent toute altération interne mathématiquement indétectable impossible.
export const MOD_PRIMES = [1_000_000_007n, 998_244_353n] as const;
const [MOD1, MOD2] = MOD_PRIMES;

// Regroupe 50 tranches exactes de 18 chiffres (900 chiffres) : divise par ~4 le coût BigInt sur 2,09 Go tout en gardant un tampon O(1) de 900 o.
const BLOCK_DIGITS = 50 * 18;
const POW_MOD1 = 10n ** BigInt(BLOCK_DIGITS) % MOD1;
const POW_MOD2 = 10n ** BigInt(BLOCK_DIGITS) % MOD2;
const ASCII_DIGITS = /^[0-9]+$/;
const FAST_TIME = /^fast ([0-9]+\.[0-9]{3}) ms\n$/;

let cachedF2000: { value: bigint; powBlock: bigint } | undefined;

// Chargement paresseux de F(2000) depuis l'oracle : importer ce module ne lit jamais le disque (catalogue § 3).
function getF2000(): { value: bigint; powBlock: bigint } {
  if (cachedF2000) return cachedF2000;
  const value = BigInt(terms()[2000]);
  return (cachedF2000 = { value, powBlock: 10n ** BigInt(BLOCK_DIGITS) % value });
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
  readonly digits: number;
  readonly top20: string;
  readonly last20: string;
  readonly endedWithNewline: boolean;
  readonly formatError?: string;
  readonly rF2000: bigint;
  readonly rMod1: bigint;
  readonly rMod2: bigint;
  readonly sha256: string;
};

// Analyseur streaming à mémoire constante O(1) : vérifie X-4, chiffres, top20, last20, divisibilité par F(2000), résidus premiers et SHA-256.
export class StreamVerifier {
  readonly #hash: Hash = createHash('sha256');
  readonly #topBuf: Buffer = Buffer.alloc(20);
  readonly #lastBuf: Buffer = Buffer.alloc(20);
  readonly #stageBuf: Buffer = Buffer.allocUnsafe(BLOCK_DIGITS);
  readonly #f2000: bigint;
  readonly #powF2000: bigint;
  #topLen = 0;
  #lastLen = 0;
  #stageLen = 0;
  #digitCount = 0;
  #firstByte = -1;
  #ended = false;
  #formatError: string | undefined;
  #rF2000 = 0n;
  #rMod1 = 0n;
  #rMod2 = 0n;
  #finished = false;

  constructor(f2000?: bigint) {
    if (f2000 !== undefined) {
      if (f2000 <= 0n) throw new Error(`module F(2000) invalide : ${f2000}`);
      this.#f2000 = f2000;
      this.#powF2000 = 10n ** BigInt(BLOCK_DIGITS) % f2000;
    } else {
      const f = getF2000();
      this.#f2000 = f.value;
      this.#powF2000 = f.powBlock;
    }
  }

  #consumeBlock(s: string, full: boolean): void {
    if (this.#formatError !== undefined) return;
    if (!ASCII_DIGITS.test(s)) {
      this.#formatError = 'X-4 : octet hors chiffres ASCII 0x30..0x39';
      return;
    }
    const x = BigInt(s);
    if (full) {
      this.#rF2000 = (this.#rF2000 * this.#powF2000 + x) % this.#f2000;
      this.#rMod1 = (this.#rMod1 * POW_MOD1 + x) % MOD1;
      this.#rMod2 = (this.#rMod2 * POW_MOD2 + x) % MOD2;
    } else {
      const p10 = 10n ** BigInt(s.length);
      this.#rF2000 = (this.#rF2000 * (p10 % this.#f2000) + x) % this.#f2000;
      this.#rMod1 = (this.#rMod1 * (p10 % MOD1) + x) % MOD1;
      this.#rMod2 = (this.#rMod2 * (p10 % MOD2) + x) % MOD2;
    }
  }

  update(buf: Buffer): void {
    if (this.#finished) throw new Error('StreamVerifier déjà finalisé');
    if (buf.length === 0) return;
    // Empreinte calculée sur le flux brut complet, fin de ligne comprise.
    this.#hash.update(buf);
    if (this.#ended) {
      this.#formatError ??= 'X-4 : octets présents après \\n final';
      return;
    }
    const nl = buf.indexOf(0x0a);
    let digits: Buffer;
    if (nl !== -1) {
      this.#ended = true;
      if (nl !== buf.length - 1) this.#formatError ??= 'X-4 : octets présents après \\n final';
      digits = buf.subarray(0, nl);
    } else {
      digits = buf;
    }
    if (digits.length === 0) return;

    if (this.#firstByte === -1) {
      this.#firstByte = digits[0];
      if (this.#firstByte < 0x31 || this.#firstByte > 0x39) {
        this.#formatError ??= `X-4 : premier octet invalide (0x${this.#firstByte.toString(16)})`;
      }
    }

    if (this.#topLen < 20) {
      const take = Math.min(20 - this.#topLen, digits.length);
      digits.copy(this.#topBuf, this.#topLen, 0, take);
      this.#topLen += take;
    }

    if (digits.length >= 20) {
      digits.copy(this.#lastBuf, 0, digits.length - 20, digits.length);
      this.#lastLen = 20;
    } else {
      const keep = Math.min(this.#lastLen, 20 - digits.length);
      if (keep > 0) this.#lastBuf.copy(this.#lastBuf, 0, this.#lastLen - keep, this.#lastLen);
      digits.copy(this.#lastBuf, keep, 0, digits.length);
      this.#lastLen = keep + digits.length;
    }

    this.#digitCount += digits.length;
    // Court-circuit dès la première infraction X-4 : évite les copies staging et toString sur le reste d'un flux de 2,09 Go.
    if (this.#formatError !== undefined) return;

    let pos = 0;
    if (this.#stageLen > 0) {
      const need = Math.min(BLOCK_DIGITS - this.#stageLen, digits.length);
      digits.copy(this.#stageBuf, this.#stageLen, 0, need);
      this.#stageLen += need;
      pos = need;
      if (this.#stageLen === BLOCK_DIGITS) {
        this.#consumeBlock(this.#stageBuf.toString('latin1', 0, BLOCK_DIGITS), true);
        this.#stageLen = 0;
      }
    }
    while (pos + BLOCK_DIGITS <= digits.length) {
      this.#consumeBlock(digits.toString('latin1', pos, pos + BLOCK_DIGITS), true);
      pos += BLOCK_DIGITS;
    }
    if (pos < digits.length) {
      const rem = digits.length - pos;
      digits.copy(this.#stageBuf, 0, pos, digits.length);
      this.#stageLen = rem;
    }
  }

  finish(): StreamSummary {
    if (this.#finished) throw new Error('StreamVerifier déjà finalisé');
    this.#finished = true;
    if (this.#stageLen > 0) {
      this.#consumeBlock(this.#stageBuf.toString('latin1', 0, this.#stageLen), false);
      this.#stageLen = 0;
    }
    let formatError = this.#formatError;
    if (formatError === undefined && this.#digitCount === 0) formatError = 'X-4 : stdout vide';
    else if (formatError === undefined && !this.#ended) formatError = 'X-4 : absence de \\n final';
    return {
      digits: this.#digitCount,
      top20: this.#topBuf.toString('latin1', 0, this.#topLen),
      last20: this.#lastBuf.toString('latin1', 0, this.#lastLen),
      endedWithNewline: this.#ended,
      formatError,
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
  readonly digits: number;
  readonly sha256: string;
};

// Évalue un lancement complet face aux 6 critères de certification (X-1, X-3, X-4, chiffres/top20/last20, F(2000), mod primes).
export function evaluateRun(id: string, target: ScaleTarget, result: StreamResult, summary: StreamSummary): RunVerdict {
  const errors: string[] = [];
  if (result.code !== 0) errors.push(`X-1 : code ${result.code}`);
  const timeMatch = FAST_TIME.exec(result.err);
  let calcMs: number | undefined;
  if (!timeMatch) errors.push(`X-3 : stderr invalide (${JSON.stringify(result.err.slice(0, 120))})`);
  else calcMs = Number(timeMatch[1]);
  if (summary.formatError !== undefined) errors.push(summary.formatError);
  if (summary.digits !== target.digits) errors.push(`chiffres : attendu ${target.digits}, reçu ${summary.digits}`);
  if (summary.top20 !== target.top20) errors.push(`top20 : attendu ${target.top20}, reçu ${summary.top20}`);
  if (summary.last20 !== target.last20) errors.push(`last20 : attendu ${target.last20}, reçu ${summary.last20}`);
  if (summary.formatError === undefined) {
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
    digits: summary.digits,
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

const USAGE = 'usage : node contracts/echelle.ts [go|rust|ts|py …] [N …]';

export function parseArgs(args: readonly string[]): { ids: string[]; targets: ScaleTarget[] } {
  const ids: string[] = [];
  const targets: ScaleTarget[] = [];
  for (const arg of args) {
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
    throw new Error(`argument inconnu : ${JSON.stringify(arg)} (identifiants : ${IDS.join(', ')}; indices : ${TARGETS.map((t) => t.n).join(', ')})`);
  }
  return { ids, targets: targets.length ? targets : [...TARGETS] };
}

const fmtMs = (ms: number | undefined): string => (ms === undefined ? '—' : `${ms.toFixed(1)} ms`);

export async function main(argv: readonly string[]): Promise<number> {
  let parsed: ReturnType<typeof parseArgs>;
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

  // Pré-valide l'oracle et compile chaque implémentation avant toute mesure.
  try {
    getF2000();
    for (const id of ids) build(id);
  } catch (e) {
    console.error(`echelle: ${(e as Error).message}`);
    return 1;
  }

  let allOk = true;
  const rows: { target: ScaleTarget; verdicts: RunVerdict[]; parity: ParityVerdict }[] = [];

  for (const target of parsed.targets) {
    const verdicts: RunVerdict[] = [];
    for (const id of ids) {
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
          digits: summary.digits,
          sha256: summary.sha256,
        };
      }
      verdicts.push(verdict);
      const status = verdict.ok ? 'PASS' : `FAIL (${verdict.errors.join('; ')})`;
      console.log(`[${String(target.n).padStart(11)}] ${id.padEnd(4)} | calcul ${fmtMs(verdict.calcMs).padStart(11)} | total ${fmtMs(verdict.wallMs).padStart(11)} | ${status}`);
    }
    const parity = checkParity(verdicts);
    if (!parity.ok || verdicts.some((v) => !v.ok)) allOk = false;
    rows.push({ target, verdicts, parity });
  }

  console.log('\nRésumé de certification à l’échelle :');
  console.log(`${'N'.padStart(11)} | ${'chiffres'.padStart(13)} | ${'parité SHA-256'.padEnd(20)} | empreinte SHA-256`);
  for (const { target, parity } of rows) {
    console.log(
      `${String(target.n).padStart(11)} | ${String(target.digits).padStart(13)} | ${parity.detail.padEnd(20)} | ${parity.sha256 ?? '—'}`,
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
