import { useState } from "react";
import { FibCpuExpertView } from "./FibCpuExpertView";
import { FibGpuColabView } from "./FibGpuColabView";
import { FibGpuLocalView } from "./FibGpuLocalView";
import { FibPolyExpertView } from "./FibPolyExpertView";

export type ExpertTabId = "fibcpu" | "fibgpu-local" | "fibgpu-colab" | "fibpoly";

export interface ExpertsViewProps {
  initialTab?: ExpertTabId;
}

const TABS: Array<{ id: ExpertTabId; label: string }> = [
  { id: "fibcpu", label: "FibCPU" },
  { id: "fibgpu-local", label: "FibGPU Local (0 CU)" },
  { id: "fibgpu-colab", label: "FibGPU Colab (Opt-in)" },
  { id: "fibpoly", label: "FibPolyglotte" },
];

export function ExpertsView({ initialTab = "fibcpu" }: ExpertsViewProps) {
  const [activeTab, setActiveTab] = useState<ExpertTabId>(initialTab);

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
            aria-selected={activeTab === tab.id}
            className={`btn${activeTab === tab.id ? " btn--primary" : ""}`}
            onClick={() => setActiveTab(tab.id)}
          >
            {tab.label}
          </button>
        ))}
      </div>

      <div role="tabpanel">
        {activeTab === "fibcpu" && <FibCpuExpertView />}
        {activeTab === "fibgpu-local" && <FibGpuLocalView />}
        {activeTab === "fibgpu-colab" && <FibGpuColabView />}
        {activeTab === "fibpoly" && <FibPolyExpertView />}
      </div>
    </div>
  );
}
