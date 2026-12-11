import { useId, useRef, type KeyboardEvent, type ReactNode } from "react";

export interface TabItem<T extends string> {
  id: T;
  label: string;
  badge?: ReactNode;
  controlsId?: string;
  disabled?: boolean;
}

export interface TabListProps<T extends string> {
  ariaLabel: string;
  tabs: readonly TabItem<T>[];
  activeId: T;
  onChange: (id: T) => void;
  idPrefix?: string;
  className?: string;
}

export function TabList<T extends string>({
  ariaLabel,
  tabs,
  activeId,
  onChange,
  idPrefix,
  className,
}: TabListProps<T>) {
  const autoPrefix = useId();
  const prefix = idPrefix ?? autoPrefix;
  const buttonRefs = useRef<Map<T, HTMLButtonElement | null>>(new Map());

  const enabledTabs = tabs.filter((t) => !t.disabled);

  const activateTab = (tab: TabItem<T> | undefined) => {
    if (!tab || tab.disabled) {
      return;
    }
    onChange(tab.id);
    buttonRefs.current.get(tab.id)?.focus();
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>, currentId: T) => {
    if (event.nativeEvent.isComposing || enabledTabs.length === 0) {
      return;
    }
    const idx = enabledTabs.findIndex((t) => t.id === currentId);
    if (idx === -1) {
      return;
    }

    if (event.key === "ArrowRight") {
      event.preventDefault();
      activateTab(enabledTabs[(idx + 1) % enabledTabs.length]);
    } else if (event.key === "ArrowLeft") {
      event.preventDefault();
      activateTab(
        enabledTabs[(idx - 1 + enabledTabs.length) % enabledTabs.length],
      );
    } else if (event.key === "Home") {
      event.preventDefault();
      activateTab(enabledTabs[0]);
    } else if (event.key === "End") {
      event.preventDefault();
      activateTab(enabledTabs[enabledTabs.length - 1]);
    }
  };

  return (
    <div
      role="tablist"
      aria-label={ariaLabel}
      className={`tablist${className ? ` ${className}` : ""}`}
    >
      {tabs.map((tab) => {
        const isActive = tab.id === activeId;
        return (
          <button
            key={tab.id}
            ref={(el) => {
              buttonRefs.current.set(tab.id, el);
            }}
            id={`${prefix}-tab-${tab.id}`}
            type="button"
            role="tab"
            className="tablist-tab"
            aria-selected={isActive}
            aria-controls={tab.controlsId}
            tabIndex={isActive ? 0 : -1}
            disabled={tab.disabled}
            onClick={() => onChange(tab.id)}
            onKeyDown={(e) => handleKeyDown(e, tab.id)}
          >
            <span>{tab.label}</span>
            {tab.badge}
          </button>
        );
      })}
    </div>
  );
}
