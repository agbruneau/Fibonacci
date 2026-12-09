import { expect, test } from "@playwright/test";
import { startCockpitServer, type CockpitInstance } from "./cockpitHarness";

test.describe("Task 32: Suite E2E V2 Colab Opt-in (Simulé, 0 vrai CU)", () => {
  let server: CockpitInstance;

  test.beforeAll(async () => {
    server = await startCockpitServer();
  });

  test.afterAll(async () => {
    if (server) {
      await server.stop();
    }
  });

  test("v2_colab_optin_budget_focus_trap_proxy_timer_and_stop_all", async ({
    page,
  }) => {
    let colabEnabled = false;
    let cumulatedCu = 30.5;
    let stopAllAttempt = 0;
    const colabGetUrlsBeforeOptIn: string[] = [];

    await page.route("**/api/v1/colab/config", async (route) => {
      if (route.request().method() === "PUT") {
        const body = route.request().postDataJSON() as {
          enabled?: boolean;
          reset_cumulated_cu?: boolean;
        };
        if (typeof body.enabled === "boolean") {
          colabEnabled = body.enabled;
        }
        if (body.reset_cumulated_cu) {
          cumulatedCu = 0;
        }
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          enabled: colabEnabled,
          warn_cu: 25,
          soft_block_cu: 30,
          cumulated_cu: cumulatedCu,
        }),
      });
    });

    await page.route("**/api/v1/colab/status", async (route) => {
      if (!colabEnabled) {
        colabGetUrlsBeforeOptIn.push(route.request().url());
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          sessions: [
            {
              name: "demo-a100",
              accelerator: "A100",
              orphan: true,
              age_sec: 3060, // 51 min -> alerte proxy < 60 min + badge [?]
            },
          ],
        }),
      });
    });

    await page.route("**/api/v1/colab/usage", async (route) => {
      if (!colabEnabled) {
        colabGetUrlsBeforeOptIn.push(route.request().url());
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ cu_balance: 3.8, cu_rate_per_hour: 7.52 }),
      });
    });

    await page.route("**/api/v1/colab/doctor*", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          ok: true,
          checks: [
            { name: "adc", ok: true, detail: "OK" },
            { name: "ssh_key", ok: true, detail: "OK" },
          ],
        }),
      });
    });

    await page.route("**/api/v1/colab/stop-all", async (route) => {
      stopAllAttempt += 1;
      if (stopAllAttempt === 1) {
        await route.fulfill({
          status: 409,
          contentType: "application/json",
          body: JSON.stringify({ stopped: ["s1"], remaining: ["s2"] }),
        });
      } else {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ stopped: ["s2"], remaining: [] }),
        });
      }
    });

    await page.route("**/api/v1/runs", async (route) => {
      const payload = route.request().postDataJSON() as {
        fibgpu?: {
          colab?: {
            confirmed_cu_optin?: boolean;
            budget_override_confirmed?: boolean;
          };
        };
      };
      if (payload?.fibgpu?.colab) {
        if (!payload.fibgpu.colab.budget_override_confirmed) {
          await route.fulfill({
            status: 422,
            contentType: "application/json",
            body: JSON.stringify({
              error: {
                code: "ERR_COLAB_BUDGET",
                message: "Seuil 30 CU dépassé",
              },
            }),
          });
          return;
        }
        await route.fulfill({
          status: 202,
          contentType: "application/json",
          body: JSON.stringify({
            job_id: "colab_mock_job_1",
            stream_url: "/api/v1/jobs/colab_mock_job_1/events",
          }),
        });
        return;
      }
      await route.continue();
    });

    await page.goto(server.url, { waitUntil: "domcontentloaded" });

    // Naviguer vers Experts -> FibGPU Colab (Opt-in)
    await page.getByRole("button", { name: /Experts/i }).click();
    await page.getByRole("tab", { name: /FibGPU Colab/i }).click();

    // Opt-in OFF par défaut -> 0 appel GET Colab
    await expect(
      page.getByText(/Google Colab est désactivé par défaut/i),
    ).toBeVisible();
    expect(colabGetUrlsBeforeOptIn).toEqual([]);

    // Activer l'opt-in Colab
    await page
      .getByRole("checkbox", {
        name: /Activer Google Colab \(consomme des CU\)/i,
      })
      .check();

    // Alerte proxy 50 min + orphelin [?] + solde bas + blocage 30 CU
    await expect(page.getByText(/Alerte proxy SSH < 60 min/i)).toBeVisible();
    await expect(page.getByText(/Orphelin \[\?\]/i)).toBeVisible();
    await expect(page.getByText(/Blocage souple budgétaire/i)).toBeVisible();

    // colab doctor
    await page.getByRole("button", { name: "Exécuter colab doctor" }).click();
    await expect(page.getByText("ssh_key")).toBeVisible();

    // Modale focus-trapped tarifaire + budget_override_confirmed
    await page.getByRole("button", { name: "Lancer sur Colab" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    await expect(dialog).toHaveAttribute("aria-modal", "true");

    // Focus trap : Tab reste à l'intérieur de la modale
    await page.keyboard.press("Tab");
    const insideModal = await page.evaluate(() => {
      const dlg = document.querySelector('[role="dialog"]');
      return Boolean(dlg && dlg.contains(document.activeElement));
    });
    expect(insideModal).toBe(true);

    // Confirmer override budget -> lancement autorisé
    const confirmBtn = dialog.getByRole("button", {
      name: /Confirmer et lancer/i,
    });
    await expect(confirmBtn).toBeDisabled();
    await dialog
      .getByRole("checkbox", { name: /budget_override_confirmed/i })
      .check();
    await expect(confirmBtn).toBeEnabled();
    await confirmBtn.click();
    await expect(dialog).toBeHidden();

    // stop-all : 1er appel 409 remaining ["s2"], 2e appel 200 "0 session restante"
    const stopAllBtn = page.getByRole("button", {
      name: /Arrêter toutes les sessions Colab \(stop-all\)/i,
    });
    await stopAllBtn.click();
    await expect(
      page.getByText(/Arrêt partiel \(409\).*restantes :\s*s2/i),
    ).toBeVisible();

    await stopAllBtn.click();
    await expect(page.getByText("0 session restante")).toBeVisible();
  });
});
