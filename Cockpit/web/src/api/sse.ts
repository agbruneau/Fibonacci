import type { ColabStatusDTO, JobDTO } from '../types/api';
import type {
  CockpitSSEEvent,
  SSEConnectionState,
  SSESnapshotPayload,
  SSETargetLogPayload,
  SSETargetProgressPayload,
} from '../types/sse';
import { readCockpitToken } from './client';

export interface SSEClientOptions {
  url?: string;
  getToken?: () => string;
  fetchImpl?: typeof fetch;
  onEvent: (event: CockpitSSEEvent) => void;
  onStateChange?: (state: SSEConnectionState) => void;
  initialBackoffMs?: number;
  maxBackoffMs?: number;
}

export interface SSEFrame {
  id?: string;
  event: string;
  data: string;
}

/**
 * Pure SSE frame parser handling LF & CRLF, multi-line data fields, and heartbeat comments.
 */
export function parseSSEFrame(rawBlock: string): SSEFrame | null {
  const lines = rawBlock.split(/\r?\n/);
  let eventName = 'message';
  let id: string | undefined;
  const dataLines: string[] = [];

  for (const line of lines) {
    if (line.length === 0 || line.startsWith(':')) {
      continue;
    }
    const colonIdx = line.indexOf(':');
    const field = colonIdx === -1 ? line : line.slice(0, colonIdx);
    let value = colonIdx === -1 ? '' : line.slice(colonIdx + 1);
    if (value.startsWith(' ')) {
      value = value.slice(1);
    }

    if (field === 'event') {
      eventName = value;
    } else if (field === 'id') {
      id = value;
    } else if (field === 'data') {
      dataLines.push(value);
    }
  }

  if (dataLines.length === 0) {
    return null;
  }

  const frame: SSEFrame = {
    event: eventName,
    data: dataLines.join('\n'),
  };
  if (id !== undefined) {
    frame.id = id;
  }
  return frame;
}

export function decodeCockpitSSEEvent(frame: SSEFrame): CockpitSSEEvent | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(frame.data);
  } catch {
    return null;
  }

  const baseId = frame.id !== undefined ? { id: frame.id } : {};

  switch (frame.event) {
    case 'snapshot':
      return { type: 'snapshot', ...baseId, data: parsed as SSESnapshotPayload };
    case 'job.updated':
      return { type: 'job.updated', ...baseId, data: parsed as JobDTO };
    case 'target.progress':
      return { type: 'target.progress', ...baseId, data: parsed as SSETargetProgressPayload };
    case 'target.log':
      return { type: 'target.log', ...baseId, data: parsed as SSETargetLogPayload };
    case 'colab.status':
      return { type: 'colab.status', ...baseId, data: parsed as ColabStatusDTO };
    default:
      return null;
  }
}

/**
 * fetch() streaming SSE client (SEC-CKP-02):
 * - Sends X-Cockpit-Token header + Accept: text/event-stream + Last-Event-ID
 * - Reads via ReadableStream + TextDecoderStream (with TextDecoder fallback)
 * - Cancels cleanly via AbortController and reconnects with exponential backoff
 * - Pure fetch() streaming transport (no legacy browser stream API, zero token in URL, zero cookies)
 */
export class CockpitSSEClient {
  private readonly url: string;
  private readonly getToken: () => string;
  private readonly fetchImpl: typeof fetch;
  private readonly onEvent: (event: CockpitSSEEvent) => void;
  private readonly onStateChange: ((state: SSEConnectionState) => void) | undefined;
  private readonly initialBackoffMs: number;
  private readonly maxBackoffMs: number;

  private controller: AbortController | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private stopped = false;
  private lastEventId: string | undefined;
  private attempt = 0;

  constructor(options: SSEClientOptions) {
    this.url = options.url ?? '/api/v1/events';
    this.getToken = options.getToken ?? readCockpitToken;
    this.fetchImpl = options.fetchImpl ?? ((input, init) => globalThis.fetch(input, init));
    this.onEvent = options.onEvent;
    this.onStateChange = options.onStateChange;
    this.initialBackoffMs = options.initialBackoffMs ?? 500;
    this.maxBackoffMs = options.maxBackoffMs ?? 15_000;
  }

  start(): void {
    this.stopped = false;
    this.attempt = 0;
    void this.connect();
  }

  stop(): void {
    this.stopped = true;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.controller !== null) {
      this.controller.abort();
      this.controller = null;
    }
    this.onStateChange?.('closed');
  }

  private async connect(): Promise<void> {
    if (this.stopped) {
      return;
    }

    this.onStateChange?.(this.attempt === 0 ? 'connecting' : 'reconnecting');
    const controller = new AbortController();
    this.controller = controller;

    const headers = new Headers();
    headers.set('Accept', 'text/event-stream');
    const token = this.getToken();
    if (token) {
      headers.set('X-Cockpit-Token', token);
    }
    if (this.lastEventId) {
      headers.set('Last-Event-ID', this.lastEventId);
    }

    try {
      const response = await this.fetchImpl(this.url, {
        method: 'GET',
        headers,
        signal: controller.signal,
        credentials: 'same-origin',
        cache: 'no-store',
      });

      if (!response.ok || !response.body) {
        throw new Error(`SSE HTTP ${response.status}`);
      }

      this.attempt = 0;
      this.onStateChange?.('open');
      await this.consumeStream(response.body);
    } catch {
      if (this.stopped) {
        return;
      }
    }

    if (!this.stopped) {
      this.scheduleReconnect();
    }
  }

  private async consumeStream(body: ReadableStream<Uint8Array>): Promise<void> {
    let buffer = '';

    const processChunk = (chunk: string): void => {
      buffer += chunk;
      const parts = buffer.split(/\r?\n\r?\n/);
      buffer = parts.pop() ?? '';
      for (const block of parts) {
        const frame = parseSSEFrame(block);
        if (!frame) {
          continue;
        }
        if (frame.id !== undefined) {
          this.lastEventId = frame.id;
        }
        const decoded = decodeCockpitSSEEvent(frame);
        if (decoded) {
          this.onEvent(decoded);
        }
      }
    };

    if (typeof TextDecoderStream !== 'undefined') {
      const decoderStream = new TextDecoderStream();
      const textStream = (body as ReadableStream<Uint8Array<ArrayBuffer>>).pipeThrough(decoderStream);
      const reader = textStream.getReader();
      try {
        while (!this.stopped) {
          const result = await reader.read();
          if (result.done) {
            break;
          }
          processChunk(result.value);
        }
      } finally {
        reader.releaseLock();
      }
      return;
    }

    const decoder = new TextDecoder();
    const reader = body.getReader();
    try {
      while (!this.stopped) {
        const result = await reader.read();
        if (result.done) {
          break;
        }
        processChunk(decoder.decode(result.value, { stream: true }));
      }
      const trailing = decoder.decode();
      if (trailing) {
        processChunk(trailing);
      }
    } finally {
      reader.releaseLock();
    }
  }

  private scheduleReconnect(): void {
    const delay = Math.min(this.initialBackoffMs * 2 ** this.attempt, this.maxBackoffMs);
    this.attempt += 1;
    this.onStateChange?.('reconnecting');
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      void this.connect();
    }, delay);
  }
}
