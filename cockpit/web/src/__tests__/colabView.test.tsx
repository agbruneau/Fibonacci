import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ColabTopbarBanner } from "../components/ColabTopbarBanner";
import { CockpitProvider } from "../hooks/useCockpitState";
import { FibGpuColabView } from "../views/FibGpuColabView";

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

    // L4 + cuda-cufft requires --allow-slow-fp64, then --high-mem emits warning
    const engineSelect = screen.getByLabelText("Moteur Colab");
    fireEvent.change(accelSelect, { target: { value: "L4" } });
    fireEvent.change(engineSelect, { target: { value: "cuda-cufft" } });
    expect(screen.getByText(/exige --allow-slow-fp64/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("checkbox", { name: "--allow-slow-fp64" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "--high-mem" }));
    expect(screen.getByText(/--high-mem est ignoré sur l'accélérateur Colab L4/i)).toBeInTheDocument();

    // cpu-flint + --remote-build blocked
    fireEvent.change(engineSelect, { target: { value: "cpu-flint" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "--remote-build" }));
    expect(screen.getByText(/--remote-build est interdit avec le moteur cpu-flint/i)).toBeInTheDocument();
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
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(within(dialog).getByText(/~7\.52 CU\/h/)).toBeInTheDocument();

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
        new Response(JSON.stringify({ stopped: ["s1"], remaining: ["s2"] }), {
          status: 409,
        }),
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
});
