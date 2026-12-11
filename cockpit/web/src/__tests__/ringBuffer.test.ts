// @vitest-environment node
import fs from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { LogRingBuffer } from "../lib/ringBuffer";

const WEB_ROOT = path.resolve(__dirname, "../..");

describe("Task 6: O(1) circular LogRingBuffer", () => {
  it("ring_buffer_push_10000_is_o1_circular_without_shift", () => {
    const src = fs.readFileSync(
      path.join(WEB_ROOT, "src/lib/ringBuffer.ts"),
      "utf8",
    );
    expect(src).not.toMatch(/\.shift\s*\(/);

    const buf = new LogRingBuffer<string>(10_000);
    expect(buf.capacity).toBe(10_000);
    expect(buf.size).toBe(0);
    expect(buf.version).toBe(0);

    for (let i = 1; i <= 25_000; i += 1) {
      buf.push(`line-${i}`);
    }

    expect(buf.size).toBe(10_000);
    expect(buf.droppedCount).toBe(15_000);
    expect(buf.version).toBe(25_000);
    expect(buf.getAt(0)).toBe("line-15001");
    expect(buf.getAt(4999)).toBe("line-20000");
    expect(buf.getAt(9999)).toBe("line-25000");
    expect(buf.getAt(-1)).toBeUndefined();
    expect(buf.getAt(10_000)).toBeUndefined();

    const visible = buf.getVisible();
    expect(visible).toHaveLength(10_000);
    expect(visible[0]).toBe("line-15001");
    expect(visible[9999]).toBe("line-25000");

    // pushMany + paused snapshot freeze + clear
    buf.setPaused(true);
    buf.pushMany(["line-25001", "line-25002"]);
    expect(buf.droppedCount).toBe(15_002);
    expect(buf.getAt(9999)).toBe("line-25002");
    expect(buf.getVisible()[9999]).toBe("line-25000");

    buf.setPaused(false);
    expect(buf.getVisible()[9999]).toBe("line-25002");

    const prevVersion = buf.version;
    buf.clear();
    expect(buf.size).toBe(0);
    expect(buf.droppedCount).toBe(0);
    expect(buf.getAt(0)).toBeUndefined();
    expect(buf.version).toBeGreaterThan(prevVersion);
  });
});
