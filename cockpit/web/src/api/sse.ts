import { getCockpitToken } from "./client";
import type { JobRecord } from "../types/api";
import type { CockpitSseEventName, SseConnectionState } from "../types/sse";

export interface SseFrame {
  id?: string;
  event: string;
  data: string;
}

export interface SseHandlers {
  onEvent?: (
    event: CockpitSseEventName | string,
    data: unknown,
    id?: string,
  ) => void;
  onSnapshot?: (record: JobRecord, id?: string) => void;
  onStateChange?: (state: SseConnectionState) => void;
  onError?: (error: unknown) => void;
}

export interface SseOptions {
  baseBackoffMs?: number;
  maxBackoffMs?: number;
  initialLastEventId?: string;
  closeOnJobCompleted?: boolean;
  fetchImpl?: typeof fetch;
}

export interface SseConnection {
  close(): void;
}

export function computeReconnectDelayMs(
  attempt: number,
  baseMs = 500,
  maxMs = 10_000,
): number {
  return Math.min(baseMs * 2 ** attempt, maxMs);
}

const TERMINAL_JOB_STATES: ReadonlySet<string> = new Set([
  "succeeded",
  "failed",
  "verify_failed",
  "timed_out",
  "canceled",
]);

export function parseSseChunk(
  buffer: string,
): { frames: SseFrame[]; remainder: string } {
  const normalized = buffer.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
  const frames: SseFrame[] = [];
  let searchFrom = 0;

  while (true) {
    const boundary = normalized.indexOf("\n\n", searchFrom);
    if (boundary === -1) {
      break;
    }
    const rawBlock = normalized.slice(searchFrom, boundary);
    searchFrom = boundary + 2;

    if (!rawBlock) {
      continue;
    }

    let event = "message";
    let id: string | undefined;
    const dataLines: string[] = [];

    for (const line of rawBlock.split("\n")) {
      if (line.startsWith(":")) {
        // Heartbeat / comment (e.g. ": ping")
        continue;
      }
      const colonIdx = line.indexOf(":");
      const field = colonIdx === -1 ? line : line.slice(0, colonIdx);
      let value = colonIdx === -1 ? "" : line.slice(colonIdx + 1);
      if (value.startsWith(" ")) {
        value = value.slice(1);
      }

      if (field === "event") {
        event = value;
      } else if (field === "id") {
        id = value;
      } else if (field === "data") {
        dataLines.push(value);
      }
    }

    if (dataLines.length > 0) {
      frames.push({
        id,
        event,
        data: dataLines.join("\n"),
      });
    }
  }

  return {
    frames,
    remainder: normalized.slice(searchFrom),
  };
}

export function connectSseStream(
  url: string,
  handlers: SseHandlers,
  opts: SseOptions = {},
): SseConnection {
  const baseBackoffMs = opts.baseBackoffMs ?? 500;
  const maxBackoffMs = opts.maxBackoffMs ?? 10_000;
  const closeOnJobCompleted = opts.closeOnJobCompleted ?? true;
  const fetchFn = opts.fetchImpl ?? fetch;

  let closed = false;
  let lastEventId = opts.initialLastEventId ?? "";
  let attempt = 0;
  let abortController: AbortController | null = null;
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

  const setState = (state: SseConnectionState) => {
    handlers.onStateChange?.(state);
  };

  const clearReconnectTimer = () => {
    if (reconnectTimer !== null) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
  };

  const close = () => {
    if (closed) {
      return;
    }
    closed = true;
    clearReconnectTimer();
    if (abortController) {
      abortController.abort();
      abortController = null;
    }
    setState("closed");
  };

  const scheduleReconnect = (err?: unknown) => {
    if (closed) {
      return;
    }
    if (err !== undefined) {
      handlers.onError?.(err);
    }
    setState(attempt === 0 ? "reconnecting" : "degraded");
    const delay = computeReconnectDelayMs(attempt, baseBackoffMs, maxBackoffMs);
    attempt += 1;
    clearReconnectTimer();
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      if (!closed) {
        void runLoop();
      }
    }, delay);
  };

  const dispatchFrame = (frame: SseFrame): boolean => {
    if (frame.id !== undefined) {
      lastEventId = frame.id;
    }
    let parsed: unknown = frame.data;
    try {
      parsed = JSON.parse(frame.data);
    } catch {
      parsed = frame.data;
    }

    if (frame.event === "job.snapshot" && typeof parsed === "object" && parsed !== null) {
      const record = parsed as JobRecord;
      handlers.onSnapshot?.(record, frame.id);
      handlers.onEvent?.(frame.event, parsed, frame.id);
      if (
        closeOnJobCompleted &&
        typeof record.state === "string" &&
        TERMINAL_JOB_STATES.has(record.state)
      ) {
        close();
        return true;
      }
      return false;
    }
    handlers.onEvent?.(frame.event, parsed, frame.id);

    if (closeOnJobCompleted && frame.event === "job.completed") {
      close();
      return true;
    }
    return false;
  };

  const runLoop = async () => {
    if (closed) {
      return;
    }

    abortController = new AbortController();
    if (attempt === 0) {
      setState("connecting");
    }

    const headers = new Headers({
      Accept: "text/event-stream",
    });
    const token = getCockpitToken();
    if (token) {
      headers.set("X-Cockpit-Token", token);
    }
    if (lastEventId) {
      headers.set("Last-Event-ID", lastEventId);
    }

    let reader: ReadableStreamDefaultReader<Uint8Array> | null = null;
    try {
      const response = await fetchFn(url, {
        method: "GET",
        headers,
        signal: abortController.signal,
        credentials: "same-origin",
      });

      if (closed) {
        return;
      }

      if (!response.ok) {
        if (response.status === 403 || response.status === 404) {
          handlers.onError?.(new Error(`SSE HTTP ${response.status}`));
          close();
          return;
        }
        throw new Error(`SSE HTTP ${response.status}`);
      }

      if (!response.body) {
        throw new Error("SSE response has no readable body");
      }

      attempt = 0;
      setState("open");

      reader = response.body.getReader();
      const decoder = new TextDecoder("utf-8");
      let buffer = "";

      while (!closed) {
        const { done, value } = await reader.read();
        if (done) {
          break;
        }
        if (value) {
          buffer += decoder.decode(value, { stream: true });
          const { frames, remainder } = parseSseChunk(buffer);
          buffer = remainder;
          for (const frame of frames) {
            const shouldStop = dispatchFrame(frame);
            if (shouldStop || closed) {
              await reader.cancel().catch(() => undefined);
              return;
            }
          }
        }
      }

      buffer += decoder.decode();
      if (buffer.trim().length > 0 && !closed) {
        const { frames } = parseSseChunk(`${buffer}\n\n`);
        for (const frame of frames) {
          const shouldStop = dispatchFrame(frame);
          if (shouldStop || closed) {
            return;
          }
        }
      }

      if (!closed) {
        scheduleReconnect();
      }
    } catch (err) {
      if (closed) {
        return;
      }
      if (err instanceof DOMException && err.name === "AbortError") {
        return;
      }
      scheduleReconnect(err);
    } finally {
      if (reader) {
        try {
          reader.releaseLock();
        } catch {
          // ignore
        }
      }
    }
  };

  void runLoop();

  return { close };
}
