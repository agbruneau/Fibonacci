import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider, useCockpitState } from "../hooks/useCockpitState";
import type { HistoryResponse, JobRecord, StorageSummary } from "../types/api";
import { HistoryView } from "../views/HistoryView";

const SAMPLE_JOBS: JobRecord[] = [
  {
    id: "0194-job-1",
    kind: "run",
    state: "succeeded",
    created_at: "2026-12-09T10:00:00Z",
    request: {
      mode: "single",
      n: "100000000",
      targets: ["fibcpu:fast", "poly:rust"],
      format: "bin",
    },
    results: [
      {
        target_id: "fibcpu:fast",
        status: "succeeded",
        exit_code: 0,
        command_preview: "fibcalc -n 100000000 -algo fast -format bin",
        compute_ms: 72.4,
        verify_ms: 2.1,
        wall_ms: 135.5,
        cu_delta: 0,
      },
    ],
    logs: [
      {
        target_id: "fibcpu:fast",
        stream: "stderr",
        line: "fibcalc archived log line #1",
        level: "info",
        timestamp: "2026-12-09T10:00:01Z",
      },
    ],
    total_cu_delta: 0,
  },
  {
    id: "0194-job-2",
    kind: "run",
    state: "succeeded",
    created_at: "2026-12-09T10:05:00Z",
    request: {
      mode: "single",
      n: "1000000000",
      targets: ["fibgpu:cuda-ntt"],
      format: "bin",
    },
    results: [
      {
        target_id: "fibgpu:cuda-ntt",
        status: "succeeded",
        exit_code: 0,
        command_preview: "fibgpu run --engine cuda-ntt 1000000000",
        compute_ms: 236.1,
        verify_ms: 41.2,
        wall_ms: 476.9,
        cu_delta: 0,
      },
    ],
    total_cu_delta: 0,
  },
];

const STORAGE: StorageSummary = {
  total_bytes: "104857600",
  quota_bytes: "5368709120",
  buckets: [
    { name: "exports", bytes: "52428800", file_count: 2 },
    { name: "logs", bytes: "1048576", file_count: 10 },
  ],
};

describe("Task 9 & 27: HistoryView (<search> debounce, from/to export, archived logs, DataTable & modal purge)", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("history_paginates_by_cursor_and_applies_filters", async () => {
    const page1: HistoryResponse = {
      items: [SAMPLE_JOBS[0]!],
      total: 2,
      next_cursor: "cursor_page_2",
    };
    const page2: HistoryResponse = {
      items: [SAMPLE_JOBS[1]!],
      total: 2,
    };

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url.startsWith("/api/v1/history")) {
          if (url.includes("cursor=cursor_page_2")) {
            return Promise.resolve(
              new Response(JSON.stringify(page2), { status: 200 }),
            );
          }
          return Promise.resolve(
            new Response(JSON.stringify(page1), { status: 200 }),
          );
        }
        if (url === "/api/v1/storage") {
          return Promise.resolve(
            new Response(JSON.stringify(STORAGE), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    const { container } = render(
      <CockpitProvider>
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("0194-job-1")).toBeInTheDocument();
    });

    // <search> landmark present + created_at column visible
    expect(container.querySelector("search")).not.toBeNull();
    expect(screen.getByText(/2026-12-09/)).toBeInTheDocument();

    // Typing min_n does not fetch synchronously on every character
    const historyCallsBeforeTyping = fetchMock.mock.calls.filter((c) =>
      String(c[0]).startsWith("/api/v1/history"),
    ).length;
    fireEvent.change(screen.getByLabelText("Filtre min_n"), {
      target: { value: "100" },
    });
    fireEvent.change(screen.getByLabelText("Filtre min_n"), {
      target: { value: "1000000" },
    });
    const historyCallsAfterTyping = fetchMock.mock.calls.filter((c) =>
      String(c[0]).startsWith("/api/v1/history"),
    ).length;
    expect(historyCallsAfterTyping).toBe(historyCallsBeforeTyping);

    // Submit applies immediately
    fireEvent.click(screen.getByRole("button", { name: "Filtrer" }));
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some((c) =>
          String(c[0]).includes("min_n=1000000"),
        ),
      ).toBe(true);
    });

    // Next page uses cursor=cursor_page_2
    fireEvent.click(screen.getByRole("button", { name: "Page suivante" }));
    await waitFor(() => {
      expect(screen.getByText("0194-job-2")).toBeInTheDocument();
    });
  });

  it("history_debounces_filter_changes_by_300ms_and_exposes_complete_filter_options", async () => {
    vi.useFakeTimers();
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url.startsWith("/api/v1/history")) {
          return Promise.resolve(
            new Response(
              JSON.stringify({ items: SAMPLE_JOBS, total: 2 }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(
          new Response(JSON.stringify(STORAGE), { status: 200 }),
        );
      });

    render(
      <CockpitProvider>
        <HistoryView />
      </CockpitProvider>,
    );

    await act(async () => {
      await Promise.resolve();
    });

    // Complete options in kind (incl. fibpoly_bench), target (incl. 3 Colab), status (11)
    const kindSelect = screen.getByLabelText("Filtre kind") as HTMLSelectElement;
    const kindValues = Array.from(kindSelect.options).map((o) => o.value);
    expect(kindValues).toEqual(
      expect.arrayContaining([
        "run",
        "build",
        "bench",
        "fibpoly_bench",
        "suite",
        "identities",
        "calibrate",
        "differentiel",
        "echelle",
        "verify",
      ]),
    );

    const targetSelect = screen.getByLabelText(
      "Filtre target",
    ) as HTMLSelectElement;
    expect(targetSelect.options.length).toBeGreaterThanOrEqual(16); // "" + 15 targets
    const targetValues = Array.from(targetSelect.options).map((o) => o.value);
    expect(targetValues).toEqual(
      expect.arrayContaining([
        "fibcpu:gmp",
        "fibgpu:colab:cpu-flint",
        "fibgpu:colab:cuda-ntt",
        "fibgpu:colab:cuda-cufft",
        "fibcpugpu:colab:cpu",
        "fibcpugpu:colab:cuda",
        "fibcpugpu:hybrid",
      ]),
    );

    const statusSelect = screen.getByLabelText(
      "Filtre status",
    ) as HTMLSelectElement;
    expect(statusSelect.options.length).toBeGreaterThanOrEqual(12); // "" + 11 states

    const before = fetchMock.mock.calls.filter((c) =>
      String(c[0]).startsWith("/api/v1/history"),
    ).length;

    fireEvent.change(screen.getByLabelText("Filtre min_n"), {
      target: { value: "5" },
    });
    fireEvent.change(screen.getByLabelText("Filtre min_n"), {
      target: { value: "50" },
    });
    fireEvent.change(screen.getByLabelText("Filtre min_n"), {
      target: { value: "500" },
    });

    // Still 0 fetch before 300ms
    expect(
      fetchMock.mock.calls.filter((c) =>
        String(c[0]).startsWith("/api/v1/history"),
      ).length,
    ).toBe(before);

    await act(async () => {
      vi.advanceTimersByTime(310);
      await Promise.resolve();
    });

    const historyUrls = fetchMock.mock.calls
      .map((c) => String(c[0]))
      .filter((u) => u.startsWith("/api/v1/history"));
    expect(historyUrls.length).toBe(before + 1);
    expect(historyUrls[historyUrls.length - 1]).toContain("min_n=500");
  });

  it("replay_in_studio_prefills_exact_run_request_and_compare_shows_2_records", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url.startsWith("/api/v1/history")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({ items: SAMPLE_JOBS, total: 2 }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify(STORAGE), { status: 200 }),
      );
    });

    function StateProbe() {
      const { activeView, studioPreset } = useCockpitState();
      return (
        <div data-testid="probe">
          {activeView}:{studioPreset?.n ?? "none"}
        </div>
      );
    }

    render(
      <CockpitProvider initialView="history">
        <StateProbe />
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("0194-job-1")).toBeInTheDocument();
    });

    // Check 2 rows -> side-by-side comparison + CLI copy button
    fireEvent.click(screen.getByLabelText("Comparer 0194-job-1"));
    fireEvent.click(screen.getByLabelText("Comparer 0194-job-2"));
    expect(screen.getByText("Comparaison côte à côte")).toBeInTheDocument();
    expect(
      screen.getByText("fibcalc -n 100000000 -algo fast -format bin"),
    ).toBeInTheDocument();

    // Unique accessible names on row buttons
    const replayButtons = screen.getAllByRole("button", {
      name: /Rejouer dans le Studio/i,
    });
    expect(replayButtons).toHaveLength(2);
    expect(replayButtons[0]!.getAttribute("aria-label")).toContain(
      "0194-job-1",
    );
    expect(replayButtons[1]!.getAttribute("aria-label")).toContain(
      "0194-job-2",
    );

    fireEvent.click(replayButtons[0]!);
    expect(screen.getByTestId("probe").textContent).toBe("studio:100000000");
  });

  it("history_exports_with_from_to_via_ticket_opens_archived_logs_and_purges_via_native_dialog", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url.startsWith("/api/v1/history")) {
          return Promise.resolve(
            new Response(
              JSON.stringify({ items: SAMPLE_JOBS, total: 2 }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/jobs/0194-job-1") {
          return Promise.resolve(
            new Response(JSON.stringify(SAMPLE_JOBS[0]), { status: 200 }),
          );
        }
        if (url === "/api/v1/storage") {
          return Promise.resolve(
            new Response(JSON.stringify(STORAGE), { status: 200 }),
          );
        }
        if (url === "/api/v1/downloads/ticket") {
          return Promise.resolve(
            new Response(
              JSON.stringify({ ticket: "tkt_hist_1", expires_in_sec: 30 }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/storage/purge") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                scope: "logs",
                deleted_files: 10,
                freed_bytes: "1048576",
              }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    const clickedHrefs: string[] = [];
    const origCreate = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((tag: string) => {
      const el = origCreate(tag);
      if (tag.toLowerCase() === "a") {
        vi.spyOn(el as HTMLAnchorElement, "click").mockImplementation(() => {
          clickedHrefs.push(
            (el as HTMLAnchorElement).getAttribute("href") ?? "",
          );
        });
      }
      return el;
    }) as typeof document.createElement);

    render(
      <CockpitProvider>
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("Purger logs")).toBeInTheDocument();
    });

    // Set from/to dates and Export CSV -> must forward from and to via cockpitApi.exportHistory
    fireEvent.change(screen.getByLabelText("Date début"), {
      target: { value: "2026-12-01" },
    });
    fireEvent.change(screen.getByLabelText("Date fin"), {
      target: { value: "2026-12-11" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Export CSV" }));
    await waitFor(() => {
      expect(clickedHrefs[0]).toContain("/api/v1/history/export");
      expect(clickedHrefs[0]).toContain("format=csv");
      expect(clickedHrefs[0]).toContain("from=2026-12-01");
      expect(clickedHrefs[0]).toContain("to=2026-12-11");
      expect(clickedHrefs[0]).toContain("ticket=tkt_hist_1");
    });

    // Open Détails & logs -> renders archived job.logs & downloads report
    fireEvent.click(
      screen.getByRole("button", { name: /Détails et logs du job 0194-job-1/i }),
    );
    await waitFor(() => {
      expect(
        screen.getByText(/fibcalc archived log line #1/i),
      ).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole("button", { name: /Rapport JSON/i }));
    await waitFor(() => {
      expect(
        clickedHrefs.some((h) =>
          h.includes("/api/v1/jobs/0194-job-1/report?format=json&ticket="),
        ),
      ).toBe(true);
    });

    // Purge logs via native <dialog> ModalDialog
    fireEvent.click(screen.getByRole("button", { name: "Purger logs" }));
    const dialog = screen.getByRole("dialog");
    expect(dialog.tagName).toBe("DIALOG");
    expect(dialog).toHaveAttribute("open");
    fireEvent.click(screen.getByRole("button", { name: "Confirmer la purge" }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/storage/purge",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ scope: "logs" }),
        }),
      );
    });
  });

  it("history_empty_state_button_injects_100m_studio_preset", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url.startsWith("/api/v1/history")) {
        return Promise.resolve(
          new Response(JSON.stringify({ items: [], total: 0 }), {
            status: 200,
          }),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify(STORAGE), { status: 200 }),
      );
    });

    function PresetProbe() {
      const { activeView, studioPreset } = useCockpitState();
      return (
        <div data-testid="empty-preset-probe">
          {activeView}|{studioPreset?.n ?? "none"}|
          {(studioPreset?.targets ?? []).join(",")}
        </div>
      );
    }

    render(
      <CockpitProvider initialView="history">
        <PresetProbe />
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Lancer un duel 100M" }),
      ).toBeInTheDocument();
    });

    fireEvent.click(
      screen.getByRole("button", { name: "Lancer un duel 100M" }),
    );
    expect(screen.getByTestId("empty-preset-probe").textContent).toBe(
      "studio|100000000|fibcpu:fast,poly:rust,fibcpugpu:cpu",
    );
  });

  it("colab_run_in_history_opens_colab_expert_instead_of_broken_studio_replay", async () => {
    const colabJob: JobRecord = {
      id: "0194-colab-job-3",
      kind: "run",
      state: "succeeded",
      created_at: "2026-12-09T10:15:00Z",
      request: {
        mode: "single",
        n: "10000000000",
        targets: ["fibgpu:colab:cuda-ntt"],
        format: "bin",
        fibgpu: {
          colab: {
            accelerator: "L4",
            high_mem: true,
            session: "exp-l4",
            keep: true,
            confirmed_cu_optin: true,
          },
        },
      },
      results: [
        {
          target_id: "fibgpu:colab:cuda-ntt",
          status: "succeeded",
          exit_code: 0,
          command_preview:
            "fibgpu.exe run --target colab --engine cuda-ntt --accelerator L4 10000000000",
          compute_ms: 420.5,
          verify_ms: 45.2,
          wall_ms: 2100.0,
          cu_delta: 0.42,
        },
      ],
      total_cu_delta: 0.42,
    };

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url.startsWith("/api/v1/history")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({ items: [colabJob, SAMPLE_JOBS[0]!], total: 2 }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify(STORAGE), { status: 200 }),
      );
    });

    function ReplayProbe() {
      const { activeView, expertTab, studioPreset, colabPreset } =
        useCockpitState();
      return (
        <div data-testid="replay-probe">
          {activeView}|{expertTab}|{studioPreset?.n ?? "none"}|
          {colabPreset?.n ?? "none"}|
          {colabPreset?.fibgpu?.colab?.accelerator ?? "none"}
        </div>
      );
    }

    render(
      <CockpitProvider initialView="history">
        <ReplayProbe />
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("0194-colab-job-3")).toBeInTheDocument();
    });

    expect(
      screen.getAllByRole("button", { name: /Rejouer dans le Studio/i }),
    ).toHaveLength(1);
    const colabBtn = screen.getByRole("button", {
      name: /Ouvrir dans FibGPU Colab/i,
    });
    fireEvent.click(colabBtn);

    expect(screen.getByTestId("replay-probe").textContent).toBe(
      "experts|fibgpu-colab|none|10000000000|L4",
    );
  });

  it("fibcpugpu_colab_and_hybrid_runs_open_in_fibcpugpu_expert_tab", async () => {
    const hybridJob: JobRecord = {
      id: "0194-fibcpugpu-hybrid-4",
      kind: "run",
      state: "succeeded",
      created_at: "2026-12-15T10:20:00Z",
      request: {
        mode: "single",
        n: "50000000000",
        targets: ["fibcpugpu:hybrid"],
        format: "none",
        fibcpugpu: {
          colab: {
            target: "hybrid",
            colab_gpu: "T4",
            colab_cpu_workers: 2,
            session: "hyb-50b",
            keep: true,
            max_cu: 0.2,
            confirmed_cu_optin: true,
          },
        },
      },
      results: [
        {
          target_id: "fibcpugpu:hybrid",
          status: "succeeded",
          exit_code: 0,
          command_preview:
            "fibcpugpu.exe calc --target hybrid --colab-gpu T4 50000000000",
          compute_ms: 820.0,
          verify_ms: 40.0,
          wall_ms: 1500.0,
          cu_delta: 0,
        },
      ],
      total_cu_delta: 0,
    };

    const colabCudaJob: JobRecord = {
      id: "0194-fibcpugpu-colab-5",
      kind: "run",
      state: "succeeded",
      created_at: "2026-12-15T10:25:00Z",
      request: {
        mode: "single",
        n: "10000000000",
        targets: ["fibcpugpu:colab:cuda"],
        format: "none",
        fibcpugpu: {
          colab: {
            target: "colab",
            accelerator: "L4",
            confirmed_cu_optin: true,
          },
        },
      },
      results: [
        {
          target_id: "fibcpugpu:colab:cuda",
          status: "succeeded",
          exit_code: 0,
          command_preview:
            "fibcpugpu.exe calc --target colab --engine cuda --accelerator L4 10000000000",
          compute_ms: 310.0,
          verify_ms: 20.0,
          wall_ms: 950.0,
          cu_delta: 0.12,
        },
      ],
      total_cu_delta: 0.12,
    };

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url.startsWith("/api/v1/history")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              items: [hybridJob, colabCudaJob, SAMPLE_JOBS[0]!],
              total: 3,
            }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify(STORAGE), { status: 200 }),
      );
    });

    function FibCpuGpuReplayProbe() {
      const { activeView, expertTab, studioPreset, colabPreset } =
        useCockpitState();
      return (
        <div data-testid="fibcpugpu-replay-probe">
          {activeView}|{expertTab}|{studioPreset?.n ?? "none"}|
          {colabPreset?.n ?? "none"}|
          {colabPreset?.fibcpugpu?.colab?.target ?? "none"}
        </div>
      );
    }

    render(
      <CockpitProvider initialView="history">
        <FibCpuGpuReplayProbe />
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("0194-fibcpugpu-hybrid-4")).toBeInTheDocument();
      expect(screen.getByText("0194-fibcpugpu-colab-5")).toBeInTheDocument();
    });

    expect(
      screen.getAllByRole("button", { name: /Rejouer dans le Studio/i }),
    ).toHaveLength(1);
    expect(
      screen.queryByRole("button", { name: /Ouvrir dans FibGPU Colab/i }),
    ).toBeNull();
    const openFibCpuGpuBtns = screen.getAllByRole("button", {
      name: /Ouvrir dans FibCPUGPU/i,
    });
    expect(openFibCpuGpuBtns).toHaveLength(2);

    fireEvent.click(openFibCpuGpuBtns[0]!);
    expect(screen.getByTestId("fibcpugpu-replay-probe").textContent).toBe(
      "experts|fibcpugpu|none|50000000000|hybrid",
    );
  });
});
