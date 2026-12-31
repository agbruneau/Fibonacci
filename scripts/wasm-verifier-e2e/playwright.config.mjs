import fs from 'node:fs';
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
const { chromium, defineConfig, devices } = require(fs.existsSync(localPw) ? localPw : fallbackPw);

function resolveBrowserChannel() {
  const envChannel = process.env['PLAYWRIGHT_CHANNEL'];
  if (envChannel === 'msedge' || envChannel === 'chrome') {
    return envChannel;
  }

  try {
    const bundledPath = chromium.executablePath();
    if (bundledPath && fs.existsSync(bundledPath)) {
      return undefined;
    }
  } catch {
    // Fallback to system browser on Windows 11 when bundled Chromium is absent.
  }

  if (process.platform === 'win32') {
    const localAppData = process.env['LOCALAPPDATA'] ?? '';
    const edgePaths = [
      'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
      'C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe',
      ...(localAppData ? [path.join(localAppData, 'Microsoft', 'Edge', 'Application', 'msedge.exe')] : []),
    ];
    if (edgePaths.some((p) => fs.existsSync(p))) {
      return 'msedge';
    }
    const chromePaths = [
      'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
      'C:\\Program Files (x86)\\Google\\Chrome\\Application\\chrome.exe',
      ...(localAppData ? [path.join(localAppData, 'Google', 'Chrome', 'Application', 'chrome.exe')] : []),
    ];
    if (chromePaths.some((p) => fs.existsSync(p))) {
      return 'chrome';
    }
  }
  return undefined;
}

const resolvedChannel = resolveBrowserChannel();

export default defineConfig({
  testDir: __dirname,
  outputDir: path.join(os.tmpdir(), 'titancert-wasm-pw-results'),
  testMatch: ['verifier.spec.mjs'],
  fullyParallel: false,
  forbidOnly: Boolean(process.env['CI']),
  retries: process.env['CI'] ? 1 : 0,
  workers: 1,
  timeout: 60_000,
  reporter: [['list']],
  use: {
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    viewport: { width: 1280, height: 860 },
  },
  projects: [
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        ...(resolvedChannel ? { channel: resolvedChannel } : {}),
      },
    },
  ],
});
