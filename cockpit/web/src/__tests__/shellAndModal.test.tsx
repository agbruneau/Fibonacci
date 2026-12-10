import { useState } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppShell } from "../components/AppShell";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { LogViewer } from "../components/LogViewer";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge, type BadgeVariant } from "../components/StatusBadge";
import { CockpitProvider } from "../hooks/useCockpitState";
import { useJobStream } from "../hooks/useJobStream";
import type { SseHandlers } from "../api/sse";

describe("Task 15: AppShell, StatusBadge, ModalDialog focus trap, useJobStream & ErrorActionBanner", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.documentElement.removeAttribute("data-theme");
  });

  it("status_badge_always_renders_icon_and_text_label", () => {
    const variants: BadgeVariant[] = [
      "ready",
      "stale",
      "missing",
      "unavailable",
      "verify_failed",
      "0cu",
      "binary_stale",
      "compute_ms_includes_io",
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
  });

  it("modal_dialog_enforces_keyboard_focus_trap_and_restores_focus", () => {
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
    expect(dialog).toHaveAttribute("aria-modal", "true");

    const closeBtn = screen.getByRole("button", { name: "Fermer la fenêtre" });
    const confirmBtn = screen.getByTestId("confirm-btn");

    // First focusable in modal received focus
    expect(document.activeElement).toBe(closeBtn);

    // Shift+Tab from first wraps to last
    fireEvent.keyDown(document, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(confirmBtn);

    // Tab from last wraps back to first
    fireEvent.keyDown(document, { key: "Tab" });
    expect(document.activeElement).toBe(closeBtn);

    // Escape closes modal and restores focus to trigger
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

    // Trigger degraded state on j1 -> displays amber SSE banner
    const h1 = handlersByUrl.get("/api/v1/jobs/j1/events")!;
    act(() => {
      h1.onStateChange?.("degraded");
    });
    expect(screen.getByText("Reconnexion SSE...")).toBeInTheDocument();

    // Switch jobId -> closes j1 exactly once and opens j2
    rerender(<JobStreamHarness jobId="j2" />);
    expect(closeSpies[0]).toHaveBeenCalledTimes(1);
    expect(mockConnect).toHaveBeenCalledTimes(2);

    // Unmount -> closes j2 exactly once
    unmount();
    expect(closeSpies[1]).toHaveBeenCalledTimes(1);
  });

  it("app_shell_renders_3_zones_locks_0cu_and_theme_toggle", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify({ theme: "high-contrast" }), { status: 200 }),
    );

    const { container } = render(
      <CockpitProvider>
        <AppShell>
          <div>Contenu principal</div>
        </AppShell>
      </CockpitProvider>,
    );

    // 48px topbar + 0 CU badge + locks
    const topbar = container.querySelector(".cockpit-topbar");
    expect(topbar).toHaveStyle({ height: "48px" });
    expect(screen.getByText("0 CU — Mode local strict")).toBeInTheDocument();
    expect(screen.getByText("GPU Libre")).toBeInTheDocument();
    expect(screen.getByText("RAM Libre")).toBeInTheDocument();

    // Collapsible 7-view rail with aria-expanded
    const nav = screen.getByRole("navigation", { name: "Navigation principale" });
    expect(nav.querySelectorAll(".rail-nav-btn")).toHaveLength(7);
    expect(
      screen.getByRole("button", { name: /Architecture/i }),
    ).toBeInTheDocument();
    const collapseBtn = screen.getByRole("button", {
      name: "Replier le panneau latéral",
    });
    expect(collapseBtn).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(collapseBtn);
    expect(
      screen.getByRole("button", { name: "Déplier le panneau latéral" }),
    ).toHaveAttribute("aria-expanded", "false");

    // aria-live regions
    expect(container.querySelector('[aria-live="polite"]')).not.toBeNull();
    expect(container.querySelector('[aria-live="assertive"]')).not.toBeNull();

    // High-contrast toggle sets data-theme and calls PUT /api/v1/config
    fireEvent.click(screen.getByRole("button", { name: "Haut contraste" }));
    await waitFor(() => {
      expect(document.documentElement.getAttribute("data-theme")).toBe(
        "high-contrast",
      );
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/config",
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ theme: "high-contrast" }),
        }),
      );
    });
  });

  it("error_action_banner_maps_k14_k15_codes_to_contextual_buttons", () => {
    const onAction = vi.fn();

    // K15 cuda-ntt OOM -> apply_max_supported_n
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

    // K15 cuda-cufft OOM (no max_supported_n) -> switch_cuda_ntt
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

    // ERR_SLOW_FP64 -> enable_allow_slow_fp64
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

    // K14 ERR_BINARY_MISSING -> build_missing_target + enable_no_fibcpu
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
});
