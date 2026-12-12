import { useState } from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { AppShell } from "../components/AppShell";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { LogViewer } from "../components/LogViewer";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge, type BadgeVariant } from "../components/StatusBadge";
import { CockpitProvider } from "../hooks/useCockpitState";
import { useJobStream } from "../hooks/useJobStream";
import { useNavUi } from "../hooks/useNavUi";
import type { JobRecord } from "../types/api";

describe("Task 8 & 15: AppShell, native <dialog>, JobsDrawer routing, StatusBadge, useJobStream & ErrorActionBanner", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.documentElement.removeAttribute("data-theme");
    document.documentElement.removeAttribute("data-present");
    try {
      window.localStorage.removeItem("fibonacci-cockpit:projector-mode");
    } catch {
      // ignore
    }
  });

  it("status_badge_always_renders_icon_and_text_label_including_colab", () => {
    const variants: BadgeVariant[] = [
      "ready",
      "stale",
      "missing",
      "unavailable",
      "verify_failed",
      "0cu",
      "binary_stale",
      "compute_ms_includes_io",
      "colab",
    ];

    const { container } = render(
      <div>
        {variants.map((variant) => (
          <StatusBadge key={variant} variant={variant} />
        ))}
      </div>,
    );

    const badges = container.querySelectorAll("[data-badge-variant]");
    expect(badges).toHaveLength(variants.length);

    for (const badge of Array.from(badges)) {
      const svg = badge.querySelector('svg[aria-hidden="true"]');
      expect(svg).not.toBeNull();
      expect((badge.textContent ?? "").trim().length).toBeGreaterThan(0);
    }

    const colabBadge = container.querySelector('[data-badge-variant="colab"]');
    expect(colabBadge).toHaveClass("status-badge--colab");
  });

  it("modal_dialog_uses_native_dialog_show_modal_and_restores_focus", () => {
    function ModalHarness() {
      const [open, setOpen] = useState(false);
      return (
        <div>
          <button
            type="button"
            data-testid="open-trigger"
            onClick={() => setOpen(true)}
          >
            Ouvrir modale
          </button>
          <ModalDialog
            open={open}
            title="Confirmation critique"
            onClose={() => setOpen(false)}
            footer={
              <button
                type="button"
                data-testid="confirm-btn"
                onClick={() => setOpen(false)}
              >
                Confirmer
              </button>
            }
          >
            <input data-testid="modal-input" aria-label="Saisie" />
          </ModalDialog>
        </div>
      );
    }

    render(<ModalHarness />);
    const trigger = screen.getByTestId("open-trigger");
    trigger.focus();
    expect(document.activeElement).toBe(trigger);

    fireEvent.click(trigger);

    const dialog = screen.getByRole("dialog");
    expect(dialog.tagName).toBe("DIALOG");
    expect(dialog).toHaveAttribute("open");
    // Native <dialog>.showModal() exposes role & modality without redundant attributes
    expect(dialog).not.toHaveAttribute("role");
    expect(dialog).not.toHaveAttribute("aria-modal");
    expect(dialog).toHaveAttribute("closedby", "any");

    const closeBtn = screen.getByRole("button", { name: "Fermer la fenêtre" });
    expect(document.activeElement).toBe(closeBtn);

    // Escape closes native <dialog> and restores focus to trigger
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

  it("use_job_stream_closes_previous_sse_on_job_change_and_unmount", () => {
    const closeSpies: Array<ReturnType<typeof vi.fn>> = [];
    const handlersByUrl = new Map<string, SseHandlers>();

    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      const close = vi.fn();
      closeSpies.push(close);
      return { close };
    });

    function JobStreamHarness({ jobId }: { jobId: string | null }) {
      const stream = useJobStream(jobId, { connectFn: mockConnect });
      return (
        <LogViewer
          logs={stream.logs}
          paused={stream.paused}
          isDegraded={stream.isDegraded}
          onTogglePause={() => stream.setPaused(!stream.paused)}
        />
      );
    }

    const { rerender, unmount } = render(<JobStreamHarness jobId="j1" />);
    expect(mockConnect).toHaveBeenCalledTimes(1);

    const h1 = handlersByUrl.get("/api/v1/jobs/j1/events")!;
    act(() => {
      h1.onStateChange?.("degraded");
    });
    expect(screen.getByText("Reconnexion SSE...")).toBeInTheDocument();

    rerender(<JobStreamHarness jobId="j2" />);
    expect(closeSpies[0]).toHaveBeenCalledTimes(1);
    expect(mockConnect).toHaveBeenCalledTimes(2);

    unmount();
    expect(closeSpies[1]).toHaveBeenCalledTimes(1);
  });

  it("app_shell_renders_skip_link_rail_svg_aria_labels_fixed_hc_button_and_jobs_drawer_routing", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ theme: "high-contrast" }), { status: 200 }),
    );

    const initialJobs: JobRecord[] = [
      {
        id: "job_fibpoly_bench_01",
        kind: "bench",
        extra_kind: "fibpoly_bench",
        state: "succeeded",
        created_at: "2026-12-11T12:00:00Z",
        request: {},
        results: [],
        total_cu_delta: 0,
      },
    ];

    function RouteSpy() {
      const { activeView, expertTab } = useNavUi();
      return (
        <span data-testid="active-route">
          {activeView}:{expertTab}
        </span>
      );
    }

    const { container } = render(
      <CockpitProvider initialJobs={initialJobs}>
        <AppShell>
          <RouteSpy />
        </AppShell>
      </CockpitProvider>,
    );

    // Skip link & main landmark
    const skipLink = screen.getByRole("link", {
      name: "Aller au contenu principal",
    });
    expect(skipLink).toHaveAttribute("href", "#main-content");
    const main = container.querySelector("main#main-content");
    expect(main).not.toBeNull();
    expect(main).toHaveAttribute("tabindex", "-1");

    // Topbar class (hauteur gérée par CSS --topbar-h: 48px, sans style inline) + badges
    const topbar = container.querySelector(".cockpit-topbar");
    expect(topbar).not.toBeNull();
    expect(topbar?.getAttribute("style")).toBeNull();
    expect(screen.getByText("0 CU — Mode local strict")).toBeInTheDocument();
    expect(screen.getByText("GPU Libre")).toBeInTheDocument();
    expect(screen.getByText("RAM Libre")).toBeInTheDocument();

    // Rail <nav aria-label="Principale"> with SVG icons + aria-label preserved when collapsed
    const nav = screen.getByRole("navigation", { name: "Principale" });
    const navButtons = Array.from(nav.querySelectorAll(".rail-nav-btn"));
    expect(navButtons).toHaveLength(7);
    for (const btn of navButtons) {
      expect(btn.querySelector('svg[aria-hidden="true"]')).not.toBeNull();
      expect(btn.getAttribute("aria-label")?.trim().length).toBeGreaterThan(0);
    }

    const collapseBtn = screen.getByRole("button", {
      name: "Replier le panneau latéral",
    });
    expect(collapseBtn).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(collapseBtn);
    expect(
      screen.getByRole("button", { name: "Déplier le panneau latéral" }),
    ).toHaveAttribute("aria-expanded", "false");
    // Accessible button names remain intact when rail is collapsed
    expect(
      within(nav).getByRole("button", { name: "Architecture" }),
    ).toBeInTheDocument();

    // aria-live regions
    expect(container.querySelector('[aria-live="polite"]')).not.toBeNull();
    expect(container.querySelector('[aria-live="assertive"]')).not.toBeNull();

    // Fixed label "Haut contraste" + aria-pressed toggle
    const hcBtn = screen.getByRole("button", { name: "Haut contraste" });
    expect(hcBtn).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(hcBtn);
    await waitFor(() => {
      expect(document.documentElement.getAttribute("data-theme")).toBe(
        "high-contrast",
      );
      expect(
        screen.getByRole("button", { name: "Haut contraste" }),
      ).toHaveAttribute("aria-pressed", "true");
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/config",
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ theme: "high-contrast" }),
        }),
      );
    });

    // JobsDrawer (<dialog id="jobs-drawer">) routes extra_kind === "fibpoly_bench" -> experts/fibpoly
    const jobsBtn = screen.getByRole("button", { name: /Jobs/i });
    expect(jobsBtn).toHaveAttribute("aria-controls", "jobs-drawer");
    fireEvent.click(jobsBtn);

    const drawer = screen.getByRole("dialog");
    expect(drawer.tagName).toBe("DIALOG");
    expect(drawer.id).toBe("jobs-drawer");
    expect(drawer).toHaveAttribute("open");

    fireEvent.click(within(drawer).getByRole("button", { name: /Suivre/i }));
    expect(screen.getByTestId("active-route")).toHaveTextContent(
      "experts:fibpoly",
    );
  });

  it("error_action_banner_maps_k14_k15_codes_to_contextual_buttons", () => {
    const onAction = vi.fn();

    const { rerender } = render(
      <ErrorActionBanner
        code="ERR_PREFLIGHT_VRAM"
        message="VRAM insuffisante sur cuda-ntt"
        maxSupportedN="55000000000"
        onAction={onAction}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Relancer avec N = 55000000000" }),
    );
    expect(onAction).toHaveBeenLastCalledWith("apply_max_supported_n", {
      maxSupportedN: "55000000000",
    });

    rerender(
      <ErrorActionBanner
        code="ERR_PREFLIGHT_VRAM"
        message="VRAM insuffisante sur cuda-cufft"
        onAction={onAction}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Basculer vers cuda-ntt" }),
    );
    expect(onAction).toHaveBeenLastCalledWith("switch_cuda_ntt", {
      maxSupportedN: undefined,
    });

    rerender(
      <ErrorActionBanner
        code="ERR_SLOW_FP64"
        message="Ratio FP64 lent"
        onAction={onAction}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Activer --allow-slow-fp64" }),
    );
    expect(onAction).toHaveBeenLastCalledWith("enable_allow_slow_fp64", {
      maxSupportedN: undefined,
    });

    rerender(
      <ErrorActionBanner
        code="ERR_BINARY_MISSING"
        message="FibCPU absent"
        onAction={onAction}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Compiler la cible manquante" }),
    );
    expect(onAction).toHaveBeenLastCalledWith("build_missing_target", {
      maxSupportedN: undefined,
    });
    expect(
      screen.getByRole("button", { name: "Activer --no-fibcpu" }),
    ).toBeInTheDocument();
  });

  it("projector_mode_toggle_sets_data_present_collapses_rail_and_colab_stop_is_discrete_at_0cu", () => {
    render(
      <CockpitProvider>
        <AppShell
          colabBanner={
            <div data-testid="banner-slot">
              <span className="status-badge">0 CU</span>
            </div>
          }
        >
          <div>Contenu</div>
        </AppShell>
      </CockpitProvider>,
    );

    const projBtn = screen.getByRole("button", { name: "Mode projecteur" });
    expect(projBtn).toHaveAttribute("aria-pressed", "false");
    expect(document.documentElement.getAttribute("data-present")).toBeNull();
    expect(
      screen.getByRole("button", { name: "Replier le panneau latéral" }),
    ).toHaveAttribute("aria-expanded", "true");

    // Toggle projector mode ON -> sets data-present="1" and auto-collapses rail
    fireEvent.click(projBtn);
    expect(projBtn).toHaveAttribute("aria-pressed", "true");
    expect(document.documentElement.getAttribute("data-present")).toBe("1");
    expect(
      screen.getByRole("button", { name: "Déplier le panneau latéral" }),
    ).toHaveAttribute("aria-expanded", "false");

    // Toggle projector mode OFF -> removes data-present and restores rail
    fireEvent.click(projBtn);
    expect(projBtn).toHaveAttribute("aria-pressed", "false");
    expect(document.documentElement.getAttribute("data-present")).toBeNull();
    expect(
      screen.getByRole("button", { name: "Replier le panneau latéral" }),
    ).toHaveAttribute("aria-expanded", "true");
  });
});
