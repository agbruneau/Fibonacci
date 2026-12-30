import type { ReactElement } from 'react';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { CockpitProvider, useCockpit } from './CockpitContext';
import { ApiError } from '../api/client';
import { createMockApiClient, mockColabStatus, mockComputeJob } from '../test/fixtures';

function ContextHarness(): ReactElement {
  const ctx = useCockpit();
  return (
    <div>
      <span data-testid="sse-state">{ctx.sseState}</span>
      <span data-testid="job-count">{ctx.jobs.length}</span>
      <span data-testid="cu-bal">{ctx.colabStatus?.usage_balance_cu ?? -1}</span>
      <span data-testid="log-count">{(ctx.logsByJob[mockComputeJob.job_id] ?? []).length}</span>
      <span data-testid="prog-pct">
        {ctx.progressMap[`${mockComputeJob.job_id}:gpu:cuda`]?.percent ?? -1}
      </span>
      <button type="button" onClick={() => void ctx.refreshDiscovery()}>
        disc
      </button>
      <button type="button" onClick={() => void ctx.refreshDoctor()}>
        doc
      </button>
      <button type="button" onClick={() => void ctx.refreshColabStatus()}>
        colab
      </button>
      <button type="button" onClick={() => void ctx.triggerBuild('cpu-win')}>
        build
      </button>
      <button type="button" onClick={() => void ctx.submitJob({ n: '10', targets: [{ target_id: 'cpu:fibcalc' }] })}>
        submit
      </button>
      <button type="button" onClick={() => void ctx.cancelJob(mockComputeJob.job_id)}>
        cancel
      </button>
      <button type="button" onClick={() => void ctx.stopColab({ scope: 'all' })}>
        stop
      </button>
    </div>
  );
}

describe('CockpitContext live SSE and error branches', () => {
  it('throws when useCockpit is used outside CockpitProvider', () => {
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {});
    expect(() => render(<ContextHarness />)).toThrow(/CockpitProvider/);
    spy.mockRestore();
  });

  it('processes live SSE snapshot, job.updated, target.progress, target.log, and colab.status events', async () => {
    const encoder = new TextEncoder();
    const fetchMock = vi.fn(async () => {
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(
            encoder.encode(
              `id: 1\nevent: snapshot\ndata: ${JSON.stringify({ jobs: [mockComputeJob], colab: mockColabStatus })}\n\n`,
            ),
          );
          controller.enqueue(
            encoder.encode(
              `id: 2\nevent: job.updated\ndata: ${JSON.stringify({ ...mockComputeJob, status: 'completed' })}\n\n`,
            ),
          );
          controller.enqueue(
            encoder.encode(
              `id: 3\nevent: target.progress\ndata: ${JSON.stringify({
                job_id: mockComputeJob.job_id,
                target_id: 'gpu:cuda',
                phase: 'ntt',
                step: '8',
                total: '10',
                percent: 80,
                elapsed_ms: '300',
              })}\n\n`,
            ),
          );
          controller.enqueue(
            encoder.encode(
              `id: 4\nevent: target.log\ndata: ${JSON.stringify({
                job_id: mockComputeJob.job_id,
                target_id: 'gpu:cuda',
                stream: 'stderr',
                line: 'live sse log line',
              })}\n\n`,
            ),
          );
          controller.enqueue(
            encoder.encode(
              `id: 5\nevent: colab.status\ndata: ${JSON.stringify({ ...mockColabStatus, usage_balance_cu: 77.25 })}\n\n`,
            ),
          );
          controller.close();
        },
      });
      return new Response(stream, {
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' },
      });
    });

    vi.stubGlobal('fetch', fetchMock);
    const api = createMockApiClient();

    const { unmount } = render(
      <CockpitProvider apiClient={api} navigate={vi.fn()} enableSSE>
        <ContextHarness />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId('cu-bal')).toHaveTextContent('77.25');
      expect(screen.getByTestId('prog-pct')).toHaveTextContent('80');
      expect(screen.getByTestId('log-count')).toHaveTextContent('1');
    });

    unmount();
    vi.unstubAllGlobals();
  });

  it('handles errors cleanly across all context actions', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      getDiscovery: vi.fn().mockRejectedValue(new ApiError(500, 'disc fail')),
      getDoctor: vi.fn().mockRejectedValue(new Error('doc fail')),
      getColabStatus: vi.fn().mockRejectedValue(new Error('colab fail')),
      triggerBuild: vi.fn().mockRejectedValue(new Error('build fail')),
      createJob: vi.fn().mockRejectedValue(new Error('job fail')),
      cancelJob: vi.fn().mockRejectedValue(new Error('cancel fail')),
      colabStop: vi
        .fn()
        .mockResolvedValueOnce({ ok: false, scope: 'all', stopped: [], remaining_sessions: [], error: 'stop err' })
        .mockRejectedValueOnce(new Error('stop net fail')),
    });

    render(
      <CockpitProvider apiClient={api} navigate={vi.fn()} enableSSE={false}>
        <ContextHarness />
      </CockpitProvider>,
    );

    await user.click(screen.getByRole('button', { name: 'disc' }));
    await user.click(screen.getByRole('button', { name: 'doc' }));
    await user.click(screen.getByRole('button', { name: 'colab' }));
    await user.click(screen.getByRole('button', { name: 'build' }));
    await user.click(screen.getByRole('button', { name: 'submit' }));
    await user.click(screen.getByRole('button', { name: 'cancel' }));
    await user.click(screen.getByRole('button', { name: 'stop' }));
    await user.click(screen.getByRole('button', { name: 'stop' }));

    await act(async () => {
      await new Promise((r) => setTimeout(r, 80));
    });

    expect(api.colabStop).toHaveBeenCalledTimes(2);
    expect(api.cancelJob).toHaveBeenCalledTimes(1);
  });

  it('prevents stale HTTP 202 queued response from regressing a fast job completed via SSE', async () => {
    const user = userEvent.setup();
    const fastJobId = 'job_fast_sse_race';
    const completedFastJob = {
      ...mockComputeJob,
      job_id: fastJobId,
      status: 'completed' as const,
      elapsed_ms: '18',
      finished_at: '2026-12-30T16:00:00Z',
    };
    const queuedFastJob = {
      ...mockComputeJob,
      job_id: fastJobId,
      status: 'queued' as const,
      elapsed_ms: '0',
    };

    const encoder = new TextEncoder();
    let emitFastCompletion: (() => void) | null = null;
    const fetchMock = vi.fn(async () => {
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(
            encoder.encode(`id: 1\nevent: snapshot\ndata: ${JSON.stringify({ jobs: [] })}\n\n`),
          );
          emitFastCompletion = () => {
            controller.enqueue(
              encoder.encode(`id: 2\nevent: job.updated\ndata: ${JSON.stringify(completedFastJob)}\n\n`),
            );
          };
        },
      });
      return new Response(stream, {
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' },
      });
    });

    vi.stubGlobal('fetch', fetchMock);

    const api = createMockApiClient({
      listJobs: vi.fn().mockResolvedValue({ jobs: [] }),
      createJob: vi.fn().mockImplementation(async () => {
        // Simulate SSE delivering completed BEFORE HTTP 202 queued resolves.
        emitFastCompletion?.();
        await new Promise((r) => setTimeout(r, 25));
        return queuedFastJob;
      }),
    });

    function StatusProbe(): ReactElement {
      const ctx = useCockpit();
      const target = ctx.jobs.find((j) => j.job_id === fastJobId);
      return (
        <div>
          <span data-testid="fast-status">{target?.status ?? 'none'}</span>
          <button
            type="button"
            onClick={() => void ctx.submitJob({ n: '10', targets: [{ target_id: 'cpu:fibcalc' }] })}
          >
            launch-fast
          </button>
        </div>
      );
    }

    const { unmount } = render(
      <CockpitProvider apiClient={api} navigate={vi.fn()} enableSSE>
        <StatusProbe />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(emitFastCompletion).not.toBeNull();
    });

    await user.click(screen.getByRole('button', { name: 'launch-fast' }));

    await waitFor(() => {
      expect(screen.getByTestId('fast-status')).toHaveTextContent('completed');
    });

    // Wait past createJob resolution and verify status did not regress to queued.
    await act(async () => {
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.getByTestId('fast-status')).toHaveTextContent('completed');

    unmount();
    vi.unstubAllGlobals();
  });
});
