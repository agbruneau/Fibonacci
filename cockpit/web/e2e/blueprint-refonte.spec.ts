import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { expect, test, type Download, type Page } from "@playwright/test";
import { startCockpitServer, type CockpitInstance } from "./cockpitHarness";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(HERE, "../../..");
const CAPTURES_DIR = path.resolve(HERE, "../test-results/blueprint-captures");

interface RawHttpResult {
  statusCode: number;
  headers: http.IncomingHttpHeaders;
  body: string;
}

function sendRawHttpGet(
  port: number,
  rawPath: string,
): Promise<RawHttpResult> {
  return new Promise((resolve, reject) => {
    const req = http.request(
      {
        hostname: "127.0.0.1",
        port,
        path: rawPath,
        method: "GET",
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on("data", (chunk: Buffer) => chunks.push(chunk));
        res.on("end", () => {
          resolve({
            statusCode: res.statusCode ?? 0,
            headers: res.headers,
            body: Buffer.concat(chunks).toString("utf8"),
          });
        });
      },
    );
    req.on("error", reject);
    req.end();
  });
}

async function readDownloadBuffer(download: Download): Promise<Buffer> {
  const filePath = await download.path();
  if (filePath) {
    return fs.readFileSync(filePath);
  }
  const stream = await download.createReadStream();
  if (!stream) {
    throw new Error("Download stream unavailable");
  }
  const chunks: Buffer[] = [];
  for await (const chunk of stream) {
    chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk));
  }
  return Buffer.concat(chunks);
}

async function ensureTheme(
  page: Page,
  desired: "dark" | "high-contrast",
): Promise<void> {
  const themeBtn = page.getByRole("button", { name: "Haut contraste" });
  await expect(themeBtn).toBeVisible();
  const currentPressed = await themeBtn.getAttribute("aria-pressed");
  const wantPressed = desired === "high-contrast" ? "true" : "false";
  if (currentPressed !== wantPressed) {
    const configPut = page.waitForResponse(
      (res) =>
        res.url().includes("/api/v1/config") &&
        res.request().method() === "PUT" &&
        res.status() === 200,
    );
    await themeBtn.click();
    await configPut;
  }
  if (desired === "high-contrast") {
    await expect(page.locator("html")).toHaveAttribute(
      "data-theme",
      "high-contrast",
    );
    await expect(themeBtn).toHaveAttribute("aria-pressed", "true");
  } else {
    await expect(page.locator("html")).not.toHaveAttribute(
      "data-theme",
      "high-contrast",
    );
    await expect(themeBtn).toHaveAttribute("aria-pressed", "false");
  }
}

test.describe("Task 11: Refonte Black Dark Blueprint, HC AAA, Atlas postMessage & Captures (0 CU)", () => {
  let server: CockpitInstance;

  test.beforeAll(async () => {
    fs.mkdirSync(CAPTURES_DIR, { recursive: true });
    server = await startCockpitServer();
  });

  test.afterAll(async () => {
    if (server) {
      await server.stop();
    }
  });

  test("1_high_contrast_persists_after_reload_and_hash_routing_supports_back_forward", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page.getByText("0 CU — Mode local strict").first(),
    ).toBeVisible();

    // Bascule vers High Contrast AAA + persistance serveur PUT /api/v1/config
    await ensureTheme(page, "high-contrast");

    // Rechargement complet (F5) : le thème high-contrast doit être restauré depuis GET /api/v1/config
    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(page.locator("html")).toHaveAttribute(
      "data-theme",
      "high-contrast",
    );
    await expect(
      page.getByRole("button", { name: "Haut contraste" }),
    ).toHaveAttribute("aria-pressed", "true");

    // Retour thème Black Dark Blueprint pour la suite
    await ensureTheme(page, "dark");

    // Routage hash direct vers #experts/fibgpu-colab
    await page.goto(`${server.url}/#experts/fibgpu-colab`, {
      waitUntil: "domcontentloaded",
    });
    await expect(
      page.getByRole("heading", { name: /Panneaux Experts par module/i }),
    ).toBeVisible();
    await expect(
      page.getByRole("tab", { name: /FibGPU Colab/i }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(
      page.getByText(/Google Colab est désactivé par défaut/i),
    ).toBeVisible();

    // Navigation Studio -> Architecture puis Précédent / Suivant navigateur
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Studio" })
      .click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await expect.poll(() => new URL(page.url()).hash).toBe("#studio");

    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Architecture" })
      .click();
    await expect(page.getByTestId("architecture-view")).toBeVisible();
    await expect
      .poll(() => new URL(page.url()).hash)
      .toMatch(/^#architecture/);

    await page.goBack();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await expect.poll(() => new URL(page.url()).hash).toBe("#studio");

    await page.goBack();
    await expect(
      page.getByRole("tab", { name: /FibGPU Colab/i }),
    ).toHaveAttribute("aria-selected", "true");
    await expect
      .poll(() => new URL(page.url()).hash)
      .toBe("#experts/fibgpu-colab");

    await page.goForward();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await expect.poll(() => new URL(page.url()).hash).toBe("#studio");
  });

  test("2_responsive_mobile_375_tablet_768_and_topbar_1280_no_clipping", async ({
    page,
  }) => {
    // 2a. Desktop 1440×900 et 1280×720 : .topbar-mobile-menu-btn masqué, topbar 48px, 0 clipping
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page
        .getByRole("region", { name: "Matrice des cibles locales" })
        .getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible({
      timeout: 10_000,
    });
    await ensureTheme(page, "dark");

    const mobileMenuBtn = page.getByRole("button", {
      name: "Ouvrir le menu de navigation",
    });
    await expect(mobileMenuBtn).toBeHidden();
    await expect(page.locator("nav.cockpit-rail")).toBeVisible();

    await page.setViewportSize({ width: 1280, height: 720 });
    await expect(mobileMenuBtn).toBeHidden();
    await expect(page.locator("nav.cockpit-rail")).toBeVisible();

    const topbarMetrics = await page.evaluate(() => {
      const topbar = document.querySelector(".cockpit-topbar");
      if (!topbar) return null;
      const tbRect = topbar.getBoundingClientRect();
      const children = Array.from(
        topbar.querySelectorAll("button, .status-badge, .topbar-brand"),
      );
      const clipped: string[] = [];
      for (const el of children) {
        const style = window.getComputedStyle(el);
        if (style.display === "none" || style.visibility === "hidden") continue;
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0) continue;
        if (
          r.left < tbRect.left - 1 ||
          r.right > tbRect.right + 1 ||
          r.top < tbRect.top - 1 ||
          r.bottom > tbRect.bottom + 1
        ) {
          clipped.push(
            `${el.textContent?.trim() ?? el.tagName} (${Math.round(r.left)}..${Math.round(r.right)} vs ${Math.round(tbRect.left)}..${Math.round(tbRect.right)})`,
          );
        }
      }
      return {
        height: Math.round(tbRect.height),
        scrollWidth: topbar.scrollWidth,
        clientWidth: topbar.clientWidth,
        docScrollWidth: document.documentElement.scrollWidth,
        clipped,
      };
    });

    expect(topbarMetrics).not.toBeNull();
    expect(topbarMetrics!.height).toBe(48);
    expect(topbarMetrics!.scrollWidth).toBeLessThanOrEqual(
      topbarMetrics!.clientWidth,
    );
    expect(topbarMetrics!.docScrollWidth).toBeLessThanOrEqual(1280);
    expect(topbarMetrics!.clipped).toEqual([]);

    // 2b. Tablette 768×1024 : rail masqué, bouton menu mobile visible, 0 débordement
    await page.setViewportSize({ width: 768, height: 1024 });
    await expect(page.locator("nav.cockpit-rail")).toBeHidden();
    await expect(mobileMenuBtn).toBeVisible();
    const tabletScrollWidth = await page.evaluate(
      () => document.documentElement.scrollWidth,
    );
    expect(tabletScrollWidth).toBeLessThanOrEqual(768);

    // 2c. Mobile 375×812 : tiroir mobile fonctionnel et documentElement.scrollWidth <= 375
    await page.setViewportSize({ width: 375, height: 812 });
    const mobileScrollWidth = await page.evaluate(
      () => document.documentElement.scrollWidth,
    );
    expect(mobileScrollWidth).toBeLessThanOrEqual(375);

    await mobileMenuBtn.click();
    const mobileDrawer = page.locator("dialog#mobile-nav-drawer[open]");
    await expect(mobileDrawer).toBeVisible();
    await mobileDrawer.getByRole("button", { name: "Studio" }).click();
    await expect(mobileDrawer).toHaveCount(0);
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();

    const mobileStudioScrollWidth = await page.evaluate(
      () => document.documentElement.scrollWidth,
    );
    expect(mobileStudioScrollWidth).toBeLessThanOrEqual(375);
  });

  test("3_log_viewer_virtualizes_10000_sse_lines_and_space_scrolls_dashboard", async ({
    page,
  }) => {
    // 3a. Sur Dashboard (sans LogViewer), la touche Space fait défiler sans être interceptée
    await page.setViewportSize({ width: 1280, height: 420 });
    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page
        .getByRole("region", { name: "Matrice des cibles locales" })
        .getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible({
      timeout: 10_000,
    });
    await ensureTheme(page, "dark");

    const canScroll = await page.evaluate(() => {
      const main = document.getElementById("main-content");
      if (!main) return false;
      main.scrollTop = 0;
      return main.scrollHeight > main.clientHeight + 40;
    });
    expect(canScroll).toBe(true);

    await page.evaluate(() => {
      (
        window as unknown as { __spaceDefaultPrevented?: boolean }
      ).__spaceDefaultPrevented = false;
      window.addEventListener(
        "keydown",
        (ev) => {
          if (ev.code === "Space" || ev.key === " ") {
            (
              window as unknown as { __spaceDefaultPrevented?: boolean }
            ).__spaceDefaultPrevented = ev.defaultPrevented;
          }
        },
        { once: true },
      );
      document.getElementById("main-content")?.focus();
    });

    await page.keyboard.press("Space");
    await expect
      .poll(async () => {
        return page.evaluate(() => {
          const main = document.getElementById("main-content");
          return main ? main.scrollTop : 0;
        });
      })
      .toBeGreaterThan(0);

    const spaceIntercepted = await page.evaluate(
      () =>
        (window as unknown as { __spaceDefaultPrevented?: boolean })
          .__spaceDefaultPrevented ?? false,
    );
    expect(spaceIntercepted).toBe(false);

    // 3b. LogViewer avec 10 000 lignes SSE simulées : < 80 nœuds .log-line dans le DOM
    await page.setViewportSize({ width: 1280, height: 800 });

    const jobId = "job_e2e_10k_logs";
    await page.route("**/api/v1/runs", async (route) => {
      if (route.request().method() === "POST") {
        await route.fulfill({
          status: 202,
          contentType: "application/json",
          body: JSON.stringify({
            job_id: jobId,
            stream_url: `/api/v1/jobs/${jobId}/events`,
          }),
        });
        return;
      }
      await route.continue();
    });

    const sseChunks: string[] = [];
    sseChunks.push(
      `id: 0\nevent: job.snapshot\ndata: ${JSON.stringify({
        id: jobId,
        kind: "run",
        state: "running",
        created_at: new Date().toISOString(),
        request: null,
        results: [],
        total_cu_delta: 0,
      })}\n\n`,
    );
    for (let i = 1; i <= 10_000; i += 1) {
      sseChunks.push(
        `id: ${i}\nevent: target.log\ndata: {"target_id":"fibcpu:fast","stream":"stdout","level":"info","line":"SSE_LINE_${i}"}\n\n`,
      );
    }
    sseChunks.push(
      `id: 10001\nevent: job.completed\ndata: ${JSON.stringify({
        job_id: jobId,
        state: "succeeded",
        finished_at: new Date().toISOString(),
        total_cu_delta: 0,
      })}\n\n`,
    );
    const ssePayload = sseChunks.join("");

    await page.route(`**/api/v1/jobs/${jobId}/events`, async (route) => {
      await route.fulfill({
        status: 200,
        headers: {
          "Content-Type": "text/event-stream",
          "Cache-Control": "no-cache",
        },
        body: ssePayload,
      });
    });

    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Studio" })
      .click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();

    await page.locator("#studio-n-input").fill("1000");
    await page.getByRole("button", { name: /Lancer \(/i }).click();

    await expect(page.getByText("10000 / 10000 ligne(s)")).toBeVisible({
      timeout: 15_000,
    });

    const domStats = await page.evaluate(() => {
      const lines = document.querySelectorAll(".log-viewer .log-line").length;
      const spacer = document.querySelector<HTMLElement>(
        '[data-testid="log-viewer-spacer"]',
      );
      const win = document.querySelector<HTMLElement>(
        '[data-testid="log-viewer-window"]',
      );
      return {
        lines,
        totalH: spacer?.style.getPropertyValue("--lv-total-h") ?? "",
        offsetY: win?.style.getPropertyValue("--lv-offset-y") ?? "",
      };
    });

    expect(domStats.lines).toBeGreaterThan(0);
    expect(domStats.lines).toBeLessThan(80);
    expect(domStats.totalH).toBe("220000px");
    expect(domStats.offsetY).toMatch(/^\d+px$/);
  });

  test("4_architecture_embed_theme_sync_drilldown_exports_atlas3d_file_protocol_and_400", async ({
    page,
    context,
  }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: 1440, height: 900 });

    // 4a. Sécurité os.Root : GET /architecture-docs/../presentation.html -> 400
    const rawTraversal = await sendRawHttpGet(
      server.port,
      "/architecture-docs/../presentation.html",
    );
    expect(rawTraversal.statusCode).toBe(400);
    expect(JSON.parse(rawTraversal.body)?.error?.code).toBe("ERR_USAGE");

    const encodedTraversal = await sendRawHttpGet(
      server.port,
      "/architecture-docs/%2e%2e/presentation.html",
    );
    expect(encodedTraversal.statusCode).toBe(400);

    // 4b. Portail complet en ?embed=1 : 0 double chrome + postMessage HC sans reload
    await page.goto(`${server.url}/#architecture/portal`, {
      waitUntil: "domcontentloaded",
    });
    await expect(page.getByTestId("architecture-view")).toBeVisible();
    await ensureTheme(page, "dark");

    const archIframe = page.locator("iframe.arch-iframe");
    await expect(archIframe).toHaveAttribute(
      "src",
      /\/architecture-docs\/index\.html\?embed=1&theme=dark/,
    );

    const portalFrame = page.frameLocator("iframe.arch-iframe");
    await expect(portalFrame.locator("#overview-heading")).toBeVisible({
      timeout: 15_000,
    });

    const embedState = await portalFrame.locator("html").evaluate((htmlEl) => {
      const topbar = document.querySelector("header.topbar");
      const shell = document.getElementById("app-shell");
      const embedToggle = document.getElementById("btn-embed-sidebar-toggle");
      (window as unknown as { __portalSentinel?: string }).__portalSentinel =
        "alive";
      return {
        dataEmbed: htmlEl.getAttribute("data-embed"),
        topbarDisplay: topbar ? window.getComputedStyle(topbar).display : "none",
        sidebarState: shell?.getAttribute("data-sidebar"),
        embedToggleVisible: embedToggle
          ? window.getComputedStyle(embedToggle).display !== "none"
          : false,
      };
    });

    expect(embedState.dataEmbed).toBe("true");
    expect(embedState.topbarDisplay).toBe("none");
    expect(embedState.sidebarState).toBe("collapsed");
    expect(embedState.embedToggleVisible).toBe(true);

    // Non-régression CSS Atlas : 0 débordement horizontal sur les 5 cartes .pillar-card (incl. FibPolyglotte/)
    const pillarOverflows = await portalFrame
      .locator("#pillars-grid")
      .evaluate((gridEl) => {
        const overflows: string[] = [];
        const cards = Array.from(gridEl.querySelectorAll(".pillar-card"));
        for (const card of cards) {
          const cardRect = card.getBoundingClientRect();
          const name =
            card.querySelector(".pillar-name")?.textContent?.trim() ?? "card";
          if (card.scrollWidth > card.clientWidth + 1) {
            overflows.push(
              `${name}: scrollWidth ${card.scrollWidth} > clientWidth ${card.clientWidth}`,
            );
          }
          for (const child of Array.from(
            card.querySelectorAll(".pillar-head, .pillar-head > *, .pillar-link"),
          )) {
            const r = child.getBoundingClientRect();
            if (r.right > cardRect.right + 1 || r.left < cardRect.left - 1) {
              overflows.push(
                `${name} > ${child.textContent?.trim() ?? child.tagName} (${Math.round(r.right)} > ${Math.round(cardRect.right)})`,
              );
            }
          }
        }
        return { count: cards.length, overflows };
      });
    expect(pillarOverflows.count).toBe(6);
    expect(pillarOverflows.overflows).toEqual([]);

    // Non-régression CSS Atlas (#78/#84) : 0 intersection DOMRect entre #btn-embed-sidebar-toggle
    // et tous les .pillar-link, .hero-actions button et .pillar-card en ?embed=1
    const embedToggleCollisions = await portalFrame
      .locator("html")
      .evaluate(() => {
        const toggle = document.getElementById("btn-embed-sidebar-toggle");
        if (!toggle) {
          return { found: false, checked: 0, collisions: ["missing toggle"] };
        }
        const tRect = toggle.getBoundingClientRect();
        const targets = Array.from(
          document.querySelectorAll(
            ".pillar-link, .hero-actions button, .pillar-card",
          ),
        );
        const collisions: string[] = [];
        for (const el of targets) {
          const r = el.getBoundingClientRect();
          const intersects =
            tRect.left < r.right &&
            tRect.right > r.left &&
            tRect.top < r.bottom &&
            tRect.bottom > r.top;
          if (intersects) {
            collisions.push(
              `${el.className} (${el.textContent?.trim().slice(0, 32) ?? ""})`,
            );
          }
        }
        return {
          found: true,
          togglePos: window.getComputedStyle(toggle).position,
          checked: targets.length,
          collisions,
        };
      });
    expect(embedToggleCollisions.found).toBe(true);
    expect(embedToggleCollisions.togglePos).not.toBe("absolute");
    expect(embedToggleCollisions.togglePos).not.toBe("fixed");
    expect(embedToggleCollisions.checked).toBeGreaterThanOrEqual(13);
    expect(embedToggleCollisions.collisions).toEqual([]);

    // Bascule Haut contraste sur le portail : thème synchronisé via postMessage sans rechargement
    await ensureTheme(page, "high-contrast");
    await expect
      .poll(async () =>
        portalFrame.locator("html").evaluate((el) => ({
          theme: el.getAttribute("data-theme"),
          sentinel: (window as unknown as { __portalSentinel?: string })
            .__portalSentinel,
        })),
      )
      .toEqual({ theme: "high-contrast", sentinel: "alive" });

    // Retour thème Black Dark Blueprint
    await ensureTheme(page, "dark");

    // 4c. Diagrammes Archify : SVG (Black Dark Blueprint) -> bascule HC sans reload -> PNG + Share Card + WebM (HC)
    await page.getByRole("tab", { name: /Diagrammes Archify/i }).click();
    await expect(archIframe).toHaveAttribute(
      "src",
      /fibonacci-architecture\.html\?theme=dark&contrast=normal&present=1/,
    );

    const diagramFrame = page.frameLocator("iframe.arch-iframe");
    await expect(diagramFrame.locator("#btn-export")).toBeVisible({
      timeout: 15_000,
    });

    const initialDiagramAttrs = await diagramFrame
      .locator("html")
      .evaluate((el) => {
        (
          window as unknown as { __diagramSentinel?: string }
        ).__diagramSentinel = "alive";
        return {
          preset: el.getAttribute("data-preset"),
          theme: el.getAttribute("data-theme"),
          contrast: el.getAttribute("data-contrast"),
          present: el.getAttribute("data-present"),
        };
      });
    expect(initialDiagramAttrs).toEqual({
      preset: "blueprint",
      theme: "dark",
      contrast: "normal",
      present: "true",
    });

    // Export réel #1 : SVG en Black Dark Blueprint
    await diagramFrame.locator("#btn-export").click();
    const svgDownloadPromise = page.waitForEvent("download");
    await diagramFrame.locator('button[data-format="svg-dark"]').click();
    const svgDownload = await svgDownloadPromise;
    expect(svgDownload.suggestedFilename()).toMatch(/\.svg$/i);
    const svgBuf = await readDownloadBuffer(svgDownload);
    const svgText = svgBuf.toString("utf8");
    expect(svgBuf.length).toBeGreaterThan(2000);
    expect(svgText).toContain("<svg");
    expect(svgText).toMatch(/#05070[bB]|#111622|blueprint/i);

    // Bascule Haut contraste sans rechargement d'iframe (postMessage -> data-contrast="high", data-theme="dark")
    await ensureTheme(page, "high-contrast");
    await expect
      .poll(async () =>
        diagramFrame.locator("html").evaluate((el) => ({
          theme: el.getAttribute("data-theme"),
          contrast: el.getAttribute("data-contrast"),
          present: el.getAttribute("data-present"),
          sentinel: (window as unknown as { __diagramSentinel?: string })
            .__diagramSentinel,
        })),
      )
      .toEqual({
        theme: "dark",
        contrast: "high",
        present: "true",
        sentinel: "alive",
      });

    // Export réel #2 : PNG en High Contrast
    await diagramFrame.locator("#btn-export").click();
    const pngDownloadPromise = page.waitForEvent("download");
    await diagramFrame.locator('button[data-format="png"]').click();
    const pngDownload = await pngDownloadPromise;
    expect(pngDownload.suggestedFilename()).toMatch(/\.png$/i);
    const pngBuf = await readDownloadBuffer(pngDownload);
    expect(pngBuf.length).toBeGreaterThan(2000);
    expect(pngBuf.subarray(0, 4).toString("hex")).toBe("89504e47");

    // Export réel #3 : Share Card (Reach) en High Contrast
    // Sélectionner un nœud sans lien <a> direct (#node-wsl-engines) pour ouvrir le Passeport Sémantique
    await diagramFrame.locator("#node-wsl-engines").click();
    const reachBtn = diagramFrame.locator("#btn-reach-upstream");
    await expect(reachBtn).toBeVisible();
    await reachBtn.click();
    await expect(reachBtn).toHaveAttribute("aria-pressed", "true");

    await diagramFrame.locator("#btn-export").click();
    const shareCardBtn = diagramFrame.locator(
      'button[data-action="reach-share-card"]',
    );
    await expect(shareCardBtn).toBeVisible();
    await expect(shareCardBtn).toBeEnabled();
    const shareCardPromise = page.waitForEvent("download");
    await shareCardBtn.click();
    const shareCardDownload = await shareCardPromise;
    expect(shareCardDownload.suggestedFilename()).toMatch(/\.png$/i);
    const shareCardBuf = await readDownloadBuffer(shareCardDownload);
    expect(shareCardBuf.length).toBeGreaterThan(2000);
    expect(shareCardBuf.subarray(0, 4).toString("hex")).toBe("89504e47");

    // Fermer le passeport sémantique avant l'export WebM
    await diagramFrame.locator("#btn-focus-clear").click();

    // Export réel #4 : WebM en High Contrast
    await diagramFrame.locator("#btn-export").click();
    const webmBtn = diagramFrame.locator('button[data-format="webm"]');
    await expect(webmBtn).toBeVisible();
    await expect(webmBtn).toBeEnabled();
    const webmPromise = page.waitForEvent("download", { timeout: 30_000 });
    await webmBtn.click();
    const webmDownload = await webmPromise;
    expect(webmDownload.suggestedFilename()).toMatch(/\.webm$/i);
    const webmBuf = await readDownloadBuffer(webmDownload);
    expect(webmBuf.length).toBeGreaterThan(1000);
    // Signature EBML WebM : 0x1A 0x45 0xDF 0xA3
    expect(webmBuf.subarray(0, 4).toString("hex")).toBe("1a45dfa3");

    // Retour thème Black Dark Blueprint
    await ensureTheme(page, "dark");

    // 4d. Drilldown interne : resynchronise la pilule active et préserve data-present="true"
    await diagramFrame
      .locator('a.archify-drilldown-link[href*="fibc-parity-dataflow.html"]')
      .click();

    await expect(
      page.getByRole("tab", { name: /Flux de données FIBC v1/i }),
    ).toHaveAttribute("aria-selected", "true", { timeout: 15_000 });
    await expect
      .poll(() => new URL(page.url()).hash)
      .toBe("#architecture/diagrams/dataflow");

    await expect
      .poll(async () =>
        diagramFrame.locator("html").evaluate((el) => ({
          href: window.location.pathname,
          present: el.getAttribute("data-present"),
          preset: el.getAttribute("data-preset"),
        })),
      )
      .toEqual({
        href: "/architecture-docs/artifacts/fibc-parity-dataflow.html",
        present: "true",
        preset: "blueprint",
      });

    // 4e. Ouverture Atlas 3D (.a3d) sur analysis-root-ts.html sous CSP connect-src 'none'
    const rootTsConsoleErrors: string[] = [];
    const rootTsCspViolations: string[] = [];
    let rootTsCspHeader = "";

    page.on("console", (msg) => {
      if (msg.type() === "error") {
        rootTsConsoleErrors.push(msg.text());
      }
    });
    page.on("response", (res) => {
      if (res.url().includes("/architecture-docs/artifacts/analysis-root-ts.html")) {
        rootTsCspHeader = res.headers()["content-security-policy"] ?? "";
      }
    });

    await page
      .getByRole("tab", { name: /Diagnostics Code Analysis/i })
      .click();
    await expect(archIframe).toHaveAttribute(
      "src",
      /analysis-root-ts\.html\?theme=dark&contrast=normal&present=1/,
    );

    const rootTsFrame = page.frameLocator("iframe.arch-iframe");
    await expect(rootTsFrame.locator("#bauify-views")).toBeAttached({
      timeout: 15_000,
    });
    expect(rootTsCspHeader).toContain("connect-src 'none'");

    // Écouter toute violation CSP à l'intérieur de l'iframe
    await rootTsFrame.locator("html").evaluate(() => {
      (window as unknown as { __cspViolations?: string[] }).__cspViolations =
        [];
      document.addEventListener("securitypolicyviolation", (ev) => {
        (
          window as unknown as { __cspViolations?: string[] }
        ).__cspViolations?.push(`${ev.violatedDirective}:${ev.blockedURI}`);
      });
    });

    // S'assurer que le mode analyse bauify est actif pour afficher #bauify-views
    const viewsHidden = await rootTsFrame
      .locator("#bauify-views")
      .evaluate((el) => (el as HTMLElement).hidden);
    if (viewsHidden) {
      await rootTsFrame.locator("#code-analysis-info").click();
    }

    const atlas3dBtn = rootTsFrame.locator(
      '.views-option[data-view="atlas3d"]',
    );
    await expect(atlas3dBtn).toBeVisible({ timeout: 10_000 });
    await atlas3dBtn.click();

    await expect(rootTsFrame.locator("#bauify-atlas3d .a3d")).toBeVisible({
      timeout: 15_000,
    });
    await expect(
      rootTsFrame.locator("#bauify-atlas3d .a3d-main"),
    ).toBeVisible();
    await expect(
      rootTsFrame.locator("#bauify-atlas3d .a3d-side"),
    ).toBeVisible();

    const iframeCspViolations = await rootTsFrame
      .locator("html")
      .evaluate(
        () =>
          (window as unknown as { __cspViolations?: string[] })
            .__cspViolations ?? [],
      );
    rootTsCspViolations.push(...iframeCspViolations);
    expect(rootTsCspViolations).toEqual([]);
    expect(rootTsConsoleErrors).toEqual([]);

    // 4f. Ouverture autonome file:// de architecture/atlas/index.html (0 console.error)
    const filePage = await context.newPage();
    const fileConsoleErrors: string[] = [];
    const filePageErrors: string[] = [];
    filePage.on("console", (msg) => {
      if (msg.type() === "error") {
        fileConsoleErrors.push(msg.text());
      }
    });
    filePage.on("pageerror", (err) => {
      filePageErrors.push(err.message);
    });

    const portalFileUrl = pathToFileURL(
      path.join(REPO_ROOT, "architecture", "atlas", "index.html"),
    ).href;
    await filePage.goto(portalFileUrl, { waitUntil: "domcontentloaded" });
    await expect(filePage.locator("#overview-heading")).toHaveText(
      "Atlas d'architecture — Fibonacci",
    );
    await expect(
      filePage.locator("#diagrams-grid .artifact-card"),
    ).toHaveCount(5);
    await expect(filePage.locator("#diagnostics-tbody tr")).toHaveCount(6);
    await expect(
      filePage.locator("#sad-grid a.sad-item").first(),
    ).toBeVisible();
    expect(fileConsoleErrors).toEqual([]);
    expect(filePageErrors).toEqual([]);
    await filePage.close();
  });

  test("5_visual_captures_blueprint_and_high_contrast_desktop_and_tablet", async ({
    page,
  }) => {
    test.setTimeout(90_000);

    const captureFullWindow = async (filename: string) => {
      await page.evaluate(async () => {
        if (typeof document.getAnimations === "function") {
          await Promise.allSettled(
            document.getAnimations().map((anim) => anim.finished),
          );
        }
        await new Promise((r) =>
          requestAnimationFrame(() => requestAnimationFrame(r)),
        );
      });
      await page.waitForTimeout(250);
      await page.screenshot({
        path: path.join(CAPTURES_DIR, filename),
        fullPage: false,
      });
    };

    // === 1440×900 Black Dark Blueprint ===
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page
        .getByRole("region", { name: "Matrice des cibles locales" })
        .getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible({
      timeout: 10_000,
    });
    await ensureTheme(page, "dark");

    // Dashboard Blueprint
    await captureFullWindow("dashboard-blueprint-1440x900.png");

    // Studio Blueprint
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Studio" })
      .click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await captureFullWindow("studio-blueprint-1440x900.png");

    // FibGPU Colab Blueprint (0 CU par défaut)
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Experts" })
      .click();
    await page.getByRole("tab", { name: /FibGPU Colab/i }).click();
    await expect(
      page.getByText(/Google Colab est désactivé par défaut/i),
    ).toBeVisible();
    await captureFullWindow("colab-blueprint-1440x900.png");

    // FibCPUGPU Experts Blueprint (0 CU · memory_mode)
    await page.getByRole("tab", { name: /FibCPUGPU \(C2-C5/i }).click();
    await expect(page.getByTestId("fibcpugpu-memory-mode")).toBeVisible({
      timeout: 15_000,
    });
    await captureFullWindow("fibcpugpu-blueprint-1440x900.png");

    // Architecture Portail Blueprint
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Architecture" })
      .click();
    const archFrame = page.frameLocator("iframe.arch-iframe");
    await expect(archFrame.locator("#overview-heading")).toBeVisible({
      timeout: 15_000,
    });
    await captureFullWindow("architecture-portal-blueprint-1440x900.png");

    // Architecture Diagramme Blueprint
    await page.getByRole("tab", { name: /Diagrammes Archify/i }).click();
    await expect(archFrame.locator("#btn-export")).toBeVisible({
      timeout: 15_000,
    });
    await captureFullWindow("architecture-diagram-blueprint-1440x900.png");

    // Architecture Diagnostic Blueprint (analysis-cockpit-go.html)
    await page
      .getByRole("tab", { name: /Diagnostics Code Analysis/i })
      .click();
    await page.getByRole("tab", { name: /cockpit\//i }).click();
    await expect(archFrame.locator("body")).toBeVisible({ timeout: 15_000 });
    await page.waitForTimeout(400);
    await captureFullWindow("architecture-diagnostic-blueprint-1440x900.png");

    // === 1440×900 High Contrast AAA ===
    await ensureTheme(page, "high-contrast");
    await page.waitForTimeout(250);
    await captureFullWindow("architecture-diagnostic-hc-1440x900.png");

    // Architecture Diagramme High Contrast
    await page.getByRole("tab", { name: /Diagrammes Archify/i }).click();
    await expect(archFrame.locator("#btn-export")).toBeVisible({
      timeout: 15_000,
    });
    await expect
      .poll(async () =>
        archFrame
          .locator("html")
          .evaluate((el) => el.getAttribute("data-contrast")),
      )
      .toBe("high");
    await captureFullWindow("architecture-diagram-hc-1440x900.png");

    // Architecture Portail High Contrast
    await page.getByRole("tab", { name: "Portail complet" }).click();
    await expect(archFrame.locator("#overview-heading")).toBeVisible({
      timeout: 15_000,
    });
    await captureFullWindow("architecture-portal-hc-1440x900.png");

    // FibGPU Colab High Contrast
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Experts" })
      .click();
    await page.getByRole("tab", { name: /FibGPU Colab/i }).click();
    await expect(
      page.getByText(/Google Colab est désactivé par défaut/i),
    ).toBeVisible();
    await captureFullWindow("colab-hc-1440x900.png");

    // FibCPUGPU High Contrast AAA
    await page.getByRole("tab", { name: /FibCPUGPU \(C2-C5/i }).click();
    await expect(page.getByTestId("fibcpugpu-memory-mode")).toBeVisible({
      timeout: 15_000,
    });
    await captureFullWindow("fibcpugpu-hc-1440x900.png");

    // Studio High Contrast
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Studio" })
      .click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await captureFullWindow("studio-hc-1440x900.png");

    // Dashboard High Contrast
    await page
      .locator("nav.cockpit-rail")
      .getByRole("button", { name: "Tableau de bord" })
      .click();
    const dashboardTargets = page.getByRole("region", {
      name: "Matrice des cibles locales",
    });
    await expect(
      dashboardTargets.getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible();
    await captureFullWindow("dashboard-hc-1440x900.png");

    // === 768×1024 Black Dark Blueprint (Responsive) ===
    await ensureTheme(page, "dark");
    await page.setViewportSize({ width: 768, height: 1024 });
    await expect(
      dashboardTargets.getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible();
    await captureFullWindow("dashboard-blueprint-768x1024.png");

    await page
      .getByRole("button", { name: "Ouvrir le menu de navigation" })
      .click();
    await page
      .locator("dialog#mobile-nav-drawer[open]")
      .getByRole("button", { name: "Studio" })
      .click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await captureFullWindow("studio-blueprint-768x1024.png");

    await page
      .getByRole("button", { name: "Ouvrir le menu de navigation" })
      .click();
    await page
      .locator("dialog#mobile-nav-drawer[open]")
      .getByRole("button", { name: "Experts" })
      .click();
    await page.getByRole("tab", { name: /FibGPU Colab/i }).click();
    await expect(
      page.getByText(/Google Colab est désactivé par défaut/i),
    ).toBeVisible();
    await captureFullWindow("colab-blueprint-768x1024.png");

    await page
      .getByRole("button", { name: "Ouvrir le menu de navigation" })
      .click();
    await page
      .locator("dialog#mobile-nav-drawer[open]")
      .getByRole("button", { name: "Architecture" })
      .click();
    await page.getByRole("tab", { name: /Diagrammes Archify/i }).click();
    await expect(archFrame.locator("#btn-export")).toBeVisible({
      timeout: 15_000,
    });
    await captureFullWindow("architecture-diagram-blueprint-768x1024.png");
  });
});
