import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { LogRingBuffer } from "../lib/ringBuffer";
import {
  useKeyboardShortcuts,
  type ViewId,
} from "../hooks/useKeyboardShortcuts";

function ShortcutHarness(props: {
  onNavigate: (view: ViewId) => void;
  onToggleLogPause: () => void;
  onSubmitActiveForm: () => void;
  onEscape: () => void;
}) {
  useKeyboardShortcuts(props);
  return (
    <div>
      <input data-testid="text-input" />
      <textarea data-testid="text-area" />
      <select data-testid="select-input">
        <option value="a">A</option>
      </select>
      <button type="button" data-testid="btn-control">
        Bouton
      </button>
      <div
        data-testid="editable-div"
        contentEditable="true"
        suppressContentEditableWarning
      >
        Editable
      </div>
    </div>
  );
}

describe("Task 14: LogRingBuffer(10_000) & safe keyboard shortcuts", () => {
  it("ring_buffer_caps_at_10000_lines_and_freezes_view_when_paused", () => {
    const buf = new LogRingBuffer<string>(10_000);
    for (let i = 1; i <= 12_500; i += 1) {
      buf.push(`line-${i}`);
    }

    expect(buf.size).toBe(10_000);
    expect(buf.droppedCount).toBe(2_500);
    const live = buf.getVisible();
    expect(live).toHaveLength(10_000);
    expect(live[0]).toBe("line-2501");
    expect(live[live.length - 1]).toBe("line-12500");

    // Pause freezes getVisible() while buffer keeps accepting lines
    buf.setPaused(true);
    buf.push("line-12501");
    buf.push("line-12502");
    expect(buf.droppedCount).toBe(2_502);

    const frozen = buf.getVisible();
    expect(frozen[frozen.length - 1]).toBe("line-12500");

    // Resume unfreezes to latest items
    buf.setPaused(false);
    const resumed = buf.getVisible();
    expect(resumed[resumed.length - 1]).toBe("line-12502");
  });

  it("space_and_go_shortcuts_are_strictly_ignored_inside_form_controls", () => {
    const onNavigate = vi.fn();
    const onToggleLogPause = vi.fn();
    const onSubmitActiveForm = vi.fn();
    const onEscape = vi.fn();

    const { getByTestId } = render(
      <ShortcutHarness
        onNavigate={onNavigate}
        onToggleLogPause={onToggleLogPause}
        onSubmitActiveForm={onSubmitActiveForm}
        onEscape={onEscape}
      />,
    );

    const interactiveElements = [
      getByTestId("text-input"),
      getByTestId("text-area"),
      getByTestId("select-input"),
      getByTestId("btn-control"),
      getByTestId("editable-div"),
    ];

    for (const el of interactiveElements) {
      fireEvent.keyDown(el, { key: " ", code: "Space" });
      fireEvent.keyDown(el, { key: "g" });
      fireEvent.keyDown(el, { key: "s" });
    }

    expect(onToggleLogPause).toHaveBeenCalledTimes(0);
    expect(onNavigate).toHaveBeenCalledTimes(0);

    // From document.body -> shortcuts work
    fireEvent.keyDown(document.body, { key: " ", code: "Space" });
    expect(onToggleLogPause).toHaveBeenCalledTimes(1);

    fireEvent.keyDown(document.body, { key: "g" });
    fireEvent.keyDown(document.body, { key: "e" });
    expect(onNavigate).toHaveBeenCalledWith("experts");

    fireEvent.keyDown(document.body, { key: "g" });
    fireEvent.keyDown(document.body, { key: "a" });
    expect(onNavigate).toHaveBeenLastCalledWith("architecture");

    fireEvent.keyDown(document.body, { key: "g" });
    fireEvent.keyDown(document.body, { key: "7" });
    expect(onNavigate).toHaveBeenLastCalledWith("architecture");

    fireEvent.keyDown(getByTestId("text-input"), {
      key: "Enter",
      ctrlKey: true,
    });
    expect(onSubmitActiveForm).toHaveBeenCalledTimes(1);

    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(onEscape).toHaveBeenCalledTimes(1);
  });
});
