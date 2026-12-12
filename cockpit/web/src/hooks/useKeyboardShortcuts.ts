import { useEffect, useRef } from "react";
import type { CockpitView } from "../types/api";

export type ViewId = CockpitView;

export interface ShortcutHandlers {
  onNavigate?: (view: ViewId) => void;
  onToggleLogPause?: () => void;
  hasActiveLogViewer?: boolean;
  onSubmitActiveForm?: () => void;
  onToggleProjectorMode?: () => void;
  onEscape?: () => void;
  onOpenHelp?: () => void;
}

const GO_SEQUENCE_MAP: Record<string, ViewId> = {
  d: "dashboard",
  "1": "dashboard",
  s: "studio",
  "2": "studio",
  e: "experts",
  "3": "experts",
  b: "benchmarks",
  "4": "benchmarks",
  i: "conformance",
  "5": "conformance",
  h: "history",
  "6": "history",
  a: "architecture",
  "7": "architecture",
};

const INTERACTIVE_SELECTOR =
  "input, textarea, select, button, [contenteditable='true'], [contenteditable='']";

export function isInteractiveTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  if (target.isContentEditable) {
    return true;
  }
  return Boolean(target.closest(INTERACTIVE_SELECTOR));
}

export function useKeyboardShortcuts(handlers: ShortcutHandlers): void {
  const handlersRef = useRef(handlers);
  handlersRef.current = handlers;

  useEffect(() => {
    let awaitingGoKey = false;
    let goResetTimer: ReturnType<typeof setTimeout> | null = null;

    const resetGoSequence = () => {
      awaitingGoKey = false;
      if (goResetTimer !== null) {
        clearTimeout(goResetTimer);
        goResetTimer = null;
      }
    };

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.isComposing) {
        return;
      }

      if (event.key === "Escape") {
        resetGoSequence();
        handlersRef.current.onEscape?.();
        return;
      }

      if ((event.ctrlKey || event.metaKey) && event.key === "Enter") {
        resetGoSequence();
        if (handlersRef.current.onSubmitActiveForm) {
          event.preventDefault();
          handlersRef.current.onSubmitActiveForm();
        }
        return;
      }

      if (event.ctrlKey || event.metaKey || event.altKey) {
        return;
      }

      if (isInteractiveTarget(event.target)) {
        resetGoSequence();
        return;
      }

      if (event.key === "?") {
        resetGoSequence();
        if (handlersRef.current.onOpenHelp) {
          event.preventDefault();
          handlersRef.current.onOpenHelp();
        }
        return;
      }

      if (event.key === " " || event.code === "Space") {
        resetGoSequence();
        if (
          handlersRef.current.hasActiveLogViewer &&
          handlersRef.current.onToggleLogPause
        ) {
          event.preventDefault();
          handlersRef.current.onToggleLogPause();
        }
        return;
      }

      const lower = event.key.toLowerCase();
      if (awaitingGoKey) {
        const targetView = GO_SEQUENCE_MAP[lower];
        resetGoSequence();
        if (targetView) {
          event.preventDefault();
          handlersRef.current.onNavigate?.(targetView);
        }
        return;
      }

      if (lower === "p" && handlersRef.current.onToggleProjectorMode) {
        event.preventDefault();
        handlersRef.current.onToggleProjectorMode();
        return;
      }

      if (lower === "g") {
        awaitingGoKey = true;
        goResetTimer = setTimeout(() => {
          awaitingGoKey = false;
          goResetTimer = null;
        }, 1000);
      }
    };

    document.addEventListener("keydown", onKeyDown);
    return () => {
      resetGoSequence();
      document.removeEventListener("keydown", onKeyDown);
    };
  }, []);
}
