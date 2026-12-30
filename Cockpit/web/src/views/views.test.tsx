import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import {
  createMockApiClient,
  mockColabStatus,
  mockComputeJob,
  mockDoctor,
  mockPlanResponse,
} from '../test/fixtures';

describe('7 Cockpit Views — Comprehensive Functional & Security Workflows', () => {
  it('DashboardView triggers 0-CU local builds, opens compute jobs, and handles empty/orphan states', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      getDoctor: vi.fn().mockResolvedValue({
        ...mockDoctor,
        local_windows: { ...mockDoctor.local_windows!, cpu_model: '' },
        colab: {
          ...mockColabStatus,
          orphans: [
            {
              name: 'fc-orp-1',
              endpoint: 'e1',
              hardware: 'L4',
              shape: 'std',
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
      expect(screen.getAllByText(/NVIDIA GeForce RTX 5080/i).length).toBeGreaterThanOrEqual(2);
      expect(screen.getByText(/16 cœurs \(windows\)/i)).toBeInTheDocument();
    });

    expect(screen.queryByRole('button', { name: /GMP/i })).not.toBeInTheDocument();
    await user.click(screen.getAllByRole('button', { name: 'Build WSL2' })[0]!);
    expect(api.triggerBuild).toHaveBeenCalledWith('cpu-wsl');

    await user.click(screen.getByRole('button', { name: 'Relancer doctor' }));
    expect(api.getDoctor).toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: /Actualiser \(0 CU\)/i }));
    expect(api.getDiscovery).toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: /Arrêt d'urgence \(Stop all\)/i }));
    expect(api.colabStop).toHaveBeenCalledWith({ scope: 'all' });

    await user.click(screen.getByRole('button', { name: 'Ouvrir' }));
    expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();

    // Navigate back and exercise dashboard quick links
    await user.click(screen.getByRole('link', { name: 'Tableau de bord' }));
    await user.click(screen.getByRole('button', { name: /Voir tout l'historique/i }));
    expect(screen.getByText(/Historique des calculs/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Tableau de bord' }));
    await user.click(screen.getByRole('button', { name: /Panneau expert Colab/i }));
    expect(screen.getByText(/Expert Google Colab \/ FibColab/i)).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: 'Tableau de bord' }));
    await user.click(screen.getByRole('button', { name: /Ouvrir le Studio comparatif/i }));
    expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();
  });

  it('StudioView exercises single/list/range modes, options, pre-flight plan, cancel, and Colab modal', async () => {
    const user = userEvent.setup();
    const runningJob = {
      ...mockComputeJob,
      status: 'running' as const,
      targets: [
        { ...mockComputeJob.targets[0]!, status: 'running' as const },
        { ...mockComputeJob.targets[1]!, status: 'running' as const, error_code: 'ERR_TIMEOUT' as const },
      ],
    };
    const api = createMockApiClient({
      listJobs: vi.fn().mockResolvedValue({ jobs: [runningJob] }),
      runPlan: vi
        .fn()
        .mockResolvedValueOnce({
          ...mockPlanResponse,
          cpu: {
            ...mockPlanResponse.cpu!,
            feasible: false,
            reason: 'RAM insuffisante',
            warnings: ['NTT Compact actif sous -memory-limit < 48G'],
          },
          gpu: { ...mockPlanResponse.gpu!, ok: false, feasible: false, reason: 'VRAM insuffisante' },
          colab: { ...mockPlanResponse.colab!, requires_burn_rate: true, reason: 'Taux estimé' },
        })
        .mockRejectedValueOnce(new Error('plan error')),
    });

    render(<App apiClient={api} initialRoute="studio" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();
    });

    // Adjust global studio options
    await user.selectOptions(screen.getByLabelText(/--merkle-chunk/i), '32M');
    const precInput = screen.getByLabelText(/Précision scientifique/i);
    await user.clear(precInput);
    await user.type(precInput, '10');
    const primesInput = screen.getByLabelText(/Challenge primes/i);
    await user.clear(primesInput);
    await user.type(primesInput, '20');
    const timeoutInput = screen.getByLabelText(/Timeout \(s\)/i);
    await user.clear(timeoutInput);
    await user.type(timeoutInput, '900');
    await user.click(screen.getByLabelText(/Exporter \.fibc/i));

    await user.click(screen.getByRole('button', { name: /Planifier pré-vol/i }));
    await waitFor(() => {
      expect(screen.getByText(/^RAM insuffisante$/i)).toBeInTheDocument();
      expect(screen.getByText(/NTT Compact actif sous -memory-limit < 48G/i)).toBeInTheDocument();
      expect(screen.getByText(/^VRAM insuffisante$/i)).toBeInTheDocument();
    });

    // Trigger plan error path
    await user.click(screen.getByRole('button', { name: /Planifier pré-vol/i }));
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(/plan error/i);
    });

    // Cancel running job
    await user.click(screen.getByRole('button', { name: /Annuler le job/i }));
    expect(api.cancelJob).toHaveBeenCalledWith(runningJob.job_id);

    // Local compute submit
    await user.click(screen.getByRole('button', { name: /Lancer le calcul \(0 CU\)/i }));
    await waitFor(() => {
      expect(screen.getByText(/Parité multi-moteurs confirmée/i)).toBeInTheDocument();
    });
    expect(api.createJob).toHaveBeenCalledWith(
      expect.objectContaining({
        n: '1000000',
        merkle_chunk: '32M',
        export_fibc: true,
      }),
    );

    // Enable colab:gpu -> fill tier/maxcu/burn-rate, test modal cancel then confirm
    await user.click(screen.getByLabelText(/colab:gpu/i));
    await user.selectOptions(screen.getByLabelText(/Tier GPU Colab/i), 'T4');
    await user.type(screen.getByLabelText(/--burn-rate/i), '2.1');
    const maxCuInput = screen.getByLabelText(/Plafond --max-cu/i);
    await user.clear(maxCuInput);
    await user.type(maxCuInput, '5');

    await user.click(screen.getByRole('button', { name: /Lancer \(avec confirmation CU\)/i }));
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    await user.click(screen.getByRole('button', { name: /Lancer \(avec confirmation CU\)/i }));
    await user.click(screen.getByRole('button', { name: /Confirmer la dépense/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(
      expect.objectContaining({
        targets: expect.arrayContaining([
          expect.objectContaining({ target_id: 'colab:gpu', gpu_tier: 'T4', burn_rate: 2.1, confirm_spend_cu: true }),
        ]),
      }),
    );

    // Uncheck colab:gpu and submit list & range modes
    await user.click(screen.getByLabelText(/colab:gpu/i));
    await user.click(screen.getByRole('tab', { name: /Liste/i }));
    await user.click(screen.getByRole('button', { name: /Lancer le calcul/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ list: '1000,100000,1000000' }));

    await user.click(screen.getByRole('tab', { name: /Plage/i }));
    const rangeInput = screen.getByLabelText(/Plage A\.\.B/i);
    await user.clear(rangeInput);
    await user.type(rangeInput, '1..100');
    expect(screen.getByText(/dépasse 64 termes/i)).toBeInTheDocument();

    await user.clear(rangeInput);
    await user.type(rangeInput, '90..95');
    await user.click(screen.getByRole('button', { name: /Lancer le calcul/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ range: '90..95' }));

    // Verify cert button navigates to verify
    await user.click(screen.getAllByRole('button', { name: 'Vérifier cert' })[0]!);
    expect(screen.getByText(/Vérification & Artefacts confinés/i)).toBeInTheDocument();
  });

  it('CPUView validates -memory-limit, thresholds, and exercises every fibcalc v6 option across single/list/range', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient();

    render(<App apiClient={api} initialRoute="cpu" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByText(/Expert CPU \/ FibCalc/i)).toBeInTheDocument();
    });

    // Legacy calibration controls and fft/gmp algorithms must be removed (ADR-0019).
    expect(screen.queryByLabelText(/calibrat/i)).not.toBeInTheDocument();
    const algoSelect = screen.getByLabelText(/Algorithme/i) as HTMLSelectElement;
    expect(Array.from(algoSelect.options).map((o) => o.value)).toEqual(['fast', 'matrix', 'all']);
    expect(screen.getByText(/NTT Compact actif \(< 48G/i)).toBeInTheDocument();

    const memInput = screen.getByLabelText(/-memory-limit/i);
    await user.clear(memInput);
    await user.type(memInput, '8GiB');
    expect(screen.getByRole('button', { name: /Exécuter fibcalc/i })).toBeDisabled();

    await user.clear(memInput);
    await user.type(memInput, '64G');
    expect(screen.getByText(/0 < limite < 48G active automatiquement NTT Compact/i)).toBeInTheDocument();

    await user.clear(memInput);
    await user.type(memInput, '4G');

    // Negative threshold guards: -threshold/-fft-threshold reject < -1, -strassen-threshold rejects < 0.
    const thresholdInput = screen.getByLabelText(/-threshold \(parallélisme\)/i);
    await user.type(thresholdInput, '-2');
    expect(screen.getByRole('button', { name: /Exécuter fibcalc/i })).toBeDisabled();
    await user.clear(thresholdInput);
    await user.type(thresholdInput, '4096');

    const fftThresholdInput = screen.getByLabelText(/-fft-threshold/i);
    await user.type(fftThresholdInput, '-2');
    expect(screen.getByRole('button', { name: /Exécuter fibcalc/i })).toBeDisabled();
    await user.clear(fftThresholdInput);
    await user.type(fftThresholdInput, '-1');

    const strassenInput = screen.getByLabelText(/-strassen-threshold/i);
    await user.type(strassenInput, '-1');
    expect(screen.getByRole('button', { name: /Exécuter fibcalc/i })).toBeDisabled();
    await user.clear(strassenInput);
    await user.type(strassenInput, '2048');

    await user.selectOptions(algoSelect, 'matrix');
    await user.selectOptions(screen.getByLabelText(/-gc-control/i), 'aggressive');
    await user.selectOptions(screen.getByLabelText(/-merkle-chunk/i), '32M');
    const primes = screen.getByLabelText(/-challenge-primes/i);
    await user.clear(primes);
    await user.type(primes, '24');
    await user.click(screen.getByLabelText(/Exporter \.fibc/i));
    const timeout = screen.getByLabelText(/-timeout/i);
    await user.clear(timeout);
    await user.type(timeout, '600');
    const prec = screen.getByLabelText(/Précision \(-p\)/i);
    await user.clear(prec);
    await user.type(prec, '12');

    await user.click(screen.getByRole('button', { name: /Exécuter fibcalc/i }));
    expect(api.createJob).toHaveBeenCalledWith(
      expect.objectContaining({
        n: '1000000',
        merkle_chunk: '32M',
        precision: 12,
        challenge_primes: 24,
        export_fibc: true,
        timeout_sec: 600,
        targets: [
          {
            target_id: 'cpu:fibcalc',
            cpu_algo: 'matrix',
            memory_limit: '4G',
            gc_control: 'aggressive',
            threshold: 4096,
            fft_threshold: -1,
            strassen_threshold: 2048,
          },
        ],
      }),
    );

    await user.click(screen.getByRole('tab', { name: /Liste \(-list\)/i }));
    await user.type(screen.getByLabelText(/Liste d'indices/i), ',500');
    await user.click(screen.getByRole('button', { name: /Exécuter fibcalc/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ list: '93,94,100000,500' }));

    await user.click(screen.getByRole('tab', { name: /Plage \(-range\)/i }));
    const rangeInput = screen.getByLabelText(/Plage d'indices/i);
    await user.clear(rangeInput);
    await user.type(rangeInput, '10..20');
    await user.click(screen.getByRole('button', { name: /Exécuter fibcalc/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ range: '10..20' }));
  });

  it('GPUView exercises doctor, plan simulator, and every fibtitan calc & list parameter', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      runPlan: vi
        .fn()
        .mockResolvedValueOnce({
          ...mockPlanResponse,
          gpu: { ...mockPlanResponse.gpu!, reason: 'Mode OOC conseillé' },
        })
        .mockRejectedValueOnce(new Error('plan gpu fail')),
    });

    render(<App apiClient={api} initialRoute="gpu" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByText(/Expert GPU \/ FibTitan/i)).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: /Actualiser doctor/i }));
    expect(api.getDoctor).toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: /Simuler plan \(0 CU\)/i }));
    await waitFor(() => {
      expect(screen.getByText(/Toom-3 → Toom-3/i)).toBeInTheDocument();
      expect(screen.getByText(/Mode OOC conseillé/i)).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: /Simuler plan \(0 CU\)/i }));
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(/plan gpu fail/i);
    });

    await user.selectOptions(screen.getByLabelText(/--engine/i), 'cpu');
    await user.selectOptions(screen.getByLabelText(/--compact/i), 'sb3');
    await user.type(screen.getByLabelText(/--leaf-limbs/i), '131072');
    await user.selectOptions(screen.getByLabelText(/--checkpoint-policy/i), 'half');
    await user.selectOptions(screen.getByLabelText(/--merkle-chunk/i), '8M');
    const prec = screen.getByLabelText('Précision scientifique');
    await user.clear(prec);
    await user.type(prec, '9');
    const primes = screen.getByLabelText('Nombre de challenge primes');
    await user.clear(primes);
    await user.type(primes, '20');
    await user.type(screen.getByLabelText(/--resume/i), 'job_prev_1');
    await user.type(screen.getByLabelText(/--threads/i), '8');
    const timeout = screen.getByLabelText(/--timeout/i);
    await user.clear(timeout);
    await user.type(timeout, '3600');
    await user.click(screen.getByLabelText(/--punch-hole/i));
    await user.click(screen.getByLabelText(/--keep-checkpoints/i));
    await user.click(screen.getByLabelText(/Exporter \.fibc/i));

    await user.click(screen.getByRole('button', { name: /Lancer fibtitan calc/i }));
    expect(api.createJob).toHaveBeenCalledWith(
      expect.objectContaining({
        merkle_chunk: '8M',
        export_fibc: true,
        targets: [
          expect.objectContaining({
            target_id: 'gpu:cpu',
            compact: 'sb3',
            leaf_limbs: '131072',
            checkpoint_policy: 'half',
            resume: 'job_prev_1',
            threads: 8,
            punch_hole: false,
            keep_checkpoints: true,
          }),
        ],
      }),
    );

    await user.selectOptions(screen.getByLabelText(/--engine/i), 'inproc');
    await user.click(screen.getByRole('tab', { name: /list/i }));
    const listInput = screen.getByLabelText(/Liste d'indices/i);
    await user.clear(listInput);
    await user.type(listInput, '10,20');
    await user.click(screen.getByRole('button', { name: /Lancer fibtitan list/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(
      expect.objectContaining({
        list: '10,20',
        targets: [expect.objectContaining({ target_id: 'gpu:inproc' })],
      }),
    );
  });

  it('ColabView exercises 7 profiles, offline planner, paid flags, and <dialog> cancel/confirm', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      runPlan: vi
        .fn()
        .mockResolvedValueOnce({
          ...mockPlanResponse,
          colab: { ...mockPlanResponse.colab!, requires_burn_rate: true, reason: 'Estimé T4' },
        })
        .mockRejectedValueOnce(new Error('colab plan fail'))
        .mockResolvedValueOnce({
          ...mockPlanResponse,
          colab: {
            ...mockPlanResponse.colab!,
            gpu_profile: 'CPU',
            mode: 'cpu',
            regime: 'CPU',
            derived_timeout_sec: '0',
          },
        }),
    });

    render(<App apiClient={api} initialRoute="colab" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByText(/Planificateur CU hors-ligne — 7 profils/i)).toBeInTheDocument();
    });

    await user.click(screen.getByRole('radio', { name: /T4/i }));
    await user.click(screen.getByRole('button', { name: /Planifier hors-ligne/i }));
    await waitFor(() => {
      expect(screen.getByText(/Estimé T4/i)).toBeInTheDocument();
    });
    await user.click(screen.getByRole('button', { name: /Planifier hors-ligne/i }));
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(/colab plan fail/i);
    });

    // Selecting CPU profile must request colab_mode='cpu' and display 'Plan CPU · Mode cpu' (never 'Mode gpu').
    await user.click(screen.getByRole('radio', { name: /CPU uniquement/i }));
    await user.click(screen.getByRole('button', { name: /Planifier hors-ligne/i }));
    await waitFor(() => {
      expect(screen.getByText(/Plan CPU · Mode cpu/i)).toBeInTheDocument();
      expect(screen.getByText(/^Indisponible$/i)).toBeInTheDocument();
    });
    expect(api.runPlan).toHaveBeenLastCalledWith(
      expect.objectContaining({ gpu_profile: 'CPU', colab_mode: 'cpu', targets: ['colab:cpu'] }),
    );
    await user.click(screen.getByRole('radio', { name: /T4/i }));

    await user.click(screen.getByRole('tab', { name: /probe/i }));
    await user.click(screen.getByRole('tab', { name: /run CPU/i }));
    await user.click(screen.getByRole('tab', { name: /cross-verify/i }));

    const maxCu = screen.getByLabelText(/--max-cu/i);
    await user.clear(maxCu);
    await user.type(maxCu, '8');
    await user.selectOptions(screen.getByLabelText(/--merkle-chunk/i), '16M');
    await user.selectOptions(screen.getByLabelText(/--cpu-algo/i), 'matrix');
    await user.type(screen.getByLabelText(/Réutiliser session/i), 'fc-custom-1');
    const prec = screen.getByLabelText(/-p \/ --precision/i);
    await user.clear(prec);
    await user.type(prec, '10');
    const primes = screen.getByLabelText(/--challenge-primes/i);
    await user.clear(primes);
    await user.type(primes, '20');
    await user.type(screen.getByLabelText(/--lease-file/i), 'leases.json');

    await user.click(screen.getByLabelText(/--fallback-tier/i));
    await user.click(screen.getByLabelText(/--fallback-cpu/i));
    await user.click(screen.getByLabelText(/--high-mem/i));
    await user.click(screen.getByLabelText(/--allow-unmeasured/i));
    await user.click(screen.getByLabelText(/--remote-fibc-verify/i));
    await user.click(screen.getByLabelText(/--checkpoint/i));
    await user.click(screen.getByLabelText(/--keep-session/i));
    await user.click(screen.getByLabelText(/--export-notebook/i));

    await user.click(screen.getByRole('button', { name: /Exécuter cross-verify/i }));
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    await user.click(screen.getByRole('button', { name: /Exécuter cross-verify/i }));
    await user.click(screen.getByRole('button', { name: /Confirmer la dépense/i }));
    expect(api.createJob).toHaveBeenCalledWith(
      expect.objectContaining({
        targets: [
          expect.objectContaining({
            target_id: 'colab:cross-verify',
            confirm_spend_cu: true,
            fallback_tier: true,
            fallback_cpu: true,
            high_mem: true,
            allow_unmeasured: true,
            remote_fibc_verify: true,
            colab_checkpoint: true,
            keep_session: true,
            export_notebook: true,
            session: 'fc-custom-1',
            lease_file: 'leases.json',
          }),
        ],
      }),
    );
  });

  it('ColabView exercises sessions up/url/stop and 0-CU kill switches', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      colabSessionUrl: vi
        .fn()
        .mockResolvedValueOnce({ ok: true, session: 'fc-ckp-1234', url: 'https://colab.mock/s1' })
        .mockRejectedValueOnce(new Error('url fail')),
    });

    render(<App apiClient={api} initialRoute="colab" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByText(/Sessions Colab actives/i)).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: /Actualiser statut/i }));
    expect(api.getColabStatus).toHaveBeenCalled();

    const ttl = screen.getByLabelText(/TTL session up/i);
    await user.clear(ttl);
    await user.type(ttl, '1200');
    await user.click(screen.getByRole('button', { name: /Démarrer session \(up\)/i }));
    await user.click(screen.getByRole('button', { name: /Confirmer la dépense/i }));
    expect(api.colabSessionUp).toHaveBeenCalledWith(
      expect.objectContaining({ ttl_sec: 1200, confirm_spend_cu: true }),
    );

    await user.click(screen.getByRole('button', { name: /Réutiliser \(-s\)/i }));
    await user.click(screen.getByRole('button', { name: /URL \(0 CU\)/i }));
    await waitFor(() => {
      expect(screen.getByText(/https:\/\/colab\.mock\/s1/i)).toBeInTheDocument();
    });
    await user.click(screen.getAllByRole('button', { name: 'Fermer' }).at(-1)!);
    await user.click(screen.getByRole('button', { name: /URL \(0 CU\)/i }));

    await user.click(screen.getByRole('button', { name: /^Stop \(0 CU\)$/i }));
    expect(api.colabStop).toHaveBeenCalledWith({ scope: 'single', session: 'fc-ckp-1234' });
    await user.click(screen.getByRole('button', { name: /Purger orphelins \(0 CU\)/i }));
    await user.click(screen.getByRole('button', { name: /Arrêt d'urgence — Stop all/i }));
  });

  it('VerifyView inspects BigInt certs, verifies with fibcalc, handles MISMATCH diffs, and downloads via ticket', async () => {
    const user = userEvent.setup();
    const api = createMockApiClient({
      compareCerts: vi.fn().mockResolvedValue({
        match: false,
        status: 'MISMATCH',
        diffs: [{ field: 'merkle_root_sha256', left: 'aaa', right: 'bbb' }],
        raw_output: 'status=MISMATCH\ndiff=merkle_root_sha256',
        elapsed_ms: '50',
        error_code: 'ERR_VERIFY_FAILED',
      }),
    });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    render(<App apiClient={api} initialRoute="verify" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getAllByText('job_gpu.cert.json').length).toBeGreaterThanOrEqual(1);
    });

    await user.selectOptions(screen.getByLabelText('--merkle-chunk'), '16M');
    const primes = screen.getByLabelText('Challenge primes');
    await user.clear(primes);
    await user.type(primes, '20');
    await user.type(screen.getByLabelText(/Racine Merkle attendue/i), 'c'.repeat(64));
    await user.type(screen.getByLabelText(/--verify-merkle-chunk/i), '0');
    await user.click(screen.getByLabelText(/Exiger signature Ed25519/i));

    await user.click(screen.getAllByRole('button', { name: 'Inspecter' })[0]!);
    expect(screen.getByText(/low_limbs \(2\)/i)).toBeInTheDocument();

    // With fibtitan, verify_merkle_chunk is sent.
    await user.click(screen.getAllByRole('button', { name: 'Vérifier' })[0]!);
    await waitFor(() => {
      expect(api.verifyArtifact).toHaveBeenCalledWith(
        expect.objectContaining({
          verifier: 'fibtitan',
          merkle_root: 'c'.repeat(64),
          verify_merkle_chunk: '0',
          require_ed25519: true,
        }),
      );
    });

    // With fibcalc, --verify-merkle-chunk is disabled and omitted (backend rejects it with 400).
    await user.selectOptions(screen.getByLabelText('Vérificateur'), 'fibcalc');
    expect(screen.getByLabelText(/--verify-merkle-chunk/i)).toBeDisabled();
    await user.click(screen.getAllByRole('button', { name: 'Vérifier' })[0]!);
    await waitFor(() => {
      expect(api.verifyArtifact).toHaveBeenLastCalledWith(
        expect.objectContaining({
          verifier: 'fibcalc',
          merkle_root: 'c'.repeat(64),
          require_ed25519: true,
        }),
      );
    });
    const lastVerifyArg = vi.mocked(api.verifyArtifact).mock.calls.at(-1)?.[0];
    expect(lastVerifyArg?.verify_merkle_chunk).toBeUndefined();

    await user.selectOptions(screen.getByLabelText('Certificat gauche'), 'job_gpu.cert.json');
    await user.selectOptions(screen.getByLabelText('Certificat droit'), 'job_cpu.cert.json');
    await user.click(screen.getByRole('button', { name: /Comparer les 2 certificats/i }));
    await waitFor(() => {
      expect(screen.getByText(/MISMATCH \(ERR_VERIFY_FAILED\)/i)).toBeInTheDocument();
      expect(screen.getByText(/aaa ≠ bbb/i)).toBeInTheDocument();
    });

    await user.click(screen.getAllByRole('button', { name: /Télécharger \(30s\)/i })[0]!);
    expect(api.createArtifactTicket).toHaveBeenCalledWith('certs', 'job_gpu.cert.json');
    clickSpy.mockRestore();

    await user.click(screen.getByRole('tab', { name: /Contrats dorés/i }));
    expect(screen.getByText('fib_94.fibc')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Actualiser la liste/i }));
  });

  it('HistoryView exercises all sort keys, filters, CSV server/fallback export, and open action', async () => {
    const user = userEvent.setup();
    const job2 = {
      ...mockComputeJob,
      job_id: 'job_cpu_2',
      n: '0',
      list: '10,100,1000',
      elapsed_ms: '1200',
      created_at: '2026-12-24T13:00:00Z',
      targets: [{ ...mockComputeJob.targets[1]! }],
    };
    const job3 = {
      ...mockComputeJob,
      job_id: 'job_colab_3',
      n: '0',
      range: '0..10',
      elapsed_ms: '2500',
      created_at: '2026-12-24T11:00:00Z',
      targets: [{ ...mockComputeJob.targets[0]!, target_id: 'colab:gpu' }],
    };

    const api = createMockApiClient({
      getHistory: vi.fn().mockResolvedValue({ jobs: [mockComputeJob, job2, job3], total: 3 }),
      getHistoryCsv: vi
        .fn()
        .mockResolvedValueOnce('job_id,n\nj1,1000\n')
        .mockRejectedValueOnce(new Error('csv error')),
    });

    const createUrl = vi.fn().mockReturnValue('blob:hist');
    const revokeUrl = vi.fn();
    vi.stubGlobal('URL', { ...URL, createObjectURL: createUrl, revokeObjectURL: revokeUrl });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    render(<App apiClient={api} initialRoute="history" enableSSE={false} />);

    await waitFor(() => {
      expect(screen.getByRole('img', { name: /Comparatif des latences/i })).toBeInTheDocument();
      expect(screen.getByText('10,100,1000')).toBeInTheDocument();
      expect(screen.getByText('0..10')).toBeInTheDocument();
    });

    // Guard min_n > max_n disables apply button with inline error.
    await user.type(screen.getByLabelText(/Indice N minimal/i), '500');
    await user.type(screen.getByLabelText(/Indice N maximal/i), '100');
    expect(screen.getByText(/minimal supérieur/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Appliquer les filtres/i })).toBeDisabled();
    await user.clear(screen.getByLabelText(/Indice N minimal/i));
    await user.clear(screen.getByLabelText(/Indice N maximal/i));

    await user.selectOptions(screen.getByLabelText('Moteur'), 'gpu');
    await user.selectOptions(screen.getByLabelText('Statut'), 'completed');
    await user.type(screen.getByLabelText(/Indice N minimal/i), '100');
    await user.type(screen.getByLabelText(/Indice N maximal/i), '999999999999');
    await user.click(screen.getByRole('button', { name: /Appliquer les filtres/i }));
    expect(api.getHistory).toHaveBeenCalledWith(
      expect.objectContaining({ engine: 'gpu', status: 'completed', min_n: '100', max_n: '999999999999' }),
    );

    await user.selectOptions(screen.getByLabelText('Tri'), 'n_desc');
    await user.selectOptions(screen.getByLabelText('Tri'), 'elapsed_asc');
    await user.selectOptions(screen.getByLabelText('Tri'), 'elapsed_desc');

    await user.click(screen.getByRole('button', { name: 'Exporter JSON' }));
    await user.click(screen.getByRole('button', { name: 'Exporter CSV' }));
    await user.click(screen.getByRole('button', { name: 'Exporter CSV' }));

    await user.click(screen.getAllByRole('button', { name: 'Ouvrir' })[0]!);
    expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();

    clickSpy.mockRestore();
    vi.unstubAllGlobals();
  });

  it('J5: GPUView checkpoints inventory/resume/delete, VerifyView MerkleProofTree, Colab/Studio SSH USD mode, and CPU progress', async () => {
    const user = userEvent.setup();
    const runningCpuJob = {
      ...mockComputeJob,
      status: 'running' as const,
      targets: [
        { ...mockComputeJob.targets[1]!, status: 'running' as const },
      ],
    };
    const api = createMockApiClient({
      listJobs: vi.fn().mockResolvedValue({ jobs: [runningCpuJob] }),
    });

    // 1. GPUView: list, resume (--resume), and delete (D-08) checkpoints
    const { unmount } = render(<App apiClient={api} initialRoute="gpu" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByText('job_20261228_ckpt_wsl')).toBeInTheDocument();
      expect(screen.getByText('job_20261228_ckpt_win')).toBeInTheDocument();
    });
    await user.click(screen.getAllByRole('button', { name: /Reprendre \(--resume\)/i })[0]!);
    expect((screen.getByLabelText(/--resume/i) as HTMLInputElement).value).toBe('job_20261228_ckpt_wsl');
    await user.click(screen.getAllByRole('button', { name: /Supprimer \(D-08\)/i })[0]!);
    expect(api.deleteCheckpoint).toHaveBeenCalledWith('job_20261228_ckpt_wsl');
    unmount();

    // 2. VerifyView: renders MerkleProofTree SVG when merkle_proof is returned
    const { unmount: unmountVerify } = render(<App apiClient={api} initialRoute="verify" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getAllByText('job_gpu.cert.json').length).toBeGreaterThanOrEqual(1);
    });
    await user.click(screen.getAllByRole('button', { name: 'Vérifier' })[0]!);
    await waitFor(() => {
      expect(screen.getByTestId('merkle-proof-tree')).toBeInTheDocument();
      expect(screen.getByRole('img', { name: /Preuve d'inclusion Merkle RFC 6962/i })).toBeInTheDocument();
    });
    unmountVerify();

    // 3. ColabView: switch to SSH VM (USD/h), fill fields, open USD confirm modal, confirm
    const { unmount: unmountColab } = render(<App apiClient={api} initialRoute="colab" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByRole('tab', { name: /SSH VM \(USD\/h\)/i })).toBeInTheDocument();
    });
    await user.click(screen.getByRole('tab', { name: /SSH VM \(USD\/h\)/i }));
    await user.type(screen.getByLabelText(/--ssh-host/i), 'gpu-nvme.internal');
    await user.type(screen.getByLabelText(/--ssh-key/i), '/home/ubuntu/.ssh/id_ed25519');
    await user.type(screen.getByLabelText(/--ssh-known-hosts/i), '/home/ubuntu/.ssh/known_hosts');
    await user.click(screen.getByLabelText(/--resume depuis/i));
    await user.click(screen.getByRole('button', { name: /confirmation USD/i }));
    expect(screen.getByText(/Confirmation de dépense VM SSH \(USD\)/i)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Confirmer la dépense.*USD/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(
      expect.objectContaining({
        targets: [
          expect.objectContaining({
            provider: 'ssh',
            ssh_host: 'gpu-nvme.internal',
            ssh_key: '/home/ubuntu/.ssh/id_ed25519',
            confirm_spend: true,
          }),
        ],
      }),
    );
    unmountColab();

    // 4. StudioView: toggle SSH VM (USD/h) and open USD modal + cancel
    const { unmount: unmountStudio } = render(<App apiClient={api} initialRoute="studio" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByText(/Studio comparatif multi-moteurs/i)).toBeInTheDocument();
    });
    await user.click(screen.getByLabelText(/colab:gpu/i));
    await user.click(screen.getByRole('tab', { name: /SSH VM \(USD\/h\)/i }));
    await user.type(screen.getByLabelText(/--ssh-host/i), '10.0.0.77');
    await user.type(screen.getByLabelText(/--ssh-key/i), '/keys/id_ed25519');
    await user.click(screen.getByRole('button', { name: /Lancer \(avec confirmation USD\)/i }));
    expect(screen.getByText(/Confirmation de dépense VM SSH \(USD\)/i)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    unmountStudio();

    // 5. CPUView: running CPU job displays progress bar
    render(<App apiClient={api} initialRoute="cpu" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByText(/Calcul CPU en cours/i)).toBeInTheDocument();
    });
  });

  it('J6: sequence selectors (#studio/#cpu/#gpu/#colab), .lucc & TitanCert v1.2 Pell Identity OK/FAIL (#verify & #history)', async () => {
    const user = userEvent.setup();
    const certV12Pair = {
      cert_version: 'titancert-v1.2',
      protocol_version: 4,
      engine: 'cuda',
      regime: 'R2',
      sequence: 'pair' as const,
      n: '93',
      bitlen: '64',
      limbs: '1',
      fibc_sha256: 'a'.repeat(64),
      boundary_sha256: 'b'.repeat(64),
      low_limbs: ['12200160415121876738'],
      top_limbs: ['12200160415121876738'],
      sci: '1.220016e+19',
      sci_precision: 7,
      parent_cassini_ok: true,
      step_mod_ok: true,
      challenge_primes: ['9223372036854775783'],
      residues: ['42'],
      merkle_chunk_bytes: '16777216',
      merkle_root_sha256: 'c'.repeat(64),
      lucas_bitlen: '65',
      lucas_limbs: '2',
      lucc_sha256: 'd'.repeat(64),
      lucas_boundary_sha256: 'e'.repeat(64),
      lucas_low_limbs: ['8833643950905017980', '1'],
      lucas_top_limbs: ['8833643950905017980', '1'],
      lucas_sci: '2.728039e+19',
      lucas_residues: ['99'],
      lucas_merkle_root_sha256: 'f'.repeat(64),
      lucas_identity_ok: true,
      cert_sha256: '1'.repeat(64),
    };
    const lucasJob = {
      ...mockComputeJob,
      job_id: 'job_j6_lucas_93',
      sequence: 'lucas' as const,
      n: '93',
      targets: [
        {
          ...mockComputeJob.targets[0]!,
          sequence: 'lucas' as const,
          sci: '',
          fibc_sha256: '',
          merkle_root_sha256: '',
          lucas_bitlen: '65',
          lucas_limbs: '2',
          lucas_sci: '2.728039e+19',
          lucc_sha256: 'd'.repeat(64),
          lucas_merkle_root_sha256: 'f'.repeat(64),
          lucas_identity_ok: true,
        },
        {
          ...mockComputeJob.targets[1]!,
          sequence: 'lucas' as const,
          sci: '',
          fibc_sha256: '',
          merkle_root_sha256: '',
          lucas_bitlen: '65',
          lucas_limbs: '2',
          lucas_sci: '2.728039e+19',
          lucc_sha256: 'd'.repeat(64),
          lucas_merkle_root_sha256: 'f'.repeat(64),
          lucas_identity_ok: true,
        },
      ],
    };
    const pellFailJob = {
      ...mockComputeJob,
      job_id: 'job_j6_pell_fail',
      sequence: 'pair' as const,
      n: '93',
      targets: [
        {
          ...mockComputeJob.targets[0]!,
          sequence: 'pair' as const,
          lucas_sci: '2.728039e+19',
          lucc_sha256: 'd'.repeat(64),
          lucas_identity_ok: false,
        },
      ],
    };

    const api = createMockApiClient({
      listJobs: vi.fn().mockResolvedValue({ jobs: [lucasJob] }),
      getHistory: vi.fn().mockResolvedValue({ jobs: [lucasJob, pellFailJob], total: 2 }),
      listArtifacts: vi.fn().mockResolvedValue({
        certs: [
          {
            scope: 'certs',
            id: 'job_pair_93.cert.json',
            size_bytes: '3200',
            mod_time: '2026-12-28T14:00:00Z',
            kind: 'cert',
            preview: certV12Pair,
          },
        ],
        exports: [
          {
            scope: 'exports',
            id: 'lucas_93.lucc',
            size_bytes: '40',
            mod_time: '2026-12-28T14:01:00Z',
            kind: 'lucc',
          },
        ],
        contracts: [
          {
            scope: 'contracts',
            id: 'lucas_93.lucc',
            size_bytes: '40',
            mod_time: '2026-12-28T14:00:00Z',
            kind: 'lucc',
          },
        ],
      }),
      verifyArtifact: vi
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          verifier: 'fibtitan',
          scope: 'contracts',
          id: 'lucas_93.lucc',
          status: 'VERIFIED_END_TO_END',
          sequence: 'lucas',
          n: '93',
          lucas_bitlen: '65',
          lucas_limbs: '2',
          lucas_sci: '2.728039e+19',
          lucc_sha256: 'd'.repeat(64),
          lucas_boundary_sha256: 'e'.repeat(64),
          lucas_merkle_root_sha256: 'f'.repeat(64),
          lucas_identity_ok: true,
          merkle_verified: true,
          ed25519_verified: false,
          elapsed_ms: '4',
          error_code: 'OK',
        })
        .mockResolvedValueOnce({
          ok: false,
          verifier: 'fibtitan',
          scope: 'certs',
          id: 'job_pair_93.cert.json',
          status: 'FAILED',
          sequence: 'pair',
          n: '93',
          lucas_identity_ok: false,
          elapsed_ms: '3',
          error_code: 'ERR_VERIFY_FAILED',
          error: 'Pell mismatch',
        }),
    });

    // 1. StudioView: select lucas & submit + parity banner & Pell Identity OK
    const { unmount: uStudio } = render(<App apiClient={api} initialRoute="studio" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByLabelText(/Séquence \(--sequence\)/i)).toBeInTheDocument();
    });
    expect(screen.getByText(/Parité multi-moteurs confirmée/i)).toBeInTheDocument();
    expect(screen.getAllByText('Pell Identity OK').length).toBeGreaterThanOrEqual(1);
    await user.selectOptions(screen.getByLabelText(/Séquence \(--sequence\)/i), 'pair');
    await user.click(screen.getByRole('button', { name: /Lancer le calcul \(0 CU\)/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ sequence: 'pair' }));
    uStudio();

    // 2. CPUView: select lucas & submit
    const { unmount: uCpu } = render(<App apiClient={api} initialRoute="cpu" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByLabelText(/-sequence/i)).toBeInTheDocument();
    });
    await user.selectOptions(screen.getByLabelText(/-sequence/i), 'lucas');
    await user.click(screen.getByRole('button', { name: /Exécuter fibcalc \(0 CU\)/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ sequence: 'lucas' }));
    uCpu();

    // 3. GPUView: select pair & submit
    const { unmount: uGpu } = render(<App apiClient={api} initialRoute="gpu" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByLabelText(/--sequence/i)).toBeInTheDocument();
    });
    await user.selectOptions(screen.getByLabelText(/--sequence/i), 'pair');
    await user.click(screen.getByRole('button', { name: /Simuler plan \(0 CU\)/i }));
    expect(api.runPlan).toHaveBeenLastCalledWith(expect.objectContaining({ sequence: 'pair' }));
    await user.click(screen.getByRole('button', { name: /Lancer fibtitan calc/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ sequence: 'pair' }));
    uGpu();

    // 4. ColabView: select lucas & open confirm modal + confirm
    const { unmount: uColab } = render(<App apiClient={api} initialRoute="colab" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByLabelText(/--sequence/i)).toBeInTheDocument();
    });
    await user.selectOptions(screen.getByLabelText(/--sequence/i), 'lucas');
    await user.click(screen.getByRole('button', { name: /Exécuter run-gpu \(confirmation CU\)/i }));
    await user.click(screen.getByRole('button', { name: /Confirmer la dépense/i }));
    expect(api.createJob).toHaveBeenLastCalledWith(expect.objectContaining({ sequence: 'lucas' }));
    uColab();

    // 5. VerifyView: inspect TitanCert v1.2 (pair), verify lucas_93.lucc (Pell OK) and Pell FAIL
    const { unmount: uVerify } = render(<App apiClient={api} initialRoute="verify" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getAllByText('job_pair_93.cert.json').length).toBeGreaterThanOrEqual(1);
    });
    await user.click(screen.getAllByRole('button', { name: 'Inspecter' })[0]!);
    expect(screen.getByText('Sequence: pair')).toBeInTheDocument();
    expect(screen.getByText('Pell Identity OK')).toBeInTheDocument();
    expect(screen.getByText(/lucas_low_limbs \(2\)/i)).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /Contrats dorés/i }));
    expect(screen.getByText('lucas_93.lucc')).toBeInTheDocument();
    await user.click(screen.getAllByRole('button', { name: 'Vérifier' })[0]!);
    await waitFor(() => {
      expect(screen.getByText('Sequence: lucas')).toBeInTheDocument();
      expect(screen.getAllByText('Pell Identity OK').length).toBeGreaterThanOrEqual(1);
    });

    await user.click(screen.getByRole('tab', { name: /Certificats/i }));
    await user.click(screen.getAllByRole('button', { name: 'Vérifier' })[0]!);
    await waitFor(() => {
      expect(screen.getByText('Pell Identity FAIL')).toBeInTheDocument();
    });
    uVerify();

    // 6. HistoryView: displays Sequence badges and Pell Identity OK / FAIL
    render(<App apiClient={api} initialRoute="history" enableSSE={false} />);
    await waitFor(() => {
      expect(screen.getByText('Pell Identity OK')).toBeInTheDocument();
      expect(screen.getByText('Pell Identity FAIL')).toBeInTheDocument();
      expect(screen.getByText('lucas')).toBeInTheDocument();
      expect(screen.getByText('pair')).toBeInTheDocument();
    });
  });
});
