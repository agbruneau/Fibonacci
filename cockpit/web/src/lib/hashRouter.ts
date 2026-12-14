import type { ViewId } from "../hooks/useKeyboardShortcuts";

export type ExpertTabId =
  | "fibcpu"
  | "fibgpu-local"
  | "fibgpu-colab"
  | "fibpoly"
  | "fibcpugpu";
export type ConformanceTabId = "suites" | "identities" | "sci" | "fibc";
export type ArchitectureMode = "portal" | "diagrams" | "diagnostics";

export interface ArchitectureRoute {
  mode: ArchitectureMode;
  itemId?: string;
}

export interface ParsedRoute {
  view: ViewId;
  expertTab?: ExpertTabId;
  conformanceTab?: ConformanceTabId;
  architecture?: ArchitectureRoute;
}

const VALID_EXPERT_TABS: ReadonlySet<string> = new Set<ExpertTabId>([
  "fibcpu",
  "fibgpu-local",
  "fibgpu-colab",
  "fibpoly",
  "fibcpugpu",
]);

const VALID_CONFORMANCE_TABS: ReadonlySet<string> = new Set<ConformanceTabId>([
  "suites",
  "identities",
  "sci",
  "fibc",
]);

export function hasExplicitHash(hash: string): boolean {
  return hash.replace(/^#\/?/, "").trim().length > 0;
}

export function parseCockpitHash(hash: string): ParsedRoute {
  const cleaned = hash.replace(/^#\/?/, "").trim();
  if (!cleaned) {
    return { view: "dashboard" };
  }

  const segments = cleaned
    .split("/")
    .map((s) => {
      try {
        return decodeURIComponent(s.trim());
      } catch {
        return s.trim();
      }
    })
    .filter((s) => s.length > 0);

  const head = segments[0]?.toLowerCase() ?? "";
  const second = segments[1] ?? "";
  const third = segments[2] ?? "";

  switch (head) {
    case "dashboard":
      return { view: "dashboard" };
    case "studio":
      return { view: "studio" };
    case "experts": {
      const tab = VALID_EXPERT_TABS.has(second)
        ? (second as ExpertTabId)
        : "fibcpu";
      return { view: "experts", expertTab: tab };
    }
    case "benchmarks":
      return { view: "benchmarks" };
    case "conformance": {
      const tab = VALID_CONFORMANCE_TABS.has(second)
        ? (second as ConformanceTabId)
        : "suites";
      return { view: "conformance", conformanceTab: tab };
    }
    case "history":
      return { view: "history" };
    case "architecture": {
      if (second === "diagrams") {
        return {
          view: "architecture",
          architecture: {
            mode: "diagrams",
            ...(third ? { itemId: third } : {}),
          },
        };
      }
      if (second === "diagnostics") {
        return {
          view: "architecture",
          architecture: {
            mode: "diagnostics",
            ...(third ? { itemId: third } : {}),
          },
        };
      }
      return {
        view: "architecture",
        architecture: { mode: "portal" },
      };
    }
    default:
      return { view: "dashboard" };
  }
}

export function formatCockpitHash(route: ParsedRoute): string {
  switch (route.view) {
    case "dashboard":
      return "#dashboard";
    case "studio":
      return "#studio";
    case "experts":
      return `#experts/${route.expertTab ?? "fibcpu"}`;
    case "benchmarks":
      return "#benchmarks";
    case "conformance":
      return `#conformance/${route.conformanceTab ?? "suites"}`;
    case "history":
      return "#history";
    case "architecture": {
      const mode = route.architecture?.mode ?? "portal";
      const itemId = route.architecture?.itemId;
      if ((mode === "diagrams" || mode === "diagnostics") && itemId) {
        return `#architecture/${mode}/${encodeURIComponent(itemId)}`;
      }
      return `#architecture/${mode}`;
    }
  }
}

const EXPERT_TAB_TITLES: Record<ExpertTabId, string> = {
  fibcpu: "FibCPU",
  "fibgpu-local": "FibGPU Local",
  "fibgpu-colab": "FibGPU Colab",
  fibpoly: "FibPolyglotte",
  fibcpugpu: "FibCPUGPU",
};

const CONFORMANCE_TAB_TITLES: Record<ConformanceTabId, string> = {
  suites: "Suites",
  identities: "Identités",
  sci: "Labo sci O(1)",
  fibc: "Inspecteur .fibc",
};

export function titleForRoute(route: ParsedRoute): string {
  const suffix = "Fibonacci Cockpit";
  switch (route.view) {
    case "dashboard":
      return `Tableau de bord — ${suffix}`;
    case "studio":
      return `Studio — ${suffix}`;
    case "experts":
      return `Experts · ${EXPERT_TAB_TITLES[route.expertTab ?? "fibcpu"]} — ${suffix}`;
    case "benchmarks":
      return `Benchmarks — ${suffix}`;
    case "conformance":
      return `Conformité · ${CONFORMANCE_TAB_TITLES[route.conformanceTab ?? "suites"]} — ${suffix}`;
    case "history":
      return `Historique — ${suffix}`;
    case "architecture": {
      const mode = route.architecture?.mode ?? "portal";
      if (mode === "diagrams") {
        return `Architecture · Diagrammes — ${suffix}`;
      }
      if (mode === "diagnostics") {
        return `Architecture · Diagnostics — ${suffix}`;
      }
      return `Architecture — ${suffix}`;
    }
  }
}
