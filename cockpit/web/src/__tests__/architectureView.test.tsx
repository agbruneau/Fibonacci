import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider } from "../hooks/useCockpitState";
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
        description: "Architecture globale 0 CU et liens drilldown vers les sous-vues.",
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

describe("ArchitectureView: integrated Archify documentation portal", () => {
  beforeEach(() => {
    setMetaToken("test_cockpit_token_arch");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    document.head.innerHTML = "";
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

    // Default portal iframe & new-tab link
    const iframe = screen.getByTitle(
      "Atlas d'architecture — Fibonacci",
    ) as HTMLIFrameElement;
    expect(iframe.getAttribute("src")).toBe(
      "/architecture-docs/index.html?embed=1&theme=dark",
    );

    const newTabLink = screen.getByRole("link", {
      name: "Ouvrir dans un nouvel onglet",
    });
    expect(newTabLink).toHaveAttribute("href", "/architecture-docs/index.html");
    expect(newTabLink).toHaveAttribute("target", "_blank");
    expect(newTabLink).toHaveAttribute("rel", "noopener noreferrer");

    // Switch to Diagrammes Archify mode -> 5 pills + metadata + artifact iframe
    fireEvent.click(
      screen.getByRole("tab", { name: "Diagrammes Archify (5)" }),
    );
    expect(
      screen.getByRole("tablist", { name: "Diagrammes Archify" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Zones 0 CU / 127.0.0.1 / WSL2")).toBeInTheDocument();
    expect(
      screen
        .getByTitle("Diagramme Archify — Vue globale du monorepo")
        .getAttribute("src"),
    ).toBe("/architecture-docs/artifacts/fibonacci-architecture.html");

    // Select second diagram pill
    fireEvent.click(screen.getByRole("tab", { name: /Carte du monorepo/i }));
    expect(
      screen
        .getByTitle("Diagramme Archify — Carte du monorepo")
        .getAttribute("src"),
    ).toBe("/architecture-docs/artifacts/fibonacci-repo-tree.html");
    expect(screen.getByText("42 nœuds")).toBeInTheDocument();
    expect(newTabLink).toHaveAttribute(
      "href",
      "/architecture-docs/artifacts/fibonacci-repo-tree.html",
    );

    // Switch to Diagnostics Code Analysis mode -> 5 pills + metrics + findings
    fireEvent.click(
      screen.getByRole("tab", { name: "Diagnostics Code Analysis (5)" }),
    );
    expect(
      screen.getByRole("tablist", { name: "Diagnostics Code Analysis" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getByTitle("Diagnostic Code Analysis — Analyse TypeScript — Web Cockpit")
        .getAttribute("src"),
    ).toBe("/architecture-docs/artifacts/analysis-root-ts.html");
    expect(screen.getByText(/Aucun cycle détecté/)).toBeInTheDocument();
    expect(screen.getByText("0 err. · 0 avert. · 2 info")).toBeInTheDocument();

    // Select cockpit-go diagnostic
    fireEvent.click(screen.getByRole("tab", { name: /cockpit\s*Go/i }));
    expect(
      screen
        .getByTitle("Diagnostic Code Analysis — Analyse Go — Backend Cockpit")
        .getAttribute("src"),
    ).toBe("/architecture-docs/artifacts/analysis-cockpit-go.html");

    // Toggle fullscreen and exit with Escape
    const fullscreenBtn = screen.getByRole("button", { name: "Plein écran" });
    fireEvent.click(fullscreenBtn);
    expect(screen.getByTestId("architecture-view")).toHaveClass(
      "arch-view--fullscreen",
    );
    expect(
      screen.getByRole("button", { name: "Quitter le plein écran" }),
    ).toHaveAttribute("aria-pressed", "true");

    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.getByTestId("architecture-view")).not.toHaveClass(
      "arch-view--fullscreen",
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
