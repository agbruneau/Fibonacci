import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { CockpitProvider } from "../hooks/useCockpitState";
import type {
  EnvSnapshot,
  IdentitiesCheckResultPayload,
  TargetExecutionResult,
  TargetID,
} from "../types/api";
import { ConformanceView } from "../views/ConformanceView";

describe("Task 10: ConformanceView (TabList APG, Suites LogViewer, Identities expert.completed & Sci target+parity)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("conformance_tablist_apg_suites_log_viewer_and_blocks_zero_packages", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/suites/run") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              job_id: "suite_live_1",
              stream_url: "/api/v1/jobs/suite_live_1/events",
            }),
            { status: 202 },
          ),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    render(
      <CockpitProvider>
        <ConformanceView initialTab="suites" connectFn={mockConnect} />
      </CockpitProvider>,
    );

    // TabList APG navigation (ArrowRight, End, Home + aria-controls)
    const suitesTab = screen.getByRole("tab", { name: "Suites tests/ (0 CU)" });
    const identitiesTab = screen.getByRole("tab", { name: "Identités croisées" });
    const fibcTab = screen.getByRole("tab", {
      name: "Inspecteur .fibc/.fibc.zst",
    });
    expect(suitesTab).toHaveAttribute("aria-controls", "conformance-panel-suites");
    expect(suitesTab).toHaveAttribute("tabindex", "0");
    expect(identitiesTab).toHaveAttribute("tabindex", "-1");

    suitesTab.focus();
    fireEvent.keyDown(suitesTab, { key: "ArrowRight" });
    expect(identitiesTab).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(identitiesTab, { key: "End" });
    expect(fibcTab).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(fibcTab, { key: "Home" });
    expect(suitesTab).toHaveAttribute("aria-selected", "true");

    // Uncheck all default packages (conformance, fibc, runner) -> blocks launch
    fireEvent.click(screen.getByRole("checkbox", { name: "tests/conformance" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "tests/fibc" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "tests/runner" }));

    const launchBtn = screen.getByRole("button", { name: "Lancer la suite" });
    expect(launchBtn).toBeDisabled();
    expect(
      screen.getByText(/Sélectionnez au moins un paquet/i),
    ).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalledWith(
      "/api/v1/suites/run",
      expect.anything(),
    );

    // Re-check conformance and launch
    fireEvent.click(screen.getByRole("checkbox", { name: "tests/conformance" }));
    expect(launchBtn).not.toBeDisabled();
    fireEvent.click(launchBtn);

    await waitFor(() => {
      expect(mockConnect).toHaveBeenCalledWith(
        "/api/v1/jobs/suite_live_1/events",
        expect.anything(),
        undefined,
      );
    });

    const h = handlersByUrl.get("/api/v1/jobs/suite_live_1/events")!;
    act(() => {
      h.onEvent?.("target.log", {
        job_id: "suite_live_1",
        target_id: "tests/conformance",
        stream: "stdout",
        line: "PASS TestParityFull (0.18s)",
      });
      h.onEvent?.("suite.test", {
        job_id: "suite_live_1",
        package: "tests/conformance",
        test: "TestParityFull",
        action: "pass",
        elapsed_sec: 0.18,
      });
      h.onEvent?.("job.completed", {
        job_id: "suite_live_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:00:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText(/PASS TestParityFull/i)).toBeInTheDocument();
      expect(screen.getByText("TestParityFull")).toBeInTheDocument();
      expect(screen.getByRole("log")).toBeInTheDocument();
    });
  });

  it("conformance_identities_consumes_expert_completed_and_renders_data_table", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          job_id: "id_job_1",
          stream_url: "/api/v1/jobs/id_job_1/events",
        }),
        { status: 202 },
      ),
    );

    render(
      <CockpitProvider>
        <ConformanceView initialTab="identities" connectFn={mockConnect} />
      </CockpitProvider>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Vérifier les identités" }),
    );

    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/id_job_1/events")).toBe(true);
    });

    const payload: IdentitiesCheckResultPayload = {
      results: [
        {
          identity: "cassini",
          n: "10000000",
          mode: "modular_o1",
          ok: true,
          detail: "F(n-1)*F(n+1) - F(n)^2 == (-1)^n mod 8 primes",
          terms: [
            {
              n: "10000000",
              target_id: "fibcpu:fast",
              bitlen: "6942418",
              sha256: "a".repeat(64),
            },
          ],
          wall_ms: 41.2,
        },
      ],
    };

    const h = handlersByUrl.get("/api/v1/jobs/id_job_1/events")!;
    act(() => {
      h.onEvent?.("expert.completed", {
        job_id: "id_job_1",
        kind: "identities",
        status: "succeeded",
        payload,
      });
      h.onEvent?.("job.completed", {
        job_id: "id_job_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:01:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(
        screen.getByText(/F\(n-1\)\*F\(n\+1\) - F\(n\)\^2 == \(-1\)\^n/i),
      ).toBeInTheDocument();
      expect(screen.getByText("modular_o1")).toBeInTheDocument();
      expect(screen.getByText("41.2 ms")).toBeInTheDocument();
    });
  });

  it("conformance_sci_consumes_target_completed_and_parity_evaluated_never_expert_completed", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          job_id: "sci_job_1",
          stream_url: "/api/v1/jobs/sci_job_1/events",
        }),
        { status: 202 },
      ),
    );

    render(
      <CockpitProvider>
        <ConformanceView initialTab="sci" connectFn={mockConnect} />
      </CockpitProvider>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Comparer sci inter-modules" }),
    );

    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/sci_job_1/events")).toBe(true);
    });

    const postCall = fetchMock.mock.calls.find(
      (c) => String(c[0]) === "/api/v1/runs",
    );
    expect(postCall).toBeDefined();
    expect(JSON.parse(String(postCall![1]?.body)).targets).toEqual([
      "fibcpu:fast",
      "poly:go",
      "poly:rust",
      "fibgpu:cpu-flint",
      "fibcpugpu:cpu",
    ]);

    const cpuRes: TargetExecutionResult = {
      target_id: "fibcpu:fast",
      status: "succeeded",
      exit_code: 0,
      command_preview: "fibcalc -n 93 --sci 7",
      compute_ms: 0.42,
      verify_ms: 0.1,
      wall_ms: 2.1,
      bitlen: "64",
      sci: "1.220016e+19",
      cu_delta: 0,
    };
    const rustRes: TargetExecutionResult = {
      target_id: "poly:rust",
      status: "succeeded",
      exit_code: 0,
      command_preview: "fib-rust 93 --format exp",
      compute_ms: 0.35,
      verify_ms: null,
      wall_ms: 1.9,
      bitlen: "64",
      sci: "1.220016e+19",
      cu_delta: 0,
    };

    const h = handlersByUrl.get("/api/v1/jobs/sci_job_1/events")!;
    act(() => {
      // Stray expert.completed must NOT drive sci view
      h.onEvent?.("expert.completed", {
        job_id: "sci_job_1",
        kind: "identities",
        status: "succeeded",
        payload: {
          results: [
            {
              identity: "bogus_expert_payload",
              n: "93",
              mode: "exact_bigint",
              ok: true,
              detail: "should_not_render_in_sci",
              terms: [],
              wall_ms: 1,
            },
          ],
        },
      });
      h.onEvent?.("target.completed", cpuRes);
      h.onEvent?.("target.completed", rustRes);
      h.onEvent?.("parity.evaluated", {
        job_id: "sci_job_1",
        mode: "sci",
        unanimous: true,
        value: "1.220016e+19",
      });
      h.onEvent?.("job.completed", {
        job_id: "sci_job_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:02:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("PARITÉ UNANIME")).toBeInTheDocument();
      const sciTable = screen.getByRole("table", {
        name: /Comparaison notation scientifique sci inter-modules/i,
      });
      expect(within(sciTable).getByText("fibcpu:fast")).toBeInTheDocument();
      expect(within(sciTable).getByText("poly:rust")).toBeInTheDocument();
      expect(screen.getAllByText("1.220016e+19").length).toBeGreaterThanOrEqual(2);
    });
    expect(screen.queryByText("should_not_render_in_sci")).toBeNull();
  });

  it("conformance_sci_lab_fieldset_filters_by_env_and_blocks_zero_targets", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          job_id: "sci_env_1",
          stream_url: "/api/v1/jobs/sci_env_1/events",
        }),
        { status: 202 },
      ),
    );
    const mockConnect = vi.fn(() => ({ close: vi.fn() }));

    const makeTargetStatus = (
      id: TargetID,
      approach: string,
      state: "ready" | "missing" | "unavailable",
    ) => ({
      info: {
        id,
        approach,
        available: state === "ready",
        skip_reason: state === "ready" ? undefined : `${id} indisponible`,
        max_single_n: "1000000000",
        supports_list: true,
        supports_sci: true,
        supports_raw_fibc_stdout: true,
      },
      state,
    });

    const initialEnv: EnvSnapshot = {
      probing: false,
      host_os: "windows",
      host_arch: "amd64",
      wsl_ready: true,
      wsl_mem_avail_bytes: "32212254720",
      gpu: null,
      toolchains: [],
      targets: [
        makeTargetStatus("fibcpu:fast", "FibCPU", "ready"),
        makeTargetStatus("poly:go", "FibPolyglotte", "unavailable"),
        makeTargetStatus("poly:rust", "FibPolyglotte", "ready"),
        makeTargetStatus("fibgpu:cpu-flint", "FibGPU", "missing"),
        makeTargetStatus("fibcpugpu:cpu", "FibCPUGPU", "ready"),
      ],
      oracle_fibc_ok: true,
      zstd_available: true,
      fibcpu_gmp_available: false,
      colab_enabled: false,
    };

    render(
      <CockpitProvider initialEnv={initialEnv}>
        <ConformanceView initialTab="sci" connectFn={mockConnect} />
      </CockpitProvider>,
    );

    const fieldset = screen.getByRole("group", {
      name: /Cibles locales sci/i,
    });
    expect(fieldset.tagName).toBe("FIELDSET");
    expect(
      within(fieldset).getByRole("checkbox", { name: /poly:go/i }),
    ).toBeDisabled();
    expect(
      within(fieldset).getByRole("checkbox", { name: /fibgpu:cpu-flint/i }),
    ).toBeDisabled();
    expect(
      within(fieldset).getByRole("checkbox", { name: /fibcpugpu:cpu/i }),
    ).toBeChecked();

    const submitBtn = screen.getByRole("button", {
      name: "Comparer sci inter-modules",
    });
    fireEvent.click(submitBtn);

    await waitFor(() => {
      const postCall = fetchMock.mock.calls.find(
        (c) => String(c[0]) === "/api/v1/runs",
      );
      expect(postCall).toBeDefined();
      const body = JSON.parse(String(postCall![1]?.body));
      expect(body.targets).toEqual([
        "fibcpu:fast",
        "poly:rust",
        "fibcpugpu:cpu",
      ]);
    });

    // Unchecking all available targets blocks submission
    fireEvent.click(
      within(fieldset).getByRole("checkbox", { name: /fibcpu:fast/i }),
    );
    fireEvent.click(
      within(fieldset).getByRole("checkbox", { name: /poly:rust/i }),
    );
    fireEvent.click(
      within(fieldset).getByRole("checkbox", { name: /fibcpugpu:cpu/i }),
    );

    expect(submitBtn).toBeDisabled();
    expect(
      screen.getByText(/Sélectionnez au moins une cible locale disponible/i),
    ).toBeInTheDocument();
  });

  it("conformance_identities_renders_5_formulas_65536_bit_threshold_and_sends_multiplier", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          job_id: "id_mult_7",
          stream_url: "/api/v1/jobs/id_mult_7/events",
        }),
        { status: 202 },
      ),
    );
    const mockConnect = vi.fn(() => ({ close: vi.fn() }));

    render(
      <CockpitProvider>
        <ConformanceView initialTab="identities" connectFn={mockConnect} />
      </CockpitProvider>,
    );

    // 5 readable mathematical formulas present and zero internal spec codes
    expect(screen.getByText(/F\(n\) = F\(n − 1\) \+ F\(n − 2\)/)).toBeInTheDocument();
    expect(screen.getByText(/F\(n \+ 1\)·F\(n − 1\) − F\(n\)/)).toBeInTheDocument();
    expect(screen.getByText(/F\(2n\) = F\(n\)·\(2F\(n \+ 1\) − F\(n\)\)/)).toBeInTheDocument();
    expect(screen.getByText(/F\(2n \+ 1\) = F\(n \+ 1\)/)).toBeInTheDocument();
    expect(screen.getByText(/F\(n\) ∣ F\(2·n\)/)).toBeInTheDocument();
    expect(screen.queryByText(/FR-CONF-02/)).toBeNull();
    expect(screen.queryByText(/Q17/)).toBeNull();

    // 65 536 bits threshold callout & dynamic regime switch
    expect(
      screen.getByText("Seuil de bascule : 65 536 bits"),
    ).toBeInTheDocument();
    expect(screen.getByText(/Modulaire O\(1\)/)).toBeInTheDocument();

    const nInput = screen.getByLabelText("Indice N identités");
    fireEvent.change(nInput, { target: { value: "1000" } });
    expect(screen.getByText(/Exact big\.Int/)).toBeInTheDocument();

    // Multiplier m validation (2..100) and API submission
    const multInput = screen.getByLabelText(
      "Multiplicateur m divisibilité",
    ) as HTMLInputElement;
    expect(multInput.value).toBe("2");

    fireEvent.change(multInput, { target: { value: "101" } });
    const submitBtn = screen.getByRole("button", {
      name: "Vérifier les identités",
    });
    expect(submitBtn).toBeDisabled();

    fireEvent.change(multInput, { target: { value: "7" } });
    expect(screen.getByText(/F\(n\) ∣ F\(7·n\)/)).toBeInTheDocument();
    expect(submitBtn).not.toBeDisabled();

    fireEvent.click(
      screen.getByRole("checkbox", { name: /Divisibilité/i }),
    );
    fireEvent.click(submitBtn);

    await waitFor(() => {
      const postCall = fetchMock.mock.calls.find(
        (c) => String(c[0]) === "/api/v1/identities/check",
      );
      expect(postCall).toBeDefined();
      const body = JSON.parse(String(postCall![1]?.body));
      expect(body.n).toBe("1000");
      expect(body.multiplier).toBe(7);
      expect(body.identities).toContain("divisibility");
    });
  });
});
