// CLI de Fib : analyse les arguments, calcule par la bibliothèque binaire, diffuse FIBC v1 ou --exp O(1) sur stdout, durées sur stderr.
// run(args, io) la joue dans le processus : les tests de garde (cli.test.ts) y substituent fib, l'horloge et les flux.
import { DEFAULT_PRECISION, formatExpBase26, formatExpBigInt, formatExpWords32, MAX_PRECISION, MIN_PRECISION } from './exp.ts';
import { disposeNttPool, fib, streamFibRange, type Algo, type BinarySink } from './fib.ts';
import {
  base26ToHex,
  bitLenBase26,
  bitLenBigInt,
  BufferedWriter,
  writeFibcBase26,
  writeFibcBigInt,
  writeFibcWords32,
  type ByteOutput,
} from './fibc.ts';

export type OutputFormat = 'bin' | 'exp' | 'none';

// Ce que run() consomme. Un Io passé est complet; sans lui, run prend celui du processus.
export type Io = {
  readonly fib: (n: number, algo: Algo, out?: BinarySink) => bigint;
  readonly clock: () => number;
  readonly stdout: ByteOutput;
  readonly stderr: { write(text: string): unknown };
};

export const USAGE = `usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
`;

export const MAX_TERM = 10_000_000_000;
export const MAX_LIST = 100_000;

const COMPARISON: readonly Algo[] = ['fast', 'iterative', 'matrix'];
const FORMATS: readonly OutputFormat[] = ['bin', 'exp', 'none'];

// Code 2 : erreur d'usage. Code 3 : discordance entre algorithmes.
class CliError extends Error {
  readonly code: number;
  constructor(message: string, code = 2) {
    super(message);
    this.code = code;
  }
}

// L'argument fautif est cité, en ASCII imprimable (0x20..0x7E).
const ascii = (s: string) => s.replace(/[^\x20-\x7e]/gu, '?');

type Target =
  | { readonly kind: 'single'; readonly n: number }
  | { readonly kind: 'list-range'; readonly start: number; readonly end: number }
  | { readonly kind: 'list-arbitrary'; readonly indices: number[] };

type Options = {
  readonly algos: Algo[];
  readonly format: OutputFormat;
  readonly precision: number;
  readonly time: boolean;
  readonly target: Target;
};

type BinaryTerm = { readonly limbs: Uint32Array; readonly len: number };
type ComputedTerm = bigint | BinaryTerm;

function parseAsciiUint(raw: string, label: string): number {
  if (!/^[0-9]+$/.test(raw)) throw new CliError(`${label} : chiffres ASCII seulement`);
  return Number(raw);
}

// Applique la grammaire de la CLI. Tous les messages CliError sont en ASCII pur (0x20..0x7E, F10/X-4).
function parse(args: readonly string[]): Options {
  let algos: Algo[] = [];
  let format: OutputFormat = 'bin';
  let precision = DEFAULT_PRECISION;
  let list = false;
  let time = false;
  const positional: string[] = [];

  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === '--algo' || arg.startsWith('--algo=')) {
      const value: string | undefined = arg === '--algo' ? args[++i] : arg.slice('--algo='.length);
      if (value === undefined) throw new CliError('--algo demande une valeur');
      if (value === 'all') {
        algos = [...COMPARISON];
      } else {
        const algo = COMPARISON.find((a) => a === value);
        if (algo === undefined) throw new CliError(`algorithme inconnu : "${ascii(value)}"`);
        algos = [algo];
      }
    } else if (arg === '--format' || arg.startsWith('--format=')) {
      const value: string | undefined = arg === '--format' ? args[++i] : arg.slice('--format='.length);
      if (value === undefined) throw new CliError('--format demande une valeur');
      const fmt = FORMATS.find((f) => f === value);
      if (fmt === undefined) throw new CliError(`format inconnu : "${ascii(value)}"`);
      format = fmt;
    } else if (arg === '--exp') {
      format = 'exp';
    } else if (arg === '--precision' || arg.startsWith('--precision=')) {
      const value: string | undefined = arg === '--precision' ? args[++i] : arg.slice('--precision='.length);
      if (value === undefined) throw new CliError('--precision demande une valeur');
      if (!/^[0-9]+$/.test(value)) throw new CliError(`precision invalide : "${ascii(value)}"`);
      const p = Number(value);
      if (p < MIN_PRECISION || p > MAX_PRECISION) {
        throw new CliError(`precision hors borne (${MIN_PRECISION}..${MAX_PRECISION})`);
      }
      precision = p;
    } else if (arg === '--list') {
      list = true;
    } else if (arg === '--time') {
      time = true;
    } else if (arg.startsWith('-')) {
      throw new CliError(`option inconnue : "${ascii(arg)}"`);
    } else {
      positional.push(arg);
    }
  }

  if (list && algos.length > 0) throw new CliError("--list et --algo s'excluent");
  if (positional.length !== 1) throw new CliError('exactement un indice attendu');
  const pos = positional[0];

  let target: Target;
  if (!list) {
    const n = parseAsciiUint(pos, 'indice invalide');
    if (n > MAX_TERM) throw new CliError(`indice hors borne (${MAX_TERM} au plus)`);
    target = { kind: 'single', n };
  } else if (pos.includes(',')) {
    const parts = pos.split(',');
    if (parts.length > MAX_LIST + 1) throw new CliError(`trop de termes dans la liste (${MAX_LIST + 1} au plus)`);
    const indices = new Array<number>(parts.length);
    for (let i = 0; i < parts.length; i++) {
      const n = parseAsciiUint(parts[i], 'indice invalide dans la liste');
      if (n > MAX_TERM) throw new CliError(`indice hors borne (${MAX_TERM} au plus)`);
      indices[i] = n;
    }
    target = { kind: 'list-arbitrary', indices };
  } else if (pos.includes('..')) {
    const parts = pos.split('..');
    if (parts.length !== 2) throw new CliError(`plage invalide : "${ascii(pos)}"`);
    const start = parseAsciiUint(parts[0], 'plage invalide');
    const end = parseAsciiUint(parts[1], 'plage invalide');
    if (start > end) throw new CliError(`plage inversee : ${start}..${end}`);
    if (end > MAX_TERM) throw new CliError(`indice hors borne (${MAX_TERM} au plus)`);
    if (end - start > MAX_LIST) throw new CliError(`plage hors borne (${MAX_LIST} d'ecart au plus)`);
    target = { kind: 'list-range', start, end };
  } else {
    const n = parseAsciiUint(pos, 'indice invalide');
    if (n > MAX_LIST) throw new CliError(`indice hors borne (${MAX_LIST} au plus)`);
    target = { kind: 'list-range', start: 0, end: n };
  }

  return { algos: algos.length > 0 ? algos : ['fast'], format, precision, time, target };
}

// Une ligne « <algo> <durée> ms » par calcul : l'horloge s'appelle en méthode de l'Io, jamais détachée.
function timed<T>(durations: string[], io: Pick<Io, 'clock'>, name: Algo, calc: () => T): T {
  const start = io.clock();
  const result = calc();
  durations.push(`${name} ${(io.clock() - start).toFixed(3)} ms\n`);
  return result;
}

function isBinaryTerm(term: ComputedTerm): term is BinaryTerm {
  return typeof term === 'object' && term !== null && 'limbs' in term;
}

// Compare deux termes (BigInt ou limbes base 2^26) pour F3 sans jamais appeler toString(10).
function termsEqual(a: ComputedTerm, b: ComputedTerm): boolean {
  if (a === b) return true;
  const aBin = isBinaryTerm(a);
  const bBin = isBinaryTerm(b);
  if (!aBin && !bBin) return false;
  if (aBin && bBin) {
    if (a.len !== b.len) return false;
    for (let i = 0; i < a.len; i++) if (a.limbs[i] !== b.limbs[i]) return false;
    return true;
  }
  const bin = aBin ? a : (b as BinaryTerm);
  const big = aBin ? (b as bigint) : (a as bigint);
  const binBits = bitLenBase26(bin.limbs, bin.len);
  const bigBits = bitLenBigInt(big);
  if (binBits !== bigBits) return false;
  if (binBits === 0) return true;
  return base26ToHex(bin.limbs, bin.len) === big.toString(16);
}

// Calcule un terme unique (et compare les trois algorithmes avec --algo all) avant toute écriture sur stdout.
function computeSingle(
  algos: readonly Algo[],
  n: number,
  io: Pick<Io, 'fib' | 'clock'>,
): { term: ComputedTerm; durations: string[] } {
  const durations: string[] = [];
  const terms: ComputedTerm[] = algos.map((algo) => {
    const sink: BinarySink = {};
    const big = timed(durations, io, algo, () => io.fib(n, algo, sink));
    if (sink.limbs !== undefined) {
      let len = sink.len ?? sink.limbs.length;
      while (len > 0 && sink.limbs[len - 1] === 0) len--;
      return { limbs: sink.limbs, len };
    }
    return big;
  });
  for (let i = 1; i < terms.length; i++) {
    if (!termsEqual(terms[0], terms[i])) {
      throw new CliError(`discordance entre les algorithmes pour l'indice ${n}`, 3);
    }
  }
  return { term: terms[0], durations };
}

// Origine de l'horloge : une durée relative reste exacte, alors que Number() d'un compteur brut perd la nanoseconde dès 2^53 ns (104 jours).
const ORIGIN = process.hrtime.bigint();

// L'Io du processus. Accesseurs paresseux : le chemin d'erreur (et --format none) n'ouvre pas process.stdout.
const processIo: Io = {
  fib,
  // process.hrtime plutôt que performance, dont le premier accès charge jusqu'à 11 modules, même sans --time (ADR-0004).
  clock: () => Number(process.hrtime.bigint() - ORIGIN) / 1e6,
  get stdout() {
    return process.stdout;
  },
  get stderr() {
    return process.stderr;
  },
};

// Joue la CLI pour ces arguments et rend son code (0, 2 ou 3). Elle n'écrit que par io : jamais de process.argv ni de process.exitCode.
export function run(args: readonly string[], io: Io = processIo): number {
  // L'aide l'emporte sur tout le reste, y compris à la place de la valeur d'une option.
  if (args.includes('--help') || args.includes('-h')) {
    io.stdout.write(USAGE, 'latin1');
    return 0;
  }
  try {
    const options = parse(args);
    const { target, format, precision, time } = options;

    if (target.kind === 'single') {
      const { term, durations } = computeSingle(options.algos, target.n, io);
      if (format === 'bin') {
        const w = new BufferedWriter(io.stdout);
        if (isBinaryTerm(term)) writeFibcBase26(w, target.n, term.limbs, term.len);
        else writeFibcBigInt(w, target.n, term);
        w.flush();
      } else if (format === 'exp') {
        const line = isBinaryTerm(term)
          ? formatExpBase26(term.limbs, term.len, precision)
          : formatExpBigInt(term, precision);
        io.stdout.write(`${line}\n`, 'latin1');
      }
      if (time) io.stderr.write(durations.join(''));
      return 0;
    }

    const durations: string[] = [];
    if (target.kind === 'list-range') {
      if (format === 'none') {
        timed(durations, io, 'iterative', () => {
          streamFibRange(target.start, target.end, () => {});
        });
      } else if (format === 'bin') {
        const w = new BufferedWriter(io.stdout);
        timed(durations, io, 'iterative', () => {
          streamFibRange(target.start, target.end, (k, limbs, len, bitLen) => {
            writeFibcWords32(w, k, limbs, len, bitLen);
          });
        });
        w.flush();
      } else {
        const w = new BufferedWriter(io.stdout);
        timed(durations, io, 'iterative', () => {
          streamFibRange(target.start, target.end, (_k, limbs, len) => {
            w.writeAscii(formatExpWords32(limbs, len, precision));
            w.writeByte(0x0a);
          });
        });
        w.flush();
      }
    } else {
      const { indices } = target;
      if (format === 'none') {
        timed(durations, io, 'fast', () => {
          for (let i = 0; i < indices.length; i++) {
            const sink: BinarySink = {};
            io.fib(indices[i], 'fast', sink);
          }
        });
      } else if (format === 'bin') {
        const w = new BufferedWriter(io.stdout);
        timed(durations, io, 'fast', () => {
          for (let i = 0; i < indices.length; i++) {
            const n = indices[i];
            const sink: BinarySink = {};
            const val = io.fib(n, 'fast', sink);
            if (sink.limbs !== undefined) writeFibcBase26(w, n, sink.limbs, sink.len ?? sink.limbs.length);
            else writeFibcBigInt(w, n, val);
          }
        });
        w.flush();
      } else {
        const w = new BufferedWriter(io.stdout);
        timed(durations, io, 'fast', () => {
          for (let i = 0; i < indices.length; i++) {
            const n = indices[i];
            const sink: BinarySink = {};
            const val = io.fib(n, 'fast', sink);
            const line =
              sink.limbs !== undefined
                ? formatExpBase26(sink.limbs, sink.len ?? sink.limbs.length, precision)
                : formatExpBigInt(val, precision);
            w.writeAscii(line);
            w.writeByte(0x0a);
          }
        });
        w.flush();
      }
    }

    if (time) io.stderr.write(durations.join(''));
    return 0;
  } catch (e) {
    // Toute autre erreur est une défaillance : Node l'écrit avec sa pile et sort avec le code 1.
    if (!(e instanceof CliError)) throw e;
    io.stderr.write(`fib: ${e.message}\n`);
    return e.code;
  } finally {
    // Libère les workers NTT et SharedArrayBuffer sur tout chemin de sortie (succès, erreur ou EPIPE), sans charger worker_threads s'il est inactif.
    disposeNttPool();
  }
}

// Un Node sans import.meta.main (< 22.18, 23.x, 24.0 et 24.1) laisserait la CLI sans effet, en code 0 : échouer, en nommant la version.
if (import.meta.main === undefined) throw new Error('fib demande Node ^22.18 ou >=24.2 (import.meta.main est absent)');
// Point d'entrée seulement : importer ce module (un test) ne lance rien. Jamais process.exit(), qui tronquerait un tube.
if (import.meta.main) process.exitCode = run(process.argv.slice(2));
