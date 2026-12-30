import { describe, expect, it, vi } from 'vitest';
import { ApiError, CockpitApiClient, readCockpitToken } from './client';
import { CockpitSSEClient, decodeCockpitSSEEvent, parseSSEFrame } from './sse';
import type { CockpitSSEEvent, SSEConnectionState } from '../types/sse';
import { mockComputeJob, mockHealth } from '../test/fixtures';

function makeJsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('api/client', () => {
  it('reads meta[name="cockpit-token"] and injects X-Cockpit-Token on protected endpoints only', async () => {
    const meta = document.createElement('meta');
    meta.name = 'cockpit-token';
    meta.content = 'secret-256bit-token';
    document.head.appendChild(meta);
    expect(readCockpitToken()).toBe('secret-256bit-token');

    const calls: { url: string; headers: Headers; method: string }[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({
        url: String(input),
        headers: new Headers(init?.headers),
        method: init?.method ?? 'GET',
      });
      if (String(input).includes('format=csv')) {
        return new Response('job_id,n\nj1,100\n', { status: 200 });
      }
      return makeJsonResponse(mockHealth);
    });

    const client = new CockpitApiClient({ fetchImpl: fetchMock as typeof fetch });
    await client.getHealth();
    await client.getDiscovery();
    await client.triggerBuild('cpu-win');
    await client.getDoctor();
    await client.getColabStatus();
    await client.runPlan({ n: '1000' });
    await client.createJob({ n: '1000', targets: [{ target_id: 'cpu:fibcalc' }] });
    await client.listJobs('compute', 25);
    await client.getJob('job_1');
    await client.cancelJob('job_1');
    await client.colabSessionUp({ gpu_tier: 'L4', ttl_sec: 600, max_cu: 2, confirm_spend_cu: true });
    await client.colabSessionUrl({ session: 'fc-1' });
    await client.colabStop({ scope: 'all' });
    await client.verifyArtifact({ scope: 'certs', id: 'a.cert.json', verifier: 'fibtitan' });
    await client.compareCerts({ left_scope: 'certs', left_id: 'a', right_scope: 'certs', right_id: 'b' });
    await client.listArtifacts();
    await client.createArtifactTicket('certs', 'a.cert.json');
    await client.listCheckpoints();
    await client.deleteCheckpoint('ckpt_2026_1');
    await client.getHistory({ engine: 'gpu', status: 'completed', min_n: '10', max_n: '1000' });
    const csv = await client.getHistoryCsv({ engine: 'all', status: 'all' });

    expect(csv).toContain('job_id,n');
    expect(calls[0]?.headers.get('X-Cockpit-Token')).toBeNull();
    expect(calls[1]?.headers.get('X-Cockpit-Token')).toBe('secret-256bit-token');
    expect(calls[2]?.url).toBe('/api/v1/build/cpu-win');
    expect(calls[2]?.method).toBe('POST');
    expect(calls.some((c) => c.method === 'GET' && c.url === '/api/v1/checkpoints')).toBe(true);
    expect(calls.some((c) => c.method === 'DELETE' && c.url === '/api/v1/checkpoints/ckpt_2026_1')).toBe(true);

    meta.remove();
  });

  it('maps structured JSON and plain text HTTP errors to ApiError', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        makeJsonResponse({ error: 'confirm_spend_cu required', error_code: 'ERR_USAGE' }, 400),
      )
      .mockResolvedValueOnce(new Response('gateway error', { status: 502 }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(new Response('forbidden', { status: 403 }));

    const client = new CockpitApiClient({
      getToken: () => 'tok',
      fetchImpl: fetchMock as typeof fetch,
    });

    await expect(client.getDoctor()).rejects.toMatchObject({
      name: 'ApiError',
      status: 400,
      code: 'ERR_USAGE',
      message: 'confirm_spend_cu required',
    });

    await expect(client.getDiscovery()).rejects.toBeInstanceOf(ApiError);
    expect(await client.getHealth()).toEqual({});
    await expect(client.getHistoryCsv()).rejects.toMatchObject({ status: 403 });
  });

  it('deduplicates concurrent in-flight getDoctor and getDiscovery requests (single-flight)', async () => {
    let doctorCalls = 0;
    let discoveryCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/doctor')) {
        doctorCalls += 1;
        await new Promise((r) => setTimeout(r, 15));
        return makeJsonResponse({ checked_at: '2026-12-30T00:00:00Z', warnings: [] });
      }
      if (url.endsWith('/api/v1/discovery')) {
        discoveryCalls += 1;
        await new Promise((r) => setTimeout(r, 15));
        return makeJsonResponse({ repo_root: '/', wsl_available: false, go_available: true, wsl_go_path: '' });
      }
      return makeJsonResponse({});
    });

    const client = new CockpitApiClient({
      getToken: () => 'tok',
      fetchImpl: fetchMock as typeof fetch,
    });

    await Promise.all([client.getDoctor(), client.getDoctor(), client.getDiscovery(), client.getDiscovery()]);
    expect(doctorCalls).toBe(1);
    expect(discoveryCalls).toBe(1);

    // Subsequent call after settlement fires a fresh request.
    await client.getDoctor();
    expect(doctorCalls).toBe(2);
  });
});

describe('api/sse (fetch streaming)', () => {
  it('parses SSE frames, comments, multi-line data, and decodes all 5 event types', () => {
    expect(parseSSEFrame(': ping')).toBeNull();
    const frame = parseSSEFrame('id: 42\nevent: job.updated\ndata: {"job_id":"j1"}');
    expect(frame).toEqual({ id: '42', event: 'job.updated', data: '{"job_id":"j1"}' });

    expect(
      decodeCockpitSSEEvent({
        id: '1',
        event: 'snapshot',
        data: JSON.stringify({ jobs: [mockComputeJob] }),
      })?.type,
    ).toBe('snapshot');
    expect(
      decodeCockpitSSEEvent({
        event: 'job.updated',
        data: JSON.stringify(mockComputeJob),
      })?.type,
    ).toBe('job.updated');
    expect(
      decodeCockpitSSEEvent({
        event: 'target.progress',
        data: JSON.stringify({
          job_id: 'j1',
          target_id: 'gpu:cuda',
          phase: 'ntt',
          step: '5',
          total: '10',
          percent: 50,
          elapsed_ms: '100',
        }),
      })?.type,
    ).toBe('target.progress');
    expect(
      decodeCockpitSSEEvent({
        event: 'target.log',
        data: JSON.stringify({ job_id: 'j1', target_id: 'gpu:cuda', stream: 'stderr', line: 'ok' }),
      })?.type,
    ).toBe('target.log');
    expect(
      decodeCockpitSSEEvent({
        event: 'colab.status',
        data: JSON.stringify({ ok: true, usage_balance_cu: 10, sessions: [], orphans: [] }),
      })?.type,
    ).toBe('colab.status');
    expect(decodeCockpitSSEEvent({ event: 'unknown', data: '{}' })).toBeNull();
    expect(decodeCockpitSSEEvent({ event: 'snapshot', data: 'not-json' })).toBeNull();
  });

  it('streams events via fetch() with X-Cockpit-Token, reconnects with Last-Event-ID, and aborts cleanly', async () => {
    const encoder = new TextEncoder();
    const receivedHeaders: Headers[] = [];
    let callCount = 0;

    const fetchMock = vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      receivedHeaders.push(new Headers(init?.headers));
      callCount += 1;
      if (callCount === 1) {
        const stream = new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(encoder.encode(': ping\n\n'));
            controller.enqueue(
              encoder.encode(
                `id: 7\nevent: job.updated\ndata: ${JSON.stringify(mockComputeJob)}\n\n`,
              ),
            );
            controller.close();
          },
        });
        return new Response(stream, {
          status: 200,
          headers: { 'Content-Type': 'text/event-stream' },
        });
      }
      return new Response(null, { status: 503 });
    });

    const events: CockpitSSEEvent[] = [];
    const states: SSEConnectionState[] = [];
    const client = new CockpitSSEClient({
      getToken: () => 'stream-token',
      fetchImpl: fetchMock as typeof fetch,
      onEvent: (evt) => events.push(evt),
      onStateChange: (st) => states.push(st),
      initialBackoffMs: 10,
      maxBackoffMs: 20,
    });

    client.start();
    await new Promise((r) => setTimeout(r, 60));
    client.stop();

    expect(events).toHaveLength(1);
    expect(events[0]?.type).toBe('job.updated');
    expect(receivedHeaders[0]?.get('X-Cockpit-Token')).toBe('stream-token');
    expect(receivedHeaders[0]?.get('Accept')).toBe('text/event-stream');
    expect(receivedHeaders[1]?.get('Last-Event-ID')).toBe('7');
    expect(states).toContain('open');
    expect(states[states.length - 1]).toBe('closed');
  });

  it('falls back to TextDecoder when TextDecoderStream is unavailable', async () => {
    const originalTDS = globalThis.TextDecoderStream;
    Object.defineProperty(globalThis, 'TextDecoderStream', {
      value: undefined,
      configurable: true,
      writable: true,
    });

    const encoder = new TextEncoder();
    const fetchMock = vi.fn(async () => {
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(
            encoder.encode(
              `event: target.log\ndata: {"job_id":"j1","target_id":"gpu:cuda","stream":"stdout","line":"fallback"}\n\n`,
            ),
          );
          controller.close();
        },
      });
      return new Response(stream, { status: 200 });
    });

    const events: CockpitSSEEvent[] = [];
    const client = new CockpitSSEClient({
      getToken: () => 'tok',
      fetchImpl: fetchMock as typeof fetch,
      onEvent: (evt) => events.push(evt),
      initialBackoffMs: 5000,
    });

    client.start();
    await new Promise((r) => setTimeout(r, 40));
    client.stop();

    Object.defineProperty(globalThis, 'TextDecoderStream', {
      value: originalTDS,
      configurable: true,
      writable: true,
    });

    expect(events).toHaveLength(1);
    expect(events[0]?.type).toBe('target.log');
  });
});
