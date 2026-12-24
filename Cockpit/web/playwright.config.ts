import fs from 'node:fs';
import path from 'node:path';
import process from 'node:process';
import { chromium, defineConfig, devices } from '@playwright/test';

type BrowserChannel = 'msedge' | 'chrome' | undefined;

function resolveWindowsChannel(): BrowserChannel {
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
    // Fallback to installed system browser on Windows 11.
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

const resolvedChannel = resolveWindowsChannel();
const baseURL = process.env['COCKPIT_E2E_URL'] ?? 'http://127.0.0.1:8787';
const useHtmlReporter = Boolean(process.env['CI'] || process.env['PLAYWRIGHT_HTML_REPORT']);

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  forbidOnly: Boolean(process.env['CI']),
  retries: process.env['CI'] ? 1 : 0,
  workers: 1,
  timeout: 60_000,
  reporter: useHtmlReporter ? [['list'], ['html', { open: 'never' }]] : [['list']],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    viewport: { width: 1440, height: 900 },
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
