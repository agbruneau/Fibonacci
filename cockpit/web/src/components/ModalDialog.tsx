import { useEffect, useId, useRef, type ReactNode } from "react";

export function useNativeDialog(open: boolean, onClose: () => void) {
  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const triggerRef = useRef<HTMLElement | null>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!open || !dialog) {
      return;
    }

    triggerRef.current =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null;

    dialog.setAttribute("closedby", "any");
    if (!dialog.hasAttribute("open")) {
      dialog.showModal();
    }

    const restoreTrigger = () => {
      const trigger = triggerRef.current;
      triggerRef.current = null;
      if (trigger && trigger.isConnected) {
        trigger.focus();
      }
    };

    const handleClose = () => {
      restoreTrigger();
      onCloseRef.current();
    };

    dialog.addEventListener("close", handleClose);

    // Fallback <= 15 lignes quand closedBy natif est absent (ex. WebKit/jsdom)
    let pointerDownOutside = false;
    const isOutside = (e: PointerEvent): boolean => {
      if (e.target !== dialog) return false;
      const r = dialog.getBoundingClientRect();
      if (r.width === 0 && r.height === 0) return true;
      return (
        e.clientX < r.left ||
        e.clientX > r.right ||
        e.clientY < r.top ||
        e.clientY > r.bottom
      );
    };
    const onPointerDown = (e: PointerEvent) => {
      pointerDownOutside = isOutside(e);
    };
    const onPointerUp = (e: PointerEvent) => {
      if (pointerDownOutside && isOutside(e)) dialog.close();
      pointerDownOutside = false;
    };

    const needsFallback =
      typeof HTMLDialogElement === "undefined" ||
      !("closedBy" in HTMLDialogElement.prototype);
    if (needsFallback) {
      dialog.addEventListener("pointerdown", onPointerDown);
      dialog.addEventListener("pointerup", onPointerUp);
    }

    return () => {
      dialog.removeEventListener("close", handleClose);
      if (needsFallback) {
        dialog.removeEventListener("pointerdown", onPointerDown);
        dialog.removeEventListener("pointerup", onPointerUp);
      }
      if (dialog.hasAttribute("open")) {
        dialog.close();
      }
      restoreTrigger();
    };
  }, [open]);

  return dialogRef;
}

export interface ModalDialogProps {
  open: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  id?: string;
}

export function ModalDialog({
  open,
  title,
  onClose,
  children,
  footer,
  id,
}: ModalDialogProps) {
  const titleId = useId();
  const dialogRef = useNativeDialog(open, onClose);

  if (!open) {
    return null;
  }

  return (
    <dialog
      id={id}
      ref={dialogRef}
      className="modal-dialog"
      aria-labelledby={titleId}
    >
      <div className="modal-panel-inner">
        <div className="modal-header">
          <h2 id={titleId} className="modal-title">
            {title}
          </h2>
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            aria-label="Fermer la fenêtre"
            onClick={onClose}
          >
            Fermer
          </button>
        </div>

        <div className="stack">{children}</div>

        {footer && <div className="modal-footer">{footer}</div>}
      </div>
    </dialog>
  );
}
