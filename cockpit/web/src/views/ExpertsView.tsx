import { useEffect } from "react";
import {
  useCockpitState,
  type ExpertTabId,
} from "../hooks/useCockpitState";
import { FibCpuExpertView } from "./FibCpuExpertView";
import { FibGpuColabView } from "./FibGpuColabView";
import { FibGpuLocalView } from "./FibGpuLocalView";
import { FibPolyExpertView } from "./FibPolyExpertView";

export type { ExpertTabId };

export interface ExpertsViewProps {
  initialTab?: ExpertTabId;
}

const TABS: Array<{ id: ExpertTabId; label: string }> = [
  { id: "fibcpu", label: "FibCPU" },
  { id: "fibgpu-local", label: "FibGPU Local (0 CU)" },
  { id: "fibgpu-colab", label: "FibGPU Colab (Opt-in)" },
  { id: "fibpoly", label: "FibPolyglotte" },
];

export function ExpertsView({ initialTab }: ExpertsViewProps) {
  const { expertTab, setExpertTab } = useCockpitState();

  useEffect(() => {
    if (initialTab !== undefined) {
      setExpertTab(initialTab);
    }
  }, [initialTab, setExpertTab]);

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h1 className="view-title">Panneaux Experts par module</h1>
          <p className="view-subtitle">
            Accès complet aux options CLI vérifiées de FibCPU, FibGPU (local 0 CU &amp; Colab opt-in) et FibPolyglotte
          </p>
        </div>
      </div>

      <div className="row" role="tablist" aria-label="Onglets experts">
        {TABS.map((tab) => (
          <button
            key={tab.id}
            type="button"
            role="tab"
            aria-selected={expertTab === tab.id}
            className={`btn${expertTab === tab.id ? " btn--primary" : ""}`}
            onClick={() => setExpertTab(tab.id)}
          >
            {tab.label}
          </button>
        ))}
      </div>

      <div role="tabpanel">
        {expertTab === "fibcpu" && <FibCpuExpertView />}
        {expertTab === "fibgpu-local" && <FibGpuLocalView />}
        {expertTab === "fibgpu-colab" && <FibGpuColabView />}
        {expertTab === "fibpoly" && <FibPolyExpertView />}
      </div>
    </div>
  );
}
