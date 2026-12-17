import { expect, test } from "@playwright/test";
import { startCockpitServer, type CockpitInstance } from "./cockpitHarness";

test.describe("Task 27: Suite E2E V1 Workflows (0 CU)", () => {
  let server: CockpitInstance;

  test.beforeAll(async () => {
    server = await startCockpitServer();
  });

  test.afterAll(async () => {
    if (server) {
      await server.stop();
    }
  });

  test("v1_experts_conformance_benchmarks_and_history_zero_cu", async ({
    page,
  }) => {
    const colabRequests: string[] = [];
    page.on("request", (req) => {
      const u = new URL(req.url());
      if (u.pathname.startsWith("/api/v1/colab")) {
        colabRequests.push(req.url());
      }
    });

    await page.goto(server.url, { waitUntil: "domcontentloaded" });
    await expect(
      page
        .getByRole("region", { name: "Matrice des cibles locales" })
        .getByText("fibcpu:fast", { exact: true }),
    ).toBeVisible({ timeout: 10_000 });

    // 1. Vue 3 Experts : FibCPU (StrassenThreshold sans -1)
    await page.getByRole("button", { name: /Experts/i }).click();
    await expect(
      page.getByRole("heading", { name: /Panneaux Experts par module/i }),
    ).toBeVisible();

    await page
      .getByLabel("Mode StrassenThreshold")
      .selectOption("custom");
    await page.getByLabel("Valeur StrassenThreshold").fill("-1");
    await expect(
      page.getByText(/StrassenThreshold rejette les valeurs négatives/i),
    ).toBeVisible();

    // Onglet FibGPU Local (0 CU, cuda-cufft bloqué en mode list)
    await page.getByRole("tab", { name: /FibGPU Local/i }).click();
    await page.getByLabel("Sous-commande FibGPU").selectOption("list");
    await expect(
      page.locator('select[aria-label="Moteur FibGPU"] option[value="cuda-cufft"]'),
    ).toBeDisabled();

    // Onglet FibCPUGPU (C2-C5 · 0 CU : panneau local rendu sans requête Colab)
    await page.getByRole("tab", { name: /FibCPUGPU/i }).click();
    await expect(
      page.getByRole("heading", { name: /Range & Stride \(L1-Tiled C2\/C3\)/i }),
    ).toBeVisible();
    await expect(
      page.getByRole("heading", { name: /Stream 0\.\.100B/i }),
    ).toBeVisible();
    await expect(
      page.getByText(/SEC-CU-01 : Opt-in Colab verrouillé par défaut/i),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: /Lancer FibCPUGPU sur Colab/i }),
    ).toBeDisabled();

    // Onglet FibPolyglotte (descripteurs désactivé sous Windows K09)
    await page.getByRole("tab", { name: "FibPolyglotte" }).click();
    if (process.platform === "win32") {
      await expect(
        page.getByRole("checkbox", { name: "descripteurs" }),
      ).toBeDisabled();
    }

    // 2. Vue 4 Benchmarks
    await page.getByRole("button", { name: /Benchmarks/i }).click();
    await expect(
      page.getByRole("heading", { name: /Laboratoire Benchmarks/i }),
    ).toBeVisible();

    // 3. Vue 5 Conformité — lancer Smoke rapide (standard + short)
    await page.getByRole("button", { name: /Conformité & \.fibc/i }).click();
    await page.getByRole("button", { name: "Smoke rapide" }).click();
    await expect(
      page.getByRole("button", { name: /Télécharger rapport \(\.json\)/i }),
    ).toBeVisible({ timeout: 15_000 });

    // 4. Lancer aussi un petit run Studio N=93 pour vérifier Rejouer dans Historique
    await page.getByRole("button", { name: /Studio/i }).click();
    await page.locator("#studio-n-input").fill("93");
    await page.getByRole("button", { name: /Lancer \(/i }).click();
    await expect(page.getByText("PARITÉ UNANIME")).toBeVisible({
      timeout: 20_000,
    });

    // 5. Vue 6 Historique : retrouve le run, vérifie stockage & re-run vers Studio
    await page.getByRole("button", { name: /Historique/i }).click();
    await expect(
      page.getByRole("heading", { name: /Historique, Journalisation/i }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Rejouer dans le Studio" }).first(),
    ).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText(/Stockage \.cockpit-data\//i)).toBeVisible();

    await page
      .getByRole("button", { name: "Rejouer dans le Studio" })
      .first()
      .click();
    await expect(
      page.getByRole("heading", { name: /Studio d'exécution/i }),
    ).toBeVisible();
    await expect(page.locator("#studio-n-input")).toHaveValue("93");

    // 0 requête Colab durant tout le parcours V1
    expect(colabRequests).toEqual([]);
  });
});
