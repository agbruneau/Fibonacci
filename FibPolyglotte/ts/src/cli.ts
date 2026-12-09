// CLI de Fib : analyse les arguments, calcule par la bibliothèque, écrit les termes sur stdout, les durées sur stderr.
// run(args, io) la joue dans le processus : les tests de garde (cli.test.ts) y substituent fib, l'horloge et les flux.
import { asciiTable, fib, fibList, type Algo, type DecimalSink } from './fib.ts';

// Ce que run() consomme. Un Io passé est complet; sans lui, run prend celui du processus.
export type Io = {
  readonly fib: (n: number, algo: Algo, out?: DecimalSink) => bigint;
  readonly clock: () => number;
  readonly stdout: { write(text: string, encoding: 'latin1'): unknown };
  readonly stderr: { write(text: string): unknown };
};

const USAGE = `usage: fib [--algo iterative|matrix|fast|all] [--time] N
       fib --list [--time] N
       fib --help
`;

export const MAX_TERM = 10_000_000_000;
const MAX_LIST = 10_000;

// Jusqu'à 64 Mio (dont --list 10000 et F(100M) = 20,9 Mo), écriture en un seul appel (PERF-TS-6).
// Au-delà (1B et 10B, où 2,09 Go dépasse MAX_STRING_LENGTH = 536 870 888), diffusion par tranches latin1 de 16 Mio.
export const SINGLE_WRITE_LIMIT = 64 * 1024 * 1024;
export const STREAM_CHUNK_LIMBS = 2_097_151; // 2 097 151 * 8 + 1 <= 16 Mio

const COMPARISON: readonly Algo[] = ['fast', 'iterative', 'matrix'];

// Code 2 : erreur d'usage. Code 3 : discordance entre algorithmes.
class CliError extends Error {
  readonly code: number;
  constructor(message: string, code = 2) {
    super(message);
    this.code = code;
  }
}

// L'argument fautif est cité, en ASCII.
const ascii = (s: string) => s.replace(/[^\x20-\x7e]/gu, '?');

type Options = { algos: Algo[]; list: boolean; time: boolean; n: number };
type DecimalTerm = { readonly limbs: Uint32Array; readonly len: number };
type ComputedTerm = bigint | DecimalTerm;
type OutputPayload =
  | { readonly kind: 'lines'; readonly lines: string[] }
  | { readonly kind: 'bigint'; readonly value: bigint }
  | { readonly kind: 'decimal'; readonly limbs: Uint32Array; readonly len: number };

// Applique la grammaire du PRD § 4.
function parse(args: readonly string[]): Options {
  let algos: Algo[] = [];
  let list = false;
  let time = false;
  const positional: string[] = [];
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === '--algo' || arg.startsWith('--algo=')) {
      // --algo X : X est l'argument suivant, quel qu'il soit; chaque occurrence doit être valide, la dernière gagne.
      const value: string | undefined = arg === '--algo' ? args[++i] : arg.slice('--algo='.length);
      if (value === undefined) throw new CliError('--algo demande une valeur');
      if (value === 'all') {
        algos = [...COMPARISON];
      } else {
        const algo = COMPARISON.find((a) => a === value);
        if (algo === undefined) throw new CliError(`algorithme inconnu : "${ascii(value)}"`);
        algos = [algo];
      }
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
  // Avant Number(), qui accepte « +5 », « 0x10 » et rend 0 pour « »; un indice géant donne Infinity, donc hors borne.
  if (!/^[0-9]+$/.test(positional[0])) throw new CliError('indice invalide : chiffres ASCII seulement');
  const n = Number(positional[0]);
  const bound = list ? MAX_LIST : MAX_TERM;
  if (n > bound) throw new CliError(`indice hors borne (${bound} au plus)`);
  return { algos: algos.length > 0 ? algos : ['fast'], list, time, n };
}

// Une ligne « <algo> <durée> ms » par calcul : le chronomètre ne couvre que le calcul, et le format ignore la locale.
// L'horloge s'appelle en méthode de l'Io, jamais détachée : un clock qui lit this (une horloge d'essai à état) fonctionne.
function timed<T>(durations: string[], io: Pick<Io, 'clock'>, name: Algo, calc: () => T): T {
  const start = io.clock();
  const result = calc();
  durations.push(`${name} ${(io.clock() - start).toFixed(3)} ms\n`);
  return result;
}

function isDecimalTerm(term: ComputedTerm): term is DecimalTerm {
  return typeof term === 'object' && term !== null && 'limbs' in term;
}

// Nombre de chiffres du limbe de poids fort (1..8), sans conversion en chaîne ni division.
function topLimbDigits(v: number): number {
  if (v < 10_000) return v < 100 ? (v < 10 ? 1 : 2) : v < 1_000 ? 3 : 4;
  return v < 1_000_000 ? (v < 100_000 ? 5 : 6) : v < 10_000_000 ? 7 : 8;
}

// Convertit un terme base 10^8 en chaîne décimale (uniquement pour comparaison mixte --algo all avec un BigInt <= 323M chiffres).
function decimalToString(limbs: Uint32Array, len: number): string {
  // Retire d'éventuels limbes de poids fort nuls afin de ne jamais produire de zéro de tête (X-4).
  while (len > 0 && limbs[len - 1] === 0) len--;
  if (len === 0) return '0';
  const table = asciiTable();
  const topDigits = topLimbDigits(limbs[len - 1]);
  const words = new Uint32Array(len * 2);
  const bytes = Buffer.from(words.buffer);
  let w = 0;
  for (let k = len - 1; k >= 0; k--) {
    const v = limbs[k];
    const hi = (v / 10_000) | 0; // sûr : v < 10^8 < 2^27
    words[w++] = table[hi];
    words[w++] = table[v - hi * 10_000];
  }
  return bytes.toString('latin1', 8 - topDigits, len * 8);
}

// Compare deux termes (BigInt ou limbes base 10^8) pour F3 sans jamais appeler toString() sur deux BigInt identiques (PERF-TS-8).
function termsEqual(a: ComputedTerm, b: ComputedTerm): boolean {
  if (a === b) return true;
  const aDec = isDecimalTerm(a);
  const bDec = isDecimalTerm(b);
  if (!aDec && !bDec) return false;
  if (aDec && bDec) {
    if (a.len !== b.len) return false;
    for (let i = 0; i < a.len; i++) if (a.limbs[i] !== b.limbs[i]) return false;
    return true;
  }
  const dec = aDec ? a : (b as DecimalTerm);
  const big = aDec ? (b as bigint) : (a as bigint);
  // Un BigInt V8 tient dans 2^30 bits (< 324M chiffres) : au-delà, l'égalité est impossible sans formater.
  if (dec.len * 8 > 324_000_000) return false;
  return decimalToString(dec.limbs, dec.len) === String(big);
}

/** Formate et écrit un terme base 10^8 sur stdout : un seul appel sous singleWriteLimit (64 Mio), sinon tranches latin1 de 16 Mio. */
export function writeDecimalLimbs(
  stdout: Io['stdout'],
  limbs: Uint32Array,
  len: number,
  singleWriteLimit = SINGLE_WRITE_LIMIT,
  chunkLimbs = STREAM_CHUNK_LIMBS,
): void {
  // Retire d'éventuels limbes de poids fort nuls afin de ne jamais émettre de zéro de tête (X-4).
  while (len > 0 && limbs[len - 1] === 0) len--;
  if (len === 0) {
    stdout.write('0\n', 'latin1');
    return;
  }
  const table = asciiTable();
  const topDigits = topLimbDigits(limbs[len - 1]);
  const totalBytes = topDigits + (len - 1) * 8 + 1;

  if (totalBytes <= singleWriteLimit) {
    // Un seul appel write() en latin1 (PERF-TS-6), encodé par paires de 4 chiffres via asciiTable() sans division BigInt.
    const words = new Uint32Array(len * 2 + 1);
    const bytes = Buffer.from(words.buffer);
    let w = 0;
    for (let k = len - 1; k >= 0; k--) {
      const v = limbs[k];
      const hi = (v / 10_000) | 0; // sûr : v < 10^8 < 2^27
      words[w++] = table[hi];
      words[w++] = table[v - hi * 10_000];
    }
    bytes[len * 8] = 0x0a;
    stdout.write(bytes.toString('latin1', 8 - topDigits, len * 8 + 1), 'latin1');
    return;
  }

  // Au-delà de 64 Mio (1B et 10B), un tampon réutilisable de 16 Mio évite MAX_STRING_LENGTH (536M car.) et borne la RAM I/O.
  const words = new Uint32Array(chunkLimbs * 2 + 1);
  const bytes = Buffer.from(words.buffer);
  let idx = len - 1;
  let isFirst = true;
  while (idx >= 0) {
    const count = Math.min(chunkLimbs, idx + 1);
    let w = 0;
    for (let j = 0; j < count; j++) {
      const v = limbs[idx - j];
      const hi = (v / 10_000) | 0;
      words[w++] = table[hi];
      words[w++] = table[v - hi * 10_000];
    }
    const start = isFirst ? 8 - topDigits : 0;
    isFirst = false;
    idx -= count;
    let end = count * 8;
    if (idx < 0) {
      bytes[end] = 0x0a;
      end++;
    }
    stdout.write(bytes.toString('latin1', start, end), 'latin1');
  }
}

// Rend le résultat à écrire et les lignes de durée; avec all, les trois algorithmes doivent concorder.
// Rien n'est écrit ici : une discordance (F3) laisse stdout vide et sans durée.
function compute({ algos, list, n }: Options, io: Pick<Io, 'fib' | 'clock'>): { payload: OutputPayload; durations: string[] } {
  const durations: string[] = [];
  // fibList rend déjà le texte décimal : la durée mesurée le comprend.
  if (list) return { payload: { kind: 'lines', lines: timed(durations, io, 'iterative', () => fibList(n)) }, durations };
  const terms: ComputedTerm[] = algos.map((algo) => {
    const sink: DecimalSink = {};
    const big = timed(durations, io, algo, () => io.fib(n, algo, sink));
    if (sink.limbs !== undefined) {
      let len = sink.len ?? sink.limbs.length;
      // Normalise la longueur utile dès la capture pour que termsEqual compare exactement deux DecimalTerm.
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
  const first = terms[0];
  if (isDecimalTerm(first)) return { payload: { kind: 'decimal', limbs: first.limbs, len: first.len }, durations };
  return { payload: { kind: 'bigint', value: first }, durations };
}

// Origine de l'horloge : une durée relative reste exacte, alors que Number() d'un compteur brut perd la nanoseconde dès 2^53 ns (104 jours).
const ORIGIN = process.hrtime.bigint();

// L'Io du processus. Accesseurs paresseux : le chemin d'erreur n'ouvre pas process.stdout (0,25 ms mesuré à l'étape 10; 0,09 ms sous Linux).
const processIo: Io = {
  fib,
  // process.hrtime plutôt que performance, dont le premier accès charge jusqu'à 11 modules, même sans --time : −1,8 à −2,6 ms au démarrage (ADR-0004, #21; Node 22.22).
  clock: () => Number(process.hrtime.bigint() - ORIGIN) / 1e6,
  get stdout() {
    return process.stdout;
  },
  get stderr() {
    return process.stderr;
  },
};

// Joue la CLI pour ces arguments et rend son code (0, 2 ou 3). Elle n'écrit que par io : jamais de process.argv ni de process.exitCode.
// Sous 64 Mio, chaque flux reçoit au plus un appel; rien n'est écrit avant la fin du calcul et de la comparaison.
export function run(args: readonly string[], io: Io = processIo): number {
  // L'aide l'emporte sur tout le reste, y compris à la place de la valeur de --algo.
  if (args.includes('--help') || args.includes('-h')) {
    io.stdout.write(USAGE, 'latin1');
    return 0;
  }
  try {
    const options = parse(args);
    const { payload, durations } = compute(options, io);
    if (payload.kind === 'lines') {
      // Un seul appel (PERF-TS-6); la copie ajoute la ligne vide du \n final (join puis + '\n' : 5 ms de plus pour 10 Mo, mesuré).
      // latin1 : la sortie est ASCII, et ce codage s'écrit un peu plus vite que l'UTF-8 (environ 2 % du temps total).
      io.stdout.write([...payload.lines, ''].join('\n'), 'latin1');
    } else if (payload.kind === 'bigint') {
      // Conversion décimale hors chronomètre (F6, PERF-TS-8) et un seul appel write() sans tableau intermédiaire.
      io.stdout.write(`${String(payload.value)}\n`, 'latin1');
    } else {
      writeDecimalLimbs(io.stdout, payload.limbs, payload.len);
    }
    if (options.time) io.stderr.write(durations.join(''));
    return 0;
  } catch (e) {
    // Toute autre erreur est une défaillance : Node l'écrit avec sa pile et sort avec le code 1.
    if (!(e instanceof CliError)) throw e;
    io.stderr.write(`fib: ${e.message}\n`);
    return e.code;
  }
}

// Un Node sans import.meta.main (< 22.18, 23.x, 24.0 et 24.1) laisserait la CLI sans effet, en code 0 : échouer, en nommant la version.
if (import.meta.main === undefined) throw new Error('fib demande Node ^22.18 ou >=24.2 (import.meta.main est absent)');
// Point d'entrée seulement : importer ce module (un test) ne lance rien. Jamais process.exit(), qui tronquerait un tube.
if (import.meta.main) process.exitCode = run(process.argv.slice(2));
