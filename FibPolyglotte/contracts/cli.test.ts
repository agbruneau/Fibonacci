// Test de contrat : vérifie l'oracle binaire « FIBC » v1, puis joue les cas CLI (binaire « FIBC » v1 + `--exp` O(1) + listes streaming) sur chaque implémentation.
// Usage : node contracts/cli.test.ts [go|rust|ts|py …]
import { before, describe, test } from 'node:test';
import assert from 'node:assert/strict';
import cp, { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { EventEmitter } from 'node:events';
import fs, { existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, symlinkSync, writeFileSync } from 'node:fs';
import { syncBuiltinESMExports } from 'node:module';
import { tmpdir } from 'node:os';
import { dirname, join, relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { abPairs, abRound, main, measure, pair, paired, parseArgs, rounds } from './bench.ts';
import { CERTIFIED_MAX_N, checkParity, evaluateRun, fibMod, MOD_PRIMES, parseArgs as parseScaleArgs, selectIdsForTarget, StreamVerifier, TARGETS, type ScaleTarget } from './echelle.ts';
import { build, closeStderr, command, extract, IDS, launch, launchStream, present, resolve, ROOT, type LaunchOptions } from './lancement.ts';
import { CHECKS, decodeFibcAll, decodeFibcFrame, encodeFibc, FIBC_HEADER_SIZE, FIBC_MAGIC, FIBC_MAX_BITLEN, FIBC_VERSION, frames, rawFrames, terms } from './oracle.ts';

const USAGE = `usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
`;

// 'erreur' : code 2, stdout vide, une seule ligne `fib: …`. Sinon code 0 : `out` exact (latin1/binaire ou texte) et/ou `check`, `times` = algos chronométrés.
type Want =
  | 'erreur'
  | {
      out?: string | (() => string);
      check?: (out: string) => void;
      times?: string[];
      asciiOut?: boolean; // true pour texte (--help, --exp, --format none); false (défaut) pour flux binaire FIBC v1
    };
type Case = [id: string, title: string, args: string[], want: Want, env?: LaunchOptions['env']];

// term et list sont paresseux : un oracle absent ne fait échouer que les cas qui en tirent leur attendu (catalogue § 3).
const term = (k: number) => () => rawFrames()[k].toString('latin1');
const list = (n: number) => () => Buffer.concat(rawFrames().slice(0, n + 1)).toString('latin1');
const listRange = (a: number, b: number) => () => Buffer.concat(rawFrames().slice(a, b + 1)).toString('latin1');
const listIndices = (xs: readonly number[]) => () => Buffer.concat(xs.map((i) => rawFrames()[i])).toString('latin1');

type Run = ReturnType<typeof launch>;

const ASCII = /^[\n\x20-\x7e]*$/;
const assertAsciiErr = (r: Run) => assert.ok(ASCII.test(r.err), 'X-4 : stderr non ASCII, ou avec \\r ou ESC');
const assertAsciiOut = (r: Run) => assert.ok(ASCII.test(r.out), 'X-4 : stdout texte non ASCII, ou avec \\r ou ESC');

// Assertions communes X-1 à X-4.
function verify(r: Run, want: Want): void {
  const ctx = `code ${r.code}, stderr ${JSON.stringify(r.err.slice(0, 200))}`;
  if (want === 'erreur') {
    assert.equal(r.code, 2, `X-1 : ${ctx}`);
    assert.match(r.err, /^fib: [^\n]*\n$/, 'X-3 : une seule ligne « fib: … »');
    assert.equal(r.out, '', 'X-2 : stdout vide');
    assertAsciiErr(r);
    return;
  }
  assert.equal(r.code, 0, `X-1 : ${ctx}`);
  const got = r.err.split('\n');
  assert.equal(got.pop(), '', `X-3 : stderr se termine par \\n (${ctx})`);
  got.forEach((l) => assert.match(l, /^(fast|iterative|matrix) [0-9]+\.[0-9]{3} ms$/, 'X-3 : ligne de durée'));
  assert.deepEqual(got.map((l) => l.split(' ')[0]), want.times ?? [], 'X-3 : algorithmes chronométrés');
  assertAsciiErr(r);
  if (want.asciiOut) assertAsciiOut(r);
  const exact = typeof want.out === 'function' ? want.out() : want.out;
  if (exact !== undefined) assert.equal(r.out, exact, 'X-2');
  want.check?.(r.out);
}

// Vérifie une trame binaire « FIBC » v1 à grande échelle (100K, 1M, 10M) via StreamVerifier (zéro base 10).
function checkLargeFibc(out: string, expectedN: number, expectedBitlen: bigint, expectedLow64: bigint): void {
  const buf = Buffer.from(out, 'latin1');
  const verifier = new StreamVerifier();
  verifier.update(buf);
  const summary = verifier.finish();
  assert.equal(summary.formatError, undefined, `trame FIBC invalide : ${summary.formatError}`);
  assert.equal(summary.n, BigInt(expectedN), 'indice en-tête FIBC');
  assert.equal(summary.bitlen, expectedBitlen, 'bitlen en-tête FIBC');
  assert.equal(summary.low64, expectedLow64, 'low64 = F(n) mod 2^64');
  assert.equal(summary.rF2000, 0n, 'non divisible par F(2000)');
  assert.equal(summary.rMod1, fibMod(expectedN, MOD_PRIMES[0]), `mod ${MOD_PRIMES[0]}`);
  assert.equal(summary.rMod2, fibMod(expectedN, MOD_PRIMES[1]), `mod ${MOD_PRIMES[1]}`);
}

const T: Case[] = [
  ['CLI-T01', '10 écrit F(10) en FIBC v1', ['10'], { out: term(10) }],
  ['CLI-T02', '0 écrit F(0) en FIBC v1 (bitlen 0)', ['0'], { out: term(0) }],
  ['CLI-T03', '1 écrit F(1) en FIBC v1', ['1'], { out: term(1) }],
  ['CLI-T04', '2 écrit F(2) en FIBC v1', ['2'], { out: term(2) }],
  ['CLI-T05', '92 écrit F(92), dernier terme d’un int64', ['92'], { out: term(92) }],
  ['CLI-T06', '93 écrit F(93), dernier terme d’un uint64', ['93'], { out: term(93) }],
  ['CLI-T07', '94 écrit F(94), au-delà d’un uint64', ['94'], { out: term(94) }],
  ['CLI-T08', '1000 écrit F(1000)', ['1000'], { out: term(1000) }],
  ['CLI-T09', '2000 écrit F(2000)', ['2000'], { out: term(2000) }],
  ['CLI-T10', 'des zéros de tête sont permis : 007 vaut 7', ['007'], { out: term(7) }],
  ['CLI-T11', 'de nombreux zéros de tête : …010 vaut 10', ['00000000000000000000000000010'], { out: term(10) }],
  ['CLI-T12', '100000 écrit une trame FIBC v1 exacte (69 424 bits, low64, divisible par F(2000), mod primes)', ['100000'], {
    check: (out) => checkLargeFibc(out, 100_000, 69_424n, 0x2639500434164a7bn),
  }],
  ['CLI-T13', '1000000 écrit une trame FIBC v1 exacte (694 241 bits, low64, divisible par F(2000), mod primes)', ['1000000'], {
    check: (out) => checkLargeFibc(out, 1_000_000, 694_241n, 0xc506ab88705714bbn),
  }],
  ['CLI-T14', '5 000 zéros de tête, puis 5, valent 5', ['0'.repeat(5000) + '5'], { out: term(5) }],
  ['CLI-T15', '10000000 écrit une trame FIBC v1 exacte (6 942 418 bits, low64, divisible par F(2000), mod primes)', ['10000000'], {
    check: (out) => checkLargeFibc(out, 10_000_000, 6_942_418n, 0x8b7158eda9a60b3bn),
  }],
];

const I: Case[] = [
  ['CLI-I01', 'aucun argument : indice absent', [], 'erreur'],
  ['CLI-I02', 'un argument vide est refusé', [''], 'erreur'],
  ['CLI-I03', 'abc n’est pas un nombre', ['abc'], 'erreur'],
  ['CLI-I04', 'un décimal est refusé', ['1.5'], 'erreur'],
  ['CLI-I05', 'un signe + est refusé', ['+5'], 'erreur'],
  ['CLI-I06', 'un soulignement est refusé', ['1_000'], 'erreur'],
  ['CLI-I07', 'un hexadécimal est refusé', ['0x10'], 'erreur'],
  ['CLI-I08', 'une espace de tête est refusée', [' 5'], 'erreur'],
  ['CLI-I09', 'une espace de queue est refusée', ['5 '], 'erreur'],
  ['CLI-I10', 'un chiffre non ASCII est refusé', ['٣'], 'erreur'],
  ['CLI-I11', '-1 est une option inconnue', ['-1'], 'erreur'],
  ['CLI-I12', '10000000001 dépasse la borne d’un terme', ['10000000001'], 'erreur'],
  ['CLI-I13', 'la borne s’applique malgré les zéros de tête', ['0000000000000000000010000000001'], 'erreur'],
  ['CLI-I14', 'un indice trop grand pour un entier natif est une erreur, pas une panique', ['99999999999999999999'], 'erreur'],
  ['CLI-I15', 'deux indices sont refusés', ['5', '6'], 'erreur'],
  ['CLI-I16', 'un saut de ligne après l’indice est refusé', ['5\n'], 'erreur'],
  ['CLI-I17', 'une espace entre deux nombres, dans un seul argument, est refusée', ['5 6'], 'erreur'],
  ['CLI-I18', 'une plage A..B sans --list est refusée', ['1..5'], 'erreur'],
  ['CLI-I19', 'une liste n1,n2 sans --list est refusée', ['1,2,3'], 'erreur'],
];

const A: Case[] = [
  ['CLI-A01', '--algo iterative écrit F(2000)', ['--algo', 'iterative', '2000'], { out: term(2000) }],
  ['CLI-A02', '--algo matrix écrit F(2000)', ['--algo', 'matrix', '2000'], { out: term(2000) }],
  ['CLI-A03', '--algo fast écrit F(2000)', ['--algo', 'fast', '2000'], { out: term(2000) }],
  ['CLI-A04', '--algo all écrit F(2000) une seule fois', ['--algo', 'all', '2000'], { out: term(2000) }],
  ['CLI-A05', '--algo all 0 écrit F(0)', ['--algo', 'all', '0'], { out: term(0) }],
  ['CLI-A06', '--algo=matrix équivaut à --algo matrix', ['--algo=matrix', '2000'], { out: term(2000) }],
  ['CLI-A07', 'l’option peut suivre l’indice', ['2000', '--algo', 'matrix'], { out: term(2000) }],
  ['CLI-A08', 'répéter --algo est accepté', ['--algo', 'fast', '--algo', 'matrix', '2000'], { out: term(2000) }],
  ['CLI-A09', '--algo sans valeur est refusé', ['--algo'], 'erreur'],
  ['CLI-A10', '--algo= avec une valeur vide est refusé', ['--algo=', '5'], 'erreur'],
  ['CLI-A11', 'un algorithme inconnu est refusé', ['--algo', 'bogus', '5'], 'erreur'],
  ['CLI-A12', 'le nom de l’algorithme est sensible à la casse', ['--algo', 'FAST', '5'], 'erreur'],
  ['CLI-A13', '--algo 5 prend 5 pour valeur, et l’indice manque', ['--algo', '5'], 'erreur'],
  ['CLI-A14', 'le nom de l’option est sensible à la casse', ['--Algo', 'fast', '5'], 'erreur'],
  ['CLI-A15', '--algo --list 5 prend --list pour valeur', ['--algo', '--list', '5'], 'erreur'],
  ['CLI-A16', 'chaque occurrence de --algo doit être valide, même si une valide suit', ['--algo', 'bogus', '--algo', 'fast', '5'], 'erreur'],
  ['CLI-A17', '--algo avec une valeur vide (forme séparée) est refusé', ['--algo', '', '5'], 'erreur'],
  ['CLI-A18', 'un saut de ligne dans un argument ne produit pas deux lignes', ['--algo', 'x\ny', '5'], 'erreur'],
  ['CLI-A19', 'la casse compte à chaque occurrence de --algo, même si une valide suit', ['--algo', 'FAST', '--algo', 'fast', '5'], 'erreur'],
  ['CLI-A20', 'une valeur non ASCII de --algo : la ligne d’erreur reste en ASCII', ['--algo', 'fäst', '5'], 'erreur'],
];

// Vérifie un flux concaténé de 10 001 trames « FIBC » v1 (CLI-L06 et CLI-L16).
const checkList10000 = (out: string) => {
  const buf = Buffer.from(out, 'latin1');
  const decoded = decodeFibcAll(buf);
  assert.equal(decoded.length, 10001, '10 001 trames FIBC attendues');
  const oracleRaw = rawFrames();
  for (let i = 0; i <= 2000; i++) {
    assert.equal(decoded[i].n, BigInt(i), `indice trame ${i}`);
    assert.ok(decoded[i].raw.equals(oracleRaw[i]), `trame FIBC différente de l’oracle à n=${i}`);
  }
  let prev2 = decoded[0].value;
  let prev1 = decoded[1].value;
  for (let i = 2; i < decoded.length; i++) {
    assert.equal(decoded[i].n, BigInt(i), `indice trame ${i}`);
    const cur = decoded[i].value;
    assert.equal(cur, prev1 + prev2, `récurrence binaire à n=${i}`);
    prev2 = prev1;
    prev1 = cur;
  }
  assert.equal(decoded[10000].bitlen, 6942n, 'bitlen de F(10000)');
};

const L: Case[] = [
  ['CLI-L01', '--list 0 écrit seulement F(0) en FIBC v1', ['--list', '0'], { out: list(0) }],
  ['CLI-L02', '--list 1 écrit F(0) et F(1) en FIBC v1', ['--list', '1'], { out: list(1) }],
  ['CLI-L03', '--list 2 écrit trois trames FIBC v1', ['--list', '2'], { out: list(2) }],
  ['CLI-L04', '--list 20 écrit les 21 premiers termes en FIBC v1', ['--list', '20'], { out: list(20) }],
  ['CLI-L05', '--list 2000 écrit les 2 001 trames de l’oracle', ['--list', '2000'], { out: list(2000) }],
  ['CLI-L06', '--list 10000 écrit 10 001 trames FIBC cohérentes avec l’oracle et la récurrence binaire', ['--list', '10000'], { check: checkList10000 }],
  ['CLI-L07', 'le drapeau peut suivre l’indice', ['5', '--list'], { out: list(5) }],
  ['CLI-L08', 'répéter --list ne change rien', ['--list', '--list', '3'], { out: list(3) }],
  ['CLI-L09', '100001 dépasse la borne d’une liste', ['--list', '100001'], 'erreur'],
  ['CLI-L10', '--list et --algo s’excluent', ['--list', '--algo', 'fast', '5'], 'erreur'],
  ['CLI-L11', '--algo et --list s’excluent dans l’autre ordre', ['--algo', 'fast', '--list', '5'], 'erreur'],
  ['CLI-L12', '--list et --algo all s’excluent', ['--list', '--algo', 'all', '5'], 'erreur'],
  ['CLI-L13', '--list sans indice est refusé', ['--list'], 'erreur'],
  ['CLI-L14', '--list=5 est refusé : un drapeau ne prend pas de valeur', ['--list=5'], 'erreur'],
  ['CLI-L15', 'la borne d’une liste s’applique malgré les zéros de tête', ['--list', '000100001'], 'erreur'],
  ['CLI-L16', 'des zéros de tête sont permis pour une liste : 010000 vaut 10000', ['--list', '010000'], { check: checkList10000 }],
  ['CLI-L17', '--list A..B écrit la plage contiguë F(10)..F(20) en FIBC v1', ['--list', '10..20'], { out: listRange(10, 20) }],
  ['CLI-L18', '--list A..B avec A > 0 (1000..1005) démarre par fast doubling', ['--list', '1000..1005'], { out: listRange(1000, 1005) }],
  ['CLI-L19', '--list A..A écrit un seul terme', ['--list', '93..93'], { out: term(93) }],
  ['CLI-L20', '--list n1,n2,... écrit une liste arbitraire en FIBC v1', ['--list', '0,1,10,93,94,1000'], { out: listIndices([0, 1, 10, 93, 94, 1000]) }],
  ['CLI-L21', '--list A..B inversé (20..10) est refusé', ['--list', '20..10'], 'erreur'],
  ['CLI-L22', '--list A..B dépassant 100 000 termes d’écart est refusé', ['--list', '0..100001'], 'erreur'],
  ['CLI-L23', '--list n1,,n2 avec entrée vide est refusé', ['--list', '1,,2'], 'erreur'],
  ['CLI-L24', '--list avec virgule finale (1,) est refusé', ['--list', '1,'], 'erreur'],
];

const E: Case[] = [
  ['CLI-E01', '--exp 0 écrit 0', ['--exp', '0'], { out: '0\n', asciiOut: true }],
  ['CLI-E02', '--exp 1 écrit 1.000000e+00', ['--exp', '1'], { out: '1.000000e+00\n', asciiOut: true }],
  ['CLI-E03', '--exp 10 écrit 5.500000e+01', ['--exp', '10'], { out: '5.500000e+01\n', asciiOut: true }],
  ['CLI-E04', '--exp 93 (64 bits) écrit 1.220016e+19', ['--exp', '93'], { out: '1.220016e+19\n', asciiOut: true }],
  ['CLI-E05', '--exp 94 (65 bits) écrit 1.974027e+19', ['--exp', '94'], { out: '1.974027e+19\n', asciiOut: true }],
  ['CLI-E06', '--exp 185 (128 bits) écrit 2.056972e+38', ['--exp', '185'], { out: '2.056972e+38\n', asciiOut: true }],
  ['CLI-E07', '--exp 1000 écrit 4.346656e+208', ['--exp', '1000'], { out: '4.346656e+208\n', asciiOut: true }],
  ['CLI-E08', '--exp 10000 écrit 3.364476e+2089', ['--exp', '10000'], { out: '3.364476e+2089\n', asciiOut: true }],
  ['CLI-E09', '--exp 1000000 écrit 1.953282e+208987', ['--exp', '1000000'], { out: '1.953282e+208987\n', asciiOut: true }],
  ['CLI-E10', '--exp --precision 1 sur F(10)=55 applique half-to-even (6e+01)', ['--exp', '--precision', '1', '10'], { out: '6e+01\n', asciiOut: true }],
  ['CLI-E11', '--exp --precision 1 sur F(16)=987 reporte vers 1e+03', ['--exp', '--precision=1', '16'], { out: '1e+03\n', asciiOut: true }],
  ['CLI-E12', '--exp --precision 17 sur F(10000) donne 17 chiffres significatifs exacts', ['--exp', '--precision', '17', '10000'], { out: '3.3644764876431783e+2089\n', asciiOut: true }],
  ['CLI-E13', '--format exp équivaut à --exp', ['--format', 'exp', '10'], { out: '5.500000e+01\n', asciiOut: true }],
  ['CLI-E14', '--format=bin après --exp : le dernier format gagne', ['--exp', '--format=bin', '10'], { out: term(10) }],
  ['CLI-E15', '--format none n’écrit aucun octet sur stdout', ['--format', 'none', '100'], { out: '', asciiOut: true }],
  ['CLI-E16', '--list --exp 0..3 écrit une ligne exponentielle par terme', ['--list', '--exp', '3'], {
    out: '0\n1.000000e+00\n1.000000e+00\n2.000000e+00\n',
    asciiOut: true,
  }],
  ['CLI-E17', '--list --exp n1,n2,... écrit les lignes dans l’ordre demandé', ['--list', '--exp', '0,10,16,93'], {
    out: '0\n5.500000e+01\n9.870000e+02\n1.220016e+19\n',
    asciiOut: true,
  }],
  ['CLI-E18', '--precision 0 est refusé', ['--exp', '--precision', '0', '10'], 'erreur'],
  ['CLI-E19', '--precision 35 est refusé', ['--exp', '--precision', '35', '10'], 'erreur'],
  ['CLI-E20', '--format inconnu est refusé', ['--format', 'dec', '10'], 'erreur'],
  ['CLI-E21', '--exp=1 est refusé : un drapeau ne prend pas de valeur', ['--exp=1', '10'], 'erreur'],
  ['CLI-E22', '--list A..B --format none --time n’écrit rien sur stdout et chronomètre iterative', ['--list', '0..10', '--format', 'none', '--time'], {
    out: '',
    times: ['iterative'],
    asciiOut: true,
  }],
  ['CLI-E23', '--list n1,n2,... --format none --time n’écrit rien sur stdout et chronomètre fast', ['--list', '1,5,10', '--format', 'none', '--time'], {
    out: '',
    times: ['fast'],
    asciiOut: true,
  }],
];

const D: Case[] = [
  ['CLI-D01', '--time écrit la durée de fast sur stderr', ['--time', '50'], { out: term(50), times: ['fast'] }],
  ['CLI-D02', '--time avec --algo all chronomètre fast, iterative puis matrix', ['--time', '--algo', 'all', '50'], { out: term(50), times: ['fast', 'iterative', 'matrix'] }],
  ['CLI-D03', '--time avec --algo matrix chronomètre matrix', ['--time', '--algo', 'matrix', '50'], { out: term(50), times: ['matrix'] }],
  ['CLI-D04', 'la dernière occurrence de --algo gagne', ['--time', '--algo', 'fast', '--algo', 'matrix', '50'], { out: term(50), times: ['matrix'] }],
  ['CLI-D05', 'la dernière occurrence de --algo gagne aussi sur all', ['--algo', 'all', '--algo', 'iterative', '--time', '50'], { out: term(50), times: ['iterative'] }],
  ['CLI-D06', '--time avec --list chronomètre iterative', ['--time', '--list', '5'], { out: list(5), times: ['iterative'] }],
  ['CLI-D07', '--time peut suivre l’indice', ['50', '--time'], { out: term(50), times: ['fast'] }],
  ['CLI-D08', 'répéter --time ne donne qu’une ligne', ['--time', '--time', '50'], { out: term(50), times: ['fast'] }],
  ['CLI-D09', '--time sans indice est refusé', ['--time'], 'erreur'],
  ['CLI-D10', '--time=1 est refusé : un drapeau ne prend pas de valeur', ['--time=1', '5'], 'erreur'],
  ['CLI-D11', 'un indice invalide ne laisse aucune ligne de durée', ['--time', 'abc'], 'erreur'],
  ['CLI-D12', '--time avec --list n1,n2,... chronomètre fast', ['--time', '--list', '0,10,50'], { out: listIndices([0, 10, 50]), times: ['fast'] }],
];

const H: Case[] = [
  ['CLI-H01', '--help écrit l’usage sur stdout, code 0', ['--help'], { out: USAGE, asciiOut: true }],
  ['CLI-H02', '-h écrit l’usage', ['-h'], { out: USAGE, asciiOut: true }],
  ['CLI-H03', 'l’aide l’emporte sur une option inconnue', ['--help', '--bogus'], { out: USAGE, asciiOut: true }],
  ['CLI-H04', 'l’aide l’emporte où qu’elle soit', ['5', '-h'], { out: USAGE, asciiOut: true }],
  ['CLI-H05', 'l’aide l’emporte à la place de la valeur de --algo', ['--algo', '--help'], { out: USAGE, asciiOut: true }],
  ['CLI-H06', 'l’aide l’emporte sur une borne dépassée', ['--list', '100001', '--help'], { out: USAGE, asciiOut: true }],
  ['CLI-H07', 'répéter --help écrit l’usage une fois', ['--help', '--help'], { out: USAGE, asciiOut: true }],
  ['CLI-H08', '-help est une option inconnue', ['-help'], 'erreur'],
  ['CLI-H09', '--HELP est refusé : le nom de l’option est sensible à la casse', ['--HELP'], 'erreur'],
  ['CLI-H10', '--algo=--help n’est pas l’aide', ['--algo=--help', '5'], 'erreur'],
  ['CLI-H11', 'l’aide l’emporte sur un indice invalide', ['abc', '--help'], { out: USAGE, asciiOut: true }],
];

const U: Case[] = [
  ['CLI-U01', 'une option longue inconnue est refusée', ['--bogus', '5'], 'erreur'],
  ['CLI-U02', 'un tiret seul est une option inconnue', ['-', '5'], 'erreur'],
  ['CLI-U03', 'un double tiret est une option inconnue, pas une fin des options', ['--', '5'], 'erreur'],
  ['CLI-U04', 'option non ASCII : la ligne d’erreur reste en ASCII', ['--bogüs', '5'], 'erreur'],
  ['CLI-U05', 'plusieurs caractères non ASCII dans une option : la ligne d’erreur reste en ASCII', ['--bögüs', '5'], 'erreur'],
  ['CLI-U06', 'deux fautes ne produisent qu’une seule ligne fib:', ['--bogus', 'abc'], 'erreur'],
];

const V: Case[] = [
  ['CLI-V01', 'la locale ne change pas le point décimal des durées', ['--time', '50'], { out: term(50), times: ['fast'] },
    { LANG: 'fr_CA.UTF-8', LC_ALL: 'fr_CA.UTF-8', LC_NUMERIC: 'fr_CA.UTF-8' }],
  ['CLI-V03', 'PYTHONIOENCODING ne change pas les octets écrits', ['--time', '50'], { out: term(50), times: ['fast'] }, { PYTHONIOENCODING: 'utf-16' }],
];

const V02 = (impl: string) => {
  const env = { FORCE_COLOR: '1', CLICOLOR_FORCE: '1', PYTHON_COLORS: '1', NO_COLOR: undefined };
  verify(launch(impl, ['--bogus', '5'], { env }), 'erreur');
  verify(launch(impl, ['--help'], { env }), { out: USAGE, asciiOut: true });
  verify(launch(impl, ['--exp', '10'], { env }), { out: '5.500000e+01\n', asciiOut: true });
};

const noShell = process.platform === 'win32' && 'Windows : ni Node ni le contrat ne lancent un processus sans stderr';
const noGit = spawnSync('git', ['--version']).status !== 0 && 'git est introuvable : HAR-8 extrait une révision pour de vrai';

const V04 = (impl: string) => {
  const runs: [args: string[], code: number, out: () => string][] = [
    [['--bogus', '5'], 2, () => ''],
    [['--time', '50'], 0, term(50)],
    [['10'], 0, term(10)],
  ];
  for (const [args, code, out] of runs) {
    const r = launch(impl, args, { stderrClosed: true });
    assert.equal(r.err, '', `le fd 2 n'est pas fermé : fib ${args.join(' ')}, stderr ${JSON.stringify(r.err.slice(0, 200))}`);
    assert.equal(r.code, code, `X-1 : fib ${args.join(' ')}, code ${r.code}`);
    assert.equal(r.out, out(), `X-2 : fib ${args.join(' ')}`);
  }
};

const CASES: Case[] = [...T, ...I, ...A, ...L, ...E, ...D, ...H, ...U, ...V];

describe('oracle', () => {
  for (const [id, title, check] of CHECKS) test(`${id} : ${title}`, () => check(frames()));
});

describe('harnais', () => {
  test('CLI-V04 : le harnais ferme le fd 2', { skip: noShell }, () => {
    const [shell, shellArgs] = closeStderr(['/bin/sh', '-c', 'echo x >&2; echo $?']);
    const probe = spawnSync(shell, shellArgs, { encoding: 'latin1' });
    assert.ifError(probe.error);
    assert.match(probe.stdout, /^[1-9][0-9]*\n$/, 'le harnais ne ferme pas le fd 2');
  });

  type Call = { file: string; args: readonly string[]; options: { cwd?: string; env?: NodeJS.ProcessEnv; maxBuffer?: number } };
  type Reply = { stdout: string; stderr: string; status: number | null; error?: Error };
  const spy = (f: () => unknown, reply?: (call: Call) => Partial<Reply>): Call[] => {
    const real = cp.spawnSync;
    const calls: Call[] = [];
    const fake = (file: string, args: readonly string[], options: Call['options']) => {
      const call = { file, args, options };
      calls.push(call);
      return { pid: 0, output: [], stdout: 'FIBC', stderr: 'fast 0.010 ms\n', status: 0, signal: null, ...reply?.(call) };
    };
    Object.assign(cp, { spawnSync: fake });
    syncBuiltinESMExports();
    try {
      f();
    } finally {
      Object.assign(cp, { spawnSync: real });
      syncBuiltinESMExports();
    }
    return calls;
  };

  test('HAR-1 : le banc lance la commande de chaque CLI, suivie de --time et des arguments, sans enveloppeur', () => {
    for (const id of present()) {
      const bench = spy(() => measure(id, ['10']));
      assert.equal(bench.length, 1, `${id} : une mesure, un lancement`);
      assert.deepEqual([bench[0].file, ...bench[0].args], [...command(id), '--time', '10'], `${id} : le banc ne lance pas la commande de l'implémentation`);
      assert.deepEqual(bench, spy(() => launch(id, ['--time', '10'])), `${id} : le banc ne lance pas l'appel du contrat`);
    }
  });

  test('HAR-2 : l’env d’un cas s’ajoute à celui du processus, et undefined retire la variable', () => {
    const avant = process.env.FIB_RETIREE;
    process.env.FIB_RETIREE = 'r';
    try {
      const [{ options }] = spy(() => launch('py', ['10'], { env: { FIB_SONDE: 'x', FIB_RETIREE: undefined } }));
      assert.equal(options.env?.FIB_SONDE, 'x', 'l’env du cas ne parvient pas au fils');
      assert.equal(options.env?.FIB_RETIREE, undefined, 'une variable mise à undefined reste dans l’env du fils');
      for (const k of Object.keys(process.env)) if (k !== 'FIB_RETIREE') assert.equal(options.env?.[k], process.env[k], `${k} n’est pas hérité`);
    } finally {
      if (avant === undefined) delete process.env.FIB_RETIREE;
      else process.env.FIB_RETIREE = avant;
    }
  });

  test('HAR-3 : chaque identifiant lance sa propre commande', () => {
    const cmds = IDS.map((id) => spy(() => launch(id, ['10'])).map((c) => [c.file, ...c.args].join(' ')).join());
    assert.equal(new Set(cmds).size, IDS.length, `commandes confondues : ${cmds.join(' | ')}`);
  });

  test('HAR-4 : --runs demande un entier d’au moins 1', () => {
    for (const mauvais of [[], [''], ['0'], ['-1'], ['2.5'], ['1e3'], ['0x10'], [' 3'], ['abc'], ['go'], ['9007199254740993'], ['99999999999999999999']]) {
      assert.throws(() => parseArgs(['py', '--runs', ...mauvais]), /--runs demande un entier/, `--runs ${JSON.stringify(mauvais)} accepté`);
    }
    assert.deepEqual(parseArgs([]), { runs: 11, ids: [] });
    assert.deepEqual(parseArgs(['py', '--runs', '3', 'go']), { runs: 3, ids: ['py', 'go'] });
    assert.deepEqual(parseArgs(['--runs', '1']), { runs: 1, ids: [] });
    const banc = fileURLToPath(new URL('./bench.ts', import.meta.url));
    const r = spawnSync(process.execPath, [banc, 'py', '--runs', '0'], { encoding: 'utf8' });
    assert.ifError(r.error);
    assert.equal(r.status, 2, `code ${r.status}, stderr ${r.stderr.slice(0, 200)}`);
    assert.equal(r.stdout, '', 'une erreur d’usage n’écrit rien sur stdout');
    assert.match(r.stderr, /^bench: --runs demande un entier d’au moins 1 \(reçu : "0"\)\nusage : /);
  });

  test('HAR-5 : l’A/B apparié alterne l’ordre, rend la médiane des différences B − A, et lance A depuis la révision, B depuis le dépôt', () => {
    const ordre: string[] = [];
    for (let i = 0; i < 4; i++) pair(i, () => ordre.push(`A${i}`), () => ordre.push(`B${i}`));
    assert.deepEqual(ordre, ['A0', 'B0', 'B1', 'A1', 'A2', 'B2', 'B3', 'A3'], 'l’ordre ne s’alterne pas');
    assert.deepEqual(pair(1, () => 'a', () => 'b'), ['a', 'b'], 'pair ne rend pas [A, B] à un tour impair');

    assert.deepEqual(paired([[10, 9.5], [50, 49.5], [12, 11.5], [48, 47.5], [30, 31]]), { a: 30, b: 31, d: -0.5, faster: 4 });
    assert.equal(paired([[5, 5], [7, 6]]).faster, 1, 'une paire à égalité compte comme un gain de B');
    assert.deepEqual(paired([[10, 12], [20, 26], [30, 38], [40, 52]]), { a: 25, b: 32, d: 7, faster: 0 }, 'la médiane d’un nombre pair n’est pas la moyenne des deux éléments centraux');

    const depot = fileURLToPath(new URL('..', import.meta.url));
    const revision = join(tmpdir(), 'fib-har5-revision');
    for (const id of IDS) {
      const calls = spy(() => abRound(0, id, ['10'], revision));
      assert.equal(calls.length, 2, `${id} : un tour, deux lancements`);
      const [a, b] = calls;
      assert.deepEqual([a.file, ...a.args], [...command(id, revision), '--time', '10'], `${id} : A ne lance pas la commande de la révision`);
      assert.equal(a.options.cwd, revision, `${id} : A ne part pas de la racine de la révision`);
      assert.deepEqual([b.file, ...b.args], [...command(id), '--time', '10'], `${id} : B ne lance pas la commande du dépôt`);
      assert.equal(b.options.cwd, depot, `${id} : B ne part pas de la racine du dépôt`);
    }
    for (const id of ['go', 'rust']) assert.ok(command(id, revision)[0].startsWith(revision), `${id} : le binaire ne vient pas de la révision`);
    assert.deepEqual(present(revision), [], 'present ne lit pas la racine donnée');
    for (const id of ['go', 'rust', 'ts']) {
      const compile = spy(() => build(id, revision));
      assert.equal(compile.length, 1, `${id} : un build, un lancement`);
      assert.equal(compile[0].options.cwd, revision, `${id} : le build ne part pas de la racine de la révision`);
    }
    const [premier, second] = spy(() => abRound(1, 'go', ['10'], revision));
    assert.deepEqual([premier.options.cwd, second.options.cwd], [depot, revision], 'abRound n’alterne pas l’ordre des lancements');

    for (const [cwd, cote] of [[revision, /^côté A \(la révision REF, /], [depot, /^côté B \(l’arbre de travail\) : /]] as const) {
      for (const tour of [0, 1]) {
        assert.throws(
          () => spy(() => abRound(tour, 'go', ['10'], revision), (c) => (c.options.cwd === cwd ? { status: 1, stderr: 'boum' } : {})),
          (e: Error) => cote.test(e.message) && e.message.endsWith('go 10 : code 1, boum'),
          `tour ${tour} : l’échec d’un lancement depuis ${cwd} ne nomme pas son côté`,
        );
      }
    }

    const vus: [i: number, args: string[]][] = [];
    const gardes = rounds(2, (i, args) => (vus.push([i, args]), i));
    const S = gardes.length;
    assert.ok(S > 1, 'rounds ne rend pas un échantillon par scénario');
    assert.deepEqual(gardes, Array.from({ length: S }, () => [1, 2]), 'le tour 0 est gardé, ou un tour manque');
    assert.equal(vus.length, 3 * S, 'rounds ne joue pas 1 tour de chauffe et 2 tours gardés pour chaque scénario');
    assert.equal(new Set(vus.slice(0, S).map(([, args]) => args.join(' '))).size, S, 'deux scénarios ont les mêmes arguments');
    vus.forEach(([i, args], k) => {
      assert.equal(i, Math.floor(k / S), `rendez-vous ${k} : les scénarios ne s’entrelacent pas par tour`);
      assert.deepEqual(args, vus[k % S][1], `rendez-vous ${k} : les scénarios ne se suivent pas dans le même ordre à chaque tour`);
    });

    for (const mauvais of [1, 3, 101, 0, -2, 2.5, Number.NaN]) {
      const lances: Call[] = [];
      assert.throws(() => spy(() => abPairs('go', mauvais, revision), (c) => (lances.push(c), {})), /un nombre pair de paires, au moins 2 \(reçu : /, `abPairs accepte ${mauvais} paires`);
      assert.equal(lances.length, 0, `abPairs lance ${lances.length} mesures avant de refuser ${mauvais} paires`);
    }

    for (const id of IDS) {
      let paires: [number, number][][] = [];
      const lancements = spy(() => void (paires = abPairs(id, 2, revision)));
      assert.deepEqual(paires.map((p) => p.length), Array.from({ length: S }, () => 2), `${id} : l’A/B ne garde pas les paires des tours 1 et 2 seuls`);
      assert.equal(lancements.length, 2 * 3 * S, `${id} : l’A/B ne joue pas 3 tours de ${S} scénarios, deux lancements chacun`);
      for (let r = 0; r < 3; r++) {
        for (let s = 0; s < S; s++) {
          const [premier, second] = lancements.slice(2 * (r * S + s), 2 * (r * S + s) + 2);
          const [a, b] = r % 2 === 0 ? [premier, second] : [second, premier];
          const ou = `${id}, tour ${r}, scénario ${s}`;
          assert.deepEqual([a.file, ...a.args], [...command(id, revision), '--time', ...vus[s][1]], `${ou} : A ne lance pas la commande de la révision`);
          assert.equal(a.options.cwd, revision, `${ou} : A ne part pas de la racine de la révision`);
          assert.deepEqual([b.file, ...b.args], [...command(id), '--time', ...vus[s][1]], `${ou} : B ne lance pas la commande du dépôt`);
          assert.equal(b.options.cwd, depot, `${ou} : B ne part pas de la racine du dépôt`);
        }
      }
    }

    assert.deepEqual(parseArgs(['py', '--contre', 'HEAD', '--runs', '3']), { runs: 3, ids: ['py'], ref: 'HEAD' });
    for (const mauvais of [[], [''], ['-x'], ['--runs', '3']]) {
      assert.throws(() => parseArgs(['py', '--contre', ...mauvais]), /--contre demande une révision/, `--contre ${JSON.stringify(mauvais)} accepté`);
    }

    assert.equal(parseArgs(['py']).runs, 11, 'le défaut du banc a changé');
    assert.equal(parseArgs(['py', '--contre', 'HEAD']).runs, 100, 'l’A/B n’a pas son défaut de 100 paires');
    assert.equal(parseArgs(['--contre', 'HEAD', 'py']).runs, 100, 'le défaut de l’A/B dépend de l’ordre des options');
    assert.equal(parseArgs(['py', '--runs', '5', '--contre', 'HEAD']).runs, 5, 'un --runs avant --contre est écrasé');
    assert.equal(parseArgs(['py', '--contre', 'HEAD', '--runs', '5']).runs, 5, 'un --runs après --contre est écrasé');

    for (const inconnu of ['perl', 'GO', '--run', '--contres', '']) {
      assert.throws(() => parseArgs(['py', inconnu]), /argument inconnu : /, `${JSON.stringify(inconnu)} accepté`);
      assert.throws(() => parseArgs([inconnu, '--contre', 'HEAD']), /argument inconnu : /, `${JSON.stringify(inconnu)} accepté sous --contre`);
    }

    const banc = (argv: string[], reply?: (call: Call) => Partial<Reply>, revisions?: string) => {
      const sortie: string[] = [];
      const err: string[] = [];
      const real = { log: console.log, error: console.error };
      let code: number | undefined;
      let calls: Call[] = [];
      Object.assign(console, { log: (...a: unknown[]) => sortie.push(a.join(' ')), error: (...a: unknown[]) => err.push(a.join(' ')) });
      try {
        calls = spy(() => void (code = main(argv, revisions)), reply);
      } finally {
        Object.assign(console, real);
      }
      return { code, calls, stdout: sortie.join('\n'), stderr: err.join('\n') };
    };
    const sansPile = (stderr: string) => assert.doesNotMatch(stderr, /\n\s+at /, 'une pile accompagne l’erreur');
    const sha = 'a'.repeat(40);
    const arbre = (...dossiers: string[]) => (c: Call): Partial<Reply> =>
      c.args[0] === 'rev-parse' ? { stdout: `${sha}\n` } : c.args[0] === 'ls-tree' ? { stdout: dossiers.map((d) => `${d}\0`).join('') } : {};
    const seulementLecture = (calls: Call[]) =>
      assert.ok(calls.every((c) => c.file === 'git' && ['rev-parse', 'ls-tree'].includes(c.args[0])), `un appel autre qu’une lecture de révision : ${calls.map((c) => [c.file, ...c.args].join(' ')).join(' ; ')}`);

    const inconnu = banc(['perl']);
    assert.deepEqual([inconnu.code, inconnu.calls.length, inconnu.stdout], [2, 0, ''], 'un identifiant inconnu doit refuser (code 2) sans rien lancer');
    assert.match(inconnu.stderr, /^bench: argument inconnu : "perl"[^\n]*\nusage : /);
    sansPile(inconnu.stderr);

    const introuvable = banc(['go', '--contre', 'nope'], (c) => (c.args[0] === 'rev-parse' ? { status: 1 } : {}));
    assert.deepEqual([introuvable.code, introuvable.stdout], [1, ''], 'une révision introuvable doit refuser (code 1)');
    assert.equal(introuvable.stderr, 'bench: révision introuvable : nope');
    seulementLecture(introuvable.calls);

    const absent = banc(['go', 'rust', 'py', '--contre', 'HEAD'], arbre('go', 'ts'));
    assert.deepEqual([absent.code, absent.stdout], [1, ''], 'un langage absent de REF doit refuser (code 1)');
    assert.equal(absent.stderr, 'bench: rust, py : dossier absent de HEAD');
    seulementLecture(absent.calls);
    assert.ok(absent.calls.some((c) => c.args.includes(sha)), 'le dossier se lit dans la révision résolue, non dans le nom donné');
    const dossier = banc(['py', 'go', '--contre', 'HEAD'], arbre('rust', 'ts', 'python'));
    assert.deepEqual([dossier.code, dossier.stderr], [1, 'bench: go : dossier absent de HEAD'], 'un langage se cherche sous un autre nom que son dossier');
    seulementLecture(dossier.calls);
    const defaut = banc(['--contre', 'HEAD'], arbre('go', 'rust', 'ts'));
    assert.deepEqual([defaut.code, defaut.stderr], [1, 'bench: py : dossier absent de HEAD'], 'les langages par défaut ne sont pas cherchés dans REF');
    seulementLecture(defaut.calls);

    const ordinaire = banc(['go', '--runs', '1']);
    assert.deepEqual([ordinaire.code, ordinaire.stderr], [0, ''], 'le banc ordinaire doit réussir sans rien écrire sur stderr');
    assert.ok(ordinaire.calls.every((c) => c.file !== 'git'), 'le banc ordinaire lit ou extrait une révision');
    assert.deepEqual(ordinaire.calls.filter((c) => c.file === 'go').map((c) => c.options.cwd), [depot], 'le banc ordinaire ne compile pas Go une fois, depuis le dépôt');
    const mesuresBanc = ordinaire.calls.filter((c) => c.file !== 'go');
    assert.equal(mesuresBanc.length, 2 * S, 'le banc ne joue pas 1 tour de chauffe et 1 tour gardé de chaque scénario');
    for (const c of mesuresBanc) assert.deepEqual([c.file, c.options.cwd], [command('go')[0], depot], 'le banc ordinaire lance autre chose que le binaire du dépôt');
    const lignesBanc = ordinaire.stdout.split('\n');
    assert.match(lignesBanc[0], /^médianes sur 1 exécutions /, 'l’en-tête du banc ordinaire a changé');
    assert.equal(lignesBanc.length, 2 + S, 'le banc ordinaire n’écrit pas son en-tête, ses colonnes et une ligne par scénario');
    assert.doesNotMatch(ordinaire.stdout, /NaN/, 'le banc ordinaire écrit une médiane vide');

    const base = mkdtempSync(join(tmpdir(), 'fib-har5-ab-'));
    try {
      const rev = join(base, sha);
      mkdirSync(rev);
      for (const [demande, paires] of [[1, 2], [2, 2], [3, 4]]) {
        const ou = `--runs ${demande}`;
        const ab = banc(['go', '--runs', String(demande), '--contre', 'HEAD'], arbre('go', 'rust', 'ts', 'python'), base);
        const dit = demande === paires ? '' : `bench: --runs ${demande} est impair sous --contre, arrondi à ${paires} paires : A et B doivent partir le premier à égalité`;
        assert.deepEqual([ab.code, ab.stderr], [0, dit], `${ou} : l’A/B doit réussir, et ne dire l’arrondi que pour un nombre impair`);
        assert.match(ab.stdout, new RegExp(`^A/B apparié sur ${paires} paires [^\\n]*A = HEAD \\(aaaaaaa\\), B = `), `${ou} : l’en-tête ne nomme pas ${paires} paires, REF et son SHA court`);
        seulementLecture(ab.calls.filter((c) => c.file === 'git'));
        assert.deepEqual(ab.calls.filter((c) => c.file === 'go').map((c) => c.options.cwd).sort(), [depot, rev].sort(), `${ou} : les deux builds ne partent pas du dépôt et de la révision`);
        const mesures = ab.calls.filter((c) => c.file !== 'git' && c.file !== 'go');
        assert.equal(mesures.length, 2 * (paires + 1) * S, `${ou} : l’A/B ne joue pas 1 tour de chauffe et ${paires} tours gardés de chaque scénario, deux lancements chacun`);
        const de = (racine: string) => mesures.filter((c) => c.options.cwd === racine && c.file === command('go', racine)[0]);
        assert.equal(de(rev).length, (paires + 1) * S, `${ou} : la moitié des lancements (A) ne part pas de la racine de la révision, avec son binaire`);
        assert.equal(de(depot).length, (paires + 1) * S, `${ou} : la moitié des lancements (B) ne part pas du dépôt, avec son binaire`);
        for (let s = 0; s < S; s++) {
          let aDabord = 0;
          for (let r = 1; r <= paires; r++) if (mesures[2 * (r * S + s)].options.cwd === rev) aDabord++;
          assert.equal(aDabord, paires / 2, `${ou}, scénario ${s} : A ne part pas le premier dans la moitié des paires`);
        }
        const lignes = ab.stdout.split('\n');
        assert.equal(lignes.length, 2 + S, `${ou} : l’A/B n’écrit pas son en-tête, ses colonnes et une ligne par scénario`);
        for (const ligne of lignes.slice(2)) assert.match(ligne, new RegExp(`/${paires}$`), `${ou} : une ligne du tableau ne compte pas ${paires} paires : ${ligne}`);
      }
    } finally {
      fs.rmSync(base, { recursive: true, force: true });
    }

    const tmp = mkdtempSync(join(tmpdir(), 'fib-har5-nettoyage-'));
    try {
      const racine = join(tmp, '.build');
      const revisions = join(racine, 'revisions');
      const rev = join(revisions, sha);
      const cible = join(tmp, 'node_modules');
      const lien = join(rev, 'node_modules');
      mkdirSync(rev, { recursive: true });
      mkdirSync(cible);
      writeFileSync(join(cible, 'precieux.txt'), 'x');
      writeFileSync(join(rev, 'package.json'), '{}');
      writeFileSync(join(racine, 'fib'), 'binaire du dépôt');
      writeFileSync(join(revisions, `${'b'.repeat(40)}.index`), '');
      symlinkSync(cible, lien, 'junction');
      assert.ok(lstatSync(lien).isSymbolicLink(), 'le lien de la sonde n’en est pas un');

      const real = fs.rmSync;
      let lienAuRm: boolean | undefined;
      Object.assign(fs, { rmSync: (...a: Parameters<typeof real>) => ((lienAuRm ??= lstatSync(lien, { throwIfNoEntry: false }) !== undefined), real(...a)) });
      syncBuiltinESMExports();
      let nettoye: ReturnType<typeof banc>;
      try {
        nettoye = banc(['--nettoyer'], undefined, revisions);
      } finally {
        Object.assign(fs, { rmSync: real });
        syncBuiltinESMExports();
      }
      assert.deepEqual([nettoye.code, nettoye.calls.length, nettoye.stderr], [0, 0, ''], '--nettoyer doit réussir sans rien lancer');
      assert.equal(lienAuRm, false, 'le lien est encore là quand rmSync supprime le dossier : il pourrait en traverser la cible');
      assert.ok(!existsSync(revisions), '--nettoyer ne vide pas .build/revisions/');
      assert.ok(existsSync(join(cible, 'precieux.txt')), '--nettoyer a vidé la cible du lien');
      assert.ok(existsSync(join(racine, 'fib')), '--nettoyer a touché autre chose que .build/revisions/');
      assert.equal(banc(['--nettoyer'], undefined, revisions).code, 0, 'rien à nettoyer doit réussir aussi');
    } finally {
      fs.rmSync(tmp, { recursive: true, force: true });
    }
    assert.deepEqual(parseArgs(['--nettoyer']), { runs: 11, ids: [], clean: true });
    for (const avec of [['py'], ['--runs', '3'], ['--contre', 'HEAD']]) {
      assert.throws(() => parseArgs(['--nettoyer', ...avec]), /--nettoyer s’emploie seul/, `--nettoyer ${avec.join(' ')} accepté`);
      assert.throws(() => parseArgs([...avec, '--nettoyer']), /--nettoyer s’emploie seul/, `${avec.join(' ')} --nettoyer accepté`);
    }
  });

  const LOOP = /differentiel/;
  const NPM_RUN = /\bnpm\s+(?:-\S+\s+)*(?:run-script|run|rum|urn)\s+(?:-\S+\s+)*["']?([^\s;&|<>()"']+)/g;
  const NODE_RUN = /\bnode\s+(?:-\S+\s+)*--run(?:=|\s+)["']?([^\s;&|<>()"']+)/g;
  const NPM_NAMED = /\bnpm\s+(?:-\S+\s+)*(test|tst|t|start|stop|restart)(?![\w:.-])/g;
  const NAMED: Record<string, string[]> = { test: ['test'], tst: ['test'], t: ['test'], start: ['start'], stop: ['stop'], restart: ['restart', 'stop', 'start'] };
  const launchedScripts = (command: string): string[] => [
    ...[...command.matchAll(NPM_RUN)].map((m) => m[1]),
    ...[...command.matchAll(NODE_RUN)].map((m) => m[1]),
    ...[...command.matchAll(NPM_NAMED)].flatMap((m) => NAMED[m[1]]),
  ];
  const commandsReached = (scripts: Record<string, string>, roots: readonly string[]): string[] => {
    const seen = new Set<string>();
    const visit = (name: string): void => {
      if (seen.has(name) || !Object.hasOwn(scripts, name)) return;
      seen.add(name);
      visit(`pre${name}`);
      visit(`post${name}`);
      launchedScripts(scripts[name]).forEach(visit);
    };
    roots.forEach(visit);
    return [...seen].map((name) => scripts[name]);
  };
  const isFile = (f: string) => existsSync(f) && statSync(f).isFile();
  const SKIPPED = new Set(['node_modules', '.git', '.build', 'target']);
  const filesUnder = (dir: string): string[] =>
    existsSync(dir)
      ? readdirSync(dir, { withFileTypes: true }).flatMap((e) => (SKIPPED.has(e.name) ? [] : e.isDirectory() ? filesUnder(join(dir, e.name)) : [join(dir, e.name)]))
      : [];
  const expandGlob = (token: string, root: string): string[] => {
    const parts = token.split('/');
    const at = parts.findIndex((part) => /[*?]/.test(part));
    if (at === -1) return [join(root, token)];
    const base = join(root, ...parts.slice(0, at));
    const source = parts.slice(at).join('/').replace(/\*\*\/|\*\*|\*|\?|[.+^${}()|[\]\\]/g, (m) => (m === '**/' ? '(?:.*/)?' : m === '**' ? '.*' : m === '*' ? '[^/]*' : m === '?' ? '[^/]' : `\\${m}`));
    const pattern = new RegExp(`^${source}$`);
    return filesUnder(base).filter((f) => pattern.test(relative(base, f).split(sep).join('/')));
  };
  const launchedFiles = (commands: readonly string[], root: string): string[] =>
    commands
      .flatMap((c) => c.split(/\s+/))
      .map((t) => t.replace(/^["']|["']$/g, ''))
      .filter(Boolean)
      .flatMap((t) => expandGlob(t, root))
      .filter((f) => /\.[cm]?[jt]s$/.test(f) && isFile(f));
  const IMPORT = /(?:\bfrom|\bimport|\bimport\.meta\.resolve)\s*\(?\s*['"`](\.{1,2}\/[^'"`]+)['"`]/g;
  const NEW_URL = /\bnew\s+URL\s*\(\s*['"`](?!\/)([^'"`:]+)['"`]/g;
  const relatives = (source: string): string[] => [...source.matchAll(IMPORT), ...source.matchAll(NEW_URL)].map((m) => m[1]);
  const importClosure = (entry: string): string[] => {
    const seen = new Set<string>();
    const pending = [entry];
    for (let file = pending.pop(); file !== undefined; file = pending.pop()) {
      if (seen.has(file)) continue;
      seen.add(file);
      if (isFile(file)) for (const rel of relatives(readFileSync(file, 'utf8'))) pending.push(join(dirname(file), rel));
    }
    return [...seen];
  };

  test('HAR-6 : la boucle différentielle reste hors de check*, de contract et du test de contrat', () => {
    const exemple = { precontract: 'echo', contract: 'node a.ts && npm run "b"', b: 'npm --silent run-script c -- x', c: 'node contracts/differentiel.ts', d: 'echo' };
    assert.ok(commandsReached(exemple, ['contract']).some((c) => LOOP.test(c)));
    assert.ok(commandsReached({ ...exemple, b: 'echo', precontract: exemple.c }, ['contract']).some((c) => LOOP.test(c)));
    assert.ok(!commandsReached(exemple, ['d']).some((c) => LOOP.test(c)));
    const { scripts } = JSON.parse(readFileSync(join(ROOT, 'package.json'), 'utf8')) as { scripts: Record<string, string> };
    const roots = Object.keys(scripts).filter((name) => name === 'contract' || name.startsWith('check'));
    const commands = commandsReached(scripts, roots);
    assert.ok(commandsReached(scripts, ['check']).some((c) => c.includes('contracts/cli.test.ts')));
    assert.deepEqual(commands.filter((c) => LOOP.test(c)), [], 'un script check* ou contract atteint la boucle');

    const launched = launchedFiles(commands, ROOT);
    const reached = [...new Set([fileURLToPath(import.meta.url), ...launched].flatMap(importClosure))];
    for (const f of [join('ts', 'src', 'cli.test.ts'), join('ts', 'src', 'fib.test.ts')]) assert.ok(launched.includes(join(ROOT, f)));
    for (const f of [join('ts', 'src', 'cli.ts'), join('ts', 'src', 'fib.ts'), join('contracts', 'oracle.ts')]) assert.ok(reached.includes(join(ROOT, f)));
    assert.ok(reached.includes(join(ROOT, 'contracts', 'lancement.ts')));
    assert.deepEqual(reached.map((f) => relative(ROOT, f)).filter((f) => LOOP.test(f)), [], 'un fichier que le contrat lance ou importe atteint la boucle par un import');
  });

  const exe = process.platform === 'win32' ? '.exe' : '';
  const LANCEMENT: Record<string, { quoi: string; argv: string[] }> = {
    go: { quoi: 'le binaire de go build', argv: [join(ROOT, '.build', `fib${exe}`)] },
    rust: { quoi: 'le binaire de cargo build --release', argv: [join(ROOT, 'rust', 'target', 'release', `fib${exe}`)] },
    ts: { quoi: 'le JavaScript compilé par tsc, non la source', argv: [process.execPath, '.build/ts/cli.js'] },
    py: { quoi: 'python/fib.py sous -I -S', argv: ['python', '-I', '-S', 'python/fib.py'] },
  };
  for (const id of IDS) {
    const attendu: { quoi: string; argv: string[] } | undefined = LANCEMENT[id];
    test(`HAR-7 : ${id} se lance par ${attendu?.quoi ?? 'une commande sans attendu'}`, () => {
      assert.ok(attendu, `${id} : HAR-7 n’a pas d’attendu pour cet identifiant de lancement.ts`);
      assert.deepEqual(command(id), attendu.argv, `${id} : la table de lancement ne lance pas ${attendu.quoi}`);
    });
  }

  test('HAR-8 : une révision s’extrait à la racine de ce dossier, racine git ou sous-dossier, sans rien de ses voisins', { skip: noGit }, () => {
    const tmp = mkdtempSync(join(tmpdir(), 'fib-har8-'));
    const config = join(tmp, 'gitconfig');
    writeFileSync(config, '');
    const env = { ...process.env, GIT_CONFIG_GLOBAL: config, GIT_CONFIG_NOSYSTEM: '1', GIT_AUTHOR_NAME: 'har8', GIT_AUTHOR_EMAIL: 'har8@example.invalid', GIT_COMMITTER_NAME: 'har8', GIT_COMMITTER_EMAIL: 'har8@example.invalid' };
    const git = (cwd: string, ...args: string[]) => {
      const r = spawnSync('git', args, { cwd, env, encoding: 'utf8' });
      assert.equal(r.status, 0, `git ${args.join(' ')} : ${r.stderr}${r.error ?? ''}`);
      return r.stdout.trim();
    };
    try {
      for (const sous of ['', 'projet']) {
        const quoi = sous ? 'en sous-dossier' : 'à la racine git';
        const depot = join(tmp, sous ? 'monodepot' : 'seul');
        const racine = join(depot, sous);
        mkdirSync(join(racine, 'go'), { recursive: true });
        writeFileSync(join(racine, 'go', 'fib.go'), 'package fib\n');
        writeFileSync(join(racine, 'package.json'), '{}\n');
        writeFileSync(join(racine, 'CLAUDE.md'), 'hors des chemins du build\n');
        if (sous) {
          mkdirSync(join(depot, 'rust'));
          writeFileSync(join(depot, 'rust', 'lib.rs'), '\n');
        }
        git(depot, 'init', '-q');
        git(depot, 'add', '.');
        git(depot, 'commit', '-q', '-m', 'har8');
        const sha = git(depot, 'rev-parse', 'HEAD');
        mkdirSync(join(racine, 'node_modules'));
        const revisions = join(tmp, `revisions-${sous || 'seul'}`);
        assert.equal(resolve('HEAD', ['go'], racine), sha, `${quoi} : resolve ne rend pas le SHA de HEAD`);
        assert.throws(() => resolve('HEAD', ['rust'], racine), /rust : dossier absent de HEAD/, `${quoi} : resolve voit un dossier hors de ce dossier`);
        const rev = extract(sha, revisions, racine);
        assert.equal(rev, join(revisions, sha), `${quoi} : extract ne rend pas <revisions>/<sha>`);
        assert.match(readFileSync(join(rev, 'go', 'fib.go'), 'utf8'), /^package fib\r?\n$/, `${quoi} : go/ n’est pas à la racine de la révision`);
        assert.ok(existsSync(join(rev, 'package.json')), `${quoi} : package.json n’est pas à la racine de la révision`);
        assert.deepEqual(readdirSync(rev).sort(), ['go', 'node_modules', 'package.json'], `${quoi} : la révision extraite n’a pas les seuls chemins du build`);
      }
    } finally {
      rmSync(tmp, { recursive: true, force: true });
    }
  });

  test('HAR-9 : launchStream diffuse stdout en Buffer brut sans enveloppeur, transmet env et gère erreurs et timeout', async () => {
    type SpawnCall = { file: string; args: readonly string[]; options: { cwd?: string; env?: NodeJS.ProcessEnv; stdio?: unknown } };
    type FakeStream = EventEmitter & { destroyed: boolean; destroy: () => void };
    type FakeChild = EventEmitter & { stdout: FakeStream; stderr: FakeStream; killed: boolean; kill: () => boolean };
    const makeStream = (): FakeStream =>
      Object.assign(new EventEmitter(), {
        destroyed: false,
        destroy() {
          this.destroyed = true;
        },
      });
    const makeChild = (): FakeChild =>
      Object.assign(new EventEmitter(), {
        stdout: makeStream(),
        stderr: makeStream(),
        killed: false,
        kill() {
          this.killed = true;
          return true;
        },
      });
    const withSpawn = async (behavior: (child: FakeChild, call: SpawnCall) => void, run: (calls: SpawnCall[]) => Promise<void>) => {
      const real = cp.spawn;
      const calls: SpawnCall[] = [];
      const fake = (file: string, args: readonly string[], options: SpawnCall['options']) => {
        const call = { file, args, options };
        calls.push(call);
        const child = makeChild();
        queueMicrotask(() => behavior(child, call));
        return child;
      };
      Object.assign(cp, { spawn: fake });
      syncBuiltinESMExports();
      try {
        await run(calls);
      } finally {
        Object.assign(cp, { spawn: real });
        syncBuiltinESMExports();
      }
    };

    const avant = process.env.FIB_RETIREE;
    process.env.FIB_RETIREE = 'r';
    try {
      await withSpawn(
        (child) => {
          child.stdout.emit('data', Buffer.from([0x46, 0x49, 0x42, 0x43]));
          child.stdout.emit('data', Buffer.from([0x01, 0x00, 0x00, 0x00]));
          child.stderr.emit('data', Buffer.from([0x66, 0x61, 0x73, 0x74, 0x20, 0xe9, 0x0a]));
          child.emit('close', 0);
        },
        async (calls) => {
          const racine = join(tmpdir(), 'fib-har9-root');
          for (const id of IDS) {
            const chunks: Buffer[] = [];
            const res = await launchStream(
              id,
              ['--time', '1000000'],
              (buf) => {
                assert.ok(Buffer.isBuffer(buf), 'onChunk doit recevoir un Buffer brut');
                chunks.push(buf);
              },
              { root: racine, env: { FIB_SONDE: 'ok', FIB_RETIREE: undefined } },
            );
            const last = calls.at(-1)!;
            assert.deepEqual([last.file, ...last.args], [...command(id, racine), '--time', '1000000']);
            assert.equal(last.options.cwd, racine);
            assert.deepEqual(last.options.stdio, ['ignore', 'pipe', 'pipe']);
            assert.equal(last.options.env?.FIB_SONDE, 'ok');
            assert.equal(last.options.env?.FIB_RETIREE, undefined);
            assert.deepEqual(Buffer.concat(chunks), Buffer.from([0x46, 0x49, 0x42, 0x43, 0x01, 0x00, 0x00, 0x00]));
            assert.equal(res.code, 0);
            assert.equal(res.err, 'fast \xe9\n');
            assert.ok(Number.isFinite(res.ms) && res.ms >= 0);
          }
        },
      );
    } finally {
      if (avant === undefined) delete process.env.FIB_RETIREE;
      else process.env.FIB_RETIREE = avant;
    }

    await withSpawn(
      (child) => child.emit('error', Object.assign(new Error('spawn ENOENT'), { code: 'ENOENT' })),
      async () => {
        await assert.rejects(() => launchStream('go', ['10'], () => {}), /go 10 : spawn ENOENT/);
      },
    );

    let childOnThrow: FakeChild | undefined;
    await withSpawn(
      (child) => {
        childOnThrow = child;
        child.stdout.emit('data', Buffer.from('FIBC'));
      },
      async () => {
        await assert.rejects(() => launchStream('py', ['10'], () => { throw new Error('boom-chunk'); }), /boom-chunk/);
        assert.equal(childOnThrow?.killed, true);
        assert.equal(childOnThrow?.stdout.destroyed, true);
        assert.equal(childOnThrow?.stderr.destroyed, true);
      },
    );

    let childOnTimeout: FakeChild | undefined;
    await withSpawn(
      (child) => { childOnTimeout = child; },
      async () => {
        await assert.rejects(() => launchStream('py', ['10'], () => {}, { timeout: 20 }), /délai dépassé \(20 ms\)/);
        assert.equal(childOnTimeout?.killed, true);
        assert.equal(childOnTimeout?.stdout.destroyed, true);
        assert.equal(childOnTimeout?.stderr.destroyed, true);
      },
    );

    await withSpawn(
      () => {},
      async (calls) => {
        for (const bad of [0, -5, Number.NaN, Number.POSITIVE_INFINITY]) {
          await assert.rejects(() => launchStream('py', ['10'], () => {}, { timeout: bad }), /timeout invalide/);
        }
        assert.equal(calls.length, 0);
      },
    );
  });

  // HAR-10 : outil de certification streaming binaire « FIBC » v1 (`contracts/echelle.ts`).
  test('HAR-10 : echelle.ts valide le flux binaire FIBC v1 O(1), les résidus modulaires, la parité SHA-256 et les arguments', () => {
    assert.deepEqual(parseScaleArgs([]), { ids: [], targets: [...TARGETS], all: false, explicitTargets: false });
    assert.deepEqual(
      parseScaleArgs(['rust', '1000000', 'go', 'rust', '10000000', '1000000']),
      { ids: ['rust', 'go'], targets: [TARGETS[0], TARGETS[1]], all: false, explicitTargets: true },
    );
    assert.deepEqual(
      parseScaleArgs(['--all', 'py']),
      { ids: ['py'], targets: [...TARGETS], all: true, explicitTargets: false },
    );
    assert.equal(CERTIFIED_MAX_N.go, 10_000_000_000);
    assert.equal(CERTIFIED_MAX_N.rust, 10_000_000_000);
    assert.equal(CERTIFIED_MAX_N.ts, 1_000_000_000);
    assert.equal(CERTIFIED_MAX_N.py, 10_000_000);
    assert.deepEqual(selectIdsForTarget(['go', 'rust', 'ts', 'py'], 10_000_000, false), ['go', 'rust', 'ts', 'py']);
    assert.deepEqual(selectIdsForTarget(['go', 'rust', 'ts', 'py'], 100_000_000, false), ['go', 'rust', 'ts']);
    assert.deepEqual(selectIdsForTarget(['go', 'rust', 'ts', 'py'], 1_000_000_000, false), ['go', 'rust', 'ts']);
    assert.deepEqual(selectIdsForTarget(['go', 'rust', 'ts', 'py'], 10_000_000_000, false), ['go', 'rust']);
    assert.deepEqual(selectIdsForTarget(['go', 'rust', 'ts', 'py'], 10_000_000_000, true), ['go', 'rust', 'ts', 'py']);
    for (const mauvais of ['perl', '500', '1000001', '10000000001', '--bogus', '']) {
      assert.throws(() => parseScaleArgs([mauvais]), /indice non certifié|argument inconnu/, `${JSON.stringify(mauvais)} accepté`);
    }
    const echelleScript = fileURLToPath(new URL('./echelle.ts', import.meta.url));
    const badCli = spawnSync(process.execPath, [echelleScript, '500'], { encoding: 'utf8' });
    assert.ifError(badCli.error);
    assert.equal(badCli.status, 2);
    assert.equal(badCli.stdout, '');
    assert.match(badCli.stderr, /^echelle: indice non certifié : 500[^\n]*\nusage : /);

    for (const k of [0, 1, 2, 10, 92, 93, 94, 1000, 2000]) {
      const exact = terms()[k];
      for (const mod of MOD_PRIMES) assert.equal(fibMod(k, mod), exact % mod, `fibMod(${k}, ${mod})`);
    }
    for (const t of TARGETS) {
      assert.equal(fibMod(t.n, 1n << 64n), t.low64, `low64 de F(${t.n})`);
    }

    const f2000 = terms()[2000];
    const raw2000 = rawFrames()[2000];
    const target2000: ScaleTarget = {
      n: 2000,
      bitlen: 1388n,
      low64: f2000 & 0xffff_ffff_ffff_ffffn,
      exp7: '4.224696e+417',
    };
    const feedSplit = (raw: Buffer, cuts: readonly number[]) => {
      const v = new StreamVerifier();
      let pos = 0;
      for (const len of cuts) {
        if (pos >= raw.length) break;
        v.update(raw.subarray(pos, Math.min(raw.length, pos + len)));
        pos += len;
      }
      if (pos < raw.length) v.update(raw.subarray(pos));
      return v.finish();
    };
    const summary2000 = feedSplit(raw2000, [1, 3, 20, 5, 11, 33, 40]);
    const ok2000 = evaluateRun('go', target2000, { code: 0, err: 'fast 1.234 ms\n', ms: 5.5 }, summary2000);
    assert.equal(ok2000.ok, true, `F(2000) devrait passer : ${ok2000.errors.join('; ')}`);
    assert.equal(ok2000.calcMs, 1.234);
    assert.equal(ok2000.sha256, createHash('sha256').update(raw2000).digest('hex'));

    // Flux > 64 limbs (512 octets de payload) pour couvrir la voie rapide par blocs de 64 limbs.
    const bigNum = f2000 * ((1n << 4096n) + 1n);
    const bigRaw = encodeFibc(2000, bigNum);
    const bigSummary = feedSplit(bigRaw, [10, 14, 7, 505, 512, 13]);
    assert.equal(bigSummary.formatError, undefined);
    assert.equal(bigSummary.rF2000, 0n);
    assert.equal(bigSummary.rMod1, bigNum % MOD_PRIMES[0]);
    assert.equal(bigSummary.rMod2, bigNum % MOD_PRIMES[1]);

    // Mutants : bit altéré dans le payload, en-tête corrompu, troncature, octets excédentaires.
    const midFlipped = Buffer.from(raw2000);
    midFlipped[24 + 40] ^= 0x01;
    const midVerdict = evaluateRun('go', target2000, { code: 0, err: 'fast 0.100 ms\n', ms: 1 }, feedSplit(midFlipped, [50, 200]));
    assert.equal(midVerdict.ok, false);
    assert.ok(midVerdict.errors.some((e) => e.includes('F(2000)')));
    assert.ok(midVerdict.errors.some((e) => e.includes(String(MOD_PRIMES[0]))));
    assert.ok(midVerdict.errors.some((e) => e.includes(String(MOD_PRIMES[1]))));

    const badMagic = Buffer.from(raw2000);
    badMagic.write('NOPE', 0, 4, 'ascii');
    const badVer = Buffer.from(raw2000);
    badVer.writeUInt32LE(2, 4);
    const badBitlen = Buffer.from(raw2000);
    badBitlen.writeBigUInt64LE(1387n, 16);
    const overMaxBitlen = Buffer.alloc(FIBC_HEADER_SIZE);
    overMaxBitlen.write(FIBC_MAGIC, 0, 4, 'ascii');
    overMaxBitlen.writeUInt32LE(FIBC_VERSION, 4);
    overMaxBitlen.writeBigUInt64LE(1n, 8);
    overMaxBitlen.writeBigUInt64LE(FIBC_MAX_BITLEN + 1n, 16);
    const badStreams: [nom: string, chunks: Buffer[], motif: RegExp][] = [
      ['flux vide', [], /stdout vide/],
      ['en-tête tronqué', [raw2000.subarray(0, 10)], /en-tête tronqué/],
      ['magic invalide', [badMagic], /magic invalide/],
      ['version invalide', [badVer], /version non supportée/],
      ['bitlen > 2^61', [overMaxBitlen], /bitlen hors limite/],
      ['bitlen incohérent', [badBitlen], /bitlen incohérent/],
      ['payload tronqué', [raw2000.subarray(0, raw2000.length - 8)], /payload tronqué/],
      ['payload non aligné', [raw2000.subarray(0, raw2000.length - 3)], /non aligné/],
      ['octets excédentaires', [Buffer.concat([raw2000, Buffer.from([0, 0, 0, 0, 0, 0, 0, 0])])], /octets excédentaires/],
    ];
    for (const [nom, chunks, motif] of badStreams) {
      const v = new StreamVerifier();
      for (const c of chunks) v.update(c);
      const s = v.finish();
      assert.match(s.formatError ?? '', motif, `mutant « ${nom} » non détecté (${s.formatError})`);
    }
    for (const badMod of [0n, -1n]) assert.throws(() => new StreamVerifier(badMod), /module F\(2000\) invalide/);
    const closed = new StreamVerifier();
    closed.update(raw2000);
    closed.finish();
    assert.throws(() => closed.update(Buffer.from([1])), /StreamVerifier déjà finalisé/);
    assert.throws(() => closed.finish(), /StreamVerifier déjà finalisé/);

    assert.equal(evaluateRun('go', target2000, { code: 1, err: 'fast 0.100 ms\n', ms: 1 }, summary2000).ok, false);
    assert.equal(evaluateRun('go', target2000, { code: 0, err: 'matrix 0.100 ms\n', ms: 1 }, summary2000).ok, false);
    const badBits = evaluateRun('go', { ...target2000, bitlen: target2000.bitlen + 1n }, { code: 0, err: 'fast 0.100 ms\n', ms: 1 }, summary2000);
    assert.equal(badBits.ok, false);
    assert.ok(badBits.errors.some((e) => e.includes('bitlen :')));

    const hA = 'a'.repeat(64);
    const hB = 'b'.repeat(64);
    assert.equal(checkParity([{ id: 'go', ok: true, sha256: hA }, { id: 'rust', ok: true, sha256: hA }]).ok, true);
    const mismatch = checkParity([{ id: 'go', ok: true, sha256: hA }, { id: 'rust', ok: true, sha256: hB }]);
    assert.equal(mismatch.ok, false);
    assert.match(mismatch.detail, /DISCORDANCE SHA-256/);
    assert.equal(checkParity([{ id: 'go', ok: true, sha256: hA }, { id: 'rust', ok: false, sha256: hA }]).ok, false);
  });

  test('HAR-11 : garde-fous de lancement, oracle et bench (tampons, erreurs, immutabilité, déduplication)', () => {
    const [launchCall] = spy(() => launch('py', ['10']));
    assert.equal(launchCall.options.maxBuffer, 512 * 1024 * 1024);
    const [buildCall] = spy(() => build('go'));
    assert.equal(buildCall.options.maxBuffer, 16 * 1024 * 1024);

    assert.throws(
      () => spy(() => resolve('HEAD', ['go']), () => ({ status: null, error: new Error('spawn ENOENT') })),
      /git rev-parse a échoué : spawn ENOENT/,
    );

    const tmp = mkdtempSync(join(tmpdir(), 'fib-har11-part-'));
    try {
      const sha = 'c'.repeat(40);
      const revisions = join(tmp, 'revisions');
      const part = join(revisions, `${sha}.part`);
      const cible = join(tmp, 'node_modules');
      const lien = join(part, 'node_modules');
      mkdirSync(part, { recursive: true });
      mkdirSync(cible);
      writeFileSync(join(cible, 'intact.txt'), 'ok');
      symlinkSync(cible, lien, 'junction');
      assert.ok(lstatSync(lien).isSymbolicLink());
      let lienAuRm: boolean | undefined;
      const realRm = fs.rmSync;
      Object.assign(fs, {
        rmSync: (...a: Parameters<typeof realRm>) => {
          if (a[0] === part) lienAuRm ??= lstatSync(lien, { throwIfNoEntry: false }) !== undefined;
          return realRm(...a);
        },
      });
      syncBuiltinESMExports();
      try {
        assert.throws(
          () => spy(() => extract(sha, revisions, tmp), (c) => (c.args[0] === 'read-tree' ? { status: 1, stderr: 'stop' } : { stdout: '' })),
          /git read-tree/,
        );
      } finally {
        Object.assign(fs, { rmSync: realRm });
        syncBuiltinESMExports();
      }
      assert.equal(lienAuRm, false);
      assert.ok(existsSync(join(cible, 'intact.txt')));
    } finally {
      rmSync(tmp, { recursive: true, force: true });
    }

    const t = terms();
    assert.ok(Object.isFrozen(t), 'oracle.terms() doit rendre un tableau gelé');
    assert.ok(Object.isFrozen(rawFrames()), 'oracle.rawFrames() doit rendre un tableau gelé');

    // ARC-03 : decodeFibcFrame rejette bitlen > 2^61 en bigint avant conversion Number, et conserve la taille exacte en bigint.
    const hdrOver = Buffer.alloc(FIBC_HEADER_SIZE);
    hdrOver.write(FIBC_MAGIC, 0, 4, 'ascii');
    hdrOver.writeUInt32LE(FIBC_VERSION, 4);
    hdrOver.writeBigUInt64LE(1n, 8);
    hdrOver.writeBigUInt64LE(FIBC_MAX_BITLEN + 1n, 16);
    assert.throws(() => decodeFibcFrame(hdrOver), /bitlen FIBC hors limite/);
    const hdrAtMax = Buffer.from(hdrOver);
    hdrAtMax.writeBigUInt64LE(FIBC_MAX_BITLEN, 16);
    assert.throws(() => decodeFibcFrame(hdrAtMax), /attendu 288230376151711744 o, disponible 0 o/);

    assert.throws(() => spy(() => measure('go', ['10']), () => ({ stderr: '' })), /stderr --time invalide/);
    assert.throws(() => spy(() => measure('go', ['10']), () => ({ stderr: 'fast 0.010 ms' })), /stderr --time invalide/);
    assert.throws(() => spy(() => measure('go', ['10']), () => ({ stderr: 'fast 0.010 ms\n\n' })), /ligne de durée invalide/);
    assert.throws(() => spy(() => measure('go', ['10']), () => ({ stderr: 'bogus\n' })), /ligne de durée invalide/);

    assert.deepEqual(parseArgs(['py', 'go', 'py']), { runs: 11, ids: ['py', 'go'] });

    const base = mkdtempSync(join(tmpdir(), 'fib-har11-zero-'));
    const shaZero = 'd'.repeat(40);
    mkdirSync(join(base, shaZero));
    const realLog = console.log;
    const realHr = process.hrtime.bigint;
    try {
      for (const [cas, bStepNs] of [['a=0, b=0 (NaN)', 0n], ['a=0, b>0 (Infinity)', 1_000_000n]] as const) {
        const sortie: string[] = [];
        let now = 0n;
        let exitCode: number | undefined;
        Object.assign(console, { log: (...a: unknown[]) => sortie.push(a.join(' ')) });
        Object.assign(process.hrtime, { bigint: () => now });
        spy(
          () => void (exitCode = main(['go', '--runs', '2', '--contre', 'HEAD'], base)),
          (c) => {
            if (c.args[0] === 'rev-parse') return { stdout: `${shaZero}\n` };
            if (c.args[0] === 'ls-tree') return { stdout: 'go\0' };
            if (c.file !== 'go' && c.options.cwd === ROOT) now += bStepNs;
            return {};
          },
        );
        assert.equal(exitCode, 0, `${cas} : main doit sortir en code 0`);
        assert.ok(sortie.length >= 3);
        assert.doesNotMatch(sortie.join('\n'), /NaN|Infinity/);
        if (bStepNs > 0n) assert.match(sortie[2], /\b0\.0\s+1\.0\s+1\.0\s+0\.0\b/);
      }
    } finally {
      Object.assign(console, { log: realLog });
      Object.assign(process.hrtime, { bigint: realHr });
      rmSync(base, { recursive: true, force: true });
    }
  });
});

const requested = process.argv.slice(2);
const here = present();
const ids = requested.length ? requested : here;

for (const id of ids) {
  describe(id, () => {
    if (!here.includes(id)) {
      test(`${id} : l’implémentation existe`, () => assert.fail(`implémentation absente : ${id}`));
      return;
    }
    before(() => build(id));
    for (const [cid, title, args, want, env] of CASES) test(`${cid} : ${title}`, () => verify(launch(id, args, { env }), want));
    test('CLI-V02 : forcer la couleur ne produit aucun octet ESC', () => V02(id));
    test('CLI-V04 : un stderr fermé ne change ni stdout ni le code', { skip: noShell }, () => V04(id));
  });
}
