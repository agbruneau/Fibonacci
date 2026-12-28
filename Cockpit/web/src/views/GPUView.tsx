import { useCallback, useEffect, useMemo, useState, type ReactElement } from 'react';
import { IndexInput } from '../components/IndexInput';
import { LogViewer } from '../components/LogViewer';
import { ProofBadge } from '../components/ProofBadge';
import { StatusBadge } from '../components/StatusBadge';
import { collectJobLogs, useCockpit } from '../context/CockpitContext';
import { formatBytes, formatDurationMs, formatUint64Grouped, parseIndexBigInt } from '../lib/bigint';
import { MERKLE_CHUNK_OPTIONS, validateIndexList } from '../lib/validators';
import type {
  CheckpointItemDTO,
  CreateJobRequest,
  GPUCheckpointPolicy,
  GPUCompactMode,
  GPUEngine,
  JobTargetRequest,
  PlanResponseDTO,
  SequenceMode,
  TargetID,
} from '../types/api';

type GPUMode = 'calc' | 'list';

export function GPUView(): ReactElement {
  const { api, doctor, jobs, progressMap, logsByJob, refreshDoctor, submitJob, reportError, announce } =
    useCockpit();

  const [mode, setMode] = useState<GPUMode>('calc');
  const [sequence, setSequence] = useState<SequenceMode>('fib');
  const [nValue, setNValue] = useState<string>('100000000');
  const [listValue, setListValue] = useState<string>('100000,1000000,10000000');
  const [gpuEngine, setGpuEngine] = useState<GPUEngine>('cuda');
  const [compact, setCompact] = useState<GPUCompactMode>('auto');
  const [leafLimbs, setLeafLimbs] = useState<string>('');
  const [punchHole, setPunchHole] = useState<boolean>(true);
  const [checkpointPolicy, setCheckpointPolicy] = useState<GPUCheckpointPolicy>('auto');
  const [resumeJobId, setResumeJobId] = useState<string>('');
  const [keepCheckpoints, setKeepCheckpoints] = useState<boolean>(false);
  const [precision, setPrecision] = useState<number>(7);
  const [merkleChunk, setMerkleChunk] = useState<string>('16M');
  const [challengePrimes, setChallengePrimes] = useState<number>(16);
  const [threads, setThreads] = useState<string>('');
  const [timeoutSec, setTimeoutSec] = useState<number>(7200);
  const [exportFibc, setExportFibc] = useState<boolean>(false);

  const [plan, setPlan] = useState<PlanResponseDTO | null>(null);
  const [planning, setPlanning] = useState<boolean>(false);
  const [submitting, setSubmitting] = useState<boolean>(false);
  const [checkpoints, setCheckpoints] = useState<CheckpointItemDTO[]>([]);
  const [loadingCheckpoints, setLoadingCheckpoints] = useState<boolean>(false);
  const [deletingCheckpointId, setDeletingCheckpointId] = useState<string | null>(null);

  const loadCheckpoints = useCallback(async () => {
    setLoadingCheckpoints(true);
    try {
      const res = await api.listCheckpoints();
      setCheckpoints(res.checkpoints ?? []);
    } catch (err) {
      reportError(err, 'Impossible de lister les checkpoints OOC.');
    } finally {
      setLoadingCheckpoints(false);
    }
  }, [api, reportError]);

  useEffect(() => {
    void loadCheckpoints();
  }, [loadCheckpoints]);

  const handleSelectCheckpointResume = (ckpt: CheckpointItemDTO): void => {
    setMode('calc');
    setNValue(ckpt.n);
    setResumeJobId(ckpt.id);
    if (ckpt.location === 'wsl2' && gpuEngine === 'inproc') {
      setGpuEngine('cuda');
    }
    announce(`Checkpoint ${ckpt.id} sélectionné pour reprise (--resume).`);
  };

  const handleDeleteCheckpoint = async (ckpt: CheckpointItemDTO): Promise<void> => {
    setDeletingCheckpointId(ckpt.id);
    try {
      await api.deleteCheckpoint(ckpt.id);
      setCheckpoints((prev) => prev.filter((item) => item.id !== ckpt.id));
      if (resumeJobId.trim() === ckpt.id) {
        setResumeJobId('');
      }
      announce(`Checkpoint ${ckpt.id} purgé (D-08).`);
    } catch (err) {
      reportError(err, `Échec de suppression du checkpoint ${ckpt.id}.`);
    } finally {
      setDeletingCheckpointId(null);
    }
  };

  const inputError = useMemo(() => {
    if (mode === 'calc') {
      const parsed = parseIndexBigInt(nValue);
      return parsed.ok ? null : parsed.error;
    }
    const parsed = validateIndexList(listValue);
    return parsed.ok ? null : parsed.error;
  }, [mode, nValue, listValue]);

  const targetIdForEngine = (engine: GPUEngine): TargetID => {
    if (engine === 'inproc') {
      return 'gpu:inproc';
    }
    if (engine === 'cpu') {
      return 'gpu:cpu';
    }
    return 'gpu:cuda';
  };

  const latestGpuJob = useMemo(
    () => jobs.find((j) => j.job_kind === 'compute' && j.targets.some((t) => t.target_id.startsWith('gpu:'))),
    [jobs],
  );

  const logs = useMemo(
    () => collectJobLogs(latestGpuJob, latestGpuJob ? logsByJob[latestGpuJob.job_id] : undefined),
    [latestGpuJob, logsByJob],
  );

  const handleSimulatePlan = async (): Promise<void> => {
    const parsed = parseIndexBigInt(nValue);
    if (!parsed.ok) {
      return;
    }
    setPlanning(true);
    try {
      const res = await api.runPlan({
        n: parsed.canonical,
        sequence,
        targets: [targetIdForEngine(gpuEngine)],
        compact,
      });
      setPlan(res);
      announce('Simulation fibtitan plan (0 CU) mise à jour.');
    } catch (err) {
      reportError(err, 'Échec du simulateur fibtitan plan.');
    } finally {
      setPlanning(false);
    }
  };

  const handleLaunch = async (): Promise<void> => {
    if (inputError) {
      return;
    }
    const target: JobTargetRequest = {
      target_id: targetIdForEngine(gpuEngine),
      gpu_engine: gpuEngine,
      compact,
      punch_hole: punchHole,
      checkpoint_policy: checkpointPolicy,
      keep_checkpoints: keepCheckpoints,
    };
    if (resumeJobId.trim()) {
      target.resume = resumeJobId.trim();
      target.resume_checkpoint_id = resumeJobId.trim();
    }
    if (leafLimbs.trim()) {
      target.leaf_limbs = leafLimbs.trim();
    }
    if (threads.trim() && Number.isFinite(Number(threads)) && Number(threads) > 0) {
      target.threads = Number(threads);
    }

    const req: CreateJobRequest = {
      sequence,
      targets: [target],
      merkle_chunk: merkleChunk,
      precision,
      challenge_primes: challengePrimes,
      export_fibc: exportFibc,
      timeout_sec: timeoutSec,
    };

    if (mode === 'calc') {
      const parsed = parseIndexBigInt(nValue);
      if (!parsed.ok) {
        return;
      }
      req.n = parsed.canonical;
    } else {
      const parsed = validateIndexList(listValue);
      if (!parsed.ok) {
        return;
      }
      req.list = parsed.items.join(',');
    }

    setSubmitting(true);
    await submitJob(req);
    setSubmitting(false);
  };

  const winDoc = doctor?.local_windows;
  const wslDoc = doctor?.local_wsl;

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Expert GPU / FibTitan</h1>
          <p className="view-subtitle">
            Diagnostic Windows + WSL2 <code>/var/tmp</code> ext4, simulateur <code>plan</code> (R0..R3, Toom, SB2x2/SB3x3) et exécution <code>calc</code>/<code>list</code>.
          </p>
        </div>
        <div className="flex-row gap-2">
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => void refreshDoctor()}>
            Actualiser doctor (0 CU)
          </button>
          <div className="tab-bar" role="tablist" aria-label="Mode GPU">
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'calc'}
              className={`tab-btn${mode === 'calc' ? ' tab-btn-active' : ''}`}
              onClick={() => setMode('calc')}
            >
              calc (N unique)
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'list'}
              className={`tab-btn${mode === 'list' ? ' tab-btn-active' : ''}`}
              onClick={() => setMode('list')}
            >
              list (certificats éclatés)
            </button>
          </div>
        </div>
      </header>

      <section className="grid-2" aria-label="Doctor détaillé Windows et WSL2">
        <article className="card">
          <div className="card-header">
            <h2 className="card-title">Doctor Windows 11 natif (R0/R1)</h2>
            <StatusBadge status={winDoc?.ok ? 'ok' : 'warning'} />
          </div>
          {winDoc ? (
            <dl className="kv-list">
              <div className="kv-item">
                <dt className="kv-key">GPU</dt>
                <dd className="kv-val">{winDoc.gpu_name || 'N/A'}</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">VRAM libre / totale</dt>
                <dd className="kv-val">
                  {formatBytes(winDoc.gpu_vram_free_bytes)} / {formatBytes(winDoc.gpu_vram_bytes)}
                </dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Spill Windows</dt>
                <dd className="kv-val mono">{winDoc.spill_dir || '—'}</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Profil disque / libre</dt>
                <dd className="kv-val">
                  Profil {winDoc.disk_profile || '—'} · {formatBytes(winDoc.disk_free_bytes)}
                </dd>
              </div>
            </dl>
          ) : (
            <div className="empty-state">Sonde Windows indisponible.</div>
          )}
        </article>

        <article className="card">
          <div className="card-header">
            <h2 className="card-title">Doctor WSL2 ext4 (--spill-dir /var/tmp)</h2>
            <StatusBadge status={wslDoc?.ok ? 'ok' : 'warning'} />
          </div>
          {wslDoc ? (
            <dl className="kv-list">
              <div className="kv-item">
                <dt className="kv-key">GPU CUDA WSL2</dt>
                <dd className="kv-val">
                  {wslDoc.gpu_name || 'N/A'} · {formatBytes(wslDoc.gpu_vram_free_bytes)} libres
                </dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Spill ext4 natif</dt>
                <dd className="kv-val mono">
                  {wslDoc.spill_dir || '/var/tmp'} ({wslDoc.spill_fs || 'ext4'})
                </dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Libre ext4 / Hôte /mnt/c</dt>
                <dd className="kv-val">
                  {formatBytes(wslDoc.disk_free_bytes)} / {formatBytes(wslDoc.wsl2_host_free_bytes)}
                </dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Workers C++20 & CUDA</dt>
                <dd className="kv-val">
                  {wslDoc.workers_ready ? 'Prêts' : 'Manquants (compiler via Tableau de bord)'}
                </dd>
              </div>
            </dl>
          ) : (
            <div className="empty-state">Sonde WSL2 indisponible.</div>
          )}
        </article>
      </section>

      <section className="card card-accent" aria-label="Simulateur plan et exécution FibTitan">
        {mode === 'calc' ? (
          <IndexInput id="gpu-n-input" value={nValue} onChange={setNValue} />
        ) : (
          <div className="field">
            <label className="field-label" htmlFor="gpu-list-input">
              <span>Liste d&apos;indices (fibtitan list)</span>
            </label>
            <input
              id="gpu-list-input"
              type="text"
              className="input mono"
              value={listValue}
              onChange={(e) => setListValue(e.target.value)}
            />
          </div>
        )}

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="gpu-engine">
              <span>--engine</span>
            </label>
            <select
              id="gpu-engine"
              className="select mono"
              value={gpuEngine}
              onChange={(e) => setGpuEngine(e.target.value as GPUEngine)}
            >
              <option value="cuda">cuda (WSL2 RTX 5080, streaming SSE)</option>
              <option value="cpu">cpu (WSL2 C++20, streaming SSE)</option>
              <option value="inproc">inproc (Win Go R0/R1)</option>
              <option value="auto">auto</option>
            </select>
          </div>

          <div className="field">
            <label className="field-label" htmlFor="gpu-compact">
              <span>--compact (SB2x2 / SB3x3)</span>
            </label>
            <select
              id="gpu-compact"
              className="select mono"
              value={compact}
              onChange={(e) => setCompact(e.target.value as GPUCompactMode)}
            >
              <option value="auto">auto</option>
              <option value="off">off</option>
              <option value="sb2">sb2 (SB2x2)</option>
              <option value="sb3">sb3 (SB3x3)</option>
            </select>
          </div>

          <div className="field">
            <label className="field-label" htmlFor="gpu-leaf-limbs">
              <span>--leaf-limbs (B_leaf_GPU)</span>
            </label>
            <input
              id="gpu-leaf-limbs"
              type="text"
              className="input mono tabular-nums"
              value={leafLimbs}
              onChange={(e) => setLeafLimbs(e.target.value)}
              placeholder="Auto (dérivé par plan)"
            />
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="gpu-ckpt">
              <span>--checkpoint-policy</span>
            </label>
            <select
              id="gpu-ckpt"
              className="select mono"
              value={checkpointPolicy}
              onChange={(e) => setCheckpointPolicy(e.target.value as GPUCheckpointPolicy)}
            >
              <option value="auto">auto</option>
              <option value="half">half</option>
              <option value="quarter">quarter</option>
              <option value="all">all</option>
              <option value="off">off</option>
            </select>
          </div>

          <div className="field">
            <label className="field-label" htmlFor="gpu-merkle">
              <span>--merkle-chunk</span>
            </label>
            <select
              id="gpu-merkle"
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

          <div className="field">
            <label className="field-label" htmlFor="gpu-precision">
              <span>-p / --precision &amp; --challenge-primes</span>
            </label>
            <div className="flex-row gap-2">
              <input
                id="gpu-precision"
                type="number"
                min={1}
                max={34}
                className="input mono tabular-nums"
                value={precision}
                onChange={(e) => setPrecision(Number(e.target.value))}
                aria-label="Précision scientifique"
              />
              <input
                id="gpu-primes"
                type="number"
                min={16}
                max={32}
                className="input mono tabular-nums"
                value={challengePrimes}
                onChange={(e) => setChallengePrimes(Number(e.target.value))}
                aria-label="Nombre de challenge primes"
              />
            </div>
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="gpu-resume-id">
              <span>--resume (ID job checkpoint, optionnel)</span>
            </label>
            <input
              id="gpu-resume-id"
              type="text"
              className="input mono"
              value={resumeJobId}
              onChange={(e) => setResumeJobId(e.target.value)}
              placeholder="Ex. job_20261224_120000_abcd"
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="gpu-threads">
              <span>--threads (optionnel)</span>
            </label>
            <input
              id="gpu-threads"
              type="number"
              min={1}
              max={128}
              className="input mono tabular-nums"
              value={threads}
              onChange={(e) => setThreads(e.target.value)}
              placeholder="Auto"
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="gpu-timeout">
              <span>--timeout (secondes, défaut 7200)</span>
            </label>
            <input
              id="gpu-timeout"
              type="number"
              min={10}
              max={86400}
              className="input mono tabular-nums"
              value={timeoutSec}
              onChange={(e) => setTimeoutSec(Number(e.target.value))}
            />
          </div>
        </div>

        <div className="flex-row gap-4 flex-wrap">
          <div className="flex-row gap-2">
            <label className="text-xs text-muted nowrap" htmlFor="gpu-sequence">
              --sequence :
            </label>
            <select
              id="gpu-sequence"
              className="select select-compact mono"
              value={sequence}
              onChange={(e) => setSequence(e.target.value as SequenceMode)}
            >
              <option value="fib">fib</option>
              <option value="lucas">lucas</option>
              <option value="pair">pair</option>
            </select>
          </div>
          <label className="checkbox-row">
            <input
              type="checkbox"
              className="checkbox-input"
              checked={punchHole}
              onChange={(e) => setPunchHole(e.target.checked)}
            />
            <span>--punch-hole (ext4 WSL2)</span>
          </label>
          <label className="checkbox-row">
            <input
              type="checkbox"
              className="checkbox-input"
              checked={keepCheckpoints}
              onChange={(e) => setKeepCheckpoints(e.target.checked)}
            />
            <span>--keep-checkpoints</span>
          </label>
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
          <span className="text-xs text-muted">
            Spill confiné WSL2 : <code>/var/tmp/fibcockpit/spill/&lt;job_id&gt;</code> (jamais <code>/mnt/c</code>).
          </span>
          <div className="flex-row gap-2">
            {mode === 'calc' && (
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => void handleSimulatePlan()}
                disabled={planning || !parseIndexBigInt(nValue).ok}
              >
                {planning ? 'Simulation…' : 'Simuler plan (0 CU)'}
              </button>
            )}
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => void handleLaunch()}
              disabled={submitting || inputError !== null}
            >
              {submitting ? 'Lancement…' : `Lancer fibtitan ${mode} (0 CU)`}
            </button>
          </div>
        </div>
        {inputError && <p className="field-error">{inputError}</p>}
      </section>

      {plan?.gpu && (
        <section className="card" aria-label="Simulation plan FibTitan">
          <div className="card-header">
            <h2 className="card-title">
              Simulateur FibTitan — Régime {plan.gpu.regime || '—'}
            </h2>
            <StatusBadge
              status={plan.gpu.ok && plan.gpu.feasible ? 'ok' : 'warning'}
              label={plan.gpu.ok && plan.gpu.feasible ? 'Faisable' : 'Non faisable'}
            />
          </div>

          <dl className="kv-list">
            <div className="kv-item">
              <dt className="kv-key">B_leaf_GPU (leaf_limbs)</dt>
              <dd className="kv-val mono">{formatUint64Grouped(plan.gpu.leaf_limbs)}</dd>
            </div>
            <div className="kv-item">
              <dt className="kv-key">Chaîne Toom</dt>
              <dd className="kv-val mono">
                {(plan.gpu.toom_chain ?? []).length > 0
                  ? plan.gpu.toom_chain.map((k) => `Toom-${k}`).join(' → ')
                  : 'Direct'}
              </dd>
            </div>
            <div className="kv-item">
              <dt className="kv-key">Pic RAM estimé</dt>
              <dd className="kv-val mono">{formatBytes(plan.gpu.peak_ram_bytes)}</dd>
            </div>
            <div className="kv-item">
              <dt className="kv-key">Pic disque (OOC)</dt>
              <dd className="kv-val mono">{formatBytes(plan.gpu.peak_disk_bytes)}</dd>
            </div>
          </dl>

          {plan.gpu.reason && (
            <div className="banner banner-warn">
              <span className="text-xs">{plan.gpu.reason}</span>
            </div>
          )}
        </section>
      )}

      <section className="card" aria-label="Checkpoints OOC fibtitan-ckpt-v1">
        <div className="card-header">
          <div>
            <h2 className="card-title">
              Checkpoints OOC (<code>fibtitan-ckpt-v1</code>) · {checkpoints.length}
            </h2>
            <p className="card-subtitle">
              Inventaire confiné Windows (<code>os.OpenRoot</code>) + WSL2 (<code>/var/tmp/fibcockpit/checkpoints/</code>) avec reprise <code>--resume</code> et purge <code>D-08</code>.
            </p>
          </div>
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => void loadCheckpoints()}
            disabled={loadingCheckpoints}
          >
            {loadingCheckpoints ? 'Actualisation…' : 'Actualiser checkpoints'}
          </button>
        </div>

        {checkpoints.length === 0 ? (
          <div className="empty-state">
            Aucun checkpoint OOC conservé (activez <code>--keep-checkpoints</code> lors d&apos;un calcul OOC pour reprendre plus tard).
          </div>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>ID checkpoint</th>
                  <th>Cible N / Étape M</th>
                  <th>Taille</th>
                  <th>Emplacement</th>
                  <th>Ed25519</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {checkpoints.map((ckpt) => (
                  <tr key={`${ckpt.location}:${ckpt.id}`}>
                    <td className="mono text-xs">{ckpt.id}</td>
                    <td className="mono text-xs tabular-nums">
                      N={formatUint64Grouped(ckpt.n)} · M={formatUint64Grouped(ckpt.m)}
                    </td>
                    <td className="mono text-xs tabular-nums">{formatBytes(ckpt.size_bytes)}</td>
                    <td>
                      <span className="badge badge-info mono">{ckpt.location}</span>
                    </td>
                    <td>
                      <StatusBadge
                        status={ckpt.signed_ed25519 ? 'ok' : 'warning'}
                        label={ckpt.signed_ed25519 ? 'Signé' : 'Non signé'}
                      />
                    </td>
                    <td>
                      <div className="flex-row gap-2 flex-wrap">
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          onClick={() => handleSelectCheckpointResume(ckpt)}
                        >
                          Reprendre (--resume)
                        </button>
                        <button
                          type="button"
                          className="btn btn-danger-outline btn-sm"
                          onClick={() => void handleDeleteCheckpoint(ckpt)}
                          disabled={deletingCheckpointId === ckpt.id}
                        >
                          {deletingCheckpointId === ckpt.id ? 'Purge…' : 'Supprimer (D-08)'}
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

      {latestGpuJob && (
        <section className="card" aria-label="Dernier job GPU">
          <div className="card-header">
            <h2 className="card-title">
              Dernier calcul GPU · <code className="mono">{latestGpuJob.job_id}</code>{' '}
              <span className="badge badge-info mono">{latestGpuJob.sequence ?? 'fib'}</span>
            </h2>
            <StatusBadge status={latestGpuJob.status} />
          </div>
          {latestGpuJob.targets.map((t) => {
            const prog = progressMap[`${latestGpuJob.job_id}:${t.target_id}`];
            return (
              <div key={t.target_id} className="flex-col gap-3">
                {t.status === 'running' && (
                  <div className="progress-wrap">
                    <div className="progress-meta">
                      <span className="mono">{t.target_id}</span>
                      <span className="tabular-nums">
                        {prog ? `${prog.phase} (${prog.percent.toFixed(1)} %)` : 'En cours…'}
                      </span>
                    </div>
                    {prog ? (
                      <progress className="progress-bar" value={prog.percent} max={100} />
                    ) : (
                      <progress className="progress-bar" />
                    )}
                  </div>
                )}
                <dl className="kv-list">
                  <div className="kv-item">
                    <dt className="kv-key">Régime / Durée</dt>
                    <dd className="kv-val mono">
                      {t.regime ?? '—'} · {formatDurationMs(t.elapsed_ms)}
                    </dd>
                  </div>
                  <div className="kv-item">
                    <dt className="kv-key">sci / Preuve</dt>
                    <dd className="kv-val flex-row gap-2 flex-wrap">
                      <span className="mono">
                        {t.sci && t.lucas_sci ? `F=${t.sci} · L=${t.lucas_sci}` : t.sci || t.lucas_sci || '—'}
                      </span>
                      <ProofBadge status={t.proof_status} />
                      {t.lucas_identity_ok !== undefined && (
                        <StatusBadge
                          status={t.lucas_identity_ok ? 'ok' : 'failed'}
                          label={t.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL'}
                        />
                      )}
                    </dd>
                  </div>
                </dl>
              </div>
            );
          })}
        </section>
      )}

      <LogViewer logs={logs} title="Journal GPU / FibTitan" onAnnounce={announce} />
    </div>
  );
}
