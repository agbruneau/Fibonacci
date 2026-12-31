import crypto from 'node:crypto';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '..', '..');
const require = createRequire(import.meta.url);
const localPw = path.resolve(__dirname, 'node_modules', '@playwright', 'test');
const fallbackPw = path.resolve(repoRoot, 'Cockpit', 'web', 'node_modules', '@playwright', 'test');
const { test, expect } = require(fs.existsSync(localPw) ? localPw : fallbackPw);

const verifierDir = path.resolve(repoRoot, 'GPU', 'build', 'verifier');
const contractsDir = path.resolve(repoRoot, 'GPU', 'contracts');

const mimeTypes = new Map([
  ['.html', 'text/html; charset=utf-8'],
  ['.css', 'text/css; charset=utf-8'],
  ['.js', 'text/javascript; charset=utf-8'],
  ['.mjs', 'text/javascript; charset=utf-8'],
  ['.wasm', 'application/wasm'],
  ['.json', 'application/json; charset=utf-8'],
]);

/** @type {http.Server | null} */
let server = null;
let baseURL = '';
let fixtureDir = '';

/** @type {{
 *   pubkeyHex: string;
 *   wrongPubkeyHex: string;
 *   certV11GPU: string;
 *   certV12LucasGPU: string;
 *   certV12PairCPU: string;
 *   certV12PairGPU: string;
 *   pairBinPath: string;
 *   corruptFibcPath: string;
 * }} */
let fixtures;

function generateEd25519Keypair() {
  const { publicKey, privateKey } = crypto.generateKeyPairSync('ed25519');
  const privDer = privateKey.export({ format: 'der', type: 'pkcs8' });
  const pubDer = publicKey.export({ format: 'der', type: 'spki' });
  const seed = privDer.subarray(privDer.length - 32);
  const pubRaw = pubDer.subarray(pubDer.length - 32);
  return { seed, pubkeyHex: pubRaw.toString('hex') };
}

function startStaticLoopbackServer(rootDir) {
  return new Promise((resolve, reject) => {
    const srv = http.createServer((req, res) => {
      const reqUrl = new URL(req.url ?? '/', 'http://127.0.0.1');
      if (reqUrl.pathname === '/favicon.ico') {
        res.writeHead(204, { 'Cache-Control': 'no-store' });
        res.end();
        return;
      }
      const rel = reqUrl.pathname === '/' ? '/index.html' : reqUrl.pathname;
      const safePath = path.resolve(rootDir, '.' + rel);
      if (!safePath.startsWith(rootDir + path.sep) && safePath !== rootDir) {
        res.writeHead(403);
        res.end('Forbidden');
        return;
      }
      if (!fs.existsSync(safePath) || fs.statSync(safePath).isDirectory()) {
        res.writeHead(404);
        res.end('Not found');
        return;
      }
      const ext = path.extname(safePath).toLowerCase();
      res.writeHead(200, {
        'Content-Type': mimeTypes.get(ext) ?? 'application/octet-stream',
        'Cache-Control': 'no-store',
      });
      fs.createReadStream(safePath).pipe(res);
    });
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      if (!addr || typeof addr === 'string') {
        reject(new Error('Unexpected server address'));
        return;
      }
      resolve({ server: srv, url: `http://127.0.0.1:${addr.port}` });
    });
  });
}

test.beforeAll(async () => {
  const fibtitanBin = process.env['WASM_VERIFIER_FIBTITAN'];
  const fibcalcBin = process.env['WASM_VERIFIER_FIBCALC'];
  if (!fibtitanBin || !fibcalcBin) {
    throw new Error('WASM_VERIFIER_FIBTITAN and WASM_VERIFIER_FIBCALC env vars are required');
  }
  if (!fs.existsSync(path.join(verifierDir, 'titancert.wasm'))) {
    throw new Error(`Missing built WASM binary under ${verifierDir}`);
  }

  const started = await startStaticLoopbackServer(verifierDir);
  server = started.server;
  baseURL = started.url;

  fixtureDir = fs.mkdtempSync(path.join(os.tmpdir(), 'titancert-wasm-e2e-'));
  const kp = generateEd25519Keypair();
  const wrongKp = generateEd25519Keypair();
  const seedPath = path.join(fixtureDir, 'ephemeral.seed');
  fs.writeFileSync(seedPath, kp.seed, { mode: 0o600 });

  const v11GPUPath = path.join(fixtureDir, 'fib_100k_gpu.cert.json');
  const v12LucGPUPath = path.join(fixtureDir, 'lucas_100k_gpu.cert.json');
  const v12PairGPUPath = path.join(fixtureDir, 'pair_100k_gpu.cert.json');
  const v12PairCPUPath = path.join(fixtureDir, 'pair_100k_cpu.cert.json');
  const pairBinPath = path.join(fixtureDir, 'pair_100k.fibc');

  execFileSync(fibtitanBin, [
    'calc', '100000', '--engine', 'inproc', '--format', 'sci', '-p', '34',
    '--challenge-primes', '16', '--merkle-chunk', '16M',
    '--cert-out', v11GPUPath, '--sign-key', seedPath, '--json',
  ], { stdio: 'pipe' });

  execFileSync(fibtitanBin, [
    'calc', '100000', '--engine', 'inproc', '--sequence', 'lucas', '--format', 'sci', '-p', '34',
    '--challenge-primes', '16', '--merkle-chunk', '16M',
    '--cert-out', v12LucGPUPath, '--sign-key', seedPath, '--json',
  ], { stdio: 'pipe' });

  execFileSync(fibtitanBin, [
    'calc', '100000', '--engine', 'inproc', '--sequence', 'pair', '--format', 'bin',
    '-o', pairBinPath, '-p', '34',
    '--challenge-primes', '16', '--merkle-chunk', '16M',
    '--cert-out', v12PairGPUPath, '--sign-key', seedPath, '--json',
  ], { stdio: 'pipe' });

  execFileSync(fibcalcBin, [
    '-n', '100000', '-algo', 'fast', '-sequence', 'pair', '-format', 'sci', '-precision', '34',
    '-challenge-primes', '16', '-merkle-chunk', '16M',
    '-cert-out', v12PairCPUPath, '-sign-key', seedPath, '-q', '-machine',
  ], { stdio: 'pipe' });

  const corruptFibcPath = path.join(fixtureDir, 'corrupt_fib_94.fibc');
  const fib94 = Buffer.from(fs.readFileSync(path.join(contractsDir, 'fib_94.fibc')));
  fib94[24] ^= 0x01;
  fs.writeFileSync(corruptFibcPath, fib94);

  fixtures = {
    pubkeyHex: kp.pubkeyHex,
    wrongPubkeyHex: wrongKp.pubkeyHex,
    certV11GPU: fs.readFileSync(v11GPUPath, 'utf8'),
    certV12LucasGPU: fs.readFileSync(v12LucGPUPath, 'utf8'),
    certV12PairCPU: fs.readFileSync(v12PairCPUPath, 'utf8'),
    certV12PairGPU: fs.readFileSync(v12PairGPUPath, 'utf8'),
    pairBinPath,
    corruptFibcPath,
  };
});

test.afterAll(async () => {
  if (server) {
    await new Promise((resolve) => server.close(resolve));
    server = null;
  }
  if (fixtureDir && fs.existsSync(fixtureDir)) {
    fs.rmSync(fixtureDir, { recursive: true, force: true });
  }
});

/**
 * Installs strict PROTO-04 offline network, console, and pageerror monitors.
 * @param {import('@playwright/test').Page} page
 */
function attachStrictOfflineGuards(page) {
  /** @type {string[]} */
  const externalRequests = [];
  /** @type {string[]} */
  const consoleErrors = [];
  /** @type {string[]} */
  const pageErrors = [];

  page.on('request', (req) => {
    const url = req.url();
    if (!url.startsWith(baseURL) && !url.startsWith('data:') && !url.startsWith('blob:')) {
      externalRequests.push(url);
    }
  });
  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      consoleErrors.push(msg.text());
    }
  });
  page.on('pageerror', (err) => {
    pageErrors.push(String(err));
  });

  return {
    async assertClean() {
      expect(externalRequests, `Forbidden external requests: ${externalRequests.join(', ')}`).toEqual([]);
      expect(consoleErrors, `Console errors: ${consoleErrors.join('; ')}`).toEqual([]);
      expect(pageErrors, `Page errors: ${pageErrors.join('; ')}`).toEqual([]);
      const cookie = await page.evaluate(() => document.cookie);
      expect(cookie).toBe('');
      const inlineStyles = await page.evaluate(() => document.querySelectorAll('[style]').length);
      expect(inlineStyles).toBe(0);
    },
  };
}

async function openAndWaitWasmReady(page) {
  await page.goto(baseURL, { waitUntil: 'networkidle' });
  await expect(page.getByTestId('wasm-status')).toContainText('WASM: Ready', { timeout: 15_000 });
}

test('1. Offline boot, CSP hygiene, zero inline style, and dark/high-contrast toggle', async ({ page }) => {
  const guard = attachStrictOfflineGuards(page);
  await openAndWaitWasmReady(page);

  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.getByTestId('theme-toggle').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'high-contrast');
  await page.getByTestId('theme-toggle').click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

  await guard.assertClean();
});

test('2. Stream-verify golden fib_94.fibc, lucas_93.lucc, and real pair_100k.fibc', async ({ page }) => {
  const guard = attachStrictOfflineGuards(page);
  await openAndWaitWasmReady(page);
  await page.getByTestId('tab-frame').click();

  // Golden fib_94.fibc
  await page.getByTestId('frame-file-input').setInputFiles(path.join(contractsDir, 'fib_94.fibc'));
  await page.getByTestId('frame-verify-btn').click();
  await expect(page.getByTestId('frame-status-badge')).toHaveText('VERIFIED_END_TO_END');
  await expect(page.getByTestId('frame-sequence-badge')).toHaveText('Sequence: fib');
  await expect(page.getByTestId('frame-result')).toContainText('65 bits / 2 limbs');
  await expect(page.getByTestId('merkle-proof-box')).toBeVisible();

  // Golden lucas_93.lucc
  await page.getByTestId('frame-file-input').setInputFiles(path.join(contractsDir, 'lucas_93.lucc'));
  await page.getByTestId('frame-verify-btn').click();
  await expect(page.getByTestId('frame-status-badge')).toHaveText('VERIFIED_END_TO_END');
  await expect(page.getByTestId('frame-sequence-badge')).toHaveText('Sequence: lucas');
  await expect(page.getByTestId('frame-pell-badge')).toHaveText('Pell Identity OK');
  await expect(page.getByTestId('frame-result')).toContainText('2.728039e+19');

  // Real bi-frame pair_100k.fibc (FIBC + LUCC)
  await page.getByTestId('frame-kind-select').selectOption('pair');
  await page.getByTestId('frame-file-input').setInputFiles(fixtures.pairBinPath);
  await page.getByTestId('frame-verify-btn').click();
  await expect(page.getByTestId('frame-status-badge')).toHaveText('VERIFIED_END_TO_END');
  await expect(page.getByTestId('frame-sequence-badge')).toHaveText('Sequence: pair');
  await expect(page.getByTestId('frame-pell-badge')).toHaveText('Pell Identity OK');

  await guard.assertClean();
});

test('3. Verify real TitanCert v1.1 and v1.2 (lucas & pair) with valid/invalid Ed25519', async ({ page }) => {
  const guard = attachStrictOfflineGuards(page);
  await openAndWaitWasmReady(page);

  // Real TitanCert v1.1 + valid Ed25519 pubkey
  await page.getByTestId('cert-json-input').fill(fixtures.certV11GPU);
  await page.getByTestId('cert-pubkey-input').fill(fixtures.pubkeyHex);
  await page.getByTestId('cert-require-ed25519').check();
  await page.getByTestId('cert-verify-btn').click();
  await expect(page.getByTestId('cert-status-badge')).toHaveText('CERT_CONSISTENT_NOT_E2E_PROOF');
  await expect(page.getByTestId('cert-ed25519-badge')).toHaveText('Ed25519 Verified');

  // Wrong Ed25519 pubkey rejected
  await page.getByTestId('cert-pubkey-input').fill(fixtures.wrongPubkeyHex);
  await page.getByTestId('cert-verify-btn').click();
  await expect(page.getByTestId('cert-status-badge')).toHaveText('VERIFICATION_FAILED');

  // Real TitanCert v1.2 lucas + valid Ed25519
  await page.getByTestId('cert-json-input').fill(fixtures.certV12LucasGPU);
  await page.getByTestId('cert-pubkey-input').fill(fixtures.pubkeyHex);
  await page.getByTestId('cert-verify-btn').click();
  await expect(page.getByTestId('cert-status-badge')).toHaveText('CERT_CONSISTENT_NOT_E2E_PROOF');
  await expect(page.getByTestId('cert-sequence-badge')).toHaveText('Sequence: lucas');
  await expect(page.getByTestId('cert-pell-badge')).toHaveText('Pell Identity OK');
  await expect(page.getByTestId('cert-ed25519-badge')).toHaveText('Ed25519 Verified');

  // Real TitanCert v1.2 pair + valid Ed25519
  await page.getByTestId('cert-json-input').fill(fixtures.certV12PairGPU);
  await page.getByTestId('cert-verify-btn').click();
  await expect(page.getByTestId('cert-status-badge')).toHaveText('CERT_CONSISTENT_NOT_E2E_PROOF');
  await expect(page.getByTestId('cert-sequence-badge')).toHaveText('Sequence: pair');
  await expect(page.getByTestId('cert-pell-badge')).toHaveText('Pell Identity OK');

  await guard.assertClean();
});

test('4. CompareCerts MATCH (CPU vs GPU v1.2 pair) and MISMATCH (fib vs lucas)', async ({ page }) => {
  const guard = attachStrictOfflineGuards(page);
  await openAndWaitWasmReady(page);
  await page.getByTestId('tab-compare').click();

  await page.getByTestId('compare-a-input').fill(fixtures.certV12PairCPU);
  await page.getByTestId('compare-b-input').fill(fixtures.certV12PairGPU);
  await page.getByTestId('compare-btn').click();
  await expect(page.getByTestId('compare-status-badge')).toHaveText('CERT_COMPARE: MATCH');
  await expect(page.getByTestId('compare-sequence-badge')).toHaveText('Sequence: pair');

  await page.getByTestId('compare-a-input').fill(fixtures.certV11GPU);
  await page.getByTestId('compare-b-input').fill(fixtures.certV12LucasGPU);
  await page.getByTestId('compare-btn').click();
  await expect(page.getByTestId('compare-status-badge')).toHaveText('CERT_COMPARE: MISMATCH');
  await expect(page.getByTestId('compare-result')).toContainText('sequence');

  await guard.assertClean();
});

test('5. PROTO-04 rejections: oversized > 6 KiB cert, unknown JSON key, corrupted .fibc', async ({ page }) => {
  const guard = attachStrictOfflineGuards(page);
  await openAndWaitWasmReady(page);

  // Oversized > 6144 bytes cert
  await page.getByTestId('cert-json-input').fill(' '.repeat(6200));
  await page.getByTestId('cert-verify-btn').click();
  await expect(page.getByTestId('cert-status-badge')).toHaveText('VERIFICATION_FAILED');
  await expect(page.getByTestId('cert-error')).toContainText('exceeds max 6144');

  // Unknown JSON field rejected
  const withUnknown = fixtures.certV11GPU.trim().replace(/\}$/, ',"rogue_key":42}');
  await page.getByTestId('cert-json-input').fill(withUnknown);
  await page.getByTestId('cert-verify-btn').click();
  await expect(page.getByTestId('cert-status-badge')).toHaveText('VERIFICATION_FAILED');

  // Corrupted .fibc rejected
  await page.getByTestId('tab-frame').click();
  await page.getByTestId('frame-file-input').setInputFiles(fixtures.corruptFibcPath);
  await page.getByTestId('frame-verify-btn').click();
  await expect(page.getByTestId('frame-status-badge')).toHaveText('VERIFICATION_FAILED');

  await guard.assertClean();
});
