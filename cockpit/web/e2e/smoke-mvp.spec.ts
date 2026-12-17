import { expect, test } from "@playwright/test";
import { startCockpitServer, type CockpitInstance } from "./cockpitHarness";

test.describe("Task 17: Suite E2E Smoke Playwright MVP (0 CU)", () => {
  let server: CockpitInstance;

  test.beforeAll(async () => {
    server = await startCockpitServer();
  });

  test.afterAll(async () => {
    if (server) {
      await server.stop();
    }
  });

  test("zero_external_network_and_no_token_in_url", async ({ page }) => {
    const externalRequests: string[] = [];
    const colabRequests: string[] = [];
    const tokenInUrlRequests: string[] = [];
    const consoleErrors: string[] = [];

    page.on("request", (req) => {
      const u = new URL(req.url());
      if (u.hostname !== "127.0.0.1" && u.hostname !== "localhost") {
        externalRequests.push(req.url());
      }
      if (u.pathname.startsWith("/api/v1/colab")) {
        colabRequests.push(req.url());
      }
      if (u.searchParams.has("token")) {
        tokenInUrlRequests.push(req.url());
      }
    });

    page.on("console", (msg) => {
      if (msg.type() === "error") {
        consoleErrors.push(msg.text());
      }
    });

    const t0 = Date.now();
    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page.getByText("0 CU — Mode local strict").first(),
    ).toBeVisible();
    const renderMs = Date.now() - t0;

    expect(renderMs).toBeLessThan(1500);
    expect(externalRequests).toEqual([]);
    expect(colabRequests).toEqual([]);
    expect(tokenInUrlRequests).toEqual([]);
    expect(consoleErrors).toEqual([]);

    // Vérifie rejet 403 ERR_COLAB_DISABLED sur appel direct hors opt-in
    const colabStatus = await page.evaluate(async () => {
      const token =
        document
          .querySelector('meta[name="cockpit-token"]')
          ?.getAttribute("content") ?? "";
      const res = await fetch("/api/v1/colab/status", {
        headers: { "X-Cockpit-Token": token },
      });
      const body = await res.json();
      return { status: res.status, code: body?.error?.code };
    });

    expect(colabStatus.status).toBe(403);
    expect(colabStatus.code).toBe("ERR_COLAB_DISABLED");
  });

  test("dashboard_loads_local_targets_0cu", async ({ page }) => {
    await page.goto(server.url, { waitUntil: "domcontentloaded" });

    await expect(
      page.getByText("0 CU — Mode local strict").first(),
    ).toBeVisible();

    // Attendre la fin de la sonde locale 0 CU (jusqu'à 10 s) dans la matrice des cibles locales
    const targetsMatrix = page.getByRole("region", {
      name: "Matrice des cibles locales",
    });
    await expect(
      targetsMatrix.getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible({ timeout: 10_000 });
    await expect(
      targetsMatrix.getByText("poly:go", { exact: true }),
    ).toBeVisible();
    await expect(
      targetsMatrix.getByText("poly:rust", { exact: true }),
    ).toBeVisible();
    await expect(
      targetsMatrix.getByText("fibgpu:cpu-flint", { exact: true }),
    ).toBeVisible();
    await expect(
      targetsMatrix.getByText("fibgpu:cuda-ntt", { exact: true }),
    ).toBeVisible();
    await expect(
      targetsMatrix.getByText("fibcpugpu:cpu", { exact: true }),
    ).toBeVisible();

    // Bascule thème high-contrast (libellé fixe "Haut contraste" + aria-pressed)
    const themeBtn = page.getByRole("button", { name: "Haut contraste" });
    await expect(themeBtn).toHaveAttribute("aria-pressed", "false");
    await themeBtn.click();
    await expect(themeBtn).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator("html")).toHaveAttribute(
      "data-theme",
      "high-contrast",
    );

    // Retour thème sombre (Black Dark Blueprint)
    await themeBtn.click();
    await expect(themeBtn).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator("html")).not.toHaveAttribute(
      "data-theme",
      "high-contrast",
    );
  });

  test("studio_runs_local_1000_duel_with_sse_and_parity", async ({ page }) => {
    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page
        .getByRole("region", { name: "Matrice des cibles locales" })
        .getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible({ timeout: 10_000 });

    // Naviguer vers Vue 2 Studio
    await page.getByRole("button", { name: /Studio/i }).click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();

    const nInput = page.locator("#studio-n-input");
    await nInput.fill("1000");

    // Sélectionner >= 2 cibles locales disponibles (fibcpu:fast + poly:go ou poly:rust)
    const desired = ["fibcpu:fast", "poly:go", "poly:rust"];
    let checkedCount = 0;
    for (const id of desired) {
      const box = page.getByRole("checkbox", { name: id, exact: true });
      if (await box.isEnabled()) {
        if (!(await box.isChecked())) {
          await box.check();
        }
        checkedCount += 1;
      }
    }
    expect(checkedCount).toBeGreaterThanOrEqual(2);

    await page.getByRole("button", { name: /Lancer \(/i }).click();

    // Attendre la bannière PARITÉ UNANIME via SSE
    await expect(page.getByText("PARITÉ UNANIME")).toBeVisible({
      timeout: 20_000,
    });

    // RF-FE-02 : Space dans le champ N ne met PAS les logs en pause
    const pauseBtn = page.getByRole("button", { name: "Pause logs" });
    await expect(pauseBtn).toHaveAttribute("aria-pressed", "false");
    await nInput.focus();
    await page.keyboard.press("Space");
    await expect(pauseBtn).toHaveAttribute("aria-pressed", "false");
  });

  test("fibc_inspector_reads_fib_94_and_oracle_multiframe", async ({ page }) => {
    await page.goto(server.url, { waitUntil: "domcontentloaded" });

    // Aller dans Vue 5 Conformité -> onglet Inspecteur .fibc/.fibc.zst
    await page.getByRole("button", { name: /Conformité & \.fibc/i }).click();
    await page
      .getByRole("tab", { name: /Inspecteur \.fibc\/\.fibc\.zst/i })
      .click();

    const select = page.locator("#fibc-file-select");
    await expect(select).toBeVisible();

    // Attendre que la liste des fichiers soit chargée
    await expect(select.locator("option")).not.toHaveCount(1);

    // 1. Inspecter fib_94.fibc (n=94, bitlen=65, 8/8 résidus OK, slider sci 7->15)
    await select.selectOption("fibgpu_contracts:fib_94.fibc");
    await expect(page.getByText("65 bits / 2 limbs")).toBeVisible();
    await expect(page.getByText("FIBC v1 valide")).toBeVisible();
    await expect(page.locator("tbody tr")).toHaveCount(8);

    const sciSlider = page.getByLabel("Précision scientifique inspecteur");
    await sciSlider.fill("15");
    await sciSlider.dispatchEvent("change");
    await expect(page.getByText("P = 15")).toBeVisible();

    // 2. Inspecter oracle.fibc (2 001 trames, Page 1/11)
    await select.selectOption("fibpoly_contracts:oracle.fibc");
    await expect(page.getByText(/Page 1\/11/i)).toBeVisible();
    await expect(page.getByText(/2 001 trames/i)).toBeVisible();

    // 3. Inspecter fib_94.fibc depuis FibCPUGPU/contracts (n=94, bitlen=65, 8/8 résidus OK)
    await select.selectOption("fibcpugpu_contracts:fib_94.fibc");
    await expect(page.getByText("65 bits / 2 limbs")).toBeVisible();
    await expect(page.getByText("FIBC v1 valide")).toBeVisible();
    await expect(page.locator("tbody tr")).toHaveCount(8);
  });
});
