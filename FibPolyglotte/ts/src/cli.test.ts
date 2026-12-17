// Tests de garde de la CLI binaire/exponentielle, joués dans le processus par run(args, io),
// sauf PERF-TS-9, PERF-TS-11 et PERF-TS-17 (sous-processus) et PERF-TS-12 (processIo capté).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { closeSync, mkdtempSync, openSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { formatExpBigInt } from './exp.ts';
import { algos as table, fib, type Algo } from './fib.ts';
import { BufferedWriter, decodeFibcStream, STREAM_BUF_SIZE, writeFibcBase26, writeFibcBigInt } from './fibc.ts';
import { MAX_LIST, MAX_TERM, run, USAGE, type Io } from './cli.ts';

const ORACLE_BYTES = new Uint8Array(readFileSync(fileURLToPath(new URL('../../contracts/oracle.fibc', import.meta.url))));
const ORACLE_FRAMES = decodeFibcStream(ORACLE_BYTES);
const oracle = (n: number) => ORACLE_FRAMES[n].value;

function encodeSingleFibc(n: number, value: bigint): Uint8Array {
  const chunks: Uint8Array[] = [];
  const w = new BufferedWriter({
    write(chunk) {
      chunks.push(typeof chunk === 'string' ? Buffer.from(chunk, 'latin1') : chunk);
    },
  });
  writeFibcBigInt(w, n, value);
  w.flush();
  return new Uint8Array(Buffer.concat(chunks));
}

function concatStdout(chunks: readonly (Uint8Array | string)[]): Uint8Array {
  return new Uint8Array(Buffer.concat(chunks.map((c) => (typeof c === 'string' ? Buffer.from(c, 'latin1') : c))));
}

function stdoutText(chunks: readonly (Uint8Array | string)[]): string {
  return Buffer.from(concatStdout(chunks)).toString('latin1');
}

// Un Io d'essai : chaque écriture est enregistrée, flux par flux. Sans substitut, fib est le vrai et l'horloge reste figée.
function harness(substitutes: Partial<Pick<Io, 'fib' | 'clock'>> = {}) {
  const stdout: (Uint8Array | string)[] = [];
  const stderr: string[] = [];
  const io: Io = {
    fib,
    clock: () => 0,
    stdout: { write: (chunk) => stdout.push(chunk) },
    stderr: { write: (text) => stderr.push(text) },
    ...substitutes,
  };
  return { io, stdout, stderr };
}

// PERF-TS-6 : l'écriture tamponnée 64 Kio rend tout stdout en un seul appel sous 64 Kio (--list 300, --algo all 300, --exp).
test('PERF-TS-6 : --list 300, --list 300 --exp et --time --algo all 300 écrivent stdout en un seul appel', () => {
  const hBin = harness();
  assert.equal(run(['--list', '300'], hBin.io), 0);
  assert.equal(hBin.stdout.length, 1, 'une seule écriture stdout pour --list 300 (< 64 Kio)');
  const frames = decodeFibcStream(concatStdout(hBin.stdout));
  assert.equal(frames.length, 301);
  for (let i = 0; i <= 300; i++) assert.equal(frames[i].value, oracle(i));

  const hExp = harness();
  assert.equal(run(['--list', '--exp', '300'], hExp.io), 0);
  assert.equal(hExp.stdout.length, 1, 'une seule écriture stdout pour --list --exp 300');
  const expectedExp = Array.from({ length: 301 }, (_, i) => formatExpBigInt(oracle(i), 7)).join('\n') + '\n';
  assert.equal(stdoutText(hExp.stdout), expectedExp);

  const hSingle = harness();
  assert.equal(run(['--time', '--algo', 'all', '300'], hSingle.io), 0);
  assert.equal(hSingle.stdout.length, 1);
  assert.deepEqual(concatStdout(hSingle.stdout), encodeSingleFibc(300, oracle(300)));
});

// PERF-TS-7 : F3. Discordance sur --algo all rend 3, stdout vide, stderr sans durée.
for (const bad of ['fast', 'iterative', 'matrix'] as const) {
  test(`PERF-TS-7 : si ${bad} diffère des deux autres, --time --algo all 10 rend 3, sans stdout et sans durée`, () => {
    const { io, stdout, stderr } = harness({ fib: (n, algo) => fib(n, algo) + (algo === bad ? 1n : 0n) });
    assert.equal(run(['--time', '--algo', 'all', '10'], io), 3);
    assert.deepEqual(stdout, [], 'aucune écriture sur stdout');
    assert.equal(stderr.length, 1, 'un seul appel à stderr');
    assert.match(stderr[0], /^fib: [\x20-\x7e]*\n$/);
    assert.doesNotMatch(stderr[0], /\d\.\d{3} ms/, 'une durée (F6) glissée dans le message');
  });
}

// PERF-TS-8 : F6. Ordre des algorithmes, un seul appel stderr, fenêtre de chronométrage exacte.
const COST: Record<Algo, [ms: number, line: string]> = {
  fast: [0.5, 'fast 0.500 ms\n'],
  iterative: [1.25, 'iterative 1.250 ms\n'],
  matrix: [2.125, 'matrix 2.125 ms\n'],
};

const EXECUTED: [args: string[], algos: Algo[]][] = [
  [['10'], ['fast']],
  [['--algo', 'iterative', '10'], ['iterative']],
  [['--algo', 'matrix', '10'], ['matrix']],
  [['--algo', 'all', '10'], ['fast', 'iterative', 'matrix']],
];

for (const [args, algos] of EXECUTED) {
  test(`PERF-TS-8 : --time ${args.join(' ')} exécute ${algos.join(' puis ')} et rapporte le coût de chacun`, () => {
    let now = 100;
    const calls: Algo[] = [];
    const { io, stderr } = harness({
      clock: () => now,
      fib: (n, algo) => {
        calls.push(algo);
        now += COST[algo][0];
        return fib(n, algo);
      },
    });
    assert.equal(run(['--time', ...args], io), 0);
    assert.deepEqual(calls, algos);
    assert.deepEqual(stderr, [algos.map((a) => COST[a][1]).join('')]);
  });
}

// La fenêtre du chronomètre d'un terme unique ne couvre ni l'encodage FIBC/--exp ni l'écriture stdout.
for (const fmt of ['bin', 'exp'] as const) {
  for (const [args, algos] of EXECUTED) {
    test(`PERF-TS-8 : --time --format ${fmt} ${args.join(' ')} exclut l’écriture stdout du chronomètre`, () => {
      let now = 100;
      const { io, stdout, stderr } = harness({
        clock: () => now,
        fib: (n, algo) => {
          now += COST[algo][0];
          return fib(n, algo);
        },
      });
      const slowWrite: Io = {
        ...io,
        stdout: {
          write: (chunk, encoding) => {
            now += 16;
            return io.stdout.write(chunk, encoding);
          },
        },
      };
      assert.equal(run(['--time', '--format', fmt, ...args], slowWrite), 0);
      assert.equal(stdout.length, 1);
      assert.deepEqual(stderr, [algos.map((a) => COST[a][1]).join('')]);
    });
  }
}

test('PERF-TS-8 : --time --list 10, A..B et n1,n2,... rapportent iterative / iterative / fast', () => {
  let now = 100;
  const h1 = harness({ clock: () => (now += 0.5) });
  assert.equal(run(['--time', '--list', '10'], h1.io), 0);
  assert.equal(now, 101);
  assert.deepEqual(h1.stderr, ['iterative 0.500 ms\n']);

  now = 200;
  const h2 = harness({ clock: () => (now += 0.5) });
  assert.equal(run(['--time', '--list', '5..10'], h2.io), 0);
  assert.equal(now, 201);
  assert.deepEqual(h2.stderr, ['iterative 0.500 ms\n']);
  const framesRange = decodeFibcStream(concatStdout(h2.stdout));
  assert.deepEqual(
    framesRange.map((f) => [f.n, f.value]),
    [5, 6, 7, 8, 9, 10].map((n) => [n, oracle(n)]),
  );

  now = 300;
  const h3 = harness({ clock: () => (now += 0.5) });
  assert.equal(run(['--time', '--list', '10,0,20'], h3.io), 0);
  assert.equal(now, 301);
  assert.deepEqual(h3.stderr, ['fast 0.500 ms\n']);
  const framesArb = decodeFibcStream(concatStdout(h3.stdout));
  assert.deepEqual(
    framesArb.map((f) => [f.n, f.value]),
    [10, 0, 20].map((n) => [n, oracle(n)]),
  );
});

test('PERF-TS-8 : l’horloge est appelée en méthode de l’Io, this compris', () => {
  const { io, stderr } = harness();
  const stateful = Object.assign(io, {
    now: 100,
    clock(this: { now: number }) {
      return (this.now += 0.5);
    },
  });
  assert.equal(run(['--time', '10'], stateful), 0);
  assert.deepEqual(stderr, ['fast 0.500 ms\n']);
});

// PERF-TS-9 : la CLI ne charge pas `performance` (ADR-0004).
const root = fileURLToPath(new URL('../..', import.meta.url));
const MARK = 'moduleLoadList:';
const HOOK =
  'data:text/javascript,' +
  encodeURIComponent(
    `import{writeSync}from'node:fs';process.on('exit',()=>writeSync(2,${JSON.stringify(MARK)}+JSON.stringify(process.moduleLoadList)+'\\n'))`,
  );
const onlyPerformance = (modules: string[]) => modules.filter((m) => /\b(perf_hooks|internal\/perf\/performance)$/.test(m));

function launch(args: string[], { stdout, status = 0 }: { stdout?: number; status?: number } = {}) {
  const start = process.hrtime.bigint();
  const r = spawnSync(process.execPath, ['--disable-warning=ExperimentalWarning', '--import', HOOK, ...args], {
    cwd: root,
    env: { ...process.env, NODE_OPTIONS: undefined },
    stdio: ['ignore', stdout ?? 'pipe', 'pipe'],
    timeout: 300_000,
  });
  const wall = Number(process.hrtime.bigint() - start) / 1e6;
  assert.ifError(r.error);
  assert.equal(r.status, status, r.stderr?.toString('latin1'));
  const stderrStr = r.stderr.toString('latin1');
  const at = stderrStr.lastIndexOf(MARK);
  assert.notEqual(at, -1, 'le crochet n’a rien écrit sur stderr');
  return {
    stdout: r.stdout ? new Uint8Array(r.stdout) : null,
    stderr: stderrStr.slice(0, at),
    modules: JSON.parse(stderrStr.slice(at + MARK.length)) as string[],
    wall,
  };
}

const CLI = join(root, 'ts', 'src', 'cli.ts');
const FIBC_10 = encodeSingleFibc(10, 55n);
const LIST_10_EXP = Array.from({ length: 11 }, (_, i) => formatExpBigInt(oracle(i), 7)).join('\n') + '\n';

const NO_PERF: [args: string[], checkStdout: (out: Uint8Array) => void, stderr: RegExp][] = [
  [['10'], (out) => assert.deepEqual(out, FIBC_10), /^$/],
  [['--time', '10'], (out) => assert.deepEqual(out, FIBC_10), /^fast \d+\.\d{3} ms\n$/],
  [['--time', '--exp', '10'], (out) => assert.equal(Buffer.from(out).toString('latin1'), '5.500000e+01\n'), /^fast \d+\.\d{3} ms\n$/],
  [['--time', '--format', 'none', '10'], (out) => assert.equal(out.length, 0), /^fast \d+\.\d{3} ms\n$/],
  [['--time', '--list', '--exp', '10'], (out) => assert.equal(Buffer.from(out).toString('latin1'), LIST_10_EXP), /^iterative \d+\.\d{3} ms\n$/],
  [['--time', '--algo', 'all', '10'], (out) => assert.deepEqual(out, FIBC_10), /^fast \d+\.\d{3} ms\niterative \d+\.\d{3} ms\nmatrix \d+\.\d{3} ms\n$/],
];

for (const [args, checkStdout, stderr] of NO_PERF) {
  test(`PERF-TS-9 : ${args.join(' ')} ne charge ni perf_hooks ni internal/perf/performance`, () => {
    const r = launch([CLI, ...args]);
    checkStdout(r.stdout!);
    assert.match(r.stderr, stderr);
    assert.deepEqual(onlyPerformance(r.modules), []);
  });
}

test('PERF-TS-9 : témoin, le crochet voit performance charger perf_hooks et internal/perf/performance', () => {
  const loaded = onlyPerformance(launch(['-e', 'performance.now()']).modules);
  assert.ok(loaded.some((m) => m.endsWith('perf_hooks')));
  assert.ok(loaded.some((m) => m.endsWith('internal/perf/performance')));
});

test('PERF-TS-9 : l’horloge réelle rend des millisecondes, de --time --algo iterative 100000 à son temps mural', () => {
  const r = launch([CLI, '--time', '--algo', 'iterative', '100000']);
  const m = /^iterative (\d+\.\d{3}) ms\n$/.exec(r.stderr);
  assert.ok(m, `ligne de durée inattendue : ${JSON.stringify(r.stderr)}`);
  const ms = Number(m[1]);
  assert.ok(ms > 0 && ms <= r.wall && ms >= r.wall / 20, `durée=${ms} ms, wall=${r.wall.toFixed(3)} ms`);
});

// PERF-TS-11 : accesseurs paresseux de processIo (--bogus et --format none n'ouvrent pas process.stdout).
const SYNC_WRITE_STREAM = /\binternal\/fs\/sync_write_stream$/;

function launchToFile(args: string[], status = 0) {
  const dir = mkdtempSync(join(tmpdir(), 'fib-perf-ts-11-'));
  const file = join(dir, 'stdout');
  const fd = openSync(file, 'w');
  try {
    const r = launch(args, { stdout: fd, status });
    return { ...r, stdout: new Uint8Array(readFileSync(file)) };
  } finally {
    closeSync(fd);
    rmSync(dir, { recursive: true, force: true });
  }
}

test('PERF-TS-11 : --bogus 5 et --format none 10 n’ouvrent pas process.stdout (sync_write_stream absent)', () => {
  const rErr = launchToFile([CLI, '--bogus', '5'], 2);
  assert.equal(rErr.stdout.length, 0);
  assert.match(rErr.stderr, /^fib: [\x20-\x7e]*\n$/);
  assert.deepEqual(rErr.modules.filter((m) => SYNC_WRITE_STREAM.test(m)), []);

  const rNone = launchToFile([CLI, '--format', 'none', '10'], 0);
  assert.equal(rNone.stdout.length, 0);
  assert.deepEqual(rNone.modules.filter((m) => SYNC_WRITE_STREAM.test(m)), []);
});

test('PERF-TS-11 : témoin, process.stdout vers un fichier charge internal/fs/sync_write_stream', () => {
  const loaded = launchToFile(['-e', 'process.stdout']).modules.filter((m) => SYNC_WRITE_STREAM.test(m));
  assert.ok(loaded.length > 0);
  assert.deepEqual(launchToFile(['-e', '0']).modules.filter((m) => SYNC_WRITE_STREAM.test(m)), []);
});

// PERF-TS-12 : processIo appelle les vraies entrées de la table algos.
const SPIED_INDEXES = [10, 1_000_000, 10_000_000_000];

function capture(stream: NodeJS.WriteStream) {
  const own = Object.hasOwn(stream, 'write');
  const original = stream.write;
  const chunks: unknown[] = [];
  stream.write = ((chunk: unknown) => {
    chunks.push(chunk);
    return true;
  }) as typeof stream.write;
  return {
    chunks,
    restore() {
      if (own) stream.write = original;
      else Reflect.deleteProperty(stream, 'write');
    },
  };
}

function runOnProcessIo(args: string[]) {
  const out = capture(process.stdout);
  const err = capture(process.stderr);
  try {
    return { code: run(args), stdout: out.chunks, stderr: err.chunks };
  } finally {
    err.restore();
    out.restore();
  }
}

for (const n of SPIED_INDEXES) {
  for (const [args, algos] of EXECUTED) {
    const options = args.slice(0, -1);
    test(`PERF-TS-12 : sous processIo, --time ${[...options, n].join(' ')} appelle ${algos.join(' puis ')} dans algos`, () => {
      const spies = table as Record<Algo, (n: number) => bigint>;
      const original = { ...spies };
      const called: Algo[] = [];
      let result;
      try {
        for (const name of Object.keys(COST) as Algo[]) {
          spies[name] = () => {
            called.push(name);
            return 1n;
          };
        }
        result = runOnProcessIo(['--time', ...options, String(n)]);
      } finally {
        Object.assign(spies, original);
      }
      assert.equal(result.code, 0);
      assert.deepEqual(concatStdout(result.stdout as (Uint8Array | string)[]), encodeSingleFibc(n, 1n));
      assert.equal(result.stderr.length, 1);
      const named = [...String(result.stderr[0]).matchAll(/^(\S+) \S+ ms$/gm)].map((m) => m[1]);
      assert.deepEqual(named, algos);
      assert.deepEqual(called, named);
    });
  }
}

// PERF-TS-17 : worker_threads n'est jamais chargé au démarrage ni sur les petits n.
const onlyWorker = (modules: string[]) => modules.filter((m) => /\b(worker_threads|internal\/worker)$/.test(m));

for (const [args] of NO_PERF) {
  test(`PERF-TS-17 : ${args.join(' ')} ne charge ni worker_threads ni internal/worker`, () => {
    const r = launch([CLI, ...args]);
    assert.deepEqual(onlyWorker(r.modules), []);
  });
}

test('PERF-TS-17 : témoin, le crochet voit node:worker_threads chargé via process.getBuiltinModule', () => {
  const loaded = onlyWorker(launch(['-e', "process.getBuiltinModule('node:worker_threads')"]).modules);
  assert.ok(loaded.length > 0);
});

// PERF-TS-18 : grammaire complète, USAGE exact, bornes MAX_TERM / MAX_LIST, options --format / --exp / --precision / --list.
test('PERF-TS-18 : USAGE exact, bornes, précédence --exp/--format, --precision et erreurs ASCII pures', () => {
  assert.equal(MAX_TERM, 10_000_000_000);
  assert.equal(MAX_LIST, 100_000);
  assert.equal(
    USAGE,
    `usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
`,
  );

  // --help / -h l'emporte partout.
  for (const helpArgs of [['--help'], ['-h'], ['--algo', '--help'], ['--format', '-h'], ['--bogus', '--help']]) {
    const h = harness();
    assert.equal(run(helpArgs, h.io), 0);
    assert.equal(stdoutText(h.stdout), USAGE);
    assert.deepEqual(h.stderr, []);
  }

  // Précédence dernier-gagnant entre --exp et --format, et --precision.
  const hExpThenBin = harness();
  assert.equal(run(['--exp', '--format', 'bin', '10'], hExpThenBin.io), 0);
  assert.deepEqual(concatStdout(hExpThenBin.stdout), FIBC_10);

  const hBinThenExp = harness();
  assert.equal(run(['--format=bin', '--exp', '--precision=1', '10'], hBinThenExp.io), 0);
  assert.equal(stdoutText(hBinThenExp.stdout), '6e+01\n');

  const hExpPrec = harness();
  assert.equal(run(['--format', 'exp', '--precision', '3', '--precision=10', '100'], hExpPrec.io), 0);
  assert.equal(stdoutText(hExpPrec.stdout), `${formatExpBigInt(oracle(100), 10)}\n`);

  const hNone = harness();
  assert.equal(run(['--exp', '--format=none', '10'], hNone.io), 0);
  assert.deepEqual(hNone.stdout, []);

  // Liste arbitraire en --exp + borne exacte MAX_LIST + 1 (acceptée en --format none) et MAX_LIST + 2 (rejetée en code 2).
  const hArbExp = harness();
  assert.equal(run(['--list', '--exp', '--precision', '4', '0,10,100'], hArbExp.io), 0);
  assert.equal(
    stdoutText(hArbExp.stdout),
    `0\n${formatExpBigInt(oracle(10), 4)}\n${formatExpBigInt(oracle(100), 4)}\n`,
  );
  const hMaxArb = harness({ fib: () => 0n });
  const maxArbSpec = `${'0,'.repeat(MAX_LIST)}0`;
  assert.equal(run(['--list', '--format', 'none', maxArbSpec], hMaxArb.io), 0);
  assert.deepEqual(hMaxArb.stdout, []);
  assert.deepEqual(hMaxArb.stderr, []);

  // Toutes les erreurs d'usage : code 2, stdout vide, 1 ligne ASCII 0x20..0x7E sur stderr.
  const BAD_CASES: string[][] = [
    ['10000000001'],
    ['0'.repeat(40) + '10000000001'],
    ['99999999999999999999'],
    ['--list', '100001'],
    ['--list', '0..100001'],
    ['--list', '10..5'],
    ['--list', '1..2..3'],
    ['--list', '1..'],
    ['--list', '..5'],
    ['--list', '1,2..5'],
    ['--list', '1,,2'],
    ['--list', '1,'],
    ['--list', ',1'],
    ['--list', '10000000001,1'],
    ['--list', `${'0,'.repeat(MAX_LIST + 1)}0`],
    ['--list', '10000000000..10000000001'],
    ['--list', '--algo', 'fast', '10'],
    ['--format'],
    ['--format', 'dec'],
    ['--format=txt', '10'],
    ['--exp=1', '10'],
    ['--list=10'],
    ['--time=1', '10'],
    ['--precision'],
    ['--precision', '0', '10'],
    ['--precision', '35', '10'],
    ['--precision=-1', '10'],
    ['--precision=+7', '10'],
    ['--precision=abc', '10'],
    ['--algo'],
    ['--algo', 'étoile', '10'],
    [],
    ['1', '2'],
  ];
  for (const bad of BAD_CASES) {
    const { io, stdout, stderr } = harness();
    assert.equal(run(bad, io), 2, `devrait sortir en 2 : ${JSON.stringify(bad)}`);
    assert.deepEqual(stdout, [], `stdout non vide pour ${JSON.stringify(bad)}`);
    assert.equal(stderr.length, 1, `1 appel stderr attendu pour ${JSON.stringify(bad)}`);
    assert.match(stderr[0], /^fib: [\x20-\x7e]+\n$/, `stderr hors ASCII F10/X-4 : ${JSON.stringify(stderr[0])}`);
  }
});

// PERF-TS-19 : diffusion tamponnée 64 Kio (writeFibcBase26 > 64 Kio), comparaison mixte BinarySink/BigInt F3 et garde F6.
test('PERF-TS-19 : diffusion FIBC base 2^26 > 64 Kio, comparaison mixte BinarySink/BigInt et F6', () => {
  assert.equal(STREAM_BUF_SIZE, 64 * 1024);

  // 30 000 limbes base 2^26 = 780 000 bits = 97 504 octets (> 64 Kio) : diffusé en >= 2 paquets <= 64 Kio.
  const bigLimbs = new Uint32Array(30_000);
  bigLimbs[0] = 0x1234567;
  bigLimbs[29_999] = 0x2abcdef;
  const chunks: Uint8Array[] = [];
  const w = new BufferedWriter({
    write(chunk) {
      chunks.push(typeof chunk === 'string' ? Buffer.from(chunk, 'latin1') : chunk);
    },
  });
  writeFibcBase26(w, 1_000_000, bigLimbs, bigLimbs.length);
  w.flush();
  assert.ok(chunks.length >= 2, 'une trame > 64 Kio doit être diffusée en plusieurs paquets');
  for (const c of chunks) assert.ok(c.length <= STREAM_BUF_SIZE);
  const full = new Uint8Array(Buffer.concat(chunks));
  const decoded = decodeFibcStream(full);
  assert.equal(decoded.length, 1);
  assert.equal(decoded[0].n, 1_000_000);
  assert.equal(decoded[0].bitLen, 29_999 * 26 + 26);
  assert.equal(decoded[0].value, (BigInt(0x2abcdef) << BigInt(29_999 * 26)) | BigInt(0x1234567));

  // Comparaison mixte --algo all : BinarySink base 2^26 (avec limbe haut nul) vs BigInt -> concordance (0) et discordance (3).
  const expectedVal = (45n << 26n) | 123n;
  const okHarness = harness({
    fib: (_n, algo, out) => {
      if (algo === 'iterative') return expectedVal;
      if (out !== undefined) {
        out.limbs = algo === 'fast' ? new Uint32Array([123, 45, 0]) : new Uint32Array([123, 45]);
        out.len = out.limbs.length;
        out.limbBits = 26;
      }
      return 0n;
    },
  });
  assert.equal(run(['--algo', 'all', '10'], okHarness.io), 0);
  assert.deepEqual(concatStdout(okHarness.stdout), encodeSingleFibc(10, expectedVal));

  // Même chose en --exp + garde F6 sur BinarySink (formatage et écriture hors chronomètre).
  let now = 100;
  const timedBin = harness({
    clock: () => now,
    fib: (_n, algo, out) => {
      now += COST[algo][0];
      if (out !== undefined) {
        out.limbs = new Uint32Array([123, 45]);
        out.len = 2;
        out.limbBits = 26;
      }
      return 0n;
    },
  });
  const slowBinIo: Io = {
    ...timedBin.io,
    stdout: {
      write: (chunk, enc) => {
        now += 16;
        return timedBin.io.stdout.write(chunk, enc);
      },
    },
  };
  assert.equal(run(['--time', '--exp', '10'], slowBinIo), 0);
  assert.equal(stdoutText(timedBin.stdout), `${formatExpBigInt(expectedVal, 7)}\n`);
  assert.deepEqual(timedBin.stderr, [COST.fast[1]]);

  const badHarness = harness({
    fib: (_n, algo, out) => {
      if (algo === 'iterative') return expectedVal + 1n;
      if (out !== undefined) {
        out.limbs = new Uint32Array([123, 45]);
        out.len = 2;
        out.limbBits = 26;
      }
      return 0n;
    },
  });
  assert.equal(run(['--time', '--algo', 'all', '10'], badHarness.io), 3);
  assert.deepEqual(badHarness.stdout, []);
  assert.equal(badHarness.stderr.length, 1);
  assert.match(badHarness.stderr[0], /^fib: discordance/);
});
