import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { App, parseRouteFromHash } from './App';
import { collectJobLogs, formatErrorMessage, mergeJobList } from './context/CockpitContext';
import { ApiError } from './api/client';
import { createMockApiClient, mockColabStatus, mockComputeJob, mockDoctor } from './test/fixtures';

describe('App shell, hash navigation & CockpitContext', () => {
  it('parses valid and fallback hash routes', () => {
    expect(parseRouteFromHash('#studio')).toBe('studio');
    expect(parseRouteFromHash('#/verify')).toBe('verify');
    expect(parseRouteFromHash('#unknown')).toBe('dashboard');
    expect(parseRouteFromHash('')).toBe('dashboard');
  });

  it('provides pure helpers for errors, job merging, and log normalization', () => {
    expect(formatErrorMessage(new ApiError(400, 'bad input', 'ERR_USAGE'))).toBe('bad input (ERR_USAGE)');
    expect(formatErrorMessage(new Error('boom'))).toBe('boom');
    expect(formatErrorMessage(123, 'fallback')).toBe('fallback');

    const added = mergeJobList([], mockComputeJob);
    expect(added).toHaveLength(1);
    const updated = mergeJobList(added, { ...mockComputeJob, status: 'failed' });
    expect(updated[0]?.status).toBe('failed');

    expect(
      collectJobLogs(
        {
          ...mockComputeJob,
          targets: [
            {
              ...mockComputeJob.targets[0]!,
              logs: [{ stream: 'stderr', line: 'warn line' }, 'plain line'],
            },
          ],
        },
        undefined,
      ),
    ).toEqual([
      { targetId: 'gpu:cuda', stream: 'stderr', line: 'warn line' },
      { targetId: 'gpu:cuda', stream: 'stdout', line: 'plain line' },
    ]);
  });

  it('navigates across all 7 views, shows orphan emergency stop, and opens JobsDrawer', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      getDoctor: vi.fn().mockResolvedValue({
        ...mockDoctor,
        colab: {
          ...mockColabStatus,
          orphans: [
            {
              name: 'fc-orphan-1',
              endpoint: 'm-s-orp',
              hardware: 'L4',
              shape: 'standard',
              variant: 'gpu',
              status: 'orphan',
              orphan: true,
            },
          ],
        },
      }),
    });

    render(<App apiClient={api} initialRoute="dashboard" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByText(/Tableau de bord — Poste de contrôle/i)).toBeInTheDocument();
    });

    expect(screen.getByRole('button', { name: /^Stop all \(2\)$/ })).toBeInTheDocument();
    expect(screen.getByText(/Alerte orphelins Colab/i)).toBeInTheDocument();

    await user.click(screen.getAllByRole('button', { name: /Purger orphelins/i })[0]!);
    expect(api.colabStop).toHaveBeenCalledWith({ scope: 'orphans' });

    await user.click(screen.getByRole('button', { name: /^Stop all \(1\)$/ }));
    expect(api.colabStop).toHaveBeenCalledWith({ scope: 'all' });

    await user.click(screen.getByRole('button', { name: /Jobs \(/i }));
    expect(screen.getByText(/Jobs actifs et récents/i)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Inspecter' }));
    expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Expert CPU' }));
    expect(screen.getByText(/Expert CPU \/ FibCalc/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Expert GPU' }));
    expect(screen.getByText(/Expert GPU \/ FibTitan/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Expert Colab' }));
    expect(screen.getByText(/Expert Google Colab \/ FibColab/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Vérification' }));
    expect(screen.getByText(/Vérification & Artefacts confinés/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Historique' }));
    expect(screen.getByText(/Historique des calculs/i)).toBeInTheDocument();

    // Verify mobile nav toggle, brand link, and hashchange
    await user.click(screen.getByRole('button', { name: 'Menu' }));

    await user.click(screen.getByRole('link', { name: /FibCockpit/i }));
    expect(screen.getByText(/Tableau de bord — Poste de contrôle/i)).toBeInTheDocument();

    act(() => {
      window.location.hash = '#studio';
      window.dispatchEvent(new HashChangeEvent('hashchange'));
    });
    await waitFor(() => {
      expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();
    });
  });

  it('surfaces initial load errors in the critical error banner and allows dismissal', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      getDiscovery: vi.fn().mockRejectedValue(new ApiError(500, 'Backend indisponible', 'ERR_RUNTIME_IO')),
    });

    render(<App apiClient={api} initialRoute="dashboard" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(/Backend indisponible/i);
    });

    await user.click(screen.getByRole('button', { name: 'Fermer' }));
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });
});
