import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { DifferentielResult, EchelleResult, EnvSnapshot, FibPolyBenchResult } from "../types/api";
import { FibPolyExpertView } from "../views/FibPolyExpertView";

const WIN_ENV: EnvSnapshot = {
  probing: false,
  host_os: "windows",
  host_arch: "amd64",
  wsl_ready: true,
  wsl_mem_avail_bytes: "17179869184",
  gpu: null,
  toolchains: [],
  targets: [],
  oracle_fibc_ok: true,
  zstd_available: true,
  fibcpu_gmp_available: false,
  colab_enabled: false,
};

describe("Task 25: FibPolyExpertView (K09 Windows, echelle, A/B bench --contre & K10 --nettoyer)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("differentiel_disables_descripteurs_on_windows_and_renders_symmetric_groups", () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ refs: [] }), { status: 200 }),
    );

    render(
      <CockpitProvider initialEnv={WIN_ENV}>
        <FibPolyExpertView
          initialDiffExitCode={3}
          initialDiffGroups={[
            { signature: "exit=0,sha=abc", langs: ["go", "rust"] },
            { signature: "exit=2,err=usage", langs: ["ts", "py"] },
          ]}
        />
      </CockpitProvider>,
    );

    const descBox = screen.getByRole("checkbox", { name: "descripteurs" });
    expect(descBox).toBeDisabled();
    expect(screen.getByText(/indisponible sous Windows/i)).toBeInTheDocument();
    expect(screen.getByText("ERR_SUITE_FAILED")).toBeInTheDocument();
    expect(screen.getByText(/\[go, rust\]/)).toBeInTheDocument();
    expect(screen.getByText(/\[ts, py\]/)).toBeInTheDocument();
  });

  it("echelle_converts_selected_scales_and_displays_certification_badges", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/git/refs") {
          return Promise.resolve(
            new Response(JSON.stringify({ refs: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/fibpoly/echelle") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "ech_1",
                stream_url: "/api/v1/jobs/ech_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider initialEnv={WIN_ENV}>
        <FibPolyExpertView
          initialEchelleCells={[
            { lang: "go", scale: "1M", pass: true, calc_ms: 8.2, wall_ms: 10.5 },
            { lang: "rust", scale: "100M", pass: false, calc_ms: null, wall_ms: 300.0 },
          ]}
        />
      </CockpitProvider>,
    );

    expect(screen.getByText("PASS")).toBeInTheDocument();
    expect(screen.getByText("FAIL")).toBeInTheDocument();
    expect(screen.getByText("8.2 ms")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Lancer echelle.ts" }));
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/fibpoly/echelle",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({
            langs: ["go", "rust"],
            scales: ["1M", "10M", "100M"],
          }),
        }),
      );
    });
  });

  it("bench_ab_autocompletes_git_refs_warns_odd_runs_and_cleans_via_dedicated_endpoint", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/git/refs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                refs: [
                  { name: "main", kind: "branch", sha: "bc510901", subject: "head" },
                  { name: "HEAD~1", kind: "commit", sha: "11223344", subject: "prev" },
                ],
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/fibpoly/revisions/clean") {
          return Promise.resolve(
            new Response(JSON.stringify({ ok: true }), { status: 200 }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider initialEnv={WIN_ENV}>
        <FibPolyExpertView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith("/api/v1/git/refs", expect.anything());
    });

    const contreInput = screen.getByLabelText("Référence git --contre");
    const runsInput = screen.getByLabelText("Nombre de runs bench A/B");

    fireEvent.change(contreInput, { target: { value: "HEAD~1" } });
    fireEvent.change(runsInput, { target: { value: "99" } });

    expect(screen.getByText(/arrondi automatiquement à 100/i)).toBeInTheDocument();
    expect(screen.getByText(/mesure uniquement le temps/i)).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole("button", { name: "Nettoyer .build/revisions" }),
    );
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/fibpoly/revisions/clean",
        expect.objectContaining({ method: "POST" }),
      );
    });
  });

  it("fibpoly_expert_renders_partial_differentiel_groups_on_exit_3", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/git/refs") {
        return Promise.resolve(
          new Response(JSON.stringify({ refs: [] }), { status: 200 }),
        );
      }
      if (url === "/api/v1/fibpoly/differentiel") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              job_id: "diff_exit3_job",
              stream_url: "/api/v1/jobs/diff_exit3_job/events",
            }),
            { status: 202 },
          ),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    render(
      <CockpitProvider initialEnv={WIN_ENV}>
        <FibPolyExpertView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "Lancer différentiel" }),
    );
    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/diff_exit3_job/events")).toBe(
        true,
      );
    });

    const partialPayload: DifferentielResult = {
      exit_code: 3,
      status: "failed",
      error_code: "ERR_SUITE_FAILED",
      error_message: "witness rouge sur valeurs",
      command_preview: "node contracts/differentiel.ts",
      wall_ms: 112.4,
      report: {
        witness_passed: false,
        targets: ["go", "rust", "ts", "py"],
        source: "worktree",
        gaps: [
          {
            dimension: "valeurs",
            entry: "n=93",
            groups: [
              {
                targets: ["go", "rust"],
                exit_code: 0,
                stdout_bytes: 32,
                stdout_kind: "hex",
                stdout_head: "deadbeef",
                stderr_head: "",
                raw_preview: "deadbeef",
              },
              {
                targets: ["ts", "py"],
                exit_code: 2,
                stdout_bytes: 0,
                stdout_kind: "text",
                stdout_head: "",
                stderr_head: "usage error",
                raw_preview: "usage error",
              },
            ],
          },
        ],
        dimensions: [{ name: "valeurs", entries: 10, gaps: 1 }],
        total_entries: 10,
        total_gaps: 1,
      },
    };

    const h = handlersByUrl.get("/api/v1/jobs/diff_exit3_job/events")!;
    act(() => {
      h.onEvent?.("expert.completed", {
        job_id: "diff_exit3_job",
        kind: "differentiel",
        status: "failed",
        payload: partialPayload,
      });
      h.onEvent?.("job.completed", {
        job_id: "diff_exit3_job",
        state: "failed",
        finished_at: "2026-12-11T12:05:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText("ERR_SUITE_FAILED")).toBeInTheDocument();
      expect(screen.getByText(/\[go, rust\]/)).toBeInTheDocument();
      expect(screen.getByText(/\[ts, py\]/)).toBeInTheDocument();
      expect(screen.getAllByText(/n=93/).length).toBe(2);
    });
  });

  it("wires_echelle_fibpoly_bench_matrix_override_warnings_validation_and_format_label", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/git/refs") {
          return Promise.resolve(
            new Response(JSON.stringify({ refs: [] }), { status: 200 }),
          );
        }
        if (url === "/api/v1/runs") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "poly_matrix_1",
                stream_url: "/api/v1/jobs/poly_matrix_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/fibpoly/echelle") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "poly_ech_live",
                stream_url: "/api/v1/jobs/poly_ech_live/events",
              }),
              { status: 202 },
            ),
          );
        }
        if (url === "/api/v1/fibpoly/bench") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "poly_bench_live",
                stream_url: "/api/v1/jobs/poly_bench_live/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider initialEnv={WIN_ENV}>
        <FibPolyExpertView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    // Format <select> has accessible label
    const formatSelect = screen.getByLabelText(/Format sortie matrice/i);
    expect(formatSelect).toBeInTheDocument();

    // Client validation on matrixN
    const nInput = screen.getByLabelText("Valeur N matrice FibPolyglotte");
    fireEvent.change(nInput, { target: { value: "not-a-number" } });
    fireEvent.click(screen.getByRole("button", { name: "Exécuter matrice" }));
    expect(
      screen.getByText(/Entier non signé strict attendu/i),
    ).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/runs", expect.anything());

    // Client validation on list_spec when mode is list
    const modeSelect = screen.getByLabelText("Mode matrice FibPolyglotte");
    fireEvent.change(modeSelect, { target: { value: "list" } });
    fireEvent.change(nInput, { target: { value: "0..200000" } });
    fireEvent.click(screen.getByRole("button", { name: "Exécuter matrice" }));
    expect(screen.getByText(/dépasse le plafond/i)).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalledWith("/api/v1/runs", expect.anything());
    fireEvent.change(modeSelect, { target: { value: "single" } });

    // warnQuadratic + override_warnings checkbox
    fireEvent.change(nInput, { target: { value: "300000" } });
    fireEvent.change(screen.getByLabelText("Algorithme FibPolyglotte"), {
      target: { value: "iterative" },
    });
    const overrideBox = screen.getByRole("checkbox", {
      name: /Confirmer l'exécution malgré l'avertissement/i,
    });
    fireEvent.click(overrideBox);
    fireEvent.click(screen.getByRole("button", { name: "Exécuter matrice" }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/runs",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"override_warnings":true'),
        }),
      );
    });

    // Live echelle via expert.completed
    fireEvent.click(screen.getByRole("button", { name: "Lancer echelle.ts" }));
    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/poly_ech_live/events")).toBe(true);
    });
    const echPayload: EchelleResult = {
      exit_code: 0,
      status: "succeeded",
      command_preview: "node contracts/echelle.ts",
      wall_ms: 88,
      report: {
        cells: [
          {
            n: "1000000",
            scale_label: "1M",
            target: "poly:go",
            ok: true,
            status: "PASS",
            calc_ms: 7.4,
            wall_ms: 11.2,
            badges: {
              f2000_ok: true,
              mod_1e9p7_ok: true,
              mod_998244353_ok: true,
              low64_ok: true,
              bitlen_ok: true,
            },
          },
        ],
        summaries: [],
        global_pass: true,
        global_verdict: "PASS",
      },
    };
    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/poly_ech_live/events")!;
      h.onEvent?.("expert.completed", {
        job_id: "poly_ech_live",
        kind: "echelle",
        status: "succeeded",
        payload: echPayload,
      });
      h.onEvent?.("job.completed", {
        job_id: "poly_ech_live",
        state: "succeeded",
        finished_at: "2026-12-11T12:06:00Z",
        total_cu_delta: 0,
      });
    });
    await waitFor(() => {
      expect(screen.getByText("7.4 ms")).toBeInTheDocument();
      expect(screen.getByText("PASS")).toBeInTheDocument();
    });

    // Live fibpoly_bench via expert.completed
    fireEvent.click(screen.getByRole("button", { name: "Lancer bench.ts" }));
    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/poly_bench_live/events")).toBe(
        true,
      );
    });
    const benchPayload: FibPolyBenchResult = {
      exit_code: 0,
      status: "succeeded",
      command_preview: "node contracts/bench.ts --contre HEAD~1",
      wall_ms: 420,
      report: {
        mode: "ab",
        wall_only: true,
        effective_runs: 100,
        targets: ["rust"],
        ref: "HEAD~1",
        ab_targets: [
          {
            target: "rust",
            rows: [
              {
                scenario: "fib_1m",
                median_a_ms: 12.0,
                median_b_ms: 10.0,
                median_diff_ms: -2.0,
                percent_diff: -16.7,
                faster_count: 42,
                total_pairs: 50,
                compute_ms: null,
              },
            ],
          },
        ],
      },
    };
    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/poly_bench_live/events")!;
      h.onEvent?.("expert.completed", {
        job_id: "poly_bench_live",
        kind: "fibpoly_bench",
        status: "succeeded",
        payload: benchPayload,
      });
      h.onEvent?.("job.completed", {
        job_id: "poly_bench_live",
        state: "succeeded",
        finished_at: "2026-12-11T12:07:00Z",
        total_cu_delta: 0,
      });
    });
    await waitFor(() => {
      expect(screen.getByText("fib_1m")).toBeInTheDocument();
      expect(screen.getByText(/-16\.7\s*%/)).toBeInTheDocument();
    });
  });
});
