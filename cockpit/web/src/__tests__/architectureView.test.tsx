import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider } from "../hooks/useCockpitState";
import { useNavUi } from "../hooks/useNavUi";
import type { ArchitectureDocsResponse } from "../types/api";
import { ArchitectureView } from "../views/ArchitectureView";

const SAMPLE_DOCS_RESPONSE: ArchitectureDocsResponse = {
  available: true,
  base_url: "/architecture-docs/",
  portal_url: "/architecture-docs/index.html",
  manifest: {
    schemaVersion: 1,
    title: "Atlas d'architecture — Fibonacci",
    revision: "ba8c7a0b1c71d39eae53f7899c804af9fe623cb7",
    generatedAt: "2026-12-10",
    portalEntry: "index.html",
    summary: {
      diagramsCount: 5,
      diagnosticsCount: 5,
      verifiedCitations: 188,
      analyzedFiles: 142,
      errors: 0,
      cycles: 0,
    },
    diagrams: [
      {
        id: "architecture",
        type: "architecture",
        title: "Vue globale du monorepo",
        description:
          "Architecture globale 0 CU et liens drilldown vers les sous-vues.",
        file: "artifacts/fibonacci-architecture.html",
        citations: 21,
        highlights: ["Zones 0 CU / 127.0.0.1 / WSL2", "11 drilldowns"],
      },
      {
        id: "tree",
        type: "tree",
        title: "Carte du monorepo",
        description: "Arborescence repliable des 5 modules autonomes.",
        file: "artifacts/fibonacci-repo-tree.html",
        citations: 80,
        highlights: ["42 nœuds", "4 vues guidées"],
      },
      {
        id: "sequence",
        type: "sequence",
        title: "Protocole FibGPU",
        description: "Flux local 0 CU et double opt-in Colab JSONL v2.",
        file: "artifacts/fibgpu-protocol-sequence.html",
        citations: 18,
      },
      {
        id: "lifecycle",
        type: "lifecycle",
        title: "Cycle de vie Web Cockpit",
        description: "Machine canonique à 11 états et 5 verrous ordonnés.",
        file: "artifacts/cockpit-job-lifecycle.html",
        citations: 33,
      },
      {
        id: "dataflow",
        type: "dataflow",
        title: "FIBC v1, sci O(1) et parité",
        description: "Pipeline streaming O(1) RAM et oracle 8 premiers.",
        file: "artifacts/fibc-parity-dataflow.html",
        citations: 36,
      },
    ],
    diagnostics: [
      {
        id: "root-ts",
        scope: "cockpit/web",
        language: "TypeScript",
        title: "Analyse TypeScript — Web Cockpit",
        description: "Couplage des composants React et hooks SSE.",
        file: "artifacts/analysis-root-ts.html",
        analyzedFiles: 38,
        modules: 14,
        edges: 44,
        findings: { total: 2, error: 0, warning: 0, info: 2 },
        topLead: "Aucun cycle détecté",
      },
      {
        id: "cockpit-go",
        scope: "cockpit",
        language: "Go",
        title: "Analyse Go — Backend Cockpit",
        description: "Vérification des frontières internal/ et sécurité.",
        file: "artifacts/analysis-cockpit-go.html",
        analyzedFiles: 40,
        modules: 16,
        edges: 31,
        findings: { total: 1, error: 0, warning: 1, info: 0 },
      },
      {
        id: "fibcpu-go",
        scope: "FibCPU",
        language: "Go",
        title: "Analyse Go — FibCPU",
        description: "Dépendances entre paquets de calcul et calibration.",
        file: "artifacts/analysis-fibcpu-go.html",
        analyzedFiles: 32,
        modules: 23,
        edges: 48,
        findings: { total: 0, error: 0, warning: 0, info: 0 },
      },
      {
        id: "fibgpu-go",
        scope: "FibGPU",
        language: "Go",
        title: "Analyse Go — FibGPU",
        description: "Orchestrateur local et garde Colab.",
        file: "artifacts/analysis-fibgpu-go.html",
        analyzedFiles: 18,
        modules: 9,
        edges: 9,
        findings: { total: 0, error: 0, warning: 0, info: 0 },
      },
      {
        id: "tests-go",
        scope: "tests",
        language: "Go",
        title: "Analyse Go — Suite de parité",
        description: "Harnais 0 CU et streaming FIBC.",
        file: "artifacts/analysis-tests-go.html",
        analyzedFiles: 14,
        modules: 4,
        edges: 6,
        findings: { total: 0, error: 0, warning: 0, info: 0 },
      },
    ],
    sadDocuments: [
      {
        id: "sad-md",
        title: "SAD détaillé",
        path: "../SAD-architecture-detaillee.md",
        kind: "markdown",
      },
    ],
  },
};

function setMetaToken(token: string) {
  document.head.innerHTML = "";
  const meta = document.createElement("meta");
  meta.name = "cockpit-token";
  meta.content = token;
  document.head.appendChild(meta);
}

describe("ArchitectureView: integrated Archify documentation portal & theme/drilldown bridge", () => {
  beforeEach(() => {
    setMetaToken("test_cockpit_token_arch");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    document.head.innerHTML = "";
    document.documentElement.removeAttribute("data-theme");
  });

  it("loads_manifest_with_token_and_switches_modes_pills_and_fullscreen", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify(SAMPLE_DOCS_RESPONSE), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );

    render(
      <CockpitProvider initialView="architecture">
        <ArchitectureView />
      </CockpitProvider>,
    );

    expect(screen.getByTestId("arch-loading")).toBeInTheDocument();

    await waitFor(() => {
      expect(
        screen.getByRole("heading", {
          name: "Atlas d'architecture — Fibonacci",
        }),
      ).toBeInTheDocument();
    });

    // Verified auth header via cockpitApi.getArchitectureDocs()
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0]!;
    expect(String(url)).toBe("/api/v1/docs/architecture");
    expect(new Headers(init?.headers).get("X-Cockpit-Token")).toBe(
      "test_cockpit_token_arch",
    );

    // KPI badges
    expect(screen.getByText("5 diagrammes")).toBeInTheDocument();
    expect(screen.getByText("5 diagnostics")).toBeInTheDocument();
    expect(screen.getByText("188 citations vérifiées")).toBeInTheDocument();
    expect(screen.getByText("0 erreur · 0 cycle")).toBeInTheDocument();

    // Default portal iframe (allowFullScreen + clipboard-write) & new-tab link
    const iframe = screen.getByTitle(
      "Atlas d'architecture — Fibonacci",
    ) as HTMLIFrameElement;
    expect(iframe.getAttribute("src")).toBe(
      "/architecture-docs/index.html?embed=1&theme=dark",
    );
    expect(iframe.hasAttribute("allowfullscreen")).toBe(true);
    expect(iframe.getAttribute("allow")).toBe("fullscreen; clipboard-write");

    const newTabLink = screen.getByRole("link", {
      name: "Ouvrir dans un nouvel onglet",
    });
    expect(newTabLink).toHaveAttribute("href", "/architecture-docs/index.html");
    expect(newTabLink).toHaveAttribute("target", "_blank");
    expect(newTabLink).toHaveAttribute("rel", "noopener noreferrer");

    // Switch to Diagrammes Archify mode -> 5 pills + metadata + artifact iframe with present=1
    fireEvent.click(
      screen.getByRole("tab", { name: "Diagrammes Archify (5)" }),
    );
    expect(
      screen.getByRole("tablist", { name: "Diagrammes Archify" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Zones 0 CU / 127.0.0.1 / WSL2"),
    ).toBeInTheDocument();
    expect(
      screen
        .getByTitle("Diagramme Archify — Vue globale du monorepo")
        .getAttribute("src"),
    ).toBe(
      "/architecture-docs/artifacts/fibonacci-architecture.html?theme=dark&contrast=normal&present=1",
    );

    // Select second diagram pill
    fireEvent.click(screen.getByRole("tab", { name: /Carte du monorepo/i }));
    expect(
      screen
        .getByTitle("Diagramme Archify — Carte du monorepo")
        .getAttribute("src"),
    ).toBe(
      "/architecture-docs/artifacts/fibonacci-repo-tree.html?theme=dark&contrast=normal&present=1",
    );
    expect(screen.getByText("42 nœuds")).toBeInTheDocument();
    expect(newTabLink).toHaveAttribute(
      "href",
      "/architecture-docs/artifacts/fibonacci-repo-tree.html",
    );

    // Switch to Diagnostics Code Analysis mode -> root-ts gets present=1, Go standalone does not
    fireEvent.click(
      screen.getByRole("tab", { name: "Diagnostics Code Analysis (5)" }),
    );
    expect(
      screen.getByRole("tablist", { name: "Diagnostics Code Analysis" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getByTitle(
          "Diagnostic Code Analysis — Analyse TypeScript — Web Cockpit",
        )
        .getAttribute("src"),
    ).toBe(
      "/architecture-docs/artifacts/analysis-root-ts.html?theme=dark&contrast=normal&present=1",
    );
    expect(screen.getByText(/Aucun cycle détecté/)).toBeInTheDocument();
    expect(screen.getByText("0 err. · 0 avert. · 2 info")).toBeInTheDocument();

    // Select cockpit-go diagnostic -> NO present=1 and NO embed=1
    fireEvent.click(screen.getByRole("tab", { name: /cockpit\s*Go/i }));
    expect(
      screen
        .getByTitle("Diagnostic Code Analysis — Analyse Go — Backend Cockpit")
        .getAttribute("src"),
    ).toBe(
      "/architecture-docs/artifacts/analysis-cockpit-go.html?theme=dark&contrast=normal",
    );

    // Toggle fullscreen: fixed label "Plein écran" + aria-pressed, exit with Escape
    const fullscreenBtn = screen.getByRole("button", { name: "Plein écran" });
    expect(fullscreenBtn).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(fullscreenBtn);
    expect(screen.getByTestId("architecture-view")).toHaveClass(
      "arch-view--fullscreen",
    );
    expect(
      screen.getByRole("button", { name: "Plein écran" }),
    ).toHaveAttribute("aria-pressed", "true");

    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.getByTestId("architecture-view")).not.toHaveClass(
      "arch-view--fullscreen",
    );
    expect(
      screen.getByRole("button", { name: "Plein écran" }),
    ).toHaveAttribute("aria-pressed", "false");
  });

  it("syncs_theme_via_same_origin_postmessage_without_reloading_iframe", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url === "/api/v1/docs/architecture") {
        return Promise.resolve(
          new Response(JSON.stringify(SAMPLE_DOCS_RESPONSE), { status: 200 }),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    function ThemeToggleButton() {
      const { toggleTheme } = useNavUi();
      return (
        <button type="button" onClick={() => void toggleTheme()}>
          ToggleTheme
        </button>
      );
    }

    render(
      <CockpitProvider initialView="architecture">
        <ThemeToggleButton />
        <ArchitectureView />
      </CockpitProvider>,
    );

    const iframe = (await screen.findByTitle(
      "Atlas d'architecture — Fibonacci",
    )) as HTMLIFrameElement;
    const initialSrc = iframe.getAttribute("src");
    expect(initialSrc).toBe("/architecture-docs/index.html?embed=1&theme=dark");

    const postMessageSpy = vi.fn();
    Object.defineProperty(iframe, "contentWindow", {
      configurable: true,
      value: {
        postMessage: postMessageSpy,
        location: { pathname: "/architecture-docs/index.html" },
      },
    });

    // Toggle theme -> sends same-origin fibonacci:theme-sync WITHOUT changing iframe src
    fireEvent.click(screen.getByRole("button", { name: "ToggleTheme" }));

    await waitFor(() => {
      expect(postMessageSpy).toHaveBeenCalledWith(
        {
          type: "fibonacci:theme-sync",
          version: 1,
          theme: "high-contrast",
          contrast: "high",
        },
        window.location.origin,
      );
    });
    expect(iframe.getAttribute("src")).toBe(initialSrc);

    // Switching to Diagrammes in HC mode appends contrast=high&present=1 and posts present: true on load
    fireEvent.click(
      screen.getByRole("tab", { name: "Diagrammes Archify (5)" }),
    );
    const diagIframe = screen.getByTitle(
      "Diagramme Archify — Vue globale du monorepo",
    ) as HTMLIFrameElement;
    expect(diagIframe.getAttribute("src")).toBe(
      "/architecture-docs/artifacts/fibonacci-architecture.html?theme=dark&contrast=high&present=1",
    );

    postMessageSpy.mockClear();
    fireEvent.load(diagIframe);
    expect(postMessageSpy).toHaveBeenCalledWith(
      {
        type: "fibonacci:theme-sync",
        version: 1,
        theme: "high-contrast",
        contrast: "high",
        present: true,
      },
      window.location.origin,
    );
  });

  it("resyncs_drilldown_on_iframe_load_without_resetting_iframe_src", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(JSON.stringify(SAMPLE_DOCS_RESPONSE), { status: 200 }),
    );

    render(
      <CockpitProvider initialView="architecture">
        <ArchitectureView />
      </CockpitProvider>,
    );

    await screen.findByTitle("Atlas d'architecture — Fibonacci");
    fireEvent.click(
      screen.getByRole("tab", { name: "Diagrammes Archify (5)" }),
    );

    const iframe = screen.getByTitle(
      "Diagramme Archify — Vue globale du monorepo",
    ) as HTMLIFrameElement;
    const srcBeforeDrilldown = iframe.getAttribute("src");
    const postMessageSpy = vi.fn();

    Object.defineProperty(iframe, "contentWindow", {
      configurable: true,
      value: {
        postMessage: postMessageSpy,
        location: {
          pathname: "/architecture-docs/artifacts/cockpit-job-lifecycle.html",
        },
      },
    });

    fireEvent.load(iframe);

    await waitFor(() => {
      expect(
        screen.getByRole("tab", { name: /Cycle de vie Web Cockpit/i }),
      ).toHaveAttribute("aria-selected", "true");
    });

    expect(
      screen.getByText(/Machine canonique à 11 états/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Ouvrir dans un nouvel onglet" }),
    ).toHaveAttribute(
      "href",
      "/architecture-docs/artifacts/cockpit-job-lifecycle.html",
    );
    // Iframe src stays untouched so the drilldown document does not double-reload
    expect(iframe.getAttribute("src")).toBe(srcBeforeDrilldown);
    expect(postMessageSpy).toHaveBeenCalledWith(
      {
        type: "fibonacci:theme-sync",
        version: 1,
        theme: "dark",
        contrast: "normal",
        present: true,
      },
      window.location.origin,
    );
  });

  it("renders_unavailable_state_cleanly_when_portal_is_absent", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          available: false,
          base_url: "/architecture-docs/",
          portal_url: "/architecture-docs/index.html",
          manifest: null,
        } satisfies ArchitectureDocsResponse),
        { status: 200 },
      ),
    );

    render(
      <CockpitProvider initialView="architecture">
        <ArchitectureView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("arch-unavailable")).toBeInTheDocument();
    });
    expect(document.querySelector("iframe")).toBeNull();
  });

  it("renders_error_banner_and_allows_retry_on_api_failure", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: {
              code: "ERR_FORBIDDEN",
              message: "Jeton manquant",
            },
          }),
          { status: 403 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(SAMPLE_DOCS_RESPONSE), { status: 200 }),
      );

    render(
      <CockpitProvider initialView="architecture">
        <ArchitectureView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByRole("alert")).toHaveTextContent("Jeton manquant");
    });

    fireEvent.click(screen.getByRole("button", { name: "Réessayer" }));

    await waitFor(() => {
      expect(screen.getByText("5 diagrammes")).toBeInTheDocument();
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
});
