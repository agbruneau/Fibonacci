import { StrictMode } from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { App } from "../App";
import { ColabTopbarBanner } from "../components/ColabTopbarBanner";
import { CockpitProvider, useCockpitState } from "../hooks/useCockpitState";
import { COLAB_ACCELERATORS, FibGpuColabView } from "../views/FibGpuColabView";

describe("Task 31: ColabTopbarBanner & FibGpuColabView (opt-in 0 CU, D2, budget 25/30, proxy 50m, stop-all 200/409)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("colab_optin_off_makes_zero_colab_get_calls_but_keeps_emergency_stop_all_accessible", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ stopped: [], remaining: [] }), {
        status: 200,
      }),
    );

    render(
      <CockpitProvider>
        <FibGpuColabView
          initialConfig={{
            enabled: false,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 0,
          }}
        />
      </CockpitProvider>,
    );

    // 0 GET calls to /api/v1/colab/* on mount
    expect(fetchMock).toHaveBeenCalledTimes(0);

    // Emergency stop-all still works when opt-in is OFF
    fireEvent.click(
      screen.getByRole("button", {
        name: /Arrêter toutes les sessions Colab \(stop-all\)/i,
      }),
    );
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/colab/stop-all",
        expect.objectContaining({ method: "POST" }),
      );
      expect(screen.getByText("0 session restante")).toBeInTheDocument();
    });
  });

  it("colab_d2_case_sensitive_accelerators_l4_warning_and_no_colab_config_input", () => {
    render(
      <CockpitProvider>
        <FibGpuColabView
          initialConfig={{
            enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 0,
          }}
          initialUsage={{ cu_balance: 50 }}
          initialStatus={{ sessions: [] }}
        />
      </CockpitProvider>,
    );

    const accelSelect = screen.getByLabelText("Accélérateur Colab");
    const optionValues = Array.from(
      accelSelect.querySelectorAll("option"),
    ).map((o) => o.value);
    expect(optionValues).toEqual(["cpu", "T4", "L4", "A100", "G4", "H100"]);

    // Zero --colab-config input (SEC-FS-01)
    expect(screen.queryByLabelText(/colab-config/i)).toBeNull();

    // Contextual disabling: default A100 + cuda-ntt -> --allow-slow-fp64 disabled, --remote-build & --high-mem enabled
    const engineSelect = screen.getByLabelText("Moteur Colab");
    const allowSlowBox = screen.getByRole("checkbox", { name: "--allow-slow-fp64" });
    const highMemBox = screen.getByRole("checkbox", { name: "--high-mem" });
    const remoteBuildBox = screen.getByRole("checkbox", { name: "--remote-build" });
    expect(allowSlowBox).toBeDisabled();
    expect(highMemBox).not.toBeDisabled();
    expect(remoteBuildBox).not.toBeDisabled();

    // L4 / G4 / H100 -> --high-mem désactivé
    fireEvent.change(accelSelect, { target: { value: "G4" } });
    expect(highMemBox).toBeDisabled();
    fireEvent.change(accelSelect, { target: { value: "H100" } });
    expect(highMemBox).toBeDisabled();
    fireEvent.change(accelSelect, { target: { value: "L4" } });
    expect(highMemBox).toBeDisabled();
    fireEvent.change(engineSelect, { target: { value: "cuda-cufft" } });
    expect(allowSlowBox).not.toBeDisabled();
    expect(screen.getByText(/exige --allow-slow-fp64/i)).toBeInTheDocument();
    fireEvent.click(allowSlowBox);

    // cpu-flint -> --remote-build and --allow-slow-fp64 disabled contextually
    fireEvent.change(engineSelect, { target: { value: "cpu-flint" } });
    expect(remoteBuildBox).toBeDisabled();
    expect(allowSlowBox).toBeDisabled();
  });

  it("colab_run_requires_focus_trapped_tariff_modal_setting_confirmed_cu_optin", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          job_id: "colab_job_1",
          stream_url: "/api/v1/jobs/colab_job_1/events",
        }),
        { status: 202 },
      ),
    );

    render(
      <CockpitProvider>
        <FibGpuColabView
          initialConfig={{
            enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 2,
          }}
          initialUsage={{ cu_balance: 50 }}
          initialStatus={{ sessions: [] }}
        />
      </CockpitProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));

    // No POST /api/v1/runs before modal confirmation
    expect(fetchMock).toHaveBeenCalledTimes(0);

    const dialog = screen.getByRole("dialog");
    expect(dialog.tagName).toBe("DIALOG");
    expect(dialog).toHaveAttribute("open");
    expect(within(dialog).getByText(/~13\.10 CU\/h/)).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", {
        name: /Confirmer et lancer \(confirmed_cu_optin\)/i,
      }),
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/runs",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"confirmed_cu_optin":true'),
        }),
      );
    });
  });

  it("budget_thresholds_25_warn_30_soft_block_and_low_balance_alert", () => {
    const { rerender } = render(
      <CockpitProvider>
        <FibGpuColabView
          initialConfig={{
            enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 26,
          }}
          initialUsage={{ cu_balance: 3.5 }}
          initialStatus={{ sessions: [] }}
        />
      </CockpitProvider>,
    );

    expect(screen.getByText(/Alerte budgétaire/i)).toBeInTheDocument();
    expect(screen.getAllByText(/Solde CU bas/i).length).toBeGreaterThan(0);

    // 30.5 CU -> soft block requires budget_override_confirmed inside modal
    rerender(
      <CockpitProvider key="soft-block">
        <FibGpuColabView
          initialConfig={{
            enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 30.5,
          }}
          initialUsage={{ cu_balance: 3.5 }}
          initialStatus={{ sessions: [] }}
        />
      </CockpitProvider>,
    );

    expect(screen.getByText(/Blocage souple budgétaire/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));

    const confirmBtn = screen.getByRole("button", {
      name: /Confirmer et lancer/i,
    });
    expect(confirmBtn).toBeDisabled();

    fireEvent.click(
      screen.getByRole("checkbox", { name: /budget_override_confirmed/i }),
    );
    expect(confirmBtn).not.toBeDisabled();
  });

  it("keep_session_proxy_timer_raises_warning_at_50_minutes", () => {
    render(
      <ColabTopbarBanner
        colabEnabled={true}
        sessionData={{
          cu_balance: 12.5,
          sessions: [
            {
              name: "demo-a100",
              accelerator: "A100",
              orphan: true,
              age_sec: 3000,
            },
          ],
        }}
      />,
    );

    const alert = screen.getByRole("alert");
    expect(alert).toHaveAttribute("aria-live", "assertive");
    expect(alert.textContent).toContain("Alerte proxy SSH < 60 min");
    expect(screen.getByText(/Orphelin \[\?\]/i)).toBeInTheDocument();
  });

  it("stop_all_handles_200_and_409_remaining_sessions", async () => {
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ stopped: ["s1"], remaining: [] }), {
          status: 200,
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: {
              code: "ERR_LOCK_BUSY",
              message: "Arrêt Colab partiel : 1 session restante non arrêtée.",
              details: { stopped: ["s1"], remaining: ["s2"] },
              suggested_actions: ["colab_stop_all", "open_colab_doctor"],
            },
          }),
          {
            status: 409,
          },
        ),
      );

    render(
      <ColabTopbarBanner
        colabEnabled={true}
        sessionData={{ cu_balance: 20, sessions: [] }}
      />,
    );

    const stopBtn = screen.getByRole("button", {
      name: "Arrêter toutes les sessions Colab",
    });

    fireEvent.click(stopBtn);
    await waitFor(() => {
      expect(screen.getByText("0 session restante")).toBeInTheDocument();
    });

    fireEvent.click(stopBtn);
    await waitFor(() => {
      expect(screen.getByText(/Sessions restantes : s2/i)).toBeInTheDocument();
    });
  });

  it("fail3_loads_colab_config_on_mount_under_strict_mode_and_enforces_soft_block_override", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input, init) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        if (url === "/api/v1/colab/config" && method === "GET") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                enabled: true,
                colab_enabled: true,
                warn_cu: 22,
                soft_block_cu: 28,
                cumulated_cu: 29.4,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/colab/status") {
          return Promise.resolve(
            new Response(JSON.stringify({ sessions: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/colab/usage") {
          return Promise.resolve(
            new Response(JSON.stringify({ cu_balance: 120.5 }), {
              status: 200,
            }),
          );
        }
        if (url === "/api/v1/runs" && method === "POST") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "colab_override_job",
                stream_url: "/api/v1/jobs/colab_override_job/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <StrictMode>
        <CockpitProvider>
          <FibGpuColabView />
        </CockpitProvider>
      </StrictMode>,
    );

    await waitFor(() => {
      expect(screen.getByText("29.40 CU")).toBeInTheDocument();
      expect(screen.getByText(/Alerte budgétaire/i)).toBeInTheDocument();
      expect(screen.getByText(/Blocage souple budgétaire/i)).toBeInTheDocument();
    });

    expect(
      fetchMock.mock.calls.some((c) => String(c[0]) === "/api/v1/colab/config"),
    ).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));
    const dialog = screen.getByRole("dialog");
    const confirmBtn = within(dialog).getByRole("button", {
      name: /Confirmer et lancer/i,
    });
    expect(confirmBtn).toBeDisabled();

    fireEvent.click(
      within(dialog).getByRole("checkbox", {
        name: /budget_override_confirmed/i,
      }),
    );
    expect(confirmBtn).not.toBeDisabled();
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      const runCall = fetchMock.mock.calls.find(
        (c) => String(c[0]) === "/api/v1/runs",
      );
      expect(runCall).toBeDefined();
      const body = JSON.parse(String(runCall?.[1]?.body)) as {
        fibgpu?: {
          colab?: {
            confirmed_cu_optin?: boolean;
            budget_override_confirmed?: boolean;
          };
        };
      };
      expect(body.fibgpu?.colab?.confirmed_cu_optin).toBe(true);
      expect(body.fibgpu?.colab?.budget_override_confirmed).toBe(true);
    });
  });

  it("fail3_optin_off_calls_only_colab_config_zero_telemetry_and_resyncs_when_context_changes", async () => {
    let serverEnabled = false;
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/colab/config") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                enabled: serverEnabled,
                colab_enabled: serverEnabled,
                warn_cu: 25,
                soft_block_cu: 30,
                cumulated_cu: 12.5,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/colab/status") {
          return Promise.resolve(
            new Response(JSON.stringify({ sessions: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/colab/usage") {
          return Promise.resolve(
            new Response(JSON.stringify({ cu_balance: 50 }), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    function ExternalContextTrigger() {
      const { setColabEnabled } = useCockpitState();
      return (
        <button
          type="button"
          onClick={() => {
            serverEnabled = true;
            setColabEnabled(true);
          }}
        >
          Enable From Context
        </button>
      );
    }

    render(
      <CockpitProvider>
        <ExternalContextTrigger />
        <FibGpuColabView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/colab/config",
        expect.anything(),
      );
    });

    const urlsWhileOff = fetchMock.mock.calls.map((c) => String(c[0]));
    expect(urlsWhileOff.some((u) => u.includes("/api/v1/colab/status"))).toBe(
      false,
    );
    expect(urlsWhileOff.some((u) => u.includes("/api/v1/colab/usage"))).toBe(
      false,
    );
    expect(urlsWhileOff.some((u) => u.includes("/api/v1/colab/doctor"))).toBe(
      false,
    );

    // Changement externe de colabEnabled -> recharge /api/v1/colab/config et affiche le cumul 12.50 CU
    fireEvent.click(screen.getByRole("button", { name: "Enable From Context" }));

    await waitFor(() => {
      expect(screen.getByText("12.50 CU")).toBeInTheDocument();
      expect(screen.getByText("50.00 CU")).toBeInTheDocument();
    });
  });

  it("fail4_app_feeds_sse_colab_sessions_to_topbar_and_colab_view_across_navigation", async () => {
    const encoder = new TextEncoder();
    let emitSse!: (chunk: string) => void;
    const sseStream = new ReadableStream<Uint8Array>({
      start(controller) {
        emitSse = (chunk: string) => controller.enqueue(encoder.encode(chunk));
      },
    });

    const sseFetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(sseStream, {
        status: 200,
        headers: { "Content-Type": "text/event-stream" },
      }),
    );

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/colab/config") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              enabled: true,
              colab_enabled: true,
              warn_cu: 25,
              soft_block_cu: 30,
              cumulated_cu: 4.5,
            }),
            { status: 200 },
          ),
        );
      }
      if (url === "/api/v1/colab/status") {
        return Promise.resolve(
          new Response(JSON.stringify({ sessions: [] }), { status: 200 }),
        );
      }
      if (url === "/api/v1/colab/usage") {
        return Promise.resolve(
          new Response(JSON.stringify({ cu_balance: 40 }), { status: 200 }),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    render(
      <App
        enableTelemetry={true}
        telemetrySseOptions={{ fetchImpl: sseFetchMock }}
        initialView="experts"
        initialExpertTab="fibgpu-colab"
        initialEnv={{
          probing: false,
          host_os: "windows",
          host_arch: "amd64",
          wsl_ready: true,
          wsl_mem_avail_bytes: "1073741824",
          gpu: null,
          toolchains: [],
          targets: [],
          oracle_fibc_ok: true,
          zstd_available: true,
          fibcpu_gmp_available: false,
          colab_enabled: true,
        }}
      />,
    );

    await waitFor(() => {
      expect(sseFetchMock).toHaveBeenCalledWith(
        "/api/v1/telemetry/stream",
        expect.anything(),
      );
    });

    act(() => {
      emitSse(
        'id: 1\nevent: colab.sessions\ndata: {"cu_balance":3.75,"cu_rate_per_hour":7.52,"sessions":[{"name":"demo-a100","accelerator":"A100","orphan":true,"age_sec":3120,"proxy_warning":true}]}\n\n',
      );
    });

    const topbarBanner = screen.getByTestId("colab-topbar-banner");
    await waitFor(() => {
      expect(
        within(topbarBanner).getByText("Colab Opt-in · 3.75 CU"),
      ).toBeInTheDocument();
      expect(
        within(topbarBanner).getByText("Orphelin [?] (1)"),
      ).toBeInTheDocument();
      expect(
        within(topbarBanner).getByText(/Alerte proxy SSH < 60 min \(52 min\)/i),
      ).toBeInTheDocument();
      expect(screen.getByText("3.75 CU")).toBeInTheDocument();
      expect(screen.getByText("demo-a100")).toBeInTheDocument();
    });

    // Naviguer hors de l'onglet Colab (vers Studio) : la topbar conserve les données SSE live
    fireEvent.click(screen.getByRole("button", { name: /Studio/i }));
    expect(
      within(topbarBanner).getByText("Colab Opt-in · 3.75 CU"),
    ).toBeInTheDocument();
    expect(
      within(topbarBanner).getByText("Orphelin [?] (1)"),
    ).toBeInTheDocument();
  });

  it("fail4_refreshes_colab_status_every_60s_when_enabled_and_never_when_disabled", async () => {
    vi.useFakeTimers();
    try {
      let enabled = false;
      let statusCalls = 0;
      let usageCalls = 0;

      vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/colab/config") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                enabled,
                colab_enabled: enabled,
                warn_cu: 25,
                soft_block_cu: 30,
                cumulated_cu: 0,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/colab/status") {
          statusCalls += 1;
          return Promise.resolve(
            new Response(JSON.stringify({ sessions: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/colab/usage") {
          usageCalls += 1;
          return Promise.resolve(
            new Response(JSON.stringify({ cu_balance: 50 }), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

      const { unmount } = render(
        <CockpitProvider>
          <FibGpuColabView />
        </CockpitProvider>,
      );

      await act(async () => {
        await vi.advanceTimersByTimeAsync(180_000);
      });
      expect(statusCalls).toBe(0);
      expect(usageCalls).toBe(0);
      unmount();

      enabled = true;
      render(
        <CockpitProvider>
          <FibGpuColabView />
        </CockpitProvider>,
      );

      await act(async () => {
        await vi.advanceTimersByTimeAsync(100);
      });
      expect(statusCalls).toBe(1);
      expect(usageCalls).toBe(1);

      await act(async () => {
        await vi.advanceTimersByTimeAsync(60_000);
      });
      expect(statusCalls).toBe(2);
      expect(usageCalls).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("fail5_error_action_banner_triggers_doctor_and_stop_all_and_surfaces_network_errors", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input, init) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        if (url === "/api/v1/colab/config" && method === "GET") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                enabled: true,
                warn_cu: 25,
                soft_block_cu: 30,
                cumulated_cu: 0,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/colab/status") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                error: {
                  code: "ERR_COLAB_AUTH",
                  message: "Identifiants ADC expirés",
                },
              }),
              { status: 401 },
            ),
          );
        }
        if (url === "/api/v1/colab/usage") {
          return Promise.resolve(
            new Response(JSON.stringify({ cu_balance: 100 }), { status: 200 }),
          );
        }
        if (url.startsWith("/api/v1/colab/doctor")) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                ok: false,
                checks: [
                  { name: "wsl", ok: true, detail: "Ubuntu 24.04.5 LTS" },
                  {
                    name: "adc_scopes",
                    ok: false,
                    detail: "missing valid ADC credentials",
                  },
                ],
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/runs" && method === "POST") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                error: {
                  code: "ERR_COLAB_RATE_LIMIT",
                  message: "Limite de sessions GPU atteinte (HTTP 429)",
                },
              }),
              { status: 429 },
            ),
          );
        }
        if (url === "/api/v1/colab/stop-all" && method === "POST") {
          return Promise.resolve(
            new Response(
              JSON.stringify({ stopped: ["stale-vm"], remaining: [] }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider>
        <FibGpuColabView />
      </CockpitProvider>,
    );

    // 1. ERR_COLAB_AUTH -> clic sur "Lancer colab doctor" déclenche GET /api/v1/colab/doctor et affiche chk.detail (OK & Échec)
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Lancer colab doctor" }),
      ).toBeInTheDocument();
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer colab doctor" }),
    );
    await waitFor(() => {
      expect(screen.getByText("Ubuntu 24.04.5 LTS")).toBeInTheDocument();
      expect(
        screen.getByText("missing valid ADC credentials"),
      ).toBeInTheDocument();
    });

    // 2. ERR_COLAB_RATE_LIMIT -> clic sur "Arrêter toutes les sessions Colab" déclenche POST /api/v1/colab/stop-all
    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));
    fireEvent.click(
      screen.getByRole("button", {
        name: /Confirmer et lancer \(confirmed_cu_optin\)/i,
      }),
    );
    await waitFor(() => {
      expect(
        screen.getByText("Limite de sessions GPU atteinte (HTTP 429)"),
      ).toBeInTheDocument();
    });
    const alertBanner = screen.getByRole("alert");
    fireEvent.click(
      within(alertBanner).getByRole("button", {
        name: "Arrêter toutes les sessions Colab",
      }),
    );
    await waitFor(() => {
      expect(screen.getByText("0 session restante")).toBeInTheDocument();
    });

    // 3. Erreur réseau brute (non-ApiError) n'est pas avalée silencieusement
    fetchMock.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    fireEvent.click(
      screen.getByRole("button", { name: "Exécuter colab doctor" }),
    );
    await waitFor(() => {
      expect(screen.getByText(/Failed to fetch/i)).toBeInTheDocument();
    });
  });

  it("p2_tariffs_match_fibgpu_context_and_bench_scales_validated_before_modal", async () => {
    const rateById = Object.fromEntries(
      COLAB_ACCELERATORS.map((a) => [a.id, a.cuRatePerHour]),
    );
    expect(rateById).toEqual({
      cpu: 0.08,
      T4: 1.07,
      L4: 3.09,
      A100: 13.1,
      G4: 8.9,
      H100: 18.05,
    });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          job_id: "colab_bench_1",
          stream_url: "/api/v1/jobs/colab_bench_1/events",
        }),
        { status: 202 },
      ),
    );

    render(
      <CockpitProvider>
        <FibGpuColabView
          initialConfig={{
            enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 0,
          }}
          initialUsage={{ cu_balance: 50 }}
          initialStatus={{ sessions: [] }}
        />
      </CockpitProvider>,
    );

    fireEvent.click(
      screen.getByRole("checkbox", { name: /Mode fibgpu bench --target colab/i }),
    );
    const scalesInput = screen.getByLabelText("Échelles benchmark Colab");

    // Échelle invalide -> bloque avant la modale
    fireEvent.change(scalesInput, { target: { value: "1000,abc" } });
    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByText(/Échelle invalide "abc"/i)).toBeInTheDocument();

    // Liste vide -> bloque avant la modale
    fireEvent.change(scalesInput, { target: { value: "   " } });
    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(
      screen.getByText(/Au moins une échelle N \(uint64\) est requise/i),
    ).toBeInTheDocument();

    // Échelles valides -> ouvre modale et envoie POST /api/v1/benchmarks
    fireEvent.change(scalesInput, { target: { value: "1000000, 10000000" } });
    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", {
        name: /Confirmer et lancer \(confirmed_cu_optin\)/i,
      }),
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/benchmarks",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"scales":["1000000","10000000"]'),
        }),
      );
    });
  });

  it("optin_toggle_updates_checkbox_synchronously_waits_put_before_telemetry_and_rolls_back_on_error", async () => {
    let rejectPut!: (err: Error) => void;
    let resolveSecondPut!: (res: Response) => void;
    let putCallCount = 0;

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input, init) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        if (url === "/api/v1/colab/config" && method === "GET") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                enabled: false,
                colab_enabled: false,
                warn_cu: 25,
                soft_block_cu: 30,
                cumulated_cu: 0,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/colab/config" && method === "PUT") {
          putCallCount += 1;
          if (putCallCount === 1) {
            return new Promise<Response>((_, reject) => {
              rejectPut = reject;
            });
          }
          return new Promise<Response>((resolve) => {
            resolveSecondPut = resolve;
          });
        }
        if (url === "/api/v1/colab/status") {
          return Promise.resolve(
            new Response(JSON.stringify({ sessions: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/colab/usage") {
          return Promise.resolve(
            new Response(JSON.stringify({ cu_balance: 88.5 }), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <StrictMode>
        <CockpitProvider>
          <FibGpuColabView />
        </CockpitProvider>
      </StrictMode>,
    );

    const optInBox = screen.getByRole("checkbox", {
      name: /Activer Google Colab \(consomme des CU\)/i,
    }) as HTMLInputElement;

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some((c) => String(c[0]) === "/api/v1/colab/config"),
      ).toBe(true);
    });
    expect(optInBox.checked).toBe(false);

    // 1. Clic opt-in : la case passe immédiatement à checked=true (requis par Playwright locator.check())
    //    sans appeler /status ou /usage tant que le PUT est en vol
    fireEvent.click(optInBox);
    expect(optInBox.checked).toBe(true);
    expect(
      fetchMock.mock.calls.some(
        (c) =>
          String(c[0]) === "/api/v1/colab/status" ||
          String(c[0]) === "/api/v1/colab/usage",
      ),
    ).toBe(false);

    // Rejet réseau du PUT -> rollback propre à checked=false + affichage erreur + 0 appel telemetry
    act(() => {
      rejectPut(new TypeError("PUT network down"));
    });
    await waitFor(() => {
      expect(optInBox.checked).toBe(false);
      expect(screen.getByText(/PUT network down/i)).toBeInTheDocument();
    });
    expect(
      fetchMock.mock.calls.some(
        (c) =>
          String(c[0]) === "/api/v1/colab/status" ||
          String(c[0]) === "/api/v1/colab/usage",
      ),
    ).toBe(false);

    // 2. Second clic : checked=true synchrone, puis après résolution du PUT -> telemetry chargée
    fireEvent.click(optInBox);
    expect(optInBox.checked).toBe(true);

    act(() => {
      resolveSecondPut(
        new Response(
          JSON.stringify({
            enabled: true,
            colab_enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 1.25,
          }),
          { status: 200 },
        ),
      );
    });

    await waitFor(() => {
      expect(optInBox.checked).toBe(true);
      expect(screen.getByText("1.25 CU")).toBeInTheDocument();
      expect(screen.getByText("88.50 CU")).toBeInTheDocument();
    });
  });

  it("colab_live_monitor_reloads_cumulated_cu_on_completion_and_adds_optimistic_orphan_on_409", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    let configCalls = 0;
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/colab/config" && method === "GET") {
        configCalls += 1;
        return Promise.resolve(
          new Response(
            JSON.stringify({
              enabled: true,
              colab_enabled: true,
              warn_cu: 25,
              soft_block_cu: 30,
              cumulated_cu: 5.55,
            }),
            { status: 200 },
          ),
        );
      }
      if (url === "/api/v1/colab/status") {
        return Promise.resolve(
          new Response(JSON.stringify({ sessions: [] }), { status: 200 }),
        );
      }
      if (url === "/api/v1/colab/usage") {
        return Promise.resolve(
          new Response(JSON.stringify({ cu_balance: 40 }), { status: 200 }),
        );
      }
      if (url === "/api/v1/runs" && method === "POST") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              job_id: "colab_live_job_42",
              stream_url: "/api/v1/jobs/colab_live_job_42/events",
            }),
            { status: 202 },
          ),
        );
      }
      if (url === "/api/v1/colab/stop-all" && method === "POST") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              error: {
                code: "ERR_LOCK_BUSY",
                message: "Arrêt Colab partiel : 1 session restante non arrêtée.",
                details: { stopped: [], remaining: ["orphan-ghost-99"] },
                suggested_actions: ["colab_stop_all", "open_colab_doctor"],
              },
            }),
            { status: 409 },
          ),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    render(
      <CockpitProvider
        initialColabSessions={{
          cu_balance: null,
          sessions: [],
        }}
      >
        <FibGpuColabView
          initialConfig={{
            enabled: true,
            warn_cu: 25,
            soft_block_cu: 30,
            cumulated_cu: 5.0,
          }}
          initialStatus={{ sessions: [] }}
          connectFn={mockConnect}
        />
      </CockpitProvider>,
    );

    // cu_balance: null must NEVER flash Solde CU bas (< 5 CU)
    expect(screen.queryByText(/Solde CU bas/i)).toBeNull();

    // Confirm launch -> modal closes -> ColabLiveMonitor (ActiveJobBar) mounts
    fireEvent.click(screen.getByRole("button", { name: "Lancer sur Colab" }));
    fireEvent.click(
      screen.getByRole("button", {
        name: /Confirmer et lancer \(confirmed_cu_optin\)/i,
      }),
    );

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(handlersByUrl.has("/api/v1/jobs/colab_live_job_42/events")).toBe(
        true,
      );
      expect(screen.getByText(/Suivi live Google Colab/i)).toBeInTheDocument();
    });

    // SSE job.completed -> reloads GET /api/v1/colab/config (cumulated_cu)
    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/colab_live_job_42/events")!;
      h.onEvent?.("job.completed", {
        job_id: "colab_live_job_42",
        state: "succeeded",
        finished_at: "2026-12-11T12:15:00Z",
        total_cu_delta: 0.55,
      });
    });

    await waitFor(() => {
      expect(configCalls).toBe(1);
      expect(screen.getByText("5.55 CU")).toBeInTheDocument();
    });

    // 409 with unknown remaining session -> optimistically added as orphan in sessions list
    fireEvent.click(
      screen.getByRole("button", {
        name: /Arrêter toutes les sessions Colab \(stop-all\)/i,
      }),
    );

    await waitFor(() => {
      const sessionsList = screen.getByTestId("colab-sessions-list");
      expect(
        within(sessionsList).getByText("orphan-ghost-99"),
      ).toBeInTheDocument();
      expect(within(sessionsList).getByText("Session [?]")).toBeInTheDocument();
    });
  });
});
