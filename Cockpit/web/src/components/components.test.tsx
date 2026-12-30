import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ColabConfirmModal } from './ColabConfirmModal';
import { ErrorBanner } from './ErrorBanner';
import { IndexInput } from './IndexInput';
import { JobsDrawer } from './JobsDrawer';
import { LatencyChart } from './LatencyChart';
import { LogViewer } from './LogViewer';
import { ProofBadge } from './ProofBadge';
import { StatusBadge } from './StatusBadge';
import { ThemeToggle } from './ThemeToggle';
import { mockComputeJob } from '../test/fixtures';

describe('UI Components', () => {
  it('renders StatusBadge and all 6 ProofBadge variants honestly', () => {
    render(
      <div>
        <StatusBadge status="completed" />
        <StatusBadge status="custom-state" />
        <ProofBadge status="LOCAL_FIBC_VERIFIED_END_TO_END" showDetail />
        <ProofBadge status="VERIFIED_END_TO_END" />
        <ProofBadge status="REMOTE_DUAL_ENGINE_AGREEMENT" />
        <ProofBadge status="CERT_CONSISTENT_NOT_E2E_PROOF" />
        <ProofBadge status="REMOTE_CERT_CONSISTENT" />
        <ProofBadge status="NONE" />
        <ProofBadge status={undefined} />
        <ProofBadge status="OTHER_STATUS" />
      </div>,
    );

    expect(screen.getByText('Terminé')).toBeInTheDocument();
    expect(screen.getByText('custom-state')).toBeInTheDocument();
    expect(screen.getByText('FIBC local vérifié E2E')).toBeInTheDocument();
    expect(screen.getByText('Vérifié E2E')).toBeInTheDocument();
    expect(screen.getByText('Accord double moteur distant')).toBeInTheDocument();
    expect(screen.getByText('Cert cohérent (≠ preuve E2E)')).toBeInTheDocument();
    expect(screen.getByText('Cert distant cohérent')).toBeInTheDocument();
    expect(screen.getByText('Non attesté')).toBeInTheDocument();
  });

  it('updates IndexInput presets, computes O(1) telemetry, and reports errors', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { rerender } = render(<IndexInput id="test-n" value="1000000" onChange={onChange} />);

    expect(screen.getByText(/Longueur binaire/i)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: '1T' }));
    expect(onChange).toHaveBeenCalledWith('1000000000000');

    rerender(<IndexInput id="test-n" value="9999999999999999999999" onChange={onChange} />);
    expect(screen.getByText(/Indice hors borne/i)).toBeInTheDocument();
  });

  it('filters and copies logs in LogViewer', async () => {
    const user = userEvent.setup();
    const onAnnounce = vi.fn();
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: vi.fn().mockResolvedValue(undefined) },
      configurable: true,
    });

    render(
      <LogViewer
        logs={[
          { targetId: 'gpu:cuda', stream: 'stderr', line: 'phase=ntt step=1/2' },
          { targetId: 'cpu:fibcalc', stream: 'stdout', line: 'done fast' },
        ]}
        onAnnounce={onAnnounce}
      />,
    );

    expect(screen.getByText('2 / 2 lignes')).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText('Filtrer les journaux par cible'), 'gpu:cuda');
    expect(screen.getByText('1 / 2 lignes')).toBeInTheDocument();
    await user.type(screen.getByPlaceholderText(/Filtrer stdout/i), 'ntt');
    expect(screen.getByText('phase=ntt step=1/2')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Copier' }));
    expect(onAnnounce).toHaveBeenCalledWith('Journaux copiés dans le presse-papiers.');
  });

  it('enforces native <dialog> semantics on ColabConfirmModal (closedby, autofocus Annuler, zero aria-modal)', async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    const { container, rerender } = render(
      <ColabConfirmModal
        open
        summary={{
          actionLabel: 'colab:gpu (L4)',
          gpuTier: 'L4',
          estimatedMaxCu: 10,
          derivedTimeoutSec: '1800',
          burnRateCuHour: 4.82,
          balanceCu: 100,
          extraNote: 'Plafond actif',
        }}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );

    const dialog = container.querySelector('dialog');
    expect(dialog).not.toBeNull();
    expect(dialog?.getAttribute('closedby')).toBe('closerequest');
    expect(dialog?.getAttribute('role')).toBeNull();
    expect(dialog?.getAttribute('aria-modal')).toBeNull();
    expect(dialog?.querySelector('h1')).toBeNull();
    expect(dialog?.querySelector('h2')).not.toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Annuler' }));
    expect(screen.getByText(/10\.0 %/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();

    rerender(
      <ColabConfirmModal
        open={false}
        summary={null}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    rerender(
      <ColabConfirmModal
        open
        summary={{
          actionLabel: 'colab:probe',
          gpuTier: 'L4',
          estimatedMaxCu: 2,
          derivedTimeoutSec: '0',
          burnRateCuHour: 4.0,
        }}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    expect(screen.getByText('~1800 s (estimé)')).toBeInTheDocument();

    rerender(
      <ColabConfirmModal
        open
        summary={{ actionLabel: 'colab:probe', gpuTier: 'L4', estimatedMaxCu: 1, derivedTimeoutSec: '0' }}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    expect(screen.getByText('Indisponible (plan requis)')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Confirmer la dépense/i }));
    expect(onConfirm).toHaveBeenCalledTimes(1);

    // Unified USD / SSH mode displays USD currency and manual teardown warning.
    rerender(
      <ColabConfirmModal
        open={false}
        summary={null}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    rerender(
      <ColabConfirmModal
        open
        summary={{
          actionLabel: 'colab:gpu (SSH 10.0.0.42)',
          gpuTier: 'ssh',
          estimatedMaxCu: 15,
          currency: 'USD',
          provider: 'ssh',
          sshHost: 'ubuntu@10.0.0.42:22',
          hourlyRateUsd: 2.25,
          estimatedMaxUsd: 15.0,
          derivedTimeoutSec: 7200,
        }}
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    expect(screen.getByText(/Confirmation de dépense VM SSH \(USD\)/i)).toBeInTheDocument();
    expect(screen.getByText(/--yes-spend-usd/i)).toBeInTheDocument();
    expect(screen.getByText(/2\.25 USD\/h/i)).toBeInTheDocument();
    expect(screen.getByText(/résiliez manuellement/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /≤ 15\.00 USD/i })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    expect(onCancel).toHaveBeenCalledTimes(2);
  });

  it('renders JobsDrawer with running progress, cancel, and inspect actions', async () => {
    const user = userEvent.setup();
    const onCancel = vi.fn();
    const onSelect = vi.fn();
    const onClose = vi.fn();

    const runningJob = {
      ...mockComputeJob,
      status: 'running' as const,
      targets: [
        { ...mockComputeJob.targets[0]!, status: 'running' as const },
        { ...mockComputeJob.targets[1]!, status: 'running' as const },
      ],
    };

    const listJob = {
      ...mockComputeJob,
      job_id: 'job_list_1',
      n: '0',
      list: '10,100',
    };
    const rangeJob = {
      ...mockComputeJob,
      job_id: 'job_range_1',
      n: '0',
      range: '0..10',
    };

    render(
      <JobsDrawer
        open
        jobs={[runningJob, listJob, rangeJob]}
        progressMap={{
          [`${runningJob.job_id}:gpu:cuda`]: {
            job_id: runningJob.job_id,
            target_id: 'gpu:cuda',
            phase: 'ntt',
            step: '4',
            total: '10',
            percent: 40,
            elapsed_ms: '200',
          },
        }}
        onClose={onClose}
        onCancelJob={onCancel}
        onSelectJob={onSelect}
      />,
    );

    expect(screen.getByText('Liste : 10,100')).toBeInTheDocument();
    expect(screen.getByText('Plage : 0..10')).toBeInTheDocument();
    expect(screen.getByText(/ntt \(40 %\)/i)).toBeInTheDocument();
    expect(screen.getByText(/En cours \(indéterminé\)/i)).toBeInTheDocument();
    await user.click(screen.getAllByRole('button', { name: 'Inspecter' })[0]!);
    expect(onSelect).toHaveBeenCalledWith(runningJob.job_id);
    await user.click(screen.getAllByRole('button', { name: 'Annuler' })[0]!);
    expect(onCancel).toHaveBeenCalledWith(runningJob.job_id);
    await user.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(1);
    const backdrop = document.querySelector('.drawer-backdrop');
    expect(backdrop).not.toBeNull();
    if (backdrop) {
      await user.click(backdrop);
    }
    expect(onClose).toHaveBeenCalledTimes(2);
    await user.click(screen.getByRole('button', { name: 'Fermer' }));
    expect(onClose).toHaveBeenCalledTimes(3);
  });

  it('toggles ThemeToggle, renders ErrorBanner and pure SVG LatencyChart', async () => {
    const user = userEvent.setup();
    const onAnnounce = vi.fn();
    const onDismiss = vi.fn();
    const onAction = vi.fn();

    render(
      <div>
        <ThemeToggle onAnnounce={onAnnounce} />
        <ErrorBanner
          title="Erreur"
          message="Détail critique"
          onDismiss={onDismiss}
          actionLabel="Réessayer"
          onAction={onAction}
        />
        <LatencyChart
          items={[
            { id: '1', label: 'cpu:fibcalc', engineGroup: 'cpu', elapsedMs: '1200' },
            { id: '2', label: 'gpu:cuda', engineGroup: 'gpu', elapsedMs: '400' },
            { id: '3', label: 'colab:gpu', engineGroup: 'colab', elapsedMs: '2400' },
            { id: '4', label: 'other', engineGroup: 'other', elapsedMs: '100' },
          ]}
        />
        <LatencyChart items={[]} />
      </div>,
    );

    const toggleBtn = screen.getByRole('button', { name: /Orange Brûlé|Contraste élevé/i });
    await user.click(toggleBtn);
    expect(document.documentElement.dataset['theme']).toBe('high-contrast');
    expect(localStorage.getItem('fibcockpit-theme')).toBe('high-contrast');
    await user.click(toggleBtn);
    expect(document.documentElement.dataset['theme']).toBe('dark');

    expect(screen.getByRole('alert')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Réessayer' }));
    expect(onAction).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('button', { name: 'Fermer' }));
    expect(onDismiss).toHaveBeenCalledTimes(1);

    const svg = screen.getByRole('img', { name: /Comparatif des latences/i });
    expect(svg).toBeInTheDocument();
    expect(svg.getAttribute('style')).toBeNull();
  });
});
