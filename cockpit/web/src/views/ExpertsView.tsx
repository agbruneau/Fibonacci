import { useEffect, useState } from "react";
import { TabList, type TabItem } from "../components/TabList";
import { useNavUi, type ExpertTabId } from "../hooks/useNavUi";
import { FibCpuExpertView } from "./FibCpuExpertView";
import { FibCpuGpuExpertView } from "./FibCpuGpuExpertView";
import { FibGpuColabView } from "./FibGpuColabView";
import { FibGpuLocalView } from "./FibGpuLocalView";
import { FibPolyExpertView } from "./FibPolyExpertView";

export type { ExpertTabId };

export interface ExpertsViewProps {
  initialTab?: ExpertTabId;
}

const TABS: readonly TabItem<ExpertTabId>[] = [
  { id: "fibcpu", label: "FibCPU", controlsId: "experts-panel-fibcpu" },
  {
    id: "fibgpu-local",
    label: "FibGPU Local (0 CU)",
    controlsId: "experts-panel-fibgpu-local",
  },
  {
    id: "fibgpu-colab",
    label: "FibGPU Colab (Opt-in)",
    controlsId: "experts-panel-fibgpu-colab",
  },
  {
    id: "fibcpugpu",
    label: "FibCPUGPU (C2-C5 · 0 CU)",
    controlsId: "experts-panel-fibcpugpu",
  },
  {
    id: "fibpoly",
    label: "FibPolyglotte",
    controlsId: "experts-panel-fibpoly",
  },
];

export function ExpertsView({ initialTab }: ExpertsViewProps) {
  const { expertTab, setExpertTab } = useNavUi();
  const [mountedTabs, setMountedTabs] = useState<ReadonlySet<ExpertTabId>>(
    () => new Set([initialTab ?? expertTab]),
  );

  useEffect(() => {
    if (initialTab !== undefined) {
      setExpertTab(initialTab);
    }
  }, [initialTab, setExpertTab]);

  useEffect(() => {
    setMountedTabs((prev) => {
      if (prev.has(expertTab)) {
        return prev;
      }
      const next = new Set(prev);
      next.add(expertTab);
      return next;
    });
  }, [expertTab]);

  const handleTabChange = (nextTab: ExpertTabId) => {
    setMountedTabs((prev) => {
      if (prev.has(nextTab)) {
        return prev;
      }
      const next = new Set(prev);
      next.add(nextTab);
      return next;
    });
    setExpertTab(nextTab);
  };

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <span className="bp-section-tag">SEC-03 // EXPERTS</span>
          <h1 className="view-title">Panneaux Experts par module</h1>
          <p className="view-subtitle">
            Accès complet aux options CLI vérifiées de FibCPU, FibGPU (local 0
            CU &amp; Colab opt-in), FibPolyglotte et FibCPUGPU
          </p>
        </div>
      </div>

      <TabList
        idPrefix="experts"
        ariaLabel="Onglets experts"
        tabs={TABS}
        activeId={expertTab}
        onChange={handleTabChange}
      />

      {TABS.map((tab) => {
        const isActive = expertTab === tab.id;
        const isMounted = mountedTabs.has(tab.id) || isActive;
        return (
          <div
            key={tab.id}
            id={tab.controlsId}
            role="tabpanel"
            aria-labelledby={`experts-tab-${tab.id}`}
            className="tabpanel"
            hidden={!isActive}
          >
            {isMounted && tab.id === "fibcpu" && <FibCpuExpertView />}
            {isMounted && tab.id === "fibgpu-local" && <FibGpuLocalView />}
            {isMounted && tab.id === "fibgpu-colab" && <FibGpuColabView />}
            {isMounted && tab.id === "fibcpugpu" && <FibCpuGpuExpertView />}
            {isMounted && tab.id === "fibpoly" && <FibPolyExpertView />}
          </div>
        );
      })}
    </div>
  );
}
