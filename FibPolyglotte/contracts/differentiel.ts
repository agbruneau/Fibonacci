// Boucle différentielle : un outil de recherche (étape 9, `diagnosing-bugs`), hors de `npm run check` et de `npm run contract`
// (ADR-0001, HAR-6). Elle lance les implémentations présentes sur les mêmes entrées, puis regroupe celles dont les sorties diffèrent.
// Elle ne dit jamais laquelle a raison, ne lit pas l'oracle et ne fournit aucun attendu : un écart (CONTEXT.md) se tranche par le
// PRD § 4, puis par un cas du catalogue. Elle compare les implémentations d'une même révision, jamais deux révisions d'une même.
// Usage : node contracts/differentiel.ts [go|rust|ts|py …] [--dimension grammaire|valeurs|environnement|descripteurs]…
//         [--jetons K] [--revision REF]
// Code 0 sans écart, 1 avec au moins un écart, 2 pour une erreur d'usage, 3 si le témoin rougit, si la sélection ne produit aucune
// entrée ou si une extraction, un build ou un lancement échoue : le code 1 est le seul verdict.
// Hors contrat, donc hors de la boucle (PRD § 4) : un stdout fermé ou dont l'écriture échoue, un argument qui n'est pas de l'Unicode
// valide, les limites de ressources, les flux fusionnés. Leurs écarts sont permis, et aucune entrée ne les provoque.
import assert from 'node:assert/strict';
import { basename } from 'node:path';
import { build, decimalInt, extract, IDS, launch, present, resolve, REVISIONS, revisionArg, shown, type LaunchOptions } from './lancement.ts';

type Run = ReturnType<typeof launch>;

// Une entrée : les arguments de la CLI, et l'état dans lequel la lancer.
type Entry = { args: string[]; env?: LaunchOptions['env']; stderrClosed?: boolean };

// Ce que F10 interdit à stderr (et à stdout en mode texte/aide/--exp) : uniquement l'ASCII imprimable (0x20 à 0x7E)
// et `\n`, que le découpage par ligne a déjà retiré. Les flux se lisent en latin1 : un octet égale un caractère.
const BREACHES_F10 = /[^\x20-\x7e]/;

// Ce que le contrat fixe d'une exécution : le code, stdout à l'octet (trames binaires FIBC v1 ou texte --exp/--help)
// et stderr ligne à ligne. Le texte qui suit `fib: ` est libre (F9), mais marqué s'il enfreint F10 (X-4).
// La valeur d'une durée varie par nature : elle est masquée, et l'algorithme chronométré reste (F6).
function project({ code, out, err }: Pick<Run, 'code' | 'out' | 'err'>): string {
  const line = (l: string) => {
    if (l.startsWith('fib: ')) return BREACHES_F10.test(l) ? 'fib: … (hors F10)' : 'fib: …';
    return l.replace(/^(fast|iterative|matrix) [0-9]+\.[0-9]{3} ms$/, '$1 … ms');
  };
  return JSON.stringify([code, out, err.split('\n').map(line)]);
}

// Les implémentations regroupées par projection identique, dans l'ordre du PRD § 5 : les groupes par leur premier membre, et
// chaque groupe dans cet ordre. Aucun groupe n'est la référence, pas même le plus nombreux ni celui de la première implémentation.
function group(projections: ReadonlyMap<string, string>): string[][] {
  const groups = new Map<string, string[]>();
  for (const id of IDS) {
    const p = projections.get(id);
    if (p !== undefined) groups.set(p, [...(groups.get(p) ?? []), id]);
  }
  return [...groups.values()];
}

// Plus d'un groupe : un écart.
const hasGap = (groups: readonly string[][]) => groups.length > 1;

// Le témoin, joué avant chaque recherche.
function witness(): void {
  const p = (code: number | null, out: string, err: string) => project({ code, out, err });
  assert.equal(p(2, '', 'fib: a\n'), p(2, '', 'fib: b\n'), 'le texte qui suit fib: est libre (F9)');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: \x1b[31ma\n'), 'mais il est marqué hors F10 : ESC');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: \xe9\n'), 'un octet de plus de 127');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\r\n'), 'un retour chariot');
  assert.equal(p(2, '', 'fib: \xe9\n'), p(2, '', 'fib: \xe8\n'), 'le marqueur tient lieu de texte');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\tb\n'), 'une tabulation : X-4 la refuse, elle est marquée');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\x07\n'), 'BEL, un caractère de contrôle');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\x7f\n'), 'DEL, que 0x7E borne');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\x00\n'), 'NUL, le premier caractère de contrôle');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\x01\n'), 'SOH, juste après NUL');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\x1f\n'), 'US, le dernier avant l’espace (0x20)');
  assert.equal(p(2, '', 'fib: a\n'), p(2, '', 'fib:  ~\n'), 'les bornes de X-4, l’espace (0x20) et le tilde (0x7E), restent du texte libre');
  assert.equal(p(2, '', 'fib: \xe9\n'), p(2, '', 'fib: \x1b[0m\r\xe8\xe8\n'), 'une infraction à F10 vaut une autre : le marqueur est le même');
  assert.equal(p(2, '', 'fib: \xe9\n'), p(2, '', 'fib: a\tb\x7f\x01\n'), 'la tabulation, DEL et les autres caractères de contrôle comme un octet de plus de 127');
  assert.equal(p(0, 'FIBC\x01\x00', 'fast 0.010 ms\n'), p(0, 'FIBC\x01\x00', 'fast 1.250 ms\n'), 'la valeur d’une durée varie (F6)');
  assert.notEqual(p(0, 'FIBC\x01\x00', 'fast 0.010 ms\n'), p(0, 'FIBC\x01\x00', 'matrix 0.010 ms\n'), 'mais l’algorithme chronométré compte');
  assert.notEqual(p(0, 'FIBC\x01\x00', 'fast 0.010 ms\n'), p(0, 'FIBC\x01\x00', 'fast 0.01 ms\n'), 'et le format : trois décimales');
  assert.notEqual(p(0, 'FIBC\x01\x00', 'fast 0.010 ms\n'), p(0, 'FIBC\x01\x00', 'fast 0.010 ms\niterative 0.010 ms\n'), 'et le nombre de lignes');
  assert.notEqual(p(0, '5.500000e+01\n', ''), p(0, '5.500000e+01', ''), 'stdout se compare à l’octet : la fin de ligne');
  assert.notEqual(p(0, 'FIBC\x01\x00', ''), p(0, 'FIBC\x02\x00', ''), 'stdout binaire se compare à l’octet');
  assert.notEqual(p(2, '', 'fib: a\n'), p(1, '', 'fib: a\n'), 'le code compte');
  assert.notEqual(p(0, 'x', ''), p(0, '', 'x'), 'stdout et stderr restent distincts');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\nfib: b\n'), 'stderr se compare ligne à ligne : une seule ligne fib: (F9)');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a'), 'stderr aussi garde la fin de ligne (F10)');
  assert.notEqual(p(2, '', 'fib: a\n'), p(2, '', 'fib: a\n\n'), 'stderr : une ligne vide de trop');
  assert.notEqual(p(0, 'x', 'trace x\n'), p(0, 'x', 'trace y\n'), 'hors fib: et durées, une ligne se compare au texte');

  const odd = new Map([['go', 'x'], ['rust', 'y'], ['ts', 'y'], ['py', 'y']]);
  assert.deepEqual(group(odd), [['go'], ['rust', 'ts', 'py']], 'un écart rend chaque groupe, la majorité comme les autres');
  const three = new Map([['py', 'y'], ['ts', 'z'], ['rust', 'y'], ['go', 'x']]);
  assert.deepEqual(group(three), [['go'], ['rust', 'py'], ['ts']], 'l’ordre du PRD § 5, non celui des insertions, et aucune référence');
  assert.deepEqual(group(new Map([...three].reverse())), group(three), 'le verdict ne dépend pas de l’ordre des lancements');
  const agree = new Map([['go', 'x'], ['py', 'x']]);
  assert.deepEqual(group(agree), [['go', 'py']], 'un accord est un seul groupe');
  assert.ok(hasGap(group(odd)) && hasGap(group(three)) && !hasGap(group(agree)), 'un écart, c’est plus d’un groupe');

  let built = 0;
  const counted = new Proxy(['a', 'b'], { get: (target, key, receiver) => (key === 'map' && built++, Reflect.get(target, key, receiver)) });
  assert.deepEqual([...grammar(2, counted)].map(({ args }) => args.join('')), ['', 'a', 'b', 'aa', 'ab', 'ba', 'bb'], 'toutes les suites de 0 à K jetons, par longueur');
  assert.equal(built, 3, 'le niveau K + 1 est construit pour rien');
  assert.deepEqual([...grammar(0, ['a', 'b'])].map(({ args }) => args), [[]], 'K = 0 : la seule suite vide');

  assert.throws(() => selection(['descripteurs'], 2, 'win32'), /aucune entrée/, 'une sélection sans entrée doit échouer, non sortir en « sans écart »');
  assert.equal(selection(['descripteurs'], 2, 'linux')[0][1].length, SHORT_ARGS.length, 'les descripteurs jouent les lignes de commande courtes, sous POSIX');
  assert.ok(selection(['descripteurs'], 2, 'linux')[0][1].every((entry) => entry.stderrClosed === true), 'les descripteurs ferment le fd 2 (CLI-V04)');
  assert.deepEqual(selection([], 2, 'win32').map(([name, entries]) => [name, entries.length > 0]), [['grammaire', true], ['valeurs', true], ['environnement', true], ['descripteurs', false]], 'par défaut, une dimension vide ne rougit pas');
  assert.deepEqual(selection(['descripteurs', 'valeurs'], 2, 'win32').map(([name]) => name), ['descripteurs', 'valeurs'], 'une dimension vide parmi d’autres ne rougit pas');

  const refused = (args: string[], message: RegExp, why: string) => assert.throws(() => parseArgs(args), message, why);
  assert.deepEqual(parseArgs([]), { ids: [], dimensions: [], tokens: 2, ref: undefined }, 'sans argument : les implémentations présentes, toutes les dimensions, K = 2');
  assert.equal(parseArgs(['--jetons', '0']).tokens, 0, '--jetons 0 est permis : la seule suite vide');
  assert.equal(parseArgs(['--jetons', '3']).tokens, 3, '--jetons rend son entier');
  for (const value of ['', '-1', '2.5', '1e3', '0x10', ' 3', 'abc', '9007199254740993']) refused(['--jetons', value], /--jetons demande/, `--jetons ${JSON.stringify(value)} accepté`);
  refused(['--jetons'], /--jetons demande .*aucune valeur/, '--jetons sans valeur accepté');
  assert.equal(parseArgs(['--revision', 'HEAD~1']).ref, 'HEAD~1', '--revision rend sa révision');
  for (const value of ['', '-x', '--help']) refused(['--revision', value], /--revision demande/, `--revision ${JSON.stringify(value)} accepté`);
  refused(['--revision'], /--revision demande .*aucune valeur/, '--revision sans valeur accepté');
  assert.deepEqual(parseArgs(['py', 'go', 'py', '--dimension', 'valeurs', '--dimension', 'valeurs']).ids, ['py', 'go'], 'un identifiant répété ne compte qu’une fois');
  refused(['--dimension', 'x'], /--dimension demande/, 'une dimension inconnue acceptée');
  refused(['perl'], /implémentation inconnue/, 'un identifiant inconnu accepté');
  refused([''], /implémentation inconnue : ""/, 'un argument vide est cité clairement');
  refused(['--bogus'], /option inconnue/, 'une option inconnue acceptée');
  for (const args of [['go'], ['go', 'go'], ['py', '--revision', 'HEAD'], ['--dimension', 'valeurs', 'ts']]) refused(args, /au moins deux implémentations/, `${args.join(' ')} : une seule implémentation acceptée`);
  assert.deepEqual(parseArgs(['go', 'py']).ids, ['go', 'py'], 'deux implémentations suffisent');
  assert.ok(TERMS.includes(10_000_000_001) && !TERMS.includes(1_000_001), 'TERMS doit tester la borne 10_000_000_001 (ADR-0005)');
}

// Les jetons de la grammaire (binaire FIBC v1, --exp, --format, --precision, --list N|A..B|n1,n2) : toutes les suites de 0 à K jetons.
const TOKENS = [
  '5', '007', '', 'abc', '-1', '-', '--', '-h', '--help', '--list', '--time',
  '--algo', '--algo=fast', '--algo=', 'all', 'matrix', 'FAST',
  '--exp', '--format=exp', '--format=none', '--precision=1', '1..5', '0,5', '--bogus', '100001',
];

function* grammar(k: number, tokens: readonly string[] = TOKENS): Generator<Entry> {
  let sequences: string[][] = [[]];
  for (let length = 0; length <= k; length++) {
    for (const args of sequences) yield { args };
    if (length < k) sequences = sequences.flatMap((s) => tokens.map((t) => [...s, t]));
  }
}

// Autour des bornes (F8 : 10 000 000 001 hors-borne sans lancer F(10B)) et des frontières binaires :
// uint64 (93/94), uint128 (185/186 pour --exp O(1)), 2000, 10 000, 100 000, 999 999, 1 000 000.
const TERMS = [0, 1, 2, 3, 10, 16, 92, 93, 94, 184, 185, 186, 1000, 2000, 10_000, 100_000, 999_999, 1_000_000, 10_000_000_001];
const LIST_SPECS = ['0', '1', '2', '93', '94', '2000', '10000', '100001', '10..20', '92..95', '1000..1005', '0,1,10,93,94,1000', '20..10', '1,,2'];

function* values(): Generator<Entry> {
  for (const n of TERMS) {
    for (const algo of n <= 100_000 ? ['fast', 'matrix', 'iterative', 'all'] : ['fast', 'matrix']) {
      yield { args: ['--algo', algo, String(n)] };
    }
    if (n <= 1_000_000) {
      yield { args: ['--exp', String(n)] };
      yield { args: ['--exp', '--precision', '1', String(n)] };
      yield { args: ['--exp', '--precision', '17', String(n)] };
      yield { args: ['--format', 'none', String(n)] };
    }
  }
  for (const spec of LIST_SPECS) {
    yield { args: ['--list', spec] };
    yield { args: ['--list', '--exp', spec] };
  }
}

const SHORT_ARGS = [['10'], ['--exp', '10'], ['--time', '50'], ['--time', '--algo', 'all', '50'], ['--list', '3'], ['--help'], ['--bogus', '5'], []];
const ENVS: NonNullable<LaunchOptions['env']>[] = [
  { LANG: 'fr_CA.UTF-8', LC_ALL: 'fr_CA.UTF-8', LC_NUMERIC: 'fr_CA.UTF-8' },
  { LC_ALL: 'C' },
  { PYTHONIOENCODING: 'utf-16' },
  { PYTHONUTF8: '1' },
  { FORCE_COLOR: '1', CLICOLOR_FORCE: '1', PYTHON_COLORS: '1', NO_COLOR: undefined },
  { NO_COLOR: '1' },
  { TERM: 'dumb' },
  { TZ: 'Pacific/Kiritimati' },
];

function* environment(): Generator<Entry> {
  for (const env of ENVS) for (const args of SHORT_ARGS) yield { args, env };
}

function* descriptors(platform: NodeJS.Platform): Generator<Entry> {
  if (platform !== 'win32') for (const args of SHORT_ARGS) yield { args, stderrClosed: true };
}

const DIMENSIONS: Record<string, (tokens: number, platform: NodeJS.Platform) => Iterable<Entry>> = {
  grammaire: (tokens) => grammar(tokens),
  valeurs: () => values(),
  environnement: () => environment(),
  descripteurs: (_, platform) => descriptors(platform),
};

function selection(dimensions: readonly string[], tokens: number, platform: NodeJS.Platform = process.platform): [name: string, entries: Entry[]][] {
  const chosen = (dimensions.length ? dimensions : Object.keys(DIMENSIONS)).map((name): [string, Entry[]] => [name, [...DIMENSIONS[name](tokens, platform)]]);
  if (chosen.every(([, entries]) => entries.length === 0)) {
    throw new Error(`la sélection (${chosen.map(([name]) => name).join(', ')}) ne produit aucune entrée sous ${platform} : les descripteurs sont POSIX seulement`);
  }
  return chosen;
}

const previewOut = (out: string): string => {
  if (out.startsWith('FIBC')) return `hex:${Buffer.from(out, 'latin1').subarray(0, 32).toString('hex')}`;
  return JSON.stringify(out.slice(0, 32));
};
const preview = (r: Run) => `code ${r.code}, stdout ${r.out.length} o ${previewOut(r.out)}, stderr ${JSON.stringify(r.err.slice(0, 100))}`;

const describeEntry = ({ args, env, stderrClosed }: Entry) =>
  [
    `fib ${args.map((a) => JSON.stringify(a)).join(' ')}`.trimEnd(),
    env && `env ${Object.entries(env).map(([k, v]) => (v === undefined ? `-${k}` : `${k}=${v}`)).join(' ')}`,
    stderrClosed && 'fd 2 fermé',
  ]
    .filter(Boolean)
    .join(', ');

const USAGE = 'usage : node contracts/differentiel.ts [go|rust|ts|py …] [--dimension grammaire|valeurs|environnement|descripteurs]… [--jetons K] [--revision REF]';

type Options = { ids: string[]; dimensions: string[]; tokens: number; ref?: string };

function parseArgs(args: readonly string[]): Options {
  const ids: string[] = [];
  const dimensions: string[] = [];
  let tokens = 2;
  let ref: string | undefined;
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === '--dimension') {
      const value = args[++i];
      if (value === undefined || !Object.hasOwn(DIMENSIONS, value)) {
        throw new Error(`--dimension demande ${Object.keys(DIMENSIONS).join(', ')} (reçu : ${shown(value)})`);
      }
      if (!dimensions.includes(value)) dimensions.push(value);
    } else if (arg === '--jetons') {
      const value = args[++i];
      const k = decimalInt(value);
      if (k === undefined) throw new Error(`--jetons demande un entier d’au moins 0 (reçu : ${shown(value)})`);
      tokens = k;
    } else if (arg === '--revision') {
      const value = args[++i];
      ref = revisionArg(value);
      if (ref === undefined) throw new Error(`--revision demande une révision (reçu : ${shown(value)})`);
    } else if (IDS.includes(arg)) {
      if (!ids.includes(arg)) ids.push(arg);
    } else {
      throw new Error(`${arg.startsWith('-') ? 'option' : 'implémentation'} inconnue : ${JSON.stringify(arg)}`);
    }
  }
  if (ids.length === 1) throw new Error(`il faut au moins deux implémentations à comparer (reçu : ${ids[0]})`);
  return { ids, dimensions, tokens, ref };
}

const count = (n: number, word: string) => `${n} ${word}${n > 1 ? 's' : ''}`;

function search({ ids: asked, dimensions, tokens, ref }: Options): number {
  const plan = selection(dimensions, tokens);
  const root = ref === undefined ? undefined : extract(resolve(ref, asked), REVISIONS);
  const available = present(root);
  const ids = asked.length ? asked : available;
  const missing = ids.filter((id) => !available.includes(id));
  if (missing.length) throw new Error(`${missing.join(', ')} absente${missing.length > 1 ? 's' : ''}${ref === undefined ? '' : ` de ${ref}`}`);
  if (ids.length < 2) throw new Error(`il faut au moins deux implémentations à comparer (présentes : ${available.join(', ') || 'aucune'})`);
  console.log(`recherche sur ${ids.join(', ')}, ${root === undefined ? 'arbre de travail' : `révision ${ref} (${basename(root).slice(0, 7)})`}`);
  for (const id of ids) build(id, root);

  let entries = 0;
  let gaps = 0;
  for (const [name, list] of plan) {
    let n = 0;
    let g = 0;
    for (const entry of list) {
      n++;
      const runs = new Map<string, Run>();
      for (const id of ids) runs.set(id, launch(id, entry.args, { env: entry.env, stderrClosed: entry.stderrClosed, root }));
      const groups = group(new Map([...runs].map(([id, r]) => [id, project(r)])));
      if (!hasGap(groups)) continue;
      g++;
      console.log(`écart (${name}) : ${describeEntry(entry)}`);
      for (const members of groups) console.log(`  ${members.join(', ').padEnd(18)} ${preview(runs.get(members[0])!)}`);
    }
    console.log(`${name} : ${count(n, 'entrée')}, ${count(g, 'écart')}`);
    entries += n;
    gaps += g;
  }
  console.log(`${count(entries, 'entrée')}, ${count(gaps, 'écart')}, sur ${ids.join(', ')}`);
  return gaps ? 1 : 0;
}

function main(argv: readonly string[]): number {
  let options: Options;
  try {
    options = parseArgs(argv);
  } catch (e) {
    console.error(`differentiel: ${(e as Error).message}\n${USAGE}`);
    return 2;
  }
  try {
    witness();
  } catch (e) {
    console.error(`differentiel: le témoin rougit, la recherche n’a pas lieu : ${(e as Error).message}`);
    return 3;
  }
  console.log('témoin : passé');
  try {
    return search(options);
  } catch (e) {
    console.error(`differentiel: ${(e as Error).message}`);
    return 3;
  }
}

if (import.meta.main === undefined) {
  console.error('differentiel: la boucle demande Node ^22.18 ou >=24.2 (import.meta.main est absent)');
  process.exitCode = 3;
} else if (import.meta.main) {
  process.exitCode = main(process.argv.slice(2));
}
