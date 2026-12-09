import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { EnvSnapshot } from "../types/api";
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
    expect(screen.getByText(/indisponible Windows — K09/i)).toBeInTheDocument();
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
});
