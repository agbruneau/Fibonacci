import { fireEvent, render, screen, waitFor } from "@testing-library/react";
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

describe("Task 27: HistoryView (cursor pagination, replay/compare, ticket exports & modal purge)", () => {
  afterEach(() => {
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

    render(
      <CockpitProvider>
        <HistoryView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText("0194-job-1")).toBeInTheDocument();
    });

    // Apply min_n filter
    fireEvent.change(screen.getByLabelText("Filtre min_n"), {
      target: { value: "1000000" },
    });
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

    // Replay in Studio
    const replayButtons = screen.getAllByRole("button", {
      name: "Rejouer dans le Studio",
    });
    fireEvent.click(replayButtons[0]!);
    expect(screen.getByTestId("probe").textContent).toBe("studio:100000000");
  });

  it("history_exports_via_ticket_and_purges_storage_via_focus_trapped_modal", async () => {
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
          clickedHrefs.push((el as HTMLAnchorElement).getAttribute("href") ?? "");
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

    // Export CSV via downloadWithTicket
    fireEvent.click(screen.getByRole("button", { name: "Export CSV" }));
    await waitFor(() => {
      expect(clickedHrefs[0]).toContain("/api/v1/history/export?format=csv");
      expect(clickedHrefs[0]).toContain("ticket=tkt_hist_1");
    });

    // Purge logs via focus-trapped ModalDialog
    fireEvent.click(screen.getByRole("button", { name: "Purger logs" }));
    expect(screen.getByRole("dialog")).toHaveAttribute("aria-modal", "true");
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
          command_preview: "fibgpu.exe run --target colab --engine cuda-ntt --accelerator L4 10000000000",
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

    // Le run local garde "Rejouer dans le Studio", mais le run Colab ouvre "FibGPU Colab"
    expect(
      screen.getAllByRole("button", { name: "Rejouer dans le Studio" }),
    ).toHaveLength(1);
    const colabBtn = screen.getByRole("button", {
      name: "Ouvrir dans FibGPU Colab",
    });
    fireEvent.click(colabBtn);

    expect(screen.getByTestId("replay-probe").textContent).toBe(
      "experts|fibgpu-colab|none|10000000000|L4",
    );
  });
});
