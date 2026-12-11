import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

const FOCUSABLE_DIALOG_SELECTOR = [
  "[autofocus]",
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
].join(", ");

const openModalDialogs: HTMLDialogElement[] = [];

if (
  typeof window !== "undefined" &&
  typeof window.PointerEvent === "undefined" &&
  typeof window.MouseEvent !== "undefined"
) {
  class PointerEventShim extends window.MouseEvent {
    readonly pointerId: number;
    readonly pointerType: string;

    constructor(type: string, init: PointerEventInit = {}) {
      super(type, init);
      this.pointerId = init.pointerId ?? 1;
      this.pointerType = init.pointerType ?? "mouse";
    }
  }
  Object.defineProperty(window, "PointerEvent", {
    configurable: true,
    writable: true,
    value: PointerEventShim,
  });
  Object.defineProperty(globalThis, "PointerEvent", {
    configurable: true,
    writable: true,
    value: PointerEventShim,
  });
}

if (
  typeof HTMLDialogElement !== "undefined" &&
  typeof document !== "undefined"
) {
  HTMLDialogElement.prototype.showModal = function showModal(
    this: HTMLDialogElement,
  ) {
    this.setAttribute("open", "");
    const existingIdx = openModalDialogs.indexOf(this);
    if (existingIdx !== -1) {
      openModalDialogs.splice(existingIdx, 1);
    }
    openModalDialogs.push(this);

    const firstFocusable = this.querySelector<HTMLElement>(
      FOCUSABLE_DIALOG_SELECTOR,
    );
    if (firstFocusable) {
      firstFocusable.focus();
    } else if (this.tabIndex >= -1) {
      this.focus();
    }
  };

  HTMLDialogElement.prototype.show = function show(this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };

  HTMLDialogElement.prototype.close = function close(
    this: HTMLDialogElement,
    returnValue?: string,
  ) {
    if (returnValue !== undefined) {
      this.returnValue = returnValue;
    }
    const idx = openModalDialogs.indexOf(this);
    if (idx !== -1) {
      openModalDialogs.splice(idx, 1);
    }
    if (!this.hasAttribute("open")) {
      return;
    }
    this.removeAttribute("open");
    this.dispatchEvent(new Event("close"));
  };

  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || openModalDialogs.length === 0) {
      return;
    }
    const topDialog = openModalDialogs[openModalDialogs.length - 1];
    if (!topDialog || !topDialog.isConnected || !topDialog.hasAttribute("open")) {
      return;
    }
    const cancelEvent = new Event("cancel", { cancelable: true });
    topDialog.dispatchEvent(cancelEvent);
    if (!cancelEvent.defaultPrevented) {
      topDialog.close();
    }
  });
}

if (
  typeof document !== "undefined" &&
  typeof Document !== "undefined" &&
  typeof HTMLElement !== "undefined" &&
  Object.prototype.toString.call(document.createElement("search")) ===
    "[object HTMLUnknownElement]"
) {
  const nativeCreateElement = Document.prototype.createElement;
  Document.prototype.createElement = function createElementWithSearchShim(
    this: Document,
    tagName: string,
    options?: ElementCreationOptions,
  ) {
    const el = nativeCreateElement.call(this, tagName, options);
    if (
      typeof tagName === "string" &&
      tagName.toLowerCase() === "search" &&
      Object.prototype.toString.call(el) === "[object HTMLUnknownElement]"
    ) {
      Object.setPrototypeOf(el, HTMLElement.prototype);
    }
    return el;
  } as typeof Document.prototype.createElement;
}

afterEach(() => {
  openModalDialogs.length = 0;
  cleanup();
  if (typeof window !== "undefined" && window.history?.replaceState) {
    window.history.replaceState(null, "", "/");
  }
});
