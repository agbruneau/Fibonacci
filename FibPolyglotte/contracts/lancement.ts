// Lancement d'une implémentation : le seul lieu des commandes de build et de lancement (PRD § 5). Le test de contrat et
// le banc d'essai l'appellent tous deux : le banc mesure ainsi ce que le contrat vérifie. La boucle différentielle, un outil
// de recherche hors du contrat, s'en sert aussi, et le banc comme elle résolvent puis extraient une révision (`resolve`, `extract`).
import { spawn, spawnSync } from 'node:child_process';
import { existsSync, lstatSync, mkdirSync, readFileSync, renameSync, rmSync, statSync, symlinkSync, unlinkSync } from 'node:fs';
import { cpus } from 'node:os';
import { dirname, isAbsolute, join, resolve as resolvePath } from 'node:path';
import { fileURLToPath } from 'node:url';

// Provenance d'exécution (CPU + SHA Git court) lue sans lancer `git` (aucun coût de démarrage, compatible HAR-5).
function readHeadShortSha(startDir: string): string {
  try {
    let dir = resolvePath(startDir);
    let gitDir: string | undefined;
    while (true) {
      const candidate = join(dir, '.git');
      if (existsSync(candidate)) {
        if (statSync(candidate).isDirectory()) {
          gitDir = candidate;
        } else {
          const m = /^gitdir:\s*(.+)$/m.exec(readFileSync(candidate, 'utf8'));
          if (m) {
            const raw = m[1].trim();
            gitDir = isAbsolute(raw) ? raw : resolvePath(dir, raw);
          }
        }
        break;
      }
      const parent = dirname(dir);
      if (parent === dir) break;
      dir = parent;
    }
    if (!gitDir) return 'hors-git';
    const head = readFileSync(join(gitDir, 'HEAD'), 'utf8').trim();
    if (/^[0-9a-f]{7,40}$/i.test(head)) return head.slice(0, 7);
    if (!head.startsWith('ref:')) return 'inconnu';
    const refName = head.slice(4).trim();
    const commonPath = join(gitDir, 'commondir');
    const commonDir = existsSync(commonPath)
      ? resolvePath(gitDir, readFileSync(commonPath, 'utf8').trim())
      : gitDir;
    for (const base of [gitDir, commonDir]) {
      const refFile = join(base, ...refName.split('/'));
      if (existsSync(refFile)) {
        const sha = readFileSync(refFile, 'utf8').trim();
        if (/^[0-9a-f]{7,40}$/i.test(sha)) return sha.slice(0, 7);
      }
    }
    const packed = join(commonDir, 'packed-refs');
    if (existsSync(packed)) {
      for (const line of readFileSync(packed, 'utf8').split(/\r?\n/)) {
        if (!line || line.startsWith('#') || line.startsWith('^')) continue;
        const [sha, name] = line.split(' ');
        if (name === refName && /^[0-9a-f]{7,40}$/i.test(sha)) return sha.slice(0, 7);
      }
    }
  } catch {
    // Repli silencieux si hors dépôt git ou métadonnées illisibles.
  }
  return 'hors-git';
}

export function hostProvenance(root = ROOT): { cpu: string; sha: string } {
  const cpu = cpus()[0]?.model?.trim() || 'CPU inconnu';
  return { cpu, sha: readHeadShortSha(root) };
}

// La racine de ce dépôt : la racine par défaut de tout lancement. Les révisions de l'A/B du banc et de la boucle y sont aussi rangées.
export const ROOT = fileURLToPath(new URL('..', import.meta.url));
const exe = process.platform === 'win32' ? '.exe' : '';

// Lancement depuis une racine : celle de ce dépôt, ou celle d'une révision extraite (l'A/B du banc). Go, Rust et TS passent
// par un build fait une fois, pour mesurer le programme et non son démarrage. Go et Rust tirent leur binaire de la racine
// (chemin absolu); TS et Python s'y lancent comme dossier courant (chemins relatifs). Python : `-I -S` saute `site` et PYTHON*,
// sans changer la sortie de la CLI. tsc 7 est lancé par le point d'entrée JS du paquet : `.bin/tsc` n'est pas exécutable sans
// shell sous Windows. `build` s'exécute lui aussi depuis la racine, donc `node_modules` doit s'y trouver.
const IMPLS: Record<string, { dir: string; build?: string[]; cmd: (root: string) => string[] }> = {
  go: {
    dir: 'go',
    build: ['go', '-C', 'go', 'build', '-o', `../.build/fib${exe}`, './cmd/fib'],
    cmd: (root) => [join(root, '.build', `fib${exe}`)],
  },
  rust: {
    dir: 'rust',
    build: ['cargo', 'build', '-q', '--release', '--manifest-path', 'rust/Cargo.toml'],
    cmd: (root) => [join(root, 'rust', 'target', 'release', `fib${exe}`)],
  },
  ts: {
    dir: 'ts',
    build: [process.execPath, 'node_modules/typescript/bin/tsc', '-p', 'tsconfig.build.json'],
    cmd: () => [process.execPath, '.build/ts/cli.js'],
  },
  py: { dir: 'python', cmd: () => ['python', '-I', '-S', 'python/fib.py'] },
};

function impl(id: string) {
  if (!Object.hasOwn(IMPLS, id)) throw new Error(`implémentation inconnue : ${id}`);
  return IMPLS[id];
}

// Tous les identifiants du PRD § 5, dans cet ordre, que le dossier existe ou non : l'ensemble de HAR-3, qui n'a pas besoin du disque.
export const IDS: readonly string[] = Object.keys(IMPLS);

// Le dossier de l'implémentation à la racine du dépôt (`python` pour `py`) : le banc le cherche dans l'arbre d'une révision avant de l'extraire.
export const dirOf = (id: string): string => impl(id).dir;

// Les identifiants des implémentations dont le dossier existe sous root (par défaut ce dépôt), dans l'ordre du PRD § 5 : ce que le
// contrat et le banc jouent par défaut. Une révision plus ancienne peut ne pas avoir tous les dossiers.
export const present = (root = ROOT): string[] => IDS.filter((id) => existsSync(join(root, IMPLS[id].dir)));

// La commande de lancement de l'implémentation depuis root, sans argument : l'exécutable puis ses arguments fixes. HAR-1 et HAR-5 y comparent l'appel du banc.
export const command = (id: string, root = ROOT): string[] => impl(id).cmd(root);

// Compile Go, Rust ou TypeScript depuis root; rien pour Python. Un échec lève une erreur qui porte la sortie du compilateur.
export function build(id: string, root = ROOT): void {
  const cmd = impl(id).build;
  if (!cmd) return;
  // Tampon élargi à 16 Mio : évite ENOBUFS si un compilateur émet beaucoup de diagnostics.
  const r = spawnSync(cmd[0], cmd.slice(1), { cwd: root, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
  if (r.status !== 0) throw new Error(`${cmd.join(' ')} a échoué (code ${r.status}) : ${r.stdout}${r.stderr}${r.error ?? ''}`);
}

// POSIX : `sh` ferme le descripteur 2, puis exécute la commande avec ses arguments inchangés ($0 la commande, $@ le reste).
// spawnSync ne sait pas fermer un fd : stdio 'ignore' ouvre /dev/null, ce qui n'est pas la même chose (vérifié).
export const closeStderr = (argv: readonly string[]): [string, string[]] => ['/bin/sh', ['-c', 'exec "$0" "$@" 2>&-', ...argv]];

export type LaunchOptions = {
  // S'ajoute à l'environnement du processus; une valeur undefined retire la variable (spawnSync l'omet).
  env?: Record<string, string | undefined>;
  // Lance la CLI le fd 2 fermé (CLI-V04), par /bin/sh : POSIX seulement.
  stderrClosed?: boolean;
  // La racine d'où lancer, celle d'une révision extraite pour l'A/B du banc : son binaire (Go, Rust) et son dossier courant. Par défaut, ce dépôt.
  root?: string;
};

// Lance la CLI construite et rend son code, ses deux flux en latin1 (un octet égale un caractère, donc X-2, X-4 et les
// longueurs voient les octets bruts) et la durée du seul spawnSync, que le banc rapporte.
export function launch(id: string, args: readonly string[], { env, stderrClosed = false, root = ROOT }: LaunchOptions = {}) {
  const argv = [...command(id, root), ...args];
  // Sans stderrClosed, la CLI elle-même : le banc ne paie jamais le démarrage de /bin/sh.
  const [file, rest] = stderrClosed ? closeStderr(argv) : [argv[0], argv.slice(1)];
  const options = {
    cwd: root,
    env: { ...process.env, ...env },
    encoding: 'latin1',
    // 512 Mio : couvre `--list 10000`, `CLI-T15` et les sorties synchrones étendues sans décalage 32 bits; au-delà, `launchStream` diffuse en flux continu.
    maxBuffer: 512 * 1024 * 1024,
    // Filet contre une CLI qui boucle (PRD § 6).
    timeout: 300_000,
  } as const;
  // Les options sont prêtes avant le chronomètre : il n'entoure que spawnSync, comme le banc l'a toujours fait.
  const start = process.hrtime.bigint();
  const r = spawnSync(file, rest, options);
  const ms = Number(process.hrtime.bigint() - start) / 1e6;
  if (r.error) throw new Error(`${id} ${args.join(' ')} : ${r.error.message}`, { cause: r.error });
  return { code: r.status, out: r.stdout, err: r.stderr, ms };
}

export type LaunchStreamOptions = {
  // S'ajoute à l'environnement du processus; une valeur undefined retire la variable.
  env?: Record<string, string | undefined>;
  // La racine d'où lancer (binaire et dossier courant). Par défaut, ce dépôt.
  root?: string;
  // Délai maximal en millisecondes avant terminaison forcée (30 min par défaut pour l'échelle 10B).
  timeout?: number;
};

export type StreamResult = { code: number | null; err: string; ms: number };

const DEFAULT_STREAM_TIMEOUT = 1_800_000;

// Lance la CLI en flux continu : passe chaque paquet Buffer brut de stdout à onChunk sans conversion string V8 ni limite maxBuffer (ADR-0005).
export function launchStream(
  id: string,
  args: readonly string[],
  onChunk: (buf: Buffer) => void,
  { env, root = ROOT, timeout = DEFAULT_STREAM_TIMEOUT }: LaunchStreamOptions = {},
): Promise<StreamResult> {
  return new Promise((resolvePromise, reject) => {
    if (!Number.isFinite(timeout) || timeout <= 0) {
      reject(new Error(`${id} ${args.join(' ')} : timeout invalide (${timeout})`));
      return;
    }
    const argv = [...command(id, root), ...args];
    const [file, rest] = [argv[0], argv.slice(1)];
    const errChunks: Buffer[] = [];
    let settled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const finish = (fn: () => void) => {
      if (settled) return;
      settled = true;
      if (timer !== undefined) clearTimeout(timer);
      fn();
    };

    const start = process.hrtime.bigint();
    // stdin ignoré pour éviter tout blocage; stdout et stderr restent en Buffer brut (latin1 collecté pour stderr seul).
    const child = spawn(file, rest, {
      cwd: root,
      env: { ...process.env, ...env },
      stdio: ['ignore', 'pipe', 'pipe'],
    });

    timer = setTimeout(() => {
      child.kill();
      // Libère immédiatement les flux stdout/stderr après terminaison forcée.
      child.stdout.destroy();
      child.stderr.destroy();
      finish(() => reject(new Error(`${id} ${args.join(' ')} : délai dépassé (${timeout} ms)`)));
    }, timeout);
    timer.unref?.();

    child.stdout.on('data', (chunk: Buffer) => {
      if (settled) return;
      try {
        onChunk(chunk);
      } catch (cause) {
        child.kill();
        // Libère immédiatement les flux stdout/stderr après rejet synchrone de onChunk.
        child.stdout.destroy();
        child.stderr.destroy();
        finish(() => reject(cause instanceof Error ? cause : new Error(String(cause))));
      }
    });

    child.stderr.on('data', (chunk: Buffer) => {
      if (!settled) errChunks.push(chunk);
    });

    child.on('error', (error: Error) => {
      finish(() => reject(new Error(`${id} ${args.join(' ')} : ${error.message}`, { cause: error })));
    });

    child.on('close', (code: number | null) => {
      // Évite la concaténation et le décodage de stderr si la promesse est déjà réglée (timeout, erreur ou exception onChunk).
      if (settled) return;
      const ms = Number(process.hrtime.bigint() - start) / 1e6;
      const err = Buffer.concat(errChunks).toString('latin1');
      finish(() => resolvePromise({ code, err, ms }));
    });
  });
}

// Les seuls chemins du build (PRD § 5) : une révision extraite n'emporte ni CLAUDE.md ni .claude/, qu'une session lancée sous
// .build/ lirait comme des instructions. package.json y reste : son "type": "module" fait de .build/ts/cli.js un module ES.
const BUILD_PATHS = ['go/', 'rust/', 'ts/', 'python/', 'package.json', ':(glob)tsconfig*.json'];

// Où s'extraient les révisions du banc (l'A/B) et de la boucle différentielle : sous .build/, ignoré par git. `--nettoyer` les supprime.
export const REVISIONS = join(ROOT, '.build', 'revisions');

// La validation des valeurs d'option que le banc (`--runs`, `--contre`) et la boucle différentielle (`--jetons`, `--revision`) lisent de même.
// Chacune rend la valeur valide ou undefined, et l'appelant écrit l'erreur d'usage avec le nom de son option. Un entier ne s'écrit qu'en chiffres
// décimaux, et sûr : Number() accepte aussi '', ' 3', '1e3' et '0x10', et rend NaN, 0 ou une boucle sans fin pour le reste.
export const decimalInt = (value: string | undefined): number | undefined =>
  value !== undefined && /^[0-9]+$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : undefined;
// Une révision ne ressemble pas à une option, que git lirait comme telle (`--help`), et n'est pas vide.
export const revisionArg = (value: string | undefined): string | undefined => (value === undefined || value === '' || value.startsWith('-') ? undefined : value);
// La valeur reçue, telle que l'erreur d'usage la rapporte.
export const shown = (value: string | undefined): string => (value === undefined ? 'aucune valeur' : JSON.stringify(value));

// Résout ref en SHA, puis vérifie que la révision a le dossier de chaque langage de ids : avant toute extraction et tout build, car un
// langage absent de ref ne se découvre sinon qu'au milieu de l'A/B, après les langages qui le précèdent. Elle ne lit la révision que par
// `git rev-parse` et `git ls-tree`. Lève une erreur d'une ligne, que le banc et la boucle écrivent sans pile. Lancé depuis root, `ls-tree`
// ne liste que ce dossier, même quand il n'est qu'un sous-dossier du dépôt git (FibPolyglotte/ dans agbruneau/Fibonacci). root : HAR-8.
export function resolve(ref: string, ids: readonly string[], root = ROOT): string {
  const git = (...args: string[]) => spawnSync('git', args, { cwd: root, encoding: 'utf8' });
  const resolved = git('rev-parse', '--verify', '--quiet', `${ref}^{commit}`);
  // Distingue une erreur de lancement de git (p. ex. ENOENT) d'une révision introuvable.
  if (resolved.error) throw new Error(`git rev-parse a échoué : ${resolved.error.message}`, { cause: resolved.error });
  if (resolved.status !== 0) throw new Error(`révision introuvable : ${ref}`);
  const sha = resolved.stdout.trim();
  const tree = git('ls-tree', '-d', '-z', '--name-only', sha);
  if (tree.status !== 0) throw new Error(`git ls-tree ${sha} a échoué (code ${tree.status}) : ${tree.stderr}${tree.error ?? ''}`);
  const dirs = tree.stdout.split('\0');
  const absent = ids.filter((id) => !dirs.includes(dirOf(id)));
  if (absent.length) throw new Error(`${absent.join(', ')} : dossier absent de ${ref}`);
  return sha;
}

// Extrait la révision sha (rendue par `resolve`) sous revisions/<sha> et rend sa racine. Une fois : si le dossier existe, il est réutilisé,
// avec ses binaires déjà construits. L'extraction passe par un index à part (GIT_INDEX_FILE) et un dossier provisoire renommé à la fin :
// ni l'index ni la liste des worktrees ne changent, et une extraction interrompue ne laisse pas un dossier à moitié rempli. root : HAR-8.
export function extract(sha: string, revisions: string, root = ROOT): string {
  const git = (args: string[], env: Record<string, string> = {}, input?: string, cwd = root) => {
    const r = spawnSync('git', args, { cwd, encoding: 'utf8', env: { ...process.env, ...env }, input });
    if (r.status !== 0) throw new Error(`git ${args.join(' ')} a échoué (code ${r.status}) : ${r.stderr}${r.error ?? ''}`);
    return r.stdout;
  };
  const dest = join(revisions, sha);
  if (existsSync(dest)) return dest;
  // Ce dossier peut n'être qu'un sous-dossier du dépôt git (FibPolyglotte/ dans agbruneau/Fibonacci) : l'index provisoire prend son seul
  // sous-arbre (`sha:<préfixe>`), pour que go/ et package.json soient à la racine de la révision, et se lit depuis le haut du dépôt git,
  // où ses chemins valent tels quels. Lancés depuis le sous-dossier, `ls-files` et `checkout-index` y ajouteraient le préfixe.
  const prefix = git(['rev-parse', '--show-prefix']).trim();
  const top = git(['rev-parse', '--show-toplevel']).trim();
  const part = `${dest}.part`;
  const index = `${dest}.index`;
  // Détache une éventuelle jonction node_modules laissée par une extraction interrompue avant de supprimer le dossier provisoire.
  try {
    const partLink = join(part, 'node_modules');
    if (lstatSync(partLink).isSymbolicLink()) unlinkSync(partLink);
  } catch (e) {
    if (!['ENOENT', 'ENOTDIR'].includes((e as NodeJS.ErrnoException).code ?? '')) throw e;
  }
  rmSync(part, { recursive: true, force: true });
  rmSync(index, { force: true });
  mkdirSync(part, { recursive: true });
  const env = { GIT_INDEX_FILE: index };
  git(['read-tree', `${sha}:${prefix}`], env);
  git(['checkout-index', '-z', '--stdin', `--prefix=${part}/`], env, git(['ls-files', '-z', '--', ...BUILD_PATHS], env, undefined, top), top);
  rmSync(index);
  // tsc et les @types y sont cherchés dans node_modules : la révision emprunte ceux de ce dépôt (jonction sous Windows).
  symlinkSync(join(root, 'node_modules'), join(part, 'node_modules'), 'junction');
  renameSync(part, dest);
  return dest;
}
