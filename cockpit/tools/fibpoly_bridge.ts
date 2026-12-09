// Optional read-only TypeScript bridge for FibPolyglotte `bench.ts` and `echelle.ts` (Task 30, Q03).
// Strictly read-only: imports only exported functions from bench.ts, echelle.ts, and lancement.ts.
// NEVER imports differentiel.ts (which exports no symbols and remains 100% CLI).
// NEVER writes to FibPolyglotte/ or implements --nettoyer (K10: --nettoyer runs exclusively via bench.ts).
// Requires Node >= 24.2 (native TypeScript execution + import.meta.main).
import { basename } from 'node:path';
import {
  abPairs,
  measure,
  paired,
  parseArgs as parseBenchArgs,
  rounds,
} from '../../FibPolyglotte/contracts/bench.ts';
import {
  checkParity,
  evaluateRun,
  MOD_PRIMES,
  parseArgs as parseEchelleArgs,
  StreamVerifier,
  TARGETS,
  type RunVerdict,
  type StreamSummary,
} from '../../FibPolyglotte/contracts/echelle.ts';
import {
  build,
  extract,
  launch,
  launchStream,
  present,
  resolve,
  REVISIONS,
  type StreamResult,
} from '../../FibPolyglotte/contracts/lancement.ts';

// Fixed scenario order matching FibPolyglotte/contracts/bench.ts `SCENARIOS`.
const BENCH_SCENARIO_NAMES: readonly string[] = [
  'petit (10)',
  'terme (100000, fast)',
  'terme (1000000, fast)',
  'terme (999999, fast)',
  'matrix 100000',
  'iterative 100000',
  'all 100000',
  'liste 10000 (bin)',
  'liste 10000 (exp)',
  'liste 10000 (none)',
];

const SCALE_LABELS: Readonly<Record<string, string>> = {
  '1000000': '1M',
  '10000000': '10M',
  '100000000': '100M',
  '1000000000': '1B',
  '10000000000': '10B',
};

function median(xs: readonly number[]): number {
  const s = [...xs].sort((a, b) => a - b);
  const h = s.length >> 1;
  return s.length % 2 === 1 ? s[h] : (s[h - 1] + s[h]) / 2;
}

function round1(x: number): number {
  return Math.round(x * 10) / 10;
}

type BridgeEchelleCell = {
  n: string;
  scale_label: string;
  target: string;
  ok: boolean;
  status: 'PASS' | 'FAIL';
  errors?: string[];
  calc_ms: number | null;
  wall_ms: number;
  badges: {
    f2000_ok: boolean;
    mod_1e9p7_ok: boolean;
    mod_998244353_ok: boolean;
    low64_ok: boolean;
    bitlen_ok: boolean;
    exp_ok?: boolean;
  };
  bitlen: string;
  low64: string;
  sha256: string;
  r_f2000: string;
  r_mod1: string;
  r_mod2: string;
};

async function runEchelleBridge(args: readonly string[]): Promise<number> {
  let parsed: ReturnType<typeof parseEchelleArgs>;
  try {
    parsed = parseEchelleArgs(args);
  } catch (e) {
    console.error(`fibpoly_bridge: ${(e as Error).message}`);
    return 2;
  }

  const available = present();
  const ids = parsed.ids.length ? parsed.ids : available;
  const missing = ids.filter((id) => !available.includes(id));
  if (missing.length > 0) {
    console.error(`fibpoly_bridge: implémentation absente : ${missing.join(', ')}`);
    return 1;
  }
  if (ids.length === 0) {
    console.error('fibpoly_bridge: aucune implémentation présente');
    return 1;
  }

  for (const id of ids) build(id);

  let allOk = true;
  const cells: BridgeEchelleCell[] = [];
  const summaries: {
    n: string;
    scale_label: string;
    bitlen: string;
    parity_ok: boolean;
    parity_detail: string;
    sha256?: string;
  }[] = [];

  const [mod1, mod2] = MOD_PRIMES;

  for (const target of parsed.targets) {
    const verdicts: RunVerdict[] = [];
    for (const id of ids) {
      const verifier = new StreamVerifier();
      let result: StreamResult | undefined;
      let launchError: string | undefined;
      try {
        result = await launchStream(id, ['--time', String(target.n)], (buf) => verifier.update(buf));
      } catch (e) {
        launchError = e instanceof Error ? e.message : String(e);
      }
      const summary: StreamSummary = verifier.finish();
      let verdict: RunVerdict;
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

      let expOk: boolean | undefined;
      if (verdict.ok && target.n <= 10_000_000) {
        const expRun = launch(id, ['--exp', String(target.n)]);
        expOk = expRun.code === 0 && expRun.out === `${target.exp7}\n`;
        if (!expOk) {
          verdict = {
            ...verdict,
            ok: false,
            errors: [
              ...verdict.errors,
              `--exp : attendu ${JSON.stringify(`${target.exp7}\n`)}, reçu ${JSON.stringify(expRun.out)}`,
            ],
          };
        }
      }

      verdicts.push(verdict);
      const nStr = String(target.n);
      const hasFormatErr = summary.formatError !== undefined;
      const errList = [...verdict.errors];

      cells.push({
        n: nStr,
        scale_label: SCALE_LABELS[nStr] ?? '',
        target: id,
        ok: verdict.ok,
        status: verdict.ok ? 'PASS' : 'FAIL',
        errors: errList.length > 0 ? errList : undefined,
        calc_ms: verdict.calcMs ?? null,
        wall_ms: verdict.wallMs,
        badges: {
          f2000_ok: !hasFormatErr && (target.n % 2000 !== 0 || summary.rF2000 === 0n),
          mod_1e9p7_ok: !hasFormatErr && !errList.some((e) => e.includes(String(mod1))),
          mod_998244353_ok: !hasFormatErr && !errList.some((e) => e.includes(String(mod2))),
          low64_ok: !hasFormatErr && summary.low64 === target.low64,
          bitlen_ok: !hasFormatErr && summary.bitlen === target.bitlen,
          ...(expOk !== undefined ? { exp_ok: expOk } : {}),
        },
        bitlen: summary.bitlen.toString(10),
        low64: `0x${summary.low64.toString(16)}`,
        sha256: summary.sha256,
        r_f2000: summary.rF2000.toString(10),
        r_mod1: summary.rMod1.toString(10),
        r_mod2: summary.rMod2.toString(10),
      });
    }

    const parity = checkParity(verdicts);
    if (!parity.ok || verdicts.some((v) => !v.ok)) allOk = false;
    const nStr = String(target.n);
    summaries.push({
      n: nStr,
      scale_label: SCALE_LABELS[nStr] ?? '',
      bitlen: target.bitlen.toString(10),
      parity_ok: parity.ok,
      parity_detail: parity.detail,
      ...(parity.sha256 ? { sha256: parity.sha256 } : {}),
    });
  }

  const payload = {
    kind: 'echelle',
    source: 'ts_bridge',
    global_pass: allOk,
    global_verdict: allOk ? 'PASS (100 % certifié)' : 'FAIL',
    cells,
    summaries,
  };
  process.stdout.write(`${JSON.stringify(payload)}\n`);
  return allOk ? 0 : 1;
}

function runBenchBridge(args: readonly string[]): number {
  if (args.includes('--nettoyer')) {
    console.error('fibpoly_bridge: --nettoyer interdit via le pont (utiliser exclusivement node contracts/bench.ts --nettoyer)');
    return 2;
  }

  let parsed: ReturnType<typeof parseBenchArgs>;
  try {
    parsed = parseBenchArgs(args);
  } catch (e) {
    console.error(`fibpoly_bridge: ${(e as Error).message}`);
    return 2;
  }

  const ids = parsed.ids.length ? parsed.ids : present();
  if (ids.length === 0) {
    console.error('fibpoly_bridge: aucune implémentation présente');
    return 1;
  }

  if (parsed.ref === undefined) {
    const perTarget = new Map<string, { wall: number; calc: number }[][]>();
    for (const id of ids) {
      build(id);
      perTarget.set(id, rounds(parsed.runs, (_, scenarioArgs) => measure(id, scenarioArgs)));
    }
    const standardRows = BENCH_SCENARIO_NAMES.map((scenario, idx) => ({
      scenario,
      entries: ids.map((id) => {
        const samples = perTarget.get(id)![idx];
        return {
          target: id,
          wall_ms: round1(median(samples.map((x) => x.wall))),
          compute_ms: round1(median(samples.map((x) => x.calc))),
        };
      }),
    }));

    const payload = {
      kind: 'bench',
      source: 'ts_bridge',
      mode: 'standard',
      wall_only: false,
      effective_runs: parsed.runs,
      targets: ids,
      standard_rows: standardRows,
    };
    process.stdout.write(`${JSON.stringify(payload)}\n`);
    return 0;
  }

  let rev: string;
  try {
    rev = extract(resolve(parsed.ref, ids), REVISIONS);
  } catch (e) {
    console.error(`fibpoly_bridge: ${(e as Error).message}`);
    return 1;
  }

  const requestedRuns = parsed.runs;
  const effectiveRuns = requestedRuns + (requestedRuns % 2);
  const roundedEven = effectiveRuns !== requestedRuns;

  const abTargets = ids.map((id) => {
    build(id);
    build(id, rev);
    const pairs = abPairs(id, effectiveRuns, rev);
    const rows = pairs.map((p, idx) => {
      const e = paired(p);
      const pct = e.a === 0 ? 0 : (100 * e.d) / e.a;
      return {
        scenario: BENCH_SCENARIO_NAMES[idx] ?? `scenario_${idx}`,
        median_a_ms: round1(e.a),
        median_b_ms: round1(e.b),
        median_diff_ms: round1(e.d),
        percent_diff: round1(pct),
        faster_count: e.faster,
        total_pairs: p.length,
        compute_ms: null, // Q18: wall-only
      };
    });
    return { target: id, rows };
  });

  const payload = {
    kind: 'bench',
    source: 'ts_bridge',
    mode: 'ab',
    wall_only: true,
    requested_runs: requestedRuns,
    effective_runs: effectiveRuns,
    rounded_even: roundedEven,
    targets: ids,
    ref: parsed.ref,
    ref_sha7: basename(rev).slice(0, 7),
    ab_targets: abTargets,
  };
  process.stdout.write(`${JSON.stringify(payload)}\n`);
  return 0;
}

async function main(argv: readonly string[]): Promise<number> {
  if (argv.length === 0) {
    console.error('fibpoly_bridge: usage: node tools/fibpoly_bridge.ts <bench|echelle|--check> [args...]');
    return 2;
  }

  const [kind, ...rest] = argv;
  if (kind === '--check') {
    process.stdout.write(
      `${JSON.stringify({
        ok: true,
        kinds: ['bench', 'echelle'],
        scales: TARGETS.map((t) => String(t.n)),
      })}\n`,
    );
    return 0;
  }
  if (kind === 'bench') {
    return runBenchBridge(rest);
  }
  if (kind === 'echelle') {
    return await runEchelleBridge(rest);
  }
  console.error(`fibpoly_bridge: type non supporté ${JSON.stringify(kind)} (seuls "bench" et "echelle" sont autorisés; "differentiel" reste 100 % CLI)`);
  return 2;
}

if (import.meta.main === undefined) {
  console.error('fibpoly_bridge: Node >= 24.2 requis (import.meta.main est absent)');
  process.exitCode = 2;
} else if (import.meta.main) {
  main(process.argv.slice(2)).then(
    (code) => {
      process.exitCode = code;
    },
    (e: unknown) => {
      console.error(`fibpoly_bridge: ${e instanceof Error ? e.message : String(e)}`);
      process.exitCode = 1;
    },
  );
}
