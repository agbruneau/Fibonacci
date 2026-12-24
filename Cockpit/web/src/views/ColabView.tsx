import { useMemo, useState, type ReactElement } from 'react';
import { ColabConfirmModal, type ColabConfirmSummary } from '../components/ColabConfirmModal';
import { IndexInput } from '../components/IndexInput';
import { LogViewer } from '../components/LogViewer';
import { StatusBadge } from '../components/StatusBadge';
import { collectJobLogs, useCockpit } from '../context/CockpitContext';
import { formatUint64Grouped, parseIndexBigInt } from '../lib/bigint';
import {
  COLAB_PROFILES,
  MERKLE_CHUNK_OPTIONS,
  UNMEASURED_COLAB_TIERS,
  validateColabBudget,
} from '../lib/validators';
import type {
  CPUAlgo,
  ColabGPUTier,
  ColabProfileID,
  ColabSessionUpRequest,
  CreateJobRequest,
  JobTargetRequest,
  PlanResponseDTO,
} from '../types/api';

type ColabActionMode = 'probe' | 'run-gpu' | 'run-cpu' | 'cross-verify';

type PendingColabAction =
  | { kind: 'job'; request: CreateJobRequest }
  | { kind: 'session-up'; request: ColabSessionUpRequest };

export function ColabView(): ReactElement {
  const {
    api,
    colabStatus,
    jobs,
    logsByJob,
    refreshColabStatus,
    submitJob,
    stopColab,
    reportError,
    announce,
  } = useCockpit();

  const [nValue, setNValue] = useState<string>('1000000000');
  const [profile, setProfile] = useState<ColabProfileID>('L4');
  const [actionMode, setActionMode] = useState<ColabActionMode>('run-gpu');
  const [maxCu, setMaxCu] = useState<number>(10.0);
  const [burnRate, setBurnRate] = useState<string>('');
  const [fallbackTier, setFallbackTier] = useState<boolean>(false);
  const [fallbackCpu, setFallbackCpu] = useState<boolean>(false);
  const [highMem, setHighMem] = useState<boolean>(false);
  const [allowUnmeasured, setAllowUnmeasured] = useState<boolean>(false);
  const [remoteFibcVerify, setRemoteFibcVerify] = useState<boolean>(false);
  const [colabCheckpoint, setColabCheckpoint] = useState<boolean>(false);
  const [exportNotebook, setExportNotebook] = useState<boolean>(false);
  const [cpuAlgo, setCpuAlgo] = useState<CPUAlgo>('fast');
  const [precision, setPrecision] = useState<number>(7);
  const [challengePrimes, setChallengePrimes] = useState<number>(16);
  const [merkleChunk, setMerkleChunk] = useState<string>('16M');
  const [leaseFile, setLeaseFile] = useState<string>('');
  const [reuseSession, setReuseSession] = useState<string>('');
  const [keepSession, setKeepSession] = useState<boolean>(false);
  const [sessionTtlSec, setSessionTtlSec] = useState<number>(1800);

  const [plan, setPlan] = useState<PlanResponseDTO | null>(null);
  const [planning, setPlanning] = useState<boolean>(false);
  const [sessionUrlResult, setSessionUrlResult] = useState<{ session: string; url: string } | null>(null);
  const [pendingAction, setPendingAction] = useState<PendingColabAction | null>(null);
  const [modalSummary, setModalSummary] = useState<ColabConfirmSummary | null>(null);
  const [busy, setBusy] = useState<boolean>(false);

  const selectedSpec = useMemo(
    () => COLAB_PROFILES.find((p) => p.id === profile) ?? COLAB_PROFILES[1]!,
    [profile],
  );

  const effectiveTier: ColabGPUTier = actionMode === 'run-cpu' ? 'none' : selectedSpec.gpuTier;
  const parsedBurnRate = burnRate.trim() ? Number(burnRate) : undefined;
  const budgetCheck = validateColabBudget({
    gpuTier: effectiveTier,
    maxCu,
    burnRate: parsedBurnRate,
    allowUnmeasured,
  });

  const parsedN = parseIndexBigInt(nValue);
  const sessions = colabStatus?.sessions ?? [];
  const orphans = colabStatus?.orphans ?? [];

  const latestColabJob = useMemo(
    () => jobs.find((j) => j.job_kind === 'compute' && j.targets.some((t) => t.target_id.startsWith('colab:'))),
    [jobs],
  );

  const logs = useMemo(
    () => collectJobLogs(latestColabJob, latestColabJob ? logsByJob[latestColabJob.job_id] : undefined),
    [latestColabJob, logsByJob],
  );

  const handleActionModeChange = (nextMode: ColabActionMode): void => {
    setActionMode(nextMode);
    if (nextMode === 'probe') {
      setMaxCu(1.0);
    } else if (maxCu === 1.0) {
      setMaxCu(10.0);
    }
  };

  const handleProfileSelect = (nextProfile: ColabProfileID): void => {
    setProfile(nextProfile);
    const spec = COLAB_PROFILES.find((p) => p.id === nextProfile);
    if (spec && !spec.measured && !burnRate.trim()) {
      setBurnRate(String(spec.suggestedBurnRate));
    }
  };

  const handleOfflinePlan = async (): Promise<void> => {
    if (!parsedN.ok) {
      return;
    }
    setPlanning(true);
    try {
      const colabMode =
        actionMode === 'cross-verify'
          ? 'cross-verify'
          : actionMode === 'run-cpu'
            ? 'cpu'
            : actionMode === 'probe'
              ? 'probe'
              : 'gpu';
      const res = await api.runPlan({
        n: parsedN.canonical,
        targets: [
          actionMode === 'probe'
            ? 'colab:probe'
            : actionMode === 'run-cpu'
              ? 'colab:cpu'
              : actionMode === 'cross-verify'
                ? 'colab:cross-verify'
                : 'colab:gpu',
        ],
        gpu_profile: profile,
        colab_mode: colabMode,
      });
      setPlan(res);
      announce(`Plan Colab hors-ligne (${profile}, 0 CU) calculé.`);
    } catch (err) {
      reportError(err, 'Échec du planificateur hors-ligne Colab.');
    } finally {
      setPlanning(false);
    }
  };

  const openJobConfirmModal = (): void => {
    if (!parsedN.ok || !budgetCheck.valid) {
      return;
    }
    const targetId =
      actionMode === 'probe'
        ? 'colab:probe'
        : actionMode === 'run-cpu'
          ? 'colab:cpu'
          : actionMode === 'cross-verify'
            ? 'colab:cross-verify'
            : 'colab:gpu';

    const target: JobTargetRequest = {
      target_id: targetId,
      gpu_tier: effectiveTier,
      confirm_spend_cu: true,
      max_cu: maxCu,
      cpu_algo: cpuAlgo,
      fallback_tier: fallbackTier,
      fallback_cpu: fallbackCpu,
      high_mem: highMem,
      allow_unmeasured: allowUnmeasured,
      remote_fibc_verify: remoteFibcVerify,
      colab_checkpoint: colabCheckpoint,
      keep_session: keepSession,
      export_notebook: exportNotebook,
    };
    if (parsedBurnRate !== undefined && Number.isFinite(parsedBurnRate) && parsedBurnRate > 0) {
      target.burn_rate = parsedBurnRate;
    }
    if (reuseSession.trim()) {
      target.session = reuseSession.trim();
    }
    if (leaseFile.trim()) {
      target.lease_file = leaseFile.trim();
    }

    const request: CreateJobRequest = {
      n: parsedN.canonical,
      targets: [target],
      merkle_chunk: merkleChunk,
      precision,
      challenge_primes: challengePrimes,
    };

    const summary: ColabConfirmSummary = {
      actionLabel: `${targetId} (${profile})`,
      gpuTier: effectiveTier,
      estimatedMaxCu: maxCu,
    };
    if (plan?.colab?.derived_timeout_sec !== undefined) {
      summary.derivedTimeoutSec = plan.colab.derived_timeout_sec;
    }
    if (parsedBurnRate !== undefined) {
      summary.burnRateCuHour = parsedBurnRate;
    }
    if (colabStatus) {
      summary.balanceCu = colabStatus.usage_balance_cu;
    }
    if (UNMEASURED_COLAB_TIERS.has(effectiveTier)) {
      summary.extraNote = `Tier non mesuré (${effectiveTier}) : taux horaire appliqué via --burn-rate ou --allow-unmeasured.`;
    }

    setPendingAction({ kind: 'job', request });
    setModalSummary(summary);
  };

  const openSessionUpModal = (): void => {
    if (!budgetCheck.valid) {
      return;
    }
    const ttl = Math.max(60, Math.min(3000, sessionTtlSec));
    const request: ColabSessionUpRequest = {
      gpu_tier: effectiveTier,
      ttl_sec: ttl,
      max_cu: maxCu,
      high_mem: highMem,
      allow_unmeasured: allowUnmeasured,
      confirm_spend_cu: true,
    };
    if (parsedBurnRate !== undefined && Number.isFinite(parsedBurnRate) && parsedBurnRate > 0) {
      request.burn_rate = parsedBurnRate;
    }
    if (reuseSession.trim()) {
      request.session = reuseSession.trim();
    }
    if (leaseFile.trim()) {
      request.lease_file = leaseFile.trim();
    }

    const summary: ColabConfirmSummary = {
      actionLabel: `session up (${effectiveTier}, TTL ${ttl}s)`,
      gpuTier: effectiveTier,
      estimatedMaxCu: maxCu,
      derivedTimeoutSec: ttl,
    };
    if (parsedBurnRate !== undefined) {
      summary.burnRateCuHour = parsedBurnRate;
    }
    if (colabStatus) {
      summary.balanceCu = colabStatus.usage_balance_cu;
    }

    setPendingAction({ kind: 'session-up', request });
    setModalSummary(summary);
  };

  const handleConfirmModal = async (): Promise<void> => {
    const action = pendingAction;
    setPendingAction(null);
    setModalSummary(null);
    if (!action) {
      return;
    }
    setBusy(true);
    try {
      if (action.kind === 'job') {
        await submitJob(action.request);
      } else {
        const res = await api.colabSessionUp(action.request);
        if (!res.ok && res.error) {
          reportError(new Error(res.error));
        } else {
          setReuseSession(res.session);
          announce(`Session Colab réutilisable démarrée : ${res.session}.`);
          await refreshColabStatus();
        }
      }
    } catch (err) {
      reportError(err, 'Échec de la commande Colab.');
    } finally {
      setBusy(false);
    }
  };

  const handleSessionUrl = async (sessionName: string): Promise<void> => {
    try {
      const res = await api.colabSessionUrl({ session: sessionName });
      if (res.ok && res.url) {
        setSessionUrlResult({ session: res.session, url: res.url });
        announce(`URL de session ${res.session} récupérée (0 CU).`);
      } else if (res.error) {
        reportError(new Error(res.error));
      }
    } catch (err) {
      reportError(err, "Impossible d'obtenir l'URL de session.");
    }
  };

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Expert Google Colab / FibColab</h1>
          <p className="view-subtitle">
            Planificateur hors-ligne 7 profils (0 CU), garde-fous CU stricts, sessions réutilisables et coupe-circuits immédiats.
          </p>
        </div>
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => void refreshColabStatus()}>
          Actualiser statut (0 CU)
        </button>
      </header>

      <section className="killswitch-bar" aria-label="Coupe-circuits Google Colab 0 CU">
        <div className="flex-row gap-4 flex-wrap">
          <div className="telemetry-cell">
            <span className="telemetry-label">Solde CU</span>
            <span className="telemetry-value text-accent">
              {colabStatus ? `${colabStatus.usage_balance_cu.toFixed(2)} CU` : '—'}
            </span>
          </div>
          <div className="telemetry-cell">
            <span className="telemetry-label">Sessions actives</span>
            <span className="telemetry-value">{sessions.length}</span>
          </div>
          <div className="telemetry-cell">
            <span className="telemetry-label">Orphelins fc-*</span>
            <span className={`telemetry-value${orphans.length > 0 ? ' text-danger' : ''}`}>
              {orphans.length}
            </span>
          </div>
        </div>

        <div className="flex-row gap-2 flex-wrap">
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => void stopColab({ scope: 'orphans' })}
          >
            Purger orphelins (0 CU)
          </button>
          <button
            type="button"
            className="btn btn-danger"
            onClick={() => void stopColab({ scope: 'all' })}
          >
            Arrêt d&apos;urgence — Stop all (0 CU)
          </button>
        </div>
      </section>

      <section className="card card-accent" aria-label="Planificateur CU hors-ligne 7 profils">
        <div className="card-header">
          <div>
            <h2 className="card-title">Planificateur CU hors-ligne — 7 profils (0 CU)</h2>
            <p className="card-subtitle">
              Sélectionnez un profil matériel et planifiez sans aucune allocation distante.
            </p>
          </div>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => void handleOfflinePlan()}
            disabled={planning || !parsedN.ok}
          >
            {planning ? 'Planification…' : 'Planifier hors-ligne (0 CU)'}
          </button>
        </div>

        <IndexInput id="colab-n-input" value={nValue} onChange={setNValue} />

        <div className="profile-grid" role="radiogroup" aria-label="Profils GPU Colab">
          {COLAB_PROFILES.map((spec) => {
            const active = profile === spec.id;
            return (
              <button
                key={spec.id}
                type="button"
                role="radio"
                aria-checked={active}
                className={`profile-card${active ? ' profile-card-active' : ''}`}
                onClick={() => handleProfileSelect(spec.id)}
              >
                <span className="mono text-sm">{spec.id}</span>
                <span className="text-xs text-secondary">{spec.vramLabel}</span>
                <span className="text-xs text-muted">
                  {spec.measured ? 'Mesuré' : '--burn-rate requis'}
                </span>
              </button>
            );
          })}
        </div>

        {plan?.colab && (
          <div className="drawer-job-card">
            <div className="flex-between gap-2">
              <strong>
                Plan {plan.colab.gpu_profile} · Mode {plan.colab.mode} · Régime {plan.colab.regime}
              </strong>
              <StatusBadge
                status={plan.colab.feasible ? 'ok' : 'warning'}
                label={plan.colab.feasible ? 'Faisable' : 'Hors budget'}
              />
            </div>
            <dl className="kv-list">
              <div className="kv-item">
                <dt className="kv-key">CU max estimé</dt>
                <dd className="kv-val mono">{plan.colab.estimated_max_cu.toFixed(2)} CU</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Timeout dérivé</dt>
                <dd className="kv-val mono">{formatUint64Grouped(plan.colab.derived_timeout_sec)} s</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Taux horaire estimé</dt>
                <dd className="kv-val mono">{plan.colab.burn_rate_cu_hour.toFixed(2)} CU/h</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Burn-rate requis</dt>
                <dd className="kv-val">{plan.colab.requires_burn_rate ? 'Oui (--burn-rate)' : 'Non (mesuré)'}</dd>
              </div>
            </dl>
            {plan.colab.reason && <p className="text-xs text-warn">{plan.colab.reason}</p>}
          </div>
        )}
      </section>

      <section className="card" aria-label="Exécution Colab opt-in CU">
        <div className="card-header">
          <div>
            <h2 className="card-title">Lancement opt-in CU (double barrière &lt;dialog&gt; + backend 400)</h2>
            <p className="card-subtitle">
              Toutes les actions payantes ouvrent la confirmation native <code>ColabConfirmModal</code>.
            </p>
          </div>
          <div className="tab-bar" role="tablist" aria-label="Action Colab">
            {(
              [
                ['probe', 'probe (1,0 CU)'],
                ['run-gpu', 'run GPU'],
                ['run-cpu', 'run CPU'],
                ['cross-verify', 'cross-verify'],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={actionMode === id}
                className={`tab-btn${actionMode === id ? ' tab-btn-active' : ''}`}
                onClick={() => handleActionModeChange(id)}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="colab-max-cu">
              <span>--max-cu (0..50, défaut 10.0, probe 1.0)</span>
            </label>
            <input
              id="colab-max-cu"
              type="number"
              step="0.5"
              min={0.1}
              max={50}
              className="input mono tabular-nums"
              value={maxCu}
              onChange={(e) => setMaxCu(Number(e.target.value))}
            />
          </div>

          <div className="field">
            <label className="field-label" htmlFor="colab-burn-rate">
              <span>
                --burn-rate (CU/h){budgetCheck.needsBurnRate ? ' *' : ''}
              </span>
            </label>
            <input
              id="colab-burn-rate"
              type="number"
              step="0.1"
              min={0.1}
              className={`input mono tabular-nums${!budgetCheck.valid && budgetCheck.needsBurnRate ? ' input-invalid' : ''}`}
              value={burnRate}
              onChange={(e) => setBurnRate(e.target.value)}
              placeholder={selectedSpec.measured ? 'Optionnel (tier mesuré)' : `Ex. ${selectedSpec.suggestedBurnRate}`}
            />
          </div>

          <div className="field">
            <label className="field-label" htmlFor="colab-merkle">
              <span>--merkle-chunk</span>
            </label>
            <select
              id="colab-merkle"
              className="select mono"
              value={merkleChunk}
              onChange={(e) => setMerkleChunk(e.target.value)}
            >
              {MERKLE_CHUNK_OPTIONS.map((opt) => (
                <option key={opt} value={opt}>
                  {opt}
                </option>
              ))}
            </select>
          </div>
        </div>

        <div className="form-grid-2">
          <div className="field">
            <label className="field-label" htmlFor="colab-cpu-algo">
              <span>--cpu-algo</span>
            </label>
            <select
              id="colab-cpu-algo"
              className="select mono"
              value={cpuAlgo}
              onChange={(e) => setCpuAlgo(e.target.value as CPUAlgo)}
            >
              <option value="fast">fast</option>
              <option value="matrix">matrix</option>
              <option value="fft">fft</option>
              <option value="all">all</option>
            </select>
          </div>
          <div className="field">
            <label className="field-label" htmlFor="colab-session-reuse">
              <span>Réutiliser session (-s)</span>
            </label>
            <input
              id="colab-session-reuse"
              type="text"
              className="input mono"
              value={reuseSession}
              onChange={(e) => setReuseSession(e.target.value)}
              placeholder="Auto (fc-ckp-...)"
            />
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="colab-precision">
              <span>-p / --precision</span>
            </label>
            <input
              id="colab-precision"
              type="number"
              min={1}
              max={34}
              className="input mono tabular-nums"
              value={precision}
              onChange={(e) => setPrecision(Number(e.target.value))}
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="colab-primes">
              <span>--challenge-primes (16..32)</span>
            </label>
            <input
              id="colab-primes"
              type="number"
              min={16}
              max={32}
              className="input mono tabular-nums"
              value={challengePrimes}
              onChange={(e) => setChallengePrimes(Number(e.target.value))}
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="colab-lease">
              <span>--lease-file (identifiant)</span>
            </label>
            <input
              id="colab-lease"
              type="text"
              className="input mono"
              value={leaseFile}
              onChange={(e) => setLeaseFile(e.target.value)}
              placeholder="Défaut (~/.config/fibcolab/leases.json)"
            />
          </div>
        </div>

        <div className="flex-row gap-4 flex-wrap">
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={fallbackTier} onChange={(e) => setFallbackTier(e.target.checked)} />
            <span>--fallback-tier</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={fallbackCpu} onChange={(e) => setFallbackCpu(e.target.checked)} />
            <span>--fallback-cpu</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={highMem} onChange={(e) => setHighMem(e.target.checked)} />
            <span>--high-mem</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={allowUnmeasured} onChange={(e) => setAllowUnmeasured(e.target.checked)} />
            <span>--allow-unmeasured</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={remoteFibcVerify} onChange={(e) => setRemoteFibcVerify(e.target.checked)} />
            <span>--remote-fibc-verify</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={colabCheckpoint} onChange={(e) => setColabCheckpoint(e.target.checked)} />
            <span>--checkpoint</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={keepSession} onChange={(e) => setKeepSession(e.target.checked)} />
            <span>--keep-session</span>
          </label>
          <label className="checkbox-row">
            <input type="checkbox" className="checkbox-input" checked={exportNotebook} onChange={(e) => setExportNotebook(e.target.checked)} />
            <span>--export-notebook</span>
          </label>
        </div>

        {!budgetCheck.valid && <p className="field-error">{budgetCheck.error}</p>}

        <div className="flex-between flex-wrap gap-3">
          <div className="flex-row gap-2 flex-wrap">
            <label className="text-xs text-muted nowrap" htmlFor="colab-session-ttl">
              TTL session up (s, ≤ 3000) :
            </label>
            <input
              id="colab-session-ttl"
              type="number"
              min={60}
              max={3000}
              className="input input-compact mono tabular-nums"
              value={sessionTtlSec}
              onChange={(e) => setSessionTtlSec(Number(e.target.value))}
            />
            <button
              type="button"
              className="btn btn-secondary"
              onClick={openSessionUpModal}
              disabled={busy || !budgetCheck.valid}
            >
              Démarrer session (up)
            </button>
          </div>

          <button
            type="button"
            className="btn btn-primary"
            onClick={openJobConfirmModal}
            disabled={busy || !parsedN.ok || !budgetCheck.valid}
          >
            Exécuter {actionMode} (confirmation CU)
          </button>
        </div>
      </section>

      <section className="card" aria-label="Gestionnaire de sessions Google Colab">
        <div className="card-header">
          <h2 className="card-title">Sessions Colab actives ({sessions.length})</h2>
          <span className="text-xs text-muted">Arrêt et lecture d&apos;URL à 0 CU</span>
        </div>

        {sessionUrlResult && (
          <div className="banner banner-info">
            <div className="banner-body">
              <strong className="banner-title">URL session {sessionUrlResult.session}</strong>
              <span className="mono text-xs break-all">{sessionUrlResult.url}</span>
            </div>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={() => setSessionUrlResult(null)}
            >
              Fermer
            </button>
          </div>
        )}

        {sessions.length === 0 ? (
          <div className="empty-state">Aucune session Google Colab active (0 CU/h en cours).</div>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Session</th>
                  <th>Matériel</th>
                  <th>Statut</th>
                  <th>Actions (0 CU)</th>
                </tr>
              </thead>
              <tbody>
                {sessions.map((s) => (
                  <tr key={s.name}>
                    <td className="mono text-xs">
                      {s.name} {s.orphan && <StatusBadge status="error" label="Orphelin" />}
                    </td>
                    <td className="mono text-xs">
                      {s.hardware} · {s.shape}
                    </td>
                    <td>
                      <StatusBadge status={s.orphan ? 'error' : 'running'} label={s.status} />
                    </td>
                    <td>
                      <div className="flex-row gap-2 flex-wrap">
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          onClick={() => setReuseSession(s.name)}
                        >
                          Réutiliser (-s)
                        </button>
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          onClick={() => void handleSessionUrl(s.name)}
                        >
                          URL (0 CU)
                        </button>
                        <button
                          type="button"
                          className="btn btn-danger-outline btn-sm"
                          onClick={() => void stopColab({ scope: 'single', session: s.name })}
                        >
                          Stop (0 CU)
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <LogViewer logs={logs} title="Journal Google Colab / FibColab" onAnnounce={announce} />

      <ColabConfirmModal
        open={modalSummary !== null}
        summary={modalSummary}
        onConfirm={() => void handleConfirmModal()}
        onCancel={() => {
          setPendingAction(null);
          setModalSummary(null);
        }}
      />
    </div>
  );
}
