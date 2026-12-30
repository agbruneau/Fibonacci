import { useMemo, useState, type ReactElement } from 'react';
import { ColabConfirmModal, type ColabConfirmSummary } from '../components/ColabConfirmModal';
import { IndexInput } from '../components/IndexInput';
import { LogViewer } from '../components/LogViewer';
import { ProofBadge } from '../components/ProofBadge';
import { StatusBadge } from '../components/StatusBadge';
import { collectJobLogs, useCockpit } from '../context/CockpitContext';
import { formatBytes, formatDurationMs, formatUint64Grouped, parseIndexBigInt } from '../lib/bigint';
import {
  COLAB_PROFILES,
  MAX_SSH_TIMEOUT_SEC,
  MERKLE_CHUNK_OPTIONS,
  formatJobInputSpec,
  isColabTarget,
  isStreamingProgressTarget,
  validateColabBudget,
  validateIndexList,
  validateIndexRange,
  validateSSHBudget,
} from '../lib/validators';
import type {
  ColabGPUTier,
  CreateJobRequest,
  JobTargetRequest,
  PlanResponseDTO,
  RemoteProvider,
  SequenceMode,
  TargetID,
} from '../types/api';

type InputMode = 'single' | 'list' | 'range';

interface StudioTargetOption {
  id: TargetID;
  label: string;
  group: 'CPU' | 'GPU' | 'Colab';
  note: string;
}

const STUDIO_TARGETS: readonly StudioTargetOption[] = [
  { id: 'cpu:fibcalc', label: 'cpu:fibcalc', group: 'CPU', note: 'Natif Win / WSL2' },
  { id: 'gpu:inproc', label: 'gpu:inproc', group: 'GPU', note: 'Go R0/R1 Win' },
  { id: 'gpu:cpu', label: 'gpu:cpu', group: 'GPU', note: 'Worker C++20 WSL2' },
  { id: 'gpu:cuda', label: 'gpu:cuda', group: 'GPU', note: 'CUDA RTX 5080 WSL2' },
  { id: 'colab:probe', label: 'colab:probe', group: 'Colab', note: 'Sonde ≤ 1,0 CU' },
  { id: 'colab:gpu', label: 'colab:gpu', group: 'Colab', note: 'GPU distant opt-in' },
  { id: 'colab:cpu', label: 'colab:cpu', group: 'Colab', note: 'CPU distant opt-in' },
  { id: 'colab:cross-verify', label: 'colab:cross-verify', group: 'Colab', note: 'Double moteur CPU×GPU' },
];

const TARGET_STATUS_FR: Readonly<Record<string, string>> = {
  queued: 'En file',
  running: 'En cours',
  completed: 'Terminé',
  failed: 'Échec',
  canceled: 'Annulé',
};

export function StudioView(): ReactElement {
  const {
    api,
    jobs,
    colabStatus,
    progressMap,
    logsByJob,
    activeJobId,
    submitJob,
    cancelJob,
    reportError,
    announce,
    navigate,
  } = useCockpit();

  const [mode, setMode] = useState<InputMode>('single');
  const [sequence, setSequence] = useState<SequenceMode>('fib');
  const [nValue, setNValue] = useState<string>('1000000');
  const [listValue, setListValue] = useState<string>('1000,100000,1000000');
  const [rangeValue, setRangeValue] = useState<string>('90..100');
  const [selectedTargets, setSelectedTargets] = useState<TargetID[]>(['cpu:fibcalc', 'gpu:inproc']);
  const [merkleChunk, setMerkleChunk] = useState<string>('16M');
  const [precision, setPrecision] = useState<number>(7);
  const [challengePrimes, setChallengePrimes] = useState<number>(16);
  const [timeoutSec, setTimeoutSec] = useState<number>(1800);
  const [exportFibc, setExportFibc] = useState<boolean>(false);

  // Remote quick options when a colab:* target is selected (Colab CU vs SSH USD/h)
  const [remoteProvider, setRemoteProvider] = useState<RemoteProvider>('colab');
  const [colabTier, setColabTier] = useState<ColabGPUTier>('L4');
  const [colabMaxCu, setColabMaxCu] = useState<number>(10.0);
  const [colabBurnRate, setColabBurnRate] = useState<string>('');
  const [sshHost, setSshHost] = useState<string>('');
  const [sshPort, setSshPort] = useState<number>(22);
  const [sshUser, setSshUser] = useState<string>('ubuntu');
  const [sshKey, setSshKey] = useState<string>('');
  const [sshHourlyUsd, setSshHourlyUsd] = useState<string>('1.50');
  const [sshMaxUsd, setSshMaxUsd] = useState<number>(5.0);
  const [sshWorkDir, setSshWorkDir] = useState<string>('/var/tmp/fibcolab');

  const [plan, setPlan] = useState<PlanResponseDTO | null>(null);
  const [planning, setPlanning] = useState<boolean>(false);
  const [submitting, setSubmitting] = useState<boolean>(false);
  const [pendingRequest, setPendingRequest] = useState<CreateJobRequest | null>(null);
  const [modalSummary, setModalSummary] = useState<ColabConfirmSummary | null>(null);

  const hasColabTarget = selectedTargets.some(isColabTarget);
  const isProbeOnly = selectedTargets.filter(isColabTarget).every((t) => t === 'colab:probe');

  const activeJob = useMemo(() => {
    if (activeJobId) {
      const found = jobs.find((j) => j.job_id === activeJobId);
      if (found) {
        return found;
      }
    }
    return jobs.find((j) => j.job_kind === 'compute');
  }, [jobs, activeJobId]);

  const activeLogs = useMemo(
    () => collectJobLogs(activeJob, activeJob ? logsByJob[activeJob.job_id] : undefined),
    [activeJob, logsByJob],
  );

  const hasMultiEngineParity = useMemo(() => {
    if (!activeJob) {
      return false;
    }
    const seq = activeJob.sequence ?? 'fib';
    const completed = activeJob.targets.filter((t) => {
      if (t.status !== 'completed') {
        return false;
      }
      if (seq === 'lucas') {
        return Boolean(t.lucas_sci) && Boolean(t.lucc_sha256);
      }
      return Boolean(t.sci) && Boolean(t.fibc_sha256) && Boolean(t.merkle_root_sha256);
    });
    if (completed.length < 2) {
      return false;
    }
    const first = completed[0]!;
    if (seq === 'lucas') {
      return completed.every(
        (t) =>
          t.lucas_sci === first.lucas_sci &&
          t.lucc_sha256 === first.lucc_sha256 &&
          t.lucas_merkle_root_sha256 === first.lucas_merkle_root_sha256,
      );
    }
    return completed.every(
      (t) =>
        t.sci === first.sci &&
        t.fibc_sha256 === first.fibc_sha256 &&
        t.merkle_root_sha256 === first.merkle_root_sha256 &&
        (seq !== 'pair' || (t.lucas_sci === first.lucas_sci && t.lucc_sha256 === first.lucc_sha256)),
    );
  }, [activeJob]);

  const toggleTarget = (id: TargetID): void => {
    setSelectedTargets((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const validationError = useMemo(() => {
    if (selectedTargets.length === 0) {
      return 'Sélectionnez au moins une cible de calcul.';
    }
    if (mode === 'single') {
      const parsed = parseIndexBigInt(nValue);
      if (!parsed.ok) {
        return parsed.error;
      }
    } else if (mode === 'list') {
      const parsed = validateIndexList(listValue);
      if (!parsed.ok) {
        return parsed.error;
      }
    } else {
      const parsed = validateIndexRange(rangeValue);
      if (!parsed.ok) {
        return parsed.error;
      }
      if (parsed.count > 64n && selectedTargets.some((t) => t.startsWith('gpu:'))) {
        return 'La plage dépasse 64 termes : limite d’expansion GPU dépassée (utilisez CPU seul ou ≤ 64 termes).';
      }
    }
    if (hasColabTarget) {
      if (remoteProvider === 'ssh') {
        const hourly = sshHourlyUsd.trim() ? Number(sshHourlyUsd) : undefined;
        const check = validateSSHBudget({
          sshHost,
          sshPort,
          sshUser,
          sshKey,
          remoteWorkDir: sshWorkDir,
          hourlyRateUsd: hourly,
          maxUsd: sshMaxUsd,
          timeoutSec,
        });
        if (!check.valid) {
          return check.error;
        }
      } else {
        const effectiveMaxCu = isProbeOnly ? Math.min(colabMaxCu, 1.0) : colabMaxCu;
        const burn = colabBurnRate.trim() ? Number(colabBurnRate) : undefined;
        const check = validateColabBudget({
          gpuTier: colabTier,
          maxCu: effectiveMaxCu,
          burnRate: burn,
          allowUnmeasured: false,
        });
        if (!check.valid) {
          return check.error;
        }
      }
    }
    return null;
  }, [
    selectedTargets,
    mode,
    nValue,
    listValue,
    rangeValue,
    hasColabTarget,
    remoteProvider,
    sshHost,
    sshPort,
    sshUser,
    sshKey,
    sshWorkDir,
    sshHourlyUsd,
    sshMaxUsd,
    timeoutSec,
    isProbeOnly,
    colabMaxCu,
    colabBurnRate,
    colabTier,
  ]);

  const handlePlan = async (): Promise<void> => {
    const parsed = parseIndexBigInt(nValue);
    if (!parsed.ok) {
      return;
    }
    setPlanning(true);
    try {
      const res = await api.runPlan({
        n: parsed.canonical,
        sequence,
        targets: selectedTargets,
        gpu_profile: colabTier === 'L4' ? 'L4' : colabTier === 'A100' ? 'A100-40' : colabTier === 'T4' ? 'T4' : colabTier === 'H100' ? 'H100-80' : colabTier === 'G4' ? 'G4-96' : 'CPU',
      });
      setPlan(res);
      announce('Planification pré-vol (0 CU) terminée.');
    } catch (err) {
      reportError(err, 'Échec de la planification pré-vol.');
    } finally {
      setPlanning(false);
    }
  };

  const buildJobRequest = (confirmSpend: boolean): CreateJobRequest | null => {
    const burn = colabBurnRate.trim() ? Number(colabBurnRate) : undefined;
    const hourlyUsd = sshHourlyUsd.trim() ? Number(sshHourlyUsd) : undefined;
    const targets: JobTargetRequest[] = selectedTargets.map((tid) => {
      if (isColabTarget(tid)) {
        if (remoteProvider === 'ssh') {
          const req: JobTargetRequest = {
            target_id: tid,
            provider: 'ssh',
            ssh_host: sshHost.trim(),
            ssh_port: sshPort,
            ssh_user: sshUser.trim(),
            ssh_key: sshKey.trim(),
            remote_work_dir: sshWorkDir.trim() || '/var/tmp/fibcolab',
            max_usd: sshMaxUsd,
            confirm_spend: confirmSpend,
          };
          if (hourlyUsd !== undefined && Number.isFinite(hourlyUsd) && hourlyUsd > 0) {
            req.hourly_rate_usd = hourlyUsd;
          }
          return req;
        }
        const cap = tid === 'colab:probe' ? Math.min(colabMaxCu, 1.0) : colabMaxCu;
        const req: JobTargetRequest = {
          target_id: tid,
          provider: 'colab',
          gpu_tier: colabTier,
          max_cu: cap,
          confirm_spend_cu: confirmSpend,
        };
        if (burn !== undefined && Number.isFinite(burn) && burn > 0) {
          req.burn_rate = burn;
        }
        return req;
      }
      if (tid === 'cpu:fibcalc') {
        return { target_id: tid, cpu_algo: 'fast' };
      }
      return {
        target_id: tid,
        gpu_engine: tid === 'gpu:inproc' ? 'inproc' : tid === 'gpu:cpu' ? 'cpu' : 'cuda',
      };
    });

    const base: CreateJobRequest = {
      sequence,
      targets,
      merkle_chunk: merkleChunk,
      precision,
      challenge_primes: challengePrimes,
      export_fibc: exportFibc,
      timeout_sec: timeoutSec,
    };

    if (mode === 'single') {
      const parsed = parseIndexBigInt(nValue);
      if (!parsed.ok) {
        return null;
      }
      base.n = parsed.canonical;
    } else if (mode === 'list') {
      const parsed = validateIndexList(listValue);
      if (!parsed.ok) {
        return null;
      }
      base.list = parsed.items.join(',');
    } else {
      const parsed = validateIndexRange(rangeValue);
      if (!parsed.ok) {
        return null;
      }
      base.range = parsed.canonical;
    }
    return base;
  };

  const handleLaunch = async (): Promise<void> => {
    if (validationError) {
      return;
    }
    if (hasColabTarget) {
      const req = buildJobRequest(true);
      if (!req) {
        return;
      }
      if (remoteProvider === 'ssh') {
        const hourly = sshHourlyUsd.trim() ? Number(sshHourlyUsd) : undefined;
        const summary: ColabConfirmSummary = {
          actionLabel: `Studio (${selectedTargets.filter(isColabTarget).join(', ')})`,
          gpuTier: 'ssh',
          estimatedMaxCu: sshMaxUsd,
          currency: 'USD',
          provider: 'ssh',
          sshHost: `${sshUser.trim()}@${sshHost.trim()}:${sshPort}`,
          estimatedMaxUsd: sshMaxUsd,
          derivedTimeoutSec: timeoutSec,
        };
        if (hourly !== undefined && Number.isFinite(hourly)) {
          summary.hourlyRateUsd = hourly;
        }
        setPendingRequest(req);
        setModalSummary(summary);
        return;
      }
      const cap = isProbeOnly ? Math.min(colabMaxCu, 1.0) : colabMaxCu;
      const summary: ColabConfirmSummary = {
        actionLabel: `Studio (${selectedTargets.filter(isColabTarget).join(', ')})`,
        gpuTier: colabTier,
        estimatedMaxCu: cap,
        currency: 'CU',
        provider: 'colab',
      };
      if (
        plan?.colab?.derived_timeout_sec !== undefined &&
        Number(plan.colab.derived_timeout_sec) > 0
      ) {
        summary.derivedTimeoutSec = plan.colab.derived_timeout_sec;
      }
      if (colabBurnRate.trim() && Number.isFinite(Number(colabBurnRate))) {
        summary.burnRateCuHour = Number(colabBurnRate);
      } else if (plan?.colab?.burn_rate_cu_hour && plan.colab.burn_rate_cu_hour > 0) {
        summary.burnRateCuHour = plan.colab.burn_rate_cu_hour;
      } else {
        const tierSpec = COLAB_PROFILES.find((p) => p.gpuTier === colabTier && p.measured);
        if (tierSpec) {
          summary.burnRateCuHour = tierSpec.suggestedBurnRate;
        }
      }
      if (colabStatus) {
        summary.balanceCu = colabStatus.usage_balance_cu;
      }
      setPendingRequest(req);
      setModalSummary(summary);
      return;
    }

    const req = buildJobRequest(false);
    if (!req) {
      return;
    }
    setSubmitting(true);
    await submitJob(req);
    setSubmitting(false);
  };

  const handleConfirmColab = async (): Promise<void> => {
    const req = pendingRequest;
    setPendingRequest(null);
    setModalSummary(null);
    if (!req) {
      return;
    }
    setSubmitting(true);
    await submitJob(req);
    setSubmitting(false);
  };

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Studio comparatif multi-moteurs</h1>
          <p className="view-subtitle">
            Exécutez et comparez CPU, GPU et Colab avec <code>--merkle-chunk {merkleChunk}</code> synchronisé.
          </p>
        </div>
        <div className="tab-bar" role="tablist" aria-label="Mode d'entrée Studio">
          {(['single', 'list', 'range'] as const).map((m) => (
            <button
              key={m}
              type="button"
              role="tab"
              aria-selected={mode === m}
              className={`tab-btn${mode === m ? ' tab-btn-active' : ''}`}
              onClick={() => setMode(m)}
            >
              {m === 'single' ? 'Indice unique (N)' : m === 'list' ? 'Liste (n1,n2,…)' : 'Plage (A..B)'}
            </button>
          ))}
        </div>
      </header>

      <section className="card card-accent" aria-label="Configuration du calcul">
        {mode === 'single' && (
          <IndexInput id="studio-n-input" value={nValue} onChange={setNValue} />
        )}

        {mode === 'list' && (
          <div className="field">
            <label className="field-label" htmlFor="studio-list-input">
              <span>Liste d&apos;indices (CPU + GPU, certificats GPU éclatés par N)</span>
            </label>
            <input
              id="studio-list-input"
              type="text"
              className="input mono"
              value={listValue}
              onChange={(e) => setListValue(e.target.value)}
              placeholder="1000,100000,1M"
            />
          </div>
        )}

        {mode === 'range' && (
          <div className="field">
            <label className="field-label" htmlFor="studio-range-input">
              <span>Plage A..B (CPU natif, expansion GPU ≤ 64 termes)</span>
            </label>
            <input
              id="studio-range-input"
              type="text"
              className="input mono"
              value={rangeValue}
              onChange={(e) => setRangeValue(e.target.value)}
              placeholder="90..100"
            />
          </div>
        )}

        <div className="field">
          <span className="field-label">Cibles d&apos;exécution ({selectedTargets.length} sélectionnée(s))</span>
          <div className="target-grid">
            {STUDIO_TARGETS.map((opt) => {
              const checked = selectedTargets.includes(opt.id);
              return (
                <label
                  key={opt.id}
                  className={`target-option${checked ? ' target-option-selected' : ''}`}
                >
                  <span className="target-option-header">
                    <span className="mono">{opt.label}</span>
                    <input
                      type="checkbox"
                      className="checkbox-input"
                      checked={checked}
                      onChange={() => toggleTarget(opt.id)}
                    />
                  </span>
                  <span className="text-xs text-muted">
                    {opt.group} · {opt.note}
                  </span>
                </label>
              );
            })}
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="studio-sequence">
              <span>Séquence (--sequence)</span>
            </label>
            <select
              id="studio-sequence"
              className="select mono"
              value={sequence}
              onChange={(e) => setSequence(e.target.value as SequenceMode)}
            >
              <option value="fib">fib — Fibonacci F(N) (défaut)</option>
              <option value="lucas">lucas — Lucas L(N) (LUCC v1)</option>
              <option value="pair">pair — Paire (F(N), L(N)) (v1.2)</option>
            </select>
          </div>

          <div className="field">
            <label className="field-label" htmlFor="studio-merkle">
              <span>--merkle-chunk (synchronisé 3 moteurs)</span>
            </label>
            <select
              id="studio-merkle"
              className="select mono"
              value={merkleChunk}
              onChange={(e) => setMerkleChunk(e.target.value)}
            >
              {MERKLE_CHUNK_OPTIONS.map((opt) => (
                <option key={opt} value={opt}>
                  {opt === '16M' ? '16M (défaut synchronisé)' : opt}
                </option>
              ))}
            </select>
          </div>

          <div className="field">
            <span className="field-label">Précision (-p) &amp; Primes (16..32)</span>
            <div className="flex-row gap-2">
              <input
                id="studio-precision"
                type="number"
                min={1}
                max={34}
                className="input mono tabular-nums"
                value={precision}
                onChange={(e) => setPrecision(Number(e.target.value))}
                aria-label="Précision scientifique (-p)"
              />
              <input
                id="studio-primes"
                type="number"
                min={16}
                max={32}
                className="input mono tabular-nums"
                value={challengePrimes}
                onChange={(e) => setChallengePrimes(Number(e.target.value))}
                aria-label="Challenge primes (16..32)"
              />
            </div>
          </div>
        </div>

        {hasColabTarget && (
          <div className="flex-col gap-3">
            <div className="flex-between flex-wrap gap-2">
              <div className="tab-bar" role="tablist" aria-label="Fournisseur distant Studio">
                <button
                  type="button"
                  role="tab"
                  aria-selected={remoteProvider === 'colab'}
                  className={`tab-btn${remoteProvider === 'colab' ? ' tab-btn-active' : ''}`}
                  onClick={() => setRemoteProvider('colab')}
                >
                  Colab (CU)
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={remoteProvider === 'ssh'}
                  className={`tab-btn${remoteProvider === 'ssh' ? ' tab-btn-active' : ''}`}
                  onClick={() => setRemoteProvider('ssh')}
                >
                  SSH VM (USD/h)
                </button>
              </div>
              <span className={remoteProvider === 'ssh' ? 'badge badge-warn mono' : 'badge badge-accent mono'}>
                {remoteProvider === 'ssh' ? `USD · timeout ≤ ${MAX_SSH_TIMEOUT_SEC} s` : 'CU · Colab'}
              </span>
            </div>

            {remoteProvider === 'ssh' ? (
              <>
                <div className="form-grid-3">
                  <div className="field">
                    <label className="field-label" htmlFor="studio-ssh-host">
                      <span>--ssh-host *</span>
                    </label>
                    <input
                      id="studio-ssh-host"
                      type="text"
                      className="input mono"
                      value={sshHost}
                      onChange={(e) => setSshHost(e.target.value)}
                      placeholder="gpu-nvme-01.example.com"
                    />
                  </div>
                  <div className="field">
                    <label className="field-label" htmlFor="studio-ssh-user">
                      <span>--ssh-user *</span>
                    </label>
                    <input
                      id="studio-ssh-user"
                      type="text"
                      className="input mono"
                      value={sshUser}
                      onChange={(e) => setSshUser(e.target.value)}
                    />
                  </div>
                  <div className="field">
                    <label className="field-label" htmlFor="studio-ssh-port">
                      <span>--ssh-port</span>
                    </label>
                    <input
                      id="studio-ssh-port"
                      type="number"
                      min={1}
                      max={65535}
                      className="input mono tabular-nums"
                      value={sshPort}
                      onChange={(e) => setSshPort(Number(e.target.value))}
                    />
                  </div>
                </div>
                <div className="form-grid-3">
                  <div className="field">
                    <label className="field-label" htmlFor="studio-ssh-key">
                      <span>--ssh-key *</span>
                    </label>
                    <input
                      id="studio-ssh-key"
                      type="text"
                      className="input mono"
                      value={sshKey}
                      onChange={(e) => setSshKey(e.target.value)}
                      placeholder="/home/user/.ssh/id_ed25519"
                    />
                  </div>
                  <div className="field">
                    <label className="field-label" htmlFor="studio-ssh-hourly">
                      <span>--hourly-rate-usd (USD/h) *</span>
                    </label>
                    <input
                      id="studio-ssh-hourly"
                      type="number"
                      step="0.05"
                      min={0.01}
                      className="input mono tabular-nums"
                      value={sshHourlyUsd}
                      onChange={(e) => setSshHourlyUsd(e.target.value)}
                    />
                  </div>
                  <div className="field">
                    <label className="field-label" htmlFor="studio-ssh-maxusd">
                      <span>--max-usd (0..100)</span>
                    </label>
                    <input
                      id="studio-ssh-maxusd"
                      type="number"
                      step="0.5"
                      min={0.1}
                      max={100}
                      className="input mono tabular-nums"
                      value={sshMaxUsd}
                      onChange={(e) => setSshMaxUsd(Number(e.target.value))}
                    />
                  </div>
                </div>
                <div className="field">
                  <label className="field-label" htmlFor="studio-ssh-workdir">
                    <span>--remote-work-dir</span>
                  </label>
                  <input
                    id="studio-ssh-workdir"
                    type="text"
                    className="input mono"
                    value={sshWorkDir}
                    onChange={(e) => setSshWorkDir(e.target.value)}
                  />
                </div>
              </>
            ) : (
              <div className="form-grid-3">
                <div className="field">
                  <label className="field-label" htmlFor="studio-colab-tier">
                    <span>Tier GPU Colab (--gpu)</span>
                  </label>
                  <select
                    id="studio-colab-tier"
                    className="select mono"
                    value={colabTier}
                    onChange={(e) => setColabTier(e.target.value as ColabGPUTier)}
                  >
                    <option value="best">best (meilleur GPU dispo : H100 → T4)</option>
                    <option value="L4">L4 (mesuré)</option>
                    <option value="A100">A100 (mesuré)</option>
                    <option value="T4">T4 (--burn-rate requis)</option>
                    <option value="H100">H100 (--burn-rate requis)</option>
                    <option value="G4">G4 (--burn-rate requis)</option>
                    <option value="none">CPU / none (--burn-rate requis)</option>
                  </select>
                </div>
                <div className="field">
                  <label className="field-label" htmlFor="studio-colab-maxcu">
                    <span>Plafond --max-cu (défaut 10.0, probe 1.0)</span>
                  </label>
                  <input
                    id="studio-colab-maxcu"
                    type="number"
                    step="0.5"
                    min={0.1}
                    max={50}
                    className="input mono tabular-nums"
                    value={colabMaxCu}
                    onChange={(e) => setColabMaxCu(Number(e.target.value))}
                  />
                </div>
                <div className="field">
                  <label className="field-label" htmlFor="studio-colab-burn">
                    <span>--burn-rate (CU/h)</span>
                  </label>
                  <input
                    id="studio-colab-burn"
                    type="number"
                    step="0.1"
                    min={0.1}
                    className="input mono tabular-nums"
                    value={colabBurnRate}
                    onChange={(e) => setColabBurnRate(e.target.value)}
                    placeholder="Requis sur T4/G4/H100/none"
                  />
                </div>
              </div>
            )}
          </div>
        )}

        <div className="banner banner-info">
          <div className="banner-body">
            <strong className="banner-title">Politique disque D-08 active par défaut</strong>
            <span className="text-xs text-secondary">
              0 o de fichier <code>.fibc</code> résiduel : seuls la notation scientifique et le{' '}
              <code>TitanCert v1.1</code> (≤ 4 Kio) sont conservés dans <code>certs/</code>.
            </span>
          </div>
          <label className="checkbox-row">
            <input
              type="checkbox"
              className="checkbox-input"
              checked={exportFibc}
              onChange={(e) => setExportFibc(e.target.checked)}
            />
            <span>Exporter .fibc (opt-in)</span>
          </label>
        </div>

        <div className="flex-between flex-wrap gap-3">
          <div className="flex-row gap-2">
            <label className="text-xs text-muted nowrap" htmlFor="studio-timeout">
              Timeout (s) :
            </label>
            <input
              id="studio-timeout"
              type="number"
              min={10}
              max={86400}
              className="input input-compact mono tabular-nums"
              value={timeoutSec}
              onChange={(e) => setTimeoutSec(Number(e.target.value))}
            />
          </div>

          <div className="flex-row gap-2 flex-wrap">
            {mode === 'single' && (
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => void handlePlan()}
                disabled={planning || !parseIndexBigInt(nValue).ok}
              >
                {planning ? 'Planification…' : 'Planifier pré-vol (0 CU)'}
              </button>
            )}
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => void handleLaunch()}
              disabled={submitting || validationError !== null}
            >
              {submitting
                ? 'Lancement…'
                : hasColabTarget
                  ? remoteProvider === 'ssh'
                    ? 'Lancer (avec confirmation USD)'
                    : 'Lancer (avec confirmation CU)'
                  : 'Lancer le calcul (0 CU)'}
            </button>
          </div>
        </div>

        {validationError && (
          <p className="field-error" role="status">
            {validationError}
          </p>
        )}
      </section>

      {plan && (
        <section className="card" aria-label="Résultat de planification pré-vol">
          <div className="card-header">
            <h2 className="card-title">Planification pré-vol (0 CU) — N = {formatUint64Grouped(plan.n)}</h2>
            <span className="badge badge-info tabular-nums">
              FIBC {formatBytes(plan.fibc_bytes)} · {formatUint64Grouped(plan.limbs)} limbs
            </span>
          </div>

          <div className="grid-3">
            {plan.cpu && (
              <article className="drawer-job-card">
                <div className="flex-between">
                  <strong>CPU ({plan.cpu.algo})</strong>
                  <StatusBadge status={plan.cpu.feasible ? 'ok' : 'warning'} label={plan.cpu.feasible ? 'Faisable' : 'Limite'} />
                </div>
                <span className="text-xs text-secondary tabular-nums">
                  RAM estimée : {formatBytes(plan.cpu.estimated_ram_bytes)}
                </span>
                {plan.cpu.reason && <span className="text-xs text-warn">{plan.cpu.reason}</span>}
                {(plan.cpu.warnings ?? []).map((w, i) => (
                  <span key={i} className="text-xs text-warn">
                    {w}
                  </span>
                ))}
              </article>
            )}

            {plan.gpu && (
              <article className="drawer-job-card">
                <div className="flex-between">
                  <strong>GPU ({plan.gpu.engine} · {plan.gpu.regime})</strong>
                  <StatusBadge status={plan.gpu.ok && plan.gpu.feasible ? 'ok' : 'warning'} label={plan.gpu.ok && plan.gpu.feasible ? 'Faisable' : 'Non faisable'} />
                </div>
                <span className="text-xs text-secondary tabular-nums">
                  Pic RAM : {formatBytes(plan.gpu.peak_ram_bytes)} · Pic disque : {formatBytes(plan.gpu.peak_disk_bytes)}
                </span>
                {plan.gpu.reason && <span className="text-xs text-warn">{plan.gpu.reason}</span>}
              </article>
            )}

            {plan.colab && (
              <article className="drawer-job-card">
                <div className="flex-between">
                  <strong>Colab ({plan.colab.gpu_profile})</strong>
                  <StatusBadge status={plan.colab.feasible ? 'ok' : 'warning'} label={plan.colab.feasible ? 'Faisable' : 'Hors budget'} />
                </div>
                <span className="text-xs text-secondary tabular-nums">
                  Max CU : {plan.colab.estimated_max_cu.toFixed(2)} · Timeout : {formatUint64Grouped(plan.colab.derived_timeout_sec)} s
                </span>
                {plan.colab.requires_burn_rate && (
                  <span className="text-xs text-warn">--burn-rate requis pour ce profil.</span>
                )}
                {plan.colab.reason && <span className="text-xs text-warn">{plan.colab.reason}</span>}
              </article>
            )}
          </div>
        </section>
      )}

      {activeJob && (
        <section className="card" aria-label="Résultats du job actif">
          <div className="card-header">
            <div>
              <h2 className="card-title">
                Job actif <code className="mono">{activeJob.job_id}</code>{' '}
                <span className="badge badge-info mono">{activeJob.sequence ?? 'fib'}</span>
              </h2>
              <p className="card-subtitle tabular-nums">
                {formatJobInputSpec(activeJob, 'label')} · Merkle {activeJob.merkle_chunk} · Durée{' '}
                {formatDurationMs(activeJob.elapsed_ms)}
              </p>
            </div>
            <div className="flex-row gap-2">
              <StatusBadge status={activeJob.status} />
              {(activeJob.status === 'queued' || activeJob.status === 'running') && (
                <button
                  type="button"
                  className="btn btn-danger-outline btn-sm"
                  onClick={() => void cancelJob(activeJob.job_id)}
                >
                  Annuler le job
                </button>
              )}
            </div>
          </div>

          {hasMultiEngineParity && (
            <div className="banner banner-ok" role="status">
              <div className="banner-body">
                <strong className="banner-title">Parité multi-moteurs confirmée</strong>
                <span className="text-xs text-secondary">
                  <code>sci</code>, <code>fibc_sha256</code> et <code>merkle_root_sha256</code> identiques sur toutes les cibles terminées.
                </span>
              </div>
            </div>
          )}

          <div className="flex-col gap-3">
            {activeJob.targets.map((target) => {
              const prog = progressMap[`${activeJob.job_id}:${target.target_id}`];
              const streaming = isStreamingProgressTarget(target.target_id);
              const isRunning = target.status === 'running';
              const statusLabel = TARGET_STATUS_FR[target.status] ?? target.status;
              return (
                <div key={target.target_id} className="progress-wrap">
                  <div className="progress-meta">
                    <span className="mono">{target.target_id}</span>
                    <span className="tabular-nums">
                      {isRunning
                        ? streaming && prog
                          ? `${prog.phase} · étape ${formatUint64Grouped(prog.step)} / ${formatUint64Grouped(prog.total)} (${prog.percent.toFixed(1)} %)`
                          : 'En attente de progression SSE…'
                        : `${statusLabel} · ${formatDurationMs(target.elapsed_ms)}`}
                    </span>
                  </div>
                  {isRunning ? (
                    streaming && prog ? (
                      <progress
                        className="progress-bar"
                        value={Math.max(0, Math.min(100, prog.percent))}
                        max={100}
                      />
                    ) : (
                      <progress className="progress-bar" aria-label={`Avancement indéterminé ${target.target_id}`} />
                    )
                  ) : (
                    <progress
                      className="progress-bar"
                      value={target.status === 'completed' ? 100 : 0}
                      max={100}
                    />
                  )}
                </div>
              );
            })}
          </div>

          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Cible</th>
                  <th>Statut</th>
                  <th>sci</th>
                  <th>FIBC / Merkle SHA-256</th>
                  <th>Durée</th>
                  <th>Pic RAM / Disque</th>
                  <th>Preuve</th>
                </tr>
              </thead>
              <tbody>
                {activeJob.targets.map((target) => (
                  <tr key={target.target_id}>
                    <td className="mono nowrap">{target.target_id}</td>
                    <td>
                      <StatusBadge status={target.status} />
                      {target.error_code !== 'OK' && (
                        <div className="mono text-xs text-danger">{target.error_code}</div>
                      )}
                    </td>
                    <td className="mono text-xs tabular-nums nowrap">
                      <div className="flex-col gap-1">
                        {target.sci && <span>F: {target.sci}</span>}
                        {target.lucas_sci && <span>L: {target.lucas_sci}</span>}
                        {!target.sci && !target.lucas_sci && <span>—</span>}
                      </div>
                    </td>
                    <td className="mono text-xs">
                      <div className="flex-col gap-1">
                        {target.fibc_sha256 && (
                          <span title={target.fibc_sha256}>
                            <span className="text-muted">FIBC </span>
                            {target.fibc_sha256.slice(0, 14)}…
                          </span>
                        )}
                        {target.lucc_sha256 && (
                          <span title={target.lucc_sha256}>
                            <span className="text-muted">LUCC </span>
                            {target.lucc_sha256.slice(0, 14)}…
                          </span>
                        )}
                        {target.merkle_root_sha256 && (
                          <span title={target.merkle_root_sha256}>
                            <span className="text-muted">Merkle </span>
                            {target.merkle_root_sha256.slice(0, 14)}…
                          </span>
                        )}
                        {target.lucas_merkle_root_sha256 && (
                          <span title={target.lucas_merkle_root_sha256}>
                            <span className="text-muted">L-Merkle </span>
                            {target.lucas_merkle_root_sha256.slice(0, 14)}…
                          </span>
                        )}
                        {!target.fibc_sha256 && !target.lucc_sha256 && !target.merkle_root_sha256 && !target.lucas_merkle_root_sha256 && (
                          <span>—</span>
                        )}
                      </div>
                    </td>
                    <td className="mono tabular-nums nowrap">{formatDurationMs(target.elapsed_ms)}</td>
                    <td className="mono text-xs tabular-nums">
                      {formatBytes(target.peak_ram_bytes)} / {formatBytes(target.peak_disk_bytes)}
                    </td>
                    <td>
                      <div className="flex-col gap-1">
                        <ProofBadge status={target.proof_status} />
                        {target.lucas_identity_ok !== undefined && (
                          <StatusBadge
                            status={target.lucas_identity_ok ? 'ok' : 'failed'}
                            label={target.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL'}
                          />
                        )}
                      </div>
                      {target.cert_artifact_id && (
                        <div>
                          <button
                            type="button"
                            className="btn btn-ghost btn-sm"
                            onClick={() => navigate('verify')}
                          >
                            Vérifier cert
                          </button>
                        </div>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      <LogViewer logs={activeLogs} onAnnounce={announce} />

      <ColabConfirmModal
        open={modalSummary !== null}
        summary={modalSummary}
        onConfirm={() => void handleConfirmColab()}
        onCancel={() => {
          setPendingRequest(null);
          setModalSummary(null);
        }}
      />
    </div>
  );
}
