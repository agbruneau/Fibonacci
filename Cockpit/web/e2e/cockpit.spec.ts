import fs from 'node:fs';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { getScreenshotDirs, startCockpitHarness, type CockpitHarness } from './harness';

const ALL_ROUTES = [
  { hash: '#dashboard', heading: /Tableau de bord/i },
  { hash: '#studio', heading: /Studio comparatif/i },
  { hash: '#cpu', heading: /Expert CPU/i },
  { hash: '#gpu', heading: /Expert GPU/i },
  { hash: '#colab', heading: /Expert Google Colab/i },
  { hash: '#verify', heading: /Vérification/i },
  { hash: '#history', heading: /Historique/i },
] as const;

interface RuntimeCollectors {
  externalRequests: string[];
  consoleErrors: string[];
  pageErrors: string[];
}

interface CapturedProgressEvent {
  job_id: string;
  target_id: string;
  phase: string;
  step: string;
  total: string;
  percent: number;
}

async function startSSEProgressSpy(page: Page, token: string): Promise<void> {
  await page.evaluate(async (authToken: string) => {
    const w = window as unknown as Record<string, unknown>;
    const events: CapturedProgressEvent[] = [];
    w['__e2eProgressEvents'] = events;
    const ctrl = new AbortController();
    w['__e2eProgressAbort'] = ctrl;

    const resp = await fetch('/api/v1/events', {
      method: 'GET',
      headers: {
        'X-Cockpit-Token': authToken,
        Accept: 'text/event-stream',
      },
      cache: 'no-store',
      signal: ctrl.signal,
    });
    if (!resp.ok || !resp.body) {
      throw new Error(`SSE spy failed: HTTP ${resp.status}`);
    }
    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    let connectedResolved = false;
    let resolveConnected: (() => void) | null = null;
    const connectedPromise = new Promise<void>((resolve) => {
      resolveConnected = resolve;
    });

    const pump = async (): Promise<void> => {
      try {
        while (true) {
          const { value, done } = await reader.read();
          if (done) {
            break;
          }
          buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
          let sep = buffer.indexOf('\n\n');
          while (sep !== -1) {
            const rawFrame = buffer.slice(0, sep);
            buffer = buffer.slice(sep + 2);
            let evType = 'message';
            const dataLines: string[] = [];
            for (const line of rawFrame.split('\n')) {
              if (line.startsWith('event:')) {
                evType = line.slice(6).trim();
              } else if (line.startsWith('data:')) {
                dataLines.push(line.slice(5).trimStart());
              }
            }
            if (!connectedResolved) {
              connectedResolved = true;
              resolveConnected?.();
            }
            if (evType === 'target.progress' && dataLines.length > 0) {
              try {
                const parsed = JSON.parse(dataLines.join('\n')) as CapturedProgressEvent;
                events.push(parsed);
              } catch {
                // Ignore malformed partial frame if any.
              }
            }
            sep = buffer.indexOf('\n\n');
          }
        }
      } catch {
        // Expected AbortError on teardown.
      } finally {
        if (!connectedResolved) {
          connectedResolved = true;
          resolveConnected?.();
        }
      }
    };

    void pump();
    await connectedPromise;
  }, token);
}

async function stopSSEProgressSpy(page: Page): Promise<CapturedProgressEvent[]> {
  return page.evaluate(() => {
    const w = window as unknown as Record<string, unknown>;
    const ctrl = w['__e2eProgressAbort'] as AbortController | undefined;
    ctrl?.abort();
    const events = (w['__e2eProgressEvents'] as CapturedProgressEvent[] | undefined) ?? [];
    return events;
  });
}

async function saveNamedScreenshot(page: Page, filename: string): Promise<void> {
  const dirs = getScreenshotDirs();
  if (dirs.length === 0) {
    return;
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  // Let CSS 140ms transitions settle cleanly before capturing the screenshot.
  await page.waitForTimeout(220);
  const pngBuffer = await page.screenshot({ fullPage: false });
  for (const dir of dirs) {
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, filename), pngBuffer);
  }
}

function attachGuards(page: Page, collectors: RuntimeCollectors): void {
  page.on('request', (req) => {
    const rawUrl = req.url();
    if (rawUrl.startsWith('data:') || rawUrl.startsWith('blob:') || rawUrl.startsWith('about:')) {
      return;
    }
    try {
      const parsed = new URL(rawUrl);
      if (parsed.hostname !== '127.0.0.1') {
        collectors.externalRequests.push(rawUrl);
      }
    } catch {
      collectors.externalRequests.push(rawUrl);
    }
  });
  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      collectors.consoleErrors.push(msg.text());
    }
  });
  page.on('pageerror', (err) => {
    collectors.pageErrors.push(String(err));
  });
}

async function instrumentNoEventSource(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const w = window as unknown as Record<string, unknown>;
    w['__eventSourceCount'] = 0;
    const OriginalES = window.EventSource;
    if (typeof OriginalES === 'function') {
      const ProxyES = new Proxy(OriginalES, {
        construct(target, args, newTarget) {
          w['__eventSourceCount'] = Number(w['__eventSourceCount'] ?? 0) + 1;
          return Reflect.construct(target, args, newTarget);
        },
      });
      Object.defineProperty(window, 'EventSource', {
        value: ProxyES,
        configurable: true,
        writable: true,
      });
    }
  });
}

async function readMetaToken(page: Page): Promise<string> {
  const token = await page.locator('meta[name="cockpit-token"]').getAttribute('content');
  expect(token).toBeTruthy();
  return token ?? '';
}

async function assertNoHorizontalOverflow(page: Page, label: string): Promise<void> {
  const metrics = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }));
  expect(
    metrics.scrollWidth,
    `Horizontal overflow detected on ${label}: scrollWidth=${metrics.scrollWidth} > clientWidth=${metrics.clientWidth}`,
  ).toBeLessThanOrEqual(metrics.clientWidth);
}

test.describe.serial('FibCockpit E2E — Real Embedded Binary (0 CU)', () => {
  let harness: CockpitHarness;
  let sharedPage: Page;
  const collectors: RuntimeCollectors = {
    externalRequests: [],
    consoleErrors: [],
    pageErrors: [],
  };
  let studioCpuCertId = '';
  let studioGpuCertId = '';

  test.beforeAll(async ({ browser }) => {
    test.setTimeout(120_000);
    harness = await startCockpitHarness();
    const context = await browser.newContext({
      viewport: { width: 1440, height: 900 },
      acceptDownloads: true,
    });
    sharedPage = await context.newPage();
    await instrumentNoEventSource(sharedPage);
    attachGuards(sharedPage, collectors);
  });

  test.afterAll(async () => {
    if (sharedPage) {
      await sharedPage.context().close();
    }
    if (harness) {
      await harness.stop();
    }
  });

  test('1. Security headers, strict CSP, auth token guard, and 400 Colab consent guard', async () => {
    const response = await sharedPage.goto(`${harness.baseUrl}/#dashboard`, { waitUntil: 'domcontentloaded' });
    expect(response).not.toBeNull();
    expect(response?.status()).toBe(200);

    const headers = response?.headers() ?? {};
    const csp = headers['content-security-policy'] ?? '';
    expect(csp).toContain("default-src 'self'");
    expect(csp).toContain("script-src 'self'");
    expect(csp).toContain("style-src 'self'");
    expect(csp).toContain("form-action 'self'");
    expect(csp).toContain("object-src 'none'");
    expect(csp).toContain("frame-ancestors 'none'");
    expect(headers['x-frame-options']).toBe('DENY');
    expect(headers['x-content-type-options']).toBe('nosniff');
    expect(headers['cross-origin-resource-policy']).toBe('same-origin');
    expect(headers['cache-control']).toContain('no-store');

    // Missing X-Cockpit-Token on GET /api/v1/doctor must be rejected with 403.
    const unauthDoctor = await sharedPage.request.get(`${harness.baseUrl}/api/v1/doctor`);
    expect(unauthDoctor.status()).toBe(403);

    // Paid Colab job without confirm_spend_cu: true must be rejected with 400.
    const token = await readMetaToken(sharedPage);
    const unconfirmedColab = await sharedPage.request.post(`${harness.baseUrl}/api/v1/jobs`, {
      headers: {
        'X-Cockpit-Token': token,
        'Content-Type': 'application/json',
      },
      data: {
        n: '100',
        targets: [{ target_id: 'colab:gpu', gpu_tier: 'L4' }],
      },
    });
    expect(unconfirmedColab.status()).toBe(400);

    // Unmeasured tier T4 without burn_rate must also be rejected with 400.
    const unmeasuredT4 = await sharedPage.request.post(`${harness.baseUrl}/api/v1/jobs`, {
      headers: {
        'X-Cockpit-Token': token,
        'Content-Type': 'application/json',
      },
      data: {
        n: '100',
        targets: [{ target_id: 'colab:gpu', gpu_tier: 'T4', confirm_spend_cu: true }],
      },
    });
    expect(unmeasuredT4.status()).toBe(400);
  });

  test('2. Dashboard, live fetch() SSE (0 EventSource), theme toggle + zero-FOUC, and keyboard a11y', async () => {
    // Verify TopBar live SSE connected without ever instantiating EventSource.
    await expect(sharedPage.getByText('SSE en direct')).toBeVisible({ timeout: 10_000 });
    const esCount = await sharedPage.evaluate(
      () => Number((window as unknown as Record<string, unknown>)['__eventSourceCount'] ?? 0),
    );
    expect(esCount).toBe(0);

    // Verify Dashboard 3 engine cards, 8 local build buttons (no GMP), hardware doctor card, and Colab 0 CU card.
    await expect(sharedPage.getByRole('heading', { name: /CPU \/ FibCalc/i })).toBeVisible();
    await expect(sharedPage.getByRole('heading', { name: /GPU \/ FibTitan/i })).toBeVisible();
    await expect(sharedPage.getByRole('heading', { name: /Colab \/ FibColab/i })).toBeVisible();
    await expect(sharedPage.locator('.build-grid button')).toHaveCount(8);
    await expect(sharedPage.getByRole('button', { name: /GMP/i })).toHaveCount(0);
    await expect(sharedPage.getByRole('heading', { name: /Diagnostic matériel local/i })).toBeVisible();
    await expect(sharedPage.getByRole('heading', { name: /Statut Google Colab/i })).toBeVisible();
    await expect(sharedPage.getByText('42.50 CU').first()).toBeVisible({ timeout: 10_000 });
    await expect(sharedPage.getByText('4/4 scopes valides')).toBeVisible();

    // Verify Black Dark Orange Brûlé dark palette colors.
    const darkPalette = await sharedPage.evaluate(() => {
      const bodyBg = getComputedStyle(document.body).backgroundColor;
      const primaryBtn = document.querySelector('.btn-primary');
      const primaryBg = primaryBtn ? getComputedStyle(primaryBtn).backgroundColor : '';
      return { bodyBg, primaryBg, theme: document.documentElement.dataset['theme'] };
    });
    expect(darkPalette.bodyBg).toBe('rgb(9, 9, 11)');
    expect(darkPalette.primaryBg).toBe('rgb(234, 88, 12)');

    // Verify mobile menu toggle is hidden on desktop 1440x900, desktop sidebar toggle and Stop all (0 CU) are visible, and TopBar brand is not underlined.
    await expect(sharedPage.locator('.nav-mobile-toggle')).toBeHidden();
    await expect(sharedPage.getByRole('button', { name: /Stop all \(0 CU\)/i })).toBeVisible();
    const desktopSidebarBtn = sharedPage.getByRole('button', { name: /Replier la barre latérale/i });
    await expect(desktopSidebarBtn).toBeVisible();
    await desktopSidebarBtn.click();
    await expect(sharedPage.locator('#cockpit-sidenav')).toBeHidden();
    await sharedPage.getByRole('button', { name: /Déplier la barre latérale/i }).click();
    await expect(sharedPage.locator('#cockpit-sidenav')).toBeVisible();

    const brandDeco = await sharedPage.locator('.topbar-brand').evaluate((el) => getComputedStyle(el).textDecorationLine);
    expect(brandDeco).toBe('none');

    // Capture screenshot 01: Dashboard Dark (1440x900).
    await saveNamedScreenshot(sharedPage, '01-dashboard-dark.png');

    // Navigate all 7 views and assert zero horizontal overflow and zero topbar occlusion across desktop & narrow viewports.
    for (const vp of [
      { width: 1440, height: 900 },
      { width: 1280, height: 800 },
      { width: 1024, height: 800 },
    ]) {
      await sharedPage.setViewportSize(vp);
      for (const route of ALL_ROUTES) {
        await sharedPage.locator(`#cockpit-sidenav a[href="${route.hash}"]`).click();
        await expect(sharedPage.getByRole('heading', { level: 1, name: route.heading })).toBeVisible();
        await assertNoHorizontalOverflow(sharedPage, `${route.hash} @ ${vp.width}x${vp.height}`);
        const geom = await sharedPage.evaluate(() => {
          const topbar = document.querySelector('header.topbar')?.getBoundingClientRect();
          const h1 = document.querySelector('main h1')?.getBoundingClientRect();
          const aside = document.querySelector('#cockpit-sidenav')?.getBoundingClientRect();
          return {
            topbarBottom: topbar?.bottom ?? 0,
            h1Top: h1?.top ?? 0,
            asideTop: aside?.top ?? 0,
          };
        });
        expect(geom.h1Top, `Topbar overlaps <h1> on ${route.hash} @ ${vp.width}x${vp.height}`).toBeGreaterThanOrEqual(
          geom.topbarBottom - 1,
        );
        expect(geom.asideTop, `Topbar overlaps <aside> on ${route.hash} @ ${vp.width}x${vp.height}`).toBeGreaterThanOrEqual(
          geom.topbarBottom - 1,
        );
      }
    }

    // Also verify narrow mobile viewport 582x800 has zero topbar occlusion and zero horizontal overflow on #colab and #verify.
    await sharedPage.setViewportSize({ width: 582, height: 800 });
    for (const hash of ['#dashboard', '#colab', '#verify'] as const) {
      await sharedPage.evaluate((h: string) => {
        window.location.hash = h;
      }, hash);
      await sharedPage.waitForTimeout(120);
      await assertNoHorizontalOverflow(sharedPage, `${hash} @ 582x800`);
      const narrowGeom = await sharedPage.evaluate(() => {
        const topbar = document.querySelector('header.topbar')?.getBoundingClientRect();
        const h1 = document.querySelector('main h1')?.getBoundingClientRect();
        return { topbarBottom: topbar?.bottom ?? 0, h1Top: h1?.top ?? 0 };
      });
      expect(narrowGeom.h1Top, `Topbar overlaps <h1> on ${hash} @ 582x800`).toBeGreaterThanOrEqual(
        narrowGeom.topbarBottom - 1,
      );
    }

    // Return to #dashboard at 1440x900 and verify JobsDrawer open + Escape close + keyboard focus ring.
    await sharedPage.setViewportSize({ width: 1440, height: 900 });
    await sharedPage.locator('#cockpit-sidenav a[href="#dashboard"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Tableau de bord/i })).toBeVisible();

    // Tab keyboard focus ring check.
    await sharedPage.keyboard.press('Tab');
    const focusInfo = await sharedPage.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      if (!el) {
        return { tag: '', outlineStyle: '', outlineWidth: '' };
      }
      const st = getComputedStyle(el);
      return { tag: el.tagName, outlineStyle: st.outlineStyle, outlineWidth: st.outlineWidth };
    });
    expect(focusInfo.tag).not.toBe('');
    expect(focusInfo.outlineStyle).not.toBe('none');
    expect(focusInfo.outlineWidth).not.toBe('0px');

    // Open JobsDrawer and verify Escape closes it.
    await sharedPage.getByRole('button', { name: /Jobs \(/i }).click();
    const drawer = sharedPage.getByRole('complementary', { name: 'Tiroir global des jobs' });
    await expect(drawer).toBeVisible();
    await sharedPage.keyboard.press('Escape');
    await expect(drawer).toBeHidden();

    // Toggle theme to high-contrast, capture screenshot 06, reload to verify theme-init.js zero-FOUC, then restore dark.
    const themeToggleBtn = sharedPage.getByRole('button', { name: /Orange Brûlé|Contraste élevé/i });
    await themeToggleBtn.click();
    await expect(sharedPage.locator('html')).toHaveAttribute('data-theme', 'high-contrast');
    const hcBg = await sharedPage.evaluate(() => getComputedStyle(document.body).backgroundColor);
    expect(hcBg).toBe('rgb(0, 0, 0)');

    await saveNamedScreenshot(sharedPage, '06-dashboard-high-contrast.png');

    await sharedPage.reload({ waitUntil: 'domcontentloaded' });
    await expect(sharedPage.getByText('SSE en direct')).toBeVisible({ timeout: 10_000 });
    await expect(sharedPage.locator('html')).toHaveAttribute('data-theme', 'high-contrast');
    const hcBgAfterReload = await sharedPage.evaluate(() => getComputedStyle(document.body).backgroundColor);
    expect(hcBgAfterReload).toBe('rgb(0, 0, 0)');

    // Switch back to dark palette and ensure discovery pills are settled before Studio.
    await sharedPage.getByRole('button', { name: /Contraste élevé/i }).click();
    await expect(sharedPage.locator('html')).toHaveAttribute('data-theme', 'dark');
    const restoredBg = await sharedPage.evaluate(() => getComputedStyle(document.body).backgroundColor);
    expect(restoredBg).toBe('rgb(9, 9, 11)');
    await expect(sharedPage.locator('.topbar').getByText('OK')).toHaveCount(3, { timeout: 10_000 });
  });

  test('3. Studio — BigInt precision (2.5e18), pre-flight plan, REAL dual-engine CPU + GPU calculation + SSE', async () => {
    await sharedPage.locator('#cockpit-sidenav a[href="#studio"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Studio comparatif/i })).toBeVisible();

    const nInput = sharedPage.locator('#studio-n-input');

    // Test BigInt precision at maximum allowed index 2_500_000_000_000_000_000 (no float64 truncation).
    await nInput.fill('2500000000000000000');
    const exactLabel = await sharedPage.locator('label[for="studio-n-input"]').innerText();
    expect(exactLabel.replace(/\s+/g, '')).toContain('N=2500000000000000000');

    // Enter N = 10000 and run pre-flight POST /api/v1/plan.
    await nInput.fill('10000');
    const planPromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/plan') && res.request().method() === 'POST',
    );
    await sharedPage.getByRole('button', { name: /Planifier pré-vol/i }).click();
    const planRes = await planPromise;
    expect(planRes.status()).toBe(200);
    await expect(sharedPage.getByRole('region', { name: 'Résultat de planification pré-vol' })).toBeVisible();

    // Verify --merkle-chunk defaults to 16M and launch REAL cpu:fibcalc + gpu:inproc.
    await expect(sharedPage.locator('#studio-merkle')).toHaveValue('16M');
    const createJobPromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/jobs') && res.request().method() === 'POST',
    );
    await sharedPage.getByRole('button', { name: /Lancer le calcul \(0 CU\)/i }).click();
    const createJobRes = await createJobPromise;
    expect(createJobRes.status()).toBe(202);
    const createdJob = (await createJobRes.json()) as { job_id: string };

    // Wait for SSE job.updated completion in UI.
    const activeJobSection = sharedPage.getByRole('region', { name: 'Résultats du job actif' });
    await expect(activeJobSection).toBeVisible();
    await expect(activeJobSection.getByText('Terminé').first()).toBeVisible({ timeout: 30_000 });
    await expect(activeJobSection.locator('tbody tr')).toHaveCount(2);

    // Wait until both rows show sci 3.364476e+2089 and ProofBadge.
    const cpuRow = activeJobSection.locator('tbody tr', { hasText: 'cpu:fibcalc' });
    const gpuRow = activeJobSection.locator('tbody tr', { hasText: 'gpu:inproc' });
    await expect(cpuRow).toContainText('3.364476e+2089', { timeout: 20_000 });
    await expect(gpuRow).toContainText('3.364476e+2089', { timeout: 20_000 });
    await expect(cpuRow.locator('.proof-badge')).toBeVisible();
    await expect(gpuRow.locator('.proof-badge')).toBeVisible();

    // Verify exact backend parity on fibc_sha256 & merkle_root_sha256 for the real job.
    const token = await readMetaToken(sharedPage);
    const jobResp = await sharedPage.request.get(`${harness.baseUrl}/api/v1/jobs/${createdJob.job_id}`, {
      headers: { 'X-Cockpit-Token': token },
    });
    expect(jobResp.status()).toBe(200);
    const jobData = (await jobResp.json()) as {
      status: string;
      targets: Array<{
        target_id: string;
        status: string;
        sci: string;
        fibc_sha256: string;
        merkle_root_sha256: string;
        cert_artifact_id: string;
      }>;
    };
    expect(jobData.status).toBe('completed');
    const cpuTarget = jobData.targets.find((t) => t.target_id === 'cpu:fibcalc');
    const gpuTarget = jobData.targets.find((t) => t.target_id === 'gpu:inproc');
    expect(cpuTarget).toBeDefined();
    expect(gpuTarget).toBeDefined();
    expect(cpuTarget?.sci).toBe('3.364476e+2089');
    expect(gpuTarget?.sci).toBe('3.364476e+2089');
    expect(cpuTarget?.fibc_sha256).toMatch(/^[0-9a-f]{64}$/);
    expect(gpuTarget?.fibc_sha256).toBe(cpuTarget?.fibc_sha256);
    expect(cpuTarget?.merkle_root_sha256).toMatch(/^[0-9a-f]{64}$/);
    expect(gpuTarget?.merkle_root_sha256).toBe(cpuTarget?.merkle_root_sha256);
    studioCpuCertId = cpuTarget?.cert_artifact_id ?? '';
    studioGpuCertId = gpuTarget?.cert_artifact_id ?? '';
    expect(studioCpuCertId).not.toBe('');
    expect(studioGpuCertId).not.toBe('');

    // Verify both fibc_sha256 and merkle_root_sha256 are displayed in Studio UI for CPU & GPU.
    const fibcPrefix = (cpuTarget?.fibc_sha256 ?? '').slice(0, 12);
    const merklePrefix = (cpuTarget?.merkle_root_sha256 ?? '').slice(0, 12);
    await expect(cpuRow).toContainText(fibcPrefix);
    await expect(gpuRow).toContainText(fibcPrefix);
    await expect(cpuRow).toContainText(merklePrefix);
    await expect(gpuRow).toContainText(merklePrefix);

    // Verify LogViewer received SSE target.log output.
    const logConsole = sharedPage.locator('.log-console');
    await expect(logConsole).toBeVisible();
    await expect(logConsole).toContainText('3.364476e+2089');

    // Scroll results section into clean view and capture screenshot 02.
    await activeJobSection.scrollIntoViewIfNeeded();
    await saveNamedScreenshot(sharedPage, '02-studio-results-dark.png');
  });

  test('4. Expert CPU, GPU (10B + infeasible 2.5e18 HTTP 200), and Colab (7 profiles, dialog modal, 0 CU purge)', async () => {
    // --- #cpu ---
    await sharedPage.locator('#cockpit-sidenav a[href="#cpu"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Expert CPU/i })).toBeVisible();
    const cpuAlgoValues = await sharedPage
      .locator('#cpu-algo option')
      .evaluateAll((opts) => opts.map((o) => (o as HTMLOptionElement).value));
    expect(cpuAlgoValues).toEqual(['fast', 'matrix', 'all']);
    await expect(sharedPage.locator('#cpu-cal-profile')).toHaveCount(0);
    await expect(sharedPage.getByText(/NTT Compact actif \(< 48G/i)).toBeVisible();

    // Backend v6 guards: legacy fft/gmp algos, calibration fields, and cpu-gmp build must return 400.
    const cpuToken = await readMetaToken(sharedPage);
    for (const badBody of [
      { n: '100', targets: [{ target_id: 'cpu:fibcalc', cpu_algo: 'fft' }] },
      { n: '100', targets: [{ target_id: 'cpu:fibcalc', cpu_algo: 'gmp' }] },
      { n: '100', targets: [{ target_id: 'cpu:fibcalc', calibrate: true }] },
    ]) {
      const badResp = await sharedPage.request.post(`${harness.baseUrl}/api/v1/jobs`, {
        headers: { 'X-Cockpit-Token': cpuToken, 'Content-Type': 'application/json' },
        data: badBody,
      });
      expect(badResp.status()).toBe(400);
    }
    const badBuildResp = await sharedPage.request.post(`${harness.baseUrl}/api/v1/build/cpu-gmp`, {
      headers: { 'X-Cockpit-Token': cpuToken, 'Content-Type': 'application/json' },
      data: {},
    });
    expect(badBuildResp.status()).toBe(400);

    await sharedPage.locator('#cpu-n-input').fill('1000');
    await sharedPage.getByRole('button', { name: /Exécuter fibcalc \(0 CU\)/i }).click();
    const cpuResultCard = sharedPage.getByRole('region', { name: 'Dernier résultat CPU' });
    await expect(cpuResultCard).toBeVisible({ timeout: 20_000 });
    await expect(cpuResultCard).toContainText('4.346656e+208', { timeout: 20_000 });
    await saveNamedScreenshot(sharedPage, '07-cpu-dark.png');

    // --- #gpu ---
    await sharedPage.locator('#cockpit-sidenav a[href="#gpu"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Expert GPU/i })).toBeVisible();

    // Plan for 10B (HTTP 200).
    await sharedPage.locator('#gpu-n-input').fill('10B');
    const gpuPlan10BPromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/plan') && res.request().method() === 'POST',
    );
    await sharedPage.getByRole('button', { name: /Simuler plan \(0 CU\)/i }).click();
    const gpuPlan10BRes = await gpuPlan10BPromise;
    expect(gpuPlan10BRes.status()).toBe(200);
    const gpuPlanSection = sharedPage.getByRole('region', { name: 'Simulation plan FibTitan' });
    await expect(gpuPlanSection).toBeVisible();

    // Plan for infeasible huge index 2_500_000_000_000_000_000 -> graceful HTTP 200 without crash.
    await sharedPage.locator('#gpu-n-input').fill('2500000000000000000');
    const gpuPlanHugePromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/plan') && res.request().method() === 'POST',
    );
    await sharedPage.getByRole('button', { name: /Simuler plan \(0 CU\)/i }).click();
    const gpuPlanHugeRes = await gpuPlanHugePromise;
    expect(gpuPlanHugeRes.status()).toBe(200);
    await expect(gpuPlanSection).toContainText('Non faisable');

    // --- #colab ---
    await sharedPage.locator('#cockpit-sidenav a[href="#colab"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Expert Google Colab/i })).toBeVisible();

    // Verify all 7 offline planner profiles exist.
    const profileRadios = sharedPage.locator('[role="radiogroup"][aria-label="Profils GPU Colab"] [role="radio"]');
    await expect(profileRadios).toHaveCount(7);
    await expect(sharedPage.locator('#colab-max-cu')).toHaveValue('10');

    for (const prof of ['L4', 'A100-80', 'T4', 'CPU'] as const) {
      await sharedPage.getByRole('radio', { name: new RegExp(`^${prof}\\b`) }).click();
      const colabPlanPromise = sharedPage.waitForResponse(
        (res) => res.url().endsWith('/api/v1/plan') && res.request().method() === 'POST',
      );
      await sharedPage.getByRole('button', { name: /Planifier hors-ligne \(0 CU\)/i }).click();
      const colabPlanRes = await colabPlanPromise;
      expect(colabPlanRes.status()).toBe(200);
      await expect(sharedPage.getByText(new RegExp(`Plan ${prof} ·`))).toBeVisible();
      if (prof === 'CPU') {
        await expect(sharedPage.getByText(/Plan CPU · Mode cpu/i)).toBeVisible();
      }
    }

    // Confirm T4 requires burn_rate when cleared.
    await sharedPage.getByRole('radio', { name: /^T4\b/ }).click();
    await sharedPage.locator('#colab-burn-rate').fill('');
    await expect(sharedPage.getByText(/exige un --burn-rate > 0/i)).toBeVisible();
    await expect(sharedPage.getByRole('button', { name: /Exécuter run-gpu \(confirmation CU\)/i })).toBeDisabled();

    // Switch to L4, trigger launch -> verify native <dialog> ColabConfirmModal opens with autofocus on Annuler.
    await sharedPage.getByRole('radio', { name: /^L4\b/ }).click();
    await sharedPage.getByRole('button', { name: /Exécuter run-gpu \(confirmation CU\)/i }).click();

    const dialog = sharedPage.locator('dialog');
    await expect(dialog).toBeVisible();
    const modalAttrs = await dialog.evaluate((el) => {
      const dlg = el as HTMLDialogElement;
      const activeText = (document.activeElement as HTMLElement | null)?.innerText?.trim() ?? '';
      return {
        open: dlg.open,
        isModal: dlg.matches(':modal'),
        closedby: dlg.getAttribute('closedby'),
        role: dlg.getAttribute('role'),
        ariaModal: dlg.getAttribute('aria-modal'),
        h1Count: dlg.querySelectorAll('h1').length,
        h2Count: dlg.querySelectorAll('h2').length,
        activeText,
      };
    });
    expect(modalAttrs.open).toBe(true);
    expect(modalAttrs.isModal).toBe(true);
    expect(modalAttrs.closedby).toBe('closerequest');
    expect(modalAttrs.role).toBeNull();
    expect(modalAttrs.ariaModal).toBeNull();
    expect(modalAttrs.h1Count).toBe(0);
    expect(modalAttrs.h2Count).toBe(1);
    expect(modalAttrs.activeText).toBe('Annuler');

    // Capture screenshot 03: ColabConfirmModal open (1440x900).
    await saveNamedScreenshot(sharedPage, '03-colab-modal-dark.png');

    // Press Escape to cancel cleanly (0 CU spent).
    await sharedPage.keyboard.press('Escape');
    await expect(dialog).toBeHidden();

    // Test Purger orphelins (0 CU).
    const stopOrphansPromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/colab/stop') && res.request().method() === 'POST',
    );
    await sharedPage.getByRole('button', { name: /Purger orphelins \(0 CU\)/i }).click();
    const stopOrphansRes = await stopOrphansPromise;
    expect(stopOrphansRes.status()).toBe(200);
    const stopJson = (await stopOrphansRes.json()) as { ok: boolean; scope: string; stopped: string[] };
    expect(stopJson.ok).toBe(true);
    expect(stopJson.scope).toBe('orphans');
  });

  test('5. Verify & Artifacts — inspect TitanCert, fibtitan & fibcalc verify, compare-certs MATCH, fib_94.fibc & 30s ticket', async () => {
    await sharedPage.locator('#cockpit-sidenav a[href="#verify"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Vérification/i })).toBeVisible();

    // Confirm generated CPU and GPU certs from Studio exist in Certificats tab.
    const cpuCertRow = sharedPage.locator('tbody tr', { hasText: studioCpuCertId });
    const gpuCertRow = sharedPage.locator('tbody tr', { hasText: studioGpuCertId });
    await expect(cpuCertRow).toBeVisible({ timeout: 10_000 });
    await expect(gpuCertRow).toBeVisible({ timeout: 10_000 });

    // Inspect CPU cert in TitanCert v1.1 inspector.
    await cpuCertRow.getByRole('button', { name: 'Inspecter' }).click();
    const inspector = sharedPage.getByRole('article', { name: 'Inspecteur visuel TitanCert v1.1' });
    await expect(inspector).toContainText('3.364476e+2089');
    await expect(inspector).toContainText('fibc_sha256');
    await expect(inspector).toContainText('merkle_root_sha256');

    // Verify cert with fibtitan.
    await sharedPage.locator('#verify-engine').selectOption('fibtitan');
    await cpuCertRow.getByRole('button', { name: 'Vérifier' }).click();
    const verifyResSection = sharedPage.getByRole('region', { name: 'Résultat de vérification cryptographique' });
    await expect(verifyResSection).toBeVisible({ timeout: 15_000 });
    await expect(verifyResSection).toContainText('Valide');

    // Verify cert with fibcalc (includes boundary_sha256).
    await sharedPage.locator('#verify-engine').selectOption('fibcalc');
    await cpuCertRow.getByRole('button', { name: 'Vérifier' }).click();
    await expect(verifyResSection).toContainText('fibcalc');
    await expect(verifyResSection).toContainText('Valide');
    await expect(verifyResSection).toContainText('boundary_sha256');

    // Compare CPU and GPU Studio certs -> MATCH!
    await sharedPage.locator('#compare-left').selectOption(studioCpuCertId);
    await sharedPage.locator('#compare-right').selectOption(studioGpuCertId);
    await sharedPage.getByRole('button', { name: /Comparer les 2 certificats/i }).click();
    const compareCard = sharedPage.getByRole('article', { name: 'Comparaison croisée de certificats' });
    await expect(compareCard).toContainText('MATCH', { timeout: 15_000 });
    await expect(compareCard).toContainText('CERT_COMPARE: MATCH');

    // Scroll compare + inspector split panel into view and capture screenshot 04.
    await compareCard.scrollIntoViewIfNeeded();
    await saveNamedScreenshot(sharedPage, '04-verify-compare-dark.png');

    // Verify artifacts table fits inside its card at narrow 582x800 without clipping Télécharger (30s).
    await sharedPage.setViewportSize({ width: 582, height: 800 });
    await assertNoHorizontalOverflow(sharedPage, '#verify artifacts @ 582x800');
    const verifyTableFit = await sharedPage.evaluate(() => {
      const wrap = document.querySelector('section[aria-label="Explorateur d\'artefacts confinés"] .table-wrap');
      const table = wrap?.querySelector('table.verify-table');
      return {
        wrapWidth: wrap?.clientWidth ?? 0,
        tableScrollWidth: table?.scrollWidth ?? 0,
      };
    });
    expect(verifyTableFit.tableScrollWidth, 'Verify artifacts table overflows at 582x800').toBeLessThanOrEqual(
      verifyTableFit.wrapWidth + 1,
    );
    await sharedPage.setViewportSize({ width: 1440, height: 900 });

    // Switch to golden contracts RO tab, verify GPU/contracts/fib_94.fibc (VERIFIED_END_TO_END).
    await sharedPage.getByRole('tab', { name: /Contrats dorés RO/i }).click();
    const fib94Row = sharedPage.locator('tbody tr', { hasText: 'fib_94.fibc' });
    await expect(fib94Row).toBeVisible();
    await sharedPage.locator('#verify-engine').selectOption('fibtitan');
    await fib94Row.getByRole('button', { name: 'Vérifier' }).click();
    await expect(verifyResSection).toContainText('Vérifié E2E', { timeout: 15_000 });
    await expect(verifyResSection).toContainText('1.974027e+19');

    // Test 30s single-use download ticket via UI button + verify single-use replay rejection via API.
    const ticketRespPromise = sharedPage.waitForResponse(
      (res) => res.url().includes('/api/v1/artifacts/contracts/fib_94.fibc/ticket'),
    );
    const downloadPromise = sharedPage.waitForEvent('download');
    await fib94Row.getByRole('button', { name: /Télécharger \(30s\)/i }).click();
    const [ticketResp, download] = await Promise.all([ticketRespPromise, downloadPromise]);
    expect(ticketResp.status()).toBe(200);
    const ticketData = (await ticketResp.json()) as { download_url: string };
    expect(download.suggestedFilename()).toBe('fib_94.fibc');
    const dlPath = await download.path();
    expect(dlPath).not.toBeNull();
    if (dlPath) {
      expect(fs.statSync(dlPath).size).toBe(40);
    }

    // Replaying the same single-use ticket must fail (401/403).
    const replayRes = await sharedPage.request.get(`${harness.baseUrl}${ticketData.download_url}`);
    expect([401, 403]).toContain(replayRes.status());
  });

  test('6. History — table, engine/status filters, native SVG LatencyChart, JSON & CSV export', async () => {
    await sharedPage.locator('#cockpit-sidenav a[href="#history"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Historique/i })).toBeVisible();

    const tableRows = sharedPage.locator('section[aria-label="Tableau des calculs persistés"] tbody tr');
    await expect(tableRows.first()).toBeVisible({ timeout: 10_000 });
    const initialCount = await tableRows.count();
    expect(initialCount).toBeGreaterThanOrEqual(2);

    // Verify History table fits at 1280x800 without clipping ProofBadge or Action button.
    await sharedPage.setViewportSize({ width: 1280, height: 800 });
    await assertNoHorizontalOverflow(sharedPage, '#history @ 1280x800');
    const histFit = await sharedPage.evaluate(() => {
      const wrap = document.querySelector('section[aria-label="Tableau des calculs persistés"] .table-wrap');
      const table = wrap?.querySelector('table');
      return {
        wrapWidth: wrap?.clientWidth ?? 0,
        tableScrollWidth: table?.scrollWidth ?? 0,
      };
    });
    expect(histFit.tableScrollWidth, 'History table overflows horizontally at 1280px').toBeLessThanOrEqual(
      histFit.wrapWidth + 2,
    );
    await sharedPage.setViewportSize({ width: 1440, height: 900 });

    // Assert native SVG LatencyChart renders with role="img", <title>, and both CPU & GPU bars.
    const chartSvg = sharedPage.locator('svg.chart-svg[role="img"]');
    await expect(chartSvg).toBeVisible();
    const chartTitle = await chartSvg.locator('title').textContent();
    expect(chartTitle).toBeTruthy();
    expect(await chartSvg.locator('rect.chart-bar-cpu').count()).toBeGreaterThanOrEqual(2);
    expect(await chartSvg.locator('rect.chart-bar-gpu').count()).toBeGreaterThanOrEqual(1);

    // Capture screenshot 05: History + native SVG LatencyChart (1440x900).
    await saveNamedScreenshot(sharedPage, '05-history-chart-dark.png');

    // Filter by engine and status.
    await sharedPage.locator('#hist-engine').selectOption('cpu');
    await sharedPage.locator('#hist-status').selectOption('completed');
    await sharedPage.getByRole('button', { name: 'Appliquer les filtres' }).click();
    await expect(tableRows.first()).toContainText('cpu:fibcalc');

    // Reset filters to all.
    await sharedPage.locator('#hist-engine').selectOption('all');
    await sharedPage.locator('#hist-status').selectOption('all');
    await sharedPage.getByRole('button', { name: 'Appliquer les filtres' }).click();
    await expect(tableRows).toHaveCount(initialCount);

    // Export JSON.
    const jsonDownloadPromise = sharedPage.waitForEvent('download');
    await sharedPage.getByRole('button', { name: 'Exporter JSON' }).click();
    const jsonDownload = await jsonDownloadPromise;
    expect(jsonDownload.suggestedFilename()).toBe('fibcockpit-history.json');
    const jsonPath = await jsonDownload.path();
    expect(jsonPath).not.toBeNull();
    if (jsonPath) {
      const parsed = JSON.parse(fs.readFileSync(jsonPath, 'utf8')) as { jobs: Array<{ n: string }> };
      expect(parsed.jobs.length).toBeGreaterThanOrEqual(2);
      expect(typeof parsed.jobs[0]?.n).toBe('string');
    }

    // Export CSV.
    const csvDownloadPromise = sharedPage.waitForEvent('download');
    await sharedPage.getByRole('button', { name: 'Exporter CSV' }).click();
    const csvDownload = await csvDownloadPromise;
    expect(csvDownload.suggestedFilename()).toBe('fibcockpit-history.csv');
    const csvPath = await csvDownload.path();
    expect(csvPath).not.toBeNull();
    if (csvPath) {
      const csvText = fs.readFileSync(csvPath, 'utf8');
      expect(csvText).toContain('job_id');
      expect(csvText).toContain('10000');
    }
  });

  test('7. Universal SSE progress — cpu:fibcalc (-progress-stderr) & gpu:inproc on N=1M with parity', async () => {
    const token = await readMetaToken(sharedPage);
    await sharedPage.locator('#cockpit-sidenav a[href="#studio"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Studio comparatif/i })).toBeVisible();

    await startSSEProgressSpy(sharedPage, token);
    let captured: CapturedProgressEvent[];
    let jobId = '';
    try {
      await sharedPage.locator('#studio-n-input').fill('1000000');
      const createJobPromise = sharedPage.waitForResponse(
        (res) => res.url().endsWith('/api/v1/jobs') && res.request().method() === 'POST',
      );
      await sharedPage.getByRole('button', { name: /Lancer le calcul \(0 CU\)/i }).click();
      const createJobRes = await createJobPromise;
      expect(createJobRes.status()).toBe(202);
      const created = (await createJobRes.json()) as { job_id: string };
      jobId = created.job_id;

      const activeJobSection = sharedPage.getByRole('region', { name: 'Résultats du job actif' });
      await expect(activeJobSection).toBeVisible();
      const cpuRow = activeJobSection.locator('tbody tr', { hasText: 'cpu:fibcalc' });
      const gpuRow = activeJobSection.locator('tbody tr', { hasText: 'gpu:inproc' });
      await expect(cpuRow).toContainText('1.953282e+208987', { timeout: 30_000 });
      await expect(gpuRow).toContainText('1.953282e+208987', { timeout: 30_000 });
      await expect(activeJobSection.getByText('Terminé').first()).toBeVisible({ timeout: 30_000 });
    } finally {
      captured = await stopSSEProgressSpy(sharedPage);
    }

    const jobEvents = captured.filter((ev) => ev.job_id === jobId);
    const cpuProgress = jobEvents.filter((ev) => ev.target_id === 'cpu:fibcalc');
    const gpuProgress = jobEvents.filter((ev) => ev.target_id === 'gpu:inproc');

    expect(cpuProgress.length, 'Expected SSE target.progress events from cpu:fibcalc -progress-stderr').toBeGreaterThanOrEqual(1);
    expect(gpuProgress.length, 'Expected SSE target.progress events from gpu:inproc').toBeGreaterThanOrEqual(1);
    expect(cpuProgress.some((ev) => ev.phase === 'doubling' || ev.phase === 'cert')).toBe(true);
    expect(gpuProgress.some((ev) => ev.phase === 'inproc_doubling' || ev.phase === 'inproc_cert')).toBe(true);
    expect(cpuProgress.some((ev) => BigInt(ev.step) >= BigInt(ev.total) && BigInt(ev.total) > 0n)).toBe(true);
    expect(gpuProgress.some((ev) => BigInt(ev.step) >= BigInt(ev.total) && BigInt(ev.total) > 0n)).toBe(true);

    // Verify backend SHA-256 and Merkle parity on F(1M).
    const jobResp = await sharedPage.request.get(`${harness.baseUrl}/api/v1/jobs/${jobId}`, {
      headers: { 'X-Cockpit-Token': token },
    });
    expect(jobResp.status()).toBe(200);
    const jobData = (await jobResp.json()) as {
      status: string;
      targets: Array<{ target_id: string; sci: string; fibc_sha256: string; merkle_root_sha256: string }>;
    };
    expect(jobData.status).toBe('completed');
    const cpuT = jobData.targets.find((t) => t.target_id === 'cpu:fibcalc');
    const gpuT = jobData.targets.find((t) => t.target_id === 'gpu:inproc');
    expect(cpuT?.sci).toBe('1.953282e+208987');
    expect(gpuT?.sci).toBe('1.953282e+208987');
    expect(gpuT?.fibc_sha256).toBe(cpuT?.fibc_sha256);
    expect(gpuT?.merkle_root_sha256).toBe(cpuT?.merkle_root_sha256);

    // Verify #cpu view no longer shows legacy non-granular disclaimer.
    await sharedPage.locator('#cockpit-sidenav a[href="#cpu"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Expert CPU/i })).toBeVisible();
    await expect(sharedPage.getByText(/progression non granulaire/i)).toHaveCount(0);
  });

  test('8. Checkpoints OOC (list/resume/DELETE D-08 + negative guards) & MerkleProofTree SVG inspector', async () => {
    const token = await readMetaToken(sharedPage);

    // --- #gpu Checkpoints OOC ---
    await sharedPage.locator('#cockpit-sidenav a[href="#gpu"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Expert GPU/i })).toBeVisible();

    const ckptSection = sharedPage.getByRole('region', { name: 'Checkpoints OOC fibtitan-ckpt-v1' });
    await expect(ckptSection).toBeVisible();
    const seedRow = ckptSection.locator('tbody tr', { hasText: 'ckpt_e2e_seed' });
    await expect(seedRow).toBeVisible({ timeout: 10_000 });
    await expect(seedRow).toContainText('Signé');

    // Select checkpoint for --resume and verify form updates.
    await seedRow.getByRole('button', { name: /Reprendre \(--resume\)/i }).click();
    await expect(sharedPage.locator('#gpu-n-input')).toHaveValue('1000000');
    await expect(sharedPage.locator('#gpu-resume-id')).toHaveValue('ckpt_e2e_seed');

    // Delete checkpoint via UI -> DELETE /api/v1/checkpoints/ckpt_e2e_seed (204 No Content).
    const deleteRespPromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/checkpoints/ckpt_e2e_seed') && res.request().method() === 'DELETE',
    );
    await seedRow.getByRole('button', { name: /Supprimer \(D-08\)/i }).click();
    const deleteResp = await deleteRespPromise;
    expect(deleteResp.status()).toBe(204);
    await expect(seedRow).toHaveCount(0);
    expect(fs.existsSync(path.join(harness.dataDir, 'checkpoints', 'ckpt_e2e_seed'))).toBe(false);

    // API negative guards on checkpoints routes.
    const unauthList = await sharedPage.request.get(`${harness.baseUrl}/api/v1/checkpoints`);
    expect(unauthList.status()).toBe(403);

    const traversalDelete = await sharedPage.request.delete(`${harness.baseUrl}/api/v1/checkpoints/bad..id`, {
      headers: { 'X-Cockpit-Token': token },
    });
    expect(traversalDelete.status()).toBe(400);

    const missingDelete = await sharedPage.request.delete(`${harness.baseUrl}/api/v1/checkpoints/nonexistent_ckpt`, {
      headers: { 'X-Cockpit-Token': token },
    });
    expect(missingDelete.status()).toBe(404);

    const crossOriginDelete = await sharedPage.request.delete(`${harness.baseUrl}/api/v1/checkpoints/ckpt_e2e_seed`, {
      headers: {
        'X-Cockpit-Token': token,
        Origin: 'https://evil.example',
      },
    });
    expect(crossOriginDelete.status()).toBe(403);

    // --- #verify MerkleProofTree SVG on GPU/contracts/fib_94.fibc ---
    await sharedPage.locator('#cockpit-sidenav a[href="#verify"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Vérification/i })).toBeVisible();
    await sharedPage.getByRole('tab', { name: /Contrats dorés RO/i }).click();

    await sharedPage.locator('#verify-engine').selectOption('fibtitan');
    await sharedPage.locator('#verify-merkle').selectOption('1M');
    await sharedPage.locator('#verify-merkle-chunk-idx').fill('0');

    const fib94Row = sharedPage.locator('tbody tr', { hasText: 'fib_94.fibc' });
    await expect(fib94Row).toBeVisible();
    await fib94Row.getByRole('button', { name: 'Vérifier' }).click();

    const verifyResSection = sharedPage.getByRole('region', { name: 'Résultat de vérification cryptographique' });
    await expect(verifyResSection).toContainText('Vérifié E2E', { timeout: 15_000 });

    const merkleTree = sharedPage.getByTestId('merkle-proof-tree');
    await expect(merkleTree).toBeVisible();
    const merkleSvg = merkleTree.locator('svg.merkle-svg[role="img"]');
    await expect(merkleSvg).toBeVisible();
    expect(await merkleSvg.locator('title').textContent()).toContain('RFC 6962');
    expect(await merkleTree.locator('[style]').count()).toBe(0);
    await assertNoHorizontalOverflow(sharedPage, '#verify MerkleProofTree (dark)');

    // Toggle high-contrast on MerkleProofTree and verify no overflow, then restore dark.
    await sharedPage.getByRole('button', { name: /Orange Brûlé|Contraste élevé/i }).click();
    await expect(sharedPage.locator('html')).toHaveAttribute('data-theme', 'high-contrast');
    await expect(merkleSvg).toBeVisible();
    await assertNoHorizontalOverflow(sharedPage, '#verify MerkleProofTree (high-contrast)');
    await sharedPage.getByRole('button', { name: /Contraste élevé/i }).click();
    await expect(sharedPage.locator('html')).toHaveAttribute('data-theme', 'dark');

    // Negative witness: out-of-bounds chunk index 99 -> ERR_VERIFY_FAILED.
    await sharedPage.locator('#verify-merkle-chunk-idx').fill('99');
    await fib94Row.getByRole('button', { name: 'Vérifier' }).click();
    await expect(verifyResSection).toContainText('ERR_VERIFY_FAILED', { timeout: 15_000 });
  });

  test('9. SSH VM (USD/h) 400 guards, #colab & #studio UI toggle + unified USD modal (0 USD)', async () => {
    const token = await readMetaToken(sharedPage);

    // Backend 400 guards for --provider ssh (0 USD).
    const baseValidSSHTarget = {
      target_id: 'colab:gpu',
      provider: 'ssh',
      ssh_host: 'gpu-nvme-01.example.com',
      ssh_port: 22,
      ssh_user: 'ubuntu',
      ssh_key: '/home/ubuntu/.ssh/id_ed25519',
      remote_work_dir: '/var/tmp/fibcolab',
      hourly_rate_usd: 1.5,
      max_usd: 5.0,
      confirm_spend: true,
    };

    const invalidSSHPayloads = [
      { n: '100', timeout_sec: 3600, targets: [{ ...baseValidSSHTarget, confirm_spend: false }] },
      { n: '100', timeout_sec: 3600, targets: [{ ...baseValidSSHTarget, hourly_rate_usd: 0 }] },
      { n: '100', timeout_sec: 3600, targets: [{ ...baseValidSSHTarget, max_usd: 100.01 }] },
      { n: '100', timeout_sec: 43201, targets: [baseValidSSHTarget] },
      { n: '100', timeout_sec: 3600, targets: [{ ...baseValidSSHTarget, ssh_host: '-oProxyCommand=id' }] },
    ];
    for (const payload of invalidSSHPayloads) {
      const resp = await sharedPage.request.post(`${harness.baseUrl}/api/v1/jobs`, {
        headers: {
          'X-Cockpit-Token': token,
          'Content-Type': 'application/json',
        },
        data: payload,
      });
      expect(resp.status(), `Expected 400 for invalid SSH payload ${JSON.stringify(payload)}`).toBe(400);
    }

    // --- #colab SSH VM (USD/h) UI toggle & unified ColabConfirmModal ---
    await sharedPage.locator('#cockpit-sidenav a[href="#colab"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Expert Google Colab/i })).toBeVisible();

    const colabProviderTabs = sharedPage.getByRole('tablist', { name: 'Fournisseur distant' });
    await colabProviderTabs.getByRole('tab', { name: 'SSH VM (USD/h)' }).click();
    await expect(sharedPage.getByText('USD · SSH VM')).toBeVisible();

    await sharedPage.locator('#colab-ssh-host').fill('gpu-nvme-01.example.com');
    await sharedPage.locator('#colab-ssh-user').fill('ubuntu');
    await sharedPage.locator('#colab-ssh-key').fill('/home/ubuntu/.ssh/id_ed25519');
    await sharedPage.locator('#colab-hourly-usd').fill('1.50');
    await sharedPage.locator('#colab-max-usd').fill('5');
    await sharedPage.locator('#colab-ssh-timeout').fill('3600');

    await sharedPage.getByRole('button', { name: /Exécuter run-gpu \(confirmation USD\)/i }).click();
    const dialog = sharedPage.locator('dialog');
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText('USD');
    await expect(dialog).toContainText(/résiliez manuellement/i);
    const colabActiveBtn = await dialog.evaluate(() => (document.activeElement as HTMLElement | null)?.innerText?.trim() ?? '');
    expect(colabActiveBtn).toBe('Annuler');
    await sharedPage.keyboard.press('Escape');
    await expect(dialog).toBeHidden();

    // --- #studio SSH VM (USD/h) UI toggle & unified ColabConfirmModal ---
    await sharedPage.locator('#cockpit-sidenav a[href="#studio"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Studio comparatif/i })).toBeVisible();

    await sharedPage.locator('label.target-option', { hasText: 'colab:gpu' }).click();
    const studioProviderTabs = sharedPage.getByRole('tablist', { name: 'Fournisseur distant Studio' });
    await expect(studioProviderTabs).toBeVisible();
    await studioProviderTabs.getByRole('tab', { name: 'SSH VM (USD/h)' }).click();

    await sharedPage.locator('#studio-ssh-host').fill('gpu-nvme-01.example.com');
    await sharedPage.locator('#studio-ssh-user').fill('ubuntu');
    await sharedPage.locator('#studio-ssh-key').fill('/home/ubuntu/.ssh/id_ed25519');
    await sharedPage.locator('#studio-ssh-hourly').fill('1.50');
    await sharedPage.locator('#studio-ssh-maxusd').fill('5');

    await sharedPage.getByRole('button', { name: /Lancer \(avec confirmation USD\)/i }).click();
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText('USD');
    await expect(dialog).toContainText(/résiliez manuellement/i);
    await sharedPage.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    // Uncheck colab:gpu so #studio returns to local 0-CU targets for Test 10.
    await sharedPage.locator('label.target-option', { hasText: 'colab:gpu' }).click();
  });

  test('10. Lucas LUCC v1 & TitanCert v1.2 — 400 invalid sequence guard, lucas_93.lucc verify, dual-engine pair & global zero-error audit', async () => {
    const token = await readMetaToken(sharedPage);

    // PROTO-04 negative witnesses: invalid sequence rejected with 400 on /api/v1/jobs and /api/v1/plan.
    const badJobSeq = await sharedPage.request.post(`${harness.baseUrl}/api/v1/jobs`, {
      headers: { 'X-Cockpit-Token': token, 'Content-Type': 'application/json' },
      data: { n: '93', sequence: 'tribonacci', targets: [{ target_id: 'cpu:fibcalc' }] },
    });
    expect(badJobSeq.status()).toBe(400);

    const badPlanSeq = await sharedPage.request.post(`${harness.baseUrl}/api/v1/plan`, {
      headers: { 'X-Cockpit-Token': token, 'Content-Type': 'application/json' },
      data: { n: '93', sequence: 'tribonacci', targets: ['gpu:inproc'] },
    });
    expect(badPlanSeq.status()).toBe(400);

    // Verify sequence selectors exist across #cpu, #gpu, #colab, and #studio.
    await sharedPage.locator('#cockpit-sidenav a[href="#cpu"]').click();
    await expect(sharedPage.locator('#cpu-sequence')).toBeVisible();
    await sharedPage.locator('#cockpit-sidenav a[href="#gpu"]').click();
    await expect(sharedPage.locator('#gpu-sequence')).toBeVisible();
    await sharedPage.locator('#cockpit-sidenav a[href="#colab"]').click();
    await expect(sharedPage.locator('#colab-sequence')).toBeVisible();

    // Verify golden contract GPU/contracts/lucas_93.lucc in #verify.
    await sharedPage.locator('#cockpit-sidenav a[href="#verify"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Vérification/i })).toBeVisible();
    await sharedPage.getByRole('tab', { name: /Contrats dorés RO/i }).click();
    await sharedPage.locator('#verify-engine').selectOption('fibtitan');
    await sharedPage.locator('#verify-merkle-chunk-idx').fill('');

    const lucas93Row = sharedPage.locator('tbody tr', { hasText: 'lucas_93.lucc' });
    await expect(lucas93Row).toBeVisible({ timeout: 10_000 });
    await expect(lucas93Row).toContainText('lucc');
    await lucas93Row.getByRole('button', { name: 'Vérifier' }).click();

    const verifyResSection = sharedPage.getByRole('region', { name: 'Résultat de vérification cryptographique' });
    await expect(verifyResSection).toContainText('Vérifié E2E', { timeout: 15_000 });
    await expect(verifyResSection).toContainText('Sequence: lucas');
    await expect(verifyResSection).toContainText('2.728039e+19');

    // Run REAL dual-engine CPU + GPU calculation in mode sequence=pair at N=93 -> TitanCert v1.2 + Pell Identity OK.
    await sharedPage.locator('#cockpit-sidenav a[href="#studio"]').click();
    await expect(sharedPage.getByRole('heading', { level: 1, name: /Studio comparatif/i })).toBeVisible();
    await sharedPage.locator('#studio-sequence').selectOption('pair');
    await sharedPage.locator('#studio-n-input').fill('93');

    const createPairPromise = sharedPage.waitForResponse(
      (res) => res.url().endsWith('/api/v1/jobs') && res.request().method() === 'POST',
    );
    await sharedPage.getByRole('button', { name: /Lancer le calcul \(0 CU\)/i }).click();
    const createPairRes = await createPairPromise;
    expect(createPairRes.status()).toBe(202);
    const pairJob = (await createPairRes.json()) as { job_id: string };

    const activeJobSection = sharedPage.getByRole('region', { name: 'Résultats du job actif' });
    const cpuRow = activeJobSection.locator('tbody tr', { hasText: 'cpu:fibcalc' });
    const gpuRow = activeJobSection.locator('tbody tr', { hasText: 'gpu:inproc' });
    await expect(cpuRow).toContainText('1.220016e+19', { timeout: 25_000 });
    await expect(cpuRow).toContainText('2.728039e+19', { timeout: 25_000 });
    await expect(gpuRow).toContainText('1.220016e+19', { timeout: 25_000 });
    await expect(gpuRow).toContainText('2.728039e+19', { timeout: 25_000 });
    await expect(cpuRow).toContainText('Pell Identity OK');
    await expect(gpuRow).toContainText('Pell Identity OK');
    await expect(activeJobSection).toContainText('Parité multi-moteurs confirmée');

    // Confirm backend v1.2 parity on both fibc_sha256 and lucc_sha256, and compare-certs MATCH.
    const pairJobResp = await sharedPage.request.get(`${harness.baseUrl}/api/v1/jobs/${pairJob.job_id}`, {
      headers: { 'X-Cockpit-Token': token },
    });
    expect(pairJobResp.status()).toBe(200);
    const pairData = (await pairJobResp.json()) as {
      status: string;
      sequence: string;
      targets: Array<{
        target_id: string;
        fibc_sha256: string;
        lucc_sha256: string;
        lucas_identity_ok: boolean;
        cert_artifact_id: string;
      }>;
    };
    expect(pairData.status).toBe('completed');
    expect(pairData.sequence).toBe('pair');
    const pairCpu = pairData.targets.find((t) => t.target_id === 'cpu:fibcalc');
    const pairGpu = pairData.targets.find((t) => t.target_id === 'gpu:inproc');
    expect(pairCpu?.lucas_identity_ok).toBe(true);
    expect(pairGpu?.lucas_identity_ok).toBe(true);
    expect(pairCpu?.fibc_sha256).toMatch(/^[0-9a-f]{64}$/);
    expect(pairGpu?.fibc_sha256).toBe(pairCpu?.fibc_sha256);
    expect(pairCpu?.lucc_sha256).toMatch(/^[0-9a-f]{64}$/);
    expect(pairGpu?.lucc_sha256).toBe(pairCpu?.lucc_sha256);

    // Inspect TitanCert v1.2 and run cross-compare MATCH in #verify.
    await sharedPage.locator('#cockpit-sidenav a[href="#verify"]').click();
    await sharedPage.getByRole('tab', { name: /Certificats/i }).click();
    await sharedPage.getByRole('button', { name: 'Actualiser la liste' }).click();
    const pairCpuCertId = pairCpu?.cert_artifact_id ?? '';
    const pairGpuCertId = pairGpu?.cert_artifact_id ?? '';
    const pairCertRow = sharedPage.locator('tbody tr', { hasText: pairCpuCertId });
    await expect(pairCertRow).toBeVisible({ timeout: 10_000 });
    await pairCertRow.getByRole('button', { name: 'Inspecter' }).click();
    const inspector = sharedPage.getByRole('article', { name: 'Inspecteur visuel TitanCert v1.1' });
    await expect(inspector).toContainText('titancert-v1.2');
    await expect(inspector).toContainText('Sequence: pair');
    await expect(inspector).toContainText('Pell Identity OK');
    await expect(inspector).toContainText('lucc_sha256');

    await sharedPage.locator('#compare-left').selectOption(pairCpuCertId);
    await sharedPage.locator('#compare-right').selectOption(pairGpuCertId);
    await sharedPage.getByRole('button', { name: /Comparer les 2 certificats/i }).click();
    const compareCard = sharedPage.getByRole('article', { name: 'Comparaison croisée de certificats' });
    await expect(compareCard).toContainText('MATCH', { timeout: 15_000 });

    // Confirm #history shows sequence badge 'pair' and 'Pell Identity OK'.
    await sharedPage.locator('#cockpit-sidenav a[href="#history"]').click();
    const historyRow = sharedPage.locator('section[aria-label="Tableau des calculs persistés"] tbody tr', {
      hasText: pairJob.job_id,
    });
    await expect(historyRow).toBeVisible({ timeout: 10_000 });
    await expect(historyRow).toContainText('pair');
    await expect(historyRow).toContainText('Pell Identity OK');

    // Final global zero-external-network, zero-console-error, zero-pageerror, zero-EventSource assertions.
    expect(collectors.externalRequests, `External requests detected: ${collectors.externalRequests.join(', ')}`).toEqual([]);
    expect(collectors.consoleErrors, `Console errors detected: ${collectors.consoleErrors.join(' | ')}`).toEqual([]);
    expect(collectors.pageErrors, `Uncaught page errors detected: ${collectors.pageErrors.join(' | ')}`).toEqual([]);
    const finalEsCount = await sharedPage.evaluate(
      () => Number((window as unknown as Record<string, unknown>)['__eventSourceCount'] ?? 0),
    );
    expect(finalEsCount).toBe(0);
  });
});
